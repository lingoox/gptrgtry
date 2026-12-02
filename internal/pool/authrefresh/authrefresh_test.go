package authrefresh

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"gptrgtry/internal/pool"
)

// testAccount 造一个占位账号。
//
// ⚠️ 全部是**占位值** —— 邮箱用 x@example.com 的形状,token 用 RT1 / AT1。
// 真凭据只走环境变量,绝不进代码与测试。
func testAccount() pool.Account {
	return pool.Account{
		ID:           7,
		Email:        "x@example.com",
		AccessToken:  "AT1",
		RefreshToken: "RT1",
		DeviceID:     "device-under-test",
		Status:       pool.StatusNeedRefresh,
	}
}

// captured 记下假服务器收到的东西。
//
// ⚠️ 加锁:handler 跑在别的 goroutine 上,不加锁就是数据竞争。
type captured struct {
	mu     sync.Mutex
	path   string
	method string
	body   map[string]string
}

// record 记下一次请求。
func (c *captured) record(r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]string
	_ = json.Unmarshal(raw, &body)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.path = r.URL.Path
	c.method = r.Method
	c.body = body
}

// snapshot 取当前记下的东西。
func (c *captured) snapshot() (string, string, map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.path, c.method, c.body
}

// newServer 起一个假服务器。
//
// ⚠️ **测试全部离线** —— 一律指向 httptest,不许碰 auth.openai.com。
func newServer(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

// T2.1 账号的设备 id 与代理必须被用上。
//
// ⚠️ oai-did cookie 的 Domain 是 .openai.com ⇒ 假服务器(host 是 127.0.0.1)
// **收不到它** ⇒ 只能从 cookie jar 里取(见协调方补充说明第 1 条)。
func TestRefresherUsesAccountDeviceIDAndProxy(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("这个用例不发请求")
	})

	acc := testAccount()
	acc.DeviceID = "device-under-test"
	// ⚠️ 语法合法但**不可达**的假代理 —— auth.NewClient 只做
	// proxy.Normalize + SetProxy + GetProxy 核对,**不会**去连它。
	acc.ProxyURL = "http://127.0.0.1:18080"

	r := NewRefresher()
	r.BaseURL = srv.URL

	c, err := r.newClient(acc)
	if err != nil {
		t.Fatalf("newClient() error = %v", err)
	}
	if c.Cfg.DeviceID != acc.DeviceID {
		t.Fatalf("device id = %q, want %q", c.Cfg.DeviceID, acc.DeviceID)
	}
	if c.Cfg.Proxy != acc.ProxyURL {
		t.Fatalf("proxy = %q, want %q", c.Cfg.Proxy, acc.ProxyURL)
	}
	var found bool
	for _, ck := range c.HTTP.GetCookies("https://auth.openai.com") {
		if ck.Name != "oai-did" {
			continue
		}
		found = true
		if ck.Value != acc.DeviceID {
			t.Fatalf("oai-did = %q, want %q", ck.Value, acc.DeviceID)
		}
	}
	if !found {
		t.Fatal("cookie jar 里没有 oai-did")
	}
}

// T2.2 假服务器回一组新 token ⇒ 拿到的必须是**新值**。
func TestRefresherReturnsRotatedTokens(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"access_token":"AT2","refresh_token":"RT2","expires_in":3600}`)
	})

	r := NewRefresher()
	r.BaseURL = srv.URL

	out, err := r.RefreshTokens(context.Background(), testAccount())
	if err != nil {
		t.Fatalf("RefreshTokens() error = %v", err)
	}
	if out.AccessToken != "AT2" {
		t.Fatalf("access token = %q, want AT2", out.AccessToken)
	}
	if out.RefreshToken != "RT2" {
		t.Fatalf("refresh token = %q, want RT2", out.RefreshToken)
	}
	if out.Dead {
		t.Fatal("Dead = true, want false")
	}
}

// T2.3 凭据被作废(400)⇒ 判死,但**不是**系统级失败。
func TestRefresherMarksDeadOnInvalidatedRefreshToken(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":"invalid_grant","error_reason":"refresh_token_invalidated"}`)
	})

	r := NewRefresher()
	r.BaseURL = srv.URL

	out, err := r.RefreshTokens(context.Background(), testAccount())
	if err != nil {
		t.Fatalf("RefreshTokens() error = %v, want nil", err)
	}
	if !out.Dead {
		t.Fatal("Dead = false, want true")
	}
	if out.Reason != "refresh_token_invalidated" {
		t.Fatalf("reason = %q, want refresh_token_invalidated", out.Reason)
	}
}

// T2.4 账号被停用(403)⇒ 判死,但**不是**系统级失败。
func TestRefresherMarksDeadOnDeactivatedAccount(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"code":"account_deactivated","message":"account deactivated"}}`)
	})

	r := NewRefresher()
	r.BaseURL = srv.URL

	out, err := r.RefreshTokens(context.Background(), testAccount())
	if err != nil {
		t.Fatalf("RefreshTokens() error = %v, want nil", err)
	}
	if !out.Dead {
		t.Fatal("Dead = false, want true")
	}
	if out.Reason != "account_deactivated" {
		t.Fatalf("reason = %q, want account_deactivated", out.Reason)
	}
}

// T2.5 服务端抖了(500)⇒ 系统级失败,**不许**当成死。
func TestRefresherTreatsServerErrorAsTransient(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, `{"error":{"code":"server_error"}}`)
	})

	r := NewRefresher()
	r.BaseURL = srv.URL

	out, err := r.RefreshTokens(context.Background(), testAccount())
	if err == nil {
		t.Fatal("RefreshTokens() error = nil, want an error")
	}
	if out.Dead {
		t.Fatal("Dead = true, want false")
	}
	if out.AccessToken != "" || out.RefreshToken != "" {
		t.Fatalf("outcome = %+v, want no tokens", out)
	}
}

// T2.6 连不上(服务器已经关掉)⇒ 系统级失败,**不许**当成死。
func TestRefresherTreatsNetworkErrorAsTransient(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("服务器已经关掉,不该收到请求")
	}))
	deadURL := srv.URL
	srv.Close()

	r := NewRefresher()
	r.BaseURL = deadURL

	out, err := r.RefreshTokens(context.Background(), testAccount())
	if err == nil {
		t.Fatal("RefreshTokens() error = nil, want an error")
	}
	if out.Dead {
		t.Fatal("Dead = true, want false")
	}
}

// T2.7 错误文本里不许出现凭据。
//
// ⚠️ 断言落在 **err.Error()** 上 —— APIError.Raw 是未脱敏的原始响应体,
// 那里出现 token 是对的(Raw 是给排查用的,不是给日志用的)。
func TestRefresherErrorTextCarriesNoCredentials(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		// ⚠️ 用 400 unsupported_grant_type(不在死码表里)⇒ 它是**系统级失败**。
		w.WriteHeader(http.StatusBadRequest)
		// ⚠️ 故意把凭据**原样回显**在响应体里:
		//   - refresh_token / access_token 放在**具名字段**里 ⇒ 靠 auth 的脱敏;
		//   - RT1 塞在 error_description 这种自由文本里 ⇒ 具名字段的脱敏抓不到,
		//     靠桥包这一侧按「账号自己的凭据」抹掉;
		//   - 邮箱同理。
		io.WriteString(w, `{"error":"unsupported_grant_type","error_description":"upstream echoed RT1",`+
			`"refresh_token":"RT1","access_token":"AT2","email":"x@example.com"}`)
	})

	r := NewRefresher()
	r.BaseURL = srv.URL

	_, err := r.RefreshTokens(context.Background(), testAccount())
	if err == nil {
		t.Fatal("RefreshTokens() error = nil, want an error")
	}
	text := err.Error()
	for _, secret := range []string{"RT1", "AT2", "x@example.com"} {
		if strings.Contains(text, secret) {
			t.Fatalf("error text leaks %q: %s", secret, text)
		}
	}

	// ⚠️ **代理口令也不许进错误文本** —— acc.ProxyURL 里可能带口令,
	// 而 internal/auth 的代理错误分支有一处 `got %q` 打的是**未脱敏**的地址。
	//
	// 这一段用**带口令**的不可达代理:请求会在代理这一步就失败(连不上),
	// 错误文本里不该出现代理口令,也不该出现完整的代理地址。
	accProxy := testAccount()
	accProxy.ProxyURL = "http://user:pass@127.0.0.1:18080"
	_, err = r.RefreshTokens(context.Background(), accProxy)
	if err == nil {
		t.Fatal("RefreshTokens() error = nil, want an error")
	}
	text = err.Error()
	for _, secret := range []string{"user:pass", accProxy.ProxyURL} {
		if strings.Contains(text, secret) {
			t.Fatalf("error text leaks proxy secret %q: %s", secret, text)
		}
	}

	// ⚠️ 再钉一道:internal/auth 那条 `proxy not applied (want %s, got %q)`
	// 的 `got` 是**未脱敏**的代理地址 —— 直接把它喂给 redactCredentials,
	// 断言出口处没有它。
	//
	// ⚠️ 这一段是**直接调** redactCredentials(同包才调得到):
	// 上面那段的网络错**本来就不带凭据**(Go 的代理拨号错只报 host:port),
	// 光靠它守不住「代理地址进错误文本」这条。
	leaky := errors.New(`auth: proxy not applied (want http://user:xxxxx@127.0.0.1:18080, ` +
		`got "http://user:pass@127.0.0.1:18080")`)
	got := redactCredentials(leaky, accProxy).Error()
	if strings.Contains(got, "user:pass") {
		t.Fatalf("error text leaks proxy password: %s", got)
	}
	if strings.Contains(got, accProxy.ProxyURL) {
		t.Fatalf("error text leaks proxy url: %s", got)
	}
}

// T2.9 上游 200 却**没给**新的 refresh_token ⇒ 系统级失败,**不许**当成账号死了。
//
// ⚠️ internal/auth 只校验 access_token 非空(见 internal/auth/refresh.go)
// ⇒ 「200 但缺 refresh_token」它**不报错** ⇒ 桥包这一侧必须自己挡一道
// (brief 补充说明第 8 条)。
func TestRefresherTreatsMissingRefreshTokenAsSystemFailure(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		// ⚠️ 真实上游的形状:有 access_token,**没有** refresh_token。
		io.WriteString(w, `{"access_token":"AT2","token_type":"Bearer","expires_in":3600}`)
	})

	r := NewRefresher()
	r.BaseURL = srv.URL

	out, err := r.RefreshTokens(context.Background(), testAccount())
	if err == nil {
		t.Fatal("RefreshTokens() error = nil, want an error")
	}
	if out.Dead {
		t.Fatal("Dead = true, want false —— 上游没给全是上游的毛病,不是号的毛病")
	}
	if out.AccessToken != "" || out.RefreshToken != "" {
		t.Fatalf("outcome = %+v, want no tokens", out)
	}
	text := err.Error()
	for _, secret := range []string{"AT2", "RT1", "AT1", "x@example.com"} {
		if strings.Contains(text, secret) {
			t.Fatalf("error text leaks %q: %s", secret, text)
		}
	}
}

// T2.10 桥包**不许**替池侧判「账号没有 refresh_token」。
//
// ⚠️ 空 refresh_token 判死是**池侧**的决策(L11)—— 桥包只管「拿着凭据去换」,
// 凭据是空的就把请求交给 internal/auth 让它报错,**不许**自己判死。
func TestRefresherDoesNotJudgeEmptyRefreshToken(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("空 refresh_token 不该发请求")
	})

	r := NewRefresher()
	r.BaseURL = srv.URL

	acc := testAccount()
	acc.RefreshToken = ""
	out, err := r.RefreshTokens(context.Background(), acc)
	if err == nil {
		t.Fatal("RefreshTokens() error = nil, want an error")
	}
	if out.Dead {
		t.Fatal("Dead = true, want false —— 判「没有 refresh_token」是池侧的决策,桥包不许越权")
	}
	text := err.Error()
	if strings.Contains(text, "x@example.com") {
		t.Fatalf("error text leaks email: %s", text)
	}
	// ⚠️ 错误必须来自 internal/auth 的「refresh token is empty」——
	// 这证明**桥包没有自己去判死**,而是把请求交给 auth 让它报错。
	if !strings.Contains(text, "refresh token") {
		t.Fatalf("error = %v, want it to mention refresh token", err)
	}
}

// T2.8 请求必须打到**假服务器**上(证明 BaseURL 覆盖生效 ⇒ 测不到真服务器)。
func TestRefresherHitsFakeServerOnly(t *testing.T) {
	rec := &captured{}
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		rec.record(r)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"access_token":"AT2","refresh_token":"RT2"}`)
	})

	r := NewRefresher()
	r.BaseURL = srv.URL

	acc := testAccount()
	acc.RefreshToken = "RT1"
	if _, err := r.RefreshTokens(context.Background(), acc); err != nil {
		t.Fatalf("RefreshTokens() error = %v", err)
	}
	path, method, body := rec.snapshot()
	if method != http.MethodPost {
		t.Fatalf("method = %q, want POST", method)
	}
	if path != "/api/accounts/oauth/token" {
		t.Fatalf("path = %q, want /api/accounts/oauth/token", path)
	}
	if body["refresh_token"] != "RT1" {
		t.Fatalf("refresh_token = %q, want RT1", body["refresh_token"])
	}
	if body["grant_type"] != "refresh_token" {
		t.Fatalf("grant_type = %q, want refresh_token", body["grant_type"])
	}
}
