package util

import (
	"net/url"
	"strings"
)

// RedactProxy 把代理地址里的**口令**抹掉,只留「有没有带凭据」这个信息。
//
// 它是全仓**唯一**的代理脱敏实现 —— internal/proxy.Redact 与
// internal/imgapi 里的代理脱敏都调它。
//
// # 为什么要放在 internal/util
//
// 以前有两份**手工对齐**的实现:internal/proxy.Normalize 一份、
// internal/imgapi 一份。Normalize 以后加新写法时,另一份不会跟着变 ⇒
// 两份迟早漂 ⇒ 漏掉的新写法会被退化成「原样返回」⇒ 口令泄漏。
//
// internal/util 是 **stdlib-only 的叶子包**(不 import 任何 internal/* 包),
// 两边都引它 ⇒ 既不引入新的依赖边,也不会成环
// (internal/imgapi 是纯协议库,不许 import internal/proxy 那个代理池子系统)。
//
// # 认的写法(与 internal/proxy.Normalize 支持的写法一致)
//
//  1. scheme://user:pass@host:port → scheme://user:xxxxx@host:port
//  2. user:pass@host:port         → user:xxxxx@host:port
//  3. host:port:user:pass         → host:port:user:xxxxx
//  4. host:port                   → 原样(没有凭据可遮)
//
// # 语义约定
//
//   - **用户名保留**(用户名不是秘密,与 url.URL.Redacted() 的取舍一致),
//     口令一律换成 "xxxxx";
//   - 只有用户名、没有口令时,原样保留;
//   - 协议形式里还带 query / fragment 的,一并抹掉
//     (代理地址不该有 query;留着就是给凭据留位置);
//   - **认不出来的写法一律返回 "***"** —— 宁可少说,也不能把口令说出去;
//   - 空串返回空串(不是 "***":那是「有东西但看不懂」的意思)。
//
// # 典型用法
//
// 错误文本里:
//
//	err := fmt.Errorf("proxy not applied (want %s, got %q)",
//		util.RedactProxy(want), util.RedactProxy(got))
//
// 日志里:
//
//	slog.Info("using proxy", "url", util.RedactProxy(proxyURL))
//
// # 与 HasProxyCredentials / RedactProxyCredentials 的区别
//
// 这三个函数**共用同一份形状分析**(analyzeProxy)⇒ 形状知识只有一份。
// 区别在**语义**:
//
//   - RedactProxy:**保守版**,给错误文本用。认不出来的写法一律 "***",
//     并且抹掉 query / fragment(代理地址不该有 query);
//   - HasProxyCredentials:**判定器**,只回答「这个写法是不是带凭据的代理地址」;
//   - RedactProxyCredentials:**保守版的反面** —— 只抹口令,其余(host / port /
//     用户名 / path / query / fragment)一律原样保留 ⇒ 诊断价值留住。
func RedactProxy(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	info := analyzeProxy(s)
	switch info.kind {
	case proxyScheme:
		// 代理地址不该有 query / fragment:留着就是给凭据留位置。
		info.u.RawQuery = ""
		info.u.ForceQuery = false
		info.u.Fragment = ""
		return info.u.String()
	case proxyUnknown:
		// 认不出来的写法:可能藏着口令,不说。
		return "***"
	default:
		return info.masked
	}
}

// HasProxyCredentials 判断 raw 是不是「**带凭据**的代理地址」。
//
// # 语义
//
//   - 只有**认得出代理形状**、**并且**里面确实有口令时,才返回 true;
//   - **认不出代理形状的写法一律返回 false** ——
//     ⚠️ 这一点很要紧:把「认不出」当成「有凭据」⇒ 每个普通值(文件路径、
//     数据库名、开关说明文字)都会被当成凭据抹掉 ⇒ 诊断价值全失;
//   - **只有用户名、没有口令** ⇒ false(用户名不是秘密,与 RedactProxy 的取舍一致);
//   - IPv6 方括号写法后半截还带东西(`[::1]:8080:bob:pw`)⇒ true
//     (那种形态认不准,但里面多半藏着口令 ⇒ 宁可多抹)。
//
// # 典型用法
//
//	if util.HasProxyCredentials(v) {
//	    v, _ = util.RedactProxyCredentials(v)
//	}
//
// # 为什么要有它(而不是拿 RedactProxy 的返回值判断)
//
// RedactProxy 对**认不出来**的写法返回 "***" ⇒ 拿它的返回值当「有没有凭据」
// 的判据 ⇒ 每个普通值都会被抹成 "***" ⇒ **诊断价值全失**。
// ⇒ 必须有一个**只回答是 / 不是**的判定器。
func HasProxyCredentials(raw string) bool {
	info := analyzeProxy(strings.TrimSpace(raw))
	return info.hasCred
}

// RedactProxyCredentials 把 raw 里的**代理口令**抹掉,其余**原样保留**。
//
// # 语义
//
//   - 返回的 masked 是「只把口令换成 "xxxxx"」的形态:
//     host / port / 用户名 / path / query / fragment 一律**原样保留**
//     ⇒ **诊断价值留住**(要看得出连的是哪个地址、带哪些参数);
//   - 返回的 hasCred 是「raw 到底带没带口令」;
//   - **认不出代理形状 ⇒ masked 原样返回、hasCred = false**
//     (⚠️ 同 HasProxyCredentials:宁可少抹,也不把普通值全抹掉);
//   - 空串 ⇒ ("", false)。
//
// # 与 RedactProxy 的区别
//
// RedactProxy 是**保守版**:认不出来的写法一律 "***",并且抹掉 query / fragment。
// 本函数是「**只抹口令、别的都留住**」那一版 ——
// 用在「这个值是不是凭据?是才抹」这种场合(判定交给 HasProxyCredentials)。
//
// # 典型用法
//
//	if util.HasProxyCredentials(v) {
//	    v, _ = util.RedactProxyCredentials(v)
//	}
func RedactProxyCredentials(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	info := analyzeProxy(s)
	if !info.hasCred {
		return s, false
	}
	return info.masked, true
}

// proxyKind 是代理地址的形状类别。
type proxyKind int

const (
	// proxyUnknown:形状**认不出来**(普通文本,或者形态怪到不敢下手)。
	proxyUnknown proxyKind = iota
	// proxyScheme:scheme://… 形态。
	proxyScheme
	// proxyIPv6:方括号写法的 IPv6。
	proxyIPv6
	// proxyFour:host:port:user:pass 四段式。
	proxyFour
	// proxyUserInfo:user:pass@host:port 形态。
	proxyUserInfo
	// proxyHostPort:host:port(没有凭据)。
	proxyHostPort
)

// proxyInfo 是代理地址的形状解析结果。
type proxyInfo struct {
	kind    proxyKind
	masked  string   // 只把口令换成 "xxxxx",其余原样保留
	hasCred bool     // 里面到底有没有口令
	u       *url.URL // scheme 形态时的解析结果(调用方可能还要改 query/fragment)
}

// analyzeProxy 解析 raw 的代理形状。
//
// ⚠️ **这是全仓唯一一处「代理长什么样」的知识** ——
// RedactProxy / HasProxyCredentials / RedactProxyCredentials 都调它
// ⇒ 形状只有一份 ⇒ 加新写法时只改这一处(两份手工对齐的实现迟早漂)。
func analyzeProxy(raw string) proxyInfo {
	s := strings.TrimSpace(raw)
	if s == "" {
		return proxyInfo{kind: proxyUnknown}
	}

	// 带协议的写法:交给标准库解析,转义由标准库负责。
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			// 解析不了 ⇒ 形态认不出来。
			return proxyInfo{kind: proxyUnknown}
		}
		info := proxyInfo{kind: proxyScheme, u: u}
		if u.User != nil {
			if _, hasPass := u.User.Password(); hasPass {
				// 只遮口令,用户名保留(与 url.URL.Redacted() 一致)。
				u.User = url.UserPassword(u.User.Username(), "xxxxx")
				info.hasCred = true
			}
		}
		info.masked = u.String()
		return info
	}

	// 裸写法。IPv6([::1]:8080)里面全是冒号,不能按四段式切。
	//
	// ⚠️ **只放行「[ipv6]:port」**——后半截没有凭据的写法。
	// 厂商也导出「[ipv6]:port:user:pass」这种四段式(方括号 + 四段),
	// 那一支若原样返回 ⇒ **口令整条出去** ⇒ 与本函数自己的承诺矛盾。
	// ⇒ 判据是「`]:` 后面是不是只剩端口」,**不是**切四段式。
	if strings.HasPrefix(s, "[") {
		if i := strings.Index(s, "]:"); i > 0 {
			if isPortDigits(s[i+2:]) {
				return proxyInfo{kind: proxyIPv6, masked: s}
			}
		}
		// 后半截还有东西(多半是凭据)⇒ 可能藏着口令,不说。
		return proxyInfo{kind: proxyIPv6, masked: "***", hasCred: true}
	}

	parts := strings.SplitN(s, ":", 4)
	// 四段式 host:port:user:pass —— 口令里可以带 ':'(只切前三个冒号)。
	if len(parts) == 4 && isPortDigits(parts[1]) {
		host, port, user, pass := parts[0], parts[1], parts[2], parts[3]
		if pass != "" {
			return proxyInfo{kind: proxyFour, masked: host + ":" + port + ":" + user + ":xxxxx", hasCred: true}
		}
		if user != "" {
			return proxyInfo{kind: proxyFour, masked: host + ":" + port + ":" + user}
		}
		return proxyInfo{kind: proxyFour, masked: host + ":" + port}
	}
	// user:pass@host:port —— 按**最后一个** @ 切,口令里可以带 @。
	if idx := strings.LastIndex(s, "@"); idx >= 0 {
		userinfo, rest := s[:idx], s[idx+1:]
		user, pass, hasColon := strings.Cut(userinfo, ":")
		if hasColon && pass != "" {
			return proxyInfo{kind: proxyUserInfo, masked: user + ":xxxxx@" + rest, hasCred: true}
		}
		// 只有用户名 —— 用户名不是秘密,保留。
		return proxyInfo{kind: proxyUserInfo, masked: userinfo + "@" + rest}
	}
	// host:port(没有凭据)。
	if len(parts) == 2 && isPortDigits(parts[1]) {
		return proxyInfo{kind: proxyHostPort, masked: s}
	}
	// 认不出来的写法:可能藏着口令,但**不认形状** ⇒ 不当成「带凭据的代理地址」。
	return proxyInfo{kind: proxyUnknown}
}

// isPortDigits 判断字符串是不是全数字(端口)。
func isPortDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
