package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/errmap"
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
}

// ServerOptions 是网关的可调项;零值即可用。
type ServerOptions struct {
	// Now 是时钟;nil ⇒ time.Now。
	Now func() time.Time
	// Logger 是日志;nil ⇒ 丢弃(测试用)。
	Logger *log.Logger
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
	return &Server{pool: p, client: c, now: now, logger: opts.Logger}, nil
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
	ctx := r.Context()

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

	// 取号。
	lease, err := s.pool.Acquire(ctx, nil)
	if err != nil {
		if errors.Is(err, pool.ErrNoAvailableAccount) {
			// ⚠️ 503 = 「等一会儿再来」(池里没号了),**不是** 502(上游坏了)。
			writeError(w, http.StatusServiceUnavailable, "no_account_available", "当前没有可用的账号")
			return
		}
		// ⚠️ **L21:日志里也不回显原始错误** ⇒ 只记错误**类型**
		// (池/sqlite 的错误文本是否带凭据**本卡判不了**,无法证伪就不放行)。
		s.logf("取号失败: 类型=%T", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "网关内部错误")
		return
	}

	// ⚠️ **账号无论成败都归还,而且只归还一次** —— defer 保证早退路径也归还。
	trigger := pool.TriggerSuccess
	params := pool.Params{Now: s.now()}
	defer func() {
		// ⚠️ **归还用不带取消的 context** ——
		// 客户端断连不该让号一直挂在 in_use(要等租约到期才回收)。
		if _, err := s.pool.Release(context.WithoutCancel(ctx), lease, trigger, params); err != nil {
			// 归还失败 ⇒ 号会挂在 in_use,到期由回收器收回来。
			// ⚠️ **L21:日志里也不回显原始错误** ⇒ 只记错误**类型** + 账号 id。
			s.logf("归还账号失败: id=%d 类型=%T", lease.Account.ID, err)
		}
	}()

	client, err := s.client(lease.Account)
	if err != nil {
		trigger = pool.TriggerTransient
		// ⚠️ **L12:「网关内部错误(建客户端失败等)」⇒ 500**,不是 502 ——
		// 上游**根本没被访问**,502(「上游坏了」)是误导。
		// ⚠️ 错误文本**不回显原始错误**(可能带代理口令)⇒ 只给固定文案。
		s.logf("生图客户端构造失败: id=%d 类型=%T", lease.Account.ID, err)
		writeError(w, http.StatusInternalServerError, "internal_error", "生图客户端构造失败")
		return
	}

	res, err := client.Generate(ctx, req.GenerateOptions())
	if err != nil {
		// ⚠️ 上游错误 ⇒ 池的触发(换号/冷却/待续期/打标签)。
		if tr, p, ok := errmap.Map(err); ok {
			trigger = tr
			params = p
		} else {
			trigger = pool.TriggerTransient
		}
		s.logf("生图失败: id=%d %s", lease.Account.ID, failureSummary(err))
		writeError(w, http.StatusBadGateway, "upstream_error", upstreamMessage(err))
		return
	}
	if res == nil || len(res.Images) == 0 {
		// ⚠️ 上游说成功了却没给图(或给了个 nil)⇒ 算系统级失败(换号),不是调用方的锅。
		trigger = pool.TriggerTransient
		writeError(w, http.StatusBadGateway, "upstream_error", "上游没有返回图片")
		return
	}

	writeJSON(w, http.StatusOK, buildImageResponse(s.now().Unix(), res.Images))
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
