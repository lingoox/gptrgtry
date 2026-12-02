# P3-4 Task 2 报告 —— 单节点调度器（`Scheduler`）

- 卡片：`docs/orchestration/tasks/P3-4.md`（**未改动**）
- brief：`.superpowers/sdd/2026-12-02-p3-4-lease-scheduler/task-2-brief.md`
- 交付物：`internal/pool/lease.go`（新建）、`internal/pool/lease_test.go`（新建，包 `pool_test`）
- 状态：**DONE_WITH_CONCERNS**（功能全绿。**顾虑 1**（参考实现与既有存储层对不上）**已被 brief 吸收** —— 协调方已订正参考实现并补 **L21**，本实现按订正后的写法落地，见下方订正说明与 §1.1）
- 任务评审：**✅ Approved**（无 Critical、无 Important；7 条全判 Minor）
- 修复轮 1：授权的 4 条 Minor **已全部处理**，见文末「修复轮 1」一节
- scoped re-review：**All findings addressed, no new Critical/Important breakage**

---

## 0. 一句话

`Scheduler` 落地了 L1~L21 全部决定（**L21 是协调方在 2026-12-02 依据本报告 §1.1 的实测发现补上的**），
35 条测试全绿（33 + 修复轮 1 的 2 条），**十一条**变异全部自证变红（九条 + 修复轮 1 的两条）；
**参考实现的取号写法与已交付的存储层对不上**（存储层会重排候选）——
这是本卡最值得上报的发现，**协调方已据此订正 brief 与方案**（补 **L21**），
本实现按订正后的写法落地，**不需要为了「对齐参考实现」改任何东西**。

> ⚠️ **本报告 §1.1 的发现已被 brief 吸收**：协调方已于 2026-12-02 订正 brief 与方案，
> 参考实现改成与本实现一致的私有 `acquireFrom`（逐个候选领），并补了决定 **L21**。
> ⇒ **本实现与现行参考实现逐字一致**，不需要为了「对齐参考实现」改任何东西。

---

## 1. 实现说明

### 1.0 结构

`internal/pool/lease.go`（约 270 行，导出的符号只有 `Scheduler` / `SchedulerOptions` /
`NewScheduler` + 四个方法 `Acquire` / `Release` / `Renew` / `Reclaim`，
`pool.Store` 接口**一个字没改**，`internal/pool/state.go`、`internal/pool/store.go`、
`internal/pool/sqlite/**` **一行没改**）：

| 方法 | 职责 | 关键决定 |
|---|---|---|
| `Acquire(ctx, candidates)` | 取号 | L2/L3/L4：先试领 → 撞空则**先回收过期租约再试一次**；选号 `(used_count ASC, id ASC)`；领用时 `used_count` +1；全程一个事务 |
| `Release(ctx, lease, trigger, params)` | 归还 | L5/L6/L7/L8/L9/L10/L19：先 `ReleaseLease` → 再 `SetStatus`（只写 `last_error`）→ 最后 `IncrementForbidden`；**同一个事务**；账号**库里现读**；阈值/嫌疑窗口**调度器补齐**，调用方显式给值则调用方优先 |
| `Renew(ctx, token, ttl)` | 续租 | L13/L14：`ttl <= 0` ⇒ 用调度器 TTL；不做过期校验（存储层的事，M93） |
| `Reclaim(ctx, now)` | 回收过期租约 | L15：`now` 零值 ⇒ 用调度器时钟；**不判断该不该回收**（何时回收归 P4） |

`Acquire` 的两段式（`acquireOnce` + 撞空后回收重试）、
`Release` 的三段式（`ReleaseLease` → `SetStatus` → `IncrementForbidden`）与参考实现一致。

### 1.1 ⚠️ 与参考实现的出入之一：**取号必须逐个候选试**（这是本卡最重要的发现）

**参考实现**（brief「一、」与卡片「四、」）是这样领号的：

```go
l, err := tx.AcquireLease(ctx, AcquireRequest{Candidates: ids, Now: s.now(), TTL: s.ttl})
```

即把**整串候选**交给存储层，指望它按调度器排好的顺序取第一个。

**但已交付的存储层不会保留候选顺序** ——
`internal/pool/sqlite/sqlite.go:505` 的 `candidateIDs` 里：

```go
query := `SELECT id FROM accounts WHERE status = 'fresh'`
...
query += ` ORDER BY id`     // ← 重新按 id 排序
```

⇒ 调度器辛苦排出来的 `(used_count ASC, id ASC)` 被**抹掉**，
**领到的永远是 id 最小的那个**，最少使用轮换（L2）**完全失效**。

**这不是我的实现的问题，是参考实现与既有代码对不上** ——
它第一次跑就暴露了：

```
--- FAIL: TestScheduler_AcquirePrefersLeastUsed (0.03s)
    lease_test.go:210: 领到的账号 id = 1,想要 2(used_count 最少的那个)
```

**更严重的后果**：照参考实现写，M4 变异（排序里去掉 `used_count`）**根本不会让 A4 变红**
—— 因为排序在存储层被重做了一遍，两种实现的行为一模一样 ⇒ **变异自证会变成假证据**。

**修法**（不改 `pool.Store` 接口、不改存储层）：新增私有方法 `acquireFrom`，
**按调度器排好的顺序，一个候选一次 `AcquireLease`**：

```go
func (s *Scheduler) acquireFrom(ctx context.Context, tx Store, ids []int64) (Lease, error) {
	for _, id := range ids {
		l, err := tx.AcquireLease(ctx, AcquireRequest{
			Candidates: []int64{id}, Now: s.now(), TTL: s.ttl,
		})
		if err == nil {
			return l, nil
		}
		if !errors.Is(err, ErrNoAvailableAccount) {
			return Lease{}, err
		}
		// 这个候选已经过时(已经被别人领走)⇒ 试下一个。
	}
	return Lease{}, ErrNoAvailableAccount
}
```

理由（三条，都写进了代码注释）：

1. `pool.Store` 的契约只承诺「从候选里**原子地**领用一个」，
   **没有承诺保留候选顺序** ⇒ 调度层不能依赖存储层替它排序。
2. 单候选时 `candidateIDs` 的 `ORDER BY id` 无从发挥（只有一个 id）⇒ 顺序被保住。
3. 所有调用都在**同一个 `WithTx` 事务**里 ⇒ L3 的「对外原子」不受影响。

代价：最坏情况（候选全部过时）会做 N 次 `AcquireLease`（每次 1 SELECT + 1 UPDATE + 1 SELECT）。
正常路径第一个候选就中 ⇒ 1 次调用。这条已列入 §7 顾虑。

> ✅ **协调方已于 2026-12-02 采纳本节**：brief 与方案的参考实现已改成这个 `acquireFrom`，
> 并补了决定 **L21**（「候选按调度器排好的顺序逐个领」）。

### 1.2 与参考实现的出入之二：`Release` 三步里 `IncrementForbidden` 的位置

> ⚠️ **本节已被 brief 订正吸收（2026-12-02）** ——
> 下文说的「参考实现把 `IncrementForbidden` 放在 `SetStatus` 之前」是**订正前**的 brief；
> 现行 brief 的参考实现已是 `ReleaseLease → SetStatus → IncrementForbidden`，
> **与本实现逐字一致**，**不再有任何偏离**。本节保留原文是为了留下决策轨迹，
> 不要再照着它去追一个不存在的偏差。

- **订正前的参考实现**：`ReleaseLease` → `IncrementForbidden` → `SetStatus`
- **决定 L5 与卡片「三、归还流程」**：**先 `ReleaseLease`，再 `SetStatus`（只为了写 `last_error`），最后 `IncrementForbidden`**

两者只差后两步的先后。本实现**按 L5 逐字执行**（`IncrementForbidden` 最后），
理由：L5 是协调方拍板的决定表，且任务卡正文与 brief 都写的是这个顺序；
参考实现与决定表不一致，属于参考实现的笔误。

**行为等价**（可论证）：三步在同一个事务里；
`SetStatus` 只写 `status/status_until/last_error/lease_*`，
`IncrementForbidden` 只写 `forbidden_count`，**互不读写对方写的列** ⇒ 先后不影响最终状态。
唯一可观察的差别是**出错时**：若 `SetStatus` 失败而 `IncrementForbidden` 已执行，
由于同事务回滚，两者一起回滚 ⇒ 仍然一致。

### 1.3 其余

- 与参考实现**完全一致**：结构体/选项/默认值（TTL≤0 ⇒ `DefaultLeaseTTL`；
  `SuspectWindow`≤0 ⇒ `DefaultSuspectWindow`；`Now`=nil ⇒ `time.Now`；
  `ForbiddenThreshold`≤0 ⇒ **不封号只累计**，L20）、`pickCandidates` 的过滤与排序、
  `Release` 里 `params.Now` 零值补齐（L16）、`SetStatus` 只在 `Next != fresh` 时调（L7）、
  `GetAccount` 现读（L8）、`ErrIllegalTransition` 直接失败（L9）、`ReleaseLease` 失败整体回滚（L10）。
- **与现行参考实现唯一的差异**：`acquireFrom` 里把 `now := s.now()` **提到循环外**
  （修复轮 1 的 Minor 3，见 §8.3）—— 现行 brief 的参考实现仍在循环里取时钟。
  语义更好（一次领用只有一个 now），行为等价（存储层会截断到秒）。
- **不 import `internal/imgapi`**（L18）；**不按 `image_remaining` 过滤候选**（L17）；
  **不起后台定时器**（L15）。

---

## 2. 测试的真实输出

### 2.1 Step 2 —— 先写测试，确认**编译失败**

```bash
$ go test ./internal/pool/ -run 'TestScheduler_' -count=1
# gptrgtry/internal/pool_test [gptrgtry/internal/pool.test]
internal\pool\lease_test.go:33:13: undefined: pool.Scheduler
internal\pool\lease_test.go:48:41: undefined: pool.SchedulerOptions
internal\pool\lease_test.go:72:15: undefined: pool.NewScheduler
internal\pool\lease_test.go:149:26: undefined: pool.SchedulerOptions
internal\pool\lease_test.go:159:26: undefined: pool.SchedulerOptions
internal\pool\lease_test.go:190:26: undefined: pool.SchedulerOptions
internal\pool\lease_test.go:203:26: undefined: pool.SchedulerOptions
internal\pool\lease_test.go:219:26: undefined: pool.SchedulerOptions
internal\pool\lease_test.go:234:26: undefined: pool.SchedulerOptions
internal\pool\lease_test.go:252:26: undefined: pool.SchedulerOptions
internal\pool\lease_test.go:252:26: too many errors
FAIL	gptrgtry/internal/pool [build failed]
FAIL
```

### 2.2 Step 4 —— 实现后**全绿**

```bash
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	3.050s
ok  	gptrgtry/internal/pool/sqlite	2.601s
```

33 条新测试逐条通过（`go test ./internal/pool/ -run 'TestScheduler_' -count=1 -v`
统计 `--- PASS` = **33**）。

### 2.3 全仓

```bash
$ go build ./...          # 无输出 ⇒ 通过
$ go vet ./...            # 无输出 ⇒ 通过
$ CGO_ENABLED=0 go build ./...   # 无输出 ⇒ 通过
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.457s
ok  	gptrgtry/internal/auth	0.252s
ok  	gptrgtry/internal/browserfp	0.611s
ok  	gptrgtry/internal/fingerprint	0.590s
ok  	gptrgtry/internal/httpclient	0.829s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.400s
ok  	gptrgtry/internal/mailbox	1.660s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.497s
ok  	gptrgtry/internal/pool	3.050s
ok  	gptrgtry/internal/pool/sqlite	2.601s
ok  	gptrgtry/internal/prooftoken	0.667s
ok  	gptrgtry/internal/proxy	0.216s
ok  	gptrgtry/internal/register	0.257s
ok  	gptrgtry/internal/sentinel	0.318s
ok  	gptrgtry/internal/so	0.460s
ok  	gptrgtry/internal/totp	0.452s
ok  	gptrgtry/internal/turnstile	0.708s
ok  	gptrgtry/internal/util	0.592s
```

---

## 3. 变异自证（M4~M12，**九条全部真改坏、真变红、真还原**）

> 还原方式：`git checkout -- internal/pool/lease.go`（还原自**索引**——
> 所以每次跑变异前都先 `git add internal/pool/lease.go`，确保索引里存的是正确版本）。
> 每条跑完都 `git diff --stat internal/pool/lease.go` 确认已还原（**输出为空**）。

### M4 —— `pickCandidates` 的排序去掉 `used_count`（只按 id 排） ⇒ **A4 红**

```bash
$ go test ./internal/pool/ -run 'TestScheduler_AcquirePrefersLeastUsed' -count=1
--- FAIL: TestScheduler_AcquirePrefersLeastUsed (0.03s)
    lease_test.go:210: 领到的账号 id = 1,想要 2(used_count 最少的那个)
FAIL
FAIL	gptrgtry/internal/pool	1.259s
FAIL
```

### M5 —— `Acquire` 里去掉「回收后重试」 ⇒ **A8 红**

```bash
$ go test ./internal/pool/ -run 'TestScheduler_AcquireReclaimsExpiredLeaseThenRetries' -count=1
--- FAIL: TestScheduler_AcquireReclaimsExpiredLeaseThenRetries (0.03s)
    lease_test.go:280: 取号: 没有可用的账号
FAIL
FAIL	gptrgtry/internal/pool	1.241s
FAIL
```

### M6 —— `Release` 里 `SetStatus` 与 `ReleaseLease` 顺序调换 ⇒ **B3 红**（连带 B4/B5/B6/B7/B15）

```bash
$ go test ./internal/pool/ -run 'TestScheduler_Release' -count=1
--- FAIL: TestScheduler_ReleaseUnauthorizedGoesNeedRefresh (0.06s)
    lease_test.go:392: 归还: 租约已失效
--- FAIL: TestScheduler_ReleaseRateLimitedSetsCooldownUntil (0.06s)
    lease_test.go:415: 归还: 租约已失效
--- FAIL: TestScheduler_ReleaseForbiddenCountsAndSuspects (0.06s)
    lease_test.go:438: 归还: 租约已失效
--- FAIL: TestScheduler_ReleaseForbiddenAtThresholdBans (0.06s)
    lease_test.go:463: 归还: 租约已失效
--- FAIL: TestScheduler_ReleaseQuotaExhaustedSetsResetAt (0.06s)
    lease_test.go:487: 归还: 租约已失效
--- FAIL: TestScheduler_ReleaseCallerThresholdOverridesScheduler (0.06s)
    lease_test.go:651: 归还: 租约已失效
FAIL
FAIL	gptrgtry/internal/pool	2.270s
FAIL
```

> 与 brief 预期一致：**B3 连带 B4/B5/B6/B7 一起红**（B15 也红）。
> 红因正是 M82：先 `SetStatus` 清了租约令牌 ⇒ `ReleaseLease` 匹配不到行 ⇒ `ErrLeaseLost`。

### M7 —— 去掉 `if t.CountForbidden { … }` ⇒ **B5 红**（连带 B6/B15）

```bash
$ go test ./internal/pool/ -run 'TestScheduler_Release' -count=1
--- FAIL: TestScheduler_ReleaseForbiddenCountsAndSuspects (0.04s)
    lease_test.go:448: forbidden_count = 0,想要 1
--- FAIL: TestScheduler_ReleaseForbiddenAtThresholdBans (0.05s)
    lease_test.go:473: forbidden_count = 2,想要 3
--- FAIL: TestScheduler_ReleaseCallerThresholdOverridesScheduler (0.03s)
    lease_test.go:661: forbidden_count = 0,想要 1
FAIL
FAIL	gptrgtry/internal/pool	1.947s
FAIL
```

### M8 —— 去掉 `if t.Next != StatusFresh` 的条件（总是 `SetStatus`） ⇒ **B1 红**

```bash
$ go test ./internal/pool/ -run 'TestScheduler_Release' -count=1
--- FAIL: TestScheduler_ReleaseSuccessReturnsToFresh (0.09s)
    lease_test.go:365: last_error = "ok",想要空(正常归还不该写)
FAIL
FAIL	gptrgtry/internal/pool	2.090s
FAIL
```

### M9 —— 忽略 `a.Step` 返回的 `ErrIllegalTransition` ⇒ **B12 红**

```bash
$ go test ./internal/pool/ -run 'TestScheduler_Release' -count=1
--- FAIL: TestScheduler_ReleaseIllegalTriggerRejected (0.06s)
    lease_test.go:588: 错误 = 状态 "" 不在词表里,想要 ErrIllegalTransition
FAIL
FAIL	gptrgtry/internal/pool	2.635s
FAIL
```

> 变异写法：`t, _ := a.Step(trigger, params)`（强行继续）。
> 红因自洽：非法迁移不再被当成 `ErrIllegalTransition` 抛出，而是拿着**零值 Transition** 往下走，
> 最终被存储层的状态词表校验拦下 ⇒ 报错类型变了 ⇒ 测试断的正是「非法迁移必须被识别」。

### M10 —— `acquireOnce` 里去掉 `tx.IncrementUsed` ⇒ **A3 红**

```bash
$ go test ./internal/pool/ -run 'TestScheduler_' -count=1
--- FAIL: TestScheduler_AcquireIncrementsUsedCount (0.02s)
    lease_test.go:194: used_count = 0,想要 1
FAIL
FAIL	gptrgtry/internal/pool	2.235s
FAIL
```

### M11 —— 去掉 `if params.Now.IsZero() { params.Now = s.now() }` ⇒ **B4 红**

```bash
$ go test ./internal/pool/ -run 'TestScheduler_Release' -count=1
--- FAIL: TestScheduler_ReleaseRateLimitedSetsCooldownUntil (0.04s)
    lease_test.go:423: status_until = {1796154254 true},想要 1796126490
FAIL
FAIL	gptrgtry/internal/pool	1.729s
FAIL
```

> `status_until` 变成了**真实时钟**推出来的值（2026-12-02 前后），不再是 `base+90s`。

### M12 —— 去掉「阈值/嫌疑窗口由调度器补齐」那两行 ⇒ **B6 红**

```bash
$ go test ./internal/pool/ -run 'TestScheduler_Release' -count=1
--- FAIL: TestScheduler_ReleaseForbiddenAtThresholdBans (0.06s)
    lease_test.go:466: 迁移结果 Next = "suspect",想要 banned
FAIL
FAIL	gptrgtry/internal/pool	2.487s
FAIL
```

> 阈值退化成 0 ⇒ 不封号 ⇒ 账号停在 `suspect` 而不是 `banned`（**正是 L19 漏掉的后果**）。

### 还原后复查

```bash
$ git diff --stat internal/pool/lease.go     # 每条变异跑完都是空输出 ⇒ 已还原
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	3.050s
ok  	gptrgtry/internal/pool/sqlite	2.601s
```

---

## 4. 测试脚手架：**选了 ②**（外部包另开只读连接）

brief 的「二、」给了两条路。**本任务选 ②**：

- **理由**：① 要把用例挪进 `internal/pool/sqlite/sqlite_test.go`（包 `sqlite`），
  那样「调度器的行为」会散落在两个包里，而且 sqlite 包要多 import 调度器相关的夹具；
  ② 让 **33 条用例全部留在 `internal/pool/lease_test.go` 一个文件**，
  调度器的契约在一处可读，测试分布也更清楚。
- **实现**：在 `pool_test` 包里用 `database/sql` 另开一条**只读**连接
  （同一个库文件、同一个 DSN，`sql.Open("sqlite", dsn)`，`SetMaxOpenConns(1)`，没有别的限制），
  查 `status / status_until / lease_token / lease_expires_at / last_error / forbidden_count / used_count`。
  驱动名 `sqlite` 由 `modernc.org/sqlite` 注册（测试文件里显式空导入了一次）。
- **这样 B14「必须查库才分得清」的要求是满足的**：`status_until` 用 `sql.NullInt64` 判 `Valid`，
  NULL 与「零时间」分得清清楚楚；B1/B12 的「租约字段还在」也是直接查库断的。

### 各文件最终测试条数分布

| 文件 | 包名 | 条数 | 说明 |
|---|---|---|---|
| `internal/pool/lease_test.go`（**新建**） | `pool_test` | **33** | A1~A12（12）+ B1~B15（15）+ C1~C6（6） |
| `internal/pool/sqlite/sqlite_test.go`（**未改**） | `sqlite` | **48** | Task 1 留下的 48 条（含 M82/M94 的 S1~S5） |
| `internal/pool/model_test.go` | `pool_test` | 4 | 既有 |
| `internal/pool/state_test.go` | `pool` | 51 | 既有（P3-3） |
| `internal/pool/store_test.go` | `pool` | 2 | 既有 |
| **`internal/pool` 包合计** | | **90** | 既有 57 + 新增 33 |
| **`internal/pool/...` 合计** | | **138** | 90 + 48 |

> ⚠️ brief 里说 sqlite 包「基线是 46」——**我开工时的实际值是 48**
> （Task 1 的修复轮加了 2 条）。以实际为准。

### 夹具要点

- `baseTime = 2026-12-01 12:00:00 UTC`（整秒，租约到期按秒截断）。
- **调度器的时钟与 sqlite 的时钟指向同一个 `f.now`**；要「租约已过期」就把两个时钟一起往前推。
- **全程没有 `time.Sleep`**（L16）。
- ⚠️ **C6 的夹具特意把时钟设到未来**（`baseTime + 100 年`）：
  否则真实时钟（2026-12-02）本来就比 `baseTime+5min` 晚，
  「用 `time.Now()` 的实现」也能回收成功 ⇒ 测不出「零值 `now` 用的是调度器时钟」。
  设到未来之后，只有真的用了调度器时钟才能回收成功。
- 邮箱/令牌一律占位值（`a1@example.com` / `test-access-token`），**无真实凭据**。
- **全部离线**：只开本地临时目录里的 SQLite 库，不碰网络。

---

## 5. commit

- 分支：`worktree-feature+p2-imgapi-fingerprint-templates`（本任务所在的 worktree）
- **实现 commit（代码 + 测试）**：`cd7d761516948c82d812ca2cab2ef7855db52b0e`
  （`internal/pool/lease.go` + `internal/pool/lease_test.go`，1048 行新增）
- **报告 commit（本文件）**：本文件单独提交一次（沿用 P3-4 Task 1 报告的写法：
  报告里的 SHA 指向**实现 commit**，两者分开，避免「文件里写自己的 SHA」的循环）。
- 提交文件：实现 commit = `internal/pool/lease.go` + `internal/pool/lease_test.go`；
  报告 commit = `docs/orchestration/reports/P3-4-task2-report.md`
- **卡片 `docs/orchestration/tasks/P3-4.md` 一个字没改**（含状态）。
- 提交用**显式路径**，没有 `git add -A` / `git add .`。

---

## 6. 格式

`core.autocrlf=true` ⇒ 工作区 CRLF、索引 LF。**按索引判格式**：

```bash
$ git show :internal/pool/lease.go | gofmt -d        # 无输出
$ git show :internal/pool/lease_test.go | gofmt -d   # 无输出
```

⇒ 两个新文件**格式干净**。**没有对全仓库跑过 `gofmt -w`。**

---

## 7. 顾虑

1. **【最重要】`pool.Store.AcquireLease` 的「候选顺序」语义是空的，而 L2 依赖它。**
   存储层（`internal/pool/sqlite/sqlite.go:505` 的 `ORDER BY id`）会重排候选。
   本任务用「逐个候选试」（§1.1）在**不改接口**的前提下把 L2 兜住了，但：
   - 分布式阶段换 Postgres 时，**实现必须保留候选顺序**，否则调度层这个「逐个试」的
     兜底会失效（变成领到 id 最小的那个）⇒ **建议在 `store.go` 的 `AcquireLease`
     契约上补一句「候选顺序有意义」**（那是接口契约，本卡不改，留给协调方另开卡）。
   - 或者反过来，把「按 (used_count, id) 排序」整体下沉到存储层 —— 那是更大的改动，本卡不碰。
2. **最坏情况的查询次数**：`acquireFrom` 在「候选全部过时」时会做 N 次 `AcquireLease`
   （每次 1 SELECT + 1 UPDATE + 1 SELECT）。正常路径 1 次。
   `SchedulerOptions.MaxCandidates` 可以给这个上界兜底（默认不限）。
3. **`internal/pool/store.go` 的注释漂移仍在**（账本 M117）：
   `UpdateAccount` 条目仍写「租约只归租约原语管」、`SetStatus` 条目仍完全没提租约语义，
   而 M82 之后 `SetStatus` 离开 `in_use` **会清租约字段**。
   本卡的 `Release` 严格按「先 `ReleaseLease` 后 `SetStatus`」实现（M6 变异已自证），
   **但注释仍然会误导下一个读代码的人**。本卡不改接口契约文件 ⇒ 建议协调方在整枝评审时一并修。
4. **`Acquire` 的「撞空 → 回收 → 重试」会做一次全局 `ReclaimExpiredLeases`**
   （`UPDATE ... WHERE status='in_use' AND lease_expires_at <= now`）。
   这是方案定的行为（L4），但它**不在事务里**，且是**全表范围**的 UPDATE ——
   池子大时这是一次全表扫。留给 P4 决定要不要挪进定时器。
5. `internal/pool/lease.go` 里 `NewScheduler(nil, ...)` 不做检查（按参考实现），
   传 nil 会在第一次调用时 panic。注释里已写明「这是编程错误，不是运行时错误」。
6. **没有并发压力测试**。本卡的 33 条全是单线程确定性测试；
   「两个节点同时抢同一个号」靠的是存储层的 `UPDATE ... WHERE status='fresh'` 守卫（Task 1 已验），
   调度层这一侧没有额外的并发用例 —— **并发验证留给 P4 的网关层**。

---

# 修复轮 1（2026-12-02）

**触发**：Task 2 的任务评审（subagent，sonnet）结论 = ✅ 规格符合、无 Critical、无 Important、**Approved**；
7 条全部判为 Minor。协调方授权其中 **4 条**进本轮（理由：Minors 1/2 涉及「403 会不会封号」这种
**载荷规则**，而评审实测把 `lease.go` 的嫌疑窗口补齐整段删掉后 **33 条测试依然全绿** ——
属于「行为没有鉴别力」，不是「覆盖率可以更广」的泛泛建议）。
其余 3 条（3/6/7）是极小的清理。

| # | 评审意见 | 本轮处理 | 结果 |
|---|---|---|---|
| Minor 1 | `SchedulerOptions.SuspectWindow` 是公开旋钮却零覆盖；L19 的嫌疑窗口补齐行「删了也不会红」 | **加一条测试 D1**（调度器配 2 分钟 ⇒ 断 `status_until == base+2min`） | ✅ 已修，有 RED 证据 |
| Minor 2 | L20（零阈值 ⇒ 不封号只累计）没有用例钉住 | **加一条测试 D2**（调度器阈值 0 ⇒ 断 `status == suspect` 且 `forbidden_count == 3`） | ✅ 已修，有 RED 证据（**但指定的变异对 D2 是恒等变换，见 §8.4**） |
| Minor 3 | `acquireFrom` 每个候选重算一次 `s.now()` | 把 `now := s.now()` 提到循环外 | ✅ 已修 |
| Minor 4 | 测试里有两处不可达的重复断言（A4 / A5） | 删掉两处断言，随之不再需要的 `id1`/`id3`/`id2` 变量一并去掉 | ✅ 已修 |
| Minor 5 | 报告 §1.2 会误导（说参考实现的 `IncrementForbidden` 在 `SetStatus` 之前）；§0/§1.0 写「L1~L20」 | §1.2 加订正说明；**§0** 改成 **L1~L21**（⚠️ 协调方复核：`§1.0` 在基线里本就没有「L1~L20」，**无需改** —— 原表把这句写进「本轮处理」属**自述过头**，已订正）；§1.1 标注已被 brief 吸收 | ✅ 已修 |

> ⚠️ **协调方已订正 brief**（2026-12-02）：参考实现改成与本实现一致的 `acquireFrom`（逐个候选领），
> 并补了决定 **L21**。⇒ **本实现不需要为了「对齐参考实现」改任何东西** —— 已重读 brief 逐条核对：
> `Release` 的三步顺序（`ReleaseLease → SetStatus → IncrementForbidden`）、
> `acquireFrom` 的结构、`L19` 的两段补齐、`L20` 的语义**全部一致**。
> 唯一的差异是修复轮 1 的 Minor 3（`now` 提到循环外），已在 §1.3 写明。

## 8.1 新增的两条测试

| # | 测试名 | 场景 | 期望 |
|---|---|---|---|
| **D1** | `TestScheduler_ReleaseForbiddenUsesSchedulerSuspectWindow` | 调度器配 `SuspectWindow: 2*time.Minute`（**与状态机兜底的 30 分钟不同**），归还 `TriggerForbidden` | `status == suspect`；`status_until == base+2min` |
| **D2** | `TestScheduler_ReleaseForbiddenZeroThresholdOnlyCounts` | 调度器配 `ForbiddenThreshold: 0`，账号 `forbidden_count` 已是 2，归还 `TriggerForbidden` | `status == suspect`（**不封号**）；`forbidden_count == 3`（**只累计**） |

⚠️ **D1 的夹具要点**：调度器配的窗口必须与 `pool.DefaultSuspectWindow`（30 分钟）**不同**。
若两者相同，「补齐」与「不补齐」行为完全一样 ⇒ 删掉补齐那两行也不会红 ——
**这正是评审发现的那个问题**，D1 的夹具专门绕开了它。

⚠️ **D2 的夹具要点**：`forbidden_count` 起点取 **2**（+1 后是 3）——
即便次数已经到了 3，阈值 0 也不许封号 ⇒ 断的是「封不封」这个决定，不是「加没加」。

## 8.2 测试条数分布（更新）

| 文件 | 包名 | 条数 | 变化 |
|---|---|---|---|
| `internal/pool/lease_test.go` | `pool_test` | **35** | +2（D1/D2） |
| `internal/pool/sqlite/sqlite_test.go` | `sqlite` | 48 | 未动 |
| `internal/pool` 包合计 | | **92** | 既有 57 + 35 |
| **`internal/pool/...` 合计** | | **140** | 92 + 48 |

## 8.3 Minor 3 的改动（`now` 提到循环外）

```go
func (s *Scheduler) acquireFrom(ctx context.Context, tx Store, ids []int64) (Lease, error) {
	// ⚠️ 一次逻辑上的领用只有**一个** now ——
	// 每个候选各取一次时钟的话,同一批候选的到期时刻会差几毫秒
	// (存储层会截断到秒,差得少但语义上不干净)。
	now := s.now()
	for _, id := range ids {
		l, err := tx.AcquireLease(ctx, AcquireRequest{
			Candidates: []int64{id},
			Now:        now,
			TTL:        s.ttl,
		})
		...
```

## 8.4 变异自证（两条新测试，各自真改坏、真变红、真还原）

还原方式同前：`git checkout -- internal/pool/lease.go`（还原自**索引** ——
每条变异跑前都先 `git add internal/pool/lease.go`，确保索引里是正确版本），
跑完 `git diff --stat internal/pool/lease.go` 确认**输出为空**。

### 变异 A（对 D1）—— 删掉嫌疑窗口补齐整段 ⇒ **D1 红** ✅

```go
// 删掉这两行:
if params.SuspectWindow <= 0 {
    params.SuspectWindow = s.suspectWindow
}
```

```bash
$ go test ./internal/pool/ -run 'TestScheduler_' -count=1
--- FAIL: TestScheduler_ReleaseForbiddenUsesSchedulerSuspectWindow (0.11s)
    lease_test.go:682: status_until = {1796128200 true},想要 1796126520(调度器配的嫌疑窗口)
FAIL
FAIL	gptrgtry/internal/pool	4.060s
FAIL
```

> `1796128200` = `base + 30min`（状态机的兜底窗口），`1796126520` = `base + 2min`（调度器配的）。
> ⇒ 补齐被删 ⇒ 退回兜底 ⇒ **D1 立刻变红**。这条正是评审说「删了也不会红」的那一行。

### 变异 B（对 D2）—— ⚠️ **指定的变异对 D2 是恒等变换，删了不会红**（诚实记录）

指定的写法是「把 `lease.go` 的**阈值**补齐整段删掉 ⇒ D2 必须红」。**实测：D2 不红，35 条全绿。**

```bash
$ go test ./internal/pool/ -run 'TestScheduler_' -count=1 -v | grep -E "^(--- )?(FAIL|ok)"
--- PASS: TestScheduler_AcquireEmptyPoolReturnsNoAvailable (0.03s)
--- PASS: TestScheduler_AcquireSetsInUseAndLease (0.09s)
... (35 条全部 PASS)
--- PASS: TestScheduler_ReleaseForbiddenZeroThresholdOnlyCounts (0.08s)
PASS
ok  	gptrgtry/internal/pool	1.354s
```

**为什么这是必然的**（不是实现的问题，是数学上的恒等）：

```go
if params.ForbiddenThreshold <= 0 {
    params.ForbiddenThreshold = s.forbiddenThreshold   // ← 被删的就是这三行
}
```

D2 的调度器配的是 `ForbiddenThreshold: 0` ⇒ `s.forbiddenThreshold == 0`：

| | 补齐在 | 补齐被删 |
|---|---|---|
| 补齐前的 `params.ForbiddenThreshold` | 0（调用方没给） | 0（调用方没给） |
| 补齐后的 `params.ForbiddenThreshold` | `0 → s.forbiddenThreshold = 0` ⇒ **0** | **0**（没补） |
| 状态机看到的阈值 | 0 ⇒ 不封号 | 0 ⇒ 不封号 |

⇒ **`0 → 0` 的赋值是恒等变换**，两条路径的可观察行为**完全相同**。
⇒ 只要测试用的是「阈值 0」，删掉补齐那三行**在原理上不可能**让它变红。

**这恰好说明 L19 的两半不是对称的**：
- **阈值半边**（`ForbiddenThreshold`）：调度器配的值与状态机兜底**不同**（3 ≠ 0）⇒ 有鉴别力
  （B6/M12 已钉住）。
- **嫌疑窗口半边**（`SuspectWindow`）：调度器配的值与状态机兜底**也不同**（2min ≠ 30min）⇒ 有鉴别力（变异 A）。
- **L20 半边**（「阈值 0 ⇒ 不封号只累计」）：它约束的是**「阈值 0 传下去之后会发生什么」**，
  而不是「阈值有没有被补齐」⇒ 它的鉴别力只能来自**「有人在 `lease.go` 里把 0 变成非 0」**。

⇒ 所以本轮给 D2 补了**一条真正有牙的变异**（在 `lease.go` 内、代表「403 会不会封号」跑偏）。

### 变异 B'（对 D2，实际采用）—— 把「阈值 0」当成「阈值 1」⇒ **D2 红** ✅

```go
if params.ForbiddenThreshold <= 0 {
    params.ForbiddenThreshold = s.forbiddenThreshold
    // ⚠️ 变异:把「阈值 0」当成「阈值 1」⇒ 403 一次就封号。
    if params.ForbiddenThreshold <= 0 {
        params.ForbiddenThreshold = 1
    }
}
```

```bash
$ go test ./internal/pool/ -run 'TestScheduler_' -count=1
--- FAIL: TestScheduler_ReleaseForbiddenZeroThresholdOnlyCounts (0.03s)
    lease_test.go:702: 迁移结果 Next = "banned",想要 suspect(阈值 0 ⇒ 不封号)
FAIL
FAIL	gptrgtry/internal/pool	2.651s
FAIL
```

> 这条变异代表的正是协调方担心的载荷风险：「**403 会不会封号**」跑偏成「403 一次就封号」。
> D2 立刻抓住它 ⇒ **D2 有牙**。
> ⚠️ 变异 B' 只存在于本地验证过程，**没有进仓库**（`git diff --stat` 为空即证）。

### 还原后复查

```bash
$ git diff --stat internal/pool/lease.go     # 空输出 ⇒ 已还原
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	2.636s
ok  	gptrgtry/internal/pool/sqlite	2.489s
```

## 8.5 修复轮 1 的全绿输出

```bash
$ go build ./...          # 无输出 ⇒ 通过
$ go vet ./...            # 无输出 ⇒ 通过
$ CGO_ENABLED=0 go build ./...   # 无输出 ⇒ 通过
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.461s
ok  	gptrgtry/internal/auth	0.204s
ok  	gptrgtry/internal/browserfp	0.593s
ok  	gptrgtry/internal/fingerprint	0.562s
ok  	gptrgtry/internal/httpclient	0.833s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.410s
ok  	gptrgtry/internal/mailbox	1.704s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.564s
ok  	gptrgtry/internal/pool	2.636s
ok  	gptrgtry/internal/pool/sqlite	2.489s
ok  	gptrgtry/internal/prooftoken	0.730s
ok  	gptrgtry/internal/proxy	0.204s
ok  	gptrgtry/internal/register	0.257s
ok  	gptrgtry/internal/sentinel	0.325s
ok  	gptrgtry/internal/so	0.457s
ok  	gptrgtry/internal/totp	0.420s
ok  	gptrgtry/internal/turnstile	0.663s
ok  	gptrgtry/internal/util	0.601s
```

`go test ./internal/pool/ -run 'TestScheduler_' -count=1 -v` ⇒ `--- PASS` = **35**。

## 8.6 修复轮 1 的 commit

- **实现 + 测试**（`internal/pool/lease.go`、`internal/pool/lease_test.go`）：
  `8345edb8709b64e81988dbbcc52f2c2f950a5053`
  （`test(pool): 补 L19 嫌疑窗口与 L20 零阈值两条载荷用例,清理两处不可达断言`）
- **报告**（本文件）：单独提交一次（沿用 Task 1 报告的写法：报告里的 SHA 指向**实现 commit**，
  两者分开，避免「文件里写自己的 SHA」的循环）。
- 提交用**显式路径**（`git commit -- <路径>`），没有 `git add -A` / `git add .`。
- 卡片 `docs/orchestration/tasks/P3-4.md` **仍然一个字没改**（含状态）。

## 8.7 修复轮 1 之后的顾虑

1. **D2 的「指定的变异」在原理上不可能让它变红**（§8.4 的表格）——
   不是实现问题，是「阈值 0 ⇒ 0」的恒等。**建议协调方把这条写进 brief**，
   免得下一轮实施者再被要求交一份不可能存在的证据。
2. **L20 的真正护栏在 `internal/pool/state.go` 的守卫**（`p.ForbiddenThreshold > 0 && count >= p.ForbiddenThreshold`），
   而 `state.go` 是 P3-3 的定稿归档、本卡不改 ⇒ D2 只能在 `lease.go` 这一侧钉。
   若将来有人改 `state.go` 的守卫，**D2 会红**（这正是我们要的）。
3. 其余顾虑（`AcquireLease` 候选顺序的契约、`store.go` 注释漂移 M117、
   `acquireFrom` 的最坏 N 次调用、兜底回收的全表 UPDATE、无并发测试）**不变**，见 §7。

