package mailclient

import (
	"net/http"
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
