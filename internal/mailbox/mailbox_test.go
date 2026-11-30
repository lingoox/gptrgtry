package mailbox

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	mailclient "gptrgtry/internal/mailbox/mailclient"
)

// TestExtractOTP 从 OpenAI 验证码邮件正文里提取 6 位数字。
func TestExtractOTP(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "chinese template",
			body: "输入此临时验证码以继续：\n\n616515\n\n如果你无意登录 OpenAI，请重置密码。",
			want: "616515",
		},
		{
			name: "english template",
			body: "Your temporary login code is 805716. Do not share it with anyone.",
			want: "805716",
		},
		{
			name: "no code",
			body: "hello world",
			want: "",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ExtractOTP(c.body); got != c.want {
				t.Fatalf("ExtractOTP() = %q, want %q", got, c.want)
			}
		})
	}
}

// TestExtractOTP_PrefersSixDigitCandidate 邮件里出现多个数字时取 6 位的那一个。
func TestExtractOTP_PrefersSixDigitCandidate(t *testing.T) {
	body := "OpenAI 2026 reference 616515 code"
	if got := ExtractOTP(body); got != "616515" {
		t.Fatalf("ExtractOTP() = %q, want 616515", got)
	}
}

// fakeFetcher 是 protocolFetcher 的测试替身,不触网。
type fakeFetcher struct {
	graphRes mailclient.GraphResponse
	graphErr error
	imapRes  mailclient.GraphResponse
	imapErr  error

	graphCalls int
	imapCalls  int
}

// FetchGraph 返回预置的 Graph 结果。
func (f *fakeFetcher) FetchGraph(mailclient.Payload) (mailclient.GraphResponse, error) {
	f.graphCalls++
	if f.graphErr != nil {
		return mailclient.GraphResponse{}, f.graphErr
	}
	return f.graphRes, nil
}

// FetchIMAP 返回预置的 IMAP 结果。
func (f *fakeFetcher) FetchIMAP(mailclient.Payload) (mailclient.GraphResponse, error) {
	f.imapCalls++
	if f.imapErr != nil {
		return mailclient.GraphResponse{}, f.imapErr
	}
	return f.imapRes, nil
}

// newTestMicrosoft 造一个注入替身的 provider,不触网。
func newTestMicrosoft(f protocolFetcher) *Microsoft {
	return &Microsoft{
		BaseURL:     "https://mail.invalid",
		fetch:       f,
		initSession: func() error { return nil },
	}
}

// testParams 造一份短超时、快轮询的取码参数。
func testParams() Params {
	return Params{
		Email:    "user@example.com",
		ClientID: "client-id",
		Interval: time.Millisecond,
		Timeout:  50 * time.Millisecond,
	}
}

// mail 造一封 OpenAI 验证码邮件。
func mail(date, body string) mailclient.Email {
	return mailclient.Email{
		Subject:  "Your ChatGPT login code",
		From:     "OpenAI <noreply@openai.com>",
		Date:     date,
		BodyText: body,
	}
}

// TestWaitOTP_FallsBackToIMAPWhenGraphFails Graph 报错时应改用 IMAP。
func TestWaitOTP_FallsBackToIMAPWhenGraphFails(t *testing.T) {
	fake := &fakeFetcher{
		graphErr: errors.New("graph unsupported for this account"),
		imapRes: mailclient.GraphResponse{
			Success: true,
			Emails:  []mailclient.Email{mail("2026-11-30T05:00:00Z", "your code is 424242")},
		},
	}
	m := newTestMicrosoft(fake)

	got, err := m.WaitOTP(context.Background(), testParams())
	if err != nil {
		t.Fatalf("WaitOTP() error = %v", err)
	}
	if got != "424242" {
		t.Fatalf("WaitOTP() = %q, want %q", got, "424242")
	}
	if fake.graphCalls == 0 {
		t.Fatal("FetchGraph was never called")
	}
	if fake.imapCalls == 0 {
		t.Fatal("FetchIMAP was never called after graph failure")
	}
}

// TestWaitOTP_FallsBackToIMAPWhenGraphHasNoCode Graph 成功但没有验证码时应改用 IMAP。
func TestWaitOTP_FallsBackToIMAPWhenGraphHasNoCode(t *testing.T) {
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{
			Success: true,
			Emails:  []mailclient.Email{mail("2026-11-30T05:00:00Z", "welcome to chatgpt")},
		},
		imapRes: mailclient.GraphResponse{
			Success: true,
			Emails:  []mailclient.Email{mail("2026-11-30T05:01:00Z", "your code is 135790")},
		},
	}
	m := newTestMicrosoft(fake)

	got, err := m.WaitOTP(context.Background(), testParams())
	if err != nil {
		t.Fatalf("WaitOTP() error = %v", err)
	}
	if got != "135790" {
		t.Fatalf("WaitOTP() = %q, want %q", got, "135790")
	}
	if fake.imapCalls == 0 {
		t.Fatal("FetchIMAP was never called after graph returned no code")
	}
}

// TestWaitOTP_FallsBackToIMAPWhenGraphSuccessFalse Graph 返回 success=false 时应改用 IMAP。
func TestWaitOTP_FallsBackToIMAPWhenGraphSuccessFalse(t *testing.T) {
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{Success: false},
		imapRes: mailclient.GraphResponse{
			Success: true,
			Emails:  []mailclient.Email{mail("2026-11-30T05:00:00Z", "your code is 246810")},
		},
	}
	m := newTestMicrosoft(fake)

	got, err := m.WaitOTP(context.Background(), testParams())
	if err != nil {
		t.Fatalf("WaitOTP() error = %v", err)
	}
	if got != "246810" {
		t.Fatalf("WaitOTP() = %q, want %q", got, "246810")
	}
	if fake.imapCalls == 0 {
		t.Fatal("FetchIMAP was never called after graph reported success=false")
	}
}

// TestWaitOTP_PicksNewestEmail 多封匹配邮件里应取最新一封的验证码。
func TestWaitOTP_PicksNewestEmail(t *testing.T) {
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{
			Success: true,
			Emails: []mailclient.Email{
				mail("2026-11-30T05:00:00Z", "your code is 111111"),
				mail("2026-11-30T06:00:00Z", "your code is 222222"),
			},
		},
	}
	m := newTestMicrosoft(fake)

	got, err := m.WaitOTP(context.Background(), testParams())
	if err != nil {
		t.Fatalf("WaitOTP() error = %v", err)
	}
	if got != "222222" {
		t.Fatalf("WaitOTP() = %q, want %q", got, "222222")
	}
}

// TestWaitOTP_UnparseableDateDoesNotWin 日期解析不出来的邮件不应胜过有日期的邮件。
func TestWaitOTP_UnparseableDateDoesNotWin(t *testing.T) {
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{
			Success: true,
			Emails: []mailclient.Email{
				mail("not-a-date", "your code is 333333"),
				mail("2026-11-30T06:00:00Z", "your code is 444444"),
			},
		},
	}
	m := newTestMicrosoft(fake)

	got, err := m.WaitOTP(context.Background(), testParams())
	if err != nil {
		t.Fatalf("WaitOTP() error = %v", err)
	}
	if got != "444444" {
		t.Fatalf("WaitOTP() = %q, want %q", got, "444444")
	}
}

// TestWaitOTP_SkipsOtherSenders 发件人不匹配的邮件应被忽略。
func TestWaitOTP_SkipsOtherSenders(t *testing.T) {
	other := mailclient.Email{
		Subject:  "newsletter",
		From:     "Marketing <news@example.com>",
		Date:     "2026-11-30T06:00:00Z",
		BodyText: "your code is 999999",
	}
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{
			Success: true,
			Emails:  []mailclient.Email{other},
		},
		imapRes: mailclient.GraphResponse{
			Success: true,
			Emails:  []mailclient.Email{mail("2026-11-30T05:00:00Z", "your code is 567890")},
		},
	}
	m := newTestMicrosoft(fake)

	got, err := m.WaitOTP(context.Background(), testParams())
	if err != nil {
		t.Fatalf("WaitOTP() error = %v", err)
	}
	if got != "567890" {
		t.Fatalf("WaitOTP() = %q, want %q", got, "567890")
	}
}

// TestWaitOTP_SinceFilter 只接受 Since 之后收到的邮件。
func TestWaitOTP_SinceFilter(t *testing.T) {
	since := time.Date(2026, 11, 30, 5, 30, 0, 0, time.UTC)
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{
			Success: true,
			Emails: []mailclient.Email{
				mail("2026-11-30T05:00:00Z", "your code is 111111"), // 早于 since
				mail("2026-11-30T06:00:00Z", "your code is 222222"),
			},
		},
	}
	m := newTestMicrosoft(fake)

	p := testParams()
	p.Since = since
	got, err := m.WaitOTP(context.Background(), p)
	if err != nil {
		t.Fatalf("WaitOTP() error = %v", err)
	}
	if got != "222222" {
		t.Fatalf("WaitOTP() = %q, want %q", got, "222222")
	}
}

// TestWaitOTP_OlderCodeUsedWhenNewerHasNone 新邮件没有验证码时应继续往旧邮件里找。
func TestWaitOTP_OlderCodeUsedWhenNewerHasNone(t *testing.T) {
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{
			Success: true,
			Emails: []mailclient.Email{
				mail("2026-11-30T05:00:00Z", "your code is 222222"), // 旧邮件带验证码
				mail("2026-11-30T06:00:00Z", "welcome to chatgpt"),  // 新邮件没有验证码
			},
		},
	}
	m := newTestMicrosoft(fake)

	got, err := m.WaitOTP(context.Background(), testParams())
	if err != nil {
		t.Fatalf("WaitOTP() error = %v", err)
	}
	if got != "222222" {
		t.Fatalf("WaitOTP() = %q, want %q", got, "222222")
	}
}

// TestWaitOTP_SkipsIMAPWhenGraphFindsCode Graph 已经拿到验证码时不应再调 IMAP。
func TestWaitOTP_SkipsIMAPWhenGraphFindsCode(t *testing.T) {
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{
			Success: true,
			Emails:  []mailclient.Email{mail("2026-11-30T05:00:00Z", "your code is 777777")},
		},
	}
	m := newTestMicrosoft(fake)

	got, err := m.WaitOTP(context.Background(), testParams())
	if err != nil {
		t.Fatalf("WaitOTP() error = %v", err)
	}
	if got != "777777" {
		t.Fatalf("WaitOTP() = %q, want %q", got, "777777")
	}
	if fake.imapCalls != 0 {
		t.Fatalf("FetchIMAP called %d times, want 0", fake.imapCalls)
	}
}

// TestWaitOTP_TimeoutMentionsProtocolError 超时错误里必须带上协议失败原因。
func TestWaitOTP_TimeoutMentionsProtocolError(t *testing.T) {
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{Success: true},
		imapErr:  errors.New("refresh token rejected"),
	}
	m := newTestMicrosoft(fake)

	_, err := m.WaitOTP(context.Background(), testParams())
	if err == nil {
		t.Fatal("WaitOTP() error = nil, want timeout error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "imap") {
		t.Fatalf("WaitOTP() error = %q, want it to mention the failing protocol", msg)
	}
	if !strings.Contains(msg, "refresh token rejected") {
		t.Fatalf("WaitOTP() error = %q, want it to include the protocol error detail", msg)
	}
}

// TestWaitOTP_ClearsStaleProtocolError 某一次抓取干净成功后,超时的报错里
// 不该再挂着那个早已不复现的旧协议错误 —— 那会把排查带偏。
func TestWaitOTP_ClearsStaleProtocolError(t *testing.T) {
	fake := &sequenceFetcher{results: []sequenceResult{
		{err: errors.New("graph unsupported for this account")},
		{res: mailclient.GraphResponse{Success: true}},
	}}
	m := newTestMicrosoft(fake)

	_, err := m.WaitOTP(context.Background(), testParams())
	if err == nil {
		t.Fatal("WaitOTP() error = nil, want timeout error")
	}
	if strings.Contains(err.Error(), "graph unsupported for this account") {
		t.Fatalf("WaitOTP() error = %q, want the stale protocol error to be cleared", err.Error())
	}
	if !strings.Contains(err.Error(), "no otp found") {
		t.Fatalf("WaitOTP() error = %q, want it to report no otp found", err.Error())
	}
}

// sequenceResult 是 sequenceFetcher 的一次抓取结果。
type sequenceResult struct {
	res mailclient.GraphResponse
	err error
}

// sequenceFetcher 按顺序返回预置结果的测试替身,不触网。
type sequenceFetcher struct {
	results []sequenceResult
	calls   int
}

// FetchGraph 按顺序返回结果,用完以后一直返回最后一个结果。
func (f *sequenceFetcher) FetchGraph(mailclient.Payload) (mailclient.GraphResponse, error) {
	f.calls++
	idx := f.calls - 1
	if idx >= len(f.results) {
		idx = len(f.results) - 1
	}
	r := f.results[idx]
	return r.res, r.err
}

// FetchIMAP 永远返回「成功但没有验证码」。
func (f *sequenceFetcher) FetchIMAP(mailclient.Payload) (mailclient.GraphResponse, error) {
	return mailclient.GraphResponse{Success: true}, nil
}

// TestWaitOTP_NoCodeFound 两种协议都没有验证码时应超时返回错误。
func TestWaitOTP_NoCodeFound(t *testing.T) {
	fake := &fakeFetcher{
		graphRes: mailclient.GraphResponse{Success: true},
		imapRes:  mailclient.GraphResponse{Success: true},
	}
	m := newTestMicrosoft(fake)

	if _, err := m.WaitOTP(context.Background(), testParams()); err == nil {
		t.Fatal("WaitOTP() error = nil, want timeout error")
	} else if !strings.Contains(err.Error(), "no otp found") {
		t.Fatalf("WaitOTP() error = %q, want it to report no otp found", err.Error())
	}
}

// TestWaitOTP_ContextCancelled 上下文取消时应立刻返回错误。
func TestWaitOTP_ContextCancelled(t *testing.T) {
	fake := &fakeFetcher{}
	m := newTestMicrosoft(fake)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.WaitOTP(ctx, testParams()); !errors.Is(err, context.Canceled) {
		t.Fatalf("WaitOTP() error = %v, want context.Canceled", err)
	}
}

// TestNewMicrosoft_DefaultsBaseURL baseURL 为空时应使用默认地址。
func TestNewMicrosoft_DefaultsBaseURL(t *testing.T) {
	if got := NewMicrosoft("").BaseURL; got != DefaultBaseURL {
		t.Fatalf("NewMicrosoft(\"\").BaseURL = %q, want %q", got, DefaultBaseURL)
	}
	if got := NewMicrosoft("https://mail.example.com").BaseURL; got != "https://mail.example.com" {
		t.Fatalf("NewMicrosoft(baseURL).BaseURL = %q, want %q", got, "https://mail.example.com")
	}
}

// TestMailAfter 邮件时间与 since 的比较。
func TestMailAfter(t *testing.T) {
	since := time.Date(2026, 11, 30, 5, 30, 0, 0, time.UTC)
	cases := []struct {
		name string
		date string
		want bool
	}{
		{name: "newer", date: "2026-11-30T06:00:00Z", want: true},
		{name: "older", date: "2026-11-30T05:00:00Z", want: false},
		{name: "empty keeps", date: "", want: true},
		{name: "unparseable keeps", date: "not-a-date", want: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := mailAfter(c.date, since); got != c.want {
				t.Fatalf("mailAfter(%q) = %v, want %v", c.date, got, c.want)
			}
		})
	}
}
