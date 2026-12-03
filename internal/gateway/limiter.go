package gateway

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// 限流器的默认参数(拍板值)。
//
// ⚠️ **这些是保守占位值,不是测出来的最优值** —— 真值取决于池子规模与上游额度,
// P5-2 配置下发时可以随时改(SetConfig)。
const (
	// DefaultPerKeyRate 是每个调用方每秒能拿到的令牌数(1 个令牌 = 1 张图)。
	DefaultPerKeyRate = 1.0
	// DefaultPerKeyBurst 是每个调用方的桶容量(允许的突发张数)。
	//
	// ⚠️ **必须 >= MaxImages** —— 否则 n=MaxImages 的请求永远进不来(L6)。
	DefaultPerKeyBurst = MaxImages
	// DefaultGlobalRate 是全网关每秒能拿到的令牌数。
	DefaultGlobalRate = 5.0
	// DefaultGlobalBurst 是全网关的桶容量。
	DefaultGlobalBurst = 50
	// DefaultMaxBuckets 是最多保留多少个「调用方」的桶。
	DefaultMaxBuckets = 4096
	// DefaultIdleTTL 是桶多久没被用到就回收。
	DefaultIdleTTL = 10 * time.Minute
)

// maxRetryAfterSeconds 是 Retry-After 的上限(秒)。
//
// ⚠️ **给个上界** —— 免得算出个几十年的等待时间写进响应头。
const maxRetryAfterSeconds = 3600

// 限流拒绝时对外的错误类别与机器可读码。
//
// ⚠️ **取 OpenAI 的形状** —— OpenAI 的 429 就是 type=rate_limit_error / code=rate_limit_exceeded。
const (
	// kindRateLimited 是「请求太频繁」。
	kindRateLimited = "rate_limit_error"
	// codeRateLimited 是限流拒绝的机器可读码。
	codeRateLimited = "rate_limit_exceeded"
)

// LimiterConfig 是限流器的配置。
//
// ⚠️ **零值即可用** —— 零值字段会被填成上面的默认值。
type LimiterConfig struct {
	// PerKeyRate 是每个调用方每秒能拿到的令牌数。
	PerKeyRate float64
	// PerKeyBurst 是每个调用方的桶容量。
	PerKeyBurst int
	// GlobalRate 是全网关每秒能拿到的令牌数。
	GlobalRate float64
	// GlobalBurst 是全网关的桶容量。
	GlobalBurst int
	// MaxBuckets 是最多保留多少个「调用方」的桶。
	MaxBuckets int
	// IdleTTL 是桶多久没被用到就回收。
	IdleTTL time.Duration
	// Unlimited 表示「不限流」—— 桶全都不限。
	//
	// ⚠️ **用来支持「主控下发限流规则」** —— 节点本地启动时可能没给速率
	// (那时**不装**限流器),但主控后来下发了一条 ⇒ 要能热装上
	// ⇒ 必须有一个「已装、但不限流」的状态。
	//
	// ⚠️ **与 nil 限流器的行为完全一致**(都直接放行),区别在于:
	// **Unlimited 的可以被 SetConfig 改成有限流**,而 nil 的改不了
	// (ServerOptions.Limiter 是构造时注入的)。
	Unlimited bool
}

// RateLimitKeyFunc 决定「这个请求算在哪个桶上」。
//
// ⚠️ **P4-5 会把它换成「按 token id 分桶」** —— 本卡只管拿到一个稳定的 key。
type RateLimitKeyFunc func(r *http.Request) string

// bucket 是一个令牌桶。
type bucket struct {
	// tokens 是当前还剩多少令牌。
	tokens float64
	// last 是上次补充令牌的时刻。
	last time.Time
	// lastUsed 是上次被用到的时刻 —— 用来回收闲置的桶。
	lastUsed time.Time
}

// Limiter 是按 key 分桶的令牌桶限流器。
//
// ⚠️ **零值不可用** —— 用 NewLimiter 造。
type Limiter struct {
	// mu 保护下面所有字段。
	//
	// ⚠️ **一把大锁就够** —— 网关真正的瓶颈是上游生图(秒级),限流判定是微秒级的。
	mu sync.Mutex
	// cfg 是当前配置(SetConfig 可改)。
	cfg LimiterConfig
	// now 是时钟;nil ⇒ time.Now。测试注入假时钟。
	now func() time.Time
	// buckets 是各调用方的桶 —— key ⇒ 桶。
	buckets map[string]*bucket
	// global 是全网关的桶 —— 它**不在** buckets 里(不许被回收)。
	global *bucket
}

// NewLimiter 造限流器。
//
// ⚠️ now 为 nil ⇒ time.Now(测试要注入假时钟,不许 time.Sleep)。
func NewLimiter(cfg LimiterConfig, now func() time.Time) (*Limiter, error) {
	if now == nil {
		now = time.Now
	}
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	return &Limiter{
		cfg:     cfg,
		now:     now,
		buckets: make(map[string]*bucket),
		global:  &bucket{tokens: float64(cfg.GlobalBurst), last: now()},
	}, nil
}

// withDefaults 把零值字段填成默认值。
func (c LimiterConfig) withDefaults() LimiterConfig {
	if c.PerKeyRate <= 0 {
		c.PerKeyRate = DefaultPerKeyRate
	}
	if c.PerKeyBurst <= 0 {
		c.PerKeyBurst = DefaultPerKeyBurst
	}
	if c.GlobalRate <= 0 {
		c.GlobalRate = DefaultGlobalRate
	}
	if c.GlobalBurst <= 0 {
		c.GlobalBurst = DefaultGlobalBurst
	}
	if c.MaxBuckets <= 0 {
		c.MaxBuckets = DefaultMaxBuckets
	}
	if c.IdleTTL <= 0 {
		c.IdleTTL = DefaultIdleTTL
	}
	return c
}

// validate 检查配置是否**能用**。
//
// ⚠️ **桶容量必须 >= MaxImages** —— 否则 n=MaxImages 的请求永远进不来(成本 > 容量)。
func (c LimiterConfig) validate() error {
	// ⚠️ **不限流就没什么可校验的** —— 而且必须提前放行:
	// 不限流时桶容量填的是默认值,不会 < MaxImages;但**调用方可能传了别的 burst**
	// (例如 `-burst=2` 不带 `-rate`)⇒ 以前不装限流器、根本不校验,
	// 现在装了 ⇒ 若还校验就会把「以前能起」变成「起不来」⇒ **回归**。
	if c.Unlimited {
		return nil
	}
	if c.PerKeyBurst < MaxImages {
		return fmt.Errorf("限流: 每桶容量 %d < MaxImages(%d) => n=%d 的请求永远进不来", c.PerKeyBurst, MaxImages, MaxImages)
	}
	if c.GlobalBurst < MaxImages {
		return fmt.Errorf("限流: 全局容量 %d < MaxImages(%d) => n=%d 的请求永远进不来", c.GlobalBurst, MaxImages, MaxImages)
	}
	return nil
}

// Allow 判断「key 这个调用方能不能花掉 cost 个令牌」。
//
// ⚠️ **两层都放行才放行**(per-key AND global);**拒绝时不扣任何令牌**(L8)。
// ⚠️ cost 是**张数** —— n=3 的请求要 3 个令牌(L3)。
//
// 返回的第二个值是建议的等待时长(拒绝时才有意义),用来填 Retry-After。
func (l *Limiter) Allow(key string, cost int) (bool, time.Duration) {
	if l == nil {
		// ⚠️ **没装限流器就等于不限流** —— 这是 P4-1/P4-2 既有行为的兼容(L11)。
		return true, 0
	}
	if cost <= 0 {
		cost = 1
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	// ⚠️ **不限流直接放行** —— 与 l == nil 的行为一致(见上面的 nil 检查)。
	if l.cfg.Unlimited {
		return true, 0
	}

	now := l.now()
	l.refill(l.global, now, l.cfg.GlobalRate, float64(l.cfg.GlobalBurst))

	kb, ok := l.buckets[key]
	if !ok {
		kb = &bucket{tokens: float64(l.cfg.PerKeyBurst), last: now}
		l.buckets[key] = kb
		// ⚠️ **protect = key** —— 正在服务的新桶绝不能被回收:
		// 回收掉 ⇒ 这个 key 的下一次请求又是一个满桶 ⇒ **per-key 限流被绕过**。
		l.evictIfNeeded(now, key)
	}
	l.refill(kb, now, l.cfg.PerKeyRate, float64(l.cfg.PerKeyBurst))
	kb.lastUsed = now

	// ⚠️ **先看够不够,够才扣**(L8)—— 拒绝不扣令牌。
	//
	// ⚠️ **两层都算等待时长, 取长的那个** —— 只算一层会让 `Retry-After` 偏乐观
	// (客户端按提示等完, 回来还是被拒)。
	if kb.tokens < float64(cost) || l.global.tokens < float64(cost) {
		waitDur := waitFor(kb, cost, l.cfg.PerKeyRate)
		if l.global.tokens < float64(cost) {
			if globalWait := waitFor(l.global, cost, l.cfg.GlobalRate); globalWait > waitDur {
				waitDur = globalWait
			}
		}
		return false, waitDur
	}
	kb.tokens -= float64(cost)
	l.global.tokens -= float64(cost)
	return true, 0
}

// refill 按流逝的时间给桶补令牌。
func (l *Limiter) refill(b *bucket, now time.Time, rate, burst float64) {
	elapsed := now.Sub(b.last).Seconds()
	// ⚠️ **elapsed <= 0 不补** —— 时钟回拨(或者测试里的假时钟没推进)不该让桶变满。
	if elapsed <= 0 {
		return
	}
	b.tokens = min(burst, b.tokens+elapsed*rate)
	b.last = now
}

// waitFor 算「这个桶还要等多久才有 cost 个令牌」。
func waitFor(b *bucket, cost int, rate float64) time.Duration {
	deficit := float64(cost) - b.tokens
	if deficit <= 0 {
		return 0
	}
	// ⚠️ rate > 0 由 validate 保证 ⇒ 这里不会除零。
	secs := deficit / rate
	if secs > maxRetryAfterSeconds {
		secs = maxRetryAfterSeconds
	}
	return time.Duration(secs * float64(time.Second))
}

// evictIfNeeded 在桶太多的时候回收 —— **不许让恶意方拿一堆假 IP 把内存吃光**。
// evictIfNeeded 回收桶, 保证桶的个数不超过上界。
//
// ⚠️ **protect 是「正在服务」的那个 key**(通常就是刚建出来的新桶) —— 它绝不能被回收:
// 回收掉 ⇒ 这个 key 的下一次请求又是一个满桶 ⇒ **per-key 限流被绕过**。
// ⚠️ 新桶刚建出来时 `lastUsed` 还是零值 ⇒ 闲置扫描会把它当成「闲置了几十年」删掉;
// 所以**两处扫描都必须跳过 protect**。
func (l *Limiter) evictIfNeeded(now time.Time, protect string) {
	if len(l.buckets) <= l.cfg.MaxBuckets {
		return
	}
	// 先扫闲置超时的。
	for k, b := range l.buckets {
		if k == protect {
			continue
		}
		if now.Sub(b.lastUsed) >= l.cfg.IdleTTL {
			delete(l.buckets, k)
		}
	}
	if len(l.buckets) <= l.cfg.MaxBuckets {
		return
	}
	// 还超 ⇒ 回收最老的那一个。
	var oldestKey string
	var oldest time.Time
	found := false
	for k, b := range l.buckets {
		if k == protect {
			continue
		}
		if !found || b.lastUsed.Before(oldest) {
			oldestKey, oldest, found = k, b.lastUsed, true
		}
	}
	if found {
		delete(l.buckets, oldestKey)
	}
}

// SetConfig 热改限流规则(P5-2 配置下发的前置)。
//
// ⚠️ **已发放的令牌不清零** —— 改配置不是给谁开后门。
func (l *Limiter) SetConfig(cfg LimiterConfig) error {
	if l == nil {
		return nil
	}
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = cfg
	for _, b := range l.buckets {
		if b.tokens > float64(cfg.PerKeyBurst) {
			b.tokens = float64(cfg.PerKeyBurst)
		}
	}
	if l.global.tokens > float64(cfg.GlobalBurst) {
		l.global.tokens = float64(cfg.GlobalBurst)
	}
	return nil
}

// defaultRateLimitKey 用远端 IP 当桶的键。
//
// ⚠️ **不认 X-Forwarded-For** —— 那是个可伪造的头,认它等于把限流白送出去。
// ⚠️ **和白名单共用 clientAddr** —— 两边看的是同一个地址(L2)。
// ⚠️ **同一个 NAT 后面的多个客户端会共用一个桶** —— P4-5 的 token 落地后应尽快切到按 token 分桶。
func defaultRateLimitKey(r *http.Request) string {
	addr, err := clientAddr(r)
	if err != nil {
		// ⚠️ **认不出地址就用「不带端口的 host」当 key** —— 与 P4-3 落地前逐字同口径:
		// 退化成一个**共享**的桶(而不是「每个源端口一个桶」—— 那会被绕开)。
		return clientHost(r)
	}
	return addr.String()
}

// writeRateLimited 写限流拒绝。
func writeRateLimited(w http.ResponseWriter, retryAfter time.Duration) {
	// ⚠️ **状态码 / type / code / 文案都从表里取** —— 表是唯一真源,
	// 这里不许再写一份字面量(否则表改了、这里没改,两处就分叉了)。
	// ⚠️ **Retry-After 必须在写状态码之前设好** —— 头一旦写出就改不了了。
	oc := outwardFor(catRateLimited)
	w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(retryAfter)))
	writeJSON(w, oc.status, ErrorResponse{
		Error: ErrorDetail{
			Message: oc.message,
			Type:    oc.kind,
			Code:    oc.code,
		},
	})
}
