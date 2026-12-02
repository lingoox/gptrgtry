package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gptrgtry/internal/auth"
	"gptrgtry/internal/register"
)

// writePool 写一个临时的邮箱清单,内容由调用方给。
func writePool(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "outlook.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write pool file: %v", err)
	}
	return path
}

// entryCalls 记录注册/登录入口被调用的情况。
type entryCalls struct {
	startCalls         int
	loginCalls         int
	loginWithCodeCalls int
	startCfg           register.Config
	loginCfg           register.Config
	loginWithCodeCfg   register.Config
}

// stubEntryPoints 把注册/登录入口换成假实现,返回调用记录器。
//
// 假实现总是返回错误,这样 run() 会在真正联网之前停住,
// 测试只要看「调用了哪个入口」就行。
func stubEntryPoints(t *testing.T) *entryCalls {
	t.Helper()
	calls := &entryCalls{}
	origStart, origLogin, origLoginWithCode := registerStart, registerLogin, registerLoginWithCode
	t.Cleanup(func() {
		registerStart = origStart
		registerLogin = origLogin
		registerLoginWithCode = origLoginWithCode
	})
	registerStart = func(cfg register.Config) (*register.State, error) {
		calls.startCalls++
		calls.startCfg = cfg
		return nil, errors.New("stub: register.Start")
	}
	registerLogin = func(cfg register.Config) (*register.State, error) {
		calls.loginCalls++
		calls.loginCfg = cfg
		return nil, errors.New("stub: register.Login")
	}
	registerLoginWithCode = func(cfg register.Config) (*register.State, error) {
		calls.loginWithCodeCalls++
		calls.loginWithCodeCfg = cfg
		return nil, errors.New("stub: register.LoginWithCode")
	}
	return calls
}

// TestBuildProvider_ParsesLine 解析清单里的一行,填好邮箱与 graph 凭据。
func TestBuildProvider_ParsesLine(t *testing.T) {
	path := writePool(t, "user@example.com----pwd----client-id----refresh-token\n")

	provider, params, err := buildProvider(path, 0)
	if err != nil {
		t.Fatalf("buildProvider() error = %v", err)
	}
	if provider == nil {
		t.Fatal("buildProvider() provider = nil, want a provider")
	}
	if params.Email != "user@example.com" {
		t.Errorf("params.Email = %q, want %q", params.Email, "user@example.com")
	}
	if params.ClientID != "client-id" {
		t.Errorf("params.ClientID = %q, want %q", params.ClientID, "client-id")
	}
	if params.RefreshToken != "refresh-token" {
		t.Errorf("params.RefreshToken = %q, want %q", params.RefreshToken, "refresh-token")
	}
}

// TestBuildProvider_NoFile 没有清单时返回空 provider,不报错。
func TestBuildProvider_NoFile(t *testing.T) {
	provider, params, err := buildProvider("", 0)
	if err != nil {
		t.Fatalf("buildProvider() error = %v", err)
	}
	if provider != nil {
		t.Error("buildProvider() provider != nil, want nil without a mail file")
	}
	if params.Email != "" || params.ClientID != "" || params.RefreshToken != "" {
		t.Errorf("params = %#v, want zero params without a mail file", params)
	}
}

// TestBuildProvider_ShortLine 字段不足四段的行要报错。
func TestBuildProvider_ShortLine(t *testing.T) {
	path := writePool(t, "user@example.com----pwd----client-id\n")

	_, _, err := buildProvider(path, 0)
	if err == nil {
		t.Fatal("buildProvider() error = nil, want an error for a short line")
	}
	if !strings.Contains(err.Error(), "email----password----client_id----refresh_token") {
		t.Errorf("buildProvider() error = %v, want it to mention the expected line format", err)
	}
}

// TestBuildProvider_ExtraFieldRejected 多于四段的行也要报错:
// 多一段会让 client_id/refresh_token 错位。
func TestBuildProvider_ExtraFieldRejected(t *testing.T) {
	path := writePool(t, "user@example.com----pwd----client-id----refresh-token----extra\n")

	_, _, err := buildProvider(path, 0)
	if err == nil {
		t.Fatal("buildProvider() error = nil, want an error for a line with five fields")
	}
	if !strings.Contains(err.Error(), "email----password----client_id----refresh_token") {
		t.Errorf("buildProvider() error = %v, want it to mention the expected line format", err)
	}
}

// TestBuildProvider_IndexOutOfRange 下标越界要报错。
func TestBuildProvider_IndexOutOfRange(t *testing.T) {
	path := writePool(t, "user@example.com----pwd----client-id----refresh-token\n")

	if _, _, err := buildProvider(path, 1); err == nil {
		t.Error("buildProvider() error = nil, want an error for an out of range index")
	}
	if _, _, err := buildProvider(path, -1); err == nil {
		t.Error("buildProvider() error = nil, want an error for a negative index")
	}
}

// TestBuildProvider_SkipsBlankLines 空行不算一行。
func TestBuildProvider_SkipsBlankLines(t *testing.T) {
	path := writePool(t, "\nuser@example.com----pwd----client-id----refresh-token\n\n")

	_, params, err := buildProvider(path, 0)
	if err != nil {
		t.Fatalf("buildProvider() error = %v", err)
	}
	if params.Email != "user@example.com" {
		t.Errorf("params.Email = %q, want %q", params.Email, "user@example.com")
	}
}

// TestResolveLoginMode 有账号密码就用密码登录,没给就用邮箱验证码登录。
func TestResolveLoginMode(t *testing.T) {
	cases := []struct {
		name     string
		password string
		want     loginMode
	}{
		{name: "with password", password: "pwd-123", want: loginModePassword},
		{name: "without password", password: "", want: loginModePasswordless},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := options{email: "user@example.com", password: tc.password}
			if got := o.resolveLoginMode(); got != tc.want {
				t.Errorf("resolveLoginMode() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRun_LoginActionCallsLogin -login 必须走 register.Login。
//
// 这条是计划修订 A1 的回归护栏:把 run() 改回无条件 register.Start,这里就会红。
func TestRun_LoginActionCallsLogin(t *testing.T) {
	calls := stubEntryPoints(t)

	err := run(options{doLogin: true, email: "user@example.com", password: "pwd"})
	if err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.loginCalls != 1 {
		t.Errorf("register.Login called %d times, want 1", calls.loginCalls)
	}
	if calls.startCalls != 0 {
		t.Errorf("register.Start called %d times, want 0", calls.startCalls)
	}
}

// TestRun_RegisterActionCallsStart 注册(以及默认动作)必须走 register.Start。
func TestRun_RegisterActionCallsStart(t *testing.T) {
	cases := []struct {
		name string
		o    options
	}{
		{name: "explicit register", o: options{doRegister: true, email: "user@example.com", code: "123456"}},
		{name: "default action", o: options{email: "user@example.com", code: "123456"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := stubEntryPoints(t)

			err := run(tc.o)
			if err == nil {
				t.Fatal("run() error = nil, want the stub error")
			}
			if calls.startCalls != 1 {
				t.Errorf("register.Start called %d times, want 1", calls.startCalls)
			}
			if calls.loginCalls != 0 {
				t.Errorf("register.Login called %d times, want 0", calls.loginCalls)
			}
		})
	}
}

// TestLogin_PasswordlessPathUsesCodeLogin 登录没给账号密码时走邮箱验证码登录,
// 不碰密码登录入口。
func TestLogin_PasswordlessPathUsesCodeLogin(t *testing.T) {
	calls := stubEntryPoints(t)

	err := run(options{doLogin: true, email: "user@example.com"})
	if err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.loginWithCodeCalls != 1 {
		t.Errorf("register.LoginWithCode called %d times, want 1", calls.loginWithCodeCalls)
	}
	if calls.loginCalls != 0 {
		t.Errorf("register.Login called %d times, want 0", calls.loginCalls)
	}
	if calls.startCalls != 0 {
		t.Errorf("register.Start called %d times, want 0", calls.startCalls)
	}
}

// TestLogin_PasswordPathUsesPasswordLogin 给了账号密码时走密码登录。
func TestLogin_PasswordPathUsesPasswordLogin(t *testing.T) {
	calls := stubEntryPoints(t)

	err := run(options{doLogin: true, email: "user@example.com", password: "pwd-123"})
	if err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.loginCalls != 1 {
		t.Errorf("register.Login called %d times, want 1", calls.loginCalls)
	}
	if calls.loginWithCodeCalls != 0 {
		t.Errorf("register.LoginWithCode called %d times, want 0", calls.loginWithCodeCalls)
	}
}

// TestPoolPasswordIsNotTheAccountPassword 邮箱清单第 2 段是**邮箱本身**的密码,
// 永远不能当成 OpenAI 账号密码用 —— 注册与登录两条路都不许把它传下去。
func TestPoolPasswordIsNotTheAccountPassword(t *testing.T) {
	path := writePool(t, "user@example.com----mailbox-secret----client-id----refresh-token\n")
	calls := stubEntryPoints(t)

	err := run(options{email: "user@example.com", mailFile: path})
	if err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.startCalls != 1 {
		t.Fatalf("register.Start called %d times, want 1", calls.startCalls)
	}
	if calls.startCfg.Password != "" {
		t.Errorf("register config password = %q, want empty (the pool password is the mailbox's own)", calls.startCfg.Password)
	}

	calls = stubEntryPoints(t)
	err = run(options{doLogin: true, email: "user@example.com", mailFile: path})
	if err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.loginWithCodeCalls != 1 {
		t.Fatalf("register.LoginWithCode called %d times, want 1", calls.loginWithCodeCalls)
	}
	if calls.loginWithCodeCfg.Password != "" {
		t.Errorf("register config password = %q, want empty (the pool password is the mailbox's own)", calls.loginWithCodeCfg.Password)
	}
}

// TestLogin_PasswordPathFallsBackToCodeLogin 服务端把这次登录导向验证码登录时,
// CLI 要自动改走 passwordless 路径(用户给了 -password 也照样能登录)。
func TestLogin_PasswordPathFallsBackToCodeLogin(t *testing.T) {
	calls := stubEntryPoints(t)
	registerLogin = func(cfg register.Config) (*register.State, error) {
		calls.loginCalls++
		calls.loginCfg = cfg
		return nil, fmt.Errorf("stub: %w", register.ErrPasswordlessLogin)
	}

	var runErr error
	_, stderr := captureStdoutStderr(t, func() {
		runErr = run(options{doLogin: true, email: "user@example.com", password: "pwd-123"})
	})
	if runErr == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.loginCalls != 1 {
		t.Fatalf("register.Login called %d times, want 1", calls.loginCalls)
	}
	if calls.loginWithCodeCalls != 1 {
		t.Fatalf("register.LoginWithCode called %d times, want 1", calls.loginWithCodeCalls)
	}
	if !strings.Contains(stderr, "switching to the passwordless login path") {
		t.Errorf("stderr = %q, want it to explain the switch to the passwordless path", stderr)
	}
}

// fakeAuthServer 模拟 auth.openai.com 的 passwordless 登录链路。
//
// 服务端把这次登录导向验证码登录(mode=passwordless_login),
// 校验通过后 continue_url 里直接带 OAuth code。
func fakeAuthServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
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
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/email-verification?auth_page=BQ","method":"GET","page":{"type":"email_otp_verification","payload":{"email_verification_mode":"passwordless_login"}}}`)
		case path == "/api/accounts/passwordless/send-otp":
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"continue_url":"https://auth.openai.com/email-verification?auth_page=CS","method":"GET","page":{"type":"email_otp_verification","payload":{"email_verification_mode":"passwordless_login"}}}`)
		case path == "/api/accounts/email-otp/validate":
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

// TestLogin_PasswordPathContinuesOnSameSession 服务端把这次密码登录导向验证码登录时,
// CLI 必须在**同一条会话**上继续 —— 不能另起一条 authorize/continue:
// 服务端会对同一个邮箱发两次码,而这个出口 IP 被限流(抓包 §7.7/§9.6)。
func TestLogin_PasswordPathContinuesOnSameSession(t *testing.T) {
	srv := fakeAuthServer(t)
	defer srv.Close()

	calls := stubEntryPoints(t)
	registerLogin = func(cfg register.Config) (*register.State, error) {
		calls.loginCalls++
		calls.loginCfg = cfg
		cfg.BaseURL = srv.URL
		return register.Login(cfg)
	}

	var runErr error
	stdout, stderr := captureStdoutStderr(t, func() {
		runErr = run(options{doLogin: true, email: "user@example.com", password: "pwd-123", code: "123456"})
	})
	if runErr != nil {
		t.Fatalf("run() error = %v, want the flow to continue on the same session", runErr)
	}
	if calls.loginCalls != 1 {
		t.Fatalf("register.Login called %d times, want 1", calls.loginCalls)
	}
	if calls.loginWithCodeCalls != 0 {
		t.Fatalf("register.LoginWithCode called %d times, want 0 (the same session must be reused)", calls.loginWithCodeCalls)
	}
	if !strings.Contains(stdout, "access_token : AT") {
		t.Fatalf("stdout = %q, want the token to be printed", stdout)
	}
	if !strings.Contains(stderr, "same session") {
		t.Fatalf("stderr = %q, want it to explain that the flow continues on the same session", stderr)
	}
}

// captureStdoutStderr 跑 fn,返回它写到标准输出与标准错误的内容。
func captureStdoutStderr(t *testing.T, fn func()) (string, string) {
	t.Helper()
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	origOut, origErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = outW, errW
	// 必须 defer 还原:fn 里一旦 panic,标准输出会一直指着这个 pipe,
	// 后面的测试拿到的输出就全乱了。
	defer func() { os.Stdout, os.Stderr = origOut, origErr }()
	outCh := make(chan string, 1)
	errCh := make(chan string, 1)
	go func() {
		raw, _ := io.ReadAll(outR)
		outCh <- string(raw)
	}()
	go func() {
		raw, _ := io.ReadAll(errR)
		errCh <- string(raw)
	}()
	fn()
	os.Stdout, os.Stderr = origOut, origErr
	outW.Close()
	errW.Close()
	return <-outCh, <-errCh
}

// TestRun_LoginUsesFlagPassword 命令行给的账号密码要传给 register.Login。
func TestRun_LoginUsesFlagPassword(t *testing.T) {
	path := writePool(t, "user@example.com----pwd----client-id----refresh-token\n")
	calls := stubEntryPoints(t)

	err := run(options{doLogin: true, email: "user@example.com", password: "flag-pwd", mailFile: path})
	if err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.loginCalls != 1 {
		t.Fatalf("register.Login called %d times, want 1", calls.loginCalls)
	}
	if calls.loginCfg.Password != "flag-pwd" {
		t.Errorf("config password = %q, want %q from the flag", calls.loginCfg.Password, "flag-pwd")
	}
}

// TestRun_PassesNameAndBirthdate 名字与出生日期必须显式传下去。
func TestRun_PassesNameAndBirthdate(t *testing.T) {
	calls := stubEntryPoints(t)

	err := run(options{email: "user@example.com", code: "123456", name: "Zhang San", birthdate: "1990-02-03"})
	if err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.startCfg.Name != "Zhang San" {
		t.Errorf("config name = %q, want %q", calls.startCfg.Name, "Zhang San")
	}
	if calls.startCfg.Birthdate != "1990-02-03" {
		t.Errorf("config birthdate = %q, want %q", calls.startCfg.Birthdate, "1990-02-03")
	}
}

// TestRun_PoolEmailMismatchIsFatal 清单里的邮箱与 -email 不一致时要直接报错。
func TestRun_PoolEmailMismatchIsFatal(t *testing.T) {
	path := writePool(t, "other@example.com----pwd----client-id----refresh-token\n")
	calls := stubEntryPoints(t)

	err := run(options{email: "user@example.com", mailFile: path})
	if err == nil {
		t.Fatal("run() error = nil, want an error for a mismatched pool entry")
	}
	if !strings.Contains(err.Error(), "other@example.com") || !strings.Contains(err.Error(), "user@example.com") {
		t.Errorf("run() error = %v, want it to name both addresses", err)
	}
	if calls.startCalls != 0 || calls.loginCalls != 0 {
		t.Errorf("entry points called (start=%d login=%d), want none", calls.startCalls, calls.loginCalls)
	}
}

// TestValidate_LoginAndRegister 同时给 -login 和 -register 要报错。
func TestValidate_LoginAndRegister(t *testing.T) {
	o := options{doLogin: true, doRegister: true, email: "user@example.com"}
	err := o.validate()
	if err == nil {
		t.Fatal("validate() error = nil, want an error for -login with -register")
	}
	if !strings.Contains(err.Error(), "mutually exclusive") {
		t.Errorf("validate() error = %v, want it to mention mutual exclusion", err)
	}
}

// TestValidate_RequiresEmail 邮箱必须给。
func TestValidate_RequiresEmail(t *testing.T) {
	o := options{doRegister: true}
	err := o.validate()
	if err == nil {
		t.Fatal("validate() error = nil, want an error for a missing email")
	}
	if !strings.Contains(err.Error(), "-email is required") {
		t.Errorf("validate() error = %v, want it to mention the missing email", err)
	}
}

// TestValidate_MailIndexRequiresMailFile 给了 -mail-index 就必须给 -mail-file。
func TestValidate_MailIndexRequiresMailFile(t *testing.T) {
	o := options{email: "user@example.com", mailIndex: 3, mailIndexSet: true}
	err := o.validate()
	if err == nil {
		t.Fatal("validate() error = nil, want an error for -mail-index without -mail-file")
	}
	if !strings.Contains(err.Error(), "-mail-index requires -mail-file") {
		t.Errorf("validate() error = %v, want it to mention the missing -mail-file", err)
	}
}

// TestParseFlags_MailIndexWithoutMailFile 命令行层同样要拒绝。
func TestParseFlags_MailIndexWithoutMailFile(t *testing.T) {
	clearNetworkEnv(t)
	opts, err := parseFlags([]string{"-email", "user@example.com", "-mail-index", "3"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags() error = %v", err)
	}
	if !opts.mailIndexSet {
		t.Fatal("opts.mailIndexSet = false, want true for an explicit -mail-index")
	}
	if err := opts.validate(); err == nil {
		t.Fatal("validate() error = nil, want an error for -mail-index without -mail-file")
	}
}

// TestResolveAction_DefaultsToRegister 两个 flag 都不给时默认注册。
func TestResolveAction_DefaultsToRegister(t *testing.T) {
	o := options{email: "user@example.com"}
	if got := o.resolveAction(); got != actionRegister {
		t.Errorf("resolveAction() = %v, want actionRegister", got)
	}
}

// TestResolveAction_Login 给了 -login 就是登录。
func TestResolveAction_Login(t *testing.T) {
	o := options{doLogin: true, email: "user@example.com"}
	if got := o.resolveAction(); got != actionLogin {
		t.Errorf("resolveAction() = %v, want actionLogin", got)
	}
}

// TestParseFlags_LoginAndRegisterRejected 命令行层也要拒绝 -login 与 -register 同时给。
func TestParseFlags_LoginAndRegisterRejected(t *testing.T) {
	clearNetworkEnv(t)
	opts, err := parseFlags([]string{"-login", "-register", "-email", "user@example.com"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags() error = %v", err)
	}
	if err := opts.validate(); err == nil {
		t.Fatal("validate() error = nil, want an error for -login with -register")
	}
}

// TestParseFlags_Defaults 确认 flag 的默认值与名字都对得上。
func TestParseFlags_Defaults(t *testing.T) {
	// ⚠️ 旗标的默认值来自环境变量 ⇒ 运营机器上的 OPENAI_REFRESH_TOKEN
	// 会让默认动作从「注册」变成「refresh」⇒ 这条测试要跟环境无关。
	clearNetworkEnv(t)
	opts, err := parseFlags([]string{"-email", "user@example.com"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags() error = %v", err)
	}
	if opts.name != "Test User" {
		t.Errorf("name = %q, want %q", opts.name, "Test User")
	}
	if opts.birthdate != "1996-11-30" {
		t.Errorf("birthdate = %q, want %q", opts.birthdate, "1996-11-30")
	}
	// -mail-index 的默认是 7:号池里 index < 7 的号已经弃用了,
	// 默认值不该指向一个已弃用的号。
	if opts.mailIndex != defaultMailIndex {
		t.Errorf("mailIndex = %d, want %d", opts.mailIndex, defaultMailIndex)
	}
	if opts.mailIndexSet {
		t.Error("mailIndexSet = true, want false when -mail-index is not given")
	}
	if opts.skipSO || opts.asJSON || opts.doLogin || opts.doRegister {
		t.Errorf("boolean flags = %#v, want all false by default", opts)
	}
	if got := opts.resolveAction(); got != actionRegister {
		t.Errorf("resolveAction() = %v, want actionRegister", got)
	}
}

// TestParseFlags_ProxyDefaultsToEnv -proxy 默认取 OPENAI_PROXY 环境变量。
func TestParseFlags_ProxyDefaultsToEnv(t *testing.T) {
	t.Setenv("OPENAI_PROXY", "http://127.0.0.1:7890")

	opts, err := parseFlags([]string{"-email", "user@example.com"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags() error = %v", err)
	}
	if opts.proxy != "http://127.0.0.1:7890" {
		t.Errorf("proxy = %q, want %q from OPENAI_PROXY", opts.proxy, "http://127.0.0.1:7890")
	}

	// 显式给的 -proxy 优先于环境变量。
	opts, err = parseFlags([]string{"-email", "user@example.com", "-proxy", "http://explicit:1080"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags() error = %v", err)
	}
	if opts.proxy != "http://explicit:1080" {
		t.Errorf("proxy = %q, want %q from the flag", opts.proxy, "http://explicit:1080")
	}
}

// TestExitCode_UnknownFlagPrintedOnce 未知的 flag 只报一次错。
func TestExitCode_UnknownFlagPrintedOnce(t *testing.T) {
	clearNetworkEnv(t)
	var buf bytes.Buffer

	code := exitCode([]string{"-nope"}, &buf)
	if code != 1 {
		t.Errorf("exitCode() = %d, want 1", code)
	}
	if n := strings.Count(buf.String(), "flag provided but not defined"); n != 1 {
		t.Errorf("bad flag message printed %d times, want 1 (output: %q)", n, buf.String())
	}
}

// TestExitCode_HelpExitsWithTwo -h 打印用法后退出码是 2。
func TestExitCode_HelpExitsWithTwo(t *testing.T) {
	clearNetworkEnv(t)
	var buf bytes.Buffer

	code := exitCode([]string{"-h"}, &buf)
	if code != 2 {
		t.Errorf("exitCode() = %d, want 2", code)
	}
	if !strings.Contains(buf.String(), "-mail-file") {
		t.Errorf("usage output = %q, want it to list the flags", buf.String())
	}
}

// TestExitCode_ValidationError 校验失败时退出码是 1,错误只报一次。
func TestExitCode_ValidationError(t *testing.T) {
	clearNetworkEnv(t)
	var buf bytes.Buffer

	code := exitCode([]string{"-login", "-register", "-email", "user@example.com"}, &buf)
	if code != 1 {
		t.Errorf("exitCode() = %d, want 1", code)
	}
	if n := strings.Count(buf.String(), "mutually exclusive"); n != 1 {
		t.Errorf("error printed %d times, want 1 (output: %q)", n, buf.String())
	}
}

// testToken 造一组占位 token(不是真凭据)。
func testToken() *auth.TokenResponse {
	return &auth.TokenResponse{
		AccessToken:  "test-access-token",
		RefreshToken: "test-refresh-token",
		IDToken:      "test-id-token",
	}
}

// networkEnvVars 是**会让 run() 发出真实网络请求**的环境变量。
//
// ⚠️ 为什么要有这张表:旗标的默认值来自环境变量(见 parseFlags),
// 而 run() 拿到非空的 refreshToken 就走 refresh 分支 —— **真的**拿它去
// auth.openai.com 换 token(服务端会**轮换并作废**旧的 ⇒ 那个号就废了);
// 代理池(OPENAI_PROXY_FILE / OPENAI_PROXY_API)还会让 resolveProxy 去
// **探活出口 IP** ⇒ 在运营机器上跑一次 go test 就可能把人家的号搞掉。
//
// ⚠️ OPENAI_DEVICE_ID **不在这张表里** —— 它是 T2.9 要测的对象,
// 而且它只服务 -image,注册链路根本不看它。
var networkEnvVars = []string{
	"OPENAI_REFRESH_TOKEN",
	"OPENAI_ACCESS_TOKEN",
	"OPENAI_PROXY",
	"OPENAI_MAIL_PROXY",
	"OPENAI_PROXY_FILE",
	"OPENAI_PROXY_API",
	"OPENAI_PROXY_API_TOKEN",
	"OPENAI_PROXY_STICKY",
	"OPENAI_PROXY_TOKEN",
	"OPENAI_PASSWORD",
	"OPENAI_TOTP_SECRET",
}

// clearNetworkEnv 把会让 run() 发出真实网络请求的环境变量清空。
//
// ⚠️ t.Setenv 不能用在 parallel 测试里 —— 本包没有一个测试是 parallel 的。
func clearNetworkEnv(t *testing.T) {
	t.Helper()
	for _, key := range networkEnvVars {
		t.Setenv(key, "")
	}
}

// parseFlagsOffline 解析命令行参数,并保证解析出来的 options **不会**发网络请求。
//
// ⚠️ 必须**先**清环境变量再调 parseFlags:旗标的默认值是在
// **注册旗标那一刻**读的环境变量,清晚了就来不及了。
//
// ⚠️ 解析完还有一道自证(refresh token / 代理池必须是空的):
// 以后有人新加一个 env 默认值、忘了加进 networkEnvVars,这里当场红。
func parseFlagsOffline(t *testing.T, args []string) *options {
	t.Helper()
	clearNetworkEnv(t)
	opts, err := parseFlags(args, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags() error = %v", err)
	}
	if opts.refreshToken != "" {
		t.Fatalf("opts.refreshToken = %q, want empty (the env must not leak into the tests)", opts.refreshToken)
	}
	if opts.proxyFile != "" || opts.proxyAPI != "" || opts.proxySticky != "" || opts.proxy != "" {
		t.Fatalf("proxy sources = %q/%q/%q/%q, want all empty (the env must not leak into the tests)",
			opts.proxyFile, opts.proxyAPI, opts.proxySticky, opts.proxy)
	}
	if got := opts.resolveAction(); got != actionRegister {
		t.Fatalf("resolveAction() = %v, want actionRegister (the env must not leak into the tests)", got)
	}
	return opts
}

// TestPrintTokensTextIncludesDeviceID 文本输出里要有一行设备 id,
// 且与 token 三行同在 —— 运营靠它把导入文件里的 device_id 原样填回去。
func TestPrintTokensTextIncludesDeviceID(t *testing.T) {
	var buf bytes.Buffer

	printTokensTo(&buf, testToken(), "dev-1")

	out := buf.String()
	if !strings.Contains(out, "device_id    : dev-1") {
		t.Errorf("output = %q, want it to contain the device id line", out)
	}
	for _, want := range []string{
		"access_token : test-access-token",
		"refresh_token: test-refresh-token",
		"id_token     : test-id-token",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want it to contain %q", out, want)
		}
	}
}

// TestPrintTokensJSONIncludesDeviceID JSON 输出里要有 device_id 字段,
// 且**顶层**仍有 access_token / refresh_token / id_token
// ⇒ 内嵌写法没改顶层字段名(运营的 `jq .access_token` 脚本还能用)。
func TestPrintTokensJSONIncludesDeviceID(t *testing.T) {
	var printErr error
	stdout, _ := captureStdoutStderr(t, func() {
		printErr = printTokens(testToken(), "dev-1", true)
	})
	if printErr != nil {
		t.Fatalf("printTokens() error = %v", printErr)
	}

	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout = %q, want valid JSON: %v", stdout, err)
	}
	if got["device_id"] != "dev-1" {
		t.Errorf("json device_id = %v, want %q", got["device_id"], "dev-1")
	}
	for _, key := range []string{"access_token", "refresh_token", "id_token"} {
		if _, ok := got[key]; !ok {
			t.Errorf("json top level is missing %q (output: %q)", key, stdout)
		}
	}
}

// TestPrintTokensOmitsDeviceIDWhenEmpty 设备 id 为空时**不许**出现这一行/这个键
// —— 登录、刷新、巡检都拿不到「账号注册时的那个设备 id」,打出来只会误导。
func TestPrintTokensOmitsDeviceIDWhenEmpty(t *testing.T) {
	var buf bytes.Buffer

	printTokensTo(&buf, testToken(), "")

	if strings.Contains(buf.String(), "device_id") {
		t.Errorf("output = %q, want no device id line when the device id is empty", buf.String())
	}

	var printErr error
	stdout, _ := captureStdoutStderr(t, func() {
		printErr = printTokens(testToken(), "", true)
	})
	if printErr != nil {
		t.Fatalf("printTokens() error = %v", printErr)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("stdout = %q, want valid JSON: %v", stdout, err)
	}
	if _, ok := got["device_id"]; ok {
		t.Errorf("json has a device_id key (output: %q), want none when the device id is empty", stdout)
	}
}

// TestParseFlagsDeviceIDExplicit -device-id 只有**命令行显式给了**才算数。
//
// ⚠️ 环境变量 OPENAI_DEVICE_ID 是给 -image 用的:注册跟着它走会让
// 批量注册的所有账号共用一个设备 id ⇒ 「每号一个」就破了。
func TestParseFlagsDeviceIDExplicit(t *testing.T) {
	t.Setenv("OPENAI_DEVICE_ID", "env-device-id")

	opts := parseFlagsOffline(t, []string{"-email", "user@example.com", "-device-id", "flag-device-id"})
	if !opts.deviceIDSet {
		t.Error("opts.deviceIDSet = false, want true for an explicit -device-id")
	}
	if opts.deviceID != "flag-device-id" {
		t.Errorf("opts.deviceID = %q, want %q from the flag", opts.deviceID, "flag-device-id")
	}
	if got := registerDeviceID(*opts); got != "flag-device-id" {
		t.Errorf("registerDeviceID() = %q, want %q", got, "flag-device-id")
	}

	// 没给 -device-id:哪怕环境变量里有值,也不算数。
	opts = parseFlagsOffline(t, []string{"-email", "user@example.com"})
	if opts.deviceIDSet {
		t.Error("opts.deviceIDSet = true, want false when -device-id is not given")
	}
	if got := registerDeviceID(*opts); got != "" {
		t.Errorf("registerDeviceID() = %q, want empty (the env var only serves -image)", got)
	}
}

// TestValidateManifestOnlyWithRegister -manifest 配非注册动作要报错,
// 不是静默忽略 —— 登录时那个设备 id 不是账号注册时的那个。
func TestValidateManifestOnlyWithRegister(t *testing.T) {
	o := options{doLogin: true, email: "user@example.com", manifestPath: "accounts-test.jsonl"}
	err := o.validate()
	if err == nil {
		t.Fatal("validate() error = nil, want an error for -manifest with -login")
	}
	if !strings.Contains(err.Error(), "-manifest") {
		t.Errorf("validate() error = %v, want it to mention -manifest", err)
	}

	// 注册动作下清单是合法的。
	o = options{email: "user@example.com", manifestPath: "accounts-test.jsonl"}
	if err := o.validate(); err != nil {
		t.Errorf("validate() error = %v, want nil for the register action", err)
	}
}

// TestRunPassesDeviceIDToRegister 命令行显式给了 -device-id 时,
// 注册入口收到的 register.Config.DeviceID 就是它。
//
// ⚠️ 走 parseFlagsOffline 而不是裸 parseFlags:旗标的默认值来自环境变量,
// 裸 parseFlags 会把 OPENAI_REFRESH_TOKEN 带进来 ⇒ run() 走 refresh 分支
// **真的**去换 token(服务端会作废旧的)⇒ 测试就不是离线了。
func TestRunPassesDeviceIDToRegister(t *testing.T) {
	opts := parseFlagsOffline(t, []string{"-email", "user@example.com", "-device-id", "dev-1"})
	calls := stubEntryPoints(t)

	if err := run(*opts); err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.startCalls != 1 {
		t.Fatalf("register.Start called %d times, want 1", calls.startCalls)
	}
	if calls.startCfg.DeviceID != "dev-1" {
		t.Errorf("register config device id = %q, want %q", calls.startCfg.DeviceID, "dev-1")
	}
}

// TestRunIgnoresEnvDeviceIDForRegister 环境变量里的设备 id **不许**进注册链路
// ⇒ 批量注册时每个账号仍然各有各的设备 id(每号一个)。
func TestRunIgnoresEnvDeviceIDForRegister(t *testing.T) {
	t.Setenv("OPENAI_DEVICE_ID", "env-device-id")
	opts := parseFlagsOffline(t, []string{"-email", "user@example.com"})
	calls := stubEntryPoints(t)

	if err := run(*opts); err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.startCalls != 1 {
		t.Fatalf("register.Start called %d times, want 1", calls.startCalls)
	}
	if calls.startCfg.DeviceID != "" {
		t.Errorf("register config device id = %q, want empty (the env var only serves -image)",
			calls.startCfg.DeviceID)
	}
}

// TestValidateManifestRejectedWithListProxies -manifest 配 -list-proxies 要报错。
//
// ⚠️ 为什么要单独拒:-list-proxies 落到 resolveAction() 的**默认**分支
// (actionRegister)⇒ 只判 resolveAction() 会放行;
// 但 run() 里 -list-proxies 是**最先返回**的分支 ⇒ 清单永远不会被写
// ⇒ 「给了 -manifest 却什么都没发生」,正是 L13 要避免的静默忽略。
func TestValidateManifestRejectedWithListProxies(t *testing.T) {
	o := options{listProxies: true, manifestPath: "accounts-test.jsonl"}
	err := o.validate()
	if err == nil {
		t.Fatal("validate() error = nil, want an error for -manifest with -list-proxies")
	}
	if !strings.Contains(err.Error(), "-manifest") {
		t.Errorf("validate() error = %v, want it to mention -manifest", err)
	}

	// 只给 -list-proxies(不给清单)不该报错。
	o = options{listProxies: true}
	if err := o.validate(); err != nil {
		t.Errorf("validate() error = %v, want nil for -list-proxies alone", err)
	}
}

// TestRunOfflineEnvNeutralized 测试**不许**继承能发网络请求的环境变量。
//
// ⚠️ 这条是「测试全部离线」这条硬约束的自证:
// parseFlags 把 OPENAI_REFRESH_TOKEN 当 -refresh-token 的默认值
// ⇒ run() 一看到 refreshToken 非空就走 refresh 分支,
// **真的**拿它去 auth.openai.com 换 token(服务端会**轮换并作废**旧的)
// ⇒ 在运营机器上跑一次 go test ./... 就可能把人家的号搞掉。
//
// 断言分两半:
//   - 裸 parseFlags **确实**会继承 ⇒ 证明这个坑是真的(不是假想);
//   - parseFlagsOffline 之后 refreshToken 为空、动作是注册 ⇒ 证明它被隔离了。
func TestRunOfflineEnvNeutralized(t *testing.T) {
	t.Setenv("OPENAI_REFRESH_TOKEN", "rt-from-env")
	t.Setenv("OPENAI_PROXY_FILE", "pool-from-env.txt")

	// 先证明「环境变量默认值」是真的会被继承(这就是那个坑的根因)。
	raw, err := parseFlags([]string{"-email", "user@example.com"}, io.Discard)
	if err != nil {
		t.Fatalf("parseFlags() error = %v", err)
	}
	if raw.refreshToken != "rt-from-env" {
		t.Fatalf("raw.refreshToken = %q, want %q (the env default does leak into a raw parseFlags)",
			raw.refreshToken, "rt-from-env")
	}
	if raw.resolveAction() == actionRegister {
		t.Fatalf("raw.resolveAction() = %v, want the refresh action (this is exactly the hazard)", raw.resolveAction())
	}

	// 隔离之后:refresh token 与代理池都不许在 ⇒ run() 不会发网络请求。
	opts := parseFlagsOffline(t, []string{"-email", "user@example.com"})
	if opts.refreshToken != "" {
		t.Errorf("opts.refreshToken = %q, want empty", opts.refreshToken)
	}
	if got := opts.resolveAction(); got != actionRegister {
		t.Errorf("resolveAction() = %v, want actionRegister", got)
	}
	if opts.proxyFile != "" || opts.proxyAPI != "" || opts.proxySticky != "" || opts.proxy != "" {
		t.Errorf("proxy sources = %q/%q/%q/%q, want all empty",
			opts.proxyFile, opts.proxyAPI, opts.proxySticky, opts.proxy)
	}
}
