package util

import (
	"strings"
	"testing"
)

// RedactSecrets 把「长得像凭据」的东西抹掉 ——
// 断言查的是**真实值**不出现,不是「"***" 出现没出现」(后者恒真)。
func TestRedactSecrets_NeverEchoesCredential(t *testing.T) {
	cases := []struct {
		name string
		text string
		// leak 是**绝对不许**出现在输出里的真实值。
		leak string
	}{
		{
			name: "认证 scheme",
			text: "authorization: Bearer s3cr3tvalue123",
			leak: "s3cr3tvalue123",
		},
		{
			name: "带标签的凭据",
			text: "upstream said token=abc123XYZ is invalid",
			leak: "abc123XYZ",
		},
		{
			name: "带标签的凭据(引号形态)",
			text: `{"token":"abc123XYZ"}`,
			leak: "abc123XYZ",
		},
		{
			name: "cookie 整串",
			text: "Cookie: sid=abc123456; other=zzz987654",
			leak: "abc123456",
		},
		{
			name: "cookie 的后半截",
			text: "Cookie: sid=abc123456; other=zzz987654",
			leak: "zzz987654",
		},
		{
			name: "JWT",
			text: "the token eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc123 was rejected",
			leak: "eyJhbGciOiJIUzI1NiJ9",
		},
		{
			name: "邮箱",
			text: "account leaky@example.invalid is blocked",
			leak: "leaky@example.invalid",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactSecrets(tc.text)
			if strings.Contains(got, tc.leak) {
				t.Fatalf("输出泄漏了凭据:%q", got)
			}
		})
	}
}

// ⚠️ **已知取舍(M46)**:宁可丢一点诊断信息,也不能漏凭据。
//
// 值字符集只收 ASCII ⇒ 中文散文**不会**被误抹;
// 但英文散文**会**被误抹("please" 正好 6 个字符,过了门槛)
// ⇒ 这条是**故意**的,门槛不许为了保住散文而抬高。
func TestRedactSecrets_KeepsChineseProse(t *testing.T) {
	const text = "token: 建议重新登录"
	if got := RedactSecrets(text); got != text {
		t.Fatalf("中文散文被误抹了:%q", got)
	}
}

// 幂等:已经是 "***" 的值不会被二次破坏。
func TestRedactSecrets_Idempotent(t *testing.T) {
	once := RedactSecrets("upstream said token=abc123XYZ")
	twice := RedactSecrets(once)
	if once != twice {
		t.Fatalf("不幂等:一次=%q 两次=%q", once, twice)
	}
}
