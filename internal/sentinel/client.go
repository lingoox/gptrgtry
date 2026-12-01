package sentinel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/prooftoken"
	"gptrgtry/internal/so"
	"gptrgtry/internal/turnstile"
	"gptrgtry/internal/util"
)

// auth.openai.com 的 flow 取值表:每个 flow 对应一个账号端点的用途
// (抓包报告 docs/capture/2026-11-30-auth-openai-registration-flow.md §7.5/§7.6)。
//
// 注意:auth 域**不能**用 chatgpt.com 的 "chatgpt" flow,prooftoken 里的
// DefaultFlow 只是 chatgpt 域的历史默认值。
const (
	// FlowAuthorizeContinue 对应 authorize/continue 与 passwordless/send-otp。
	FlowAuthorizeContinue = "authorize_continue"
	// FlowEmailOTPValidate 对应 email-otp/validate。
	FlowEmailOTPValidate = "email_otp_validate"
	// FlowUsernamePasswordCreate 对应 user/register。
	FlowUsernamePasswordCreate = "username_password_create"
	// FlowOAuthCreateAccount 对应 create_account。
	FlowOAuthCreateAccount = "oauth_create_account"
	// FlowPasswordVerify 对应 password/verify。
	FlowPasswordVerify = "password_verify"
	// FlowVerifyMFA 对应 mfa/verify(校验 TOTP 验证码)。
	//
	// 2026-12-01 补抓(抓包报告 §11.3)确认:密码校验通过后如果账号开了 MFA,
	// 下一步是 mfa/verify,它带的是**另一个** flow —— 不是 password_verify。
	FlowVerifyMFA = "verify_mfa"
	// FlowPasswordReset 对应 password/add(给已有账号设/改密码)。
	//
	// 2026-12-01 补抓(抓包报告 §12.1)确认:这是**第三个**密码相关的 flow ——
	// 注册时设密码是 username_password_create,登录校验是 password_verify,
	// 而「账号已存在时改密码」是 password_reset。
	FlowPasswordReset = "password_reset"
)

// authPageSearchKeys 是 auth 域页面的 query key 列表,进 25 字段指纹的 [15]。
const authPageSearchKeys = "auth_page"

// Config 是 sentinel 客户端需要的全部上下文。
type Config struct {
	// DeviceID 是设备 id (UUID),进 sentinel/req 的 id 与两个头的 id。
	DeviceID string
	// UserAgent 是浏览器 UA,进 25 字段指纹的 [4]。
	UserAgent string
	// Language 是 navigator.language,进 [7]。留空表示未设置,
	// Prepare 时从活的全局 browser 画像取。
	Language string
	// Languages 是 navigator.languages 逗号连接,进 [8]。留空表示未设置,
	// Prepare 时按 Language 推导(见 proofConfig)。
	Languages string
	// Timezone 是 IANA 时区名,进 [1]。
	Timezone string
	// ScreenWidth / ScreenHeight 决定 [0]。留 0 表示未设置,
	// Prepare 时从活的全局 browser 画像取。
	ScreenWidth  int
	ScreenHeight int
	// HardwareConcurrency 进 [16]。留 0 表示未设置,
	// Prepare 时从活的全局 browser 画像取。
	HardwareConcurrency int
	// SentinelSV 是 SDK 版本,进 [5]。留空时用 SDKVersion。
	SentinelSV string
	// NullBuildID 为 true 时 25 字段的 [6] 置 null(auth 域实测就是 null)。
	// 本包只服务 auth 域,NewClient 会**强制**把它置 true:这个字段只是为了在
	// 调用点显式写出这条不变式,并不用于选择行为 —— 传 false 的行为仍然是 true。
	NullBuildID bool
	// SkipSO 为 true 时完全不解 so 段(不发 so 头)。
	SkipSO bool
	// SOBudget 是 so 求解的时间预算,超时即放弃 so 头。默认 5s。
	SOBudget time.Duration
}

// Client 是 sentinel.openai.com 的客户端。
type Client struct {
	// HTTP 是底层 TLS 指纹客户端;为 nil 时 Prepare 会报错。
	HTTP httpclient.AuroraHttpClient
	// Cfg 是指纹与流程上下文。
	Cfg Config
	// ReqURL 是 sentinel 请求地址,测试时可改写。
	ReqURL string
	// FrameURL 是 Referer 用的 iframe 地址。
	FrameURL string
	// SessionID 是 SDK 会话 id(对应指纹 [14]),一次页面加载内保持不变。
	SessionID string
}

// NewClient 构造 sentinel 客户端。内部会确保 browserfp 的全局画像已初始化,
// 保证 browserfp.Get() 不返回 nil(否则 turnstile/so 的 window mock 会 panic)。
//
// 注意这里**只补初始化、不重建画像**:browserfp.Init() 会重新随机生成全局画像,
// 如果每次构造 client 都重建,指纹(屏幕/语言/并发数,来自调用方先前读到的画像)
// 与 turnstile/so 的 window mock(来自新画像)就会描述两个不同的浏览器,
// 同一请求里的两处自相矛盾。画像在整个进程内保持稳定。
//
// 指纹维度(屏幕尺寸/并发数/语言)**不在这里定格**:它们在 Prepare 时从活的
// 全局画像取(见 proofConfig),这样即使 client 构造之后有人重新 Init 了
// browserfp,指纹也跟着新画像走,始终与 turnstile/so 的 window mock 一致。
//
// SessionID 在构造时生成一次并固定下来:它对应 SDK 的 this.sid,必须在一个
// 页面加载的生命周期内保持稳定,不能每次请求重新生成。
func NewClient(httpClient httpclient.AuroraHttpClient, cfg Config) *Client {
	ensureBrowserProfile()
	if cfg.SentinelSV == "" {
		cfg.SentinelSV = SDKVersion
	}
	if cfg.SOBudget <= 0 {
		cfg.SOBudget = 5 * time.Second
	}
	// auth 域的页面没有 data-build 属性,25 字段的 [6] 必须是 null。
	cfg.NullBuildID = true
	return &Client{
		HTTP:      httpClient,
		Cfg:       cfg,
		ReqURL:    ReqURL,
		FrameURL:  FrameURL,
		SessionID: util.NewUUID(),
	}
}

// Prepare 发一次 sentinel/req,并把三类挑战解成两个请求头的值。
//
// flow 必须是**这一步要服务的账号端点的 flow**(抓包报告 §7.6):
// authorize_continue / email_otp_validate / username_password_create /
// oauth_create_account / password_verify。flow 不能为空 —— 空值会被
// prooftoken 换成 chatgpt.com 的 "chatgpt",在 auth 域是错的。
// pageOpen 是当前页面加载的时刻,用来算 25 字段的 [13]。
func (c *Client) Prepare(ctx context.Context, flow string, pageOpen time.Time) (*Tokens, error) {
	if c.HTTP == nil {
		return nil, fmt.Errorf("sentinel: http client is nil")
	}
	if flow == "" {
		return nil, fmt.Errorf("sentinel: flow must not be empty")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 兜底:直接用结构体字面量构造 Client 时可能没走过 NewClient,
	// 而 turnstile/so 依赖 browserfp.Get() 非 nil。
	ensureBrowserProfile()

	pc := c.proofConfig(pageOpen)
	requirements := pc.GenerateRequirementsToken()

	body := prooftoken.BuildSentinelRequestBody(requirements, c.Cfg.DeviceID, flow)
	resp, err := c.HTTP.Request(httpclient.POST, c.ReqURL, c.reqHeaders(), nil, strings.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("sentinel: request: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("sentinel: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("sentinel: unexpected status %d: %s", resp.StatusCode, truncate(raw, 300))
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	ch, err := ParseChallenge(raw)
	if err != nil {
		return nil, err
	}

	tokens := &Tokens{
		Requirements: requirements,
		Sentinel:     ch.Token,
		DeviceID:     c.Cfg.DeviceID,
		Flow:         flow,
	}
	if ch.ProofOfWork.Required {
		tokens.Proof = pc.SolveProofOfWork(ch.ProofOfWork.Seed, ch.ProofOfWork.Difficulty)
	}
	if ch.Turnstile.Required {
		t, err := turnstile.SolveDX(requirements, ch.Turnstile.DX)
		if err != nil {
			return nil, fmt.Errorf("sentinel: solve turnstile: %w", err)
		}
		tokens.Turnstile = t
	}
	if ch.SO.Required && !c.Cfg.SkipSO {
		soToken, err := c.solveSO(ctx, requirements, ch)
		if err == nil {
			tokens.SO = soToken
		}
		// so 解不出来时**不阻断流程**:抓包显示 password_verify 这类步骤
		// 本来就不带 so 头,服务端是能接受的。
	}
	// so 段的错误被吞掉,但 ctx 取消不能被吞:取消要提前返回。
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return tokens, nil
}

// proofConfig 构造本次 sentinel 用的 25 字段上下文。
//
// auth 域专用:SessionID 固定进 [14],SearchKeys 进 [15],NullBuildID 让 [6]
// 置 null,PageOpenedSeconds 是页面加载至今的真实秒数(进 [13])。
//
// 指纹维度(屏幕尺寸/并发数/语言)在**这里**才从活的全局 browser 画像取,
// 而不是构造 client 时定格:turnstile/so 的 window mock 读的是活的画像,
// 指纹必须跟它指向同一个浏览器。调用方显式给的值优先,没给的(0 / 空串)才回落到画像。
func (c *Client) proofConfig(pageOpen time.Time) *prooftoken.Config {
	fp := browserfp.Get()
	if fp == nil {
		ensureBrowserProfile()
		fp = browserfp.Get()
	}
	opened := time.Since(pageOpen).Seconds()
	if opened < 0 {
		opened = 0
	}

	screenWidth := c.Cfg.ScreenWidth
	if screenWidth == 0 {
		screenWidth = fp.ScreenWidth
	}
	screenHeight := c.Cfg.ScreenHeight
	if screenHeight == 0 {
		screenHeight = fp.ScreenHeight
	}
	hardwareConcurrency := c.Cfg.HardwareConcurrency
	if hardwareConcurrency == 0 {
		hardwareConcurrency = fp.HardwareConcurrency
	}
	language := c.Cfg.Language
	if language == "" {
		language = fp.Language
	}
	languages := c.Cfg.Languages
	if languages == "" {
		languages = browserfp.LanguageJoin(language)
	}

	return &prooftoken.Config{
		DeviceID:            c.Cfg.DeviceID,
		SessionID:           c.SessionID,
		UserAgent:           c.Cfg.UserAgent,
		Language:            language,
		Languages:           languages,
		Timezone:            c.Cfg.Timezone,
		ScreenWidth:         screenWidth,
		ScreenHeight:        screenHeight,
		HardwareConcurrency: hardwareConcurrency,
		SentinelSV:          c.Cfg.SentinelSV,
		NullBuildID:         c.Cfg.NullBuildID,
		SearchKeys:          authPageSearchKeys,
		PageOpenedSeconds:   opened,
	}
}

// reqHeaders 是 sentinel/req 的请求头。
// content-type 必须是 text/plain;charset=UTF-8,不是 application/json。
func (c *Client) reqHeaders() httpclient.AuroraHeaders {
	h := httpclient.AuroraHeaders{
		"accept":             "*/*",
		"content-type":       "text/plain;charset=UTF-8",
		"origin":             "https://sentinel.openai.com",
		"referer":            c.FrameURL,
		"user-agent":         c.Cfg.UserAgent,
		"sec-ch-ua-mobile":   "?0",
		"sec-ch-ua-platform": "Windows",
	}
	// 抓包 §2.3 里有 sec-ch-ua 头,不发就是一处指纹缺口。
	// UA 里取不到 Chrome 版本时干脆不发这个键(见 secCHUA)。
	if v := secCHUA(c.Cfg.UserAgent); v != "" {
		h["sec-ch-ua"] = v
	}
	return h
}

// chromeVersionRe 从 UA 里取 Chrome 的主版本号。
var chromeVersionRe = regexp.MustCompile(`Chrome/(\d+)`)

// secCHUA 从 UA 里取出 Chrome 主版本,拼出 sec-ch-ua 头。
//
// 格式照抓包 §2.3:"Chromium";v="146", "Not-A.Brand";v="24", "Google Chrome";v="146"。
// 油醋品牌(Not-A.Brand)那一项固定用 24(抓包里的值)—— 真实 Chrome 每次会话会随机它,
// 但固定一个值本身不构成指纹不一致。UA 里取不到 Chrome 版本就返回空串(干脆不发这个头)。
func secCHUA(userAgent string) string {
	m := chromeVersionRe.FindStringSubmatch(userAgent)
	if m == nil {
		return ""
	}
	version := m[1]
	return `"Chromium";v="` + version + `", "Not-A.Brand";v="24", "Google Chrome";v="` + version + `"`
}

// soSnapshotResult 是 snapshot 的返回值。
type soSnapshotResult struct {
	value string
	err   error
}

// solveSO 跑 collector + snapshot,产出 so 值。
//
// collector 在 so 包内部跑(可能长达 60s),这里用 SOBudget 兜底:
// 超预算就放弃 so 段,让调用方继续走不带 so 头的流程。被放弃的 goroutine
// 只写自己的 session,不会挡住调用方。
func (c *Client) solveSO(ctx context.Context, requirements string, ch *Challenge) (string, error) {
	budget := c.Cfg.SOBudget
	deadline := time.Now().Add(budget)

	session := so.NewSession(requirements, ch.SO.CollectorDX)
	done := session.Start()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-done:
	case <-ctx.Done():
		return "", ctx.Err()
	case <-timer.C:
		return "", fmt.Errorf("sentinel: so collector exceeded budget %v", budget)
	}

	// snapshot 与 collector 共用同一 VM 寄存器,必须等 collector 跑完。
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return "", fmt.Errorf("sentinel: so snapshot exceeded budget %v", budget)
	}
	snapCh := make(chan soSnapshotResult, 1)
	go func() {
		v, err := session.Snapshot(ch.SO.SnapshotDX)
		snapCh <- soSnapshotResult{value: v, err: err}
	}()
	snapTimer := time.NewTimer(remaining)
	defer snapTimer.Stop()
	select {
	case r := <-snapCh:
		return r.value, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	case <-snapTimer.C:
		return "", fmt.Errorf("sentinel: so snapshot exceeded budget %v", budget)
	}
}

// ensureBrowserProfile 保证 browserfp.Get() 非 nil。
//
// 用 browserfp.EnsureInit():它只在画像还没初始化时补一次,
// **不会换掉已有的画像** ——
// browserfp.Init() 每次调用都重新随机生成,已经初始化过再调一次
// 会让指纹与 turnstile/so 的 window mock 描述两个不同的浏览器。
func ensureBrowserProfile() {
	browserfp.EnsureInit()
}

// truncate 截断长字符串,用于错误信息。
func truncate(b []byte, n int) string {
	if len(b) <= n {
		return string(b)
	}
	return string(b[:n]) + "..."
}
