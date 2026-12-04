package pool_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gptrgtry/internal/pool"
)

// ⚠️ 本文件是 **package pool_test**(外部测试包)—— 与 expiry_test.go /
// refresh_test.go 同包 ⇒ 夹具(newExpiryStore / insertAccount / newScanner /
// fakeRefresher / releaseFailStore)直接复用,不另造一份
// (两份夹具迟早漂)。
//
// ⚠️ **这一组用例管的是「失败明细的 Reason 不许带凭据」** ——
// 报告是**产品产物**(会进可观测链路)⇒ 存储层哪天把凭据写进错误文本,
// 报告就跟着泄出去。
//
// ⚠️ 断言查的是**真实值不出现** / **该保留的还在** ——
// 不是「"***" 出现没出现」(后者恒真)。
//
// ⚠️ 全部用**占位值** —— 真实邮箱 / 口令绝不许进测试代码。

// credFailingStore 是「读账号时返回一个**带凭据**的错误」的假存储层。
//
// ⚠️ 它**内嵌** pool.Store(未覆写的方法全部转给真库),
// 只覆写 GetAccount(让指定 id 失败)与 WithTx(把假 Store 传进事务回调)。
//
// ⚠️ WithTx 必须覆写:扫描器在事务里调的是**事务绑定的那份 Store**,
// 不覆写的话事务里拿到的还是真库 ⇒ 读账号不会失败 ⇒ 凭据根本进不了报告。
type credFailingStore struct {
	pool.Store
	failID int64
	err    error
}

// GetAccount 让 failID 上的读失败(错误里带着凭据)。
func (f *credFailingStore) GetAccount(ctx context.Context, id int64) (pool.Account, error) {
	if id == f.failID {
		return pool.Account{}, f.err
	}
	return f.Store.GetAccount(ctx, id)
}

// WithTx 把事务绑定的那份 Store 也包一层假 Store。
func (f *credFailingStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return f.Store.WithTx(ctx, func(tx pool.Store) error {
		return fn(&credFailingStore{Store: tx, failID: f.failID, err: f.err})
	})
}

// TestExpiryFailureReasonHasNoCredentials —— 到期扫描器的失败明细**不许带凭据**。
//
// ⚠️ **两个 case 都要有牙** —— 邮箱那一档与 **DSN 口令**那一档。
//
//	DSN 口令那一档是**重点** —— RedactSecrets 只认凭据词,
//	**不认 DSN 形状** ⇒ 光靠它,`postgres://user:pw@host/db` 里的口令**原样留着**。
func TestExpiryFailureReasonHasNoCredentials(t *testing.T) {
	cases := []struct {
		name string
		err  error
		// leak 是**绝对不许**出现在 Reason 里的真实值。
		leak string
		// keep 是**必须还在**的诊断片段。
		keep string
	}{
		{
			name: "存储层的错误里有邮箱",
			err:  errors.New("读账号失败: leaky@example.invalid"),
			leak: "leaky@example.invalid",
			keep: "读账号失败",
		},
		{
			name: "存储层的错误里有 DSN 口令",
			err:  errors.New("连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db"),
			leak: "placeholder-pass",
			keep: "127.0.0.1",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := newExpiryStore(t, expiryBaseTime)
			bad := insertAccount(t, st, pool.Account{
				Email:       "x12-expiry@example.invalid",
				Status:      pool.StatusCooldown,
				StatusUntil: expiryBaseTime.Add(-time.Minute),
			})

			fs := &credFailingStore{Store: st, failID: bad, err: tc.err}
			rep, err := newScanner(fs, fixedNow(expiryBaseTime), 0).Sweep(context.Background())
			if err != nil {
				t.Fatalf("Sweep: %v", err)
			}
			if rep.Failed != 1 {
				t.Fatalf("Failed=%d,想要 1", rep.Failed)
			}
			if len(rep.Failures) != 1 {
				t.Fatalf("失败明细条数 = %d,想要 1", len(rep.Failures))
			}
			reason := rep.Failures[0].Reason

			// ⚠️ **本用例的牙** —— 真实值不许出现。
			if strings.Contains(reason, tc.leak) {
				t.Fatalf("失败明细里出现了真实值 %q: %q", tc.leak, reason)
			}
			// ⚠️ **诊断信息不许全丢** —— 错在哪一步要看得见。
			if !strings.Contains(reason, tc.keep) {
				t.Fatalf("失败明细 = %q,里面没有该保留的 %q", reason, tc.keep)
			}
			// ⚠️ **账号 id 另在 ID 字段里** —— 诊断信息不丢。
			if rep.Failures[0].ID != bad {
				t.Fatalf("失败明细里的账号 id = %d,想要 %d", rep.Failures[0].ID, bad)
			}
		})
	}
}

// TestRefreshFailureReasonHasNoCredentials —— 续期工作者的失败明细**不许带凭据**。
//
// ⚠️ 场景:上游续期失败(错误里带邮箱)**且**归还租约也失败
//
//	(存储层的错误里带 DSN 口令)⇒ 两条错误都会进 Reason ⇒ 两条都得抹。
func TestRefreshFailureReasonHasNoCredentials(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:        "x12-refresh@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	// ⚠️ 归还一律失败 —— 错误文本里带着 **DSN 口令**。
	ss := &releaseFailStore{
		Store:  st,
		relErr: errors.New("归还写库失败: postgres://user:placeholder-pass@127.0.0.1:1/db"),
	}
	// ⚠️ 上游续期失败 —— 错误文本里带着**邮箱**。
	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{}, errors.New("续期失败: leaky@example.invalid")
	}}

	w := pool.NewRefreshWorker(ss, f, pool.RefreshWorkerOptions{Now: now})
	rep, err := w.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Failed != 1 {
		t.Fatalf("Failed=%d,想要 1", rep.Failed)
	}
	if len(rep.Failures) != 1 {
		t.Fatalf("失败明细条数 = %d,想要 1", len(rep.Failures))
	}
	reason := rep.Failures[0].Reason

	for _, leak := range []string{"leaky@example.invalid", "placeholder-pass"} {
		if strings.Contains(reason, leak) {
			t.Fatalf("失败明细里出现了真实值 %q: %q", leak, reason)
		}
	}
	// ⚠️ **诊断信息不许全丢** —— 两段错在哪都要看得见。
	for _, keep := range []string{"续期失败", "归还维护租约失败"} {
		if !strings.Contains(reason, keep) {
			t.Fatalf("失败明细 = %q,里面没有该保留的 %q", reason, keep)
		}
	}
	// ⚠️ **账号 id 另在 ID 字段里** —— 诊断信息不丢。
	if rep.Failures[0].ID != id {
		t.Fatalf("失败明细里的账号 id = %d,想要 %d", rep.Failures[0].ID, id)
	}
}

// TestRefreshDeathReasonHasNoCredentials —— 续期工作者**判死理由**不许带凭据。
//
// ⚠️ **为什么这条用例必须存在** —— 判死理由(`RefreshSweepReport.Deaths[].Reason`)
// 是 `internal/pool/refresh.go` 里 `util.RedactText(outcome.reason)` **那一道**
// 写进去的;而 `outcome.reason` 是**上游拼出来的**
// (`pool.RefreshOutcome.Reason`,契约上只要求是短标签,实现方可能给别的)
// ⇒ 那道脱敏是**唯一**的防线 ⇒ 摘掉它,这条用例必须红。
//
// ⚠️ **上游理由里的两个真实值都要在** —— 邮箱那一档与 **DSN 口令**那一档:
// 只放一个的话,另一条形状就没有牙。
func TestRefreshDeathReasonHasNoCredentials(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "x13-death@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	// ⚠️ **上游拼出来的判死理由** —— 带着邮箱与 DSN 口令(占位值)。
	const deathReason = "续期凭据已失效: leaky@example.invalid postgres://user:placeholder-pass@127.0.0.1:1/db"
	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{Dead: true, Reason: deathReason}, nil
	}}

	rep, err := newRefreshWorker(st, f, pool.RefreshWorkerOptions{}).Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if rep.Dead != 1 {
		t.Fatalf("Dead=%d,想要 1", rep.Dead)
	}
	if len(rep.Deaths) != 1 {
		t.Fatalf("判死明细条数 = %d,想要 1", len(rep.Deaths))
	}
	reason := rep.Deaths[0].Reason

	// ⚠️ **本用例的牙** —— 两个真实值都不许出现。
	for _, leak := range []string{"leaky@example.invalid", "placeholder-pass"} {
		if strings.Contains(reason, leak) {
			t.Fatalf("判死理由里出现了真实值 %q: %q", leak, reason)
		}
	}
	// ⚠️ **诊断信息不许全丢** —— 错在哪一步要看得见。
	if !strings.Contains(reason, "续期凭据已失效") {
		t.Fatalf("判死理由 = %q,里面没有该保留的「续期凭据已失效」", reason)
	}
	// ⚠️ **账号 id 另在 ID 字段里** —— 诊断信息不丢。
	if rep.Deaths[0].ID != id {
		t.Fatalf("判死明细里的账号 id = %d,想要 %d", rep.Deaths[0].ID, id)
	}
}

// ---- 修复轮 1(F1):额度巡检的失败明细 ----

// credFailQuotaStore 是「落额度时返回一个**带凭据**的错误」的假存储层。
//
// ⚠️ **为什么要它** —— 额度巡检的失败有两个来源:
// 上游探测失败(prober)与**写库失败**(落额度)⇒ 两个来源都进同一份报告
// ⇒ 都要挡住。
//
// ⚠️ WithTx 必须覆写:巡检器在事务里调的是**事务绑定的那份 Store**
// ⇒ 不覆写的话事务里拿到的还是真库 ⇒ 写库不会失败 ⇒ 凭据根本进不了报告。
type credFailQuotaStore struct {
	pool.Store
	err error
}

// SetQuota 一律失败(错误文本里带着凭据)。
func (s *credFailQuotaStore) SetQuota(ctx context.Context, id int64, remaining *int, resetAt time.Time) error {
	return s.err
}

// WithTx 把事务绑定的那份 Store 也包一层假 Store。
func (s *credFailQuotaStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return s.Store.WithTx(ctx, func(tx pool.Store) error {
		return fn(&credFailQuotaStore{Store: tx, err: s.err})
	})
}

// credText 是「带邮箱 + 带 DSN 口令」的存储层错误文本(占位值)。
//
// ⚠️ **两个真实值都在** —— 只放一个的话,另一条防线就没有牙。
const credText = "连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db, 账号 leaky@example.invalid"

// TestQuotaFailureReasonHasNoCredentials —— 额度巡检的失败明细**不许带凭据**。
//
// ⚠️ **两个来源都要测** —— 上游探测失败(prober)与写库失败(SetQuota)
// ⇒ 两者都进 `QuotaSweepReport.Failures` ⇒ 两者都要抹。
func TestQuotaFailureReasonHasNoCredentials(t *testing.T) {
	// leak 是**绝对不许**出现在 Reason 里的两个真实值。
	leaks := []string{"placeholder-pass", "leaky@example.invalid"}

	t.Run("上游探测失败", func(t *testing.T) {
		st := newQuotaStore(t)
		id := insertAccount(t, st, pool.Account{Email: "x12-fix1-prober@example.invalid"})

		p := &fakeProber{probe: func(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
			return pool.QuotaInfo{}, errors.New(credText)
		}}

		rep, err := newChecker(st, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
		if err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		if len(rep.Failures) != 1 {
			t.Fatalf("失败明细条数 = %d,想要 1", len(rep.Failures))
		}
		reason := rep.Failures[0].Reason
		for _, leak := range leaks {
			if strings.Contains(reason, leak) {
				t.Fatalf("失败明细里出现了真实值 %q: %q", leak, reason)
			}
		}
		// ⚠️ **诊断信息不许全丢** —— 错在哪一步要看得见。
		if !strings.Contains(reason, "连库失败") {
			t.Fatalf("失败明细 = %q,里面没有该保留的「连库失败」", reason)
		}
		if rep.Failures[0].ID != id {
			t.Fatalf("失败明细里的账号 id = %d,想要 %d", rep.Failures[0].ID, id)
		}
	})

	t.Run("写库失败", func(t *testing.T) {
		st := newQuotaStore(t)
		id := insertAccount(t, st, pool.Account{Email: "x12-fix1-store@example.invalid"})

		ss := &credFailQuotaStore{Store: st, err: errors.New(credText)}
		p := &fakeProber{}

		rep, err := newChecker(ss, p, pool.QuotaCheckerOptions{}).Sweep(context.Background())
		if err != nil {
			t.Fatalf("Sweep: %v", err)
		}
		if len(rep.Failures) != 1 {
			t.Fatalf("失败明细条数 = %d,想要 1", len(rep.Failures))
		}
		reason := rep.Failures[0].Reason
		for _, leak := range leaks {
			if strings.Contains(reason, leak) {
				t.Fatalf("失败明细里出现了真实值 %q: %q", leak, reason)
			}
		}
		if !strings.Contains(reason, "连库失败") {
			t.Fatalf("失败明细 = %q,里面没有该保留的「连库失败」", reason)
		}
		if rep.Failures[0].ID != id {
			t.Fatalf("失败明细里的账号 id = %d,想要 %d", rep.Failures[0].ID, id)
		}
	})
}

// ---- 修复轮 1(F2):归还失败那条路(**没有**外层脱敏) ----

// cancelAndFailStore 是「认领之后立刻取消 ctx、且归还一律失败」的假存储层。
//
// ⚠️ **为什么要它** —— 归还失败走的是 `releaseClaims` 那条路,
// 而那条路**没有**外层脱敏 ⇒ 写进报告前必须**自己**抹一道
// ⇒ 用例必须**直达**那条路,否则照不到那道防线。
//
// ⚠️ **取消 ctx 是唯一的入口** —— 扫描器/工作者在**循环开头**检查 ctx.Err(),
// 取消之后才会走「归还没处理的那批 claim」那条路。
type cancelAndFailStore struct {
	pool.Store
	cancel context.CancelFunc
	relErr error
}

// ClaimForMaintenanceIDs 认领之后立刻取消 ctx(到期扫描器走这一条)。
func (s *cancelAndFailStore) ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]pool.Lease, error) {
	leases, err := s.Store.ClaimForMaintenanceIDs(ctx, ids, ttl)
	if err != nil {
		return nil, err
	}
	s.cancel()
	return leases, nil
}

// ClaimForMaintenance 认领之后立刻取消 ctx(续期工作者走这一条)。
func (s *cancelAndFailStore) ClaimForMaintenance(ctx context.Context, statuses []pool.Status, limit int, ttl time.Duration) ([]pool.Lease, error) {
	leases, err := s.Store.ClaimForMaintenance(ctx, statuses, limit, ttl)
	if err != nil {
		return nil, err
	}
	s.cancel()
	return leases, nil
}

// ReleaseMaintenance 一律失败(错误文本里带着凭据)。
func (s *cancelAndFailStore) ReleaseMaintenance(ctx context.Context, token string) error {
	return s.relErr
}

// TestExpiryReleaseFailureReasonHasNoCredentials —— 到期扫描器**归还失败**那条路上的
// 失败明细**不许带凭据**。
//
// ⚠️ **这条路径没有外层脱敏** —— 它的 Reason 是 `releaseFailureReason(...)`
// **直接**写进报告的 ⇒ 写进去之前的那道 `util.RedactText` 是**唯一**的防线
// ⇒ 摘掉它,这条用例必须红。
func TestExpiryReleaseFailureReasonHasNoCredentials(t *testing.T) {
	st := newExpiryStore(t, expiryBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:       "x12-fix1-expiry@example.invalid",
		Status:      pool.StatusCooldown,
		StatusUntil: expiryBaseTime.Add(-time.Minute),
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ss := &cancelAndFailStore{Store: st, cancel: cancel, relErr: errors.New(credText)}

	rep, err := newScanner(ss, fixedNow(expiryBaseTime), 0).Sweep(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Sweep 的错误 = %v,想要 context.Canceled", err)
	}
	if rep.Failed != 1 {
		t.Fatalf("Failed=%d,想要 1(归还失败必须计入 Failed)", rep.Failed)
	}
	if len(rep.Failures) != 1 {
		t.Fatalf("失败明细条数 = %d,想要 1", len(rep.Failures))
	}
	reason := rep.Failures[0].Reason
	for _, leak := range []string{"placeholder-pass", "leaky@example.invalid"} {
		if strings.Contains(reason, leak) {
			t.Fatalf("失败明细里出现了真实值 %q: %q", leak, reason)
		}
	}
	// ⚠️ **诊断信息不许全丢** —— 归还失败这件事要看得见。
	if !strings.Contains(reason, "归还维护租约失败") {
		t.Fatalf("失败明细 = %q,想要提到「归还维护租约失败」", reason)
	}
	if rep.Failures[0].ID != id {
		t.Fatalf("失败明细里的账号 id = %d,想要 %d", rep.Failures[0].ID, id)
	}
}

// TestRefreshReleaseFailureReasonHasNoCredentials —— 续期工作者**归还失败**那条路上的
// 失败明细**不许带凭据**。
//
// ⚠️ **同到期扫描器** —— 但那是**另一个写入点**(internal/pool/refresh.go 的
// releaseClaims)⇒ 两处都得有用例,否则其中一处是没人验证过的代码。
func TestRefreshReleaseFailureReasonHasNoCredentials(t *testing.T) {
	st := newQuotaStore(t)
	id := insertAccount(t, st, pool.Account{
		Email:        "x12-fix1-refresh@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ss := &cancelAndFailStore{Store: st, cancel: cancel, relErr: errors.New(credText)}

	w := pool.NewRefreshWorker(ss, &fakeRefresher{}, pool.RefreshWorkerOptions{Now: fixedNow(quotaBaseTime)})
	rep, err := w.Sweep(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Sweep 的错误 = %v,想要 context.Canceled", err)
	}
	if rep.Failed != 1 {
		t.Fatalf("Failed=%d,想要 1(归还失败必须计入 Failed)", rep.Failed)
	}
	if len(rep.Failures) != 1 {
		t.Fatalf("失败明细条数 = %d,想要 1", len(rep.Failures))
	}
	reason := rep.Failures[0].Reason
	for _, leak := range []string{"placeholder-pass", "leaky@example.invalid"} {
		if strings.Contains(reason, leak) {
			t.Fatalf("失败明细里出现了真实值 %q: %q", leak, reason)
		}
	}
	if !strings.Contains(reason, "归还维护租约失败") {
		t.Fatalf("失败明细 = %q,想要提到「归还维护租约失败」", reason)
	}
	if rep.Failures[0].ID != id {
		t.Fatalf("失败明细里的账号 id = %d,想要 %d", rep.Failures[0].ID, id)
	}
}
