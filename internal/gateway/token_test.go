package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/token"
)

// newTokenService 造一个令牌服务(内存存储 + 固定时钟)。
func newTokenService(t *testing.T) *token.Service {
	t.Helper()
	svc, err := token.NewService(token.NewMemoryStore(), func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("造令牌服务: %v", err)
	}
	return svc
}

// newAuthServer 造一个「要令牌」的网关。
func newAuthServer(t *testing.T, svc *token.Service, opts ServerOptions) *Server {
	t.Helper()
	auth, err := NewTokenAuthenticator(svc)
	if err != nil {
		t.Fatalf("造鉴权器: %v", err)
	}
	opts.Authenticator = auth
	client := &fakeImageClient{result: &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1, 2, 3}}}}}
	p := &fakePool{account: pool.Account{ID: 7}}
	opts.Now = func() time.Time { return fixedNow }
	s, err := NewServer(p, okFactory(client), opts)
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	return s
}

// postAuth 发一次带 Authorization 头的 POST。
func postAuth(t *testing.T, s *Server, header string, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(body))
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

// makeToken 造一个令牌,返回 (令牌, 明文 secret)。
func makeToken(t *testing.T, svc *token.Service, name string) (token.Token, string) {
	t.Helper()
	tok, secret, err := svc.Create(t.Context(), name)
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	return tok, secret
}

// TestAuthValidToken —— T45.13:带对令牌的请求照常生图。
func TestAuthValidToken(t *testing.T) {
	svc := newTokenService(t)
	_, secret := makeToken(t, svc, "给测试用")
	s := newAuthServer(t, svc, ServerOptions{})

	rec := postAuth(t, s, "Bearer "+secret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
}

// TestAuthSchemeIsCaseInsensitive —— T45.14:scheme 大小写不敏感(RFC 7235)。
func TestAuthSchemeIsCaseInsensitive(t *testing.T) {
	svc := newTokenService(t)
	_, secret := makeToken(t, svc, "给测试用")
	s := newAuthServer(t, svc, ServerOptions{})

	for _, scheme := range []string{"Bearer", "bearer", "BEARER", "BeArEr"} {
		rec := postAuth(t, s, scheme+" "+secret, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("scheme = %q 时状态码 = %d,想要 200", scheme, rec.Code)
		}
	}
}

// TestAuthRejects —— T45.15:各种不对的令牌一律 401。
func TestAuthRejects(t *testing.T) {
	svc := newTokenService(t)
	revoked, revokedSecret := makeToken(t, svc, "要吊销的")
	if err := svc.Revoke(t.Context(), revoked.ID); err != nil {
		t.Fatalf("吊销令牌: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{})

	cases := []struct {
		name   string
		header string
	}{
		{"没有 Authorization 头", ""},
		{"不是 bearer", "Basic dXNlcjpwYXNz"},
		{"bearer 后面是空的", "Bearer "},
		{"只有 bearer 这个词", "Bearer"},
		{"未知 secret", "Bearer tok_not_a_real_secret"},
		{"已吊销的令牌", "Bearer " + revokedSecret},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := postAuth(t, s, c.header, `{"prompt":"一只猫"}`)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("状态码 = %d,想要 401;正文: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

// TestAuthErrorBodyLeaksNothing —— T45.16:401 正文**不含** secret / 哈希 / id。
func TestAuthErrorBodyLeaksNothing(t *testing.T) {
	svc := newTokenService(t)
	tok, secret := makeToken(t, svc, "给测试用")
	s := newAuthServer(t, svc, ServerOptions{})

	rec := postAuth(t, s, "Bearer "+secret+"x", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d,想要 401", rec.Code)
	}
	body := rec.Body.String()
	for _, secretish := range []string{secret, tok.SecretHash, tok.ID} {
		if strings.Contains(body, secretish) {
			t.Fatalf("401 正文里含敏感内容 %q: %s", secretish, body)
		}
	}
	var resp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解响应体: %v", err)
	}
	if resp.Error.Type != kindInvalidAPIKey || resp.Error.Code != codeInvalidAPIKey {
		t.Fatalf("type/code = %q/%q,想要 %q/%q", resp.Error.Type, resp.Error.Code, kindInvalidAPIKey, codeInvalidAPIKey)
	}
}

// TestAuthOptional —— T45.17:不装鉴权器 ⇒ 行为与本卡之前完全一致。
func TestAuthOptional(t *testing.T) {
	client := &fakeImageClient{result: &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1, 2, 3}}}}}
	p := &fakePool{account: pool.Account{ID: 7}}
	s, err := NewServer(p, okFactory(client), ServerOptions{Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
}

// TestAuthBeforeWhitelist —— T45.18:令牌不对 ⇒ **401**(不是 403)。
//
// ⚠️ **鉴权在白名单之前** —— 先认「你是谁」,再判「你能不能来」。
func TestAuthBeforeWhitelist(t *testing.T) {
	svc := newTokenService(t)
	// 白名单里只有这个 IP,而请求用的是别的 IP。
	wl, err := NewWhitelist([]string{"192.0.2.1"}, WhitelistOptions{})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{Whitelist: wl})

	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`))
	req.RemoteAddr = "198.51.100.9:1234"
	req.Header.Set("Authorization", "Bearer 不是真令牌")
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d,想要 401;正文: %s", rec.Code, rec.Body.String())
	}
}

// TestWhitelistByToken —— T45.19:白名单按令牌 id 判定。
func TestWhitelistByToken(t *testing.T) {
	svc := newTokenService(t)
	allowed, allowedSecret := makeToken(t, svc, "在名单里")
	_, otherSecret := makeToken(t, svc, "不在名单里")

	wl, err := NewWhitelist([]string{allowed.ID}, WhitelistOptions{Key: TokenWhitelistKey})
	if err != nil {
		t.Fatalf("造白名单: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{Whitelist: wl})

	rec := postAuth(t, s, "Bearer "+allowedSecret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("名单内的令牌状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	rec = postAuth(t, s, "Bearer "+otherSecret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("名单外的令牌状态码 = %d,想要 403;正文: %s", rec.Code, rec.Body.String())
	}
}

// TestRateLimitPerToken —— T45.20:限流按令牌分桶。
func TestRateLimitPerToken(t *testing.T) {
	svc := newTokenService(t)
	_, aSecret := makeToken(t, svc, "甲")
	_, bSecret := makeToken(t, svc, "乙")

	lim, err := NewLimiter(LimiterConfig{
		PerKeyRate:  1,
		PerKeyBurst: MaxImages,
		GlobalRate:  100,
		GlobalBurst: 100,
	}, func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{
		Limiter:      lim,
		RateLimitKey: TokenRateLimitKey,
	})

	// 甲用光自己的桶。
	for i := 0; i < MaxImages; i++ {
		rec := postAuth(t, s, "Bearer "+aSecret, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("甲的第 %d 次请求状态码 = %d,想要 200", i+1, rec.Code)
		}
	}
	rec := postAuth(t, s, "Bearer "+aSecret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("甲超额后的状态码 = %d,想要 429", rec.Code)
	}
	// ⚠️ **乙有自己的桶** —— 甲超额不影响乙。
	rec = postAuth(t, s, "Bearer "+bSecret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("乙的状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
}

// TestAuthFailureDoesNotConsumeLimiter —— T45.21:401 的请求**不消耗限流令牌**。
func TestAuthFailureDoesNotConsumeLimiter(t *testing.T) {
	svc := newTokenService(t)
	lim, err := NewLimiter(LimiterConfig{}, func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	s := newAuthServer(t, svc, ServerOptions{
		Limiter:      lim,
		RateLimitKey: TokenRateLimitKey,
	})

	rec := postAuth(t, s, "Bearer 不是真令牌", `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("状态码 = %d,想要 401", rec.Code)
	}
	// ⚠️ **一个桶都不该被建出来** —— 401 发生在限流之前。
	if len(lim.buckets) != 0 {
		t.Fatalf("401 的请求建了 %d 个桶,想要 0 个", len(lim.buckets))
	}
}

// TestBearerSecret —— T45.22:BearerSecret 的边界。
func TestBearerSecret(t *testing.T) {
	cases := []struct {
		header string
		want   string
		ok     bool
	}{
		{"Bearer abc", "abc", true},
		{"bearer abc", "abc", true},
		{"BEARER abc", "abc", true},
		{"Bearer   abc  ", "abc", true},
		{"Bearer", "", false},
		{"Bearer ", "", false},
		{"", "", false},
		{"Basic abc", "", false},
		{"BearerX abc", "", false},
		{"abc", "", false},
	}
	for _, c := range cases {
		got, ok := BearerSecret(c.header)
		if ok != c.ok || got != c.want {
			t.Fatalf("BearerSecret(%q) = (%q, %v),想要 (%q, %v)", c.header, got, ok, c.want, c.ok)
		}
	}
}

// ctxClient 是会**记住 context** 的假生图客户端 —— 用来验「下游拿到的 ctx 里有没有令牌」。
type ctxClient struct {
	gotCtx context.Context
}

// Generate 实现 ImageClient。
func (c *ctxClient) Generate(ctx context.Context, opts imgapi.GenerateOptions) (*imgapi.Result, error) {
	c.gotCtx = ctx
	return &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1, 2, 3}}}}, nil
}

// TestTokenReachesDownstreamContext —— T45.32:鉴权后的令牌必须**一路传到下游**拿到的 context 里。
//
// ⚠️ **为什么钉这条** —— 方案 §七 把 `gateway.TokenFromContext(ctx)` 定成 P4-6（用量落库）的
// **取数口子** ⇒ 那个 ctx 就是 `generateAll(ctx, req)` 收到的那个
// ⇒ 如果 `ctx := r.Context()` 在**鉴权之前**捕获,那个 ctx 里**没有令牌**
// ⇒ 用量会**静默归不到 token id**。
func TestTokenReachesDownstreamContext(t *testing.T) {
	svc := newTokenService(t)
	tok, secret := makeToken(t, svc, "传到下游")

	client := &ctxClient{}
	p := &fakePool{account: pool.Account{ID: 7}}
	auth, err := NewTokenAuthenticator(svc)
	if err != nil {
		t.Fatalf("造鉴权器: %v", err)
	}
	s, err := NewServer(p, okFactory(client), ServerOptions{
		Now:           func() time.Time { return fixedNow },
		Authenticator: auth,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}

	rec := postAuth(t, s, "Bearer "+secret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	if client.gotCtx == nil {
		t.Fatalf("下游一次都没被调用")
	}
	got, ok := TokenFromContext(client.gotCtx)
	if !ok {
		t.Fatalf("下游拿到的 context 里没有令牌")
	}
	if got.ID != tok.ID {
		t.Fatalf("下游拿到的令牌 id = %q,想要 %q", got.ID, tok.ID)
	}
}

// TestTokenFromContext —— T45.23:令牌能进 context 也能取回来。
func TestTokenFromContext(t *testing.T) {
	svc := newTokenService(t)
	tok, _ := makeToken(t, svc, "给测试用")

	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{}`))
	if _, ok := TokenFromContext(req.Context()); ok {
		t.Fatalf("还没放令牌就取到了")
	}
	req = WithToken(req, tok)
	got, ok := TokenFromContext(req.Context())
	if !ok {
		t.Fatalf("放进去取不回来")
	}
	if got.ID != tok.ID {
		t.Fatalf("取到的 id = %q,想要 %q", got.ID, tok.ID)
	}
}
