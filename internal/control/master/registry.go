// Package master 是「主控」侧:维护一张节点目录,并对外提供注册 / 心跳 / 查询。
//
// ⚠️ **目录在内存里,刻意不落库** —— 节点目录是**活性视图**,不是事实来源:
// 主控重启后目录全空,节点下一次心跳拿到 404 ⇒ 重新注册 ⇒ 目录自己长回来。
// ⇒ 好处:本卡**零新增基础设施**(不引数据库),主控重启也不丢任何「事实」。
//
// ⚠️ **节点目录不参与租约回收** —— 账号租约的回收只认租约自己的 TTL(见 P5-3)。
// 把「节点还活着吗」当成租约能否回收的依据,会让主控重启或网络分区
// 把账号**永久占死**(要人工重新导入,不可逆)。
package master

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"gptrgtry/internal/control"
)

// ErrUnknownNode 是「主控不认识这个节点」。
//
// ⚠️ **agent 收到它就该重新注册** —— 通常意味着主控重启过。
var ErrUnknownNode = errors.New("主控不认识这个节点")

// ErrInvalidNode 是「这条注册/心跳的信息不合法」。
var ErrInvalidNode = errors.New("节点信息不合法")

// Options 是目录的选项。
type Options struct {
	// HeartbeatInterval 是主控要求的心跳间隔。
	HeartbeatInterval time.Duration
	// TTL 是「超过多久没心跳算过期」。
	TTL time.Duration
	// Grace 是「过期后宽限多久判死」。
	//
	// ⚠️ **零值 = 用默认值** —— 写 `< 0` 兜底会让「没给宽限」变成「宽限 0」,
	// 于是节点一过 TTL 就直接判死(照 §十 第一轮的实测,这条是本方案自己抓出来的)。
	Grace time.Duration
	// Now 是时钟来源;nil ⇒ time.Now。
	//
	// ⚠️ 测试用固定时钟,**不用 time.Sleep** —— sleep 是 flaky 的根源。
	Now func() time.Time
}

// withDefaults 把零值填成默认值。
func (o Options) withDefaults() Options {
	if o.HeartbeatInterval <= 0 {
		o.HeartbeatInterval = control.DefaultHeartbeatInterval
	}
	if o.TTL <= 0 {
		o.TTL = control.DefaultTTL
	}
	if o.Grace <= 0 {
		o.Grace = control.DefaultGrace
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

// Registry 是节点目录。
//
// ⚠️ **并发安全** —— 主控的 HTTP 面是并发的,目录会被多个 goroutine 同时读写。
type Registry struct {
	mu    sync.Mutex
	nodes map[string]control.NodeInfo
	opts  Options
}

// New 造一个目录。
//
// ⚠️ **TTL <= HeartbeatInterval 时直接报错** —— 心跳间隔比判过期还长,
// 网络抖一下就会把健康节点判死。构造期就拦下,不留到运行时。
func New(opts Options) (*Registry, error) {
	o := opts.withDefaults()
	if o.TTL <= o.HeartbeatInterval {
		return nil, fmt.Errorf("节点目录: TTL(%s)必须大于心跳间隔(%s)", o.TTL, o.HeartbeatInterval)
	}
	return &Registry{nodes: make(map[string]control.NodeInfo), opts: o}, nil
}

// Options 返回目录的生效选项(填完默认值之后)。
func (r *Registry) Options() Options {
	return r.opts
}

// Register 注册(或重新注册)一个节点。
//
// ⚠️ **同 node_id 重复注册 = upsert** —— 节点重启后带着新的 session_id
// 回来注册,直接覆盖旧记录即可,不必先注销。
func (r *Registry) Register(req control.RegisterRequest) (control.RegisterResponse, error) {
	if req.NodeID == "" || req.SessionID == "" {
		return control.RegisterResponse{}, fmt.Errorf("%w: node_id 与 session_id 都不能为空", ErrInvalidNode)
	}
	now := r.opts.Now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nodes[req.NodeID] = control.NodeInfo{
		NodeID:        req.NodeID,
		SessionID:     req.SessionID,
		Addr:          req.Addr,
		Version:       req.Version,
		StartedAt:     req.StartedAt.UTC(),
		State:         control.StateHealthy,
		LastHeartbeat: now,
		RegisteredAt:  now,
		Metrics:       req.Metrics,
	}
	return control.RegisterResponse{
		NodeID:                   req.NodeID,
		HeartbeatIntervalSeconds: int(r.opts.HeartbeatInterval / time.Second),
		TTLSeconds:               int(r.opts.TTL / time.Second),
	}, nil
}

// Heartbeat 处理一次心跳。
//
// ⚠️ **session_id 对不上 ⇒ ErrUnknownNode** —— 那是「另一个进程在用同一个节点名」,
// 或者节点重启后还没重新注册 ⇒ agent 收到 404 就知道该重新注册了。
func (r *Registry) Heartbeat(req control.HeartbeatRequest) (control.HeartbeatResponse, error) {
	if req.NodeID == "" || req.SessionID == "" {
		return control.HeartbeatResponse{}, fmt.Errorf("%w: node_id 与 session_id 都不能为空", ErrInvalidNode)
	}
	now := r.opts.Now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	info, ok := r.nodes[req.NodeID]
	if !ok || info.SessionID != req.SessionID {
		return control.HeartbeatResponse{}, fmt.Errorf("%w: %s", ErrUnknownNode, req.NodeID)
	}
	info.LastHeartbeat = now
	if req.Draining {
		// ⚠️ **主动下线** —— 运维看得到「这是计划内下线」,不是「它崩了」。
		info.State = control.StateDraining
	} else {
		info.State = control.StateHealthy
	}
	if req.Metrics != nil {
		info.Metrics = req.Metrics
	}
	r.nodes[req.NodeID] = info
	return control.HeartbeatResponse{
		OK:                       true,
		HeartbeatIntervalSeconds: int(r.opts.HeartbeatInterval / time.Second),
	}, nil
}

// Sweep 按时间刷新所有节点的状态。
//
// ⚠️ **不需要后台 goroutine 来调它** —— List / Get 在读之前都会先扫一遍,
// 所以「读到的就是当前的」;真要一个后台扫描器,那是给运维看的报表,不是本卡要的。
func (r *Registry) Sweep() {
	now := r.opts.Now().UTC()
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, info := range r.nodes {
		// ⚠️ **draining 是终态** —— 节点说了「我要下线」,就别再把它扫成 suspect/lost。
		if info.State == control.StateDraining {
			continue
		}
		age := now.Sub(info.LastHeartbeat)
		switch {
		case age > r.opts.TTL+r.opts.Grace:
			info.State = control.StateLost
		case age > r.opts.TTL:
			info.State = control.StateSuspect
		default:
			info.State = control.StateHealthy
		}
		r.nodes[id] = info
	}
}

// List 列出全部节点,按 node_id 升序。
func (r *Registry) List() []control.NodeInfo {
	r.Sweep()
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]control.NodeInfo, 0, len(r.nodes))
	for _, info := range r.nodes {
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].NodeID < out[j].NodeID })
	return out
}

// Get 按 node_id 取一个节点;不存在返回 ErrUnknownNode。
func (r *Registry) Get(nodeID string) (control.NodeInfo, error) {
	r.Sweep()
	r.mu.Lock()
	defer r.mu.Unlock()
	info, ok := r.nodes[nodeID]
	if !ok {
		return control.NodeInfo{}, fmt.Errorf("%w: %s", ErrUnknownNode, nodeID)
	}
	return info, nil
}
