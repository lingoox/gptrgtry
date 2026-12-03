# P4-7 · Task 3 报告 —— 既有写出点收口（字面量 → 常量、秒数算法共用）

- **执行者**：Task 3 实现者（agent）
- **日期**：2026-12-03
- **卡片**：`docs/orchestration/tasks/P4-7.md`（§八 Task 3）
- **brief**：`.superpowers/sdd/2026-12-03-p4-7-error-codes/task-3-brief.md`
- **commit**：`09f3f85`
- **状态**：**DONE**

---

## 一、改动的三个文件

| 文件 | 改动 | 改后行数 |
|---|---|---|
| `internal/gateway/token.go` | §三·3.4（一处：常量定义） | 161 |
| `internal/gateway/openai.go` | §三·3.5（三处字面量 → 常量） | 243 |
| `internal/gateway/limiter.go` | §三·3.6（一处：`writeRateLimited`） | 321 |

**diff 规模**：`3 files changed, 17 insertions(+), 15 deletions(-)` —— **只动了这三个文件**，
`git diff --cached --name-only` 实测输出：

```
internal/gateway/limiter.go
internal/gateway/openai.go
internal/gateway/token.go
```

⚠️ **既有测试文件一条都没改** —— `internal/gateway/*_test.go` 全部未出现在 diff 里
（本 Task 全是「值不变」的等价替换 ⇒ 既有断言一条都不许改）。

---

## 二、每一处等价替换的「改前值 → 改后值」逐条对照

> 本 Task 的**主要证据**：值必须一模一样 ⇒ **线上行为不许变**。

### 2.1 `internal/gateway/token.go`（§三·3.4，一处）

**位置**：`token.go` 第 19–28 行的 `const` 块（改前 19–24 行）。

| 项 | 改前 | 改后 | 是否相同 |
|---|---|---|---|
| `kindInvalidAPIKey` 的**值** | `"invalid_request_error"`（字面量） | `kindInvalidRequest`（引用 `errors.go` 的 `const kindInvalidRequest = "invalid_request_error"`） | ✅ **完全相同** |
| `codeInvalidAPIKey` 的**值** | `"invalid_api_key"` | `"invalid_api_key"` | ✅ 未动 |
| 常量块的**个数** | 2 个 | 2 个 | ✅ 未动 |

**改后**（`token.go` 第 19–28 行）：

```go
const (
	// kindInvalidAPIKey 是「令牌缺失或不对」。
	//
	// ⚠️ **与 kindInvalidRequest 同值** —— OpenAI 把「参数不合法」(400)与
	// 「令牌无效」(401)都归到 invalid_request_error;
	// 但**状态码不同** ⇒ 不许合并成一个常量(P4-7 的 L5)。
	kindInvalidAPIKey = kindInvalidRequest
	// codeInvalidAPIKey 是令牌鉴权失败的机器可读码。
	codeInvalidAPIKey = "invalid_api_key"
)
```

⚠️ **`kindInvalidAPIKey` 与 `kindInvalidRequest` 现在是同一个常量，但**状态码不同**
（`writeInvalidAPIKey` 写 **401**、`catBadRequest` 那一行写 **400**）⇒ 按 brief §四之二
**没有合并成一个常量**（`kindInvalidAPIKey` 仍然独立存在，只是它的值改为引用）。

### 2.2 `internal/gateway/openai.go`（§三·3.5，三处字面量 → 常量）

| # | 位置（改后行号） | 上下文 | 改前 | 改后 | 是否相同 |
|---|---|---|---|---|---|
| 1 | `openai.go:124` | `badRequest()` | `Type: "invalid_request_error"` | `Type: kindInvalidRequest` | ✅ **完全相同** |
| 2 | `openai.go:170` | `Validate()` 里 `n > MaxImages` 那处 | `Type: "invalid_request_error"` | `Type: kindInvalidRequest` | ✅ **完全相同** |
| 3 | `openai.go:179` | `Validate()` 里 `response_format` 不支持那处 | `Type: "invalid_request_error"` | `Type: kindInvalidRequest` | ✅ **完全相同** |

⚠️ **`BadRequest.Type` 的默认值不变**（仍是 `invalid_request_error`）⇒
`badRequest()` 造出来的 `BadRequest` 的 `Type` 字段，线上 JSON 逐字相同。
⚠️ 三处的 `Code` 字段（`"unsupported_n"` / `"unsupported_response_format"`）**一个字都没动**。

### 2.3 `internal/gateway/limiter.go`（§三·3.6，一处：`writeRateLimited`）

**位置**：`limiter.go` 第 307–320 行（改前 307–323 行）。

#### 2.3.1 响应体四项：与表里 `catRateLimited` 那行**逐字相同**

| 项 | 改前（`limiter.go` 的字面量） | 改后（`outwardFor(catRateLimited)`） | 表里 `catRateLimited` 那行（`errors.go:111-116`） | 是否相同 |
|---|---|---|---|---|
| **状态码** | `http.StatusTooManyRequests` = **429** | `oc.status` = **429** | `status: http.StatusTooManyRequests` | ✅ |
| **`error.type`** | `kindRateLimited` = `"rate_limit_error"` | `oc.kind` = `"rate_limit_error"` | `kind: kindRateLimited` | ✅ |
| **`error.code`** | `codeRateLimited` = `"rate_limit_exceeded"` | `oc.code` = `"rate_limit_exceeded"` | `code: codeRateLimited` | ✅ |
| **文案 `message`** | `"请求过于频繁,请稍后再试"` | `oc.message` = `"请求过于频繁,请稍后再试"` | `message: "请求过于频繁,请稍后再试"` | ✅ |

⇒ **线上响应体逐字一模一样**（`{"error":{"message":"请求过于频繁,请稍后再试","type":"rate_limit_error","param":null,"code":"rate_limit_exceeded"}}`）。

⚠️ **`Code` 的 JSON 形状不变**：`ErrorDetail.Code` 是 `any`，改前塞的是 `string`（`codeRateLimited`），
改后塞的是 `oc.code`（也是 `string`）⇒ 序列化出来仍是**字符串**，不是 `null`。

#### 2.3.2 `Retry-After` 的秒数换算：算法**逐字相同**

| 项 | 改前（`limiter.go` 内联） | 改后（`errors.go` 的 `retryAfterSeconds`） | 是否相同 |
|---|---|---|---|
| 取整 | `int(retryAfter.Seconds())` | `int(d.Seconds())` | ✅ **截断，不是向上取整、不是四舍五入** |
| 保底 | `if secs < 1 { secs = 1 }` | `if secs < 1 { secs = 1 }` | ✅ **至少 1 秒** |
| 写出 | `strconv.Itoa(secs)` | `strconv.Itoa(retryAfterSeconds(retryAfter))` | ✅ |

⇒ **秒数换算从此只有一份实现**（L18），线上 `Retry-After` 头的值**一个字节都不变**。

#### 2.3.3 `waitFor` 的 1 小时上限：**没动**

⚠️ `limiter.go` 的 `waitFor`（第 213–225 行）里那处上限**原样保留**：

```go
	secs := deficit / rate
	if secs > maxRetryAfterSeconds {
		secs = maxRetryAfterSeconds
	}
	return time.Duration(secs * float64(time.Second))
```

（`maxRetryAfterSeconds = 3600` 的常量定义也**没动**，仍在 `limiter.go` 第 35 行。）
**没有**删掉、**没有**改小、**没有**「统一」到别处。

---

## 三、验收命令的真实输出

### 3.1 索引版 gofmt（**输出必须为空**）

```bash
$ for f in internal/gateway/token.go internal/gateway/openai.go internal/gateway/limiter.go; do
>   git show ":$f" | gofmt -d
> done
```

三个文件**全部无输出**（实测）：

```
=== internal/gateway/token.go (index) ===
(empty above = ok)
=== internal/gateway/openai.go (index) ===
(empty above = ok)
=== internal/gateway/limiter.go (index) ===
(empty above = ok)
```

⚠️ 索引版先 `git add` 过再验（`git show :<file>` 读的是**索引**），验的正是**将要提交的那份内容**。

### 3.2 `go build ./...` / `go vet ./...`

```bash
$ go build ./... && go vet ./...
BUILD_RC=0
VET_RC=0
```

两个命令**均无任何输出**，rc = 0。

### 3.3 `go test ./... -count=1`（**剥掉 `OPENAI_*` 环境变量**）

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.694s
ok  	gptrgtry/internal/auth	0.247s
ok  	gptrgtry/internal/browserfp	0.722s
ok  	gptrgtry/internal/fingerprint	0.688s
ok  	gptrgtry/internal/gateway	0.382s
ok  	gptrgtry/internal/httpclient	0.784s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.438s
ok  	gptrgtry/internal/mailbox	1.351s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.623s
ok  	gptrgtry/internal/pool	4.599s
ok  	gptrgtry/internal/pool/authrefresh	0.200s
ok  	gptrgtry/internal/pool/errmap	0.832s
ok  	gptrgtry/internal/pool/imgquota	0.241s
ok  	gptrgtry/internal/pool/sqlite	3.325s
ok  	gptrgtry/internal/prooftoken	0.861s
ok  	gptrgtry/internal/proxy	0.242s
ok  	gptrgtry/internal/register	0.328s
ok  	gptrgtry/internal/sentinel	0.384s
ok  	gptrgtry/internal/so	0.661s
ok  	gptrgtry/internal/token	1.548s
ok  	gptrgtry/internal/totp	0.410s
ok  	gptrgtry/internal/turnstile	0.670s
ok  	gptrgtry/internal/usage	1.521s
ok  	gptrgtry/internal/util	0.537s
TEST_RC=0
```

**26 个包全 PASS，rc = 0。** 其中 `internal/gateway` 是本 Task 的直接相关包。

⚠️ **没有跑任何会访问真实上游的测试** —— 全部离线，`httptest` 假服务器；
`OPENAI_API_KEY` / `OPENAI_ACCESS_TOKEN` / `OPENAI_SESSION_TOKEN` / `OPENAI_ACCOUNT_ID`
**四个变量全部剥掉**后才跑的测试（否则 `go test` 会真的去 `auth.openai.com` 换 token）。

### 3.4 提交

```bash
$ git add -- internal/gateway/token.go internal/gateway/openai.go internal/gateway/limiter.go
$ git commit -m "refactor(gateway): 既有错误写出点收口到错误码表的常量
...
Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
    internal/gateway/token.go internal/gateway/openai.go internal/gateway/limiter.go
[worktree-feature+p2-imgapi-fingerprint-templates 09f3f85] refactor(gateway): 既有错误写出点收口到错误码表的常量
 3 files changed, 17 insertions(+), 15 deletions(-)
```

⚠️ **显式 pathspec**，**没有** `git add -A`；提交后 `git status --short` **干净**。

---

## 四、核对清单（逐条过）

| 硬约束 | 结论 |
|---|---|
| 只许改那三个文件 | ✅ diff 只含那三个 |
| 既有断言一条都不许改 | ✅ `*_test.go` 一个字没动 |
| `waitFor` 的 1 小时上限不许动 | ✅ 第 213–225 行原样 |
| `kindInvalidAPIKey` 不许与 `kindInvalidRequest` 合并成一个 | ✅ 仍是两个独立常量（值相同、状态码不同） |
| 不许改 `errors.go` / `images.go` / `server.go` / `whitelist.go` | ✅ 都没动 |
| 不许碰 `internal/imgapi\|pool\|usage/**` | ✅ 都没动 |
| 不许加新依赖 / 新包 | ✅ `go.mod` 没动，无新 import |
| 不设变异 | ✅ 本 Task 无行为改动，没设变异 |
| 错误信息里不回显凭据 | ✅ 本次改动不新增任何错误文本 |
| 测试全部离线 | ✅ |
| 临时辅助工具用完即删、不提交 | ✅ **本次没有建任何临时工具** |
| 提交用显式 pathspec | ✅ |
| 不许改卡片状态 | ✅ 卡片 `P4-7.md` 未动（状态由协调方统一改写） |

---

## 五、顾虑

1. **`token.go` 里那段注释已经过时**（本 Task 顺手**没有**改，因为 brief 的参考实现只给了 `const` 块）：
   `token.go` 第 18 行仍写着「⚠️ **P4-7（对外错误码定稿）要把这一组收进它的表** ⇒ 见方案的『交给下游的义务』。」
   —— 而 Task 1 的 `errors.go` **早就已经引用**了 `kindInvalidAPIKey` / `codeInvalidAPIKey`，
   那句「要把这一组收进它的表」是**将来时**、现在已经是**过去时**了。
   ⚠️ 这是**文档性**的过时，不影响任何行为；且 §三·3.4 的参考实现是逐字给定的，
   照抄不添油水更安全 ⇒ 留给**整分支评审统一处置**（`docs/orchestration/deferred-minors.md`）。

2. **`limiter.go` 里 `kindRateLimited` / `codeRateLimited` 两个常量现在只剩表在用** ——
   本 Task 之后，`limiter.go` 自己不再直接引用它们（改成 `outwardFor(catRateLimited)`），
   但**常量本身仍留在 `limiter.go`**（因为 `errors.go` 的表要引用它们 ⇒ 同包内可见）。
   ⚠️ **位置没动**（没有把常量搬到 `errors.go`）—— 因为 brief 明确「不许改 `errors.go`」，
   且常量搬家属于**纯搬运**、无行为变化，本卡不做 ⇒ 记为遗留 Minor。

3. **工作区的行尾被编辑工具统一成了 LF** —— 这三个文件在编辑前是 CRLF（与仓库其余文件一致），
   编辑工具写回时写成了 LF。git 有 `core.autocrlf=true` ⇒ **索引里仍是 LF**，
   `git diff` 实测只显示预期的那十几行（**没有**整文件重写），
   索引版 `gofmt -d` 三个文件全部无输出 ⇒ **提交内容干净**。
   ⚠️ 但**工作区**里这三个文件的行尾与仓库其余文件不一致了；
   下次 `git checkout`/重新 checkout 时 git 会按 `core.autocrlf` 还原成 CRLF ⇒ 无实际影响。

4. **`waitFor` 的 1 小时上限至今零测试覆盖** —— 本卡**没有**动它（brief §四之二 明令不许动），
   但顺手记一笔：**这条上限一旦在将来被「顺手统一」掉，不会有任何测试变红**。
   建议在整分支评审时补一条覆盖（属于既有缺口，不是本 Task 的回归）。

---

## 六、回传（给协调方）

- **状态**：**DONE**
- **commit SHA**：`09f3f85`
- **测试摘要**：`go build` / `go vet` / `go test ./... -count=1`（剥掉 4 个 `OPENAI_*` 变量）
  全绿 —— **26 个包全 PASS**，索引版 gofmt 三个文件全空。
- **顾虑**：① `token.go` 第 18 行那句「要把这一组收进它的表」的注释已过时（文档性，未改）；
  ② `kindRateLimited` / `codeRateLimited` 常量的**归属**没搬（纯搬运，属遗留 Minor）；
  ③ 工作区这三个文件的行尾被编辑工具写成 LF（索引仍是 LF，diff 干净，无实际影响）；
  ④ `waitFor` 的 1 小时上限**零覆盖**（本卡不许动，建议评审统一处置）。

---

## 修复轮 1

- **来源**：Task 3 评审结论 **Approved**（**十一项值逐条核对全部相同** —— 含中文文案的
  字节级一致、秒数算法逐字相同、`waitFor` 的 1 小时上限未动）；
  提了 **1 条 Important（plan-mandated）** + 4 条 Minor。
- **本轮做**：**只改注释、零行为变化** ⇒ **仍不设变异**（没有行为变化 ⇒ 设变异就是假红）。
  守门人：既有测试全绿 + 下面「值一个都没变」的逐字对照。
- **commit**：`25a0ff8`
- **状态**：**DONE**

### 一、Important（采纳）：`writeRateLimited` 的「为什么」注释被丢掉了

**评审原文**：

> 原有「为什么」注释被替换掉：丢了「`Retry-After` 必须在写状态码之前设好 —— 头一旦写出就改不了」
> 这条不变量。改后只剩「从表里取」的理由，**没有任何地方说明为什么 `Header().Set` 必须在
> `writeJSON` 之前** ⇒ 下一个人把 `w.Header().Set` 挪到 `writeJSON` 之后不会有人拦他，
> 而 net/http 写出响应头后就改不了了 ⇒ 客户端拿到没有 `Retry-After` 的 429，重试策略直接坏掉。
> 该规则在本仓库是**成体系的既有约定**：`server.go:220` 至今保留着几乎逐字相同的一句
> 「⚠️ **Retry-After 必须在写响应头之前设** —— 头一旦写出去就改不了。」

**改前 → 改后（逐字对照）**：

| # | 位置 | 改前 | 改后 |
|---|---|---|---|
| 1 | `limiter.go` `writeRateLimited` 的**函数体注释** | 注释在**函数体外**（doc 注释块里）：<br>`// writeRateLimited 写限流拒绝。`<br>`//`<br>`// ⚠️ **状态码 / type / code / 文案都从表里取** —— 表是唯一真源,`<br>`// 这里不许再写一份字面量(否则表改了、这里没改,两处就分叉了)。` | 注释**移进函数体**（`func` 之后、`oc := ...` 之前）：<br>`// writeRateLimited 写限流拒绝。`<br>`func writeRateLimited(w http.ResponseWriter, retryAfter time.Duration) {`<br>`	// ⚠️ **状态码 / type / code / 文案都从表里取** —— 表是唯一真源,`<br>`	// 这里不许再写一份字面量(否则表改了、这里没改,两处就分叉了)。`<br>`	// ⚠️ **Retry-After 必须在写状态码之前设好** —— 头一旦写出就改不了了。` |
| 2 | 同上 | **没有**「为什么不能重排」的说明 | **新增一行**：<br>`// ⚠️ **Retry-After 必须在写状态码之前设好** —— 头一旦写出就改不了了。` |

**改后的完整函数（与 brief 的参考实现逐字一致）**：

```go
// writeRateLimited 写限流拒绝。
func writeRateLimited(w http.ResponseWriter, retryAfter time.Duration) {
	// ⚠️ **状态码 / type / code / 文案都从表里取** —— 表是唯一真源,
	// 这里不许再写一份字面量(否则表改了、这里没改,两处就分叉了)。
	// ⚠️ **Retry-After 必须在写状态码之前设好** —— 头一旦写出就改不了了。
	oc := outwardFor(catRateLimited)
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(retryAfter)))
	writeJSON(w, oc.status, ErrorResponse{
		Error: ErrorDetail{
			Message: oc.message,
			Type:    oc.kind,
			Code:    oc.code,
		},
	})
}
```

⚠️ **`oc := outwardFor(catRateLimited)` 那一行的位置没动**（仍在 `w.Header().Set` 之前），
**代码一行都没动** ⇒ `Header().Set` 仍在 `writeJSON` **之前** ⇒ 线上行为不变。

### 二、Minor 2 一并处理：`token.go` 那句「将要收进表」的注释已过时

**改前 → 改后（逐字对照）**：

| 位置 | 改前 | 改后 |
|---|---|---|
| `token.go` 第 18 行 | `// ⚠️ **P4-7（对外错误码定稿）要把这一组收进它的表** ⇒ 见方案的「交给下游的义务」。` | `// ⚠️ **P4-7（对外错误码定稿）已把这一组收进 `errors.go` 的表** —— 见 errors.go 的 outwardTable。` |

⚠️ **将来时（「要」）⇒ 现在时（「已」）** —— 因为 Task 1 的 `errors.go` **早就已经引用**了
`kindInvalidAPIKey` / `codeInvalidAPIKey`（`outwardTable` 的 `catInvalidToken` 那一行）。

### 三、明确：**值一个都没变**

本轮 **diff 只含注释行**。实测（`git diff --cached -U0` 过滤掉注释行与空行）：

```
$ git diff --cached -U0 | grep -E "^[+-]" | grep -vE "^(\+\+\+|---)" | grep -vE "^[+-]\s*//" | grep -vE "^[+-]$"
(none — 纯注释改动)
```

逐项复核（与 Task 3 那一轮的值**逐字相同**，一个字节都没改）：

| 项 | 值 | 本轮是否变 |
|---|---|---|
| `kindInvalidAPIKey` | `kindInvalidRequest`（= `"invalid_request_error"`） | ❌ 未变 |
| `codeInvalidAPIKey` | `"invalid_api_key"` | ❌ 未变 |
| `openai.go` 三处 `Type` | `kindInvalidRequest` | ❌ 未变（本轮根本没碰 `openai.go`） |
| `writeRateLimited` 状态码 | `oc.status` = 429 | ❌ 未变 |
| `writeRateLimited` `type` | `oc.kind` = `rate_limit_error` | ❌ 未变 |
| `writeRateLimited` `code` | `oc.code` = `rate_limit_exceeded` | ❌ 未变 |
| `writeRateLimited` 文案 | `oc.message` = 「请求过于频繁,请稍后再试」 | ❌ 未变 |
| `Retry-After` 秒数算法 | `retryAfterSeconds(d)`（`int(d.Seconds())` + 至少 1 秒） | ❌ 未变 |
| `waitFor` 的 1 小时上限 | `maxRetryAfterSeconds` = 3600 | ❌ 未变 |
| `Header().Set` 与 `writeJSON` 的先后 | Set 在前 | ❌ 未变（顺序不变） |

### 四、验收命令的真实输出

**索引版 gofmt（**输出必须为空**）**：

```bash
$ git add -- internal/gateway/limiter.go internal/gateway/token.go
$ for f in internal/gateway/limiter.go internal/gateway/token.go; do
>   git show ":$f" | gofmt -d
> done
=== internal/gateway/limiter.go (index) ===
(above must be empty)
=== internal/gateway/token.go (index) ===
(above must be empty)
```

两个文件**全部无输出**。

**`go build` / `go vet`**：

```bash
$ go build ./... && go vet ./...
BUILD_OK
VET_OK
```

均无输出，rc = 0。

**`go test ./... -count=1`（**剥掉 4 个 `OPENAI_*` 变量**）**：

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.543s
ok  	gptrgtry/internal/auth	0.233s
ok  	gptrgtry/internal/browserfp	0.675s
ok  	gptrgtry/internal/fingerprint	0.698s
ok  	gptrgtry/internal/gateway	0.355s
ok  	gptrgtry/internal/httpclient	0.768s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.409s
ok  	gptrgtry/internal/mailbox	1.377s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.611s
ok  	gptrgtry/internal/pool	4.509s
ok  	gptrgtry/internal/pool/authrefresh	0.193s
ok  	gptrgtry/internal/pool/errmap	0.580s
ok  	gptrgtry/internal/pool/imgquota	0.206s
ok  	gptrgtry/internal/pool/sqlite	2.878s
ok  	gptrgtry/internal/prooftoken	0.816s
ok  	gptrgtry/internal/proxy	0.236s
ok  	gptrgtry/internal/register	0.378s
ok  	gptrgtry/internal/sentinel	0.416s
ok  	gptrgtry/internal/so	0.650s
ok  	gptrgtry/internal/token	1.297s
ok  	gptrgtry/internal/totp	0.582s
ok  	gptrgtry/internal/turnstile	0.907s
ok  	gptrgtry/internal/usage	1.263s
ok  	gptrgtry/internal/util	0.739s
TEST_RC=0
```

**26 个包全 PASS，rc = 0。**

**提交**（显式 pathspec，**没有** `git add -A`）：

```bash
$ git add -- internal/gateway/limiter.go internal/gateway/token.go
$ git commit -m "docs(gateway): 补回 Retry-After 的不变量注释,并订正一处过时注释
...
Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
    internal/gateway/limiter.go internal/gateway/token.go
[worktree-feature+p2-imgapi-fingerprint-templates 25a0ff8] docs(gateway): 补回 Retry-After 的不变量注释,并订正一处过时注释
 2 files changed, 4 insertions(+), 4 deletions(-)
```

⚠️ **只动了 `limiter.go` 与 `token.go` 两个文件**（`openai.go` 本轮**没碰**）。
⚠️ **既有断言一条都没改** —— `*_test.go` 一个字没动。
⚠️ **不许动清单全部遵守**：`errors.go` / `images.go` / `server.go` / `whitelist.go` 未动；
`waitFor` 的 1 小时上限未动；`kindInvalidAPIKey` 与 `kindInvalidRequest` **未合并**；
`internal/imgapi|pool|usage/**` 未碰；无新依赖/新包。

### 五、顾虑

1. **上一轮顾虑 ① 已关闭** —— `token.go` 那句「要把这一组收进它的表」已改成现在时。
2. **评审 Minor 5 记录（不改）** —— `server.go` 里还有三处 `"invalid_request_error"` 字面量
   （`server.go:153` 405 「该端点只支持 POST」、`server.go:191` 400 「读请求体失败」、
   `server.go:201` 400 「请求不合法」）⇒ **本卡不许动**（方案 §3.7：鉴权 / 白名单 / 限流 /
   参数校验四道门不许动）⇒ **仅记录**，留给整分支评审统一处置。
   ⚠️ 提醒：这四处**不在** `outwardTable` 的管辖范围内（L1：路由层的 404 / 405 与
   「读请求体失败」的 400 不在表内）⇒ 将来若要收口，**需要先在方案里补决策**，
   不能直接往表里加行。
3. **注释的「位置」变了（不是「内容」变了）** —— 「从表里取」那两条注释从**函数体外的 doc 注释**
   移进了**函数体内**（与 brief 的参考实现逐字一致）。这是**纯注释**改动，
   `gofmt` 不重排注释 ⇒ diff 里表现为 4 删 4 增，且**增的全是注释行**。
4. **工作区行尾** —— 同上一轮：编辑工具把这三个文件写成 LF，索引仍是 LF（`core.autocrlf=true`
   ⇒ 提交时归一）⇒ `git diff` 只显示预期的那几行，索引版 gofmt 干净 ⇒ 无实际影响。

### 六、回传（给协调方）

- **状态**：**DONE**
- **commit SHA**：`25a0ff8`
- **测试摘要**：`go build` / `go vet` / `go test ./... -count=1`（剥掉 4 个 `OPENAI_*` 变量）全绿
  —— **26 个包全 PASS**；索引版 gofmt 两个文件全空；diff **纯注释、值一个都没变**。
- **顾虑**：① 上一轮顾虑 ①（过时注释）**已关闭**；
  ② 评审 Minor 5（`server.go` 里三处 `"invalid_request_error"` 字面量）**按 §3.7 不动，仅记录**
  —— 将来要收口得先在方案里补决策（那几处本就不在 `outwardTable` 管辖内）；
  ③ 「从表里取」那两条注释的**位置**从函数体外移进了函数体（纯注释，与 brief 逐字一致）；
  ④ 工作区行尾 LF / 索引 LF（无实际影响）。
