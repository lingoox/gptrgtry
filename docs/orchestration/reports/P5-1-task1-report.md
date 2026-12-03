# P5-1 Task 1 报告 —— 控制面协议 + 主控侧（节点目录 / 存活状态机 / HTTP 面）

- 卡片：`docs/orchestration/tasks/P5-1.md`
- brief：`.superpowers/sdd/2026-12-03-p5-1-node-registration-health/task-1-brief.md`
- BASE：`50bf1ef`
- 实现者：Task 1 实现者（Claude Code）
- 状态：**DONE**
- 提交：
  - **`61d9c07`** —— `feat(control): 节点注册协议 + 主控侧节点目录与状态机`（5 个实现/测试文件，1306 行新增）
  - **`98eaafa`** —— `test(control): 补协议 JSON 字段名与路径常量契约测试`（1 个测试文件，95 行新增）

---

## 1 · 五个文件各做了什么

| 文件 | 做了什么 |
|---|---|
| `internal/control/protocol.go`（新建，128 行） | **线上协议层**：端点路径常量（`/control/v1/nodes/register`、`/control/v1/nodes/heartbeat`、`/control/v1/nodes`、`/control/v1/health`）、节点状态常量（`healthy`/`suspect`/`lost`/`draining`）、默认时间参数（心跳 10s / TTL 30s / 宽限 30s）、六个报文类型（`NodeInfo` / `RegisterRequest` / `RegisterResponse` / `HeartbeatRequest` / `HeartbeatResponse` / `NodeListResponse`）。**零业务逻辑** —— 只有类型与常量。 |
| `internal/control/master/registry.go`（新建，200 行） | **节点目录**（内存，`map[node_id]NodeInfo`，`sync.Mutex` 保护）：`New`（构造期校验 `TTL > 心跳间隔`，否则直接报错）、`Options`（返回填完默认值的生效选项）、`Register`（**upsert**：同 `node_id` 换 `session_id` 直接覆盖）、`Heartbeat`（`session_id` 对不上 ⇒ `ErrUnknownNode`；`draining=true` ⇒ 状态 `draining`；顺带刷新指标）、`Sweep`（按 `LastHeartbeat` 距今时长算 `healthy`/`suspect`/`lost`，`draining` 是终态跳过）、`List`（`node_id` 升序）、`Get`（不存在 ⇒ `ErrUnknownNode`）。时钟可注入（`Options.Now`）。 |
| `internal/control/master/server.go`（新建，149 行） | **主控 HTTP 面**：`NewServer`（复制「节点名→密钥」表）、`authenticate`（`Authorization: Bearer <密钥>`，`crypto/subtle.ConstantTimeCompare` 逐个比对，**密钥不进错误文本**）、`Handler`（`http.ServeMux` 挂 4 条路径）、四个 handler（注册/心跳 401·403·404·400、列表要鉴权、主控自身健康**不鉴权**）、`writeJSON`。 |
| `internal/control/master/registry_test.go`（新建，471 行） | 目录层用例（T51.1~T51.7、T51.11 + 6 个补充用例）。**可推进的固定时钟** `testClock`（`Now: clk.now`，测试里 `clk.advance(...)`），**零 `time.Sleep`**。 |
| `internal/control/master/server_test.go`（新建，453 行） | HTTP 层用例（T51.8、T51.9、T51.12、T51.13 + 方法/坏 JSON/列表/协议契约补充）。全程 `net/http/httptest` **离线**；密钥一律占位值 `test-control-secret`。 |

> ⚠️ **实现照抄 brief 附一的参考实现（§3.1~§3.3）逐字**，只有一处空白差异：`registry.go` 里 `HeartbeatResponse{OK: true, ...}` 的对齐空格与 `gofmt` 不符（brief 那份少一个空格）⇒ 对该文件跑了一次 `gofmt -w`，**逻辑零改动**；已用 `git show :<file> | gofmt -d` 复核索引版五个文件全部干净。

---

## 2 · 用例表逐条

| 用例 | 覆盖它的测试函数 | 断言了什么 |
|---|---|---|
| **T51.1** 注册 | `TestRegistryRegister` | 注册后 `List()` 恰有 1 条；`NodeID`/`Addr`/`Version`/`SessionID` 逐个相等；`State == healthy`；`LastHeartbeat`/`RegisteredAt` 等于当前时钟；响应里 `HeartbeatIntervalSeconds == 10`、`TTLSeconds == 30`。 |
| **T51.2** 注册幂等 | `TestRegistryRegisterUpsert` | 同 `node_id` 换 `session_id` 再注册**不报错**；列表**仍是 1 条**（不是 2 条）；`SessionID` 已更新为 `sess-2`；`Addr` 被覆盖；`RegisteredAt` 被刷新。 |
| **T51.3** 心跳 | `TestRegistryHeartbeat` | 心跳**前**取一次 `LastHeartbeat`，推进时钟后心跳，再取一次 ⇒ `After(before)` **且**等于新时刻（不是恒真断言）；状态仍 `healthy`；响应 `OK==true`、间隔 10s。 |
| **T51.4** 状态机 | `TestRegistryStateMachine` | **三段断言**：刚注册 ⇒ `healthy`；推进 31s（过 TTL 30s、没过 TTL+Grace 60s）⇒ `suspect`；再推进 31s ⇒ `lost`。⚠️ 只断言一个的话「永远 suspect」的坏实现也能过，所以三段都断言。 |
| **T51.5** session 不符 | `TestRegistryHeartbeatSessionMismatch`（目录层）+ `TestServerHeartbeatSessionMismatchIs404`（HTTP 层） | 目录层：`errors.Is(err, ErrUnknownNode)` 为真；HTTP 层：状态码 **404**（不是 200/500）。 |
| **T51.6** 主动下线 | `TestRegistryDrainingIsTerminal` | 心跳带 `draining=true` ⇒ 状态 `draining`；**再推进 120s（过 TTL+Grace）⇒ 仍是 `draining`**（终态，没被扫成 suspect/lost）。 |
| **T51.7** 排序 | `TestRegistryListSorted` | 按 `node-c`、`node-a`、`node-b` 乱序注册 ⇒ 列表第 0/1/2 个分别是 `node-a`/`node-b`/`node-c`。 |
| **T51.8** 鉴权 | `TestServerAuth`（5 个子用例） | ①错密钥 ⇒ **401**；②没带 `Authorization` ⇒ **401**；③正确密钥 + 别的 `node_id` ⇒ **403**；④正确密钥 + 对的 `node_id` ⇒ **200** 且响应体解出 `NodeID`；⑤列表接口也要鉴权（错密钥 401、对密钥 200）。 |
| **T51.9** 目录清空 | `TestServerEmptyRegistryHeartbeatIs404` | 在目录 A 里注册过 → 换一个**空目录 B** 起主控 ⇒ 心跳 ⇒ **404** 且错误文本含「重新注册」；随后重新注册 ⇒ **200**（agent 的补救路径成立）。 |
| **T51.11** 构造期校验 | `TestNewRejectsTTLNotGreaterThanHeartbeat`（2 个子用例：TTL 等于 / 小于心跳间隔）+ `TestNewRejectsTTLWithDefaults` | `master.New` **直接报错**且返回 `nil` registry；只给 TTL 不给心跳间隔时也报错（默认值 10s 参与比较）。 |
| **T51.12** 凭据卫生 | `TestServerCredentialHygiene`（4 个子用例） | **逐条断言真实密钥值 `test-control-secret` 不出现**：①鉴权失败 401 的响应体；②主控 4xx（403）的响应体；③主控 4xx（404）的响应体；④连接失败（对着已关闭的 httptest 服务器发请求）的 `err.Error()`。⚠️ 断言的是**真实值不出现**，不是断言「`***` 出现没出现」。 |
| **T51.13** 主控自检 | `TestServerHealth` | `GET /control/v1/health`（**不带** Authorization）⇒ **200**；解出 `status == "ok"`；`nodes` 从 0 变 1（注册一个节点后再查）。 |

**不属本 Task 的用例**（在 brief 里已划给 Task 2/3，本卡不实现、也不假装覆盖）：
- **T51.10** agent 循环（注册→周期心跳→404 重新注册→退避重试）⇒ `internal/control/agent` 是 Task 3 的活；本卡只提供主控侧 404 语义（T51.5/T51.9 已钉死「404 = 请重新注册」）。
- **T51.14** 端到端（`cmd/control master` + `cmd/control agent` 真二进制）⇒ `cmd/control` 是 Task 2 的活。

**本卡额外补的用例**（不在用例表里，但值得钉住）：
- `TestOptionsDefaults` —— 三个默认时间参数 + `Now` 非 nil。
- `TestRegistryGraceZeroUsesDefault` —— **专门盯住「`Grace` 零值兜底写成 `< 0`」那个坑**（见 §4 的 P51-M9）。
- `TestRegistryInvalidNode` —— `node_id`/`session_id` 为空 ⇒ `ErrInvalidNode`。
- `TestRegistryGetUnknownNode` —— `Get` 不存在的节点 ⇒ `ErrUnknownNode`。
- `TestRegistryHeartbeatUpdatesMetrics` —— 心跳带指标 ⇒ 目录里的指标被刷新。
- `TestServerListContainsNode` / `TestServerMethodNotAllowed`（405）/ `TestServerBadJSON`（400）。
- `TestProtocolJSONContract` / `TestProtocolPaths` —— **协议字段名契约**：六个报文的 JSON 字段名逐个钉死（且**不许多出**别的字段），四条路径常量必须以 `/control/v1/` 开头（不许与网关的 `/v1/...` 撞）。这两条是给 Task 2/3 兜底的 —— agent 侧照着这些字段名写。

---

## 3 · 变异自证（Step 7）

**还原方式**：每次变异前先把三个实现文件的干净副本拷到仓库外临时目录 `D:/tmp/p51-task1-clean/`（用完已删），
变异 ⇒ 跑目标用例 ⇒ **用 `cp` 把干净副本拷回去**（**全程没用 `git checkout --` / `git restore`**）⇒
`git diff --stat` 确认工作区回到干净状态。
**无一条变异是「编译失败 / panic」的假红** —— 每条都是断言失败（FAIL），见下表的红字输出。

| # | 变异点 | 改了什么（锚点） | 锚点命中数 | 目标用例红没红 | 实际红字输出 |
|---|---|---|---|---|---|
| **P51-M1** | `Registry.Sweep` 的 lost 阈值 | `case age > r.opts.TTL+r.opts.Grace:` → `case age > r.opts.TTL:` | **1** | ✅ 红在 **T51.4** | `registry_test.go:214: 过了 TTL 后的 State = "lost", 期望 "suspect"` |
| **P51-M2** | `Registry.Heartbeat` 的 session 校验 | `if !ok \|\| info.SessionID != req.SessionID {` → `if !ok {` | **1** | ✅ 红在 **T51.5**（目录层 + HTTP 层两处） | `registry_test.go:247: session_id 不符时 Heartbeat 应当报错,却成功了`；`server_test.go:155: 状态码 = 200, 期望 404` |
| **P51-M3** | `Registry.Heartbeat` 的 draining 分支 | `if req.Draining { … } else { … }` 整段 → `info.State = control.StateHealthy` | **1**（`if req.Draining {`） | ✅ 红在 **T51.6** | `registry_test.go:280: 宣告下线后的 State = "healthy", 期望 "draining"` |
| **P51-M4** | `Server.authenticate` 放行 | 循环后的 `return "", false` → `return got, true`（密钥不匹配也放行） | **1**（`for id, want := range s.secrets {` 所在块唯一） | ✅ 红在 **T51.8** | `server_test.go:94: 状态码 = 403, 期望 401`（错密钥）；`server_test.go:132: 状态码 = 200, 期望 401`（列表鉴权） |
| **P51-M5** | `Server.handleRegister` 的 `node_id` 校验 | 删掉 `if req.NodeID != caller { …403… }`（留 `_ = caller` 保证编译） | **1**（锚在「注释行 + 代码行」两行组合上；裸代码 `if req.NodeID != caller {` 命中 **2** —— 注册与心跳各一处，故必须带注释行做唯一上下文） | ✅ 红在 **T51.8** | `server_test.go:110: 状态码 = 200, 期望 403`（正确密钥 + 别的 `node_id`） |
| **P51-M7** | `master.New` 的构造期校验 | `if o.TTL <= o.HeartbeatInterval {` → `if o.TTL <= 0 {` | **1** | ✅ 红在 **T51.11** | `registry_test.go:334: New 应当报错,却成功了`（两个子用例）+ `registry_test.go:346: TTL(5s) 小于默认心跳间隔(10s)时 New 应当报错,却成功了` |
| **P51-M8** | `Registry.Register` 的 upsert | 在写入前插入「同 `node_id` 已存在就报错」 | **1**（`r.nodes[req.NodeID] = control.NodeInfo{`） | ✅ 红在 **T51.2** | `registry_test.go:120: 重复注册应当是 upsert(不报错),却报错: 节点信息不合法: 节点已存在` |
| **P51-M6** | `Agent.Run` 的 404 分支 | — | — | **不适用**：本卡没有 agent（`internal/control/agent` 是 Task 3 的活）⇒ 留给 Task 3 的实现者做 | — |
| **P51-M9**（**自加**，brief 之外） | `Options.withDefaults` 的宽限兜底 | `if o.Grace <= 0 {` → `if o.Grace < 0 {` | **1** | ✅ 红在两个守护用例 | `registry_test.go:367: 默认宽限 = 0s, 期望 30s`；`registry_test.go:400: 零值宽限下过了 TTL 的 State = "lost", 期望 "suspect"(宽限应是默认的 30s)` |

> ⚠️ **P51-M9 是我额外加的**：brief 里特别提醒过「`Grace` 零值兜底必须是 `<= 0`」，
> 但 brief 的变异表里**没有**这条 ⇒ 我补了一条自证变异，并补了两个守护用例
> （`TestOptionsDefaults` / `TestRegistryGraceZeroUsesDefault`），
> 保证这个坑**以后谁改坏都会立刻红**。

**故意不做的**：brief §6.3 已说明 —— 不设「`subtle.ConstantTimeCompare` 换成 `==`」（行为测不出来，假变异）、
不设「删掉 `Sweep` 里的 draining 跳过」（已被 T51.6 后半段覆盖，与 P51-M3 邻选）。

---

## 4 · 跑过的命令与真实输出摘要

```bash
# 4.1 构建
$ go build ./...
rc=0                                     # 无输出

# 4.2 静态检查
$ go vet ./...
rc=0                                     # 无告警

# 4.3 本卡测试（剥掉 OPENAI_*）
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./internal/control/... -count=1 -v
?   	gptrgtry/internal/control	[no test files]
--- PASS: TestRegistryRegister (0.00s)
--- PASS: TestRegistryRegisterUpsert (0.00s)
--- PASS: TestRegistryHeartbeat (0.00s)
--- PASS: TestRegistryStateMachine (0.00s)
--- PASS: TestRegistryHeartbeatSessionMismatch (0.00s)
--- PASS: TestRegistryDrainingIsTerminal (0.00s)
--- PASS: TestRegistryListSorted (0.00s)
--- PASS: TestNewRejectsTTLNotGreaterThanHeartbeat (0.00s)
    --- PASS: .../TTL_等于心跳间隔 (0.00s)
    --- PASS: .../TTL_小于心跳间隔 (0.00s)
--- PASS: TestNewRejectsTTLWithDefaults (0.00s)
--- PASS: TestOptionsDefaults (0.00s)
--- PASS: TestRegistryGraceZeroUsesDefault (0.00s)
--- PASS: TestRegistryInvalidNode (0.00s)
--- PASS: TestRegistryGetUnknownNode (0.00s)
--- PASS: TestRegistryHeartbeatUpdatesMetrics (0.00s)
--- PASS: TestServerAuth (0.01s)   [5 个子用例全 PASS]
--- PASS: TestServerHeartbeatSessionMismatchIs404 (0.00s)
--- PASS: TestServerEmptyRegistryHeartbeatIs404 (0.00s)
--- PASS: TestServerCredentialHygiene (0.00s)   [4 个子用例全 PASS]
--- PASS: TestServerHealth (0.00s)
--- PASS: TestServerListContainsNode (0.00s)
--- PASS: TestServerMethodNotAllowed (0.00s)
--- PASS: TestServerBadJSON (0.00s)
--- PASS: TestProtocolJSONContract (0.00s)   [7 个子用例全 PASS]
--- PASS: TestProtocolPaths (0.00s)
PASS
ok  	gptrgtry/internal/control/master	1.539s

# 4.4 全仓回归（剥掉 OPENAI_*）
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
ok  	gptrgtry/cmd/gateway	4.491s
ok  	gptrgtry/cmd/regtest	0.525s
ok  	gptrgtry/internal/auth	0.243s
ok  	gptrgtry/internal/browserfp	0.673s
ok  	gptrgtry/internal/cliconf	0.674s
?   	gptrgtry/internal/control	[no test files]
ok  	gptrgtry/internal/control/master	2.040s
ok  	gptrgtry/internal/fingerprint	0.706s
ok  	gptrgtry/internal/gateway	0.322s
ok  	gptrgtry/internal/httpclient	0.887s
ok  	gptrgtry/internal/imgapi	0.472s
ok  	gptrgtry/internal/mailbox	1.679s
ok  	gptrgtry/internal/pkce	0.656s
ok  	gptrgtry/internal/pool	4.912s
ok  	gptrgtry/internal/pool/authrefresh	0.276s
ok  	gptrgtry/internal/pool/errmap	0.688s
ok  	gptrgtry/internal/pool/imgquota	0.273s
ok  	gptrgtry/internal/pool/sqlite	3.004s
ok  	gptrgtry/internal/prooftoken	0.791s
ok  	gptrgtry/internal/proxy	0.251s
ok  	gptrgtry/internal/register	0.320s
ok  	gptrgtry/internal/sentinel	0.373s
ok  	gptrgtry/internal/so	0.529s
ok  	gptrgtry/internal/token	1.178s
ok  	gptrgtry/internal/totp	0.508s
ok  	gptrgtry/internal/turnstile	0.739s
ok  	gptrgtry/internal/usage	1.546s
ok  	gptrgtry/internal/util	0.630s
（29 行全 ok，无 FAIL）

# 4.5 格式（索引版）
$ gofmt -l internal/control/            # 工作区：空
$ for f in <5 个文件>; do git show :$f | gofmt -d; done   # 索引：5 个文件全空 = 干净

# 4.6 卫生检查
$ grep -rn 'time.Sleep' internal/control/
internal/control/master/registry.go:43:   // ⚠️ 测试用固定时钟,**不用 time.Sleep** —— sleep 是 flaky 的根源。
internal/control/master/registry_test.go:11:// testClock 是**可推进的固定时钟** —— 测试里靠它推进时间,不许 time.Sleep。
（只有注释提及，**无裸 time.Sleep**）

$ git status --short
 M docs/orchestration/logs/2026-12-03.md     ← 派发前就有的改动（轮次日志），**不是我的**，未提交
```

---

## 5 · 提交

| SHA | 内容 |
|---|---|
| **`61d9c07`** | `feat(control): 节点注册协议 + 主控侧节点目录与状态机` —— 5 files changed, 1306 insertions（恰好是允许新建的 5 个文件） |
| **`98eaafa`** | `test(control): 补协议 JSON 字段名与路径常量契约测试` —— 1 file changed, 95 insertions（补测，仍在允许的文件内） |

两个提交都用**显式 pathspec**（没用 `git add -A` / `git add .`），结尾都带
`Co-Authored-By: Claude Code <noreply@anthropic.com>`。

**边界核对**：
- ✅ 只新建了允许的 5 个文件（+ 1 个后续提交里对 `server_test.go` 的补充）。
- ✅ **没动** `internal/pool` / `internal/token` / `internal/usage` / `internal/gateway` / `cmd/gateway` / `cmd/control` / `config/**`（`git show --stat` 只有 `internal/control/**`）。
- ✅ 没动卡片 `docs/orchestration/tasks/P5-1.md`。
- ✅ 只用标准库，**零第三方依赖**（`go.mod` 未改）。
- ✅ 测试里只有占位密钥 `test-control-secret` / `wrong-secret`；错误文本里不回显凭据（已被 T51.12 断言）。
- ✅ 测试全离线（`httptest`），零真实域名访问。
- ✅ 临时目录 `D:/tmp/p51-task1-clean/`（干净副本）**用完已删**，未进仓库。

---

## 6 · 顾虑 / 我不确定的地方

1. **参考实现里 `registry.go` 的一处对齐空格与 `gofmt` 不符**（brief §3.2 的 `OK: true` 少一个空格）。
   我按约束「只有 `gofmt -d` 显示真实差异时才 `gofmt -w`」只对该文件跑了一次 `gofmt -w` —— **纯空白、零逻辑改动**，
   已用索引版 `gofmt -d` 复核干净。若协调方要求与 brief 逐字一致（含这处空白），请告知，我可以改回（代价是索引版 gofmt 不干净）。
2. **`List()` / `Get()` 是「先 `Sweep()` 再加锁读」**（参考实现原样，我没改）：`Sweep` 自己加锁，
   于是读路径实际是「扫一遍 → 释放锁 → 再加锁读」两步 ⇒ 并发下**理论上**存在一个极窄窗口，
   读到的状态可能比"当下"晚一点点（状态是单调的时间函数，最坏只差一次扫描间隔，运维无害）。
   若要严格原子，可把 `Sweep` 与读合并成一次加锁 —— 但那是**改参考实现**，本卡没动，请协调方拍板要不要改。
3. **`Registry` 没有后台扫描 goroutine**（参考实现明确如此）：状态只在 `List`/`Get` 被读时刷新。
   ⇒ **如果运维长时间不查列表，目录里的状态不会自己更新**；本卡没问题，但将来做「报表/告警」时需要一个后台扫描器（brief §3.2 注释里也是这么说的）。请 Task 3/后续卡注意。
4. **`Server` 的密钥表是「节点名→密钥」的静态 map**：`NewServer` 会**复制**一份（防外部改动），
   但**没有提供运行时增删密钥的接口** —— 轮换密钥要重建 `Server`。
   ⚠️ brief 把「分发与轮换流程」划给 **P5-4**，但**注入方式**（`-secrets-file` 凭据文件）本卡只做了一半：
   本卡只定义了 `NewServer(reg, secrets)` 这个**内存接口**，**没有**实现 `-secrets-file` 的读取与 `${NAME}` 展开
   （那是 `cmd/control` = Task 2 的活）。⇒ **Task 2 必须把文件格式（`节点名=密钥`）与本卡的 map 键对齐**，否则会漂。
5. **`internal/control` 根包没有测试文件**（`[no test files]`）—— 因为它只有类型与常量。
   我把「协议字段名契约测试」放在了 `internal/control/master/server_test.go`（跨包引用 `control`），
   没有在根包新建测试文件（那会超出「只许新建 5 个文件」的清单）。
6. **T51.10 / T51.14 未覆盖**（分别属 Task 3 / Task 2）—— 本卡没有假装覆盖它们，
   但已把 agent 依赖的主控侧语义钉死（404 = 请重新注册、注册响应带 `heartbeat_interval_seconds`、
   心跳接口的 `session_id` 校验、错误文本不含密钥）。**Task 2/3 的实现者请照着 `internal/control/protocol.go` 的
   JSON 字段名写**（已被 `TestProtocolJSONContract` 钉死）。
7. **`docs/orchestration/logs/2026-12-03.md` 在派发前就有未提交改动**（轮次开始日志）—— **不是我的改动，我没有提交它**，
   留给协调方处理。
