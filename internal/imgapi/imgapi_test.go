package imgapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
