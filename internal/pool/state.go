package pool

import (
	"errors"
	"time"
)

// ErrIllegalTransition 是不合法的状态迁移。
var ErrIllegalTransition = errors.New("不合法的状态迁移")

// Trigger 是驱动状态机的事件。
//
// ⚠️ 这是**本包自己的**词表,**不是** internal/imgapi 的错误 sentinel。
// 把上游错误映射成 Trigger 是 P3-8 的活(internal/pool/errors.go)。
// 这样本包不依赖 imgapi(imgapi 是协议客户端,是账号池的消费者不是依赖)。
type Trigger int

const (
	// TriggerLeased 账号被领用(fresh → in_use)。
	TriggerLeased Trigger = iota
	// TriggerSuccess 请求成功。
	TriggerSuccess
	// TriggerUnauthorized 上游 401 —— token 失效,待续期。
	TriggerUnauthorized
	// TriggerRateLimited 上游 429 —— 短冷却。
	TriggerRateLimited
	// TriggerForbidden 上游 403 —— 账号侧被拒,累计次数。
	TriggerForbidden
	// TriggerQuotaExhausted 正文 = 生图额度用完。
	TriggerQuotaExhausted
	// TriggerContentPolicy 正文 = 内容策略拒绝 —— **调用方的锅,账号没问题**。
	TriggerContentPolicy
	// TriggerTransient 5xx / 网络错 —— 换号,但账号本身没问题。
	TriggerTransient
	// TriggerRefreshSucceeded refresh 续期成功。
	TriggerRefreshSucceeded
	// TriggerRefreshFailed refresh 续期失败。
	TriggerRefreshFailed
	// TriggerTimeElapsed 状态自带的时间到期了。
	TriggerTimeElapsed
	// TriggerManualEnable 人工启用/解禁/复活。
	TriggerManualEnable
	// TriggerManualDisable 人工禁用。
	TriggerManualDisable
)

// String 给 Trigger 一个短名字,便于日志与测试输出。
func (t Trigger) String() string {
	switch t {
	case TriggerLeased:
		return "leased"
	case TriggerSuccess:
		return "success"
	case TriggerUnauthorized:
		return "unauthorized"
	case TriggerRateLimited:
		return "rate_limited"
	case TriggerForbidden:
		return "forbidden"
	case TriggerQuotaExhausted:
		return "quota_exhausted"
	case TriggerContentPolicy:
		return "content_policy"
	case TriggerTransient:
		return "transient"
	case TriggerRefreshSucceeded:
		return "refresh_succeeded"
	case TriggerRefreshFailed:
		return "refresh_failed"
	case TriggerTimeElapsed:
		return "time_elapsed"
	case TriggerManualEnable:
		return "manual_enable"
	case TriggerManualDisable:
		return "manual_disable"
	}
	return "unknown"
}

// 默认时长。
const (
	// DefaultCooldown 是 429 冷却的兜底时长(上游没给 Retry-After 时用)。
	DefaultCooldown = 60 * time.Second
	// DefaultQuotaCooldown 是额度恢复时间解析不出来时的兜底冷却。
	// ⚠️ 规格 §5.2 第 3 条:「都没有 → 保守冷却(比如 6 小时)」。
	DefaultQuotaCooldown = 6 * time.Hour
	// DefaultSuspectWindow 是 403 嫌疑窗口的兜底时长。
	DefaultSuspectWindow = 30 * time.Minute
)

// Params 是做一次迁移需要的外部参数。
type Params struct {
	// Now 是「现在」。零值 ⇒ 用 time.Now()。
	Now time.Time
	// RetryAfter 是上游建议的冷却时长(429 用)。零值 ⇒ DefaultCooldown。
	RetryAfter time.Duration
	// ResetAt 是额度恢复时刻(额度用完用)。零值 ⇒ Now + DefaultQuotaCooldown。
	ResetAt time.Time
	// ForbiddenThreshold 是 403 次数阈值。
	// ⚠️ **<= 0 表示「不封号,只累计」** —— suspect 一直挂着,到期回 fresh。
	ForbiddenThreshold int
	// SuspectWindow 是嫌疑窗口。零值 ⇒ DefaultSuspectWindow。
	SuspectWindow time.Duration
}

// Transition 是一次迁移的结果。
//
// ⚠️ 它是**纯数据**:调用方拿着它去执行存储层的写操作。
// 本包不碰数据库。
type Transition struct {
	// Next 是迁移后的状态。
	Next Status
	// Until 是新状态的解除时间(零值 = 不限时)。
	//
	// ⚠️ 零值 ⇒ 调用方把 status_until 写成 NULL(见 P3-4 卡片)。
	Until time.Time
	// CountForbidden 表示这次迁移要顺带把 forbidden_count +1。
	//
	// ⚠️ 必须与状态变更在**同一个事务**里(P3-1 的 WithTx 就是为此准备的),
	//    否则进程死在中间 ⇒ 次数涨了但状态没改。
	CountForbidden bool
	// ReleaseLease 表示这次迁移要顺带释放租约。
	//
	// ⚠️ 规则:**当前是 in_use ⇒ 必须释放**。否则租约字段悬空。
	ReleaseLease bool
	// Reason 是短标签(如 "http_403"),**不是上游原文**。
	//
	// ⚠️ 上游原文可能带 token/cookie/邮箱 —— 凭据绝不能进错误文本。
	Reason string
}

// Step 算出从账号当前状态出发、遇到某个触发信号之后的迁移。
//
// ⚠️ 这是**纯函数**:不读数据库、不改数据库、不发网络请求。
// 调用方负责把 Transition 执行到存储层。
func (a Account) Step(t Trigger, p Params) (Transition, error) {
	now := p.Now
	if now.IsZero() {
		now = time.Now()
	}
	switch t {
	case TriggerLeased:
		if a.Status != StatusFresh {
			return Transition{}, ErrIllegalTransition
		}
		return Transition{Next: StatusInUse, Reason: "leased"}, nil
	case TriggerSuccess, TriggerUnauthorized, TriggerRateLimited,
		TriggerForbidden, TriggerQuotaExhausted, TriggerContentPolicy, TriggerTransient:
		return a.stepRequestOutcome(t, now, p)
	case TriggerRefreshSucceeded:
		if a.Status != StatusNeedRefresh {
			return Transition{}, ErrIllegalTransition
		}
		return Transition{Next: StatusFresh, Reason: "refresh_ok"}, nil
	case TriggerRefreshFailed:
		if a.Status != StatusNeedRefresh {
			return Transition{}, ErrIllegalTransition
		}
		return Transition{Next: StatusDead, Reason: "refresh_failed"}, nil
	case TriggerTimeElapsed:
		return a.stepTimeElapsed(now)
	case TriggerManualEnable:
		// ⚠️ 三种人工恢复给**不同的 Reason** —— 解禁 / 复活 / 启用是三件事,
		//    日志里要能分辨是哪一种。
		switch a.Status {
		case StatusDisabled:
			return Transition{Next: StatusFresh, Reason: "manual_enable"}, nil
		case StatusBanned:
			return Transition{Next: StatusFresh, Reason: "manual_unban"}, nil
		case StatusDead:
			return Transition{Next: StatusFresh, Reason: "manual_revive"}, nil
		}
		return Transition{}, ErrIllegalTransition
	case TriggerManualDisable:
		switch a.Status {
		case StatusBanned, StatusDead, StatusDisabled:
			return Transition{}, ErrIllegalTransition
		}
		// ⚠️ in_use → disabled 同样要释放租约(规则:离开 in_use 必须结束租约)。
		return Transition{Next: StatusDisabled, ReleaseLease: a.Status == StatusInUse, Reason: "manual_disable"}, nil
	}
	return Transition{}, ErrIllegalTransition
}

// stepRequestOutcome 处理「请求结果类」信号。
func (a Account) stepRequestOutcome(t Trigger, now time.Time, p Params) (Transition, error) {
	// R3:终态吸收一切上游信号 —— 原地不动,不是错误。
	switch a.Status {
	case StatusBanned, StatusDead, StatusDisabled:
		return Transition{Next: a.Status, Reason: "terminal_ignored"}, nil
	}
	// R2:只有 fresh 与 in_use 能收到请求结果类信号。
	if a.Status != StatusFresh && a.Status != StatusInUse {
		return Transition{}, ErrIllegalTransition
	}
	release := a.Status == StatusInUse
	tr := Transition{ReleaseLease: release}
	switch t {
	case TriggerSuccess:
		tr.Next = StatusFresh
		tr.Reason = "ok"
	case TriggerUnauthorized:
		tr.Next = StatusNeedRefresh
		tr.Reason = "http_401"
	case TriggerRateLimited:
		d := p.RetryAfter
		if d <= 0 {
			d = DefaultCooldown
		}
		tr.Next = StatusCooldown
		tr.Until = now.Add(d)
		tr.Reason = "http_429"
	case TriggerForbidden:
		count := a.ForbiddenCount + 1
		tr.CountForbidden = true
		tr.Reason = "http_403"
		// 达到阈值 ⇒ 直接封禁;否则进嫌疑窗口。
		if p.ForbiddenThreshold > 0 && count >= p.ForbiddenThreshold {
			tr.Next = StatusBanned
		} else {
			w := p.SuspectWindow
			if w <= 0 {
				w = DefaultSuspectWindow
			}
			tr.Next = StatusSuspect
			tr.Until = now.Add(w)
		}
	case TriggerQuotaExhausted:
		tr.Next = StatusQuotaExhausted
		if p.ResetAt.IsZero() {
			tr.Until = now.Add(DefaultQuotaCooldown)
		} else {
			tr.Until = p.ResetAt
		}
		tr.Reason = "quota_exhausted"
	case TriggerContentPolicy:
		// 策略拒绝是调用方的锅 —— 账号没问题,必须回到可用状态。
		tr.Next = StatusFresh
		tr.Reason = "content_policy"
	case TriggerTransient:
		// 临时故障 —— 账号没问题,回到可用状态。
		tr.Next = StatusFresh
		tr.Reason = "transient"
	}
	return tr, nil
}

// stepTimeElapsed 处理「时间到期」。
func (a Account) stepTimeElapsed(now time.Time) (Transition, error) {
	switch a.Status {
	case StatusCooldown:
		if !a.StatusUntil.IsZero() && a.StatusUntil.After(now) {
			return Transition{Next: StatusCooldown, Until: a.StatusUntil, Reason: "cooldown_not_elapsed"}, nil
		}
		return Transition{Next: StatusFresh, Reason: "cooldown_done"}, nil
	case StatusQuotaExhausted:
		if !a.StatusUntil.IsZero() && a.StatusUntil.After(now) {
			return Transition{Next: StatusQuotaExhausted, Until: a.StatusUntil, Reason: "quota_not_ready"}, nil
		}
		return Transition{Next: StatusFresh, Reason: "quota_ready"}, nil
	case StatusSuspect:
		if !a.StatusUntil.IsZero() && a.StatusUntil.After(now) {
			return Transition{Next: StatusSuspect, Until: a.StatusUntil, Reason: "suspect_not_expired"}, nil
		}
		// ⚠️ forbidden_count **保留** —— 403 次数要跨窗口累计。
		return Transition{Next: StatusFresh, Reason: "suspect_expired"}, nil
	}
	return Transition{}, ErrIllegalTransition
}
