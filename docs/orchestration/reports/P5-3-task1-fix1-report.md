# P5-3 · Task 1 修复轮 1/5 报告 —— 四个 Important（I-1 ~ I-4）

- 卡片：`docs/orchestration/tasks/P5-3.md`（Task 1 的第 1 轮修复）
- 简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-1-fix1-brief.md`
- 上一轮提交：`932296b`（实现）/ `fc646a6`（报告）
- **本轮提交：`a4d21bd`** — `fix(pool): 维护租约的三处收口(带守卫落状态 + 不碰 fresh + 注释对齐口径)`
- 起点：上一轮提交之上（其间协调方提交了编排文档 `d7a9997` 等，本轮提交叠在其上）

| 项 | 值 |
|---|---|
| 状态 | **DONE_WITH_CONCERNS**（顾虑见 §6；**没有一条是实现缺陷**，都是「下一棒要注意」或「本机环境」性质的） |
| 改动文件 | `internal/pool/store.go`（+37/−2）、`internal/pool/sqlite/sqlite.go`（+96/−6）、`internal/pool/pooltest/suite.go`（+286/−34）、`internal/pool/sqlite/sqlite_test.go`（+5/−4） |
| **没有**改 | `internal/pool/sqlite/schema.sql`（**一个字都没动**）、`internal/pool/{refresh,lease,quota,expiry,loader,import,state}.go`、`internal/token/**`、`internal/usage/**`、`go.mod`/`go.sum`、`cmd/gateway/**`、方案文件、卡片字段、`SetStatus` 的既有语义 |
| 验收 | `go build ./...` ✅ · `go vet ./...` ✅ · `go test ./internal/pool/... ./internal/token/... ./internal/usage/... -count=1` ✅ · `go test ./... -count=1` ✅ 全绿 |
| 格式 | 四个文件 `git show :<file> \| gofmt -d` ⇒ **全空** |
| M82 回归 | `TestSetStatus_NonInUseWithResidualTokenClearsLease` ⇒ **PASS**（`SetStatus` 的既有语义没动） |
| 用例 | T53.1~T53.13 **十三条全 PASS** |
| 变异自证 | P53-M11 / M12 / M13 / M2(复查) / M5(复查) **五条全部按预期变红**；另加一条 **I-1 复核**（TTL 写死 90 秒 ⇒ T53.6 变红）。每条还原后 sha1 一致（`977733895dd185f89db75af4ba49c3cb011c806a`），`git status` 干净 |

---

## 1. 改了哪些文件、每处改了什么（文件:行号）

### 1.1 `internal/pool/store.go`

| 行号 | 改了什么 | 对应 |
|---|---|---|
| `store.go:259~288` | `ClaimForMaintenance` 的注释：把原来那句**错的**「两者不会撞,因为请求路径只领 fresh 的号…」换成协调方 §3 裁决的原文（「实现层会直接去掉 statuses 里的 fresh —— 调用方传了也没用」+ 原因 + 「落状态请用 SetStatusGuarded」）；**另加一条 Minor**：写明 **limit 限的是「候选数」,不是「认领成功数」**（被抢走的候选会跳过、不补位 ⇒ 实际认领数可能少于 limit） | I-3 + Minor |
| `store.go:289~303` | `ReleaseMaintenance` 的注释：改成**实现真正的口径**（「只核对 `lease_token`,不核对租约是否过期」；已过期但未被接管 ⇒ 仍可归还返回 nil；已过期且已被接管 ⇒ `ErrLeaseLost`） | I-4 |
| `store.go:304~319` | **新增第三个接口方法** `SetStatusGuarded(ctx, id, st, until, reason, leaseToken) error` 及其注释（**追加在 `ReleaseMaintenance` 后面**；既有方法的签名与语义一个字没动） | I-2 |

### 1.2 `internal/pool/sqlite/sqlite.go`

| 行号 | 改了什么 | 对应 |
|---|---|---|
| `sqlite.go:865~870` | `claimForMaintenance` 开头**先过滤、再判空**：`statuses = withoutFresh(statuses)` → `if len(statuses) == 0 { return nil, nil }`（调用方只传 `fresh` ⇒ 返回空切片 + nil 错误，**不是错误**） | I-3 |
| `sqlite.go:903~917` | 新增自由函数 `withoutFresh(statuses []pool.Status) []pool.Status`（放在 `claimForMaintenance` 附近） | I-3 |
| `sqlite.go:945~976` | `ReleaseMaintenance` 的注释：同步改成实现真正的口径 | I-4 |
| `sqlite.go:978~1010` | 新增 `SetStatusGuarded` 实现（**放在 `ReleaseMaintenance` 后面**）：一条 UPDATE 同时改状态与清租约两列，`WHERE id = ? AND lease_token = ?`；影响行数 ≠ 1 ⇒ `pool.ErrLeaseLost`；**用 `s.q`**（事务内也安全）；错误文本里只有 `id` 与状态名，**无邮箱/token** | I-2 |

### 1.3 `internal/pool/pooltest/suite.go`

| 行号 | 改了什么 | 对应 |
|---|---|---|
| `suite.go:18~35` | 新增 `type Clock struct { Now func() time.Time; Advance func(time.Duration) }` 及其注释（照抄简报 §4.1） | I-1 |
| `suite.go:37~51` | `RunStoreSuite` 的签名改成 `open func(t *testing.T) (pool.Store, Clock)`；**删掉死代码** `ctx := context.Background(); _ = ctx`；抽出 `runCases` / `openStore`（`openStore` 的形状同步改成 `(pool.Store, Clock)`） | I-1 + Minor |
| `suite.go:436~481` | **T53.6 重写**：到期时刻断言改成 `claims[0].ExpiresAt == clk.Now().Add(ttl).Truncate(time.Second)`；删掉「两次认领的到期时刻之差」那种**对 TTL 不敏感**的写法 | I-1 |
| `suite.go:563~611` | **T53.9 重写**：推到 TTL 的**一半** ⇒ 仍抢不走；再推过 TTL ⇒ **能抢走**（同一个号，且**令牌不同**） | — |
| `suite.go:613~699` | **T53.10 新增**：事务内可调用 + 事务回滚 ⇒ 认领随事务回滚 | Minor |
| `suite.go:701~735` | **T53.11 新增**：维护认领永远不碰 `fresh` | I-3 |
| `suite.go:737~783` | **T53.12 新增**：带租约守卫的落状态 | I-2 |
| `suite.go:785~833` | **T53.13 新增**：归还不核对过期 | I-4 |

⚠️ **T53.1~T53.5 / T53.7 / T53.8 的断言语义一个字没改**（本轮只动 T53.6 / T53.9，并新增 T53.10~T53.13）。

### 1.4 `internal/pool/sqlite/sqlite_test.go`

| 行号 | 改了什么 |
|---|---|
| `sqlite_test.go:78~95` | `TestStoreSuite` 的 `open` 改成新形状 `func(t *testing.T) (pool.Store, pooltest.Clock)`；`Clock.Now` 与 `Clock.Advance` 读/推**同一个 `now` 变量**（照抄简报 §4.1） |

---

## 2. 四条 Important 各自的收尾

### I-1 · T53.6 把「到期时刻 = 现在 + TTL」这条牙补回来

- **怎么改的**：把套件的 `open` 第二个返回值从「只会推时钟的函数」升级成 **`pooltest.Clock{Now, Advance}`** ⇒ 套件**能读到实现自己的时钟**。
  T53.6 的断言从「两次认领的到期时刻之差 == 2m」（**对 TTL 的大小不敏感**）改成
  `claims[0].ExpiresAt == clk.Now().Add(time.Minute).Truncate(time.Second)`
  （`Truncate(time.Second)` 是因为实现把到期时刻**截断到整秒**）。
- **断言是什么**：到期时刻 **精确等于**「实现自己的现在 + TTL」⇒ **TTL 的大小被钉死**。
- **证据（额外做的一条复核变异）**：把实现里的 `expires := now.Add(ttl)` 改成 `now.Add(90 * time.Second)`
  （= 协调方说的「TTL 写死 90 秒」）⇒ **T53.6 立刻变红**：
  `suite.go:459: 维护租约的到期时刻 = 2026-12-01 12:01:30 +0000 UTC,想要 2026-12-01 12:01:00 +0000 UTC(实现自己的现在 + TTL)(id=1)`
  ⇒ **上一轮「TTL 写错也测不出来」的规格降级已修复**。

### I-2 · 新增第三个原语 `SetStatusGuarded`

- **怎么改的**：接口追加 `SetStatusGuarded(ctx, id, st, until, reason, leaseToken) error`；
  SQLite 实现是**一条 UPDATE 同时改状态 + 清租约两列**，`WHERE id = ? AND lease_token = ?`
  ⇒ 令牌对不上 ⇒ 影响 0 行 ⇒ `pool.ErrLeaseLost` ⇒ **一个字都不写**；
  令牌对得上 ⇒ 状态与租约在**同一条语句**里改 ⇒ **不存在中间态**。
- **为什么不是改 `SetStatus`**：M82 的口径（「新状态不是 `in_use` ⇒ 清掉租约两列」）是**故意**的
  ⇒ 既有测试 `TestSetStatus_NonInUseWithResidualTokenClearsLease` 必须仍然是绿的
  ⇒ **本轮它仍然是 PASS**，`SetStatus` 的实现一个字没动。
- **断言是什么**：令牌对得上 ⇒ 返回 nil + **状态真的改了** + **租约被消费**（此后 `ReleaseMaintenance(旧令牌)` ⇒ `ErrLeaseLost`）；
  令牌对不上 ⇒ `ErrLeaseLost` 且 **状态与 `last_error` 都一个字没变**（读回来断言）。

### I-3 · 维护认领永不碰 `fresh`（由代码保证）

- **怎么改的**：新增 `withoutFresh`，在 `claimForMaintenance` 的**开头先过滤、再判空**
  ⇒ 调用方传了 `fresh` **也没用**（不是靠注释提醒）。
- **断言是什么**：只传 `[fresh]` ⇒ **拿到 0 条**；混合传 `[fresh, need_refresh]` ⇒ **只拿到那个 `need_refresh` 的号**；
  且那个 `fresh` 的号**仍然能被请求路径领走**（`AcquireLease` 领得到）⇒ 证明维护压根没碰它。

### I-4 · `ReleaseMaintenance` 的注释改成实现真正的口径 + 用例钉住

- **怎么改的**：**实现一个字没改**（「不核对过期」正是我们要的：ABA 防护只靠令牌就够了）；
  接口注释与实现注释都改成「只核对 `lease_token`,不核对租约是否过期」，
  并写明两条边界：**已过期但未被接管 ⇒ 仍可归还（返回 nil）**；**已过期且已被接管 ⇒ `ErrLeaseLost`**。
- **断言是什么**：T53.13 两条子场景各钉一条（见 §3）。

---

## 3. 六条用例的断言清单

| 用例 | 断言的是什么（一句话） |
|---|---|
| **T53.6 维护认领** | 认领到 1 条、id 对、令牌非空、**到期时刻 == 实现自己的「现在」+ TTL（精确相等，钉住 TTL 的大小）**、**认领不改 status**、`ReleaseMaintenance` 成功（⇒ 证明租约列确实被盖上了）。 |
| **T53.9 维护租约可过期** | 认领到 1 条；**推到 TTL 的一半 ⇒ 抢不走（0 条）**；**再推过 TTL ⇒ 能抢走（1 条，同一个号，令牌不同）**。 |
| **T53.10 事务内可调用** | `WithTx` 里 `ClaimForMaintenance` / `SetStatusGuarded` / `ReleaseMaintenance` **都能用**（状态真改、租约真被消费、归还真成功）；**事务回滚 ⇒ 认领随事务回滚**（回调返回错误 ⇒ 回滚后再认领**拿得到同一个号** ⇒ 没有脏租约）。 |
| **T53.11 维护不碰 fresh** | 只传 `[fresh]` ⇒ **0 条**；混合传 `[fresh, need_refresh]` ⇒ **只拿到 need_refresh 那个**；那个 `fresh` 的号**仍能被请求路径领走**。 |
| **T53.12 落状态带租约守卫** | 令牌对不上 ⇒ `ErrLeaseLost` 且**状态与 last_error 一个字没变**；令牌对得上 ⇒ nil + **状态真的改了** + **租约被消费**（此后归还旧令牌 ⇒ `ErrLeaseLost`）。 |
| **T53.13 归还不核对过期** | 租约**已过期但未被接管** ⇒ 归还**返回 nil**；租约**已过期且已被接管**（别人重新认领了同一个号、令牌换了）⇒ 旧令牌归还 ⇒ **`ErrLeaseLost`**。 |

---

## 4. 五条变异的证据

**做法**：动手前先把工作区的 `internal/pool/sqlite/sqlite.go` **逐字节**拷一份到系统临时目录
（⚠️ 不用 `git show HEAD:<file>` —— 那是 LF、工作区是 CRLF，sha1 必然对不上）；
每条变异：改 → 跑 `go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v` → **还原** → 核对 sha1。

- **变异前 sha1 = 还原后 sha1 = `977733895dd185f89db75af4ba49c3cb011c806a`**（六条全部一致）
- 命令（六条都一样）：
  `unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL; go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v`
- 临时脚本与输出文件都在系统临时目录，**用完即删**，仓库里零痕迹；`git status` 干净 ✅

| # | 锚点（文件:行号） | 命中数 | 改成了什么 | **红在** | 还原 sha1 |
|---|---|---|---|---|---|
| **P53-M11** | `sqlite.go:1000~1001`（`WHERE id = ? AND lease_token = ?` + 参数行末尾的 `leaseToken`） | **1** | `WHERE id = ?`，并**同时**去掉参数列表末尾的 `leaseToken`（参数个数一起改，否则是运行时 SQL 错误 ⇒ 假红） | **T53.12 落状态带租约守卫** —— `suite.go:751: 错令牌改状态的错误 = <nil>,想要 ErrLeaseLost` | `977733895dd…` ✅ |
| **P53-M12** | `sqlite.go:869`（`statuses = withoutFresh(statuses)`） | **1** | **只删这一行**（`withoutFresh` 函数保留 ⇒ 它变成没人调用的**包级函数** ⇒ Go 不报错） | **T53.11 维护不碰 fresh** —— `suite.go:712: 只传 fresh 时认领数 = 1,想要 0(维护认领永远不碰 fresh)` | `977733895dd…` ✅ |
| **P53-M13** | `sqlite.go:973~974`（`WHERE lease_token = ?`, toDBTime(now), token） | **1** | 加 `AND lease_expires_at > ?` 并**同时**多传一个 `toDBTime(now)` | **T53.13 归还不核对过期** —— `suite.go:802: 过期但未被接管的租约归还错误 = 租约已失效,想要 nil(id=1)` | `977733895dd…` ✅ |
| **P53-M2**（复查） | `sqlite.go:921~922`（UPDATE 守卫）+ `sqlite.go:929~930`（配套 args）+ `sqlite.go:686~687`（SELECT 守卫）+ `sqlite.go:693~694`（配套 args） | 每个 **1**（共 4 个锚点） | 「租约空着或已过期」那段守卫**两处同去**（候选查询 + UPDATE），并各删一个配套的 `args = append(args, toDBTime(now))` | **T53.7 维护认领互斥**（判据）—— `suite.go:519: 账号 id=1 被认领了 2 次,想要 1 次`；附带 T53.5（`suite.go:432`）、T53.9（`suite.go:581`） | `977733895dd…` ✅ |
| **P53-M5**（复查） | `sqlite.go:881`（`ok, err := claimMaintenance(ctx, q, id, statuses, token, expires, now)`） | **1** | 跳过那条认领 UPDATE：`// 变异:不设租约` + **`_ = token`**（⚠️ 必须让 `token` 仍被使用，否则**编译失败 = 假红**）+ `ok, err := true, error(nil)` | **T53.6 维护认领**（判据）—— `suite.go:474: 归还维护租约 id=1: 租约已失效`；附带 T53.5 / T53.7 / T53.8 / T53.9 / T53.10 / T53.12 / T53.13 | `977733895dd…` ✅ |
| **I-1 复核**（额外） | `sqlite.go:872~873`（`now := s.nowSec()` + `expires := now.Add(ttl).Truncate(time.Second)`，**带上下文**） | **1** | `expires := now.Add(90 * time.Second).Truncate(time.Second)`（= 协调方说的「TTL 写死 90 秒」） | **T53.6 维护认领** —— `suite.go:459: 维护租约的到期时刻 = 2026-12-01 12:01:30 +0000 UTC,想要 2026-12-01 12:01:00 +0000 UTC(实现自己的现在 + TTL)(id=1)`；附带 T53.9 | `977733895dd…` ✅ |

⚠️ **锚点纪律的一次实证**：I-1 复核的第一版锚点只写了 `now := s.nowSec()` + `expires := now.Add(ttl).Truncate(time.Second)` 两行
⇒ **命中数 = 2**（`renewLease` 里有一模一样的两行）⇒ 脚本**中止**、没有硬改，
改成带上下文（`withoutFresh` 那几行）的锚点后命中数 = 1 ✅ —— 「命中数 ≠ 1 就中止」这条纪律是有效的。

---

## 5. 验收命令的完整输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL
$ go build ./...
（无输出 = 成功）

$ go vet ./...
（无输出 = 成功）

$ go test ./internal/pool/... ./internal/token/... ./internal/usage/... -count=1
ok  	gptrgtry/internal/pool	4.816s
ok  	gptrgtry/internal/pool/authrefresh	0.128s
ok  	gptrgtry/internal/pool/errmap	0.429s
ok  	gptrgtry/internal/pool/imgquota	0.149s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.291s
ok  	gptrgtry/internal/token	1.119s
ok  	gptrgtry/internal/usage	1.101s

$ go test ./... -count=1
（31 个包全部 ok，无 FAIL —— 输出里除 ok / no test files 外无任何行）

$ go test ./internal/pool/sqlite/ -count=1 -run TestStoreSuite -v
--- PASS: TestStoreSuite (1.10s)
    --- PASS: TestStoreSuite/T53.1_基本_CRUD (0.08s)
    --- PASS: TestStoreSuite/T53.2_状态与计数 (0.10s)
    --- PASS: TestStoreSuite/T53.3_原子领号 (0.09s)
    --- PASS: TestStoreSuite/T53.4_租约归还与续租 (0.08s)
    --- PASS: TestStoreSuite/T53.5_到期回收(维护租约不许被误伤) (0.08s)
    --- PASS: TestStoreSuite/T53.6_维护认领 (0.08s)
    --- PASS: TestStoreSuite/T53.7_维护认领互斥 (0.08s)
    --- PASS: TestStoreSuite/T53.8_维护归还 (0.08s)
    --- PASS: TestStoreSuite/T53.9_维护租约可过期 (0.08s)
    --- PASS: TestStoreSuite/T53.10_事务内可调用 (0.10s)
    --- PASS: TestStoreSuite/T53.11_维护不碰_fresh (0.08s)
    --- PASS: TestStoreSuite/T53.12_落状态带租约守卫 (0.08s)
    --- PASS: TestStoreSuite/T53.13_归还不核对过期 (0.09s)
PASS
ok  	gptrgtry/internal/pool/sqlite	2.403s

$ go test ./internal/pool/sqlite/ -count=1 -run TestSetStatus_NonInUseWithResidualTokenClearsLease -v
=== RUN   TestSetStatus_NonInUseWithResidualTokenClearsLease
--- PASS: TestSetStatus_NonInUseWithResidualTokenClearsLease (0.03s)
PASS
ok  	gptrgtry/internal/pool/sqlite	1.174s      ← M82 的口径没被动 ✅

$ git show :internal/pool/store.go          | gofmt -d   → 空
$ git show :internal/pool/sqlite/sqlite.go  | gofmt -d   → 空
$ git show :internal/pool/pooltest/suite.go | gofmt -d   → 空
$ git show :internal/pool/sqlite/sqlite_test.go | gofmt -d → 空
```

⚠️ **`gofmt -w` 只在「索引版内容」上做过**：`gofmt -w` **不保留 CRLF**（实测它会把 CRLF 文件整体改写成 LF ⇒ 几百行假 diff），
所以做法是 —— 取索引版（LF）⇒ `gofmt` ⇒ 把结果**转回 CRLF** 写回工作区 ⇒ 只改了 3 处注释缩进（12 行）。

---

## 6. 顾虑 / 觉得还没测到的地方

1. **⚠️ `SetStatusGuarded` 不检查租约是否过期**（守卫只有 `lease_token = ?`）——
   与 `ReleaseMaintenance` 同口径（ABA 防护靠令牌）。后果：「**已过期但还没被接管**」的维护租约**仍能落状态**。
   这是**有意的**（与 I-4 同一条口径），但 **T53.12 没有钉这条边界**（只钉了「令牌对不上 ⇒ 一个字都不写」）。
   ⇒ 若将来认为「过期的租约不许再落状态」，需要再加一条用例 + 一处守卫改动 —— **留给协调方拍板**。
2. **⚠️ `withoutFresh` 是「静默丢弃」**：调用方只传 `fresh` 时拿到的是**空切片 + nil 错误**，
   **分不清**「没有候选」与「被过滤光了」。⇒ Task 2 的 worker 若误传 `fresh`，会拿到「没活干」而不是报错。
   （这正是裁决要的行为，但**调用方侧要有心理准备**。）
3. **⚠️ SQLite 的 T53.3 / T53.7 在库层面是串行的**（`db.SetMaxOpenConns(1)`）⇒ 证明的是
   「**UPDATE 的 WHERE 守卫互斥**」，**不是真并发下的原子性** ⇒ 真并发那一条只能靠 Postgres（协调方已知，本轮不变）。
4. **⚠️ 本机没有 gcc ⇒ 跑不了 `go test -race`** ⇒ 并发正确性仍只有代码审查 + 用例背书。
5. **⚠️ Postgres 实现必须照抄 `WithClock`（Go 的时钟，不是数据库时间）** ⇒ 否则 T53.6 的
   「到期时刻 == 实现自己的现在 + TTL」在 Postgres 侧会失真（数据库 `now()` 与 Go 时钟漂移）⇒ **Task 3 的硬前提**。
6. **⚠️ T53.10 的三个子场景用了三种不同的状态**（`need_refresh` / `quota_exhausted` / `suspect`）——
   原因：**一次认领会领走「所有」候选**（不只一条）⇒ 状态不同才能把子场景隔离开。
   ⇒ 写 Postgres 侧的套件时**要照抄这个结构**，否则断言会互相干扰。
7. **⚠️ T53.6 的 `Truncate(time.Second)` 是实现口径的一部分**（实现把到期时刻截断到整秒）
   ⇒ Postgres 实现**也必须截断到整秒**，否则这条断言会漂。
8. **报告落盘**：本轮报告写在 `.superpowers/`（gitignore ⇒ 不进提交）；
   **另在 `docs/orchestration/reports/P5-3-task1-fix1-report.md` 存了一份同样的内容并提交**（沿用协调方上一轮
   「报告要落两处、只有 docs 那份进 git」的约定；**没有改动任何既有的 docs 文件**，也没碰方案文件）。
9. **没做的事**（明确写出来）：
   - **没有**改 `schema.sql`（不加列、不加迁移）✅
   - **没有**改 `SetStatus` 的实现与语义 ✅（M82 的回归用例仍是绿的）
   - **没有**碰任何 worker 文件（`refresh.go` 等）✅ —— Task 2 的活
   - **没有**动 `internal/usage/usage_test.go`（只核对 ⇒ 三条契约 `Record`/`Summary`/`Events` 都已在共享套件里 ⇒ 不需要改）✅
   - **没有**改 `internal/pool/pooltest/suite.go` 里 T53.1~T53.5 / T53.7 / T53.8 的断言语义 ✅
   - **没有**改方案文件、卡片字段 ✅
   - **没有**实现 Postgres（Task 3）✅

---

## 7. 复现命令

```bash
cd D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL
go build ./... && go vet ./...
go test ./internal/pool/... ./internal/token/... ./internal/usage/... -count=1
go test ./internal/pool/sqlite/ -count=1 -run TestStoreSuite -v
go test ./internal/pool/sqlite/ -count=1 -run TestSetStatus_NonInUseWithResidualTokenClearsLease -v
git show :internal/pool/store.go | gofmt -d          # 空 = 干净
git show :internal/pool/sqlite/sqlite.go | gofmt -d  # 空 = 干净
git show :internal/pool/pooltest/suite.go | gofmt -d # 空 = 干净
git show :internal/pool/sqlite/sqlite_test.go | gofmt -d # 空 = 干净
```

STATUS: DONE_WITH_CONCERNS
