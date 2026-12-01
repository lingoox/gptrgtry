// Package imgapi 是 chatgpt.com 生图能力的纯协议客户端。
//
// 它**不**管账号池、不管限流、不管网关 —— 只做一件事:
// 拿一份账号身份(AccessToken + 指纹模板 + DeviceID),
// 调 chatgpt.com 的生图端点,把图片字节取回来。
//
// 协议形状见 docs/superpowers/specs/2026-12-01-gpt-img2-gateway-platform-design.md
// §9(生图协议流程)。**包的文件布局在 §12.3** —— 别看错节。
//
// ⚠️ 规格文档 §「包划分」那张表里写的是 internal/chatgpt/sentinel.go,
// 与 §12.3 和本计划不一致。**以本计划为准:包路径是 internal/imgapi/。**
package imgapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/httpclient/bogdanfinn"
	"gptrgtry/internal/util"
)

// DefaultBaseURL 是 chatgpt.com 的后端根。
const DefaultBaseURL = "https://chatgpt.com"

// chatgptBuildNumber 是 chatgpt.com 前端的构建号。
// 抓包对齐:浏览器发的是这个值,服务端会拿它做版本校验。
const chatgptBuildNumber = "7823760"

// Config 是一个账号的会话身份。
//
// Fingerprint 是**整体**传的画像,不是零散字段 ——
// 拆开就一定会配错(UA 说 Chrome 148 而 sec-ch-ua 说 146、
// 屏幕尺寸和 turnstile 的 window mock 对不上)。
type Config struct {
	// AccessToken 是 ChatGPT 的 access token。
	AccessToken string
	// Proxy 是 HTTP/SOCKS 代理地址,空表示直连。
	Proxy string
	// Fingerprint 是这个账号绑定的指纹模板。
	Fingerprint browserfp.Template
	// DeviceID 是每号唯一的设备标识:
	// 进 25 字段 [14]、oai-device-id 请求头。
	// 同一账号必须一直用同一个 —— 变了就像换了一台设备登这个号。
	DeviceID string
	// SessionID 是会话 id,进 oai-session-id 请求头。
	// 留空则复用 DeviceID(上游对这个头没有强要求,
	// 但不能是空串 —— 空串会被当成没有会话)。
	//
	// 注意:它**不进** 25 字段 [14] —— chatgpt.com 域的 [14] 是 DeviceID,
	// 所以 prooftoken 那边 SessionID 必须留空。
	SessionID string
	// UserAgent 覆盖模板的 UA,一般不填。
	UserAgent string
	// BaseURL 是后端根,留空用 DefaultBaseURL。测试用它指向 httptest 假服务器。
	BaseURL string
}

// Client 是生图客户端。
//
// 每个账号一个 Client:HTTP 客户端带 cookie jar,绑定一个出口 IP。
type Client struct {
	// HTTP 是实际发请求的客户端(可替换,测试用)。
	HTTP httpclient.AuroraHttpClient
	// BaseURL 是后端根(可替换,测试用)。
	BaseURL string

	accessToken string
	proxy       string
	fingerprint browserfp.Template
	deviceID    string
	sessionID   string
	userAgent   string
}

// New 构造客户端。
func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.AccessToken) == "" {
		return nil, errors.New("imgapi: AccessToken 不能为空")
	}
	if strings.TrimSpace(cfg.DeviceID) == "" {
		return nil, errors.New("imgapi: DeviceID 不能为空")
	}
	if cfg.Fingerprint.ID <= 0 {
		return nil, errors.New("imgapi: Fingerprint 必须是有效的模板")
	}
	// 模板语言必须给 —— acceptLanguage("") 会给出空的 Accept-Language 头,
	// 一个自称 en-US 的模板配上空语言头是自相矛盾的,上游一眼能看出来。
	if strings.TrimSpace(cfg.Fingerprint.Profile.Language) == "" {
		return nil, errors.New("imgapi: Fingerprint.Profile.Language 不能为空")
	}
	ua := cfg.UserAgent
	if ua == "" {
		ua = cfg.Fingerprint.UA
	}
	if ua == "" {
		ua = util.FixedUserAgent
	}
	sessionID := cfg.SessionID
	if sessionID == "" {
		sessionID = cfg.DeviceID
	}
	// 后端根:留空走默认,测试可以指到 httptest 假服务器。
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}

	httpClient := bogdanfinn.NewStdClient()
	if err := httpClient.Err(); err != nil {
		return nil, fmt.Errorf("imgapi: tls client: %w", err)
	}
	if cfg.Proxy != "" {
		if err := httpClient.SetProxy(cfg.Proxy); err != nil {
			return nil, fmt.Errorf("imgapi: set proxy: %w", err)
		}
		// 上游 SetProxy 解析失败会**静默回退直连**并返回 nil,
		// 所以必须核对真正生效的代理是不是它 —— 不一致就直接报错。
		if got := httpClient.GetProxy(); got != cfg.Proxy {
			return nil, fmt.Errorf("imgapi: proxy not applied (want %s, got %q)",
				redactProxy(cfg.Proxy), redactProxy(got))
		}
	}

	return &Client{
		HTTP:        httpClient,
		BaseURL:     baseURL,
		accessToken: cfg.AccessToken,
		proxy:       cfg.Proxy,
		fingerprint: cfg.Fingerprint,
		deviceID:    cfg.DeviceID,
		sessionID:   sessionID,
		userAgent:   ua,
	}, nil
}

// headers 组装 chatgpt.com 侧的请求头。
func (c *Client) headers(accept string) httpclient.AuroraHeaders {
	return httpclient.AuroraHeaders{
		"Accept":                  accept,
		"Accept-Language":         acceptLanguage(c.fingerprint.Profile.Language),
		"Oai-Language":            c.fingerprint.Profile.Language,
		"Origin":                  "https://chatgpt.com",
		"Referer":                 "https://chatgpt.com/",
		"Sec-Ch-Ua":               secCHUA(c.userAgent),
		"Sec-Ch-Ua-Mobile":        "?0",
		"Sec-Ch-Ua-Platform":      secCHUAPlatform(c.fingerprint.Profile.Platform),
		"Priority":                "u=1, i",
		"Sec-Fetch-Dest":          "empty",
		"Sec-Fetch-Mode":          "cors",
		"Sec-Fetch-Site":          "same-origin",
		"User-Agent":              c.userAgent,
		"Oai-Client-Build-Number": chatgptBuildNumber,
		"Oai-Client-Version":      c.fingerprint.Profile.BuildID,
		"Oai-Device-Id":           c.deviceID,
		"Oai-Session-Id":          c.sessionID,
		"Authorization":           "Bearer " + c.accessToken,
	}
}

// chromeVersionRe 从 UA 里取 Chrome 主版本。
var chromeVersionRe = regexp.MustCompile(`Chrome/(\d+)`)

// secCHUA 按 UA 里的 Chrome 版本拼 sec-ch-ua 头。
//
// GREASE 品牌位固定用抓包看到的那个值 —— 换个写法服务端会当成别的浏览器。
func secCHUA(ua string) string {
	v := "148"
	if m := chromeVersionRe.FindStringSubmatch(ua); m != nil {
		v = m[1]
	}
	return `"Chromium";v="` + v + `", "Google Chrome";v="` + v + `", "Not/A)Brand";v="99"`
}

// secCHUAPlatform 按 navigator.platform 拼 sec-ch-ua-platform。
func secCHUAPlatform(platform string) string {
	switch platform {
	case "MacIntel":
		return `"macOS"`
	case "Linux x86_64", "Linux armv8l", "Linux i686":
		return `"Linux"`
	default:
		return `"Windows"`
	}
}

// acceptLanguage 拼 Accept-Language 头:"en-US,en;q=0.9"。
//
// 注意区分两个东西:
//   - navigator.languages = ["en-US","en"] —— 池子里的 JoinList("en-US,en")
//   - Accept-Language 头 = "en-US,en;q=0.9" —— 带 q 值
func acceptLanguage(code string) string {
	parts := strings.Split(browserfp.LanguageJoin(code), ",")
	if len(parts) < 2 {
		return browserfp.LanguageJoin(code)
	}
	return parts[0] + "," + parts[1] + ";q=0.9"
}

// redactProxy 把代理地址里的账号密码脱敏,用于拼进错误文本。
//
// 为什么不能只用 url.Parse:项目支持的代理写法里有一半**不带协议**
// (user:pass@host:port、host:port:user:pass),
// url.Parse 会把 "user:pass@1.2.3.4:8080" 解析成
// Scheme="user" / Opaque="pass@1.2.3.4:8080" —— u.User 是 nil,
// 口令被原样返回。而这条路径是真实可达的:
// 上游 SetProxy 解析失败会静默回退直连并返回 nil,于是 New 的核对分支
// 把带口令的原文拼进了错误文本。
//
// 这里按 internal/proxy.Normalize 支持的写法逐个认,但**不引入那个包**
// (它是代理池子系统:文件源/API 源/出口探活;imgapi 是纯协议库)。
// 认不出来的写法一律返回 "***" —— 宁可少说,不能把口令说出去。
func redactProxy(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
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
		return u.String()
	}

	// 裸写法。IPv6([::1]:8080)里面全是冒号,不能按四段式切。
	if strings.HasPrefix(s, "[") {
		return s
	}
	parts := strings.SplitN(s, ":", 4)
	// 四段式 host:port:user:pass —— 口令里可以带 ':'(只切前三个冒号)。
	if len(parts) == 4 && isDigits(parts[1]) {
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
	if len(parts) == 2 && isDigits(parts[1]) {
		return s
	}
	// 认不出来的写法:可能藏着口令,不说。
	return "***"
}

// isDigits 判断字符串是不是全数字(端口)。
func isDigits(s string) bool {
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

// postJSON 发一个 JSON POST,返回状态码、响应头和原始响应体。
//
// 响应头要一起带出来:429 的 Retry-After 只在头里,
// 丢了它 Error.RetryAfter 就永远是 0(账号池拿不到冷却时长)。
func (c *Client) postJSON(ctx context.Context, path string, h httpclient.AuroraHeaders, payload any) (int, http.Header, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, nil, err
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("imgapi: marshal: %w", err)
	}
	h = cloneHeaders(h)
	h.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+path, h, nil, bytes.NewReader(buf))
	if err != nil {
		return 0, nil, nil, fmt.Errorf("imgapi: post %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("imgapi: read %s: %w", path, err)
	}
	return resp.StatusCode, resp.Header, raw, nil
}

// cloneHeaders 复制一份头,避免改到调用方那份。
func cloneHeaders(h httpclient.AuroraHeaders) httpclient.AuroraHeaders {
	out := make(httpclient.AuroraHeaders, len(h))
	for k, v := range h {
		out[k] = v
	}
	return out
}
