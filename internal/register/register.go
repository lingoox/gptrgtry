// Package register 是 auth.openai.com 的注册与登录状态机。
//
// 验证码当成外部注入的入参:Start 跑到邮箱验证页就返回,
// 拿到验证码后调 SubmitOTP 继续。mailbox 只是验证码来源的一种实现。
//
// 抓包报告: docs/capture/2026-11-30-auth-openai-registration-flow.md
// 注册流程见 §2.4–§2.7、§6.2,密码登录流程见 §7.1,验证码登录见 §7.3。
package register

import (
	"errors"
	"fmt"
	"strings"

	"gptrgtry/internal/auth"
	"gptrgtry/internal/totp"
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

// email_verification_mode 的取值(抓包报告 §7.2/§7.3)。
const (
	// ModePasswordlessSignup 表示账号不存在,这次是来注册的。
	ModePasswordlessSignup = "passwordless_signup"
	// ModePasswordlessLogin 表示账号存在,服务端提供「邮箱验证码登录」。
	ModePasswordlessLogin = "passwordless_login"
)

// ErrPasswordlessLogin 表示服务端把这次登录导向了「邮箱验证码登录」,
// 而不是密码登录。
//
// 调用方(例如 cmd/regtest)可以用 errors.Is 识别它,并自动改走验证码登录 ——
// 用户给不给 -password 是一回事,服务端给哪条路是另一回事。
var ErrPasswordlessLogin = errors.New("account is served by the passwordless login flow; use passwordless login")

// accountState 是服务端对「这个邮箱」的判定。
type accountState int

const (
	// accountUnknown 是判定不出来的状态(未知的 page.type 或未知的 mode)。
	accountUnknown accountState = iota
	// accountSignup 是账号不存在,这次是注册。
	accountSignup
	// accountPasswordlessLogin 是账号存在,服务端提供「邮箱验证码登录」。
	accountPasswordlessLogin
	// accountPasswordLogin 是账号存在,走密码登录。
	accountPasswordLogin
)

// classifyAccount 把 authorize/continue 的响应翻译成账号判定。
//
// 分支依据(抓包报告 §7.2/§7.3):
//
//	page.type=email_otp_verification + mode=passwordless_signup → 账号不存在(注册)
//	page.type=email_otp_verification + mode=passwordless_login  → 账号存在(验证码登录)
//	page.type=login_password                                    → 账号存在(密码登录)
//
// 未知 mode 必须明确报错,不能当成新账号:那样会一路走到 user/register,
// 服务端只会回一个语焉不详的 400,排查起来要多绕一大圈。
// (唯一例外是设密码路径上的未知 mode,见 Start。)
func classifyAccount(step *auth.StepResponse) (accountState, error) {
	switch step.PageType() {
	case "email_otp_verification":
		mode := step.PayloadString("email_verification_mode")
		switch mode {
		case ModePasswordlessSignup:
			return accountSignup, nil
		case ModePasswordlessLogin:
			return accountPasswordlessLogin, nil
		default:
			return accountUnknown, &unknownModeError{mode: mode}
		}
	case "login_password":
		return accountPasswordLogin, nil
	default:
		return accountUnknown, fmt.Errorf("register: unexpected page type %q", step.PageType())
	}
}

// unknownModeError 表示 email_verification_mode 是个没见过的值。
//
// 用一个专门的错误类型(而不是一个哨兵错误变量)是为了把「mode 未知」与
// 「page.type 未知」区分开:只有 mode 未知在设密码路径上可以放行。
type unknownModeError struct {
	mode string
}

// Error 实现 error 接口。
func (e *unknownModeError) Error() string {
	return fmt.Sprintf("register: unexpected email verification mode %q", e.mode)
}

// continueStep 跑「协议前奏」:authorize → session dump → authorize/continue。
//
// 三个入口(Start / Login / LoginWithCode)的前奏完全一样。抄三份已经开始漂移 ——
// 分支判定一旦改了就会漏改一处,所以收在这里,让判定逻辑也只有一份。
func continueStep(client *auth.Client, email string) (*auth.StepResponse, error) {
	if _, err := client.Authorize(); err != nil {
		return nil, fmt.Errorf("register: authorize: %w", err)
	}
	if _, err := client.SessionDump(); err != nil {
		return nil, fmt.Errorf("register: session dump: %w", err)
	}
	step, err := client.Continue(email)
	if err != nil {
		return nil, fmt.Errorf("register: continue: %w", err)
	}
	return step, nil
}

// Config 是注册/登录的配置。
type Config struct {
	// Email 是要注册的邮箱。
	Email string
	// Password 非空时走「设密码」路径(user/register + email-otp/send)。
	Password string
	// TOTPSecret 是账号绑定的身份验证器密钥(Base32)。
	//
	// 账号开了 MFA 时,密码登录在 password/verify 之后还要再走一步
	// mfa/verify,那一步要一个 6 位 TOTP 码 —— 用这个密钥算出来。
	// 空则不做 MFA(账号没开 MFA 时也留空)。
	TOTPSecret string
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

// flowKind 是这个 State 走的是哪条流程,决定 SubmitOTP 的后续动作。
type flowKind int

const (
	// flowRegister 是注册流程:校验码之后还要建号。
	flowRegister flowKind = iota
	// flowPasswordlessLogin 是验证码登录流程:校验码之后直接换 token。
	flowPasswordlessLogin
)

// State 是注册状态机的状态。
type State struct {
	client    *auth.Client
	kind      flowKind
	stage     Stage
	tokens    *auth.TokenResponse
	name      string
	birthdate string
	warnings  []string
}

// Stage 返回当前阶段。
func (s *State) Stage() Stage { return s.stage }

// Tokens 返回换到的 token(未完成时为 nil)。
func (s *State) Tokens() *auth.TokenResponse { return s.tokens }

// Warnings 返回流程中遇到的、不影响成功但值得知道的告警。
//
// 返回一份拷贝:把内部 slice 直接交出去,调用方就能改到我们的状态。
func (s *State) Warnings() []string {
	return append([]string(nil), s.warnings...)
}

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
//
// email_otp_verification 还要看 payload 里的 email_verification_mode:
// passwordless_signup 才是新账号;passwordless_login 说明账号**已经存在**,
// 只是服务端在提供「邮箱验证码登录」这条路(抓包报告 §7.3)。
//
// **未知的 mode 在设密码路径上不再直接报错**:设密码本来就是 /email-verification
// 页上的纯前端跳转(抓包 §6.2),authorize/continue 返回的 mode 本来就该是
// signup 支。实测也证明这道门是通的 —— A3 之后跑的那次注册(抓包 §9.5)里,
// 新鲜邮箱的 authorize/continue 返回的就是 passwordless_signup,Start 顺利过去了。
// 但 mode 是服务端将来可能加的新值,为了一个「服务端将来加的第三种 mode」
// 把一个本来能注册成功的号挡在门外,代价太大 —— 让服务端裁决:
// user/register 的响应才是「账号存不存在」的权威。
// 已知 mode 的判定不变(passwordless_login 在设密码路径上仍然报「账号已存在」);
// 无密码的注册路径遇到未知 mode 仍然明确报错。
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

	step, err := continueStep(client, cfg.Email)
	if err != nil {
		return nil, err
	}
	state, err := classifyAccount(step)
	if err != nil {
		// 未知的 mode:设密码路径上继续往下走(让 user/register 裁决),
		// 其余情况(无密码的注册路径、未知 page.type)仍然明确报错。
		var unknownMode *unknownModeError
		if cfg.Password == "" || !errors.As(err, &unknownMode) {
			return nil, err
		}
		state = accountSignup
	}
	switch state {
	case accountSignup:
		// 新账号:验证码已发。
	case accountPasswordlessLogin:
		// 账号已存在,只是服务端在提供验证码登录这条路。
		return nil, fmt.Errorf("register: account %s already exists; use passwordless login", cfg.Email)
	case accountPasswordLogin:
		return nil, fmt.Errorf("register: account %s already exists", cfg.Email)
	default:
		// classifyAccount 不会带着 accountUnknown 回来(未知情形已经在那里报错),
		// 这里只是兜底。
		return nil, fmt.Errorf("register: unexpected account state for %s", cfg.Email)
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

	return &State{client: client, kind: flowRegister, stage: StageNeedOTP, name: cfg.Name, birthdate: cfg.Birthdate}, nil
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

	if s.kind == flowPasswordlessLogin {
		// 验证码登录:校验通过后 continue_url 里直接带 OAuth code,
		// 不经过 about_you / create_account。
		authCode := step.Code()
		if authCode == "" {
			return s, fmt.Errorf("register: email-otp/validate did not return a code (page type %q)", step.PageType())
		}
		tokens, err := s.client.ExchangeToken(authCode)
		if err != nil {
			return s, fmt.Errorf("register: exchange token: %w", err)
		}
		s.tokens = tokens
		s.stage = StageDone
		return s, nil
	}

	// 注册路径:校验码之后是 about_you → create_account → oauth/token。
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
// email_otp_verification 说明账号不存在,登录无从谈起 —— 但要先看
// page.payload.email_verification_mode:passwordless_login 表示账号**存在**,
// 只是服务端在提供验证码登录这条路(抓包报告 §7.3),那种情况会返回
// ErrPasswordlessLogin,调用方应改用 ContinuePasswordless。
//
// **返回值与错误可以同时给**:命中 passwordless 分支时,Login 会把
// **那条已经走完前奏的会话**(同一个 auth.Client、同一份 cookie、同一个
// auth_page)作为 State 一起返回,错误是 ErrPasswordlessLogin。调用方要用
// errors.Is 判断,再用返回的 State 调 ContinuePasswordless 在**同一条会话**
// 上继续 —— 另起一条 authorize/continue 会让服务端对同一个邮箱发两次码
// (抓包 §7.7/§9.6:这个出口 IP 被限流)。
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

	step, err := continueStep(client, cfg.Email)
	if err != nil {
		return nil, err
	}
	state, err := classifyAccount(step)
	if err != nil {
		return nil, err
	}
	switch state {
	case accountPasswordLogin:
		// 账号已存在:可以走密码登录。
	case accountPasswordlessLogin:
		// 账号存在,但服务端给的是验证码登录这条路 —— 密码登录走不通。
		// 把这条已经走完前奏的会话一起带回去,调用方可以在**同一条会话**
		// 上继续(见 ContinuePasswordless):另起一条 authorize/continue
		// 会让服务端对同一个邮箱发两次码。
		st := &State{client: client, kind: flowPasswordlessLogin, stage: StageNeedOTP}
		return st, fmt.Errorf("register: account %s: %w", cfg.Email, ErrPasswordlessLogin)
	case accountSignup:
		return nil, fmt.Errorf("register: account %s does not exist", cfg.Email)
	default:
		// classifyAccount 不会带着 accountUnknown 回来(未知情形已经在那里报错),
		// 这里只是兜底。
		return nil, fmt.Errorf("register: unexpected account state for %s", cfg.Email)
	}

	step, err = client.VerifyPassword(cfg.Password)
	if err != nil {
		return nil, fmt.Errorf("register: verify password: %w", err)
	}
	// 账号开了 MFA 时,password/verify 之后还要再走一步 mfa/verify。
	// 服务端把因子列表放在响应里(policy 见 auth.MFAFactorID 的注释),
	// 拿不到因子就说明这个账号没开 MFA,直接往下走。
	if factorID := auth.MFAFactorID(step); factorID != "" {
		step, err = verifyMFA(client, factorID, cfg.TOTPSecret)
		if err != nil {
			return nil, err
		}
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

// verifyMFA 走完 MFA 那一步:发挑战 → 算 TOTP 码 → 校验。
//
// 没给 TOTPSecret 时直接报错:这时候不能猜 —— 猜错会白白消耗一次挑战,
// 而且真正的码只有身份验证器有。
func verifyMFA(client *auth.Client, factorID, totpSecret string) (*auth.StepResponse, error) {
	if strings.TrimSpace(totpSecret) == "" {
		return nil, fmt.Errorf("register: account requires MFA but no TOTP secret was given")
	}
	challenge, err := client.IssueMFAChallenge(factorID)
	if err != nil {
		return nil, fmt.Errorf("register: issue mfa challenge: %w", err)
	}
	// 挑战可能换因子(比如服务端指定了另一个),优先用挑战里给的那个。
	if len(challenge.Factors) > 0 && challenge.Factors[0].ID != "" {
		factorID = challenge.Factors[0].ID
	}
	code, err := totp.Now(totpSecret)
	if err != nil {
		return nil, fmt.Errorf("register: compute totp: %w", err)
	}
	step, err := client.VerifyMFA(factorID, code)
	if err != nil {
		return nil, fmt.Errorf("register: verify mfa: %w", err)
	}
	return step, nil
}

// ContinuePasswordless 在已有的 auth 会话上触发「邮箱验证码登录」的发码,
// 返回处于 StageNeedOTP 的 State。
//
// st 必须是 Login 在 ErrPasswordlessLogin 分支上带回来的那条会话 ——
// 复用同一个客户端才能复用同一份 cookie 与 auth_page,
// 不要在这里另起一条 authorize/continue(服务端会对同一个邮箱发两次码)。
//
// 发码失败不直接失败:authorize/continue 可能已经发过码,重复发码被限流
// 不代表登录失败 —— 真正的失败信号是等不到验证码。所以失败降级成
// st.warnings 里的一条 warning。
func ContinuePasswordless(st *State) (*State, error) {
	if st == nil {
		return nil, fmt.Errorf("register: nil state")
	}
	// 只接受「验证码登录」的会话。注册流程的 State 传进来会被静默改成
	// 验证码登录(不建号、只换 token),那是一个很难查的错 —— 这里直接拒绝。
	if st.kind != flowPasswordlessLogin {
		return nil, fmt.Errorf("register: state is not a passwordless-login session")
	}
	st.stage = StageNeedOTP
	if _, err := st.client.SendPasswordlessOTP(); err != nil {
		st.warnings = append(st.warnings, fmt.Sprintf("send passwordless otp: %v", err))
	}
	return st, nil
}

// LoginWithCode 走「邮箱验证码登录」(passwordless 登录)流程。
//
// 抓包报告 §7.3:账号存在且服务端提供验证码登录时,authorize/continue 返回
// email_otp_verification + email_verification_mode=passwordless_login;
// 再 POST passwordless/send-otp 发码;之后复用 email-otp/validate 校验码,
// 校验通过后 continue_url 里直接带 OAuth code(与 §7.1 的 password/verify 同样形状)。
//
// 返回的 State 处于 StageNeedOTP:调用方拿到验证码后调 SubmitOTP 继续。
func LoginWithCode(cfg Config) (*State, error) {
	if strings.TrimSpace(cfg.Email) == "" {
		return nil, fmt.Errorf("register: email is required")
	}

	client, err := newClient(cfg)
	if err != nil {
		return nil, err
	}
	step, err := continueStep(client, cfg.Email)
	if err != nil {
		return nil, err
	}
	state, err := classifyAccount(step)
	if err != nil {
		return nil, err
	}
	switch state {
	case accountPasswordlessLogin:
		// 账号存在,继续。
	case accountSignup:
		return nil, fmt.Errorf("register: account %s does not exist", cfg.Email)
	case accountPasswordLogin:
		return nil, fmt.Errorf("register: account %s requires a password; use password login", cfg.Email)
	default:
		// classifyAccount 不会带着 accountUnknown 回来(未知情形已经在那里报错),
		// 这里只是兜底。
		return nil, fmt.Errorf("register: unexpected account state for %s", cfg.Email)
	}

	return ContinuePasswordless(&State{client: client, kind: flowPasswordlessLogin, stage: StageNeedOTP})
}
