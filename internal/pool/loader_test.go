package pool_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"gptrgtry/internal/pool"
)

// ⚠️ 本文件是 `package pool_test`(不是 `pool`):
// `internal/pool/sqlite` 依赖 `internal/pool`,同包测试再 import sqlite 会 import cycle。
//
// ⚠️ 复用了同包已有的 `newStore`(import_test.go)—— 同一目录的外部测试包
// 共享顶层标识符,所以这里**不要**再定义同名的东西。

// ---- 测试替身 ----

// countingStore 是一个「会计数」的存储层包装。
//
// ⚠️ **关键是 WithTx 也要包一层** —— 调度器是在**事务里**调 ListAccounts 的,
// 不包这一层的话计数永远是 0 ⇒ 测试变成恒真。
type countingStore struct {
	pool.Store
	listCalls *int32
}

// ListAccounts 计数后转发。
func (c *countingStore) ListAccounts(ctx context.Context) ([]pool.Account, error) {
	atomic.AddInt32(c.listCalls, 1)
	return c.Store.ListAccounts(ctx)
}

// WithTx 把事务里拿到的 Store 也包一层(计数指针共享)。
func (c *countingStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return c.Store.WithTx(ctx, func(tx pool.Store) error {
		return fn(&countingStore{Store: tx, listCalls: c.listCalls})
	})
}

// ---- 小工具 ----

// loaderSeedSeq 是造号用的全局序号 —— 邮箱/设备 id/会话 id 都必须**唯一**,
// 否则第二次造号会撞上「邮箱已存在 / 会话 id 已被占用」。
var loaderSeedSeq atomic.Int64

// seedAccounts 插一批 fresh 账号,每个号的 used_count 取 used 里对应的值。
//
// ⚠️ 邮箱一律用占位域名 example.invalid —— 测试里绝不出现真实邮箱。
func seedAccounts(t *testing.T, st pool.Store, used []int) []int64 {
	t.Helper()
	ids := make([]int64, 0, len(used))
	for _, u := range used {
		ids = append(ids, seedOne(t, st, pool.StatusFresh, u))
	}
	return ids
}

// seedStatusAccounts 插 n 个指定状态的账号,used_count 全为 0。
func seedStatusAccounts(t *testing.T, st pool.Store, n int, status pool.Status) []int64 {
	t.Helper()
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		ids = append(ids, seedOne(t, st, status, 0))
	}
	return ids
}

// seedOne 插一个账号,返回它的 id。
func seedOne(t *testing.T, st pool.Store, status pool.Status, used int) int64 {
	t.Helper()
	n := loaderSeedSeq.Add(1)
	email := fmt.Sprintf("acct-%d@example.invalid", n)
	id, err := st.InsertAccount(context.Background(), pool.Account{
		Email:         email,
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        status,
		FingerprintID: 1,
		DeviceID:      "device-" + email,
		SessionID:     "session-" + email,
		UsedCount:     used,
	})
	if err != nil {
		t.Fatalf("插入第 %d 个账号: %v", n, err)
	}
	return id
}

// ---- T2.1 ----

// T2.1 窗口 = 并发数 × 倍数。
//
// ⚠️ 这是本卡的核心公式:「加载多少账号」只跟**并发数**有关,
// 不跟账号总数有关(规格 §7「常驻内存账号数 = 并发数 × 2~3」)。
func TestLoader_TargetIsConcurrencyTimesMultiplier(t *testing.T) {
	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 10, Multiplier: 3})
	if got := l.Target(); got != 30 {
		t.Errorf("Target() = %d, 期望 30(并发 10 × 倍数 3)", got)
	}
}

// ---- T2.2 ----

// T2.2 倍数没给(或给负数)⇒ 回落默认倍数 3。
//
// ⚠️ 两条都要测:0 与 -1 —— 只测 0 的话,「<= 0 才回落」写成「== 0 才回落」测不出来。
func TestLoader_DefaultMultiplierIsThree(t *testing.T) {
	if pool.DefaultLoadMultiplier != 3 {
		t.Errorf("DefaultLoadMultiplier = %d, 期望 3", pool.DefaultLoadMultiplier)
	}
	for _, mult := range []int{0, -1} {
		l := pool.NewLoader(pool.LoaderOptions{Concurrency: 7, Multiplier: mult})
		if got := l.Target(); got != 21 {
			t.Errorf("Multiplier=%d 时 Target() = %d, 期望 21(回落成 7×3)", mult, got)
		}
	}
}

// ---- T2.3 ----

// T2.3 运行时改并发 ⇒ 窗口立刻跟着变。
//
// ⚠️ 用户改了设置**不能**要求重建进程(L7)⇒ 改的是同一个加载器实例。
func TestLoader_SetConcurrencyChangesTarget(t *testing.T) {
	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 10, Multiplier: 3})
	if got := l.Target(); got != 30 {
		t.Fatalf("Target() = %d, 期望 30", got)
	}
	l.SetConcurrency(20)
	if got := l.Target(); got != 60 {
		t.Errorf("SetConcurrency(20) 后 Target() = %d, 期望 60", got)
	}
}

// ---- T2.4 ----

// T2.4 池子里 100 个号、并发 10 ⇒ **只加载 30 个**。
//
// ⚠️ 这条是「内存占用与账号总数脱钩」的钉子:返回 100 条(整表)就红。
func TestLoader_CandidatesAreBoundedByTarget(t *testing.T) {
	st := newStore(t)
	seedAccounts(t, st, make([]int, 100))

	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 10, Multiplier: 3})
	ids, err := l.Candidates(context.Background(), st, nil, 0)
	if err != nil {
		t.Fatalf("取候选: %v", err)
	}
	if len(ids) != 30 {
		t.Errorf("Candidates 返回 %d 条, 期望 30(并发 10 × 倍数 3,不是整表 100 条)", len(ids))
	}
}

// ---- T2.5 ----

// T2.5 候选顺序 = used_count 升序;相同则 id 升序。
//
// ⚠️ 断言的是**顺序**不是集合 —— 「谁先出去」就是轮换规则本身。
// 相同 used_count 的两个号也要断(否则「只按 used_count 排」也能过)。
func TestLoader_CandidatesAreLeastUsedFirst(t *testing.T) {
	st := newStore(t)
	// used_count: 3,1,2,1 —— 第 0 个与第 3 个同分 ⇒ 用 id 决胜。
	ids := seedAccounts(t, st, []int{3, 1, 2, 1})

	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 10, Multiplier: 3})
	got, err := l.Candidates(context.Background(), st, nil, 0)
	if err != nil {
		t.Fatalf("取候选: %v", err)
	}
	want := []int64{ids[1], ids[3], ids[2], ids[0]}
	if len(got) != len(want) {
		t.Fatalf("Candidates 返回 %d 条, 期望 %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 个候选 = %d, 期望 %d(顺序必须是 used_count 升序、同分 id 升序)", i, got[i], want[i])
		}
	}
}

// ---- T2.6 ----

// T2.6 点名的号**排在有界查询之外**时,仍要能取到它。
//
// ⚠️ 场景:号刚续期完(used_count 很大)⇒ 它不在「最少使用」的前 N 条里
// ⇒ 若有界查询一刀切,调用方就**调不动这个号**(L8)。
// ⇒ restrict 非空时必须走「按 id 逐个取」的分支。
func TestLoader_RestrictOverridesBoundedQuery(t *testing.T) {
	st := newStore(t)
	// 第 0 个号 used_count 最大 ⇒ 一定排在有界窗口之外。
	ids := seedAccounts(t, st, []int{99, 0, 0, 0, 0})

	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 1, Multiplier: 1})
	got, err := l.Candidates(context.Background(), st, []int64{ids[0]}, 0)
	if err != nil {
		t.Fatalf("取候选: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("Candidates 返回 %d 条, 期望 1", len(got))
	}
	if got[0] != ids[0] {
		t.Errorf("候选 = %d, 期望 %d(点名的号必须能取到)", got[0], ids[0])
	}
}

// ---- T2.7 ----

// T2.7 restrict 里含非 fresh 的号与不存在的 id ⇒ **跳过、不报错**。
//
// ⚠️ 跳过而不是报错:号刚被别人领走是**正常情况**,不是错误(L8)。
func TestLoader_RestrictSkipsNonFreshAndMissing(t *testing.T) {
	st := newStore(t)
	fresh := seedStatusAccounts(t, st, 2, pool.StatusFresh)
	notFresh := seedStatusAccounts(t, st, 1, pool.StatusInUse)[0]
	const missing int64 = 999999

	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 10, Multiplier: 3})
	got, err := l.Candidates(context.Background(), st, []int64{notFresh, missing, fresh[0], fresh[1]}, 0)
	if err != nil {
		t.Fatalf("取候选(不该报错): %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("Candidates 返回 %d 条, 期望 2(非 fresh 与不存在的都被跳过)", len(got))
	}
	gotSet := map[int64]bool{got[0]: true, got[1]: true}
	if !gotSet[fresh[0]] || !gotSet[fresh[1]] {
		t.Errorf("候选 = %v, 期望含两个 fresh 号 %v", got, fresh)
	}
	if gotSet[notFresh] {
		t.Error("非 fresh 的号进了候选 —— 它已经不可领用")
	}
}

// ---- T2.8 ----

// T2.8 调用方给了更小的 max ⇒ 取更小的那个上界。
//
// ⚠️ 两个上界取小的那个(L10):max 是调度器的 MaxCandidates 旋钮。
func TestLoader_RespectsMax(t *testing.T) {
	st := newStore(t)
	seedAccounts(t, st, make([]int, 40))

	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 10, Multiplier: 3}) // 窗口 30
	got, err := l.Candidates(context.Background(), st, nil, 5)
	if err != nil {
		t.Fatalf("取候选: %v", err)
	}
	if len(got) != 5 {
		t.Errorf("Candidates 返回 %d 条, 期望 5(max 更小,取小的那个上界)", len(got))
	}
}

// ---- T2.9 ----

// T2.9 运行时改并发 ⇒ **下一次取号**立刻按新窗口加载。
//
// ⚠️ 断言的是「同一个加载器实例的第二次调用」——
// 重建加载器也能过的话这条就没意义了。
func TestLoader_FollowsConcurrencyAtRuntime(t *testing.T) {
	st := newStore(t)
	seedAccounts(t, st, make([]int, 200))

	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 10, Multiplier: 3})
	first, err := l.Candidates(context.Background(), st, nil, 0)
	if err != nil {
		t.Fatalf("取候选: %v", err)
	}
	if len(first) != 30 {
		t.Fatalf("第一次取到 %d 条, 期望 30", len(first))
	}
	l.SetConcurrency(50)
	second, err := l.Candidates(context.Background(), st, nil, 0)
	if err != nil {
		t.Fatalf("取候选: %v", err)
	}
	if len(second) != 150 {
		t.Errorf("改并发后取到 %d 条, 期望 150(50×3)", len(second))
	}
}

// ---- T2.10 ----

// T2.10 调度器接上加载器 ⇒ **一次 ListAccounts 都不许调**,且能领到号。
//
// ⚠️ 这条钉的是「有界候选这条路真的接上了」:老路是 ListAccounts 全量。
// ⚠️ 顺带钉住 L4:调度器在**事务里**调候选源,候选源必须用事务绑定的那份 Store
// —— 若它拿自己那份去查,sqlite(连接池上限 1)会**死等** ⇒ 这条测试会**挂住**。
func TestScheduler_UsesCandidateSource(t *testing.T) {
	st := newStore(t)
	seedAccounts(t, st, []int{0, 0, 0})

	var listCalls int32
	cs := &countingStore{Store: st, listCalls: &listCalls}
	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 2, Multiplier: 3})
	sch := pool.NewScheduler(cs, pool.SchedulerOptions{Candidates: l})

	lease, err := sch.Acquire(context.Background(), nil)
	if err != nil {
		t.Fatalf("取号: %v", err)
	}
	if lease.Account.ID == 0 {
		t.Error("领到的账号 id = 0, 期望一个真账号")
	}
	if got := atomic.LoadInt32(&listCalls); got != 0 {
		t.Errorf("ListAccounts 被调用了 %d 次, 期望 0(接了候选源就不该全量载入)", got)
	}
}

// ---- T2.11 ----

// T2.11 **不接**候选源 ⇒ 仍然走老路(ListAccounts 被调用)。
//
// ⚠️ 断言的是「老行为一个字都没变」(L3 的向后兼容)。
// ⚠️ 计数必须包住 WithTx(见 countingStore)—— 否则计数永远是 0,这条恒真。
func TestScheduler_WithoutCandidateSourceKeepsLegacyPath(t *testing.T) {
	st := newStore(t)
	seedAccounts(t, st, []int{0, 0, 0})

	var listCalls int32
	cs := &countingStore{Store: st, listCalls: &listCalls}
	sch := pool.NewScheduler(cs, pool.SchedulerOptions{})

	lease, err := sch.Acquire(context.Background(), nil)
	if err != nil {
		t.Fatalf("取号: %v", err)
	}
	// ⚠️ 与 T2.10 对称:旧路也得**真领到号**,不能只是「没报错」。
	if lease.Account.ID == 0 {
		t.Error("领到的账号 id = 0, 期望一个真账号")
	}
	if got := atomic.LoadInt32(&listCalls); got < 1 {
		t.Errorf("ListAccounts 被调用了 %d 次, 期望 ≥ 1(不接候选源时必须保持老路)", got)
	}
}

// ---- T2.12 ----

// T2.12 调用方**没给存储句柄** ⇒ 返回错误(不 panic)。
//
// ⚠️ 钉住 loader.go 里 `st == nil` 那个分支 —— 没有它,调用方传 nil
// 会在 `st.ListCandidates` 上**空指针 panic**,而且 panic 会带走整个进程。
func TestLoader_NilStoreReturnsError(t *testing.T) {
	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 10, Multiplier: 3})

	// ⚠️ 传的是**接口的 nil**(不是某个具体类型的 nil 指针)——
	// 这才是调用方「忘了给句柄」的真实形态。
	ids, err := l.Candidates(context.Background(), nil, nil, 0)
	if err == nil {
		t.Fatalf("没有存储句柄时应当返回错误, 却成功了(返回 %d 条)", len(ids))
	}
	if ids != nil {
		t.Errorf("出错时不该返回候选, 却返回了 %v", ids)
	}
	// ⚠️ 错误文本要说清是**调用方**没给句柄 ——
	// 加载器按设计就没有存储层(L5),写成「加载器没有存储层」会让人以为加载器坏了。
	if !strings.Contains(err.Error(), "调用方") {
		t.Errorf("错误文本 = %q, 期望含「调用方」(文案要说清是调用方的锅)", err.Error())
	}
}

// ---- T2.13 ----

// T2.13 **点名路径不受 `Target()` 约束** —— 点名 50 个就返回 50 个。
//
// ⚠️ 这是把 L8/L10 的取舍**钉住**:点名路径**不是有界的**
// (L8 优先:点名的号必须能取到,哪怕它排在「最少使用」的前 N 条之外)。
//
// ⚠️ **反向的坑**:若哪天给点名路径也套上 Target() 约束,
// 点名的 50 个号会被**悄悄截成 30 个** ⇒ 调度器调不动后面 20 个号。
func TestLoader_RestrictIsNotBoundedByTarget(t *testing.T) {
	st := newStore(t)
	ids := seedAccounts(t, st, make([]int, 50))

	l := pool.NewLoader(pool.LoaderOptions{Concurrency: 10, Multiplier: 3})
	if got := l.Target(); got != 30 {
		t.Fatalf("Target() = %d, 期望 30(并发 10 × 倍数 3)", got)
	}

	got, err := l.Candidates(context.Background(), st, ids, 0)
	if err != nil {
		t.Fatalf("取候选: %v", err)
	}
	if len(got) != 50 {
		t.Errorf("点名 50 个却只返回 %d 条, 期望 50(点名路径只受 max 约束,不受 Target() 约束)", len(got))
	}
}

// ---- T2.14 ----

// T2.14 `Loader` **不许持有存储层** —— 用反射钉住 L5 的结构保证。
//
// ⚠️ L5 是本卡**最硬**的约束(L4 的死等就来自「顺手用了自己那份 store」),
// 而它只有结构保证、没有运行时表现 ⇒ 必须有一条自动化守卫。
//
// ⚠️ 断言两件事:
//   - 没有字段的类型**正好是** pool.Store(接口);
//   - 没有任何字段的类型**实现了** pool.Store(比如塞了个具体的 sqlite.Store)。
//
// ⚠️ 用 `(*pool.Loader)(nil)` 取类型而不是 `pool.Loader{}` ——
// 后者会**复制**一个含 sync.Mutex 的结构体 ⇒ `go vet` 的 copylocks 会报。
func TestLoader_DoesNotHoldStore(t *testing.T) {
	loaderType := reflect.TypeOf((*pool.Loader)(nil)).Elem()
	storeType := reflect.TypeOf((*pool.Store)(nil)).Elem()

	for i := 0; i < loaderType.NumField(); i++ {
		f := loaderType.Field(i)
		if f.Type == storeType {
			t.Errorf("Loader 有字段 %q 的类型是 pool.Store —— 加载器不许持有存储层(L5)", f.Name)
			continue
		}
		if f.Type.Implements(storeType) {
			t.Errorf("Loader 有字段 %q 的类型 %v 实现了 pool.Store —— 加载器不许持有存储层(L5)", f.Name, f.Type)
		}
	}
}
