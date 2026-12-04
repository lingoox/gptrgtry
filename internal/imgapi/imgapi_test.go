package imgapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient/bogdanfinn"
)

func testTemplate(t *testing.T) browserfp.Template {
	t.Helper()
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Fatal("模板库缺 id=1")
	}
	return *tpl
}

// newTestClient 起一个假服务器,把 baseURL 指过去。
func newTestClient(t *testing.T, handler http.Handler) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	tpl := testTemplate(t)
	c, err := New(Config{
		AccessToken: "test-access-token",
		Fingerprint: tpl,
		DeviceID:    "device-under-test",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.BaseURL = srv.URL
	// Err() 不在 httpclient.AuroraHttpClient 接口上 —— 只能拿具体类型调。
	tls := bogdanfinn.NewStdClient()
	if tls.Err() != nil {
		t.Fatalf("tls client: %v", tls.Err())
	}
	c.HTTP = tls
	return c, srv
}

func TestNew_RequiresTokenAndDeviceID(t *testing.T) {
	tpl := testTemplate(t)
	if _, err := New(Config{Fingerprint: tpl, DeviceID: "d"}); err == nil {
		t.Error("缺 AccessToken 应该报错")
	}
	if _, err := New(Config{AccessToken: "t", Fingerprint: tpl}); err == nil {
		t.Error("缺 DeviceID 应该报错")
	}
}

func TestNew_RequiresValidTemplate(t *testing.T) {
	if _, err := New(Config{AccessToken: "t", DeviceID: "d"}); err == nil {
		t.Error("缺 Fingerprint 模板应该报错")
	}
}

func TestNew_DefaultsUserAgentToTemplate(t *testing.T) {
	tpl := testTemplate(t)
	c, err := New(Config{AccessToken: "t", Fingerprint: tpl, DeviceID: "d"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.userAgent != tpl.UA {
		t.Errorf("UserAgent=%q,想要模板的 %q", c.userAgent, tpl.UA)
	}
}

// SessionID 留空时复用 DeviceID —— 头不能是空串。
func TestNew_SessionIDFallsBackToDeviceID(t *testing.T) {
	tpl := testTemplate(t)
	c, err := New(Config{AccessToken: "t", Fingerprint: tpl, DeviceID: "device-under-test"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.sessionID != "device-under-test" {
		t.Errorf("sessionID=%q,想要复用 device id", c.sessionID)
	}
}

// 请求头必须带模板的 UA / sec-ch-ua / oai-device-id / Authorization。
func TestRequestHeaders(t *testing.T) {
	tpl := testTemplate(t)
	c, err := New(Config{AccessToken: "test-access-token", Fingerprint: tpl, DeviceID: "device-under-test"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := c.headers("application/json")
	if h["Authorization"] != "Bearer test-access-token" {
		t.Errorf("Authorization=%q", h["Authorization"])
	}
	if h["User-Agent"] != tpl.UA {
		t.Errorf("User-Agent=%q,想要 %q", h["User-Agent"], tpl.UA)
	}
	if h["Oai-Device-Id"] != "device-under-test" {
		t.Errorf("Oai-Device-Id=%q", h["Oai-Device-Id"])
	}
	if h["Oai-Session-Id"] != "device-under-test" {
		t.Errorf("Oai-Session-Id=%q", h["Oai-Session-Id"])
	}
	if h["Oai-Client-Version"] != tpl.Profile.BuildID {
		t.Errorf("Oai-Client-Version=%q,想要 %q", h["Oai-Client-Version"], tpl.Profile.BuildID)
	}
	if !strings.Contains(h["Sec-Ch-Ua"], "148") {
		t.Errorf("Sec-Ch-Ua=%q,应该含 Chrome 主版本 148", h["Sec-Ch-Ua"])
	}
	if h["Origin"] != "https://chatgpt.com" {
		t.Errorf("Origin=%q", h["Origin"])
	}
	if h["Accept-Language"] != "en-US,en;q=0.9" {
		t.Errorf("Accept-Language=%q", h["Accept-Language"])
	}
	if h["Oai-Language"] != "en-US" {
		t.Errorf("Oai-Language=%q", h["Oai-Language"])
	}
}

// 每个客户端的请求头是独立的一份 —— 改一个不能影响另一个。
func TestHeaders_AreNotShared(t *testing.T) {
	tpl := testTemplate(t)
	c1, _ := New(Config{AccessToken: "t", Fingerprint: tpl, DeviceID: "d1"})
	c2, _ := New(Config{AccessToken: "t", Fingerprint: tpl, DeviceID: "d2"})
	h1 := c1.headers("application/json")
	h2 := c2.headers("application/json")
	if h1["Oai-Device-Id"] == h2["Oai-Device-Id"] {
		t.Error("两个客户端的头串了")
	}
	h1.Set("X-Test", "1")
	if _, ok := h2["X-Test"]; ok {
		t.Error("headers 复用了同一张 map")
	}
}

// 代理没生效必须报错,不能静默直连。
func TestNew_RejectsBadProxy(t *testing.T) {
	tpl := testTemplate(t)
	if _, err := New(Config{
		AccessToken: "t", Fingerprint: tpl, DeviceID: "d",
		Proxy: "://not-a-url",
	}); err == nil {
		t.Error("非法代理地址应该报错")
	}
}

// 上下文取消后不能继续发请求。
func TestPostJSON_RespectsContext(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("ctx 已取消,不该真的发请求")
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, err := c.postJSON(ctx, "/backend-api/conversation/init", c.headers("application/json"), map[string]any{}); err == nil {
		t.Error("ctx 取消后应该报错")
	}
}

// shrinkSSELimit 临时把 SSE 帧上限改小,用例结束后复原。
//
// ⚠️ **不许 t.Parallel()** —— 改的是包内变量,和别的用例并行就打架了。
func shrinkSSELimit(t *testing.T, n int64) {
	t.Helper()
	old := maxSSEFrameBytes
	maxSSEFrameBytes = n
	t.Cleanup(func() { maxSSEFrameBytes = old })
}

// shrinkResponseLimit 临时把响应体上限改小,用例结束后复原。
//
// ⚠️ **不许 t.Parallel()** —— 同上。
func shrinkResponseLimit(t *testing.T, n int64) {
	t.Helper()
	old := maxResponseBytes
	maxResponseBytes = n
	t.Cleanup(func() { maxResponseBytes = old })
}

// 响应体超过上限 ⇒ 必须**明确报错**,不许静默截断成一份「合法但错误」的 JSON。
func TestPostJSON_RejectsOversizedResponse(t *testing.T) {
	shrinkResponseLimit(t, 256)
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"pad":"` + strings.Repeat("p", 512) + `"}`))
	}))

	_, _, raw, err := c.postJSON(context.Background(), "/backend-api/f/conversation/prepare", c.headers("application/json"), map[string]any{})
	if err == nil {
		t.Fatal("超上限的响应体应该报错")
	}
	// ⚠️ 超限时**不许**把截断的内容交出去 ——
	// 截断点正好落在对象外面时,那会是一份「解析成功但内容是错的」JSON。
	if len(raw) != 0 {
		t.Errorf("超限时不该返回内容:%d 字节", len(raw))
	}
	// 「是不是超限了」是**结构事实** —— 用 errors.Is 认,
	// 不去错误文本里找字眼(那种断言容易恒真)。
	if !errors.Is(err, errResponseTooLarge) {
		t.Errorf("错误=%v,应该认得出是「响应体超上限」", err)
	}
}

// 响应体**刚好等于上限** ⇒ 不许报错。
//
// 为什么要有这条:必须能区分「刚好等于上限」与「超过上限」——
// 用 LimitReader(上限) 的话,超限的响应会被**静默截断**,
// 截断出来的内容可能还是一份能解析的 JSON ⇒ 更难查。
func TestPostJSON_AcceptsResponseAtLimit(t *testing.T) {
	const limit = 256
	shrinkResponseLimit(t, limit)
	body := strings.Repeat("x", limit)

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))

	_, _, raw, err := c.postJSON(context.Background(), "/backend-api/f/conversation/prepare", c.headers("application/json"), map[string]any{})
	if err != nil {
		t.Fatalf("刚好等于上限不该报错:%v", err)
	}
	if len(raw) != limit {
		t.Errorf("拿到 %d 字节,想要 %d", len(raw), limit)
	}
}

// getJSON 的响应体超上限 ⇒ 同样必须明确报错。
func TestGetJSON_RejectsOversizedResponse(t *testing.T) {
	shrinkResponseLimit(t, 256)
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"pad":"` + strings.Repeat("p", 512) + `"}`))
	}))

	_, _, raw, err := c.getJSON(context.Background(), "/backend-api/files/file_x/download", c.headers("application/json"))
	if err == nil {
		t.Fatal("超上限的响应体应该报错")
	}
	if len(raw) != 0 {
		t.Errorf("超限时不该返回内容:%d 字节", len(raw))
	}
	if !errors.Is(err, errResponseTooLarge) {
		t.Errorf("错误=%v,应该认得出是「响应体超上限」", err)
	}
}

// 响应体超过上限时,**状态码分类必须留着**。
//
// 为什么这是硬要求:丢了分类 ⇒ errmap 的 errors.As 认不出 *imgapi.Error
// ⇒ 429 被判成 transient ⇒ **限流账号不被冷却,直接换号再打**
// (同一个号可能立刻被重新拉起来)—— 这正是 errors.go 里写着的
// 「最坏误判」。
//
// ⚠️ 上限是包内变量 ⇒ 这里临时改小并复原,**不许**真造 8MB 响应。
func TestPostJSON_OversizedResponseKeepsClassification(t *testing.T) {
	shrinkResponseLimit(t, 256)
	const marker = "BODY-CONTENT-MUST-NOT-LEAK"

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"` + marker + `","pad":"` + strings.Repeat("p", 512) + `"}`))
	}))

	_, _, raw, err := c.postJSON(context.Background(), "/backend-api/f/conversation/prepare", c.headers("application/json"), map[string]any{})
	if err == nil {
		t.Fatal("超上限的响应体应该报错")
	}
	if len(raw) != 0 {
		t.Errorf("超限时不该返回内容:%d 字节", len(raw))
	}
	// ⚠️ 「超限」这个事实要留在错误链里(既有用例靠 errors.Is 认它)。
	if !errors.Is(err, errResponseTooLarge) {
		t.Errorf("错误=%v,应该认得出是「响应体超上限」", err)
	}
	// ⚠️ **分类必须留着** —— 用包内既有的判定方式。
	if !isKind(err, ErrRateLimited) {
		t.Errorf("判成了 %v,想要限流(丢了分类 ⇒ 限流账号不被冷却)", err)
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误链里没有 *imgapi.Error:%v", err)
	}
	if e.Status != http.StatusTooManyRequests {
		t.Errorf("Status=%d,想要 429", e.Status)
	}
	// ⚠️ 冷却时长从**响应头**取到了 —— 账号池靠它决定这个号凉多久。
	if e.RetryAfter != 120*time.Second {
		t.Errorf("RetryAfter=%v,想要 120s", e.RetryAfter)
	}
	// ⚠️ 响应体内容**不许**进错误文本(它可能带凭据)⇒ 只报字节数。
	if strings.Contains(err.Error(), marker) {
		t.Errorf("错误文本里带出了响应体内容:%s", err.Error())
	}
}

// getJSON 的超限分支同样必须保住状态码分类(与 postJSON 同一个形状)。
func TestGetJSON_OversizedResponseKeepsClassification(t *testing.T) {
	shrinkResponseLimit(t, 256)
	const marker = "BODY-CONTENT-MUST-NOT-LEAK"

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"detail":"` + marker + `","pad":"` + strings.Repeat("p", 512) + `"}`))
	}))

	_, _, raw, err := c.getJSON(context.Background(), "/backend-api/files/file_x/download", c.headers("application/json"))
	if err == nil {
		t.Fatal("超上限的响应体应该报错")
	}
	if len(raw) != 0 {
		t.Errorf("超限时不该返回内容:%d 字节", len(raw))
	}
	if !errors.Is(err, errResponseTooLarge) {
		t.Errorf("错误=%v,应该认得出是「响应体超上限」", err)
	}
	if !isKind(err, ErrRateLimited) {
		t.Errorf("判成了 %v,想要限流(丢了分类 ⇒ 限流账号不被冷却)", err)
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误链里没有 *imgapi.Error:%v", err)
	}
	if e.Status != http.StatusTooManyRequests {
		t.Errorf("Status=%d,想要 429", e.Status)
	}
	if e.RetryAfter != 90*time.Second {
		t.Errorf("RetryAfter=%v,想要 90s", e.RetryAfter)
	}
	if strings.Contains(err.Error(), marker) {
		t.Errorf("错误文本里带出了响应体内容:%s", err.Error())
	}
}

// 模板语言为空必须报错 ——
// acceptLanguage("") 会给出空的 Accept-Language 头,
// 一个自称 en-US 的模板配上空语言头是自相矛盾的。
func TestNew_RequiresLanguage(t *testing.T) {
	tpl := testTemplate(t)
	tpl.Profile.Language = "   "
	_, err := New(Config{AccessToken: "test-access-token", Fingerprint: tpl, DeviceID: "device-under-test"})
	if err == nil {
		t.Fatal("Profile.Language 为空应该报错")
	}
	// 错误文本里不能回显凭据,也不该把整个模板倒出来。
	if strings.Contains(err.Error(), "test-access-token") || strings.Contains(err.Error(), "device-under-test") {
		t.Fatalf("错误文本回显了凭据:%q", err.Error())
	}
	if strings.Contains(err.Error(), tpl.UA) {
		t.Fatalf("错误文本回显了整个模板:%q", err.Error())
	}
}
