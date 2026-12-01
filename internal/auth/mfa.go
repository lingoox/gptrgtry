package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/sentinel"
	"gptrgtry/internal/util"
)

// MFA 相关端点(2026-12-01 补抓,抓包报告 §11.3)。
//
// 账号开了 MFA 之后,密码登录会多两步:
// 1. password/verify 通过 → 服务端把页面推进到 mfa-challenge;
// 2. mfa/issue_challenge → 拿到可用的因子;
// 3. mfa/verify 带 TOTP 码 → 推进到 OAuth code。
//
// 「因子 id」(factor id)从哪来:password/verify 的响应里(页面 payload 或
// session 里的 mfa_factors / mfa_challenge_factors)。取不到时可以用
// email 重新走 issue_challenge 拿 —— 服务端按账号列出因子。
const (
	// MFAFactorTypeTOTP 是目前唯一支持的因子类型(身份验证器应用)。
	MFAFactorTypeTOTP = "totp"
)

// MFAFactor 是一个 MFA 因子。
type MFAFactor struct {
	ID         string `json:"id"`
	FactorType string `json:"factor_type"`
	IsRecovery bool   `json:"is_recovery"`
	Metadata   any    `json:"metadata"`
}

// MFAChallenge 是 issue_challenge 的响应。
type MFAChallenge struct {
	// Session 是 oai-client-auth-session。
	Session map[string]any `json:"oai-client-auth-session"`
	// Factors 是这次挑战可用的因子。
	Factors []MFAFactor `json:"mfa_challenge_factors"`
	// Raw 是原始响应体。
	Raw []byte `json:"-"`
}

// IssueMFAChallenge 向服务端要一次 MFA 挑战(触发发码/校验准备)。
//
// 抓包:POST /api/accounts/mfa/issue_challenge
// {"id":"<factor id>","type":"totp","force_fresh_challenge":false}
//
// 这个请求**只带 openai-auth-page 头,不带 sentinel 头** —— 与其它账号端点不同,
// 所以这里不走 postJSON(它一定会跑一次 sentinel/req)。
func (c *Client) IssueMFAChallenge(factorID string) (*MFAChallenge, error) {
	payload := map[string]any{
		"id":                    factorID,
		"type":                  MFAFactorTypeTOTP,
		"force_fresh_challenge": false,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("auth: marshal mfa challenge: %w", err)
	}
	headers := httpclient.AuroraHeaders{
		"accept":                          "application/json",
		"content-type":                    "application/json",
		"origin":                          "https://auth.openai.com",
		"referer":                         "https://auth.openai.com/",
		"user-agent":                      c.Cfg.UserAgent,
		"x-access-flow-invocation-id":     util.NewUUID(),
		"x-openai-document-navigation-id": c.DocNavigationID,
	}
	if c.AuthPage != "" {
		headers["openai-auth-page"] = c.AuthPage
	}
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+"/api/accounts/mfa/issue_challenge", headers, nil, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("auth: mfa issue challenge: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read mfa challenge: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: mfa issue challenge status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var ch MFAChallenge
	if err := json.Unmarshal(body, &ch); err != nil {
		return nil, fmt.Errorf("auth: parse mfa challenge: %w", err)
	}
	ch.Raw = body
	return &ch, nil
}

// VerifyMFA 校验一次 MFA 码(目前只有 TOTP)。
//
// 抓包:POST /api/accounts/mfa/verify
// {"id":"<factor id>","type":"totp","code":"<6 位码>"}
//
// sentinel flow 是 **verify_mfa**(不是 password_verify)。
func (c *Client) VerifyMFA(factorID, code string) (*StepResponse, error) {
	payload := map[string]string{
		"id":   factorID,
		"type": MFAFactorTypeTOTP,
		"code": code,
	}
	return c.postJSON("/api/accounts/mfa/verify", sentinel.FlowVerifyMFA, payload)
}

// MFAFactorID 从一个账号端点的响应里找出一个可用的 MFA 因子 id。
//
// 服务端把因子列表放在两个地方,哪个先出现用哪个:
//   - page.payload.mfa_challenge_factors / mfa_factors
//   - oai-client-auth-session 里的 mfa_challenge_factors / mfa_factors
//
// 找不到就返回空串 —— 调用方据此判断「这个账号没开 MFA」。
func MFAFactorID(step *StepResponse) string {
	if step == nil {
		return ""
	}
	for _, holder := range []map[string]any{step.Page.Payload, step.Session} {
		if holder == nil {
			continue
		}
		for _, key := range []string{"mfa_challenge_factors", "mfa_factors"} {
			if id := factorIDFromList(holder[key]); id != "" {
				return id
			}
		}
	}
	return ""
}

// factorIDFromList 从「因子数组」里取第一个 totp 因子的 id。
func factorIDFromList(v any) string {
	list, ok := v.([]any)
	if !ok {
		return ""
	}
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if t, _ := m["factor_type"].(string); t != "" && t != MFAFactorTypeTOTP {
			continue
		}
		if id, _ := m["id"].(string); id != "" {
			return id
		}
	}
	return ""
}
