package pool_test

import (
	"testing"
	"time"

	"gptrgtry/internal/pool"
)

// errBaseTime 是本文件用的固定基准时刻 —— 一律不 sleep,断言可以断具体值。
var errBaseTime = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// T1.1 —— 401 ⇒ TriggerUnauthorized。
// 断言的是「401 的失败分类映射到待续期那个触发」,不是别的(比如直接判死)。
func TestClassify_Unauthorized(t *testing.T) {
	f := pool.Failure{Kind: pool.FailureUnauthorized, Status: 401}
	tr, _ := f.Classify()
	if tr != pool.TriggerUnauthorized {
		t.Fatalf("401 失败 ⇒ TriggerUnauthorized;实际得到 %v", tr)
	}
}

// T1.2 —— 429 ⇒ TriggerRateLimited,且冷却时长(RetryAfter)**不丢**。
// 断言的是「上游给的冷却时长原样传下去」—— 丢了就等于号 0 秒后又被拉起来。
func TestClassify_RateLimitedCarriesRetryAfter(t *testing.T) {
	const want = 30 * time.Second
	f := pool.Failure{Kind: pool.FailureRateLimited, Status: 429, RetryAfter: want}
	tr, p := f.Classify()
	if tr != pool.TriggerRateLimited {
		t.Fatalf("429 失败 ⇒ TriggerRateLimited;实际得到 %v", tr)
	}
	if p.RetryAfter != want {
		t.Fatalf("Params.RetryAfter 应等于上游给的 %v;实际得到 %v", want, p.RetryAfter)
	}
}

// T1.3 —— 403 ⇒ TriggerForbidden。
// 断言的是「403 进 403 计数那条路」。
func TestClassify_Forbidden(t *testing.T) {
	f := pool.Failure{Kind: pool.FailureForbidden, Status: 403}
	tr, _ := f.Classify()
	if tr != pool.TriggerForbidden {
		t.Fatalf("403 失败 ⇒ TriggerForbidden;实际得到 %v", tr)
	}
}

// T1.4 —— 额度用完 ⇒ TriggerQuotaExhausted,且恢复时刻(ResetAt)**不丢**。
// 断言的是「额度恢复时刻原样传下去」—— 丢了就退化成兜底的 6 小时。
func TestClassify_QuotaExhaustedCarriesResetAt(t *testing.T) {
	want := errBaseTime.Add(3 * time.Hour)
	f := pool.Failure{Kind: pool.FailureQuotaExhausted, Status: 200, ResetAt: want}
	tr, p := f.Classify()
	if tr != pool.TriggerQuotaExhausted {
		t.Fatalf("额度用完 ⇒ TriggerQuotaExhausted;实际得到 %v", tr)
	}
	if !p.ResetAt.Equal(want) {
		t.Fatalf("Params.ResetAt 应等于上游给的 %v;实际得到 %v", want, p.ResetAt)
	}
}

// T1.5 —— 策略拒绝 ⇒ TriggerContentPolicy,**不是** TriggerForbidden。
// 断言的是「策略拒绝绝不能进 403 计数」—— 一句违禁 prompt 烧掉一个好号是最坏的误判。
func TestClassify_ContentPolicy(t *testing.T) {
	f := pool.Failure{Kind: pool.FailureContentPolicy, Status: 200}
	tr, _ := f.Classify()
	if tr != pool.TriggerContentPolicy {
		t.Fatalf("策略拒绝 ⇒ TriggerContentPolicy;实际得到 %v", tr)
	}
	// ⚠️ 为什么策略拒绝**不能**等于 TriggerForbidden:
	//	Forbidden 那条路会 forbidden_count +1,超阈值封号 —— 一句违禁 prompt 就烧掉一个好号。
	//	(策略拒绝 ⇒ TriggerContentPolicy 这条断言本身就钉住了它;这里不再写一条恒假的断言。)
}

// T1.6 —— 瞬时故障与「还没分类」(FailureUnknown)⇒ TriggerTransient。
// 断言的是「分不出来的一律按瞬时故障处理」—— 换号,但账号无罪。
func TestClassify_TransientAndUnknown(t *testing.T) {
	cases := []struct {
		name string
		f    pool.Failure
	}{
		{"瞬时故障", pool.Failure{Kind: pool.FailureTransient, Status: 503}},
		{"未分类", pool.Failure{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr, _ := c.f.Classify()
			if tr != pool.TriggerTransient {
				t.Fatalf("%s ⇒ TriggerTransient;实际得到 %v", c.name, tr)
			}
		})
	}
	// ⚠️ FailureUnknown 必须是零值 —— 一个没设过 Kind 的 Failure 要落在这儿。
	if int(pool.FailureUnknown) != 0 {
		t.Fatalf("FailureUnknown 应为零值(未设过 Kind 的 Failure 的落点);实际得到 %d", int(pool.FailureUnknown))
	}
}

// T1.7 —— 两套时间线**结构上不可能串**(规格 §4.1)。
//
// 429 的 Failure **即使带着 ResetAt** ⇒ Params.ResetAt 仍是零;
// 额度的 Failure **即使带着 RetryAfter** ⇒ Params.RetryAfter 仍是零。
//
// 混用会把「额度耗尽的号」提前拉起来再失败,所以这条要钉死。
func TestClassify_TwoTimelinesNeverCross(t *testing.T) {
	// 429 带着 ResetAt —— 额度那条时间线不许渗进来。
	rateLimited := pool.Failure{
		Kind:       pool.FailureRateLimited,
		Status:     429,
		RetryAfter: 30 * time.Second,
		ResetAt:    errBaseTime.Add(6 * time.Hour),
	}
	_, p := rateLimited.Classify()
	if !p.ResetAt.IsZero() {
		t.Fatalf("429 的失败不许带出 Params.ResetAt(两套时间线不能串);实际得到 %v", p.ResetAt)
	}
	if p.RetryAfter != 30*time.Second {
		t.Fatalf("429 的失败应带出 Params.RetryAfter=30s;实际得到 %v", p.RetryAfter)
	}

	// 额度带着 RetryAfter —— 冷却那条时间线不许渗进来。
	quota := pool.Failure{
		Kind:       pool.FailureQuotaExhausted,
		Status:     200,
		RetryAfter: 30 * time.Second,
		ResetAt:    errBaseTime.Add(3 * time.Hour),
	}
	_, p = quota.Classify()
	if p.RetryAfter != 0 {
		t.Fatalf("额度用完不许带出 Params.RetryAfter(两套时间线不能串);实际得到 %v", p.RetryAfter)
	}
	if !p.ResetAt.Equal(errBaseTime.Add(3 * time.Hour)) {
		t.Fatalf("额度用完应带出 Params.ResetAt;实际得到 %v", p.ResetAt)
	}
}

// T1.8 —— 换号判定:**只有**内容策略拒绝不换号,其余(含分不出来的)都换号。
// 断言的是「账号没问题就不换号,换号只是白白消耗别的号」。
func TestSwitchAccount_OnlyContentPolicyKeepsAccount(t *testing.T) {
	cases := []struct {
		kind pool.FailureKind
		want bool
	}{
		{pool.FailureContentPolicy, false},
		{pool.FailureUnauthorized, true},
		{pool.FailureRateLimited, true},
		{pool.FailureForbidden, true},
		{pool.FailureQuotaExhausted, true},
		{pool.FailureTransient, true},
		{pool.FailureUnknown, true},
	}
	for _, c := range cases {
		got := pool.SwitchAccount(c.kind)
		if got != c.want {
			t.Fatalf("%v 的换号判定应为 %v;实际得到 %v", c.kind, c.want, got)
		}
	}
}

// T1.9 —— 映射层**不碰**时钟与阈值。
//
// Params.Now 留零(由 Scheduler.Release 用调度器的时钟填,这里再取一次 time.Now()
// 就有了两个「现在」);ForbiddenThreshold 归 P3-9;SuspectWindow 归 P3-4。
// 断言的是「映射只做映射」。
func TestClassify_LeavesNowAndThresholdsToCaller(t *testing.T) {
	kinds := []pool.FailureKind{
		pool.FailureUnknown,
		pool.FailureUnauthorized,
		pool.FailureRateLimited,
		pool.FailureForbidden,
		pool.FailureQuotaExhausted,
		pool.FailureContentPolicy,
		pool.FailureTransient,
	}
	for _, k := range kinds {
		f := pool.Failure{Kind: k, RetryAfter: 30 * time.Second, ResetAt: errBaseTime}
		_, p := f.Classify()
		if !p.Now.IsZero() {
			t.Fatalf("%v 的映射不许设置 Params.Now;实际得到 %v", k, p.Now)
		}
		if p.ForbiddenThreshold != 0 {
			t.Fatalf("%v 的映射不许设置 Params.ForbiddenThreshold;实际得到 %d", k, p.ForbiddenThreshold)
		}
		if p.SuspectWindow != 0 {
			t.Fatalf("%v 的映射不许设置 Params.SuspectWindow;实际得到 %v", k, p.SuspectWindow)
		}
	}
}

// T1.10 —— 六个分类各有一个稳定短名;FailureUnknown ⇒ "unknown"。
// 断言的是「日志与测试输出里的短名稳定」—— 短名进了日志,改名就是改日志格式。
func TestFailureKind_String(t *testing.T) {
	cases := []struct {
		kind pool.FailureKind
		want string
	}{
		{pool.FailureUnknown, "unknown"},
		{pool.FailureUnauthorized, "unauthorized"},
		{pool.FailureRateLimited, "rate_limited"},
		{pool.FailureForbidden, "forbidden"},
		{pool.FailureQuotaExhausted, "quota_exhausted"},
		{pool.FailureContentPolicy, "content_policy"},
		{pool.FailureTransient, "transient"},
	}
	for _, c := range cases {
		if got := c.kind.String(); got != c.want {
			t.Fatalf("%d 的短名应为 %q;实际得到 %q", int(c.kind), c.want, got)
		}
	}
}
