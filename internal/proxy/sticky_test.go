package proxy

import (
	"context"
	"strings"
	"testing"
)

// TestNewStickyProvider_ResinStyle Resin 的粘性身份格式是 `Platform.Account`。
//
// 例:`curl -x http://127.0.0.1:2260 -U "Default.user_tom:my-token" https://api.ipify.org`
// → 代理 URL 就是 http://Default.user_tom:my-token@127.0.0.1:2260
func TestNewStickyProvider_ResinStyle(t *testing.T) {
	p, err := NewStickyProvider(StickyConfig{
		Endpoint: "http://127.0.0.1:2260",
		Identity: "{platform}.{account}",
		Platform: "Default",
		Account:  "acct-abc",
		Token:    "my-token",
	})
	if err != nil {
		t.Fatalf("NewStickyProvider 报错: %v", err)
	}
	got, err := p.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	want := "http://Default.acct-abc:my-token@127.0.0.1:2260"
	if got.URL != want {
		t.Errorf("URL = %q, want %q", got.URL, want)
	}
}

// TestNewStickyProvider_DynamicUserFixedToken 「动态用户名 + 固定口令」的形态。
//
// v6-proxy 这类服务就是:用户名动态(决定落到哪个 IPv6),口令固定。
func TestNewStickyProvider_DynamicUserFixedToken(t *testing.T) {
	p, err := NewStickyProvider(StickyConfig{
		Endpoint: "socks5://127.0.0.1:33300",
		Account:  "acct-xyz",
		Token:    "fixed-token",
	})
	if err != nil {
		t.Fatalf("NewStickyProvider 报错: %v", err)
	}
	got, err := p.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	want := "socks5://acct-xyz:fixed-token@127.0.0.1:33300"
	if got.URL != want {
		t.Errorf("URL = %q, want %q", got.URL, want)
	}
}

// TestAccountForEmail_StableAndDistinct 身份要稳定，也要能区分不同账号。
//
// 稳定:同一个邮箱永远得到同一个身份 → 重试同一个账号会落回同一个出口。
// 可区分:不同邮箱得到不同身份 → 不同账号不会挤在同一个出口上。
func TestAccountForEmail_StableAndDistinct(t *testing.T) {
	a1 := AccountForEmail("user@example.com")
	a2 := AccountForEmail("  USER@example.com ")
	b := AccountForEmail("other@example.com")

	if a1 != a2 {
		t.Errorf("同一个邮箱两次派生不一致: %q vs %q", a1, a2)
	}
	if a1 == b {
		t.Errorf("不同邮箱派生出同一个身份: %q", a1)
	}
	if !strings.HasPrefix(a1, "acct-") {
		t.Errorf("身份 = %q, want 以 acct- 开头", a1)
	}
}

// TestNewStickyProvider_DerivesAccountFromEmail 身份没给时按邮箱派生。
func TestNewStickyProvider_DerivesAccountFromEmail(t *testing.T) {
	p, err := NewStickyProvider(StickyConfig{
		Endpoint: "http://127.0.0.1:2260",
		Email:    "user@example.com",
	})
	if err != nil {
		t.Fatalf("NewStickyProvider 报错: %v", err)
	}
	if p.Identity() != AccountForEmail("user@example.com") {
		t.Errorf("身份 = %q, want 按邮箱派生", p.Identity())
	}
}

// TestNewStickyProvider_BadTemplate 模板里没被替换的占位符要报错。
//
// 拼错的名字会变成一个谁也认不出的用户名 —— 网关会给它分一个出口,
// 但那个出口跟这个账号再也没关系了(粘性名存实亡),还不报错。
func TestNewStickyProvider_BadTemplate(t *testing.T) {
	if _, err := NewStickyProvider(StickyConfig{
		Endpoint: "http://127.0.0.1:2260",
		Identity: "{acount}",
	}); err == nil {
		t.Error("模板里没被替换的占位符应该报错")
	}
}

// TestNewStickyProvider_BadEndpoint 网关地址写错要报错。
func TestNewStickyProvider_BadEndpoint(t *testing.T) {
	cases := []string{"", "http://127.0.0.1", "ftp://127.0.0.1:21"}
	for _, c := range cases {
		if _, err := NewStickyProvider(StickyConfig{Endpoint: c}); err == nil {
			t.Errorf("endpoint %q 应该报错", c)
		}
	}
}

// M154 · 模板写错时的错误文本里**不许有邮箱**。
//
// 旧实现的错误文本里带的是**渲染结果** —— 模板写成 "{email}{acc" 这种
// (占位符拼错)时,渲染结果里就有**原始邮箱** ⇒ 邮箱进了错误文本,
// 违反全局硬约束「邮箱一律不进错误文本」。
//
// 现在的错误文本只说「模板里有没被替换的占位符」+ **占位符名**。
func TestNewStickyProvider_BadTemplateErrorHasNoEmail(t *testing.T) {
	const email = "leak@example.com"

	cases := []struct {
		name string
		tmpl string
		// wantName 是错误文本里**应该**出现的占位符名。
		wantName string
	}{
		{"占位符拼错(没闭合)", "{email}{acc", "{acc"},
		{"占位符拼错(闭合了)", "{email}{acc}", "{acc}"},
		{"只有错的占位符", "{acount}", "{acount}"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewStickyProvider(StickyConfig{
				Endpoint: "http://127.0.0.1:2260",
				Identity: tc.tmpl,
				Email:    email,
			})
			if err == nil {
				t.Fatal("模板里没被替换的占位符应该报错")
			}
			if strings.Contains(err.Error(), email) {
				t.Errorf("错误文本里带出了邮箱:%s", err.Error())
			}
			if !strings.Contains(err.Error(), tc.wantName) {
				t.Errorf("错误文本里该有占位符名 %q:%s", tc.wantName, err.Error())
			}
			// 模板本身可以带(它是配置文本,不含真实邮箱)。
			if !strings.Contains(err.Error(), tc.tmpl) {
				t.Errorf("错误文本里该有模板 %q:%s", tc.tmpl, err.Error())
			}
		})
	}
}

// TestStickyProvider_Entries 粘性网关只有一个入口,列举出来就一条。
func TestStickyProvider_Entries(t *testing.T) {
	p, err := NewStickyProvider(StickyConfig{
		Endpoint: "http://127.0.0.1:2260",
		Account:  "acct-1",
	})
	if err != nil {
		t.Fatalf("NewStickyProvider 报错: %v", err)
	}
	entries, err := p.Entries(context.Background())
	if err != nil {
		t.Fatalf("Entries 报错: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d 条, want 1", len(entries))
	}
	if p.Len() != 1 {
		t.Errorf("Len = %d, want 1", p.Len())
	}
}
