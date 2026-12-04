package pool

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gptrgtry/internal/util"
)

// ExpiryGrace 是到期扫描的保守余量。
//
// ⚠️ 为什么要有这 1 秒:sqlite 的 toDBTime 把时刻**截断到秒**(方向是**向过去**),
// 于是落库的 status_until 比上游给的真实重置时刻**早**至多 1 秒。
// 若按「status_until <= now」放行,就可能在真实重置时刻**之前**把号放回池子
// ⇒ 那个窗口里取号会撞 429(「宁可晚一点放开额度,也不要早一点」)。
//
// ⚠️ 余量加在**候选筛选**上,不是加在状态机上:
// 状态机拿到的仍是**真实的 now** —— 保守量只让「谁进候选」晚一点,
// 不会让状态机用假时钟判断到期。
const ExpiryGrace = time.Second

const (
	// DefaultExpiryInterval 是到期扫描的默认周期。
	//
	// ⚠️ 1 分钟对应池子里**最短**的一条时间线(429 冷却 = DefaultCooldown = 60 秒)。
	DefaultExpiryInterval = time.Minute
	// DefaultExpiryBatch 是每轮最多恢复的账号数。
	//
	// ⚠️ 有界 ⇒ 一轮里进内存的候选数与账号总数无关。
	DefaultExpiryBatch = 100

	// ExpiryMaintenanceTTL 是到期扫描器的**维护租约**时长。
	//
	// ⚠️ **120 秒 = 扫描周期(60 秒)× 2** ——
	//   到期扫描**只做本地读写**,没有上游调用 ⇒ 可以短;
	//   但**不许比扫描周期短**:认领到落状态之间至少跨过一次扫描周期
	//   ⇒ TTL < 周期 ⇒ 租约在手里就过期了 ⇒ **守卫失效**。
	//
	// ⚠️ **这个 TTL 只覆盖「一次调用」** —— 一轮最多 DefaultExpiryBatch(100)个号,
	//   而每个号的处理都要开一次事务、落一次状态
	//   ⇒ **排在后面的那些号,它们的租约可能在还没轮到时就已过期**
	//   ⇒ 别的节点那时能认领它们 ⇒ 两个 worker 同时动一个号。
	//   ⇒ **这是本轮评审的 Minor 1**:本轮**只补注释、不改行为、不改 TTL 取值**。
	ExpiryMaintenanceTTL = 120 * time.Second
)

// ExpiryFailure 是一次失败的恢复。
type ExpiryFailure struct {
	// ID 是账号 id(不是邮箱 —— 邮箱是凭据,一律不进报告)。
	ID int64
	// Reason 是失败的短描述。
	//
	// ⚠️ **写入前一律过 util.RedactText** —— 报告是**产品产物**
	// (会进可观测链路)⇒ 将来任一存储层把凭据写进错误文本,
	// 报告就会泄凭据 ⇒ 扫描器侧自己也要抹一道。
	//
	// ⚠️ **抹的是凭据,不是诊断信息** —— 非凭据的部分(错在哪一步、什么错)
	// 原样留着;账号 id 另在 ID 字段里 ⇒ 诊断信息不丢。
	Reason string
}

// ExpirySweepReport 是一轮扫描的结果。
type ExpirySweepReport struct {
	// Candidates 是**真正认领到**的账号数(不是候选列表的长度)。
	//
	// ⚠️ **语义变了** —— 候选可能被别的节点先认领走
	//   ⇒ 这个字段现在报的是**我们真的动了几个号**。
	Candidates int
	// Recovered 是成功放回池子的账号数。
	Recovered int
	// Skipped 是「状态机说还没到期 / 状态已经变了」的账号数,
	// **以及「维护租约已被别人接管」的账号数**。
	//
	// ⚠️ **租约被抢走归入 Skipped,不算 Failed** ——
	//   那是**正常的并发现象**,不是系统故障。
	Skipped int
	// Failed 是写库失败的账号数。
	Failed int
	// Failures 是失败的明细。
	Failures []ExpiryFailure
}

// ExpiryScanner 是到期扫描器:把「状态自带的时间」已经到期的账号放回池子。
//
// ⚠️ 它**只做这一件事** —— 「额度用完的号什么时候回来」。
// 额度**怎么查**是 P3-6 的巡检器的事;403 封禁**没有**到期回池这条路
// (那是人工解禁,见 internal/pool/state.go 的 TriggerManualEnable)。
type ExpiryScanner struct {
	store    Store
	now      func() time.Time
	limit    int
	interval time.Duration
}

// ExpiryScannerOptions 是扫描器的可调项;零值即可用。
type ExpiryScannerOptions struct {
	// Now 是时钟;nil = time.Now。
	Now func() time.Time
	// Limit 是一轮里最多恢复多少个账号;<= 0 ⇒ DefaultExpiryBatch(100)。
	Limit int
	// Interval 是 Run 的扫描周期;<= 0 ⇒ DefaultExpiryInterval(1 分钟)。
	Interval time.Duration
}

// NewExpiryScanner 构造扫描器。
func NewExpiryScanner(store Store, opts ExpiryScannerOptions) *ExpiryScanner {
	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultExpiryBatch
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultExpiryInterval
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &ExpiryScanner{store: store, now: now, limit: limit, interval: interval}
}

// Sweep 扫描一轮:把到期的账号放回池子。
//
// ⚠️ **一个账号失败不会中断整轮** —— 一个坏号不该毁掉整轮扫描。
//
// ⚠️ **先认领、后动手** —— 候选来自 ListExpired(「状态自带到期时间**且已经到期**」)
//
//	⇒ 认领必须**按具体的 id**(ClaimForMaintenanceIDs),
//	**不能按状态**(ClaimForMaintenance):按状态会领到「同状态但还没到期」的号
//	⇒ 候选按 id 升序 ⇒ **没到期的那批号一直占着名额**
//	⇒ **真到期的号永远轮不到**(饥饿)⇒ 到期的号一直下架。
//
// ⚠️ **ctx 取消 ⇒ 本批还没处理的 claim 全部归还** —— 一次认领 ⇒ **恰好一次**收尾。
//
//	(直接 return 会让那些租约挂到 TTL 才释放 ⇒ 号滞留 2 分钟。)
func (s *ExpiryScanner) Sweep(ctx context.Context) (ExpirySweepReport, error) {
	var rep ExpirySweepReport
	if s.store == nil {
		return rep, errors.New("扫描器没有存储层")
	}
	now := s.now()
	// ⚠️ 保守量加在候选筛选上(见 ExpiryGrace 的注释)。
	cutoff := now.Add(-ExpiryGrace)
	accs, err := s.store.ListExpired(ctx, cutoff, s.limit)
	if err != nil {
		return rep, err
	}
	ids := make([]int64, 0, len(accs))
	for _, acc := range accs {
		ids = append(ids, acc.ID)
	}
	claims, err := s.store.ClaimForMaintenanceIDs(ctx, ids, ExpiryMaintenanceTTL)
	if err != nil {
		return rep, err
	}
	// ⚠️ **Candidates = 真正认领到的条数** —— 候选被别的节点抢走的那些不在里面。
	rep.Candidates = len(claims)
	for i, claim := range claims {
		if err := ctx.Err(); err != nil {
			// ⚠️ **本批还没处理的 claim 全部归还** —— 一次认领 ⇒ **恰好一次**收尾。
			//   直接 return(旧实现)⇒ 这些租约既不归还、也不被 SetStatusGuarded 消费
			//   ⇒ 号滞留到 TTL(到期扫描的 TTL 是 2 分钟)才释放。
			//
			// ⚠️ **归还要用不被取消的 ctx** —— 用已取消的 ctx 归还 ⇒ ReleaseMaintenance
			//   自己就立刻失败 ⇒ **归还等于没做** ⇒ 正是要修的那个洞。
			fails := s.releaseClaims(context.WithoutCancel(ctx), claims[i:])
			rep.Failed += len(fails)
			rep.Failures = append(rep.Failures, fails...)
			return rep, err
		}
		ok, err := s.recover(ctx, claim, now)
		if err != nil {
			rep.Failed++
			// ⚠️ **写入前过 util.RedactText** —— 报告是产品产物,不许带凭据。
			rep.Failures = append(rep.Failures, ExpiryFailure{ID: claim.Account.ID, Reason: util.RedactText(err.Error())})
			continue
		}
		if ok {
			rep.Recovered++
		} else {
			rep.Skipped++
		}
	}
	return rep, nil
}

// recover 把一个账号按状态机放回池子,返回「是否真的放回了」。
//
// ⚠️ **整个「读-判-写」在一个事务里**:候选列表是事务外读的,可能已经过时
// (别的节点可能刚把它改成了别的状态)⇒ 事务里必须**重读**再判。
//
// ⚠️ **落状态必须带维护租约守卫**(SetStatusGuarded)——
// 到期回池把号放回 `fresh`(**可被领用**)
// ⇒ 若用普通 SetStatus(M82:新状态不是 in_use ⇒ **清掉租约两列**)
// ⇒ **租约当场消失** ⇒ 另一个节点立刻能领走这个号,而第一个节点可能还在动它
// ⇒ **正是本卡要防的那个窗口**。
// ⇒ 租约令牌对不上 ⇒ ErrLeaseLost ⇒ **一个字都不写**(算「跳过」,不算失败)。
//
// ⚠️ 事务里**只准用事务绑定的那份 Store** —— 用外层那份会死等
// (连接池上限 1,唯一那条连接正被这个事务占着)。
func (s *ExpiryScanner) recover(ctx context.Context, claim Lease, now time.Time) (bool, error) {
	var recovered bool
	err := s.store.WithTx(ctx, func(tx Store) error {
		acc, err := tx.GetAccount(ctx, claim.Account.ID)
		if err != nil {
			return err
		}
		tr, err := acc.Step(TriggerTimeElapsed, Params{Now: now})
		if err != nil {
			if errors.Is(err, ErrIllegalTransition) {
				// ⚠️ 状态已经不是「自带到期时间」的那几种了(比如刚被人工禁用)
				//    ⇒ **跳过**,不是失败。
				return nil
			}
			return err
		}
		if tr.Next == acc.Status {
			// ⚠️ 状态机说「还没到期」(cooldown_not_elapsed / quota_not_ready /
			//    suspect_not_expired)⇒ 跳过。
			return nil
		}
		// ⚠️ **SetStatusGuarded 不碰 forbidden_count** ⇒ 到期回池不会清 403 次数(方案 L9)。
		//    tr.Until 是零值 ⇒ status_until 落成 NULL ⇒ 号不再带到期时间。
		//
		// ⚠️ **带租约守卫** ⇒ 租约被别的节点抢走时,这一步影响 0 行
		//    ⇒ ErrLeaseLost ⇒ 事务回滚 ⇒ **状态一个字都没变**(号不会被放回池子)。
		if err := tx.SetStatusGuarded(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason, claim.Token); err != nil {
			return err
		}
		recovered = true
		return nil
	})
	if err != nil {
		// ⚠️ **租约已经不是我们的了** ⇒ 什么都不做(**不许**再归还 ——
		//   归还会打到别人的租约上)⇒ 算「跳过」(并发的正常现象,不是失败)。
		if errors.Is(err, ErrLeaseLost) {
			return false, nil
		}
		// ⚠️ **系统级失败** ⇒ 归还租约(恰好一次收尾),状态不动。
		if rerr := s.releaseClaim(ctx, claim); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			return false, fmt.Errorf("%w; %s", err, releaseFailureReason(claim.Account.ID, rerr))
		}
		return false, err
	}
	if !recovered {
		// ⚠️ 跳过(状态机说还没到期 / 状态已经变了)⇒ 租约还在我们手上
		//   ⇒ **归还**(恰好一次收尾)。
		if rerr := s.releaseClaim(ctx, claim); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			return false, errors.New(releaseFailureReason(claim.Account.ID, rerr))
		}
	}
	return recovered, nil
}

// releaseClaim 归还维护租约(**恰好一次收尾**里「归还」的那一支)。
//
// ⚠️ **只在这两种情形下调用** —— 跳过 / 系统级失败。
//
//	(SetStatusGuarded 成功 ⇒ 租约已被消费;ErrLeaseLost ⇒ 租约已经不是我们的了。)
//
// ⚠️ **返回值语义** ——
//   - nil ⇒ 归还成功;
//   - ErrLeaseLost ⇒ 租约已经被别人接管了 ⇒ **正常的并发现象** ⇒ 忽略(算「跳过」,不算失败);
//   - 其它错误(写库失败)⇒ **必须看得见** —— 计入 Failed + 进失败明细。
//
// ⚠️ **为什么不再吞掉写库失败** —— 旧实现把**所有**错误都吞了
//
//	⇒ 存储抖动时号卡在冷却里,而报告里 `Failed=0`、`Failures` 为空
//	⇒ **运维看不出「号为什么没回池」** ⇒ **不可观测比失败更糟**。
//
// ⚠️ **归还要用「不被取消的 ctx」** —— **统一在这里套一层** `context.WithoutCancel`
//
//	(与 internal/pool/refresh.go 的 releaseClaim 同一个口径):
//	网关每次优雅停机都会用 ctx 取消 worker;若取消恰好落在**某个号正在处理**的那一刻,
//	单条归还路径就会拿着**已取消的 ctx** 去写库 ⇒ `database/sql` 的 ctx 检查直接把它拒掉
//	⇒ **归还等于没做** ⇒ 那个号的租约挂到 TTL(2 分钟)
//	⇒ **「一次认领 ⇒ 恰好一次收尾」在这一条上不成立**。
//
// ⚠️ **但光有 WithoutCancel 不够** —— 归还没有上限 ⇒
//
//	一次写库若被卡住(SQLite 连接被占 / Postgres 连接池打满)⇒ **停机被拖住**
//	⇒ 进程迟迟退不出 ⇒ 所以**还要套一层 WithTimeout(10 秒)**。
//
//	⚠️ **为什么套在函数内部而不是逐个改调用点** —— 调用点有 2 处(系统级失败 / 跳过),
//	逐个改**迟早会漏一处**;套在内部 ⇒ **一次改动覆盖全部**。
//	批量路径 `releaseClaims` 的调用点本来就已经套了 `context.WithoutCancel`(上一轮修的),
//	**不许**再动它 —— 但**内部**也要给每一条的写库套上同一个 10 秒上限。
func (s *ExpiryScanner) releaseClaim(ctx context.Context, claim Lease) error {
	// ⚠️ **不被取消，但有上限** ——
	//   WithoutCancel:停机(ctx 取消)时归还**必须**做完 ⇒ 租约不能挂到 TTL;
	//   WithTimeout(10s):不让停机被一次写库拖住 ⇒ SQLite 侧连接被占住时不会永远等。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)
	defer cancel()
	return s.store.ReleaseMaintenance(ctx, claim.Token)
}

// releaseClaims 归还**一批**维护租约(**逐个**做)。
//
// ⚠️ **逐个做** —— 一个失败不能影响后面的那些。
//
// ⚠️ **ErrLeaseLost 不算失败** —— 那是正常的并发现象(租约已被别人接管)。
//
// ⚠️ **返回值只含「真失败」** —— 每个失败带**账号 id**,**不带任何凭据**。
//
// ⚠️ **每条写库都套同一个 10 秒上限** —— 调用点已经套了 `context.WithoutCancel`
//
//	(上一轮修的)⇒ 这里**在内部**再补上限 ⇒ 上限是「每条 10 秒」,不是「整批 10 秒」。
func (s *ExpiryScanner) releaseClaims(ctx context.Context, claims []Lease) []ExpiryFailure {
	var fails []ExpiryFailure
	for _, claim := range claims {
		// ⚠️ **不被取消，但有上限** —— 同 releaseClaim 的口径。
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)
		err := s.store.ReleaseMaintenance(ctx, claim.Token)
		cancel()
		if err != nil && !errors.Is(err, ErrLeaseLost) {
			// ⚠️ **写入前过 util.RedactText** —— 这条路径**没有**外层脱敏
			// (releaseFailureReason 只拼字符串,不脱敏)⇒ 这里就是**唯一**的一道。
			fails = append(fails, ExpiryFailure{ID: claim.Account.ID, Reason: util.RedactText(releaseFailureReason(claim.Account.ID, err))})
		}
	}
	return fails
}

// Run 周期性地扫描,直到 ctx 结束。
//
// ⚠️ **它自己不起 goroutine** —— 谁需要谁 `go scanner.Run(ctx)`。
// 进程生命周期归 P4。
//
// ⚠️ 每一轮的结果通过 report 回调交出去(report 可以是 nil)。
// 扫描本身的错误**不让循环停下** —— 下一轮再试。
func (s *ExpiryScanner) Run(ctx context.Context, report func(ExpirySweepReport, error)) error {
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		rep, err := s.Sweep(ctx)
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
