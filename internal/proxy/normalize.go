package proxy

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"gptrgtry/internal/util"
)

// allowedSchemes 是允许的代理协议。
//
// http/https 走 CONNECT 隧道(住宅代理、机场节点都是这两种);
// socks5/socks5h/socks4 是 SOCKS 代理(代理商给的 socks5 端点常见)。
var allowedSchemes = map[string]bool{
	"http":    true,
	"https":   true,
	"socks5":  true,
	"socks5h": true,
	"socks4":  true,
	"socks4a": true,
}

// Normalize 把一行代理文本规范化成能直接交给 HTTP 客户端的 URL。
//
// 支持的写法(按判断顺序):
//
//  1. 完整 URL:http://user:pass@host:port、socks5://host:port
//  2. user:pass@host:port        → 补 http://
//  3. host:port:user:pass        → 补成 http://user:pass@host:port
//     (代理商导出清单里最常见的四段式)
//  4. host:port                  → 补 http://
//
// 端口必须显式给出(host:port),没有端口没法连。
// IPv6 必须用方括号写法([::1]:8080)——裸 IPv6 里全是冒号,
// 跟四段式/端口的判断会打架,所以不猜。
//
// 带账号密码的写法会用 url.UserPassword 组装,密码里的 @ / : / # 等字符
// 会被正确转义,不会把 URL 结构弄坏。
func Normalize(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("proxy: empty entry")
	}
	if strings.HasPrefix(s, "#") {
		return "", errors.New("proxy: comment line")
	}

	var u *url.URL
	if strings.Contains(s, "://") {
		parsed, err := url.Parse(s)
		if err != nil {
			// ⚠️ 不要把原始行拼进错误里:那一行可能带着代理的账号密码。
			// url.Parse 的错误本身也含 URL(url.Error 会带上),
			// 所以这里只取内层的理由,不带地址。
			return "", fmt.Errorf("proxy: 地址格式不对: %s", parseReason(err))
		}
		u = parsed
	} else {
		expanded, err := expandBare(s)
		if err != nil {
			return "", err
		}
		u = expanded
	}

	scheme := strings.ToLower(u.Scheme)
	if scheme == "" {
		return "", errors.New("proxy: 地址里没有协议")
	}
	if !allowedSchemes[scheme] {
		return "", fmt.Errorf("proxy: 不支持的协议 %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return "", errors.New("proxy: 地址里没有 host")
	}
	port := u.Port()
	if port == "" {
		return "", errors.New("proxy: 地址里没有端口")
	}
	if _, err := strconv.Atoi(port); err != nil {
		return "", errors.New("proxy: 端口不是数字")
	}
	u.Scheme = scheme
	return u.String(), nil
}

// parseReason 从 url.Parse 的错误里取出**不带地址**的理由。
//
// url.Error 的文本形如 `parse "http://user:pass@1.2.3.4:8080": invalid port` ——
// 它把整条地址(含代理账号密码)带了出来,所以不能用它的 Error()。
func parseReason(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err.Error()
	}
	// 不是 url.Error 的都是我们自己写的消息(不带原始地址)。
	return err.Error()
}

// expandBare 给没有协议的写法补上协议头,并把账号密码正确转义。
//
// 这里刻意不用字符串拼接再交给 url.Parse:
// 密码里的 '#' 会被当成 fragment 的开头、'@' 会被当成 userinfo 的分隔符,
// 拼出来的 URL 结构就坏了。用 url.URL 组装,转义由标准库负责。
func expandBare(s string) (*url.URL, error) {
	// 四段式 host:port:user:pass —— 密码里可以带 ':'(SplitN 只切前三个冒号),
	// 也可以带 '@'(所以要**先**判四段式:否则会被下面的 @ 写法抢走)。
	parts := strings.SplitN(s, ":", 4)
	if len(parts) == 4 && isNumeric(parts[1]) {
		u := &url.URL{Scheme: "http", Host: net.JoinHostPort(parts[0], parts[1])}
		if parts[3] != "" {
			u.User = url.UserPassword(parts[2], parts[3])
		} else if parts[2] != "" {
			u.User = url.User(parts[2])
		}
		return u, nil
	}

	// user:pass@host:port —— 按**最后一个** @ 切,
	// 这样密码里带 @ 也不会切错位置。
	if idx := strings.LastIndex(s, "@"); idx >= 0 {
		userinfo := s[:idx]
		host, port, _, _, err := splitHostPort(s[idx+1:])
		if err != nil {
			return nil, fmt.Errorf("proxy: 地址格式不对: %s", parseReason(err))
		}
		u := &url.URL{Scheme: "http", Host: net.JoinHostPort(host, port)}
		if user, pass, ok := strings.Cut(userinfo, ":"); ok {
			u.User = url.UserPassword(user, pass)
		} else if userinfo != "" {
			u.User = url.User(userinfo)
		}
		return u, nil
	}

	// host:port(或裸 host:port)。IPv6 的方括号写法原样带过去。
	return &url.URL{Scheme: "http", Host: s}, nil
}

// isNumeric 判断字符串是不是全数字(端口)。
func isNumeric(s string) bool {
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

// ApplyCredentials 给代理 URL 套上账号密码。
//
// 规则:传进来的 user/pass 非空就**覆盖**代理里原有的凭据。
// 覆盖而不是保留,是因为这两种用法都存在:
// 池文件里每行带各自的账号密码(按行覆盖才对),
// 或者池文件只有 host:port、账号密码是整个池子共用的(命令行传)。
// 两种都支持,取决于命令行给没给。
func ApplyCredentials(proxyURL, user, pass string) (string, error) {
	if user == "" && pass == "" {
		return proxyURL, nil
	}
	u, err := url.Parse(proxyURL)
	if err != nil {
		// 不把地址拼进错误里:它带着代理的账号密码。
		return "", fmt.Errorf("proxy: 地址格式不对: %s", parseReason(err))
	}
	if pass == "" {
		u.User = url.User(user)
	} else {
		u.User = url.UserPassword(user, pass)
	}
	return u.String(), nil
}

// Redact 把代理地址里的账号密码抹掉,用于打印。
//
// 口令用 xxxxx 替换(与 url.URL.Redacted() 同一套写法)—— 保留「有没有带凭据」
// 这个信息,但不泄露内容。日志和 CLI 输出里一律用这个。
//
// ⚠️ **实现下沉到 internal/util.RedactProxy** —— 它同时认**四种**写法
// (scheme://… / user:pass@host:port / host:port:user:pass / host:port),
// 所以拿**原始行**来打印也不会漏口令。
//
// (旧实现只是 url.Parse + u.Redacted():对 `user:pass@host:port` 这种
// **不带协议**的写法,url.Parse 会把 "user" 当成 scheme、u.User 是 nil
// ⇒ u.Redacted() **原样返回** ⇒ 口令原样出去。)
//
// ⚠️ 认不出来的写法返回 "***"(而不是旧实现的 "<invalid proxy url>")——
// 宁可少说,也不能把口令说出去。
func Redact(proxyURL string) string {
	return util.RedactProxy(proxyURL)
}

// JoinHostPort 把 host 和 port 拼成能放进 URL 的 host 部分。
func JoinHostPort(host, port string) string {
	return net.JoinHostPort(host, port)
}
