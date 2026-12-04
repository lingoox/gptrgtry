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

// TestRedactText_SameRedactionAsProxyErrText —— 自由文本那一档与代理错误那一档
// **脱敏口径相同**,但**首尾空白口径不同**。
//
// ⚠️ **为什么改成这条** —— 旧版这条用例拿 `RedactText(text)` 跟
// `proxyErrText(nil, errString(text))` 比「逐字相同」,而 proxyErrText 的
// 第 2、3 步**就是**复用 RedactText ⇒ 同一个实现跟同一个实现比
// ⇒ **近乎恒真**(只能证明「函数是纯的」,证明不了任何别的东西)。
//
// ⚠️ **这里断言的是「脱敏口径一致」+「空白口径不同」两件事** ——
//   - **脱敏口径一致** —— 真实值(邮箱 / DSN 口令)在**两边**的输出里都不出现;
//   - **口径一致的可观察点** —— 取一个**没有首尾空白**的输入,两边的输出必须**逐字相同**
//     (`proxyErrText` 末尾那步 TrimSpace 对这种输入是**空操作**)⇒ 这才是
//     「脱敏口径一致」的**可观察点**;
//   - **空白口径不同** —— `RedactText` **保留**首尾空白、`proxyErrText`
//     **去掉**首尾空白(它末尾多一步 TrimSpace)⇒ 带首尾空白的输入,两边的输出**必然不同**。
//
// ⚠️ **为什么这几条都有牙** ——
//   - 把 `proxyErrText` 里的 `RedactText` 换成 `RedactSecrets`
//     ⇒ **「逐字相同」那条红**(RedactSecrets 不认 DSN 形状 ⇒ DSN 口令会留下)
//     且「真实值不出现」那条也红;
//   - 去掉 `proxyErrText` 末尾的 TrimSpace ⇒ 「空白口径不同」那条红。
//
// ⚠️ **这里绕开 proxyErrText 的第 1 步**(逐字替换原始地址)—— 那一步是代理错误独有的,
// 所以比较时用一个**不在 rawAddrs 里**的地址。
func TestRedactText_SameRedactionAsProxyErrText(t *testing.T) {
	text := "  连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db, 账号 leaky@example.invalid  "
	got := RedactText(text)
	want := proxyErrText(nil, errString(text))

	// ⚠️ **「逐字相同」这条放在最前** —— 变异把 proxyErrText 里的 RedactText
	// 换成 RedactSecrets 时,红的就是它 ⇒ 一眼能看出它有牙。
	//
	// ⚠️ **为什么必然逐字相同** —— 输入**没有首尾空白** ⇒ proxyErrText 末尾
	// 那步 TrimSpace 是**空操作** ⇒ 两边走的是同一份脱敏实现 ⇒ 输出逐字相同。
	plain := "连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db, 账号 leaky@example.invalid"
	gotPlain := RedactText(plain)
	wantPlain := proxyErrText(nil, errString(plain))
	if gotPlain != wantPlain {
		t.Fatalf("无首尾空白时两边的输出不逐字相同:\n RedactText     = %q\n proxyErrText   = %q", gotPlain, wantPlain)
	}

	// ⚠️ **脱敏口径:两边的输出里真实值都不许出现**。
	for name, out := range map[string]string{"RedactText": got, "proxyErrText": want} {
		for _, leak := range []string{"placeholder-pass", "leaky@example.invalid"} {
			if strings.Contains(out, leak) {
				t.Fatalf("%s 的输出里出现了真实值 %q: %q", name, leak, out)
			}
		}
		// ⚠️ **诊断片段还在** —— 错在哪一步要看得见。
		for _, keep := range []string{"连库失败", "127.0.0.1"} {
			if !strings.Contains(out, keep) {
				t.Fatalf("%s 的输出 = %q,里面没有该保留的 %q", name, out, keep)
			}
		}
	}

	// ⚠️ **空白口径:RedactText 保留首尾空白**。
	if !strings.HasPrefix(got, " ") || !strings.HasSuffix(got, " ") {
		t.Fatalf("RedactText(%q) = %q,想要保留首尾空白", text, got)
	}
	// ⚠️ **空白口径:proxyErrText 去掉首尾空白**(它末尾多一步 TrimSpace)。
	if strings.HasPrefix(want, " ") || strings.HasSuffix(want, " ") {
		t.Fatalf("proxyErrText(%q) = %q,想要去掉首尾空白", text, want)
	}
}

// errString 是一个「文本已知」的错误(只为测试构造)。
type errString string

// Error 给出文本。
func (e errString) Error() string { return string(e) }
