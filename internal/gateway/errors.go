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
