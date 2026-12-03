# P4-7 · Task 2 报告 —— 生图链路接线 + 对外响应 + 既有断言同步

- **卡片**：`docs/orchestration/tasks/P4-7.md`（执行细则 = 完整技术方案）
- **brief**：`.superpowers/sdd/2026-12-03-p4-7-error-codes/task-2-brief.md`
- **分支**：`worktree-feature+p2-imgapi-fingerprint-templates`
- **代码提交**：`e5f1be598b88d6225014fb2c4da2d38d3adf0705`
  （`feat(gateway): 生图链路接上对外错误码表(策略拒绝 400/额度耗尽 429)`，**只含下面那五个文件**）
- **状态**：**DONE_WITH_CONCERNS**（实现与验收全绿；顾虑见第五节，全部是「要不要现在处理」的判断题，不是阻塞项）

---

## 一、交付物（五个文件，全部 Modify）

| 文件 | 改后行数 | +/− | 改了什么 |
|---|---|---|---|
| `internal/gateway/images.go` | 253 | +57 / −20 | §三·3.2 的**七处**：import（删 `net/http`、加 `time`）、`gatewayError` 加 `code` + `retryAfter` 两个字段、池里没号⇒503、取号失败⇒500、建客户端失败⇒500（文案覆盖）、上游失败⇒查表、上游没给图⇒502、重试兜底⇒500 |
| `internal/gateway/server.go` | 297 | +14 / −2 | §三·3.3 的**两处 + 一个 import**：import 加 `strconv`；`handleImages` 的失败分支改成「先设 `Retry-After`（写头之前）⇒ `writeOutward` 写表里的 status/type/code ⇒ 记用量」 |
| `internal/gateway/images_test.go` | 669 | +46 / −2 | T47.24（改既有 `TestServerDoesNotRetryContentPolicyRejection`：502→400 + type/code/文案断言）、**T47.25 新增**（额度耗尽换号重试）、T47.26（`TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry`：**断言本来就对，一个字未动**） |
| `internal/gateway/server_test.go` | 1122 | +89 / −6 | T47.19（额度耗尽 502→429 + type/code/文案）、T47.20（策略拒绝 502→400 + type/code/文案）、**T47.21 新增**（带 `ResetAt` ⇒ `Retry-After: 90`）、**T47.22 新增**（无 `ResetAt` ⇒ 不带 `Retry-After`）、**T47.23 新增**（上游其它故障仍带上游脱敏文案）、T47.28（端到端那条的策略拒绝 502→400）。T47.16/T47.17/T47.18（上游 401/429/403 ⇒ 仍 502）：**断言本来就对，一个字未动** |
| `internal/gateway/usage_test.go` | 400 | +7 / −4 | T47.27（`TestUsageRecordsFailure`：502→**429**，`ErrorKind` 从 `kindUpstreamError` → **`rate_limit_error`**） |

**没有碰**：`internal/gateway/errors.go`（Task 1 的定稿）、`token.go` / `openai.go` / `limiter.go` / `whitelist.go`（Task 3 或不许改清单）、
`internal/gateway/usage.go`、`internal/imgapi/**`、`internal/pool/**`、`internal/usage/**`、任何新依赖 / 新包。

### 对外行为的前后对照（线上生效的那几行）

| 上游情况 | 改之前 | 改之后 |
|---|---|---|
| 内容策略拒绝 | 502 / `upstream_error` / `null` | **400** / `invalid_request_error` / **`content_policy_rejected`** / 「请求被内容策略拒绝」 |
| 额度用尽 | 502 / `upstream_error` / `null` | **429** / `rate_limit_error` / **`upstream_quota_exhausted`** / 「上游账号额度已用尽」（+ `Retry-After`，**只有知道重置时刻才带**） |
| 上游 401 / 403 / 429 / 5xx / 网络错 | 502 | **502（不变）**，文案仍是上游的脱敏正文 |
| 池里没号 | 503 | **503（不变）** |
| 建客户端失败 | 500 | **500（不变）** |

---

## 二、五条变异自证

**做法**：仓库外副本 `D:/tmp/p47t2`（基线，**不含 `.git`**）⇒ 每条变异**重新拷一份** `D:/tmp/p47t2-mut`
⇒ 改坏 ⇒ 跑 `go test ./internal/gateway/ -count=1` ⇒ 打印证据 ⇒ **删掉副本重新拷一份还原**
（**全程没用 `git checkout --`**）⇒ 还原后再跑 build/vet/test。**工作区全程没有放改坏的代码**
（`git diff` 在每轮前后都是空的，五个文件先 `git add` 再验的）。

**锚点全部带上下文行**（多行锚点），命中数用脚本数（`src.count(old)`），**≠ 1 就中止**。

| 编号 | 变异名 | 锚点（文件） | 锚点命中数 | `go test` rc | 红在哪个用例 | 编译失败 | panic | 还原后全绿 |
|---|---|---|---|---|---|---|---|---|
| **P47-M5** | 写错误体时丢掉 `code` | `server.go`：`writeOutward(w, outwardCode{ … code: ge.code, … })` ⇒ `code: "",` | **1** | **1** | `TestServerMapsUpstreamQuotaExhausted`（T47.19）、`TestServerMapsUpstreamContentPolicy`（T47.20）；**另外两条也红了**：`TestServerDoesNotRetryContentPolicyRejection`（T47.24）、`TestServerRetriesOnQuotaExhausted`（T47.25）—— 它们的 `code` 断言也被抓住 | 无 | 无 | **是** |
| **P47-M6** | `Retry-After` 永远给 1 秒 | `server.go`：`strconv.Itoa(retryAfterSeconds(ge.retryAfter))` ⇒ `strconv.Itoa(retryAfterSeconds(0))`（**用 brief 里改写后的写法**，不是「整块删掉 `if`」—— 那会让 `strconv` 变成未使用导入 ⇒ 编译失败 = 假红） | **1** | **1** | `TestServerQuotaExhaustedSetsRetryAfter`（T47.21）：`Retry-After = "1", 想要 "90"` | 无 | 无 | **是** |
| **P47-M7** | 额度耗尽也带上游文案 | `images.go`：`if oc.message == "" { oc.message = upstreamMessage(err) }` ⇒ 去掉 `if`，**无条件** `oc.message = upstreamMessage(err)` | **1** | **1** | `TestServerMapsUpstreamQuotaExhausted`（T47.19，文案）、`TestServerMapsUpstreamContentPolicy`（T47.20，文案）；**另外** `TestServerDoesNotRetryContentPolicyRejection`（T47.24，文案） | 无 | 无 | **是** |
| **P47-M8** | 策略拒绝改成可重试 | `images.go`：`retryable: cat != catPolicyRejected,` ⇒ `retryable: true,` | **1** | **1** | `TestServerDoesNotRetryContentPolicyRejection`（T47.24，`client.calls` 从 1 变 3）；**另外** `TestServerEndToEndWithRealPool`（T47.28，`used_count` 从 1 变 3） | 无 | 无 | **是** |
| **P47-M9** | 额度耗尽不换号 | `images.go`：`retryable: cat != catPolicyRejected,` ⇒ `retryable: cat != catPolicyRejected && cat != catQuotaExhausted,` | **1** | **1** | `TestServerRetriesOnQuotaExhausted`（T47.25）：`生图被调 1 次, 想要 3 次` | 无 | 无 | **是** |

**五条全部真红**：`rc = 1`、**无编译失败**、**无 panic**、**红在 brief 指定的那条用例上**。
没有一条是「编译失败」或「panic」的假红，也**没有一条是硬凑的**。

### 变异脚本的原始输出（还原后）

```
还原后 go build rc = 0
还原后 go vet rc = 0
还原后 go test ./internal/gateway/ rc = 0
ok  	gptrgtry/internal/gateway	0.446s
```

---

## 三、验收命令的真实输出

### 1. 索引版 gofmt（**五个文件全部为空**）

> ⚠️ 工作区是 CRLF、索引是 LF ⇒ 只验索引版（`git show :<file> | gofmt -d`）。

```
=== gofmt index ===
OK(empty): internal/gateway/images.go
OK(empty): internal/gateway/server.go
OK(empty): internal/gateway/images_test.go
OK(empty): internal/gateway/server_test.go
OK(empty): internal/gateway/usage_test.go
```

### 2. `go build ./...` / `go vet ./...`

```
=== build ===
build rc=0
=== vet ===
vet rc=0
```

### 3. `go test ./... -count=1`（**剥掉 `OPENAI_*` 环境变量**）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.737s
ok  	gptrgtry/internal/auth	0.352s
ok  	gptrgtry/internal/browserfp	0.697s
ok  	gptrgtry/internal/fingerprint	0.702s
ok  	gptrgtry/internal/gateway	0.404s
ok  	gptrgtry/internal/httpclient	0.862s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.460s
ok  	gptrgtry/internal/mailbox	1.907s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.661s
ok  	gptrgtry/internal/pool	4.612s
ok  	gptrgtry/internal/pool/authrefresh	0.251s
ok  	gptrgtry/internal/pool/errmap	0.566s
ok  	gptrgtry/internal/pool/imgquota	0.252s
ok  	gptrgtry/internal/pool/sqlite	2.756s
ok  	gptrgtry/internal/prooftoken	0.667s
ok  	gptrgtry/internal/proxy	0.264s
ok  	gptrgtry/internal/register	0.312s
ok  	gptrgtry/internal/sentinel	0.275s
ok  	gptrgtry/internal/so	0.513s
ok  	gptrgtry/internal/token	1.538s
ok  	gptrgtry/internal/totp	0.422s
ok  	gptrgtry/internal/turnstile	0.648s
ok  	gptrgtry/internal/usage	1.563s
ok  	gptrgtry/internal/util	0.534s
```

**24 个包全 PASS**（含 `internal/gateway`）。测试全部离线：网关包用 `net/http/httptest` 起假服务器，
没有访问 `chatgpt.com` 或任何真实域名；测试里只有占位值（`test-access-token` / `ops@example.invalid` 之类）。

### 4. 工作区洁净度

```
=== worktree vs index (应为空) ===
(空)
```

⇒ **工作区全程没有放改坏的代码**。

---

## 四、交付前逐条核对的硬约束

| # | 约束 | 怎么保证的 |
|---|---|---|
| 1 | 状态码 / type / code 三件只能从表里取 | `images.go` 的七个失败点与 `server.go` 的两个写出点**全部**走 `outwardFor(...)`；`images.go` 里已经**没有 `http.` 引用**（`net/http` 导入已删）⇒ 物理上不可能在那里另写一个状态码 |
| 2 | 错误信息里不回显凭据 | 策略拒绝 / 额度耗尽用**表里的固定文案**；上游其它故障沿用 `upstreamMessage(err)`（`imgapi.Error.Message` 已脱敏 + 截断）；`cause` 只进日志，日志里只记 `类型=%T` + 账号 id |
| 3 | 策略拒绝与额度耗尽用固定文案 | `catPolicyRejected` → 「请求被内容策略拒绝」；`catQuotaExhausted` → 「上游账号额度已用尽」；**不回显上游原文**（上游正文可能带提示词片段）—— P47-M7 专门钉这条 |
| 4 | 上游 401 / 403 / 429 一律对外 502 | `classifyUpstream` 只认两条特例（额度耗尽 / 策略拒绝），其余一律 `catUpstreamFailure` ⇒ 502 |
| 5 | 策略拒绝不换号重试；额度耗尽要换号 | `retryable: cat != catPolicyRejected`（额度耗尽仍可重试）—— P47-M8 / P47-M9 各钉一条 |
| 6 | `Retry-After` 必须在写响应头之前设 | `server.go` 里 `w.Header().Set("Retry-After", …)` **在** `writeOutward(w, …)` **之前** |
| 7 | 测试全部离线 | 一律 `httptest` |
| 8 | 真实凭据只走 env / CLI | 测试里全是占位值 |
| 9 | 不实现手机短信验证码 | 本 Task 没碰 |
| 10 | 临时辅助工具用完即删、不提交 | 变异脚本在 `D:/tmp/`，**跑完即删**（见第五节末尾）⇒ 仓库里没有多出任何文件 |
| 11 | 变异自证 | 见第二节：**五条全真红**，锚点命中数全 1，无编译失败、无 panic，还原后全绿 |
| 12 | 提交用显式 pathspec | `git add -- <五个文件>` + `git commit -m … -- <五个文件>`；**没用 `git add -A`** |
| 13 | 不许改卡片状态 | `docs/orchestration/tasks/P4-7.md` **没动**（`git status` 里只有那五个文件 + 本报告文件） |

---

## 五、顾虑（**请协调方过目**）

> 都是「这样写有没有问题」的判断题，**不阻塞合入**，但我不自己扛着。

### 顾虑 1（**最要紧**）：`retryable` 的判据从「池的 trigger」换成了「对外类别」⇒ **裸 sentinel 的行为变了**

- 旧：`retryable: trigger != pool.TriggerContentPolicy`（`trigger` 来自 `errmap.Map`）
- 新：`retryable: cat != catPolicyRejected`（`cat` 来自 `classifyUpstream`）—— **这是 brief §三·3.2 ⑤ 逐字规定的**

两者对 **`*imgapi.Error` 形态**完全一致（`errmap.From` 与 `classifyUpstream` 都用 `errors.Is` 认同一个 sentinel）。
但对 **裸 sentinel**（`errors.New` 出来的 `imgapi.ErrContentPolicy`，**没有**包在 `*imgapi.Error` 里）不一样：

| 错误形态 | 旧 | 新 |
|---|---|---|
| `&imgapi.Error{Kind: imgapi.ErrContentPolicy}` | 不重试（trigger = `TriggerContentPolicy`） | 不重试 |
| **裸** `imgapi.ErrContentPolicy` | **重试**（`errmap` 认不出来 ⇒ trigger = `Transient`） | **不重试**（`classifyUpstream` 只看 `errors.Is`） |

⇒ **裸 sentinel 的策略拒绝从「重试」变成「不重试」**。
生产里 `internal/imgapi` **总是**产出 `*imgapi.Error`（`classifyText` / `kindForStatus` 都返回 `&Error{…}`），
所以线上**没有**行为变化；但这是一处**语义口径的迁移**，我按 brief 逐字实现了，**没有自作主张改成「两个判据取并集」**。
⇒ 如果协调方认为「裸 sentinel 形态也该保持旧行为」，**告诉我，我改成 `cat != catPolicyRejected && trigger != pool.TriggerContentPolicy`**（一行）。

### 顾虑 2：`usage.Event.ErrorKind` 现在会出现 `rate_limit_error`，而**网关限流**也是 `rate_limit_error`

- 额度耗尽 ⇒ 对外 `rate_limit_error` ⇒ `ErrorKind = "rate_limit_error"`；
- 网关限流 ⇒ 对外也是 `rate_limit_error`，但它**根本不记用量**（L14 的判据是「有没有进生图链路」）。

⇒ 按 L7 的说法「会记到的五种失败其 `type` 互不相同」，**记进库里的**不会歧义（限流不记）。
但**运营侧若按 `ErrorKind` 分组看全量**，看到的是「只可能出现 `rate_limit_error` 的额度耗尽」——
不会与网关限流混淆（限流一条都不记）。**我判断这不是问题，但值得在 P4-8 的管理面分组时确认一次。**

### 顾虑 3：`TestUsageRecordsFailure` 用的是**裸 sentinel** `imgapi.ErrQuotaExhausted` ⇒ 池的 trigger 是 `Transient`

- 这是**既有的测试写法**（Task 2 之前就是这样），我**只改了状态码与 `ErrorKind` 断言**，没动 fixture。
- 但它导致一个**语义错位**：对外说「上游账号额度已用尽」（429），而池把这个号当成 **transient** 归还
  （`errmap` 认不出裸 sentinel）⇒ 那个号**不会**被标记成「额度用尽」。
- **生产不受影响**（`imgapi` 永远给 `*imgapi.Error`）。
- ⇒ 要不要把这个 fixture 换成 `&imgapi.Error{Kind: imgapi.ErrQuotaExhausted}`（那样 trigger 也会变成 `TriggerQuotaExhausted`）？
  **我没换** —— 因为 brief 说 T47.27 是「改既有」且只规定改「状态码 + `ErrorKind`」两处。
  **要换请说一声。**

### 顾虑 4：`Retry-After` 的**取值范围**在网关侧没有下界保护

- `upstreamRetryAfter` 的逻辑是：`d = ResetAt - now`；`d <= 0` ⇒ 0（**不给头**）；`d > 1h` ⇒ 截到 1h；
  `retryAfterSeconds` 保证**至少 1 秒**。
- ⇒ **上游给的 `ResetAt` 在 0.5 秒之后** ⇒ 头是 `Retry-After: 1`（比实际重置时刻晚 0.5 秒）——
  这是 `errors.go`（Task 1）的既有实现，**本 Task 没改**，也没法在 Task 2 改（`errors.go` 不许动）。
- 影响极小（1 秒），**仅记录**。

### 顾虑 5：上游 **429（账号侧限流）** 现在对外仍是 502，**但上游给了 `RetryAfter`**

- L11 拍板「上游 401/403/429 一律对外 502」（那是**账号**的问题，甩给调用方是误导）—— 已照办。
- 但 `imgapi.Error.RetryAfter`（上游建议的等待时长）**被丢掉了**（`upstreamRetryAfter` 只看 `ResetAt`，
  只在 `catQuotaExhausted` 时才用）。
- ⇒ 调用方拿到 502 且**没有** `Retry-After`，只能自己退避。
- 这是**方案钦定**的行为（`errors.go` 的 `upstreamRetryAfter` 只认 `ResetAt`），**不是本 Task 引入的**，
  我没改。**仅记录**，留给 P4-8 / P5 讨论。

### 顾虑 6（**提醒，不是问题**）：工作区里这五个文件的行尾现在是 **LF**（不是仓库惯用的 CRLF）

- 我用编辑器改的 ⇒ 那五个文件的**工作区**副本是 LF；**索引里是 LF**（`core.autocrlf=true` 的标准形态），
  `gofmt -d` 干净、diff 干净。
- Git 在 `git add` 时提示过 `LF will be replaced by CRLF the next time Git touches it` ——
  **下次谁动这五个文件，Git 会把它们还原成 CRLF**（行尾噪音会出现在那一次 diff 里，不影响内容）。
- **不影响**提交内容（索引里就是 LF）。

### 顾虑 7：五条变异里 **P47-M8 会连带红掉 T47.28**（端到端那条）

- P47-M8 让策略拒绝变成可重试 ⇒ 端到端那条会领 3 个号 ⇒ `used_count` 从 1 变 3 ⇒ T47.28 也红。
- 这是**好事**（多一条用例兜住同一条语义），**不算假红** —— 主红点仍是 brief 指定的 T47.24。

---

## 六、临时物的清理

- 变异脚本 `D:/tmp/mut_p47t2.py` 与基线副本 `D:/tmp/p47t2/`（含 `D:/tmp/p47t2-mut/`）—— **跑完即删**。
- **仓库里没有多出任何文件**（`git status` 只有那五个文件 + 本报告文件）。

---

## 七、回传

- **状态**：**DONE_WITH_CONCERNS**
- **commit SHA**：`e5f1be598b88d6225014fb2c4da2d38d3adf0705`（代码）/ 本报告另计一次提交
- **一行测试摘要**：`go build` / `go vet` / `go test ./... -count=1` 全绿（**24 个包全 PASS**，含 `internal/gateway`）；
  索引版 gofmt 五个文件全空；**五条变异 P47-M5~M9 全部真红**（锚点命中数全 1、无编译失败、无 panic、红在指定用例上），还原后全绿。
- **顾虑**：见第五节 1~7 条，最要紧的是**顾虑 1**（`retryable` 判据从「池 trigger」换成「对外类别」⇒ 裸 sentinel 的策略拒绝由「重试」变「不重试」，生产无影响，但口径变了）；
  其余是判断题不是阻塞项。

---

# 修复轮 1

- **来源**：Task 2 的评审结论 **Approved**，提了 **2 条 Important + 5 条 Minor**：
  **I-1 驳回不改**、**I-2 采纳**、**M-1 / M-2 并入本轮修**、M-3/M-4/M-5 记录不改。
- **brief**：`.superpowers/sdd/2026-12-03-p4-7-error-codes/task-2-fix1-brief.md`
- **代码提交**：`43836de06ea443df6ce689b5258ec0ed640d30c8`
  （`refactor(gateway): 池空判定改用内部失败类别,收紧 T47.25/T47.27 的断言`，
  **只含** `internal/gateway/images.go` / `images_test.go` / `usage_test.go` 三个文件）
- **状态**：**DONE**

## 一、三处实现改动（I-2）

| # | 位置 | 改了什么 |
|---|---|---|
| ① | `internal/gateway/images.go:59`（`gatewayError` 结构体，**在 `cause` 之前**） | 新增字段 `cat failureCategory` —— **与对外的 `kind` 分开**。注释写清为什么：**内部判定不许拿对外的 kind 字符串比**（kind 是线上协议的一部分，拿它做内部控制会跟表里那一行隐式耦合：表改了、这里没改，就静默失效） |
| ② | `internal/gateway/images.go:154`（`generateOnce` 的 `errors.Is(err, pool.ErrNoAvailableAccount)` 分支） | 多一行 `cat: catNoAccount,` |
| ③ | `internal/gateway/images.go:117`（`generateWithRetry` 的判定） | `if last != nil && ge.kind == kindNoAccount {` ⇒ `if last != nil && ge.cat == catNoAccount {` |

⚠️ **行为完全不变** —— 池空那处（②）已经把 `cat: catNoAccount` 标上了；
其余构造点**不用**加 `cat`（零值 `catUnknown` ≠ `catNoAccount` ⇒ 判定照样成立）。

⚠️ **I-1（驳回）这一轮一个字没动 `retryable`** —— 协调方验证过评审建议的
`cat != catPolicyRejected && trigger != pool.TriggerContentPolicy` 与现行写法**恒等**
（`trigger == TriggerContentPolicy` ⟹ `errors.Is(err, imgapi.ErrContentPolicy)` ⟹ `classifyUpstream` 必得 `catPolicyRejected` ⟹ 第一项已是 `false`）。
`images.go` 里 `retryable: cat != catPolicyRejected,` **逐字保持原样**。

## 二、两条用例收紧（M-1 / M-2）

| 编号 | 用例 | 改了什么 | 为什么 |
|---|---|---|---|
| **M-1** | **T47.25**（`images_test.go:469`，`TestServerRetriesOnQuotaExhausted`） | 在遍历 `p.triggers` 的循环**之前**补一条断言：`len(p.triggers) != DefaultMaxAttempts` ⇒ 失败 | 原来的 `for i, tr := range p.triggers` **只遍历、不数条数** ⇒ 归还路径整个不发生（`p.triggers` 为空）时那个循环**白过**，而 `p.calls == 3` 仍然成立 ⇒ 空转 |
| **M-2** | **T47.27**（`usage_test.go:160`，`TestUsageRecordsFailure`） | fixture 从**裸 sentinel** `imgapi.ErrQuotaExhausted` 换成**生产形态** `&imgapi.Error{Kind: imgapi.ErrQuotaExhausted}` | 裸 sentinel ⇒ `errmap.From` 认不出来（它要 `*imgapi.Error`）⇒ 池的 trigger 落成 `Transient` ⇒ 「对外映射」那一半验了、**「池那一半」没验**。`internal/imgapi` 的 `classifyText` 返回的就是 `&Error{Kind: …}` ⇒ 这才是生产形态 |

（M-2 顺带把上一轮报告里的**顾虑 3** 关掉了：那条顾虑说的正是「裸 sentinel 让池的 trigger 落成 Transient」，
现在 fixture 换成生产形态 ⇒ 对外 429 / `ErrorKind = rate_limit_error` 与池的 `TriggerQuotaExhausted` **一致**。）

## 三、变异自证（P47-M16）

**做法**：仓库外副本 `D:/tmp/p47t2f1`（基线，**不含 `.git`**）⇒ **重新拷一份** `D:/tmp/p47t2f1-mut`
⇒ 改坏 ⇒ 跑 `go test ./internal/gateway/ -count=1` ⇒ 打印证据 ⇒ **删掉副本重新拷一份还原**
（**全程没用 `git checkout --`**）⇒ 还原后再跑 build / vet / test / 全量 test。
**工作区全程没有放改坏的代码**（每轮前后 `git diff` 都是空的：三个文件先 `git add` 再验的）。

| 编号 | 变异名 | 锚点 | 锚点命中数 | `go test` rc | 红在哪个用例 | 编译失败 | panic | 还原后全绿 |
|---|---|---|---|---|---|---|---|---|
| **P47-M16** | **池空判定改成别的类别** | `internal/gateway/images.go`：`if last != nil && ge.cat == catNoAccount {` ⇒ `if last != nil && ge.cat == catUpstreamFailure {` | **1** | **1** | **T47.26**（`TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry`）；**连带** `TestServerEndToEndWithRealPool` | 无 | 无 | **是** |

### 原始输出

```
[P47-M16] 池空判定改成别的类别
  文件: internal/gateway/images.go
  锚点: 'if last != nil && ge.cat == catNoAccount {'
  锚点命中数 = 1
  go test rc = 1
  编译失败 = False ; panic = False
  红的用例 = ['TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry', 'TestServerEndToEndWithRealPool']
  期望红的用例命中 = ['TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry']
  ---- 失败输出 ----
   --- FAIL: TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry (0.00s)
       images_test.go:549: 状态码 = 503,想要 502(不是 503);正文: {"error":{"message":"当前没有可用的账号","type":"no_account_available","param":null,"code":null}}
   --- FAIL: TestServerEndToEndWithRealPool (0.08s)
       server_test.go:673: 状态码 = 503,想要 502
  判定: rc!=0=True 非编译失败=True 非panic=True 命中期望用例=True
```

**两条都贴出来了**（brief 要求）：主红点是 **T47.26**，**连带**红在端到端那条
（`TestServerEndToEndWithRealPool`）—— **连带红是正常的**（同一个判定被两条用例走到，
端到端那条的「重试期间池空 ⇒ 保留上一次上游失败 ⇒ 502」这一步也走这里）。

⇒ 与协调方的预判**一致**：真红、锚点命中数 = 1、**不是编译失败**、**不是 panic**。

### 还原后

```
还原后 go build rc = 0
还原后 go vet rc = 0
还原后 go test ./internal/gateway/ rc = 0
ok  	gptrgtry/internal/gateway	0.404s
还原后 go test ./... rc = 0
ok  	gptrgtry/cmd/regtest	1.712s
ok  	gptrgtry/internal/auth	0.261s
ok  	gptrgtry/internal/browserfp	0.885s
ok  	gptrgtry/internal/fingerprint	0.832s
ok  	gptrgtry/internal/gateway	0.322s
ok  	gptrgtry/internal/httpclient	1.011s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	1.814s
ok  	gptrgtry/internal/mailbox	2.251s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.901s
ok  	gptrgtry/internal/pool	5.647s
ok  	gptrgtry/internal/pool/authrefresh	0.532s
ok  	gptrgtry/internal/pool/errmap	1.559s
ok  	gptrgtry/internal/pool/imgquota	0.417s
ok  	gptrgtry/internal/pool/sqlite	3.670s
ok  	gptrgtry/internal/prooftoken	1.264s
ok  	gptrgtry/internal/proxy	0.482s
ok  	gptrgtry/internal/register	0.985s
ok  	gptrgtry/internal/sentinel	0.592s
ok  	gptrgtry/internal/so	0.766s
ok  	gptrgtry/internal/token	1.554s
ok  	gptrgtry/internal/totp	0.429s
ok  	gptrgtry/internal/turnstile	0.991s
ok  	gptrgtry/internal/usage	1.513s
ok  	gptrgtry/internal/util	0.546s
```

## 四、验收命令的真实输出

### 1. 索引版 gofmt（**五个文件全部为空**）

```
=== gofmt index ===
OK(empty): internal/gateway/images.go
OK(empty): internal/gateway/server.go
OK(empty): internal/gateway/images_test.go
OK(empty): internal/gateway/server_test.go
OK(empty): internal/gateway/usage_test.go
```

### 2. `go build ./...` / `go vet ./...`

```
build rc=0
vet rc=0
```

### 3. `go test ./... -count=1`（**剥掉 `OPENAI_*` 环境变量**）

```
ok  	gptrgtry/cmd/regtest	0.864s
ok  	gptrgtry/internal/auth	0.518s
ok  	gptrgtry/internal/browserfp	0.785s
ok  	gptrgtry/internal/fingerprint	0.774s
ok  	gptrgtry/internal/gateway	0.475s
ok  	gptrgtry/internal/httpclient	0.972s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.826s
ok  	gptrgtry/internal/mailbox	1.553s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.716s
ok  	gptrgtry/internal/pool	5.005s
ok  	gptrgtry/internal/pool/authrefresh	0.214s
ok  	gptrgtry/internal/pool/errmap	0.609s
ok  	gptrgtry/internal/pool/imgquota	0.271s
ok  	gptrgtry/internal/pool/sqlite	2.716s
ok  	gptrgtry/internal/prooftoken	0.739s
ok  	gptrgtry/internal/proxy	0.196s
ok  	gptrgtry/internal/register	0.307s
ok  	gptrgtry/internal/sentinel	0.365s
ok  	gptrgtry/internal/so	0.528s
ok  	gptrgtry/internal/token	1.117s
ok  	gptrgtry/internal/totp	0.502s
ok  	gptrgtry/internal/turnstile	0.735s
ok  	gptrgtry/internal/usage	1.527s
ok  	gptrgtry/internal/util	0.531s
```

**24 个包全 PASS**（含 `internal/gateway`）。测试全部离线（`httptest`），只有占位值。

### 4. 改动量

```
 internal/gateway/images.go      | 7 +++++++-
 internal/gateway/images_test.go | 5 +++++
 internal/gateway/usage_test.go  | 3 +-
```

（`server.go` 与 `server_test.go` **本轮未动** —— brief §八 要求五个文件都走显式 pathspec 提交，
未改动的两个文件在 `git commit -- <paths>` 里不会产生任何内容差异。）

## 五、顾虑

1. **本轮没有新的顾虑。** 上一轮报告里的**顾虑 3**（M-2 修的正是它）**已关闭**：
   T47.27 的 fixture 现在是生产形态 ⇒ 对外 429 / `ErrorKind = rate_limit_error`
   与池的 `TriggerQuotaExhausted` **一致**（此前是裸 sentinel ⇒ 池那一半落成 `Transient`）。
2. **上一轮的顾虑 1（`retryable` 判据从「池 trigger」换成「对外类别」）依然成立、且本轮按协调方裁决**
   **不改**（I-1 驳回：评审建议的写法与现行写法恒等）。
   ⇒ 裸 sentinel 形态的策略拒绝**仍**是「不重试」。生产形态（`&imgapi.Error{Kind: …}`）不受影响。
   **仅记录，留给后续卡片。**
3. **M-2 只把 fixture 换成了生产形态，没有给 T47.27 加「池的 trigger」断言** ——
   `newUsageServer` 内部造 `fakePool`，测试拿不到它的 `lastTrigger`（要拿到就得改 helper 的签名，
   超出本轮范围）。
   ⇒ **池那一半的断言在 `server_test.go` 的 `TestServerMapsUpstreamQuotaExhausted` 里**
   （`p.lastTrigger == pool.TriggerQuotaExhausted`）—— **已覆盖**。
   **仅记录，不阻塞。**
4. **`gatewayError.cat` 只有池空那一处被标上**，其余构造点留零值 `catUnknown`。
   ⇒ 这是**刻意的**（brief §二·③ 明写）：零值 ≠ `catNoAccount` ⇒ 判定照样成立。
   但要留意：**将来若给别的类别加内部控制判据，得先给对应构造点标 `cat`**，否则会静默走不到。
   已在字段注释里写清「这是内部判据，与对外 kind 分开」；**未额外加注释逐处标注**，避免噪音。
5. **工作区里 `images.go` / `images_test.go` / `usage_test.go` 的行尾现在是 LF**（不是仓库惯用的 CRLF）——
   与上一轮同样的原因（编辑器改的）。**索引里是 LF**，`gofmt -d` 干净、diff 干净；
   Git 提示过 `LF will be replaced by CRLF the next time Git touches it` ⇒ 下次谁动这三个文件会有一次行尾噪音。
   **不影响提交内容。**

## 六、临时物的清理

- 变异脚本 `D:/tmp/mut_p47t2f1.py` 与基线副本 `D:/tmp/p47t2f1/`（含 `D:/tmp/p47t2f1-mut/`）—— **跑完即删**。
- **仓库里没有多出任何文件**（`git status` 只有那三个文件 + 本报告文件）。

## 七、回传

- **状态**：**DONE**
- **commit SHA**：`43836de06ea443df6ce689b5258ec0ed640d30c8`（代码）/ 本报告另计一次提交
- **一行测试摘要**：`go build` / `go vet` / `go test ./... -count=1` 全绿（**24 个包全 PASS**）；
  索引版 gofmt 五个文件全空；**P47-M16 真红**（锚点命中数 = 1、无编译失败、无 panic，红在 T47.26 并连带红在端到端那条），
  还原后 build / vet / test 全绿。
- **顾虑**：本轮**没有新的顾虑**；上一轮的顾虑 3 已被 M-2 关闭；顾虑 1 按协调方裁决**不改**（I-1 驳回），仍记录在案。
