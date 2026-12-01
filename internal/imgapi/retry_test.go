package imgapi

import (
	"context"
	"errors"
	"net/http"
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
