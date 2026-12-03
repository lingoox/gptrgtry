package master

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/control"
)

// writeRules 写一份规则文件(测试里的 JSON,不含任何凭据)。
func writeRules(t *testing.T, path string, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("写规则文件失败: %v", err)
	}
}

// rulesPath 在临时目录里造一条规则文件路径(文件还不存在)。
func rulesPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "rules.json")
}

// assertSnapshot 断言快照的版本号与配置内容。
func assertSnapshot(t *testing.T, snap *control.ConfigSnapshot, wantVersion uint64, wantCfg control.NodeConfig) {
	t.Helper()
	if snap == nil {
		t.Fatalf("快照是 nil,期望版本 %d 的配置 %+v", wantVersion, wantCfg)
	}
	if snap.Version != wantVersion {
		t.Fatalf("快照版本 = %d, 期望 %d", snap.Version, wantVersion)
	}
	if !reflect.DeepEqual(snap.Config, wantCfg) {
		t.Fatalf("快照配置 = %+v, 期望 %+v", snap.Config, wantCfg)
	}
}

// T52.1 · 规则文件读不到 ⇒ 报错,**旧配置不变**。
//
// ⚠️ **为什么这条最要紧**:运维把文件挪走/权限搞错 ⇒ 如果这里把配置清零,
// 正在跑的节点会突然拿不到并发数与限流规则(要么退回本地默认,要么裸奔)。
func TestConfigStore_规则文件读不到时旧配置不变(t *testing.T) {
	path := rulesPath(t)
	cs := NewConfigStore(path)

	// 先有一份好配置。
	want := control.NodeConfig{Concurrency: 4, Rate: 2, Burst: 8, GlobalRate: 10, GlobalBurst: 20}
	writeRules(t, path, `{"concurrency":4,"rate":2,"burst":8,"global_rate":10,"global_burst":20}`)
	if changed, err := cs.Reload(); err != nil || !changed {
		t.Fatalf("首次重读应当成功且 changed=true,实际 changed=%v err=%v", changed, err)
	}
	assertSnapshot(t, cs.Snapshot(), 1, want)

	// ⚠️ **文件没了** —— 典型的「运维把文件挪走了」。
	if err := os.Remove(path); err != nil {
		t.Fatalf("删规则文件失败: %v", err)
	}
	changed, err := cs.Reload()
	if err == nil {
		t.Fatal("文件读不到时应当报错")
	}
	if changed {
		t.Fatal("文件读不到时 changed 应当是 false")
	}
	// ⚠️ **旧配置必须原封不动** —— 版本号也不许动。
	assertSnapshot(t, cs.Snapshot(), 1, want)
}

// T52.2 · 规则文件不是合法 JSON ⇒ 报错,旧配置不变。
func TestConfigStore_规则文件不是合法JSON时旧配置不变(t *testing.T) {
	path := rulesPath(t)
	cs := NewConfigStore(path)

	want := control.NodeConfig{Concurrency: 4, Rate: 2, Burst: 8, GlobalRate: 10, GlobalBurst: 20}
	writeRules(t, path, `{"concurrency":4,"rate":2,"burst":8,"global_rate":10,"global_burst":20}`)
	if changed, err := cs.Reload(); err != nil || !changed {
		t.Fatalf("首次重读应当成功且 changed=true,实际 changed=%v err=%v", changed, err)
	}

	writeRules(t, path, `{"concurrency": 4, 这不是 JSON`)
	changed, err := cs.Reload()
	if err == nil {
		t.Fatal("JSON 非法时应当报错")
	}
	if changed {
		t.Fatal("JSON 非法时 changed 应当是 false")
	}
	assertSnapshot(t, cs.Snapshot(), 1, want)
}

// T52.3 · 规则文件内容非法(负数)⇒ Validate 拦下,旧配置不变。
//
// ⚠️ **负数必须在这里就被拒** —— 限流器的速率/桶容量为负会直接崩掉限流器。
func TestConfigStore_规则文件内容非法时旧配置不变(t *testing.T) {
	path := rulesPath(t)
	cs := NewConfigStore(path)

	want := control.NodeConfig{Concurrency: 4, Rate: 2, Burst: 8, GlobalRate: 10, GlobalBurst: 20}
	writeRules(t, path, `{"concurrency":4,"rate":2,"burst":8,"global_rate":10,"global_burst":20}`)
	if changed, err := cs.Reload(); err != nil || !changed {
		t.Fatalf("首次重读应当成功且 changed=true,实际 changed=%v err=%v", changed, err)
	}

	// 逐个字段来一遍负数 —— 免得只测了其中一个字段就以为全都拦住了。
	for _, tc := range []struct {
		name string
		body string
	}{
		{"并发数为负", `{"concurrency":-1}`},
		{"速率为负", `{"rate":-1}`},
		{"桶容量为负", `{"burst":-1}`},
		{"全局速率为负", `{"global_rate":-1}`},
		{"全局桶容量为负", `{"global_burst":-1}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeRules(t, path, tc.body)
			changed, err := cs.Reload()
			if err == nil {
				t.Fatalf("%s 应当被 Validate 拦下", tc.name)
			}
			if changed {
				t.Fatalf("%s 时 changed 应当是 false", tc.name)
			}
			assertSnapshot(t, cs.Snapshot(), 1, want)
		})
	}
}

// T52.4 · 首次读到有效配置 ⇒ changed=true、版本号 1、内容与文件一致。
func TestConfigStore_首次读到有效配置(t *testing.T) {
	path := rulesPath(t)
	cs := NewConfigStore(path)
	writeRules(t, path, `{"concurrency":4,"rate":2.5,"burst":8,"global_rate":10,"global_burst":20}`)

	changed, err := cs.Reload()
	if err != nil {
		t.Fatalf("重读应当成功,却报错: %v", err)
	}
	if !changed {
		t.Fatal("首次读到配置时 changed 应当是 true")
	}
	assertSnapshot(t, cs.Snapshot(), 1, control.NodeConfig{
		Concurrency: 4, Rate: 2.5, Burst: 8, GlobalRate: 10, GlobalBurst: 20,
	})
}

// T52.5 · 内容没变 ⇒ changed=false,**版本号不变**。
//
// ⚠️ **版本号不许每次重读都 +1** —— 主控是按固定间隔重读的;
// 每轮都 +1 的话,节点的版本号会追着涨,「比大小」就失去意义了。
func TestConfigStore_内容没变时版本号不变(t *testing.T) {
	path := rulesPath(t)
	cs := NewConfigStore(path)
	body := `{"concurrency":4,"rate":2.5,"burst":8,"global_rate":10,"global_burst":20}`
	writeRules(t, path, body)

	if changed, err := cs.Reload(); err != nil || !changed {
		t.Fatalf("首次重读应当成功且 changed=true,实际 changed=%v err=%v", changed, err)
	}
	for i := 0; i < 3; i++ {
		changed, err := cs.Reload()
		if err != nil {
			t.Fatalf("第 %d 次重读应当成功,却报错: %v", i+2, err)
		}
		if changed {
			t.Fatalf("第 %d 次重读时内容没变,changed 应当是 false", i+2)
		}
	}
	assertSnapshot(t, cs.Snapshot(), 1, control.NodeConfig{
		Concurrency: 4, Rate: 2.5, Burst: 8, GlobalRate: 10, GlobalBurst: 20,
	})
}

// T52.6 · 内容变了 ⇒ changed=true、**版本号 +1**、配置**整体替换**。
//
// ⚠️ **「整体替换」不是「合并」** —— 第二次只写了 concurrency,
// 其余几项就都该回到零值(零值 = 不限流 / 用节点默认值),
// 不许保留上一份里的旧值。
func TestConfigStore_内容变了时版本号加一并整体替换(t *testing.T) {
	path := rulesPath(t)
	cs := NewConfigStore(path)
	writeRules(t, path, `{"concurrency":4,"rate":2.5,"burst":8,"global_rate":10,"global_burst":20}`)
	if changed, err := cs.Reload(); err != nil || !changed {
		t.Fatalf("首次重读应当成功且 changed=true,实际 changed=%v err=%v", changed, err)
	}

	writeRules(t, path, `{"concurrency":2}`)
	changed, err := cs.Reload()
	if err != nil {
		t.Fatalf("重读应当成功,却报错: %v", err)
	}
	if !changed {
		t.Fatal("内容变了时 changed 应当是 true")
	}
	// ⚠️ **版本号必须 +1** —— 节点靠它判断「这份是不是新的」。
	assertSnapshot(t, cs.Snapshot(), 2, control.NodeConfig{Concurrency: 2})
}

// T52.7 · 没配置文件 ⇒ 不启用下发:Reload 不报错、Snapshot 恒为 nil。
//
// ⚠️ **节点看到 nil 就保持自己的本地设置** —— 这就是「不挂控制面」的语义。
func TestConfigStore_没配置文件时不下发(t *testing.T) {
	cs := NewConfigStore("")

	if cs.Path() != "" {
		t.Fatalf("Path() = %q, 期望空串", cs.Path())
	}
	changed, err := cs.Reload()
	if err != nil {
		t.Fatalf("没给规则文件时 Reload 不该报错,却报错: %v", err)
	}
	if changed {
		t.Fatal("没给规则文件时 changed 应当是 false")
	}
	if snap := cs.Snapshot(); snap != nil {
		t.Fatalf("没给规则文件时快照应当恒为 nil,实际: %+v", snap)
	}

	// ⚠️ **nil 仓库本身也要安全** —— Server 没挂 ConfigStore 时就是它。
	var nilStore *ConfigStore
	if nilStore.Path() != "" {
		t.Fatalf("nil 仓库的 Path() = %q, 期望空串", nilStore.Path())
	}
	if changed, err := nilStore.Reload(); err != nil || changed {
		t.Fatalf("nil 仓库的 Reload 应当是 (false, nil),实际 changed=%v err=%v", changed, err)
	}
	if snap := nilStore.Snapshot(); snap != nil {
		t.Fatalf("nil 仓库的快照应当是 nil,实际: %+v", snap)
	}
}

// newConfigServer 起一个带配置仓库的假主控(httptest,全程离线)。
func newConfigServer(t *testing.T, clk *testClock, secrets map[string]string, cs *ConfigStore) *httptest.Server {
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
	srv := httptest.NewServer(NewServer(reg, secrets, WithConfigStore(cs)).Handler())
	t.Cleanup(srv.Close)
	return srv
}

// T52.23 · 规则文件里**字段名拼错** ⇒ 必须报错,并沿用旧配置。
//
// ⚠️ **为什么这条最要紧**:普通 `json.Unmarshal` 遇到不认识的字段名
// (`globalRate`,而 json tag 是 `global_rate`)**照单全收地忽略掉** ⇒
// 不报错、不留痕迹 ⇒ **全局限流被静默关掉**,运维以为限流开着、其实没开。
// ⇒ 必须用 `DisallowUnknownFields` 让它**报错**。
func TestConfigStore_字段名拼错时报错并沿用旧配置(t *testing.T) {
	path := rulesPath(t)
	cs := NewConfigStore(path)

	want := control.NodeConfig{Concurrency: 4, Rate: 2, Burst: 8, GlobalRate: 10, GlobalBurst: 20}
	writeRules(t, path, `{"concurrency":4,"rate":2,"burst":8,"global_rate":10,"global_burst":20}`)
	if changed, err := cs.Reload(); err != nil || !changed {
		t.Fatalf("首次重读应当成功且 changed=true,实际 changed=%v err=%v", changed, err)
	}

	t.Run("字段名拼错(globalRate)", func(t *testing.T) {
		writeRules(t, path, `{"concurrency":4,"globalRate":5,"RATE":9}`)
		changed, err := cs.Reload()
		if err == nil {
			t.Fatal("字段名拼错时应当报错(否则限流会被静默关掉)")
		}
		if changed {
			t.Fatal("字段名拼错时 changed 应当是 false")
		}
		// ⚠️ **错误文本要点名那个字段** —— 运维得知道打错了哪个字。
		if !strings.Contains(err.Error(), "globalRate") {
			t.Fatalf("错误文本里应当点名 globalRate,实际: %v", err)
		}
		// ⚠️ **旧配置必须原封不动** —— 版本号也不许动。
		assertSnapshot(t, cs.Snapshot(), 1, want)
	})

	t.Run("文件里有第二个 JSON", func(t *testing.T) {
		// ⚠️ **`Decode` 只读第一个** —— 后面的会被静默忽略 ⇒ 也要报错。
		writeRules(t, path, `{"concurrency":4} {"concurrency":9}`)
		changed, err := cs.Reload()
		if err == nil {
			t.Fatal("文件里有第二个 JSON 时应当报错")
		}
		if changed {
			t.Fatal("文件里有第二个 JSON 时 changed 应当是 false")
		}
		assertSnapshot(t, cs.Snapshot(), 1, want)
	})
}
