package pool_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/sqlite"

	// ⚠️ 旁路只读连接要用同一个驱动 —— 驱动名由 modernc 注册为 "sqlite"。
	_ "modernc.org/sqlite"
)

// baseTime 是测试里固定「现在」的基准时刻(整秒 —— 租约到期时刻按秒截断)。
//
// ⚠️ 所有测试都用它,**不用 time.Sleep** —— sleep 是 flaky 的根源。
var baseTime = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// fixture 是一次测试用的「池子 + 调度器 + 只读旁路连接」。
//
// ⚠️ 为什么要有旁路连接:租约字段(lease_token / lease_expires_at)与
// status_until 的「NULL vs 零时间」**不在 pool.Account 里**,
// 外部测试包又拿不到 sqlite.Store 的未导出 db 字段
// ⇒ 只能另开一条**只读**连接查同一个库文件(方案二)。
type fixture struct {
	st   *sqlite.Store
	side *sql.DB
	now  time.Time
	sch  *pool.Scheduler
}

// acctOpt 是插号时可调的字段。
type acctOpt struct {
	status    pool.Status
	until     time.Time
	used      int
	forbidden int
}

// newFixture 开一个时钟固定在 baseTime 的库与调度器。
//
// ⚠️ **调度器的时钟与 sqlite 的时钟必须指向同一个时刻** ——
// 领用/续租/回收三边对「现在」的理解不一致,测出来的都是假象。
func newFixture(t *testing.T, opts pool.SchedulerOptions) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.db")
	// ⚠️ 参数要和 sqlite.DefaultDSN 一致(尤其 _txlock=immediate)——
	// 否则测试里的事务行为和生产不一样,会漏掉锁相关的问题。
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	f := &fixture{now: baseTime}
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

// insert 插一个账号,返回它的 id。
func (f *fixture) insert(t *testing.T, email string, o acctOpt) int64 {
	t.Helper()
	status := o.status
	if status == "" {
		status = pool.StatusFresh
	}
	id, err := f.st.InsertAccount(context.Background(), pool.Account{
		Email:          email,
		AccessToken:    "test-access-token",
		RefreshToken:   "test-refresh-token",
		Status:         status,
		StatusUntil:    o.until,
		FingerprintID:  1,
		DeviceID:       "test-device-" + email,
		ForbiddenCount: o.forbidden,
		UsedCount:      o.used,
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
	return id
}

// get 读一个账号(领域模型)。
func (f *fixture) get(t *testing.T, id int64) pool.Account {
	t.Helper()
	a, err := f.st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("读账号 id=%d: %v", id, err)
	}
	return a
}

// rawRow 是直接查库拿到的行 —— 租约字段与「NULL vs 零时间」只能这样断。
type rawRow struct {
	status         string
	statusUntil    sql.NullInt64
	leaseToken     sql.NullString
	leaseExpiresAt sql.NullInt64
	lastError      sql.NullString
	forbiddenCount int
	usedCount      int
}

// raw 直接查库读一行。
func (f *fixture) raw(t *testing.T, id int64) rawRow {
	t.Helper()
	var r rawRow
	err := f.side.QueryRow(`SELECT status, status_until, lease_token, lease_expires_at,
		last_error, forbidden_count, used_count FROM accounts WHERE id = ?`, id).
		Scan(&r.status, &r.statusUntil, &r.leaseToken, &r.leaseExpiresAt,
			&r.lastError, &r.forbiddenCount, &r.usedCount)
	if err != nil {
		t.Fatalf("旁路查库 id=%d: %v", id, err)
	}
	return r
}

// acquire 是取号的简写。
func (f *fixture) acquire(t *testing.T, candidates []int64) pool.Lease {
	t.Helper()
	l, err := f.sch.Acquire(context.Background(), candidates)
	if err != nil {
		t.Fatalf("取号: %v", err)
	}
	return l
}

// ---- 取号类 ----

// A1 空池 ⇒ 没有可用账号。
func TestScheduler_AcquireEmptyPoolReturnsNoAvailable(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	_, err := f.sch.Acquire(context.Background(), nil)
	if !errors.Is(err, pool.ErrNoAvailableAccount) {
		t.Fatalf("空池取号的错误 = %v,想要 ErrNoAvailableAccount", err)
	}
}

// A2 领用后账号落 in_use,租约字段有值,到期时刻 = base + TTL。
func TestScheduler_AcquireSetsInUseAndLease(t *testing.T) {
	ttl := 3 * time.Minute
	f := newFixture(t, pool.SchedulerOptions{TTL: ttl})
	id := f.insert(t, "a2@example.com", acctOpt{})

	l := f.acquire(t, nil)
	if l.Account.ID != id {
		t.Fatalf("领到的账号 id = %d,想要 %d", l.Account.ID, id)
	}
	if l.Token == "" {
		t.Fatal("租约令牌是空串")
	}
	if l.Account.Status != pool.StatusInUse {
		t.Fatalf("租约里的状态 = %q,想要 in_use", l.Account.Status)
	}
	want := baseTime.Add(ttl)
	if !l.ExpiresAt.Equal(want) {
		t.Fatalf("ExpiresAt = %v,想要 %v", l.ExpiresAt, want)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusInUse) {
		t.Fatalf("库里状态 = %q,想要 in_use", row.status)
	}
	if !row.leaseToken.Valid || row.leaseToken.String != l.Token {
		t.Fatalf("库里 lease_token = %v,想要 %q", row.leaseToken, l.Token)
	}
	if !row.leaseExpiresAt.Valid || row.leaseExpiresAt.Int64 != want.Unix() {
		t.Fatalf("库里 lease_expires_at = %v,想要 %d", row.leaseExpiresAt, want.Unix())
	}
}

// A3 领用时 used_count +1。
func TestScheduler_AcquireIncrementsUsedCount(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "a3@example.com", acctOpt{})
	f.acquire(t, nil)
	if got := f.get(t, id).UsedCount; got != 1 {
		t.Fatalf("used_count = %d,想要 1", got)
	}
}

// A4 优先领「被用得最少」的号。
//
// ⚠️ 夹具的关键:按 id 排第一的 id1 的 used_count 是 1,而 id2 的 used_count 是 0
// ⇒ 「按 id 排」与「按 used_count 排」给出的答案不同,才测得出差异。
func TestScheduler_AcquirePrefersLeastUsed(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	f.insert(t, "a4-1@example.com", acctOpt{used: 1})
	id2 := f.insert(t, "a4-2@example.com", acctOpt{used: 0})
	f.insert(t, "a4-3@example.com", acctOpt{used: 2})

	l := f.acquire(t, nil)
	if l.Account.ID != id2 {
		t.Fatalf("领到的账号 id = %d,想要 %d(used_count 最少的那个)", l.Account.ID, id2)
	}
}

// A5 used_count 相同 ⇒ 取 id 小的。
func TestScheduler_AcquireBreaksTieByID(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id1 := f.insert(t, "a5-1@example.com", acctOpt{used: 2})
	f.insert(t, "a5-2@example.com", acctOpt{used: 2})

	l := f.acquire(t, nil)
	if l.Account.ID != id1 {
		t.Fatalf("领到的账号 id = %d,想要 %d(id 小的那个)", l.Account.ID, id1)
	}
}

// A6 非 fresh 的号跳过。
func TestScheduler_AcquireSkipsNonFresh(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	cool := f.insert(t, "a6-cool@example.com", acctOpt{
		status: pool.StatusCooldown,
		until:  baseTime.Add(time.Hour),
	})
	fresh := f.insert(t, "a6-fresh@example.com", acctOpt{})

	l := f.acquire(t, nil)
	if l.Account.ID != fresh {
		t.Fatalf("领到的账号 id = %d,想要 %d(fresh 的那个)", l.Account.ID, fresh)
	}
	if got := f.get(t, cool).Status; got != pool.StatusCooldown {
		t.Fatalf("cooldown 号的状态 = %q,想要 cooldown(不该被动过)", got)
	}
}

// A7 限定到不可领的号 ⇒ 领不到,且**不许**偷偷去领别的号。
func TestScheduler_AcquireRespectsRestriction(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	cool := f.insert(t, "a7-cool@example.com", acctOpt{
		status: pool.StatusCooldown,
		until:  baseTime.Add(time.Hour),
	})
	other := f.insert(t, "a7-other@example.com", acctOpt{})

	_, err := f.sch.Acquire(context.Background(), []int64{cool})
	if !errors.Is(err, pool.ErrNoAvailableAccount) {
		t.Fatalf("限定到 cooldown 号的错误 = %v,想要 ErrNoAvailableAccount", err)
	}
	if got := f.get(t, other).Status; got != pool.StatusFresh {
		t.Fatalf("没被限定的号状态 = %q,想要 fresh(不该被偷偷领走)", got)
	}
	if got := f.get(t, other).UsedCount; got != 0 {
		t.Fatalf("没被限定的号 used_count = %d,想要 0", got)
	}
}

// A8 租约过期但没被回收 ⇒ 先回收再领。
func TestScheduler_AcquireReclaimsExpiredLeaseThenRetries(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "a8@example.com", acctOpt{})
	f.acquire(t, nil)

	// 把时钟往前推过租约到期时刻 —— 状态仍是 in_use(没人回收)。
	f.now = baseTime.Add(10 * time.Minute)

	l := f.acquire(t, nil)
	if l.Account.ID != id {
		t.Fatalf("领到的账号 id = %d,想要 %d", l.Account.ID, id)
	}
	if got := f.get(t, id).Status; got != pool.StatusInUse {
		t.Fatalf("账号状态 = %q,想要 in_use", got)
	}
}

// A9 所有号都在用且租约没过期 ⇒ 还是没有可用号。
func TestScheduler_AcquireAllBusyReturnsNoAvailable(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	f.insert(t, "a9-1@example.com", acctOpt{})
	f.insert(t, "a9-2@example.com", acctOpt{})
	f.acquire(t, nil)
	f.acquire(t, nil)

	_, err := f.sch.Acquire(context.Background(), nil)
	if !errors.Is(err, pool.ErrNoAvailableAccount) {
		t.Fatalf("全部在用时的错误 = %v,想要 ErrNoAvailableAccount", err)
	}
}

// A10 TTL=0 ⇒ 用 DefaultLeaseTTL(断字面值 5 分钟)。
func TestScheduler_AcquireZeroTTLUsesDefault(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{TTL: 0})
	f.insert(t, "a10@example.com", acctOpt{})

	l := f.acquire(t, nil)
	want := baseTime.Add(5 * time.Minute)
	if !l.ExpiresAt.Equal(want) {
		t.Fatalf("ExpiresAt = %v,想要 %v(DefaultLeaseTTL)", l.ExpiresAt, want)
	}
	if pool.DefaultLeaseTTL != 5*time.Minute {
		t.Fatalf("DefaultLeaseTTL = %v,想要 5m", pool.DefaultLeaseTTL)
	}
}

// A11 MaxCandidates 封顶后仍按排序取第一个。
func TestScheduler_AcquireMaxCandidatesCapsPool(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{MaxCandidates: 1})
	least := f.insert(t, "a11-least@example.com", acctOpt{used: 0})
	f.insert(t, "a11-more@example.com", acctOpt{used: 1})

	l := f.acquire(t, nil)
	if l.Account.ID != least {
		t.Fatalf("领到的账号 id = %d,想要 %d(used_count=0 的那个)", l.Account.ID, least)
	}
}

// A12 领两次 ⇒ 拿到不同的号。
func TestScheduler_AcquireTwiceTakesDifferentAccounts(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	f.insert(t, "a12-1@example.com", acctOpt{})
	f.insert(t, "a12-2@example.com", acctOpt{})

	l1 := f.acquire(t, nil)
	l2 := f.acquire(t, nil)
	if l1.Account.ID == l2.Account.ID {
		t.Fatalf("两次领到同一个号 id=%d", l1.Account.ID)
	}
}

// ---- 归还类 ----

// B1 成功归还 ⇒ 回 fresh、租约字段清掉、**不写 last_error**。
func TestScheduler_ReleaseSuccessReturnsToFresh(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b1@example.com", acctOpt{})
	l := f.acquire(t, nil)

	if _, err := f.sch.Release(context.Background(), l, pool.TriggerSuccess, pool.Params{}); err != nil {
		t.Fatalf("归还: %v", err)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("库里状态 = %q,想要 fresh", row.status)
	}
	if row.leaseToken.Valid {
		t.Fatalf("lease_token = %q,想要 NULL", row.leaseToken.String)
	}
	if row.leaseExpiresAt.Valid {
		t.Fatalf("lease_expires_at = %d,想要 NULL", row.leaseExpiresAt.Int64)
	}
	if row.lastError.Valid && row.lastError.String != "" {
		t.Fatalf("last_error = %q,想要空(正常归还不该写)", row.lastError.String)
	}
}

// B2 归还后能立刻再领到同一个号。
func TestScheduler_ReleaseAllowsImmediateReacquire(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b2@example.com", acctOpt{})
	l := f.acquire(t, nil)

	if _, err := f.sch.Release(context.Background(), l, pool.TriggerSuccess, pool.Params{}); err != nil {
		t.Fatalf("归还: %v", err)
	}
	l2 := f.acquire(t, nil)
	if l2.Account.ID != id {
		t.Fatalf("再领到的账号 id = %d,想要 %d", l2.Account.ID, id)
	}
}

// B3 401 ⇒ need_refresh。
func TestScheduler_ReleaseUnauthorizedGoesNeedRefresh(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b3@example.com", acctOpt{})
	l := f.acquire(t, nil)

	tr, err := f.sch.Release(context.Background(), l, pool.TriggerUnauthorized, pool.Params{})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	if tr.Next != pool.StatusNeedRefresh {
		t.Fatalf("迁移结果 Next = %q,想要 need_refresh", tr.Next)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusNeedRefresh) {
		t.Fatalf("库里状态 = %q,想要 need_refresh", row.status)
	}
	if !row.lastError.Valid || row.lastError.String != "http_401" {
		t.Fatalf("last_error = %v,想要 http_401", row.lastError)
	}
}

// B4 429 ⇒ cooldown,status_until = base+90s。
func TestScheduler_ReleaseRateLimitedSetsCooldownUntil(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b4@example.com", acctOpt{})
	l := f.acquire(t, nil)

	_, err := f.sch.Release(context.Background(), l, pool.TriggerRateLimited,
		pool.Params{RetryAfter: 90 * time.Second})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusCooldown) {
		t.Fatalf("库里状态 = %q,想要 cooldown", row.status)
	}
	want := baseTime.Add(90 * time.Second).Unix()
	if !row.statusUntil.Valid || row.statusUntil.Int64 != want {
		t.Fatalf("status_until = %v,想要 %d", row.statusUntil, want)
	}
	if !row.lastError.Valid || row.lastError.String != "http_429" {
		t.Fatalf("last_error = %v,想要 http_429", row.lastError)
	}
}

// B5 403 ⇒ suspect,计数 +1(**阈值来自 SchedulerOptions**,调用方不给)。
func TestScheduler_ReleaseForbiddenCountsAndSuspects(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{ForbiddenThreshold: 3})
	id := f.insert(t, "b5@example.com", acctOpt{})
	l := f.acquire(t, nil)

	tr, err := f.sch.Release(context.Background(), l, pool.TriggerForbidden, pool.Params{})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	if tr.Next != pool.StatusSuspect {
		t.Fatalf("迁移结果 Next = %q,想要 suspect", tr.Next)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusSuspect) {
		t.Fatalf("库里状态 = %q,想要 suspect", row.status)
	}
	if row.forbiddenCount != 1 {
		t.Fatalf("forbidden_count = %d,想要 1", row.forbiddenCount)
	}
	if !row.lastError.Valid || row.lastError.String != "http_403" {
		t.Fatalf("last_error = %v,想要 http_403", row.lastError)
	}
}

// B6 达到阈值 ⇒ banned。
func TestScheduler_ReleaseForbiddenAtThresholdBans(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{ForbiddenThreshold: 3})
	id := f.insert(t, "b6@example.com", acctOpt{forbidden: 2})
	l := f.acquire(t, nil)

	tr, err := f.sch.Release(context.Background(), l, pool.TriggerForbidden, pool.Params{})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	if tr.Next != pool.StatusBanned {
		t.Fatalf("迁移结果 Next = %q,想要 banned", tr.Next)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusBanned) {
		t.Fatalf("库里状态 = %q,想要 banned", row.status)
	}
	if row.forbiddenCount != 3 {
		t.Fatalf("forbidden_count = %d,想要 3", row.forbiddenCount)
	}
}

// B7 额度用完 ⇒ quota_exhausted,status_until = ResetAt。
func TestScheduler_ReleaseQuotaExhaustedSetsResetAt(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b7@example.com", acctOpt{})
	l := f.acquire(t, nil)

	resetAt := baseTime.Add(6 * time.Hour)
	_, err := f.sch.Release(context.Background(), l, pool.TriggerQuotaExhausted,
		pool.Params{ResetAt: resetAt})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusQuotaExhausted) {
		t.Fatalf("库里状态 = %q,想要 quota_exhausted", row.status)
	}
	if !row.statusUntil.Valid || row.statusUntil.Int64 != resetAt.Unix() {
		t.Fatalf("status_until = %v,想要 %d", row.statusUntil, resetAt.Unix())
	}
	if !row.lastError.Valid || row.lastError.String != "quota_exhausted" {
		t.Fatalf("last_error = %v,想要 quota_exhausted", row.lastError)
	}
}

// B8 策略拒绝 ⇒ 回 fresh,**不进 403 计数**。
func TestScheduler_ReleaseContentPolicyKeepsAccountUsable(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b8@example.com", acctOpt{})
	l := f.acquire(t, nil)

	_, err := f.sch.Release(context.Background(), l, pool.TriggerContentPolicy, pool.Params{})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("库里状态 = %q,想要 fresh", row.status)
	}
	if row.forbiddenCount != 0 {
		t.Fatalf("forbidden_count = %d,想要 0(策略拒绝不进 403 计数)", row.forbiddenCount)
	}
}

// B9 临时故障 ⇒ 回 fresh。
func TestScheduler_ReleaseTransientKeepsAccountUsable(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b9@example.com", acctOpt{})
	l := f.acquire(t, nil)

	_, err := f.sch.Release(context.Background(), l, pool.TriggerTransient, pool.Params{})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("库里状态 = %q,想要 fresh", row.status)
	}
}

// B10 令牌对不上 ⇒ ErrLeaseLost,状态完全不变。
func TestScheduler_ReleaseUnknownTokenReturnsLeaseLost(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b10@example.com", acctOpt{})
	l := f.acquire(t, nil)

	bad := l
	bad.Token = "not-a-real-token"
	_, err := f.sch.Release(context.Background(), bad, pool.TriggerSuccess, pool.Params{})
	if !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusInUse) {
		t.Fatalf("库里状态 = %q,想要 in_use(不该被改动)", row.status)
	}
	if !row.leaseToken.Valid || row.leaseToken.String != l.Token {
		t.Fatalf("lease_token = %v,想要原样保留 %q", row.leaseToken, l.Token)
	}
}

// B11 号已被回收(状态回到 fresh)后再归还 ⇒ ErrLeaseLost,状态仍是 fresh。
func TestScheduler_ReleaseAfterReclaimReturnsLeaseLost(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b11@example.com", acctOpt{})
	l := f.acquire(t, nil)

	f.now = baseTime.Add(10 * time.Minute)
	if _, err := f.sch.Reclaim(context.Background(), time.Time{}); err != nil {
		t.Fatalf("回收: %v", err)
	}
	if got := f.get(t, id).Status; got != pool.StatusFresh {
		t.Fatalf("回收后状态 = %q,想要 fresh", got)
	}

	_, err := f.sch.Release(context.Background(), l, pool.TriggerSuccess, pool.Params{})
	if !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
	if got := f.get(t, id).Status; got != pool.StatusFresh {
		t.Fatalf("归还失败后状态 = %q,想要 fresh", got)
	}
}

// B12 非法迁移 ⇒ ErrIllegalTransition,租约仍被持有。
func TestScheduler_ReleaseIllegalTriggerRejected(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b12@example.com", acctOpt{})
	l := f.acquire(t, nil)

	_, err := f.sch.Release(context.Background(), l, pool.TriggerTimeElapsed, pool.Params{})
	if !errors.Is(err, pool.ErrIllegalTransition) {
		t.Fatalf("错误 = %v,想要 ErrIllegalTransition", err)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusInUse) {
		t.Fatalf("库里状态 = %q,想要 in_use(租约应仍被持有)", row.status)
	}
	if !row.leaseToken.Valid || row.leaseToken.String != l.Token {
		t.Fatalf("lease_token = %v,想要原样保留 %q", row.leaseToken, l.Token)
	}
	if !row.leaseExpiresAt.Valid {
		t.Fatal("lease_expires_at 没了(租约应仍被持有)")
	}
}

// B13 归还失败 ⇒ forbidden_count 不 +1(计数在归还之后,失败时整体回滚)。
func TestScheduler_ReleaseFailureDoesNotCountForbidden(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{ForbiddenThreshold: 3})
	id := f.insert(t, "b13@example.com", acctOpt{})
	l := f.acquire(t, nil)

	bad := l
	bad.Token = "not-a-real-token"
	_, err := f.sch.Release(context.Background(), bad, pool.TriggerForbidden, pool.Params{})
	if !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
	row := f.raw(t, id)
	if row.forbiddenCount != 0 {
		t.Fatalf("forbidden_count = %d,想要 0(失败时不该计数)", row.forbiddenCount)
	}
	if row.status != string(pool.StatusInUse) {
		t.Fatalf("库里状态 = %q,想要 in_use", row.status)
	}
}

// B14 归还不带解除时间 ⇒ status_until 是 NULL(必须查库才分得清)。
func TestScheduler_ReleaseZeroUntilStoresNull(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	id := f.insert(t, "b14@example.com", acctOpt{})
	l := f.acquire(t, nil)

	tr, err := f.sch.Release(context.Background(), l, pool.TriggerSuccess, pool.Params{})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	if !tr.Until.IsZero() {
		t.Fatalf("迁移结果 Until = %v,想要零值", tr.Until)
	}
	row := f.raw(t, id)
	if row.statusUntil.Valid {
		t.Fatalf("status_until = %d,想要 NULL", row.statusUntil.Int64)
	}
}

// B15 调用方显式给了阈值 ⇒ 调用方优先(调度器配的是 3,这里给 1)。
func TestScheduler_ReleaseCallerThresholdOverridesScheduler(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{ForbiddenThreshold: 3})
	id := f.insert(t, "b15@example.com", acctOpt{})
	l := f.acquire(t, nil)

	tr, err := f.sch.Release(context.Background(), l, pool.TriggerForbidden,
		pool.Params{ForbiddenThreshold: 1})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	if tr.Next != pool.StatusBanned {
		t.Fatalf("迁移结果 Next = %q,想要 banned(调用方给的阈值 1 优先)", tr.Next)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusBanned) {
		t.Fatalf("库里状态 = %q,想要 banned", row.status)
	}
	if row.forbiddenCount != 1 {
		t.Fatalf("forbidden_count = %d,想要 1", row.forbiddenCount)
	}
}

// D1 403 的嫌疑窗口由**调度器**配(调用方不给)⇒ status_until = base + 调度器配的窗口。
//
// ⚠️ 这条是 L19「嫌疑窗口」那一半的鉴别力:
// 调度器配的窗口(2 分钟)必须与状态机的兜底(DefaultSuspectWindow = 30 分钟)**不同**,
// 否则「补齐」与「不补齐」行为完全一样,删掉补齐那两行也不会红。
func TestScheduler_ReleaseForbiddenUsesSchedulerSuspectWindow(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{
		ForbiddenThreshold: 3,
		SuspectWindow:      2 * time.Minute,
	})
	id := f.insert(t, "d1@example.com", acctOpt{})
	l := f.acquire(t, nil)

	_, err := f.sch.Release(context.Background(), l, pool.TriggerForbidden, pool.Params{})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusSuspect) {
		t.Fatalf("库里状态 = %q,想要 suspect", row.status)
	}
	want := baseTime.Add(2 * time.Minute).Unix()
	if !row.statusUntil.Valid || row.statusUntil.Int64 != want {
		t.Fatalf("status_until = %v,想要 %d(调度器配的嫌疑窗口)", row.statusUntil, want)
	}
}

// D2 调度器的阈值是 0 ⇒ **不封号,只累计**(L20)。
//
// ⚠️ 这条钉的是「403 会不会封号」这条载荷规则:
// 阈值 0 时 403 只能把号推进嫌疑窗口并累计 forbidden_count,**不许**直接封号。
// 夹具特意让 forbidden_count 已经是 2(再 +1 就是 3)——
// 即便次数到了 3,阈值 0 也不许封号。
func TestScheduler_ReleaseForbiddenZeroThresholdOnlyCounts(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{ForbiddenThreshold: 0})
	id := f.insert(t, "d2@example.com", acctOpt{forbidden: 2})
	l := f.acquire(t, nil)

	tr, err := f.sch.Release(context.Background(), l, pool.TriggerForbidden, pool.Params{})
	if err != nil {
		t.Fatalf("归还: %v", err)
	}
	if tr.Next != pool.StatusSuspect {
		t.Fatalf("迁移结果 Next = %q,想要 suspect(阈值 0 ⇒ 不封号)", tr.Next)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusSuspect) {
		t.Fatalf("库里状态 = %q,想要 suspect(阈值 0 ⇒ 不封号)", row.status)
	}
	if row.forbiddenCount != 3 {
		t.Fatalf("forbidden_count = %d,想要 3(只累计,不封号)", row.forbiddenCount)
	}
}

// ---- 续租 / 回收类 ----

// C1 续租把到期时刻往后推。
func TestScheduler_RenewExtendsExpiry(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{TTL: 5 * time.Minute})
	f.insert(t, "c1@example.com", acctOpt{})
	l := f.acquire(t, nil)

	// 往前推一分钟再续租 —— 到期时刻应当以「续租那一刻」为基准。
	f.now = baseTime.Add(time.Minute)
	l2, err := f.sch.Renew(context.Background(), l.Token, 5*time.Minute)
	if err != nil {
		t.Fatalf("续租: %v", err)
	}
	want := baseTime.Add(time.Minute).Add(5 * time.Minute)
	if !l2.ExpiresAt.Equal(want) {
		t.Fatalf("续租后 ExpiresAt = %v,想要 %v", l2.ExpiresAt, want)
	}
	if !l2.ExpiresAt.After(l.ExpiresAt) {
		t.Fatalf("续租后 ExpiresAt = %v,没有比原来的 %v 更晚", l2.ExpiresAt, l.ExpiresAt)
	}
}

// C2 续一个错的令牌 ⇒ ErrLeaseLost。
func TestScheduler_RenewUnknownTokenReturnsLeaseLost(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{})
	f.insert(t, "c2@example.com", acctOpt{})
	f.acquire(t, nil)

	_, err := f.sch.Renew(context.Background(), "not-a-real-token", time.Minute)
	if !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
}

// C3 租约已过期 ⇒ 续不了。
func TestScheduler_RenewExpiredLeaseRejected(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{TTL: 5 * time.Minute})
	f.insert(t, "c3@example.com", acctOpt{})
	l := f.acquire(t, nil)

	f.now = baseTime.Add(10 * time.Minute)
	_, err := f.sch.Renew(context.Background(), l.Token, 5*time.Minute)
	if !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
}

// C4 回收过期租约 ⇒ 账号回 fresh,租约字段清掉。
func TestScheduler_ReclaimReturnsExpiredToFresh(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{TTL: 5 * time.Minute})
	id := f.insert(t, "c4@example.com", acctOpt{})
	f.acquire(t, nil)

	f.now = baseTime.Add(10 * time.Minute)
	n, err := f.sch.Reclaim(context.Background(), f.now)
	if err != nil {
		t.Fatalf("回收: %v", err)
	}
	if n != 1 {
		t.Fatalf("回收条数 = %d,想要 1", n)
	}
	row := f.raw(t, id)
	if row.status != string(pool.StatusFresh) {
		t.Fatalf("库里状态 = %q,想要 fresh", row.status)
	}
	if row.leaseToken.Valid {
		t.Fatalf("lease_token = %q,想要 NULL", row.leaseToken.String)
	}
	if row.leaseExpiresAt.Valid {
		t.Fatalf("lease_expires_at = %d,想要 NULL", row.leaseExpiresAt.Int64)
	}
}

// C5 租约没过期 ⇒ 不回收,状态不变。
func TestScheduler_ReclaimSkipsLiveLease(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{TTL: 5 * time.Minute})
	id := f.insert(t, "c5@example.com", acctOpt{})
	f.acquire(t, nil)

	n, err := f.sch.Reclaim(context.Background(), f.now)
	if err != nil {
		t.Fatalf("回收: %v", err)
	}
	if n != 0 {
		t.Fatalf("回收条数 = %d,想要 0", n)
	}
	if got := f.get(t, id).Status; got != pool.StatusInUse {
		t.Fatalf("状态 = %q,想要 in_use(不该被动过)", got)
	}
}

// C6 now 零值 ⇒ 用**调度器的时钟**回收。
//
// ⚠️ 夹具的关键:这里把整个时钟设到**未来**(base + 100 年),
// 于是「用真实时钟」的实现会因为租约还没到期而回收不到任何东西。
// ⇒ 只有真的用了调度器时钟(那个未来时刻)才能回收成功。
func TestScheduler_ReclaimZeroNowUsesSchedulerClock(t *testing.T) {
	f := newFixture(t, pool.SchedulerOptions{TTL: 5 * time.Minute})
	f.insert(t, "c6@example.com", acctOpt{})

	far := baseTime.AddDate(100, 0, 0)
	f.now = far
	f.acquire(t, nil)

	// 把调度器时钟推到租约到期之后。
	f.now = far.Add(10 * time.Minute)

	n, err := f.sch.Reclaim(context.Background(), time.Time{})
	if err != nil {
		t.Fatalf("回收: %v", err)
	}
	if n != 1 {
		t.Fatalf("回收条数 = %d,想要 1(应按调度器时钟判定过期)", n)
	}
}
