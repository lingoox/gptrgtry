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
	"regexp"
	"strings"
	"time"

	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/httpclient/bogdanfinn"
)

// Exit 是一个出口 IP 的信息。
type Exit struct {
	// IP 是出口 IP。
	IP string
	// Country 是出口所在国家/地区(尽力而为,探到才有)。
	Country string
}

// DefaultProbeURLs 是默认的出口 IP 回显地址(按顺序试,前一个不通才试下一个)。
//
// 第一个是 Cloudflare 的 trace 接口:它除了 ip 还给 loc(国家代码),
// 正好能一眼看出「这个出口在不在美国」——
// 实测香港节点用 ChatGPT 会被区域封锁,代理池里混进香港出口是白烧号。
//
// 第二个是 ipify 的 JSON 接口,作为兜底。
var DefaultProbeURLs = []string{
	"https://chatgpt.com/cdn-cgi/trace",
	"https://api.ipify.org?format=json",
}

// ExitProber 是出口 IP 探测器的接口。
//
// 抽成接口是为了让 Pool 能被测试:探活要真的走网络,
// 测试里没法让一个假代理真的连通,所以测试用替身注入。
type ExitProber interface {
	// Probe 走给定代理访问回显服务,返回出口信息。
	//
	// ⚠️ **返回的 error 不得含任何凭据** —— 口令、token、邮箱一律不许出现。
	// ⚠️ **要带代理地址必须先 Redact()**:proxyURL 里通常带口令,
	// 原样拼进错误文本 = 凭据泄漏。
	// ✅ 默认的 Prober 已经这么做(见 Prober.Probe:它用 Redact(proxyURL))。
	// ⚠️ 这条约束同样约束**自定义探活器**:
	// Pool.Next 会把探活器的错误原样带出去,再被下游(导入器)用 %w 透传
	// ⇒ 自定义探活器的错误文本也受本契约约束。
	Probe(ctx context.Context, proxyURL string) (Exit, error)
}

// Prober 探测代理的出口 IP。
type Prober struct {
	// URLs 是回显服务地址,按顺序试。留空用 DefaultProbeURLs。
	URLs []string
	// Timeout 是单个地址的超时,默认 15 秒。
	Timeout time.Duration
}

// 编译期断言:默认探测器满足接口。
var _ ExitProber = (*Prober)(nil)

// Probe 走给定代理访问回显服务,返回出口信息。
//
// 探不通(连接失败、超时、回显内容里没有 IP)都算失败:
// 探不通的代理对注册来说等于没有 —— 注册流程会在中途因为连不上而失败,
// 那时候再回头查是哪个代理有问题,已经烧掉半个账号了。
func (p *Prober) Probe(ctx context.Context, proxyURL string) (Exit, error) {
	urls := p.URLs
	if len(urls) == 0 {
		urls = DefaultProbeURLs
	}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	var lastErr error
	for _, u := range urls {
		ctx2, cancel := context.WithTimeout(ctx, timeout)
		exit, err := probeOnce(ctx2, u, proxyURL)
		cancel()
		if err == nil {
			return exit, nil
		}
		lastErr = err
	}
	return Exit{}, fmt.Errorf("proxy: probe %s failed: %w", Redact(proxyURL), lastErr)
}

// probeOnce 访问一次回显服务并解析结果。
func probeOnce(ctx context.Context, probeURL, proxyURL string) (Exit, error) {
	client := bogdanfinn.NewStdClient()
	// 构造失败时 client.Client 是 nil,后面每一步都会 panic。
	// 探活的全部意义是「这条不通就跳过」,探活自己先崩了就没意义了。
	if err := client.Err(); err != nil {
		return Exit{}, err
	}
	if proxyURL != "" {
		if err := client.SetProxy(proxyURL); err != nil {
			// ⚠️ **不许 %w 直拼**:上游(tls-client)的报错里**原样回显**代理地址
			// (可能带 `user:pass@` 的**代理口令**)⇒ 走 proxySetError 统一脱敏
			// (顶层文本与**错误链**里都不许有原始地址)。
			return Exit{}, proxySetError(proxyURL, err)
		}
		// 上游的 SetProxy 解析失败时会静默回退直连(还返回 nil)。
		// 不核对的话,回显服务返回的是**本机**的出口 IP,
		// 于是池子会把一个错的出口记进状态文件 —— 一号一出口就废了。
		if got := client.GetProxy(); got != proxyURL {
			return Exit{}, fmt.Errorf("proxy not applied (want %s, got %q)", Redact(proxyURL), Redact(got))
		}
	}
	defer func() {
		if client.Client != nil {
			client.Client.CloseIdleConnections()
		}
	}()

	headers := httpclient.AuroraHeaders{
		"accept": "text/plain,application/json;q=0.9,*/*;q=0.8",
		"user-agent": "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
			"(KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36",
	}
	resp, err := client.Request(httpclient.GET, probeURL, headers, nil, nil)
	if err != nil {
		return Exit{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return Exit{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return Exit{}, fmt.Errorf("status %d: %s", resp.StatusCode, truncate(string(body), 120))
	}
	exit := ParseExit(string(body))
	if exit.IP == "" {
		return Exit{}, fmt.Errorf("no ip in response: %s", truncate(string(body), 120))
	}
	return exit, nil
}

// ParseExit 从回显服务的响应里解析出口 IP 与国家。
//
// 支持三种回显格式:
//
//	{"ip":"1.2.3.4"}                 —— JSON(ipify)
//	ip=1.2.3.4\nloc=US\nts=…        —— key=value(Cloudflare trace)
//	1.2.3.4                         —— 纯文本
func ParseExit(body string) Exit {
	trimmed := strings.TrimSpace(body)

	// 1) JSON。
	var j struct {
		IP          string `json:"ip"`
		Country     string `json:"country"`
		CountryCode string `json:"country_code"`
		Loc         string `json:"loc"`
	}
	if err := json.Unmarshal([]byte(trimmed), &j); err == nil {
		if isIP(j.IP) {
			country := firstNonEmpty(j.Country, j.CountryCode, j.Loc)
			return Exit{IP: j.IP, Country: country}
		}
	}

	// 2) key=value。
	var ip, loc string
	for _, line := range strings.Split(trimmed, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "ip":
			ip = strings.TrimSpace(v)
		case "loc", "country", "country_code":
			loc = strings.TrimSpace(v)
		}
	}
	if isIP(ip) {
		return Exit{IP: ip, Country: loc}
	}

	// 3) 纯文本。
	if isIP(trimmed) {
		return Exit{IP: trimmed}
	}
	return Exit{}
}

// isIP 判断字符串是不是一个合法 IP。
func isIP(s string) bool {
	return net.ParseIP(strings.TrimSpace(s)) != nil
}

// firstNonEmpty 返回第一个非空字符串。
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// proxySetError 拼「代理设置失败」那条错误 —— 文本与**错误链**里都不许有原始地址。
//
// 为什么:上游(tls-client v1.15.1)的报错里**原样回显**代理地址
// (可能是 `user:pass@host:port` 这种带**代理口令**的形态)
// ⇒ `%w` 直拼等于把口令抄进错误文本 —— 探活失败会一路带进导入报告。
//
// ⚠️ **形状知识走本包自己的 Redact**(= internal/util.RedactProxy)—— 不另写判定。
func proxySetError(proxyURL string, err error) error {
	return &proxyErr{
		addr: Redact(proxyURL),
		text: proxyErrText(proxyURL, err),
		raw:  proxyURL,
		err:  err,
	}
}

// proxyErr 是「代理相关」的错误:文本里只有脱敏后的地址与抹过的理由。
//
// ⚠️ **Unwrap 交回的是「脱敏副本」,不是原错误** ——
// 顶层文本干净**不代表错误链干净**:调用方若写
// `var ue *url.Error; errors.As(err, &ue)`,再打印 ue.Error() 或 ue.URL,
// **代理口令就又出来了**。
type proxyErr struct {
	addr string
	text string
	// raw 是**原始**代理地址 —— 只用于「逐字替换」时命中,**绝不**进任何文本。
	raw string
	err error
}

// Error 给出脱敏后的文本。
func (e *proxyErr) Error() string {
	if e.text == "" {
		return fmt.Sprintf("set proxy: %s", e.addr)
	}
	return fmt.Sprintf("set proxy: %s: %s", e.addr, e.text)
}

// Unwrap 交回内层错误的**脱敏副本** —— 绝不交回原错误。
//
// 两条分支:
//  1. 内层是 *url.Error ⇒ 交回**副本**:URL 走脱敏(Redact),
//     内层理由走 proxyErrText;
//  2. 内层不是 *url.Error(上游 newConnectDialer 的 `invalid url …` 是 errors.New,
//     **复制不了**)⇒ 原文本本来就干净就交回原错误(保住 errors.Is / errors.As);
//     不干净就交回一份「文本已脱敏、**不再往下 Unwrap**」的包装。
func (e *proxyErr) Unwrap() error {
	if e.err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(e.err, &ue) && ue != nil {
		ue2 := *ue
		ue2.URL = Redact(ue.URL)
		if ue2.Err != nil {
			ue2.Err = &proxyInnerErr{err: ue2.Err, text: proxyErrText(e.raw, ue2.Err)}
		}
		return &ue2
	}
	if e.text == strings.TrimSpace(e.err.Error()) {
		return e.err
	}
	return &proxyInnerErr{err: e.err, text: e.text}
}

// proxyInnerErr 是「文本已脱敏、**不再往下 Unwrap**」的内层错误。
//
// 为什么要有它:内层错误**不可复制**(上游的 errors.New),
// 而它的文本又**带凭据** ⇒ 交回原错误就等于把口令留在错误链里。
type proxyInnerErr struct {
	err  error
	text string
}

// Error 给出脱敏后的文本。
func (e *proxyInnerErr) Error() string { return e.text }

// Unwrap 返 nil —— 链到此为止(原错误不许再进链)。
func (e *proxyInnerErr) Unwrap() error { return nil }

// proxyErrText 把代理相关的底层错误文本抹成「不带凭据」的形状。
//
// 两步(从严):
//  1. **原始地址逐字**换成占位符 —— 上游是**原样回显**的,逐字替换就命中;
//  2. 文本里夹带的 **URL** 走 Redact(= internal/util.RedactProxy)
//     —— 兜住「换种写法」(地址被转义后逐字替换落空的那种)。
func proxyErrText(rawProxy string, err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if rawProxy != "" {
		text = strings.ReplaceAll(text, rawProxy, "<proxy>")
	}
	text = proxyURLInTextRe.ReplaceAllStringFunc(text, Redact)
	return strings.TrimSpace(text)
}

// proxyURLInTextRe 认出错误文本里夹带的 URL。
var proxyURLInTextRe = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+`)
