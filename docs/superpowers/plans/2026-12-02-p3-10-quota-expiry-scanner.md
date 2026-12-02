# P3-10 额度用尽标记与恢复时间 —— 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让「额度用完的账号」有两条闭环：① **额度事实 ⇒ 下架**（标记 + 记录恢复时间）；② **恢复时间到了 ⇒ 自动回池**（到期扫描器），并把「到期回池不许清 403 计数」钉住。

**Architecture:** 状态机的迁移规则 **P3-3 已经做完了**（`internal/pool/state.go`：`TriggerQuotaExhausted ⇒ quota_exhausted`，`Until = ResetAt`，`ResetAt` 零值 ⇒ `now + DefaultQuotaCooldown`（6 小时）；`TriggerTimeElapsed` 到期回 `fresh`）。上游错误的 `ResetAt` 透传 **P3-8 也做完了**（`internal/pool/errmap`）。额度巡检 **P3-6 也做完了**（`internal/pool/quota.go` 的 `QuotaChecker` 写 `image_remaining` / `image_reset_at`）。**本卡只补两截**：① **额度事实 ⇒ 下架**（巡检查到 `remaining == 0` 时把号标成 `quota_exhausted` —— 这是 P3-6 卡片明确留给本卡的）；② **到期扫描器**（把到期的账号放回池子 —— 今天的仓库里**根本没有这条回路**，被下架的号永远不会自己回来）。

**Tech Stack:** Go 1.25、`modernc.org/sqlite`（纯 Go 驱动）、`net/http/httptest`（本卡用不到，纯离线）。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF。**验格式要看索引**：`git show :<file> | gofmt -d`（空 = 干净）。不要对全仓库跑 `gofmt -w`。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。Go 注释里的中文句子：**句号用全角 `。`**，而**逗号、冒号、分号、括号一律用半角** `,` `:` `;` `(` `)` —— 这是**仓库既有风格**（`internal/pool` 现有文件清一色如此，账本 **M299**；⚠️ **只有句号是全角**）。
- **错误信息里不回显凭据。** token / cookie / 邮箱一律不进错误文本（账号 **id** 可以）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。**
- **协调方提交必须用显式路径**（`git commit -- <路径>`），**绝不 `git add -A`**。
- **`internal/pool` 不得 import `internal/imgapi`**（规格 §12.3）；本卡同样不许破这条边界。
- **测试不要 `time.Sleep`**：需要「等一会儿」的地方一律注入时钟或注入 sleep 函数。

---

## 一、现状（**代码事实**，不是推测）

| 事实 | 位置 |
|---|---|
| `TriggerQuotaExhausted ⇒ quota_exhausted`；`Until = ResetAt`，**零值 ⇒ `now + DefaultQuotaCooldown`（6 小时）** | `internal/pool/state.go:228-235`、`:86` |
| `stepTimeElapsed`：`quota_exhausted` 且 `StatusUntil` 不晚于 `now` ⇒ **`fresh`**（Reason `quota_ready`）；`cooldown` ⇒ `fresh`；`suspect` ⇒ `fresh` | `internal/pool/state.go:249-268` |
| `suspect` 到期回 `fresh` 时 **`forbidden_count` 保留**（状态机不写库，计数归 `IncrementForbidden`） | `internal/pool/state.go:265-266` |
| `Scheduler.Release` 在**一个事务**里做「重读账号 ⇒ `Step` ⇒ `ReleaseLease` ⇒ `SetStatus` ⇒ `IncrementForbidden`」 | `internal/pool/lease.go:216-263` |
| `SetStatus` **不碰** `forbidden_count` / `used_count` ⇒ 状态变化不会清计数 | `internal/pool/sqlite/sqlite.go:709-727` |
| `sqlite.toDBTime` 把时刻**截断到秒，方向是向过去** ⇒ 落库的 `status_until` 比真实时刻**早**至多 1 秒 | `internal/pool/sqlite/sqlite.go:128-133` |
| ⚠️ **`in_use` 的 `status_until` 是「租约到期时间」**，不是「状态解除时间」 | `internal/pool/sqlite/sqlite.go:524-528`（`claimAccount` 写 `status_until = expires`） |
| `ListCandidates` 的 SQL 是 `WHERE status = 'fresh'` ⇒ 非 `fresh` 的号**结构上**取不到 | `internal/pool/sqlite/sqlite.go:431` |
| `errmap.From(imgapi.Error{Kind: ErrQuotaExhausted, ResetAt})` **把 `ResetAt` 带进 `pool.Failure`**；`Failure.Classify()` ⇒ `TriggerQuotaExhausted` + `Params.ResetAt` | `internal/pool/errmap/errmap.go`、`internal/pool/errors.go` |
| 上游错误解析（`reset_after` 的三级来源）**已在 `internal/imgapi` 完成**（判定顺序：额度在前、策略在后） | `internal/imgapi/errors.go`（P3-8） |
| `QuotaChecker`（P3-6）把额度写进 `image_remaining` / `image_reset_at` / `quota_checked_at`，**不改状态** | `internal/pool/quota.go:153`、`:197` |
| ⚠️ `sqlite.UpdateAccount` **也写** `image_remaining` / `image_reset_at` / `quota_checked_at` ⇒ 「读-改-写」会把额度盖回旧值 | `internal/pool/sqlite/sqlite.go:364-378` |
| `pool.Store` 只有一个实现（sqlite）；测试 fake 全部**内嵌** `pool.Store` ⇒ 接口加方法安全 | `internal/pool/sqlite/sqlite.go`、各 `_test.go` |
| 现有索引只有 `idx_accounts_status(status)` 与 `idx_accounts_status_used(status, used_count, id)` ⇒ **没有** `(status, status_until)` | `internal/pool/sqlite/schema_index.sql` |

**缺口（就是本卡要做的）：**

1. ⚠️ **没有到期扫描器** —— `quota_exhausted` / `cooldown` / `suspect` 的号**永远不会自动回池**。今天唯一的回池路径是 `Scheduler.Release`（请求结束时顺手改状态）⇒ **被下架后没有任何请求再碰到的号就永远死着**，池子会慢慢空掉。
2. ⚠️ **额度事实不会变成状态** —— 巡检查到 `remaining == 0` 只写字段，号还是 `fresh` ⇒ 照旧被取号 ⇒ 照旧撞 429（P3-6 卡片原文：「**P3-10**：把额度事实**变成状态** —— 额度为 0 ⇒ 标 `quota_exhausted` + `status_until = reset_at`，到期自动回池」）。
3. ⚠️ **「到期回池」这条路径上没人钉住 `forbidden_count`** —— P3-9 的端到端测试是**测试里手工调状态机**模拟到期（`Step(TriggerTimeElapsed)` + `SetStatus` 写回库）⇒ **绕开了扫描器的落库路径**（账本 **M312**，本卡必须补一条**走扫描器**的测试）。
4. ⚠️ **`UpdateAccount` 会盖回额度**（账本 **M201 / M217**）—— 卡片的「坑」要求本卡**定这条口径**。

---

## 二、决策

| 编号 | 决策 | 理由 |
|---|---|---|
| **L1** | **不改状态机的迁移规则**：`internal/pool/state.go` 一个字不改。 | P3-3 已拍板。本卡只补「谁来触发」与「谁来落库」。 |
| **L2** | 新增 `internal/pool/expiry.go`（到期扫描器），形态**照 `internal/pool/quota.go`（P3-6 的巡检器）**：构造器 + 可调项 + `Sweep` + `Run` + 报告结构。 | 同一种「后台巡检器」有两种形态会漂 —— 报告结构、失败处理、时钟注入方式都照抄一份。 |
| **L3** | ⚠️ **到期判断只看 `status_until`** —— **绝不看 `image_reset_at`。** | `status_until` 是**状态自带的解除时间**；`image_reset_at` 是**额度巡检写的事实字段**。两套时间线不许串（规格 §4.1）。⇒ 后果：额度事实**只**通过「把号标成 `quota_exhausted`」来影响回池，不直接参与到期判断（测试 T3.10 钉住）。 |
| **L4** | ⚠️ **候选集只含三种状态**：`cooldown` / `quota_exhausted` / `suspect`（导出的 `pool.ExpiringStatuses`）。⚠️ **`in_use` 不在其中** —— 它的 `status_until` 是**租约到期时间**，混进来等于把正在干活的号当成到期号。 | 租约过期由 `ReclaimExpiredLeases` 管（另一条线）。 |
| **L5** | ⚠️ **1 秒保守余量**（`pool.ExpiryGrace`）加在**候选筛选**上：`cutoff = now - 1s`。 | `toDBTime` 向过去截断 ⇒ 落库的 `status_until` 比真实重置时刻早至多 1 秒 ⇒ 按 `status_until <= now` 放行就可能**早放**，那个窗口会撞 429（卡片：「宁可晚一点放开额度，也不要早一点」）。⚠️ 余量**只**加在筛选上，**状态机拿到的仍是真实的 `now`** —— 不给状态机喂假时钟。 |
| **L6** | 每个候选的「**读 ⇒ 判 ⇒ 写**」在**一个事务**里，且事务里**重读**账号。 | 候选列表是事务外读的，可能已经过时（别人刚把它改成别的状态）⇒ 必须重读再判。`_txlock=immediate` ⇒ 事务一开始就拿写锁 ⇒ 读-判-写对外原子。 |
| **L7** | 状态机说「还没到期」（`cooldown_not_elapsed` / `quota_not_ready` / `suspect_not_expired`）或迁移不合法（`ErrIllegalTransition`）⇒ **跳过**，**不算失败**。 | 「跳过」是正常结果，不是错误 —— 计入失败会让运维以为出了故障。 |
| **L8** | ⚠️ **一个账号失败不中断整轮** —— 失败进报告，其余账号照常恢复。 | 与 `QuotaChecker.Sweep` 同一口径（P3-6 的注释原文：「一个坏号不该毁掉整轮巡检」）。 |
| **L9** | ⚠️ **恢复路径不许清 `forbidden_count`。** | `SetStatus` 本来就不碰它 ⇒ **构造上满足**；但**必须有测试钉住**（账本 M312 —— P3-9 的测试绕开了这条路径）。 |
| **L10** | **扫描器不自己起 goroutine** —— `Run` 由调用方 `go scanner.Run(ctx)`；每轮结果通过 `report` 回调交出去。 | 与 `QuotaChecker.Run` 同一口径；进程生命周期归 **P4**。 |
| **L11** | ⚠️ **巡检发现 `remaining == 0` ⇒ 只对 `fresh` 的账号下架**（标 `quota_exhausted` + `status_until = ResetAt`，零值 ⇒ 6 小时）。**`in_use` / `cooldown` / `suspect` / 终态的号一律不动。** | ① 状态机的 `TriggerQuotaExhausted` 是**请求结果类**信号，受 **R2** 约束（只有 `fresh` / `in_use` 能吃）—— 对 `cooldown` 的号调它会报**非法迁移**；② 已经在池外的号本来就不会被取号 ⇒ 早标晚标不影响「不被取」；③ 改 `status_until` 会把「冷却时间线」与「额度时间线」串成一条（规格 §4.1 要求**分开**）。⚠️ 残留窗口见 §七 第 4 条。 |
| **L12** | 额度写入与下架在**同一个事务**里。 | 只写额度不写状态，中间崩了 ⇒ 库里「额度 0」但号还是 `fresh` ⇒ 照旧被取 ⇒ 撞 429。 |
| **L13** | ⚠️ **口径拍板：`UpdateAccount` 不再写额度字段**（`image_remaining` / `image_reset_at` / `quota_checked_at`）—— 额度**只归 `SetQuota` 管**。 | 「读-改-写」天然带回**过期快照**：调用方读到账号后，巡检可能刚好把额度写成 0；调用方再 `UpdateAccount` 就把额度**盖回旧值** ⇒ 额度事实丢失 ⇒ 好号被当成额度未知。⚠️ 这正是卡片「坑」里 M201/M217 那条，**本卡在此定口径**（另一条选项是「调用方必须带最新额度字段」—— 那是把正确性外包给每个调用方，迟早有人忘）。 |
| **L14** | 测试包名：Task 1/3 用 **`package pool_test`**（要 import `internal/pool/sqlite` 做真库夹具）；Task 2 用 `package sqlite`（同包的既有测试文件就是这个包名）。 | 同包测试 import sqlite 会成 import cycle（`sqlite` 依赖 `pool`）。 |
| **L15** | 扫描器默认：**周期 1 分钟**（`DefaultExpiryInterval`）、**每轮最多 100 个**（`DefaultExpiryBatch`）。 | 周期 1 分钟对应池子里**最短**的一条时间线（429 冷却 = `DefaultCooldown` = 60 秒）；每轮有界 ⇒ 一轮进内存的候选数与账号总数无关。 |
| **L16** | ⚠️ **扫描器没有 `Sleep` 选项**（巡检器有）。 | 恢复动作**只写本地库，不碰上游** ⇒ 不需要账号间隔。 |

---

## 三、参考实现

> ⚠️ 这几段是**参考实现**，`gofmt` 干净（照抄就能过 `git show :<file> | gofmt -d`）。
> ⚠️ **逐块验过 gofmt**（协调方用 `gofmt -d` 一块一块跑过）。**注释里不要写「缩进续行」** —— Go 1.19+ 的 gofmt 会把缩进的续行重排成代码块（`//` 后面跟 `//\t…`）⇒ 那样就**不是** gofmt 干净的了（账本 **M326**）。
> 但**实现仍要自己写测试** —— 参考实现不是抄写答案之外的唯一来源。
>
> ⚠️ **注释的标点**：**句号用全角 `。`**，**逗号/冒号/分号/括号一律半角**
> `,` `:` `;` `(` `)` —— 这是**仓库既有风格**（`internal/pool` 现有文件清一色如此，账本 **M299**）。
> ⚠️ 这一段参考实现里的注释**已经按这个风格写好**了 ⇒ 逐字抄即可。

### 3.1 `internal/pool/store.go` —— 接口加一个方法 + 一个导出集合

在 `Store` 接口的「---- 状态与计数 ----」一节**之前**加：

```go
	// ListExpired 列出「状态自带到期时间且已经到期」的账号,最多 limit 条。
	//
	// ⚠️ **到期依据是 status_until**(状态自带的解除时间)——
	//    **不是** image_reset_at(那是额度巡检写的事实字段)。两条时间线不许串。
	//
	// ⚠️ **候选集只含 ExpiringStatuses 那三种状态**:
	//    cooldown / quota_exhausted / suspect。
	//    ⚠️ **in_use 的 status_until 是「租约到期时间」,不是「状态解除时间」** ——
	//    把 in_use 也放进候选集 ⇒ 正在干活的号会被误当成到期号。
	//    (租约过期由 ReclaimExpiredLeases 管,不是本方法。)
	//
	// ⚠️ limit <= 0 表示不限;limit > 0 时只取这么多条,
	// 且**上限必须在存储侧生效**(不许把全表读进内存再截)。
	ListExpired(ctx context.Context, cutoff time.Time, limit int) ([]Account, error)
```

在 `internal/pool/store.go` 的状态词表一节加：

```go
// ExpiringStatuses 是「自带到期时间」的状态集合。
//
// ⚠️ 这三种状态的 status_until 是**状态的解除时间**:到了就回 fresh。
//
// ⚠️ **in_use 不在里面** —— in_use 的 status_until 是**租约到期时间**。
// ⚠️ **banned / dead / disabled 也不在里面** —— 它们没有到期时间,只能人工处理。
//
// ⚠️ **单一来源**:存储层的候选查询照着它拼,别在 SQL 里另抄一份状态字面量。
// ⚠️ **不要改这个切片的内容**。
var ExpiringStatuses = []Status{StatusCooldown, StatusQuotaExhausted, StatusSuspect}
```

### 3.2 `internal/pool/sqlite/sqlite.go` —— 存储层实现

```go
// ListExpired 列出「状态自带到期时间且已经到期」的账号。
//
// ⚠️ **候选集只有三种状态**(pool.ExpiringStatuses)——
// ⚠️ **in_use 不在其中**:in_use 的 status_until 是**租约到期时间**,
// 把它算进来 ⇒ 正在干活的号会被当成到期号。
//
// ⚠️ **有界**:limit > 0 时 SQL 里带 LIMIT ⇒ Go 侧只有 limit 行进内存。
//
// ⚠️ **DB 侧要靠索引**:schema_index.sql 里有复合索引 **(status, status_until)** ——
// 没有它,SQLite 要把符合 status 的全部行取出来再过滤 status_until。
//
// ⚠️ **排序按 (status_until, id)**:先到期的先回池,避免有一批号永远排在后面。
func (s *Store) ListExpired(ctx context.Context, cutoff time.Time, limit int) ([]pool.Account, error) {
	statuses := pool.ExpiringStatuses
	holders := make([]string, len(statuses))
	args := make([]any, 0, len(statuses)+2)
	for i, st := range statuses {
		holders[i] = "?"
		args = append(args, string(st))
	}
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE status IN (` +
		strings.Join(holders, ",") + `) AND status_until IS NOT NULL AND status_until <= ?`
	args = append(args, cutoff.Unix())
	query += ` ORDER BY status_until ASC, id ASC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("列到期账号: %w", err)
	}
	defer rows.Close()
	return scanAccountRows(rows, "到期账号")
}
```

`internal/pool/sqlite/schema_index.sql` 追加：

```sql
-- 到期扫描要「按状态筛出带到期时间的行、再看 status_until 到没到」——
-- 没有这个索引,SQLite 要把符合 status 的全部行取出来再过滤 status_until,DB 侧是 O(账号数)。
CREATE INDEX IF NOT EXISTS idx_accounts_status_until ON accounts(status, status_until);
```

### 3.3 `internal/pool/quota.go` —— 额度事实 ⇒ 下架（Task 1）

把 `Refresh` 与 `Sweep` 里的 `c.store.SetQuota(...)` 换成 `c.applyQuota(ctx, acc, q)`，并新增：

```go
// applyQuota 落一次额度查询结果,并在「额度用完」时把账号下架。
//
// ⚠️ **额度写入与下架在同一个事务里** —— 只写额度不写状态,中间崩了 ⇒
// 库里「额度 0」但账号还是 fresh ⇒ 会被取号 ⇒ 撞 429。
//
// ⚠️ **事务里必须重读账号**:事务外读到的状态可能已经过时
// (比如刚被别人领走)⇒ 只有「现在还是 fresh」才下架。
//
// ⚠️ **只对 fresh 的账号下架**(理由见方案 L11)。
func (c *QuotaChecker) applyQuota(ctx context.Context, acc Account, q QuotaInfo) error {
	return c.store.WithTx(ctx, func(tx Store) error {
		cur, err := tx.GetAccount(ctx, acc.ID)
		if err != nil {
			return err
		}
		if err := tx.SetQuota(ctx, acc.ID, q.Remaining, q.ResetAt); err != nil {
			return err
		}
		// ⚠️ **nil = 额度未知**,不是「用完了」⇒ 不许下架。
		if q.Remaining == nil || *q.Remaining > 0 {
			return nil
		}
		if cur.Status != StatusFresh {
			return nil
		}
		tr, err := cur.Step(TriggerQuotaExhausted, Params{Now: c.now(), ResetAt: q.ResetAt})
		if err != nil {
			return err
		}
		return tx.SetStatus(ctx, acc.ID, tr.Next, tr.Until, tr.Reason)
	})
}
```

### 3.4 `internal/pool/expiry.go` —— 到期扫描器（新文件）

```go
package pool

import (
	"context"
	"errors"
	"time"
)

// ExpiryGrace 是到期扫描的保守余量。
//
// ⚠️ 为什么要有这 1 秒:sqlite 的 toDBTime 把时刻**截断到秒**(方向是**向过去**),
// 于是落库的 status_until 比上游给的真实重置时刻**早**至多 1 秒。
// 若按「status_until <= now」放行,就可能在真实重置时刻**之前**把号放回池子
// ⇒ 那个窗口里取号会撞 429(「宁可晚一点放开额度,也不要早一点」)。
//
// ⚠️ 余量加在**候选筛选**上,不是加在状态机上:
// 状态机拿到的仍是**真实的 now** —— 保守量只让「谁进候选」晚一点,
// 不会让状态机用假时钟判断到期。
const ExpiryGrace = time.Second

const (
	// DefaultExpiryInterval 是到期扫描的默认周期。
	//
	// ⚠️ 1 分钟对应池子里**最短**的一条时间线(429 冷却 = DefaultCooldown = 60 秒)。
	DefaultExpiryInterval = time.Minute
	// DefaultExpiryBatch 是每轮最多恢复的账号数。
	//
	// ⚠️ 有界 ⇒ 一轮里进内存的候选数与账号总数无关。
	DefaultExpiryBatch = 100
)

// ExpiryFailure 是一次失败的恢复。
type ExpiryFailure struct {
	// ID 是账号 id(不是邮箱 —— 邮箱是凭据,一律不进报告)。
	ID int64
	// Reason 是失败的短描述。
	//
	// ⚠️ 本扫描器**不做脱敏** —— 原样存 err.Error();
	// 脱敏是**存储层实现方**的责任(见 pool.Store 的注释)。
	Reason string
}

// ExpirySweepReport 是一轮扫描的结果。
type ExpirySweepReport struct {
	// Candidates 是候选到期账号数(存储层返回的条数)。
	Candidates int
	// Recovered 是成功放回池子的账号数。
	Recovered int
	// Skipped 是「状态机说还没到期 / 状态已经变了」的账号数。
	Skipped int
	// Failed 是写库失败的账号数。
	Failed int
	// Failures 是失败的明细。
	Failures []ExpiryFailure
}

// ExpiryScanner 是到期扫描器:把「状态自带的时间」已经到期的账号放回池子。
//
// ⚠️ 它**只做这一件事** —— 「额度用完的号什么时候回来」。
// 额度**怎么查**是 P3-6 的巡检器的事;403 封禁**没有**到期回池这条路
// (那是人工解禁,见 internal/pool/state.go 的 TriggerManualEnable)。
type ExpiryScanner struct {
	store    Store
	now      func() time.Time
	limit    int
	interval time.Duration
}

// ExpiryScannerOptions 是扫描器的可调项;零值即可用。
type ExpiryScannerOptions struct {
	// Now 是时钟;nil = time.Now。
	Now func() time.Time
	// Limit 是一轮里最多恢复多少个账号;<= 0 ⇒ DefaultExpiryBatch(100)。
	Limit int
	// Interval 是 Run 的扫描周期;<= 0 ⇒ DefaultExpiryInterval(1 分钟)。
	Interval time.Duration
}

// NewExpiryScanner 构造扫描器。
func NewExpiryScanner(store Store, opts ExpiryScannerOptions) *ExpiryScanner {
	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultExpiryBatch
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultExpiryInterval
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &ExpiryScanner{store: store, now: now, limit: limit, interval: interval}
}

// Sweep 扫描一轮:把到期的账号放回池子。
//
// ⚠️ **一个账号失败不会中断整轮** —— 一个坏号不该毁掉整轮扫描。
func (s *ExpiryScanner) Sweep(ctx context.Context) (ExpirySweepReport, error) {
	var rep ExpirySweepReport
	if s.store == nil {
		return rep, errors.New("扫描器没有存储层")
	}
	now := s.now()
	// ⚠️ 保守量加在候选筛选上(见 ExpiryGrace 的注释)。
	cutoff := now.Add(-ExpiryGrace)
	accs, err := s.store.ListExpired(ctx, cutoff, s.limit)
	if err != nil {
		return rep, err
	}
	rep.Candidates = len(accs)
	for _, acc := range accs {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		ok, err := s.recover(ctx, acc.ID, now)
		if err != nil {
			rep.Failed++
			rep.Failures = append(rep.Failures, ExpiryFailure{ID: acc.ID, Reason: err.Error()})
			continue
		}
		if ok {
			rep.Recovered++
		} else {
			rep.Skipped++
		}
	}
	return rep, nil
}

// recover 把一个账号按状态机放回池子,返回「是否真的放回了」。
//
// ⚠️ **整个「读-判-写」在一个事务里**:候选列表是事务外读的,可能已经过时
// (别的节点可能刚把它改成了别的状态)⇒ 事务里必须**重读**再判。
//
// ⚠️ 事务里**只准用事务绑定的那份 Store** —— 用外层那份会死等
// (连接池上限 1,唯一那条连接正被这个事务占着)。
func (s *ExpiryScanner) recover(ctx context.Context, id int64, now time.Time) (bool, error) {
	var recovered bool
	err := s.store.WithTx(ctx, func(tx Store) error {
		acc, err := tx.GetAccount(ctx, id)
		if err != nil {
			return err
		}
		tr, err := acc.Step(TriggerTimeElapsed, Params{Now: now})
		if err != nil {
			if errors.Is(err, ErrIllegalTransition) {
				// ⚠️ 状态已经不是「自带到期时间」的那几种了(比如刚被人工禁用)
				//    ⇒ **跳过**,不是失败。
				return nil
			}
			return err
		}
		if tr.Next == acc.Status {
			// ⚠️ 状态机说「还没到期」(cooldown_not_elapsed / quota_not_ready /
			//    suspect_not_expired)⇒ 跳过。
			return nil
		}
		// ⚠️ **SetStatus 不碰 forbidden_count** ⇒ 到期回池不会清 403 次数(方案 L9)。
		//    tr.Until 是零值 ⇒ status_until 落成 NULL ⇒ 号不再带到期时间。
		if err := tx.SetStatus(ctx, id, tr.Next, tr.Until, tr.Reason); err != nil {
			return err
		}
		recovered = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return recovered, nil
}

// Run 周期性地扫描,直到 ctx 结束。
//
// ⚠️ **它自己不起 goroutine** —— 谁需要谁 `go scanner.Run(ctx)`。
// 进程生命周期归 P4。
//
// ⚠️ 每一轮的结果通过 report 回调交出去(report 可以是 nil)。
// 扫描本身的错误**不让循环停下** —— 下一轮再试。
func (s *ExpiryScanner) Run(ctx context.Context, report func(ExpirySweepReport, error)) error {
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		rep, err := s.Sweep(ctx)
		if report != nil {
			report(rep, err)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}
```

---

## 四、端到端链路（本卡要证明的那条）

```
额度用完的三条入口
   │
   ├─ ① 请求正文说「额度用完」
   │     (P3-8 的 errmap:imgapi.ErrQuotaExhausted ⇒ pool.FailureQuotaExhausted,
   │      ResetAt 一路带过来)
   │     ▼
   │   Scheduler.Release ⇒ Account.Step(TriggerQuotaExhausted, Params{ResetAt})
   │     ⇒ quota_exhausted,status_until = ResetAt(零值 ⇒ now + 6 小时)
   │
   ├─ ② 巡检查到 remaining == 0
   │     (P3-6 的 QuotaChecker ⇒ **本卡 Task 1**)
   │     ▼
   │   applyQuota ⇒ 同一事务里写额度 + 下架
   │     ⇒ quota_exhausted,status_until = reset_at(零值 ⇒ now + 6 小时)
   │
   └─ ③ 到期 ⇒ 自动回池(**本卡 Task 3 的扫描器**)
         ▼
   ListExpired(cutoff = now - 1s) ⇒ 候选(只有 cooldown / quota_exhausted / suspect)
         ▼ (每个候选一个事务)
   重读 ⇒ Step(TriggerTimeElapsed, Params{Now: 真实的 now}) ⇒ fresh
         ⇒ SetStatus(id, fresh, 零值, "quota_ready") ⇒ status_until = NULL
         ⚠️ forbidden_count 原样保留(SetStatus 不碰它)
   ▼
   fresh ⇒ ListCandidates 取得到 ⇒ 回到池里
```

⚠️ **两条时间线不串**：`cooldown` 的解除时间与 `quota_exhausted` 的解除时间都存在 `status_until` 里，但它们**分属两个状态**、互不覆盖（卡片的「与冷却分开」）。

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试（追加到 `internal/pool/quota_test.go`，**包名 `pool_test`**）

> ⚠️ 该文件已有 `newQuotaStore` / `insertAccount` 夹具（固定时钟 `quotaBaseTime`）⇒ **直接复用**，不要另造一套。

| 编号 | 测试名 | 断言 |
|---|---|---|
| T1.1 | `TestQuotaCheckerMarksQuotaExhaustedAccount` | 巡检查到 `remaining = 0` 且账号 `fresh` ⇒ 落库 `status = 'quota_exhausted'`、`image_remaining = 0` |
| T1.2 | `TestQuotaCheckerQuotaExhaustedUsesUpstreamResetAt` | ⚠️ **钉住 L11 的时间来源**：`status_until` **等于上游给的 `reset_at`**（不是兜底的 6 小时） |
| T1.3 | `TestQuotaCheckerDoesNotMarkNonFreshAccount` | 账号在 `cooldown` ⇒ 查到 `remaining = 0` ⇒ **状态不变**、`status_until` 不变 —— 钉住「两条时间线不串」 |
| T1.4 | `TestQuotaCheckerQuotaExhaustedWithoutResetAtUsesSixHours` | 上游没给 `reset_at` ⇒ `status_until = now + pool.DefaultQuotaCooldown`（6 小时） |
| T1.5 | `TestQuotaCheckerDoesNotMarkWhenRemainingUnknown` | `remaining = nil`（额度未知）⇒ **不下架**，状态仍是 `fresh` —— 钉住「nil ≠ 0」 |
| T1.6 | `TestQuotaCheckerMarkedAccountIsNotLeased` | 标记后：`ListCandidates` **不含**它、`Scheduler.Acquire` 拿不到它 |

### Task 2 的测试（追加到 `internal/pool/sqlite/sqlite_test.go`，**包名 `sqlite`**）

| 编号 | 测试名 | 断言 |
|---|---|---|
| T2.1 | `TestListExpiredOnlyReturnsExpiringStatuses` | `cooldown` / `quota_exhausted` / `suspect` 且到期 ⇒ 返回；`fresh` / `in_use` / `banned` / `need_refresh` / `dead` / `disabled` ⇒ **不返回**。⚠️ **`in_use` 必须单独钉**：它的 `status_until` 是**租约到期时间**（非空！）⇒ 这一条专门挡「把租约到期当成状态到期」 |
| T2.2 | `TestListExpiredRespectsCutoff` | `cutoff` 之前的到期账号 ⇒ 返回；`cutoff` 之后的 ⇒ **不返回** |
| T2.3 | `TestListExpiredRespectsLimit` | `limit = 2` ⇒ 只返回 2 条；`limit <= 0` ⇒ 不限。⚠️ **上限必须在 SQL 侧生效** —— 用一个**记录 SQL 文本**的 querier 包装器（`sqlite.Store.q` 是包内字段，而 `sqlite_test.go` 是 `package sqlite` ⇒ 可以换掉它）断言查询串里带 `LIMIT ?` 且参数里有 limit ⇒ 钉住「不许把全部候选读进内存再截」 |
| T2.4 | `TestListExpiredOrdersByStatusUntil` | 多个到期账号 ⇒ 按 `status_until` 升序（**先到期先回池**） |
| T2.5 | `TestListExpiredUsesStatusUntilIndex` | `EXPLAIN QUERY PLAN` 里出现 `idx_accounts_status_until`，且**不含**全表 `SCAN accounts` |
| T2.6 | `TestUpdateAccountDoesNotOverwriteQuota` | ⚠️ **钉住 L13**：先 `SetQuota(remaining = 0, reset_at = T)`，再拿一份**过期快照**去 `UpdateAccount` ⇒ 库里 `image_remaining` 仍是 0、`image_reset_at` 仍是 `T`（**额度没被盖回旧值**） |

### Task 3 的测试（新建 `internal/pool/expiry_test.go`，**包名 `pool_test`**）

> ⚠️ 需要真库 ⇒ 包名必须是 `package pool_test`（同包 import sqlite 会成 import cycle）。
> ⚠️ 固定时钟：`sqlite.WithClock` 与 `ExpiryScannerOptions.Now` **必须用同一个基准时刻**（照 `quota_test.go` 的做法）。

| 编号 | 测试名 | 断言 |
|---|---|---|
| T3.1 | `TestExpiryScannerRecoversQuotaExhaustedAccount` | `quota_exhausted` 且到期 ⇒ 恢复成 `fresh` |
| T3.2 | `TestExpiryScannerRecoversCooldownAndSuspect` | ⚠️ **三条时间线一台机器**：`cooldown` / `suspect` / `quota_exhausted` 到期 ⇒ 都被放回 `fresh` |
| T3.3 | `TestExpiryScannerClearsStatusUntil` | 恢复后 `status_until` 是 **NULL**（不再是「带到期时间的 fresh」） |
| T3.4 | ⚠️ `TestExpiryScannerKeepsForbiddenCount` | ⚠️ **账本 M312 的那条**：`forbidden_count` **预置 5** ⇒ `suspect` 到期恢复成 `fresh` 后，`forbidden_count` **仍是 5**（**不许被清零**） |
| T3.5 | ⚠️ `TestExpiryScannerDoesNotReleaseBeforeResetInstant` | ⚠️ **M218 的那条**：上游重置时刻带小数（`100.7s`）⇒ 落库截断成 `100` ⇒ 在 `now = 100.5` 时**不得**放回（真实重置还没到）⇒ `now = 101.0` 时才放回 |
| T3.6 | `TestExpiryScannerRecoversAtMostLimitPerRound` | `Limit = 1` ⇒ 一轮只恢复 1 个（其余留到下一轮） |
| T3.7 | `TestExpiryScannerIsolatesFailures` | 一个账号写库失败（用内嵌 `pool.Store` 的 fake 让某个 id 的读失败）⇒ 其它账号**照常恢复**、失败进 `Failures`、**整轮不中断** |
| T3.8 | `TestExpiryScannerRunSweepsImmediatelyAndStopsOnContext` | `Run` **立刻**扫第一轮（`report` 回调被调用）⇒ `ctx` 取消后 `Run` 返回 `ctx.Err()` |
| T3.9 | ⚠️ `TestExpiryScannerEndToEndQuotaLifecycle` | ⚠️ **全链闭环**：巡检查到 `remaining = 0` ⇒ 下架（`quota_exhausted` + `status_until = reset_at`）⇒ **取不到这个号** ⇒ 推进时钟到 `reset_at` 之后 ⇒ 扫描器放回 `fresh` ⇒ **又能取到** |
| T3.10 | ⚠️ `TestExpiryScannerIgnoresImageResetAt` | ⚠️ **钉住 L3**：账号 `status_until` 在**未来**、但 `image_reset_at` 已过期 ⇒ **不得**放回（额度事实不参与到期判断） |
| T3.11 | `TestExpiryScannerIsIdempotent` | 同一批账号扫两轮 ⇒ 第二轮 `Recovered = 0`（已是 `fresh` ⇒ 不在候选集）⇒ 不会重复恢复 |

---

## 六、变异自证（**每条都要自己跑，交不出证据等于没做**）

| 编号 | 变异 | 会让哪条红 | 为什么会红 |
|---|---|---|---|
| **M1** | `applyQuota` 里把 `*q.Remaining == 0` 的判断改成恒假（如 `*q.Remaining < 0`） | T1.1 | 额度用完的号**不下架** ⇒ 照旧被取号（L11） |
| **M2** | `applyQuota` 里把 `Params{Now: c.now(), ResetAt: q.ResetAt}` 改成 `Params{Now: c.now()}`（丢掉 `ResetAt`） | T1.2 | `status_until` 变成兜底的 6 小时，而不是上游给的恢复时刻（L11 的时间来源） |
| **M3** | `applyQuota` 里删掉 `cur.Status != StatusFresh` 那道守卫 | T1.3 | ⚠️ **实测红因（已订正，见账本 M319）**：非 fresh 的号被拉进额度下架路径 ⇒ `cur.Step(TriggerQuotaExhausted, …)` 撞上状态机的 **R2**（只有 `fresh`/`in_use` 能吃请求结果类信号）⇒ **整个事务回滚** ⇒ 该账号的**额度事实也没写进去**、整轮多记一次失败（`Failures=[{ID:… Reason:不合法的状态迁移}]`）。⚠️ **原措辞「`cooldown` 的号被改成 `quota_exhausted`」在本实现路径下字面不可能发生**（状态机独立地拒掉那次迁移）⇒ 措辞按硬约束 #13 订正，**不许**为了迎合措辞绕开状态机 |
| **M4** | `applyQuota` 里 `SetStatus` 的 `until` 传成零值（不传 `tr.Until`） | T1.2、T1.4 | `status_until` 落成 NULL ⇒ 恢复时刻丢了（T1.4 期望 6 小时、T1.2 期望上游时刻，都红） |
| **M5** | `ListExpired` 的 SQL 去掉 `status IN (...)` 过滤 | T2.1 | **`in_use` 的号被当成到期号**（它的 `status_until` 是租约到期时间）⇒ 正在干活的号会被误恢复（L4） |
| **M6** | `ListExpired` 的 SQL 把 `status_until <= ?` 改成 `status_until >= ?` | T2.2 | 返回的是**还没到期**的号（方向反了） |
| **M7** | `ListExpired` 忽略 `limit`（当成不限，SQL 里不加 `LIMIT`） | T2.3 | 返回的条数超过 limit ⇒ 上限没生效。⚠️ **反过来**若把 limit 挪到 Go 侧截（SQL 不带 LIMIT、Go 侧只留 limit 行）⇒ **条数照样对** ⇒ 行为断言抓不到 ⇒ **必须**有 T2.3 里那条「SQL 文本带 `LIMIT ?`」的白箱断言来钉它 |
| **M8** | `UpdateAccount` 里把 `image_remaining` / `image_reset_at` / `quota_checked_at` **加回** UPDATE | T2.6 | 「读-改-写」把额度盖回旧值 ⇒ 额度事实丢失（L13） |
| **M9** | `schema_index.sql` 里不建 `idx_accounts_status_until`（或建在别的列上） | T2.5 | ⚠️ **实测红因（已订正，见账本 M327）**：查询计划退化成 `SEARCH accounts USING INDEX idx_accounts_status (status=?)` —— 仍走索引，但**用不上 `status_until` 那一列** ⇒ DB 侧要把符合 status 的全部行取出来再过滤 `status_until` ⇒ O(账号数)。⚠️ **不是字面的全表 `SCAN accounts`**（`schema_index.sql` 里还有 `idx_accounts_status` 可用）—— 原措辞按硬约束 #13 订正 |
| **M10** | 扫描器的 `cutoff` 从 `now.Add(-ExpiryGrace)` 改成 `now` | T3.5 | ⚠️ 落库截断造成的**早放 1 秒**没了 ⇒ 在真实重置时刻之前就把号放回池子 ⇒ 那个窗口会撞 429（L5） |
| **M11** | 恢复时把 `SetStatus` 的 `until` 传成 `acc.StatusUntil`（保留旧到期时间）而不是 `tr.Until`（零值） | T3.3 | 恢复后 `status_until` 不是 NULL ⇒ 号变成「带到期时间的 fresh」（L3 的口径） |
| **M12** | `sqlite.SetStatus` 里**顺带清零** `forbidden_count` | T3.4 | ⚠️ **到期回池把 403 次数清了** ⇒ 阈值永远攒不到（L9 / 账本 M312） |
| **M13** | 扫描器里一个账号失败就 `return`（不隔离） | T3.7 | 一个坏号毁掉整轮扫描（L8） |
| **M14** | 扫描器把 `s.limit` 传给 `ListExpired` 时传 `0`（不限） | T3.6 | 每轮恢复的账号数无界 ⇒ 一轮把全部到期号都捞进内存（L15） |

（合计 **十四条**。）

⚠️ **M5 / M8 / M9 / M12 要临时改别人的文件**（`internal/pool/sqlite/sqlite.go`、`schema_index.sql`）——
那是 P3-1 的产物 ⇒ 改完**立刻**用 pristine 副本 `cp` 回去 + `md5sum` 校验，**不许留在提交里**。

⚠️ **变异脚本必须打印「锚点命中次数」，命中数 ≠ 1 就中止**（账本 M234）——
否则「改的是哪一行」没人说得清，红得莫名其妙。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

1. **P4-1（网关）**：⚠️ **扫描器要起，而且要和巡检器一起起** ——
   ⚠️ **两条须知**（Task 3 实施者顾虑 2/3，账本 **M339 / M340**）：① `ExpiryGrace`（1 秒余量）是**常量**，不是旋钮 —— 落库精度变了要**重估**它；② `Run` 的语义是「**至少扫一轮**」—— ctx 取消后**最多滞后一轮**才返回。
   `go pool.NewExpiryScanner(store, pool.ExpiryScannerOptions{}).Run(ctx, report)`。
   巡检器（P3-6）负责「**提前**知道额度没了」，扫描器（本卡）负责「**到点**放回来」；
   ⚠️ **只起一个都不行**：只起巡检器 ⇒ 号被下架后再也回不来；只起扫描器 ⇒ 额度用完的号
   要等撞 429 才知道。
2. **P4-1（网关）**：⚠️ **`UpdateAccount` 的口径变了**（L13）—— 额度字段**只归 `SetQuota` 管**；
   任何「读-改-写」账号资料的代码**不必**再带额度字段（带错了也会被忽略）。
3. **P4-x（可观测性）**：扫描报告（`Recovered` / `Skipped` / `Failed` / `Failures`）要能查；
   ⚠️ **恢复时刻只有一个来源**（`status_until`）⇒ 监控看 `status_until`，**不要**看 `image_reset_at`。
4. ⚠️ **额度事实 ⇒ 下架只覆盖 `fresh` 的号**（L11 的取舍）：冷却中/嫌疑中/**在飞中**的号即便额度已用完，
   本卡也**不**改它的状态 ⇒ 它冷却结束后会回到 `fresh` 并被取一次（撞 429 ⇒ 请求路径再标）。
   ⚠️ **在飞（`in_use`）的号特别要注意**：额度巡检**照样会探测它**（P3-6 的 `skip` 只排除
   `banned`/`dead`/`disabled`）⇒ 额度事实落库了，但**状态没被标** ⇒ 释放回 `fresh` 后
   还会被取一次（账本 **M351**，协调方独立抽验时发现）。**最坏浪费一次请求，不是风暴。**
   ⇒ **最坏浪费一次请求，不是风暴**；但「在池外时就提前标」这条更好的做法**留给后续卡**。
5. **P4-1（网关）**：⚠️ **`SchedulerOptions.MaxCandidates` 必须有界**（P3-9 账本 M317）。
6. ⚠️ **整枝评审前要补的断言**（Task 1 评审的 Minor 汇总，账本 **M320~M324**）：① 「额度还有（`remaining > 0`）⇒ **不下架**」的反向护栏；② `in_use` 的号 + `remaining = 0` ⇒ 不下架（守卫在 `in_use` 上才真正承重）；③ `Refresh` 路径上的「额度事实仍落库」；④ `remaining < 0` 的行为钉死。⇒ 这四条都是**测试断言**缺口（**不是实现缺陷**），整枝评审时统一补。
8. ⚠️ **整枝评审前要处理的 Task 2 遗留**（账本 **M329 / M331 / M333~M336**）：① `pool.ExpiringStatuses` 是**导出的可变切片**（全局可变状态 ⇒ 误加 `in_use` 就是 T2.1 要挡的事故，**本卡不改**，整枝评审时改成「未导出数组 + 导出函数返回副本」）；② T2.5 的「不含全表 `SCAN accounts`」判据**偏脆**（SQLite 文案变了会误报）；③ 两个插入 helper 逐行重复（`insertWithStatus` / `insertExpiring`）；④ 包级测试变量 `expiredAt` 命名过泛；⑤ 注释里的「本卡」在卡片归档后失去指代；⑥ 覆盖度两处小缺口（「零候选/错误路径」用例、`status_until IS NOT NULL` 没有独立断言 —— 删掉它 SQLite 恰好仍安全，但那是**巧合**不是钉住）。⇒ 六条都**不阻塞**本卡，**统一留给整枝评审 triage**。
9. ⚠️ **整枝评审前要处理的 Task 3 遗留**（账本 **M338 / M339 / M340 / M341 / M342 / M343 / M346 / M347 / M348 / M349**）：
   ① `ExpiryScanner` **零值构造会 panic**（`time.NewTicker(0)`）+ 零值 `limit` 变成「不限」（**M346**，改 `Run` 一行即可）；
   ② `ExpiryFailure.Reason` **原样存 `err.Error()`**（**M347**，报告要进 P4-x 的可观测链路 ⇒ 建议加最小脱敏，或在 `pool.Store` 接口注释里写死「错误文本不得含凭据」）；
   ③ `Skipped` 字段**从未被任何测试触及**（**M348**，而它是报告契约里的字段）；
   ④ T3.5 只钉了 `100.7` 一个点，**整秒边界没测**（**M338**，实现已被评审独立复核为正确）；
   ⑤ `newExpiryStore` 与 `newQuotaStore` 近乎逐字重复（**M349**）；
   ⑥ `ExpiryGrace` 是常量不是旋钮（**M339**）、`Run` 是「至少进一次 `Sweep`」语义（**M340**）—— 两条已写进上面第 1 条的 P4-1 义务；
   ⑦ `ExpiringStatuses` 可变切片（**M341**）与 `status_until`/`image_reset_at` 分叉（**M342**）—— 两条**优先级已提高**，Task 3 让它们第一次真的生效。
   ⇒ 全部**不阻塞**本卡，**统一留给整枝评审 triage**。
7. ⚠️ **`image_reset_at` 与 `status_until` 会随轮次分叉**（账本 **M325**，⚠️ **Task 3 让它第一次真的生效**，优先级已提高）：号被标成 `quota_exhausted` 之后，后续每一轮巡检仍会覆写 `image_reset_at`，而 `status_until` 保持**首次标记**时的取值 ⇒ 上游若改了 `reset_at`，库里两处恢复时刻不再同源。⇒ **Task 3 的扫描器按 `status_until` 放号**（L3）⇒ 可能早于上游实际恢复。⚠️ 这是 **L3 + L11 的直接推论**，**本卡不改**（要改就得让下架时刷新 `status_until`）。

---

## 八、Task 划分

### Task 1: 额度事实 ⇒ 下架（标记）

**Files:**
- Modify: `internal/pool/quota.go`（`Refresh` / `Sweep` 改调 `applyQuota`；新增 `applyQuota`）
- Modify: `internal/pool/quota_test.go`（**追加** T1.1~T1.6）

**Interfaces:**
- Consumes: `pool.QuotaInfo` / `pool.QuotaProber`（P3-6 已有）、`pool.Account.Step` / `pool.TriggerQuotaExhausted` / `pool.Params`（P3-3 已有）、`pool.Store.SetQuota` / `SetStatus` / `GetAccount` / `WithTx`（P3-1 已有）。
- Produces: 无新导出符号（`applyQuota` 是包内方法）。

**Notes:**
- ⚠️ **`internal/pool/quota.go` 是 P3-6 的产物** ⇒ 只**改**下架相关的那几处，别动巡检策略（`skip` 规则、间隔、延迟）。
- ⚠️ **`applyQuota` 里的事务只准用事务绑定的那份 `Store`** —— 用外层那份会死等（连接池上限 1）。
- ⚠️ `Refresh` 与 `Sweep` **两处**都要改 —— 只改一处 ⇒ 另一条路径仍然不下架。
- ⚠️ 固定时钟：夹具的 `quotaBaseTime` 与 `QuotaCheckerOptions.Now` 必须是同一个时刻。

- [ ] **Step 1: 写失败的测试**（T1.1~T1.6 追加到 `internal/pool/quota_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/ -count=1` ⇒ 期望 FAIL（额度用完还没下架）
- [ ] **Step 3: 实施 `applyQuota` 并改 `Refresh` / `Sweep`**（照抄 §3.3）
- [ ] **Step 4: 跑测试确认通过**：`go test ./internal/pool/... -count=1` ⇒ 期望 PASS
- [ ] **Step 5: 跑变异 M1~M4** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验）
- [ ] **Step 6: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :internal/pool/quota.go | gofmt -d` 为空
- [ ] **Step 7: 提交**（显式路径）：
  ```bash
  git add internal/pool/quota.go internal/pool/quota_test.go
  git commit -m "feat(pool): 额度用完即下架 —— 巡检事实落成账号状态

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

**任务结果（完成的定义）**：
- 巡检查到 `remaining == 0` ⇒ 号**当轮**被标成 `quota_exhausted` 且不再被取到；
- 恢复时刻来自上游的 `reset_at`；上游没给 ⇒ 6 小时兜底；
- ⚠️ **额度未知（nil）不许下架**、**非 fresh 的号不许改状态**；
- 本任务自己的 6 条测试全绿 + 4 条变异全红。

---

### Task 2: 存储层 —— 到期候选查询与额度写入口径

**Files:**
- Modify: `internal/pool/store.go`（`Store` 接口加 `ListExpired`；新增 `ExpiringStatuses`）
- Modify: `internal/pool/sqlite/sqlite.go`（实现 `ListExpired`；`UpdateAccount` 不再写额度字段）
- Modify: `internal/pool/sqlite/schema_index.sql`（新增复合索引）
- Modify: `internal/pool/sqlite/sqlite_test.go`（**追加** T2.1~T2.6）

**Interfaces:**
- Consumes: `pool.Account` / `pool.Status` / `pool.Store`（P3-1 已有）。
- Produces: `pool.Store.ListExpired(ctx, cutoff time.Time, limit int) ([]Account, error)`、`pool.ExpiringStatuses`。

**Notes:**
- ⚠️ **`pool.Store` 接口加方法** ⇒ 全仓只有一个实现（sqlite）⇒ 安全；测试 fake 全部内嵌 `pool.Store` ⇒ 也安全。
- ⚠️ **`UpdateAccount` 不再写额度字段**（L13）⇒ **同时**更新两处注释：`internal/pool/store.go` 的接口注释与 `internal/pool/sqlite/sqlite.go` 的实现注释。
- ⚠️ SQL 的 **`ORDER BY` 必须在 `LIMIT` 之前**。
- ⚠️ `cutoff` 用 `cutoff.Unix()`（整数秒）与库里 `status_until` 的整数秒对齐。

- [ ] **Step 1: 写失败的测试**（T2.1~T2.6 追加到 `internal/pool/sqlite/sqlite_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/sqlite/ -count=1` ⇒ 期望 FAIL（`ListExpired` 还不存在）
- [ ] **Step 3: 实施接口 + 存储层 + 索引**（照抄 §3.1 与 §3.2）
- [ ] **Step 4: 收敛 `UpdateAccount` 的额度字段**（L13）
- [ ] **Step 5: 跑测试确认通过**：`go test ./internal/pool/... -count=1` ⇒ 期望 PASS
- [ ] **Step 6: 跑变异 M5~M9** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验）
- [ ] **Step 7: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :internal/pool/sqlite/sqlite.go | gofmt -d` 为空
- [ ] **Step 8: 提交**（显式路径）：
  ```bash
  git add internal/pool/store.go internal/pool/sqlite/sqlite.go internal/pool/sqlite/schema_index.sql internal/pool/sqlite/sqlite_test.go
  git commit -m "feat(pool): 到期候选查询 —— ListExpired 契约、索引与额度写入口径

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

**任务结果（完成的定义）**：
- 「状态自带到期时间且已到期」的账号能被**有界**地查出来（索引 + LIMIT）；
- ⚠️ **`in_use` 绝不被当成到期号**；
- ⚠️ **`UpdateAccount` 不再盖回额度**；
- 本任务自己的 6 条测试全绿 + 5 条变异全红。

---

### Task 3: 到期扫描器 —— 自动回池

**Files:**
- Create: `internal/pool/expiry.go`
- Create: `internal/pool/expiry_test.go`（**包名 `pool_test`**）

**Interfaces:**
- Consumes: `pool.Store.ListExpired`（Task 2）、`pool.Account.Step` / `pool.TriggerTimeElapsed` / `pool.Params`（P3-3）、`pool.Status`（P3-1）、`pool.ErrIllegalTransition`（P3-3）。
- Produces: `pool.ExpiryScanner` / `pool.NewExpiryScanner` / `pool.ExpiryScannerOptions` / `pool.ExpirySweepReport` / `pool.ExpiryFailure` / `pool.ExpiryGrace` / `pool.DefaultExpiryInterval` / `pool.DefaultExpiryBatch`。

**Notes:**
- ⚠️ **包名必须是 `package pool_test`**（要 import `internal/pool/sqlite` 做真库夹具）。
- ⚠️ **恢复路径不许清 `forbidden_count`** —— `SetStatus` 本来就不碰它（L9），但**必须有测试钉住**（T3.4）。
- ⚠️ **候选余量 1 秒**只加在筛选上（L5）；状态机拿真实 `now`。
- ⚠️ **失败隔离**：一个账号失败不中断整轮（L8）。

- [ ] **Step 1: 写失败的测试**（T3.1~T3.11 新建 `internal/pool/expiry_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/ -count=1` ⇒ 期望 FAIL（扫描器还不存在）
- [ ] **Step 3: 实施 `internal/pool/expiry.go`**（照抄 §3.4）
- [ ] **Step 4: 跑测试确认通过**：`go test ./internal/pool/... -count=1` ⇒ 期望 PASS
- [ ] **Step 5: 跑变异 M10~M14** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验）
- [ ] **Step 6: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :internal/pool/expiry.go | gofmt -d` 为空
- [ ] **Step 7: 提交**（显式路径）：
  ```bash
  git add internal/pool/expiry.go internal/pool/expiry_test.go
  git commit -m "feat(pool): 到期扫描器 —— 到期账号自动回池且不清 403 计数

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

**任务结果（完成的定义）**：
- 三条时间线（429 冷却 / 403 嫌疑 / 额度恢复）到期都能**自动**回池；
- ⚠️ **宁可晚放一秒,不可早放一秒**（L5）；
- ⚠️ **403 计数跨到期保留**（L9 / M312）；
- ⚠️ **额度事实不参与到期判断**（L3）；
- 本任务自己的 11 条测试全绿 + 5 条变异全红。

---

## 明确**不做**的事（本卡范围外）

- **不做额度探测**（怎么问上游还剩多少额度）—— 归 **P3-6**（`internal/pool/quota.go` 的巡检器）。
- **不做上游错误解析**（`reset_after` 的三级来源、正文里「额度用完」的判定）—— 归 **P3-8**（`internal/imgapi`）。
- **不做 403 封禁的自动解禁** —— `banned` 只能人工解禁（P3-9 已拍板）。
- **不做终态的到期回池**（`banned` / `dead` / `disabled` 没有到期时间）。
- **不做租约过期的回收** —— 归 `ReclaimExpiredLeases`（P3-1）。
- **不做进程生命周期**（谁起 `go scanner.Run(ctx)`）—— 归 **P4-1**（§七 第 1 条）。
- **不改状态机的迁移规则**（`internal/pool/state.go` 一个字不改）。
- **不碰真实账号、不注册、不发真实请求。**
