package util

import (
	"strings"
	"testing"
)

// RedactProxy 是全仓唯一的代理脱敏实现 —— 四种写法一个都不许漏口令。
//
// ⚠️ 断言查的是**口令的实际值**,不是「"xxxxx" 出现没出现」
// (后者对「整个地址被抹成 ***」也是恒真的)。
func TestRedactProxy_NeverEchoesPassword(t *testing.T) {
	const secret = "placeholder-pass"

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
		{name: "四段式口令含冒号", raw: "1.2.3.4:8080:bob:super:" + secret, hasPass: true, keepUser: "bob"},
		{name: "at 写法口令含 at", raw: "bob:super@" + secret + "@1.2.3.4:8080", hasPass: true, keepUser: "bob"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactProxy(tc.raw)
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

// 口令里带冒号 / 带 @ 时也不能漏。
func TestRedactProxy_ObfuscatedPassword(t *testing.T) {
	got := RedactProxy("1.2.3.4:8080:bob:super:secret")
	if strings.Contains(got, "super") || strings.Contains(got, "secret") {
		t.Fatalf("输出泄漏了口令:%q", got)
	}
	got = RedactProxy("bob:super@secret@1.2.3.4:8080")
	if strings.Contains(got, "super") || strings.Contains(got, "secret") {
		t.Fatalf("输出泄漏了口令:%q", got)
	}
}

// 认不出来的写法一律 "***" —— 宁可少说,也不能把口令说出去。
func TestRedactProxy_UnknownFormIsMasked(t *testing.T) {
	got := RedactProxy("这不是一个代理地址但是里面可能有口令")
	if got != "***" {
		t.Fatalf("输出=%q,想要 ***", got)
	}
}

// IPv6 方括号写法的**四段式**不许整串回显。
//
// 旧实现对任何以 "[" 开头的写法**原样返回** ⇒ 厂商导出的
// 「[2001:db8::1]:8080:user:pass」整条吐出去 ⇒ **口令没抹**。
//
// ⚠️ 断言查的是**口令的真实值**不出现 —— 不是「"***" 出现没出现」
// (后者对「整条被抹成 ***」也是恒真的)。
func TestRedactProxy_IPv6FourPartNeverEchoesPassword(t *testing.T) {
	const secret = "placeholder-pass"

	for _, raw := range []string{
		"[::1]:8080:bob:" + secret,
		"[2001:db8::1]:8080:bob:" + secret,
		// 只有用户名、没有口令的四段式:同样不许整条回显
		// (后半截的形态认不出来 ⇒ 宁可少说)。
		"[::1]:8080:bob",
	} {
		got := RedactProxy(raw)
		if strings.Contains(got, secret) {
			t.Errorf("%q 的输出泄漏了口令:%q", raw, got)
		}
	}
}

// 「[ipv6]:port」这种**没有凭据**的写法仍然原样放行(诊断信息要留着)。
func TestRedactProxy_IPv6WithoutCredentialsIsKept(t *testing.T) {
	for _, raw := range []string{"[::1]:8080", "[2001:db8::1]:8080"} {
		if got := RedactProxy(raw); got != raw {
			t.Errorf("RedactProxy(%q)=%q,应该原样放行", raw, got)
		}
	}
}

// 空串不该变成 "***"(那是「有东西但看不懂」的意思)。
func TestRedactProxy_Empty(t *testing.T) {
	if got := RedactProxy(""); got != "" {
		t.Fatalf("空串脱敏=%q", got)
	}
	if got := RedactProxy("   "); got != "" {
		t.Fatalf("空白串脱敏=%q", got)
	}
}

// host 与端口必须留着 —— 排查时要看得见「连的是哪个地址」。
func TestRedactProxy_KeepsHostAndPort(t *testing.T) {
	got := RedactProxy("http://bob:placeholder-pass@1.2.3.4:8080")
	if !strings.Contains(got, "1.2.3.4:8080") {
		t.Fatalf("输出=%q,应该保留 host:port", got)
	}
}

// 代理地址不该有 query —— 留着就是给凭据留位置。
func TestRedactProxy_DropsQuery(t *testing.T) {
	got := RedactProxy("http://bob:placeholder-pass@1.2.3.4:8080/?token=abc123")
	if strings.Contains(got, "abc123") {
		t.Fatalf("输出=%q,不该带出 query 里的值", got)
	}
	if !strings.Contains(got, "1.2.3.4:8080") {
		t.Fatalf("输出=%q,应该保留 host:port", got)
	}
}

// HasProxyCredentials 只回答「是不是带凭据的代理地址」。
//
// ⚠️ **断言的是「是 / 不是」** —— 不是「输出里有没有 xxxxx」
// (后者对它没有意义:它返回的是 bool)。
//
// ⚠️ **认不出形状的普通值必须判 false** ——
// 否则每个普通值(文件路径、库名)都被当成凭据 ⇒ 诊断价值全失。
func TestHasProxyCredentials(t *testing.T) {
	const secret = "placeholder-pass"

	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "http 带凭据", raw: "http://bob:" + secret + "@1.2.3.4:8080", want: true},
		{name: "裸 user:pass@host:port", raw: "bob:" + secret + "@1.2.3.4:8080", want: true},
		{name: "四段式 host:port:user:pass", raw: "1.2.3.4:8080:bob:" + secret, want: true},
		{name: "DSN 形态(带口令)", raw: "postgres://u:" + secret + "@127.0.0.1:1/db", want: true},
		{name: "IPv6 四段式", raw: "[::1]:8080:bob:" + secret, want: true},
		{name: "无凭据 host:port", raw: "1.2.3.4:8080", want: false},
		{name: "无凭据带协议", raw: "http://1.2.3.4:8080", want: false},
		{name: "只有用户名", raw: "bob@1.2.3.4:8080", want: false},
		{name: "IPv6 无凭据", raw: "[::1]:8080", want: false},
		{name: "普通文件路径", raw: "proxies.txt", want: false},
		{name: "普通库名", raw: "gptrgtry", want: false},
		{name: "中文说明文字", raw: "这不是一个代理地址", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HasProxyCredentials(tc.raw); got != tc.want {
				t.Fatalf("HasProxyCredentials(%q)=%v,想要 %v", tc.raw, got, tc.want)
			}
		})
	}
}

// RedactProxyCredentials 只抹口令,**其余原样保留** ⇒ 诊断价值留住。
//
// ⚠️ 与 RedactProxy 的区别在**query**:RedactProxy 会抹掉 query,
// 而本函数保留 ⇒ 调用方能看出「连的是哪个地址、带哪些参数」。
func TestRedactProxyCredentials_KeepsEverythingElse(t *testing.T) {
	const secret = "placeholder-pass"

	// 带 query 的 DSN:口令被抹,query 与 host 一个字都不许丢。
	got, hasCred := RedactProxyCredentials("postgres://u:" + secret + "@127.0.0.1:1/db?sslmode=disable")
	if !hasCred {
		t.Fatal("带口令的 DSN 应该判定为「有凭据」")
	}
	if strings.Contains(got, secret) {
		t.Fatalf("输出=%q,泄漏了口令", got)
	}
	if !strings.Contains(got, "127.0.0.1:1/db") {
		t.Fatalf("输出=%q,应该保留 host:port/db", got)
	}
	if !strings.Contains(got, "sslmode=disable") {
		t.Fatalf("输出=%q,应该保留 query(诊断价值)", got)
	}

	// 四段式:只把口令换成 xxxxx,host:port:user 留住。
	got, hasCred = RedactProxyCredentials("1.2.3.4:8080:bob:" + secret)
	if !hasCred {
		t.Fatal("四段式应该判定为「有凭据」")
	}
	if got != "1.2.3.4:8080:bob:xxxxx" {
		t.Fatalf("输出=%q,想要 1.2.3.4:8080:bob:xxxxx", got)
	}

	// 没有凭据的值:原样返回,false。
	got, hasCred = RedactProxyCredentials("proxies.txt")
	if hasCred || got != "proxies.txt" {
		t.Fatalf("RedactProxyCredentials(\"proxies.txt\")=(%q,%v),想要 (\"proxies.txt\",false)", got, hasCred)
	}
}
