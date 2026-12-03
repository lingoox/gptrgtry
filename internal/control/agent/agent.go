// Package agent 是「节点」侧:向主控注册、周期心跳。
//
// ⚠️ **它不关心主控是怎么实现的** —— 只按 internal/control 的协议发 HTTP。
package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"gptrgtry/internal/control"
)

// ErrUnknownNode 是「主控不认识这个节点」—— 收到它就要重新注册。
var ErrUnknownNode = errors.New("主控不认识这个节点")

// 退避参数。
const (
	// initialBackoff 是第一次出错后的等待。
	initialBackoff = time.Second
	// maxBackoff 是退避的上限。
	//
	// ⚠️ **必须有上限** —— 主控长时间不可用时,没有上限的退避会让等待越拉越长。
	maxBackoff = 30 * time.Second
)

// Config 是 agent 的配置。
type Config struct {
	// MasterURL 是主控的根地址(如 http://10.0.0.1:9000)。
	MasterURL string
	// NodeID 是本节点的稳定名;为空 ⇒ 取主机名。
	NodeID string
	// Secret 是注册用的密钥。
	//
	// ⚠️ **只从环境变量 / 配置文件的 ${NAME} 注入** —— 不落盘明文、不进命令行。
	Secret string
	// Addr 是本节点自己的监听地址(报给主控)。
	Addr string
	// Version 是本节点程序版本。
	Version string
	// HeartbeatInterval 是本地兜底的心跳间隔;<= 0 ⇒ 用 control.DefaultHeartbeatInterval。
	//
	// ⚠️ **主控给的间隔优先** —— 两边的时间参数必须一致,不能各说各话。
	HeartbeatInterval time.Duration
	// Metrics 是业务指标的来源;nil ⇒ 不上报。
	Metrics func() map[string]int64
	// ApplyConfig 是「把主控下发的运行参数用上」的回调;nil ⇒ 不用。
	//
	// ⚠️ **agent 不认识限流器、也不认识账号池** —— 它只管把配置交出去,
	// 怎么用由调用方决定(见 cmd/gateway 的接线)。
	// ⚠️ **返回错误 ⇒ 这次没生效** —— 本地版本号不更新,下次心跳会再试。
	ApplyConfig func(control.NodeConfig) error
	// HTTPClient 是发请求用的客户端;nil ⇒ 默认(带 10 秒超时)。
	HTTPClient *http.Client
	// Wait 是「等一会儿」的注入点;nil ⇒ 按 ctx 定时等待。
	//
	// ⚠️ 测试注入一个**立刻返回**的实现 ⇒ 不 sleep、不 flaky。
	Wait func(ctx context.Context, d time.Duration) error
	// Now 是时钟来源;nil ⇒ time.Now。
	Now func() time.Time
	// OnError 是「出错时通知调用方」的钩子;nil ⇒ 不通知。
	//
	// ⚠️ **agent 自己不写日志** —— 怎么记(日志文件 / 告警 / 丢弃)由调用方决定。
	// ⚠️ **回调必须快速返回、不要阻塞** —— 它在 agent 的主循环里被**同步**调用。
	//
	// ⚠️ **心跳的 404 不走这个钩子** —— 「主控不认识我 ⇒ 重新注册」是正常流程,不是错误。
	//
	// ⚠️ **注册路径的 404 仍会通知** —— 主控的注册端点正常只回 200/400/401/403;
	// 真回 404 说明「主控不认识这个节点名」,那是**要人介入**的部署事故,不该被静默。
	OnError func(error)
}

// Agent 是节点侧的注册客户端。
//
// ⚠️ **Run 不是并发安全的** —— 一个 Agent 只由一个 goroutine 驱动(通常是 Run)。
// ⚠️ **但导出的 Register / Heartbeat 是并发安全的** —— 它们只读配置,
// 只写 session、interval 与 configVersion(都有锁保护);applyMu 负责把
// 「比版本 → 应用 → 记版本」这一串串行化。
type Agent struct {
	cfg     Config
	client  *http.Client
	session string
	wait    func(ctx context.Context, d time.Duration) error
	now     func() time.Time

	mu       sync.Mutex
	interval time.Duration
	// configVersion 是「已经用上的配置版本号」—— 0 ⇒ 还没用过任何配置。
	//
	// ⚠️ **由 mu 保护** —— 心跳与注册可能来自不同的 goroutine。
	configVersion uint64
	// applyMu 把「比版本 → 应用 → 记版本」这一串**串行化**。
	//
	// ⚠️ **必须是独立的锁,不许复用 mu** —— `ApplyConfig` 是**调用方回调**,
	// 回调里可能反过来调 agent(比如取 metrics)⇒ 持 `mu` 去调它会**死锁**。
	//
	// ⚠️ **为什么需要它** —— 「比版本」与「记版本」之间隔着一次**任意的回调**,
	// 两步**不在同一把锁里** ⇒ 两个并发的 applySnapshot 可以**都**通过版本比较、
	// **都**去应用 ⇒ 旧的那份可能在新的之后生效(节点退回旧配置)。
	applyMu sync.Mutex
}

// New 造一个 agent。
func New(cfg Config) (*Agent, error) {
	// ⚠️ **先裁尾斜杠,再判空** —— 反过来会留一道缝:`MasterURL="/"` 能通过「非空」校验,
	// 裁完却变成空地址,最后造出一个**没有主控**的 agent。
	//
	// ⚠️ **裁掉尾斜杠** —— 否则拼出来的是 `//control/v1/nodes/register`,
	// ServeMux 会 301 重定向 ⇒ Go 客户端把 POST 降级成 GET ⇒ 主控回 405
	// ⇒ **节点永远注册不上**,而错误文本只有「主控返回状态码 405」。
	cfg.MasterURL = strings.TrimRight(cfg.MasterURL, "/")
	if cfg.MasterURL == "" {
		return nil, errors.New("agent: 必须给主控地址")
	}
	if cfg.Secret == "" {
		return nil, errors.New("agent: 必须给注册密钥")
	}
	if cfg.NodeID == "" {
		host, err := os.Hostname()
		if err != nil || host == "" {
			host = "unknown-node"
		}
		cfg.NodeID = host
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = control.DefaultHeartbeatInterval
	}
	session, err := newSessionID()
	if err != nil {
		return nil, err
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	wait := cfg.Wait
	if wait == nil {
		wait = waitCtx
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &Agent{
		cfg:      cfg,
		client:   client,
		session:  session,
		wait:     wait,
		now:      now,
		interval: cfg.HeartbeatInterval,
	}, nil
}

// SessionID 返回本次进程的 session id。
func (a *Agent) SessionID() string {
	return a.session
}

// Register 向主控注册本节点。
func (a *Agent) Register(ctx context.Context) error {
	body := control.RegisterRequest{
		NodeID:    a.cfg.NodeID,
		SessionID: a.session,
		Addr:      a.cfg.Addr,
		Version:   a.cfg.Version,
		StartedAt: a.now().UTC(),
		Metrics:   a.metrics(),
	}
	var resp control.RegisterResponse
	if err := a.post(ctx, control.PathRegister, body, &resp); err != nil {
		return err
	}
	// ⚠️ **主控给的心跳间隔优先于本地的** —— 主控说了算。
	if resp.HeartbeatIntervalSeconds > 0 {
		a.mu.Lock()
		a.interval = time.Duration(resp.HeartbeatIntervalSeconds) * time.Second
		a.mu.Unlock()
	}
	// ⚠️ **注册响应也带配置** —— 节点刚起来就该用主控的配置。
	a.applySnapshot(resp.Config)
	return nil
}

// Heartbeat 报一次心跳。
func (a *Agent) Heartbeat(ctx context.Context) error {
	body := control.HeartbeatRequest{
		NodeID:    a.cfg.NodeID,
		SessionID: a.session,
		Metrics:   a.metrics(),
	}
	var resp control.HeartbeatResponse
	if err := a.post(ctx, control.PathHeartbeat, body, &resp); err != nil {
		return err
	}
	// ⚠️ **心跳响应是配置的主通道** —— 每次心跳比一次版本,大的才应用。
	a.applySnapshot(resp.Config)
	return nil
}

// Run 注册 + 周期心跳,直到 ctx 被取消。
//
// ⚠️ **这是节点侧唯一的长期循环** —— 它负责:
//   - 启动时注册;
//   - 之后每个心跳间隔心跳一次;
//   - 主控不认识我们(404)⇒ **重新注册**;
//   - 出错 ⇒ **指数退避**重试(有上限),不许把主控打爆。
func (a *Agent) Run(ctx context.Context) error {
	registered := false
	backoff := initialBackoff
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !registered {
			err := a.Register(ctx)
			if err != nil {
				// ⚠️ **出错要通知调用方** —— 否则节点连不上主控时会每 30s 静默重试,
				// 运维零抓手(密钥配错 ⇒ 401/403 也是这样静默失败)。
				a.reportError(err)
				if werr := a.wait(ctx, backoff); werr != nil {
					return werr
				}
				backoff = nextBackoff(backoff)
				continue
			}
			registered = true
			backoff = initialBackoff
		} else {
			err := a.Heartbeat(ctx)
			if errors.Is(err, ErrUnknownNode) {
				// ⚠️ **主控重启了(或我们换了节点名)** —— 下一轮重新注册。
				// ⚠️ **版本号一并清零** —— 主控重启后它的版本从 1 重新开始,
				// 不清零的话节点会永远拒绝新版本(见方案的 D3)。
				a.resetConfigVersion()
				registered = false
				continue
			}
			if err != nil {
				// ⚠️ **出错要通知调用方** —— 同上。
				a.reportError(err)
				if werr := a.wait(ctx, backoff); werr != nil {
					return werr
				}
				backoff = nextBackoff(backoff)
				continue
			}
			backoff = initialBackoff
		}
		if werr := a.wait(ctx, a.currentInterval()); werr != nil {
			return werr
		}
	}
}

// reportError 把错误交给调用方。
//
// ⚠️ **agent 自己不写日志** —— 怎么记由调用方决定(见 Config.OnError)。
// ⚠️ **404 不走这里** —— 重新注册是正常流程,不是错误。
func (a *Agent) reportError(err error) {
	if a.cfg.OnError == nil || err == nil {
		return
	}
	a.cfg.OnError(err)
}

// currentInterval 读当前生效的心跳间隔。
func (a *Agent) currentInterval() time.Duration {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.interval
}

// metrics 取业务指标;没有来源就返回 nil。
//
// ⚠️ **例外:config_version 一定会带上** —— 即使没有业务指标来源,
// 返回的也是一张**只含 config_version** 的 map(不是 nil)——
// 主控要靠这个键看见节点到底用上没。
func (a *Agent) metrics() map[string]int64 {
	var m map[string]int64
	if a.cfg.Metrics != nil {
		m = a.cfg.Metrics()
	}
	// ⚠️ **自己加的键不能污染调用方的 map** —— 调用方可能复用同一张 map。
	out := make(map[string]int64, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	// ⚠️ **config_version 让主控看得见「这个节点到底用上没」** ——
	// 节点没应用(没有回调 / 应用失败)时它就停在旧版本甚至 0。
	out["config_version"] = int64(a.currentConfigVersion())
	return out
}

// applySnapshot 处理一份来自主控的配置快照。
//
// ⚠️ **只接受版本号更大的** —— 乱序到达的旧配置必须丢掉(见 control.Newer)。
// ⚠️ **version=0 不应用** —— 那表示「主控没有配置」。
// ⚠️ **应用失败 ⇒ 版本号不更新** ⇒ 下次心跳会再试;失败要走 OnError。
//
// ⚠️ **整串必须串行化(applyMu)** —— 「比版本 → 应用 → 记版本」是一个**整体**:
// 不然两个并发调用可以**都**通过版本比较、都去应用 ⇒ **旧配置后到先赢**。
// ⇒ **不许复用 mu** —— ApplyConfig 是调用方回调,回调里可能反过来调 agent。
func (a *Agent) applySnapshot(s *control.ConfigSnapshot) {
	if s == nil || s.Version == 0 {
		return
	}
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	if !control.Newer(s.Version, a.currentConfigVersion()) {
		return
	}
	if a.cfg.ApplyConfig == nil {
		// ⚠️ **没有回调就不记版本** —— 记了等于骗主控「已经生效了」,
		// 主控从节点的 config_version 就看不出来这个节点根本没在用配置。
		return
	}
	if err := a.cfg.ApplyConfig(s.Config); err != nil {
		a.reportError(fmt.Errorf("agent: 应用主控下发的配置失败: %w", err))
		return
	}
	a.setConfigVersion(s.Version)
}

// currentConfigVersion 读当前已生效的配置版本号。
func (a *Agent) currentConfigVersion() uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.configVersion
}

// setConfigVersion 记下已生效的配置版本号。
func (a *Agent) setConfigVersion(v uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.configVersion = v
}

// resetConfigVersion 把已生效的配置版本号清零。
//
// ⚠️ **只在「主控不认识我们」时调用** —— 那意味着主控重启过,
// 它的版本号从 1 重新开始 ⇒ 不清零的话节点会永远拒绝新版本(见方案的 D3)。
//
// ⚠️ **必须与 applySnapshot 同一把锁(applyMu)** —— 否则「归零」可能插在
// 「比版本 → 应用 → 记版本」的中间 ⇒ 刚应用完的版本号被抹掉。
func (a *Agent) resetConfigVersion() {
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.configVersion = 0
}

// post 发一次请求。
func (a *Agent) post(ctx context.Context, path string, body, out any) error {
	buf, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("agent: 编码请求体失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.MasterURL+path, bytes.NewReader(buf))
	if err != nil {
		return fmt.Errorf("agent: 造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	// ⚠️ **密钥只在请求头里** —— 不进 URL、不进 body、不进日志、不进错误文本。
	req.Header.Set("Authorization", "Bearer "+a.cfg.Secret)
	resp, err := a.client.Do(req)
	if err != nil {
		return fmt.Errorf("agent: 请求主控失败: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrUnknownNode
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("agent: 主控拒绝了请求(状态码 %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// ⚠️ **不回显响应体** —— 主控的响应体不该被原样带回错误文本。
		return fmt.Errorf("agent: 主控返回状态码 %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("agent: 解析主控响应失败: %w", err)
	}
	return nil
}

// newSessionID 生成一个随机的 session id。
func newSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("agent: 生成 session id 失败: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// nextBackoff 把退避翻倍(有上限)。
func nextBackoff(cur time.Duration) time.Duration {
	next := cur * 2
	if next > maxBackoff {
		return maxBackoff
	}
	return next
}

// waitCtx 按 ctx 定时等待。
func waitCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
