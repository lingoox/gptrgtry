package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
)

// seqPool 是「按顺序发号」的假账号池。
//
// ⚠️ 为什么不用 server_test.go 里的 fakePool:那个每次都返回**同一个**号,
// 证明不了「重试换了一个号」—— 而那正是本卡最要紧的一条语义(T42.7)。
type seqPool struct {
	mu sync.Mutex
	// accounts 是依次发下去的账号。
	accounts []pool.Account
	// acquireErrs 逐次覆盖取号的错误(第 i 次用 acquireErrs[i];越界 = 不出错)。
	acquireErrs []error
	// acquired / released / triggers 记录每次取号与归还。
	acquired []int64
	released []int64
	triggers []pool.Trigger
	// calls 是取号次数。
	calls int
}

// Acquire 实现 AccountPool。
func (p *seqPool) Acquire(ctx context.Context, candidates []int64) (pool.Lease, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.calls
	p.calls++
	if i < len(p.acquireErrs) && p.acquireErrs[i] != nil {
		return pool.Lease{}, p.acquireErrs[i]
	}
	if len(p.accounts) == 0 {
		return pool.Lease{}, pool.ErrNoAvailableAccount
	}
	acc := p.accounts[i%len(p.accounts)]
	p.acquired = append(p.acquired, acc.ID)
	return pool.Lease{Account: acc, Token: "test-lease-token", ExpiresAt: fixedNow.Add(time.Minute)}, nil
}

// Release 实现 AccountPool。
func (p *seqPool) Release(ctx context.Context, lease pool.Lease, trigger pool.Trigger, params pool.Params) (pool.Transition, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.released = append(p.released, lease.Account.ID)
	p.triggers = append(p.triggers, trigger)
	return pool.Transition{Next: pool.StatusFresh}, nil
}

// seqClient 是「按顺序给结果」的假生图客户端。
type seqClient struct {
	mu sync.Mutex
	// results 逐次给结果(第 i 次用 results[i];越界 = 用最后一个)。
	results []*imgapi.Result
	// errs 逐次给错误(第 i 次用 errs[i];nil = 不出错)。
	errs []error
	// onCall 是每次调用后的钩子(用来取消 ctx 之类);nil ⇒ 不做。
	onCall func(callIndex int)
	// calls 是被调次数;prompts 记录收到的提示词。
	calls   int
	prompts []string
}

// Generate 实现 ImageClient。
func (c *seqClient) Generate(ctx context.Context, opts imgapi.GenerateOptions) (*imgapi.Result, error) {
	c.mu.Lock()
	c.calls++
	i := c.calls - 1
	c.prompts = append(c.prompts, opts.Prompt)
	var res *imgapi.Result
	if i < len(c.results) {
		res = c.results[i]
	} else if len(c.results) > 0 {
		res = c.results[len(c.results)-1]
	}
	var err error
	if i < len(c.errs) {
		err = c.errs[i]
	}
	hook := c.onCall
	c.mu.Unlock()
	if hook != nil {
		hook(i)
	}
	if err != nil {
		return nil, err
	}
	return res, nil
}

// newTestServerWithMaxAttempts 造一个指定重试上限的网关。
func newTestServerWithMaxAttempts(t *testing.T, p AccountPool, c ClientFactory, maxAttempts int) *Server {
	t.Helper()
	s, err := NewServer(p, c, ServerOptions{
		Now:         func() time.Time { return fixedNow },
		MaxAttempts: maxAttempts,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	return s
}

// decodeImageData 把响应体解成 ImageResponse,并把每张图的字节取出来。
func decodeImageData(t *testing.T, body []byte) (ImageResponse, [][]byte) {
	t.Helper()
	var resp ImageResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("解响应体: %v;正文: %s", err, string(body))
	}
	out := make([][]byte, 0, len(resp.Data))
	for i, d := range resp.Data {
		raw, err := base64.StdEncoding.DecodeString(d.B64JSON)
		if err != nil {
			t.Fatalf("解第 %d 条的 base64: %v", i, err)
		}
		out = append(out, raw)
	}
	return resp, out
}

// imgResult 造一个「只含一张图」的上游结果。
func imgResult(data []byte) *imgapi.Result {
	return &imgapi.Result{
		ConversationID: "test-conversation",
		Images:         []imgapi.Image{{FileID: "file_test", MIME: "image/png", Data: data}},
	}
}

// ─── T42.3 —— n 张 ⇒ n 次单请求 ───────────────────────────────────

// TestServerSplitsRequestIntoNSingleCalls 钉住「n=3 ⇒ 生图 3 次」。
//
// ⚠️ **上游没有 n 这个旋钮** ⇒ 网关只能拆成 n 个单图子请求
// (每个子请求自己取号、自己生图、自己归还)⇒ 取号与归也都必须是 3 次。
func TestServerSplitsRequestIntoNSingleCalls(t *testing.T) {
	pngs := [][]byte{
		{0x89, 'P', 'N', 'G', 0x01},
		{0x89, 'P', 'N', 'G', 0x02},
		{0x89, 'P', 'N', 'G', 0x03},
	}
	results := make([]*imgapi.Result, 0, len(pngs))
	for _, p := range pngs {
		results = append(results, imgResult(p))
	}
	client := &seqClient{results: results}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}, {ID: 3}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	if client.calls != 3 {
		t.Fatalf("生图被调 %d 次,想要 3 次(一个子请求一次)", client.calls)
	}
	if p.calls != 3 {
		t.Fatalf("Acquire 被调 %d 次,想要 3 次", p.calls)
	}
	if len(p.released) != 3 {
		t.Fatalf("Release 被调 %d 次,想要 3 次", len(p.released))
	}
	_, datas := decodeImageData(t, rec.Body.Bytes())
	if len(datas) != 3 {
		t.Fatalf("data 条数 = %d,想要 3", len(datas))
	}
	for i, want := range pngs {
		if !bytes.Equal(datas[i], want) {
			t.Fatalf("data[%d] 的字节 = %v,想要 %v", i, datas[i], want)
		}
	}
}

// ─── T42.4 —— 聚合的顺序不许乱 ─────────────────────────────────────

// TestServerAggregatesImagesInSubRequestOrder 钉住「data[i] 对应第 i 个子请求」。
//
// ⚠️ 顺序错了客户端就分不清哪张是哪张 ⇒ 钉住它。
func TestServerAggregatesImagesInSubRequestOrder(t *testing.T) {
	pngs := [][]byte{
		{0x01, 0x02, 0x03},
		{0x0a, 0x0b, 0x0c},
		{0xf1, 0xf2, 0xf3},
	}
	results := make([]*imgapi.Result, 0, len(pngs))
	for _, p := range pngs {
		results = append(results, imgResult(p))
	}
	client := &seqClient{results: results}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}, {ID: 3}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	_, datas := decodeImageData(t, rec.Body.Bytes())
	if len(datas) != 3 {
		t.Fatalf("data 条数 = %d,想要 3", len(datas))
	}
	for i, want := range pngs {
		if !bytes.Equal(datas[i], want) {
			t.Fatalf("data[%d] 的字节 = %v,想要 %v(顺序不许乱)", i, datas[i], want)
		}
	}
}

// ─── T42.5 —— 一个子请求只贡献一张图 ─────────────────────────────

// TestServerTakesOnlyFirstImagePerSubRequest 钉住「上游给了多张只取第一张」。
//
// ⚠️ **len(data) == n 是硬保证** ⇒ 上游真给了多张时,多余的丢掉。
func TestServerTakesOnlyFirstImagePerSubRequest(t *testing.T) {
	first := []byte{0x01, 0x01}
	second := []byte{0x02, 0x02}
	client := &seqClient{results: []*imgapi.Result{{
		Images: []imgapi.Image{{Data: first}, {Data: second}},
	}}}
	p := &seqPool{accounts: []pool.Account{{ID: 1}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	_, datas := decodeImageData(t, rec.Body.Bytes())
	if len(datas) != 1 {
		t.Fatalf("data 条数 = %d,想要 1(上游给了 2 张,只取第一张)", len(datas))
	}
	if !bytes.Equal(datas[0], first) {
		t.Fatalf("data[0] 的字节 = %v,想要第一张 %v", datas[0], first)
	}
}

// ─── T42.6 —— n=1 的行为与 P4-1 一致 ──────────────────────────────

// TestServerSingleImageRequestStillUsesOneAccount 钉住「n=1 走的是同一条路径」。
func TestServerSingleImageRequestStillUsesOneAccount(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G'}
	client := &seqClient{results: []*imgapi.Result{imgResult(png)}}
	p := &seqPool{accounts: []pool.Account{{ID: 7}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	if p.calls != 1 {
		t.Fatalf("Acquire 被调 %d 次,想要 1 次", p.calls)
	}
	if len(p.released) != 1 {
		t.Fatalf("Release 被调 %d 次,想要 1 次", len(p.released))
	}
	if len(p.triggers) != 1 || p.triggers[0] != pool.TriggerSuccess {
		t.Fatalf("归还的 trigger = %v,想要 %v", p.triggers, pool.TriggerSuccess)
	}
	resp, datas := decodeImageData(t, rec.Body.Bytes())
	if len(datas) != 1 {
		t.Fatalf("data 条数 = %d,想要 1", len(datas))
	}
	if resp.Created != fixedNow.Unix() {
		t.Fatalf("created = %d,想要 unix 秒 %d", resp.Created, fixedNow.Unix())
	}
}

// ─── T42.12 —— 任一子请求失败 ⇒ 整个请求失败 ──────────────────────

// TestServerWholeRequestFailsWhenOneSubRequestFails 钉住「不返回部分成功」。
//
// ⚠️ **任一子请求耗尽重试 ⇒ 整个请求失败** —— 已生成的图丢弃,
// 但**所有领过的号都要归还**(否则号会一直挂在 in_use)。
func TestServerWholeRequestFailsWhenOneSubRequestFails(t *testing.T) {
	// ⚠️ 子请求 1 成功;子请求 2 的三次尝试全部 401 ⇒ 整个请求失败。
	unauthorized := &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401, Message: "上游说凭据无效"}
	client := &seqClient{
		results: []*imgapi.Result{imgResult([]byte{0x01}), nil, nil, nil},
		errs:    []error{nil, unauthorized, unauthorized, unauthorized},
	}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":3}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502;正文: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	// ⚠️ 响应体是**错误体** —— 没有 data,已生成的那张图被丢弃。
	if bytes.Contains([]byte(body), []byte(`"data"`)) {
		t.Fatalf("失败响应里不该有 data(不该返回部分成功);正文: %s", body)
	}
	var errResp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("解错误体: %v;正文: %s", err, body)
	}
	if errResp.Error.Message == "" {
		t.Fatalf("错误体里没有 message;正文: %s", body)
	}
	// ⚠️ 生图 1 次成功 + 3 次失败尝试 ⇒ 4 次尝试,每次都取号、都归还。
	if client.calls != 4 {
		t.Fatalf("生图被调 %d 次,想要 4 次(1 次成功 + 3 次失败尝试)", client.calls)
	}
	if p.calls != 4 {
		t.Fatalf("Acquire 被调 %d 次,想要 4 次", p.calls)
	}
	if len(p.released) != 4 {
		t.Fatalf("Release 被调 %d 次,想要 4 次(每次尝试都归还)", len(p.released))
	}
	// ⚠️ **每个领过的号都被归还了** —— 顺序一一对应。
	for i, id := range p.acquired {
		if i >= len(p.released) || p.released[i] != id {
			t.Fatalf("第 %d 次领的号 id=%d 没被归还(归还列表 = %v)", i, id, p.released)
		}
	}
}

// ─── T42.16 —— 整请求只有一个 created ─────────────────────────────

// TestServerReturnsSingleCreatedForAllImages 钉住「created 是整请求一个」。
func TestServerReturnsSingleCreatedForAllImages(t *testing.T) {
	client := &seqClient{results: []*imgapi.Result{
		imgResult([]byte{0x01}), imgResult([]byte{0x02}), imgResult([]byte{0x03}),
	}}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}, {ID: 3}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if n := bytes.Count([]byte(body), []byte(`"created"`)); n != 1 {
		t.Fatalf("响应体里 \"created\" 出现 %d 次,想要 1 次;正文: %s", n, body)
	}
	resp, _ := decodeImageData(t, rec.Body.Bytes())
	if resp.Created != fixedNow.Unix() {
		t.Fatalf("created = %d,想要 unix 秒 %d", resp.Created, fixedNow.Unix())
	}
	if len(resp.Data) != 3 {
		t.Fatalf("data 条数 = %d,想要 3", len(resp.Data))
	}
}

// ─── T42.7 —— 重试换号 ───────────────────────────────────────────

// TestServerRetriesFailedSubRequestWithAnotherAccount 钉住「失败后换号重试」。
//
// ⚠️ **每次重试都重新取号** —— 出错的号已经进了冷却 / 待续期 / 嫌疑 / 额度用尽,
// 状态机不会再把它交回来 ⇒「换号」是天然的。
func TestServerRetriesFailedSubRequestWithAnotherAccount(t *testing.T) {
	unauthorized := &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401, Message: "上游说凭据无效"}
	client := &seqClient{
		results: []*imgapi.Result{nil, imgResult([]byte{0x07})},
		errs:    []error{unauthorized, nil},
	}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	_, datas := decodeImageData(t, rec.Body.Bytes())
	if len(datas) != 1 {
		t.Fatalf("data 条数 = %d,想要 1", len(datas))
	}
	if client.calls != 2 {
		t.Fatalf("生图被调 %d 次,想要 2 次(首发 + 1 次重试)", client.calls)
	}
	if p.calls != 2 {
		t.Fatalf("Acquire 被调 %d 次,想要 2 次", p.calls)
	}
	if len(p.released) != 2 {
		t.Fatalf("Release 被调 %d 次,想要 2 次", len(p.released))
	}
	if len(p.acquired) != 2 || p.acquired[0] == p.acquired[1] {
		t.Fatalf("两次取到的账号 id = %v,想要两个不同的号", p.acquired)
	}
	wantTriggers := []pool.Trigger{pool.TriggerUnauthorized, pool.TriggerSuccess}
	for i, want := range wantTriggers {
		if p.triggers[i] != want {
			t.Fatalf("第 %d 次归还的 trigger = %v,想要 %v", i, p.triggers[i], want)
		}
	}
}

// ─── T42.8 —— 策略拒绝不重试 ───────────────────────────────────────

// TestServerDoesNotRetryContentPolicyRejection 钉住「策略拒绝不换号」。
//
// ⚠️ **策略拒绝是账号无罪** ⇒ 换号重试只会白烧额度,提示词本身还是会被拒。
func TestServerDoesNotRetryContentPolicyRejection(t *testing.T) {
	contentPolicy := &imgapi.Error{Kind: imgapi.ErrContentPolicy, Message: "内容政策限制"}
	client := &seqClient{errs: []error{contentPolicy}}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":1}`)
	// ⚠️ **策略拒绝 ⇒ 400**(调用方的锅),不是 502(上游坏了)。
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d,想要 400(不是 502);正文: %s", rec.Code, rec.Body.String())
	}
	resp := decodeErrorBody(t, rec)
	if resp.Error.Type != "invalid_request_error" {
		t.Fatalf("error.type = %q,想要 %q", resp.Error.Type, "invalid_request_error")
	}
	if resp.Error.Code != "content_policy_rejected" {
		t.Fatalf("error.code = %v,想要 %q", resp.Error.Code, "content_policy_rejected")
	}
	// ⚠️ **固定文案** —— 不回显上游正文(上游正文可能带提示词片段)。
	if resp.Error.Message != "请求被内容策略拒绝" {
		t.Fatalf("error.message = %q,想要 %q", resp.Error.Message, "请求被内容策略拒绝")
	}
	if client.calls != 1 {
		t.Fatalf("生图被调 %d 次,想要 1 次(策略拒绝不该重试)", client.calls)
	}
	if p.calls != 1 {
		t.Fatalf("Acquire 被调 %d 次,想要 1 次", p.calls)
	}
	if len(p.released) != 1 {
		t.Fatalf("Release 被调 %d 次,想要 1 次", len(p.released))
	}
	if len(p.triggers) != 1 || p.triggers[0] != pool.TriggerContentPolicy {
		t.Fatalf("归还的 trigger = %v,想要 %v", p.triggers, pool.TriggerContentPolicy)
	}
}

// TestServerRetriesOnQuotaExhausted —— T47.25:额度耗尽**换号重试**。
//
// ⚠️ 与策略拒绝相反 —— 别的号可能还有额度 ⇒ 重试有意义;
// 但对外仍是 429(等额度重置就能再来),不是 502。
func TestServerRetriesOnQuotaExhausted(t *testing.T) {
	quota := &imgapi.Error{Kind: imgapi.ErrQuotaExhausted, Message: "图像生成请求上限已到"}
	// ⚠️ 三次尝试都额度耗尽 ⇒ 每次都得给出同一个错误。
	client := &seqClient{errs: []error{quota, quota, quota}}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}, {ID: 3}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":1}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("状态码 = %d,想要 429(不是 502);正文: %s", rec.Code, rec.Body.String())
	}
	if client.calls != DefaultMaxAttempts {
		t.Fatalf("生图被调 %d 次,想要 %d 次(额度耗尽要换号重试)", client.calls, DefaultMaxAttempts)
	}
	if p.calls != DefaultMaxAttempts {
		t.Fatalf("Acquire 被调 %d 次,想要 %d 次(每次重试都重新取号)", p.calls, DefaultMaxAttempts)
	}
	resp := decodeErrorBody(t, rec)
	if resp.Error.Code != "upstream_quota_exhausted" {
		t.Fatalf("error.code = %v,想要 %q", resp.Error.Code, "upstream_quota_exhausted")
	}
	// ⚠️ **条数也要断言** —— 只遍历不数条数的话,归还路径整个不发生
	// (`p.triggers` 为空)时那个循环**白过**。
	if len(p.triggers) != DefaultMaxAttempts {
		t.Fatalf("归还路径被调 %d 次,想要 %d 次(每次尝试都归还一次)", len(p.triggers), DefaultMaxAttempts)
	}
	for i, tr := range p.triggers {
		if tr != pool.TriggerQuotaExhausted {
			t.Fatalf("第 %d 次归还的 trigger = %v,想要 %v", i, tr, pool.TriggerQuotaExhausted)
		}
	}
}

// ─── T42.9 —— 重试有上限 ───────────────────────────────────────────

// TestServerStopsAfterMaxAttempts 钉住「试够 DefaultMaxAttempts 就停」。
func TestServerStopsAfterMaxAttempts(t *testing.T) {
	unauthorized := &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401}
	client := &seqClient{errs: []error{unauthorized, unauthorized, unauthorized, unauthorized}}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":1}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502;正文: %s", rec.Code, rec.Body.String())
	}
	if client.calls != DefaultMaxAttempts {
		t.Fatalf("生图被调 %d 次,想要 %d 次", client.calls, DefaultMaxAttempts)
	}
	if p.calls != DefaultMaxAttempts {
		t.Fatalf("Acquire 被调 %d 次,想要 %d 次", p.calls, DefaultMaxAttempts)
	}
	if len(p.released) != DefaultMaxAttempts {
		t.Fatalf("Release 被调 %d 次,想要 %d 次(每次尝试都归还)", len(p.released), DefaultMaxAttempts)
	}
}

// ─── T42.10 —— 首发就池空 ⇒ 503 ────────────────────────────────────

// TestServerReturns503WhenPoolIsEmptyAndDoesNotRetry 钉住「首发池空 ⇒ 503」。
//
// ⚠️ **503 ≠ 502** —— 池里没号是「等一会儿再来」,上游没坏。
// 池空也**不该重试**(重试也换不出号)。
func TestServerReturns503WhenPoolIsEmptyAndDoesNotRetry(t *testing.T) {
	client := &seqClient{}
	p := &seqPool{
		accounts:    []pool.Account{{ID: 1}},
		acquireErrs: []error{pool.ErrNoAvailableAccount},
	}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":1}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d,想要 503(不是 502);正文: %s", rec.Code, rec.Body.String())
	}
	if p.calls != 1 {
		t.Fatalf("Acquire 被调 %d 次,想要 1 次(池空不该重试)", p.calls)
	}
	if len(p.released) != 0 {
		t.Fatalf("没取到号时不该归还,实际归还 %d 次", len(p.released))
	}
	if client.calls != 0 {
		t.Fatalf("没取到号时不该生图,实际生图 %d 次", client.calls)
	}
}

// ─── T42.11 —— 重试期间池空 ⇒ 保留上一次的上游失败 ─────────────────

// TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry 钉住那条不对称规则。
//
// ⚠️ **重试期间池空 ⇒ 502(保留上一次的上游失败),不是 503** ——
// 这次请求的根因是「上游失败」,池空只是让它没法再试了。
func TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry(t *testing.T) {
	unauthorized := &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401}
	client := &seqClient{errs: []error{unauthorized}}
	p := &seqPool{
		accounts:    []pool.Account{{ID: 1}},
		acquireErrs: []error{nil, pool.ErrNoAvailableAccount},
	}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":1}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502(不是 503);正文: %s", rec.Code, rec.Body.String())
	}
	if p.calls != 2 {
		t.Fatalf("Acquire 被调 %d 次,想要 2 次", p.calls)
	}
	if client.calls != 1 {
		t.Fatalf("生图被调 %d 次,想要 1 次(第二次连号都没取到)", client.calls)
	}
}

// ─── T42.13 —— 重试上限可配 ─────────────────────────────────────────

// TestServerMaxAttemptsIsConfigurable 钉住「MaxAttempts 可配」。
func TestServerMaxAttemptsIsConfigurable(t *testing.T) {
	unauthorized := &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401}
	client := &seqClient{errs: []error{unauthorized, unauthorized, unauthorized}}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}, {ID: 3}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 2)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":1}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502;正文: %s", rec.Code, rec.Body.String())
	}
	if client.calls != 2 {
		t.Fatalf("生图被调 %d 次,想要 2 次(MaxAttempts = 2)", client.calls)
	}
	if p.calls != 2 {
		t.Fatalf("Acquire 被调 %d 次,想要 2 次", p.calls)
	}
}

// ─── T42.14 —— ctx 断了就不再重试 ─────────────────────────────────

// TestServerStopsRetryingAfterContextCancel 钉住「重试前才查 ctx」。
//
// ⚠️ **客户端断了就不要再打上游** —— 每次重试都会白烧一个号的额度。
// 但**第一次尝试照打**(P4-1 的「归还用不带取消的 context」那条用例依赖这一点)。
func TestServerStopsRetryingAfterContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	unauthorized := &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401}
	client := &seqClient{
		errs: []error{unauthorized, unauthorized, unauthorized},
		onCall: func(callIndex int) {
			// ⚠️ 第一次调用之后就断连 ⇒ 重试前的 ctx 检查会停住。
			cancel()
		},
	}
	p := &seqPool{accounts: []pool.Account{{ID: 1}, {ID: 2}, {ID: 3}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`)).WithContext(ctx)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502;正文: %s", rec.Code, rec.Body.String())
	}
	if p.calls != 1 {
		t.Fatalf("Acquire 被调 %d 次,想要 1 次", p.calls)
	}
	if client.calls != 1 {
		t.Fatalf("生图被调 %d 次,想要 1 次(ctx 断了不该再打上游)", client.calls)
	}
}

// ─── T42.15 —— 重试路径上也不回显凭据 ─────────────────────────────

// TestServerNeverEchoesCredentialsWhileRetrying 钉住「重试路径也不漏凭据」。
//
// ⚠️ **可重试的错误**更危险 —— 它会被记进日志好几遍(每次尝试一行)。
func TestServerNeverEchoesCredentialsWhileRetrying(t *testing.T) {
	// ⚠️ 这三样都是**占位值**,但形状与真凭据一样(口令 / token / 邮箱)。
	const (
		secretProxy = "sup3rs3cret-proxy-pw"
		secretToken = "sk-test-token-abcdef123456"
		secretMail  = "ops@example.invalid"
	)
	secrets := []string{secretProxy, secretToken, secretMail}

	// ⚠️ 这是**普通 error**(不是 imgapi.Error)—— 真实的上游网络错就是这个样子。
	upstreamErr := errors.New("imgapi: dial tcp 10.0.0.1:8080: proxy " +
		secretProxy + "@10.0.0.1:8080 token=" + secretToken + " mailbox=" + secretMail)
	client := &seqClient{errs: []error{upstreamErr, upstreamErr, upstreamErr}}
	p := &seqPool{accounts: []pool.Account{{ID: 7, Email: secretMail}}}
	var buf bytes.Buffer
	s, err := NewServer(p, okFactory(client), ServerOptions{
		Now:    func() time.Time { return fixedNow },
		Logger: log.New(&buf, "", 0),
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}

	rec := postJSON(t, s, `{"prompt":"一只猫","n":1}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502;正文: %s", rec.Code, rec.Body.String())
	}
	// ⚠️ 日志里**确实**有那几行(不然下面的断言是空的)。
	if !strings.Contains(buf.String(), "生图失败") {
		t.Fatalf("日志里应有「生图失败」;实际: %s", buf.String())
	}
	assertNoSecrets(t, "响应体", rec.Body.String(), secrets)
	assertNoSecrets(t, "日志", buf.String(), secrets)
}

// ─── T42.17 —— n 越界 ⇒ 400,一个号都不取 ──────────────────────────

// TestServerRejectsNGreaterThanMaxWithoutAcquiring 钉住「n 越界不碰号池」。
func TestServerRejectsNGreaterThanMaxWithoutAcquiring(t *testing.T) {
	client := &seqClient{}
	p := &seqPool{accounts: []pool.Account{{ID: 1}}}
	s := newTestServerWithMaxAttempts(t, p, okFactory(client), 0)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":11}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d,想要 400;正文: %s", rec.Code, rec.Body.String())
	}
	if p.calls != 0 {
		t.Fatalf("n 越界时不该取号,实际取号 %d 次", p.calls)
	}
	if client.calls != 0 {
		t.Fatalf("n 越界时不该生图,实际生图 %d 次", client.calls)
	}
}
