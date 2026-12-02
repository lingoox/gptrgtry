package gateway

import (
	"context"
	"errors"
	"net/http"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/errmap"
)

// DefaultMaxAttempts 是一个子请求最多试几次(含第一次)。
//
// ⚠️ **1 次首发 + 2 次重试** —— 规格 §5.1 的「内部重试」。
// 为什么是 3:401 / 403 / 429 / 额度用完 各会让一个号进冷却,
// 3 次都失败才把失败交出去(再多次也只是多烧几个号的额度)。
const DefaultMaxAttempts = 3

// 对外的错误类别(OpenAI 的 error.type)。
//
// ⚠️ **与 P4-1 的 writeError 调用点逐字一致** —— P4-1 的用例按这些字符串断言。
const (
	// kindUpstreamError 是「上游生图失败」。
	kindUpstreamError = "upstream_error"
	// kindNoAccount 是「池里没有可领的账号」。
	kindNoAccount = "no_account_available"
	// kindInternalError 是「网关自己的问题」。
	kindInternalError = "internal_error"
)

// gatewayError 是网关内部的一次失败 —— 带上**对外的**状态码与文案。
//
// ⚠️ **cause 只进日志,绝不进错误文本** —— 上游原文可能带 token / cookie / 代理口令。
type gatewayError struct {
	// status 是对外的 HTTP 状态码。
	status int
	// kind 是 OpenAI 形状的 error.type。
	kind string
	// message 是给调用方的安全文案。
	message string
	// retryable 表示这次失败**换号重试**有没有意义。
	//
	// ⚠️ **只有上游失败才可重试** —— 池里没号(503)与建客户端失败(500)
	// 都是网关侧的问题,重试只会白烧额度。
	retryable bool
	// cause 是原始错误 —— **只进日志**。
	cause error
}

// Error 实现 error。
func (e *gatewayError) Error() string { return e.message }

// generateAll 把一个请求拆成 n 个单图子请求,依次跑完,聚合出一批图。
//
// ⚠️ **串行** —— 规格 §10#5 的待定问题,本卡拍板串行(理由见 §二 L3)。
// ⚠️ **任一子请求失败 ⇒ 整个请求失败** —— 不返回部分成功(见 §二 L8)。
func (s *Server) generateAll(ctx context.Context, req ImageRequest) ([]imgapi.Image, error) {
	opts := req.GenerateOptions()
	out := make([]imgapi.Image, 0, req.N)
	for i := 0; i < req.N; i++ {
		img, err := s.generateWithRetry(ctx, opts)
		if err != nil {
			return nil, err
		}
		out = append(out, img)
	}
	return out, nil
}

// generateWithRetry 对**一个**子请求做「首发 + 最多 MaxAttempts-1 次重试」。
//
// ⚠️ **每次重试都重新取号** —— 出错的号已经进了冷却 / 待续期 / 嫌疑 / 额度用尽,
// 状态机不会再把它交回来 ⇒ 「换号」是天然的。
func (s *Server) generateWithRetry(ctx context.Context, opts imgapi.GenerateOptions) (imgapi.Image, error) {
	attempts := s.maxAttempts
	if attempts <= 0 {
		attempts = DefaultMaxAttempts
	}
	// ⚠️ **上限是尝试次数**(不是重试次数):3 = 首发 + 2 次重试。
	limit := attempts
	var last *gatewayError
	for attempt := 1; attempt <= limit; attempt++ {
		if attempt > 1 {
			// ⚠️ **客户端断了就不要再打上游** —— 每次重试都会白烧一个号的额度。
			// ⚠️ 只在**重试前**查:第一次尝试照 P4-1 的样子照打
			// (P4-1 的「归还用不带取消的 context」那条用例依赖这一点)。
			if err := ctx.Err(); err != nil {
				// ⚠️ 能走到这里说明前面已经失败过 ⇒ last 一定非 nil。
				return imgapi.Image{}, last
			}
		}
		img, err := s.generateOnce(ctx, opts)
		if err == nil {
			return img, nil
		}
		var ge *gatewayError
		if !errors.As(err, &ge) {
			return imgapi.Image{}, err
		}
		// ⚠️ **重试期间池里没号 ⇒ 保留上一次的上游失败**(502 而不是 503):
		// 「上游失败」才是这次请求的根因,池空只是让它没法再试了。
		// 首发就取不到号(没有上一次失败)⇒ 503(池里没号,等一会儿再来)。
		if last != nil && ge.kind == kindNoAccount {
			return imgapi.Image{}, last
		}
		last = ge
		if !ge.retryable {
			return imgapi.Image{}, ge
		}
	}
	if last == nil {
		// ⚠️ 理论上到不了(limit >= 1)⇒ 兜底成 500,别把 nil 交出去。
		return imgapi.Image{}, &gatewayError{
			status:  http.StatusInternalServerError,
			kind:    kindInternalError,
			message: "网关内部错误",
		}
	}
	return imgapi.Image{}, last
}

// generateOnce 做**一次**完整的「取号 → 建客户端 → 生图 → 归还」。
//
// ⚠️ 与 P4-1 的单图路径**逐字同构** —— 差别只有一处:
// 失败时**不直接写响应**,而是把错误包成 *gatewayError 交回去。
func (s *Server) generateOnce(ctx context.Context, opts imgapi.GenerateOptions) (imgapi.Image, error) {
	// 取号。
	lease, err := s.pool.Acquire(ctx, nil)
	if err != nil {
		if errors.Is(err, pool.ErrNoAvailableAccount) {
			// ⚠️ 503 = 「等一会儿再来」(池里没号了),**不是** 502(上游坏了)。
			return imgapi.Image{}, &gatewayError{
				status:  http.StatusServiceUnavailable,
				kind:    kindNoAccount,
				message: "当前没有可用的账号",
				cause:   err,
			}
		}
		// ⚠️ **L21:日志里也不回显原始错误** ⇒ 只记错误**类型**
		// (池/sqlite 的错误文本是否带凭据**本卡判不了**,无法证伪就不放行)。
		s.logf("取号失败: 类型=%T", err)
		return imgapi.Image{}, &gatewayError{
			status:  http.StatusInternalServerError,
			kind:    kindInternalError,
			message: "网关内部错误",
			cause:   err,
		}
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
		return imgapi.Image{}, &gatewayError{
			status:  http.StatusInternalServerError,
			kind:    kindInternalError,
			message: "生图客户端构造失败",
			cause:   err,
		}
	}

	res, err := client.Generate(ctx, opts)
	if err != nil {
		// ⚠️ 上游错误 ⇒ 池的触发(换号/冷却/待续期/打标签)。
		trigger = pool.TriggerTransient
		params = pool.Params{Now: s.now()}
		if tr, p, ok := errmap.Map(err); ok {
			trigger = tr
			params = p
		}
		s.logf("生图失败: id=%d %s", lease.Account.ID, failureSummary(err))
		return imgapi.Image{}, &gatewayError{
			status:  http.StatusBadGateway,
			kind:    kindUpstreamError,
			message: upstreamMessage(err),
			// ⚠️ **策略拒绝不重试**(规格 §5.1:「不换号」,账号无罪)——
			// 换号重试只会白烧额度,提示词本身还是会被拒。
			retryable: trigger != pool.TriggerContentPolicy,
			cause:     err,
		}
	}
	if res == nil || len(res.Images) == 0 {
		// ⚠️ 上游说成功了却没给图(或给了个 nil)⇒ 算系统级失败(换号),不是调用方的锅。
		trigger = pool.TriggerTransient
		return imgapi.Image{}, &gatewayError{
			status:    http.StatusBadGateway,
			kind:      kindUpstreamError,
			message:   "上游没有返回图片",
			retryable: true,
		}
	}
	// ⚠️ **一个子请求只贡献一张图** —— 上游没有 n 这个旋钮,
	// 一次对话就是一张 ⇒ len(data) == n 是硬保证。
	// 上游真给了多张时,多余的丢掉(日志里只记张数,不含任何凭据)。
	if len(res.Images) > 1 {
		s.logf("上游给了 %d 张图,只取第一张", len(res.Images))
	}
	return res.Images[0], nil
}
