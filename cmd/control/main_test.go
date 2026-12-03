package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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

// ─────────────────────────────────────────────────────────────
// P5-2 Task 1 · 配置下发(主控侧)
// ─────────────────────────────────────────────────────────────

// postMaster 发一个 JSON 请求到主控(带注册密钥),返回状态码与响应体。
func postMaster(t *testing.T, addr string, path string, body any) (int, string) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("json.Marshal 失败: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+path, strings.NewReader(string(raw)))
	if err != nil {
		t.Fatalf("NewRequest 失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+testSecret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求 %s 失败: %v", path, err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读响应体失败: %v", err)
	}
	return resp.StatusCode, string(out)
}

// startMaster 起一个真的主控,返回它的监听地址与 stdout。
//
// ⚠️ **端口写 0** —— 让内核给临时端口,测试不撞固定端口。
func startMaster(t *testing.T, opts options) (string, *notifyWriter) {
	t.Helper()
	opts.addr = "127.0.0.1:0"
	stdout := newNotifyWriter()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runMaster(ctx, &command{name: cmdMaster, opts: opts}, stdout)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Error("超时:主控没有退出")
		}
	})
	out := stdout.waitFor(t, 10*time.Second, "stdout 上出现启动提示", func(s string) bool {
		return strings.Contains(s, "控制面已启动")
	})
	addr := masterAddrFrom(out)
	if addr == "" {
		t.Fatalf("启动提示里没有可用的地址: %q", out)
	}
	return addr, stdout
}

// masterAddrFrom 从 stdout 里抠出主控的监听地址。
//
// ⚠️ **不能对整段输出直接 TrimPrefix** —— 给了 -rules-file 时,「规则文件已更新」
// 那行会打在「控制面已启动」**之前**(预读在前,见 runMaster)⇒
// 整段输出的开头并不是「控制面已启动:」。
func masterAddrFrom(out string) string {
	const mark = "控制面已启动:"
	idx := strings.Index(out, mark)
	if idx < 0 {
		return ""
	}
	rest := out[idx+len(mark):]
	if nl := strings.IndexAny(rest, "\r\n"); nl >= 0 {
		rest = rest[:nl]
	}
	return strings.TrimSpace(rest)
}

// writeMasterSecrets 写一份密钥文件(**占位密钥**)。
func writeMasterSecrets(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "control.secrets")
	if err := os.WriteFile(path, []byte(testNodeID+"="+testSecret+"\n"), 0o600); err != nil {
		t.Fatalf("写密钥文件失败: %v", err)
	}
	return path
}

// TestT52_7_主控没给规则文件就不下发 是 T52.7 的命令行侧用例。
//
// ⚠️ **没给 -rules-file ⇒ 一个字节都不许下发** —— 节点保持自己的本地设置。
func TestT52_7_主控没给规则文件就不下发(t *testing.T) {
	dir := t.TempDir()
	addr, _ := startMaster(t, options{secretsFile: writeMasterSecrets(t, dir)})

	code, body := postMaster(t, addr, control.PathRegister,
		control.RegisterRequest{NodeID: testNodeID, SessionID: "sess-1"})
	if code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}
	var resp control.RegisterResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("注册响应不是合法 JSON: %v(体=%s)", err, body)
	}
	if resp.Config != nil {
		t.Fatalf("没给 -rules-file 时不该下发配置,实际: %+v", resp.Config)
	}
}

// TestT52_8_主控按规则文件下发并热更新 是 T52.8 的命令行侧用例。
//
// ⚠️ **改文件 ⇒ 版本号 +1 ⇒ 快照跟着变** —— 这就是「各节点热生效」的主控那一半。
// 节点侧收到新版本会不会应用,那是 Task 2 的地盘。
func TestT52_8_主控按规则文件下发并热更新(t *testing.T) {
	dir := t.TempDir()
	rulesFile := filepath.Join(dir, "rules.json")
	if err := os.WriteFile(rulesFile, []byte(`{"concurrency":4,"rate":2.5,"burst":8}`), 0o600); err != nil {
		t.Fatalf("写规则文件失败: %v", err)
	}
	addr, stdout := startMaster(t, options{
		secretsFile:   writeMasterSecrets(t, dir),
		rulesFile:     rulesFile,
		rulesInterval: 20 * time.Millisecond,
	})

	// 注册响应里就应当带着配置(主控一启动就加载,不用等一个心跳周期)。
	code, body := postMaster(t, addr, control.PathRegister,
		control.RegisterRequest{NodeID: testNodeID, SessionID: "sess-1"})
	if code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}
	var reg control.RegisterResponse
	if err := json.Unmarshal([]byte(body), &reg); err != nil {
		t.Fatalf("注册响应不是合法 JSON: %v(体=%s)", err, body)
	}
	if reg.Config == nil {
		t.Fatalf("注册响应里没有配置快照(体=%s)", body)
	}
	if reg.Config.Version != 1 {
		t.Fatalf("配置版本 = %d, 期望 1", reg.Config.Version)
	}
	if reg.Config.Config.Concurrency != 4 || reg.Config.Config.Rate != 2.5 {
		t.Fatalf("配置内容不对: %+v", reg.Config.Config)
	}

	// ⚠️ **改规则文件 ⇒ 主控重读 ⇒ 版本号 +1**。
	if err := os.WriteFile(rulesFile, []byte(`{"concurrency":9}`), 0o600); err != nil {
		t.Fatalf("改规则文件失败: %v", err)
	}
	stdout.waitFor(t, 10*time.Second, "stdout 上出现「规则文件已更新(版本 2)」", func(s string) bool {
		return strings.Contains(s, "版本 2")
	})

	code, body = postMaster(t, addr, control.PathHeartbeat,
		control.HeartbeatRequest{NodeID: testNodeID, SessionID: "sess-1"})
	if code != http.StatusOK {
		t.Fatalf("心跳状态码 = %d, 期望 200(体=%s)", code, body)
	}
	var hb control.HeartbeatResponse
	if err := json.Unmarshal([]byte(body), &hb); err != nil {
		t.Fatalf("心跳响应不是合法 JSON: %v(体=%s)", err, body)
	}
	if hb.Config == nil {
		t.Fatalf("心跳响应里没有配置快照(体=%s)", body)
	}
	if hb.Config.Version != 2 {
		t.Fatalf("配置版本 = %d, 期望 2", hb.Config.Version)
	}
	// ⚠️ **全量替换** —— 新文件只写了 concurrency,其余都该回到零值。
	if hb.Config.Config.Concurrency != 9 {
		t.Fatalf("并发数 = %d, 期望 9", hb.Config.Config.Concurrency)
	}
	if hb.Config.Config.Rate != 0 || hb.Config.Config.Burst != 0 {
		t.Fatalf("配置应当整体替换,不该保留旧值: %+v", hb.Config.Config)
	}
}

// TestT52_8_规则文件写坏了只记日志不崩 是 T52.8 的对照用例。
//
// ⚠️ **主控不能因为运维写坏一个文件就挂掉** —— 主控一挂,
// 全部节点的心跳都拿到 404 ⇒ 重新注册风暴。
func TestT52_8_规则文件写坏了只记日志不崩(t *testing.T) {
	dir := t.TempDir()
	rulesFile := filepath.Join(dir, "rules.json")
	if err := os.WriteFile(rulesFile, []byte(`{"concurrency":4}`), 0o600); err != nil {
		t.Fatalf("写规则文件失败: %v", err)
	}
	addr, stdout := startMaster(t, options{
		secretsFile:   writeMasterSecrets(t, dir),
		rulesFile:     rulesFile,
		rulesInterval: 20 * time.Millisecond,
	})

	// ⚠️ **先注册上** —— 心跳要认 session_id,不注册的话心跳只会拿到 404,
	// 后面「沿用旧配置」就无从验证。
	if code, body := postMaster(t, addr, control.PathRegister,
		control.RegisterRequest{NodeID: testNodeID, SessionID: "sess-1"}); code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}

	// 写坏文件。
	if err := os.WriteFile(rulesFile, []byte(`{"concurrency": 这不是 JSON`), 0o600); err != nil {
		t.Fatalf("改坏规则文件失败: %v", err)
	}
	out := stdout.waitFor(t, 10*time.Second, "stdout 上出现规则文件出错的提示", func(s string) bool {
		return strings.Contains(s, "规则文件有问题")
	})
	if !strings.Contains(out, "沿用旧配置") {
		t.Fatalf("出错提示里应当说明沿用旧配置: %q", out)
	}

	// ⚠️ **主控还活着** —— 心跳照常回,而且带回的还是**旧配置**。
	code, body := postMaster(t, addr, control.PathHeartbeat,
		control.HeartbeatRequest{NodeID: testNodeID, SessionID: "sess-1"})
	if code != http.StatusNotFound && code != http.StatusOK {
		t.Fatalf("主控不该挂,心跳状态码 = %d(体=%s)", code, body)
	}
	if code == http.StatusOK {
		var hb control.HeartbeatResponse
		if err := json.Unmarshal([]byte(body), &hb); err != nil {
			t.Fatalf("心跳响应不是合法 JSON: %v(体=%s)", err, body)
		}
		if hb.Config == nil || hb.Config.Version != 1 || hb.Config.Config.Concurrency != 4 {
			t.Fatalf("应当沿用旧配置(版本 1、并发 4),实际: %+v", hb.Config)
		}
	}
}

// TestT52_9_命令行开关名与值被认出来 是 I-2 的用例。
//
// ⚠️ **必须真的走 parseCommand** —— 直接构造 options{} 结构体是**绕开 flag 解析**的,
// 开关名写错了(比如把 `-rules-file` 写成 `-rulesfiles`)也没有任何测试会发现。
//
// ⚠️ **「开关名 + 值」两条都要钉死** —— 只钉值不钉名,换个名字照样全绿。
func TestT52_9_命令行开关名与值被认出来(t *testing.T) {
	t.Run("两个开关名与值", func(t *testing.T) {
		// ⚠️ **flag 的报错输出不要打到 os.Stderr** —— 免得测试日志里全是噪音。
		var buf bytes.Buffer
		cmd, err := parseCommand([]string{
			cmdMaster,
			"-rules-file=/tmp/rules.json",
			"-rules-interval=5s",
		}, &buf)
		if err != nil {
			t.Fatalf("解析失败: %v(flag 输出=%q)", err, buf.String())
		}
		if cmd.opts.rulesFile != "/tmp/rules.json" {
			t.Fatalf("rulesFile = %q, 期望 %q", cmd.opts.rulesFile, "/tmp/rules.json")
		}
		if cmd.opts.rulesInterval != 5*time.Second {
			t.Fatalf("rulesInterval = %v, 期望 5s", cmd.opts.rulesInterval)
		}
	})

	t.Run("不给这两个开关时的默认值", func(t *testing.T) {
		var buf bytes.Buffer
		cmd, err := parseCommand([]string{cmdMaster}, &buf)
		if err != nil {
			t.Fatalf("解析失败: %v(flag 输出=%q)", err, buf.String())
		}
		// ⚠️ **默认不启用下发** —— 不给 -rules-file 就一个字节都不下发。
		if cmd.opts.rulesFile != "" {
			t.Fatalf("rulesFile 默认 = %q, 期望空串", cmd.opts.rulesFile)
		}
		if cmd.opts.rulesInterval != defaultRulesInterval {
			t.Fatalf("rulesInterval 默认 = %v, 期望 %v", cmd.opts.rulesInterval, defaultRulesInterval)
		}
	})

	t.Run("开关名拼错要被拒", func(t *testing.T) {
		// ⚠️ **这条是「开关名有护栏」的正面证明** —— 名字不对就该报错,
		// 而不是「安静地什么都不发生」。
		var buf bytes.Buffer
		if _, err := parseCommand([]string{cmdMaster, "-rulesfiles=/tmp/rules.json"}, &buf); err == nil {
			t.Fatal("拼错的开关名应当报错")
		}
	})
}
