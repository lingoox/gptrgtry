// Package auth 编排 auth.openai.com 的登录与注册端点。
//
// 抓包报告: docs/capture/2026-11-30-auth-openai-registration-flow.md
// 每个账号端点之前都要先跑一次 sentinel/req(sentinel.Client.Prepare),
// 拿到 openai-sentinel-token (+ 可选 openai-sentinel-so-token) 两个头。
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/httpclient/bogdanfinn"
	"gptrgtry/internal/pkce"
	"gptrgtry/internal/proxy"
	"gptrgtry/internal/sentinel"
	"gptrgtry/internal/util"
)

// auth.openai.com 的常量(抓包报告 §1)。
const (
	// Base 是 auth 域根地址。
	Base = "https://auth.openai.com"
	// PlatformBase 是 platform 域根地址。
	PlatformBase = "https://platform.openai.com"
	// ClientID 是 OpenAI Platform 的 OAuth client id。
	ClientID = "app_2SKx67EdpoN0G6j64rFvigXD"
	// Audience 是 OAuth audience。
	Audience = "https://api.openai.com/v1"
	// RedirectURI 是 OAuth 回调地址。
	RedirectURI = "https://platform.openai.com/auth/callback"
	// Scope 是申请的 scope。
	Scope = "openid profile email offline_access"
	// Auth0Client 是 auth0 client 标识。
	Auth0Client = "eyJuYW1lIjoiYXV0aDAtc3BhLWpzIiwidmVyc2lvbiI6IjEuMjEuMCJ9"
)

// 每一步对应的 sentinel flow(抓包报告 §7.5)。
//
// 取值直接引用 sentinel 包里的同一组常量:flow 字符串必须与 sentinel/req
// 请求体里的 flow 完全一致,写成两处字面量迟早会漂。
const (
	// FlowAuthorizeContinue 用于 authorize/continue 与 passwordless/send-otp。
	FlowAuthorizeContinue = sentinel.FlowAuthorizeContinue
	// FlowEmailOTPValidate 用于 email-otp/validate。
	FlowEmailOTPValidate = sentinel.FlowEmailOTPValidate
	// FlowOAuthCreateAccount 用于 create_account。
	FlowOAuthCreateAccount = sentinel.FlowOAuthCreateAccount
	// FlowPasswordVerify 用于 password/verify(登录时校验密码)。
	FlowPasswordVerify = sentinel.FlowPasswordVerify
)

// Chrome146UserAgent 是 auth.openai.com 域的 UA。
//
// 取 Chrome/146 是因为抓包(§2.3/§3)里真实浏览器就是 146,
// 而 TLS profile 也是 profiles.Chrome_146 —— UA 与 TLS 指纹必须同版本。
// util.FixedUserAgent 是 Chrome/148,那是 chatgpt.com 那条路在用的,不要动。
const Chrome146UserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36"

// Config 是 auth 客户端的配置。
type Config struct {
	// Proxy 是 HTTP 代理,例如 http://127.0.0.1:7890。空表示直连。
	Proxy string
	// UserAgent 是浏览器 UA。空则用 Chrome146UserAgent(auth 域自己的常量)。
	UserAgent string
	// Language / Languages 是 navigator.language / navigator.languages。
	Language  string
	Languages string
	// Timezone 是 IANA 时区名。
	Timezone string
	// DeviceID 是设备 id,空则自动生成。
	DeviceID string
	// SentinelSV 是 sentinel SDK 版本,空则用当期版本。
	SentinelSV string
	// SkipSO 为 true 时不发 so 头。
	SkipSO bool
	// BaseURL 是 auth 域根,留空用 Base。测试用它指向 httptest 假服务器。
	BaseURL string
}

// Client 是 auth.openai.com 的客户端。
type Client struct {
	// HTTP 是底层 TLS 指纹客户端。
	HTTP httpclient.AuroraHttpClient
	// Cfg 是配置。
	Cfg Config
	// BaseURL 是服务地址,测试时可改写。
	BaseURL string
	// Sentinel 是 sentinel 客户端。
	Sentinel *sentinel.Client
	// PKCE 是本次流程用的 PKCE 对。
	PKCE *pkce.Pair
	// AuthPage 是当前页面的 auth_page 值。
	AuthPage string
	// DocNavigationID 是本次页面加载的固定导航 id。
	DocNavigationID string
	// PageOpen 是当前页面加载时刻。
	PageOpen time.Time
}

// NewClient 构造 auth 客户端。
//
// 全局 browser 画像的初始化由 sentinel.NewClient 保证(它内部会在画像缺失时
// 补一次 Init),这里不用重复调 —— browserfp.Init() 会**重新随机生成**画像,
// 多调一次会让指纹与 turnstile/so 的 window mock 描述两个不同的浏览器。
func NewClient(cfg Config) (*Client, error) {
	if cfg.DeviceID == "" {
		cfg.DeviceID = util.NewUUID()
	}
	// UA 只有一个来源:HTTP 请求的 user-agent 头与指纹的 [4] 必须是同一个字符串,
	// 否则同一次请求的两处自相矛盾。所以这里不用 browserfp 的随机 UA 池。
	// 默认用 auth 域自己的 Chrome/146(抓包 §2.3/§3 的浏览器版本,
	// 与 TLS 指纹 profiles.Chrome_146 同版本)—— util.FixedUserAgent 是
	// Chrome/148,那是 chatgpt.com 那条路在用的,不能拿过来。
	if cfg.UserAgent == "" {
		cfg.UserAgent = Chrome146UserAgent
	}
	// 语言默认值取自抓包:navigator.language=zh-CN,navigator.languages=zh-CN,zh。
	if cfg.Language == "" {
		cfg.Language = "zh-CN"
	}
	if cfg.Languages == "" {
		cfg.Languages = browserfp.LanguageJoin(cfg.Language)
	}
	if cfg.Timezone == "" {
		cfg.Timezone = "Asia/Shanghai"
	}
	// 域根:留空走默认,测试可以指到 httptest 假服务器。
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = Base
	}

	httpClient := bogdanfinn.NewStdClient()
	if err := httpClient.Err(); err != nil {
		return nil, fmt.Errorf("auth: new http client: %w", err)
	}
	if cfg.Proxy != "" {
		// ⚠️ 代理必须**确认生效**,不能只看 SetProxy 的返回值。
		//
		// 上游(tls-client v1.15.1)的 SetProxy 在解析失败时会
		// 静默回退到上一个代理(上一个是空串,也就是直连)并返回 nil。
		// 于是 `http://user:pass@`(少 host)这种写法不报错,
		// 客户端却已经直连了 —— 用户以为在走代理,实际流量从真实 IP 出去,
		// 正好毁掉「一个账号一个出口 IP」这个项目前提。
		//
		// 所以这里做两件事:先用 proxy.Normalize 把地址校验/规范化,
		// 再拿 GetProxy() 核对真正生效的是不是它。
		norm, err := proxy.Normalize(cfg.Proxy)
		if err != nil {
			return nil, fmt.Errorf("auth: invalid proxy: %w", err)
		}
		if err := httpClient.SetProxy(norm); err != nil {
			// ⚠️ **不许 %w 直接拼**:上游(tls-client)的报错里**带着原始代理地址**
			// (可能是 `user:pass@host:port` 这种带**代理口令**的形态)
			// ⇒ 走 proxySetError 统一脱敏(地址只以脱敏形态出现)。
			return nil, proxySetError(cfg.Proxy, norm, err)
		}
		if got := httpClient.GetProxy(); got != norm {
			return nil, proxyNotAppliedError(norm, got)
		}
	}

	pair, err := pkce.New()
	if err != nil {
		return nil, fmt.Errorf("auth: pkce: %w", err)
	}

	c := &Client{
		HTTP:            httpClient,
		Cfg:             cfg,
		BaseURL:         baseURL,
		PKCE:            pair,
		DocNavigationID: util.NewUUID(),
		PageOpen:        time.Now(),
	}
	// 指纹维度(屏幕尺寸/并发数)**不在这里定格**:留 0 表示未设置,
	// internal/sentinel 会在 Prepare 时从活的全局画像取,保证指纹与
	// turnstile/so 的 window mock 描述同一个浏览器。UA 则是显式给的 ——
	// 它必须与请求头里的 user-agent 一致。
	c.Sentinel = sentinel.NewClient(httpClient, sentinel.Config{
		DeviceID:    cfg.DeviceID,
		UserAgent:   cfg.UserAgent,
		Language:    cfg.Language,
		Languages:   cfg.Languages,
		Timezone:    cfg.Timezone,
		SentinelSV:  cfg.SentinelSV,
		NullBuildID: true,
		SkipSO:      cfg.SkipSO,
	})
	c.setDeviceCookie()
	return c, nil
}

// proxyNotAppliedError 拼「代理没生效」那条错误 —— want 与 got **都**脱敏。
//
// ⚠️ 口径必须一致:want 走 proxy.Redact,got 也必须走 ——
// got 是上游 GetProxy() 给回来的值(回滚后可能是空串,也可能是别的地址),
// 它同样可能带 `user:pass@` 的**代理口令** ⇒ 原样拼进去就漏了。
func proxyNotAppliedError(want, got string) error {
	return fmt.Errorf("auth: proxy not applied (want %s, got %q)", proxy.Redact(want), proxy.Redact(got))
}

// proxySetError 拼「代理设置失败」那条错误 —— 文本里**不许**出现原始地址。
//
// 为什么上游的报错会带地址:tls-client v1.15.1 的 newConnectDialer 里是
// `invalid url `<地址>`, make sure to specify full url like …`,
// url.Parse 的 *url.Error 里是 `parse "<地址>": <理由>` —— 都是**原样回显**。
//
// ⚠️ 形状知识只有一份 —— 脱敏走 proxy.Redact(= internal/util.RedactProxy)。
func proxySetError(rawProxy, norm string, err error) error {
	return &proxyErr{
		addr: proxy.Redact(norm),
		text: proxyErrText(rawProxy, norm, err),
		raw:  rawProxy,
		norm: norm,
		err:  err,
	}
}

// proxyErr 是「代理相关」的错误:文本里只有脱敏后的地址与抹过的理由。
//
// ⚠️ **Unwrap 交回的是「脱敏副本」,不是原错误** ——
// 顶层文本干净**不代表错误链干净**:调用方若写
// `var ue *url.Error; errors.As(err, &ue)`,再打印 ue.Error() 或 ue.URL,
// **代理口令就又出来了**。
type proxyErr struct {
	addr string
	text string
	// raw / norm 是**原始**与**规范**两种形态的代理地址 ——
	// 只用于「逐字替换」时命中,**绝不**进任何文本。
	raw  string
	norm string
	err  error
}

// Error 给出脱敏后的文本。
func (e *proxyErr) Error() string {
	if e.text == "" {
		return fmt.Sprintf("auth: set proxy: %s", e.addr)
	}
	return fmt.Sprintf("auth: set proxy: %s: %s", e.addr, e.text)
}

// Unwrap 交回内层错误的**脱敏副本** —— 绝不交回原错误。
//
// 两条分支:
//  1. 内层是 *url.Error ⇒ 交回**副本**:URL 走脱敏(util.RedactProxy ——
//     全仓唯一的代理形状知识),内层理由走 proxyErrText;
//  2. 内层不是 *url.Error(上游 newConnectDialer 的 `invalid url …` 是 errors.New,
//     **复制不了**)⇒ 原文本本来就干净就交回原错误(保住 errors.Is / errors.As);
//     不干净就交回一份「文本已脱敏、**不再往下 Unwrap**」的包装
//     —— 宁可丢语义,也不能把口令留在错误链里。
func (e *proxyErr) Unwrap() error {
	if e.err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(e.err, &ue) && ue != nil {
		ue2 := *ue
		ue2.URL = util.RedactProxy(ue.URL)
		if ue2.Err != nil {
			ue2.Err = &proxyInnerErr{err: ue2.Err, text: proxyErrText(e.raw, e.norm, ue2.Err)}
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
// 两步(从严):
//  1. **原始地址逐字**换成占位符 —— 上游是**原样回显**的,逐字替换就命中。
//     两种形态都换:cfg.Proxy 的原始写法与 Normalize 之后的规范形态
//     (上游拿到的是规范形态那一串);
//  2. 文本里夹带的 **URL** 走 util.RedactProxy(全仓唯一的代理脱敏实现)
//     —— 兜住「换种写法」(例如密码里的 @ / : 被转义后逐字替换落空的那种)。
//
// ⚠️ 代价:地址在**理由**里被抹成占位符(诊断价值少一点)——
// 但消息里另外带着**脱敏后的地址**(host / 端口 / 用户名的形状都还在)。
func proxyErrText(rawProxy, norm string, err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	for _, addr := range []string{rawProxy, norm} {
		// ⚠️ 空串不能进 ReplaceAll —— 那会把每个字符之间都插上占位符。
		if addr == "" {
			continue
		}
		text = strings.ReplaceAll(text, addr, "<proxy>")
	}
	text = urlInTextRe.ReplaceAllStringFunc(text, util.RedactProxy)
	return strings.TrimSpace(text)
}

// urlInTextRe 认出错误文本里夹带的 URL。
//
// ⚠️ 与 internal/imgapi 里的同名规则一样,但**各写各的** ——
// imgapi 是纯协议库(不许 import internal/proxy),auth 也不许 import internal/imgapi
// ⇒ 两边只能各有一份。脱敏本身仍然只有一份(util.RedactProxy)。
var urlInTextRe = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+`)

// setDeviceCookie 设置 oai-did cookie(Domain=.openai.com),
// auth.openai.com 与 sentinel.openai.com 都要带它(抓包实测)。
func (c *Client) setDeviceCookie() {
	if c.HTTP == nil {
		return
	}
	c.HTTP.SetCookies(Base, []*http.Cookie{{
		Name:   "oai-did",
		Value:  c.Cfg.DeviceID,
		Path:   "/",
		Domain: ".openai.com",
	}})
}

// authorizeURL 拼 authorize 请求的 URL,extra 里的键值会附加到 query。
func (c *Client) authorizeURL(extra map[string]string) string {
	q := url.Values{}
	q.Set("issuer", Base)
	q.Set("client_id", ClientID)
	q.Set("audience", Audience)
	q.Set("redirect_uri", RedirectURI)
	q.Set("device_id", c.Cfg.DeviceID)
	q.Set("screen_hint", "login_or_signup")
	q.Set("max_age", "0")
	q.Set("scope", Scope)
	q.Set("response_type", "code")
	q.Set("response_mode", "query")
	q.Set("state", util.NewUUID())
	q.Set("nonce", util.NewUUID())
	q.Set("code_challenge", c.PKCE.Challenge)
	q.Set("code_challenge_method", c.PKCE.Method)
	q.Set("auth0Client", Auth0Client)
	for k, v := range extra {
		q.Set(k, v)
	}
	return c.BaseURL + "/api/accounts/authorize?" + q.Encode()
}

// AuthorizeForPasswordSet 发一次“给已有账号设/改密码”用的 authorize。
//
// query 里多一个参数:
//   - post_login_add_password=true : 验证邮箱验证码之后进「设置新密码」页,
//     而不是直接给 OAuth code
//
// 抓包见抓包报告 §12.1。
//
// 注意:浏览器里这个页面还带着 reauth=password 与 login_hint=<邮箱>,
// 但那两个参数是给「已登录会话」用的(浏览器是从设置页进来的),
// 纯协议一边是匿名会话 —— 带上它们服务端会回 409
// `invalid_state`(「会话已失效」),它要的是一个**已认证**的会话。
func (c *Client) AuthorizeForPasswordSet() (string, error) {
	return c.authorizeWith(map[string]string{
		"post_login_add_password": "true",
	})
}

// Authorize 发 authorize 请求,从 302 的 Location 里取 auth_page。
//
// 必须临时关掉自动跟随重定向(httpclient.AuroraHttpClient.SetFollowRedirect),
// 否则 302 的 Location 会被跟掉,拿不到 auth_page。
//
// 服务端**偶尔**会返回一个不带 auth_page 的 302(2026-12-01 实测两次:
// index 7 的 Platform 登录、index 8 的 MFA 登录,都在第一次 authorize 上撞到)。
// 对照实验排除了我们这边的嫌疑:同样的请求头、带上和不上 oai-did cookie
// 各测 3 次,全都带 auth_page —— 所以这是服务端偶发,不是请求头的问题。
// 因此这里**重试**:第二次总是正常,不该因为一次偶发就把整个流程判死。
func (c *Client) Authorize() (string, error) {
	return c.authorizeWith(nil)
}

// authorizeWith 发 authorize 请求,extra 里的键值会附加到 query。
func (c *Client) authorizeWith(extra map[string]string) (string, error) {
	var lastLoc string
	for attempt := 1; attempt <= authorizeAttempts; attempt++ {
		page, loc, err := c.authorizeOnce(extra)
		if err != nil {
			return "", err
		}
		if page != "" {
			c.AuthPage = page
			return page, nil
		}
		lastLoc = loc
	}
	return "", fmt.Errorf("auth: authorize redirect has no auth_page after %d attempts: %q",
		authorizeAttempts, lastLoc)
}

// authorizeAttempts 是 authorize 的最大尝试次数。
//
// 3 次是够的:实测偶发只出现一次,第二次就带 auth_page 了。
const authorizeAttempts = 3

// authorizeOnce 发一次 authorize 请求,返回 auth_page 与 Location。
//
// auth_page 为空表示这次 302 没带 —— 调用方决定要不要重试。
func (c *Client) authorizeOnce(extra map[string]string) (page string, location string, err error) {
	c.HTTP.SetFollowRedirect(false)
	defer c.HTTP.SetFollowRedirect(true)

	headers := httpclient.AuroraHeaders{
		"user-agent": c.Cfg.UserAgent,
		"accept":     "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
	}
	resp, err := c.HTTP.Request(httpclient.GET, c.authorizeURL(extra), headers, nil, nil)
	if err != nil {
		return "", "", fmt.Errorf("auth: authorize: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		return "", "", fmt.Errorf("auth: authorize status %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		return "", "", fmt.Errorf("auth: parse location: %w", err)
	}
	return u.Query().Get("auth_page"), loc, nil
}

// stepHeaders 组装一个账号端点请求的头。
//
// flow 必须是该端点对应的 sentinel flow(见本包的 flow 常量)。
//
// 三件套头:openai-auth-page(当前页的 auth_page)、openai-sentinel-token、
// 以及本次 sentinel 响应带 so 时的 openai-sentinel-so-token。
// x-access-flow-invocation-id 每步换一个 UUID,x-openai-document-navigation-id
// 在一次页面加载内保持不变(抓包报告 §7)。
func (c *Client) stepHeaders(flow string) (httpclient.AuroraHeaders, error) {
	tokens, err := c.Sentinel.Prepare(context.Background(), flow, c.PageOpen)
	if err != nil {
		return nil, err
	}
	h := httpclient.AuroraHeaders{
		"accept":                          "application/json",
		"content-type":                    "application/json",
		"origin":                          "https://auth.openai.com",
		"referer":                         "https://auth.openai.com/",
		"user-agent":                      c.Cfg.UserAgent,
		"x-access-flow-invocation-id":     util.NewUUID(),
		"x-openai-document-navigation-id": c.DocNavigationID,
		"openai-sentinel-token":           tokens.SentinelTokenHeader(),
	}
	if c.AuthPage != "" {
		h["openai-auth-page"] = c.AuthPage
	}
	if tokens.SO != "" {
		h["openai-sentinel-so-token"] = tokens.SOTokenHeader()
	}
	return h, nil
}

// StepResponse 是一个账号端点的响应。
type StepResponse struct {
	// ContinueURL 是下一步要去的地址。
	ContinueURL string `json:"continue_url"`
	// Method 是 continue_url 的方法。
	Method string `json:"method"`
	// Page 是页面类型描述。
	Page struct {
		Type              string         `json:"type"`
		BackstackBehavior string         `json:"backstack_behavior"`
		Payload           map[string]any `json:"payload"`
	} `json:"page"`
	// Session 是 oai-client-auth-session。
	Session map[string]any `json:"oai-client-auth-session"`
	// Raw 是原始响应体。
	Raw []byte `json:"-"`
}

// PageType 返回 page.type。
func (r *StepResponse) PageType() string { return r.Page.Type }

// PayloadString 从 page.payload 里取一个字符串字段。
func (r *StepResponse) PayloadString(key string) string {
	if r == nil || r.Page.Payload == nil {
		return ""
	}
	if v, ok := r.Page.Payload[key].(string); ok {
		return v
	}
	return ""
}

// Code 从 continue_url 里取 OAuth code(ac.1.…)。
func (r *StepResponse) Code() string {
	if r == nil || r.ContinueURL == "" {
		return ""
	}
	u, err := url.Parse(r.ContinueURL)
	if err != nil {
		return ""
	}
	return u.Query().Get("code")
}

// TokenResponse 是 oauth/token 的响应。
type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
}

// parseTokenResponse 解析 oauth/token 的响应体。
func parseTokenResponse(raw []byte) (*TokenResponse, error) {
	var t TokenResponse
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, fmt.Errorf("auth: parse token response: %w", err)
	}
	if t.AccessToken == "" {
		return nil, fmt.Errorf("auth: token response has no access_token: %s", sanitizeBody(raw))
	}
	return &t, nil
}
