package control

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestNodeConfigValidate —— 配置的结构校验(只查非负)。
//
// ⚠️ **零值必须放行** —— 0 在每一项里都有「不限流 / 用节点默认值」的含义,
// 不是「非法」;把它们判成非法会让规则文件一个字段都写不出来。
func TestNodeConfigValidate(t *testing.T) {
	t.Run("全零 ⇒ 合法", func(t *testing.T) {
		var c NodeConfig
		if err := c.Validate(); err != nil {
			t.Fatalf("零值配置应当合法,却报错: %v", err)
		}
	})
	t.Run("正常值 ⇒ 合法", func(t *testing.T) {
		c := NodeConfig{Concurrency: 4, Rate: 2.5, Burst: 8, GlobalRate: 10, GlobalBurst: 20}
		if err := c.Validate(); err != nil {
			t.Fatalf("正常配置应当合法,却报错: %v", err)
		}
	})
	for _, tc := range []struct {
		name string
		cfg  NodeConfig
		want string
	}{
		{"并发数为负", NodeConfig{Concurrency: -1}, "并发数"},
		{"每调用方速率为负", NodeConfig{Rate: -0.5}, "每调用方速率"},
		{"每调用方桶容量为负", NodeConfig{Burst: -1}, "每调用方桶容量"},
		{"全局速率为负", NodeConfig{GlobalRate: -1}, "全局速率"},
		{"全局桶容量为负", NodeConfig{GlobalBurst: -3}, "全局桶容量"},
	} {
		t.Run(tc.name+" ⇒ 报错", func(t *testing.T) {
			err := tc.cfg.Validate()
			if err == nil {
				t.Fatalf("%v 应当被 Validate 拦下", tc.cfg)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误文本里应提到 %q,实际: %v", tc.want, err)
			}
		})
	}
}

// TestNewer —— 版本比较必须**严格大于**。
//
// ⚠️ **相等 ⇒ 不重复应用** —— 同一个版本号的心跳每次都到,幂等是刚需。
// ⚠️ **更小 ⇒ 乱序到达的旧配置** —— 收下就会把新配置覆盖回去。
func TestNewer(t *testing.T) {
	for _, tc := range []struct {
		name     string
		incoming uint64
		local    uint64
		want     bool
	}{
		{"更大 ⇒ 新的", 2, 1, true},
		{"相等 ⇒ 不新的(幂等)", 1, 1, false},
		{"更小 ⇒ 乱序的旧配置", 1, 2, false},
		{"0 对 0 ⇒ 不新的", 0, 0, false},
		{"更大对 0 ⇒ 新的", 1, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Newer(tc.incoming, tc.local); got != tc.want {
				t.Fatalf("Newer(%d, %d) = %v, 期望 %v", tc.incoming, tc.local, got, tc.want)
			}
		})
	}
}

// TestConfigJSONContract —— 配置的 JSON 字段名是**线上契约**。
//
// ⚠️ 主控写、节点读 —— 字段名一漂,两边就悄悄对不上(而且不会报错,
// 只是「限流规则没生效」这种很难查的现象)。
func TestConfigJSONContract(t *testing.T) {
	t.Run("NodeConfig", func(t *testing.T) {
		raw, err := json.Marshal(NodeConfig{})
		if err != nil {
			t.Fatalf("json.Marshal 失败: %v", err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatalf("json.Unmarshal 失败: %v", err)
		}
		want := []string{"concurrency", "rate", "burst", "global_rate", "global_burst"}
		for _, name := range want {
			if _, ok := fields[name]; !ok {
				t.Fatalf("NodeConfig 的 JSON 里没有字段 %q(实际=%v)", name, fields)
			}
		}
		// ⚠️ **字段集不许多出别的** —— 多一个字段同样会让两边漂。
		if len(fields) != len(want) {
			t.Fatalf("NodeConfig 的 JSON 字段数 = %d, 期望 %d(实际=%v)", len(fields), len(want), fields)
		}
	})

	t.Run("ConfigSnapshot", func(t *testing.T) {
		raw, err := json.Marshal(ConfigSnapshot{})
		if err != nil {
			t.Fatalf("json.Marshal 失败: %v", err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			t.Fatalf("json.Unmarshal 失败: %v", err)
		}
		want := []string{"version", "config"}
		for _, name := range want {
			if _, ok := fields[name]; !ok {
				t.Fatalf("ConfigSnapshot 的 JSON 里没有字段 %q(实际=%v)", name, fields)
			}
		}
		if len(fields) != len(want) {
			t.Fatalf("ConfigSnapshot 的 JSON 字段数 = %d, 期望 %d(实际=%v)", len(fields), len(want), fields)
		}
	})

	t.Run("响应里的 config 字段(有配置时才出现)", func(t *testing.T) {
		// ⚠️ **nil ⇒ 字段整个不出现** —— 节点看到「没有 config 字段」
		// 与「config 为 null」必须是同一件事(omitempty + 指针)。
		raw, err := json.Marshal(RegisterResponse{NodeID: "node-a"})
		if err != nil {
			t.Fatalf("json.Marshal 失败: %v", err)
		}
		if strings.Contains(string(raw), "config") {
			t.Fatalf("没有配置时不该出现 config 字段,实际: %s", raw)
		}
		raw, err = json.Marshal(RegisterResponse{NodeID: "node-a", Config: &ConfigSnapshot{Version: 3}})
		if err != nil {
			t.Fatalf("json.Marshal 失败: %v", err)
		}
		if !strings.Contains(string(raw), "\"config\"") {
			t.Fatalf("有配置时应当出现 config 字段,实际: %s", raw)
		}
	})
}
