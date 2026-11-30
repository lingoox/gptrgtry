// Command regtest 是纯协议注册/登录的测试 CLI。
//
// 用法示例:
//
//	regtest -register -email user@hotmail.com -proxy http://127.0.0.1:7890 -code 123456
//	regtest -register -email user@hotmail.com -mail-file outlook.txt -mail-index 2
//	regtest -login -email user@hotmail.com -password 'Tg7#xQm2vLp9!Rk4'
//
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
)

// options 是 CLI 的全部输入。
type options struct {
	doRegister bool
	doLogin    bool
	email      string
	password   string
	proxy      string
	code       string
	mailFile   string
	mailIndex  int
	name       string
	birthdate  string
	skipSO     bool
	asJSON     bool
}

// validate 校验参数组合。
func (o options) validate() error {
	if strings.TrimSpace(o.email) == "" {
		return errors.New("-email is required")
	}
	if o.doLogin && o.doRegister {
		return errors.New("-login and -register are mutually exclusive")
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
	return actionRegister
}

func main() {
	opts, err := parseFlags(os.Args[1:], os.Stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			// 用法已经由 flag 打印过了,按 flag 的惯例以 2 退出。
			os.Exit(2)
		}
		fatal(err.Error())
	}
	if err := opts.validate(); err != nil {
		fatal(err.Error())
	}
	if err := run(*opts); err != nil {
		fatal(err.Error())
	}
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
	return &o, nil
}

// run 按参数跑一次注册或登录,并把 token 打到标准输出。
func run(o options) error {
	// 流程开始时间:取码时用它过滤掉本次运行之前收到的旧验证码。
	start := time.Now()

	provider, mailParams, filePassword, err := buildProvider(o.mailFile, o.mailIndex)
	if err != nil {
		return err
	}

	// 密码优先用命令行给的,没给就用邮箱清单里那一行的密码。
	password := o.password
	if password == "" {
		password = filePassword
	}

	cfg := register.Config{
		Email:     o.email,
		Password:  password,
		Proxy:     o.proxy,
		Name:      o.name,
		Birthdate: o.birthdate,
		SkipSO:    o.skipSO,
	}

	if o.resolveAction() == actionLogin {
		if password == "" {
			return errors.New("login needs a password: pass -password or -mail-file")
		}
		st, err := register.Login(cfg)
		if err != nil {
			return fmt.Errorf("login failed: %w", err)
		}
		fmt.Printf("[1/1] stage=%s, login done\n", st.Stage())
		return printTokens(st.Tokens(), o.asJSON)
	}

	st, err := register.Start(cfg)
	if err != nil {
		return fmt.Errorf("start failed: %w", err)
	}
	fmt.Printf("[1/2] stage=%s, waiting for OTP…\n", st.Stage())

	otp := o.code
	if otp == "" {
		if provider == nil {
			return errors.New("no OTP provided: pass -code or -mail-file")
		}
		if mailParams.Email != "" && !strings.EqualFold(mailParams.Email, o.email) {
			fmt.Fprintf(os.Stderr, "warning: mail file entry %s differs from -email %s\n", mailParams.Email, o.email)
		}
		// 只认本次运行开始之后收到的邮件,免得捡到上一次的旧验证码。
		mailParams.Since = start
		otp, err = provider.WaitOTP(context.Background(), mailParams)
		if err != nil {
			return fmt.Errorf("wait otp failed: %w", err)
		}
	}
	fmt.Printf("[2/2] otp=%s\n", otp)

	st, err = st.SubmitOTP(otp)
	if err != nil {
		return fmt.Errorf("submit otp failed: %w", err)
	}
	return printTokens(st.Tokens(), o.asJSON)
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
// 清单每行的格式是 email----password----client_id----refresh_token。
// 第三个返回值是该行的密码,供命令行没给 -password 时补上;
// 密码不会被打印,也不会写到磁盘。
func buildProvider(path string, index int) (mailbox.Provider, mailbox.Params, string, error) {
	if path == "" {
		return nil, mailbox.Params{}, "", nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, mailbox.Params{}, "", fmt.Errorf("read mail file: %w", err)
	}
	var lines []string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimSpace(l))
		}
	}
	if index < 0 || index >= len(lines) {
		return nil, mailbox.Params{}, "", fmt.Errorf("mail index %d out of range (%d lines)", index, len(lines))
	}
	parts := strings.Split(lines[index], "----")
	if len(parts) < 4 {
		return nil, mailbox.Params{}, "", fmt.Errorf("mail file line %d is not email----password----client_id----refresh_token", index)
	}
	params := mailbox.Params{
		Email:        parts[0],
		ClientID:     parts[2],
		RefreshToken: parts[3],
	}
	return mailbox.NewMicrosoft(mailbox.DefaultBaseURL), params, parts[1], nil
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "error:", msg)
	os.Exit(1)
}
