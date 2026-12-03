package gateway

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"gptrgtry/internal/imgapi"
)

// 本文件的用例编号沿用 P4-7 的用例表(T47.1~T47.15)。
//
// ⚠️ **断言一律写字面量** —— 不用 kindInvalidRequest / codeRateLimited 这类常量。
// 断言要钉住**线上真实值**,不能跟着常量一起漂。
// 常量被改错时,本文件必须红 —— 这正是「表」的唯一真源能守住的原因。

// errNow 是本文件用的固定「现在」。
//
// ⚠️ **不依赖别的测试文件的变量** —— 本文件自成一个闭环。
var errNow = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

// assertOutward 断言某个类别的对外错误码。
func assertOutward(t *testing.T, cat failureCategory, wantStatus int, wantKind string, wantCode string) {
	t.Helper()
	oc := outwardFor(cat)
	if oc.status != wantStatus {
		t.Fatalf("status = %d,想要 %d", oc.status, wantStatus)
	}
	if oc.kind != wantKind {
		t.Fatalf("kind = %q,想要 %q", oc.kind, wantKind)
	}
	if oc.code != wantCode {
		t.Fatalf("code = %q,想要 %q", oc.code, wantCode)
	}
}

// T47.1 表里每个类别都有行,且没有多余的行。
func TestOutwardTableCoversEveryCategory(t *testing.T) {
	cats := []failureCategory{
		catBadRequest,
		catInvalidToken,
		catNotAllowed,
		catRateLimited,
		catPolicyRejected,
		catQuotaExhausted,
		catUpstreamFailure,
		catNoAccount,
		catInternal,
	}
	for _, c := range cats {
		if _, ok := outwardTable[c]; !ok {
			t.Fatalf("类别 %d 不在表里", c)
		}
	}
	if len(outwardTable) != 9 {
		t.Fatalf("表里有 %d 行,想要 9", len(outwardTable))
	}
	// catUnknown 是零值,必须由 outwardFor 兜底,不许在表里占一行。
	if _, ok := outwardTable[catUnknown]; ok {
		t.Fatalf("catUnknown 不该在表里(它由 outwardFor 兜底成 500)")
	}
}

// T47.2 参数不合法 ⇒ 400。
func TestOutwardForBadRequest(t *testing.T) {
	assertOutward(t, catBadRequest, 400, "invalid_request_error", "")
}

// T47.3 令牌无效 ⇒ 401。
func TestOutwardForInvalidToken(t *testing.T) {
	assertOutward(t, catInvalidToken, 401, "invalid_request_error", "invalid_api_key")
}

// T47.4 白名单拒绝 ⇒ 403。
func TestOutwardForNotAllowed(t *testing.T) {
	assertOutward(t, catNotAllowed, 403, "ip_not_allowed", "ip_not_allowed")
}

// T47.5 网关限流 ⇒ 429。
func TestOutwardForRateLimited(t *testing.T) {
	assertOutward(t, catRateLimited, 429, "rate_limit_error", "rate_limit_exceeded")
}

// T47.6 策略拒绝 ⇒ 400(不是 502)。
//
// ⚠️ 策略拒绝是**调用方的锅**(提示词本身会被拒)⇒ 400。
func TestOutwardForPolicyRejected(t *testing.T) {
	assertOutward(t, catPolicyRejected, 400, "invalid_request_error", "content_policy_rejected")
}

// T47.7 额度耗尽 ⇒ 429(不是 502)。
//
// ⚠️ 额度耗尽**可重试** ⇒ 429,调用方等额度重置就能再来。
func TestOutwardForQuotaExhausted(t *testing.T) {
	assertOutward(t, catQuotaExhausted, 429, "rate_limit_error", "upstream_quota_exhausted")
}

// T47.8 上游故障 ⇒ 502。
func TestOutwardForUpstreamFailure(t *testing.T) {
	assertOutward(t, catUpstreamFailure, 502, "upstream_error", "")
}

// T47.9 池里没号 ⇒ 503(不是 502)。
func TestOutwardForNoAccount(t *testing.T) {
	assertOutward(t, catNoAccount, 503, "no_account_available", "")
}

// T47.10 网关内部错误 ⇒ 500。
func TestOutwardForInternal(t *testing.T) {
	assertOutward(t, catInternal, 500, "internal_error", "")
}

// T47.11 classifyUpstream 认额度耗尽。
//
// ⚠️ 两种形态都要认 —— 裸 sentinel 与 *imgapi.Error。
func TestClassifyUpstreamQuotaExhausted(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"裸 sentinel", imgapi.ErrQuotaExhausted},
		{"imgapi.Error", &imgapi.Error{Kind: imgapi.ErrQuotaExhausted, Status: 200}},
		{"包一层的", fmt.Errorf("生图失败: %w", imgapi.ErrQuotaExhausted)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classifyUpstream(c.err); got != catQuotaExhausted {
				t.Fatalf("classifyUpstream = %d,想要 %d", got, catQuotaExhausted)
			}
		})
	}
}

// T47.12 classifyUpstream 认策略拒绝。
//
// ⚠️ 两种形态都要认 —— 裸 sentinel 与 *imgapi.Error。
func TestClassifyUpstreamContentPolicy(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"裸 sentinel", imgapi.ErrContentPolicy},
		{"imgapi.Error", &imgapi.Error{Kind: imgapi.ErrContentPolicy, Status: 200}},
		{"包一层的", fmt.Errorf("生图失败: %w", imgapi.ErrContentPolicy)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classifyUpstream(c.err); got != catPolicyRejected {
				t.Fatalf("classifyUpstream = %d,想要 %d", got, catPolicyRejected)
			}
		})
	}
}

// T47.13 classifyUpstream 其余一律上游故障(对外 502)。
//
// ⚠️ 上游的 401 / 403 / 429 是**账号**的问题,不是调用方的 ⇒ 不能甩 401/403/429。
func TestClassifyUpstreamDefaultsToUpstreamFailure(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"nil", nil},
		{"上游 401", &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401}},
		{"上游 403", &imgapi.Error{Kind: imgapi.ErrForbidden, Status: 403}},
		{"上游 429", &imgapi.Error{Kind: imgapi.ErrRateLimited, Status: 429}},
		{"上游 5xx", &imgapi.Error{Status: 500}},
		{"网络错", errors.New("dial tcp: 连接失败")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := classifyUpstream(c.err); got != catUpstreamFailure {
				t.Fatalf("classifyUpstream = %d,想要 %d", got, catUpstreamFailure)
			}
		})
	}
}

// T47.14 未知类别兜底成 500(不许 panic,不许静默变成 400)。
func TestOutwardForUnknownCategoryFallsBackTo500(t *testing.T) {
	oc := outwardFor(catUnknown)
	if oc.status != 500 {
		t.Fatalf("status = %d,想要 500", oc.status)
	}
	if oc.kind != "internal_error" {
		t.Fatalf("kind = %q,想要 %q", oc.kind, "internal_error")
	}
	// 表外的类别(比如 iota 之后的越界值)也必须兜底。
	oc = outwardFor(failureCategory(9999))
	if oc.status != 500 {
		t.Fatalf("表外类别的 status = %d,想要 500", oc.status)
	}
}

// T47.15 upstreamRetryAfter:已知重置时刻 ⇒ 差值;超 1 小时 ⇒ 截顶;未知 ⇒ 0;已过 ⇒ 0。
func TestUpstreamRetryAfter(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want time.Duration
	}{
		{
			name: "90 秒后重置",
			err:  &imgapi.Error{Kind: imgapi.ErrQuotaExhausted, ResetAt: errNow.Add(90 * time.Second)},
			want: 90 * time.Second,
		},
		{
			name: "超 1 小时 ⇒ 截到 1 小时",
			err:  &imgapi.Error{Kind: imgapi.ErrQuotaExhausted, ResetAt: errNow.Add(3 * time.Hour)},
			want: time.Hour,
		},
		{
			name: "重置时刻未知 ⇒ 0",
			err:  &imgapi.Error{Kind: imgapi.ErrQuotaExhausted},
			want: 0,
		},
		{
			name: "已经过去 ⇒ 0",
			err:  &imgapi.Error{Kind: imgapi.ErrQuotaExhausted, ResetAt: errNow.Add(-time.Minute)},
			want: 0,
		},
		{
			name: "不是上游错误 ⇒ 0",
			err:  errors.New("普通错误"),
			want: 0,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := upstreamRetryAfter(c.err, errNow); got != c.want {
				t.Fatalf("upstreamRetryAfter = %s,想要 %s", got, c.want)
			}
		})
	}
}
