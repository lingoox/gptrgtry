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
	"time"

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

// pageResetPasswordNewPassword 是「设/改密码」流程里,验证码校验通过之后
// 服务端把页面推进到的页面类型(抓包 §12.2)。
//
// 页面类型不对就说明这条会话走错了分支 —— 比如服务端返回
// email_otp_verification(还在要码)或 external_url(已经登录完),
// 这时继续调 password/add 是白费劲,直接报错更容易定位。
const pageResetPasswordNewPassword = "reset_password_new_password"

// ErrPasswordlessLogin 表示服务端把这次登录导向了「邮箱验证码登录」,
// 而不是密码登录。//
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
// 未知 mode 必须明确报错,不能当成新账号:那样会一路走到建号,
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
	// Password 非空时,注册成功之后会用它设一次密码(password/add)。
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
	// DeviceID 是设备 id。
	//
	// ⚠️ 留空则由 auth 客户端自动生成一个 UUID(见 internal/auth 的 NewClient)。
	// ⚠️ 一次流程里必须始终是同一个:两段式注册(注册 → 设密码)会另起一条会话,
	// 那条会话必须继承第一段的设备 id —— 否则同一个账号会有两个设备 id,
	// 运营手上拿到哪个都不对。
	DeviceID string
	// SkipSO 为 true 时不发 openai-sentinel-so-token 头。
	SkipSO bool
	// BaseURL 是服务地址,测试时可改写。
	BaseURL string
}

// flowKind 是这个 State 走的是哪条流程,决定 SubmitOTP 的后续动作。
type flowKind int

const (
	// flowRegister 是注册流程:校验码之后还要建号。
	flowRegister flowKind = iota
	// flowPasswordlessLogin 是验证码登录流程:校验码之后直接换 token。
	flowPasswordlessLogin
	// flowPasswordSet 是「给已有账号设/改密码」流程:
	// 校验码之后调 password/add,不换 token。
	flowPasswordSet
)

// State 是注册状态机的状态。
type State struct {
	client    *auth.Client
	kind      flowKind
	stage     Stage
	tokens    *auth.TokenResponse
	name      string
	birthdate string
	// password 是「设/改密码」流程要用的新密码。
	password string
	// cfg 是这次运行的配置。第二段(设密码)要另起一条会话,
	// 靠它重新造一个客户端 —— 记下来就不用调用方再传一遍。
	cfg Config
	// otpSince 是「验证码发出的时刻。调用方只应该等这之后收到的验证码 ——
	// 否则会拿到上一次流程留下的旧码(码是单次性的,拿错会拿到
	// wrong_email_otp_code)。
	otpSince time.Time
	// otpConsumed 标记这个会话里的验证码**已经被校验过**。
	//
	// 码是一次性的:服务端只认第一次提交,第二次是 409 invalid_state。
	// 记这个位是为了在**本地**就挡住重试 ——
	// 校验通过之后的失败(create_account 500、换 token 失败之类)
	// 会让调用方很自然地想「再试一次」,而那时码早没了,
	// 重试只会拿到一个让人误解的 409。
	otpConsumed bool
	warnings    []string
}

// OTPSince 返回「应该从这个时刻之后的邮件里等验证码」的时刻。
//
// 零值表示没有限定(调用方自己决定)。
func (s *State) OTPSince() time.Time { return s.otpSince }

// Stage 返回当前阶段。
func (s *State) Stage() Stage { return s.stage }

// Tokens 返回换到的 token(未完成时为 nil)。
func (s *State) Tokens() *auth.TokenResponse { return s.tokens }

// DeviceID 返回本次流程**真正用的**设备 id。
//
// ⚠️ 运营要把它填进导入文件(账本 M145):它进了 oai-did cookie、
// authorize 的 device_id 查询参数,以及 chatgpt.com 域 25 字段的 [14]。
//
// ⚠️ 从 client.Cfg 读,不是从 cfg 读 —— cfg.DeviceID 留空时
// 真正生效的那个是 auth 客户端自动生成的 UUID,cfg 里是空的。
//
// ⚠️ 登录流程也会返回一个设备 id,但那是本次登录新生成的,
// 不是账号注册时的那个 ⇒ 别拿它填导入文件。
func (s *State) DeviceID() string {
	if s == nil || s.client == nil {
		return ""
	}
	return s.client.Cfg.DeviceID
}

// Warnings 返回流程中遇到的、不影响成功但值得知道的告警。
//
// 返回一份拷贝:把内部 slice 直接交出去,调用方就能改到我们的状态。
func (s *State) Warnings() []string {
	return append([]string(nil), s.warnings...)
}

// newClient 按配置造一个 auth 客户端,并按需改写服务地址(测试用)。
func newClient(cfg Config) (*auth.Client, error) {
	client, err := auth.NewClient(auth.Config{
		Proxy:     cfg.Proxy,
		UserAgent: cfg.UserAgent,
		SkipSO:    cfg.SkipSO,
		// ⚠️ 设备 id 必须传下去 —— 不传的话 auth 客户端会自己生成一个,
		// 运营指定的设备 id 就被丢掉了(这正是本卡要修的那件事)。
		DeviceID: cfg.DeviceID,
	})
	if err != nil {
		return nil, fmt.Errorf("register: new client: %w", err)
	}
	if cfg.BaseURL != "" {
		client.BaseURL = cfg.BaseURL
		client.Sentinel.ReqURL = cfg.BaseURL + "/backend-api/sentinel/req"
	}
	return client, nil
}

// Start 跑注册流程,直到「验证码待注入」这一步。
//
// 返回的 State 处于 StageNeedOTP;调用方拿到验证码后调 SubmitOTP 继续。
//
// 给了 Password 时,流程有**两段**:第一段注册,第二段设密码 ——
// 浏览器注册带密码时也是这么走的(两封验证码,抓包报告 §12.2)。
// 第二段开始时,SubmitOTP 返回的 State 仍然是 StageNeedOTP:
// 调用方要**再注入一次验证码**,直到 Stage 变成 StageDone。
//
// ⚠️ 不要试图在注册会话里直接调 password/add 建号后设密码:
// 建号那一刻这条会话的 auth_page 就作废了,同一个 auth_page 调 password/add
// 服务端回 409 invalid_state(实测,抓包报告 §12.2)。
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

	// 发码发生在 authorize/continue 里(服务端收到邮箱就发码),
	// 所以「发码时刻」要在这一步**之前**记 ——
	// 记晚了会漏掉那封刚到的验证码邮件。
	otpSince := time.Now()
	step, err := continueStep(client, cfg.Email)
	if err != nil {
		return nil, err
	}
	state, err := classifyAccount(step)
	if err != nil {
		// 未知的 mode:设密码路径上继续往下走(让服务端裁决),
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
		//
		// 包上 ErrPasswordlessLogin:调用方可以 errors.Is 判断,
		// 改成走验证码登录(Login 里同一个情形就是包了这个哨兵)。
		return nil, fmt.Errorf("register: account %s already exists; use passwordless login: %w",
			cfg.Email, ErrPasswordlessLogin)
	case accountPasswordLogin:
		return nil, fmt.Errorf("register: account %s already exists", cfg.Email)
	default:
		// classifyAccount 不会带着 accountUnknown 回来(未知情形已经在那里报错),
		// 这里只是兜底。
		return nil, fmt.Errorf("register: unexpected account state for %s", cfg.Email)
	}

	// ⚠️ 这里**不**调 user/register 设密码(抓包报告 §12.2)。
	//
	// 早先的实现是 user/register 设密码 + email-otp/send 发码,
	// 注册确实成功、token 也能拿到 —— 但那个密码**登不进去**:
	// password/verify 回 401 `password_reset_required`
	// (「为了安全请修改密码后再登录」)。
	//
	// 抓包给出的真相:浏览器的注册流程**最后一步是 password/add**,
	// 用的是注册表单里输入的同一个密码;而且浏览器**根本没调过 user/register**。
	// ⇒ 密码真正生效的地方是 password/add,不是 user/register。
	//
	// 所以现在:密码留给 create_account 之后的 password/add 去设,
	// 这里只等 authorize/continue 发来的那封验证码邮件。

	return &State{client: client, kind: flowRegister, stage: StageNeedOTP, name: cfg.Name, birthdate: cfg.Birthdate, password: cfg.Password, cfg: cfg, otpSince: otpSince}, nil
}

// StartPasswordSet 跑「给已有账号设/改密码」的流程,
// 直到「验证码待注入」这一步。
//
// 这条流程为什么必须单独有:注册时用 user/register 设的密码
// **不能直接登录** —— 服务端会回 401
// `password_reset_required`(「为了安全请修改密码后再登录」),要求先改一次。
// 账号建好之后跑这条流程设的密码,才是能用的
// (抓包报告 §12.1;实测白白白记下来的邮箱也是这个密码)。
//
// 流程:authorize(post_login_add_password=true) → session dump → authorize/continue
// → passwordless/send-otp(发码) → [注入验证码] → email-otp/validate
// → (page.type=reset_password_new_password) → password/add → oauth/token。
//
// 这条顺序是抓包 + 实测确认过的(抓包报告 §12.2):
//   - authorize 必须带 post_login_add_password=true,否则服务端不知道
//     「验证完邮箱码之后要进设置密码页」,validate 只会回 OAuth code;
//   - authorize/continue 不能省:它把邮箱绑到这条会话上
//     (账号已存在时它回 page.type=login_password,并不发码),
//     随后的 passwordless/send-otp 才是真正发码的那一步;
//   - passwordless/send-otp 的响应会带回**新的 auth_page**,
//     email-otp/validate 必须用它(客户端会自动跟上,见 auth.Client.trackAuthPage)。
//
// 验证码**只能校验一次**:码是一次性的,第二次提交同一个码服务端回
// 409 invalid_state(「登录会话已失效」)。
func StartPasswordSet(cfg Config) (*State, error) {
	if strings.TrimSpace(cfg.Email) == "" {
		return nil, fmt.Errorf("register: email is required")
	}
	if cfg.Password == "" {
		return nil, fmt.Errorf("register: password is required to set a password")
	}

	client, err := newClient(cfg)
	if err != nil {
		return nil, err
	}

	if _, err := client.AuthorizeForPasswordSet(); err != nil {
		return nil, fmt.Errorf("register: authorize: %w", err)
	}
	if _, err := client.SessionDump(); err != nil {
		return nil, fmt.Errorf("register: session dump: %w", err)
	}
	step, err := client.Continue(cfg.Email)
	if err != nil {
		return nil, fmt.Errorf("register: continue: %w", err)
	}
	state, err := classifyAccount(step)
	if err != nil {
		return nil, err
	}
	switch state {
	case accountPasswordlessLogin, accountPasswordLogin:
		// 账号存在,继续。
	case accountSignup:
		return nil, fmt.Errorf("register: account %s does not exist; register it first", cfg.Email)
	default:
		return nil, fmt.Errorf("register: unexpected account state for %s", cfg.Email)
	}

	// 发码:带 post_login_add_password 的会话里,authorize/continue 是不发码的
	// (实测:邮箱里没有新码)——浏览器那次是显式调
	// passwordless/send-otp 发的。这里补上那一步。
	//
	// 发码失败不直接失败:continue 可能已经发过码(重复发码会被限流),
	// 真正的失败信号是等不到验证码。失败降级成一条 warning。
	otpSince := time.Now()
	if _, err := client.SendPasswordlessOTP(); err != nil {
		st := &State{client: client, kind: flowPasswordSet, stage: StageNeedOTP, password: cfg.Password}
		st.warnings = append(st.warnings, fmt.Sprintf("send passwordless otp: %v", err))
		return st, nil
	}

	return &State{client: client, kind: flowPasswordSet, stage: StageNeedOTP, password: cfg.Password, otpSince: otpSince}, nil
}

// SubmitOTP 注入邮箱验证码,继续走完建号与 token 交换。
func (s *State) SubmitOTP(code string) (*State, error) {
	if s.stage != StageNeedOTP {
		return s, fmt.Errorf("register: cannot submit otp in stage %s", s.stage)
	}
	// 码是一次性的:已经校验过就不要再打服务端了 ——
	// 服务端对第二次提交回 409 invalid_state,那个错会让人误以为是会话坏了。
	if s.otpConsumed {
		return s, fmt.Errorf("register: otp already used in this session (codes are single-use); start a new session")
	}
	if strings.TrimSpace(code) == "" {
		return s, fmt.Errorf("register: otp code is empty")
	}

	step, err := s.client.ValidateOTP(code)
	if err != nil {
		return s, fmt.Errorf("register: validate otp: %w", err)
	}
	// 校验成功 ⇒ 这个码已经废了(哪怕后面建号/换 token 失败)。
	s.otpConsumed = true

	if s.kind == flowPasswordSet {
		// 改密码流程:验证码校验通过后,页面被推进到「设置新密码」
		// (page.type=reset_password_new_password),然后用当前 auth_page 调 password/add。
		//
		// ⚠️ 验证码**只能校验一次**:码是一次性的,第二次提交同一个码
		// 服务端回 409 invalid_state(「登录会话已失效」)。
		// 踩过这个坑:早先的实现在这里把 ValidateOTP 调了两次,第二次必然失败,
		// 于是「设密码」流程永远走不到 password/add。
		if step.PageType() != pageResetPasswordNewPassword {
			return s, fmt.Errorf("register: unexpected page type %q after otp (want %q)",
				step.PageType(), pageResetPasswordNewPassword)
		}
		step, err = s.client.AddPassword(s.password)
		if err != nil {
			return s, fmt.Errorf("register: add password: %w", err)
		}
		s.stage = StageDone
		// password/add 的响应里带 OAuth code:换到 token 即证明新密码已经生效
		// (服务端不再要求 password_reset)。换不到不算失败 —— 密码已经设上了,
		// 降级成一条 warning。
		if authCode := step.Code(); authCode != "" {
			tokens, err := s.client.ExchangeToken(authCode)
			if err != nil {
				s.warnings = append(s.warnings, fmt.Sprintf("exchange token after password set: %v", err))
			} else {
				s.tokens = tokens
			}
		}
		return s, nil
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

	// 给了密码就还有第二段:另起一条会话跑「设密码」。
	//
	// 为什么不能在建号之后、在这条会话里直接调 password/add:
	// 建号那一刻这条会话的 auth_page 就作废了,同一个 auth_page 调
	// password/add 服务端回 409 invalid_state(实测,抓包报告 §12.2)。
	// 浏览器那边的形状是「再发一次验证码 → 再校验一次 → 才设密码」,
	// 等价于另起一条会话重新 authorize —— 那条会话的 auth_page 才是新的。
	if s.password != "" {
		next, err := s.startPasswordSetPhase()
		if err != nil {
			return s, err
		}
		// 账号已经建好、token 也拿到了 —— 即使设密码这一段出问题,
		// 前面那一步的成果不能丢:把告警带过去。
		next.warnings = append(next.warnings, s.warnings...)
		return next, nil
	}

	s.stage = StageDone
	return s, nil
}

// startPasswordSetPhase 进入第二段(设密码):另起一条会话重新 authorize。
//
// 为什么另起会话而不是复用注册那条:注册会话的 auth_page 在建号时就作废了,
// 复用它调 password/add 会 409 invalid_state(抓包报告 §12.2)。
//
// 新会话是匿名的:authorize 带 post_login_add_password=true,
// 服务端会把这条会话导向「验证邮箱码 → 设置新密码」那条路。
func (s *State) startPasswordSetPhase() (*State, error) {
	cfg := s.cfg
	cfg.Password = s.password
	// ⚠️ 把设备 id 带回下一段:第二段是另一条会话(另一个客户端),
	// 不带的话它会自己生成一个新的 ⇒ 同一个账号两个设备 id,
	// 运营手上拿到哪个都不对(账本 M145 的下半截)。
	cfg.DeviceID = s.DeviceID()
	next, err := StartPasswordSet(cfg)
	if err != nil {
		return s, fmt.Errorf("register: start password set: %w", err)
	}
	// 第一段拿到的 token 先留着:第二段万一失败,这些 token 还能用
	// (账号已经建好了,能用验证码登录)。
	next.tokens = s.tokens
	return next, nil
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
	// 发码时刻:调用方只该等这之后的邮件。
	st.otpSince = time.Now()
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
