// Command regtest 是纯协议注册/登录的测试 CLI。
//
// 用法示例:
//
//	regtest -register -email user@hotmail.com -proxy http://127.0.0.1:7890 -code 123456
//	regtest -register -email user@hotmail.com -mail-file outlook.txt -mail-index 2
//	regtest -login -email user@hotmail.com -password 'openai-account-password'
//	regtest -login -email user@hotmail.com -mail-file outlook.txt
//
// 登录给了 -password 走密码登录,不给就走邮箱验证码登录(passwordless)。
// 凭据只从命令行、邮箱清单或环境变量来;本工具不写任何凭据到磁盘。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"gptrgtry/internal/auth"
	"gptrgtry/internal/mailbox"
	"gptrgtry/internal/register"
)

// action 是本次运行要做的事。
type action int

const (
	// actionRegister 是注册(默认动作)。
	actionRegister action = iota
	// actionLogin 是密码登录。
	actionLogin
	// actionRefresh 是用 refresh_token 换新 token(不发码、不重新登录)。
	actionRefresh
)

// 注册/登录入口的包级间接层。
//
// run() 必须按动作分别走 register.Start 与 register.Login(计划修订 A1),
// 这两个间接层让测试能替换成假实现,断言 run() 到底调用了哪一个 ——
// 只测 resolveAction() 是测不出「又把登录写成注册」这种回归的。
var (
	registerStart         = register.Start
	registerLogin         = register.Login
	registerLoginWithCode = register.LoginWithCode
)

// options 是 CLI 的全部输入。
type options struct {
	doRegister bool
	doLogin    bool
	email      string
	password   string
	// totpSecret 是账号绑定的身份验证器密钥(Base32),账号开了 MFA 时必需。
	totpSecret string
	// refreshToken 非空时走 refresh 授权:用它换一组新 token。
	refreshToken string
	proxy        string
	code         string
	mailFile     string
	mailIndex    int
	// mailIndexSet 记录 -mail-index 是否被显式给过。
	mailIndexSet bool
	name         string
	birthdate    string
	skipSO       bool
	asJSON       bool
}

// validate 校验参数组合。
func (o options) validate() error {
	// refresh 动作不需要邮箱:它只拿 refresh_token 去换 token。
	if strings.TrimSpace(o.email) == "" && o.refreshToken == "" {
		return errors.New("-email is required")
	}
	if o.doLogin && o.doRegister {
		return errors.New("-login and -register are mutually exclusive")
	}
	if o.refreshToken != "" && (o.doLogin || o.doRegister) {
		return errors.New("-refresh-token and -login/-register are mutually exclusive")
	}
	if o.mailIndexSet && o.mailFile == "" {
		return errors.New("-mail-index requires -mail-file")
	}
	return nil
}

// resolveAction 决定本次运行是注册还是登录:两个 flag 都不给时默认注册。
//
// 互斥性由 validate 负责检查,这里只做选择。
func (o options) resolveAction() action {
	if o.doLogin {
		return actionLogin
	}
	if o.refreshToken != "" {
		return actionRefresh
	}
	return actionRegister
}

// loginMode 是登录走哪条路。
type loginMode int

const (
	// loginModePassword 用账号密码登录。
	loginModePassword loginMode = iota
	// loginModePasswordless 用邮箱验证码登录。
	loginModePasswordless
)

// resolveLoginMode 决定登录方式:命令行给了账号密码就用密码,没给就用邮箱验证码。
//
// 注意:邮箱清单里那一行的第 2 段是**邮箱本身**的密码,不是 OpenAI 账号密码,
// 永远不能拿来当账号密码用(上游 mailclient 取码只需要邮箱 + client_id + refresh_token)。
func (o options) resolveLoginMode() loginMode {
	if o.password != "" {
		return loginModePassword
	}
	return loginModePasswordless
}

func main() {
	os.Exit(exitCode(os.Args[1:], os.Stderr))
}

// exitCode 是 main 的可测版本:返回进程退出码,而不是直接 os.Exit。
func exitCode(args []string, stderr io.Writer) int {
	opts, err := parseFlags(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			// 用法已经由 flag 打印过了,按 flag 的惯例以 2 退出。
			return 2
		}
		// flag 已经把错误信息和使用方法写进 stderr 了,不要再打一遍。
		return 1
	}
	if err := opts.validate(); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	if err := run(*opts); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

// parseFlags 解析命令行参数。
//
// 用 ContinueOnError 而不是默认的 ExitOnError:一是 -h 的退出码可控(2),
// 二是测试里可以直接调用而不会把测试进程带走。
func parseFlags(args []string, out io.Writer) (*options, error) {
	fs := flag.NewFlagSet("regtest", flag.ContinueOnError)
	fs.SetOutput(out)

	var o options
	fs.BoolVar(&o.doRegister, "register", false, "注册(默认动作)")
	fs.BoolVar(&o.doLogin, "login", false, "登录")
	fs.StringVar(&o.email, "email", "", "邮箱")
	fs.StringVar(&o.password, "password", "", "密码")
	fs.StringVar(&o.refreshToken, "refresh-token", os.Getenv("OPENAI_REFRESH_TOKEN"), "现有的 refresh_token;给了就换新 token(不重新登录)")
	fs.StringVar(&o.totpSecret, "totp-secret", os.Getenv("OPENAI_TOTP_SECRET"), "账号绑定的身份验证器密钥(Base32);账号开了 MFA 时必需")
	fs.StringVar(&o.proxy, "proxy", os.Getenv("OPENAI_PROXY"), "HTTP 代理")
	fs.StringVar(&o.code, "code", "", "手动注入的 6 位邮箱验证码")
	fs.StringVar(&o.mailFile, "mail-file", "", "outlook.txt 格式的邮箱清单")
	fs.IntVar(&o.mailIndex, "mail-index", 0, "清单里的第几行(0 基)")
	fs.StringVar(&o.name, "name", "Test User", "建号名字")
	fs.StringVar(&o.birthdate, "birthdate", "1996-11-30", "建号出生日期 YYYY-MM-DD")
	fs.BoolVar(&o.skipSO, "skip-so", false, "不发 openai-sentinel-so-token 头")
	fs.BoolVar(&o.asJSON, "json", false, "以 JSON 输出 token")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "mail-index" {
			o.mailIndexSet = true
		}
	})
	return &o, nil
}

// run 按参数跑一次注册或登录,并把 token 打到标准输出。
func run(o options) error {
	// 流程开始时间:取码时用它过滤掉本次运行之前收到的旧验证码。
	start := time.Now()

	provider, mailParams, err := buildProvider(o.mailFile, o.mailIndex)
	if err != nil {
		return err
	}

	// 要用邮箱清单取码时,清单里那一行的邮箱必须就是 -email 那个,
	// 否则验证码永远等不到(而且报错会推迟到很后面,很难看出是哪里配错了)。
	if o.code == "" && provider != nil && mailParams.Email != "" && !strings.EqualFold(mailParams.Email, o.email) {
		return fmt.Errorf("mail file entry %s does not match -email %s", mailParams.Email, o.email)
	}

	// 账号密码只认 -password:邮箱清单第 2 段是邮箱自己的密码,不是账号密码。
	cfg := register.Config{
		Email:      o.email,
		Password:   o.password,
		TOTPSecret: o.totpSecret,
		Proxy:      o.proxy,
		Name:       o.name,
		Birthdate:  o.birthdate,
		SkipSO:     o.skipSO,
	}

	if o.resolveAction() == actionRefresh {
		return refreshTokens(o)
	}

	if o.resolveAction() == actionLogin {
		if o.resolveLoginMode() == loginModePassword {
			st, err := registerLogin(cfg)
			if err != nil {
				// 服务端把这次登录导向了验证码登录:自动改走 passwordless 路径。
				// 用户给不给 -password 是一回事,服务端给哪条路是另一回事 —— 别让
				// 用户对着「use passwordless login」这句话猜命令行该怎么改。
				if errors.Is(err, register.ErrPasswordlessLogin) {
					// Login 把**那条已经走完前奏的会话**一起带回来了(state 非 nil):
					// 必须在这条会话上继续,不能再另起一条 authorize/continue ——
					// 服务端会对同一个邮箱发两次码,而这个出口 IP 被限流
					// (抓包 §7.7/§9.6)。
					if st != nil {
						fmt.Fprintln(os.Stderr, "notice: the server routed this login to the email-code flow; continuing on the same session")
						return continueOnSession(o, st, provider, mailParams, start)
					}
					// state 为 nil 只可能出现在测试替身上:退回到从头跑一遍。
					fmt.Fprintln(os.Stderr, "notice: the server routed this login to the email-code flow; switching to the passwordless login path")
					return loginWithCode(o, cfg, provider, mailParams, start)
				}
				return fmt.Errorf("login failed: %w", err)
			}
			if st == nil {
				return errors.New("no state returned")
			}
			fmt.Printf("[1/1] stage=%s, login done\n", st.Stage())
			return printTokens(st.Tokens(), o.asJSON)
		}
		return loginWithCode(o, cfg, provider, mailParams, start)
	}

	st, err := registerStart(cfg)
	if err != nil {
		return fmt.Errorf("start failed: %w", err)
	}
	fmt.Printf("[1/2] stage=%s, waiting for OTP…\n", st.Stage())

	otp, err := waitForOTP(o, provider, mailParams, start)
	if err != nil {
		return err
	}
	fmt.Printf("[2/2] otp=%s\n", otp)

	st, err = st.SubmitOTP(otp)
	if err != nil {
		return fmt.Errorf("submit otp failed: %w", err)
	}
	return printTokens(st.Tokens(), o.asJSON)
}

// loginWithCode 走「邮箱验证码登录」:先让服务端发码,再等邮箱里的码,校验后换 token。
//
// 密码登录被服务端导向验证码登录时也会落到这里(见 run 里的 ErrPasswordlessLogin 分支)。
func loginWithCode(o options, cfg register.Config, provider mailbox.Provider, mailParams mailbox.Params, start time.Time) error {
	st, err := registerLoginWithCode(cfg)
	if err != nil {
		return fmt.Errorf("login failed: %w", err)
	}
	if st == nil {
		return errors.New("no state returned")
	}
	return finishWithOTP(o, st, provider, mailParams, start)
}

// continueOnSession 在**已有会话**上继续走验证码登录:发码 → 等码 → 校验 → 换 token。
//
// st 是 register.Login 在 ErrPasswordlessLogin 分支上带回来的那条会话;
// 这里只在这条会话上发码,不再重新 authorize —— 服务端会对同一个邮箱发两次码。
func continueOnSession(o options, st *register.State, provider mailbox.Provider, mailParams mailbox.Params, start time.Time) error {
	st, err := register.ContinuePasswordless(st)
	if err != nil {
		return fmt.Errorf("continue passwordless failed: %w", err)
	}
	if st == nil {
		return errors.New("no state returned")
	}
	return finishWithOTP(o, st, provider, mailParams, start)
}

// finishWithOTP 等邮箱里的验证码,提交后换 token。
func finishWithOTP(o options, st *register.State, provider mailbox.Provider, mailParams mailbox.Params, start time.Time) error {
	for _, w := range st.Warnings() {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}
	fmt.Printf("[1/2] stage=%s, waiting for OTP…\n", st.Stage())

	otp, err := waitForOTP(o, provider, mailParams, start)
	if err != nil {
		return err
	}
	fmt.Printf("[2/2] otp=%s\n", otp)

	st, err = st.SubmitOTP(otp)
	if err != nil {
		return fmt.Errorf("submit otp failed: %w", err)
	}
	return printTokens(st.Tokens(), o.asJSON)
}

// waitForOTP 拿验证码:命令行给了 -code 就用它,否则用邮箱清单等邮件。
func waitForOTP(o options, provider mailbox.Provider, params mailbox.Params, start time.Time) (string, error) {
	if o.code != "" {
		return o.code, nil
	}
	if provider == nil {
		return "", errors.New("no OTP provided: pass -code or -mail-file")
	}
	// 只认本次运行开始之后收到的邮件,免得捡到上一次的旧验证码。
	params.Since = start
	otp, err := provider.WaitOTP(context.Background(), params)
	if err != nil {
		return "", fmt.Errorf("wait otp failed: %w", err)
	}
	return otp, nil
}

// refreshTokens 用 refresh_token 换一组新 token。
//
// 服务端会轮换 refresh_token:旧的立即失效,所以新值必须覆盖旧值。
// 账号被停用时返回 403 account_deactivated;
// refresh_token 被吊销时返回 400 refresh_token_invalidated
// —— 两者都会在错误里原样出现,不能混为一谈。
func refreshTokens(o options) error {
	client, err := auth.NewClient(auth.Config{
		Proxy:     o.proxy,
		UserAgent: auth.Chrome146UserAgent,
	})
	if err != nil {
		return fmt.Errorf("new client: %w", err)
	}
	resp, err := client.Refresh(o.refreshToken)
	if err != nil {
		return fmt.Errorf("refresh failed: %w", err)
	}
	if o.asJSON {
		out, err := json.MarshalIndent(resp, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal tokens: %w", err)
		}
		fmt.Println(string(out))
		return nil
	}
	fmt.Printf("access_token : %s\n", resp.AccessToken)
	fmt.Printf("refresh_token: %s\n", resp.RefreshToken)
	fmt.Printf("id_token     : %s\n", resp.IDToken)
	if resp.EarliestRefreshAt > 0 {
		fmt.Printf("earliest_refresh_at: %d\n", resp.EarliestRefreshAt)
	}
	return nil
}

// printTokens 把 token 打到标准输出;-json 时输出 JSON。
func printTokens(tok *auth.TokenResponse, asJSON bool) error {
	if tok == nil {
		return errors.New("no tokens returned")
	}
	if asJSON {
		out, err := json.MarshalIndent(tok, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal tokens: %w", err)
		}
		fmt.Println(string(out))
		return nil
	}
	fmt.Printf("access_token : %s\n", tok.AccessToken)
	fmt.Printf("refresh_token: %s\n", tok.RefreshToken)
	fmt.Printf("id_token     : %s\n", tok.IDToken)
	return nil
}

// buildProvider 按 -mail-file / -mail-index 构造取码 provider。
//
// 清单每行的格式固定是四段:email----password----client_id----refresh_token。
// 段数不对就报错 —— 多一段会让 client_id/refresh_token 错位,而这种错
// 只有打到线上服务时才看得出来。
//
// 第 2 段是**邮箱本身**的密码,不是 OpenAI 账号密码:取码走 Graph / IMAP 的
// OAuth,压根用不到它(上游 mailclient 也只取 f[0]/f[2]/f[3]),所以这里
// 把它丢掉,不返回、更不会拿它当账号密码。
func buildProvider(path string, index int) (mailbox.Provider, mailbox.Params, error) {
	if path == "" {
		return nil, mailbox.Params{}, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, mailbox.Params{}, fmt.Errorf("read mail file: %w", err)
	}
	var lines []string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	if index < 0 || index >= len(lines) {
		return nil, mailbox.Params{}, fmt.Errorf("mail index %d out of range (%d lines)", index, len(lines))
	}
	parts := strings.Split(lines[index], "----")
	if len(parts) != 4 {
		return nil, mailbox.Params{}, fmt.Errorf(
			"mail file line %d has %d fields, want 4 (email----password----client_id----refresh_token)",
			index, len(parts))
	}
	params := mailbox.Params{
		Email:        parts[0],
		ClientID:     parts[2],
		RefreshToken: parts[3],
	}
	return mailbox.NewMicrosoft(mailbox.DefaultBaseURL), params, nil
}
