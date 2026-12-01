package mailclient

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultTimeout 是默认的单次 HTTP 请求超时。
const DefaultTimeout = 30 * time.Second

// Client 是邮件服务的协议兼容客户端。
type Client struct {
	// BaseURL 是服务端根地址，如 https://mail.chatai.codes。
	BaseURL string
	// HTTP 是底层 HTTP 客户端；默认带 DefaultTimeout 超时，可整体替换以自定义 Transport/超时。
	HTTP *http.Client
	// Session 是 InitSession 建立的会话，InitSession 前为 nil。
	Session *SecuritySession
	// Key 是会话密钥（AES-256），InitSession 前为 nil。
	Key []byte
}

// NewClient 为给定 baseURL 创建带默认超时（DefaultTimeout）的 Client。
func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: baseURL,
		HTTP:    &http.Client{Timeout: DefaultTimeout},
	}
}

// SetProxy 让后续请求走给定的 HTTP 代理。
//
// 为什么可选:取验证码走的是第三方邮件服务,它的出口 IP 与 OpenAI 的风控无关
// —— 默认直连,少一个依赖(代理挂了不至于取不到码,账号就废了)。
// 需要统一出口时再显式打开。
func (c *Client) SetProxy(proxyURL string) error {
	u, err := url.Parse(proxyURL)
	if err != nil {
		return err
	}
	// 光 url.Parse 不够:
	// "1.2.3.4:8080" 会被解析成 scheme=1.2.3.4,
	// "http://[::1" 干脆解析失败 —— 这两种都得在这里挡住,
	// 不然错误要到请求期才出现,而且表现为「取码超时」这种没法定位的样子。
	// net/http 的 ProxyURL 只认 http/https/socks5。
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5":
	default:
		return fmt.Errorf("mailclient: 不支持的代理协议 %q(要 http/https/socks5)", u.Scheme)
	}
	if u.Host == "" {
		return errors.New("mailclient: 代理地址里没有主机")
	}
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: DefaultTimeout}
	}
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil
	}
	tr := transport.Clone()
	tr.Proxy = http.ProxyURL(u)
	c.HTTP.Transport = tr
	return nil
}
