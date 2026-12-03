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

// Clock 是「被测实现自己的时钟」。
//
// ⚠️ **为什么套件要拿到它** ——
// ① T53.6 要断言「到期时刻 = 现在 + TTL」⇒ **TTL 的大小必须被钉住**
// (用「两次认领的到期时刻之差」那种写法 ⇒ TTL 写错也测不出来);
// ② T53.9 要**确定性地**推时间;
// 而 **time.Sleep 是 flaky 的根源**(本仓的硬规矩)。
//
// ⚠️ **两个实现都必须支持注入时钟** —— SQLite 已有 `WithClock`(见
// `internal/pool/sqlite/sqlite.go`);Postgres 实现**照抄一个**。
// ⚠️ 这也**正是 D4 要求的**:SQLite 的「现在」来自 **Go 的时钟**(不是数据库时间),
// Postgres 若用数据库的 `now()` ⇒ 两套实现的时间口径就会漂移 ⇒ 套件会失真。
type Clock struct {
	// Now 读实现自己的时钟。
	Now func() time.Time
	// Advance 把实现自己的时钟往前推 d。
	Advance func(time.Duration)
}

// RunStoreSuite 跑 pool.Store 的契约套件。
//
// ⚠️ **open 是参数** —— 同一套用例要跑 SQLite 与 Postgres 两个实现。
//
// ⚠️ **每条用例都要有牙** —— 「断言了但恒真」= 没写。
func RunStoreSuite(t *testing.T, open func(t *testing.T) (pool.Store, Clock)) {
	t.Helper()
	runCases(t, open)
}

// runCases 跑全部用例组。
func runCases(t *testing.T, open openStore) {
	t.Helper()
	runCRUDCases(t, open)
	runLeaseCases(t, open)
	runMaintenanceCases(t, open)
}

// openStore 是套件内部到处要用的「开一份自己的库」的形状。
type openStore func(t *testing.T) (pool.Store, Clock)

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
		s, clk := open(t)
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

		// ⚠️ **到期时刻 == 实现自己的「现在」+ TTL** ——
		//   这条把 **TTL 的大小钉死**(用「两次认领的到期时刻之差」那种写法 ⇒ TTL 写错也测不出来)。
		//   ⚠️ Truncate(time.Second):实现把到期时刻**截断到整秒**。
		want := clk.Now().Add(time.Minute).Truncate(time.Second)
		if !claims[0].ExpiresAt.Equal(want) {
			t.Fatalf("维护租约的到期时刻 = %v,想要 %v(实现自己的现在 + TTL)(id=%d)", claims[0].ExpiresAt, want, id)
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
		s, clk := open(t)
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

		// ⚠️ **推注入的时钟,不是 sleep** —— 推到 TTL 的**一半**。
		clk.Advance(30 * time.Second)

		half, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("推到 TTL 一半后认领维护租约 id=%d: %v", id, err)
		}
		if len(half) != 0 {
			t.Fatalf("推到 TTL 一半后认领数 = %d,想要 0(租约还没到期)", len(half))
		}

		// ⚠️ 再推过 TTL ⇒ **能抢走**(拿到同一个号,且**令牌不同**)。
		clk.Advance(31 * time.Second)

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
		if third[0].Token == claims[0].Token {
			t.Fatalf("过期后重新认领拿到的令牌与原来相同(id=%d)", id)
		}
	})

	t.Run("T53.10 事务内可调用", func(t *testing.T) {
		s, _ := open(t)
		// ⚠️ 三个子场景用**三种不同的状态** ——
		//   认领会一次领走**所有**候选(不只一条)⇒ 状态不同才能把每个子场景隔离开。
		idRollback := insertAccount(t, s, "maint-tx-rollback", pool.StatusNeedRefresh)
		idGuarded := insertAccount(t, s, "maint-tx-guarded", pool.StatusQuotaExhausted)
		idRelease := insertAccount(t, s, "maint-tx-release", pool.StatusSuspect)

		// ① **事务回滚 ⇒ 认领随事务回滚** ——
		//   回调返回非 nil 错误 ⇒ WithTx 回滚 ⇒ 租约不留下脏数据。
		rollbackErr := errors.New("回滚")
		err := s.WithTx(ctx, func(tx pool.Store) error {
			claims, err := tx.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
			if err != nil {
				return err
			}
			if len(claims) != 1 || claims[0].Account.ID != idRollback {
				return fmt.Errorf("事务内认领到的 = %v,想要 [%d]", claimIDs(claims), idRollback)
			}
			return rollbackErr
		})
		if !errors.Is(err, rollbackErr) {
			t.Fatalf("WithTx 的错误 = %v,想要 %v", err, rollbackErr)
		}
		// 回滚之后**再认领拿得到同一个号** ⇒ 没有脏租约留下。
		after, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("回滚后认领维护租约: %v", err)
		}
		if len(after) != 1 || after[0].Account.ID != idRollback {
			t.Fatalf("回滚后再认领拿到的 = %v,想要 [%d](脏租约留下了)", claimIDs(after), idRollback)
		}
		if err := s.ReleaseMaintenance(ctx, after[0].Token); err != nil {
			t.Fatalf("归还维护租约: %v", err)
		}

		// ② 事务内 **SetStatusGuarded** 可用 ⇒ 状态真改了、租约被消费。
		var guardedToken string
		err = s.WithTx(ctx, func(tx pool.Store) error {
			claims, err := tx.ClaimForMaintenance(ctx, []pool.Status{pool.StatusQuotaExhausted}, 10, time.Minute)
			if err != nil {
				return err
			}
			if len(claims) != 1 {
				return fmt.Errorf("事务内认领数 = %d,想要 1", len(claims))
			}
			guardedToken = claims[0].Token
			return tx.SetStatusGuarded(ctx, idGuarded, pool.StatusFresh, time.Time{}, "续期完成", claims[0].Token)
		})
		if err != nil {
			t.Fatalf("事务内带守卫改状态: %v", err)
		}
		a, err := s.GetAccount(ctx, idGuarded)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", idGuarded, err)
		}
		if a.Status != pool.StatusFresh {
			t.Fatalf("事务内带守卫改状态后的状态 = %q,想要 %q(id=%d)", a.Status, pool.StatusFresh, idGuarded)
		}
		// 租约被消费 ⇒ 旧令牌再也还不掉。
		if err := s.ReleaseMaintenance(ctx, guardedToken); !errors.Is(err, pool.ErrLeaseLost) {
			t.Fatalf("归还已消费的维护租约的错误 = %v,想要 ErrLeaseLost", err)
		}

		// ③ 事务内 **ReleaseMaintenance** 可用。
		err = s.WithTx(ctx, func(tx pool.Store) error {
			claims, err := tx.ClaimForMaintenance(ctx, []pool.Status{pool.StatusSuspect}, 10, time.Minute)
			if err != nil {
				return err
			}
			if len(claims) != 1 {
				return fmt.Errorf("事务内认领数 = %d,想要 1", len(claims))
			}
			return tx.ReleaseMaintenance(ctx, claims[0].Token)
		})
		if err != nil {
			t.Fatalf("事务内归还维护租约: %v", err)
		}
		// 归还成功 ⇒ 租约没了 ⇒ 再认领拿得到它。
		again, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusSuspect}, 10, time.Minute)
		if err != nil {
			t.Fatalf("再认领维护租约: %v", err)
		}
		if len(again) != 1 || again[0].Account.ID != idRelease {
			t.Fatalf("事务内归还后再认领拿到的 = %v,想要 [%d]", claimIDs(again), idRelease)
		}
	})

	t.Run("T53.11 维护不碰 fresh", func(t *testing.T) {
		s, _ := open(t)
		freshID := insertAccount(t, s, "fresh-1", pool.StatusFresh)
		needID := insertAccount(t, s, "maint-2", pool.StatusNeedRefresh)

		// ⚠️ 只传 fresh ⇒ **拿到 0 条**(实现层直接去掉 fresh)。
		only, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusFresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("只传 fresh 认领: %v", err)
		}
		if len(only) != 0 {
			t.Fatalf("只传 fresh 时认领数 = %d,想要 0(维护认领永远不碰 fresh)", len(only))
		}

		// ⚠️ 混合传 ⇒ **只拿到那个 need_refresh 的号**。
		mixed, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusFresh, pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("混合认领: %v", err)
		}
		if len(mixed) != 1 {
			t.Fatalf("混合认领数 = %d,想要 1", len(mixed))
		}
		if mixed[0].Account.ID != needID {
			t.Fatalf("混合认领到的 id = %d,想要 %d", mixed[0].Account.ID, needID)
		}

		// ⚠️ 那个 fresh 的号**仍然能被请求路径领走** ⇒ 证明维护压根没碰它。
		lease, err := s.AcquireLease(ctx, pool.AcquireRequest{Candidates: []int64{freshID}})
		if err != nil {
			t.Fatalf("请求路径领 fresh 号 id=%d: %v", freshID, err)
		}
		if lease.Account.ID != freshID {
			t.Fatalf("请求路径领到的 id = %d,想要 %d", lease.Account.ID, freshID)
		}
	})

	t.Run("T53.12 落状态带租约守卫", func(t *testing.T) {
		s, _ := open(t)
		id := insertAccount(t, s, "maint-guarded", pool.StatusNeedRefresh)

		claims, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("认领维护租约 id=%d: %v", id, err)
		}
		if len(claims) != 1 {
			t.Fatalf("维护认领数 = %d,想要 1", len(claims))
		}

		// ⚠️ 令牌对不上 ⇒ ErrLeaseLost,**状态一个字都没变**。
		if err := s.SetStatusGuarded(ctx, id, pool.StatusDead, time.Time{}, "错令牌", "wrong-token"); !errors.Is(err, pool.ErrLeaseLost) {
			t.Fatalf("错令牌改状态的错误 = %v,想要 ErrLeaseLost", err)
		}
		a, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Status != pool.StatusNeedRefresh {
			t.Fatalf("错令牌后状态变成了 %q,想要 %q(id=%d)", a.Status, pool.StatusNeedRefresh, id)
		}
		if a.LastError != "" {
			t.Fatalf("错令牌后 last_error = %q,想要空(id=%d)", a.LastError, id)
		}

		// ⚠️ 令牌对得上 ⇒ nil,状态真的改了。
		if err := s.SetStatusGuarded(ctx, id, pool.StatusFresh, time.Time{}, "续期完成", claims[0].Token); err != nil {
			t.Fatalf("带租约改状态 id=%d: %v", id, err)
		}
		a, err = s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Status != pool.StatusFresh {
			t.Fatalf("带租约改状态后的状态 = %q,想要 %q(id=%d)", a.Status, pool.StatusFresh, id)
		}
		if a.LastError != "续期完成" {
			t.Fatalf("带租约改状态后的 last_error = %q,想要 %q(id=%d)", a.LastError, "续期完成", id)
		}

		// ⚠️ **租约被消费** ⇒ 旧令牌再也还不掉。
		if err := s.ReleaseMaintenance(ctx, claims[0].Token); !errors.Is(err, pool.ErrLeaseLost) {
			t.Fatalf("归还已消费的维护租约的错误 = %v,想要 ErrLeaseLost(id=%d)", err, id)
		}
	})

	t.Run("T53.13 归还不核对过期", func(t *testing.T) {
		s, clk := open(t)
		// ⚠️ 两个子场景用**两种不同的状态** ——
		//   认领会一次领走**所有**候选(不只一条)⇒ 状态不同才能把两个子场景隔离开。
		idExpired := insertAccount(t, s, "maint-expired", pool.StatusNeedRefresh)
		idTaken := insertAccount(t, s, "maint-taken", pool.StatusQuotaExhausted)

		// ① 租约**已过期但还没被接管** ⇒ 归还**返回 nil**(能归还)。
		first, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("认领维护租约 id=%d: %v", idExpired, err)
		}
		if len(first) != 1 {
			t.Fatalf("维护认领数 = %d,想要 1", len(first))
		}
		clk.Advance(2 * time.Minute)
		if err := s.ReleaseMaintenance(ctx, first[0].Token); err != nil {
			t.Fatalf("过期但未被接管的租约归还错误 = %v,想要 nil(id=%d)", err, idExpired)
		}

		// ② 租约**已过期且已被接管** ⇒ 旧令牌归还 ⇒ ErrLeaseLost(ABA 防护)。
		second, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusQuotaExhausted}, 10, time.Minute)
		if err != nil {
			t.Fatalf("认领维护租约 id=%d: %v", idTaken, err)
		}
		if len(second) != 1 {
			t.Fatalf("维护认领数 = %d,想要 1", len(second))
		}
		clk.Advance(2 * time.Minute)
		// 另一个节点把同一个号接管了(令牌换了)。
		taken, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusQuotaExhausted}, 10, time.Minute)
		if err != nil {
			t.Fatalf("接管维护租约 id=%d: %v", idTaken, err)
		}
		if len(taken) != 1 {
			t.Fatalf("接管后的认领数 = %d,想要 1", len(taken))
		}
		if taken[0].Token == second[0].Token {
			t.Fatalf("接管后的令牌与原来相同(id=%d)", idTaken)
		}
		if err := s.ReleaseMaintenance(ctx, second[0].Token); !errors.Is(err, pool.ErrLeaseLost) {
			t.Fatalf("旧令牌归还的错误 = %v,想要 ErrLeaseLost(id=%d)", err, idTaken)
		}
	})

	t.Run("T53.14 落状态不核对过期", func(t *testing.T) {
		s, clk := open(t)
		id := insertAccount(t, s, "maint-guarded-expired", pool.StatusNeedRefresh)

		claims, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("认领维护租约 id=%d: %v", id, err)
		}
		// ⚠️ 认领数必须 == 1 —— 否则这条用例证明不了任何事。
		if len(claims) != 1 {
			t.Fatalf("维护认领数 = %d,想要 1", len(claims))
		}

		// ⚠️ **推注入的时钟,不是 sleep** —— 把实现自己的时钟推过租约的 TTL。
		clk.Advance(2 * time.Minute)

		// ⚠️ **过期但还没被接管** ⇒ 落状态**必须成功** ——
		//   SetStatusGuarded 只核对 lease_token,不核对租约是否过期(与 ReleaseMaintenance 同口径)。
		if err := s.SetStatusGuarded(ctx, id, pool.StatusFresh, time.Time{}, "续期完成", claims[0].Token); err != nil {
			t.Fatalf("过期但未被接管的租约落状态的错误 = %v,想要 nil(id=%d)", err, id)
		}

		// ⚠️ 不许只看返回值 —— 状态**真的**要落成 fresh。
		a, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Status != pool.StatusFresh {
			t.Fatalf("过期租约落状态后的状态 = %q,想要 %q(id=%d)", a.Status, pool.StatusFresh, id)
		}
		// ⚠️ **不许**在落状态之后再 ReleaseMaintenance ——
		//   SetStatusGuarded **消费**租约 ⇒ 再归还会拿到 ErrLeaseLost(那是 N-6 的语义,不是这条用例要钉的)。
	})

	t.Run("T53.15 按 id 认领维护租约", func(t *testing.T) {
		s, clk := open(t)
		// ⚠️ 三个号里**混一个 fresh** —— 维护认领**永远不碰 fresh**,
		//   哪怕它就在给定的 id 列表里。
		idA := insertAccount(t, s, "ids-a", pool.StatusNeedRefresh)
		idB := insertAccount(t, s, "ids-b", pool.StatusFresh)
		idC := insertAccount(t, s, "ids-c", pool.StatusNeedRefresh)

		claims, err := s.ClaimForMaintenanceIDs(ctx, []int64{idA, idB, idC}, time.Minute)
		if err != nil {
			t.Fatalf("按 id 认领维护租约: %v", err)
		}
		// ⚠️ **认领数 == 2** —— B 是 fresh ⇒ 永远不许被领。
		if len(claims) != 2 {
			t.Fatalf("按 id 认领数 = %d,想要 2(fresh 永远不许被领)", len(claims))
		}
		got := make(map[int64]bool, len(claims))
		for _, c := range claims {
			got[c.Account.ID] = true
		}
		if !got[idA] || !got[idC] {
			t.Fatalf("认领到的 id = %v,想要恰好 {%d, %d}", claimIDs(claims), idA, idC)
		}
		if got[idB] {
			t.Fatalf("fresh 的号被认领了(id=%d)", idB)
		}

		// ⚠️ **认领不改状态** —— 状态机只归 SetStatus / SetStatusGuarded 管。
		for _, id := range []int64{idA, idC} {
			a, err := s.GetAccount(ctx, id)
			if err != nil {
				t.Fatalf("取账号 id=%d: %v", id, err)
			}
			if a.Status != pool.StatusNeedRefresh {
				t.Fatalf("认领后状态变成了 %q,想要 %q(id=%d)", a.Status, pool.StatusNeedRefresh, id)
			}
		}

		// ⚠️ **到期时刻 == 实现自己的「现在」 + TTL** ——
		//   这条把 **TTL 的大小钉死**(用「两次认领的到期时刻之差」那种写法 ⇒ TTL 写错也测不出来)。
		want := clk.Now().Add(time.Minute).Truncate(time.Second)
		for _, c := range claims {
			if !c.ExpiresAt.Equal(want) {
				t.Fatalf("维护租约的到期时刻 = %v,想要 %v(实现自己的现在 + TTL)(id=%d)",
					c.ExpiresAt, want, c.Account.ID)
			}
		}

		// ⚠️ **同一个 id 再认领一次 ⇒ 领不到** —— 租约还在我们手上。
		again, err := s.ClaimForMaintenanceIDs(ctx, []int64{idA}, time.Minute)
		if err != nil {
			t.Fatalf("重复按 id 认领: %v", err)
		}
		if len(again) != 0 {
			t.Fatalf("重复认领数 = %d,想要 0(租约还没到期)", len(again))
		}

		// ⚠️ **推注入的时钟,不是 sleep** —— 把实现自己的时钟推过租约的 TTL。
		clk.Advance(2 * time.Minute)

		// ⚠️ 推过 TTL ⇒ 原租约过期 ⇒ **能再领到**(租约令牌换了人)。
		third, err := s.ClaimForMaintenanceIDs(ctx, []int64{idA}, time.Minute)
		if err != nil {
			t.Fatalf("推进时钟后按 id 认领: %v", err)
		}
		if len(third) != 1 {
			t.Fatalf("推进时钟后认领数 = %d,想要 1(租约已过期)", len(third))
		}
		if third[0].Account.ID != idA {
			t.Fatalf("推进时钟后认领到的 id = %d,想要 %d", third[0].Account.ID, idA)
		}
		for _, c := range claims {
			if c.Account.ID == idA && third[0].Token == c.Token {
				t.Fatalf("过期后重新认领拿到的令牌与原来相同(id=%d)", idA)
			}
		}

		// ⚠️ **收尾:一条认领 ⇒ 恰好一次收尾** ——
		//   第一轮里 idA 的那条租约**已被第三步的重新认领顶掉**(令牌换了人)
		//   ⇒ 归还会拿到 ErrLeaseLost(ABA 防护)⇒ 那不算失败,忽略;
		//   仍然持有的两条(idC 的、第三步重新认领到的 idA)必须归还干净。
		for _, c := range claims {
			if err := s.ReleaseMaintenance(ctx, c.Token); err != nil && !errors.Is(err, pool.ErrLeaseLost) {
				t.Fatalf("归还维护租约 id=%d: %v", c.Account.ID, err)
			}
		}
		if err := s.ReleaseMaintenance(ctx, third[0].Token); err != nil {
			t.Fatalf("归还重新认领到的维护租约 id=%d: %v", third[0].Account.ID, err)
		}
	})

	t.Run("T53.26 按 id 认领绝不领 in_use", func(t *testing.T) {
		s, clk := open(t)
		id := insertAccount(t, s, "ids-inuse", pool.StatusFresh)

		// ① 请求路径领走它 ⇒ 它变成 **in_use**,带一把**请求租约**(1 分钟到期)。
		req, err := s.AcquireLease(ctx, pool.AcquireRequest{Candidates: []int64{id}, TTL: time.Minute})
		if err != nil {
			t.Fatalf("请求路径领号 id=%d: %v", id, err)
		}
		if req.Account.ID != id {
			t.Fatalf("请求路径领到的 id = %d,想要 %d", req.Account.ID, id)
		}

		// ② **推注入的时钟,不是 sleep** —— 让租约过期,但**还没被回收**
		//    (回收是 ReclaimExpiredLeases 的活,这里没调它)。
		//
		// ⚠️ **这一步是本用例的关键** —— 「租约空着或已过期」那一半**成立**
		//   ⇒ 只挡 fresh 的旧守卫**会领到它** ⇒ 归还时清空租约两列
		//   ⇒ 号停在 in_use + lease_expires_at IS NULL
		//   ⇒ ReclaimExpiredLeases 要求 lease_expires_at IS NOT NULL
		//   ⇒ **永远收不回来** ⇒ **号永久退出池子**。
		clk.Advance(2 * time.Minute)

		// ③ 维护认领(按 id)⇒ **领不到**。
		claims, err := s.ClaimForMaintenanceIDs(ctx, []int64{id}, time.Minute)
		if err != nil {
			t.Fatalf("按 id 认领维护租约: %v", err)
		}
		if len(claims) != 0 {
			t.Fatalf("按 id 认领数 = %d,想要 0(in_use 的号永远不许被维护认领)", len(claims))
		}

		// ④ 状态**一个字都没变** —— 还是 in_use(没被回池,也没被换状态)。
		a, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Status != pool.StatusInUse {
			t.Fatalf("状态变成了 %q,想要 %q(id=%d)", a.Status, pool.StatusInUse, id)
		}

		// ⑤ **它的请求租约没被动过** —— 用「拿原令牌归还」来验。
		//    ⚠️ Account 不带租约列 ⇒ 唯一的公开抓手就是令牌:
		//       维护认领若覆盖了 lease_token ⇒ 这次归还拿到 ErrLeaseLost。
		if err := s.ReleaseLease(ctx, req.Token, pool.StatusFresh, time.Time{}); err != nil {
			t.Fatalf("归还请求租约 id=%d: %v(维护认领不许覆盖在途请求的租约)", id, err)
		}
	})
}
