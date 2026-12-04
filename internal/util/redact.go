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
func RedactProxy(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}

	// 带协议的写法:交给标准库解析,转义由标准库负责。
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return "***"
		}
		// 只遮口令,用户名保留(与 url.URL.Redacted() 一致)。
		if u.User != nil {
			if _, hasPass := u.User.Password(); hasPass {
				u.User = url.UserPassword(u.User.Username(), "xxxxx")
			}
		}
		// query 与 fragment 对代理地址没有意义,留着只会多给凭据留位置。
		u.RawQuery = ""
		u.ForceQuery = false
		u.Fragment = ""
		return u.String()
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
				return s
			}
		}
		// 后半截还有东西(多半是凭据)⇒ 可能藏着口令,不说。
		return "***"
	}
	parts := strings.SplitN(s, ":", 4)
	// 四段式 host:port:user:pass —— 口令里可以带 ':'(只切前三个冒号)。
	if len(parts) == 4 && isPortDigits(parts[1]) {
		host, port, user, pass := parts[0], parts[1], parts[2], parts[3]
		if pass != "" {
			return host + ":" + port + ":" + user + ":xxxxx"
		}
		if user != "" {
			return host + ":" + port + ":" + user
		}
		return host + ":" + port
	}
	// user:pass@host:port —— 按**最后一个** @ 切,口令里可以带 @。
	if idx := strings.LastIndex(s, "@"); idx >= 0 {
		userinfo, rest := s[:idx], s[idx+1:]
		user, pass, hasColon := strings.Cut(userinfo, ":")
		if hasColon && pass != "" {
			return user + ":xxxxx@" + rest
		}
		// 只有用户名 —— 用户名不是秘密,保留。
		return userinfo + "@" + rest
	}
	// host:port(没有凭据)。
	if len(parts) == 2 && isPortDigits(parts[1]) {
		return s
	}
	// 认不出来的写法:可能藏着口令,不说。
	return "***"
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
