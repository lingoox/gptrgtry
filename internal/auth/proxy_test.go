package auth

import (
	"errors"
	"strings"
	"testing"
)

// ⚠️ **占位口令不许自带凭据词**(password / token / secret / key …):
// 否则别的脱敏规则会顺手把它抹掉
// ⇒ 「口令不许出现」这条断言就变成恒真,钉不住任何东西。
//
// ⚠️ 主机用 **127.0.0.1**(不是域名)——
// 「口令@主机.域名」那种形状会被邮箱规则认走 ⇒ 同样会让断言恒真。
const (
	// testProxyPass 是占位代理口令(纯占位值,不是真凭据)。
	testProxyPass = "not-a-real-pw-4821"
	// testProxyNorm 是带口令的占位代理地址(**规范形态**:internal/auth 实际用的那一串)。
	testProxyNorm = "http://testuser:" + testProxyPass + "@127.0.0.1:18080"
	// testProxyRaw 是同一个地址的**原始形态**(不带协议)。
	testProxyRaw = "testuser:" + testProxyPass + "@127.0.0.1:18080"
)

// clearOpenAIEnv 显式清掉 OPENAI_* 环境变量。
//
// ⚠️ **必须清**:这些变量在运营机器上是**真凭据**
// ⇒ 用例继承它们就可能真的去 auth.openai.com 换 token,把运营的号轮换掉。
func clearOpenAIEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"OPENAI_API_KEY",
		"OPENAI_ACCESS_TOKEN",
		"OPENAI_BASE_URL",
		"OPENAI_SESSION_TOKEN",
	} {
		t.Setenv(key, "")
	}
}

// 「代理没生效」那条错误里,want 与 got **都**不许带出口令。
//
// ⚠️ 口径必须一致:want 走 proxy.Redact,got 也必须走 ——
// got 是上游 GetProxy() 给回来的值,它同样可能带 `user:pass@` 的**代理口令**。
func TestProxyNotAppliedErrorRedactsBothSides(t *testing.T) {
	clearOpenAIEnv(t)

	err := proxyNotAppliedError(testProxyNorm, "http://testuser:"+testProxyPass+"@127.0.0.1:18081")
	text := err.Error()

	if strings.Contains(text, testProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%q", text)
	}
	if strings.Contains(text, testProxyNorm) || strings.Contains(text, testProxyRaw) {
		t.Fatalf("错误文本里出现了原始代理地址:%q", text)
	}
	// ⚠️ 诊断价值必须留住:脱敏后的地址(主机/端口/用户名的形状)还在。
	if !strings.Contains(text, "127.0.0.1:18080") {
		t.Fatalf("错误文本里没有脱敏后的代理地址:%q", text)
	}
}

// 「代理设置失败」那条错误里不许出现代理口令。
//
// ⚠️ 上游(tls-client v1.15.1)的报错是**原样回显**代理地址的
// (newConnectDialer:`invalid url `<地址>`, make sure to specify full url like …`)
// ⇒ 这里照那个形状造。
//
// ⚠️ 这一条钉的是**错误拼装**那个纯函数 ——
// 上游的 SetProxy 会把「地址解析失败」这个错误**吞掉**并返回 nil
// (见 client.go:311-326:回滚之后 `return c.applyProxy()`)
// ⇒ `auth: set proxy` 那条分支**今天拿不到错误**。
func TestProxySetErrorCarriesNoProxyPassword(t *testing.T) {
	clearOpenAIEnv(t)

	upstream := errors.New("invalid url `" + testProxyNorm +
		"`, make sure to specify full url like https://username:password@hostname.com:443/")

	err := proxySetError(testProxyRaw, testProxyNorm, upstream)
	text := err.Error()

	if strings.Contains(text, testProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%q", text)
	}
	if strings.Contains(text, testProxyNorm) || strings.Contains(text, testProxyRaw) {
		t.Fatalf("错误文本里出现了原始代理地址:%q", text)
	}
	// ⚠️ 诊断价值必须留住:脱敏后的地址(主机/端口/用户名的形状)还在。
	if !strings.Contains(text, "127.0.0.1:18080") {
		t.Fatalf("错误文本里没有脱敏后的代理地址:%q", text)
	}
}

// 端到端:NewClient 拿着一个**带口令**的代理地址 ⇒ 错误文本里不许出现那个口令。
//
// ⚠️ 这一条走的是 `auth: invalid proxy` 那条分支 ——
// 它**本来就已经安全**(proxy.Normalize 刻意不把原始行拼进错误)
// ⇒ 这里的作用是**回归护栏**:形状收口之后不许有人把它改回原样。
func TestNewClient_ProxyErrorCarriesNoProxyPassword(t *testing.T) {
	clearOpenAIEnv(t)

	_, err := NewClient(Config{
		Proxy:    "http://testuser:" + testProxyPass + "@127.0.0.1:notaport",
		DeviceID: "device-under-test",
	})
	if err == nil {
		t.Fatal("带口令的非法代理应该报错")
	}
	text := err.Error()
	if strings.Contains(text, testProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%q", text)
	}
}
