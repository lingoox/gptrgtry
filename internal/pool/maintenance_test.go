package pool_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/sqlite"
)

// ⚠️ 本文件是 **package pool_test**(外部测试包)—— 同 package pool 的话
// import internal/pool/sqlite 会成 import cycle,包根本编译不过。
//
// ⚠️ 本文件是 P5-3 Task 2 的新用例(T53.16 ~ T53.19):
// 「巡检 worker 改成**先认领、后动手**」的那几条断言。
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
