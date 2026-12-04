package util

import (
	"strings"
	"testing"
)

// ⚠️ 本文件是 **package util**(同包测试)—— RedactText 与 RedactSecrets /
// RedactProxy 在同一个包里,这样能直接查它们的既有语义没被动过。
//
// ⚠️ 断言查的是**真实值不出现** / **该保留的还在**,
// 不是「"***" 出现没出现」(后者恒真)。
//
// ⚠️ 全部用**占位值** —— 真实邮箱 / 口令绝不许进测试代码。

// TestRedactText_NeverEchoesCredential —— 自由文本里**真实值不出现**。
//
// ⚠️ **每一行都要有牙** —— 「文本本来就没有那个值」那种用例是恒真的,
// 所以这里给每个 case 都塞一个**确实在输入里**的真值。
func TestRedactText_NeverEchoesCredential(t *testing.T) {
	cases := []struct {
		name string
		text string
		// leak 是**绝对不许**出现在输出里的真实值。
		leak string
	}{
		{
			name: "邮箱",
			text: "读账号失败: leaky@example.invalid",
			leak: "leaky@example.invalid",
		},
		{
			// ⚠️ **这条是 RedactText 存在的理由** —— RedactSecrets 不认代理/DSN 形状,
			// DSN 里的口令过它一遍**还在**。
			name: "DSN 里的口令",
			text: "连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db",
			leak: "placeholder-pass",
		},
		{
			name: "DSN 里的口令(带域名)",
			text: "连库失败: postgres://user:placeholder-pass@db.example.invalid/app",
			leak: "placeholder-pass",
		},
		{
			name: "代理 URL 里的口令",
			text: "proxy not applied: http://bob:placeholder-pass@127.0.0.1:18081",
			leak: "placeholder-pass",
		},
		{
			name: "带标签的凭据",
			text: "upstream said token=abc123XYZ is invalid",
			leak: "abc123XYZ",
		},
		{
			name: "认证 scheme",
			text: "authorization: Bearer s3cr3tvalue123",
			leak: "s3cr3tvalue123",
		},
		{
			name: "cookie",
			text: "Cookie: sid=abc123456; other=zzz987654",
			leak: "abc123456",
		},
		{
			name: "JWT",
			text: "the token eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc123 was rejected",
			leak: "eyJhbGciOiJIUzI1NiJ9",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactText(tc.text)
			if strings.Contains(got, tc.leak) {
				t.Fatalf("RedactText(%q) = %q,里面出现了真实值 %q", tc.text, got, tc.leak)
			}
		})
	}
}

// TestRedactText_KeepsDiagnosis —— 脱敏**不许**把诊断信息全抹掉。
//
// ⚠️ 「宁可丢诊断信息,也不能漏凭据」是**方向**,不是「可以什么都不留」——
// 错在哪一步、连的是哪个 host,都得留着,否则报告等于没写。
func TestRedactText_KeepsDiagnosis(t *testing.T) {
	cases := []struct {
		name string
		text string
		// keep 是**必须还在**的诊断片段。
		keep string
	}{
		{
			name: "DSN 的 host 与库名留着",
			text: "连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db",
			keep: "127.0.0.1",
		},
		{
			name: "代理的 host 与端口留着",
			text: "proxy not applied: http://bob:placeholder-pass@127.0.0.1:18081",
			keep: "18081",
		},
		{
			name: "非凭据的散文原样留着",
			text: "读账号失败(注入)",
			keep: "读账号失败(注入)",
		},
		{
			name: "步骤名留着",
			text: "打开导入文件: 文件不存在",
			keep: "打开导入文件",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := RedactText(tc.text)
			if !strings.Contains(got, tc.keep) {
				t.Fatalf("RedactText(%q) = %q,里面没有该保留的 %q", tc.text, got, tc.keep)
			}
		})
	}
}

// TestRedactText_EmptyString —— 空串返回空串(不是掩码)。
func TestRedactText_EmptyString(t *testing.T) {
	if got := RedactText(""); got != "" {
		t.Fatalf("RedactText(\"\") = %q,想要空串", got)
	}
}

// TestRedactText_NonCredentialTextUnchanged —— 没有凭据的文本**一字不改**。
//
// ⚠️ 这条钉住「脱敏不许越权」—— 不许把普通文本也改掉
// (改掉就会让既有用例与下游文案漂)。
func TestRedactText_NonCredentialTextUnchanged(t *testing.T) {
	const text = "读账号失败(注入)"
	if got := RedactText(text); got != text {
		t.Fatalf("RedactText(%q) = %q,想要逐字相同", text, got)
	}
}

// TestRedactText_SameAsProxyErrText —— 自由文本那一档与代理错误那两档**同一口径**。
//
// ⚠️ **为什么要这条** —— proxyErrText 的第 2、3 步**复用** RedactText
// ⇒ 两条路的输出必须逐字相同 ⇒ 否则「同一份实现」就是空话。
//
// ⚠️ 这里**绕开第 1 步**(逐字替换原始地址)—— 那一步是代理错误独有的,
// 所以比较时用一个**不在 rawAddrs 里**的地址。
func TestRedactText_SameAsProxyErrText(t *testing.T) {
	text := "连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db"
	want := proxyErrText(nil, errString(text))
	got := RedactText(text)
	if got != want {
		t.Fatalf("RedactText(%q) = %q,proxyErrText = %q,两者应逐字相同", text, got, want)
	}
}

// errString 是一个「文本已知」的错误(只为测试构造)。
type errString string

// Error 给出文本。
func (e errString) Error() string { return string(e) }
