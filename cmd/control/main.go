// Command control 是 gptrgtry 的「控制面」入口:节点注册中心 + 节点侧注册客户端。
//
// 用法:
//
//	control [-config path] master [开关]
//	control [-config path] agent [开关]
//
// ⚠️ **凭据只从命令行、环境变量或配置文件的 ${NAME} 引用来。**
// ⚠️ **主控的密钥表来自 -secrets-file** —— 那个文件是**凭据文件**,
// 不许入库,权限自己收紧。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gptrgtry/internal/cliconf"
	"gptrgtry/internal/control"
	"gptrgtry/internal/control/agent"
	"gptrgtry/internal/control/master"
)

// 子命令名。
const (
	cmdMaster = "master"
	cmdAgent  = "agent"
)

// 默认监听地址。
//
// ⚠️ **默认只听回环** —— 多节点部署要显式写 -addr=0.0.0.0:9000。
const defaultAddr = "127.0.0.1:9000"

// defaultRulesInterval 是重读规则文件的默认间隔。
//
// ⚠️ **它决定「改配置 ⇒ 主控知道」的延迟** —— 加上节点的心跳周期,
// 就是「改配置后各节点生效」的**约定时间**(见方案的 D9)。
const defaultRulesInterval = 2 * time.Second

// options 是全部开关。
type options struct {
	// master
	addr        string
	secretsFile string
	interval    time.Duration
	ttl         time.Duration
	grace       time.Duration
	// rulesFile 是「下发给节点的运行参数」的文件路径;空 ⇒ **不启用下发**。
	rulesFile string
	// rulesInterval 是重读规则文件的间隔。
	rulesInterval time.Duration

	// agent
	masterURL string
	nodeID    string
	secret    string
	nodeAddr  string
}

// command 是一次解析的结果。
type command struct {
	name string
	opts options
}

func main() {
	os.Exit(exitCode(os.Args[1:], os.Stdout, os.Stderr))
}

// exitCode 是 main 的可测版本:返回进程退出码,而不是直接 os.Exit。
func exitCode(args []string, stdout io.Writer, stderr io.Writer) int {
	cmd, err := parseCommand(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cmd, stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

// errUsage 表示「用法不对」—— 打印用法,退出码 2。
var errUsage = errors.New("用法不对")

// printUsage 打印用法。
func printUsage(w io.Writer) {
	fmt.Fprintln(w, "用法:")
	fmt.Fprintln(w, "  control [-config path] master [开关]")
	fmt.Fprintln(w, "  control [-config path] agent [开关]")
}

// parseCommand 解析命令行。
//
// ⚠️ **两个子命令各用各的开关表** —— 共用一张会让 master 也认 -secret。
func parseCommand(args []string, out io.Writer) (*command, error) {
	configPath, rest, err := cliconf.SplitConfigArg(args)
	if err != nil {
		return nil, err
	}
	if len(rest) == 0 {
		return nil, fmt.Errorf("%w: 要给子命令 %s / %s", errUsage, cmdMaster, cmdAgent)
	}
	cmd := &command{name: rest[0]}
	rest = rest[1:]

	fs := flag.NewFlagSet("control", flag.ContinueOnError)
	fs.SetOutput(out)
	switch cmd.name {
	case cmdMaster:
		registerMasterFlags(fs, &cmd.opts)
	case cmdAgent:
		registerAgentFlags(fs, &cmd.opts)
	default:
		return nil, fmt.Errorf("未知子命令 %q(可用:%s / %s)", cmd.name, cmdMaster, cmdAgent)
	}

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
	return cmd, nil
}

// registerMasterFlags 定义 master 的开关。
func registerMasterFlags(fs *flag.FlagSet, o *options) {
	fs.StringVar(&o.addr, "addr", defaultAddr, "主控监听地址;多节点部署要写 0.0.0.0:9000")
	fs.StringVar(&o.secretsFile, "secrets-file", "", "节点密钥表文件(一行一个 `节点名=密钥`);⚠️ 凭据文件,不许入库")
	fs.DurationVar(&o.interval, "heartbeat-interval", control.DefaultHeartbeatInterval, "要求节点心跳的间隔")
	fs.DurationVar(&o.ttl, "ttl", control.DefaultTTL, "超过多久没心跳算过期(必须大于心跳间隔)")
	fs.DurationVar(&o.grace, "grace", control.DefaultGrace, "过期之后再宽限多久判死")
	fs.StringVar(&o.rulesFile, "rules-file", "", "下发给节点的运行参数文件(JSON);留空 = 不下发")
	fs.DurationVar(&o.rulesInterval, "rules-interval", defaultRulesInterval, "重读规则文件的间隔")
}

// registerAgentFlags 定义 agent 的开关。
func registerAgentFlags(fs *flag.FlagSet, o *options) {
	fs.StringVar(&o.masterURL, "master", "", "主控地址(如 http://10.0.0.1:9000)")
	fs.StringVar(&o.nodeID, "node-id", "", "本节点的稳定名;留空 = 取主机名")
	fs.StringVar(&o.secret, "secret", "",
		"节点注册密钥;⚠️ 建议写 -secret=${NAME} 走配置文件,别直接敲在命令行上(ps 看得见)")
	fs.StringVar(&o.nodeAddr, "node-addr", "", "本节点自己的监听地址(报给主控)")
}

// run 按子命令分发。
func run(ctx context.Context, cmd *command, stdout io.Writer, stderr io.Writer) error {
	switch cmd.name {
	case cmdMaster:
		return runMaster(ctx, cmd, stdout)
	case cmdAgent:
		return runAgent(ctx, cmd, stdout, stderr)
	}
	return fmt.Errorf("未知子命令 %q", cmd.name)
}

// runMaster 跑主控。
func runMaster(ctx context.Context, cmd *command, stdout io.Writer) error {
	secrets, err := loadSecrets(cmd.opts.secretsFile)
	if err != nil {
		return err
	}
	reg, err := master.New(master.Options{
		HeartbeatInterval: cmd.opts.interval,
		TTL:               cmd.opts.ttl,
		Grace:             cmd.opts.grace,
	})
	if err != nil {
		return err
	}
	configs := master.NewConfigStore(cmd.opts.rulesFile)
	srv := &http.Server{
		Handler:           master.NewServer(reg, secrets, master.WithConfigStore(configs)).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	ln, err := net.Listen("tcp", cmd.opts.addr)
	if err != nil {
		return err
	}

	// ⚠️ **启动时先读一次规则文件** —— 主控从这一刻起就有配置可下发:
	// 节点注册/心跳立刻就能拿到快照,不用干等一个心跳周期(默认 10 秒)。
	// ⚠️ **必须在 Serve 之前读** —— 否则主控刚起来的这一小段时间里,
	// 节点会注册到一个「手上没有配置」的主控。
	if configs.Path() != "" {
		reportReload(configs, stdout)
	}

	// ⚠️ **规则文件是「配置的唯一真源」** —— 主控定期重读,变了才换版本。
	// ⚠️ **读失败只记日志、不崩** —— 运维把文件写坏了不该把主控带走
	// (主控一挂,全部节点的心跳都拿到 404 ⇒ 重新注册风暴)。
	go reloadRules(ctx, configs, cmd.opts.rulesInterval, stdout)

	// ⚠️ **「已启动」这行提示必须打在预读之后** —— 它是运维的「我起来了」信号,
	// 也是测试等「可以发请求了」的信号 ⇒ 打在预读之前 ⇒ 有一段窗口里
	// 主控「已启动」却**手上没有配置** ⇒ 这段时间注册进来的节点拿不到配置。
	fmt.Fprintf(stdout, "控制面已启动: %s\n", ln.Addr())

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// reloadRules 定期重读规则文件。
//
// ⚠️ **出错只记日志** —— 旧配置继续用(见 master.ConfigStore.Reload 的说明)。
func reloadRules(ctx context.Context, cs *master.ConfigStore, interval time.Duration, stdout io.Writer) {
	if cs == nil || cs.Path() == "" {
		return
	}
	if interval <= 0 {
		interval = defaultRulesInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			reportReload(cs, stdout)
		}
	}
}

// reportReload 重读一次规则文件并把结果记到日志。
//
// ⚠️ **出错只记日志、不崩** —— 旧配置继续用(见 master.ConfigStore.Reload 的说明)。
func reportReload(cs *master.ConfigStore, stdout io.Writer) {
	changed, err := cs.Reload()
	if err != nil {
		fmt.Fprintf(stdout, "控制面: 规则文件有问题(沿用旧配置): %v\n", err)
		return
	}
	if changed {
		fmt.Fprintf(stdout, "控制面: 规则文件已更新(版本 %d)\n", cs.Snapshot().Version)
	}
}

// runAgent 跑节点侧的注册客户端。
func runAgent(ctx context.Context, cmd *command, stdout io.Writer, stderr io.Writer) error {
	a, err := agent.New(agent.Config{
		MasterURL: cmd.opts.masterURL,
		NodeID:    cmd.opts.nodeID,
		Secret:    cmd.opts.secret,
		Addr:      cmd.opts.nodeAddr,
		Version:   "control/1",
		// ⚠️ **必须接上 OnError** —— agent 自己不写日志(见 agent.Config.OnError),
		// 不接的话节点连不上主控时只会每 30s 静默重试,**运维零抓手**
		// (密钥配错 ⇒ 401/403 也是这样静默失败)。
		//
		// ⚠️ **错误文本里不回显凭据** —— agent 给的 err 已保证不含密钥/邮箱,
		// 原样打出来即可,**不要**把响应体或密钥拼进去。
		OnError: func(err error) {
			fmt.Fprintf(stderr, "控制面: 节点 %s 出错: %v\n", cmd.opts.nodeID, err)
		},
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "节点 %s 开始向 %s 注册\n", cmd.opts.nodeID, cmd.opts.masterURL)
	return a.Run(ctx)
}

// loadSecrets 读「节点名 → 密钥」表。
//
// ⚠️ **格式**:一行一个 `节点名=密钥`;# 开头是注释;空行跳过。
// ⚠️ **这个文件是凭据文件** —— 不许入库,权限自己收紧。
func loadSecrets(path string) (map[string]string, error) {
	if path == "" {
		return nil, errors.New("master 需要 -secrets-file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读密钥文件 %s 失败: %w", path, err)
	}
	out := map[string]string{}
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, sec, ok := strings.Cut(line, "=")
		id = strings.TrimSpace(id)
		sec = strings.TrimSpace(sec)
		if !ok || id == "" || sec == "" {
			return nil, fmt.Errorf("密钥文件第 %d 行不是 `节点名=密钥`", i+1)
		}
		out[id] = sec
	}
	if len(out) == 0 {
		return nil, errors.New("密钥文件里没有节点")
	}
	return out, nil
}
