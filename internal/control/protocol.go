// Package control 定义「控制面」的线上协议 —— 节点与主控之间说的话。
//
// ⚠️ 为什么单独一个包:agent 与 master 是两个方向的角色,却共享同一套线上类型
// ⇒ 放一个包里,两边 import 同一个,不许各写一份(漂了就对不上)。
//
// ⚠️ **这一层不许有业务逻辑** —— 只有类型、路径常量、状态常量、默认时间参数。
// 状态机在 internal/control/master,客户端在 internal/control/agent。
package control

import "time"

// 端点路径。
//
// ⚠️ **统一前缀 /control/v1/** —— 与网关自己的 /v1/images/generations 不会撞。
const (
	// PathRegister 是「节点注册」。
	PathRegister = "/control/v1/nodes/register"
	// PathHeartbeat 是「节点心跳」。
	PathHeartbeat = "/control/v1/nodes/heartbeat"
	// PathNodes 是「节点列表」。
	PathNodes = "/control/v1/nodes"
	// PathHealth 是「主控自身的健康」。
	PathHealth = "/control/v1/health"
)

// 节点状态。
//
// ⚠️ **由主控算,不许节点自己上报** —— 一个失联的节点永远说自己健康。
const (
	// StateHealthy 是「心跳在 TTL 内」。
	StateHealthy = "healthy"
	// StateSuspect 是「超过 TTL 没心跳」—— 宽限中,还在等。
	StateSuspect = "suspect"
	// StateLost 是「超过 TTL + 宽限」—— 判死。
	//
	// ⚠️ **它不触发任何动作** —— 账号租约的回收只认租约自己的 TTL(见 P5-3)。
	StateLost = "lost"
	// StateDraining 是「节点主动宣告下线」—— 计划内下线,不是崩了。
	StateDraining = "draining"
)

// 默认时间参数。
//
// ⚠️ **TTL 必须大于心跳间隔** —— 否则网络抖一下就把健康节点判死。
const (
	// DefaultHeartbeatInterval 是默认心跳间隔。
	DefaultHeartbeatInterval = 10 * time.Second
	// DefaultTTL 是「超过多久没心跳算过期」。
	DefaultTTL = 30 * time.Second
	// DefaultGrace 是「过期之后再宽限多久判死」。
	DefaultGrace = 30 * time.Second
)

// NodeInfo 是一个节点在主控眼里的样子。
type NodeInfo struct {
	// NodeID 是节点的稳定名(配置项,默认取主机名)—— 运维看的是它。
	NodeID string `json:"node_id"`
	// SessionID 是本次进程启动的随机 id —— 用来分辨「同一个节点重启了」。
	SessionID string `json:"session_id"`
	// Addr 是这个节点自己的监听地址。
	Addr string `json:"addr"`
	// Version 是节点程序版本。
	Version string `json:"version"`
	// StartedAt 是节点本次启动的时刻(UTC)。
	StartedAt time.Time `json:"started_at"`
	// State 是主控算出来的状态(StateHealthy 等)。
	State string `json:"state"`
	// LastHeartbeat 是主控收到的最后一次心跳时刻(UTC)。
	LastHeartbeat time.Time `json:"last_heartbeat"`
	// RegisteredAt 是本次注册时刻(UTC)—— 重新注册会刷新它。
	RegisteredAt time.Time `json:"registered_at"`
	// Metrics 是节点自报的业务指标(键值对,允许为空)。
	//
	// ⚠️ **不许放凭据** —— 这一份会被主控原样存下来并返回给读列表的人。
	Metrics map[string]int64 `json:"metrics,omitempty"`
}

// RegisterRequest 是「注册」的请求体。
type RegisterRequest struct {
	// NodeID 是稳定名 —— 必须与密钥对应的那一个一致,否则主控拒绝。
	NodeID string `json:"node_id"`
	// SessionID 是本次启动的随机 id。
	SessionID string `json:"session_id"`
	// Addr 是节点自己的监听地址。
	Addr string `json:"addr"`
	// Version 是节点程序版本。
	Version string `json:"version"`
	// StartedAt 是本次启动时刻(UTC)。
	StartedAt time.Time `json:"started_at"`
	// Metrics 是业务指标(可空)。
	Metrics map[string]int64 `json:"metrics,omitempty"`
}

// RegisterResponse 是「注册」的响应体。
type RegisterResponse struct {
	// NodeID 回显节点名(便于 agent 自检)。
	NodeID string `json:"node_id"`
	// HeartbeatIntervalSeconds 是主控要求的**心跳间隔**(秒)—— agent 按它来。
	HeartbeatIntervalSeconds int `json:"heartbeat_interval_seconds"`
	// TTLSeconds 是主控判「心跳过期」的时限(秒)。
	TTLSeconds int `json:"ttl_seconds"`
	// Config 是主控当前下发的运行参数;nil ⇒ **主控没有配置**,节点保持本地设置。
	//
	// ⚠️ **随注册响应一起给** —— 节点刚起来就该用主控的配置,不用干等一个心跳周期。
	Config *ConfigSnapshot `json:"config,omitempty"`
}

// HeartbeatRequest 是「心跳」的请求体。
type HeartbeatRequest struct {
	// NodeID 是稳定名 —— 必须与密钥对应的那一个一致,否则主控拒绝。
	NodeID string `json:"node_id"`
	// SessionID 是本次启动的随机 id —— 与注册的不一致 ⇒ 主控回 404。
	SessionID string `json:"session_id"`
	// Draining 表示「我要下线了」—— 主控把状态标成 draining。
	Draining bool `json:"draining,omitempty"`
	// Metrics 是业务指标(可空)。
	Metrics map[string]int64 `json:"metrics,omitempty"`
}

// HeartbeatResponse 是「心跳」的响应体。
type HeartbeatResponse struct {
	// OK 恒为 true(失败会走 4xx/5xx)。
	OK bool `json:"ok"`
	// HeartbeatIntervalSeconds 是主控要求的心跳间隔(秒)。
	HeartbeatIntervalSeconds int `json:"heartbeat_interval_seconds"`
	// Config 是主控当前下发的运行参数;nil ⇒ **主控没有配置**,节点保持本地设置。
	//
	// ⚠️ **随心跳响应一起给** —— 这是节点拿配置的主通道(每次心跳比一次版本)。
	Config *ConfigSnapshot `json:"config,omitempty"`
}

// NodeListResponse 是「节点列表」的响应体。
type NodeListResponse struct {
	// Nodes 是全部节点,按 node_id 升序。
	Nodes []NodeInfo `json:"nodes"`
}
