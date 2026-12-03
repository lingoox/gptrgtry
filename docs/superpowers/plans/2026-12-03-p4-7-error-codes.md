# P4-7 对外错误码映射 · 技术方案

**Goal**：把网关的**内部失败类别**映射成**一张**对外错误码表（HTTP 状态码 + OpenAI 形状的 `error.type` + 机器可读 `code`），并把「生图链路」上的失败全部接上去。

**Architecture**：新增 `internal/gateway/errors.go` —— 一张 `outwardTable`（内部类别 → 对外错误码）+ 上游错误分类 `classifyUpstream` + 写出函数 `writeOutward`。`images.go` 的上游失败点不再自己写状态码，而是**查表**；`server.go` 把 `gatewayError` 里的 `code` 与 `Retry-After` 一起写出去。

**Tech Stack**：Go 1.25 · `net/http` · 既有 `internal/imgapi`（上游错误分类：`ErrQuotaExhausted` / `ErrContentPolicy` 等 sentinel）与 `internal/pool/errmap`（池的触发）。

> **给 agentic worker**：本方案由 `superpowers:subagent-driven-development` 按 Task 逐个派发。
> 卡片：`docs/orchestration/tasks/P4-7.md`（本方案已**逐字内联**进该卡的「执行细则」）。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。**账号 id 可以进，邮箱不行。**
- **测试不许继承 `OPENAI_*` 环境变量** —— 否则 `go test` 会真的去 `auth.openai.com` 换 token，把运营的号轮换掉。跑测试前先剥掉这些变量。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **提交用显式 pathspec，绝不 `git add -A`。** 提交信息末尾加 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。
- ⚠️ **索引版 gofmt**：工作区是 CRLF ⇒ 只能用 `git show :<file> | gofmt -d` 验格式（**输出必须为空**）。

---

## 一、背景与范围

### 1.1 现在的问题

网关现在的对外错误码是**散在各个文件里的字面量**：

| 位置 | 现状 |
|---|---|
| `internal/gateway/images.go` | 上游任何失败 ⇒ 一律 **502** / `upstream_error` |
| `internal/gateway/token.go` | 令牌不对 ⇒ **401** / `invalid_request_error` / `invalid_api_key` |
| `internal/gateway/whitelist.go` | 白名单拒绝 ⇒ **403** / `ip_not_allowed` |
| `internal/gateway/limiter.go` | 网关限流 ⇒ **429** / `rate_limit_error` / `rate_limit_exceeded` |
| `internal/gateway/openai.go` | 参数不合法 ⇒ **400** / `invalid_request_error`（写的是字面量） |
| `internal/gateway/server.go` | 池里没号 ⇒ **503**；网关内部 ⇒ **500** |

⚠️ **最要紧的一条**：上游的「内容策略拒绝」与「额度用尽」在 ChatGPT 上是 **HTTP 200 + 正文里的拒绝文案**
（`internal/imgapi` 的 `classifyText` 已经把它们翻译成 `ErrContentPolicy` / `ErrQuotaExhausted` 两个 sentinel）。
⇒ 网关现在把它们**一律当成 502「上游坏了」**回给调用方 ⇒ **调用方以为是自己或网关的锅，其实是自己的提示词被拒 / 账号额度用完了**。

### 1.2 本卡要做什么

**一张表**（`internal/gateway/errors.go` 的 `outwardTable`）：内部失败类别 → (HTTP 状态码, `error.type`, 机器可读 `code`, 默认文案)。

本卡把**生图链路**上的失败全部接上去：

| 内部类别 | HTTP | `error.type` | `code` | 说明 |
|---|---|---|---|---|
| 参数不合法 | 400 | `invalid_request_error` | （空 ⇒ null） | 调用方的锅 |
| 令牌无效 | 401 | `invalid_request_error` | `invalid_api_key` | 调用方的锅 |
| 白名单拒绝 | 403 | `ip_not_allowed` | `ip_not_allowed` | 调用方的锅 |
| 网关限流 | 429 | `rate_limit_error` | `rate_limit_exceeded` | 调用方的锅 |
| **策略拒绝** | **400** | `invalid_request_error` | `content_policy_rejected` | **调用方的锅（提示词本身会被拒）** |
| **额度耗尽** | **429** | `rate_limit_error` | `upstream_quota_exhausted` | **等额度重置就能再来** |
| 上游故障 | 502 | `upstream_error` | （空 ⇒ null） | 上游的锅 |
| 池里没号 | 503 | `no_account_available` | （空 ⇒ null） | 网关的锅 |
| 网关内部错误 | 500 | `internal_error` | （空 ⇒ null） | 网关的锅 |

### 1.3 本卡**不**做什么（明确排除）

- **路由层的 404 / 405** 与「读请求体失败」的 400：**不在表内** —— 它们不是「生图失败」。
- **不改上游协议**：分类仍然由 `internal/imgapi` 做（`classifyText` / `kindForStatus`），本卡只做「上游错误 ⇒ 对外错误码」的翻译。
- **不改账号池的状态机**：换号 / 冷却 / 续期 / 打标签仍是 `internal/pool/errmap` + `internal/pool` 的事。
- **不改用量表的口径**（除了措辞订正，见 §二 L14）。

---

## 二、决策

### L1 · 本表管的是「生图请求」这条链路

- 表里**只有**生图链路的失败；路由层的 404 / 405 不在表内。
- ⚠️ 理由：那张表是「**生图**失败怎么对外说」的清单，不是 HTTP 路由的错误码总表。混进来会让人以为「每个对外错误都必须在这张表里」。

### L2 · 表是**唯一真源**，不许各写一份

- 内部失败类别 → 对外错误码的映射，**只写在 `outwardTable` 一处**。
- ⚠️ 现有代码里已经有一批「对外类别」常量（`kindUpstreamError` / `kindNoAccount` / `kindInternalError` / `kindInvalidAPIKey` / `kindIPNotAllowed` / `kindRateLimited`）⇒ **表里引用这些常量，不另写字面量** ⇒ 表与实现**结构上一致**，不会各定一套。

### L3 · 表的**键是内部类别**，不是状态码

- 状态码是**结果**，类别才是**判定依据**。
- ⚠️ 同一个状态码会来自不同类别：**400** = 参数不合法 / 策略拒绝；**429** = 网关限流 / 上游额度耗尽。
  ⇒ 用状态码当键 ⇒ 这两行会互相覆盖。

### L4 · 状态码口径（拍板）

| 情形 | HTTP | 理由 |
|---|---|---|
| 策略拒绝 | **400** | 调用方的锅（提示词本身会被拒）—— 与 OpenAI 的 moderation 拒绝一致 |
| 上游额度耗尽 | **429** | 等额度重置就能再来（可重试） |
| 上游其它故障 | **502** | 上游的锅（401 / 403 / 429 / 5xx / 网络错） |
| 白名单拒绝 | **403** | 调用方的锅（P4-4 既有） |
| 令牌无效 | **401** | 调用方的锅（P4-5 既有） |
| 网关限流 | **429** | 调用方的锅（P4-3 既有） |
| 池里没号 | **503** | 网关的锅（等一会儿再来） |
| 请求不合法 | **400** | 调用方的锅（P4-1 既有） |
| 网关内部错误 | **500** | 网关的锅（P4-1 既有） |

### L5 · `error.type` 沿用 OpenAI 的形状；「参数不合法」与「令牌无效」**同值**

- OpenAI 把「参数不合法」(400) 与「令牌不对」(401) 都归到 `invalid_request_error` ⇒ 本卡照抄。
- ⚠️ **不许合并成一个常量** —— 它们的**状态码不同**（400 vs 401），表的行也不同。
  ⇒ 新增 `kindInvalidRequest = "invalid_request_error"`，把既有的 `kindInvalidAPIKey` 改成
  `kindInvalidAPIKey = kindInvalidRequest`（**值不变**，只是把「同值」这件事写进代码）。

### L6 · 用量表的 `ErrorKind` = **对外的 `error.type`**

- P4-6 的义务（其方案 §七）：「P4-7 定稿时要跟本卡的 `ErrorKind` 口径对齐（同一张对外错误码表，别各定一套）」。
- ⇒ `usage.Event.ErrorKind` 记的就是本表里的 `kind`。
- ⇒ P4-6 的一条既有断言要跟着改（额度耗尽的 `ErrorKind` 从 `upstream_error` 变成 `rate_limit_error`）。

### L7 · 用量表里**五种会记到的失败**的 `type` 互不相同 ⇒ 不会歧义

| 会记到的失败 | `ErrorKind` |
|---|---|
| 上游故障 | `upstream_error` |
| 策略拒绝 | `invalid_request_error` |
| 额度耗尽 | `rate_limit_error` |
| 池里没号 | `no_account_available` |
| 网关内部错误 | `internal_error` |

- ⚠️ 参数不合法也是 `invalid_request_error`，但它**根本不会被记**（没进生图链路）⇒ 表里不会出现歧义。

### L8 · 策略拒绝与额度耗尽用**固定文案**，不回显上游原文

- 上游正文里可能带**提示词片段** ⇒ 不该原样回给调用方（与 L21 同源）。
- ⇒ 这两行的 `message` 写死在表里：「请求被内容策略拒绝」/「上游账号额度已用尽」。

### L9 · 上游其它故障沿用 P4-1 的**上游脱敏正文**

- `upstreamMessage(err)` 给的是 `imgapi.Error.Message`（已脱敏 + 已截断）⇒ 沿用。
- ⚠️ 这一行的 `message` 在表里是**空串** ⇒ 由调用点填（「文案逐次不同」）。

### L10 · 额度耗尽 ⇒ 对外 429 **并带 `Retry-After`**

- 上游说了「额度几小时后重置」⇒ `imgapi.Error.ResetAt` ⇒ 告诉调用方多久后再来。
- ⚠️ **重置时刻不知道 ⇒ 不带这个头** —— 给一个猜出来的数字比不给更坏（调用方会照着那个时间再来一次，又撞上同一堵墙）。
- ⚠️ **上限 1 小时**（复用 `limiter.go` 已有的 `maxRetryAfterSeconds = 3600`）—— 免得写出个几十天的等待时间。

### L11 · 上游的 401 / 403 / 429 一律对外 **502**

- 上游的 401 是**账号**的 token 失效、403 是**账号**被封、429 是**账号**被限流 ⇒ 甩给调用方 401/403/429 是误导。
- ⇒ 这三类与 5xx / 网络错一样，都是「上游故障」⇒ 502。

### L12 · 池里没号 ⇒ 503；**重试期间**池空 ⇒ 保留上一次的上游失败

- 既有行为（P4-1），本卡不改。
- ⚠️ 唯一的变化：上一次失败若是「额度耗尽」，保留下来就是 **429** 而不是 502 ⇒ 与 L4 一致。

### L13 · 重试语义不变

- **策略拒绝不换号**（账号无罪，提示词本身还是会被拒）—— P4-1 既有。
- **额度耗尽换号**（别的号可能还有额度）—— P4-1 既有。

### L14 · 用量的记不记，判据是「**有没有进生图链路**」，不是状态码

- ⚠️ **策略拒绝（400）与额度耗尽（429）都要记** —— 它们真的领了号、打了上游。
- ⚠️ **参数不合法（400）、令牌无效（401）、白名单拒绝（403）、网关限流（429）都不记** —— 没进生图链路。
- ⇒ **订正 P4-6 方案 §二 L10 的措辞**（原文按状态码判，与实现不符；**实现不用改**，它是按路径过滤的）。
- ⚠️ 同样 400 / 429，判据不同 ⇒ 措辞里必须写清楚。

### L15 · 本卡**不改** P4-6 的实现

- P4-6 的实现是**按路径**过滤的（只有 `generateAll` 之后的失败才 `recordUsage`）⇒ 与 L14 的新措辞**天然一致**。
- ⇒ 只改**一条断言**（`usage_test.go` 里的 `ErrorKind` 与状态码）。

### L16 · `code` 与 `type` 分开

- `type` 是大类、`code` 是子类（OpenAI 就是这个形状：`type=invalid_request_error` + `code=moderation_blocked`）。
- ⇒ 本卡新增两个 `code`：`content_policy_rejected`、`upstream_quota_exhausted`。
- ⚠️ `code` 为空 ⇒ 对外是 **`null`**（不是空串）。

### L17 · 500 有两条不同的文案 ⇒ 表给默认文案，调用点可覆盖

- 取号失败 / 兜底 ⇒ 「网关内部错误」；建客户端失败 ⇒ 「生图客户端构造失败」（P4-1 既有文案，更有诊断价值）。
- ⇒ 表的 `message` 是**默认文案**，调用点可以覆盖。

### L18 · `Retry-After` 的秒数换算**只有一份实现**

- `limiter.go` 现在自己算（`int(d.Seconds())`，小于 1 秒时抬到 1）⇒ 本卡把它提到 `errors.go` 的 `retryAfterSeconds` 里，两处共用。

### L19 · `classifyUpstream` 的**判定顺序无关**

- 用的是 `errors.Is`，一个错误只可能命中一个 sentinel ⇒ 谁在前谁在后都一样。
- ⚠️ 这与 `internal/imgapi` 的 `classifyText` **不同** —— 那边是按**关键词猜**正文（笼统文案会把额度耗尽误判成策略拒绝）⇒ 那边顺序不能反。
- ⇒ **不设「顺序反了」的变异**（那是假红）。

### L20 · 零值类别必须兜底成 500

- `failureCategory` 的零值是 `catUnknown`（不是 `catBadRequest`）⇒ 未初始化的类别**不许静默变成 400**。
- ⇒ `outwardFor` 对未知类别返回 500 / `internal_error`。

---

### L21 · 日志里也不回显原始错误，只记错误**类型**

- 池 / sqlite 的错误文本**本卡判不了**是否带凭据 ⇒ **无法证伪就不放行** ⇒
  日志里只记 `类型=%T`，**不记原始错误文本**。
- 账号 **id** 可以进日志；**邮箱 / token / cookie / 代理口令不行**。
- 与 L8 / L9 同源：**未经证伪的外部文本一律不回显**（上游正文、池的报错都一样）。

---

## 三、参考实现

⚠️ **代码块是「逐字参考」** —— 贴进文件时**块末尾不要多出空行**（`gofmt -d` 必须为空；多一个空行就会非空）。
⚠️ **本节的每一段都已在「仓库外副本」上实跑过**（见文末「协调方订正与验证记录」）。

### 3.1 新建 `internal/gateway/errors.go`（全文）

```go
package gateway

import (
	"errors"
	"net/http"
	"time"

	"gptrgtry/internal/imgapi"
)

// ─── 对外错误码表 ───────────────────────────────────────────────────────
//
// ⚠️ **本表是全卡唯一的一份对外错误码口径** ——
// 内部失败类别 → (HTTP 状态码, error.type, 机器可读码, 默认文案)。
//
// ⚠️ **键是「内部失败类别」,不是状态码** —— 状态码是**结果**,类别才是**判定依据**。
// 同一个状态码可能来自不同类别:400 = 参数不合法 / 策略拒绝;
// 429 = 网关限流 / 上游额度耗尽。
//
// ⚠️ **表管的是「生图请求」这条链路** —— 路由层的 404 / 405 与
// 「读请求体失败」的 400 不在表内(它们不是「生图失败」)。
//
// ⚠️ **文案不是一律固定的** —— message 是这一行的**默认**文案;
// 参数不合法与上游故障这两行的文案**逐次不同**,由调用点给。

// failureCategory 是内部的失败类别 —— 对外错误码表的**键**。
type failureCategory int

const (
	// catUnknown 是零值 —— 未初始化的类别不许静默变成 400,
	// 兜底成 500(见 outwardFor)。
	catUnknown failureCategory = iota
	// catBadRequest 是「请求本身不合法」(prompt 空 / n 越界 / 格式错)。
	catBadRequest
	// catInvalidToken 是「访问令牌缺失或不对」。
	catInvalidToken
	// catNotAllowed 是「来源不在白名单内」。
	catNotAllowed
	// catRateLimited 是「网关限流拒绝了这次请求」。
	catRateLimited
	// catPolicyRejected 是「上游按内容策略拒绝了这次生成」。
	catPolicyRejected
	// catQuotaExhausted 是「可用账号的生图额度都用完了」。
	catQuotaExhausted
	// catUpstreamFailure 是「上游出了别的问题」(401 / 403 / 429 / 5xx / 网络错)。
	catUpstreamFailure
	// catNoAccount 是「池里没有可领的账号」。
	catNoAccount
	// catInternal 是「网关自己的问题」(取号失败 / 建客户端失败等)。
	catInternal
)

// kindInvalidRequest 是 OpenAI 的「请求不合法」类别。
//
// ⚠️ **与 kindInvalidAPIKey 同值** —— OpenAI 把「参数不合法」(400)与
// 「令牌无效」(401)都归到 invalid_request_error;
// 但**状态码不同** ⇒ 不许合并成一个常量(L5)。
const kindInvalidRequest = "invalid_request_error"

// 对外的机器可读码(错误体 code 字段)。
//
// ⚠️ **与 error.type 分开** —— type 是大类,code 是子类
// (OpenAI 就是这个形状:type=invalid_request_error + code=moderation_blocked)。
const (
	// codeContentPolicyRejected 是「内容策略拒绝」的机器可读码。
	codeContentPolicyRejected = "content_policy_rejected"
	// codeUpstreamQuotaExhausted 是「上游额度耗尽」的机器可读码。
	codeUpstreamQuotaExhausted = "upstream_quota_exhausted"
)

// outwardCode 是对外的一行错误码。
type outwardCode struct {
	// status 是对外的 HTTP 状态码。
	status int
	// kind 是 OpenAI 形状的 error.type。
	kind string
	// code 是机器可读码;空串 ⇒ 对外是 null(不是空串)。
	code string
	// message 是给调用方的**默认**文案。
	message string
}

// outwardTable 是**全卡唯一**的对外错误码表。
//
// ⚠️ 表里引用的 type 常量就是既有写出点用的那一批
// (kindInvalidAPIKey / kindIPNotAllowed / kindRateLimited)
// ⇒ 表与实现**结构上一致**,不会各定一套(L2)。
var outwardTable = map[failureCategory]outwardCode{
	// ⚠️ 400 = 请求的锅;文案逐次不同(P4-1 的 BadRequest.Message)⇒ message 只是兜底。
	catBadRequest: {
		status:  http.StatusBadRequest,
		kind:    kindInvalidRequest,
		code:    "",
		message: "请求不合法",
	},
	// ⚠️ 401 = 令牌不对。**type 与 400 那行相同** ——
	// OpenAI 就是这样(invalid_request_error 同时覆盖「参数不对」与「令牌不对」)
	// ⇒ 不许合并成一个常量(状态码不同,表的行也不同)(L5)。
	catInvalidToken: {
		status:  http.StatusUnauthorized,
		kind:    kindInvalidAPIKey,
		code:    codeInvalidAPIKey,
		message: "访问令牌无效",
	},
	catNotAllowed: {
		status:  http.StatusForbidden,
		kind:    kindIPNotAllowed,
		code:    codeIPNotAllowed,
		message: "来源不在白名单内",
	},
	catRateLimited: {
		status:  http.StatusTooManyRequests,
		kind:    kindRateLimited,
		code:    codeRateLimited,
		message: "请求过于频繁,请稍后再试",
	},
	// ⚠️ **策略拒绝 = 400** —— 调用方的锅(提示词本身会被拒),
	// 换号重试只是白烧额度(P4-1 的既有行为)。
	catPolicyRejected: {
		status:  http.StatusBadRequest,
		kind:    kindInvalidRequest,
		code:    codeContentPolicyRejected,
		message: "请求被内容策略拒绝",
	},
	// ⚠️ **额度耗尽 = 429** —— 等额度重置就能再来(可重试)。
	catQuotaExhausted: {
		status:  http.StatusTooManyRequests,
		kind:    kindRateLimited,
		code:    codeUpstreamQuotaExhausted,
		message: "上游账号额度已用尽",
	},
	// ⚠️ 上游其它故障 = 502 —— 上游的锅。
	// 文案逐次不同(上游的脱敏正文)⇒ 由调用点给。
	catUpstreamFailure: {
		status:  http.StatusBadGateway,
		kind:    kindUpstreamError,
		code:    "",
		message: "",
	},
	// ⚠️ 503 = 池里没号(等一会儿再来),不是 502(上游坏了)。
	catNoAccount: {
		status:  http.StatusServiceUnavailable,
		kind:    kindNoAccount,
		code:    "",
		message: "当前没有可用的账号",
	},
	// ⚠️ 500 = 网关自己的问题(上游根本没被访问)。
	catInternal: {
		status:  http.StatusInternalServerError,
		kind:    kindInternalError,
		code:    "",
		message: "网关内部错误",
	},
}

// outwardFor 取某个内部失败类别的对外错误码。
//
// ⚠️ **未知类别 ⇒ 兜底成 500/internal_error** —— 不许返回零值
// (零值 status = 0 ⇒ net/http 会写出「状态码非法」的响应)。
func outwardFor(cat failureCategory) outwardCode {
	if oc, ok := outwardTable[cat]; ok {
		return oc
	}
	return outwardTable[catInternal]
}

// classifyUpstream 把一个上游错误判成内部失败类别。
//
// ⚠️ **只认两条特例** —— 策略拒绝与额度耗尽;
// 其余(401 / 403 / 429 / 5xx / 网络错)一律 catUpstreamFailure(对外 502):
// 上游的 401/403 是**账号**的问题(token 失效 / 账号被封),
// 甩给调用方 401/403 是误导(L11)。
//
// ⚠️ **判定顺序无关** —— 用的是 errors.Is,一个错误只可能命中一个 sentinel
// ⇒ 不像 internal/imgapi 的文案判定那样有先后问题(那边是按关键词猜,
// 笼统文案会把额度耗尽误判成策略拒绝)(L19)。
func classifyUpstream(err error) failureCategory {
	switch {
	case errors.Is(err, imgapi.ErrQuotaExhausted):
		return catQuotaExhausted
	case errors.Is(err, imgapi.ErrContentPolicy):
		return catPolicyRejected
	default:
		return catUpstreamFailure
	}
}

// upstreamRetryAfter 算出「上游额度还有多久重置」。
//
// ⚠️ **重置时刻不知道 ⇒ 0(不给这个头)** —— 给一个猜出来的数字比不给更坏
// (调用方会照着那个时间再来一次,又撞上同一堵墙)。
//
// ⚠️ **上限 maxRetryAfterSeconds(1 小时)** —— 免得写出个几十天的等待时间。
func upstreamRetryAfter(err error, now time.Time) time.Duration {
	var e *imgapi.Error
	if !errors.As(err, &e) || e.ResetAt.IsZero() {
		return 0
	}
	d := e.ResetAt.Sub(now)
	if d <= 0 {
		return 0
	}
	if d > maxRetryAfterSeconds*time.Second {
		return maxRetryAfterSeconds * time.Second
	}
	return d
}

// retryAfterSeconds 把时长换算成 Retry-After 头的秒数。
//
// ⚠️ **至少 1 秒** —— 0 秒的 Retry-After 等于「现在就来」,没有意义。
func retryAfterSeconds(d time.Duration) int {
	secs := int(d.Seconds())
	if secs < 1 {
		secs = 1
	}
	return secs
}

// writeOutward 写一行对外错误码。
//
// ⚠️ **code 为空 ⇒ 对外是 null**(不是空串)—— OpenAI 的形状。
func writeOutward(w http.ResponseWriter, oc outwardCode) {
	var code any
	if oc.code != "" {
		code = oc.code
	}
	writeJSON(w, oc.status, ErrorResponse{
		Error: ErrorDetail{
			Message: oc.message,
			Type:    oc.kind,
			Code:    code,
		},
	})
}
```

### 3.2 改 `internal/gateway/images.go`（六处）

**① `gatewayError` 结构体 + import**：加 `code` 与 `retryAfter` 两个字段；import 变成：

```go
import (
	"context"
	"errors"
	"time"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/errmap"
)
```

⚠️ **`net/http` 要删掉** —— 状态码全部改成查表（`oc.status`）⇒ `images.go` 里不再有 `http.` 的引用。
⚠️ `"time"` 要补上（`gatewayError.retryAfter` 是 `time.Duration`）。

```go
// gatewayError 是网关内部的一次失败 —— 带上**对外的**状态码与文案。
//
// ⚠️ **cause 只进日志,绝不进错误文本** —— 上游原文可能带 token / cookie / 代理口令。
type gatewayError struct {
	// status 是对外的 HTTP 状态码。
	status int
	// kind 是 OpenAI 形状的 error.type。
	kind string
	// code 是机器可读码;空串 ⇒ 对外是 null。
	//
	// ⚠️ **与 kind 分开** —— type 是大类,code 是子类(P4-7 的表)。
	code string
	// message 是给调用方的安全文案。
	message string
	// retryable 表示这次失败**换号重试**有没有意义。
	//
	// ⚠️ **只有上游失败才可重试** —— 池里没号(503)与建客户端失败(500)
	// 都是网关侧的问题,重试只会白烧额度。
	retryable bool
	// retryAfter 是给调用方的「多久以后再试」;零值 ⇒ 不带 Retry-After 头。
	//
	// ⚠️ **只有额度耗尽有** —— 上游说了「额度几小时后重置」才知道。
	retryAfter time.Duration
	// cat 是**内部的失败类别** —— 与对外的 kind **分开**。
	//
	// ⚠️ **内部判定不许拿对外的 kind 字符串比** —— kind 是线上协议的一部分,
	// 拿它做内部控制会跟表里那一行**隐式耦合**:表改了、这里没改,就静默失效。
	cat failureCategory
	// cause 是原始错误 —— **只进日志**。
	cause error
}
```

**② 取号失败（池里没号 ⇒ 503）**：

```go
		if errors.Is(err, pool.ErrNoAvailableAccount) {
			// ⚠️ 503 = 「等一会儿再来」(池里没号了),**不是** 502(上游坏了)。
			oc := outwardFor(catNoAccount)
			return imgapi.Image{}, &gatewayError{
				status:  oc.status,
				kind:    oc.kind,
				code:    oc.code,
				message: oc.message,
				cat:     catNoAccount,
				cause:   err,
			}
		}
```

**③ 取号失败（其它错 ⇒ 500）**：

```go
		// ⚠️ **L21:日志里也不回显原始错误** ⇒ 只记错误**类型**
		// (池/sqlite 的错误文本是否带凭据**本卡判不了**,无法证伪就不放行)。
		s.logf("取号失败: 类型=%T", err)
		oc := outwardFor(catInternal)
		return imgapi.Image{}, &gatewayError{
			status:  oc.status,
			kind:    oc.kind,
			code:    oc.code,
			message: oc.message,
			cause:   err,
		}
```

**④ 建客户端失败（⇒ 500，文案更具体）**：

```go
		// ⚠️ **L12:「网关内部错误(建客户端失败等)」⇒ 500**,不是 502 ——
		// 上游**根本没被访问**,502(「上游坏了」)是误导。
		// ⚠️ 错误文本**不回显原始错误**(可能带代理口令)⇒ 只给固定文案。
		s.logf("生图客户端构造失败: id=%d 类型=%T", lease.Account.ID, err)
		oc := outwardFor(catInternal)
		// ⚠️ **文案覆盖** —— 这一类比「网关内部错误」更具体(调用方排查用得上)(L17)。
		oc.message = "生图客户端构造失败"
		return imgapi.Image{}, &gatewayError{
			status:  oc.status,
			kind:    oc.kind,
			code:    oc.code,
			message: oc.message,
			cause:   err,
		}
```

**⑤ 上游失败（⇒ 查表）**：

```go
	res, err := client.Generate(ctx, opts)
	if err != nil {
		// ⚠️ 上游错误 ⇒ 池的触发(换号/冷却/待续期/打标签)。
		trigger = pool.TriggerTransient
		params = pool.Params{Now: s.now()}
		if tr, p, ok := errmap.Map(err); ok {
			trigger = tr
			params = p
		}
		s.logf("生图失败: id=%d %s", lease.Account.ID, failureSummary(err))
		// ⚠️ **对外错误码只从表里取**(P4-7)—— 不许在这里另写一份映射。
		cat := classifyUpstream(err)
		oc := outwardFor(cat)
		// ⚠️ **上游其它故障时,文案用上游的脱敏正文**(P4-1 的既有行为);
		// 策略拒绝与额度耗尽用**表里的固定文案**(L8)——
		// 上游正文可能把提示词片段带回来,不该原样回给调用方。
		if oc.message == "" {
			oc.message = upstreamMessage(err)
		}
		// ⚠️ **Retry-After 只给额度耗尽** —— 上游说了「额度几小时后重置」才知道。
		var retryAfter time.Duration
		if cat == catQuotaExhausted {
			retryAfter = upstreamRetryAfter(err, s.now())
		}
		return imgapi.Image{}, &gatewayError{
			status:     oc.status,
			kind:       oc.kind,
			code:       oc.code,
			message:    oc.message,
			retryAfter: retryAfter,
			// ⚠️ **策略拒绝不重试**(规格 §5.1:「不换号」,账号无罪)——
			// 换号重试只会白烧额度,提示词本身还是会被拒。
			retryable: cat != catPolicyRejected,
			cause:     err,
		}
	}
```

**⑥ 上游说成功却没给图（⇒ 502）** 与 **⑦ 重试兜底（⇒ 500）**：

```go
	if res == nil || len(res.Images) == 0 {
		// ⚠️ 上游说成功了却没给图(或给了个 nil)⇒ 算系统级失败(换号),不是调用方的锅。
		trigger = pool.TriggerTransient
		oc := outwardFor(catUpstreamFailure)
		oc.message = "上游没有返回图片"
		return imgapi.Image{}, &gatewayError{
			status:    oc.status,
			kind:      oc.kind,
			code:      oc.code,
			message:   oc.message,
			retryable: true,
		}
	}
```

```go
	if last == nil {
		// ⚠️ 理论上到不了(limit >= 1)⇒ 兜底成 500,别把 nil 交出去。
		oc := outwardFor(catInternal)
		return imgapi.Image{}, &gatewayError{
			status:  oc.status,
			kind:    oc.kind,
			code:    oc.code,
			message: oc.message,
		}
	}
```

⚠️ **改** `generateWithRetry` 里那句判定 —— 从「拿对外的 `kind` 字符串比」改成「拿内部类别比」：

```go
		if last != nil && ge.cat == catNoAccount {
			return imgapi.Image{}, last
		}
```

⚠️ **行为完全不变**（池空那处已经把 `cat: catNoAccount` 标上了）——
但**不再与表里那一行的 kind 值隐式耦合**：将来表里 `catNoAccount` 的 kind 改了，这句也不会静默失效。
（评审 I-2：原写法 `ge.kind == kindNoAccount` 是拿**线上协议字符串**做**内部控制**。）

### 3.3 改 `internal/gateway/server.go`（两处 + 一个 import）

**① import 补 `"strconv"`**（`"context" / "errors" / "fmt" / "io" / "log" / "net/http" / "time"` 之后加 `"strconv"`）。

**② `handleImages` 的失败分支**：把 `images, err := s.generateAll(ctx, req)` 那一行**到** `if err != nil { … }` 的收尾整块，换成下面这段（**含** `images, err := …` 那一行与它的 `if`）：

```go
	images, err := s.generateAll(ctx, req)
	if err != nil {
		var ge *gatewayError
		if errors.As(err, &ge) {
			// ⚠️ **Retry-After 必须在写响应头之前设** —— 头一旦写出去就改不了。
			if ge.retryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(ge.retryAfter)))
			}
			// ⚠️ **对外错误码来自 P4-7 的表** —— 状态码、type、code 三件一起写出去。
			writeOutward(w, outwardCode{
				status:  ge.status,
				kind:    ge.kind,
				code:    ge.code,
				message: ge.message,
			})
			// ⚠️ **失败也要记** —— 失败数是分母的一部分,
			// 只记成功会让「成功率」恒等于 100%(L3)。
			s.recordUsage(ctx, r, 0, false, ge.kind)
			return
		}
		// ⚠️ **不是 gatewayError ⇒ 网关自己的错** —— 同样走表(500/internal_error)。
		writeOutward(w, outwardFor(catInternal))
		s.recordUsage(ctx, r, 0, false, kindInternalError)
		return
	}
```

⚠️ `writeOutward(w, outwardFor(catInternal))` 与原来的 `writeError(w, 500, kindInternalError, "网关内部错误")`
**线上完全一致**（`writeError` 本来就不带 `code` ⇒ `null`）✔。

### 3.4 改 `internal/gateway/token.go`（一处）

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

⚠️ **值不变** ⇒ `token_test.go` 的既有断言不动。

⚠️ **顺手把 `token.go` 里那句过时的注释改成现在时** —— 它写的是
「P4-7（对外错误码定稿）**要**把这一组收进它的表」，但 Task 1 的 `errors.go`
**早就引用**了这两个常量 ⇒ 将来时留在代码里会误导读者。改成「**已**收进 `errors.go` 的表」。
（**只改注释**，不改任何值。）

### 3.5 改 `internal/gateway/openai.go`（三处字面量 → 常量）

- `badRequest()` 里的 `Type: "invalid_request_error"` ⇒ `Type: kindInvalidRequest`；
- `Validate()` 里两处 `Type: "invalid_request_error"` ⇒ `Type: kindInvalidRequest`；
- ⚠️ `BadRequest.Type` 的**默认值**不变（仍是 `invalid_request_error`）⇒ 线上行为不变。

### 3.6 改 `internal/gateway/limiter.go`（一处）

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

⚠️ **行为完全不变**（秒数算法搬到了 `errors.go` 的 `retryAfterSeconds`，算法逐字相同；
状态码 / type / code / 文案四项与表里 `catRateLimited` 那行**逐字相同** ⇒ 线上响应体一模一样）。

### 3.7 **不许改**清单

- **不许**改 `internal/imgapi/**`（上游错误的分类是它的事）、**不许**改 `internal/pool/**`。
- **不许**改 `internal/usage/**`（P4-6 的实现不用动，见 L15）。
- **不许**改 `internal/gateway/usage.go`（用量埋点的出口）。
- **不许**改 `internal/gateway/whitelist.go`（它的 `kindIPNotAllowed` / `codeIPNotAllowed` 已经被表引用）。
- **不许**动 `internal/gateway/server.go` 的**鉴权 / 白名单 / 限流 / 参数校验**四道门 —— 本卡只改「生图链路」上的失败。

---

## 四、端到端链路

```
调用方
  │
  ├─ 路由不对 / 方法不对 ............. 404 / 405（**不在本表内**）
  ├─ 令牌不对 ....................... 401 invalid_request_error / invalid_api_key  ⇒ **不记用量**
  ├─ 白名单拒绝 ..................... 403 ip_not_allowed                       ⇒ **不记用量**
  ├─ 参数不合法 ..................... 400 invalid_request_error                ⇒ **不记用量**
  ├─ 网关限流 ....................... 429 rate_limit_error + Retry-After      ⇒ **不记用量**
  │
  └─ 生图链路（generateAll）
       ├─ 池里没号 ................... 503 no_account_available                ⇒ 记(失败,0 张)
       ├─ 建客户端失败 ............... 500 internal_error                      ⇒ 记(失败,0 张)
       ├─ 上游策略拒绝 ............... **400** invalid_request_error
       │                             + content_policy_rejected                ⇒ 记(失败,0 张)
       ├─ 上游额度耗尽 ............... **429** rate_limit_error
       │                             + upstream_quota_exhausted (+Retry-After) ⇒ 记(失败,0 张)
       └─ 上游其它故障 ............... 502 upstream_error                       ⇒ 记(失败,0 张)
```

⚠️ **记用量的判据是「有没有进生图链路」，不是状态码**（L14）——
策略拒绝（400）与额度耗尽（429）都**要记**；参数不合法（400）与网关限流（429）都**不记**。

---

## 五、用例表

### 5.1 `internal/gateway/errors_test.go`（Task 1 新建）

| 编号 | 用例 | 断言 |
|---|---|---|
| T47.1 | 表里每个类别都有行，且**没有多余的行** | 9 个类别逐个在表里；`len(outwardTable) == 9` |
| T47.2 | 参数不合法 ⇒ 400 | `status=400`、`type=invalid_request_error`、`code=""` |
| T47.3 | 令牌无效 ⇒ 401 | `status=401`、`type=invalid_request_error`、`code=invalid_api_key` |
| T47.4 | 白名单拒绝 ⇒ 403 | `status=403`、`type=ip_not_allowed`、`code=ip_not_allowed` |
| T47.5 | 网关限流 ⇒ 429 | `status=429`、`type=rate_limit_error`、`code=rate_limit_exceeded` |
| T47.6 | **策略拒绝 ⇒ 400** | `status=400`、`type=invalid_request_error`、`code=content_policy_rejected` |
| T47.7 | **额度耗尽 ⇒ 429** | `status=429`、`type=rate_limit_error`、`code=upstream_quota_exhausted` |
| T47.8 | 上游故障 ⇒ 502 | `status=502`、`type=upstream_error`、`code=""` |
| T47.9 | 池里没号 ⇒ 503 | `status=503`、`type=no_account_available`、`code=""` |
| T47.10 | 网关内部错误 ⇒ 500 | `status=500`、`type=internal_error`、`code=""` |
| T47.11 | `classifyUpstream` 认额度耗尽 | `ErrQuotaExhausted`（裸 sentinel 与 `*imgapi.Error` 两种形态）⇒ `catQuotaExhausted` |
| T47.12 | `classifyUpstream` 认策略拒绝 | `ErrContentPolicy`（两种形态）⇒ `catPolicyRejected` |
| T47.13 | `classifyUpstream` 其余一律上游故障 | 401 / 403 / 429 / 5xx / 网络错 / nil ⇒ `catUpstreamFailure` |
| T47.14 | 未知类别兜底成 500 | `outwardFor(catUnknown)` ⇒ `500` / `internal_error`（**不许 panic**） |
| T47.15 | `upstreamRetryAfter` | 已知重置时刻 ⇒ 差值；超 1 小时 ⇒ 截到 1 小时；未知 ⇒ 0；已过 ⇒ 0 |
| T47.29 | `writeOutward` 的**响应体形状** | 空 `code` ⇒ JSON 里是 **`null`**（不是空串）；非空 `code` ⇒ 原样写出；`status` / `type` / `message` 照写；**再挑一行 `status` / `type` 都与前两行不同的类别**（`catQuotaExhausted` ⇒ 429 / `rate_limit_error` / `upstream_quota_exhausted`）—— 用来钉死「`status` / `type` 是**照抄 `oc`**、不是写死的常量」 |
| T47.30 | `retryAfterSeconds` | 0 / 负数 / 不足 1 秒 ⇒ **至少 1 秒**；90 秒 ⇒ 90；**1.9 秒 ⇒ 1（截断，不是向上取整）** —— 与 P4-3 的既有行为逐字一致(L18) |

⚠️ T47.2~T47.10 的断言**写字面量**（`"invalid_request_error"` 而不是 `kindInvalidRequest`）——
断言要钉住**线上真实值**，不能跟着常量一起漂。

### 5.2 `internal/gateway/server_test.go`（Task 2 改 + 新增）

| 编号 | 用例 | 动作 | 断言 |
|---|---|---|---|
| T47.16 | 上游 401 ⇒ 502 | **改既有** `TestServerMapsUpstreamUnauthorized` | 仍 502（不变） |
| T47.17 | 上游 429（账号侧限流）⇒ 502 | **改既有** `TestServerMapsUpstreamRateLimited` | 仍 502（不变） |
| T47.18 | 上游 403 ⇒ 502 | **改既有** `TestServerMapsUpstreamForbidden` | 仍 502（不变） |
| T47.19 | **上游额度耗尽 ⇒ 429** | **改既有** `TestServerMapsUpstreamQuotaExhausted` | 502 → **429**；`type=rate_limit_error`；`code=upstream_quota_exhausted`；文案「上游账号额度已用尽」；trigger 仍 `TriggerQuotaExhausted` |
| T47.20 | **上游策略拒绝 ⇒ 400** | **改既有** `TestServerMapsUpstreamContentPolicy` | 502 → **400**；`type=invalid_request_error`；`code=content_policy_rejected`；文案「请求被内容策略拒绝」；trigger 仍 `TriggerContentPolicy` |
| T47.21 | 额度耗尽带 `ResetAt` ⇒ 带 `Retry-After` | 新增 | 响应头 `Retry-After: 90`（`fixedNow + 90s`） |
| T47.22 | 额度耗尽**没有** `ResetAt` ⇒ 不带 `Retry-After` | 新增 | 响应头为空 |
| T47.23 | 上游其它故障仍带**上游脱敏文案** | 新增 | 502 的文案 = 上游那条 `Message`（`"上游说凭据无效"` 之类） |
| T47.28 | **端到端那条**的策略拒绝 | **改既有** `TestServerEndToEndWithRealPool` 里的「策略拒绝 ⇒ 账号无罪,回 fresh」那一步 | 502 → **400**；账号状态仍 `fresh`、`used_count` 仍 1（**不变**） |

### 5.3 `internal/gateway/images_test.go`（Task 2 改）

| 编号 | 用例 | 动作 | 断言 |
|---|---|---|---|
| T47.24 | **策略拒绝不换号**，且对外 400 | **改既有** `TestServerDoesNotRetryContentPolicyRejection` | 502 → **400**；`client.calls == 1`（不变）；trigger 仍 `TriggerContentPolicy` |
| T47.25 | **额度耗尽换号重试** | 新增 | 3 次尝试都额度耗尽 ⇒ 对外 **429**；`client.calls == DefaultMaxAttempts`；**归还路径的 trigger 条数 == DefaultMaxAttempts**（不许 vacuous 通过：归还路径整个不发生，循环也白过） |
| T47.26 | 重试期间池空 ⇒ 保留上一次的上游失败 | **改既有**（`images_test.go` 的「502(不是 503)」那条） | 仍 502（不变） |

### 5.4 `internal/gateway/usage_test.go`（Task 2 改）

| 编号 | 用例 | 动作 | 断言 |
|---|---|---|---|
| T47.27 | **额度耗尽的 `ErrorKind`** | **改既有** `TestUsageRecordsFailure` | 状态码 502 → **429**；`ErrorKind` 从 `kindUpstreamError` → **`rate_limit_error`**（L6）；**fixture 换成 `*imgapi.Error{Kind: imgapi.ErrQuotaExhausted}`**（生产形态；裸 sentinel 会让池的 trigger 落成 `Transient` ⇒ 验不到池那一半） |

⚠️ **既有的 401 / 400 / 429 不记用量的用例（T46.14）不动** —— L14 的新口径与它一致。

---

## 六、变异自证

### 6.1 变异表

| 编号 | 变异名 | 锚点（改什么） | 期望红在 |
|---|---|---|---|
| P47-M1 | **表里策略拒绝写成 502** | `errors.go`: `catPolicyRejected: {` 下面的 `status:  http.StatusBadRequest,` ⇒ `http.StatusBadGateway,` | T47.6 / T47.20 |
| P47-M2 | **表里额度耗尽写成 502** | `errors.go`: `catQuotaExhausted: {` 下面的 `status:  http.StatusTooManyRequests,` ⇒ `http.StatusBadGateway,` | T47.7 / T47.19 |
| P47-M3 | **不认额度耗尽** | `errors.go`: `case errors.Is(err, imgapi.ErrQuotaExhausted):` **整块删掉** | T47.11 / T47.19 |
| P47-M4 | **不认策略拒绝** | `errors.go`: `case errors.Is(err, imgapi.ErrContentPolicy):` **整块删掉** | T47.12 / T47.20 |
| P47-M5 | **写错误体时丢掉 code** | `server.go`: `code:    ge.code,` ⇒ `code:    "",` | T47.19 / T47.20 |
| P47-M6 | **Retry-After 永远给 1 秒** | `server.go`: `strconv.Itoa(retryAfterSeconds(ge.retryAfter))` ⇒ `strconv.Itoa(retryAfterSeconds(0))` | T47.21 |
| P47-M7 | **额度耗尽也带上游文案** | `images.go`: `if oc.message == "" {` / `oc.message = upstreamMessage(err)` / `}` ⇒ 去掉 `if`,**无条件** `oc.message = upstreamMessage(err)` | T47.19 / T47.20（文案断言） |
| P47-M8 | **策略拒绝改成可重试** | `images.go`: `retryable: cat != catPolicyRejected,` ⇒ `retryable: true,` | T47.24（`client.calls == 1`） |
| P47-M9 | **额度耗尽不换号** | `images.go`: `retryable: cat != catPolicyRejected,` ⇒ `retryable: cat != catPolicyRejected && cat != catQuotaExhausted,` | T47.25（`client.calls == 3`） |
| P47-M10 | **未知类别不兜底** | `errors.go`: `func outwardFor` 里的 `return outwardTable[catInternal]` ⇒ `return outwardCode{}` | T47.14 |
| P47-M11 | **空 code 写成空串** | `errors.go`: `writeOutward` 里的 `var code any` + `if oc.code != "" { code = oc.code }` ⇒ `code := any(oc.code)` | T47.29 |
| P47-M12 | **Retry-After 秒数不保底** | `errors.go`: `retryAfterSeconds` 里的 `if secs < 1 { secs = 1 }` **整块删掉** | T47.30 |
| P47-M13 | **秒数改成四舍五入** | `errors.go`: `retryAfterSeconds` 里的 `int(d.Seconds())` ⇒ `int(d.Seconds() + 0.5)` | T47.30 |
| P47-M14 | **状态码写死** | `errors.go`: `writeOutward` 里的 `writeJSON(w, oc.status, …)` ⇒ `writeJSON(w, http.StatusBadRequest, …)` | T47.29 |
| P47-M15 | **type 写死** | `errors.go`: `writeOutward` 里的 `Type:    oc.kind,` ⇒ `Type:    kindInvalidRequest,` | T47.29 |
| P47-M16 | **池空判定改成别的类别** | `images.go`: `generateWithRetry` 里的 `ge.cat == catNoAccount` ⇒ `ge.cat == catUpstreamFailure` | T47.26 |

### 6.2 **故意不设**的变异（写清楚理由，别硬凑）

- ❌ **「`classifyUpstream` 判定顺序反了」** —— 本卡的判定用 `errors.Is`，一个错误只可能命中一个 sentinel
  ⇒ **顺序无关** ⇒ 这样的变异**不会变红** ⇒ 是**假红**，不设（L19）。
- ❌ **「`outwardFor` 不查表直接返回零值」** —— 与 P47-M10 等价，不重复设。
- ❌ **「`upstreamRetryAfter` 不封顶」** —— T47.15 的「超 1 小时」那条已经覆盖；
  再单设一条会与 P47-M6 的作用面重叠。

### 6.2b 已改写的变异（**假红 ⇒ 改写，不硬凑**）

| 编号 | 原写法 | 为什么是假红 | 改写后 |
|---|---|---|---|
| P47-M6 | 把 `server.go` 里 `if ge.retryAfter > 0 { … }` **整块删掉** | 删掉之后 `server.go` 的 `"strconv"` 变成**未使用的导入** ⇒ `go test` 直接 **`[build failed]`** ⇒ **编译失败 = 假红** | 改成「`retryAfterSeconds(ge.retryAfter)` ⇒ `retryAfterSeconds(0)`」⇒ 头变成 `"1"` ⇒ **断言失败**，红在 T47.21 |

⚠️ 这条是硬约束：**变异必须能真红，且不能是编译失败或 panic** —— 不满足就**改写**，不许硬来。

### 6.3 硬约束（**与前几卡同款**）

- 锚点命中数必须 **= 1**（用脚本数命中，≠ 1 就中止）。
- **不能是编译失败、不能是 panic** —— 那是**假红**，必须改写。
- 必须**红在表里写的那条用例上**。
- 做法：**仓库外副本**上改坏 ⇒ 跑测试 ⇒ 打印证据 ⇒ `md5sum` 比对还原 ⇒ 还原后必须全绿。
  **工作区全程不要放改坏的代码**，**不许用 `git checkout --` 还原**。

---

## 七、交给下游的义务

- **P4-6（usage 落库）** —— 本卡把 `usage.Event.ErrorKind` 的口径**定死**为「对外的 `error.type`」（L6），
  并订正其 §二 L10 的措辞（判据是「有没有进生图链路」，不是状态码，L14）。
  ⇒ P4-6 的 `usage_test.go` 里那条 `ErrorKind` 断言要跟着改（T47.27）。
- **P4-8（网关 `cmd/` 入口 + 管理面）** —— 对外错误码以本表为唯一口径；
  管理面若要展示「失败原因」，**按 `error.type` 分组**，不要按状态码分组
  （400 有两类、429 有两类）。
- **P5-1 / P5-2** —— 分布式存储与配置下发**不碰**这张表；表是**代码常量**，不是运行时配置。
- ⚠️ **不要在别处另写一份错误码映射** —— 要加新类别时**改这张表**，并在 §二 补一条决策。

---

## 八、Task 划分

### Task 1：`internal/gateway/errors.go` —— 对外错误码表 + 上游分类 + 单元用例

**文件**：

- Create: `internal/gateway/errors.go`（**逐字照抄 §三·3.1**）
- Create: `internal/gateway/errors_test.go`（用例 T47.1~T47.15）

**接口（下游 Task 2/3 依赖）**：

- `outwardFor(cat failureCategory) outwardCode`
- `classifyUpstream(err error) failureCategory`
- `upstreamRetryAfter(err error, now time.Time) time.Duration`
- `retryAfterSeconds(d time.Duration) int`
- `writeOutward(w http.ResponseWriter, oc outwardCode)`
- 常量 `kindInvalidRequest`、`codeContentPolicyRejected`、`codeUpstreamQuotaExhausted`

⚠️ **Task 1 不许改任何既有文件**（`kindInvalidRequest` 定义在 `errors.go` 里，
`kindInvalidAPIKey` 改成引用它是 **Task 3** 的事）。

**变异**：P47-M1 ~ P47-M4、P47-M10（五条）。

**修复轮 1（2026-12-03 13:4x）追加**：

- **用例**：T47.29（`writeOutward` 的响应体形状：空 `code` ⇒ JSON `null`）、T47.30（`retryAfterSeconds` 至少 1 秒）。
- **变异**：P47-M11、P47-M12（上面两条）⇒ 变异数从 5 条变 **7 条**。

**修复轮 2（2026-12-03 13:8x）追加**：

- **用例**：① T47.30 再钉一条 **1.9 秒 ⇒ 1**（**截断**，不是向上取整）；② T47.29 再加**第三个子用例**（`catQuotaExhausted` ⇒ 429 / `rate_limit_error` / `upstream_quota_exhausted`）—— 前两个子用例挑的类别 **status 与 type 都相同** ⇒ 把 `status` / `type` 写死成常量现有用例**照样绿** ⇒ 这一条专门钉「照抄 `oc`」。
- **变异**：P47-M13（秒数改成四舍五入）、P47-M14（状态码写死）、P47-M15（type 写死）⇒ 变异数从 7 条变 **10 条**。
- **理由**：实现者自报「取整方向没钉死」—— `int()` 改成 `math.Ceil` 或四舍五入，现有用例**不会红**，而 `Retry-After` 的秒数是**线上真实值**（L18：秒数换算只有一份实现、算法与 P4-3 逐字相同 ⇒ **截断**）。
- **理由**：评审 I-1 —— `writeOutward` 与 `retryAfterSeconds` 当时是**有实现、无直测**的
  「死代码」，L16 的 `code` 空 ⇒ `null` 这个**线上响应体形状**没有任何测试钉住。

### Task 2：生图链路接线 + 对外响应 + 既有断言同步

**文件**：

- Modify: `internal/gateway/images.go`（§三·3.2 的七处）
- Modify: `internal/gateway/server.go`（§三·3.3 的两处 + import）
- Modify: `internal/gateway/images_test.go`（T47.24 / T47.25 / T47.26）
- Modify: `internal/gateway/server_test.go`（T47.16 ~ T47.23）
- Modify: `internal/gateway/usage_test.go`（T47.27）

**变异**：P47-M5 ~ P47-M9（五条）。

**修复轮 1（2026-12-03 15:3x）追加**：

- **实现改动**：`gatewayError` 加 `cat failureCategory` 字段；池空那处标 `cat: catNoAccount`；`generateWithRetry` 的判定改成 `ge.cat == catNoAccount`（**行为不变**）。
- **用例**：T47.25 补「归还路径的 trigger 条数 == DefaultMaxAttempts」；T47.27 的 fixture 换成 `*imgapi.Error`（生产形态）。
- **变异**：P47-M16（池空判定改成别的类别）⇒ 变异数从 5 条变 **6 条**。

### Task 3：既有写出点收口（字面量 → 常量、秒数算法共用）

**文件**：

- Modify: `internal/gateway/token.go`（§三·3.4）
- Modify: `internal/gateway/openai.go`（§三·3.5）
- Modify: `internal/gateway/limiter.go`（§三·3.6）

⚠️ **这四处改动全是「值不变」的等价替换** ⇒ 既有断言一条都不许改。
⚠️ **不许改** `whitelist.go`（它的常量已被表引用，不需要动）。

**变异**：**不设** —— 本 Task 没有行为改动，设变异就是假红（loop-prompt 硬约束 #13）。
它的守门人是**既有测试全绿** + **评审逐行核对照值表**。

---

## 九、明确不做的事

- **不**改 `internal/imgapi/**` 的错误分类（`classifyText` 的关键词表、顺序）。
- **不**改 `internal/pool/**` 的状态机与触发。
- **不**改 `internal/usage/**` 的实现。
- **不**把表做成**运行时配置**（P5-2 的配置下发不管它）。
- **不**给路由层的 404 / 405 建表项。
- **不**在本卡里做真实上游的联调（P2-7 的活）。

---

## 协调方订正与验证记录

### 第一轮（2026-12-03 12:3x）：P4-7 补技术方案 ⇒ **本轮不派发**

- **本轮做**：把 P4-7 从「设计级卡」写成**可派发的方案**（本文件），
  并把方案**展开成 brief 内联回卡片**（见卡片「执行细则」）。
- **拍板的设计项**（写方案的当口定的，都写进了 §二）：
  - **L4** 状态码口径：策略拒绝 400、额度耗尽 429、上游故障 502、白名单 403、
    令牌 401、网关限流 429、池空 503、请求不合法 400、网关内部 500；
  - **L2/L3** 表是唯一真源，**键是内部类别**（不是状态码）；
  - **L6/L7** `ErrorKind` = 对外的 `error.type`；会记到用量表的五种失败其 type 互不相同；
  - **L8/L9** 策略拒绝与额度耗尽用**固定文案**；上游其它故障沿用上游的脱敏正文；
  - **L10** 额度耗尽带 `Retry-After`（不知道重置时刻就不带；上限 1 小时）；
  - **L11** 上游的 401/403/429 一律对外 502（那是**账号**的问题，不是调用方的）；
  - **L14** 用量记不记的判据是「有没有进生图链路」，**不是状态码**
    ⇒ 同步订正 P4-6 方案 §二 L10 的措辞（**P4-6 的实现不用改**）。
- **顺带闭合的既有缺口**：`openai.go` / `server.go` 里的 `"invalid_request_error"` 字面量
  ⇒ 收口成 `kindInvalidRequest` 常量（Task 3）。
- **协调方在「仓库外副本」上复验了本方案的参考实现**：
  - `gofmt -l` **干净**；`go build ./...` / `go vet ./...` rc=0；
    `go test ./... -count=1` rc=0（**24 个包全 PASS**）；
  - **十条变异（P47-M1~M10）10/10 全部真红**（锚点命中全 1、**全是断言失败**、
    **无编译失败、无 panic**、红在表里写的那条用例上）。
  - 副本放在 `D:/tmp/p47/`，**跑完即删**，**从未入库**。
- ⚠️ **复验时当场订正了三处方案自身的缺陷**（**先订正方案**，不是改代码）：
  1. **`kindInvalidRequest` 只被用、没被定义** —— §三·3.4 让 `token.go` 引用它，
     但本方案里**没有地方定义它** ⇒ 编译不过 ⇒ 已补进 §三·3.1
     （`const kindInvalidRequest = "invalid_request_error"`）。
  2. **`images.go` 的 `"net/http"` 会变成未使用的导入** —— 状态码全改查表
     ⇒ `images.go` 里不再有 `http.` 的引用 ⇒ §三·3.2 ① 补上「import 改成
     `context/errors/time` + 三个内部包（**删掉 `net/http`**）」。
  3. **§三·3.3 的替换范围说得不准** —— 那段代码块里**含**
     `images, err := s.generateAll(ctx, req)` 那一行 ⇒ 措辞改成
     「从 `images, err := …` 那一行**到** `if err != nil { … }` 的收尾整块换掉」。
- ⚠️ **一条变异是假红，已改写**（留档在 §六·6.2b）：
  P47-M6 原写法是「把 `server.go` 里 `if ge.retryAfter > 0 { … }` **整块删掉**」
  ⇒ 删掉之后 `"strconv"` 变成**未使用的导入** ⇒ `go test` 直接 **`[build failed]`**
  ⇒ **编译失败 = 假红** ⇒ 改写成「`retryAfterSeconds(ge.retryAfter)` ⇒
  `retryAfterSeconds(0)`」⇒ 头变成 `"1"` ⇒ **断言失败**，红在 T47.21。
  **改写后重跑：10/10 真红。**
- ⚠️ **复验时还查出一处漏掉的既有断言**：`TestServerEndToEndWithRealPool` 里
  「策略拒绝 ⇒ 账号无罪,回 fresh」那一步也断言 502 ⇒ 补进 §五（T47.28）。
  ⇒ **要改的既有断言一共 5 处**：`server_test.go` **3** 处、`images_test.go` **1** 处、
  `usage_test.go` **1** 处。

### 第二轮（2026-12-03 13:05）：派发 Task 1 前订正 —— 补上**悬空的 L21**

- **本轮做**：派发 **Task 1**（`errors.go` + `errors_test.go`）之前复查方案，发现
  **L21 被引用却没定义** —— §一 与 §三·3.2 ③ 都写着「L21」，但 §二 只定义到 L20
  ⇒ 读者按图索骥会断线。
- **订正**：§二 补上 **L21**（「日志里也不回显原始错误，只记错误**类型**」）。
- **不改实现**：③ 那段代码**本来就是这个行为**（现有 `images.go` 已经是
  `s.logf("取号失败: 类型=%T", err)`）⇒ **只补方案，不动代码**。

### 第三轮（2026-12-03 13:4x）：Task 1 评审后 —— **先订正方案**，再派修复轮 1

- **评审结论**：Approved，但有 **1 条 Important 必须补**（I-1）、**1 条要写进 Task 3**（I-2）。
- **I-1（`writeOutward` / `retryAfterSeconds` 有实现、无直测）** ⇒ **先订正方案**：
  - §五·5.1 补 **T47.29**（`writeOutward` 的响应体形状：空 `code` ⇒ JSON **`null`**）
    与 **T47.30**（`retryAfterSeconds` 至少 1 秒）。
  - §六·6.1 补 **P47-M11**（空 code 写成空串）、**P47-M12**（秒数不保底）
    ⇒ 两条新用例各有**一条能真红的变异**兜着（变异数 5 → **7**）。
  - **两条变异都不是编译失败、不是 panic**：`code := any(oc.code)` 与删掉
    `if secs < 1 { … }` 都不影响导入与编译 ⇒ 真红。
- **I-2（`retryAfterSeconds` 与 `limiter.go` 的旧算法逐字重复、且新副本一度是死代码）**
  ⇒ §三·3.6 顺势收紧：`writeRateLimited` 的**状态码 / type / code / 文案全部改成从表里取**
  （`outwardFor(catRateLimited)`）⇒ 消掉「同一句话写两遍」的真源分裂，
  **线上响应体逐字不变**（429 / `rate_limit_error` / `rate_limit_exceeded` /
  「请求过于频繁,请稍后再试」四项与表里那行一致）。
- **Minors**：M-1（`kindInvalidRequest` 与 `kindInvalidAPIKey` 同值双份，Task 3 收口）、
  M-2（`outwardTable` 是可变 map，方案钦定形态）、M-3（测试里的 `fixedNow` 两份副本）、
  M-4（`upstreamRetryAfter` 不看上游的 `RetryAfter`）、M-5（`catUpstreamFailure` 的
  默认文案是空串 ⇒ Task 2 接线必须显式覆盖）、M-6（变异锚点要带上下文行）
  ⇒ 记进 `docs/orchestration/deferred-minors.md`，由整分支评审统一处置。

### 第四轮（2026-12-03 13:8x）：**修复轮 2** —— 把秒数的**取整方向**也钉死

- **来源**：修复轮 1 实现者自报的顾虑（`retryAfterSeconds` 的取整方向没钉死）。
- **订正方案**：§五·5.1 的 **T47.30** 再加一条「**1.9 秒 ⇒ 1（截断，不是向上取整）**」——
  与 P4-3 既有行为逐字一致（L18）；§六·6.1 加 **P47-M13**
  （`int(d.Seconds())` ⇒ `int(d.Seconds() + 0.5)`，即「改成四舍五入」）。
- **为什么不是假红**：`int(d.Seconds() + 0.5)` **不需要新导入**（不碰 `math`）⇒ 编译得过、
  不是 panic ⇒ 1.9 秒会算成 2 ⇒ **真红**在 T47.30。

### 第四轮（2026-12-03 13:8x）：**修复轮 2** —— 取整方向 + T47.29 的**装饰性断言**

- **来源**：① 修复轮 1 实现者自报的顾虑（`retryAfterSeconds` 的取整方向没钉死）；
  ② 修复轮 1 的 scoped re-review 提的 **1 条 Important**。
- **Important：T47.29 的 `status` / `type` 断言是「装饰性」的** ——
  两个子用例挑的 `catBadRequest` 与 `catPolicyRejected`，**status 都是 400、type 都是
  `invalid_request_error`** ⇒ 把 `writeOutward` 里的状态码/type 写死成常量，
  **现有用例照样全绿**（复审已实测）⇒ 整包没有一条测试能发现「状态码/type 被写死」。
- **订正方案**：
  - §五·5.1 的 **T47.29** 加**第三个子用例**（`catQuotaExhausted` ⇒ 429 /
    `rate_limit_error` / `upstream_quota_exhausted`，断言**写字面量**）——
    专门钉「`status` / `type` 是照抄 `oc`」。
  - §五·5.1 的 **T47.30** 加「**1.9 秒 ⇒ 1（截断，不是向上取整）**」——
    与 P4-3 既有行为逐字一致（L18），截断是**线上现状**，值得钉住。
  - §六·6.1 加 **P47-M13**（秒数改成四舍五入）、**P47-M14**（状态码写死）、
    **P47-M15**（type 写死）⇒ 三条**都不需要新导入**（`net/http` 与 `kindInvalidRequest`
    在 `errors.go` 里都有）⇒ **真红**，不是编译失败、不是 panic。
- **复核结论**：修复轮 1 的 **I-1 已关闭**（复审独立复现 P47-M11 / P47-M12 两条变异，
  确认真红、非编译失败、非 panic）。

### 第五轮（2026-12-03 15:3x）：Task 2 评审后 —— **先订正方案**，再派修复轮 1

- **评审结论**：Approved（实现与 brief 逐字对齐；`images.go` 里**零个 `http.` 引用** ⇒
  结构上不可能另写状态码；13 条用例、5 条变异全部到位，锚点命中数实测为 1）。
- **I-1（`retryable` 判据从「池的 trigger」换成「对外类别」）⇒ 驳回，不改代码**：
  评审建议的 `cat != catPolicyRejected && trigger != pool.TriggerContentPolicy` 与现行的
  `cat != catPolicyRejected` **恒等** —— 证明：`trigger == pool.TriggerContentPolicy`
  ⟹ errmap 判成 `FailureContentPolicy` ⟹ `errors.Is(err, imgapi.ErrContentPolicy)`
  ⟹ `classifyUpstream` 必然返回 `catPolicyRejected` ⟹ 第一项已经是 `false`
  ⇒ 加不加第二项**结果完全一样**。
  评审担心的「池按 transient 冷却」是 `internal/pool/errmap` 只认 `*imgapi.Error` 的性质
  （**§3.7 明令本卡不许改 `internal/pool/**`**），且生产里 `internal/imgapi` 永远给
  `*imgapi.Error` ⇒ **线上不可达**。⇒ 归入遗留 Minor M533。
- **I-2（拿对外的 `kind` 字符串做内部控制）⇒ 采纳，改方案**：
  §三·3.2 ① 给 `gatewayError` 加 `cat failureCategory` 字段；② 池空那处标 `cat: catNoAccount`；
  ⑥ 后面那句判定改成 `ge.cat == catNoAccount`。
  **行为完全不变**（已仓库外复验：build / vet / test 全绿），但**不再与表里那一行的 kind
  值隐式耦合**。配套加变异 **P47-M16**（池空判定改成别的类别）——
  已实测**真红**（红在 `TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry`，
  连带红在端到端那条；**非编译失败、非 panic**）。
- **Minors**：M-1（trigger 断言没断言条数 ⇒ 空循环也过）**并入本轮修**（T47.25）；
  M-2（`TestUsageRecordsFailure` 用裸 sentinel ⇒ 池那一半没被验）**并入本轮修**（T47.27）；
  M-3（用「表里 message 为空」当「允许回显上游正文」的信号）**不改** ——
  那是方案的通用规则（表给默认文案、调用点可覆盖），今天只有 `catUpstreamFailure` 一行适用；
  M-4（`ErrorKind` 占用了 `invalid_request_error` / `rate_limit_error` 两个语义）**记 P4-8 前瞻**；
  M-5（报告里 M8/M9 的锚点写成单行，与 brief 的「带上下文行」字面要求不符）**记遗留**。

### 第六轮（2026-12-03 16:4x）：Task 3 评审后 —— **补回被丢掉的「为什么」注释**

- **评审结论**：Approved；**十一项值逐条核对全部相同**（含中文文案的**字节级**一致、
  秒数算法逐字相同、`waitFor` 的 1 小时上限未动）⇒ 本卡的行为**完全没变**。
- **唯一一条 Important（plan-mandated）**：§三·3.6 的参考实现把 `writeRateLimited` 原来的
  「⚠️ **Retry-After 必须在写状态码之前设好** —— 头一旦写出就改不了了」**这条不变量注释
  换掉了** ⇒ 实现者照抄无过，但「为什么不能重排」的知识就此消失
  （同仓库的 `server.go` 里还留着几乎逐字相同的一句 ⇒ 这是本仓库的成体系约定）。
- **订正方案**：§三·3.6 的参考实现把那句注释**加回去**（放在表注释之后、
  `oc := outwardFor(...)` 之前）；§三·3.4 顺带把 `token.go` 那句「将要收进表」的
  **过时**注释改成现在时。
- **性质**：**只改注释，零行为变化** ⇒ 仍**不设变异**（没有行为变化 ⇒ 设变异就是假红）。
