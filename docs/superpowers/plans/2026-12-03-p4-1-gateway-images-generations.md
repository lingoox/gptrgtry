# P4-1 POST /v1/images/generations（OpenAI 兼容接口）—— 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 对外暴露一个 OpenAI 兼容的生图端点 `POST /v1/images/generations` —— 请求体沿用 OpenAI 的字段名（`model` / `prompt` / `n` / `size` / `response_format`），响应体沿用 `{"created": ..., "data": [{"b64_json": "..."}]}`。

**Architecture:** 网关是**薄层**，只有两件事：**协议层**（解析/校验 OpenAI 的请求，序列化 OpenAI 的响应）与**编排层**（从账号池取号 → 建生图客户端 → 生图 → 归还账号）。账号从 `internal/pool` 借（租约），生图走 `internal/imgapi`（P2-4 已打通），「账号 → imgapi 客户端」的映射复用 `internal/pool/imgquota.NewClient`（**唯一映射，不许复制**），上游错误经 `internal/pool/errmap.Map` 翻成池的触发再归还账号。**网关不碰数据库、不碰上游协议细节、不自己实现限流与鉴权**（那些是 P4-3/P4-4/P4-5/P4-6 的活）。

**Tech Stack:** Go 1.25、标准库 `net/http`、`net/http/httptest`（本卡全部离线）、`modernc.org/sqlite`（一条端到端集成用例）。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com`、`auth.openai.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF。**验格式要看索引**：`git show :<file> | gofmt -d`（空 = 干净）。不要对全仓库跑 `gofmt -w`。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。Go 注释里的中文句子：**句号用全角 `。`**，而**逗号、冒号、分号、括号一律用半角** `,` `:` `;` `(` `)` —— 这是**仓库既有风格**（账本 **M299**；⚠️ **只有句号是全角**）。
- **错误信息里不回显凭据。** token / cookie / 邮箱 / **代理口令** 一律不进错误文本（账号 **id** 可以）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。**
- **协调方提交必须用显式路径**（`git commit -- <路径>`），**绝不 `git add -A`**。
- **测试不要 `time.Sleep`**：需要「等一会儿」的地方一律注入时钟或注入 sleep 函数。

---

## 一、现状（**代码事实**，不是推测）

| 事实 | 位置 |
|---|---|
| ✅ **`internal/gateway` 包的协议层已落地**（Task 1，commit `cb9ea5c`+`8dece31`）—— `openai.go` 提供 `ParseImageRequest` / `ImageRequest` / `ImageResponse` / `ErrorResponse` / `BadRequest` 与包内的 `buildImageResponse` / `writeJSON` / `writeError`；**Task 2 的编排层也已落地**（commit `c985d35`）—— `server.go` + `scheduler.go` + `server_test.go` | `internal/gateway/openai.go`（237 行，与 §三·3.1 **逐字一致**）/ `internal/gateway/server.go` |
| 生图客户端的入口已经就位：`Generate(ctx, GenerateOptions) (*Result, error)` | `internal/imgapi/conversation.go:50` |
| `GenerateOptions` 只有两个字段：**`Prompt`** 与 **`Model`**（空 ⇒ `auto`） | `internal/imgapi/conversation.go:18-26` |
| `Result{ConversationID, Images []Image, Text}`；`Image{FileID, Filename, MIME, Data []byte}` | `internal/imgapi/conversation.go:28-48` |
| ⚠️ **上游只认 `auto`，但代码没保证这一点** —— `model()` **只把空串换成 `"auto"`**，别的字符串**原样下发**（`gpt-image-2` 不会被换算） | `internal/imgapi/conversation.go:222-227` |
| ⚠️ **`imgapi.GenerateOptions` 里没有 `size` / `n` / `quality`** —— 上游根本没有这些旋钮 | `internal/imgapi/conversation.go:18-26` |
| 上游错误的五种语义分类：`ErrUnauthorized` / `ErrRateLimited` / `ErrForbidden` / `ErrQuotaExhausted` / `ErrContentPolicy` | `internal/imgapi/errors.go:16-30` |
| `imgapi.Error{Kind, Status, RetryAfter, ResetAt, Message}`；**`Message` 已脱敏且截断** | `internal/imgapi/errors.go:30-44`、`:378`（`redactSecrets`） |
| `errmap.Map(err) (pool.Trigger, pool.Params, bool)` —— **上游错误 ⇒ 池的触发**，网关最常用的入口 | `internal/pool/errmap/errmap.go:74` |
| ⚠️ `errmap.Map` 对**分不出来的错**（5xx / 网络错）一律映射成 `TriggerTransient`（换号、账号无罪） | `internal/pool/errmap/errmap.go:60-73` |
| `pool.Scheduler.Acquire(ctx, candidates) (Lease, error)` / `Release(ctx, lease, trigger, params) (Transition, error)` | `internal/pool/lease.go:79`、`:216` |
| ⚠️ **`Scheduler.Release` 自己兜底阈值与嫌疑窗口**：调用方没给就用调度器配的 ⇒ **网关不用也不该在 `Params` 里传这两个数** | `internal/pool/lease.go:232-238` |
| `pool.ForbiddenPolicy{Threshold, Window}` + `DefaultForbiddenPolicy()`（阈值 3、窗口 30 分钟）+ `Apply(&opts)` | `internal/pool/threshold.go:25-49`、`:67` |
| ⚠️ `ForbiddenPolicy.Threshold` **0 的含义是「不封号，只累计」**，不是「用默认值」 | `internal/pool/threshold.go:31-34` |
| `pool.SchedulerOptions.MaxCandidates`：**<= 0 ⇒ 不限** ⇒ 网关**必须**给它一个有界值 | `internal/pool/lease.go:36-38` |
| `pool.CandidateSource` / `pool.NewLoader(LoaderOptions{Concurrency, Multiplier})` —— 「按并发数加载多少账号」的候选源 | `internal/pool/loader.go:24-47` |
| `pool.Loader` 的倍数默认 3（规格 §7「常驻账号数 = 并发数 × 2~3」） | `internal/pool/loader.go:19-22` |
| `pool.Account{ID, Email, AccessToken, Status, FingerprintID, DeviceID, SessionID, ImageRemaining, ProxyURL, ...}` | `internal/pool/store.go:100-152` |
| `pool.Lease{Account, Token, ExpiresAt}` —— **`Token` 是防 ABA 的**，归还时必须核对 | `internal/pool/store.go:156-164` |
| `pool.ErrNoAvailableAccount`（池里没有可领的号） | `internal/pool/store.go:89` |
| `pool.Trigger` 词表：`TriggerSuccess` / `TriggerUnauthorized` / `TriggerRateLimited` / `TriggerForbidden` / `TriggerQuotaExhausted` / `TriggerContentPolicy` / `TriggerTransient` | `internal/pool/state.go:19-45` |
| `imgquota.NewClient(acc)` —— **「账号 → imgapi 客户端」的唯一映射**，P4-1 建客户端时复用它 | `internal/pool/imgquota/imgquota.go:34-51` |
| ⚠️ `imgquota.NewClient` 用了 `acc.Identity()`（指纹模板 + DeviceID + EffectiveSessionID）⇒ **账号必须绑了模板** | `internal/pool/imgquota/imgquota.go:38-48`、`internal/pool/model.go:60` |
| `imgapi.New(cfg)` 要求 `AccessToken` / `DeviceID` 非空、`Fingerprint.ID > 0`、`Fingerprint.Profile.Language` 非空 | `internal/imgapi/imgapi.go:100-130` |
| ⚠️ **`imgapi.New` 的代理错误分支没有脱敏**：`"imgapi: set proxy: %w"` 会把原始代理地址（**可能带口令**）带进错误文本 | `internal/imgapi/imgapi.go:122-124` |
| ⚠️ 同理 `auth.NewClient` 的 `"auth: invalid proxy: %w"` | `internal/auth/auth.go:153-156` |
| 状态机：**内容策略拒绝是调用方的锅** ⇒ 账号无罪 ⇒ 归还后回 `fresh` | `internal/pool/state.go:30-32`、`internal/pool/errors.go:86-105` |
| `internal/pool/sqlite` 是 `pool.Store` 的真实现（`WithTx` / 事务绑定句柄那一套） | `internal/pool/sqlite/sqlite.go` |

---

## 二、决策

**L1 —— 交付形态：`internal/gateway` 一个包，两个文件分工。**
`internal/gateway/openai.go`（**协议层**：OpenAI 的请求/响应/错误体）+ `internal/gateway/server.go`（**编排层**：HTTP 处理器 + 取号/生图/归还）。
理由：协议层是**纯函数**（好测、好复用），编排层是**有状态**的（取号、归还）—— 混在一个文件里会让两边的测试都变难写。

**L2 —— 网关只依赖 `pool` 的**接口**，不碰 sqlite。**
网关需要池的能力只有两个：`Acquire` 与 `Release` ⇒ 定义成网关自己的小接口 `AccountPool`（`*pool.Scheduler` 天然满足）。
⇒ 换 Postgres 时网关**一个字都不用改**；测试也不必起真库（另有一条集成用例例外，见 T2.15）。

**L3 —— 只有一个端点：`POST /v1/images/generations`。**
路径不对 ⇒ **404**；路径对但方法不对 ⇒ **405**。
⚠️ **不注册 `GET /v1/models` 之类的“顺手做一下”** —— 那是另一张卡的事（网关要真对外，得有一整套路径）。

**L4 —— 请求体字段名沿用 OpenAI 规范，一个都不自造。**
`model` / `prompt` / `n` / `size` / `response_format`（外加 `quality` / `style` / `user`）。
⚠️ **未知字段一律忽略，不报错** —— 真实的 OpenAI 客户端会带 `background` / `output_format` / `partial_images` 等字段，
严格解析会让它们**全部失败** ⇒ **不许**用 `json.Decoder.DisallowUnknownFields()`。

**L5 —— `model` 只接受 `gpt-image-2` 与 `auto`，其余 400。**
上游只认 `auto`（**代码事实**：`internal/imgapi/conversation.go:222-227` 的 `model()` **只把空串换成 `"auto"`**，
`"gpt-image-2"` 会**原样下发** ⇒ 上游大概率不认）⇒ **网关必须自己**把这两个名字都换算成 `auto` 下发，
**不能指望 `internal/imgapi` 替它换**。
⚠️ **不认识的 model 直接 400**，而不是「照样生图」—— 静默换一个模型是最难查的一类错。

**L6 —— `prompt` 为空（空串或纯空白）⇒ 400，本地拦。**
照发上游就是白白浪费一次生图额度（`internal/imgapi` 自己也拦，但那时已经排进队列了）。

**L7 —— `n`：缺省 1；`n < 1` 当 1；`n > 1` ⇒ **400，明确不支持**。**
多图拆分是 **P4-2** 的活（用户要 n 张 ⇒ 网关拆成 n 个单请求打到下游再聚合）。
⚠️ **不许「静默只返一张」** —— 客户端要 3 张却只拿到 1 张，比直接报错难查得多。

**L8 —— `response_format` 只支持 `b64_json`；`url` ⇒ 400。**
本卡**没有资产服务器**（`GET /v1/images/{id}` 那种）⇒ 给不出一个真的 URL。
⚠️ **不许把 `data:` URL 糊弄过去** —— 客户端按 URL 下载会失败。
⇒ 「只支持 b64_json」这件事要写进卡片的「坑」与账本（另开卡做资产服务器）。

**L9 —— `size` / `quality` / `style` / `user` **接受但忽略**。**
上游**没有**这些旋钮（`GenerateOptions` 只有 `Prompt` 与 `Model`）⇒ 传了也白传。
⚠️ 但**不许因为「不支持」就 400** —— 真实客户端会发这些字段，拒掉等于不兼容。
⇒ 接受、忽略、并在代码注释里写明「上游暂时没有这个旋钮」。

**L10 —— 响应体形状：`{"created": <unix 秒>, "data": [{"b64_json": "<标准 base64>"}]}`。**
`created` 是 **unix 秒**（OpenAI 的口径，不是 RFC3339）。
base64 用**标准编码**（`base64.StdEncoding`，带 padding、无换行）—— URL-safe 变体客户端解不开。

**L11 —— 错误体沿用 OpenAI 的形状：`{"error": {"message": ..., "type": ..., "param": null, "code": null}}`。**
`param` 与 `code` 在 OpenAI 的响应里就是 **null**（不是空串、不是省略）⇒ 用 `any` 承载，序列化出来就是 `null`。

**L12 —— 本卡的状态码口径。**

| 情况 | 状态码 |
|---|---|
| 请求体不合法（JSON 错 / prompt 空 / model 不认识 / n>1 / response_format 不支持） | **400** |
| 路径不对 | **404** |
| 方法不对 | **405** |
| 池里没有可领的账号（`ErrNoAvailableAccount`） | **503** |
| 上游生图失败（**含** 401/403/429/额度用尽/策略拒绝） | **502** |
| 网关内部错误（建客户端失败等） | **500** |

⚠️ **上游错误的细分映射（策略拒绝 400、额度耗尽 429、白名单 403）是 P4-7 的活** ⇒ 本卡**一律 502**，不提前抢 P4-7 的活。
⚠️ 但 503 与 502 的区别**必须现在分清**：503 = 「等一会儿再来」（池里没号了），502 = 「上游坏了」。

**L13 —— 取号：`AccountPool.Acquire(ctx, nil)`（不限定候选 ⇒ 走默认路径：最该被领走的优先）。**
`ErrNoAvailableAccount` ⇒ **503**；其它错误 ⇒ **500**。
⚠️ **不要把 `Acquire` 的错误当 502** —— 那是网关自己的问题，不是上游的问题。

**L14 —— 账号**无论成败都归还**，而且**只归还一次**。**
成功 ⇒ `TriggerSuccess`；失败 ⇒ `errmap.Map(err)` 给的 trigger/params。
⚠️ 归还用 `defer` ⇒ **成功路径、错误路径、早退路径都归还**。
⚠️ 归还用 **`context.WithoutCancel(ctx)`** —— 客户端断连**不该**让号一直挂在 `in_use`（要等租约到期才回收）。

**L15 —— 归还时**不传** `ForbiddenThreshold` / `SuspectWindow`。**
`Scheduler.Release` 自己兜底（`internal/pool/lease.go:232-238`）⇒ 网关传 0 即可。
⚠️ **网关里不许出现字面量 3** —— 403 阈值只能来自 `pool.ForbiddenPolicy`（见 L16）。

**L16 —— 网关持有 `pool.ForbiddenPolicy`，并提供 `NewScheduler` 作为它与 `pool` 的**唯一接线点**。**
```go
policy := pool.DefaultForbiddenPolicy()   // 阈值 3、窗口 30 分钟
sched, err := gateway.NewScheduler(store, pool.SchedulerOptions{...}, policy)
```
`NewScheduler` 内部做 `policy.Apply(&opts)`（`internal/pool/threshold.go:67`）⇒
**403 阈值与嫌疑窗口全仓只有一份来源**，网关里不会出现第二个 3。

**L17 —— `MaxCandidates` 必须有界。**
`SchedulerOptions.MaxCandidates` **<= 0 ⇒ 不限** ⇒ 网关的 `NewScheduler` 在它 <= 0 时填一个**有界默认值**（50）。
⚠️ 理由（P3-9 账本 M317）：候选预算无界时，「不可用的号不会吃掉取号预算」这个效应显现不出来 ⇒ 隔离保证只剩 `claimAccount` 那道 SQL 守卫兜着。

**L18 —— 「账号 → 生图客户端」复用 `imgquota.NewClient`，**不许复制第二份**。**
网关定义 `ClientFactory func(acc pool.Account) (ImageClient, error)`，`ImageClient` 只有一个方法 `Generate`。
生产接线用一个**适配闭包**把 `imgquota.NewClient` 接上（Go 的函数类型必须逐字相同 ⇒ 不能直接赋值），
测试用假实现 ⇒ **不碰真上游**。

**L19 —— 本卡**不鉴权、不限流、不做 IP 白名单、不落 usage**。**
那是 P4-3（令牌桶）/ P4-4（IP 白名单）/ P4-5（访问 token）/ P4-6（usage 落库）的活。
⇒ **在 P4-4 与 P4-5 落地之前，这个端点不许暴露到公网**（写进卡片的「坑」）。

**L20 —— 时钟注入。**
`ServerOptions.Now func() time.Time`（nil ⇒ `time.Now`）⇒ 响应里的 `created` 在测试里是确定的。

**L21 —— 网关**不回显原始错误**，日志里也**不回显**。**
⚠️ **理由**：`imgapi.New` 的 `"imgapi: set proxy: %w"` 与 `auth.NewClient` 的 `"auth: invalid proxy: %w"`
**都没有脱敏** ⇒ 原始错误文本里可能带**代理口令**。
⇒ 客户端拿到的是**固定文案**（或 `imgapi.Error.Message` —— 它已脱敏且截断）；
日志里只记**分类 + 状态码 + 账号 id**（`failureSummary`）。
⚠️ 这是本卡的一条**安全底线**，不是风格问题。

**L23 —— 协议层的 `BadRequest.Code`（`unsupported_n` / `unsupported_response_format`）**只进内部与日志，不下发到响应体**。
`ErrorDetail.Code` 恒为 `null`（L11：OpenAI 的错误体里 `code` 就是 `null`）。
⚠️ **`writeError` 的四参签名（`w, status, errType, message`）不许改** ——
「把机器码下发到响应体」是 **P4-7**（对外错误码映射）的活，它自己加变体，别在这里抢先改签名。
（这条是 Task 1 评审提出来的「⚠️ 需要协调方裁决」项，**已在派 Task 2 之前拍板**。）

**L22 —— 提示词：**检查用 `TrimSpace`，下发用原文。**
纯空白 ⇒ 400；但**首尾的换行与缩进要原样发给上游** —— 提示词里的空白是有意义的。

---

## 三、参考实现（**照抄**）

### 3.1 `internal/gateway/openai.go` —— 协议层

```go
// Package gateway 是 gpt-img2 的对外网关。
//
// ⚠️ 它是**薄层**:只做两件事 ——
//  1. 协议层(openai.go):把 OpenAI 的请求/响应格式翻译成内部形状;
//  2. 编排层(server.go):从账号池取号 → 生图 → 归还账号。
//
// ⚠️ **它不碰数据库、不碰上游协议细节**:
//   - 账号从 internal/pool 借(租约),生图走 internal/imgapi;
//   - 「账号 → imgapi 客户端」的映射复用 internal/pool/imgquota.NewClient(唯一映射);
//   - 上游错误经 internal/pool/errmap.Map 翻成池的触发。
package gateway

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"gptrgtry/internal/imgapi"
)

// ImagesPath 是生图端点的路径。
const ImagesPath = "/v1/images/generations"

// 支持的 model。
//
// ⚠️ 上游只认 "auto",而 internal/imgapi 的 model() **只把空串换成 auto**
// (别的名字原样下发)⇒ **换算必须在这里做**,网关只放行两个公开名字,
// 其余 400 —— 静默换一个模型是最难查的一类错。
const (
	// ModelGPTImage2 是公开的模型名。
	ModelGPTImage2 = "gpt-image-2"
	// ModelAuto 让上游自己挑。
	ModelAuto = "auto"
)

// ResponseFormatB64 是本卡唯一支持的响应格式。
//
// ⚠️ "url" 需要资产服务器(GET /v1/images/{id})才能给出真的 URL —— 本卡没有,
// 所以明确 400,而不是糊一个 data: URL 过去。
const ResponseFormatB64 = "b64_json"

// ImageRequest 是 OpenAI 兼容的生图请求。
//
// ⚠️ **字段名照 OpenAI 规范**(别自造)。
type ImageRequest struct {
	// Model 是模型名;空 ⇒ ModelAuto。
	Model string `json:"model"`
	// Prompt 是提示词。
	Prompt string `json:"prompt"`
	// N 是要几张图;<= 0 ⇒ 1。
	//
	// ⚠️ **n > 1 本卡不支持**(多图拆分是 P4-2)⇒ 校验时直接 400。
	N int `json:"n"`
	// Size 是尺寸;上游没有这个旋钮 ⇒ **接受但忽略**。
	Size string `json:"size"`
	// ResponseFormat 是响应格式;空 ⇒ ResponseFormatB64。
	ResponseFormat string `json:"response_format"`
	// Quality / Style / User 上游都没有 ⇒ **接受但忽略**。
	//
	// ⚠️ 不许因为「不支持」就报错 —— 真实客户端会发这些字段。
	Quality string `json:"quality"`
	Style   string `json:"style"`
	User    string `json:"user"`
}

// ImageData 是响应里的一张图。
type ImageData struct {
	// B64JSON 是图片字节的标准 base64(带 padding、无换行)。
	B64JSON string `json:"b64_json,omitempty"`
	// URL 本卡**永远不填**(没有资产服务器)。
	URL string `json:"url,omitempty"`
}

// ImageResponse 是 OpenAI 兼容的生图响应。
type ImageResponse struct {
	// Created 是 unix 秒(OpenAI 的口径,不是 RFC3339)。
	Created int64 `json:"created"`
	// Data 是图片列表。
	Data []ImageData `json:"data"`
}

// ErrorDetail 是 OpenAI 兼容的错误详情。
type ErrorDetail struct {
	// Message 是给调用方看的说明。
	Message string `json:"message"`
	// Type 是错误类别,例如 "invalid_request_error"。
	Type string `json:"type"`
	// Param / Code 在 OpenAI 的响应里就是 null ⇒ 用 any 承载。
	Param any `json:"param"`
	Code  any `json:"code"`
}

// ErrorResponse 是 OpenAI 兼容的错误体。
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// BadRequest 是「请求不合法」—— 映射成 400。
type BadRequest struct {
	// Message 是给调用方看的说明。
	Message string
	// Type 是错误类别。
	Type string
	// Code 是可选的机器可读码。
	Code string
}

// Error 实现 error。
func (e *BadRequest) Error() string { return e.Message }

// badRequest 造一个 BadRequest。
func badRequest(format string, args ...any) *BadRequest {
	return &BadRequest{
		Message: fmt.Sprintf(format, args...),
		Type:    "invalid_request_error",
	}
}

// ParseImageRequest 解析并校验请求体。
//
// ⚠️ **未知字段一律忽略** —— 真实 OpenAI 客户端会带 background / output_format 等字段,
// 严格解析会让它们全部失败 ⇒ **不许**用 json.Decoder.DisallowUnknownFields()。
func ParseImageRequest(body []byte) (ImageRequest, error) {
	var req ImageRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return ImageRequest{}, badRequest("请求体不是合法的 JSON")
	}
	if err := req.Validate(); err != nil {
		return ImageRequest{}, err
	}
	// ⚠️ **把缺省值在这里落实成具体值** —— 字段注释里写着「空 ⇒ auto」「<= 0 ⇒ 1」,
	// 若把空串/0 原样留给下游,「缺省到底等于什么」就变成每个调用点各自的解读 ⇒
	// 解析一次、落定一次,下游只读确定的值。
	if req.Model == "" {
		req.Model = ModelAuto
	}
	if req.N <= 0 {
		req.N = 1
	}
	if req.ResponseFormat == "" {
		req.ResponseFormat = ResponseFormatB64
	}
	return req, nil
}

// Validate 校验请求。
func (r ImageRequest) Validate() error {
	// ⚠️ **检查用 TrimSpace,下发用原文** —— 提示词里的首尾空白是有意义的。
	if strings.TrimSpace(r.Prompt) == "" {
		return badRequest("prompt 不能为空")
	}
	switch r.Model {
	case "", ModelAuto, ModelGPTImage2:
	default:
		return badRequest("不支持的 model: %q", r.Model)
	}
	if r.N > 1 {
		// ⚠️ **不许静默只返一张** —— 客户端要 3 张却只拿到 1 张,比直接报错难查得多。
		return &BadRequest{
			Message: fmt.Sprintf("n=%d 暂不支持(只支持 n=1)", r.N),
			Type:    "invalid_request_error",
			Code:    "unsupported_n",
		}
	}
	switch r.ResponseFormat {
	case "", ResponseFormatB64:
	default:
		return &BadRequest{
			Message: fmt.Sprintf("不支持的 response_format: %q(只支持 %s)", r.ResponseFormat, ResponseFormatB64),
			Type:    "invalid_request_error",
			Code:    "unsupported_response_format",
		}
	}
	return nil
}

// UpstreamModel 把公开的 model 名换算成上游认识的 slug。
//
// ⚠️ 上游只认 "auto",而 internal/imgapi 不会替我们换 ⇒ 这里两个公开名都换算成它。
func (r ImageRequest) UpstreamModel() string {
	return ModelAuto
}

// GenerateOptions 把请求换算成 imgapi 的调用参数。
func (r ImageRequest) GenerateOptions() imgapi.GenerateOptions {
	return imgapi.GenerateOptions{
		// ⚠️ **原文下发**,不 TrimSpace。
		Prompt: r.Prompt,
		Model:  r.UpstreamModel(),
	}
}

// buildImageResponse 把生图结果拼成 OpenAI 的响应。
func buildImageResponse(created int64, images []imgapi.Image) ImageResponse {
	out := ImageResponse{
		Created: created,
		Data:    make([]ImageData, 0, len(images)),
	}
	for _, img := range images {
		out.Data = append(out.Data, ImageData{
			// ⚠️ **标准 base64** —— URL-safe 变体客户端解不开。
			B64JSON: base64.StdEncoding.EncodeToString(img.Data),
		})
	}
	return out
}

// writeJSON 写一个 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, body any) {
	buf, err := json.Marshal(body)
	if err != nil {
		// ⚠️ 序列化失败只可能是「网关自己写错了结构」⇒ 500 + 固定文案。
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"error":{"message":"网关内部错误","type":"internal_error","param":null,"code":null}}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf)
}

// writeError 写一个 OpenAI 形状的错误响应。
//
// ⚠️ **不回显原始错误文本**(L21):上游错误里可能带代理口令 ⇒
// 调用方只拿到这里给的固定文案,原始错误只进日志。
func writeError(w http.ResponseWriter, status int, errType, message string) {
	writeJSON(w, status, ErrorResponse{
		Error: ErrorDetail{
			Message: message,
			Type:    errType,
			// ⚠️ param / code 在 OpenAI 的响应里就是 null ⇒ 用 any 的零值承载。
		},
	})
}
```

### 3.2 `internal/gateway/server.go` —— 编排层 + HTTP 接线

```go
package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/errmap"
	"gptrgtry/internal/pool/imgquota"
)

// maxRequestBody 是请求体上限。
//
// ⚠️ 生图请求体很小(提示词 + 几个字段)⇒ 1 MiB 绰绰有余;
// 不设上限的话,一个恶意客户端能把网关的内存吃光。
const maxRequestBody = 1 << 20

// AccountPool 是网关用到的「取号 / 归还」能力。
//
// ⚠️ *pool.Scheduler 天然满足它(方法名与签名逐字相同)。
type AccountPool interface {
	// Acquire 取一个账号;池里没有可领的返回 pool.ErrNoAvailableAccount。
	Acquire(ctx context.Context, candidates []int64) (pool.Lease, error)
	// Release 归还账号并按状态机把状态落下去。
	Release(ctx context.Context, lease pool.Lease, trigger pool.Trigger, params pool.Params) (pool.Transition, error)
}

// ImageClient 是网关用到的生图客户端能力。
//
// ⚠️ 只留 Generate 一个方法 ⇒ 测试能用假实现,不必起真上游。
type ImageClient interface {
	Generate(ctx context.Context, opts imgapi.GenerateOptions) (*imgapi.Result, error)
}

// ClientFactory 把账号变成生图客户端。
//
// ⚠️ 生产环境用 internal/pool/imgquota.NewClient(唯一映射);
// Go 的函数类型必须逐字相同 ⇒ 用一个适配闭包接上,不要复制第二份映射。
type ClientFactory func(acc pool.Account) (ImageClient, error)

// NewImgapiClient 是「账号 → 生图客户端」的**生产接线**。
//
// ⚠️ 「账号 → 客户端」的映射全仓只有一份(internal/pool/imgquota.NewClient)
// ⇒ 这里只做**类型适配**,绝不复制第二份映射。
func NewImgapiClient(acc pool.Account) (ImageClient, error) {
	c, err := imgquota.NewClient(acc)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Server 是网关。
type Server struct {
	pool   AccountPool
	client ClientFactory
	now    func() time.Time
	logger *log.Logger
}

// ServerOptions 是网关的可调项;零值即可用。
type ServerOptions struct {
	// Now 是时钟;nil ⇒ time.Now。
	Now func() time.Time
	// Logger 是日志;nil ⇒ 丢弃(测试用)。
	Logger *log.Logger
}

// NewServer 构造网关。
func NewServer(p AccountPool, c ClientFactory, opts ServerOptions) (*Server, error) {
	if p == nil {
		return nil, errors.New("网关没有账号池")
	}
	if c == nil {
		return nil, errors.New("网关没有客户端工厂")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &Server{pool: p, client: c, now: now, logger: opts.Logger}, nil
}

// ServeHTTP 是路由。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != ImagesPath {
		writeError(w, http.StatusNotFound, "not_found", "找不到该路径")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "invalid_request_error", "该端点只支持 POST")
		return
	}
	s.handleImages(w, r)
}

// handleImages 处理一次生图请求。
func (s *Server) handleImages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "读请求体失败")
		return
	}
	req, err := ParseImageRequest(body)
	if err != nil {
		var bad *BadRequest
		if errors.As(err, &bad) {
			writeError(w, http.StatusBadRequest, bad.Type, bad.Message)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request_error", "请求不合法")
		return
	}

	// 取号。
	lease, err := s.pool.Acquire(ctx, nil)
	if err != nil {
		if errors.Is(err, pool.ErrNoAvailableAccount) {
			// ⚠️ 503 = 「等一会儿再来」(池里没号了),**不是** 502(上游坏了)。
			writeError(w, http.StatusServiceUnavailable, "no_account_available", "当前没有可用的账号")
			return
		}
		// ⚠️ **L21:日志里也不回显原始错误** ⇒ 只记错误**类型**
		// (池/sqlite 的错误文本是否带凭据**本卡判不了**,无法证伪就不放行)。
		s.logf("取号失败: 类型=%T", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "网关内部错误")
		return
	}

	// ⚠️ **账号无论成败都归还,而且只归还一次** —— defer 保证早退路径也归还。
	trigger := pool.TriggerSuccess
	params := pool.Params{Now: s.now()}
	defer func() {
		// ⚠️ **归还用不带取消的 context** ——
		// 客户端断连不该让号一直挂在 in_use(要等租约到期才回收)。
		if _, err := s.pool.Release(context.WithoutCancel(ctx), lease, trigger, params); err != nil {
			// 归还失败 ⇒ 号会挂在 in_use,到期由回收器收回来。
			s.logf("归还账号失败: id=%d 类型=%T", lease.Account.ID, err)
		}
	}()

	client, err := s.client(lease.Account)
	if err != nil {
		trigger = pool.TriggerTransient
		// ⚠️ **L12:「网关内部错误(建客户端失败等)」⇒ 500**,不是 502 ——
		// 上游**根本没被访问**,502(「上游坏了」)是误导。
		// ⚠️ 错误文本**不回显原始错误**(可能带代理口令)⇒ 只给固定文案。
		s.logf("生图客户端构造失败: id=%d 类型=%T", lease.Account.ID, err)
		writeError(w, http.StatusInternalServerError, "internal_error", "生图客户端构造失败")
		return
	}

	res, err := client.Generate(ctx, req.GenerateOptions())
	if err != nil {
		// ⚠️ 上游错误 ⇒ 池的触发(换号/冷却/待续期/打标签)。
		if tr, p, ok := errmap.Map(err); ok {
			trigger = tr
			params = p
		} else {
			trigger = pool.TriggerTransient
		}
		s.logf("生图失败: id=%d %s", lease.Account.ID, failureSummary(err))
		writeError(w, http.StatusBadGateway, "upstream_error", upstreamMessage(err))
		return
	}
	if res == nil || len(res.Images) == 0 {
		// ⚠️ 上游说成功了却没给图(或给了个 nil)⇒ 算系统级失败(换号),不是调用方的锅。
		trigger = pool.TriggerTransient
		writeError(w, http.StatusBadGateway, "upstream_error", "上游没有返回图片")
		return
	}

	writeJSON(w, http.StatusOK, buildImageResponse(s.now().Unix(), res.Images))
}

// ⚠️ writeError 在**协议层**(openai.go)—— 本文件直接用它,不要再定义一份。

// upstreamMessage 给调用方一句**安全**的说明。
//
// ⚠️ imgapi.Error.Message 已脱敏且截断(P2-5 的 redactSecrets)⇒ 可以直接给;
// 其它错误**一律固定文案** —— 原始错误文本可能带代理口令。
func upstreamMessage(err error) string {
	var e *imgapi.Error
	if errors.As(err, &e) && e.Message != "" {
		return e.Message
	}
	return "上游请求失败"
}

// failureSummary 把一个上游错误压成一行**安全**的摘要。
//
// ⚠️ **不带原始错误文本** —— 网关的日志也会被人翻,
// 代理口令不该出现在那里。日志里只留「分类 + 状态码」。
func failureSummary(err error) string {
	var e *imgapi.Error
	if !errors.As(err, &e) {
		return "unknown"
	}
	category := "unknown"
	switch {
	case errors.Is(err, imgapi.ErrUnauthorized):
		category = "unauthorized"
	case errors.Is(err, imgapi.ErrRateLimited):
		category = "rate_limited"
	case errors.Is(err, imgapi.ErrForbidden):
		category = "forbidden"
	case errors.Is(err, imgapi.ErrQuotaExhausted):
		category = "quota_exhausted"
	case errors.Is(err, imgapi.ErrContentPolicy):
		category = "content_policy"
	}
	// ⚠️ **L21:日志里要记「分类 + 状态码 + 账号 id」** ⇒ 摘要带上状态码。
	if e.Status <= 0 {
		return category
	}
	return fmt.Sprintf("%s/%d", category, e.Status)
}

// logf 记一行日志(没有 logger 时丢弃)。
func (s *Server) logf(format string, args ...any) {
	if s.logger == nil {
		return
	}
	s.logger.Printf(format, args...)
}
```

### 3.3 `internal/gateway/scheduler.go` —— 与账号池的唯一接线点

```go
package gateway

import (
	"errors"

	"gptrgtry/internal/pool"
)

// DefaultMaxCandidates 是每次取号最多看多少个候选账号。
//
// ⚠️ **必须有界** —— pool.SchedulerOptions.MaxCandidates <= 0 的含义是「不限」,
// 而候选预算无界时,「不可用的号不会吃掉取号预算」这个效应显现不出来
// (P3-9 账本 M317)⇒ 隔离保证就只剩 claimAccount 那道 SQL 守卫兜着。
const DefaultMaxCandidates = 50

// NewScheduler 造账号池的调度器 —— **网关与 pool 的唯一接线点**。
//
// ⚠️ **403 阈值与嫌疑窗口只从 pool.ForbiddenPolicy 来** —— 这里 Apply 一次,
// 网关别处**不许**再出现字面量 3(P4-1 卡片「坑」第 1 条)。
//
// ⚠️ MaxCandidates <= 0 ⇒ 填 DefaultMaxCandidates(有界)。
func NewScheduler(store pool.Store, opts pool.SchedulerOptions, policy pool.ForbiddenPolicy) (*pool.Scheduler, error) {
	if store == nil {
		return nil, errors.New("没有账号池存储层")
	}
	if err := policy.Apply(&opts); err != nil {
		return nil, err
	}
	if opts.MaxCandidates <= 0 {
		opts.MaxCandidates = DefaultMaxCandidates
	}
	return pool.NewScheduler(store, opts), nil
}
```

---

## 四、端到端链路（本卡要证明的那条）

1. 客户端 `POST /v1/images/generations`，body 是 OpenAI 形状。
2. 网关**协议层**解析并校验（prompt 非空、model 在支持集、`n == 1`、`response_format == b64_json`）⇒ 不过 ⇒ **400**，**没有取号**。
3. 网关**编排层**从 `pool.Scheduler` 取号（租约）⇒ 池里没号 ⇒ **503**。
4. 网关用 `imgquota.NewClient(账号)` 建生图客户端 ⇒ **账号自己的代理 + 设备 id + 指纹模板**。
5. `imgapi.Generate` 走完 prepare → finalize → conversation(SSE) → 资产两跳下载 ⇒ 拿到图片字节。
   - 成功 ⇒ 归还账号（`TriggerSuccess`）⇒ **200** + `{"created":..., "data":[{"b64_json":...}]}`。
   - 失败 ⇒ `errmap.Map(err)` ⇒ 触发（401→待续期 / 429→冷却 / 403→累计 / 额度用尽→等重置 / 策略拒绝→**账号无罪** / 其它→换号）⇒ 归还账号 ⇒ **502**。
6. 归还走 `defer` + `context.WithoutCancel` ⇒ **任何路径都归还，且只归还一次**。

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试（新建 `internal/gateway/openai_test.go`，**包名 `gateway`**）

| 编号 | 测试名 | 断言的是什么 |
|---|---|---|
| T1.1 | `TestParseImageRequestReadsOpenAIFields` | `model` / `prompt` / `n` / `size` / `response_format` 全部**按 OpenAI 的字段名**读对（不是自造字段） |
| T1.2 | `TestParseImageRequestRejectsBadJSON` | body 不是合法 JSON ⇒ `*BadRequest` |
| T1.3 | `TestParseImageRequestRejectsBlankPrompt` | `prompt` 为空串 / 纯空白 ⇒ `*BadRequest` |
| T1.4 | `TestParseImageRequestRejectsUnknownModel` | `model` 不在 {`gpt-image-2`, `auto`, 空} ⇒ `*BadRequest`；空 model ⇒ **接受**，且**解析后 `req.Model` 就是 `auto`** —— ⚠️ **这条断言不能省**：没有它，删掉「缺省落定」那三行，**十条用例仍然全绿**（评审实测） |
| T1.5 | `TestParseImageRequestRejectsNGreaterThanOne` | `n = 2` ⇒ `*BadRequest` 且 `Code == "unsupported_n"`；`n` 缺省 ⇒ 1；`n = 0` / 负数 ⇒ 当 1 |
| T1.6 | `TestParseImageRequestRejectsUnsupportedResponseFormat` | `response_format = "url"` ⇒ `*BadRequest`；缺省 ⇒ 当 `b64_json` |
| T1.7 | `TestParseImageRequestIgnoresUnknownFields` | body 里带 `background` / `output_format` 等**未知字段** ⇒ **不报错**（不许严格解析） |
| T1.8 | `TestBuildImageResponseIsOpenAIShaped` | `created` 是 **unix 秒**；`data[0].b64_json` 用**标准 base64** 解回**原始字节**；`data` 是数组不是 null |
| T1.9 | `TestErrorResponseShape` | `{"error":{"message","type","param","code"}}`，且 `param` 与 `code` 序列化出来是 **`null`**（不是空串、不是省略） |
| T1.10 | `TestGenerateOptionsKeepsPromptVerbatim` | 提示词**首尾的空白与换行原样保留**（检查用 TrimSpace，下发用原文）；`Model` 换算成 `auto` —— ⚠️ **这条钉的是「公开名 → 上游名」的映射**：输入是 `gpt-image-2` 时**下发必须是 `auto`**（若 `UpstreamModel()` 改成透传，这条会红） |

### Task 2 的测试（新建 `internal/gateway/server_test.go`，**包名 `gateway`**）

> ⚠️ 用**假的** `AccountPool` 与**假的** `ClientFactory` ⇒ **不碰真上游、不碰真数据库**。
> ⚠️ 另有一条**集成**用例（T2.15）用真 sqlite + 真 Scheduler。

| 编号 | 测试名 | 断言的是什么 |
|---|---|---|
| T2.1 | `TestServerGeneratesImage` | POST 一次 ⇒ **200**；响应体里 `data[0].b64_json` 解回来**等于假上游给的图片字节** |
| T2.2 | `TestServerAcquiresAndReleasesOnce` | `Acquire` 被调 **1** 次；`Release` 被调 **1** 次，且 trigger 是 `TriggerSuccess` |
| T2.3 | `TestServerUnknownPathReturns404` | 路径不对 ⇒ **404**（且**没有**取号） |
| T2.4 | `TestServerWrongMethodReturns405` | 方法是 GET ⇒ **405**（且**没有**取号） |
| T2.5 | `TestServerBadRequestReturns400WithoutAcquiring` | 请求不合法 ⇒ **400**；**`Acquire` 一次都没被调** |
| T2.6 | `TestServerNoAccountReturns503` | `Acquire` 返回 `pool.ErrNoAvailableAccount` ⇒ **503**（**不是** 500/502）；生图器没被调 |
| T2.7 | `TestServerMapsUpstreamUnauthorized` | 上游 401 ⇒ 归还的 trigger 是 **`TriggerUnauthorized`**；响应 **502** |
| T2.8 | `TestServerMapsUpstreamRateLimited` | 上游 429 ⇒ trigger 是 `TriggerRateLimited` |
| T2.9 | `TestServerMapsUpstreamForbidden` | 上游 403 ⇒ trigger 是 `TriggerForbidden` |
| T2.10 | `TestServerMapsUpstreamQuotaExhausted` | 上游额度用尽 ⇒ trigger 是 `TriggerQuotaExhausted` |
| T2.11 | `TestServerMapsUpstreamContentPolicy` | 上游策略拒绝 ⇒ trigger 是 **`TriggerContentPolicy`**（**账号无罪** ⇒ 状态回 `fresh`） |
| T2.12 | `TestServerMapsUpstreamServerError` | 上游 5xx ⇒ trigger 是 `TriggerTransient` |
| T2.13 | `TestServerReleasesAccountOnEveryPath` | **成功 / 上游失败 / 客户端构造失败 / 上游没给图** 四条路径 ⇒ `Release` **都被调且只调一次**；⚠️ **客户端构造失败 ⇒ 500**（L12「网关内部错误」），**不是 502**（上游根本没被访问） |
| T2.14 | `TestServerNeverEchoesCredentials` | **三个子用例**：① 上游错误文本里塞了 token / 邮箱 / 代理口令 ⇒ **响应体与日志里都没有**；② 客户端构造失败的错误文本 ⇒ 同样不回显；③ **上游 `*imgapi.Error`**（`Kind` + `Status` + `Message`）⇒ 响应体**出现**那条已脱敏的 `Message`（证明这条分支被执行）且**不含**秘密占位值。⚠️ **fix 轮 2 追加**：③ 的判据要改成**逐字相等**（解 JSON 出 `ErrorResponse` ⇒ `resp.Error.Message == safeMessage`）—— 原来那两条否定断言（「不含 `imgapi: `」「不含 `HTTP 401`」）**依赖 `internal/imgapi` 的 `Error()` 拼装形状** ⇒ imgapi 一改形状，**P41-M13 就变成假绿**（响应体已被原文污染，用例却全绿）⇒ 逐字相等只依赖「网关下发的是 `e.Message` 本身」这一条**语义** |
| T2.15 | `TestServerEndToEndWithRealPool` | **集成**：真 sqlite + 真 `pool.Scheduler` ⇒ 生图成功后账号**回到 `fresh`**；上游 401 后账号落 `need_refresh`（待续期） |
| T2.16 | `TestNewSchedulerBoundsMaxCandidates` | `MaxCandidates <= 0` ⇒ 被改成 `DefaultMaxCandidates`（**有界**）；`ForbiddenPolicy` 的阈值被 `Apply` 进去（**网关里没有第二个 3**） |
| T2.17 | `TestNewImgapiClientCarriesAccountProxy` | 账号的**代理**真的到了客户端：给账号一个非法代理（`http://user:placeholder-pw@%zz`）⇒ `NewImgapiClient` 返回**代理相关**的错误（口令已被 `redactProxy` 抹成 `***`）；把账号的 `ProxyURL` 清空后该错误**消失** ⇒ 证明代理没被丢掉 |
| T2.18 | `TestServerHandlesNilResultWithoutPanic` | 假客户端返回 `(nil, nil)` ⇒ **502**（不是 panic、不是 200）+ 正文是固定文案「上游没有返回图片」+ `Release` 被调 **1** 次。⚠️ **用例里要用 `defer`/`recover()` 把 panic 变成一条干净的断言失败** —— 否则 P41-M15 变异时**整个测试二进制崩掉**（所有用例的结果都没了） |
| T2.19 | `TestFailureSummaryCarriesCategoryAndStatus` | 直接调 `failureSummary`（不导出 ⇒ 包内测试可调）：`unauthorized/401`、`rate_limited/429`、`forbidden/403`、`quota_exhausted/429`、`content_policy/400`、`unknown/500`（`Kind==nil` 的 5xx）、`Status<=0` ⇒ **只给分类**、**不是** `imgapi.Error` ⇒ `unknown` |
| T2.20 | `TestServerLogsEveryFailurePathWithoutSecrets` | 三条日志**都存在**且**都不回显秘密**（「取号失败」/「归还账号失败」/「生图客户端构造失败」）：假池 `Acquire` 返回带占位秘密的错误 ⇒ 日志含「取号失败」且**不含**那个秘密；假池 `Release` 返回带占位秘密的错误 ⇒ 日志含「归还账号失败」且**不含**；工厂返回带占位秘密的错误 ⇒ 日志含「生图客户端构造失败」且**不含**。⚠️ 响应体同样不许含那三个秘密 |

> ⚠️ **fix 轮 2 对 T2.17 的追加**：T2.17 **保留原名**，但要**加一条直读断言** ——
> 用**有效**代理（`http://user:placeholder-pw@127.0.0.1:18080`）建客户端 ⇒ 类型断言成 `*imgapi.Client`
> ⇒ 再把 `c.HTTP` 断言成 `*bogdanfinn.TlsClient` ⇒ 断言 `GetProxy() == acc.ProxyURL`（**逐字相等**，含 user:password）。
> ⚠️ 原手法只能抓住「代理被**丢掉**」，抓不住「代理被**篡改/裁剪**」（例如有人把代理里的 `user:password` 剥掉
> —— 代理非空、仍解析失败、错误里仍带 `proxy` ⇒ 原用例照样全绿 ⇒ 而「一个号一个固定代理/IP」的前提已被换掉）。

---

## 六、变异自证（**每条都要自己跑，交不出证据等于没做**）

> ⚠️ 编号用 **P41-Mn**，**不要**跟账本里的全局 `Mnnn` 混。
> ⚠️ 每条变异**先打印锚点命中次数**，命中数 ≠ 1 立即中止（账本 M234）。
> ⚠️ 还原用 **pristine 副本 `cp` 回去 + md5sum 校验**，**全程不用 `git checkout --`**。

| 编号 | 变异 | 预期变红的测试 | 红因（应当能对上） |
|---|---|---|---|
| P41-M1 | 删掉 `Validate` 里「`n > 1` ⇒ 400」那一段 | T1.5 | `n=2` 被当成 1 放行 ⇒ 用例要的 `*BadRequest` 拿不到 |
| P41-M2 | 删掉 `Validate` 里「`response_format` 只支持 `b64_json`」那一段 | T1.6 | `"url"` 被放行 ⇒ 用例要的 `*BadRequest` 拿不到 |
| P41-M3 | 把 `Validate` 里 prompt 的空白检查**改成永远不成立**（`strings.TrimSpace(r.Prompt) == "\x00"`）| T1.3 | 纯空白的 prompt 被放行 |
| P41-M4 | 把 `Validate` 里 model 的支持集检查去掉（任何非空都接受） | T1.4 | 乱写的 model 被放行 ⇒ 用例要的 `*BadRequest` 拿不到 |
| P41-M5 | 把 `buildImageResponse` 里的 `base64.StdEncoding` 换成 `base64.URLEncoding` | T1.8 | **标准 base64 解不开** ⇒ 解出来的字节对不上 |
| P41-M11 | 删掉 `ParseImageRequest` 里的 `if req.Model == "" { req.Model = ModelAuto }` 这一段 | T1.4 | 空 model 解析后 `req.Model` 是空串而不是 `auto` ⇒ 用例要的 `auto` 拿不到 |
| P41-M12 | 把 `UpstreamModel()` 改成**透传**（`return r.Model` 而不是 `return ModelAuto`） | T1.10 | 输入是 `gpt-image-2` 时下发的不再是 `auto` ⇒ 用例要的 `auto` 拿不到 |
| P41-M6 | 把 `handleImages` 里 `defer` 的那段**归还**去掉（⚠️ **保持 `trigger` / `params` 变量与 `context` 导入仍被使用** —— 整段删光会让红变成**编译失败**，那是假红，违反硬约束 #13）| T2.13 | `Release` 一次都没被调 ⇒ 账号**永远挂在 `in_use`** |
| P41-M7 | 把错误路径的 trigger 写死成 `pool.TriggerTransient`（⚠️ **保留 `errmap.Map` 的调用、只把取到的 trigger 丢掉** —— 否则 `errmap` 导入没人用 ⇒ 红的是编译失败）| T2.7、T2.8、T2.9、T2.10、T2.11 | 归还的 trigger 对不上（401 不再是 `TriggerUnauthorized`、策略拒绝不再是 `TriggerContentPolicy`）⇒ **好号被当成有病的号** |
| P41-M8 | 把「`ErrNoAvailableAccount` ⇒ 503」改成 500 | T2.6 | 状态码从 503 变成 500 ⇒ 客户端**不会退避重试** |
| P41-M9 | 把 `upstreamMessage` 改成直接返回 `err.Error()` | T2.14 | **原始错误文本（含 token / 代理口令）进了响应体** |
| P41-M10 | 把 `NewScheduler` 里「`MaxCandidates <= 0` ⇒ 填默认值」那段删掉 | T2.16 | `MaxCandidates` 变成**无界**（0 ⇒ 不限）⇒ 断言「有界」红 |
| P41-M13 | 把 `upstreamMessage` 里 `*imgapi.Error` 那条分支的 `return e.Message` 改成 `return err.Error()` | T2.14 | 响应体里出现**上游原文** ⇒ L21「或已脱敏的 `imgapi.Error.Message`」那半句失守 |
| P41-M14 | 把「客户端构造失败 ⇒ 500」改成 502 | T2.13 | 状态码从 500 变成 502 ⇒ 上游**根本没被访问**却报「上游坏了」 |
| P41-M15 | 把 `if res == nil \|\| len(res.Images) == 0 {` 改成 `if len(res.Images) == 0 {` | T2.18 | **handler panic**（nil 指针解引用）—— 那正是这个守卫要挡的故障形态。⚠️ **不是编译失败**；用例里的 `recover()` 已把 panic 变成一条干净的断言失败 |
| P41-M16 | 把 `failureSummary` 里的 `fmt.Sprintf("%s/%d", category, e.Status)` 改成只返回 `category` | T2.19 | 实际输出少了 `/状态码`（`unauthorized/401` ⇒ `unauthorized`）⇒ 运营侧再也分不出「401」与「5xx(Kind==nil)」 |

> ⚠️ **哪些变异属于哪个 Task**：**Task 1 做 P41-M1~M5、P41-M11、P41-M12**；**Task 2 做 P41-M6~M10、P41-M13~P41-M16**（它们红的是 T2.x 的用例）。

> ⚠️ **P41-M3 的写法说明**：**不能整段删光** —— 那样 `strings` 导入没人用 ⇒ 红的是**编译失败**而不是「用例真的变红」（硬约束 #13 反对这种假红）⇒ 改成「比较一个 `TrimSpace` 永远不等于的哨兵值」，效果相同（空白 prompt 被放行）且 `strings` 仍被用着 ⇒ 用例**真的**变红。

> ⚠️ **P41-M7 的红因要写准**：错误路径的 trigger 写死成 `TriggerTransient` 时，
> **号不会被误判死**（`TriggerTransient` 是「换号、账号无罪」）⇒ 真正的后果是
> **401 的号不再进 `need_refresh`（于是永远续不回来）、429 的号不再冷却（于是继续撞限流）**。
> 报告里要按这个写，**别写成「号被打死」**。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

1. **P4-2（多图拆分）**：`n > 1` 现在是 **400** ⇒ P4-2 把它改成「拆成 n 个单请求再聚合」，并把 `n=1` 的那条路径复用本卡的 `GenerateOptions`。
2. **P4-3（令牌桶限流）**：本卡**不限流** ⇒ 限流必须**包在 handler 外面**（中间件），别改 handler 内部。
3. **P4-4（IP 白名单）/ P4-5（访问 token）**：本卡**不鉴权** ⇒ ⚠️ **在它们落地之前，这个端点不许暴露到公网**。
4. **P4-6（usage 落库）**：本卡**不记 usage** ⇒ P4-6 要在 handler 外面包一层（或在 handler 里加一个钩子）。
5. **P4-7（对外错误码映射）**：本卡把上游错误**一律映射成 502** ⇒ P4-7 把它拆成「策略拒绝 400 / 额度耗尽 429 / 白名单 403 / 上游故障 502」。
   ⇒ P4-7 需要一个「从错误里拿到分类」的入口 —— 本卡的 `failureSummary` **不导出**（它是日志用的），
   P4-7 应当直接用 `errmap.From(err)`（它已经导出了 `pool.Failure`）。
   ⚠️ **P4-7 还要决定「机器码要不要下发到响应体」**（L23）——
   协议层的 `BadRequest.Code` 已经区分好了 `unsupported_n` / `unsupported_response_format`，
   但**本卡不把它们下发**（`ErrorDetail.Code` 恒 `null`）⇒ P4-7 若要下发，**自己加 `writeError` 的变体**，
   **不许改现有四参签名**（Task 2 已按四参写好调用点）。
6. **资产服务器（`response_format: "url"`）**：本卡只支持 `b64_json` ⇒ 另开一张卡做「图片资产 + 短链 URL」。
7. **`imgapi.New` 的代理错误分支没有脱敏**（`"imgapi: set proxy: %w"`、`"auth: invalid proxy: %w"`）
   ⇒ **另开一张卡**给 `internal/imgapi` / `internal/auth` 补代理口令脱敏。本卡的做法是**网关自己不回显原始错误**（L21），
   但那只是**兜底**，根因还在上游那两个包里。
8. **`internal/gateway` 还没有 `cmd/` 入口** —— 谁起进程、配置从哪读、账号池的 DB 文件在哪 ⇒ 另开一张卡（P4-x 或 P4-8）。
9. **网关的日志现在只能记「错误类型」**（L21：日志里也不回显原始错误；而池/sqlite 的错误文本是否带凭据**本卡判不了** ⇒ 无法证伪就不放行）⇒ 运营侧看不到原始原因。**P4-7 落地统一日志时要给一条「可脱敏的错误日志」通道**（脱敏函数放 `internal/util` 或 `internal/imgapi` 那边，**不要复制第二份**）。

---

## 八、Task 划分

### Task 1: 协议层 —— OpenAI 兼容的请求/响应/错误体

**Files:**
- Create: `internal/gateway/openai.go`
- Create: `internal/gateway/openai_test.go`（**包名 `gateway`**）

**Produces:**
- `gateway.ImagesPath`、`gateway.ModelGPTImage2`、`gateway.ModelAuto`、`gateway.ResponseFormatB64`
- `gateway.ImageRequest`（含 `Validate` / `UpstreamModel` / `GenerateOptions`）
- `gateway.ImageData` / `gateway.ImageResponse` / `gateway.ErrorDetail` / `gateway.ErrorResponse`
- `gateway.BadRequest`（映射 400）
- `gateway.ParseImageRequest(body []byte) (ImageRequest, error)`

**Interfaces:**
- Consumes: `imgapi.GenerateOptions`、`imgapi.Image`。
- Produces（给 Task 2 用）：`ParseImageRequest`、`ImageRequest.GenerateOptions()`、`buildImageResponse`、
  `writeJSON`、`writeError`、`BadRequest`。

### Task 2: 编排层 —— HTTP 接线 + 取号/生图/归还 + 池的接线点

**Files:**
- Create: `internal/gateway/server.go`
- Create: `internal/gateway/server_test.go`（**包名 `gateway`**）
- Create: `internal/gateway/scheduler.go`

**Interfaces:**
- Consumes: Task 1 的 `ParseImageRequest` / `ImageRequest.GenerateOptions()` / `buildImageResponse` / `writeJSON` / `writeError`；
  `pool.Scheduler`、`pool.Lease`、`pool.Trigger`、`pool.Params`、`pool.ErrNoAvailableAccount`、
  `pool.ForbiddenPolicy`、`pool.SchedulerOptions`；`errmap.Map`；`imgapi.GenerateOptions` / `imgapi.Result` / `imgapi.Error`。
- Produces: `gateway.Server`、`gateway.NewServer`、`gateway.AccountPool`、`gateway.ImageClient`、`gateway.ClientFactory`、
  `gateway.NewImgapiClient`、`gateway.NewScheduler`、`gateway.DefaultMaxCandidates`。
  ⚠️ **`gateway.NewImgapiClient` 是实施者加的导出符号**（原 Produces 清单漏了它）——
  **不许删**：L18 要求「账号 → 生图客户端」的映射全仓只有一份，而本卡**没有 `cmd/` 入口** ⇒
  没有这个适配闭包，那份唯一映射在本卡里**一处都不会被引用** ⇒ L18 无法自证；而且 **I-2 正冲着它**。

---

## 明确**不做**的事（本卡范围外）

- **不做鉴权**（P4-5）、**不做 IP 白名单**（P4-4）、**不限流**（P4-3）、**不落 usage**（P4-6）。
- **不做多图拆分**（P4-2）—— `n > 1` 明确 400。
- **不做资产服务器** —— `response_format: "url"` 明确 400。
- **不接 `cmd/` 入口** —— 谁起进程是另一张卡。
- **不改 `internal/pool`** —— 池的接口本卡**只读**。
- **不改 `internal/imgapi`** —— 上游没旋钮就是没旋钮（`size` / `quality` 接受但忽略）。
- **不实现手机短信验证码。**

---

## 协调方订正与验证记录

> ⚠️ **协调方在派发前对参考实现做过三处订正**（都在上面正文里改好了，**逐字照抄即可**）：
>
> 1. **§三·3.1 `writeJSON` 的第一参数**：原写成笔误的 `httpWriter` ⇒ 已改成 `http.ResponseWriter`。
> 2. **§三·3.1 的 import 块**：原来多了一个没用到的 `"bytes"`、又缺了 `"net/http"` ⇒ 已改成
>    `encoding/base64` / `encoding/json` / `fmt` / `net/http` / `strings` + `gptrgtry/internal/imgapi`。
>    ⚠️ **这条是编译验出来的** —— 不编译就发现不了。
> 3. **§三·3.2 的两处文档注释**：`ClientFactory` 与 `upstreamMessage` 的续行原本是**缩进**的
>    （`//   Go 的函数类型…`）⇒ Go 1.19+ 的 gofmt 会把它当成代码块重排成 `//\t…`（账本 **M326**）
>    ⇒ 已改成**不缩进**的续行，现在四个 Go 代码块**全部 gofmt-clean**。
>
> ✅ **参考实现已在仓库的一份临时副本里验过**（副本用完即删，**未进仓库**）：
> - 把上面三个实现块**从本文件里抽出来**放进副本的 `internal/gateway/` ⇒
>   `go build ./...` **通过**、`go vet ./internal/gateway/...` **干净**；
> - `gofmt -d` 逐块验过 ⇒ **四个块全干净**；
> - 另写了 **11 条冒烟用例**（不随本卡交付，只是协调方的验证手段）⇒ **全绿**，逐条覆盖 §五 里可离线验证的行为：
>   200 + `created` 是 unix 秒 + 标准 base64 能解回原始字节；
>   非法 JSON / 空 prompt / 纯空白 prompt / `n=2` / `response_format:"url"` / 不认识的 model ⇒ **400 且一次都没取号**；
>   未知字段（`background` / `output_format` / `partial_images`）⇒ **不报错**；
>   路径不对 ⇒ **404**、方法不对 ⇒ **405**（都没取号）；
>   `ErrNoAvailableAccount` ⇒ **503** 且没调生图；
>   上游 401/429/403/额度用尽/策略拒绝/5xx/网络错 ⇒ 归还的 trigger 依次是
>   `TriggerUnauthorized` / `TriggerRateLimited` / `TriggerForbidden` / `TriggerQuotaExhausted` /
>   `TriggerContentPolicy` / `TriggerTransient` / `TriggerTransient`，响应 **502**；
>   错误文本里塞了代理口令 ⇒ **响应体与日志里都没有**；
>   上游没给图 ⇒ **502** + `TriggerTransient`；
>   提示词首尾空白**原样下发**；
> - 全仓 `go test ./... -count=1` ⇒ **24 个包全绿**（22 个有测试 + 2 个没有测试文件），含新加的 `internal/gateway`。
>
> ⚠️ **冒烟里没覆盖的一条**：T2.15 的真 sqlite + 真 `pool.Scheduler` 端到端 —— 那条留给实现者写。
>
> ⚠️ **实现者注意**：`errmap.Map(err)` 在 `err != nil` 时**永远**返回 `ok=true`
> （分不出来的错也归 `TriggerTransient`，见 `internal/pool/errmap/errmap.go:60-73`）
> ⇒ §三·3.2 里那个 `else { trigger = pool.TriggerTransient }` 分支**实际不可达**。
> 留着它是防御性的（防 `errmap.Map` 以后改语义），但**别把它当成一条有意义的分支**。

---

### fix 轮 1（2026-12-03 03:2x）的协调方裁决 —— **本节是本轮修复的权威依据**

> ⚠️ **Task 2 的任务评审**：规格符合性 ❌ / 代码质量 ❌，**0 Critical / 2 Important / 10 Minor**。
> 下面五条是**协调方裁决 + 补充**，实施者**只做这些**（其余 Minor 记进账本，不进修复循环）。

1. **I-1（Important）—— `upstreamMessage` 的 `*imgapi.Error` 分支**（`server.go:187-193`）**双向零覆盖**：
   改成 `return err.Error()` ⇒ 整包全绿；**反过来把整条分支删掉**（永远返回固定文案）⇒ 同样全绿。
   ⚠️ `internal/imgapi` 对上游的**所有**失败（401/403/429/5xx、正文拒绝文案）产出的都是 `*imgapi.Error`
   ⇒ **生产里这是主路径**，而 L21「客户端拿到的是固定文案**（或已脱敏的 `imgapi.Error.Message`**）」的
   **后半句没有测试保护**。
   ⇒ **修法**：T2.14 加第三个子用例（上游 `*imgapi.Error` ⇒ 响应体**出现**那条已脱敏的 `Message`
   且**不含**秘密占位值）+ 新变异 **P41-M13**。
2. **I-2（Important）—— `NewImgapiClient` 把账号的 `ProxyURL` 丢掉 ⇒ 整包全绿**：
   将来谁把这段「适配」改成「自己拼一份映射」，代理会**静默丢掉**、每个号从同一个 IP 出去，
   **没有一条用例会红**。§四·4 明写「建生图客户端 ⇒ **账号自己的代理** + 设备 id + 指纹模板」。
   ⇒ **修法**：新增 **T2.17**（见 §五 的表）。
3. **L12 vs 参考实现 —— 协调方裁决：L12 优先**（**决策优先于参考实现**）：
   L12 的状态码表明写「**网关内部错误（建客户端失败等）⇒ 500**」，而 §三·3.2 的参考实现写成了
   **502 / upstream_error** ⇒ **brief 自相矛盾**。**客户端构造失败时上游根本没被访问**，
   502（「上游坏了」）是误导 ⇒ **改成 500 / `internal_error`**，并把 §三·3.2 的参考实现同步改成 500
   （本文件已改好），测试期望同步改，加变异 **P41-M14** 钉住。
4. **L21 是安全底线 —— 协调方把评审标的 Minor 升格**：
   L21 明写「网关**不回显原始错误**，**日志里也不回显**」且「日志里只记**分类 + 状态码 + 账号 id**」。
   - ⇒ 「取号失败」「归还账号失败」两条日志**不许回显原始错误文本** ⇒ 改成只记**错误类型**（`%T`）+ 账号 id。
     ⚠️ **理由**：池/sqlite 的错误文本是否带凭据**本卡判不了**（评审的「⚠️ 无法判定」项 1）
     ⇒ **无法证伪就不放行**。可观测性的损失记进 §七·9（交给 P4-7）。
   - ⇒ `failureSummary` 必须带上**状态码**（`分类/状态码`，如 `unauthorized/401`）
     ⇒ 5xx（`imgapi.Error.Kind == nil`）也能与「不是 imgapi.Error」区分开。
5. **协调方补的两条**（评审没提，但一并改）：
   - `res == nil` 的守卫（`ImageClient` 若返回 `(nil, nil)` ⇒ 原实现会 panic）；
   - 「客户端构造失败」这条路径**一条日志都不记** ⇒ 运营侧完全失聪 ⇒ 补一条安全日志
     （**账号 id + 错误类型**，**不回显原始文本**）。

---

### fix 轮 2（2026-12-03 03:3x）的协调方裁决 —— **本节是本轮修复的权威依据**

> ⚠️ **fix 轮 1 的 scoped 复审**：**I-1 关闭 ✅ / I-2 关闭 ✅**，但裁决 **不通过** ——
> **0 Critical / 1 Important / 4 Minor**，那条 Important 是**覆盖缺口**
> （`res == nil` 守卫**零测试保护** —— 删掉它**整包仍然全绿**）。
> 复审报告：`docs/orchestration/reports/P4-1-task2-rereview.md`。
> 协调方**独立复验**过：删掉 `res == nil ||` ⇒ 整包仍全绿；删掉后用 `(nil, nil)` 客户端 ⇒
> **panic**（nil 指针解引用，栈顶 `handleImages`）⇒ 还原守卫 ⇒ 502 + 「上游没有返回图片」。

1. **【Important】`res == nil` 守卫必须有用例咬住** ⇒ 新增 **T2.18**。
   ⚠️ 用例里要用 `defer`/`recover()` **把 panic 变成一条干净的断言失败** ——
   否则 P41-M15 变异时**整个测试二进制崩掉**，所有用例的结果都没了。
2. **【复审 R-3】T2.14 第三个子用例的判据改成逐字相等**（`resp.Error.Message == safeMessage`）。
   ⚠️ 原来那两条否定断言依赖 `internal/imgapi` 的 `Error()` 拼装形状 ⇒
   imgapi 一改形状，**P41-M13 就变成假绿**（响应体已被原文污染，用例却全绿）。
   ⇒ 改完之后 **P41-M13 必须仍然变红**。
3. **【复审 R-1】`failureSummary` 加直接断言** ⇒ 新增 **T2.19**（8 种输入）。
4. **【复审 R-2 + 账本 M433】三条日志的「存在性」与「内容安全」都要有断言** ⇒ 新增 **T2.20**。
   ⚠️ **协调方的判断**：「取号失败」那条**够得上 Important**（改回 `%v` ⇒ 池/sqlite 的原始错误文本
   回到日志里 ⇒ 正是本卡「无法证伪就不放行」要防的事）⇒ 本轮一并补掉。
5. **【复审 R-4 + 账本 M434】T2.17 加直读断言**（`GetProxy() == acc.ProxyURL`，**逐字相等**）。
   ⚠️ 原手法只能抓住「代理被丢掉」，抓不住「代理被**篡改/裁剪**」。
6. **协调方的范围裁决**：本轮**只改 `internal/gateway/server_test.go`** ——
   `server.go` 的守卫**已经在位**，**一个字都不用改**。
   ⚠️ 按 SDD 的规矩 Minor 不进修复循环；但这 4 条 Minor 与那条 Important **同属一处覆盖缺口**
   （都是「本轮声称关掉的东西没有变异保护」）、**都在同一个测试文件**、且改动**全是加断言**
   ⇒ **一并修**，不留给最终评审（最终评审再翻一遍这些地方只是重复劳动）。
