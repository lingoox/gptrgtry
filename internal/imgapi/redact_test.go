package imgapi

import (
	"errors"
	"strings"
	"testing"

	"gptrgtry/internal/util"
)

// 代理口令脱敏:项目支持的**全部**写法都不能把口令漏出去。
//
// 这条是硬约束(错误文本里不回显凭据)。
// 之前的实现只在 url.Parse 成功且 u.User != nil 时才遮口令 ——
// 而 "user:pass@host:port"(不带协议)解析出来 u.User 是 nil,
// 于是口令被原样拼进错误文本。
func TestRedactProxy_NeverEchoesPassword(t *testing.T) {
	const secret = "supersecret"

	cases := []struct {
		name string
		raw  string
		// hasPass 表示这个写法里带口令(输出必须含 xxxxx)。
		hasPass bool
		// sameAsInput 表示输出应当与输入等价(没有凭据可遮)。
		sameAsInput bool
		// keepUser 表示用户名应当原样保留。
		keepUser string
	}{
		{name: "http 带凭据", raw: "http://bob:" + secret + "@1.2.3.4:8080", hasPass: true, keepUser: "bob"},
		{name: "https 带凭据", raw: "https://bob:" + secret + "@1.2.3.4:8080", hasPass: true, keepUser: "bob"},
		{name: "socks5 带凭据", raw: "socks5://bob:" + secret + "@1.2.3.4:1080", hasPass: true, keepUser: "bob"},
		{name: "裸 user:pass@host:port", raw: "bob:" + secret + "@1.2.3.4:8080", hasPass: true, keepUser: "bob"},
		{name: "四段式 host:port:user:pass", raw: "1.2.3.4:8080:bob:" + secret, hasPass: true, keepUser: "bob"},
		{name: "无凭据 host:port", raw: "1.2.3.4:8080", sameAsInput: true},
		{name: "无凭据带协议", raw: "http://1.2.3.4:8080", sameAsInput: true},
		{name: "只有用户名(用户名不是秘密)", raw: "bob@1.2.3.4:8080", keepUser: "bob"},
		{name: "IPv6 无凭据", raw: "[::1]:8080", sameAsInput: true},
		{name: "IPv6 带凭据", raw: "http://bob:" + secret + "@[::1]:8080", hasPass: true, keepUser: "bob"},
		{name: "畸形:端口不是数字", raw: "http://bob:" + secret + "@1.2.3.4:notaport"},
		{name: "畸形:缺协议", raw: "://bob:" + secret + "@1.2.3.4:8080"},
		{name: "畸形:方括号没闭合", raw: "http://[::1"},
		{name: "四段式口令含冒号", raw: "1.2.3.4:8080:bob:super:secret", hasPass: true, keepUser: "bob"},
		{name: "at 写法口令含 at", raw: "bob:super@secret@1.2.3.4:8080", hasPass: true, keepUser: "bob"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := util.RedactProxy(tc.raw)
			if strings.Contains(got, secret) {
				t.Fatalf("输出泄漏了口令:%q", got)
			}
			if tc.hasPass && !strings.Contains(got, "xxxxx") {
				t.Fatalf("输出=%q,应该含遮蔽后的口令 xxxxx", got)
			}
			if !tc.hasPass && strings.Contains(got, "xxxxx") {
				t.Fatalf("输出=%q,不该出现 xxxxx(这个写法没有口令)", got)
			}
			if tc.sameAsInput && got != tc.raw {
				t.Fatalf("输出=%q,应该与输入等价 %q", got, tc.raw)
			}
			if tc.keepUser != "" && !strings.Contains(got, tc.keepUser) {
				t.Fatalf("输出=%q,应该保留用户名 %q", got, tc.keepUser)
			}
		})
	}
}

// 口令里带冒号/带 @ 时也不能漏。
func TestRedactProxy_ObfuscatedPassword(t *testing.T) {
	got := util.RedactProxy("1.2.3.4:8080:bob:super:secret")
	if strings.Contains(got, "super") || strings.Contains(got, "secret") {
		t.Fatalf("输出泄漏了口令:%q", got)
	}
	got = util.RedactProxy("bob:super@secret@1.2.3.4:8080")
	if strings.Contains(got, "super") || strings.Contains(got, "secret") {
		t.Fatalf("输出泄漏了口令:%q", got)
	}
}

// 空串不该变成 "***"(那是「有东西但看不懂」的意思)。
func TestRedactProxy_Empty(t *testing.T) {
	if got := util.RedactProxy(""); got != "" {
		t.Fatalf("空串脱敏=%q", got)
	}
}

// 代理脱敏**只有一份实现** —— internal/imgapi 与 internal/proxy 都调
// internal/util.RedactProxy。
//
// ⚠️ 以前两边各写一份(手工对齐 internal/proxy.Normalize 支持的写法):
// Normalize 以后加新写法时,另一份不会跟着变 ⇒ 两份迟早漂 ⇒
// 漏掉的新写法会退化成「原样返回」⇒ 口令泄漏。
func TestRedactProxy_IsTheSharedImplementation(t *testing.T) {
	for _, raw := range []string{
		"http://bob:placeholder-pass@1.2.3.4:8080",
		"bob:placeholder-pass@1.2.3.4:8080",
		"1.2.3.4:8080:bob:placeholder-pass",
		"1.2.3.4:8080",
		"这不是一个代理地址",
	} {
		// 代理错误文本里的地址必须与共享实现给的一模一样。
		err := proxyError("set proxy", raw, errors.New("boom"))
		if want := util.RedactProxy(raw); !strings.Contains(err.Error(), want) {
			t.Errorf("代理错误文本=%q,应该含共享实现给的地址 %q", err.Error(), want)
		}
	}
}
