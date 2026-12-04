package proxy

import (
	"strings"
	"testing"

	"gptrgtry/internal/util"
)

// Redact 对「**无协议**」写法也要成立 —— 那是 M8。
//
// ⚠️ 旧实现只是 url.Parse + u.Redacted():
// url.Parse("user:pass@host:port") 会把 "user" 当成 scheme、
// Opaque="pass@host:port" ⇒ u.User == nil ⇒ u.Redacted() **原样返回**
// ⇒ 口令原样出去。
//
// Redact 是项目里「打印代理就一定安全」的 canonical helper,
// 哪天有人拿它打印**原始行**(池文件里的一行)就漏。
func TestRedact_NoProtocolNeverEchoesPassword(t *testing.T) {
	const secret = "placeholder-pass"

	cases := []struct {
		name string
		raw  string
	}{
		{"带协议", "http://bob:" + secret + "@1.2.3.4:8080"},
		{"无协议 user:pass@host:port", "bob:" + secret + "@1.2.3.4:8080"},
		{"无协议 host:port:user:pass", "1.2.3.4:8080:bob:" + secret},
		{"无协议 host:port(没有凭据)", "1.2.3.4:8080"},
		{"无协议 只有用户名", "bob@1.2.3.4:8080"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Redact(tc.raw)
			if strings.Contains(got, secret) {
				t.Fatalf("输出泄漏了口令:%q", got)
			}
		})
	}
}

// 无协议写法里**确实带口令**时,输出必须体现「有口令」这件事 ——
// 整条地址被抹成 "***" 虽然安全,但排查时少了「到底哪个地址不合法」这条线索。
func TestRedact_NoProtocolKeepsHostAndPort(t *testing.T) {
	got := Redact("bob:placeholder-pass@1.2.3.4:8080")
	if !strings.Contains(got, "1.2.3.4:8080") {
		t.Fatalf("输出=%q,应该保留 host:port", got)
	}
	if !strings.Contains(got, "bob") {
		t.Fatalf("输出=%q,应该保留用户名", got)
	}
	if !strings.Contains(got, "xxxxx") {
		t.Fatalf("输出=%q,应该含遮蔽后的口令 xxxxx", got)
	}
}

// 代理脱敏**只有一份实现** —— internal/proxy.Redact 与 internal/imgapi 里的
// 代理脱敏都调 internal/util.RedactProxy。
//
// ⚠️ 这条钉的是「不再有两份手工对齐的代码」:
// 以前 internal/proxy 与 internal/imgapi 各写一份,Normalize 加新写法时
// 另一份不会跟着变 ⇒ 迟早漂 ⇒ 漏掉的新写法会退化成「原样返回」。
func TestRedact_IsTheSharedImplementation(t *testing.T) {
	for _, raw := range []string{
		"http://bob:placeholder-pass@1.2.3.4:8080",
		"bob:placeholder-pass@1.2.3.4:8080",
		"1.2.3.4:8080:bob:placeholder-pass",
		"1.2.3.4:8080",
		"这不是一个代理地址",
	} {
		if got, want := Redact(raw), util.RedactProxy(raw); got != want {
			t.Errorf("Redact(%q)=%q,共享实现给的是 %q", raw, got, want)
		}
	}
}
