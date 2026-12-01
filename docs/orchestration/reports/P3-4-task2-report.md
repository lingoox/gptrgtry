# P3-4 Task 2 报告 —— 单节点调度器（`Scheduler`）

- 卡片：`docs/orchestration/tasks/P3-4.md`（**未改动**）
- brief：`.superpowers/sdd/2026-12-02-p3-4-lease-scheduler/task-2-brief.md`
- 交付物：`internal/pool/lease.go`（新建）、`internal/pool/lease_test.go`（新建，包 `pool_test`）
- 状态：**DONE_WITH_CONCERNS**（功能全绿，但**参考实现与既有存储层对不上**，见 §1.1）

---

## 0. 一句话

`Scheduler` 落地了 L1~L20 全部决定，33 条测试全绿，九条变异全部自证变红；
但**参考实现的取号写法与已交付的存储层对不上**（存储层会重排候选），
必须改一处实现才能满足 L2 —— 这是本卡最值得上报的发现。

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

### 1.2 与参考实现的出入之二：`Release` 三步里 `IncrementForbidden` 的位置

- **参考实现**：`ReleaseLease` → `IncrementForbidden` → `SetStatus`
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
