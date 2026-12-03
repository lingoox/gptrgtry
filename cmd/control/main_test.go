package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/control"
	"gptrgtry/internal/control/master"
)

// 测试里用的占位密钥 —— **不许出现任何真实凭据**。
const (
	testSecret = "test-control-secret"
	testNodeID = "node-a"
)

// notifyWriter 是一个「写完就通知」的 writer。
//
// ⚠️ **为什么不用 time.Sleep 轮询** —— 睡固定时长是 flaky 的根源:
// 机器慢一点就超时、快一点就白等。这里的做法是:被测代码一写,我们就醒。
type notifyWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
	ch  chan struct{}
}

func newNotifyWriter() *notifyWriter {
	return &notifyWriter{ch: make(chan struct{}, 1)}
}

func (w *notifyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.buf.Write(p)
	select {
	case w.ch <- struct{}{}:
	default:
	}
	return n, err
}

// String 返回已经写进去的全部内容。
func (w *notifyWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// waitFor 等到内容满足条件为止,返回那时的全部内容。
//
// ⚠️ **超时是兜底,不是等待手段** —— 正常路径全靠 channel 唤醒。
func (w *notifyWriter) waitFor(t *testing.T, timeout time.Duration, what string, cond func(string) bool) string {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		if s := w.String(); cond(s) {
			return s
		}
		select {
		case <-w.ch:
		case <-deadline.C:
			t.Fatalf("超时(%s):等不到条件成立,当前内容=%q", what, w.String())
			return ""
		}
	}
}

// agentCommand 造一条 agent 子命令。
func agentCommand(masterURL, nodeID, secret string) *command {
	return &command{name: cmdAgent, opts: options{
		masterURL: masterURL,
		nodeID:    nodeID,
		secret:    secret,
		nodeAddr:  "127.0.0.1:9100",
	}}
}

// ─────────────────────────────────────────────────────────────
// T51.14 · 端到端:master 起真服务器 + agent 注册进去
// ─────────────────────────────────────────────────────────────

// TestT51_14_Agent注册进主控_主控列表里有它且状态健康 是 T51.14。
//
// ⚠️ **用 httptest 起临时端口** —— 不占固定端口,测试能并行、不会撞上正在跑的服务。
func TestT51_14_Agent注册进主控_主控列表里有它且状态健康(t *testing.T) {
	reg, err := master.New(master.Options{
		HeartbeatInterval: time.Second,
		TTL:               30 * time.Second,
		Grace:             30 * time.Second,
	})
	if err != nil {
		t.Fatalf("造节点目录失败: %v", err)
	}
	inner := master.NewServer(reg, map[string]string{testNodeID: testSecret}).Handler()

	// ⚠️ **注册事件用 channel 通知** —— 不用轮询列表去猜「注册上了没」。
	registered := make(chan struct{})
	var once sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inner.ServeHTTP(w, r)
		if r.Method == http.MethodPost && r.URL.Path == control.PathRegister {
			once.Do(func() { close(registered) })
		}
	}))
	defer srv.Close()

	stdout := newNotifyWriter()
	stderr := newNotifyWriter()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runAgent(ctx, agentCommand(srv.URL, testNodeID, testSecret), stdout, stderr)
	}()

	select {
	case <-registered:
	case <-time.After(10 * time.Second):
		t.Fatalf("超时:节点没有注册上;stderr=%q", stderr.String())
	}

	// 主控的节点列表里应当有这个节点,且状态是 healthy。
	req, err := http.NewRequest(http.MethodGet, srv.URL+control.PathNodes, nil)
	if err != nil {
		t.Fatalf("造请求失败: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testSecret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("查节点列表失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("查节点列表返回状态码 %d", resp.StatusCode)
	}
	var list control.NodeListResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatalf("解析节点列表失败: %v", err)
	}
	if len(list.Nodes) != 1 {
		t.Fatalf("主控列表里应有 1 个节点,实际 %d 个", len(list.Nodes))
	}
	got := list.Nodes[0]
	if got.NodeID != testNodeID {
		t.Fatalf("节点名不对: 期望 %q,实际 %q", testNodeID, got.NodeID)
	}
	if got.State != control.StateHealthy {
		t.Fatalf("状态不对: 期望 %q,实际 %q", control.StateHealthy, got.State)
	}
	if got.Version != "control/1" {
		t.Fatalf("版本不对: 期望 %q,实际 %q", "control/1", got.Version)
	}
	if got.Addr != "127.0.0.1:9100" {
		t.Fatalf("节点地址不对: 期望 %q,实际 %q", "127.0.0.1:9100", got.Addr)
	}
	// stdout 上应当有一句「开始注册」。
	out := stdout.waitFor(t, 5*time.Second, "stdout 上出现注册提示", func(s string) bool {
		return strings.Contains(s, "开始向")
	})
	if !strings.Contains(out, testNodeID) {
		t.Fatalf("stdout 上的提示里没有节点名: %q", out)
	}
	// 走到这一步为止,stderr 上不该有出错行。
	if s := stderr.String(); strings.Contains(s, "出错") {
		t.Fatalf("正常流程不该有出错行: %q", s)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("超时:agent 没有退出")
	}
}

// TestT51_14_节点名与密钥不匹配时主控回403 覆盖 Task 1 定下的那条护栏。
func TestT51_14_节点名与密钥不匹配时主控回403(t *testing.T) {
	reg, err := master.New(master.Options{})
	if err != nil {
		t.Fatalf("造节点目录失败: %v", err)
	}
	srv := httptest.NewServer(master.NewServer(reg, map[string]string{testNodeID: testSecret}).Handler())
	defer srv.Close()

	// 拿 node-a 的密钥,却自称 node-b ⇒ 主控必须拒绝。
	stderr := newNotifyWriter()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		_ = runAgent(ctx, agentCommand(srv.URL, "node-b", testSecret), newNotifyWriter(), stderr)
	}()

	out := stderr.waitFor(t, 10*time.Second, "stderr 上出现 403 的出错行", func(s string) bool {
		return strings.Contains(s, "出错")
	})
	if !strings.Contains(out, "403") {
		t.Fatalf("出错行里应说明状态码 403,实际: %q", out)
	}
	if strings.Contains(out, testSecret) {
		t.Fatalf("出错行里不许出现密钥: %q", out)
	}
}

// TestRunMaster_起真服务器 能被健康检查打到 —— 覆盖 master 那条装配路径。
func TestRunMaster_起真服务器(t *testing.T) {
	dir := t.TempDir()
	secretsFile := filepath.Join(dir, "control.secrets")
	body := "# 注释\n\n" + testNodeID + "=" + testSecret + "\n"
	if err := os.WriteFile(secretsFile, []byte(body), 0o600); err != nil {
		t.Fatalf("写密钥文件失败: %v", err)
	}

	stdout := newNotifyWriter()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runMaster(ctx, &command{name: cmdMaster, opts: options{
			// ⚠️ **端口写 0** —— 让内核给一个临时端口,测试不撞固定端口。
			addr:        "127.0.0.1:0",
			secretsFile: secretsFile,
		}}, stdout)
	}()

	out := stdout.waitFor(t, 10*time.Second, "stdout 上出现启动提示", func(s string) bool {
		return strings.Contains(s, "控制面已启动")
	})
	addr := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(out), "控制面已启动:"))
	if addr == "" || !strings.Contains(addr, ":") {
		t.Fatalf("启动提示里没有可用的地址: %q", out)
	}
	resp, err := http.Get("http://" + addr + control.PathHealth)
	if err != nil {
		t.Fatalf("健康检查失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("健康检查返回状态码 %d", resp.StatusCode)
	}
	var health struct {
		Status string `json:"status"`
		Nodes  int    `json:"nodes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&health); err != nil {
		t.Fatalf("解析健康检查响应失败: %v", err)
	}
	if health.Status != "ok" {
		t.Fatalf("健康状态不对: %q", health.Status)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("主控退出时报错: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("超时:主控没有退出")
	}
}

// ─────────────────────────────────────────────────────────────
// T51.15 · agent 出错的可见性
// ─────────────────────────────────────────────────────────────

// TestT51_15_注册路径回500时stderr有出错行 是 T51.15 的主用例。
//
// ⚠️ **核心诉求**:节点连不上主控时**不许静默重试** —— 运维要在 stderr 上看得见。
func TestT51_15_注册路径回500时stderr有出错行(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == control.PathRegister {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	stdout := newNotifyWriter()
	stderr := newNotifyWriter()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runAgent(ctx, agentCommand(srv.URL, testNodeID, testSecret), stdout, stderr)
	}()

	out := stderr.waitFor(t, 10*time.Second, "stderr 上出现出错行", func(s string) bool {
		return strings.Contains(s, "出错")
	})
	if !strings.Contains(out, "500") {
		t.Fatalf("出错行里应说明状态码 500,实际: %q", out)
	}
	// ⚠️ **出错行里一个字都不许有密钥**。
	if strings.Contains(out, testSecret) {
		t.Fatalf("出错行里出现了密钥: %q", out)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("超时:agent 没有退出")
	}
}

// TestT51_15_心跳404不算错 是 T51.15 的对照用例。
//
// ⚠️ **404 是「主控不认识我 ⇒ 请重新注册」的正常流程** —— 不该报错。
// ⚠️ 用例要能区分这两条路径(注册 500 ⇒ 报错;心跳 404 ⇒ 不报错)。
func TestT51_15_心跳404不算错(t *testing.T) {
	heartbeats := make(chan struct{}, 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case control.PathRegister:
			w.Header().Set("Content-Type", "application/json")
			// ⚠️ **心跳间隔给 1 秒** —— 测试不用等默认的 10 秒。
			_ = json.NewEncoder(w).Encode(control.RegisterResponse{
				NodeID:                   testNodeID,
				HeartbeatIntervalSeconds: 1,
				TTLSeconds:               30,
			})
		case control.PathHeartbeat:
			select {
			case heartbeats <- struct{}{}:
			default:
			}
			// 404 = 「请重新注册」—— 正常流程,不是错误。
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	stdout := newNotifyWriter()
	stderr := newNotifyWriter()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runAgent(ctx, agentCommand(srv.URL, testNodeID, testSecret), stdout, stderr)
	}()

	select {
	case <-heartbeats:
	case <-time.After(20 * time.Second):
		t.Fatalf("超时:没有收到心跳请求;stderr=%q", stderr.String())
	}
	// ⚠️ **收到心跳且心跳是 404 之后** —— stderr 上仍不该有出错行。
	if s := stderr.String(); strings.Contains(s, "出错") {
		t.Fatalf("心跳 404 是正常流程,不该报错: %q", s)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("超时:agent 没有退出")
	}
}

// ─────────────────────────────────────────────────────────────
// 命令行口径(与 cmd/gateway 同一套)
// ─────────────────────────────────────────────────────────────

// TestExitCode_命令行口径 覆盖退出码 0 / 1 / 2 各自的情形。
func TestExitCode_命令行口径(t *testing.T) {
	cases := []struct {
		name     string
		args     []string
		want     int
		wantText string
	}{
		{
			name:     "没给子命令 ⇒ 用法错误 2",
			args:     nil,
			want:     2,
			wantText: "用法:",
		},
		{
			name:     "未知子命令 ⇒ 1(不是 2)",
			args:     []string{"bogus"},
			want:     1,
			wantText: "未知子命令",
		},
		{
			// ⚠️ **子命令必须在开关前面** —— `control -addr=... master` 会把
			// `-addr=...` 当成子命令 ⇒ 报「未知子命令」。
			name:     "开关写在子命令前面 ⇒ 1",
			args:     []string{"-addr=127.0.0.1:9000", "master"},
			want:     1,
			wantText: "未知子命令",
		},
		{
			name:     "未知开关 ⇒ 1",
			args:     []string{"master", "-nope=1"},
			want:     1,
			wantText: "flag provided but not defined",
		},
		{
			name:     "master 不认 agent 的 -secret ⇒ 1",
			args:     []string{"master", "-secret=x"},
			want:     1,
			wantText: "flag provided but not defined",
		},
		{
			name:     "agent 不认 master 的 -secrets-file ⇒ 1",
			args:     []string{"agent", "-secrets-file=x"},
			want:     1,
			wantText: "flag provided but not defined",
		},
		{
			name:     "-h ⇒ 2",
			args:     []string{"master", "-h"},
			want:     2,
			wantText: "Usage of control",
		},
		{
			name:     "agent 缺主控地址 ⇒ 1",
			args:     []string{"agent", "-secret=" + testSecret},
			want:     1,
			wantText: "必须给主控地址",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout := newNotifyWriter()
			stderr := newNotifyWriter()
			code := exitCode(tc.args, stdout, stderr)
			if code != tc.want {
				t.Fatalf("退出码不对: 期望 %d,实际 %d;stderr=%q", tc.want, code, stderr.String())
			}
			if tc.wantText != "" && !strings.Contains(stderr.String(), tc.wantText) {
				t.Fatalf("stderr 里没有 %q: %q", tc.wantText, stderr.String())
			}
		})
	}
}

// TestExitCode_成功时是0 验证「run 返回 nil ⇒ 退出码 0」这条路径。
//
// ⚠️ **exitCode 自己的 ctx 来自信号** —— 测试里没法取消它,
// 所以这里直接调 run(ctx),用我们自己的 ctx 让主控优雅退出。
func TestExitCode_成功时是0(t *testing.T) {
	dir := t.TempDir()
	secretsFile := filepath.Join(dir, "control.secrets")
	if err := os.WriteFile(secretsFile, []byte(testNodeID+"="+testSecret+"\n"), 0o600); err != nil {
		t.Fatalf("写密钥文件失败: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 立刻取消 ⇒ runMaster 走「优雅退出」分支 ⇒ 返回 nil。
	stdout := newNotifyWriter()
	stderr := newNotifyWriter()
	err := run(ctx, &command{name: cmdMaster, opts: options{
		addr:        "127.0.0.1:0",
		secretsFile: secretsFile,
	}}, stdout, stderr)
	if err != nil {
		t.Fatalf("主控退出应返回 nil,实际 %v", err)
	}
}

// ─────────────────────────────────────────────────────────────
// loadSecrets
// ─────────────────────────────────────────────────────────────

// TestLoadSecrets_跳过注释与空行 覆盖 loadSecrets 的第一条口径。
func TestLoadSecrets_跳过注释与空行(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "control.secrets")
	body := "# 这是注释\n" +
		"\n" +
		"   \n" +
		"node-a=" + testSecret + "\n" +
		"#node-b=another-secret\n" +
		"node-c=second-secret\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("写密钥文件失败: %v", err)
	}
	got, err := loadSecrets(path)
	if err != nil {
		t.Fatalf("读密钥文件失败: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("应有 2 个节点,实际 %d 个: %v", len(got), got)
	}
	if got[testNodeID] != testSecret {
		t.Fatalf("node-a 的密钥不对: %q", got[testNodeID])
	}
	if got["node-c"] != "second-secret" {
		t.Fatalf("node-c 的密钥不对: %q", got["node-c"])
	}
	if _, ok := got["node-b"]; ok {
		t.Fatal("注释掉的行不该进表")
	}
}

// TestLoadSecrets_格式不对要报错 覆盖 loadSecrets 的第二条口径。
func TestLoadSecrets_格式不对要报错(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"没有等号", "node-a\n", "第 1 行"},
		{"节点名为空", "=" + testSecret + "\n", "第 1 行"},
		{"密钥为空", "node-a=\n", "第 1 行"},
		{"行号要指出来", "# 注释\nnode-a=" + testSecret + "\n坏行\n", "第 3 行"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "control.secrets")
			if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
				t.Fatalf("写密钥文件失败: %v", err)
			}
			_, err := loadSecrets(path)
			if err == nil {
				t.Fatal("格式不对的行应当报错")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误里应含 %q,实际: %v", tc.want, err)
			}
			// ⚠️ **错误文本里不许有密钥**。
			if strings.Contains(err.Error(), testSecret) {
				t.Fatalf("错误文本里出现了密钥: %v", err)
			}
		})
	}
}

// TestLoadSecrets_空文件报错 覆盖 loadSecrets 的第三条口径。
func TestLoadSecrets_空文件报错(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "control.secrets")
	if err := os.WriteFile(path, []byte("# 只有注释\n\n"), 0o600); err != nil {
		t.Fatalf("写密钥文件失败: %v", err)
	}
	_, err := loadSecrets(path)
	if err == nil {
		t.Fatal("空文件应当报错")
	}
	if !strings.Contains(err.Error(), "密钥文件里没有节点") {
		t.Fatalf("错误文案不对: %v", err)
	}
}

// TestLoadSecrets_没给路径 覆盖「必须给 -secrets-file」这条。
func TestLoadSecrets_没给路径(t *testing.T) {
	_, err := loadSecrets("")
	if err == nil {
		t.Fatal("没给路径应当报错")
	}
	if !strings.Contains(err.Error(), "-secrets-file") {
		t.Fatalf("错误文案不对: %v", err)
	}
}

// TestLoadSecrets_文件不存在 覆盖读文件失败的分支。
func TestLoadSecrets_文件不存在(t *testing.T) {
	_, err := loadSecrets(filepath.Join(t.TempDir(), "不存在.conf"))
	if err == nil {
		t.Fatal("文件不存在应当报错")
	}
	if !strings.Contains(err.Error(), "读密钥文件") {
		t.Fatalf("错误文案不对: %v", err)
	}
}

// ─────────────────────────────────────────────────────────────
// 配置文件
// ─────────────────────────────────────────────────────────────

// TestParseCommand_读配置文件 验证 `-config path master` 与 ${NAME} 展开。
func TestParseCommand_读配置文件(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "control.conf")
	body := "# master 的配置\n" +
		"-addr=127.0.0.1:19000\n" +
		"-secrets-file=" + filepath.Join(dir, "control.secrets") + "\n" +
		"-heartbeat-interval=5s\n" +
		"-ttl=20s\n"
	if err := os.WriteFile(conf, []byte(body), 0o600); err != nil {
		t.Fatalf("写配置文件失败: %v", err)
	}
	cmd, err := parseCommand([]string{"-config", conf, "master"}, os.Stderr)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if cmd.name != cmdMaster {
		t.Fatalf("子命令不对: %q", cmd.name)
	}
	if cmd.opts.addr != "127.0.0.1:19000" {
		t.Fatalf("addr 不对: %q", cmd.opts.addr)
	}
	if cmd.opts.interval != 5*time.Second || cmd.opts.ttl != 20*time.Second {
		t.Fatalf("时间参数不对: %v / %v", cmd.opts.interval, cmd.opts.ttl)
	}
}

// TestParseCommand_配置文件的密钥走环境变量 验证 ${NAME} 展开。
func TestParseCommand_配置文件的密钥走环境变量(t *testing.T) {
	t.Setenv("CONTROL_TEST_SECRET", testSecret)
	dir := t.TempDir()
	conf := filepath.Join(dir, "control.conf")
	body := "-master=http://127.0.0.1:19000\n" +
		"-node-id=node-a\n" +
		"-secret=${CONTROL_TEST_SECRET}\n"
	if err := os.WriteFile(conf, []byte(body), 0o600); err != nil {
		t.Fatalf("写配置文件失败: %v", err)
	}
	cmd, err := parseCommand([]string{"-config", conf, "agent"}, os.Stderr)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if cmd.opts.secret != testSecret {
		t.Fatalf("密钥没展开对: %q", cmd.opts.secret)
	}
	if cmd.opts.nodeID != testNodeID {
		t.Fatalf("节点名不对: %q", cmd.opts.nodeID)
	}
}

// TestParseCommand_命令行覆盖配置文件 验证「文件参数在前、命令行在后」。
func TestParseCommand_命令行覆盖配置文件(t *testing.T) {
	dir := t.TempDir()
	conf := filepath.Join(dir, "control.conf")
	if err := os.WriteFile(conf, []byte("-addr=127.0.0.1:19000\n"), 0o600); err != nil {
		t.Fatalf("写配置文件失败: %v", err)
	}
	cmd, err := parseCommand([]string{"-config", conf, "master", "-addr=127.0.0.1:19001"}, os.Stderr)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if cmd.opts.addr != "127.0.0.1:19001" {
		t.Fatalf("命令行该覆盖配置文件: %q", cmd.opts.addr)
	}
}

// TestParseCommand_两个子命令各用各的开关表 直接盯住 parseCommand 的分支。
func TestParseCommand_两个子命令各用各的开关表(t *testing.T) {
	// master 不认 -secret。
	if _, err := parseCommand([]string{"master", "-secret=x"}, os.Stderr); err == nil {
		t.Fatal("master 不该认 -secret")
	}
	// agent 不认 -secrets-file。
	if _, err := parseCommand([]string{"agent", "-secrets-file=x"}, os.Stderr); err == nil {
		t.Fatal("agent 不该认 -secrets-file")
	}
	// 但各自的开关是认的。
	cmd, err := parseCommand([]string{"master", "-addr=127.0.0.1:19002"}, os.Stderr)
	if err != nil {
		t.Fatalf("master 应认 -addr: %v", err)
	}
	if cmd.opts.addr != "127.0.0.1:19002" {
		t.Fatalf("addr 不对: %q", cmd.opts.addr)
	}
}
