package gateway

import (
	"context"
	"errors"
	"net/http"

	"gptrgtry/internal/token"
	"gptrgtry/internal/usage"
)

// UsageSink 是用量落库的出口。
//
// ⚠️ **nil ⇒ 不记用量** —— 网关在没装用量存储时,行为与本卡之前完全一致。
type UsageSink interface {
	// Record 落一条用量记录。
	Record(ctx context.Context, e usage.Event) error
}

// usageSubject 决定这次请求算在谁头上。
//
// ⚠️ **有令牌 ⇒ 令牌 id;没令牌 ⇒ 按远端 IP** ——
// 没装鉴权器时 TokenFromContext 恒为空 ⇒ 不退到 IP 的话用量会**静默丢失**(L1)。
// ⚠️ **绝不用 secret 当主体** —— 库里只有哈希,secret 也不该当索引用(L1/L11)。
func usageSubject(ctx context.Context, r *http.Request) string {
	if tok, ok := TokenFromContext(ctx); ok {
		return tok.ID
	}
	// ⚠️ **IP 口径与限流/白名单完全一致** —— 复用 defaultRateLimitKey,
	// 不另造一套地址解析(规则复制两份迟早漂,L15)。
	return usage.SubjectPrefixIP + defaultRateLimitKey(r)
}

// recordUsage 记一次请求的用量。
//
// ⚠️ **落库失败只记日志** —— 用户的图已经拿到了,
// 让一次成功的生图因为记账失败而变成失败是最糟的(L8)。
// ⚠️ **用不带取消的 context** —— 客户端断开会取消 ctx,
// 用它落库会让记录**静默丢失**(SQLite 会直接返回 context.Canceled)(L9)。
func (s *Server) recordUsage(ctx context.Context, r *http.Request, images int, ok bool, errorKind string) {
	if s.usageSink == nil {
		return
	}
	e := usage.Event{
		At:        s.now(),
		Subject:   usageSubject(ctx, r),
		Images:    images,
		OK:        ok,
		ErrorKind: errorKind,
	}
	if err := s.usageSink.Record(context.WithoutCancel(ctx), e); err != nil {
		// ⚠️ **日志里不回显原始错误** —— 只记类型(上游/存储错误可能带凭据)。
		s.logf("落用量失败: 主体=%s 类型=%T", e.Subject, err)
	}
}

// UsageQuerier 按 key 查用量。
type UsageQuerier struct {
	store  usage.Store
	tokens token.Store
}

// NewUsageQuerier 造用量查询器。
func NewUsageQuerier(store usage.Store, tokens token.Store) (*UsageQuerier, error) {
	if store == nil {
		return nil, errors.New("用量查询器没有用量存储")
	}
	if tokens == nil {
		return nil, errors.New("用量查询器没有令牌存储")
	}
	return &UsageQuerier{store: store, tokens: tokens}, nil
}

// SummaryBySubject 按**主体**查用量。
//
// ⚠️ 主体可以是令牌 id(tok_xxx),也可以是 "ip:<地址>"(L1)。
func (q *UsageQuerier) SummaryBySubject(ctx context.Context, subject string) (usage.Summary, error) {
	return q.store.Summary(ctx, subject)
}

// SummaryBySecret 按**明文 apikey**查用量。
//
// ⚠️ **先哈希再解析** —— secret 绝不当查询键落库或建索引(L11)。
// ⚠️ **用 token.Store.GetByHash 而不是 token.Service.Resolve** ——
// Resolve 对**吊销**的令牌返回 ErrRevoked ⇒ 吊销后就查不到历史用量了,
// 而运维恰恰需要查一个已吊销令牌的历史用量(L12)。
func (q *UsageQuerier) SummaryBySecret(ctx context.Context, secret string) (usage.Summary, error) {
	if secret == "" {
		return usage.Summary{}, token.ErrNotFound
	}
	tok, err := q.tokens.GetByHash(ctx, token.HashSecret(secret))
	if err != nil {
		return usage.Summary{}, err
	}
	return q.store.Summary(ctx, tok.ID)
}
