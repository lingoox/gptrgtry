package master

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/control"
)

// testSecret 是**占位值** —— 测试里不许出现真实密钥。
const testSecret = "test-control-secret"

// testSecretB 是**另一个占位密钥** —— 给「另一个节点」用,用来测冒充。
const testSecretB = "test-control-secret-2"

// newTestServer 起一个假主控(httptest,全程离线)。
func newTestServer(t *testing.T, clk *testClock, secrets map[string]string) (*httptest.Server, *Registry) {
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
	srv := httptest.NewServer(NewServer(reg, secrets).Handler())
	t.Cleanup(srv.Close)
	return srv, reg
}

// postJSON 发一个 JSON 请求。
func postJSON(t *testing.T, url string, secret string, body any) (int, string) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("json.Marshal 失败: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("NewRequest 失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求 %s 失败: %v", url, err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读响应体失败: %v", err)
	}
	return resp.StatusCode, string(out)
}

// getJSON 发一个 GET 请求。
func getJSON(t *testing.T, url string, secret string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatalf("NewRequest 失败: %v", err)
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求 %s 失败: %v", url, err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读响应体失败: %v", err)
	}
	return resp.StatusCode, string(out)
}

// T51.8 · 鉴权 —— 错密钥 ⇒ 401;正确密钥 + 别的 node_id ⇒ 403;没带 Authorization ⇒ 401。
func TestServerAuth(t *testing.T) {
	clk := newTestClock()
	srv, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret, "node-b": testSecretB})

	t.Run("错密钥 ⇒ 401", func(t *testing.T) {
		code, body := postJSON(t, srv.URL+control.PathRegister, "wrong-secret",
			control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"})
		if code != http.StatusUnauthorized {
			t.Fatalf("状态码 = %d, 期望 401(响应体=%s)", code, body)
		}
	})

	t.Run("没带 Authorization ⇒ 401", func(t *testing.T) {
		code, body := postJSON(t, srv.URL+control.PathRegister, "",
			control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"})
		if code != http.StatusUnauthorized {
			t.Fatalf("状态码 = %d, 期望 401(响应体=%s)", code, body)
		}
	})

	t.Run("正确密钥 + 别的 node_id ⇒ 403", func(t *testing.T) {
		code, body := postJSON(t, srv.URL+control.PathRegister, testSecret,
			control.RegisterRequest{NodeID: "node-b", SessionID: "sess-1"})
		if code != http.StatusForbidden {
			t.Fatalf("状态码 = %d, 期望 403(响应体=%s)", code, body)
		}
	})

	// ⚠️ **心跳路径的同一道护栏** —— 这条以前**零覆盖**(评审 I-1)。
	//
	// 为什么重要:`session_id` 会随节点列表泄露给任意已鉴权节点 ⇒ 它当不了第二因子;
	// 「拿着 A 的密钥不能冒充 B」的最后一道防线就是这条 `node_id != caller ⇒ 403`。
	//
	// ⚠️ 测法要**有牙**:先让 node-b 用**自己的**密钥注册好(它此刻是活着的),
	// 再用 **node-a 的密钥**去冒充 node-b 发心跳 ——
	// 若护栏没了,这个心跳会**真的成功**(200,node-b 的状态被刷新),不是「碰巧失败」。
	t.Run("正确密钥 + 别的 node_id(心跳) ⇒ 403", func(t *testing.T) {
		if code, body := postJSON(t, srv.URL+control.PathRegister, testSecretB,
			control.RegisterRequest{NodeID: "node-b", SessionID: "sess-b"}); code != http.StatusOK {
			t.Fatalf("用 node-b 自己的密钥注册应当成功,却得到 %d(体=%s)", code, body)
		}
		code, body := postJSON(t, srv.URL+control.PathHeartbeat, testSecret,
			control.HeartbeatRequest{NodeID: "node-b", SessionID: "sess-b"})
		if code != http.StatusForbidden {
			t.Fatalf("状态码 = %d, 期望 403(响应体=%s)", code, body)
		}
	})

	t.Run("正确密钥 + 对的 node_id ⇒ 200", func(t *testing.T) {
		code, body := postJSON(t, srv.URL+control.PathRegister, testSecret,
			control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"})
		if code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200(响应体=%s)", code, body)
		}
		var resp control.RegisterResponse
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("响应体不是合法 JSON: %v(体=%s)", err, body)
		}
		if resp.NodeID != "node-a" {
			t.Fatalf("RegisterResponse.NodeID = %q, 期望 %q", resp.NodeID, "node-a")
		}
	})

	t.Run("列表也要鉴权", func(t *testing.T) {
		code, _ := getJSON(t, srv.URL+control.PathNodes, "wrong-secret")
		if code != http.StatusUnauthorized {
			t.Fatalf("状态码 = %d, 期望 401", code)
		}
		code, _ = getJSON(t, srv.URL+control.PathNodes, testSecret)
		if code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200", code)
		}
	})
}

// T51.5(HTTP 侧) · 心跳的 session_id 与注册的不一致 ⇒ 404。
func TestServerHeartbeatSessionMismatchIs404(t *testing.T) {
	clk := newTestClock()
	srv, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})

	code, body := postJSON(t, srv.URL+control.PathRegister, testSecret,
		control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"})
	if code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}

	code, body = postJSON(t, srv.URL+control.PathHeartbeat, testSecret,
		control.HeartbeatRequest{NodeID: "node-a", SessionID: "sess-other"})
	if code != http.StatusNotFound {
		t.Fatalf("状态码 = %d, 期望 404(体=%s)", code, body)
	}
}

// T51.9 · 目录清空 —— 换一个空目录 ⇒ 心跳 ⇒ 404 ⇒ agent 应当重新注册。
func TestServerEmptyRegistryHeartbeatIs404(t *testing.T) {
	clk := newTestClock()
	// 先在一个目录里注册过,再换一个**空目录**起主控。
	srv1, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})
	code, body := postJSON(t, srv1.URL+control.PathRegister, testSecret,
		control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"})
	if code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}

	// ⚠️ 新主控 = 新目录 ⇒ 里面什么都没有。
	srv2, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})

	code, body = postJSON(t, srv2.URL+control.PathHeartbeat, testSecret,
		control.HeartbeatRequest{NodeID: "node-a", SessionID: "sess-1"})
	if code != http.StatusNotFound {
		t.Fatalf("空目录下心跳的状态码 = %d, 期望 404(体=%s)", code, body)
	}
	if !strings.Contains(body, "重新注册") {
		t.Fatalf("404 的错误文本应当提示重新注册,实际 = %s", body)
	}

	// 重新注册应当成功(agent 的补救路径)。
	code, body = postJSON(t, srv2.URL+control.PathRegister, testSecret,
		control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"})
	if code != http.StatusOK {
		t.Fatalf("重新注册的状态码 = %d, 期望 200(体=%s)", code, body)
	}
}

// T51.12 · 凭据卫生 —— 错误文本里**不出现**注册密钥(逐条断言真实值)。
func TestServerCredentialHygiene(t *testing.T) {
	clk := newTestClock()
	srv, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})

	t.Run("鉴权失败 ⇒ 401 的文本里没有密钥", func(t *testing.T) {
		code, body := postJSON(t, srv.URL+control.PathRegister, "wrong-secret",
			control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"})
		if code != http.StatusUnauthorized {
			t.Fatalf("状态码 = %d, 期望 401(体=%s)", code, body)
		}
		if strings.Contains(body, testSecret) {
			t.Fatalf("401 的响应体里出现了密钥 %q: %s", testSecret, body)
		}
	})

	t.Run("主控 4xx(403)的文本里没有密钥", func(t *testing.T) {
		code, body := postJSON(t, srv.URL+control.PathRegister, testSecret,
			control.RegisterRequest{NodeID: "node-b", SessionID: "sess-1"})
		if code != http.StatusForbidden {
			t.Fatalf("状态码 = %d, 期望 403(体=%s)", code, body)
		}
		if strings.Contains(body, testSecret) {
			t.Fatalf("403 的响应体里出现了密钥 %q: %s", testSecret, body)
		}
	})

	t.Run("主控 4xx(404)的文本里没有密钥", func(t *testing.T) {
		code, body := postJSON(t, srv.URL+control.PathHeartbeat, testSecret,
			control.HeartbeatRequest{NodeID: "node-a", SessionID: "sess-1"})
		if code != http.StatusNotFound {
			t.Fatalf("状态码 = %d, 期望 404(体=%s)", code, body)
		}
		if strings.Contains(body, testSecret) {
			t.Fatalf("404 的响应体里出现了密钥 %q: %s", testSecret, body)
		}
	})

	t.Run("连接失败的错误文本里没有密钥", func(t *testing.T) {
		// 起一个主控再立刻关掉 ⇒ 连接会被拒。
		dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		url := dead.URL
		dead.Close()

		req, err := http.NewRequest(http.MethodPost, url+control.PathRegister, strings.NewReader("{}"))
		if err != nil {
			t.Fatalf("NewRequest 失败: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+testSecret)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
			t.Fatalf("对着已关闭的主控发请求应当失败,却成功了")
		}
		if strings.Contains(err.Error(), testSecret) {
			t.Fatalf("连接失败的错误文本里出现了密钥 %q: %v", testSecret, err)
		}
	})
}

// T51.13 · 主控自检 —— GET /control/v1/health ⇒ 200 且带节点数。
func TestServerHealth(t *testing.T) {
	clk := newTestClock()
	srv, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})

	// ⚠️ 主控的健康**不鉴权** —— 没带 Authorization 也要 200。
	code, body := getJSON(t, srv.URL+control.PathHealth, "")
	if code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200(体=%s)", code, body)
	}
	var out struct {
		Status string `json:"status"`
		Nodes  int    `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("响应体不是合法 JSON: %v(体=%s)", err, body)
	}
	if out.Status != "ok" {
		t.Fatalf("status = %q, 期望 %q", out.Status, "ok")
	}
	if out.Nodes != 0 {
		t.Fatalf("nodes = %d, 期望 0(目录还空着)", out.Nodes)
	}

	if code, body := postJSON(t, srv.URL+control.PathRegister, testSecret,
		control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"}); code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}
	code, body = getJSON(t, srv.URL+control.PathHealth, "")
	if code != http.StatusOK {
		t.Fatalf("状态码 = %d, 期望 200(体=%s)", code, body)
	}
	out.Nodes = -1
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("响应体不是合法 JSON: %v(体=%s)", err, body)
	}
	if out.Nodes != 1 {
		t.Fatalf("nodes = %d, 期望 1", out.Nodes)
	}
}

// TestServerListContainsNode —— 注册完在列表里能看到那个节点(端到端的一小段)。
func TestServerListContainsNode(t *testing.T) {
	clk := newTestClock()
	srv, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})

	if code, body := postJSON(t, srv.URL+control.PathRegister, testSecret,
		control.RegisterRequest{
			NodeID:    "node-a",
			SessionID: "sess-1",
			Addr:      "10.0.0.1:8080",
			Version:   "v1.2.3",
		}); code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}

	code, body := getJSON(t, srv.URL+control.PathNodes, testSecret)
	if code != http.StatusOK {
		t.Fatalf("列表状态码 = %d, 期望 200(体=%s)", code, body)
	}
	var resp control.NodeListResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("响应体不是合法 JSON: %v(体=%s)", err, body)
	}
	if len(resp.Nodes) != 1 {
		t.Fatalf("列表节点数 = %d, 期望 1", len(resp.Nodes))
	}
	if resp.Nodes[0].NodeID != "node-a" {
		t.Fatalf("NodeID = %q, 期望 %q", resp.Nodes[0].NodeID, "node-a")
	}
	if resp.Nodes[0].State != control.StateHealthy {
		t.Fatalf("State = %q, 期望 %q", resp.Nodes[0].State, control.StateHealthy)
	}
}

// TestServerMethodNotAllowed —— 路径对了但方法不对 ⇒ 405。
func TestServerMethodNotAllowed(t *testing.T) {
	clk := newTestClock()
	srv, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})

	code, _ := getJSON(t, srv.URL+control.PathRegister, testSecret)
	if code != http.StatusMethodNotAllowed {
		t.Fatalf("GET 注册路径的状态码 = %d, 期望 405", code)
	}
	code, _ = postJSON(t, srv.URL+control.PathNodes, testSecret, control.RegisterRequest{})
	if code != http.StatusMethodNotAllowed {
		t.Fatalf("POST 列表路径的状态码 = %d, 期望 405", code)
	}
}

// TestServerBadJSON ⇒ 400。
func TestServerBadJSON(t *testing.T) {
	clk := newTestClock()
	srv, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})

	req, err := http.NewRequest(http.MethodPost, srv.URL+control.PathRegister, strings.NewReader("这不是 JSON"))
	if err != nil {
		t.Fatalf("NewRequest 失败: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+testSecret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("状态码 = %d, 期望 400", resp.StatusCode)
	}
}

// postRaw 发一个**原样**的请求体(不经过 json.Marshal)。
func postRaw(t *testing.T, url string, secret string, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatalf("NewRequest 失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+secret)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求 %s 失败: %v", url, err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读响应体失败: %v", err)
	}
	return resp.StatusCode, string(out)
}

// TestServerBodyTooLarge —— 请求体超过 maxBodyBytes ⇒ **400**。
//
// ⚠️ **为什么必须有这条**:只靠「持有合法密钥」这一层是不够的 ——
// 一个节点就能 POST 超大 body(或超大 metrics map)把主控内存打爆;
// 主控一挂,全部节点的心跳都拿到 404 ⇒ 重新注册风暴 ⇒ **单点故障放大成全网故障**。
//
// ⚠️ 超大 body 用的是**合法 JSON** —— 否则「去掉上限」之后它会因「JSON 非法」照样 400,
// 这条测试就**测不出上限有没有生效**(假绿)。
func TestServerBodyTooLarge(t *testing.T) {
	clk := newTestClock()
	srv, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})

	// 合法 JSON,但总长 > maxBodyBytes。
	big := `{"node_id":"node-a","session_id":"sess-1","addr":"` +
		strings.Repeat("a", maxBodyBytes) + `"}`
	if len(big) <= maxBodyBytes {
		t.Fatalf("构造的超大 body 长度 = %d, 必须大于 %d", len(big), maxBodyBytes)
	}

	t.Run("注册:超大 body ⇒ 400", func(t *testing.T) {
		code, body := postRaw(t, srv.URL+control.PathRegister, testSecret, big)
		if code != http.StatusBadRequest {
			t.Fatalf("状态码 = %d, 期望 400(响应体=%s)", code, body)
		}
	})

	t.Run("心跳:超大 body ⇒ 400", func(t *testing.T) {
		code, body := postRaw(t, srv.URL+control.PathHeartbeat, testSecret, big)
		if code != http.StatusBadRequest {
			t.Fatalf("状态码 = %d, 期望 400(响应体=%s)", code, body)
		}
	})

	t.Run("正常大小的 body 仍然 200(别把上限卡死)", func(t *testing.T) {
		ok := `{"node_id":"node-a","session_id":"sess-1","addr":"10.0.0.1:8080"}`
		code, body := postRaw(t, srv.URL+control.PathRegister, testSecret, ok)
		if code != http.StatusOK {
			t.Fatalf("状态码 = %d, 期望 200(响应体=%s)", code, body)
		}
	})
}

// TestProtocolJSONContract —— 协议字段名是**线上契约**。
//
// ⚠️ agent(Task 3)与运维脚本都按这些 JSON 字段名说话 ⇒ 字段名一漂,两边就悄悄对不上。
// 这里把每个报文的字段名逐个钉死。
func TestProtocolJSONContract(t *testing.T) {
	for _, tc := range []struct {
		name string
		body any
		want []string
	}{
		{
			name: "NodeInfo",
			body: control.NodeInfo{},
			want: []string{"node_id", "session_id", "addr", "version", "started_at",
				"state", "last_heartbeat", "registered_at"},
		},
		{
			name: "RegisterRequest",
			body: control.RegisterRequest{},
			want: []string{"node_id", "session_id", "addr", "version", "started_at"},
		},
		{
			name: "RegisterResponse",
			body: control.RegisterResponse{},
			want: []string{"node_id", "heartbeat_interval_seconds", "ttl_seconds"},
		},
		{
			name: "HeartbeatRequest",
			body: control.HeartbeatRequest{},
			want: []string{"node_id", "session_id"},
		},
		{
			name: "HeartbeatRequest(draining)",
			body: control.HeartbeatRequest{Draining: true},
			want: []string{"node_id", "session_id", "draining"},
		},
		{
			name: "HeartbeatResponse",
			body: control.HeartbeatResponse{},
			want: []string{"ok", "heartbeat_interval_seconds"},
		},
		{
			name: "NodeListResponse",
			body: control.NodeListResponse{},
			want: []string{"nodes"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.body)
			if err != nil {
				t.Fatalf("json.Marshal 失败: %v", err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(raw, &fields); err != nil {
				t.Fatalf("json.Unmarshal 失败: %v", err)
			}
			for _, name := range tc.want {
				if _, ok := fields[name]; !ok {
					t.Fatalf("%s 的 JSON 里没有字段 %q(实际字段=%v)", tc.name, name, fieldNames(fields))
				}
			}
			// ⚠️ **字段集不许多出别的** —— 多一个字段同样会让两边漂。
			if len(fields) != len(tc.want) {
				t.Fatalf("%s 的 JSON 字段数 = %d, 期望 %d(实际=%v)",
					tc.name, len(fields), len(tc.want), fieldNames(fields))
			}
		})
	}
}

// TestProtocolPaths —— 路径常量不许与网关自己的 /v1/... 撞。
func TestProtocolPaths(t *testing.T) {
	for name, got := range map[string]string{
		"PathRegister":  control.PathRegister,
		"PathHeartbeat": control.PathHeartbeat,
		"PathNodes":     control.PathNodes,
		"PathHealth":    control.PathHealth,
	} {
		if !strings.HasPrefix(got, "/control/v1/") {
			t.Fatalf("%s = %q, 必须以 /control/v1/ 开头(不许与网关的 /v1/... 撞)", name, got)
		}
	}
}

// fieldNames 把 JSON 字段名取出来(报错信息用)。
func fieldNames(fields map[string]json.RawMessage) []string {
	out := make([]string, 0, len(fields))
	for k := range fields {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// T52.8 · 主控下发 —— **心跳响应**里带当前快照。
//
// ⚠️ **心跳是节点拿配置的主通道** —— 每一次心跳都带一份快照,
// 节点比一次版本,大的才应用。
func TestServer_心跳响应带配置快照(t *testing.T) {
	clk := newTestClock()
	path := rulesPath(t)
	cs := NewConfigStore(path)
	writeRules(t, path, `{"concurrency":4,"rate":2.5,"burst":8,"global_rate":10,"global_burst":20}`)
	if changed, err := cs.Reload(); err != nil || !changed {
		t.Fatalf("首次重读应当成功且 changed=true,实际 changed=%v err=%v", changed, err)
	}
	srv := newConfigServer(t, clk, map[string]string{"node-a": testSecret}, cs)

	if code, body := postJSON(t, srv.URL+control.PathRegister, testSecret,
		control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"}); code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}

	code, body := postJSON(t, srv.URL+control.PathHeartbeat, testSecret,
		control.HeartbeatRequest{NodeID: "node-a", SessionID: "sess-1"})
	if code != http.StatusOK {
		t.Fatalf("心跳状态码 = %d, 期望 200(体=%s)", code, body)
	}
	var resp control.HeartbeatResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("心跳响应不是合法 JSON: %v(体=%s)", err, body)
	}
	if resp.Config == nil {
		t.Fatalf("心跳响应里没有配置快照(体=%s)", body)
	}
	assertSnapshot(t, resp.Config, 1, control.NodeConfig{
		Concurrency: 4, Rate: 2.5, Burst: 8, GlobalRate: 10, GlobalBurst: 20,
	})
}

// T52.9 · 注册响应里也带当前快照。
//
// ⚠️ **节点刚起来就该拿到配置** —— 注册响应顺手捎一份,
// 节点就不用干等一个心跳周期(默认 10 秒)才开始按主控的规则跑。
func TestServer_注册响应带配置快照(t *testing.T) {
	clk := newTestClock()
	path := rulesPath(t)
	cs := NewConfigStore(path)
	writeRules(t, path, `{"concurrency":3,"rate":1,"burst":4,"global_rate":5,"global_burst":6}`)
	if changed, err := cs.Reload(); err != nil || !changed {
		t.Fatalf("首次重读应当成功且 changed=true,实际 changed=%v err=%v", changed, err)
	}
	srv := newConfigServer(t, clk, map[string]string{"node-a": testSecret}, cs)

	code, body := postJSON(t, srv.URL+control.PathRegister, testSecret,
		control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"})
	if code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}
	var resp control.RegisterResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("注册响应不是合法 JSON: %v(体=%s)", err, body)
	}
	if resp.Config == nil {
		t.Fatalf("注册响应里没有配置快照(体=%s)", body)
	}
	assertSnapshot(t, resp.Config, 1, control.NodeConfig{
		Concurrency: 3, Rate: 1, Burst: 4, GlobalRate: 5, GlobalBurst: 6,
	})
}

// TestServer_没挂配置仓库时响应里不带配置 —— 不启用下发的老调用点不许受影响。
func TestServer_没挂配置仓库时响应里不带配置(t *testing.T) {
	clk := newTestClock()
	srv, _ := newTestServer(t, clk, map[string]string{"node-a": testSecret})

	code, body := postJSON(t, srv.URL+control.PathRegister, testSecret,
		control.RegisterRequest{NodeID: "node-a", SessionID: "sess-1"})
	if code != http.StatusOK {
		t.Fatalf("注册状态码 = %d, 期望 200(体=%s)", code, body)
	}
	var resp control.RegisterResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("注册响应不是合法 JSON: %v(体=%s)", err, body)
	}
	if resp.Config != nil {
		t.Fatalf("没挂配置仓库时注册响应不该带配置,实际: %+v", resp.Config)
	}
}
