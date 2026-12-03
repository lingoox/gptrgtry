// Package pooltest 是 pool.Store 的共享契约套件。
//
// ⚠️ **为什么单独一个包** —— 测试文件不能被别的包 import;
// 而 Postgres 实现在 internal/pool/postgres(另一个目录) ⇒ 套件必须能被 import。
package pooltest

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/pool"
)

// RunStoreSuite 跑 pool.Store 的契约套件(T53.1~T53.9)。
//
// ⚠️ **open 是参数** —— 同一套用例要跑 SQLite 与 Postgres 两个实现。
//
// ⚠️ **open 的第二个返回值是「把实现自己的时钟往前推」** ——
//
//	T53.9(「维护租约可过期 ⇒ 过期后能再认领」)要**确定性地**推时间,
//	而 **time.Sleep 是 flaky 的根源**(本仓的硬规矩)。
//
// ⚠️ **每条用例都要有牙** —— 「断言了但恒真」= 没写。
func RunStoreSuite(t *testing.T, open func(t *testing.T) (pool.Store, func(time.Duration))) {
	t.Helper()
	ctx := context.Background()
	_ = ctx
	runCRUDCases(t, open)
	runLeaseCases(t, open)
	runMaintenanceCases(t, open)
}

// openStore 是套件内部到处要用的「开一份自己的库」的形状。
type openStore func(t *testing.T) (pool.Store, func(time.Duration))

// testEmail 生成一个占位邮箱。
//
// ⚠️ **只用 example.invalid** —— 真实邮箱绝不许进测试代码。
func testEmail(name string) string {
	return fmt.Sprintf("%s@example.invalid", name)
}

// insertAccount 插一个指定状态的账号,返回它的 id。
//
// ⚠️ 凭据一律占位值(test-access-token / test-refresh-token)。
func insertAccount(t *testing.T, s pool.Store, name string, status pool.Status) int64 {
	t.Helper()
	id, err := s.InsertAccount(context.Background(), pool.Account{
		Email:         testEmail(name),
		AccessToken:   "test-access-token",
		RefreshToken:  "test-refresh-token",
		Status:        status,
		FingerprintID: 1,
		DeviceID:      "test-device-" + name,
	})
	if err != nil {
		t.Fatalf("插入账号: %v", err)
	}
	return id
}

// claimIDs 把一次认领结果里的账号 id 摘出来。
func claimIDs(leases []pool.Lease) []int64 {
	out := make([]int64, 0, len(leases))
	for _, l := range leases {
		out = append(out, l.Account.ID)
	}
	return out
}

// ---- T53.1 / T53.2:账号与状态 ----

func runCRUDCases(t *testing.T, open openStore) {
	t.Helper()
	ctx := context.Background()

	t.Run("T53.1 基本 CRUD", func(t *testing.T) {
		s, _ := open(t)

		id := insertAccount(t, s, "crud-1", pool.StatusFresh)
		if id <= 0 {
			t.Fatalf("插入返回的 id = %d,想要 > 0", id)
		}

		a, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Email != testEmail("crud-1") {
			t.Fatalf("读回的邮箱与插入的不一致(id=%d)", id)
		}
		if a.Status != pool.StatusFresh {
			t.Fatalf("状态 = %q,想要 %q(id=%d)", a.Status, pool.StatusFresh, id)
		}
		if a.DeviceID != "test-device-crud-1" {
			t.Fatalf("设备 id 与插入的不一致(id=%d)", id)
		}
		if a.FingerprintID != 1 {
			t.Fatalf("指纹 id = %d,想要 1(id=%d)", a.FingerprintID, id)
		}

		// ⚠️ 按邮箱取到的必须是**同一条**。
		b, err := s.GetAccountByEmail(ctx, testEmail("crud-1"))
		if err != nil {
			t.Fatalf("按邮箱取账号(id=%d): %v", id, err)
		}
		if b.ID != id {
			t.Fatalf("按邮箱取到的 id = %d,想要 %d", b.ID, id)
		}

		// ⚠️ 重复邮箱 ⇒ ErrEmailExists。
		//   设备 id 换一个 —— 否则撞的是 device_id 的唯一约束,报错会串。
		_, err = s.InsertAccount(ctx, pool.Account{
			Email:         testEmail("crud-1"),
			AccessToken:   "test-access-token",
			RefreshToken:  "test-refresh-token",
			Status:        pool.StatusFresh,
			FingerprintID: 1,
			DeviceID:      "test-device-crud-1-dup",
		})
		if !errors.Is(err, pool.ErrEmailExists) {
			t.Fatalf("重复邮箱的错误 = %v,想要 ErrEmailExists", err)
		}

		// ⚠️ 不存在的 id ⇒ ErrNotFound。
		if _, err := s.GetAccount(ctx, id+9999); !errors.Is(err, pool.ErrNotFound) {
			t.Fatalf("取不存在的账号的错误 = %v,想要 ErrNotFound", err)
		}

		// ⚠️ UpdateAccount 只改资料字段 —— 状态不许跟着变。
		a.DeviceID = "test-device-crud-1-updated"
		if err := s.UpdateAccount(ctx, a); err != nil {
			t.Fatalf("更新账号 id=%d: %v", id, err)
		}
		a2, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a2.DeviceID != "test-device-crud-1-updated" {
			t.Fatalf("更新后的设备 id 不对(id=%d)", id)
		}
		if a2.Status != pool.StatusFresh {
			t.Fatalf("更新资料后状态变成了 %q,想要 %q(id=%d)", a2.Status, pool.StatusFresh, id)
		}

		// ⚠️ ListAccounts 按 id 升序。
		id2 := insertAccount(t, s, "crud-2", pool.StatusFresh)
		id3 := insertAccount(t, s, "crud-3", pool.StatusFresh)
		list, err := s.ListAccounts(ctx)
		if err != nil {
			t.Fatalf("列账号: %v", err)
		}
		for i := 1; i < len(list); i++ {
			if list[i-1].ID >= list[i].ID {
				t.Fatalf("列账号没按 id 升序:第 %d 条 id=%d,第 %d 条 id=%d", i-1, list[i-1].ID, i, list[i].ID)
			}
		}
		got := map[int64]bool{}
		for _, acc := range list {
			got[acc.ID] = true
		}
		for _, want := range []int64{id, id2, id3} {
			if !got[want] {
				t.Fatalf("列账号里没有 id=%d", want)
			}
		}
	})

	t.Run("T53.2 状态与计数", func(t *testing.T) {
		s, _ := open(t)
		id := insertAccount(t, s, "state-1", pool.StatusFresh)

		until := time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC)
		if err := s.SetStatus(ctx, id, pool.StatusCooldown, until, "冷却"); err != nil {
			t.Fatalf("设置状态 id=%d: %v", id, err)
		}
		a, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Status != pool.StatusCooldown {
			t.Fatalf("状态 = %q,想要 %q(id=%d)", a.Status, pool.StatusCooldown, id)
		}
		if !a.StatusUntil.Equal(until) {
			t.Fatalf("状态解除时间 = %v,想要 %v(id=%d)", a.StatusUntil, until, id)
		}
		if a.LastError != "冷却" {
			t.Fatalf("最近错误 = %q,想要 %q(id=%d)", a.LastError, "冷却", id)
		}

		// ⚠️ 403 计数必须**原子累加** —— 读-改-写在并发下会丢。
		n1, err := s.IncrementForbidden(ctx, id)
		if err != nil {
			t.Fatalf("累加 403 计数 id=%d: %v", id, err)
		}
		n2, err := s.IncrementForbidden(ctx, id)
		if err != nil {
			t.Fatalf("累加 403 计数 id=%d: %v", id, err)
		}
		if n1 != 1 || n2 != 2 {
			t.Fatalf("403 计数 = %d / %d,想要 1 / 2(id=%d)", n1, n2, id)
		}

		if err := s.IncrementUsed(ctx, id); err != nil {
			t.Fatalf("累加使用次数 id=%d: %v", id, err)
		}
		a, err = s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.UsedCount != 1 {
			t.Fatalf("使用次数 = %d,想要 1(id=%d)", a.UsedCount, id)
		}
		if err := s.IncrementUsed(ctx, id); err != nil {
			t.Fatalf("累加使用次数 id=%d: %v", id, err)
		}
		a, err = s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.UsedCount != 2 {
			t.Fatalf("使用次数 = %d,想要 2(id=%d)", a.UsedCount, id)
		}

		// ⚠️ 额度:5 与「未知(nil)」必须能分开。
		remaining := 5
		resetAt := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
		if err := s.SetQuota(ctx, id, &remaining, resetAt); err != nil {
			t.Fatalf("写额度 id=%d: %v", id, err)
		}
		a, err = s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.ImageRemaining == nil {
			t.Fatalf("额度是 nil,想要 5(id=%d)", id)
		}
		if *a.ImageRemaining != 5 {
			t.Fatalf("额度 = %d,想要 5(id=%d)", *a.ImageRemaining, id)
		}

		// ⚠️ 这条是「nil 落成 NULL」的牙 —— nil ≠ 0(0 是「额度用完」)。
		if err := s.SetQuota(ctx, id, nil, resetAt); err != nil {
			t.Fatalf("写额度 id=%d: %v", id, err)
		}
		a, err = s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.ImageRemaining != nil {
			t.Fatalf("额度 = %d,想要 nil(额度未知)(id=%d)", *a.ImageRemaining, id)
		}
	})
}

// ---- T53.3 / T53.4:请求租约 ----

func runLeaseCases(t *testing.T, open openStore) {
	t.Helper()
	ctx := context.Background()

	t.Run("T53.3 原子领号", func(t *testing.T) {
		s, _ := open(t)
		id := insertAccount(t, s, "acquire-1", pool.StatusFresh)

		// ⚠️ **真并发** —— 两个 goroutine 同时起跑(用 channel 放行),
		//   绝不串行模拟,也绝不用 time.Sleep。
		start := make(chan struct{})
		type acquireResult struct {
			lease pool.Lease
			err   error
		}
		results := make(chan acquireResult, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				l, err := s.AcquireLease(ctx, pool.AcquireRequest{Candidates: []int64{id}})
				results <- acquireResult{lease: l, err: err}
			}()
		}
		close(start)
		wg.Wait()
		close(results)

		won, missed := 0, 0
		for r := range results {
			switch {
			case r.err == nil:
				won++
				if r.lease.Account.ID != id {
					t.Fatalf("领到的账号 id = %d,想要 %d", r.lease.Account.ID, id)
				}
			case errors.Is(r.err, pool.ErrNoAvailableAccount):
				missed++
			default:
				t.Fatalf("领号的错误 = %v,想要 nil 或 ErrNoAvailableAccount", r.err)
			}
		}
		if won != 1 || missed != 1 {
			t.Fatalf("成功 %d 次 / 落空 %d 次,想要各 1 次(id=%d)", won, missed, id)
		}
	})

	t.Run("T53.4 租约归还与续租", func(t *testing.T) {
		s, _ := open(t)
		id := insertAccount(t, s, "lease-1", pool.StatusFresh)

		lease, err := s.AcquireLease(ctx, pool.AcquireRequest{Candidates: []int64{id}, TTL: time.Minute})
		if err != nil {
			t.Fatalf("领号 id=%d: %v", id, err)
		}
		if lease.Token == "" {
			t.Fatalf("租约令牌是空的(id=%d)", id)
		}

		renewed, err := s.RenewLease(ctx, lease.Token, 5*time.Minute)
		if err != nil {
			t.Fatalf("续租: %v", err)
		}
		if !renewed.ExpiresAt.After(lease.ExpiresAt) {
			t.Fatalf("续租后的到期时间 %v 不晚于原来的 %v(id=%d)", renewed.ExpiresAt, lease.ExpiresAt, id)
		}

		if _, err := s.RenewLease(ctx, "wrong-token", time.Minute); !errors.Is(err, pool.ErrLeaseLost) {
			t.Fatalf("续租错令牌的错误 = %v,想要 ErrLeaseLost", err)
		}

		if err := s.ReleaseLease(ctx, lease.Token, pool.StatusFresh, time.Time{}); err != nil {
			t.Fatalf("归还租约 id=%d: %v", id, err)
		}
		a, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Status != pool.StatusFresh {
			t.Fatalf("归还后的状态 = %q,想要 %q(id=%d)", a.Status, pool.StatusFresh, id)
		}

		// ⚠️ ABA:第一次已经清空租约,再归还一次必须是 ErrLeaseLost。
		if err := s.ReleaseLease(ctx, lease.Token, pool.StatusFresh, time.Time{}); !errors.Is(err, pool.ErrLeaseLost) {
			t.Fatalf("重复归还的错误 = %v,想要 ErrLeaseLost(id=%d)", err, id)
		}
		if err := s.ReleaseLease(ctx, "wrong-token", pool.StatusFresh, time.Time{}); !errors.Is(err, pool.ErrLeaseLost) {
			t.Fatalf("归还错令牌的错误 = %v,想要 ErrLeaseLost", err)
		}
	})
}

// ---- T53.5 ~ T53.9:维护租约 ----

func runMaintenanceCases(t *testing.T, open openStore) {
	t.Helper()
	ctx := context.Background()

	t.Run("T53.5 到期回收(维护租约不许被误伤)", func(t *testing.T) {
		s, _ := open(t)
		idA := insertAccount(t, s, "reclaim-a", pool.StatusFresh)
		idB := insertAccount(t, s, "reclaim-b", pool.StatusNeedRefresh)

		lease, err := s.AcquireLease(ctx, pool.AcquireRequest{Candidates: []int64{idA}})
		if err != nil {
			t.Fatalf("领号 id=%d: %v", idA, err)
		}
		claims, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("认领维护租约 id=%d: %v", idB, err)
		}
		if len(claims) != 1 {
			t.Fatalf("维护认领数 = %d,想要 1", len(claims))
		}
		if claims[0].Account.ID != idB {
			t.Fatalf("维护认领到的 id = %d,想要 %d", claims[0].Account.ID, idB)
		}

		// ⚠️ 传一个**显式的未来时刻**进去 ——
		//   相对租约自己的到期点往后推一点,免得依赖「实现时钟现在几点」。
		future := lease.ExpiresAt.Add(time.Minute)
		n, err := s.ReclaimExpiredLeases(ctx, future)
		if err != nil {
			t.Fatalf("回收过期租约: %v", err)
		}
		if n != 1 {
			t.Fatalf("回收条数 = %d,想要 1(只该回收请求租约那一条)", n)
		}

		a, err := s.GetAccount(ctx, idA)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", idA, err)
		}
		if a.Status != pool.StatusFresh {
			t.Fatalf("回收后的状态 = %q,想要 %q(id=%d)", a.Status, pool.StatusFresh, idA)
		}

		b, err := s.GetAccount(ctx, idB)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", idB, err)
		}
		if b.Status != pool.StatusNeedRefresh {
			t.Fatalf("维护租约那行的状态变成了 %q,想要 %q(id=%d)", b.Status, pool.StatusNeedRefresh, idB)
		}
		// ⚠️ **维护租约还在** ⇒ 再认领抢不走(时钟没推进)⇒ 证明回收没动它。
		again, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("再认领维护租约 id=%d: %v", idB, err)
		}
		if len(again) != 0 {
			t.Fatalf("再认领数 = %d,想要 0(维护租约还没到期)", len(again))
		}
	})

	t.Run("T53.6 维护认领", func(t *testing.T) {
		s, advance := open(t)
		id := insertAccount(t, s, "maint-1", pool.StatusNeedRefresh)

		claims, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("认领维护租约 id=%d: %v", id, err)
		}
		if len(claims) != 1 {
			t.Fatalf("维护认领数 = %d,想要 1", len(claims))
		}
		if claims[0].Account.ID != id {
			t.Fatalf("维护认领到的 id = %d,想要 %d", claims[0].Account.ID, id)
		}
		if claims[0].Token == "" {
			t.Fatalf("维护租约令牌是空的(id=%d)", id)
		}
		if claims[0].ExpiresAt.IsZero() {
			t.Fatalf("维护租约的到期时间是零值(id=%d)", id)
		}
		if !claims[0].ExpiresAt.Equal(claims[0].ExpiresAt.Truncate(time.Second)) {
			t.Fatalf("维护租约的到期时间不是整秒(id=%d)", id)
		}

		// ⚠️ **认领不改状态** —— 状态机只归 SetStatus 管。
		a, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Status != pool.StatusNeedRefresh {
			t.Fatalf("认领后状态变成了 %q,想要 %q(id=%d)", a.Status, pool.StatusNeedRefresh, id)
		}

		// ⚠️ 归还**必须成功** —— 这一条同时证明「租约列确实被盖上了」
		//   (ReleaseMaintenance 的 WHERE 是 lease_token = ?,盖不上就影响 0 行 ⇒ ErrLeaseLost)。
		if err := s.ReleaseMaintenance(ctx, claims[0].Token); err != nil {
			t.Fatalf("归还维护租约 id=%d: %v", id, err)
		}

		// ⚠️ 到期时刻 = 「存储的现在」+ TTL ——
		//   套件拿不到实现的时钟,就用**推时钟的差值**证明:
		//   时钟往前推 2 分钟,到期时刻也必须跟着往后推 2 分钟。
		advance(2 * time.Minute)
		again, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("再认领维护租约 id=%d: %v", id, err)
		}
		if len(again) != 1 {
			t.Fatalf("再认领数 = %d,想要 1", len(again))
		}
		if got := again[0].ExpiresAt.Sub(claims[0].ExpiresAt); got != 2*time.Minute {
			t.Fatalf("两次认领的到期时刻之差 = %v,想要 2m(到期时刻 = 存储的现在 + TTL)(id=%d)", got, id)
		}
	})

	t.Run("T53.7 维护认领互斥", func(t *testing.T) {
		s, _ := open(t)
		ids := []int64{
			insertAccount(t, s, "maint-a", pool.StatusNeedRefresh),
			insertAccount(t, s, "maint-b", pool.StatusNeedRefresh),
			insertAccount(t, s, "maint-c", pool.StatusNeedRefresh),
		}

		// ⚠️ **真并发** —— 两个 goroutine 同时起跑(用 channel 放行)。
		start := make(chan struct{})
		type claimResult struct {
			ids []int64
			err error
		}
		results := make(chan claimResult, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				leases, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
				results <- claimResult{ids: claimIDs(leases), err: err}
			}()
		}
		close(start)
		wg.Wait()
		close(results)

		seen := map[int64]int{}
		for r := range results {
			if r.err != nil {
				t.Fatalf("认领维护租约: %v", r.err)
			}
			for _, id := range r.ids {
				seen[id]++
			}
		}
		// ⚠️ 每个号**至多**被认领一次(结果集不许重叠)。
		for id, n := range seen {
			if n != 1 {
				t.Fatalf("账号 id=%d 被认领了 %d 次,想要 1 次", id, n)
			}
		}
		// ⚠️ 并集 == 那 3 个号 ⇒ 每个号**都被**认领了一次。
		for _, id := range ids {
			if seen[id] != 1 {
				t.Fatalf("账号 id=%d 被认领了 %d 次,想要 1 次", id, seen[id])
			}
		}
	})

	t.Run("T53.8 维护归还", func(t *testing.T) {
		s, _ := open(t)
		id := insertAccount(t, s, "maint-release", pool.StatusNeedRefresh)

		claims, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("认领维护租约 id=%d: %v", id, err)
		}
		if len(claims) != 1 {
			t.Fatalf("维护认领数 = %d,想要 1", len(claims))
		}
		if err := s.ReleaseMaintenance(ctx, claims[0].Token); err != nil {
			t.Fatalf("归还维护租约 id=%d: %v", id, err)
		}

		// ⚠️ **不改 status** —— 维护租约不是请求租约,归还不意味着「号回到池子」。
		a, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Status != pool.StatusNeedRefresh {
			t.Fatalf("归还后状态变成了 %q,想要 %q(id=%d)", a.Status, pool.StatusNeedRefresh, id)
		}

		if err := s.ReleaseMaintenance(ctx, "wrong-token"); !errors.Is(err, pool.ErrLeaseLost) {
			t.Fatalf("归还错令牌的错误 = %v,想要 ErrLeaseLost", err)
		}
		// ⚠️ ABA:第一次已经清空租约,再归还一次必须是 ErrLeaseLost。
		if err := s.ReleaseMaintenance(ctx, claims[0].Token); !errors.Is(err, pool.ErrLeaseLost) {
			t.Fatalf("重复归还的错误 = %v,想要 ErrLeaseLost(id=%d)", err, id)
		}
	})

	t.Run("T53.9 维护租约可过期", func(t *testing.T) {
		s, advance := open(t)
		id := insertAccount(t, s, "maint-expire", pool.StatusNeedRefresh)

		claims, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("认领维护租约 id=%d: %v", id, err)
		}
		if len(claims) != 1 {
			t.Fatalf("维护认领数 = %d,想要 1", len(claims))
		}

		// ⚠️ 租约还没到期 ⇒ 抢不走。
		again, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("再认领维护租约 id=%d: %v", id, err)
		}
		if len(again) != 0 {
			t.Fatalf("再认领数 = %d,想要 0(租约还没到期)", len(again))
		}

		// ⚠️ **推注入的时钟,不是 sleep**。
		advance(2 * time.Minute)

		third, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("推进时钟后认领维护租约 id=%d: %v", id, err)
		}
		if len(third) != 1 {
			t.Fatalf("推进时钟后认领数 = %d,想要 1(租约已过期)", len(third))
		}
		if third[0].Account.ID != id {
			t.Fatalf("推进时钟后认领到的 id = %d,想要 %d", third[0].Account.ID, id)
		}
	})
}
