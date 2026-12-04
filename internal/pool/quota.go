package pool

import (
	"context"
	"errors"
	"time"

	"gptrgtry/internal/util"
)

// QuotaInfo 是一个账号的生图额度。
type QuotaInfo struct {
	// Remaining 是剩余可生成次数。
	//
	// ⚠️ **nil = 未知**(还没查过,或上游没报限额)——
	// 与 0(额度用完了)必须能分开,理由见 Account.ImageRemaining 的注释。
	Remaining *int
	// ResetAt 是额度重置时刻;零值 = 未知。
	ResetAt time.Time
}

// QuotaProber 查一个账号的生图额度。
//
// ⚠️ **实现方必须保证返回的 error 里不含 token / cookie / 邮箱** ——
// 调用方会把它写进巡检报告。
//
// ⚠️ **调用方还会自己抹一道**(util.RedactText)—— 但那是**第二道防线**,
// 不许拿它当「实现方可以随便写」的理由。
type QuotaProber interface {
	// ProbeQuota 查这个账号的额度。
	ProbeQuota(ctx context.Context, acc Account) (QuotaInfo, error)
}

// QuotaFailure 是一次失败的探测。
type QuotaFailure struct {
	// ID 是账号 id。
	//
	// ⚠️ **不是邮箱** —— 邮箱是凭据,一律不进报告。
	ID int64
	// Reason 是失败的短描述。
	//
	// ⚠️ **写入前一律过 util.RedactText** —— 报告是**产品产物**
	// (会进可观测链路)⇒ 上游 / 存储层哪天把凭据写进错误文本,
	// 额度报告就会泄凭据 ⇒ 巡检器侧自己也要抹一道。
	//
	// ⚠️ **两道防线** —— 这道是巡检器侧的(第二道);
	// `QuotaProber` 的契约(「返回的 error 里不含 token / cookie / 邮箱」)是第一道。
	//
	// ⚠️ **抹的是凭据,不是诊断信息** —— 非凭据的部分(错在哪一步、什么错)
	// 原样留着;账号 id 另在 ID 字段里 ⇒ 诊断信息不丢。
	Reason string
}

// QuotaSweepReport 是一次巡检的结果。
type QuotaSweepReport struct {
	// Checked 是成功查到并落库的账号数。
	Checked int
	// Skipped 是因为「刚查过」或「人工排除」而跳过的账号数。
	Skipped int
	// Failed 是探测失败(网络/鉴权/写库失败)的账号数。
	Failed int
	// Failures 是失败的明细。
	Failures []QuotaFailure
}

// QuotaChecker 是额度巡检器。
type QuotaChecker struct {
	store    Store
	prober   QuotaProber
	now      func() time.Time
	sleep    func(ctx context.Context, d time.Duration) error
	interval time.Duration
	delay    time.Duration
}

// QuotaCheckerOptions 是巡检器的可调项;零值即可用。
type QuotaCheckerOptions struct {
	// Interval 是同一个账号两次巡检之间的最小间隔,
	// 也是 Run 的巡检周期。默认 DefaultQuotaInterval(30 分钟)。
	//
	// ⚠️ 这是「轮询频率不能太高」这条约束的落点:
	// 靠 quota_checked_at(上次查成功的时刻)判断,不是靠调用方自觉。
	Interval time.Duration
	// PerAccountDelay 是一轮里两个**探测**之间的间隔;
	// 默认 DefaultQuotaDelay(1 秒)。
	//
	// ⚠️ **置 0 不等于「不延迟」**:NewQuotaChecker 把 <= 0 一律换成 1 秒。
	// 想在测试里断言「sleep 了多久」,就设一个**非零**的值(如 5ms);
	// 想真的不延迟,靠**注入的假 Sleep** —— 假实现不真等,时长只是个记录值。
	PerAccountDelay time.Duration
	// Now 是时钟;nil = time.Now。
	Now func() time.Time
	// Sleep 是等待函数;nil = 默认实现(可被 ctx 打断)。
	//
	// ⚠️ 测试注入一个计数用的假实现,不要 time.Sleep —— sleep 是 flaky 的根源。
	Sleep func(ctx context.Context, d time.Duration) error
}

const (
	// DefaultQuotaInterval 是默认的巡检间隔。
	DefaultQuotaInterval = 30 * time.Minute
	// DefaultQuotaDelay 是一轮里两个探测之间的默认间隔。
	DefaultQuotaDelay = 1 * time.Second
)

// NewQuotaChecker 构造巡检器。
func NewQuotaChecker(store Store, prober QuotaProber, opts QuotaCheckerOptions) *QuotaChecker {
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultQuotaInterval
	}
	delay := opts.PerAccountDelay
	if delay <= 0 {
		delay = DefaultQuotaDelay
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	sleep := opts.Sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	return &QuotaChecker{
		store: store, prober: prober,
		now: now, sleep: sleep,
		interval: interval, delay: delay,
	}
}

// Refresh 查一个账号的额度并落库。
//
// ⚠️ 探测失败 ⇒ **不写库**(quota_checked_at 保持旧值 ⇒ 下轮还会再查)。
//
// ⚠️ **不套用 skip 规则** —— 显式刷新单个号 ⇒ 对 `banned` / `dead` / `disabled`
// 的号也**照查**。
//
//	skip 是 `Sweep` 的**批量策略**(「这一轮该不该查这个号」),
//	Refresh 是**调用方点名要查某个号** ——
//	调用方既然点名了,巡检器就没有替他决定「不该查」的资格。
//	(人工排除的号要不要查,归调用方与 P3-10;巡检器不越权。)
//
// ⚠️ 查到**额度用完**(remaining = 0)⇒ 账号**当轮被下架**
// (标 quota_exhausted,恢复时刻取上游给的 reset_at)—— 见 applyQuota。
func (c *QuotaChecker) Refresh(ctx context.Context, id int64) (QuotaInfo, error) {
	if c.store == nil {
		return QuotaInfo{}, errors.New("巡检器没有存储层")
	}
	if c.prober == nil {
		return QuotaInfo{}, errors.New("巡检器没有额度查询器")
	}
	acc, err := c.store.GetAccount(ctx, id)
	if err != nil {
		return QuotaInfo{}, err
	}
	q, err := c.prober.ProbeQuota(ctx, acc)
	if err != nil {
		return QuotaInfo{}, err
	}
	if err := c.applyQuota(ctx, acc, q); err != nil {
		return QuotaInfo{}, err
	}
	return q, nil
}

// applyQuota 落一次额度查询结果,并在「额度用完」时把账号下架。
//
// ⚠️ **额度写入与下架在同一个事务里** —— 只写额度不写状态,中间崩了 ⇒
// 库里「额度 0」但账号还是 fresh ⇒ 会被取号 ⇒ 撞 429。
//
// ⚠️ **事务里必须重读账号**:事务外读到的状态可能已经过时
// (比如刚被别人领走)⇒ 只有「现在还是 fresh」才下架。
//
// ⚠️ **只对 fresh 的账号下架**(理由见方案 L11):
//   - 状态机的 TriggerQuotaExhausted 是**请求结果类**信号,受 R2 约束
//     (只有 fresh / in_use 能吃)—— 对 cooldown 的号调它会报非法迁移;
//   - 已经在池外的号本来就不会被取号 ⇒ 早标晚标不影响「不被取」;
//   - 改 status_until 会把「冷却时间线」与「额度时间线」串成一条(规格 §4.1)。
func (c *QuotaChecker) applyQuota(ctx context.Context, acc Account, q QuotaInfo) error {
	return c.store.WithTx(ctx, func(tx Store) error {
		cur, err := tx.GetAccount(ctx, acc.ID)
		if err != nil {
			return err
		}
		if err := tx.SetQuota(ctx, acc.ID, q.Remaining, q.ResetAt); err != nil {
			return err
		}
		// ⚠️ **nil = 额度未知**,不是「用完了」⇒ 不许下架。
		if q.Remaining == nil {
			return nil
		}
		// ⚠️ **只对 fresh 的账号下架**(理由见上面的注释)。
		if cur.Status != StatusFresh {
			return nil
		}
		// ⚠️ **额度用完(remaining == 0)才下架** —— 额度还有(n > 0)就不动它。
		if *q.Remaining == 0 {
			// ⚠️ **ResetAt 零值 ⇒ 状态机用 now + DefaultQuotaCooldown(6 小时)兜底**;
			//    非零值 ⇒ 直接用上游给的恢复时刻(方案 L11 的时间来源)。
			tr, err := cur.Step(TriggerQuotaExhausted, Params{Now: c.now(), ResetAt: q.ResetAt})
			if err != nil {
				return err
			}
			return tx.SetStatus(ctx, acc.ID, tr.Next, tr.Until, tr.Reason)
		}
		return nil
	})
}

// Sweep 巡检所有「该查」的账号。
//
// ⚠️ **一个账号失败不会中断整轮** —— 一个坏号不该毁掉整轮巡检。
// ⚠️ **探测失败不写库** —— 见 §三 3.1。
func (c *QuotaChecker) Sweep(ctx context.Context) (QuotaSweepReport, error) {
	var rep QuotaSweepReport
	if c.store == nil {
		return rep, errors.New("巡检器没有存储层")
	}
	if c.prober == nil {
		return rep, errors.New("巡检器没有额度查询器")
	}
	accs, err := c.store.ListAccounts(ctx)
	if err != nil {
		return rep, err
	}
	now := c.now()
	probed := 0
	for _, acc := range accs {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if c.skip(acc, now) {
			rep.Skipped++
			continue
		}
		// 账号之间的间隔:只在**探测**之间等,跳过的账号不占时间。
		if probed > 0 && c.delay > 0 {
			if err := c.sleep(ctx, c.delay); err != nil {
				return rep, err
			}
		}
		probed++
		q, err := c.prober.ProbeQuota(ctx, acc)
		if err != nil {
			rep.failed(acc, err)
			continue
		}
		if err := c.applyQuota(ctx, acc, q); err != nil {
			rep.failed(acc, err)
			continue
		}
		rep.Checked++
	}
	return rep, nil
}

// failed 记一次失败(不写库)。
//
// ⚠️ **写入前过 util.RedactText** —— 报告是产品产物,不许带凭据。
// 详见 QuotaFailure.Reason 的注释。
func (r *QuotaSweepReport) failed(acc Account, err error) {
	r.Failed++
	r.Failures = append(r.Failures, QuotaFailure{
		ID: acc.ID,
		// ⚠️ **写入前过 util.RedactText** —— 报告是产品产物,不许带凭据。
		Reason: util.RedactText(err.Error()),
	})
}

// skip 判断这个账号这次要不要查。
func (c *QuotaChecker) skip(acc Account, now time.Time) bool {
	// 人工排除的号查了也没用(而且不该消耗上游额度)。
	switch acc.Status {
	case StatusBanned, StatusDead, StatusDisabled:
		return true
	}
	// 刚查过就别再查 —— 「轮询频率不能太高」这条约束的落点。
	if !acc.QuotaCheckedAt.IsZero() && now.Sub(acc.QuotaCheckedAt) < c.interval {
		return true
	}
	return false
}

// Run 周期性地巡检,直到 ctx 结束。
//
// ⚠️ **它自己不起 goroutine** —— 谁需要谁 `go checker.Run(ctx)`。
// 进程生命周期归 P4(P3-4 的 L15 已定)。
//
// ⚠️ 每一轮的结果通过 report 回调交出去(report 可以是 nil)。
// 巡检本身的错误**不让循环停下** —— 下一轮再试。
func (c *QuotaChecker) Run(ctx context.Context, report func(QuotaSweepReport, error)) error {
	t := time.NewTicker(c.interval)
	defer t.Stop()
	for {
		rep, err := c.Sweep(ctx)
		if report != nil {
			report(rep, err)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

// sleepCtx 是默认的等待实现:可被 ctx 打断。
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
