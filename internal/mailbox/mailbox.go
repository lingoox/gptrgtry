// Package mailbox 从邮箱里取 OpenAI 发出的邮箱验证码。
//
// 上游 github.com/jocker-l/mailclient 是对 mail.chatai.codes 的协议逆向,
// 已原样复制到 internal/mailbox/mailclient(保留 LICENSE)。
package mailbox

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	mailclient "gptrgtry/internal/mailbox/mailclient"
)

// DefaultBaseURL 是 mail.chatai.codes 的默认地址。
const DefaultBaseURL = "https://mail.chatai.codes"

// DefaultFrom 是 OpenAI 验证码邮件的发件人关键字。
const DefaultFrom = "openai"

// otpPattern 匹配 6 位验证码。
var otpPattern = regexp.MustCompile(`\b(\d{6})\b`)

// Params 是一次取码的入参。
type Params struct {
	// Email 是收码邮箱。
	Email string
	// ClientID / RefreshToken 是该邮箱的 graph 凭据(来自 outlook.txt)。
	ClientID     string
	RefreshToken string
	// From 是发件人关键字,空则用 DefaultFrom。
	From string
	// Since 只看这个时间之后收到的邮件,空则不看时间。
	Since time.Time
	// Timeout 是等待验证码的最长时间。
	Timeout time.Duration
	// Interval 是轮询间隔。
	Interval time.Duration
}

// Provider 是验证码来源。
type Provider interface {
	// WaitOTP 阻塞等待验证码并返回 6 位数字。
	WaitOTP(ctx context.Context, p Params) (string, error)
}

// ExtractOTP 从邮件正文里提取 6 位验证码,取不到返回空串。
func ExtractOTP(body string) string {
	m := otpPattern.FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return m[1]
}

// protocolFetcher 抽象 mail.chatai.codes 的两种抓取协议,便于注入测试替身。
// *mailclient.Client 原生满足该接口(Graph 与 IMAP 两个接口请求/响应完全同构)。
type protocolFetcher interface {
	// FetchGraph 通过 Graph 协议抓取邮件。
	FetchGraph(account mailclient.Payload) (mailclient.GraphResponse, error)
	// FetchIMAP 通过 IMAP 协议抓取邮件。
	FetchIMAP(account mailclient.Payload) (mailclient.GraphResponse, error)
}

// 编译期断言:真实客户端与 provider 都满足预期接口。
var (
	_ protocolFetcher = (*mailclient.Client)(nil)
	_ Provider        = (*Microsoft)(nil)
)

// Microsoft 是通过 mail.chatai.codes 取码的 Provider。
type Microsoft struct {
	// BaseURL 是 mail.chatai.codes 的地址。
	BaseURL string
	// Proxy 是取码请求走的 HTTP 代理,空表示直连。
	//
	// 默认直连:取码走的是第三方邮件服务,它的出口跟 OpenAI 的风控无关,
	// 而代理一挂就取不到码,账号也就废了。要统一出口时再显式设。
	Proxy string

	// fetch 是协议抓取器,默认使用真实的 *mailclient.Client。
	fetch protocolFetcher
	// initSession 建立安全会话,默认调用 client.InitSession。
	// 注入测试替身时可以留空(替身自行管理会话)。
	initSession func() error
	// proxyErr 是设置代理时的错误。
	//
	// 设不上代理就静默直连是不行的:用户显式给了 -mail-proxy 就是想统一出口,
	// 悄悄直连把这个意图作废了 —— 所以这里把错误记下来,取码时直接报出来。
	proxyErr error
}

// NewMicrosoft 构造 Microsoft provider。
func NewMicrosoft(baseURL string) *Microsoft {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Microsoft{BaseURL: baseURL}
}

// resolve 返回实际使用的抓取器与会话建立函数。
// 没有注入替身时,用真实的 *mailclient.Client 走网络。
func (m *Microsoft) resolve() (protocolFetcher, func() error) {
	if m.fetch == nil {
		client := mailclient.NewClient(m.BaseURL)
		if m.Proxy != "" {
			// 代理设不上就**报出来**,不能悄悄直连:
			// 用户显式给了 -mail-proxy 就是想统一出口,
			// 静默直连既作废了意图,也让人以为「取码走了代理」。
			m.proxyErr = client.SetProxy(m.Proxy)
		}
		return client, client.InitSession
	}
	if m.initSession == nil {
		return m.fetch, func() error { return nil }
	}
	return m.fetch, m.initSession
}

// WaitOTP 轮询邮箱直到出现符合发件人条件的验证码。
func (m *Microsoft) WaitOTP(ctx context.Context, p Params) (string, error) {
	if p.Timeout <= 0 {
		p.Timeout = 3 * time.Minute
	}
	if p.Interval <= 0 {
		p.Interval = 5 * time.Second
	}
	from := p.From
	if from == "" {
		from = DefaultFrom
	}

	fetcher, initSession := m.resolve()
	if m.proxyErr != nil {
		// 代理没设上,就别假装在走代理 —— 直接报错。
		return "", fmt.Errorf("mailbox: 取码代理没生效: %w", m.proxyErr)
	}
	deadline := time.Now().Add(p.Timeout)
	// lastErr 记住最近一次抓取出现的协议错误,超时后一并报给调用方,
	// 免得"某个协议一直在失败"这件事被一个笼统的"没找到验证码"盖掉。
	// 只有**仍在复现**的错误才留在这里:某一次抓取干净成功后它就被清掉。
	var lastErr error
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		code, err := m.fetchOnce(fetcher, initSession, p, from)
		if err == nil && code != "" {
			return code, nil
		}
		// 某一次抓取**干净成功**(没有协议错误)时,把 lastErr 清掉:
		// 那个旧错误早已不复现,挂在超时信息里只会把排查带偏。
		if err != nil {
			lastErr = err
		} else {
			lastErr = nil
		}
		if time.Now().After(deadline) {
			if lastErr != nil {
				return "", fmt.Errorf("mailbox: no otp found within %v (last protocol errors: %w)", p.Timeout, lastErr)
			}
			return "", fmt.Errorf("mailbox: no otp found within %v", p.Timeout)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(p.Interval):
		}
	}
}

// fetchOnce 抓一次邮箱并尝试提取验证码。
//
// 上游 README 明确说明:不同账号可能只能走其中一种协议——有的走 Graph,有的走 IMAP,
// 所以两种协议都要试:Graph 报错、success=false 或没找到验证码时,继续尝试 IMAP。
func (m *Microsoft) fetchOnce(fetcher protocolFetcher, initSession func() error, p Params, from string) (string, error) {
	if initSession != nil {
		if err := initSession(); err != nil {
			return "", fmt.Errorf("session: %w", err)
		}
	}
	payload := mailclient.Payload{
		Email:        p.Email,
		ClientID:     p.ClientID,
		RefreshToken: p.RefreshToken,
	}

	protocols := []struct {
		name  string
		fetch func(mailclient.Payload) (mailclient.GraphResponse, error)
	}{
		{"graph", fetcher.FetchGraph},
		{"imap", fetcher.FetchIMAP},
	}

	var errs []error
	for _, proto := range protocols {
		res, err := proto.fetch(payload)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", proto.name, err))
			continue
		}
		// 上游在部分失败场景下会返回 HTTP 200 + success=false。
		if !res.Success {
			errs = append(errs, fmt.Errorf("%s: server reported success=false", proto.name))
			continue
		}
		if code := pickOTP(res.Emails, p, from); code != "" {
			return code, nil
		}
	}
	// 协议错误必须往上带:哪怕另一个协议成功但没找到验证码,
	// 也要让调用方看到"某个协议一直在失败"(比如 refresh token 失效)。
	if len(errs) > 0 {
		return "", errors.Join(errs...)
	}
	return "", nil
}

// pickOTP 在满足发件人与时间条件的邮件里按时间从新到旧扫描,
// 返回最新一封"确实含有验证码"的邮件里的验证码。
//
// 发件人关键字是子串匹配,欢迎信/营销信也会命中"openai";
// 如果只看最新一封,一封没有验证码的新邮件会把真正带验证码的旧邮件挡住。
// 所以候选按时间从新到旧逐封尝试,谁先吐出验证码就用谁 ——
// 在"都带验证码"的邮件之间,依然是最新的一封赢。
func pickOTP(emails []mailclient.Email, p Params, from string) string {
	want := strings.ToLower(from)

	candidates := make([]mailclient.Email, 0, len(emails))
	for _, mail := range emails {
		if !strings.Contains(strings.ToLower(mail.From+" "+mail.Subject), want) {
			continue
		}
		if !p.Since.IsZero() && !mailAfter(mail.Date, p.Since) {
			continue
		}
		candidates = append(candidates, mail)
	}

	// 按时间从新到旧排序;日期解析不出来的排在最后,彼此保持原列表顺序。
	sort.SliceStable(candidates, func(i, j int) bool {
		return newerThan(candidates[i].Date, candidates[j].Date)
	})

	for _, mail := range candidates {
		body := mail.BodyText
		if body == "" {
			body = mail.BodyHTML
		}
		if code := ExtractOTP(body); code != "" {
			return code
		}
	}
	return ""
}

// newerThan 判断邮件 a 是否比邮件 b 新。
// 日期解析不出来(空串或非 RFC3339)的邮件视为比任何带日期的邮件都旧;
// 两个都解析不出来时保持列表原有顺序(先出现的算更新)。
func newerThan(a, b string) bool {
	ta, okA := parseMailDate(a)
	tb, okB := parseMailDate(b)
	if !okA {
		return false
	}
	if !okB {
		return true
	}
	return ta.After(tb)
}

// parseMailDate 解析邮件日期,解析不出来返回 false。
// 上游的 Email.Date 是字符串(实测形如 "2026-11-30T05:22:24Z",RFC3339)。
func parseMailDate(date string) (time.Time, bool) {
	if date == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// mailAfter 判断邮件时间是否晚于 since。
// mailclient 的 Email.Date 是字符串(实测形如 "2026-11-30T05:22:24Z",RFC3339)。
// 解析不了就返回 true —— 宁可多看一封,也不要漏掉验证码。
func mailAfter(date string, since time.Time) bool {
	if date == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return true
	}
	return t.After(since)
}
