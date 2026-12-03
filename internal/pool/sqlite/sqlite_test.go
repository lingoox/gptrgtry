package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/pooltest"
)

// baseTime 是测试里固定「现在」的基准时刻。
//
// ⚠️ 所有测试都用它,**不用 time.Sleep** —— sleep 是 flaky 的根源。
var baseTime = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// testDSN 给测试用一份**完整**的 DSN ——
// 参数要和 DefaultDSN 一致(尤其 _txlock=immediate),
// 否则测试里的事务行为和生产不一样,会漏掉锁相关的问题。
func testDSN(t *testing.T) string {
	t.Helper()
	return "file:" + filepath.Join(t.TempDir(), "t.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
}

// newStore 开一个时钟固定在 baseTime 的库。
func newStore(t *testing.T) *Store {
	t.Helper()
	st, _ := newStoreClocked(t)
	return st
}

// newStoreClocked 开一个**时钟可改**的库,返回库与时钟指针。
//
// ⚠️ 需要「租约已过期」这类场景时,把 *clock 往前推就行 ——
// 绝不用 time.Sleep(那是 flaky 的来源)。
func newStoreClocked(t *testing.T) (*Store, *time.Time) {
	t.Helper()
	now := baseTime
	st, err := Open(testDSN(t), WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, &now
}

// insertWithStatus 插一个**指定状态**的账号,返回它的 id。
//
// ⚠️ **只有一个插号 helper** —— 早先这里有 `insertFresh` 与 `insertWithStatus`
// 两个几乎**逐字相同**的函数(评审 M240):除了 Status 之外一模一样,
// 将来给插号加字段(加 token、加列)只改一处 ⇒ 少一处漂移。
//
// ⚠️ 状态是**参数**而不是写死的:候选查询要验「只返回 fresh」,
// 测试就得能造出**非 fresh**的号(冷却中、被封禁的)。
func insertWithStatus(t *testing.T, st *Store, email string, status pool.Status) int64 {
	t.Helper()
	id, err := st.InsertAccount(context.Background(), pool.Account{
		Email:         email,
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        status,
		FingerprintID: 1,
		DeviceID:      "test-device-" + email,
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
	return id
}

// TestStoreSuite —— pool.Store 的契约套件跑在 SQLite 实现上。
//
// ⚠️ **时钟可变** —— T53.9 要证明「维护租约过期后能再认领」,
// 那就得让时间真的往前走 ⇒ 用注入的时钟推,不用 time.Sleep。
func TestStoreSuite(t *testing.T) {
	pooltest.RunStoreSuite(t, func(t *testing.T) (pool.Store, pooltest.Clock) {
		now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
		st, err := Open(testDSN(t), WithClock(func() time.Time { return now }))
		if err != nil {
			t.Fatalf("开库: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })
		return st, pooltest.Clock{
			Now:     func() time.Time { return now },
			Advance: func(d time.Duration) { now = now.Add(d) },
		}
	})
}

// Open 必须把 schema 建好 —— 库文件是**新建**的,
// 没有这一步,后面每一条 SQL 都会报 "no such table: accounts"。
func TestOpen_CreatesSchema(t *testing.T) {
	st, err := Open(testDSN(t))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	var n int
	err = st.db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='accounts'`).Scan(&n)
	if err != nil {
		t.Fatalf("查 sqlite_master: %v", err)
	}
	if n != 1 {
		t.Fatalf("accounts 表的数量 = %d,想要 1", n)
	}
}

// TestInsertGet_RoundTrip 插入一个**字段全满**的账号,读回来逐字段相等。
func TestInsertGet_RoundTrip(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	remaining := 7
	want := pool.Account{
		Email:          "test@example.com",
		AccessToken:    "test-access-token",
		RefreshToken:   "test-refresh-token",
		Status:         pool.StatusCooldown,
		StatusUntil:    baseTime.Add(time.Hour),
		FingerprintID:  42,
		DeviceID:       "test-device-id",
		ImageRemaining: &remaining,
		ImageResetAt:   baseTime.Add(2 * time.Hour),
		QuotaCheckedAt: baseTime.Add(time.Minute),
		ForbiddenCount: 3,
		UsedCount:      5,
		LastError:      "upstream 429",
		ProxyURL:       "http://127.0.0.1:1080",
		ProxyIdentity:  "test-proxy-identity",
	}

	id, err := st.InsertAccount(ctx, want)
	if err != nil {
		t.Fatalf("InsertAccount: %v", err)
	}
	got, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}

	if got.ID != id {
		t.Errorf("id = %d,想要 %d", got.ID, id)
	}
	if got.Email != want.Email {
		t.Errorf("email = %q,想要 %q", got.Email, want.Email)
	}
	if got.AccessToken != want.AccessToken || got.RefreshToken != want.RefreshToken {
		t.Errorf("token 往返不对: %q / %q", got.AccessToken, got.RefreshToken)
	}
	if got.Status != want.Status {
		t.Errorf("status = %q,想要 %q", got.Status, want.Status)
	}
	if !got.StatusUntil.Equal(want.StatusUntil) {
		t.Errorf("status_until = %v,想要 %v", got.StatusUntil, want.StatusUntil)
	}
	if got.FingerprintID != want.FingerprintID || got.DeviceID != want.DeviceID {
		t.Errorf("指纹/设备往返不对: %d / %q", got.FingerprintID, got.DeviceID)
	}
	if got.ImageRemaining == nil {
		t.Fatal("image_remaining 是 nil,想要非 nil")
	}
	if *got.ImageRemaining != 7 {
		t.Errorf("image_remaining = %d,想要 7", *got.ImageRemaining)
	}
	if !got.ImageResetAt.Equal(want.ImageResetAt) {
		t.Errorf("image_reset_at = %v,想要 %v", got.ImageResetAt, want.ImageResetAt)
	}
	if !got.QuotaCheckedAt.Equal(want.QuotaCheckedAt) {
		t.Errorf("quota_checked_at = %v,想要 %v", got.QuotaCheckedAt, want.QuotaCheckedAt)
	}
	if got.ForbiddenCount != 3 || got.UsedCount != 5 {
		t.Errorf("计数往返不对: %d / %d", got.ForbiddenCount, got.UsedCount)
	}
	if got.LastError != want.LastError {
		t.Errorf("last_error = %q,想要 %q", got.LastError, want.LastError)
	}
	if got.ProxyURL != want.ProxyURL || got.ProxyIdentity != want.ProxyIdentity {
		t.Errorf("代理往返不对: %q / %q", got.ProxyURL, got.ProxyIdentity)
	}
	if !got.CreatedAt.Equal(baseTime) || !got.UpdatedAt.Equal(baseTime) {
		t.Errorf("时间戳不对: created=%v updated=%v", got.CreatedAt, got.UpdatedAt)
	}
}

// TestImageRemaining_NilAndZeroDistinct 「额度未知」与「额度用完」必须能分开。
//
// ⚠️ 把「还没查过」当成「用完了」会把好号下架 —— 所以这两个值必须各自往返。
func TestImageRemaining_NilAndZeroDistinct(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	idNil := insertWithStatus(t, st, "nil@example.com", pool.StatusFresh)
	got, err := st.GetAccount(ctx, idNil)
	if err != nil {
		t.Fatalf("GetAccount(nil): %v", err)
	}
	if got.ImageRemaining != nil {
		t.Errorf("image_remaining = %v,想要 nil", *got.ImageRemaining)
	}

	zero := 0
	idZero, err := st.InsertAccount(ctx, pool.Account{
		Email:          "zero@example.com",
		Status:         pool.StatusFresh,
		FingerprintID:  1,
		DeviceID:       "test-device-zero",
		ImageRemaining: &zero,
	})
	if err != nil {
		t.Fatalf("InsertAccount(zero): %v", err)
	}
	got, err = st.GetAccount(ctx, idZero)
	if err != nil {
		t.Fatalf("GetAccount(zero): %v", err)
	}
	if got.ImageRemaining == nil {
		t.Fatal("image_remaining 是 nil,想要非 nil 的 0")
	}
	if *got.ImageRemaining != 0 {
		t.Errorf("image_remaining = %d,想要 0", *got.ImageRemaining)
	}
}

func TestGetAccount_NotFound(t *testing.T) {
	st := newStore(t)
	_, err := st.GetAccount(context.Background(), 999)
	if !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("错误 = %v,想要 ErrNotFound", err)
	}
	if strings.Contains(err.Error(), "test@example.com") {
		t.Errorf("错误里出现了邮箱: %v", err)
	}
}

func TestGetAccountByEmail_NotFound(t *testing.T) {
	st := newStore(t)
	_, err := st.GetAccountByEmail(context.Background(), "test@example.com")
	if !errors.Is(err, pool.ErrNotFound) {
		t.Fatalf("错误 = %v,想要 ErrNotFound", err)
	}
	// ⚠️ 邮箱是凭据的一半 —— 错误文本里绝不能出现它。
	if strings.Contains(err.Error(), "test@example.com") {
		t.Errorf("错误里出现了邮箱: %v", err)
	}
}

func TestInsertAccount_DuplicateEmail(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	_, err := st.InsertAccount(ctx, pool.Account{
		Email:         "test@example.com",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-other",
	})
	if !errors.Is(err, pool.ErrEmailExists) {
		t.Fatalf("错误 = %v,想要 ErrEmailExists", err)
	}
}

// TestInsertAccount_EmailCaseInsensitive 邮箱不区分大小写 ——
// 归一化之后 "Test@Example.com" 与 "test@example.com" 必须是同一个号。
func TestInsertAccount_EmailCaseInsensitive(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	_, err := st.InsertAccount(ctx, pool.Account{
		Email:         "Test@Example.com",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-caps",
	})
	if !errors.Is(err, pool.ErrEmailExists) {
		t.Fatalf("错误 = %v,想要 ErrEmailExists", err)
	}
	got, err := st.GetAccountByEmail(ctx, "TEST@example.com")
	if err != nil {
		t.Fatalf("GetAccountByEmail: %v", err)
	}
	if got.Email != "test@example.com" {
		t.Errorf("email = %q,想要归一化后的 %q", got.Email, "test@example.com")
	}
}

// TestUpdateAccount_KeepsStatus UpdateAccount 只能改资料字段 ——
// status 与租约字段(lease_token)必须原封不动。
func TestUpdateAccount_KeepsStatus(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}

	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	a.AccessToken = "test-access-token-2"
	a.ProxyURL = "http://127.0.0.1:1081"
	a.ProxyIdentity = "test-proxy-identity-2"
	if err := st.UpdateAccount(ctx, a); err != nil {
		t.Fatalf("UpdateAccount: %v", err)
	}

	got, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount(改后): %v", err)
	}
	if got.Status != pool.StatusInUse {
		t.Errorf("status = %q,想要 %q", got.Status, pool.StatusInUse)
	}
	if got.AccessToken != "test-access-token-2" {
		t.Errorf("access_token = %q,想要改后的值", got.AccessToken)
	}
	if got.ProxyURL != "http://127.0.0.1:1081" {
		t.Errorf("proxy_url = %q,想要改后的值", got.ProxyURL)
	}

	var leaseToken sql.NullString
	if err := st.db.QueryRow(`SELECT lease_token FROM accounts WHERE id = ?`, id).Scan(&leaseToken); err != nil {
		t.Fatalf("查 lease_token: %v", err)
	}
	if leaseToken.String != lease.Token {
		t.Errorf("lease_token = %q,想要 %q", leaseToken.String, lease.Token)
	}
}

func TestListAccounts_OrderedByID(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id1 := insertWithStatus(t, st, "a@example.com", pool.StatusFresh)
	id2 := insertWithStatus(t, st, "b@example.com", pool.StatusFresh)
	id3 := insertWithStatus(t, st, "c@example.com", pool.StatusFresh)

	list, err := st.ListAccounts(ctx)
	if err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("账号数 = %d,想要 3", len(list))
	}
	want := []int64{id1, id2, id3}
	for i, a := range list {
		if a.ID != want[i] {
			t.Errorf("第 %d 个账号 id = %d,想要 %d", i, a.ID, want[i])
		}
	}
}

// TestTimestamps_TruncatedToSecond 时间戳一律秒精度。
func TestTimestamps_TruncatedToSecond(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	nanotime := baseTime.Add(123456789 * time.Nanosecond)
	id, err := st.InsertAccount(ctx, pool.Account{
		Email:          "test@example.com",
		Status:         pool.StatusCooldown,
		StatusUntil:    nanotime,
		ImageResetAt:   nanotime,
		QuotaCheckedAt: nanotime,
		FingerprintID:  1,
		DeviceID:       "test-device-id",
	})
	if err != nil {
		t.Fatalf("InsertAccount: %v", err)
	}
	got, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	want := nanotime.Truncate(time.Second)
	if !got.StatusUntil.Equal(want) {
		t.Errorf("status_until = %v,想要 %v", got.StatusUntil, want)
	}
	if !got.ImageResetAt.Equal(want) {
		t.Errorf("image_reset_at = %v,想要 %v", got.ImageResetAt, want)
	}
	if !got.QuotaCheckedAt.Equal(want) {
		t.Errorf("quota_checked_at = %v,想要 %v", got.QuotaCheckedAt, want)
	}
}

// ---- 租约 ----

func TestAcquireLease_SetsInUse(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	if lease.Token == "" {
		t.Error("租约令牌是空的")
	}
	if lease.ExpiresAt.IsZero() {
		t.Error("租约到期时间是零值")
	}
	if !lease.ExpiresAt.Equal(baseTime.Add(time.Minute)) {
		t.Errorf("expires_at = %v,想要 %v", lease.ExpiresAt, baseTime.Add(time.Minute))
	}
	if lease.Account.ID != id {
		t.Errorf("领到的账号 id = %d,想要 %d", lease.Account.ID, id)
	}
	if lease.Account.Status != pool.StatusInUse {
		t.Errorf("status = %q,想要 %q", lease.Account.Status, pool.StatusInUse)
	}
	if !lease.Account.StatusUntil.Equal(lease.ExpiresAt) {
		t.Errorf("status_until = %v,想要 %v", lease.Account.StatusUntil, lease.ExpiresAt)
	}
}

func TestAcquireLease_SecondCallTakesAnother(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id1 := insertWithStatus(t, st, "a@example.com", pool.StatusFresh)
	id2 := insertWithStatus(t, st, "b@example.com", pool.StatusFresh)

	first, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("第一次 AcquireLease: %v", err)
	}
	second, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("第二次 AcquireLease: %v", err)
	}
	if first.Account.ID == second.Account.ID {
		t.Fatalf("两次领到了同一个账号 id=%d", first.Account.ID)
	}
	if first.Account.ID != id1 || second.Account.ID != id2 {
		t.Errorf("领到的账号 = %d / %d,想要 %d / %d", first.Account.ID, second.Account.ID, id1, id2)
	}

	// 第三个号没有了 —— 已被领走的两个都是 in_use,取不到。
	if _, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute}); !errors.Is(err, pool.ErrNoAvailableAccount) {
		t.Fatalf("错误 = %v,想要 ErrNoAvailableAccount", err)
	}

	// ⚠️ 端到端这一段看不出 UPDATE 里的 status='fresh' 守卫在不在
	// (候选的 SELECT 本来就只取 fresh),所以这里再白盒地验一次:
	// 守卫没了,同一个号就能被两个租约同时领走。
	staleCandidateIsRejected(t, st)
}

// staleCandidateIsRejected 验「过时的候选必须被 UPDATE 里的 status='fresh' 挡下来」。
//
// ⚠️ 候选列表是 SELECT 出来的,可能已经过时 ——
// 两个事务抢同一个号时,后来者手里的候选里已经有号不是 fresh 了。
// 去掉那道守卫,同一个号会被两个租约同时领走。
func staleCandidateIsRejected(t *testing.T, st *Store) {
	t.Helper()
	ctx := context.Background()
	id := insertWithStatus(t, st, "stale@example.com", pool.StatusFresh)

	err := st.runInTx(ctx, func(q querier) error {
		ids, err := candidateIDs(ctx, q, nil)
		if err != nil {
			return err
		}
		found := false
		for _, cand := range ids {
			if cand == id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("候选里没有 id=%d,候选 = %v", id, ids)
		}
		// 模拟「候选列表出来之后,这个号被改成了 cooldown」。
		if _, err := q.ExecContext(ctx, `UPDATE accounts SET status = 'cooldown' WHERE id = ?`, id); err != nil {
			return err
		}
		claimed, err := claimAccount(ctx, q, id, "test-lease-token", baseTime.Add(time.Minute), baseTime)
		if err != nil {
			return err
		}
		if claimed {
			t.Error("候选已经过时(不是 fresh),claimAccount 却把它领走了")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("runInTx: %v", err)
	}
}

func TestAcquireLease_RespectsCandidates(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	insertWithStatus(t, st, "a@example.com", pool.StatusFresh)
	id2 := insertWithStatus(t, st, "b@example.com", pool.StatusFresh)

	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{
		Candidates: []int64{id2},
		Now:        baseTime,
		TTL:        time.Minute,
	})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	if lease.Account.ID != id2 {
		t.Errorf("领到的账号 id = %d,想要 %d", lease.Account.ID, id2)
	}
}

func TestAcquireLease_SkipsNonFresh(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id, err := st.InsertAccount(ctx, pool.Account{
		Email:         "test@example.com",
		Status:        pool.StatusCooldown,
		FingerprintID: 1,
		DeviceID:      "test-device-id",
	})
	if err != nil {
		t.Fatalf("InsertAccount: %v", err)
	}
	if _, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute}); !errors.Is(err, pool.ErrNoAvailableAccount) {
		t.Fatalf("错误 = %v,想要 ErrNoAvailableAccount", err)
	}
	// 冷却中的号不该被动过。
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusCooldown {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusCooldown)
	}
}

func TestRenewLease_Extends(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	renewed, err := st.RenewLease(ctx, lease.Token, 10*time.Minute)
	if err != nil {
		t.Fatalf("RenewLease: %v", err)
	}
	if !renewed.ExpiresAt.After(lease.ExpiresAt) {
		t.Errorf("续租后 expires_at = %v,想要大于 %v", renewed.ExpiresAt, lease.ExpiresAt)
	}
	if !renewed.ExpiresAt.Equal(baseTime.Add(10 * time.Minute)) {
		t.Errorf("expires_at = %v,想要 %v", renewed.ExpiresAt, baseTime.Add(10*time.Minute))
	}
	if renewed.Account.ID != lease.Account.ID {
		t.Errorf("续租后账号 id = %d,想要 %d", renewed.Account.ID, lease.Account.ID)
	}
}

func TestRenewLease_StaleToken(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	if _, err := st.RenewLease(ctx, "not-a-real-token", time.Minute); !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
}

// TestRenewLease_ExpiredLeaseIsRejected 过期租约不许续。
//
// ⚠️ 为什么这条重要:一个卡了很久的节点醒来,若能续一个**已经过期**的租约,
// 就能把「现在持有这个号的人」的租约抢走 —— 代码注释里担心的正是这个。
// 这条不变量必须有自己的测试,否则「续租宽容一点」的重构不会被测出来。
func TestRenewLease_ExpiredLeaseIsRejected(t *testing.T) {
	st, clock := newStoreClocked(t)
	ctx := context.Background()
	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)

	// 领 1 分钟的租约 ⇒ 到期时刻 = baseTime+1m。
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}

	// 把时钟推到租约到期之后。
	*clock = baseTime.Add(2 * time.Minute)

	if _, err := st.RenewLease(ctx, lease.Token, time.Minute); !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}

	// 续租没成功 ⇒ 到期时刻必须还是原来那个(不能被推后)。
	var expires sql.NullInt64
	if err := st.db.QueryRow(`SELECT lease_expires_at FROM accounts WHERE id = ?`, id).Scan(&expires); err != nil {
		t.Fatalf("查 lease_expires_at: %v", err)
	}
	want := baseTime.Add(time.Minute).Unix()
	if !expires.Valid || expires.Int64 != want {
		t.Errorf("lease_expires_at = %v,想要 %d", expires, want)
	}
}

func TestReleaseLease_BackToFresh(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	if err := st.ReleaseLease(ctx, lease.Token, pool.StatusFresh, time.Time{}); err != nil {
		t.Fatalf("ReleaseLease: %v", err)
	}

	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusFresh {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusFresh)
	}
	if a.LastError != "" {
		t.Errorf("last_error = %q,想要空", a.LastError)
	}

	var token sql.NullString
	var expires sql.NullInt64
	if err := st.db.QueryRow(`SELECT lease_token, lease_expires_at FROM accounts WHERE id = ?`, id).Scan(&token, &expires); err != nil {
		t.Fatalf("查租约字段: %v", err)
	}
	if token.Valid {
		t.Errorf("lease_token = %q,想要 NULL", token.String)
	}
	if expires.Valid {
		t.Errorf("lease_expires_at = %d,想要 NULL", expires.Int64)
	}
}

func TestReleaseLease_WithNextStatus(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	until := baseTime.Add(30 * time.Minute)
	if err := st.ReleaseLease(ctx, lease.Token, pool.StatusCooldown, until); err != nil {
		t.Fatalf("ReleaseLease: %v", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusCooldown {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusCooldown)
	}
	if !a.StatusUntil.Equal(until) {
		t.Errorf("status_until = %v,想要 %v", a.StatusUntil, until)
	}
}

// TestReleaseLease_StaleToken ABA 防护 —— 用旧令牌归还必须失败。
func TestReleaseLease_StaleToken(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	if err := st.ReleaseLease(ctx, lease.Token, pool.StatusFresh, time.Time{}); err != nil {
		t.Fatalf("第一次 ReleaseLease: %v", err)
	}
	// 同一个令牌再来一次 —— 必须被拒。
	if err := st.ReleaseLease(ctx, lease.Token, pool.StatusFresh, time.Time{}); !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
	// 账号状态不该被第二次归还改坏。
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusFresh {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusFresh)
	}
}

// TestReleaseLease_ABAStaleTokenCannotReleaseNewLease 真正的 ABA 场景。
//
// A 领了租约 → 租约过期 → 被回收 → B 领走了同一个号
// ⇒ A 迟到的归还不能把 B 的租约释放掉。
//
// ⚠️ 这与 TestReleaseLease_StaleToken 钉的是**两件事**:
//
//	那个钉「不能重复归还」(租约已清空),这个钉「A 的旧令牌不能动 B 的新租约」。
//	分布式阶段就靠后者 —— 节点 A 卡住、租约被别人接管、A 醒来的那一次迟到归还。
func TestReleaseLease_ABAStaleTokenCannotReleaseNewLease(t *testing.T) {
	st, clock := newStoreClocked(t)
	ctx := context.Background()
	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)

	// 1. A 领号,拿到 tokenA。
	tokenA, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease(A): %v", err)
	}

	// 2. 租约过期 ⇒ 被回收(账号回到 fresh,租约清空)。
	*clock = baseTime.Add(2 * time.Minute)
	n, err := st.ReclaimExpiredLeases(ctx, *clock)
	if err != nil {
		t.Fatalf("ReclaimExpiredLeases: %v", err)
	}
	if n != 1 {
		t.Fatalf("回收条数 = %d,想要 1", n)
	}

	// 3. B 领走同一个号,拿到 tokenB(必须与 tokenA 不同,否则没走到 ABA 场景)。
	leaseB, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: *clock, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease(B): %v", err)
	}
	if leaseB.Token == tokenA.Token {
		t.Fatal("B 的令牌与 A 相同 —— 这个测试没走到 ABA 场景")
	}
	if leaseB.Account.ID != id {
		t.Fatalf("B 领到的账号 id = %d,想要 %d", leaseB.Account.ID, id)
	}

	// 4. A 迟到的归还 ⇒ 必须被拒。
	if err := st.ReleaseLease(ctx, tokenA.Token, pool.StatusFresh, time.Time{}); !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}

	// 5. B 的租约必须原封不动:状态仍是 in_use,租约令牌仍是 B 的。
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusInUse {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusInUse)
	}
	var leaseToken sql.NullString
	if err := st.db.QueryRow(`SELECT lease_token FROM accounts WHERE id = ?`, id).Scan(&leaseToken); err != nil {
		t.Fatalf("查 lease_token: %v", err)
	}
	if leaseToken.String != leaseB.Token {
		t.Errorf("lease_token = %q,想要 %q", leaseToken.String, leaseB.Token)
	}
}

func TestReclaimExpiredLeases(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	idExpired := insertWithStatus(t, st, "expired@example.com", pool.StatusFresh)
	idAlive := insertWithStatus(t, st, "alive@example.com", pool.StatusFresh)

	if _, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute}); err != nil {
		t.Fatalf("AcquireLease(短租约): %v", err)
	}
	if _, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Hour}); err != nil {
		t.Fatalf("AcquireLease(长租约): %v", err)
	}

	n, err := st.ReclaimExpiredLeases(ctx, baseTime.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("ReclaimExpiredLeases: %v", err)
	}
	if n != 1 {
		t.Fatalf("回收条数 = %d,想要 1", n)
	}

	a, err := st.GetAccount(ctx, idExpired)
	if err != nil {
		t.Fatalf("GetAccount(过期号): %v", err)
	}
	if a.Status != pool.StatusFresh {
		t.Errorf("过期号 status = %q,想要 %q", a.Status, pool.StatusFresh)
	}
	var token sql.NullString
	if err := st.db.QueryRow(`SELECT lease_token FROM accounts WHERE id = ?`, idExpired).Scan(&token); err != nil {
		t.Fatalf("查 lease_token: %v", err)
	}
	if token.Valid {
		t.Errorf("lease_token = %q,想要 NULL", token.String)
	}

	b, err := st.GetAccount(ctx, idAlive)
	if err != nil {
		t.Fatalf("GetAccount(未过期号): %v", err)
	}
	if b.Status != pool.StatusInUse {
		t.Errorf("未过期号 status = %q,想要 %q", b.Status, pool.StatusInUse)
	}
}

// TestAcquireLease_ClaimGuardRejectsStaleCandidate 候选列表可能过时 ——
// 两个事务抢同一个号时,后来者手里的候选列表里已经有号不是 fresh 了。
//
// ⚠️ UPDATE 里的 `AND status='fresh'` 就是最后那道闸:
// 去掉它,同一个号会被两个租约同时领走(这正是 brief Step 9 要求变异自证的点)。
// 单线程的端到端测试看不出来(候选 SELECT 本身只取 fresh),
// 所以这里白盒地构造「候选过时」的场景,直接验这道闸。
func TestAcquireLease_ClaimGuardRejectsStaleCandidate(t *testing.T) {
	st := newStore(t)
	staleCandidateIsRejected(t, st)
}

// ---- 状态与计数 ----

func TestSetStatus(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	until := baseTime.Add(10 * time.Minute)
	if err := st.SetStatus(ctx, id, pool.StatusCooldown, until, "upstream 429"); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusCooldown {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusCooldown)
	}
	if !a.StatusUntil.Equal(until) {
		t.Errorf("status_until = %v,想要 %v", a.StatusUntil, until)
	}
	if a.LastError != "upstream 429" {
		t.Errorf("last_error = %q,想要 %q", a.LastError, "upstream 429")
	}
}

// TestSetStatus_RejectsUnknownStatus 词表外的状态不许进库。
func TestSetStatus_RejectsUnknownStatus(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	if err := st.SetStatus(ctx, id, pool.Status("bogus"), time.Time{}, ""); err == nil {
		t.Fatal("词表外的状态居然被接受了")
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusFresh {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusFresh)
	}
}

// ---- P3-4 Task 1:M82(离开 in_use 清租约字段)与 M94(归还只认 in_use) ----

// leaseFields 直接查库里的租约字段。
//
// ⚠️ 租约字段**不在领域模型**里(pool.Account 里没有),
// 只看 GetAccount 的返回值是**测不出来**的 —— 必须查库。
func leaseFields(t *testing.T, st *Store, id int64) (sql.NullString, sql.NullInt64) {
	t.Helper()
	var token sql.NullString
	var expires sql.NullInt64
	if err := st.db.QueryRow(`SELECT lease_token, lease_expires_at FROM accounts WHERE id = ?`, id).Scan(&token, &expires); err != nil {
		t.Fatalf("查租约字段 id=%d: %v", id, err)
	}
	return token, expires
}

// TestSetStatus_LeavingInUseClearsLease M82:离开 in_use 时必须清掉租约字段。
//
// ⚠️ 为什么要有这条:租约字段残留会让后续的 ReleaseLease 拿着过期令牌还能改状态,
// 也会让「这个号是不是还被人占着」的判断失真。
func TestSetStatus_LeavingInUseClearsLease(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	// 前置条件:领用后租约字段必须有值,否则下面的断言是空的。
	before, _ := leaseFields(t, st, id)
	if !before.Valid || before.String != lease.Token {
		t.Fatalf("前置条件不成立:lease_token = %v,想要 %q", before, lease.Token)
	}

	if err := st.SetStatus(ctx, id, pool.StatusSuspect, baseTime.Add(10*time.Minute), "http_403"); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}

	token, expires := leaseFields(t, st, id)
	if token.Valid {
		t.Errorf("lease_token = %q,想要 NULL", token.String)
	}
	if expires.Valid {
		t.Errorf("lease_expires_at = %d,想要 NULL", expires.Int64)
	}
}

// TestSetStatus_ToInUseKeepsLease M82 的另一半:改成 in_use 时**不动**租约字段。
//
// ⚠️ 为什么要有这条:CASE 判据写反的话,会连 in_use 的租约一起清掉 ——
// 领用中的号当场变成「没有租约」的号,归还时必然对不上令牌。
func TestSetStatus_ToInUseKeepsLease(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}

	if err := st.SetStatus(ctx, id, pool.StatusInUse, baseTime.Add(10*time.Minute), ""); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}

	token, _ := leaseFields(t, st, id)
	if !token.Valid {
		t.Fatal("lease_token = NULL,想要原样保留")
	}
	if token.String != lease.Token {
		t.Errorf("lease_token = %q,想要 %q", token.String, lease.Token)
	}
}

// TestReleaseLease_FromNonInUseStatusIsRejected M94:状态不是 in_use 时不许归还。
//
// ⚠️ 必须用**裸 SQL**改 status,不能用 SetStatus ——
// 用了 SetStatus 的话 M82 会把令牌一起清掉,ReleaseLease 因**令牌不匹配**而失败,
// 测的就不是 M94 了(令牌对不上 ≠ 状态不对)。
//
// 这里模拟的是**撕裂写**:状态被别的路径改掉了,令牌却还在。
func TestReleaseLease_FromNonInUseStatusIsRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	// 裸 SQL 只改 status,**不动** lease_token / lease_expires_at。
	if _, err := st.db.Exec(`UPDATE accounts SET status = 'suspect' WHERE id = ?`, id); err != nil {
		t.Fatalf("裸 SQL 改 status: %v", err)
	}

	if err := st.ReleaseLease(ctx, lease.Token, pool.StatusFresh, time.Time{}); !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
	// 状态不该被这次失败的归还改掉。
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusSuspect {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusSuspect)
	}
}

// TestReleaseLease_FromFreshAccountIsRejected 没领用过的号,谁也还不了。
func TestReleaseLease_FromFreshAccountIsRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	if err := st.ReleaseLease(ctx, "no-such-token", pool.StatusFresh, time.Time{}); !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusFresh {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusFresh)
	}
}

// TestReleaseLease_FreshAccountWithRealTokenIsRejected M94 的边界:fresh 的号 + **真令牌**。
//
// ⚠️ 为什么要有这条:S4 传的是「库里根本不存在的令牌」,
// `WHERE lease_token = ?` 无论加不加 `AND status='in_use'` 都匹配不到行 ⇒ S4 改动前后都是绿的。
// 真正有判别力的是:**令牌确实存在**(撕裂写 —— 令牌残留、状态不是 in_use),此时归还必须被拒。
//
// ⚠️ 必须用**裸 SQL**写令牌:用 AcquireLease 会把 status 一起改成 in_use,那就变成 S3 了。
func TestReleaseLease_FreshAccountWithRealTokenIsRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	const token = "tok-x"
	if _, err := st.db.Exec(
		`UPDATE accounts SET lease_token = ?, lease_expires_at = ? WHERE id = ?`,
		token, baseTime.Add(time.Minute).Unix(), id,
	); err != nil {
		t.Fatalf("裸 SQL 写残留令牌: %v", err)
	}
	// 前置条件:令牌确实在库里(否则这条又变成 S4 那种「令牌不存在」的情形)。
	got, _ := leaseFields(t, st, id)
	if !got.Valid || got.String != token {
		t.Fatalf("前置条件不成立:lease_token = %v,想要 %q", got, token)
	}

	if err := st.ReleaseLease(ctx, token, pool.StatusFresh, time.Time{}); !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusFresh {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusFresh)
	}
}

// TestSetStatus_ReasonStillRecorded M82 的改动不能把 reason 写丢。
func TestSetStatus_ReasonStillRecorded(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	if err := st.SetStatus(ctx, id, pool.StatusSuspect, baseTime.Add(10*time.Minute), "http_403"); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.LastError != "http_403" {
		t.Errorf("last_error = %q,想要 %q", a.LastError, "http_403")
	}
}

// TestSetStatus_NonInUseWithResidualTokenClearsLease M82 的判别力:
// 一个**状态不是 in_use** 的号(裸 SQL 造的撕裂写:status=suspect 但令牌残留)
// ⇒ 再 SetStatus 成**另一个非 in_use 状态**时,租约字段**必须**被清成 NULL。
//
// ⚠️ 为什么要有这条:只钉「离开 in_use 时清」的话,
// 「非 in_use 的号不许留残留令牌」这条语义没人管 ——
// 实现写成「只有离开 in_use 才清」也能让 S1~S6 全绿。
//
// ⚠️ **两列都要断言**:只清一列骗不过这条测试。
func TestSetStatus_NonInUseWithResidualTokenClearsLease(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	const token = "tok-y"
	if _, err := st.db.Exec(
		`UPDATE accounts SET status = 'suspect', lease_token = ?, lease_expires_at = ? WHERE id = ?`,
		token, baseTime.Add(time.Minute).Unix(), id,
	); err != nil {
		t.Fatalf("裸 SQL 造撕裂写: %v", err)
	}
	// 前置条件:令牌确实残留(否则下面断言是空的)。
	before, _ := leaseFields(t, st, id)
	if !before.Valid || before.String != token {
		t.Fatalf("前置条件不成立:lease_token = %v,想要 %q", before, token)
	}

	if err := st.SetStatus(ctx, id, pool.StatusCooldown, baseTime.Add(10*time.Minute), "upstream 429"); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}

	leaseToken, expires := leaseFields(t, st, id)
	if leaseToken.Valid {
		t.Errorf("lease_token = %q,想要 NULL", leaseToken.String)
	}
	if expires.Valid {
		t.Errorf("lease_expires_at = %d,想要 NULL", expires.Int64)
	}
}

func TestIncrementForbidden_ReturnsNewCount(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	for i := 1; i <= 3; i++ {
		n, err := st.IncrementForbidden(ctx, id)
		if err != nil {
			t.Fatalf("第 %d 次 IncrementForbidden: %v", i, err)
		}
		if n != i {
			t.Errorf("第 %d 次返回 %d,想要 %d", i, n, i)
		}
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.ForbiddenCount != 3 {
		t.Errorf("forbidden_count = %d,想要 3", a.ForbiddenCount)
	}
}

func TestIncrementUsed(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	if err := st.IncrementUsed(ctx, id); err != nil {
		t.Fatalf("IncrementUsed: %v", err)
	}
	if err := st.IncrementUsed(ctx, id); err != nil {
		t.Fatalf("IncrementUsed: %v", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.UsedCount != 2 {
		t.Errorf("used_count = %d,想要 2", a.UsedCount)
	}
}

// remainingValue 把 *int 变成可读的值(nil 显示成 "nil")。
//
// ⚠️ 直接 %v 打指针只会打出一串地址 —— 失败信息里看不出
//
//	「未知被写成了 0」还是「写成了 5」,那就白红了。
func remainingValue(v *int) any {
	if v == nil {
		return "nil"
	}
	return *v
}

func TestSetQuota(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	resetAt := baseTime.Add(time.Hour)
	fortyTwo := 42
	if err := st.SetQuota(ctx, id, &fortyTwo, resetAt); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.ImageRemaining == nil || *a.ImageRemaining != 42 {
		t.Errorf("image_remaining = %v,想要 42", remainingValue(a.ImageRemaining))
	}
	if !a.ImageResetAt.Equal(resetAt) {
		t.Errorf("image_reset_at = %v,想要 %v", a.ImageResetAt, resetAt)
	}
	if !a.QuotaCheckedAt.Equal(baseTime) {
		t.Errorf("quota_checked_at = %v,想要 %v", a.QuotaCheckedAt, baseTime)
	}
}

// TestSetQuota_NilRemainingStoresNull 「额度未知」必须落成 SQL NULL ——
// ⚠️ 写成 0 就等于把「没查到额度」的号当成「额度用完」,好号会被白下架。
func TestSetQuota_NilRemainingStoresNull(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	resetAt := baseTime.Add(time.Hour)
	if err := st.SetQuota(ctx, id, nil, resetAt); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.ImageRemaining != nil {
		t.Errorf("image_remaining = %d,想要 nil(未知)", *a.ImageRemaining)
	}
}

// TestSetQuota_ZeroRemainingStoresZero 「额度用完了」(0)与「未知」(nil)必须能分开。
func TestSetQuota_ZeroRemainingStoresZero(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	resetAt := baseTime.Add(time.Hour)
	zero := 0
	if err := st.SetQuota(ctx, id, &zero, resetAt); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.ImageRemaining == nil {
		t.Fatal("image_remaining 是 nil,想要 0(用完了,不是未知)")
	}
	if *a.ImageRemaining != 0 {
		t.Errorf("image_remaining = %d,想要 0", *a.ImageRemaining)
	}
}

// TestSetQuota_WritesResetAtAndCheckedAt 额度重置时刻与「上次查到的时刻」都要落库。
func TestSetQuota_WritesResetAtAndCheckedAt(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	resetAt := baseTime.Add(time.Hour)
	five := 5
	if err := st.SetQuota(ctx, id, &five, resetAt); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if !a.ImageResetAt.Equal(resetAt) {
		t.Errorf("image_reset_at = %v,想要 %v", a.ImageResetAt, resetAt)
	}
	if a.QuotaCheckedAt.IsZero() {
		t.Error("quota_checked_at 是零值,想要非零(记下查过额度)")
	}
}

// TestSetQuota_UnknownAccount 不存在的账号要报错,而不是静默成功。
func TestSetQuota_UnknownAccount(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	five := 5
	err := st.SetQuota(ctx, 9999, &five, baseTime.Add(time.Hour))
	if err == nil {
		t.Fatal("SetQuota 对不存在的账号没报错")
	}
	if !errors.Is(err, pool.ErrNotFound) {
		t.Errorf("错误 = %v,想要 pool.ErrNotFound", err)
	}
}

// TestSetQuota_OverwritesPreviousValue 重写时不能留残值 ——
// ⚠️ 写 nil 必须把之前的 5 抹成 NULL,否则「未知」会变成「上次的额度」。
func TestSetQuota_OverwritesPreviousValue(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	five := 5
	if err := st.SetQuota(ctx, id, &five, baseTime.Add(time.Hour)); err != nil {
		t.Fatalf("第一次 SetQuota: %v", err)
	}
	if err := st.SetQuota(ctx, id, nil, baseTime.Add(2*time.Hour)); err != nil {
		t.Fatalf("第二次 SetQuota: %v", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.ImageRemaining != nil {
		t.Errorf("image_remaining = %d,想要 nil(不是残留的 5)", *a.ImageRemaining)
	}
}

// ---- 事务 ----

func TestWithTx_Commit(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	err := st.WithTx(ctx, func(tx pool.Store) error {
		_, err := tx.InsertAccount(ctx, pool.Account{
			Email:         "test@example.com",
			Status:        pool.StatusFresh,
			FingerprintID: 1,
			DeviceID:      "test-device-id",
		})
		return err
	})
	if err != nil {
		t.Fatalf("WithTx: %v", err)
	}
	list, err := st.ListAccounts(ctx)
	if err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("账号数 = %d,想要 1(改动应留下)", len(list))
	}
}

func TestWithTx_Rollback(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	boom := errors.New("boom")
	err := st.WithTx(ctx, func(tx pool.Store) error {
		if _, err := tx.InsertAccount(ctx, pool.Account{
			Email:         "test@example.com",
			Status:        pool.StatusFresh,
			FingerprintID: 1,
			DeviceID:      "test-device-id",
		}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("错误 = %v,想要 boom", err)
	}
	list, err := st.ListAccounts(ctx)
	if err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("账号数 = %d,想要 0(改动应回滚)", len(list))
	}
}

// TestWithTx_AcquireLeaseWorks 事务内可以领号 ——
// 这是 P3-4「领号 + used_count+1 放同一个事务」的前提。
func TestWithTx_AcquireLeaseWorks(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)

	var lease pool.Lease
	err := st.WithTx(ctx, func(tx pool.Store) error {
		l, err := tx.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
		if err != nil {
			return err
		}
		lease = l
		return nil
	})
	if err != nil {
		t.Fatalf("WithTx: %v", err)
	}
	if lease.Token == "" {
		t.Fatal("租约令牌是空的")
	}
	if lease.Account.ID != id {
		t.Errorf("领到的账号 id = %d,想要 %d", lease.Account.ID, id)
	}

	// 提交之后,状态必须是 in_use。
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusInUse {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusInUse)
	}
}

// TestWithTx_AcquireLeaseRollsBack 事务内领号后回滚 ⇒ 不能留下任何痕迹。
func TestWithTx_AcquireLeaseRollsBack(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)

	boom := errors.New("boom")
	err := st.WithTx(ctx, func(tx pool.Store) error {
		if _, err := tx.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("错误 = %v,想要 boom", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.Status != pool.StatusFresh {
		t.Errorf("status = %q,想要 %q(回滚后不该留下痕迹)", a.Status, pool.StatusFresh)
	}
	var leaseToken sql.NullString
	if err := st.db.QueryRow(`SELECT lease_token FROM accounts WHERE id = ?`, id).Scan(&leaseToken); err != nil {
		t.Fatalf("查 lease_token: %v", err)
	}
	if leaseToken.Valid {
		t.Errorf("lease_token = %q,想要 NULL(回滚后不该留下痕迹)", leaseToken.String)
	}
}

// TestWithTx_IncrementForbiddenWorks 事务内可以累加 403 计数 ——
// 这是 P3-9「计数 +1 与状态改 suspect 放同一个事务」的前提。
func TestWithTx_IncrementForbiddenWorks(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)

	var got int
	err := st.WithTx(ctx, func(tx pool.Store) error {
		n, err := tx.IncrementForbidden(ctx, id)
		if err != nil {
			return err
		}
		got = n
		return nil
	})
	if err != nil {
		t.Fatalf("WithTx: %v", err)
	}
	if got != 1 {
		t.Errorf("事务内返回的计数 = %d,想要 1", got)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.ForbiddenCount != 1 {
		t.Errorf("forbidden_count = %d,想要 1", a.ForbiddenCount)
	}
}

// TestWithTx_IncrementForbiddenRollsBack 事务内 +1 后回滚 ⇒ 计数不变。
func TestWithTx_IncrementForbiddenRollsBack(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)

	boom := errors.New("boom")
	err := st.WithTx(ctx, func(tx pool.Store) error {
		if _, err := tx.IncrementForbidden(ctx, id); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("错误 = %v,想要 boom", err)
	}
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.ForbiddenCount != 0 {
		t.Errorf("forbidden_count = %d,想要 0(回滚后不该留下痕迹)", a.ForbiddenCount)
	}
}

// TestWithTx_RenewLeaseWorks 事务内可以续租。
func TestWithTx_RenewLeaseWorks(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)

	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}

	var renewed pool.Lease
	err = st.WithTx(ctx, func(tx pool.Store) error {
		l, err := tx.RenewLease(ctx, lease.Token, 10*time.Minute)
		if err != nil {
			return err
		}
		renewed = l
		return nil
	})
	if err != nil {
		t.Fatalf("WithTx: %v", err)
	}
	if !renewed.ExpiresAt.After(lease.ExpiresAt) {
		t.Errorf("续租后 expires_at = %v,想要大于 %v", renewed.ExpiresAt, lease.ExpiresAt)
	}
	// 提交之后,库里的到期时刻必须就是续租后的那个。
	var expires sql.NullInt64
	if err := st.db.QueryRow(`SELECT lease_expires_at FROM accounts WHERE id = ?`, id).Scan(&expires); err != nil {
		t.Fatalf("查 lease_expires_at: %v", err)
	}
	if !expires.Valid || expires.Int64 != renewed.ExpiresAt.Unix() {
		t.Errorf("lease_expires_at = %v,想要 %d", expires, renewed.ExpiresAt.Unix())
	}
}

// TestWithTx_NestedStoreIsBound fn 拿到的 Store 是**绑定在事务上的**那个,
// 但它能看到事务内的未提交改动。
func TestWithTx_NestedStoreIsBound(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	err := st.WithTx(ctx, func(tx pool.Store) error {
		if tx == pool.Store(st) {
			t.Error("fn 拿到的 Store 与外层是同一个")
		}
		id, err := tx.InsertAccount(ctx, pool.Account{
			Email:         "test@example.com",
			Status:        pool.StatusFresh,
			FingerprintID: 1,
			DeviceID:      "test-device-id",
		})
		if err != nil {
			return err
		}
		// 事务内应当能读到自己刚写的(还没提交)的东西。
		got, err := tx.GetAccount(ctx, id)
		if err != nil {
			return err
		}
		if got.Email != "test@example.com" {
			t.Errorf("事务内读到的 email = %q", got.Email)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithTx: %v", err)
	}
}

// TestWithTx_NestedRejected 事务里再开事务必须**报错**,不能死等。
//
// ⚠️ 连接池上限是 1,内层 BeginTx 会一直等外层事务放连接 —— 那不是报错,是挂起。
func TestWithTx_NestedRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	err := st.WithTx(ctx, func(tx pool.Store) error {
		return tx.WithTx(ctx, func(pool.Store) error {
			t.Error("嵌套 WithTx 居然执行了")
			return nil
		})
	})
	if err == nil {
		t.Fatal("嵌套 WithTx 没有报错")
	}
}

// session_id 必须能原样往返 —— 它进 oai-session-id 头,不能丢。
//
// ⚠️ 这里**两条路径都要钉**:直接带 session_id 插入(钉 INSERT 的列),
// 以及事后用 UpdateAccount 改(钉 UPDATE 的列)。
// 只测后者的话,INSERT 漏掉这一列也测不出来。
func TestInsertGet_SessionIDRoundTrip(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	// ① 插入时就带上 session_id
	id, err := st.InsertAccount(ctx, pool.Account{
		Email:         "sess@example.com",
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-1",
		SessionID:     "test-session-1",
	})
	if err != nil {
		t.Fatalf("InsertAccount: %v", err)
	}
	got, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if got.SessionID != "test-session-1" {
		t.Errorf("插入后 session id = %q,想要 %q", got.SessionID, "test-session-1")
	}

	// ② 再用 UpdateAccount 改成另一个值
	got.SessionID = "test-session-2"
	if err := st.UpdateAccount(ctx, got); err != nil {
		t.Fatalf("UpdateAccount: %v", err)
	}
	got2, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if got2.SessionID != "test-session-2" {
		t.Errorf("更新后 session id = %q,想要 %q", got2.SessionID, "test-session-2")
	}
}

// 没设 session id 的账号:存成 NULL,读回来是空串。
func TestInsertGet_EmptySessionIDRoundTripsAsEmpty(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "nosess@example.com", pool.StatusFresh)
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if a.SessionID != "" {
		t.Errorf("没设 session id 时读回来 = %q,想要空串", a.SessionID)
	}
}

// 两个号共用一个 session id 必须被拒 —— 那等于「同一台浏览器登了两个号」。
func TestInsertAccount_DuplicateSessionIDRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	a1 := pool.Account{
		Email:         "dup1@example.com",
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-1",
		SessionID:     "test-session-shared",
	}
	if _, err := st.InsertAccount(ctx, a1); err != nil {
		t.Fatalf("插入第一个号: %v", err)
	}
	a2 := a1
	a2.Email = "dup2@example.com"
	a2.DeviceID = "test-device-2"
	if _, err := st.InsertAccount(ctx, a2); err == nil {
		t.Fatal("两个号共用一个 session id 时想要报错,却成功了")
	}
}

// device_id 不能是空串 —— 全批账号共用空串 =「同一台机器登了所有号」。
func TestInsertAccount_EmptyDeviceIDRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	_, err := st.InsertAccount(ctx, pool.Account{
		Email:         "nodev@example.com",
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "",
	})
	if err == nil {
		t.Fatal("空 device id 时想要报错,却成功了")
	}
	if strings.Contains(err.Error(), "nodev@example.com") {
		t.Errorf("错误文本里出现了邮箱: %v", err)
	}
}

// ---- P3-5 Task 1:M98(UpdateAccount 挡空 device_id)与 M99(session_id 撞车专属报错) ----

// T1.1 UpdateAccount 不许把 device_id 改成空串。
//
// ⚠️ 为什么这条重要:device_id 空 ⇒ EffectiveSessionID() 返回空串
// ⇒ 发出空的 oai-session-id 头(上游会当成「没有会话」)。
func TestUpdateAccount_EmptyDeviceIDRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	a.DeviceID = ""
	err = st.UpdateAccount(ctx, a)
	if err == nil {
		t.Fatal("device_id 为空时想要报错,却成功了")
	}
	if !strings.Contains(err.Error(), "设备 id 不能为空") {
		t.Errorf("错误文案 = %q,想要含 %q", err.Error(), "设备 id 不能为空")
	}
}

// T1.2 纯空格也算空 —— 挡空必须用 TrimSpace,不能只判 `== ""`。
func TestUpdateAccount_WhitespaceDeviceIDRejected(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	a.DeviceID = "   "
	err = st.UpdateAccount(ctx, a)
	if err == nil {
		t.Fatal("device_id 是空格时想要报错,却成功了")
	}
	if !strings.Contains(err.Error(), "设备 id 不能为空") {
		t.Errorf("错误文案 = %q,想要含 %q", err.Error(), "设备 id 不能为空")
	}
}

// T1.3 守卫必须在 UPDATE **之前** —— 挡下来之后原行一个字段都不能变。
//
// ⚠️ 判别力:如果守卫写在 UPDATE 之后(先改坏再报错),
// 这里就会看到 device_id 已经变成空串、fingerprint_id 也被改掉了。
func TestUpdateAccount_EmptyDeviceID_NoRowTouched(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "test@example.com", pool.StatusFresh)
	a, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	oldDeviceID := a.DeviceID
	oldFingerprintID := a.FingerprintID

	// 故意带一个别的 fingerprint_id:如果 UPDATE 真的跑了,它会被写进去。
	a.DeviceID = ""
	a.FingerprintID = 99
	// ⚠️ 这里用 Errorf 而不是 Fatalf:报错缺失与「行被改坏」是**两件事**,
	// 都要报出来 —— 守卫写在 UPDATE 之后的话,这条会同时看到两个症状。
	if err := st.UpdateAccount(ctx, a); err == nil {
		t.Error("device_id 为空时想要报错,却成功了")
	}

	got, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount(改后): %v", err)
	}
	if got.DeviceID != oldDeviceID {
		t.Errorf("device_id = %q,想要原值 %q(原行不该被改坏)", got.DeviceID, oldDeviceID)
	}
	if got.FingerprintID != oldFingerprintID {
		t.Errorf("fingerprint_id = %d,想要原值 %d(原行不该被改坏)", got.FingerprintID, oldFingerprintID)
	}
}

// T1.4 两个号共用一个 session id ⇒ 报错要**指名是会话 id 那一列**(M99)。
//
// ⚠️ 通用兜底文案只说「违反唯一性约束」,批量导入时看不出是哪一列撞的。
// ⚠️ 错误文本里**不许出现** session id 的值本身。
func TestInsertAccount_DuplicateSessionID_NamesColumn(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	const sharedSession = "test-session-shared-value"
	first := pool.Account{
		Email:         "sess1@example.com",
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-1",
		SessionID:     sharedSession,
	}
	if _, err := st.InsertAccount(ctx, first); err != nil {
		t.Fatalf("插入第一个号: %v", err)
	}
	second := first
	second.Email = "sess2@example.com"
	second.DeviceID = "test-device-2"
	_, err := st.InsertAccount(ctx, second)
	if err == nil {
		t.Fatal("两个号共用一个 session id 时想要报错,却成功了")
	}
	if !strings.Contains(err.Error(), "会话 id 已被占用") {
		t.Errorf("错误文案 = %q,想要含 %q", err.Error(), "会话 id 已被占用")
	}
	if strings.Contains(err.Error(), sharedSession) {
		t.Errorf("错误文本里出现了 session id 的值: %v", err)
	}
}

// T1.5 设备 id 撞车也要有自己的文案(回归护栏:别把 M99 的分支加歪了)。
func TestInsertAccount_DuplicateDeviceID_NamesColumn(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	first := pool.Account{
		Email:         "dev1@example.com",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-shared",
	}
	if _, err := st.InsertAccount(ctx, first); err != nil {
		t.Fatalf("插入第一个号: %v", err)
	}
	second := first
	second.Email = "dev2@example.com"
	_, err := st.InsertAccount(ctx, second)
	if err == nil {
		t.Fatal("两个号共用一个 device id 时想要报错,却成功了")
	}
	if !strings.Contains(err.Error(), "设备 id 已被占用") {
		t.Errorf("错误文案 = %q,想要含 %q", err.Error(), "设备 id 已被占用")
	}
}

// T1.6 邮箱重复 ⇒ 仍然是 pool.ErrEmailExists(M99 不能把它挤掉)。
func TestInsertAccount_DuplicateEmail_IsErrEmailExists(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	first := pool.Account{
		Email:         "dup@example.com",
		Status:        pool.StatusFresh,
		FingerprintID: 1,
		DeviceID:      "test-device-1",
	}
	if _, err := st.InsertAccount(ctx, first); err != nil {
		t.Fatalf("插入第一个号: %v", err)
	}
	second := first
	second.DeviceID = "test-device-2"
	_, err := st.InsertAccount(ctx, second)
	if !errors.Is(err, pool.ErrEmailExists) {
		t.Fatalf("错误 = %v,想要 ErrEmailExists", err)
	}
}

// T1.7 accounts 表**不许**有 exit_ip 列(P3-2/D4 的回归护栏)。
//
// ⚠️ 出口 IP 是代理层按 proxy_identity 解析出来的**结果**,不是账号的属性;
// 存一份会过期的值只会漂。
func TestSchema_NoExitIPColumn(t *testing.T) {
	st := newStore(t)

	rows, err := st.db.Query(`PRAGMA table_info(accounts)`)
	if err != nil {
		t.Fatalf("查 PRAGMA table_info(accounts): %v", err)
	}
	defer rows.Close()

	var cols []string
	for rows.Next() {
		var (
			cid       int
			name      string
			typ       string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dfltValue, &pk); err != nil {
			t.Fatalf("扫描列信息: %v", err)
		}
		cols = append(cols, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历列信息: %v", err)
	}
	if len(cols) == 0 {
		t.Fatal("accounts 表一列都没有 —— PRAGMA 没查到东西")
	}
	for _, c := range cols {
		if c == "exit_ip" {
			t.Errorf("accounts 表里出现了 exit_ip 列(列清单 = %v)", cols)
		}
	}
}

// ---- P3-7 Task 1:有界候选查询 ListCandidates ----

// setUsedCount 把某个号的 used_count 累加到 n。
//
// ⚠️ 走的是**公开原语** IncrementUsed,不用裸 SQL ——
// 裸 SQL 写的是「此刻的值」,而 IncrementUsed 是原子的读-改-写。
func setUsedCount(t *testing.T, st *Store, id int64, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		if err := st.IncrementUsed(context.Background(), id); err != nil {
			t.Fatalf("累加使用次数 id=%d: %v", id, err)
		}
	}
}

// idsOf 把候选账号列表变成 id 列表(便于断言顺序)。
func idsOf(accs []pool.Account) []int64 {
	ids := make([]int64, 0, len(accs))
	for _, a := range accs {
		ids = append(ids, a.ID)
	}
	return ids
}

// T1.1 候选里**只有 fresh 的号** —— 冷却中、被封禁的都不该出现。
//
// ⚠️ 为什么重要:非 fresh 的号混进候选,调度器会拿它去「试领」,
// 而 UPDATE 里的 status='fresh' 守卫会把它挡掉 ⇒ 白白浪费一次取号机会。
func TestListCandidates_OnlyFresh(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	fresh1 := insertWithStatus(t, st, "fresh1@example.com", pool.StatusFresh)
	fresh2 := insertWithStatus(t, st, "fresh2@example.com", pool.StatusFresh)
	fresh3 := insertWithStatus(t, st, "fresh3@example.com", pool.StatusFresh)
	insertWithStatus(t, st, "cooldown@example.com", pool.StatusCooldown)
	insertWithStatus(t, st, "banned@example.com", pool.StatusBanned)

	got, err := st.ListCandidates(ctx, 10)
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	want := []int64{fresh1, fresh2, fresh3}
	if !slices.Equal(idsOf(got), want) {
		t.Errorf("候选 id = %v,想要 %v", idsOf(got), want)
	}
	for _, a := range got {
		if a.Status != pool.StatusFresh {
			t.Errorf("候选里的账号 id=%d status = %q,想要 %q", a.ID, a.Status, pool.StatusFresh)
		}
	}
}

// T1.2 排序 = (used_count 升序, id 升序) —— 「被用得最少的先出去」。
//
// ⚠️ 插入顺序刻意让 used_count 最小的号拿到**最大的 id**,
// 而 used_count 相同的两个号拿到**相邻的 id** ——
// 只按 id 排、或只按 used_count 排(不排 id)的实现都会被立刻抓出来。
func TestListCandidates_OrdersByUsedCountThenID(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	used3 := insertWithStatus(t, st, "used3@example.com", pool.StatusFresh)
	setUsedCount(t, st, used3, 3)
	used1a := insertWithStatus(t, st, "used1a@example.com", pool.StatusFresh)
	setUsedCount(t, st, used1a, 1)
	used1b := insertWithStatus(t, st, "used1b@example.com", pool.StatusFresh)
	setUsedCount(t, st, used1b, 1)
	used0 := insertWithStatus(t, st, "used0@example.com", pool.StatusFresh)
	setUsedCount(t, st, used0, 0)

	got, err := st.ListCandidates(ctx, 10)
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	// used0(0) → used1a(1, id 小) → used1b(1, id 大) → used3(3)
	want := []int64{used0, used1a, used1b, used3}
	if !slices.Equal(idsOf(got), want) {
		t.Errorf("候选 id = %v,想要 %v", idsOf(got), want)
	}
}

// T1.3 limit 必须真的生效 —— 这是「有界」两个字的全部含义。
func TestListCandidates_RespectsLimit(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	var ids []int64
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		ids = append(ids, insertWithStatus(t, st, name+"@example.com", pool.StatusFresh))
	}

	got, err := st.ListCandidates(ctx, 2)
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("候选数 = %d,想要 2(limit=2)", len(got))
	}
	// 还得是**排序后的前两条**(used_count 相同 ⇒ id 小的在前)。
	want := ids[:2]
	if !slices.Equal(idsOf(got), want) {
		t.Errorf("候选 id = %v,想要 %v", idsOf(got), want)
	}
}

// T1.4 limit <= 0 表示**不限** —— 0 与负数都要给全量。
//
// ⚠️ 这条同时钉住「0 不等于「不要」」:把 limit<=0 当成「返回 0 条」
// 会让调用方一个号都取不到。
func TestListCandidates_LimitNonPositiveMeansUnlimited(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	for _, name := range []string{"a", "b", "c", "d", "e"} {
		insertWithStatus(t, st, name+"@example.com", pool.StatusFresh)
	}

	for _, limit := range []int{0, -1} {
		got, err := st.ListCandidates(ctx, limit)
		if err != nil {
			t.Fatalf("ListCandidates(limit=%d): %v", limit, err)
		}
		if len(got) != 5 {
			t.Errorf("limit=%d 时候选数 = %d,想要 5(<=0 表示不限)", limit, len(got))
		}
	}
}

// T1.5 空池 ⇒ 返回空,不报错。
func TestListCandidates_EmptyPool(t *testing.T) {
	st := newStore(t)

	got, err := st.ListCandidates(context.Background(), 0)
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("空池的候选数 = %d,想要 0", len(got))
	}
}

// T1.6 已领走(in_use)的号**不在候选里**。
//
// ⚠️ 这是 T1.1 的另一面:T1.1 造的是「本来就不是 fresh」的号,
// 这条造的是「**刚被领走**」的号 —— 两条走的都是同一个 WHERE 子句。
func TestListCandidates_ExcludesLeasedAccounts(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	insertWithStatus(t, st, "a@example.com", pool.StatusFresh)
	insertWithStatus(t, st, "b@example.com", pool.StatusFresh)
	insertWithStatus(t, st, "c@example.com", pool.StatusFresh)

	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{Now: baseTime, TTL: time.Minute})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}

	got, err := st.ListCandidates(ctx, 10)
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	for _, a := range got {
		if a.ID == lease.Account.ID {
			t.Errorf("已领走的账号 id=%d 出现在候选里", a.ID)
		}
		if a.Status != pool.StatusFresh {
			t.Errorf("候选里的账号 id=%d status = %q,想要 %q", a.ID, a.Status, pool.StatusFresh)
		}
	}
	if len(got) != 2 {
		t.Errorf("候选数 = %d,想要 2(领走了一个)", len(got))
	}
}

// T1.7 复合索引 `idx_accounts_status_used` 必须存在(且列顺序要对)。
//
// ⚠️ 为什么要有这条:索引一没,DB 侧就退回 O(账号数) ——
// SQLite 会把所有 fresh 行取出来做**临时 B 树排序**再截 LIMIT,
// 「有界」就只兑现了一半(Go 侧有界、DB 侧无界)。
//
// ⚠️ 索引没了**不会**让任何现有测试变红(查询结果完全一样,只是慢一点)
// ⇒ 必须有这条**专门**钉住它。
//
// ⚠️ **不断言查询计划**:SQLite 各版本的 `EXPLAIN QUERY PLAN` 文本会变
// (brief §2.1)⇒ 查询计划只当**证据**写进报告,测试只断言「索引存在且列对」。
func TestListCandidates_CompositeIndexExists(t *testing.T) {
	st := newStore(t)

	const wantIndex = "idx_accounts_status_used"
	var name string
	err := st.db.QueryRow(
		`SELECT name FROM sqlite_master WHERE type = 'index' AND name = ?`, wantIndex,
	).Scan(&name)
	if err != nil {
		t.Fatalf("查 sqlite_master 里的复合索引 %s: %v", wantIndex, err)
	}
	if name != wantIndex {
		t.Errorf("索引名 = %q,想要 %q", name, wantIndex)
	}

	// 列顺序必须是 (status, used_count, id) —— 顺序错了 ORDER BY 就走不上索引。
	rows, err := st.db.Query(`PRAGMA index_info(` + wantIndex + `)`)
	if err != nil {
		t.Fatalf("查 PRAGMA index_info(%s): %v", wantIndex, err)
	}
	defer rows.Close()

	var cols []string
	for rows.Next() {
		var (
			seqno int
			cid   int
			col   string
		)
		if err := rows.Scan(&seqno, &cid, &col); err != nil {
			t.Fatalf("扫描索引列信息: %v", err)
		}
		cols = append(cols, col)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历索引列信息: %v", err)
	}
	want := []string{"status", "used_count", "id"}
	if !slices.Equal(cols, want) {
		t.Errorf("索引 %s 的列 = %v,想要 %v", wantIndex, cols, want)
	}
}

// ---- P3-10 Task 2:到期候选查询与额度写入口径 ----

// insertExpiring 插一个**指定状态 + 指定解除时间**的账号,返回它的 id。
//
// ⚠️ 为什么要有这个 helper:到期候选的判定同时看「状态」与「status_until」——
// 只用 insertWithStatus(它不写 status_until)的话,到期与未到期两种账号根本造不出来。
//
// ⚠️ **status_until 故意可以落在过去**:到期候选测试要的正是「状态自带的时间已经过了」。
func insertExpiring(t *testing.T, st *Store, email string, status pool.Status, until time.Time) int64 {
	t.Helper()
	id, err := st.InsertAccount(context.Background(), pool.Account{
		Email:         email,
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        status,
		StatusUntil:   until,
		FingerprintID: 1,
		DeviceID:      "test-device-" + email,
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
	return id
}

// expiredAt 是「已经到期」的基准时刻(比 baseTime 早一小时)。
var expiredAt = baseTime.Add(-time.Hour)

// T2.1 只有三种「自带到期时间」的状态会被列出来。
//
// ⚠️ **in_use 单独钉住**:它的 status_until 是**租约到期时间**(非空!)——
// 把 in_use 混进候选集 ⇒ 正在干活的号会被误当成到期号。
//
// ⚠️ 其余状态(fresh / banned / need_refresh / dead / disabled)也**故意给一个非空的、
// 已经过去的 status_until** —— 只给它们非空值,才能证明「不返回」的理由是
// **状态不在候选集**,而不是「status_until 恰好是 NULL」。
func TestListExpiredOnlyReturnsExpiringStatuses(t *testing.T) {
	st, clock := newStoreClocked(t)
	ctx := context.Background()

	// 到期的三种状态 ⇒ 应当返回。
	want := map[int64]bool{}
	for _, c := range []struct {
		email  string
		status pool.Status
	}{
		{"cooldown@example.com", pool.StatusCooldown},
		{"quota@example.com", pool.StatusQuotaExhausted},
		{"suspect@example.com", pool.StatusSuspect},
	} {
		want[insertExpiring(t, st, c.email, c.status, expiredAt)] = true
	}

	// 不该返回的几种状态 —— 全部带上**已经过去的** status_until。
	for _, c := range []struct {
		email  string
		status pool.Status
	}{
		{"fresh@example.com", pool.StatusFresh},
		{"inuse@example.com", pool.StatusInUse},
		{"banned@example.com", pool.StatusBanned},
		{"needrefresh@example.com", pool.StatusNeedRefresh},
		{"dead@example.com", pool.StatusDead},
		{"disabled@example.com", pool.StatusDisabled},
	} {
		insertExpiring(t, st, c.email, c.status, expiredAt)
	}

	// ⚠️ **再来一个「真的租约过期了但还没被回收」的 in_use 号** ——
	// 这才是 in_use 最危险的样子:status_until 是**租约到期时间**,
	// 它已经过去,但号的状态仍然是 in_use(租约回收是另一条线,ReclaimExpiredLeases)。
	// 把 in_use 放进候选集 ⇒ 这个号会被当成「状态到期」⇒ 恢复路径会去动它。
	leaseID := insertWithStatus(t, st, "leased@example.com", pool.StatusFresh)
	if _, err := st.AcquireLease(ctx, pool.AcquireRequest{
		Candidates: []int64{leaseID},
		Now:        baseTime,
		TTL:        time.Minute,
	}); err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	*clock = baseTime.Add(2 * time.Minute) // 租约已过期,但没人回收
	leased, err := st.GetAccount(ctx, leaseID)
	if err != nil {
		t.Fatalf("GetAccount(租约号): %v", err)
	}
	if leased.Status != pool.StatusInUse {
		t.Fatalf("前置条件不成立:租约号的状态 = %q,想要 %q", leased.Status, pool.StatusInUse)
	}
	if leased.StatusUntil.IsZero() {
		t.Fatal("前置条件不成立:租约号的 status_until 是空的")
	}

	got, err := st.ListExpired(ctx, *clock, 0)
	if err != nil {
		t.Fatalf("ListExpired: %v", err)
	}
	if len(got) != len(want) {
		t.Errorf("到期账号数 = %d,想要 %d", len(got), len(want))
	}
	for _, a := range got {
		if !want[a.ID] {
			t.Errorf("不该出现的账号 id=%d status=%q 出现在到期候选里", a.ID, a.Status)
		}
		switch a.Status {
		case pool.StatusCooldown, pool.StatusQuotaExhausted, pool.StatusSuspect:
		default:
			t.Errorf("到期候选里出现非到期状态 %q(id=%d)", a.Status, a.ID)
		}
	}
	for id := range want {
		found := false
		for _, a := range got {
			if a.ID == id {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("该到期却没被列出的账号 id=%d", id)
		}
	}
}

// T2.2 cutoff 之前的到期账号返回,cutoff 之后的**不返回**。
//
// ⚠️ cutoff 与库里的 status_until 都是**整数秒**对齐 ⇒ 边界值(恰好等于 cutoff)算到期。
func TestListExpiredRespectsCutoff(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	before := insertExpiring(t, st, "before@example.com", pool.StatusCooldown, baseTime.Add(-time.Hour))
	exact := insertExpiring(t, st, "exact@example.com", pool.StatusQuotaExhausted, baseTime)
	after := insertExpiring(t, st, "after@example.com", pool.StatusSuspect, baseTime.Add(time.Hour))

	got, err := st.ListExpired(ctx, baseTime, 0)
	if err != nil {
		t.Fatalf("ListExpired: %v", err)
	}
	ids := map[int64]bool{}
	for _, a := range got {
		ids[a.ID] = true
	}
	if !ids[before] {
		t.Error("cutoff 之前的到期账号没有被列出")
	}
	if !ids[exact] {
		t.Error("status_until 恰好等于 cutoff 的账号没有被列出")
	}
	if ids[after] {
		t.Error("cutoff 之后的账号被列出来了(方向反了)")
	}
	if len(got) != 2 {
		t.Errorf("到期账号数 = %d,想要 2", len(got))
	}
}

// recordedQuery 是记下来的一次查询。
type recordedQuery struct {
	text string
	args []any
}

// recordingQuerier 记下发出去的 SQL 文本与参数,再委托给真正的执行者。
//
// ⚠️ 为什么要它:光断言「返回条数」的话,把 LIMIT 从 SQL 挪到 Go 侧截断照样绿
// ⇒ 必须**白盒**断言查询串里带 `LIMIT ?`、参数里带着 limit。
type recordingQuerier struct {
	inner querier

	queries []recordedQuery
}

// ExecContext 委托给内层,并记下这次调用。
func (r *recordingQuerier) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	r.queries = append(r.queries, recordedQuery{text: query, args: args})
	return r.inner.ExecContext(ctx, query, args...)
}

// QueryContext 委托给内层,并记下这次调用。
func (r *recordingQuerier) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	r.queries = append(r.queries, recordedQuery{text: query, args: args})
	return r.inner.QueryContext(ctx, query, args...)
}

// QueryRowContext 委托给内层,并记下这次调用。
func (r *recordingQuerier) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	r.queries = append(r.queries, recordedQuery{text: query, args: args})
	return r.inner.QueryRowContext(ctx, query, args...)
}

// lastQuery 返回最后一次记录的查询。
func (r *recordingQuerier) lastQuery(t *testing.T) recordedQuery {
	t.Helper()
	if len(r.queries) == 0 {
		t.Fatal("没有记录到任何查询")
	}
	return r.queries[len(r.queries)-1]
}

// containsArg 判断参数里有没有某个值(限 int)。
func containsArg(args []any, want int) bool {
	for _, a := range args {
		if v, ok := a.(int); ok && v == want {
			return true
		}
	}
	return false
}

// T2.3 limit 必须在**存储侧**生效(SQL 里带 LIMIT)。
//
// ⚠️ 白盒断言是这条测试的关键:只断言「返回条数」的话,
// 把 limit 挪到 Go 侧截断照样绿 ⇒ 钉不住「不许把全表读进内存再截」。
func TestListExpiredRespectsLimit(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		insertExpiring(t, st, string(rune('a'+i))+"@example.com", pool.StatusCooldown, expiredAt)
	}

	// ① limit = 2 ⇒ 只返回 2 条,且 SQL 里带 `LIMIT ?`、参数里带着 2。
	rec := &recordingQuerier{inner: st.db}
	st.q = rec
	got, err := st.ListExpired(ctx, baseTime, 2)
	if err != nil {
		t.Fatalf("ListExpired: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("limit=2 时返回条数 = %d,想要 2", len(got))
	}
	q := rec.lastQuery(t)
	if !strings.Contains(q.text, "LIMIT ?") {
		t.Errorf("查询串里没有 `LIMIT ?`:%s", q.text)
	}
	if !containsArg(q.args, 2) {
		t.Errorf("查询参数里没有 limit=2:%v", q.args)
	}

	// ② limit <= 0 ⇒ 不限(全部返回),且 SQL 里**不带** LIMIT。
	rec2 := &recordingQuerier{inner: st.db}
	st.q = rec2
	got, err = st.ListExpired(ctx, baseTime, 0)
	if err != nil {
		t.Fatalf("ListExpired: %v", err)
	}
	if len(got) != 5 {
		t.Errorf("limit=0 时返回条数 = %d,想要 5(<=0 表示不限)", len(got))
	}
	if q2 := rec2.lastQuery(t); strings.Contains(q2.text, "LIMIT") {
		t.Errorf("limit<=0 时不该带 LIMIT:%s", q2.text)
	}
}

// T2.4 到期账号按 status_until 升序(先到期的先回池)。
//
// ⚠️ 插入顺序故意与期望顺序**相反** —— 插进去的顺序不是排序依据。
func TestListExpiredOrdersByStatusUntil(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	late := insertExpiring(t, st, "late@example.com", pool.StatusCooldown, baseTime.Add(-time.Minute))
	mid := insertExpiring(t, st, "mid@example.com", pool.StatusQuotaExhausted, baseTime.Add(-2*time.Minute))
	early := insertExpiring(t, st, "early@example.com", pool.StatusSuspect, baseTime.Add(-3*time.Minute))

	got, err := st.ListExpired(ctx, baseTime, 0)
	if err != nil {
		t.Fatalf("ListExpired: %v", err)
	}
	want := []int64{early, mid, late}
	if len(got) != len(want) {
		t.Fatalf("到期账号数 = %d,想要 %d", len(got), len(want))
	}
	for i, a := range got {
		if a.ID != want[i] {
			t.Errorf("第 %d 个到期账号 id = %d,想要 %d(按 status_until 升序)", i, a.ID, want[i])
		}
	}
}

// T2.5 到期候选查询必须走复合索引 (status, status_until)。
//
// ⚠️ **断言的是查询计划,不是「索引存在」**:索引存在但查询没走它,
// DB 侧照样是 O(账号数) ⇒ 「有界」只兑现了一半。
//
// ⚠️ **同时断言「不含全表 SCAN accounts」** —— 光看到索引名字还不够:
// 没有那个复合索引时,SQLite 会退化成按 status 走 idx_accounts_status,
// 那一行是 `SEARCH accounts USING INDEX idx_accounts_status (status=?)`,
// 只有**全表 SCAN** 才是真正没兜住的那种形态。
func TestListExpiredUsesStatusUntilIndex(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		insertExpiring(t, st, string(rune('a'+i))+"@example.com", pool.StatusCooldown, expiredAt)
	}

	// 用**实现自己发的那条 SQL** 去看查询计划 ——
	// 免得测试里另抄一份 SQL,抄的那份与实现跑偏了也看不出来。
	rec := &recordingQuerier{inner: st.db}
	st.q = rec
	if _, err := st.ListExpired(ctx, baseTime, 10); err != nil {
		t.Fatalf("ListExpired: %v", err)
	}
	q := rec.lastQuery(t)

	rows, err := st.db.Query("EXPLAIN QUERY PLAN "+q.text, q.args...)
	if err != nil {
		t.Fatalf("EXPLAIN QUERY PLAN: %v", err)
	}
	defer rows.Close()

	var details []string
	for rows.Next() {
		var (
			id, parent, notused int
			detail              string
		)
		if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
			t.Fatalf("扫描查询计划: %v", err)
		}
		details = append(details, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("遍历查询计划: %v", err)
	}
	if len(details) == 0 {
		t.Fatal("查询计划是空的")
	}

	joined := strings.Join(details, " | ")
	if !strings.Contains(joined, "idx_accounts_status_until") {
		t.Errorf("查询计划里没有用到 idx_accounts_status_until:%s", joined)
	}
	if strings.Contains(joined, "SCAN accounts") {
		t.Errorf("查询计划里有全表扫描:%s", joined)
	}
}

// T2.6 UpdateAccount **不许盖回额度**。
//
// ⚠️ 这是口径拍板的那条:额度**只归 SetQuota 管**。
// 「读-改-写」天然带回过期快照 —— 调用方读到账号之后,
// 额度巡检可能刚好把额度写成 0;调用方再 UpdateAccount
// 就把额度盖回旧值 ⇒ 额度事实丢失 ⇒ 好号被当成额度未知。
func TestUpdateAccountDoesNotOverwriteQuota(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	id := insertWithStatus(t, st, "quota@example.com", pool.StatusFresh)

	// ① 先拿一份**过期快照**(那时还没查过额度,额度字段是空的)。
	stale, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if stale.ImageRemaining != nil {
		t.Fatalf("前置条件不成立:快照里的额度不是未知,而是 %v", *stale.ImageRemaining)
	}

	// ② 额度巡检查到「额度用完了」,恢复时刻是 T。
	resetAt := baseTime.Add(2 * time.Hour)
	zero := 0
	if err := st.SetQuota(ctx, id, &zero, resetAt); err != nil {
		t.Fatalf("SetQuota: %v", err)
	}

	// ③ 调用方拿着那份**过期快照**去 UpdateAccount。
	stale.AccessToken = "test-access-token-2"
	if err := st.UpdateAccount(ctx, stale); err != nil {
		t.Fatalf("UpdateAccount: %v", err)
	}

	// ④ 额度必须**原样保留**。
	got, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount(改后): %v", err)
	}
	if got.ImageRemaining == nil {
		t.Error("image_remaining 变成了 NULL(额度事实被盖掉了)")
	} else if *got.ImageRemaining != 0 {
		t.Errorf("image_remaining = %d,想要 0(额度没被盖回旧值)", *got.ImageRemaining)
	}
	if !got.ImageResetAt.Equal(resetAt) {
		t.Errorf("image_reset_at = %v,想要 %v(额度没被盖回旧值)", got.ImageResetAt, resetAt)
	}
	if got.QuotaCheckedAt.IsZero() {
		t.Error("quota_checked_at 变成了零值(额度巡检时间被盖掉了)")
	}
	// 资料字段照常改掉了(这条不是「UpdateAccount 不干活了」)。
	if got.AccessToken != "test-access-token-2" {
		t.Errorf("access_token = %q,想要改后的值", got.AccessToken)
	}
}
