package authrefresh

import (
	"context"
	"encoding/json"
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
}

// T2.8 请求必须打到**假服务器**上(证明 BaseURL 覆盖生效 ⇒ 测不到真服务器)。
func TestRefresherHitsFakeServerOnly(t *testing.T) {
	cap := &captured{}
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		cap.record(r)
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
	path, method, body := cap.snapshot()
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
