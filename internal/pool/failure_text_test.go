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
