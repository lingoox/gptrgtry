# P3-1 存储接口与 SQLite 实现 —— 实施报告

- **卡**：`docs/orchestration/tasks/P3-1.md`
- **方案**：`docs/superpowers/plans/2026-12-01-p3-account-pool-storage.md`
- **实施者**：P3-1 实施 agent
- **状态**：**DONE_WITH_CONCERNS**（代码与验收全绿；有 1 处 brief 内部不一致 + 若干判断取舍，见「顾虑」一节）
- **commit**：
  - `32cf925` feat(pool): 账号池存储契约 —— 类型、状态词表与租约原语
  - `b698485` feat(pool): 账号池存储的 SQLite 实现 —— 窄账号表与租约原语

> **本卡不碰网络、没跑任何真实端到端。** 存储层没有上游，全部测试离线、全部用 `t.TempDir()` 里的真 SQLite 文件。
> 代码/测试/文档里**没有真实邮箱、密码、token、TOTP 密钥、代理口令** —— 一律占位值（`test@example.com`、`test-access-token` 等）。

---

## 1. 需求来源与一致性核对

先按要求读了两份文档（卡片全文 → 方案全文）。

**结论：两份文档在内容上同源、无冲突**（卡片的「执行细则」确实是方案全文的展开版，代码块逐字一致）。
但**方案/brief 自身有一处内部不一致**，出现在 Step 7 与 Step 9 之间，详见「顾虑 1」与第 3 节。

---

## 2. Task 1 / Task 2 逐条对照

### Task 1 · 存储接口 —— `internal/pool/store.go`（commit `32cf925`）

| Step | 落在哪 | 怎么改的 |
|---|---|---|
| Step 1 写失败测试 | `internal/pool/store_test.go` | **逐字照抄** brief 的两个测试：`TestStatus_Valid`（9 态词表 + 5 个非法值 + 计数断言）、`TestErrors_DontEchoEmail`（四个 sentinel 错误文本里不含邮箱） |
| Step 2 跑测试确认红 | — | `go test ./internal/pool/... -count=1` → `undefined: Status` / `undefined: StatusFresh` … `FAIL [build failed]`（见第 4 节原始输出） |
| Step 3 写实现 | `internal/pool/store.go` | **逐字照抄** brief 的实现：`Status` + 9 个常量 + `Valid()`、`DefaultLeaseTTL = 5 * time.Minute`、4 个 sentinel 错误、`Account`、`Lease`、`AcquireRequest`、`Store` 接口（14 个方法）。只做了 gofmt 对齐（brief 代码块里 `ID int64` / `Email string` 的对齐是手写错的，gofmt 会推成 `ID    int64` / `Email string`） |
| Step 4 跑测试确认绿 | — | `ok gptrgtry/internal/pool` |
| Step 5 提交 | `32cf925` | `git add internal/pool/store.go internal/pool/store_test.go`（**显式路径**，没用 `-A`/`.`），提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>` |

**接口纯度自查**（brief 全卡清单第 6 条）：

```
$ grep -n "sql\.DB\|\[\]byte\|sql\.Rows\|SELECT\|INSERT\|UPDATE " internal/pool/store.go
5:// (不出现 []byte、不出现裸整数时间戳、不出现 SQL 字符串、不出现 *sql.DB),
```

唯一命中是**包注释里那句说明文字**本身 —— 接口里没有任何实现专有类型。
时间一律 `time.Time`（不是裸整数秒），`ImageRemaining` 是 `*int`，状态是领域类型 `pool.Status`（字符串底层）。

### Task 2 · SQLite 实现 —— `internal/pool/sqlite/`（commit `b698485`）

| Step | 落在哪 | 怎么改的 |
|---|---|---|
| Step 1 加依赖 | `go.mod` / `go.sum` | `go get modernc.org/sqlite@v1.38.2`（**钉死版本**，没用 `@latest`）。随后跑了 `go mod tidy`：它把 `modernc.org/sqlite v1.38.2` 从 indirect 块**挪进了直接 require 块**（因为 `internal/pool/sqlite` 真的 import 了它），`go.sum` +26 行。这一步 amend 进了 Task 2 的 commit。已核对：`modernc.org/sqlite v1.38.2` 是具体版本号 |
| Step 2 写 schema | `internal/pool/sqlite/schema.sql`、`schema_index.sql` | 照抄 brief 的 DDL（`accounts` 窄表 19 列 + `lease_token` / `lease_expires_at`；`idx_accounts_status` 索引）。表名/列名与规格 §12.2 一致，只多了两列租约字段 |
| Step 3 写骨架 | `internal/pool/sqlite/sqlite.go` | 照抄 brief 的骨架（`go:embed` 两个 SQL、`driverName`、`DefaultDSN`、`Store{db,now}`、`Option` / `WithClock`、`Open` 里 `SetMaxOpenConns(1)` + 两条 DDL 分开 Exec），并按 brief 的后续指引补上：`querier` 接口、`Store.q` 字段、`Store.inTx` 守卫 |
| Step 4 写建表测试 | `internal/pool/sqlite/sqlite_test.go` | 照抄 `testDSN` + `TestOpen_CreatesSchema`，另加 `newStore`（时钟固定在 `baseTime`）与 `insertFresh` 两个 helper |
| Step 5 跑测试确认绿 | — | `ok gptrgtry/internal/pool/sqlite` |
| Step 6 CRUD | `sqlite.go` | `InsertAccount` / `GetAccount` / `GetAccountByEmail` / `UpdateAccount` / `ListAccounts`。时间统一 `toDBTime`（**截断到秒**、零值 → SQL `NULL`）、`fromDBTime` 反向还原；`ImageRemaining` 用 `sql.NullInt64` 还原成 `*int`（`NULL` ⇔ `nil`，`0` ⇔ 非 nil 的 0） |
| Step 7 租约 | `sqlite.go` | `AcquireLease` / `RenewLease` / `ReleaseLease` / `ReclaimExpiredLeases`。租约令牌用 `util.NewUUID()`（**没另写 crypto/rand**）；候选非空时在 Go 里拼 `AND id IN (?,?,…)`（**没用 json_each**）；整个领用过程在一个事务里 |
| Step 8 状态/计数/事务 | `sqlite.go` | `SetStatus` / `IncrementForbidden`（+1 与读回新值同事务）/ `IncrementUsed` / `SetQuota` / `WithTx`（`inTx` 守卫挡住嵌套事务） |
| Step 9 收尾自查 | — | 见第 4、5 节 |
| Step 10 提交 | `b698485` | `git add internal/pool/sqlite go.mod go.sum`（**显式路径**），提交信息末尾带 `Co-Authored-By` |

---

## 3. 测试证据

### 3.1 验收命令（全部在 worktree 根跑）

```
### go build ./...
OK
### go vet ./...
OK
### go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	0.641s
ok  	gptrgtry/internal/pool/sqlite	3.098s
### CGO_ENABLED=0 go build ./...
OK
### go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.552s
ok  	gptrgtry/internal/auth	0.263s
ok  	gptrgtry/internal/browserfp	0.568s
ok  	gptrgtry/internal/fingerprint	0.586s
ok  	gptrgtry/internal/httpclient	0.815s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.449s
ok  	gptrgtry/internal/mailbox	1.689s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.581s
ok  	gptrgtry/internal/pool	0.611s
ok  	gptrgtry/internal/pool/sqlite	1.871s
ok  	gptrgtry/internal/prooftoken	0.783s
ok  	gptrgtry/internal/proxy	0.235s
ok  	gptrgtry/internal/register	0.305s
ok  	gptrgtry/internal/sentinel	0.354s
ok  	gptrgtry/internal/so	0.559s
ok  	gptrgtry/internal/totp	0.548s
ok  	gptrgtry/internal/turnstile	0.892s
ok  	gptrgtry/internal/util	0.688s
### git status --short
(空 —— 工作区干净)
```

`go test ./... -count=1` 里**没有**任何 FAIL；`CGO_ENABLED=0 go build ./...` 通过（`modernc.org/sqlite` 是纯 Go 驱动）。

### 3.2 Step 2「先红」的原始输出（留证）

```
# gptrgtry/internal/pool [gptrgtry/internal/pool.test]
internal\pool\store_test.go:11:13: undefined: Status
internal\pool\store_test.go:12:3: undefined: StatusFresh
...
FAIL	gptrgtry/internal/pool [build failed]
```

### 3.3 新增测试名清单（共 32 个）

`internal/pool/store_test.go`（2 个，brief 指定）：

1. `TestStatus_Valid`
2. `TestErrors_DontEchoEmail`

`internal/pool/sqlite/sqlite_test.go`（30 个）：

| # | 测试名 | brief 来源 |
|---|---|---|
| 3 | `TestOpen_CreatesSchema` | Step 4 |
| 4 | `TestInsertGet_RoundTrip` | Step 6 |
| 5 | `TestImageRemaining_NilAndZeroDistinct` | Step 6 备注（「nil 与 0 必须分别测」） |
| 6 | `TestGetAccount_NotFound` | Step 6 |
| 7 | `TestGetAccountByEmail_NotFound` | Step 6 |
| 8 | `TestInsertAccount_DuplicateEmail` | Step 6 |
| 9 | `TestInsertAccount_EmailCaseInsensitive` | **补**（邮箱归一化的断言） |
| 10 | `TestUpdateAccount_KeepsStatus` | Step 6 |
| 11 | `TestListAccounts_OrderedByID` | Step 6 |
| 12 | `TestTimestamps_TruncatedToSecond` | Step 6 |
| 13 | `TestAcquireLease_SetsInUse` | Step 7 |
| 14 | `TestAcquireLease_SecondCallTakesAnother` | Step 7（**并入守卫断言**，见第 5 节） |
| 15 | `TestAcquireLease_RespectsCandidates` | Step 7 |
| 16 | `TestAcquireLease_SkipsNonFresh` | Step 7 |
| 17 | `TestRenewLease_Extends` | Step 7 |
| 18 | `TestRenewLease_StaleToken` | Step 7 |
| 19 | `TestReleaseLease_BackToFresh` | Step 7 |
| 20 | `TestReleaseLease_WithNextStatus` | Step 7 |
| 21 | `TestReleaseLease_StaleToken` | Step 7 |
| 22 | `TestReclaimExpiredLeases` | Step 7 |
| 23 | `TestAcquireLease_ClaimGuardRejectsStaleCandidate` | **补**（UPDATE 守卫的白盒验证） |
| 24 | `TestSetStatus` | Step 8 |
| 25 | `TestSetStatus_RejectsUnknownStatus` | Step 8 |
| 26 | `TestIncrementForbidden_ReturnsNewCount` | Step 8 |
| 27 | `TestIncrementUsed` | Step 8 |
| 28 | `TestSetQuota` | Step 8 |
| 29 | `TestWithTx_Commit` | Step 8 |
| 30 | `TestWithTx_Rollback` | Step 8 |
| 31 | `TestWithTx_NestedStoreIsBound` | Step 8 |
| 32 | `TestWithTx_NestedRejected` | **补**（`inTx` 守卫：嵌套事务必须**报错**而不是死等） |

**时间可控性**：全部测试用 `WithClock` 把时钟钉在 `baseTime = 2026-12-01T12:00:00Z`，
需要「租约已过期」时把 `AcquireRequest.Now` / `ReclaimExpiredLeases(now)` 传成将来时刻。
**全程没有 `time.Sleep`** —— flaky 来源已排除。

---

## 4. 变异自证（brief Step 9 要求的两条）

### 变异 1 · 去掉 `AcquireLease` 里的 `AND status='fresh'`

**做法**：把 `claimAccount` 的 UPDATE 从 `WHERE id = ? AND status = 'fresh'` 改成 `WHERE id = ?`。

**结果 —— 变红**：

```
--- FAIL: TestAcquireLease_SecondCallTakesAnother (0.08s)
    sqlite_test.go:457: 候选已经过时(不是 fresh),claimAccount 却把它领走了
--- FAIL: TestAcquireLease_ClaimGuardRejectsStaleCandidate (0.06s)
    sqlite_test.go:457: 候选已经过时(不是 fresh),claimAccount 却把它领走了
FAIL	gptrgtry/internal/pool/sqlite	2.984s
```

> ⚠️ **过程中的一个真实发现（见「顾虑 1」）**：第一次做这条变异时，**整个包仍然全绿**。
> 原因是 brief Step 7 明确要求「候选为空时 `WHERE status='fresh'`」——
> 候选的 SELECT **已经**只取 fresh，所以 UPDATE 里那道守卫在**单线程**测试里永远不是决定因素。
> 我为此把领用动作抽成独立的 `claimAccount`（便于白盒验证），
> 并在 `TestAcquireLease_SecondCallTakesAnother` 末尾加了一段守卫断言
> （共用 helper `staleCandidateIsRejected`），
> 于是 brief 点名的那个测试**现在确实会变红**。

### 变异 2 · 去掉 `ReleaseLease` 的令牌校验

**做法**：把归还的 UPDATE 从 `WHERE lease_token = ?` 改成
`WHERE id = (SELECT id FROM accounts WHERE 1 = 1 LIMIT 1)`（即：不再核对令牌，随便归还一个号）。

**结果 —— 变红**：

```
--- FAIL: TestReleaseLease_StaleToken (0.02s)
    sqlite_test.go:622: 错误 = <nil>,想要 ErrLeaseLost
FAIL	gptrgtry/internal/pool/sqlite	1.928s
```

### 还原与终态确认

两条变异都**立刻 `git checkout -- internal/pool/sqlite/sqlite.go` 还原**，
没有留下任何临时探针文件（变异是就地改一行 SQL，没建新文件）。
还原后核对：

```
$ grep -n "WHERE id = ? AND status = 'fresh'" internal/pool/sqlite/sqlite.go
437:WHERE id = ? AND status = 'fresh'`,
$ grep -n "WHERE lease_token = ?" internal/pool/sqlite/sqlite.go
546:WHERE lease_token = ?`,
```

还原后重跑：`go build ./... && go vet ./... && go test ./... -count=1` 全绿、`CGO_ENABLED=0 go build ./...` 通过、
`git status --short` **为空**（工作区干净）。

---

## 5. 顾虑（要协调方拍板的 / 可能想推翻的）

### 顾虑 1（最重要）· brief Step 7 与 Step 9 互相打架

- **Step 7 的实现要求**：候选为空时，候选的 SELECT 用 `WHERE status='fresh'`。
- **Step 9 的验收要求**：去掉 UPDATE 里的 `AND status='fresh'` ⇒ `TestAcquireLease_SecondCallTakesAnother` 必须变红。

这两条在**单线程**下不可兼得：SELECT 已经把非 fresh 的号排除掉了，UPDATE 的守卫就没有「 deciding factor」，
去掉它端到端行为不变（号不会重复领走），所以 brief 点名的测试**不会**变红。
（并发下 SQLite 的 `_txlock=immediate` 会把写事务整个串行化，双领本来也被 SQLite 自己挡住了。）

**我的处理**：按 Step 7 实现（保留了 brief 的具体代码形状 + 索引友好），
再把领用动作抽成 `claimAccount` 并加一段**白盒**守卫断言（模拟「候选列表出来之后号被改状态」），
让 brief 点名的测试**确实**能因去掉守卫而变红（见第 4 节变异 1 的输出）。
**如果协调方更希望「候选 SELECT 不过滤 status、纯靠 UPDATE 守卫」**（即守卫成为唯一裁决点），
我可以改 —— 代价是每次取号要把整张表的 id 拉进 Go 内存再逐个试领，池子大时是明显的开销，
所以我默认没有这么做。

### 顾虑 2 · `UpdateAccount` 到底能改哪些字段（我做了收窄）

brief 只说「更新资料字段，不含 status 与租约字段」，没说清 `status_until` 和两个计数怎么办。
**我的取舍**：`UpdateAccount` 只写
`access_token / refresh_token / fingerprint_id / device_id / image_remaining / image_reset_at / quota_checked_at / last_error / proxy_url / proxy_identity`，
**不动** `status`、`status_until`、`forbidden_count`、`used_count`、`email`、`created_at`。

理由：`status_until` 属于「状态」的一部分（状态只能经 `SetStatus` / 租约操作改）；
两个计数有专门的原子原语（`IncrementForbidden` / `IncrementUsed`），原样写回去会**抹掉并发累加的结果**；
`email` 是身份键，改它会让 `GetAccountByEmail` 的指向漂移，换邮箱应该删除+插入。

**下游影响**：P3-9 若打算「改个邮箱」或「一次性把计数设成某值」，需要新的方法或走删除+插入。
**请协调方确认这个边界是否符合预期。**

### 顾虑 3 · 邮箱归一化我扩到了「写入侧」

brief Step 6 只说 `GetAccountByEmail` 按小写归一化。**我也在 `InsertAccount` 里归一化**，
否则 `Test@Example.com` 与 `test@example.com` 会以两条记录进库，UNIQUE 索引拦不住。
代价是：写进去的是小写、读出来也是小写（`Account.Email` 往返不一定等于调用方传的原串）。
已加 `TestInsertAccount_EmailCaseInsensitive` 固化这个行为。

### 顾虑 4 · `SetStatus` 之外，`InsertAccount` 也挡了词表外的状态

brief 只要求 `SetStatus` 拒绝词表外状态（`TestSetStatus_RejectsUnknownStatus`）。
我在 `InsertAccount` 里也加了一道（状态是 `NOT NULL` 列，写进垃圾值等于污染存量数据）。
没有为此单写测试（靠 `TestSetStatus_RejectsUnknownStatus` 同源的逻辑），如果协调方觉得多余可以删。

### 顾虑 5 · `WithTx` 回调里**必须**只用回调给的那个 Store（下游会踩）

连接池上限是 1，事务占着唯一那条连接。回调里若误用**外层** Store 发 SQL，
它会要第二条连接 ⇒ **死等**（不是报错，是挂住）。
已在 `WithTx` 的注释里用 `⚠️⚠️` 标出来，并加了 `TestWithTx_NestedRejected` 验证嵌套 `WithTx` 是**报错**而不是死等。
**P3-4 / P3-9 用 `WithTx` 时请注意这条。**

### 顾虑 6 · 驱动错误码是扩展码

`modernc.org/sqlite` 返回的是扩展码（UNIQUE 冲突 = `2067`），不是主码 `19`。
`mapWriteError` 里用 `se.Code()&0xff == 19` 取主码来判断「是不是约束冲突」，
再按消息里的列名区分 `accounts.email`（→ `pool.ErrEmailExists`）与 `accounts.device_id`（→ 「设备 id 已被占用」）。
换驱动/换 SQLite 版本时这段要复验。

### 顾虑 7 · `Pool.Store` 的接口里没有「租约到期时间」查询

`ReclaimExpiredLeases` 是**机械动作**（谁来决定什么时候回收是 P3-4 的事），
`RenewLease` 也只按令牌续期 —— 上层拿不到「这个号还有多久到期」。
如果 P3-4 需要按到期时间排序/挑号，要么用 `Lease.ExpiresAt`（领用时已知），
要么在接口上再加方法。**现在没加**，因为 brief 的接口清单里没有，怕越界改契约。

### 顾虑 8 · 状态：没做完/越界的部分

- **没做**（明确属于别的卡）：状态迁移规则（P3-3）、取号策略（P3-4）、导入流程（P3-5）、
  额度巡检（P3-6）、429/401/403 分级动作（P3-8）。本卡只做**词表 + 契约 + SQLite 机械实现**。
- **没越界**：没改 `internal/` 下任何已有包（`imgapi` / `auth` / `browserfp` / `util` 一律没动），
  没改 `docs/orchestration/` 下的任何文件（只新增了这份报告），
  没动任务卡的状态字段（status/stage/agent/commit 由协调方改写）。
- **不碰网络**：本卡**完全不碰网络**，没跑任何真实端到端（本卡本来也不该跑）。
- `DefaultLeaseTTL = 5 * time.Minute` 是 brief 给的拍值，真正的取值策略归 P3-4。

---

## 6. 全卡自查清单核对

| 项 | 结果 |
|---|---|
| `go build ./... && go vet ./... && go test ./... -count=1` 全绿 | ✅ |
| `CGO_ENABLED=0 go build ./...` 通过 | ✅ |
| `go test ./internal/pool/... -count=1` 通过 | ✅ |
| `go.mod` 里 `modernc.org/sqlite` 是具体版本号 | ✅ `v1.38.2`（tidy 后在直接 require 块） |
| 接口里没有 `*sql.DB` / `[]byte` / 裸整数时间戳 / SQL 字符串 | ✅（grep 只命中包注释里那句说明） |
| 状态词表恰好 9 个，与规格 §5 一致 | ✅（`grep -c 'Status = "'` = 9） |
| 所有错误文本里不含邮箱、token、代理口令 | ✅（`GetAccountByEmail` 的 NotFound 错误只带「按邮箱查询无结果」，不带邮箱值；`TestGetAccountByEmail_NotFound` 断言了这一点） |
| `AcquireLease` 真的原子（变异自证第 1 条变红） | ✅ 变红（见第 4 节；过程见顾虑 1） |
| `ReleaseLease` 真的校验令牌（变异自证第 2 条变红） | ✅ `TestReleaseLease_StaleToken` 变红 |
| 时间戳秒精度往返一致 | ✅ `TestTimestamps_TruncatedToSecond` |
| `ImageRemaining` 的 `nil` 与 `0` 能分开 | ✅ `TestImageRemaining_NilAndZeroDistinct` |
| `git status` 没有多余残留；临时探针已删 | ✅ 空（变异是就地改一行 SQL，没建文件） |
| 提交信息带 `Co-Authored-By: Claude Code <noreply@anthropic.com>` | ✅ 两个 commit 都带 |
| 提交用显式路径，没用 `git add -A` / `.` | ✅ `git add internal/pool/store.go internal/pool/store_test.go` / `git add internal/pool/sqlite go.mod go.sum` |

**格式说明**：`core.autocrlf=true`，工作区是 CRLF、索引是 LF，所以 `gofmt -l internal/pool/` 会把文件列出来。
按 brief 的办法复核（索引版本）：

```
$ git show :internal/pool/sqlite/sqlite.go | gofmt -d
（无输出）
$ git show :internal/pool/sqlite/sqlite_test.go | gofmt -d
（无输出）
```

即**索引里的内容是 gofmt 干净的**。只对本卡新增的两个文件跑过 `gofmt -w`，没碰全仓库其它文件。
