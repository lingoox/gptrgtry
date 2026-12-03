# P5-2 配置下发（并发数、限流规则）· 技术方案

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 主控能统一下发**并发数**与**限流规则**，各节点在约定时间内**热生效**，**不需要重启**。

**Architecture:** 三个新东西接在 P5-1 的控制面通道上 ——
① `internal/control` 加**配置协议**（全量快照 + 版本号）；
② 主控侧加一个**规则文件**（唯一真源）+ 定期重读 + 版本号维护，
   把当前快照塞进**注册/心跳响应**里；
③ 节点侧（`cmd/gateway serve` 内嵌的 agent）收到快照后**比版本**、**应用**到
`pool.Loader.SetConcurrency` 与 `gateway.Limiter.SetConfig`（**两个热改钩子 P4 已经留好了**）。

**Tech Stack:** Go 1.25；标准库 `encoding/json` + `os` + `net/http`（**不引第三方依赖**）；
版本号用 `uint64` 单调递增；**零新增基础设施**（不引数据库、不引消息队列）。

---

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-control-secret`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来，**那是假的**。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`（会把几十个无关文件的行尾改掉，污染 diff）。验格式要看**索引**：`git show :<file> | gofmt -d`（**空 = 干净**）。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。
- **测试里一律不许裸 `time.Sleep`** —— 时钟与等待都要可注入。
- **不许引第三方依赖**（只用标准库）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交**，且**必须先剥掉 `OPENAI_*` 环境变量**。
- **提交用显式 pathspec**（**不许 `git add -A` / `git add .`**），提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。

---

## 一、背景与范围

### 1.1 现在的问题

多节点部署时，**并发数**与**限流规则**只能靠**每台机器各自的启动参数**：

```
cmd/gateway serve -concurrency=20 -rate=1 -global-rate=5 ...
```

⇒ 改一次并发要**登到每台机器上重启**；10 台机器就是 10 次操作，还容易漏掉几台。
⇒ 这正是 P5-1 拍的「主架构可以对我们的服务做一些基础的配置、操作」（需求第 6 条）。

### 1.2 本卡要做什么

- **协议**：一份**全量**的运行参数（并发数 + 限流规则）+ 一个**版本号**。
- **主控侧**：读一个**规则文件**（唯一真源），定期重读；**内容变了**才 `version++`；把当前快照放进**注册/心跳响应**。
- **节点侧**：收到快照 ⇒ **版本号更大才应用** ⇒ 应用到运行中的网关（并发数 + 限流规则）。
- **把 `internal/control/agent` 挂进 `cmd/gateway serve`**（P5-1 的 **D11** 明确「本卡不提前做」，就是留给本卡的）。

### 1.3 本卡**不**做什么（明确排除）

- ❌ **不做远程管理端点**（`POST /control/v1/config` 之类）—— 「谁能改配置」是 **P5-4** 的事；本卡**没有鉴权的写接口**（见 **D2**）。
- ❌ **不做增量合并** —— 卡片明写：每份配置都是**全量**，整体替换。
- ❌ **不改 `internal/pool` / `internal/token` / `internal/usage`** —— 那是 **P5-3** 的地盘。
- ❌ **不做配置的持久化** —— 主控重启后自己从文件读回来（文件才是真源）。
- ❌ **不删 `cmd/control agent`** —— 它仍然是个能跑的注册客户端，只是没有网关可配置。

---

## 二、决策

### D1 · 下发模型 = **拉（pull）**，不是推（push）

- 节点可能在 NAT / 防火墙后面 ⇒ **主控推不到**。
- 拉模型**复用 P5-1 已经有的 agent HTTP 通道** ⇒ **零新增网络设施、零新增失败模式**。
- 乱序 / 重复 / 丢包 ⇒ 全部靠**版本号**兜底（见 **D3**）。

### D2 · 配置的源头 = **主控机上的一个规则文件**，不是远程接口

- ⚠️ **为什么不用 `POST /control/v1/config`**：主控现有的鉴权是「**每节点一把** Bearer 密钥」（P5-1 的 **D7**），
  **没有「管理员」这个角色**；而「谁能改全局配置」正是 **P5-4** 要拍板的事。
  ⇒ 现在就开一个写接口 = **一个没鉴权的全局配置入口**（谁够得着主控端口就能改全网的并发与限流）。
- ⇒ 改配置 = **改主控机器上的文件** ⇒ 需要的是**主控机器的文件写权限** = 本来就是运维权限 ⇒ **安全模型正确**。
- ⇒ 也与 P5-1 的 `-secrets-file` 风格一致：**文件即配置，权限自己收紧**。

### D3 · 版本号 = `uint64` **单调递增**；**只接受严格更大的**；**404 ⇒ 重置**

- 节点侧规则：
  1. 收到的 `version` **严格大于**本地版本 ⇒ 应用；**等于或小于** ⇒ **丢掉**（乱序到达的旧配置）。
  2. `version == 0` ⇒ **不应用**（那表示「主控手上没有配置」）。
  3. **应用失败 ⇒ 本地版本不更新** ⇒ 下次心跳会再试（幂等，`SetConcurrency`/`SetConfig` 都可重复调用）。
  4. ⚠️ **收到 404（主控不认识我）⇒ 把本地版本重置为 0**。
     —— 这是**主控重启后版本号归零**的解法：主控重启 ⇒ 它的版本从 1 重新开始，
     而节点手里可能是 5 ⇒ 若严格比较，节点会**永远拒绝** ⇒ 配置再也生效不了 ⇒ 死锁。
     ⇒ 「404 ⇒ 重新注册」本身就是一次**重新对齐** ⇒ 版本一并重置。
- ⇒ **版本号只在一次「注册会话」内有效**，不是全局单调的。

### D4 · **全量替换**，不做增量合并（卡片明写）

- `NodeConfig` 里的每一项都有**明确的零值含义**（见 §3.1）。
- ⚠️ **推论：规则文件里每一项都得写全** —— 漏写的那项就是零值（= 该项关闭）。

### D5 · 载体 = **注册响应 + 心跳响应 piggyback**（不新增端点）

- 节点本来就在定期心跳 ⇒ **零新增请求**、**零新增失败模式**、**鉴权直接复用**（心跳已经带了 Bearer 密钥）。
- **注册响应也带** —— 节点刚起来就该用主控的配置，不用干等一个心跳周期。
- ⚠️ **为什么不新增 `GET /control/v1/config` 端点**：多一个端点就多一份鉴权面、多一个失败模式，
  而 piggyback 已经能达成「约定时间内生效」。

### D6 · 热应用点 = **P4 已经留好的两个钩子**

| 要改的东西 | 钩子 | 在哪 |
|---|---|---|
| 并发数 | `pool.Loader.SetConcurrency(n int)` | `internal/pool/loader.go:83`（注释原文：「**下一次取号立刻生效** —— 不需要重建加载器」） |
| 限流规则 | `gateway.Limiter.SetConfig(cfg LimiterConfig) error` | `internal/gateway/limiter.go:270`（注释原文：「**热改限流规则（P5-2 配置下发的前置）**」） |

⇒ **本卡不需要发明新的热更新机制** —— P4 早就把接入口留好了，本卡只是**把线接上**。

### D7 · 限流器要能表达「**已装、但不限流**」

- ⚠️ **问题**：节点本地没给 `-rate` 时，`cmd/gateway` **不装限流器**（`lim == nil` ⇒ 永不进 `Allow`）。
  主控后来下发一条限流规则 ⇒ **没有限流器可改** ⇒ 只能重启 ⇒ 违背本卡的结果定义。
- ⇒ 给 `gateway.LimiterConfig` 加一个 `Unlimited bool`：**已装但直接放行**。
- ⇒ **行为与 `nil` 完全一致**（都放行），区别在于 **`Unlimited` 的可以被 `SetConfig` 改成有限流**，而 `nil` 的改不了
  （`ServerOptions.Limiter` 是**构造时**注入的）。
- ⚠️ **`Unlimited` 时 `validate()` 要直接放行** —— 否则 `-burst=2`（不带 `-rate`）会从「以前能起」变成「起不来」⇒ **回归**。

### D8 · `agent` **不认识**限流器、也不认识账号池

- `internal/control/agent` 是**通用控制面客户端** ⇒ 它只负责「把配置交出来」，**怎么用由调用方决定**。
- ⇒ `agent.Config` 加一个回调 `ApplyConfig func(control.NodeConfig) error`；
  `cmd/gateway` 把它接到 `Loader.SetConcurrency` + `Limiter.SetConfig` 上。

### D9 · 生效时间的**约定值**

```
主控重读规则文件(默认 2 秒) + 节点心跳周期(默认 10 秒) ⇒ 端到端 ≤ 12 秒
```

⇒ 这就是「**约定时间内生效**」的那个「约定时间」。两个间隔都是可配的。

---

## 三、参考实现

### 3.1 `internal/control/config.go`（新建）

```go
package control

import "fmt"

// NodeConfig 是「主控下发给节点的运行参数」—— **全量快照**。
//
// ⚠️ **全量,不做增量合并** —— 每次下发都是一份完整的运行参数,
// 节点收到就**整体替换**,不跟旧配置合并。
// ⇒ 推论:**规则文件里每一项都得写全** —— 漏写的那项就是零值,
// 零值的含义见每个字段的注释。
type NodeConfig struct {
	// Concurrency 是并发上界(决定每次取号加载多少账号)。0 ⇒ 视为 1。
	Concurrency int `json:"concurrency"`
	// Rate 是每个调用方每秒的令牌数(1 个令牌 = 1 张图)。0 ⇒ 不限流。
	Rate float64 `json:"rate"`
	// Burst 是每个调用方的桶容量(允许的突发张数)。0 ⇒ 用节点自己的默认值。
	Burst int `json:"burst"`
	// GlobalRate 是全网关每秒的令牌数。0 ⇒ 不限流。
	GlobalRate float64 `json:"global_rate"`
	// GlobalBurst 是全网关的桶容量。0 ⇒ 用节点自己的默认值。
	GlobalBurst int `json:"global_burst"`
}

// ConfigSnapshot 是「一份配置 + 它的版本号」。
type ConfigSnapshot struct {
	// Version 是版本号 —— 主控维护,**单调递增**。
	//
	// ⚠️ **0 表示「主控手上没有配置」** —— 节点收到 version=0 一律**不应用**,
	// 继续用它自己的本地设置。
	Version uint64 `json:"version"`
	// Config 是全量配置。
	Config NodeConfig `json:"config"`
}

// Newer 判断「收到的配置是不是比手上的新」。
//
// ⚠️ **必须严格大于** ——
//   - 相等 ⇒ 同一份,重复到达 ⇒ **不重复应用**(幂等);
//   - 小于 ⇒ **乱序到达**的旧配置,必须丢掉。
func Newer(incoming, local uint64) bool {
	return incoming > local
}

// Validate 检查配置**结构上**能不能用。
//
// ⚠️ **这里只查结构(非负)** —— 「桶容量 >= MaxImages」是**网关侧**的语义
// (internal/gateway.MaxImages),control 这一层**不许 import 网关**。
// ⇒ 语义上的越界由**节点侧应用时**拒绝(见 agent 的 ApplyConfig 回调):
// 节点报错并**保留旧配置**,主控从节点的 config_version 就能看出来没生效。
func (c NodeConfig) Validate() error {
	if c.Concurrency < 0 {
		return fmt.Errorf("配置: 并发数 %d 不能为负", c.Concurrency)
	}
	if c.Rate < 0 {
		return fmt.Errorf("配置: 每调用方速率 %g 不能为负", c.Rate)
	}
	if c.Burst < 0 {
		return fmt.Errorf("配置: 每调用方桶容量 %d 不能为负", c.Burst)
	}
	if c.GlobalRate < 0 {
		return fmt.Errorf("配置: 全局速率 %g 不能为负", c.GlobalRate)
	}
	if c.GlobalBurst < 0 {
		return fmt.Errorf("配置: 全局桶容量 %d 不能为负", c.GlobalBurst)
	}
	return nil
}
```

### 3.2 `internal/control/protocol.go`（改：两处响应加一个字段）

在 `RegisterResponse` 末尾加：

```go
	// Config 是主控当前下发的运行参数;nil ⇒ **主控没有配置**,节点保持本地设置。
	//
	// ⚠️ **随注册响应一起给** —— 节点刚起来就该用主控的配置,不用干等一个心跳周期。
	Config *ConfigSnapshot `json:"config,omitempty"`
```

在 `HeartbeatResponse` 末尾加：

```go
	// Config 是主控当前下发的运行参数;nil ⇒ **主控没有配置**,节点保持本地设置。
	//
	// ⚠️ **随心跳响应一起给** —— 这是节点拿配置的主通道(每次心跳比一次版本)。
	Config *ConfigSnapshot `json:"config,omitempty"`
```

### 3.3 `internal/control/master/config.go`（新建）

```go
package master

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"gptrgtry/internal/control"
)

// ConfigStore 是「主控手上的运行参数」。
//
// ⚠️ **真源是文件,内存里只是缓存** —— 主控重启后自己读回来,不需要持久化。
// ⚠️ **版本号只在一次主控生命周期内有效** —— 主控重启后版本从 1 重新开始;
// 节点那边靠「404 ⇒ 重置本地版本」来对齐(见 agent)。
type ConfigStore struct {
	// mu 保护下面所有字段。
	mu sync.Mutex
	// path 是规则文件路径;空 ⇒ **不启用下发**。
	path string
	// version 是当前版本号;0 ⇒ 还没有配置。
	version uint64
	// cfg 是当前配置。
	cfg control.NodeConfig
	// has 表示「已经有一份有效配置」。
	has bool
}

// NewConfigStore 造一个配置仓库。
//
// ⚠️ path 为空 ⇒ **不启用下发** —— 快照恒为 nil,节点保持自己的本地设置。
func NewConfigStore(path string) *ConfigStore {
	return &ConfigStore{path: path}
}

// Path 返回规则文件路径。
func (s *ConfigStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Reload 重读规则文件。
//
// ⚠️ **文件读不了 / 格式错 / 内容非法 ⇒ 保持旧配置不变** ——
// 运维打错一个字不该把正在跑的配置清零。
//
// 返回值 changed 表示「配置变了」(⇒ 版本号 +1)。
func (s *ConfigStore) Reload() (bool, error) {
	if s == nil || s.path == "" {
		return false, nil
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return false, fmt.Errorf("读规则文件 %s 失败: %w", s.path, err)
	}
	// ⚠️ **不许静默忽略拼错的字段名** —— `json.Unmarshal` 遇到 `globalRate`
	// (json tag 是 `global_rate`)**照单全收地忽略掉** ⇒ 全局限流被静默关掉,
	// 而且**不报错、不留痕迹** ⇒ 运维以为限流开着,其实没开。
	// ⇒ 用 `DisallowUnknownFields` 让它**报错** ⇒ 沿用旧配置 + 日志里看得见。
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var cfg control.NodeConfig
	if err := dec.Decode(&cfg); err != nil {
		return false, fmt.Errorf("规则文件 %s 不是合法的 JSON(或含不认识的字段): %w", s.path, err)
	}
	// ⚠️ **不许有第二个 JSON** —— `Decode` 只读第一个,后面的会被静默忽略。
	if dec.More() {
		return false, fmt.Errorf("规则文件 %s 里有多余的内容", s.path)
	}
	if err := cfg.Validate(); err != nil {
		return false, fmt.Errorf("规则文件 %s 内容不合法: %w", s.path, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// ⚠️ **内容一样就不动版本号** —— 否则每次重读都 +1,节点的版本号会追着涨。
	if s.has && s.cfg == cfg {
		return false, nil
	}
	s.cfg = cfg
	s.has = true
	// ⚠️ **版本号单调递增** —— 节点靠它判断「这份是不是新的」。
	//
	// ⚠️ **首份配置直接置 1,之后才自增** —— 0 是「主控手上没有配置」的哨兵值,
	// 下发出去的快照绝不能带 0(节点收到 version=0 一律不应用)。
	if s.version == 0 {
		s.version = 1
	} else {
		s.version++
	}
	return true, nil
}

// Snapshot 返回当前配置快照。
//
// ⚠️ **没有配置 ⇒ nil** —— 节点看到 nil 就保持自己的本地设置。
func (s *ConfigStore) Snapshot() *control.ConfigSnapshot {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.has {
		return nil
	}
	return &control.ConfigSnapshot{Version: s.version, Config: s.cfg}
}
```

### 3.4 `internal/control/master/server.go`（改：加一个可选参数 + 两处响应带上快照）

```go
// ServerOption 是 NewServer 的可选参数。
type ServerOption func(*Server)

// WithConfigStore 挂上配置仓库。
//
// ⚠️ **挂了就下发配置,没挂就不下发** —— 保持既有调用点不变。
func WithConfigStore(cs *ConfigStore) ServerOption {
	return func(s *Server) { s.configs = cs }
}
```

`Server` 结构体多一个字段：

```go
	// configs 是「下发给节点的运行参数」;nil ⇒ **不下发**。
	//
	// ⚠️ **nil 是安全的** —— ConfigStore 的方法都做了 nil 检查。
	configs *ConfigStore
```

`NewServer` 改成：

```go
func NewServer(reg *Registry, secrets map[string]string, opts ...ServerOption) *Server {
	cp := make(map[string]string, len(secrets))
	for id, sec := range secrets {
		cp[id] = sec
	}
	s := &Server{reg: reg, secrets: cp}
	for _, o := range opts {
		o(s)
	}
	return s
}
```

`handleRegister` 的响应改成：

```go
	// ⚠️ **顺带把当前配置捎回去** —— 节点刚起来就该用主控的配置,不用干等一个心跳周期。
	resp.Config = s.configs.Snapshot()
	writeJSON(w, http.StatusOK, resp)
```

`handleHeartbeat` 的响应改成：

```go
	// ⚠️ **心跳响应是配置的主通道** —— 每次心跳比一次版本,大的才应用。
	resp.Config = s.configs.Snapshot()
	writeJSON(w, http.StatusOK, resp)
```

### 3.5 `internal/control/agent/agent.go`（改：加 `ApplyConfig` + 版本比较）

`Config` 里加：

```go
	// ApplyConfig 是「把主控下发的运行参数用上」的回调;nil ⇒ 不用。
	//
	// ⚠️ **agent 不认识限流器、也不认识账号池** —— 它只管把配置交出去,
	// 怎么用由调用方决定(见 cmd/gateway 的接线)。
	// ⚠️ **返回错误 ⇒ 这次没生效** —— 本地版本号不更新,下次心跳会再试。
	ApplyConfig func(control.NodeConfig) error
```

`Agent` 结构体的 `mu` 那一段多一个字段：

```go
	// configVersion 是「已经用上的配置版本号」—— 0 ⇒ 还没用过任何配置。
	//
	// ⚠️ **由 mu 保护** —— 心跳与注册可能来自不同的 goroutine。
	configVersion uint64
	// applyMu 把「比版本 → 应用 → 记版本」这一串**串行化**。
	//
	// ⚠️ **必须是独立的锁,不许复用 mu** —— `ApplyConfig` 是**调用方回调**,
	// 回调里可能反过来调 agent(比如取 metrics)⇒ 持 `mu` 去调它会**死锁**。
	//
	// ⚠️ **为什么需要它** —— 「比版本」与「记版本」之间隔着一次**任意的回调**,
	// 两步**不在同一把锁里** ⇒ 两个并发的 applySnapshot 可以**都**通过版本比较、
	// **都**去应用 ⇒ 旧的那份可能在新的之后生效(节点退回旧配置)。
	applyMu sync.Mutex
```

新增三个方法：

```go
// applySnapshot 处理一份来自主控的配置快照。
//
// ⚠️ **只接受版本号更大的** —— 乱序到达的旧配置必须丢掉(见 control.Newer)。
// ⚠️ **version=0 不应用** —— 那表示「主控没有配置」。
// ⚠️ **应用失败 ⇒ 版本号不更新** ⇒ 下次心跳会再试;失败要走 OnError。
//
// ⚠️ **整串必须串行化(applyMu)** —— 「比版本 → 应用 → 记版本」是一个**整体**:
// 不然两个并发调用可以**都**通过版本比较、都去应用 ⇒ **旧配置后到先赢**。
// ⇒ **不许复用 mu** —— ApplyConfig 是调用方回调,回调里可能反过来调 agent。
func (a *Agent) applySnapshot(s *control.ConfigSnapshot) {
	if s == nil || s.Version == 0 {
		return
	}
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	if !control.Newer(s.Version, a.currentConfigVersion()) {
		return
	}
	if a.cfg.ApplyConfig == nil {
		// ⚠️ **没有回调就不记版本** —— 记了等于骗主控「已经生效了」,
		// 主控从节点的 config_version 就看不出来这个节点根本没在用配置。
		return
	}
	if err := a.cfg.ApplyConfig(s.Config); err != nil {
		a.reportError(fmt.Errorf("agent: 应用主控下发的配置失败: %w", err))
		return
	}
	a.setConfigVersion(s.Version)
}

// currentConfigVersion 读当前已生效的配置版本号。
func (a *Agent) currentConfigVersion() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.configVersion
}

// setConfigVersion 记下已生效的配置版本号。
func (a *Agent) setConfigVersion(v uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.configVersion = v
}

// resetConfigVersion 把已生效的配置版本号清零。
//
// ⚠️ **只在「主控不认识我们」时调用** —— 那意味着主控重启过,
// 它的版本号从 1 重新开始 ⇒ 不清零的话节点会永远拒绝新版本(见方案的 D3)。
//
// ⚠️ **必须与 applySnapshot 同一把锁(applyMu)** —— 否则「归零」可能插在
// 「比版本 → 应用 → 记版本」的中间 ⇒ 刚应用完的版本号被抹掉。
func (a *Agent) resetConfigVersion() {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.configVersion = 0
}
```

`Register` 里，解码响应之后加一行：

```go
	// ⚠️ **注册响应也带配置** —— 节点刚起来就该用主控的配置。
	a.applySnapshot(resp.Config)
```

`Heartbeat` 里，改成：

```go
func (a *Agent) Heartbeat(ctx context.Context) error {
	body := control.HeartbeatRequest{
		NodeID:    a.cfg.NodeID,
		SessionID: a.session,
		Metrics:   a.metrics(),
	}
	var resp control.HeartbeatResponse
	if err := a.post(ctx, control.PathHeartbeat, body, &resp); err != nil {
		return err
	}
	// ⚠️ **心跳响应是配置的主通道** —— 每次心跳比一次版本,大的才应用。
	a.applySnapshot(resp.Config)
	return nil
}
```

`Run` 的 404 分支里加一行：

```go
			if errors.Is(err, ErrUnknownNode) {
				// ⚠️ **主控重启了(或我们换了节点名)** —— 下一轮重新注册。
				// ⚠️ **版本号一并清零** —— 主控重启后它的版本从 1 重新开始,
				// 不清零的话节点会永远拒绝新版本(见方案的 D3)。
				a.resetConfigVersion()
				registered = false
				continue
			}
```

`metrics` 改成：

```go
// metrics 取业务指标;没有来源就返回 nil。
//
// ⚠️ **例外:config_version 一定会带上** —— 即使没有业务指标来源,
// 返回的也是一张**只含 config_version** 的 map(不是 nil)——
// 主控要靠这个键看见节点到底用上没。
func (a *Agent) metrics() map[string]int64 {
	var m map[string]int64
	if a.cfg.Metrics != nil {
		m = a.cfg.Metrics()
	}
	// ⚠️ **自己加的键不能污染调用方的 map** —— 调用方可能复用同一张 map。
	out := make(map[string]int64, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	// ⚠️ **config_version 让主控看得见「这个节点到底用上没」** ——
	// 节点没应用(没有回调 / 应用失败)时它就停在旧版本甚至 0。
	out["config_version"] = int64(a.currentConfigVersion())
	return out
}
```

### 3.6 `internal/gateway/limiter.go`（改：加 `Unlimited`）

`LimiterConfig` 里加：

```go
	// Unlimited 表示「不限流」—— 桶全都不限。
	//
	// ⚠️ **用来支持「主控下发限流规则」** —— 节点本地启动时可能没给速率
	// (那时**不装**限流器),但主控后来下发了一条 ⇒ 要能热装上
	// ⇒ 必须有一个「已装、但不限流」的状态。
	//
	// ⚠️ **与 nil 限流器的行为完全一致**(都直接放行),区别在于:
	// **Unlimited 的可以被 SetConfig 改成有限流**,而 nil 的改不了
	// (ServerOptions.Limiter 是构造时注入的)。
	Unlimited bool
```

`validate()` 的**第一行**加：

```go
func (c LimiterConfig) validate() error {
	// ⚠️ **不限流就没什么可校验的** —— 而且必须提前放行:
	// 不限流时桶容量填的是默认值,不会 < MaxImages;但**调用方可能传了别的 burst**
	// (例如 `-burst=2` 不带 `-rate`)⇒ 以前不装限流器、根本不校验,
	// 现在装了 ⇒ 若还校验就会把「以前能起」变成「起不来」⇒ **回归**。
	if c.Unlimited {
		return nil
	}
```

`Allow` 里，`l.mu.Lock()` 之后加：

```go
	l.mu.Lock()
	defer l.mu.Unlock()

	// ⚠️ **不限流直接放行** —— 与 l == nil 的行为一致(见上面的 nil 检查)。
	if l.cfg.Unlimited {
		return true, 0
	}
```

### 3.7 `cmd/control/main.go`（改：master 加两个开关 + 重读循环）

`options` 结构体里加：

```go
	// rulesFile 是「下发给节点的运行参数」的文件路径;空 ⇒ **不启用下发**。
	rulesFile string
	// rulesInterval 是重读规则文件的间隔。
	rulesInterval time.Duration
```

`registerMasterFlags` 里加：

```go
	fs.StringVar(&o.rulesFile, "rules-file", "", "下发给节点的运行参数文件(JSON);留空 = 不下发")
	fs.DurationVar(&o.rulesInterval, "rules-interval", defaultRulesInterval, "重读规则文件的间隔")
```

加常量：

```go
// defaultRulesInterval 是重读规则文件的默认间隔。
//
// ⚠️ **它决定「改配置 ⇒ 主控知道」的延迟** —— 加上节点的心跳周期,
// 就是「改配置后各节点生效」的**约定时间**(见方案的 D9)。
const defaultRulesInterval = 2 * time.Second
```

`runMaster` 里，装配 `Server` 的地方改成：

```go
	configs := master.NewConfigStore(cmd.opts.rulesFile)
	srv := &http.Server{
		Handler:           master.NewServer(reg, secrets, master.WithConfigStore(configs)).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
```

`runMaster` 的尾部改成（**顺序有讲究**，见下面的说明）：

```go
	ln, err := net.Listen("tcp", cmd.opts.addr)
	if err != nil {
		return err
	}

	// ⚠️ **启动时先读一次规则文件** —— 主控从这一刻起就有配置可下发:
	// 节点注册/心跳立刻就能拿到快照,不用干等一个心跳周期(默认 10 秒)。
	// ⚠️ **必须在 Serve 之前读** —— 否则主控刚起来的这一小段时间里,
	// 节点会注册到一个「手上没有配置」的主控。
	if configs.Path() != "" {
		reportReload(configs, stdout)
	}

	// ⚠️ **规则文件是「配置的唯一真源」** —— 主控定期重读,变了才换版本。
	// ⚠️ **读失败只记日志、不崩** —— 运维把文件写坏了不该把主控带走
	// (主控一挂,全部节点的心跳都拿到 404 ⇒ 重新注册风暴)。
	go reloadRules(ctx, configs, cmd.opts.rulesInterval, stdout)

	// ⚠️ **「已启动」这行提示必须打在预读之后** —— 它是运维的「我起来了」信号,
	// 也是测试等「可以发请求了」的信号 ⇒ 打在预读之前 ⇒ 有一段窗口里
	// 主控「已启动」却**手上没有配置** ⇒ 这段时间注册进来的节点拿不到配置。
	fmt.Fprintf(stdout, "控制面已启动: %s\n", ln.Addr())
```

⚠️ **为什么要有「启动时先读一次」** ——
只按间隔重读的话，主控启动后头一个间隔（默认 2 秒）里**手上没有配置** ⇒
这段时间注册进来的节点拿到的是「无配置」响应 ⇒ **节点要再等一个心跳周期（默认 10 秒）才拿到第一份配置**。
⇒ 启动时先读一次 ⇒ **主控一开张就有配置可下发**。

⚠️ **为什么「已启动」那行提示要挪到预读之后** ——
它同时是**测试的同步点**（测试等这行字才发注册请求）⇒ 打在预读之前 ⇒
**「看到已启动」与「主控已有配置」之间有一段不确定的窗口** ⇒
测试可能拿到「无配置」的注册响应 ⇒ **测试会偶发失败**（flaky），而且**测的是假场景**。

再加两个函数：

```go
// reloadRules 定期重读规则文件。
//
// ⚠️ **出错只记日志** —— 旧配置继续用(见 master.ConfigStore.Reload 的说明)。
func reloadRules(ctx context.Context, cs *master.ConfigStore, interval time.Duration, stdout io.Writer) {
	if cs == nil || cs.Path() == "" {
		return
	}
	if interval <= 0 {
		interval = defaultRulesInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			reportReload(cs, stdout)
		}
	}
}

// reportReload 重读一次规则文件并把结果记到日志。
//
// ⚠️ **出错只记日志、不崩** —— 旧配置继续用(见 master.ConfigStore.Reload 的说明)。
func reportReload(cs *master.ConfigStore, stdout io.Writer) {
	changed, err := cs.Reload()
	if err != nil {
		fmt.Fprintf(stdout, "控制面: 规则文件有问题(沿用旧配置): %v\n", err)
		return
	}
	if changed {
		fmt.Fprintf(stdout, "控制面: 规则文件已更新(版本 %d)\n", cs.Snapshot().Version)
	}
}
```

### 3.8 `cmd/gateway/main.go`（改：控制面开关 + 内嵌 agent + 热应用）

`options` 里加：

```go
	// ---- 控制面(配置下发)----
	// controlMaster 是主控地址;**空 ⇒ 不接控制面**(行为与从前完全一致)。
	controlMaster string
	// controlNodeID 是本节点的稳定名;空 ⇒ 取主机名。
	controlNodeID string
	// controlSecret 是节点注册密钥。
	//
	// ⚠️ **只从环境变量 / 配置文件的 ${NAME} 注入** —— 别敲在命令行上(ps 看得见)。
	controlSecret string
	// controlInterval 是心跳间隔;0 ⇒ 用主控给的。
	controlInterval time.Duration
```

`registerFlags` 里加：

```go
	// ⚠️ **控制面是可选的** —— 没给 -control-master 就不接主控。
	fs.StringVar(&o.controlMaster, "control-master", "", "主控地址(如 http://10.0.0.1:9000);留空 = 不接控制面")
	fs.StringVar(&o.controlNodeID, "control-node-id", "", "本节点的稳定名;留空 = 取主机名")
	fs.StringVar(&o.controlSecret, "control-secret", "",
		"节点注册密钥;⚠️ 建议写 -control-secret=${NAME} 走配置文件,别直接敲在命令行上(ps 看得见)")
	fs.DurationVar(&o.controlInterval, "control-interval", 0, "心跳间隔;0 = 用主控给的")
```

`buildServer` 的返回值改成结构体：

```go
// serverParts 是 buildServer 装配出来的东西。
type serverParts struct {
	// Handler 是对外的 HTTP handler。
	Handler http.Handler
	// Pool 是账号库句柄 —— **后台 worker 用的就是它**。
	Pool pool.Store
	// Loader 是候选加载器 —— **配置下发靠它改并发数**。
	Loader *pool.Loader
	// Limiter 是限流器 —— **配置下发靠它改限流规则**。
	Limiter *gateway.Limiter
	// Close 收尾(关库等)。
	Close func()
}
```

`buildServer` 的签名改成 `func buildServer(o options, logger *log.Logger) (*serverParts, error)`，
末尾的返回值改成 `return &serverParts{Handler: gw, Pool: poolStore, Loader: loader, Limiter: lim, Close: closeAll}, nil`。
（内部所有 `return nil, nil, nil, err` 改成 `return nil, err`。）

限流器那一段改成**总是装**：

```go
	// ⑤ 限流器:**总是装**(即使没给速率)。
	//
	// ⚠️ **以前是「没给速率就不装」** —— 但主控可能后来下发一条限流规则,
	// 而限流器是**构造时**注入的 ⇒ 不装就永远装不上 ⇒ 只能重启 ⇒ 违背本卡的结果。
	// ⇒ 装一个 **Unlimited** 的:行为与「不装」完全一致(都放行),
	// 但它**可以被 SetConfig 改成有限流**。
	lim, err := gateway.NewLimiter(gateway.LimiterConfig{
		PerKeyRate:  o.rate,
		PerKeyBurst: o.burst,
		GlobalRate:  o.globalRate,
		GlobalBurst: o.globalBurst,
		Unlimited:   o.rate <= 0 && o.globalRate <= 0,
	}, time.Now)
	if err != nil {
		closeAll()
		return nil, err
	}
```

`runServe` 里，`buildServer` 的调用改成：

```go
	parts, err := buildServer(o, logger)
	if err != nil {
		return err
	}
	defer parts.Close()
```

并在起 `http.Server` **之前**加内嵌 agent：

```go
	// ⚠️ **控制面是可选的** —— 没给 -control-master 就不接主控,
	// 行为与 P4-8~P4-11 完全一致。
	if o.controlMaster != "" {
		a, err := agent.New(controlAgentConfig(parts, logger, o))
		if err != nil {
			return err
		}
		// ⚠️ **必须先把 ctx 取成值再进协程** —— 闭包捕获的是**变量**,
		// 而下面 `ctx, stop := signal.NotifyContext(ctx, …)` 会**重新赋值同一个 ctx 变量**
		// ⇒ 主协程写、agent 协程读 ⇒ **数据竞争**;
		// 而且「agent 到底拿到原始 ctx 还是信号派生的 ctx」变成**不确定**。
		// ⚠️ **这个写法与 worker 那边的 `workerCtx, cancel := context.WithCancel(ctx)` 一致**
		// —— 都是**进协程之前把 ctx 取成值 / 派生一份**。
		agentCtx := ctx
		go func() {
			// ⚠️ **Run 在 ctx 取消时返回** —— 停机时它自己会退出。
			if err := a.Run(agentCtx); err != nil && !errors.Is(err, context.Canceled) {
				logger.Printf("控制面: agent 退出: %v", err)
			}
		}()
	}
```

并把 agent 的配置**抽成具名函数**（`controlAgentConfig`）—— 理由见 §十 第八轮：

```go
// controlAgentConfig 构造内嵌 agent 的配置。
//
// ⚠️ **单独抽出来是为了能被测试直接驱动** —— 这里返回的 `ApplyConfig`
// 就是生产接线里 agent 真正会调的那个回调 ⇒ 测它等于测生产接线。
// ⇒ **回调体不许在 runServe 里另写一份** —— 那会让测试测不到真正在跑的那份。
// ⚠️ **回调里的两条硬约束仍然有效** —— 见下面 `ApplyConfig` 的注释。
func controlAgentConfig(parts *serverParts, logger *log.Logger, o options) agent.Config {
	return agent.Config{
		MasterURL:         o.controlMaster,
		NodeID:            o.controlNodeID,
		Secret:            o.controlSecret,
		Addr:              o.addr,
		Version:           "gateway/1",
		HeartbeatInterval: o.controlInterval,
		OnError: func(err error) {
			logger.Printf("控制面: %v", err)
		},
		// ⚠️ **这就是「热生效」的那一刀** —— 并发数与限流规则一起改。
		//
		// ⚠️ **回调里不许回调进 agent 的 Register / Heartbeat** ——
		// Task 2 之后 ApplyConfig 是**持 applyMu** 被调用的,
		// 回调里再调 Register/Heartbeat ⇒ **同一个 goroutine 自死锁**
		// (sync.Mutex 不可重入)。
		//
		// ⚠️ **回调必须快速返回、不要阻塞** —— 慢回调会**同时**堵住
		// 「并发心跳」与「404 归零」两条路。
		// ⇒ 这里只做「改并发 + 改限流规则」这种**内存内、毫秒级**的事。
		ApplyConfig: func(c control.NodeConfig) error {
			if err := applyControlConfig(parts, c); err != nil {
				return err
			}
			logger.Printf("控制面: 已应用配置(并发=%d 每调用方速率=%g 全局速率=%g)", c.Concurrency, c.Rate, c.GlobalRate)
			return nil
		},
	}
}
```

再加一个翻译函数：

```go
// applyControlConfig 把主控下发的配置应用到**正在跑的**网关上。
//
// ⚠️ **这就是「热生效」的那一刀** —— 并发数与限流规则一起改,不用重启。
// ⚠️ **先验限流规则,再改任何东西** —— 限流规则被拒时(桶容量 < MaxImages)
// 整份配置就不该生效 ⇒ 也不能只改一半(并发改了、限流没改 ⇒ **半改半留**)。
// ⚠️ **顺序不能反** —— SetConcurrency 不会失败,所以它放在最后。
func applyControlConfig(p *serverParts, c control.NodeConfig) error {
	if p == nil || p.Loader == nil || p.Limiter == nil {
		return errors.New("控制面: 网关还没装配好")
	}
	if err := p.Limiter.SetConfig(limiterConfigFrom(c)); err != nil {
		return err
	}
	p.Loader.SetConcurrency(c.Concurrency)
	return nil
}

// limiterConfigFrom 把主控下发的配置翻译成限流器的配置。
//
// ⚠️ **速率 0 = 不限流** —— 但 LimiterConfig 的零值会被填成默认值(1.0 张/秒)!
// ⇒ 这里显式翻译成 Unlimited,否则「下发一条不限流」会变成「限流 1 张/秒」。
func limiterConfigFrom(c control.NodeConfig) gateway.LimiterConfig {
	cfg := gateway.LimiterConfig{
		PerKeyRate:  c.Rate,
		PerKeyBurst: c.Burst,
		GlobalRate:  c.GlobalRate,
		GlobalBurst: c.GlobalBurst,
	}
	if c.Rate <= 0 && c.GlobalRate <= 0 {
		cfg.Unlimited = true
	}
	return cfg
}
```

### 3.9 不许改清单

- ❌ `internal/pool/**` 的**存储层**（`Store` 接口、SQLite 实现）—— 本卡**只调** `Loader.SetConcurrency`，**不改** `internal/pool`。
  ⚠️ **例外**：`internal/pool/loader.go` **一个字节都不许改** —— `SetConcurrency` 已经够用了。
- ❌ `internal/token/**` · `internal/usage/**` —— 一个字节都不许动。
- ❌ `internal/imgapi/**` · `internal/register/**` · `internal/auth/**` —— 一个字节都不许动。
- ❌ `internal/control/master/{registry,protocol}.go` —— `registry.go` 不许动；`protocol.go` **只许加两个字段**（见 §3.2）。
- ❌ `cmd/control` 的 **agent 子命令** —— 本卡只改 master 侧。
- ❌ `docs/gateway-ops.md` —— 那份手册的验收写死「手册里出现的每条命令都能在 `cmd/gateway` 的子命令表里找到」
  ⇒ **`control` 的手册另写一份**（P5-2 的下游义务）。
- ❌ `config/gateway.example.conf` · `config/README.md` —— 本卡**不**给 `cmd/gateway` 的新开关写进配置模板
  （⚠️ 那是**另一张卡**的事，见「下游义务」）。

---

## 四、端到端链路

### 4.1 正常下发

```
运维改主控机上的 rules.json
  ↓ (≤ 2 秒, rules-interval)
主控 ConfigStore.Reload() ⇒ 内容变了 ⇒ version++ ⇒ 内存里的快照更新
  ↓ (≤ 10 秒, 节点的心跳周期)
节点 agent 心跳 ⇒ 主控在响应里带回当前快照
  ↓
节点比版本 ⇒ 更大 ⇒ 调 ApplyConfig
  ↓
cmd/gateway: Loader.SetConcurrency(新并发) + Limiter.SetConfig(新规则)
  ↓
**下一次取号立刻按新并发走**;**下一次请求立刻按新限流走**
```

### 4.2 乱序 / 重复到达

```
节点手里版本 = 7,收到版本 = 5 ⇒ 丢掉(不应用) ⇒ 本地仍是 7
节点手里版本 = 7,收到版本 = 7 ⇒ 丢掉(幂等,不重复应用)
节点手里版本 = 7,收到版本 = 9 ⇒ 应用 ⇒ 本地变成 9
```

### 4.3 主控重启

```
主控重启 ⇒ 版本号从 1 重新开始(内存里的东西全没了)
  ↓
节点心跳拿到 404 ⇒ **本地版本清零** ⇒ 重新注册
  ↓
注册响应带回主控的当前快照(版本 1)⇒ 1 > 0 ⇒ 应用 ⇒ 对齐
```

### 4.4 规则文件写坏

```
运维把 rules.json 写坏了
  ↓
Reload() 报错 ⇒ **旧配置继续用** ⇒ 主控只在 stdout 上记一行
  ↓
节点继续按旧配置跑 ⇒ 不受影响
```

### 4.5 节点用不了这条配置

```
主控下发的 burst=2,但网关的 MaxImages=10 ⇒ Limiter.SetConfig 拒绝(容量 < MaxImages)
  ↓
agent 报错走 OnError ⇒ cmd/gateway 打到日志里
  ↓
**本地版本不更新** ⇒ 下次心跳再试(还是失败)
  ↓
主控从节点的 metrics 里的 config_version 看得出这个节点还停在旧版本
```

---

## 五、用例表

| 用例 | 性质 | 断言 |
|---|---|---|
| **T52.1** | 规则文件读不到 | `Reload()` 报错、**旧配置不变**、`Snapshot()` 还是旧的那份 |
| **T52.2** | 规则文件不是合法 JSON | 同上 |
| **T52.3** | 规则文件内容非法（负数） | 同上（`Validate` 拦下） |
| **T52.4** | 首次读到有效配置 | `changed=true`、`Snapshot().Version == 1`、`Snapshot().Config` 与文件一致 |
| **T52.5** | 内容没变 | `changed=false`、**版本号不变**（不许每次重读都 +1） |
| **T52.6** | 内容变了 | `changed=true`、**版本号 +1**、配置整体替换 |
| **T52.7** | 没配置文件 | `Path()==""` ⇒ `Reload()` 不报错、`Snapshot()` 恒为 `nil` |
| **T52.8** | 主控下发 | 主控的**心跳响应**里带当前快照（`Config` 非 nil、版本对得上） |
| **T52.9** | 注册也带 | 主控的**注册响应**里带当前快照 |
| **T52.10** | 版本更大 | 节点**调了** `ApplyConfig`、本地版本变成收到的版本 |
| **T52.11** | 版本更小（乱序） | 节点**没调** `ApplyConfig`、本地版本不变 |
| **T52.12** | 版本相同（重复） | 节点**没调** `ApplyConfig`（幂等） |
| **T52.13** | version=0 | 节点**没调** `ApplyConfig` |
| **T52.14** | 应用失败 | `ApplyConfig` 返回错误 ⇒ **走 OnError**、**本地版本不更新**（下次心跳会重试） |
| **T52.15** | 404 ⇒ 版本重置 | 节点收到 404 ⇒ 本地版本归零 ⇒ 之后**能接受主控的新版本**（哪怕比旧的小） |
| **T52.16** | 指标 | 节点的 `metrics` 里有 `config_version`、值等于本地已生效的版本 |
| **T52.17** | Unlimited | `Unlimited` 的限流器 ⇒ `Allow` **直接放行**；`SetConfig` 改成有限流之后 ⇒ **开始限流** |
| **T52.18** | 速率 0 的翻译 | 主控下发 `rate=0` ⇒ 节点翻译成 **Unlimited**（**不是**限流 1 张/秒） |
| **T52.19** | 端到端 | `cmd/gateway` 接着控制面 ⇒ 改主控的规则文件 ⇒ **节点的并发数与限流规则真的变了**（不用重启） |
| **T52.20** | 不接控制面 | `cmd/gateway` **不给** `-control-master` ⇒ 行为与从前一致（不注册、不限流规则变化） |
| **T52.21** | 凭据卫生 | 节点注册密钥**一个字都不许**进错误文本、日志、metrics |
| **T52.22** | 不许半改半留 | 下发的限流规则被拒(桶容量 < MaxImages)⇒ **整份配置不生效** ⇒ **并发数也不许变** |
| **T52.23** | 字段名拼错必须报错 | 规则文件里写 `globalRate`(tag 是 `global_rate`)⇒ **必须报错并沿用旧配置** ⇒ **不许静默忽略**(静默忽略 = 全局限流被悄悄关掉) |
| **T52.24** | 没有 `ApplyConfig` 回调 | 节点**不记版本**（本地版本仍是 0）⇒ **不许记成「已生效」** —— 记了等于骗主控「这个节点在用配置」，主控从 `config_version` 就看不出来它根本没在用 |
| **T52.25** | 并发应用 | 两个**并发**的 `applySnapshot` ⇒ **同一时刻只有一个在 `ApplyConfig` 回调里** ⇒ 旧配置**不能**后到先赢 |
| **T52.26** | 生产接线 | **生产接线里那个** `ApplyConfig` 回调（`controlAgentConfig` 构造出来的那个）被调用 ⇒ **真的改了** `parts.Loader` 的并发数**和** `parts.Limiter` 的限流规则 |
| **T52.27** | 启动时不限流 | 启动时**不给任何速率** ⇒ 装的是 `Unlimited` 限流器 ⇒ **连发 11 次都放行**（每调用方桶只有 10 ⇒ 有限流时第 11 次必被拒） |

---

## 六、变异表

### 6.1 变异（每条都要能**红在指定用例上**）

| # | 变异点 | 应红的用例 |
|---|---|---|
| **P52-M1** | `ConfigStore.Reload` 里内容变了**不** `version++` | T52.6 |
| **P52-M2** | `ConfigStore.Reload` 里读文件失败时把 `has` 置成 `false`（把配置清零） | T52.1 |
| **P52-M3** | `Server.handleHeartbeat` 的响应里**不带** `Config` | T52.8 |
| **P52-M4** | `control.Newer` 里把 `>` 改成 `>=` | T52.12 |
| **P52-M5** | `Agent.applySnapshot` 里**去掉版本比较** ⇒ ⚠️ **必须写成「只挡相同版本」**（把 `if !control.Newer(s.Version, a.currentConfigVersion())` 改成 `if s.Version == a.currentConfigVersion()`）—— ⚠️ **直接删掉整段是不精准的**：那样会**连带打红 T52.12 / T52.13** ⇒ 指不出是哪条坏了 | T52.11 |
| **P52-M6** | `Agent.applySnapshot` 里**应用失败也更新版本号** | T52.14 |
| **P52-M7** | `Agent.Run` 的 404 分支里**不** `resetConfigVersion()` | T52.15 |
| **P52-M8** | `Limiter.Allow` 里**去掉** `Unlimited` 的短路 | T52.17 |
| **P52-M9** | `limiterConfigFrom` 里**不**把「速率 0」翻译成 `Unlimited` | T52.18 |
| **P52-M10** | `cmd/gateway` 的 `ApplyConfig` 里**不调** `SetConcurrency` | T52.19 |
| **P52-M11** | `applyControlConfig` 里**先改并发、后设限流**(顺序反了 ⇒ 半改半留) | T52.22 |
| **P52-M12** | `ConfigStore.Reload` 里**去掉** `DisallowUnknownFields()` | T52.23 |
| **P52-M13** | `Agent.applySnapshot` 里**没有 `ApplyConfig` 回调时也记版本**（在「没有回调就不记版本」那个分支里补一句 `a.setConfigVersion(s.Version)`） | T52.24 |
| **P52-M14** | `Agent.applySnapshot` 里**去掉 `applyMu` 的串行化**（把 `a.applyMu.Lock()` 与 `defer a.applyMu.Unlock()` 去掉） | T52.25 |
| **P52-M15** | `controlAgentConfig` 里 `ApplyConfig` 的回调体改成 `return nil`（**不调** `applyControlConfig`） | T52.26 |
| **P52-M16** | `buildServer` 里 `Unlimited: o.rate <= 0 && o.globalRate <= 0` 写成**恒 false** | T52.27 |
| **P52-M17** | `runServe` 里**删掉** `agentCtx := ctx`（改回 `a.Run(ctx)`）⇒ ⚠️ **本机没有 gcc ⇒ `-race` 跑不了 ⇒ 这条变异无法用测试自证** ⇒ **如实记录、靠代码审查** | （无 —— 见 §6.4） |

### 6.2 硬约束（**与前几卡同款**）

- 变异必须**真的让测试变红**，而且**红在指定用例上**。
- ⚠️ **编译失败或 panic 算「假红」** —— 那说明变异点写错了（引用了不存在的标识符），要重写这条变异。
- ⚠️ **锚点必须逐字且唯一** —— 短片段会命中注释里的同一段话；要锚在**代码**上。
- ⚠️ **还原不许用 `git checkout --`** —— 要**重新拷一份干净的**文件再拷回去。

### 6.3 故意**不**设的变异

- **不设**「把 `Newer` 的 `>` 改成 `<`」—— 那会让「版本更大」与「版本更小」两条用例**同时红**，指不出是哪条坏了。
- **不设**「把 `ConfigStore` 的 `version` 换成时间戳」—— 行为等价，测不出来。

### 6.4 ⚠️ **P52-M17 是「自证不了」的**（写在这里免得后人以为漏了）

- **P52-M17**（删掉 `agentCtx := ctx`）打的是**数据竞争**。
- ⚠️ **数据竞争没有「红」的用例** —— 只有 `-race`（TSan）能报出来，
  而**本机没有 gcc ⇒ `go test -race` 跑不了**（与 **M651** 同一条限制）。
- ⇒ **处置**：这条修复的正确性**靠代码审查**（闭包捕获的是值、不是会被重新赋值的变量），
  **报告里如实写「本条无法自证」**，**不许编一条假红的用例**、**不许假装跑过 `-race`**。
- ⇒ **整分支评审/收口时**，把「在有 gcc 的机器上补跑 `go test -race ./cmd/gateway/... ./internal/control/...`」
  列为**待人工执行的一条**（并进 **M651**）。

---

## 七、下游义务

| 义务 | 归属卡 | 内容 |
|---|---|---|
| **配置的持久化 / 多主控** | 另开卡 | 本卡的规则文件是**单机**的；多主控 ⇒ 要选一个真源（Redis / etcd / 数据库），**本卡不做** |
| **谁能改配置（远程管理面）** | **P5-4** | 本卡**只**有「改主控机上的文件」这一条路；远程改配置的鉴权是 **P5-4** 的事 |
| **配置下发到 `cmd/gateway` 的配置模板** | **P5-2 的下游 / 另开卡** | 本卡**不**往 `config/gateway.example.conf` 写新开关（那会牵动 P4-8~P4-11 的验收） |
| **`control` 的运维手册** | **P5-2 或另开卡** | `docs/gateway-ops.md` **只写 `cmd/gateway` 的命令** ⇒ `control` 的手册**另写一份**，别塞进去 |

---

## 八、Task

### Task 1: 协议 + 主控侧 —— `internal/control/config.go` + `internal/control/master/config.go`

**Files:**
- Create: `internal/control/config.go`
- Create: `internal/control/config_test.go`
- Create: `internal/control/master/config.go`
- Create: `internal/control/master/config_test.go`
- Modify: `internal/control/protocol.go`（**只加两个字段**，见 §3.2）
- Modify: `internal/control/master/server.go`（**只加 `ServerOption` + 两处响应带上快照**，见 §3.4）
- Modify: `internal/control/master/server_test.go`（加 T52.8 / T52.9 的断言）
- Modify: `cmd/control/main.go`（master 加 `-rules-file` / `-rules-interval` + 重读循环，见 §3.7）
- Modify: `cmd/control/main_test.go`（加 T52.7 / T52.8 的断言）

**Interfaces:**
- Consumes: P5-1 的 `control.NodeInfo` / `control.RegisterResponse` / `control.HeartbeatResponse`、`master.Registry`。
- Produces: `control.NodeConfig` / `control.ConfigSnapshot` / `control.Newer` / `control.NodeConfig.Validate`；
  `master.ConfigStore`（`NewConfigStore` / `Path` / `Reload` / `Snapshot`）；`master.WithConfigStore`。

- [ ] **Step 1: 写 `internal/control/config.go` + `config_test.go`** —— 照抄 §3.1；测试覆盖 T52.3（负数被拦）与 `Newer` 的三种比较。
- [ ] **Step 2: 跑测试确认过**：`go test ./internal/control/ -count=1`
- [ ] **Step 3: 写 `internal/control/master/config.go` + `config_test.go`** —— 照抄 §3.3；测试覆盖 T52.1~T52.7（**用 `t.TempDir()` 写真实文件**，不许 mock 掉 `os.ReadFile`）。
- [ ] **Step 4: 跑测试确认过**：`go test ./internal/control/master/ -count=1`
- [ ] **Step 5: 给 `protocol.go` 的两个响应加 `Config` 字段** —— 照抄 §3.2。
- [ ] **Step 6: 给 `master/server.go` 加 `ServerOption` + 两处响应带上快照** —— 照抄 §3.4；`server_test.go` 加 T52.8 / T52.9 的断言。
- [ ] **Step 7: 跑测试确认过**：`go test ./internal/control/... -count=1`
- [ ] **Step 8: 给 `cmd/control/main.go` 加 `-rules-file` / `-rules-interval` + 重读循环** —— 照抄 §3.7；`main_test.go` 加 T52.7 的断言。
- [ ] **Step 9: 跑测试确认过**：`go test ./cmd/control/ -count=1`
- [ ] **Step 10: 提交**（显式 pathspec）

```bash
git add -- internal/control/config.go internal/control/config_test.go \
  internal/control/master/config.go internal/control/master/config_test.go \
  internal/control/protocol.go internal/control/master/server.go internal/control/master/server_test.go \
  cmd/control/main.go cmd/control/main_test.go
```

### Task 2: 节点侧接收与版本比较 —— `internal/control/agent/agent.go`

**Files:**
- Modify: `internal/control/agent/agent.go`（照抄 §3.5）
- Modify: `internal/control/agent/agent_test.go`（加 T52.10~T52.16 的断言）

**Interfaces:**
- Consumes: Task 1 的 `control.ConfigSnapshot` / `control.Newer` / 两个响应里的 `Config` 字段。
- Produces: `agent.Config.ApplyConfig func(control.NodeConfig) error`；`agent.Agent` 的版本比较行为。

- [ ] **Step 1: 给 `agent.Config` 加 `ApplyConfig` 字段** —— 照抄 §3.5。
- [ ] **Step 2: 给 `Agent` 加 `configVersion` + 四个方法** —— 照抄 §3.5。
- [ ] **Step 3: 在 `Register` / `Heartbeat` 里调 `applySnapshot`；在 404 分支里 `resetConfigVersion`** —— 照抄 §3.5。
- [ ] **Step 4: 改 `metrics` 带上 `config_version`** —— 照抄 §3.5（**不许污染调用方的 map**）。
- [ ] **Step 5: 写测试**：T52.10（版本更大 ⇒ 应用）、T52.11（版本更小 ⇒ 不应用）、T52.12（相同 ⇒ 不应用）、
  T52.13（version=0 ⇒ 不应用）、T52.14（应用失败 ⇒ 走 OnError、版本不更新）、T52.15（404 ⇒ 版本重置 ⇒ 能接受更小的版本）、
  T52.16（metrics 里有 `config_version`）。
- [ ] **Step 6: 跑测试确认过**：`go test ./internal/control/... -count=1`
- [ ] **Step 7: 做变异自证** P52-M4 / P52-M5 / P52-M6 / P52-M7（锚点逐字且唯一、命中数贴出来）。
- [ ] **Step 8: 提交**（显式 pathspec）

```bash
git add -- internal/control/agent/agent.go internal/control/agent/agent_test.go
```

### Task 3: 热生效 + 挂进 `cmd/gateway serve` —— `internal/gateway/limiter.go` + `cmd/gateway/main.go`

**Files:**
- Modify: `internal/gateway/limiter.go`（照抄 §3.6）
- Modify: `internal/gateway/limiter_test.go`（加 T52.17 的断言）
- Modify: `cmd/gateway/main.go`（照抄 §3.8）
- Modify: `cmd/gateway/main_test.go`（**改 `buildServer` 的调用点** + 加 T52.18 / T52.20 的断言）
- Modify: `cmd/gateway/worker_test.go`（**只改 `buildServer` 的调用点**，一个字都不许多改）

**Interfaces:**
- Consumes: Task 1 的 `control.NodeConfig`；Task 2 的 `agent.Config.ApplyConfig`。
- Produces: `gateway.LimiterConfig.Unlimited`；`cmd/gateway` 的 `-control-master` / `-control-node-id` /
  `-control-secret` / `-control-interval` 四个开关。

- [ ] **Step 1: 给 `LimiterConfig` 加 `Unlimited`；`validate()` 提前放行；`Allow` 短路** —— 照抄 §3.6；
  `limiter_test.go` 加 T52.17。
- [ ] **Step 2: 跑测试确认过**：`go test ./internal/gateway/ -count=1`
- [ ] **Step 3: 改 `cmd/gateway/main.go`** —— 照抄 §3.8：`serverParts` 结构体、`buildServer` 改签名、限流器**总是装**、
  `runServe` 里内嵌 agent、`limiterConfigFrom`。
- [ ] **Step 4: 改 `cmd/gateway/main_test.go` 与 `cmd/gateway/worker_test.go` 的 `buildServer` 调用点** ——
  ⚠️ **只许改调用点**（返回值从 4 个变成 1 个结构体），**不许**趁机改这两个文件的其它任何断言。
- [ ] **Step 5: 写测试** —— T52.18（速率 0 ⇒ Unlimited）、T52.19（端到端：起主控 + 起网关 ⇒ 改规则文件 ⇒ 网关的并发数与限流规则变了）、
  T52.20（不给 `-control-master` ⇒ 行为不变）、T52.21（密钥不进日志）。
- [ ] **Step 6: 跑测试确认过**：`go test ./... -count=1`
- [ ] **Step 7: 做变异自证** P52-M8 / P52-M9 / P52-M10。
- [ ] **Step 8: 提交**（显式 pathspec）

```bash
git add -- internal/gateway/limiter.go internal/gateway/limiter_test.go \
  cmd/gateway/main.go cmd/gateway/main_test.go cmd/gateway/worker_test.go
```

---

## 九、明确不做

- ❌ **远程改配置的接口** —— 鉴权是 P5-4 的事（见 **D2**）。
- ❌ **增量配置合并 / 局部更新** —— 卡片明写「不做增量合并」。
- ❌ **配置的持久化与多主控** —— 见「下游义务」。
- ❌ **把新开关写进 `config/gateway.example.conf`** —— 会牵动 P4-8~P4-11 的验收；归下游卡。
- ❌ **改 `internal/pool` / `internal/token` / `internal/usage`** —— P5-3 的地盘。
- ❌ **给 `cmd/gateway` 写 `control` 的运维手册** —— 归下游卡。

---

## 十、协调方订正与验证记录

### 第一轮（落盘前的自查 + 仓库外副本实测）

- ⚠️ **实测前先核了两件事**（这决定了方案能不能成立）：
  ① `internal/pool/loader.go:83` 的 `SetConcurrency` —— 注释原文「**下一次取号立刻生效** —— 不需要重建加载器」⇒ **并发数热改有接入口**。
  ② `internal/gateway/limiter.go:270` 的 `SetConfig` —— 注释原文「**热改限流规则（P5-2 配置下发的前置）**」⇒ **限流规则热改也有接入口**。
  ⇒ **本卡不需要发明新的热更新机制**，P4 早就把接入口留好了。
- ⚠️ **发现并订正了三个「照抄就会踩」的坑**：
  ① **`LimiterConfig` 的零值会被填成默认值** —— `rate=0` 在 `control.NodeConfig` 里是「不限流」，
     但在 `gateway.LimiterConfig` 里会被 `withDefaults` 填成 **1.0 张/秒** ⇒ 必须显式翻译成 `Unlimited`（**D7** / 变异 P52-M9）。
  ② **限流器「以前是按需装」的** —— 不装就永远装不上 ⇒ 主控下发的限流规则热生效不了 ⇒ 改成**总是装 + `Unlimited`**；
     ⚠️ 但 `Unlimited` 时 `validate()` **必须提前放行**，否则 `-burst=2`（不带 `-rate`）会从「能起」变成「起不来」⇒ **回归**。
  ③ **主控重启后版本号归零** —— 节点手里是旧版本就会**永远拒绝**新版本 ⇒ 必须「404 ⇒ 重置本地版本」（**D3**）。
- ⚠️ **仓库外副本实测**（`D:/tmp/p52`，`git archive HEAD` 出的干净树 + 抽出上面的参考实现）：
  `go build ./...` rc=0、`go vet ./...` rc=0、**gofmt 干净**；
  **自己写的冒烟测试**（临时、不入库）覆盖：规则文件读坏 ⇒ 旧配置不变；内容变了 ⇒ 版本 +1；
  心跳响应里带快照；节点收到更小的版本 ⇒ 不应用；`Unlimited` 的限流器直接放行、`SetConfig` 之后开始限流；
  `rate=0` ⇒ 翻译成 `Unlimited` ⇒ **全绿**。**临时探针用完即删。**

### 第二轮（仓库外副本实测抓到**方案自己的一个真 bug** ⇒ 订正方案后再派发）

- ⚠️ **实测抓到 `applyControlConfig` 的顺序 bug** ——
  初稿是「先 `Loader.SetConcurrency`，再 `Limiter.SetConfig`」，
  而 `SetConfig` **会失败**（桶容量 < `MaxImages`）⇒ 失败时**并发已经改了、限流没改**
  ⇒ **半改半留** ⇒ 与「宁可保持旧规则，也不要半改半留」这句注释**自相矛盾**。
  ⇒ 探针 `TestProbeApplyControlConfigRejectsBadBurst` **真的红了**：
  「失败时并发不该改，got 27」（27 = 9 并发 × 3 倍数 ⇒ 并发确实被改了）。
  ⇒ **订正方案 §3.8**：`SetConfig` 挪到前面（它会失败），`SetConcurrency` 放最后（它不会失败）。
  ⇒ 同步加了用例 **T52.22** 与变异 **P52-M11**。
- ⚠️ **顺手把 `ApplyConfig` 的闭包提成具名函数 `applyControlConfig`** ——
  初稿把逻辑写在 `runServe` 的闭包里 ⇒ **端到端那条用例根本没法直接测**（要起整个网关进程）。
  ⇒ 提成具名函数后，`cmd/gateway` 的测试能直接造一个 `serverParts` 调它 ⇒ **T52.19 / T52.22 有了牙**。
- ⚠️ **§3.4 的两处响应改成赋值式**（`resp.Config = s.configs.Snapshot()`）——
  初稿写的是「重新拼一个完整的响应字面量」，那会**把字段名抄第二份** ⇒ 协议字段一改就漂。
  ⇒ 改成在 `reg.Register` / `reg.Heartbeat` 返回的结构体上**补一个字段**，字段名只有一处。
- ⚠️ **修掉初稿里一个乱码**（`每��心跳` ⇒ `每次心跳`）—— 那是落盘时的编码事故。
- ⚠️ **第二轮仓库外实测**（同一棵 `D:/tmp/p52`，探针扩充到 **9 条**）：
  `build` rc=0、`vet` rc=0、**全仓 29 个包全绿、FAIL 数 = 0**、**动过的 10 个文件 gofmt 全干净**；
  探针覆盖：规则文件读不到 / 非法 JSON / 负数 ⇒ **旧配置不变**；内容没变 ⇒ 版本不动；
  内容变了 ⇒ 版本 +1；**注册响应与心跳响应都带快照**；版本更大 ⇒ 应用；
  版本更小（乱序）/ 相同（重复）/ `version=0` ⇒ **都不应用**；应用失败 ⇒ **走 OnError 且版本不更新**、
  下次会重试；**404 ⇒ 版本重置 ⇒ 之后能接受更小的版本**；`metrics` 里有 `config_version`
  **且不污染调用方的 map**；`Unlimited` ⇒ 放行、`SetConfig` 之后开始限流；
  **`rate=0` ⇒ 翻译成 `Unlimited`（不是「限流 1 张/秒」）**；`Unlimited` 时 `validate()` 提前放行
  ⇒ **`-burst=2` 不带 `-rate` 仍然能起**（否则是回归）；**端到端**：主控（真 `master.NewServer` + 真规则文件）
  ⇒ 节点注册 ⇒ **并发数从 4 变成 12、限流器从不限流变成限流** ⇒ **全部绿**。
  **临时探针用完即删**（`D:/tmp/p52` 整棵删除）。
- ⚠️ **两个新文件的 sha1**（口径：**去尾换行** —— 方案代码块不带文件末尾换行、工作区文件带）：
  `internal/control/config.go` = `5ca4b475524b`；`internal/control/master/config.go` = `a9b5adb12070`
  ⇒ **方案里的代码块与仓库外实测文件逐字一致**。

### 第三轮（Task 1 交回后的**独立验收** ⇒ 方案再订正一次，让方案 ≡ 交付）

- ✅ **协调方独立验收**（**不信报告**）：
  - 改动范围**没越界**：`1641b61` 只动 9 个允许清单里的文件 + 指定的报告文件；
  - `build`/`vet` rc=0、**全仓 30 个包全绿、FAIL 数 = 0**；
  - **索引版 `gofmt -d`** 对 9 个文件逐个**为空**；
  - **凭据扫描零命中**（只有 git 作者邮箱，那是 P0-8 已知项，不是代码里的凭据）；
  - **协调方自己重跑三条变异**（`P52-M1` / `P52-M2` / `P52-M3`）——
    锚点命中数**都是 1**、**全是真红**（**没有编译失败、没有 panic**）、
    **各自只红在指定的那条用例上**、还原后 sha1 **与变异前一致**。
    （还原一律用**仓库外 pristine 副本 `cp`** 拷回，**没用 `git checkout --`**；探针用完即删。）
- ⚠️ **实现者报了两处「与参考实现的偏离」，都是对的 ⇒ 订正方案**：
  1. **`ConfigStore.Reload` 的版本号自增拆成「首份 = 1 / 其后 ++」两支** ——
     与原来的 `s.version++` **语义等价**，但好处是 **变异 P52-M1 只需要打掉 `else` 分支** ⇒
     **只红 T52.6，不会连带打红 T52.4** ⇒ 变异更精准、失败更好定位。
     ⇒ §3.3 已改成与交付逐字一致。
  2. **规则文件的「启动首读」挪到 `runMaster` 且在 `Serve` 之前** + 抽出 `reportReload` ——
     只按间隔重读的话，主控启动后头一个间隔（默认 2 秒）里**手上没有配置** ⇒
     这段时间注册进来的节点拿到「无配置」响应 ⇒ **要再等一个心跳周期（默认 10 秒）才拿到第一份配置**。
     ⇒ 启动时先读一次 ⇒ **主控一开张就有配置可下发**。
     ⇒ §3.7 已改成与交付逐字一致。
- ⚠️ **方案 §3.2 的心跳响应注释**也补成了完整代码块（原文只有一句散文描述）⇒ 与交付逐字一致。
- ⚠️ **实现者自报的 4 条顾虑，本轮的处置**：
  - **「主控重启后版本号从 1 重来、节点本地版本可能更大 ⇒ 节点会静默不应用」** ——
    **这正是 Task 2 的活**（T52.15「404 ⇒ 本地版本归零」），方案 §3.5 已经写死；
    ⚠️ **归零必须发生在重新注册之前**，Task 2 的 brief 要写死这一点。
  - **「全量替换 + 零值语义 ⇒ 规则文件漏写一个字段 = 该项限流被关掉，且不报错」** ——
    这是**方案 D4 明写的设计取舍**（卡片「坑」也明写「不做增量合并」），
    不是缺陷；记进 `deferred-minors.md` 留待整分支评审处置。
  - **「桶容量 ≥ MaxImages 只能节点侧查 ⇒ 主控看不出来」** ——
    方案 D6/§3.8 已经设计了靠节点的 `config_version` 指标暴露，Task 2 会实现（T52.16）。
  - **「生效延迟最坏 ≈ 2s + 10s ≈ 12 秒」** —— 这是方案 **D9** 的「约定时间」，不是缺陷。
- ⚠️ **向后兼容提醒**（实现者顾虑 6）：协议是**加字段**，老节点会**静默忽略** `config`（不报错）
  ⇒ 排查时别误判成「主控没下发」。⇒ 记进 `deferred-minors.md`。

### 第四轮（Task 1 评审：**规格 ❌ / 质量需修改**，0 Critical / 3 Important / 5 Minor ⇒ 修复轮 1/5）

- ⚠️ **评审结论**：实现本体扎实（协议 / 规则文件 / 版本号 / 响应塞快照），
  T52.1~T52.9 全部有牙、三条变异独立复核全真红；**卡在一条硬约束 + 两条护栏缺口**。
- ⚠️ **协调方自己复核了三条 Important（不信评审报告）**：
  - **I1 成立**：`cmd/control/main_test.go` 的 `TestRunMaster_起真服务器` 里
    **一段既有的「主控收到取消后干净退出」断言被删掉了**（8 行）
    ⇒ brief 对该文件写的是「只许**加**断言，别改既有断言」⇒ **硬约束被违反**。
    ⚠️ **偏偏这次给 `runMaster` 加了新 goroutine** ⇒ 最该保留这条断言的时候把它丢了。
  - **I2 成立**：`-rules-file` / `-rules-interval` **零测试覆盖** ——
    新用例直接构造 `options` 结构体，**绕开了 `parseCommand`**。
    ⚠️ **实测**：把开关名改成 `-rulesfiles` ⇒ **`cmd/control` 整包仍然全绿**
    ⇒ 运维照文档敲 `-rules-file` 会被 flag 包拒掉，而 CI 一声不响。
  - **I3 成立**：规则文件用普通 `json.Unmarshal` ⇒ **字段名拼错被静默忽略**。
    ⚠️ **实测**（仓库外小程序）：`{"concurrency":4,"globalRate":5,"RATE":9}`
    ⇒ `globalRate` 被**静默忽略** ⇒ `GlobalRate` 仍是 0 ⇒ **全局限流被静默关掉，不报错**。
    ⇒ **根因在方案 §3.3 的参考实现里** ⇒ **先订正方案**（见下），不是实现有罪。
- ⚠️ **第四次订正方案**：
  1. **§3.3**：`json.Unmarshal` ⇒ `json.NewDecoder` + **`DisallowUnknownFields()`**
     + **尾部内容检查**（`dec.More()` ⇒ 不许有第二个 JSON）。
     ⚠️ **为什么必须改**：拼错字段名是**比漏写字段更隐蔽的静默失败**
     —— 漏写是 D4 明写的设计取舍（**M637**），拼错则是**没人拍板过的静默面**。
  2. **§3.7**：「控制面已启动」那行提示**挪到预读之后** ——
     它既是运维的「我起来了」信号，也是**测试的同步点** ⇒ 打在预读之前 ⇒
     「看到已启动」与「主控已有配置」之间有一段**不确定的窗口** ⇒ 测试会偶发失败，
     而且**测的是假场景**。
  3. **§五 加 T52.23**（字段名拼错必须报错并沿用旧配置）；**§六 加 P52-M12**（去掉 `DisallowUnknownFields` ⇒ T52.23 变红）。
- ⚠️ **顺带抓到协调方自己的一个错**：第三轮用脚本重写 §3.7 时，`cut()` 的结束标记
  把**尾行**一起吃掉了 ⇒ **方案里那两个代码块是截断的**（少了 `ReadHeaderTimeout` 那几行、
  少了 `go reloadRules(...)` 那行）⇒ **已整节重写**。
  ⇒ **教训**：改方案时**代码块要么整段照抄、要么逐行手写**，不许用带结束标记的切片拼接。

### 第五轮（修复轮 1/5 交回后的**协调方独立验收** ⇒ 方案再订正一次：**§3.7 的三处 Go 字符串被写坏了**）

- ✅ **协调方独立验收修复轮 1/5**（**不信报告**）：
  - 改动范围**没越界**：`c09b0e9` 只动修复 brief 允许的 **6 个文件**；
  - `build`/`vet` rc=0、**全仓 30 个包全绿、FAIL 数 = 0**；
  - **索引版 `gofmt -d`** 对 4 个改动的 Go 文件**全空**；
  - **凭据扫描零命中**；
  - **I-1 已修好**：`TestRunMaster_起真服务器` 与基线 `d6483ff` **逐字相同**
    （含「收到取消后干净退出」那段断言）⇒ **确实没删既有断言**；
  - **I-2 已修好**：把 `-rules-file` 注册成 `-rulesfiles` ⇒ `cmd/control`
    **真红**在 `TestT52_9_命令行开关名与值被认出来`；
  - **I-3 已修好**：去掉 `dec.DisallowUnknownFields()` ⇒ **真红**在
    `TestConfigStore_字段名拼错时报错并沿用旧配置`；
  - **协调方自己重跑 5 条变异**（P52-M1 / P52-M2 / P52-M3 / P52-M12 + I-2 的开关名）
    —— 锚点命中数**都是 1**、**全是真红**（**没有编译失败、没有 panic**）、
    各自只红在指定用例上、**还原后 sha1 与变异前一致**
    （还原一律用**仓库外 pristine 副本 `cp`**，**没用 `git checkout --`**）。
- ⚠️ **本轮抓到方案自己的第三个真 bug ⇒ 第五次订正方案**：
  - **§3.7 的三处 Go 字符串字面量里丢了反斜杠** ——
    写方案时把 `"控制面已启动: %s\n"` 里的 `\n` 写成了**真换行** ⇒
    **代码块里的 Go 编译不过**（字符串字面量跨行）⇒
    ⚠️ **这是第三轮「整节重写 §3.7」时带进来的**（脚本里的 `\n` 被当成转义吃掉了）。
  - ⇒ 已把三处补回 `\n` 转义；**校验方式**（两条都要过）：
    ① **全方案的 go 代码块里「引号不成对的行数 = 0」**；
    ② **§3.7 的 6 个代码块逐字出现在交付的 `cmd/control/main.go` 里**（**全部 True**）。
  - ⚠️ **交付的代码本来就是对的** ⇒ **这一轮只订正方案，不改交付代码**。
- ⚠️ **教训（补进「改方案」纪律）**：
  - 第三轮已经记过一次「**改方案时代码块要么整段照抄、要么逐行手写**」——
    ⚠️ **这次是同一个坑的另一个变体**：手写时**字符串里的 `\n` 会被当成真换行**。
  - ⇒ **新增一条硬约束**：**方案落盘后必须扫一遍「代码块内引号不成对的行」**，
    且**每个代码块都要能在仓库外编译过**（片段也要把 `\n` 这类转义补齐再验）。

### 第六轮（Task 2 交回后的**协调方独立验收** ⇒ 方案再订正一次：**注释与「变异自证」的精度**）

- ✅ **协调方独立验收**（**不信报告**，全部自己重跑）：
  - 改动范围**没越界**：`b476976` 只动 **3 个文件**（`agent.go` + `agent_test.go` + 报告）
    —— **正好是 Task 2 brief 的允许清单**；
  - `build`/`vet` rc=0、**全仓 30 个包全绿、FAIL 数 = 0**（另有 2 个包无测试文件）；
  - **索引版 `gofmt -d`** 对两个改动的 Go 文件**全空**；
  - **凭据扫描零命中**（只有占位值 `test-control-secret` 与 git 作者邮箱 —— P0-8 已知项）；
  - **协调方自己重跑 5 条变异**（P52-M4 / P52-M5 / P52-M6 / P52-M7 + **P52-M13**）
    —— 锚点命中数**都是 1**、**全是真红**（**无编译失败、无 panic**）、
    **各自只红在指定的那一条用例上**、**还原后 sha1 与变异前一致**
    （还原一律用**仓库外 pristine 副本 `cp`**，**没用 `git checkout --`**）。
- ⚠️ **本轮抓到方案与交付的三处不一致 ⇒ 第六次订正方案**（**只改方案，不动交付代码**）：
  1. **§3.5 的 `ApplyConfig` 注释**：交付写的是「它只管把配置**交出去**」，
     方案写的是「**交出来**」⇒ **纯措辞**，方案改成交付的。
  2. **§3.5 的 `metrics()` 注释**：交付**多了一段「例外」注释**
     （因为首行「没有来源就返回 nil」在改完之后**已经失真** —— 现在永远返回一张
     **只含 `config_version`** 的 map）⇒ **实现者保留原文 + 补「例外」把话说圆**，
     是**对的** ⇒ 方案补上**逐字**的同一段。
  3. **§六 的 P52-M5 不够精准**：直接删掉整段版本比较会**连带打红 T52.12 / T52.13**
     ⇒ 已把写法钉死成「**只挡相同版本**」⇒ **只红 T52.11**。
     ⇒ **另补 P52-M13**（没有 `ApplyConfig` 回调时也记版本 ⇒ T52.24）
     —— 原来的变异表**漏了这条分支** ⇒ §五 补 **T52.24**。
- ⚠️ **实现者自报 5 条顾虑，本轮的处置**：
  - **「本机无 gcc ⇒ `-race` 跑不了」** —— 属实（`go test -race` 需要 cgo）⇒
    记进 `deferred-minors.md`（**M651**），**要在有 gcc 的机器上补跑**。
    ⚠️ 本卡**改了并发结构**（`configVersion` 由 `mu` 保护）⇒ 这一条**不是小事**。
  - **「`metrics()` 首行注释失真」** —— 已按上面第 2 点**订正方案**（方案 ≡ 交付），**不用改代码**。
  - **「`metrics()` 永远非 nil ⇒ `Metrics` 不再被 `omitempty` 省略」** —— 属实，
    但**这正是 `config_version` 要被主控看见**的前提 ⇒ 记 **M652**（行为变化备案）。
  - **「P52-M5 按字面写会连带打红三条」** —— 已按上面第 3 点**订正方案**。
  - **「T52.15 用端到端事件序列断言『归零在重新注册之前』」** —— 合理
    （直接观测归零瞬间需要内部探针）⇒ 记 **M653**。

### 第七轮（Task 2 评审：**规格 ✅ / 质量需修改**，0 Critical / **1 Important** / 2 Minor ⇒ 修复轮 1/5）

- ⚠️ **唯一一条 Important（I-1）= 并发 TOCTOU**：
  `applySnapshot` 的「比版本 → 应用 → 记版本」**不是原子的** ——
  「比版本」与「记版本」之间隔着一次**任意的调用方回调**，两步不在同一把锁里
  ⇒ 两个并发的 `applySnapshot` 可以**都**通过版本比较、**都**去应用。
- ⚠️ **协调方自己写了探针复核（打真实代码，用完即删）** ——
  **两个并发的 `applySnapshot` 确实都进入了 `ApplyConfig` 回调** ⇒ **TOCTOU 成立**；
  且在「旧的等新的应用完再应用」的交错下，**最终生效的是旧的那份（v5）**，
  **本地记录的版本也一起退回 5** ⇒ **节点退回旧配置**。
  ⚠️ **对评审者机制描述的一处订正**：评审报告写的是
  「最后生效的是旧的 v5，而**本地记录的版本是 6**」——
  ⚠️ **在当前代码下这一条不可达**（`setConfigVersion(s.Version)` 是无条件执行的，
  记下来的必然是**刚应用的那份**）⇒ 真实的可达后果是
  「**旧配置后到先赢、记录的版本一起退回**」，**不是**「记录 6 却跑 v5」。
  ⚠️ **但 Important 的判定不变** —— 非原子的「比→用→记」本身就是缺陷，
  而且下一轮主控仍会重发新版本 ⇒ 会自愈，**但自愈之前节点跑的是旧配置**
  （并发更宽、限流更松）⇒ 属于本卡要消灭的那类**静默回退**。
- ⚠️ **根因在方案 §3.5 的参考实现里 ⇒ 先订正方案，再修代码**：
  ① **`Agent` 加一把独立的 `applyMu`** —— ⚠️ **不许复用 `mu`**：
     `ApplyConfig` 是**调用方回调**，回调里可能反过来调 agent（比如取 metrics）
     ⇒ 持 `mu` 去调它会**死锁**；
  ② `applySnapshot` 的「比版本 → 应用 → 记版本」**整串持 `applyMu`**；
  ③ **`resetConfigVersion` 同一把锁** —— 否则「归零」可能插在那一串的中间
     ⇒ 刚应用完的版本号被抹掉；
  ④ 锁序固定为 **`applyMu` → `mu`**（`mu` **从不在持 `applyMu` 时被回调方间接持有**）
     ⇒ 不会死锁；
  ⑤ §五 加 **T52.25**（并发应用 ⇒ 回调**不得重入**）、§六 加 **P52-M14**。
- ⚠️ **T52.25 的写法要求（写 brief 时要说清）**：
  这条是「**证明没发生**」的断言 ⇒ 必须用**有界等待**
  （`select { case <-ch: …; case <-time.After(…): … }`），
  **不许**用裸 `time.Sleep` 做同步；
  ⚠️ **有界等待的方向性**：机器越慢越**不会误红**（慢只可能让「第二个没进来」更容易成立）
  ⇒ **不会 flaky**；而变异 P52-M14 去掉锁之后，第二个会**立刻**进来 ⇒ **必定变红**。
- ⚠️ **另两条 Minor（不进修复轮）**：
  **M654**（`Agent` 的文档注释已过时 —— 仍写「只写 session 与 interval」，
  而本任务新增了第三个受保护的字段）、
  **M655**（**注册路径的 404 不清版本** —— `resetConfigVersion` 只挂在心跳 404 分支，
  当前主控的注册端点不回 404 ⇒ **潜伏**）。

### 第八轮（Task 3 评审：**规格 ✅ / 质量需修改**，0 Critical / **3 Important** / 6 Minor ⇒ 修复轮 1/5）

- **评审交回**：评审者 `ac6728c09d20bee57`（opus）⇒ **规格 ✅**（brief 的 10 个代码块
  7 个逐字、另 3 个的出入**恰好**落在 brief §4 授权的 8 处之内；T52.17~T52.22 六条齐全；
  P52-M8~M11 四条锚点唯一、只红指定用例）· **质量需修改** ⇒
  **0 Critical / 3 Important / 6 Minor**。
- ⚠️ **协调方自己复核了三条 Important（不信评审报告），全部成立**：
  - **I-1 · 新引入的 `ctx` 数据竞争**：`runServe` 里 `go func(){ … a.Run(ctx) … }()`
    捕获的是**变量 `ctx` 本身**；而下面 `ctx, stop := signal.NotifyContext(ctx, …)`
    在**同一作用域**里**重新赋值同一个 `ctx` 变量** ⇒ 主协程写、agent 协程读 ⇒
    **按 Go 内存模型就是 data race**；而且「agent 拿到原始 ctx 还是信号派生的 ctx」
    **变成不确定** ⇒ brief §4④ 想要的行为**没有可靠实现**。
    ⚠️ **对照**：worker 那边的写法是对的 —— `cmd/gateway/worker.go:227`
    `workerCtx, cancel := context.WithCancel(ctx)` 是**进协程之前派生一份** ⇒ 那边没有这个问题。
  - **I-2 · 生产接线零覆盖**：T52.19 **自建 agent**，回调体是自己写的
    `return applyControlConfig(parts, c)` ⇒ 它测的是 `applyControlConfig`，
    **不是** `runServe` 里那个 `agent.Config` 字面量里的回调
    ⇒ 变异「把生产回调体改成 `return nil`」⇒ **六条用例全绿**。
  - **I-3 · 「启动时装 Unlimited 限流器」没有任何用例钉住**：
    `buildServer` 里 `Unlimited: o.rate <= 0 && o.globalRate <= 0` 是
    「没给速率 ⇒ 行为与从前完全一致」这条承诺的**唯一实现点**，
    而**没有用例断言启动时它是 `Unlimited`** ⇒ 变异「把判定写反 / 恒 false」
    ⇒ 启动时装一个**有限流**限流器（每调用方 1.0/秒）而**六条新用例大概率全绿**
    ⇒ 产品行为从「不限流」变成「默默限速」—— 正是本卡承诺要避免的回归。
- ⇒ **两条根因都在方案 §3.8 的参考实现里 ⇒ 第八次订正方案**：
  ① **§3.8 的 `runServe` 片段加 `agentCtx := ctx`**（进协程之前把 ctx **取成值**）
     ⇒ 消掉竞争，**同时**确定性地满足 brief §4④「agent 拿到 runServe 的原始 ctx」；
     ⚠️ **不许**为此重构 `runServe`（brief §4④ 明写「不要为此重构」）——
     取值这一步**不改变 runServe 的结构**，只是把值先取出来；
  ② **§3.8 把 agent 的配置抽成具名函数 `controlAgentConfig(parts, logger, o)`**
     ⇒ 测试可以直接拿**生产接线真正会用的那个 `agent.Config`**，
     调它的 `ApplyConfig` ⇒ **生产的回调体就有覆盖了**；
     ⚠️ **回调体不许在 `runServe` 里另写一份**（那正是覆盖落空的根因）；
  ③ §五 加 **T52.26**（生产接线真的改了并发数**和**限流规则）、
     **T52.27**（启动时不限流 ⇒ 连发 11 次都放行）；
  ④ §六 加 **P52-M15 / P52-M16**（两条都能自证真红）与 **P52-M17**
     ⚠️ **P52-M17 自证不了**（数据竞争只有 `-race` 能报，**本机没有 gcc**）
     ⇒ §6.4 写死「如实记录、靠代码审查、**不许编假红**」。
- ⚠️ **6 条 Minor 不进修复轮** ⇒ `deferred-minors.md` **M658~M663**。
- ⚠️ **评审请我裁决的语义点（`rate=0` 的口径）—— 维持上一轮的结论，不在本卡改**：
  `internal/control/config.go` 的注释写「0 ⇒ 不限流」，而 `limiterConfigFrom`
  只在「**两个都是 0**」时才翻译成 `Unlimited` ⇒ **混合情况**（`rate=0, global_rate=3`）
  **每调用方速率落到默认 1.0/秒**。
  ⚠️ **这不是本卡引入的**（改本卡之前 `cmd/gateway` 的 `-rate`/`-global-rate` 就是同一口径，
  开关帮助文本也写着「0 = 不限流」）⇒ **产品既有语义**；方案 D7 把 `Unlimited` 设计成二元状态。
  ⚠️ **但协议注释与实现不符**（那是**对运维的承诺**）⇒ 作为**文档缺陷**成立 ⇒ **需要用户拍板**：
  (a) **改注释对齐现状**（最小、最安全）；或 (b) 若产品语义本应是「单维不限流」，
  则要给 `LimiterConfig` 加**两个独立**的 unlimited 标志并改 `withDefaults` ⇒ **设计变更，另开卡**。
  ⇒ **协调方的建议是 (a)**，但**裁决权在用户**（与上一轮汇报一致）。
  ⚠️ **同族一条**：`Burst` 的「0 ⇒ 用节点自己的默认值」在 `limiterConfigFrom` 里
  被原样传下去 ⇒ `withDefaults` 填成硬编码的 `DefaultPerKeyBurst`(=10) ⇒
  节点的**本地 `-burst` 值被主控的一条「0」悄悄顶掉** ⇒ 一并记入待裁决。


### 第九轮（Task 3 修复轮 1/5 复评：**规格 ✅ / 质量 Approved**，0 Critical / **0 Important** / 3 Minor ⇒ 收口）

- **复评交回**：复评者 `ac6728c09d20bee57`（resume），提交 `6ddc331`（**只新增报告文件，范围干净**）。
- **三条 Important 逐条 ADDRESSED**：
  - **I-1**：`ctx` **全量审计**（`runServe` 内 12 处命中逐个归类）⇒
    `:449` 按值传参、`:478` 按值拷贝、`:499` 是**唯一写点**、`:509` 主协程读
    ⇒ **`runServe` 内再无 goroutine 捕获 `ctx` 变量** ⇒ 竞争**彻底消除**（不是概率降低）。
    附带的语义收益：agent 拿到的 ctx 从「随机」变「**确定 = 原始 ctx**」⇒ 恢复了 brief §4④ 的本意。
  - **I-2**：根因修掉（生产唯一调用点 `main.go:468`）⇒ **T52.26** 调的是
    **该函数返回的** `ApplyConfig` ⇒ 并发（**比例断言**）与限流（`assertBurst`）**两条断言都在**；
    `GlobalBurst:50` ≥ `MaxImages` ⇒ 不会红在错误的地方。
  - **I-3**：**T52.27** ⇒ 不限流时同一 key 连发 11 次全放行 + `Limiter != nil`；上一轮的 M-6 一并补上。
- ⚠️ **复评的三条特别表态（协调方已按此处置）**：
  ① **P52-M17「如实记录」成立，且不应补源码级断言** —— grep 式断言「钉文本不钉行为，脆且零价值」；
     正确闭合是**在有 gcc 的机器补跑 `-race`** ⇒ **M651 的处置范围已补上 `./cmd/gateway/...`**
     （**I-1 的工具背书就靠这一条闭合**）。
  ② 残余缺口（`agent.New(controlAgentConfig(...))` 那行**只有编译保障**）**成立但可接受**：
     爆炸半径小且**吵闹**（网关不再应用配置 ⇒ `config_version` 不动 ⇒ 运维立刻发现）⇒
     **登记 deferred minor（M666），不必为此再开一轮**。
  ③ T52.27 依赖 `MaxImages == 10` 的担心成立，**有一行解法**
     （`gateway.DefaultPerKeyBurst+1`；该常量是**导出**的，`main_test.go` 已 import 该包）⇒ **M664**。
  ④ T52.26 的 `Rate: 2` 留了一个 0.5s 的理论 flaky 窗口 ⇒ 改 `0.001` 即可 ⇒ **M665**。
- ⚠️ **审计链缺口已补**：Task 3 的评审者**只交了结论、没写报告文件** ⇒
  **协调方代为落盘** `docs/orchestration/reports/P5-2-task3-review.md`（**原样记录，不添不加、不改判**）。
- ⇒ **Task 3 complete ✅** ⇒ **P5-2 整卡收口 ✅**（`status: done` / `stage: archive`）。
- ⚠️ **本卡遗留的下游义务**（**未做，另开卡**）：
  ① `config/gateway.example.conf` 里**不写**本卡的新开关（`docs/gateway-ops.md` 同款）——
     那份手册的验收写死「手册里出现的每条命令都能在 `cmd/gateway` 的子命令表里找到」；
  ② **配置的持久化 / 多主控**（本卡的规则文件是**单机**的）；
  ③ **谁能改配置（远程管理面）** ⇒ **P5-4**。
- ⚠️ **仍挂用户裁决的一条**：**C-1**（协议注释「0 ⇒ 不限流」在**混合情况**下不成立）——
  协调方建议 **(a) 改注释对齐现状**（最小最安全），**(b)** 若产品语义本应是「单维不限流」则**设计变更、另开卡**。
