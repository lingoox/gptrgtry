package imgapi

import (
	"errors"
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
