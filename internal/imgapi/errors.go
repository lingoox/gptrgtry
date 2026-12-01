package imgapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// 上游错误的五种语义分类。
//
// 账号池靠这些分类决定:换号、冷却、续期、还是打标签。
var (
	// ErrUnauthorized token 失效 —— 走 refresh 续期。
	ErrUnauthorized = errors.New("imgapi: token 无效")
	// ErrRateLimited 被速率限制 —— 短冷却后重试。
	ErrRateLimited = errors.New("imgapi: 被限流")
	// ErrForbidden 账号侧被拒(封禁/风控) —— 换号并累计次数。
	ErrForbidden = errors.New("imgapi: 账号被封")
	// ErrQuotaExhausted 生图额度用完 —— 等 reset_at。
	ErrQuotaExhausted = errors.New("imgapi: 生图额度用完")
	// ErrContentPolicy 内容策略拒绝 —— 调用方的锅,不该换号。
	ErrContentPolicy = errors.New("imgapi: 内容策略拒绝")
)

// Error 是带语义分类的上游错误。
type Error struct {
	// Kind 是上面五个之一。
	Kind error
	// Status 是上游的 HTTP 状态码(0 表示不是 HTTP 错误)。
	Status int
	// RetryAfter 是上游建议的等待时长(429 用)。
	RetryAfter time.Duration
	// ResetAt 是额度重置时刻(额度用完用)。
	ResetAt time.Time
	// Message 是上游原文(已截断)。
	Message string
}

func (e *Error) Error() string {
	var b strings.Builder
	if e.Kind != nil {
		// Kind 的文本**已经带 "imgapi: " 前缀**(规格钉死的 sentinel 字面量),
		// 再加一遍就成了 "imgapi: imgapi: 被限流"。
		b.WriteString(e.Kind.Error())
	} else {
		b.WriteString("imgapi: 上游错误")
	}
	if e.Status != 0 {
		fmt.Fprintf(&b, " (HTTP %d)", e.Status)
	}
	if e.RetryAfter > 0 {
		fmt.Fprintf(&b, " retry_after=%s", e.RetryAfter)
	}
	if !e.ResetAt.IsZero() {
		fmt.Fprintf(&b, " reset_at=%s", e.ResetAt.UTC().Format(time.RFC3339))
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	return b.String()
}

// Unwrap 让 errors.Is(err, ErrRateLimited) 能用。
func (e *Error) Unwrap() error { return e.Kind }

// isKind 判断 err 是不是某一类。
func isKind(err error, kind error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind == kind
	}
	return false
}

// kindForStatus 把 HTTP 状态码映射成语义分类。
func kindForStatus(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		return ErrForbidden
	case http.StatusTooManyRequests:
		return ErrRateLimited
	}
	return nil
}

// httpError 把非 2xx 响应变成带分类的错误。
//
// 响应头和 body 一起给:429 的重试时长就藏在这两处,
// 不带进来 Error.RetryAfter 就永远是 0(账号池拿不到冷却时长)。
// 解析不出重试时长**不影响分类** —— 429 仍然是 ErrRateLimited。
func (c *Client) httpError(path string, status int, header http.Header, raw []byte) error {
	return &Error{
		Kind:       kindForStatus(status),
		Status:     status,
		RetryAfter: retryAfter(header, raw),
		Message:    fmt.Sprintf("%s: %s", path, snippet(raw, 300)),
	}
}

// snippet 截断响应体,按 rune 切(不劈 UTF-8)。
func snippet(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// classifyText 把「HTTP 200 但正文是拒绝文案」的情况分类。
//
// Task 5 会把完整的关键词表和顺序规则补齐;这里先给一个
// 保守实现 —— 认不出就返回 nil(别把正常文本误判成错误)。
func classifyText(text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return nil
}
