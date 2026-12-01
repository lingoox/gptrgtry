package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"gptrgtry/internal/httpclient"
)

// RefreshResponse 是 refresh 授权的结果。
//
// 内嵌 TokenResponse:refresh 与授权码换 token 的响应字段是一样的
// (access_token / refresh_token / id_token / expires_in / scope),
// 外加一个只有 refresh 才有的 earliest_refresh_at。
type RefreshResponse struct {
	TokenResponse
	// EarliestRefreshAt 是服务端说的「最早可以再刷一次」的时刻(Unix 秒)。
	//
	// 实测它等于当前时刻 + 9 天。0 表示服务端没给这个字段。
	EarliestRefreshAt int64 `json:"earliest_refresh_at"`
}

// Refresh 用 refresh_token 换一组新 token。
//
// 抓包报告 §9.8:POST /api/accounts/oauth/token
// {"client_id":"...","grant_type":"refresh_token","refresh_token":"...","scope":"openid profile email offline_access"}
// 头里带 Origin: https://auth.openai.com(与授权码换 token 一样)。
//
// **refresh_token 会被轮换**:响应里的 refresh_token 是新的,旧的那个立刻失效。
// 调用方必须用返回值覆盖手里的旧值 —— 继续用旧的会拿到
// 400 invalid_grant / refresh_token_invalidated。
//
// 提前刷新是允许的(实测 200),但没必要:earliest_refresh_at 会告诉你
// 最早能刷的时间,在那之前刷只是白白消耗轮换次数。
//
// 账号被停用时服务端回 403 {"error":{"code":"account_deactivated",...}};
// refresh_token 本身被吊销时回 400 {"error":"invalid_grant",
// "error_reason":"refresh_token_invalidated"}。这两种错误都原样带出去。
//
// ⚠️ **但这两种错误其实不是「两回事」**（2026-12-01 实测纠正,抓包报告 §12.5）：
// 账号被停用时,**先**看到的是 400 `refresh_token_invalidated`
// （refresh_token 随停用一起被作废),**再**去登录才看到 403 `account_deactivated`。
// ⇒ 存活巡检看到 400 就该按「账号已死」处理,别指望换个 refresh token 还能救。
func (c *Client) Refresh(refreshToken string) (*RefreshResponse, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return nil, fmt.Errorf("auth: refresh token is empty")
	}
	payload := map[string]string{
		"client_id":     ClientID,
		"grant_type":    "refresh_token",
		"refresh_token": refreshToken,
		"scope":         Scope,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("auth: marshal refresh request: %w", err)
	}
	headers := httpclient.AuroraHeaders{
		"accept":       "application/json",
		"content-type": "application/json",
		"origin":       "https://auth.openai.com",
		"referer":      "https://auth.openai.com/",
		"user-agent":   c.Cfg.UserAgent,
	}
	// 不跟随重定向:refresh 请求带着 refresh_token,
	// 让它被重发到服务端给的任意 Location 没有好处。
	c.HTTP.SetFollowRedirect(false)
	defer c.HTTP.SetFollowRedirect(true)

	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+"/api/accounts/oauth/token", headers, nil, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("auth: refresh: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read refresh response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, newAPIError("/api/accounts/oauth/token", resp.StatusCode, body)
	}
	var out RefreshResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("auth: parse refresh response: %w", err)
	}
	if out.AccessToken == "" {
		return nil, fmt.Errorf("auth: refresh response has no access_token: %s", sanitizeBody(body))
	}
	return &out, nil
}
