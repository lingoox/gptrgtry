# P5-3 · Task 1 报告 —— 两个维护租约原语 + `pool.Store` 的共享契约套件

- 卡片：`docs/orchestration/tasks/P5-3.md`（Task 1）
- 简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-1-brief.md`（与卡片 §执行细则 内联版逐字一致）
- 起点提交：`e63eefc`（开工前 `go build ./... && go vet ./...` 基线干净）
- **实现提交：`932296b`**（`feat(pool): 两个维护租约原语 + pool.Store 的共享契约套件`）
- 状态：**DONE_WITH_CONCERNS**（顾虑见 §6，都是「本机环境/后续任务」性质的，不是本任务的实现缺陷）

### 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE_WITH_CONCERNS**（顾虑见 §6，共 7 条；**没有一条是本任务的实现缺陷**） |
| 改动文件 | `internal/pool/store.go`（**只加**两个接口方法，+37/−0）、`internal/pool/sqlite/sqlite.go`（两个原语 + `maintenanceCandidateIDs` + `WithTx` 注释一行）、`internal/pool/pooltest/suite.go`（**新建**，593 行）、`internal/pool/sqlite/sqlite_test.go`（`TestStoreSuite`，+17/−0） |
| **没有**改 | `internal/usage/usage_test.go`（**只核对**：三条契约 `Record`/`Summary`/`Events` 都已在套件里 ⇒ 一个字没改 ⇒ 不入提交）、`internal/pool/{lease,refresh,quota,expiry,loader,import,state}.go`、`internal/token/**`、`internal/usage/{sqlite,memory,usage}.go`、`go.mod`/`go.sum`、`cmd/gateway/**`、卡片字段 |
| 提交 | `932296b` feat(pool): 两个维护租约原语 + pool.Store 的共享契约套件 |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**（31 个包） |
| 格式 | 四个文件 `git show :<file> \| gofmt -d` ⇒ **全空**（工作区是 CRLF，只看索引版） |
| 用例 | T53.1~T53.9 **九条全 PASS**（`go test -v` 输出见 §2） |
| 变异自证 | P53-M2 / M3 / M4 / M5 / M8 **五条全部按预期变红**，每条都还原并核对 sha1 一致（`7049a3e5…`），`git status` 干净（见 §3） |
| import 边界 | `internal/pool/pooltest` **只 import `gptrgtry/internal/pool`**（不 import sqlite ⇒ 无循环）；`internal/pool` 的 import 一个没动 |

---

## 1. 逐条对照（简报 §1~§9）

### Step 0 · 基线

- `git rev-parse HEAD` → `e63eefc6a4ae49fa0958f8803e7b1a5ff56b5a24` ✅ 与派发时给的起点一致。
- `go build ./... && go vet ./...` → 全绿（基线干净）。

### Step 1 · `internal/pool/store.go`：接口加两个方法

- 在 `ReclaimExpiredLeases` 那行**后面**追加了 `ClaimForMaintenance` / `ReleaseMaintenance` 两个方法及其注释，
  缩进一个 Tab（接口里的方法都是 Tab 缩进）✅。
- 注释**逐字照抄**简报 §4.1（含「为什么需要它」「认领不改变 status」「到期依据是 lease_expires_at」
  「limit <= 0 表示不限」「返回值是 []Lease」「事务内可调用」这几段要点）。
- **既有方法一个没动**：`git diff --stat` 显示本文件只 +37 行、0 删除 ✅。

### Step 2 · `internal/pool/sqlite/sqlite.go`：两个原语的 SQLite 实现

- 全部**逐字照抄**简报 §4.2：`ClaimForMaintenance`（顶层开事务 / 事务内复用外层事务）、
  私有 `claimForMaintenance`（吃 `querier`，与 `acquireLease` 同款拆法）、
  自由函数 `claimMaintenance`（带守卫的 UPDATE）、
  `ReleaseMaintenance`（用 `s.q`，与 `ReleaseLease` 同款口径）。
- `maintenanceCandidateIDs`（自由函数）放在 `candidateIDs` 附近 ✅；
  `LIMIT` 用占位符（不拼字面量、不额外 import strconv）✅。
- 位置：`ReclaimExpiredLeases` 之后、`// ---- 状态与计数 ----` 之前（简报建议位置）✅；
  **没有新建 `sqlite_maint.go`** ✅。
- `WithTx` 的注释里那句「事务内可用」清单已补上 `ClaimForMaintenance / ReleaseMaintenance` ✅。

### Step 3 · `internal/pool/pooltest/suite.go`：契约套件（新建）

- **放成独立的普通包**（`package pooltest`）—— 理由就是简报 §5.1：
  Go 不许 import 别的包的测试文件，Postgres 实现在 `internal/pool/postgres/`（另一个目录）⇒
  套件留在 `internal/pool/contract_test.go` 的话 Postgres 侧根本拿不到 ⇒「契约」名存实亡。
- `RunStoreSuite(t, open)` 的**签名逐字照抄**简报 §5.2，
  `open` 的形状是 `func(t *testing.T) (pool.Store, func(time.Duration))`（第二个返回值用来推实现自己的时钟，T53.9 要用）。
- 九条用例（T53.1~T53.9）逐条实现，**每条用例开头都 `s, advance := open(t)`** ⇒ 每条用例一份自己的库，互不污染。
- 硬规矩自查：
  - **零 `time.Sleep`** —— 时间一律靠 `advance` 推 ✅；
  - 邮箱一律 `example.invalid`（`testEmail()` 统一生成），token 一律 `test-access-token` / `test-refresh-token`，
    设备 id 一律 `test-device-<n>` ⇒ **没有任何真实凭据** ✅；
  - 断言失败时**只打 id，不打邮箱** ✅；
  - 并发用例（T53.3 / T53.7）**真并发**：用 `chan struct{}` 同时放行两个 goroutine，
    结果用 channel 收集（`sync.WaitGroup` + buffered channel），**没有无锁写同一个变量** ✅。

### Step 4 · `internal/pool/sqlite/sqlite_test.go`：把套件跑在 SQLite 上

- 加了 `TestStoreSuite`（逐字照抄简报 §5.3），并 import `gptrgtry/internal/pool/pooltest`
  （无循环：pooltest → pool，pool 不 import sqlite）✅。
- 直接复用该文件里已有的 `testDSN(t)` / `baseTime`，**没有另写一份** ✅。

### Step 5 · `internal/usage/usage_test.go`：**只核对，不改**

核对结论（简报 §6 的三条）：

| 契约 | 在套件里的位置 | 结论 |
|---|---|---|
| `Record` | `usage_test.go:20 / 34 / 48 / 66 …`（9 个子测试都在用） | ✅ 在 |
| `Summary` | `usage_test.go:25 / 39 / 57 / 89 …` | ✅ 在 |
| `Events` | `usage_test.go:114`（「时间窗口是闭区间且只返回本主体」那条里） | ✅ 在 |

共享套件本身也已经在：`usage_test.go:16` 的 `runStoreSuite(t, newStore func(t *testing.T) Store)`，
下面挂着 9 个子测试（记一次成功请求 / 记一次失败请求 / 按张数记不是按请求数记 / 主体之间不串 /
没有任何记录时给零值 / 空主体与负张数都不许落 / 时间窗口是闭区间且只返回本主体 / 时刻归一到 UTC 整秒 /
亚秒级边界与另一个实现对齐）—— 与简报描述**逐条吻合**。

⇒ **一个字都没改**（`internal/usage/usage_test.go` **没有出现在提交里**，符合简报 §9 的要求）。

### Step 6 · 验收命令（简报 §8）

```
go build ./...                    ✅
go vet ./...                      ✅
go test ./internal/pool/... ./internal/usage/... -count=1   ✅ 全绿
go test ./... -count=1            ✅ 全绿（31 个包）
```

⚠️ 跑测试前 `OPENAI_*` 全部 `unset`（`OPENAI_API_KEY / OPENAI_ACCESS_TOKEN / OPENAI_BASE_URL /
OPENAI_ORG_ID / OPENAI_ORGANIZATION / OPENAI_PROJECT / OPENAI_SESSION_KEY / OPENAI_REFRESH_TOKEN`），
测试**没有**去 auth.openai.com 换 token。

⚠️ 格式检查**看索引**（工作区是 CRLF，`gofmt -l` 会把整仓 CRLF 文件都列出来，是噪声）：

```
git show :internal/pool/store.go          | gofmt -d   → 空
git show :internal/pool/sqlite/sqlite.go  | gofmt -d   → 空
git show :internal/pool/pooltest/suite.go | gofmt -d   → 空
git show :internal/pool/sqlite/sqlite_test.go | gofmt -d → 空
```

⚠️ `gofmt -w` **只对新建的 `pooltest/suite.go` 跑过一次**（它本来是 LF）——
因为实测 **`gofmt -w` 不保留 CRLF**（它会把 CRLF 文件整体改写成 LF ⇒ 几百行假 diff），
所以三个 CRLF 文件一律**没跑** `gofmt -w`，只按索引版本核对。

### Step 7 · 变异自证（见 §3）

### Step 8 · 提交

```
git add -- internal/pool/store.go internal/pool/sqlite/sqlite.go \
          internal/pool/pooltest/suite.go internal/pool/sqlite/sqlite_test.go
git commit -m "feat(pool): 两个维护租约原语 + pool.Store 的共享契约套件"
```

⇒ `932296b`。**显式 pathspec，没有 `git add -A`** ✅；`internal/usage/usage_test.go` 未改 ⇒ 未入提交 ✅。
（报告本身另起一个提交落进 `docs/orchestration/reports/`，因为 `.superpowers/` 被 gitignore。）

---

## 2. 九条用例的运行证据

命令（`OPENAI_*` 已清空）：

```
go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v
```

输出行（逐字）：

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
--- PASS: TestStoreSuite (0.22s)
    --- PASS: TestStoreSuite/T53.1_基本_CRUD (0.03s)
    --- PASS: TestStoreSuite/T53.2_状态与计数 (0.03s)
    --- PASS: TestStoreSuite/T53.3_原子领号 (0.02s)
    --- PASS: TestStoreSuite/T53.4_租约归还与续租 (0.02s)
    --- PASS: TestStoreSuite/T53.5_到期回收(维护租约不许被误伤) (0.03s)
    --- PASS: TestStoreSuite/T53.6_维护认领 (0.03s)
    --- PASS: TestStoreSuite/T53.7_维护认领互斥 (0.02s)
    --- PASS: TestStoreSuite/T53.8_维护归还 (0.03s)
    --- PASS: TestStoreSuite/T53.9_维护租约可过期 (0.03s)
PASS
ok  	gptrgtry/internal/pool/sqlite	1.567s
```

逐条要点（每条都有牙）：

| 用例 | 断言的核心 | 变异时谁红 |
|---|---|---|
| T53.1 基本 CRUD | id>0；四个字段原样读回；按邮箱取到**同一条**；重复邮箱 ⇒ `ErrEmailExists`；不存在 ⇒ `ErrNotFound`；`UpdateAccount` 改 `DeviceID` 而**状态不变**；`ListAccounts` 严格按 id 升序 | — |
| T53.2 状态与计数 | `SetStatus` 三件套（状态 / `StatusUntil` / `LastError`）；403 计数 1→2（**原子累加**）；`UsedCount` 1→2；额度 5；**`SetQuota(nil)` ⇒ `ImageRemaining == nil`**（不是 0） | M3/M8 会间接红 |
| T53.3 原子领号 | 两个 goroutine 同时领同一个号 ⇒ **恰好一个成功**、另一个 `ErrNoAvailableAccount` | — |
| T53.4 租约归还与续租 | 令牌非空；续租后到期时刻**更晚**；错令牌续租 ⇒ `ErrLeaseLost`；归还后状态 `fresh`；**ABA**（重复归还）⇒ `ErrLeaseLost`；错令牌归还 ⇒ `ErrLeaseLost` | — |
| T53.5 到期回收 | 显式未来时刻 ⇒ 只回收 **1** 条；A 回 `fresh`；**B 仍是 `need_refresh` 且还持着维护租约**（再认领拿到 0 条） | **M2 / M3 / M5 / M8** |
| T53.6 维护认领 | 拿到 1 条、id 对、令牌非空、到期时刻是整秒；**认领不改状态**；`ReleaseMaintenance` **成功**（⇒ 证明租约列确实被盖上了） | **M3 / M5** |
| T53.7 维护认领互斥 | 两个 goroutine 同时认领 ⇒ 结果集**不重叠** **且并集 == 那 3 个 id** | **M2 / M5** |
| T53.8 维护归还 | 归还成功；**状态不变**；错令牌 ⇒ `ErrLeaseLost`；**ABA** 重复归还 ⇒ `ErrLeaseLost` | **M3 / M4 / M5** |
| T53.9 维护租约可过期 | 租约未到期 ⇒ 再认领 0 条；`advance(2m)` ⇒ 再认领 1 条 | **M2 / M3 / M5** |

### 两处「按简报实现、但写法上做了调整」的地方（都写在这里，不藏）

1. **T53.6 的「`ExpiresAt` == 库里的『现在』+ 1 分钟」**
   —— 套件**拿不到实现的时钟**（`open` 只给 `advance`，不给「现在是多少」），
   而套件是**要被 Postgres 实现复用**的（那时库里的「现在」不是固定的 2026-12-01），
   ⇒ 写死一个绝对时刻会让套件在 Postgres 侧直接失效。
   ⇒ 改成**等价但可移植**的写法：断言「**推 2 分钟 ⇒ 到期时刻也推 2 分钟**」
   （`again[0].ExpiresAt.Sub(claims[0].ExpiresAt) == 2*time.Minute`），
   再加两条「到期时刻非零」「到期时刻是整秒」。
   这条与「到期时刻 = 存储的现在 + TTL」在数学上等价（TTL 固定 1 分钟、时钟被精确推进），
   但**不依赖套件知道时钟的绝对值**。
2. **T53.5 的「显式的未来时刻」**
   —— 同样不能写死绝对时刻（Postgres 侧的真时钟会跑到 2026-12-01 之后），
   ⇒ 传 `lease.ExpiresAt.Add(time.Minute)`（**相对租约自己的到期点**往后推一点），
   它必然晚于 A 的租约到期 ⇒ 必然触发回收。

---

## 3. 五条变异的自证记录（简报 §7）

**做法**：变异前先把工作区的 `internal/pool/sqlite/sqlite.go` **逐字节**拷一份到系统临时目录
（⚠️ 不能用 `git show HEAD:<file>` 还原 —— 那是 LF，工作区是 CRLF，sha1 必然对不上）；
每条变异：改 → 跑 `go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v` → **还原** → 核对 sha1。

- **变异前 sha1（= 还原后 sha1）**：`7049a3e5a12ab8fb11daef83700c5674b28955c3`
- 五条全部还原完毕，最终 sha1 仍是 `7049a3e5a12ab8fb11daef83700c5674b28955c3`，`git status` 干净 ✅
- 临时脚本与临时文件在系统临时目录里，**用完即删**（不在仓库内，仓库里没留任何痕迹）✅

### P53-M2 · 去掉「租约空着或已过期」那段守卫（**两处同去**）

| 项 | 内容 |
|---|---|
| 锚点 1 命中数 | **1**（`claimMaintenance` 的 UPDATE 那两行） |
| 锚点 2 命中数 | **1**（`maintenanceCandidateIDs` 的 SELECT 那两行） |
| 配套删除 | 两处紧随其后的 `args = append(args, toDBTime(now))`（否则参数个数对不上 ⇒ 运行时 SQL 错误 ⇒ **假红**） |
| 改成什么 | UPDATE 与 SELECT 都只留 `status IN (...)`，租约守卫整段去掉 |
| **红在** | **T53.7 维护认领互斥**（判据）✅ —— `suite.go:514: 账号 id=1 被认领了 2 次,想要 1 次` |
| 附带红 | T53.5（`suite.go:414: 再认领数 = 1,想要 0(维护租约还没到期)`）、T53.9（`suite.go:576: 再认领数 = 1,想要 0(租约还没到期)`） |
| 说明 | 守卫全去掉 ⇒ 候选查询不再排除「已被认领的行」，于是 T53.5/T53.9 里「再认领一次」也拿到了行 —— 与简报 §7 的预判一致，**主判据仍是 T53.7 红** ✅ |
| 还原后 sha1 | `7049a3e5a12ab8fb11daef83700c5674b28955c3`（与变异前一致）✅ |

### P53-M3 · 认领时顺手改了 status

| 项 | 内容 |
|---|---|
| 锚点命中数 | **1** |
| 改成什么 | `UPDATE accounts SET status = 'in_use', lease_token = ?, …`（status 是**字面量** ⇒ 参数个数不变 ⇒ 不会有 SQL 错误） |
| **红在** | **T53.6 维护认领**（判据）✅ —— `suite.go:448: 认领后状态变成了 "in_use",想要 "need_refresh"(id=1)` |
| 附带红 | T53.5（`suite.go:390: 回收条数 = 2,想要 1(只该回收请求租约那一条)`）、T53.8（`suite.go:546: 归还后状态变成了 "in_use",想要 "need_refresh"(id=1)`）、T53.9（`suite.go:587: 推进时钟后认领数 = 0,想要 1(租约已过期)`） |
| 还原后 sha1 | `7049a3e5a12ab8fb11daef83700c5674b28955c3` ✅ |

### P53-M4 · 归还时不核对令牌

| 项 | 内容 |
|---|---|
| 锚点命中数 | **1** |
| 改成什么 | `WHERE lease_token = ?` 整段去掉（SQL 只剩 `UPDATE accounts SET lease_token = NULL, …`） |
| **红在** | **T53.8 维护归还**（判据，**只有它红**，最干净的一条）✅ —— `suite.go:550: 归还错令牌的错误 = <nil>,想要 ErrLeaseLost` |
| 还原后 sha1 | `7049a3e5a12ab8fb11daef83700c5674b28955c3` ✅ |

### P53-M5 · 不设租约（只 SELECT 不 UPDATE）

| 项 | 内容 |
|---|---|
| 锚点命中数 | **1** |
| 改成什么 | 跳过那条认领 UPDATE：`ok, err := true, error(nil)` |
| **红在** | **T53.6 维护认领**（`suite.go:454: 归还维护租约 id=1: 租约已失效`）**和 T53.7 维护认领互斥**（`suite.go:514: 账号 id=1 被认领了 2 次,想要 1 次`）—— **两条判据都红** ✅ |
| 附带红 | T53.5（`suite.go:414`）、T53.8（`suite.go:537: 归还维护租约 id=1: 租约已失效`）、T53.9（`suite.go:576`） |
| ⚠️ **与简报的偏差（必须说明）** | 简报 §7 的原文写的是 `ok, err := true, error(nil)`，但那样 `token`（`token := util.NewUUID()`）会变成**未使用的局部变量** ⇒ **编译失败** ⇒ 按简报自己的判据那是**假红** ⇒ 我在变异里加了一行 `_ = token` 让它编译得过（**变异语义不变**：仍然跳过那条 UPDATE）。 |
| 还原后 sha1 | `7049a3e5a12ab8fb11daef83700c5674b28955c3` ✅ |

### P53-M8 · 回收时去掉 `status='in_use'` 的条件

| 项 | 内容 |
|---|---|
| 锚点命中数 | **1** |
| 改成什么 | `WHERE lease_expires_at IS NOT NULL AND lease_expires_at <= ?`（去掉 `status = 'in_use' AND`） |
| **红在** | **T53.5 到期回收(维护租约不许被误伤)**（判据，**只有它红**）✅ —— `suite.go:390: 回收条数 = 2,想要 1(只该回收请求租约那一条)`（维护租约那行被误回收 ⇒ 返回值不再是 1，且 B 的状态被改了） |
| 还原后 sha1 | `7049a3e5a12ab8fb11daef83700c5674b28955c3` ✅ |

### 变异纪律自查

- 五条锚点**命中数都 = 1**（脚本里硬断言，≠1 直接中止）✅；
- **没有一条是编译失败或 panic**（都是真正的断言红）✅；
- 每条跑完立刻还原并核对 sha1 ✅；五条跑完 `git status` 干净 ✅；
- 还原**没有**用 `git checkout --` / `git restore`（用的是工作区字节副本 + sha1 核对）✅；
- 临时脚本与临时文件都在系统临时目录，**用完即删**，仓库里零痕迹 ✅。

---

## 4. 提交号

| 提交 | 内容 |
|---|---|
| `932296b` | 实现：两个维护租约原语 + `pool.Store` 共享契约套件（4 个文件，+810/−1） |
| （本报告所在的提交） | 报告留档：`docs/orchestration/reports/P5-3-task1-report.md` —— 它的提交号由回话给出（文件里写自己的哈希是自引用，无解） |

---

## 5. 没有做的事（明确写出来）

- **没有碰** `internal/pool/lease.go / refresh.go / quota.go / expiry.go / loader.go / import.go / state.go`（Task 2 的地盘）✅
- **没有碰** `internal/token/**`、`internal/usage/{sqlite.go,memory.go,usage.go}`（Task 4 的地盘）✅
- **没有碰** `go.mod` / `go.sum`（没引新依赖）✅
- **没有碰** `cmd/gateway/**`（Task 5 的地盘）✅
- **没有碰** `docs/**`（除了本报告的留档文件）、`.superpowers/**`（只写报告）✅
- **没有碰** 卡片的 `status / stage / agent` 字段（由协调方统一改写）✅
- **没有实现 Postgres**（Task 3；本机没有 Postgres / docker / psql）✅
- **没有实现 `internal/token` / `internal/usage` 的 Postgres 版**（Task 4）✅
- **没有改 `internal/usage/usage_test.go`**（核对下来不需要改 ⇒ 不入提交）✅
- **没有改 `pool.Store` 的既有方法**（只在末尾追加两个）✅

---

## 6. 顾虑 / 风险（请协调方与用户过目）

1. **⚠️ SQLite 的两个并发用例在「库层面」其实是串行的。**
   SQLite 实现把连接池压到 1（`db.SetMaxOpenConns(1)`）⇒ T53.3 / T53.7 的两个 goroutine 虽**同时起跑**，
   但两个事务在 SQLite 内部被**串行化**执行（第二个等第一条连接）。
   ⇒ 这两条用例证明的是「**认领的原子性由 UPDATE 的 WHERE 守卫保证**」（而不是真正的行锁竞争）。
   真并发（两台机器同时抢）只能靠 Postgres 侧复跑同一套套件来验 —— 那是 Task 3 的事。
2. **⚠️ 本机没有 gcc ⇒ `go test -race` 跑不了** ⇒ 并发正确性只能靠「代码审查 + 用例」，没有 race detector 的背书。
3. **⚠️ 维护租约与请求租约**共用 `lease_token / lease_expires_at` **两列**
   （这是简报 §4.1 明确拍板的）。今天不撞，因为请求路径只领 `fresh` 的号，维护只领 `need_refresh / quota_exhausted / cooldown`。
   ⇒ **将来若有人给非 `fresh` 的号盖请求租约，两种租约会互相顶掉** —— Task 2 改造 worker 时要盯住这条。
4. **⚠️ T53.6 / T53.5 的断言写法与简报原文略有出入**（见 §2 末尾两条说明）：原因是套件**拿不到实现的时钟**，
   写死绝对时刻会让套件在 Postgres 侧（真时钟）失效。语义等价，但**与简报字面不同** —— 特此说明。
5. **⚠️ `ReleaseMaintenance` 不检查租约是否过期**（只核对 `lease_token`）——
   这是简报 §4.2 的原文口径（与 `ReleaseLease` 的 `status='in_use'` 守卫不同）。
   后果：一个**已过期**的维护租约仍可被原持有者归还（把别人的新租约清掉？—— 不会：
   过期后号被接管 ⇒ `lease_token` 已被换掉 ⇒ 旧令牌对不上 ⇒ `ErrLeaseLost`）。
   但「租约过期后、原持有者仍能归还」这条边界，**契约套件没有钉**（T53.8 没覆盖），留给 Task 3 决定要不要补。
6. **Postgres 侧的真实验收需要人工提供环境**（卡片已记：本机没有 Postgres / docker / psql）——
   Task 3 的 Postgres 实现应当在没有 DSN 时 `t.Skip`，以保证仓库的 `go test ./...` 仍然全离线全绿。
7. **本报告与 `docs/orchestration/reports/P5-3-task1-report.md` 是同一份内容的两处落盘**（`.superpowers/` 被 gitignore）。

---

## 7. 复现命令（供下一棒 / 人工核验）

```bash
cd D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_ORG_ID OPENAI_ORGANIZATION OPENAI_PROJECT OPENAI_SESSION_KEY OPENAI_REFRESH_TOKEN
go build ./... && go vet ./...
go test ./internal/pool/... ./internal/usage/... -count=1
go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v
git show :internal/pool/store.go | gofmt -d          # 空 = 干净
git show :internal/pool/sqlite/sqlite.go | gofmt -d  # 空 = 干净
git show :internal/pool/pooltest/suite.go | gofmt -d # 空 = 干净
git show :internal/pool/sqlite/sqlite_test.go | gofmt -d # 空 = 干净
```
