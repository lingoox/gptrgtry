package pool_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/sqlite"

	_ "modernc.org/sqlite"
)

// ⚠️ 本文件是 **package pool_test**(外部测试包)。
//
// 原因与 quota_test.go 相同:本测试要 import internal/pool/sqlite 做夹具,
// 而 sqlite 依赖 internal/pool —— 同包测试再 import sqlite 就成了 import cycle。
//
// ⚠️ 夹具复用 quota_test.go 里的 newQuotaStore / insertAccount / ptrInt,
// 本文件不重复造一份(两份夹具迟早漂)。
//
// ⚠️ 本卡**不发任何网络请求**:续期器是注入的假实现(pool.TokenRefresher),
// 全部离线。

// fakeRefresher 是假的续期器。
//
// ⚠️ 它必须能**逐个账号给不同结果**(有的号成功、有的号死、有的号网络错),
// 还要能**记录调用次数**(「压根没被调用」也是要断言的事实)。
type fakeRefresher struct {
	// refresh 按账号给结果;nil = 一律成功并给出固定的新 token。
	refresh func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error)
	// calls 是被调用的总次数。
	calls int
	// ids 是被调用过的账号 id 顺序。
	ids []int64
	// seenRefreshTokens 是每次被调用时**看到的 refresh_token** ——
	// 用来钉住「refresh_token 真的被轮换掉了」。
	seenRefreshTokens []string
}

// RefreshTokens 实现 pool.TokenRefresher。
func (f *fakeRefresher) RefreshTokens(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
	f.calls++
	f.ids = append(f.ids, acc.ID)
	f.seenRefreshTokens = append(f.seenRefreshTokens, acc.RefreshToken)
	if f.refresh == nil {
		return pool.RefreshOutcome{
			AccessToken:  "new-access-token",
			RefreshToken: "new-refresh-token",
		}, nil
	}
	return f.refresh(ctx, acc)
}

// newRefreshWorker 造一个续期工作者:时钟对齐 quotaBaseTime。
//
// ⚠️ 时钟必须与存储层的时钟对齐(与 quota_test.go 同一条理由):
// 工作者算出来的状态解除时间要与库里的时间线对得上。
func newRefreshWorker(st pool.Store, r pool.TokenRefresher, opts pool.RefreshWorkerOptions) *pool.RefreshWorker {
	if opts.Now == nil {
		opts.Now = func() time.Time { return quotaBaseTime }
	}
	return pool.NewRefreshWorker(st, r, opts)
}

// insertWithoutRefreshToken 插一个**没有 refresh_token** 的账号。
//
// ⚠️ 不能用 quota_test.go 的 insertAccount —— 它会把空的 refresh_token
// 填成占位值("test-refresh-token")⇒ 「空 rt 判死」那条用例根本没法测。
func insertWithoutRefreshToken(t *testing.T, st pool.Store, email string) int64 {
	t.Helper()
	id, err := st.InsertAccount(context.Background(), pool.Account{
		Email:         email,
		Status:        pool.StatusNeedRefresh,
		FingerprintID: 1,
		DeviceID:      "device-" + email,
		SessionID:     "session-" + email,
	})
	if err != nil {
		t.Fatalf("插入没有 refresh_token 的账号 %s: %v", email, err)
	}
	return id
}

// newRefreshStore 开一个库,并把 DSN 一并返回。
//
// ⚠️ 为什么要 DSN:有的用例要**另开一条原生连接**往库里写东西
// (见 T1.9 的「毒行」),而库文件路径必须自己知道。
func newRefreshStore(t *testing.T) (*sqlite.Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "t.db")
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	st, err := sqlite.Open(dsn, sqlite.WithClock(func() time.Time { return quotaBaseTime }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, dsn
}

// ---- T1.1 ~ T1.15:续期工作者 ----

// T1.1:need_refresh 的号续期成功 ⇒ token 换新的、状态回 fresh、报告记 1。
func TestRefreshWorkerRefreshesNeedRefreshAccount(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "t11@example.com",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{
			AccessToken:  "new-access-token",
			RefreshToken: "new-refresh-token",
		}, nil
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Candidates != 1 {
		t.Errorf("Candidates=%d,想要 1", rep.Candidates)
	}
	if rep.Refreshed != 1 {
		t.Errorf("Refreshed=%d,想要 1", rep.Refreshed)
	}
	if rep.Dead != 0 || rep.Failed != 0 || rep.Skipped != 0 {
		t.Errorf("报告不对: Dead=%d Failed=%d Skipped=%d,想要 0 0 0", rep.Dead, rep.Failed, rep.Skipped)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("status=%q,想要 %q(续期成功就该回池)", acc.Status, pool.StatusFresh)
	}
	if acc.AccessToken != "new-access-token" {
		t.Errorf("access_token=%q,想要 %q", acc.AccessToken, "new-access-token")
	}
	if acc.RefreshToken != "new-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q", acc.RefreshToken, "new-refresh-token")
	}
	if acc.LastError != "refresh_ok" {
		t.Errorf("last_error=%q,想要 %q(状态机的短标签)", acc.LastError, "refresh_ok")
	}
}

// T1.2:续期返回 Dead ⇒ 账号退池(dead),报告里带具体错误码。
func TestRefreshWorkerMarksDeadOnDeadOutcome(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:  "t12@example.com",
		Status: pool.StatusNeedRefresh,
	})

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{Dead: true, Reason: "refresh_token_invalidated"}, nil
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Dead != 1 {
		t.Errorf("Dead=%d,想要 1", rep.Dead)
	}
	if rep.Refreshed != 0 {
		t.Errorf("Refreshed=%d,想要 0(判死的号没回池)", rep.Refreshed)
	}
	if len(rep.Deaths) != 1 {
		t.Fatalf("Deaths 有 %d 条,想要 1", len(rep.Deaths))
	}
	if rep.Deaths[0].ID != id {
		t.Errorf("Deaths[0].ID=%d,想要 %d", rep.Deaths[0].ID, id)
	}
	if rep.Deaths[0].Reason != "refresh_token_invalidated" {
		t.Errorf("Deaths[0].Reason=%q,想要 %q", rep.Deaths[0].Reason, "refresh_token_invalidated")
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusDead {
		t.Errorf("status=%q,想要 %q(续期凭据作废的号要退池)", acc.Status, pool.StatusDead)
	}
	if acc.LastError != "refresh_failed" {
		t.Errorf("last_error=%q,想要 %q(状态机的短标签,不是上游原文)", acc.LastError, "refresh_failed")
	}
}

// T1.3:系统级失败(网络错)⇒ **状态一动不动**,只记失败。
//
// ⚠️ 这条是「不许把好号打死」的落点:网络抖一下就把号打成 dead
// 是不可逆的损失(要人工复活才回得来)。
func TestRefreshWorkerKeepsStatusOnTransientFailure(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "t13@example.com",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{}, errors.New("上游 502")
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Failed != 1 {
		t.Errorf("Failed=%d,想要 1", rep.Failed)
	}
	if rep.Dead != 0 {
		t.Errorf("Dead=%d,想要 0(系统级失败不是账号死了)", rep.Dead)
	}
	if len(rep.Deaths) != 0 {
		t.Errorf("Deaths 有 %d 条,想要 0", len(rep.Deaths))
	}
	if len(rep.Failures) != 1 {
		t.Fatalf("Failures 有 %d 条,想要 1", len(rep.Failures))
	}
	if rep.Failures[0].ID != id {
		t.Errorf("Failures[0].ID=%d,想要 %d", rep.Failures[0].ID, id)
	}
	// ⚠️ 失败原因里**不许有邮箱**(邮箱是凭据)。
	if strings.Contains(rep.Failures[0].Reason, "t13@example.com") {
		t.Fatalf("失败原因里出现了邮箱:%q", rep.Failures[0].Reason)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusNeedRefresh {
		t.Errorf("status=%q,想要 %q(系统级失败不许动状态,下一轮再来)", acc.Status, pool.StatusNeedRefresh)
	}
	if acc.AccessToken != "old-access-token" {
		t.Errorf("access_token=%q,想要 %q(失败不许换 token)", acc.AccessToken, "old-access-token")
	}
	if acc.RefreshToken != "old-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q(失败不许换 token)", acc.RefreshToken, "old-refresh-token")
	}
}

// T1.4:只有 need_refresh 的号进候选 —— 别的状态一个字节都不许被碰。
func TestRefreshWorkerOnlyTouchesNeedRefreshAccounts(t *testing.T) {
	st := newQuotaStore(t)
	cases := []struct {
		status pool.Status
		email  string
	}{
		{pool.StatusFresh, "t14-fresh@example.com"},
		{pool.StatusInUse, "t14-inuse@example.com"},
		{pool.StatusBanned, "t14-banned@example.com"},
		{pool.StatusDead, "t14-dead@example.com"},
	}
	for _, c := range cases {
		insertAccount(t, st, pool.Account{
			Email:        c.email,
			Status:       c.status,
			AccessToken:  "access-" + c.email,
			RefreshToken: "refresh-" + c.email,
			LastError:    "keep-me",
		})
	}

	f := &fakeRefresher{}
	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Candidates != 0 {
		t.Errorf("Candidates=%d,想要 0(只有 need_refresh 进候选)", rep.Candidates)
	}
	if f.calls != 0 {
		t.Errorf("续期器被调用了 %d 次,想要 0(别的状态不许续期 —— 续期会轮换 refresh_token)", f.calls)
	}

	for _, c := range cases {
		acc, err := st.GetAccount(context.Background(), mustID(t, st, c.email))
		if err != nil {
			t.Fatalf("GetAccount: %v", err)
		}
		if acc.Status != c.status {
			t.Errorf("%s 的 status=%q,想要 %q", c.email, acc.Status, c.status)
		}
		if acc.AccessToken != "access-"+c.email {
			t.Errorf("%s 的 access_token=%q,想要 %q", c.email, acc.AccessToken, "access-"+c.email)
		}
		if acc.RefreshToken != "refresh-"+c.email {
			t.Errorf("%s 的 refresh_token=%q,想要 %q", c.email, acc.RefreshToken, "refresh-"+c.email)
		}
		if acc.LastError != "keep-me" {
			t.Errorf("%s 的 last_error=%q,想要 %q", c.email, acc.LastError, "keep-me")
		}
	}
}

// mustID 按邮箱取账号 id(测试夹具用)。
func mustID(t *testing.T, st pool.Store, email string) int64 {
	t.Helper()
	acc, err := st.GetAccountByEmail(context.Background(), email)
	if err != nil {
		t.Fatalf("按邮箱查账号: %v", err)
	}
	return acc.ID
}

// T1.5:候选读出来之后、落库之前状态被改了 ⇒ **什么都不动**。
//
// ⚠️ 这是并发守卫:候选列表是事务外读的,可能已经过时。
func TestRefreshWorkerSkipsWhenStatusChanged(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "t15@example.com",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		// 模拟「别的 worker 刚把状态改成了 fresh」。
		if err := st.SetStatus(context.Background(), acc.ID, pool.StatusFresh, time.Time{}, "changed_elsewhere"); err != nil {
			return pool.RefreshOutcome{}, err
		}
		return pool.RefreshOutcome{
			AccessToken:  "new-access-token",
			RefreshToken: "new-refresh-token",
		}, nil
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Skipped != 1 {
		t.Errorf("Skipped=%d,想要 1", rep.Skipped)
	}
	if rep.Refreshed != 0 {
		t.Errorf("Refreshed=%d,想要 0(状态已经不是 need_refresh 就别动它)", rep.Refreshed)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("status=%q,想要 %q", acc.Status, pool.StatusFresh)
	}
	if acc.AccessToken != "old-access-token" {
		t.Errorf("access_token=%q,想要 %q(被跳过的号不该换 token)", acc.AccessToken, "old-access-token")
	}
	if acc.RefreshToken != "old-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q(被跳过的号不该换 token)", acc.RefreshToken, "old-refresh-token")
	}
	// ⚠️ last_error 也得没被改:worker 不许往别人的号上写自己的短标签。
	if acc.LastError != "changed_elsewhere" {
		t.Errorf("last_error=%q,想要 %q(被跳过的号不许被写 last_error)", acc.LastError, "changed_elsewhere")
	}
}

// T1.6:判死那条路上,事务里重读发现状态已是 fresh ⇒ **不判死**。
//
// ⚠️ 这是 L8 的并发守卫:两个 worker 同时续期同一个号时,后到的那个
// 必然拿到 invalid_grant(前一个已经把 token 轮换走了)——
// 若不重读,它会把**刚被另一个 worker 续期成功的号**打死。
func TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:  "t16@example.com",
		Status: pool.StatusNeedRefresh,
	})

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		// 模拟「另一个 worker 刚把这个号续期成功了」。
		if err := st.SetStatus(context.Background(), acc.ID, pool.StatusFresh, time.Time{}, "recovered_elsewhere"); err != nil {
			return pool.RefreshOutcome{}, err
		}
		return pool.RefreshOutcome{Dead: true, Reason: "refresh_token_invalidated"}, nil
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Dead != 0 {
		t.Errorf("Dead=%d,想要 0(刚被别的 worker 续期成功的号不许被打死)", rep.Dead)
	}
	if len(rep.Deaths) != 0 {
		t.Errorf("Deaths 有 %d 条,想要 0", len(rep.Deaths))
	}
	if rep.Skipped != 1 {
		t.Errorf("Skipped=%d,想要 1(状态已经不是 need_refresh ⇒ 跳过)", rep.Skipped)
	}
	if rep.Failed != 0 {
		t.Errorf("Failed=%d,想要 0", rep.Failed)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("status=%q,想要 %q(不许打成 dead)", acc.Status, pool.StatusFresh)
	}
}

// T1.7:refresh_token **真的被轮换**了 —— 下一轮拿到的是新值。
//
// ⚠️ 服务端轮换 refresh_token ⇒ 旧值立刻失效 ⇒ 库里那份不换,
// 下一轮必然拿旧值去续、必然 400。
func TestRefreshWorkerRotatesRefreshToken(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "t17@example.com",
		Status:       pool.StatusNeedRefresh,
		RefreshToken: "old-refresh-token",
	})

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{
			AccessToken:  "new-access-token",
			RefreshToken: "rotated-refresh-token",
		}, nil
	}}

	w := newRefreshWorker(st, f, pool.RefreshWorkerOptions{})
	if _, err := w.Sweep(context.Background()); err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.RefreshToken != "rotated-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q(旧值已被服务端作废,库里必须换成新值)", acc.RefreshToken, "rotated-refresh-token")
	}

	// 再来一次 401 ⇒ 再续一轮 ⇒ 这次续期器看到的必须是**新值**。
	if err := st.SetStatus(context.Background(), id, pool.StatusNeedRefresh, time.Time{}, "http_401"); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}
	if _, err := w.Sweep(context.Background()); err != nil {
		t.Fatalf("第二轮 Sweep: %v", err)
	}
	if len(f.seenRefreshTokens) != 2 {
		t.Fatalf("续期器被调用了 %d 次,想要 2", len(f.seenRefreshTokens))
	}
	if f.seenRefreshTokens[0] != "old-refresh-token" {
		t.Errorf("第一次续期看到的 refresh_token=%q,想要 %q", f.seenRefreshTokens[0], "old-refresh-token")
	}
	if f.seenRefreshTokens[1] != "rotated-refresh-token" {
		t.Errorf("第二次续期看到的 refresh_token=%q,想要 %q(库里那份必须已经轮换)", f.seenRefreshTokens[1], "rotated-refresh-token")
	}
}

// T1.8:SetTokens 是**窄写** —— 只动 access_token / refresh_token / updated_at。
//
// ⚠️ 这条钉住「一个事实只归一个方法管」的口径:
// 状态归 SetStatus、额度归 SetQuota、token 归 SetTokens。
func TestSetTokensOnlyWritesTokenFields(t *testing.T) {
	st := newQuotaStore(t)
	until := quotaBaseTime.Add(time.Hour)
	resetAt := quotaBaseTime.Add(2 * time.Hour)
	checkedAt := quotaBaseTime.Add(-time.Minute)

	id := insertAccount(t, st, pool.Account{
		Email:          "t18@example.com",
		Status:         pool.StatusCooldown,
		StatusUntil:    until,
		AccessToken:    "old-access-token",
		RefreshToken:   "old-refresh-token",
		FingerprintID:  7,
		ImageRemaining: ptrInt(5),
		ImageResetAt:   resetAt,
		QuotaCheckedAt: checkedAt,
		ForbiddenCount: 2,
		UsedCount:      3,
		LastError:      "http_429",
		ProxyURL:       "http://proxy.example.com:8080",
		ProxyIdentity:  "sticky-identity-1",
	})

	before, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}

	if err := st.SetTokens(context.Background(), id, "new-access-token", "new-refresh-token"); err != nil {
		t.Fatalf("SetTokens: %v", err)
	}

	after, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}

	// 该变的变了。
	if after.AccessToken != "new-access-token" {
		t.Errorf("access_token=%q,想要 %q", after.AccessToken, "new-access-token")
	}
	if after.RefreshToken != "new-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q", after.RefreshToken, "new-refresh-token")
	}

	// 不该变的,一个都没变。
	if after.Status != before.Status {
		t.Errorf("status=%q,想要 %q(SetTokens 不许碰状态)", after.Status, before.Status)
	}
	if after.StatusUntil.Unix() != before.StatusUntil.Unix() {
		t.Errorf("status_until=%v,想要 %v(SetTokens 不许碰状态解除时间)", after.StatusUntil, before.StatusUntil)
	}
	if after.ImageRemaining == nil || *after.ImageRemaining != 5 {
		t.Errorf("image_remaining=%v,想要 5(SetTokens 不许碰额度)", after.ImageRemaining)
	}
	if after.ImageResetAt.Unix() != resetAt.Unix() {
		t.Errorf("image_reset_at=%v,想要 %v(SetTokens 不许碰额度)", after.ImageResetAt, resetAt)
	}
	if after.QuotaCheckedAt.Unix() != checkedAt.Unix() {
		t.Errorf("quota_checked_at=%v,想要 %v(SetTokens 不许碰额度)", after.QuotaCheckedAt, checkedAt)
	}
	if after.LastError != "http_429" {
		t.Errorf("last_error=%q,想要 %q(SetTokens 不许碰 last_error)", after.LastError, "http_429")
	}
	if after.FingerprintID != 7 {
		t.Errorf("fingerprint_id=%d,想要 7(SetTokens 不许碰指纹)", after.FingerprintID)
	}
	if after.DeviceID != before.DeviceID {
		t.Errorf("device_id=%q,想要 %q(SetTokens 不许碰设备 id)", after.DeviceID, before.DeviceID)
	}
	if after.SessionID != before.SessionID {
		t.Errorf("session_id=%q,想要 %q(SetTokens 不许碰会话 id)", after.SessionID, before.SessionID)
	}
	if after.ProxyURL != before.ProxyURL {
		t.Errorf("proxy_url=%q,想要 %q(SetTokens 不许碰代理)", after.ProxyURL, before.ProxyURL)
	}
	if after.ProxyIdentity != before.ProxyIdentity {
		t.Errorf("proxy_identity=%q,想要 %q(SetTokens 不许碰粘性身份)", after.ProxyIdentity, before.ProxyIdentity)
	}
	if after.ForbiddenCount != 2 {
		t.Errorf("forbidden_count=%d,想要 2", after.ForbiddenCount)
	}
	if after.UsedCount != 3 {
		t.Errorf("used_count=%d,想要 3", after.UsedCount)
	}
	if after.Email != before.Email {
		t.Errorf("email=%q,想要 %q", after.Email, before.Email)
	}
}

// T1.9:ListByStatus 只返回指定状态的号,且**上限在存储侧生效**。
func TestListByStatusFiltersAndLimits(t *testing.T) {
	st, dsn := newRefreshStore(t)
	var needIDs []int64
	for i := 1; i <= 5; i++ {
		needIDs = append(needIDs, insertAccount(t, st, pool.Account{
			Email:  fmt.Sprintf("t09-need%d@example.com", i),
			Status: pool.StatusNeedRefresh,
		}))
	}
	for i := 1; i <= 2; i++ {
		insertAccount(t, st, pool.Account{
			Email:  fmt.Sprintf("t09-fresh%d@example.com", i),
			Status: pool.StatusFresh,
		})
	}

	got, err := st.ListByStatus(context.Background(), []pool.Status{pool.StatusNeedRefresh}, 3)
	if err != nil {
		t.Fatalf("ListByStatus: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("返回了 %d 条,想要 3(上限必须在存储侧生效)", len(got))
	}
	for i, acc := range got {
		if acc.Status != pool.StatusNeedRefresh {
			t.Errorf("第 %d 条的 status=%q,想要 %q(只返回指定状态)", i, acc.Status, pool.StatusNeedRefresh)
		}
		if acc.ID != needIDs[i] {
			t.Errorf("第 %d 条的 id=%d,想要 %d(按 id 升序)", i, acc.ID, needIDs[i])
		}
	}

	// 不给上限 ⇒ 全部 5 条(证明库里确实还有更多同状态的号,
	// 上一次返回 3 条不是因为「只有 3 个」)。
	all, err := st.ListByStatus(context.Background(), []pool.Status{pool.StatusNeedRefresh}, 0)
	if err != nil {
		t.Fatalf("ListByStatus(不限): %v", err)
	}
	if len(all) != 5 {
		t.Errorf("不限上限时返回了 %d 条,想要 5", len(all))
	}

	// 空状态列表 ⇒ 空结果(不许退化成「全部」)。
	empty, err := st.ListByStatus(context.Background(), nil, 10)
	if err != nil {
		t.Fatalf("ListByStatus(空): %v", err)
	}
	if len(empty) != 0 {
		t.Errorf("空状态列表返回了 %d 条,想要 0", len(empty))
	}

	// ⚠️ 下面这一段证明「上限真的在**存储侧**生效」——
	// 光看返回条数是**分不出来**的:「SQL 里 LIMIT」与「查完在 Go 侧截」
	// 返回的结果一模一样。
	// 做法:给**排在上限之外**的那一行(第 5 个 need_refresh)投毒 ——
	// 在 INTEGER 列(forbidden_count)里塞一段**扫不出来**的文本。
	//   - 上限在 SQL 里 ⇒ 那行根本没被读出来 ⇒ 不报错;
	//   - 上限在 Go 侧(查完再截)⇒ 那行会被读出来并扫 ⇒ 扫行报错。
	// 这就是「不许把全表读进内存再截」的可观测后果。
	raw, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("另开原生连接: %v", err)
	}
	defer func() { _ = raw.Close() }()
	if _, err := raw.ExecContext(context.Background(),
		`UPDATE accounts SET forbidden_count = 'not-a-number' WHERE id = ?`, needIDs[4]); err != nil {
		t.Fatalf("投毒: %v", err)
	}
	// 先验毒:不限上限时那一行**一定会**被读到 ⇒ 必须报错。
	// (不验这一步的话,毒行要是没毒住,下面那条断言就是空的。)
	if _, err := st.ListByStatus(context.Background(), []pool.Status{pool.StatusNeedRefresh}, 0); err == nil {
		t.Fatal("毒行没毒住:不限上限时读那一行应该报错(它没报错 ⇒ 下面那条断言是空的)")
	}
	got2, err := st.ListByStatus(context.Background(), []pool.Status{pool.StatusNeedRefresh}, 3)
	if err != nil {
		t.Fatalf("ListByStatus(库里有毒行)报错:%v —— 说明上限不是在存储侧生效的(全表被读进了内存)", err)
	}
	if len(got2) != 3 {
		t.Errorf("返回了 %d 条,想要 3", len(got2))
	}
}

// T1.10:一个号失败 ⇒ 其余号照常续期。
func TestRefreshWorkerOneFailureDoesNotStopSweep(t *testing.T) {
	st := newQuotaStore(t)
	idA := insertAccount(t, st, pool.Account{Email: "t10-a@example.com", Status: pool.StatusNeedRefresh})
	idB := insertAccount(t, st, pool.Account{Email: "t10-b@example.com", Status: pool.StatusNeedRefresh})
	idC := insertAccount(t, st, pool.Account{Email: "t10-c@example.com", Status: pool.StatusNeedRefresh})

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		if acc.ID == idB {
			return pool.RefreshOutcome{}, errors.New("上游 500")
		}
		return pool.RefreshOutcome{
			AccessToken:  "new-access-token",
			RefreshToken: "new-refresh-token",
		}, nil
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Candidates != 3 {
		t.Errorf("Candidates=%d,想要 3", rep.Candidates)
	}
	if rep.Refreshed != 2 {
		t.Errorf("Refreshed=%d,想要 2(一个坏号不该毁掉整轮)", rep.Refreshed)
	}
	if rep.Failed != 1 {
		t.Errorf("Failed=%d,想要 1", rep.Failed)
	}

	for _, id := range []int64{idA, idC} {
		acc, err := st.GetAccount(context.Background(), id)
		if err != nil {
			t.Fatalf("GetAccount: %v", err)
		}
		if acc.Status != pool.StatusFresh {
			t.Errorf("id=%d 的 status=%q,想要 %q(失败后面的号要照续)", id, acc.Status, pool.StatusFresh)
		}
	}
	accB, err := st.GetAccount(context.Background(), idB)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if accB.Status != pool.StatusNeedRefresh {
		t.Errorf("失败那个号的 status=%q,想要 %q", accB.Status, pool.StatusNeedRefresh)
	}
}

// T1.11:Run **立刻**扫第一轮;ctx 取消后返回 ctx.Err()。
//
// ⚠️ Interval 设成 1 小时 ⇒ 只可能来自「立刻扫的那一轮」。
func TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext(t *testing.T) {
	st := newQuotaStore(t)
	insertAccount(t, st, pool.Account{Email: "t11run@example.com", Status: pool.StatusNeedRefresh})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rounds := 0
	var firstRep pool.RefreshSweepReport
	err := newRefreshWorker(st, &fakeRefresher{}, pool.RefreshWorkerOptions{
		Interval: time.Hour,
	}).Run(ctx, func(rep pool.RefreshSweepReport, err error) {
		rounds++
		if rounds == 1 {
			firstRep = rep
			cancel()
		}
	})
	if rounds < 1 {
		t.Fatalf("Run 扫了 %d 轮,想要 ≥ 1(必须立刻扫第一轮)", rounds)
	}
	if firstRep.Refreshed != 1 {
		t.Errorf("第一轮 Refreshed=%d,想要 1", firstRep.Refreshed)
	}
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Run 应该返回 context.Canceled:%v", err)
	}
}

// T1.12:refresh_token 为空 ⇒ 判死(no_refresh_token),**续期器一次都不调**。
//
// ⚠️ 空 rt 的号不是「凭据被作废」,是「压根没带」⇒ 救不回来,
// 只能人工重新导入。判定放在**池侧**(桥包不重复这个判断)。
func TestRefreshWorkerMarksDeadWhenNoRefreshToken(t *testing.T) {
	st := newQuotaStore(t)
	id := insertWithoutRefreshToken(t, st, "t12empty@example.com")

	f := &fakeRefresher{}
	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if f.calls != 0 {
		t.Fatalf("续期器被调用了 %d 次,想要 0(压根没有 refresh_token,不该去续)", f.calls)
	}
	if rep.Dead != 1 {
		t.Errorf("Dead=%d,想要 1", rep.Dead)
	}
	if len(rep.Deaths) != 1 {
		t.Fatalf("Deaths 有 %d 条,想要 1", len(rep.Deaths))
	}
	if rep.Deaths[0].ID != id {
		t.Errorf("Deaths[0].ID=%d,想要 %d", rep.Deaths[0].ID, id)
	}
	if rep.Deaths[0].Reason != "no_refresh_token" {
		t.Errorf("Deaths[0].Reason=%q,想要 %q", rep.Deaths[0].Reason, "no_refresh_token")
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusDead {
		t.Errorf("status=%q,想要 %q", acc.Status, pool.StatusDead)
	}
}

// T1.13:续期期间**数据库不被锁住**。
//
// ⚠️ 做法:假续期器在被调用的那一刻,用**外层** store 查一次账号,
// 并给一个很短的超时。实现正确时这次查询立刻成功;
// 若实现把网络调用放进事务,sqlite 的连接池上限 1(唯一那条连接
// 正被事务占着)⇒ 这次查询会被卡住 ⇒ 这里红。
func TestRefreshWorkerRefreshesOutsideTransaction(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:  "t13lock@example.com",
		Status: pool.StatusNeedRefresh,
	})

	var probeErr error
	probed := false
	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		cctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		if _, err := st.GetAccount(cctx, id); err != nil {
			probeErr = err
			return pool.RefreshOutcome{}, err
		}
		probed = true
		return pool.RefreshOutcome{
			AccessToken:  "new-access-token",
			RefreshToken: "new-refresh-token",
		}, nil
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if probeErr != nil {
		t.Fatalf("续期期间数据库被锁住了(外层查询失败):%v", probeErr)
	}
	if !probed {
		t.Fatal("续期器根本没被调用")
	}
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Refreshed != 1 {
		t.Errorf("Refreshed=%d,想要 1", rep.Refreshed)
	}
}

// T1.14:RefreshOne 续期指定的号 ⇒ 回 true、token 更新、状态 fresh。
func TestRefreshWorkerRefreshOne(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "t14one@example.com",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	f := &fakeRefresher{}
	w := newRefreshWorker(st, f, pool.RefreshWorkerOptions{})

	ok, err := w.RefreshOne(context.Background(), id)
	if err != nil {
		t.Fatalf("RefreshOne: %v", err)
	}
	if !ok {
		t.Fatal("RefreshOne 返回 false,想要 true(续期成功就该回池)")
	}
	if f.calls != 1 {
		t.Errorf("续期器被调用了 %d 次,想要 1", f.calls)
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("status=%q,想要 %q", acc.Status, pool.StatusFresh)
	}
	if acc.AccessToken != "new-access-token" {
		t.Errorf("access_token=%q,想要 %q", acc.AccessToken, "new-access-token")
	}
	if acc.RefreshToken != "new-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q", acc.RefreshToken, "new-refresh-token")
	}

	// 点名一个不存在的号 ⇒ 报错,而不是静默成功。
	if _, err := w.RefreshOne(context.Background(), 999999); err == nil {
		t.Error("RefreshOne 对不存在的账号应该报错")
	}
}

// T1.15:全链闭环 —— 401 落 need_refresh ⇒ 续期 ⇒ 回 fresh ⇒ **取号能取到它**。
//
// ⚠️ 这条用例是「号怎么回来」这件事的**接缝**:少了任何一截都会红。
func TestRefreshWorkerEndToEndAfterUnauthorized(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "t15e2e@example.com",
		Status:       pool.StatusFresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})
	ctx := context.Background()

	// 第一截:401 ⇒ 落 need_refresh(状态机那一步,P3-8 的 errmap 做的事)。
	acc, err := st.GetAccount(ctx, id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	tr, err := acc.Step(pool.TriggerUnauthorized, pool.Params{Now: quotaBaseTime})
	if err != nil {
		t.Fatalf("Step(TriggerUnauthorized): %v", err)
	}
	if tr.Next != pool.StatusNeedRefresh {
		t.Fatalf("401 之后应该落 %q,想要 %q", tr.Next, pool.StatusNeedRefresh)
	}
	if err := st.SetStatus(ctx, id, tr.Next, tr.Until, tr.Reason); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}

	// 第二截:续期工作者把它捞回来。
	rep, err := newRefreshWorker(st, &fakeRefresher{}, pool.RefreshWorkerOptions{}).Sweep(ctx)
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Refreshed != 1 {
		t.Fatalf("Refreshed=%d,想要 1", rep.Refreshed)
	}

	// 第三截:回池 ⇒ 取号能取到它(证明「回池」真的连上了取号那条路)。
	lease, err := st.AcquireLease(ctx, pool.AcquireRequest{})
	if err != nil {
		t.Fatalf("AcquireLease: %v", err)
	}
	if lease.Account.ID != id {
		t.Errorf("取到的账号 id=%d,想要 %d", lease.Account.ID, id)
	}
	if lease.Account.AccessToken != "new-access-token" {
		t.Errorf("取到的账号 access_token=%q,想要 %q(必须拿新的 token 去用)",
			lease.Account.AccessToken, "new-access-token")
	}
}

// ---- fix 轮 1:评审的 I-1(空 token 守卫)与 I-2(RefreshOne 的返回值语义)----

// T1.17:续期结果里**没有新的 refresh_token** ⇒ 当作系统级失败,状态与凭据都不动。
//
// ⚠️ 这条链真能走通:`internal/auth` 只校验 access_token 非空,不校验 refresh_token
// ⇒ 上游 200 但 body 里没有 refresh_token 时不会报错 ⇒ 池侧若不挡,就会把库里那份
// **还有效的** refresh_token 覆盖成 NULL(SetTokens 用 nullString)⇒
// 下一轮按「压根没带 refresh_token」把这个**好号**判死。
//
// ⚠️ 断言「失败原因是池侧守卫的那句固定文案」是**必要的**:
// 池侧守卫与存储层守卫**都会**挡住落库(库里那份凭据都不会变),
// 两者的区别只在**错误文案** ⇒ 不断言文案就分不出池侧守卫在不在
// (那正是 P313-M10 这条变异唯一的可观测抓手)。
func TestRefreshWorkerRejectsEmptyRefreshToken(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "t16@example.com",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		// ⚠️ 上游回了 200,却没给新的 refresh_token。
		return pool.RefreshOutcome{AccessToken: "new-access-token", RefreshToken: ""}, nil
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if f.calls != 1 {
		t.Errorf("续期器被调用了 %d 次,想要 1(续期**试过了**,只是结果不完整)", f.calls)
	}
	if rep.Failed != 1 {
		t.Errorf("Failed=%d,想要 1(空 token 是系统级失败)", rep.Failed)
	}
	if rep.Refreshed != 0 {
		t.Errorf("Refreshed=%d,想要 0(空 token 不许落库)", rep.Refreshed)
	}
	if rep.Dead != 0 {
		t.Errorf("Dead=%d,想要 0(空 token 不是账号死了 —— 上游的毛病不是号的毛病)", rep.Dead)
	}
	if len(rep.Failures) != 1 {
		// ⚠️ 用 Errorf 不用 Fatalf:失败明细条数不对时,**后面的状态/凭据断言也要跑**
		// (变异自证要看的就是「状态却回了 fresh」这一条)。
		t.Errorf("Failures 有 %d 条,想要 1", len(rep.Failures))
	}
	if len(rep.Failures) > 0 {
		if rep.Failures[0].ID != id {
			t.Errorf("Failures[0].ID=%d,想要 %d", rep.Failures[0].ID, id)
		}
		if rep.Failures[0].Reason != "续期结果里没有新 token" {
			t.Errorf("Failures[0].Reason=%q,想要 %q(池侧的空 token 守卫)",
				rep.Failures[0].Reason, "续期结果里没有新 token")
		}
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusNeedRefresh {
		t.Errorf("status=%q,想要 %q(空 token 不许改状态)", acc.Status, pool.StatusNeedRefresh)
	}
	if acc.AccessToken != "old-access-token" {
		t.Errorf("access_token=%q,想要 %q(库里那份凭据一个字节都不能变)", acc.AccessToken, "old-access-token")
	}
	if acc.RefreshToken != "old-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q(空 token 落库会把这份**还有效**的凭据写成 NULL)",
			acc.RefreshToken, "old-refresh-token")
	}
}

// T1.16:续期结果里**没有新的 access_token** ⇒ 同 T1.17。
func TestRefreshWorkerRejectsEmptyAccessToken(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "t17@example.com",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{AccessToken: "", RefreshToken: "new-refresh-token"}, nil
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if f.calls != 1 {
		t.Errorf("续期器被调用了 %d 次,想要 1", f.calls)
	}
	if rep.Failed != 1 {
		t.Errorf("Failed=%d,想要 1", rep.Failed)
	}
	if rep.Refreshed != 0 {
		t.Errorf("Refreshed=%d,想要 0", rep.Refreshed)
	}
	if rep.Dead != 0 {
		t.Errorf("Dead=%d,想要 0", rep.Dead)
	}
	if len(rep.Failures) != 1 {
		t.Errorf("Failures 有 %d 条,想要 1", len(rep.Failures))
	}
	if len(rep.Failures) > 0 && rep.Failures[0].Reason != "续期结果里没有新 token" {
		t.Errorf("Failures[0].Reason=%q,想要 %q", rep.Failures[0].Reason, "续期结果里没有新 token")
	}

	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusNeedRefresh {
		t.Errorf("status=%q,想要 %q(空 token 不许改状态)", acc.Status, pool.StatusNeedRefresh)
	}
	if acc.AccessToken != "old-access-token" {
		t.Errorf("access_token=%q,想要 %q", acc.AccessToken, "old-access-token")
	}
	if acc.RefreshToken != "old-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q", acc.RefreshToken, "old-refresh-token")
	}
}

// T1.18:`SetTokens` 传空 token ⇒ **报错**,且**库里的行一个字段都没变**。
//
// ⚠️ 这是 I-1 的**根因**那一道:窄写方法从此不能用来「清空」token。
func TestSetTokensRejectsEmptyTokens(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "t18empty@example.com",
		Status:       pool.StatusFresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
		LastError:    "keep-me",
	})

	before, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}

	for _, c := range []struct {
		name string
		acc  string
		rt   string
	}{
		{name: "access 为空", acc: "", rt: "new-refresh-token"},
		{name: "refresh 为空", acc: "new-access-token", rt: ""},
		{name: "两个都为空", acc: "", rt: ""},
	} {
		err := st.SetTokens(context.Background(), id, c.acc, c.rt)
		if err == nil {
			t.Errorf("%s: SetTokens 应该报错", c.name)
			continue
		}
		// ⚠️ 错误文本里可以有账号 id,但**不许有 token 值**。
		if !strings.Contains(err.Error(), fmt.Sprintf("id=%d", id)) {
			t.Errorf("%s: 错误里应该有账号 id:%v", c.name, err)
		}
		if strings.Contains(err.Error(), "old-access-token") ||
			strings.Contains(err.Error(), "old-refresh-token") ||
			strings.Contains(err.Error(), "new-access-token") ||
			strings.Contains(err.Error(), "new-refresh-token") {
			t.Errorf("%s: 错误里不许出现 token 值:%v", c.name, err)
		}
	}

	after, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if after.AccessToken != before.AccessToken {
		t.Errorf("access_token=%q,想要 %q(报错就不许改)", after.AccessToken, before.AccessToken)
	}
	if after.RefreshToken != before.RefreshToken {
		t.Errorf("refresh_token=%q,想要 %q(报错就不许改)", after.RefreshToken, before.RefreshToken)
	}
	if after.Status != before.Status {
		t.Errorf("status=%q,想要 %q", after.Status, before.Status)
	}
	if after.LastError != before.LastError {
		t.Errorf("last_error=%q,想要 %q", after.LastError, before.LastError)
	}
	if !after.UpdatedAt.Equal(before.UpdatedAt) {
		t.Errorf("updated_at=%v,想要 %v(报错就不许写库)", after.UpdatedAt, before.UpdatedAt)
	}
}

// T1.19:`RefreshOne` 的返回值 = 「**这个号现在是不是 fresh**」(评审 I-2 的新语义)。
//
// ⚠️ 点名一个不是 need_refresh 的号**不算错误**:什么都不做,返回值按它现在的状态算。
func TestRefreshWorkerRefreshOneReportsCurrentFreshness(t *testing.T) {
	st := newQuotaStore(t)
	freshID := insertAccount(t, st, pool.Account{
		Email:        "t19fresh@example.com",
		Status:       pool.StatusFresh,
		AccessToken:  "keep-access-token",
		RefreshToken: "keep-refresh-token",
	})
	deadID := insertAccount(t, st, pool.Account{
		Email:        "t19dead@example.com",
		Status:       pool.StatusDead,
		AccessToken:  "keep-access-token",
		RefreshToken: "keep-refresh-token",
	})

	f := &fakeRefresher{}
	w := newRefreshWorker(st, f, pool.RefreshWorkerOptions{})

	// 点名一个 fresh 的号 ⇒ 它现在能取号 ⇒ true;**续期器一次都不该被调**
	// (状态不是 need_refresh ⇒ 守卫跳过)。
	ok, err := w.RefreshOne(context.Background(), freshID)
	if err != nil {
		t.Fatalf("RefreshOne(fresh): %v", err)
	}
	if !ok {
		t.Error("点名一个 fresh 的号,返回值应该是 true(它现在能取号)")
	}
	if f.calls != 0 {
		t.Errorf("续期器被调用了 %d 次,想要 0(不是 need_refresh 的号不该续)", f.calls)
	}
	acc, err := st.GetAccount(context.Background(), freshID)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.AccessToken != "keep-access-token" || acc.RefreshToken != "keep-refresh-token" {
		t.Errorf("token 被换了:%q / %q", acc.AccessToken, acc.RefreshToken)
	}

	// 点名一个 dead 的号 ⇒ 它现在**不能**取号 ⇒ false;同样不该续。
	ok, err = w.RefreshOne(context.Background(), deadID)
	if err != nil {
		t.Fatalf("RefreshOne(dead): %v", err)
	}
	if ok {
		t.Error("点名一个 dead 的号,返回值应该是 false(它不在池子里)")
	}
	if f.calls != 0 {
		t.Errorf("续期器被调用了 %d 次,想要 0", f.calls)
	}

	// 点名一个 need_refresh 的号,而续期结果说它死了 ⇒ false(退池了)。
	dead2ID := insertAccount(t, st, pool.Account{
		Email:        "t19die@example.com",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})
	f2 := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{Dead: true, Reason: "refresh_token_invalidated"}, nil
	}}
	w2 := newRefreshWorker(st, f2, pool.RefreshWorkerOptions{})
	ok, err = w2.RefreshOne(context.Background(), dead2ID)
	if err != nil {
		t.Fatalf("RefreshOne(判死): %v", err)
	}
	if ok {
		t.Error("被判死的号,返回值应该是 false")
	}
	acc2, err := st.GetAccount(context.Background(), dead2ID)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc2.Status != pool.StatusDead {
		t.Errorf("status=%q,想要 %q", acc2.Status, pool.StatusDead)
	}
}
