package pool_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/sqlite"
)

// ⚠️ 本文件是 **package pool_test**(外部测试包)—— 同 package pool 的话
// import internal/pool/sqlite 会成 import cycle,包根本编译不过。
//
// ⚠️ 本文件是 P5-3 Task 2 的新用例(T53.16 ~ T53.19)
// ＋ **修复轮 1 的新用例(T53.27 ~ T53.29)**:
// 「巡检 worker 改成**先认领、后动手**」与「ctx 取消时归还 / 归还失败可见」的那几条断言。
// (T53.26 在**共享契约套件** internal/pool/pooltest/suite.go ——
//  Task 3 的 Postgres 实现也要跑它。)
//
// ⚠️ **既有的 refresh_test.go / expiry_test.go / quota_test.go 一个字都没改** ——
// 那些文件里的断言(尤其断言 rep.Candidates 的那几条)是本卡的**回归护栏**。
//
// ⚠️ 全程**不用 time.Sleep** —— 「等一会儿」一律靠**推注入的时钟**。
//
// ⚠️ 邮箱一律用占位值(xxx@example.invalid)—— 测试里绝不能出现真实邮箱。
//
// ⚠️ 本卡**不发任何网络请求**:续期器是注入的假实现(pool.TokenRefresher),全部离线。

// maintBaseTime 是本文件里固定「现在」的基准时刻(整秒、UTC)。
var maintBaseTime = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// newAdvanceableStore 开一个**时钟可推进**的库,返回 (store, now, advance)。
//
// ⚠️ **为什么要有它** —— 现有夹具(newQuotaStore / newExpiryStore)的时钟是**固定**的
// ⇒ 「租约过期了」这类场景造不出来 ⇒ 只能靠**推注入的时钟**。
//
// ⚠️ **存储层与 worker 必须共用同一个「现在」** ⇒ 推一次两边一起动
// (now 同时喂给 sqlite.WithClock 与 worker 的 Options.Now)。
func newAdvanceableStore(t *testing.T, base time.Time) (*sqlite.Store, func() time.Time, func(time.Duration)) {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "t.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	var mu sync.Mutex
	cur := base
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	}
	advance := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		cur = cur.Add(d)
	}
	st, err := sqlite.Open(dsn, sqlite.WithClock(now))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, now, advance
}

// stealStore 是「认领之后立刻把租约抢走」的假存储层。
//
// ⚠️ 它**内嵌** pool.Store(未覆写的方法全部转给真库),
// 只覆写 ClaimForMaintenance / ClaimForMaintenanceIDs(认领成功之后立刻抢走租约)
// 与 WithTx(把假 Store 传进事务回调)。
//
// ⚠️ **WithTx 必须覆写** —— worker 在事务里调的是**事务绑定的那份 Store**,
// 不覆写的话事务里拿到的还是真库 ⇒ 抢走租约的动作发生在事务外 ⇒ **守卫测不到**。
type stealStore struct {
	pool.Store
	// steal 在认领成功之后被调用;ids 是刚认领到的那些账号 id。
	steal func(ctx context.Context, ids []int64)
}

// ClaimForMaintenance 认领之后立刻抢走租约。
func (s *stealStore) ClaimForMaintenance(ctx context.Context, statuses []pool.Status, limit int, ttl time.Duration) ([]pool.Lease, error) {
	leases, err := s.Store.ClaimForMaintenance(ctx, statuses, limit, ttl)
	if err != nil {
		return nil, err
	}
	if s.steal != nil {
		s.steal(ctx, leaseIDs(leases))
	}
	return leases, nil
}

// ClaimForMaintenanceIDs 认领之后立刻抢走租约。
func (s *stealStore) ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]pool.Lease, error) {
	leases, err := s.Store.ClaimForMaintenanceIDs(ctx, ids, ttl)
	if err != nil {
		return nil, err
	}
	if s.steal != nil {
		s.steal(ctx, leaseIDs(leases))
	}
	return leases, nil
}

// WithTx 把事务绑定的那份 Store 也包一层假 Store。
func (s *stealStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return s.Store.WithTx(ctx, func(tx pool.Store) error {
		return fn(&stealStore{Store: tx, steal: s.steal})
	})
}

// leaseIDs 把一次认领结果里的账号 id 摘出来。
func leaseIDs(leases []pool.Lease) []int64 {
	out := make([]int64, 0, len(leases))
	for _, l := range leases {
		out = append(out, l.Account.ID)
	}
	return out
}

// ---- T53.16 ~ T53.19:worker 的「先认领、后动手」 ----

// T53.16:续期 worker **认领不到就不许续期**。
//
// ⚠️ 这是本用例的牙:号已经被**另一个节点**认领走了(维护租约在它手上)
// ⇒ 我们这轮一个号都认领不到 ⇒ **续期器一次都不该被调用**
// ⇒ 续期会**轮换 refresh_token** ⇒ 抢着续就是**把好号作废**。
func TestRefreshWorkerClaimsBeforeRefreshing(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:        "t5316@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	// ⚠️ **先**用维护认领把它领走 —— 模拟「另一个节点已经认领了它」。
	claims, err := st.ClaimForMaintenance(context.Background(), []pool.Status{pool.StatusNeedRefresh}, 10, pool.RefreshMaintenanceTTL)
	if err != nil {
		t.Fatalf("认领维护租约: %v", err)
	}
	if len(claims) != 1 {
		t.Fatalf("另一个节点的认领数 = %d,想要 1", len(claims))
	}

	f := &fakeRefresher{}
	w := pool.NewRefreshWorker(st, f, pool.RefreshWorkerOptions{Now: now})
	rep, err := w.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	// ⚠️ **这是本用例的牙** —— 认领不到 ⇒ 续期器一次都不许被调。
	if f.calls != 0 {
		t.Errorf("续期器被调用了 %d 次,想要 0(认领不到就不许续期 —— 续期会轮换 refresh_token)", f.calls)
	}
	// ⚠️ 状态与凭据一个字节都不许变。
	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusNeedRefresh {
		t.Errorf("status=%q,想要 %q(认领不到就不许动它)", acc.Status, pool.StatusNeedRefresh)
	}
	if acc.AccessToken != "old-access-token" || acc.RefreshToken != "old-refresh-token" {
		t.Errorf("token 被换了:access=%q refresh=%q", acc.AccessToken, acc.RefreshToken)
	}
	// ⚠️ **报告里的 Candidates 现在 = 真正认领到的条数** ⇒ 我们一个号都没认领到。
	if rep.Candidates != 0 {
		t.Errorf("Candidates=%d,想要 0(我们一个号都没认领到)", rep.Candidates)
	}
	if rep.Refreshed != 0 || rep.Dead != 0 || rep.Failed != 0 {
		t.Errorf("报告不对: Refreshed=%d Dead=%d Failed=%d,想要 0 0 0", rep.Refreshed, rep.Dead, rep.Failed)
	}
}

// T53.17:续期 worker 判死**必须核对维护租约**。
//
// ⚠️ 抢走租约发生在**认领之后** ⇒ 续期器**会被调用 1 次**(这是对的:
//
//	我们确实动手了)⇒ 但**不许判死** —— 那个号已经不是我们的了。
func TestRefreshWorkerMarkDeadChecksMaintenanceLease(t *testing.T) {
	st, now, advance := newAdvanceableStore(t, maintBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:        "t5317@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	ss := &stealStore{
		Store: st,
		steal: func(ctx context.Context, ids []int64) {
			// ⚠️ **抢走租约的唯一允许做法** —— 把注入的时钟推过 TTL ⇒ 原租约过期
			// ⇒ 再认领一次 ⇒ 租约令牌换了人(不许直接改库)。
			advance(2 * pool.RefreshMaintenanceTTL)
			taken, err := st.ClaimForMaintenanceIDs(ctx, ids, pool.RefreshMaintenanceTTL)
			if err != nil {
				t.Errorf("抢走维护租约: %v", err)
				return
			}
			if len(taken) != len(ids) {
				t.Errorf("抢走维护租约的条数 = %d,想要 %d", len(taken), len(ids))
			}
		},
	}

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{Dead: true, Reason: "refresh_token_invalidated"}, nil
	}}
	w := pool.NewRefreshWorker(ss, f, pool.RefreshWorkerOptions{Now: now})
	rep, err := w.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	// ⚠️ 抢走发生在**认领之后** ⇒ 续期器**会被调用 1 次**(这是对的)。
	if f.calls != 1 {
		t.Errorf("续期器被调用了 %d 次,想要 1(抢走租约发生在认领之后)", f.calls)
	}

	// ⚠️ **这是本用例的牙** —— 租约已经不是我们的了 ⇒ **不许判死**。
	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusNeedRefresh {
		t.Errorf("status=%q,想要 %q(租约被抢走了就不许判死)", acc.Status, pool.StatusNeedRefresh)
	}
	// ⚠️ **新 token 不许落库** —— 判死这条路不换 token,但整条路都得核对租约。
	if acc.RefreshToken != "old-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q", acc.RefreshToken, "old-refresh-token")
	}
	if acc.AccessToken != "old-access-token" {
		t.Errorf("access_token=%q,想要 %q", acc.AccessToken, "old-access-token")
	}

	// ⚠️ **ErrLeaseLost 不算失败** —— 归入 Skipped。
	if rep.Dead != 0 {
		t.Errorf("Dead=%d,想要 0(不许判死别人的号)", rep.Dead)
	}
	if rep.Failed != 0 {
		t.Errorf("Failed=%d,想要 0(租约被抢走是正常的并发现象,不是失败)", rep.Failed)
	}
	if rep.Skipped != 1 {
		t.Errorf("Skipped=%d,想要 1(租约被抢走 ⇒ 跳过)", rep.Skipped)
	}
}

// T53.18:到期扫描器**按 id 认领**,不许按状态。
//
// ⚠️ 两个号**状态完全一样**(都是 cooldown),差别只在 StatusUntil:
//   - notYet:**先插** ⇒ id 更小 ⇒ StatusUntil 在**未来**;
//   - expired:**后插** ⇒ StatusUntil 在**过去**。
//
// ⇒ 扫描器 Limit=1 ⇒ ListExpired 只给出 expired;
// ⇒ 若实现用「按状态认领」,它会按 id 升序领到 **notYet**
// ⇒ **真到期的那个号永远轮不到**(饥饿)⇒ 这条断言会红。
func TestExpiryScannerClaimsOnlyExpiredIDs(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	notYet := insertAccount(t, st, pool.Account{
		Email:       "t5318-notyet@example.invalid",
		Status:      pool.StatusCooldown,
		StatusUntil: maintBaseTime.Add(time.Hour),
	})
	expired := insertAccount(t, st, pool.Account{
		Email:       "t5318-expired@example.invalid",
		Status:      pool.StatusCooldown,
		StatusUntil: maintBaseTime.Add(-time.Minute),
	})
	// ⚠️ **插入顺序很重要** —— 按 id 升序的认领会先领到 notYet ⇒ 饥饿才能被观察到。
	if notYet >= expired {
		t.Fatalf("id 顺序不对:notYet=%d,expired=%d(必须 notYet 更小)", notYet, expired)
	}

	sc := pool.NewExpiryScanner(st, pool.ExpiryScannerOptions{Now: now, Limit: 1})
	rep, err := sc.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	// ⚠️ **这是本用例的牙** —— 真到期的那个号必须被回池。
	acc, err := st.GetAccount(context.Background(), expired)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("到期的号 status=%q,想要 %q(按 id 认领 ⇒ 它必须被回池)", acc.Status, pool.StatusFresh)
	}
	// ⚠️ 没到期的那一个**不许动**。
	acc, err = st.GetAccount(context.Background(), notYet)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusCooldown {
		t.Errorf("没到期的号 status=%q,想要 %q(没到期就不许动)", acc.Status, pool.StatusCooldown)
	}

	if rep.Recovered != 1 {
		t.Errorf("Recovered=%d,想要 1", rep.Recovered)
	}
	if rep.Candidates != 1 {
		t.Errorf("Candidates=%d,想要 1(真正认领到的条数)", rep.Candidates)
	}
}

// T53.19:到期回池**必须带维护租约守卫**落状态。
//
// ⚠️ 抢走租约发生在**认领之后**(stealStore 覆写的是**认领方法**)
// ⇒ 到期回池那一步的租约令牌已经对不上 ⇒ **一个字都不许写**
// ⇒ 号**不许变成 fresh**(变成 fresh 就意味着「可以被领用了」)。
func TestExpiryScannerRecoverUsesGuardedStatus(t *testing.T) {
	st, now, advance := newAdvanceableStore(t, maintBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:       "t5319@example.invalid",
		Status:      pool.StatusCooldown,
		StatusUntil: maintBaseTime.Add(-time.Minute),
	})

	ss := &stealStore{
		Store: st,
		steal: func(ctx context.Context, ids []int64) {
			advance(2 * pool.ExpiryMaintenanceTTL)
			taken, err := st.ClaimForMaintenanceIDs(ctx, ids, pool.ExpiryMaintenanceTTL)
			if err != nil {
				t.Errorf("抢走维护租约: %v", err)
				return
			}
			if len(taken) != len(ids) {
				t.Errorf("抢走维护租约的条数 = %d,想要 %d", len(taken), len(ids))
			}
		},
	}

	sc := pool.NewExpiryScanner(ss, pool.ExpiryScannerOptions{Now: now})
	rep, err := sc.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	// ⚠️ **这是本用例的牙** —— 租约被抢走 ⇒ 不许回池。
	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusCooldown {
		t.Errorf("status=%q,想要 %q(租约被抢走了就不许回池 —— 回池 = 号可被领用)", acc.Status, pool.StatusCooldown)
	}
	if rep.Recovered != 0 {
		t.Errorf("Recovered=%d,想要 0", rep.Recovered)
	}
}

// ---- 修复轮 1(2026-12-04):T53.27 ~ T53.29 ----

// cancelAfterTxStore 是「第一个账号处理完之后就取消 ctx」的假存储层。
//
// ⚠️ **为什么在 WithTx 里取消** —— 取消必须发生在**第一个账号彻底处理完之后**
//
//	(它的租约已被 SetStatusGuarded 消费)⇒ 若在续期器里取消,
//	第一个账号自己的事务也会跟着失败 ⇒ 「第一个账号已被处理」这条断言就不成立。
//
// ⚠️ **必须覆写 WithTx** —— worker 在事务里调的是**事务绑定的那份 Store**。
type cancelAfterTxStore struct {
	pool.Store
	// cancel 是取消用的函数;nil = 不取消。
	cancel context.CancelFunc
	// fired 保证**只取消一次**(第一个账号的事务之后)。
	fired bool
}

// WithTx 跑完事务(成功之后)就取消 ctx。
func (s *cancelAfterTxStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	err := s.Store.WithTx(ctx, fn)
	if err == nil && s.cancel != nil && !s.fired {
		s.fired = true
		s.cancel()
	}
	return err
}

// T53.27:ctx 取消时,**本批还没处理的 claim 全部归还**。
//
// ⚠️ **一次认领 ⇒ 恰好一次收尾** —— 旧实现(ctx 取消就直接 return)会让那些租约
//
//	既不归还、也不被 SetStatusGuarded 消费 ⇒ 号滞留到 TTL(20 分钟)才释放。
//
// ⚠️ **归还要用不被取消的 ctx** —— 用已取消的 ctx 归还 ⇒ ReleaseMaintenance
//
//	自己就立刻失败 ⇒ **归还等于没做** ⇒ 这条用例的「再认领」那步会红。
func TestRefreshWorkerReleasesUnprocessedClaimsOnCancel(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	ids := make([]int64, 0, 3)
	for i := 0; i < 3; i++ {
		ids = append(ids, insertAccount(t, st, pool.Account{
			Email:        fmt.Sprintf("t5327-%d@example.invalid", i),
			Status:       pool.StatusNeedRefresh,
			AccessToken:  "old-access-token",
			RefreshToken: "old-refresh-token",
		}))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ss := &cancelAfterTxStore{Store: st, cancel: cancel}

	f := &fakeRefresher{}
	w := pool.NewRefreshWorker(ss, f, pool.RefreshWorkerOptions{Now: now})
	rep, err := w.Sweep(ctx)

	// ⚠️ **取消仍然要往上传** —— 不许把取消吞掉(调用方要靠它知道 worker 停了)。
	if err == nil {
		t.Fatal("Sweep 的错误 = nil,想要 ctx.Err()(取消仍然要往上传)")
	}
	if !errors.Is(err, ctx.Err()) {
		t.Errorf("Sweep 的错误 = %v,想要 %v", err, ctx.Err())
	}

	// ⚠️ **第一个账号已被处理** —— 续期成功 ⇒ 它的租约已被 SetStatusGuarded **消费**
	//   ⇒ 状态回到 fresh。
	acc, err := st.GetAccount(context.Background(), ids[0])
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("第一个账号 status=%q,想要 %q(它已经被处理完了)", acc.Status, pool.StatusFresh)
	}
	if rep.Refreshed != 1 {
		t.Errorf("Refreshed=%d,想要 1(只有第一个账号被处理了)", rep.Refreshed)
	}

	// ⚠️ **这是本用例的牙** —— 第二、三个账号的租约**已被归还**
	//   ⇒ 立刻就能被再次认领(租约两列已被清空)。
	again, err := st.ClaimForMaintenanceIDs(context.Background(), ids[1:], pool.RefreshMaintenanceTTL)
	if err != nil {
		t.Fatalf("再认领第二、三个账号: %v", err)
	}
	if len(again) != 2 {
		t.Errorf("再认领数 = %d,想要 2(未处理的 claim 必须被归还 ⇒ 立刻能再认领)", len(again))
	}

	// ⚠️ **状态一个字都不许动** —— 归还的是租约,不是状态。
	for _, id := range ids[1:] {
		acc, err := st.GetAccount(context.Background(), id)
		if err != nil {
			t.Fatalf("GetAccount: %v", err)
		}
		if acc.Status != pool.StatusNeedRefresh {
			t.Errorf("未处理的账号 status=%q,想要 %q(id=%d)", acc.Status, pool.StatusNeedRefresh, id)
		}
	}
}

// claimSpyStore 是「记下认领请求」的假存储层。
//
// ⚠️ **为什么需要它** —— 「续期器一次都没被调用」这条断言**咬不住**:
//
//	旧实现(先无条件认领、再在 refreshOne 里跳过)同样不会调续期器
//	⇒ 差别只在**有没有发起认领** ⇒ 必须把「认领请求」记下来。
type claimSpyStore struct {
	pool.Store
	// claimed 是被要求认领的账号 id(按请求顺序)。
	claimed []int64
}

// ClaimForMaintenanceIDs 记下认领请求,再转给真库。
func (s *claimSpyStore) ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]pool.Lease, error) {
	s.claimed = append(s.claimed, ids...)
	return s.Store.ClaimForMaintenanceIDs(ctx, ids, ttl)
}

// T53.28:`RefreshOne` 对**不是 need_refresh** 的号**不续期、也不认领**。
//
// ⚠️ **为什么必须钉住「不认领」** —— 认领面过宽 ⇒ 一个 dead / cooldown / **in_use** 的号
//
//	也会被认领 ⇒ 归还时清空租约两列 ⇒ 在途请求的号停在 in_use + lease_expires_at IS NULL
//	⇒ ReclaimExpiredLeases 永远收不回来 ⇒ **号永久退出池子**。
//
// ⚠️ **返回值语义不许变** —— 「它现在是不是 fresh」⇒ 对 cooldown / dead 都是 false。
func TestRefreshOneSkipsNonNeedRefreshAccounts(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	idA := insertAccount(t, st, pool.Account{
		Email:        "t5328-a@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})
	idB := insertAccount(t, st, pool.Account{
		Email:        "t5328-b@example.invalid",
		Status:       pool.StatusCooldown,
		AccessToken:  "keep-access-token",
		RefreshToken: "keep-refresh-token",
	})
	idC := insertAccount(t, st, pool.Account{
		Email:        "t5328-c@example.invalid",
		Status:       pool.StatusDead,
		AccessToken:  "keep-access-token",
		RefreshToken: "keep-refresh-token",
	})

	f := &fakeRefresher{}
	spy := &claimSpyStore{Store: st}
	w := pool.NewRefreshWorker(spy, f, pool.RefreshWorkerOptions{Now: now})

	// 点名一个 cooldown 的号 ⇒ 什么都不做。
	ok, err := w.RefreshOne(context.Background(), idB)
	if err != nil {
		t.Fatalf("RefreshOne(cooldown): %v", err)
	}
	if ok {
		t.Error("点名一个 cooldown 的号,返回值应该是 false(它不在池子里)")
	}

	// 点名一个 dead 的号 ⇒ 什么都不做。
	ok, err = w.RefreshOne(context.Background(), idC)
	if err != nil {
		t.Fatalf("RefreshOne(dead): %v", err)
	}
	if ok {
		t.Error("点名一个 dead 的号,返回值应该是 false(它不在池子里)")
	}

	// ⚠️ **这是本用例的牙之一** —— 续期器一个都不许被调用。
	if f.calls != 0 {
		t.Errorf("续期器被调用了 %d 次,想要 0(不是 need_refresh 的号不该续)", f.calls)
	}
	// ⚠️ **这是本用例的牙之二** —— **连认领都不许发起**
	//   (认了再归还 ⇒ 可能毁掉在途请求的号 ⇒ **号永久退出池子**)。
	if len(spy.claimed) != 0 {
		t.Errorf("发起了认领请求 %v,想要 0(不是 need_refresh 的号一律不许认领)", spy.claimed)
	}
	// ⚠️ 状态与凭据一个字节都不许变。
	accB, err := st.GetAccount(context.Background(), idB)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if accB.AccessToken != "keep-access-token" || accB.RefreshToken != "keep-refresh-token" {
		t.Errorf("token 被换了:access=%q refresh=%q(id=%d)", accB.AccessToken, accB.RefreshToken, idB)
	}
	if accB.Status != pool.StatusCooldown {
		t.Errorf("cooldown 的号 status=%q,想要 %q", accB.Status, pool.StatusCooldown)
	}
	accC, err := st.GetAccount(context.Background(), idC)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if accC.AccessToken != "keep-access-token" || accC.RefreshToken != "keep-refresh-token" {
		t.Errorf("token 被换了:access=%q refresh=%q(id=%d)", accC.AccessToken, accC.RefreshToken, idC)
	}
	if accC.Status != pool.StatusDead {
		t.Errorf("dead 的号 status=%q,想要 %q", accC.Status, pool.StatusDead)
	}

	// ⚠️ **不许把正常的续期路径一起改坏了** —— 点名一个 need_refresh 的号 ⇒ 续期器被调 1 次。
	ok, err = w.RefreshOne(context.Background(), idA)
	if err != nil {
		t.Fatalf("RefreshOne(need_refresh): %v", err)
	}
	if !ok {
		t.Error("点名一个 need_refresh 的号,续期成功后返回值应该是 true")
	}
	if f.calls != 1 {
		t.Errorf("续期器被调用了 %d 次,想要 1(正常的续期路径不许被改坏)", f.calls)
	}
	if len(spy.claimed) != 1 || spy.claimed[0] != idA {
		t.Errorf("发起的认领请求 = %v,想要恰好 [%d]", spy.claimed, idA)
	}
}

// releaseFailStore 是「归还维护租约必定失败」的假存储层。
//
// ⚠️ **只覆写 ReleaseMaintenance** —— 其余方法全部转给真库。
//
// ⚠️ **mutate 在认领之后改状态** —— 模拟「另一个节点把这个号抢走了」
//
//	⇒ worker 在事务里重读时状态已经不是 need_refresh ⇒ 走**跳过**那条路
//	⇒ 跳过这条路**要归还租约** ⇒ 归还失败必须看得见。
type releaseFailStore struct {
	pool.Store
	// relErr 是 ReleaseMaintenance 一律返回的错误。
	relErr error
	// mutate 在认领成功之后被调用;ids 是刚认领到的那些账号 id。
	mutate func(ctx context.Context, ids []int64)
}

// ClaimForMaintenance 认领之后立刻改状态。
func (s *releaseFailStore) ClaimForMaintenance(ctx context.Context, statuses []pool.Status, limit int, ttl time.Duration) ([]pool.Lease, error) {
	leases, err := s.Store.ClaimForMaintenance(ctx, statuses, limit, ttl)
	if err != nil {
		return nil, err
	}
	if s.mutate != nil {
		s.mutate(ctx, leaseIDs(leases))
	}
	return leases, nil
}

// ClaimForMaintenanceIDs 认领之后立刻改状态(**到期扫描器**走的是这一条)。
func (s *releaseFailStore) ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]pool.Lease, error) {
	leases, err := s.Store.ClaimForMaintenanceIDs(ctx, ids, ttl)
	if err != nil {
		return nil, err
	}
	if s.mutate != nil {
		s.mutate(ctx, leaseIDs(leases))
	}
	return leases, nil
}

// ReleaseMaintenance 一律返回 relErr(模拟写库失败)。
func (s *releaseFailStore) ReleaseMaintenance(ctx context.Context, token string) error {
	return s.relErr
}

// T53.29:归还失败**不被静默吞掉**。
//
// ⚠️ **不可观测比失败更糟** —— 旧实现 `_ = ReleaseMaintenance(...)` 把**所有**错误都吞了
//
//	⇒ 存储抖动时号在 need_refresh 里卡 20 分钟,而报告里 `Failed=0`、`Failures` 为空
//	⇒ 运维看不出「号为什么没被续」。
//
// ⚠️ **ErrLeaseLost 仍然只算 Skipped** —— 那是正常的并发现象(租约已被别人接管),
//
//	**不许**被这条修复改坏(简报 §4.0 的规则二)。
func TestRefreshWorkerCountsReleaseFailure(t *testing.T) {
	// 场景:一个 need_refresh 的号;认领之后被「另一个节点」改成 in_use
	//       ⇒ worker 走**跳过**那条路 ⇒ 那条路要归还租约。
	run := func(t *testing.T, relErr error) (pool.RefreshSweepReport, int64) {
		t.Helper()
		st, now, _ := newAdvanceableStore(t, maintBaseTime)
		id := insertAccount(t, st, pool.Account{
			Email:        "t5329@example.invalid",
			Status:       pool.StatusNeedRefresh,
			AccessToken:  "old-access-token",
			RefreshToken: "old-refresh-token",
		})
		ss := &releaseFailStore{
			Store:  st,
			relErr: relErr,
			mutate: func(ctx context.Context, ids []int64) {
				for _, id := range ids {
					// ⚠️ 改成 in_use —— SetStatus 对 in_use **保留租约两列**
					//   (M82:离开 in_use 才清)⇒ 那把维护租约还在我们手上
					//   ⇒ 这次归还**真的要还** ⇒ 它的失败才有意义。
					if err := st.SetStatus(ctx, id, pool.StatusInUse, time.Time{}, "被别的节点领走了"); err != nil {
						t.Errorf("改状态: %v", err)
					}
				}
			},
		}
		f := &fakeRefresher{}
		w := pool.NewRefreshWorker(ss, f, pool.RefreshWorkerOptions{Now: now})
		rep, err := w.Sweep(context.Background())
		if err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		return rep, id
	}

	t.Run("写库失败 ⇒ 计入 Failed 并进失败明细", func(t *testing.T) {
		rep, id := run(t, errors.New("写库失败"))

		// ⚠️ **这是本用例的牙** —— 归还失败必须看得见。
		if rep.Failed != 1 {
			t.Errorf("Failed=%d,想要 1(归还失败必须计入 Failed)", rep.Failed)
		}
		if len(rep.Failures) != 1 {
			t.Fatalf("失败明细条数 = %d,想要 1", len(rep.Failures))
		}
		// ⚠️ **失败明细里要有这个账号的 id**。
		if rep.Failures[0].ID != id {
			t.Errorf("失败明细里的账号 id = %d,想要 %d", rep.Failures[0].ID, id)
		}
		// ⚠️ **失败明细里不许有凭据** —— token / 邮箱一个字都不许出现。
		for _, bad := range []string{"old-access-token", "old-refresh-token", "t5329@example.invalid"} {
			if strings.Contains(rep.Failures[0].Reason, bad) {
				t.Errorf("失败明细里出现了凭据 %q: %q", bad, rep.Failures[0].Reason)
			}
		}
		if !strings.Contains(rep.Failures[0].Reason, "归还维护租约失败") {
			t.Errorf("失败明细 = %q,想要提到「归还维护租约失败」", rep.Failures[0].Reason)
		}
	})

	t.Run("ErrLeaseLost ⇒ 仍然只算 Skipped", func(t *testing.T) {
		rep, _ := run(t, pool.ErrLeaseLost)
		if rep.Failed != 0 {
			t.Errorf("Failed=%d,想要 0(ErrLeaseLost 是正常的并发现象,不算失败)", rep.Failed)
		}
		if rep.Skipped != 1 {
			t.Errorf("Skipped=%d,想要 1(ErrLeaseLost ⇒ 跳过)", rep.Skipped)
		}
		if len(rep.Failures) != 0 {
			t.Errorf("失败明细 = %v,想要空", rep.Failures)
		}
	})
}

// ---- 到期扫描器的同款覆盖(**不占 T53 编号**) ----
//
// ⚠️ **为什么不占编号** —— T53.20~T53.25 归 Task 4/5、T53.26~T53.29 归本轮
//   ⇒ 多占一个编号会和后面的 Task 撞车 ⇒ 这里只用名字。
//
// ⚠️ **为什么还要写** —— I-1 / I-3 在 **expiry.go** 里也有一份同形的代码
//   ⇒ 没有用例的话,那两份改动就是**没人验证过的代码**。

// TestExpiryScannerReleasesUnprocessedClaimsOnCancel 是 T53.27 的**到期扫描器同款**。
//
// ⚠️ **一次认领 ⇒ 恰好一次收尾** —— ctx 取消时,本批还没处理的 claim 必须被归还
//
//	(否则那些租约挂到 TTL(2 分钟)才释放)。
func TestExpiryScannerReleasesUnprocessedClaimsOnCancel(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	ids := make([]int64, 0, 3)
	for i := 0; i < 3; i++ {
		ids = append(ids, insertAccount(t, st, pool.Account{
			Email:       fmt.Sprintf("expiry-cancel-%d@example.invalid", i),
			Status:      pool.StatusCooldown,
			StatusUntil: maintBaseTime.Add(-time.Minute),
		}))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ss := &cancelAfterTxStore{Store: st, cancel: cancel}

	sc := pool.NewExpiryScanner(ss, pool.ExpiryScannerOptions{Now: now})
	rep, err := sc.Sweep(ctx)

	if err == nil {
		t.Fatal("Sweep 的错误 = nil,想要 ctx.Err()(取消仍然要往上传)")
	}
	if !errors.Is(err, ctx.Err()) {
		t.Errorf("Sweep 的错误 = %v,想要 %v", err, ctx.Err())
	}
	if rep.Recovered != 1 {
		t.Errorf("Recovered=%d,想要 1(只有第一个账号被处理了)", rep.Recovered)
	}

	// ⚠️ **第一个账号已被回池**。
	acc, err := st.GetAccount(context.Background(), ids[0])
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("第一个账号 status=%q,想要 %q(它已经被回池了)", acc.Status, pool.StatusFresh)
	}

	// ⚠️ **这是本用例的牙** —— 后两个账号的租约**已被归还** ⇒ 立刻能再认领。
	again, err := st.ClaimForMaintenanceIDs(context.Background(), ids[1:], pool.ExpiryMaintenanceTTL)
	if err != nil {
		t.Fatalf("再认领后两个账号: %v", err)
	}
	if len(again) != 2 {
		t.Errorf("再认领数 = %d,想要 2(未处理的 claim 必须被归还 ⇒ 立刻能再认领)", len(again))
	}
	// ⚠️ **状态一个字都不许动**。
	for _, id := range ids[1:] {
		acc, err := st.GetAccount(context.Background(), id)
		if err != nil {
			t.Fatalf("GetAccount: %v", err)
		}
		if acc.Status != pool.StatusCooldown {
			t.Errorf("未处理的账号 status=%q,想要 %q(id=%d)", acc.Status, pool.StatusCooldown, id)
		}
	}
}

// TestExpiryScannerCountsReleaseFailure 是 T53.29 的**到期扫描器同款**。
//
// ⚠️ 归还失败(写库失败)必须**看得见** —— 计入 Failed + 进失败明细(带账号 id)。
func TestExpiryScannerCountsReleaseFailure(t *testing.T) {
	run := func(t *testing.T, relErr error) (pool.ExpirySweepReport, int64) {
		t.Helper()
		st, now, _ := newAdvanceableStore(t, maintBaseTime)
		id := insertAccount(t, st, pool.Account{
			Email:       "expiry-release@example.invalid",
			Status:      pool.StatusCooldown,
			StatusUntil: maintBaseTime.Add(-time.Minute),
		})
		ss := &releaseFailStore{
			Store:  st,
			relErr: relErr,
			mutate: func(ctx context.Context, ids []int64) {
				for _, id := range ids {
					// ⚠️ 改成 in_use —— 事务里重读时状态已经不是「自带到期时间」的那几种
					//   ⇒ 状态机返回 ErrIllegalTransition ⇒ 走**跳过**那条路
					//   ⇒ 那条路**要归还租约** ⇒ 归还失败必须看得见。
					if err := st.SetStatus(ctx, id, pool.StatusInUse, time.Time{}, "被别的节点领走了"); err != nil {
						t.Errorf("改状态: %v", err)
					}
				}
			},
		}
		sc := pool.NewExpiryScanner(ss, pool.ExpiryScannerOptions{Now: now})
		rep, err := sc.Sweep(context.Background())
		if err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		return rep, id
	}

	t.Run("写库失败 ⇒ 计入 Failed 并进失败明细", func(t *testing.T) {
		rep, id := run(t, errors.New("写库失败"))
		if rep.Failed != 1 {
			t.Errorf("Failed=%d,想要 1(归还失败必须计入 Failed)", rep.Failed)
		}
		if len(rep.Failures) != 1 {
			t.Fatalf("失败明细条数 = %d,想要 1", len(rep.Failures))
		}
		if rep.Failures[0].ID != id {
			t.Errorf("失败明细里的账号 id = %d,想要 %d", rep.Failures[0].ID, id)
		}
		// ⚠️ **失败明细里不许有凭据**。
		for _, bad := range []string{"test-access-token", "test-refresh-token", "expiry-release@example.invalid"} {
			if strings.Contains(rep.Failures[0].Reason, bad) {
				t.Errorf("失败明细里出现了凭据 %q: %q", bad, rep.Failures[0].Reason)
			}
		}
		if !strings.Contains(rep.Failures[0].Reason, "归还维护租约失败") {
			t.Errorf("失败明细 = %q,想要提到「归还维护租约失败」", rep.Failures[0].Reason)
		}
	})

	t.Run("ErrLeaseLost ⇒ 仍然只算 Skipped", func(t *testing.T) {
		rep, _ := run(t, pool.ErrLeaseLost)
		if rep.Failed != 0 {
			t.Errorf("Failed=%d,想要 0(ErrLeaseLost 是正常的并发现象,不算失败)", rep.Failed)
		}
		if rep.Skipped != 1 {
			t.Errorf("Skipped=%d,想要 1(ErrLeaseLost ⇒ 跳过)", rep.Skipped)
		}
		if len(rep.Failures) != 0 {
			t.Errorf("失败明细 = %v,想要空", rep.Failures)
		}
	})
}

// ---- 修复轮 2(2026-12-04):T53.30 ----

// T53.30:ctx 在**处理某个号的过程中**被取消 ⇒ 那个号的租约仍被归还。
//
// ⚠️ **与 T53.27 的区别** —— T53.27 的取消点落在「一号处理完、二号未处理」**之间**
//
//	⇒ 它验的是**批量**路径(releaseClaims);本条的取消点落在「**某个号正在处理时**」
//	⇒ 它验的是**单条**归还路径(releaseClaim)。
//
// ⚠️ **取消点不许用 time.Sleep** —— 用「**调用发生的那一刻**」来取消:
//
//	假续期器被调用的那一刻 ⇒ 租约**已经盖上**、状态**还没落**、租约**还没归还**
//	⇒ 正是「一次认领 ⇒ 恰好一次收尾」最脆的那个窗口。
//
// ⚠️ **这条用例同时钉住「单条归还要用不被取消的 ctx」** —— 若实现拿已取消的 ctx 去归还,
//
//	`database/sql` 的 ctx 检查会直接把它拒掉 ⇒ 归还失败 ⇒ 下面的「再认领」那步就红。
func TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	ids := make([]int64, 0, 2)
	for i := 0; i < 2; i++ {
		ids = append(ids, insertAccount(t, st, pool.Account{
			Email:        fmt.Sprintf("t5330-%d@example.invalid", i),
			Status:       pool.StatusNeedRefresh,
			AccessToken:  "old-access-token",
			RefreshToken: "old-refresh-token",
		}))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// ⚠️ **取消点落在「续期器被调用的那一刻」** —— 此刻第一个号的租约已经盖上,
	//   而状态还没落、租约还没归还 ⇒ 正是那个最脆的窗口。
	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		cancel()
		// ⚠️ 系统级失败(不是账号侧的终态)⇒ worker 走「归还租约」那条路。
		return pool.RefreshOutcome{}, errors.New("上游续期失败")
	}}

	w := pool.NewRefreshWorker(st, f, pool.RefreshWorkerOptions{Now: now})
	rep, err := w.Sweep(ctx)

	// ⚠️ **取消仍然要往上传** —— 不许把取消吞掉(调用方要靠它知道 worker 停了)。
	if err == nil {
		t.Fatal("Sweep 的错误 = nil,想要 ctx.Err()(取消仍然要往上传)")
	}
	if !errors.Is(err, ctx.Err()) {
		t.Errorf("Sweep 的错误 = %v,想要 %v", err, ctx.Err())
	}
	// ⚠️ **续期器只被调了 1 次** —— 第二个号走的是「ctx 取消 ⇒ 批量归还」那条路。
	if f.calls != 1 {
		t.Errorf("续期器被调用了 %d 次,想要 1(取消之后不该再动手)", f.calls)
	}

	// ⚠️ **这是本用例的牙** —— 取消发生时**正在处理**的那个号(第一个)的租约**已被归还**
	//   ⇒ 立刻就能被再次认领(租约两列已被清空)。
	again, err := st.ClaimForMaintenanceIDs(context.Background(), ids[:1], pool.RefreshMaintenanceTTL)
	if err != nil {
		t.Fatalf("再认领第一个账号: %v", err)
	}
	if len(again) != 1 {
		t.Errorf("再认领数 = %d,想要 1(正在处理的那个号的租约必须被归还 ⇒ 立刻能再认领)", len(again))
	}

	// ⚠️ **状态一个字都不许动** —— 取消时不该落状态(它还是 need_refresh)。
	acc, err := st.GetAccount(context.Background(), ids[0])
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusNeedRefresh {
		t.Errorf("正在处理的账号 status=%q,想要 %q(取消时不该落状态)", acc.Status, pool.StatusNeedRefresh)
	}
	if acc.AccessToken != "old-access-token" || acc.RefreshToken != "old-refresh-token" {
		t.Errorf("token 被换了:access=%q refresh=%q", acc.AccessToken, acc.RefreshToken)
	}

	// ⚠️ **失败明细里不许有凭据** —— token / 邮箱一个字都不许出现。
	for _, fail := range rep.Failures {
		for _, bad := range []string{"old-access-token", "old-refresh-token", "t5330-0@example.invalid"} {
			if strings.Contains(fail.Reason, bad) {
				t.Errorf("失败明细里出现了凭据 %q: %q", bad, fail.Reason)
			}
		}
		// ⚠️ **归还不许失败** —— 归还失败会被拼进这条明细(「归还维护租约失败 …」)。
		if strings.Contains(fail.Reason, "归还维护租约失败") {
			t.Errorf("失败明细里出现了「归还维护租约失败」: %q(归还不许被 ctx 取消打掉)", fail.Reason)
		}
	}
	// ⚠️ **系统级失败仍然要看得见** —— 不许因为「取消」就把失败也吞掉。
	if rep.Failed != 1 {
		t.Errorf("Failed=%d,想要 1(上游续期失败仍然要计入 Failed)", rep.Failed)
	}
	if len(rep.Failures) != 1 {
		t.Fatalf("失败明细条数 = %d,想要 1", len(rep.Failures))
	}
	if rep.Failures[0].ID != ids[0] {
		t.Errorf("失败明细里的账号 id = %d,想要 %d", rep.Failures[0].ID, ids[0])
	}
}

// ---- 到期扫描器的同款覆盖(**不占 T53 编号**) ----

// cancelSharedState 是两个假 Store(外层 / 事务内)之间共享的取消状态。
type cancelSharedState struct {
	// cancel 是取消用的函数。
	cancel context.CancelFunc
	// fired 保证**只取消一次**。
	fired bool
}

// cancelOnGuardedStatusStore 是「落状态的那一刻取消 ctx」的假存储层。
//
// ⚠️ **为什么在 SetStatusGuarded 里取消** —— 到期扫描器的「处理」全在事务里
//
//	(读 → 判 → 带守卫落状态)⇒ 「处理某个号的过程中」= 事务里的那一刻。
//	取消之后事务回滚 ⇒ 状态一个字都没变 ⇒ 而 worker 会走「系统级失败 ⇒ 归还租约」那条路
//	⇒ **那正是单条归还路径**(与续期 worker 的那条同形)。
//
// ⚠️ **必须覆写 WithTx** —— worker 在事务里调的是**事务绑定的那份 Store**。
type cancelOnGuardedStatusStore struct {
	pool.Store
	// shared 是外层与事务内那两份假 Store 共享的状态。
	shared *cancelSharedState
}

// WithTx 把事务绑定的那份 Store 也包一层假 Store。
func (s *cancelOnGuardedStatusStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return s.Store.WithTx(ctx, func(tx pool.Store) error {
		return fn(&cancelOnGuardedStatusStore{Store: tx, shared: s.shared})
	})
}

// SetStatusGuarded 取消 ctx 并报错(模拟「处理这个号的过程中 ctx 被取消」)。
func (s *cancelOnGuardedStatusStore) SetStatusGuarded(ctx context.Context, id int64, st pool.Status, until time.Time, reason string, leaseToken string) error {
	if s.shared != nil && !s.shared.fired {
		s.shared.fired = true
		s.shared.cancel()
	}
	return errors.New("测试:带租约改状态失败")
}

// TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight 是 T53.30 的**到期扫描器同款**。
//
// ⚠️ **为什么还要写** —— `internal/pool/expiry.go` 里也有一份**同形**的单条归还路径
//
//	(`releaseClaim`)⇒ 不验就等于**改完没人知道对不对**。
func TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	ids := make([]int64, 0, 2)
	for i := 0; i < 2; i++ {
		ids = append(ids, insertAccount(t, st, pool.Account{
			Email:       fmt.Sprintf("expiry-midflight-%d@example.invalid", i),
			Status:      pool.StatusCooldown,
			StatusUntil: maintBaseTime.Add(-time.Minute),
		}))
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ss := &cancelOnGuardedStatusStore{Store: st, shared: &cancelSharedState{cancel: cancel}}

	sc := pool.NewExpiryScanner(ss, pool.ExpiryScannerOptions{Now: now})
	rep, err := sc.Sweep(ctx)

	// ⚠️ **取消仍然要往上传**。
	if err == nil {
		t.Fatal("Sweep 的错误 = nil,想要 ctx.Err()(取消仍然要往上传)")
	}
	if !errors.Is(err, ctx.Err()) {
		t.Errorf("Sweep 的错误 = %v,想要 %v", err, ctx.Err())
	}

	// ⚠️ **这是本用例的牙** —— 取消发生时**正在处理**的那个号(第一个)的租约**已被归还**
	//   ⇒ 立刻就能被再次认领(租约两列已被清空)。
	again, err := st.ClaimForMaintenanceIDs(context.Background(), ids[:1], pool.ExpiryMaintenanceTTL)
	if err != nil {
		t.Fatalf("再认领第一个账号: %v", err)
	}
	if len(again) != 1 {
		t.Errorf("再认领数 = %d,想要 1(正在处理的那个号的租约必须被归还 ⇒ 立刻能再认领)", len(again))
	}

	// ⚠️ **状态一个字都不许动** —— 取消时不该落状态(它还是 cooldown)。
	acc, err := st.GetAccount(context.Background(), ids[0])
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusCooldown {
		t.Errorf("正在处理的账号 status=%q,想要 %q(取消时不该落状态)", acc.Status, pool.StatusCooldown)
	}

	// ⚠️ **失败明细里不许有凭据**。
	for _, fail := range rep.Failures {
		for _, bad := range []string{"expiry-midflight-0@example.invalid"} {
			if strings.Contains(fail.Reason, bad) {
				t.Errorf("失败明细里出现了凭据 %q: %q", bad, fail.Reason)
			}
		}
		if strings.Contains(fail.Reason, "归还维护租约失败") {
			t.Errorf("失败明细里出现了「归还维护租约失败」: %q(归还不许被 ctx 取消打掉)", fail.Reason)
		}
	}
}

// ---- T53.35:归还写库有 10 秒上限(M672)----

// releaseCtxSample 是「归还写库那一刻」的 ctx 快照。
//
// ⚠️ **必须快照,不许把 ctx 本身存下来事后再看** ——
//
//	归还路径上是 `defer cancel()` ⇒ 函数一返回,派生出来的那个 ctx 就被取消了
//	⇒ 事后看它永远是「已取消」⇒ 场景 A 会永远红(假红)。
type releaseCtxSample struct {
	// err 是写库那一刻的 ctx.Err()(nil = 还活着)。
	err error
	// hasDeadline 是写库那一刻有没有 deadline。
	hasDeadline bool
	// left 是写库那一刻离 deadline 还有多久。
	left time.Duration
}

// releaseCtxCapture 是「记下归还写库那一刻的 ctx 形状」的共享记录。
//
// ⚠️ **要加锁** —— 归还写库可能发生在 worker 的协程里。
type releaseCtxCapture struct {
	mu   sync.Mutex
	seen []releaseCtxSample
}

// record 记下一个归还写库时用的 ctx 的快照。
func (c *releaseCtxCapture) record(ctx context.Context) {
	deadline, ok := ctx.Deadline()
	left := time.Duration(0)
	if ok {
		left = time.Until(deadline)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seen = append(c.seen, releaseCtxSample{err: ctx.Err(), hasDeadline: ok, left: left})
}

// all 返回记下来的那些快照(拷一份)。
func (c *releaseCtxCapture) all() []releaseCtxSample {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]releaseCtxSample(nil), c.seen...)
}

// releaseSpyStore 是「把归还写库时用的 ctx 记下来」的假存储层。
//
// ⚠️ **它内嵌 pool.Store** —— 其余方法全部转给真库;
// 只覆写 ReleaseMaintenance(把 ctx 记下来,再返回 nil)。
//
// ⚠️ **不许依赖真实数据库来验这条** —— 这条要验的是**ctx 的形状**
// (有没有被取消、有没有 deadline)⇒ 一个假 Store 就够。
type releaseSpyStore struct {
	pool.Store
	capture *releaseCtxCapture
}

// ReleaseMaintenance 记下 ctx 并假装归还成功。
func (s *releaseSpyStore) ReleaseMaintenance(ctx context.Context, token string) error {
	s.capture.record(ctx)
	return nil
}

// cancelOnGuardStore 是「落状态的那一刻取消 ctx」的假存储层(到期扫描器那侧)。
//
// ⚠️ **它内嵌 releaseSpyStore** —— 于是「归还写库时用的 ctx」也被记下来了。
type cancelOnGuardStore struct {
	*releaseSpyStore
	shared *cancelSharedState
}

// WithTx 把事务绑定的那份 Store 也包一层(worker 在事务里调的是**事务绑定的那份**)。
func (s *cancelOnGuardStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return s.Store.WithTx(ctx, func(tx pool.Store) error {
		return fn(&cancelOnGuardStore{
			releaseSpyStore: &releaseSpyStore{Store: tx, capture: s.capture},
			shared:          s.shared,
		})
	})
}

// SetStatusGuarded 取消 ctx 并报错(模拟「处理这个号的过程中 ctx 被取消」)。
func (s *cancelOnGuardStore) SetStatusGuarded(ctx context.Context, id int64, st pool.Status, until time.Time, reason string, leaseToken string) error {
	if s.shared != nil && !s.shared.fired {
		s.shared.fired = true
		s.shared.cancel()
	}
	return errors.New("测试:带租约改状态失败")
}

// assertReleaseCtx 断言「归还写库那一刻的 ctx」既**不被取消**、又**有 10 秒左右的上限**。
//
// ⚠️ **场景 A** —— err == nil:钉住 `context.WithoutCancel`
// (停机时归还**必须**做完 ⇒ 租约不能挂到 TTL)。
//
// ⚠️ **场景 B** —— 有 deadline 且剩 10 秒左右:钉住 `context.WithTimeout`
// (不让停机被一次写库拖住)。**别写死太紧** —— 留 15 秒的余量。
//
// ⚠️ **不许用 time.Sleep 等那 10 秒** —— 只看 ctx 上有没有 deadline。
func assertReleaseCtx(t *testing.T, s releaseCtxSample, where string) {
	t.Helper()
	// 场景 A:归还不许被 ctx 取消打掉。
	if s.err != nil {
		t.Errorf("%s: 归还用的 ctx 已被取消(%v) —— 归还不许被取消打掉", where, s.err)
	}
	// 场景 B:必须有 deadline,且在 10 秒左右。
	if !s.hasDeadline {
		t.Errorf("%s: 归还用的 ctx 没有 deadline —— 写库没有上限,停机可能被拖住", where)
		return
	}
	if s.left <= 0 {
		t.Errorf("%s: 归还用的 ctx 的 deadline 已经过了(剩 %v)", where, s.left)
	}
	if s.left > 15*time.Second {
		t.Errorf("%s: 归还用的 ctx 的上限 = %v,想要 <= 15s(钉住 10 秒上限)", where, s.left)
	}
}

// TestRefreshWorkerReleaseWriteHasTimeout —— T53.35(续期 worker 的单条归还路径)。
//
// ⚠️ **取消点落在「续期器被调用的那一刻」** —— 此刻租约已经盖上、状态还没落
//
//	⇒ worker 走的是**单条归还路径**(releaseClaim)⇒ 正是本条要钉的那条。
//
// ⚠️ **场景 A** —— 传入的 ctx 已被取消 ⇒ 归还用的 ctx **必须仍是活的**。
// ⚠️ **场景 B** —— 那个 ctx 必须有 deadline,且在 10 秒左右。
func TestRefreshWorkerReleaseWriteHasTimeout(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	insertAccount(t, st, pool.Account{
		Email:        "t5335@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})
	capture := &releaseCtxCapture{}
	spy := &releaseSpyStore{Store: st, capture: capture}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		// ⚠️ **在续期器里取消** —— 那一刻租约已盖、状态未落 ⇒ 单条归还路径。
		cancel()
		// ⚠️ 系统级失败(不是账号侧的终态)⇒ worker 走「归还租约」那条路。
		return pool.RefreshOutcome{}, errors.New("上游续期失败")
	}}

	w := pool.NewRefreshWorker(spy, f, pool.RefreshWorkerOptions{Now: now})
	_, _ = w.Sweep(ctx)

	seen := capture.all()
	if len(seen) != 1 {
		t.Fatalf("归还写库 %d 次,想要 1(这条要钉的是**单条**归还路径)", len(seen))
	}
	assertReleaseCtx(t, seen[0], "续期 worker 的单条归还")
}

// TestExpiryScannerReleaseWriteHasTimeout —— T53.35(到期扫描器的同款单条归还路径)。
//
// ⚠️ **到期扫描器那边也有一份同形的 releaseClaim** ⇒ 不验就等于「改完没人知道对不对」。
func TestExpiryScannerReleaseWriteHasTimeout(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	insertAccount(t, st, pool.Account{
		Email:       "t5335-expiry@example.invalid",
		Status:      pool.StatusCooldown,
		StatusUntil: maintBaseTime.Add(-time.Minute),
	})
	capture := &releaseCtxCapture{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ss := &cancelOnGuardStore{
		releaseSpyStore: &releaseSpyStore{Store: st, capture: capture},
		shared:          &cancelSharedState{cancel: cancel},
	}

	sc := pool.NewExpiryScanner(ss, pool.ExpiryScannerOptions{Now: now})
	_, _ = sc.Sweep(ctx)

	seen := capture.all()
	if len(seen) != 1 {
		t.Fatalf("归还写库 %d 次,想要 1(这条要钉的是**单条**归还路径)", len(seen))
	}
	assertReleaseCtx(t, seen[0], "到期扫描器的单条归还")
}
