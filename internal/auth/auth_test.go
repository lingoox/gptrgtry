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
	"sync/atomic"
	"testing"

	"gptrgtry/internal/browserfp"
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

// TestNewClient_DefaultUserAgentIsFixed 默认 UA 必须是 auth 域自己的
// Chrome146UserAgent(与抓包 §2.3/§3 的浏览器版本、也与 TLS 指纹同版本),
// 不能是 chatgpt.com 那条路的 util.FixedUserAgent(Chrome/148),更不能是
// browserfp 的随机 UA 池里的某个值。
func TestNewClient_DefaultUserAgentIsFixed(t *testing.T) {
	c, err := NewClient(Config{DeviceID: "device-1"})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	if c.Cfg.UserAgent != Chrome146UserAgent {
		t.Fatalf("default user agent = %q, want %q", c.Cfg.UserAgent, Chrome146UserAgent)
	}
	if c.Sentinel.Cfg.UserAgent != Chrome146UserAgent {
		t.Fatalf("sentinel user agent = %q, want %q", c.Sentinel.Cfg.UserAgent, Chrome146UserAgent)
	}
	if !strings.Contains(c.Cfg.UserAgent, "Chrome/146.") {
		t.Fatalf("default user agent = %q, want a Chrome/146 UA", c.Cfg.UserAgent)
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

// TestPostJSON_SentinelHeaderErrorHasEndpointContext sentinel 头拿不到时,
// 错误信息必须带上是哪个端点 —— 否则一屏报错里只有一个 sentinel 的错,
// 根本看不出是哪一步挂的。
func TestPostJSON_SentinelHeaderErrorHasEndpointContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, `{"error":"sentinel is down"}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	// sentinel/req 指向同一个假服务器,它对所有路径都回 500。
	_, err := c.Continue("user@example.com")
	if err == nil {
		t.Fatal("Continue() error = nil, want the sentinel header error")
	}
	if !strings.Contains(err.Error(), "/api/accounts/authorize/continue") {
		t.Fatalf("error = %v, want it to mention the endpoint", err)
	}
	if !strings.Contains(err.Error(), "sentinel headers") {
		t.Fatalf("error = %v, want it to mention the sentinel headers", err)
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

// sentinelFlowFromHeader 从 openai-sentinel-token 头里解析出 flow。
//
// 注意:sentinel token 是**请求头**,不在 body 里(抓包报告 §2.4)。
func sentinelFlowFromHeader(t *testing.T, r *http.Request) string {
	t.Helper()
	raw := r.Header.Get("openai-sentinel-token")
	if raw == "" {
		return ""
	}
	var h map[string]any
	if err := json.Unmarshal([]byte(raw), &h); err != nil {
		t.Fatalf("parse sentinel token header %q: %v", raw, err)
	}
	flow, _ := h["flow"].(string)
	return flow
}

// TestClient_ContinueRequestShape 验证 authorize/continue 的 URL/body/头。
func TestClient_ContinueRequestShape(t *testing.T) {
	var mu sync.Mutex
	var gotPath, gotBody, gotAuthPage, gotFlow string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/backend-api/sentinel/req") {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotPath = r.URL.Path
		gotAuthPage = r.Header.Get("openai-auth-page")
		gotBody = string(raw)
		gotFlow = sentinelFlowFromHeader(t, r)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.X","method":"GET","page":{"type":"email_otp_verification","payload":{"email_verification_mode":"passwordless_signup"}}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE1"
	resp, err := c.Continue("user@example.com")
	if err != nil {
		t.Fatalf("Continue() error = %v", err)
	}

	mu.Lock()
	path, body, authPage, flow := gotPath, gotBody, gotAuthPage, gotFlow
	mu.Unlock()

	if path != "/api/accounts/authorize/continue" {
		t.Fatalf("path = %q", path)
	}
	if authPage != "PAGE1" {
		t.Fatalf("openai-auth-page = %q", authPage)
	}
	if flow != "authorize_continue" {
		t.Fatalf("flow = %q", flow)
	}
	if !strings.Contains(body, `"kind":"email"`) || !strings.Contains(body, `"value":"user@example.com"`) {
		t.Fatalf("body wrong: %q", body)
	}
	if resp.PageType() != "email_otp_verification" {
		t.Fatalf("page type = %q", resp.PageType())
	}
	if resp.PayloadString("email_verification_mode") != "passwordless_signup" {
		t.Fatalf("payload wrong: %#v", resp.Page.Payload)
	}
	if resp.Code() != "ac.1.X" {
		t.Fatalf("code = %q", resp.Code())
	}
}

// TestClient_VerifyPasswordRequestShape 验证 password/verify 的 body 与 flow。
func TestClient_VerifyPasswordRequestShape(t *testing.T) {
	var mu sync.Mutex
	var gotBody, gotFlow string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/backend-api/sentinel/req") {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotBody = string(raw)
		gotFlow = sentinelFlowFromHeader(t, r)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.Y","method":"GET","page":{"type":"external_url"}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE2"
	resp, err := c.VerifyPassword("secret-pass")
	if err != nil {
		t.Fatalf("VerifyPassword() error = %v", err)
	}

	mu.Lock()
	body, flow := gotBody, gotFlow
	mu.Unlock()

	if body != `{"password":"secret-pass"}` {
		t.Fatalf("body = %q", body)
	}
	if flow != "password_verify" {
		t.Fatalf("flow = %q", flow)
	}
	if resp.Code() != "ac.1.Y" {
		t.Fatalf("code = %q", resp.Code())
	}
}

// TestClient_ResendOTPSendsNoSentinelHeader resend 不带任何 sentinel 头。
func TestClient_ResendOTPSendsNoSentinelHeader(t *testing.T) {
	var mu sync.Mutex
	var gotPath, gotSentinel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath = r.URL.Path
		gotSentinel = r.Header.Get("openai-sentinel-token")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"success":true}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE3"
	if err := c.ResendOTP(); err != nil {
		t.Fatalf("ResendOTP() error = %v", err)
	}

	mu.Lock()
	path, sentinel := gotPath, gotSentinel
	mu.Unlock()

	if path != "/api/accounts/email-otp/resend" {
		t.Fatalf("path = %q", path)
	}
	if sentinel != "" {
		t.Fatalf("resend must not carry sentinel header, got %q", sentinel)
	}
}

// TestClient_ExchangeTokenSameOrigin oauth/token 必须同源且带 PKCE。
func TestClient_ExchangeTokenSameOrigin(t *testing.T) {
	var mu sync.Mutex
	var gotBody, gotOrigin string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotOrigin = r.Header.Get("Origin")
		gotBody = string(raw)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"access_token":"AT","refresh_token":"RT","id_token":"IT","expires_in":3600}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	tok, err := c.ExchangeToken("ac.1.Z")
	if err != nil {
		t.Fatalf("ExchangeToken() error = %v", err)
	}
	if tok.AccessToken != "AT" {
		t.Fatalf("access token = %q", tok.AccessToken)
	}

	mu.Lock()
	origin, body := gotOrigin, gotBody
	mu.Unlock()

	if origin != "https://auth.openai.com" {
		t.Fatalf("origin = %q, want https://auth.openai.com", origin)
	}
	for _, want := range []string{`"client_id":"app_2SKx67EdpoN0G6j64rFvigXD"`, `"grant_type":"authorization_code"`, `"code":"ac.1.Z"`, `"code_verifier"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %s: %q", want, body)
		}
	}
}

// TestClient_TrackAuthPage continue_url 里的 auth_page 必须更新到 Client.AuthPage。
// 后续每一步的 openai-auth-page 头都取自这个字段,这里静默失效会拖垮整条流程。
func TestClient_TrackAuthPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/backend-api/sentinel/req") {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"continue_url":"https://auth.openai.com/email-verification?auth_page=NEXTPAGE","method":"GET","page":{"type":"email_otp_verification"}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE1"
	if _, err := c.Continue("user@example.com"); err != nil {
		t.Fatalf("Continue() error = %v", err)
	}
	if c.AuthPage != "NEXTPAGE" {
		t.Fatalf("auth page = %q, want NEXTPAGE", c.AuthPage)
	}
}

// TestClient_SessionDump 取会话信息:路径必须是 client_auth_session_dump,
// 且要从响应里解出 session id。
func TestClient_SessionDump(t *testing.T) {
	var mu sync.Mutex
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath = r.URL.Path
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"client_auth_session":{"auth_session_logging_id":"server_log_id","country_code_hint":"US","destination_app_name":"OpenAI Platform","openai_client_id":"app_2SKx67EdpoN0G6j64rFvigXD","requested_oauth_scopes":["email","offline_access","openid","profile"],"session_id":"authsess_bh_abc"},"session_id":"authsess_bh_abc"}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	dump, err := c.SessionDump()
	if err != nil {
		t.Fatalf("SessionDump() error = %v", err)
	}

	mu.Lock()
	path := gotPath
	mu.Unlock()

	if path != "/api/accounts/client_auth_session_dump" {
		t.Fatalf("path = %q", path)
	}
	if dump.SessionID != "authsess_bh_abc" {
		t.Fatalf("session id = %q", dump.SessionID)
	}
	if dump.CountryCodeHint != "US" {
		t.Fatalf("country hint = %q", dump.CountryCodeHint)
	}
}

// TestClient_AuthorizeRetriesWithoutAuthPage 服务端偶尔返回一个**不带** auth_page
// 的 302(2026-12-01 实测两次)。客户端必须重试:第二次就正常,不该因为一次
// 偶发就把整个注册/登录流程判死。
func TestClient_AuthorizeRetriesWithoutAuthPage(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Location", "/log-in-or-create-account")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.Header().Set("Location", "/log-in-or-create-account?auth_page=RETRY_OK")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	page, err := c.Authorize()
	if err != nil {
		t.Fatalf("Authorize() error = %v", err)
	}
	if page != "RETRY_OK" {
		t.Fatalf("auth page = %q, want RETRY_OK", page)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("authorize calls = %d, want 2", got)
	}
	if c.AuthPage != "RETRY_OK" {
		t.Fatalf("client auth page = %q, want RETRY_OK", c.AuthPage)
	}
}

// TestClient_AuthorizeGivesUpAfterAttempts 一直拿不到 auth_page 时才报错,
// 并且错误里带上最后一次的 Location —— 排查时要看得见服务端到底回了什么。
func TestClient_AuthorizeGivesUpAfterAttempts(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Location", "/log-in-or-create-account")
		w.WriteHeader(http.StatusFound)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.Authorize()
	if err == nil {
		t.Fatal("Authorize() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "auth_page") {
		t.Fatalf("error = %v, want it to mention auth_page", err)
	}
	if got := calls.Load(); got != int32(authorizeAttempts) {
		t.Fatalf("authorize calls = %d, want %d", got, authorizeAttempts)
	}
}
