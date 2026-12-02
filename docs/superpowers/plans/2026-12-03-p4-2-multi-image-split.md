# P4-2 多图拆分（n 次单请求）+ 内部重试 —— 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `POST /v1/images/generations` 支持 `n > 1`：网关把一个 n 图请求**拆成 n 个单图子请求**（每个子请求自己取号、自己生图、自己归还），聚合回 OpenAI 形状的 `data` 数组；并给每个子请求实现规格 §5.1 的**内部重试**（换号重试，终态仍是 502）。

**Architecture:** 拆分与重试都放在**编排层**（新文件 `internal/gateway/images.go`），协议层只负责「`n` 的取值范围」。一个子请求 = 一次完整的「取号 → 建客户端 → 生图 → 归还」，与 P4-1 的单图路径**逐字同构**；子请求失败时**换号重试**（可重试性由池的 trigger 决定：策略拒绝不重试，其余上游失败都重试），任一子请求耗尽重试 ⇒ **整个请求失败**（不返回部分成功）。

**Tech Stack:** Go 1.25、标准库 `net/http`、`net/http/httptest`（本卡全部离线）、`modernc.org/sqlite`（沿用 P4-1 的真库端到端用例）。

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
- ⚠️ **变异必须让「断言失败」变红,不能是「编译失败」**（硬约束 #13）：凡是删掉某个值就可能让某个导入/变量没人用的写法,**要么保持那个导入仍被使用**,**要么换一种写法**。

---

## 一、现状（**代码事实**，不是推测）

| 事实 | 位置 |
|---|---|
| ✅ **P4-1 已落地**（commit `cb9ea5c`~`5645efa`）—— 协议层 `openai.go` + 编排层 `server.go` + `scheduler.go`，用例 `openai_test.go`（T1.1~T1.9）+ `server_test.go`（T2.1~T2.20） | `internal/gateway/` |
| ⚠️ **`ImageRequest.N` 现在只支持 1**：`Validate()` 里 `if r.N > 1 { return &BadRequest{…, Code: "unsupported_n"} }` ⇒ `n=2` 直接 400 | `internal/gateway/openai.go`（`Validate()`） |
| ⚠️ **`ParseImageRequest` 把缺省值落定**：`Model` 空 ⇒ `auto`；`N <= 0` ⇒ **1**；`ResponseFormat` 空 ⇒ `b64_json` | `internal/gateway/openai.go`（`ParseImageRequest`） |
| `handleImages` 的现状：**一次请求只取一个号、生一次图**（`s.pool.Acquire` → `s.client(...)` → `client.Generate` → `defer` 归还） | `internal/gateway/server.go` |
| ⚠️ **P4-1 的上游错误一律 502**（401/403/429/额度用尽/策略拒绝都是 502），细分映射是 **P4-7** 的活 | `internal/gateway/server.go`（`handleImages`）、P4-1 方案 §二 L12 |
| ⚠️ **P4-1 的 `handleImages` 不重试**：上游失败 ⇒ 记日志 ⇒ 写 502 ⇒ 返回（换号只体现在**归还时的 trigger**上） | `internal/gateway/server.go` |
| P4-1 的四条日志**措辞是契约**（`server_test.go` 的 T2.20 按措辞断言）：`取号失败: 类型=%T` / `归还账号失败: id=%d 类型=%T` / `生图客户端构造失败: id=%d 类型=%T` / `生图失败: id=%d %s` | `internal/gateway/server.go`、`internal/gateway/server_test.go` |
| `upstreamMessage(err)` 给 `*imgapi.Error` 的**已脱敏** `Message`，其它错误给固定文案「上游请求失败」 | `internal/gateway/server.go` |
| `failureSummary(err)` 给「分类/状态码」（如 `unauthorized/401`），**不带原始错误文本** | `internal/gateway/server.go` |
| `errmap.Map(err) (pool.Trigger, pool.Params, bool)` —— 上游错误 ⇒ 池的触发（401→`TriggerUnauthorized` / 429→`TriggerRateLimited` / 403→`TriggerForbidden` / 额度用尽→`TriggerQuotaExhausted` / 策略拒绝→**`TriggerContentPolicy`** / 其它→`TriggerTransient`） | `internal/pool/errmap/errmap.go:74` |
| ⚠️ **策略拒绝在状态机里是「账号无罪」**（`TriggerContentPolicy` ⇒ 回 `fresh`）⇒ 换号重试**没有意义**（提示词本身还是会被拒） | `internal/pool/state.go`（`stepRequestOutcome`） |
| ⚠️ **`pool.ErrNoAvailableAccount` = 池里没有可领的号**（不是上游坏了） | `internal/pool/store.go` |
| `pool.Scheduler.Acquire` 在池空时会先回收过期租约再试一次 ⇒ 仍然空 ⇒ `ErrNoAvailableAccount` | `internal/pool/lease.go`（`Acquire`） |
| ⚠️ **`pool.Scheduler` 只领 `StatusFresh` 的号** ⇒ 一个号失败后进了冷却/待续期/嫌疑/额度用尽，**下一次 Acquire 不会再拿到它** ⇒ 「重试换号」是**天然**的 | `internal/pool/lease.go`（`pickCandidates`） |
| `ServerOptions{Now, Logger}`；`Server{pool, client, now, logger}` | `internal/gateway/server.go` |
| `ImageClient` 接口只有 `Generate(ctx, opts) (*imgapi.Result, error)`；**实现可能返回 `(nil, nil)`** ⇒ `res == nil` 守卫必须留着 | `internal/gateway/server.go`、`internal/gateway/server_test.go`（T2.18） |
| `buildImageResponse(created int64, images []imgapi.Image) ImageResponse` —— 把**给定的所有图**放进 `data` | `internal/gateway/openai.go` |
| `imgapi.Result{ConversationID, Images []Image, Text}`；`imgapi.Image{FileID, Filename, MIME, Data []byte}` | `internal/imgapi/conversation.go` |
| ⚠️ **`imgapi.GenerateOptions` 只有 `Prompt` 与 `Model`** —— 上游**没有** `n` 旋钮 ⇒ 多图只能靠「多打几次」 | `internal/imgapi/conversation.go` |
| 规格 §8.2：「客户端要 n 张 ⇒ 网关拆成 n 个单图请求」；规格 §10#5：「多图拆分:n 张并行还是串行?允许同一账号承担多张吗?」—— **两个都还没定** | `docs/superpowers/specs/2026-12-01-gpt-img2-gateway-platform-design.md` |
| 规格 §5.1 的「对调用方」一列：401/429/403/额度用尽/5xx ⇒ **内部重试**；策略拒绝 ⇒ **不换号**、终态 400 | 同上 |
| ⚠️ **P4-6 的坑**：「多图拆分后按**张数**记,不按 HTTP 请求数记」 | `docs/orchestration/tasks/P4-6.md` |
| ⚠️ **P4-7 的目标**：「把内部错误分类映射成对外 HTTP 状态码」（策略拒绝 400、额度耗尽 429、上游故障 502、白名单 403） | `docs/orchestration/tasks/P4-7.md` |

---

## 二、决策

**L1 —— `n` 的取值范围：`1 <= n <= 10`。**
- 上限 **10** 与 OpenAI 的接口约定一致；上限存在的实质理由是**账号额度**：每张图都要烧一个号的额度。
- `n <= 0`（缺省 / 0 / 负数）⇒ **落定 1**（沿用 P4-1 的 `ParseImageRequest` 行为，**不改**）。
- `n > 10` ⇒ **400**，`Code` 仍叫 **`unsupported_n`**（机器可读码不改名，调用方的旧判据继续有效）。

**L2 —— `n > 1` 不再是错误。**
P4-1 的 `Validate()` 里 `if r.N > 1 {…}` 整块**删掉**，换成 `if r.N > MaxImages {…}`。
⚠️ **不许「静默只返一张」** —— 客户端要 3 张却只拿到 1 张，比直接报错难查得多（P4-1 的 L7 原话）。

**L3 —— 拆分在编排层，且是**串行**。**
- 规格 §10#5 的待定问题，本卡**拍板串行**。
- 理由：① 账号池是**稀缺资源**（可用号数受额度与冷却限制），并行 n 路会把「取号失败」的概率放大 n 倍；② 串行的失败语义最简单（哪一张失败、失败在哪一次尝试，都说得清）；③ 延迟是 max 而非 avg —— 规格 §8.2 已经认了这个代价。
- ⚠️ **并行拆分留给分布式阶段**（P5 阶段各节点各自串行，节点间并行）。

**L4 —— 一个子请求 = 一次完整的「取号 → 建客户端 → 生图 → 归还」。**
与 P4-1 的单图路径**逐字同构**（同一个函数、同一套日志、同一套归还语义）。
⚠️ 差别**只有一处**：失败时**不直接写响应**，而是把错误包成 `*gatewayError` 交回上层。

**L5 —— 每个子请求独立重试（内部重试）；**可重试性由池的 trigger 决定**。**
- 规格 §5.1：401 / 429 / 403 / 额度用完 / 5xx ⇒ **内部重试**；策略拒绝 ⇒ **不换号**。
- ⇒ **`TriggerContentPolicy` 不重试**（账号无罪，换号也没用，换过去还是被同一个提示词拒）；**其余上游失败都重试**。
- ⚠️ **每次重试都重新取号** —— 出错的号已经进了冷却/待续期/嫌疑/额度用尽，`pool.Scheduler` 本来就只领 `fresh` 的号 ⇒ 「换号」是天然的，不用额外记「已用过哪些号」。
- ⚠️ **池里没号（`ErrNoAvailableAccount`）不重试**（重试也换不出号）；**建客户端失败不重试**（500 是网关侧的问题，见 L7）。

**L6 —— 重试上限：`DefaultMaxAttempts = 3`（1 次首发 + 2 次重试），每个子请求各自一份预算。**
- 3 的取法：401 / 403 / 429 / 额度用完各会让一个号进冷却 —— 3 次都失败才把失败交出去；再多次只是多烧几个号的额度。
- **每个子请求各自一份预算**（不是整个请求共享）：否则第 2 张图会因为第 1 张耗尽预算而只试 1 次。
- 整个请求的取号次数上限 = `n × 3`。
- 可配：`ServerOptions.MaxAttempts int`（`<= 0` ⇒ `DefaultMaxAttempts`）。

**L7 —— 状态码口径（沿用 P4-1，不抢 P4-7 的活）。**

| 情况 | 状态码 |
|---|---|
| 请求体不合法（JSON 错 / prompt 空 / model 不认识 / **n > 10** / response_format 不支持） | **400** |
| 路径不对 / 方法不对 | **404** / **405** |
| **首发**就取不到号（`ErrNoAvailableAccount`） | **503** |
| **重试期间**取不到号 | **保留上一次的上游失败（502）** —— 见 L8 |
| 上游生图失败（**含** 401/403/429/额度用尽/策略拒绝） | **502** |
| 网关内部错误（建客户端失败等） | **500** |

⚠️ **策略拒绝在本卡仍返回 502**（不特殊处理）—— 细分映射（策略拒绝 ⇒ 400）是 **P4-7** 的活；本卡只保证「**策略拒绝不重试**」（L5）。

**L8 —— 失败语义：任一子请求耗尽重试 ⇒ **整个请求失败**；已生成的图片丢弃；所有账号都归还。**
- **不返回部分成功**：OpenAI 兼容的响应形状里没有「部分成功」这一说，返回一半会让客户端难以处理（客户端要么当成功收下几张，要么当失败重试整单 —— 后者会重复扣额度）。
- 每个子请求自己 `defer` 归还 ⇒ **不论成败，号都会归还**（P4-1 的 L14 语义在重试路径上同样成立）。
- ⚠️ **重试期间池空 ⇒ 保留上一次的上游失败（502）而不是 503**：这次请求的根因是「上游失败」，池空只是让它没法再试了；而**首发**就池空 ⇒ 503（「池里没号，等一会儿再来」）。这条不对称是**刻意**的，它让 §5.1 的「终态 502」在单号场景下成立。

**L9 —— 聚合：`data` 的长度恒等于 `n`；`created` 只有一个。**
- 每个子请求**只贡献一张图**（`res.Images[0]`）⇒ `len(data) == n` 是**硬保证**。
- ⚠️ 上游真给了多张图时，**丢掉多余的**（并记一行日志：只记张数，不含任何凭据）。
- `created` 是**整请求一个**（unix 秒），不是每张一个。

**L10 —— 同一账号可以承担多张图。**
- 规格 §10#5 的第二个待定问题，本卡**拍板允许**。
- 理由：串行 + 用完即归还 ⇒ 下一个子请求完全可能又领到它；池本身按「被用得最少」排序，天然会把用过的号排到后面；号级冷却负责挡住「短时间连续生图」。
- ⚠️ **不实现「一个请求内排除已用过的号」** —— 那需要额外的状态与额外的一致性保证，收益只是极边缘的频率限制，而那本来就有号级冷却在管。

**L11 —— 实现落点：三个文件。**
- **新建 `internal/gateway/images.go`**：拆分 / 重试 / 聚合 + `*gatewayError`（本卡的交付物）。
- **改 `internal/gateway/openai.go`**：加 `const MaxImages = 10`，改 `Validate()` 的 `n` 校验与 `ImageRequest.N` 的注释。
- **改 `internal/gateway/server.go`**：`Server` 加 `maxAttempts` 字段、`ServerOptions` 加 `MaxAttempts`、`handleImages` 改成「调 `generateAll` + 按 `*gatewayError` 写响应」。
- ⚠️ `server.go` 里的 `errmap` 导入**移到 `images.go`**（重构后 `server.go` 不再用它）；`imgapi` / `pool` / `imgquota` 三个导入**留在 `server.go`**（`ImageClient` 接口、`AccountPool` 接口、`NewImgapiClient` 还要用）。

**L12 —— P4-1 的四条日志措辞与位置**一字不改**。**
重构会把「取号 / 建客户端 / 生图 / 归还」搬进 `images.go`，但日志的**措辞**与**出现时机**必须逐字保留 ⇒ P4-1 的 T2.20 不许改断言。

**L13 —— `n > 1` 会让一次请求消耗 n 倍额度 ⇒ 限流（P4-3）应按「张数」计。**
本卡不实现限流，但**义务写给 P4-3**：按请求数限流时，`n=10` 就能一次吃掉 10 个号的额度。

**L14 —— 不实现部分成功、不实现并行拆分、不实现 `response_format: "url"`、不记 usage、不细分对外错误码。**
（分别属于 P4-3/P4-4/P4-5/P4-6/P4-7 与另开的资产服务器卡。）

---

## 三、参考实现（**照抄**）

### 3.1 `internal/gateway/openai.go` —— 只改三处

**改动 1**：在 `const ResponseFormatB64 = "b64_json"` 那段之后，加：

```go
// MaxImages 是一次请求最多要几张图。
//
// ⚠️ 10 与 OpenAI 的接口约定一致;上限存在的实质理由是**账号额度** ——
// 每张图都要烧一个号的额度,n 越大越快把池子打空。
const MaxImages = 10
```

**改动 2**：`ImageRequest.N` 的字段注释换成：

```go
	// N 是要几张图;<= 0 ⇒ 1;> MaxImages ⇒ 400。
	//
	// ⚠️ **上游没有 n 这个旋钮** ⇒ n > 1 由网关**拆成 n 个单图子请求**去拼
	// (见 internal/gateway/images.go)。
	N int `json:"n"`
```

**改动 3**：`Validate()` 里那一整块

```go
	if r.N > 1 {
		// ⚠️ **不许静默只返一张** —— 客户端要 3 张却只拿到 1 张,比直接报错难查得多。
		return &BadRequest{
			Message: fmt.Sprintf("n=%d 暂不支持(只支持 n=1)", r.N),
			Type:    "invalid_request_error",
			Code:    "unsupported_n",
		}
	}
```

换成

```go
	if r.N > MaxImages {
		// ⚠️ **不许静默只返几张** —— 客户端要 11 张却只拿到 1 张,比直接报错难查得多。
		return &BadRequest{
			Message: fmt.Sprintf("n=%d 超出上限(最多 %d 张)", r.N, MaxImages),
			Type:    "invalid_request_error",
			Code:    "unsupported_n",
		}
	}
```

⚠️ **`ParseImageRequest` 的缺省落定（`if req.N <= 0 { req.N = 1 }`）一个字都不改。**

### 3.2 `internal/gateway/images.go` —— **新文件，全文照抄**

```go
package gateway

import (
	"context"
	"errors"
	"net/http"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/errmap"
)

// DefaultMaxAttempts 是一个子请求最多试几次(含第一次)。
//
// ⚠️ **1 次首发 + 2 次重试** —— 规格 §5.1 的「内部重试」。
// 为什么是 3:401 / 403 / 429 / 额度用完 各会让一个号进冷却,
// 3 次都失败才把失败交出去(再多次也只是多烧几个号的额度)。
const DefaultMaxAttempts = 3

// 对外的错误类别(OpenAI 的 error.type)。
//
// ⚠️ **与 P4-1 的 writeError 调用点逐字一致** —— P4-1 的用例按这些字符串断言。
const (
	// kindUpstreamError 是「上游生图失败」。
	kindUpstreamError = "upstream_error"
	// kindNoAccount 是「池里没有可领的账号」。
	kindNoAccount = "no_account_available"
	// kindInternalError 是「网关自己的问题」。
	kindInternalError = "internal_error"
)

// gatewayError 是网关内部的一次失败 —— 带上**对外的**状态码与文案。
//
// ⚠️ **cause 只进日志,绝不进错误文本** —— 上游原文可能带 token / cookie / 代理口令。
type gatewayError struct {
	// status 是对外的 HTTP 状态码。
	status int
	// kind 是 OpenAI 形状的 error.type。
	kind string
	// message 是给调用方的安全文案。
	message string
	// retryable 表示这次失败**换号重试**有没有意义。
	//
	// ⚠️ **只有上游失败才可重试** —— 池里没号(503)与建客户端失败(500)
	// 都是网关侧的问题,重试只会白烧额度。
	retryable bool
	// cause 是原始错误 —— **只进日志**。
	cause error
}

// Error 实现 error。
func (e *gatewayError) Error() string { return e.message }

// generateAll 把一个请求拆成 n 个单图子请求,依次跑完,聚合出一批图。
//
// ⚠️ **串行** —— 规格 §10#5 的待定问题,本卡拍板串行(理由见 §二 L3)。
// ⚠️ **任一子请求失败 ⇒ 整个请求失败** —— 不返回部分成功(见 §二 L8)。
func (s *Server) generateAll(ctx context.Context, req ImageRequest) ([]imgapi.Image, error) {
	opts := req.GenerateOptions()
	out := make([]imgapi.Image, 0, req.N)
	for i := 0; i < req.N; i++ {
		img, err := s.generateWithRetry(ctx, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	return out, nil
}

// generateWithRetry 对**一个**子请求做「首发 + 最多 MaxAttempts-1 次重试」。
//
// ⚠️ **每次重试都重新取号** —— 出错的号已经进了冷却 / 待续期 / 嫌疑 / 额度用尽,
// 状态机不会再把它交回来 ⇒ 「换号」是天然的。
func (s *Server) generateWithRetry(ctx context.Context, opts imgapi.GenerateOptions) (imgapi.Image, error) {
	attempts := s.maxAttempts
	if attempts <= 0 {
		attempts = DefaultMaxAttempts
	}
	// ⚠️ **上限是尝试次数**(不是重试次数):3 = 首发 + 2 次重试。
	limit := attempts
	var last *gatewayError
	for attempt := 1; attempt <= limit; attempt++ {
		if attempt > 1 {
			// ⚠️ **客户端断了就不要再打上游** —— 每次重试都会白烧一个号的额度。
			// ⚠️ 只在**重试前**查:第一次尝试照 P4-1 的样子照打
			// (P4-1 的「归还用不带取消的 context」那条用例依赖这一点)。
			if err := ctx.Err(); err != nil {
				// ⚠️ 能走到这里说明前面已经失败过 ⇒ last 一定非 nil。
				return imgapi.Image{}, last
			}
		}
		img, err := s.generateOnce(ctx, opts)
		if err == nil {
			return img, nil
		}
		var ge *gatewayError
		if !errors.As(err, &ge) {
			return imgapi.Image{}, err
		}
		// ⚠️ **重试期间池里没号 ⇒ 保留上一次的上游失败**(502 而不是 503):
		// 「上游失败」才是这次请求的根因,池空只是让它没法再试了。
		// 首发就取不到号(没有上一次失败)⇒ 503(池里没号,等一会儿再来)。
		if last != nil && ge.kind == kindNoAccount {
			return imgapi.Image{}, last
		}
		last = ge
		if !ge.retryable {
			return imgapi.Image{}, ge
		}
	}
	if last == nil {
		// ⚠️ 理论上到不了(limit >= 1)⇒ 兜底成 500,别把 nil 交出去。
		return imgapi.Image{}, &gatewayError{
			status:  http.StatusInternalServerError,
			kind:    kindInternalError,
			message: "网关内部错误",
		}
	}
	return imgapi.Image{}, last
}

// generateOnce 做**一次**完整的「取号 → 建客户端 → 生图 → 归还」。
//
// ⚠️ 与 P4-1 的单图路径**逐字同构** —— 差别只有一处:
// 失败时**不直接写响应**,而是把错误包成 *gatewayError 交回去。
func (s *Server) generateOnce(ctx context.Context, opts imgapi.GenerateOptions) (imgapi.Image, error) {
	// 取号。
	lease, err := s.pool.Acquire(ctx, nil)
	if err != nil {
		if errors.Is(err, pool.ErrNoAvailableAccount) {
			// ⚠️ 503 = 「等一会儿再来」(池里没号了),**不是** 502(上游坏了)。
			return imgapi.Image{}, &gatewayError{
				status:  http.StatusServiceUnavailable,
				kind:    kindNoAccount,
				message: "当前没有可用的账号",
				cause:   err,
			}
		}
		// ⚠️ **L21:日志里也不回显原始错误** ⇒ 只记错误**类型**
		// (池/sqlite 的错误文本是否带凭据**本卡判不了**,无法证伪就不放行)。
		s.logf("取号失败: 类型=%T", err)
		return imgapi.Image{}, &gatewayError{
			status:  http.StatusInternalServerError,
			kind:    kindInternalError,
			message: "网关内部错误",
			cause:   err,
		}
	}

	// ⚠️ **账号无论成败都归还,而且只归还一次** —— defer 保证早退路径也归还。
	trigger := pool.TriggerSuccess
	params := pool.Params{Now: s.now()}
	defer func() {
		// ⚠️ **归还用不带取消的 context** ——
		// 客户端断连不该让号一直挂在 in_use(要等租约到期才回收)。
		if _, err := s.pool.Release(context.WithoutCancel(ctx), lease, trigger, params); err != nil {
			// 归还失败 ⇒ 号会挂在 in_use,到期由回收器收回来。
			// ⚠️ **L21:日志里也不回显原始错误** ⇒ 只记错误**类型** + 账号 id。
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
		return imgapi.Image{}, &gatewayError{
			status:  http.StatusInternalServerError,
			kind:    kindInternalError,
			message: "生图客户端构造失败",
			cause:   err,
		}
	}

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
		return imgapi.Image{}, &gatewayError{
			status:  http.StatusBadGateway,
			kind:    kindUpstreamError,
			message: upstreamMessage(err),
			// ⚠️ **策略拒绝不重试**(规格 §5.1:「不换号」,账号无罪)——
			// 换号重试只会白烧额度,提示词本身还是会被拒。
			retryable: trigger != pool.TriggerContentPolicy,
			cause:     err,
		}
	}
	if res == nil || len(res.Images) == 0 {
		// ⚠️ 上游说成功了却没给图(或给了个 nil)⇒ 算系统级失败(换号),不是调用方的锅。
		trigger = pool.TriggerTransient
		return imgapi.Image{}, &gatewayError{
			status:    http.StatusBadGateway,
			kind:      kindUpstreamError,
			message:   "上游没有返回图片",
			retryable: true,
		}
	}
	// ⚠️ **一个子请求只贡献一张图** —— 上游没有 n 这个旋钮,
	// 一次对话就是一张 ⇒ len(data) == n 是硬保证。
	// 上游真给了多张时,多余的丢掉(日志里只记张数,不含任何凭据)。
	if len(res.Images) > 1 {
		s.logf("上游给了 %d 张图,只取第一张", len(res.Images))
	}
	return res.Images[0], nil
}
```

### 3.3 `internal/gateway/server.go` —— 改三处

**改动 1**：`Server` 结构体加一个字段：

```go
// Server 是网关。
type Server struct {
	pool   AccountPool
	client ClientFactory
	now    func() time.Time
	logger *log.Logger
	// maxAttempts 是一个子请求最多试几次(含第一次);<= 0 ⇒ DefaultMaxAttempts。
	//
	// ⚠️ 落定在 generateWithRetry 里(唯一的消费点)⇒ 零值 Server 也能跑。
	maxAttempts int
}
```

**改动 2**：`ServerOptions` 加一个字段：

```go
// ServerOptions 是网关的可调项;零值即可用。
type ServerOptions struct {
	// Now 是时钟;nil ⇒ time.Now。
	Now func() time.Time
	// Logger 是日志;nil ⇒ 丢弃(测试用)。
	Logger *log.Logger
	// MaxAttempts 是**每个子请求**最多试几次(含第一次);<= 0 ⇒ DefaultMaxAttempts。
	//
	// ⚠️ 3 = 首发 + 2 次重试(规格 §5.1 的内部重试)。
	MaxAttempts int
}
```

**改动 3**：`NewServer` 里构造 `Server` 的那行改成：

```go
	return &Server{
		pool:        p,
		client:      c,
		now:         now,
		logger:      opts.Logger,
		maxAttempts: opts.MaxAttempts,
	}, nil
```

**改动 4**：`handleImages` 的**后半段**（`// 取号。` 那一行起，到函数末尾）整段换成：

```go
	// ⚠️ **n > 1 ⇒ 拆成 n 个单图子请求**(见 images.go);
	// n == 1 走的是同一条路径(只有一个子请求)⇒ 行为与 P4-1 一致。
	images, err := s.generateAll(ctx, req)
	if err != nil {
		var ge *gatewayError
		if errors.As(err, &ge) {
			writeError(w, ge.status, ge.kind, ge.message)
			return
		}
		writeError(w, http.StatusInternalServerError, kindInternalError, "网关内部错误")
		return
	}

	writeJSON(w, http.StatusOK, buildImageResponse(s.now().Unix(), images))
}
```

⇒ `handleImages` 的**前半段**（读请求体 → `ParseImageRequest` → 400 分支）**一个字都不改**。

**改动 5**：`server.go` 的 import 里**删掉** `"gptrgtry/internal/pool/errmap"`（重构后 `server.go` 不再用它）；`context` / `errors` / `fmt` / `io` / `log` / `net/http` / `time` / `imgapi` / `pool` / `imgquota` **全部保留**。

---

## 四、端到端链路（本卡要证明的那条）

```
POST /v1/images/generations  {"prompt":"一只猫","n":3}
  │
  ├─ ServeHTTP: 路径 != ImagesPath ⇒ 404 ; 方法 != POST ⇒ 405
  │
  ├─ handleImages: 读体(上限 1 MiB) ⇒ ParseImageRequest(校验 + 缺省落定: N=3)
  │      └─ n > 10 ⇒ 400 / unsupported_n ; prompt 空 ⇒ 400 ; 其它 ⇒ 400
  │
  ├─ generateAll: for i := 0; i < 3; i++   ← **串行**
  │    │
  │    ├─ generateWithRetry(attempt = 1..3)
  │    │    ├─ attempt > 1 且 ctx 已取消 ⇒ 停(返回上一次失败)
  │    │    └─ generateOnce
  │    │         ├─ Acquire ⇒ ErrNoAvailableAccount ⇒ 503(首发)/ 保留上次失败(重试期)
  │    │         ├─ Acquire ⇒ 其它错 ⇒ 500 + 日志「取号失败: 类型=%T」
  │    │         ├─ defer Release(WithoutCancel(ctx), trigger, params) + 日志「归还账号失败: …」
  │    │         ├─ client(lease.Account) 失败 ⇒ 500 + 日志「生图客户端构造失败: …」
  │    │         ├─ Generate 失败 ⇒ trigger = errmap.Map(err)
  │    │         │      ├─ 策略拒绝(TriggerContentPolicy)⇒ **不重试** ⇒ 502
  │    │         │      └─ 其它上游失败 ⇒ **可重试** ⇒ 502(重试耗尽后)
  │    │         ├─ res == nil || len(res.Images) == 0 ⇒ 502 + **可重试**
  │    │         └─ 成功 ⇒ 返回 res.Images[0](一张)
  │    │
  │    └─ 任何一个子请求失败 ⇒ **整个请求失败**(已生成的图丢弃)
  │
  └─ 200 {"created": <unix 秒>, "data": [{"b64_json": "..."}, ×3]}
```

⚠️ **不变的部分**：400 / 404 / 405 / 503 / 500 的语义与 P4-1 完全一致；P4-1 的四条日志措辞与位置一致。

---

## 五、测试用例表（**逐条都要有**）

### 5.1 本卡新增的用例

| 编号 | 用例名 | 断言 |
|---|---|---|
| **T42.1** | `TestParseImageRequestAcceptsNUpToMax`（`openai_test.go`） | `n=2` ⇒ **解析成功**且 `req.N == 2`；`n=10` ⇒ 成功且 `req.N == 10`；`n=11` ⇒ `*BadRequest` 且 `Code == "unsupported_n"` |
| **T42.2** | `TestParseImageRequestDefaultsNToOne`（`openai_test.go`） | 缺省 / `n=0` / `n=-3` ⇒ `req.N == 1`（P4-1 的行为不许变） |
| **T42.3** | `TestServerSplitsRequestIntoNSingleCalls`（`images_test.go`） | `n=3` ⇒ **生图被调 3 次**、**Acquire 3 次**、**Release 3 次**；响应 **200**；`data` **3 条**，每条的 `b64_json` 解回来**等于对应子请求给的字节** |
| **T42.4** | `TestServerAggregatesImagesInSubRequestOrder`（`images_test.go`） | 3 个子请求各给一组**不同**字节 ⇒ `data[i]` **逐个对应**第 i 个子请求的字节（顺序不许乱） |
| **T42.5** | `TestServerTakesOnlyFirstImagePerSubRequest`（`images_test.go`） | 上游一次给 **2 张**图（字节不同）、`n=1` ⇒ `data` **只有 1 条**，且它的字节**等于第一张**（不是第二张） |
| **T42.6** | `TestServerSingleImageRequestStillUsesOneAccount`（`images_test.go`） | `n=1` ⇒ Acquire **1** 次、Release **1** 次、归还的 trigger 是 `TriggerSuccess`、**200**、`data` **1 条**、`created == fixedNow.Unix()` |
| **T42.7** | `TestServerRetriesFailedSubRequestWithAnotherAccount`（`images_test.go`） | 第一次上游 **401**、第二次成功 ⇒ **200**、`data` **1 条**；生图 **2** 次、Acquire **2** 次、Release **2** 次；两次取到的**账号 id 不同**；两次归还的 trigger 依次是 `[TriggerUnauthorized, TriggerSuccess]` |
| **T42.8** | `TestServerDoesNotRetryContentPolicyRejection`（`images_test.go`） | 策略拒绝 ⇒ **502**；生图 **1** 次、Acquire **1** 次、Release **1** 次；归还的 trigger 是 `TriggerContentPolicy` |
| **T42.9** | `TestServerStopsAfterMaxAttempts`（`images_test.go`） | 一直 **401** ⇒ **502**；生图**恰好 `DefaultMaxAttempts` 次**、Acquire 同样多次、**每次尝试都归还**（Release 次数 == 尝试次数） |
| **T42.10** | `TestServerReturns503WhenPoolIsEmptyAndDoesNotRetry`（`images_test.go`） | **首发**就 `ErrNoAvailableAccount` ⇒ **503**；Acquire **1** 次、Release **0** 次、生图 **0** 次 |
| **T42.11** | `TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry`（`images_test.go`） | 第一次 **401**、第二次取号 `ErrNoAvailableAccount` ⇒ **502**（**不是 503**）；Acquire **2** 次、生图 **1** 次 |
| **T42.12** | `TestServerWholeRequestFailsWhenOneSubRequestFails`（`images_test.go`） | `n=3`、第 **2** 个子请求失败（且重试也失败）⇒ 整个请求 **502**、响应体是**错误体**（`data` 不存在）；**第 1 张已生成的图被丢弃**；**全部尝试过的号都被归还**（Release 次数 == 全部尝试次数 == **4**；⚠️ **不是 3** —— 子请求 1 成功 1 次 + 子请求 2 失败耗尽 3 次尝试 = **4 次尝试 / 4 次取号 / 4 次归还**；并且**每个领过的号 id 都在归还列表里、顺序一一对应**） |
| **T42.13** | `TestServerMaxAttemptsIsConfigurable`（`images_test.go`） | `ServerOptions.MaxAttempts = 2` ⇒ 一直失败时生图**恰好 2** 次 |
| **T42.14** | `TestServerStopsRetryingAfterContextCancel`（`images_test.go`） | 假客户端在**第一次**调用后取消 ctx 并返回 401 ⇒ **502**；Acquire **1** 次、生图 **1** 次（**不再重试**） |
| **T42.15** | `TestServerNeverEchoesCredentialsWhileRetrying`（`images_test.go`） | 可重试的上游错误文本里带占位秘密 ⇒ **响应体**与**日志**都不含该秘密（且状态码是 502） |
| **T42.16** | `TestServerReturnsSingleCreatedForAllImages`（`images_test.go`） | `n=3` ⇒ 响应里**只有一个** `created`，值 == `fixedNow.Unix()`，三张图共用它 |
| **T42.17** | `TestServerRejectsNGreaterThanMaxWithoutAcquiring`（`images_test.go`） | `n=11` ⇒ **400**；Acquire **0** 次、生图 **0** 次 |

### 5.2 本卡**必须改**的 P4-1 用例（**只许改这 5 处,其余一条都不许动**）

| P4-1 用例 | 改什么 | 为什么必须改 |
|---|---|---|
| **T1.5** `TestParseImageRequestRejectsNGreaterThanOne`（`openai_test.go`） | **改名**成 `TestParseImageRequestRejectsNGreaterThanMax`；断言改成：`n=2` **被接受**（`req.N == 2`）、`n=11` 被拒且 `Code == "unsupported_n"`；缺省/0/负数 ⇒ 1 的那段**搬进 T42.2** | `n>1 ⇒ 400` 是 P4-1 的语义，本卡把它废掉了 |
| **T2.5** `TestServerBadRequestReturns400WithoutAcquiring`（`server_test.go`） | 子用例「n 大于 1」（body `{"prompt":"x","n":2}`）改成「n 大于 10」（body `{"prompt":"x","n":11}`） | 同上：`n=2` 现在合法，不能再当 400 的样本 |
| **T2.7** `TestServerMapsUpstreamUnauthorized`（`server_test.go`） | `client.calls != 1` ⇒ 改成 `client.calls != DefaultMaxAttempts`；**并加**一条 `p.acquireCalls != DefaultMaxAttempts` 的断言 | 上游失败现在会重试（L5）⇒ 失败次数不再是 1 |
| **T2.13** `TestServerReleasesAccountOnEveryPath`（`server_test.go`） | 表里加一列 `wantReleases`：**成功 1 / 上游失败 `DefaultMaxAttempts` / 客户端构造失败 1 / 上游没给图 `DefaultMaxAttempts`**；断言改成 `p.releaseCalls != c.wantReleases` | 可重试的失败路径会重试 ⇒ 归还次数不再是 1 |
| **T2.18** `TestServerHandlesNilResultWithoutPanic`（`server_test.go`） | `p.releaseCalls != 1` ⇒ 改成 `p.releaseCalls != DefaultMaxAttempts` | 同上（`res == nil` 归类为可重试的瞬时失败） |

### 5.3 **不许改**的 P4-1 用例（实施者必须确认它们**原样绿**）

`T2.1` / `T2.2` / `T2.3` / `T2.4` / `T2.6` / `T2.8`~`T2.12` / `T2.14` / `T2.15` / `T2.16` / `T2.17` / `T2.19` / `T2.20`，以及 T2 表之外的两条（`TestServerReleasesWithUncancelledContext`、`TestNewImgapiClientReusesPoolMapping`、`TestNewImgapiClientCarriesAccountProxy`）。

⚠️ 其中三条**特别容易被本卡改坏**，实施者必须逐条确认：

- **`TestServerEndToEndWithRealPool`（T2.15）**：真 sqlite 库里只有 **1 个**账号。上游 401 时：第 1 次尝试把那个号领走并归还成 `need_refresh`；第 2 次尝试取不到号 ⇒ **保留上一次的上游失败 ⇒ 仍是 502**；账号仍是 `need_refresh` ⇒ **这条用例一个字都不许改**（它正好证明了 L8 的那条不对称规则）。
- **`TestServerReleasesWithUncancelledContext`**：它**先把 ctx 取消掉**再发请求，并要求 **200** + 归还 1 次 ⇒ 这就是「ctx 检查只在重试前做、首发照打」的由来（L5 / §三·3.2 的 `attempt > 1` 那一段）。
- **`TestServerLogsEveryFailurePathWithoutSecrets`（T2.20）**：三条日志的**措辞**不许变（L12）。

### 5.4 测试用的新假件（放 `images_test.go`，**不许改 `server_test.go` 里已有的 `fakePool` / `fakeImageClient`**）

⚠️ `images_test.go` 的**包名必须是 `gateway`**（不是 `gateway_test`）—— 要用到 `generateAll` / `gatewayError` 等未导出符号。
⚠️ 需要的 import：`bytes` `context` `encoding/base64` `encoding/json` `errors` `log` `net/http` **`net/http/httptest`** `strings` `sync` `testing` `time` + `gptrgtry/internal/imgapi` + `gptrgtry/internal/pool`。
（⚠️ **`net/http/httptest` 别漏** —— T42.14 要自己造 `httptest.NewRequest`。）
⚠️ `fixedNow` 已在 `server_test.go` 里定义（包 `gateway` 内可见）⇒ **不许重复定义**。
⚠️ `okFactory` / `postJSON` / `assertNoSecrets` 也已在 `server_test.go` 里 ⇒ **不许重复定义**。

```go
// seqPool 是「按顺序发号」的假账号池。
//
// ⚠️ 为什么不用 server_test.go 里的 fakePool:那个每次都返回**同一个**号,
// 证明不了「重试换了一个号」—— 而那正是本卡最要紧的一条语义(T42.7)。
type seqPool struct {
	mu sync.Mutex
	// accounts 是依次发下去的账号。
	accounts []pool.Account
	// acquireErrs 逐次覆盖取号的错误(第 i 次用 acquireErrs[i];越界 = 不出错)。
	acquireErrs []error
	// acquired / released / triggers 记录每次取号与归还。
	acquired []int64
	released []int64
	triggers []pool.Trigger
	// calls 是取号次数。
	calls int
}

// Acquire 实现 AccountPool。
func (p *seqPool) Acquire(ctx context.Context, candidates []int64) (pool.Lease, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.calls
	p.calls++
	if i < len(p.acquireErrs) && p.acquireErrs[i] != nil {
		return pool.Lease{}, p.acquireErrs[i]
	}
	if len(p.accounts) == 0 {
		return pool.Lease{}, pool.ErrNoAvailableAccount
	}
	acc := p.accounts[i%len(p.accounts)]
	p.acquired = append(p.acquired, acc.ID)
	return pool.Lease{Account: acc, Token: "test-lease-token", ExpiresAt: fixedNow.Add(time.Minute)}, nil
}

// Release 实现 AccountPool。
func (p *seqPool) Release(ctx context.Context, lease pool.Lease, trigger pool.Trigger, params pool.Params) (pool.Transition, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.released = append(p.released, lease.Account.ID)
	p.triggers = append(p.triggers, trigger)
	return pool.Transition{Next: pool.StatusFresh}, nil
}

// seqClient 是「按顺序给结果」的假生图客户端。
type seqClient struct {
	mu sync.Mutex
	// results 逐次给结果(第 i 次用 results[i];越界 = 用最后一个)。
	results []*imgapi.Result
	// errs 逐次给错误(第 i 次用 errs[i];nil = 不出错)。
	errs []error
	// onCall 是每次调用后的钩子(用来取消 ctx 之类);nil ⇒ 不做。
	onCall func(callIndex int)
	// calls 是被调次数;prompts 记录收到的提示词。
	calls   int
	prompts []string
}

// Generate 实现 ImageClient。
func (c *seqClient) Generate(ctx context.Context, opts imgapi.GenerateOptions) (*imgapi.Result, error) {
	c.mu.Lock()
	c.calls++
	i := c.calls - 1
	c.prompts = append(c.prompts, opts.Prompt)
	var res *imgapi.Result
	if i < len(c.results) {
		res = c.results[i]
	} else if len(c.results) > 0 {
		res = c.results[len(c.results)-1]
	}
	var err error
	if i < len(c.errs) {
		err = c.errs[i]
	}
	hook := c.onCall
	c.mu.Unlock()
	if hook != nil {
		hook(i)
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

// newTestServerWithMaxAttempts 造一个指定重试上限的网关。
func newTestServerWithMaxAttempts(t *testing.T, p AccountPool, c ClientFactory, maxAttempts int) *Server {
	t.Helper()
	s, err := NewServer(p, c, ServerOptions{
		Now:         func() time.Time { return fixedNow },
		MaxAttempts: maxAttempts,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	return s
}
```

⚠️ `fixedNow` 已在 `server_test.go` 里定义（包 `gateway` 内可见）⇒ **不许重复定义**。
⚠️ `images_test.go` 的包名必须是 **`gateway`**（不是 `gateway_test`）—— 要用到 `generateAll` / `gatewayError` 等未导出符号。

---

## 六、变异自证（**每条都要自己跑，交不出证据等于没做**）

⚠️ **铁律**：变异必须让「**断言失败**」变红，**不能是「编译失败」**（硬约束 #13）。
⇒ 每条变异都**先跑一遍基线**（必须全绿），再打上变异、跑、确认红因正确、**还原**、确认还原后仍然全绿。
⇒ **还原一律用「原始副本 + md5 比对」**，**绝不 `git checkout --`**（会把别人的改动一起冲掉）。

| 编号 | 变异（怎么改） | 必须变红的用例 | 正确的红因 |
|---|---|---|---|
| **P42-M1** | 删掉 `openai.go` 里 `Validate()` 的**整块** `if r.N > MaxImages { … }`（⚠️ `MaxImages` 是导出常量，删了不会编译失败） | T42.1、T42.17（+ P4-1 的 T1.5'、T2.5） | `n=11` 不再被拒（解析成功 / 响应 200 而不是 400） |
| **P42-M2** | 把 `if r.N > MaxImages` 改成 `if r.N > 1` | T42.1（+ T42.3/T42.4/T42.12/T42.16/T1.5'） | `n=2` 又被拒（拆不成 n 张 / 解析拿不到 `req.N == 2`） |
| **P42-M3** | 把 `generateAll` 的循环头改成 `for i := 0; i < 1; i++` | T42.3、T42.4（+ T42.12/T42.16） | `data` 只有 1 条而不是 3 条 |
| **P42-M4** | 把 `generateOnce` 里那整段 `defer func() { … }()` 换成 `defer func() { _ = trigger; _ = params }()`（⚠️ **必须保留 `trigger` / `params` 的使用**，否则删掉 defer 会让这两个变量没人用 ⇒ **编译失败 = 假红**） | T42.3、T42.9（+ T42.6/T42.7/T42.8/T42.12） | `Release` 一次都没被调（号永远挂在 `in_use`） |
| **P42-M5** | 把上游失败分支的 `retryable: trigger != pool.TriggerContentPolicy` 改成 `retryable: true` | T42.8（+ P4-1 的 T2.15） | 策略拒绝也被重试了（生图 3 次而不是 1 次） |
| **P42-M6** | 把 `generateWithRetry` 里的 `limit := attempts` 改成 `limit := attempts + 1` | T42.9、T42.13（+ P4-1 的 T2.7/T2.13/T2.18） | 多试了一次（生图 4 次而不是 3 次 / 3 次而不是 2 次） |
| **P42-M7** | 把 `generateAll` 里失败时的 `return nil, err` 改成 `return out, nil`（返回**部分成功**） | T42.12（+ T42.8/T42.9/T42.10/T42.11/T42.13） | 响应变成 200（部分成功），而不是 502 |
| **P42-M8** | 把 `generateOnce` 末尾的 `return res.Images[0], nil` 改成 `return res.Images[len(res.Images)-1], nil`（**取最后一张**而不是第一张） | T42.5 | `data[0]` 的字节变成了**第二张**而不是第一张 |

⚠️ **P42-M8 为什么不是 `res.Images[1]`**：那个写法在「上游只给 1 张图」的用例里会**越界 panic** ⇒
整个**测试二进制崩掉**（其余用例的结果全丢）⇒ 那是**假红**，违反硬约束 #13。
`len(res.Images)-1` 在 1 张图时等于 0（不越界），在 2 张图时等于 1 ⇒ **只**让 T42.5 变红。
（协调方已实测：写成 `res.Images[1]` 时 `panic: runtime error: index out of range [1] with length 1`。）

⚠️ 每条变异都要**打印锚点命中数**并在 `!= 1` 时**中止**（账本 **M234** 的教训）。
⚠️ 每条变异的红必须是**断言失败**（`--- FAIL: <用例名>`），**不能是 panic、不能是编译失败**。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

| 交给谁 | 义务 |
|---|---|
| **P4-6**（usage 落库） | 记账口径按**张数**记：`n=3` ⇒ 3 条记录 / 计数 +3，**不是**按 HTTP 请求数记。本卡的 `generateAll` 返回 `[]imgapi.Image`（长度 == n）⇒ 直接用这个长度当张数。 |
| **P4-7**（对外错误码映射） | ① 策略拒绝现在也是 **502**（本卡只保证「不重试」），P4-7 要落成 400；② 额度耗尽 ⇒ 429；③ **重试期间池空 ⇒ 保留上一次的上游失败（502）而不是 503** —— 这条不对称口径要 P4-7 定稿时确认。 |
| **P4-3**（令牌桶限流） | 限流**建议按「张数」计**而不是按请求数：按请求数限流时 `n=10` 一次就能吃掉 10 个号的额度。 |
| **P5 阶段**（分布式） | 拆分是**串行**的 ⇒ 多节点部署时是「每个节点各自串行」；跨节点并行是分布式阶段的事（规格 §10#5 的另一半）。 |

---

## 八、Task 划分

⚠️ **本卡只有 1 个 Task。** 理由：协议层放开 `n>1` 与编排层实现拆分**必须同时落地** ——
只做协议层会出现一个**非法的中间态**：「客户端要 3 张，网关静默只返 1 张」，
而那正是 P4-1 的 L7 明令禁止的（"不许静默只返一张"）。

### Task 1: 多图拆分（n 次单请求）+ 内部重试

**Files:**
- Create: `internal/gateway/images.go`
- Create: `internal/gateway/images_test.go`
- Modify: `internal/gateway/openai.go`（三处，见 §三·3.1）
- Modify: `internal/gateway/openai_test.go`（T1.5 改名 + T42.1 + T42.2）
- Modify: `internal/gateway/server.go`（五处，见 §三·3.3）
- Modify: `internal/gateway/server_test.go`（**只许动 §5.2 表里的 5 处**）

**Interfaces:**
- Consumes: `pool.AccountPool`（网关自己的接口：`Acquire` / `Release`）、`pool.Trigger`、`pool.Params`、`pool.ErrNoAvailableAccount`、`errmap.Map`、`imgapi.GenerateOptions` / `imgapi.Result` / `imgapi.Image`、`ImageRequest.GenerateOptions()`、`buildImageResponse`、`upstreamMessage`、`failureSummary`、`s.logf`。
- Produces:
  - `const MaxImages = 10`（`openai.go`）—— **对外的 n 上限**，P4-7 与调用方文档都按它。
  - `const DefaultMaxAttempts = 3`（`images.go`）—— **每个子请求的尝试次数上限**。
  - `type gatewayError struct { status int; kind string; message string; retryable bool; cause error }`（`images.go`）—— 编排层内部的失败形状。
  - `func (s *Server) generateAll(ctx context.Context, req ImageRequest) ([]imgapi.Image, error)`（`images.go`）—— **P4-6 用它拿「张数」**。
  - `func (s *Server) generateWithRetry(ctx context.Context, opts imgapi.GenerateOptions) (imgapi.Image, error)`（`images.go`）。
  - `func (s *Server) generateOnce(ctx context.Context, opts imgapi.GenerateOptions) (imgapi.Image, error)`（`images.go`）。
  - `ServerOptions.MaxAttempts int`（`server.go`）—— 可配的重试上限。

**Steps:**

- [ ] **Step 0: 基线** —— 跑 `go build ./... && go vet ./... && go test ./... -count=1`，**必须全绿**才开始改（不绿先查是不是别人留下的坏状态，别在坏基线上叠改动）。

- [ ] **Step 1: 先写 T42.1 / T42.2（协议层）** —— 在 `openai_test.go` 里加 `TestParseImageRequestAcceptsNUpToMax` 与 `TestParseImageRequestDefaultsNToOne`；并把 P4-1 的 `TestParseImageRequestRejectsNGreaterThanOne` 改名成 `TestParseImageRequestRejectsNGreaterThanMax` 并按 §5.2 改断言。

- [ ] **Step 2: 跑测试确认红** —— `go test ./internal/gateway/ -run 'TestParseImageRequest' -count=1`
  **期望**：T42.1 **红**（`n=2` 现在被 400 拒了）、T42.2 **绿**（缺省行为没变）。

- [ ] **Step 3: 实现协议层** —— 按 §三·3.1 改 `openai.go` 的三处（加 `MaxImages`、改 `N` 的注释、改 `Validate()`）。

- [ ] **Step 4: 跑测试确认绿** —— 同上命令，**期望全绿**。

- [ ] **Step 5: 写 T42.3~T42.6、T42.12、T42.16、T42.17（拆分与聚合）** —— 在**新建**的 `images_test.go` 里，先把 §5.4 的 `seqPool` / `seqClient` / `newTestServerWithMaxAttempts` 抄进去，再写这 8 条用例。

- [ ] **Step 6: 跑测试确认红** —— `go test ./internal/gateway/ -run 'TestServer' -count=1`
  **期望**：这 8 条里**至少** T42.3 / T42.4 / T42.5 / T42.12 **红**（现在只生一张图）。

- [ ] **Step 7: 实现拆分与聚合** —— 新建 `internal/gateway/images.go`（照抄 §三·3.2 的全文，**含重试部分**，一次写完），并按 §三·3.3 改 `server.go` 的五处。

- [ ] **Step 8: 跑测试确认绿** —— `go test ./internal/gateway/ -count=1`
  **期望**：T42.3~T42.6、T42.12、T42.16、T42.17 **绿**；**P4-1 的用例此时会有几条红**（T2.7 / T2.13 / T2.18 —— 因为它们断言的是「只调 1 次」，那是 Step 9 才改的）⇒ **这是预期的**，不要为了让它们绿去改实现。

- [ ] **Step 9: 写 T42.7~T42.11、T42.13~T42.15（重试）** —— 补齐剩下 8 条用例。

- [ ] **Step 10: 跑测试确认红** —— `go test ./internal/gateway/ -run 'TestServer(Retries|DoesNotRetry|Stops|Returns503|KeepsUpstream|MaxAttempts|NeverEchoes)' -count=1`
  **期望**：这些**应当已经绿**（Step 7 一次写完了重试）⇒ 如果有红，说明实现与 §三·3.2 不一致，**按 §三·3.2 改实现**，不要改断言。

- [ ] **Step 11: 改 P4-1 的 5 处断言** —— 按 §5.2 的表改 `openai_test.go`（T1.5，已在 Step 1 改完）与 `server_test.go`（T2.5 / T2.7 / T2.13 / T2.18）。⚠️ **只许动这 5 处**，其余一条都不许动。

- [ ] **Step 12: 全量跑** —— `go build ./... && go vet ./... && go test ./... -count=1`
  **期望**：全绿。⚠️ §5.3 那批「不许改」的 P4-1 用例**必须原样绿**。

- [ ] **Step 13: 验格式（看索引,不是工作区）** —— `git add <本卡改动的文件>` 之后跑：
  `for f in internal/gateway/images.go internal/gateway/images_test.go internal/gateway/openai.go internal/gateway/openai_test.go internal/gateway/server.go internal/gateway/server_test.go; do git show :$f | gofmt -d; done`
  **期望**：**无输出**。⚠️ 不要在工作区直接 `gofmt -l`（CRLF 会把每个文件都列出来 —— 假警报）。

- [ ] **Step 14: 变异自证** —— 按 §六 的 P42-M1~P42-M8 逐条跑，**每条都要留证据**（变异名 / 命中数 / 红在哪个用例 / 红因是什么 / 还原后是否仍全绿）。⚠️ 变异在**仓库外的一份副本**上做（`git archive HEAD | tar -x -C <临时目录>`），**还原用原始副本 + md5 比对**，**绝不 `git checkout --`**。⚠️ 临时目录用完即删。

- [ ] **Step 15: 提交** ——
  ```bash
  git add internal/gateway/images.go internal/gateway/images_test.go \
          internal/gateway/openai.go internal/gateway/openai_test.go \
          internal/gateway/server.go internal/gateway/server_test.go
  git commit -F <提交信息文件> -- internal/gateway/images.go internal/gateway/images_test.go \
          internal/gateway/openai.go internal/gateway/openai_test.go \
          internal/gateway/server.go internal/gateway/server_test.go
  ```
  ⚠️ **显式路径**（绝不 `git add -A`）；⚠️ 提交信息要写进 **UTF-8 文件**再 `-F`（GBK 控制台直接 `-m` 会出问题）；⚠️ 末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。

---

## 明确**不做**的事（本卡范围外）

- **不做并行拆分**（规格 §10#5 的另一半）—— 留给分布式阶段。
- **不做部分成功返回** —— 任一子请求失败 ⇒ 整个请求失败。
- **不做 `response_format: "url"` 与资产服务器**（`GET /v1/images/{id}`）—— 另开卡。
- **不做限流 / IP 白名单 / 访问 token** —— P4-3 / P4-4 / P4-5。
- **不记 usage** —— P4-6。
- **不细分对外错误码**（策略拒绝 400、额度耗尽 429）—— P4-7。
- **不做上游的 `n` 旋钮** —— 上游根本没有这个旋钮（`imgapi.GenerateOptions` 只有 `Prompt` 与 `Model`）。
- **不改 `internal/pool` / `internal/imgapi`** —— 本卡只在 `internal/gateway` 里动。

---

## 协调方订正与验证记录

### 首轮（2026-12-03 03:5x）的协调方独立验证 —— **本方案的代码与断言已被实跑验证**

协调方在**仓库外的一份副本**（`git archive HEAD | tar -x -C D:/tmp/p42v`）上，把 §三 的参考实现、§五.2 的 5 处改动、§五.1 的 17 条新用例、§五.4 的假件**全部实跑**了一遍：

| 项 | 结果 |
|---|---|
| `go build ./...` | ✅ exit=0 |
| `go vet ./internal/gateway/` | ✅ exit=0 |
| `gofmt -l internal/gateway/`（本卡动的三个文件） | ✅ **零输出** |
| `go test ./internal/gateway/ -count=1`（17 条新用例 + 5 处改动 + P4-1 全部原有用例） | ✅ **ok 0.303s，全绿** |
| 变异 P42-M1~P42-M8 | ✅ **8 条全部真红**，红因与本表一致，**无一条编译失败、无一条 panic** |

⇒ 本方案的**参考实现可以照抄**、**断言清单自洽**、**变异清单不产生假红**。

**协调方订正 1（已并入 §六）**：P42-M8 原写作 `res.Images[1]` ⇒ 实跑发现它会让「上游只给 1 张图」的用例**越界 panic**（`panic: runtime error: index out of range [1] with length 1`）⇒ **整个测试二进制崩掉** ⇒ 那是**假红**（硬约束 #13）。
⇒ 已改成 `res.Images[len(res.Images)-1]`（取最后一张）：1 张图时等于 0（不越界）、2 张图时等于 1 ⇒ **只**让 T42.5 变红。

**协调方订正 2（已并入 §五.4）**：`images_test.go` 的 import 清单里必须写明 **`net/http/httptest`** —— T42.14 要自己造 `httptest.NewRequest`；漏了会**编译失败**（协调方第一次实跑就撞上了）。

