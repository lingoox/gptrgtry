// Command regtest 是纯协议注册/登录的测试 CLI。
//
// 用法示例:
//
//	regtest -register -email user@hotmail.com -proxy http://127.0.0.1:7890 -code 123456
//	regtest -register -email user@hotmail.com -mail-file outlook.txt -mail-index 7
//	regtest -register -email user@hotmail.com -password "$OPENAI_PASSWORD" -mail-file outlook.txt
//	regtest -login -email user@hotmail.com -password "$OPENAI_PASSWORD"
//	regtest -login -email user@hotmail.com -mail-file outlook.txt
//
// 生图是纯协议跑一次(不需要邮箱):
//
//	regtest -image -device-id "$DEVICE_ID" -refresh-token "$REFRESH_TOKEN" -fingerprint-id 1 -out ./out
//
// 换 token 用 refresh,不用重新登录 —— 重新登录会吊销该账号其它会话的 token。
//
// 登录给了 -password 走密码登录,不给就走邮箱验证码登录(passwordless)。
//
// 注册给了 -password 时流程有**两段**:先注册,再设密码 —— 每段各发一次
// 邮箱验证码,所以要等两次邮件(浏览器注册带密码时也是两封)。
// 一段流程要用好几次验证码时,-code 可以给多个(逗号分隔,按轮次消费)。
//
// 代理:给了 -proxy-file / -proxy-api 就从代理池里取一条**出口 IP 没用过**的
// 代理(每个账号一个出口 IP,这是 OpenAI 出口风控的要求,见 docs/proxy-pool.md)。
// 给了 -proxy-sticky 则是走「身份决定出口」的粘性网关(resin 这类):
// 同一个账号固定一个身份,也就固定一个出口。
// -list-proxies 只打印池子与出口 IP,不跑账号 —— 换代理时先用它验收。
//
// 凭据只从命令行、邮箱清单或环境变量来;**token / 口令不落盘**。
//
// ⚠️ 但**账号邮箱会落盘**:注册时给了 -manifest,清单里每行是
// 「邮箱 + 这次注册真正用的设备 id」(不含 token)。
// 清单文件权限 0600,文件名建议用 accounts*.jsonl(.gitignore 已覆盖同款约定),
// **别提交** —— 里面有账号邮箱。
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
	"gptrgtry/internal/proxy"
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
	// actionSetPassword 是给已有账号设/改密码(发一次邮箱验证码)。
	actionSetPassword
	// actionImage 是纯协议生图(跑一次)。
	actionImage
)

// defaultProxyStateFile 是出口 IP 使用记录文件的默认位置。
//
// 为什么默认开着:代理池文件是循环使用的,而「一个账号一个出口 IP」
// 这条约束必须跨进程成立 —— 否则每跑一次 CLI 都从池子第一条开始,
// 所有账号都挤在同一个出口 IP 上,批量回溯停用(实测存活 2 分钟 ~ 6 小时)
// 是必然结果。
//
// 文件里只有出口 IP,没有账号、没有密码、没有 token。
const defaultProxyStateFile = ".proxy-used-ips.txt"

// defaultMailIndex 是 -mail-index 的默认值。
//
// 为什么不是 0:号池里 index < 7 的号已经不用了(前 6 个要么失败过、
// 要么被停用)。默认值指向一个已弃用的号,是个等着踩的坑 ——
// 所以默认从 7 起,跟「只用 index ≥ 7 的邮箱」这条约定对齐。
const defaultMailIndex = 7

// maxMailFileSize 是邮箱清单文件的大小上限(8MB)。
const maxMailFileSize = 8 << 20

// stringList 是可以重复出现的字符串 flag。
type stringList []string

// String 实现 flag.Value。
func (s *stringList) String() string { return strings.Join(*s, ", ") }

// Set 实现 flag.Value:每次调用追加一项。
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// codeQueue 是 -code 给的验证码队列。
//
// 一段流程可能要用好几次验证码(带密码的注册是两段,各发一次码),
// 而验证码是一次性的:同一个码提交两次会拿到 409 invalid_state。
// 所以 -code 支持逗号分隔的多个码,按轮次消费。
type codeQueue struct {
	codes []string
}

// newCodeQueue 解析 -code 的值。
func newCodeQueue(s string) *codeQueue {
	q := &codeQueue{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			q.codes = append(q.codes, part)
		}
	}
	return q
}

// next 取下一个码,取不到返回空串。
func (q *codeQueue) next() string {
	if q == nil || len(q.codes) == 0 {
		return ""
	}
	code := q.codes[0]
	q.codes = q.codes[1:]
	return code
}

// 注册/登录入口的包级间接层。
//
// run() 必须按动作分别走 register.Start 与 register.Login(计划修订 A1),
// 这两个间接层让测试能替换成假实现,断言 run() 到底调用了哪一个 ——
// 只测 resolveAction() 是测不出「又把登录写成注册」这种回归的。
var (
	registerStart         = register.Start
	registerLogin         = register.Login
	registerLoginWithCode = register.LoginWithCode
	// registerStartPasswordSet 是「设/改密码」流程的入口(可被测试替换)。
	registerStartPasswordSet = register.StartPasswordSet
)

// options 是 CLI 的全部输入。
type options struct {
	doRegister bool
	doLogin    bool
	// doSetPassword 为 true 时走「设/改密码」流程。
	doSetPassword bool
	email         string
	password      string
	// totpSecret 是账号绑定的身份验证器密钥(Base32),账号开了 MFA 时必需。
	totpSecret string
	// refreshToken 非空时走 refresh 授权:用它换一组新 token。
	refreshToken string
	// watchMinutes 大于 0 时不退出,按这个间隔轮询 refresh
	// 做存活巡检(直到账号被停用为止)。
	watchMinutes int
	proxy        string
	// 代理池相关(见 internal/proxy)。
	//
	// proxyFile 是代理池文件,每行一个代理;
	// proxyAPI 是代理池 API 地址(通用 JSON/文本格式,resin 这类服务用配置项适配);
	// 两者都给时报错 —— 一个池子一个来源,免得用哪条代理全靠猜。
	proxyFile string
	proxyAPI  string
	// proxyAPIToken 是 API 鉴权 token。
	proxyAPIToken string
	// proxyAPIHeaders 是 API 的额外请求头("K: V",可以给多次)。
	proxyAPIHeaders stringList
	// proxyAPIPath 是 JSON 里代理数组的点分路径(如 data.list)。
	proxyAPIPath string
	// proxyAPIFields 是 JSON 对象里字段的名字(host,port,user,pass)。
	proxyAPIFields string
	// proxyAPITemplate 是拼代理 URL 的模板(如 http://{user}:{pass}@{host}:{port})。
	proxyAPITemplate string
	// proxyAPIFormat 是 "json"(默认)或 "text"。
	proxyAPIFormat string
	// proxyUser / proxyPass 是给池里所有条目套的账号密码。
	proxyUser string
	proxyPass string
	// proxyCheck 为 true 时取用前先探活并按出口 IP 去重。
	proxyCheck bool
	// proxyProbe 是探活用的回显地址(逗号分隔)。
	proxyProbe string
	// proxyState 是出口 IP 使用记录文件。
	proxyState string
	// proxySticky 是粘性会话网关的地址(resin 这类)。
	//
	// 与代理池的区别:代理池是「一堆代理,轮着取」,
	// 粘性网关是「一个入口,出口由身份决定」——
	// 同一个身份一直落在同一个出口,换个身份就换出口。
	proxySticky string
	// proxyIdentity 是粘性身份模板(占位符 {account} {platform} {email})。
	proxyIdentity string
	// proxyPlatform 是粘性网关的 Platform(resin 用)。
	proxyPlatform string
	// proxyAccount 是粘性身份,留空则按邮箱派生。
	proxyAccount string
	// proxyToken 是粘性网关的口令(代理密码)。
	proxyToken string
	// configPath 是配置文件路径(留空表示没用配置文件)。
	configPath string
	// listProxies 为 true 时只打印代理池与出口 IP,不跑账号。
	listProxies bool
	// mailProxy 是取验证码时用的代理,空表示直连。
	//
	// 默认直连:取码走第三方邮件服务,它的出口跟 OpenAI 的风控无关,
	// 而代理一挂就取不到码,账号也就废了。要统一出口时再显式设。
	mailProxy string
	code      string
	// codes 是 -code 解析出来的验证码队列(按轮次消费)。
	//
	// 用指针是因为 options 到处按值传递,而队列要跨轮次消耗。
	codes     *codeQueue
	mailFile  string
	mailIndex int
	// mailIndexSet 记录 -mail-index 是否被显式给过。
	mailIndexSet bool
	name         string
	birthdate    string
	skipSO       bool
	asJSON       bool

	// manifestPath 是落盘清单的路径(JSONL);留空 = 不落盘。
	//
	// ⚠️ **清单里不放 token** —— 它只有邮箱与设备 id(见 manifest.go)。
	manifestPath string
	// deviceIDSet 记录 -device-id 是不是**命令行显式给了**。
	//
	// ⚠️ 为什么要有这个标志:-device-id 的默认值来自环境变量 OPENAI_DEVICE_ID,
	// 而那个环境变量是给 -image 用的。若注册也读它 ⇒ 批量注册时
	// **所有账号共用一个设备 id** ⇒ 正好违反「每号一个」。
	deviceIDSet bool

	// -image 的参数
	doImage       bool
	imageToken    string
	fingerprintID string
	deviceID      string
	prompt        string
	outDir        string

	// authBaseURL / imgBaseURL 是**只在测试里用**的注入点:
	// 把 auth 域与 chatgpt 域的根指向 httptest 假服务器,
	// 好让 -image 的全链路(换 token → 额度 → 生图 → 落盘)能离线测。
	// 生产路径留空 = 走各自的默认域名。
	authBaseURL string
	imgBaseURL  string
}

// validate 校验参数组合。
func (o options) validate() error {
	// refresh 动作不需要邮箱:它只拿 refresh_token 去换 token。
	// -list-proxies 也不需要:它只看代理池。
	// -image 同样不需要:它要的是 access_token,不是邮箱。
	if strings.TrimSpace(o.email) == "" && o.refreshToken == "" && !o.listProxies && !o.doImage {
		return errors.New("-email is required")
	}
	// -image 只做生图,不建号不登录。
	if o.doImage && (o.doLogin || o.doRegister || o.doSetPassword) {
		return errors.New("-image and -login/-register/-set-password are mutually exclusive")
	}
	if o.doImage && strings.TrimSpace(o.deviceID) == "" {
		return errors.New("-image requires -device-id")
	}
	// 指纹模板是**按账号绑定**的(spec §12.2:模板 id 是账号表的外键),
	// 而 CLI 侧没有「账号 → 模板」的映射,只能由操作者手填。
	// 给个静默的默认值(比如 1)意味着:号注册时用的不是模板 1、
	// 操作者又忘了改 ⇒ 该号带着另一套画像去生图,上游看到「同一账号换了画像」。
	// ⇒ 与 -device-id 同级,必填。
	if o.doImage && strings.TrimSpace(o.fingerprintID) == "" {
		return errors.New("-image requires -fingerprint-id:指纹模板是按账号绑定的,不能默认")
	}
	// 池子的出口是**轮着取**的,跟账号没有任何绑定关系
	// (internal/proxy/state.go 只记出口 IP,不记账号)。
	// 用它发带账号身份的生图请求,上游会看到「同一账号换了出口」——
	// 而「一个账号一个出口 IP」正是本项目最核心的那条假设。
	// 「账号 → 出口」的映射要到 P3 的账号表里才查得到,那时再放开。
	if o.doImage && (o.proxyFile != "" || o.proxyAPI != "") {
		return errors.New("-image 不能用 -proxy-file/-proxy-api:池子的出口不与账号绑定;" +
			"请用 -proxy 指定该号的出口,或用 -proxy-sticky + -proxy-account")
	}
	// 粘性网关的身份可以由邮箱派生,但**空邮箱派生出来的是常量身份**
	// (AccountForEmail("") 对所有账号算出同一个 sha256)
	// ⇒ 所有账号共用一个出口,与「一号一出口」正好相反。
	//
	// ⚠️ 光看「给了 -proxy-account 或 -email」还不够:身份**模板**
	// (internal/proxy/sticky.go 的 renderIdentity)只替换
	// {account} / {platform} / {email} 三个占位符 ——
	// 模板只写 {platform} 时,渲染出来的是常量身份,
	// 给不给 -proxy-account 都没用,检查会被绕过去。
	if o.doImage && o.proxySticky != "" {
		if o.proxyAccount == "" && strings.TrimSpace(o.email) == "" {
			return errors.New("-image 用 -proxy-sticky 时必须给 -proxy-account(或 -email)")
		}
		tmpl := strings.TrimSpace(o.proxyIdentity)
		if tmpl == "" {
			tmpl = "{account}" // proxy 包的默认模板
		}
		if !strings.Contains(tmpl, "{account}") && !strings.Contains(tmpl, "{email}") {
			return errors.New("-image 用 -proxy-sticky 时身份模板必须含 {account} 或 {email}:" +
				"否则渲染出来的是常量身份,所有账号共用一个出口")
		}
		// 模板用了 {email} 却没给邮箱 ⇒ 渲染出来是空串,同样不是一个号一个身份。
		if strings.Contains(tmpl, "{email}") && strings.TrimSpace(o.email) == "" {
			return errors.New("-image 的身份模板用了 {email},但没给 -email")
		}
	}
	if o.doLogin && o.doRegister {
		return errors.New("-login and -register are mutually exclusive")
	}
	if o.refreshToken != "" && (o.doLogin || o.doRegister) {
		return errors.New("-refresh-token and -login/-register are mutually exclusive")
	}
	if o.doSetPassword && (o.doLogin || o.doRegister) {
		return errors.New("-set-password and -login/-register are mutually exclusive")
	}
	if o.doSetPassword && strings.TrimSpace(o.password) == "" {
		return errors.New("-set-password requires -password")
	}
	if o.mailIndexSet && o.mailFile == "" {
		return errors.New("-mail-index requires -mail-file")
	}
	// ⚠️ **清单只在注册动作下有意义** —— 登录时打印的设备 id 是
	// 「本次登录新生成」的那个,不是账号注册时的那个 ⇒ 写进清单会误导。
	if o.manifestPath != "" && o.resolveAction() != actionRegister {
		return errors.New("-manifest only applies to the register action")
	}
	// ⚠️ **-list-proxies 要单独拒** —— 它落到 resolveAction() 的默认分支
	// (actionRegister),但 run() 里它是**最先返回**的分支 ⇒ 清单永远不会被写
	// ⇒ 给了 -manifest 却什么都没发生,正是 L13 要避免的「静默忽略」。
	if o.manifestPath != "" && o.listProxies {
		return errors.New("-manifest does not apply to -list-proxies")
	}
	// 代理池:一个池子一个来源。给了 -proxy 又给池子,到底走哪条代理
	// 全靠猜 —— 这种时候直接报错,让人把话说清楚。
	//
	// (提示:命令行可以用 `-proxy-file=` / `-proxy-api=` / `-proxy-sticky=`
	//  把配置文件里的值清空,好换用别的来源。)
	if o.proxy != "" && (o.proxyFile != "" || o.proxyAPI != "" || o.proxySticky != "") {
		return errors.New("-proxy and -proxy-file/-proxy-api/-proxy-sticky are mutually exclusive " +
			"(要换来源,先用 -proxy-file= / -proxy-api= / -proxy-sticky= 把配置里的值清空)")
	}
	if o.proxyFile != "" && o.proxyAPI != "" {
		return errors.New("-proxy-file and -proxy-api are mutually exclusive")
	}
	if o.proxySticky != "" && (o.proxyFile != "" || o.proxyAPI != "") {
		return errors.New("-proxy-sticky and -proxy-file/-proxy-api are mutually exclusive")
	}
	// -watch 是「拿着 refresh_token 轮询」的巡检模式,没有 refresh_token
	// 就无从谈起。之前它会被静默忽略,然后跑去注册账号 —— 那是在烧号。
	if o.watchMinutes > 0 {
		if o.refreshToken == "" {
			return errors.New("-watch requires -refresh-token")
		}
		if o.doLogin || o.doRegister || o.doSetPassword || o.doImage {
			return errors.New("-watch and -login/-register/-set-password/-image are mutually exclusive")
		}
	}
	return nil
}

// resolveAction 决定本次运行是注册还是登录:两个 flag 都不给时默认注册。
//
// 互斥性由 validate 负责检查,这里只做选择。
func (o options) resolveAction() action {
	// -image 优先于 -refresh-token:命令行同时给了两个时,
	// 用户要的是「拿 token 然后生图」,不是「只换 token」。
	if o.doImage {
		return actionImage
	}
	if o.doLogin {
		return actionLogin
	}
	if o.refreshToken != "" {
		return actionRefresh
	}
	if o.doSetPassword {
		return actionSetPassword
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
	fs.StringVar(&o.configPath, "config", "", "配置文件路径(一行一个开关,格式同命令行;命令行覆盖配置文件)")
	fs.BoolVar(&o.doRegister, "register", false, "注册(默认动作)")
	fs.BoolVar(&o.doLogin, "login", false, "登录")
	fs.BoolVar(&o.doSetPassword, "set-password", false, "给已有账号设/改密码(会发一次邮箱验证码)")
	fs.StringVar(&o.email, "email", "", "邮箱")
	fs.StringVar(&o.password, "password", os.Getenv("OPENAI_PASSWORD"), "密码(注册时给:注册+设密码两段,各发一次邮箱验证码)")
	fs.IntVar(&o.watchMinutes, "watch", 0, "直接轮询 refresh 做存活巡检的间隔(分钟);0 = 只刷一次")
	fs.StringVar(&o.refreshToken, "refresh-token", os.Getenv("OPENAI_REFRESH_TOKEN"), "现有的 refresh_token;给了就换新 token(不重新登录)")
	fs.StringVar(&o.totpSecret, "totp-secret", os.Getenv("OPENAI_TOTP_SECRET"), "账号绑定的身份验证器密钥(Base32);账号开了 MFA 时必需")
	fs.StringVar(&o.proxy, "proxy", os.Getenv("OPENAI_PROXY"), "HTTP 代理")
	fs.StringVar(&o.mailProxy, "mail-proxy", os.Getenv("OPENAI_MAIL_PROXY"), "取验证码用的 HTTP 代理(默认直连)")
	fs.StringVar(&o.proxyFile, "proxy-file", os.Getenv("OPENAI_PROXY_FILE"), "代理池文件(每行一个代理)")
	fs.StringVar(&o.proxyAPI, "proxy-api", os.Getenv("OPENAI_PROXY_API"), "代理池 API 地址(通用 JSON/文本格式)")
	fs.StringVar(&o.proxyAPIToken, "proxy-api-token", os.Getenv("OPENAI_PROXY_API_TOKEN"), "代理池 API 的鉴权 token")
	fs.Var(&o.proxyAPIHeaders, "proxy-api-header", "代理池 API 的额外请求头 \"K: V\"(可重复)")
	fs.StringVar(&o.proxyAPIPath, "proxy-api-path", "", "代理池 API 的 JSON 里代理数组的点分路径(如 data.list)")
	fs.StringVar(&o.proxyAPIFields, "proxy-api-fields", "", "代理池 API 的字段名: host,port,user,pass")
	fs.StringVar(&o.proxyAPITemplate, "proxy-api-template", "", "代理池 API 的代理 URL 模板(如 http://{user}:{pass}@{host}:{port})")
	fs.StringVar(&o.proxyAPIFormat, "proxy-api-format", "json", "代理池 API 的响应格式: json | text")
	fs.StringVar(&o.proxyUser, "proxy-user", os.Getenv("OPENAI_PROXY_USER"), "给代理池里所有条目套的账号")
	fs.StringVar(&o.proxyPass, "proxy-pass", os.Getenv("OPENAI_PROXY_PASS"), "给代理池里所有条目套的密码")
	fs.BoolVar(&o.proxyCheck, "proxy-check", true, "取用代理前探活,并保证一个账号一个出口 IP")
	fs.StringVar(&o.proxyProbe, "proxy-probe", "", "探活用的回显地址(逗号分隔;留空用内置的)")
	fs.StringVar(&o.proxyState, "proxy-state", defaultProxyStateFile, "出口 IP 使用记录文件(记下哪些出口已经跑过号)")
	fs.StringVar(&o.proxySticky, "proxy-sticky", os.Getenv("OPENAI_PROXY_STICKY"), "粘性会话网关地址(resin 这类):http://host:port 或 socks5://host:port")
	fs.StringVar(&o.proxyIdentity, "proxy-identity", "", "粘性身份模板(占位符 {account} {platform} {email};默认 {account})")
	fs.StringVar(&o.proxyPlatform, "proxy-platform", "", "粘性网关的 Platform(resin 用,如 Default)")
	fs.StringVar(&o.proxyAccount, "proxy-account", "", "粘性身份(留空则按邮箱派生,每个账号一个固定出口)")
	fs.StringVar(&o.proxyToken, "proxy-token", os.Getenv("OPENAI_PROXY_TOKEN"), "粘性网关的口令(代理密码)")
	fs.BoolVar(&o.listProxies, "list-proxies", false, "只打印代理池与出口 IP,不跑账号")
	fs.StringVar(&o.code, "code", "", "手动注入的 6 位邮箱验证码(多个用逗号分隔,按轮次消费)")
	fs.StringVar(&o.mailFile, "mail-file", "", "outlook.txt 格式的邮箱清单")
	fs.IntVar(&o.mailIndex, "mail-index", defaultMailIndex, "清单里的第几行(0 基;按约定只用 index≥7 的号)")
	fs.StringVar(&o.name, "name", "Test User", "建号名字")
	fs.StringVar(&o.birthdate, "birthdate", "1996-11-30", "建号出生日期 YYYY-MM-DD")
	fs.BoolVar(&o.skipSO, "skip-so", false, "不发 openai-sentinel-so-token 头")
	fs.BoolVar(&o.asJSON, "json", false, "以 JSON 输出 token")
	fs.BoolVar(&o.doImage, "image", false, "纯协议生图(跑一次);配合 -device-id 与 -refresh-token 或 -image-token")
	fs.StringVar(&o.imageToken, "image-token", os.Getenv("OPENAI_ACCESS_TOKEN"), "生图用的 access_token")
	fs.StringVar(&o.fingerprintID, "fingerprint-id", "", "指纹模板 id(见 internal/browserfp 模板库);-image 时必填(指纹按账号绑定)")
	fs.StringVar(&o.deviceID, "device-id", os.Getenv("OPENAI_DEVICE_ID"), "账号级唯一的设备 id(每号一个,不要复用)")
	fs.StringVar(&o.manifestPath, "manifest", "", "注册结果清单(JSONL,每行一个账号的 email 与 device_id,不含 token);只对 -register 有效,留空不落盘")
	fs.StringVar(&o.prompt, "prompt", "a red apple on a wooden table", "生图提示词")
	fs.StringVar(&o.outDir, "out", "", "图片输出目录;留空只打印信息")

	// 配置文件要先读出来:它的参数要排在命令行参数**前面**,
	// 这样命令行里给的同名开关能覆盖配置文件里的值。
	configPath, rest, err := splitConfigArg(args)
	if err != nil {
		return nil, err
	}
	parseArgs := rest
	if configPath != "" {
		fileArgs, err := configFileArgs(configPath)
		if err != nil {
			return nil, err
		}
		parseArgs = append(fileArgs, rest...)
	}
	if err := fs.Parse(parseArgs); err != nil {
		return nil, err
	}
	o.configPath = configPath
	o.codes = newCodeQueue(o.code)
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "mail-index" {
			o.mailIndexSet = true
		}
		// ⚠️ 只有**命令行/配置文件里显式给了**才算数:
		// -device-id 的默认值来自环境变量 OPENAI_DEVICE_ID,
		// 那个是给 -image 用的,注册不能跟着它走(每号一个)。
		if f.Name == "device-id" {
			o.deviceIDSet = true
		}
	})
	return &o, nil
}

// registerDeviceID 返回**注册动作**要用的设备 id。
//
// ⚠️ 只有命令行显式给了 -device-id 才用它 ——
// 环境变量 OPENAI_DEVICE_ID 是给 -image 用的(那个动作要的就是
// 「这个账号的设备 id」),注册跟着它走会让批量注册的所有账号共用一个。
func registerDeviceID(o options) string {
	if !o.deviceIDSet {
		return ""
	}
	return o.deviceID
}

// run 按参数跑一次注册或登录,并把 token 打到标准输出。
func run(o options) error {
	// 流程开始时间:取码时用它过滤掉本次运行之前收到的旧验证码。
	start := time.Now()

	// -list-proxies 只看代理池,不跑账号 —— 放在所有动作前面。
	//
	// 之前它排在 refresh 后面:只要环境变量里有 OPENAI_REFRESH_TOKEN,
	// `-list-proxies` 就会先去跑一次 refresh —— 服务端轮换并作废了旧 token,
	// 而用户只是想去看看代理池。
	if o.listProxies {
		if o.doLogin || o.doRegister || o.doSetPassword || o.doImage || o.refreshToken != "" || o.watchMinutes > 0 {
			fmt.Fprintln(os.Stderr, "notice: -list-proxies 只列代理池,不跑账号;其它动作参数已忽略")
		}
		return listProxyPool(context.Background(), o)
	}

	// -image 动作:纯协议生图。它也要用 refresh token 换 access token,
	// 但**不重新登录**(重新登录会吊销该账号其它会话的 token)。
	//
	// 放在这里(所有账号动作之前):生图不需要邮箱清单、不需要取码、
	// 也不要求「清单邮箱要和 -email 对得上」—— 走到下面那段就会先撞上邮箱检查。
	if o.resolveAction() == actionImage {
		return runImage(context.Background(), o)
	}

	// refresh 动作放在最前面:它只拿 refresh_token 换 token,
	// 既不需要邮箱、也不碰代理池。
	// 之前它排在「清单邮箱要和 -email 对得上」的检查后面,
	// 于是 `regtest -refresh-token RT -mail-file outlook.txt`
	// 会报一个跟 refresh 毫无关系的邮箱不匹配错误。
	if o.resolveAction() == actionRefresh {
		return refreshTokens(o)
	}

	provider, mailParams, err := buildProvider(o.mailFile, o.mailIndex)
	if err != nil {
		return err
	}
	// 取码要不要走代理是独立的开关(-mail-proxy):默认直连。
	if ms, ok := provider.(*mailbox.Microsoft); ok && o.mailProxy != "" {
		// 先规范化再交给取码客户端:地址写错(少了端口、协议不认识)
		// 要在这里报错,不能拖到取码超时才暴露成「没收到验证码」。
		norm, err := proxy.Normalize(o.mailProxy)
		if err != nil {
			return fmt.Errorf("-mail-proxy: %w", err)
		}
		ms.Proxy = norm
	}

	// 要用邮箱清单取码时,清单里那一行的邮箱必须就是 -email 那个,
	// 否则验证码永远等不到(而且报错会推迟到很后面,很难看出是哪里配错了)。
	if o.code == "" && provider != nil && mailParams.Email != "" && !strings.EqualFold(mailParams.Email, o.email) {
		return fmt.Errorf("mail file entry %s does not match -email %s", mailParams.Email, o.email)
	}

	// 代理:有池子就从池子里挑一个没用过的出口,否则用 -proxy,再否则直连。
	// 只有**建号**才要求出口 IP 是没用过的;
	// 登录/巡检用任何能用的代理就行(见 resolveProxy 的说明)。
	chosen, err := resolveProxy(context.Background(), o, o.resolveAction() == actionRegister)
	if err != nil {
		return fmt.Errorf("resolve proxy: %w", err)
	}
	proxyURL := ""
	if chosen != nil {
		proxyURL = chosen.URL
		// 出口 IP 打到 stderr:stdout 要留给 token(和 -json 的 JSON)。
		fmt.Fprintf(os.Stderr, "notice: using proxy %s", proxy.Redact(proxyURL))
		if chosen.ExitIP != "" {
			fmt.Fprintf(os.Stderr, " exit_ip=%s %s", chosen.ExitIP, chosen.Country)
		}
		fmt.Fprintln(os.Stderr)
	}

	// 账号密码只认 -password:邮箱清单第 2 段是邮箱自己的密码,不是账号密码。
	cfg := register.Config{
		Email:      o.email,
		Password:   o.password,
		TOTPSecret: o.totpSecret,
		Proxy:      proxyURL,
		Name:       o.name,
		Birthdate:  o.birthdate,
		SkipSO:     o.skipSO,
		// ⚠️ **只在显式给了 -device-id 时才传** —— 环境变量里的那个
		// 是给 -image 用的,注册跟着它走会让所有账号共用一个设备 id。
		DeviceID: registerDeviceID(o),
	}

	if o.resolveAction() == actionSetPassword {
		return setPassword(o, cfg, provider, mailParams, start)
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
			progress(o, "[1/1] stage=%s, login done\n", st.Stage())
			return printTokens(st.Tokens(), "", o.asJSON)
		}
		return loginWithCode(o, cfg, provider, mailParams, start)
	}

	st, err := registerStart(cfg)
	if err != nil {
		return fmt.Errorf("start failed: %w", err)
	}
	// 注册可能不止一段:给了 -password 时是「注册 → 设密码」两段,
	// 每段各发一次邮箱验证码,这里循环到 stage=done 为止。
	//
	// 每段只认**这一段发出之后**收到的验证码(第二段要按 st.OTPSince() 过滤),
	// 否则会捡到上一段的旧码 —— 码是一次性的,拿错会拿到
	// wrong_email_otp_code。
	round := 0
	// 出口 IP 一旦被账号占用就记下来 —— 哪怕后面某一段失败了也得记。
	//
	// 「一个账号一个出口 IP」是防止批量停用的唯一手段:
	// 漏记一次,下一个号就可能落在同一个出口上(代理池文件是循环用的,
	// 每次进程都从第一条开始)。
	// 两段式注册里第一段(create_account)就已经把账号建出来了,
	// 所以判据是「拿到 token 了」,不是「整个流程跑完了」。
	exitRecorded := false
	recordExit := func(st *register.State) {
		if exitRecorded || st == nil || st.Tokens() == nil {
			return
		}
		exitRecorded = true
		if err := recordProxyUse(o, chosen); err != nil {
			fmt.Fprintf(os.Stderr, "warning: record proxy exit ip: %s\n", err)
		}
	}
	for st.Stage() != register.StageDone {
		round++
		for _, w := range st.Warnings() {
			fmt.Fprintf(os.Stderr, "warning: %s\n", w)
		}
		since := start
		if s := st.OTPSince(); !s.IsZero() {
			since = s
		}
		progress(o, "[%d] stage=%s, waiting for OTP…\n", round, st.Stage())

		otp, err := waitForOTP(o, provider, mailParams, since)
		if err != nil {
			return err
		}
		// 验证码是一次性凭据,一律走 stderr(stdout 要留给 token)。
		fmt.Fprintf(os.Stderr, "[%d] otp=%s\n", round, otp)

		st, err = st.SubmitOTP(otp)
		if err != nil {
			// ⚠️ 两段式注册里,**第一段已经把账号建好了**、token 也拿到了;
			// 第二段(设密码)起会话失败不代表这个号废了。
			// 把 token 打出来,别让人以为注册失败就把号扔了。
			// 出口也要记:号是真的建出来了,这个出口不能再给下一个号用。
			recordExit(st)
			if tok := st.Tokens(); tok != nil {
				fmt.Fprintln(os.Stderr, "notice: 账号已经建好并且拿到了 token(下面这组),这一步失败不影响这个号")
				// ⚠️ 账号真的建好了 ⇒ 它的设备 id 正是运营要的那个 ⇒ 照样交出去。
				printTokensTo(os.Stderr, tok, st.DeviceID())
				// 清单写失败只告警:这次动作**本来就是**失败的,
				// 原来的错误更有价值,不能被清单错误盖掉。
				if err := writeManifest(o, st.DeviceID()); err != nil {
					fmt.Fprintf(os.Stderr, "warning: 写清单失败: %s\n", err)
				}
			}
			return fmt.Errorf("submit otp failed: %w", err)
		}
		// 第一段成功就占住这个出口。
		recordExit(st)
	}
	for _, w := range st.Warnings() {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}
	// ⚠️ 注册成功 ⇒ 设备 id 必须交出去(它不是凭据,运营要靠它把
	// 导入文件里的 device_id 原样填回去)。
	if err := printTokens(st.Tokens(), st.DeviceID(), o.asJSON); err != nil {
		return err
	}
	// ⚠️ 清单写失败要让整个动作失败:运营拿到「注册成功」的信号却没拿到
	// 设备 id,下游导入就会用另一个设备 id ⇒ 与本卡要解决的问题一模一样。
	if err := writeManifest(o, st.DeviceID()); err != nil {
		return err
	}
	return nil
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
	progress(o, "[1/2] stage=%s, waiting for OTP…\n", st.Stage())

	// 只认**发码之后**收到的码:State 里有发码时刻就用它,
	// 没有(有些路径没记)才退回进程启动时刻。
	since := start
	if s := st.OTPSince(); !s.IsZero() {
		since = s
	}
	otp, err := waitForOTP(o, provider, mailParams, since)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "[2/2] otp=%s\n", otp)

	st, err = st.SubmitOTP(otp)
	if err != nil {
		if tok := st.Tokens(); tok != nil {
			fmt.Fprintln(os.Stderr, "notice: 已经拿到 token(下面这组),这一步失败不影响已有的凭据")
			printTokensTo(os.Stderr, tok, "")
		}
		return fmt.Errorf("submit otp failed: %w", err)
	}
	for _, w := range st.Warnings() {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}
	return printTokens(st.Tokens(), "", o.asJSON)
}

// waitForOTP 拿验证码:命令行给了 -code 就用它,否则用邮箱清单等邮件。
//
// -code 给的码按队列消费(一段流程可能要好几次码)。
// 队列空了但有邮箱清单时,退回自动取码 —— 总比直接失败好。
func waitForOTP(o options, provider mailbox.Provider, params mailbox.Params, start time.Time) (string, error) {
	if code := o.codes.next(); code != "" {
		return code, nil
	}
	// options 是手工构造的(测试或库调用)时没有队列,
	// 这时退回原始的 code 字段。
	if o.codes == nil {
		if code := strings.TrimSpace(o.code); code != "" {
			return code, nil
		}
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

// setPassword 走「给已有账号设/改密码」流程。
//
// 为什么需要这条流程:注册时用 user/register 设的密码不能直接登录
// (服务端回 401 password_reset_required)，必须在账号建好之后设一次。
// 流程里会发一次邮箱验证码（用 -mail-file 自动取，或 -code 手动给）。
func setPassword(o options, cfg register.Config, provider mailbox.Provider, mailParams mailbox.Params, start time.Time) error {
	st, err := registerStartPasswordSet(cfg)
	if err != nil {
		return fmt.Errorf("start password set: %w", err)
	}
	if st == nil {
		return errors.New("no state returned")
	}
	for _, w := range st.Warnings() {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}
	progress(o, "[1/2] stage=%s, waiting for OTP…\n", st.Stage())

	// 只等设/改密码这一次发码之后收到的码:
	// 码是单次性的,拿到上一次流程的旧码会拿到 wrong_email_otp_code。
	since := start
	if s := st.OTPSince(); !s.IsZero() {
		since = s
	}
	otp, err := waitForOTP(o, provider, mailParams, since)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "[2/2] otp=%s\n", otp)

	st, err = st.SubmitOTP(otp)
	if err != nil {
		return fmt.Errorf("submit otp failed: %w", err)
	}
	progress(o, "password set, stage=%s\n", st.Stage())
	// 告警要在这里打出来:换 token 失败会被降级成 warning,
	// 不打的话屏幕上只有 "password set, stage=done",看着一切正常。
	for _, w := range st.Warnings() {
		fmt.Fprintf(os.Stderr, "warning: %s\n", w)
	}
	// password/add 的响应里带 OAuth code,换到 token 说明新密码已经生效
	// (服务端不再要求 password_reset)。换不到也不影响「密码已设上」这个结论。
	if tok := st.Tokens(); tok != nil {
		return printTokens(tok, "", o.asJSON)
	}
	return nil
}

// refreshTokens 用 refresh_token 换一组新 token。
//
// 服务端会轮换 refresh_token:旧的立即失效,所以新值必须覆盖旧值。
// 账号被停用时返回 403 account_deactivated;
// refresh_token 被吊销时返回 400 refresh_token_invalidated
// —— 两者都会在错误里原样出现,不能混为一谈。
func refreshTokens(o options) error {
	// refresh 不是建号:出口用没用过都行,不然池子的出口用完之后巡检就起不来了。
	chosen, err := resolveProxy(context.Background(), o, false)
	if err != nil {
		return fmt.Errorf("resolve proxy: %w", err)
	}
	proxyURL := ""
	if chosen != nil {
		proxyURL = chosen.URL
		fmt.Fprintf(os.Stderr, "notice: using proxy %s", proxy.Redact(proxyURL))
		if chosen.ExitIP != "" {
			fmt.Fprintf(os.Stderr, " exit_ip=%s %s", chosen.ExitIP, chosen.Country)
		}
		fmt.Fprintln(os.Stderr)
	}

	client, err := auth.NewClient(auth.Config{
		Proxy:     proxyURL,
		UserAgent: auth.Chrome146UserAgent,
	})
	if err != nil {
		return fmt.Errorf("new client: %w", err)
	}
	resp, err := client.Refresh(o.refreshToken)
	if err != nil {
		return fmt.Errorf("refresh failed: %w", err)
	}
	if o.watchMinutes > 0 {
		return watchAccount(client, o, resp)
	}
	if o.asJSON {
		out, err := json.MarshalIndent(resp, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal tokens: %w", err)
		}
		fmt.Println(string(out))
		return nil
	}
	printTokensTo(os.Stdout, &resp.TokenResponse, "")
	if resp.EarliestRefreshAt > 0 {
		fmt.Printf("earliest_refresh_at: %d\n", resp.EarliestRefreshAt)
	}
	return nil
}

// watchAccount 按间隔轮询 refresh,做存活巡检。
//
// 为什么用 refresh 而不是「反复登录」:实测发现
// **同一账号第二次登录会吊销上一次的 token**——
// 反复登录会把好 token 搓坏。refresh 不会。
//
// 服务端会轮换 refresh_token,所以每一轮都把新值接下来。
// 轮询到账号不可用时:
//   - 403 account_deactivated      -> 账号被停用
//   - 400 refresh_token_invalidated -> refresh token 被作废
//
// ⚠️ 这两种**不是两回事**(2026-12-01 实测,抓包报告 §12.5):账号被停用时,
// 先看到的是 400(refresh_token 随停用一起作废),再登录才看到 403。
// ⇒ 看到 400 就按「账号已死」处理。
//
// 输出分工:token 走 stdout(要留档就重定向 stdout),
// 巡检进度走 stderr —— 这样 -json 的 stdout 上始终只有 token。
func watchAccount(client *auth.Client, o options, first *auth.RefreshResponse) error {
	rt := first.RefreshToken
	// ⚠️ 第一轮 refresh 的结果必须**立刻**交出去:
	// 这一步已经把命令行的旧 rt 作废了,新的 rt 只存在于这次响应里。
	// 之前这里只打了 "alive" 没带 token —— 进程在第一个间隔里被杀,
	// 这个号的 rt 就彻底没了(旧的服务端不认,新的从没交出去过)。
	if err := emitTokens(o, &first.TokenResponse); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "[watch] %s alive\n", time.Now().UTC().Format(time.RFC3339))
	for {
		time.Sleep(time.Duration(o.watchMinutes) * time.Minute)
		resp, err := client.Refresh(rt)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[watch] %s DEAD: %v\n", time.Now().UTC().Format(time.RFC3339), err)
			return fmt.Errorf("account is no longer usable: %w", err)
		}
		rt = resp.RefreshToken
		// 把轮换后的 refresh_token 一并交出来:refresh 会作废旧值,
		// 巡检进程一旦挂掉,只有这份输出能救回这个账号。
		// (本工具不把凭据写盘 —— 要留档请自己重定向 stdout。)
		if err := emitTokens(o, &resp.TokenResponse); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "[watch] %s alive (earliest_refresh_at=%d)\n",
			time.Now().UTC().Format(time.RFC3339), resp.EarliestRefreshAt)
	}
}

// emitTokens 把 token 交到 stdout:-json 时是 JSON,否则是纯文本。
func emitTokens(o options, tok *auth.TokenResponse) error {
	if o.asJSON {
		out, err := json.MarshalIndent(tok, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal tokens: %w", err)
		}
		fmt.Println(string(out))
		return nil
	}
	printTokensTo(os.Stdout, tok, "")
	return nil
}

// progress 打印进度信息。
//
// -json 时进度信息必须走 stderr:stdout 只留 JSON,
// 不然调用方想把输出直接 pipe 给 jq 之类的工具会解析失败。
func progress(o options, format string, args ...any) {
	if o.asJSON {
		fmt.Fprintf(os.Stderr, format, args...)
		return
	}
	fmt.Printf(format, args...)
}

// printTokens 把 token 打到标准输出;-json 时输出 JSON。
//
// deviceID 是**注册那一次真正用的**设备 id;空 = 不打印
// (登录/刷新动作拿不到「账号注册时的那个设备 id」,别误导)。
func printTokens(tok *auth.TokenResponse, deviceID string, asJSON bool) error {
	if tok == nil {
		return errors.New("no tokens returned")
	}
	if asJSON {
		// ⚠️ **用内嵌的方式加字段**:直接改成 {"tokens":{...}} 会破坏
		// 运营已有的 `-json | jq .access_token` 脚本 ⇒ 顶层字段名必须不变。
		out, err := json.MarshalIndent(struct {
			*auth.TokenResponse
			DeviceID string `json:"device_id,omitempty"`
		}{TokenResponse: tok, DeviceID: deviceID}, "", "  ")
		if err != nil {
			return fmt.Errorf("marshal tokens: %w", err)
		}
		fmt.Println(string(out))
		return nil
	}
	printTokensTo(os.Stdout, tok, deviceID)
	return nil
}

// printTokensTo 把 token 打到指定流(纯文本格式)。
//
// deviceID 非空时先打一行设备 id —— 它不是凭据(不是邮箱/token/口令),
// 但运营要靠它把导入文件里的 device_id 原样填回去。
//
// 失败路径上用它把「已经拿到的 token」交给用户:
// 流程走到一半失败时,账号可能已经建好了,token 丢了就等于白烧一个号。
//
// ⚠️ **不要给它加 error 返回值**:失败路径上(账号已经建好、后一步失败)
// 它只是「把已经拿到的 token 交给用户」,那里拿不到错误。
func printTokensTo(w io.Writer, tok *auth.TokenResponse, deviceID string) {
	if tok == nil {
		return
	}
	// ⚠️ **字段名对齐到 13 字符**(与 access_token / refresh_token / id_token 同一列)。
	if deviceID != "" {
		fmt.Fprintf(w, "device_id    : %s\n", deviceID)
	}
	fmt.Fprintf(w, "access_token : %s\n", tok.AccessToken)
	fmt.Fprintf(w, "refresh_token: %s\n", tok.RefreshToken)
	fmt.Fprintf(w, "id_token     : %s\n", tok.IDToken)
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
	// 清单会整个读进内存:先卡一道大小上限,
	// 免得误操作(或者一个巨大的假清单)把内存吃光。
	info, err := os.Stat(path)
	if err != nil {
		return nil, mailbox.Params{}, fmt.Errorf("read mail file: %w", err)
	}
	if info.Size() > maxMailFileSize {
		return nil, mailbox.Params{}, fmt.Errorf("mail file %s is too big: %d bytes (limit %d)",
			path, info.Size(), int64(maxMailFileSize))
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
