# P5-3 · Task 1 修复轮 1/5 复评报告（范围复评）

- 复评对象：提交 `a4d21bd`（实现）+ `753ba05`（报告留档）
- 复评包：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/review-d7a9997..753ba05.diff`
- 简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-1-fix1-brief.md`
- 实现者自述：`docs/orchestration/reports/P5-3-task1-fix1-report.md`
- 上一轮评审（本轮要复查的四条原文）：`docs/orchestration/reports/P5-3-task1-review.md`
- 复评人：**独立复核** —— 验收命令全部自己重跑；**六条变异全部自己重做**（其中一条是**故意期待它不红**的「假阴性探测」）；另跑五个一次性探针。
- ⚠️ **复评期间没有改动仓库里 `internal/**` 的任何一行**（`git diff --name-only -- internal/` 为空）；全部变异在**仓库外的干净拷贝**上做（`D:/tmp/p53/repo`），临时目录已删。

---

## 0. 两条结论

| 项 | 结论 |
|---|---|
| **四个 Important** | **四条全部关掉**（I-1 ✅ / I-2 ✅ / I-3 ✅ / I-4 ✅），没有一条是「关了一半」。 |
| **本轮新问题** | **Critical 0 · Important 2 · Minor 4**。两个 Important **都不是实现缺陷**，而是「修复的前提本身」留下的**下一棒（Task 2/Task 3）必须知道的边界**（一个已被协调方自己发现，一个是我新发现的「同类缺口复发」）。 |
| **规格结论** | **✅ 可以进 Task 2**（但 Task 2 的 brief 必须带上 §3 的两条 Important 与 §5 的顾虑）。 |

> 上一轮的三个 Minor（M-2 事务用例 / M-3 死代码 / M-4 limit 语义）也**顺手关掉了**：T53.10 新增、套件里的 `_ = ctx` 已删、`ClaimForMaintenance` 的注释已写明「limit 限的是候选数」。

---

## 1. 四个 Important 逐条

### I-1 · T53.6 丢了「到期时刻 = 现在 + TTL」这条牙（规格降级） ⇒ ✅ **已关掉**

- **位置**：`internal/pool/pooltest/suite.go:436~476`（新断言在 `:454~461`）；形状变更在 `suite.go:30~40`（`type Clock{Now, Advance}`）、`suite.go:42~46`（`RunStoreSuite` 的 `open` 形状）、`suite.go:56`（`openStore`）、`internal/pool/sqlite/sqlite_test.go:78~95`（SQLite 侧 `open`）。
- **怎么关的**：套件的 `open` 第二个返回值从「只会推时钟的函数」升级成 `pooltest.Clock{Now, Advance}` ⇒ **套件能读到实现自己的时钟**。T53.6 的断言改成
  `want := clk.Now().Add(time.Minute).Truncate(time.Second)`（`suite.go:457`）⇒ 与实现同口径（实现是 `nowSec().Add(ttl).Truncate(time.Second)`，`sqlite.go:876~877`）⇒ **TTL 的大小被精确钉死**。
- **为什么我认为它真的关掉了**（不是只看注释）：我自己在仓库外的拷贝上把 TTL 写死成 **90 秒** ⇒ **T53.6 立刻变红**（详见 §4 的 RX-1），消息是
  `维护租约的到期时刻 = 2026-12-01 12:01:30 +0000 UTC,想要 2026-12-01 12:01:00 +0000 UTC`。
  ⇒ 上一轮「TTL 一律 90 秒 / 30 秒整套用例全绿」的规格降级**确认已修复**。
- **顺带**：旧的「两次认领之差 == 2 分钟」写法整段删掉了；`Truncate(time.Second)` 在注释里写明了理由。

### I-2 · `SetStatus` 会把维护租约清掉 ⇒ 「认领 ⇒ 独占」在 worker 改状态时断裂 ⇒ ✅ **已关掉**

- **位置**：
  - 接口：`internal/pool/store.go:304~319`（新增 `SetStatusGuarded(ctx, id, st, until, reason, leaseToken) error`）；
  - 实现：`internal/pool/sqlite/sqlite.go:978~1013`（一条 UPDATE 同时改状态 + 清租约两列，`WHERE id = ? AND lease_token = ?`；影响行数 ≠ 1 ⇒ `pool.ErrLeaseLost`）；
  - 交互写进注释：`store.go:274~276`（「落状态请用 `SetStatusGuarded`……普通 `SetStatus` 在新状态不是 `in_use` 时会**清掉租约两列** ⇒ 维护租约当场消失 ⇒ 别的节点能抢同一个号」）；
  - 用例钉死：`suite.go:737~783`（T53.12）。
- **怎么关的**：走的是协调方 §3 的裁决 —— **不改 `SetStatus` 的 M82 语义**（`sqlite.go:1027~1045` 一字未动，`TestSetStatus_NonInUseWithResidualTokenClearsLease` 仍 PASS），**另加一个带守卫的原语**。
- **为什么我认为它真的关掉了**：
  1. **守卫有牙**：我把它改成 `WHERE id = ?`（并同步去掉参数）⇒ **只有 T53.12 变红**（RX-2）；
  2. **「租约被消费」有牙**：我把 UPDATE 的 SET 列表里那两列 `lease_token = NULL, lease_expires_at = NULL` 删掉 ⇒ **T53.10 + T53.12 双红**（RX-5）⇒ 「状态与租约在同一条语句里改、不存在中间态」这句话有测试背书；
  3. **「状态与租约两列在同一条 UPDATE」** ⇒ 结构上就不存在「状态改了、租约还在」的中间态。
- **遗留的、但我判定为「不是缺陷」的一处**：`SetStatusGuarded` 的守卫**不核对过期**（见 §3 N-1 / §5 顾虑）。

### I-3 · 认领 `fresh` 的号会被请求路径顶掉 ⇒ 前提靠注释约定，接口不拦 ⇒ ✅ **已关掉**

- **位置**：`internal/pool/sqlite/sqlite.go:865~872`（`claimForMaintenance` 开头 `statuses = withoutFresh(statuses)` → 再判 `len(statuses) == 0`）、`sqlite.go:903~918`（`withoutFresh` 自由函数）；接口注释 `store.go:270~273`（「**实现层会直接去掉 statuses 里的 fresh** —— 调用方传了也没用」）；用例 `suite.go:701~735`（T53.11）。
- **怎么关的**：由**代码**保证（不是靠注释提醒）⇒ 调用方传 `fresh` 也没用。
- **为什么我认为它真的关掉了**：我把 `statuses = withoutFresh(statuses)` 那一行删掉（保留函数体）⇒ **只有 T53.11 变红**（RX-3），消息是 `只传 fresh 时认领数 = 1,想要 0(维护认领永远不碰 fresh)`。
- **顺带确认**（探针 P4/P5）：只传 `fresh` ⇒ 拿到 `nil` 切片 + `nil` 错误（**静默丢弃**，见 §3 N-2）；T53.11 另外钉住了「那个 `fresh` 的号仍然能被请求路径领走」⇒ 维护确实压根没碰它。

### I-4 · `store.go` 的注释与实现不符，且没有用例钉这条语义 ⇒ ✅ **已关掉**

- **位置**：接口注释 `store.go:295~303`；实现注释 `sqlite.go:948~960`（实现本身**一个字没改**）；用例 `suite.go:785~833`（T53.13）。
- **怎么关的**：注释改成实现真正的口径（「**只核对 `lease_token`，不核对租约是否过期**」+ 两条边界写明），并用 T53.13 把两条边界各钉一条：
  - 「已过期但**尚未被接管**」⇒ 归还**返回 nil**（`suite.go:800~804`）；
  - 「已过期且**已被接管**（令牌换了）」⇒ 旧令牌归还 ⇒ **`ErrLeaseLost`**（ABA 防护，`suite.go:822~830`）。
- **为什么我认为它真的关掉了**：我给 `ReleaseMaintenance` 的 SQL 加上 `AND lease_expires_at > ?`（并同步多传一个参数）⇒ **只有 T53.13 变红**（RX-4）⇒ 这条边界**有牙**，Postgres 侧照着写另一种语义会被套件抓住。

---

## 2. 本轮引入的新问题

### Critical

**无。**

### Important

**N-1 · `SetStatusGuarded` 的「过不过期」这条边界：注释**没说**、实现**没做**、套件**没钉** ⇒ 与 I-4 同类的问题在第三个原语上复发**
- 位置：`internal/pool/store.go:304~319`（注释只写「令牌对不上 ⇒ `pool.ErrLeaseLost`」，**完全没提过期**）vs `internal/pool/sqlite/sqlite.go:995~1001`（守卫只有 `lease_token = ?`，**不核对 `lease_expires_at`**）；`suite.go` 里**没有**任何一条用例钉这条边界（T53.12 只钉了「令牌对不上 ⇒ 一个字都不写」）。
- **证据（假阴性探测 RX-6）**：我给 `SetStatusGuarded` 的 SQL 加上 `AND lease_expires_at > ?`（并同步多传一个 `toDBTime(now)`）⇒ **整套 T53.1~T53.13 一个都没红（退出码 0）** ⇒ **契约套件抓不住这条边界**。
- **失败场景**：Task 3 的 Postgres 实现者照着接口注释写，**完全可以**顺手加一个过期守卫（这在直觉上很自然：「租约都过期了还让我改状态？」）⇒ SQLite 侧「过期但未被接管的租约**仍能落状态**」、Postgres 侧「不能」⇒ **两套实现静默分叉**，而契约套件**不会报警**。这正是 I-4 当时的翻版（I-4 的建议就是「把注释改精确 + 在契约套件里补一条把它钉死」）。
- **建议（下一轮或 Task 3 前，二选一）**：
  1. 在 `store.go` 的 `SetStatusGuarded` 注释里**明写**「⚠️ **只核对 `lease_token`，不核对租约是否过期** —— 与 `ReleaseMaintenance` 同口径」（照 `ReleaseMaintenance` 注释的写法），并在契约套件里补一条钉住它；**或**
  2. 明确裁决「过期的租约不许再落状态」，那就给实现加 `AND lease_expires_at > ?` 并补用例。
  - ⛔ **不许**维持现状：注释与实现都不说 ⇒ 正是 I-4 被判 Important 的原因。
- **注**：这条**不影响 SQLite 侧当前行为的安全性**（见 §5 顾虑 1：实测「已被接管的旧持有者」**写不进**状态），它影响的是**跨实现的语义一致性**。

**N-2 · 维护租约覆盖不到 `fresh` 的号 ⇒ **额度巡检**拿不到跨节点独占（协调方已自己发现并裁决「保持现状」；我补一个残留风险）**
- 位置：`internal/pool/sqlite/sqlite.go:869`（`withoutFresh`）vs `internal/pool/quota.go:186~202`（`applyQuota`：**只对 `fresh` 的号下架** —— `cur.Status != StatusFresh ⇒ return nil`；`q.Remaining == 0` 才 `SetStatus(quota_exhausted)`）。
- **事实**：`QuotaChecker` 是三个巡检 worker 里**唯一**会对 `fresh` 的号改状态的（`RefreshWorker` 认领 `need_refresh`（`refresh.go:165`）、`ExpiryScanner` 认领 `cooldown/quota_exhausted/suspect`（`expiry.go:107`）—— **这两个都兼容 `withoutFresh`，不受影响**）。⇒ **额度路径拿不到维护租约 ⇒ 拿不到跨节点独占**。
- **残留风险（我补的，协调方的裁决里没提）**：额度 worker 的事务内重读（`cur.Status != StatusFresh`）在 Postgres 的 READ COMMITTED 下只能挡住「重读之前就已提交」的情况 ⇒ **重读之后、UPDATE 之前**请求路径把号领走（`status → in_use`）的窗口仍然存在 ⇒ 额度 worker 的 `SetStatus(quota_exhausted)` 会把在途请求的租约两列清掉（M82 口径）⇒ **在途请求归还时 `ReleaseLease` 命中 0 行 ⇒ `ErrLeaseLost`**（用量/错误归因丢失）。⚠️ 但**不会造成重复借出**（号已落 `quota_exhausted`，请求路径只领 `fresh`）⇒ 我判为「重要但可接受」。
- **建议**：Task 2 的 brief 里给额度下架加一个 `status = 'fresh'` 的 CAS 守卫（`UPDATE … WHERE id = ? AND status = 'fresh'`，命中 0 行就跳过）⇒ 把窗口彻底关掉；否则至少把这条写进 Task 2 的已知取舍。

### Minor

**N-3 · `withoutFresh` 是「静默丢弃」⇒ 调用方分不清「没候选」与「被过滤光」**
- 位置：`internal/pool/sqlite/sqlite.go:869~872`（过滤后为空 ⇒ `return nil, nil`）。
- **实测（探针 P4）**：只传 `[fresh]` ⇒ **认领数 0、错误 `nil`、返回的切片是 `nil`** ⇒ 调用方**拿不到任何信号**说明「你传的 status 全被过滤了」。
- **对下一棒的坑**：Task 2 的 worker 若误传 `fresh`（或把 `fresh` 混在列表里），会拿到「**没活干**」而不是报错 ⇒ 表现为「巡检静默不干活」，排障时很难看出是参数写错。
- **建议**：(a) Task 2 的 worker **只传非 `fresh` 的状态集合**，并加一条 worker 侧的自检日志；(b) 或者实现层在「过滤后为空但过滤前非空」时返回一个**可识别的哨兵错误**（但这会改契约语义 ⇒ 要协调方拍板，本轮**不许**擅自改）。

**N-4 · `SetStatusGuarded` 不校验「租约类型」与「账号状态」⇒ 接口注释里那句「请求租约(in_use 的号)不要用它」在实现层**不成立***
- 位置：`internal/pool/store.go:317`（「这是『维护租约』专用的原语 —— 请求租约(in_use 的号)不要用它」）vs `sqlite.go:995~1001`（守卫只有 `id` + `lease_token`）。
- **实测（探针 P3）**：账号已被**请求路径**领走（`status = in_use`，租约令牌 T）时，拿 T 去调 `SetStatusGuarded` ⇒ **返回 `nil`（成功！）**、状态被改、**请求租约被清掉**。
- **为什么只算 Minor**：授权就是「持有令牌」；请求路径本来就有 `ReleaseLease(token, next)`（能改状态 + 清租约）⇒ 能力上没有新增越权面。⇒ **但注释的口气比实现强**，建议把注释改成「⚠️ **实现不校验租约类型** —— 拿请求租约的令牌调它也会成功（并把请求租约清掉）⇒ 调用方自己保证只用维护租约的令牌」。

**N-5 · T53.6 把「截断到整秒」这个**实现细节**钉进了契约 ⇒ Postgres 侧必须照抄，否则套件会飘**
- 位置：`suite.go:457`（`want := clk.Now().Add(time.Minute).Truncate(time.Second)`）+ `suite.go:452~453` 的注释。
- **失败场景**：Task 3 的 Postgres 实现若按微秒/毫秒精度存到期时刻 ⇒ T53.6 精确相等断言失败 ⇒ **不是语义错、只是精度差**，但会被当成实现 bug 反复折腾。
- **另一层**：T53.6 是在 `ClaimForMaintenance` **返回之后**才读 `clk.Now()` ⇒ **实现的时钟必须在整个调用期间是冻结的**（SQLite 侧靠 `WithClock` 注入，Postgres 侧也必须注入）⇒ 这是 Task 3 的硬前提（实现者报告 §6.5/§6.7 已写，但**没进卡片**）。
- **建议**：把这句写进 Task 3 的验收标准：「Postgres 实现必须提供可注入的 Go 时钟（照抄 `WithClock`），且到期时刻**截断到整秒**」。

**N-6 · `SetStatusGuarded` **消费**租约 ⇒ 同一个租约只能落一次状态**
- 位置：`store.go:313~314`（「⚠️ **租约被消费** —— 改完状态，租约两列被清空(不用再调 `ReleaseMaintenance`)」）；`sqlite.go:995~1001`。
- **失败场景**：Task 2 的 worker 若「先 `SetStatusGuarded` 落状态、之后又想 `ReleaseMaintenance` 归还」⇒ 第二次调用返回 `ErrLeaseLost`（T53.12 已把这个语义钉住：归还旧令牌 ⇒ `ErrLeaseLost`）⇒ **worker 拿到一个看起来像「租约丢了」的假错误**。
- **建议**：Task 2 的 worker 纪律写死：**一次认领 ⇒ 恰好一次收尾**（`SetStatusGuarded` **或** `ReleaseMaintenance`，二选一），并且**不要**把 `ErrLeaseLost` 当成「租约被抢」的信号（要先看是不是自己已经消费过了）。

---

## 3. 我自己重跑的验收命令与变异证据

### 3.1 验收（全部自己重跑，`OPENAI_*` 全部 unset）

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
$ go build ./...        → 无输出（通过）
$ go vet ./...          → 无输出（通过）
$ go test ./internal/pool/... ./internal/token/... ./internal/usage/... -count=1
ok  	gptrgtry/internal/pool	4.586s
ok  	gptrgtry/internal/pool/authrefresh	0.137s
ok  	gptrgtry/internal/pool/errmap	0.422s
ok  	gptrgtry/internal/pool/imgquota	0.140s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.491s
ok  	gptrgtry/internal/token	1.516s
ok  	gptrgtry/internal/usage	1.516s

$ go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v
--- PASS: TestStoreSuite (0.99s)
    （13 条子用例**逐条** PASS —— T53.1 基本 CRUD / T53.2 状态与计数 / T53.3 原子领号 /
      T53.4 租约归还与续租 / T53.5 到期回收(维护租约不许被误伤) / T53.6 维护认领 /
      T53.7 维护认领互斥 / T53.8 维护归还 / T53.9 维护租约可过期 / T53.10 事务内可调用 /
      T53.11 维护不碰 fresh / T53.12 落状态带租约守卫 / T53.13 归还不核对过期）
ok  	gptrgtry/internal/pool/sqlite	2.300s

$ go test ./internal/pool/sqlite/ -count=1 -run TestSetStatus_NonInUseWithResidualTokenClearsLease -v
--- PASS（⇒ M82 的口径没被动）
```

格式（**看索引**，工作区是 CRLF）：

```
git show :internal/pool/store.go            | gofmt -d   → 空
git show :internal/pool/sqlite/sqlite.go    | gofmt -d   → 空
git show :internal/pool/pooltest/suite.go   | gofmt -d   → 空
git show :internal/pool/sqlite/sqlite_test.go | gofmt -d → 空
```

改动边界：`git diff --name-only d7a9997..753ba05` = 5 个文件（4 个代码 + 1 份 docs 报告）⇒ **没有**碰 `internal/pool/sqlite/schema.sql`、`internal/pool/{refresh,lease,quota,expiry,loader,import,state}.go`、`internal/token/**`、`internal/usage/**`、`go.mod/go.sum`、`cmd/gateway/**`、卡片字段。✅
凭据扫描：`git diff d7a9997..753ba05 -- internal/` 里没有任何邮箱 / 口令 / token 字面量；新增代码的错误文本只有 `id` 与状态名（「带租约改状态 id=%d: %w」「状态 %q 不在词表里」）⇒ **无凭据、无邮箱回显**。✅

### 3.2 六条变异（**全部自己重做**）

**做法（纪律）**：把仓库**逐字节**拷到**仓库外**的干净目录 `D:/tmp/p53/repo`（不动工作区一个字节）；每条：改 → 跑 `go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v` → 用 **pristine 副本**逐字节还原 → **核对 sha1**；**没有**用 `git checkout --` / `git restore`；临时目录用完即删。

- 变异前 sha1 = 还原后 sha1 = **`1eaa1e2ea55dddc0ed71bc5386dea7097a77e7fd`**（`internal/pool/sqlite/sqlite.go`，六条全部一致）
- 命令（六条一样）：
  `unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID; go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v`

| # | 锚点（文件:行号） | 命中数 | 改成了什么 | **红在** | 还原 sha1 |
|---|---|---|---|---|---|
| **RX-1**（I-1 复核） | `sqlite.go:869~877`（`statuses = withoutFresh(statuses)` … `expires := now.Add(ttl).Truncate(time.Second)` **整段带上下文**） | **1** | `expires := now.Add(90 * time.Second).Truncate(time.Second)`（= TTL 写死 90 秒） | **T53.6 维护认领** —— `suite.go:459: 维护租约的到期时刻 = 2026-12-01 12:01:30 +0000 UTC,想要 2026-12-01 12:01:00 +0000 UTC(实现自己的现在 + TTL)(id=1)`；附带 T53.9 | `1eaa1e2e…` ✅ |
| **RX-2**（I-2 复核） | `sqlite.go:999~1000`（`WHERE id = ? AND lease_token = ?` + 参数行末尾的 `leaseToken`） | **1** | `WHERE id = ?`，并**同步**去掉参数列表末尾的 `leaseToken`（参数个数一起改，否则是运行时 SQL 错误 ⇒ 假红） | **T53.12 落状态带租约守卫（只有它）** —— `suite.go:751: 错令牌改状态的错误 = <nil>,想要 ErrLeaseLost` | `1eaa1e2e…` ✅ |
| **RX-3**（I-3 复核） | `sqlite.go:869`（`statuses = withoutFresh(statuses)`） | **1** | **只删这一行**（`withoutFresh` 函数保留 ⇒ 变成没人调用的包级函数 ⇒ Go 不报错） | **T53.11 维护不碰 fresh（只有它）** —— `suite.go:712: 只传 fresh 时认领数 = 1,想要 0(维护认领永远不碰 fresh)` | `1eaa1e2e…` ✅ |
| **RX-4**（I-4 复核） | `sqlite.go:962~964`（`ReleaseMaintenance` 的 SQL + 参数行） | **1** | 加 `AND lease_expires_at > ?` 并**同步**多传一个 `toDBTime(now)` | **T53.13 归还不核对过期（只有它）** —— `suite.go:802: 过期但未被接管的租约归还错误 = 租约已失效,想要 nil(id=1)` | `1eaa1e2e…` ✅ |
| **RX-5**（本轮自加 · 验「租约被消费」有牙） | `sqlite.go:996~999`（UPDATE 的 SET 列表里的 `lease_token = NULL, lease_expires_at = NULL`） | **1** | 去掉那两列（状态照改、租约不清） | **T53.10 事务内可调用 + T53.12 落状态带租约守卫** —— `suite.go:674 / suite.go:781: 归还已消费的维护租约的错误 = <nil>,想要 ErrLeaseLost` | `1eaa1e2e…` ✅ |
| **RX-6**（本轮自加 · **故意期待它不红**的假阴性探测） | `sqlite.go:999~1000`（同 RX-2 的锚点） | **1** | 给 `SetStatusGuarded` 加 `AND lease_expires_at > ?` 并**同步**多传一个 `toDBTime(now)` | **一个都没红（退出码 0，整套 T53.1~T53.13 全 PASS）** ⇒ **套件抓不住「SetStatusGuarded 到底核不核对过期」** ⇒ 见 **N-1** | `1eaa1e2e…` ✅ |

⚠️ **锚点纪律的实证**：RX-1 的第一版锚点只写 `now := s.nowSec()` + `expires := now.Add(ttl).Truncate(time.Second)` 两行 ⇒ **命中数 = 2**（`renewLease` 里有一模一样的两行）⇒ **脚本中止、没有硬改**；改成带上下文（`withoutFresh` 那几行）的整段锚点后命中数 = 1 ✅。

### 3.3 五个一次性探针（跑完即删，仓库零痕迹）

探针只用来回答「**修复的前提本身对不对**」，不判规格。

| 探针 | 问的问题 | 实测结果 | 结论 |
|---|---|---|---|
| **P1** | 「**已过期但尚未被接管**」的租约，`SetStatusGuarded` 还能不能落状态？ | **能**（返回 `nil`，状态落成 `fresh`） | 这是被选定的语义（与 `ReleaseMaintenance` 同口径）。**安全**：此时**没有别人持有这个号** ⇒ 没人会同时动它 ⇒ 不会造成重复借出。 |
| **P2** | 「**已被接管**（别人重新认领、令牌换了）」的旧持有者还能不能写状态？ | **不能** —— 返回 `ErrLeaseLost`，且**状态一个字没变**（仍是 `need_refresh`） | ✅ **守卫有效**：令牌一换就写不进去 ⇒ 「旧持有者覆盖新持有者」这条路被堵死。 |
| **P3** | 请求路径（`in_use`）的租约令牌能不能被 `SetStatusGuarded` 用？ | **能** —— 返回 `nil`（成功），状态被改、**请求租约被清掉** | ⚠️ 实现**不校验租约类型** ⇒ 见 **N-4**（判 Minor：令牌即授权，请求路径本来就有 `ReleaseLease` 这个能力）。 |
| **P4** | `withoutFresh` 是不是「静默丢弃」？ | 是：**认领数 0、错误 `nil`、切片是 `nil`** | ⚠️ 分不清「没候选」与「被过滤光」⇒ 见 **N-3**。 |
| **P5** | 维护租约在身时，请求路径领不走？ | 维护认领 `fresh` ⇒ **0 条**（被 `withoutFresh` 挡掉）；`need_refresh` 的号维护认领后，请求路径**本来也领不到**（它只领 `fresh`） | ✅ 两边的人群天然不交叠 ⇒ I-3 的裁决成立。 |

---

## 4. 规格结论

### **✅ Task 1（修复轮 1）可以进 Task 2。**

理由：

1. **简报逐条落实**：§4.1（`Clock` 形状 + T53.6 改写）、§4.2（`SetStatusGuarded` 接口 + 实现）、§4.3（`withoutFresh` + 调用点 + 接口注释）、§4.4（`ReleaseMaintenance` 注释）—— **全部照抄到位**，没有自行发挥；§5 的六条用例（T53.6 / T53.9 / T53.10~T53.13）全部落地。
2. **上一轮的四个 Important 全部关掉，且每一条我都能用变异证明它「有牙」**（RX-1~RX-4）。
3. **上一轮的三个 Minor 也顺手关掉了**（M-2 事务用例 → T53.10；M-3 死代码 → 已删；M-4 limit 语义 → 已写进注释）。
4. **硬约束全部守住**：没改 `schema.sql`；没改 `SetStatus` 的 M82 语义（回归用例仍 PASS）；没碰 worker 文件；没碰 `internal/token/**`、`internal/usage/**`；显式 pathspec 提交；注释中文、标识符英文；无凭据、无邮箱回显；测试全部离线（`OPENAI_*` 全 unset）。

### 进 Task 2 之前，协调方需要拍板/落笔的三件事

1. **N-1（Important）**：给 `SetStatusGuarded` 的「过不过期」定口径 —— 要么注释写明 + 补一条用例，要么实现加过期守卫 + 补用例。**建议在派发 Task 2 之前就做掉**（Task 3 的 Postgres 实现是照着这套契约写的，缺口留着就会分叉）。
2. **N-2（Important）**：额度巡检路径的取舍写进 Task 2 的 brief（保持现状 + 已知残留窗口，或加 `status='fresh'` 的 CAS 守卫）。
3. **N-3 / N-6（Minor）**：Task 2 的 worker 纪律写死两条 ——
   - **只传非 `fresh` 的状态集合**（否则静默不干活）；
   - **一次认领 ⇒ 恰好一次收尾**（`SetStatusGuarded` **或** `ReleaseMaintenance`，二选一），且不要把「自己已消费过租约」误判成「租约被抢」。

---

## 5. 顾虑

1. **「已过期但未被接管」的租约仍能落状态（`SetStatusGuarded`）—— 我判定这个取舍是对的**，但请记住它**没有被任何用例钉住**（RX-6 已证明套件抓不住）⇒ **要么补注释 + 补用例，要么实现加守卫**（N-1）。同时提醒：这条边界本身**不危险**（P1/P2 已实测：没有别人持有 ⇒ 写了也安全；被别人接管了就写不进去）。
2. **`Truncate(time.Second)` 与「可注入的冻结时钟」是 Task 3 的硬前提**（N-5）—— Postgres 实现若用数据库的 `now()` 或微秒精度，T53.6 会飘。**建议写进 Task 3 的验收标准**，不要只留在实现者的报告里。
3. **SQLite 的 `db.SetMaxOpenConns(1)` ⇒ T53.3 / T53.7 在 SQLite 上证明的是「UPDATE 的 WHERE 守卫互斥」，不是真并发下的原子性**（协调方已知，本轮不变）⇒ **真并发只能靠 Postgres（Task 3）**。
4. **本机没有 gcc ⇒ `go test -race` 跑不了** ⇒ 并发正确性仍然只有「代码审查 + 用例」背书；我这一轮也没能补上（`RX-*` 全是单线程的语义变异）。
5. **额度巡检那条路仍然没有跨节点独占**（N-2）—— 协调方已裁决「保持现状」，我认同（动作幂等、且**不会造成重复借出**），但残留窗口是「在途请求的归还变成 `ErrLeaseLost`」⇒ 建议 Task 2 顺手加个 CAS 守卫。
6. **`SetStatusGuarded` 不校验租约类型**（N-4）—— 现在只是注释比实现强；若将来有别的调用方拿请求令牌调它，会静默把在途请求的租约清掉。
7. **本轮的实现提交没有碰 `internal/pool/{refresh,quota,expiry}.go`** —— 这三个 worker 里，`RefreshWorker`（`need_refresh`）与 `ExpiryScanner`（`cooldown/quota_exhausted/suspect`）的目标状态**都与 `withoutFresh` 兼容**（不受影响），**只有 `QuotaChecker` 的目标人群是 `fresh`**（N-2）。这条兼容性结论是我读代码得出的，**Task 2 的 brief 应当据此分头处理**，不要一刀切。
8. **报告落盘两份**（`.superpowers/…` 那份被 gitignore，只有 `docs/` 那份进 git）—— 沿用既有约定，不是缺陷；**以本文件为准**。

---

## 6. 复评纪律自查

- 验收命令**全部自己重跑**（`go build` / `go vet` / `go test ./internal/pool/... ./internal/token/... ./internal/usage/...` / `go test -run TestStoreSuite -v` / M82 回归），`OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID` **全部 unset**；**没有**访问任何真实域名或数据库。
- **六条变异全部自己重做**（RX-1~RX-6），其中 RX-6 是**故意期待它不红**的假阴性探测；每条记录了锚点、命中数、命令、红的用例、还原 sha1（全部 = `1eaa1e2ea55dddc0ed71bc5386dea7097a77e7fd`）。
- 锚点纪律：命中数 ≠ 1 ⇒ **中止**（RX-1 的第一版锚点命中 2，已中止并改写）；**还原用 pristine 副本 + sha1 核对**，**没有**用 `git checkout --` / `git restore`。
- 变异与探针**全部在仓库外的干净拷贝**上做 ⇒ **仓库里 `internal/**` 一个字节都没改**（结束时 `git diff --name-only -- internal/` 为空，`git status` 只多了本报告一个未跟踪文件）。
- 临时目录（`D:/tmp/p53`、`D:/tmp/p53-mut`）**用完即删**；探针文件（`zz_probe_test.go`）只存在于临时拷贝里，已删。
- **没有**改动卡片 `docs/orchestration/tasks/P5-3.md` 的 `status` / `stage` / `agent` 字段；**没有**提交任何东西。
- 本报告**不含**任何真实邮箱 / 密码 / token / TOTP 密钥 / 代理口令 / DSN 口令（测试里出现的邮箱一律 `example.invalid`）。
