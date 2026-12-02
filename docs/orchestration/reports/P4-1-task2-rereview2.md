# P4-1 Task 2 定向复审（fix 轮 2）

- **复审对象**：fix 轮 2 的**那一小段**（BASE `df2cacc` → HEAD `5645efa`），**不重审整个 Task 2**。
- **复审包**：`.superpowers/sdd/2026-12-03-p4-1-gateway-images-generations/review-task2-fix2.diff`
  —— 复审**独立核对**过：它与 `git diff df2cacc 5645efa -- internal/gateway/` **逐字节相同**（归一化行尾后 `diff` 无输出）
  ⇒ **复审包没有漏、也没有多**。
  `git show --stat 5645efa` 显示该提交只动了 **`internal/gateway/server_test.go`**（197 行）
  与 `docs/orchestration/reports/P4-1-task2-report.md`（追加 271 行）
  ⇒ **`internal/gateway/server.go` 一个字未改**（声称属实；复审另核 `git diff 5645efa HEAD -- internal/gateway/` **零输出**）。
  （`df2cacc` 与 `5645efa` 之间夹着 `ab1725f`，那是协调方的**纯文档**提交 ⇒ 代码侧的 delta 就是 fix 轮 2。）
- **工作目录**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **复审方式**：**读真实代码 + 自己动手重跑**（不信报告，信命令）。
  把 `git archive 5645efa` 抽到**仓库外**的 `D:/tmp/p41-rr2/base`，
  在副本上施加变异、**锚点先打印命中次数（≠1 立即中止）**、还原用 **pristine 副本 `cp` 回去 + md5 校验**、
  **全程没用 `git checkout --`**；**没有改动工作区里的 `internal/gateway/`**；临时副本与探针脚本**已删除、不提交**。
  另做了：索引版 `gofmt -d`、全仓 `build/vet/test`、新增行的**凭据扫描**与**标点口径扫描**。

> ⚠️ **本报告里的凭据占位值**：实施者的测试里用的是 `sup3rs3cret-acquire-pw` / `sup3rs3cret-release-pw` /
> `sup3rs3cret-factory-pw` / `placeholder-pw` / `sk-test-token-abcdef123456` / `ops@example.invalid`。
> 本报告引用红因输出时**统一抹成** `<placeholder-...>`；全文**没有任何真实邮箱、密码、token、TOTP 密钥或代理口令**。

---

## §0 结论

| 项 | 结论 |
|---|---|
| **总裁决** | ✅ **通过** —— 本轮声称关掉的 **1 条 Important + R-1~R-4 全部关闭**，无 Critical / 无 Important。 |
| **上一轮那条 Important**（`res == nil` 守卫零测试保护） | ✅ **关闭** —— 去掉守卫 ⇒ **只有 T2.18 红**、红因就是「handler panic」、**测试二进制没崩**（§2·1）。 |
| **R-1**（`failureSummary` 无断言） | ✅ **关闭** —— 直接调 `failureSummary`，8 种输入；去掉状态码 ⇒ 真红（§2·2）。 |
| **R-2 + M433**（三条日志的存在性与内容安全无保护） | ✅ **关闭** —— 四条变异（`%v` / 删三条）**全部真红**（§2·4~§2·7）。 |
| **R-3**（T2.14 判据依赖 imgapi 的 `Error()` 拼装形状） | ✅ **关闭** —— 换成逐字相等后 **P41-M13 仍然真红**，且**只改 imgapi 的拼装形状不再误报**（§2·3 / §2·8）。 |
| **R-4 + M434**（T2.17 抓不住「代理被篡改/裁剪」） | ✅ **关闭** —— 把代理里的 `user:password` 剥掉 ⇒ **红**，红因正是那条**新的直读断言**（§2·9）。 |
| **发现计数** | **0 Critical / 0 Important / 1 Minor**（§3）。 |

**定级尺子**（沿用上一轮，写在前面以便复核）：

> **覆盖缺口的定级按「缺口一旦被利用会造成什么」分档** ——
> - 会造成**错误行为**（panic / 状态错乱 / 客户端拿到错误结果）或**漏凭据** ⇒ **Important**；
> - 只造成**可观测性退化**（日志少几个字段 / 少一行日志）⇒ **Minor**。

---

## §1 逐条核对表

| 编号 | 声称 | 我的验证方法 | 实际结果 | 裁决 |
|---|---|---|---|---|
| **Important** | 新增 **T2.18** `TestServerHandlesNilResultWithoutPanic`：假客户端返回 `(nil, nil)` ⇒ 断言 **502** + 正文逐字等于「上游没有返回图片」+ `Release` 被调 **1** 次；用例里用 `defer`/`recover()` 把 panic 变成一条干净的断言失败 | 副本里把 `if res == nil \|\| len(res.Images) == 0 {` 改成 `if len(res.Images) == 0 {` ⇒ 看是否**只红这一条**、红因是否是「handler panic」、**二进制有没有崩** | **红**（`exit=1 FAIL=1 PASS=31`），红因 `server_test.go:837: handler panic: runtime error: invalid memory address or nil pointer dereference`；**二进制没崩** —— 原始输出里**没有**顶层 `panic:` 行、**没有** `exit status 2`、**没有** SIGSEGV，另外 **31 条用例照常出 PASS**，末尾是正常的 `FAIL gptrgtry/internal/gateway`。守卫在位时基线 **32 条全绿** ⇒ 这条用例**真的咬住了**那道守卫 | ✅ **关闭** |
| **R-1** | 新增 **T2.19** `TestFailureSummaryCarriesCategoryAndStatus`：直接调 `failureSummary`，8 种输入 | 副本里把 `fmt.Sprintf("%s/%d", category, e.Status)` 改成 `fmt.Sprintf("%s", category)`（**保活 `fmt` 导入** ⇒ 不会是编译失败）⇒ 必须是**断言失败** | **红**（`exit=1 FAIL=1 PASS=31`），红因 `server_test.go:886: failureSummary = "unauthorized",想要 "unauthorized/401"`（共 **6 个子用例**红：`unauthorized` / `rate_limited` / `forbidden` / `quota_exhausted` / `content_policy` / `unknown`）。**不是编译失败**（`go vet` 通过、其余 31 条 PASS）⇒ 实施者 §G7·1 自陈的「第一版假红」已修好 | ✅ **关闭** |
| **R-2 + M433** | 新增 **T2.20** `TestServerLogsEveryFailurePathWithoutSecrets`：三条日志**都存在**且**都不回显**占位秘密 | 四条独立变异（见 §2·4~§2·7）：①「取号失败」改回 `%v`；②「取号失败」整条删掉；③「生图客户端构造失败」整条删掉；④「归还账号失败」整条删掉 | **四条全部红**，且**红因各不相同且正确**：①红因 = 「日志里不该有池的原始错误文本」（日志里确实出现了 `<placeholder-acquire-pw>`）；②③④红因 = 「日志里应有「取号失败」/「生图客户端构造失败」/「归还账号失败」」（日志缓冲**为空**）。每次都**只有这一条**用例红（`FAIL=1 PASS=31`），**不是编译失败** | ✅ **关闭** |
| **R-3** | T2.14 第三个子用例的两条否定断言换成**逐字相等**（解 JSON 出 `ErrorResponse` ⇒ `resp.Error.Message == safeMessage`）；换判据后 **P41-M13 必须仍然红** | ① 副本里 `return e.Message` ⇒ `return err.Error()`（P41-M13）⇒ 必须仍然红；② 另做**形状对照**：把 `internal/imgapi` 的 `Error()` 拼装形状改了（去 `imgapi: ` 前缀 + `(HTTP nnn)` ⇒ `(nnn)`）**但不叠加 P41-M13** ⇒ 应当**不红**（否则新判据误报）；③ 形状改了 **且**叠加 P41-M13 ⇒ 应当**红** | ① **红**（`FAIL=1 PASS=31`），红因 `server_test.go:521: error.message = "imgapi: token 无效 (HTTP 401): 上游说 token=*** 无效",想要逐字等于 "上游说 token=*** 无效"` ⇒ **P41-M13 的效力没丢**。② **绿**（`exit=0 FAIL=0 PASS=32`）⇒ 新判据**不依赖** imgapi 的文案形状（旧的否定断言在这里会误报）。③ **红**，红因 `error.message = "token 无效 (401): 上游说 token=*** 无效",想要逐字等于 "上游说 token=*** 无效"` ⇒ **旧判据在这里是假绿，新判据抓得住**（与上一轮 §2.16 的结论对上了） | ✅ **关闭** |
| **R-4 + M434** | T2.17 加**直读**断言：用**有效**代理建客户端 ⇒ 断言成 `*imgapi.Client` ⇒ 再断言成 `*bogdanfinn.TlsClient` ⇒ `GetProxy()` **逐字等于**账号的 `ProxyURL` | 两种「代理被篡改/裁剪」的写法：① 改 `internal/pool/imgquota/imgquota.go` 的 `NewClient`（`Proxy: stripUserInfo(acc.ProxyURL)`，**`imgquota` 导入仍被使用** ⇒ 不会编译失败）；② 改 `internal/gateway/server.go` 的 `NewImgapiClient`（同样剥掉 `user:password`） | **两种写法都红**（`FAIL=1 PASS=31`），红因**正是那条新的直读断言**：`server_test.go:821: 生效的代理 = "http://127.0.0.1:18080",想要逐字等于 "http://user:<placeholder-proxy-pw>@127.0.0.1:18080"` ⇒ **不是**旧的「非法代理应该让建客户端失败」那条 ⇒ **新断言确实抓得住「代理被篡改/裁剪」**。⚠️ 断言失败信息里**确实回显了代理口令**（今天是**占位值**，见 §3·M-1） | ✅ **关闭**（残留代价见 §3·M-1） |

**「本轮修复有没有顺手弄坏别的东西」—— 没有**：

| 检查项 | 方法 | 结果 |
|---|---|---|
| `internal/gateway/server.go` 未被改 | `git diff df2cacc 5645efa -- internal/gateway/` + `git show --stat 5645efa` | ✅ 只有 `server_test.go`（+ 报告文件）；`server.go` / `scheduler.go` / `openai.go` / `openai_test.go` 一个字未动 |
| T2.14 换判据**有没有削弱**旧断言 | 逐条比对：新判据 = 「正文含 safeMessage」+「`error.message` **逐字等于** safeMessage」+「`assertNoSecrets`」；旧判据 = 「正文含 safeMessage」+「不含 `imgapi: `」+「不含 `HTTP 401`」+「`assertNoSecrets`」 | ✅ **新判据严格更强**（前两条否定断言都被「逐字相等」蕴含）⇒ **没有覆盖损失** |
| 索引版 `gofmt -d`（`core.autocrlf=true`） | `git show :<file> \| gofmt -d`（`server.go` / `server_test.go` / `openai.go` / `scheduler.go`） | ✅ **四处零输出**（**没有**对全仓库跑 `gofmt -w`） |
| 凭据 / 真实域名 | 对 fix 轮 2 的 **191 行新增行**做形状扫描 | ✅ 只有占位值（`<placeholder-...>`）；`chatgpt.com` / `auth.openai.com` / `openai.com` **零命中** |
| 标点口径 | 同上 191 行 | ✅ 全角 `，：；（）、！？` **零命中**（唯一出现的 `、` 是**顿号**，全仓 **68 个文件**都在用，属既有风格）；中文后跟半角 `.`/`!`/`?` **零命中** |
| 全仓 `build` / `vet` / `test` | 在**仓库外副本**里跑（剥掉全部 `OPENAI_*`） | ✅ `go build ./...` + `go vet ./...` 通过；`go test ./... -count=1` **22 个包 ok + 2 个 [no test files]**，全绿 |
| 状态码口径（L12） | 读 `server.go` + 跑 T2.13 / T2.18 / T2.20 | ✅ 客户端构造失败 **500**、上游失败 **502**、池里没号 **503**、`(nil,nil)` **502** —— 与 L12 一致 |
| 账号无论成败都归还、只归还一次 | 读 `defer` + `context.WithoutCancel`；T2.18 断言 `Release` 被调 **1** 次 | ✅ 未动 |
| 测试离线 | 所有 `go test` 都在仓库外副本里跑，剥掉 `OPENAI_*`；新增代码零网络访问 | ✅ |

---

## §2 变异自证的复跑证据（**复审自己跑出来的**）

> ⚠️ 全部在**仓库外**的 `D:/tmp/p41-rr2/` 里做：`base` = `git archive 5645efa` 的 pristine 副本，
> `work` = 每条变异重置一遍的工作副本。
> ⚠️ 每条变异**先打印锚点命中次数**（≠1 立即 `ABORT`）⇒ 本轮**有两条真的被中止过**（见 §2·7、§2·9 的说明）。
> ⚠️ 所有 `go test` 都**剥掉了全部 16 个 `OPENAI_*` 环境变量** ⇒ 测试不会去 `auth.openai.com` 换 token。
> ⚠️ **全部离线**（`net/http/httptest`），未访问任何真实域名。

### 2.0 前置：pristine 基线（**未变异**必须绿，否则结论无意义）

```
=== BASELINE (pristine copy, no mutation) ===
vet rc = 0
exit=0  FAIL=0  PASS=32
baseline exit = 0
md5 server.go   = b1e0631a69e5b201ec1b20862fb97e8e
md5 server_test = 289c7846009296d97606a6c1364b96d0
```

> ⚠️ md5 与实施者报告 §G4 的那组**不同** —— 因为 `git archive` 在这台机器上导出的是 **CRLF**，
> 而实施者报的是 **LF** 的 md5。**内容相同、行尾不同** ⇒ 复审的 md5 只用于**自己的还原校验**，不与实施者的横向比较。
> ⚠️ 因此**副本里不能用 `gofmt -l` 判格式**（会全仓库误报）⇒ 格式一律回仓库看**索引**（§1 的 gofmt 行）。

### 2.1 【Important】P41-M15 —— 去掉 `res == nil` 守卫

```
anchor hits = 1  (internal/gateway/server.go :: 'if res == nil || len(res.Images) == 0 {')
exit=1  FAIL=1  PASS=31
   --- FAIL: TestServerHandlesNilResultWithoutPanic (0.00s)
   > server_test.go:837: handler panic: runtime error: invalid memory address or nil pointer dereference
```

**原始输出尾部**（证明二进制没崩、其余用例照常出结果）：

```
=== RUN   TestServerHandlesNilResultWithoutPanic
    server_test.go:837: handler panic: runtime error: invalid memory address or nil pointer dereference
--- FAIL: TestServerHandlesNilResultWithoutPanic (0.00s)
=== RUN   TestFailureSummaryCarriesCategoryAndStatus
--- PASS: TestFailureSummaryCarriesCategoryAndStatus (0.00s)
    --- PASS: TestFailureSummaryCarriesCategoryAndStatus/401 (0.00s)
    ... (8 个子用例全 PASS)
=== RUN   TestServerLogsEveryFailurePathWithoutSecrets
--- PASS: TestServerLogsEveryFailurePathWithoutSecrets (0.00s)
    --- PASS: TestServerLogsEveryFailurePathWithoutSecrets/取号失败 (0.00s)
    --- PASS: TestServerLogsEveryFailurePathWithoutSecrets/归还账号失败 (0.00s)
    --- PASS: TestServerLogsEveryFailurePathWithoutSecrets/客户端构造失败 (0.00s)
FAIL
FAIL	gptrgtry/internal/gateway	0.291s
FAIL

---- grep counts ----
PASS lines: 31
FAIL lines: 1
binary-crash markers: []      ← 没有顶层 panic: / exit status 2 / SIGSEGV
```

⇒ **红的只有 T2.18 这一条**，红因**就是**「handler panic」，**整个测试二进制没有崩**
⇒ 实施者 §G3.1「31 条 PASS + 1 条 FAIL」的说法**属实**。

### 2.2 【R-1】P41-M16 —— `failureSummary` 去掉状态码（保活 `fmt` 导入）

```
anchor hits = 1  (internal/gateway/server.go :: 'return fmt.Sprintf("%s/%d", category, e.Status)')
exit=1  FAIL=1  PASS=31
   --- FAIL: TestFailureSummaryCarriesCategoryAndStatus (0.00s)
   > server_test.go:886: failureSummary = "unauthorized",想要 "unauthorized/401"
   > server_test.go:886: failureSummary = "rate_limited",想要 "rate_limited/429"
   > server_test.go:886: failureSummary = "forbidden",想要 "forbidden/403"
   > server_test.go:886: failureSummary = "quota_exhausted",想要 "quota_exhausted/429"
   > server_test.go:886: failureSummary = "content_policy",想要 "content_policy/400"
   > server_test.go:886: failureSummary = "unknown",想要 "unknown/500"
```

⇒ **红因是断言失败**（不是编译失败）⇒ **实施者 §G7·1 的「第一版假红」已修正**。

### 2.3 【R-3】P41-M13 复跑 —— `upstreamMessage` 回退成 `err.Error()`

```
anchor hits = 1  (internal/gateway/server.go :: 'return e.Message')
exit=1  FAIL=1  PASS=31
   --- FAIL: TestServerNeverEchoesCredentials (0.00s)
   > server_test.go:521: error.message = "imgapi: token 无效 (HTTP 401): 上游说 token=*** 无效",想要逐字等于 "上游说 token=*** 无效"(不能是上游原文)
```

⇒ **换判据之后 P41-M13 仍然真红**，红因与实施者报告 §G4 写的**逐字一致**。

### 2.4 【R-2①】「取号失败」日志改回 `%v`（秘密进日志）

```
anchor hits = 1
exit=1  FAIL=1  PASS=31
   --- FAIL: TestServerLogsEveryFailurePathWithoutSecrets (0.00s)
   > server_test.go:926: 日志里不该有池的原始错误文本;实际: 取号失败: 池的原始错误 token=<placeholder-acquire-pw>
```

⇒ **内容安全**这条**有保护**了（上一轮 R-2 里它**没有**保护）。

### 2.5 【R-2②】把「取号失败」那条日志**整条删掉**

```
anchor hits = 1
exit=1  FAIL=1  PASS=31
   --- FAIL: TestServerLogsEveryFailurePathWithoutSecrets (0.00s)
   > server_test.go:923: 日志里应有「取号失败」;实际:
```

⇒ **存在性**这条**有保护**了（上一轮它是「无保护」）。

### 2.6 【R-2③】把「生图客户端构造失败」那条日志**整条删掉**

```
anchor hits = 1
exit=1  FAIL=1  PASS=31
   --- FAIL: TestServerLogsEveryFailurePathWithoutSecrets (0.00s)
   > server_test.go:972: 日志里应有「生图客户端构造失败」;实际:
```

### 2.7 【R-2④】把「归还账号失败」那条日志**整条删掉**

> ⚠️ 这一条**第一次跑被中止了**：复审的锚点写成 **4 个制表符**缩进，实际是 **3 个** ⇒ 命中 0 ≠ 1 ⇒
> 脚本按规矩 `ABORT`（**没有**带着错误的锚点继续跑）⇒ 改成 3 个制表符后重跑：

```
anchor hits = 1
exit=1  FAIL=1  PASS=31
   --- FAIL: TestServerLogsEveryFailurePathWithoutSecrets (0.00s)
   > server_test.go:949: 日志里应有「归还账号失败」;实际:
```

⇒ **R-2 的四条全部关闭**。

### 2.8 【R-3 的形状独立性】只改 `internal/imgapi` 的 `Error()` 拼装形状（**不叠加** P41-M13）

```
=== R-3 shape A: ONLY imgapi.Error.Error() shape changed (no P41-M13) ===
anchor hits = 1  (internal/imgapi/errors.go :: 'b.WriteString(e.Kind.Error())')
anchor hits = 1  (internal/imgapi/errors.go :: 'fmt.Fprintf(&b, " (HTTP %d)", e.Status)')
exit=0  FAIL=0  PASS=32
```

⇒ 形状改了（去 `imgapi: ` 前缀 + `(HTTP nnn)` ⇒ `(nnn)`）而网关仍下发 `e.Message` ⇒ **全绿**
⇒ **新判据不依赖 imgapi 的文案形状**（旧的否定断言在这里**会误报**）。

### 2.9 【R-3 的形状独立性】形状改了 **且**叠加 P41-M13

```
=== R-3 shape B: imgapi.Error.Error() shape changed AND P41-M13 applied ===
exit=1  FAIL=1  PASS=31
   --- FAIL: TestServerNeverEchoesCredentials (0.00s)
   > server_test.go:521: error.message = "token 无效 (401): 上游说 token=*** 无效",想要逐字等于 "上游说 token=*** 无效"(不能是上游原文)
```

⇒ **旧判据在这里是假绿、新判据抓得住** ⇒ R-3 **真的关闭**（这一条正是上一轮 §2.16 那个「假绿场景」）。

### 2.10 【R-4】代理被**篡改/裁剪**（剥掉 `user:password`）

> ⚠️ 复审跑的是**两种**写法（实施者报告里没有这一条）：
> ① 改 `internal/pool/imgquota/imgquota.go` 的 `NewClient`（**任务指定的写法**；
>    `imgquota` 导入仍被 `gateway.NewImgapiClient` 使用 ⇒ **不会**红成编译失败）；
> ② 改 `internal/gateway/server.go` 的 `NewImgapiClient`（更贴近「网关这边被人改坏」的真实退化）。

```
=== R-4a: imgquota.NewClient strips user:password from the proxy ===
anchor hits = 1  (internal/pool/imgquota/imgquota.go :: 'Proxy:       acc.ProxyURL,')
exit=1  FAIL=1  PASS=31
   --- FAIL: TestNewImgapiClientCarriesAccountProxy (0.00s)
   > server_test.go:821: 生效的代理 = "http://127.0.0.1:18080",想要逐字等于 "http://user:<placeholder-proxy-pw>@127.0.0.1:18080"

=== R-4b: gateway.NewImgapiClient strips user:password from the proxy ===
anchor hits = 1  (internal/gateway/server.go :: 'c, err := imgquota.NewClient(acc)')
exit=1  FAIL=1  PASS=31
   --- FAIL: TestNewImgapiClientCarriesAccountProxy (0.00s)
   > server_test.go:821: 生效的代理 = "http://127.0.0.1:18080",想要逐字等于 "http://user:<placeholder-proxy-pw>@127.0.0.1:18080"
```

⇒ **红因正是那条新的直读断言**（不是旧的「非法代理应该让建客户端失败」）
⇒ **T2.17 现在真的抓得住「代理被篡改/裁剪」** ⇒ **R-4 / M434 关闭**。

---

## §3 发现

> **0 Critical / 0 Important / 1 Minor。**

### Critical

**无。**

### Important

**无。** —— 上一轮唯一的那条（`res == nil` 守卫零测试保护）已由 T2.18 关闭（§2·1，红因逐字对得上、二进制没崩）。

### Minor

| 编号 | 位置 | 为什么是问题 | 具体失败场景 | 建议改法 |
|---|---|---|---|---|
| **M-1** | `internal/gateway/server_test.go:821`（T2.17 新增的直读断言）<br>关联：`server_test.go:926` / `:951` / `:974`（T2.20 的三条「不该有秘密」断言） | 复审的任务书点名要核「**它没有把「代理口令」写进任何断言失败信息里**」—— **实测结论是：写了**。T2.17 的失败信息 `t.Fatalf("生效的代理 = %q,想要逐字等于 %q", got, goodProxy)` 会把**带 `user:password` 的完整代理地址**打进 CI 日志；T2.20 的三条「日志里不该有秘密」断言也会把**整条日志**（含被断言的秘密）打进失败信息。<br>⚠️ **今天全是占位值**（`<placeholder-proxy-pw>` / `<placeholder-acquire-pw>` …）⇒ **没有真凭据入库、没有真凭据外泄** ⇒ 按尺子（不会造成错误行为、今天也不漏凭据）只够 **Minor**。 | 将来有人把这条测试改成指向**真代理**（本项目的硬约束恰恰允许「真实凭据只走环境变量 / 命令行参数」⇒ 这条路迟早有人走）⇒ 那时只要断言失败，**代理口令就会被原样写进 CI 日志**（而 CI 日志的读者面通常比日志文件大得多）⇒ 与 L21「错误信息里不回显凭据」的**精神**相悖。 | 断言失败信息里**不要**打印带 userinfo 的代理：<br>① T2.17 改成只打印**比对结果**而不打印 `goodProxy` 本身（例如 `t.Fatalf("生效的代理与账号的 ProxyURL 不一致(长度 %d vs %d,userinfo 是否相同 %v)", len(got), len(acc.ProxyURL), strings.Contains(got, "placeholder-pw"))`）；<br>② 或者断言前先把 `goodProxy` 的 userinfo 抹掉再比较（比较**抹掉之后**的串），需要看原文时用 `redactProxy` 之类的既有脱敏函数（`internal/imgapi` 里已有一个，**不要复制第二份**）。<br>⇒ 与 T2.14「`assertNoSecrets` 失败时会把 secret 原文打出来」是**同一类**问题，建议一起处理。 |

> **不重复计数的项**（实施者 §G8 顾虑 1~5、协调方已裁、本轮未改动）：
> T2.18 的 `recover()` + `t.Fatalf`（panic 后不再执行后续断言）、
> T2.20 用 `strings.Contains` 断言日志措辞（措辞改了会误报）、
> T2.17 多绑一层 `internal/httpclient/bogdanfinn`、
> T2.20 的「归还账号失败」子用例断言响应是 200。
> ⇒ 这些是**已裁的取舍**，不是新发现；其中「多绑一层 bogdanfinn」的残留代价记在 §4·2。

---

## §4 「⚠️ 无法从 diff 判定」的项

1. **`internal/httpclient/bogdanfinn` 换实现 / `imgapi.Client.HTTP` 换具体类型时会怎样** ——
   T2.17 的直读断言把网关的测试**绑到了** `*imgapi.Client` 与 `*bogdanfinn.TlsClient` 这两个具体类型上
   （`imgapi.Client.HTTP` 的静态类型是接口 `httpclient.AuroraHttpClient`，**接口里没有** `GetProxy()` ⇒ 必须先断言成具体类型）。
   ⇒ 换实现时这条用例会**响亮地失败**（不是静默假绿），但「什么时候换、换成什么」**无法从 diff 判定**。
   ⇒ 这是上一轮 R-4 建议里**明说接受**的代价，实施者 §G8·4 也自陈了。**复审的判断：可接受**，不升级。
2. **`internal/imgapi` 将来若把 `Error()` 改成**别的形态（不只是前缀/状态码修饰）** ——
   §2·8/§2·9 只证了「去前缀 + 改状态码修饰」这一类改动**不会**让新判据误报、也**抓得住** P41-M13。
   ⇒ 若 imgapi 将来连 `Message` 都不再单独下发（例如把 `Message` 塞进 `Kind` 的文本里），**这条用例会红**——
   那是「上游行为变了」，需要有人来看一眼，**不是网关的 bug**。**具体会怎样无法从 diff 判定。**
3. **「账号 → 客户端」的映射将来会不会被复制到别处** ——
   T2.17 的直读断言只覆盖 `gateway.NewImgapiClient` → `imgquota.NewClient` **这一条路径**。
   ⇒ 若将来有人在别处**再抄一份**映射并把代理改掉，这条用例**不会**红。
   L18（唯一映射）目前靠**代码纪律 + T2.17 的存在性**保障，**没有**「全仓只有一处」的机械断言
   （`TestNewImgapiClientReusesPoolMapping` 只保证**这一处**用的是 `imgquota.NewClient`）。
   ⇒ **是否会出现第二份映射，无法从 diff 判定** ⇒ 留给最终评审。
4. **上一轮 §4 的两条遗留项** ——
   ① 「取号失败」这条日志的无覆盖：**本轮 T2.20 已关闭**（§2·4~§2·7）⇒ 不再是遗留项；
   ② `NewImgapiClient` 这个导出符号：协调方**已**把它补进卡片 §八 的 Produces 清单并写明「不许删」
   ⇒ 上一轮 §4·2 **已闭环**，本轮**不再报**。
5. **其余已知项**（不在本轮修复范围，复审只确认它们**一字未动**）：
   `T2.16` 用真 sqlite（已知取舍）/ `P41-M6`/`M7` 的「保持变量与导入仍被使用」的等价写法 /
   `errmap.Map` 的 `else` 分支不可达（`server.go:168-173` 本轮未动）/ `imgapi.Error.Message` 被当作已脱敏直接下发（L21 明确允许）。

---

## §5 我改过什么（副本里的变异清单 + 还原证明）

### 5.1 复审的**所有**改动都在**仓库外**的副本里

| 副本 | 施加的变异 | 锚点命中 | 结果 |
|---|---|---|---|
| `base` | **无**（pristine 基线） | — | 全绿（`FAIL=0 PASS=32`） |
| `m01` | **P41-M15**：去掉 `res == nil` 守卫 | 1 | **红**（T2.18，红因 = handler panic，**二进制没崩**） |
| `m01` | **P41-M16**：`failureSummary` 去掉状态码（保活 `fmt`） | 1 | **红**（T2.19，6 个子用例） |
| `m01` | **P41-M13**：`return e.Message` ⇒ `return err.Error()` | 1 | **红**（T2.14 第三子用例） |
| `m02` | **R-2①**：「取号失败」日志 `%T` ⇒ `%v` | 1 | **红**（日志里出现原始错误文本） |
| `m02` | **R-2②**：删掉「取号失败」日志 | 1 | **红**（日志里应有「取号失败」） |
| `m02` | **R-2③**：删掉「生图客户端构造失败」日志 | 1 | **红**（日志里应有「生图客户端构造失败」） |
| `m02` | **R-2④**：删掉「归还账号失败」日志（**第一次锚点缩进写错 → 命中 0 → ABORT**，改正后重跑） | 1 | **红**（日志里应有「归还账号失败」） |
| `m03` | **R-3 形状对照 A**：只改 `imgapi.Error.Error()` 的拼装形状 | 1+1 | **绿**（`PASS=32`）⇒ 新判据不依赖形状 |
| `m03` | **R-3 形状对照 B**：形状改动 **+** P41-M13 | 1+1+1 | **红**（新的逐字相等断言） |
| `m03` | **R-4①**：`imgquota.NewClient` 剥掉代理的 `user:password` | 1 | **红**（新的直读断言） |
| `m03` | **R-4②**：`gateway.NewImgapiClient` 剥掉代理的 `user:password` | 1 | **红**（新的直读断言） |

脚本：`D:/tmp/p41-rr2/harness.py` + `m00`~`m05`（**已删除**）。

### 5.2 还原证明

- **副本的最终状态（每条变异还原后逐文件比对 pristine）**：

```
OK  internal/gateway/server.go          b1e0631a69e5b201ec1b20862fb97e8e
OK  internal/gateway/server_test.go      289c7846009296d97606a6c1364b96d0
OK  internal/pool/imgquota/imgquota.go  9056a679a62cfa184b4799341468e27b
OK  internal/imgapi/errors.go            013e40c8d2a304f5fbe3b948fb5ce0ad
```

  ⇒ 四个被碰过的文件**全部与 pristine 逐字节相同**。
- **仓库外副本**：`D:/tmp/p41-rr2/`（`base` + `work` + 脚本）—— **已 `rm -rf` 删除**。
- **工作区**：`git status --short` **干净**（无任何已修改/未跟踪文件）；
  `internal/gateway/` 的**索引内容**自 `5645efa` 起**一字未动**（`git diff 5645efa HEAD -- internal/gateway/` **零输出**）。
- **没有提交任何东西**：本复审**一个 commit 都没做**；`git log --oneline -1` 仍是协调方自己的提交。
- **没有碰卡片状态字段**：`docs/orchestration/tasks/P4-1.md` 的 `status` / `stage` / `agent` / `updated` **未被我修改**
  （复审只**读**了该文件）。
- **全程没用 `git checkout --`**：所有还原都是「从 pristine 副本 `cp` 回去 + md5 校验」。

---

## §6 给协调方的处置建议

1. **fix 轮 2 可以收** —— 上一轮那条 Important 与 R-1~R-4 **全部关闭**，复审亲跑 **10 条变异**
   （含**两条实施者/协调方都没跑过的**：R-4 的**两种**代理篡改写法、R-3 的**形状对照 A/B**），
   红因逐字对得上，**没有一条是假红**（每次都核过「不是编译失败」「不是二进制崩」）。
2. **§3·M-1 建议记进 `docs/orchestration/deferred-minors.md`**（断言失败信息里回显代理口令 / 秘密）。
   它今天**不漏凭据**（全是占位值）⇒ **不必进修复循环**；
   但若将来这条测试改指向真代理，**先把它处理掉**。
3. **§4·3 值得最终评审再看一眼**：「账号 → 客户端」的映射只有一份（L18）目前**没有**「全仓唯一」的机械断言 ——
   将来若有人复制第二份，T2.17 不会红。
