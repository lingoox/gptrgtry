package pool

import "time"

// FailureKind 是「上游这次请求失败的原因」的**池侧词表**。
//
// ⚠️ 它与 internal/imgapi 的 sentinel **一一对应,但不是同一个类型** ——
// internal/pool 不能 import internal/imgapi(规格 §12.3 / P3-2 决定 D5)。
// 两边的对应关系由桥包 internal/pool/errmap 维护。
type FailureKind int

const (
	// FailureUnknown 是「还没分类」的失败。
	//
	// ⚠️ 它是**零值**:一个没设过 Kind 的 Failure 落在这儿。
	// Classify 会把它按瞬时故障处理(换号、账号无罪)。
	FailureUnknown FailureKind = iota
	// FailureUnauthorized 是上游 401 —— token 失效,待续期。
	FailureUnauthorized
	// FailureRateLimited 是上游 429 —— 短冷却。
	FailureRateLimited
	// FailureForbidden 是上游 403 —— 账号侧被拒,累计次数。
	FailureForbidden
	// FailureQuotaExhausted 是生图额度用完 —— 等 reset_at。
	FailureQuotaExhausted
	// FailureContentPolicy 是内容策略拒绝 —— **调用方的锅,账号没问题**。
	FailureContentPolicy
	// FailureTransient 是 5xx / 网络错 / 分不出来的错 —— 换号,但账号本身没问题。
	FailureTransient
)

// String 给 FailureKind 一个短名字,便于日志与测试输出。
func (k FailureKind) String() string {
	switch k {
	case FailureUnauthorized:
		return "unauthorized"
	case FailureRateLimited:
		return "rate_limited"
	case FailureForbidden:
		return "forbidden"
	case FailureQuotaExhausted:
		return "quota_exhausted"
	case FailureContentPolicy:
		return "content_policy"
	case FailureTransient:
		return "transient"
	}
	return "unknown"
}

// Failure 是一次上游失败的可移植描述。
//
// ⚠️ **它不含上游原文,也不含任何凭据** ——
// 上游正文可能带 token/cookie/邮箱(internal/imgapi 那边已脱敏,
// 但本卡**不搬运它**:池侧只需要「什么错 + 冷却多久 + 额度什么时候恢复」)。
type Failure struct {
	// Kind 是失败分类。
	Kind FailureKind
	// Status 是上游的 HTTP 状态码;0 = 不是 HTTP 错误(网络错 / 文案拒绝)。
	//
	// ⚠️ 只作**诊断信息**,**不做判定依据** ——
	// 「HTTP 200 + 文案拒绝」那两种失败没有有意义的状态码。
	Status int
	// RetryAfter 是上游建议的冷却时长(429 用)。零值 ⇒ 状态机用 DefaultCooldown。
	RetryAfter time.Duration
	// ResetAt 是额度恢复时刻(额度用完用)。零值 ⇒ 状态机用 now + DefaultQuotaCooldown。
	ResetAt time.Time
}

// Classify 把一次上游失败映射成 (Trigger, Params)。
//
// ⚠️ **两套时间线互不赋值**(规格 §4.1):
// 429 ⇒ 只设 Params.RetryAfter;额度用完 ⇒ 只设 Params.ResetAt。
//
// 哪怕 Failure 里两个时长都带着,只按分类取那一个 ——
// 混用会把「额度耗尽的号」提前拉起来再失败。
//
// ⚠️ **策略拒绝绝不进 403 计数**(规格 §4.2):它映射成 TriggerContentPolicy,
// 状态机那条路的 CountForbidden 恒为 false。
//
// ⚠️ **Params.Now 故意留零值** —— 由调用方(Scheduler.Release)用调度器的时钟填。
// 这里再取一次 time.Now() 就会有两个「现在」。
//
// ⚠️ **阈值与嫌疑窗口也不在这里设** —— 那是策略:
// Params.ForbiddenThreshold 归 P3-9,SuspectWindow 归 P3-4 的调度器默认值。
func (f Failure) Classify() (Trigger, Params) {
	var p Params
	switch f.Kind {
	case FailureUnauthorized:
		return TriggerUnauthorized, p
	case FailureRateLimited:
		p.RetryAfter = f.RetryAfter
		return TriggerRateLimited, p
	case FailureForbidden:
		return TriggerForbidden, p
	case FailureQuotaExhausted:
		p.ResetAt = f.ResetAt
		return TriggerQuotaExhausted, p
	case FailureContentPolicy:
		return TriggerContentPolicy, p
	default:
		// ⚠️ 分不出来的一律按「瞬时故障」:换号,但账号无罪(规格 §5.1 最后一行)。
		//	**FailureTransient 也走这里**(它与 default 同义,不必单开 case)。
		//	⚠️ default **不能删**:只留 case 的话,越界的 Kind 会落回**零值 TriggerLeased** ⇒ 静默出错。
		return TriggerTransient, p
	}
}

// SwitchAccount 判断这次失败要不要**换号**。
//
// ⚠️ **只有内容策略拒绝不换号**(规格 §5.1「不换号」)——
// 账号没问题,换号只是白白消耗别的号。
// 其余一律换号:401/429/403/额度用完/瞬时故障,当前号这次都用不了了。
func SwitchAccount(k FailureKind) bool {
	return k != FailureContentPolicy
}
