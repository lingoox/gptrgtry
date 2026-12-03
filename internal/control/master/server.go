package master

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gptrgtry/internal/control"
)

// maxBodyBytes 是请求体的上限(1 MiB)。
//
// ⚠️ **必须有上限** —— 只靠「持有合法密钥」这一层是不够的:
// 一个节点就能 POST 超大 body(或超大的 metrics map)把主控内存打爆;
// 主控一挂,全部节点的心跳都拿到 404 ⇒ 重新注册风暴 ⇒ **单点故障放大成全网故障**。
const maxBodyBytes = 1 << 20

// Server 是主控的 HTTP 面。
type Server struct {
	reg     *Registry
	secrets map[string]string
	// configs 是「下发给节点的运行参数」;nil ⇒ **不下发**。
	//
	// ⚠️ **nil 是安全的** —— ConfigStore 的方法都做了 nil 检查。
	configs *ConfigStore
}

// ServerOption 是 NewServer 的可选参数。
type ServerOption func(*Server)

// WithConfigStore 挂上配置仓库。
//
// ⚠️ **挂了就下发配置,没挂就不下发** —— 保持既有调用点不变。
func WithConfigStore(cs *ConfigStore) ServerOption {
	return func(s *Server) { s.configs = cs }
}

// NewServer 造主控的 HTTP 面。
//
// ⚠️ **secrets 是「节点名 → 密钥」** —— 每个节点一把,
// 吊销一个节点不用动其它节点(密钥分发与轮换的流程归 P5-4)。
func NewServer(reg *Registry, secrets map[string]string, opts ...ServerOption) *Server {
	cp := make(map[string]string, len(secrets))
	for id, sec := range secrets {
		cp[id] = sec
	}
	s := &Server{reg: reg, secrets: cp}
	for _, o := range opts {
		o(s)
	}
	return s
}

// authenticate 校验请求头里的 Bearer 密钥,返回它对应的节点名。
//
// ⚠️ **逐个用 subtle.ConstantTimeCompare 比对** —— 普通的字符串比较会因短路
// 而泄露前缀长度;按 map 查表则比对的耗时随命中位置变化。
// ⚠️ **密钥不进错误文本** —— 只说「未授权」。
func (s *Server) authenticate(r *http.Request) (string, bool) {
	const prefix = "Bearer "
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, prefix) {
		return "", false
	}
	got := strings.TrimSpace(strings.TrimPrefix(h, prefix))
	if got == "" {
		return "", false
	}
	for id, want := range s.secrets {
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1 {
			return id, true
		}
	}
	return "", false
}

// Handler 返回主控的 HTTP 路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(control.PathRegister, s.handleRegister)
	mux.HandleFunc(control.PathHeartbeat, s.handleHeartbeat)
	mux.HandleFunc(control.PathNodes, s.handleList)
	mux.HandleFunc(control.PathHealth, s.handleHealth)
	return mux
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "只支持 POST"})
		return
	}
	caller, ok := s.authenticate(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	// ⚠️ **先卡住请求体大小** —— 解码前限流,超大 body 直接 400,不许进内存。
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req control.RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体不是合法的 JSON 或超过大小上限"})
		return
	}
	// ⚠️ **节点名必须与密钥对应的那一个一致** —— 否则拿着 A 的密钥能注册成 B。
	if req.NodeID != caller {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "node_id 与密钥不匹配"})
		return
	}
	resp, err := s.reg.Register(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// ⚠️ **顺带把当前配置捎回去** —— 节点刚起来就该用主控的配置,不用干等一个心跳周期。
	resp.Config = s.configs.Snapshot()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "只支持 POST"})
		return
	}
	caller, ok := s.authenticate(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	// ⚠️ **先卡住请求体大小** —— 同注册路径。
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	var req control.HeartbeatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体不是合法的 JSON 或超过大小上限"})
		return
	}
	if req.NodeID != caller {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "node_id 与密钥不匹配"})
		return
	}
	resp, err := s.reg.Heartbeat(req)
	if err != nil {
		if errors.Is(err, ErrUnknownNode) {
			// ⚠️ **404 是「请重新注册」** —— agent 收到它就把 registered 置回 false。
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "主控不认识这个节点,请重新注册"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// ⚠️ **心跳响应是配置的主通道** —— 每次心跳比一次版本,大的才应用。
	resp.Config = s.configs.Snapshot()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "只支持 GET"})
		return
	}
	if _, ok := s.authenticate(r); !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "未授权"})
		return
	}
	writeJSON(w, http.StatusOK, control.NodeListResponse{Nodes: s.reg.List()})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	// ⚠️ **主控自己的健康不鉴权** —— 它只回一句「我活着」与节点数,不回任何敏感信息。
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"nodes":  len(s.reg.List()),
	})
}

// writeJSON 写一个 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
