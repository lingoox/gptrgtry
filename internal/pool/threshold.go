package pool

import (
	"errors"
	"fmt"
	"time"
)

// DefaultForbiddenThreshold 是 403 次数阈值的默认值:第 3 次 403 就封号。
//
// ⚠️ 语义(P3-3 拍板):`forbidden_count + 1 >= 阈值` ⇒ 封禁。
// 所以阈值 = 3 意味着「前两次 403 只进嫌疑窗口,第三次封」。
//
// ⚠️ 为什么不是 1:上游偶发的 403 未必是账号被封(也可能是请求本身的问题),
// 一次就封会把好号误杀;为什么不是更大:阈值越大越晚发现被封的号,
// 它们会一直被领用、一直失败。
//
// ⚠️ **这个数只是默认值** —— 真正的值由配置给(见 §七 的 P4-1 义务)。
const DefaultForbiddenThreshold = 3

// ForbiddenPolicy 是「403 怎么处置」的策略。
//
// ⚠️ 它是**纯数据**:真正的迁移规则在 internal/pool/state.go(P3-3),
// 本结构只回答两个问题:「封几次」与「嫌疑窗口多长」。
type ForbiddenPolicy struct {
	// Threshold 是 403 次数阈值。
	//
	// ⚠️ **0 的含义是「不封号,只累计」,不是「用默认值」** ——
	// 想用默认值请调 DefaultForbiddenPolicy()。
	Threshold int
	// Window 是嫌疑窗口:进了 suspect 多久后回到 fresh。
	//
	// ⚠️ 0 ⇒ **不动** opts.SuspectWindow(调用方没设过时,
	// 由 NewScheduler 兜底为 DefaultSuspectWindow)。
	Window time.Duration
}

// DefaultForbiddenPolicy 返回默认策略:阈值 3、窗口 30 分钟。
func DefaultForbiddenPolicy() ForbiddenPolicy {
	return ForbiddenPolicy{
		Threshold: DefaultForbiddenThreshold,
		Window:    DefaultSuspectWindow,
	}
}

// Validate 检查策略讲不讲得通。
//
// ⚠️ **0 是合法的**(不封号,只累计);**负数是配置错误** ——
// 负阈值会让「count >= threshold」恒成立 ⇒ 第一次 403 就封,
// 那不是「配置写错了」,那是「静默地做了一件用户没要求的事」。
func (p ForbiddenPolicy) Validate() error {
	if p.Threshold < 0 {
		return fmt.Errorf("403 阈值不能为负(当前 %d)", p.Threshold)
	}
	if p.Window < 0 {
		return fmt.Errorf("403 嫌疑窗口不能为负(当前 %s)", p.Window)
	}
	return nil
}

// Apply 把策略写进调度器配置。
//
// ⚠️ **阈值原样写,包括 0** —— 0 是「明确不封号」,
// 把它悄悄换成默认值,等于替用户做了决定。
//
// ⚠️ **窗口只在 > 0 时写** —— 0 表示**不动**调用方设的值,不是「窗口为零」。
func (p ForbiddenPolicy) Apply(opts *SchedulerOptions) error {
	if opts == nil {
		return errors.New("调度器配置为空")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	opts.ForbiddenThreshold = p.Threshold
	if p.Window > 0 {
		opts.SuspectWindow = p.Window
	}
	return nil
}
