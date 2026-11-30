package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/util"
)

// newTestClient 造一个指向假服务器的 auth.Client。
func newTestClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	c, err := NewClient(Config{
		Email:      "user@example.com",
		Proxy:      "",
		UserAgent:  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/146.0.0.0 Safari/537.36",
		Language:   "zh-CN",
		Languages:  "zh-CN,zh",
		Timezone:   "Asia/Shanghai",
		SentinelSV: "20260810913b",
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	c.BaseURL = srv.URL
	c.PlatformURL = srv.URL
	c.Sentinel.ReqURL = srv.URL + "/backend-api/sentinel/req"
	return c
}

// TestClient_AuthorizeReadsAuthPage 302 的 Location 里带 auth_page,
// 必须不跟随重定向才能拿到。
func TestClient_AuthorizeReadsAuthPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/accounts/authorize" {
			w.Header().Set("Location", "/log-in-or-create-account?auth_page=ABC123")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	page, err := c.Authorize()
	if err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
	if page != "ABC123" {
		t.Fatalf("auth page = %q, want ABC123", page)
	}
}

// TestClient_StepHeaders 三件套头 + 每步换新的 invocation id。
func TestClient_StepHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE1"

	h1, err := c.stepHeaders("authorize_continue")
	if err != nil {
		t.Fatalf("stepHeaders() error = %v", err)
	}
	if h1["openai-auth-page"] != "PAGE1" {
		t.Fatalf("openai-auth-page = %q", h1["openai-auth-page"])
	}
	if !strings.Contains(h1["openai-sentinel-token"], `"flow":"authorize_continue"`) {
		t.Fatalf("sentinel token header wrong: %q", h1["openai-sentinel-token"])
	}
	if _, ok := h1["openai-sentinel-so-token"]; ok {
		t.Fatal("so header must be absent when sentinel response has no so challenge")
	}
	if h1["x-access-flow-invocation-id"] == "" {
		t.Fatal("missing x-access-flow-invocation-id")
	}

	h2, err := c.stepHeaders("authorize_continue")
	if err != nil {
		t.Fatalf("stepHeaders() error = %v", err)
	}
	if h1["x-access-flow-invocation-id"] == h2["x-access-flow-invocation-id"] {
		t.Fatal("x-access-flow-invocation-id must change per step")
	}
	if h1["x-openai-document-navigation-id"] != h2["x-openai-document-navigation-id"] {
		t.Fatal("x-openai-document-navigation-id must stay stable per page load")
	}
}

// TestStepResponse_Code 从 continue_url 里取 code=ac.1.… 。
func TestStepResponse_Code(t *testing.T) {
	r := &StepResponse{ContinueURL: "https://platform.openai.com/auth/callback?code=ac.1.AABn5VAtns_xyz&scope=openid&state=st"}
	if got := r.Code(); got != "ac.1.AABn5VAtns_xyz" {
		t.Fatalf("Code() = %q", got)
	}
	empty := &StepResponse{}
	if got := empty.Code(); got != "" {
		t.Fatalf("Code() on empty = %q, want empty", got)
	}
}

// TestParseTokenResponse 解析 oauth/token 的响应。
func TestParseTokenResponse(t *testing.T) {
	raw := []byte(`{"access_token":"AT","refresh_token":"RT","id_token":"IT","expires_in":3600}`)
	tok, err := parseTokenResponse(raw)
	if err != nil {
		t.Fatalf("parseTokenResponse() error = %v", err)
	}
	if tok.AccessToken != "AT" || tok.RefreshToken != "RT" || tok.IDToken != "IT" || tok.ExpiresIn != 3600 {
		t.Fatalf("token response wrong: %#v", tok)
	}
}

// decodeFingerprint 从 requirements token (gAAAAAC<base64>~S) 里解出 25 字段指纹。
func decodeFingerprint(t *testing.T, requirements string) []any {
	t.Helper()
	if !strings.HasPrefix(requirements, "gAAAAAC") || !strings.HasSuffix(requirements, "~S") {
		t.Fatalf("requirements token has wrong shape: %.30q", requirements)
	}
	body := strings.TrimSuffix(strings.TrimPrefix(requirements, "gAAAAAC"), "~S")
	raw, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("decode fingerprint: %v", err)
	}
	var fp []any
	if err := json.Unmarshal(raw, &fp); err != nil {
		t.Fatalf("parse fingerprint: %v", err)
	}
	if len(fp) != 25 {
		t.Fatalf("fingerprint length = %d, want 25", len(fp))
	}
	return fp
}

// TestClient_DoesNotFreezeFingerprintDimensions 指纹维度(屏幕尺寸/并发数)不能
// 在构造时被定格:它们必须留 0,让 internal/sentinel 在 Prepare 时从活的全局
// 画像取,否则指纹会与 turnstile/so 的 window mock 描述两个不同的浏览器。
func TestClient_DoesNotFreezeFingerprintDimensions(t *testing.T) {
	c, err := NewClient(Config{DeviceID: "device-1"})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if c.Sentinel.Cfg.ScreenWidth != 0 || c.Sentinel.Cfg.ScreenHeight != 0 ||
		c.Sentinel.Cfg.HardwareConcurrency != 0 {
		t.Fatalf("sentinel config froze fingerprint dimensions: %+v", c.Sentinel.Cfg)
	}
}

// TestNewClient_DoesNotRegenerateBrowserProfile NewClient 不能重建全局 browser
// 画像:browserfp.Init() 会重新随机生成画像,重建会让刚建好的 sentinel 客户端
// 与随后的 turnstile/so window mock 指向两个不同的浏览器。
func TestNewClient_DoesNotRegenerateBrowserProfile(t *testing.T) {
	browserfp.Init()
	before := browserfp.Get()

	if _, err := NewClient(Config{DeviceID: "device-1"}); err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if after := browserfp.Get(); after != before {
		t.Fatalf("browser profile was regenerated by NewClient: %p -> %p", before, after)
	}
}

// TestClient_UserAgentIsConsistent HTTP 请求的 user-agent 头与指纹 [4] 必须是
// 同一个字符串,否则同一次请求的两处自相矛盾。
func TestClient_UserAgentIsConsistent(t *testing.T) {
	var mu sync.Mutex
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotUA = r.UserAgent()
		mu.Unlock()
		if r.URL.Path == "/api/accounts/authorize" {
			w.Header().Set("Location", "/log-in-or-create-account?auth_page=ABC123")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if _, err := c.Authorize(); err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}

	mu.Lock()
	ua := gotUA
	mu.Unlock()
	if ua != c.Cfg.UserAgent {
		t.Fatalf("request user-agent = %q, want %q", ua, c.Cfg.UserAgent)
	}

	tokens, err := c.Sentinel.Prepare(context.Background(), FlowAuthorizeContinue, c.PageOpen)
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	fp := decodeFingerprint(t, tokens.Requirements)
	if fp[4] != c.Cfg.UserAgent {
		t.Fatalf("fingerprint [4] = %v, want %q", fp[4], c.Cfg.UserAgent)
	}
}

// TestNewClient_DefaultUserAgentIsFixed 默认 UA 必须是 util.FixedUserAgent,
// 不能是 browserfp 的随机 UA 池里的某个值。
func TestNewClient_DefaultUserAgentIsFixed(t *testing.T) {
	c, err := NewClient(Config{DeviceID: "device-1"})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if c.Cfg.UserAgent != util.FixedUserAgent {
		t.Fatalf("default user agent = %q, want %q", c.Cfg.UserAgent, util.FixedUserAgent)
	}
	if c.Sentinel.Cfg.UserAgent != util.FixedUserAgent {
		t.Fatalf("sentinel user agent = %q, want %q", c.Sentinel.Cfg.UserAgent, util.FixedUserAgent)
	}
}

// TestNewClient_DefaultLanguage 语言默认值取自抓包:zh-CN / zh-CN,zh。
func TestNewClient_DefaultLanguage(t *testing.T) {
	c, err := NewClient(Config{DeviceID: "device-1"})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if c.Cfg.Language != "zh-CN" || c.Cfg.Languages != "zh-CN,zh" {
		t.Fatalf("language defaults = %q / %q, want zh-CN / zh-CN,zh", c.Cfg.Language, c.Cfg.Languages)
	}
	if c.Sentinel.Cfg.Language != "zh-CN" || c.Sentinel.Cfg.Languages != "zh-CN,zh" {
		t.Fatalf("sentinel language defaults = %q / %q", c.Sentinel.Cfg.Language, c.Sentinel.Cfg.Languages)
	}
}

// TestClient_StepHeadersFlowIsPassedToSentinel stepHeaders 传给 sentinel 的 flow
// 必须原样出现在 openai-sentinel-token 头里(抓包实测每个端点的 flow 不同)。
func TestClient_StepHeadersFlowIsPassedToSentinel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	h, err := c.stepHeaders(FlowPasswordVerify)
	if err != nil {
		t.Fatalf("stepHeaders() error = %v", err)
	}
	if !strings.Contains(h["openai-sentinel-token"], `"flow":"`+FlowPasswordVerify+`"`) {
		t.Fatalf("sentinel token header wrong: %q", h["openai-sentinel-token"])
	}
}
