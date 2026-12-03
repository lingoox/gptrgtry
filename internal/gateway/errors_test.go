package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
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

// errorBody 是错误响应体的形状 —— 只取本文件要断言的字段。
type errorBody struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	} `json:"error"`
}

// decodeErrorBody 把 recorder 的响应体解成 errorBody。
//
// ⚠️ **解不出来就直接 fatal** —— 形状不对时,后面的断言全是噪声。
func decodeErrorBody(t *testing.T, w *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var body errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("响应体不是合法 JSON: %v (%s)", err, w.Body.String())
	}
	return body
}

// T47.29 writeOutward 的**响应体形状**。
//
// ⚠️ **空 code ⇒ JSON 里是 null,不是空串**(L16)—— 这是**线上真实响应体**的形状。
// 若实现写成 `code: ""`,调用方拿到的是空串而不是 null,
// 而 OpenAI 的形状是 null ⇒ 这里把它钉死。
func TestWriteOutwardBodyShape(t *testing.T) {
	t.Run("空 code ⇒ null", func(t *testing.T) {
		w := httptest.NewRecorder()
		writeOutward(w, outwardFor(catBadRequest))

		if w.Code != 400 {
			t.Fatalf("status = %d,想要 400", w.Code)
		}
		body := decodeErrorBody(t, w)
		if body.Error.Code != nil {
			t.Fatalf("code = %#v,想要 null(不是空串)", body.Error.Code)
		}
		if body.Error.Type != "invalid_request_error" {
			t.Fatalf("type = %q,想要 %q", body.Error.Type, "invalid_request_error")
		}
		if body.Error.Message != "请求不合法" {
			t.Fatalf("message = %q,想要 %q", body.Error.Message, "请求不合法")
		}
		// ⚠️ 原始 JSON 里也必须是 null —— 空串会写成 "code":""。
		if !strings.Contains(w.Body.String(), `"code":null`) {
			t.Fatalf("响应体 = %s,想要含 %q", w.Body.String(), `"code":null`)
		}
	})

	t.Run("非空 code ⇒ 原样写出", func(t *testing.T) {
		w := httptest.NewRecorder()
		writeOutward(w, outwardFor(catPolicyRejected))

		if w.Code != 400 {
			t.Fatalf("status = %d,想要 400", w.Code)
		}
		body := decodeErrorBody(t, w)
		if body.Error.Code != "content_policy_rejected" {
			t.Fatalf("code = %#v,想要 %q", body.Error.Code, "content_policy_rejected")
		}
		if body.Error.Type != "invalid_request_error" {
			t.Fatalf("type = %q,想要 %q", body.Error.Type, "invalid_request_error")
		}
		if body.Error.Message != "请求被内容策略拒绝" {
			t.Fatalf("message = %q,想要 %q", body.Error.Message, "请求被内容策略拒绝")
		}
		if strings.Contains(w.Body.String(), `"code":null`) {
			t.Fatalf("响应体 = %s,不该含 %q", w.Body.String(), `"code":null`)
		}
	})

	// ⚠️ **这一行专门用来钉死 `status` / `type` 是照抄 `oc`,不是写死的常量** ——
	// 前两个子用例的 `status` 都是 400、`type` 都是 "invalid_request_error",
	// 恰好等于常量的值 ⇒ 把 writeOutward 改成写死常量时它们照样全绿。
	// 这一行的 status(429)与 type("rate_limit_error")都跟那两行不同 ⇒ 写死就必红。
	t.Run("status/type 照抄 oc(不是常量)", func(t *testing.T) {
		w := httptest.NewRecorder()
		writeOutward(w, outwardFor(catQuotaExhausted))

		if w.Code != 429 {
			t.Fatalf("status = %d,想要 429", w.Code)
		}
		body := decodeErrorBody(t, w)
		if body.Error.Type != "rate_limit_error" {
			t.Fatalf("type = %q,想要 %q", body.Error.Type, "rate_limit_error")
		}
		if body.Error.Code != "upstream_quota_exhausted" {
			t.Fatalf("code = %#v,想要 %q", body.Error.Code, "upstream_quota_exhausted")
		}
		if body.Error.Message != "上游账号额度已用尽" {
			t.Fatalf("message = %q,想要 %q", body.Error.Message, "上游账号额度已用尽")
		}
	})
}

// T47.30 retryAfterSeconds:0 / 负数 / 不足 1 秒 ⇒ **至少 1 秒**;90 秒 ⇒ 90。
//
// ⚠️ **0 秒的 Retry-After 等于「现在就来」,没有意义** ⇒ 必须保底到 1。
//
// ⚠️ **秒数是截断,不是向上取整** —— 与 P4-3(`limiter.go`)的既有行为逐字一致(L18)。
func TestRetryAfterSecondsAtLeastOne(t *testing.T) {
	cases := []struct {
		name string
		d    time.Duration
		want int
	}{
		{"0 ⇒ 1", 0, 1},
		{"负数 ⇒ 1", -5 * time.Second, 1},
		{"不足 1 秒 ⇒ 1", 500 * time.Millisecond, 1},
		{"90 秒 ⇒ 90", 90 * time.Second, 90},
		{"1.9 秒 ⇒ 1(截断,不是向上取整)", 1900 * time.Millisecond, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := retryAfterSeconds(c.d); got != c.want {
				t.Fatalf("retryAfterSeconds(%s) = %d,想要 %d", c.d, got, c.want)
			}
		})
	}
}
