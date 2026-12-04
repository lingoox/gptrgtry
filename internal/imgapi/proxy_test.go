package imgapi

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

// ⚠️ **占位口令不许自带凭据词**(password / token / secret / key …):
// 否则别的脱敏规则(redactSecrets 的「标签=值」那条)会顺手把它抹掉
// ⇒ 「口令不许出现」这条断言就变成恒真,钉不住任何东西。
//
// ⚠️ 主机用 **127.0.0.1**(不是域名)——
// redactSecrets 的邮箱规则会把 `口令@主机.域名` 认成邮箱
// ⇒ 同样会让断言恒真。
const (
	// testProxyPass 是占位代理口令(纯占位值,不是真凭据)。
	testProxyPass = "not-a-real-pw-4821"
	// testProxyAddr 是带口令的占位代理地址。
	testProxyAddr = "http://testuser:" + testProxyPass + "@127.0.0.1:18080"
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

// 代理错误分支的文本里**不许**出现代理口令。
//
// ⚠️ 这一条钉的是**错误拼装**那个纯函数(proxyError)——
// 上游(tls-client v1.15.1)的 SetProxy 会把「地址解析失败」这个错误**吞掉**
// 并返回 nil(见 client.go:311-326:回滚之后 `return c.applyProxy()`)
// ⇒ `imgapi: set proxy: %w` 那条分支**今天拿不到错误**
// ⇒ 用例只能钉「拼出来的那条错误长什么样」,**不许**去伪造上游行为。
//
// ⚠️ 上游的报错是**原样回显**代理地址的(tls-client 的 newConnectDialer:
// `invalid url `<地址>`, make sure to specify full url like …`)⇒ 这里照那个形状造。
func TestProxyErrorTextCarriesNoProxyPassword(t *testing.T) {
	clearOpenAIEnv(t)

	upstream := errors.New("invalid url `" + testProxyAddr +
		"`, make sure to specify full url like https://username:password@hostname.com:443/")

	err := proxyError("set proxy", testProxyAddr, upstream)
	text := err.Error()

	if strings.Contains(text, testProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%q", text)
	}
	if strings.Contains(text, testProxyAddr) {
		t.Fatalf("错误文本里出现了原始代理地址:%q", text)
	}
	// ⚠️ 诊断价值必须留住:脱敏后的地址(主机/端口/用户名的形状)还在。
	if !strings.Contains(text, "127.0.0.1:18080") {
		t.Fatalf("错误文本里没有脱敏后的代理地址:%q", text)
	}
	// 上游的理由也要留着 —— 抹的是凭据,不是诊断信息。
	if !strings.Contains(text, "invalid url") {
		t.Fatalf("错误文本里丢了上游的理由:%q", text)
	}
}

// 端到端:New 拿着一个**带口令**的代理地址 ⇒ 错误文本里不许出现那个口令。
//
// ⚠️ 这里用的协议是上游不认的("ftp")⇒ SetProxy 解析失败 ⇒
// 上游**静默回退直连**并返回 nil ⇒ 走「proxy not applied」那条分支。
func TestNew_ProxyErrorCarriesNoProxyPassword(t *testing.T) {
	clearOpenAIEnv(t)

	tpl := testTemplate(t)
	_, err := New(Config{
		AccessToken: "test-access-token",
		Fingerprint: tpl,
		DeviceID:    "device-under-test",
		Proxy:       "ftp://testuser:" + testProxyPass + "@127.0.0.1:18080",
	})
	if err == nil {
		t.Fatal("带口令的非法代理应该报错")
	}
	text := err.Error()
	if strings.Contains(text, testProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%q", text)
	}
	if !strings.Contains(text, "proxy not applied") {
		t.Fatalf("错误文本不是「代理没生效」那条:%q", text)
	}
}

// 「无协议写法」的代理地址(上游原样回显)⇒ 口令不许出现在文本里。
//
// ⚠️ 这一条钉的是「**原始地址逐字替换**」那一步 ——
// 裸形态(`user:pass@host:port`)**不是 URL** ⇒ 「文本里像 URL 的片段」那条规则
// 认不出来 ⇒ **只有逐字替换能挡住它**。
// 而上游(tls-client)是**原样回显**地址的 ⇒ 少了这一步,口令就出去了。
func TestProxyErrorBareAddressCarriesNoProxyPassword(t *testing.T) {
	clearOpenAIEnv(t)

	bare := "testuser:" + testProxyPass + "@127.0.0.1:18080"
	upstream := errors.New("invalid url `" + bare + "`")

	err := proxyError("set proxy", bare, upstream)
	text := err.Error()

	if strings.Contains(text, testProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%q", text)
	}
	if strings.Contains(text, bare) {
		t.Fatalf("错误文本里出现了原始代理地址:%q", text)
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
		URL: testProxyAddr,
		Err: errors.New(`invalid port ":x" after host`),
	}
	err := proxyError("set proxy", testProxyAddr, inner)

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
