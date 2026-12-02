package gateway

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
)

// errNoClientAddr 表示「认不出客户端地址」。
//
// ⚠️ **这个错误只在本包内流转** —— 它不会进任何对外的响应文本。
var errNoClientAddr = errors.New("认不出客户端地址")

// clientAddr 取这个请求的客户端地址。
//
// ⚠️ **只认 RemoteAddr** —— X-Forwarded-For / X-Real-IP 都是可伪造的头,
// 认了它们,白名单与限流就都成了摆设(L3)。
// ⚠️ **全仓唯一一处解析客户端地址的地方** —— 白名单与限流共用它(L2);
// 以后要支持「部署在已知代理后面」,只改这一个函数。
func clientAddr(r *http.Request) (netip.Addr, error) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, errNoClientAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}, errNoClientAddr
	}
	// ⚠️ **Unmap** —— ::ffff:1.2.3.4 与 1.2.3.4 是同一个客户端,
	// 不归一化就会被当成两个不同的 key。
	return addr.Unmap(), nil
}
