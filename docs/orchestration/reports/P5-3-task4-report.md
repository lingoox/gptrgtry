# P5-3 · Task 4 报告 —— `internal/token/postgres.go` 与 `internal/usage/postgres.go`(+ 共享的 DSN 脱敏小包)

- **执行者**:`impl4`(Task 4)
- **日期**:2026-12-04
- **工作目录**:`D:\lingoox_workspace\gptrgtry\.claude\worktrees\feature+p2-imgapi-fingerprint-templates`(git worktree)
- **需求来源**:`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-4-brief.md`

---

## 0. 一句话结论

**状态:DONE_WITH_CONCERNS** ——
代码、套件接线、共享脱敏包、两条变异自证**全部完成且全绿**;
⚠️ **唯一的 concern 是硬现实**:这台机器上没有 Postgres ⇒
**令牌库与用量库的所有 SQL 一次都没在真实 PG 上执行过**(逐条清单见 §8)。

---

## 1. 交付物清单

| 文件 | 性质 | 做了什么 | 抄了 SQLite 侧的哪些方法 |
|---|---|---|---|
| `internal/pgdsn/pgdsn.go` | **新建** | 三个 Postgres 实现**共用**的 DSN 脱敏小包:`Scrub(dsn, err) error` + `Passwords(dsn) []string`;覆盖四种 DSN 形态 | 抄 `internal/pool/postgres/postgres.go` 里 Task 3 的 `scrubDSN` / `dsnSecrets` / `dsnPassword` / `keywordValuePassword` / `splitDSNFields` / `minScrubPasswordLen`,**并扩了两种形态**(URI query、keyword/value 的判别力) |
| `internal/pgdsn/pgdsn_test.go` | **新建** | 用例 **T53.34** `TestScrub_CoversAllDSNShapes`(离线) | — |
| `internal/token/postgres.go` | **新建** | 令牌库的 Postgres 实现:`OpenPostgres` / `Create` / `GetByHash` / `List` / `Revoke` | 逐字照抄 `internal/token/sqlite.go` 的 `OpenSQLite` 形状 · `Create` · `GetByHash` · `List` · `Revoke`;**复用同包已有的** `scanToken` · `nullableTime` · `normalizeToken` · `normalizeTime` · `isSecretHash`(同一个包,不重复定义) |
| `internal/usage/postgres.go` | **新建** | 用量库的 Postgres 实现:`OpenPostgres` / `Record` / `Summary` / `Events` | 逐字照抄 `internal/usage/sqlite.go` 的 `OpenSQLite` 形状 · `Record` · `Summary` · `Events`;**复用同包已有的** `validate` · `normalizeEvent` · `normalizeTime` |
| `internal/token/token_test.go` | 改 | **只加一个** `t.Run("Postgres 实现", …)`(§5) | 套件的形状(`runStoreSuite`)**一个字都没改** |
| `internal/usage/usage_test.go` | 改 | **只加一个** `TestPostgresStore`(§5) | 套件的形状(`runStoreSuite`)**一个字都没改** |
| `internal/pool/postgres/postgres.go` | 改 | ① 本地脱敏逻辑 → 调用 `internal/pgdsn`;② 修掉两处说错的注释(§4) | **逻辑一行都没改**(只删掉了搬进 `pgdsn` 的重复实现) |
| `docs/orchestration/reports/P5-3-task4-report.md` | **新建** | 本报告 | — |

⚠️ **硬约束自检**:
- `internal/pool/postgres/postgres_test.go` —— **一个字都没改**(用 `git diff --name-only` 验证,见 §11);
- `internal/pool/postgres/schema.sql` / `internal/token/schema.sql` / `internal/usage/schema.sql` —— **一个字都没改**;
- `internal/token/sqlite.go` · `internal/usage/sqlite.go` · `internal/token/memory.go` · `internal/usage/memory.go` —— **一个字都没改**;
- `cmd/**`、`go.mod`、`go.sum` —— **一个字都没改**(pgx 是 Task 3 加的,本轮没动依赖);
- `internal/pool/sqlite/**` · `internal/pool/pooltest/**` · `internal/pool/store.go` · `internal/pool/{refresh,expiry,quota,state,lease}.go` —— **一个字都没改**;
- `outlook.txt` / `gptfree.txt` —— **没碰**(而且它们**根本不在 git 里** ⇒ `git archive` 解出来的副本里也不存在 ⇒ 变异自证没有扩散凭据)。

---

## 2. §3.1 差异清单的逐条落实情况

| # | 差异 | 落在哪个文件哪几行 | 怎么落的 |
|---|---|---|---|
| **1** | 驱动:`modernc.org/sqlite` → pgx 的 stdlib 适配器 | `internal/token/postgres.go:31-32`(import)与 `:42`(`pgDriverName = "pgx"`)、`internal/usage/postgres.go:30`(import)与 `:41`(const) | ⚠️ **const 名不能撞** —— 同包里 SQLite 侧已经叫 `driverName` ⇒ 新的是 `pgDriverName`;`sql.Open(pgDriverName, dsn)`;`pgconn` **具名导入**(要读 SQLSTATE),`stdlib` **空白导入**(只要 init 注册驱动) |
| **2** | 占位符 `?` → `$1 $2 …` | `internal/token/postgres.go`:`Create` L144(`VALUES ($1, $2, $3, $4, $5)`)、`GetByHash` L160(`WHERE secret_hash = $1`)、`List` L174(**无参数**)、`Revoke` L207(`SET revoked_at = $1 WHERE id = $2 AND revoked_at IS NULL`)与 L219(`SELECT COUNT(1) … WHERE id = $1`);`internal/usage/postgres.go`:`Record` L140(`VALUES ($1..$5)`)、`Summary` L154(`WHERE subject = $1`)、`Events` L181(`WHERE subject = $1 AND at >= $2 AND at <= $3`) | ⚠️ **逐条数过编号与参数的一一对应**:`Create` = id/name/secret_hash/created_at/revoked_at;`Revoke` 的 UPDATE = revoked_at/id;`Revoke` 的 COUNT 是**另一条语句** ⇒ 编号**重新从 `$1` 起**;`Events` = subject/lo/hi。⚠️ **两个实现里都没有 IN 列表** ⇒ 没有 Task 3 那个「IN 列表从 `$1` 起编 ⇒ 静默认领 0 条」的坑 |
| **5** | 唯一性冲突:`msqlite.Error` 扩展码 → `pgconn.PgError` 的 `23505` | `internal/token/postgres.go:54`(`pgUniqueViolation` 常量)与 `:238`(`isPGUniqueViolation`) | `errors.As(err, &pe) && pe.Code == "23505"` ⇒ 翻译成**同一个 sentinel** `token.ErrDuplicate`(`fmt.Errorf("%w: %w", ErrDuplicate, …)`);⚠️ **只比 unique_violation** —— NOT NULL / CHECK 冲突不算「令牌已存在」 |
| **6** | `db.SetMaxOpenConns(1)` → **不设上限** | `internal/token/postgres.go:103`、`internal/usage/postgres.go:97`(两处都只有「为什么**不**设」的注释,**没有** `SetMaxOpenConns` 调用) | ⚠️ **照抄 SQLite 版就会踩的坑必须显式避开**:SQLite 侧压到 1 是因为「写是整库串行」,Postgres 天生多连接并发 ⇒ 压到 1 反而废掉并发能力 ⇒ **一行都不写** |
| **8** | `PRAGMA journal_mode(WAL)` / `busy_timeout` → **没有对应物** | 两个文件里**都不存在** | 没有对应的 PRAGMA;替代品是 PG 自己的 WAL + MVCC ⇒ 不写任何东西 |
| **10** | 错误文本里**不许带 DSN** | `internal/token/postgres.go`:每个错误路径都过 `pgdsn.Scrub(s.dsn, err)`(Open/建表/Create/GetByHash/List/Revoke **六处**);`internal/usage/postgres.go`:同样**六处**;`internal/pool/postgres/postgres.go:193-195`(`scrubDSN` → `pgdsn.Scrub`) | ⚠️ **口令与 DSN 一个字都不许进错误文本**;⚠️ `pgdsn.Scrub` **故意不保留 `%w` 链**(包裹会把可能含 DSN 的原始文本又拼回去)⇒ 调用方用 `errors.Is` 判 sentinel 时靠的是**外层**的 `%w`(`ErrDuplicate` / `ErrNotFound` / `ErrInvalidSecretHash` / `ErrInvalidTime` 都还在) |
| **12** | `querier` / `scanner` 接口 → **逐字照抄** | `internal/token/postgres.go`:`scanToken` **直接用** SQLite 侧同包的 `scanner` 接口(不重复定义);`internal/usage/postgres.go`:不用行扫描接口(与 SQLite 侧一样,直接扫 `*sql.Rows`) | ⚠️ **同包已有的一律复用** ⇒ 两套实现的行扫描代码**逐字同一份** ⇒ 不会有「扫描策略漂移」 |

---

## 3. 建表语句(实际用的那两段)与为什么这么写

### 3.1 令牌库(`internal/token/postgres.go` 的 `postgresSchemaStatements`)

```sql
CREATE TABLE IF NOT EXISTS access_token (
  id          TEXT   PRIMARY KEY,
  name        TEXT   NOT NULL,
  secret_hash TEXT   NOT NULL UNIQUE,
  created_at  BIGINT NOT NULL,
  revoked_at  BIGINT
)
```

**为什么这么写**:
- ⚠️ **写在 Go 文件里,不动 `internal/token/schema.sql`** —— 简报 §1 硬约束(SQLite 版的建表语句一个字都不许动)。
- ⚠️ **列与 SQLite 版逐字一致**,只把 `INTEGER` 换成 `BIGINT` —— 时间列是 **UNIX 秒**,SQLite 侧的 `INTEGER` 是 64 位,PG 的 `INTEGER` 只有 32 位 ⇒ 必须 `BIGINT`,否则 2038 年后会溢出。
- ⚠️ **`secret_hash` 保留 `UNIQUE`** —— 它挡「实现写错时重复落库」,而且契约套件要靠它制造「撞哈希 ⇒ `ErrDuplicate`」。
- ⚠️ **`id` 是 `TEXT PRIMARY KEY`** —— 令牌 id 是 `tok_` + hex(调用方给的),**不是自增** ⇒ 所以**用不上 `RETURNING`**(与简报 §3.1 的说明一致)。

### 3.2 用量库(`internal/usage/postgres.go` 的 `postgresSchemaStatements`)

```sql
CREATE TABLE IF NOT EXISTS usage_event (
  id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  at         BIGINT   NOT NULL,
  subject    TEXT     NOT NULL,
  images     INTEGER  NOT NULL,
  ok         INTEGER  NOT NULL,
  error_kind TEXT     NOT NULL
)
```
```sql
CREATE INDEX IF NOT EXISTS usage_event_subject_at ON usage_event (subject, at)
```

**为什么这么写**:
- ⚠️ **`AUTOINCREMENT` → `GENERATED ALWAYS AS IDENTITY`** —— PG 的标准写法;`BIGINT` 与 SQLite 侧的 `INTEGER PRIMARY KEY AUTOINCREMENT`(64 位)对齐。
- ⚠️ **`images` / `ok` 保持 `INTEGER`** —— 张数与 0/1 标志,32 位足够,且与 SQLite 版同型。
- ⚠️ **时间列 `at` 是 `BIGINT`** —— 同上,UNIX 秒 + 64 位。
- ⚠️ **索引 `(subject, at)` 照抄** —— `Summary`(按 subject 过滤)与 `Events`(按 subject + 区间 + `ORDER BY at, id`)都吃这个索引。
- ⚠️ **DDL 一条一条 Exec** —— 两个 `postgresSchemaStatements` 是 `[]string`,`applyPostgresSchema` 逐条 `db.Exec` ⇒ ① 错误能定位到**是哪一条 DDL**;② **不依赖 pgx 的执行模式细节**(0 参数时 pgx 走简单协议、一次能跑多条,但那是实现细节,不该被当成契约)—— 与 `internal/pool/postgres` 的做法保持一致。

---

## 4. §5 的两处注释修正(改后的原文)

### 4.1 「编号必须从 1 开始、严格递增」(M685)

**位置**:`internal/pool/postgres/postgres.go` · `placeholders` 的注释。

**改后原文**:

```go
// ⚠️ **编号必须从 1 开始、严格递增** —— ⚠️ **这是**本项目的约定**,不是 PG 的限制**:
//
//	PostgreSQL **允许**同一个编号被引用多次(例如 `WHERE a=$1 OR b=$1` 是合法 SQL)。
//	本项目**约定不复用**,是为了让离线的编号审计用例(T53.31)一眼看出错位
//	⇒ 真要写复用时,那条用例也得一起改。
```

⚠️ **只改注释,代码没动**(`placeholders` 的函数体一个字都没改)。

### 4.2 `mapWriteError` 附近那条注释的后半句(M686)

**位置**:`internal/pool/postgres/postgres.go` · `uniqueViolationColumn` 的注释(`mapWriteError` 调它)。

**改后原文**:

```go
// ⚠️ **判据一是「全等 / 带 schema 前缀的后缀匹配」,不是子串匹配** ——
//
//	旧实现用 `strings.Contains(name,"email")` ⇒ **邮箱先命中**
//	⇒ 撞的是设备 id / 会话 id 也一律报成 `pool.ErrEmailExists`,
//	**根本走不到 device_id 分支** ⇒ 调用方拿到的错误是错的。
//	同理,将来出现的 `accounts_email_norm_key` 这类约束名
//	也会被**子串匹配**误判成邮箱冲突。
```

⚠️ **只改注释,代码没动**(`uniqueViolationColumn` / `constraintMatches` / `columnFromDetail` 一个字都没改)。

---

## 5. 套件接线

### 5.1 两个 Postgres 分支的**真实输出行**

命令:

```bash
go test ./internal/token/... ./internal/usage/... ./internal/pool/... -count=1 -v
```

真实输出(节选,`internal/pool/**` 的用例全绿,这里只贴与本轮有关的):

```
--- PASS: TestStoreSuite (0.00s)
    --- SKIP: TestStoreSuite/Postgres_实现 (0.00s)
ok  	gptrgtry/internal/token	0.187s
--- PASS: TestMemoryStore (0.00s)
--- PASS: TestSQLiteStore (0.01s)
--- SKIP: TestPostgresStore (0.00s)
ok  	gptrgtry/internal/usage	0.181s
```

⚠️ **是 `SKIP`,不是 `FAIL`** —— 两个分支都在没设 `GOPTRGTRY_TEST_PG_DSN` 时 `t.Skip`。

### 5.2 令牌库:为什么**也**要清表

⚠️ 简报 §6.1 说「令牌库只有一张表、id 是调用方给的 ⇒ 不清理也能跑」——
**我实际核对后发现不清理会假红**,所以**清表了**:

- `internal/token/token_test.go` 的 `runStoreSuite` 是**一串顺序断言**(不是 `t.Run` 子用例),
  `open(t)` **只被调用一次**(第 136 行);
- 里面有断言 `if len(list) != 1 { t.Fatalf("列出了 %d 个令牌,想要 1 个", len(list)) }`(第 168 行)
  ⇒ **上一次跑(或者同一个测试库里别的数据)留下的令牌会让它变成 N 个 ⇒ 假红**。

⇒ 做法:在 Postgres 分支的 `open` 里 `TRUNCATE TABLE access_token`。

### 5.3 用量库:必须清表(简报已点名)

- `internal/usage/usage_test.go` 的 `runStoreSuite` 里**每个子用例都调一次 `newStore(t)`**;
- 用量库的 id 是**自增**的 ⇒ 表里**永远有旧数据** ⇒ 「记一次成功请求」的计数会随子用例累加 ⇒ **假红**。

⇒ 做法:在 Postgres 分支的 `newStore` 里 `TRUNCATE TABLE usage_event RESTART IDENTITY`。
⚠️ `RESTART IDENTITY` 让 id 序列也从头开始 ⇒ 同刻记录的 `ORDER BY at, id` 顺序语义与 SQLite 侧一致。

⚠️ **共同的顾虑**:`TRUNCATE` 需要对表的 **TRUNCATE 权限**(PG 9.5+ 才有 `TRUNCATE`;`RESTART IDENTITY` 需要 PG 10+ 的 identity 列)。
若目标测试库的用户不是表属主 ⇒ 这条会失败 ⇒ 备选是 `DELETE FROM …`(但那样 id 序列不会重置)。
**本机没有 PG,没法实测哪条能跑** —— 见 §8 与 §12。

---

## 6. T53.34(`internal/pgdsn/pgdsn_test.go`)

**函数名**:`TestScrub_CoversAllDSNShapes`(离线,不需要 PG)。

### 6.1 断言清单

| 子用例 | 断言 |
|---|---|
| **URL 形态**(`postgres://u:s3cr3t-pass@h/db`) | ① 错误文本带整个 DSN ⇒ 输出里**没有** DSN 原文、**没有**口令(原样/编码两种形态)、**还有**「连接失败」;② 错误文本**只有口令** ⇒ 输出里**没有**口令、**还有**「认证失败」 |
| **keyword/value 形态**(`host=h user=u password=s3cr3t-pass dbname=db`) | 同上两轮(① 用整个 DSN、② 只用口令) |
| **percent 编码形态**(`postgres://u:p%40ssw0rd@h/db`) | 同上两轮;口令断言**同时**查「编码形态 `p%40ssw0rd`」与「解码形态 `p@ssw0rd`」 |
| **URI query 形态**(`postgres://u@h/db?password=s3cr3t-pass&x=1`) | 同上两轮 |
| **短口令形态**(`postgres://u:a@h/db`) | DSN 原文**一个字都不许出现**;错误消息的其余部分(「syntax error」)**不许被抹掉**(短口令不许把消息打成碎片) |
| **加号不当空格**(`postgres://u:ab+cd@h/db`) | 错误文本里的「无关文本里有 **ab cd**,不该被抹掉」**必须原样保留**(⇒ 口令的 `+` 不许被当空格);同时 DSN 原文**一个字都不许出现** |
| **无关错误原样返回** | 不含 DSN 的错误**原样返回**(「语法错误」一个字都不许变);`Scrub(dsn, nil)` 必须返回 `nil` |
| **Passwords 给全形态** | `Passwords("postgres://u:p%40ss@h/db?password=zzz")` 必须**同时**给出 `p%40ss`、`p@ss`、`zzz` |

⚠️ **断言全部写死** —— 只断言「某串**不出现**」与「某串**还在**」;
**没有**任何「包含 `[口令已隐藏]`」这种依赖具体措辞的断言。

### 6.2 真实输出

```bash
go test ./internal/pgdsn/ -run TestScrub_CoversAllDSNShapes -count=1 -v
```

```
=== RUN   TestScrub_CoversAllDSNShapes
=== RUN   TestScrub_CoversAllDSNShapes/URL_形态
=== RUN   TestScrub_CoversAllDSNShapes/keyword/value_形态
=== RUN   TestScrub_CoversAllDSNShapes/percent_编码形态
=== RUN   TestScrub_CoversAllDSNShapes/URI_query_形态
=== RUN   TestScrub_CoversAllDSNShapes/短口令形态
=== RUN   TestScrub_CoversAllDSNShapes/加号不当空格
=== RUN   TestScrub_CoversAllDSNShapes/无关错误原样返回
=== RUN   TestScrub_CoversAllDSNShapes/Passwords_给全形态
--- PASS: TestScrub_CoversAllDSNShapes (0.00s)
    --- PASS: TestScrub_CoversAllDSNShapes/URL_形态 (0.00s)
    --- PASS: TestScrub_CoversAllDSNShapes/keyword/value_形态 (0.00s)
    --- PASS: TestScrub_CoversAllDSNShapes/percent_编码形态 (0.00s)
    --- PASS: TestScrub_CoversAllDSNShapes/URI_query_形态 (0.00s)
    --- PASS: TestScrub_CoversAllDSNShapes/短口令形态 (0.00s)
    --- PASS: TestScrub_CoversAllDSNShapes/加号不当空格 (0.00s)
    --- PASS: TestScrub_CoversAllDSNShapes/无关错误原样返回 (0.00s)
    --- PASS: TestScrub_CoversAllDSNShapes/Passwords_给全形态 (0.00s)
PASS
ok  	gptrgtry/internal/pgdsn	0.676s
```

---

## 7. 两条变异的证据

⚠️ **纪律**(逐条遵守):
1. 变异**编译得过**(编译失败 = 假红)—— 两条都跑了 `go build ./...` 并通过;
2. 锚点**字面且唯一** —— 命中数 ≠ 1 就中止(两条都是 **1**);
3. 还原**逐字节** —— 用 **pristine 副本**(`cp`)还原并核对 sha1,**没有**用 `git checkout --` / `git restore`;
4. 变异与探针**都在仓库外的干净拷贝**上做 —— `git archive HEAD` 解到 `/tmp/p53mut/pristine`(仓库里的 `internal/**` 一个字节都没被改);
5. 临时目录**用完即删**(`rm -rf /tmp/p53mut`,已删);跑完 `git status --porcelain` **为空**;
6. ⚠️ **行尾**:`git archive` 在这台机器上解出来的是 **LF**(用 `od -c` 核对过)——
   本次的两个锚点都是**单行内的字面量**(不含换行)⇒ 不受 CRLF/LF 差异影响。

**基线 sha1**(`internal/pgdsn/pgdsn.go`):`2b192fcce5ae7c5e600bec78d6d88e8215cc6f4a`

### 7.1 P53-M28 —— 去掉 keyword/value 形态(`password=…`)的支持

| 项 | 内容 |
|---|---|
| **锚点原文** | `strings.CutPrefix(field, "password=")`(在 `internal/pgdsn/pgdsn.go` 的 `keywordValuePassword` 里) |
| **命中数** | **1**(改动前 `grep -c 'strings.CutPrefix(field, "password=")' internal/pgdsn/pgdsn.go` → `1`) |
| **改成了什么** | `strings.CutPrefix(field, "passwd=")` ⇒ **keyword/value 形态再也抠不出口令** |
| **编译** | `go build ./...` ⇒ **通过**(不是编译失败) |
| **红在哪个用例** | `TestScrub_CoversAllDSNShapes/keyword/value_形态` |
| **失败输出行** | `pgdsn_test.go:50: 错误文本里出现了不该出现的串 "s3cr3t-pass":"认证失败: s3cr3t-pass"`(两行:① 用整个 DSN 的那一轮、② 只带口令的那一轮) |
| **别的用例有没有跟着红** | **没有** —— 同一轮输出里 `URL 形态` / `percent 编码形态` / `URI query 形态` / `短口令形态` / `加号不当空格` / `无关错误原样返回` / `Passwords 给全形态` **全部 PASS** |
| **还原** | `cp /tmp/p53mut/pgdsn.go.pristine internal/pgdsn/pgdsn.go` |
| **还原后 sha1** | `2b192fcce5ae7c5e600bec78d6d88e8215cc6f4a`(= 基线,**逐字节一致**) |
| **还原后复跑** | `ok gptrgtry/internal/pgdsn 0.720s` |

完整的失败输出:

```
=== RUN   TestScrub_CoversAllDSNShapes/keyword/value_形态
    pgdsn_test.go:50: 错误文本里出现了不该出现的串 "s3cr3t-pass":"认证失败: s3cr3t-pass"
    pgdsn_test.go:50: 错误文本里出现了不该出现的串 "s3cr3t-pass":"认证失败: s3cr3t-pass"
--- FAIL: TestScrub_CoversAllDSNShapes (0.00s)
    --- FAIL: TestScrub_CoversAllDSNShapes/keyword/value_形态 (0.00s)
FAIL	gptrgtry/internal/pgdsn	0.678s
```

### 7.2 P53-M29 —— 把 `url.PathUnescape` 换回 `url.QueryUnescape`

| 项 | 内容 |
|---|---|
| **锚点原文** | `url.PathUnescape(s)`(在 `internal/pgdsn/pgdsn.go` 的 `decodePassword` 里) |
| **命中数** | **1**(改动前 `grep -c 'url.PathUnescape(s)' internal/pgdsn/pgdsn.go` → `1`) |
| **改成了什么** | `url.QueryUnescape(s)` ⇒ `+` 被当空格 ⇒ 口令 `ab+cd` 解出 `ab cd` ⇒ `ab cd` 被登记成待脱敏口令 |
| **编译** | `go build ./...` ⇒ **通过** |
| **红在哪个用例** | `TestScrub_CoversAllDSNShapes/加号不当空格` |
| **失败输出行** | `pgdsn_test.go:78: 口令里的加号被当成了空格 ⇒ 不相关文本被误抹:"无关文本里有 [口令已隐藏],不该被抹掉"` |
| **别的用例有没有跟着红** | **没有** —— `URL 形态` / `keyword/value 形态` / `percent 编码形态` / `URI query 形态` / `短口令形态` / `无关错误原样返回` / `Passwords 给全形态` **全部 PASS**(percent 形态里没有 `+`,两种解码结果相同) |
| **还原** | `cp /tmp/p53mut/pgdsn.go.pristine internal/pgdsn/pgdsn.go` |
| **还原后 sha1** | `2b192fcce5ae7c5e600bec78d6d88e8215cc6f4a`(= 基线,**逐字节一致**) |
| **还原后复跑** | `ok gptrgtry/internal/pgdsn 0.661s` / `ok gptrgtry/internal/pool/postgres 0.773s` / `ok gptrgtry/internal/token 1.251s` / `ok gptrgtry/internal/usage 1.098s` |

完整的失败输出:

```
=== RUN   TestScrub_CoversAllDSNShapes/加号不当空格
    pgdsn_test.go:78: 口令里的加号被当成了空格 ⇒ 不相关文本被误抹:"无关文本里有 [口令已隐藏],不该被抹掉"
--- FAIL: TestScrub_CoversAllDSNShapes (0.00s)
    --- FAIL: TestScrub_CoversAllDSNShapes/加号不当空格 (0.00s)
FAIL	gptrgtry/internal/pgdsn	0.677s
```

---

## 8. ⚠️ 哪些代码行在真实 Postgres 上从未运行过(**逐条**)

⚠️ **硬现实**:这台机器上**没有 Postgres**(没有 `psql`、没有 `docker`、5432 端口不通)
⇒ **令牌库与用量库的契约套件在 Postgres 上一次都没跑过**(两个分支都 `t.Skip`)
⇒ **下面每一条 SQL 都没有在真实 PG 上执行过一次**。
⚠️ 这与 Task 3 的报告是**同一个缺口**(账本里的 M690)—— **不许含糊、不许编**。

### 8.1 `internal/token/postgres.go` 的 SQL(6 条)

| # | SQL | 所在方法 | 跑过吗 |
|---|---|---|---|
| T1 | `CREATE TABLE IF NOT EXISTS access_token (id TEXT PRIMARY KEY, name TEXT NOT NULL, secret_hash TEXT NOT NULL UNIQUE, created_at BIGINT NOT NULL, revoked_at BIGINT)` | `applyPostgresSchema` | ❌ **从未** |
| T2 | `INSERT INTO access_token (id, name, secret_hash, created_at, revoked_at) VALUES ($1, $2, $3, $4, $5)` | `Create` | ❌ **从未** |
| T3 | `SELECT id, name, secret_hash, created_at, revoked_at FROM access_token WHERE secret_hash = $1` | `GetByHash` | ❌ **从未** |
| T4 | `SELECT id, name, secret_hash, created_at, revoked_at FROM access_token ORDER BY created_at, id` | `List` | ❌ **从未** |
| T5 | `UPDATE access_token SET revoked_at = $1 WHERE id = $2 AND revoked_at IS NULL` | `Revoke` | ❌ **从未** |
| T6 | `SELECT COUNT(1) FROM access_token WHERE id = $1` | `Revoke` | ❌ **从未** |

### 8.2 `internal/usage/postgres.go` 的 SQL(5 条)

| # | SQL | 所在方法 | 跑过吗 |
|---|---|---|---|
| U1 | `CREATE TABLE IF NOT EXISTS usage_event (id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY, at BIGINT NOT NULL, subject TEXT NOT NULL, images INTEGER NOT NULL, ok INTEGER NOT NULL, error_kind TEXT NOT NULL)` | `applyPostgresSchema` | ❌ **从未** |
| U2 | `CREATE INDEX IF NOT EXISTS usage_event_subject_at ON usage_event (subject, at)` | `applyPostgresSchema` | ❌ **从未** |
| U3 | `INSERT INTO usage_event (at, subject, images, ok, error_kind) VALUES ($1, $2, $3, $4, $5)` | `Record` | ❌ **从未** |
| U4 | `SELECT COUNT(*), COALESCE(SUM(ok), 0), COALESCE(SUM(images), 0) FROM usage_event WHERE subject = $1` | `Summary` | ❌ **从未** |
| U5 | `SELECT at, subject, images, ok, error_kind FROM usage_event WHERE subject = $1 AND at >= $2 AND at <= $3 ORDER BY at, id` | `Events` | ❌ **从未** |

### 8.3 套件里的清表 SQL(2 条)

| # | SQL | 所在位置 | 跑过吗 |
|---|---|---|---|
| C1 | `TRUNCATE TABLE access_token` | `internal/token/token_test.go` 的 Postgres 分支 | ❌ **从未** |
| C2 | `TRUNCATE TABLE usage_event RESTART IDENTITY` | `internal/usage/usage_test.go` 的 Postgres 分支 | ❌ **从未** |

### 8.4 其它从未在真实 PG 上跑过的路径

- ⚠️ **连接握手本身**:`sql.Open("pgx", dsn)` → pgx 的连接/认证/TLS 协商 ⇒ **从未**(PG 侧的 `pg_hba`、口令认证、`sslmode` 行为都没被验证过)。
- ⚠️ **`OpenPostgres` 的整条路径**(建表 + 返回)⇒ **从未**。
- ⚠️ **`pgconn.PgError` 的 `Code == "23505"` 判定** ⇒ **从未**(`isPGUniqueViolation` 从未在真实 PG 上被触发过)
  ⇒ **「撞 id / 撞哈希 ⇒ `ErrDuplicate`」这条契约在 PG 上还是纸面契约**。
- ⚠️ **`COALESCE(SUM(ok), 0)` 的返回类型**(`int8`)扫进 `int` ⇒ **从未**验证过 `database/sql` 的转换路径在 PG 上真能走通。
- ⚠️ **`BIGINT` 时间列 ↔ `int64` 的往返**(`time.Unix(...)` / `Unix()`)⇒ **从未**。
- ⚠️ **`GENERATED ALWAYS AS IDENTITY` 的 id 顺序**(= 写入顺序)⇒ **从未**验证过 ⇒ 「同刻记录按写入顺序排」这条**顺序语义**在 PG 上还是纸面契约。
- ⚠️ **并发**:`OpenPostgres` 不设连接数上限 ⇒ 两个节点同时写同一张表的行为 ⇒ **从未**验证过。
- ⚠️ `internal/pool/postgres/postgres.go` 的 SQL ⇒ **同样从未**(Task 3 的缺口,本轮**没有动它的任何 SQL**,只把脱敏逻辑换成了调用 `pgdsn`)。

⇒ **要补这个缺口,需要一台有 PostgreSQL 的机器**:
设 `GOPTRGTRY_TEST_PG_DSN` ⇒ 跑
`go test ./internal/pool/... ./internal/token/... ./internal/usage/... -count=1 -v` ⇒ **契约套件必须全绿**。
（已列入账本的「需要人工介入」清单 P5-3-V。）

---

## 9. 验收命令的真实输出

```bash
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
go build ./...
```

**(无输出 = 通过)**

```bash
go vet ./...
```

**(无输出 = 通过)**

```bash
go test ./... -count=1
```

```
ok  	gptrgtry/cmd/control	3.348s
ok  	gptrgtry/cmd/gateway	6.029s
ok  	gptrgtry/cmd/regtest	0.643s
ok  	gptrgtry/internal/auth	0.277s
ok  	gptrgtry/internal/browserfp	0.732s
ok  	gptrgtry/internal/cliconf	0.726s
ok  	gptrgtry/internal/control	0.767s
ok  	gptrgtry/internal/control/agent	2.192s
ok  	gptrgtry/internal/control/master	2.472s
ok  	gptrgtry/internal/fingerprint	0.682s
ok  	gptrgtry/internal/gateway	0.537s
ok  	gptrgtry/internal/httpclient	0.966s
ok  	gptrgtry/internal/imgapi	1.035s
ok  	gptrgtry/internal/mailbox	1.790s
ok  	gptrgtry/internal/pgdsn	0.680s
ok  	gptrgtry/internal/pkce	0.702s
ok  	gptrgtry/internal/pool	6.388s
ok  	gptrgtry/internal/pool/authrefresh	0.243s
ok  	gptrgtry/internal/pool/errmap	0.782s
ok  	gptrgtry/internal/pool/imgquota	0.278s
ok  	gptrgtry/internal/pool/postgres	0.744s
ok  	gptrgtry/internal/pool/sqlite	3.408s
ok  	gptrgtry/internal/prooftoken	0.679s
ok  	gptrgtry/internal/proxy	0.188s
ok  	gptrgtry/internal/register	0.251s
ok  	gptrgtry/internal/sentinel	0.284s
ok  	gptrgtry/internal/so	0.520s
ok  	gptrgtry/internal/token	1.312s
ok  	gptrgtry/internal/totp	0.428s
ok  	gptrgtry/internal/turnstile	0.683s
ok  	gptrgtry/internal/usage	1.255s
ok  	gptrgtry/internal/util	0.560s
```

**格式自检(看索引,工作区是 CRLF)**:

```bash
git show :internal/pgdsn/pgdsn.go            | gofmt -d   # 空 = 干净
git show :internal/pgdsn/pgdsn_test.go       | gofmt -d   # 空 = 干净
git show :internal/token/postgres.go         | gofmt -d   # 空 = 干净
git show :internal/usage/postgres.go         | gofmt -d   # 空 = 干净
git show :internal/pool/postgres/postgres.go | gofmt -d   # 空 = 干净
```

实测(逐个文件跑,输出全空):

```
clean: internal/pgdsn/pgdsn.go
clean: internal/pgdsn/pgdsn_test.go
clean: internal/token/postgres.go
clean: internal/usage/postgres.go
clean: internal/pool/postgres/postgres.go
clean: internal/token/token_test.go
clean: internal/usage/usage_test.go
```

⚠️ `gofmt -w` **只对 `gofmt -d` 报真实差异的 4 个文件跑过**
(`internal/pgdsn/pgdsn.go` · `internal/token/postgres.go` · `internal/usage/postgres.go` · `internal/pool/postgres/postgres.go`),
**没有**对全仓库跑 `gofmt -w`。

⚠️ **护栏用例**(`internal/pool/postgres/postgres_test.go`,一个字都没改)仍然绿:

```
--- PASS: TestScrubDSN (0.00s)
--- PASS: TestScrubDSN_LeavesUnrelatedError (0.00s)
--- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes (0.00s)
    --- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes/URL_形态 (0.00s)
    --- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes/keyword/value_形态 (0.00s)
    --- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes/percent_编码形态 (0.00s)
    --- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes/短口令形态 (0.00s)
ok  	gptrgtry/internal/pool/postgres	0.202s
```

---

## 10. 提交清单

| 提交 | 内容 |
|---|---|
| `58f50a4` | `feat(pgdsn,token,usage): 抽出共享 DSN 脱敏包 + 令牌库/用量库的 Postgres 实现` —— `internal/pgdsn/{pgdsn.go,pgdsn_test.go}` · `internal/token/postgres.go` · `internal/usage/postgres.go` · `internal/token/token_test.go` · `internal/usage/usage_test.go` · `internal/pool/postgres/postgres.go` |
| `fd6cd8e` | `docs(orchestration): P5-3 Task 4 报告(令牌库/用量库的 Postgres 实现 + 未验证清单)` —— 只含 `docs/orchestration/reports/P5-3-task4-report.md` |

⚠️ 报告**自身**的提交号(`fd6cd8e`)是在提交之后才知道的 ⇒ 由**紧接着的一个补填提交**
(`docs(orchestration): P5-3 Task 4 报告 —— 补填报告自身的提交号`,只改本文件里的这一行)写进来 ——
与 P5-3 Task 3 的先例一致(那个报告也是这么处理的)。

⚠️ 两个提交**都用显式 pathspec**(`git commit --only -F - -- <paths>`),
**没有** `git add -A` / `git commit -a` / `git commit --amend`
⇒ 索引里其它执行者的文件**一个都没被带进来**(见 §11 的 `git diff --name-only`)。
⚠️ **仓库没有远端 ⇒ 没有 push。**
⚠️ 本轮**没有改写任何历史**(P0-8 / X-1 的约束)。

---

## 11. 改动边界自检

```bash
git diff --name-only HEAD~1 HEAD
```

```
internal/pgdsn/pgdsn.go
internal/pgdsn/pgdsn_test.go
internal/pool/postgres/postgres.go
internal/token/postgres.go
internal/token/token_test.go
internal/usage/postgres.go
internal/usage/usage_test.go
```

⇒ **正好是简报 §1 清单里的 7 个文件**(§1 清单里的第 8 个 `docs/orchestration/reports/P5-3-task4-report.md` 在第二个提交里)。

```bash
git status --porcelain
```

```
(空 = 干净)
```

⚠️ 变异自证做完后仓库**一个字节都没被改坏**,临时目录 `/tmp/p53mut` **已删**。

---

## 12. 顾虑

1. 🟡 **最大缺口:所有 PG SQL 从未在真实 PG 上执行过**(§8 逐条列了)——
   这不是代码问题,是**环境问题** ⇒ 需要人工提供一台有 PostgreSQL 的机器(账本里的 P5-3-V)。
   ⇒ **在补上之前,「令牌库/用量库能上 Postgres」这句话只是纸面结论。**
2. 🟡 **`TRUNCATE` 的权限**:清表用的是 `TRUNCATE TABLE …`(+`RESTART IDENTITY`)——
   它需要表属主或 `TRUNCATE` 权限,且 `RESTART IDENTITY` 依赖 PG 10+ 的 identity 列。
   ⚠️ **本机没法实测** ⇒ 若目标库的用户权限不够,Postgres 分支会**在 open 时就失败**。
   备选:改成 `DELETE FROM …`(语义等价,但 id 序列不重置 ⇒ 「同刻按 id 排序」的顺序仍然成立,因为 id 单调递增)。
   **这条我留成 TODO 给拿到 PG 机器的人**:先试 `TRUNCATE`,权限不够就换 `DELETE`。
3. 🟡 **`isPGUniqueViolation` 在真实 PG 上没被触发过** ⇒ 「撞 id / 撞哈希 ⇒ `ErrDuplicate`」在 PG 上还是纸面契约。
   ⚠️ 尤其:PG 的 `unique_violation` 对**主键冲突**与**UNIQUE 冲突**用**同一个 SQLSTATE** ⇒ 两者都会落进 `ErrDuplicate` ——
   这与 SQLite 侧(主键 1555 / UNIQUE 2067,但都归 `ErrDuplicate`)**语义一致** ✅,但没实测过。
4. 🟡 **`COALESCE(SUM(ok), 0)` 的类型**:PG 的 `SUM(int4)` 是 `int8` ⇒ 扫进 `*int` 依赖 `database/sql` 的整型转换 ——
   标准库里支持,但**没在 PG 上实测过**。
5. 🟢 **`pgdsn.Scrub` 故意不保留 `%w` 链** ⇒ 调用方拿到的错误**丢了原始错误类型**
   (例如 `errors.As(err, &pgconn.PgError{})` 会失败)。
   ⚠️ 这是 Task 3 就在的行为(「包裹会把可能含 DSN 的原始文本又拼回去」)⇒ **本轮没有变弱**;
   领域 sentinel(`ErrDuplicate` / `ErrNotFound` / `ErrInvalidSecretHash` / `ErrInvalidTime` / `ErrInvalidEvent`)都还在 ⇒ 调用方的 `errors.Is` 不受影响。
6. 🟢 **短口令(长度 < 4)不参与逐字替换**(账本 M689,简报认可的折中)——
   只保证「DSN 原文不出现」,**不保证**「短口令这个串不出现」⇒ 极端情况下短口令仍可能留在错误文本里。
7. 🟢 **`internal/token/postgres.go` 复用同包的 `scanToken` / `nullableTime` / `normalizeToken`** ——
   ⇒ 这几个函数**是 SQLite 与 Postgres 共用的同一份** ⇒ 行扫描口径**天然一致**;
   但也意味着**改它们会同时影响两个实现**(这是有意的,不是风险)。
8. 🟢 **`created_at` 用的是 `t.CreatedAt.Unix()`(照抄 SQLite 版)** ⇒ 零值时刻会写成 `-62135596800`(公元 1 年)而不是 NULL ——
   **两套实现完全一致** ⇒ 契约套件不失真;但如果将来有人要求「零值 ⇒ NULL」,**两个实现都要一起改**。
9. 🟢 **`internal/pool/postgres/postgres.go` 的既有护栏用例一个字都没改**,
   且 `scrubDSN` 仍然**保留在原处**(只是转发给 `pgdsn.Scrub`)⇒ 调用点与用例都不用动。
   ⚠️ 行为**变强**了两处(多了 URI query 形态、`PathUnescape` 取代 `QueryUnescape`),
   **没有变弱** —— 既有 3 个护栏用例全绿(§9)。
