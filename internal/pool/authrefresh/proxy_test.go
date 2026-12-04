package authrefresh

import (
	"errors"
	"strings"
	"testing"
)

// ⚠️ **占位口令不许自带凭据词**(password / token / secret / key …):
// 否则别的脱敏规则会顺手把它抹掉
// ⇒ 「口令不许出现」这条断言就变成恒真,钉不住任何东西。
const authrefreshTestProxyPass = "not-a-real-pw-4821"

// M402:脱敏清单必须同时覆盖代理地址的**原始形态**与**规范形态**。
//
// internal/auth 走的是 proxy.Normalize 的结果 ——
// 四段式(`host:port:user:pass`)会被规范化成 `scheme://user:pass@host:port`,
// 那与 acc.ProxyURL 的**原始字符串**不是同一串
// ⇒ 只抹原始形态,规范形态里的**代理口令**就抹不掉 ⇒ 会留在巡检报告里。
func TestRedactCredentialsRemovesNormalizedProxyForm(t *testing.T) {
	acc := testAccount()
	acc.ProxyURL = "127.0.0.1:18080:testuser:" + authrefreshTestProxyPass

	// 错误文本里带的是**规范形态**(internal/auth 实际用的那一串)。
	leaky := errors.New("auth: proxy not applied (want http://testuser:" +
		authrefreshTestProxyPass + "@127.0.0.1:18080, got \"\")")
	got := redactCredentials(leaky, acc).Error()
	if strings.Contains(got, authrefreshTestProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%s", got)
	}
}

// 原始形态也必须抹掉(这是清单里一直有的那一条 —— 别把它弄丢了)。
func TestRedactCredentialsRemovesRawProxyForm(t *testing.T) {
	acc := testAccount()
	acc.ProxyURL = "http://testuser:" + authrefreshTestProxyPass + "@127.0.0.1:18080"

	leaky := errors.New("auth: set proxy: invalid url `http://testuser:" +
		authrefreshTestProxyPass + "@127.0.0.1:18080`")
	got := redactCredentials(leaky, acc).Error()
	if strings.Contains(got, authrefreshTestProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%s", got)
	}
}

// Normalize 出错时**跳过** —— 不许把它的错误文本拼进清单
// (proxy.Normalize 刻意不把原始行拼进错误,这里也不许破这个规矩)。
func TestNormalizedProxySkipsInvalidAddress(t *testing.T) {
	if got := normalizedProxy("://not-a-url"); got != "" {
		t.Fatalf("normalizedProxy(非法地址) = %q, want 空串", got)
	}
	if got := normalizedProxy(""); got != "" {
		t.Fatalf("normalizedProxy(空串) = %q, want 空串", got)
	}
}

// normalizedProxy 给出的必须是 internal/auth 实际用的那一串(规范形态)。
func TestNormalizedProxyMatchesAuthForm(t *testing.T) {
	got := normalizedProxy("127.0.0.1:18080:testuser:xyz")
	want := "http://testuser:xyz@127.0.0.1:18080"
	if got != want {
		t.Fatalf("normalizedProxy = %q, want %q", got, want)
	}
}
