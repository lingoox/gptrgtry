package pkce

import (
	"strings"
	"testing"
)

// TestChallenge_RFC7636AppendixB 用 RFC 7636 附录 B 的官方向量。
// verifier -> challenge 必须等于 E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM
func TestChallenge_RFC7636AppendixB(t *testing.T) {
	const verifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	const want = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	got, err := Challenge(verifier)
	if err != nil {
		t.Fatalf("Challenge() error = %v", err)
	}
	if got != want {
		t.Fatalf("Challenge() = %q, want %q", got, want)
	}
}

// TestChallenge_RejectsBadLength verifier 长度必须在 43..128 之间。
func TestChallenge_RejectsBadLength(t *testing.T) {
	if _, err := Challenge("too-short"); err == nil {
		t.Fatal("Challenge() with 9-byte verifier should fail")
	}
	if _, err := Challenge(strings.Repeat("a", 129)); err == nil {
		t.Fatal("Challenge() with 129-byte verifier should fail")
	}
}

// TestNew_VerifierShape 新生成的 verifier 必须落在 RFC 7636 允许的字符集内,
// 且长度 43..128;challenge 必须与 verifier 自洽。
func TestNew_VerifierShape(t *testing.T) {
	p, err := New()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if len(p.Verifier) < 43 || len(p.Verifier) > 128 {
		t.Fatalf("verifier length = %d, want 43..128", len(p.Verifier))
	}
	for _, c := range p.Verifier {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~') {
			t.Fatalf("verifier contains disallowed char %q", c)
		}
	}
	if p.Method != "S256" {
		t.Fatalf("Method = %q, want S256", p.Method)
	}
	want, err := Challenge(p.Verifier)
	if err != nil {
		t.Fatalf("Challenge() error = %v", err)
	}
	if p.Challenge != want {
		t.Fatalf("Challenge = %q, want %q", p.Challenge, want)
	}
}

// TestNew_Unique 两次 New() 不能产生相同的 verifier。
func TestNew_Unique(t *testing.T) {
	a, _ := New()
	b, _ := New()
	if a.Verifier == b.Verifier {
		t.Fatal("two verifiers must differ")
	}
}
