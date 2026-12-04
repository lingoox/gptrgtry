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
//
// ⚠️ **包级规则(凭据纪律)** —— 错误文本里不许出现任何凭据形态:
//
//  1. **凡是把 transport 错误拼进文本的地方,一律走 safeTransportError**
//     (它抹掉 URL 的 query 与 userinfo,并对裸键值对兜底);
//     —— getJSON / postJSON / estuary 那一跳 / conversation 那一跳,全都走它。
//  2. **凡是把上游响应体拼进文本的地方,一律走 redactSecrets**,
//     且**先脱敏、再截断**(顺序反了会把凭据劈成两半 —— 半截凭据不带完整形态,
//     脱敏规则认不出来,就以「裸片段」的形式留在错误文本里);
//     —— httpError / classifyText 这两条链路全都走它。
//  3. **邮箱 / token / cookie / 签名一律不进错误文本** ——
//     哪怕它只是「看起来像散文的一部分」。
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
			// ⚠️ **不许 %w 直接拼**:上游(tls-client)的报错里**带着原始代理地址**
			// (可能是 `user:pass@host:port` 这种带**代理口令**的形态)
			// ⇒ 走 proxyError 统一脱敏(地址只以脱敏形态出现)。
			return nil, proxyError("set proxy", cfg.Proxy, err)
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
// ⚠️ **实现下沉到 internal/util.RedactProxy** —— 它是全仓唯一的一份,
// 认得全部四种写法(协议形式 / `user:pass@host:port` /
// `host:port:user:pass` / `host:port`),所以**无协议写法也不漏口令**。
//
// 为什么不能只用 url.Parse:项目支持的代理写法里有一半**不带协议**
// (user:pass@host:port、host:port:user:pass),
// url.Parse 会把 "user:pass@1.2.3.4:8080" 解析成
// Scheme="user" / Opaque="pass@1.2.3.4:8080" —— u.User 是 nil,
// 口令被原样返回。而这条路径是真实可达的:
// 上游 SetProxy 解析失败会静默回退直连并返回 nil,于是 New 的核对分支
// 把带口令的原文拼进了错误文本。
//
// 为什么不下沉到 internal/proxy:那是代理池子系统(文件源 / API 源 /
// 出口探活),而 imgapi 是纯协议库 —— **不许** import 它(账本 M11)。
func redactProxy(raw string) string {
	return util.RedactProxy(raw)
}

// proxyError 拼「代理相关」的错误 —— 文本里**不许**出现原始代理地址。
//
// 为什么不能就地 fmt.Errorf("%w"):代理地址里可能带 `user:pass@` 的
// **代理口令**,而上游(tls-client v1.15.1)的报错是**原样回显**代理地址的:
//   - newConnectDialer 里:`invalid url `<地址>`, make sure to specify full url like …`
//   - url.Parse 的 *url.Error 里:`parse "<地址>": <理由>`
//
// ⇒ 直接 %w 拼进去等于把口令抄进错误文本
// (网关 / 账号池 / 巡检任何一处把 imgapi.New 的错误往上带,口令就进日志了)。
//
// ⚠️ **形状知识只有一份** —— 脱敏走 redactProxy(= internal/util.RedactProxy),
// 本包**不**另写一份地址判定。
func proxyError(op, rawProxy string, err error) error {
	return &proxyErr{
		op:   op,
		addr: redactProxy(rawProxy),
		text: proxyErrText(rawProxy, err),
		raw:  rawProxy,
		err:  err,
	}
}

// proxyErr 是「代理相关」的错误:文本里只有脱敏后的地址与抹过的理由。
//
// ⚠️ **Unwrap 交回的是「脱敏副本」,不是原错误** ——
// 顶层文本干净**不代表错误链干净**:调用方若写
// `var ue *url.Error; errors.As(err, &ue)`,再打印 ue.Error() 或 ue.URL,
// **代理口令就又出来了**(同包先例:assets.go 的 safeErr.Unwrap 写的就是这件事)。
type proxyErr struct {
	op   string
	addr string
	text string
	// raw 是**原始**代理地址 —— 只用于「逐字替换」时命中,
	// **绝不**进任何文本。
	raw string
	err error
}

// Error 给出脱敏后的文本。
func (e *proxyErr) Error() string {
	if e.text == "" {
		return fmt.Sprintf("imgapi: %s: %s", e.op, e.addr)
	}
	return fmt.Sprintf("imgapi: %s: %s: %s", e.op, e.addr, e.text)
}

// Unwrap 交回内层错误的**脱敏副本** —— 绝不交回原错误。
//
// 两条分支:
//  1. 内层是 *url.Error ⇒ 交回**副本**:URL 走脱敏(redactURL),
//     内层理由走 proxyErrText;
//  2. 内层不是 *url.Error(上游 newConnectDialer 的 `invalid url …` 是 errors.New,
//     **复制不了**)⇒ 原文本本来就干净(e.text == 原文本)就交回原错误
//     (保住 errors.Is / errors.As 的语义);
//     不干净就交回一份「文本已脱敏、**不再往下 Unwrap**」的包装
//     —— 宁可丢语义,也不能把口令留在错误链里。
func (e *proxyErr) Unwrap() error {
	if e.err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(e.err, &ue) && ue != nil {
		ue2 := *ue
		ue2.URL = redactURL(ue.URL)
		if ue2.Err != nil {
			ue2.Err = &proxyInnerErr{err: ue2.Err, text: proxyErrText(e.raw, ue2.Err)}
		}
		return &ue2
	}
	if e.text == strings.TrimSpace(e.err.Error()) {
		return e.err
	}
	return &proxyInnerErr{err: e.err, text: e.text}
}

// proxyInnerErr 是「文本已脱敏、**不再往下 Unwrap**」的内层错误。
//
// 为什么要有它:内层错误有时**不可复制**(上游的 errors.New),
// 而它的文本又**带凭据** ⇒ 交回原错误就等于把口令留在错误链里。
// ⇒ 交回它:文本是脱敏后的,Unwrap 返 nil(链到此为止)。
type proxyInnerErr struct {
	err  error
	text string
}

// Error 给出脱敏后的文本。
func (e *proxyInnerErr) Error() string { return e.text }

// Unwrap 返 nil —— 链到此为止(原错误不许再进链)。
func (e *proxyInnerErr) Unwrap() error { return nil }

// proxyErrText 把代理相关的底层错误文本抹成「不带凭据」的形状。
//
// 三步(从严):
//  1. **原始地址逐字**换成占位符 —— 上游是**原样回显**的,逐字替换就命中;
//  2. 文本里夹带的 **URL** 抹掉 userinfo(口令在 userinfo 里)
//     —— 兜住「换种写法」(地址被转义后逐字替换落空的那种);
//  3. 长得像凭据的东西(token= / password= / 邮箱 / JWT / cookie)
//     —— 复用包内 redactSecrets。
//
// ⚠️ 代价:地址在**理由**里被抹成占位符(诊断价值少一点)——
// 但消息里另外带着**脱敏后的地址**(host / 端口 / 用户名的形状都还在)
// ⇒ 排查时该看得到的信息一条没丢。
func proxyErrText(rawProxy string, err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if rawProxy != "" {
		text = strings.ReplaceAll(text, rawProxy, "<proxy>")
	}
	text = urlInTextRe.ReplaceAllStringFunc(text, redactURL)
	text = redactSecrets(text)
	return strings.TrimSpace(text)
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
		return 0, nil, nil, fmt.Errorf("imgapi: post %s: %w", path, safeTransportError(c.BaseURL+path, err))
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("imgapi: read %s: %w", path, safeTransportError(c.BaseURL+path, err))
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
