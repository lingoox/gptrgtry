package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// T1.14 默认探活器的「已脱敏」承诺要有自动化守卫(M163)。
//
// ⚠️ ExitProber 的契约里写着「✅ 默认的 Prober 已经这么做(它用 Redact(proxyURL))」——
// 那是契约里**唯一带具体行为承诺**的一句,却曾经没有任何自动化守卫:
// 将来有人把 Redact(proxyURL) 改成 proxyURL,测试不会报,
// 口令会直接进错误文本、再被下游用 %w 透传进导入报告。
//
// ⚠️ **完全离线**:回显服务用 httptest 起在 127.0.0.1,
// 代理用 127.0.0.1 的**死端口**(连不上 ⇒ 探活失败 ⇒ 走错误分支),
// 不触达任何真实域名。
func TestProber_ProbeErrorDoesNotLeakPassword(t *testing.T) {
	// 回显服务:只监听 127.0.0.1,测试里**不会**真的走通它
	// (请求会先经过那个死端口代理,必然失败)。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ip=127.0.0.1"))
	}))
	defer srv.Close()

	const password = "test-proxy-password"
	// 死端口:没人监听 ⇒ 连接被拒 ⇒ 探活失败。
	const proxyURL = "http://user:" + password + "@127.0.0.1:9"

	p := &Prober{URLs: []string{srv.URL}, Timeout: 2 * time.Second}
	_, err := p.Probe(context.Background(), proxyURL)
	if err == nil {
		t.Fatal("死端口的探活居然成功了")
	}
	msg := err.Error()

	// ⚠️ **不许断言 util 的掩码字面量**("xxxxx"):那是 internal/util 的
	// **实现细节** ⇒ util 哪天改标记,这个用例就假红(账本 **M721**)。
	// 改成断言「**host:port 还在**」—— 诊断价值才是本用例真正要钉的东西。
	if !strings.Contains(msg, "127.0.0.1:9") {
		t.Errorf("错误文本里没有代理地址的 host:port: %v", err)
	}
	// ⚠️ 口令本身绝不许出现。
	if strings.Contains(msg, password) {
		t.Errorf("错误文本里出现了口令: %v", err)
	}
}

// 「无协议写法」的代理地址(上游原样回显)⇒ 口令不许出现在文本里。
//
// ⚠️ 这一条钉的是「**原始地址逐字替换**」那一步 ——
// 裸形态(`user:pass@host:port`)**不是 URL** ⇒ 「文本里像 URL 的片段」那条规则
// 认不出来 ⇒ **只有逐字替换能挡住它**。
// 而上游(tls-client)是**原样回显**地址的 ⇒ 少了这一步,口令就出去了。
func TestProxySetErrorBareAddressCarriesNoPassword(t *testing.T) {
	// ⚠️ 占位口令不带任何凭据词(否则别的规则会顺手抹掉 ⇒ 断言恒真);
	// 主机用 127.0.0.1(域名会被邮箱规则认走 ⇒ 同样恒真)。
	const password = "not-a-real-pw-4821"
	const bare = "testuser:" + password + "@127.0.0.1:18081"

	upstream := errors.New("invalid url `" + bare + "`")
	err := proxySetError(bare, upstream)
	text := err.Error()

	if strings.Contains(text, password) {
		t.Fatalf("错误文本里出现了代理口令:%q", text)
	}
	if strings.Contains(text, bare) {
		t.Fatalf("错误文本里出现了原始代理地址:%q", text)
	}
}

// 探活的代理错误分支:错误**链**里也不许出现代理口令。
//
// ⚠️ 顶层文本干净**不代表错误链干净**:调用方若写
// `var ue *url.Error; errors.As(err, &ue)`,再打印 ue.Error() 或 ue.URL,
// **代理口令就又出来了** —— 而探活的错误会一路带进导入报告。
//
// ⚠️ 上游(tls-client)的 url.Parse 失败就是 *url.Error,它的 URL 字段
// **原样**是我们传进去的那一串 ⇒ 链上确实会带着带口令的地址。
func TestProxySetErrorChainCarriesNoPassword(t *testing.T) {
	// ⚠️ 占位口令不带任何凭据词(否则别的规则会顺手抹掉 ⇒ 断言恒真);
	// 主机用 127.0.0.1(域名会被邮箱规则认走 ⇒ 同样恒真)。
	const password = "not-a-real-pw-4821"
	const proxyURL = "http://testuser:" + password + "@127.0.0.1:18081"

	inner := &url.Error{
		Op:  "parse",
		URL: proxyURL,
		Err: errors.New(`invalid port ":x" after host`),
	}
	err := proxySetError(proxyURL, inner)

	// 顶层文本。
	if strings.Contains(err.Error(), password) {
		t.Fatalf("顶层文本里出现了代理口令:%q", err.Error())
	}
	// 链:errors.Unwrap(err)。
	unwrapped := errors.Unwrap(err)
	if unwrapped == nil {
		t.Fatal("错误链被断了 —— 链上必须还有一层可查")
	}
	if strings.Contains(unwrapped.Error(), password) {
		t.Fatalf("错误链里出现了代理口令:%q", unwrapped.Error())
	}
	// 链:errors.As(err, &ue) ⇒ ue.URL。
	var ue *url.Error
	if !errors.As(err, &ue) || ue == nil {
		t.Fatal("errors.As 拿不到 *url.Error")
	}
	if strings.Contains(ue.URL, password) {
		t.Fatalf("错误链的 url.Error.URL 里出现了代理口令:%q", ue.URL)
	}
	// ⚠️ 诊断价值必须留住:host:port 还在。
	if !strings.Contains(ue.URL, "127.0.0.1:18081") {
		t.Fatalf("错误链里没有代理地址的 host:port:%q", ue.URL)
	}
}
