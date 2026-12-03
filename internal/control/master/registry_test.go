package master

import (
	"errors"
	"testing"
	"time"

	"gptrgtry/internal/control"
)

// testClock 是**可推进的固定时钟** —— 测试里靠它推进时间,不许 time.Sleep。
type testClock struct {
	t time.Time
}

func newTestClock() *testClock {
	return &testClock{t: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)}
}

func (c *testClock) now() time.Time { return c.t }

// advance 把时钟往前拨 d。
func (c *testClock) advance(d time.Duration) { c.t = c.t.Add(d) }

// newTestRegistry 造一个用固定时钟的目录。
//
// ⚠️ TTL(30s) 必须大于心跳间隔(10s) —— 与生产默认值同比例,便于断言状态机的边界。
func newTestRegistry(t *testing.T, clk *testClock) *Registry {
	t.Helper()
	reg, err := New(Options{
		HeartbeatInterval: 10 * time.Second,
		TTL:               30 * time.Second,
		Grace:             30 * time.Second,
		Now:               clk.now,
	})
	if err != nil {
		t.Fatalf("New 应当成功,却报错: %v", err)
	}
	return reg
}

// regOpts 是目录的生效选项(断言默认值的用)。
func regOpts(t *testing.T, reg *Registry) Options {
	t.Helper()
	return reg.Options()
}

// T51.1 · 注册 —— 列表里有它、状态 healthy、地址与版本都在。
func TestRegistryRegister(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	resp, err := reg.Register(control.RegisterRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Addr:      "10.0.0.1:8080",
		Version:   "v1.2.3",
		StartedAt: clk.t.Add(-time.Minute),
	})
	if err != nil {
		t.Fatalf("Register 应当成功,却报错: %v", err)
	}
	if resp.NodeID != "node-a" {
		t.Fatalf("RegisterResponse.NodeID = %q, 期望 %q", resp.NodeID, "node-a")
	}
	if resp.HeartbeatIntervalSeconds != 10 || resp.TTLSeconds != 30 {
		t.Fatalf("RegisterResponse 的时间参数 = (%d,%d), 期望 (10,30)",
			resp.HeartbeatIntervalSeconds, resp.TTLSeconds)
	}

	list := reg.List()
	if len(list) != 1 {
		t.Fatalf("列表节点数 = %d, 期望 1", len(list))
	}
	info := list[0]
	if info.NodeID != "node-a" {
		t.Fatalf("NodeID = %q, 期望 %q", info.NodeID, "node-a")
	}
	if info.State != control.StateHealthy {
		t.Fatalf("State = %q, 期望 %q", info.State, control.StateHealthy)
	}
	if info.Addr != "10.0.0.1:8080" {
		t.Fatalf("Addr = %q, 期望 %q", info.Addr, "10.0.0.1:8080")
	}
	if info.Version != "v1.2.3" {
		t.Fatalf("Version = %q, 期望 %q", info.Version, "v1.2.3")
	}
	if info.SessionID != "sess-1" {
		t.Fatalf("SessionID = %q, 期望 %q", info.SessionID, "sess-1")
	}
	if !info.LastHeartbeat.Equal(clk.t) {
		t.Fatalf("LastHeartbeat = %v, 期望 %v", info.LastHeartbeat, clk.t)
	}
	if !info.RegisteredAt.Equal(clk.t) {
		t.Fatalf("RegisteredAt = %v, 期望 %v", info.RegisteredAt, clk.t)
	}
}

// T51.2 · 注册幂等 —— 同 node_id 换 session_id 再注册:不报错、还是一条、session 已更新。
func TestRegistryRegisterUpsert(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	if _, err := reg.Register(control.RegisterRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Addr:      "10.0.0.1:8080",
		Version:   "v1.2.3",
	}); err != nil {
		t.Fatalf("首次 Register 应当成功,却报错: %v", err)
	}
	clk.advance(5 * time.Second)
	// ⚠️ 换一个 session_id(= 节点重启过)再来注册 —— **不许报错**,要覆盖。
	if _, err := reg.Register(control.RegisterRequest{
		NodeID:    "node-a",
		SessionID: "sess-2",
		Addr:      "10.0.0.2:8080",
		Version:   "v1.2.4",
	}); err != nil {
		t.Fatalf("重复注册应当是 upsert(不报错),却报错: %v", err)
	}

	list := reg.List()
	if len(list) != 1 {
		t.Fatalf("重复注册后列表节点数 = %d, 期望 1(upsert 不该产生第二条)", len(list))
	}
	if list[0].SessionID != "sess-2" {
		t.Fatalf("SessionID = %q, 期望更新成 %q", list[0].SessionID, "sess-2")
	}
	if list[0].Addr != "10.0.0.2:8080" {
		t.Fatalf("Addr = %q, 期望被覆盖成 %q", list[0].Addr, "10.0.0.2:8080")
	}
	if !list[0].RegisteredAt.Equal(clk.t) {
		t.Fatalf("RegisteredAt = %v, 期望刷新成 %v", list[0].RegisteredAt, clk.t)
	}
}

// T51.3 · 心跳 —— LastHeartbeat 前移、状态仍 healthy。
func TestRegistryHeartbeat(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	if _, err := reg.Register(control.RegisterRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Addr:      "10.0.0.1:8080",
		Version:   "v1.2.3",
	}); err != nil {
		t.Fatalf("Register 应当成功,却报错: %v", err)
	}
	before, err := reg.Get("node-a")
	if err != nil {
		t.Fatalf("Get 应当成功,却报错: %v", err)
	}

	clk.advance(5 * time.Second)
	resp, err := reg.Heartbeat(control.HeartbeatRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
	})
	if err != nil {
		t.Fatalf("Heartbeat 应当成功,却报错: %v", err)
	}
	if !resp.OK {
		t.Fatalf("HeartbeatResponse.OK = false, 期望 true")
	}
	if resp.HeartbeatIntervalSeconds != 10 {
		t.Fatalf("HeartbeatIntervalSeconds = %d, 期望 10", resp.HeartbeatIntervalSeconds)
	}

	after, err := reg.Get("node-a")
	if err != nil {
		t.Fatalf("Get 应当成功,却报错: %v", err)
	}
	if !after.LastHeartbeat.After(before.LastHeartbeat) {
		t.Fatalf("LastHeartbeat 没有前移: 前=%v 后=%v", before.LastHeartbeat, after.LastHeartbeat)
	}
	if !after.LastHeartbeat.Equal(clk.t) {
		t.Fatalf("LastHeartbeat = %v, 期望推进到 %v", after.LastHeartbeat, clk.t)
	}
	if after.State != control.StateHealthy {
		t.Fatalf("State = %q, 期望 %q", after.State, control.StateHealthy)
	}
}

// T51.4 · 状态机 —— 推过 TTL ⇒ suspect;再推过 TTL+Grace ⇒ lost。
//
// ⚠️ **两段都要断言**(先 suspect 再 lost),只断言一个的话,「永远 suspect」的坏实现也能过。
func TestRegistryStateMachine(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	if _, err := reg.Register(control.RegisterRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Addr:      "10.0.0.1:8080",
		Version:   "v1.2.3",
	}); err != nil {
		t.Fatalf("Register 应当成功,却报错: %v", err)
	}

	// 刚注册 ⇒ healthy。
	if info, _ := reg.Get("node-a"); info.State != control.StateHealthy {
		t.Fatalf("刚注册的 State = %q, 期望 %q", info.State, control.StateHealthy)
	}

	// 推过 TTL(30s)但没过 TTL+Grace(60s)⇒ suspect。
	clk.advance(31 * time.Second)
	info, err := reg.Get("node-a")
	if err != nil {
		t.Fatalf("Get 应当成功,却报错: %v", err)
	}
	if info.State != control.StateSuspect {
		t.Fatalf("过了 TTL 后的 State = %q, 期望 %q", info.State, control.StateSuspect)
	}

	// 再推过 TTL+Grace ⇒ lost。
	clk.advance(31 * time.Second)
	info, err = reg.Get("node-a")
	if err != nil {
		t.Fatalf("Get 应当成功,却报错: %v", err)
	}
	if info.State != control.StateLost {
		t.Fatalf("过了 TTL+Grace 后的 State = %q, 期望 %q", info.State, control.StateLost)
	}
}

// T51.5 · session 不符 —— 心跳的 session_id 与注册的不一致 ⇒ ErrUnknownNode(HTTP 侧是 404)。
func TestRegistryHeartbeatSessionMismatch(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	if _, err := reg.Register(control.RegisterRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Addr:      "10.0.0.1:8080",
		Version:   "v1.2.3",
	}); err != nil {
		t.Fatalf("Register 应当成功,却报错: %v", err)
	}

	_, err := reg.Heartbeat(control.HeartbeatRequest{
		NodeID:    "node-a",
		SessionID: "sess-other",
	})
	if err == nil {
		t.Fatalf("session_id 不符时 Heartbeat 应当报错,却成功了")
	}
	if !errors.Is(err, ErrUnknownNode) {
		t.Fatalf("错误 = %v, 期望是 ErrUnknownNode", err)
	}
}

// T51.6 · 主动下线 —— draining=true ⇒ 状态 draining;再推过 TTL+Grace ⇒ 仍是 draining(终态)。
func TestRegistryDrainingIsTerminal(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	if _, err := reg.Register(control.RegisterRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Addr:      "10.0.0.1:8080",
		Version:   "v1.2.3",
	}); err != nil {
		t.Fatalf("Register 应当成功,却报错: %v", err)
	}

	if _, err := reg.Heartbeat(control.HeartbeatRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Draining:  true,
	}); err != nil {
		t.Fatalf("Heartbeat 应当成功,却报错: %v", err)
	}
	info, err := reg.Get("node-a")
	if err != nil {
		t.Fatalf("Get 应当成功,却报错: %v", err)
	}
	if info.State != control.StateDraining {
		t.Fatalf("宣告下线后的 State = %q, 期望 %q", info.State, control.StateDraining)
	}

	// ⚠️ draining 是**终态** —— 推过 TTL+Grace 也不该变成 suspect/lost。
	clk.advance(120 * time.Second)
	info, err = reg.Get("node-a")
	if err != nil {
		t.Fatalf("Get 应当成功,却报错: %v", err)
	}
	if info.State != control.StateDraining {
		t.Fatalf("过了 TTL+Grace 后的 State = %q, 期望仍是 %q", info.State, control.StateDraining)
	}
}

// T51.7 · 排序 —— 注册三个乱序的节点 ⇒ 列表按 node_id 升序。
func TestRegistryListSorted(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	for _, id := range []string{"node-c", "node-a", "node-b"} {
		if _, err := reg.Register(control.RegisterRequest{
			NodeID:    id,
			SessionID: "sess-" + id,
			Addr:      "10.0.0.1:8080",
			Version:   "v1.2.3",
		}); err != nil {
			t.Fatalf("Register(%s) 应当成功,却报错: %v", id, err)
		}
	}

	list := reg.List()
	if len(list) != 3 {
		t.Fatalf("列表节点数 = %d, 期望 3", len(list))
	}
	want := []string{"node-a", "node-b", "node-c"}
	for i, id := range want {
		if list[i].NodeID != id {
			t.Fatalf("列表第 %d 个 = %q, 期望 %q(整个列表=%v)", i, list[i].NodeID, id, listIDs(list))
		}
	}
}

// T51.11 · 构造期校验 —— TTL <= 心跳间隔 ⇒ master.New 直接报错。
func TestNewRejectsTTLNotGreaterThanHeartbeat(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts Options
	}{
		{"TTL 等于心跳间隔", Options{HeartbeatInterval: 10 * time.Second, TTL: 10 * time.Second}},
		{"TTL 小于心跳间隔", Options{HeartbeatInterval: 10 * time.Second, TTL: 5 * time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg, err := New(tc.opts)
			if err == nil {
				t.Fatalf("New 应当报错,却成功了(reg=%v)", reg)
			}
			if reg != nil {
				t.Fatalf("New 报错时应当返回 nil registry,却返回了 %v", reg)
			}
		})
	}
}

// TestNewRejectsTTLWithDefaults —— 只给 TTL、不给心跳间隔时,默认值(10s)参与比较。
func TestNewRejectsTTLWithDefaults(t *testing.T) {
	if _, err := New(Options{TTL: 5 * time.Second}); err == nil {
		t.Fatalf("TTL(5s) 小于默认心跳间隔(10s)时 New 应当报错,却成功了")
	}
}

// TestOptionsDefaults —— 零值兜底:心跳 10s / TTL 30s / **宽限 30s**。
//
// ⚠️ 这一条专门盯住「Grace 的零值兜底写成 `< 0`」那个坑 ——
// 写成 `< 0` 时零值会变成宽限 0,节点一过 TTL 就直接判死(实测抓到过的真 bug)。
func TestOptionsDefaults(t *testing.T) {
	reg, err := New(Options{})
	if err != nil {
		t.Fatalf("New 应当成功,却报错: %v", err)
	}
	opts := regOpts(t, reg)
	if opts.HeartbeatInterval != control.DefaultHeartbeatInterval {
		t.Fatalf("默认心跳间隔 = %v, 期望 %v", opts.HeartbeatInterval, control.DefaultHeartbeatInterval)
	}
	if opts.TTL != control.DefaultTTL {
		t.Fatalf("默认 TTL = %v, 期望 %v", opts.TTL, control.DefaultTTL)
	}
	if opts.Grace != control.DefaultGrace {
		t.Fatalf("默认宽限 = %v, 期望 %v", opts.Grace, control.DefaultGrace)
	}
	if opts.Now == nil {
		t.Fatalf("默认时钟不许是 nil")
	}
}

// TestRegistryGraceZeroUsesDefault —— 零值宽限必须落到默认值,于是过了 TTL 是 suspect 而不是 lost。
func TestRegistryGraceZeroUsesDefault(t *testing.T) {
	clk := newTestClock()
	reg, err := New(Options{
		HeartbeatInterval: 10 * time.Second,
		TTL:               30 * time.Second,
		// ⚠️ 故意**不**给 Grace ⇒ 必须用默认值 30s。
		Now: clk.now,
	})
	if err != nil {
		t.Fatalf("New 应当成功,却报错: %v", err)
	}
	if _, err := reg.Register(control.RegisterRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Addr:      "10.0.0.1:8080",
		Version:   "v1.2.3",
	}); err != nil {
		t.Fatalf("Register 应当成功,却报错: %v", err)
	}
	clk.advance(31 * time.Second)
	info, err := reg.Get("node-a")
	if err != nil {
		t.Fatalf("Get 应当成功,却报错: %v", err)
	}
	if info.State != control.StateSuspect {
		t.Fatalf("零值宽限下过了 TTL 的 State = %q, 期望 %q(宽限应是默认的 %v)",
			info.State, control.StateSuspect, control.DefaultGrace)
	}
}

// TestRegistryInvalidNode —— node_id / session_id 为空 ⇒ ErrInvalidNode。
func TestRegistryInvalidNode(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	if _, err := reg.Register(control.RegisterRequest{SessionID: "sess-1"}); !errors.Is(err, ErrInvalidNode) {
		t.Fatalf("空 node_id 的 Register 错误 = %v, 期望 ErrInvalidNode", err)
	}
	if _, err := reg.Register(control.RegisterRequest{NodeID: "node-a"}); !errors.Is(err, ErrInvalidNode) {
		t.Fatalf("空 session_id 的 Register 错误 = %v, 期望 ErrInvalidNode", err)
	}
	if _, err := reg.Heartbeat(control.HeartbeatRequest{SessionID: "sess-1"}); !errors.Is(err, ErrInvalidNode) {
		t.Fatalf("空 node_id 的 Heartbeat 错误 = %v, 期望 ErrInvalidNode", err)
	}
	if _, err := reg.Heartbeat(control.HeartbeatRequest{NodeID: "node-a"}); !errors.Is(err, ErrInvalidNode) {
		t.Fatalf("空 session_id 的 Heartbeat 错误 = %v, 期望 ErrInvalidNode", err)
	}
}

// TestRegistryGetUnknownNode —— 取不存在的节点 ⇒ ErrUnknownNode。
func TestRegistryGetUnknownNode(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	if _, err := reg.Get("nope"); !errors.Is(err, ErrUnknownNode) {
		t.Fatalf("Get 不存在的节点错误 = %v, 期望 ErrUnknownNode", err)
	}
}

// TestRegistryHeartbeatUpdatesMetrics —— 心跳带指标 ⇒ 目录里的指标被刷新。
func TestRegistryHeartbeatUpdatesMetrics(t *testing.T) {
	clk := newTestClock()
	reg := newTestRegistry(t, clk)

	if _, err := reg.Register(control.RegisterRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Addr:      "10.0.0.1:8080",
		Version:   "v1.2.3",
		Metrics:   map[string]int64{"jobs": 1},
	}); err != nil {
		t.Fatalf("Register 应当成功,却报错: %v", err)
	}
	if _, err := reg.Heartbeat(control.HeartbeatRequest{
		NodeID:    "node-a",
		SessionID: "sess-1",
		Metrics:   map[string]int64{"jobs": 7},
	}); err != nil {
		t.Fatalf("Heartbeat 应当成功,却报错: %v", err)
	}
	info, err := reg.Get("node-a")
	if err != nil {
		t.Fatalf("Get 应当成功,却报错: %v", err)
	}
	if info.Metrics["jobs"] != 7 {
		t.Fatalf("Metrics[jobs] = %d, 期望 7", info.Metrics["jobs"])
	}
}

// listIDs 把列表里的 node_id 摘出来(报错信息用)。
func listIDs(list []control.NodeInfo) []string {
	out := make([]string, 0, len(list))
	for _, info := range list {
		out = append(out, info.NodeID)
	}
	return out
}
