package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	startCalls int
	loginCalls int
	startCfg   register.Config
	loginCfg   register.Config
}

// stubEntryPoints 把注册/登录入口换成假实现,返回调用记录器。
//
// 假实现总是返回错误,这样 run() 会在真正联网之前停住,
// 测试只要看「调用了哪个入口」就行。
func stubEntryPoints(t *testing.T) *entryCalls {
	t.Helper()
	calls := &entryCalls{}
	origStart, origLogin := registerStart, registerLogin
	t.Cleanup(func() {
		registerStart = origStart
		registerLogin = origLogin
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
	return calls
}

// TestBuildProvider_ParsesLine 解析清单里的一行,填好邮箱与 graph 凭据。
func TestBuildProvider_ParsesLine(t *testing.T) {
	path := writePool(t, "user@example.com----pwd----client-id----refresh-token\n")

	provider, params, password, err := buildProvider(path, 0)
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
	if password != "pwd" {
		t.Errorf("password = %q, want %q", password, "pwd")
	}
}

// TestBuildProvider_NoFile 没有清单时返回空 provider,不报错。
func TestBuildProvider_NoFile(t *testing.T) {
	provider, params, password, err := buildProvider("", 0)
	if err != nil {
		t.Fatalf("buildProvider() error = %v", err)
	}
	if provider != nil {
		t.Error("buildProvider() provider != nil, want nil without a mail file")
	}
	if params.Email != "" || params.ClientID != "" || params.RefreshToken != "" {
		t.Errorf("params = %#v, want zero params without a mail file", params)
	}
	if password != "" {
		t.Errorf("password = %q, want empty without a mail file", password)
	}
}

// TestBuildProvider_ShortLine 字段不足四段的行要报错。
func TestBuildProvider_ShortLine(t *testing.T) {
	path := writePool(t, "user@example.com----pwd----client-id\n")

	_, _, _, err := buildProvider(path, 0)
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

	_, _, _, err := buildProvider(path, 0)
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

	if _, _, _, err := buildProvider(path, 1); err == nil {
		t.Error("buildProvider() error = nil, want an error for an out of range index")
	}
	if _, _, _, err := buildProvider(path, -1); err == nil {
		t.Error("buildProvider() error = nil, want an error for a negative index")
	}
}

// TestBuildProvider_SkipsBlankLines 空行不算一行。
func TestBuildProvider_SkipsBlankLines(t *testing.T) {
	path := writePool(t, "\nuser@example.com----pwd----client-id----refresh-token\n\n")

	_, params, _, err := buildProvider(path, 0)
	if err != nil {
		t.Fatalf("buildProvider() error = %v", err)
	}
	if params.Email != "user@example.com" {
		t.Errorf("params.Email = %q, want %q", params.Email, "user@example.com")
	}
}

// TestResolvePassword 命令行密码优先,其次是清单里的密码。
func TestResolvePassword(t *testing.T) {
	cases := []struct {
		name    string
		flagPwd string
		filePwd string
		want    string
	}{
		{name: "flag wins", flagPwd: "flag-pwd", filePwd: "file-pwd", want: "flag-pwd"},
		{name: "falls back to file", flagPwd: "", filePwd: "file-pwd", want: "file-pwd"},
		{name: "both empty", flagPwd: "", filePwd: "", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolvePassword(tc.flagPwd, tc.filePwd); got != tc.want {
				t.Errorf("resolvePassword(%q, %q) = %q, want %q", tc.flagPwd, tc.filePwd, got, tc.want)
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

// TestRun_LoginWithoutPasswordFails 登录没有密码时要报错,且不碰任何入口。
func TestRun_LoginWithoutPasswordFails(t *testing.T) {
	calls := stubEntryPoints(t)

	err := run(options{doLogin: true, email: "user@example.com"})
	if err == nil {
		t.Fatal("run() error = nil, want an error for a missing password")
	}
	if !strings.Contains(err.Error(), "password") {
		t.Errorf("run() error = %v, want it to mention the missing password", err)
	}
	if calls.startCalls != 0 || calls.loginCalls != 0 {
		t.Errorf("entry points called (start=%d login=%d), want none", calls.startCalls, calls.loginCalls)
	}
}

// TestRun_LoginUsesPoolPassword 登录时密码可以来自邮箱清单。
func TestRun_LoginUsesPoolPassword(t *testing.T) {
	path := writePool(t, "user@example.com----pwd----client-id----refresh-token\n")
	calls := stubEntryPoints(t)

	err := run(options{doLogin: true, email: "user@example.com", mailFile: path})
	if err == nil {
		t.Fatal("run() error = nil, want the stub error")
	}
	if calls.loginCalls != 1 {
		t.Fatalf("register.Login called %d times, want 1", calls.loginCalls)
	}
	if calls.loginCfg.Password != "pwd" {
		t.Errorf("config password = %q, want %q from the pool file", calls.loginCfg.Password, "pwd")
	}
}

// TestRun_LoginPrefersFlagPassword 命令行给的密码优先于清单里的密码。
func TestRun_LoginPrefersFlagPassword(t *testing.T) {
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
	if opts.mailIndex != 0 {
		t.Errorf("mailIndex = %d, want 0", opts.mailIndex)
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
	var buf bytes.Buffer

	code := exitCode([]string{"-login", "-register", "-email", "user@example.com"}, &buf)
	if code != 1 {
		t.Errorf("exitCode() = %d, want 1", code)
	}
	if n := strings.Count(buf.String(), "mutually exclusive"); n != 1 {
		t.Errorf("error printed %d times, want 1 (output: %q)", n, buf.String())
	}
}
