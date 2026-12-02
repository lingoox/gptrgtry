package pool_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/sqlite"
)

// ⚠️ 本文件是 **package pool_test**(外部测试包)而不是 package pool。
//
// 原因:本测试要 import internal/pool/sqlite 做夹具,而 sqlite 依赖 internal/pool ——
// 同包测试再 import sqlite 就成了 import cycle,包根本编译不过。
//
// quotaBaseTime 是测试里固定「现在」的基准时刻(整秒、UTC)。
//
// ⚠️ 存储层的时钟与巡检器的 Now **必须用同一个 quotaBaseTime**(方案 §三 3.2):
// 跳过规则拿的是巡检器的 now 去比库里的 quota_checked_at(那是存储层自己的时钟写的),
// 两者不对齐的话跳过规则会失真(测试就会莫名其妙地跳过或重复查)。
//
// ⚠️ 全程 **不用 time.Sleep** —— sleep 是 flaky 的根源。
// 「等一会儿」一律靠注入的假 Sleep(它只记录时长,不真等)。
var quotaBaseTime = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// noSleep 是假等待:只记录,不真等,**忽略 ctx**。
//
// ⚠️ 忽略 ctx 是**故意的**:它只是个计数器。
// 如果它像真实等待那样在 ctx 取消时返回 ctx.Err(),
// 「ctx 取消 ⇒ Sweep 返回 ctx.Err()」这条用例就分不清
// 「是循环里的 ctx 检查拦下的」还是「是 sleep 冒出来的」——
// 那条变异(拿掉 ctx 检查)就永远变不红。
func noSleep(ctx context.Context, d time.Duration) error {
	return nil
}

// newQuotaStore 开一个时钟固定在 quotaBaseTime 的库。
func newQuotaStore(t *testing.T) *sqlite.Store {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "t.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	st, err := sqlite.Open(dsn, sqlite.WithClock(func() time.Time { return quotaBaseTime }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

// insertAccount 插一个账号,返回它的 id。
//
// ⚠️ 邮箱用占位值(user1@example.com 之类)——
// 测试里绝不能出现真实邮箱;而且邮箱是凭据,失败报告里也不许有它。
func insertAccount(t *testing.T, st *sqlite.Store, a pool.Account) int64 {
	t.Helper()
	if a.Status == "" {
		a.Status = pool.StatusFresh
	}
	if a.FingerprintID == 0 {
		a.FingerprintID = 1
	}
	if a.AccessToken == "" {
		a.AccessToken = "test-access-token"
	}
	if a.RefreshToken == "" {
		a.RefreshToken = "test-refresh-token"
	}
	if a.DeviceID == "" {
		a.DeviceID = "device-" + a.Email
	}
	if a.SessionID == "" {
		a.SessionID = "session-" + a.Email
	}
	id, err := st.InsertAccount(context.Background(), a)
	if err != nil {
		t.Fatalf("插入账号 %s: %v", a.Email, err)
	}
	return id
}

// fakeProber 是假的额度查询器。
type fakeProber struct {
	// probe 按账号给结果;nil = 一律成功、额度未知(nil)。
	probe func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error)
	// calls 是被调用的总次数;ids 是被调用过的账号 id 顺序。
	calls int
	ids   []int64
}

func (f *fakeProber) ProbeQuota(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
	f.calls++
	f.ids = append(f.ids, acc.ID)
	if f.probe == nil {
		return pool.QuotaInfo{}, nil
	}
	return f.probe(ctx, acc)
}

// countingSleeper 是计数的假等待。
type countingSleeper struct {
	durations []time.Duration
}

func (s *countingSleeper) sleep(ctx context.Context, d time.Duration) error {
	s.durations = append(s.durations, d)
	return nil
}

// newChecker 造一个巡检器:时钟对齐 quotaBaseTime,等待用假实现。
func newChecker(st pool.Store, p pool.QuotaProber, opts pool.QuotaCheckerOptions) *pool.QuotaChecker {
	if opts.Now == nil {
		opts.Now = func() time.Time { return quotaBaseTime }
	}
	if opts.Sleep == nil {
		opts.Sleep = noSleep
	}
	return pool.NewQuotaChecker(st, p, opts)
}

// ptrInt 取一个 int 的指针(用来造「剩余额度」的值)。
func ptrInt(v int) *int { return &v }

// ---- T2.1 ~ T2.5:Refresh ----

// T2.1:查到额度 ⇒ 三个字段都落库。
func TestQuotaChecker_RefreshStoresQuota(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{Email: "refresh1@example.com"})

	resetAt := quotaBaseTime.Add(2 * time.Hour)
	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(3), ResetAt: resetAt}, nil
	}}

	q, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Refresh(context.Background(), id)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if q.Remaining == nil || *q.Remaining != 3 {
		t.Fatalf("返回值里的额度不对:%v", q.Remaining)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.ImageRemaining == nil {
		t.Fatal("库里 image_remaining 是 NULL,想要 3")
	}
	if *acc.ImageRemaining != 3 {
		t.Errorf("image_remaining=%d,想要 3", *acc.ImageRemaining)
	}
	if !acc.ImageResetAt.Equal(resetAt) {
		t.Errorf("image_reset_at=%v,想要 %v", acc.ImageResetAt, resetAt)
	}
	if acc.QuotaCheckedAt.IsZero() {
		t.Error("quota_checked_at 是零值,想要非零(查过就该留下痕迹)")
	}
	if !acc.QuotaCheckedAt.Equal(quotaBaseTime) {
		t.Errorf("quota_checked_at=%v,想要 %v", acc.QuotaCheckedAt, quotaBaseTime)
	}
}

// T2.2:上游没报限额 ⇒ 落成 NULL(**不是 0**)。
//
// 这是「未知」与「用完了」必须能分开的核心断言。
func TestQuotaChecker_RefreshUnknownStoresNull(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{Email: "refresh2@example.com"})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: nil}, nil
	}}

	if _, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Refresh(context.Background(), id); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.ImageRemaining != nil {
		t.Fatalf("image_remaining=%d,想要 NULL(未知不是 0)", *acc.ImageRemaining)
	}
}

// T2.3:探测失败 ⇒ **不写库**(quota_checked_at 保持零值)。
//
// 写 0 就是撒谎:「查不到」会被当成「额度用完」,好号被白下架。
func TestQuotaChecker_RefreshProberErrorDoesNotWrite(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{Email: "refresh3@example.com"})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{}, errors.New("上游 500")
	}}

	_, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Refresh(context.Background(), id)
	if err == nil {
		t.Fatal("探测失败应该报错")
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if !acc.QuotaCheckedAt.IsZero() {
		t.Errorf("quota_checked_at=%v,想要零值(探测失败不该写库)", acc.QuotaCheckedAt)
	}
	if acc.ImageRemaining != nil {
		t.Errorf("image_remaining=%d,想要 NULL", *acc.ImageRemaining)
	}
}

// T2.4:查一个不存在的账号 ⇒ 报错。
func TestQuotaChecker_RefreshUnknownAccount(t *testing.T) {
	st := newQuotaStore(t)
	p := &fakeProber{}

	_, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Refresh(context.Background(), 999999)
	if err == nil {
		t.Fatal("查不存在的账号应该报错")
	}
	if !errors.Is(err, pool.ErrNotFound) {
		t.Errorf("错误类型不对,想要 ErrNotFound:%v", err)
	}
}

// T2.5:一轮巡检把没查过的账号全查了。
func TestQuotaChecker_SweepProbesAllAccounts(t *testing.T) {
	st := newQuotaStore(t)
	for i := 1; i <= 3; i++ {
		insertAccount(t, st, pool.Account{Email: "sweepall" + string(rune('0'+i)) + "@example.com"})
	}
	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(7)}, nil
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Checked != 3 {
		t.Errorf("Checked=%d,想要 3", rep.Checked)
	}
	if rep.Failed != 0 {
		t.Errorf("Failed=%d,想要 0", rep.Failed)
	}
	if rep.Skipped != 0 {
		t.Errorf("Skipped=%d,想要 0", rep.Skipped)
	}
	if p.calls != 3 {
		t.Errorf("探测了 %d 次,想要 3", p.calls)
	}
}

// ---- T2.6 ~ T2.11:Sweep 的策略 ----

// T2.6:刚查过的号跳过(轮询频率不能太高这条约束的落点)。
func TestQuotaChecker_SweepSkipsRecentlyChecked(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{Email: "skiprecent@example.com"})

	// SetQuota 会把 quota_checked_at 写成存储层自己的时钟(= quotaBaseTime)。
	remaining := 5
	if err := st.SetQuota(context.Background(), id, &remaining, quotaBaseTime.Add(time.Hour)); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}

	p := &fakeProber{}
	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Skipped != 1 {
		t.Errorf("Skipped=%d,想要 1", rep.Skipped)
	}
	if rep.Checked != 0 {
		t.Errorf("Checked=%d,想要 0(刚查过的不该再查)", rep.Checked)
	}
	if p.calls != 0 {
		t.Errorf("探测了 %d 次,想要 0", p.calls)
	}
}

// T2.7:人工排除的号(banned/dead/disabled)跳过。
func TestQuotaChecker_SweepSkipsHumanExcluded(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{Email: "banned@example.com", Status: pool.StatusBanned})
	insertAccount(t, st, pool.Account{Email: "dead@example.com", Status: pool.StatusDead})
	insertAccount(t, st, pool.Account{Email: "disabled@example.com", Status: pool.StatusDisabled})

	p := &fakeProber{}
	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Skipped != 3 {
		t.Errorf("Skipped=%d,想要 3", rep.Skipped)
	}
	if rep.Checked != 0 {
		t.Errorf("Checked=%d,想要 0", rep.Checked)
	}
	if p.calls != 0 {
		t.Errorf("探测了 %d 次,想要 0(人工排除的号不该消耗上游额度)", p.calls)
	}
}

// T2.8:一个号失败不中断整轮。
func TestQuotaChecker_SweepContinuesAfterFailure(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{Email: "cont1@example.com"})
	id2 := insertAccount(t, st, pool.Account{Email: "cont2@example.com"})
	insertAccount(t, st, pool.Account{Email: "cont3@example.com"})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		if acc.ID == id2 {
			return pool.QuotaInfo{}, errors.New("上游 500")
		}
		return pool.QuotaInfo{Remaining: ptrInt(1)}, nil
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	// ⚠️ 用 Errorf 不用 Fatalf:一个账号失败**不该**让 Sweep 返回错误(L8),
	// 但断言要能同时报出「整轮被中断了」与「后面的号没被查」两件事。
	if err != nil {
		t.Errorf("Sweep 不该因为一个账号失败就中断整轮: %v", err)
	}
	if rep.Checked != 2 {
		t.Errorf("Checked=%d,想要 2(失败后面的号要照查)", rep.Checked)
	}
	if rep.Failed != 1 {
		t.Errorf("Failed=%d,想要 1", rep.Failed)
	}
	if len(rep.Failures) != 1 {
		t.Fatalf("Failures 有 %d 条,想要 1", len(rep.Failures))
	}
	if rep.Failures[0].ID != id2 {
		t.Errorf("Failures[0].ID=%d,想要 %d", rep.Failures[0].ID, id2)
	}
}

// T2.9:失败的号 quota_checked_at 保持零值(下一轮还会再查它)。
func TestQuotaChecker_SweepFailureLeavesQuotaUnwritten(t *testing.T) {
	st := newQuotaStore(t)
	bad := insertAccount(t, st, pool.Account{Email: "failnowrite@example.com"})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{}, errors.New("上游 500")
	}}

	if _, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	acc, err := st.GetAccount(context.Background(), bad)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if !acc.QuotaCheckedAt.IsZero() {
		t.Errorf("quota_checked_at=%v,想要零值(失败不写库 ⇒ 下轮还会查)", acc.QuotaCheckedAt)
	}
	if acc.ImageRemaining != nil {
		t.Errorf("image_remaining=%d,想要 NULL", *acc.ImageRemaining)
	}
}

// T2.10:失败明细里**没有邮箱**(邮箱是凭据)。
func TestQuotaChecker_SweepFailureHasNoEmail(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{Email: "user@example.com"})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{}, errors.New("上游 500")
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(rep.Failures) != 1 {
		t.Fatalf("Failures 有 %d 条,想要 1", len(rep.Failures))
	}
	if strings.Contains(rep.Failures[0].Reason, "user@example.com") {
		t.Fatalf("失败原因里出现了邮箱:%q", rep.Failures[0].Reason)
	}
	if strings.Contains(rep.Failures[0].Reason, "@") {
		t.Fatalf("失败原因里出现了邮箱形状的文本:%q", rep.Failures[0].Reason)
	}
}

// T2.11:两个探测之间 sleep 一次,时长等于 PerAccountDelay。
//
// ⚠️ PerAccountDelay **必须设非零值** —— NewQuotaChecker 把 <= 0 一律换成 1 秒。
// 真不等待靠**假 Sleep 本身不真等**。
func TestQuotaChecker_SweepSleepsBetweenProbes(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{Email: "sleep1@example.com"})
	insertAccount(t, st, pool.Account{Email: "sleep2@example.com"})

	delay := 5 * time.Millisecond
	sl := &countingSleeper{}
	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(1)}, nil
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{
		PerAccountDelay: delay,
		Sleep:           sl.sleep,
	}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Checked != 2 {
		t.Fatalf("Checked=%d,想要 2", rep.Checked)
	}
	if len(sl.durations) != 1 {
		t.Fatalf("Sleep 被调用 %d 次,想要 1(只在两个探测之间等)", len(sl.durations))
	}
	if sl.durations[0] != delay {
		t.Errorf("Sleep 的时长=%v,想要 %v", sl.durations[0], delay)
	}
}

// T2.12:ctx 取消 ⇒ Sweep 返回 ctx.Err()。
//
// ⚠️ **取消时机有讲究**:账号数 ≥ 2,假 prober 在**第一次**被调用时取消 ctx,
// 假 Sleep **忽略 ctx 固定返回 nil**。
//   - 真实实现 ⇒ 第二次迭代开头的 ctx.Err() 命中 ⇒ 返回 ctx.Err();
//   - 拿掉那行检查 ⇒ 第二次迭代照跑 ⇒ 返回 nil ⇒ 用例变红。
//
// 若在调用 Sweep **之前**就取消,ListAccounts 会先失败,走不到循环里的检查;
// 若假 Sleep 在 ctx 取消时返回 ctx.Err(),错误就会从 sleep 冒出来 ——
// 两种写法都让「拿掉 ctx 检查」这条变异变不红。
func TestQuotaChecker_SweepRespectsContextCancel(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{Email: "cancel1@example.com"})
	insertAccount(t, st, pool.Account{Email: "cancel2@example.com"})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		cancel() // 第一次探测就取消
		return pool.QuotaInfo{Remaining: ptrInt(1)}, nil
	}}

	sl := &countingSleeper{}
	_, err := newChecker(st, p, pool.QuotaCheckerOptions{Sleep: sl.sleep}).Sweep(ctx)
	if err == nil {
		t.Fatal("ctx 取消后 Sweep 应该返回错误")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("错误不是 context.Canceled:%v", err)
	}
	// ⚠️ 这一条比「返回 ctx.Err()」更强:它断言**第二个号根本没被探测**。
	// 只有「返回了错误」这一条时,错误可能来自别处(比如 sleep 冒出来的);
	// 加上「探测次数 = 1」才能证明**是循环开头的 ctx 检查拦下了整轮**。
	if p.calls != 1 {
		t.Errorf("假 prober 被调用 %d 次,想要 1(ctx 取消后第二个号不该再被探测)", p.calls)
	}
}

// T2.13:Run 循环到 ctx 结束。
//
// ⚠️ Run 的循环由 **ticker(c.interval)** 驱动、不是由 Sleep 驱动 ⇒ 用短的真实 Interval。
func TestQuotaChecker_RunLoopsUntilContextDone(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{Email: "runloop@example.com"})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(1)}, nil
	}}

	rounds := 0
	err := newChecker(st, p, pool.QuotaCheckerOptions{
		Interval: time.Millisecond,
	}).Run(ctx, func(rep pool.QuotaSweepReport, err error) {
		rounds++
		if rounds == 2 {
			cancel()
		}
	})
	if rounds < 2 {
		t.Errorf("Run 只跑了 %d 轮,想要 ≥ 2", rounds)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run 应该返回 context.Canceled:%v", err)
	}
}

// T2.14:巡检**不改非 fresh 账号的状态**(L11 的边界护栏)。
//
// ⚠️ P3-10 之后额度为 0 **会**下架 —— 但**只对 fresh 的号**。
// 本条护住的是「冷却中的号不许被额度时间线覆盖」。
func TestQuotaChecker_RefreshDoesNotChangeStatus(t *testing.T) {
	st := newQuotaStore(t)
	until := quotaBaseTime.Add(time.Hour)
	id := insertAccount(t, st, pool.Account{
		Email:       "nostatus@example.com",
		Status:      pool.StatusCooldown,
		StatusUntil: until,
	})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		// 额度为 0:最容易让人「顺手」改状态的情形。
		return pool.QuotaInfo{Remaining: ptrInt(0)}, nil
	}}

	if _, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Refresh(context.Background(), id); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusCooldown {
		t.Errorf("status=%q,想要 %q(巡检不改状态)", acc.Status, pool.StatusCooldown)
	}
	if !acc.StatusUntil.Equal(until) {
		t.Errorf("status_until=%v,想要 %v", acc.StatusUntil, until)
	}
}

// T2.15:prober 返回的干净错误**原样**进失败原因,且不含邮箱。
func TestQuotaChecker_ProberContractErrorTextIsUsedAsIs(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{Email: "clean@example.com"})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{}, errors.New("上游返回 502")
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if len(rep.Failures) != 1 {
		t.Fatalf("Failures 有 %d 条,想要 1", len(rep.Failures))
	}
	if !strings.Contains(rep.Failures[0].Reason, "上游返回 502") {
		t.Errorf("失败原因=%q,想要包含 %q", rep.Failures[0].Reason, "上游返回 502")
	}
	if strings.Contains(rep.Failures[0].Reason, "clean@example.com") {
		t.Fatalf("失败原因里出现了邮箱:%q", rep.Failures[0].Reason)
	}
}

// ---- T2.22 ~ T2.24:修复轮 1 补的三条 ----

// T2.22:`quota_exhausted` 的号**要查**(L6 的例外)。
//
// ⚠️ L6 的跳过规则有两条:① 刚查过(quota_checked_at 不够久)② 人工排除
// (banned / dead / disabled)。**`quota_exhausted` 不在跳过名单里** ——
// 额度用完的号正是要知道它**什么时候恢复**,不查它就永远不知道恢复时间。
//
// 这条用例存在的理由:如果没有它,把 `StatusQuotaExhausted` 加进 skip 的
// 跳过名单是**全仓全绿**的改坏(没有一条用例盯着这个例外)。
func TestQuotaChecker_SweepProbesQuotaExhausted(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{
		Email:  "exhausted@example.com",
		Status: pool.StatusQuotaExhausted,
	})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(0)}, nil
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Checked != 1 {
		t.Errorf("Checked=%d,想要 1(quota_exhausted 的号要查 —— 得知道它什么时候恢复)", rep.Checked)
	}
	if rep.Skipped != 0 {
		t.Errorf("Skipped=%d,想要 0", rep.Skipped)
	}
	if p.calls != 1 {
		t.Errorf("探测了 %d 次,想要 1", p.calls)
	}
}

// T2.23:`Sweep` **只对 fresh 的账号下架**(L11 的护栏)。
//
// ⚠️ P3-6 时这条是「Sweep 不改账号状态」;P3-10 把额度事实变成状态之后,
// 口径变成「**非 fresh 的号状态不变**」—— 冷却中/嫌疑中的号即便额度已用完
// 也不动它(两条时间线不许被串成一条,方案 L11)。
// fresh 的号被标 quota_exhausted 那条由 T1.1 / T1.2 盯,这里不重复断言。
//
// ⚠️ 这条用例存在的理由:如果没有它,把「额度用完 ⇒ 下架」的范围从 fresh
// 扩大到所有状态是**全仓全绿**的改坏(冷却时间线会被额度时间线覆盖)。
func TestQuotaChecker_SweepDoesNotChangeNonFreshStatus(t *testing.T) {
	st := newQuotaStore(t)
	until := quotaBaseTime.Add(time.Hour)
	cool := insertAccount(t, st, pool.Account{
		Email:       "sweepcooldown@example.com",
		Status:      pool.StatusCooldown,
		StatusUntil: until,
	})
	suspect := insertAccount(t, st, pool.Account{
		Email:       "sweepSuspect@example.com",
		Status:      pool.StatusSuspect,
		StatusUntil: until,
	})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		// 额度为 0:最容易让人「顺手」标 quota_exhausted 的情形。
		return pool.QuotaInfo{Remaining: ptrInt(0)}, nil
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Checked != 2 {
		t.Fatalf("Checked=%d,想要 2", rep.Checked)
	}

	for _, tc := range []struct {
		id   int64
		want pool.Status
	}{
		{id: cool, want: pool.StatusCooldown},
		{id: suspect, want: pool.StatusSuspect},
	} {
		acc, err := st.GetAccount(context.Background(), tc.id)
		if err != nil {
			t.Fatalf("GetAccount: %v", err)
		}
		if acc.Status != tc.want {
			t.Errorf("id=%d 的 status=%q,想要 %q(非 fresh 的号不改状态)", tc.id, acc.Status, tc.want)
		}
		if got := acc.StatusUntil.Unix(); got != until.Unix() {
			t.Errorf("id=%d 的 status_until=%v(Unix=%d),想要 %v(Unix=%d)",
				tc.id, acc.StatusUntil, got, until, until.Unix())
		}
	}
}

// T2.24:`PerAccountDelay` 置 0 ⇒ 实际用的间隔是 **1 秒**(L11)。
//
// ⚠️ 「**置 0 不是「不延迟」**」—— `NewQuotaChecker` 把 `<= 0` 一律换成
// `DefaultQuotaDelay`(1 秒)。真不延迟靠**注入的假 Sleep**(它不真等),
// 不是靠把 delay 设成 0。
//
// 这条用例存在的理由:若把 `delay <= 0` 写成 `delay < 0`,置 0 就会**不延迟**,
// 而「不延迟」在生产上等于「一轮巡检把上游打爆」⇒ 靠这条用例盯着。
func TestQuotaChecker_PerAccountDelayDefaultsToOneSecond(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{Email: "delaydef1@example.com"})
	insertAccount(t, st, pool.Account{Email: "delaydef2@example.com"})

	sl := &countingSleeper{}
	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(1)}, nil
	}}

	// PerAccountDelay 留 0(显式写出来,让意图显眼)。
	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{
		PerAccountDelay: 0,
		Sleep:           sl.sleep,
	}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Checked != 2 {
		t.Fatalf("Checked=%d,想要 2", rep.Checked)
	}
	if len(sl.durations) != 1 {
		t.Fatalf("Sleep 被调用 %d 次,想要 1", len(sl.durations))
	}
	if sl.durations[0] != pool.DefaultQuotaDelay {
		t.Errorf("Sleep 的时长=%v,想要 %v(置 0 必须回落到默认的 1 秒)", sl.durations[0], pool.DefaultQuotaDelay)
	}
	if pool.DefaultQuotaDelay != time.Second {
		t.Errorf("DefaultQuotaDelay=%v,想要 1s", pool.DefaultQuotaDelay)
	}
}

// ---- T1.1 ~ T1.6:额度事实 ⇒ 下架(P3-10)----
//
// ⚠️ P3-6 落的是**额度事实**(image_remaining / image_reset_at),
// P3-10 把「额度用完」这条事实**变成账号状态**:号被标成 quota_exhausted,
// 于是不再被取号(否则照旧撞 429)。
//
// ⚠️ 断言 status_until 一律按**整数秒**比 —— sqlite 落库就是整数秒
// (toDBTime 截断,方向是向过去),拿带小数的时刻去比必然对不上。

// T1.1:巡检查到 remaining = 0 且账号 fresh ⇒ 落库 status = 'quota_exhausted'。
//
// ⚠️ 走 `Sweep`(生产上的主路径):定时巡检走的是它。
func TestQuotaCheckerMarksQuotaExhaustedAccount(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{Email: "t11@example.com"})

	resetAt := quotaBaseTime.Add(2 * time.Hour)
	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(0), ResetAt: resetAt}, nil
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Checked != 1 {
		t.Fatalf("Checked=%d,想要 1", rep.Checked)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusQuotaExhausted {
		t.Errorf("status=%q,想要 %q(额度用完就该下架)", acc.Status, pool.StatusQuotaExhausted)
	}
	if acc.ImageRemaining == nil {
		t.Fatal("image_remaining 是 NULL,想要 0(额度用完是事实,必须落库)")
	}
	if *acc.ImageRemaining != 0 {
		t.Errorf("image_remaining=%d,想要 0", *acc.ImageRemaining)
	}
	if !acc.ImageResetAt.Equal(resetAt) {
		t.Errorf("image_reset_at=%v,想要 %v", acc.ImageResetAt, resetAt)
	}
}

// T1.2:恢复时刻来自**上游给的 reset_at**,不是兜底的 6 小时(方案 L11)。
//
// ⚠️ 走 `Refresh`:显式刷新单个号的那条路径也要下架。
func TestQuotaCheckerQuotaExhaustedUsesUpstreamResetAt(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{Email: "t12@example.com"})

	resetAt := quotaBaseTime.Add(90 * time.Minute)
	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(0), ResetAt: resetAt}, nil
	}}

	if _, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Refresh(context.Background(), id); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusQuotaExhausted {
		t.Fatalf("status=%q,想要 %q", acc.Status, pool.StatusQuotaExhausted)
	}
	// ⚠️ 按整数秒比:sqlite 落库就是整数秒。
	if got, want := acc.StatusUntil.Unix(), resetAt.Unix(); got != want {
		t.Errorf("status_until=%v(Unix=%d),想要上游给的 reset_at=%v(Unix=%d)", acc.StatusUntil, got, resetAt, want)
	}
	// ⚠️ 顺带钉住「不是兜底的 6 小时」—— 两者的差别正是本条用例的意义。
	if got, fallback := acc.StatusUntil.Unix(), quotaBaseTime.Add(pool.DefaultQuotaCooldown).Unix(); got == fallback {
		t.Errorf("status_until=%v 恰好是兜底的 6 小时,想要上游给的 reset_at=%v", acc.StatusUntil, resetAt)
	}
}

// T1.3:非 fresh 的号(冷却中)**状态与 status_until 都不变** ——
// 钉住「两条时间线不串」(方案 L11)。
//
// ⚠️ 额度事实照旧落库(image_remaining = 0):那是**事实**,不是状态。
// 本卡只让「额度事实 ⇒ 下架」这件事只发生在 fresh 的号上。
func TestQuotaCheckerDoesNotMarkNonFreshAccount(t *testing.T) {
	st := newQuotaStore(t)
	until := quotaBaseTime.Add(time.Hour)
	id := insertAccount(t, st, pool.Account{
		Email:       "t13@example.com",
		Status:      pool.StatusCooldown,
		StatusUntil: until,
	})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(0), ResetAt: quotaBaseTime.Add(3 * time.Hour)}, nil
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Checked != 1 {
		t.Fatalf("Checked=%d,想要 1", rep.Checked)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusCooldown {
		t.Errorf("status=%q,想要 %q(非 fresh 的号不改状态)", acc.Status, pool.StatusCooldown)
	}
	if got, want := acc.StatusUntil.Unix(), until.Unix(); got != want {
		t.Errorf("status_until=%v(Unix=%d),想要 %v(Unix=%d)(冷却时间线不许被额度时间线覆盖)",
			acc.StatusUntil, got, until, want)
	}
	if acc.ImageRemaining == nil || *acc.ImageRemaining != 0 {
		t.Errorf("image_remaining=%v,想要 0(额度事实照旧落库)", acc.ImageRemaining)
	}
}

// T1.4:上游**没给** reset_at ⇒ 兜底 6 小时(pool.DefaultQuotaCooldown)。
func TestQuotaCheckerQuotaExhaustedWithoutResetAtUsesSixHours(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{Email: "t14@example.com"})

	// ResetAt 留零值 = 上游没给恢复时刻。
	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(0)}, nil
	}}

	if _, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Refresh(context.Background(), id); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusQuotaExhausted {
		t.Fatalf("status=%q,想要 %q", acc.Status, pool.StatusQuotaExhausted)
	}
	if pool.DefaultQuotaCooldown != 6*time.Hour {
		t.Errorf("DefaultQuotaCooldown=%v,想要 6h", pool.DefaultQuotaCooldown)
	}
	want := quotaBaseTime.Add(pool.DefaultQuotaCooldown).Unix()
	if got := acc.StatusUntil.Unix(); got != want {
		t.Errorf("status_until=%v(Unix=%d),想要 now+6h=%v(Unix=%d)", acc.StatusUntil, got, quotaBaseTime.Add(pool.DefaultQuotaCooldown), want)
	}
}

// T1.5:remaining = nil(额度未知)⇒ **不下架** —— 钉住「nil ≠ 0」。
//
// ⚠️ 把「额度未知」当成「额度用完」会把好号白下架。
func TestQuotaCheckerDoesNotMarkWhenRemainingUnknown(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{Email: "t15@example.com"})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: nil}, nil
	}}

	rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Checked != 1 {
		t.Fatalf("Checked=%d,想要 1", rep.Checked)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("status=%q,想要 %q(额度未知不许下架)", acc.Status, pool.StatusFresh)
	}
	if !acc.StatusUntil.IsZero() {
		t.Errorf("status_until=%v,想要零值", acc.StatusUntil)
	}
	if acc.ImageRemaining != nil {
		t.Errorf("image_remaining=%d,想要 NULL(未知不是 0)", *acc.ImageRemaining)
	}
}

// T1.6:被标成 quota_exhausted 的号**取不到** ——
// ListCandidates 不含它,Scheduler.Acquire 也拿不到它。
func TestQuotaCheckerMarkedAccountIsNotLeased(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{Email: "t16@example.com"})

	p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
		return pool.QuotaInfo{Remaining: ptrInt(0), ResetAt: quotaBaseTime.Add(time.Hour)}, nil
	}}

	if _, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Refresh(context.Background(), id); err != nil {
		t.Fatalf("Refresh: %v", err)
	}

	// ListCandidates 只返回 fresh 的账号。
	cands, err := st.ListCandidates(context.Background(), 0)
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	if len(cands) != 0 {
		t.Fatalf("ListCandidates 返回了 %d 个候选,想要 0(额度用完的号不该再被取)", len(cands))
	}

	// Scheduler.Acquire 也拿不到它(池里只有这一个号)。
	sched := pool.NewScheduler(st, pool.SchedulerOptions{
		Now: func() time.Time { return quotaBaseTime },
	})
	lease, err := sched.Acquire(context.Background(), nil)
	if err == nil {
		t.Fatalf("Acquire 拿到了账号 id=%d,想要拿不到(额度用完的号不该被领走)", lease.Account.ID)
	}
	if !errors.Is(err, pool.ErrNoAvailableAccount) {
		t.Errorf("错误类型不对,想要 ErrNoAvailableAccount:%v", err)
	}
}
