package pool_test

import (
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
)

// T1.1 —— 默认策略:阈值 = DefaultForbiddenThreshold(3)、窗口 = DefaultSuspectWindow(30 分钟)。
//
// 断言的是「默认值有单一来源」:常量、构造函数、兜底窗口三处必须对得上,
// 否则下游(P4-1 的网关)照着其中一个抄就会和另外两个对不上。
func TestDefaultForbiddenPolicy(t *testing.T) {
	if pool.DefaultForbiddenThreshold != 3 {
		t.Fatalf("默认 403 阈值应为 3；实际得到 %d", pool.DefaultForbiddenThreshold)
	}
	if pool.DefaultSuspectWindow != 30*time.Minute {
		t.Fatalf("默认嫌疑窗口应为 30 分钟；实际得到 %v", pool.DefaultSuspectWindow)
	}

	p := pool.DefaultForbiddenPolicy()
	if p.Threshold != pool.DefaultForbiddenThreshold {
		t.Fatalf("默认策略的阈值应等于 DefaultForbiddenThreshold（%d）；实际得到 %d",
			pool.DefaultForbiddenThreshold, p.Threshold)
	}
	if p.Window != pool.DefaultSuspectWindow {
		t.Fatalf("默认策略的窗口应等于 DefaultSuspectWindow（%v）；实际得到 %v",
			pool.DefaultSuspectWindow, p.Window)
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("默认策略必须是合法的；实际报错 %v", err)
	}
}

// T1.2 —— 校验:负阈值报错、负窗口报错、0 都合法。
//
// 断言的是「配置写错了要响亮地失败」:负阈值会让「count >= 阈值」恒成立,
// 于是第一次 403 就封号 —— 那不是配置写错,那是静默地做了一件用户没要求的事。
func TestForbiddenPolicy_Validate(t *testing.T) {
	// 负阈值 ⇒ 报错,且错误文本里要带上阈值数字(方便运维一眼看出是哪个值写错了)。
	negThreshold := pool.ForbiddenPolicy{Threshold: -1, Window: time.Minute}
	err := negThreshold.Validate()
	if err == nil {
		t.Fatalf("负阈值必须报错；实际校验通过")
	}
	if !strings.Contains(err.Error(), "-1") {
		t.Fatalf("错误文本应带上出错的阈值数字（-1）；实际得到 %q", err.Error())
	}
	// ⚠️ 错误文本里不许出现凭据类的字样(邮箱、token 等)——策略里根本没有凭据,
	// 出现了就说明有人把别的东西塞进了错误路径。
	for _, bad := range []string{"@", "token", "password", "cookie"} {
		if strings.Contains(err.Error(), bad) {
			t.Fatalf("错误文本里不该出现 %q；实际得到 %q", bad, err.Error())
		}
	}

	// 负窗口 ⇒ 报错,且错误文本里要带上出错的窗口时长。
	negWindow := pool.ForbiddenPolicy{Threshold: 3, Window: -time.Minute}
	err = negWindow.Validate()
	if err == nil {
		t.Fatalf("负窗口必须报错；实际校验通过")
	}
	if !strings.Contains(err.Error(), "-1m0s") {
		t.Fatalf("错误文本应带上出错的窗口时长（-1m0s）；实际得到 %q", err.Error())
	}

	// 0 都合法:阈值 0 = 「不封号,只累计」;窗口 0 = 「不动调用方已设的窗口」
	// (调用方没设过时,由 NewScheduler 兜底为 DefaultSuspectWindow)。
	if err := (pool.ForbiddenPolicy{}).Validate(); err != nil {
		t.Fatalf("零值策略必须合法；实际报错 %v", err)
	}
	if err := (pool.ForbiddenPolicy{Threshold: 0, Window: 0}).Validate(); err != nil {
		t.Fatalf("阈值 0、窗口 0 必须合法；实际报错 %v", err)
	}
}

// T1.3 —— 注入点:Apply 把策略写进 SchedulerOptions;nil 报错;非法策略一个字段都不许写。
//
// 断言的是「注入是全有或全无」:策略不合法时如果写了一半字段,
// 调度器就会拿着「一半旧配置、一半新配置」跑起来 —— 这种错最难查。
func TestForbiddenPolicy_Apply(t *testing.T) {
	// 正常路径:阈值与窗口都写进去。
	opts := pool.SchedulerOptions{}
	p := pool.ForbiddenPolicy{Threshold: 5, Window: 45 * time.Minute}
	if err := p.Apply(&opts); err != nil {
		t.Fatalf("合法策略不该报错；实际报错 %v", err)
	}
	if opts.ForbiddenThreshold != 5 {
		t.Fatalf("阈值应写进 opts.ForbiddenThreshold（5）；实际得到 %d", opts.ForbiddenThreshold)
	}
	if opts.SuspectWindow != 45*time.Minute {
		t.Fatalf("窗口应写进 opts.SuspectWindow（45m）；实际得到 %v", opts.SuspectWindow)
	}

	// Apply(nil) ⇒ 报错(空指针不能当成「写不进去就算了」)。
	if err := p.Apply(nil); err == nil {
		t.Fatalf("Apply(nil) 必须报错；实际返回 nil")
	}

	// 负阈值 ⇒ 报错,且已有字段一个都不许改(不能写一半)。
	opts2 := pool.SchedulerOptions{ForbiddenThreshold: 7, SuspectWindow: 10 * time.Minute}
	bad := pool.ForbiddenPolicy{Threshold: -3, Window: 45 * time.Minute}
	if err := bad.Apply(&opts2); err == nil {
		t.Fatalf("负阈值必须报错；实际返回 nil")
	}
	if opts2.ForbiddenThreshold != 7 || opts2.SuspectWindow != 10*time.Minute {
		t.Fatalf("校验失败时不该写任何字段；实际得到 threshold=%d window=%v",
			opts2.ForbiddenThreshold, opts2.SuspectWindow)
	}

	// 窗口为 0 ⇒ 不动调用方已设的窗口(0 的含义是「不动」,不是「窗口为零」;
	// 调用方没设过时,由 NewScheduler 兜底为 DefaultSuspectWindow)。
	opts3 := pool.SchedulerOptions{SuspectWindow: 12 * time.Minute}
	zeroWindow := pool.ForbiddenPolicy{Threshold: 2, Window: 0}
	if err := zeroWindow.Apply(&opts3); err != nil {
		t.Fatalf("窗口为 0 的策略必须合法；实际报错 %v", err)
	}
	if opts3.SuspectWindow != 12*time.Minute {
		t.Fatalf("窗口为 0 时不该覆盖已有窗口（12m）；实际得到 %v", opts3.SuspectWindow)
	}
	if opts3.ForbiddenThreshold != 2 {
		t.Fatalf("阈值仍应原样写进 opts.ForbiddenThreshold（2）；实际得到 %d", opts3.ForbiddenThreshold)
	}
}

// T1.4 —— ⚠️ 钉住 L4:阈值 0 的含义是「不封号,只累计」,不是「用默认值」。
//
// 断言的是「明确的『不封号』不能被悄悄换成『默认封号』」:
// 一旦 Apply 把它换成 3,用户设的「永不封号」就变成了「第 3 次 403 封号」,
// 而且没有任何报错 —— 静默地替用户做了决定。
//
// ⚠️ **opts 必须预填成非零阈值**:从零值起步的话,断言「Apply 之后是 0」在
// 「原样写 0」与「压根不写」两种实现下**都成立** ⇒ 没有鉴别力。
// 预填 3 之后,只有「原样写 0」才能把 3 清掉;「不写」的实现会把 3 留下,
// 于是被这条断言抓住(变异 M1b)。
func TestForbiddenPolicy_ApplyKeepsZeroThreshold(t *testing.T) {
	// 预填默认阈值 3,模拟「调用方手里已经有了一个阈值」(网关接线时很常见:
	// 先用默认值建好 opts,再拿配置里的策略去 Apply)。
	opts := pool.SchedulerOptions{ForbiddenThreshold: pool.DefaultForbiddenThreshold}
	p := pool.ForbiddenPolicy{Threshold: 0, Window: 10 * time.Minute}
	if err := p.Apply(&opts); err != nil {
		t.Fatalf("阈值 0 的策略必须合法；实际报错 %v", err)
	}
	if opts.ForbiddenThreshold != 0 {
		t.Fatalf("阈值 0 必须原样写下去,把调用方已有的 %d 清成 0；实际得到 %d",
			pool.DefaultForbiddenThreshold, opts.ForbiddenThreshold)
	}
}
