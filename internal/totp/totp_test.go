package totp

import (
	"testing"
	"time"
)

// TestCode_RFC6238SHA1Vectors 用 RFC 6238 附录 B 的 SHA-1 官方向量。
// 本包只输出 6 位,官方是 8 位,取低 6 位。
func TestCode_RFC6238SHA1Vectors(t *testing.T) {
	// "12345678901234567890" 的 base32 表示
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	cases := []struct {
		unix int64
		want string
	}{
		{59, "287082"},          // 官方 94287082
		{1111111109, "081804"},  // 官方 07081804
		{1111111111, "050471"},  // 官方 14050471
		{1234567890, "005924"},  // 官方 89005924
		{2000000000, "279037"},  // 官方 69279037
		{20000000000, "353130"}, // 官方 65353130
	}
	for _, c := range cases {
		got, err := Code(secret, time.Unix(c.unix, 0))
		if err != nil {
			t.Fatalf("Code(t=%d) error = %v", c.unix, err)
		}
		if got != c.want {
			t.Fatalf("Code(t=%d) = %q, want %q", c.unix, got, c.want)
		}
	}
}

// TestCode_AcceptsSpacedAndLowercaseSecret 号池里存的密钥常常带空格和小写。
func TestCode_AcceptsSpacedAndLowercaseSecret(t *testing.T) {
	spaced := "gezd gnbv gy3t qojq gezd gnbv gy3t qojq"
	want := "287082"
	got, err := Code(spaced, time.Unix(59, 0))
	if err != nil {
		t.Fatalf("Code() error = %v", err)
	}
	if got != want {
		t.Fatalf("Code() = %q, want %q", got, want)
	}
}

// TestCode_RejectsBadSecret 空密钥与非法 base32 必须报错,不能返回 "000000"。
func TestCode_RejectsBadSecret(t *testing.T) {
	if _, err := Code("", time.Now()); err == nil {
		t.Fatal("empty secret should fail")
	}
	if _, err := Code("1111", time.Now()); err == nil {
		t.Fatal("invalid base32 secret should fail")
	}
}

// TestNow_Length Now() 也必须输出 6 位。
func TestNow_Length(t *testing.T) {
	got, err := Now("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ")
	if err != nil {
		t.Fatalf("Now() error = %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("Now() = %q, want 6 digits", got)
	}
}
