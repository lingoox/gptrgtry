package master

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"gptrgtry/internal/control"
)

// ConfigStore 是「主控手上的运行参数」。
//
// ⚠️ **真源是文件,内存里只是缓存** —— 主控重启后自己读回来,不需要持久化。
// ⚠️ **版本号只在一次主控生命周期内有效** —— 主控重启后版本从 1 重新开始;
// 节点那边靠「404 ⇒ 重置本地版本」来对齐(见 agent)。
type ConfigStore struct {
	// mu 保护下面所有字段。
	mu sync.Mutex
	// path 是规则文件路径;空 ⇒ **不启用下发**。
	path string
	// version 是当前版本号;0 ⇒ 还没有配置。
	version uint64
	// cfg 是当前配置。
	cfg control.NodeConfig
	// has 表示「已经有一份有效配置」。
	has bool
}

// NewConfigStore 造一个配置仓库。
//
// ⚠️ path 为空 ⇒ **不启用下发** —— 快照恒为 nil,节点保持自己的本地设置。
func NewConfigStore(path string) *ConfigStore {
	return &ConfigStore{path: path}
}

// Path 返回规则文件路径。
func (s *ConfigStore) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Reload 重读规则文件。
//
// ⚠️ **文件读不了 / 格式错 / 内容非法 ⇒ 保持旧配置不变** ——
// 运维打错一个字不该把正在跑的配置清零。
//
// 返回值 changed 表示「配置变了」(⇒ 版本号 +1)。
func (s *ConfigStore) Reload() (bool, error) {
	if s == nil || s.path == "" {
		return false, nil
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return false, fmt.Errorf("读规则文件 %s 失败: %w", s.path, err)
	}
	// ⚠️ **不许静默忽略拼错的字段名** —— `json.Unmarshal` 遇到 `globalRate`
	// (json tag 是 `global_rate`)**照单全收地忽略掉** ⇒ 全局限流被静默关掉,
	// 而且**不报错、不留痕迹** ⇒ 运维以为限流开着,其实没开。
	// ⇒ 用 `DisallowUnknownFields` 让它**报错** ⇒ 沿用旧配置 + 日志里看得见。
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var cfg control.NodeConfig
	if err := dec.Decode(&cfg); err != nil {
		return false, fmt.Errorf("规则文件 %s 不是合法的 JSON(或含不认识的字段): %w", s.path, err)
	}
	// ⚠️ **不许有第二个 JSON** —— `Decode` 只读第一个,后面的会被静默忽略。
	if dec.More() {
		return false, fmt.Errorf("规则文件 %s 里有多余的内容", s.path)
	}
	if err := cfg.Validate(); err != nil {
		return false, fmt.Errorf("规则文件 %s 内容不合法: %w", s.path, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// ⚠️ **内容一样就不动版本号** —— 否则每次重读都 +1,节点的版本号会追着涨。
	if s.has && s.cfg == cfg {
		return false, nil
	}
	s.cfg = cfg
	s.has = true
	// ⚠️ **版本号单调递增** —— 节点靠它判断「这份是不是新的」。
	//
	// ⚠️ **首份配置直接置 1,之后才自增** —— 0 是「主控手上没有配置」的哨兵值,
	// 下发出去的快照绝不能带 0(节点收到 version=0 一律不应用)。
	if s.version == 0 {
		s.version = 1
	} else {
		s.version++
	}
	return true, nil
}

// Snapshot 返回当前配置快照。
//
// ⚠️ **没有配置 ⇒ nil** —— 节点看到 nil 就保持自己的本地设置。
func (s *ConfigStore) Snapshot() *control.ConfigSnapshot {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.has {
		return nil
	}
	return &control.ConfigSnapshot{Version: s.version, Config: s.cfg}
}
