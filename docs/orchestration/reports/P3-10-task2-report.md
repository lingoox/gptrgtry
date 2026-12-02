# P3-10 Task 2 报告 —— 存储层:到期候选查询与额度写入口径

> 本报告对应 `docs/orchestration/tasks/P3-10.md` 的 **Task 2**
> (任务书:`.superpowers/sdd/2026-12-02-p3-10-quota-expiry-scanner/task-2-brief.md`)。
> **卡片本身未改动**(状态由协调方统一改写)。
> Task 1(`internal/pool/quota.go` 的 `applyQuota`)**未动**;
> Task 3(`internal/pool/expiry.go` 到期扫描器)**不在本任务范围**。

---

## 1. 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE_WITH_CONCERNS**(顾虑见 §7,共 2 条:① 卡片 §3.2 的参考实现在 Go 1.25 下**不是 gofmt 干净**的,已按仓库既有风格调整;② 卡片 §六 M5/M6 的「会让哪条红」只列了**第一条**,实际还会连带红别的,已逐条记录) |
| 改动文件 | `internal/pool/store.go`(接口加 `ListExpired` + 新增 `ExpiringStatuses`)、`internal/pool/sqlite/sqlite.go`(实现 `ListExpired`;`UpdateAccount` 不再写额度字段)、`internal/pool/sqlite/schema_index.sql`(复合索引 `(status, status_until)`)、`internal/pool/sqlite/sqlite_test.go`(追加 T2.1~T2.6) |
| 提交 | 见 §8(本报告随同一次提交) |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿** |
| 格式 | `git show :internal/pool/store.go \| gofmt -d` ⇒ **空**;`git show :internal/pool/sqlite/sqlite.go \| gofmt -d` ⇒ **空**;`git show :internal/pool/sqlite/sqlite_test.go \| gofmt -d` ⇒ **空** |
| 变异自证 | M5、M6、M7、M8、M9 **五条全部按预期变红**,每条都用 pristine 副本 `cp` 回去 + `md5sum` 校验还原(见 §6) |
| import 边界 | `internal/pool` **没有新增任何 import**(`internal/pool` 仍不 import `internal/imgapi`);`internal/pool/sqlite` 未新增 import(`strings` 本来就在) |

---

## 2. 实现了什么

### 2.1 一句话

**给到期扫描器(Task 3)一个「哪些账号的状态自带时间已经到期了」的查询:
候选集只有 `cooldown` / `quota_exhausted` / `suspect` 三种状态(绝不含 `in_use`),
到期依据只有 `status_until`(绝不看 `image_reset_at`),
条数上限在**存储侧**(SQL 的 `LIMIT`)生效(绝不把全表读进内存再截)。**

外加一条口径收敛:**额度字段只归 `SetQuota` 管**,`UpdateAccount` 不再写它们。

### 2.2 `internal/pool/store.go` —— 接口 + 导出集合

**(a) 新增 `ExpiringStatuses`**(状态词表一节,紧跟 `Status.Valid()` 之后):

```go
var ExpiringStatuses = []Status{StatusCooldown, StatusQuotaExhausted, StatusSuspect}
```

⚠️ 它是**单一来源**:存储层的候选查询照着它拼状态参数,不在 SQL 里另抄一份状态字面量。

**(b) `Store` 接口加 `ListExpired`**(放在「---- 租约原语 ----」之后、「---- 状态与计数 ----」之前):

```go
ListExpired(ctx context.Context, cutoff time.Time, limit int) ([]Account, error)
```

契约注释写死了三件事:
1. **到期依据是 `status_until`**,不是 `image_reset_at`(两条时间线不许串);
2. **候选集只含 `ExpiringStatuses` 那三种状态**;⚠️ `in_use` 的 `status_until` 是**租约到期时间**,
   混进来 ⇒ 正在干活的号被误当成到期号(租约过期归 `ReclaimExpiredLeases` 管);
3. `limit <= 0` 表示不限;`limit > 0` 时**上限必须在存储侧生效**。

**(c) `Store.UpdateAccount` 的契约注释补了一条**:⚠️ **不改额度字段**
(`image_remaining` / `image_reset_at` / `quota_checked_at`),并把「为什么」(读-改-写带回过期快照)
写进注释 —— 免得下游以为「带上了就会被写」。

### 2.3 `internal/pool/sqlite/sqlite.go` —— 实现 + 口径

**(a) 新增 `ListExpired`**:照卡片 §3.2 的参考实现。

- SQL 骨架:
  `SELECT <accountColumns> FROM accounts WHERE status IN (?,?,?) AND status_until IS NOT NULL AND status_until <= ? ORDER BY status_until ASC, id ASC [LIMIT ?]`
- 状态参数**由 `pool.ExpiringStatuses` 拼出来**(不另抄字面量);
- `cutoff` 用 **`cutoff.Unix()`**(整数秒),与库里的 `status_until`(整数秒)对齐;
- ⚠️ **`ORDER BY` 在 `LIMIT` 之前**(SQL 语法要求);
- `limit > 0` 时 SQL 里带 `LIMIT ?` ⇒ **Go 侧只有 limit 行进内存**;
- 排序按 `(status_until, id)`:先到期的先回池。

**(b) `UpdateAccount` 不再写额度字段**:UPDATE 语句里删掉
`image_remaining = ?, image_reset_at = ?, quota_checked_at = ?` 三列及其三个参数
(`nullInt(a.ImageRemaining)` / `toDBTime(a.ImageResetAt)` / `toDBTime(a.QuotaCheckedAt)`),
并在实现注释里写明「为什么」(L13 的口径拍板)。⚠️ **两处注释都改了**:
接口注释(`store.go`)与实现注释(`sqlite.go`)。

⚠️ `nullInt` 仍被 `InsertAccount` / `SetQuota` 使用 ⇒ **没有变成死代码**。

### 2.4 `internal/pool/sqlite/schema_index.sql` —— 复合索引

```sql
CREATE INDEX IF NOT EXISTS idx_accounts_status_until ON accounts(status, status_until);
```

⚠️ **表结构没动**(`schema.sql` 一个字未改)—— 只是加索引。

---

## 3. 测了什么

### 3.1 六条测试(全部追加到 `internal/pool/sqlite/sqlite_test.go`,**包名 `package sqlite`** 未改)

| 编号 | 测试名 | 断言要点 |
|---|---|---|
| T2.1 | `TestListExpiredOnlyReturnsExpiringStatuses` | 三种到期状态返回;`fresh` / `in_use` / `banned` / `need_refresh` / `dead` / `disabled` 不返回 |
| T2.2 | `TestListExpiredRespectsCutoff` | cutoff 之前返回;cutoff 之后**不**返回;恰好等于 cutoff 的算到期 |
| T2.3 | `TestListExpiredRespectsLimit` | `limit=2` 只返回 2 条;`limit<=0` 不限;**白盒断言查询串带 `LIMIT ?` 且参数里有 limit** |
| T2.4 | `TestListExpiredOrdersByStatusUntil` | 按 `status_until` 升序(插入顺序故意与期望相反) |
| T2.5 | `TestListExpiredUsesStatusUntilIndex` | `EXPLAIN QUERY PLAN` 里出现 `idx_accounts_status_until` 且不含全表 `SCAN accounts` |
| T2.6 | `TestUpdateAccountDoesNotOverwriteQuota` | `SetQuota(0, T)` 后拿**过期快照**去 `UpdateAccount` ⇒ 库里额度仍是 `0` / `T` |

### 3.2 三条「钉得比较狠」的断言(brief 明确要求的)

**(a) T2.1 单独钉 `in_use`** —— 两条措施叠加:

1. **不给它 NULL 的 `status_until`**:所有不该返回的状态(`fresh` / `banned` / `need_refresh` /
   `dead` / `disabled`)都**故意塞一个已经过去的 `status_until`** ⇒
   「不返回」的理由只可能是**状态不在候选集**,而不是「`status_until` 恰好是 NULL」。
   ⚠️ 如果只靠 NULL 过滤,这条测试就钉不住「候选集写错」这个 bug。
2. **再造一个「真的租约过期了但还没被回收」的 `in_use` 号**:
   `AcquireLease` 领号 → 推进时钟到租约之后(`*clock = baseTime + 2*time.Minute`)→
   断言这个号的 `status == in_use` 且 `status_until` 非空。
   ⚠️ 这才是 `in_use` 最危险的样子:**`status_until` 是租约到期时间,它已经过去,
   但号的状态仍是 `in_use`**(租约回收是另一条线 `ReclaimExpiredLeases`)。
   把 `in_use` 放进候选集 ⇒ 这个号会被当成「状态到期」⇒ 恢复路径会去动它。
   前置条件不成立时测试直接 `t.Fatalf`(不是静默跳过)。

**(b) T2.3 的白盒断言** —— 用一个**记录 SQL 文本**的 querier 包装器:

```go
type recordingQuerier struct {
	inner   querier
	queries []recordedQuery
}
// 三个方法(ExecContext / QueryContext / QueryRowContext)都先记一笔再委托给内层。
```

⚠️ `sqlite.Store.q` 是**包内字段**,而 `sqlite_test.go` 是 `package sqlite` ⇒ **可以直接把它换掉**
(`st.q = rec`)。断言两条:
- 查询串里**含 `LIMIT ?`**;
- 查询参数里**含 limit 的值**(`containsArg(q.args, 2)`)。

⚠️ **为什么必须白盒**:只断言「返回条数」的话,把 limit 挪到 Go 侧截断**照样绿**
⇒ 钉不住「不许把全表读进内存再截」这条(卡片 §六 M7 的备注)。

**(c) T2.5 的查询计划断言** —— 按**实际文案**断言,没有放宽成「有索引就行」:

实测文案(Go 1.25 + `modernc.org/sqlite`):

```
SEARCH accounts USING INDEX idx_accounts_status_until (status=? AND status_until>? AND status_until<?)
USE TEMP B-TREE FOR ORDER BY
```

断言两条:
- 拼接后的计划里**含 `idx_accounts_status_until`**(精确字面量,不是「有索引就行」);
- **不含 `SCAN accounts`**(全表扫描的字面量)。

⚠️ **不写成「不含 `SCAN`」** —— 那会把 `SEARCH` 也误伤?不会(`SEARCH` ≠ `SCAN`),
但也**不写成「不含 `USE TEMP B-TREE`」**:排序确实要临时 B 树(见 §7 顾虑 ③),
那是这条查询的固有形态,不是缺陷 ⇒ 断言它只会让测试变脆而不增加约束力。

⚠️ **计划是用「实现自己发的那条 SQL」跑出来的**:测试先用包装器抓下实现发的
SQL 文本与参数,再 `EXPLAIN QUERY PLAN <抓到的 SQL>` ⇒ 测试里**没有另抄一份 SQL**
(另抄的那份与实现跑偏了也看不出来)。

### 3.3 全仓自检

```
go build ./... && go vet ./... && go test ./... -count=1
⇒ 全绿(21 个包 ok,0 fail)
```

⚠️ `internal/pool`(Task 1 的 `applyQuota` 所在包)与 `internal/pool/sqlite` **全绿**
⇒ **没有破坏 Task 1**。

---

## 4. TDD 证据

### 4.1 RED —— 阶段 A:实现整个不存在(编译失败)

把 `store.go` / `sqlite.go` / `schema_index.sql` 三份还原到 HEAD 版本(测试留着),跑测试:

```
$ go test ./internal/pool/sqlite/ -count=1
# gptrgtry/internal/pool/sqlite [gptrgtry/internal/pool/sqlite.test]
internal\pool\sqlite\sqlite_test.go:2135:17: st.ListExpired undefined (type *Store has no field or method ListExpired)
internal\pool\sqlite\sqlite_test.go:2177:17: st.ListExpired undefined (type *Store has no field or method ListExpired)
internal\pool\sqlite\sqlite_test.go:2267:17: st.ListExpired undefined (type *Store has no field or method ListExpired)
internal\pool\sqlite\sqlite_test.go:2285:16: st.ListExpired undefined (type *Store has no field or method ListExpired)
internal\pool\sqlite\sqlite_test.go:2308:17: st.ListExpired undefined (type *Store has no field or method ListExpired)
internal\pool\sqlite\sqlite_test.go:2344:18: st.ListExpired undefined (type *Store has no field or method ListExpired)
FAIL	gptrgtry/internal/pool/sqlite [build failed]
FAIL
```

⇒ 六处 `ListExpired undefined`(T2.1~T2.5 各一处 + T2.6 之前那处),**符合 brief Step 2 的预期**
(「`ListExpired` 还不存在」)。

### 4.2 RED —— 阶段 B:`ListExpired` 已实现、但 `UpdateAccount` 仍写额度字段

只把 `UpdateAccount` 的 UPDATE 恢复成「写额度字段」的旧形态(其余实现保留),跑**单条** T2.6:

```
$ go test ./internal/pool/sqlite/ -run TestUpdateAccountDoesNotOverwriteQuota -v -count=1
=== RUN   TestUpdateAccountDoesNotOverwriteQuota
    sqlite_test.go:2422: image_remaining 变成了 NULL(额度事实被盖掉了)
    sqlite_test.go:2427: image_reset_at = 0001-01-01 00:00:00 +0000 UTC,想要 2026-12-01 14:00:00 +0000 UTC(额度没被盖回旧值)
    sqlite_test.go:2430: quota_checked_at 变成了零值(额度巡检时间被盖掉了)
--- FAIL: TestUpdateAccountDoesNotOverwriteQuota (0.03s)
FAIL
```

⇒ **红因正是 L13 那条**(额度被「读-改-写」盖回旧值),不是别的。
⇒ 这一段同时是 §6 的 **M8** 的**同一处改动**(M8 是把它「加回来」,这里是从「加回来」改回「不加」)。

### 4.3 GREEN —— 实现落地后

```
$ go test ./internal/pool/sqlite/ -run 'TestListExpired|TestUpdateAccountDoesNotOverwriteQuota' -v -count=1
=== RUN   TestListExpiredOnlyReturnsExpiringStatuses
--- PASS: TestListExpiredOnlyReturnsExpiringStatuses (0.04s)
=== RUN   TestListExpiredRespectsCutoff
--- PASS: TestListExpiredRespectsCutoff (0.07s)
=== RUN   TestListExpiredRespectsLimit
--- PASS: TestListExpiredRespectsLimit (0.08s)
=== RUN   TestListExpiredOrdersByStatusUntil
--- PASS: TestListExpiredOrdersByStatusUntil (0.08s)
=== RUN   TestListExpiredUsesStatusUntilIndex
--- PASS: TestListExpiredUsesStatusUntilIndex (0.08s)
=== RUN   TestUpdateAccountDoesNotOverwriteQuota
--- PASS: TestUpdateAccountDoesNotOverwriteQuota (0.07s)
PASS
ok  	gptrgtry/internal/pool/sqlite	1.679s
```

⇒ **6/6 通过**。

---

## 5. 改了哪些文件

| 文件 | 改了什么 |
|---|---|
| `internal/pool/store.go` | ① 新增 `ExpiringStatuses`(状态词表一节);② `Store` 接口新增 `ListExpired` + 契约注释;③ `Store.UpdateAccount` 的契约注释补上「不改额度字段」及理由 |
| `internal/pool/sqlite/sqlite.go` | ① 新增 `ListExpired` 实现 + 注释;② `UpdateAccount` 的 UPDATE 不再写 `image_remaining` / `image_reset_at` / `quota_checked_at`,实现注释补上口径与理由 |
| `internal/pool/sqlite/schema_index.sql` | 追加 `CREATE INDEX idx_accounts_status_until ON accounts(status, status_until)` + 一段「为什么」注释 |
| `internal/pool/sqlite/sqlite_test.go` | 追加 T2.1~T2.6 + 两个测试 helper(`insertExpiring`、`recordingQuerier`) |
| `docs/orchestration/reports/P3-10-task2-report.md` | **本报告**(新增) |

⚠️ **明确没动的**:`internal/pool/state.go`(P3-3 已拍板)、
`internal/pool/quota.go`(Task 1 的产物)、`internal/pool/sqlite/schema.sql`(表结构不变)、
`docs/orchestration/tasks/P3-10.md`(卡片由协调方统一改写)。

---

## 6. 变异自证(M5~M9)

### 6.0 脚本与还原纪律

- 变异脚本:`.mutwork/mutate.py`(**临时辅助工具,未提交**)
  —— 每条变异**打印「锚点命中次数」,命中数 ≠ 1 就中止**(账本 M234)。
- 还原:**pristine 副本 + `cp` 回去 + `md5sum` 校验**,**没有用 `git checkout --`**。
- pristine 基线(还原后与它逐字节相同):
  - `internal/pool/sqlite/sqlite.go` ⇒ `6836126f91e3085b70acfb7560e4d822`
  - `internal/pool/sqlite/schema_index.sql` ⇒ `f0022e7ca8d1845701f69bd6f7b8ac85`
  - `internal/pool/store.go` ⇒ `9a832b9da06ab263317102a99b31b109`
- 每条变异跑**整个 `internal/pool/sqlite` 包**的测试,记录红了哪几条。

### 6.1 M5 —— `ListExpired` 的 SQL 去掉 `status IN (...)` 过滤

- **改了什么**:把 `statuses := pool.ExpiringStatuses` / `holders` / 拼 `IN (...)` 的那段
  整体删掉,SQL 变成 `FROM accounts WHERE status_until IS NOT NULL AND status_until <= ?`。
- **锚点命中次数**:`1`。
- **红了哪条**:
  ```
  --- FAIL: TestListExpiredOnlyReturnsExpiringStatuses (0.04s)
  --- FAIL: TestListExpiredUsesStatusUntilIndex (0.03s)
  ```
- **红因**:与卡片 §六 M5 写的**一致**:
  ```
  sqlite_test.go: 到期账号数 = 9,想要 3
  sqlite_test.go: 不该出现的账号 id=5 status="in_use" 出现在到期候选里
  ```
  ⇒ **`in_use` 的号被当成到期号**(它的 `status_until` 是租约到期时间)—— 这正是 M5 的要害。
  ⚠️ **额外红了 T2.5**:去掉状态过滤后,查询计划从
  `SEARCH accounts USING INDEX idx_accounts_status_until …` 退化成
  `SCAN accounts`(全表扫)⇒ T2.5 的「不含 `SCAN accounts`」断言一并命中。
  ⇒ **M5 实际红 2 条,卡片只列了 T2.1** —— 这是**多红**,不是红因不符。

### 6.2 M6 —— `status_until <= ?` 改成 `status_until >= ?`

- **改了什么**:`AND status_until IS NOT NULL AND status_until <= ?` ⇒ `… >= ?`。
- **锚点命中次数**:`1`。
- **红了哪条**:
  ```
  --- FAIL: TestListExpiredOnlyReturnsExpiringStatuses (0.03s)
  --- FAIL: TestListExpiredRespectsCutoff (0.02s)
  --- FAIL: TestListExpiredRespectsLimit (0.03s)
  --- FAIL: TestListExpiredOrdersByStatusUntil (0.02s)
  ```
- **红因**:与卡片 §六 M6 写的**一致**:
  ```
  sqlite_test.go: cutoff 之后的账号被列出来了(方向反了)
  ```
  ⇒ **返回的是还没到期的号(方向反了)**。
  ⚠️ 实际红 4 条(卡片只列 T2.2):方向一反,「到期的」全都查不到 ⇒
  T2.1 / T2.3 / T2.4 也一并塌。**多红,红因一致**。

### 6.3 M7 —— `ListExpired` 忽略 `limit`(SQL 里不加 `LIMIT`)

- **改了什么**:把 `if limit > 0 { query += " LIMIT ?"; args = append(args, limit) }` 整块删掉。
  ⚠️ **不是**「把 limit 挪到 Go 侧截」—— 卡片 §六 M7 的备注明确说后者「条数照样对」,
  只有 T2.3 的 SQL 文本断言能抓住;本条要验的是**上限彻底没生效**。
- **锚点命中次数**:`1`。
  ⚠️ 第一版脚本的锚点是 `if limit > 0 {`,**命中 2 次**(`ListCandidates` 里也有)⇒ 脚本**中止**。
  ⇒ 已把锚点改成**带 `ORDER BY status_until` 那行的完整块**(唯一),再跑。
- **红了哪条**:
  ```
  --- FAIL: TestListExpiredRespectsLimit (0.03s)
  ```
- **红因**:与卡片 §六 M7 写的**一致**:
  ```
  sqlite_test.go: limit=2 时返回条数 = 5,想要 2
  sqlite_test.go: 查询串里没有 `LIMIT ?`:SELECT id, email, access_token, …(无 LIMIT)
  sqlite_test.go: 查询参数里没有 limit=2:[cooldown quota_exhausted suspect 1796126400]
  ```
  ⇒ **返回的条数超过 limit ⇒ 上限没生效**;
  ⇒ **白盒断言同时命中**(查询串里没有 `LIMIT ?`、参数里没有 limit)——
  这正是「上限必须在存储侧生效」这条被钉住的地方。

### 6.4 M8 —— `UpdateAccount` 里把额度字段**加回** UPDATE

- **改了什么**:在 UPDATE 里加回 `image_remaining = ?, image_reset_at = ?, quota_checked_at = ?`
  三列及三个参数。
- **锚点命中次数**:`1`。
- **红了哪条**:
  ```
  --- FAIL: TestUpdateAccountDoesNotOverwriteQuota (0.03s)
  ```
  ⚠️ **只红这一条**(与卡片 §六 M8 完全一致)。
- **红因**:与卡片 §六 M8 写的**一致**:
  ```
  sqlite_test.go: image_remaining 变成了 NULL(额度事实被盖掉了)
  sqlite_test.go: image_reset_at = 0001-01-01 00:00:00 +0000 UTC,想要 2026-12-01 14:00:00 +0000 UTC(额度没被盖回旧值)
  sqlite_test.go: quota_checked_at 变成了零值(额度巡检时间被盖掉了)
  ```
  ⇒ **「读-改-写」把额度盖回旧值 ⇒ 额度事实丢失(L13)**。

### 6.5 M9 —— `schema_index.sql` 里不建 `idx_accounts_status_until`

- **改了什么**:把那一行 `CREATE INDEX …` 换成一行注释。
- **锚点命中次数**:`1`。
- **红了哪条**:
  ```
  --- FAIL: TestListExpiredUsesStatusUntilIndex (0.02s)
  ```
  ⚠️ **只红这一条**(与卡片 §六 M9 完全一致)。
- **红因**:与卡片 §六 M9 写的**一致** —— 候选查询退化:
  ```
  sqlite_test.go: 查询计划里没有用到 idx_accounts_status_until:
      SEARCH accounts USING INDEX idx_accounts_status (status=?) | USE TEMP B-TREE FOR ORDER BY
  ```
  ⇒ **退化成只按 `status` 走单列索引 `idx_accounts_status`**,
  `status_until` 的范围条件只能拿到行再过滤 ⇒ DB 侧 O(账号数)。
  ⚠️ **实测的退化形态不是「全表 `SCAN accounts`」**,而是
  `SEARCH accounts USING INDEX idx_accounts_status (status=?)` ——
  因为 `schema_index.sql` 里**还有** `idx_accounts_status(status)` 这条索引可用。
  ⇒ **红因与卡片写的方向一致(退化 ⇒ 不是 O(1) 的那条路),但字面形态不同**;
  T2.5 的两条断言里,命中的是「不含 `idx_accounts_status_until`」那一条。

### 6.6 汇总

| 编号 | 锚点命中 | 红了 | 与卡片 §六 的红因是否一致 |
|---|---|---|---|
| M5 | 1 | T2.1(+T2.5) | ✅ 一致(`in_use` 被当成到期号);**多红 T2.5** |
| M6 | 1 | T2.2(+T2.1/T2.3/T2.4) | ✅ 一致(方向反了);**多红 3 条** |
| M7 | 1 | T2.3 | ✅ 一致(条数超 limit);白盒断言同时命中 |
| M8 | 1 | T2.6 | ✅ 一致(额度被盖回旧值) |
| M9 | 1 | T2.5 | ⚠️ 方向一致,**字面形态不同**(退化成 `idx_accounts_status` 而非全表 `SCAN accounts`) |

⚠️ **五条全部「红因与实现路径自洽」**(硬规则 #13)—— **没有一条是硬凑的**。

---

## 7. 自查发现与顾虑

### 7.1 顾虑 ①(轻微,已处理):卡片 §3.2 的参考实现**在 Go 1.25 下不是 gofmt 干净的**

卡片 §3.2 给的 `ListExpired` 文档注释里有**缩进续行**:

```go
// ⚠️ **in_use 不在其中**:in_use 的 status_until 是**租约到期时间**,
//   把它算进来 ⇒ 正在干活的号会被当成到期号。
```

⚠️ Go 1.19+ 的 `gofmt` 会重排 doc 注释:**缩进的续行被当成代码块**,重排成
`//` + `//\t把它算进来 ⇒ …`。⇒ 卡片说「照抄就能过 `git show :<file> | gofmt -d`」,
在**本仓库的 Go 1.25 上不成立**(实测 `gofmt -d` 非空)。

**处理**:改成**续行与首行齐平**(与 `internal/pool/sqlite/sqlite.go` 里既有的
`UpdateAccount` / `ListCandidates` 注释风格一致)⇒ `gofmt -d` 为空。
⚠️ **逻辑一个字未改**,只改了注释的排版。`store.go` 的接口注释同样处理
(接口里的方法注释 gofmt 本来就不重排,但为了两个文件风格一致,一起改了)。

### 7.2 顾虑 ②(轻微,已记录):M9 的**红因字面形态**与卡片 §六 写的不同

卡片说 M9 会让查询「退化成全表扫」;**实测**退化成
`SEARCH accounts USING INDEX idx_accounts_status (status=?)` ——
因为 `schema_index.sql` 里**还有** `idx_accounts_status(status)` 可用,
用不上 `status_until` 那一列而已。
⇒ **方向一致(不是 O(1) 的那条路),但不是字面的「全表 SCAN accounts」**。
⚠️ **按硬规则 #13,这条作为顾虑交协调方裁定**,不硬凑。
⇒ 顺带说明:这正是 T2.5 **不能**只断言「索引存在」的原因 ——
断言「查询计划里出现 `idx_accounts_status_until`」才能真的抓住退化。

### 7.3 顾虑 ③(轻微,已记录):到期候选查询的排序要**临时 B 树**

实测计划里有 `USE TEMP B-TREE FOR ORDER BY`。
⚠️ 原因:索引是 `(status, status_until)`,而查询要按 `status_until` **全局**排序;
`status IN (三个值)` 跨状态组排序走不了索引顺序 ⇒ SQLite 要临时 B 树排一遍。

⚠️ **本卡不改**(方案 §3.2 的参考实现与卡片 §六 M9 的索引定义都是既定拍板)。
若将来在意 DB 侧的排序代价,可选方向是改成「按状态分组查、再在 Go 侧归并」
或另建 `(status_until, status)` 索引 —— 但那会动到 §3.2 的既定实现,
**留给后续卡**(Task 3 的扫描器是按批取候选,对排序不敏感)。

⚠️ **T2.5 特意没有断言「不含 `USE TEMP B-TREE`」** —— 它是这条查询的固有形态,
不是缺陷;断言它只会让测试变脆而不增加约束力。

### 7.4 自查:几处「顺手确认」

| 检查项 | 结果 |
|---|---|
| `pool.Store` 加方法是否安全 | ✅ 全仓只有 `internal/pool/sqlite` 一个实现;测试 fake(`internal/pool/loader_test.go` 的 `countingStore`、`internal/pool/import_test.go` 的 `txFlagStore`)都**内嵌 `pool.Store`** ⇒ 自动满足 |
| 有没有破 `internal/pool` 不 import `internal/imgapi` 的边界 | ✅ 没有新增任何 import |
| `internal/pool/quota.go`(Task 1)有没有被破坏 | ✅ 一个字未动;`go test ./internal/pool/... -count=1` 全绿 |
| `internal/pool/state.go`(P3-3 已拍板)有没有被动 | ✅ 一个字未动 |
| `internal/pool/sqlite/schema.sql`(表结构)有没有被动 | ✅ 一个字未动(只加了索引) |
| `UpdateAccount` 改动后 `nullInt` 是不是死代码 | ✅ 不是 —— `InsertAccount` 与 `SetQuota` 都还在用 |
| 全仓有没有别的地方依赖「`UpdateAccount` 会写额度」 | ✅ 没有 —— 全仓**没有任何生产代码**调 `UpdateAccount`(只有 `sqlite.go` 的定义与测试);额度只由 `SetQuota` 写(`internal/pool/quota.go` 的 `applyQuota` 走的就是 `SetQuota`) |
| 凭据有没有进代码/测试/注释 | ✅ 没有 —— 测试里的邮箱是 `…@example.com` 占位,token 是 `test-access-token`;错误文本只带账号 id |
| 测试有没有 `time.Sleep` | ✅ 没有 —— 租约到期靠**注入时钟**(`newStoreClocked` + `*clock = …`)推进 |
| 测试有没有访问真实域名 | ✅ 没有 —— 全是本地 SQLite 文件(`t.TempDir()`) |
| 临时辅助工具有没有混进提交 | ✅ 没有 —— `.mutwork/`(变异脚本、pristine 副本、gofmt 辅助)全部**未提交**,且已从工作区删除 |
| 工作区行尾 | ✅ `core.autocrlf=true`:工作区 CRLF、索引 LF;`git show :<file> \| gofmt -d` 三个文件**全为空** |

---

## 8. 提交

```
git add internal/pool/store.go internal/pool/sqlite/sqlite.go \
        internal/pool/sqlite/schema_index.sql internal/pool/sqlite/sqlite_test.go \
        docs/orchestration/reports/P3-10-task2-report.md
git commit -m "feat(pool): 到期候选查询 —— ListExpired 契约、索引与额度写入口径

Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

⚠️ **显式路径**,没有 `git add -A` / `git add .`。
⚠️ **没有 push**(本仓库没有远端;且账本上的 git 历史凭据残留(P0-8 / X-1)尚未获用户拍板)。

### 交给下游的义务(本卡只落地不新增)

- **Task 3(到期扫描器)**:可直接用 `pool.Store.ListExpired(ctx, cutoff, limit)` 与
  `pool.ExpiringStatuses`;⚠️ `cutoff` 是**整数秒**语义(`cutoff.Unix()`),
  扫描器的 1 秒保守余量(`ExpiryGrace`)加在 cutoff 上即可。
- **P4-1(网关)**:⚠️ **`UpdateAccount` 的口径变了**(L13)——
  额度字段**只归 `SetQuota` 管**;任何「读-改-写」账号资料的代码**不必**再带额度字段
  (带了也会被忽略)。
- **P4-x(可观测性)**:⚠️ 恢复时刻**只有一个来源**(`status_until`)⇒ 监控看 `status_until`,
  **不要**看 `image_reset_at`。
