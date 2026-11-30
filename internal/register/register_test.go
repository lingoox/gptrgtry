package register

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// requestLog 记录假服务器收到的请求。
//
// 必须加锁:handler 在 httptest 的 goroutine 里写,测试 goroutine 读,
// 没有 happens-before 边 —— go test -race 在 CGO_ENABLED=0 时抓不到这类竞争,
// 但它确实是竞争(本仓库 Tasks 5、7 已经各被咬过一次)。
type requestLog struct {
	mu     sync.Mutex
	paths  []string
	bodies map[string][]string
}

// newRequestLog 造一个空的请求记录。
func newRequestLog() *requestLog {
	return &requestLog{bodies: map[string][]string{}}
}

// add 记一笔请求(path 与请求体)。
func (l *requestLog) add(path string, body []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.paths = append(l.paths, path)
	l.bodies[path] = append(l.bodies[path], string(body))
}

// joined 把收到过的 path 拼成一个字符串。
func (l *requestLog) joined() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.paths, ",")
}

// lastBody 返回某个 path 最后一次收到的请求体。
func (l *requestLog) lastBody(path string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if bodies := l.bodies[path]; len(bodies) > 0 {
		return bodies[len(bodies)-1]
	}
	return ""
}

// fakeOptions 控制假服务器在关键端点上的返回。
type fakeOptions struct {
	// ContinuePageType 是 authorize/continue 返回的 page.type。
	// 空表示 email_otp_verification(服务端判定为新账号)。
	ContinuePageType string
}

// fakeServer 模拟 auth.openai.com 的注册与登录流程。
func fakeServer(t *testing.T, log *requestLog, opts fakeOptions) *httptest.Server {
	t.Helper()
	pageType := opts.ContinuePageType
	if pageType == "" {
		pageType = "email_otp_verification"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		log.add(path, raw)
		switch {
		case path == "/api/accounts/authorize":
			w.Header().Set("Location", "/log-in-or-create-account?auth_page=AP")
			w.WriteHeader(http.StatusFound)
		case strings.HasSuffix(path, "/backend-api/sentinel/req"):
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
		case path == "/api/accounts/client_auth_session_dump":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"session_id":"authsess_x","client_auth_session":{"session_id":"authsess_x"}}`)
		case path == "/api/accounts/authorize/continue":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/email-verification?auth_page=BQ","method":"GET","page":{"type":"`+pageType+`","payload":{"email_verification_mode":"passwordless_signup"}}}`)
		case path == "/api/accounts/user/register":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/api/accounts/email-otp/send","method":"GET","page":{"type":"email_otp_send"}}`)
		case path == "/api/accounts/email-otp/send":
			w.Header().Set("Location", "/email-verification?auth_page=DS")
			w.WriteHeader(http.StatusFound)
		case path == "/api/accounts/email-otp/validate":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/about-you?auth_page=CR","method":"GET","page":{"type":"about_you"}}`)
		case path == "/api/accounts/create_account":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.CODE&scope=openid","method":"GET","page":{"type":"external_url"}}`)
		case path == "/api/accounts/password/verify":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.LOGINCODE&scope=openid","method":"GET","page":{"type":"external_url"}}`)
		case path == "/api/accounts/oauth/token":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"access_token":"AT","refresh_token":"RT","id_token":"IT","expires_in":3600}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":"unexpected path"}`)
		}
	}))
	return srv
}

// TestStart_WaitsForOTP Start 应跑到「验证码待注入」并返回 StageNeedOTP。
func TestStart_WaitsForOTP(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{})
	defer srv.Close()

	st, err := Start(Config{
		Email:     "user@example.com",
		Name:      "Test User",
		Birthdate: "1996-11-30",
		BaseURL:   srv.URL,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}
	joined := log.joined()
	for _, want := range []string{"/api/accounts/authorize", "/api/accounts/authorize/continue"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls %q missing %q", joined, want)
		}
	}
}

// TestSubmitOTP_ExchangesToken 提交验证码后应换到 token。
func TestSubmitOTP_ExchangesToken(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{})
	defer srv.Close()

	st, err := Start(Config{
		Email:     "user@example.com",
		Name:      "Test User",
		Birthdate: "1996-11-30",
		BaseURL:   srv.URL,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	st, err = st.SubmitOTP("123456")
	if err != nil {
		t.Fatalf("SubmitOTP() error = %v", err)
	}
	if st.Stage() != StageDone {
		t.Fatalf("stage = %v, want StageDone", st.Stage())
	}
	tok := st.Tokens()
	if tok == nil || tok.AccessToken != "AT" || tok.RefreshToken != "RT" {
		t.Fatalf("tokens = %#v", tok)
	}
	joined := log.joined()
	for _, want := range []string{"/api/accounts/email-otp/validate", "/api/accounts/create_account", "/api/accounts/oauth/token"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls %q missing %q", joined, want)
		}
	}
}

// TestStart_ExistingAccountFails 账号已存在时 Start 必须报错而不是干等验证码。
func TestStart_ExistingAccountFails(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinuePageType: "login_password"})
	defer srv.Close()

	_, err := Start(Config{Email: "user@example.com", BaseURL: srv.URL})
	if err == nil {
		t.Fatal("Start() should fail when the account already exists")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("error = %v, want mention of existing account", err)
	}
}

// TestStart_WithPasswordRegistersAndSendsOTP 设密码路径:
// 先 user/register 设密码,再显式发码,最后停在等验证码这一步。
//
// 号池场景(邮箱+密码+2FA 密钥)走的就是这条路径(抓包报告 §6.2)。
func TestStart_WithPasswordRegistersAndSendsOTP(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{})
	defer srv.Close()

	st, err := Start(Config{
		Email:     "user@example.com",
		Password:  "pwd-123",
		Name:      "Test User",
		Birthdate: "1996-11-30",
		BaseURL:   srv.URL,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}
	joined := log.joined()
	for _, want := range []string{"/api/accounts/user/register", "/api/accounts/email-otp/send"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls %q missing %q", joined, want)
		}
	}
	body := log.lastBody("/api/accounts/user/register")
	if body != `{"password":"pwd-123","username":"user@example.com"}` {
		t.Fatalf("user/register body = %q", body)
	}
}

// TestLogin_Succeeds 密码登录:authorize/continue 返回 login_password,
// 之后校验密码并换到 token。
func TestLogin_Succeeds(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinuePageType: "login_password"})
	defer srv.Close()

	st, err := Login(Config{
		Email:    "user@example.com",
		Password: "pwd-123",
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if st.Stage() != StageDone {
		t.Fatalf("stage = %v, want StageDone", st.Stage())
	}
	tok := st.Tokens()
	if tok == nil || tok.AccessToken != "AT" || tok.RefreshToken != "RT" || tok.IDToken != "IT" {
		t.Fatalf("tokens = %#v", tok)
	}
	joined := log.joined()
	for _, want := range []string{"/api/accounts/authorize", "/api/accounts/authorize/continue", "/api/accounts/password/verify", "/api/accounts/oauth/token"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls %q missing %q", joined, want)
		}
	}
	body := log.lastBody("/api/accounts/password/verify")
	if body != `{"password":"pwd-123"}` {
		t.Fatalf("password/verify body = %q", body)
	}
}

// TestLogin_AccountDoesNotExist 账号不存在(服务端返回 email_otp_verification)
// 时 Login 必须报错,而不是把注册当登录做下去。
func TestLogin_AccountDoesNotExist(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinuePageType: "email_otp_verification"})
	defer srv.Close()

	_, err := Login(Config{
		Email:    "user@example.com",
		Password: "pwd-123",
		BaseURL:  srv.URL,
	})
	if err == nil {
		t.Fatal("Login() should fail when the account does not exist")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("error = %v, want mention of missing account", err)
	}
	if strings.Contains(log.joined(), "/api/accounts/password/verify") {
		t.Fatal("Login() must not verify the password when the account does not exist")
	}
}

// TestLogin_RequiresEmailAndPassword 登录必须有邮箱与密码。
func TestLogin_RequiresEmailAndPassword(t *testing.T) {
	if _, err := Login(Config{Password: "pwd-123"}); err == nil {
		t.Fatal("Login() should fail without an email")
	}
	if _, err := Login(Config{Email: "user@example.com"}); err == nil {
		t.Fatal("Login() should fail without a password")
	}
}
