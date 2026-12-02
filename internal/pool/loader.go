package pool

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// DefaultLoadMultiplier 是「加载多少个账号顶一个并发」的默认倍数。
//
// ⚠️ 2~3 是经验值(规格 §7「常驻内存账号数 = 并发数 × 2~3」):
// 多留几个是因为号会被占用/冷却,少留几个会让并发上不去。
//
//	**成功率低时要往高了调** —— 调高的代价是多占内存,调低的代价是取不到号。
const DefaultLoadMultiplier = 3

// CandidateSource 提供候选账号 id。
//
// ⚠️ **实现方必须「有界」**:返回的条数不能超过调用方要的量 ——
// 调度器会把它们逐个试着领用,全量候选会把整张账号表读进内存。
//
// ⚠️ **st 是调用方当前正在用的存储句柄**(在事务里就是事务绑定的那份):
// 实现方**必须用它查询**。
//
//	理由:sqlite 的连接池上限是 1,事务一开那条连接就被占住 ——
//	候选源若拿自己那份 store 去查,会等一条永远不来的连接 ⇒ 死等。
type CandidateSource interface {
	// Candidates 返回候选账号 id,按「该被领走」的顺序排好。
	//
	// restrict 限定候选账号 id;为空表示不限。
	// max 限制最多返回多少个;<= 0 表示不限。
	Candidates(ctx context.Context, st Store, restrict []int64, max int) ([]int64, error)
}

// Loader 是「按并发数决定加载多少账号」的候选源。
//
// ⚠️ **它不持有存储层** —— 查询一律走调用方给的 Store(可能是事务绑定的那份)
// ⇒ 结构上就不可能用错句柄、也就不会死等(见 CandidateSource 的说明)。
//
// ⚠️ 它**不缓存账号**:每次取号都是一次有界查询。
// 缓存会带来额度/状态/used_count 的陈旧问题,收益远小于风险。
type Loader struct {
	mu          sync.Mutex
	concurrency int
	multiplier  int
}

// LoaderOptions 是 Loader 的配置。
type LoaderOptions struct {
	// Concurrency 是当前的并发上界(用户设置的)。
	Concurrency int
	// Multiplier 是「加载多少个账号顶一个并发」;<= 0 ⇒ DefaultLoadMultiplier。
	Multiplier int
}

// NewLoader 造一个加载器。
func NewLoader(opts LoaderOptions) *Loader {
	mult := opts.Multiplier
	if mult <= 0 {
		mult = DefaultLoadMultiplier
	}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = 1
	}
	return &Loader{concurrency: conc, multiplier: mult}
}

// Target 返回本次应该加载的账号数上界 = 并发数 × 倍数。
func (l *Loader) Target() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.concurrency * l.multiplier
}

// SetConcurrency 改并发上界(用户改了设置时调用)。
//
// ⚠️ **下一次取号立刻生效** —— 不需要重建加载器。
//
// n <= 0 ⇒ 视为 1。
func (l *Loader) SetConcurrency(n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n <= 0 {
		n = 1
	}
	l.concurrency = n
}

// Candidates 返回候选账号 id(实现 CandidateSource)。
//
// ⚠️ **有界**:最多 Target() 条 —— 这就是本卡的核心。
//
// ⚠️ restrict 非空时**不走有界查询**:调用方点名要的号可能不在
// 「最少使用」的前 N 条里,漏了它就等于调不动号 ⇒ 这时按 id 逐个取。
//
// ⚠️⚠️ **这条路径的返回条数只受 `max` 约束,不受 `Target()` 约束**(L10)
// —— 点名 N 个就加载 N 个,而且是写事务里 N 次 `GetAccount` 往返。
// ⇒ 调用方**别拿 restrict 当批量领号入口**(P4-1 已知这条)。
func (l *Loader) Candidates(ctx context.Context, st Store, restrict []int64, max int) ([]int64, error) {
	if st == nil {
		// ⚠️ 文案要说清是**调用方**没给句柄 —— 加载器按设计就没有存储层(L5),
		// 写成「加载器没有存储层」会让人以为加载器坏了。
		return nil, errors.New("调用方没有提供存储句柄")
	}
	if len(restrict) > 0 {
		return l.restricted(ctx, st, restrict, max)
	}
	limit := l.Target()
	if max > 0 && max < limit {
		limit = max
	}
	accs, err := st.ListCandidates(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("列候选账号: %w", err)
	}
	ids := make([]int64, 0, len(accs))
	for _, a := range accs {
		ids = append(ids, a.ID)
	}
	return ids, nil
}

// restricted 是「调用方点名要某些号」的分支。
//
// ⚠️ **不存在或已经不是 fresh 的号直接跳过**,不报错 ——
// 号刚被别人领走是正常情况,不是错误。
func (l *Loader) restricted(ctx context.Context, st Store, restrict []int64, max int) ([]int64, error) {
	picked := make([]Account, 0, len(restrict))
	for _, id := range restrict {
		a, err := st.GetAccount(ctx, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			// ⚠️ 错误文本只带**账号 id**(不是凭据)—— 与本仓既有风格一致。
			return nil, fmt.Errorf("读账号 id=%d: %w", id, err)
		}
		if a.Status != StatusFresh {
			continue
		}
		picked = append(picked, a)
	}
	// ⚠️ 排序规则与存储层的有界查询一致(被用得最少的先出去)。
	sortLeastUsedFirst(picked)
	ids := make([]int64, 0, len(picked))
	for _, a := range picked {
		ids = append(ids, a.ID)
		if max > 0 && len(ids) >= max {
			break
		}
	}
	return ids, nil
}

// sortLeastUsedFirst 按「被用得最少优先」排序(used_count 升序,相同则 id 升序)。
//
// ⚠️ **轮换规则只写这一处** —— 存储层的有界查询(SQL 的 ORDER BY)、
// 调度器的旧路径、加载器的 restrict 分支,三处必须永远是同一条规则。
// 抄成两份的话,规则一改就可能只改一处 ⇒ L2 轮换悄悄失效。
func sortLeastUsedFirst(accounts []Account) {
	sort.Slice(accounts, func(i, j int) bool {
		if accounts[i].UsedCount != accounts[j].UsedCount {
			return accounts[i].UsedCount < accounts[j].UsedCount
		}
		return accounts[i].ID < accounts[j].ID
	})
}
