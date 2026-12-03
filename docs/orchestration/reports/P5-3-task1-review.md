# P5-3 · Task 1 评审报告 —— 两个维护租约原语 + `pool.Store` 的共享契约套件

- 评审对象：实现提交 `932296b`（+ 报告提交 `fc646a6`）
- 评审起点：`fc646a6`（评审前 `git rev-parse HEAD` = `fc646a63df8e6964e4ed16d06c5821eb6678c864`，工作区干净）
- 简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-1-brief.md`（与卡片 `docs/orchestration/tasks/P5-3.md` 的「执行细则」一致）
- 实现者报告：`docs/orchestration/reports/P5-3-task1-report.md`
- 评审人：**独立复核** —— 验收命令全部自己重跑，五条变异全部自己重做（另加四条自选变异），另跑四个一次性探针。

---

## 0. 两个结论

| 项 | 结论 |
|---|---|
| **规格符合性** | **❌（一处降级，其余全数符合）** —— Step 1~8 全对；T53.1~T53.5 / T53.7~T53.9 九条全对且都有牙；**T53.6 被改写成「推 2 分钟 ⇒ 到期时刻跟着推 2 分钟」，brief 明确要求的「`ExpiresAt` == 库里的『现在』+ 1 分钟」不再被断言**（实测：把 TTL 改成 90 秒或 30 秒，整套用例**照样全绿**）⇒ 该条按 brief 的判据（"把你实现里的关键判断去掉，用例必须变红"）是**降级**，必须补回。 |
| **代码质量** | **需修改** —— 实现本身忠实、干净、无凭据残留、注释到位；但**契约层有 4 处缺口**（下面 Important 1~4），其中 Important 2 / 3 直接关系到本卡的核心前提「认领租约 ⇒ 巡检 worker 不会同时动同一个号」，且**契约套件没有一条用例钉住它们**。 |

> 没有 Critical。实现者对两处偏离 brief 的写法做了**显式披露**（报告 §2 末尾），这一点是加分项 —— 问题不在隐瞒，在于那处偏离确实丢了牙。

---

## 1. 逐条对照（brief §2 Step 1~8 与 §5.4 T53.1~T53.9）

### 1.1 Step 1~8

| Step | brief 要求 | 实际 | 结论 |
|---|---|---|---|
| Step 1 | `internal/pool/store.go` **只加**两个接口方法（`ClaimForMaintenance` / `ReleaseMaintenance`）及注释；加在 `ReclaimExpiredLeases` 之后；一个 Tab 缩进 | `store.go:259-295`，追加在 `ReclaimExpiredLeases`（`:258`）之后；`git diff --stat` = **+37 / −0**（既有方法一个没动） | ✅ |
| Step 2 | `internal/pool/sqlite/sqlite.go`：两个原语 + `maintenanceCandidateIDs`（照抄 §4.2）；`WithTx` 注释补一行 | `sqlite.go:840`（顶层，开事务 / 事务内复用）、`:865`（私有，吃 `querier`）、`:904`（带守卫的 UPDATE）、`:934`（`ReleaseMaintenance`，用 `s.q`）、`:675`（`maintenanceCandidateIDs`，自由函数，挨着 `candidateIDs`）；`WithTx` 注释清单已加两个方法（`sqlite.go:248-253`）。**没有新建 `sqlite_maint.go`** | ✅ |
| Step 3 | 新建 `internal/pool/pooltest/suite.go`（普通包，可被 import） | `package pooltest`，只 import `gptrgtry/internal/pool`（**不 import sqlite ⇒ 无循环**）；`go test ./...` 输出 `? gptrgtry/internal/pool/pooltest [no test files]` | ✅ |
| Step 4 | `internal/pool/sqlite/sqlite_test.go` 加 `TestStoreSuite`，复用已有的 `testDSN(t)` | `sqlite_test.go:77-91`，逐字照抄 brief §5.3；复用已有的 `testDSN` / `baseTime`，没另写一份 | ✅ |
| Step 5 | `internal/usage/usage_test.go` **只核对** | 三条契约 `Record` / `Summary` / `Events` 都在；**一个字没改**，也没出现在提交里 | ✅ |
| Step 6 | 验收命令全绿；格式**看索引** | 见 §2 自己重跑的结果 | ✅ |
| Step 7 | 五条变异自证（锚点唯一 / 真红 / 还原 sha1 一致 / `git status` 干净） | 我自己重做五条，**红在的用例与报告完全一致**（见 §3） | ✅ |
| Step 8 | 显式 pathspec 提交；`usage_test.go` 不入提交 | `git diff --name-only 8ec9aa4..fc646a6` = 5 个文件（4 个代码 + 1 个报告），**无 `internal/usage/usage_test.go`** | ✅ |

**改动边界核对**：`git diff --name-only 8ec9aa4..fc646a6` 只有

```
docs/orchestration/reports/P5-3-task1-report.md
internal/pool/pooltest/suite.go
internal/pool/sqlite/sqlite.go
internal/pool/sqlite/sqlite_test.go
internal/pool/store.go
```

⇒ **没有**碰 `internal/pool/{lease,refresh,quota,expiry,loader,import,state}.go`、`internal/token/**`、`internal/usage/{sqlite,memory,usage}.go`、`go.mod`/`go.sum`、`cmd/gateway/**`、卡片状态字段。✅

### 1.2 T53.1~T53.9

| 用例 | brief 要求的断言 | 实际 | 有牙？ | 结论 |
|---|---|---|---|---|
| T53.1 | id>0 / 四字段原样 / 按邮箱同一条 / 重复邮箱 `ErrEmailExists` / 不存在 `ErrNotFound` / `UpdateAccount` 只改 `DeviceID` 且状态不变 / `ListAccounts` id 升序 | 全有；额外把重复邮箱那条的 `DeviceID` 换掉（`suite.go:117-124`）—— **必要且正确**：`schema.sql:20` 的 `device_id` 是 UNIQUE，不换会撞错约束 | ✅ | ✅ |
| T53.2 | `SetStatus` 三件套 / `IncrementForbidden` 1→2 / `IncrementUsed` 1→2 / 额度 5 / **`SetQuota(nil)` ⇒ `ImageRemaining == nil`** | 全有，`suite.go:173-257` | ✅ | ✅ |
| T53.3 | 两 goroutine 同时领同一号 ⇒ 恰好一个成功、另一个 `ErrNoAvailableAccount`；不许 `time.Sleep`；结果用 channel 收 | `suite.go:266-309`，`chan struct{}` 放行 + buffered channel + WaitGroup | ⚠️ 见 Minor 1（SQLite 上库层面串行） | ✅（用例本身符合） |
| T53.4 | 令牌非空 / 续租更晚 / 错令牌续租 `ErrLeaseLost` / 归还后 `fresh` / ABA `ErrLeaseLost` / 错令牌 `ErrLeaseLost` | `suite.go:311-353` 全有 | ✅ | ✅ |
| T53.5 | 显式未来时刻 ⇒ 只回收 1 条；A 回 `fresh`；**B 状态不变且仍持租约**（再认领拿到 0 条） | `suite.go:362-416` 全有；未来时刻改用 `lease.ExpiresAt.Add(time.Minute)`（见下） | ✅（P53-M8 实测变红） | ✅（**偏离 2：接受**） |
| T53.6 | 拿到 1 条 / id 对 / 令牌非空 / **`ExpiresAt` == 库里的「现在」+ 1 分钟** / 认领不改状态 / `ReleaseMaintenance` 成功 | `suite.go:418-471`：**`ExpiresAt` 断言被换成「推 2 分钟 ⇒ 到期时刻跟着推 2 分钟」+ 非零 + 整秒** | ❌ **丢牙**（见 Important 1） | ❌ |
| T53.7 | 两 goroutine 同时认领 ⇒ 结果集不重叠 **且**并集 == 那 3 个 id | `suite.go:473-523` 全有 | ⚠️ 同 Minor 1 | ✅（用例本身符合） |
| T53.8 | 归还成功 / 状态不变 / 错令牌 `ErrLeaseLost` / ABA `ErrLeaseLost` | `suite.go:525-556` 全有 | ✅（P53-M4 实测变红） | ✅ |
| T53.9 | 未到期再认领 0 条 → `advance(2m)` → 再认领 1 条 | `suite.go:558-592`；**零 `time.Sleep`** | ✅ | ✅ |

### 1.3 两处偏离 brief 的写法 —— 我的判断

**偏离 1（T53.6 的 `ExpiresAt` 断言）：不等价，且丢了牙 —— 判 ❌。**

- 实现者的理由（套件拿不到实现的时钟，写死绝对时刻会让同一套件在 Postgres 侧失效）**方向是对的**：`open` 只返回 `(store, advance)`，套件确实不知道「库里的现在」是多少，硬写 `2026-12-01 12:01:00` 到了 Postgres 侧必然失效。
- 但**结论不能只靠「到期时刻跟着时钟走」**：这条断言对「TTL 到底加了多少」是**不变量**——把实现改成「到期时刻 = 现在」或「TTL 一律 90 秒 / 30 秒」，两次认领的到期时刻差**仍然是 2 分钟**。
- **实测证据**（我自己加的变异，见 §3）：
  - `X-MC`：TTL 一律 90 秒（调用方给的是 1 分钟）⇒ **退出码 0，零个用例变红**；
  - `X-MD`：TTL 一律 30 秒 ⇒ **退出码 0，零个用例变红**。
  - brief 原来的写法（`ExpiresAt == 库里的现在 + 1 分钟`）**会**抓住这两个。
- ⇒ brief §5.4 写的「每条都要有牙：把你实现里的关键判断去掉，用例必须变红」这条判据，**T53.6 现在不满足**。
- 修法（挑一种，都不破坏可移植性）：
  1. **给 `open` 加第三个返回值**（实现自己的时钟）：`open func(t *testing.T) (pool.Store, func(time.Duration), func() time.Time)`，然后 T53.6 直接断言 `claims[0].ExpiresAt.Sub(now()) == time.Minute`。SQLite 侧返回注入的 `now`；Postgres 侧返回 `now()`。**最精确，推荐**。
  2. 或者用 `advance` **夹逼**：认领 TTL=1min → `advance(30s)` ⇒ 再认领必须拿到 **0** 条（还没到期）→ 再 `advance(30s)` ⇒ 必须拿到 **1** 条（到期了）⇒ 把 TTL 钉进 (30s, 60s]，比现在的 (0, 2min] 紧得多，且仍然可移植。

**偏离 2（T53.5 的「未来时刻」）：等价，且有牙 —— 判 ✅。**

- `future := lease.ExpiresAt.Add(time.Minute)`（`suite.go:384`）是从**租约自己的到期点**推出来的，不依赖「库里的现在」是几点 ⇒ 对 Postgres 侧的真时钟同样成立。
- 咬合度实测：P53-M8（回收去掉 `status='in_use'`）⇒ **只有 T53.5 变红**（「回收条数 = 2,想要 1」），正是 brief 指定的判据。✅
- 这条偏离**保留**。

**P53-M5 的偏离（加 `_ = token`）：接受。** brief 原文 `ok, err := true, error(nil)` 会让 `token` 变成未使用的局部变量 ⇒ **编译失败** ⇒ 按 brief 自己的判据那是「假红」。加 `_ = token` 后语义不变（仍然跳过那条 UPDATE），实测 T53.6 + T53.7 双红，正是 brief 指定的判据。✅

---

## 2. 我自己重跑的验收（不信报告）

```
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_ORG_ID \
      OPENAI_ORGANIZATION OPENAI_PROJECT OPENAI_SESSION_KEY OPENAI_REFRESH_TOKEN

go build ./...     → 无输出（通过）
go vet ./...       → 无输出（通过）
go test ./... -count=1 → 31 个包全 ok，无 FAIL
go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v
    --- PASS: TestStoreSuite (0.71s)
        --- PASS: TestStoreSuite/T53.1_基本_CRUD (0.08s)
        --- PASS: TestStoreSuite/T53.2_状态与计数 (0.10s)
        --- PASS: TestStoreSuite/T53.3_原子领号 (0.07s)
        --- PASS: TestStoreSuite/T53.4_租约归还与续租 (0.07s)
        --- PASS: TestStoreSuite/T53.5_到期回收(维护租约不许被误伤) (0.08s)
        --- PASS: TestStoreSuite/T53.6_维护认领 (0.07s)
        --- PASS: TestStoreSuite/T53.7_维护认领互斥 (0.07s)
        --- PASS: TestStoreSuite/T53.8_维护归还 (0.07s)
        --- PASS: TestStoreSuite/T53.9_维护租约可过期 (0.08s)
```

格式（**看索引**，工作区是 CRLF）：

```
git show :internal/pool/store.go            | gofmt -d   → 空
git show :internal/pool/sqlite/sqlite.go    | gofmt -d   → 空
git show :internal/pool/pooltest/suite.go   | gofmt -d   → 空
git show :internal/pool/sqlite/sqlite_test.go | gofmt -d → 空
```

凭据扫描：`git diff 8ec9aa4..fc646a6 -- internal/` 里只有 `testDSN(t)` 一个匹配（是测试库路径函数，不是 DSN 口令）；邮箱一律 `xxx@example.invalid`，令牌一律 `test-access-token` / `test-refresh-token`，设备 id 一律 `test-device-<n>`；错误文本只打 `id`，不打邮箱。✅

---

## 3. 我自己重做的变异（9 条）

**纪律**：变异前把工作区文件**逐字节**拷到系统临时目录（不是 `git show HEAD:<file>` —— 那是 LF，工作区是 CRLF，sha1 必然对不上）；每条：改 → 跑 `go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v` → 拷回 → **核对 sha1**；**没有**用 `git checkout --` / `git restore`；变异期间没提交任何东西；临时文件用完即删；结束时 `git status` 干净、`sha1sum internal/pool/sqlite/sqlite.go` = `7049a3e5a12ab8fb11daef83700c5674b28955c3`（与变异前一致）。

| 变异 | 改了什么 | 变红的用例 | brief 指定的判据 | 判定 |
|---|---|---|---|---|
| **P53-M2** | 「租约空着或已过期」那段守卫**两处同去**（UPDATE + SELECT），并同步删掉两处 `args = append(args, toDBTime(now))` | **T53.5 / T53.7 / T53.9** | 判据 = T53.7 红 | ✅ 红在指定用例 |
| **P53-M3** | 认领时顺手 `status = 'in_use'`（字面量，参数个数不变） | **T53.6 / T53.5 / T53.8 / T53.9** | 判据 = T53.6 红 | ✅ 红在指定用例 |
| **P53-M4** | 归还时不核对令牌（去掉 `WHERE lease_token = ?`） | **T53.8（只有它红）** | 判据 = T53.8 红 | ✅ 红在指定用例 |
| **P53-M5** | 不设租约（跳过那条 UPDATE，加 `_ = token` 保证编译得过） | **T53.6 / T53.7 / T53.5 / T53.8 / T53.9** | 判据 = T53.6 + T53.7 红 | ✅ 两条判据都红 |
| **P53-M8** | 回收时去掉 `status = 'in_use'` 条件 | **T53.5（只有它红）** | 判据 = T53.5 红 | ✅ 红在指定用例 |
| **X-MA**（我加） | 认领时忽略 TTL（到期时刻 = 现在） | T53.5 / T53.7 / **T53.9** | — | TTL 被抓住（靠 T53.9） |
| **X-MB**（我加） | TTL 一律用默认 5 分钟（忽略调用方给的 1 分钟） | **T53.9（只有它红）** | — | 被抓住 |
| **X-MC**（我加） | TTL 一律 90 秒 | **一个都没红（退出码 0）** | — | ⚠️ **套件抓不住** → Important 1 |
| **X-MD**（我加） | TTL 一律 30 秒 | **一个都没红（退出码 0）** | — | ⚠️ **套件抓不住** → Important 1 |

⇒ **报告里那五条变异的记录属实**（锚点唯一、真红、还原 sha1 一致）；**另外，brief 没要求的「TTL 到底加了多少」这一条，套件抓不住**。

---

## 4. 前提链审查：「认领租约 ⇒ 巡检 worker 不会同时动同一个号」

这是本卡的地基，我顺着链子逐环节读了一遍代码，并用四个一次性探针（跑完即删）实测。

| 环节 | 结论 |
|---|---|
| **候选查询与 UPDATE 的守卫是否一致** | ✅ 一致。`maintenanceCandidateIDs`（`sqlite.go:675`）的 `SELECT` 条件与 `claimMaintenance`（`sqlite.go:904`）的 `UPDATE` 守卫**逐字相同**（`status IN (...)` 且 `lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= now`）。少一个条件就会「白跑一趟」，这里没有。 |
| **是否真互斥** | ✅ 原子性靠 UPDATE 的 WHERE 守卫：两个节点都 SELECT 到同一个 id 时，**先到的 UPDATE 盖上 `lease_token`，后到的 UPDATE 命中 0 行 ⇒ 跳过**（`sqlite.go:884-889` 的 `continue`）。实测（P53-M2 去掉守卫）⇒ T53.7 立刻红 ⇒ 守卫在起作用。 |
| **`ReleaseMaintenance` 的语义** | ⚠️ **只核对 `lease_token`，不核对是否过期**。实测：① 过期但**还没被接管** ⇒ 归还**成功（nil）**；② 过期**且被接管** ⇒ 旧令牌对不上 ⇒ `ErrLeaseLost` ✅（ABA 防护是有效的）。⚠️ `store.go:291` 的注释写的是「令牌对不上(已被别人接管 / **已过期**) ⇒ ErrLeaseLost」——**「已过期」那一半与实现不符**（见 Important 4）。 |
| **租约到期判定口径** | ✅ 与请求租约同口径：`lease_expires_at <= now`（`<=`，与 `ReclaimExpiredLeases` 一致）；`ReleaseLease` / `RenewLease` 也用同一对列。 |
| **与 `ReclaimExpiredLeases`（只动 `in_use`）会不会打架** | ✅ **不会**。`ReclaimExpiredLeases`（`sqlite.go:810`）的 WHERE 带 `status = 'in_use'`，而维护租约的行状态是 `need_refresh` / `quota_exhausted` / `cooldown` ⇒ 回收碰不到它。实测（P53-M8 去掉该条件）⇒ **只有 T53.5 变红**，正是 brief 要它钉的那条。 |
| **⚠️ 但 `SetStatus` 会把维护租约清掉** | ❌ **实测确认**：`SetStatus`（`sqlite.go:964-982`）的 SQL 是 `lease_token = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_token END` ⇒ **只要落一个非 `in_use` 的状态，维护租约当场被清掉**。探针实测：认领 → `SetStatus(id, need_refresh)` → 再认领拿到 **1** 条（说明租约没了）→ `ReleaseMaintenance` 返回 **`ErrLeaseLost`**。⇒ **Important 2**。 |
| **⚠️ 认领 `fresh` 的号会被请求路径顶掉** | ❌ **实测确认**：接口允许 `statuses` 里带 `fresh`；认领后状态不变（仍是 `fresh`）⇒ 请求路径的 `claimAccount`（`sqlite.go:618`）只判 `status = 'fresh'` ⇒ **直接盖掉维护租约**（探针：请求路径领同一个号成功、维护令牌作废）。⇒ **Important 3**。 |
| **事务内可调用** | ✅ 实测可用（`WithTx` 里 `ClaimForMaintenance` + `ReleaseMaintenance` 都正常；**认领随事务回滚**，回滚后再认领拿到 1 条 ⇒ 没有「回滚了但租约留下」的脏状态）。⚠️ 但**套件里没有一条用例钉它** ⇒ Minor 2。 |

**小结**：这条前提**只在两条「口头约定」成立时才成立**——(a) 维护只认领非 `fresh` 的号；(b) worker 持有维护租约期间不要落非 `in_use` 的状态（或先归还再落状态）。两条**都没有被代码强制，也没有被套件钉住**，而 (b) 与「巡检 worker 干完活要把状态落回去」这个必然动作**直接冲突** ⇒ 必须写进 Task 2 的纪律 + 补进接口注释 + 补进契约套件。

---

## 5. Findings

### Critical

无。

### Important

**I-1 · T53.6 丢了「到期时刻 = 现在 + TTL」这条牙（规格降级）**
- 位置：`internal/pool/pooltest/suite.go:457-470`（断言在 `:468`）
- 问题：改成「两次认领的到期时刻之差 == 2 分钟」之后，这条断言对 **TTL 的大小是不变量**。实测 `X-MC`（TTL 一律 90 秒）与 `X-MD`（TTL 一律 30 秒）**整套用例全绿** ⇒ brief §5.4 要求的 `ExpiresAt == 库里的「现在」+ 1 分钟` 事实上**不再被验证**。这套套件将来是要拿去验 Postgres 实现的，「TTL 加错了」正是最容易被 Postgres 侧写出来的偏差之一。
- 建议：把 `open` 扩成 `func(t *testing.T) (pool.Store, func(time.Duration), func() time.Time)`，T53.6 断言 `claims[0].ExpiresAt.Sub(now()) == ttl`（**最精确**）；或退一步用 `advance` 夹逼（`advance(30s)` 抢不走、`advance(30s)` 抢得走 ⇒ TTL ∈ (30s, 60s]）。改法都要保持「不依赖绝对时刻」，这样实现者偏离的两处里只有这一处要动。

**I-2 · `SetStatus` 会把维护租约清掉 ⇒ 「认领 ⇒ 独占」在 worker 改状态时断裂**
- 位置：`internal/pool/sqlite/sqlite.go:964-982`（`SetStatus` 的 `CASE WHEN ? <> 'in_use' THEN NULL`）+ `internal/pool/store.go:283-284`（注释写着「调用方**必须**在干完活之后调 `ReleaseMaintenance` 把它还回去」）
- 问题：实测——认领 → worker 落 `SetStatus(id, fresh)`（巡检 worker 的**必然动作**）⇒ 租约两列被清空 ⇒ ① `ReleaseMaintenance(token)` 返回 **`ErrLeaseLost`**（契约说该成功）；② 租约**提前失效**，别的节点立刻能抢同一个号，而第一个 worker 可能还在动它 ⇒ **正是本卡要防的那个窗口**。
- 建议（三选一或组合）：
  1. 在 `store.go` 的 `ClaimForMaintenance` / `ReleaseMaintenance` 注释里**明写这个交互**：「⚠️ `SetStatus`（非 `in_use`）会清掉租约两列 ⇒ worker 必须**先 `ReleaseMaintenance` 再 `SetStatus`**，或由 Task 2 改掉 `SetStatus` 的清租约行为」；
  2. 契约套件补一条把选定的语义**钉死**（例如「归还后再落状态 ⇒ `ReleaseMaintenance` 返回 nil 且租约已清」）；
  3. Task 2 若要保留「干活期间状态不变、最后统一落状态」，则**必须**先解决 `SetStatus` 清租约这件事，否则 worker 的归还必然报错。

**I-3 · 认领 `fresh` 的号会被请求路径顶掉 ⇒ 前提靠注释约定，接口不拦**
- 位置：`internal/pool/store.go:269-272`（注释：「两者不会撞,因为请求路径只领 fresh 的号,而维护只认领 need_refresh / quota_exhausted / cooldown 这类**非 fresh** 的号」）+ `internal/pool/sqlite/sqlite.go:618`（`claimAccount` 只判 `status = 'fresh'`）
- 问题：接口**允许**传 `fresh`，且认领不改状态 ⇒ 请求路径随时能把这个号抢走并覆盖维护租约（实测：请求路径领同一个号成功、维护令牌作废）。而「给所有号定期续期」恰好是巡检 worker 很自然的诉求 ⇒ 一旦 Task 2 认领 `fresh`，本卡的核心前提当场失效。
- 建议：在 `ClaimForMaintenance` 的接口注释里把这条写成**硬约定**（「⚠️ 调用方**不得**传入 `fresh`：请求路径只领 `fresh`，两者共用同一对租约列，撞上就是两个 worker 同时动一个号」）；更稳的做法是**实现里直接拒绝 `fresh`**（返回错误）或给维护租约**单开一对列**（`maint_token` / `maint_expires_at`）—— 后者会牵动 schema，属 Task 3 的范围，至少要在卡片里记一笔。

**I-4 · `store.go:291` 的注释与实现不符，且没有用例钉这条语义**
- 位置：`internal/pool/store.go:291-292`（「令牌对不上(已被别人接管 / **已过期**) ⇒ 返回 `pool.ErrLeaseLost`」）vs `internal/pool/sqlite/sqlite.go:934-950`（只核对 `lease_token`，**不核对是否过期**）
- 问题：实测——**过期但还没被别人接管**的维护租约，原持有者**仍能归还成功（返回 nil）**。注释把「已过期」与「令牌对不上」并列，会让 Task 3 的 Postgres 实现照着写出**不同的语义**（比如加上 `lease_expires_at > now` 的守卫），而**契约套件里没有任何一条用例钉这个边界** ⇒ 两套实现静默分叉。
- 建议：把注释改精确（「⚠️ **不检查租约是否过期** —— 只核对 `lease_token`；因此「已过期但尚未被接管」的租约**仍可归还**（返回 nil）；**已过期且被接管** ⇒ 令牌对不上 ⇒ `ErrLeaseLost`」），并在契约套件里补一条把它钉死。

### Minor

**M-1 · T53.3 / T53.7 在 SQLite 上是「库层面串行」的 —— 它们证明了什么、没证明什么**
- 位置：`internal/pool/pooltest/suite.go:266-309`（T53.3）、`:473-523`（T53.7）
- 事实：`sqlite.go:94` 把连接池压到 1 ⇒ 两个事务**严格串行**。实测探针：A 的事务持有 300ms 时，B 的事务等了 **250ms** 才拿到连接 ⇒ T53.3 / T53.7 的两个 goroutine **从不重叠**。
- ⇒ **证明了**：「WHERE 守卫在「对方已经盖上租约」时能挡住」+「去掉守卫就会重叠」（P53-M2 实测 T53.7 立刻红）。这是**有价值的回归护栏**。
- ⇒ **没证明**：「两个**真正同时**的事务不会都领到同一个号」——那依赖数据库的行锁 / EvalPlanQual 语义，**只能靠 Postgres 侧复跑同一套套件来验**（Task 3）。
- 建议：把这句话**写进 Task 3 的验收标准**（或方案的用例表注释）：「T53.3 / T53.7 在 SQLite 上只验守卫、不验真并发；跨节点互斥必须在 Postgres 上验」。实现者已在自己的报告 §6.1 写了这件事，**但没进卡片/计划** ⇒ 下一棒容易漏。

**M-2 · 「事务内可调用」是接口明文承诺，套件里却没有一条用例钉它**
- 位置：承诺在 `internal/pool/store.go:286-287` 与 `sqlite.go:248-253`（`WithTx` 注释清单）；套件里**零**个事务用例
- 事实：实测 SQLite 侧事务内可用、且**认领随事务回滚**（回滚后再认领拿到 1 条 ⇒ 没有脏租约）。
- 风险：Postgres 实现（Task 3）如果不支持事务内调用，**套件一条都不会红**。
- 建议：补一条用例（例如 T53.10：`WithTx` 里 `ClaimForMaintenance` + `ReleaseMaintenance` 可用；`WithTx` 返回错误时**认领随事务回滚**）。

**M-3 · `RunStoreSuite` 里的 `ctx` / `_ = ctx` 是死代码**
- 位置：`internal/pool/pooltest/suite.go:30-31`
- 说明：这是 brief §5.2 **逐字照抄**的（不算实现者跑偏），但它读起来像「这里本来要用 ctx 却忘了」；三条分组函数各自另建了 `ctx`（`:79` / `:264` / `:360`）。
- 建议：删掉这两行（或把 `ctx` 传给三个分组函数）。

**M-4 · `LIMIT` 打在候选查询上、守卫在 UPDATE 上 ⇒ 并发下可能「少认领」**
- 位置：`internal/pool/sqlite/sqlite.go:675-710`（候选查询的 `LIMIT`）+ `:880-895`（循环里 `continue` 跳过已被抢走的候选）
- 问题：`limit` 限制的是**候选数**，不是**认领成功数**。并发下若前 N 个候选正好被别人抢走，本轮可能一个都领不到（不补位）。这是**少认领**（liveness）问题，不是**双认领**（safety）问题 ⇒ 不影响本卡的核心前提。
- 建议：调用方（Task 2 的 worker）要能容忍「少于 limit 的结果」；或在注释里写明这一点（与 `acquireLease` 同款口径）。

**M-5 · 报告落盘两份（`.superpowers/…/task-1-report.md` + `docs/orchestration/reports/P5-3-task1-report.md`）**
- 说明：`.superpowers/` 被 gitignore ⇒ 真正入库的只有 `docs/` 那份。实现者已自行披露，不是缺陷；提醒下一棒**以 `docs/` 那份为准**（git 历史里查不到 `.superpowers/` 那份）。

---

## 6. 给下一棒的动作清单

1. **必修（本卡内）**：I-1 —— 把 T53.6 的「到期时刻 == 现在 + TTL」补回来（`open` 加一个时钟返回值，或用 `advance` 夹逼）。
2. **必修（文档 + 契约，本卡内可做）**：I-2 / I-3 / I-4 —— 在 `store.go` 的两个方法注释里写清「`SetStatus` 会清租约」「不得认领 `fresh`」「归还不核对过期」，并各补一条用例把选定的语义钉死。
3. **移交 Task 2（worker 改造）**：I-2 的顺序纪律（**先归还、再落状态**）、I-3 的状态集合约束（**不得含 `fresh`**）。
4. **移交 Task 3（Postgres）**：M-1 的验收口径（跨节点互斥必须在 Postgres 上验）、M-2 的事务用例、`advance` 在 Postgres 上怎么实现（真时钟没法「推」——需要实现侧提供一个可控时钟，否则 T53.9 在 Postgres 侧无法落地）。
5. **本卡的其它一切**：✅ 符合规格、✅ 全绿、✅ 无凭据、✅ 改动边界干净、✅ 变异自证属实。

---

## 7. 评审纪律自查

- 全部验收命令**自己重跑**（`go build` / `go vet` / `go test ./... -count=1` / `go test -run TestStoreSuite -v`），`OPENAI_*` 全部 unset，**没有**访问任何真实域名或数据库。
- 变异：先在工作区文件上做，**先逐字节备份**、**后拷回**、**核对 sha1 = `7049a3e5a12ab8fb11daef83700c5674b28955c3`**（与变异前一致）；**没有**用 `git checkout --` / `git restore`；变异期间**没有提交**任何东西。
- 四个一次性探针（`SetStatus` 清租约 / 过期后归还 / 接管后旧令牌 / 认领 fresh 被顶掉 / 事务内可用 / SQLite 事务串行）全部**用完即删**，`git status` 结束时**干净**。
- 本报告**没有**改动卡片 `docs/orchestration/tasks/P5-3.md` 的 `status` / `stage` / `agent` 字段。
- 本报告**不含**任何真实邮箱 / 密码 / token / TOTP 密钥 / 代理口令 / DSN 口令。
