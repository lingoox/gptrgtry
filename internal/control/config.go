package control

import "fmt"

// NodeConfig 是「主控下发给节点的运行参数」—— **全量快照**。
//
// ⚠️ **全量,不做增量合并** —— 每次下发都是一份完整的运行参数,
// 节点收到就**整体替换**,不跟旧配置合并。
// ⇒ 推论:**规则文件里每一项都得写全** —— 漏写的那项就是零值,
// 零值的含义见每个字段的注释。
type NodeConfig struct {
	// Concurrency 是并发上界(决定每次取号加载多少账号)。0 ⇒ 视为 1。
	Concurrency int `json:"concurrency"`
	// Rate 是每个调用方每秒的令牌数(1 个令牌 = 1 张图)。0 ⇒ 不限流。
	Rate float64 `json:"rate"`
	// Burst 是每个调用方的桶容量(允许的突发张数)。0 ⇒ 用节点自己的默认值。
	Burst int `json:"burst"`
	// GlobalRate 是全网关每秒的令牌数。0 ⇒ 不限流。
	GlobalRate float64 `json:"global_rate"`
	// GlobalBurst 是全网关的桶容量。0 ⇒ 用节点自己的默认值。
	GlobalBurst int `json:"global_burst"`
}

// ConfigSnapshot 是「一份配置 + 它的版本号」。
type ConfigSnapshot struct {
	// Version 是版本号 —— 主控维护,**单调递增**。
	//
	// ⚠️ **0 表示「主控手上没有配置」** —— 节点收到 version=0 一律**不应用**,
	// 继续用它自己的本地设置。
	Version uint64 `json:"version"`
	// Config 是全量配置。
	Config NodeConfig `json:"config"`
}

// Newer 判断「收到的配置是不是比手上的新」。
//
// ⚠️ **必须严格大于** ——
//   - 相等 ⇒ 同一份,重复到达 ⇒ **不重复应用**(幂等);
//   - 小于 ⇒ **乱序到达**的旧配置,必须丢掉。
func Newer(incoming, local uint64) bool {
	return incoming > local
}

// Validate 检查配置**结构上**能不能用。
//
// ⚠️ **这里只查结构(非负)** —— 「桶容量 >= MaxImages」是**网关侧**的语义
// (internal/gateway.MaxImages),control 这一层**不许 import 网关**。
// ⇒ 语义上的越界由**节点侧应用时**拒绝(见 agent 的 ApplyConfig 回调):
// 节点报错并**保留旧配置**,主控从节点的 config_version 就能看出来没生效。
func (c NodeConfig) Validate() error {
	if c.Concurrency < 0 {
		return fmt.Errorf("配置: 并发数 %d 不能为负", c.Concurrency)
	}
	if c.Rate < 0 {
		return fmt.Errorf("配置: 每调用方速率 %g 不能为负", c.Rate)
	}
	if c.Burst < 0 {
		return fmt.Errorf("配置: 每调用方桶容量 %d 不能为负", c.Burst)
	}
	if c.GlobalRate < 0 {
		return fmt.Errorf("配置: 全局速率 %g 不能为负", c.GlobalRate)
	}
	if c.GlobalBurst < 0 {
		return fmt.Errorf("配置: 全局桶容量 %d 不能为负", c.GlobalBurst)
	}
	return nil
}
