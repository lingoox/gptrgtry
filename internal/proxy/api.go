package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// APIConfig 是从 HTTP API 拉代理池的配置。
//
// 这个 provider 是**通用**的:它不认识任何一家具体服务,
// 只按「HTTP 拉一个列表」的通用形状来读。
// 「resin」这类代理池服务(自建或者第三方的),只要能按 HTTP 拉列表,
// 用这几个配置项就能对上,不用改代码:
//
//   - Format:"json"(默认)或 "text"
//   - JSONPath:JSON 里代理数组的位置,点分路径,例如 "data.list";留空表示根就是数组
//   - Fields:JSON 对象里字段的名字(不同服务叫法不一样)
//   - Template:把字段拼成代理 URL 的模板,例如 "http://{user}:{pass}@{host}:{port}"
//
// JSON 格式的例子:
//
//	{"code":0,"data":{"list":[{"host":"1.2.3.4","port":8080,"username":"u","password":"p"}]}}
//
// text 格式的例子:每行一个代理 URL(行格式同代理池文件)。
type APIConfig struct {
	// Endpoint 是拉列表的地址。
	Endpoint string
	// Token 非空时带 "Authorization: Bearer <token>" 头。
	Token string
	// Header 是额外的请求头(比如 "X-Api-Key: xxx")。
	Header http.Header
	// Format 是 "json"(默认)或 "text"。
	Format string
	// JSONPath 是 JSON 里代理数组的点分路径。
	JSONPath string
	// Fields 是 JSON 对象里各字段的名字。
	Fields Fields
	// Template 非空时按模板拼代理 URL,占位符 {host} {port} {user} {pass} {scheme}。
	Template string
	// Timeout 是单次请求的超时,默认 30 秒。
	Timeout time.Duration
	// MaxFetch 是最多拉几次列表,默认 3 次。
	//
	// 代理池常常会轮换:这一轮取空了,过一会儿再拉一次可能就有新的了。
	// 拉满次数还取不到就返回 ErrPoolExhausted。
	MaxFetch int
	// Client 是发起请求用的 HTTP 客户端,留空用默认的。
	Client *http.Client
}

// Fields 是 JSON 对象里各个字段的名字。
//
// 留空的字段用别名兜底(host 认 host/ip/server/addr,
// port 认 port,user 认 username/user,pass 认 password/pass/pwd),
// 所以大多数服务不用配就能读。
type Fields struct {
	Host string
	Port string
	User string
	Pass string
}

// DefaultFields 是 Fields 的默认值。
var DefaultFields = Fields{Host: "host", Port: "port", User: "username", Pass: "password"}

// 字段别名兜底。
var (
	hostAliases = []string{"host", "ip", "server", "addr"}
	portAliases = []string{"port", "proxy_port"}
	userAliases = []string{"username", "user", "account"}
	passAliases = []string{"password", "pass", "pwd"}
	// 整条代理 URL 的字段名:有这个就直接用,不用再拼。
	urlAliases = []string{"proxy", "proxy_url", "url", "link"}
)

// APIProvider 从 HTTP API 拉代理列表。
type APIProvider struct {
	cfg APIConfig

	cache []Proxy
	idx   int
	// fetches 是已经拉过几次。
	fetches int
	// problems 记着这一轮里有哪几条没能拼出地址。
	//
	// 文件来源有 Problems() 让用户看见「第 N 行解析不了」,
	// API 来源也必须有等价物:否则「字段名配错了」会表现成
	// 「池子是空的」,用户根本看不出是哪一步错了。
	problems []string
}

// NewAPIProvider 按配置构造 API provider。
func NewAPIProvider(cfg APIConfig) (*APIProvider, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, errors.New("proxy: api endpoint is empty")
	}
	if cfg.Format == "" {
		cfg.Format = "json"
	}
	cfg.Format = strings.ToLower(cfg.Format)
	if cfg.Format != "json" && cfg.Format != "text" {
		return nil, fmt.Errorf("proxy: unsupported api format %q (want json or text)", cfg.Format)
	}
	if cfg.Fields == (Fields{}) {
		cfg.Fields = DefaultFields
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.MaxFetch <= 0 {
		cfg.MaxFetch = 3
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: cfg.Timeout}
	}
	return &APIProvider{cfg: cfg}, nil
}

// Next 取下一个代理。列表取空会重新拉一次(代理池常常会轮换),拉不到就 ErrPoolExhausted。
func (p *APIProvider) Next(ctx context.Context) (*Proxy, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for {
		if p.idx < len(p.cache) {
			cand := p.cache[p.idx]
			p.idx++
			return &cand, nil
		}
		if p.fetches >= p.cfg.MaxFetch {
			return nil, ErrPoolExhausted
		}
		p.fetches++
		items, err := p.fetch(ctx)
		if err != nil {
			return nil, err
		}
		p.cache = items
		p.idx = 0
		if len(p.cache) == 0 {
			// 这次拉到的是空列表:再试一次(代理池可能正在轮换)。
			continue
		}
	}
}

// Len 返回当前缓存里的条目数。
func (p *APIProvider) Len() int { return len(p.cache) }

// Problems 返回这一轮里有问题的条目(拼不出代理地址的那些)。
func (p *APIProvider) Problems() []string { return p.problems }

// Entries 返回池子里的全部条目(缓存为空时先拉一次)。
func (p *APIProvider) Entries(ctx context.Context) ([]Proxy, error) {
	if len(p.cache) == 0 {
		p.fetches++
		items, err := p.fetch(ctx)
		if err != nil {
			return nil, err
		}
		p.cache = items
	}
	out := make([]Proxy, len(p.cache))
	copy(out, p.cache)
	return out, nil
}

// Close 是空操作。
func (p *APIProvider) Close() error { return nil }

// fetch 拉一次列表并解析成代理条目。
func (p *APIProvider) fetch(ctx context.Context) ([]Proxy, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.cfg.Endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("proxy: build api request: %w", err)
	}
	req.Header.Set("accept", "application/json")
	if p.cfg.Token != "" {
		req.Header.Set("authorization", "Bearer "+p.cfg.Token)
	}
	for k, vs := range p.cfg.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	resp, err := p.cfg.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("proxy: api request: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("proxy: read api response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("proxy: api status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}

	if p.cfg.Format == "text" {
		return p.parseText(body)
	}
	return p.parseJSON(body)
}

// parseText 解析纯文本列表:每行一个代理。
func (p *APIProvider) parseText(body []byte) ([]Proxy, error) {
	var out []Proxy
	total := 0
	for i, line := range strings.Split(string(body), "\n") {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		total++
		norm, err := Normalize(trimmed)
		if err != nil {
			// 错误信息里不含原始那一行(可能有代理密码)。
			p.problems = append(p.problems, fmt.Sprintf("第 %d 行: %v", i+1, err))
			continue
		}
		out = append(out, Proxy{URL: norm, Source: fmt.Sprintf("api:%d", i+1)})
	}
	if total > 0 && len(out) == 0 {
		return nil, fmt.Errorf("proxy: api 返回了 %d 条,但一条都没能用: %s", total, strings.Join(p.problems, "; "))
	}
	return out, nil
}

// parseJSON 解析 JSON 列表。
func (p *APIProvider) parseJSON(body []byte) ([]Proxy, error) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, fmt.Errorf("proxy: parse api json: %w", err)
	}
	node, err := dig(root, p.cfg.JSONPath)
	if err != nil {
		return nil, err
	}
	arr, ok := node.([]any)
	if !ok {
		return nil, fmt.Errorf("proxy: api json path %q does not point to an array", p.cfg.JSONPath)
	}
	var out []Proxy
	for i, elem := range arr {
		switch v := elem.(type) {
		case string:
			norm, err := Normalize(v)
			if err != nil {
				p.problems = append(p.problems, fmt.Sprintf("第 %d 条: %v", i+1, err))
				continue
			}
			out = append(out, Proxy{URL: norm, Source: fmt.Sprintf("api:%d", i+1)})
		case map[string]any:
			norm, err := p.buildFromMap(v)
			if err != nil {
				p.problems = append(p.problems, fmt.Sprintf("第 %d 条: %v", i+1, err))
				continue
			}
			out = append(out, Proxy{URL: norm, Source: fmt.Sprintf("api:%d", i+1)})
		default:
			p.problems = append(p.problems, fmt.Sprintf("第 %d 条: 不认识的类型 %T", i+1, elem))
		}
	}
	if len(arr) > 0 && len(out) == 0 {
		return nil, fmt.Errorf("proxy: api 返回了 %d 条,但一条都没能用: %s", len(arr), strings.Join(p.problems, "; "))
	}
	return out, nil
}

// buildFromMap 从一个 JSON 对象里拼出代理 URL。
func (p *APIProvider) buildFromMap(m map[string]any) (string, error) {
	// 对象里直接给了整条代理 URL 的,优先用它(省得拼错)。
	//
	// 即使配了模板也先用整条 URL:服务端给了现成的地址,
	// 用户却因为文档写了「配模板」而把这一池全丢掉,不值。
	// 模板只作为兜底。
	if raw := pickString(m, urlAliases); raw != "" {
		if norm, err := Normalize(raw); err == nil {
			return norm, nil
		}
	}

	host := pickString(m, append([]string{p.cfg.Fields.Host}, hostAliases...))
	port := pickString(m, append([]string{p.cfg.Fields.Port}, portAliases...))
	user := pickString(m, append([]string{p.cfg.Fields.User}, userAliases...))
	pass := pickString(m, append([]string{p.cfg.Fields.Pass}, passAliases...))

	// host 字段有可能直接给的是 "1.2.3.4:8080" 甚至完整 URL,拆开用。
	if host != "" {
		h, p2, u2, w2, err := splitHostPort(host)
		if err == nil {
			host = h
			if port == "" {
				port = p2
			}
			if user == "" && u2 != "" {
				user = u2
				if pass == "" {
					pass = w2
				}
			}
		}
	}

	if p.cfg.Template != "" {
		if host == "" {
			return "", errors.New("proxy: api entry has no host")
		}
		s := p.cfg.Template
		s = strings.ReplaceAll(s, "{host}", host)
		s = strings.ReplaceAll(s, "{port}", port)
		s = strings.ReplaceAll(s, "{user}", user)
		s = strings.ReplaceAll(s, "{pass}", pass)
		s = strings.ReplaceAll(s, "{scheme}", "http")
		norm, err := Normalize(s)
		if err != nil {
			return "", err
		}
		return norm, nil
	}

	if host == "" || port == "" {
		// 不回显 host/port 的原值:host 里可能带着账号密码。
		return "", errors.New("proxy: api entry has no host/port")
	}
	u := &url.URL{Scheme: "http", Host: net.JoinHostPort(host, port)}
	switch {
	case user != "" && pass != "":
		u.User = url.UserPassword(user, pass)
	case user != "":
		u.User = url.User(user)
	}
	return Normalize(u.String())
}

// splitHostPort 把可能是 "host" / "host:port" / "user:pass@host:port" /
// 完整 URL 的字符串拆成 host、port、user、pass。
//
// 密码取的是 URL 里**已转义**的形态(url.User.Password 返回的是解码后的原文),
// 拼回去时 url.UserPassword 会重新转义,所以带 @ / : 的密码也能原样往返。
func splitHostPort(s string) (host, port, user, pass string, err error) {
	raw := s
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", "", "", err
	}
	host = u.Hostname()
	port = u.Port()
	if u.User != nil {
		user = u.User.Username()
		pass, _ = u.User.Password()
	}
	if host == "" {
		// 不把原值拼进错误里:它可能带着账号密码。
		return "", "", "", "", errors.New("proxy: 地址里没有 host")
	}
	return host, port, user, pass, nil
}

// pickString 按顺序取第一个非空字符串值(数字会被转成字符串)。
func pickString(m map[string]any, keys []string) string {
	for _, k := range keys {
		if k == "" {
			continue
		}
		v, ok := m[k]
		if !ok || v == nil {
			continue
		}
		switch t := v.(type) {
		case string:
			if t != "" {
				return t
			}
		case float64:
			return strconv.FormatFloat(t, 'f', -1, 64)
		case json.Number:
			return t.String()
		}
	}
	return ""
}

// dig 按点分路径在 JSON 里下钻,例如 "data.list"。
//
// 路径为空时返回根节点本身。
func dig(root any, path string) (any, error) {
	if path == "" {
		return root, nil
	}
	cur := root
	for _, key := range strings.Split(path, ".") {
		if key == "" {
			continue
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("proxy: api json path %q: %q is not an object", path, key)
		}
		next, ok := m[key]
		if !ok {
			return nil, fmt.Errorf("proxy: api json path %q: key %q not found", path, key)
		}
		cur = next
	}
	return cur, nil
}

// truncate 截断长字符串,用于报错信息。
func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
