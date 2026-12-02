package pool

import (
	"context"
	"errors"
	"time"
)

// Scheduler 是单节点的取号/归还调度器。
//
// ⚠️ 它**不碰数据库** —— 存储层的原语(AcquireLease/ReleaseLease/…)都在 pool.Store 里,
// 这里只负责**策略**:选哪个号、归还时状态怎么落、什么时候回收过期租约。
// ⇒ 分布式阶段换 Postgres 时,这一层一个字都不用改。
type Scheduler struct {
	store              Store
	candidates         CandidateSource
	ttl                time.Duration
	forbiddenThreshold int
	suspectWindow      time.Duration
	maxCandidates      int
	now                func() time.Time
}

// SchedulerOptions 是调度器的配置。
type SchedulerOptions struct {
	// TTL 是租约时长;零值 ⇒ DefaultLeaseTTL。
	TTL time.Duration
	// ForbiddenThreshold 是 403 次数阈值;<= 0 ⇒ 不封号,只累计。
	ForbiddenThreshold int
	// SuspectWindow 是 403 嫌疑窗口;零值 ⇒ DefaultSuspectWindow。
	SuspectWindow time.Duration
	// MaxCandidates 限制每次取号最多看多少个候选;<= 0 ⇒ 不限。
	MaxCandidates int
	// Candidates 是候选账号来源;nil ⇒ 用默认路径(全量 ListAccounts)。
	//
	// ⚠️ 给了它 ⇒ 每次取号只加载**有界**的一小撮候选(见 internal/pool/loader.go),
	// 账号池再大也不会把整表读进内存。
	//
	// ⚠️ **候选源必须用调度器传给它的那个 Store 查询**
	// (在事务里就是事务绑定的那份)—— 用自己那份会死等。
	Candidates CandidateSource
	// Now 是时钟来源;nil ⇒ time.Now。
	//
	// ⚠️ 测试用固定时钟,**不用 time.Sleep** —— sleep 是 flaky 的根源。
	Now func() time.Time
}

// NewScheduler 造一个调度器。
//
// ⚠️ store 为 nil 时后续调用会 panic —— 这是编程错误,不是运行时错误。
func NewScheduler(store Store, opts SchedulerOptions) *Scheduler {
	s := &Scheduler{
		store:              store,
		candidates:         opts.Candidates,
		ttl:                opts.TTL,
		forbiddenThreshold: opts.ForbiddenThreshold,
		suspectWindow:      opts.SuspectWindow,
		maxCandidates:      opts.MaxCandidates,
		now:                opts.Now,
	}
	if s.ttl <= 0 {
		s.ttl = DefaultLeaseTTL
	}
	if s.suspectWindow <= 0 {
		s.suspectWindow = DefaultSuspectWindow
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

// Acquire 取一个账号(领用)。
//
// candidates 限定候选账号 id;为空表示全部。
//
// ⚠️ 顺序:先试领;池里没有可领的号时,先回收过期租约再试一次 ——
// 「租约过期但没被回收」的号仍是 in_use,不回收它会把池子堵住。
func (s *Scheduler) Acquire(ctx context.Context, candidates []int64) (Lease, error) {
	l, err := s.acquireOnce(ctx, candidates)
	if err == nil {
		return l, nil
	}
	if !errors.Is(err, ErrNoAvailableAccount) {
		return Lease{}, err
	}
	if _, rerr := s.store.ReclaimExpiredLeases(ctx, s.now()); rerr != nil {
		return Lease{}, rerr
	}
	return s.acquireOnce(ctx, candidates)
}

// acquireOnce 是真正取号的那一步。
//
// ⚠️ 全程一个事务:_txlock=immediate ⇒ 事务一开始就拿写锁,
// 所以「列出 fresh → 排序 → 领走 → 记 used_count」对外是原子的。
func (s *Scheduler) acquireOnce(ctx context.Context, candidates []int64) (Lease, error) {
	var lease Lease
	err := s.store.WithTx(ctx, func(tx Store) error {
		ids, err := s.pickCandidates(ctx, tx, candidates)
		if err != nil {
			return err
		}
		// ⚠️ 空候选**必须自己报错**:Store.AcquireLease 的「空 = 全部」语义
		// 在这里会变成「去领所有号」,与「池里没有 fresh」的判断相反。
		if len(ids) == 0 {
			return ErrNoAvailableAccount
		}
		l, err := s.acquireFrom(ctx, tx, ids)
		if err != nil {
			return err
		}
		// ⚠️ used_count 在**领用**时 +1(不是用完时):
		// 请求失败的号也算被用过一次 —— 轮换要按「被用过」算,不然老号会被反复挑中。
		if err := tx.IncrementUsed(ctx, l.Account.ID); err != nil {
			return err
		}
		lease = l
		return nil
	})
	if err != nil {
		return Lease{}, err
	}
	return lease, nil
}

// acquireFrom 按 ids 的**顺序**逐个尝试领用,领到第一个就返回。
//
// ⚠️ **为什么一个一个领,而不是把整串候选丢给 Store.AcquireLease**:
// 存储层的 candidateIDs 会对候选**重新按 id 排序**(SQL 里的 ORDER BY id),
// 于是调度器辛苦排出来的「被用得最少」这个顺序会被抹掉 ——
// 领到的永远是 id 最小的那个,最少使用轮换(L2)直接失效。
// pool.Store 的契约只承诺「从候选里原子地领用一个」,**没有承诺保留候选顺序**
// ⇒ 调度层不能依赖存储层替它排序,只能自己一个一个试。
//
// ⚠️ 每个候选一次 AcquireLease 调用,都在**同一个事务**里 ⇒ 对外仍是原子的。
func (s *Scheduler) acquireFrom(ctx context.Context, tx Store, ids []int64) (Lease, error) {
	// ⚠️ 一次逻辑上的领用只有**一个** now ——
	// 每个候选各取一次时钟的话,同一批候选的到期时刻会差几毫秒
	// (存储层会截断到秒,差得少但语义上不干净)。
	now := s.now()
	for _, id := range ids {
		l, err := tx.AcquireLease(ctx, AcquireRequest{
			Candidates: []int64{id},
			Now:        now,
			TTL:        s.ttl,
		})
		if err == nil {
			return l, nil
		}
		if !errors.Is(err, ErrNoAvailableAccount) {
			return Lease{}, err
		}
		// 这个候选已经过时(已经被别人领走)⇒ 试下一个。
	}
	return Lease{}, ErrNoAvailableAccount
}

// pickCandidates 挑出「该被领走」的候选账号 id。
//
// ⚠️ **有候选源时排序由候选源负责**;下面这段排序规则只管**默认路径**。
//
// ⚠️ 排序:(used_count 少 ⇒ 优先;used_count 相同 ⇒ id 小的优先)。
//
//	理由:一请求一账号 + 轮换 ⇒ 让「被用得最少」的号先出去,
//	这样每个号的使用次数摊得最平,不容易撞上单号的频率限制。
func (s *Scheduler) pickCandidates(ctx context.Context, st Store, restrict []int64) ([]int64, error) {
	// ⚠️ **有候选源 ⇒ 走它**:候选源只加载有界的一小撮(并发 × 倍数),
	// 账号池再大也不会把整表读进内存(本卡的核心)。
	//
	// ⚠️ **st 必须原样传下去** —— st 是事务绑定的那份 Store,
	// 候选源若拿自己那份去查,会在事务里等一条永远不来的连接 ⇒ 死等。
	if s.candidates != nil {
		return s.candidates.Candidates(ctx, st, restrict, s.maxCandidates)
	}
	all, err := st.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	allow := make(map[int64]bool, len(restrict))
	for _, id := range restrict {
		allow[id] = true
	}
	picked := make([]Account, 0, len(all))
	for _, a := range all {
		if a.Status != StatusFresh {
			continue
		}
		if len(allow) > 0 && !allow[a.ID] {
			continue
		}
		picked = append(picked, a)
	}
	sortLeastUsedFirst(picked)
	ids := make([]int64, 0, len(picked))
	for _, a := range picked {
		ids = append(ids, a.ID)
		if s.maxCandidates > 0 && len(ids) >= s.maxCandidates {
			break
		}
	}
	return ids, nil
}

// Release 归还账号,并按状态机把状态落下去。
//
// trigger/params 的用法见 P3-3 的迁移表(上游错误 → pool.Trigger 的映射是 P3-8 的活)。
//
// ⚠️ **顺序不可颠倒**:先 ReleaseLease(原子改状态+清租约),再 SetStatus(记 last_error),
// 最后 IncrementForbidden。
//
//	反过来会出事:SetStatus 离开 in_use 时会清租约字段(M82),
//	令牌一清,后面的 ReleaseLease 就找不到行了 ⇒ 归还失败。
//
// ⚠️ 全部动作在**一个事务**里:状态变更、403 计数 +1、last_error 要么全成,要么全不成。
func (s *Scheduler) Release(ctx context.Context, lease Lease, trigger Trigger, params Params) (Transition, error) {
	var tr Transition
	err := s.store.WithTx(ctx, func(tx Store) error {
		// ⚠️ 用**库里现读**的账号算迁移,不用租约里那份快照 ——
		// forbidden_count 可能被别人加过,快照是领用时的旧值。
		a, err := tx.GetAccount(ctx, lease.Account.ID)
		if err != nil {
			return err
		}
		if params.Now.IsZero() {
			params.Now = s.now()
		}
		// ⚠️ 阈值与嫌疑窗口是**策略**:调用方没给就用调度器配的(L19)。
		//   调用方显式给了值 ⇒ 调用方优先。
		if params.ForbiddenThreshold <= 0 {
			params.ForbiddenThreshold = s.forbiddenThreshold
		}
		if params.SuspectWindow <= 0 {
			params.SuspectWindow = s.suspectWindow
		}
		t, err := a.Step(trigger, params)
		if err != nil {
			return err
		}
		// 先归还:这一句同时把状态落到位、把租约清掉。
		if err := tx.ReleaseLease(ctx, lease.Token, t.Next, t.Until); err != nil {
			return err
		}
		// 只有「号被隔离/冷却/待续期」才记 last_error —— 那是「最近一次错误」这一列。
		if t.Next != StatusFresh {
			if err := tx.SetStatus(ctx, lease.Account.ID, t.Next, t.Until, t.Reason); err != nil {
				return err
			}
		}
		// 403 计数最后加:归还失败时整个事务回滚,计数不会凭空 +1。
		if t.CountForbidden {
			if _, err := tx.IncrementForbidden(ctx, lease.Account.ID); err != nil {
				return err
			}
		}
		tr = t
		return nil
	})
	if err != nil {
		return Transition{}, err
	}
	return tr, nil
}

// Renew 续租(慢请求用)。
//
// ⚠️ **持有者必须在 TTL 内续租** —— 否则租约过期被回收后,
// 这个号会被另一个人领走,而你手里那个 token 已经是废的。
func (s *Scheduler) Renew(ctx context.Context, token string, ttl time.Duration) (Lease, error) {
	if ttl <= 0 {
		ttl = s.ttl
	}
	return s.store.RenewLease(ctx, token, ttl)
}

// Reclaim 回收「租约已过期」的账号,返回回收了几条。
//
// ⚠️ 这是**机械动作**:不判断「该不该回收」—— 什么时候回收由调用方决定。
// 调度器在 Acquire 撞到「没有可用号」时会自动回收一次;
// 后台定时回收器归 P4(谁拥有进程生命周期,谁起定时器)。
func (s *Scheduler) Reclaim(ctx context.Context, now time.Time) (int64, error) {
	if now.IsZero() {
		now = s.now()
	}
	return s.store.ReclaimExpiredLeases(ctx, now)
}
