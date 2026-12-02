package gateway

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// newAddrReq 造一个指定远端地址的请求。
//
// ⚠️ **httptest.NewRequest 的默认 RemoteAddr 是 "192.0.2.1:1234"** ——
// 要测别的地址就得自己改。
func newAddrReq(remoteAddr string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, ImagesPath, nil)
	req.RemoteAddr = remoteAddr
	return req
}

// T44.1 —— clientAddr 解析 host:port。
func TestClientAddrParsesRemoteAddr(t *testing.T) {
	addr, err := clientAddr(newAddrReq("192.0.2.7:5555"))
	if err != nil {
		t.Fatalf("解析远端地址: %v", err)
	}
	if addr.String() != "192.0.2.7" {
		t.Fatalf("地址 = %q,想要 %q", addr.String(), "192.0.2.7")
	}
	// ⚠️ **纯 IPv6** —— 不是 v4-mapped 的那条正常 v6 路径。
	v6, err := clientAddr(newAddrReq("[2001:db8::1]:443"))
	if err != nil {
		t.Fatalf("解析 IPv6 地址: %v", err)
	}
	if v6.String() != "2001:db8::1" {
		t.Fatalf("IPv6 地址 = %q,想要 %q", v6.String(), "2001:db8::1")
	}
	// ⚠️ **zone 必须被去掉** —— zone 是本地网卡名,不是客户端身份;
	// 留着它 ⇒ netip.Prefix.Contains 恒为 false ⇒ 白名单会误判 403。
	zoned, err := clientAddr(newAddrReq("[fe80::1%eth0]:443"))
	if err != nil {
		t.Fatalf("解析带 zone 的 IPv6 地址: %v", err)
	}
	if zoned.String() != "fe80::1" {
		t.Fatalf("带 zone 的地址 = %q,想要 %q(zone 必须被去掉)", zoned.String(), "fe80::1")
	}
}

// T44.2 —— clientAddr 解析不出来 ⇒ 报错。
func TestClientAddrRejectsUnparseableAddr(t *testing.T) {
	for _, addr := range []string{"not-an-address", "example.com:80", "", "192.0.2.1"} {
		_, err := clientAddr(newAddrReq(addr))
		if err == nil {
			t.Fatalf("远端地址 %q 解析失败却没报错", addr)
		}
		// ⚠️ **必须是哨兵错误** —— Task 2 的 fail-closed 分支靠它区分「认不出地址」。
		if !errors.Is(err, errNoClientAddr) {
			t.Fatalf("远端地址 %q 的错误 = %v,想要 %v", addr, err, errNoClientAddr)
		}
	}
}

// T44.3 —— clientAddr 归一化 v4-mapped 地址。
func TestClientAddrUnmapsV4Mapped(t *testing.T) {
	addr, err := clientAddr(newAddrReq("[::ffff:192.0.2.7]:5555"))
	if err != nil {
		t.Fatalf("解析 v4-mapped 地址: %v", err)
	}
	if addr.String() != "192.0.2.7" {
		t.Fatalf("v4-mapped 地址 = %q,想要 %q", addr.String(), "192.0.2.7")
	}
}

// T44.4 —— clientAddr 不认 X-Forwarded-For。
func TestClientAddrIgnoresForwardedFor(t *testing.T) {
	req := newAddrReq("192.0.2.7:5555")
	req.Header.Set("X-Forwarded-For", "10.0.0.1")
	req.Header.Set("X-Real-IP", "10.0.0.2")
	addr, err := clientAddr(req)
	if err != nil {
		t.Fatalf("解析远端地址: %v", err)
	}
	if addr.String() != "192.0.2.7" {
		t.Fatalf("带 XFF 的请求地址 = %q,想要 %q(不该认可伪造的头)", addr.String(), "192.0.2.7")
	}
}

// T44.5 —— defaultRateLimitKey 走 clientAddr;切不开端口时退回原始串,切得开但 host 不是 IP 时退回不带端口的 host。
func TestDefaultRateLimitKeyUsesClientAddr(t *testing.T) {
	if got := defaultRateLimitKey(newAddrReq("192.0.2.7:5555")); got != "192.0.2.7" {
		t.Fatalf("限流的键 = %q,想要 %q", got, "192.0.2.7")
	}
	if got := defaultRateLimitKey(newAddrReq("[::ffff:192.0.2.7]:5555")); got != "192.0.2.7" {
		t.Fatalf("v4-mapped 的限流键 = %q,想要 %q", got, "192.0.2.7")
	}
	if got := defaultRateLimitKey(newAddrReq("garbage")); got != "garbage" {
		t.Fatalf("解析失败时限流的键 = %q,想要原始串 %q", got, "garbage")
	}
	// ⚠️ **认不出 IP 时必须去掉端口** —— 带着端口的话,同一个客户端换个源端口
	// 就换一个桶 ⇒ **per-key 限流会被绕开**。
	if got := defaultRateLimitKey(newAddrReq("example.com:1234")); got != "example.com" {
		t.Fatalf("主机名地址的限流键 = %q,想要不带端口的 %q", got, "example.com")
	}
	if got := defaultRateLimitKey(newAddrReq("example.com:5678")); got != "example.com" {
		t.Fatalf("主机名地址的限流键 = %q,想要不带端口的 %q", got, "example.com")
	}
}
