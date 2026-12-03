package gateway

import (
	"bytes"
	"context"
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
	"gptrgtry/internal/token"
	"gptrgtry/internal/usage"
)

// recordingSink 是「会记账的假出口」—— 只记,不落库。
type recordingSink struct {
	mu     sync.Mutex
	events []usage.Event
	// err 是 Record 要返回的错误(用来验「落库失败不影响主流程」)。
	err error
	// ctxErr 是记账时收到的那个 context 的错误 —— 用来证明它**没有被取消**。
	ctxErr error
	// onRecord 是每次记账后的钩子;nil ⇒ 不做。
	onRecord func(e usage.Event)
}

// Record 实现 UsageSink。
func (s *recordingSink) Record(ctx context.Context, e usage.Event) error {
	s.mu.Lock()
	s.events = append(s.events, e)
	s.ctxErr = ctx.Err()
	on := s.onRecord
	err := s.err
	s.mu.Unlock()
	if on != nil {
		on(e)
	}
	return err
}

// count 返回记了几条。
func (s *recordingSink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

// all 返回记下的全部记录。
func (s *recordingSink) all() []usage.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]usage.Event(nil), s.events...)
}

// orderRecorder 是「能看见响应写没写」的 ResponseWriter。
type orderRecorder struct {
	*httptest.ResponseRecorder
	wroteHeader bool
}

// WriteHeader 记下「响应头已经写出」。
func (o *orderRecorder) WriteHeader(code int) {
	o.wroteHeader = true
	o.ResponseRecorder.WriteHeader(code)
}

// newUsageServer 造一个「带记账出口」的网关。
func newUsageServer(t *testing.T, sink UsageSink, client ImageClient) *Server {
	t.Helper()
	p := &fakePool{account: pool.Account{ID: 7}}
	s, err := NewServer(p, okFactory(client), ServerOptions{
		Now:       func() time.Time { return fixedNow },
		UsageSink: sink,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	return s
}

// TestUsageSubjectIsTokenID —— T46.10:装了鉴权器时用量归集到**令牌 id**。
func TestUsageSubjectIsTokenID(t *testing.T) {
	svc := newTokenService(t)
	tok, secret := makeToken(t, svc, "用量主体")
	sink := &recordingSink{}
	s := newAuthServer(t, svc, ServerOptions{UsageSink: sink})

	rec := postAuth(t, s, "Bearer "+secret, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	evs := sink.all()
	if len(evs) != 1 {
		t.Fatalf("记了 %d 条,想要 1 条", len(evs))
	}
	if evs[0].Subject != tok.ID {
		t.Fatalf("主体 = %q,想要 %q", evs[0].Subject, tok.ID)
	}
}

// TestUsageSubjectFallsBackToClientIP —— T46.11:没装鉴权器时用量归集到**远端 IP**。
func TestUsageSubjectFallsBackToClientIP(t *testing.T) {
	sink := &recordingSink{}
	s := newUsageServer(t, sink, &fakeImageClient{result: imgResult([]byte{1, 2, 3})})

	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`))
	req.RemoteAddr = "203.0.113.7:5555"
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
	evs := sink.all()
	if len(evs) != 1 {
		t.Fatalf("记了 %d 条,想要 1 条", len(evs))
	}
	if evs[0].Subject != "ip:203.0.113.7" {
		t.Fatalf("主体 = %q,想要 %q", evs[0].Subject, "ip:203.0.113.7")
	}
}

// TestUsageCountsImagesNotRequests —— T46.12:消耗额**按张数记**,而且一次请求只记一行。
func TestUsageCountsImagesNotRequests(t *testing.T) {
	sink := &recordingSink{}
	client := &seqClient{results: []*imgapi.Result{
		imgResult([]byte{1}), imgResult([]byte{2}), imgResult([]byte{3}),
	}}
	s := newUsageServer(t, sink, client)

	rec := postJSON(t, s, `{"prompt":"一只猫","n":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200;正文: %s", rec.Code, rec.Body.String())
	}
	evs := sink.all()
	if len(evs) != 1 {
		t.Fatalf("记了 %d 条,想要 1 条(一次请求只记一行)", len(evs))
	}
	if evs[0].Images != 3 {
		t.Fatalf("消耗额 = %d,想要 3(按张数记)", evs[0].Images)
	}
	if !evs[0].OK {
		t.Fatalf("成功的请求不该记成失败")
	}
}

// TestUsageRecordsFailure —— T46.13:失败的请求也要记(失败数是分母的一部分)。
//
// ⚠️ **T47.27**:额度耗尽现在对外是 **429**(不是 502)⇒
// `ErrorKind` 记的是**对外的 error.type**(L6)= "rate_limit_error"。
func TestUsageRecordsFailure(t *testing.T) {
	sink := &recordingSink{}
	// ⚠️ **用生产形态**(`internal/imgapi` 的 classifyText 返回的就是 `&Error{Kind: …}`)
	// —— 裸 sentinel 认不出来 ⇒ 池的 trigger 会落成 Transient ⇒ 池那一半就验不到。
	s := newUsageServer(t, sink, &fakeImageClient{err: &imgapi.Error{Kind: imgapi.ErrQuotaExhausted}})

	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("状态码 = %d,想要 429(不是 502);正文: %s", rec.Code, rec.Body.String())
	}
	evs := sink.all()
	if len(evs) != 1 {
		t.Fatalf("记了 %d 条,想要 1 条", len(evs))
	}
	if evs[0].OK {
		t.Fatalf("失败的请求不该记成成功")
	}
	if evs[0].Images != 0 {
		t.Fatalf("失败请求的消耗额 = %d,想要 0", evs[0].Images)
	}
	if evs[0].ErrorKind != "rate_limit_error" {
		t.Fatalf("错误类别 = %q,想要 %q", evs[0].ErrorKind, "rate_limit_error")
	}
}

// TestUsageIgnoresRejectedRequests —— T46.14:没生图的请求(401/400/429)一行都不记。
func TestUsageIgnoresRejectedRequests(t *testing.T) {
	t.Run("401", func(t *testing.T) {
		svc := newTokenService(t)
		sink := &recordingSink{}
		s := newAuthServer(t, svc, ServerOptions{UsageSink: sink})
		rec := postAuth(t, s, "Bearer 错的令牌", `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("状态码 = %d,想要 401", rec.Code)
		}
		if sink.count() != 0 {
			t.Fatalf("401 不该记用量,记了 %d 条", sink.count())
		}
	})

	t.Run("400", func(t *testing.T) {
		sink := &recordingSink{}
		s := newUsageServer(t, sink, &fakeImageClient{result: imgResult([]byte{1})})
		rec := postJSON(t, s, `{"prompt":""}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("状态码 = %d,想要 400", rec.Code)
		}
		if sink.count() != 0 {
			t.Fatalf("400 不该记用量,记了 %d 条", sink.count())
		}
	})

	t.Run("429", func(t *testing.T) {
		sink := &recordingSink{}
		lim, err := NewLimiter(LimiterConfig{
			PerKeyRate:  0.0001,
			PerKeyBurst: MaxImages,
			GlobalRate:  0.0001,
			GlobalBurst: MaxImages,
		}, func() time.Time { return fixedNow })
		if err != nil {
			t.Fatalf("造限流器: %v", err)
		}
		client := &seqClient{results: []*imgapi.Result{imgResult([]byte{1})}}
		p := &fakePool{account: pool.Account{ID: 7}}
		s, err := NewServer(p, okFactory(client), ServerOptions{
			Now:       func() time.Time { return fixedNow },
			Limiter:   lim,
			UsageSink: sink,
		})
		if err != nil {
			t.Fatalf("造网关: %v", err)
		}
		// 先用掉 n=MaxImages 把桶打空。
		rec := postJSON(t, s, `{"prompt":"一只猫","n":10}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("第一个请求状态码 = %d,想要 200", rec.Code)
		}
		rec = postJSON(t, s, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("第二个请求状态码 = %d,想要 429", rec.Code)
		}
		if sink.count() != 1 {
			t.Fatalf("429 不该记用量,记了 %d 条(想要 1 条来自第一个成功请求)", sink.count())
		}
	})
}

// TestUsageFailureDoesNotBreakResponse —— T46.15:落库失败**不影响**主流程,但要留日志。
func TestUsageFailureDoesNotBreakResponse(t *testing.T) {
	var buf bytes.Buffer
	logger := log.New(&buf, "", 0)
	sink := &recordingSink{err: errors.New("落库失败")}
	p := &fakePool{account: pool.Account{ID: 7}}
	client := &fakeImageClient{result: imgResult([]byte{1, 2, 3})}
	s, err := NewServer(p, okFactory(client), ServerOptions{
		Now:       func() time.Time { return fixedNow },
		Logger:    logger,
		UsageSink: sink,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200(记账失败不该影响主流程);正文: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(buf.String(), "落用量失败") {
		t.Fatalf("日志里没有「落用量失败」;日志: %s", buf.String())
	}
}

// TestUsageRecordedAfterResponseWritten —— T46.16:记账发生在**响应写出之后**。
func TestUsageRecordedAfterResponseWritten(t *testing.T) {
	rec := &orderRecorder{ResponseRecorder: httptest.NewRecorder()}
	sink := &recordingSink{}
	sink.onRecord = func(e usage.Event) {
		if !rec.wroteHeader {
			t.Errorf("记账发生在响应写出之前(顺序反了)")
		}
	}
	s := newUsageServer(t, sink, &fakeImageClient{result: imgResult([]byte{1})})

	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`))
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
	if sink.count() != 1 {
		t.Fatalf("记了 %d 条,想要 1 条", sink.count())
	}
}

// TestUsageRecordedEvenWhenClientDisconnects —— T46.17:客户端断开(ctx 被取消)也照样记。
func TestUsageRecordedEvenWhenClientDisconnects(t *testing.T) {
	sink := &recordingSink{}
	s := newUsageServer(t, sink, &fakeImageClient{result: imgResult([]byte{1})})

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(`{"prompt":"一只猫"}`)).WithContext(ctx)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
	if sink.count() != 1 {
		t.Fatalf("记了 %d 条,想要 1 条", sink.count())
	}
	if sink.ctxErr != nil {
		t.Fatalf("记账时收到的 context 已被取消(错误 = %v)⇒ 记录会被静默丢掉", sink.ctxErr)
	}
}

// newTokenStoreService 造一个「令牌存储 + 令牌服务」。
func newTokenStoreService(t *testing.T) (*token.MemoryStore, *token.Service) {
	t.Helper()
	store := token.NewMemoryStore()
	svc, err := token.NewService(store, func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("造令牌服务: %v", err)
	}
	return store, svc
}

// TestUsageQuerierResolvesSecret —— T46.18:按**明文 apikey** 查得到用量。
func TestUsageQuerierResolvesSecret(t *testing.T) {
	tokStore, svc := newTokenStoreService(t)
	tok, secret, err := svc.Create(t.Context(), "查用量")
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	usageStore := usage.NewMemoryStore()
	if err := usageStore.Record(t.Context(), usage.Event{At: fixedNow, Subject: tok.ID, Images: 2, OK: true}); err != nil {
		t.Fatalf("落用量: %v", err)
	}
	q, err := NewUsageQuerier(usageStore, tokStore)
	if err != nil {
		t.Fatalf("造查询器: %v", err)
	}
	got, err := q.SummaryBySecret(t.Context(), secret)
	if err != nil {
		t.Fatalf("按 apikey 查: %v", err)
	}
	if got.Requests != 1 || got.Images != 2 {
		t.Fatalf("摘要 = %+v,想要 {1 1 0 2}", got)
	}
}

// TestUsageQuerierFindsRevokedToken —— T46.19:**吊销**的令牌也查得到历史用量。
func TestUsageQuerierFindsRevokedToken(t *testing.T) {
	tokStore, svc := newTokenStoreService(t)
	tok, secret, err := svc.Create(t.Context(), "吊销后也要能查")
	if err != nil {
		t.Fatalf("创建令牌: %v", err)
	}
	usageStore := usage.NewMemoryStore()
	if err := usageStore.Record(t.Context(), usage.Event{At: fixedNow, Subject: tok.ID, Images: 2, OK: true}); err != nil {
		t.Fatalf("落用量: %v", err)
	}
	if err := svc.Revoke(t.Context(), tok.ID); err != nil {
		t.Fatalf("吊销令牌: %v", err)
	}
	q, err := NewUsageQuerier(usageStore, tokStore)
	if err != nil {
		t.Fatalf("造查询器: %v", err)
	}
	got, err := q.SummaryBySecret(t.Context(), secret)
	if err != nil {
		t.Fatalf("吊销的令牌也该查得到历史用量: %v", err)
	}
	if got.Images != 2 {
		t.Fatalf("消耗额 = %d,想要 2", got.Images)
	}
}

// TestUsageQuerierRejectsUnknownSecret —— T46.20:未知 / 空 apikey 报 ErrNotFound。
func TestUsageQuerierRejectsUnknownSecret(t *testing.T) {
	tokStore, _ := newTokenStoreService(t)
	q, err := NewUsageQuerier(usage.NewMemoryStore(), tokStore)
	if err != nil {
		t.Fatalf("造查询器: %v", err)
	}
	if _, err := q.SummaryBySecret(t.Context(), "没有这个密钥"); !errors.Is(err, token.ErrNotFound) {
		t.Fatalf("未知 apikey 的错误 = %v,想要 ErrNotFound", err)
	}
	if _, err := q.SummaryBySecret(t.Context(), ""); !errors.Is(err, token.ErrNotFound) {
		t.Fatalf("空 apikey 的错误 = %v,想要 ErrNotFound", err)
	}
}

// TestUsageOptional —— T46.21:没装记账出口时,行为与本卡之前完全一致。
func TestUsageOptional(t *testing.T) {
	p := &fakePool{account: pool.Account{ID: 7}}
	client := &fakeImageClient{result: imgResult([]byte{1, 2, 3})}
	s, err := NewServer(p, okFactory(client), ServerOptions{Now: func() time.Time { return fixedNow }})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("状态码 = %d,想要 200", rec.Code)
	}
	if client.calls != 1 {
		t.Fatalf("生图客户端被调了 %d 次,想要 1 次", client.calls)
	}
}
