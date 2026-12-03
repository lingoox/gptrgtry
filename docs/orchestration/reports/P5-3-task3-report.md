# P5-3 · Task 3 实现报告 —— 账号池的 Postgres 实现(`internal/pool/postgres`)

- 卡片:`docs/orchestration/tasks/P5-3.md`(Task 3)
- 简报:`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-3-brief.md`(**唯一需求来源**)
- 抄写源:`internal/pool/sqlite/sqlite.go`(1287 行,已提交、已跑通契约套件)
- 契约:`internal/pool/store.go`(**一个字都没改**)· 契约套件:`internal/pool/pooltest/suite.go`(**一个字都没改**)
- 分支:`worktree-feature+p2-imgapi-fingerprint-templates`(worktree 隔离分支,无远端)
- 状态:**DONE_WITH_CONCERNS**
- 日期:2026-12-04
- 实现提交:`799d1b0` · 报告提交:见文末「提交清单」

---

## 0. 一句话总结

把 `internal/pool/sqlite/sqlite.go` **逐行照抄**成 `internal/pool/postgres/postgres.go`(1386 行),
只改方言(占位符、取 id 的方式、唯一性冲突的判据、连接数上限、DSN 脱敏),
外加 `schema.sql`(逐字照抄简报 §2.1)与 `postgres_test.go`。

⚠️ **本轮最重要的交付信息不是「实现了」,而是「没验证」**:
**这台机器上没有 Postgres** ⇒ **契约套件在 Postgres 上一次都没跑过**(`TestStoreSuite` 直接 `SKIP`)
⇒ **全部 SQL 语句从未在真实 Postgres 上执行过**(逐条列在 §5)。
本轮唯一能自证的是**离线单测**(占位符生成 / schema 拆分 / DSN 脱敏),配套变异 **P53-M24**。

---

## 1. 交付物清单

| 文件 | 动作 | 说明 |
|---|---|---|
| `internal/pool/postgres/schema.sql` | **新建**(41 行) | **逐字照抄简报 §2.1**:1 张 `accounts` 窄表 + 4 个索引。`//go:embed` 读进 Go(`schemaSQL`),**不是** Go 字符串常量 |
| `internal/pool/postgres/postgres.go` | **新建**(1386 行) | `pool.Store` 的 Postgres 实现。抄了 SQLite 侧的**全部**方法:`Store` / `querier` / `Option` / `WithClock` / `Open` / `Close` / `toDBTime` / `fromDBTime` / `nowSec` / `normalizeEmail` / `accountColumns` / `scanAccount` / `scanAccountRows` / `runInTx` / `WithTx` / `errNestedTx` / `getAccountBy` / `getAccountByToken` / `checkAffected` / `nullString` / `nullInt` / `withoutFresh` / `candidateIDs` / `maintenanceCandidateIDs` / `placeholders` / `claimAccount` / `claimMaintenance` / `claimMaintenanceByID` |
| `internal/pool/postgres/postgres_test.go` | **新建**(177 行) | ① 契约套件(**没 DSN 就 `t.Skip`**);② 离线单测:`TestPlaceholders` / `TestPlaceholders_AreDollarNumbered` / `TestSchemaStatements` / `TestSchema_NoExitIPColumn` / `TestScrubDSN` / `TestScrubDSN_LeavesUnrelatedError` |
| `go.mod` / `go.sum` | 改 | 加 `github.com/jackc/pgx/v5 v5.13.0`(+3 个 indirect:`pgpassfile` / `pgservicefile` / `puddle/v2`;+1 个 indirect:`golang.org/x/sync`;`golang.org/x/text` 由 `v0.32.0` 升到 `v0.41.0`) |
| `docs/orchestration/reports/P5-3-task3-report.md` | **新建** | 本报告 |

⚠️ **改动边界自检**(实测输出,提交 `799d1b0`):

```
$ git diff --name-only HEAD~1 HEAD
go.mod
go.sum
internal/pool/postgres/postgres.go
internal/pool/postgres/postgres_test.go
internal/pool/postgres/schema.sql
```

⇒ **只有简报 §1 清单里的文件**。
**`internal/pool/store.go` / `internal/pool/sqlite/**` / `internal/pool/pooltest/**` /
`internal/pool/refresh.go` / `internal/pool/expiry.go` / `internal/pool/quota.go` /
`internal/pool/state.go` / `internal/pool/lease.go` / 既有测试文件 / `cmd/**` / `internal/token/**` /
`internal/usage/**` / `docs/superpowers/**` / `docs/orchestration/tasks/**` 一个字节都没动。**

⚠️ **`go.mod` 的 `golang.org/x/text` 版本被动升了**(`v0.32.0` → `v0.41.0`):
这是 `go get github.com/jackc/pgx/v5@v5.13.0` 的**最小版本选择**结果(pgx v5.13.0 要求 `x/text v0.41.0`),
不是手工改动。`git diff go.mod` 已逐行看过,**没有别的依赖被删改**;`go mod tidy` 后**没有产生多余的依赖行**
(除 pgx 自己的传递依赖外,一行没动)。

⚠️ **`go get`/`go mod tidy` 的过程**:先 `go get github.com/jackc/pgx/v5@latest` → 再 `go mod tidy`。
中间 `go get` 单独抬了 `x/text`,`tidy` 没有再动别的行。

---

## 2. 差异清单(简报 §2.2 的 13 条)的逐条落实

| # | 简报要求 | 落在哪 | 怎么落的 |
|---|---|---|---|
| 1 | 驱动 `modernc.org/sqlite` → **`pgx` + `_ "github.com/jackc/pgx/v5/stdlib"`** | `postgres.go:30-31`(`import`)、`:43`(`const driverName = "pgx"`)、`:99`(`sql.Open(driverName, dsn)`) | **stdlib 适配器**让 `*sql.DB` / `*sql.Tx` 满足既有 `querier` 接缝(`:74-79`)⇒ 存储层结构与 SQLite 侧逐字相同 |
| 2 | 占位符 `?` → **`$1 $2 …`** | `postgres.go:802-811`(`placeholders`) | **唯一的一处方言翻译**;生成 `"$1, $2, $3"`。所有带参数的 SQL 都走它 |
| 3 | `INTEGER PRIMARY KEY AUTOINCREMENT` → **`BIGINT GENERATED ALWAYS AS IDENTITY`** | `schema.sql:12` | 逐字照抄简报 §2.1(并把「IDENTITY 可能复用被删掉的行的 id」这个差别写进注释) |
| 4 | `res.LastInsertId()` → **`INSERT … RETURNING id`** | `postgres.go:382-395` | 插入语句尾加 `RETURNING id`,用 `QueryRowContext(...).Scan(&id)` 取;**没有** `LastInsertId` |
| 5 | `msqlite.Error` 的 `Code()&0xff == 19` → **`pgconn.PgError` 的 `Code == "23505"`** | `postgres.go:51-55`(`pgUniqueViolation`)、`:1371-1386`(`mapWriteError`) | `errors.As(err, &pe) && pe.Code == pgUniqueViolation`;判列用**约束名**(`accounts_email_key` / `accounts_device_id_key` / `accounts_session_id_key`) |
| 6 | `db.SetMaxOpenConns(1)` → **不设上限** | `postgres.go:103-112` | **刻意不调用** `SetMaxOpenConns`;注释写明为什么(SQLite 的写整库串行,Postgres 不是)。⚠️ 事务仍绑定单条连接(`*sql.Tx` 天生如此),`inTx` 那道「事务里再开事务」的守卫**保留** |
| 7 | DSN `file:...` → **`postgres://user:pass@host:5432/db?sslmode=disable`** | `postgres.go:45-49`(`DefaultDSN`) | `DefaultDSN = "postgres://postgres@127.0.0.1:5432/gptrgtry?sslmode=disable"` —— **不带口令**(口令走环境变量)。⚠️ 正式 DSN 由 `GOPTRGTRY_TEST_PG_DSN` 环境变量注入 |
| 8 | `PRAGMA journal_mode(WAL)` / `busy_timeout` → **没有对应物** | 无(整段不落) | Postgres 自己管 WAL 与锁等待;**代码里一条 PRAGMA 都没有** |
| 9 | `_txlock=immediate` → **默认 READ COMMITTED** | 无(整段不落);语义依赖写在 `postgres.go:632-637` 的注释里 | `BeginTx(ctx, nil)` ⇒ 默认 READ COMMITTED ⇒ D3 的「UPDATE 被阻塞后重新求值 WHERE」成立(两个事务抢同一个号时,后到者的守卫在阻塞之后仍有效) |
| 10 | **不许带 DSN** 进错误文本 | `postgres.go:174-209`(`scrubDSN` / `dsnPassword`) | DSN 整体与 DSN 里的口令都会被替换成 `[DSN 已隐藏]` / `[口令已隐藏]`;`Open` 的每个错误出口都过 `scrubDSN`。**离线单测 `TestScrubDSN` 钉住** |
| 11 | `nullString` / `nullInt` / `toDBTime` / `fromDBTime` → **逐字照抄** | `postgres.go:229-241`、`:1342-1355` | 四段代码与 SQLite 侧**逐字相同**(Postgres 有真 NULL,语义一致) |
| 12 | `querier` 接口 → **逐字照抄** | `postgres.go:74-79` | 与 SQLite 侧逐字相同 |
| 13 | `WithClock(func() time.Time)` 选项 → **照抄一个同名同形状的** | `postgres.go:84-90` | **同名** `WithClock`、**同形状** `func(f func() time.Time) Option`;「现在」来自 **Go 的时钟**(不是数据库 `now()`)⇒ 两套实现时间口径不漂移;契约套件的 `pooltest.Clock` 推时钟靠它 |

### 2.1 §2.3「必须逐字照抄的内部件」对照

| 内部件 | Postgres 侧位置 | 与 SQLite 侧的关系 |
|---|---|---|
| `querier` | `:74-79` | 逐字照抄 |
| `toDBTime` / `fromDBTime` | `:229-241` | 逐字照抄 |
| `nullString` / `nullInt` | `:1342-1355` | 逐字照抄 |
| `accountColumns` | `:260-263` | 逐字照抄 |
| `scanAccount` | `:271-306` | 逐字照抄 |
| `getAccountBy` | `:1300-1312` | 逐字照抄(只把 `?` 换成 `$1`) |
| `placeholders(n)` | `:802-811` | **方言翻译点**(唯一) |
| `runInTx` | `:314-338` | 逐字照抄 |
| `withoutFresh` | `:1076-1086` | 逐字照抄 |
| `maintenanceCandidateIDs` | `:759-793` | 逐字照抄(只把 `?` 换成 `$n`;`LIMIT ?` → `LIMIT $n`) |
| `s.nowSec()` | `:245-247` | 逐字照抄 |
| `s.inTx` / `s.q` | `:58-73` | 逐字照抄 |
| `Option` / `WithClock` / `Open` 的形状 | `:82-143` | 同名同形状(方言差异见上表) |

### 2.2 ⚠️ 一处**超出抄写**的必要改动(必须知情)

`internal/pool/sqlite/sqlite.go` 把 `schema.sql` 与 `schema_index.sql` **各一次 `db.Exec`**;
Postgres 侧**不能照抄这一句** —— pgx 的默认执行模式会先 `Prepare` 查询串,而
**Postgres 的准备语句一次只能带一条命令** ⇒ 整段 Exec 会报
`cannot insert multiple commands into a prepared statement` ⇒ **schema 建不出来 ⇒ 整个实现一条 SQL 都跑不了**。

⇒ 落法:`postgres.go:145-170`(`schemaStatements`)**把 schema.sql 拆成一条条单命令**再逐条 Exec。
**离线单测 `TestSchemaStatements` 钉住**(断言恰好 5 条、每条不含分号、首条是建表、4 个索引都在)。

---

## 3. 四个原语的守卫(照抄**已提交的代码**,不是方案文本)

⚠️ 简报 §2.4 明确提醒:方案文档里的旧参考实现只挡 `fresh`;
**已提交的代码里是 `status NOT IN (fresh, in_use)`**(第八轮订正过)⇒ **照抄代码**。

### 3.1 `ClaimForMaintenanceIDs` 的 Postgres 版 SQL(`postgres.go:1056-1060`)

```go
func claimMaintenanceByID(ctx context.Context, q querier, id int64, token string, expires, now time.Time) (bool, error) {
	query := `UPDATE accounts SET lease_token = $1, lease_expires_at = $2, updated_at = $3
WHERE id = $4 AND status NOT IN ($5, $6) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $7)`
	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh), string(pool.StatusInUse), toDBTime(now))
```

### 3.2 与 SQLite 侧**逐字一致**(只差占位符)

SQLite(`internal/pool/sqlite/sqlite.go:965-967`):

```go
	query := `UPDATE accounts SET lease_token = ?, lease_expires_at = ?, updated_at = ?
WHERE id = ? AND status NOT IN (?, ?) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh), string(pool.StatusInUse), toDBTime(now))
```

⇒ **守卫语义逐字一致**:
`status NOT IN (fresh, in_use)` **两个都挡** + 「租约空着或已过期」+ 「已过期用 `<=`」+ 「只更新租约两列,不动 status」。

⚠️ **为什么两个都要挡**(照抄时不能只抄一个):
「永不碰 `in_use`」是第八轮补的 ——
「租约已过期但**还没被回收**」的 `in_use` 号 ⇒「租约已过期」那一半**成立**
⇒ 只挡 `fresh` 的旧守卫会**领走它** ⇒ 归还时清空租约两列
⇒ 该号停在 `in_use` + `lease_expires_at IS NULL`
⇒ `ReclaimExpiredLeases` 要求 `lease_expires_at IS NOT NULL` ⇒ **永远收不回来**
⇒ **号永久退出池子**。

### 3.3 四个原语的守卫一览(Postgres 侧)

| 原语 | 位置 | 守卫 |
|---|---|---|
| `ClaimForMaintenance` / `claimForMaintenance` | `:935-948` / `:1092-1112` | `status IN (给定集合)`(实现层先 `withoutFresh` 去掉 `fresh`)+「租约空着或已过期」 |
| `ClaimForMaintenanceIDs` / `claimMaintenanceByID` | `:1000-1013` / `:1056-1072` | `status NOT IN (fresh, in_use)` +「租约空着或已过期」 |
| `ReleaseMaintenance` | `:1128-1145` | `lease_token = $2`(**只核对令牌,不核对过期**)⇒ 令牌对不上 ⇒ `pool.ErrLeaseLost`(ABA 防护) |
| `SetStatusGuarded` | `:1158-1180` | `id = $5 AND lease_token = $6`;**状态与租约两列在同一条 UPDATE 里改** ⇒ 不存在中间态;**只核对令牌,不核对过期**(契约 T53.14) |

⇒ 与 SQLite 侧的对应方法(`sqlite.go:840` / `:908` / `:1035` / `:1065`)**逐字一致,只差占位符**。

---

## 4. 测试

### 4.1 契约套件(**Postgres 上一次都没跑过 ⇒ SKIP**)

`go test ./internal/pool/postgres/ -count=1 -v` 的**真实输出行**:

```
=== RUN   TestStoreSuite
    postgres_test.go:23: GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过 Postgres 契约套件
--- SKIP: TestStoreSuite (0.00s)
=== RUN   TestPlaceholders
--- PASS: TestPlaceholders (0.00s)
=== RUN   TestPlaceholders_AreDollarNumbered
--- PASS: TestPlaceholders_AreDollarNumbered (0.00s)
=== RUN   TestSchemaStatements
--- PASS: TestSchemaStatements (0.00s)
=== RUN   TestSchema_NoExitIPColumn
--- PASS: TestSchema_NoExitIPColumn (0.00s)
=== RUN   TestScrubDSN
--- PASS: TestScrubDSN (0.00s)
=== RUN   TestScrubDSN_LeavesUnrelatedError
--- PASS: TestScrubDSN_LeavesUnrelatedError (0.00s)
PASS
ok  	gptrgtry/internal/pool/postgres	0.188s
```

`go test ./internal/pool/... -count=1 -v` 里的相关行:

```
--- SKIP: TestStoreSuite (0.00s)
ok  	gptrgtry/internal/pool/postgres	0.113s
ok  	gptrgtry/internal/pool/sqlite	3.650s
```

⇒ Postgres 那几条是 **SKIP**(不是 FAIL,也不是「悄悄没跑」)。

### 4.2 「每个用例看到干净的表」用了什么、为什么

契约套件的 `open` 回调**每次调用都**:`Open(dsn, WithClock(...))` → `TRUNCATE TABLE accounts RESTART IDENTITY`。

**为什么选 TRUNCATE 而不是 DELETE**:

1. 套件会反复插入/认领/归还 ⇒ 残留的行会让后续用例撞 `email` / `device_id` 的唯一约束(**假红**),
   或者让「只该回收一条」这类断言变成**假绿**;
2. `TRUNCATE` 不逐行写日志、比 `DELETE` 快得多;
3. `RESTART IDENTITY` 把 id 序列复位 ⇒ 每个用例的 id 从 1 开始 ⇒
   与 SQLite 侧「每个用例一个全新库」的行为**对齐**(否则 id 跨用例递增,某些「id+9999 不存在」的断言会漂)。

⚠️ **这条路径本轮从未被执行过**(没有 Postgres)⇒ 它本身也在 §5 的「从未运行过」清单里。

### 4.3 验收命令(实测)

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
$ go build ./...          # 通过
$ go vet ./...            # 通过
$ go test ./... -count=1  # exit=0,31 个包全 ok,0 个 FAIL
```

`go test ./... -count=1` 的尾部实测:

```
ok  	gptrgtry/internal/pool	5.742s
ok  	gptrgtry/internal/pool/authrefresh	0.295s
ok  	gptrgtry/internal/pool/errmap	0.803s
ok  	gptrgtry/internal/pool/imgquota	0.332s
ok  	gptrgtry/internal/pool/postgres	0.193s
ok  	gptrgtry/internal/pool/sqlite	3.613s
...（其余包全 ok）
```

⇒ **既有的测试文件一个字都没改,它们仍然是绿的。**

### 4.4 格式(`gofmt` 看**索引**)

```
$ git show :internal/pool/postgres/postgres.go      | gofmt -d   # 空 = 干净
$ git show :internal/pool/postgres/postgres_test.go | gofmt -d   # 空 = 干净
```

⇒ 两条都**无输出**(干净)。

---

## 5. ⚠️⚠️ 哪些代码行在真实 Postgres 上从未运行过(**本轮最重要的交付信息**)

### 5.1 前提

- 这台机器上**没有 Postgres**(没有 `psql` / 没有 `docker` / 5432 端口不通)。
- ⇒ **`TestStoreSuite` 恒 `SKIP`** ⇒ **契约套件在 Postgres 上一次都没跑过**。
- ⇒ **下面每一条 SQL 都从未在真实 Postgres 上执行过一次** ——
  它们只经过了「编译通过」与「人眼对照 SQLite 侧」这两关。
  **语法错、类型推断错、约束名猜错、并发语义错,本轮一个都发现不了。**

### 5.2 逐条清单(`internal/pool/postgres/postgres.go` 的行号)

| # | 行 | 语句 | 从未验证的风险点 |
|---|---|---|---|
| 1 | `schema.sql:12-40` | `CREATE TABLE IF NOT EXISTS accounts (...)` | `GENERATED ALWAYS AS IDENTITY` 语法;`fingerprint_id INTEGER`(32 位)与 SQLite 侧 64 位 `INTEGER` 的**口径差**;内联 `UNIQUE` 生成的**约束名**是不是 `accounts_email_key` / `accounts_device_id_key` / `accounts_session_id_key`(§3 的 `mapWriteError` 判据就靠它) |
| 2 | `schema.sql:44` | `CREATE INDEX IF NOT EXISTS idx_accounts_status ...` | — |
| 3 | `schema.sql:46` | `CREATE INDEX IF NOT EXISTS idx_accounts_status_used ...` | 复合索引列序 ⇒ `ListCandidates` 的 `ORDER BY used_count, id` 能不能走索引 |
| 4 | `schema.sql:48` | `CREATE INDEX IF NOT EXISTS idx_accounts_status_until ...` | `ListExpired` 的「有界」承诺依赖它 |
| 5 | `schema.sql:50` | `CREATE INDEX IF NOT EXISTS idx_accounts_lease ...` | 维护认领的候选查询依赖它 |
| 6 | `:386-393` | `INSERT INTO accounts (...) VALUES ($1..$18) RETURNING id` | 18 个参数与 18 列的对应;`RETURNING id` 的扫描;`BIGINT` id 扫进 `int64` |
| 7 | `:405` | `SELECT <cols> FROM accounts WHERE id = $1` | `id` 是 `BIGINT` ⇒ 参数推断为 `int8` |
| 8 | `:420` | `SELECT <cols> FROM accounts WHERE email = $1` | `TEXT` 参数推断 |
| 9 | `:466-472` | `UPDATE accounts SET access_token=$1 … WHERE id=$10` | `fingerprint_id` 是 `INTEGER`(int4)而我们传的是 Go `int`(=int64)⇒ **pgx 会不会因 int64→int4 溢出/编码而报错** |
| 10 | `:508` | `SELECT <cols> FROM accounts ORDER BY id` | — |
| 11 | `:527-530` | `SELECT <cols> … WHERE status='fresh' ORDER BY used_count ASC, id ASC [LIMIT $1]` | `LIMIT $1` 的参数类型推断(我们传 Go `int` ⇒ int64) |
| 12 | `:560-566` | `SELECT <cols> … WHERE status IN ($1,$2,$3) AND status_until IS NOT NULL AND status_until <= $4 … [LIMIT $5]` | **编号必须严格递增**;`status_until` 是 `BIGINT` |
| 13 | `:591-594` | `SELECT <cols> … WHERE status IN ($1..$N) ORDER BY id [LIMIT $(N+1)]` | 同上 |
| 14 | `:619` | `UPDATE accounts SET access_token=$1, refresh_token=$2, updated_at=$3 WHERE id=$4` | — |
| 15 | `:704-706` | `UPDATE accounts SET status='in_use', status_until=$1, lease_token=$2, lease_expires_at=$3, updated_at=$4 WHERE id=$5 AND status='fresh'` | **D3 的核心**:并发时后到者被阻塞后重新求值 WHERE ⇒ 影响 0 行 |
| 16 | `:725-728` | `SELECT id FROM accounts WHERE status='fresh' [AND id IN ($1..)] ORDER BY id` | — |
| 17 | `:763-773` | `SELECT id FROM accounts WHERE status IN ($1..$N) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $(N+1)) ORDER BY id [LIMIT $(N+2)]` | 编号与参数顺序 |
| 18 | `:847-849` | `UPDATE accounts SET lease_expires_at=$1, status_until=$2, updated_at=$3 WHERE lease_token=$4 AND lease_expires_at IS NOT NULL AND lease_expires_at > $5` | — |
| 19 | `:884-886` | `UPDATE accounts SET status=$1, status_until=$2, lease_token=NULL, lease_expires_at=NULL, updated_at=$3 WHERE lease_token=$4 AND status='in_use'` | ABA 防护(M94) |
| 20 | `:911-913` | `UPDATE accounts SET status='fresh', status_until=NULL, lease_token=NULL, lease_expires_at=NULL, updated_at=$1 WHERE status='in_use' AND lease_expires_at IS NOT NULL AND lease_expires_at <= $2` | 「号永久退出池子」那条链路的另一半 |
| 21 | `:1057-1058` | `UPDATE accounts SET lease_token=$1, lease_expires_at=$2, updated_at=$3 WHERE id=$4 AND status NOT IN ($5,$6) AND (… <= $7)` | **第八轮订正的那条守卫**(见 §3) |
| 22 | `:1096-1097` | `UPDATE accounts SET lease_token=$1, lease_expires_at=$2, updated_at=$3 WHERE id=$4 AND status IN ($5..) AND (… <= $(N+5))` | 编号:4 个固定 + N 个状态 + 1 个时间 |
| 23 | `:1131-1132` | `UPDATE accounts SET lease_token=NULL, lease_expires_at=NULL, updated_at=$1 WHERE lease_token=$2` | — |
| 24 | `:1164-1166` | `UPDATE accounts SET status=$1, status_until=$2, last_error=$3, updated_at=$4, lease_token=NULL, lease_expires_at=NULL WHERE id=$5 AND lease_token=$6` | — |
| 25 | `:1201-1204` | `UPDATE accounts SET status=$1, status_until=$2, last_error=$3, updated_at=$4, lease_token = CASE WHEN $5 <> 'in_use' THEN NULL ELSE lease_token END, lease_expires_at = CASE WHEN $6 <> 'in_use' THEN NULL ELSE lease_expires_at END WHERE id=$7` | ⚠️ **`$5`/`$6` 的类型推断**:未声明类型的参数与文本字面量比较 ⇒ 期望解析成 `text`;**若 PG 报 "could not determine data type of parameter"**,`SetStatus` 会全挂(⇒ M82 的语义就废了) |
| 26 | `:1246` | `UPDATE accounts SET forbidden_count = forbidden_count + 1, updated_at=$1 WHERE id=$2` | — |
| 27 | `:1256` | `SELECT forbidden_count FROM accounts WHERE id=$1` | `INTEGER` → Go `int` 的扫描 |
| 28 | `:1267` | `UPDATE accounts SET used_count = used_count + 1, updated_at=$1 WHERE id=$2` | — |
| 29 | `:1287-1288` | `UPDATE accounts SET image_remaining=$1, image_reset_at=$2, quota_checked_at=$3, updated_at=$4 WHERE id=$5` | ⚠️ **`nil` 落成 SQL NULL**(「额度未知」≠「额度用完」)—— 契约 T53.2 钉的就是它 |
| 30 | `:1301` | `SELECT <cols> FROM accounts WHERE id = $1` | — |
| 31 | `:1314` | `SELECT <cols> FROM accounts WHERE lease_token = $1` | — |
| 32 | `postgres_test.go:38` | `TRUNCATE TABLE accounts RESTART IDENTITY` | 契约套件的「干净表」前提;`RESTART IDENTITY` 要 PG ≥ 9.4 |

### 5.3 「没跑过」的**行为**(不只是 SQL)

| 行为 | 从未验证的原因 / 风险 |
|---|---|
| **并发领号互斥**(契约 T53.3) | 依赖 READ COMMITTED 下「UPDATE 阻塞后重新求值 WHERE」⇒ 后到者影响 0 行。**本轮一次都没跑过** |
| **并发维护认领互斥**(契约 T53.7) | 同上;三个号各被认领一次 |
| **事务回滚**(契约 T53.10) | `runInTx` 的 `defer tx.Rollback()` 与 pgx 事务语义 |
| **事务内复用外层事务** | `WithTx` 回调里拿到的 Store 用的是 `tx` 这个 querier;pgx 事务里再开事务的行为 |
| **`RETURNING id` + 唯一性冲突的错误翻译** | 重复邮箱 ⇒ 必须是 `pool.ErrEmailExists`;设备/会话 id ⇒ 专属文案。**判据是约束名**(§5.2 第 1 条)—— 约束名猜错 ⇒ 全部退化成通用文案 |
| **`time` 列的往返** | `BIGINT` 存 UNIX 秒 ⇒ 读回来 `time.Unix(...).UTC()`;截断到秒的口径 |
| **`sql.NullString` / `sql.NullInt64` 的扫描** | pgx 的 stdlib 驱动把 TEXT 交成 `string` 还是 `[]byte` ⇒ 决定 `scanAccount` 的 `convertAssign` 走哪条路 |

---

## 6. 变异自证 P53-M24

### 6.1 纪律核对

| 纪律 | 落实 |
|---|---|
| 变异必须**编译得过** | ✅ `go build ./...` 在变异副本上实测 **BUILD OK** ⇒ 不是「编译失败」造成的假红 |
| 锚点必须**字面且唯一** | ✅ 锚点 `parts = append(parts, "$"+fmt.Sprint(i))` 的命中数 = **1**(`grep -c` 实测) |
| 还原必须**逐字节** | ✅ 用 **pristine 副本**(`git archive HEAD` 的第二份解压)覆盖回来,**没有**用 `git checkout --` / `git restore` |
| 必须在**仓库外的干净拷贝**上做 | ✅ 目录 `$HOME/p53m24-mutation/{mut,pristine}`(两份都由 `git archive HEAD` 解出),**仓库里的 `internal/**` 一个字节都没被改**(`git status --porcelain` 全程为空) |
| 临时目录用完即删 | ✅ 跑完 `rm -rf` 删干净 |

### 6.2 锚点与改动

**锚点原文**(`postgres.go:806-810`,命中数 = 1):

```go
	parts := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		parts = append(parts, "$"+fmt.Sprint(i))
	}
	return strings.Join(parts, ", ")
```

**改成了**(照抄 SQLite 版的写法 —— 生成 `?`、逗号后面不留空格):

```go
	parts := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		parts = append(parts, "?")
	}
	return strings.Join(parts, ",")
```

### 6.3 红在指定用例上(实测输出)

```
$ cd $HOME/p53m24-mutation/mut && go build ./...
BUILD OK(编译得过 ⇒ 不是假红)

$ go test ./internal/pool/postgres/ -count=1 -v
=== RUN   TestStoreSuite
    postgres_test.go:23: GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过 Postgres 契约套件
--- SKIP: TestStoreSuite (0.00s)
=== RUN   TestPlaceholders
    postgres_test.go:73: placeholders(1) = "?",想要 "$1"
    postgres_test.go:73: placeholders(2) = "?,?",想要 "$1, $2"
    postgres_test.go:73: placeholders(3) = "?,?,?",想要 "$1, $2, $3"
    postgres_test.go:73: placeholders(18) = "?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?",想要 "$1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18"
--- FAIL: TestPlaceholders (0.00s)
=== RUN   TestPlaceholders_AreDollarNumbered
    postgres_test.go:85: 占位符里出现了 SQLite 风格的 `?`:"?,?,?,?,?"
    postgres_test.go:88: 占位符没有从 $1 开始:"?,?,?,?,?"
--- FAIL: TestPlaceholders_AreDollarNumbered (0.00s)
=== RUN   TestSchemaStatements
--- PASS: TestSchemaStatements (0.00s)
=== RUN   TestSchema_NoExitIPColumn
--- PASS: TestSchema_NoExitIPColumn (0.00s)
=== RUN   TestScrubDSN
--- PASS: TestScrubDSN (0.00s)
=== RUN   TestScrubDSN_LeavesUnrelatedError
--- PASS: TestScrubDSN_LeavesUnrelatedError (0.00s)
FAIL
FAIL	gptrgtry/internal/pool/postgres	0.650s
FAIL
```

⇒ **红在指定的用例 `TestPlaceholders` 上**。

⚠️ **别的用例也跟着红了(如实写,不瞒)**:
`TestPlaceholders_AreDollarNumbered` **也红了** —— 这是**有意为之**:
它是同一个函数的「反向牙」(只断言「$1, $2, $3」的话,一个把 `?` 混在中间的输出也能蒙混过关)
⇒ **两个用例盯的是同一个被变异点**,不是两个独立的缺陷。

⚠️ **没有别的包跟着红**:变异副本上的 `go test ./... -count=1` 实测,只有
`gptrgtry/internal/pool/postgres` 一个包 FAIL,其余 31 个包全 ok。

### 6.4 还原与 sha1 核对

```
$ cp $HOME/p53m24-mutation/pristine/internal/pool/postgres/postgres.go \
     $HOME/p53m24-mutation/mut/internal/pool/postgres/postgres.go

$ sha1sum $HOME/p53m24-mutation/mut/internal/pool/postgres/postgres.go \
          $HOME/p53m24-mutation/pristine/internal/pool/postgres/postgres.go
b91055d248265b430d52ed8e16f4f26d41cd858f */c/Users/admin/p53m24-mutation/mut/internal/pool/postgres/postgres.go
b91055d248265b430d52ed8e16f4f26d41cd858f */c/Users/admin/p53m24-mutation/pristine/internal/pool/postgres/postgres.go
```

⇒ **还原后与 pristine 副本逐字节一致**(sha1 相同)。
(注:临时副本里的文件是 CRLF —— `git archive` 按 `core.autocrlf` 转换过 —— 所以它的 sha1 与
`git show 799d1b0:…`(LF blob)的 `498afafe2458b6b36fc22220a3491c83ff19751e` 不同;
**两份副本之间一致**才是本条纪律要证明的。)

还原后重跑:

```
$ go test ./internal/pool/postgres/ -count=1
ok  	gptrgtry/internal/pool/postgres	0.195s
```

⇒ **仓库里 `internal/pool/postgres/postgres.go` 的 sha1 = `498afafe2458b6b36fc22220a3491c83ff19751e`,
与提交 `799d1b0` 的 blob 一致 ⇒ 仓库一个字节都没被改坏。**

---

## 7. 其它变异:**没做,缺 Postgres**(如实写,不许编)

| 变异 | 状态 | 原因 |
|---|---|---|
| **P53-M9** | **没做,缺 Postgres** | 需要在真实 Postgres 上把「维护认领的守卫」改坏,再由契约套件的 T53.5 / T53.9 抓住 ⇒ 本机没有 Postgres,套件恒 `SKIP` ⇒ **做不了** |
| **P53-M10** | **没做,缺 Postgres** | 同上(依赖契约套件在 Postgres 上真跑) |
| **Postgres 侧 P53-M1 变体** | **没做,缺 Postgres** | 同上 |
| **P53-M24** | ✅ **做完**(见 §6) | 变异点是**纯函数** `placeholders(n)` ⇒ 离线可验 |

⇒ 本轮**只完成了一条**变异自证。它覆盖的是「方言翻译点」,
**覆盖不到**任何一条真 SQL(那需要真实 Postgres)。

---

## 8. 顾虑(哪些我不确定、为什么)

1. **🔴 全部 SQL 都从未在真实 Postgres 上执行过**(§5)。这是本轮最大的缺口,不是我能在本机补上的。
   **建议 Task 5 接线前先起一个 Postgres 把契约套件跑一遍** —— 否则「跨节点共享」这个本卡的核心目标
   仍然只是「照抄得像」,不是「验过」。
2. **🟠 `SetStatus` 里 `CASE WHEN $5 <> 'in_use'` 的参数类型推断**(§5.2 第 25 条):
   未声明类型的参数与文本字面量比较,PG 期望解析成 `text`;我判断它会成功,
   **但没有实机验证**。若失败,`SetStatus` 全挂 ⇒ M82(离开 in_use 清租约)与 M94(只认 in_use)的语义同时失守。
   ⇒ 真机验证时**第一件该验的就是它**。
3. **🟠 `mapWriteError` 靠**约束名**判列**(`accounts_email_key` 等)**:这是 Postgres 对内联 `UNIQUE` 的默认命名,
   但它**不是规范承诺**(改名、加 schema 前缀都会变)。⇒ 一旦判错,重复邮箱会退化成通用文案
   ⇒ 契约 T53.1 的 `ErrEmailExists` 会红。**更稳的做法**是在 `schema.sql` 里给三个约束**显式命名**,
   但简报 §2.1 要求 `schema.sql` **逐字照抄** ⇒ 本轮**没有**改 ⇒ 留作顾虑与后续建议。
4. **🟠 `fingerprint_id INTEGER` 是 32 位**(Postgres 的 `INTEGER`),而 SQLite 侧的 `INTEGER` 是 64 位。
   schema 逐字照抄 ⇒ 没改。当前 `fingerprint_id` 只是 browserfp 模板库的小整数,不影响;
   但**两套实现的口径确实不同**(与时间列「必须同口径」的纪律不一致)⇒ 记在这里。
5. **🟡 `fingerprint_id` / `forbidden_count` / `used_count` / `image_remaining` 是 `int4`,
   而我们传的是 Go `int`(driver 层转成 `int64`)**:pgx 会按服务端给的参数 OID 编码,int64→int4 有溢出检查
   ⇒ 正常值不会炸,但**这一层转换本轮没在真机上跑过**。
6. **🟡 `schemaStatements` 的拆句是「去行注释 + 按分号拆」**:对本包自己的 schema.sql 是确定的,
   但它是**运行时**解析 SQL 文本 —— 将来 schema.sql 里若出现字符串字面量里的分号或 `--`,拆句就会出错。
   ⇒ 更稳的做法是显式命名约束 + 一条语句一个文件(或用 `pgx.Conn` 的简单协议),但那会偏离「逐字照抄」。
7. **🟡 `scrubDSN` 会对错误文本做字符串替换**:它可能把错误信息里**恰好包含口令子串**的正常文本也替换掉
   (误伤)。概率极低(口令是随机的),但它不是「精确摘除」。
8. **🟡 `DefaultDSN` 里没有口令**:单机开发时 `postgres://postgres@127.0.0.1:5432/gptrgtry?sslmode=disable`
   能不能连上取决于本机 pg_hba;正式环境的 DSN 走环境变量 / 运维配置。
9. **🟡 `pooltest.Clock` 的 `Advance` 改的是 Go 侧的时钟闭包**,Postgres 侧的时间列也是 Go 侧算出来的
   (不是数据库 `now()`)⇒ 两套实现时间口径一致(差异第 13 条的落点)⇒ 但这也意味着
   **「数据库时钟」与「实现时钟」的偏差在本实现里不存在** ⇒ 真实部署里多节点的时钟偏差
   (NTP 漂移)会直接影响租约到期判定 —— **这是设计上的选择,不是缺陷**,但运维要知道。

---

## 9. 提交清单

| 提交 | 内容 |
|---|---|
| `799d1b0` | `feat(pool): 账号池的 Postgres 实现(pool.Store 的跨节点版本)` —— `internal/pool/postgres/{schema.sql,postgres.go,postgres_test.go}` + `go.mod` + `go.sum` |
| (本报告的提交号见下) | `docs(orchestration): P5-3 Task 3 报告(Postgres 实现 + 未验证清单)` —— 只含 `docs/orchestration/reports/P5-3-task3-report.md` |

⚠️ 两个提交**都用显式 pathspec**(`git commit --only -F - -- <paths>`),
**没有** `git add -A` / `git commit -a` / `git commit --amend`
⇒ 索引里其它执行者的文件**一个都没被带进来**(见 §1 的 `git diff --name-only HEAD~1 HEAD`)。
⚠️ **仓库没有远端 ⇒ 没有 push。**

⚠️ 本工作区的 `core.autocrlf=true`:新加的 3 个文件在**索引里是 LF**
(`git show :internal/pool/postgres/postgres.go | gofmt -d` 全空)⇒ 与仓库其它文件一致,没有引入行尾噪声。
