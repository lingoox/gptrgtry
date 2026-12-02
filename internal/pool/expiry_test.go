package pool_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/sqlite"
)

// ⚠️ 本文件是 **package pool_test**(外部测试包)—— 同 package pool 的话
// import internal/pool/sqlite 会成 import cycle,包根本编译不过。
//
// ⚠️ 固定时钟:**存储层的时钟**与**扫描器的 Now** 必须用同一个基准时刻 ——
// 扫描器判到期靠的是库里的 status_until,时钟不对齐的话「现在到底过没过期」会失真。
//
// ⚠️ 全程**不用 time.Sleep** —— 「等一会儿」一律靠注入的假时钟。
//
// ⚠️ 邮箱一律用占位值(user@example.com 之类)—— 测试里绝不能出现真实邮箱。
var expiryBaseTime = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

// newExpiryStore 开一个时钟固定在 base 的真库。
func newExpiryStore(t *testing.T, base time.Time) *sqlite.Store {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "t.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	st, err := sqlite.Open(dsn, sqlite.WithClock(func() time.Time { return base }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// newScanner 造一个扫描器:时钟与批大小由调用方给。
//
// ⚠️ limit 传 0 ⇒ 用默认的 DefaultExpiryBatch(100)。
func newScanner(st pool.Store, now func() time.Time, limit int) *pool.ExpiryScanner {
	return pool.NewExpiryScanner(st, pool.ExpiryScannerOptions{Now: now, Limit: limit})
}

// fixedNow 返回一个固定时刻的时钟。
func fixedNow(t time.Time) func() time.Time {
	return func() time.Time { return t }
}

// ---- T3.1 ~ T3.11:到期扫描器 ----

// T3.1:`quota_exhausted` 且到期 ⇒ 恢复成 `fresh`。
func TestExpiryScannerRecoversQuotaExhaustedAccount(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:       "t31@example.com",
		Status:      pool.StatusQuotaExhausted,
		StatusUntil: expiryBaseTime.Add(-time.Minute),
	})

	rep, err := newScanner(st, fixedNow(expiryBaseTime), 0).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Candidates != 1 {
		t.Fatalf("Candidates=%d,想要 1", rep.Candidates)
	}
	if rep.Recovered != 1 {
		t.Fatalf("Recovered=%d,想要 1(额度用完的号到期就该回池)", rep.Recovered)
	}
	if rep.Failed != 0 {
		t.Errorf("Failed=%d,想要 0", rep.Failed)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("status=%q,想要 %q(到期就该回 fresh)", acc.Status, pool.StatusFresh)
	}
}

// T3.2:三条时间线一台机器 —— `cooldown` / `suspect` / `quota_exhausted`
// 到期 ⇒ 都被放回 `fresh`。
//
// ⚠️ 这条用例存在的理由:三条时间线是三套独立的「到期依据」,
// 只测额度那条会漏掉「429 冷却到期没回池」这类回归。
func TestExpiryScannerRecoversCooldownAndSuspect(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)

	ids := make([]int64, 0, 3)
	for _, tc := range []struct {
		email  string
		status pool.Status
	}{
		{email: "t32cool@example.com", status: pool.StatusCooldown},
		{email: "t32suspect@example.com", status: pool.StatusSuspect},
		{email: "t32quota@example.com", status: pool.StatusQuotaExhausted},
	} {
		ids = append(ids, insertAccount(t, st, pool.Account{
			Email:       tc.email,
			Status:      tc.status,
			StatusUntil: expiryBaseTime.Add(-time.Minute),
		}))
	}

	rep, err := newScanner(st, fixedNow(expiryBaseTime), 0).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Candidates != 3 {
		t.Fatalf("Candidates=%d,想要 3", rep.Candidates)
	}
	if rep.Recovered != 3 {
		t.Fatalf("Recovered=%d,想要 3(三条时间线都要能自动回池)", rep.Recovered)
	}

	for _, id := range ids {
		acc, err := st.GetAccount(context.Background(), id)
		if err != nil {
			t.Fatalf("GetAccount: %v", err)
		}
		if acc.Status != pool.StatusFresh {
			t.Errorf("id=%d 的 status=%q,想要 %q", id, acc.Status, pool.StatusFresh)
		}
	}
}

// T3.3:恢复后 `status_until` 是 NULL —— 号不再带到期时间。
//
// ⚠️ 留着旧的 status_until ⇒ 号变成「带到期时间的 fresh」:
// 下一轮扫描它还会被捞进候选(候选集按状态过滤,可是 status_until 还在)
// ⇒ 反复恢复、反复改写 updated_at。
func TestExpiryScannerClearsStatusUntil(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:       "t33@example.com",
		Status:      pool.StatusCooldown,
		StatusUntil: expiryBaseTime.Add(-time.Minute),
	})

	if _, err := newScanner(st, fixedNow(expiryBaseTime), 0).Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if !acc.StatusUntil.IsZero() {
		t.Errorf("status_until=%v,想要零值(NULL)(恢复后不该再带到期时间)", acc.StatusUntil)
	}
}

// T3.4:`forbidden_count` 跨到期保留 —— 账本 M312 的那条。
//
// ⚠️ 到期回池**不许清 403 次数**:嫌疑窗口到期回到 fresh 不等于「账号没问题」,
// 次数得跨窗口累计,不然阈值永远攒不到。
func TestExpiryScannerKeepsForbiddenCount(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:          "t34@example.com",
		Status:         pool.StatusSuspect,
		StatusUntil:    expiryBaseTime.Add(-time.Minute),
		ForbiddenCount: 5,
	})

	rep, err := newScanner(st, fixedNow(expiryBaseTime), 0).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Recovered != 1 {
		t.Fatalf("Recovered=%d,想要 1", rep.Recovered)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Fatalf("status=%q,想要 %q", acc.Status, pool.StatusFresh)
	}
	if acc.ForbiddenCount != 5 {
		t.Errorf("forbidden_count=%d,想要 5(403 次数要跨到期保留)", acc.ForbiddenCount)
	}
}

// T3.5:宁可晚放一秒,不可早放一秒 —— 账本 M218 的那条。
//
// ⚠️ 上游给的恢复时刻带小数(100.7 秒)⇒ 落库被**截断到秒**(方向是向过去)
// ⇒ 库里存的是 100 ⇒ 若按「status_until <= now」放行,now = 100.5 时就会
// **早于真实重置时刻**把号放回池子 ⇒ 那个窗口里取号会撞 429。
//
// 所以候选筛选必须带 1 秒保守余量(ExpiryGrace):now = 100.5 时**不放**,
// now = 101.0 时才放(晚了 0.3 秒,宁可晚不可早)。
func TestExpiryScannerDoesNotReleaseBeforeResetInstant(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:  "t35@example.com",
		Status: pool.StatusQuotaExhausted,
		// 真实重置时刻 = 基准 + 100.7 秒。
		StatusUntil: expiryBaseTime.Add(100700 * time.Millisecond),
	})

	// 第一次:now = 基准 + 100.5 秒 —— 真实重置时刻**还没到**,不许放回。
	rep, err := newScanner(st, fixedNow(expiryBaseTime.Add(100500*time.Millisecond)), 0).
		Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Recovered != 0 {
		t.Fatalf("Recovered=%d,想要 0(真实重置时刻还没到,早放会撞 429)", rep.Recovered)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusQuotaExhausted {
		t.Errorf("status=%q,想要 %q(没到重置时刻就不许回池)", acc.Status, pool.StatusQuotaExhausted)
	}

	// 第二次:now = 基准 + 101.0 秒 —— 已过真实重置时刻(100.7),这次才放回。
	rep, err = newScanner(st, fixedNow(expiryBaseTime.Add(101*time.Second)), 0).
		Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Recovered != 1 {
		t.Fatalf("Recovered=%d,想要 1(过了重置时刻就该回池)", rep.Recovered)
	}

	acc, err = st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("status=%q,想要 %q", acc.Status, pool.StatusFresh)
	}
}

// T3.6:一轮最多恢复 `Limit` 个 —— 其余留到下一轮。
//
// ⚠️ 这是「有界」那条约束的落点:一轮里进内存的候选数与账号总数无关。
func TestExpiryScannerRecoversAtMostLimitPerRound(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	first := insertAccount(t, st, pool.Account{
		Email:       "t36a@example.com",
		Status:      pool.StatusQuotaExhausted,
		StatusUntil: expiryBaseTime.Add(-2 * time.Minute),
	})
	second := insertAccount(t, st, pool.Account{
		Email:       "t36b@example.com",
		Status:      pool.StatusQuotaExhausted,
		StatusUntil: expiryBaseTime.Add(-time.Minute),
	})

	rep, err := newScanner(st, fixedNow(expiryBaseTime), 1).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Candidates != 1 {
		t.Errorf("Candidates=%d,想要 1(一轮最多只看 1 个)", rep.Candidates)
	}
	if rep.Recovered != 1 {
		t.Fatalf("Recovered=%d,想要 1(一轮最多恢复 1 个)", rep.Recovered)
	}

	// 到期更早的那个先回池(排序按 status_until 升序)。
	acc, err := st.GetAccount(context.Background(), first)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("id=%d 的 status=%q,想要 %q", first, acc.Status, pool.StatusFresh)
	}
	acc, err = st.GetAccount(context.Background(), second)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusQuotaExhausted {
		t.Errorf("id=%d 的 status=%q,想要 %q(超出的留到下一轮)", second, acc.Status, pool.StatusQuotaExhausted)
	}

	// 下一轮把剩下的那个也放回。
	rep, err = newScanner(st, fixedNow(expiryBaseTime), 1).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Recovered != 1 {
		t.Fatalf("第二轮 Recovered=%d,想要 1", rep.Recovered)
	}
}

// failingStore 是「某个 id 读账号会失败」的假存储层。
//
// ⚠️ 它**内嵌** pool.Store(未覆写的方法全部转给真库),
// 只覆写 GetAccount(让指定 id 失败)与 WithTx(把假 Store 传进事务回调)。
//
// ⚠️ WithTx 必须覆写:扫描器在事务里调的是**事务绑定的那份 Store**,
// 不覆写的话事务里拿到的还是真库 ⇒ 读账号不会失败 ⇒ 故障隔离根本测不到。
type failingStore struct {
	pool.Store
	failID int64
}

// GetAccount 让 failID 上的读失败。
func (f *failingStore) GetAccount(ctx context.Context, id int64) (pool.Account, error) {
	if id == f.failID {
		return pool.Account{}, errors.New("读账号失败(注入)")
	}
	return f.Store.GetAccount(ctx, id)
}

// WithTx 把事务绑定的那份 Store 也包一层假 Store。
func (f *failingStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return f.Store.WithTx(ctx, func(tx pool.Store) error {
		return fn(&failingStore{Store: tx, failID: f.failID})
	})
}

// T3.7:一个账号失败不许中断整轮。
//
// ⚠️ 一个坏号不该毁掉整轮扫描 —— 失败进 Failures,其它号照常恢复。
func TestExpiryScannerIsolatesFailures(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	ok1 := insertAccount(t, st, pool.Account{
		Email:       "t37a@example.com",
		Status:      pool.StatusCooldown,
		StatusUntil: expiryBaseTime.Add(-time.Minute),
	})
	bad := insertAccount(t, st, pool.Account{
		Email:       "t37b@example.com",
		Status:      pool.StatusCooldown,
		StatusUntil: expiryBaseTime.Add(-time.Minute),
	})
	ok2 := insertAccount(t, st, pool.Account{
		Email:       "t37c@example.com",
		Status:      pool.StatusCooldown,
		StatusUntil: expiryBaseTime.Add(-time.Minute),
	})

	fs := &failingStore{Store: st, failID: bad}
	rep, err := newScanner(fs, fixedNow(expiryBaseTime), 0).Sweep(context.Background())
	// ⚠️ 一个账号失败**不该**让整轮返回错误。
	if err != nil {
		t.Errorf("Sweep 不该因为一个账号失败就中断整轮: %v", err)
	}
	if rep.Failed != 1 {
		t.Errorf("Failed=%d,想要 1", rep.Failed)
	}
	if len(rep.Failures) != 1 {
		t.Fatalf("Failures 有 %d 条,想要 1", len(rep.Failures))
	}
	if rep.Failures[0].ID != bad {
		t.Errorf("Failures[0].ID=%d,想要 %d", rep.Failures[0].ID, bad)
	}
	// ⚠️ 失败后面的号**照常恢复** —— 这才是「隔离」的落点。
	if rep.Recovered != 2 {
		t.Fatalf("Recovered=%d,想要 2(失败不许毁掉整轮)", rep.Recovered)
	}
	for _, id := range []int64{ok1, ok2} {
		acc, err := st.GetAccount(context.Background(), id)
		if err != nil {
			t.Fatalf("GetAccount: %v", err)
		}
		if acc.Status != pool.StatusFresh {
			t.Errorf("id=%d 的 status=%q,想要 %q", id, acc.Status, pool.StatusFresh)
		}
	}
	// 失败的那个号状态不变(事务回滚了)。
	acc, err := st.GetAccount(context.Background(), bad)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusCooldown {
		t.Errorf("id=%d 的 status=%q,想要 %q(失败的那个号不该被改)", bad, acc.Status, pool.StatusCooldown)
	}
}

// T3.8:`Run` 立刻扫第一轮 ⇒ ctx 取消后返回 ctx.Err()。
//
// ⚠️ Run **自己不起 goroutine**,也不等第一个 tick 就先扫一轮 ——
// 起服务时若要等满一个周期才扫,额度用完的号会多等一分钟。
func TestExpiryScannerRunSweepsImmediatelyAndStopsOnContext(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	insertAccount(t, st, pool.Account{
		Email:       "t38@example.com",
		Status:      pool.StatusQuotaExhausted,
		StatusUntil: expiryBaseTime.Add(-time.Minute),
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rounds := 0
	var firstRep pool.ExpirySweepReport
	err := pool.NewExpiryScanner(st, pool.ExpiryScannerOptions{
		Now:      fixedNow(expiryBaseTime),
		Interval: time.Hour, // 足够长 ⇒ 只可能来自「立刻扫的那一轮」。
	}).Run(ctx, func(rep pool.ExpirySweepReport, err error) {
		rounds++
		if rounds == 1 {
			firstRep = rep
			cancel()
		}
	})
	if rounds < 1 {
		t.Fatalf("Run 扫了 %d 轮,想要 ≥ 1(必须立刻扫第一轮)", rounds)
	}
	if firstRep.Recovered != 1 {
		t.Errorf("第一轮 Recovered=%d,想要 1", firstRep.Recovered)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run 应该返回 context.Canceled:%v", err)
	}
}

// T3.9:全链闭环 —— 巡检查到 remaining = 0 ⇒ 下架 ⇒ 取不到号 ⇒
// 推进时钟到 reset_at 之后 ⇒ 扫描器放回 fresh ⇒ 又能取到。
//
// ⚠️ 这条用例是「额度事实 ⇒ 下架」与「到期回池」两截的**接缝**:
// 少了任何一截,这条都会红。
func TestExpiryScannerEndToEndQuotaLifecycle(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	id := insertAccount(t, st, pool.Account{Email: "t39@example.com"})

	resetAt := expiryBaseTime.Add(time.Hour)
	prober := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(0), ResetAt: resetAt}, nil
	}}
	checker := newChecker(st, prober, pool.QuotaCheckerOptions{Now: fixedNow(expiryBaseTime)})
	if _, err := checker.Refresh(context.Background(), id); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusQuotaExhausted {
		t.Fatalf("status=%q,想要 %q(额度用完就该下架)", acc.Status, pool.StatusQuotaExhausted)
	}
	if got, want := acc.StatusUntil.Unix(), resetAt.Unix(); got != want {
		t.Fatalf("status_until=%v(Unix=%d),想要上游给的 reset_at=%v(Unix=%d)", acc.StatusUntil, got, resetAt, want)
	}

	// 下架的号**取不到**。
	sched := pool.NewScheduler(st, pool.SchedulerOptions{Now: fixedNow(expiryBaseTime)})
	if _, err := sched.Acquire(context.Background(), nil); !errors.Is(err, pool.ErrNoAvailableAccount) {
		t.Fatalf("Acquire 错误=%v,想要 ErrNoAvailableAccount(额度用完的号不该被取)", err)
	}

	// 推进时钟到 reset_at 之后 ⇒ 扫描器放回 fresh。
	rep, err := newScanner(st, fixedNow(resetAt.Add(2*time.Second)), 0).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Recovered != 1 {
		t.Fatalf("Recovered=%d,想要 1(过了恢复时刻就该回池)", rep.Recovered)
	}

	// 于是**又能取到**。
	lease, err := sched.Acquire(context.Background(), nil)
	if err != nil {
		t.Fatalf("Acquire: %v(回池后应该能取到)", err)
	}
	if lease.Account.ID != id {
		t.Errorf("Acquire 拿到 id=%d,想要 %d", lease.Account.ID, id)
	}
}

// T3.10:额度事实**不参与**到期判断 —— 钉住 L3。
//
// ⚠️ `status_until` 在**未来**、`image_reset_at` 已过期 ⇒ **不得**放回。
// 两条时间线不许串:image_reset_at 是「额度事实」,status_until 才是「状态解除时间」。
func TestExpiryScannerIgnoresImageResetAt(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:        "t310@example.com",
		Status:       pool.StatusQuotaExhausted,
		StatusUntil:  expiryBaseTime.Add(time.Hour),  // 状态还没到期
		ImageResetAt: expiryBaseTime.Add(-time.Hour), // 额度事实早过期了
	})

	rep, err := newScanner(st, fixedNow(expiryBaseTime), 0).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Candidates != 0 {
		t.Errorf("Candidates=%d,想要 0(status_until 还在未来)", rep.Candidates)
	}
	if rep.Recovered != 0 {
		t.Errorf("Recovered=%d,想要 0(额度事实不参与到期判断)", rep.Recovered)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusQuotaExhausted {
		t.Errorf("status=%q,想要 %q(不许提前放回)", acc.Status, pool.StatusQuotaExhausted)
	}
}

// T3.11:扫两轮 ⇒ 第二轮 Recovered = 0(不会重复恢复)。
func TestExpiryScannerIsIdempotent(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:       "t311@example.com",
		Status:      pool.StatusQuotaExhausted,
		StatusUntil: expiryBaseTime.Add(-time.Minute),
	})

	rep, err := newScanner(st, fixedNow(expiryBaseTime), 0).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Recovered != 1 {
		t.Fatalf("第一轮 Recovered=%d,想要 1", rep.Recovered)
	}

	rep, err = newScanner(st, fixedNow(expiryBaseTime), 0).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Recovered != 0 {
		t.Errorf("第二轮 Recovered=%d,想要 0(已是 fresh,不该重复恢复)", rep.Recovered)
	}
	if rep.Candidates != 0 {
		t.Errorf("第二轮 Candidates=%d,想要 0(fresh 不在候选集里)", rep.Candidates)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("status=%q,想要 %q", acc.Status, pool.StatusFresh)
	}
}
