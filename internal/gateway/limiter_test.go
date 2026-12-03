package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
)

// fakeClock 是可推进的假时钟。
//
// ⚠️ **不许 time.Sleep** —— 要「等一会儿」就推进它。
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

// newFakeClock 造一个停在 fixedNow 的假时钟。
func newFakeClock() *fakeClock {
	return &fakeClock{t: fixedNow}
}

// now 是时钟的读接口。
func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// advance 把假时钟往前推。
func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// testLimitCfg 造一份「只有 per-key 层会挡人」的限流配置。
//
// ⚠️ **global 给足** —— 测 per-key 行为时不能让 global 层先挡下来。
// ⚠️ **global 的速率极小** —— 一整轮测试里它几乎不补充。
func testLimitCfg(perKeyRate float64, perKeyBurst int) LimiterConfig {
	return LimiterConfig{
		PerKeyRate:  perKeyRate,
		PerKeyBurst: perKeyBurst,
		GlobalRate:  0.0001,
		GlobalBurst: 1000,
	}
}

// newLimitedServer 造一个装了限流器的网关。
func newLimitedServer(t *testing.T, p AccountPool, c ClientFactory, lim *Limiter, key RateLimitKeyFunc) *Server {
	t.Helper()
	s, err := NewServer(p, c, ServerOptions{
		Now:          func() time.Time { return fixedNow },
		Limiter:      lim,
		RateLimitKey: key,
	})
	if err != nil {
		t.Fatalf("造网关: %v", err)
	}
	return s
}

// postLimit 发一次带 X-Test-Key 头的请求(用来区分调用方)。
func postLimit(t *testing.T, s *Server, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, ImagesPath, strings.NewReader(body))
	req.Header.Set("X-Test-Key", key)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

// okClient 造一个总是成功返回一张图的客户端。
func okClient() *fakeImageClient {
	return &fakeImageClient{result: &imgapi.Result{Images: []imgapi.Image{{Data: []byte{1}}}}}
}

// T43.1 —— 桶用光就拒, 且给出等待时长。
func TestLimiterRejectsWhenBucketEmpty(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	for i := 0; i < 10; i++ {
		if ok, _ := l.Allow("a", 1); !ok {
			t.Fatalf("第 %d 次应该放行,却被拒了", i+1)
		}
	}
	ok, wait := l.Allow("a", 1)
	if ok {
		t.Fatalf("桶空了还放行")
	}
	if wait <= 0 {
		t.Fatalf("被拒时的等待时长 = %v,想要 > 0", wait)
	}
}

// T43.2 —— 时间推进就补令牌。
func TestLimiterRefillsTokensOverTime(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(testLimitCfg(1, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	for i := 0; i < 10; i++ {
		l.Allow("a", 1)
	}
	if ok, _ := l.Allow("a", 1); ok {
		t.Fatalf("桶应该已经空了")
	}
	clk.advance(time.Second)
	if ok, _ := l.Allow("a", 1); !ok {
		t.Fatalf("过了 1 秒还进不去 ⇒ 令牌没补")
	}
}

// T43.3 —— 令牌按**张数**扣, 不是按次数扣。
func TestLimiterChargesCostPerImage(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	// 10 个令牌、每次要 3 个 ⇒ 只够 3 次。
	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("a", 3); !ok {
			t.Fatalf("第 %d 次(cost=3)应该放行", i+1)
		}
	}
	if ok, _ := l.Allow("a", 3); ok {
		t.Fatalf("cost=3 的第 4 次还放行 ⇒ 令牌没按张数扣")
	}
}

// T43.4 —— global 层真的在挡: 连「自己桶是满的」新 key 也不放过。
func TestLimiterGlobalBucketBlocksFreshKey(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(LimiterConfig{
		PerKeyRate:  0.0001,
		PerKeyBurst: 10,
		GlobalRate:  0.0001,
		GlobalBurst: 10,
	}, clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	if ok, _ := l.Allow("a", 10); !ok {
		t.Fatalf("第一个调用应该放行")
	}
	// global 被抽干 ⇒ b 是新 key(自己的桶满的)也该被拒。
	if ok, _ := l.Allow("b", 1); ok {
		t.Fatalf("global 桶空了还放行 ⇒ 全局层没生效")
	}
}

// T43.5 —— 被拒**不扣令牌**。
func TestLimiterDoesNotChargeOnRejection(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(LimiterConfig{
		PerKeyRate:  0.0001,
		PerKeyBurst: 10,
		GlobalRate:  0.0001,
		GlobalBurst: 10,
	}, clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	if ok, _ := l.Allow("a", 10); !ok {
		t.Fatalf("第一个调用应该放行")
	}
	if ok, _ := l.Allow("b", 1); ok {
		t.Fatalf("应该被 global 层拒掉")
	}
	// 白盒: b 自己的桶一个令牌都不许被扣。
	kb, ok := l.buckets["b"]
	if !ok {
		t.Fatalf("b 的桶不该被回收")
	}
	if kb.tokens != 10 {
		t.Fatalf("b 的桶令牌 = %v,想要 10(被拒不该扣令牌)", kb.tokens)
	}
	if l.global.tokens != 0 {
		t.Fatalf("global 令牌 = %v,想要 0", l.global.tokens)
	}
}

// T43.6 —— 桶的个数有上界。
func TestLimiterEvictsOldestBucketWhenOverCap(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(LimiterConfig{
		PerKeyRate:  0.0001,
		PerKeyBurst: 10,
		GlobalRate:  0.0001,
		GlobalBurst: 1000,
		MaxBuckets:  2,
	}, clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	l.Allow("a", 1)
	l.Allow("b", 1)
	l.Allow("c", 1)
	if len(l.buckets) > 2 {
		t.Fatalf("桶的个数 = %d,想要 <= 2", len(l.buckets))
	}
}

// T43.7 —— 闲置超时的桶被回收。
func TestLimiterEvictsIdleBucket(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(LimiterConfig{
		PerKeyRate:  0.0001,
		PerKeyBurst: 10,
		GlobalRate:  0.0001,
		GlobalBurst: 1000,
		MaxBuckets:  2,
		IdleTTL:     time.Minute,
	}, clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	l.Allow("a", 1)
	clk.advance(2 * time.Minute)
	l.Allow("b", 1)
	l.Allow("c", 1)
	if _, ok := l.buckets["a"]; ok {
		t.Fatalf("闲置超时的桶 a 没被回收")
	}
	if len(l.buckets) > 2 {
		t.Fatalf("桶的个数 = %d,想要 <= 2", len(l.buckets))
	}
}

// T43.8 —— 桶容量 < MaxImages ⇒ 构造期就报错。
func TestLimiterRejectsBurstBelowMaxImages(t *testing.T) {
	if _, err := NewLimiter(LimiterConfig{
		PerKeyRate:  1,
		PerKeyBurst: MaxImages - 1,
		GlobalRate:  1,
		GlobalBurst: 100,
	}, nil); err == nil {
		t.Fatalf("每桶容量 < MaxImages 却造成功了")
	}
	if _, err := NewLimiter(LimiterConfig{
		PerKeyRate:  1,
		PerKeyBurst: 100,
		GlobalRate:  1,
		GlobalBurst: MaxImages - 1,
	}, nil); err == nil {
		t.Fatalf("全局容量 < MaxImages 却造成功了")
	}
}

// T43.9 —— 端到端: 超限 ⇒ 429 + OpenAI 形状的错误体。
func TestServerReturns429WhenRateLimited(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newLimitedServer(t, p, okFactory(okClient()), l, nil)

	for i := 0; i < 10; i++ {
		rec := postJSON(t, s, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 次请求状态码 = %d,想要 200;正文: %s", i+1, rec.Code, rec.Body.String())
		}
	}
	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("超限的状态码 = %d,想要 429;正文: %s", rec.Code, rec.Body.String())
	}
	var errResp ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("解错误体: %v;正文: %s", err, rec.Body.String())
	}
	if errResp.Error.Type != kindRateLimited {
		t.Fatalf("error.type = %q,想要 %q", errResp.Error.Type, kindRateLimited)
	}
	if errResp.Error.Code != codeRateLimited {
		t.Fatalf("error.code = %v,想要 %q", errResp.Error.Code, codeRateLimited)
	}
}

// T43.10 —— 端到端: 按**张数**收费, 不是按请求数。
func TestServerChargesPerImageNotPerRequest(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newLimitedServer(t, p, okFactory(okClient()), l, nil)

	// 桶里 10 个令牌, 每个请求要 3 张图 ⇒ 只够 3 个请求。
	for i := 0; i < 3; i++ {
		rec := postJSON(t, s, `{"prompt":"一只猫","n":3}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 次请求状态码 = %d,想要 200;正文: %s", i+1, rec.Code, rec.Body.String())
		}
	}
	rec := postJSON(t, s, `{"prompt":"一只猫","n":3}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("第 4 次状态码 = %d,想要 429(按请求数收的话它会过)", rec.Code)
	}
}

// T43.11 —— 没装限流器就不限流(P4-1/P4-2 的既有行为不变)。
func TestServerWithoutLimiterIsUnlimited(t *testing.T) {
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newTestServer(t, p, okFactory(okClient()))
	for i := 0; i < 50; i++ {
		rec := postJSON(t, s, `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("第 %d 次状态码 = %d,想要 200(没装限流器就不该限)", i+1, rec.Code)
		}
	}
}

// T43.12 —— 不同 key 的桶互相独立。
func TestServerRateLimitKeySeparatesCallers(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	p := &fakePool{account: pool.Account{ID: 7}}
	key := func(r *http.Request) string { return r.Header.Get("X-Test-Key") }
	s := newLimitedServer(t, p, okFactory(okClient()), l, key)

	for i := 0; i < 10; i++ {
		rec := postLimit(t, s, "a", `{"prompt":"一只猫"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("调用方 a 的第 %d 次状态码 = %d,想要 200", i+1, rec.Code)
		}
	}
	if rec := postLimit(t, s, "a", `{"prompt":"一只猫"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("调用方 a 超限的状态码 = %d,想要 429", rec.Code)
	}
	// 换调用方 ⇒ 自己的桶是满的 ⇒ 放行。
	if rec := postLimit(t, s, "b", `{"prompt":"一只猫"}`); rec.Code != http.StatusOK {
		t.Fatalf("调用方 b 的状态码 = %d,想要 200(每个调用方一个桶)", rec.Code)
	}
}

// T43.13 —— 429 响应带 Retry-After, 且是 >= 1 的整数。
func TestServerRateLimitedResponseHasRetryAfter(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newLimitedServer(t, p, okFactory(okClient()), l, nil)

	for i := 0; i < 10; i++ {
		postJSON(t, s, `{"prompt":"一只猫"}`)
	}
	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("超限的状态码 = %d,想要 429", rec.Code)
	}
	ra := rec.Header().Get("Retry-After")
	if ra == "" {
		t.Fatalf("429 响应没有 Retry-After 头")
	}
	n, err := strconv.Atoi(ra)
	if err != nil {
		t.Fatalf("Retry-After = %q,不是整数: %v", ra, err)
	}
	if n < 1 {
		t.Fatalf("Retry-After = %d,想要 >= 1", n)
	}
}

// T43.14 —— 限流规则可以热改(P5-2 的前置); 非法配置被拒。
func TestLimiterSetConfigAppliesNewLimits(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(LimiterConfig{
		PerKeyRate:  0.0001,
		PerKeyBurst: 10,
		GlobalRate:  1000,
		GlobalBurst: 1000,
	}, clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	for i := 0; i < 10; i++ {
		l.Allow("a", 1)
	}
	if ok, _ := l.Allow("a", 1); ok {
		t.Fatalf("桶应该已经空了")
	}
	// 把速率改成 10 令牌/秒。
	if err := l.SetConfig(LimiterConfig{
		PerKeyRate:  10,
		PerKeyBurst: 10,
		GlobalRate:  1000,
		GlobalBurst: 1000,
	}); err != nil {
		t.Fatalf("改配置: %v", err)
	}
	clk.advance(time.Second)
	if ok, _ := l.Allow("a", 1); !ok {
		t.Fatalf("改了速率之后还进不去 ⇒ 新速率没生效")
	}
	// 非法配置要报错。
	if err := l.SetConfig(LimiterConfig{PerKeyBurst: MaxImages - 1}); err == nil {
		t.Fatalf("非法配置(容量 < MaxImages)却收下了")
	}
}

// T43.15 —— 限流判定在**取号之前** —— 被限流的请求一个号都不领。
func TestServerRateLimitCheckHappensBeforeAcquire(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(testLimitCfg(0.0001, 10), clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	p := &fakePool{account: pool.Account{ID: 7}}
	s := newLimitedServer(t, p, okFactory(okClient()), l, nil)

	for i := 0; i < 10; i++ {
		postJSON(t, s, `{"prompt":"一只猫"}`)
	}
	before := p.acquireCalls
	rec := postJSON(t, s, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("超限的状态码 = %d,想要 429", rec.Code)
	}
	if p.acquireCalls != before {
		t.Fatalf("被限流的请求还是领了号(Acquire %d -> %d)", before, p.acquireCalls)
	}
}

// T43.16 —— **新桶不许被回收掉**: 桶数到了上界之后, 新 key 的 per-key 限流必须仍然生效。
//
// ⚠️ 这条钉的是评审发现的 C-1: 新桶建出来时 `lastUsed` 是零值 ⇒ 闲置扫描把它当成
// 「闲置了几十年」先删掉 ⇒ 这个 key 下次请求又是一个满桶 ⇒ per-key 限流被绕过。
func TestLimiterNewBucketSurvivesEviction(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(LimiterConfig{
		PerKeyRate:  0.0001,
		PerKeyBurst: 10,
		GlobalRate:  0.0001,
		GlobalBurst: 1000,
		MaxBuckets:  1,
	}, clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	if ok, _ := l.Allow("a", 1); !ok {
		t.Fatalf("a 第一次应该放行")
	}
	if ok, _ := l.Allow("b", 10); !ok {
		t.Fatalf("b 第一次应该放行")
	}
	// 白盒: b 的桶必须还在(没被当成闲置桶回收掉)。
	if _, ok := l.buckets["b"]; !ok {
		t.Fatalf("b 的桶被回收掉了 => 它的 per-key 限流会被绕过")
	}
	// 同一个 key 再来一次同样大的请求 ⇒ 必须被 per-key 层拒掉。
	if ok, _ := l.Allow("b", 10); ok {
		t.Fatalf("b 的第二次请求竟然放行了 => per-key 限流被绕过")
	}
	if len(l.buckets) > 1 {
		t.Fatalf("桶的个数 = %d,想要 <= 1", len(l.buckets))
	}
}

// T43.17 —— **`Retry-After` 要把两层都算上**, 取长的那个。
//
// ⚠️ 这条钉的是评审发现的 I-1: 两层同时不足时只按 per-key 层算等待时长 ⇒
// `Retry-After` 偏乐观(客户端按提示等完, 回来还是被拒)。
func TestLimiterRetryAfterCoversBothLayers(t *testing.T) {
	clk := newFakeClock()
	l, err := NewLimiter(LimiterConfig{
		PerKeyRate:  1.0,
		PerKeyBurst: 10,
		GlobalRate:  0.1,
		GlobalBurst: 10,
	}, clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	for i := 0; i < 10; i++ {
		if ok, _ := l.Allow("k", 1); !ok {
			t.Fatalf("第 %d 次应该放行", i+1)
		}
	}
	ok, retryAfter := l.Allow("k", 1)
	if ok {
		t.Fatalf("两层都耗尽了,应该被拒")
	}
	// global 层速率 0.1 ⇒ 补满一个令牌要 10s ⇒ `Retry-After` 至少要 10s。
	if retryAfter < 10*time.Second {
		t.Fatalf("Retry-After = %v,想要 >= 10s(global 速率 0.1)", retryAfter)
	}
}

// T52.17 —— `Unlimited` 的限流器:直接放行;SetConfig 改成有限流之后开始限流。
//
// ⚠️ **为什么要有「已装、但不限流」这个状态** —— 节点本地启动时可能没给速率
// (从前是**不装**限流器),但主控后来下发了一条 ⇒ 要能**热装上** ⇒ 必须有一个
// 「已装、但不限流」的状态 ⇒ 这就是 `Unlimited`。
//
// ⚠️ **与 nil 限流器的区别**:两者都直接放行,但 **Unlimited 的能被 SetConfig
// 改成有限流**,而 nil 的改不了(ServerOptions.Limiter 是构造时注入的)。
func TestLimiterUnlimitedAllowsThenSetConfigLimits(t *testing.T) {
	clk := newFakeClock()

	// ① **validate 必须提前放行** —— Unlimited 时桶容量填的是默认值(不会 < MaxImages),
	// 但**调用方可能传了别的 burst**(例如 `-burst=2` 不带 `-rate`)
	// ⇒ 从前不装限流器、根本不校验 ⇒ 现在装了 ⇒ 若还校验就是「以前能起,现在起不来」的回归。
	if _, err := NewLimiter(LimiterConfig{Unlimited: true, PerKeyBurst: 2}, clk.now); err != nil {
		t.Fatalf("Unlimited 的限流器不该校验桶容量: %v", err)
	}

	l, err := NewLimiter(LimiterConfig{Unlimited: true}, clk.now)
	if err != nil {
		t.Fatalf("造限流器: %v", err)
	}
	// ② **不限流 ⇒ 一直放行** —— 桶再大也不该被抽干。
	//
	// ⚠️ **假时钟不推进** ⇒ 桶一点都补不上 ⇒ 这 100 次全靠桶里的初始令牌
	// ⇒ 一旦「不限流的短路」没了,第 11 次(默认桶容量 = MaxImages)就会被拒。
	for i := 0; i < 100; i++ {
		if ok, _ := l.Allow("a", 1); !ok {
			t.Fatalf("Unlimited 的限流器第 %d 次就拒了(桶不该被抽干)", i+1)
		}
	}
	// ③ **SetConfig 改成有限流之后 ⇒ 开始限流** —— 这就是「主控下发一条规则就热装上」。
	if err := l.SetConfig(LimiterConfig{
		PerKeyRate:  0.0001,
		PerKeyBurst: 10,
		GlobalRate:  1000,
		GlobalBurst: 1000,
	}); err != nil {
		t.Fatalf("改配置: %v", err)
	}
	for i := 0; i < 10; i++ {
		if ok, _ := l.Allow("a", 1); !ok {
			t.Fatalf("有限流之后第 %d 次应该放行", i+1)
		}
	}
	if ok, _ := l.Allow("a", 1); ok {
		t.Fatalf("有限流之后桶抽干了还放行 ⇒ SetConfig 没生效")
	}
}
