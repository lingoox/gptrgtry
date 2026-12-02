// Package errmap 把 internal/imgapi 的上游错误翻译成 internal/pool 的失败分类。
//
// ⚠️ **本包是「桥」**：它同时依赖 internal/pool 与 internal/imgapi。
//
// 为什么需要它：规格 §12.3 规定「imgapi 不碰账号池」（imgapi 是账号池的**消费者**
// 不是依赖），所以 internal/pool 不能 import internal/imgapi；
// 而「上游错误 ⇒ 池的分类」这份对应关系又必须有**一份** —— 复制两份迟早漂。
//
// 另一个桥包是 internal/pool/imgquota（P3-6 的额度查询）。
//
// ⚠️ 本包**只读** internal/imgapi：分类规则归它所有，本包只做翻译。
package errmap

import (
	"errors"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
)

// From 把一个上游错误翻译成 pool.Failure。
//
// ⚠️ **分不出来的（5xx / 网络错 / 别的包的错）一律当 transient** ——
//
//	换号、账号无罪（规格 §5.1 最后一行）。
//
// ⚠️ 第二个返回值 false 只表示 **err 是 nil**（「没有失败」）；
//
//	「分不出来」是 transient，不是 false。
//
// ⚠️ **判定顺序照规格 §12.5**：额度用完排在策略拒绝之前。
//
//	（桥包这边 Kind 只有一个值、不会同时命中两套，但顺序照写，
//	是为了让「顺序不能反」这条规矩在**每一条链路上都看得见**。）
func From(err error) (pool.Failure, bool) {
	if err == nil {
		return pool.Failure{}, false
	}
	var e *imgapi.Error
	if errors.As(err, &e) {
		switch {
		case errors.Is(err, imgapi.ErrUnauthorized):
			return pool.Failure{Kind: pool.FailureUnauthorized, Status: e.Status}, true
		case errors.Is(err, imgapi.ErrRateLimited):
			return pool.Failure{
				Kind:       pool.FailureRateLimited,
				Status:     e.Status,
				RetryAfter: e.RetryAfter,
			}, true
		case errors.Is(err, imgapi.ErrForbidden):
			return pool.Failure{Kind: pool.FailureForbidden, Status: e.Status}, true
		case errors.Is(err, imgapi.ErrQuotaExhausted):
			return pool.Failure{
				Kind:    pool.FailureQuotaExhausted,
				Status:  e.Status,
				ResetAt: e.ResetAt,
			}, true
		case errors.Is(err, imgapi.ErrContentPolicy):
			return pool.Failure{Kind: pool.FailureContentPolicy, Status: e.Status}, true
		}
		// ⚠️ 走到这儿 = 是 imgapi.Error，但 Kind 不认识 ——
		//	**5xx 时 Kind 就是 nil**（imgapi 的 kindForStatus 只认 401/403/429）。
		return pool.Failure{Kind: pool.FailureTransient, Status: e.Status}, true
	}
	// ⚠️ 不是 imgapi.Error（网络错 / context 取消 / 别的包的错）⇒ 瞬时故障。
	return pool.Failure{Kind: pool.FailureTransient}, true
}

// Map 是 From + Classify 的合体 —— 上层（网关）最常用的入口。
//
// ⚠️ err == nil ⇒ (零 Trigger, 零 Params, false)；
//
//	调用方**必须**先看第三个返回值，别拿零 Trigger 去调状态机。
func Map(err error) (pool.Trigger, pool.Params, bool) {
	f, ok := From(err)
	if !ok {
		// ⚠️ **写具名常量,不写字面量 0** ——
		//	state.go 的 iota 顺序一变,字面量 0 就悄悄变成另一个触发信号,
		//	而「零值 = TriggerLeased」这句话也就失真了。
		return pool.TriggerLeased, pool.Params{}, false
	}
	tr, p := f.Classify()
	return tr, p, true
}
