package gateway

import (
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
}

// T44.2 —— clientAddr 解析不出来 ⇒ 报错。
func TestClientAddrRejectsUnparseableAddr(t *testing.T) {
	for _, addr := range []string{"not-an-address", "example.com:80", "", "192.0.2.1"} {
		if _, err := clientAddr(newAddrReq(addr)); err == nil {
			t.Fatalf("远端地址 %q 解析失败却没报错", addr)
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

// T44.5 —— defaultRateLimitKey 走 clientAddr;解析失败时退回原始串。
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
}
