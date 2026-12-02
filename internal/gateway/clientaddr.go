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
	// ⚠️ **去掉 zone** —— zone 是本地网卡的名字,不是客户端身份的一部分;
	// 留着它 ⇒ netip.Prefix.Contains 对带 zone 的地址**恒为 false**
	// ⇒ 白名单会把走 link-local 的 v6 客户端**误判成 403**。
	addr = addr.WithZone("")
	// ⚠️ **Unmap** —— ::ffff:1.2.3.4 与 1.2.3.4 是同一个客户端,
	// 不归一化就会被当成两个不同的 key。
	return addr.Unmap(), nil
}

// clientHost 在**认不出 IP** 时给出「不带端口的原始 host」。
//
// ⚠️ **口径必须与 P4-3 落地前的 defaultRateLimitKey 逐字一致** ——
// 那时是 `net.SplitHostPort` 取 host ⇒ **端口被丢掉**。
// ⚠️ **必须丢掉端口** —— 带着端口的话,同一个客户端换个源端口就换一个桶
// ⇒ **per-key 限流会被绕开**;丢掉端口 ⇒ 退化成一个**共享**的桶(宁可过严,不可放过)。
func clientHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
