package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/control"
	"gptrgtry/internal/control/master"
)

// testSecret 是**占位值** —— 测试里不许出现真实密钥。
const testSecret = "test-control-secret"

// errStop 是「让 Run 停下来」的哨兵错误。
//
// ⚠️ **不用 time.Sleep** —— 用它当「够了,退出循环」的信号,测试立刻返回 ⇒ 不 flaky。
var errStop = errors.New("测试: 让 Run 停下")

// fakeMaster 是假主控 —— 记录它收到的每一次请求,并按脚本返回状态码。
//
// ⚠️ **全程离线** —— 它是 httptest 起的本地服务器,不许碰任何真实域名。
type fakeMaster struct {
	mu sync.Mutex
	// regs 是收到的注册次数;hbs 是收到的心跳次数。
	regs int
	hbs  int
	// auths / uris / bodies 记录请求头与请求体(用来断言密钥的去向)。
	auths  []string
	uris   []string
	bodies []string
	// registerStatus 是注册路径的状态码;0 ⇒ 200。
	registerStatus int
	// heartbeatStatus 决定第 n 次心跳(1 起)的状态码;nil ⇒ 全部 200。
	heartbeatStatus func(n int) int
	// intervalSeconds 是注册/心跳响应里带的心跳间隔(秒);0 ⇒ 不带。
	intervalSeconds int
	// echoBody 是错误响应体里塞进去的文本(用来验证 agent 不回显响应体)。
	echoBody string
}

// registrations 返回收到的注册次数。
func (f *fakeMaster) registrations() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.regs
}

// heartbeats 返回收到的心跳次数。
func (f *fakeMaster) heartbeats() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hbs
}

// snapshot 取一份请求记录的快照。
func (f *fakeMaster) snapshot() (auths, uris, bodies []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.auths...), append([]string(nil), f.uris...),
		append([]string(nil), f.bodies...)
}

// ServeHTTP 是假主控的路由。
func (f *fakeMaster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	f.uris = append(f.uris, r.URL.String())
	f.bodies = append(f.bodies, string(raw))
	f.mu.Unlock()

	switch r.URL.Path {
	case control.PathRegister:
		f.mu.Lock()
		f.regs++
		code := f.registerStatus
		f.mu.Unlock()
		if code == 0 {
			code = http.StatusOK
		}
		f.reply(w, code, control.RegisterResponse{
			NodeID:                   "node-a",
			HeartbeatIntervalSeconds: f.intervalSeconds,
			TTLSeconds:               30,
		})
	case control.PathHeartbeat:
		f.mu.Lock()
		f.hbs++
		n := f.hbs
		f.mu.Unlock()
		code := http.StatusOK
		if f.heartbeatStatus != nil {
			code = f.heartbeatStatus(n)
		}
		f.reply(w, code, control.HeartbeatResponse{
			OK:                       true,
			HeartbeatIntervalSeconds: f.intervalSeconds,
		})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// reply 回一个响应;出错时把 echoBody 原样塞进响应体(测「agent 不回显响应体」)。
func (f *fakeMaster) reply(w http.ResponseWriter, code int, ok any) {
	w.Header().Set("Content-Type", "application/json")
	if code < 200 || code > 299 {
		if f.echoBody != "" {
			w.WriteHeader(code)
			_, _ = w.Write([]byte(f.echoBody))
			return
		}
		w.WriteHeader(code)
		return
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(ok)
}

// newFakeMaster 起一个假主控(httptest,全程离线)。
func newFakeMaster(t *testing.T, f *fakeMaster) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return srv
}

// mustNew 造 agent;失败就直接 Fatal。
func mustNew(t *testing.T, cfg Config) *Agent {
	t.Helper()
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New 应当成功,却报错: %v", err)
	}
	return a
}

// stepClock 是「每调一次就前进一步」的时钟 —— 让时间推进**可断言**。
//
// ⚠️ **不用 time.Sleep** —— 时间的推进靠「调用次数」,⇒ 完全确定。
type stepClock struct {
	mu   sync.Mutex
	base time.Time
	step time.Duration
	n    int
}

// now 返回当前时刻并前进一步。
func (c *stepClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.base.Add(time.Duration(c.n) * c.step)
	c.n++
	return t
}

// T51.10 · agent 循环 —— 注册一次 ⇒ 之后周期心跳。
func TestAgentRunRegistersThenHeartbeats(t *testing.T) {
	f := &fakeMaster{intervalSeconds: 5}
	srv := newFakeMaster(t, f)

	var waits []time.Duration
	a := mustNew(t, Config{
		MasterURL:         srv.URL,
		NodeID:            "node-a",
		Secret:            testSecret,
		HeartbeatInterval: 10 * time.Second, // ⚠️ 本地兜底 10s,主控给 5s ⇒ 以主控为准。
		Wait: func(ctx context.Context, d time.Duration) error {
			waits = append(waits, d)
			if len(waits) >= 3 {
				return errStop
			}
			return nil
		},
	})

	err := a.Run(context.Background())
	if !errors.Is(err, errStop) {
		t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
	}
	if got := f.registrations(); got != 1 {
		t.Fatalf("注册次数 = %d, 期望 1(启动只注册一次)", got)
	}
	if got := f.heartbeats(); got != 2 {
		t.Fatalf("心跳次数 = %d, 期望 2", got)
	}
	// ⚠️ **等待时长必须是主控给的 5s** —— 本地兜底的 10s 不算数。
	want := []time.Duration{5 * time.Second, 5 * time.Second, 5 * time.Second}
	if len(waits) != len(want) {
		t.Fatalf("等待次数 = %d, 期望 %d(实际=%v)", len(waits), len(want), waits)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("第 %d 次等待 = %v, 期望 %v(主控给的间隔优先)(实际=%v)", i+1, waits[i], want[i], waits)
		}
	}
}

// T51.10 · 主控不认识我们(404)⇒ **重新注册**(数注册次数)。
func TestAgentRunReRegistersOn404(t *testing.T) {
	f := &fakeMaster{
		intervalSeconds: 5,
		// ⚠️ **只有第 2 次心跳回 404** —— 若 agent 不重新注册,
		// 它下一轮还是发心跳(第 3 次,回 200)⇒ 注册次数停在 1 ⇒ 测试红。
		heartbeatStatus: func(n int) int {
			if n == 2 {
				return http.StatusNotFound
			}
			return http.StatusOK
		},
	}
	srv := newFakeMaster(t, f)

	var waits []time.Duration
	const maxWaits = 20
	a := mustNew(t, Config{
		MasterURL: srv.URL,
		NodeID:    "node-a",
		Secret:    testSecret,
		Wait: func(ctx context.Context, d time.Duration) error {
			waits = append(waits, d)
			// ⚠️ **兜底上限** —— 万一 agent 陷入了不注册的循环,
			// 也要停下来报红,而不是把测试挂死。
			if f.registrations() >= 2 && f.heartbeats() >= 3 {
				return errStop
			}
			if len(waits) >= maxWaits {
				return errStop
			}
			return nil
		},
	})

	err := a.Run(context.Background())
	if !errors.Is(err, errStop) {
		t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
	}
	t.Logf("404 ⇒ 重新注册:注册次数=%d 心跳次数=%d 等待序列=%v",
		f.registrations(), f.heartbeats(), waits)
	if got := f.registrations(); got != 2 {
		t.Fatalf("注册次数 = %d, 期望 2(404 之后必须重新注册)(心跳次数=%d,等待=%v)",
			got, f.heartbeats(), waits)
	}
	if got := f.heartbeats(); got != 3 {
		t.Fatalf("心跳次数 = %d, 期望 3(第 2 次回 404)", got)
	}
}

// T51.10 · 主控挂掉 ⇒ **指数退避重试**(1s → 2s → 4s … 封顶 30s)。
func TestAgentRunBackoffSequence(t *testing.T) {
	// ⚠️ **主控彻底挂掉** —— 起一个服务器再立刻关掉 ⇒ 连接会被拒。
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	var waits []time.Duration
	const wantWaits = 8
	a := mustNew(t, Config{
		MasterURL: deadURL,
		NodeID:    "node-a",
		Secret:    testSecret,
		Wait: func(ctx context.Context, d time.Duration) error {
			waits = append(waits, d)
			if len(waits) >= wantWaits {
				return errStop
			}
			return nil
		},
	})

	err := a.Run(context.Background())
	if !errors.Is(err, errStop) {
		t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
	}
	t.Logf("主控挂掉 ⇒ 退避序列=%v", waits)
	want := []time.Duration{
		1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
		16 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second,
	}
	if len(waits) != len(want) {
		t.Fatalf("等待次数 = %d, 期望 %d(实际=%v)", len(waits), len(want), waits)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("第 %d 次等待 = %v, 期望 %v(退避序列必须是 1s→2s→4s…封顶 30s)(实际=%v)",
				i+1, waits[i], want[i], waits)
		}
	}
}

// T51.10 · 主控在,但一直回 5xx ⇒ **一样要退避**(不许把主控打爆)。
func TestAgentRunBackoffOnServerError(t *testing.T) {
	f := &fakeMaster{registerStatus: http.StatusInternalServerError}
	srv := newFakeMaster(t, f)

	var waits []time.Duration
	const wantWaits = 6
	a := mustNew(t, Config{
		MasterURL: srv.URL,
		NodeID:    "node-a",
		Secret:    testSecret,
		Wait: func(ctx context.Context, d time.Duration) error {
			waits = append(waits, d)
			if len(waits) >= wantWaits {
				return errStop
			}
			return nil
		},
	})

	err := a.Run(context.Background())
	if !errors.Is(err, errStop) {
		t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
	}
	want := []time.Duration{
		1 * time.Second, 2 * time.Second, 4 * time.Second,
		8 * time.Second, 16 * time.Second, 30 * time.Second,
	}
	if len(waits) != len(want) {
		t.Fatalf("等待次数 = %d, 期望 %d(实际=%v)", len(waits), len(want), waits)
	}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("第 %d 次等待 = %v, 期望 %v(实际=%v)", i+1, waits[i], want[i], waits)
		}
	}
	// ⚠️ **5xx 不是 404** ⇒ 不许把「重新注册」的次数刷上去(注册只试过一次)。
	if got := f.registrations(); got != wantWaits {
		t.Fatalf("注册次数 = %d, 期望 %d(每次退避后重试一次注册)", got, wantWaits)
	}
	if got := f.heartbeats(); got != 0 {
		t.Fatalf("心跳次数 = %d, 期望 0(注册没成功过 ⇒ 不该发心跳)", got)
	}
}

// T51.10 · 401/403 ⇒ **退避**(不是重新注册)—— 密钥不对重试也没用,但也不能打爆主控。
//
// ⚠️ **403 与 401 都要测** —— 403 恰是主控在**真实故障**里最可能的鉴权码:
// `master/server.go` 的「node_id 与密钥不匹配」⇒ 403(401 是密钥根本不对)
// ⇒ 「节点名/密钥配错」这个最常见的部署事故不能零覆盖。
func TestAgentRunAuthFailureBacksOff(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
	}{
		{"401(密钥根本不对)", http.StatusUnauthorized},
		{"403(节点名与密钥不匹配)", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeMaster{registerStatus: tc.code}
			srv := newFakeMaster(t, f)

			var waits []time.Duration
			const wantWaits = 4
			var reported []error
			a := mustNew(t, Config{
				MasterURL: srv.URL,
				NodeID:    "node-a",
				Secret:    testSecret,
				OnError: func(err error) {
					reported = append(reported, err)
				},
				Wait: func(ctx context.Context, d time.Duration) error {
					waits = append(waits, d)
					if len(waits) >= wantWaits {
						return errStop
					}
					return nil
				},
			})

			err := a.Run(context.Background())
			if !errors.Is(err, errStop) {
				t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
			}
			want := []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}
			if len(waits) != len(want) {
				t.Fatalf("等待次数 = %d, 期望 %d(实际=%v)", len(waits), len(want), waits)
			}
			for i := range want {
				if waits[i] != want[i] {
					t.Fatalf("第 %d 次等待 = %v, 期望 %v(实际=%v)", i+1, waits[i], want[i], waits)
				}
			}
			t.Logf("%d ⇒ 退避序列=%v 注册次数=%d 心跳次数=%d",
				tc.code, waits, f.registrations(), f.heartbeats())
			// ⚠️ **每次退避后重试一次注册** —— 不许把重试吞掉。
			if got := f.registrations(); got != wantWaits {
				t.Fatalf("注册次数 = %d, 期望 %d(每次退避后重试一次注册)", got, wantWaits)
			}
			// ⚠️ **没注册成功过 ⇒ 不该发心跳**(更不该发心跳去「验证」)。
			if got := f.heartbeats(); got != 0 {
				t.Fatalf("心跳次数 = %d, 期望 0(注册没过鉴权 ⇒ 不该发心跳)", got)
			}
			// ⚠️ **错误文本里不许回显密钥**。
			if len(reported) == 0 {
				t.Fatalf("OnError 一次都没被调用(错误被吞掉了)")
			}
			for i, e := range reported {
				if e == nil {
					t.Fatalf("第 %d 次 OnError 收到的是 nil", i+1)
				}
				if strings.Contains(e.Error(), testSecret) {
					t.Fatalf("第 %d 次 OnError 的错误文本里出现了密钥 %q: %v", i+1, testSecret, e)
				}
			}
			t.Logf("%d 的错误文本 = %q", tc.code, reported[0].Error())
		})
	}
}

// T51.12 · 凭据卫生 —— **逐条**断言真实密钥不出现在错误文本里。
func TestAgentCredentialHygiene(t *testing.T) {
	t.Run("鉴权失败(401)的错误文本里没有密钥", func(t *testing.T) {
		f := &fakeMaster{registerStatus: http.StatusUnauthorized}
		srv := newFakeMaster(t, f)
		a := mustNew(t, Config{MasterURL: srv.URL, NodeID: "node-a", Secret: testSecret})

		err := a.Register(context.Background())
		if err == nil {
			t.Fatalf("对着回 401 的主控注册应当失败,却成功了")
		}
		if errors.Is(err, ErrUnknownNode) {
			t.Fatalf("401 不该被当成「主控不认识这个节点」: %v", err)
		}
		t.Logf("401 的错误文本 = %q", err.Error())
		if strings.Contains(err.Error(), testSecret) {
			t.Fatalf("401 的错误文本里出现了密钥 %q: %v", testSecret, err)
		}
	})

	t.Run("主控 5xx 的错误文本里没有密钥", func(t *testing.T) {
		// ⚠️ **响应体里故意塞进密钥** —— 用来证明 agent 不回显响应体。
		f := &fakeMaster{registerStatus: http.StatusInternalServerError, echoBody: `{"error":"密钥是 ` + testSecret + `"}`}
		srv := newFakeMaster(t, f)
		a := mustNew(t, Config{MasterURL: srv.URL, NodeID: "node-a", Secret: testSecret})

		err := a.Register(context.Background())
		if err == nil {
			t.Fatalf("对着回 500 的主控注册应当失败,却成功了")
		}
		t.Logf("5xx(响应体里塞了密钥)的错误文本 = %q", err.Error())
		if strings.Contains(err.Error(), testSecret) {
			t.Fatalf("5xx 的错误文本里出现了密钥 %q: %v", testSecret, err)
		}
	})

	t.Run("主控 404 的错误文本里没有密钥", func(t *testing.T) {
		f := &fakeMaster{registerStatus: http.StatusNotFound}
		srv := newFakeMaster(t, f)
		a := mustNew(t, Config{MasterURL: srv.URL, NodeID: "node-a", Secret: testSecret})

		err := a.Register(context.Background())
		if err == nil {
			t.Fatalf("对着回 404 的主控注册应当失败,却成功了")
		}
		t.Logf("404 的错误文本 = %q", err.Error())
		if strings.Contains(err.Error(), testSecret) {
			t.Fatalf("404 的错误文本里出现了密钥 %q: %v", testSecret, err)
		}
	})

	t.Run("连接失败的错误文本里没有密钥", func(t *testing.T) {
		dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		deadURL := dead.URL
		dead.Close()

		a := mustNew(t, Config{MasterURL: deadURL, NodeID: "node-a", Secret: testSecret})
		err := a.Register(context.Background())
		if err == nil {
			t.Fatalf("对着已经关掉的主控注册应当失败,却成功了")
		}
		t.Logf("连接失败的错误文本 = %q", err.Error())
		if strings.Contains(err.Error(), testSecret) {
			t.Fatalf("连接失败的错误文本里出现了密钥 %q: %v", testSecret, err)
		}
	})

	t.Run("密钥只进请求头,不进 URL 也不进请求体", func(t *testing.T) {
		f := &fakeMaster{intervalSeconds: 5}
		srv := newFakeMaster(t, f)
		a := mustNew(t, Config{MasterURL: srv.URL, NodeID: "node-a", Secret: testSecret})

		if err := a.Register(context.Background()); err != nil {
			t.Fatalf("注册失败: %v", err)
		}
		if err := a.Heartbeat(context.Background()); err != nil {
			t.Fatalf("心跳失败: %v", err)
		}
		auths, uris, bodies := f.snapshot()
		for i := range uris {
			if strings.Contains(uris[i], testSecret) {
				t.Fatalf("第 %d 个请求的 URL 里出现了密钥 %q: %s", i+1, testSecret, uris[i])
			}
			if strings.Contains(bodies[i], testSecret) {
				t.Fatalf("第 %d 个请求的请求体里出现了密钥 %q: %s", i+1, testSecret, bodies[i])
			}
			if auths[i] != "Bearer "+testSecret {
				t.Fatalf("第 %d 个请求的 Authorization = %q, 期望 %q", i+1, auths[i], "Bearer "+testSecret)
			}
		}
		if len(uris) != 2 {
			t.Fatalf("请求次数 = %d, 期望 2(一次注册 + 一次心跳)", len(uris))
		}
	})

	t.Run("构造期的参数校验错误里没有密钥", func(t *testing.T) {
		// ⚠️ **连密钥都没给** —— 错误文本里自然不该有它。
		_, err := New(Config{MasterURL: "http://127.0.0.1:1", Secret: ""})
		if err == nil {
			t.Fatalf("没给密钥时 New 应当失败,却成功了")
		}
		if strings.Contains(err.Error(), testSecret) {
			t.Fatalf("校验错误里出现了密钥 %q: %v", testSecret, err)
		}
	})
}

// TestAgentNewDefaults —— 没给节点名 ⇒ 取主机名;没给间隔 ⇒ 用协议默认值。
func TestAgentNewDefaults(t *testing.T) {
	a := mustNew(t, Config{MasterURL: "http://127.0.0.1:1", Secret: testSecret})
	if a.cfg.NodeID == "" {
		t.Fatalf("没给 NodeID 时应当回落到主机名,却还是空的")
	}
	if a.cfg.HeartbeatInterval != control.DefaultHeartbeatInterval {
		t.Fatalf("心跳间隔 = %v, 期望 %v", a.cfg.HeartbeatInterval, control.DefaultHeartbeatInterval)
	}
	if a.SessionID() == "" {
		t.Fatalf("session id 不该是空的")
	}
	// ⚠️ **每次启动的 session id 都不同** —— 它是「同一个节点重启了」的判据。
	b := mustNew(t, Config{MasterURL: "http://127.0.0.1:1", Secret: testSecret})
	if a.SessionID() == b.SessionID() {
		t.Fatalf("两个 agent 的 session id 相同了: %q", a.SessionID())
	}
}

// TestAgentRunEndToEndWithRealMaster —— 端到端:对着**真主控**(Task 1)跑 Run。
//
// ⚠️ **主控侧一个字节都没改** —— 这里只是把它当黑盒用。
func TestAgentRunEndToEndWithRealMaster(t *testing.T) {
	clk := &stepClock{base: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), step: time.Second}
	reg, err := master.New(master.Options{
		HeartbeatInterval: 10 * time.Second,
		TTL:               30 * time.Second,
		Grace:             30 * time.Second,
		Now:               clk.now,
	})
	if err != nil {
		t.Fatalf("master.New 应当成功,却报错: %v", err)
	}
	srv := httptest.NewServer(master.NewServer(reg, map[string]string{"node-a": testSecret}).Handler())
	t.Cleanup(srv.Close)

	var waits []time.Duration
	const wantWaits = 3
	a := mustNew(t, Config{
		MasterURL: srv.URL,
		NodeID:    "node-a",
		Secret:    testSecret,
		Addr:      "10.0.0.7:8080",
		Version:   "v0.0.1-test",
		Now:       clk.now,
		Wait: func(ctx context.Context, d time.Duration) error {
			waits = append(waits, d)
			if len(waits) >= wantWaits {
				return errStop
			}
			return nil
		},
	})

	if err := a.Run(context.Background()); !errors.Is(err, errStop) {
		t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
	}

	// ⚠️ **主控的目录里应当有它**。
	nodes := reg.List()
	if len(nodes) != 1 {
		t.Fatalf("主控的节点数 = %d, 期望 1", len(nodes))
	}
	info := nodes[0]
	if info.NodeID != "node-a" {
		t.Fatalf("NodeID = %q, 期望 %q", info.NodeID, "node-a")
	}
	if info.SessionID != a.SessionID() {
		t.Fatalf("主控记的 session id = %q, 期望 %q", info.SessionID, a.SessionID())
	}
	if info.Addr != "10.0.0.7:8080" {
		t.Fatalf("Addr = %q, 期望 %q", info.Addr, "10.0.0.7:8080")
	}
	if info.Version != "v0.0.1-test" {
		t.Fatalf("Version = %q, 期望 %q", info.Version, "v0.0.1-test")
	}
	if info.State != control.StateHealthy {
		t.Fatalf("State = %q, 期望 %q", info.State, control.StateHealthy)
	}
	// ⚠️ **心跳推进 last_heartbeat** —— 这是「心跳真的到了」的证据。
	if !info.LastHeartbeat.After(info.RegisteredAt) {
		t.Fatalf("last_heartbeat(%v) 应当晚于 registered_at(%v)", info.LastHeartbeat, info.RegisteredAt)
	}
	// ⚠️ **主控给的心跳间隔(10s)优先于本地兜底**。
	for i, w := range waits {
		if w != 10*time.Second {
			t.Fatalf("第 %d 次等待 = %v, 期望 %v(主控给的间隔优先)(实际=%v)", i+1, w, 10*time.Second, waits)
		}
	}
}

// TestAgentRunContextCancel —— ctx 取消 ⇒ Run 立刻返回(ctx.Err())。
func TestAgentRunContextCancel(t *testing.T) {
	f := &fakeMaster{intervalSeconds: 5}
	srv := newFakeMaster(t, f)

	ctx, cancel := context.WithCancel(context.Background())
	a := mustNew(t, Config{
		MasterURL: srv.URL,
		NodeID:    "node-a",
		Secret:    testSecret,
		Wait: func(ctx context.Context, d time.Duration) error {
			cancel()
			return ctx.Err()
		},
	})

	err := a.Run(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run 的错误 = %v, 期望 context.Canceled", err)
	}
}

// T51.10 · I-2 · 出错必须**通知调用方** —— 否则节点连不上主控时会静默重试,运维零抓手。
//
// ⚠️ **agent 自己不写日志** —— 怎么记由调用方决定 ⇒ 只能靠 `Config.OnError` 这个钩子。
func TestAgentRunReportsErrorsToOnError(t *testing.T) {
	t.Run("注册失败 ⇒ OnError 被调用", func(t *testing.T) {
		f := &fakeMaster{registerStatus: http.StatusInternalServerError}
		srv := newFakeMaster(t, f)

		var waits []time.Duration
		var reported []error
		a := mustNew(t, Config{
			MasterURL: srv.URL,
			NodeID:    "node-a",
			Secret:    testSecret,
			OnError:   func(err error) { reported = append(reported, err) },
			Wait: func(ctx context.Context, d time.Duration) error {
				waits = append(waits, d)
				if len(waits) >= 3 {
					return errStop
				}
				return nil
			},
		})

		if err := a.Run(context.Background()); !errors.Is(err, errStop) {
			t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
		}
		// ⚠️ **每一次失败都要通知** —— 少一次就等于又一次静默。
		if len(reported) != 3 {
			t.Fatalf("OnError 被调用 %d 次, 期望 3 次(每次失败都要通知)(实际=%v)", len(reported), reported)
		}
		for i, e := range reported {
			if e == nil {
				t.Fatalf("第 %d 次 OnError 收到的是 nil", i+1)
			}
			// ⚠️ **通知出去的错误里也不许有密钥**。
			if strings.Contains(e.Error(), testSecret) {
				t.Fatalf("第 %d 次 OnError 的错误文本里出现了密钥 %q: %v", i+1, testSecret, e)
			}
		}
		t.Logf("注册失败 ⇒ OnError 被调用 %d 次, 错误文本 = %q, 退避序列 = %v",
			len(reported), reported[0].Error(), waits)
	})

	t.Run("心跳失败 ⇒ OnError 被调用", func(t *testing.T) {
		// 注册成功,心跳一直回 500。
		f := &fakeMaster{
			intervalSeconds: 5,
			heartbeatStatus: func(n int) int { return http.StatusInternalServerError },
		}
		srv := newFakeMaster(t, f)

		var waits []time.Duration
		var reported []error
		a := mustNew(t, Config{
			MasterURL: srv.URL,
			NodeID:    "node-a",
			Secret:    testSecret,
			OnError:   func(err error) { reported = append(reported, err) },
			Wait: func(ctx context.Context, d time.Duration) error {
				waits = append(waits, d)
				if len(waits) >= 3 {
					return errStop
				}
				return nil
			},
		})

		if err := a.Run(context.Background()); !errors.Is(err, errStop) {
			t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
		}
		if len(reported) != 2 {
			t.Fatalf("OnError 被调用 %d 次, 期望 2 次(两次心跳失败)(实际=%v)", len(reported), reported)
		}
		if !strings.Contains(reported[0].Error(), "500") {
			t.Fatalf("OnError 收到的错误 = %q, 期望含状态码 500", reported[0].Error())
		}
		t.Logf("心跳失败 ⇒ OnError 被调用 %d 次, 错误文本 = %q", len(reported), reported[0].Error())
	})

	t.Run("404 ⇒ 不通知 OnError(重新注册是正常流程)", func(t *testing.T) {
		f := &fakeMaster{
			intervalSeconds: 5,
			heartbeatStatus: func(n int) int {
				if n == 1 {
					return http.StatusNotFound
				}
				return http.StatusOK
			},
		}
		srv := newFakeMaster(t, f)

		var waits []time.Duration
		var reported []error
		a := mustNew(t, Config{
			MasterURL: srv.URL,
			NodeID:    "node-a",
			Secret:    testSecret,
			OnError:   func(err error) { reported = append(reported, err) },
			Wait: func(ctx context.Context, d time.Duration) error {
				waits = append(waits, d)
				if len(waits) >= 3 {
					return errStop
				}
				return nil
			},
		})

		if err := a.Run(context.Background()); !errors.Is(err, errStop) {
			t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
		}
		if len(reported) != 0 {
			t.Fatalf("OnError 被调用 %d 次, 期望 0 次(404 是正常流程,不是错误)(实际=%v)", len(reported), reported)
		}
		// ⚠️ **404 之后确实重新注册了** —— 证明这条用例真的走过了 404 分支。
		if got := f.registrations(); got != 2 {
			t.Fatalf("注册次数 = %d, 期望 2(404 之后重新注册)", got)
		}
		t.Logf("404 ⇒ OnError 调用 0 次, 注册次数 = %d", f.registrations())
	})

	t.Run("OnError 为 nil ⇒ 出错也不 panic", func(t *testing.T) {
		f := &fakeMaster{registerStatus: http.StatusInternalServerError}
		srv := newFakeMaster(t, f)

		var waits []time.Duration
		a := mustNew(t, Config{
			MasterURL: srv.URL,
			NodeID:    "node-a",
			Secret:    testSecret,
			Wait: func(ctx context.Context, d time.Duration) error {
				waits = append(waits, d)
				if len(waits) >= 2 {
					return errStop
				}
				return nil
			},
		})

		if err := a.Run(context.Background()); !errors.Is(err, errStop) {
			t.Fatalf("Run 的错误 = %v, 期望 %v", err, errStop)
		}
	})
}

// T51.10 · M-3 · 主控地址带**尾斜杠** ⇒ 也要能注册成功。
//
// ⚠️ **这是真实故障**:MasterURL 写成 `http://10.0.0.1:9000/` ⇒ 拼出来的是
// `//control/v1/nodes/register` ⇒ ServeMux **301 重定向** ⇒ Go 客户端把 POST **降级成 GET**
// ⇒ 主控回 **405** ⇒ **节点永远注册不上**,而错误文本只有「主控返回状态码 405」。
//
// ⚠️ 这里对着**真主控**(`master.NewServer`)测 ⇒ 才能真的复现那条 301。
func TestAgentNewTrimsTrailingSlash(t *testing.T) {
	reg, err := master.New(master.Options{
		HeartbeatInterval: 10 * time.Second,
		TTL:               30 * time.Second,
		Grace:             30 * time.Second,
	})
	if err != nil {
		t.Fatalf("master.New 应当成功,却报错: %v", err)
	}

	// ⚠️ **包一层只为记录主控收到的路径** —— 记录要加锁(它在服务器的 goroutine 里)。
	var mu sync.Mutex
	var paths []string
	h := master.NewServer(reg, map[string]string{"node-a": testSecret}).Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	a := mustNew(t, Config{MasterURL: srv.URL + "/", NodeID: "node-a", Secret: testSecret})
	if a.cfg.MasterURL != srv.URL {
		t.Fatalf("MasterURL = %q, 期望 %q(尾斜杠应当被裁掉)", a.cfg.MasterURL, srv.URL)
	}
	if err := a.Register(context.Background()); err != nil {
		t.Fatalf("对着带尾斜杠的主控注册应当成功,却失败: %v", err)
	}

	mu.Lock()
	got := append([]string(nil), paths...)
	mu.Unlock()
	if len(got) == 0 {
		t.Fatalf("主控一个请求都没收到")
	}
	// ⚠️ **第一个请求的路径必须就是规范路径** —— 有 `//` 就会被 ServeMux 301。
	if got[0] != control.PathRegister {
		t.Fatalf("主控收到的第 1 个路径 = %q, 期望 %q(实际全部路径=%v)", got[0], control.PathRegister, got)
	}
	nodes := reg.List()
	if len(nodes) != 1 {
		t.Fatalf("主控的节点数 = %d, 期望 1", len(nodes))
	}
	t.Logf("带尾斜杠注册成功:路径=%v 节点数=%d", got, len(nodes))
}

// T51.11 · M-626 · `MasterURL` **全是斜杠** ⇒ 构造期就该报错。
//
// ⚠️ **这是「先判空、后裁斜杠」留下的缝** —— `MasterURL="/"` 能通过「非空」校验,
// 裁完却变成空地址 ⇒ 造出一个**没有主控**的 agent ⇒ 之后只会拿到
// 「unsupported protocol scheme」这种天书错误,运维看不出是自己把地址写错了。
func TestAgentNewRejectsSlashOnlyMasterURL(t *testing.T) {
	for _, u := range []string{"/", "//", "///"} {
		_, err := New(Config{MasterURL: u, NodeID: "node-a", Secret: testSecret})
		if err == nil {
			t.Fatalf("MasterURL=%q 应当构造失败,却成功了", u)
		}
		if !strings.Contains(err.Error(), "主控地址") {
			t.Fatalf("MasterURL=%q 的错误 = %v, 期望提到「主控地址」", u, err)
		}
		// ⚠️ **错误文本里不回显凭据** —— 这里压根没给密钥,断言一下更稳。
		if strings.Contains(err.Error(), testSecret) {
			t.Fatalf("MasterURL=%q 的错误里出现了密钥: %v", u, err)
		}
	}
}
