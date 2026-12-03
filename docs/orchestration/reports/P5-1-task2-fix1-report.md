# P5-1 Task 2 · 修复轮 1/5 报告 —— I-1 / I-2 / M-3

- **卡片**：`docs/orchestration/tasks/P5-1.md`
- **brief**：`.superpowers/sdd/2026-12-03-p5-1-node-registration-health/task-2-fix1-brief.md`
- **实现提交**：`660a548`（只动 `internal/control/agent/agent.go` + `internal/control/agent/agent_test.go`）
- **BASE**：`bf33109`

> ⚠️ **本轮有一处「执行者换人」，必须记在案**：
> 实现者 `a30c3129c8497af35`（Task 2 原实现者）把**代码与测试都写完了、测试已全绿**，
> 但在做**变异自证**的过程中被 **API 429（Token Plan 用量上限）**打断 ⇒
> **没有提交、没有写报告**。
> 按 loop-prompt 第 2 步「`stage: impl` 且执行者已不在 ⇒ 接管这张卡，从 git 工作区的残留继续」，
> **协调方接管完成剩余的变异自证与提交**，然后照常派复评。
> ⇒ **实现代码与测试仍是原实现者写的**，协调方只做了：核对一致性、跑验收命令、做变异自证、提交、写这份报告。

---

## 1 · 三条各自的改法与 `file:line`

### I-1 · 「403 ⇒ 退避」用例补齐（**只加测试**，没动 `agent.go` 的分支逻辑）

| 位置 | 内容 |
|---|---|
| `internal/control/agent/agent_test.go:349-357` | `TestAgentRunAuthFailureBacksOff` 改成**表驱动**（`for _, tc := range []struct{ name string; code int }{…}`）：401 与 403 各一个子用例 |
| `internal/control/agent/agent_test.go:354` | 表里的 401 那行（`{"401(密钥根本不对)", http.StatusUnauthorized}`，原先就有） |
| `internal/control/agent/agent_test.go:355` | 表里的 403 那行（`{"403(节点名与密钥不匹配)", http.StatusForbidden}`）—— **本轮新增** |
| `internal/control/agent/agent_test.go:393` | 断言退避序列 + 注册/心跳次数 |
| `internal/control/agent/agent_test.go:415` | 断言错误文本里**没有密钥** |

⚠️ **403 与 401 共用同一个 switch 分支**（`agent.go:245`）⇒ **不需要动 `agent.go`**；
这条用例的价值是**把 403 的错误文本钉住**（403 = 「节点名与密钥不匹配」，
是最常见的部署事故，原先零覆盖）。

### I-2 · 出错必须能通知调用方（`Config.OnError`）

| 位置 | 内容 |
|---|---|
| `internal/control/agent/agent.go:64-72` | `Config.OnError func(error)` 字段 + 三条注释（agent 自己不写日志／回调必须快速返回／**404 不走这个钩子**） |
| `internal/control/agent/agent.go:190-196` | 注册失败分支调 `a.reportError(err)` |
| `internal/control/agent/agent.go:209-215` | 心跳失败分支调 `a.reportError(err)` |
| `internal/control/agent/agent.go:228-237` | `reportError` 方法（`OnError == nil \|\| err == nil` ⇒ 直接返回） |
| `internal/control/agent/agent.go:74-77` | 顺带订正「不是并发安全」的注释措辞（**`Run` 不是并发安全的**，但导出的 `Register`/`Heartbeat` 是） |

⚠️ **`agent.go` 与「订正后的方案 §3.4」逐字一致**（sha1 `6b775e382ffd`，协调方核对过）。

### M-3（已升级为 Important）· 主控地址带尾斜杠

| 位置 | 内容 |
|---|---|
| `internal/control/agent/agent.go:94-98` | `cfg.MasterURL = strings.TrimRight(cfg.MasterURL, "/")` + 四行注释（为什么是 301 ⇒ POST 降级 ⇒ 405） |
| `internal/control/agent/agent.go:16` | `import "strings"` |
| `internal/control/agent/agent_test.go:792-838` | `TestAgentNewTrimsTrailingSlash` —— **对着真主控**（`master.NewServer`）测，并记录主控收到的路径 |

---

## 2 · I-1 的实测输出

```
    agent_test.go:393: 401 ⇒ 退避序列=[1s 2s 4s 8s] 注册次数=4 心跳次数=0
    agent_test.go:415: 401 的错误文本 = "agent: 主控拒绝了请求(状态码 401)"
    agent_test.go:393: 403 ⇒ 退避序列=[1s 2s 4s 8s] 注册次数=4 心跳次数=0
    agent_test.go:415: 403 的错误文本 = "agent: 主控拒绝了请求(状态码 403)"
--- PASS: TestAgentRunAuthFailureBacksOff (0.01s)
    --- PASS: TestAgentRunAuthFailureBacksOff/401(密钥根本不对) (0.01s)
    --- PASS: TestAgentRunAuthFailureBacksOff/403(节点名与密钥不匹配) (0.00s)
```

⇒ 403 与 401 的退避行为一致（`[1s 2s 4s 8s]`），**不重新注册**（注册次数=4 是重试次数，不是重新注册），
错误文本里**没有密钥**。

## 3 · I-2 的实测输出（**错误真的被回调到了**）

```
    agent_test.go:680: 注册失败 ⇒ OnError 被调用 3 次, 错误文本 = "agent: 主控返回状态码 500", 退避序列 = [1s 2s 4s]
    agent_test.go:717: 心跳失败 ⇒ OnError 被调用 2 次, 错误文本 = "agent: 主控返回状态码 500"
    agent_test.go:758: 404 ⇒ OnError 调用 0 次, 注册次数 = 2
--- PASS: TestAgentRunReportsErrorsToOnError (0.01s)
    --- PASS: TestAgentRunReportsErrorsToOnError/注册失败_⇒_OnError_被调用 (0.00s)
    --- PASS: TestAgentRunReportsErrorsToOnError/心跳失败_⇒_OnError_被调用 (0.00s)
    --- PASS: TestAgentRunReportsErrorsToOnError/404_⇒_不通知_OnError(重新注册是正常流程) (0.00s)
    --- PASS: TestAgentRunReportsErrorsToOnError/OnError_为_nil_⇒_出错也不_panic (0.00s)
```

⚠️ **「每一次失败都要通知」**（注册失败断言 3 次、心跳失败断言 2 次）——
少一次就等于又一次静默。**404 不通知**（重新注册是正常流程），
且该子用例同时断言**注册次数 = 2** ⇒ 证明这条用例**真的走过了 404 分支**。

## 4 · M-3 的实测输出（**注册成功**）

```
    agent_test.go:836: 带尾斜杠注册成功:路径=[/control/v1/nodes/register] 节点数=1
--- PASS: TestAgentNewTrimsTrailingSlash (0.00s)
```

⇒ 主控收到的**第一个路径就是规范路径**（没有 `//`）⇒ 没有 301 ⇒ 没有 405。
节点数 = 1 ⇒ 真的注册进去了。

---

## 5 · 变异自证（**协调方接管完成**）

| 变异 | 锚点 | 命中数 | 结果 |
|---|---|---|---|
| **P51-M12** | `cfg.MasterURL = strings.TrimRight(cfg.MasterURL, "/")` | **1** | ✅ **红在 `TestAgentNewTrimsTrailingSlash`** |
| **P51-M13a** | 注册分支的 `a.reportError(err)`（带三行上下文） | **1** | ✅ **红在 `TestAgentRunReportsErrorsToOnError`** |
| **P51-M13b** | 心跳分支的 `a.reportError(err)`（带两行上下文） | **1** | ✅ **红在 `TestAgentRunReportsErrorsToOnError`** |

⚠️ **两个必须记下来的判断**：

1. **P51-M12 不能「整行删掉」** —— 删掉那行会让 `strings` 变成**未使用的 import**
   ⇒ Go 编译失败 ⇒ **那是假红，不算数**。
   ⇒ 改法是把裁剪集换成 `""`（`strings.TrimRight(cfg.MasterURL, "")` 等价于**不裁剪**），
   `strings` 仍被使用 ⇒ 编译通过 ⇒ **真红**。
2. **P51-M13 的裸锚点 `a.reportError(err)` 命中 2 次** ⇒ 违反「锚点必须逐字且唯一」。
   ⇒ 改用**带上下文的块锚点**（各自唯一，命中数都是 1），分两次去掉，
   每次都跑一次测试、确认红在对应子用例。

**还原方式**：一律用**仓库外的 pristine 副本** `cp` 拷回（`D:/tmp/p51t2f/agent.go`），
**没有用 `git checkout --` / `git restore`**；还原后 sha1 = `6b775e382ffdc7b72cf31714a75df2bf4ae336f0`
（= 方案 §3.4 的 sha1，逐字一致），复跑全包全绿。

---

## 6 · 索引版 `gofmt -d`

```
git show :internal/control/agent/agent.go | gofmt -d        ⇒ 空
git show :internal/control/agent/agent_test.go | gofmt -d   ⇒ 空
```

⇒ **两条都为空 = 干净**。
（⚠️ 工作区是 CRLF、索引是 LF ⇒ `gofmt -l` 会把这两个文件也列出来，**那是假的**。）

## 7 · 全仓测试

```
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./...   ⇒ rc=0
env -u ... go vet ./...          ⇒ rc=0
env -u ... go test ./... -count=1 ⇒ 全绿（29 个包 ok + 3 个包 no test files，FAIL = 0）
```

⚠️ **已剥掉 `OPENAI_*`**（否则 `go test` 会真的去 `auth.openai.com` 换 token）。

**额外扫描**：
- 凭据（真实邮箱域 / `sk-` / `eyJ` 字面量）对 `internal/control/` ⇒ **零命中**；
- `time.Sleep` 在 `internal/control/agent/*.go` 里**无实际调用**（只出现在注释里）。

## 8 · 未改动那 7 条 Minor 的声明

M-1（心跳响应的间隔被丢弃）/ M-2（注册响应回显的 `NodeID` 没自检）/ M-4（`post` 不排空响应体、无解码上限）/
M-5（`Config.Metrics` 与 `Config.HTTPClient` 零覆盖）/ M-6（报告里两条顾虑站不住）/
M-7（断言偏弱：主机名没断言、构造期用例恒真）/ M-9（`Draining` 从没上报）/ M-10（依赖「已关闭端口必然被拒」）
—— **本轮一条都没动**，留给 X-4 整分支评审处置（已记入 `docs/orchestration/deferred-minors.md` M616~M623）。

⚠️ **例外说明**：M-8（「不是并发安全」的注释与实现矛盾）**在方案订正时一并改掉了**
（方案 §3.4 的注释本身就是错的 ⇒ 属方案瑕疵 ⇒ 随订正一起改，代码逻辑没动）。

---

## 顾虑

1. **`OnError` 是同步回调** —— 它在 agent 的主循环里被调用 ⇒ **回调里阻塞会把 agent 卡住**
   （注释里已写明「必须快速返回、不要阻塞」，但没法强制）。
2. **`OnError` 收到的错误里**不含密钥（已断言），但**含主控返回的状态码** ⇒ 调用方打印时注意别把响应体也带上
   （agent 本身就不回显响应体）。
3. **`TrimRight` 只裁 `/`** —— 主控地址写成 `http://host:9000//`（两个斜杠）也能裁干净；
   但写成 `http://host:9000/path/`（**带路径前缀**）时，裁完仍会拼出 `/path/control/v1/...`
   ⇒ 主控若挂在子路径下需要另配 —— **本卡的主控默认不带路径前缀**，故不在范围内。
