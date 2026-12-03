package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	// registerConfig 决定第 n 次注册(1 起)响应里带的配置快照;nil ⇒ 不带。
	registerConfig func(n int) *control.ConfigSnapshot
	// heartbeatConfig 决定第 n 次心跳(1 起)响应里带的配置快照;nil ⇒ 不带。
	heartbeatConfig func(n int) *control.ConfigSnapshot
	// onEvent 是「按发生顺序记一笔」的钩子;nil ⇒ 不记。
	//
	// ⚠️ **用来断言顺序** —— 例如「版本归零发生在重新注册**之前**」。
	onEvent func(string)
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
		n := f.regs
		code := f.registerStatus
		f.mu.Unlock()
		if code == 0 {
			code = http.StatusOK
		}
		if f.onEvent != nil {
			f.onEvent(fmt.Sprintf("register#%d", n))
		}
		resp := control.RegisterResponse{
			NodeID:                   "node-a",
			HeartbeatIntervalSeconds: f.intervalSeconds,
			TTLSeconds:               30,
		}
		if f.registerConfig != nil {
			resp.Config = f.registerConfig(n)
		}
		f.reply(w, code, resp)
	case control.PathHeartbeat:
		f.mu.Lock()
		f.hbs++
		n := f.hbs
		f.mu.Unlock()
		code := http.StatusOK
		if f.heartbeatStatus != nil {
			code = f.heartbeatStatus(n)
		}
		if f.onEvent != nil {
			f.onEvent(fmt.Sprintf("heartbeat#%d", n))
		}
		resp := control.HeartbeatResponse{
			OK:                       true,
			HeartbeatIntervalSeconds: f.intervalSeconds,
		}
		if f.heartbeatConfig != nil {
			resp.Config = f.heartbeatConfig(n)
		}
		f.reply(w, code, resp)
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

// ---------------------------------------------------------------------------
// P5-2 Task 2 · 节点侧接收主控下发的配置快照(T52.10 ~ T52.16)。
// ---------------------------------------------------------------------------

// configRecorder 记录 ApplyConfig 被调了几次、每次拿到的是什么配置。
//
// ⚠️ **它就是「回调有没有被调用」的牙齿** —— 计数为 0 就说明配置压根没交出去。
type configRecorder struct {
	mu    sync.Mutex
	calls []control.NodeConfig
	// err 是 ApplyConfig 一律返回的错误;nil ⇒ 成功。
	err error
	// onCall 是每次调用时触发的钩子(用来记事件顺序);nil ⇒ 不记。
	onCall func()
}

// apply 是喂给 Config.ApplyConfig 的回调。
func (r *configRecorder) apply(c control.NodeConfig) error {
	r.mu.Lock()
	r.calls = append(r.calls, c)
	r.mu.Unlock()
	if r.onCall != nil {
		r.onCall()
	}
	return r.err
}

// count 返回 ApplyConfig 被调用的次数。
func (r *configRecorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

// last 返回最后一次拿到的配置。
func (r *configRecorder) last() (control.NodeConfig, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.calls) == 0 {
		return control.NodeConfig{}, false
	}
	return r.calls[len(r.calls)-1], true
}

// eventLog 是「按发生顺序记事件」的辅助。
//
// ⚠️ **用来断言顺序** —— 例如「404 之后的版本归零发生在**重新注册之前**」。
type eventLog struct {
	mu     sync.Mutex
	events []string
}

// add 记一笔事件。
func (l *eventLog) add(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, s)
}

// all 返回事件序列的副本。
func (l *eventLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.events...)
}

// indexOf 返回某事件第一次出现的位置;找不到 ⇒ -1。
func (l *eventLog) indexOf(s string) int {
	for i, e := range l.all() {
		if e == s {
			return i
		}
	}
	return -1
}

// lastIndexOf 返回某事件**最后一次**出现的位置;找不到 ⇒ -1。
func (l *eventLog) lastIndexOf(s string) int {
	idx := -1
	for i, e := range l.all() {
		if e == s {
			idx = i
		}
	}
	return idx
}

// T52.10 · 版本号**更大** ⇒ 应用它(并且本地版本变成收到的版本)。
//
// ⚠️ **断言了三件事**:回调被调了、拿到的是**整份**配置、本地版本被记下来了。
// 去掉实现里的版本比较 ⇒ 本用例立刻红(回调次数变成 0)。
func TestAgentAppliesNewerConfigSnapshot(t *testing.T) {
	want := control.NodeConfig{Concurrency: 4, Rate: 2.5, Burst: 8, GlobalRate: 10, GlobalBurst: 20}
	f := &fakeMaster{
		heartbeatConfig: func(n int) *control.ConfigSnapshot {
			return &control.ConfigSnapshot{Version: 3, Config: want}
		},
	}
	srv := newFakeMaster(t, f)

	rec := &configRecorder{}
	a := mustNew(t, Config{
		MasterURL:   srv.URL,
		NodeID:      "node-a",
		Secret:      testSecret,
		ApplyConfig: rec.apply,
	})

	if err := a.Heartbeat(context.Background()); err != nil {
		t.Fatalf("心跳失败: %v", err)
	}
	if got := rec.count(); got != 1 {
		t.Fatalf("ApplyConfig 被调用 %d 次, 期望 1 次", got)
	}
	got, ok := rec.last()
	if !ok {
		t.Fatalf("ApplyConfig 一次都没被调用")
	}
	// ⚠️ **要交出的是整份快照** —— 节点不许自己合并(合并是 Task 3 的事)。
	if got != want {
		t.Fatalf("ApplyConfig 收到的配置 = %+v, 期望 %+v(要把整份交出去)", got, want)
	}
	if v := a.currentConfigVersion(); v != 3 {
		t.Fatalf("本地配置版本 = %d, 期望 3(应用成功就要记下版本)", v)
	}
}

// T52.11 · 版本号**更小**(乱序到达的旧配置)⇒ 丢掉,不许应用。
//
// ⚠️ **牙齿**:去掉实现里的版本比较(收到就应用)⇒ 本用例立刻红。
func TestAgentIgnoresOlderConfigSnapshot(t *testing.T) {
	f := &fakeMaster{
		heartbeatConfig: func(n int) *control.ConfigSnapshot {
			if n == 1 {
				return &control.ConfigSnapshot{Version: 5, Config: control.NodeConfig{Concurrency: 5}}
			}
			// ⚠️ **乱序到达的旧配置** —— 比本地版本小。
			return &control.ConfigSnapshot{Version: 3, Config: control.NodeConfig{Concurrency: 3}}
		},
	}
	srv := newFakeMaster(t, f)

	rec := &configRecorder{}
	a := mustNew(t, Config{
		MasterURL:   srv.URL,
		NodeID:      "node-a",
		Secret:      testSecret,
		ApplyConfig: rec.apply,
	})

	for i := 0; i < 2; i++ {
		if err := a.Heartbeat(context.Background()); err != nil {
			t.Fatalf("第 %d 次心跳失败: %v", i+1, err)
		}
	}
	// ⚠️ **只应用了第 1 份** —— 旧的那份必须被丢掉。
	if got := rec.count(); got != 1 {
		t.Fatalf("ApplyConfig 被调用 %d 次, 期望 1 次(版本更小的必须丢掉)", got)
	}
	got, _ := rec.last()
	if got.Concurrency != 5 {
		t.Fatalf("ApplyConfig 最后拿到的并发数 = %d, 期望 5(不该应用旧配置)", got.Concurrency)
	}
	if v := a.currentConfigVersion(); v != 5 {
		t.Fatalf("本地配置版本 = %d, 期望 5(旧配置不许改版本)", v)
	}
}

// T52.12 · 版本号**相同**(重复到达)⇒ 幂等,不重复应用。
//
// ⚠️ **牙齿**:`control.Newer` 里的 `>` 改成 `>=` ⇒ 本用例立刻红。
func TestAgentIgnoresDuplicateConfigSnapshot(t *testing.T) {
	f := &fakeMaster{
		heartbeatConfig: func(n int) *control.ConfigSnapshot {
			return &control.ConfigSnapshot{Version: 5, Config: control.NodeConfig{Concurrency: 7}}
		},
	}
	srv := newFakeMaster(t, f)

	rec := &configRecorder{}
	a := mustNew(t, Config{
		MasterURL:   srv.URL,
		NodeID:      "node-a",
		Secret:      testSecret,
		ApplyConfig: rec.apply,
	})

	for i := 0; i < 3; i++ {
		if err := a.Heartbeat(context.Background()); err != nil {
			t.Fatalf("第 %d 次心跳失败: %v", i+1, err)
		}
	}
	// ⚠️ **同一份配置重复到达只应用一次** —— 幂等。
	if got := rec.count(); got != 1 {
		t.Fatalf("ApplyConfig 被调用 %d 次, 期望 1 次(相同版本必须幂等)", got)
	}
	if v := a.currentConfigVersion(); v != 5 {
		t.Fatalf("本地配置版本 = %d, 期望 5", v)
	}
}

// T52.13 · **version=0** ⇒ 不应用(那表示「主控手上没有配置」)。
//
// ⚠️ **必须真的挡住** —— 主控清空配置时下发的是 version=0 的快照,
// 节点要是把它当成「一份新配置」应用,就会把正在用的参数清掉。
func TestAgentIgnoresZeroVersionSnapshot(t *testing.T) {
	t.Run("本地还没有版本时收到 version=0", func(t *testing.T) {
		f := &fakeMaster{
			heartbeatConfig: func(n int) *control.ConfigSnapshot {
				// ⚠️ **载荷不为空** —— 「内容看着像配置」也不许应用。
				return &control.ConfigSnapshot{Version: 0, Config: control.NodeConfig{Concurrency: 99}}
			},
		}
		srv := newFakeMaster(t, f)

		rec := &configRecorder{}
		a := mustNew(t, Config{
			MasterURL:   srv.URL,
			NodeID:      "node-a",
			Secret:      testSecret,
			ApplyConfig: rec.apply,
		})

		if err := a.Heartbeat(context.Background()); err != nil {
			t.Fatalf("心跳失败: %v", err)
		}
		if got := rec.count(); got != 0 {
			t.Fatalf("ApplyConfig 被调用 %d 次, 期望 0 次(version=0 表示主控没有配置)", got)
		}
		if v := a.currentConfigVersion(); v != 0 {
			t.Fatalf("本地配置版本 = %d, 期望 0", v)
		}
	})

	t.Run("已经有版本后收到 version=0", func(t *testing.T) {
		f := &fakeMaster{
			heartbeatConfig: func(n int) *control.ConfigSnapshot {
				if n == 1 {
					return &control.ConfigSnapshot{Version: 5, Config: control.NodeConfig{Concurrency: 5}}
				}
				return &control.ConfigSnapshot{Version: 0, Config: control.NodeConfig{Concurrency: 99}}
			},
		}
		srv := newFakeMaster(t, f)

		rec := &configRecorder{}
		a := mustNew(t, Config{
			MasterURL:   srv.URL,
			NodeID:      "node-a",
			Secret:      testSecret,
			ApplyConfig: rec.apply,
		})

		for i := 0; i < 2; i++ {
			if err := a.Heartbeat(context.Background()); err != nil {
				t.Fatalf("第 %d 次心跳失败: %v", i+1, err)
			}
		}
		// ⚠️ **已有配置不许被 version=0 清掉**。
		if got := rec.count(); got != 1 {
			t.Fatalf("ApplyConfig 被调用 %d 次, 期望 1 次(version=0 不许覆盖已生效的配置)", got)
		}
		got, _ := rec.last()
		if got.Concurrency != 5 {
			t.Fatalf("ApplyConfig 最后拿到的并发数 = %d, 期望 5", got.Concurrency)
		}
		if v := a.currentConfigVersion(); v != 5 {
			t.Fatalf("本地配置版本 = %d, 期望 5", v)
		}
	})
}

// T52.14 · **应用失败** ⇒ 走 OnError、**本地版本不更新**(下次心跳会重试)。
//
// ⚠️ **牙齿**:实现里「应用失败也更新版本号」⇒ 本用例立刻红。
func TestAgentConfigApplyFailureKeepsVersion(t *testing.T) {
	f := &fakeMaster{
		heartbeatConfig: func(n int) *control.ConfigSnapshot {
			return &control.ConfigSnapshot{Version: 5, Config: control.NodeConfig{Concurrency: 3}}
		},
	}
	srv := newFakeMaster(t, f)

	rec := &configRecorder{err: errors.New("测试: 桶容量小于 MaxImages")}
	var reported []error
	a := mustNew(t, Config{
		MasterURL:   srv.URL,
		NodeID:      "node-a",
		Secret:      testSecret,
		ApplyConfig: rec.apply,
		OnError:     func(err error) { reported = append(reported, err) },
	})

	if err := a.Heartbeat(context.Background()); err != nil {
		t.Fatalf("心跳失败: %v", err)
	}
	// ⚠️ **失败必须走 OnError** —— 否则运维完全看不到「配置没生效」。
	if len(reported) != 1 {
		t.Fatalf("OnError 被调用 %d 次, 期望 1 次(应用失败必须通知调用方)(实际=%v)", len(reported), reported)
	}
	if reported[0] == nil {
		t.Fatalf("OnError 收到的是 nil")
	}
	// ⚠️ **本地版本不许更新** —— 没生效就不是「已经生效」。
	if v := a.currentConfigVersion(); v != 0 {
		t.Fatalf("本地配置版本 = %d, 期望 0(应用失败不许记版本)", v)
	}
	// ⚠️ **错误文本里不许回显凭据**。
	if strings.Contains(reported[0].Error(), testSecret) {
		t.Fatalf("OnError 的错误文本里出现了密钥 %q: %v", testSecret, reported[0])
	}
	t.Logf("应用失败的错误文本 = %q", reported[0].Error())

	// ⚠️ **下次心跳会重试** —— 版本没记 ⇒ 主控再发一次,节点还会再试。
	if err := a.Heartbeat(context.Background()); err != nil {
		t.Fatalf("第 2 次心跳失败: %v", err)
	}
	if got := rec.count(); got != 2 {
		t.Fatalf("ApplyConfig 被调用 %d 次, 期望 2 次(版本没记 ⇒ 下次心跳要重试)", got)
	}
	if len(reported) != 2 {
		t.Fatalf("OnError 被调用 %d 次, 期望 2 次", len(reported))
	}
}

// T52.14b · **没有 ApplyConfig 回调** ⇒ 不许记版本(记了等于骗主控)。
//
// ⚠️ **主控要靠 config_version 看出「这个节点根本没在用配置」** ——
// 记了版本,主控就以为下发成功了 ⇒ 静默故障。
func TestAgentWithoutApplyConfigKeepsVersionZero(t *testing.T) {
	f := &fakeMaster{
		heartbeatConfig: func(n int) *control.ConfigSnapshot {
			return &control.ConfigSnapshot{Version: 5, Config: control.NodeConfig{Concurrency: 3}}
		},
	}
	srv := newFakeMaster(t, f)

	a := mustNew(t, Config{MasterURL: srv.URL, NodeID: "node-a", Secret: testSecret})

	if err := a.Heartbeat(context.Background()); err != nil {
		t.Fatalf("心跳失败: %v", err)
	}
	if v := a.currentConfigVersion(); v != 0 {
		t.Fatalf("本地配置版本 = %d, 期望 0(没有回调就不许记版本)", v)
	}
	m := a.metrics()
	if got := m["config_version"]; got != 0 {
		t.Fatalf("metrics 里的 config_version = %d, 期望 0(没有回调就不许记版本)", got)
	}
}

// T52.15 · **主控重启(404)⇒ 本地版本归零** ⇒ 之后能接受**更小**的新版本。
//
// ⚠️ **这是整张卡片最要命的一条** —— 主控重启后它的版本号从 1 重新开始,
// 节点本地版本更大 ⇒ 节点会永远拒绝新版本 ⇒ **配置再也不生效**,
// 而节点看着一切正常、主控以为下发成功了 ⇒ **静默故障**。
// ⚠️ **必须真的从「收到 404」一路走到「接受一个更小的版本」** ——
// 断言「本地版本归零」不够,还得断言「之后的小版本真的被应用了」。
func TestAgentResetsConfigVersionOn404(t *testing.T) {
	log := &eventLog{}
	newCfg := control.NodeConfig{Concurrency: 1, Rate: 1}

	f := &fakeMaster{
		intervalSeconds: 5,
		onEvent:         log.add,
		// ⚠️ **第 1 次心跳回 404** ⇒ 模拟「主控重启了,不认识我们了」。
		heartbeatStatus: func(n int) int {
			if n == 1 {
				return http.StatusNotFound
			}
			return http.StatusOK
		},
		// ⚠️ **主控重启后版本从 1 重新开始** —— 比节点原来的版本小。
		registerConfig: func(n int) *control.ConfigSnapshot {
			if n == 1 {
				return &control.ConfigSnapshot{Version: 5, Config: control.NodeConfig{Concurrency: 5}}
			}
			return &control.ConfigSnapshot{Version: 1, Config: newCfg}
		},
	}
	srv := newFakeMaster(t, f)

	rec := &configRecorder{onCall: func() { log.add("apply") }}
	var waits []time.Duration
	a := mustNew(t, Config{
		MasterURL:   srv.URL,
		NodeID:      "node-a",
		Secret:      testSecret,
		ApplyConfig: rec.apply,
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
	events := log.all()
	t.Logf("事件序列 = %v", events)

	// ⚠️ **确实走到了「404 ⇒ 重新注册」** —— 否则这条用例什么也没证明。
	if got := f.registrations(); got != 2 {
		t.Fatalf("注册次数 = %d, 期望 2(404 之后必须重新注册)(事件序列=%v)", got, events)
	}
	// ⚠️ **归零必须发生在重新注册之前** —— 否则重新注册时版本还没清零,
	// 主控那个「更小」的新版本会被当场拒掉(节点就永远卡在旧版本)。
	iReg2 := log.indexOf("register#2")
	// ⚠️ **看的是第二次 apply** —— 第一次 apply 是「404 之前」的那份。
	iApply := log.lastIndexOf("apply")
	if iReg2 < 0 || iApply < 0 {
		t.Fatalf("事件序列里缺关键事件(register#2=%d, apply=%d): %v", iReg2, iApply, events)
	}
	if iApply < iReg2 {
		t.Fatalf("事件序列 = %v, 期望第二次 apply 发生在 register#2 之后", events)
	}
	// ⚠️ **第二次 apply 拿到的必须是「主控重启后的版本 1 那份配置」**。
	if got := rec.count(); got != 2 {
		t.Fatalf("ApplyConfig 被调用 %d 次, 期望 2 次(重启后的小版本必须被接受)(事件序列=%v)", got, events)
	}
	got, _ := rec.last()
	if got != newCfg {
		t.Fatalf("ApplyConfig 最后拿到的配置 = %+v, 期望 %+v", got, newCfg)
	}
	// ⚠️ **本地版本 = 主控重启后的版本** —— 不再是旧的 5。
	if v := a.currentConfigVersion(); v != 1 {
		t.Fatalf("本地配置版本 = %d, 期望 1(404 之后归零,再接受主控的新版本)(事件序列=%v)", v, events)
	}
}

// T52.16 · 指标里有 **config_version**、值等于本地已生效的版本。
//
// ⚠️ **主控看得见「这个节点到底用上没」** —— 全靠这个键。
// ⚠️ **不许污染调用方的 map** —— 调用方可能复用同一张 map。
func TestAgentMetricsCarryConfigVersion(t *testing.T) {
	f := &fakeMaster{
		heartbeatConfig: func(n int) *control.ConfigSnapshot {
			return &control.ConfigSnapshot{Version: 7, Config: control.NodeConfig{Concurrency: 2}}
		},
	}
	srv := newFakeMaster(t, f)

	shared := map[string]int64{"busy": 3}
	rec := &configRecorder{}
	a := mustNew(t, Config{
		MasterURL: srv.URL,
		NodeID:    "node-a",
		Secret:    testSecret,
		// ⚠️ **返回的是同一张 map** —— 用来证明 agent 没污染它。
		Metrics:     func() map[string]int64 { return shared },
		ApplyConfig: rec.apply,
	})

	if err := a.Heartbeat(context.Background()); err != nil {
		t.Fatalf("心跳失败: %v", err)
	}
	m := a.metrics()
	if got := m["config_version"]; got != 7 {
		t.Fatalf("metrics 里的 config_version = %d, 期望 7", got)
	}
	if got := m["busy"]; got != 3 {
		t.Fatalf("metrics 里的 busy = %d, 期望 3(业务指标要原样带上)", got)
	}
	// ⚠️ **调用方的 map 里不许多出 config_version**。
	if _, ok := shared["config_version"]; ok {
		t.Fatalf("调用方的 map 被污染了(多了 config_version): %v", shared)
	}
	// ⚠️ **返回的必须是新 map** —— 改它不许改到调用方那张。
	m["busy"] = 99
	if shared["busy"] != 3 {
		t.Fatalf("调用方的 map 被改动了: %v(期望 busy=3)", shared)
	}

	// ⚠️ **主控真的看得见** —— 心跳请求体里带着 config_version。
	if err := a.Heartbeat(context.Background()); err != nil {
		t.Fatalf("第 2 次心跳失败: %v", err)
	}
	_, _, bodies := f.snapshot()
	if len(bodies) != 2 {
		t.Fatalf("请求次数 = %d, 期望 2", len(bodies))
	}
	var req control.HeartbeatRequest
	if err := json.Unmarshal([]byte(bodies[1]), &req); err != nil {
		t.Fatalf("解析第 2 次心跳请求体失败: %v", err)
	}
	if got := req.Metrics["config_version"]; got != 7 {
		t.Fatalf("第 2 次心跳上报的 config_version = %d, 期望 7(主控要靠它看节点用上没)", got)
	}
}

// T52.16b · **没有业务指标来源** ⇒ 也要带 config_version(不能是 nil)。
//
// ⚠️ **行为变化是有意的** —— 主控要靠这个键看见节点用上没,
// 没有业务指标就返回 nil 的话,主控就完全看不见。
func TestAgentMetricsWithoutSourceStillCarryConfigVersion(t *testing.T) {
	a := mustNew(t, Config{MasterURL: "http://127.0.0.1:1", NodeID: "node-a", Secret: testSecret})

	m := a.metrics()
	if m == nil {
		t.Fatalf("metrics 为 nil(主控就看不见 config_version 了)")
	}
	if got := m["config_version"]; got != 0 {
		t.Fatalf("metrics 里的 config_version = %d, 期望 0(还没应用过任何配置)", got)
	}
	if len(m) != 1 {
		t.Fatalf("metrics = %v, 期望只有 config_version 一个键", m)
	}
}

// T52.25 · 并发应用 —— 「比版本 → 应用 → 记版本」必须是一个**整体**。
//
// ⚠️ **这条是「证明没发生」的断言** —— 用**有界等待**(不是裸 time.Sleep):
// 第二个 applySnapshot 应当在 300ms 内**进不去** `ApplyConfig` 回调。
// ⚠️ **为什么这样写不会 flaky** —— 证明「缺席」时,**机器越慢越不容易误红**
// (慢只可能让「第二个进不去」更容易成立);而**去掉串行化**之后,
// 第二个会**立刻**进去 ⇒ **必定**变红。
//
// ⚠️ **本机没有 gcc ⇒ `go test -race` 跑不了** ⇒ 这条用例是并发正确性的
// **唯一护栏** ⇒ 写得扎实一点:
//   - 断言一:**同一时刻在回调里的最大个数 == 1**(可重入的探针);
//   - 断言二:**新版本必须赢** —— 旧的那份不许后到先赢。
func TestAgentApplySnapshotIsSerialized(t *testing.T) {
	oldCfg := control.NodeConfig{Concurrency: 5}
	newCfg := control.NodeConfig{Concurrency: 6}

	var mu sync.Mutex
	// inside 是「当前在回调里的个数」;maxInside 是它的**最大值**。
	inside := 0
	maxInside := 0
	// applied 按调用顺序记下每次拿到的配置。
	applied := make([]control.NodeConfig, 0, 2)

	// enteredOld / enteredNew 是「进过回调」的信号(容量 1,重复进也不会阻塞)。
	enteredOld := make(chan struct{}, 1)
	enteredNew := make(chan struct{}, 1)
	// releaseOld 是「放行旧的那份」的闸门 —— 让它**后到**。
	releaseOld := make(chan struct{})

	apply := func(c control.NodeConfig) error {
		mu.Lock()
		inside++
		if inside > maxInside {
			maxInside = inside
		}
		applied = append(applied, c)
		mu.Unlock()

		if c.Concurrency == oldCfg.Concurrency {
			select {
			case enteredOld <- struct{}{}:
			default:
			}
			// ⚠️ **旧的那份在这里等着** —— 让它**后到**(制造「旧配置后到先赢」的现场)。
			<-releaseOld
		} else {
			select {
			case enteredNew <- struct{}{}:
			default:
			}
		}

		mu.Lock()
		inside--
		mu.Unlock()
		return nil
	}

	a := mustNew(t, Config{
		// ⚠️ **不发任何 HTTP 请求** —— 这条用例直接调 applySnapshot。
		MasterURL:   "http://127.0.0.1:1",
		NodeID:      "node-a",
		Secret:      testSecret,
		ApplyConfig: apply,
	})

	// release 幂等 —— t.Fatal 会提前退出,得保证闸门一定被放行(不留死锁的 goroutine)。
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseOld) }) }
	defer release()

	var wg sync.WaitGroup
	wg.Add(2)

	// ⚠️ **旧的那份先动手**(v5) —— 它会在回调里等着不放手。
	go func() {
		defer wg.Done()
		a.applySnapshot(&control.ConfigSnapshot{Version: 5, Config: oldCfg})
	}()

	// 等旧的那份**确实进了回调** —— 后面才有「第二个进不去」可言。
	select {
	case <-enteredOld:
	case <-time.After(5 * time.Second):
		t.Fatal("旧的 applySnapshot 没有进入 ApplyConfig 回调(测试本身有问题)")
	}

	// ⚠️ **新的那份(v6)并发动手** —— 在旧的那份还卡在回调里的时候。
	go func() {
		defer wg.Done()
		a.applySnapshot(&control.ConfigSnapshot{Version: 6, Config: newCfg})
	}()

	// ⚠️ **证明缺席** —— 第二个**进不去**回调(300ms 内)。
	select {
	case <-enteredNew:
		t.Fatal("两个 applySnapshot 同时进入了 ApplyConfig 回调 ⇒ 版本比较与应用不是原子的")
	case <-time.After(300 * time.Millisecond):
		// 第二个确实没进来 ⇒ 串行化生效。
	}

	// 放行旧的那份 —— 它会**后到**;串行化下,新的那份随后才轮到。
	release()

	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("两个 applySnapshot 都没结束(疑似死锁)")
	}

	mu.Lock()
	gotMax := maxInside
	gotApplied := append([]control.NodeConfig(nil), applied...)
	mu.Unlock()

	// ⚠️ **同一时刻只允许一个在回调里** —— 回调不可重入。
	if gotMax != 1 {
		t.Fatalf("同一时刻在 ApplyConfig 回调里的最大个数 = %d, 期望 1(必须串行化)", gotMax)
	}
	if len(gotApplied) != 2 {
		t.Fatalf("ApplyConfig 被调用 %d 次, 期望 2 次(实际=%v)", len(gotApplied), gotApplied)
	}
	// ⚠️ **新版本必须赢** —— 旧的那份后到,也不许把生效的配置退回去。
	if gotApplied[1] != newCfg {
		t.Fatalf("最后一次应用的配置 = %+v, 期望 %+v(旧配置不许后到先赢)", gotApplied[1], newCfg)
	}
	if v := a.currentConfigVersion(); v != 6 {
		t.Fatalf("本地配置版本 = %d, 期望 6(新版本必须赢,旧的不许把它退回去)", v)
	}
}

// T52.25b · `ApplyConfig` 回调里**可以反过来调 agent**(比如取 metrics)—— 不许死锁。
//
// ⚠️ **这条钉住「applyMu 必须是一把独立的锁」** —— 如果有人图省事**复用 `mu`**
// (持 `mu` 去调回调),回调里再取 `mu` 就**死锁** ⇒ 本例会超时失败。
// ⚠️ 这条是 brief 之外的**补充护栏**(brief 只点名了 T52.25)——
// 但「不许复用 mu」是这一轮修复的**根因约束**,值得钉死。
func TestAgentApplyConfigMayReenterAgent(t *testing.T) {
	// ⚠️ **回调里要用的 a** —— 先声明再赋值(闭包捕获变量)。
	var a *Agent
	var gotVersion int64
	finished := make(chan struct{})

	a = mustNew(t, Config{
		// ⚠️ **不发任何 HTTP 请求** —— 这条用例直接调 applySnapshot。
		MasterURL: "http://127.0.0.1:1",
		NodeID:    "node-a",
		Secret:    testSecret,
		ApplyConfig: func(control.NodeConfig) error {
			// ⚠️ **回调里反过来调 agent** —— metrics → currentConfigVersion → 持 `mu`。
			gotVersion = a.metrics()["config_version"]
			return nil
		},
	})

	go func() {
		a.applySnapshot(&control.ConfigSnapshot{Version: 3, Config: control.NodeConfig{Concurrency: 3}})
		close(finished)
	}()

	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("回调里反过来调 agent 之后一直没返回 ⇒ 死锁了(applyMu 必须独立于 mu)")
	}

	// ⚠️ **回调执行时版本还没记上** —— 记版本发生在回调**之后**。
	if gotVersion != 0 {
		t.Fatalf("回调里看到的 config_version = %d, 期望 0(记版本发生在回调之后)", gotVersion)
	}
	if v := a.currentConfigVersion(); v != 3 {
		t.Fatalf("本地配置版本 = %d, 期望 3", v)
	}
}
