package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
	if opts.skipSO || opts.asJSON || opts.doLogin || opts.doRegister {
		t.Errorf("boolean flags = %#v, want all false by default", opts)
	}
	if got := opts.resolveAction(); got != actionRegister {
		t.Errorf("resolveAction() = %v, want actionRegister", got)
	}
}
