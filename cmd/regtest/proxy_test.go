package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gptrgtry/internal/proxy"
)

// writePoolFile 写一个临时的代理池文件。
func writePoolFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "proxies.txt")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写代理池文件: %v", err)
	}
	return path
}

// TestResolveProxy_FromFile 代理池文件里的第一条应该被选中。
func TestResolveProxy_FromFile(t *testing.T) {
	path := writePoolFile(t, "http://1.2.3.4:8080\n5.6.7.8:9000\n")

	o := options{proxyFile: path}
	// 不探活:探活要真的走网络,测试里没法让假代理连通。
	o.proxyCheck = false

	got, err := resolveProxy(context.Background(), o, true)
	if err != nil {
		t.Fatalf("resolveProxy 报错: %v", err)
	}
	if got == nil {
		t.Fatal("resolveProxy 返回 nil,想要一条代理")
	}
	if got.URL != "http://1.2.3.4:8080" {
		t.Errorf("URL = %q, want %q", got.URL, "http://1.2.3.4:8080")
	}
}

// TestResolveProxy_ExplicitProxy 没有池子时用 -proxy 给的地址。
func TestResolveProxy_ExplicitProxy(t *testing.T) {
	got, err := resolveProxy(context.Background(), options{proxy: "http://9.9.9.9:7890"}, true)
	if err != nil {
		t.Fatalf("resolveProxy 报错: %v", err)
	}
	if got == nil || got.URL != "http://9.9.9.9:7890" {
		t.Fatalf("= %v, want http://9.9.9.9:7890", got)
	}
}

// TestResolveProxy_NoProxyAtAll 什么都没给就是直连(nil)。
func TestResolveProxy_NoProxyAtAll(t *testing.T) {
	got, err := resolveProxy(context.Background(), options{}, true)
	if err != nil {
		t.Fatalf("resolveProxy 报错: %v", err)
	}
	if got != nil {
		t.Fatalf("= %v, want nil(直连)", got)
	}
}

// TestResolveProxy_AppliesSharedCredentials 池子里的 host:port 要套上命令行给的账号密码。
func TestResolveProxy_AppliesSharedCredentials(t *testing.T) {
	path := writePoolFile(t, "1.2.3.4:8080\n")

	o := options{proxyFile: path, proxyUser: "bob", proxyPass: "s3cret"}
	o.proxyCheck = false

	got, err := resolveProxy(context.Background(), o, true)
	if err != nil {
		t.Fatalf("resolveProxy 报错: %v", err)
	}
	if got.URL != "http://bob:s3cret@1.2.3.4:8080" {
		t.Fatalf("URL = %q, want %q", got.URL, "http://bob:s3cret@1.2.3.4:8080")
	}
	// 打印用的脱敏形式不能带密码。
	if strings.Contains(proxy.Redact(got.URL), "s3cret") {
		t.Errorf("脱敏后还带着密码: %q", proxy.Redact(got.URL))
	}
}

// TestListProxyPool 列出池子里的每一条(不探活时只打印地址)。
func TestListProxyPool(t *testing.T) {
	path := writePoolFile(t, "http://1.2.3.4:8080\nhttp://5.6.7.8:9000\n")

	stdout, _ := captureStdoutStderr(t, func() {
		if err := listProxyPool(context.Background(), options{proxyFile: path}); err != nil {
			t.Fatalf("listProxyPool 报错: %v", err)
		}
	})
	if !strings.Contains(stdout, "http://1.2.3.4:8080") || !strings.Contains(stdout, "http://5.6.7.8:9000") {
		t.Errorf("stdout = %q, want both proxies listed", stdout)
	}
}

// TestParseProxyFields 字段映射的解析。
func TestParseProxyFields(t *testing.T) {
	got, err := parseProxyFields("ip,port,u,p")
	if err != nil {
		t.Fatalf("parseProxyFields 报错: %v", err)
	}
	if got.Host != "ip" || got.Port != "port" || got.User != "u" || got.Pass != "p" {
		t.Errorf("= %+v, want ip/port/u/p", got)
	}
	// 留空用默认值(零值即可,NewAPIProvider 会填默认)。
	empty, err := parseProxyFields("")
	if err != nil {
		t.Fatalf("parseProxyFields 报错: %v", err)
	}
	if empty != (proxy.Fields{}) {
		t.Errorf("= %+v, want 零值", empty)
	}
	// 段数不对要报错:字段错位会让代理拼错。
	if _, err := parseProxyFields("ip,port"); err == nil {
		t.Error("两段应该报错")
	}
}

// TestParseProxyHeaders 额外请求头的解析。
func TestParseProxyHeaders(t *testing.T) {
	got, err := parseProxyHeaders(stringList{"X-Api-Key: abc", "X-Tenant: t1"})
	if err != nil {
		t.Fatalf("parseProxyHeaders 报错: %v", err)
	}
	if got.Get("X-Api-Key") != "abc" || got.Get("X-Tenant") != "t1" {
		t.Errorf("= %v", got)
	}
	if _, err := parseProxyHeaders(stringList{"no-colon"}); err == nil {
		t.Error("缺冒号应该报错")
	}
}

// TestCodeQueue_ConsumesInOrder -code 给了多个码时要按轮次消费。
//
// 验证码是一次性的:同一个码提交两次会拿到 409 invalid_state。
func TestCodeQueue_ConsumesInOrder(t *testing.T) {
	q := newCodeQueue("111111, 222222")
	if got := q.next(); got != "111111" {
		t.Errorf("第一个 = %q, want 111111", got)
	}
	if got := q.next(); got != "222222" {
		t.Errorf("第二个 = %q, want 222222", got)
	}
	if got := q.next(); got != "" {
		t.Errorf("取完了应该返回空串, got %q", got)
	}
}

// TestValidate_ProxySourcesAreExclusive -proxy 和代理池不能同时给。
func TestValidate_ProxySourcesAreExclusive(t *testing.T) {
	o := options{email: "a@example.com", proxy: "http://1.2.3.4:8080", proxyFile: "proxies.txt"}
	if err := o.validate(); err == nil {
		t.Error("-proxy 与 -proxy-file 同时给应该报错")
	}
	o2 := options{email: "a@example.com", proxyFile: "p.txt", proxyAPI: "https://pool/api"}
	if err := o2.validate(); err == nil {
		t.Error("-proxy-file 与 -proxy-api 同时给应该报错")
	}
}

// TestValidate_WatchRequiresRefreshToken -watch 没有 refresh_token 时不能默默跑去注册。
func TestValidate_WatchRequiresRefreshToken(t *testing.T) {
	o := options{email: "a@example.com", watchMinutes: 5}
	if err := o.validate(); err == nil {
		t.Error("-watch 没有 -refresh-token 应该报错")
	}
	o2 := options{email: "a@example.com", watchMinutes: 5, refreshToken: "rt", doRegister: true}
	if err := o2.validate(); err == nil {
		t.Error("-watch 与 -register 同时给应该报错")
	}
}

// TestResolveProxy_ExplicitProxyWithCredentials -proxy 也要套上命令行给的账号密码。
//
// 之前凭据只在代理池这一条路上生效,-proxy 这条路直接丢掉 ——
// 用户给了带认证的代理,实际发出去的是无认证请求,代理回 407,
// 而注册流程是在半路失败的。
func TestResolveProxy_ExplicitProxyWithCredentials(t *testing.T) {
	got, err := resolveProxy(context.Background(), options{
		proxy:     "http://1.2.3.4:8080",
		proxyUser: "u",
		proxyPass: "p",
	}, true)
	if err != nil {
		t.Fatalf("resolveProxy 报错: %v", err)
	}
	if got == nil || got.URL != "http://u:p@1.2.3.4:8080" {
		t.Fatalf("= %v, want http://u:p@1.2.3.4:8080", got)
	}
}

// TestListProxyPool_WithCredentials 加了账号密码,池子不该变空。
//
// 之前套凭据的包装器无条件实现了列举接口,内层不支持列举时返回空列表,
// 表现成「一加账号密码,代理池就变成 0 条」。
func TestListProxyPool_WithCredentials(t *testing.T) {
	stdout, _ := captureStdoutStderr(t, func() {
		if err := listProxyPool(context.Background(), options{
			proxy:     "http://1.2.3.4:8080",
			proxyUser: "u",
			proxyPass: "p",
		}); err != nil {
			t.Fatalf("listProxyPool 报错: %v", err)
		}
	})
	if !strings.Contains(stdout, "1.2.3.4:8080") {
		t.Errorf("stdout = %q, want 代理被列出来", stdout)
	}
	if !strings.Contains(stdout, "代理池: 1 条") {
		t.Errorf("stdout = %q, want 池子里有 1 条", stdout)
	}
}

// TestListProxies_DoesNotRunRefresh -list-proxies 不能顺带跑一次 refresh。
//
// refresh 会让服务端轮换并作废旧的 refresh_token —— 用户只是想去看看代理池。
//
// ⚠️ 这条走的是 exitCode() ⇒ parseFlags ⇒ run(),
// 而旗标的默认值来自环境变量 ⇒ 运营机器上的 OPENAI_PROXY_API / OPENAI_PROXY_FILE
// 会让 run() 去**真的**拉代理池(网络请求)。⇒ 先把环境变量清干净。
func TestListProxies_DoesNotRunRefresh(t *testing.T) {
	clearNetworkEnv(t)
	_, stderr := captureStdoutStderr(t, func() {
		exitCode([]string{"-list-proxies", "-refresh-token", "rt-token"}, os.Stderr)
	})
	// 没给代理池时的报错应该是「没配置代理」,而不是 refresh 相关的错误。
	if !strings.Contains(stderr, "代理") {
		t.Errorf("stderr = %q, want 提到代理", stderr)
	}
	if strings.Contains(stderr, "refresh") {
		t.Errorf("stderr = %q, 不该走 refresh 那条路", stderr)
	}
}

// TestResolveProxy_Sticky 粘性网关:身份决定出口,身份从邮箱派生。
func TestResolveProxy_Sticky(t *testing.T) {
	o := options{
		proxySticky:   "http://127.0.0.1:2260",
		proxyIdentity: "{platform}.{account}",
		proxyPlatform: "Default",
		proxyToken:    "my-token",
		email:         "user@example.com",
	}
	o.proxyCheck = false

	got, err := resolveProxy(context.Background(), o, true)
	if err != nil {
		t.Fatalf("resolveProxy 报错: %v", err)
	}
	if got == nil {
		t.Fatal("resolveProxy 返回 nil,想要一条代理")
	}
	if !strings.HasPrefix(got.URL, "http://Default.acct-") {
		t.Errorf("URL = %q, want 以 http://Default.acct- 开头", got.URL)
	}
	if !strings.HasSuffix(got.URL, ":my-token@127.0.0.1:2260") {
		t.Errorf("URL = %q, want 口令与网关地址在末尾", got.URL)
	}
	// 同一个邮箱两次跑要落到同一个身份(否则重试会换出口)。
	again, err := resolveProxy(context.Background(), o, true)
	if err != nil {
		t.Fatalf("第二次 resolveProxy 报错: %v", err)
	}
	if again.URL != got.URL {
		t.Errorf("同一个邮箱两次拿到不同的代理: %q vs %q", got.URL, again.URL)
	}
}

// TestValidate_StickyIsExclusive 粘性网关和别的代理来源不能同时给。
func TestValidate_StickyIsExclusive(t *testing.T) {
	o := options{email: "a@example.com", proxy: "http://1.2.3.4:8080", proxySticky: "http://127.0.0.1:2260"}
	if err := o.validate(); err == nil {
		t.Error("-proxy 与 -proxy-sticky 同时给应该报错")
	}
	o2 := options{email: "a@example.com", proxySticky: "http://127.0.0.1:2260", proxyFile: "p.txt"}
	if err := o2.validate(); err == nil {
		t.Error("-proxy-sticky 与 -proxy-file 同时给应该报错")
	}
}

// TestListProxyPool_Sticky 粘性网关模式下列出的是网关与身份。
func TestListProxyPool_Sticky(t *testing.T) {
	stdout, _ := captureStdoutStderr(t, func() {
		if err := listProxyPool(context.Background(), options{
			proxySticky:   "http://127.0.0.1:2260",
			proxyIdentity: "{platform}.{account}",
			proxyPlatform: "Default",
			proxyAccount:  "acct-1",
			email:         "user@example.com",
		}); err != nil {
			t.Fatalf("listProxyPool 报错: %v", err)
		}
	})
	if !strings.Contains(stdout, "粘性网关") {
		t.Errorf("stdout = %q, want 提到粘性网关", stdout)
	}
	if !strings.Contains(stdout, "Default.acct-1") {
		t.Errorf("stdout = %q, want 打印出身份", stdout)
	}
}
