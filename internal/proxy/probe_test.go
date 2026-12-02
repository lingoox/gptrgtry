package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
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

	// 口令必须已经被抹成 xxxxx(Redact 的行为)。
	if !strings.Contains(msg, "xxxxx") {
		t.Errorf("错误文本里没有 xxxxx(脱敏痕迹): %v", err)
	}
	// ⚠️ 口令本身绝不许出现。
	if strings.Contains(msg, password) {
		t.Errorf("错误文本里出现了口令: %v", err)
	}
}
