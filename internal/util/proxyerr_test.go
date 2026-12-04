package util

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

// ⚠️ **占位口令不许自带凭据词**(password / token / secret / key …):
// 否则别的脱敏规则(RedactSecrets 的「标签=值」那条)会顺手把它抹掉
// ⇒ 「口令不许出现」那条断言就变成恒真,钉不住任何东西。
//
// ⚠️ 主机用 **127.0.0.1**(不是域名)——
// RedactSecrets 的邮箱规则会把 `口令@主机.域名` 认成邮箱
// ⇒ 同样会让断言恒真。
const (
	// testProxyPass 是占位代理口令(纯占位值,不是真凭据)。
	testProxyPass = "not-a-real-pw-4821"
	// testProxyAddr 是带口令的**协议形态**占位代理地址。
	testProxyAddr = "http://testuser:" + testProxyPass + "@127.0.0.1:18080"
	// testProxyBare 是带口令的**裸形态**占位代理地址(不带协议)。
	testProxyBare = "testuser:" + testProxyPass + "@127.0.0.1:18080"
)

// 代理错误的文本里**不许**出现代理口令。
//
// ⚠️ 断言查的是**口令的真实值**不出现 —— 不是「"xxxxx" 出现没出现」
// (后者对「整条地址被抹成 ***」也是恒真的)。
//
// ⚠️ 两种形态都要测:协议形态(`http://user:pass@host:port`)与
// 裸形态(`user:pass@host:port`)—— 项目支持的写法里有一半**不带协议**。
func TestNewProxyError_NeverEchoesPassword(t *testing.T) {
	for _, raw := range []string{
		testProxyAddr,
		testProxyBare,
		"127.0.0.1:18080:testuser:" + testProxyPass,
	} {
		upstream := errors.New("invalid url `" + raw +
			"`, make sure to specify full url like https://username:password@hostname.com:443/")
		err := NewProxyError("set proxy", raw, []string{raw}, upstream)
		text := err.Error()

		if strings.Contains(text, testProxyPass) {
			t.Errorf("错误文本里出现了代理口令(%q):%q", raw, text)
		}
		if strings.Contains(text, raw) {
			t.Errorf("错误文本里出现了原始代理地址(%q):%q", raw, text)
		}
		// ⚠️ 诊断价值必须留住:脱敏后的地址(host / 端口 / 用户名的形状)还在。
		if !strings.Contains(text, "127.0.0.1:18080") {
			t.Errorf("错误文本里没有脱敏后的代理地址(%q):%q", raw, text)
		}
		// 上游的理由也要留着 —— 抹的是凭据,不是诊断信息。
		if !strings.Contains(text, "invalid url") {
			t.Errorf("错误文本里丢了上游的理由(%q):%q", raw, text)
		}
	}
}

// 「无协议写法」的地址必须被**逐字替换**挡住。
//
// ⚠️ 这一条钉的是**第一步**(原始地址逐字替换)——
// 裸形态(`user:pass@host:port`)**不是 URL** ⇒ 第二步的 URL 规则认不出来
// ⇒ 只有第一步能挡住它。上游是**原样回显**地址的 ⇒ 少了这一步,口令就出去了。
func TestNewProxyError_BareAddressIsReplacedVerbatim(t *testing.T) {
	upstream := errors.New("invalid url `" + testProxyBare + "`")
	err := NewProxyError("set proxy", testProxyBare, []string{testProxyBare}, upstream)
	text := err.Error()

	if strings.Contains(text, testProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%q", text)
	}
	if strings.Contains(text, testProxyBare) {
		t.Fatalf("错误文本里出现了原始代理地址:%q", text)
	}
	// 逐字替换的占位符应该在那儿(证明这一步真的跑了)。
	if !strings.Contains(text, "<proxy>") {
		t.Fatalf("错误文本里没有逐字替换的占位符:%q", text)
	}
}

// 错误**链**里也不许出现代理口令。
//
// ⚠️ 顶层文本干净**不代表错误链干净**:调用方若写
// `var ue *url.Error; errors.As(err, &ue)`,再打印 ue.Error() 或 ue.URL,
// **代理口令就又出来了** ⇒ 链这一面必须单独钉住。
func TestNewProxyError_ChainCarriesNoPassword(t *testing.T) {
	inner := &url.Error{
		Op:  "parse",
		URL: testProxyAddr,
		Err: errors.New(`invalid port ":x" after host`),
	}
	err := NewProxyError("set proxy", testProxyAddr, []string{testProxyAddr}, inner)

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

// 链上的**内层**错误也不许带凭据 ——
// url.Error.Err 的文本里若夹带地址,一样会出去。
func TestNewProxyError_ChainInnerErrorCarriesNoPassword(t *testing.T) {
	inner := &url.Error{
		Op:  "parse",
		URL: testProxyAddr,
		Err: errors.New("dial `" + testProxyBare + "`: refused"),
	}
	err := NewProxyError("set proxy", testProxyAddr, []string{testProxyAddr, testProxyBare}, inner)

	unwrapped := errors.Unwrap(err)
	if unwrapped == nil {
		t.Fatal("错误链被断了 —— 链上必须还有一层可查")
	}
	if strings.Contains(unwrapped.Error(), testProxyPass) {
		t.Fatalf("错误链里出现了代理口令:%q", unwrapped.Error())
	}
}

// 凭据词(token= / 邮箱 / JWT / cookie)在代理错误文本里必须被兜住。
//
// ⚠️ 这一条是 X-11 给 internal/auth / internal/proxy **新加**的行为
// (以前只有 internal/imgapi 有,账本 **M728**)。
func TestNewProxyError_RedactsCredentialWords(t *testing.T) {
	upstream := errors.New("invalid url `" + testProxyAddr +
		"`, upstream said token=abc123XYZ and mail leaky@example.invalid")
	err := NewProxyError("set proxy", testProxyAddr, []string{testProxyAddr}, upstream)
	text := err.Error()

	if strings.Contains(text, "abc123XYZ") {
		t.Fatalf("错误文本里出现了 token 的值:%q", text)
	}
	if strings.Contains(text, "leaky@example.invalid") {
		t.Fatalf("错误文本里出现了邮箱:%q", text)
	}
	// 诊断价值必须留住:上游的理由还在。
	if !strings.Contains(text, "invalid url") {
		t.Fatalf("错误文本里丢了上游的理由:%q", text)
	}
}

// 「代理没生效」那条错误:want 与 got **都**不许带出口令。
func TestProxyNotAppliedError_RedactsBothSides(t *testing.T) {
	err := ProxyNotAppliedError("imgapi: ", testProxyAddr,
		"http://testuser:"+testProxyPass+"@127.0.0.1:18081")
	text := err.Error()

	if strings.Contains(text, testProxyPass) {
		t.Fatalf("错误文本里出现了代理口令:%q", text)
	}
	if strings.Contains(text, testProxyAddr) {
		t.Fatalf("错误文本里出现了原始代理地址:%q", text)
	}
	// ⚠️ 诊断价值必须留住:脱敏后的地址(host / 端口)的形状还在。
	if !strings.Contains(text, "127.0.0.1:18080") {
		t.Fatalf("错误文本里没有脱敏后的代理地址:%q", text)
	}
	// 前缀由调用方给 —— 下游文案与既有用例都依赖它。
	if !strings.HasPrefix(text, "imgapi: proxy not applied") {
		t.Fatalf("错误文本的前缀不对:%q", text)
	}
}

// 文本前缀由**各包**给,util 不统一 ——
// 否则下游文案与既有用例会变。
func TestNewProxyError_PrefixIsCallers(t *testing.T) {
	for _, prefix := range []string{"imgapi: set proxy", "auth: set proxy", "set proxy"} {
		err := NewProxyError(prefix, testProxyAddr, []string{testProxyAddr}, errors.New("boom"))
		if !strings.HasPrefix(err.Error(), prefix+": ") {
			t.Errorf("错误文本=%q,应该以 %q 开头", err.Error(), prefix+": ")
		}
	}
}
