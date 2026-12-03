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
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/httpclient/bogdanfinn"
	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/sqlite"
)

// fixedNow 是测试里固定「现在」的基准时刻。
//
// ⚠️ 所有用例都用它,**不用 time.Sleep** —— sleep 是 flaky 的根源;
// 时钟是注入的(ServerOptions.Now),不是全局换掉的。
var fixedNow = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

// fakePool 是假的账号池 —— 只记调用,不碰数据库。
//
// ⚠️ 它**不实现** pool.Store:网关只用到 Acquire / Release 两个方法(L2),
// 所以这里只有这两个。
type fakePool struct {
	// acquireCalls / releaseCalls 是被调用的次数。
	acquireCalls int
	releaseCalls int
	// acquireErr 是取号要返回的错误(比如 ErrNoAvailableAccount)。
	acquireErr error
	// releaseErr 是归还要返回的错误。
	releaseErr error
	// account 是取号要返回的账号。
	account pool.Account
	// lastTrigger / lastParams 是归还时传下去的触发与参数。
	lastTrigger pool.Trigger
	lastParams  pool.Params
	// releaseCtxErr 是归还时那个 context 的错误 —— 用来证明它**没有被取消**。
	releaseCtxErr error
}

// Acquire 实现 AccountPool。
func (f *fakePool) Acquire(ctx context.Context, candidates []int64) (pool.Lease, error) {
	f.acquireCalls++
	if f.acquireErr != nil {
		return pool.Lease{}, f.acquireErr
	}
	return pool.Lease{Account: f.account, Token: "test-lease-token", ExpiresAt: fixedNow.Add(time.Minute)}, nil
}

// Release 实现 AccountPool。
func (f *fakePool) Release(ctx context.Context, lease pool.Lease, trigger pool.Trigger, params pool.Params) (pool.Transition, error) {
	f.releaseCalls++
	f.lastTrigger = trigger
	f.lastParams = params
	f.releaseCtxErr = ctx.Err()
	if f.releaseErr != nil {
		return pool.Transition{}, f.releaseErr
	}
	return pool.Transition{Next: pool.StatusFresh}, nil
}

// fakeImageClient 是假的生图客户端 —— 不碰真上游。
type fakeImageClient struct {
	// result 是成功时返回的结果;err 非空时返回错误。
	result *imgapi.Result
	err    error
	// calls 是被调用的次数;gotOpts 是收到的参数。
	calls   int
	gotOpts imgapi.GenerateOptions
}

// Generate 实现 ImageClient。
func (c *fakeImageClient) Generate(ctx context.Context, opts imgapi.GenerateOptions) (*imgapi.Result, error) {
	c.calls++
	c.gotOpts = opts
	if c.err != nil {
		return nil, c.err
	}
	return c.result, nil
}

// newTestServer 造一个时钟固定在 fixedNow 的网关。
func newTestServer(t *testing.T, p AccountPool, c ClientFactory) *Server {
	t.Helper()
	return newTestServerWithLogger(t, p, c, nil)
}

// newTestServerWithLogger 造网关,可选带日志。
func newTestServerWithLogger(t *testing.T, p AccountPool, c ClientFactory, logger *log.Logger) *Server {
	t.Helper()
	s, err := NewServer(p, c, ServerOptions{
		Now:    func() time.Time { return fixedNow },
		Logger: logger,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	return s
}

// postJSON 发一次 POST /v1/images/generations。
func postJSON(t *testing.T, s *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(body))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

// okFactory 造一个总是返回给定客户端的工厂。
func okFactory(c ImageClient) ClientFactory {
	return func(pool.Account) (ImageClient, error) { return c, nil }
}

// ─── T2.1 —— 成功路径 ─────────────────────────────────────────────

func TestServerGeneratesImage(t *testing.T) {
	png := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	client := &fakeImageClient{result: &imgapi.Result{
		ConversationID: "test-conversation",
		Images:         []imgapi.Image{{FileID: "file_test", MIME: "image/png", Data: png}},
	}}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newTestServer(t, p, okFactory(client))

	rec := postJSON(t, s, `{"model":"gpt-image-2","prompt":"一只戴帽子的猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	var resp ImageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解响应体: %v;正文: %s", err, rec.Body.String())
	}
	if len(resp.Data) != 1 {
		t.Fatalf("data 条数 = %d,想要 1", len(resp.Data))
	}
	got, err := base64.StdEncoding.DecodeString(resp.Data[0].B64JSON)
	if err != nil {
		t.Fatalf("解 base64: %v", err)
	}
	if !bytes.Equal(got, png) {
		t.Fatalf("解回来的字节 = %v,想要 %v", got, png)
	}
	if resp.Created != fixedNow.Unix() {
		t.Fatalf("created = %d,想要 unix 秒 %d", resp.Created, fixedNow.Unix())
	}
	// ⚠️ 提示词**原文下发**(不 TrimSpace),model 换算成上游认识的 auto。
	if client.gotOpts.Prompt != "一只戴帽子的猫" {
		t.Fatalf("下发的提示词 = %q,想要原文", client.gotOpts.Prompt)
	}
	if client.gotOpts.Model != ModelAuto {
		t.Fatalf("下发的 model = %q,想要 %q", client.gotOpts.Model, ModelAuto)
	}
}

// ─── T2.2 —— 取号与归还各一次 ─────────────────────────────────────

func TestServerAcquiresAndReleasesOnce(t *testing.T) {
	client := &fakeImageClient{result: &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1, 2, 3}}}}}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newTestServer(t, p, okFactory(client))

	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
	if p.acquireCalls != 1 {
		t.Fatalf("Acquire 被调 %d 次,想要 1 次", p.acquireCalls)
	}
	if p.releaseCalls != 1 {
		t.Fatalf("Release 被调 %d 次,想要 1 次", p.releaseCalls)
	}
	if p.lastTrigger != pool.TriggerSuccess {
		t.Fatalf("归还的 trigger = %v,想要 %v", p.lastTrigger, pool.TriggerSuccess)
	}
}

// ─── T2.3 —— 路径不对 ─────────────────────────────────────────────

func TestServerUnknownPathReturns404(t *testing.T) {
	client := &fakeImageClient{}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newTestServer(t, p, okFactory(client))

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"prompt":"x"}`))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("状态码 = %d,想要 404", rec.Code)
	}
	if p.acquireCalls != 0 {
		t.Fatalf("路径不对时不该取号,实际取号 %d 次", p.acquireCalls)
	}
}

// ─── T2.4 —— 方法不对 ─────────────────────────────────────────────

func TestServerWrongMethodReturns405(t *testing.T) {
	client := &fakeImageClient{}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newTestServer(t, p, okFactory(client))

	req := httptest.NewRequest(http.MethodGet, ImagesPath, nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("状态码 = %d,想要 405", rec.Code)
	}
	if p.acquireCalls != 0 {
		t.Fatalf("方法不对时不该取号,实际取号 %d 次", p.acquireCalls)
	}
}

// ─── T2.5 —— 请求不合法 ───────────────────────────────────────────

func TestServerBadRequestReturns400WithoutAcquiring(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"不是 JSON", `{"prompt":`},
		{"空提示词", `{"prompt":""}`},
		{"纯空白提示词", `{"prompt":"   \n\t "}`},
		{"不认识的 model", `{"prompt":"x","model":"gpt-image-9"}`},
		{"n 大于 10", `{"prompt":"x","n":11}`},
		{"不支持的 response_format", `{"prompt":"x","response_format":"url"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			client := &fakeImageClient{}
			p := &fakePool{account: pool.Account{ID: 7}}
			s := newTestServer(t, p, okFactory(client))

			rec := postJSON(t, s, c.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("状态码 = %d,想要 400;正文: %s", rec.Code, rec.Body.String())
			}
			if p.acquireCalls != 0 {
				t.Fatalf("请求不合法时不该取号,实际取号 %d 次", p.acquireCalls)
			}
			if client.calls != 0 {
				t.Fatalf("请求不合法时不该生图,实际生图 %d 次", client.calls)
			}
		})
	}
}

// ─── T2.6 —— 池里没有号 ───────────────────────────────────────────

func TestServerNoAccountReturns503(t *testing.T) {
	client := &fakeImageClient{}
	p := &fakePool{
		account:    pool.Account{ID: 7},
		acquireErr: pool.ErrNoAvailableAccount,
	}
	s := newTestServer(t, p, okFactory(client))

	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("状态码 = %d,想要 503(不是 500 也不是 502)", rec.Code)
	}
	if client.calls != 0 {
		t.Fatalf("没号时不该生图,实际生图 %d 次", client.calls)
	}
	if p.releaseCalls != 0 {
		t.Fatalf("没取到号时不该归还,实际归还 %d 次", p.releaseCalls)
	}
}

// ─── T2.7 ~ T2.12 —— 上游错误的映射 ───────────────────────────────

func TestServerMapsUpstreamUnauthorized(t *testing.T) {
	p, client, rec := runUpstreamFailure(t, &imgapi.Error{
		Kind: imgapi.ErrUnauthorized, Status: 401, Message: "上游说凭据无效",
	})
	_ = p
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502", rec.Code)
	}
	if p.lastTrigger != pool.TriggerUnauthorized {
		t.Fatalf("归还的 trigger = %v,想要 %v", p.lastTrigger, pool.TriggerUnauthorized)
	}
	if client.calls != DefaultMaxAttempts {
		t.Fatalf("生图被调 %d 次,想要 %d 次(上游失败会换号重试)", client.calls, DefaultMaxAttempts)
	}
	if p.acquireCalls != DefaultMaxAttempts {
		t.Fatalf("Acquire 被调 %d 次,想要 %d 次(每次重试都重新取号)", p.acquireCalls, DefaultMaxAttempts)
	}
}

func TestServerMapsUpstreamRateLimited(t *testing.T) {
	p, client, rec := runUpstreamFailure(t, &imgapi.Error{
		Kind: imgapi.ErrRateLimited, Status: 429, RetryAfter: 30 * time.Second,
	})
	_ = client
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502", rec.Code)
	}
	if p.lastTrigger != pool.TriggerRateLimited {
		t.Fatalf("归还的 trigger = %v,想要 %v", p.lastTrigger, pool.TriggerRateLimited)
	}
}

func TestServerMapsUpstreamForbidden(t *testing.T) {
	p, client, rec := runUpstreamFailure(t, &imgapi.Error{
		Kind: imgapi.ErrForbidden, Status: 403,
	})
	_ = client
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502", rec.Code)
	}
	if p.lastTrigger != pool.TriggerForbidden {
		t.Fatalf("归还的 trigger = %v,想要 %v", p.lastTrigger, pool.TriggerForbidden)
	}
}

func TestServerMapsUpstreamQuotaExhausted(t *testing.T) {
	p, client, rec := runUpstreamFailure(t, &imgapi.Error{
		Kind: imgapi.ErrQuotaExhausted, Message: "图像生成请求上限已到",
	})
	_ = client
	// ⚠️ **额度耗尽 ⇒ 429**(不是 502)—— 等额度重置就能再来(可重试)。
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("状态码 = %d,想要 429(不是 502);正文: %s", rec.Code, rec.Body.String())
	}
	resp := decodeErrorBody(t, rec)
	if resp.Error.Type != "rate_limit_error" {
		t.Fatalf("error.type = %q,想要 %q", resp.Error.Type, "rate_limit_error")
	}
	if resp.Error.Code != "upstream_quota_exhausted" {
		t.Fatalf("error.code = %v,想要 %q", resp.Error.Code, "upstream_quota_exhausted")
	}
	// ⚠️ **固定文案** —— 不回显上游正文(上游正文可能带提示词片段)。
	if resp.Error.Message != "上游账号额度已用尽" {
		t.Fatalf("error.message = %q,想要 %q", resp.Error.Message, "上游账号额度已用尽")
	}
	if p.lastTrigger != pool.TriggerQuotaExhausted {
		t.Fatalf("归还的 trigger = %v,想要 %v", p.lastTrigger, pool.TriggerQuotaExhausted)
	}
}

func TestServerMapsUpstreamContentPolicy(t *testing.T) {
	p, client, rec := runUpstreamFailure(t, &imgapi.Error{
		Kind: imgapi.ErrContentPolicy, Message: "内容政策限制",
	})
	_ = client
	// ⚠️ **策略拒绝 ⇒ 400**(不是 502)—— 调用方的锅(提示词本身会被拒)。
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
	// ⚠️ **策略拒绝是调用方的锅** ⇒ 账号无罪 ⇒ 触发是 TriggerContentPolicy。
	if p.lastTrigger != pool.TriggerContentPolicy {
		t.Fatalf("归还的 trigger = %v,想要 %v", p.lastTrigger, pool.TriggerContentPolicy)
	}
}

// TestServerQuotaExhaustedSetsRetryAfter —— T47.21:额度耗尽带 ResetAt ⇒ 带 Retry-After。
//
// ⚠️ **重置时刻是上游给的** ⇒ 告诉调用方多久后再来;
// **头必须在写响应之前设** —— 头一旦写出去就改不了。
func TestServerQuotaExhaustedSetsRetryAfter(t *testing.T) {
	_, _, rec := runUpstreamFailure(t, &imgapi.Error{
		Kind:    imgapi.ErrQuotaExhausted,
		Message: "图像生成请求上限已到",
		ResetAt: fixedNow.Add(90 * time.Second),
	})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("状态码 = %d,想要 429;正文: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Retry-After"); got != "90" {
		t.Fatalf("Retry-After = %q,想要 %q", got, "90")
	}
}

// TestServerQuotaExhaustedWithoutResetAtHasNoRetryAfter —— T47.22:
// 额度耗尽**没有**重置时刻 ⇒ **不带** Retry-After。
//
// ⚠️ 给一个猜出来的数字比不给更坏 —— 调用方会照着那个时间再来一次,
// 又撞上同一堵墙。
func TestServerQuotaExhaustedWithoutResetAtHasNoRetryAfter(t *testing.T) {
	_, _, rec := runUpstreamFailure(t, &imgapi.Error{
		Kind:    imgapi.ErrQuotaExhausted,
		Message: "图像生成请求上限已到",
	})
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("状态码 = %d,想要 429;正文: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Retry-After"); got != "" {
		t.Fatalf("Retry-After = %q,想要空(不知道重置时刻就不给这个头)", got)
	}
}

// TestServerUpstreamFailureKeepsUpstreamMessage —— T47.23:
// 上游其它故障 ⇒ 仍带**上游的脱敏正文**(P4-1 的既有行为)。
//
// ⚠️ 只有**策略拒绝**与**额度耗尽**用固定文案;
// 上游其它故障的文案逐次不同 ⇒ 由调用点填。
func TestServerUpstreamFailureKeepsUpstreamMessage(t *testing.T) {
	const upstreamMsg = "上游说凭据无效"
	_, _, rec := runUpstreamFailure(t, &imgapi.Error{
		Status: 500, Message: upstreamMsg,
	})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502;正文: %s", rec.Code, rec.Body.String())
	}
	resp := decodeErrorBody(t, rec)
	if resp.Error.Message != upstreamMsg {
		t.Fatalf("error.message = %q,想要逐字等于上游脱敏正文 %q", resp.Error.Message, upstreamMsg)
	}
	if resp.Error.Type != "upstream_error" {
		t.Fatalf("error.type = %q,想要 %q", resp.Error.Type, "upstream_error")
	}
}

func TestServerMapsUpstreamServerError(t *testing.T) {
	p, client, rec := runUpstreamFailure(t, &imgapi.Error{Status: 500})
	_ = client
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502", rec.Code)
	}
	// ⚠️ 5xx 分不出语义 ⇒ 换号、账号无罪。
	if p.lastTrigger != pool.TriggerTransient {
		t.Fatalf("归还的 trigger = %v,想要 %v", p.lastTrigger, pool.TriggerTransient)
	}
}

// runUpstreamFailure 跑一次「上游失败」的请求,返回假池、假客户端与响应。
func runUpstreamFailure(t *testing.T, upstreamErr error) (*fakePool, *fakeImageClient, *httptest.ResponseRecorder) {
	t.Helper()
	client := &fakeImageClient{err: upstreamErr}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newTestServer(t, p, okFactory(client))
	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	return p, client, rec
}

// ─── T2.13 —— 每条路径都归还 ──────────────────────────────────────

func TestServerReleasesAccountOnEveryPath(t *testing.T) {
	cases := []struct {
		name       string
		factory    ClientFactory
		wantStatus int
		wantTrig   pool.Trigger
		// wantReleases 是这次请求该归还几次。
		//
		// ⚠️ **可重试的失败路径会重试** ⇒ 归还次数不再是 1,
		// 而是「尝试次数」(成功 1 次 / 上游失败 DefaultMaxAttempts 次)。
		wantReleases int
	}{
		{
			name: "成功",
			factory: func(pool.Account) (ImageClient, error) {
				return &fakeImageClient{result: &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1}}}}}, nil
			},
			wantStatus:   http.StatusOK,
			wantTrig:     pool.TriggerSuccess,
			wantReleases: 1,
		},
		{
			name: "上游失败",
			factory: func(pool.Account) (ImageClient, error) {
				return &fakeImageClient{err: &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401}}, nil
			},
			wantStatus:   http.StatusBadGateway,
			wantTrig:     pool.TriggerUnauthorized,
			wantReleases: DefaultMaxAttempts,
		},
		{
			name: "客户端构造失败",
			factory: func(pool.Account) (ImageClient, error) {
				return nil, errors.New("imgapi: set proxy: 构造失败")
			},
			// ⚠️ **L12:建客户端失败是「网关内部错误」⇒ 500**,不是 502 ——
			// 上游**根本没被访问**,502(「上游坏了」)是误导。
			wantStatus: http.StatusInternalServerError,
			wantTrig:   pool.TriggerTransient,
			// ⚠️ 建客户端失败**不重试**(网关侧的问题,重试只会白烧额度)⇒ 只归还一次。
			wantReleases: 1,
		},
		{
			name: "上游没给图",
			factory: func(pool.Account) (ImageClient, error) {
				return &fakeImageClient{result: &imgapi.Result{}}, nil
			},
			wantStatus:   http.StatusBadGateway,
			wantTrig:     pool.TriggerTransient,
			wantReleases: DefaultMaxAttempts,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := &fakePool{account: pool.Account{ID: 7}}
			s := newTestServer(t, p, c.factory)

			rec := postJSON(t, s, `{"prompt":"一只猫"}`)
			if rec.Code != c.wantStatus {
				t.Fatalf("状态码 = %d,想要 %d;正文: %s", rec.Code, c.wantStatus, rec.Body.String())
			}
			if p.releaseCalls != c.wantReleases {
				t.Fatalf("Release 被调 %d 次,想要 %d 次(每次尝试都归还一次,且不能一次都不归还)", p.releaseCalls, c.wantReleases)
			}
			if p.lastTrigger != c.wantTrig {
				t.Fatalf("归还的 trigger = %v,想要 %v", p.lastTrigger, c.wantTrig)
			}
		})
	}
}

// ─── T2.14 —— 不回显凭据 ──────────────────────────────────────────

func TestServerNeverEchoesCredentials(t *testing.T) {
	// ⚠️ 这三样都是**占位值**,但形状与真凭据一样(口令 / token / 邮箱)。
	const (
		secretProxy = "sup3rs3cret-proxy-pw"
		secretToken = "sk-test-token-abcdef123456"
		secretMail  = "ops@example.invalid"
	)
	secrets := []string{secretProxy, secretToken, secretMail}

	t.Run("上游错误", func(t *testing.T) {
		// ⚠️ 真实的 `imgapi.New` 代理错误就是**普通 error**(不是 imgapi.Error):
		//	"imgapi: set proxy: %w" 会把带口令的代理地址带进来 ⇒ 这里照那个形状造。
		upstreamErr := errors.New("imgapi: set proxy: dial tcp 10.0.0.1:8080: " +
			"proxy " + secretProxy + "@10.0.0.1:8080 token=" + secretToken + " mailbox=" + secretMail)
		client := &fakeImageClient{err: upstreamErr}
		p := &fakePool{account: pool.Account{ID: 7, Email: secretMail}}
		var buf bytes.Buffer
		s := newTestServerWithLogger(t, p, okFactory(client), log.New(&buf, "", 0))

		rec := postJSON(t, s, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("状态码 = %d,想要 502", rec.Code)
		}
		assertNoSecrets(t, "响应体", rec.Body.String(), secrets)
		assertNoSecrets(t, "日志", buf.String(), secrets)
	})

	t.Run("客户端构造失败", func(t *testing.T) {
		// ⚠️ 构造失败的那条错误**也是**可能带代理口令的(见上面)。
		factoryErr := errors.New("imgapi: set proxy: http://user:" + secretProxy + "@10.0.0.1:8080")
		p := &fakePool{account: pool.Account{ID: 7, Email: secretMail}}
		var buf bytes.Buffer
		s := newTestServerWithLogger(t, p, func(pool.Account) (ImageClient, error) {
			return nil, factoryErr
		}, log.New(&buf, "", 0))

		rec := postJSON(t, s, `{"prompt":"一只猫"}`)
		// ⚠️ **L12:建客户端失败 ⇒ 500**(上游根本没被访问)。
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("状态码 = %d,想要 500", rec.Code)
		}
		assertNoSecrets(t, "响应体", rec.Body.String(), secrets)
		assertNoSecrets(t, "日志", buf.String(), secrets)
	})

	t.Run("上游 imgapi.Error", func(t *testing.T) {
		// ⚠️ **internal/imgapi 对上游的**所有**失败产出的都是 *imgapi.Error**
		// (401/403/429/5xx、正文拒绝文案)⇒ 生产里这是**主路径**。
		// 这里模拟它的真实形态:上游正文里带凭据 ⇒ imgapi 侧 redactSecrets
		// 已经把它抹成 "***"(所以网关拿到的 Message 里**没有**真值)。
		const safeMessage = "上游说 token=*** 无效"
		upstreamErr := &imgapi.Error{
			Kind:    imgapi.ErrUnauthorized,
			Status:  401,
			Message: safeMessage,
		}
		client := &fakeImageClient{err: upstreamErr}
		p := &fakePool{account: pool.Account{ID: 7, Email: secretMail}}
		var buf bytes.Buffer
		s := newTestServerWithLogger(t, p, okFactory(client), log.New(&buf, "", 0))

		rec := postJSON(t, s, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("状态码 = %d,想要 502", rec.Code)
		}
		body := rec.Body.String()
		// ⚠️ 这条断言证明 **imgapi.Error 那条分支被执行了**
		// (若网关永远给固定文案,这里就不会出现这条 Message)。
		if !strings.Contains(body, safeMessage) {
			t.Fatalf("响应体应出现已脱敏的 Message %q;实际: %s", safeMessage, body)
		}
		// ⚠️ **逐字相等**:网关下发的必须**就是** `e.Message` 本身。
		//   为什么不用「不含某段文字」这种否定判据:那种判据依赖
		//   internal/imgapi 的 `Error()` 拼装形状(前缀 / 状态码修饰)——
		//   那边一改形状,否定判据就落空(上游原文进了响应体却全绿)。
		//   逐字相等只依赖一条语义:「网关下发的是 e.Message 本身」。
		var resp ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("解响应体: %v;正文: %s", err, body)
		}
		if resp.Error.Message != safeMessage {
			t.Fatalf("error.message = %q,想要逐字等于 %q(不能是上游原文)", resp.Error.Message, safeMessage)
		}
		assertNoSecrets(t, "响应体", body, secrets)
		assertNoSecrets(t, "日志", buf.String(), secrets)
	})
}

// assertNoSecrets 断言文本里没有出现任何一条秘密。
func assertNoSecrets(t *testing.T, where, text string, secrets []string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(text, s) {
			t.Fatalf("%s 里出现了凭据 %q;文本: %s", where, s, text)
		}
	}
}

// ─── T2.15 —— 真 sqlite + 真调度器的端到端 ────────────────────────

func TestServerEndToEndWithRealPool(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	// ⚠️ **库里只有占位数据** —— 邮箱是 .invalid 域,token 是占位串。
	id := insertTestAccount(t, st, "test@example.invalid", 0)

	sched, err := NewScheduler(st, pool.SchedulerOptions{
		TTL: time.Minute,
		Now: func() time.Time { return fixedNow },
	}, pool.DefaultForbiddenPolicy())
	if err != nil {
		t.Fatalf("造调度器: %v", err)
	}

	client := &fakeImageClient{result: &imgapi.Result{
		Images: []imgapi.Image{{FileID: "file_test", MIME: "image/png", Data: []byte("fake-png-bytes")}},
	}}
	s := newTestServer(t, sched, okFactory(client))

	// ---- 成功 ⇒ 账号回到 fresh ----
	rec := postJSON(t, s, `{"model":"gpt-image-2","prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	a := getAccount(t, st, id)
	if a.Status != pool.StatusFresh {
		t.Fatalf("成功后账号状态 = %s,想要 %s", a.Status, pool.StatusFresh)
	}
	if a.UsedCount != 1 {
		t.Fatalf("成功后账号的 used_count = %d,想要 1(证明确实被领用过)", a.UsedCount)
	}

	// ---- 上游 401 ⇒ 账号落 need_refresh ----
	client.result = nil
	client.err = &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401, Message: "上游说凭据无效"}
	rec = postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502", rec.Code)
	}
	a = getAccount(t, st, id)
	if a.Status != pool.StatusNeedRefresh {
		t.Fatalf("401 后账号状态 = %s,想要 %s", a.Status, pool.StatusNeedRefresh)
	}

	// ---- 策略拒绝 ⇒ 账号无罪,回 fresh ----
	id2 := insertTestAccount(t, st, "test2@example.invalid", 0)
	client.err = &imgapi.Error{Kind: imgapi.ErrContentPolicy, Message: "内容政策限制"}
	rec = postJSON(t, s, `{"prompt":"一只猫"}`)
	// ⚠️ **策略拒绝 ⇒ 400**(调用方的锅),不是 502(上游坏了)。
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("状态码 = %d,想要 400(不是 502);正文: %s", rec.Code, rec.Body.String())
	}
	a2 := getAccount(t, st, id2)
	if a2.Status != pool.StatusFresh {
		t.Fatalf("策略拒绝后账号状态 = %s,想要 %s(账号无罪)", a2.Status, pool.StatusFresh)
	}
	if a2.UsedCount != 1 {
		t.Fatalf("策略拒绝后账号的 used_count = %d,想要 1(证明确实被领用过)", a2.UsedCount)
	}
	_ = ctx
}

// ─── T2.16 —— 接线点 ──────────────────────────────────────────────

func TestNewSchedulerBoundsMaxCandidates(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	id := insertTestAccount(t, st, "test@example.invalid", 0)
	src := &recordingCandidateSource{ids: []int64{id}}

	// ⚠️ **故意用一份非默认的策略**(阈值 2、窗口 7 分钟):
	//	行为若随策略变 ⇒ 阈值与窗口**确实**来自 pool.ForbiddenPolicy,
	//	而不是网关自己抄了一份字面量(P4-1 卡片「坑」第 1 条)。
	policy := pool.ForbiddenPolicy{Threshold: 2, Window: 7 * time.Minute}

	sched, err := NewScheduler(st, pool.SchedulerOptions{
		TTL:           time.Minute,
		MaxCandidates: 0, // ⚠️ 0 的含义是「不限」⇒ 网关必须把它变成有界值。
		Candidates:    src,
		Now:           func() time.Time { return fixedNow },
	}, policy)
	if err != nil {
		t.Fatalf("造调度器: %v", err)
	}
	if DefaultMaxCandidates <= 0 {
		t.Fatalf("DefaultMaxCandidates = %d,必须有界", DefaultMaxCandidates)
	}

	lease, err := sched.Acquire(ctx, nil)
	if err != nil {
		t.Fatalf("取号: %v", err)
	}
	if len(src.limits) == 0 {
		t.Fatal("候选源一次都没被调用")
	}
	for _, got := range src.limits {
		if got != DefaultMaxCandidates {
			t.Fatalf("候选预算 = %d,想要 %d(MaxCandidates <= 0 必须被落成有界值)", got, DefaultMaxCandidates)
		}
	}
	if _, err := sched.Release(ctx, lease, pool.TriggerSuccess, pool.Params{Now: fixedNow}); err != nil {
		t.Fatalf("归还: %v", err)
	}

	// ---- 阈值来自策略:再来一次 403 就到阈值 ⇒ 封禁 ----
	// ⚠️ 这条走**默认候选路径**(不装候选源),所以要另造一个调度器。
	sched2, err := NewScheduler(st, pool.SchedulerOptions{
		TTL: time.Minute,
		Now: func() time.Time { return fixedNow },
	}, policy)
	if err != nil {
		t.Fatalf("造调度器: %v", err)
	}
	bannedID := insertTestAccount(t, st, "banned@example.invalid", 1)
	l2, err := sched2.Acquire(ctx, []int64{bannedID})
	if err != nil {
		t.Fatalf("取号: %v", err)
	}
	if _, err := sched2.Release(ctx, l2, pool.TriggerForbidden, pool.Params{Now: fixedNow}); err != nil {
		t.Fatalf("归还: %v", err)
	}
	a := getAccount(t, st, bannedID)
	if a.Status != pool.StatusBanned {
		t.Fatalf("403 之后账号状态 = %s,想要 %s(阈值应来自策略的 %d)", a.Status, pool.StatusBanned, policy.Threshold)
	}

	// ---- 嫌疑窗口也来自策略 ----
	suspectID := insertTestAccount(t, st, "suspect@example.invalid", 0)
	l3, err := sched2.Acquire(ctx, []int64{suspectID})
	if err != nil {
		t.Fatalf("取号: %v", err)
	}
	if _, err := sched2.Release(ctx, l3, pool.TriggerForbidden, pool.Params{Now: fixedNow}); err != nil {
		t.Fatalf("归还: %v", err)
	}
	a = getAccount(t, st, suspectID)
	if a.Status != pool.StatusSuspect {
		t.Fatalf("403 之后账号状态 = %s,想要 %s", a.Status, pool.StatusSuspect)
	}
	if want := fixedNow.Add(policy.Window); !a.StatusUntil.Equal(want) {
		t.Fatalf("嫌疑窗口到期 = %s,想要 %s(窗口应来自策略)", a.StatusUntil, want)
	}
}

// recordingCandidateSource 记下调度器给的候选预算。
//
// ⚠️ 调度器把 maxCandidates 原样传给候选源 ⇒ 这是**唯一**能观测到
// 「候选预算有没有被落成有界值」的地方(调度器自己的字段是未导出的)。
type recordingCandidateSource struct {
	mu     sync.Mutex
	limits []int
	ids    []int64
}

// Candidates 实现 pool.CandidateSource。
func (s *recordingCandidateSource) Candidates(ctx context.Context, st pool.Store, restrict []int64, max int) ([]int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.limits = append(s.limits, max)
	return s.ids, nil
}

// ─── 额外的两条(T2 表之外)────────────────────────────────────────

// TestServerReleasesWithUncancelledContext 钉住「归还用不带取消的 context」。
//
// ⚠️ 客户端断连不该让号一直挂在 in_use(要等租约到期才回收)⇒
// 归还那一步必须用 context.WithoutCancel。
func TestServerReleasesWithUncancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // ⚠️ 模拟「客户端已经断连」。

	client := &fakeImageClient{result: &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1}}}}}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newTestServer(t, p, okFactory(client))

	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`)).WithContext(ctx)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
	if p.releaseCalls != 1 {
		t.Fatalf("Release 被调 %d 次,想要 1 次", p.releaseCalls)
	}
	if p.releaseCtxErr != nil {
		t.Fatalf("归还用的 context 被取消了: %v(客户端断连不该让号挂在 in_use)", p.releaseCtxErr)
	}
}

// TestNewImgapiClientReusesPoolMapping 钉住「账号 → 客户端的映射只有一份」。
//
// ⚠️ 生产接线走 internal/pool/imgquota.NewClient(唯一映射)⇒
// 网关自己那份只做类型适配,不该另抄一遍身份装配规则。
func TestNewImgapiClientReusesPoolMapping(t *testing.T) {
	// ⚠️ 模板 id=1 是 browserfp 模板库里的第一条(只读资产,不是凭据)。
	acc := pool.Account{
		ID:            7,
		AccessToken:   "test-access-token",
		DeviceID:      "test-device-id",
		FingerprintID: 1,
	}
	c, err := NewImgapiClient(acc)
	if err != nil {
		t.Fatalf("造客户端: %v", err)
	}
	if c == nil {
		t.Fatal("客户端是 nil")
	}
	// ⚠️ 模板 id 不存在时必须**报错**,绝不悄悄回落成随机模板。
	if _, err := NewImgapiClient(pool.Account{
		ID:            8,
		AccessToken:   "test-access-token",
		DeviceID:      "test-device-id",
		FingerprintID: 999999,
	}); err == nil {
		t.Fatal("模板不存在时应该报错")
	}
}

// ─── T2.17 —— 账号的代理真的到了客户端 ─────────────────────────────

// TestNewImgapiClientCarriesAccountProxy 钉住「账号自己的代理」没被丢掉。
//
// ⚠️ 将来谁把这段「适配」改成「自己拼一份映射」,代理会**静默丢掉**、
// 每个号从同一个 IP 出去 —— 而没有一条用例会红。
//
// ⚠️ 手法:给账号一个**非法**的代理 ⇒ 建客户端必然失败;
// 若错误里出现的是**代理**相关的字样 ⇒ 代理**确实被带进去了**;
// 再把 ProxyURL 清空 ⇒ 同一个账号建客户端**不再报错** ⇒ 反证代理是被丢掉才正常。
func TestNewImgapiClientCarriesAccountProxy(t *testing.T) {
	// ⚠️ "%zz" 是非法的百分号转义 ⇒ url.Parse 失败 ⇒ redactProxy 只能返回 "***"
	// (口令压根不会被拼进错误文本)。
	const badProxy = "http://user:placeholder-pw@%zz"

	acc := pool.Account{
		ID:            7,
		AccessToken:   "test-access-token",
		DeviceID:      "test-device-id",
		FingerprintID: 1,
		ProxyURL:      badProxy,
	}
	_, err := NewImgapiClient(acc)
	if err == nil {
		t.Fatal("非法代理应该让建客户端失败")
	}
	// ⚠️ 错误必须与**代理**有关 —— 否则说明代理根本没被带进去。
	if !strings.Contains(err.Error(), "proxy") {
		t.Fatalf("错误应与代理有关,实际: %v", err)
	}
	// ⚠️ 口令不许出现在错误文本里(redactProxy 抹成 "***")。
	if strings.Contains(err.Error(), "placeholder-pw") {
		t.Fatalf("错误文本里不该有代理口令,实际: %v", err)
	}
	// ⚠️ 反证:代理清空后**同一个账号**建客户端不再报错 ⇒ 上面的报错确实是代理带来的。
	acc.ProxyURL = ""
	if _, err := NewImgapiClient(acc); err != nil {
		t.Fatalf("清空代理后不该报错,实际: %v", err)
	}

	// ⚠️ **直读**:用**有效**代理建客户端,再把「**生效的**代理」从真客户端里读出来,
	//   断言它**逐字等于**账号的 ProxyURL(含 user:password)。
	//   前面那条只能抓住「代理被**丢掉**」;这一条才抓得住「代理被**篡改/裁剪**」
	//   (例如有人以为凭据不该往下游传,把 user:password 剥掉)。
	const goodProxy = "http://user:placeholder-pw@127.0.0.1:18080"
	acc.ProxyURL = goodProxy
	c, err := NewImgapiClient(acc)
	if err != nil {
		t.Fatalf("造客户端: %v", err)
	}
	ic, ok := c.(*imgapi.Client)
	if !ok {
		t.Fatalf("客户端类型 = %T,想要 *imgapi.Client", c)
	}
	tc, ok := ic.HTTP.(*bogdanfinn.TlsClient)
	if !ok {
		t.Fatalf("HTTP 客户端类型 = %T,想要 *bogdanfinn.TlsClient", ic.HTTP)
	}
	if got := tc.GetProxy(); got != goodProxy {
		t.Fatalf("生效的代理 = %q,想要逐字等于 %q", got, goodProxy)
	}
}

// ─── T2.18 —— (nil, nil) 的结果不许 panic ───────────────────────────

// TestServerHandlesNilResultWithoutPanic 钉住「res == nil 守卫」。
//
// ⚠️ `ImageClient` 是接口 ⇒ 实现**可能**返回 `(nil, nil)`;
// 没有守卫时 `len(res.Images)` 会 panic ⇒ net/http 会吞掉这个 panic
// 并**掐断连接**(客户端拿不到任何 HTTP 响应,而不是干净的 502)。
func TestServerHandlesNilResultWithoutPanic(t *testing.T) {
	// ⚠️ **先把 panic 变成一条干净的断言失败** ——
	// 否则 panic 会冒出去,把**整个测试二进制**带崩(所有用例的结果都没了)。
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("handler panic: %v", r)
		}
	}()

	// ⚠️ result 与 err 都是 nil ⇒ Generate 返回 (nil, nil)。
	client := &fakeImageClient{}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newTestServer(t, p, okFactory(client))

	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("状态码 = %d,想要 502(不是 panic、不是 200)", rec.Code)
	}
	var resp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("解响应体: %v;正文: %s", err, rec.Body.String())
	}
	if resp.Error.Message != "上游没有返回图片" {
		t.Fatalf("error.message = %q,想要固定文案 %q", resp.Error.Message, "上游没有返回图片")
	}
	if p.releaseCalls != DefaultMaxAttempts {
		t.Fatalf("Release 被调 %d 次,想要 %d 次(上游没给图是可重试的瞬时失败)", p.releaseCalls, DefaultMaxAttempts)
	}
}

// ─── T2.19 —— failureSummary 的输出 ────────────────────────────────

// TestFailureSummaryCarriesCategoryAndStatus 钉住「日志里的分类 + 状态码」。
//
// ⚠️ 状态码是 L21 明确要求的:运营侧要能分出「401」和「5xx(Kind == nil)」。
// 少了状态码,`unknown`(不是 imgapi.Error)与 `unknown/500`(5xx)就分不开了。
func TestFailureSummaryCarriesCategoryAndStatus(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"401", &imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401}, "unauthorized/401"},
		{"429", &imgapi.Error{Kind: imgapi.ErrRateLimited, Status: 429}, "rate_limited/429"},
		{"403", &imgapi.Error{Kind: imgapi.ErrForbidden, Status: 403}, "forbidden/403"},
		{"额度用尽", &imgapi.Error{Kind: imgapi.ErrQuotaExhausted, Status: 429}, "quota_exhausted/429"},
		{"策略拒绝", &imgapi.Error{Kind: imgapi.ErrContentPolicy, Status: 400}, "content_policy/400"},
		{"5xx 且 Kind == nil", &imgapi.Error{Status: 500}, "unknown/500"},
		{"Status <= 0 ⇒ 只给分类", &imgapi.Error{Kind: imgapi.ErrUnauthorized}, "unauthorized"},
		{"不是 imgapi.Error", errors.New("网络错"), "unknown"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := failureSummary(c.err); got != c.want {
				t.Fatalf("failureSummary = %q,想要 %q", got, c.want)
			}
		})
	}
}

// ─── T2.20 —— 三条日志:既存在,又不回显秘密 ─────────────────────────

// TestServerLogsEveryFailurePathWithoutSecrets 钉住三条失败路径的日志。
//
// ⚠️ 两条要求同时成立:
//
//	①**存在**:日志里得有那三行(不然运营侧失聪,而且重构时会被悄悄删掉);
//	②**安全**:日志里**不许**出现原始错误文本 —— 池/sqlite 的错误文本是否带凭据
//	  **本卡判不了** ⇒ 无法证伪就不放行(L21 是安全底线)。
func TestServerLogsEveryFailurePathWithoutSecrets(t *testing.T) {
	// ⚠️ 三条**各自不同**的占位秘密 ⇒ 能逐条定位是哪条日志漏了。
	const (
		secretAcquire = "sup3rs3cret-acquire-pw"
		secretRelease = "sup3rs3cret-release-pw"
		secretFactory = "sup3rs3cret-factory-pw"
	)

	t.Run("取号失败", func(t *testing.T) {
		p := &fakePool{
			account:    pool.Account{ID: 7},
			acquireErr: errors.New("池的原始错误 token=" + secretAcquire),
		}
		var buf bytes.Buffer
		s := newTestServerWithLogger(t, p, okFactory(&fakeImageClient{}), log.New(&buf, "", 0))

		rec := postJSON(t, s, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("状态码 = %d,想要 500", rec.Code)
		}
		logText := buf.String()
		if !strings.Contains(logText, "取号失败") {
			t.Fatalf("日志里应有「取号失败」;实际: %s", logText)
		}
		if strings.Contains(logText, secretAcquire) {
			t.Fatalf("日志里不该有池的原始错误文本;实际: %s", logText)
		}
		if strings.Contains(rec.Body.String(), secretAcquire) {
			t.Fatalf("响应体里不该有秘密;实际: %s", rec.Body.String())
		}
	})

	t.Run("归还账号失败", func(t *testing.T) {
		p := &fakePool{
			account:    pool.Account{ID: 7},
			releaseErr: errors.New("池的原始错误 token=" + secretRelease),
		}
		var buf bytes.Buffer
		s := newTestServerWithLogger(t, p, okFactory(&fakeImageClient{
			result: &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1}}}},
		}), log.New(&buf, "", 0))

		rec := postJSON(t, s, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("状态码 = %d,想要 200(生图本身成功)", rec.Code)
		}
		logText := buf.String()
		if !strings.Contains(logText, "归还账号失败") {
			t.Fatalf("日志里应有「归还账号失败」;实际: %s", logText)
		}
		if strings.Contains(logText, secretRelease) {
			t.Fatalf("日志里不该有池的原始错误文本;实际: %s", logText)
		}
		if strings.Contains(rec.Body.String(), secretRelease) {
			t.Fatalf("响应体里不该有秘密;实际: %s", rec.Body.String())
		}
	})

	t.Run("客户端构造失败", func(t *testing.T) {
		p := &fakePool{account: pool.Account{ID: 7}}
		var buf bytes.Buffer
		s := newTestServerWithLogger(t, p, func(pool.Account) (ImageClient, error) {
			return nil, errors.New("imgapi: set proxy: http://user:" + secretFactory + "@10.0.0.1:8080")
		}, log.New(&buf, "", 0))

		rec := postJSON(t, s, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("状态码 = %d,想要 500", rec.Code)
		}
		logText := buf.String()
		if !strings.Contains(logText, "生图客户端构造失败") {
			t.Fatalf("日志里应有「生图客户端构造失败」;实际: %s", logText)
		}
		if strings.Contains(logText, secretFactory) {
			t.Fatalf("日志里不该有原始错误文本;实际: %s", logText)
		}
		if strings.Contains(rec.Body.String(), secretFactory) {
			t.Fatalf("响应体里不该有秘密;实际: %s", rec.Body.String())
		}
	})
}

// ─── 测试用的真库辅助 ─────────────────────────────────────────────

// openTestStore 开一个临时 sqlite 库(占位数据,离线)。
func openTestStore(t *testing.T) *sqlite.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "p41-task2.db")
	// ⚠️ 参数要和 sqlite.DefaultDSN 一致(尤其 _txlock=immediate)。
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	st, err := sqlite.Open(dsn, sqlite.WithClock(func() time.Time { return fixedNow }))
	if err != nil {
		t.Fatalf("打开 sqlite 库: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// insertTestAccount 插一个占位账号,返回它的 id。
func insertTestAccount(t *testing.T, st *sqlite.Store, email string, forbidden int) int64 {
	t.Helper()
	id, err := st.InsertAccount(context.Background(), pool.Account{
		Email:          email,
		AccessToken:    "test-access-token",
		RefreshToken:   "test-refresh-token",
		Status:         pool.StatusFresh,
		FingerprintID:  1,
		DeviceID:       "test-device-id-" + email,
		ForbiddenCount: forbidden,
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
	return id
}

// getAccount 读一个账号(领域模型)。
func getAccount(t *testing.T, st *sqlite.Store, id int64) pool.Account {
	t.Helper()
	a, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("读账号 id=%d: %v", id, err)
	}
	return a
}
