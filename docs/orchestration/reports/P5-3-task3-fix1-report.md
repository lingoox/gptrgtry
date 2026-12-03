# P5-3 · Task 3 · 修复轮 1/5 —— 交付报告

> 执行者:`impl3` · 日期:2026-12-04
> 需求:`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-3-fix1-brief.md`
> 上游:Task 3 评审 `review6` 结论 **规格 ❌ · 质量 需要修改(1 Critical + 4 Important)** ⇒ 本轮修 5 条(C-1 / I-1 / I-2+Minor1 / I-3+Minor6 / I-5)。

---

## 0. 提交号与改动边界

| 提交 | SHA | 内容 |
|---|---|---|
| 提交 1(实现 + 测试) | `aad6c37` | `internal/pool/postgres/postgres.go` + `internal/pool/postgres/postgres_test.go` |
| 提交 2(本报告) | `dbe36a4` | `docs/orchestration/reports/P5-3-task3-fix1-report.md` —— 只含本文件 |
| 提交 3(补填) | (本文件最后那次提交的号见下) | 只改本文件的**一行**(把 `dbe36a4` 填进上表)—— 提交号**自引用**,写报告时还不存在 |

⚠️ **提交号是自引用的**:本文件自己的提交号在写这份报告时还不存在
⇒ 用 `git log --oneline -1 -- docs/orchestration/reports/P5-3-task3-fix1-report.md` 查最后一个。
⚠️ **提交 3 只为把提交 2 的号补进报告**,内容只有一行,不改任何结论。
⚠️ 两个提交**都用显式 pathspec**(`git commit --only -F - -- <paths>`),
**没有** `git add -A` / `git commit -a` / `git commit --amend`
⇒ 索引里其它执行者的文件**一个都没被带进来**(见 §0.1 的 `git diff --name-only`)。

### 0.1 边界自检(真实输出)

```
$ git diff --name-only HEAD~1 HEAD
internal/pool/postgres/postgres.go
internal/pool/postgres/postgres_test.go
```

⇒ 只有简报 §6 允许清单里的**实现 + 测试**两个文件(报告是提交 2,单独提交)。

```
$ git show HEAD~1:internal/pool/postgres/schema.sql | sha1sum
1aee755224d34482f94d49bb5899159bc519bf52 *-
$ git show HEAD:internal/pool/postgres/schema.sql | sha1sum
1aee755224d34482f94d49bb5899159bc519bf52 *-
```

⇒ **`schema.sql` 一个字节都没动**(与上一轮提交完全一致)。

未触碰(简报 §6「不许改」清单):`internal/pool/sqlite/**`、`internal/pool/pooltest/**`、
`internal/pool/store.go`、`internal/pool/{refresh,expiry,quota,state,lease}.go`、
`internal/pool/*_test.go`、`internal/token/**`、`internal/usage/**`、`cmd/**`、
`go.mod`、`go.sum`、`docs/superpowers/**`、`docs/orchestration/tasks/**`、
`docs/orchestration/deferred-minors.md`。

---

## 1. F-1(Critical · C-1)`claimMaintenance` 的占位符编号错位 —— 已收口

### 1.1 改在哪

| 位置(提交后行号) | 改法 |
|---|---|
| `internal/pool/postgres/postgres.go:892-894` | `placeholders(n)` 改为**委托**给 `placeholdersFrom(1, n)`(行为不变,现有调用点一个都没改) |
| `internal/pool/postgres/postgres.go:896-918` | **新增** `placeholdersFrom(start, n int) string` —— 生成**从 start 起编号**的 n 个占位串 |
| `internal/pool/postgres/postgres.go:1200-1208` | `claimMaintenance` 的 doc 注释:把「IN 列表的编号从 $5 起」以及**写错的后果**写死 |
| `internal/pool/postgres/postgres.go:1214` | IN 列表从 `placeholders(len(statuses))` 改成 **`placeholdersFrom(5, len(statuses))`** |

尾参 `$(len(statuses)+5)`(`postgres.go:1215`)**没有改** —— 简报 §1.3 明确它本来就是对的。

### 1.2 为什么加「起始编号」而不是直接改调用点

- Postgres 的占位符编号是**整条语句里连续的**,不是「每个 IN 列表各自从 1 开始」。
- `claimMaintenance` 的语句前面已经用掉了 `$1`(lease_token)、`$2`(lease_expires_at)、
  `$3`(updated_at)、`$4`(id)⇒ 状态值在参数表里的位置是 `$5 … $(4+N)`。
- 如果只在调用点手写 `"$5, $6, …"`,就得把「参数表顺序」和「SQL 里的编号」**两处手工对齐**
  ⇒ 下次改参数顺序就会再次错位,而且**编译器不会报错**(SQL 是字符串)。
- `placeholdersFrom(start, n)` 把「这段列表从第几个开始」变成**函数的参数**
  ⇒ 编号与参数表位置的对应关系变成**可推算的**,而不是靠人肉数。
- 同时保留 `placeholders(n)` 作为 `placeholdersFrom(1, n)` 的别名 ⇒ **其余 20+ 个调用点一个都不许动**
  这条简报约束被机械地满足了(见 §1.4 的边界说明)。

### 1.3 钉住它的用例

- **T53.31** `TestPlaceholderNumberingIsContiguousAndUnique`
  (`internal/pool/postgres/postgres_test.go:401`):抓**每一个** SQL 构造点的真实 SQL + 参数,
  断言被引用的 `$n` 集合 == `{1..len(args)}` 且**没有 `$n` 被引用两次**。
  ⇒ `claimMaintenance` 的 N=1 / N=3 两个子用例都在里面。
- **T53.31 之外**另加一条更贴题的 **T53.31b** `TestClaimMaintenance_PlaceholderNumberingIsFiveBased`
  (`postgres_test.go:574`):把 `status IN ($5)` / `status IN ($5, $6, $7)` 与**参数顺序**
  (token, expires, now, id, statuses…, now)逐字钉死。
  ⇒ 这条是 P53-M25 变异时**跟着一起变红**的第二道牙。

### 1.4 其它调用点没动的证明

```
$ grep -n "placeholders(" internal/pool/postgres/postgres.go
```

除 `claimMaintenance` 外,其余调用点全部仍写作 `placeholders(n)`(从 `$1` 起编,本来就是对的);
`claimMaintenanceByID` 的 `fresh`/`in_use` 两个字面量占位符 `$5`/`$6`(`postgres.go:1163` 附近)
**没有动**(简报 §1.3:「它已经是对的」)。

---

## 2. F-2(Important · I-1)T53.31 离线编号审计 —— 已补上

### 2.1 harness(全部离线,不依赖 Postgres)

`internal/pool/postgres/postgres_test.go:192-399`:

| 构件 | 位置 | 作用 |
|---|---|---|
| `recordedSQL` | `:192` | 记一条 SQL + 它的 args |
| `fakeQuerier` | `:209` | 实现 `querier` 接口;`ExecContext` 把 query+args 记下来并返回假 `sql.Result`(`RowsAffected` → 0) |
| `auditDriver`/`auditConn`/`auditRows` | `:243-281` | 一个**最小的 `database/sql/driver` 假驱动** |
| `auditDB` | `:295` | 注册名 `gptrgtry_postgres_audit` 的假 `*sql.DB` |
| `placeholderRefs` | `:312` | 用 `regexp` 抽出 SQL 里全部 `$n` |
| `auditSQL` | `:354` | **两条写死的断言** |
| `auditStore` | `:386` | 造一个 `inTx=true` 的 `Store`,让各原语直接打到假 querier 上 |

⚠️ **为什么需要 `auditDriver`**:`&sql.Rows{}` / `&sql.Row{}` 在 `database/sql` 包外**不能合法构造**
(`Row.Scan` 会 `defer r.rows.Close()` ⇒ 对 nil `rows` 直接 panic)⇒ 走 `QueryContext`/`QueryRowContext`
的那几条 SQL 需要一个能回**合法空结果集**的驱动。
**没有加任何新依赖** —— 用的是标准库 `database/sql/driver`。

### 2.2 断言清单(两条,都写死)

`auditSQL`(`postgres_test.go:354-384`):

1. **编号集合 == `{1, 2, …, len(args)}`** —— 不多、不少、不缺
   (`maps.Equal(want, got)`,不等就 `t.Errorf` 并把编号集合与真实 SQL 一起打出来);
2. **没有同一个 `$n` 被引用两次**(参数复用)—— 逐个编号查 `counts[n] > 1`。

⚠️ 第 1 条是 F-1 的牙(编号撞车 ⇒ 参数表里**多一个没被引用的值、少一个被引用的值** ⇒ 集合对不上);
第 2 条是同一件事的另一面(同一个编号被引用两次 ⇒ Postgres 拒绝或把同一个参数绑到两处)。

### 2.3 覆盖范围(34 个子用例,真实输出)

```
--- PASS: TestPlaceholderNumberingIsContiguousAndUnique (0.00s)
    --- PASS: .../InsertAccount
    --- PASS: .../InsertAccount_带额度与代理
    --- PASS: .../GetAccount
    --- PASS: .../GetAccountByEmail
    --- PASS: .../UpdateAccount
    --- PASS: .../ListAccounts
    --- PASS: .../ListCandidates_不限
    --- PASS: .../ListCandidates_有界
    --- PASS: .../ListExpired_不限
    --- PASS: .../ListExpired_有界
    --- PASS: .../ListByStatus_单状态
    --- PASS: .../ListByStatus_三状态
    --- PASS: .../SetTokens
    --- PASS: .../AcquireLease
    --- PASS: .../RenewLease
    --- PASS: .../ReleaseLease
    --- PASS: .../ReclaimExpiredLeases
    --- PASS: .../ClaimForMaintenance_单状态
    --- PASS: .../ClaimForMaintenance_三状态
    --- PASS: .../ClaimForMaintenanceIDs
    --- PASS: .../ReleaseMaintenance
    --- PASS: .../SetStatusGuarded
    --- PASS: .../SetStatus
    --- PASS: .../IncrementForbidden
    --- PASS: .../IncrementUsed
    --- PASS: .../SetQuota
    --- PASS: .../claimAccount
    --- PASS: .../candidateIDs_不限
    --- PASS: .../candidateIDs_三个
    --- PASS: .../maintenanceCandidateIDs_单状态不限
    --- PASS: .../maintenanceCandidateIDs_三状态有界
    --- PASS: .../claimMaintenance_单状态
    --- PASS: .../claimMaintenance_三状态
    --- PASS: .../claimMaintenanceByID
```

⇒ 简报 §2.2 点名的入口(`InsertAccount` / `UpdateAccount` / `SetTokens` / `AcquireLease` /
`RenewLease` / `ReleaseLease` / `ReclaimExpiredLeases` / `ClaimForMaintenance` /
`ClaimForMaintenanceIDs` / `ReleaseMaintenance` / `SetStatusGuarded` / `SetStatus` /
`IncrementForbidden` / `IncrementUsed` / `SetQuota` + 内部 helper `claimAccount` /
`candidateIDs` / `maintenanceCandidateIDs` / `claimMaintenance` / `claimMaintenanceByID`)
**全部覆盖**,并且凡有「数量参数」的入口都跑了**两种规模**(不限/有界、单状态/三状态、空/三个 id)。

⚠️ **N=1 与 N=3 都覆盖**:`ClaimForMaintenance_单状态` / `ClaimForMaintenance_三状态` /
`claimMaintenance_单状态` / `claimMaintenance_三状态` / `ListByStatus_单状态` / `ListByStatus_三状态` /
`maintenanceCandidateIDs_单状态不限` / `maintenanceCandidateIDs_三状态有界`。

### 2.4 「把修法退回 ⇒ 用例变红」的自我验证

这就是 §6 的 **P53-M25** 变异(在 `git archive HEAD` 的干净拷贝上做)。真实输出见 §6.1:
**T53.31 与 T53.31b 同时变红**,红的原因正是「编号集合对不上」+「`$1` 被引用了 2 次」。

---

## 3. F-3(Important · I-2 + Minor 1)`scrubDSN` 三种 DSN 形态 —— 已收口

### 3.1 改在哪

| 位置(提交后行号) | 改法 |
|---|---|
| `postgres.go:188-215` `scrubDSN` | 重写:① **DSN 原文的整体替换无条件执行**(不受长度门槛限制);② 口令逐字替换**过长度门槛**才做 |
| `postgres.go:223` | **新增** `const minScrubPasswordLen = 4` |
| `postgres.go:230-240` | **新增** `dsnSecrets(dsn) []string` —— 返回「原样形态 + percent 解码形态」两种口令 |
| `postgres.go:251-264` `dsnPassword` | **改造**:URL 形态照旧;**新增 keyword/value 形态**兜底(`keywordValuePassword`) |
| `postgres.go:271-287` | **新增** `keywordValuePassword(dsn)` —— 找 `password=` 字段(支持单引号包裹的值) |
| `postgres.go:289+` | **新增** `splitDSNFields(dsn)` —— 按空格切 keyword/value 形态(**单引号里的空格不算分隔符**) |

### 3.2 三条形态各自的结果

| DSN | 期望 | 修前 | 修后 |
|---|---|---|---|
| `postgres://u:s3cr3t@h/db` | 口令不出现 | ✅ 已脱敏 | ✅ 仍脱敏 |
| `host=h user=u password=s3cr3t dbname=db` | 口令不出现 | ❌ **原样泄漏** | ✅ **已脱敏**(新增 keyword/value 支持) |
| `postgres://u:p%40ss@h/db` | 解码后的 `p@ss` 不出现 | ❌ **未脱敏** | ✅ **已脱敏**(新增 percent 解码形态) |

⇒ **短口令**(`postgres://u:a@h/db`):不参与逐字替换(否则 `"syntax error"` 里的 `a` 会被替换 ⇒ 消息打碎),
但 **DSN 原文仍然一个字都不许进错误文本** ⇒ 短口令形态只断言「DSN 原文不出现」+「`syntax error` 没被抹掉」。

⚠️ 报告要点(简报 §3.1 要求写进去):pgx v5.13 的 `pgconn.ParseConfigError.Error()` 自己会 `redactPW`
(URL 形态与 `password=` 形态都覆盖)⇒ **现役泄漏路径已被驱动堵死** ⇒ 本次改的是**纵深防御的缺口**
(驱动升级 / 换驱动 / 自造错误路径都可能漏),**不是**现役泄漏。

### 3.3 T53.32 的断言清单

`postgres_test.go:626-690` `TestScrubDSN_HidesPasswordInAllDSNShapes`:

每个形态跑 **①** 与 **②** 两段错误文本:

- ① 错误文本里带**整个 DSN** ⇒ 断言 **DSN 原文不出现** + **口令真身不出现** + **DSN 里的口令形态不出现**;
- ② 错误文本里**只有口令**(没有整个 DSN)⚠️ —— 这一段才是 **keyword/value 形态与 percent 解码形态的判别力所在**
  (DSN 原文的整体替换在这里帮不上忙,只能靠口令本身被脱敏)⇒ 断言 **口令不出现**;
- ③ 断言 **"认证失败" 不许被抹掉**(不许把原始信息一起毁掉)。

外加「短口令形态」子用例:断言 DSN 原文不出现 + `syntax error` 没被误伤。

⚠️ 断言全部写死(检查「某字符串**不出现**」/「某字符串**还在**」),**没有**依赖 `[口令已隐藏]` 这种具体措辞。

### 3.4 真实输出

```
--- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes (0.00s)
    --- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes/URL_形态 (0.00s)
    --- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes/keyword/value_形态 (0.00s)
    --- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes/percent_编码形态 (0.00s)
    --- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes/短口令形态 (0.00s)
```

---

## 4. F-4(Important · I-3 + Minor 6)`mapWriteError` 的列判定 —— 已收口

### 4.1 改在哪

| 位置(提交后行号) | 改法 |
|---|---|
| `postgres.go:1488-1502` `mapWriteError` | 改成 `switch uniqueViolationColumn(pe)`,三个列各自对应一个错误 |
| `postgres.go:1504-1532` | **新增** `uniqueViolationColumn(pe) string` —— 判据一(约束名)+ 判据二(Detail 兜底) |
| `postgres.go:1534-1543` | **新增** `constraintMatches(name, want) bool` —— **全等**或**带 schema 前缀的后缀匹配**(`"."+want`) |
| `postgres.go:1545-1560` | **新增** `columnFromDetail(detail) (string, bool)` —— 解析 `Key (email)=…` 的括号里的列名 |

⚠️ **子串匹配 → 全等/前缀匹配**:`strings.Contains(name, "email")` 已被
`constraintMatches` 取代 ⇒ 将来出现 `accounts_email_norm_key` 时**不会**被误判成邮箱冲突。

⚠️ **`ColumnName` 不指望**:PG 对 `unique_violation` 填 `Detail`(形如 `Key (email)=… already exists.`),
**不填 `ColumnName`** ⇒ 兜底只认 `Detail`。

### 4.2 T53.33 的断言清单(6 条)

`postgres_test.go:692-735` `TestMapWriteError_UniqueViolationColumnDetection`:

1. `PgError{Code:"23505", ConstraintName:"accounts_email_key"}` ⇒ **是** `pool.ErrEmailExists`;
2. `PgError{Code:"23505", Detail:"Key (email)=(audit@example.invalid) already exists."}`(**没有** ConstraintName)
   ⇒ **也**是 `pool.ErrEmailExists`;⚠️ 这条正是「去掉 Detail 兜底」时变红的那条;
3. `PgError{Code:"23505", ConstraintName:"accounts_device_id_key"}` ⇒ **不是** `ErrEmailExists`,
   且文案含「设备 id 已被占用」(别把设备 id 的冲突误报成邮箱冲突);
4. `PgError{Code:"23505", Detail:"Key (device_id)=(audit-device) already exists."}` ⇒ **不是** `ErrEmailExists`;
5. `PgError{Code:"23505", ConstraintName:"accounts_email_norm_key"}` ⇒ **不是** `ErrEmailExists`(**子串匹配的回归护栏**);
6. 非唯一性冲突的错误 ⇒ **原样返回**(`got == plain`)。

### 4.3 真实输出

```
--- PASS: TestMapWriteError_UniqueViolationColumnDetection (0.00s)
```

---

## 5. F-5(Important · I-5)4 处注释的**技术依据** —— 已改对

⚠️ 原文的错误依据是「pgx 的默认执行模式会先 Prepare,而 Postgres 的准备语句不允许一次带多条命令 ⇒ 整段 Exec 会报错」。
评审查了 pgx v5.13 的 `Conn.exec`(`pgx/conn.go:524-527`),那里明确写着
`// Always use simple protocol when there are no arguments.`
⇒ **0 参数的 `db.Exec(schemaSQL)` 本来就走简单协议、一次能跑多条命令** ⇒ 那个错误**不会发生**。

⇒ **拆句保留**(拆开更稳、错误能定位),**但理由改成正确的**。改后的原文如下。

### 5.1 `postgres.go:110-114`(`Open` 里)

```go
	// ⚠️ **DDL 一条一条执行** —— 不是因为「整段 Exec 会失败」
	//   (pgx 在**没有参数**时走简单协议,一次能跑多条命令),
	//   而是为了**不依赖 pgx 的执行模式细节**:
	//   ① 每条 DDL 的错误能定位到**是哪一条**;
	//   ② 将来执行模式或驱动变了,行为不变。
```

### 5.2 `postgres.go:136-140`(`applySchema` 的 doc)

```go
// ⚠️ **一条一条 Exec** —— 见 Open 里的注释:
// 为了**不依赖 pgx 的执行模式细节**(0 参数时 pgx 走简单协议、一次能跑多条,
// 但那是实现细节),而且拆开后错误能定位到**是哪一条 DDL**。
```

### 5.3 `postgres.go:150-157`(`schemaStatements` 的 doc)

```go
// ⚠️ **为什么要拆** —— 不是因为「整段 Exec 会失败」
// (pgx 在**没有参数**时走简单协议,一次能跑多条命令 —— 那是 pgx 的实现细节,
//
//	不该被当成契约),而是为了**不依赖驱动细节**:
//
// 每条 DDL 单独执行 ⇒ 错误能定位到**是哪一条**,且将来执行模式变了也不受影响。
```

### 5.4 `postgres_test.go:104-108`(`TestSchemaStatements` 的 doc)

```go
// ⚠️ **为什么这条重要** —— 拆开是为了**不依赖 pgx 的执行模式细节**
// (0 参数时 pgx 走简单协议、一次能跑多条命令 —— 那是实现细节,不是契约),
// 而拆开之后:每条 DDL 单独执行 ⇒ 错误能定位到**是哪一条**。
// 而本机没有 Postgres ⇒ 这条**离线**用例是它唯一的护栏。
```

---

## 6. 三条变异的证据(P53-M25 / P53-M26 / P53-M27)

### 6.0 纪律自证

- **在仓库外的干净拷贝上做**:`git archive HEAD | tar -x -C $HOME/p53-fix1-mut/base`
  ⇒ 拷贝里只有**已提交**的代码,仓库里的 `internal/**` 一个字节都没被改;
- **每条变异都编译通过**(`go build ./...` 的 `build_exit=0`,`go vet ./internal/pool/postgres/` 无输出)
  ⇒ **不是假红**;
- **锚点字面且唯一**:`HIT_COUNT 1`(不等即 `ABORT`,不硬改);
- **还原逐字节**:从 pristine 副本 `cp` 回原位并核对 sha1;
- **临时目录用完即删**:`rm -rf $HOME/p53-fix1-mut`;跑完 `git status --short` **无输出**。

### 6.1 P53-M25 —— `claimMaintenance` 的 IN 列表退回 `placeholders(len(statuses))`

**锚点原文**(文件 `internal/pool/postgres/postgres.go`):

```
placeholdersFrom(5, len(statuses))
```

**命中数**:`HIT_COUNT 1`

**改成了**:

```
placeholders(len(statuses))
```

**红在哪些用例**:

```
--- FAIL: TestPlaceholderNumberingIsContiguousAndUnique (0.00s)
    --- FAIL: TestPlaceholderNumberingIsContiguousAndUnique/claimMaintenance_单状态 (0.00s)
        postgres_test.go:562: claimMaintenance 单状态#0: 占位符编号集合 = [1 2 3 4 6],想要 [1 2 3 4 5 6](参数个数 = 6)
            SQL: UPDATE accounts SET lease_token = $1, lease_expires_at = $2, updated_at = $3 WHERE id = $4 AND status IN ($1) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $6)
        postgres_test.go:562: claimMaintenance 单状态#0: 占位符 $1 被引用了 2 次(参数复用)
            SQL: UPDATE accounts SET lease_token = $1, lease_expires_at = $2, updated_at = $3 WHERE id = $4 AND status IN ($1) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $6)
    --- FAIL: TestPlaceholderNumberingIsContiguousAndUnique/claimMaintenance_三状态 (0.00s)
        postgres_test.go:562: claimMaintenance 三状态#0: 占位符编号集合 = [1 2 3 4 8],想要 [1 2 3 4 5 6 7 8](参数个数 = 8)
            SQL: UPDATE accounts SET lease_token = $1, lease_expires_at = $2, updated_at = $3 WHERE id = $4 AND status IN ($1, $2, $3) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $8)
        postgres_test.go:562: claimMaintenance 三状态#0: 占位符 $1 被引用了 2 次(参数复用)
            SQL: ... status IN ($1, $2, $3) ...
        postgres_test.go:562: claimMaintenance 三状态#0: 占位符 $2 被引用了 2 次(参数复用)
            SQL: ... status IN ($1, $2, $3) ...
        postgres_test.go:562: claimMaintenance 三状态#0: 占位符 $3 被引用了 2 次(参数复用)
            SQL: ... status IN ($1, $2, $3) ...
--- FAIL: TestClaimMaintenance_PlaceholderNumberingIsFiveBased (0.00s)
    --- FAIL: TestClaimMaintenance_PlaceholderNumberingIsFiveBased/单状态 (0.00s)
        postgres_test.go:597: SQL 里没有 "status IN ($5)":
            UPDATE accounts SET lease_token = $1, lease_expires_at = $2, updated_at = $3 WHERE id = $4 AND status IN ($1) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $6)
    --- FAIL: TestClaimMaintenance_PlaceholderNumberingIsFiveBased/三状态 (0.00s)
        postgres_test.go:597: SQL 里没有 "status IN ($5, $6, $7)":
            UPDATE accounts SET lease_token = $1, lease_expires_at = $2, updated_at = $3 WHERE id = $4 AND status IN ($1, $2, $3) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= $8)
FAIL
FAIL	gptrgtry/internal/pool/postgres	0.748s
```

⚠️ **指定用例 T53.31 红了**;**另有一条(T53.31b `TestClaimMaintenance_PlaceholderNumberingIsFiveBased`)跟着红了**
—— 这是**有意为之**:它是把「编号从 $5 起 + 参数顺序」逐字钉死的第二道牙。
**其它用例没有跟着红**(整包跑只有这两条 FAIL)。

⇒ 这也正是评审 §1.1 给出的那条真实 SQL(`status IN ($1)`),说明**用例能原样复现评审的发现**。

**还原后的 sha1**:

```
5ddd14abfdec8d0a98e656f9c742b69d9cbcf966  work_P53-M25/internal/pool/postgres/postgres.go
5ddd14abfdec8d0a98e656f9c742b69d9cbcf966  base/internal/pool/postgres/postgres.go
```

⇒ 逐字节还原。

### 6.2 P53-M26 —— `dsnPassword` 去掉 keyword/value 形态支持

**锚点原文**(文件 `internal/pool/postgres/postgres.go`):

```
	return keywordValuePassword(dsn)
```

**命中数**:`HIT_COUNT 1`

**改成了**:

```
	return ""
```

⚠️ 这条变异同时让 `keywordValuePassword` 变成**未被引用**的函数 —— 但 Go 只对**未使用的局部变量/import**报错,
未使用的**函数**是合法的 ⇒ **编译照过**(`build_exit=0`)⇒ 不是假红。

**红在哪个用例**:

```
--- FAIL: TestScrubDSN_HidesPasswordInAllDSNShapes (0.00s)
    --- FAIL: TestScrubDSN_HidesPasswordInAllDSNShapes/keyword/value_形态 (0.00s)
        postgres_test.go:660: 错误文本里出现了口令(只带口令的错误):"认证失败: s3cr3t-pass"
FAIL
FAIL	gptrgtry/internal/pool/postgres	0.753s
```

⇒ **指定用例 T53.32 红了**;**只有 `keyword/value 形态` 这一个子用例红**
(URL 形态与 percent 编码形态不受这条变异影响 ⇒ 说明断言的判别力是对的)。
⚠️ 注意失败行是 **660**(= ②「错误文本里只有口令」那段)—— 这正是**唯一**能暴露该缺口的断言
(① 那段因为 DSN 原文整体替换而侥幸没漏)。

**还原后的 sha1**:

```
5ddd14abfdec8d0a98e656f9c742b69d9cbcf966  work_P53-M26/internal/pool/postgres/postgres.go
5ddd14abfdec8d0a98e656f9c742b69d9cbcf966  base/internal/pool/postgres/postgres.go
```

### 6.3 P53-M27 —— `mapWriteError` 去掉基于 `Detail` 的兜底

**锚点原文**(文件 `internal/pool/postgres/postgres.go`):

```
	if col, ok := columnFromDetail(pe.Detail); ok {
		return col
	}
```

**命中数**:`HIT_COUNT 1`

**改成了**(把 `Detail` 换成空串 ⇒ 兜底永远认不出列,等价于「去掉兜底」):

```
	if col, ok := columnFromDetail(""); ok {
		return col
	}
```

⚠️ **为什么这么改而不是整段删掉**:整段删掉会让 `columnFromDetail` 变成未被引用的函数
(合法,但**并且** `ok` 变量变成未使用 ⇒ **编译失败** ⇒ 那是**假红**,违反 §8 纪律 1)。
换成 `columnFromDetail("")` 只改变**行为**、不改**结构** ⇒ 编译照过 ⇒ 红是真的红。

**红在哪个用例**:

```
--- FAIL: TestMapWriteError_UniqueViolationColumnDetection (0.00s)
    postgres_test.go:704: Detail 兜底没认出邮箱列:错误 = 写入账号违反唯一性约束: :  (SQLSTATE 23505),想要 ErrEmailExists
FAIL
FAIL	gptrgtry/internal/pool/postgres	0.765s
```

⇒ **指定用例 T53.33 红了**;**只有这一条**跟着红(整包跑只有它 FAIL)。

**还原后的 sha1**:

```
5ddd14abfdec8d0a98e656f9c742b69d9cbcf966  work_P53-M27/internal/pool/postgres/postgres.go
5ddd14abfdec8d0a98e656f9c742b69d9cbcf966  base/internal/pool/postgres/postgres.go
```

### 6.4 额外自检(不属于简报要求的三条,但顺手做了)

把 `dsnSecrets` 里 percent 解码那一支去掉(仍用 `columnFromDetail` 那种「只改行为」的手法),
T53.32 的 `percent 编码形态` 子用例红:

```
postgres_test.go:660: 错误文本里出现了口令(只带口令的错误):"认证失败: p@ssw0rd"
```

⇒ 证明 percent 解码这一支**确实**被断言覆盖,不是「写了但没人验」。

---

## 7. 验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
$ go build ./...
(无输出 = 通过)          exit=0
$ go vet ./...
(无输出 = 通过)          exit=0
$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.665s
ok  	gptrgtry/cmd/gateway	5.547s
ok  	gptrgtry/cmd/regtest	0.681s
ok  	gptrgtry/internal/auth	0.295s
ok  	gptrgtry/internal/browserfp	0.687s
ok  	gptrgtry/internal/cliconf	0.737s
ok  	gptrgtry/internal/control	0.748s
ok  	gptrgtry/internal/control/agent	2.724s
ok  	gptrgtry/internal/control/master	3.012s
ok  	gptrgtry/internal/fingerprint	0.678s
ok  	gptrgtry/internal/gateway	0.366s
ok  	gptrgtry/internal/httpclient	0.942s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.949s
ok  	gptrgtry/internal/mailbox	2.321s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.697s
ok  	gptrgtry/internal/pool	5.646s
ok  	gptrgtry/internal/pool/authrefresh	0.292s
ok  	gptrgtry/internal/pool/errmap	0.773s
ok  	gptrgtry/internal/pool/imgquota	0.302s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	0.251s
ok  	gptrgtry/internal/pool/sqlite	3.902s
ok  	gptrgtry/internal/prooftoken	0.899s
ok  	gptrgtry/internal/proxy	0.186s
ok  	gptrgtry/internal/register	0.258s
ok  	gptrgtry/internal/sentinel	0.338s
ok  	gptrgtry/internal/so	0.580s
ok  	gptrgtry/internal/token	1.602s
ok  	gptrgtry/internal/totp	0.488s
ok  	gptrgtry/internal/turnstile	0.781s
ok  	gptrgtry/internal/usage	1.528s
ok  	gptrgtry/internal/util	0.655s
```

(共 **31** 个 `ok` 包,exit=0)

```
$ go test ./internal/pool/postgres/ -count=1 -v
=== RUN   TestStoreSuite
    postgres_test.go:34: GOPTRGTRY_TEST_PG_DSN 没设 ⇒ 跳过 Postgres 契约套件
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
=== RUN   TestPlaceholderNumberingIsContiguousAndUnique
... (34 个子用例全 PASS,见 §2.3)
--- PASS: TestPlaceholderNumberingIsContiguousAndUnique (0.00s)
=== RUN   TestClaimMaintenance_PlaceholderNumberingIsFiveBased
--- PASS: TestClaimMaintenance_PlaceholderNumberingIsFiveBased (0.00s)
    --- PASS: .../单状态 (0.00s)
    --- PASS: .../三状态 (0.00s)
=== RUN   TestScrubDSN_HidesPasswordInAllDSNShapes
--- PASS: TestScrubDSN_HidesPasswordInAllDSNShapes (0.00s)
    --- PASS: .../URL_形态 (0.00s)
    --- PASS: .../keyword/value_形态 (0.00s)
    --- PASS: .../percent_编码形态 (0.00s)
    --- PASS: .../短口令形态 (0.00s)
=== RUN   TestMapWriteError_UniqueViolationColumnDetection
--- PASS: TestMapWriteError_UniqueViolationColumnDetection (0.00s)
PASS
ok  	gptrgtry/internal/pool/postgres	0.218s
```

⚠️ **`TestStoreSuite` 仍然是 SKIP**(没有 `GOPTRGTRY_TEST_PG_DSN`)⇒ **没有**被改成「假装跑过」。

### 7.1 格式检查(看索引)

```
$ git show :internal/pool/postgres/postgres.go      | gofmt -d
(无输出 = 干净)
$ git show :internal/pool/postgres/postgres_test.go | gofmt -d
(无输出 = 干净)
$ gofmt -l internal/pool/postgres/
(无输出 = 干净)
```

---

## 8. 本轮**不做**的(与简报 §7 一致,已由协调方进账本)

- **I-4**:PG 的 collation 与 SQLite 的 BINARY 比较语义不同(影响 `status`/`email`/`device_id`/`session_id`/`session`
  的比较与 UNIQUE)⇒ schema 逐字照抄 ⇒ 本轮改不了;
- **Minor 2**(`scrubDSN` 丢掉 `%w` 链)· **Minor 3**(`schemaStatements` 运行时拆句的隐患)·
  **Minor 4**(PG 的「事务一旦出错即中止」)· **Minor 5**(`fingerprint_id INTEGER` 32 位 vs SQLite 64 位)·
  **Minor 7**(运行期连接池扩容时的错误不过 `scrubDSN`)⇒ 记账本。

---

## 9. 顾虑(我不确定的、为什么)

1. ⚠️ **本轮所有「新增的离线用例」都没在真实 Postgres 上跑过** —— 本机没有 PG。
   T53.31 断言的是**我们传给驱动的 SQL 文本与参数**,不是 PG 的实际执行结果。
   ⇒ 它能保证「编号连续、不复用」,**不能**保证 PG 接受这条 SQL(例如类型推断、约束名与 schema 是否对得上)。
   C-1 的**根因**(编号错位)被钉住了;C-1 的**收尾验证**仍然要等有 PG 的环境。
2. ⚠️ **T53.31 的 harness 是「假 querier」** —— 它记录的是实现**原样传给 `querier` 的** query 与 args
   ⇒ 真实路径上 `database/sql` 会不会改写 query(例如驱动层的参数插值)**不在**本用例的覆盖范围内。
   实际上 pgx stdlib 用扩展协议时 query 是原样传的,但这属于**假设**。
3. ⚠️ **`constraintMatches` 的「带 schema 前缀的后缀匹配」是猜测 PG 的行为** —— 我按「约束名可能是 `myschema.accounts_email_key`」
   来放宽;如果 PG 实际会写成 `accounts_email_key`(不带 schema,当 search_path 命中时),
   那这条分支永远走不到(无害);如果将来 schema 里显式写了约束名,可能要再调。
4. ⚠️ **`Detail` 的文本格式是按 PG 的常见输出 `Key (email)=(…) already exists.` 写的** ——
   本地无 PG,**没有真实样本**;若某个 PG 版本/localization 改了措辞,兜底会失效(退化成通用文案,不会误报)。
   `columnFromDetail` 只认 `Key (` 前缀 ⇒ 比原来的子串匹配**更保守**(宁可漏判也不错判)。
5. ⚠️ **`scrubDSN` 的短口令门槛 `minScrubPasswordLen = 4` 是我定的** —— 简报只说「加一个最小长度门槛」没给数值。
   4 是「不至于大面积误伤」与「能挡住弱口令」之间的折中;若评审觉得该更大/更小,改一个常量即可。
6. ⚠️ **`dsnSecrets` 只处理「原样 + percent 解码」两种形态** —— 若驱动回显的是**其它编码**
   (base64、URL 编码的 `+`、大小写转义等),仍可能漏。已覆盖的是 PG 实际会用的 `url.QueryUnescape` 语义。
7. ⚠️ **P53-M27 的变异写法是「把 `pe.Detail` 换成空串」而不是「整段删掉」** ——
   理由见 §6.3(整段删掉会编译失败 ⇒ 假红)。但它**确实**与简报字面描述的变异点略有差别
   (行为等价:兜底永远认不出列)。若评审要求字面照做,需要另找一个能编译通过的等价改法。
8. ⚠️ **T53.31b `TestClaimMaintenance_PlaceholderNumberingIsFiveBased` 是我额外加的** —— 简报只要求 T53.31。
   它把「编号从 $5 起 + 参数顺序」逐字钉死,是 P53-M25 时跟着变红的那条。留着是为了让 C-1 的钉子更密。
9. ⚠️ **`go vet ./...` 与 `go build ./...` 在提交后(HEAD)才最终跑过** —— 提交前也跑过一遍(同样全绿),
   但提交后复跑一次是为了确认「提交的就是能过的那个版本」。
