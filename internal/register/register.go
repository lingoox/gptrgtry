// Package register 是 auth.openai.com 的注册与登录状态机。
//
// 验证码当成外部注入的入参:Start 跑到邮箱验证页就返回,
// 拿到验证码后调 SubmitOTP 继续。mailbox 只是验证码来源的一种实现。
//
// 抓包报告: docs/capture/2026-11-30-auth-openai-registration-flow.md
// 注册流程见 §2.4–§2.7、§6.2,密码登录流程见 §7.1。
package register

import (
	"fmt"
	"strings"

	"gptrgtry/internal/auth"
)

// Stage 是注册/登录流程的阶段。
type Stage int

const (
	// StageNeedOTP 表示流程停在邮箱验证码这一步,等待外部注入。
	StageNeedOTP Stage = iota
	// StageDone 表示已经换到 token。
	StageDone
)

// String 返回阶段的可读名字。
func (s Stage) String() string {
	switch s {
	case StageNeedOTP:
		return "need_otp"
	case StageDone:
		return "done"
	default:
		return fmt.Sprintf("stage(%d)", int(s))
	}
}

// Config 是注册/登录的配置。
type Config struct {
	// Email 是要注册的邮箱。
	Email string
	// Password 非空时走「设密码」路径(user/register + email-otp/send)。
	Password string
	// Name 是建号时填的名字。
	Name string
	// Birthdate 是建号时填的出生日期 YYYY-MM-DD。
	Birthdate string
	// Proxy 是 HTTP 代理。
	Proxy string
	// UserAgent 是浏览器 UA。
	UserAgent string
	// SkipSO 为 true 时不发 openai-sentinel-so-token 头。
	SkipSO bool
	// BaseURL / PlatformURL 是服务地址,测试时可改写。
	BaseURL     string
	PlatformURL string
}

// State 是注册状态机的状态。
type State struct {
	client    *auth.Client
	stage     Stage
	tokens    *auth.TokenResponse
	name      string
	birthdate string
}

// Stage 返回当前阶段。
func (s *State) Stage() Stage { return s.stage }

// Tokens 返回换到的 token(未完成时为 nil)。
func (s *State) Tokens() *auth.TokenResponse { return s.tokens }

// newClient 按配置造一个 auth 客户端,并按需改写服务地址(测试用)。
func newClient(cfg Config) (*auth.Client, error) {
	client, err := auth.NewClient(auth.Config{
		Email:     cfg.Email,
		Password:  cfg.Password,
		Proxy:     cfg.Proxy,
		UserAgent: cfg.UserAgent,
		SkipSO:    cfg.SkipSO,
	})
	if err != nil {
		return nil, fmt.Errorf("register: new client: %w", err)
	}
	if cfg.BaseURL != "" {
		client.BaseURL = cfg.BaseURL
		client.Sentinel.ReqURL = cfg.BaseURL + "/backend-api/sentinel/req"
	}
	// PlatformURL 单独给时优先;否则跟着 BaseURL 走(测试时两者同源)。
	// 不能直接赋空串:那会把默认的 platform 地址抹掉。
	switch {
	case cfg.PlatformURL != "":
		client.PlatformURL = cfg.PlatformURL
	case cfg.BaseURL != "":
		client.PlatformURL = cfg.BaseURL
	}
	return client, nil
}

// Start 跑注册流程,直到「验证码待注入」这一步。
//
// 返回的 State 处于 StageNeedOTP;调用方拿到验证码后调 SubmitOTP 继续。
//
// 账号存不存在由服务端判定(抓包报告 §7.2):authorize/continue 返回
// email_otp_verification 说明是新账号(验证码已发),返回 login_password
// 说明账号已存在 —— 那条路要走登录,不是注册。
func Start(cfg Config) (*State, error) {
	if strings.TrimSpace(cfg.Email) == "" {
		return nil, fmt.Errorf("register: email is required")
	}
	if cfg.Name == "" {
		cfg.Name = "Test User"
	}
	if cfg.Birthdate == "" {
		cfg.Birthdate = "1996-01-01"
	}

	client, err := newClient(cfg)
	if err != nil {
		return nil, err
	}

	if _, err := client.Authorize(); err != nil {
		return nil, fmt.Errorf("register: authorize: %w", err)
	}
	if _, err := client.SessionDump(); err != nil {
		return nil, fmt.Errorf("register: session dump: %w", err)
	}

	step, err := client.Continue(cfg.Email)
	if err != nil {
		return nil, fmt.Errorf("register: continue: %w", err)
	}
	switch step.PageType() {
	case "email_otp_verification":
		// 新账号:验证码已发。
	case "login_password":
		return nil, fmt.Errorf("register: account %s already exists", cfg.Email)
	default:
		return nil, fmt.Errorf("register: unexpected page type %q", step.PageType())
	}

	if cfg.Password != "" {
		// 设密码路径(抓包报告 §6.2):user/register 设密码,再显式发码。
		if _, err := client.RegisterPassword(cfg.Email, cfg.Password); err != nil {
			return nil, fmt.Errorf("register: set password: %w", err)
		}
		if _, err := client.SendSignupOTP(); err != nil {
			return nil, fmt.Errorf("register: send signup otp: %w", err)
		}
	}

	return &State{client: client, stage: StageNeedOTP, name: cfg.Name, birthdate: cfg.Birthdate}, nil
}

// SubmitOTP 注入邮箱验证码,继续走完建号与 token 交换。
func (s *State) SubmitOTP(code string) (*State, error) {
	if s.stage != StageNeedOTP {
		return s, fmt.Errorf("register: cannot submit otp in stage %s", s.stage)
	}
	if strings.TrimSpace(code) == "" {
		return s, fmt.Errorf("register: otp code is empty")
	}

	step, err := s.client.ValidateOTP(code)
	if err != nil {
		return s, fmt.Errorf("register: validate otp: %w", err)
	}
	if step.PageType() != "about_you" {
		return s, fmt.Errorf("register: unexpected page type %q after otp", step.PageType())
	}

	step, err = s.client.CreateAccount(s.name, s.birthdate)
	if err != nil {
		return s, fmt.Errorf("register: create account: %w", err)
	}
	authCode := step.Code()
	if authCode == "" {
		return s, fmt.Errorf("register: create_account did not return a code")
	}

	tokens, err := s.client.ExchangeToken(authCode)
	if err != nil {
		return s, fmt.Errorf("register: exchange token: %w", err)
	}
	s.tokens = tokens
	s.stage = StageDone
	return s, nil
}

// Login 走密码登录流程,成功返回处于 StageDone 的 State。
//
// 抓包报告 §7.1:authorize → session dump → authorize/continue
// (page.type=login_password)→ password/verify → oauth/token。
// 账号存不存在同样由服务端判定:authorize/continue 返回
// email_otp_verification 说明账号不存在,登录无从谈起。
//
// Login 不需要 Name / Birthdate —— 那两个只有建号才用得上。
func Login(cfg Config) (*State, error) {
	if strings.TrimSpace(cfg.Email) == "" {
		return nil, fmt.Errorf("register: email is required")
	}
	if cfg.Password == "" {
		return nil, fmt.Errorf("register: password is required for login")
	}

	client, err := newClient(cfg)
	if err != nil {
		return nil, err
	}

	if _, err := client.Authorize(); err != nil {
		return nil, fmt.Errorf("register: authorize: %w", err)
	}
	if _, err := client.SessionDump(); err != nil {
		return nil, fmt.Errorf("register: session dump: %w", err)
	}

	step, err := client.Continue(cfg.Email)
	if err != nil {
		return nil, fmt.Errorf("register: continue: %w", err)
	}
	switch step.PageType() {
	case "login_password":
		// 账号已存在:可以走密码登录。
	case "email_otp_verification":
		return nil, fmt.Errorf("register: account %s does not exist", cfg.Email)
	default:
		return nil, fmt.Errorf("register: unexpected page type %q", step.PageType())
	}

	step, err = client.VerifyPassword(cfg.Password)
	if err != nil {
		return nil, fmt.Errorf("register: verify password: %w", err)
	}
	authCode := step.Code()
	if authCode == "" {
		return nil, fmt.Errorf("register: password/verify did not return a code")
	}

	tokens, err := client.ExchangeToken(authCode)
	if err != nil {
		return nil, fmt.Errorf("register: exchange token: %w", err)
	}
	return &State{client: client, stage: StageDone, tokens: tokens}, nil
}
