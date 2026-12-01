package imgapi

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestQuota_ParsesImageGenLimit(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/conversation/init" {
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
  "default_model_slug": "auto",
  "limits_progress": [
    {"feature_name": "deep_research", "remaining": 5, "reset_after": "2026-12-31T05:42:33.504535+00:00"},
    {"feature_name": "image_gen", "remaining": 5, "reset_after": "2026-12-02T05:42:33.504559+00:00"}
  ]
}`))
	}))

	q, err := c.Quota(context.Background())
	if err != nil {
		t.Fatalf("Quota: %v", err)
	}
	if !q.HasLimit {
		t.Error("HasLimit 应该是 true")
	}
	if q.Remaining != 5 {
		t.Errorf("Remaining=%d,想要 5", q.Remaining)
	}
	// fixture 里写的是 "2026-12-02T05:42:33.504559+00:00",
	// 所以 want 要带上小数部分(.504559 秒 = 504559000 纳秒)——
	// 之前这里写成整秒,是断言把 fixture 自己带的小数丢了。
	want := time.Date(2026, 12, 2, 5, 42, 33, 504559000, time.UTC)
	if !q.ResetAt.Equal(want) {
		t.Errorf("ResetAt=%v,想要 %v", q.ResetAt, want)
	}
}

func TestQuota_NoImageGenLimit(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"limits_progress":[{"feature_name":"reason","remaining":20}]}`))
	}))
	q, err := c.Quota(context.Background())
	if err != nil {
		t.Fatalf("Quota: %v", err)
	}
	if q.HasLimit {
		t.Error("没有 image_gen 项时 HasLimit 应该是 false")
	}
}

func TestQuota_HTTPError(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"unauthorized"}`))
	}))
	_, err := c.Quota(context.Background())
	if err == nil {
		t.Fatal("401 应该报错")
	}
	if !isKind(err, ErrUnauthorized) {
		t.Errorf("错误类型不对:%v", err)
	}
}
