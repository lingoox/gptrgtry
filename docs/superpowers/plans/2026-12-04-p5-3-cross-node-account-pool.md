# P5-3 跨节点账号分配 —— 技术方案

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把账号池（以及令牌库、用量库）从「单机 SQLite」换成「多节点共享的 PostgreSQL」，并让**跨节点的取号与巡检**都不会把同一个账号同时交给两个节点。

**Architecture:** 存储层契约（`pool.Store` / `token.Store` / `usage.Store`）**一个字节都不改语义**，只加两个「维护租约」原语；新增 `internal/pool/postgres` 与 `internal/token/postgres.go`、`internal/usage/postgres.go` 三份 Postgres 实现，**逐条照抄** SQLite 实现的语义（只换方言）；`cmd/gateway` 加三个 `-*-dsn` 开关，**留空 = 行为与今天一字不差**。

**Tech Stack:** Go 1.25 · PostgreSQL（驱动 `github.com/jackc/pgx/v5`，纯 Go、无 cgo）· `database/sql` 接缝（`pgx/v5/stdlib`）· 现有 `modernc.org/sqlite` 实现保留。

---

## Global Constraints

> **本节对本卡的每一个任务都生效。** 与 `docs/orchestration/tasks/P5-3.md` 的「全局约束」一节同款，另加本卡专有的几条。

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交信息里**不出现**真实邮箱、密码、token、TOTP 密钥、代理口令、**DSN 里的口令**。测试一律用占位值（如 `test-control-secret`、`postgres://u:p@127.0.0.1:5432/db?sslmode=disable` —— **占位，不是真口令**）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器；**SQLite 侧的用例一律不许访问任何真实数据库**。
  ⚠️ **Postgres 侧的用例在没有 DSN 时必须 `t.Skip`** ⇒ 仓库的 `go test ./...` 永远全离线、全绿。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本；**DSN 里的口令也不许进**（见 D9）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- ⚠️ **本机没有 gcc ⇒ `go test -race` 跑不了** ⇒ 并发正确性只能靠代码审查 + 用例。
- ⚠️ **本机没有 PostgreSQL、也没有 docker/podman/psql** ⇒ **Postgres 侧的真实验收需要一台有 Postgres 的机器**（见 D8 与 §十）。

---

## 一、背景与范围

### 1.1 为什么现在做

P5-2 已经把「主控下发并发数与限流规则」做完了（主控 → 节点 → 网关热生效）。
但**账号池还是单机 SQLite** ⇒ 多节点部署时**每个节点各有一份账号池** ⇒
同一个 ChatGPT 账号会在两个节点上**同时被领用** ⇒ 上游看到同一个账号并发 ⇒ 触发频率限制 / 封号。

P5-1（节点注册与健康）已经把共享存储的选型拍板了（**D1 = PostgreSQL**），本卡是它的兑现点。

### 1.2 本卡做什么（四件事）

1. **共享存储**：账号池 / 令牌库 / 用量库各有一份 **PostgreSQL** 实现，语义与 SQLite 实现**逐条一致**。
2. **跨节点原子领号**：两个节点同时取号，**同一个号只能被一个节点领走**。
3. **跨节点安全的巡检**：续期 / 额度 / 到期三个 worker 在多节点下**不会同时动同一个号**（⚠️ 见 D6，这是本卡真正的坑）。
4. **接线**：`cmd/gateway` 加三个 DSN 开关，**留空 = 行为与今天一字不差**。

### 1.3 本卡**不**做什么

见 §九「明确不做」：数据迁移工具、远程管理面、主控多实例、Redis/MySQL/etcd、连接池调优、跨机房容灾。

### 1.4 ⚠️ **本卡的工作量比卡片上写的「5h」大**

卡片 `P5-3` 的 `estimate` 写的是 5h。**实测下来**：三份 Postgres 实现 + 两个新原语 + 三个 worker 的改造 + 接线 + 契约套件，**远超 5h**。
⇒ **本卡拆成 5 个任务**（见 §八），每个任务都有独立的测试周期与评审闸门。
⚠️ **这是协调方的判断，不是用户拍板** —— 若用户认为范围太大，**可以砍掉 Task 4（令牌/用量的 Postgres 实现）**：
只做账号池的共享（令牌库/用量库仍单机）⇒ 跨节点不重复借号这个核心目标**仍然达成**，
代价是「令牌校验与用量统计在跨节点时各说各话」（卡片「坑」里点名的那个）。

---

## 二、决策

### D1 · 共享存储 = **PostgreSQL**；驱动 = **pgx/v5**（纯 Go、无 cgo）

- **沿用 P5-1 方案 D1**（卡片「坑」里已抄）：三个库本来就是关系模型 ⇒ 换 Postgres 是**方言差异**，不是数据模型重做。
- ⚠️ **接入方式**：经 **`database/sql` + `pgx/v5/stdlib`** ⇒ `*sql.DB` 与 `*sql.Tx` 都满足现有的 `querier` 接缝
  （`internal/pool/sqlite/sqlite.go:66`）⇒ **Postgres 实现可以逐行照抄 SQLite 实现的结构**。
  ⚠️ **不要直接用 pgx 的原生 API** —— 它的 `Exec/Query` 签名与 `querier` 不兼容 ⇒ 整个实现要重写一遍。
- ⚠️ **本卡引入一个第三方依赖**（`github.com/jackc/pgx/v5`）—— 这**覆盖**通用约束「不引第三方依赖」：
  那条约束的用意是「**不引 cgo 依赖**」（本仓已因 cgo 放弃 `mattn/go-sqlite3`），**本卡遵守**。
  ⇒ **只有 Postgres 实现引 pgx**；SQLite 实现继续**零新增依赖**。

### D2 · 三个库 = **三个 DSN**（可以指同一个库）；租约的原子性只要求 **accounts 库**共享

- 保持 `cmd/gateway` 现有的「三库」结构（`-accounts-db` / `-tokens-db` / `-usage-db` 三个开关、三个独立的 store）。
- **租约的原子性只发生在 accounts 库内部**（租约是 accounts 行上的两列）⇒ **令牌库与用量库不必与账号库同库**。
  ⇒ 三个 DSN **可以都填同一个 Postgres 库**（三张表自然分开），**也可以分三个库** ⇒ **不需要提前拍死**。
- ⚠️ **不要**把三个库合成一个 Go 对象 / 一个连接池 —— 那会让「令牌库与用量库在别的机器上」这个部署形态变得别扭。

### D3 · 租约模型**不变**：仍是 accounts 行上的两列；领用仍是「UPDATE 带守卫 + 看影响行数」

- **现在的领用长这样**（`internal/pool/sqlite/sqlite.go:617` 的 `claimAccount`）：
  ```sql
  UPDATE accounts SET status='in_use', status_until=?, lease_token=?, lease_expires_at=?, updated_at=?
  WHERE id=? AND status='fresh'
  ```
  ⇒ **影响行数 == 1 才算领到**。
  ⚠️ **这条 SQL 在 Postgres 上语义完全一样**（READ COMMITTED 下，后到的那个 UPDATE 会阻塞在行锁上，
  拿到锁后**重新求值 WHERE** ⇒ `status` 已是 `in_use` ⇒ 影响 0 行 ⇒ **没领到**）。
  ⇒ **Postgres 实现不必发明新的领号语句**，照抄即可。
- ⇒ **不引入 `FOR UPDATE SKIP LOCKED`**（卡片「坑」里提到过它），理由三条：
  ① 它会**破坏调度器的排序语义** —— `Scheduler.acquireFrom` 辛苦排出来的「被用得最少优先」顺序
     正是靠「一个一个试候选」实现的（`internal/pool/lease.go:127` 的注释写得很清楚）；
  ② **SQLite 侧没有等价物** ⇒ 两套实现的语义会漂移 ⇒ 契约套件没法覆盖（见 D8）；
  ③ 现有的「守卫写在 UPDATE 里」模式**已经是原子的**，而且**已经被测过**。
- ⚠️ **Postgres 侧唯一的新依赖**：READ COMMITTED 的「UPDATE 阻塞后重新求值 WHERE」语义。
  这是 Postgres 的**标准行为**，但**本机没有 Postgres 可验** ⇒ 见 D8 与 §十。

### D4 · 时间列**仍是整数秒**；`id` 用 `BIGINT GENERATED ALWAYS AS IDENTITY`

- 两套实现的时间口径**必须一致**（`internal/token/token.go:158` 的 `normalizeTime` 注释已经点明：
  「内存实现若留着纳秒，两个实现就对不齐 ⇒ 同一套用例跑两个实现会失真」）⇒ **Postgres 侧也用 `BIGINT` 存 UNIX 秒**，**不用 `TIMESTAMPTZ`**。
  ⇒ `toDBTime` / `fromDBTime` **逐字照抄**。
- `id`：SQLite 是 `INTEGER PRIMARY KEY AUTOINCREMENT` ⇒ Postgres 是
  `id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY`。
  ⚠️ **Postgres 的 `INTEGER` 是 32 位** ⇒ id / 计数 / 时间列一律用 `BIGINT`。
- ⚠️ **AUTOINCREMENT 与 IDENTITY 的语义差别**：SQLite 的 `AUTOINCREMENT` 保证 id **永不复用**；
  Postgres 的 IDENTITY 默认**可能复用**（删掉的行的 id 会被重新分配）。
  ⇒ **本卡的账号 id 永不复用是硬要求吗？** —— 不是（账号只增不删；`used_count` 之类的计数无影响）
  ⇒ **接受**这个差别，但要在 §3.4 的 DDL 注释里**写明**，别让后人以为是 bug。

### D5 · 占位符用 **`$1`**；SQL 文本**按实现各写一份**；**不引「? → $n 改写器」

- SQLite 侧用 `?`，Postgres 侧用 `$1`。
- ⚠️ **不写占位符改写器** —— 那是个 bug 农场（SQL 字符串里的字面量 `?`、`??`、注释里的 `?`）。
  ⇒ **两套实现各写各的 SQL**；差异由**契约套件**（D8）兜住。
- ⇒ 代价要说清：**Postgres 的 SQL 与 SQLite 的 SQL 是两份文本** ⇒ 改一处语义要改两处
  ⇒ **契约套件是唯一的防漂移手段** ⇒ 契约套件**必须**覆盖每一个有语义的原语。

### D6 · 巡检 worker 必须**先「认领」再动手** ⇒ 新增 Store 原语（Task 1 三个 + Task 2 一个）

⚠️ **这是本卡真正的坑，也是卡片「坑」一节没点到的地方。**

- **现在的样子**：`RefreshWorker.Sweep` 用 `ListByStatus(need_refresh)` 挑号 ⇒ **读-改-写**。
  单机时只有一个进程在跑 ⇒ 没问题。
  ⚠️ **共享存储之后，两个节点的 worker 会挑到同一个号** ⇒ **同时续期同一个号**。
- **后果一（可接受）**：续期会**轮换 refresh_token** ⇒ 后到的那个必然拿到 `400 invalid_grant`。
- **后果二（不可接受）**：`RefreshWorker.markDead` 的注释（`internal/pool/refresh.go:315`）自己写着
  「**事务里必须重读，而且状态不是 need_refresh 就不许判死**」——
  ⚠️ **但那个重读守卫挡不住这个窗口**：
  - 节点 A 续期成功 ⇒ **还没提交**；
  - 节点 B 拿到 `invalid_grant` ⇒ 进 `markDead` ⇒ 事务里重读 ⇒ **此刻状态还是 `need_refresh`**（A 没提交）
    ⇒ **B 把这个好号打成 `dead`**；
  - A 随后提交 ⇒ 事务里重读 ⇒ 状态已是 `dead` ≠ `need_refresh` ⇒ **A 跳过** ⇒
    **新 token 没落库、号已经是 dead** ⇒ **这个号只能人工重新导入** ⇒ **不可逆**。
- ⇒ **解法**：worker **动手之前先「认领」**（拿一把带 TTL 的**维护租约**），
  **同一个号同一时刻只有一个节点能认领** ⇒ 不会出现「同时续期」⇒ 上面的窗口根本不会发生。
- ⚠️ **维护租约必须能被「判死」这条路径验证**：即使租约超时被别人接管，
  原持有者也**不许**再判死 ⇒ `markDead` 的 UPDATE 带上 `lease_token = ?` 守卫 ⇒ 影响 0 行就跳过。
- ⚠️ **维护租约与请求租约共用同一对列**（`lease_token` / `lease_expires_at`）⇒ **不需要改表**。
  - ⚠️ **但「共用 ⇒ 两者不会撞」是错的**（**第六轮订正**：原方案只想到「请求路径只领 fresh 的号」，
    **没想到 `SetStatus` 会把租约两列清掉**）⇒ 有两条撞法：
    - **撞法一（落状态）**：`SetStatus` 的口径是「**新状态不是 `in_use` ⇒ 清掉租约两列**」（M82）
      ⇒ worker 干完活落状态（`need_refresh → fresh` / `→ dead`）⇒ **维护租约当场消失**
      ⇒ 另一个节点立刻能抢同一个号，而第一个 worker 可能还在动它 ⇒ **正是本卡要防的那个窗口**。
      ⇒ **解法**：落状态改用**带租约守卫**的新原语 **`SetStatusGuarded`**（见 §3.1 / §3.2）——
        它**带 `lease_token = ?` 守卫**（令牌对不上 ⇒ 一个字都不写）**并消费掉这个租约**；
        ⇒ 普通 `SetStatus` 的 M82 语义**一个字都不改**（不碰既有测试、不改表、不加列）。
    - **撞法二（认领 fresh）**：接口原本允许 `statuses` 里带 `fresh`
      ⇒ 维护认领一个 `fresh` 的号 ⇒ 请求路径随时能把它抢走并覆盖维护租约。
      ⇒ **解法**：**实现层直接去掉 `fresh`**（`withoutFresh`）—— 调用方传了也没用 ⇒ 由代码保证，不由注释保证。
  - ⇒ 两条撞法都堵死之后 ⇒ 「共用同一对列 ⇒ 不需要改表」这句话**又成立**了。
- ⚠️ **`ReclaimExpiredLeases` 不会误伤维护租约** —— 它只处理 `status='in_use'` 的行 ✅。

### D6-补 · **第七轮订正：「三个 worker 同一个形状」是错的** ⇒ 三个 worker **分头处理**

⚠️ **本条订正于 2026-12-04**（Task 1 交回后的范围复评 ⇒ N-2 / N-3 / N-6）⇒ 详见 §3.3 与 §十 第七轮。

| worker | 候选集 | 认领方式 | 落状态 |
|---|---|---|---|
| `RefreshWorker` | 状态 = `need_refresh` | **`ClaimForMaintenance`**（按状态认领） | `SetStatusGuarded` |
| `ExpiryScanner` | 状态自带到期时间**且已经到期**（`ListExpired`） | **`ClaimForMaintenanceIDs`**（按具体的 id 认领，**新原语**） | `SetStatusGuarded` |
| `QuotaChecker` | **所有**账号（**含 `fresh`**） | **不认领，维持现状** | 现有 `SetStatus` |

⚠️ **为什么额度巡检不能改成「先认领后动手」** ——
**维护认领永远不碰 `fresh`**（`withoutFresh`）⇒ 额度巡检要处理的绝大多数号**正是 fresh**
⇒ 改成「先认领后动手」⇒ **它一个号都认领不到 ⇒ 巡检直接瘫痪** ⇒ 必须维持现状（理由见 §3.3.3）。

### D7 · 主控的注册表**不共享**（它是内存 map，单点控制面）

- `internal/control/master/registry.go:67` 的 `Registry` 是 `map[string]control.NodeInfo` + 互斥锁 ⇒ **本来就是单进程内存态**。
- ⇒ 本卡**不动 `internal/control/master/**`**（与 P5-2 的 §3.9 不许改清单同款）。

### D8 · 测试策略：**共享契约套件**；Postgres 侧没有 DSN 时**跳过**

- `internal/token/token_test.go` 已经有这个模式：`TestStoreSuite` → `runStoreSuite(t, open func(t *testing.T) Store)`
  ⇒ **同一个套件跑 memory 与 SQLite 两个实现** ⇒ **本卡沿用它，并推广到 `pool.Store` 与 `usage.Store`**。
- ⚠️ **`pool.Store` 今天没有契约套件**（`internal/pool/store_test.go` 只有状态词表与错误文本两条）⇒ **Task 1 补上**。
- ⚠️ **套件放在 `internal/pool/pooltest`（普通包）** —— 因为 **Go 不许 import 别的包的测试文件**，
  而 Postgres 实现在**另一个目录** ⇒ 套件若留在 `internal/pool/contract_test.go`，Postgres 那边**根本拿不到它**。
  详见 §3.9。
- **Postgres 侧的套件怎么跑**：
  - 环境变量 `GOPTRGTRY_TEST_PG_DSN`（**只给测试用**，不进任何配置面、不进日志）；
  - **没设 ⇒ `t.Skip`** ⇒ 仓库的 `go test ./...` 永远离线、全绿；
  - 设了 ⇒ 同一个套件对 Postgres 跑一遍 ⇒ **两套实现的语义必须一致**。
- ⚠️ **「跨节点原子领号」这条并发用例必须写进契约套件**（不是 Postgres 专属）：
  两个 goroutine 同时 `AcquireLease` 抢同一个号 ⇒ **只有一个拿到** ⇒
  **SQLite 侧离线可跑** ⇒ **Postgres 侧在有 DSN 时跑同一条**。
  ⚠️ **但 SQLite 侧证明的不是「真并发」** —— `internal/pool/sqlite/sqlite.go` 的 `db.SetMaxOpenConns(1)`
  ⇒ **两个事务在库层面是串行的**（第二个 goroutine 等第一条连接）
  ⇒ SQLite 上证明的是「**UPDATE 的 WHERE 守卫互斥**」（谁先提交谁拿到，后到的那个影响 0 行），
  **不是真并发下的原子性** ⇒ **真并发那一条只能靠 Postgres**（Task 3 ⇒ 需要一台有 Postgres 的机器）。
- ⚠️ **本机没有 Postgres 也没有 docker** ⇒ **Postgres 侧的真实验收需要一台有 Postgres 的机器**
  ⇒ **这是本卡的一条人工前置**（见 §十 与汇报）。

### D9 · 配置面：三个 DSN 开关，**留空 = 行为与今天一字不差**

- `cmd/gateway` 加 `-accounts-dsn` / `-tokens-dsn` / `-usage-dsn`。
  ⚠️ **留空 ⇒ 继续用现有的 SQLite 文件**（`-accounts-db` / `-tokens-db` / `-usage-db`）⇒ **单机默认路径完全不变**。
- ⚠️ **DSN 里可能带口令**（`postgres://user:password@host/db`）⇒
  - **不许进日志**、**不许进错误文本**（只许带 host / dbname / 端口）；
  - ⚠️ **本卡的错误文本里不许出现整个 DSN**。
- ⚠️ **DSN 也不许进 `metrics`**（`metrics()` 会把键值报给主控）。

### D10 · **不做** SQLite → Postgres 的数据迁移工具（另开卡）

- 本卡交付的是「多节点共享存储的能力」，**不是**「把现有单机数据搬过去」。
- ⇒ 运维侧怎么迁，写在 §七 的下游义务里（另开卡）：账号可走现有的 JSON 导入（`internal/pool/import.go`），
  令牌库需要**导出**（今天**没有**导出工具 ⇒ 另开卡），用量库是历史数据，**可以只迁近 N 天**。

### D11 · **只有 Postgres 实现引 pgx**；SQLite 实现零新增依赖

- `internal/pool/sqlite`、`internal/token/sqlite.go`、`internal/usage/sqlite.go` **不许 import pgx**。
- ⇒ 单机用户（默认路径）**不会**因为本卡多拉一个依赖。

---

## 三、参考实现

> 下面给出**逐字**的参考实现。**只给新增的东西**；
> 「照抄 SQLite 实现」的活儿在 §3.5 的**差异清单**里逐条列清楚。

### 3.1 `internal/pool/store.go` —— 新增四个原语（**加在 `Store` 接口里**）

```go
	// ClaimForMaintenance 原子地「认领」一批处于给定状态的账号,
	// 给它们盖上**维护租约**,供巡检类 worker(续期/额度/到期)在**动手之前**独占它们。
	//
	// ⚠️ **为什么需要它** —— 共享存储(多节点)下,两个节点的 worker 会**同时**挑到同一个号:
	//   续期会**轮换 refresh_token** ⇒ 后到的那个必然拿到 400 invalid_grant;
	//   ⚠️ **更糟的是**:若后到的那个在对方提交之前就把号判死
	//   (「事务里重读状态」那个守卫挡不住那个窗口)⇒ **一个好好的号被打成 dead**,
	//   而 dead 只能人工重新导入 ⇒ **不可逆**。
	// ⇒ **动手之前先认领**,认领带 TTL ⇒ 崩了的节点留下的租约会自动过期。
	//
	// ⚠️ **认领不改变 status** —— 状态机只归 SetStatus 管。
	//   维护租约与请求租约**共用同一对列**(lease_token / lease_expires_at):
	//   两者不会撞,因为请求路径只领 fresh 的号,
	//   而维护只认领 need_refresh / quota_exhausted / cooldown 这类**非 fresh** 的号。
	//
	// ⚠️ **到期依据是 lease_expires_at** —— 与请求租约同一个口径
	//   (见方案的 D3:租约回收只认租约自己的到期时间,不看节点存活)。
	//
	// ⚠️ **limit <= 0 表示不限**;limit > 0 时**上限必须在存储侧生效**
	//   (不许把整表读进内存再截)。
	//
	// ⚠️ **返回值是 []Lease** —— 复用已有的 Lease 结构(Account + Token + ExpiresAt),
	//   不新造结构体。**Token 是维护租约的令牌**,归还与判死都要拿它核对。
	//
	// ⚠️ **认领到的号带上了维护租约** —— 调用方**必须**在干完活之后调
	//   ReleaseMaintenance 把它还回去;否则要等 TTL 到了才能再被认领。
	//
	// ⚠️ **事务内可调用** —— 与 AcquireLease / RenewLease / ReleaseLease 同一个口径:
	//   在事务里调用时**复用外层事务**,不去开新事务。
	ClaimForMaintenance(ctx context.Context, statuses []Status, limit int, ttl time.Duration) ([]Lease, error)
	// ClaimForMaintenanceIDs 原子地「认领」**指定的几个**账号,给它们盖上维护租约。
	//
	// ⚠️ **为什么需要它** —— ClaimForMaintenance 按**状态**挑候选;
	//   而到期扫描器(ExpiryScanner)的候选来自 ListExpired
	//   (「状态自带到期时间**且已经到期**」)⇒ 它要认领的是**具体的几个 id**,不是一个状态集合。
	//   ⇒ 若硬用「按状态认领」,会领到**同状态但还没到期**的号
	//   ⇒ 而候选按 id 升序取前 N 个 ⇒ **没到期的那批号一直占着名额**
	//   ⇒ **真到期的号永远轮不到**(饥饿)⇒ 到期的号一直下架。
	//
	// ⚠️ **守卫 =「租约空着或已过期」+「永不碰 fresh、永不碰 in_use」** ——
	//   「租约空着或已过期」⇒ 不抢别人已经认领走的号(与 ClaimForMaintenance 同一套);
	//   「**永不碰 fresh**」⇒ 请求路径只领 fresh 的号 ⇒ 两者共用同一对租约列
	//     ⇒ 撞上就是两个 worker 同时动一个号;
	//   「**永不碰 in_use**」⇒ 在途请求的号归请求路径管 ——
	//     ⚠️ **这一条是第八轮补的**(任务评审发现,见 §十):
	//     「**租约已过期但还没被回收**」的 in_use 号 ⇒ 它的 lease_expires_at <= now
	//     ⇒ 「租约已过期」那一半**成立** ⇒ 若不挡 in_use,
	//     维护认领会**覆盖**它的 lease_token ⇒ 随后的归还(ReleaseMaintenance 不看 status)
	//     把租约两列清空 ⇒ 该号停在 `in_use` + `lease_expires_at IS NULL`
	//     ⇒ ReclaimExpiredLeases 要求 `lease_expires_at IS NOT NULL` ⇒ **永远收不回来**
	//     ⇒ **号永久退出池子**。
	//   ⇒ ⚠️ **状态那半与 ClaimForMaintenance 不同** ——
	//     它是 `status IN (给定集合)`,本原语是「不是 fresh 也不是 in_use」
	//     ⇒ **Postgres 实现必须照抄这一段的措辞**,否则两套实现的语义会漂。
	// ⚠️ **认领不改变 status** —— 状态机只归 SetStatus / SetStatusGuarded 管。
	// ⚠️ **领不到的(id 不存在 / 已被别人认领 / 已经是 fresh)不返回、不报错** ——
	//   候选集是调用方在事务外读的,随时可能过时 ⇒ 过时是**正常**的。
	// ⚠️ **没有 limit 参数** —— ids 本身就是上界(调用方给的候选就是有界的)。
	// ⚠️ **事务内可调用** —— 与其它原语同一个口径:事务里调用时复用外层事务。
	ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]Lease, error)
	// ReleaseMaintenance 归还维护租约:清掉租约两列,**不改 status**。
	//
	// ⚠️ **令牌对不上(已被别人接管 / 已过期)⇒ 返回 pool.ErrLeaseLost**
	//   —— 与 RenewLease / ReleaseLease 同一个口径。
	// ⚠️ **不改 status** —— 维护租约不是请求租约,归还不意味着「号回到池子」。
	// ⚠️ **事务内可调用** —— 同一个口径。
	ReleaseMaintenance(ctx context.Context, token string) error
	// SetStatusGuarded 在**持有维护租约**的前提下改状态,并**消费掉**这个租约。
	//
	// ⚠️ **为什么需要它** —— 巡检 worker(续期/额度/到期)干完活要把状态落回去
	//   (need_refresh → fresh / quota_exhausted → fresh / → dead),
	//   而**普通 SetStatus 会把租约两列清掉**(M82 的口径:新状态不是 in_use 就清)
	//   ⇒ **维护租约当场消失** ⇒ 另一个节点立刻能抢同一个号,
	//   而第一个 worker 可能还在动它 ⇒ **正是本卡要防的那个窗口**。
	// ⇒ 所以落状态**必须带租约守卫**:令牌对不上 ⇒ `pool.ErrLeaseLost` ⇒ 一个字都不写。
	//
	// ⚠️ **租约被消费** —— 改完状态,租约两列被清空(不用再调 ReleaseMaintenance)。
	//   ⇒ 要保留租约就别用这个方法,用 ReleaseMaintenance。
	//
	// ⚠️ **令牌对不上 ⇒ pool.ErrLeaseLost** —— 与 RenewLease / ReleaseLease 同一个口径。
	// ⚠️ **这是「维护租约」专用的原语** —— 请求租约(in_use 的号)不要用它。
	// ⚠️ **事务内可调用** —— 同一个口径。
	SetStatusGuarded(ctx context.Context, id int64, st Status, until time.Time, reason string, leaseToken string) error
```

### 3.2 `internal/pool/sqlite/sqlite.go` —— 四个原语的 SQLite 实现

⚠️ **形状与 `acquireLease` 完全一样**（「先 SELECT 候选、再逐个 UPDATE 带守卫」）⇒
**Postgres 实现照抄这段就行**（只换占位符）。

```go
// ClaimForMaintenance 认领一批账号(盖上维护租约)。
//
// ⚠️ **形状照抄 acquireLease** —— 先 SELECT 候选,再对每个候选跑一条
// 带守卫的 UPDATE,影响 1 行才算领到。
// ⚠️ **守卫是「状态对得上 且 租约空着或已过期」** —— 原子性就靠它。
//
// ⚠️ **事务里也要能用** —— 与 AcquireLease / RenewLease / ReleaseLease 同一个口径:
// inTx 时**复用外层事务**,不去开新事务(连接池上限 1,开新事务会死等)。
func (s *Store) ClaimForMaintenance(ctx context.Context, statuses []pool.Status, limit int, ttl time.Duration) ([]pool.Lease, error) {
	// ⚠️ 已经在事务里 ⇒ 复用外层事务,不要再开一个(连接池上限 1,会死等)。
	if s.inTx {
		return s.claimForMaintenance(ctx, statuses, limit, ttl, s.q)
	}
	var claims []pool.Lease
	err := s.runInTx(ctx, func(q querier) error {
		cs, err := s.claimForMaintenance(ctx, statuses, limit, ttl, q)
		if err != nil {
			return err
		}
		claims = cs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// claimForMaintenance 是真正干活的版本,接受 querier ——
// 顶层方法开事务后调它,事务内的 Store 也直接调它(同一个 q),**同一条路径**。
//
// ⚠️ 与 acquireLease 的拆法一样:**领号逻辑只有一份**,
// 顶层与事务内跑的是同一段代码,不存在「事务内的 Store 走另一套语义」的问题。
func (s *Store) claimForMaintenance(ctx context.Context, statuses []pool.Status, limit int, ttl time.Duration, q querier) ([]pool.Lease, error) {
	// ⚠️ **维护认领永远不碰 fresh 的号** —— 请求路径(AcquireLease)只领 fresh 的号;
	//   两者共用同一对租约列 ⇒ 撞上就是两个 worker 同时动一个号。
	//   ⇒ 由**代码**保证(而不是靠注释提醒调用方)。
	statuses = withoutFresh(statuses)
	if len(statuses) == 0 {
		return nil, nil
	}
	if ttl <= 0 {
		ttl = pool.DefaultLeaseTTL
	}
	now := s.nowSec()
	expires := now.Add(ttl).Truncate(time.Second)

	ids, err := maintenanceCandidateIDs(ctx, q, statuses, now, limit)
	if err != nil {
		return nil, err
	}
	claims := make([]pool.Lease, 0, len(ids))
	for _, id := range ids {
		token := util.NewUUID()
		ok, err := claimMaintenance(ctx, q, id, statuses, token, expires, now)
		if err != nil {
			return nil, err
		}
		if !ok {
			// 候选已经过时(被别人认领了)⇒ 试下一个候选。
			continue
		}
		a, err := getAccountBy(ctx, q, id)
		if err != nil {
			return nil, err
		}
		claims = append(claims, pool.Lease{Account: a, Token: token, ExpiresAt: expires})
	}
	return claims, nil
}

// claimMaintenance 尝试把某个账号领下来做维护。
//
// ⚠️ **守卫有两段** —— 状态对得上 **且** 租约空着或已过期。
// ⚠️ **只更新租约两列,不动 status** —— 状态机只归 SetStatus 管。
// ⚠️ **「已过期」用 `<=`** —— 与 ReclaimExpiredLeases 的口径一致。
func claimMaintenance(ctx context.Context, q querier, id int64, statuses []pool.Status, token string, expires, now time.Time) (bool, error) {
	if len(statuses) == 0 {
		return false, nil
	}
	query := `UPDATE accounts SET lease_token = ?, lease_expires_at = ?, updated_at = ? WHERE id = ? AND status IN (` +
		placeholders(len(statuses)) + `) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	args := make([]any, 0, len(statuses)+4)
	args = append(args, token, toDBTime(expires), toDBTime(now), id)
	for _, st := range statuses {
		args = append(args, string(st))
	}
	args = append(args, toDBTime(now))
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("认领维护账号 id=%d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("看认领影响行数: %w", err)
	}
	return n == 1, nil
}

// ClaimForMaintenanceIDs 认领**指定的几个**账号(盖上维护租约)。
//
// ⚠️ **形状照抄 claimForMaintenance** —— 逐个 id 跑一条带守卫的 UPDATE,影响 1 行才算领到。
// ⚠️ **守卫是「不是 fresh 且 租约空着或已过期」** —— 原子性就靠它。
// ⚠️ **事务里也要能用** —— inTx 时复用外层事务,不去开新事务(连接池上限 1,开新事务会死等)。
func (s *Store) ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]pool.Lease, error) {
	if s.inTx {
		return s.claimForMaintenanceIDs(ctx, ids, ttl, s.q)
	}
	var claims []pool.Lease
	err := s.runInTx(ctx, func(q querier) error {
		cs, err := s.claimForMaintenanceIDs(ctx, ids, ttl, q)
		if err != nil {
			return err
		}
		claims = cs
		return nil
	})
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// claimForMaintenanceIDs 是真正干活的版本,接受 querier ——
// 顶层方法开事务后调它,事务内的 Store 也直接调它(同一个 q),**同一条路径**。
func (s *Store) claimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration, q querier) ([]pool.Lease, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if ttl <= 0 {
		ttl = pool.DefaultLeaseTTL
	}
	now := s.nowSec()
	expires := now.Add(ttl).Truncate(time.Second)
	claims := make([]pool.Lease, 0, len(ids))
	for _, id := range ids {
		token := util.NewUUID()
		ok, err := claimMaintenanceByID(ctx, q, id, token, expires, now)
		if err != nil {
			return nil, err
		}
		if !ok {
			// 候选已经过时(被别人认领了 / 已经变成 fresh 了)⇒ 跳过。
			continue
		}
		a, err := getAccountBy(ctx, q, id)
		if err != nil {
			return nil, err
		}
		claims = append(claims, pool.Lease{Account: a, Token: token, ExpiresAt: expires})
	}
	return claims, nil
}

// claimMaintenanceByID 尝试把某个账号领下来做维护(**按 id 认领**)。
//
// ⚠️ **守卫是「不是 fresh、不是 in_use 且 租约空着或已过期」** —— 与 claimMaintenance 同口径。
// ⚠️ **「永不碰 in_use」是第八轮补的**(任务评审发现)—— 理由见 §3.1 的接口注释。
// ⚠️ **只更新租约两列,不动 status** —— 状态机只归 SetStatus / SetStatusGuarded 管。
// ⚠️ **「已过期」用 `<=`** —— 与 ReclaimExpiredLeases 的口径一致。
func claimMaintenanceByID(ctx context.Context, q querier, id int64, token string, expires, now time.Time) (bool, error) {
	query := `UPDATE accounts SET lease_token = ?, lease_expires_at = ?, updated_at = ?
WHERE id = ? AND status NOT IN (?, ?) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh), string(pool.StatusInUse), toDBTime(now))
	if err != nil {
		return false, fmt.Errorf("按 id 认领维护账号 id=%d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("看按 id 认领影响行数: %w", err)
	}
	return n == 1, nil
}

// ReleaseMaintenance 归还维护租约。
//
// ⚠️ **令牌对不上 ⇒ pool.ErrLeaseLost** —— 与 RenewLease / ReleaseLease 同一个口径。
// ⚠️ **不改 status** —— 维护租约不是请求租约。
//
// ⚠️ **只核对 `lease_token`,不核对是否过期** ——
//   ⇒ 「已过期但**还没被别人接管**」的租约**仍然可以归还**(返回 nil);
//   ⇒ 「已过期**且已被接管**」⇒ 令牌对不上 ⇒ `pool.ErrLeaseLost`(ABA 防护)。
//
// ⚠️ **用 s.q 而不是新开事务** —— 与 ReleaseLease 同一个口径:
// s.q 在事务里就是那条事务的 querier ⇒ 事务内调用也安全。
func (s *Store) ReleaseMaintenance(ctx context.Context, token string) error {
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET lease_token = NULL, lease_expires_at = NULL, updated_at = ?
WHERE lease_token = ?`, toDBTime(now), token)
	if err != nil {
		return fmt.Errorf("归还维护租约: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("看归还影响行数: %w", err)
	}
	if n != 1 {
		return pool.ErrLeaseLost
	}
	return nil
}

// SetStatusGuarded 在持有维护租约的前提下改状态,并消费掉这个租约。
//
// ⚠️ **守卫是 `lease_token = ?`** —— 令牌对不上 ⇒ 影响 0 行 ⇒ pool.ErrLeaseLost ⇒ 一个字都不写。
// ⚠️ **租约被消费** —— 状态与租约两列在**同一条 UPDATE** 里改,
//   所以不存在「状态改了、租约还在」的中间态。
// ⚠️ **不改额度字段**(与 SetStatus 同一个口径)。
//
// ⚠️ **用 s.q 而不是新开事务** —— 与 ReleaseLease / ReleaseMaintenance 同一个口径。
func (s *Store) SetStatusGuarded(ctx context.Context, id int64, st pool.Status, until time.Time, reason string, leaseToken string) error {
	if !st.Valid() {
		return fmt.Errorf("状态 %q 不在词表里", st)
	}
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  status = ?, status_until = ?, last_error = ?, updated_at = ?,
  lease_token = NULL, lease_expires_at = NULL
WHERE id = ? AND lease_token = ?`,
		string(st), toDBTime(until), nullString(reason), toDBTime(now), id, leaseToken,
	)
	if err != nil {
		return fmt.Errorf("带租约改状态 id=%d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("看带租约改状态影响行数: %w", err)
	}
	if n != 1 {
		return pool.ErrLeaseLost
	}
	return nil
}
```

⚠️ **配套的一个小改动**（同一处房规）：

```go
// withoutFresh 把「fresh」从状态列表里去掉。
//
// ⚠️ **维护认领永远不碰 fresh 的号** —— 请求路径(AcquireLease)只领 fresh 的号;
//   两者共用同一对租约列 ⇒ 同一个号被两边同时动 ⇒ 正是本卡要防的那个窗口。
//   ⇒ 就算调用方把 fresh 传进来,实现层也**去掉它**(由代码保证,不由注释保证)。
func withoutFresh(statuses []pool.Status) []pool.Status {
	out := make([]pool.Status, 0, len(statuses))
	for _, st := range statuses {
		if st == pool.StatusFresh {
			continue
		}
		out = append(out, st)
	}
	return out
}
```

⚠️ **配套的两个小函数**（形状照抄 `candidateIDs`）：

```go
// maintenanceCandidateIDs 列出「可以被认领做维护」的候选账号 id。
//
// ⚠️ **条件与 claimMaintenance 的守卫一致** —— 少一个条件就会白跑一趟。
// ⚠️ **排序按 id 升序** —— 先来的先服务,免得一个节点一直抢不到。
// ⚠️ **LIMIT 用占位符** —— 不拼整数字面量(那要额外 import strconv);
// Postgres 侧也支持 `LIMIT $n` ⇒ 两套实现同一个写法。
func maintenanceCandidateIDs(ctx context.Context, q querier, statuses []pool.Status, now time.Time, limit int) ([]int64, error) {
	if len(statuses) == 0 {
		return nil, nil
	}
	query := `SELECT id FROM accounts WHERE status IN (` + placeholders(len(statuses)) +
		`) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	args := make([]any, 0, len(statuses)+2)
	for _, st := range statuses {
		args = append(args, string(st))
	}
	args = append(args, toDBTime(now))
	query += ` ORDER BY id`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查维护候选账号: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("扫描维护候选 id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历维护候选 id: %w", err)
	}
	return ids, nil
}
```

### 3.3 三个 worker —— **分头处理**（⚠️ 第七轮订正：原方案写「同样的形状」是错的）

⚠️ **三个 worker 的候选集形状不同** ⇒ 处理方式**必须分开**（原方案一笔带过 ⇒ Task 2 派发前订正）。

| worker | 候选集 | 认领方式 | 落状态 |
|---|---|---|---|
| `RefreshWorker` | 状态 = `need_refresh` | **`ClaimForMaintenance`**（按状态认领） | `SetStatusGuarded` |
| `ExpiryScanner` | 状态自带到期时间**且已经到期**（`ListExpired`） | **`ClaimForMaintenanceIDs`**（按具体的 id 认领，**新原语**） | `SetStatusGuarded` |
| `QuotaChecker` | **所有**账号（**含 `fresh`**） | **不认领，维持现状** | 现有 `SetStatus` |

#### 3.3.1 `RefreshWorker` —— 先认领、后动手、最后收尾

⚠️ **形状**（不是逐字代码，是必须满足的顺序）：

```
Sweep:
  ① claims, err := store.ClaimForMaintenance(ctx, []Status{StatusNeedRefresh}, limit, RefreshMaintenanceTTL)
     —— 一次认领一批(认领不动 status,所以 need_refresh 的号还在原地,下一轮还能被认领)
  ② 对每个 claim:
       a. **先核对状态**:claim.Account.Status != StatusNeedRefresh ⇒ 跳过(别人刚处理过)
       b. 调 refresher.RefreshTokens(ctx, claim.Account) —— ⚠️ **网络调用必须在事务之外**
       c. 落库:事务里**重读账号** + **用 SetStatusGuarded(…, claim.Token)** 落状态
          ⇒ 换 token 与改状态在**同一个事务**里(理由见 refresh.go 现有的注释)
          ⇒ 租约令牌对不上 ⇒ ErrLeaseLost ⇒ **整个事务回滚**(新 token 也不落库)
       d. **恰好一次收尾**:
          - 走了 SetStatusGuarded 且成功 ⇒ 租约**已被消费** ⇒ **不许**再 ReleaseMaintenance
          - 跳过 / 系统级失败 / 上游回了空 token ⇒ ReleaseMaintenance(ctx, claim.Token) 归还
          - SetStatusGuarded 返回 ErrLeaseLost ⇒ 租约**已经不是我们的了** ⇒ **什么都不做**
  ③ markDead 路径**必须**核对维护租约 ⇒ 用 SetStatusGuarded(…, claim.Token)
     ⇒ 令牌对不上 ⇒ ErrLeaseLost ⇒ **跳过判死**(不许打死别人的号)
```

⚠️ **TTL 的取法** —— 必须**大于**一次上游调用的最坏耗时：

- 上游 HTTP 的超时是 **600 秒**（`internal/httpclient/bogdanfinn/tls_client.go:31` 的 `tls_client.WithTimeoutSeconds(600)`）；
- 而 `internal/auth.Refresh` **不接 ctx**（`internal/pool/authrefresh/authrefresh.go` 里 `_ = ctx`）⇒ **调用方无法取消它**；
- ⇒ **`RefreshMaintenanceTTL = 1200 秒`（600 × 2）**。

⚠️ **为什么不能拍一个小的** —— 续期会**轮换 refresh_token**
⇒ 租约一过期、第二个 worker 就能认领同一个号 ⇒ 两个 worker 同时续期
⇒ 后到的那个必然 `invalid_grant` ⇒ **把好号判死** ⇒ 不可逆。
⇒ ⚠️ **代价**：worker 崩了 ⇒ 这个号在 `need_refresh` 里**最多滞留 20 分钟**（租约到期前谁也动不了它）
⇒ 这是**故意**的取舍（**宁可慢，不可判死**）。

⚠️ **`RefreshOne(ctx, id)`（点名续期一个号）**：今天**没有生产调用点** ⇒ 本轮**不改它对外的语义**
（它继续是「返回这个号现在是不是 fresh」）⇒ **但它内部也要走同一套「认领 → 落状态 → 收尾」**
⇒ **不许**复制第二份逻辑。

#### 3.3.2 `ExpiryScanner` —— **按 id 认领**（不是按状态）

⚠️ **为什么不能按状态认领** —— `ListExpired` 的候选是
「`status IN (cooldown, quota_exhausted, suspect)` **且** `status_until <= cutoff`」
⇒ 「**状态对得上**」**不等于**「**到期了**」：

- 若用 `ClaimForMaintenance(ctx, ExpiringStatuses, limit, ttl)`
  ⇒ 它会领到**同状态但还没到期**的号
  ⇒ 而候选**按 id 升序**取前 N 个 ⇒ **没到期的那批号一直占着名额**
  ⇒ **真到期的号永远轮不到** ⇒ **饥饿** ⇒ 到期的号一直下架；
- ⇒ **必须按「具体的 id」认领** ⇒ **新增原语 `ClaimForMaintenanceIDs`**（见 §3.1 / §3.2）。

⚠️ **形状**：

```
Sweep:
  ① accs, err := store.ListExpired(ctx, cutoff, limit)
  ② ids := [acc.ID for acc in accs]
  ③ claims, err := store.ClaimForMaintenanceIDs(ctx, ids, ExpiryMaintenanceTTL)
     —— **只认领 ListExpired 给的那几个 id** ⇒ 领不到的(id 不存在 / 已被别人认领 / 已是 fresh)直接跳过
  ④ 对每个 claim:
       a. 事务里重读 + acc.Step(TriggerTimeElapsed, …) —— 与今天一样
       b. **用 SetStatusGuarded(…, claim.Token)** 落状态(到期回池 ⇒ 号变回 fresh ⇒ **可被领用**)
       c. **恰好一次收尾**(同 3.3.1 的 d)
```

⚠️ **为什么到期回池必须带租约守卫** —— 到期回池会把号放回 `fresh`（**可被领用**）
⇒ 若用普通 `SetStatus`（M82：新状态不是 `in_use` ⇒ **清掉租约两列**）
⇒ **租约当场消失** ⇒ 另一个节点立刻能领走这个号
⇒ 而**第一个节点可能还在动它** ⇒ **正是本卡要防的那个窗口**。

⚠️ **TTL 的取法** —— 到期扫描**只做本地读写**，**没有上游调用** ⇒ 可以短
⇒ **`ExpiryMaintenanceTTL = 120 秒`（扫描周期 60 秒 × 2）**。
⚠️ **但不许比扫描周期短**：认领到落状态之间至少跨过一次扫描周期
⇒ TTL < 周期 ⇒ 租约在手里就过期了 ⇒ 守卫失效。

#### 3.3.3 `QuotaChecker` —— **维持现状，不改成「先认领后动手」**

⚠️ **这是第七轮的裁决**（对应 N-2）⇒ **理由**：

1. **它的候选是「所有账号」**（`ListAccounts`），而**维护认领永远不碰 `fresh`**（`withoutFresh`）
   ⇒ 额度巡检**要处理的绝大多数号正是 fresh**（额度用完之前它们是可用的）
   ⇒ **改成「先认领后动手」⇒ 它一个号都认领不到 ⇒ 巡检直接瘫痪** ⇒ **必须维持现状**；
2. **它的动作是幂等的** —— 查额度 → 写额度字段 →（真的是 0 才）下架
   ⇒ 两个节点同时查同一个号 ⇒ **只是多一次上游请求**，不改状态机
   ⇒ 没有 D6 那种「同时续期 / 同时判死」的破坏；
3. **它的写有事务内重读守卫** —— `applyQuota` 在事务里重读，`cur.Status != StatusFresh ⇒ return nil`
   ⇒ **号被领走（变 `in_use`）就写不下去** ⇒ 绝大多数窗口被挡住；
4. **残余窗口**（**只在 Postgres 存在**，SQLite 的连接池上限 1 ⇒ 事务是串行的）：
   事务里重读之后、UPDATE 之前，另一个事务把号领走了
   ⇒ `tx.SetStatus(quota_exhausted)` 会**清掉那个请求租约**（M82）
   ⇒ **后果**：那个在途请求的 `ReleaseLease` 拿到 `ErrLeaseLost` ⇒ **这一次请求的用量归属丢了**
   ⇒ **但不会重复借出**（状态已经变成 `quota_exhausted`，不再可领），**也不会把号弄丢**
   ⇒ ⇒ **明确记为已知取舍**，本卡**不加**新的 CAS 原语
   （加它要扩 `pool.Store` 接口 ⇒ Task 3 的 Postgres 实现也得照做 ⇒ 收益只是「偶尔丢一次用量归属」）。

⚠️ **Task 2 对 `internal/pool/quota.go` 的要求**：**一个字都不许改**
（⇒ 报告里要写一句「`quota.go` 未改动，理由如上」）。

### 3.4 `internal/pool/postgres/schema.sql` —— Postgres 的建表语句

```sql
-- 账号池的窄账号表(Postgres 版)。
--
-- ⚠️ **与 SQLite 版逐列同名同义** —— 两套实现的差别只在方言。
-- ⚠️ **时间列是 BIGINT(UNIX 秒)** —— 与 SQLite 侧同一个口径,
--   不用 TIMESTAMPTZ(两套实现的时间口径必须一致,否则同一套用例跑两个实现会失真)。
-- ⚠️ **id 用 IDENTITY** —— Postgres 的 INTEGER 是 32 位,一律 BIGINT。
--   ⚠️ IDENTITY 与 SQLite 的 AUTOINCREMENT 有一个差别:
--      IDENTITY 默认**可能复用**被删掉的行的 id(SQLite 的 AUTOINCREMENT 不复用)。
--      本卡接受这个差别(账号只增不删),但**写在这里**别让后人当成 bug。
CREATE TABLE IF NOT EXISTS accounts (
  id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  email             TEXT    NOT NULL UNIQUE,
  access_token      TEXT,
  refresh_token     TEXT,
  status            TEXT    NOT NULL,
  status_until      BIGINT,
  fingerprint_id    INTEGER NOT NULL,
  device_id         TEXT    NOT NULL UNIQUE,
  session_id        TEXT    UNIQUE,
  image_remaining   INTEGER,
  image_reset_at    BIGINT,
  quota_checked_at  BIGINT,
  forbidden_count   INTEGER NOT NULL DEFAULT 0,
  used_count        INTEGER NOT NULL DEFAULT 0,
  last_error        TEXT,
  proxy_url         TEXT,
  proxy_identity    TEXT,
  lease_token       TEXT,
  lease_expires_at  BIGINT,
  created_at        BIGINT NOT NULL,
  updated_at        BIGINT NOT NULL
);

-- 取号时按 status 过滤 —— 没有这个索引,账号池一大就退化成全表扫。
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);
-- 候选查询要「按 (used_count, id) 排」。
CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id);
-- 到期扫描要「按状态筛出带到期时间的行、再看 status_until 到没到」。
CREATE INDEX IF NOT EXISTS idx_accounts_status_until ON accounts(status, status_until);
-- ⚠️ **维护租约的候选查询**(D6)—— 认领时要按「租约空着或已过期」筛。
CREATE INDEX IF NOT EXISTS idx_accounts_lease ON accounts(status, lease_expires_at);
```

⚠️ **`fingerprint_id` 保持 `INTEGER`**（模板 id，32 位够）—— 上面已写。

### 3.5 `internal/pool/postgres` —— 与 SQLite 实现的**差异清单**（逐条）

⚠️ **Postgres 实现 = SQLite 实现逐行照抄 + 下面这张表**。**表里没有的，一律照抄。**

| # | SQLite 侧 | Postgres 侧 | 为什么 |
|---|---|---|---|
| 1 | 驱动 `modernc.org/sqlite`，`sql.Open("sqlite", dsn)` | `sql.Open("pgx", dsn)`，**驱动 import `_ "github.com/jackc/pgx/v5/stdlib"`** | pgx 的 stdlib 适配器让 `*sql.DB` / `*sql.Tx` 满足现有的 `querier` 接缝 |
| 2 | 占位符 `?` | 占位符 **`$1` `$2` …**（按出现顺序编号） | D5 |
| 3 | `INTEGER PRIMARY KEY AUTOINCREMENT` | `BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY` | D4 |
| 4 | `res.LastInsertId()` | **`INSERT … RETURNING id`** + `QueryRowContext(...).Scan(&id)` | Postgres 的 `LastInsertId` 不支持 |
| 5 | 唯一性冲突：`msqlite.Error` 的 `Code()&0xff == 19` | **`pgconn.PgError` 的 `Code == "23505"`**（unique_violation） | 方言差异 |
| 6 | `db.SetMaxOpenConns(1)` | **不设上限**（或设一个适中的值）；⚠️ **事务仍然绑定单条连接**（`tx` 天然如此） | SQLite 的写是整库串行，Postgres 不是 |
| 7 | DSN `file:accounts.db?_pragma=…` | DSN `postgres://user:pass@host:5432/db?sslmode=disable` | — |
| 8 | `PRAGMA journal_mode(WAL)` / `busy_timeout` | **没有对应物**（Postgres 自己管 WAL 与锁等待） | — |
| 9 | `_txlock=immediate`（所有事务都是写事务） | **默认 READ COMMITTED** ⇒ D3 的「UPDATE 阻塞后重新求值 WHERE」语义**依赖它** | D3 |
| 10 | 错误文本里带 DSN 吗？ | ⚠️ **不许带 DSN**（DSN 里有口令）⇒ 只许带 host / dbname | D9 |
| 11 | `nullString` / `nullInt` / `toDBTime` / `fromDBTime` | **逐字照抄**（Postgres 有真 NULL，语义一致） | D4 |
| 12 | `querier` 接口 | **逐字照抄**（`*sql.DB` 与 `*sql.Tx` 都满足） | D1 |
| 13 | `WithClock(func() time.Time)` 选项（`internal/pool/sqlite/sqlite.go`） | **照抄一个同名同形状的选项** | ⚠️ **契约套件要能推时钟**（§3.9 的 `open` 第二个返回值）；且 SQLite 的「现在」来自 **Go 的时钟**⇒ Postgres 若用数据库时间，两套实现的时间口径就漂移 |

### 3.6 `internal/token/postgres.go` 与 `internal/usage/postgres.go`

- ⚠️ **这两个包的实现与契约在同一个包里**（`internal/token/token.go` + `sqlite.go` + `memory.go`）
  ⇒ **Postgres 实现也放在同一个包里**（`internal/token/postgres.go` / `internal/usage/postgres.go`），
  **不要**另开子包（那会与现有布局不一致）。
- **差异**：同 §3.5 的第 1/2/4/5/6/8/10/12 条；`internal/token` 的 id 是 `TEXT PRIMARY KEY` ⇒ **没有第 4 条**；
  `internal/usage` 的 `id` 是自增但**用不上**（`Record` 不返回 id）⇒ **也没有第 4 条**。
- ⚠️ **`internal/usage` 的 `COALESCE(SUM(ok), 0)`** —— Postgres 有 `COALESCE` ⇒ 照抄 ✅。
- ⚠️ **`internal/usage` 的 `Events` 查询带 `ORDER BY at, id`** ⇒ Postgres 的 id 是 IDENTITY ⇒ 顺序语义一致 ✅。

### 3.6a `internal/pgdsn` —— **共享的 DSN 脱敏小包**（⚠️ **第十一轮新增**）

⚠️ **为什么要有它**：本卡有**三个** Postgres 实现（`internal/pool/postgres` · `internal/token` · `internal/usage`）
⇒ 三处都要做同一件事：**DSN 里有口令 ⇒ 口令与 DSN 一个字都不许进错误文本**（D9）。
⇒ **不许抄三份**（安全相关的代码抄三份 ⇒ 改一处忘两处）。
⇒ ⇒ **抽成一个极小的普通包**，三个实现都 import 它。

**接口（就两个函数）**：

```go
// Package pgdsn 负责把 DSN（及其中的口令）从错误文本里抹掉。
package pgdsn

// Scrub 返回一个错误：原错误文本里的 DSN 与口令已被抹掉。
// ⚠️ **故意不保留 %w 链** —— 包裹会把可能含 DSN 的原始文本又拼回去。
func Scrub(dsn string, err error) error

// Passwords 返回 DSN 里可能出现的口令的**全部形态**
// （原样 / percent 解码 / keyword=value 形态 / URI query 形态）。
func Passwords(dsn string) []string
```

⚠️ **必须覆盖的 DSN 形态**（**评审实测过**）：
① URL 形态 `postgres://user:password@host/db`；
② **keyword/value 形态** `host=h user=u password=pw dbname=db`；
③ **percent 编码**的口令（`p%40ss` ⇒ 解码后 `p@ss`）；
④ **URI query 形态** `postgres://u@h/db?password=zzz`（libpq 的 URI query 是合法连接参数位置）。

⚠️ **口令解码用 `url.PathUnescape`，不用 `url.QueryUnescape`** ——
后者把 `+` 当空格 ⇒ 会把 `a b` 也登记成待脱敏口令 ⇒ 不相关文本里的 `a b` 会被误抹。

⚠️ **短口令不参与逐字替换**（长度门槛）—— 但 **DSN 原文**永远要整体替换掉。
⚠️ 门槛值由执行者定（≥4）⇒ **但「常见词口令」（`error` / `test` / `true`）仍会误伤** ⇒ 记进账本，不阻塞。

### 3.7 `cmd/gateway` —— DSN 开关与接线

⚠️ **三个开关留空 = 行为与今天一字不差**（D9）。

```go
	// ---- 共享存储(Postgres)----
	// ⚠️ **留空 = 用上面的 SQLite 文件** —— 单机默认路径完全不变。
	//
	// ⚠️ **DSN 里可能有口令** —— 它**不许**进日志、不许进错误文本、不许进 metrics。
	accountsDSN string
	tokensDSN   string
	usageDSN    string
```

```go
	fs.StringVar(&o.accountsDSN, "accounts-dsn", "", "账号库的 PostgreSQL DSN;留空 = 用 -accounts-db 的 SQLite 文件")
	fs.StringVar(&o.tokensDSN, "tokens-dsn", "", "令牌库的 PostgreSQL DSN;留空 = 用 -tokens-db 的 SQLite 文件")
	fs.StringVar(&o.usageDSN, "usage-dsn", "", "用量库的 PostgreSQL DSN;留空 = 用 -usage-db 的 SQLite 文件")
```

⚠️ **接线口径**：`openPoolStore` / `openTokenStore` / `openUsageStore` 现在返回**具体类型**
（`*poolsqlite.Store` / `*token.SQLiteStore` / `*usage.SQLiteStore`）⇒
**要改成返回接口**（`pool.Store` / `token.Store` / `usage.Store`）⇒ 调用方本来就是按接口用的 ⇒ 不受影响。
⇒ **DSN 非空 ⇒ 开 Postgres；为空 ⇒ 开 SQLite**（两条路径共用同一个 `pool.Store` 契约）。

### 3.8 端到端链路

```
运维改主控的规则文件
   ↓（P5-2 已有）
主控把配置快照塞进心跳响应
   ↓（P5-2 已有）
agent 比版本 → ApplyConfig 回调
   ↓（P5-2 已有）
网关改并发数与限流规则
   ↓
（**本卡新增**）节点 A 取号 → Postgres 上的 accounts 行被 UPDATE … WHERE status='fresh' 盖上租约
节点 B 同时取号 → 同一条 UPDATE 影响 0 行 ⇒ 换下一个候选 ⇒ **同一个号不会被两个节点同时领走**
   ↓
（**本卡新增**）节点 A 的续期 worker 认领 need_refresh 的号（维护租约）⇒ 节点 B 的 worker 认领不到 ⇒ **不会同时续期**
```

### 3.9 `internal/pool/pooltest` —— 契约套件的**落地位置**（⚠️ Go 的语言限制逼出来的）

⚠️ **本节是第二轮核对时才发现的** —— 原方案把契约套件放在 `internal/pool/contract_test.go`，**那样 Postgres 那边的测试根本拿不到它**。

- **Go 的硬限制**：**测试文件不能被别的包 import**。
  ⇒ 套件若留在 `internal/pool/contract_test.go`（`package pool`），
  `internal/pool/postgres/postgres_test.go`（**另一个目录**）**永远看不到它** ⇒ 两边各写一份 ⇒ **契约就废了**。
- ⇒ 套件必须放在**能被 import 的普通包**里 ⇒ **`internal/pool/pooltest`**（`package pooltest`）。
  ⚠️ 它是**非测试包却 import `"testing"`** —— 这是 Go 的通行做法（`net/http/httptest` 就是这个套路），
  且它**只被测试文件 import** ⇒ **不会进任何二进制**。
- ⚠️ **`internal/token` 与 `internal/usage` 不需要这个包** —— 它们的 Postgres 实现**就放在包里**（§3.6）
  ⇒ 现有的共享套件（`internal/token/token_test.go:103`、`internal/usage/usage_test.go:16`）
  **直接在包里加第三种实现**即可 ⇒ **不许**给它们也拆 `tokentest` / `usagetest` 包。

```go
// Package pooltest 是 pool.Store 的共享契约套件。
//
// ⚠️ **为什么单独一个包** —— 测试文件不能被别的包 import;
// 而 Postgres 实现在 internal/pool/postgres(另一个目录) ⇒ 套件必须能被 import。
package pooltest

import (
	"testing"
	"time"

	"gptrgtry/internal/pool"
)

// Clock 是「被测实现自己的时钟」。
//
// ⚠️ **为什么套件要拿到它** ——
//   ① T53.6 要断言「到期时刻 = 现在 + TTL」⇒ **TTL 的大小必须被钉住**
//     (用「两次认领的到期时刻之差」那种写法 ⇒ TTL 写错也测不出来);
//   ② T53.9 要**确定性地**推时间;
//   而 **time.Sleep 是 flaky 的根源**(本仓的硬规矩)。
//
// ⚠️ **两个实现都必须支持注入时钟** —— SQLite 已有 `WithClock`(见
//   `internal/pool/sqlite/sqlite.go`);Postgres 实现**照抄一个**(§3.5 第 13 条)。
// ⚠️ 这也**正是 D4 要求的**:SQLite 的「现在」来自 **Go 的时钟**(不是数据库时间),
//   Postgres 若用数据库的 `now()` ⇒ 两套实现的时间口径就会漂移 ⇒ 套件会失真。
type Clock struct {
	// Now 读实现自己的时钟。
	Now func() time.Time
	// Advance 把实现自己的时钟往前推 d。
	Advance func(time.Duration)
}

// RunStoreSuite 跑 pool.Store 的契约套件(T53.1~T53.15)。
//
// ⚠️ **open 是参数** —— 同一套用例要跑 SQLite 与 Postgres 两个实现。
//
// ⚠️ **每条用例都要有牙** —— 「断言了但恒真」= 没写(见 §五 的口诀)。
func RunStoreSuite(t *testing.T, open func(t *testing.T) (pool.Store, Clock)) {
	t.Helper()
	runCases(t, open)
}

// runCases 是全部用例的实现:CRUD 与状态计数(T53.1/T53.2)、
// 租约(T53.3/T53.4/T53.5)、维护租约(T53.6~T53.15)。
func runCases(t *testing.T, open func(t *testing.T) (pool.Store, Clock)) {
	t.Helper()
	// ⚠️ 十三条用例写在这里:逐条的要求见 §五 的用例表。
}
```

- **谁调用它**：
  - `internal/pool/sqlite/sqlite_test.go`（`package sqlite`）⇒ **Task 1** 加一个 `TestStoreSuite`；
  - `internal/pool/postgres/postgres_test.go`（`package postgres`）⇒ **Task 3** 加一个 `TestStoreSuite`
    （⚠️ **没设 `GOPTRGTRY_TEST_PG_DSN` ⇒ `t.Skip`**）。

---

## 四、端到端链路（验收时的观察点）

| 要验的东西 | 怎么看 |
|---|---|
| 两节点不重复借出 | 两个 `pool.Scheduler` 共用一个 Postgres ⇒ 并发取号 ⇒ 断言**同一时刻**没有两个租约指向同一个账号 id |
| 跨节点原子领号 | **契约套件**里那条并发用例（SQLite 侧离线可跑） |
| 巡检不打架 | 两个 `RefreshWorker` 共用一个 Postgres ⇒ 同一个号**只被续期一次**（用假的 refresher 数调用次数） |
| 崩溃不留死租约 | 认领后**不归还** ⇒ TTL 到了 ⇒ 另一个节点能重新认领 |
| 单机路径不变 | 不给任何 DSN ⇒ `go test ./cmd/gateway/...` 全绿 + 行为与今天一致 |

---

## 五、用例表

| 用例 | 性质 | 断言 |
|---|---|---|
| **T53.1** | 契约 · 基本 CRUD | `pool.Store` 的 CRUD 语义（插入/按 id 取/按邮箱取/更新/列出） |
| **T53.2** | 契约 · 状态与计数 | `SetStatus` / `IncrementForbidden` / `IncrementUsed` / `SetQuota` 的语义（**含 nil 额度落成 NULL**） |
| **T53.3** | 契约 · 原子领号 | 两个 goroutine 同时领同一个号 ⇒ **只有一个拿到**（**这条是本卡的核心护栏**） |
| **T53.4** | 契约 · 租约归还与续租 | `ReleaseLease` / `RenewLease` / 令牌对不上 ⇒ `ErrLeaseLost` |
| **T53.5** | 契约 · 到期回收 | `ReclaimExpiredLeases` 只动 `in_use` 的行 ⇒ **不动维护租约的行**（⚠️ 「未来时刻」用 `lease.ExpiresAt.Add(1m)`，**不写死绝对时刻**） |
| **T53.6** | 契约 · 维护认领 | `ClaimForMaintenance` 认领到 ⇒ **租约列被盖上、status 不变**；⚠️ **到期时刻 == 实现自己的「现在」+ TTL**（用套件的 `Clock.Now()` 断言 ⇒ **TTL 的大小必须被钉住**；⚠️ **不许**用「两次认领的到期时刻之差」那种对 TTL 不敏感的写法） |
| **T53.7** | 契约 · 维护认领互斥 | 两个 goroutine 同时认领同一批号 ⇒ **每个号只被认领一次** |
| **T53.8** | 契约 · 维护归还 | `ReleaseMaintenance` 归还 ⇒ 租约列清空、**status 不变**；令牌对不上 ⇒ `ErrLeaseLost` |
| **T53.9** | 契约 · 维护租约可过期 | 推时钟到 TTL 的一半 ⇒ **还抢不走**；再推过 TTL ⇒ **能抢走**（⚠️ **用注入的时钟推时间**，不许 `time.Sleep`） |
| **T53.10** | 契约 · 事务内可调用 | `WithTx` 里 `ClaimForMaintenance` / `ReleaseMaintenance` / `SetStatusGuarded` 都可用；⚠️ **事务回滚 ⇒ 认领随事务回滚**（回滚之后再认领拿得到 ⇒ 没有脏租约） |
| **T53.11** | 契约 · 维护不碰 fresh | `ClaimForMaintenance` **永不领 `fresh` 的号**（就算调用方传了 `fresh` 也一样）⇒ 请求路径与维护路径**不会动同一个号** |
| **T53.12** | 契约 · 落状态带租约守卫 | `SetStatusGuarded` 令牌对得上 ⇒ 状态改了**且租约被消费**；令牌对不上 ⇒ `pool.ErrLeaseLost`（**一个字都不写**） |
| **T53.13** | 契约 · 归还不核对过期 | 「**已过期但尚未被接管**」的维护租约 ⇒ **仍然可以归还**（返回 nil）；「已过期**且被接管**」⇒ 令牌对不上 ⇒ `ErrLeaseLost` |
| **T53.15** | 契约 · 按 id 认领维护租约 | `ClaimForMaintenanceIDs` 认领**指定的几个 id** ⇒ **只领给定的那几个**、**永不领 `fresh`**、**不改 status**；⚠️ **到期时刻 == 实现自己的「现在」 + TTL**（同 T53.6 的写法，**TTL 的大小必须被钉住**）；同一个 id 再认领一次 ⇒ **领不到**；把注入的时钟推过 TTL ⇒ **能再领到**（⚠️ **不许 `time.Sleep`**） |
| **T53.16** | worker · 续期先认领后动手 | `RefreshWorker` **先认领**再续期 ⇒ **没认领到就一个号都不续**（**不调上游**：用假的 refresher 数调用次数，**必须是 0**）；⚠️ 已被别的节点认领的号 ⇒ **状态与 token 一个字都不许动** |
| **T53.17** | worker · 判死要核对租约 | 租约在 worker 干活期间**被别人接管** ⇒ **不许判死**（状态一个字都不许改，**新的 token 也不许落库**）—— **这是 D6 的核心断言** |
| **T53.18** | worker · 到期扫描按 id 认领 | `ExpiryScanner` **只认领 `ListExpired` 给的那几个 id** ⇒ ⚠️ **同状态但还没到期**的号**不许被认领**、**不许被处理**；⚠️ **真到期的那个号必须被回池**（否则就是「按状态认领」造成的**饥饿**） |
| **T53.19** | worker · 到期回池用带守卫落状态 | 到期回池（号变回 `fresh`）⇒ **必须用 `SetStatusGuarded`** ⇒ 租约已被接管 ⇒ **不许落状态**（状态一个字都不许改） |
| **T53.20** | 契约 · 令牌库 | `token.Store` 的四条契约（Create / GetByHash / List / Revoke）**同一套用例**跑 memory / SQLite / Postgres |
| **T53.21** | 契约 · 用量库 | `usage.Store` 的三条契约（Record / Summary / Events）**同一套用例**跑 memory / SQLite / Postgres |
| **T53.22** | 接线 · DSN 留空 | 不给 DSN ⇒ **行为与今天一字不差**（SQLite 路径） |
| **T53.23** | 接线 · DSN 非空 | 给了 DSN ⇒ 走 Postgres；⚠️ **没有 DSN 的机器上这条要 `t.Skip`** |
| **T53.24** | 凭据卫生 | **DSN 不许进**日志、错误文本、metrics；⚠️ **DSN 的口令一个字都不许出现** |
| **T53.25** | 端到端 · 两节点 | 两个调度器共用一个 Postgres ⇒ **同一个号不会被两个节点同时领走**（⚠️ 没有 Postgres 时 `t.Skip`） |
| **T53.26** | 契约 · 按 id 认领**绝不领 `in_use`** | 「**`in_use` 且租约已过期但还没被回收**」的号 ⇒ `ClaimForMaintenanceIDs` **领不到**（⚠️ 旧守卫 `status <> 'fresh'` 会领到它 ⇒ 归还时清空租约两列 ⇒ `ReclaimExpiredLeases` 永远收不回来 ⇒ **号永久退出池子**）—— **第八轮补** |
| **T53.27** | worker · `ctx` 取消时归还未处理的租约 | 一批认领里**中途 `ctx` 被取消** ⇒ **本批还没处理的那几个 claim 全部被归还**（⇒ 立刻就能被再次认领）⇒ **一次认领 ⇒ 恰好一次收尾**（⚠️ 归还要用**不被取消的 ctx**，否则归还自己就失败了）—— **第八轮补** |
| **T53.28** | worker · `RefreshOne` 对非 `need_refresh` 的号**不续期** | 点名一个**不是 `need_refresh`** 的号 ⇒ **不认领、不调上游**（假续期器调用次数 = 0）⇒ 状态与 token 一个字都不许动 —— **第八轮补** |
| **T53.29** | worker · **归还失败**不被静默吞掉 | `ReleaseMaintenance` 返回**非 `ErrLeaseLost`** 的错误 ⇒ 报告里 **`Failed` 递增 + 失败明细里有这个号的 id**（⚠️ `ErrLeaseLost` 仍然只算 `Skipped`）—— **第八轮补** |
| **T53.30** | worker · **处理途中** `ctx` 被取消 ⇒ 那个号的租约仍被归还 | 取消点落在「**某个号正在处理**」的窗口里（不是「一号处理完、二号未处理」的批量窗口）⇒ **那个号的租约仍被归还**（⇒ 立刻能用 `ClaimForMaintenanceIDs` 再认领到）⇒ 状态仍是 `need_refresh`（取消时不该落状态）⇒ `Sweep` 的 error 仍是 `ctx.Err()` —— **第九轮补**（T53.27 验的是**批量**路径，本条验**单条**路径） |
| **T53.31** | postgres · **离线** · 占位符编号审计 | 用**假 querier** 抓下**每一条** SQL 构造点产生的真实 SQL + 参数 ⇒ 断言 ① **编号集合 == `{1..len(args)}`**（不多不少不缺）② **没有同一个 `$n` 被引用两次**（参数复用）—— ⚠️ **必须覆盖 N=1 与 N=3 两种状态个数**（`ClaimForMaintenance` 曾经在这里错位）—— **第十轮补** |
| **T53.32** | postgres · **离线** · DSN 脱敏 | 三种 DSN 形态（`postgres://u:pw@h/db` · `host=… password=pw …` 的 keyword/value 形态 · **percent 编码**的口令）⇒ 口令**一个字都不许出现在**错误文本里；且**短口令**（如 `"a"`）**不许**把整条消息打成碎片 —— **第十轮补** |
| **T53.33** | postgres · **离线** · 唯一性冲突判列 | `pgconn.PgError{Code:"23505"}` ⇒ ① 只有 `ConstraintName:"accounts_email_key"` ⇒ 翻译成 `pool.ErrEmailExists`；② **没有** `ConstraintName`、只有 `Detail`（形如 `Key (email)=…`）⇒ **也**翻译成 `pool.ErrEmailExists`；③ `ConstraintName:"accounts_device_id_key"` ⇒ **不许**误报成邮箱冲突 —— **第十轮补** |

⚠️ **每条用例都要有牙** —— 「断言了但恒真」= 没写。写完自己看一遍：
把实现里的关键判断去掉，用例**必须变红**。

---

## 六、变异表

| # | 变异点 | 应红的用例 |
|---|---|---|
| **P53-M1** | `claimAccount`（领号）里**去掉 `status='fresh'` 守卫** | T53.3 |
| **P53-M2** | 「租约空着或已过期」那段守卫 —— ⚠️ **候选查询与 UPDATE 两处**一起去掉（只去掉一处 ⇒ 另一处照样挡住 ⇒ **不会红**，是假阴性） | T53.7 |
| **P53-M3** | `claimMaintenance` 里**顺手改了 `status`** | T53.6 |
| **P53-M4** | `ReleaseMaintenance` 里**不核对令牌**（去掉 `WHERE lease_token = ?`） | T53.8 |
| **P53-M5** | **不设租约**（在 `claimForMaintenance` 里**跳过那条认领 UPDATE**）—— ⚠️ **改写时必须让 `token` 仍被使用**（补一句 `_ = token`），否则**编译失败 = 假红** | T53.6 |
| **P53-M15** | `RefreshWorker.Sweep` 里**不先认领**（把 `ClaimForMaintenance` 换回 `ListByStatus`） | T53.16 |
| **P53-M16** | `markDead` 路径里**不核对维护租约**（用普通 `SetStatus` 代替 `SetStatusGuarded`） | T53.17 |
| **P53-M8** | `ReclaimExpiredLeases` 里**把 `status='in_use'` 的条件去掉** | T53.5 |
| **P53-M9** | Postgres 实现里 `RETURNING id` **换成不取 id**（或用 `LastInsertId`） | T53.1 |
| **P53-M10** | Postgres 实现里**唯一性冲突不翻译成领域错误** | T53.1 |
| **P53-M11** | `SetStatusGuarded` 里**不核对租约令牌**（去掉 `WHERE … AND lease_token = ?`） | T53.12 |
| **P53-M12** | 维护认领**不再排除 `fresh`**（去掉 `withoutFresh` 过滤） | T53.11 |
| **P53-M13** | `ReleaseMaintenance` 里**加上过期守卫**（`AND lease_expires_at > ?`） | T53.13 |
| **P53-M14** | `claimMaintenanceByID` 里**去掉「租约空着或已过期」那段守卫**（⚠️ 这一处只有一段，只去掉这一段） | T53.15 |
| **P53-M17** | `ExpiryScanner.Sweep` 里**用按状态认领代替按 id 认领**（把 `ClaimForMaintenanceIDs` 换成 `ClaimForMaintenance(ExpiringStatuses…)`）⇒ 会领到**没到期**的号 ⇒ 真到期的号**饿死** | T53.18 |
| **P53-M18** | `ExpiryScanner.recover` 里**用普通 `SetStatus` 代替 `SetStatusGuarded`** ⇒ 租约被接管也照样落状态 | T53.19 |
| **P53-M19** | `Sweep` 里 **`ctx` 取消时不归还本批未处理的 claim**（把「提前返回前的归还」那段去掉）⇒ 租约挂到 TTL | T53.27 |
| **P53-M20** | `claimMaintenanceByID` 里**去掉「永不碰 `in_use`」**（守卫退回 `status <> 'fresh'`）⇒ 会领到「租约已过期但未回收」的 in_use 号 | T53.26 |
| **P53-M21** | `RefreshOne` 里**去掉「只有 need_refresh 才认领」的前置判断** ⇒ 对不是 need_refresh 的号也会认领 | T53.28 |
| **P53-M22** | `releaseClaim` 里**重新吞掉所有归还错误**（忽略非 `ErrLeaseLost` 的错误）⇒ 归还失败不可观测 | T53.29 |
| **P53-M23** | **单条归还路径**里去掉「不被取消的 ctx」（把 `releaseClaim` 内部那层 `context.WithoutCancel` 去掉，或把某一处调用点改回可取消的 ctx）⇒ 取消恰好落在「某个号正在处理」时，那个号的租约**挂到 TTL** ⇒ **号 20 分钟续不了期、也回不了池** | T53.30 |
| **P53-M24** | `internal/pool/postgres` 的 `placeholders(n)` 里把 `$n` 生成改回 `?`（照抄 SQLite 版的写法） | postgres 的占位符离线单测（**第十轮**：随 T53.31 一并纳入编号审计） |
| **P53-M25** | `claimMaintenance` 的 IN 列表退回 `placeholders(len(statuses))`（**编号从 $1 起编 ⇒ 状态值没被引用**） | T53.31 |
| **P53-M26** | `dsnPassword` 去掉 **keyword/value 形态**（`password=…`）的支持 ⇒ 口令原样进错误文本 | T53.32 |
| **P53-M27** | `mapWriteError` 去掉基于 `pe.Detail`（`Key (email)=…`）的兜底 ⇒ 只剩约束名判据 | T53.33 |

### 6.1 硬约束

- 变异必须**真的让测试变红**，而且**红在指定用例上**。
- ⚠️ **编译失败或 panic 算「假红」** —— 那说明变异点写错了，要重写这条变异。
- ⚠️ **锚点必须逐字且唯一** —— 短片段会命中注释里的同一段话；**锚在代码上**。
- ⚠️ **还原不许用 `git checkout --` / `git restore`** —— 要**重新拷一份干净的**文件再拷回去，并核对 sha1。
- ⚠️ **变异期间的临时改动不进提交**；跑完**必须还原**，`git status` 里不能留下它。
- ⚠️ **第七轮订正**：原 **P53-M6**（续期不先认领）与 **P53-M7**（判死不核对租约）
⇒ **编号作废** ⇒ 含义并入新的 **P53-M15 / P53-M16**（免得两条变异说同一件事）。

⚠️ **P53-M9 / P53-M10 只在有 Postgres 的机器上做** ⇒ 没有就**如实写「没做，缺 Postgres」**，**不许编**。

---

## 七、下游义务

| 义务 | 归属卡 | 内容 |
|---|---|---|
| **SQLite → Postgres 的数据迁移** | **另开卡** | 本卡**不做**迁移工具（见 D10）；账号可走现有的 JSON 导入，令牌库**缺导出工具**，用量库可只迁近 N 天 |
| **配置模板里的 DSN 开关** | **另开卡** | 本卡**不**往 `config/gateway.example.conf` 写新开关（P5-2 的下游义务同款：会牵动 P4-8~P4-11 的验收） |
| **`docs/gateway-ops.md` 的 DSN 说明** | **另开卡** | 那份手册的验收写死「手册里出现的每条命令都能在 `cmd/gateway` 的子命令表里找到」⇒ 新开关要写进去，但要跟 P4-8~P4-11 一起做 |
| **Postgres 的部署与备份** | **另开卡 / 运维** | 本卡只管「代码能连上」；备份、复制、监控是运维的事 |
| **主控多实例 / 配置持久化** | **另开卡** | P5-2 的下游义务同款：本卡的规则文件仍是**单机**的 |
| **谁能改配置（远程管理面）** | **P5-4** | 本卡不碰 |

---

## 八、Task

### Task 1: 存储契约的可移植性收口 —— 三个新原语 + 契约套件

**Files:**
- Modify: `internal/pool/store.go`（加 `ClaimForMaintenance` / `ReleaseMaintenance` / `SetStatusGuarded` 三个方法）
- Modify: `internal/pool/sqlite/sqlite.go`（三个原语的 SQLite 实现，见 §3.2）
- Create: `internal/pool/pooltest/suite.go`（**`pool.Store` 的契约套件** —— 今天没有；⚠️ 必须是**普通包**，理由见 §3.9）
- Modify: `internal/pool/sqlite/sqlite_test.go`（加一个 `TestStoreSuite`，把套件跑在 SQLite 实现上）
- Modify: `internal/usage/usage_test.go`（⚠️ **共享套件已经在了**（第 16 行的 `runStoreSuite`）⇒ 这一步**只核对**，缺哪条补哪条）

**Interfaces:**
- Consumes: 现有的 `pool.Store`、`AcquireLease` 的形状（`internal/pool/sqlite/sqlite.go:576` 的 `acquireLease`）。
- Produces: `pool.Store.ClaimForMaintenance` / `pool.Store.ReleaseMaintenance` / `pool.Store.SetStatusGuarded`；
  `internal/pool/pooltest/suite.go` 里的
  `pooltest.RunStoreSuite(t, open func(t *testing.T) (pool.Store, pooltest.Clock))`，
  以及 `pooltest.Clock{Now func() time.Time; Advance func(time.Duration)}`。

- [ ] **Step 1**: 给 `pool.Store` 加三个方法 —— 照抄 §3.1。
  ⚠️ **加接口方法会让所有实现 `pool.Store` 的类型失效** —— 全仓只有一个实现
  （`internal/pool/sqlite/sqlite.go:63` 的 `var _ pool.Store = (*Store)(nil)`）⇒ 补上实现即可。
- [ ] **Step 2**: 给 SQLite 实现这三个方法 —— 照抄 §3.2（含 `claimMaintenance` 与 `maintenanceCandidateIDs`）。
  ⚠️ **`claimForMaintenance` 的开头要加 `statuses = withoutFresh(statuses)`**（维护认领永远不碰 fresh 的号）。
- [ ] **Step 3**: 写 `internal/pool/pooltest/suite.go` 的契约套件 —— 覆盖 T53.1~T53.14；
  ⚠️ **它必须是普通包 `pooltest`（§3.9）**，且**导出**（`RunStoreSuite`）——
  因为 Postgres 那边的测试在**另一个目录**，要 import 它。
  ⚠️ **`open` 的形状是 `func(t *testing.T) (pool.Store, pooltest.Clock)`** ——
  `Clock` 有 `Now` 与 `Advance` 两个函数（T53.6 用 `Now` 钉住 TTL，T53.9 用 `Advance` 推时间；⚠️ **不许 `time.Sleep`**）。
  ⚠️ **不是** token 那个 `open func(t *testing.T) Store` 的形状 —— **pool 的契约要能读时钟、也能推时钟**。
- [ ] **Step 4**: 在 `internal/pool/sqlite/sqlite_test.go` 加 `TestStoreSuite`，把套件跑在 SQLite 实现上
  （**这是套件的第一次落地** —— 没有它，套件只是一堆没人跑的代码）。
- [ ] **Step 5**: 核对 `internal/usage/usage_test.go` —— 共享套件**已经在**（第 16 行）⇒
  只需确认 **Record / Summary / Events 三条契约**都在套件里，缺哪条补哪条；**不许重构成别的形状**。
- [ ] **Step 6**: 跑 `go build ./... && go vet ./... && go test ./internal/pool/... ./internal/usage/... -count=1` 全绿。
- [ ] **Step 7**: 变异自证 **P53-M2 / P53-M3 / P53-M4 / P53-M5 / P53-M8 / P53-M11 / P53-M12 / P53-M13**。
- [ ] **Step 8**: 提交（显式 pathspec）。

```bash
git add -- internal/pool/store.go internal/pool/sqlite/sqlite.go \
          internal/pool/pooltest/suite.go internal/pool/sqlite/sqlite_test.go \
          internal/usage/usage_test.go
```

### Task 2: 巡检 worker 改成「先认领、后动手」（⚠️ **三个 worker 分头处理**，见 §3.3）

**Files:**
- Modify: `internal/pool/store.go`（加**第四个**原语 `ClaimForMaintenanceIDs`）
- Modify: `internal/pool/sqlite/sqlite.go`（`ClaimForMaintenanceIDs` 的 SQLite 实现，见 §3.2）
- Modify: `internal/pool/pooltest/suite.go`（**新增 T53.15**）
- Modify: `internal/pool/refresh.go`（`RefreshWorker`：先认领后动手 + 恰好一次收尾 + TTL 常量）
- Modify: `internal/pool/expiry.go`（`ExpiryScanner`：先认领后动手 + 按 id 认领 + TTL 常量）
- Modify: `internal/pool/refresh_test.go`（**新增 T53.16 / T53.17** + 两个测试夹具）
- Modify: `internal/pool/expiry_test.go`（**新增 T53.18 / T53.19**）

⚠️ **`internal/pool/quota.go` 一个字都不许改**（理由见 §3.3.3）。

**Interfaces:**
- Consumes: Task 1 的 `ClaimForMaintenance` / `ReleaseMaintenance` / `SetStatusGuarded`。
- Produces:
  - `pool.Store.ClaimForMaintenanceIDs(ctx context.Context, ids []int64, ttl time.Duration) ([]Lease, error)`；
  - `pool.RefreshMaintenanceTTL`（**1200 秒**）；
  - `pool.ExpiryMaintenanceTTL`（**120 秒**）。

- [ ] **Step 1**: 给 `pool.Store` 加第四个原语 `ClaimForMaintenanceIDs` —— 照抄 §3.1。
  ⚠️ **加接口方法会让所有实现失效** —— 全仓只有一个实现（`internal/pool/sqlite/sqlite.go`）⇒ 补上即可。
- [ ] **Step 2**: 给 SQLite 实现它 —— 照抄 §3.2（含 `claimForMaintenanceIDs` 与 `claimMaintenanceByID`）。
- [ ] **Step 3**: 契约套件加 **T53.15**（按 id 认领）—— 照抄 §五 的那一行断言，形状照 **T53.6**。
  ⚠️ **必须放在共享套件里**（Task 3 的 Postgres 实现也要跑它）。
- [ ] **Step 4**: `RefreshWorker` 改造 —— 照抄 §3.3.1 的形状。
  ⚠️ **「恰好一次收尾」是硬要求**（N-6）：每条路径要么 `SetStatusGuarded`（**消费**租约），
  要么 `ReleaseMaintenance`（**归还**租约）⇒ **不许两条都做，也不许两条都不做**。
  ⚠️ **`ErrLeaseLost` 不算失败** ⇒ 归入 `Skipped`（租约被别人接管是正常并发现象，不是系统故障）。
- [ ] **Step 5**: `ExpiryScanner` 改造 —— 照抄 §3.3.2 的形状（**按 id 认领**，不是按状态）。
- [ ] **Step 6**: `QuotaChecker` —— **一个字都不许改**。
- [ ] **Step 7**: 写 **T53.16 / T53.17**（`internal/pool/refresh_test.go`）与
  **T53.18 / T53.19**（`internal/pool/expiry_test.go`）。
  ⚠️ 需要**两个测试夹具**：
  ① **可推进的时钟**（现有 `newRefreshStore` / `newExpiryStore` 用的是**固定**时钟 ⇒ 新用例要另造一个可推进的，
     且**存储层的时钟与 worker 的时钟必须是同一个变量** ⇒ 推一次两边一起动）；
  ② **「认领之后立刻把租约抢走」的 Store 包装** —— 照抄 `internal/pool/expiry_test.go` 里
     **`failingStore` 的形状**：**内嵌 `pool.Store`**（未覆写的方法转给真库）
     + **覆写 `WithTx`**（⚠️ 事务里拿到的必须是包装过的那份，否则事务内的调用绕过包装 ⇒ 测不到）。
- [ ] **Step 8**: 跑 `go build ./... && go vet ./... && go test ./internal/pool/... -count=1` 全绿。
  ⚠️ **既有测试必须仍然是绿的** —— 尤其 `internal/pool/refresh_test.go` 与 `internal/pool/expiry_test.go`
  里断言 `rep.Candidates` 的那几条（⇒ **认领数必须与候选数一致** ⇒ 认领真的发生了）。
- [ ] **Step 9**: 变异自证 **P53-M14 / P53-M15 / P53-M16 / P53-M17 / P53-M18**。
- [ ] **Step 10**: 提交（显式 pathspec）。

```bash
git add -- internal/pool/store.go internal/pool/sqlite/sqlite.go internal/pool/pooltest/suite.go \
          internal/pool/refresh.go internal/pool/expiry.go \
          internal/pool/refresh_test.go internal/pool/expiry_test.go
```

### Task 3: `internal/pool/postgres` —— 账号池的 Postgres 实现

**Files:**
- Create: `internal/pool/postgres/schema.sql`（照抄 §3.4）
- Create: `internal/pool/postgres/postgres.go`（**照抄 SQLite 实现 + §3.5 的差异清单**）
- Create: `internal/pool/postgres/postgres_test.go`（**跑 Task 1 的契约套件**；⚠️ 没有 DSN 时 `t.Skip`）
- Modify: `go.mod` / `go.sum`（加 `github.com/jackc/pgx/v5`）

**Interfaces:**
- Consumes: Task 1 的契约套件（`internal/pool/pooltest/suite.go` 的 `pooltest.RunStoreSuite`）。
- Produces: `postgres.Open(dsn string, opts ...Option) (*Store, error)`，满足 `pool.Store`。

- [ ] **Step 1**: 写 `schema.sql` —— 照抄 §3.4。
- [ ] **Step 2**: 写 `postgres.go` —— 照抄 `internal/pool/sqlite/sqlite.go` 的**结构**，逐条套 §3.5 的差异清单。
  ⚠️ **`querier` / `toDBTime` / `fromDBTime` / `nullString` / `nullInt` / `accountColumns` / `scanAccount` 逐字照抄**。
  ⚠️ **错误文本里不许带 DSN**（D9）。
- [ ] **Step 3**: 写 `postgres_test.go` —— 跑契约套件；⚠️ **`GOPTRGTRY_TEST_PG_DSN` 没设就 `t.Skip`**。
  ⚠️ **套件从 `internal/pool/pooltest` import**（`pooltest.RunStoreSuite`）—— 它在**另一个目录**，
  所以必须是**能 import 的普通包**（§3.9）。
- [ ] **Step 4**: 跑 `go test ./internal/pool/... -count=1`（**没 Postgres ⇒ Postgres 那几条跳过，其余全绿**）。
- [ ] **Step 5**: 变异自证 **P53-M1 / P53-M9 / P53-M10**（⚠️ 后两条**没有 Postgres 就如实写「没做」**）。
- [ ] **Step 6**: 提交（显式 pathspec）。

### Task 4: `internal/token/postgres.go` 与 `internal/usage/postgres.go`（⚠️ **第十一轮订正：加一个共享的 DSN 脱敏小包**）

**Files:**
- Create: `internal/pgdsn/pgdsn.go`（**新建的共享小包** —— §3.6a）+ `internal/pgdsn/pgdsn_test.go`
- Create: `internal/token/postgres.go`（⚠️ **`package token`** —— 与现有实现同一个包，见下）
- Create: `internal/usage/postgres.go`（⚠️ **`package usage`** —— 同上）
- Modify: `internal/token/token_test.go` / `internal/usage/usage_test.go`（**把 Postgres 加进现有的套件**）
- Modify: `internal/pool/postgres/postgres.go`（**改成调用 `internal/pgdsn`** ⇒ 三处不抄三份；
  ⚠️ **既有用例 T53.32 等必须仍然绿**）
- Modify: `go.mod` / `go.sum`（pgx 已在 Task 3 加过，这里不再动）

⚠️ **为什么这两个 Postgres 实现必须放在包里**（不能建 `internal/token/postgres/` 子包）：
`token_test.go` 是 `package token` ⇒ 若它 import 一个**子包**，而子包又 import `token`
⇒ **import cycle** ⇒ **测试编译不过**。
⇒ 而这两个包的共享套件**本来就在包里**（`token_test.go:103` / `usage_test.go:16`）
⇒ **套件不用重构**，直接往现有套件里加第三种实现即可。

**Interfaces:**
- Consumes: Task 1/3 的套件形状与 Postgres 实现；§3.6a 的 `internal/pgdsn`。
- Produces: `token.OpenPostgres(dsn string, ...) (Store, error)` / `usage.OpenPostgres(dsn string, ...) (Store, error)`。

- [ ] **Step 1**: `internal/pgdsn/pgdsn.go` —— §3.6a（**先把共享件做出来**）。
- [ ] **Step 2**: `internal/token/postgres.go` —— 照抄 `internal/token/sqlite.go` + §3.5 的差异（**注意它没有第 4 条**）。
- [ ] **Step 3**: `internal/usage/postgres.go` —— 照抄 `internal/usage/sqlite.go` + §3.5 的差异。
- [ ] **Step 4**: `internal/pool/postgres/postgres.go` 改成调用 `internal/pgdsn`（⚠️ **行为不许变弱**；既有用例必须仍然绿）。
- [ ] **Step 5**: 把 Postgres 加进两边的**现有**套件（⚠️ **不许重构套件的形状**；没 DSN 就 `t.Skip`）。
- [ ] **Step 6**: 跑 `go test ./internal/token/... ./internal/usage/... ./internal/pool/... -count=1`。
- [ ] **Step 7**: 提交（显式 pathspec）。

### Task 5: 接线 —— DSN 开关 + 端到端

**Files:**
- Modify: `cmd/gateway/main.go`（三个开关 + `open*Store` 改返回接口）
- Modify: `cmd/gateway/main_test.go`（T53.22 / T53.23 / T53.24 / T53.25）

**Interfaces:**
- Consumes: Task 3/4 的 Postgres 实现。
- Produces: `-accounts-dsn` / `-tokens-dsn` / `-usage-dsn` 三个开关。

- [ ] **Step 1**: 加三个开关 + 改 `open*Store` 的返回类型为接口 —— 照抄 §3.7。
- [ ] **Step 2**: `open*Store` 里「DSN 非空 ⇒ Postgres，为空 ⇒ SQLite」两条路径。
  ⚠️ **DSN 不许进日志、不许进错误文本**（D9）⇒ 错误只许带 host / dbname。
- [ ] **Step 3**: 写断言 —— T53.22 / T53.23 / T53.24 / T53.25。
- [ ] **Step 4**: 跑 `go build ./... && go vet ./... && go test ./... -count=1` 全绿。
- [ ] **Step 5**: 提交（显式 pathspec）。

---

## 九、明确不做

- ❌ **SQLite → Postgres 的数据迁移工具**（D10）—— 另开卡。
- ❌ **Postgres 的部署/备份/复制/监控** —— 运维的事。
- ❌ **Redis / MySQL / etcd** —— P5-1 D1 已排除（Redis 塞不进关系数据；MySQL 要 8.0 才有 `SKIP LOCKED`；etcd 只适合当协调）。
- ❌ **`FOR UPDATE SKIP LOCKED`** —— D3 已排除（破坏排序语义 + 两套实现漂移）。
- ❌ **主控多实例 / 主控状态共享** —— D7；另开卡。
- ❌ **跨机房容灾 / 多活** —— 不在本卡。
- ❌ **Postgres 连接池调优 / pgbouncer** —— 运维的事。
- ❌ **把三个库合成一个 Go 对象** —— D2。

---

## 十、协调方订正与验证记录

### 第一轮（落盘前的现状核对 —— 2026-12-04）

- ⚠️ **好消息**（这几条让本卡的工作量远小于预期）：
  ① `pool.Store` 的注释早就写明「**接口里不能出现任何实现专有的类型**（不出现 `[]byte`、不出现裸整数时间戳、不出现 SQL 字符串、不出现 `*sql.DB`）」，
     而且**租约原语（AcquireLease/RenewLease/ReleaseLease/ReclaimExpiredLeases）已经在接口里**了
     ⇒ **换 Postgres 时调度器（`internal/pool/lease.go`）一个字都不用改**；
  ② `internal/token/token_test.go` **已经有共享契约套件**（`runStoreSuite(t, open)`）⇒ D8 的模式**是本仓既有惯例**，不是本卡新造；
  ③ `internal/token` / `internal/usage` **各有 memory 实现** ⇒ 「存储层可替换」的口径**是本仓既有惯例**；
  ④ SQLite 侧的 `querier` 接缝（`internal/pool/sqlite/sqlite.go:66`）**正好是 `*sql.DB` 与 `*sql.Tx` 的公共部分**
     ⇒ **pgx 的 stdlib 适配器可以直接复用它** ⇒ Postgres 实现能**逐行照抄**；
  ⑤ **领号的原子性靠的是「UPDATE 带守卫 + 看影响行数」**（`claimAccount`）
     ⇒ 这条 SQL 在 Postgres 上**语义完全一样** ⇒ **不必发明新的领号语句**。
- ⚠️ **核过 SQLite 专有构造**（全仓扫描）：只有 `INTEGER PRIMARY KEY AUTOINCREMENT`（2 处）、
  `?` 占位符、`LastInsertId()`（**只有 pool 有**）、唯一性冲突的错误码（`sqliteConstraint = 19`）、
  `_txlock=immediate` / WAL / `busy_timeout` ⇒ **方言差异一共就 §3.5 那 12 条**，没有隐藏的 SQLite 依赖。
  ⚠️ **没有**用到 `json_each`、`strftime`、`sqlite_master`、`INSERT OR IGNORE` ⇒ 不依赖 JSON1 扩展。
- ⚠️ **发现了本卡真正的坑（D6）**：共享存储之后，**两个节点的巡检 worker 会同时续期同一个号**；
  而 `RefreshWorker.markDead` 的注释（`internal/pool/refresh.go:315`）自己写着
  「两个 worker 同时续期同一个号时，后到的那个必然拿到 400 invalid_grant」——
  ⚠️ **但「事务里重读状态」那个守卫挡不住「对方还没提交」的窗口**
  ⇒ **后到的那个会把一个好号打成 `dead`**，而 dead 只能人工重新导入 ⇒ **不可逆**。
  ⇒ **本卡必须给巡检 worker 加「先认领后动手」** ⇒ 这**超出了卡片「坑」一节写的范围**，是本卡**扩出来**的一条。
- ⚠️ **核过主控的注册表**：`internal/control/master/registry.go:67` 是 `map[string]control.NodeInfo` + 互斥锁
  ⇒ **本来就是单进程内存态** ⇒ **不共享、不动**（D7）。
- ⚠️ **本机没有 PostgreSQL、没有 docker/podman、没有 psql** ⇒
  ⇒ **Postgres 侧的真实验收需要一台有 Postgres 的机器**（D8）⇒ **这是本卡的一条人工前置**；
  ⇒ **契约套件 + `t.Skip`** 是本卡能做到的最好兜底（离线可跑的部分全跑，Postgres 的部分在有库时跑）。
- ⚠️ **卡片的工作量估计（5h）明显偏小** ⇒ 本卡拆成 5 个任务（§八），并注明**可以砍掉 Task 4**（见 §1.4）。

### 第二轮（**派发前的代码核对** —— 2026-12-04）

⚠️ **规则**：**方案里的参考实现必须对着真实代码核过，并在仓库外编译过**，才能派发。
这一轮把 §3.1/§3.2 的参考实现**拷到仓库外**（`D:\tmp\p53check`，用 `git archive HEAD` 取干净树），
注入 `internal/pool/store.go` 与 `internal/pool/sqlite/`，加一条探针用例，跑 `go build ./... && go vet ./internal/pool/... && go test`。
⇒ **核出三处真缺陷**（都是方案自己的错，不是实现的错）：

- ⚠️ **缺陷 1（编译不过）**：`maintenanceCandidateIDs` 原本写成**自由函数**却在里面调 `s.nowSec()`
  ⇒ 自由函数没有 `s` ⇒ **编译错误**。
  ⇒ 改成 **`now time.Time` 由调用方传进来**。
- ⚠️ **缺陷 2（会死等 / 违约）**：`ClaimForMaintenance` 原本在 `s.inTx` 时返回 `errNestedTx`
  —— 而 `AcquireLease` 的口径是「**在事务里就复用外层事务**」⇒ 返回 `errNestedTx` 与 `WithTx` 的契约**冲突**，
  且在 `SetMaxOpenConns(1)` 下**会死等**（外层事务占着唯一那条连接）。
  ⇒ 改成 **`if s.inTx { return s.claimForMaintenance(ctx, statuses, limit, ttl, s.q) }`**，
  并把干活的部分拆成 `claimForMaintenance(ctx, statuses, limit, ttl, q querier)`（与 `acquireLease` 的拆法同款）。
- ⚠️ **缺陷 3（缺 import）**：`LIMIT` 原本用 `strconv.Itoa(limit)` 拼进 SQL
  ⇒ `internal/pool/sqlite/sqlite.go` 的 import 表里**没有 `strconv`** ⇒ **编译错误**。
  ⇒ 改成 **`LIMIT ?` 占位符**（Postgres 侧同款 `LIMIT $n` ⇒ 两套实现一个写法）。
- ⚠️ 顺带**收紧**了两处口径：到期比较用 **`<=`**（与 `ReclaimExpiredLeases` 一致）；
  `ttl <= 0` ⇒ **`pool.DefaultLeaseTTL`**（与 `AcquireLease` 一致）。
- ⚠️ 顺带**补了接口注释**：两个新方法都加上了「⚠️ **事务内可调用**」那一条（与既有租约原语同口径）。
- ✅ **仓库外验证通过**：`go build ./...`、`go vet ./internal/pool/...` 全过，
  探针用例（认领到 1 条 / **status 不变** / 再认领拿到 0 条 / `fresh` 的号不动 /
  归还后可再认领 / 令牌对不上返回 `pool.ErrLeaseLost` / `limit` 在存储侧生效 / `ttl=0` 用默认 TTL）**全绿**。
  ⚠️ 验证用的临时目录**用完即删**。

### 第三轮（**契约套件的落地位置** —— 2026-12-04）

⚠️ **本轮核的是「Go 的语言限制」，不是代码** —— 结果**推翻了原方案的一个文件清单**：

- **Go 不许 import 别的包的测试文件**。
  ⇒ 原方案把契约套件放在 `internal/pool/contract_test.go`（`package pool`），
  而 Postgres 实现在 **`internal/pool/postgres/`（另一个目录）** ⇒ `postgres_test.go` **根本拿不到那个套件**
  ⇒ 两边各写一份 ⇒ **「契约」名存实亡**。
- ⇒ 套件改放**能被 import 的普通包** **`internal/pool/pooltest`**（导出 `RunStoreSuite`），
  并在 `internal/pool/sqlite/sqlite_test.go` 里加 `TestStoreSuite` **第一次落地**（§3.9）。
- ⚠️ **核对时发现 `internal/usage/usage_test.go:16` 的共享套件已经在了**
  ⇒ 原方案 Task 1 的 Step 4「把两条用例合成一个套件」是**过时**的 ⇒ 改成「**只核对**三条契约在不在，缺哪补哪」。
- ⚠️ **连带澄清 `internal/token` / `internal/usage` 的 Postgres 实现必须放包里**（`package token` / `package usage`）：
  它们的测试文件是**同一个包**（`package token`）⇒ 若 Postgres 另开子包，测试 import 子包 ⇒ **import cycle** ⇒ **编译不过**。
  ⇒ 这两个包**不需要** `pooltest` 那种共享包（§八 Task 4）。

### 第四轮（**契约套件的形状 + 变异表的自洽性** —— 2026-12-04）

- ⚠️ **T53.9「维护租约可过期」需要「能推时钟」** —— 而 `time.Sleep` 是本仓明令禁止的（flaky 的根源）。
  ⇒ 契约套件的 `open` 因此**不能**是 token 那个 `open func(t *testing.T) Store` 的形状，
  改成 **`open func(t *testing.T) (pool.Store, func(time.Duration))`**（第二个返回值 = 往前推时钟）。
- ⚠️ **连带义务**：**Postgres 实现必须也支持注入时钟**（照抄 SQLite 的 `WithClock`）⇒ 已写进 §3.5 的**第 13 条**。
  ⚠️ 这**不是额外负担**：SQLite 的「现在」来自 **Go 的时钟**（不是数据库时间）⇒
  Postgres 若用数据库的 `now()`，两套实现的时间口径就会漂移 ⇒ **D4 本来就要求它用 Go 的时钟**。
- ⚠️ **P53-M2 的措辞改了**：原写法「`claimMaintenance` 里去掉「租约空着或已过期」那段守卫」是**假阴性** ——
  那段守卫在**两处**：候选查询（`maintenanceCandidateIDs`）与认领 UPDATE（`claimMaintenance`）。
  ⚠️ **只去掉一处 ⇒ 另一处照样挡住 ⇒ 用例不会红** ⇒ 那不是「自证」，是「假阴性」。
  ⇒ 改成「**两处一起去掉**」。
- ⚠️ **P53-M5 的措辞也校准了**：「`ClaimForMaintenance` 里不设租约（只 SELECT 不 UPDATE）」
  ⇒ 落成具体动作 = **在 `claimForMaintenance` 里跳过那条认领 UPDATE** ⇒ 租约列永远是 NULL
  ⇒ T53.6（归还时令牌对不上 ⇒ `ErrLeaseLost`）与 T53.7（互斥）变红。
  ⚠️ **不许**用「把 UPDATE 的列改少」那种写法 —— 那会让参数个数对不上 ⇒ 变成**运行时 SQL 错误**而不是断言失败。

### 第五轮（**Task 1 交回后的订正** —— 2026-12-04）

⚠️ **本轮的订正全部来自「派发之后」才暴露的东西** —— 派发前的四轮核对**没能**发现它们。

- ⚠️ **简报里 P53-M5 那条变异**写成 `ok, err := true, error(nil)`
  ⇒ 会让 `token` 变成**未使用的局部变量** ⇒ **编译失败**
  ⇒ 按简报自己的判据（「编译失败或 panic 算假红」）⇒ **那条变异交不出证据**。
  ⇒ 实现者补了 `_ = token`（**变异语义不变**：仍跳过那条 UPDATE）⇒ 证据成立。
  ⇒ **已把 §六 的 P53-M5 改成能编译的那版**。
  ⇒ ⚠️ **新规矩**：**变异本身也必须编译得过** —— 改写时别把变量变成「未使用」。
- ⚠️ **D8 那句「SQLite 侧离线可跑（真并发、真事务）」不准确** ——
  `internal/pool/sqlite/sqlite.go` 的 **`db.SetMaxOpenConns(1)`** ⇒ **两个事务在库层面是串行的**
  ⇒ SQLite 上证明的是「**UPDATE 的 WHERE 守卫互斥**」，**不是真并发下的原子性**
  ⇒ **真并发那一条只能靠 Postgres**（Task 3 ⇒ 需要一台有 Postgres 的机器）⇒ **D8 已改**。
- ⚠️ **T53.5 / T53.6 的断言改成了相对量**（实现者改的，比原写法更正确）：
  - T53.6：「到期时刻 == 库里的现在 + 1min」⇒「**推 2 分钟 ⇒ 到期时刻也推 2 分钟**」；
  - T53.5：「未来时刻」⇒ **`lease.ExpiresAt.Add(1m)`**。
  ⇒ 理由：**套件拿不到实现的时钟** ⇒ 写死绝对时刻会让**同一套件在 Postgres 侧（真时钟）直接失效**
  ⇒ 与 §3.9 的 `open` 返回 `(store, advance)` 是一套的 ⇒ **用例表已改**。
  ⇒ ⚠️ **后面四个 Task 的 brief 都要照这个相对量的写法**。

### 第六轮（**Task 1 评审的四个 Important** —— 2026-12-04）

⚠️ **评审结果**：规格 ❌（T53.6 的断言被降级）、质量「需修改」；0 Critical、4 Important（I-1~I-4）、5 Minor。
⚠️ **协调方用真实代码独立复现了四个 Important**（探针打的是 `internal/pool/sqlite/sqlite.go` 本身，不是正则副本）：

- **I-1（TTL 没被钉住）** —— 把 `ttl` 写死成 `90 * time.Second` 或 `30 * time.Second`，套件**仍然全绿**
  ⇒ 第五轮那条「相对量断言」虽然**跨实现可用**，却**对 TTL 的大小不敏感** ⇒ 等于没测。
  ⇒ **解法**：套件的 `open` 第二个返回值从「只会推时钟的函数」升级成 **`pooltest.Clock{Now, Advance}`**
  ⇒ T53.6 直接断言 **`ExpiresAt == Clock.Now() + TTL`** ⇒ TTL 写错就红。
- **I-2（普通 `SetStatus` 会把维护租约清掉）** —— D6 原方案写「两者不会撞」，**错的**：
  `SetStatus` 的口径是「新状态不是 `in_use` ⇒ 清租约两列」（M82）
  ⇒ worker 落状态（`need_refresh → fresh`）⇒ **维护租约当场消失** ⇒ 另一个节点能抢同一个号
  ⇒ **正是本卡要防的那个窗口**。
  ⇒ **解法**：新增第三个原语 **`SetStatusGuarded`**（**带 `lease_token = ?` 守卫**、**并消费掉该租约**）
  ⇒ 普通 `SetStatus` 的 M82 语义**一个字都不改** ⇒ **不改表、不加列、不碰既有测试**。
  ⇒ ⚠️ **另两条候选方案被否掉了**：
  - 「改成离开 `in_use` 才清租约」⇒ **推翻 M82 的既定语义** ⇒ 既有测试
    `TestSetStatus_NonInUseWithResidualTokenClearsLease` 明确写着「非 `in_use` 的号不许留残留令牌」；
  - 「另加 `maint_token` / `maint_expires_at` 两列」⇒ **要改表** ⇒ `Open` 是用 `CREATE TABLE IF NOT EXISTS`
    施加 `schema.sql` 的 ⇒ **既有的库文件拿不到新列** ⇒ 要么加迁移（本仓没有迁移工具），
    要么**直接把用户的库搞坏** ⇒ 否。
  ⇒ **`SetStatusGuarded` 也不是凭空发明的** —— §3.3 的 worker 改造本来就说「判死路径必须核对维护租约」，
    而 `pool.Store` 接口里**根本没有**带守卫的落状态原语 ⇒ **接口缺一个 D6 早就要求的东西**。
- **I-3（维护认领可以领 `fresh` 的号）** —— 接口允许 `statuses` 里带 `fresh`
  ⇒ 维护认领一个 `fresh` 的号 ⇒ **请求路径把它抢走并覆盖维护租约**（探针实测：请求路径确实领走了）。
  ⇒ **解法**：**实现层**加 `withoutFresh` 过滤 —— **调用方传了也没用** ⇒ 由代码保证，不由注释保证。
- **I-4（`ReleaseMaintenance` 的注释「超期即拒」是空头承诺）** —— 实现其实**只核对令牌、不核对过期**
  ⇒ 「已过期但还没被接管」的租约**仍然可以归还**。
  ⇒ **解法**：**把注释改成实现真正的口径**（不核对过期）+ 加一条契约用例把边界钉住（T53.13）。
  ⇒ **不改实现** —— 因为「不核对过期」正是我们要的（ABA 防护只靠令牌就够了）。

⚠️ **连带改动**（都写进 §三 / §五 / §六 / §八 了）：

- §3.1 加第三个方法 `SetStatusGuarded`；§3.2 加它的 SQLite 实现 + `withoutFresh`；
- §3.9 套件的 `open` 形状改成 **`func(t *testing.T) (pool.Store, Clock)`**；
- §五 新增 **T53.10（事务内可调用）/ T53.11（维护不碰 fresh）/ T53.12（落状态带租约守卫）/ T53.13（归还不核对过期）**，
  ⚠️ 后面原有的 T53.10~T53.17 顺延成 **T53.14~T53.21**（引用处一并改了）；
- §六 新增 **P53-M11 / P53-M12 / P53-M13** 三条变异。

### 第七轮（**Task 2 派发前的方案订正** —— 2026-12-04）

⚠️ **本轮订正的起因** —— Task 1 交回后的**范围复评**留了六个 finding（N-1~N-6），
其中 **N-2 / N-3 / N-6** 直接关系到 Task 2 的方案 ⇒ 协调方先读**已提交的代码**
（`internal/pool/{refresh,expiry,quota}.go`、`internal/pool/store.go`、
`internal/pool/sqlite/sqlite.go`、`internal/pool/state.go`），
再核对了**上游调用链**（`internal/pool/authrefresh/authrefresh.go` 的 `_ = ctx`
与 `internal/httpclient/bogdanfinn/tls_client.go:31` 的 `WithTimeoutSeconds(600)`），
⇒ 得出三个结论 ⇒ **先订正方案，再写简报**。

- ⚠️ **结论一：「三个 worker 同样的形状」是错的** ⇒ 三个 worker **分头处理**（§3.3 已重写）：

  | worker | 候选集 | 认领方式 | 落状态 |
  |---|---|---|---|
  | `RefreshWorker` | 状态 = `need_refresh` | `ClaimForMaintenance`（按状态） | `SetStatusGuarded` |
  | `ExpiryScanner` | 自带到期时间**且已到期** | **`ClaimForMaintenanceIDs`（按 id，新原语）** | `SetStatusGuarded` |
  | `QuotaChecker` | **所有**账号（含 fresh） | **不认领，维持现状** | 现有 `SetStatus` |

- ⚠️ **结论二：到期扫描器「按状态认领」会饿死** ——
  `ListExpired` 的候选是「状态对得上**且**到期了」，而按状态认领只看「状态对得上」
  ⇒ 会领到**同状态但还没到期**的号 ⇒ 候选按 id 升序取前 N 个
  ⇒ **没到期的那批号一直占着名额** ⇒ **真到期的号永远轮不到** ⇒ 到期的号一直下架。
  ⇒ **必须新增第四个原语 `ClaimForMaintenanceIDs`**（§3.1 / §3.2 已补）。

- ⚠️ **结论三：额度巡检维持现状**（N-2）——
  ① 维护认领**永远不碰 `fresh`**（`withoutFresh`）⇒ 额度巡检要处理的绝大多数号**正是 fresh**
  ⇒ 改成「先认领后动手」⇒ **它一个号都认领不到 ⇒ 巡检瘫痪**；
  ② 它的动作幂等（多查一次只是多一次上游请求，不改状态机）；
  ③ 事务内重读守卫挡住了绝大多数窗口（号被领走 ⇒ 状态变 `in_use` ⇒ 写不下去）；
  ④ **残余窗口只在 Postgres 存在**（SQLite 的连接池上限 1 ⇒ 事务串行），
  后果是**在途请求的用量归属丢失**（`ReleaseLease` 拿到 `ErrLeaseLost`），
  **但不会重复借出、也不会把号弄丢** ⇒ **明确记为已知取舍**，本卡**不加**新的 CAS 原语。

- ⚠️ **TTL 的取法（新增）**：
  - `RefreshMaintenanceTTL = 1200 秒` = 上游 HTTP 超时（**600 秒**）× 2
    ⇒ 而 `internal/auth.Refresh` **不接 ctx** ⇒ 调用方**无法取消**它
    ⇒ 租约必须比最坏调用长 ⇒ **宁可慢，不可判死**（租约一过期，第二个 worker 就能认领同一个号
    ⇒ 同时续期 ⇒ 后到的那个必然 `invalid_grant` ⇒ **把好号判死** ⇒ 不可逆）；
    ⚠️ **代价**：worker 崩了 ⇒ 该号在 `need_refresh` 里**最多滞留 20 分钟** ⇒ **故意的取舍**。
  - `ExpiryMaintenanceTTL = 120 秒` = 扫描周期（**60 秒**）× 2
    ⇒ 到期扫描**只做本地读写**，没有上游调用 ⇒ 可以短
    ⇒ 但**不许比扫描周期短**（认领到落状态之间至少跨过一次周期 ⇒ TTL < 周期 ⇒ 租约在手里就过期了 ⇒ 守卫失效）。

- ⚠️ **「恰好一次收尾」（N-6）** —— 一次认领 ⇒ **恰好一次**收尾：
  `SetStatusGuarded` **消费**租约 ⇒ 成功之后**不许**再 `ReleaseMaintenance`；
  跳过 / 系统级失败 ⇒ `ReleaseMaintenance` 归还；
  `SetStatusGuarded` 返回 `ErrLeaseLost` ⇒ 租约**已经不是我们的了** ⇒ **什么都不做**。
  ⇒ **不许**两条都做（第二条会拿到 `ErrLeaseLost`），**不许**两条都不做（租约要挂到 TTL 才释放）。

- ⚠️ **`ErrLeaseLost` 不算失败** ⇒ 归入 `Skipped`
  （租约被别人接管是**正常的并发现象**，不是系统故障 ⇒ 不该污染失败计数与失败明细）。

- ⚠️ **用例编号的对照**（§五 已按实现重排）——
  **已交付**（Task 1，契约套件里真实存在的）：**T53.1~T53.14**
  （T53.14 = 「落状态不核对过期」，**不是**第六轮说的「令牌库」）；
  **Task 2 本轮新增**：**T53.15**（契约 · 按 id 认领）/ **T53.16**（worker · 续期先认领后动手）/
  **T53.17**（worker · 判死要核对租约）/ **T53.18**（worker · 到期扫描按 id 认领）/
  **T53.19**（worker · 到期回池用带守卫落状态）；
  **Task 4**：T53.20（令牌库）/ T53.21（用量库）；**Task 5**：T53.22~T53.25。
  ⇒ 第六轮那句「T53.10~T53.17 顺延成 T53.14~T53.21」**作废** ⇒ 以本轮的对照表为准。

- ⚠️ **变异表**：新增 **P53-M14 ~ P53-M18**；
  **P53-M6 / P53-M7 两个编号作废**（含义并入 P53-M15 / P53-M16）⇒ 引用处一并改了。

- ⚠️ **已知取舍（不改，记着）** —— `ListByStatus` / `ClaimForMaintenance` 的候选**按 id 升序**：
  一个**反复续期失败**（网络错 ⇒ 状态不变 ⇒ 下一轮还是它）的低 id 号会**一直占着名额**
  ⇒ 高 id 的号**永远轮不到** ⇒ **饥饿**。
  ⚠️ 这是**既有行为**（今天 `ListByStatus` 就是按 id 升序）⇒ **Task 2 不改**
  ⇒ 记在这里，**将来另开卡**（改排序会改变既有行为 ⇒ 要单独拍板）。

### 第八轮（2026-12-04 · Task 2 的**任务评审**回来 ⇒ 修方案 + 开修复轮 1/5）

**触发**：Task 2 的实现（`aac7f2f`）与报告（`a437987`）已交回 ⇒ 协调方独立验收通过 ⇒ 派**任务评审**
（评审包 `review-dbd2f49..aac7f2f.diff`）⇒ 评审结论：**任务质量 = 需要修改**，**0 Critical / 3 Important / 5 Minor**。

**协调方自己复做的验收**（不信报告，信命令）：
`go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**；
契约套件 **T53.1~T53.15 十五条逐条 PASS**；新用例 T53.16~T53.19 四条 PASS；
**五条变异 P53-M14~P53-M18 全部由协调方在仓库外的干净拷贝上独立复做**
（锚点命中数 = 1、编译通过、红在指定用例、还原后 sha1 一致、临时目录已删）
⇒ **变异证据成立**。

**三条 Important 的裁决**（**没有一条是「方案要求的」** ⇒ 全部进修复循环，**不必问人**）：

| # | 评审说的 | 协调方裁决 |
|---|---|---|
| **I-1** | `ctx` 取消时 `Sweep` 直接 `return`，**本批已认领但未处理的 claim 既不归还也不消费** ⇒ 租约挂到 TTL（续期 20 分钟 / 到期 2 分钟） | **成立**。简报 §4.0 明文「**不许两条都不做**」⇒ 实现的偏差，不是方案的要求 ⇒ **进修复轮** |
| **I-2** | `RefreshOne` 的认领面过宽（守卫只挡 `fresh`）⇒ `in_use` 且租约已过期的号会被认领 ⇒ 归还时 `ReleaseMaintenance`（不看 status）把租约两列清空 ⇒ 号停在 `in_use` + `lease_expires_at IS NULL` ⇒ `ReclaimExpiredLeases`（要求 `IS NOT NULL`）**永远收不回来** ⇒ **号永久退出池子** | **成立，且比评审说的更值得修**：今天 `RefreshOne` 无生产调用点（只有定义），但**Task 5 一接线就爆**。⚠️ **根因在方案自己的参考实现里**（§3.2 的 `claimMaintenanceByID` 只挡 `fresh`）⇒ 走「**先订正方案，再修代码**」的老规矩 ⇒ **第八轮已订正 §3.1 / §3.2**（见下） |
| **I-3** | `releaseClaim` 把**所有**归还错误吞掉（含写库失败）⇒ 报告里看不到任何痕迹（`Failed=0`）⇒ 运维看不出「号为什么没被续」 | **成立**。简报只授权忽略 `ErrLeaseLost` ⇒ 吞掉写库失败是**偏差** ⇒ **进修复轮** |

**⇒ 第八轮的方案订正（两处，都在「参考实现」里）**：

1. **§3.1 的 `ClaimForMaintenanceIDs` 接口注释** ——
   原话「**守卫与 `ClaimForMaintenance` 同一套**」是**不准确**的
   （只有「租约空着或已过期」那一半相同；状态那半是 `status IN (给定集合)` vs 「不是 fresh」）
   ⇒ 改成**逐条写清**：状态那半是「**永不碰 fresh、永不碰 in_use**」。
2. **§3.2 的 `claimMaintenanceByID` 参考实现** ——
   守卫从 `status <> 'fresh'` 改成 **`status NOT IN ('fresh','in_use')`**（参数多一个），
   并把「为什么必须挡 `in_use`」的完整链条写进注释
   （租约已过期但未回收的 in_use 号 ⇒ 覆盖 lease_token ⇒ 归还清空租约两列 ⇒ 回收路径永远收不回来 ⇒ **号永久退出池子**）。

⇒ ⚠️ **Task 3（Postgres）必须照抄订正后的这一段** —— 否则两套实现的语义会漂
⇒ **Task 3 的 brief 必须把 §3.1/§3.2 订正后的原文逐字贴进去**（协调方写 brief 时办）。

**评审的 ⚠️ 项与 Minor 的处置**：

- ⚠️ **Task 3 的 Postgres 实现要照抄接口注释** —— 已由上面的方案订正解决（**Task 3 brief 必须贴逐字原文**）。
- ⚠️ **`cmd/gateway/worker.go:280`、`:309` 的日志文案还写「候选 %d」** —— `Candidates` 现在是**认领数**
  ⇒ **本卡不许改 `cmd/**`** ⇒ **记进 Task 5 的义务**（Task 5 是接线卡，本来就要动 `cmd/gateway`）。
- Minor 1（TTL 只覆盖**单次调用**，批量 20 个 × 600 秒 ≫ 1200 秒 ⇒ 后面的号会漏保护）⇒ **顺带把注释补上**（不改行为）。
- Minor 2（`cmd/gateway` 文案）⇒ 同上，归 Task 5。
- Minor 3（**没有用例覆盖「归还」这条分支**，也没有覆盖 `ctx` 取消路径）⇒ **进修复轮**
  （I-1 / I-3 的修复本来就要新用例，顺带钉住）。
- Minor 4（报告里 `go test ./...` 只给了散文、没给真实输出行；提交清单没写自己的提交号）⇒ **进修复轮**
  （新报告必须给**真实输出行** + 自己的提交号）。
- Minor 5（`leaseIDs` 与 `claimIDs` 跨包重复）⇒ **不改**，记档（跨包无法复用）。

**⇒ 本轮（Task 2 修复轮 1/5）要做的事**：
① I-1：`ctx` 取消时**归还本批未处理的 claim**（⚠️ 归还要用**不被取消的 ctx**，否则归还本身必失败）；
② I-2：`RefreshOne` 只在**当前状态就是 `need_refresh`** 时才认领（这正是简报 §4.1 写的
「点名续期一个不是 need_refresh 的号 ⇒ 认领不到 ⇒ 什么都不做」）**+** 按第八轮订正后的守卫挡 `in_use`；
③ I-3：`releaseClaim` **不再吞掉非 `ErrLeaseLost` 的错误** ⇒ 计入 `Failed` + 进失败明细；
④ 新用例（每条修复都要有用例钉住）+ 新变异（每条修复都要交出变异证据）。

⚠️ **编号**：**T53.20~T53.25 仍归 Task 4 / Task 5**（令牌库 / 用量库 / 接线 / 端到端）⇒
修复轮 1/5 的四条新用例**从 T53.26 起编**（T53.26 / T53.27 / T53.28 / T53.29），
变异同理从 **P53-M19 起编**（P53-M19~P53-M22）⇒ **不与后面几个 Task 的编号撞车**。

### 第九轮（Task 2 修复轮 2/5 的开卡依据 —— 2026-12-04）

- **scoped 复评的结论**：修复轮 1/5 的 **I-1 / I-2 / I-3 全部 ADDRESSED**，**无新的 Critical/Important** ⇒
  修复轮 1/5 的三条 finding **不必再动**。
- ⚠️ **但复评指出一条残留缺口（协调方判定为「修复轮 1/5 没做全」，不是可选的 Minor）**：
  **单条归还路径仍用「可被取消的 ctx」** ——
  `internal/pool/refresh.go:331,347,370,472,480,523,529` 与 `internal/pool/expiry.go:235,243`
  调 `releaseClaim(ctx, claim)` 时传的是**可被取消的** ctx。
  - **判据**：修复轮 1/5 的简报 §2.3 明文写的是「⚠️ **归还要用「不被取消的 ctx」**」
    ⇒ **批量路径（`releaseClaims`）照做了，单条路径没照做** ⇒ 属**未做完**，不是「可以留」。
  - **后果**：网关优雅停机用 ctx 取消 worker ⇒ 若取消恰好落在「**某个号正在处理**」的那一刻
    ⇒ 那个号的归还被 `database/sql` 的 ctx 检查拒掉 ⇒ **租约挂到 TTL**（续期 20 分钟 / 到期 2 分钟）
    ⇒ **20 分钟里这个号续不了期、也回不了池** ⇒ 「一次认领 ⇒ 恰好一次收尾」这条硬规则在这一条上不成立。
- **本轮要做的事（F-4）**：
  ① **所有**单条归还都用**不被取消的 ctx**（推荐在 `releaseClaim` **内部**统一套一层 `context.WithoutCancel(ctx)`
     ⇒ 一次改动覆盖全部调用点，不会漏改；`releaseClaims` 批量路径**不许动**）；
  ② 新用例 **T53.30**（取消点落在「**某个号正在处理**」的窗口 ⇒ 那个号的租约仍被归还 ⇒ 立刻能再认领）；
  ③ 新变异 **P53-M23**（去掉那层 `WithoutCancel` ⇒ T53.30 必须变红）。
- ⚠️ **复评的另外两条 Minor 本轮不做**（记档，合入前统一处置）：
  「`releaseClaims` 与 `releaseClaim` 的判定逻辑重复两份」·「错误文案构造方式不一致（`fmt.Errorf("%s", …)` vs `errors.New(…)`）」。
- ⚠️ **复评的范围外观察**：`cmd/gateway` 文案 ⇒ **Task 5**；TTL 只覆盖单次调用的注释 ⇒ **Task 5**；
  `store.go` 里 `ClaimForMaintenanceIDs` 注释末行漏了 `in_use` ⇒ **下一轮统一措辞**（本轮不动）。
- ⚠️ **编号**：T53.30 从 **T53.30** 起编、变异从 **P53-M23** 起编 ⇒ **仍不与 Task 4 / Task 5 的编号撞车**。

### 第十轮（Task 3 的评审结论与修复轮 1/5 的开卡依据 —— 2026-12-04）

- **Task 3（`internal/pool/postgres`）已交回**（`799d1b0` / `2d6edac`）⇒ 协调方独立验收通过（全仓 build/vet/test 全绿；
  Postgres 的 `TestStoreSuite` 如预期 **SKIP**；守卫与订正后的 SQLite 版逐字一致；协调方自己复做 P53-M24 变红在指定用例）。
- **任务评审（`review6`，用 opus —— 这份 diff 有 1386 行且从未在实机跑过）结论**：
  **规格 ❌ · 质量 需要修改** ⇒ **1 个 Critical + 4 个 Important + 8 个 Minor**。
- ⚠️ **Critical（C-1）**：`claimMaintenance` 的 IN 列表用 `placeholders(len(statuses))` ⇒ **编号从 `$1` 起编**
  ⇒ **状态值根本没被引用**（`$1` 被复用成租约令牌）。
  - **N=1（生产与契约套件的常态）** ⇒ `status IN ($1)` 拿令牌去比 ⇒ **静默认领 0 条**
    ⇒ `internal/pool/refresh.go:201` 的续期认领**每轮返回 `Candidates=0` 且 `err==nil`**
    ⇒ **一个号都不会被续期，而报告说「成功」**；
  - **N≥2** ⇒ `$2`（int64）被绑到被推成 `text` 的参数上 ⇒ pgx **无编码计划** ⇒ **直接报错**。
  - ⇒ **根因不是「没实机」**，而是「**没有离线的机制能抓住编号错位**」。
- ⚠️ **本轮（修复轮 1/5）要做的事**：
  ① **F-1**：`placeholders` 加「起始编号」（`placeholdersFrom(start, n)`）⇒ IN 列表从 `$5` 起编；
  ② **F-2**：补一条**离线**的**占位符编号审计**用例 **T53.31**（假 querier 抓真实 SQL ⇒ 编号集合 == `{1..len(args)}` 且**无 `$n` 复用**）
     ⇒ **它是 C-1 的牙**（**不需要 Postgres 就能抓住**）；
  ③ **F-3**：`scrubDSN` 补 **keyword/value 形态**与 **percent 编码**口令 + **短口令最小长度门槛**（用例 **T53.32**）；
  ④ **F-4**：`mapWriteError` 补 `pe.Detail`（`Key (email)=…`）兜底 + 约束名改**全等/前缀**匹配（用例 **T53.33**）；
  ⑤ **F-5**：4 处注释的**技术依据是错的**（pgx v5.13 的 `Conn.exec` 在 **0 参数时走简单协议** ⇒ 多命令 DDL 本来就能跑）⇒ 改对理由（**拆句保留**）。
- ⚠️ **编号**：T53.31 / T53.32 / T53.33、变异 **P53-M25 / P53-M26 / P53-M27**（**P53-M24** 沿用上一轮的编号）。
- ⚠️ **本轮不做（记账本）**：**I-4**（PG collation 与 SQLite BINARY 比较语义不同）· Minor 2 / 3 / 4 / 5 / 7。
### 第十一轮（Task 3 复评通过后的方案订正 —— 2026-12-04）

- **Task 3 的修复轮 1/5 已通过 scoped 复评**（`review7`）⇒ **F-1~F-5 逐条收口、无新的 Critical/Important**
  ⇒ **Critical C-1（占位符编号错位）已真收口**（复评用假 querier 抓到的真实 SQL：`status IN ($5)` / `status IN ($5, $6, $7)`，参数一一对应）。
- ⚠️ **Task 4 的方案订正（**先订正方案，再派发**）**：
  - **新增 §3.6a**：`internal/pgdsn` —— **共享的 DSN 脱敏小包**（`Scrub` + `Passwords`）。
    ⚠️ **为什么**：本卡有**三个** Postgres 实现（pool / token / usage）⇒ 三处都要脱敏 DSN
    ⇒ **不许抄三份**（安全相关的代码抄三份 ⇒ 改一处忘两处）。
    ⚠️ **必须覆盖四种 DSN 形态**：URL · **keyword/value** · **percent 编码** · **URI query**
    ⇒ 前两种与 percent 编码是 Task 3 评审实测出来的缺口（第四种是复评补的）。
    ⚠️ **口令解码用 `url.PathUnescape`**（`QueryUnescape` 把 `+` 当空格 ⇒ 会误抹不相关文本里的 `a b`）。
  - **Task 4 的 Files / Steps 相应扩写**（加 §3.6a 的小包 + 把 `internal/pool/postgres/postgres.go` 改成调用它）。
- ⚠️ **Task 3 复评的 5 条 Minor**：**两条「说错的注释」**（PG 允许复用 `$1`；`mapWriteError` 那句前后说反了）
  ⇒ **折进 Task 4**（只改注释，不改行为）；**另三条**（常见词口令误伤 · URI query 形态 · `+` 当空格）
  ⇒ 其中后两条由**新的共享小包**顺带收口，第一条（常见词误伤）⇒ **记账本，不阻塞**。
- ⚠️ **编号**：新增用例 **T53.34**（`internal/pgdsn` 的四种 DSN 形态）· 变异 **P53-M28 / P53-M29**。
