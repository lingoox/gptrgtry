// Command gateway 是 gptrgtry 的网关进程入口。
//
// 用法:
//
//	gateway [-config path] serve [开关]
//	gateway [-config path] token create -name "ops"
//	gateway [-config path] token list
//	gateway [-config path] token revoke -id tok_xxx
//	gateway [-config path] import -file accounts.jsonl
//	gateway [-config path] usage -apikey <明文 apikey>
//
// 配置文件用 P0-5 那套「一行一个开关」的格式(见 config/gateway.example.conf):
// 值里可以写 ${NAME},解析时换成环境变量的值 ⇒ 口令/token 不落盘。
//
// ⚠️ **凭据只从命令行、环境变量或配置文件的 ${NAME} 引用来。**
// ⚠️ **令牌明文只在 `token create` 的 stdout 上出现一次** ——
// 不进日志、不进错误文本、不进配置文件、不进 `token list` 的输出。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gptrgtry/internal/cliconf"
	"gptrgtry/internal/gateway"
	"gptrgtry/internal/pool"
	poolsqlite "gptrgtry/internal/pool/sqlite"
	"gptrgtry/internal/token"
	"gptrgtry/internal/usage"
)

// 子命令名。
const (
	cmdServe  = "serve"
	cmdToken  = "token"
	cmdImport = "import"
	cmdUsage  = "usage"
)

// token 子命令的二级动作。
const (
	tokenActionCreate = "create"
	tokenActionList   = "list"
	tokenActionRevoke = "revoke"
)

// 白名单的判定主体。
const (
	whitelistByAuto  = "auto"
	whitelistByIP    = "ip"
	whitelistByToken = "token"
)

// 默认值。
const (
	// defaultAddr 是默认监听地址。
	//
	// ⚠️ **默认只听回环** —— 对外监听要显式写 -addr=0.0.0.0:8080。
	// 「忘了配地址 ⇒ 网关裸奔在外网」是最容易出的事故。
	defaultAddr = "127.0.0.1:8080"
	// defaultAccountsDB / defaultTokensDB / defaultUsageDB 是三个库的默认文件名。
	defaultAccountsDB = "accounts.db"
	defaultTokensDB   = "tokens.db"
	defaultUsageDB    = "usage.db"
	// defaultConcurrency 是默认并发上界。
	//
	// ⚠️ 它决定**每次取号加载多少账号**(并发数 × 倍数,规格 §7)。
	defaultConcurrency = 8
)

// shutdownTimeout 是收到退出信号后**等多久**就强制关。
const shutdownTimeout = 10 * time.Second

// readHeaderTimeout 是读请求头的超时。
//
// ⚠️ **必须有** —— 不设的话一个连上不发数据的连接能把服务占住。
const readHeaderTimeout = 10 * time.Second

// clientFactory 是「账号 → 生图客户端」的接线点。
//
// ⚠️ **测试要替换它** —— 生产走 gateway.NewImgapiClient(真上游),
// 测试塞假实现,免得真去 chatgpt.com。
var clientFactory = gateway.NewImgapiClient

// options 是全部输入。
type options struct {
	// ---- 存储位置(三个子命令都要用) ----
	accountsDB string
	tokensDB   string
	usageDB    string

	// ---- serve ----
	addr         string
	requireToken bool
	whitelist    string
	whitelistBy  string
	rate         float64
	burst        int
	globalRate   float64
	globalBurst  int
	concurrency  int
	maxAttempts  int
	// forbiddenThreshold 是 403 次数阈值;0 = 只累计不封号。
	forbiddenThreshold int
	// suspectWindow 是 403 嫌疑窗口。
	suspectWindow time.Duration

	// ---- token ----
	tokenName string
	tokenID   string

	// apiKey 是对外访问令牌的**明文** apikey(usage 子命令用)。
	//
	// ⚠️ **只在这里出现一次** —— 用完就丢,不许落日志、不许落配置文件。
	apiKey string

	// ---- import ----
	importFile    string
	proxySticky   string
	proxyIdentity string
	proxyPlatform string
	proxyToken    string

	// ---- 后台 worker(P4-9)----
	refreshInterval time.Duration
	refreshBatch    int
	quotaInterval   time.Duration
	quotaDelay      time.Duration
	expiryInterval  time.Duration
	expiryBatch     int
	workerTimeout   time.Duration
	workerDrain     time.Duration
}

// command 是一次调用的解析结果。
type command struct {
	// name 是子命令:serve / token / import。
	name string
	// action 只有 token 子命令用:create / list / revoke。
	action string
	// opts 是全部开关。
	opts options
}

// errUsage 表示「用法不对」—— 打印用法,退出码 2。
var errUsage = errors.New("用法不对")

func main() {
	os.Exit(exitCode(os.Args[1:], os.Stderr))
}

// exitCode 是 main 的可测版本:返回进程退出码,而不是直接 os.Exit。
func exitCode(args []string, stderr io.Writer) int {
	cmd, err := parseCommand(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			// 用法已经由 flag 打印过了,按 flag 的惯例以 2 退出。
			return 2
		}
		if errors.Is(err, errUsage) {
			fmt.Fprintln(stderr, "error:", err)
			printUsage(stderr)
			return 2
		}
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	if err := run(context.Background(), cmd, os.Stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

// printUsage 打印用法。
func printUsage(w io.Writer) {
	fmt.Fprintln(w, "用法:")
	fmt.Fprintln(w, "  gateway [-config path] serve [开关]")
	fmt.Fprintln(w, "  gateway [-config path] token create -name <名字>")
	fmt.Fprintln(w, "  gateway [-config path] token list")
	fmt.Fprintln(w, "  gateway [-config path] token revoke -id <令牌 id>")
	fmt.Fprintln(w, "  gateway [-config path] import -file <JSONL 文件>")
	fmt.Fprintln(w, "  gateway [-config path] usage -apikey <明文 apikey>")
}

// parseCommand 解析命令行。
//
// ⚠️ **顺序**:先摘 -config(它的内容要排在命令行参数**前面**才能让命令行覆盖它),
// 再摘子命令,再摘 token 的二级动作,最后才 parse ——
// 因为 flag 包**遇到第一个非开关参数就停**,子命令与动作必须先摘掉。
func parseCommand(args []string, out io.Writer) (*command, error) {
	configPath, rest, err := cliconf.SplitConfigArg(args)
	if err != nil {
		return nil, err
	}
	if len(rest) == 0 {
		return nil, fmt.Errorf("%w:要给子命令 %s / %s / %s / %s",
			errUsage, cmdServe, cmdToken, cmdImport, cmdUsage)
	}
	cmd := &command{name: rest[0]}
	rest = rest[1:]

	// token 的二级动作也在命令行上,同样要先摘掉。
	if cmd.name == cmdToken {
		if len(rest) == 0 {
			return nil, fmt.Errorf("%w:token 子命令要给动作 %s / %s / %s",
				errUsage, tokenActionCreate, tokenActionList, tokenActionRevoke)
		}
		cmd.action = rest[0]
		rest = rest[1:]
	}

	fs := flag.NewFlagSet("gateway", flag.ContinueOnError)
	fs.SetOutput(out)
	registerFlags(fs, &cmd.opts)

	parseArgs := rest
	if configPath != "" {
		fileArgs, err := cliconf.ConfigFileArgs(configPath)
		if err != nil {
			return nil, err
		}
		parseArgs = append(fileArgs, rest...)
	}
	if err := fs.Parse(parseArgs); err != nil {
		return nil, err
	}
	if cmd.name != cmdServe && cmd.name != cmdToken && cmd.name != cmdImport && cmd.name != cmdUsage {
		return nil, fmt.Errorf("未知子命令 %q(可用:%s / %s / %s / %s)",
			cmd.name, cmdServe, cmdToken, cmdImport, cmdUsage)
	}
	return cmd, nil
}

// registerFlags 定义全部开关。
//
// ⚠️ **所有子命令共用这一张开关表**(L22)—— 配置文件是**一份**,
// 跑哪个子命令就用哪几个;与该子命令无关的开关不生效(不是错误)。
func registerFlags(fs *flag.FlagSet, o *options) {
	fs.StringVar(&o.accountsDB, "accounts-db", defaultAccountsDB, "账号库文件路径")
	fs.StringVar(&o.tokensDB, "tokens-db", defaultTokensDB, "令牌库文件路径")
	fs.StringVar(&o.usageDB, "usage-db", defaultUsageDB, "用量库文件路径")

	fs.StringVar(&o.addr, "addr", defaultAddr, "网关监听地址")
	fs.BoolVar(&o.requireToken, "require-token", true, "要求请求带有效的对外访问令牌;-require-token=false 关闭")
	fs.StringVar(&o.whitelist, "whitelist", "", "白名单条目(逗号分隔);留空 = 不启用白名单")
	fs.StringVar(&o.whitelistBy, "whitelist-by", whitelistByAuto, "白名单按什么判定:auto | ip | token")
	fs.Float64Var(&o.rate, "rate", 0, "每个调用方每秒的令牌数;0 = 不限流")
	fs.IntVar(&o.burst, "burst", 0, "每个调用方的桶容量;0 = 用默认值")
	fs.Float64Var(&o.globalRate, "global-rate", 0, "全网关每秒的令牌数;0 = 不限流")
	fs.IntVar(&o.globalBurst, "global-burst", 0, "全网关的桶容量;0 = 用默认值")
	fs.IntVar(&o.concurrency, "concurrency", defaultConcurrency, "并发上界(决定每次取号加载多少账号)")
	fs.IntVar(&o.maxAttempts, "max-attempts", 0, "每个子请求最多试几次(含第一次);0 = 用默认值")
	fs.IntVar(&o.forbiddenThreshold, "forbidden-threshold", pool.DefaultForbiddenThreshold,
		"403 次数阈值;0 = 只累计不封号")
	fs.DurationVar(&o.suspectWindow, "suspect-window", pool.DefaultSuspectWindow, "403 嫌疑窗口")

	// ⚠️ **后台 worker 的间隔 / 批量 / 超时 / 收尾** —— 走的是同一张开关表(L6)。
	fs.DurationVar(&o.refreshInterval, "refresh-interval", pool.DefaultRefreshInterval, "续期巡检周期")
	fs.IntVar(&o.refreshBatch, "refresh-batch", pool.DefaultRefreshBatch, "一轮最多续期多少个账号")
	fs.DurationVar(&o.quotaInterval, "quota-interval", pool.DefaultQuotaInterval, "额度巡检周期(也是同一个账号两次巡检的最小间隔)")
	fs.DurationVar(&o.quotaDelay, "quota-delay", pool.DefaultQuotaDelay, "一轮里两个额度探测之间的间隔")
	fs.DurationVar(&o.expiryInterval, "expiry-interval", pool.DefaultExpiryInterval, "到期扫描周期")
	fs.IntVar(&o.expiryBatch, "expiry-batch", pool.DefaultExpiryBatch, "一轮最多恢复多少个账号")
	fs.DurationVar(&o.workerTimeout, "worker-timeout", defaultWorkerTimeout, "一轮巡检的最长时长")
	// ⚠️ **-worker-drain 必须 >= 一轮续期的最长时间** ——
	// 停机时 cancel **不会**打断在飞的那一轮(那轮操作跑在 context.WithoutCancel 上)
	// ⇒ drain 等不到它 ⇒ 那一轮被截断 ⇒ 若那一轮是续期:
	// **上游已经轮换了 refresh_token,新 token 落不了库**
	// ⇒ 库里那份已作废 ⇒ 下一轮 invalid_grant ⇒ **号被判死、不可逆**(要人工重新导入)。
	// ⚠️ **默认的 drain(30 秒)小于默认的 timeout(10 分钟)** ⇒ 默认配置下就有这个风险
	// ⇒ 一轮续期的最长时间 = -refresh-batch 个号 × 单号续期耗时 ⇒ 按这个数调 drain。
	fs.DurationVar(&o.workerDrain, "worker-drain", defaultWorkerDrain,
		"停机时最多等后台 worker 收尾多久;必须 >= 一轮续期的最长时间(否则在飞的那一轮被截断,已轮换的 token 落不了库,号会被判死)")

	fs.StringVar(&o.tokenName, "name", "", "令牌的名字(token create 用)")
	fs.StringVar(&o.tokenID, "id", "", "令牌 id(token revoke 用)")
	fs.StringVar(&o.apiKey, "apikey", "",
		"对外访问令牌的明文 apikey(usage 子命令用);建议写 -apikey=${NAME} 走配置文件,别直接敲在命令行上(ps 看得见)")

	fs.StringVar(&o.importFile, "file", "", "账号导入文件(JSONL)")
	fs.StringVar(&o.proxySticky, "proxy-sticky", "", "粘性会话网关地址(import 用):http://host:port 或 socks5://host:port")
	fs.StringVar(&o.proxyIdentity, "proxy-identity", "", "粘性身份模板(占位符 {account} {platform} {email};默认 {account})")
	fs.StringVar(&o.proxyPlatform, "proxy-platform", "", "粘性网关的 Platform(resin 用)")
	fs.StringVar(&o.proxyToken, "proxy-token", "", "粘性网关的口令(代理密码)")
}

// run 按子命令分发。
//
// ⚠️ **三个分支一次写齐** —— `serve` / `token` / `import`:
// `serve` 起网关,`token` 管对外访问令牌,`import` 把一批账号灌进账号池。
// ⚠️ **各分支的实现在各自的文件里** —— runServe / runToken / runImport。
func run(ctx context.Context, cmd *command, stdout, stderr io.Writer) error {
	switch cmd.name {
	case cmdServe:
		return runServe(ctx, cmd.opts, stdout, stderr)
	case cmdToken:
		return runToken(ctx, cmd, stdout, stderr)
	case cmdImport:
		return runImport(ctx, cmd, stdout, stderr)
	case cmdUsage:
		return runUsage(ctx, cmd, stdout)
	default:
		return fmt.Errorf("未知子命令 %q", cmd.name)
	}
}

// openPoolStore 开账号库。
func openPoolStore(path string) (*poolsqlite.Store, error) {
	dsn, err := dsnWithPath(poolsqlite.DefaultDSN, path)
	if err != nil {
		return nil, err
	}
	st, err := poolsqlite.Open(dsn)
	if err != nil {
		return nil, fmt.Errorf("打开账号库: %w", err)
	}
	return st, nil
}

// openTokenStore 开令牌库。
func openTokenStore(path string) (*token.SQLiteStore, error) {
	dsn, err := dsnWithPath(token.DefaultDSN, path)
	if err != nil {
		return nil, err
	}
	st, err := token.OpenSQLite(dsn)
	if err != nil {
		return nil, fmt.Errorf("打开令牌库: %w", err)
	}
	return st, nil
}

// openUsageStore 开用量库。
func openUsageStore(path string) (*usage.SQLiteStore, error) {
	dsn, err := dsnWithPath(usage.DefaultDSN, path)
	if err != nil {
		return nil, err
	}
	st, err := usage.OpenSQLite(dsn)
	if err != nil {
		return nil, fmt.Errorf("打开用量库: %w", err)
	}
	return st, nil
}

// dsnWithPath 把默认 DSN 里的库文件换成路径,查询参数原样保留。
//
// ⚠️ **查询参数不许在这里重写一遍** —— journal_mode / busy_timeout /
// _txlock=immediate 都写在各包的 DefaultDSN 里,抄一份迟早漂(L19)。
func dsnWithPath(def, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return def, nil
	}
	// ⚠️ DSN 里 "?" 与 "#" 是分隔符 —— 路径里带这两个字符会把 DSN 拆坏。
	if strings.ContainsAny(path, "?#") {
		return "", errors.New("库文件路径里不许有 ? 或 #")
	}
	i := strings.Index(def, "?")
	if i < 0 {
		return "", fmt.Errorf("默认 DSN 里没有查询参数: %s", def)
	}
	base, query := def[:i], def[i:]
	// base 形如 "file:accounts.db" —— 只换文件名,协议前缀原样。
	if !strings.HasPrefix(base, "file:") {
		return "", fmt.Errorf("默认 DSN 不是 file: 形式: %s", def)
	}
	return "file:" + path + query, nil
}

// splitList 把逗号分隔的清单拆成条目(去掉空白,丢掉空项)。
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// resolveWhitelistBy 定白名单的判定主体。
//
// ⚠️ **auto 跟着鉴权方式走** —— 开了令牌鉴权就按令牌 id,没开就按 IP。
func resolveWhitelistBy(by string, requireToken bool) (string, error) {
	switch by {
	case whitelistByAuto:
		if requireToken {
			return whitelistByToken, nil
		}
		return whitelistByIP, nil
	case whitelistByIP, whitelistByToken:
		return by, nil
	default:
		return "", fmt.Errorf("-whitelist-by 只能是 %s / %s / %s", whitelistByAuto, whitelistByIP, whitelistByToken)
	}
}

// runServe 装配并起网关。
//
// ⚠️ **装配与「监听」分开** —— buildServer 只装配出 handler(可测),
// runServe 才负责监听端口与退出信号。
func runServe(ctx context.Context, o options, stdout, stderr io.Writer) error {
	logger := log.New(stderr, "gateway ", log.LstdFlags|log.LUTC)

	handler, poolStore, closeAll, err := buildServer(o, logger)
	if err != nil {
		return err
	}
	defer closeAll()

	// ⚠️ **worker 在 Serve 之前起** —— 网关对外服务的同时,
	// 账号池自己在续期 / 巡检额度 / 回收租约。
	// ⚠️ **起不来就整个进程起不来**(fail-fast)—— 悄悄不续期的网关更危险。
	workers, err := startWorkers(ctx, workerParams{
		RefreshInterval: o.refreshInterval,
		RefreshBatch:    o.refreshBatch,
		QuotaInterval:   o.quotaInterval,
		QuotaDelay:      o.quotaDelay,
		ExpiryInterval:  o.expiryInterval,
		ExpiryBatch:     o.expiryBatch,
		Timeout:         o.workerTimeout,
		Drain:           o.workerDrain,
	}, workerDepsFactory(poolStore), logger)
	if err != nil {
		return err
	}
	// ⚠️ **defer 的顺序**:后注册的先执行 ⇒ worker 先停,再关库。
	defer workers.Stop()

	srv := &http.Server{
		Addr:              o.addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
	}
	ln, err := net.Listen("tcp", o.addr)
	if err != nil {
		return fmt.Errorf("监听 %s: %w", o.addr, err)
	}
	fmt.Fprintf(stderr, "网关已启动: %s\n", ln.Addr())

	// 退出信号 ⇒ 优雅关(L15)。
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutCtx)
}

// buildServer 装配出网关的 handler。
//
// ⚠️ **单独拆出来是为了能测** —— 测试用 httptest.NewServer(handler),
// 而 runServe 只负责「监听 + 退出信号」。
//
// ⚠️ **它还要把账号库交出去** —— 三个后台 worker 用的就是这个库
// ⇒ **必须是网关自己开的这一个** ⇒ 另开一个连接就是两个写者。
func buildServer(o options, logger *log.Logger) (http.Handler, pool.Store, func(), error) {
	var closers []func() error
	closeAll := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			_ = closers[i]()
		}
	}

	// ① 账号池
	poolStore, err := openPoolStore(o.accountsDB)
	if err != nil {
		closeAll()
		return nil, nil, nil, err
	}
	closers = append(closers, poolStore.Close)

	// ② 调度器:候选源用 pool.Loader ⇒ **按并发数有界加载**(规格 §7,L12)。
	loader := pool.NewLoader(pool.LoaderOptions{Concurrency: o.concurrency})
	policy := pool.ForbiddenPolicy{Threshold: o.forbiddenThreshold, Window: o.suspectWindow}
	sched, err := gateway.NewScheduler(poolStore, pool.SchedulerOptions{
		Candidates: loader,
	}, policy)
	if err != nil {
		closeAll()
		return nil, nil, nil, err
	}

	// ③ 令牌存储与服务
	tokenStore, err := openTokenStore(o.tokensDB)
	if err != nil {
		closeAll()
		return nil, nil, nil, err
	}
	closers = append(closers, tokenStore.Close)
	tokenSvc, err := token.NewService(tokenStore, time.Now)
	if err != nil {
		closeAll()
		return nil, nil, nil, err
	}

	// ④ 鉴权器:要令牌才装(L8 默认开)。
	var auth *gateway.TokenAuthenticator
	if o.requireToken {
		auth, err = gateway.NewTokenAuthenticator(tokenSvc)
		if err != nil {
			closeAll()
			return nil, nil, nil, err
		}
	}

	// ⑤ 限流器:没给速率就不装(L11)。
	var lim *gateway.Limiter
	if o.rate > 0 || o.globalRate > 0 {
		lim, err = gateway.NewLimiter(gateway.LimiterConfig{
			PerKeyRate:  o.rate,
			PerKeyBurst: o.burst,
			GlobalRate:  o.globalRate,
			GlobalBurst: o.globalBurst,
		}, time.Now)
		if err != nil {
			closeAll()
			return nil, nil, nil, err
		}
	}

	// ⑥ 白名单:没给条目就不装(L10);判定主体按 -whitelist-by 定(L9)。
	var wl *gateway.Whitelist
	if items := splitList(o.whitelist); len(items) > 0 {
		by, err := resolveWhitelistBy(o.whitelistBy, o.requireToken)
		if err != nil {
			closeAll()
			return nil, nil, nil, err
		}
		wopts := gateway.WhitelistOptions{Logger: logger}
		switch by {
		case whitelistByToken:
			// ⚠️ **按令牌 id 判定 ⇒ 必须开了令牌鉴权** ——
			//   否则 context 里没有令牌,白名单 fail-closed ⇒ 全员 403。
			if !o.requireToken {
				closeAll()
				return nil, nil, nil, errors.New("-whitelist-by=token 需要 -require-token=true")
			}
			wopts.Key = gateway.TokenWhitelistKey
		case whitelistByIP:
			// ⚠️ Key 留空 ⇒ 用网关自带的「按来源 IP」判定(L9)。
		}
		wl, err = gateway.NewWhitelist(items, wopts)
		if err != nil {
			closeAll()
			return nil, nil, nil, err
		}
	}

	// ⑦ 用量(L14):usage.SQLiteStore 直接满足 gateway.UsageSink。
	usageStore, err := openUsageStore(o.usageDB)
	if err != nil {
		closeAll()
		return nil, nil, nil, err
	}
	closers = append(closers, usageStore.Close)

	// ⑧ 网关
	gw, err := gateway.NewServer(sched, clientFactory, gateway.ServerOptions{
		Logger:        logger,
		MaxAttempts:   o.maxAttempts,
		Limiter:       lim,
		RateLimitKey:  gateway.TokenRateLimitKey,
		Whitelist:     wl,
		Authenticator: auth,
		UsageSink:     usageStore,
	})
	if err != nil {
		closeAll()
		return nil, nil, nil, err
	}
	return gw, poolStore, closeAll, nil
}
