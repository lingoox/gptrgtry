package proxy

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"完整 URL", "http://1.2.3.4:8080", "http://1.2.3.4:8080"},
		{"带凭据", "http://user:pass@1.2.3.4:8080", "http://user:pass@1.2.3.4:8080"},
		{"socks5", "socks5://1.2.3.4:1080", "socks5://1.2.3.4:1080"},
		{"无协议", "1.2.3.4:8080", "http://1.2.3.4:8080"},
		{"无协议带凭据", "user:pass@1.2.3.4:8080", "http://user:pass@1.2.3.4:8080"},
		{"四段式", "1.2.3.4:8080:user:pass", "http://user:pass@1.2.3.4:8080"},
		{"大小写协议", "HTTP://1.2.3.4:8080", "http://1.2.3.4:8080"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Normalize(c.in)
			if err != nil {
				t.Fatalf("Normalize(%q) 报错: %v", c.in, err)
			}
			if got != c.want {
				t.Errorf("Normalize(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

func TestNormalize_Errors(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"空", ""},
		{"注释", "# comment"},
		{"没有端口", "http://1.2.3.4"},
		{"端口不是数字", "http://1.2.3.4:abc"},
		{"不支持的协议", "ftp://1.2.3.4:21"},
		{"没有 host", "http://:8080"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got, err := Normalize(c.in); err == nil {
				t.Errorf("Normalize(%q) = %q, 期望报错", c.in, got)
			}
		})
	}
}

func TestApplyCredentials(t *testing.T) {
	got, err := ApplyCredentials("http://1.2.3.4:8080", "u", "p@ss:word")
	if err != nil {
		t.Fatalf("ApplyCredentials 报错: %v", err)
	}
	// 密码里的 @ 和 : 必须被转义,否则 URL 结构会被改坏。
	want := "http://u:p%40ss%3Aword@1.2.3.4:8080"
	if got != want {
		t.Errorf("ApplyCredentials = %q, want %q", got, want)
	}
}

func TestRedact_HidesPassword(t *testing.T) {
	got := Redact("http://user:secret@1.2.3.4:8080")
	if got == "http://user:secret@1.2.3.4:8080" {
		t.Fatal("Redact 没有抹掉密码")
	}
	if got != "http://user:xxxxx@1.2.3.4:8080" {
		t.Errorf("Redact = %q, want %q", got, "http://user:xxxxx@1.2.3.4:8080")
	}
}

func TestParseExit(t *testing.T) {
	cases := []struct {
		name string
		body string
		ip   string
		ctry string
	}{
		{"json", `{"ip":"1.2.3.4","country":"US"}`, "1.2.3.4", "US"},
		{"json 只给 ip", `{"ip":"5.6.7.8"}`, "5.6.7.8", ""},
		{"cloudflare trace", "fl=1\nip=9.9.9.9\nloc=JP\nts=1\n", "9.9.9.9", "JP"},
		{"纯文本", "8.8.8.8\n", "8.8.8.8", ""},
		{"不是 IP", "<html>blocked</html>", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ParseExit(c.body)
			if got.IP != c.ip {
				t.Errorf("IP = %q, want %q", got.IP, c.ip)
			}
			if got.Country != c.ctry {
				t.Errorf("Country = %q, want %q", got.Country, c.ctry)
			}
		})
	}
}

// TestNormalize_PasswordWithSpecialChars 密码里的特殊字符要能原样带上。
//
// 代理商给的密码里带 @ / : / # 很常见。
// 之前用字符串拼接再 url.Parse,这些字符会被当成 URL 结构
// (# 变 fragment、@ 变 userinfo 分隔),密码就碎了。
func TestNormalize_PasswordWithSpecialChars(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"四段式密码带 @", "1.2.3.4:8080:user:p@ss", "http://user:p%40ss@1.2.3.4:8080"},
		{"四段式密码带 :", "1.2.3.4:8080:user:p:ss", "http://user:p%3Ass@1.2.3.4:8080"},
		{"四段式密码带 #", "1.2.3.4:8080:user:p#x", "http://user:p%23x@1.2.3.4:8080"},
		{"@ 写法密码带 @", "user:p@ss@1.2.3.4:8080", "http://user:p%40ss@1.2.3.4:8080"},
		{"@ 写法密码带 #", "user:p#x@1.2.3.4:8080", "http://user:p%23x@1.2.3.4:8080"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := Normalize(c.in)
			if err != nil {
				t.Fatalf("Normalize(%q) 报错: %v", c.in, err)
			}
			if got != c.want {
				t.Errorf("Normalize(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// TestWithCredentials_OnlyListerWhenInnerSupports 套凭据之后要不要还能列举。
//
// 之前 credentialProvider 无条件实现了 Entries,于是外层永远满足 Lister,
// 内层不支持列举时返回空列表 —— 表现成「加了账号密码,池子就空了」。
func TestWithCredentials_OnlyListerWhenInnerSupports(t *testing.T) {
	// 内层支持列举。
	inner := &fakeProvider{urls: []string{"http://1.2.3.4:8080"}}
	withCred := WithCredentials(inner, "u", "p")
	if _, ok := withCred.(Lister); ok {
		t.Error("内层不支持列举时,外层也不该满足 Lister")
	}

	// 内层支持列举(文件来源)。
	dir := t.TempDir()
	path := filepath.Join(dir, "proxies.txt")
	if err := os.WriteFile(path, []byte("1.2.3.4:8080\n"), 0o600); err != nil {
		t.Fatalf("写文件: %v", err)
	}
	fp, err := NewFileProvider(path)
	if err != nil {
		t.Fatalf("NewFileProvider: %v", err)
	}
	wrapped := WithCredentials(fp, "u", "p")
	l, ok := wrapped.(Lister)
	if !ok {
		t.Fatal("内层支持列举时,外层也该满足 Lister")
	}
	entries, err := l.Entries(context.Background())
	if err != nil {
		t.Fatalf("Entries: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d 条, want 1", len(entries))
	}
	if entries[0].URL != "http://u:p@1.2.3.4:8080" {
		t.Errorf("URL = %q, want 带凭据的地址", entries[0].URL)
	}
}
