package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/imgquota"
)

// maxRequestBody 是请求体上限。
//
// ⚠️ 生图请求体很小(提示词 + 几个字段)⇒ 1 MiB 绰绰有余;
// 不设上限的话,一个恶意客户端能把网关的内存吃光。
const maxRequestBody = 1 << 20

// AccountPool 是网关用到的「取号 / 归还」能力。
//
// ⚠️ *pool.Scheduler 天然满足它(方法名与签名逐字相同)。
type AccountPool interface {
	// Acquire 取一个账号;池里没有可领的返回 pool.ErrNoAvailableAccount。
	Acquire(ctx context.Context, candidates []int64) (pool.Lease, error)
	// Release 归还账号并按状态机把状态落下去。
	Release(ctx context.Context, lease pool.Lease, trigger pool.Trigger, params pool.Params) (pool.Transition, error)
}

// ImageClient 是网关用到的生图客户端能力。
//
// ⚠️ 只留 Generate 一个方法 ⇒ 测试能用假实现,不必起真上游。
type ImageClient interface {
	Generate(ctx context.Context, opts imgapi.GenerateOptions) (*imgapi.Result, error)
}

// ClientFactory 把账号变成生图客户端。
//
// ⚠️ 生产环境用 internal/pool/imgquota.NewClient(唯一映射);
// Go 的函数类型必须逐字相同 ⇒ 用一个适配闭包接上,不要复制第二份映射。
type ClientFactory func(acc pool.Account) (ImageClient, error)

// NewImgapiClient 是「账号 → 生图客户端」的**生产接线**。
//
// ⚠️ 「账号 → 客户端」的映射全仓只有一份(internal/pool/imgquota.NewClient)
// ⇒ 这里只做**类型适配**,绝不复制第二份映射。
//
// ⚠️ 它**不发任何请求** —— 只是把账号的身份装配成客户端;
// 真发请求是 Generate 的事。
func NewImgapiClient(acc pool.Account) (ImageClient, error) {
	c, err := imgquota.NewClient(acc)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Server 是网关。
type Server struct {
	pool   AccountPool
	client ClientFactory
	now    func() time.Time
	logger *log.Logger
	// maxAttempts 是一个子请求最多试几次(含第一次);<= 0 ⇒ DefaultMaxAttempts。
	//
	// ⚠️ 落定在 generateWithRetry 里(唯一的消费点)⇒ 零值 Server 也能跑。
	maxAttempts int
	// limiter 是限流器;nil ⇒ 不限流(L11)。
	limiter *Limiter
	// rateLimitKey 决定请求算在哪个桶上;nil ⇒ 用远端 IP(L2)。
	rateLimitKey RateLimitKeyFunc
	// whitelist 是白名单;nil ⇒ **不启用白名单**(放行一切)。
	whitelist *Whitelist
	// authenticator 是访问令牌鉴权;nil ⇒ **不要求令牌**(P4-5 之前的行为)。
	authenticator *TokenAuthenticator
	// usageSink 是用量落库的出口;nil ⇒ **不记用量**。
	//
	// ⚠️ **不记不是错** —— 网关在没装用量存储时行为与本卡之前完全一致。
	usageSink UsageSink
}

// ServerOptions 是网关的可调项;零值即可用。
type ServerOptions struct {
	// Now 是时钟;nil ⇒ time.Now。
	Now func() time.Time
	// Logger 是日志;nil ⇒ 丢弃(测试用)。
	Logger *log.Logger
	// MaxAttempts 是**每个子请求**最多试几次(含第一次);<= 0 ⇒ DefaultMaxAttempts。
	//
	// ⚠️ 3 = 首发 + 2 次重试(规格 §5.1 的内部重试)。
	MaxAttempts int
	// Limiter 是限流器;nil ⇒ **不限流**(P4-1/P4-2 的既有行为,L11)。
	Limiter *Limiter
	// RateLimitKey 决定「这个请求算谁头上」;nil ⇒ 用远端 IP。
	//
	// ⚠️ **P4-5 会把它换成按 token id** —— 那是「per-token 限流」的接入口(L2/L13)。
	RateLimitKey RateLimitKeyFunc
	// Whitelist 是白名单;nil ⇒ **不启用白名单**(放行一切)。
	//
	// ⚠️ **判定主体在白名单自己身上**(WhitelistOptions.Key)——
	// P4-5 造一个按 token id 判定的白名单塞进来即可。
	Whitelist *Whitelist
	// Authenticator 是访问令牌鉴权;nil ⇒ **不要求令牌**。
	//
	// ⚠️ **装了就必须带令牌** —— 鉴权在最前面,令牌不对的请求连白名单都进不去。
	// ⚠️ **不装就是老行为** —— P4-1~P4-4 的既有调用方不受影响。
	Authenticator *TokenAuthenticator
	// UsageSink 是用量落库的出口;nil ⇒ **不记用量**。
	UsageSink UsageSink
}

// NewServer 构造网关。
func NewServer(p AccountPool, c ClientFactory, opts ServerOptions) (*Server, error) {
	if p == nil {
		return nil, errors.New("网关没有账号池")
	}
	if c == nil {
		return nil, errors.New("网关没有客户端工厂")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	key := opts.RateLimitKey
	if key == nil {
		key = defaultRateLimitKey
	}
	return &Server{
		pool:          p,
		client:        c,
		now:           now,
		logger:        opts.Logger,
		maxAttempts:   opts.MaxAttempts,
		limiter:       opts.Limiter,
		rateLimitKey:  key,
		whitelist:     opts.Whitelist,
		authenticator: opts.Authenticator,
		usageSink:     opts.UsageSink,
	}, nil
}

// ServeHTTP 是路由。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != ImagesPath {
		writeError(w, http.StatusNotFound, "not_found", "找不到该路径")
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "invalid_request_error", "该端点只支持 POST")
		return
	}
	s.handleImages(w, r)
}

// handleImages 处理一次生图请求。
func (s *Server) handleImages(w http.ResponseWriter, r *http.Request) {
	// ⚠️ **鉴权在最前面** —— 令牌不对的请求连白名单都不该进(L12:两道门独立,
	// 但**先后是有讲究的**:先认「你是谁」,再判「你能不能来」)。
	// ⚠️ **令牌一旦装上就是强制的** —— 少了它就没有身份,后面两道门都无从谈起。
	if s.authenticator != nil {
		tok, err := s.authenticator.Authenticate(r)
		if err != nil {
			writeInvalidAPIKey(w)
			return
		}
		// ⚠️ **把令牌放进 context** —— 白名单与限流都从 context 里取它(L8)。
		r = WithToken(r, tok)
	}

	// ⚠️ **ctx 在鉴权之后捕获** —— 令牌在 `r.Context()` 里
	// (L10/L17:P4-6 的取数口子就是 `gateway.TokenFromContext(ctx)`)
	// ⇒ 早 capture 会拿不到令牌,用量会静默归不到 token id。
	ctx := r.Context()

	// ⚠️ **白名单在鉴权之后** —— 不在名单里的请求连请求体都不读(L4):
	// 不消耗限流令牌、不领号、不解析参数。
	//
	// ⚠️ **它排在鉴权之后是有讲究的** —— 先认「你是谁」(令牌),再判「你能不能来」(名单);
	// 令牌不对的请求连名单都进不去(L12)。
	if s.whitelist != nil && !s.whitelist.Allowed(r) {
		writeIPNotAllowed(w)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "读请求体失败")
		return
	}
	req, err := ParseImageRequest(body)
	if err != nil {
		var bad *BadRequest
		if errors.As(err, &bad) {
			writeError(w, http.StatusBadRequest, bad.Type, bad.Message)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request_error", "请求不合法")
		return
	}

	// ⚠️ **限流在取号之前** —— 被限流的请求一个号都不许领(L4)。
	// ⚠️ **按张数收费** —— n=3 的请求要 3 个令牌(L3)。
	if s.limiter != nil {
		if ok, retryAfter := s.limiter.Allow(s.rateLimitKey(r), req.N); !ok {
			writeRateLimited(w, retryAfter)
			return
		}
	}

	// ⚠️ **n > 1 ⇒ 拆成 n 个单图子请求**(见 images.go);
	// n == 1 走的是同一条路径(只有一个子请求)⇒ 行为与 P4-1 一致。
	images, err := s.generateAll(ctx, req)
	if err != nil {
		var ge *gatewayError
		if errors.As(err, &ge) {
			// ⚠️ **Retry-After 必须在写响应头之前设** —— 头一旦写出去就改不了。
			if ge.retryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(retryAfterSeconds(ge.retryAfter)))
			}
			// ⚠️ **对外错误码来自 P4-7 的表** —— 状态码、type、code 三件一起写出去。
			writeOutward(w, outwardCode{
				status:  ge.status,
				kind:    ge.kind,
				code:    ge.code,
				message: ge.message,
			})
			// ⚠️ **失败也要记** —— 失败数是分母的一部分,
			// 只记成功会让「成功率」恒等于 100%(L3)。
			s.recordUsage(ctx, r, 0, false, ge.kind)
			return
		}
		// ⚠️ **不是 gatewayError ⇒ 网关自己的错** —— 同样走表(500/internal_error)。
		writeOutward(w, outwardFor(catInternal))
		s.recordUsage(ctx, r, 0, false, kindInternalError)
		return
	}

	writeJSON(w, http.StatusOK, buildImageResponse(s.now().Unix(), images))
	// ⚠️ **响应写完之后才记** —— 客户端没拿到图就不算消耗(L7)。
	// ⚠️ **一次请求只记一行** —— n 是几都在这一行里(L19)。
	s.recordUsage(ctx, r, len(images), true, "")
}

// ⚠️ writeError 在**协议层**(openai.go)—— 本文件直接用它,不要再定义一份。

// upstreamMessage 给调用方一句**安全**的说明。
//
// ⚠️ imgapi.Error.Message 已脱敏且截断(P2-5 的 redactSecrets)⇒ 可以直接给;
// 其它错误**一律固定文案** —— 原始错误文本可能带代理口令。
func upstreamMessage(err error) string {
	var e *imgapi.Error
	if errors.As(err, &e) && e.Message != "" {
		return e.Message
	}
	return "上游请求失败"
}

// failureSummary 把一个上游错误压成一行**安全**的摘要。
//
// ⚠️ **不带原始错误文本** —— 网关的日志也会被人翻,
// 代理口令不该出现在那里。日志里只留「分类 + 状态码」。
func failureSummary(err error) string {
	var e *imgapi.Error
	if !errors.As(err, &e) {
		return "unknown"
	}
	category := "unknown"
	switch {
	case errors.Is(err, imgapi.ErrUnauthorized):
		category = "unauthorized"
	case errors.Is(err, imgapi.ErrRateLimited):
		category = "rate_limited"
	case errors.Is(err, imgapi.ErrForbidden):
		category = "forbidden"
	case errors.Is(err, imgapi.ErrQuotaExhausted):
		category = "quota_exhausted"
	case errors.Is(err, imgapi.ErrContentPolicy):
		category = "content_policy"
	}
	// ⚠️ **L21:日志里要记「分类 + 状态码 + 账号 id」** ⇒ 摘要带上状态码。
	if e.Status <= 0 {
		return category
	}
	return fmt.Sprintf("%s/%d", category, e.Status)
}

// logf 记一行日志(没有 logger 时丢弃)。
func (s *Server) logf(format string, args ...any) {
	if s.logger == nil {
		return
	}
	s.logger.Printf(format, args...)
}
