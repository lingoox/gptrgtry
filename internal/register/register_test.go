package register

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"gptrgtry/internal/totp"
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
	// queries 记每个 path 收到的 query 串(按顺序)。
	//
	// 单独记一份,是为了不改 add 的语义:既有断言只看 path 与请求体,
	// 而「设备 id 真的发到了上游」要断言的是 query 里的 device_id。
	queries map[string][]string
}

// newRequestLog 造一个空的请求记录。
func newRequestLog() *requestLog {
	return &requestLog{bodies: map[string][]string{}, queries: map[string][]string{}}
}

// add 记一笔请求(path 与请求体)。
func (l *requestLog) add(path string, body []byte) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.paths = append(l.paths, path)
	l.bodies[path] = append(l.bodies[path], string(body))
}

// addQuery 记一笔请求的 query 串。
func (l *requestLog) addQuery(path string, rawQuery string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.queries[path] = append(l.queries[path], rawQuery)
}

// queryValue 返回某个 path 最后一次收到的 query 里某个键的值。
//
// 没有记录或解析不出这个键时返回空串。
func (l *requestLog) queryValue(path string, key string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	queries := l.queries[path]
	if len(queries) == 0 {
		return ""
	}
	values, err := url.ParseQuery(queries[len(queries)-1])
	if err != nil {
		return ""
	}
	return values.Get(key)
}

// joined 把收到过的 path 拼成一个字符串。
func (l *requestLog) joined() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.paths, ",")
}

// count 返回某个 path 被请求过多少次。
func (l *requestLog) count(path string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.bodies[path])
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
	// ContinueMode 是 page.payload.email_verification_mode。
	// 空表示 passwordless_signup。
	ContinueMode string
	// ValidatePageType 是 email-otp/validate 返回的 page.type。
	// 空表示 about_you(注册路径)。
	ValidatePageType string
	// SendOTPFails 让 passwordless/send-otp 返回 500。
	SendOTPFails bool
	// PasswordAddFails 让 password/add 返回 500。
	PasswordAddFails bool
	// MFAFactorID 非空表示这个账号开了 MFA:password/verify 的响应里
	// 会带上因子列表,后面还要走 issue_challenge 与 mfa/verify。
	MFAFactorID string
	// MFAChallengeFactorID 是 mfa/issue_challenge 返回的因子 id。
	//
	// 非空时用它(而不是 MFAFactorID):模拟「服务端发挑战时换了一个因子」。
	MFAChallengeFactorID string
	// TokenExchangeFails 让 /api/accounts/oauth/token 回 400 invalid_grant。
	TokenExchangeFails bool
	// NthContinueCall 是 NthContinuePageType 在第几次 authorize/continue 时
	// 生效(从 1 起;0 表示不启用)。
	NthContinueCall int
	// NthContinuePageType 是第 NthContinueCall 次 authorize/continue 返回的
	// page.type —— 用来模拟「第二次进会话时服务端给了一个没见过的页面」。
	NthContinuePageType string
}

// fakeServer 模拟 auth.openai.com 的注册与登录流程。
func fakeServer(t *testing.T, log *requestLog, opts fakeOptions) *httptest.Server {
	t.Helper()
	pageType := opts.ContinuePageType
	if pageType == "" {
		pageType = "email_otp_verification"
	}
	mode := opts.ContinueMode
	if mode == "" {
		mode = "passwordless_signup"
	}
	validatePageType := opts.ValidatePageType
	if validatePageType == "" {
		validatePageType = "about_you"
	}
	// created 模拟「账号已经建好」:真实服务端在 create_account 之前
	// 不认这个邮箱(authorize/continue 回 passwordless_signup),
	// 之后才认(回 login_password / passwordless_login)。
	// 「注册 → 设密码」两段流程要的就是这个转变。
	var mu sync.Mutex
	created := false
	continueCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		log.add(path, raw)
		log.addQuery(path, r.URL.RawQuery)
		mu.Lock()
		accountExists := created
		mu.Unlock()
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
			// 「第 N 次返回某个页型」优先于其它分支:
			// 模拟第二条会话(设密码那一段)拿到一个没见过的页面。
			mu.Lock()
			continueCalls++
			callNo := continueCalls
			mu.Unlock()
			if opts.NthContinueCall == callNo && opts.NthContinuePageType != "" {
				io.WriteString(w, `{"continue_url":"https://auth.openai.com/mystery?auth_page=BQ","method":"GET","page":{"type":"`+opts.NthContinuePageType+`"}}`)
				return
			}
			if accountExists {
				// 账号已存在:服务端给「密码登录」这条路(实测就是 login_password)。
				io.WriteString(w, `{"continue_url":"https://auth.openai.com/log-in/password?auth_page=BQ","method":"GET","page":{"type":"login_password","payload":{"passwordless_disabled":false}}}`)
				return
			}
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/email-verification?auth_page=BQ","method":"GET","page":{"type":"`+pageType+`","payload":{"email_verification_mode":"`+mode+`"}}}`)
		case path == "/api/accounts/user/register":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/api/accounts/email-otp/send","method":"GET","page":{"type":"email_otp_send"}}`)
		case path == "/api/accounts/email-otp/send":
			w.Header().Set("Location", "/email-verification?auth_page=DS")
			w.WriteHeader(http.StatusFound)
		case path == "/api/accounts/passwordless/send-otp":
			if opts.SendOTPFails {
				w.WriteHeader(http.StatusInternalServerError)
				io.WriteString(w, `{"error":{"message":"send otp failed"}}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/email-verification?auth_page=CS","method":"GET","page":{"type":"email_otp_verification","payload":{"email_verification_mode":"passwordless_login"}}}`)
		case path == "/api/accounts/email-otp/validate":
			w.Header().Set("Content-Type", "application/json")
			if accountExists {
				// 第二段(设密码):校验通过后页面推进到「设置新密码」。
				io.WriteString(w, `{"continue_url":"https://auth.openai.com/reset-password/new-password?auth_page=CP","method":"GET","page":{"type":"reset_password_new_password"}}`)
				return
			}
			if validatePageType == "external_url" {
				// 验证码登录:校验通过后 continue_url 里直接带 OAuth code。
				io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.LOGINCODE&scope=openid","method":"GET","page":{"type":"external_url"}}`)
				return
			}
			if validatePageType == "reset_password_new_password" {
				// 设/改密码:校验通过后页面推进到「设置新密码」页。
				io.WriteString(w, `{"continue_url":"https://auth.openai.com/reset-password/new-password?auth_page=CP","method":"GET","page":{"type":"reset_password_new_password"}}`)
				return
			}
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/about-you?auth_page=CR","method":"GET","page":{"type":"`+validatePageType+`"}}`)
		case path == "/api/accounts/create_account":
			mu.Lock()
			created = true
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.CODE&scope=openid","method":"GET","page":{"type":"external_url"}}`)
		case path == "/api/accounts/password/verify":
			w.Header().Set("Content-Type", "application/json")
			if opts.MFAFactorID != "" {
				// 账号开了 MFA:密码校验通过后页面推进到 MFA 挑战。
				io.WriteString(w, `{"continue_url":"https://auth.openai.com/mfa?auth_page=MV","method":"GET","page":{"type":"mfa_challenge","payload":{"mfa_challenge_factors":[{"id":"`+opts.MFAFactorID+`","factor_type":"totp"}]}}}`)
				return
			}
			io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.LOGINCODE&scope=openid","method":"GET","page":{"type":"external_url"}}`)
		case path == "/api/accounts/password/add":
			if opts.PasswordAddFails {
				w.WriteHeader(http.StatusInternalServerError)
				io.WriteString(w, `{"error":{"message":"add password failed"}}`)
				return
			}
			// 真实服务端在 password/add 之后带回 OAuth code(直接就是登录态)。
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.PWCODE&scope=openid","method":"GET","page":{"type":"external_url"}}`)
		case path == "/api/accounts/mfa/issue_challenge":
			w.Header().Set("Content-Type", "application/json")
			challengeFactorID := opts.MFAFactorID
			if opts.MFAChallengeFactorID != "" {
				challengeFactorID = opts.MFAChallengeFactorID
			}
			io.WriteString(w, `{"oai-client-auth-session":{"session_id":"mfa-sess"},"mfa_challenge_factors":[{"id":"`+challengeFactorID+`","factor_type":"totp"}]}`)
		case path == "/api/accounts/mfa/verify":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.LOGINCODE&scope=openid","method":"GET","page":{"type":"external_url"}}`)
		case path == "/api/accounts/oauth/token":
			w.Header().Set("Content-Type", "application/json")
			if opts.TokenExchangeFails {
				w.WriteHeader(http.StatusBadRequest)
				io.WriteString(w, `{"error":{"code":"invalid_grant","message":"code is invalid or expired"}}`)
				return
			}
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

// TestStart_WithPasswordDefersPasswordToPasswordAdd 设密码路径:
// **不**在注册前调 user/register 设密码 —— 浏览器压根没调那个端点,
// 只调 user/register 设出来的密码登不进去(401 password_reset_required)。
//
// 密码留到账号建好(create_account)之后,用 password/add 设(抓包报告 §12.2)。
func TestStart_WithPasswordDefersPasswordToPasswordAdd(t *testing.T) {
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
	if strings.Contains(joined, "/api/accounts/user/register") {
		t.Fatalf("calls %q must not contain %q", joined, "/api/accounts/user/register")
	}

	// 第一段:注册(校验码 → 建号 → 换 token)。
	st, err = st.SubmitOTP("123456")
	if err != nil {
		t.Fatalf("SubmitOTP() error = %v", err)
	}
	// 给了密码就还有第二段(设密码):状态仍然是「等验证码」。
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP (the password phase)", st.Stage())
	}

	// 第二段:设密码(校验码 → password/add → 换 token)。
	st, err = st.SubmitOTP("654321")
	if err != nil {
		t.Fatalf("SubmitOTP() error = %v", err)
	}
	if st.Stage() != StageDone {
		t.Fatalf("stage = %v, want StageDone", st.Stage())
	}
	joined = log.joined()
	if !strings.Contains(joined, "/api/accounts/password/add") {
		t.Fatalf("calls %q missing %q", joined, "/api/accounts/password/add")
	}
	if body := log.lastBody("/api/accounts/password/add"); !strings.Contains(body, `"password":"pwd-123"`) {
		t.Fatalf("password/add body = %q", body)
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

// TestStart_PasswordlessLoginModeMeansAccountExists mode=passwordless_login 时
// 账号是存在的,注册必须报错停下,而不是当成新账号继续发码。
func TestStart_PasswordlessLoginModeMeansAccountExists(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: ModePasswordlessLogin})
	defer srv.Close()

	// 带上密码:如果 mode 没被读,Start 就会走 user/register + email-otp/send。
	_, err := Start(Config{
		Email:    "user@example.com",
		Password: "pwd-123",
		BaseURL:  srv.URL,
	})
	if err == nil {
		t.Fatal("Start() should fail when the account exists and is served by passwordless login")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("error = %v, want mention of the existing account", err)
	}
	if joined := log.joined(); strings.Contains(joined, "/api/accounts/email-otp/send") {
		t.Fatalf("calls %q must not send a signup OTP for an existing account", joined)
	}
}

// TestLogin_PasswordlessLoginModeIsNotMissingAccount mode=passwordless_login
// 不是「账号不存在」,报错里必须出现 passwordless,而且不能去校验密码。
func TestLogin_PasswordlessLoginModeIsNotMissingAccount(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: ModePasswordlessLogin})
	defer srv.Close()

	_, err := Login(Config{
		Email:    "user@example.com",
		Password: "pwd-123",
		BaseURL:  srv.URL,
	})
	if err == nil {
		t.Fatal("Login() should fail when the account is served by the passwordless flow")
	}
	if !strings.Contains(err.Error(), "passwordless") {
		t.Fatalf("error = %v, want it to mention the passwordless login flow", err)
	}
	if joined := log.joined(); strings.Contains(joined, "/api/accounts/password/verify") {
		t.Fatalf("calls %q must not verify the password in the passwordless branch", joined)
	}
}

// TestLogin_PasswordlessSignupModeIsMissingAccount mode=passwordless_signup
// 才是真的「账号不存在」。
func TestLogin_PasswordlessSignupModeIsMissingAccount(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: ModePasswordlessSignup})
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
		t.Fatalf("error = %v, want mention of the missing account", err)
	}
}

// TestLoginWithCode_SendsOTPAndWaits 验证码登录:发码后停在等验证码这一步。
func TestLoginWithCode_SendsOTPAndWaits(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: ModePasswordlessLogin})
	defer srv.Close()

	st, err := LoginWithCode(Config{
		Email:   "user@example.com",
		BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("LoginWithCode() error = %v", err)
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}
	if joined := log.joined(); !strings.Contains(joined, "/api/accounts/passwordless/send-otp") {
		t.Fatalf("calls %q missing %q", joined, "/api/accounts/passwordless/send-otp")
	}
}

// TestLoginWithCode_SubmitOTPExchangesToken 校验码通过后直接换 token,
// 不经过 create_account。
func TestLoginWithCode_SubmitOTPExchangesToken(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinueMode:     ModePasswordlessLogin,
		ValidatePageType: "external_url",
	})
	defer srv.Close()

	st, err := LoginWithCode(Config{
		Email:   "user@example.com",
		BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("LoginWithCode() error = %v", err)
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
	for _, want := range []string{"/api/accounts/email-otp/validate", "/api/accounts/oauth/token"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "/api/accounts/create_account") {
		t.Fatalf("calls %q must not create an account in the passwordless login flow", joined)
	}
}

// TestLoginWithCode_AccountDoesNotExist mode=passwordless_signup 说明账号不存在,
// 验证码登录无从谈起。
func TestLoginWithCode_AccountDoesNotExist(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: ModePasswordlessSignup})
	defer srv.Close()

	_, err := LoginWithCode(Config{
		Email:   "user@example.com",
		BaseURL: srv.URL,
	})
	if err == nil {
		t.Fatal("LoginWithCode() should fail when the account does not exist")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("error = %v, want mention of the missing account", err)
	}
}

// TestLoginWithCode_AccountNeedsPassword 服务端要密码时不能硬走验证码登录。
func TestLoginWithCode_AccountNeedsPassword(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinuePageType: "login_password"})
	defer srv.Close()

	_, err := LoginWithCode(Config{
		Email:   "user@example.com",
		BaseURL: srv.URL,
	})
	if err == nil {
		t.Fatal("LoginWithCode() should fail when the account requires a password")
	}
	if !strings.Contains(err.Error(), "password") {
		t.Fatalf("error = %v, want it to mention the password requirement", err)
	}
}

// TestLoginWithCode_SendOTPFailureIsWarningOnly 发码失败只是告警:
// 真正会失败的是等不到验证码,不该在这里就报错。
func TestLoginWithCode_SendOTPFailureIsWarningOnly(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinueMode: ModePasswordlessLogin,
		SendOTPFails: true,
	})
	defer srv.Close()

	st, err := LoginWithCode(Config{
		Email:   "user@example.com",
		BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("LoginWithCode() error = %v, want a warning instead", err)
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}
	warnings := st.Warnings()
	if len(warnings) == 0 {
		t.Fatal("Warnings() is empty, want the failed send to be reported")
	}
	if !strings.Contains(warnings[0], "send passwordless otp") {
		t.Fatalf("warnings = %q, want it to mention the failed send", warnings)
	}
}

// TestWarnings_AreCopied Warnings() 不能把内部 slice 直接交出去:
// 调用方改一下就把我们的状态改了。
func TestWarnings_AreCopied(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinueMode: ModePasswordlessLogin,
		SendOTPFails: true,
	})
	defer srv.Close()

	st, err := LoginWithCode(Config{
		Email:   "user@example.com",
		BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("LoginWithCode() error = %v", err)
	}
	warnings := st.Warnings()
	if len(warnings) == 0 {
		t.Fatal("Warnings() is empty, want the failed send to be reported")
	}
	original := warnings[0]
	warnings[0] = "mutated by the caller"
	if got := st.Warnings()[0]; got != original {
		t.Fatalf("Warnings()[0] = %q after the caller mutated its copy, want %q", got, original)
	}
}

// TestLogin_PasswordlessLoginErrorIsSentinel passwordless 分支的错误要用
// %w 包上 ErrPasswordlessLogin,调用方才能据此自动改走验证码登录。
func TestLogin_PasswordlessLoginErrorIsSentinel(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: ModePasswordlessLogin})
	defer srv.Close()

	_, err := Login(Config{
		Email:    "user@example.com",
		Password: "pwd-123",
		BaseURL:  srv.URL,
	})
	if err == nil {
		t.Fatal("Login() should fail when the account is served by the passwordless flow")
	}
	if !errors.Is(err, ErrPasswordlessLogin) {
		t.Fatalf("error = %v, want it to wrap ErrPasswordlessLogin", err)
	}
	if !strings.Contains(err.Error(), "passwordless") {
		t.Fatalf("error = %v, want it to mention the passwordless login flow", err)
	}
}

// TestStart_UnknownModeFails 未知的 email_verification_mode 在**无密码**的
// 注册路径上必须明确报错:当成新账号往下走只会撞上服务端一个语焉不详的 400。
func TestStart_UnknownModeFails(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: "mystery_mode"})
	defer srv.Close()

	_, err := Start(Config{
		Email:   "user@example.com",
		BaseURL: srv.URL,
	})
	if err == nil {
		t.Fatal("Start() should fail on an unknown email verification mode")
	}
	if !strings.Contains(err.Error(), "email verification mode") {
		t.Fatalf("error = %v, want it to mention the unknown mode", err)
	}
	if joined := log.joined(); strings.Contains(joined, "/api/accounts/user/register") {
		t.Fatalf("calls %q must not register an account on an unknown mode", joined)
	}
}

// TestStart_UnknownModeWithPasswordProceedsToRegister 设密码路径上的未知 mode
// 不该把注册卡死:设密码本来就是 /email-verification 页上的纯前端跳转
// (抓包 §6.2),mode 是服务端将来可能加的新值 —— 让 user/register 的响应去裁决。
func TestStart_UnknownModeWithPasswordProceedsToRegister(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: "mystery_mode"})
	defer srv.Close()

	st, err := Start(Config{
		Email:    "user@example.com",
		Password: "pwd-123",
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("Start() error = %v, want the unknown mode to be tolerated on the password path", err)
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}
	joined := log.joined()
	if !strings.Contains(joined, "/api/accounts/authorize/continue") {
		t.Fatalf("calls %q missing %q", joined, "/api/accounts/authorize/continue")
	}
}

// TestLogin_PasswordlessReturnsReusableSession Login 命中 passwordless 分支时
// 必须把**那条已经走完前奏的会话**带回来(同一个客户端、同一份 cookie):
// 调用方才能在同一条会话上继续发码 —— 另起一条 authorize/continue 会让服务端
// 对同一个邮箱发两次码(抓包 §7.7/§9.6 说这个出口 IP 被限流)。
func TestLogin_PasswordlessReturnsReusableSession(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinueMode:     ModePasswordlessLogin,
		ValidatePageType: "external_url",
	})
	defer srv.Close()

	st, err := Login(Config{
		Email:    "user@example.com",
		Password: "pwd-123",
		BaseURL:  srv.URL,
	})
	if !errors.Is(err, ErrPasswordlessLogin) {
		t.Fatalf("Login() error = %v, want it to wrap ErrPasswordlessLogin", err)
	}
	if st == nil {
		t.Fatal("Login() state = nil, want the session to be returned alongside the error")
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}

	st, err = ContinuePasswordless(st)
	if err != nil {
		t.Fatalf("ContinuePasswordless() error = %v", err)
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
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
	for _, want := range []string{"/api/accounts/email-otp/validate", "/api/accounts/oauth/token"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("calls %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "/api/accounts/create_account") {
		t.Fatalf("calls %q must not create an account in the passwordless login flow", joined)
	}
	// 前奏只能跑一次:再来一遍就意味着另起了一条会话(服务端会发两次码)。
	if n := strings.Count(joined, "/api/accounts/authorize/continue"); n != 1 {
		t.Fatalf("authorize/continue called %d times, want 1 (the session must be reused)", n)
	}
}

// TestContinuePasswordless_RejectsRegistrationState 注册流程的 State 不能被当成
// 「验证码登录」的会话用:那会把 kind 悄悄改掉,后面的 SubmitOTP 走的是
// 「只换 token、不建号」的路,建号这一步就丢了 —— 是个很难查的错。
func TestContinuePasswordless_RejectsRegistrationState(t *testing.T) {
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

	if _, err := ContinuePasswordless(st); err == nil {
		t.Fatal("ContinuePasswordless() should reject a registration state")
	}
	if strings.Contains(log.joined(), "/api/accounts/passwordless/send-otp") {
		t.Fatalf("calls %q must not send an otp for a rejected state", log.joined())
	}
}

// TestLoginWithCode_UnknownModeFails 同上,验证码登录也不能把未知 mode 当成 signup。
func TestLoginWithCode_UnknownModeFails(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: "mystery_mode"})
	defer srv.Close()

	_, err := LoginWithCode(Config{
		Email:   "user@example.com",
		BaseURL: srv.URL,
	})
	if err == nil {
		t.Fatal("LoginWithCode() should fail on an unknown email verification mode")
	}
	if !strings.Contains(err.Error(), "email verification mode") {
		t.Fatalf("error = %v, want it to mention the unknown mode", err)
	}
}

// TestLogin_WithMFA 账号开了 MFA 时,密码校验通过后还要走两步:
// issue_challenge 与 mfa/verify。mfa/verify 带的是我们用 TOTP 密钥算出来的码,
// 因子 id 来自 password/verify 的响应。
func TestLogin_WithMFA(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinuePageType: "login_password",
		MFAFactorID:      "factor-1",
	})
	defer srv.Close()

	const secret = "VLMFXLRW6ANZ3WCEKOXHWRVM3H2Y4IF2"
	wantCode, err := totp.Now(secret)
	if err != nil {
		t.Fatalf("totp.Now() error = %v", err)
	}

	st, err := Login(Config{
		Email:      "user@example.com",
		Password:   "pwd",
		TOTPSecret: secret,
		BaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if st.Stage() != StageDone {
		t.Fatalf("stage = %s, want done", st.Stage())
	}
	if st.Tokens() == nil || st.Tokens().AccessToken != "AT" {
		t.Fatalf("tokens = %+v", st.Tokens())
	}

	paths := log.joined()
	for _, want := range []string{"/api/accounts/password/verify", "/api/accounts/mfa/issue_challenge", "/api/accounts/mfa/verify"} {
		if !strings.Contains(paths, want) {
			t.Fatalf("paths = %q, want %q in it", paths, want)
		}
	}
	if body := log.lastBody("/api/accounts/mfa/issue_challenge"); !strings.Contains(body, `"id":"factor-1"`) {
		t.Fatalf("issue_challenge body = %q", body)
	}
	verifyBody := log.lastBody("/api/accounts/mfa/verify")
	if !strings.Contains(verifyBody, `"id":"factor-1"`) {
		t.Fatalf("mfa/verify body = %q, want the factor id", verifyBody)
	}
	if !strings.Contains(verifyBody, `"code":"`+wantCode+`"`) {
		t.Fatalf("mfa/verify body = %q, want code %s", verifyBody, wantCode)
	}
}

// TestLogin_MFAWithoutSecret 账号开了 MFA 却没给 TOTP 密钥时必须明确报错:
// 猜不出来,也不能悄悄跳过这一步 —— 跳过只会换一个更难懂的错误。
func TestLogin_MFAWithoutSecret(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinuePageType: "login_password",
		MFAFactorID:      "factor-1",
	})
	defer srv.Close()

	_, err := Login(Config{
		Email:    "user@example.com",
		Password: "pwd",
		BaseURL:  srv.URL,
	})
	if err == nil {
		t.Fatal("Login() error = nil, want an error about the missing TOTP secret")
	}
	if !strings.Contains(err.Error(), "TOTP secret") {
		t.Fatalf("error = %v, want it to mention the missing TOTP secret", err)
	}
	if strings.Contains(log.joined(), "/api/accounts/mfa/verify") {
		t.Fatalf("mfa/verify must not be called without a secret, paths = %q", log.joined())
	}
}

// TestStartPasswordSet_AddsPassword 「设/改密码」流程:
// authorize(带 post_login_add_password) → 发码 → 校验码 → password/add。
// password/add 的请求体必须带新密码。
func TestStartPasswordSet_AddsPassword(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinuePageType: "email_otp_verification",
		ContinueMode:     "passwordless_login",
		ValidatePageType: "reset_password_new_password",
	})
	defer srv.Close()

	st, err := StartPasswordSet(Config{
		Email:    "user@example.com",
		Password: "new-password-123",
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("StartPasswordSet() error = %v", err)
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}

	st, err = st.SubmitOTP("123456")
	if err != nil {
		t.Fatalf("SubmitOTP() error = %v", err)
	}
	if st.Stage() != StageDone {
		t.Fatalf("stage = %v, want StageDone", st.Stage())
	}
	// password/add 之后服务端带回 OAuth code,换到 token 即证明密码真的生效了。
	if tok := st.Tokens(); tok == nil || tok.AccessToken != "AT" {
		t.Fatalf("tokens = %#v, want the token exchanged from password/add's code", tok)
	}

	paths := log.joined()
	for _, want := range []string{"/api/accounts/authorize", "/api/accounts/authorize/continue", "/api/accounts/email-otp/validate", "/api/accounts/password/add", "/api/accounts/oauth/token"} {
		if !strings.Contains(paths, want) {
			t.Fatalf("paths = %q, want %q in it", paths, want)
		}
	}
	if body := log.lastBody("/api/accounts/password/add"); !strings.Contains(body, `"password":"new-password-123"`) {
		t.Fatalf("password/add body = %q", body)
	}
}

// TestStartPasswordSet_ValidatesOTPCodeOnce 验证码**只能校验一次**。
//
// 码是一次性的:第二次提交同一个码,服务端回 409 invalid_state
// (「登录会话已失效」)。早先的实现把 ValidateOTP 调了两次,
// 于是「设密码」流程永远走不到 password/add —— 这个测试钉住它。
func TestStartPasswordSet_ValidatesOTPCodeOnce(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinuePageType: "email_otp_verification",
		ContinueMode:     "passwordless_login",
		ValidatePageType: "reset_password_new_password",
	})
	defer srv.Close()

	st, err := StartPasswordSet(Config{
		Email:    "user@example.com",
		Password: "new-password-123",
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("StartPasswordSet() error = %v", err)
	}
	if _, err := st.SubmitOTP("123456"); err != nil {
		t.Fatalf("SubmitOTP() error = %v", err)
	}
	if n := log.count("/api/accounts/email-otp/validate"); n != 1 {
		t.Fatalf("email-otp/validate called %d times, want exactly 1", n)
	}
}

// TestStartPasswordSet_AccountMustExist 账号不存在时明确报错 ——
// 「设密码」是给已有账号用的,顺手注册不是它的职责。
func TestStartPasswordSet_AccountMustExist(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ContinueMode: "passwordless_signup"})
	defer srv.Close()

	_, err := StartPasswordSet(Config{
		Email:    "user@example.com",
		Password: "new-password-123",
		BaseURL:  srv.URL,
	})
	if err == nil {
		t.Fatal("StartPasswordSet() error = nil, want an error")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("error = %v, want it to mention the missing account", err)
	}
}

// TestStartPasswordSet_AddFails password/add 失败时流程要报错,
// 不能假装成功(否则调用方会以为密码已经设上了)。
func TestStartPasswordSet_AddFails(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinuePageType: "email_otp_verification",
		ContinueMode:     "passwordless_login",
		ValidatePageType: "reset_password_new_password",
		PasswordAddFails: true,
	})
	defer srv.Close()

	st, err := StartPasswordSet(Config{
		Email:    "user@example.com",
		Password: "new-password-123",
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("StartPasswordSet() error = %v", err)
	}
	if _, err := st.SubmitOTP("123456"); err == nil {
		t.Fatal("SubmitOTP() error = nil, want an error")
	} else if !strings.Contains(err.Error(), "add password") {
		t.Fatalf("error = %v, want it to mention add password", err)
	}
}

// TestSubmitOTP_UnexpectedPageTypeAfterOTP 注册路径:验证码校验通过之后,
// 服务端必须把页面推进到 about_you。别的页型说明这条会话走错了分支
// (比如服务端把这次请求当成登录处理),必须**明确报错** ——
// 不报错继续往下调 create_account,只会拿到一个语焉不详的服务端 400,
// 排查时根本看不出是「验证码校验之后页面不对」。
func TestSubmitOTP_UnexpectedPageTypeAfterOTP(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{ValidatePageType: "login_password"})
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
	if err == nil {
		t.Fatal("SubmitOTP() error = nil, want an unexpected page type error")
	}
	if !strings.Contains(err.Error(), `unexpected page type "login_password" after otp`) {
		t.Fatalf("error = %v, want it to mention the unexpected page type", err)
	}
	// 页面不对就不该建号:建号成功与否不是这里要证明的事。
	if joined := log.joined(); strings.Contains(joined, "/api/accounts/create_account") {
		t.Fatalf("calls %q must not create the account after an unexpected page type", joined)
	}
	// 流程没走完,状态必须还停在「等验证码」。
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}
}

// TestSubmitOTP_UnexpectedPageTypeAfterOTPOnPasswordSet 设/改密码路径:
// 验证码校验通过后必须拿到 reset_password_new_password(「设置新密码」页),
// 之后才能调 password/add。页型不对(这里让服务端回到 about_you)
// 说明这条会话根本没进「设密码」那条路,继续调 password/add 是白费劲 ——
// 必须明确报错并把「想要的页型」一起带出来。
func TestSubmitOTP_UnexpectedPageTypeAfterOTPOnPasswordSet(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinuePageType: "email_otp_verification",
		ContinueMode:     ModePasswordlessLogin,
		ValidatePageType: "about_you",
	})
	defer srv.Close()

	st, err := StartPasswordSet(Config{
		Email:    "user@example.com",
		Password: "new-password-123",
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("StartPasswordSet() error = %v", err)
	}

	_, err = st.SubmitOTP("123456")
	if err == nil {
		t.Fatal("SubmitOTP() error = nil, want an unexpected page type error")
	}
	want := `unexpected page type "about_you" after otp (want "reset_password_new_password")`
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want it to contain %q", err, want)
	}
	// 页型不对就不该设密码:那一步会 409。
	if joined := log.joined(); strings.Contains(joined, "/api/accounts/password/add") {
		t.Fatalf("calls %q must not add the password after an unexpected page type", joined)
	}
}

// TestLogin_MFAUsesFactorIDFromChallenge MFA 挑战可能换因子:
// issue_challenge 返回的因子 id 才是这一步真正能用的那个,
// 必须用它去调 mfa/verify —— 用 password/verify 里那个旧 id 会被服务端拒。
func TestLogin_MFAUsesFactorIDFromChallenge(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinuePageType:     "login_password",
		MFAFactorID:          "factor-1",
		MFAChallengeFactorID: "factor-2",
	})
	defer srv.Close()

	const secret = "VLMFXLRW6ANZ3WCEKOXHWRVM3H2Y4IF2"
	st, err := Login(Config{
		Email:      "user@example.com",
		Password:   "pwd",
		TOTPSecret: secret,
		BaseURL:    srv.URL,
	})
	if err != nil {
		t.Fatalf("Login() error = %v", err)
	}
	if st.Stage() != StageDone {
		t.Fatalf("stage = %s, want done", st.Stage())
	}

	// 发挑战时用的还是 password/verify 给的那个因子。
	if body := log.lastBody("/api/accounts/mfa/issue_challenge"); !strings.Contains(body, `"id":"factor-1"`) {
		t.Fatalf("issue_challenge body = %q, want the factor id from password/verify", body)
	}
	// 校验时必须换成挑战给的那个因子。
	verifyBody := log.lastBody("/api/accounts/mfa/verify")
	if !strings.Contains(verifyBody, `"id":"factor-2"`) {
		t.Fatalf("mfa/verify body = %q, want the factor id from the challenge", verifyBody)
	}
	if strings.Contains(verifyBody, `"id":"factor-1"`) {
		t.Fatalf("mfa/verify body = %q, want it not to use the stale factor id", verifyBody)
	}
}

// TestSubmitOTP_TokenExchangeFailureFails 注册路径:换 token 失败必须报错。
//
// 账号已经建好了,但拿不到 token —— 调用方需要知道「注册没走完」,
// 不能返回一个看起来成功的 State。
func TestSubmitOTP_TokenExchangeFailureFails(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{TokenExchangeFails: true})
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
	if err == nil {
		t.Fatal("SubmitOTP() error = nil, want the token exchange failure")
	}
	if !strings.Contains(err.Error(), "exchange token") {
		t.Fatalf("error = %v, want it to mention the token exchange", err)
	}
	if !strings.Contains(err.Error(), "invalid_grant") {
		t.Fatalf("error = %v, want it to mention the server side error code", err)
	}
	// 没换到 token 就不能算完成。
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP", st.Stage())
	}
	if st.Tokens() != nil {
		t.Fatalf("tokens = %#v, want nil after a failed exchange", st.Tokens())
	}
}

// TestSubmitOTP_TokenExchangeFailureIsWarningOnPasswordSet 设/改密码路径:
// 换 token 失败只降级成一条 warning —— 密码**已经设上了**(password/add 成功),
// 账号是能用的,不该把整个流程判死。
func TestSubmitOTP_TokenExchangeFailureIsWarningOnPasswordSet(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{
		ContinuePageType:   "email_otp_verification",
		ContinueMode:       ModePasswordlessLogin,
		ValidatePageType:   "reset_password_new_password",
		TokenExchangeFails: true,
	})
	defer srv.Close()

	st, err := StartPasswordSet(Config{
		Email:    "user@example.com",
		Password: "new-password-123",
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("StartPasswordSet() error = %v", err)
	}

	st, err = st.SubmitOTP("123456")
	if err != nil {
		t.Fatalf("SubmitOTP() error = %v, want the exchange failure to be downgraded to a warning", err)
	}
	if st.Stage() != StageDone {
		t.Fatalf("stage = %v, want StageDone", st.Stage())
	}
	// 密码真的设上了:password/add 被调过了。
	if joined := log.joined(); !strings.Contains(joined, "/api/accounts/password/add") {
		t.Fatalf("calls %q missing %q", joined, "/api/accounts/password/add")
	}
	// 换不到 token 就真的没有 token。
	if st.Tokens() != nil {
		t.Fatalf("tokens = %#v, want nil after a failed exchange", st.Tokens())
	}
	// 但失败必须以 warning 的形式报出来,不能被吞掉。
	warnings := st.Warnings()
	found := false
	for _, w := range warnings {
		if strings.Contains(w, "exchange token after password set") {
			found = true
			if !strings.Contains(w, "invalid_grant") {
				t.Fatalf("warning = %q, want it to mention the server side error code", w)
			}
		}
	}
	if !found {
		t.Fatalf("warnings = %q, want one about the failed token exchange", warnings)
	}
}

// TestSubmitOTP_PasswordPhaseFailureKeepsFirstPhaseTokens 两段注册:
// 第二段(设密码)起不来时,第一段(注册 + 换 token)的成果不能丢 ——
// 账号已经建好了,那组 token 还能用(可以走验证码登录)。
//
// 所以 SubmitOTP 必须把**第一段的 State**和错误一起返回:
// 只返回错误就等于把已经拿到的凭据扔了,调用方只能从头再来一遍。
func TestSubmitOTP_PasswordPhaseFailureKeepsFirstPhaseTokens(t *testing.T) {
	log := newRequestLog()
	// 第二次 authorize/continue(设密码那一段)返回一个没见过的页型,
	// StartPasswordSet 因此起不来。
	srv := fakeServer(t, log, fakeOptions{
		NthContinueCall:     2,
		NthContinuePageType: "mystery_page",
	})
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

	st, err = st.SubmitOTP("123456")
	if err == nil {
		t.Fatal("SubmitOTP() error = nil, want the password phase to fail")
	}
	if !strings.Contains(err.Error(), "start password set") {
		t.Fatalf("error = %v, want it to mention the password set phase", err)
	}
	if st == nil {
		t.Fatal("SubmitOTP() state = nil, want the first phase's state to be returned with the error")
	}
	tok := st.Tokens()
	if tok == nil {
		t.Fatalf("tokens = nil, want the first phase's tokens to survive the failure")
	}
	if tok.AccessToken != "AT" {
		t.Fatalf("access token = %q, want %q", tok.AccessToken, "AT")
	}
	if tok.RefreshToken != "RT" {
		t.Fatalf("refresh token = %q, want %q", tok.RefreshToken, "RT")
	}
}

// TestSubmitOTP_SecondSubmitFailsLocally 验证码是一次性的:
// 校验通过之后(哪怕后面建号/换 token 失败)码就废了,
// 第二次提交同一个码必须在**本地**被挡住 ——
// 打到服务端只会拿到一个 409 invalid_state,让人误以为是会话坏了。
func TestSubmitOTP_SecondSubmitFailsLocally(t *testing.T) {
	log := newRequestLog()
	// 换 token 失败:第一次提交在校验码之后就挂了(码已经废了),
	// 调用方很自然会想「再试一次」—— 那时码早没了。
	srv := fakeServer(t, log, fakeOptions{TokenExchangeFails: true})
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
	if err == nil {
		t.Fatal("SubmitOTP() error = nil, want the token exchange failure")
	}
	if st.Stage() != StageNeedOTP {
		t.Fatalf("stage = %v, want StageNeedOTP (the flow is still unfinished)", st.Stage())
	}
	if n := log.count("/api/accounts/email-otp/validate"); n != 1 {
		t.Fatalf("email-otp/validate called %d times after the first submit, want 1", n)
	}

	// 第二次提交:必须在本地就失败。
	_, err = st.SubmitOTP("123456")
	if err == nil {
		t.Fatal("SubmitOTP() error = nil, want the already-used guard to fire")
	}
	if !strings.Contains(err.Error(), "already used") {
		t.Fatalf("error = %v, want it to mention that the code was already used", err)
	}
	// 服务端不能再收到一次校验请求。
	if n := log.count("/api/accounts/email-otp/validate"); n != 1 {
		t.Fatalf("email-otp/validate called %d times, want exactly 1 (the retry must fail locally)", n)
	}
}

// TestDeviceIDGivenIsUsedAsIs 指定的设备 id 必须**真的被用上**,
// 不能被 auth 客户端自动生成的 UUID 顶掉 —— 否则运营指定的设备 id 就白指定了。
func TestDeviceIDGivenIsUsedAsIs(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{})
	defer srv.Close()

	const want = "device-fixed-1"
	st, err := Start(Config{
		Email:    "user@example.com",
		DeviceID: want,
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if got := st.DeviceID(); got != want {
		t.Fatalf("DeviceID() = %q, want %q (the given id must not be replaced)", got, want)
	}
}

// TestDeviceIDAutoGeneratedWhenEmpty 没给设备 id 时,auth 客户端会自己生成一个 UUID。
// DeviceID() 必须返回**那个生效值**,而不是 cfg 里的空串 ——
// 读错了运营就拿不到设备 id(导入文件的 device_id 那一栏还是得手填)。
func TestDeviceIDAutoGeneratedWhenEmpty(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{})
	defer srv.Close()

	st, err := Start(Config{
		Email:   "user@example.com",
		BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	got := st.DeviceID()
	if got == "" {
		t.Fatal("DeviceID() = \"\", want the auto-generated one (not the empty cfg value)")
	}
	if len(got) != 36 {
		t.Fatalf("DeviceID() = %q, want a 36-char UUID", got)
	}
	if n := strings.Count(got, "-"); n != 4 {
		t.Fatalf("DeviceID() = %q, want a UUID with 4 dashes", got)
	}
}

// TestDeviceIDSameAcrossPasswordPhase 两段式注册(注册 → 设密码)全程必须是
// **同一个**设备 id:第二段是另起的一条会话(另一个客户端),
// 不把第一段的设备 id 带过去,它会自己生成一个新的 ⇒ 同一个账号两个设备 id,
// 运营手上拿到哪个都不对。
func TestDeviceIDSameAcrossPasswordPhase(t *testing.T) {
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
	first := st.DeviceID()
	if first == "" {
		t.Fatal("DeviceID() = \"\", want a non-empty id before the password phase")
	}

	// 第一段:注册(校验码 → 建号 → 换 token)之后进入第二段(设密码)。
	st, err = st.SubmitOTP("123456")
	if err != nil {
		t.Fatalf("SubmitOTP() error = %v", err)
	}
	second := st.DeviceID()
	if second != first {
		t.Fatalf("DeviceID() = %q after the password phase, want %q (both phases must use the same device id)", second, first)
	}
}

// TestDeviceIDGoesUpstream 交出去的设备 id 必须**就是发到上游的那一个**:
// authorize 请求的 device_id 查询参数 == DeviceID()。
func TestDeviceIDGoesUpstream(t *testing.T) {
	log := newRequestLog()
	srv := fakeServer(t, log, fakeOptions{})
	defer srv.Close()

	const want = "device-fixed-upstream"
	st, err := Start(Config{
		Email:    "user@example.com",
		DeviceID: want,
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	got := log.queryValue("/api/accounts/authorize", "device_id")
	if got != want {
		t.Fatalf("authorize's device_id = %q, want %q", got, want)
	}
	if got != st.DeviceID() {
		t.Fatalf("authorize's device_id = %q, want the same as DeviceID() = %q", got, st.DeviceID())
	}
}

// TestDeviceIDNilState nil 的 State 上调 DeviceID 不能 panic。
func TestDeviceIDNilState(t *testing.T) {
	var st *State
	if got := st.DeviceID(); got != "" {
		t.Fatalf("DeviceID() = %q on a nil state, want \"\"", got)
	}
}
