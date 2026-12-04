package imgapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"
)

// 429 的重试时长:响应头优先,其次 body 字段。
//
// 字段形态**未实测**(上游给的是数字还是字符串、单位是秒还是别的,
// 都没有真实抓包样本),所以解析器按容错写 —— 认不出来就当没有。
func TestRateLimited_RetryAfter(t *testing.T) {
	// 固定到将来某刻的 HTTP-date:http.TimeFormat 只到秒。
	future := time.Now().Add(2 * time.Minute).UTC().Truncate(time.Second)

	cases := []struct {
		name   string
		header string
		body   string
		want   time.Duration
		// tolerance 允许的误差(HTTP-date 那条要给点余量)。
		tolerance time.Duration
	}{
		{name: "头 delta-seconds", header: "120", want: 120 * time.Second},
		{name: "头 http-date", header: future.Format(http.TimeFormat), want: 2 * time.Minute, tolerance: 2 * time.Second},
		{name: "body retry_after 数字", body: `{"retry_after": 30}`, want: 30 * time.Second},
		{name: "body resets_in_seconds", body: `{"resets_in_seconds": 45}`, want: 45 * time.Second},
		{name: "body clears_in 时长串", body: `{"clears_in": "1m30s"}`, want: 90 * time.Second},
		{name: "body retry_after 纯数字串", body: `{"retry_after": "120"}`, want: 120 * time.Second},
		{name: "body 优先级 retry_after > resets_in_seconds", body: `{"retry_after": 30, "resets_in_seconds": 45}`, want: 30 * time.Second},
		{name: "body 优先级 resets_in_seconds > clears_in", body: `{"resets_in_seconds": 45, "clears_in": 60}`, want: 45 * time.Second},
		{name: "头优先于 body", header: "120", body: `{"retry_after": 30}`, want: 120 * time.Second},
		{name: "body 值认不出来", body: `{"retry_after": "坏值"}`, want: 0},
		{name: "body 不是 json", body: `not json at all`, want: 0},
		{name: "body 是 json 但没有重试字段", body: `{"detail": "too many requests"}`, want: 0},
		{name: "什么都没有", want: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.header != "" {
					w.Header().Set("Retry-After", tc.header)
				}
				w.WriteHeader(http.StatusTooManyRequests)
				if tc.body != "" {
					_, _ = w.Write([]byte(tc.body))
				}
			}))

			_, err := c.Quota(context.Background())
			if err == nil {
				t.Fatal("429 应该报错")
			}
			// 认不认得出重试时长,都必须归类成被限流。
			if !errors.Is(err, ErrRateLimited) {
				t.Fatalf("err=%v,不是 ErrRateLimited", err)
			}
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("err=%v,不是 *Error", err)
			}
			diff := e.RetryAfter - tc.want
			if diff < 0 {
				diff = -diff
			}
			if diff > tc.tolerance {
				t.Fatalf("RetryAfter=%v,想要 %v(容差 %v)", e.RetryAfter, tc.want, tc.tolerance)
			}
		})
	}
}

// 错误文本不能出现 "imgapi: imgapi: " 这种重复前缀。
func TestError_NoDuplicatePrefix(t *testing.T) {
	e := &Error{Kind: ErrRateLimited, Status: 429, RetryAfter: 2 * time.Second, Message: "正文"}
	got := e.Error()
	want := "imgapi: 被限流 (HTTP 429) retry_after=2s: 正文"
	if got != want {
		t.Fatalf("Error()=%q,想要 %q", got, want)
	}
}

// 没有分类时自己写前缀。
func TestError_NoKind(t *testing.T) {
	e := &Error{Status: 500, Message: "正文"}
	got := e.Error()
	if got != "imgapi: 上游错误 (HTTP 500): 正文" {
		t.Fatalf("Error()=%q", got)
	}
}

// 上游给出**荒谬**的重试秒数时,必须被钳到上限 ——
// 秒数大到 int64 装不下时换算会**绕回负数**,而负数在账号池里意味着
// 「立刻重试」⇒ 一个**正在被限流**的号被马上又打一次。
//
// 三个来源各来一条,证明它们都走到了出口的钳制:
//   - 响应头的 delta-seconds;
//   - body 里的 JSON number;
//   - body 里「长得像数字的字符串」。
func TestRetryAfter_AbsurdValueClampedToUpperBound(t *testing.T) {
	cases := []struct {
		name   string
		header string
		body   string
		// Atoi 走的是 int ⇒ 32 位平台装不下 9223372037 这个秒数,
		// 会直接「认不出来」而走不到溢出分支 ⇒ 那两条在 32 位上跳过。
		needInt64 bool
	}{
		{
			// 9223372037 秒 × 1e9 纳秒 > MaxInt64 ⇒ int64 溢出 ⇒ 绕回负数。
			name: "响应头 delta-seconds 溢出成负数", header: "9223372037", needInt64: true,
		},
		{
			// 5e9 秒(约 158 年)× 1e9 纳秒 = 5e18 纳秒,还在 int64 里但荒谬透顶。
			name: "body JSON number 极大", body: `{"retry_after": 5e9}`,
		},
		{
			// 前导零是故意的:JSON 数字不允许前导零 ⇒ json.Number 拒收这个字符串
			// ⇒ 它落到 strconv.Atoi 那条分支(不写前导零的话会被 json.Number 接管)。
			name: "body 数字字符串 溢出成负数", body: `{"retry_after": "09223372037"}`, needInt64: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.needInt64 && strconv.IntSize < 64 {
				t.Skip("32 位平台:Atoi 装不下这个秒数,走不到溢出分支")
			}
			h := http.Header{}
			if tc.header != "" {
				h.Set("Retry-After", tc.header)
			}
			got := retryAfter(h, []byte(tc.body))
			if got <= 0 {
				t.Fatalf("retryAfter=%v,必须 > 0(绝不许是负数 —— 负数等于「立刻重试」)", got)
			}
			if got > maxRetryAfter {
				t.Fatalf("retryAfter=%v,超过上限 %v", got, maxRetryAfter)
			}
			if got != maxRetryAfter {
				t.Fatalf("retryAfter=%v,想要 %v(钳到上限)", got, maxRetryAfter)
			}
		})
	}
}

// 钳制**只压上限**:正常的小时长必须**原样**返回 ——
// 不许被改大(120 秒不能变成 1 小时),也不许被改成 0。
func TestRetryAfter_NormalValueUnchanged(t *testing.T) {
	cases := []struct {
		name   string
		header string
		body   string
		want   time.Duration
	}{
		{name: "响应头 delta-seconds 120 秒", header: "120", want: 120 * time.Second},
		{name: "body JSON number 30 秒", body: `{"retry_after": 30}`, want: 30 * time.Second},
		{name: "body 数字字符串 120 秒", body: `{"retry_after": "120"}`, want: 120 * time.Second},
		{name: "body 时长串 90 秒", body: `{"clears_in": "1m30s"}`, want: 90 * time.Second},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := http.Header{}
			if tc.header != "" {
				h.Set("Retry-After", tc.header)
			}
			got := retryAfter(h, []byte(tc.body))
			if got != tc.want {
				t.Fatalf("retryAfter=%v,想要 %v(正常值必须原样返回)", got, tc.want)
			}
		})
	}
}

// 上限是**具名常量**,而且恰好卡在 1 小时:
//   - 常量本身必须是 1 小时且 > 0(不许是 0 或负数);
//   - 正好等于上限的值**原样**返回(不许被压到上限以下);
//   - 超过上限一秒的值被钳到上限。
func TestRetryAfter_UpperBoundIsConstant(t *testing.T) {
	if maxRetryAfter != time.Hour {
		t.Fatalf("maxRetryAfter=%v,想要 %v", maxRetryAfter, time.Hour)
	}
	if maxRetryAfter <= 0 {
		t.Fatalf("maxRetryAfter=%v,必须 > 0", maxRetryAfter)
	}

	h := http.Header{}
	h.Set("Retry-After", "3600")
	if got := retryAfter(h, nil); got != time.Hour {
		t.Fatalf("正好等于上限时 retryAfter=%v,想要 %v", got, time.Hour)
	}

	h2 := http.Header{}
	h2.Set("Retry-After", "3601")
	if got := retryAfter(h2, nil); got != maxRetryAfter {
		t.Fatalf("超过上限时 retryAfter=%v,想要 %v", got, maxRetryAfter)
	}

	if got := retryAfter(nil, []byte(`{"retry_after": 3601}`)); got != maxRetryAfter {
		t.Fatalf("body 超过上限时 retryAfter=%v,想要 %v", got, maxRetryAfter)
	}
}

// 下限语义**没被本卡改动**:HTTP-date 的时刻已经过去 ⇒ 仍然是 0
// (「现在就可以重试」),不是上限,也不是负数。
func TestRetryAfter_PastHTTPDateStillZero(t *testing.T) {
	past := time.Now().Add(-2 * time.Minute).UTC().Truncate(time.Second)
	h := http.Header{}
	h.Set("Retry-After", past.Format(http.TimeFormat))
	if got := retryAfter(h, nil); got != 0 {
		t.Fatalf("已过期的 HTTP-date:retryAfter=%v,想要 0", got)
	}
}
