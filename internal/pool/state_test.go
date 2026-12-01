package pool

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// 测试用的基准时刻 —— 固定值 ⇒ 断言可以断具体时间,不用 sleep。
var base = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// acc 造一个只带状态的账号 —— 状态机只需要 status / status_until / forbidden_count。
func acc(s Status) Account {
	return Account{ID: 1, Status: s}
}

// mustStep 跑一次迁移并断言无错。
func mustStep(t *testing.T, a Account, trig Trigger, p Params) Transition {
	t.Helper()
	tr, err := a.Step(trig, p)
	if err != nil {
		t.Fatalf("状态 %q + 触发 %v 应当合法,却报错: %v", a.Status, trig, err)
	}
	return tr
}

// mustIllegal 断言这次迁移非法。
func mustIllegal(t *testing.T, a Account, trig Trigger, p Params) {
	t.Helper()
	if _, err := a.Step(trig, p); !errors.Is(err, ErrIllegalTransition) {
		t.Fatalf("状态 %q + 触发 %v 应当返回 ErrIllegalTransition,实际 err=%v", a.Status, trig, err)
	}
}

// ---- 领用 ----

// T1 只有 fresh 能被领用。
func TestStep_LeasedFromFresh(t *testing.T) {
	tr := mustStep(t, acc(StatusFresh), TriggerLeased, Params{Now: base})
	if tr.Next != StatusInUse {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusInUse)
	}
	if tr.ReleaseLease {
		t.Error("领用时不该释放租约(ReleaseLease 应为 false)")
	}
	if tr.Reason != "leased" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "leased")
	}
}

// T2 一个号不能被领两次。
func TestStep_LeasedTwiceIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusInUse), TriggerLeased, Params{Now: base})
}

// ---- 请求结果类 ----

// T3 in_use 收到成功 ⇒ 顺带释放租约。
func TestStep_SuccessFromInUseReleasesLease(t *testing.T) {
	tr := mustStep(t, acc(StatusInUse), TriggerSuccess, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if !tr.ReleaseLease {
		t.Error("离开 in_use 必须释放租约(ReleaseLease 应为 true)")
	}
}

// T4 fresh 收到成功 ⇒ 原地保持 fresh,没有租约要放。
func TestStep_SuccessFromFreshKeepsFresh(t *testing.T) {
	tr := mustStep(t, acc(StatusFresh), TriggerSuccess, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.ReleaseLease {
		t.Error("fresh 没有租约,不该释放(ReleaseLease 应为 false)")
	}
}

// T5 401 ⇒ need_refresh(401 是 token 失效,不是封禁)。
func TestStep_UnauthorizedGoesNeedRefresh(t *testing.T) {
	tr := mustStep(t, acc(StatusInUse), TriggerUnauthorized, Params{Now: base})
	if tr.Next != StatusNeedRefresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusNeedRefresh)
	}
	if !tr.ReleaseLease {
		t.Error("离开 in_use 必须释放租约(ReleaseLease 应为 true)")
	}
	if !tr.Until.IsZero() {
		t.Errorf("need_refresh 不限时,Until 应为零值,实际 %v", tr.Until)
	}
}

// T6 429 的冷却时长用上游给的 RetryAfter。
func TestStep_RateLimitedUsesRetryAfter(t *testing.T) {
	tr := mustStep(t, acc(StatusInUse), TriggerRateLimited, Params{Now: base, RetryAfter: 90 * time.Second})
	if tr.Next != StatusCooldown {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusCooldown)
	}
	if want := base.Add(90 * time.Second); !tr.Until.Equal(want) {
		t.Errorf("Until = %v,期望 %v", tr.Until, want)
	}
}

// T7 上游没给 Retry-After ⇒ 用兜底 60 秒。
func TestStep_RateLimitedFallsBackToDefault(t *testing.T) {
	tr := mustStep(t, acc(StatusFresh), TriggerRateLimited, Params{Now: base, RetryAfter: 0})
	if tr.Next != StatusCooldown {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusCooldown)
	}
	// ⚠️ 断**字面值**不断常量 —— 断常量等于恒真(把常量改掉测试照样绿)。
	// 60 秒是**规格值**(卡片 S11),要改它先改规格。
	if want := base.Add(60 * time.Second); !tr.Until.Equal(want) {
		t.Errorf("Until = %v,期望 %v", tr.Until, want)
	}
}

// T8 403 未达阈值 ⇒ suspect 并累计次数。
func TestStep_ForbiddenCountsAndSuspects(t *testing.T) {
	a := acc(StatusInUse)
	a.ForbiddenCount = 0
	tr := mustStep(t, a, TriggerForbidden, Params{Now: base, ForbiddenThreshold: 3, SuspectWindow: 10 * time.Minute})
	if tr.Next != StatusSuspect {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusSuspect)
	}
	if !tr.CountForbidden {
		t.Error("403 必须顺带 forbidden_count +1(CountForbidden 应为 true)")
	}
	if want := base.Add(10 * time.Minute); !tr.Until.Equal(want) {
		t.Errorf("Until = %v,期望 %v", tr.Until, want)
	}
}

// T9 第 N 次 403 恰好等于阈值 ⇒ 直接封禁。
func TestStep_ForbiddenAtThresholdBans(t *testing.T) {
	a := acc(StatusInUse)
	a.ForbiddenCount = 2
	tr := mustStep(t, a, TriggerForbidden, Params{Now: base, ForbiddenThreshold: 3})
	if tr.Next != StatusBanned {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusBanned)
	}
	if !tr.CountForbidden {
		t.Error("403 必须顺带 forbidden_count +1(CountForbidden 应为 true)")
	}
	if !tr.Until.IsZero() {
		t.Errorf("banned 是终态不限时,Until 应为零值,实际 %v", tr.Until)
	}
}

// T10 超过阈值 ⇒ 封禁。
func TestStep_ForbiddenOverThresholdBans(t *testing.T) {
	a := acc(StatusInUse)
	a.ForbiddenCount = 5
	tr := mustStep(t, a, TriggerForbidden, Params{Now: base, ForbiddenThreshold: 3})
	if tr.Next != StatusBanned {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusBanned)
	}
	if !tr.CountForbidden {
		t.Error("403 必须顺带 forbidden_count +1(CountForbidden 应为 true)")
	}
}

// T11 阈值为 0 ⇒ 只累计不封号;SuspectWindow=0 ⇒ 走 30 分钟兜底窗口。
func TestStep_ForbiddenWithoutThresholdOnlyCounts(t *testing.T) {
	a := acc(StatusInUse)
	a.ForbiddenCount = 7
	tr := mustStep(t, a, TriggerForbidden, Params{Now: base, ForbiddenThreshold: 0, SuspectWindow: 0})
	if tr.Next != StatusSuspect {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusSuspect)
	}
	if !tr.CountForbidden {
		t.Error("403 必须顺带 forbidden_count +1(CountForbidden 应为 true)")
	}
	// ⚠️ 断**字面值**不断常量 —— 断常量等于恒真(把常量改掉测试照样绿)。
	// 30 分钟是**规格值**(卡片 §二),要改它先改规格。
	if want := base.Add(30 * time.Minute); !tr.Until.Equal(want) {
		t.Errorf("Until = %v,期望 %v", tr.Until, want)
	}
}

// T12 额度用完 ⇒ 用上游给的恢复时刻。
func TestStep_QuotaExhaustedUsesResetAt(t *testing.T) {
	reset := base.Add(3 * time.Hour)
	tr := mustStep(t, acc(StatusInUse), TriggerQuotaExhausted, Params{Now: base, ResetAt: reset})
	if tr.Next != StatusQuotaExhausted {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusQuotaExhausted)
	}
	if !tr.Until.Equal(reset) {
		t.Errorf("Until = %v,期望 %v", tr.Until, reset)
	}
}

// T13 恢复时刻解析不出来 ⇒ 保守冷却 6 小时。
func TestStep_QuotaExhaustedFallsBackToSixHours(t *testing.T) {
	tr := mustStep(t, acc(StatusInUse), TriggerQuotaExhausted, Params{Now: base})
	if tr.Next != StatusQuotaExhausted {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusQuotaExhausted)
	}
	// ⚠️ 断**字面值**不断常量 —— 断常量等于恒真(把常量改掉测试照样绿)。
	// 6 小时是**规格值**(卡片 S12 / 规格 §5.2 第 3 条),要改它先改规格。
	if want := base.Add(6 * time.Hour); !tr.Until.Equal(want) {
		t.Errorf("Until = %v,期望 %v", tr.Until, want)
	}
}

// T14 策略拒绝是调用方的锅 ⇒ 账号回到可用,且**绝不**进 403 计数。
func TestStep_ContentPolicyKeepsAccountUsable(t *testing.T) {
	tr := mustStep(t, acc(StatusInUse), TriggerContentPolicy, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if !tr.ReleaseLease {
		t.Error("离开 in_use 必须释放租约(ReleaseLease 应为 true)")
	}
	if tr.CountForbidden {
		t.Error("策略拒绝绝不进 403 计数(CountForbidden 应为 false)")
	}
}

// T15 临时故障 ⇒ 账号本身没问题,回到可用。
func TestStep_TransientKeepsAccountUsable(t *testing.T) {
	tr := mustStep(t, acc(StatusInUse), TriggerTransient, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if !tr.ReleaseLease {
		t.Error("离开 in_use 必须释放租约(ReleaseLease 应为 true)")
	}
}

// ---- 时间类 ----

// T16 冷却到期 ⇒ 回池。
func TestStep_CooldownElapsesToFresh(t *testing.T) {
	a := acc(StatusCooldown)
	a.StatusUntil = base.Add(-time.Minute)
	tr := mustStep(t, a, TriggerTimeElapsed, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.Reason != "cooldown_done" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "cooldown_done")
	}
}

// T17 冷却没到期 ⇒ 原地不动(**不是错误**)。
func TestStep_CooldownNotElapsedStays(t *testing.T) {
	a := acc(StatusCooldown)
	a.StatusUntil = base.Add(5 * time.Minute)
	tr := mustStep(t, a, TriggerTimeElapsed, Params{Now: base})
	if tr.Next != StatusCooldown {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusCooldown)
	}
	if !tr.Until.Equal(a.StatusUntil) {
		t.Errorf("Until = %v,期望原值 %v", tr.Until, a.StatusUntil)
	}
}

// T18 额度到期 ⇒ 回池。
func TestStep_QuotaElapsesToFresh(t *testing.T) {
	a := acc(StatusQuotaExhausted)
	a.StatusUntil = base.Add(-time.Second)
	tr := mustStep(t, a, TriggerTimeElapsed, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.Reason != "quota_ready" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "quota_ready")
	}
}

// T19 额度没到期 ⇒ 原地不动。
func TestStep_QuotaNotElapsedStays(t *testing.T) {
	a := acc(StatusQuotaExhausted)
	a.StatusUntil = base.Add(time.Hour)
	tr := mustStep(t, a, TriggerTimeElapsed, Params{Now: base})
	if tr.Next != StatusQuotaExhausted {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusQuotaExhausted)
	}
	if !tr.Until.Equal(a.StatusUntil) {
		t.Errorf("Until = %v,期望原值 %v", tr.Until, a.StatusUntil)
	}
}

// T20 嫌疑窗口到期 ⇒ 回 fresh,403 次数靠原值保留(这次不再 +1)。
func TestStep_SuspectElapsesToFresh(t *testing.T) {
	a := acc(StatusSuspect)
	a.StatusUntil = base.Add(-time.Minute)
	a.ForbiddenCount = 2
	tr := mustStep(t, a, TriggerTimeElapsed, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.CountForbidden {
		t.Error("回 fresh 时不 +1 计数(CountForbidden 应为 false)")
	}
	if tr.Reason != "suspect_expired" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "suspect_expired")
	}
}

// T21 嫌疑窗口没到期 ⇒ 原地不动。
func TestStep_SuspectNotElapsedStays(t *testing.T) {
	a := acc(StatusSuspect)
	a.StatusUntil = base.Add(20 * time.Minute)
	tr := mustStep(t, a, TriggerTimeElapsed, Params{Now: base})
	if tr.Next != StatusSuspect {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusSuspect)
	}
	if !tr.Until.Equal(a.StatusUntil) {
		t.Errorf("Until = %v,期望原值 %v", tr.Until, a.StatusUntil)
	}
}

// ---- 续期类 ----

// T22 refresh 成功 ⇒ 回 fresh。
func TestStep_RefreshSucceededToFresh(t *testing.T) {
	tr := mustStep(t, acc(StatusNeedRefresh), TriggerRefreshSucceeded, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.Reason != "refresh_ok" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "refresh_ok")
	}
}

// T23 refresh 失败 ⇒ dead(明确不可用)。
func TestStep_RefreshFailedToDead(t *testing.T) {
	tr := mustStep(t, acc(StatusNeedRefresh), TriggerRefreshFailed, Params{Now: base})
	if tr.Next != StatusDead {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusDead)
	}
	if tr.Reason != "refresh_failed" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "refresh_failed")
	}
}

// T24 不是 need_refresh 就不该收到 refresh 信号。
func TestStep_RefreshSucceededOnFreshIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusFresh), TriggerRefreshSucceeded, Params{Now: base})
}

// ---- R2 / R3 ----

// T25 R2:cooldown 不在池子里 ⇒ 不会有请求打到它。
func TestStep_RequestOutcomeOnCooldownIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusCooldown), TriggerSuccess, Params{Now: base})
}

// T26 R2:need_refresh 同理。
func TestStep_RequestOutcomeOnNeedRefreshIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusNeedRefresh), TriggerSuccess, Params{Now: base})
}

// T27 R2:suspect 同理。
func TestStep_RequestOutcomeOnSuspectIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusSuspect), TriggerForbidden, Params{Now: base, ForbiddenThreshold: 3})
}

// T28 R3:三种终态都吸收一切上游信号,原地不动且**不是错误**。
func TestStep_TerminalStatesAbsorbSignals(t *testing.T) {
	for _, s := range []Status{StatusBanned, StatusDead, StatusDisabled} {
		tr, err := acc(s).Step(TriggerForbidden, Params{Now: base, ForbiddenThreshold: 3})
		if err != nil {
			t.Fatalf("终态 %q 吸收信号不该报错,却报: %v", s, err)
		}
		if tr.Next != s {
			t.Errorf("终态 %q 吸收信号后 Next = %q,期望原地不动", s, tr.Next)
		}
		if tr.Reason != "terminal_ignored" {
			t.Errorf("终态 %q 吸收信号 Reason = %q,期望 %q", s, tr.Reason, "terminal_ignored")
		}
		if tr.ReleaseLease {
			t.Errorf("终态 %q 吸收信号不该释放租约", s)
		}
	}
}

// ---- 人工类 ----

// T29 人工启用 disabled。
func TestStep_ManualEnableFromDisabled(t *testing.T) {
	tr := mustStep(t, acc(StatusDisabled), TriggerManualEnable, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.Reason != "manual_enable" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "manual_enable")
	}
}

// T30 人工解禁 banned。
func TestStep_ManualEnableFromBanned(t *testing.T) {
	tr := mustStep(t, acc(StatusBanned), TriggerManualEnable, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.Reason != "manual_unban" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "manual_unban")
	}
}

// T31 人工复活 dead。
func TestStep_ManualEnableFromDead(t *testing.T) {
	tr := mustStep(t, acc(StatusDead), TriggerManualEnable, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.Reason != "manual_revive" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "manual_revive")
	}
}

// T32 人工禁用 fresh。
func TestStep_ManualDisableFromFresh(t *testing.T) {
	tr := mustStep(t, acc(StatusFresh), TriggerManualDisable, Params{Now: base})
	if tr.Next != StatusDisabled {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusDisabled)
	}
	if tr.ReleaseLease {
		t.Error("fresh 没有租约,不该释放(ReleaseLease 应为 false)")
	}
}

// T33 已经禁用了,再禁用是非法迁移。
func TestStep_ManualDisableFromDisabledIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusDisabled), TriggerManualDisable, Params{Now: base})
}

// T34 fresh 没有到期语义。
func TestStep_TimeElapsedOnFreshIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusFresh), TriggerTimeElapsed, Params{Now: base})
}

// T35 Reason 只放短标签,绝不回显上游原文(邮箱/token/口令)。
func TestStep_ReasonNeverCarriesUpstreamText(t *testing.T) {
	// 全部合法 Reason 的白名单 —— 白名单之外的值说明有人塞了上游原文。
	allowed := map[string]bool{
		"leased": true, "ok": true, "http_401": true, "http_429": true, "http_403": true,
		"quota_exhausted": true, "content_policy": true, "transient": true,
		"refresh_ok": true, "refresh_failed": true,
		"cooldown_done": true, "cooldown_not_elapsed": true,
		"quota_ready": true, "quota_not_ready": true,
		"suspect_expired": true, "suspect_not_expired": true,
		"terminal_ignored": true,
		"manual_enable":    true, "manual_unban": true, "manual_revive": true, "manual_disable": true,
	}
	// 凭据字样:Reason 里出现任何一个都说明泄漏了。
	forbidden := []string{"test@example.com", "token", "password", "passwd", "secret", "cookie", "@"}

	statuses := []Status{
		StatusFresh, StatusInUse, StatusCooldown, StatusQuotaExhausted, StatusNeedRefresh,
		StatusSuspect, StatusBanned, StatusDead, StatusDisabled,
	}
	triggers := []Trigger{
		TriggerLeased, TriggerSuccess, TriggerUnauthorized, TriggerRateLimited, TriggerForbidden,
		TriggerQuotaExhausted, TriggerContentPolicy, TriggerTransient, TriggerRefreshSucceeded,
		TriggerRefreshFailed, TriggerTimeElapsed, TriggerManualEnable, TriggerManualDisable,
	}
	for _, s := range statuses {
		for _, trig := range triggers {
			a := acc(s)
			a.StatusUntil = base.Add(time.Minute)
			tr, err := a.Step(trig, Params{Now: base, ForbiddenThreshold: 3})
			if err != nil {
				// 非法迁移的错误文本同样不能带凭据。
				if err.Error() != ErrIllegalTransition.Error() {
					t.Errorf("状态 %q + 触发 %v 的错误文本不是哨兵原文: %q", s, trig, err.Error())
				}
				continue
			}
			if !allowed[tr.Reason] {
				t.Errorf("状态 %q + 触发 %v 的 Reason = %q,不在短标签白名单里", s, trig, tr.Reason)
			}
			lower := strings.ToLower(tr.Reason)
			for _, f := range forbidden {
				if strings.Contains(lower, f) {
					t.Errorf("Reason %q 里出现了凭据字样 %q", tr.Reason, f)
				}
			}
		}
	}
}

// T36 Params.Now 为零值 ⇒ 用当前时间,不 panic。
func TestStep_ZeroParamsNowUsesCurrentTime(t *testing.T) {
	before := time.Now()
	tr, err := acc(StatusFresh).Step(TriggerRateLimited, Params{})
	if err != nil {
		t.Fatalf("零值 Params 不该报错: %v", err)
	}
	if tr.Next != StatusCooldown {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusCooldown)
	}
	if !tr.Until.After(before) {
		t.Errorf("Until = %v,期望晚于 %v", tr.Until, before)
	}
}

// T37 Trigger 的短名必须非空且互不相同。
func TestTrigger_String(t *testing.T) {
	all := []Trigger{
		TriggerLeased, TriggerSuccess, TriggerUnauthorized, TriggerRateLimited, TriggerForbidden,
		TriggerQuotaExhausted, TriggerContentPolicy, TriggerTransient, TriggerRefreshSucceeded,
		TriggerRefreshFailed, TriggerTimeElapsed, TriggerManualEnable, TriggerManualDisable,
	}
	seen := map[string]Trigger{}
	for _, trig := range all {
		s := trig.String()
		if s == "" {
			t.Fatalf("触发 %d 的短名是空串", trig)
		}
		if s == "unknown" {
			t.Errorf("触发 %d 不该返回 unknown", trig)
		}
		if prev, dup := seen[s]; dup {
			t.Errorf("触发 %d 与 %d 的短名重复: %q", trig, prev, s)
		}
		seen[s] = trig
	}
	if len(seen) != len(all) {
		t.Errorf("短名有 %d 个,触发有 %d 个", len(seen), len(all))
	}
	if got := Trigger(999).String(); got != "unknown" {
		t.Errorf("未知触发 = %q,期望 %q", got, "unknown")
	}
}

// T38 in_use 被人工禁用 ⇒ 必须释放租约。
func TestStep_ManualDisableFromInUseReleasesLease(t *testing.T) {
	tr := mustStep(t, acc(StatusInUse), TriggerManualDisable, Params{Now: base})
	if tr.Next != StatusDisabled {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusDisabled)
	}
	if !tr.ReleaseLease {
		t.Error("离开 in_use 必须释放租约(ReleaseLease 应为 true)")
	}
}

// T39 in_use 不能被人工启用 —— 持有租约的号必须先归还。
func TestStep_ManualEnableFromInUseIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusInUse), TriggerManualEnable, Params{Now: base})
}

// ---- 零值 status_until:一律视为「已经到期」⇒ 立刻回池 ----
//
// ⚠️ 为什么要钉死这一格:零值只可能来自撕裂写 / 历史脏数据 / 调用方把「不限时」
// 写成了零时间。若按另一种读法(零值 ⇒ 未到期),一个 status='cooldown' 但
// status_until 为 NULL 的号**永远不会被自动恢复路径捞回池** ⇒ 容量永久损失。
// ⇒ 宁可多失败一次请求,不要永久少一个号。

// T40 cooldown 的 status_until 为零值 ⇒ 视为已到期。
func TestStep_CooldownWithZeroUntilIsTreatedAsElapsed(t *testing.T) {
	a := acc(StatusCooldown)
	a.StatusUntil = time.Time{}
	tr := mustStep(t, a, TriggerTimeElapsed, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.Reason != "cooldown_done" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "cooldown_done")
	}
}

// T41 quota_exhausted 的 status_until 为零值 ⇒ 视为已到期。
func TestStep_QuotaWithZeroUntilIsTreatedAsElapsed(t *testing.T) {
	a := acc(StatusQuotaExhausted)
	a.StatusUntil = time.Time{}
	tr := mustStep(t, a, TriggerTimeElapsed, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.Reason != "quota_ready" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "quota_ready")
	}
}

// T42 suspect 的 status_until 为零值 ⇒ 视为已到期(403 次数保留)。
func TestStep_SuspectWithZeroUntilIsTreatedAsElapsed(t *testing.T) {
	a := acc(StatusSuspect)
	a.StatusUntil = time.Time{}
	a.ForbiddenCount = 2
	tr := mustStep(t, a, TriggerTimeElapsed, Params{Now: base})
	if tr.Next != StatusFresh {
		t.Errorf("Next = %q,期望 %q", tr.Next, StatusFresh)
	}
	if tr.Reason != "suspect_expired" {
		t.Errorf("Reason = %q,期望 %q", tr.Reason, "suspect_expired")
	}
	if tr.CountForbidden {
		t.Error("回 fresh 时不 +1 计数(CountForbidden 应为 false)")
	}
}

// ---- 非法迁移的其余格子(逐状态穷举,漏一格就是漏洞) ----

// T43 持有租约的号不该收到 refresh 成功信号。
func TestStep_RefreshSucceededOnInUseIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusInUse), TriggerRefreshSucceeded, Params{Now: base})
}

// T44 持有租约的号不该收到 refresh 失败信号。
func TestStep_RefreshFailedOnInUseIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusInUse), TriggerRefreshFailed, Params{Now: base})
}

// T45 in_use 没有到期语义(它靠租约超时回收,不是靠 status_until)。
func TestStep_TimeElapsedOnInUseIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusInUse), TriggerTimeElapsed, Params{Now: base})
}

// T46 need_refresh 没有到期语义。
func TestStep_TimeElapsedOnNeedRefreshIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusNeedRefresh), TriggerTimeElapsed, Params{Now: base})
}

// T47 给一个「等续期」的号发人工启用没有意义。
func TestStep_ManualEnableOnNeedRefreshIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusNeedRefresh), TriggerManualEnable, Params{Now: base})
}

// T48 已经被封禁,没得再禁。
func TestStep_ManualDisableOnBannedIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusBanned), TriggerManualDisable, Params{Now: base})
}

// T49 已经死了,没得再禁。
func TestStep_ManualDisableOnDeadIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusDead), TriggerManualDisable, Params{Now: base})
}

// T50 终态没有到期语义(三种终态各测一遍)。
func TestStep_TimeElapsedOnTerminalIsIllegal(t *testing.T) {
	for _, s := range []Status{StatusBanned, StatusDead, StatusDisabled} {
		mustIllegal(t, acc(s), TriggerTimeElapsed, Params{Now: base})
	}
}

// T51 词表以外的触发一律非法(不能因为 switch 漏了 case 就悄悄放行)。
func TestStep_UnknownTriggerIsIllegal(t *testing.T) {
	mustIllegal(t, acc(StatusFresh), Trigger(999), Params{Now: base})
}
