package pool_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/sqlite"

	// ⚠️ 旁路只读连接要用同一个驱动 —— 驱动名由 modernc 注册为 "sqlite"。
	_ "modernc.org/sqlite"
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

// ---- 端到端(T2.1 ~ T2.8):403 累计 ⇒ 超阈封禁 ⇒ 不再被取号 ⇒ 只能人工解禁 ----
//
// ⚠️ 这一段用**真 sqlite 库 + 固定时钟**跑完整条链:
// 领用 ⇒ 归还(403) ⇒ 状态机 ⇒ 落库 ⇒ 再领用。
// 只在 Go 里调状态机的话,「阈值有没有真的接上」「封了还会不会被取走」都测不到。

// thrBaseTime 是端到端测试固定「现在」的基准时刻(整秒 —— status_until 按秒截断)。
//
// ⚠️ 一律**不用 time.Sleep** —— sleep 是 flaky 的根源。
var thrBaseTime = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

// thrWindow 是端到端测试用的嫌疑窗口。
//
// ⚠️ 刻意**不等于** DefaultSuspectWindow(30 分钟)——
// 用同一个值的话,「策略给的窗口生效」与「NewScheduler 兜底成 30 分钟」结果一样,
// 那条断言就没有鉴别力。
const thrWindow = 10 * time.Minute

// thrFixture 是端到端测试用的「真库 + 固定时钟 + 调度器 + 只读旁路连接」。
//
// ⚠️ 符号名带 thr 前缀:同目录的 lease_test.go 已经占了 fixture / newFixture / baseTime,
// 同包重名会编译不过。
type thrFixture struct {
	st   *sqlite.Store
	side *sql.DB
	now  time.Time
	sch  *pool.Scheduler
}

// newThrFixture 开一个时钟固定在 thrBaseTime 的库与调度器。
//
// ⚠️ **调度器的时钟与 sqlite 的时钟必须指向同一个时刻** ——
// 领用/续租/回收三边对「现在」的理解不一致,测出来的都是假象。
func newThrFixture(t *testing.T, opts pool.SchedulerOptions) *thrFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.db")
	// ⚠️ 参数要和 sqlite.DefaultDSN 一致(尤其 _txlock=immediate)——
	// 否则测试里的事务行为和生产不一样,会漏掉锁相关的问题。
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	f := &thrFixture{now: thrBaseTime}
	st, err := sqlite.Open(dsn, sqlite.WithClock(func() time.Time { return f.now }))
	if err != nil {
		t.Fatalf("打开 sqlite 库: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	side, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("开只读旁路连接: %v", err)
	}
	side.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = side.Close() })
	f.st = st
	f.side = side
	if opts.Now == nil {
		opts.Now = func() time.Time { return f.now }
	}
	f.sch = pool.NewScheduler(st, opts)
	return f
}

// insert 插一个账号(forbidden 是预置的 403 次数),返回它的 id。
func (f *thrFixture) insert(t *testing.T, email string, forbidden int) int64 {
	t.Helper()
	id, err := f.st.InsertAccount(context.Background(), pool.Account{
		Email:          email,
		AccessToken:    "test-access-token",
		RefreshToken:   "test-refresh-token",
		Status:         pool.StatusFresh,
		FingerprintID:  1,
		DeviceID:       "test-device-" + email,
		ForbiddenCount: forbidden,
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
	return id
}

// thrRow 是直接查库拿到的行 —— forbidden_count 与 status_until 只能这样断。
type thrRow struct {
	status         string
	statusUntil    sql.NullInt64
	forbiddenCount int
	lastError      sql.NullString
}

// raw 直接查库读一行。
func (f *thrFixture) raw(t *testing.T, id int64) thrRow {
	t.Helper()
	var r thrRow
	err := f.side.QueryRow(`SELECT status, status_until, forbidden_count, last_error
		FROM accounts WHERE id = ?`, id).
		Scan(&r.status, &r.statusUntil, &r.forbiddenCount, &r.lastError)
	if err != nil {
		t.Fatalf("旁路查库 id=%d: %v", id, err)
	}
	return r
}

// get 读一个账号(领域模型)。
func (f *thrFixture) get(t *testing.T, id int64) pool.Account {
	t.Helper()
	a, err := f.st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("读账号 id=%d: %v", id, err)
	}
	return a
}

// acquire 是取号的简写。
func (f *thrFixture) acquire(t *testing.T) pool.Lease {
	t.Helper()
	l, err := f.sch.Acquire(context.Background(), nil)
	if err != nil {
		t.Fatalf("取号: %v", err)
	}
	return l
}

// releaseForbidden 走整条链归还一个 403:Scheduler.Release(TriggerForbidden)。
//
// ⚠️ Params 留零值 ⇒ 阈值与嫌疑窗口由**调度器配的值**兜底 ——
// 这正是「阈值从策略注入调度器」这条链路的落点。
func (f *thrFixture) releaseForbidden(t *testing.T, l pool.Lease) pool.Transition {
	t.Helper()
	tr, err := f.sch.Release(context.Background(), l, pool.TriggerForbidden, pool.Params{})
	if err != nil {
		t.Fatalf("归还(403): %v", err)
	}
	return tr
}

// advanceTo 把「现在」推到某个时刻(固定时钟,不 sleep)。
func (f *thrFixture) advanceTo(t time.Time) { f.now = t }

// expireWindow 用**真状态机**模拟「窗口到期」:
// 读账号 ⇒ Step(TriggerTimeElapsed, Params{Now: 窗口之后}) ⇒ SetStatus 写回库。
//
// ⚠️ **绝对不许**直接 UPDATE accounts SET status='fresh' ——
// 那绕过了状态机,测不到「forbidden_count 原样保留」(L9)。
func (f *thrFixture) expireWindow(t *testing.T, id int64, at time.Time) pool.Transition {
	t.Helper()
	acc := f.get(t, id)
	tr, err := acc.Step(pool.TriggerTimeElapsed, pool.Params{Now: at})
	if err != nil {
		t.Fatalf("账号 id=%d 走窗口到期迁移: %v", id, err)
	}
	if tr.Next != pool.StatusFresh {
		t.Fatalf("账号 id=%d 窗口到期后应回到 fresh; 实际 %q", id, tr.Next)
	}
	if err := f.st.SetStatus(context.Background(), id, tr.Next, tr.Until, tr.Reason); err != nil {
		t.Fatalf("写回账号 id=%d 的状态: %v", id, err)
	}
	return tr
}

// T2.1 —— 计数 0 + 阈值 3 ⇒ 落库 suspect、forbidden_count = 1、status_until = now + 窗口。
//
// 断言的是「没到阈值就不封」:第 1 次 403 只让号进嫌疑窗口,计数照涨。
func TestReleaseForbiddenBelowThresholdSuspects(t *testing.T) {
	opts := pool.SchedulerOptions{}
	policy := pool.ForbiddenPolicy{Threshold: 3, Window: thrWindow}
	if err := policy.Apply(&opts); err != nil {
		t.Fatalf("策略注入: %v", err)
	}
	f := newThrFixture(t, opts)
	id := f.insert(t, "acct-1@example.invalid", 0)

	l := f.acquire(t)
	f.releaseForbidden(t, l)

	row := f.raw(t, id)
	if row.status != string(pool.StatusSuspect) {
		t.Fatalf("库里状态 = %q; 想要 suspect", row.status)
	}
	if row.forbiddenCount != 1 {
		t.Fatalf("forbidden_count = %d; 想要 1", row.forbiddenCount)
	}
	// ⚠️ status_until 落库是**整数秒** ⇒ 按秒比。
	want := thrBaseTime.Add(opts.SuspectWindow).Unix()
	if !row.statusUntil.Valid || row.statusUntil.Int64 != want {
		t.Fatalf("status_until = %v; 想要 %d(now + 窗口)", row.statusUntil, want)
	}
}

// T2.2 —— 计数 2 + 阈值 3 ⇒ 第 3 次 403 落库 banned、forbidden_count = 3。
//
// 断言的是「恰好等于阈值就封」:>= 而不是 >,少一次就永远封不了号。
func TestReleaseForbiddenAtThresholdBans(t *testing.T) {
	opts := pool.SchedulerOptions{}
	policy := pool.ForbiddenPolicy{Threshold: 3, Window: thrWindow}
	if err := policy.Apply(&opts); err != nil {
		t.Fatalf("策略注入: %v", err)
	}
	f := newThrFixture(t, opts)
	id := f.insert(t, "acct-1@example.invalid", 2)

	l := f.acquire(t)
	tr := f.releaseForbidden(t, l)
	if tr.Next != pool.StatusBanned {
		t.Fatalf("迁移结果 = %q; 想要 banned", tr.Next)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusBanned) {
		t.Fatalf("库里状态 = %q; 想要 banned", row.status)
	}
	if row.forbiddenCount != 3 {
		t.Fatalf("forbidden_count = %d; 想要 3", row.forbiddenCount)
	}
}

// T2.3 —— ⚠️ 钉住 L9:403 次数**跨窗口累计** ——
// suspect 到期回 fresh 时 forbidden_count 原样保留。
//
// ⚠️ 为什么这条最要紧:窗口到期时把计数清零 ⇒ 每次都从 0 开始 ⇒
// 阈值永远触发不了 ⇒ 被封的号会一直领用、一直失败(号越多越亏)。
func TestForbiddenCountAccumulatesAcrossSuspectWindow(t *testing.T) {
	opts := pool.SchedulerOptions{}
	policy := pool.ForbiddenPolicy{Threshold: 3, Window: thrWindow}
	if err := policy.Apply(&opts); err != nil {
		t.Fatalf("策略注入: %v", err)
	}
	window := opts.SuspectWindow
	f := newThrFixture(t, opts)
	id := f.insert(t, "acct-1@example.invalid", 0)

	// ① 第 1 次 403 ⇒ suspect,count = 1。
	l := f.acquire(t)
	f.releaseForbidden(t, l)
	row := f.raw(t, id)
	if row.status != string(pool.StatusSuspect) {
		t.Fatalf("第 1 次 403 后状态 = %q; 想要 suspect", row.status)
	}
	if row.forbiddenCount != 1 {
		t.Fatalf("第 1 次 403 后 forbidden_count = %d; 想要 1", row.forbiddenCount)
	}

	// ② 模拟窗口到期(真状态机)⇒ fresh,**count 仍是 1**。
	at := thrBaseTime.Add(window + time.Minute)
	f.advanceTo(at)
	f.expireWindow(t, id, at)
	row = f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("窗口到期后状态 = %q; 想要 fresh", row.status)
	}
	if row.forbiddenCount != 1 {
		t.Fatalf("窗口到期后 forbidden_count = %d; 想要 1(跨窗口累计,不许清零)", row.forbiddenCount)
	}

	// ③ 再 403 ⇒ count = 2。
	l = f.acquire(t)
	f.releaseForbidden(t, l)
	row = f.raw(t, id)
	if row.status != string(pool.StatusSuspect) {
		t.Fatalf("第 2 次 403 后状态 = %q; 想要 suspect", row.status)
	}
	if row.forbiddenCount != 2 {
		t.Fatalf("第 2 次 403 后 forbidden_count = %d; 想要 2", row.forbiddenCount)
	}

	// ④ 再到期 ⇒ fresh,count 仍是 2。
	at = at.Add(window + time.Minute)
	f.advanceTo(at)
	f.expireWindow(t, id, at)
	row = f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("第二次窗口到期后状态 = %q; 想要 fresh", row.status)
	}
	if row.forbiddenCount != 2 {
		t.Fatalf("第二次窗口到期后 forbidden_count = %d; 想要 2(跨窗口累计,不许清零)", row.forbiddenCount)
	}

	// ⑤ 第 3 次 403 ⇒ banned,count = 3 —— 跨窗口累计到了阈值。
	l = f.acquire(t)
	f.releaseForbidden(t, l)
	row = f.raw(t, id)
	if row.status != string(pool.StatusBanned) {
		t.Fatalf("第 3 次 403 后状态 = %q; 想要 banned(跨窗口累计到了阈值)", row.status)
	}
	if row.forbiddenCount != 3 {
		t.Fatalf("第 3 次 403 后 forbidden_count = %d; 想要 3", row.forbiddenCount)
	}
}

// T2.4 —— 阈值 0 ⇒ 连打 5 次 403 也**永不 banned**:每次都 suspect、forbidden_count 照涨。
//
// ⚠️ 钉住 L4 的端到端后果:阈值 0 是「明确不封号」,不是「用默认值」。
// 一旦被悄悄换成 3,第 3 次 403 就会把号封掉 —— 用户明确说了不要封。
func TestForbiddenWithoutThresholdNeverBans(t *testing.T) {
	// ⚠️ **opts 预填非零阈值**:从零值起步的话,「阈值确实是 0」没有鉴别力 ——
	// 预填 3 再用零阈值策略覆盖,才能证明「不封号」这个决定真的传到了调度器。
	opts := pool.SchedulerOptions{ForbiddenThreshold: pool.DefaultForbiddenThreshold}
	policy := pool.ForbiddenPolicy{Threshold: 0, Window: thrWindow}
	if err := policy.Apply(&opts); err != nil {
		t.Fatalf("策略注入: %v", err)
	}
	if opts.ForbiddenThreshold != 0 {
		t.Fatalf("零阈值策略注入后阈值应为 0; 实际得到 %d", opts.ForbiddenThreshold)
	}
	f := newThrFixture(t, opts)
	id := f.insert(t, "acct-1@example.invalid", 0)

	window := opts.SuspectWindow
	for i := 1; i <= 5; i++ {
		l := f.acquire(t)
		f.releaseForbidden(t, l)
		row := f.raw(t, id)
		if row.status != string(pool.StatusSuspect) {
			t.Fatalf("第 %d 次 403 后状态 = %q; 想要 suspect(阈值 0 时永不封)", i, row.status)
		}
		if row.forbiddenCount != i {
			t.Fatalf("第 %d 次 403 后 forbidden_count = %d; 想要 %d(计数照涨)", i, row.forbiddenCount, i)
		}
		// 让嫌疑窗口到期 ⇒ 号回到 fresh ⇒ 才能再打一次 403。
		if i < 5 {
			at := f.now.Add(window + time.Minute)
			f.advanceTo(at)
			f.expireWindow(t, id, at)
		}
	}
}

// T2.5 —— 用 DefaultForbiddenPolicy() 接线 ⇒ 第 3 次 403 ⇒ banned ——
// **证明默认值真的接上了**(不是只写在常量里)。
//
// ⚠️ 必须走 Apply:直接手填常量的话,「DefaultForbiddenPolicy() 与常量对得上」
// 这件事根本测不到 —— 构造函数与常量各写各的,照样全绿。
func TestDefaultPolicyBansOnThirdForbidden(t *testing.T) {
	opts := pool.SchedulerOptions{}
	if err := pool.DefaultForbiddenPolicy().Apply(&opts); err != nil {
		t.Fatalf("默认策略注入: %v", err)
	}
	if opts.ForbiddenThreshold != pool.DefaultForbiddenThreshold {
		t.Fatalf("默认策略接上的阈值 = %d; 想要 %d",
			opts.ForbiddenThreshold, pool.DefaultForbiddenThreshold)
	}
	f := newThrFixture(t, opts)
	id := f.insert(t, "acct-1@example.invalid", 0)

	window := opts.SuspectWindow
	for i := 1; i <= 3; i++ {
		l := f.acquire(t)
		f.releaseForbidden(t, l)
		row := f.raw(t, id)
		if i < 3 {
			if row.status != string(pool.StatusSuspect) {
				t.Fatalf("第 %d 次 403 后状态 = %q; 想要 suspect", i, row.status)
			}
			at := f.now.Add(window + time.Minute)
			f.advanceTo(at)
			f.expireWindow(t, id, at)
			continue
		}
		if row.status != string(pool.StatusBanned) {
			t.Fatalf("第 %d 次 403 后状态 = %q; 想要 banned(默认阈值 %d 真的接上了)",
				i, row.status, pool.DefaultForbiddenThreshold)
		}
		if row.forbiddenCount != 3 {
			t.Fatalf("forbidden_count = %d; 想要 3", row.forbiddenCount)
		}
	}
}

// T2.6 —— 封禁后:Acquire **拿不到**这个号(拿的是别的号);
// ListCandidates 的结果**不含**它。
//
// ⚠️ 断言的是「隔离真的生效」,不是「状态字段写对了」——
// 落库是 banned 但取号路径没看这个状态,等于没隔离。
//
// ⚠️⚠️ **必须覆盖两条取号路径**(任务评审 Important-1):
//
//	① 候选源(loader)路径:`opts.Candidates` 接上 `pool.NewLoader`
//	   ⇒ 候选来自 sqlite 的 `ListCandidates` SQL(SQL 侧过滤 `status = 'fresh'`);
//	② 默认路径:**不接**候选源 ⇒ `ListAccounts` + Go 侧 `Status != StatusFresh` 过滤
//	   (internal/pool/lease.go 的 pickCandidates)。
//
//	⚠️ **只覆盖①的后果**:Go 侧那道过滤**没有任何断言咬它** ——
//	把它删掉,全套测试照样全绿 ⇒ 它是「L11 承重实现」却没人钉住。
//	两个子场景**各自自建 fixture** —— 不许共用一个被候选源污染的调度器。
func TestBannedAccountIsNotPicked(t *testing.T) {
	// ---- ① 候选源(loader)路径 ----
	t.Run("候选源路径", func(t *testing.T) {
		opts := pool.SchedulerOptions{}
		// ⚠️ 用候选源(loader)⇒ 取号路径会走到 sqlite 的 ListCandidates SQL ——
		// 「banned 不在候选里」这条**结构上的**保证才有端到端的覆盖。
		opts.Candidates = pool.NewLoader(pool.LoaderOptions{Concurrency: 1, Multiplier: 3})
		// 阈值 1 ⇒ 第一次 403 就封,便于构造被封的号。
		policy := pool.ForbiddenPolicy{Threshold: 1, Window: thrWindow}
		if err := policy.Apply(&opts); err != nil {
			t.Fatalf("策略注入: %v", err)
		}
		f := newThrFixture(t, opts)

		// ⚠️ 先插 A 再插 B ⇒ A 的 id 更小;「先领到的应是 A」才有确定答案。
		idA := f.insert(t, "acct-a@example.invalid", 0)
		idB := f.insert(t, "acct-b@example.invalid", 0)

		l := f.acquire(t)
		if l.Account.ID != idA {
			t.Fatalf("先领到的应是 A(id=%d); 实际领到 id=%d", idA, l.Account.ID)
		}
		f.releaseForbidden(t, l)

		row := f.raw(t, idA)
		if row.status != string(pool.StatusBanned) {
			t.Fatalf("A 的状态 = %q; 想要 banned", row.status)
		}

		// ① ListCandidates 的结果不含被封的号。
		cands, err := f.st.ListCandidates(context.Background(), 0)
		if err != nil {
			t.Fatalf("列候选账号: %v", err)
		}
		for _, c := range cands {
			if c.ID == idA {
				t.Fatalf("候选里出现了被封的号 id=%d", idA)
			}
		}

		// ② Acquire 拿到的是**别的号**,不是被封的那个。
		l2 := f.acquire(t)
		if l2.Account.ID == idA {
			t.Fatalf("Acquire 拿到了被封的号 id=%d", idA)
		}
		if l2.Account.ID != idB {
			t.Fatalf("Acquire 拿到的号 id=%d; 想要 B(id=%d)", l2.Account.ID, idB)
		}
	})

	// ---- ② 默认路径(不接候选源)----
	//
	// ⚠️ **MaxCandidates = 1 是这条用例能「咬住」Go 侧过滤的关键**:
	//
	//	默认路径先把候选按「最少使用」排序,**再**截到 MaxCandidates。
	//	若 Go 侧那道 `status != fresh` 过滤被删掉,被封的 A 会混进候选列表 ——
	//	它与 B 的 used_count 相同、id 更小 ⇒ 排在前面 ⇒ **把 MaxCandidates 的预算整个吃掉**;
	//	`AcquireLease` 内部还有一道 `status = 'fresh'` 守卫(sqlite.go 的 claimAccount),
	//	所以 A 最终领不走,但 **B 也轮不到** ⇒ 池子 starve ⇒ 取号直接失败。
	//
	//	也就是说:这道过滤不是「多此一举的重复检查」,它是**唯一**保证
	//	「不可用的号不会吃掉取号预算」的东西。
	t.Run("默认路径", func(t *testing.T) {
		opts := pool.SchedulerOptions{MaxCandidates: 1}
		// ⚠️ **opts.Candidates 必须不设** ⇒ 走默认路径(ListAccounts + Go 侧过滤)。
		if opts.Candidates != nil {
			t.Fatalf("默认路径子场景不许接候选源")
		}
		// 阈值 1 ⇒ 第一次 403 就封,便于构造被封的号。
		policy := pool.ForbiddenPolicy{Threshold: 1, Window: thrWindow}
		if err := policy.Apply(&opts); err != nil {
			t.Fatalf("策略注入: %v", err)
		}
		f := newThrFixture(t, opts)

		// ⚠️ 先插 A 再插 B ⇒ A 的 id 更小;「先领到的应是 A」才有确定答案。
		idA := f.insert(t, "acct-a@example.invalid", 0)
		idB := f.insert(t, "acct-b@example.invalid", 0)

		// ① 先领 A ⇒ 打 403 把它封掉(阈值 1 ⇒ 第一次就封)。
		l := f.acquire(t)
		if l.Account.ID != idA {
			t.Fatalf("先领到的应是 A(id=%d); 实际领到 id=%d", idA, l.Account.ID)
		}
		f.releaseForbidden(t, l)
		row := f.raw(t, idA)
		if row.status != string(pool.StatusBanned) {
			t.Fatalf("A 的状态 = %q; 想要 banned", row.status)
		}

		// ② 再领 B 并**正常归还** —— 让两个号的 used_count 一致(都是 1)。
		//    ⚠️ 这一步是「让默认路径真的咬得住」的前提:
		//    used_count 相同 + A 的 id 更小 ⇒ 若不过滤,A 会排在 B **前面**。
		l = f.acquire(t)
		if l.Account.ID != idB {
			t.Fatalf("这一步该领到 B(id=%d); 实际领到 id=%d", idB, l.Account.ID)
		}
		if _, err := f.sch.Release(context.Background(), l, pool.TriggerSuccess, pool.Params{}); err != nil {
			t.Fatalf("归还(成功): %v", err)
		}
		if got := f.get(t, idB).UsedCount; got != 1 {
			t.Fatalf("B 的 used_count = %d; 想要 1", got)
		}

		// ③ 封禁 A 之后,默认路径取号**必须成功**,而且拿到的必须是 B。
		l = f.acquire(t)
		if l.Account.ID == idA {
			t.Fatalf("默认路径拿到了被封的号 id=%d", idA)
		}
		if l.Account.ID != idB {
			t.Fatalf("默认路径拿到的号 id=%d; 想要 B(id=%d)", l.Account.ID, idB)
		}
	})
}

// T2.7 —— banned **只能人工解禁**:TriggerManualEnable ⇒ fresh;
// 而 TriggerTimeElapsed 对 banned **报错**(没有「到期自动回池」的路,L12)。
//
// ⚠️ 为什么要有「自动回池」这条路就是错的:403 封禁的判据是「上游认死了这个号」,
// 到期并不会让它恢复;自动放回池里等于让一个死号一直领用、一直失败。
func TestBannedAccountRecoversOnlyManually(t *testing.T) {
	opts := pool.SchedulerOptions{}
	// 阈值 1 ⇒ 第一次 403 就封,便于构造被封的号。
	policy := pool.ForbiddenPolicy{Threshold: 1, Window: thrWindow}
	if err := policy.Apply(&opts); err != nil {
		t.Fatalf("策略注入: %v", err)
	}
	f := newThrFixture(t, opts)
	id := f.insert(t, "acct-1@example.invalid", 0)

	l := f.acquire(t)
	f.releaseForbidden(t, l)
	row := f.raw(t, id)
	if row.status != string(pool.StatusBanned) {
		t.Fatalf("库里状态 = %q; 想要 banned", row.status)
	}

	// ① 人工解禁 ⇒ fresh(并写回库)。
	acc := f.get(t, id)
	tr, err := acc.Step(pool.TriggerManualEnable, pool.Params{Now: thrBaseTime})
	if err != nil {
		t.Fatalf("人工解禁 banned 账号: %v", err)
	}
	if tr.Next != pool.StatusFresh {
		t.Fatalf("人工解禁后的状态 = %q; 想要 fresh", tr.Next)
	}
	if err := f.st.SetStatus(context.Background(), id, tr.Next, tr.Until, tr.Reason); err != nil {
		t.Fatalf("写回账号 id=%d 的状态: %v", id, err)
	}
	row = f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("解禁后库里状态 = %q; 想要 fresh", row.status)
	}

	// ② ⚠️ 时间到期对 banned **报错** —— 没有「到期自动回池」的路。
	//    时刻取得很远(3 天后),证明「等久一点也不会自己回来」。
	if _, err := acc.Step(pool.TriggerTimeElapsed, pool.Params{Now: thrBaseTime.Add(72 * time.Hour)}); !errors.Is(err, pool.ErrIllegalTransition) {
		t.Fatalf("banned 账号走时间到期的错误 = %v; 想要 ErrIllegalTransition(没有自动回池的路)", err)
	}
}

// T2.8 —— ⚠️ 钉住 L8:两条时间线不许串 ——
// 额度用完走 quota_exhausted + 自己的恢复时刻,**403 阈值不影响它**;
// 反过来,额度到期回 fresh 也**不清** forbidden_count。
//
// ⚠️ 用户规格原话:「429 切账号打冷却标记,但和额度时间不相干」。
// 403 的嫌疑窗口是秒~分,额度的恢复是小时~天 —— 串起来就会出现
// 「额度到期把号放回池,而它早就被 403 封了」。
func TestQuotaRecoveryIndependentFromForbiddenThreshold(t *testing.T) {
	opts := pool.SchedulerOptions{}
	policy := pool.ForbiddenPolicy{Threshold: 3, Window: thrWindow}
	if err := policy.Apply(&opts); err != nil {
		t.Fatalf("策略注入: %v", err)
	}
	f := newThrFixture(t, opts)
	// ⚠️ 预置 forbidden_count = 5(**已经超过阈值 3**):
	// 这样「额度路径会不会被 403 阈值影响」才有鉴别力 ——
	// 计数低于阈值时,额度路径与 suspect 路径的差别看不出来。
	id := f.insert(t, "acct-1@example.invalid", 5)

	resetAt := thrBaseTime.Add(3 * time.Hour)
	l := f.acquire(t)
	tr, err := f.sch.Release(context.Background(), l, pool.TriggerQuotaExhausted, pool.Params{ResetAt: resetAt})
	if err != nil {
		t.Fatalf("归还(额度用完): %v", err)
	}
	if tr.Next != pool.StatusQuotaExhausted {
		t.Fatalf("额度用完后的状态 = %q; 想要 quota_exhausted(403 阈值不该插手)", tr.Next)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusQuotaExhausted) {
		t.Fatalf("库里状态 = %q; 想要 quota_exhausted", row.status)
	}
	if !row.statusUntil.Valid || row.statusUntil.Int64 != resetAt.Unix() {
		t.Fatalf("status_until = %v; 想要 %d(额度自己的恢复时刻)", row.statusUntil, resetAt.Unix())
	}
	if row.forbiddenCount != 5 {
		t.Fatalf("额度用完后 forbidden_count = %d; 想要 5(额度路径不许动 403 计数)", row.forbiddenCount)
	}

	// 额度到期 ⇒ 回 fresh,但 **forbidden_count 不清**。
	at := resetAt.Add(time.Minute)
	f.advanceTo(at)
	acc := f.get(t, id)
	tr, err = acc.Step(pool.TriggerTimeElapsed, pool.Params{Now: at})
	if err != nil {
		t.Fatalf("额度到期迁移: %v", err)
	}
	if tr.Next != pool.StatusFresh {
		t.Fatalf("额度到期后的状态 = %q; 想要 fresh", tr.Next)
	}
	if err := f.st.SetStatus(context.Background(), id, tr.Next, tr.Until, tr.Reason); err != nil {
		t.Fatalf("写回账号 id=%d 的状态: %v", id, err)
	}
	row = f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("额度到期后库里状态 = %q; 想要 fresh", row.status)
	}
	if row.forbiddenCount != 5 {
		t.Fatalf("额度到期后 forbidden_count = %d; 想要 5(额度到期不许清 403 计数)", row.forbiddenCount)
	}
}
