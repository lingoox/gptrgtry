# P5-3 · Task 2 实现报告 —— 巡检 worker 改成「先认领、后动手」

- 卡片:`docs/orchestration/tasks/P5-3.md`(Task 2)
- 简报:`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-2-brief.md`(**唯一需求来源**)
- 方案:`docs/superpowers/plans/2026-12-04-p5-3-cross-node-account-pool.md`(§3.1 / §3.2 / §3.3 / §五 / §六 / §八 Task 2 / §十 第七轮)
- 分支:`worktree-feature+p2-imgapi-fingerprint-templates`(worktree 隔离分支,无远端)
- 状态:**DONE_WITH_CONCERNS**
- 日期:2026-12-04
- 实现提交:`aac7f2f` · 报告提交:见文末「提交清单」

---

## 0. 一句话总结

给 `pool.Store` 加了第四个原语 **`ClaimForMaintenanceIDs`**(按**具体的 id** 认领维护租约),
把 `RefreshWorker` 与 `ExpiryScanner` 两个巡检 worker 改成「**先认领、后动手、恰好一次收尾**」:
认领用带 TTL 的维护租约(续期 1200 秒 / 到期扫描 120 秒),
落状态一律走 `SetStatusGuarded`(带租约守卫),
`ErrLeaseLost` 归入 `Skipped` 而不算 `Failed`。
新增用例 **T53.15**(共享契约套件)与 **T53.16~T53.19**(worker),
并用 **P53-M14~P53-M18** 五条变异在**仓库外的干净拷贝**上自证「每条断言都有牙」。

**`internal/pool/quota.go` 一个字都没改**(理由见 §5)。

---

## 1. 交付物:改了哪些文件

| 文件 | 动作 | 改了什么 |
|---|---|---|
| `internal/pool/store.go` | 改 | `Store` 接口里 `ClaimForMaintenance` **之后**加第四个原语 `ClaimForMaintenanceIDs`(+19 行,**只有注释与签名**) |
| `internal/pool/sqlite/sqlite.go` | 改 | `ClaimForMaintenanceIDs` / `claimForMaintenanceIDs` / `claimMaintenanceByID` 三个函数(+74 行) |
| `internal/pool/pooltest/suite.go` | 改 | `runMaintenanceCases` 里 **T53.15**(+91 行;**已有 14 条用例一字未改**) |
| `internal/pool/refresh.go` | 改 | 新增常量 `RefreshMaintenanceTTL`;`RefreshWorker` 整体改成「先认领、后动手、恰好一次收尾」 |
| `internal/pool/expiry.go` | 改 | 新增常量 `ExpiryMaintenanceTTL`;`ExpiryScanner` 改成「按 id 认领 + 带守卫落状态」 |
| `internal/pool/maintenance_test.go` | **新建** | 两个夹具(`newAdvanceableStore` / `stealStore`)+ **T53.16 / T53.17 / T53.18 / T53.19**(+348 行) |
| `docs/orchestration/reports/P5-3-task2-report.md` | **新建** | 本报告 |

⚠️ **改动边界自检**(实测输出):

```
$ git diff --name-only HEAD~1 HEAD
internal/pool/expiry.go
internal/pool/maintenance_test.go
internal/pool/pooltest/suite.go
internal/pool/refresh.go
internal/pool/sqlite/sqlite.go
internal/pool/store.go
```

⇒ 只有简报 §2 清单里的文件。**既有的 `refresh_test.go` / `expiry_test.go` / `quota_test.go` /
`sqlite/sqlite_test.go` / `sqlite/schema.sql` / `internal/pool/quota.go` 一个字节都没动。**

### 1.1 `internal/pool/store.go` —— 第四个原语

**改前**(接口里 `ClaimForMaintenance` 之后直接是 `ReleaseMaintenance`):

```go
	ClaimForMaintenance(ctx context.Context, statuses []Status, limit int, ttl time.Duration) ([]Lease, error)
	// ReleaseMaintenance 归还维护租约:清掉租约两列,**不改 status**。
```

**改后**(中间插进第四个原语;**接口注释就是 Task 3 的 Postgres 实现要照抄的规格**):

```go
	ClaimForMaintenance(ctx context.Context, statuses []Status, limit int, ttl time.Duration) ([]Lease, error)
	// ClaimForMaintenanceIDs 原子地「认领」**指定的几个**账号,给它们盖上维护租约。
	//
	// ⚠️ **为什么需要它** —— ClaimForMaintenance 按**状态**挑候选;
	//   而到期扫描器(ExpiryScanner)的候选来自 ListExpired
	//   (「状态自带到期时间**且已经到期**」)⇒ 它要认领的是**具体的几个 id**,不是一个状态集合。
	//   ⇒ 若硬用「按状态认领」,会领到**同状态但还没到期**的号
	//   ⇒ 而候选按 id 升序取前 N 个 ⇒ **没到期的那批号一直占着名额**
	//   ⇒ **真到期的号永远轮不到**(饥饿)⇒ 到期的号一直下架。
	//
	// ⚠️ **守卫与 ClaimForMaintenance 同一套** ——
	//   「租约空着或已过期」⇒ 不抢别人已经认领走的号;
	//   「**永不碰 fresh**」⇒ 与 ClaimForMaintenance 同一个口径
	//   (请求路径只领 fresh 的号 ⇒ 两者共用同一对租约列 ⇒ 撞上就是两个 worker 同时动一个号)。
	// ⚠️ **认领不改变 status** —— 状态机只归 SetStatus / SetStatusGuarded 管。
	// ⚠️ **领不到的(id 不存在 / 已被别人认领 / 已经是 fresh)不返回、不报错** ——
	//   候选集是调用方在事务外读的,随时可能过时 ⇒ 过时是**正常**的。
	// ⚠️ **没有 limit 参数** —— ids 本身就是上界(调用方给的候选就是有界的)。
	// ⚠️ **事务内可调用** —— 与其它原语同一个口径:事务里调用时复用外层事务。
	ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]Lease, error)
	// ReleaseMaintenance 归还维护租约:清掉租约两列,**不改 status**。
```

### 1.2 `internal/pool/sqlite/sqlite.go` —— SQLite 实现

**新增三个函数**(位置:`claimForMaintenance` 之后、`withoutFresh` 之前):

- `ClaimForMaintenanceIDs(ctx, ids, ttl) ([]pool.Lease, error)`
  —— **顶层入口**:`inTx` 时复用外层事务,否则自己开一个事务跑 `claimForMaintenanceIDs`;
- `claimForMaintenanceIDs(ctx, ids, ttl, q)` —— **真正干活的版本**:逐个 id 跑一条带守卫的 UPDATE,
  影响 1 行才算领到;领不到的(id 不存在 / 已被别人认领 / 已经是 fresh)**跳过、不报错**;
  `ttl <= 0` ⇒ `pool.DefaultLeaseTTL`;到期时刻 = `nowSec() + ttl`(截断到秒);
- `claimMaintenanceByID(ctx, q, id, token, expires, now) (bool, error)` —— **那条守卫 UPDATE**:

```go
func claimMaintenanceByID(ctx context.Context, q querier, id int64, token string, expires, now time.Time) (bool, error) {
	query := `UPDATE accounts SET lease_token = ?, lease_expires_at = ?, updated_at = ?
WHERE id = ? AND status <> ? AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh), toDBTime(now))
	if err != nil {
		return false, fmt.Errorf("按 id 认领维护账号 id=%d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("看按 id 认领影响行数: %w", err)
	}
	return n == 1, nil
}
```

⚠️ 守卫三段:**`id` 对得上** + **`status <> fresh`**(维护认领永不碰 fresh)+ **「租约空着或已过期」**(`<=` 与 `ReclaimExpiredLeases` 同口径);
**只更新租约两列,不动 status**。
⚠️ 既有的 `claimForMaintenance` / `withoutFresh` / `maintenanceCandidateIDs` / `claimMaintenance` **一字未改**。

### 1.3 `internal/pool/refresh.go` —— `RefreshWorker` 改造

**新增常量**(值写死,与简报一致):

```go
	// RefreshMaintenanceTTL 是续期 worker 的**维护租约**时长。
	//
	// ⚠️ **1200 秒 = 上游 HTTP 超时(600 秒)× 2** ——
	//   上游超时见 internal/httpclient/bogdanfinn/tls_client.go 的 WithTimeoutSeconds(600);
	//   而 internal/auth.Refresh **不接 ctx** ⇒ 调用方**无法取消**它
	//   ⇒ 租约必须比**最坏调用**长 ⇒ 宁可慢，不可判死。
	// ⚠️ **为什么不能更短** —— 续期会**轮换 refresh_token**:
	//   租约一过期,第二个 worker 就能认领同一个号 ⇒ 两个 worker 同时续期
	//   ⇒ 后到的那个必然 invalid_grant ⇒ **把好号判死** ⇒ 不可逆。
	// ⚠️ **代价** —— worker 崩了 ⇒ 该号在 need_refresh 里**最多滞留 20 分钟** ⇒ **故意的取舍**。
	RefreshMaintenanceTTL = 1200 * time.Second
```

**`Sweep` 改前**:

```go
	accs, err := w.store.ListByStatus(ctx, []Status{StatusNeedRefresh}, w.limit)
	if err != nil {
		return rep, err
	}
	rep.Candidates = len(accs)
	for _, acc := range accs {
		...
		outcome, err := w.refreshOne(ctx, acc)
```

**`Sweep` 改后**:

```go
	claims, err := w.store.ClaimForMaintenance(ctx, []Status{StatusNeedRefresh}, w.limit, RefreshMaintenanceTTL)
	if err != nil {
		return rep, err
	}
	// ⚠️ **Candidates = 真正认领到的条数** —— 候选被别的节点抢走的那些不在里面。
	rep.Candidates = len(claims)
	for _, claim := range claims {
		...
		outcome, err := w.refreshOne(ctx, claim)
```

**`refreshOne` 改后**(签名从 `acc Account` 变成 `claim Lease`;**网络调用仍在事务外**):

```go
func (w *RefreshWorker) refreshOne(ctx context.Context, claim Lease) (refreshOutcome, error) {
	acc := claim.Account
	// ⚠️ **不是 need_refresh 的号一律不续** ……
	// ⚠️ **跳过 ⇒ 归还租约** —— 一次认领 ⇒ **恰好一次**收尾。
	if acc.Status != StatusNeedRefresh {
		w.releaseClaim(ctx, claim)
		return refreshOutcome{skipped: true}, nil
	}
	if acc.RefreshToken == "" {
		return w.markDead(ctx, claim, "no_refresh_token")
	}
	outcome, err := w.refresher.RefreshTokens(ctx, acc)   // ⚠️ 事务外
	if err != nil {
		w.releaseClaim(ctx, claim)                          // 系统级失败 ⇒ 归还
		return refreshOutcome{}, err
	}
	if outcome.Dead {
		return w.markDead(ctx, claim, outcome.Reason)
	}
	if outcome.AccessToken == "" || outcome.RefreshToken == "" {
		w.releaseClaim(ctx, claim)                          // 空 token ⇒ 归还
		return refreshOutcome{}, errors.New("续期结果里没有新 token")
	}
	return w.applyTokens(ctx, claim, outcome)
}
```

**`applyTokens` 改后**(落状态带租约守卫;**令牌对不上 ⇒ 整个事务回滚 ⇒ 新 token 也不落库**):

```go
		if err := tx.SetTokens(ctx, claim.Account.ID, outcome.AccessToken, outcome.RefreshToken); err != nil {
			return err
		}
		tr, err := cur.Step(TriggerRefreshSucceeded, Params{Now: w.now()})
		if err != nil {
			return err
		}
		if err := tx.SetStatusGuarded(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason, claim.Token); err != nil {
			return err
		}
```
```go
	if err != nil {
		// ⚠️ **租约已经不是我们的了** ⇒ 什么都不做(**不许**再归还 —— 归还会打到别人的租约上)
		//   ⇒ 归入 Skipped(并发的正常现象,不是失败)。
		if errors.Is(err, ErrLeaseLost) {
			return refreshOutcome{skipped: true}, nil
		}
		// ⚠️ **系统级失败** ⇒ 归还租约(恰好一次收尾),状态与凭据都不动。
		w.releaseClaim(ctx, claim)
		return refreshOutcome{}, err
	}
```

**`markDead` 改后**(判死**必须**核对维护租约):

```go
		if err := tx.SetStatusGuarded(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason, claim.Token); err != nil {
			return err
		}
		res.dead = true
```
⇒ 令牌对不上 ⇒ `ErrLeaseLost` ⇒ **不许打死别人的号**,归入 `Skipped`。

**`RefreshOne` 改后**(对外语义**不变**:返回「这个号现在是不是 fresh」;内部走同一套「认领 → 落状态 → 收尾」,
**不复制第二份逻辑**):

```go
	// ⚠️ 先读一次 —— 账号不存在时**要报错**(不是静默跳过)。
	if _, err := w.store.GetAccount(ctx, id); err != nil {
		return false, err
	}
	claims, err := w.store.ClaimForMaintenanceIDs(ctx, []int64{id}, RefreshMaintenanceTTL)
	if err != nil {
		return false, err
	}
	if len(claims) == 0 {
		// ⚠️ **认领不到** —— 号是 fresh(维护认领永不碰它)、
		//   或者已经被别的节点认领走了 ⇒ 什么都不做,只按它现在的状态算返回值。
		cur, err := w.store.GetAccount(ctx, id)
		if err != nil {
			return false, err
		}
		return cur.Status == StatusFresh, nil
	}
	if _, err := w.refreshOne(ctx, claims[0]); err != nil {
		return false, err
	}
	cur, err := w.store.GetAccount(ctx, id)
	...
	return cur.Status == StatusFresh, nil
```

**新增 `releaseClaim`**(恰好一次收尾里「归还」的那一支):

```go
func (w *RefreshWorker) releaseClaim(ctx context.Context, claim Lease) {
	_ = w.store.ReleaseMaintenance(ctx, claim.Token)
}
```

### 1.4 `internal/pool/expiry.go` —— `ExpiryScanner` 改造

**新增常量**:

```go
	// ExpiryMaintenanceTTL 是到期扫描器的**维护租约**时长。
	//
	// ⚠️ **120 秒 = 扫描周期(60 秒)× 2** ——
	//   到期扫描**只做本地读写**,没有上游调用 ⇒ 可以短;
	//   但**不许比扫描周期短**:认领到落状态之间至少跨过一次扫描周期
	//   ⇒ TTL < 周期 ⇒ 租约在手里就过期了 ⇒ **守卫失效**。
	ExpiryMaintenanceTTL = 120 * time.Second
```

**`Sweep` 改前**:

```go
	rep.Candidates = len(accs)
	for _, acc := range accs {
		...
		ok, err := s.recover(ctx, acc.ID, now)
```

**`Sweep` 改后**:

```go
	ids := make([]int64, 0, len(accs))
	for _, acc := range accs {
		ids = append(ids, acc.ID)
	}
	claims, err := s.store.ClaimForMaintenanceIDs(ctx, ids, ExpiryMaintenanceTTL)
	if err != nil {
		return rep, err
	}
	// ⚠️ **Candidates = 真正认领到的条数** —— 候选被别的节点抢走的那些不在里面。
	rep.Candidates = len(claims)
	for _, claim := range claims {
		...
		ok, err := s.recover(ctx, claim, now)
```

**`recover` 改后**(到期回池**带租约守卫**落状态):

```go
		// ⚠️ **带租约守卫** ⇒ 租约被别的节点抢走时,这一步影响 0 行
		//    ⇒ ErrLeaseLost ⇒ 事务回滚 ⇒ **状态一个字都没变**(号不会被放回池子)。
		if err := tx.SetStatusGuarded(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason, claim.Token); err != nil {
			return err
		}
		recovered = true
```
```go
	if err != nil {
		// ⚠️ **租约已经不是我们的了** ⇒ 什么都不做(**不许**再归还)⇒ 算「跳过」。
		if errors.Is(err, ErrLeaseLost) {
			return false, nil
		}
		// ⚠️ **系统级失败** ⇒ 归还租约(恰好一次收尾),状态不动。
		s.releaseClaim(ctx, claim)
		return false, err
	}
	if !recovered {
		s.releaseClaim(ctx, claim)   // 跳过 ⇒ 归还
	}
```

### 1.5 报告字段的语义变化(⚠️ 特意写在这里)

`RefreshSweepReport.Candidates` 与 `ExpirySweepReport.Candidates`
现在 = **真正认领到的条数**(`rep.Candidates = len(claims)`),不再是「候选列表的长度」。
⚠️ **既有的断言 `rep.Candidates` 的用例仍然是绿的**(见 §3 的真实输出)⇒ 这同时证明「认领真的发生了」。

---

## 2. 新用例的代码

### 2.1 T53.15 —— 契约 · 按 id 认领维护租约(`internal/pool/pooltest/suite.go`)

⚠️ 放在**共享契约套件**里(Task 3 的 Postgres 实现也要跑它);
只用 `pool.Store` 的公开方法 + 注入的 `clk`,**没有 SQLite 专属的 SQL**。

```go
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
```

### 2.2 两个测试夹具(`internal/pool/maintenance_test.go`)

⚠️ 现有的 `newQuotaStore` / `newExpiryStore` 用的是**固定**时钟 ⇒ **一个字都没改** ⇒ 另造两个。
⚠️ **复用**(`package pool_test` 内直接可见,**不重复造一份**):
`insertAccount`(quota_test.go)、`fakeRefresher`(refresh_test.go)——
与 refresh_test.go 的注释同一口径:「两份夹具迟早漂」。

```go
// newAdvanceableStore 开一个**时钟可推进**的库,返回 (store, now, advance)。
//
// ⚠️ **为什么要有它** —— 现有夹具(newQuotaStore / newExpiryStore)的时钟是**固定**的
// ⇒ 「租约过期了」这类场景造不出来 ⇒ 只能靠**推注入的时钟**。
//
// ⚠️ **存储层与 worker 必须共用同一个「现在」** ⇒ 推一次两边一起动
// (now 同时喂给 sqlite.WithClock 与 worker 的 Options.Now)。
func newAdvanceableStore(t *testing.T, base time.Time) (*sqlite.Store, func() time.Time, func(time.Duration)) {
	t.Helper()
	dsn := "file:" + filepath.Join(t.TempDir(), "t.db") +
		"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_txlock=immediate"
	var mu sync.Mutex
	cur := base
	now := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return cur
	}
	advance := func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		cur = cur.Add(d)
	}
	st, err := sqlite.Open(dsn, sqlite.WithClock(now))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st, now, advance
}

// stealStore 是「认领之后立刻把租约抢走」的假存储层。
//
// ⚠️ 它**内嵌** pool.Store(未覆写的方法全部转给真库),
// 只覆写 ClaimForMaintenance / ClaimForMaintenanceIDs(认领成功之后立刻抢走租约)
// 与 WithTx(把假 Store 传进事务回调)。
//
// ⚠️ **WithTx 必须覆写** —— worker 在事务里调的是**事务绑定的那份 Store**,
// 不覆写的话事务里拿到的还是真库 ⇒ 抢走租约的动作发生在事务外 ⇒ **守卫测不到**。
type stealStore struct {
	pool.Store
	// steal 在认领成功之后被调用;ids 是刚认领到的那些账号 id。
	steal func(ctx context.Context, ids []int64)
}

func (s *stealStore) ClaimForMaintenance(ctx context.Context, statuses []pool.Status, limit int, ttl time.Duration) ([]pool.Lease, error) {
	leases, err := s.Store.ClaimForMaintenance(ctx, statuses, limit, ttl)
	if err != nil {
		return nil, err
	}
	if s.steal != nil {
		s.steal(ctx, leaseIDs(leases))
	}
	return leases, nil
}

func (s *stealStore) ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]pool.Lease, error) {
	leases, err := s.Store.ClaimForMaintenanceIDs(ctx, ids, ttl)
	if err != nil {
		return nil, err
	}
	if s.steal != nil {
		s.steal(ctx, leaseIDs(leases))
	}
	return leases, nil
}

func (s *stealStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return s.Store.WithTx(ctx, func(tx pool.Store) error {
		return fn(&stealStore{Store: tx, steal: s.steal})
	})
}
```

⚠️ **抢走租约的唯一允许做法**(不许直接改库):**把注入的时钟推过 TTL** ⇒ 原租约过期
⇒ 再用 `ClaimForMaintenanceIDs(ctx, ids, ttl)` 认领一次 ⇒ **租约令牌换了人**。
TTL 用导出的常量(`pool.RefreshMaintenanceTTL` / `pool.ExpiryMaintenanceTTL`)。

### 2.3 T53.16 —— worker · 续期先认领后动手

```go
func TestRefreshWorkerClaimsBeforeRefreshing(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:        "t5316@example.invalid",
		Status:       pool.StatusNeedRefresh,
		AccessToken:  "old-access-token",
		RefreshToken: "old-refresh-token",
	})

	// ⚠️ **先**用维护认领把它领走 —— 模拟「另一个节点已经认领了它」。
	claims, err := st.ClaimForMaintenance(context.Background(), []pool.Status{pool.StatusNeedRefresh}, 10, pool.RefreshMaintenanceTTL)
	if err != nil {
		t.Fatalf("认领维护租约: %v", err)
	}
	if len(claims) != 1 {
		t.Fatalf("另一个节点的认领数 = %d,想要 1", len(claims))
	}

	f := &fakeRefresher{}
	w := pool.NewRefreshWorker(st, f, pool.RefreshWorkerOptions{Now: now})
	rep, err := w.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	// ⚠️ **这是本用例的牙** —— 认领不到 ⇒ 续期器一次都不许被调。
	if f.calls != 0 {
		t.Errorf("续期器被调用了 %d 次,想要 0(认领不到就不许续期 —— 续期会轮换 refresh_token)", f.calls)
	}
	// ⚠️ 状态与凭据一个字节都不许变。
	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusNeedRefresh {
		t.Errorf("status=%q,想要 %q(认领不到就不许动它)", acc.Status, pool.StatusNeedRefresh)
	}
	if acc.AccessToken != "old-access-token" || acc.RefreshToken != "old-refresh-token" {
		t.Errorf("token 被换了:access=%q refresh=%q", acc.AccessToken, acc.RefreshToken)
	}
	// ⚠️ **报告里的 Candidates 现在 = 真正认领到的条数** ⇒ 我们一个号都没认领到。
	if rep.Candidates != 0 {
		t.Errorf("Candidates=%d,想要 0(我们一个号都没认领到)", rep.Candidates)
	}
	if rep.Refreshed != 0 || rep.Dead != 0 || rep.Failed != 0 {
		t.Errorf("报告不对: Refreshed=%d Dead=%d Failed=%d,想要 0 0 0", rep.Refreshed, rep.Dead, rep.Failed)
	}
}
```

### 2.4 T53.17 —— worker · 判死要核对租约

```go
	ss := &stealStore{
		Store: st,
		steal: func(ctx context.Context, ids []int64) {
			// ⚠️ **抢走租约的唯一允许做法** —— 把注入的时钟推过 TTL ⇒ 原租约过期
			// ⇒ 再认领一次 ⇒ 租约令牌换了人(不许直接改库)。
			advance(2 * pool.RefreshMaintenanceTTL)
			taken, err := st.ClaimForMaintenanceIDs(ctx, ids, pool.RefreshMaintenanceTTL)
			if err != nil {
				t.Errorf("抢走维护租约: %v", err)
				return
			}
			if len(taken) != len(ids) {
				t.Errorf("抢走维护租约的条数 = %d,想要 %d", len(taken), len(ids))
			}
		},
	}

	f := &fakeRefresher{refresh: func(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
		return pool.RefreshOutcome{Dead: true, Reason: "refresh_token_invalidated"}, nil
	}}
	w := pool.NewRefreshWorker(ss, f, pool.RefreshWorkerOptions{Now: now})
	rep, err := w.Sweep(context.Background())
	...
	// ⚠️ 抢走发生在**认领之后** ⇒ 续期器**会被调用 1 次**(这是对的)。
	if f.calls != 1 {
		t.Errorf("续期器被调用了 %d 次,想要 1(抢走租约发生在认领之后)", f.calls)
	}

	// ⚠️ **这是本用例的牙** —— 租约已经不是我们的了 ⇒ **不许判死**。
	acc, err := st.GetAccount(context.Background(), id)
	...
	if acc.Status != pool.StatusNeedRefresh {
		t.Errorf("status=%q,想要 %q(租约被抢走了就不许判死)", acc.Status, pool.StatusNeedRefresh)
	}
	// ⚠️ **新 token 不许落库** —— 判死这条路不换 token,但整条路都得核对租约。
	if acc.RefreshToken != "old-refresh-token" {
		t.Errorf("refresh_token=%q,想要 %q", acc.RefreshToken, "old-refresh-token")
	}
	if acc.AccessToken != "old-access-token" {
		t.Errorf("access_token=%q,想要 %q", acc.AccessToken, "old-access-token")
	}

	// ⚠️ **ErrLeaseLost 不算失败** —— 归入 Skipped。
	if rep.Dead != 0 {
		t.Errorf("Dead=%d,想要 0(不许判死别人的号)", rep.Dead)
	}
	if rep.Failed != 0 {
		t.Errorf("Failed=%d,想要 0(租约被抢走是正常的并发现象,不是失败)", rep.Failed)
	}
	if rep.Skipped != 1 {
		t.Errorf("Skipped=%d,想要 1(租约被抢走 ⇒ 跳过)", rep.Skipped)
	}
```

### 2.5 T53.18 —— worker · 到期扫描按 id 认领

```go
func TestExpiryScannerClaimsOnlyExpiredIDs(t *testing.T) {
	st, now, _ := newAdvanceableStore(t, maintBaseTime)
	notYet := insertAccount(t, st, pool.Account{
		Email:       "t5318-notyet@example.invalid",
		Status:      pool.StatusCooldown,
		StatusUntil: maintBaseTime.Add(time.Hour),
	})
	expired := insertAccount(t, st, pool.Account{
		Email:       "t5318-expired@example.invalid",
		Status:      pool.StatusCooldown,
		StatusUntil: maintBaseTime.Add(-time.Minute),
	})
	// ⚠️ **插入顺序很重要** —— 按 id 升序的认领会先领到 notYet ⇒ 饥饿才能被观察到。
	if notYet >= expired {
		t.Fatalf("id 顺序不对:notYet=%d,expired=%d(必须 notYet 更小)", notYet, expired)
	}

	sc := pool.NewExpiryScanner(st, pool.ExpiryScannerOptions{Now: now, Limit: 1})
	rep, err := sc.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	// ⚠️ **这是本用例的牙** —— 真到期的那个号必须被回池。
	acc, err := st.GetAccount(context.Background(), expired)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusFresh {
		t.Errorf("到期的号 status=%q,想要 %q(按 id 认领 ⇒ 它必须被回池)", acc.Status, pool.StatusFresh)
	}
	// ⚠️ 没到期的那一个**不许动**。
	acc, err = st.GetAccount(context.Background(), notYet)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusCooldown {
		t.Errorf("没到期的号 status=%q,想要 %q(没到期就不许动)", acc.Status, pool.StatusCooldown)
	}

	if rep.Recovered != 1 {
		t.Errorf("Recovered=%d,想要 1", rep.Recovered)
	}
	if rep.Candidates != 1 {
		t.Errorf("Candidates=%d,想要 1(真正认领到的条数)", rep.Candidates)
	}
}
```

### 2.6 T53.19 —— worker · 到期回池用带守卫落状态

```go
func TestExpiryScannerRecoverUsesGuardedStatus(t *testing.T) {
	st, now, advance := newAdvanceableStore(t, maintBaseTime)
	id := insertAccount(t, st, pool.Account{
		Email:       "t5319@example.invalid",
		Status:      pool.StatusCooldown,
		StatusUntil: maintBaseTime.Add(-time.Minute),
	})

	ss := &stealStore{
		Store: st,
		steal: func(ctx context.Context, ids []int64) {
			advance(2 * pool.ExpiryMaintenanceTTL)
			taken, err := st.ClaimForMaintenanceIDs(ctx, ids, pool.ExpiryMaintenanceTTL)
			if err != nil {
				t.Errorf("抢走维护租约: %v", err)
				return
			}
			if len(taken) != len(ids) {
				t.Errorf("抢走维护租约的条数 = %d,想要 %d", len(taken), len(ids))
			}
		},
	}

	sc := pool.NewExpiryScanner(ss, pool.ExpiryScannerOptions{Now: now})
	rep, err := sc.Sweep(context.Background())
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}

	// ⚠️ **这是本用例的牙** —— 租约被抢走 ⇒ 不许回池。
	acc, err := st.GetAccount(context.Background(), id)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	if acc.Status != pool.StatusCooldown {
		t.Errorf("status=%q,想要 %q(租约被抢走了就不许回池 —— 回池 = 号可被领用)", acc.Status, pool.StatusCooldown)
	}
	if rep.Recovered != 0 {
		t.Errorf("Recovered=%d,想要 0", rep.Recovered)
	}
}
```

---

## 3. 验收命令的真实输出

⚠️ 全程 `unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID`
(测试绝不许继承 `OPENAI_*` 环境变量,否则 `go test` 会真的去 `auth.openai.com` 换 token)。

### 3.1 `go build ./...` / `go vet ./...`

```
$ go build ./...
(no output = OK)
$ go vet ./...
(no output = OK)
```

### 3.2 `go test ./internal/pool/... -count=1`

```
ok  	gptrgtry/internal/pool	5.288s
ok  	gptrgtry/internal/pool/authrefresh	0.126s
ok  	gptrgtry/internal/pool/errmap	0.508s
ok  	gptrgtry/internal/pool/imgquota	0.138s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.573s
```

### 3.3 `go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v`(十五条子用例逐条 PASS)

```
=== RUN   TestStoreSuite
=== RUN   TestStoreSuite/T53.1_基本_CRUD
=== RUN   TestStoreSuite/T53.2_状态与计数
=== RUN   TestStoreSuite/T53.3_原子领号
=== RUN   TestStoreSuite/T53.4_租约归还与续租
=== RUN   TestStoreSuite/T53.5_到期回收(维护租约不许被误伤)
=== RUN   TestStoreSuite/T53.6_维护认领
=== RUN   TestStoreSuite/T53.7_维护认领互斥
=== RUN   TestStoreSuite/T53.8_维护归还
=== RUN   TestStoreSuite/T53.9_维护租约可过期
=== RUN   TestStoreSuite/T53.10_事务内可调用
=== RUN   TestStoreSuite/T53.11_维护不碰_fresh
=== RUN   TestStoreSuite/T53.12_落状态带租约守卫
=== RUN   TestStoreSuite/T53.13_归还不核对过期
=== RUN   TestStoreSuite/T53.14_落状态不核对过期
=== RUN   TestStoreSuite/T53.15_按_id_认领维护租约
--- PASS: TestStoreSuite (1.23s)
    --- PASS: TestStoreSuite/T53.1_基本_CRUD (0.10s)
    --- PASS: TestStoreSuite/T53.2_状态与计数 (0.10s)
    --- PASS: TestStoreSuite/T53.3_原子领号 (0.07s)
    --- PASS: TestStoreSuite/T53.4_租约归还与续租 (0.07s)
    --- PASS: TestStoreSuite/T53.5_到期回收(维护租约不许被误伤) (0.07s)
    --- PASS: TestStoreSuite/T53.6_维护认领 (0.07s)
    --- PASS: TestStoreSuite/T53.7_维护认领互斥 (0.08s)
    --- PASS: TestStoreSuite/T53.8_维护归还 (0.08s)
    --- PASS: TestStoreSuite/T53.9_维护租约可过期 (0.08s)
    --- PASS: TestStoreSuite/T53.10_事务内可调用 (0.10s)
    --- PASS: TestStoreSuite/T53.11_维护不碰_fresh (0.08s)
    --- PASS: TestStoreSuite/T53.12_落状态带租约守卫 (0.08s)
    --- PASS: TestStoreSuite/T53.13_归还不核对过期 (0.09s)
    --- PASS: TestStoreSuite/T53.14_落状态不核对过期 (0.08s)
    --- PASS: TestStoreSuite/T53.15_按_id_认领维护租约 (0.09s)
PASS
ok  	gptrgtry/internal/pool/sqlite	2.513s
```

### 3.4 `go test ./internal/pool/ -run 'TestRefreshWorker|TestExpiryScanner|TestClaimForMaintenanceIDs' -count=1 -v`

```
--- PASS: TestExpiryScannerRecoversQuotaExhaustedAccount (0.07s)
--- PASS: TestExpiryScannerRecoversCooldownAndSuspect (0.09s)
--- PASS: TestExpiryScannerClearsStatusUntil (0.09s)
--- PASS: TestExpiryScannerKeepsForbiddenCount (0.08s)
--- PASS: TestExpiryScannerDoesNotReleaseBeforeResetInstant (0.08s)
--- PASS: TestExpiryScannerRecoversAtMostLimitPerRound (0.07s)
--- PASS: TestExpiryScannerIsolatesFailures (0.09s)
--- PASS: TestExpiryScannerRunSweepsImmediatelyAndStopsOnContext (0.08s)
--- PASS: TestExpiryScannerEndToEndQuotaLifecycle (0.09s)
--- PASS: TestExpiryScannerIgnoresImageResetAt (0.07s)
--- PASS: TestExpiryScannerIsIdempotent (0.09s)
--- PASS: TestRefreshWorkerClaimsBeforeRefreshing (0.07s)
--- PASS: TestRefreshWorkerMarkDeadChecksMaintenanceLease (0.08s)
--- PASS: TestExpiryScannerClaimsOnlyExpiredIDs (0.08s)
--- PASS: TestExpiryScannerRecoverUsesGuardedStatus (0.08s)
--- PASS: TestRefreshWorkerRefreshesNeedRefreshAccount (0.07s)
--- PASS: TestRefreshWorkerMarksDeadOnDeadOutcome (0.08s)
--- PASS: TestRefreshWorkerKeepsStatusOnTransientFailure (0.08s)
--- PASS: TestRefreshWorkerOnlyTouchesNeedRefreshAccounts (0.08s)
--- PASS: TestRefreshWorkerSkipsWhenStatusChanged (0.08s)
--- PASS: TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh (0.08s)
--- PASS: TestRefreshWorkerRotatesRefreshToken (0.09s)
--- PASS: TestRefreshWorkerOneFailureDoesNotStopSweep (0.09s)
--- PASS: TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext (0.08s)
--- PASS: TestRefreshWorkerMarksDeadWhenNoRefreshToken (0.09s)
--- PASS: TestRefreshWorkerRefreshesOutsideTransaction (0.08s)
--- PASS: TestRefreshWorkerRefreshOne (0.07s)
--- PASS: TestRefreshWorkerEndToEndAfterUnauthorized (0.08s)
--- PASS: TestRefreshWorkerRejectsEmptyRefreshToken (0.08s)
--- PASS: TestRefreshWorkerRejectsEmptyAccessToken (0.08s)
--- PASS: TestRefreshWorkerRefreshOneReportsCurrentFreshness (0.09s)
PASS
ok  	gptrgtry/internal/pool	2.767s
```

### 3.5 全仓(`go test ./... -count=1`)

```
(全部 ok;只有三个包是「[no test files]」:internal/httpclient/bogdanfinn、
 internal/mailbox/mailclient、internal/pool/pooltest)
```

### 3.6 gofmt(索引版)

```
internal/pool/store.go: 0
internal/pool/sqlite/sqlite.go: 0
internal/pool/refresh.go: 0
internal/pool/expiry.go: 0
internal/pool/pooltest/suite.go: 0
internal/pool/maintenance_test.go: 0
```

(`git show :<file> | gofmt -d` 的行数 ⇒ 全是 0 = 干净。)

---

## 4. 变异自证的证据(P53-M14 ~ P53-M18)

### 4.0 做法与纪律(逐条自查)

| 纪律 | 落实 |
|---|---|
| ①变异必须**编译得过**(编译失败 / panic = 假红) | 五条变异每条都先 `go build ./...` ⇒ **BUILD-OK** 才跑测试 |
| ②锚点必须**字面且唯一**(命中数 ≠ 1 ⇒ 立刻中止) | 每条变异都用脚本先数命中数(`anchor_hits = N`),**N ≠ 1 立刻中止**;实测五条全是 `anchor_hits = 1` |
| ③还原必须**逐字节**(用 pristine 副本 + 核对 sha1;**不许** `git checkout --` / `git restore`) | 每条变异前先 `cp` 出 pristine 副本;还原后 `sha1sum` 与 pristine 的 sha1 **逐条相同**(见下) |
| ④变异与探针在**仓库外的干净拷贝**上做 | `git archive HEAD`(HEAD = 实现提交 `aac7f2f`)解到 `%TEMP%\p53mut`;**仓库里的 `internal/**` 一个字节都没被改**(变异期间 `git status` 始终干净) |
| ⑤临时目录用完即删 | 跑完 `rm -rf` 掉了 `%TEMP%\p53mut` 与 `%TEMP%\p53pristine` |
| ⑥临时改动不进任何提交 | 变异全部发生在仓库外;本仓库的两个提交只含 §1 清单里的文件 |

**基线(pristine 拷贝,未变异)**:`go build ./...` 通过,`go test ./internal/pool/... -count=1` 全绿
(`ok gptrgtry/internal/pool 8.530s` / `ok gptrgtry/internal/pool/sqlite 6.003s` …)。

**pristine 副本的 sha1(还原后逐条核对)**:

```
6fa1079adef0d48bb1e0879ed1ec497fc89e312a *internal/pool/sqlite/sqlite.go
d098398f62791326c329a707ccaa97047f006f11 *internal/pool/refresh.go
e1224108c83a5f7a7db8e1ce9c0cd5f0b9afcdbc *internal/pool/expiry.go
```

### 4.1 P53-M14 —— 去掉「按 id 认领」的租约守卫

- **在哪改**:`internal/pool/sqlite/sqlite.go` 的 `claimMaintenanceByID`;
- **锚点原文**(命中数 = 1):

```go
	query := `UPDATE accounts SET lease_token = ?, lease_expires_at = ?, updated_at = ?
WHERE id = ? AND status <> ? AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh), toDBTime(now))
```

- **改成了什么**(去掉 `AND (lease_token IS NULL OR …)` **并同步**少传一个 `toDBTime(now)` ⇒ 参数个数一致,不是运行时 SQL 错误):

```go
	query := `UPDATE accounts SET lease_token = ?, lease_expires_at = ?, updated_at = ?
WHERE id = ? AND status <> ?`
	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh))
```

- **编译**:`go build ./...` ⇒ BUILD-OK;
- **红在**:**T53.15**(实测输出):

```
=== RUN   TestStoreSuite/T53.15_按_id_认领维护租约
    suite.go:918: 重复认领数 = 1,想要 0(租约还没到期)
--- FAIL: TestStoreSuite (0.04s)
    --- FAIL: TestStoreSuite/T53.15_按_id_认领维护租约 (0.04s)
FAIL	gptrgtry/internal/pool/sqlite	1.331s
```

- **别的用例有没有跟着红**:`go test ./internal/pool/... -v` ⇒ **只有 T53.15 红**
  (`--- FAIL: TestStoreSuite/T53.15_按_id_认领维护租约` 一条,其余全 ok);
- **还原后的 sha1**:`6fa1079adef0d48bb1e0879ed1ec497fc89e312a`(= pristine)⇒ 还原后 T53.15 重新变绿。

### 4.2 P53-M15 —— 让 `RefreshWorker` 不经过认领也能续期

- **在哪改**:`internal/pool/refresh.go` 的 `RefreshWorker.Sweep`;
- **锚点原文**(命中数 = 1):

```go
	// ⚠️ **Candidates = 真正认领到的条数** —— 候选被别的节点抢走的那些不在里面。
	rep.Candidates = len(claims)
	for _, claim := range claims {
```

- **改成了什么**(在认领之外**再取一次 `ListByStatus`**,对这些**没被我们认领**的候选直接调续期器):

```go
	rep.Candidates = len(claims)
	// ⚠️ MUTATION(P53-M15):绕过认领也能续期。
	extra, err := w.store.ListByStatus(ctx, []Status{StatusNeedRefresh}, w.limit)
	if err != nil {
		return rep, err
	}
	for _, acc := range extra {
		claimed := false
		for _, c := range claims {
			if c.Account.ID == acc.ID {
				claimed = true
				break
			}
		}
		if claimed {
			continue
		}
		_, _ = w.refresher.RefreshTokens(ctx, acc)
	}
	for _, claim := range claims {
```

- **编译**:`go build ./...` ⇒ BUILD-OK;
- **红在**:**T53.16**(实测输出):

```
=== RUN   TestRefreshWorkerClaimsBeforeRefreshing
    maintenance_test.go:151: 续期器被调用了 1 次,想要 0(认领不到就不许续期 —— 续期会轮换 refresh_token)
--- FAIL: TestRefreshWorkerClaimsBeforeRefreshing (0.03s)
FAIL	gptrgtry/internal/pool	0.236s
```

- **别的用例有没有跟着红**:**只有 T53.16 红**(其余 `internal/pool` 的用例全绿)——
  因为凡是**我们认领到**的号,变异那一支会跳过 ⇒ 不影响其它用例;
- **还原后的 sha1**:`d098398f62791326c329a707ccaa97047f006f11`(= pristine)⇒ 还原后全绿。

### 4.3 P53-M16 —— 判死路径不核对维护租约

- **在哪改**:`internal/pool/refresh.go` 的 `markDead`;
- **锚点原文**(命中数 = 1):

```go
		if err := tx.SetStatusGuarded(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason, claim.Token); err != nil {
			return err
		}
		res.dead = true
```

- **改成了什么**(换成普通 `SetStatus` ⇒ 不带租约守卫):

```go
		if err := tx.SetStatus(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason); err != nil {
			return err
		}
		res.dead = true
```

- **编译**:`go build ./...` ⇒ BUILD-OK;
- **红在**:**T53.17**(实测输出):

```
=== RUN   TestRefreshWorkerMarkDeadChecksMaintenanceLease
    maintenance_test.go:224: status="dead",想要 "need_refresh"(租约被抢走了就不许判死)
    maintenance_test.go:236: Dead=1,想要 0(不许判死别人的号)
    maintenance_test.go:242: Skipped=0,想要 1(租约被抢走 ⇒ 跳过)
--- FAIL: TestRefreshWorkerMarkDeadChecksMaintenanceLease (0.09s)
FAIL	gptrgtry/internal/pool	0.316s
```

- **别的用例有没有跟着红**:**只有 T53.17 红**;
- **还原后的 sha1**:`d098398f62791326c329a707ccaa97047f006f11`(= pristine)⇒ 还原后全绿。

### 4.4 P53-M17 —— 到期扫描改成「按状态认领」

- **在哪改**:`internal/pool/expiry.go` 的 `ExpiryScanner.Sweep`;
- **锚点原文**(命中数 = 1):

```go
	claims, err := s.store.ClaimForMaintenanceIDs(ctx, ids, ExpiryMaintenanceTTL)
	if err != nil {
		return rep, err
	}
```

- **改成了什么**(按状态认领 ⇒ 会领到「同状态但还没到期」的号 ⇒ 真到期的号饿死):

```go
	claims, err := s.store.ClaimForMaintenance(ctx, ExpiringStatuses, s.limit, ExpiryMaintenanceTTL)
	_ = ids
	if err != nil {
		return rep, err
	}
```

- **编译**:`go build ./...` ⇒ BUILD-OK;
- **红在**:**T53.18**(实测输出):

```
=== RUN   TestExpiryScannerClaimsOnlyExpiredIDs
    maintenance_test.go:284: 到期的号 status="cooldown",想要 "fresh"(按 id 认领 ⇒ 它必须被回池)
    maintenance_test.go:296: Recovered=0,想要 1
--- FAIL: TestExpiryScannerClaimsOnlyExpiredIDs (0.08s)
FAIL	gptrgtry/internal/pool	0.279s
```

- ⚠️ **别的用例也跟着红了(据实上报)**:`go test ./internal/pool/... -v` ⇒ **三条红**:

```
--- FAIL: TestExpiryScannerDoesNotReleaseBeforeResetInstant (0.03s)
--- FAIL: TestExpiryScannerIgnoresImageResetAt (0.03s)
--- FAIL: TestExpiryScannerClaimsOnlyExpiredIDs (0.04s)
```

  ⇒ 原因:按状态认领会把「**还没到期**的 cooldown 号」也领走并尝试回池 ⇒
  正好撞上两条既有护栏(「宁可晚放一秒,不可早放一秒」与「额度事实不参与到期判断」)。
  ⇒ 这是**变异带来的连带红**,不是既有用例本身有问题(它们在未变异的基线上是绿的);
- **还原后的 sha1**:`e1224108c83a5f7a7db8e1ce9c0cd5f0b9afcdbc`(= pristine)⇒ 还原后全绿。

### 4.5 P53-M18 —— 到期回池不带租约守卫

- **在哪改**:`internal/pool/expiry.go` 的 `ExpiryScanner.recover`;
- **锚点原文**(命中数 = 1):

```go
		if err := tx.SetStatusGuarded(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason, claim.Token); err != nil {
			return err
		}
		recovered = true
```

- **改成了什么**(换成普通 `SetStatus`):

```go
		if err := tx.SetStatus(ctx, claim.Account.ID, tr.Next, tr.Until, tr.Reason); err != nil {
			return err
		}
		recovered = true
```

- **编译**:`go build ./...` ⇒ BUILD-OK;
- **红在**:**T53.19**(实测输出):

```
=== RUN   TestExpiryScannerRecoverUsesGuardedStatus
    maintenance_test.go:343: status="fresh",想要 "cooldown"(租约被抢走了就不许回池 —— 回池 = 号可被领用)
    maintenance_test.go:346: Recovered=1,想要 0
--- FAIL: TestExpiryScannerRecoverUsesGuardedStatus (0.03s)
FAIL	gptrgtry/internal/pool	0.266s
```

- **别的用例有没有跟着红**:**只有 T53.19 红**;
- **还原后的 sha1**:`e1224108c83a5f7a7db8e1ce9c0cd5f0b9afcdbc`(= pristine)⇒ 还原后全绿。

### 4.6 五条变异小结

| 变异 | 改在哪 | 命中数 | 编译 | 红在 | 连带红 | 还原后 sha1(== pristine) |
|---|---|---|---|---|---|---|
| P53-M14 | `sqlite.go` `claimMaintenanceByID` | 1 | OK | **T53.15** | 无 | `6fa1079a…` ✓ |
| P53-M15 | `refresh.go` `Sweep` | 1 | OK | **T53.16** | 无 | `d098398f…` ✓ |
| P53-M16 | `refresh.go` `markDead` | 1 | OK | **T53.17** | 无 | `d098398f…` ✓ |
| P53-M17 | `expiry.go` `Sweep` | 1 | OK | **T53.18** | **有**(2 条既有用例,见 §4.4) | `e1224108…` ✓ |
| P53-M18 | `expiry.go` `recover` | 1 | OK | **T53.19** | 无 | `e1224108…` ✓ |

---

## 5. `internal/pool/quota.go` 未改动

⚠️ **`internal/pool/quota.go` 一个字都没改**(`git diff --name-only HEAD~1 HEAD` 里没有它)。

理由(与方案 §3.3.3 一致):

1. **它的候选是「所有账号」**(`ListAccounts`),而**维护认领永远不碰 `fresh`**(`withoutFresh`)
   ⇒ 额度巡检**要处理的绝大多数号正是 fresh**(额度用完之前它们是可用的)
   ⇒ 改成「先认领后动手」⇒ **它一个号都认领不到 ⇒ 巡检直接瘫痪** ⇒ **必须维持现状**;
2. **它的动作是幂等的** —— 查额度 → 写额度字段 →(真的是 0 才)下架
   ⇒ 两个节点同时查同一个号 ⇒ **只是多一次上游请求**,不改状态机
   ⇒ 没有「同时续期 / 同时判死」那种破坏;
3. **它的写有事务内重读守卫** —— `applyQuota` 在事务里重读,`cur.Status != StatusFresh ⇒ return nil`
   ⇒ **号被领走(变 `in_use`)就写不下去** ⇒ 绝大多数窗口被挡住;
4. **残余窗口**(只在 Postgres 存在,SQLite 的连接池上限 1 ⇒ 事务串行):
   事务里重读之后、UPDATE 之前,另一个事务把号领走了
   ⇒ `tx.SetStatus(quota_exhausted)` 会**清掉那个请求租约**(M82)
   ⇒ **后果**:那个在途请求的 `ReleaseLease` 拿到 `ErrLeaseLost` ⇒ **这一次请求的用量归属丢了**
   ⇒ **但不会重复借出**(状态已经变成 `quota_exhausted`,不再可领),**也不会把号弄丢**
   ⇒ ⇒ **明确记为已知取舍**,本卡**不加**新的 CAS 原语
   (加它要扩 `pool.Store` 接口 ⇒ Task 3 的 Postgres 实现也得照做 ⇒ 收益只是「偶尔丢一次用量归属」)。

⚠️ 补充:本轮 worker 认领的是 `need_refresh`(续期)与
`cooldown / quota_exhausted / suspect`(到期扫描)——
**额度巡检只动 `fresh` 的号**(`applyQuota` 里 `cur.Status != StatusFresh ⇒ return nil`)
⇒ **两套 worker 不会在同一个号上撞车**。

---

## 6. 顾虑

1. ⚠️ **`releaseClaim` 把归还失败一律忽略**(含非 `ErrLeaseLost` 的写库失败)。
   理由:租约最迟在 TTL 到期时自动释放(续期 20 分钟 / 到期扫描 2 分钟)⇒ 不会让号永远卡住。
   ⇒ **代价**:极端情况下(写库持续失败)一个 `need_refresh` 的号最多滞留 **20 分钟**才能被再次认领。
   这是**故意的取舍**(宁可慢,不可判死),但如果协调方觉得「归还失败」该进失败明细,需要另开卡。
2. ⚠️ **`RefreshOne` 对「不是 `need_refresh`」的号也会短暂盖上维护租约**
   (`dead` / `cooldown` 这类号过得了「`status <> fresh`」那道守卫)⇒ 认领之后立刻归还。
   ⇒ 影响极小(维护租约与请求租约共用两列,但请求路径只领 `fresh`),
   但**「点名续期一个 dead 号」会短暂动一下那行的租约两列**。
   若要更严格,可在认领前先判状态(但那会多一条与 Sweep 不一致的分支)—— **留给评审拍板**。
3. ⚠️ **报告字段 `Candidates` 的语义变了**(候选数 → 真正认领到的条数)。
   既有断言全部仍然绿(`T1.1 / T1.10 / T3.1 / T3.2 / T3.6` 等),
   但**外部读这个字段的看板/告警**的口径变了(候选数会变小)⇒ 需要在接线那轮(Task 5)留意。
4. ⚠️ **P53-M17 这条变异连带红了两条既有用例**(见 §4.4)—— 不是既有用例有问题,
   而是「按状态认领」本身就会把没到期的号拖进回池流程。
   ⇒ 这条变异同时也证明了那两条既有护栏是**有牙的**。
5. ⚠️ **既有饥饿问题仍在**(方案 §十 第七轮已记):`ClaimForMaintenance` 的候选**按 id 升序**
   ⇒ 一个**反复续期失败**的低 id 号会一直占着名额 ⇒ 高 id 的号轮不到。
   ⇒ **本轮按简报要求不改**(改排序会改变既有行为 ⇒ 要单独拍板)⇒ **将来另开卡**。
6. ⚠️ `internal/pool/quota.go` 未改 ⇒ **Postgres 侧存在「在途请求的用量归属丢失」的残余窗口**(见 §5)——
   **已知取舍**,不重复计。
7. ⚠️ 本工作区的 `core.autocrlf=true`:改动的 6 个文件在**工作区里仍是 CRLF**,
   **索引里是 LF**(`git show :<file> | gofmt -d` 全空)⇒ 与仓库其它文件一致,没有引入行尾噪声。

---

## 7. 提交清单

| 提交 | 内容 |
|---|---|
| `aac7f2f` | `feat(pool): 巡检 worker 改成「先认领、后动手」+ 按 id 认领原语` —— 实现 + 测试(6 个文件) |
| (本报告的提交号见下) | `docs(orchestration): P5-3 Task 2 报告(实现 + 五条变异证据)` —— 本文件 |

⚠️ 两个提交都用**显式 pathspec**(`git commit --only -m "…" -- <paths>`)提交,
**没有** `git add -A` / `git commit -a` ⇒ 工作区里别的执行者的文件
(`docs/orchestration/README.md`、`docs/orchestration/status.json`、
`docs/orchestration/tasks/P5-3.md`、`docs/superpowers/plans/…`)没有被带进去。
⚠️ **仓库没有远端 ⇒ 没有 push。**
