# P5-1 节点注册与健康检查 · 技术方案

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 多节点部署时，每个节点能向主控**注册**并**周期上报心跳**，主控能给运维一张**节点表**（谁在、活着没有、什么时候失联的）。

**Architecture:** 三个新包 —— `internal/control`（线上协议：类型 / 路径 / 状态常量）、`internal/control/master`（主控侧：内存目录 + 状态机 + HTTP 面）、`internal/control/agent`（节点侧：注册 + 心跳 + 退避重试）。再加一个 `cmd/control` 二进制（`master` / `agent` 两个子命令）把两边跑起来。**不动** `internal/pool` / `internal/token` / `internal/usage` / `cmd/gateway` 任何一个字节。

**Tech Stack:** Go 1.25；标准库 `net/http` + `encoding/json`（**不引第三方 HTTP 框架**）；`crypto/subtle`（密钥比对）；`crypto/rand`（session id）；`internal/cliconf`（配置文件 `${NAME}` 展开，P0-5 已交付）；驱动/存储：**本卡零新增依赖**（节点目录在内存里，见 **D2**）。

---

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`、`test-control-secret`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`（会把几十个无关文件的行尾改掉，污染 diff）。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。**本卡额外加一条：节点注册密钥一个字都不许进错误文本、日志、URL。**
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- ⚠️ **跑测试前先剥掉 `OPENAI_*` 环境变量**（否则 `go test` 会真的去 `auth.openai.com` 换 token，把运营的号轮换掉）：
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
  ```
- ⚠️ **索引版 gofmt**：工作区是 CRLF、索引是 LF ⇒ 验格式要看**索引**：`git show :<file> | gofmt -d`（空 = 干净）。
- ⚠️ **提交一律用显式 pathspec，绝不 `git add -A` / `git add .`。**
- ⚠️ **不许 `git checkout --` / `git restore` 还原文件** —— 要还原就**重新拷一份干净的**。
- ⚠️ **测试里一律不许裸 `time.Sleep`** —— 时钟与等待都要**可注入**（照 `internal/pool` 的 `SchedulerOptions.Now` 路数），否则就是 flaky。

---

## 一、背景与范围

### 1.1 现在的问题

用户的需求里明写着：

> 「我们的整个项目可能会做IP白名单，可能会多太VPS部署这个项目… - 约定一套分布式的接口，绑定白名单，访问token创建。- 分布式架构，主架构可以对我们的服务做一些基础的配置、操作。比如：设置并发，设置限流规则等。」

⇒ 多节点部署是**明确在范围内**的。但现在仓库里：

- `internal/pool` / `internal/token` / `internal/usage` 的 SQLite 实现**全是单机版**（P4-8 §七 的下游义务）；
- `cmd/gateway` 是**一个进程一个库**，多起几份就各说各话；
- **主控**这个东西**一个字都没有** —— 没有节点目录、没有心跳、没有「谁还活着」的视图。

⇒ 第一步得先有**控制面自己的骨架**：谁在线、谁不在线。

### 1.2 本卡要做什么

1. **协议**（`internal/control`）：节点与主控之间说的话 —— 类型、路径、状态常量；
2. **主控侧**（`internal/control/master`）：内存节点目录 + 存活状态机 + HTTP 面（注册 / 心跳 / 列表 / 健康）；
3. **节点侧**（`internal/control/agent`）：注册一次、之后周期心跳；主控不认识我们了就重新注册；出错就退避重试；
4. **跑起来**（`cmd/control`）：`control master` 与 `control agent` 两个子命令。

⇒ 交付后，运维在主控上能看到一张**节点表**（节点名、地址、版本、状态、最后一次心跳、启动时刻）。

### 1.3 本卡**不**做什么（明确排除）

- ❌ **不换存储** —— `internal/pool` / `internal/token` / `internal/usage` 的共享实现落在 **P5-3**；本卡只**拍板选型**（见 **D1**）。
- ❌ **不碰 `cmd/gateway`** —— 它是 P4-8/P4-9/P4-10/P4-11 反复评审过的；本卡**一个字都不动**（见 **D11**）。
- ❌ **不做配置下发** —— 那是 **P5-2**。
- ❌ **不做跨节点账号分配** —— 那是 **P5-3**。
- ❌ **不做远程管理面 / 令牌管理** —— 那是 **P5-4**（且它是 `tier: later`，鉴权方案没拍板不许实现）。
- ❌ **不做主控的高可用（多主控 / 主控选主）** —— 见 **D2** 的理由。
- ❌ **不做节点之间的直接通信** —— 节点只跟主控说话。
- ❌ **不实现手机短信验证码。**

---

## 二、决策

### D1 · 共享存储选型：**拍板 PostgreSQL**（实现落在 **P5-3**，本卡只拍板）

- **要求**（来自 P4-8 §七 + P5-3 的坑）：`internal/pool` / `internal/token` / `internal/usage` 三个库都要跨节点共享；账号租约要**跨机原子**；节点失联后租约要能被回收；令牌与用量要一致。
- **候选与取舍**：

| 候选 | 结论 | 理由 |
|---|---|---|
| **PostgreSQL** | ✅ **选它** | ① 三个库**本来就是关系模型**，SQLite 实现已经是 SQL ⇒ 换 Postgres 是**方言差异**，不是数据模型重做；② 跨机原子租约 = `UPDATE … WHERE lease_expires_at < now() RETURNING …`（或 `FOR UPDATE SKIP LOCKED`）**一条语句**搞定，不需要 Lua 脚本；③ 令牌/用量本来就是关系表；④ 驱动 **pgx 是纯 Go** ⇒ **不引 cgo**（本仓已经因为 cgo 放弃了 `mattn/go-sqlite3`，不能倒退）。 |
| Redis | ❌ | 租约很顺手（`SET NX PX`），但**令牌与用量是关系数据** ⇒ 塞进 Redis 要手写序列化与索引 ⇒ 工作量大、可维护性差；还要额外定一套持久化（AOF/RDB）策略。 |
| MySQL | ❌ | 要 8.0 才有 `SKIP LOCKED`；比 Postgres 多的那点东西本项目用不上。 |
| etcd | ❌ | 适合当**协调**，不适合当**业务库**（令牌/用量塞不进去）。 |
| SQLite over 网络 | ❌ | 没有可用的、可靠的方案。 |

- ⇒ **本卡只写这条决策，不实现。** 实现落在 **P5-3**（连带 `internal/token` / `internal/usage` 的 Postgres 实现）。
- ⇒ **SQLite 实现保留** —— 单机模式继续可用，`cmd/gateway` 默认路径不变。
- ⇒ **P5-1 自身零新增基础设施**（节点目录在内存里，见 **D2**）⇒ 本卡与 D1 的落地**可以并行推进**。

### D2 · 主控的节点目录放**内存**，刻意不落库

- 节点目录是**活性视图**，不是事实来源 —— 事实在每个节点自己身上（它还活着就继续心跳）。
- ⇒ 主控重启 ⇒ 目录全空 ⇒ 节点下一次心跳拿到 **404** ⇒ agent **自动重新注册** ⇒ 目录自己长回来。
- ⇒ 好处：本卡**不引任何外部依赖**（不引数据库、不引 Redis），主控重启也不丢任何「事实」。
- ⚠️ **代价**：主控重启到节点重新注册之间有个**空窗**（≤ 一个心跳间隔）⇒ 这段时间主控看不到任何节点。**这是可接受的**：这段时间里没有任何账号被锁住（租约回收不靠节点目录，见 **D3**）。

### D3 · 租约回收**只认租约自己的 TTL**，不看「节点是不是活着」

- ⚠️ **这是本卡最要紧的一条**。
- 若把「租约能不能回收」挂在「主控说这个节点还活着吗」上，那么：主控重启 / 网络分区 / 节点失联 ⇒ 账号被**永久占死** ⇒ 要人工重新导入（**不可逆**）。
- ⇒ **判据只有一条：租约的 `lease_expires_at` 过期了没有。** 节点的健康状态**只给运维看**。
- ⇒ 本卡的 `StateLost` **不触发**任何租约动作（租约动作在 P5-3 里由 TTL 扫描做）。
- ⇒ 这条也让 P5-1 与 P5-3 **解耦**：P5-3 落地共享存储时，不必回头改本卡。

### D4 · 协议：HTTP + JSON，**注册与心跳分两个端点**

- 四个端点：

  | 方法 | 路径 | 作用 |
  |---|---|---|
  | POST | `/control/v1/nodes/register` | 节点首次注册（**幂等 upsert**） |
  | POST | `/control/v1/nodes/heartbeat` | 节点心跳 |
  | GET | `/control/v1/nodes` | 节点列表（运维看） |
  | GET | `/control/v1/health` | 主控自身的健康 |

- ⚠️ **不用「一条端点 + action 字段」** —— 动作字段会把「注册（upsert，覆盖旧记录）」与「心跳（只更新时刻）」这两件**语义完全不同**的事糊在一起。
- ⚠️ 路径前缀 `/control/v1/` ⇒ 将来不与网关自己的 `/v1/images/generations` 混。
- ⚠️ **本卡不实现任何网关对外端点** —— 控制面是**另一套端口**（`cmd/control` 自己监听）。

### D5 · 状态**由主控算**，节点不许自己上报状态

| 状态 | 含义 | 判定 |
|---|---|---|
| `healthy` | 正常 | 最后一次心跳在 TTL 内 |
| `suspect` | 怀疑 | 超过 TTL 没心跳（**宽限中**，还在等） |
| `lost` | 判死 | 超过 TTL + 宽限 |
| `draining` | 计划内下线 | 节点**自己**宣告的（心跳里带 `draining`） |

- ⚠️ **节点不许自报状态** —— 一个已经失联的节点永远说自己健康 ⇒ 状态必须由**主控按时间算**。
- ⚠️ `draining` 是**终态** —— 节点宣告下线后就不再被扫成 suspect/lost（运维看得到「这是计划内下线」，不是「它崩了」）；节点重启后**重新注册**就回到 `healthy`。
- ⚠️ **`lost` 不触发任何动作**（见 **D3**）—— 它只是一个给人看的状态。

### D6 · 节点身份 = 稳定 `node_id` + 每次启动随机的 `session_id`

- `node_id`：**稳定名**（配置项，缺省取主机名）⇒ 运维看的是它，重启后还是同一个名字。
- `session_id`：每次进程启动随机生成 ⇒ 用来分辨「同一个节点重启了」与「另一个进程在冒充它」。
- ⚠️ **同一个 `node_id` 重复注册 = upsert（覆盖）** —— 节点重启后直接回来注册即可，**不必先注销**（注销反而多一个「旧节点没注销干净」的坑）。
- ⚠️ **心跳的 `session_id` 与注册的不一致 ⇒ 404** ⇒ agent 知道该重新注册。

### D7 · 鉴权：**每节点一把静态密钥**，主控侧持「节点名 → 密钥」表

- 请求头：`Authorization: Bearer <密钥>`。
- ⚠️ **比对用 `crypto/subtle.ConstantTimeCompare`** —— 普通字符串比较会因短路而泄露前缀长度。
- ⚠️ **密钥只在请求头里** —— 不进 URL、不进请求体、不进日志、不进错误文本。
- ⚠️ **请求体里的 `node_id` 必须与密钥对应的那一个一致** ⇒ 拿着 A 的密钥**注册不成 B**（否则一个节点就能冒充另一个节点，把别人的账号租约搅黄）。
- ⚠️ **密钥只从环境变量 / 配置文件的 `${NAME}` 注入** ⇒ 不落盘明文（节点侧）、不进命令行（`ps` 看得见）。
- ⚠️ **主控侧的密钥表来自一个「凭据文件」**（`-secrets-file`，格式 `节点名=密钥`）——
  这是**唯一**一处明文密钥落盘的地方，**必须不入库**（`.gitignore` 加一行），权限自己收紧。
  **分发与轮换的具体流程归 P5-4**，但**注入方式在这一卡就定死**（环境变量 / `${NAME}` / 不入库的凭据文件）
  ⇒ P5-4 沿用同一套 ⇒ 不会漂（卡片「坑」第 2 条明写这条）。

### D8 · agent 的循环：注册 → 周期心跳 → 404 就重新注册 → 出错就退避

- ⚠️ **重试必须带指数退避且有上限**（1s → 2s → 4s … 封顶 30s）⇒ 主控挂掉时不能把 agent 打爆。
- ⚠️ **404 与其它错误分开处理**：404 ⇒ 「主控不认识我」⇒ 重新注册；其它错 ⇒ 退避重试。
- ⚠️ **agent 的错误文本不许回显密钥**。
- ⚠️ **等待要可注入**（`Config.Wait`）⇒ 测试不 sleep、不 flaky。

### D9 · 时间参数：心跳 10s / TTL 30s / 宽限 30s，**全部可配**，且 **TTL 必须 > 心跳间隔**

- ⚠️ **TTL <= 心跳间隔 ⇒ 构造期直接报错** —— 心跳间隔比判过期还长，网络抖一下就把健康节点判死。
  （照 `internal/gateway/limiter.go`「桶容量必须 >= MaxImages」那条路数：**构造期就拦下**，不留到运行时。）
- ⚠️ 节点侧**不自己决定**心跳间隔 —— **主控在注册响应里告诉它**（`heartbeat_interval_seconds`）⇒ 两边的时间参数必然一致。

### D10 · 本卡**只新增** `internal/control/**` 与 `cmd/control/**`

- ⇒ **不动** `internal/pool` / `internal/token` / `internal/usage` / `internal/gateway` / `cmd/gateway` 任何一个字节
  ⇒ 回归面最小，且 P4-8~P4-11 那批反复评审过的代码**一行都不用重读**。
- ⚠️ 共享存储的 Postgres 实现是 **P5-3** 的活；本卡**只拍板**（**D1**）。

### D11 · `cmd/control` 是**独立二进制**，不改 `cmd/gateway`

- `cmd/gateway` 是 P4-8/P4-9/P4-10/P4-11 反复评审过的 ⇒ 本卡不碰它。
- `cmd/control` 两个子命令：`master`（跑注册中心）与 `agent`（跑注册客户端）。
- ⚠️ **将来要让「网关进程自己就是一个节点」**，由 **P5-2**（进程生命周期）把 `internal/control/agent` 挂进 `serve` ⇒ 本卡**不提前做**（那会动 `cmd/gateway`）。
- ⚠️ **两个子命令各用各的开关表**（不共用一张）—— 共用一张会让 `master` 也认 `-secret`（P4-11 评审的 M596 就是这个毛病）。

### D12 · 全部测试离线、时钟可注入

- 一律 `net/http/httptest`；**不用 `time.Sleep`** ⇒ 时钟（`Now`）与等待（`Wait`）都可注入。

---

## 三、参考实现

### 3.1 `internal/control/protocol.go`（新建）

```go
// Package control 定义「控制面」的线上协议 —— 节点与主控之间说的话。
//
// ⚠️ 为什么单独一个包:agent 与 master 是两个方向的角色,却共享同一套线上类型
// ⇒ 放一个包里,两边 import 同一个,不许各写一份(漂了就对不上)。
//
// ⚠️ **这一层不许有业务逻辑** —— 只有类型、路径常量、状态常量、默认时间参数。
// 状态机在 internal/control/master,客户端在 internal/control/agent。
package control

import "time"

// 端点路径。
//
// ⚠️ **统一前缀 /control/v1/** —— 与网关自己的 /v1/images/generations 不会撞。
const (
	// PathRegister 是「节点注册」。
	PathRegister = "/control/v1/nodes/register"
	// PathHeartbeat 是「节点心跳」。
	PathHeartbeat = "/control/v1/nodes/heartbeat"
	// PathNodes 是「节点列表」。
	PathNodes = "/control/v1/nodes"
	// PathHealth 是「主控自身的健康」。
	PathHealth = "/control/v1/health"
)

// 节点状态。
//
// ⚠️ **由主控算,不许节点自己上报** —— 一个失联的节点永远说自己健康。
const (
	// StateHealthy 是「心跳在 TTL 内」。
	StateHealthy = "healthy"
	// StateSuspect 是「超过 TTL 没心跳」—— 宽限中,还在等。
	StateSuspect = "suspect"
	// StateLost 是「超过 TTL + 宽限」—— 判死。
	//
	// ⚠️ **它不触发任何动作** —— 账号租约的回收只认租约自己的 TTL(见 P5-3)。
	StateLost = "lost"
	// StateDraining 是「节点主动宣告下线」—— 计划内下线,不是崩了。
	StateDraining = "draining"
)

// 默认时间参数。
//
// ⚠️ **TTL 必须大于心跳间隔** —— 否则网络抖一下就把健康节点判死。
const (
	// DefaultHeartbeatInterval 是默认心跳间隔。
	DefaultHeartbeatInterval = 10 * time.Second
	// DefaultTTL 是「超过多久没心跳算过期」。
	DefaultTTL = 30 * time.Second
	// DefaultGrace 是「过期之后再宽限多久判死」。
	DefaultGrace = 30 * time.Second
)

// NodeInfo 是一个节点在主控眼里的样子。
type NodeInfo struct {
	// NodeID 是节点的稳定名(配置项,默认取主机名)—— 运维看的是它。
	NodeID string `json:"node_id"`
	// SessionID 是本次进程启动的随机 id —— 用来分辨「同一个节点重启了」。
	SessionID string `json:"session_id"`
	// Addr 是这个节点自己的监听地址。
	Addr string `json:"addr"`
	// Version 是节点程序版本。
	Version string `json:"version"`
	// StartedAt 是节点本次启动的时刻(UTC)。
	StartedAt time.Time `json:"started_at"`
	// State 是主控算出来的状态(StateHealthy 等)。
	State string `json:"state"`
	// LastHeartbeat 是主控收到的最后一次心跳时刻(UTC)。
	LastHeartbeat time.Time `json:"last_heartbeat"`
	// RegisteredAt 是本次注册时刻(UTC)—— 重新注册会刷新它。
	RegisteredAt time.Time `json:"registered_at"`
	// Metrics 是节点自报的业务指标(键值对,允许为空)。
	//
	// ⚠️ **不许放凭据** —— 这一份会被主控原样存下来并返回给读列表的人。
	Metrics map[string]int64 `json:"metrics,omitempty"`
}

// RegisterRequest 是「注册」的请求体。
type RegisterRequest struct {
	// NodeID 是稳定名 —— 必须与密钥对应的那一个一致,否则主控拒绝。
	NodeID string `json:"node_id"`
	// SessionID 是本次启动的随机 id。
	SessionID string `json:"session_id"`
	// Addr 是节点自己的监听地址。
	Addr string `json:"addr"`
	// Version 是节点程序版本。
	Version string `json:"version"`
	// StartedAt 是本次启动时刻(UTC)。
	StartedAt time.Time `json:"started_at"`
	// Metrics 是业务指标(可空)。
	Metrics map[string]int64 `json:"metrics,omitempty"`
}

// RegisterResponse 是「注册」的响应体。
type RegisterResponse struct {
	// NodeID 回显节点名(便于 agent 自检)。
	NodeID string `json:"node_id"`
	// HeartbeatIntervalSeconds 是主控要求的**心跳间隔**(秒)—— agent 按它来。
	HeartbeatIntervalSeconds int `json:"heartbeat_interval_seconds"`
	// TTLSeconds 是主控判「心跳过期」的时限(秒)。
	TTLSeconds int `json:"ttl_seconds"`
}

// HeartbeatRequest 是「心跳」的请求体。
type HeartbeatRequest struct {
	// NodeID 是稳定名 —— 必须与密钥对应的那一个一致,否则主控拒绝。
	NodeID string `json:"node_id"`
	// SessionID 是本次启动的随机 id —— 与注册的不一致 ⇒ 主控回 404。
	SessionID string `json:"session_id"`
	// Draining 表示「我要下线了」—— 主控把状态标成 draining。
	Draining bool `json:"draining,omitempty"`
	// Metrics 是业务指标(可空)。
	Metrics map[string]int64 `json:"metrics,omitempty"`
}

// HeartbeatResponse 是「心跳」的响应体。
type HeartbeatResponse struct {
	// OK 恒为 true(失败会走 4xx/5xx)。
	OK bool `json:"ok"`
	// HeartbeatIntervalSeconds 是主控要求的心跳间隔(秒)。
	HeartbeatIntervalSeconds int `json:"heartbeat_interval_seconds"`
}

// NodeListResponse 是「节点列表」的响应体。
type NodeListResponse struct {
	// Nodes 是全部节点,按 node_id 升序。
	Nodes []NodeInfo `json:"nodes"`
}
```

### 3.2 `internal/control/master/registry.go`（新建）

```go
// Package master 是「主控」侧:维护一张节点目录,并对外提供注册 / 心跳 / 查询。
//
// ⚠️ **目录在内存里,刻意不落库** —— 节点目录是**活性视图**,不是事实来源:
// 主控重启后目录全空,节点下一次心跳拿到 404 ⇒ 重新注册 ⇒ 目录自己长回来。
// ⇒ 好处:本卡**零新增基础设施**(不引数据库),主控重启也不丢任何「事实」。
//
// ⚠️ **节点目录不参与租约回收** —— 账号租约的回收只认租约自己的 TTL(见 P5-3)。
// 把「节点还活着吗」当成租约能否回收的依据,会让主控重启或网络分区
// 把账号**永久占死**(要人工重新导入,不可逆)。
package master

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"gptrgtry/internal/control"
)

// ErrUnknownNode 是「主控不认识这个节点」。
//
// ⚠️ **agent 收到它就该重新注册** —— 通常意味着主控重启过。
var ErrUnknownNode = errors.New("主控不认识这个节点")

// ErrInvalidNode 是「这条注册/心跳的信息不合法」。
var ErrInvalidNode = errors.New("节点信息不合法")

// Options 是目录的选项。
type Options struct {
	// HeartbeatInterval 是主控要求的心跳间隔。
	HeartbeatInterval time.Duration
	// TTL 是「超过多久没心跳算过期」。
	TTL time.Duration
	// Grace 是「过期后宽限多久判死」。
	//
	// ⚠️ **零值 = 用默认值** —— 写 `< 0` 兜底会让「没给宽限」变成「宽限 0」,
	// 于是节点一过 TTL 就直接判死(照 §十 第一轮的实测,这条是本方案自己抓出来的)。
	Grace time.Duration
	// Now 是时钟来源;nil ⇒ time.Now。
	//
	// ⚠️ 测试用固定时钟,**不用 time.Sleep** —— sleep 是 flaky 的根源。
	Now func() time.Time
}

// withDefaults 把零值填成默认值。
func (o Options) withDefaults() Options {
	if o.HeartbeatInterval <= 0 {
		o.HeartbeatInterval = control.DefaultHeartbeatInterval
	}
	if o.TTL <= 0 {
		o.TTL = control.DefaultTTL
	}
	if o.Grace <= 0 {
		o.Grace = control.DefaultGrace
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

// Registry 是节点目录。
//
// ⚠️ **并发安全** —— 主控的 HTTP 面是并发的,目录会被多个 goroutine 同时读写。
type Registry struct {
	mu    sync.Mutex
	nodes map[string]control.NodeInfo
	opts  Options
}

// New 造一个目录。
//
// ⚠️ **TTL <= HeartbeatInterval 时直接报错** —— 心跳间隔比判过期还长,
// 网络抖一下就会把健康节点判死。构造期就拦下,不留到运行时。
func New(opts Options) (*Registry, error) {
	o := opts.withDefaults()
	if o.TTL <= o.HeartbeatInterval {
		return nil, fmt.Errorf("节点目录: TTL(%s)必须大于心跳间隔(%s)", o.TTL, o.HeartbeatInterval)
	}
	return &Registry{nodes: make(map[string]control.NodeInfo), opts: o}, nil
}

// Options 返回目录的生效选项(填完默认值之后)。
func (r *Registry) Options() Options {
	return r.opts
}

// Register 注册(或重新注册)一个节点。
//
// ⚠️ **同 node_id 重复注册 = upsert** —— 节点重启后带着新的 session_id
// 回来注册,直接覆盖旧记录即可,不必先注销。
func (r *Registry) Register(req control.RegisterRequest) (control.RegisterResponse, error) {
	if req.NodeID == "" || req.SessionID == "" {
		return control.RegisterResponse{}, fmt.Errorf("%w: node_id 与 session_id 都不能为空", ErrInvalidNode)
	}
	now := r.opts.Now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nodes[req.NodeID] = control.NodeInfo{
		NodeID:        req.NodeID,
		SessionID:     req.SessionID,
		Addr:          req.Addr,
		Version:       req.Version,
		StartedAt:     req.StartedAt.UTC(),
		State:         control.StateHealthy,
		LastHeartbeat: now,
		RegisteredAt:  now,
		Metrics:       req.Metrics,
	}
	return control.RegisterResponse{
		NodeID:                   req.NodeID,
		HeartbeatIntervalSeconds: int(r.opts.HeartbeatInterval / time.Second),
		TTLSeconds:               int(r.opts.TTL / time.Second),
	}, nil
}

// Heartbeat 处理一次心跳。
//
// ⚠️ **session_id 对不上 ⇒ ErrUnknownNode** —— 那是「另一个进程在用同一个节点名」,
// 或者节点重启后还没重新注册 ⇒ agent 收到 404 就知道该重新注册了。
func (r *Registry) Heartbeat(req control.HeartbeatRequest) (control.HeartbeatResponse, error) {
	if req.NodeID == "" || req.SessionID == "" {
		return control.HeartbeatResponse{}, fmt.Errorf("%w: node_id 与 session_id 都不能为空", ErrInvalidNode)
	}
	now := r.opts.Now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	info, ok := r.nodes[req.NodeID]
	if !ok || info.SessionID != req.SessionID {
		return control.HeartbeatResponse{}, fmt.Errorf("%w: %s", ErrUnknownNode, req.NodeID)
	}
	info.LastHeartbeat = now
	if req.Draining {
		// ⚠️ **主动下线** —— 运维看得到「这是计划内下线」,不是「它崩了」。
		info.State = control.StateDraining
	} else {
		info.State = control.StateHealthy
	}
	if req.Metrics != nil {
		info.Metrics = req.Metrics
	}
	r.nodes[req.NodeID] = info
	return control.HeartbeatResponse{
		OK:                       true,
		HeartbeatIntervalSeconds: int(r.opts.HeartbeatInterval / time.Second),
	}, nil
}

// Sweep 按时间刷新所有节点的状态。
//
// ⚠️ **不需要后台 goroutine 来调它** —— List / Get 在读之前都会先扫一遍,
// 所以「读到的就是当前的」;真要一个后台扫描器,那是给运维看的报表,不是本卡要的。
func (r *Registry) Sweep() {
	now := r.opts.Now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, info := range r.nodes {
		// ⚠️ **draining 是终态** —— 节点说了「我要下线」,就别再把它扫成 suspect/lost。
		if info.State == control.StateDraining {
			continue
		}
		age := now.Sub(info.LastHeartbeat)
		switch {
		case age > r.opts.TTL+r.opts.Grace:
			info.State = control.StateLost
		case age > r.opts.TTL:
			info.State = control.StateSuspect
		default:
			info.State = control.StateHealthy
		}
		r.nodes[id] = info
	}
}

// List 列出全部节点,按 node_id 升序。
func (r *Registry) List() []control.NodeInfo {
	r.Sweep()
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]control.NodeInfo, 0, len(r.nodes))
	for _, info := range r.nodes {
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out
}

// Get 按 node_id 取一个节点;不存在返回 ErrUnknownNode。
func (r *Registry) Get(nodeID string) (control.NodeInfo, error) {
	r.Sweep()
	r.mu.Lock()
	defer r.mu.Unlock()
	info, ok := r.nodes[nodeID]
	if !ok {
		return control.NodeInfo{}, fmt.Errorf("%w: %s", ErrUnknownNode, nodeID)
	}
	return info, nil
}
```

### 3.3 `internal/control/master/server.go`（新建）

```go
package master

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gptrgtry/internal/control"
)

// maxBodyBytes 是请求体的上限(1 MiB)。
//
// ⚠️ **必须有上限** —— 只靠「持有合法密钥」这一层是不够的:
// 一个节点就能 POST 超大 body(或超大的 metrics map)把主控内存打爆;
// 主控一挂,全部节点的心跳都拿到 404 ⇒ 重新注册风暴 ⇒ **单点故障放大成全网故障**。
const maxBodyBytes = 1 << 20

// Server 是主控的 HTTP 面。
type Server struct {
	reg     *Registry
	secrets map[string]string
}

// NewServer 造主控的 HTTP 面。
//
// ⚠️ **secrets 是「节点名 → 密钥」** —— 每个节点一把,
// 吊销一个节点不用动其它节点(密钥分发与轮换的流程归 P5-4)。
func NewServer(reg *Registry, secrets map[string]string) *Server {
	cp := make(map[string]string, len(secrets))
	for id, sec := range secrets {
		cp[id] = sec
	}
	return &Server{reg: reg, secrets: cp}
}

// authenticate 校验请求头里的 Bearer 密钥,返回它对应的节点名。
//
// ⚠️ **逐个用 subtle.ConstantTimeCompare 比对** —— 普通的字符串比较会因短路
// 而泄露前缀长度;按 map 查表则比对的耗时随命中位置变化。
// ⚠️ **密钥不进错误文本** —— 只说「未授权」。
func (s *Server) authenticate(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, prefix) {
		return "", false
	}
	got := strings.TrimSpace(strings.TrimPrefix(h, prefix))
	if got == "" {
		return "", false
	}
	for id, want := range s.secrets {
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1 {
			return id, true
		}
	}
	return "", false
}

// Handler 返回主控的 HTTP 路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(control.PathRegister, s.handleRegister)
	mux.HandleFunc(control.PathHeartbeat, s.handleHeartbeat)
	mux.HandleFunc(control.PathNodes, s.handleList)
	mux.HandleFunc(control.PathHealth, s.handleHealth)
	return mux
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "只支持 POST"})
		return
	}
	caller, ok := s.authenticate(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	// ⚠️ **先卡住请求体大小** —— 解码前限流,超大 body 直接 400,不许进内存。
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req control.RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体不是合法的 JSON 或超过大小上限"})
		return
	}
	// ⚠️ **节点名必须与密钥对应的那一个一致** —— 否则拿着 A 的密钥能注册成 B。
	if req.NodeID != caller {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "node_id 与密钥不匹配"})
		return
	}
	resp, err := s.reg.Register(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "只支持 POST"})
		return
	}
	caller, ok := s.authenticate(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	// ⚠️ **先卡住请求体大小** —— 同注册路径。
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req control.HeartbeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体不是合法的 JSON 或超过大小上限"})
		return
	}
	if req.NodeID != caller {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "node_id 与密钥不匹配"})
		return
	}
	resp, err := s.reg.Heartbeat(req)
	if err != nil {
		if errors.Is(err, ErrUnknownNode) {
			// ⚠️ **404 是「请重新注册」** —— agent 收到它就把 registered 置回 false。
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "主控不认识这个节点,请重新注册"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "只支持 GET"})
		return
	}
	if _, ok := s.authenticate(r); !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	writeJSON(w, http.StatusOK, control.NodeListResponse{Nodes: s.reg.List()})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	// ⚠️ **主控自己的健康不鉴权** —— 它只回一句「我活着」与节点数,不回任何敏感信息。
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"nodes":  len(s.reg.List()),
	})
}

// writeJSON 写一个 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
```

### 3.4 `internal/control/agent/agent.go`（新建）

```go
// Package agent 是「节点」侧:向主控注册、周期心跳。
//
// ⚠️ **它不关心主控是怎么实现的** —— 只按 internal/control 的协议发 HTTP。
package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"gptrgtry/internal/control"
)

// ErrUnknownNode 是「主控不认识这个节点」—— 收到它就要重新注册。
var ErrUnknownNode = errors.New("主控不认识这个节点")

// 退避参数。
const (
	// initialBackoff 是第一次出错后的等待。
	initialBackoff = time.Second
	// maxBackoff 是退避的上限。
	//
	// ⚠️ **必须有上限** —— 主控长时间不可用时,没有上限的退避会让等待越拉越长。
	maxBackoff = 30 * time.Second
)

// Config 是 agent 的配置。
type Config struct {
	// MasterURL 是主控的根地址(如 http://10.0.0.1:9000)。
	MasterURL string
	// NodeID 是本节点的稳定名;为空 ⇒ 取主机名。
	NodeID string
	// Secret 是注册用的密钥。
	//
	// ⚠️ **只从环境变量 / 配置文件的 ${NAME} 注入** —— 不落盘明文、不进命令行。
	Secret string
	// Addr 是本节点自己的监听地址(报给主控)。
	Addr string
	// Version 是本节点程序版本。
	Version string
	// HeartbeatInterval 是本地兜底的心跳间隔;<= 0 ⇒ 用 control.DefaultHeartbeatInterval。
	//
	// ⚠️ **主控给的间隔优先** —— 两边的时间参数必须一致,不能各说各话。
	HeartbeatInterval time.Duration
	// Metrics 是业务指标的来源;nil ⇒ 不上报。
	Metrics func() map[string]int64
	// HTTPClient 是发请求用的客户端;nil ⇒ 默认(带 10 秒超时)。
	HTTPClient *http.Client
	// Wait 是「等一会儿」的注入点;nil ⇒ 按 ctx 定时等待。
	//
	// ⚠️ 测试注入一个**立刻返回**的实现 ⇒ 不 sleep、不 flaky。
	Wait func(ctx context.Context, d time.Duration) error
	// Now 是时钟来源;nil ⇒ time.Now。
	Now func() time.Time
	// OnError 是「出错时通知调用方」的钩子;nil ⇒ 不通知。
	//
	// ⚠️ **agent 自己不写日志** —— 怎么记(日志文件 / 告警 / 丢弃)由调用方决定。
	// ⚠️ **回调必须快速返回、不要阻塞** —— 它在 agent 的主循环里被**同步**调用。
	//
	// ⚠️ **心跳的 404 不走这个钩子** —— 「主控不认识我 ⇒ 重新注册」是正常流程,不是错误。
	//
	// ⚠️ **注册路径的 404 仍会通知** —— 主控的注册端点正常只回 200/400/401/403;
	// 真回 404 说明「主控不认识这个节点名」,那是**要人介入**的部署事故,不该被静默。
	OnError func(error)
}

// Agent 是节点侧的注册客户端。
//
// ⚠️ **Run 不是并发安全的** —— 一个 Agent 只由一个 goroutine 驱动(通常是 Run)。
// ⚠️ **但导出的 Register / Heartbeat 是并发安全的** —— 它们只读配置,
// 只写 session 与 interval(后者有锁保护)。
type Agent struct {
	cfg     Config
	client  *http.Client
	session string
	wait    func(ctx context.Context, d time.Duration) error
	now     func() time.Time

	mu       sync.Mutex
	interval time.Duration
}

// New 造一个 agent。
func New(cfg Config) (*Agent, error) {
	// ⚠️ **先裁尾斜杠,再判空** —— 反过来会留一道缝:`MasterURL="/"` 能通过「非空」校验,
	// 裁完却变成空地址,最后造出一个**没有主控**的 agent。
	//
	// ⚠️ **裁掉尾斜杠** —— 否则拼出来的是 `//control/v1/nodes/register`,
	// ServeMux 会 301 重定向 ⇒ Go 客户端把 POST 降级成 GET ⇒ 主控回 405
	// ⇒ **节点永远注册不上**,而错误文本只有「主控返回状态码 405」。
	cfg.MasterURL = strings.TrimRight(cfg.MasterURL, "/")
	if cfg.MasterURL == "" {
		return nil, errors.New("agent: 必须给主控地址")
	}
	if cfg.Secret == "" {
		return nil, errors.New("agent: 必须给注册密钥")
	}
	if cfg.NodeID == "" {
		host, err := os.Hostname()
		if err != nil || host == "" {
			host = "unknown-node"
		}
		cfg.NodeID = host
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = control.DefaultHeartbeatInterval
	}
	session, err := newSessionID()
	if err != nil {
		return nil, err
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	wait := cfg.Wait
	if wait == nil {
		wait = waitCtx
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Agent{
		cfg:      cfg,
		client:   client,
		session:  session,
		wait:     wait,
		now:      now,
		interval: cfg.HeartbeatInterval,
	}, nil
}

// SessionID 返回本次进程的 session id。
func (a *Agent) SessionID() string {
	return a.session
}

// Register 向主控注册本节点。
func (a *Agent) Register(ctx context.Context) error {
	body := control.RegisterRequest{
		NodeID:    a.cfg.NodeID,
		SessionID: a.session,
		Addr:      a.cfg.Addr,
		Version:   a.cfg.Version,
		StartedAt: a.now().UTC(),
		Metrics:   a.metrics(),
	}
	var resp control.RegisterResponse
	if err := a.post(ctx, control.PathRegister, body, &resp); err != nil {
		return err
	}
	// ⚠️ **主控给的心跳间隔优先于本地的** —— 主控说了算。
	if resp.HeartbeatIntervalSeconds > 0 {
		a.mu.Lock()
		a.interval = time.Duration(resp.HeartbeatIntervalSeconds) * time.Second
		a.mu.Unlock()
	}
	return nil
}

// Heartbeat 报一次心跳。
func (a *Agent) Heartbeat(ctx context.Context) error {
	body := control.HeartbeatRequest{
		NodeID:    a.cfg.NodeID,
		SessionID: a.session,
		Metrics:   a.metrics(),
	}
	var resp control.HeartbeatResponse
	return a.post(ctx, control.PathHeartbeat, body, &resp)
}

// Run 注册 + 周期心跳,直到 ctx 被取消。
//
// ⚠️ **这是节点侧唯一的长期循环** —— 它负责:
//   - 启动时注册;
//   - 之后每个心跳间隔心跳一次;
//   - 主控不认识我们(404)⇒ **重新注册**;
//   - 出错 ⇒ **指数退避**重试(有上限),不许把主控打爆。
func (a *Agent) Run(ctx context.Context) error {
	registered := false
	backoff := initialBackoff
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !registered {
			err := a.Register(ctx)
			if err != nil {
				// ⚠️ **出错要通知调用方** —— 否则节点连不上主控时会每 30s 静默重试,
				// 运维零抓手(密钥配错 ⇒ 401/403 也是这样静默失败)。
				a.reportError(err)
				if werr := a.wait(ctx, backoff); werr != nil {
					return werr
				}
				backoff = nextBackoff(backoff)
				continue
			}
			registered = true
			backoff = initialBackoff
		} else {
			err := a.Heartbeat(ctx)
			if errors.Is(err, ErrUnknownNode) {
				// ⚠️ **主控重启了(或我们换了节点名)** —— 下一轮重新注册。
				registered = false
				continue
			}
			if err != nil {
				// ⚠️ **出错要通知调用方** —— 同上。
				a.reportError(err)
				if werr := a.wait(ctx, backoff); werr != nil {
					return werr
				}
				backoff = nextBackoff(backoff)
				continue
			}
			backoff = initialBackoff
		}
		if werr := a.wait(ctx, a.currentInterval()); werr != nil {
			return werr
		}
	}
}

// reportError 把错误交给调用方。
//
// ⚠️ **agent 自己不写日志** —— 怎么记由调用方决定(见 Config.OnError)。
// ⚠️ **404 不走这里** —— 重新注册是正常流程,不是错误。
func (a *Agent) reportError(err error) {
	if a.cfg.OnError == nil || err == nil {
		return
	}
	a.cfg.OnError(err)
}

// currentInterval 读当前生效的心跳间隔。
func (a *Agent) currentInterval() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.interval
}

// metrics 取业务指标;没有来源就返回 nil。
func (a *Agent) metrics() map[string]int64 {
	if a.cfg.Metrics == nil {
		return nil
	}
	return a.cfg.Metrics()
}

// post 发一次请求。
func (a *Agent) post(ctx context.Context, path string, body, out any) error {
	buf, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("agent: 编码请求体失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.MasterURL+path, bytes.NewReader(buf))
	if err != nil {
		return fmt.Errorf("agent: 造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	// ⚠️ **密钥只在请求头里** —— 不进 URL、不进 body、不进日志、不进错误文本。
	req.Header.Set("Authorization", "Bearer "+a.cfg.Secret)
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("agent: 请求主控失败: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrUnknownNode
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("agent: 主控拒绝了请求(状态码 %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// ⚠️ **不回显响应体** —— 主控的响应体不该被原样带回错误文本。
		return fmt.Errorf("agent: 主控返回状态码 %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("agent: 解析主控响应失败: %w", err)
	}
	return nil
}

// newSessionID 生成一个随机的 session id。
func newSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("agent: 生成 session id 失败: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// nextBackoff 把退避翻倍(有上限)。
func nextBackoff(cur time.Duration) time.Duration {
	next := cur * 2
	if next > maxBackoff {
		return maxBackoff
	}
	return next
}

// waitCtx 按 ctx 定时等待。
func waitCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
```

### 3.5 `cmd/control/main.go`（新建）

```go
// Command control 是 gptrgtry 的「控制面」入口:节点注册中心 + 节点侧注册客户端。
//
// 用法:
//
//	control [-config path] master [开关]
//	control [-config path] agent [开关]
//
// ⚠️ **凭据只从命令行、环境变量或配置文件的 ${NAME} 引用来。**
// ⚠️ **主控的密钥表来自 -secrets-file** —— 那个文件是**凭据文件**,
// 不许入库,权限自己收紧。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gptrgtry/internal/cliconf"
	"gptrgtry/internal/control"
	"gptrgtry/internal/control/agent"
	"gptrgtry/internal/control/master"
)

// 子命令名。
const (
	cmdMaster = "master"
	cmdAgent  = "agent"
)

// 默认监听地址。
//
// ⚠️ **默认只听回环** —— 多节点部署要显式写 -addr=0.0.0.0:9000。
const defaultAddr = "127.0.0.1:9000"

// options 是全部开关。
type options struct {
	// master
	addr        string
	secretsFile string
	interval    time.Duration
	ttl         time.Duration
	grace       time.Duration

	// agent
	masterURL string
	nodeID    string
	secret    string
	nodeAddr  string
}

// command 是一次解析的结果。
type command struct {
	name string
	opts options
}

func main() {
	os.Exit(exitCode(os.Args[1:], os.Stdout, os.Stderr))
}

// exitCode 是 main 的可测版本:返回进程退出码,而不是直接 os.Exit。
func exitCode(args []string, stdout io.Writer, stderr io.Writer) int {
	cmd, err := parseCommand(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 2
		}
		if errors.Is(err, errUsage) {
			fmt.Fprintln(stderr, "error:", err)
			printUsage(stderr)
			return 2
		}
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cmd, stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

// errUsage 表示「用法不对」—— 打印用法,退出码 2。
var errUsage = errors.New("用法不对")

// printUsage 打印用法。
func printUsage(w io.Writer) {
	fmt.Fprintln(w, "用法:")
	fmt.Fprintln(w, "  control [-config path] master [开关]")
	fmt.Fprintln(w, "  control [-config path] agent [开关]")
}

// parseCommand 解析命令行。
//
// ⚠️ **两个子命令各用各的开关表** —— 共用一张会让 master 也认 -secret。
func parseCommand(args []string, out io.Writer) (*command, error) {
	configPath, rest, err := cliconf.SplitConfigArg(args)
	if err != nil {
		return nil, err
	}
	if len(rest) == 0 {
		return nil, fmt.Errorf("%w: 要给子命令 %s / %s", errUsage, cmdMaster, cmdAgent)
	}
	cmd := &command{name: rest[0]}
	rest = rest[1:]

	fs := flag.NewFlagSet("control", flag.ContinueOnError)
	fs.SetOutput(out)
	switch cmd.name {
	case cmdMaster:
		registerMasterFlags(fs, &cmd.opts)
	case cmdAgent:
		registerAgentFlags(fs, &cmd.opts)
	default:
		return nil, fmt.Errorf("未知子命令 %q(可用:%s / %s)", cmd.name, cmdMaster, cmdAgent)
	}

	parseArgs := rest
	if configPath != "" {
		fileArgs, err := cliconf.ConfigFileArgs(configPath)
		if err != nil {
			return nil, err
		}
		parseArgs = append(fileArgs, rest...)
	}
	if err := fs.Parse(parseArgs); err != nil {
		return nil, err
	}
	return cmd, nil
}

// registerMasterFlags 定义 master 的开关。
func registerMasterFlags(fs *flag.FlagSet, o *options) {
	fs.StringVar(&o.addr, "addr", defaultAddr, "主控监听地址;多节点部署要写 0.0.0.0:9000")
	fs.StringVar(&o.secretsFile, "secrets-file", "", "节点密钥表文件(一行一个 `节点名=密钥`);⚠️ 凭据文件,不许入库")
	fs.DurationVar(&o.interval, "heartbeat-interval", control.DefaultHeartbeatInterval, "要求节点心跳的间隔")
	fs.DurationVar(&o.ttl, "ttl", control.DefaultTTL, "超过多久没心跳算过期(必须大于心跳间隔)")
	fs.DurationVar(&o.grace, "grace", control.DefaultGrace, "过期之后再宽限多久判死")
}

// registerAgentFlags 定义 agent 的开关。
func registerAgentFlags(fs *flag.FlagSet, o *options) {
	fs.StringVar(&o.masterURL, "master", "", "主控地址(如 http://10.0.0.1:9000)")
	fs.StringVar(&o.nodeID, "node-id", "", "本节点的稳定名;留空 = 取主机名")
	fs.StringVar(&o.secret, "secret", "",
		"节点注册密钥;⚠️ 建议写 -secret=${NAME} 走配置文件,别直接敲在命令行上(ps 看得见)")
	fs.StringVar(&o.nodeAddr, "node-addr", "", "本节点自己的监听地址(报给主控)")
}

// run 按子命令分发。
func run(ctx context.Context, cmd *command, stdout io.Writer, stderr io.Writer) error {
	switch cmd.name {
	case cmdMaster:
		return runMaster(ctx, cmd, stdout)
	case cmdAgent:
		return runAgent(ctx, cmd, stdout, stderr)
	}
	return fmt.Errorf("未知子命令 %q", cmd.name)
}

// runMaster 跑主控。
func runMaster(ctx context.Context, cmd *command, stdout io.Writer) error {
	secrets, err := loadSecrets(cmd.opts.secretsFile)
	if err != nil {
		return err
	}
	reg, err := master.New(master.Options{
		HeartbeatInterval: cmd.opts.interval,
		TTL:               cmd.opts.ttl,
		Grace:             cmd.opts.grace,
	})
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           master.NewServer(reg, secrets).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ln, err := net.Listen("tcp", cmd.opts.addr)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "控制面已启动: %s\n", ln.Addr())

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// runAgent 跑节点侧的注册客户端。
func runAgent(ctx context.Context, cmd *command, stdout io.Writer, stderr io.Writer) error {
	a, err := agent.New(agent.Config{
		MasterURL: cmd.opts.masterURL,
		NodeID:    cmd.opts.nodeID,
		Secret:    cmd.opts.secret,
		Addr:      cmd.opts.nodeAddr,
		Version:   "control/1",
		// ⚠️ **必须接上 OnError** —— agent 自己不写日志(见 agent.Config.OnError),
		// 不接的话节点连不上主控时只会每 30s 静默重试,**运维零抓手**
		// (密钥配错 ⇒ 401/403 也是这样静默失败)。
		//
		// ⚠️ **错误文本里不回显凭据** —— agent 给的 err 已保证不含密钥/邮箱,
		// 原样打出来即可,**不要**把响应体或密钥拼进去。
		OnError: func(err error) {
			fmt.Fprintf(stderr, "控制面: 节点 %s 出错: %v\n", cmd.opts.nodeID, err)
		},
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "节点 %s 开始向 %s 注册\n", cmd.opts.nodeID, cmd.opts.masterURL)
	return a.Run(ctx)
}

// loadSecrets 读「节点名 → 密钥」表。
//
// ⚠️ **格式**:一行一个 `节点名=密钥`;# 开头是注释;空行跳过。
// ⚠️ **这个文件是凭据文件** —— 不许入库,权限自己收紧。
func loadSecrets(path string) (map[string]string, error) {
	if path == "" {
		return nil, errors.New("master 需要 -secrets-file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读密钥文件 %s 失败: %w", path, err)
	}
	out := map[string]string{}
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, sec, ok := strings.Cut(line, "=")
		id = strings.TrimSpace(id)
		sec = strings.TrimSpace(sec)
		if !ok || id == "" || sec == "" {
			return nil, fmt.Errorf("密钥文件第 %d 行不是 `节点名=密钥`", i+1)
		}
		out[id] = sec
	}
	if len(out) == 0 {
		return nil, errors.New("密钥文件里没有节点")
	}
	return out, nil
}
```

### 3.6 `config/control.example.conf`（新建）

```
# control 的配置文件模板。
#
# 用法:control -config config/local.conf master
#       control -config config/local.conf agent
#
# 格式:一行一个开关,写成 -开关=值(与命令行用同一个开关名)。
#   - `#` 开头是注释,空行忽略。
#   - ⚠️ **只认 `-开关=值`** —— 写成 `-开关 值`(空格分隔)会被当成一个整体的开关名。
#   - 值里可以写 ${NAME},解析时换成环境变量的值。
#
# ⚠️ 这份是模板:大部分行是注释掉的,按你实际用的那一套取消注释。
# ⚠️ 填好的文件(config/local.conf)不要提交 —— 里面有口令。
# ⚠️ **两个子命令各用各的开关表** —— master 不认 agent 的开关,反之亦然。

# ─────────────────────────────────────────────────────────────
# master(节点注册中心)
# ─────────────────────────────────────────────────────────────

# 监听地址。默认 127.0.0.1:9000(只听回环)。
# ⚠️ **多节点部署要写 0.0.0.0:9000**,并且前面有防火墙/白名单兜着。
#-addr=0.0.0.0:9000

# 节点密钥表文件。一行一个 `节点名=密钥`。
# ⚠️ **这是凭据文件** —— 不许入库,权限自己收紧(chmod 600)。
# ⚠️ 这个路径写进配置文件是安全的(路径不是凭据),**密钥本身不要写在这里**。
# ⚠️ **密钥表里的「节点名」必须与节点自己的 -node-id 一致** ——
# 不一致的话主控会回 403(node_id 与密钥不匹配),节点永远注册不上。
#-secrets-file=config/control.secrets

# 要求节点心跳的间隔 / 超过多久没心跳算过期 / 过期后宽限多久判死。
# ⚠️ **ttl 必须大于 heartbeat-interval** —— 否则构造期就报错。
#-heartbeat-interval=10s
#-ttl=30s
#-grace=30s

# ─────────────────────────────────────────────────────────────
# agent(节点侧)
# ─────────────────────────────────────────────────────────────

# 主控地址。
#-master=http://10.0.0.1:9000

# 本节点的稳定名。留空 = 取主机名。
# ⚠️ **必须与主控密钥表里的同名条目一致** —— 不一致主控回 403。
#-node-id=node-a

# ⚠️ **注册密钥走 ${NAME} 展开** —— 别把明文写在这里。
# ⚠️ 直接写在命令行上会被 `ps` 看到。
#-secret=${CONTROL_SECRET}
```

### 3.7 不许改清单

- ❌ `internal/pool/**` · `internal/token/**` · `internal/usage/**` · `internal/gateway/**` —— 一个字节都不许动（**D10**）。
- ❌ `cmd/gateway/**` —— 一个字节都不许动（**D11**）。
- ❌ `docs/gateway-ops.md` —— 那是 `cmd/gateway` 的手册；`control` 的命令**不许**写进去
  （P4-11 的验收写死「手册里出现的每条命令都能在 `cmd/gateway` 的子命令表里找到」）。
- ❌ `internal/cliconf/**` —— 现成的够用。

---

## 四、端到端链路

### 4.1 节点上线

```
control agent ──POST /control/v1/nodes/register(节点名, session, 地址, 版本)──▶ 主控
                                                                          ├─ 校验 Bearer 密钥
                                                                          ├─ 校验 node_id 与密钥一致
                                                                          ├─ 目录 upsert(状态 healthy)
                                                                          ◀─200 {node_id, heartbeat_interval_seconds, ttl_seconds}
control agent ──(按主控给的间隔)──POST /control/v1/nodes/heartbeat──▶ 主控
                                                                          ├─ 校验密钥 + node_id
                                                                          ├─ 目录里找 node_id + session
                                                                          │   └─ 找不到 ⇒ 404(「请重新注册」)
                                                                          ├─ 更新 LastHeartbeat / 指标
                                                                          ◀─200 {ok, heartbeat_interval_seconds}
```

### 4.2 节点失联

```
主控: 距最后一次心跳 > ttl          ⇒ suspect(宽限中)
主控: 距最后一次心跳 > ttl + grace  ⇒ lost
⚠️ **lost 不触发任何动作** —— 账号租约的回收只认租约自己的 TTL(D3,落在 P5-3)
```

### 4.3 主控重启

```
主控重启 ⇒ 目录全空(内存,D2)
节点下一次心跳 ⇒ 404 ⇒ agent 重新注册 ⇒ 目录自己长回来
⚠️ 中间有个 ≤ 一个心跳间隔的空窗 —— 这段时间没有任何账号被锁住(D3)
```

### 4.4 节点计划内下线

```
节点在心跳里带 draining=true ⇒ 主控把状态标成 draining(终态,不再被扫成 suspect/lost)
节点停止心跳 ⇒ 目录里留着这条 draining 记录(运维看得到「它是主动走的」)
节点重启 ⇒ 重新注册 ⇒ 回到 healthy
```

---

## 五、用例表

| 用例 | 性质 | 断言 |
|---|---|---|
| **T51.1** | 注册 | 注册一个节点 ⇒ 列表里有它、状态 `healthy`、地址与版本都在 |
| **T51.2** | 注册幂等 | **同一个 `node_id` 换 `session_id` 再注册** ⇒ **不报错**、列表里**还是一条**、session 已更新 |
| **T51.3** | 心跳 | 心跳一次 ⇒ `LastHeartbeat` 前移、状态仍 `healthy` |
| **T51.4** | 状态机 | 固定时钟推过 TTL ⇒ `suspect`；推过 TTL+Grace ⇒ `lost` |
| **T51.5** | session 不符 | 心跳的 `session_id` 与注册的不一致 ⇒ **404** |
| **T51.6** | 主动下线 | 心跳带 `draining=true` ⇒ 状态 `draining`；再推过 TTL+Grace ⇒ **仍是 `draining`**（终态） |
| **T51.7** | 排序 | 注册三个乱序的节点 ⇒ 列表按 `node_id` 升序 |
| **T51.8** | 鉴权 | 错密钥 ⇒ **401**；正确密钥 + **别的 `node_id`** ⇒ **403**；没带 `Authorization` ⇒ **401**。⚠️ **注册与心跳两条路径都要测** —— 心跳那处的 `node_id` 校验是「拿着 A 的密钥不能冒充 B」的**唯一**防线（`session_id` 会随节点列表泄露给任意已鉴权节点，当不了第二因子） |
| **T51.9** | 目录清空 | 换一个空目录 ⇒ 心跳 ⇒ **404** ⇒ agent 重新注册 |
| **T51.10** | agent 循环 | 对着假主控跑 `Run`：注册一次 ⇒ 之后周期心跳；假主控回 404 ⇒ **重新注册**；假主控挂掉 ⇒ **退避重试**（等待时长递增且有上限）。⚠️ **401 与 403 都要有独立用例**（403 = 「节点名与密钥不匹配」，是最常见的部署事故）；⚠️ **出错必须能通知调用方**（`Config.OnError`）—— 否则节点连不上主控时会每 30s 静默重试、运维零抓手；⚠️ **`MasterURL` 带尾斜杠要能正常工作**（否则 ServeMux 301 ⇒ POST 降级 ⇒ 405 ⇒ 节点永远注册不上） |
| **T51.11** | 构造期校验 | `TTL <= HeartbeatInterval` ⇒ `master.New` **直接报错**；⚠️ **`MasterURL` 全是斜杠** ⇒ `agent.New` **直接报错**（**先裁斜杠、再判空** ⇒ 只由斜杠组成的地址裁完是空地址，不能放行）|
| **T51.12** | 凭据卫生 | 错误文本里**不出现**注册密钥（逐条断言：鉴权失败、主控 4xx、连接失败） |
| **T51.13** | 主控自检 | `GET /control/v1/health` ⇒ 200 且带节点数 |
| **T51.14** | 端到端 | `cmd/control master` 起真服务器 + `cmd/control agent` 跑起来 ⇒ 主控的列表里有那个节点 |
| **T51.15** | agent 出错的**可见性** | 假主控的注册路径回 **500** ⇒ 跑 `control agent` ⇒ **stderr 上出现出错行**(不是静默重试)。⚠️ **出错行里不许出现注册密钥**。⚠️ **404 不算错** —— 404 是「请重新注册」的正常流程,**不该**因此报错 |

---

## 六、变异表

### 6.1 变异（每条都要能**红在指定用例上**）

| # | 变异点 | 应红的用例 |
|---|---|---|
| **P51-M1** | `Registry.Sweep` 里把 `age > r.opts.TTL+r.opts.Grace` 改成 `age > r.opts.TTL` | T51.4 |
| **P51-M2** | `Registry.Heartbeat` 里把 `info.SessionID != req.SessionID` 这个条件去掉 | T51.5 |
| **P51-M3** | `Registry.Heartbeat` 里把 `req.Draining` 分支删掉 | T51.6 |
| **P51-M4** | `Server.authenticate` 里把「密钥不匹配 ⇒ 401」改成「放行」 | T51.8 |
| **P51-M5** | `Server.handleRegister` 里把 `req.NodeID != caller ⇒ 403` 的判断去掉 | T51.8 |
| **P51-M6** | `Agent.Run` 里把 `registered = false`（404 分支）删掉 | T51.10 |
| **P51-M7** | `master.New` 里把 `o.TTL <= o.HeartbeatInterval` 的报错去掉 | T51.11 |
| **P51-M8** | `Registry.Register` 里改成「同 `node_id` 已存在就报错」而不是 upsert | T51.2 |
| **P51-M10** | `Server.handleHeartbeat` 里把 `req.NodeID != caller ⇒ 403` 的判断去掉 | T51.8（**新增的心跳子用例**） |
| **P51-M12** | `agent.New` 里把 `strings.TrimRight(cfg.MasterURL, "/")` 删掉 | T51.10（**尾斜杠用例**） |
| **P51-M13** | `agent.Run` 里把 `a.reportError(err)` 去掉 | T51.10（**OnError 通知用例**） |
| **P51-M14** | `runAgent` 里把 `OnError` 那段接线去掉 | T51.15（**stderr 出错行**） |
| **P51-M15** | `agent.New` 里把判空挪回 `TrimRight` **之前** | T51.11（**斜杠地址用例**） |

### 6.2 硬约束（**与前几卡同款**）

- 变异必须**真的让测试变红**，而且**红在指定用例上**。
- ⚠️ **编译失败或 panic 算「假红」** —— 那说明变异点写错了（引用了不存在的标识符），要重写这条变异。
- ⚠️ **锚点必须逐字且唯一** —— 短片段会命中注释里的同一段话；要锚在**代码**上。
- ⚠️ **还原不许用 `git checkout --`** —— 要**重新拷一份干净的**文件再拷回去。

### 6.3 故意**不**设的变异

- **不设**「把 `subtle.ConstantTimeCompare` 换成 `==`」—— 行为上**测不出来**（两个都是对的），那是**假变异**。
- **不设**「把 `Sweep` 里的 `draining` 跳过删掉」—— 它会被 T51.6 的后半段覆盖（同一处逻辑，已由 P51-M3 的邻选用例覆盖），不重复。

---

## 七、下游义务

| 义务 | 归属卡 | 内容 |
|---|---|---|
| **D1 的落地**（PostgreSQL 实现：`internal/pool` / `internal/token` / `internal/usage`） | **P5-3** | 按 **D1** 的选型与理由实现；SQLite 实现保留 |
| **租约按 TTL 回收**（节点失联后账号不被永久占死） | **P5-3** | 按 **D3**：判据只有 `lease_expires_at`；**不许**把「节点状态」当成回收依据 |
| **网关进程自己就是节点** | **P5-2** | 把 `internal/control/agent` 挂进 `cmd/gateway serve`（**本卡不提前做**，见 **D11**） |
| **密钥分发与轮换的流程** | **P5-4** | 沿用本卡的**注入方式**（环境变量 / `${NAME}` / 不入库的凭据文件）；**不许另起一套** |
| **`control` 的运维手册** | **P5-2** 或另开卡 | `docs/gateway-ops.md` **只写 `cmd/gateway` 的命令** ⇒ `control` 的手册**另写一份**，别塞进去 |

---

## 八、Task

### Task 1: `internal/control/protocol.go` + `internal/control/master/` —— 协议与主控

**Files:**
- Create: `internal/control/protocol.go`
- Create: `internal/control/master/registry.go`
- Create: `internal/control/master/server.go`
- Test: `internal/control/master/registry_test.go`
- Test: `internal/control/master/server_test.go`

**Interfaces:**
- Consumes: 无（本卡的第一块，不依赖任何已有包）。
- Produces:
  - `control.NodeInfo` / `control.RegisterRequest` / `control.RegisterResponse` / `control.HeartbeatRequest` / `control.HeartbeatResponse` / `control.NodeListResponse`
  - `control.PathRegister` / `control.PathHeartbeat` / `control.PathNodes` / `control.PathHealth`
  - `control.StateHealthy` / `control.StateSuspect` / `control.StateLost` / `control.StateDraining`
  - `control.DefaultHeartbeatInterval` / `control.DefaultTTL` / `control.DefaultGrace`
  - `master.New(opts Options) (*Registry, error)` / `(*Registry).Register` / `(*Registry).Heartbeat` / `(*Registry).Sweep` / `(*Registry).List` / `(*Registry).Get` / `(*Registry).Options`
  - `master.NewServer(reg *Registry, secrets map[string]string) *Server` / `(*Server).Handler() http.Handler`
  - `master.ErrUnknownNode` / `master.ErrInvalidNode`

- [ ] **Step 1: 写 `internal/control/protocol.go`** —— 照 §3.1 **逐字**抄。
- [ ] **Step 2: 写 `internal/control/master/registry.go`** —— 照 §3.2 **逐字**抄。
- [ ] **Step 3: 写 `internal/control/master/server.go`** —— 照 §3.3 **逐字**抄。
- [ ] **Step 4: 写 `registry_test.go`** —— 覆盖 **T51.1~T51.7、T51.11**：
  用一个**可推进的固定时钟**（`Now: func() time.Time { return cur }`，测试里 `cur = cur.Add(...)`），
  **不许 `time.Sleep`**；断言要**非恒真**（例如 T51.4 要断言状态**先**是 suspect **再**是 lost，不能只断言一个）。
- [ ] **Step 5: 写 `server_test.go`** —— 覆盖 **T51.8、T51.9、T51.12、T51.13**：
  用 `net/http/httptest` 起假主控；**密钥一律用占位值**（`test-control-secret`）；
  T51.12 要**逐条**断言错误文本里**不出现**那个密钥（**断言真实值不出现，不要断言「*** 出现没出现」**）。
  ⚠️ **T51.8 必须覆盖「注册」与「心跳」两条路径** —— 心跳那处的 `node_id` 校验是唯一防线，
  只测注册路径的话**删掉心跳那处校验整套测试仍然全绿**（实测过 ⇒ 那是假覆盖）。
  ⚠️ **还要测请求体上限**：POST 一个超过 `maxBodyBytes` 的 body ⇒ **400**（不是 500、不是连接被掐断）。
- [ ] **Step 6: 跑测试**：
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./internal/control/... -count=1
  ```
  ⇒ **必须全绿**。
- [ ] **Step 7: 变异自证** —— 按 §6.1 跑 **P51-M1~P51-M5、P51-M7、P51-M8**（本 Task 能覆盖的），
  每条：改坏 ⇒ 目标用例红 ⇒ **重新拷一份干净文件还原**（**不许 `git checkout --`**）⇒ 贴出**锚点命中数 == 1**。
  ⚠️ **编译失败或 panic 算假红** ⇒ 重写那条变异。
- [ ] **Step 8: 提交**：
  ```bash
  git add -- internal/control/protocol.go internal/control/master/registry.go internal/control/master/server.go \
             internal/control/master/registry_test.go internal/control/master/server_test.go
  git commit -m "feat(control): 节点注册协议 + 主控侧节点目录与状态机"
  ```

### Task 2: `internal/control/agent/` —— 节点侧的注册客户端

**Files:**
- Create: `internal/control/agent/agent.go`
- Test: `internal/control/agent/agent_test.go`

**Interfaces:**
- Consumes: Task 1 的 `control.RegisterRequest` / `control.RegisterResponse` / `control.HeartbeatRequest` / `control.HeartbeatResponse` / `control.PathRegister` / `control.PathHeartbeat` / `control.DefaultHeartbeatInterval`。
- Produces:
  - `agent.New(cfg Config) (*Agent, error)`
  - `(*Agent).Register(ctx) error` / `(*Agent).Heartbeat(ctx) error` / `(*Agent).Run(ctx) error` / `(*Agent).SessionID() string`
  - `agent.ErrUnknownNode`
  - `agent.Config`（字段：`MasterURL` / `NodeID` / `Secret` / `Addr` / `Version` / `HeartbeatInterval` / `Metrics` / `HTTPClient` / `Wait` / `Now`）

- [ ] **Step 1: 写 `internal/control/agent/agent.go`** —— 照 §3.4 **逐字**抄。
- [ ] **Step 2: 写 `agent_test.go`** —— 覆盖 **T51.10、T51.12**：
  - 用 `httptest` 起**假主控**（可用 Task 1 的 `master.NewServer` 起一个真的，但那会让 Task 2 依赖 Task 1 的行为 ——
    **两样都做**：一个用假主控测协议细节，一个用真主控测端到端）；
  - **`Wait` 注入成「立刻返回」** ⇒ **不 sleep**；但要**记录**每次等待的时长 ⇒ 断言退避是 **1s → 2s → 4s … 封顶 30s**；
  - 断言 **404 ⇒ 重新注册**（数一下注册次数）。
- [ ] **Step 3: 跑测试**：
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./internal/control/... -count=1
  ```
  ⇒ **必须全绿**。
- [ ] **Step 4: 变异自证** —— 跑 **P51-M6**（`registered = false` 删掉 ⇒ T51.10 红）；
  还原**重新拷一份干净的**。
- [ ] **Step 5: 提交**：
  ```bash
  git add -- internal/control/agent/agent.go internal/control/agent/agent_test.go
  git commit -m "feat(control): 节点侧注册客户端(注册 + 心跳 + 退避重试)"
  ```

### Task 3: `cmd/control/` + `config/control.example.conf` —— 把两边跑起来

**Files:**
- Create: `cmd/control/main.go`
- Create: `cmd/control/main_test.go`
- Create: `config/control.example.conf`

**Interfaces:**
- Consumes: Task 1 的 `master.New` / `master.NewServer` / `master.Options`；Task 2 的 `agent.New` / `agent.Config`。
- Produces: `cmd/control` 二进制，两个子命令 `master` / `agent`。

- [ ] **Step 1: 写 `cmd/control/main.go`** —— 照 §3.5 **逐字**抄。
- [ ] **Step 2: 写 `config/control.example.conf`** —— 照 §3.6 **逐字**抄。
- [ ] **Step 3: 写 `main_test.go`** —— 覆盖 **T51.14** 与几条命令行口径：
  - `parseCommand` 的子命令解析：没给子命令 ⇒ `errUsage`（退出码 **2**）；未知子命令 ⇒ 退出码 **1**；
  - **两个子命令各用各的开关表** ⇒ `master` **不认** `-secret`、`agent` **不认** `-secrets-file`；
  - `loadSecrets`：注释行与空行跳过；**格式不对的行报错**；空文件报错；
  - 端到端：`master` 起真服务器 → `agent` 注册进去 ⇒ 主控列表里有那个节点（**用 `httptest` 或临时端口，别占固定端口**）。
- [ ] **Step 4: 跑测试**：
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go vet ./... && env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
  ```
  ⇒ **必须全绿**（26+ 包）。
- [ ] **Step 5: 提交**：
  ```bash
  git add -- cmd/control/main.go cmd/control/main_test.go config/control.example.conf
  git commit -m "feat(control): control 子命令(master 注册中心 / agent 注册客户端)"
  ```

---

## 九、明确不做

- 不换存储实现（**P5-3**）。
- 不动 `cmd/gateway`（**P5-2** 才把 agent 挂进 `serve`）。
- 不做配置下发（**P5-2**）、不做跨节点账号分配（**P5-3**）、不做远程管理面（**P5-4**）。
- 不做主控高可用、不做节点间直连。
- 不写 `control` 的运维手册（**P5-2** 或另开卡）。
- 不实现手机短信验证码。

---

## 十、协调方订正与验证记录

### 第一轮（落盘前的自查 + 仓库外副本实测）

- **方案的形状**：三张卡、三个 Task（协议+主控 / 节点侧客户端 / cmd）。
  ⚠️ **Task 1 单独交付时是能编译、能过测的**（不依赖 Task 2/3）⇒ 不会踩 P4-9「§3.1 不自足」那个坑。
- **自查出的要点**（已写进正文）：
  ① **租约回收不靠节点状态**（**D3**）—— 这是本卡最要紧的一条；
  ② **状态由主控算，节点不许自报**（**D5**）；
  ③ **`node_id` 与密钥必须一致**（**D7**）—— 否则能冒充别的节点；
  ④ **两个子命令各用各的开关表**（**D11**）—— 不重复 P4-11 评审的 M596 那个毛病；
  ⑤ **TTL <= 心跳间隔 ⇒ 构造期报错**（**D9**）。
- ⚠️ **本卡方案与已有卡片的边界**（自查时确认过）：
  - P5-3 的坑写「本卡换共享存储时要一并覆盖 `internal/token` / `internal/usage`」⇒ **P5-1 拍板（P5-3 落地）**；
  - P5-4 的坑写「管理密钥的下发与轮换要和配置下发共用同一套密钥分发办法」⇒ **P5-1 把「注入方式」定死**，流程留给 P5-4；
  - P4-8 §七 写「P5-1（共享存储）」⇒ **本卡拍板存储选型**，但**共享存储的实现不在本卡**。
- **实测**（仓库外副本 `D:/tmp/p51` = `git archive HEAD` 的干净副本，**用完即删**、**没用 `git checkout --`**）：
  1. 把 §3.1~§3.5 的**五个 go 代码块**按顺序抽成 5 个文件写进副本
     （`internal/control/protocol.go`、`internal/control/master/registry.go`、
     `internal/gateway` 无关的 `internal/control/master/server.go`、`internal/control/agent/agent.go`、
     `cmd/control/main.go`）+ §3.6 的配置文件模板
     ⇒ `go build ./...` **rc=0**、`go vet ./internal/control/... ./cmd/control/...` **rc=0**（**无告警**）；
  2. **自写冒烟测试**（临时，**不入库**）覆盖关键语义：注册 ⇒ upsert（同一 `node_id` 换 `session_id`
     **不报错、还是一条**）、心跳推进 `LastHeartbeat`、**session 不符 ⇒ `ErrUnknownNode`**、
     **推过 TTL ⇒ `suspect`、推过 TTL+Grace ⇒ `lost`**、**`draining` 是终态**、
     `TTL <= HeartbeatInterval` ⇒ **构造期报错**、
     **错密钥 ⇒ 401 / 无密钥 ⇒ 401 / `node_id` 与密钥不匹配 ⇒ 403 / session 不符 ⇒ 404**、
     **agent 收到 404 ⇒ 重新注册**（数注册次数）⇒ **全绿**；
  3. ⚠️ **抓到一个真 bug（本方案自己写出来的）** —— `Options.withDefaults` 里把 `Grace` 的零值兜底写成
     `if o.Grace < 0` ⇒ **零值时宽限是 0 而不是默认 30 秒** ⇒ 节点一过 TTL 就**直接判死**，
     冒烟测试里「31 秒后应为 `suspect`」拿到的是 `lost`
     ⇒ **已改成 `if o.Grace <= 0`**，并在 `Options.Grace` 的注释里写明「零值 = 用默认值」与这条的来历。
     ⚠️ **这条正是「参考实现要先在仓库外跑一遍」的价值** —— 只做编译是抓不到它的；
  4. **端到端跑真二进制**（`control master` 起真服务器 + `control agent` 注册进去）：
     节点表里出现该节点、状态 `healthy`、地址与版本都对；等 12 秒后 `last_heartbeat` **前移**；
     `-config local.conf` 里写 `-secret=${CTL_SECRET}` **展开可用**（`n2` 用环境变量里的密钥注册成功）；
     **错密钥 ⇒ 401**；`GET /control/v1/health` **不鉴权**也能回节点数；
  5. **临时进程全部 kill 掉**（`controlbin` 计数归零）、**临时目录用完即删** ⇒ **不入库**。

### 第二轮（Task 1 交回后的独立验收 —— 不信报告，只信命令）

Task 1 实现者交回（`61d9c07` 实现 / `98eaafa` 补测 / `14214ee` 报告）后，协调方**自己重跑**了一遍验收：

- **改动范围**：`git show --stat` ⇒ **只有 5 个允许的文件** + 报告，**没越界**；
- **构建/静态检查/测试**：`env -u OPENAI_* go build ./...` rc=0、`go vet ./...` rc=0、
  `go test ./... -count=1` **29 个包全 ok**；
- **索引版格式**：`git show :<file> | gofmt -d` 对 5 个文件**全部为空**（干净）；
- **凭据残留**：对 `internal/control/` 与报告扫真实邮箱域 / `sk-` / `eyJ` 字面量 ⇒ **零命中**；
- **变异自证**：协调方**自己**把 P51-M1/M2/M3/M4/M5/M7/M8 逐条打坏（还原一律用仓库外 pristine 副本 `cp` 回去，
  **没用 `git checkout --`**）⇒ **7 条全部红在指定用例上**，且**没有编译失败 / panic 的假红**。
  ⚠️ **协调方自己写的 P51-M5 第一版是假红**（把 `if req.NodeID != caller` 整块删掉 ⇒
  Go 报 `declared and not used: caller` ⇒ 编译失败）⇒ **重写为 `if req.NodeID != caller && false`
  （短路掉判断但保留 `caller` 的使用）** 后才红在 `TestServerAuth` 上。
  ⇒ **教训：「变异自证」本身也要被复核** —— 假红不一定是实现没被测到，**也可能是变异写坏了**。

#### 本轮订正方案：§3.2 的 gofmt 空格（**代码一个字未动**）

- 实现者报了一条顾虑：brief / 方案 §3.2 的参考实现里 `HeartbeatResponse{OK: true, ...}` 的**对齐空格与 `gofmt` 不符**
  ⇒ 它对 `registry.go` 跑了一次 `gofmt -w`（**纯空白、零逻辑**）。
- 协调方逐字比对（sha1）后确认：**仓库交付版是 gofmt 正确的那个**，**方案里的参考实现是手写的、格式不合规**
  ⇒ 属**方案自身的瑕疵**，不是实现的偏差 ⇒ 按「先订正方案、再修代码」的次序，
  **只把方案 §3.2 那一行的空格改成 gofmt 的样子**（**仓库代码一个字未动**）。
- 订正后复校：§3.1 / §3.2 / §3.3 三份参考实现与交付文件**逐字一致**（sha1 全等），
  卡片「执行细则」也已按新方案**重新逐字内联**并复校 sha1 一致。

#### 本轮明确**不**改参考实现的顾虑（留给评审判定）

实现者另报了「`List()`/`Get()` 是『Sweep 一次 → 再加锁读』两步 ⇒ 并发下状态可能晚一个扫描间隔」。
协调方**先不改**：那是**方案 §3.2 参考实现的原样**，且目录是**活性视图**（运维读列表拿到的是一个时间点的快照，
晚一个扫描间隔无害）⇒ **改成合并加锁会偏离已验证的参考实现** ⇒ 交由评审判定是否升级为 Important。

### 第三轮（Task 1 评审后 —— **先订正方案，再修代码**）

Task 1 评审（`3143b25`）结论：**规格 ✅ / 质量「需修改」**（**0 Critical、2 Important、8 Minor**）。

#### 协调方对两条 Important 的独立复核

- **I-1（心跳路径的 `node_id` 校验零覆盖）—— 成立**。
  协调方在仓库外副本把 `handleHeartbeat` 里那 4 行 `403` 分支删掉（`caller` 改成 `_`）
  ⇒ `go test ./internal/control/master/ -count=1` **仍然全绿** ⇒ 这条护栏确实**没有任何测试**。
  ⇒ 修法：**在 `TestServerAuth` 补一条心跳子用例**（用 `node-a` 的密钥发 `node_id="node-b"` 的心跳 ⇒ 断言 403）。
- **I-2（请求体没有大小上限）—— 成立，且属**方案层面缺口** ⇒ 先订正方案**：
  §3.3 的参考实现**原样**就没有 `http.MaxBytesReader` ⇒ 若让实现者直接改，就**偏离了「逐字照抄」的基准**；
  ⇒ 正确次序是**先把上限写进 §3.3**，再让实现者照新方案改代码。
  ⇒ 改法：加 `const maxBodyBytes = 1 << 20`；注册与心跳两条路径**解码前**都做
  `r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)`；超限回 **400**（文案改成「不是合法的 JSON 或超过大小上限」）。
  ⚠️ **为什么这条不是「过度设计」**：只靠「持有合法密钥」这一层挡不住 —— 一个节点就能 POST 超大 body
  把主控内存打爆 ⇒ 主控一挂，全部节点心跳拿 404 ⇒ 重新注册风暴 ⇒ **单点故障被放大成全网故障**，
  恰恰是本卡想避免的形态。

#### 本轮同步订正的两处口径（防后面几张卡踩同一个坑）

- **§五 T51.8** 补一句：**注册与心跳两条路径都要测** —— 心跳那处校验是唯一防线
  （`session_id` 会随节点列表泄露给任意已鉴权节点，**当不了第二因子**）。
- **§6.1** 补一条新变异 **P51-M10**：`Server.handleHeartbeat` 里去掉 `req.NodeID != caller ⇒ 403` ⇒ 应红在 T51.8 的**新子用例**。
  ⚠️ **编号避开实现者自加的 P51-M9**（它那条是「把 `Grace` 兜底写成 `< 0`」⇒ 与本方案第一轮修掉的是同一个 bug）。

#### ⚠️ 本轮抓到的**我自己的两处错**

1. **brief 附六把 Task 2 / Task 3 对调了**（写「`cmd/control` 与 `internal/control/agent` 是 Task 2 / Task 3 的活」，
   而方案里是 **Task 2 = agent、Task 3 = cmd/control**）⇒ 实现者的报告照抄了 brief ⇒ 报告也跟着写反。
   ⇒ **对 Task 1 无实质影响**（Task 1 两个都不做），但 **Task 2 的 brief 必须用正确口径**。
2. **协调方先前那句「§3.1/§3.2/§3.3 与交付 sha1 全等」在 §3.2 上是错的** ——
   那是**在订正 §3.2 的空格之前**说的；订正后（`86455f9`）才全等，评审者拿的是**旧 brief 片段**做的比对。
   ⇒ **结论不变**：该修的是 brief/方案片段（它本来就不是 gofmt-clean），交付文件是对的。

### 第四轮（Task 2 评审后 —— 又一次「先订正方案，再修代码」）

> ⚠️ 本轮的**方案订正内容**在 `081d370` 已落盘；这里补记**方案自己的订正台账**（原先只记在卡片的「执行记录」里）。

- **Task 2 评审**：规格 ✅ / 质量「需修改」—— **0 Critical、2 Important、10 Minor**。
  协调方**独立复核**三条**皆成立**：
  - **I-1**：`agent_test.go` 只有 401 的用例，**403 零覆盖**（测试注释却写着「401/403」）——
    403 = 「节点名与密钥不匹配」，是最常见的部署事故。
  - **I-2**：`Run` 把注册/心跳的 `err` **全丢掉** + 包内零日志 ⇒ 节点失联时每 30s 静默重试、**运维零抓手**。
  - **M-3（升级为 Important）**：实测主控地址带尾斜杠 ⇒ `ServeMux` 301 ⇒ POST 降级 GET ⇒ **405**
    ⇒ **节点永远注册不上**，而错误文本只有「主控返回状态码 405」。
- **修法（先订正方案 §3.4，再让实现者照新方案改）**：
  ① 加 `Config.OnError func(error)` + `reportError`（**agent 自己不写日志**，怎么记由调用方决定；**404 不走这个钩子**）；
  ② `New` 里加 `strings.TrimRight(cfg.MasterURL, "/")`；
  ③ 订正「不是并发安全」的注释措辞（`Run` 不安全，但导出的 `Register`/`Heartbeat` 是安全的）。
- **§五 T51.10** 补三条口径；**§六** 新增变异 **P51-M12**（去 `TrimRight`）与 **P51-M13**（去 `reportError`）。
- **仓库外实测**：新 §3.4 `gofmt` 干净、`build`/`vet` rc=0、**尾斜杠 ⇒ 注册成功**、
  **`OnError` 确实被调用**、现有测试仍全绿。
- ⚠️ **本轮遗留的缺口（第五轮才补）**：`Config.OnError` 当时**只加在库层** ——
  **没有任何调用方用它** ⇒ `cmd/control` 这个二进制拿到的 agent **照样静默**。

### 第五轮（派发 Task 3 之前 —— 补上 `cmd/control` 的 `OnError` 接线）

- **自查发现的缺口**：§3.5 的 `runAgent` 构造 `agent.Config{…}` 时**没有接 `Config.OnError`**
  ⇒ agent 库有钩子，却**没有任何调用方用它** ⇒ 节点连不上主控时
  `control agent` 只打一行「开始向 … 注册」，然后**每 30s 静默重试**、**运维零抓手**
  ⇒ **I-2 在产品层根本没闭环**（只闭环在库层）。
  ⇒ 这与第三轮的 I-2 是**同一个缺陷的两半**：库层补了钩子，**接线那一半漏了**。
- **修法（只改方案 §3.5，代码一个字未动）**：
  ① `run` 把 `stderr` 传给 `runAgent`；
  ② `runAgent` 给 `agent.Config` 接上 `OnError` 回调，把错误写到 **stderr**。
  ⚠️ **错误文本里不回显凭据** —— agent 给的 `err` 已保证不含密钥/邮箱，原样打出来即可。
- **§五** 新增用例 **T51.15**（agent 出错的**可见性**：stderr 上出现出错行；出错行**不含密钥**；**404 不算错**）。
- **§六** 新增变异 **P51-M14**（`runAgent` 里去掉 `OnError` 接线 ⇒ 应红在 T51.15）。
- **仓库外实测**（`D:/tmp/p51v5` = `git archive HEAD` 出的干净树 + 抽出 §3.5 全文）：
  `go build ./...` rc=0、`go vet ./cmd/control/` rc=0、**gofmt 干净**（只差文件末尾一个换行，已补）、
  临时探针跑通：**stderr 里出现「控制面: 节点 node-a 出错: agent: 主控返回状态码 500」且不含密钥**、
  全仓 `go test ./... -count=1` 全绿；**探针用完即删**。

#### 本轮末尾追加的两处小订正（Task 2 复评的 M625 / M626 —— **又一处「方案自身缺口」**）

- **M-625**：「`404 不走这个钩子`」这句**不成立** —— 真正不走钩子的只有**心跳**的 404
  （注册路径的 404 会走）。⇒ **方案 §3.4 与 `agent.go` 同步**把注释改成
  「**心跳的 404 不走这个钩子**」，并补一句「注册路径的 404 仍会通知」。
  （纯注释，**零行为变化**。）
- **M-626**：`TrimRight` 排在判空**之后** ⇒ 只由斜杠组成的地址通过了「非空」校验、
  裁完却变成空地址 ⇒ 造出一个**没有主控**的 agent，之后只会拿到
  「unsupported protocol scheme」这种天书错误。
  ⇒ **方案 §3.4 与 `agent.go` 同步**改成**先裁斜杠、再判空**；
  §五 T51.11 补一条斜杠地址用例；§六 新增变异 **P51-M15**。
- **自证**：新增 `TestAgentNewRejectsSlashOnlyMasterURL`；
  变异 P51-M15（把判空挪回裁斜杠之前，**锚点命中 1**）⇒ **真红**在
  「`MasterURL=/ 应当构造失败,却成功了`」（**断言失败，不是编译失败/panic**）；
  还原用**仓库外 pristine 副本** `cp`（**没用 `git checkout --`**），
  还原后 sha1 回到 `4d0773948b69`（= 订正后 §3.4 的 sha1，**逐字一致**），复跑整包全绿。
