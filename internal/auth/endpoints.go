package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"gptrgtry/internal/httpclient"
)

// SessionDump 是 client_auth_session_dump 的响应。
type SessionDump struct {
	SessionID         string   `json:"session_id"`
	CountryCodeHint   string   `json:"country_code_hint"`
	OpenAIClientID    string   `json:"openai_client_id"`
	DestinationApp    string   `json:"destination_app_name"`
	RequestedScopes   []string `json:"requested_oauth_scopes"`
	ClientAuthSession struct {
		SessionID   string `json:"session_id"`
		SigningID   string `json:"auth_session_logging_id"`
		CountryHint string `json:"country_code_hint"`
	} `json:"client_auth_session"`
}

// postJSON 发一个 JSON POST,带 stepHeaders(flow) 组装的头。
//
// flow 决定这一步的 sentinel flow;stepHeaders 内部会先跑一次 sentinel/req,
// 所以每个走这个函数的端点都自动带上一份新鲜的 sentinel 头。
func (c *Client) postJSON(path, flow string, payload any) (*StepResponse, error) {
	headers, err := c.stepHeaders(flow)
	if err != nil {
		return nil, fmt.Errorf("auth: %s sentinel headers: %w", path, err)
	}
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("auth: marshal payload: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+path, headers, nil, body)
	if err != nil {
		return nil, fmt.Errorf("auth: post %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read %s: %w", path, err)
	}
	return c.parseStep(path, resp.StatusCode, raw)
}

// parseStep 解析账号端点的响应,并在出错时把服务端错误原样带出来。
func (c *Client) parseStep(path string, status int, raw []byte) (*StepResponse, error) {
	if status != http.StatusOK {
		return nil, fmt.Errorf("auth: %s status %d: %s", path, status, string(raw))
	}
	var step StepResponse
	if err := json.Unmarshal(raw, &step); err != nil {
		return nil, fmt.Errorf("auth: parse %s: %w", path, err)
	}
	step.Raw = raw
	c.trackAuthPage(step.ContinueURL)
	return &step, nil
}

// trackAuthPage 从 continue_url 里更新当前 auth_page。
//
// auth_page 每次页面跳转都会换(抓包报告 §4.5),后续每一步的
// openai-auth-page 头都取自这里,所以这里漏了就全盘错。
func (c *Client) trackAuthPage(continueURL string) {
	if continueURL == "" {
		return
	}
	u, err := url.Parse(continueURL)
	if err != nil {
		return
	}
	if p := u.Query().Get("auth_page"); p != "" {
		c.AuthPage = p
	}
}

// SessionDump 取会话信息(session_id / country_code_hint)。
//
// 这个端点不带 sentinel 头(抓包报告 §2.2),也不需要 auth_page。
func (c *Client) SessionDump() (*SessionDump, error) {
	headers := httpclient.AuroraHeaders{
		"accept":     "application/json",
		"user-agent": c.Cfg.UserAgent,
		"referer":    "https://auth.openai.com/",
	}
	resp, err := c.HTTP.Request(httpclient.GET, c.BaseURL+"/api/accounts/client_auth_session_dump", headers, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("auth: session dump: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read session dump: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: session dump status %d: %s", resp.StatusCode, string(raw))
	}
	var dump struct {
		ClientAuthSession SessionDump `json:"client_auth_session"`
		SessionID         string      `json:"session_id"`
	}
	if err := json.Unmarshal(raw, &dump); err != nil {
		return nil, fmt.Errorf("auth: parse session dump: %w", err)
	}
	out := dump.ClientAuthSession
	if out.SessionID == "" {
		out.SessionID = dump.SessionID
	}
	return &out, nil
}

// Continue 提交邮箱。服务端按账号是否存在返回不同的 page.type:
//   - email_otp_verification → 新账号(注册),验证码已发出
//   - login_password         → 账号已存在(登录)
func (c *Client) Continue(email string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/authorize/continue", FlowAuthorizeContinue, map[string]any{
		"username":    map[string]string{"value": email, "kind": "email"},
		"screen_hint": "login_or_signup",
	})
}

// SendPasswordlessOTP 触发无密码登录的发码(空 body)。
func (c *Client) SendPasswordlessOTP() (*StepResponse, error) {
	return c.postJSON("/api/accounts/passwordless/send-otp", FlowAuthorizeContinue, nil)
}

// ResendOTP 重新发码(空 body,且不带任何 sentinel 头)。
func (c *Client) ResendOTP() error {
	headers := httpclient.AuroraHeaders{
		"accept":       "application/json",
		"content-type": "application/json",
		"origin":       "https://auth.openai.com",
		"referer":      "https://auth.openai.com/",
		"user-agent":   c.Cfg.UserAgent,
	}
	if c.AuthPage != "" {
		headers["openai-auth-page"] = c.AuthPage
	}
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+"/api/accounts/email-otp/resend", headers, nil, nil)
	if err != nil {
		return fmt.Errorf("auth: resend otp: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("auth: resend otp status %d: %s", resp.StatusCode, string(raw))
	}
	return nil
}

// ValidateOTP 提交邮箱验证码。
func (c *Client) ValidateOTP(code string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/email-otp/validate", FlowEmailOTPValidate, map[string]string{"code": code})
}

// RegisterPassword 注册时设置密码。
func (c *Client) RegisterPassword(email, password string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/user/register", FlowUsernamePasswordCreate, map[string]string{
		"password": password,
		"username": email,
	})
}

// SendSignupOTP 触发注册流程的发码(GET /api/accounts/email-otp/send)。
// 抓包显示它返回 302 跳回 email-verification 页;这里不跟随重定向。
func (c *Client) SendSignupOTP() (*StepResponse, error) {
	c.HTTP.SetFollowRedirect(false)
	defer c.HTTP.SetFollowRedirect(true)

	headers := httpclient.AuroraHeaders{
		"accept":     "application/json",
		"user-agent": c.Cfg.UserAgent,
		"referer":    "https://auth.openai.com/",
	}
	if c.AuthPage != "" {
		headers["openai-auth-page"] = c.AuthPage
	}
	resp, err := c.HTTP.Request(httpclient.GET, c.BaseURL+"/api/accounts/email-otp/send", headers, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("auth: send signup otp: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	step := &StepResponse{Raw: raw}
	if loc := resp.Header.Get("Location"); loc != "" {
		step.ContinueURL = loc
		c.trackAuthPage(loc)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusFound {
		return nil, fmt.Errorf("auth: send signup otp status %d: %s", resp.StatusCode, string(raw))
	}
	return step, nil
}

// CreateAccount 建号,成功后 continue_url 里带 OAuth code。
func (c *Client) CreateAccount(name, birthdate string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/create_account", FlowOAuthCreateAccount, map[string]string{
		"name":      name,
		"birthdate": birthdate,
	})
}

// VerifyPassword 登录时校验密码。
func (c *Client) VerifyPassword(password string) (*StepResponse, error) {
	return c.postJSON("/api/accounts/password/verify", FlowPasswordVerify, map[string]string{"password": password})
}

// ExchangeToken 用 code + PKCE verifier 换 token。
//
// 必须同源(Origin: https://auth.openai.com)并带会话 cookie,
// 且 code 是一次性的 —— 失败后不能重试。
func (c *Client) ExchangeToken(code string) (*TokenResponse, error) {
	payload := map[string]string{
		"client_id":     ClientID,
		"code_verifier": c.PKCE.Verifier,
		"grant_type":    "authorization_code",
		"code":          code,
		"redirect_uri":  RedirectURI,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("auth: marshal token request: %w", err)
	}
	headers := httpclient.AuroraHeaders{
		"accept":       "application/json",
		"content-type": "application/json",
		"origin":       "https://auth.openai.com",
		"referer":      "https://auth.openai.com/",
		"user-agent":   c.Cfg.UserAgent,
	}
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+"/api/accounts/oauth/token", headers, nil, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("auth: exchange token: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: exchange token status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return parseTokenResponse(body)
}
