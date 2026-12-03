# P4-7 · Task 1 报告 —— 对外错误码表（`internal/gateway/errors.go`）

- **状态**：DONE
- **执行者**：Task 1 worker（`superpowers:subagent-driven-development` 派发）
- **日期**：2026-12-03
- **分支 / worktree**：`feature+p2-imgapi-fingerprint-templates`
  （`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`）

---

## 一、交付物

| 文件 | 行数 | 说明 |
|---|---|---|
| `internal/gateway/errors.go` | 235 | 新建。**逐字照抄** brief「四、参考实现」§3.1 的全文（表 + `outwardFor` + `classifyUpstream` + `upstreamRetryAfter` + `retryAfterSeconds` + `writeOutward`） |
| `internal/gateway/errors_test.go` | 236 | 新建。用例 **T47.1 ~ T47.15**，断言一律**写字面量**（`"invalid_request_error"` / `"ip_not_allowed"` …），不用常量 |

**既有文件改动数 = 0** —— 本 Task 只新增这两个文件，`internal/gateway/` 下其它文件、
`internal/usage/**`、`internal/imgapi/**`、`docs/` 下的既有内容一律未动
（`git status` 只有两个 `A`）。

**新增依赖 = 0，新增包 = 0**（只用标准库 `errors` / `fmt` / `testing` / `time`
与既有的 `gptrgtry/internal/imgapi`）。

---

## 二、变异自证（五条全跑）

做法：**仓库外副本** `D:/tmp/p47-task1/`（整仓拷贝）上改坏 ⇒ 跑
`go test ./internal/gateway/ -count=1` ⇒ 打印证据 ⇒ **用 pristine 副本重新拷回**
（**没有用 `git checkout --`**）⇒ 还原后重跑必须全绿。
跑完副本与脚本已删除（`D:/tmp/p47-task1`、`D:/tmp/p47-pristine`、`D:/tmp/p47-mutate.py` 均已 `rm -rf`）。
**工作区全程没有放改坏的代码**（`git diff` 为空，索引版与工作区版 md5 一致：
`0a7a20d4d78e04271b363e74f87baa08`）。

| 编号 | 变异 | 锚点命中数 | rc | 红在哪个用例 | 编译失败 | panic | 还原后全绿 |
|---|---|---|---|---|---|---|---|
| **P47-M1** | 表里策略拒绝写成 502 | **1** | 1 | `TestOutwardForPolicyRejected`（**T47.6**） | 否 | 否 | 是（rc=0，md5 与 pristine 一致） |
| **P47-M2** | 表里额度耗尽写成 502 | **1** | 1 | `TestOutwardForQuotaExhausted`（**T47.7**） | 否 | 否 | 是（rc=0，md5 一致） |
| **P47-M3** | 不认额度耗尽（删掉整个 `case`） | **1** | 1 | `TestClassifyUpstreamQuotaExhausted`（**T47.11**，3 个子用例同时红） | 否 | 否 | 是（rc=0，md5 一致） |
| **P47-M4** | 不认策略拒绝（删掉整个 `case`） | **1** | 1 | `TestClassifyUpstreamContentPolicy`（**T47.12**，3 个子用例同时红） | 否 | 否 | 是（rc=0，md5 一致） |
| **P47-M10** | 未知类别不兜底（`return outwardTable[catInternal]` ⇒ `return outwardCode{}`） | **1** | 1 | `TestOutwardForUnknownCategoryFallsBackTo500`（**T47.14**） | 否 | 否 | 是（rc=0，md5 一致） |

**5/5 真红**：命中数全 = 1、全是**断言失败**（不是编译失败）、**无 panic**、
**红在用例表指定的那条用例上**、还原后全绿。

### 每条变异的失败输出原文

```
=== P47-M1 ===
ANCHOR_HITS=1
RC=1
    errors_test.go:89: status = 502,想要 400
--- FAIL: TestOutwardForPolicyRejected (0.00s)

=== P47-M2 ===
ANCHOR_HITS=1
RC=1
    errors_test.go:96: status = 502,想要 429
--- FAIL: TestOutwardForQuotaExhausted (0.00s)

=== P47-M3 ===
ANCHOR_HITS=1
RC=1
    errors_test.go:129: classifyUpstream = 7,想要 6      (×3 个子用例)
--- FAIL: TestClassifyUpstreamQuotaExhausted/imgapi.Error (0.00s)
--- FAIL: TestClassifyUpstreamQuotaExhausted/包一层的 (0.00s)

=== P47-M4 ===
ANCHOR_HITS=1
RC=1
    errors_test.go:150: classifyUpstream = 7,想要 5      (×3 个子用例)
--- FAIL: TestClassifyUpstreamContentPolicy/imgapi.Error (0.00s)
--- FAIL: TestClassifyUpstreamContentPolicy/包一层的 (0.00s)

=== P47-M10 ===
ANCHOR_HITS=1
RC=1
    errors_test.go:184: status = 0,想要 500
--- FAIL: TestOutwardForUnknownCategoryFallsBackTo500 (0.00s)
```

⚠️ **故意不设的**：「`classifyUpstream` 判定顺序反了」—— 本卡用 `errors.Is`，
一个错误只可能命中一个 sentinel ⇒ **顺序无关** ⇒ 该变异不会变红 ⇒ 是**假红**，
按方案 §六·6.2 不设（L19）。

---

## 三、验收命令的真实输出

### 3.1 索引版 gofmt（**必须为空**）

```bash
git show :internal/gateway/errors.go | gofmt -d
git show :internal/gateway/errors_test.go | gofmt -d
```

```
（两个命令输出均为空 —— 无任何 diff）
INDEX errors.go gofmt clean
INDEX errors_test.go gofmt clean
```

（`gofmt -l` 直接看工作区这两个文件也为空：`gofmt -l internal/gateway/errors.go internal/gateway/errors_test.go` 无输出。）

### 3.2 build / vet / test

```bash
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```

```
BUILD OK
VET OK
ok  	gptrgtry/cmd/regtest	0.763s
ok  	gptrgtry/internal/auth	0.412s
ok  	gptrgtry/internal/browserfp	0.702s
ok  	gptrgtry/internal/fingerprint	0.703s
ok  	gptrgtry/internal/gateway	0.386s
ok  	gptrgtry/internal/httpclient	0.883s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.628s
ok  	gptrgtry/internal/mailbox	1.903s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.675s
ok  	gptrgtry/internal/pool	4.746s
ok  	gptrgtry/internal/pool/authrefresh	0.234s
ok  	gptrgtry/internal/pool/errmap	0.577s
ok  	gptrgtry/internal/pool/imgquota	0.233s
ok  	gptrgtry/internal/pool/sqlite	2.879s
ok  	gptrgtry/internal/prooftoken	0.753s
ok  	gptrgtry/internal/proxy	0.250s
ok  	gptrgtry/internal/register	0.306s
ok  	gptrgtry/internal/sentinel	0.356s
ok  	gptrgtry/internal/so	0.508s
ok  	gptrgtry/internal/token	1.108s
ok  	gptrgtry/internal/totp	0.466s
ok  	gptrgtry/internal/turnstile	0.769s
ok  	gptrgtry/internal/usage	1.104s
ok  	gptrgtry/internal/util	0.613s
```

**26 个包全 PASS，0 失败。**

⚠️ **`OPENAI_*` 环境变量已剥掉**（`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN
-u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID`）—— 测试没有真的去 `auth.openai.com` 换 token。

### 3.3 约束自检

| 约束 | 结论 |
|---|---|
| 不许改任何既有文件 | ✔ 只有两个新增文件（`git status` = `A` × 2） |
| 不加新依赖 / 新包 | ✔ `go.mod` / `go.sum` 未动 |
| 错误信息不回显凭据 | ✔ 本文件不含任何 token / cookie / 邮箱；测试只用占位形态（`ErrQuotaExhausted` 等 sentinel 与 `errors.New("dial tcp: 连接失败")`） |
| 测试全部离线 | ✔ 本文件**不发起任何网络请求**（没有 `httptest`、也没有真实域名） |
| 真实凭据只走 env / CLI | ✔ 无凭据字面量 |
| 不实现手机短信验证码 | ✔ 不涉及 |
| 临时辅助工具用完即删 | ✔ 副本 + 变异脚本已删（`D:/tmp/p47-task1`、`D:/tmp/p47-pristine`、`D:/tmp/p47-mutate.py`） |
| 提交用显式 pathspec | ✔ `git add -- internal/gateway/errors.go internal/gateway/errors_test.go` + `git commit ... -- <两个路径>` |
| 不许改卡片状态 | ✔ `docs/orchestration/tasks/P4-7.md` 未动（status 仍 `todo`） |
| 注释与文档用中文 | ✔ |

---

## 四、顾虑（请协调方 / 评审过目）

1. **`writeOutward` 与 `retryAfterSeconds` 在 Task 1 没有直接单元用例。**
   用例表 T47.1~T47.15 只覆盖「表本身 + `outwardFor` + `classifyUpstream` + `upstreamRetryAfter`」。
   `writeOutward` 的「`code` 为空 ⇒ 对外是 `null`（不是空串）」这条语义，
   按 brief 的分工落在 **Task 2**（T47.19 / T47.20 会通过真实响应体断言 `code`）；
   `retryAfterSeconds` 的「至少 1 秒」落在 **Task 3**（`limiter.go` 改成调用它之后，
   既有 `limiter_test.go` 的断言会间接覆盖）。
   ⇒ **Task 1 阶段这两个函数是「有实现、无直测」的状态**，这是 brief 的用例表划分决定的，
   我按 brief 逐条实现，**没有自作主张加表外的用例**（避免超出协调方定的编号体系）。
   若评审希望 Task 1 就钉住 `writeOutward` 的 `null` 形状，请指示，我再加两条（会占用 T47.16/17 之外的编号）。

2. **`kindInvalidRequest` 与 `kindInvalidAPIKey` 在 Task 1 之后是「两个值相同的独立常量」。**
   `kindInvalidRequest` 定义在 `errors.go`，`kindInvalidAPIKey = "invalid_request_error"` 仍在 `token.go`，
   值相同但**互不引用** —— 这是 brief 明确的分Task安排（改成引用是 **Task 3** 的事）。
   ⇒ 现阶段若有人只看 `token.go` 会以为「401 的 type 是独立定义的」，
   **Task 3 落地后这个顾虑自动消失**。请勿在 Task 3 之前把 `kindInvalidAPIKey`
   提前改成引用形式（那会变成「Task 1 改了既有文件」的越界）。

3. **`outwardTable` 的值是**可变**的（`map` + 包级 `var`）。**
   目前没有任何写入点，`outwardFor` 只读 ⇒ 实际安全。
   但严格说它是**包级可变状态**，理论上同包内任何代码都能改它。
   我按 brief **逐字照抄**（`map` 形态是方案钦定的），没有擅自改成 `map` → 不可变结构。
   ⇒ 若评审在意，可考虑后续加 `go:noinline` 之类，但这属于**行为无关的改写**，不宜在本卡做。

4. **`catUnknown` 在表里**没有**行（`len(outwardTable) == 9`，共 10 个类别常量）。**
   这是 brief 用例表 T47.1 钦定的（9 行）；`catUnknown` 靠 `outwardFor` 兜底。
   我在 T47.1 里**额外**加了一条「`catUnknown` 不在表里」的断言（因为
   「没有多余的行」正是这句的意思），并在 T47.14 里额外加了一条
   「表外类别 `failureCategory(9999)` 也兜底成 500」的断言 —— 两条都只是把
   用例表里已有的语义钉得更死，**没有引入新语义**。

5. **测试文件里用了包级变量 `errNow`**（固定时刻 `2026-12-03 10:00:00Z`），
   **没有**复用 `server_test.go` 里的 `fixedNow` —— 刻意解耦，避免 Task 2 改
   `server_test.go` 时把本文件带崩。

6. **`internal/gateway/errors_test.go` 与 `internal/imgapi/errors_test.go` 同名但不同包**，
   无冲突（Go 按包隔离）。

7. **遗留的临时目录**：`D:/tmp/p47/` 里还有协调方上一轮留下的
   `build_brief1.py` / `build_brief2.py`（**不是**本 Task 建的）。
   它在仓库外、不入库，我没有删（怕打断协调方的流程）—— 如需清理请协调方自行处理。

---

## 五、提交

- **代码 commit**：`709f85b` —— `feat(gateway): 对外错误码表(内部失败类别 -> 状态码/type/code)`
  （只含两个新文件，**没有**改任何既有文件）
- **报告 commit**：本 commit —— `docs(P4-7): Task 1 报告 —— 对外错误码表 + 五条变异自证`
  （SHA 见 `git log`，因 amend 过一次会变，故此处不写死）
- **paths**：`internal/gateway/errors.go`、`internal/gateway/errors_test.go`
- **卡片状态**：`docs/orchestration/tasks/P4-7.md` **未改**（按约束，状态由协调方统一改写）。

---

## 六、修复轮 1（评审 I-1）

- **评审结论**：**Approved**（`errors.go` 与方案逐字一致、断言全写字面量、五条变异齐、gofmt 干净）。
- **本轮修的**：**I-1** —— `writeOutward` 与 `retryAfterSeconds`「有实现、无直测」，
  L16 的关键形状（`code` 空 ⇒ 对外 `null` 而不是空串）没被钉住。
- **本轮不修的**：**I-2** —— `kindInvalidAPIKey` 的收口，协调方已落进 **Task 3**。

### 6.1 改动范围

| 文件 | 动作 |
|---|---|
| `internal/gateway/errors_test.go` | **只改这一个文件**（+96 行）：追加 T47.29 / T47.30 两条用例 + 3 个 import（`encoding/json` / `net/http/httptest` / `strings`） |
| `internal/gateway/errors.go` | **未改**（md5 仍是 `0a7a20d4d78e04271b363e74f87baa08`）—— 这两条用例是**钉住现有实现**，不是改实现 |
| 其它既有文件 / `internal/usage/**` / 依赖 | **未动**（`go.mod` / `go.sum` 未改，无新依赖、无新包） |

### 6.2 两条新用例

| 编号 | 函数名 | 断言要点 |
|---|---|---|
| **T47.29** | `TestWriteOutwardBodyShape`（两个子用例：`空 code ⇒ null` / `非空 code ⇒ 原样写出`） | 用 `httptest.NewRecorder()` 起 recorder（**不发起任何网络请求**）。① 空 `code`：状态码 `400`、`type` = `"invalid_request_error"`、`message` = `"请求不合法"`、`code` 解出来是 **`nil`**（**不是空串**），且原始 JSON 里必须含 `"code":null`；② 非空 `code`：状态码 `400`、`type` = `"invalid_request_error"`、`message` = `"请求被内容策略拒绝"`、`code` = `"content_policy_rejected"`，且原始 JSON 里**不含** `"code":null` |
| **T47.30** | `TestRetryAfterSecondsAtLeastOne`（四个子用例：`0 ⇒ 1` / `负数 ⇒ 1` / `不足 1 秒 ⇒ 1` / `90 秒 ⇒ 90`） | `retryAfterSeconds(0)` = `1`、`retryAfterSeconds(-5s)` = `1`、`retryAfterSeconds(500ms)` = `1`、`retryAfterSeconds(90s)` = `90`（**至少 1 秒**保底） |

⚠️ 断言**全部写字面量**（`"null"`、`"invalid_request_error"`、`"content_policy_rejected"`、`"请求不合法"`、`1` / `90`）——
**没有用** `kindInvalidRequest` / `codeContentPolicyRejected` 这类常量，避免跟着常量一起漂。

### 6.3 两条新变异的自证

做法：**仓库外副本** `D:/tmp/p47-fix1/`（整仓拷贝）上改坏 ⇒ 跑
`go test ./internal/gateway/ -count=1` ⇒ 打印证据 ⇒ **用 pristine 副本重新拷回**
（**没有用 `git checkout --`**）⇒ 还原后重跑必须全绿。
跑完副本与脚本已删除（`D:/tmp/p47-fix1`、`D:/tmp/p47-pristine-fix1`、`D:/tmp/p47-mutate-fix1.py` 均已 `rm -rf`）。
**工作区全程没有放改坏的代码**（`internal/gateway/errors.go` 的 md5 全程未变）。

| 编号 | 变异 | 锚点命中数 | rc | 红在哪个用例 | 编译失败 | panic | 还原后全绿 |
|---|---|---|---|---|---|---|---|
| **P47-M11** | 空 code 写成空串（`var code any` + `if oc.code != "" {…}` ⇒ `code := any(oc.code)`） | **1** | 1 | `TestWriteOutwardBodyShape`（**T47.29**） | 否 | 否 | 是（rc=0，md5 与 pristine 一致） |
| **P47-M12** | Retry-After 秒数不保底（删掉 `if secs < 1 { secs = 1 }` 整块） | **1** | 1 | `TestRetryAfterSecondsAtLeastOne`（**T47.30**） | 否 | 否 | 是（rc=0，md5 与 pristine 一致） |

**2/2 真红**：命中数全 = 1、全是**断言失败**（不是编译失败）、**无 panic**、
**红在方案指定的那条用例上**、还原后全绿。

```
=== P47-M11 ===
ANCHOR_HITS=1
RC=1
--- FAIL: TestWriteOutwardBodyShape (0.00s)
        errors_test.go:265: code = "",想要 null(不是空串)
BUILD_FAILED=NO / PANIC=NO
RESTORE_RC=0  md5=0a7a20d4d78e04271b363e74f87baa08

=== P47-M12 ===
ANCHOR_HITS=1
RC=1
--- FAIL: TestRetryAfterSecondsAtLeastOne (0.00s)
        errors_test.go:328: retryAfterSeconds(0s) = 0,想要 1
        errors_test.go:328: retryAfterSeconds(-5s) = -5,想要 1
        errors_test.go:328: retryAfterSeconds(500ms) = 0,想要 1
BUILD_FAILED=NO / PANIC=NO
RESTORE_RC=0  md5=0a7a20d4d78e04271b363e74f87baa08
```

### 6.4 验收命令的真实输出

**索引版 gofmt**：

```bash
git show :internal/gateway/errors_test.go | gofmt -d
```

```
（输出为空 —— 无任何 diff）
INDEX errors_test.go gofmt clean
```

**build / vet / test**（`OPENAI_*` 已剥掉）：

```bash
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```

```
BUILD OK
VET OK
ok  	gptrgtry/cmd/regtest	0.714s
ok  	gptrgtry/internal/auth	0.347s
ok  	gptrgtry/internal/browserfp	0.690s
ok  	gptrgtry/internal/fingerprint	0.684s
ok  	gptrgtry/internal/gateway	0.428s
ok  	gptrgtry/internal/httpclient	0.882s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.552s
ok  	gptrgtry/internal/mailbox	1.906s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.694s
ok  	gptrgtry/internal/pool	4.748s
ok  	gptrgtry/internal/pool/authrefresh	0.243s
ok  	gptrgtry/internal/pool/errmap	0.681s
ok  	gptrgtry/internal/pool/imgquota	0.255s
ok  	gptrgtry/internal/pool/sqlite	3.236s
ok  	gptrgtry/internal/prooftoken	0.634s
ok  	gptrgtry/internal/proxy	0.162s
ok  	gptrgtry/internal/register	0.240s
ok  	gptrgtry/internal/sentinel	0.322s
ok  	gptrgtry/internal/so	0.483s
ok  	gptrgtry/internal/token	1.541s
ok  	gptrgtry/internal/totp	0.411s
ok  	gptrgtry/internal/turnstile	0.676s
ok  	gptrgtry/internal/usage	1.528s
ok  	gptrgtry/internal/util	0.551s
```

**26 个包全 PASS，0 失败。**

新用例单独跑（`-v`）：

```
--- PASS: TestWriteOutwardBodyShape (0.00s)
    --- PASS: TestWriteOutwardBodyShape/空_code_⇒_null (0.00s)
    --- PASS: TestWriteOutwardBodyShape/非空_code_⇒_原样写出 (0.00s)
--- PASS: TestRetryAfterSecondsAtLeastOne (0.00s)
    --- PASS: TestRetryAfterSecondsAtLeastOne/0_⇒_1 (0.00s)
    --- PASS: TestRetryAfterSecondsAtLeastOne/负数_⇒_1 (0.00s)
    --- PASS: TestRetryAfterSecondsAtLeastOne/不足_1_秒_⇒_1 (0.00s)
    --- PASS: TestRetryAfterSecondsAtLeastOne/90_秒_⇒_90 (0.00s)
PASS
ok  	gptrgtry/internal/gateway	0.206s
```

### 6.5 顾虑

1. **`retryAfterSeconds` 的「秒数取整」行为只钉了一半。**
   用例覆盖 `0` / `-5s` / `500ms` / `90s`，但**没有**覆盖 `1.9s` 这类
   「≥1 秒但带小数」的输入 —— 当前实现是 `int(d.Seconds())`（**截断** ⇒ `1.9s` ⇒ `1`），
   若将来有人改成 `math.Ceil`（⇒ `2`），**现有用例不会红**。
   ⚠️ 这是 brief 的用例表（T47.30 只列了 4 种输入）之外的缺口，我没有自作主张加编号外用例；
   若评审要求钉死取整方向，请示下，我再加一条（如 `1900ms ⇒ 1`）。

2. **T47.29 的「空 code」分支用的是 `catBadRequest` 这一行**（表里 `code` 为空串）。
   若将来有人给「参数不合法」这行补一个 `code`，T47.29 会红 —— 这是**有意的钉死**
   （参数不合法在方案里就是「`code` 空 ⇒ `null`」），不是脆弱断言。

3. **T47.29 的「非空 code」分支断言了 `message` 逐字**（`"请求被内容策略拒绝"`）。
   这是**表里的默认文案**（L8 钉死的固定文案）⇒ 稳定；
   调用点（Task 2）可以覆盖 `oc.message`，但那不影响表里的值 ⇒ 本用例仍绿。

4. **没有断言 `Content-Type` 与 `param` 字段** —— 那两个是 `writeJSON` / `ErrorDetail`
   的既有行为，不在本卡（L16 只钉 `code`）的口径内，故未断言。

5. **I-2 未在本轮处理** —— `kindInvalidAPIKey` 改成引用 `kindInvalidRequest` 是
   **Task 3** 的事，协调方已把方案落进去；本轮**没有碰 `token.go`**。

6. **上一轮报告里的顾虑 1 已由本轮关闭**（`writeOutward` / `retryAfterSeconds` 有直测了）；
   顾虑 2（`kindInvalidAPIKey` 与 `kindInvalidRequest` 并存）**留到 Task 3 关闭**；
   顾虑 3（`outwardTable` 是包级可变 `map`）、4（T47.1/T47.14 的额外断言）、5（`errNow` 解耦）**维持不变**。

### 6.6 提交

- **代码 commit**：`5ea0ea1` —— `test(gateway): 补 writeOutward 响应体形状与 retryAfterSeconds 的直测`
  （**只含** `internal/gateway/errors_test.go`，显式 pathspec）
- **报告 commit**：本 commit（追加「## 六、修复轮 1」一节）
- **卡片状态**：`docs/orchestration/tasks/P4-7.md` **未改**。
