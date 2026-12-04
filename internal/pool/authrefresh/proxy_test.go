package authrefresh

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"gptrgtry/internal/auth"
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

// 错误**链**里也不许出现邮箱与代理口令。
//
// ⚠️ 顶层文本干净**不代表错误链干净**:调用方 errors.Unwrap 拿到的
// 仍是**原错误** ⇒ 邮箱与代理口令就又出来了(同洞的第三处)。
func TestRedactedErrorChainCarriesNoCredentials(t *testing.T) {
	acc := testAccount()
	acc.Email = "leaky@example.com"
	acc.ProxyURL = "http://testuser:" + authrefreshTestProxyPass + "@127.0.0.1:18080"

	// 上游的 url.Parse 失败就是 *url.Error,URL 字段原样是传进去的那一串。
	inner := &url.Error{
		Op:  "parse",
		URL: acc.ProxyURL,
		Err: errors.New(`invalid port ":x" after host`),
	}
	leaky := fmt.Errorf("auth: set proxy for %s: %w", acc.Email, inner)

	out := redactCredentials(leaky, acc)
	if out == nil {
		t.Fatal("redactCredentials 返回 nil")
	}
	text := out.Error()
	if strings.Contains(text, acc.Email) {
		t.Fatalf("顶层文本里出现了邮箱:%s", text)
	}
	if strings.Contains(text, authrefreshTestProxyPass) {
		t.Fatalf("顶层文本里出现了代理口令:%s", text)
	}

	// 链:errors.Unwrap(out)。
	unwrapped := errors.Unwrap(out)
	if unwrapped == nil {
		t.Fatal("错误链被断了 —— 链上必须还有一层可查")
	}
	if strings.Contains(unwrapped.Error(), acc.Email) {
		t.Fatalf("错误链里出现了邮箱:%s", unwrapped.Error())
	}
	if strings.Contains(unwrapped.Error(), authrefreshTestProxyPass) {
		t.Fatalf("错误链里出现了代理口令:%s", unwrapped.Error())
	}
}

// errors.As(err, &auth.APIError) 的语义必须保住 ——
// 池侧判「这个号死了没」靠的就是 Status / Code。
func TestRedactedErrorChainKeepsAPIError(t *testing.T) {
	acc := testAccount()
	acc.Email = "leaky@example.com"

	apiErr := &auth.APIError{
		Status: 400,
		Code:   "invalid_grant",
		Path:   "/oauth/token",
		// ⚠️ auth 的 sanitizeBody **不脱敏 email 字段** ⇒ 邮箱就在错误文本里。
		Raw: `{"error":"invalid_grant","email":"leaky@example.com"}`,
	}
	out := redactCredentials(apiErr, acc)
	if out == nil {
		t.Fatal("redactCredentials 返回 nil")
	}
	if strings.Contains(out.Error(), acc.Email) {
		t.Fatalf("顶层文本里出现了邮箱:%s", out.Error())
	}

	// 结构化判定必须还在。
	var got *auth.APIError
	if !errors.As(out, &got) || got == nil {
		t.Fatal("errors.As 拿不到 *auth.APIError")
	}
	if got.Code != "invalid_grant" || got.Status != 400 {
		t.Fatalf("结构化字段丢了:code=%q status=%d", got.Code, got.Status)
	}

	// 链里不许有邮箱。
	unwrapped := errors.Unwrap(out)
	if unwrapped == nil {
		t.Fatal("错误链被断了 —— 链上必须还有一层可查")
	}
	if strings.Contains(unwrapped.Error(), acc.Email) {
		t.Fatalf("错误链里出现了邮箱:%s", unwrapped.Error())
	}
}
