// Package auth 编排 auth.openai.com 的登录与注册端点。
//
// 抓包报告: docs/capture/2026-11-30-auth-openai-registration-flow.md
// 每个账号端点之前都要先跑一次 sentinel/req(sentinel.Client.Prepare),
// 拿到 openai-sentinel-token (+ 可选 openai-sentinel-so-token) 两个头。
package auth

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/httpclient/bogdanfinn"
	"gptrgtry/internal/pkce"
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
	// FlowUsernamePasswordCreate 用于 user/register(注册时设密码)。
	FlowUsernamePasswordCreate = sentinel.FlowUsernamePasswordCreate
	// FlowOAuthCreateAccount 用于 create_account。
	FlowOAuthCreateAccount = sentinel.FlowOAuthCreateAccount
	// FlowPasswordVerify 用于 password/verify(登录时校验密码)。
	FlowPasswordVerify = sentinel.FlowPasswordVerify
)

// Config 是 auth 客户端的配置。
type Config struct {
	// Email 是要注册/登录的邮箱。
	Email string
	// Password 是密码(注册设密码 / 登录校验密码时用)。
	Password string
	// Proxy 是 HTTP 代理,例如 http://127.0.0.1:7890。空表示直连。
	Proxy string
	// UserAgent 是浏览器 UA。空则用 util.FixedUserAgent。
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
}

// Client 是 auth.openai.com 的客户端。
type Client struct {
	// HTTP 是底层 TLS 指纹客户端。
	HTTP httpclient.AuroraHttpClient
	// Cfg 是配置。
	Cfg Config
	// BaseURL / PlatformURL 是服务地址,测试时可改写。
	BaseURL     string
	PlatformURL string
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
func NewClient(cfg Config) (*Client, error) {
	// 只在全局画像还没初始化时补一次 Init:browserfp.Init() 会**重新随机生成**
	// 画像,已经初始化过还再调一次,会让指纹与 turnstile/so 的 window mock
	// 描述两个不同的浏览器(见 internal/sentinel 的同款说明)。
	ensureBrowserProfile()

	if cfg.DeviceID == "" {
		cfg.DeviceID = newUUID()
	}
	// UA 只有一个来源:HTTP 请求的 user-agent 头与指纹的 [4] 必须是同一个字符串,
	// 否则同一次请求的两处自相矛盾。所以这里不用 browserfp 的随机 UA 池。
	if cfg.UserAgent == "" {
		cfg.UserAgent = util.FixedUserAgent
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

	httpClient := bogdanfinn.NewStdClient()
	if cfg.Proxy != "" {
		if err := httpClient.SetProxy(cfg.Proxy); err != nil {
			return nil, fmt.Errorf("auth: set proxy: %w", err)
		}
	}

	pair, err := pkce.New()
	if err != nil {
		return nil, fmt.Errorf("auth: pkce: %w", err)
	}

	c := &Client{
		HTTP:            httpClient,
		Cfg:             cfg,
		BaseURL:         Base,
		PlatformURL:     PlatformBase,
		PKCE:            pair,
		DocNavigationID: newUUID(),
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

// AuthorizeURL 拼 authorize 请求的 URL。
func (c *Client) AuthorizeURL() string {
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
	q.Set("state", newUUID())
	q.Set("nonce", newUUID())
	q.Set("code_challenge", c.PKCE.Challenge)
	q.Set("code_challenge_method", c.PKCE.Method)
	q.Set("auth0Client", Auth0Client)
	return c.BaseURL + "/api/accounts/authorize?" + q.Encode()
}

// Authorize 发 authorize 请求,从 302 的 Location 里取 auth_page。
//
// 必须临时关掉自动跟随重定向(httpclient.AuroraHttpClient.SetFollowRedirect),
// 否则 302 的 Location 会被跟掉,拿不到 auth_page。
func (c *Client) Authorize() (string, error) {
	c.HTTP.SetFollowRedirect(false)
	defer c.HTTP.SetFollowRedirect(true)

	headers := httpclient.AuroraHeaders{
		"user-agent": c.Cfg.UserAgent,
		"accept":     "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8",
	}
	resp, err := c.HTTP.Request(httpclient.GET, c.AuthorizeURL(), headers, nil, nil)
	if err != nil {
		return "", fmt.Errorf("auth: authorize: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		return "", fmt.Errorf("auth: authorize status %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	u, err := url.Parse(loc)
	if err != nil {
		return "", fmt.Errorf("auth: parse location: %w", err)
	}
	page := u.Query().Get("auth_page")
	if page == "" {
		return "", fmt.Errorf("auth: authorize redirect has no auth_page: %q", loc)
	}
	c.AuthPage = page
	return page, nil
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
		"x-access-flow-invocation-id":     newUUID(),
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
		return nil, fmt.Errorf("auth: token response has no access_token: %s", string(raw))
	}
	return &t, nil
}

// ensureBrowserProfile 保证 browserfp.Get() 非 nil。
//
// 只在全局画像还没初始化时补一次 Init —— browserfp.Init() 会**重新随机生成**
// 画像,已经初始化过就再调一次会让指纹与 turnstile/so 的 window mock 描述
// 两个不同的浏览器。
func ensureBrowserProfile() {
	if browserfp.Get() == nil {
		browserfp.Init()
	}
}

// newUUID 生成 v4 UUID。
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
