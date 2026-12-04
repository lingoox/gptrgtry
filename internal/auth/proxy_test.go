package auth

import (
	"errors"
	"net/url"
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

// 凭据词(token= / 邮箱 / JWT / cookie)在代理错误文本里必须被兜住。
//
// ⚠️ 这是 X-11 给 internal/auth **新加**的行为(账本 **M728**):
// 以前 internal/auth **没有**凭据词脱敏 ⇒ 上游在错误文本里回显
// `token=…` / 邮箱 / `Bearer …` 这类自由文本时,那些东西会一路带进
// 巡检报告 ⇒ 现在一律被抹掉。
//
// ⚠️ 断言查的是**真实值**不出现,不是「"***" 出现没出现」(后者恒真)。
func TestProxySetErrorRedactsCredentialWords(t *testing.T) {
	clearOpenAIEnv(t)

	upstream := errors.New("invalid url `" + testProxyNorm +
		"`, upstream said token=abc123XYZ and mail leaky@example.invalid")

	err := proxySetError(testProxyRaw, testProxyNorm, upstream)
	text := err.Error()

	if strings.Contains(text, "abc123XYZ") {
		t.Fatalf("错误文本里出现了 token 的值:%q", text)
	}
	if strings.Contains(text, "leaky@example.invalid") {
		t.Fatalf("错误文本里出现了邮箱:%q", text)
	}
	// ⚠️ 诊断价值必须留住:上游的理由还在。
	if !strings.Contains(text, "invalid url") {
		t.Fatalf("错误文本里丢了上游的理由:%q", text)
	}
}

// 错误**链**里也不许出现代理口令。
//
// ⚠️ 顶层文本干净**不代表错误链干净**:调用方若写
// `var ue *url.Error; errors.As(err, &ue)`,再打印 ue.Error() 或 ue.URL,
// **代理口令就又出来了** ⇒ 链这一面必须单独钉住。
//
// ⚠️ 上游(tls-client)的 url.Parse 失败就是 *url.Error,它的 URL 字段
// **原样**是我们传进去的那一串 ⇒ 链上确实会带着带口令的地址。
func TestProxyErrorChainCarriesNoProxyPassword(t *testing.T) {
	clearOpenAIEnv(t)

	inner := &url.Error{
		Op:  "parse",
		URL: testProxyNorm,
		Err: errors.New(`invalid port ":x" after host`),
	}
	err := proxySetError(testProxyRaw, testProxyNorm, inner)

	// 顶层文本。
	if strings.Contains(err.Error(), testProxyPass) {
		t.Fatalf("顶层文本里出现了代理口令:%q", err.Error())
	}
	// 链:errors.Unwrap(err)。
	unwrapped := errors.Unwrap(err)
	if unwrapped == nil {
		t.Fatal("错误链被断了 —— 链上必须还有一层可查")
	}
	if strings.Contains(unwrapped.Error(), testProxyPass) {
		t.Fatalf("错误链里出现了代理口令:%q", unwrapped.Error())
	}
	// 链:errors.As(err, &ue) ⇒ ue.URL。
	var ue *url.Error
	if !errors.As(err, &ue) || ue == nil {
		t.Fatal("errors.As 拿不到 *url.Error")
	}
	if strings.Contains(ue.URL, testProxyPass) {
		t.Fatalf("错误链的 url.Error.URL 里出现了代理口令:%q", ue.URL)
	}
	// ⚠️ 诊断价值必须留住:host:port 还在。
	if !strings.Contains(ue.URL, "127.0.0.1:18080") {
		t.Fatalf("错误链里没有代理地址的 host:port:%q", ue.URL)
	}
}
