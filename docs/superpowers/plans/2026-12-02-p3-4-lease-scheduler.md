# P3-4 租约 / 取号 / 归还（单节点） Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 P3-1 留下的**租约原语**接成一个能用的**单节点调度器** —— 一请求领一个号、用完按状态机归还、租约超时能回收；并把 P3-3 拍板的 **M82 / M94** 两处存储层改动落地。

**Architecture:** 两层。**存储层**（`internal/pool/sqlite`）只管原子性：`AcquireLease` 原子领用、`ReleaseLease` 原子改状态+清租约、`SetStatus` 离开 `in_use` 时清租约字段。**调度层**（`internal/pool/lease.go`，新建）只管**策略**：选哪个号（最少使用）、归还时状态怎么落、什么时候回收过期租约。调度层**不碰数据库**，全部通过 `pool.Store` 接口做 ⇒ 分布式阶段换 Postgres 时这一层一个字都不用改。

**Tech Stack:** Go 1.25（模块 `gptrgtry`）/ 无新依赖 / `modernc.org/sqlite` v1.38.2（纯 Go，无 cgo）/ P3-3 已交付的状态机 `internal/pool/state.go`

---

## 背景：这一卡在整条链上的位置

```
P3-1 存储接口 + SQLite  →  P3-2 身份模型  →  P3-3 状态机(已 done)
                                            ↓
                        **P3-4 取号/归还(本卡)** → P3-5 批量导入 → P3-6 额度巡检
                        P3-7 动态加载 → P3-8 错误分级 → P3-9 403 阈值 → P3-10 额度恢复
                        → P4 网关（真正调用本卡）
```

**P3-1 已经交付的（不要重做）**：`pool.Store` 接口（15 个方法，**含全套租约原语**）、
`pool.Account` 窄模型、窄表 schema（20 列）、SQLite 实现、41 条单测（Task 1 加了 7 条 ⇒ 48 条）。

**P3-3 已经交付的（不要重做）**：`pool.Trigger`（13 个触发信号）、`pool.Params`、`pool.Transition`、
`Account.Step(trigger, params) (Transition, error)`、`pool.ErrIllegalTransition`、
三个默认时长常量（60 秒 / 6 小时 / 30 分钟）。

### ⚠️ 本卡**不需要**改 `pool.Store` 接口

调度器要用的原语**接口里全都有**：

| 要做什么 | 用哪个原语 | 已有？ |
|---|---|---|
| 列出候选（按 used_count 排序） | `ListAccounts` | ✅ |
| 原子领用 | `AcquireLease` | ✅ |
| 归还（改状态 + 清租约） | `ReleaseLease` | ✅ |
| 记原因（last_error） | `SetStatus` | ✅ |
| 403 计数 +1 | `IncrementForbidden` | ✅ |
| 使用次数 +1 | `IncrementUsed` | ✅ |
| 续租 | `RenewLease` | ✅ |
| 回收过期租约 | `ReclaimExpiredLeases` | ✅ |
| 把上面几步绑成一个事务 | `WithTx` | ✅ |

⇒ **接口一个字都不改**（延续 P3-2 的决定 D8）。这是 P3-1 当时就留好的位置 ——
「租约原语在**接口里就要有位置**：分布式阶段要解决『两节点同时拿到同一账号』」。

⚠️ **但 `AcquireLease` 的契约有个坑（Task 2 实施者实测出来的）**：
`AcquireRequest.Candidates` 的语义只是「**从这些候选里原子地领用一个**」，
**没有承诺保留候选的传入顺序** —— 存储层的 `candidateIDs` 带 `ORDER BY id`，
会把候选**重新按 id 排序**。
⇒ 调度器**不能**把排好序的候选整串丢进去指望它照序领：**领到的永远是 id 最小的那个**，
L2（最少使用轮换）直接失效，M4 变异也会变成**假证据**。
⇒ 修法：按调度器排好的顺序**逐个**试领（`acquireFrom`），每个候选一次 `AcquireLease` 调用，
全程在**同一个事务**里 ⇒ 对外仍是原子的。（代价：最坏 N 次调用，见 **L21**。）

---

## 一、关键决定（本卡已拍板，实施者照做）

| 决定 | 内容 | 理由 |
|---|---|---|
| **L1** | 调度层是 `internal/pool/lease.go` 里的 **`Scheduler`**，**不碰数据库**，只调 `pool.Store` | 换 Postgres 时这一层零改动；策略与原子性分离 |
| **L2** | **选号策略 = `(used_count ASC, id ASC)`** | 一请求一账号 + 轮换 ⇒ 让**被用得最少**的号先出去，每个号的使用次数摊得最平，不容易撞单号的频率限制。`used_count` 相同则取 id 小的（确定性，避免每次领号顺序乱跳） |
| **L3** | 取号在**一个事务**里做完：列 fresh → 排序 → `AcquireLease`（原子 claim）→ `IncrementUsed` | `_txlock=immediate` ⇒ 事务一开始拿写锁 ⇒ 对外原子的。`used_count` 在**领用时** +1（不是用完时）：请求失败的号也算被用过，否则老号会被反复挑中 |
| **L4** | 「池里没有可领的号」⇒ **先回收过期租约，再试一次** | 「租约过期但没被回收」的号仍是 `in_use`，不回收它会把池子堵住。**只在撞空时回收**（快乐路径不做多余 UPDATE） |
| **L5** | 归还流程的顺序**不可颠倒**：**先 `ReleaseLease`，再 `SetStatus`（只为了写 `last_error`），最后 `IncrementForbidden`** | 反过来会出事：`SetStatus` 离开 `in_use` 时会清租约字段（M82），令牌一清，后面的 `ReleaseLease` 就找不到行 ⇒ 归还失败。详见「三、归还流程」 |
| **L6** | 三步**在同一个事务**里 | 状态变更、403 计数 +1、`last_error` 要么全成、要么全不成。进程死在中间 ⇒ 状态与计数对不上 |
| **L7** | `SetStatus` **只在 `tr.Next != fresh` 时调** | `last_error` 是「**最近一次错误**」这一列；正常归还不该往里写 "ok"。号被隔离/冷却/待续期时才记原因 |
| **L8** | 归还用的账号是**库里现读**的（`GetAccount`），**不是租约里那份快照** | 快照是领用时的旧值；`forbidden_count` 可能被别人加过。用快照会算错阈值 |
| **L9** | `Step` 返回 `ErrIllegalTransition` ⇒ **归还失败**，租约保持被持有 | 非法迁移说明调用方传错了信号。租约最终由回收兜底，不会永久泄漏 |
| **L10** | `ReleaseLease` 失败 ⇒ **整个事务回滚，不碰任何状态**，错误原样返回 | 归还失败时**绝不能**再写状态 —— 那会把新持有者的状态冲掉 |
| **L11** | **M82**：`SetStatus` 改成**非 `in_use`** 时清 `lease_token`/`lease_expires_at`；改成 `in_use` 时**不动** | 任何离开 `in_use` 的路径都必须同时结束租约；清掉之后迟到的归还匹配不到行 ⇒ 覆盖不了上层刚写下的状态 |
| **L12** | **M94**：`ReleaseLease` 的 WHERE 加 **`AND status = 'in_use'`** | 归还只能从 `in_use` 迁出 ⇒ 「标了 suspect 再归还」洗不回 `fresh` |
| **L13** | **M93 明确不做**：`ReleaseLease` **不校验**租约是否过期 | 过期不等于被别人领走（别人要领它得先 `ReclaimExpiredLeases` 把状态改成 `fresh`，那时令牌已被清空 ⇒ 归还因令牌不匹配而失败 ⇒ ABA 防护仍成立）。加过期校验会让**合法但很慢**的请求归还失败 ⇒ 白白浪费一个可用号。**慢请求的正确解法是续租** |
| **L14** | 慢请求靠 `Scheduler.Renew` 续租。**持有者必须在 TTL 内续租** | 否则租约过期被回收后，这个号会被另一个人领走，而你手里的 token 已经是废的 |
| **L15** | 本卡交付**回收原语 + 取号时的自动兜底回收**；**后台定时器不归本卡** | 谁拥有进程生命周期（网关 P4）谁起定时器。本卡不引入 goroutine 生命周期管理 |
| **L16** | 调度器的时钟**可注入**（`SchedulerOptions.Now`），测试**不用 `time.Sleep`** | sleep 是 flaky 的根源（P3-1 的教训） |
| **L17** | 调度器**不猜额度**：不按 `image_remaining` 过滤候选 | 额度由 P3-10 标状态（`quota_exhausted`），P3-4 猜它就等于有两个真相来源 |
| **L18** | 调度层**不 import `internal/imgapi`** | 延续 P3-3 的决定 D5：imgapi 是协议客户端，是账号池的消费者不是依赖 |
| **L19** | **阈值与嫌疑窗口由调度器补齐**：`params.ForbiddenThreshold <= 0` ⇒ 用 `SchedulerOptions.ForbiddenThreshold`；`params.SuspectWindow <= 0` ⇒ 用 `SchedulerOptions.SuspectWindow` | 阈值是**策略**（归调度器），不是**信号**（归调用方）。调用方通常只管「这次是 403」，阈值由部署时配置决定。调用方显式给了值 ⇒ **调用方优先**（允许单次请求覆盖） |
| **L20** | `SchedulerOptions.ForbiddenThreshold <= 0` ⇒ **不封号，只累计**（`suspect` 一直挂着，到期回 `fresh`） | 与 `pool.Params.ForbiddenThreshold` 的既有语义保持一致（P3-3 的定义） |
| **L21** | 候选**按调度器排好的顺序逐个领**（私有 `acquireFrom`），**不**把整串丢给 `Store.AcquireLease` | `pool.Store.AcquireLease` 的契约只承诺「从候选里原子地领用一个」，**没承诺保留候选顺序**；存储层的 `candidateIDs` 带 `ORDER BY id` ⇒ 整串丢进去会被重排 ⇒ **L2 失效**且 **M4 变成假证据**。代价：最坏 N 次 `AcquireLease` 调用（都在同一事务里 ⇒ 对外仍原子；候选数由 `MaxCandidates` 限住） |

---

## 二、存储层要改的两处（M82 / M94）

**本卡是它们唯一的落地卡**（P3-3 只做纯函数状态机，明确不改存储层）。

### M82 · `SetStatus` 离开 `in_use` 时清租约字段

```sql
UPDATE accounts SET
  status = ?, status_until = ?, last_error = ?, updated_at = ?,
  lease_token      = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_token      END,
  lease_expires_at = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_expires_at END
WHERE id = ?
```

- 判据是**新状态**（`?` 传的是 `string(st)`，传两次）。
- 改成 `in_use` 时**保留**原租约字段（`SetStatus` 本来也不该用来置 `in_use` —— 领用走 `AcquireLease`）。

### M94 · `ReleaseLease` 只允许从 `in_use` 迁出

```sql
UPDATE accounts SET
  status = ?, status_until = ?, lease_token = NULL, lease_expires_at = NULL, updated_at = ?
WHERE lease_token = ? AND status = 'in_use'
```

- 「令牌对不上」与「状态不是 `in_use`」**都**返回 `pool.ErrLeaseLost`（调用方分不清，也不需要分清）。

⚠️ **M82 与 M94 是配套的，不是重复**：
`SetStatus` 离开 `in_use` ⇒ 清令牌（迟到的归还匹配不到）；
`ReleaseLease` 只认 `in_use` ⇒ 就算令牌还在，状态不对也不放行。

### 2.1 与既有实现对齐的几处细节（实施者照着写，别猜）

| 细节 | 既有实现的行为 | 对本卡的影响 |
|---|---|---|
| `candidateIDs` | `internal/pool/sqlite/sqlite.go` 里它**已经**带 `status = 'fresh'` 过滤，并 `ORDER BY id` | 我们传进去的候选 id 会被它再筛一遍 —— 安全。但**候选为空时它会返回全部 fresh 的号** ⇒ 调度器**必须自己**判「没有候选」并返回 `ErrNoAvailableAccount`（方案里已写） |
| `claimAccount` | 领用时把 `status_until` 写成**租约到期时刻** | `in_use` 的号 `status_until` 不是「不限时」，是租约到期。归还时我们用 `tr.Until` 覆盖它 ⇒ 不用管 |
| `acquireLease` | `now` 与 `expires` 都 `Truncate(time.Second)` | 测试的基准时刻**必须是整秒**（既有 `baseTime = 2026-12-01 12:00:00 UTC` ✓），否则 `ExpiresAt` 断言会差不到一秒 |
| `scanAccount` | `forbidden_count` / `used_count` **都**在扫描列里 | `ListAccounts` 直接能拿到 `UsedCount` ⇒ 排序策略不需要额外的查询 |
| `RenewLease` | WHERE 带 `lease_expires_at > now` | 已过期的租约**续不了** ⇒ 续租失败是 `ErrLeaseLost`（方案里 C3 的期望正确） |
| `AcquireLease` / `RenewLease` / `IncrementForbidden` | 都判了 `s.inTx` ⇒ 在事务里复用外层事务，不开新事务 | 调度器的事务里调它们**不会死锁**（连接池上限 1） |
| `store.go` 的 `StatusUntil` 注释 | 写的是「零值 = 不限时」 | ⚠️ **与 P3-3 的裁定「零值 ⇒ 已到期」冲突** —— 这是账本 **M113**。本卡**按 P3-3 的裁定走**（零值 ⇒ 已到期），但 `store.go` 的注释**本卡不改**（那是接口契约，改它要另开一张卡） |


### 2.2 为什么「变异时必须保留 SQL 占位符个数」要紧（2026-12-02 实施者实测发现）

⚠️ **`modernc.org/sqlite` 驱动**在参数个数与 `?` 占位符个数**不一致**时，
**不会报错**，而是**静默忽略多余参数** ⇒ 后面的 `?` 被绑上**错位的值**。

后果：把 `CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_token END` 改成
`CASE WHEN 0 THEN NULL ELSE lease_token END`（少两个 `?`）时，
`WHERE id = ?` 会被绑上**状态字符串**而不是 id ⇒ 影响 **0 行** ⇒
报的是「账号不存在」，**不是**「租约字段没被清」。

⇒ **测试确实会红，但红因与被测缺陷无关** —— 这正是 loop-prompt 硬约束 13
（「变异自证要求必须与实现路径自洽」）要防的那类假证据。

⇒ **写变异时**：SQL 占位符个数必须与参数个数**保持一致**；
要表达「永不为真 / 恒为真」就用**保留 `?` 的等价写法**
（`? IS NOT NULL` 恒真、`? IS NULL` 恒假），不要直接删占位符。

**协调方已独立复现**：删占位符的写法红在「影响行数为 0」，
保留占位符的写法红在「`lease_token = "…", 想要 NULL`」—— 后者才是目标缺陷。


---

## 三、归还流程（**本卡最容易做错的一段**）

### 3.1 正常流程（一个事务）

```
WithTx:
  ① a = GetAccount(lease.Account.ID)        ← 现读，不用快照（L8）
  ② tr = a.Step(trigger, params)             ← 非法 ⇒ 直接返回错误，事务回滚（L9）
  ③ ReleaseLease(token, tr.Next, tr.Until)   ← 原子：改状态 + 清租约
        └─ 失败 ⇒ 整个事务回滚，**不碰任何状态**（L10）
  ④ [tr.CountForbidden] IncrementForbidden(id)  ← 与状态变更同事务（L6）
  ⑤ [tr.Next != fresh] SetStatus(id, tr.Next, tr.Until, tr.Reason)  ← 只为了写 last_error（L7）
```

### 3.2 为什么 ③ 必须在 ⑤ 之前（**顺序不可颠倒**）

`SetStatus` 离开 `in_use` 时会**清掉租约令牌**（M82）。若先 ⑤ 后 ③：
令牌已被清空 ⇒ ③ 的 `WHERE lease_token = ?` 匹配不到行 ⇒ 归还失败（`ErrLeaseLost`），
**而且 ③ 没做成、⑤ 已经生效的状态会被回滚**（同一事务）⇒ 账号卡在 `in_use` 直到被回收。

⇒ **先归还（③），再记原因（⑤）。**

### 3.3 「先标 suspect 再归还」为什么是安全的

P3-9 的正常流程是「403 → 标 suspect → 归还」。本卡的流程是**一次归还**里同时落状态：

```
Release(lease, TriggerForbidden, params)
  → Step 算出 Next=suspect（+ CountForbidden）
  → ReleaseLease(token, suspect, until)  ← 一步就把状态落到位、租约清掉
```

⇒ **不存在**「先标 suspect 再归还」这个两段式流程 ⇒ M94 修不掉 bug，也不会引入新问题。
（若将来别的路径真的先 `SetStatus(suspect)` 再 `ReleaseLease`，那次归还会返回 `ErrLeaseLost` ——
**这是期望行为**：`suspect` 不被洗回 `fresh` ✓）

### 3.4 三个时间线不要混

| 时间线 | 谁管 | 存哪 |
|---|---|---|
| 租约 TTL（持有者多久有效） | `ReleaseLease`/`RenewLease`/`ReclaimExpiredLeases` | `lease_expires_at` |
| 状态解除时间（冷却到什么时候、额度什么时候恢复） | 状态机算出的 `tr.Until` | `status_until` |
| 403 嫌疑窗口 | 状态机算出的 `tr.Until`（`suspect` 时） | `status_until` |

⚠️ `tr.Until` 是零值 ⇒ `status_until` 写 **NULL**（sqlite 的 `toDBTime` 已经把零值映射成 NULL ✓）。
⚠️ **要让号停在 `cooldown`/`suspect`/`quota_exhausted`，必须写非零 `status_until`** ——
零值在本轮钉死的语义是「**视为已到期**」⇒ 巡检会立刻把它捞回池。

---

## 四、API 全文（照抄）

新建 `internal/pool/lease.go`：

```go
package pool

import (
	"context"
	"errors"
	"sort"
	"time"
)

// Scheduler 是单节点的取号/归还调度器。
//
// ⚠️ 它**不碰数据库** —— 存储层的原语(AcquireLease/ReleaseLease/…)都在 pool.Store 里,
// 这里只负责**策略**:选哪个号、归还时状态怎么落、什么时候回收过期租约。
// ⇒ 分布式阶段换 Postgres 时,这一层一个字都不用改。
type Scheduler struct {
	store              Store
	ttl                time.Duration
	forbiddenThreshold int
	suspectWindow      time.Duration
	maxCandidates      int
	now                func() time.Time
}

// SchedulerOptions 是调度器的配置。
type SchedulerOptions struct {
	// TTL 是租约时长;零值 ⇒ DefaultLeaseTTL。
	TTL time.Duration
	// ForbiddenThreshold 是 403 次数阈值;<= 0 ⇒ 不封号,只累计。
	ForbiddenThreshold int
	// SuspectWindow 是 403 嫌疑窗口;零值 ⇒ DefaultSuspectWindow。
	SuspectWindow time.Duration
	// MaxCandidates 限制每次取号最多看多少个候选;<= 0 ⇒ 不限。
	MaxCandidates int
	// Now 是时钟来源;nil ⇒ time.Now。
	//
	// ⚠️ 测试用固定时钟,**不用 time.Sleep** —— sleep 是 flaky 的根源。
	Now func() time.Time
}

// NewScheduler 造一个调度器。
//
// ⚠️ store 为 nil 时后续调用会 panic —— 这是编程错误,不是运行时错误。
func NewScheduler(store Store, opts SchedulerOptions) *Scheduler {
	s := &Scheduler{
		store:              store,
		ttl:                opts.TTL,
		forbiddenThreshold: opts.ForbiddenThreshold,
		suspectWindow:      opts.SuspectWindow,
		maxCandidates:      opts.MaxCandidates,
		now:                opts.Now,
	}
	if s.ttl <= 0 {
		s.ttl = DefaultLeaseTTL
	}
	if s.suspectWindow <= 0 {
		s.suspectWindow = DefaultSuspectWindow
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s
}

// Acquire 取一个账号(领用)。
//
// candidates 限定候选账号 id;为空表示全部。
//
// ⚠️ 顺序:先试领;池里没有可领的号时,先回收过期租约再试一次 ——
// 「租约过期但没被回收」的号仍是 in_use,不回收它会把池子堵住。
func (s *Scheduler) Acquire(ctx context.Context, candidates []int64) (Lease, error) {
	l, err := s.acquireOnce(ctx, candidates)
	if err == nil {
		return l, nil
	}
	if !errors.Is(err, ErrNoAvailableAccount) {
		return Lease{}, err
	}
	if _, rerr := s.store.ReclaimExpiredLeases(ctx, s.now()); rerr != nil {
		return Lease{}, rerr
	}
	return s.acquireOnce(ctx, candidates)
}

// acquireOnce 是真正取号的那一步。
//
// ⚠️ 全程一个事务:_txlock=immediate ⇒ 事务一开始就拿写锁,
// 所以「列出 fresh → 排序 → 领走 → 记 used_count」对外是原子的。
func (s *Scheduler) acquireOnce(ctx context.Context, candidates []int64) (Lease, error) {
	var lease Lease
	err := s.store.WithTx(ctx, func(tx Store) error {
		ids, err := s.pickCandidates(ctx, tx, candidates)
		if err != nil {
			return err
		}
		// ⚠️ 空候选**必须自己报错**:Store.AcquireLease 的「空 = 全部」语义
		// 在这里会变成「去领所有号」,与「池里没有 fresh」的判断相反。
		if len(ids) == 0 {
			return ErrNoAvailableAccount
		}
		l, err := s.acquireFrom(ctx, tx, ids)
		if err != nil {
			return err
		}
		// ⚠️ used_count 在**领用**时 +1(不是用完时):
		// 请求失败的号也算被用过一次 —— 轮换要按「被用过」算,不然老号会被反复挑中。
		if err := tx.IncrementUsed(ctx, l.Account.ID); err != nil {
			return err
		}
		lease = l
		return nil
	})
	if err != nil {
		return Lease{}, err
	}
	return lease, nil
}

// acquireFrom 按 ids 的**顺序**逐个尝试领用,领到第一个就返回。
//
// ⚠️ **为什么一个一个领,而不是把整串候选丢给 Store.AcquireLease**:
// 存储层的 candidateIDs 会对候选**重新按 id 排序**(SQL 里的 ORDER BY id),
// 于是调度器辛苦排出来的「被用得最少」这个顺序会被抹掉 ——
// 领到的永远是 id 最小的那个,最少使用轮换(L2)直接失效。
// pool.Store 的契约只承诺「从候选里原子地领用一个」,**没有承诺保留候选顺序**
// ⇒ 调度层不能依赖存储层替它排序,只能自己一个一个试。
//
// ⚠️ 每个候选一次 AcquireLease 调用,都在**同一个事务**里 ⇒ 对外仍是原子的。
func (s *Scheduler) acquireFrom(ctx context.Context, tx Store, ids []int64) (Lease, error) {
	for _, id := range ids {
		l, err := tx.AcquireLease(ctx, AcquireRequest{
			Candidates: []int64{id},
			Now:        s.now(),
			TTL:        s.ttl,
		})
		if err == nil {
			return l, nil
		}
		if !errors.Is(err, ErrNoAvailableAccount) {
			return Lease{}, err
		}
		// 这个候选已经过时(已经被别人领走)⇒ 试下一个。
	}
	return Lease{}, ErrNoAvailableAccount
}

// pickCandidates 挑出「该被领走」的候选账号 id。
//
// ⚠️ 排序:(used_count 少 ⇒ 优先;used_count 相同 ⇒ id 小的优先)。
//
//	理由:一请求一账号 + 轮换 ⇒ 让「被用得最少」的号先出去,
//	这样每个号的使用次数摊得最平,不容易撞上单号的频率限制。
func (s *Scheduler) pickCandidates(ctx context.Context, st Store, restrict []int64) ([]int64, error) {
	all, err := st.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	allow := make(map[int64]bool, len(restrict))
	for _, id := range restrict {
		allow[id] = true
	}
	picked := make([]Account, 0, len(all))
	for _, a := range all {
		if a.Status != StatusFresh {
			continue
		}
		if len(allow) > 0 && !allow[a.ID] {
			continue
		}
		picked = append(picked, a)
	}
	sort.Slice(picked, func(i, j int) bool {
		if picked[i].UsedCount != picked[j].UsedCount {
			return picked[i].UsedCount < picked[j].UsedCount
		}
		return picked[i].ID < picked[j].ID
	})
	ids := make([]int64, 0, len(picked))
	for _, a := range picked {
		ids = append(ids, a.ID)
		if s.maxCandidates > 0 && len(ids) >= s.maxCandidates {
			break
		}
	}
	return ids, nil
}

// Release 归还账号,并按状态机把状态落下去。
//
// trigger/params 的用法见 P3-3 的迁移表(上游错误 → pool.Trigger 的映射是 P3-8 的活)。
//
// ⚠️ **顺序不可颠倒**:先 ReleaseLease(原子改状态+清租约),再 SetStatus(记 last_error)。
// 反过来会出事:SetStatus 离开 in_use 时会清租约字段(M82),
// 令牌一清,后面的 ReleaseLease 就找不到行了 ⇒ 归还失败。
//
// ⚠️ 全部动作在**一个事务**里:状态变更、403 计数 +1、last_error 要么全成,要么全不成。
func (s *Scheduler) Release(ctx context.Context, lease Lease, trigger Trigger, params Params) (Transition, error) {
	var tr Transition
	err := s.store.WithTx(ctx, func(tx Store) error {
		// ⚠️ 用**库里现读**的账号算迁移,不用租约里那份快照 ——
		// forbidden_count 可能被别人加过,快照是领用时的旧值。
		a, err := tx.GetAccount(ctx, lease.Account.ID)
		if err != nil {
			return err
		}
		if params.Now.IsZero() {
			params.Now = s.now()
		}
		// ⚠️ 阈值与嫌疑窗口是**策略**:调用方没给就用调度器配的(L19)。
		//   调用方显式给了值 ⇒ 调用方优先。
		if params.ForbiddenThreshold <= 0 {
			params.ForbiddenThreshold = s.forbiddenThreshold
		}
		if params.SuspectWindow <= 0 {
			params.SuspectWindow = s.suspectWindow
		}
		t, err := a.Step(trigger, params)
		if err != nil {
			return err
		}
		// 先归还:这一句同时把状态落到位、把租约清掉。
		if err := tx.ReleaseLease(ctx, lease.Token, t.Next, t.Until); err != nil {
			return err
		}
		// 只有「号被隔离/冷却/待续期」才记 last_error —— 那是「最近一次错误」这一列。
		if t.Next != StatusFresh {
			if err := tx.SetStatus(ctx, lease.Account.ID, t.Next, t.Until, t.Reason); err != nil {
				return err
			}
		}
		// 最后才记 403 计数 —— 计数挂在「号已被隔离」这个结果上。
		if t.CountForbidden {
			if _, err := tx.IncrementForbidden(ctx, lease.Account.ID); err != nil {
				return err
			}
		}
		tr = t
		return nil
	})
	if err != nil {
		return Transition{}, err
	}
	return tr, nil
}

// Renew 续租(慢请求用)。
//
// ⚠️ **持有者必须在 TTL 内续租** —— 否则租约过期被回收后,
// 这个号会被另一个人领走,而你手里那个 token 已经是废的。
func (s *Scheduler) Renew(ctx context.Context, token string, ttl time.Duration) (Lease, error) {
	if ttl <= 0 {
		ttl = s.ttl
	}
	return s.store.RenewLease(ctx, token, ttl)
}

// Reclaim 回收「租约已过期」的账号,返回回收了几条。
//
// ⚠️ 这是**机械动作**:不判断「该不该回收」—— 什么时候回收由调用方决定。
// 调度器在 Acquire 撞到「没有可用号」时会自动回收一次;
// 后台定时回收器归 P4(谁拥有进程生命周期,谁起定时器)。
func (s *Scheduler) Reclaim(ctx context.Context, now time.Time) (int64, error) {
	if now.IsZero() {
		now = s.now()
	}
	return s.store.ReclaimExpiredLeases(ctx, now)
}
```

**存储层要改的两处**（`internal/pool/sqlite/sqlite.go`）：

```go
// SetStatus 里,把 UPDATE 改成:
// ⚠️ 离开 in_use 时一并清租约字段(M82)—— 否则迟到的归还能用旧令牌
// 把上层刚写下的状态覆盖回去。改成 in_use 时保留原租约字段。
res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  status = ?, status_until = ?, last_error = ?, updated_at = ?,
  lease_token      = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_token      END,
  lease_expires_at = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_expires_at END
WHERE id = ?`,
	string(st), toDBTime(until), nullString(reason), toDBTime(now),
	string(st), string(st), id,
)
```

```go
// ReleaseLease 里,把 WHERE 改成:
// ⚠️ AND status = 'in_use'(M94)—— 归还只能从 in_use 迁出。
// 否则「先标 suspect 再归还」会把 suspect 洗回 fresh,而且返回 nil、上层不知情。
res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  status = ?, status_until = ?, lease_token = NULL, lease_expires_at = NULL, updated_at = ?
WHERE lease_token = ? AND status = 'in_use'`,
	string(next), toDBTime(until), toDBTime(now), token,
)
```

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试（`internal/pool/sqlite/sqlite_test.go`，包名 `sqlite`）

| # | 测试名 | 场景 | 期望 |
|---|---|---|---|
| S1 | `TestSetStatus_LeavingInUseClearsLease` | 领用（⇒ `status=in_use`，租约字段有值）→ `SetStatus(id, suspect, until, "http_403")` | `lease_token` 与 `lease_expires_at` **都是 NULL**（直接查 `st.db` 断言，**不能只看 `pool.Account`** —— 租约字段不在领域模型里） |
| S2 | `TestSetStatus_ToInUseKeepsLease` | 领用 → `SetStatus(id, in_use, …)` | `lease_token` **原样保留**（不被清掉） |
| S3 | `TestReleaseLease_FromNonInUseStatusIsRejected` | 领用 → **直接用 SQL** 把 `status` 改成 `'suspect'`（**不动 `lease_token`**，模拟撕裂写）→ `ReleaseLease(token, fresh, …)` | `ErrLeaseLost`；**`status` 仍是 `suspect`**（没被洗回 `fresh`） |
| S4 | `TestReleaseLease_FromFreshAccountIsRejected` | 一个 fresh 的号（没领用过）→ `ReleaseLease(随便一个 token, fresh, …)` | `ErrLeaseLost`；`status` 不变 |
| S5 | `TestSetStatus_ReasonStillRecorded` | `SetStatus(id, suspect, until, "http_403")` | `last_error == "http_403"`（M82 的改动**不能**把 reason 写丢） |

> ⚠️ **S3 必须用裸 SQL 改 `status`，不能用 `SetStatus`** ——
> 用了 `SetStatus` 的话，M82 会把令牌一起清掉，`ReleaseLease` 因**令牌不匹配**而失败，
> **测的就不是 M94 了**（这是「变异自证必须与实现路径自洽」的老坑，hard constraint 13）。

### Task 2 的测试（`internal/pool/lease_test.go`，**包名 `pool_test`**）

> ⚠️ **必须是外部测试包 `pool_test`**：`internal/pool/sqlite` 依赖 `internal/pool`，
> 同包测试 import sqlite 会**import cycle**；外部测试包正好打破它，
> 而且能测到**真实的 sqlite 行为**（M82/M94 就在那儿）。
> 顺手也满足「测试要打真实代码，不打副本」。

**取号类**

| # | 测试名 | 场景 | 期望 |
|---|---|---|---|
| A1 | `TestScheduler_AcquireEmptyPoolReturnsNoAvailable` | 空池 | `ErrNoAvailableAccount` |
| A2 | `TestScheduler_AcquireSetsInUseAndLease` | 1 个 fresh | 账号 `status=in_use`；`Token` 非空；`ExpiresAt = base + TTL` |
| A3 | `TestScheduler_AcquireIncrementsUsedCount` | 领用后 | `used_count == 1` |
| A4 | `TestScheduler_AcquirePrefersLeastUsed` | 三个号：id1 `used_count=1`、id2 `used_count=0`、id3 `used_count=2` | 领到 **id2**（被用得最少）。⚠️ **夹具必须让「按 id 排第一的那个不是被用得最少的」** —— 上面的数据里按 id 排第一是 id1，两种排序给出的答案不同 ⇒ 才测得出差异。⚠️ **这条测的是「调度器排的顺序被真的用上了」** —— 实现必须**逐个候选领**（L21），否则存储层按 id 重排 ⇒ 领到 id1 ⇒ 假绿 |
| A5 | `TestScheduler_AcquireBreaksTieByID` | 两个号 `used_count` 相同 | 领到 **id 小** 的那个 |
| A6 | `TestScheduler_AcquireSkipsNonFresh` | 一个 `cooldown` + 一个 `fresh` | 领到 `fresh` 的那个（`cooldown` 的号状态不变） |
| A7 | `TestScheduler_AcquireRespectsRestriction` | 调用方把候选限定为一个 `cooldown` 的号 | `ErrNoAvailableAccount`（限定到不可领的号 ⇒ 领不到，**不能**偷偷去领别的号） |
| A8 | `TestScheduler_AcquireReclaimsExpiredLeaseThenRetries` | 池里只有一个号，**租约已过期但没被回收**（状态仍 `in_use`） | **领到它**（先回收再领）；它的 `status` 是 `in_use` |
| A9 | `TestScheduler_AcquireAllBusyReturnsNoAvailable` | 所有号 `in_use` 且**未过期** | `ErrNoAvailableAccount`（回收对活着的租约无效） |
| A10 | `TestScheduler_AcquireZeroTTLUsesDefault` | `TTL=0` | `ExpiresAt = base + DefaultLeaseTTL`（**断字面值**：`5 * time.Minute`） |
| A11 | `TestScheduler_AcquireMaxCandidatesCapsPool` | `MaxCandidates=1`，两个 fresh（used_count 分别是 0 与 1） | 领到 **used_count=0** 的那个（封顶后仍按排序取第一个） |
| A12 | `TestScheduler_AcquireTwiceTakesDifferentAccounts` | 领两次（池里两个号） | 两次领到的 **id 不同**（并发下同一个号不会被借出两次） |

**归还类**

| # | 测试名 | 场景 | 期望 |
|---|---|---|---|
| B1 | `TestScheduler_ReleaseSuccessReturnsToFresh` | 成功归还 | `status=fresh`；租约字段 NULL；**`last_error` 为空**（正常归还不写 last_error，L7） |
| B2 | `TestScheduler_ReleaseAllowsImmediateReacquire` | 归还后再领一次 | 领得到**同一个号**（归还是真的还回池了） |
| B3 | `TestScheduler_ReleaseUnauthorizedGoesNeedRefresh` | 归还，`TriggerUnauthorized` | `status=need_refresh`；`last_error=="http_401"` |
| B4 | `TestScheduler_ReleaseRateLimitedSetsCooldownUntil` | 归还，`TriggerRateLimited` + `RetryAfter=90s` | `status=cooldown`；`status_until == base+90s`；`last_error=="http_429"` |
| B5 | `TestScheduler_ReleaseForbiddenCountsAndSuspects` | 归还，`TriggerForbidden`，**阈值 3 来自 `SchedulerOptions`**（调用方的 `params` 不带阈值） | `status=suspect`；**`forbidden_count == 1`**；`last_error=="http_403"` |
| B6 | `TestScheduler_ReleaseForbiddenAtThresholdBans` | 归还，`TriggerForbidden`，`forbidden_count` 已是 2，阈值 3 | `status=banned`；`forbidden_count == 3` |
| B7 | `TestScheduler_ReleaseQuotaExhaustedSetsResetAt` | 归还，`TriggerQuotaExhausted` + `ResetAt` | `status=quota_exhausted`；`status_until == ResetAt`；`last_error=="quota_exhausted"` |
| B8 | `TestScheduler_ReleaseContentPolicyKeepsAccountUsable` | 归还，`TriggerContentPolicy` | `status=fresh`；**`forbidden_count` 不变**（策略拒绝不进 403 计数，规格 §4.2） |
| B9 | `TestScheduler_ReleaseTransientKeepsAccountUsable` | 归还，`TriggerTransient` | `status=fresh` |
| B10 | `TestScheduler_ReleaseUnknownTokenReturnsLeaseLost` | 归还一个错的 token | `ErrLeaseLost`；**状态完全不变**（仍是 `in_use`） |
| B11 | `TestScheduler_ReleaseAfterReclaimReturnsLeaseLost` | 号已被回收（状态回到 `fresh`）后再归还 | `ErrLeaseLost`；状态仍是 `fresh` |
| B12 | `TestScheduler_ReleaseIllegalTriggerRejected` | 归还，`TriggerTimeElapsed`（`in_use` 收到它 ⇒ 非法） | `ErrIllegalTransition`；**租约仍被持有**（状态仍 `in_use`，租约字段还在） |
| B13 | `TestScheduler_ReleaseFailureDoesNotCountForbidden` | 归还一个失效 token，trigger 是 `TriggerForbidden` | `ErrLeaseLost`；**`forbidden_count` 没有 +1**（说明计数发生在归还**之后**，且失败时整体回滚） |
| B14 | `TestScheduler_ReleaseZeroUntilStoresNull` | 成功归还（`tr.Next=fresh`，`Until` 零值） | DB 里 `status_until` 是 **NULL**（**直接查 `st.db`**，`pool.Account.StatusUntil` 零值也可能是「NULL」或「零时间」，必须查库才分得清） |
| B15 | `TestScheduler_ReleaseCallerThresholdOverridesScheduler` | 归还，`TriggerForbidden`，**调用方在 `params` 里显式给阈值 1**（调度器配的是 3） | `status=banned`（调用方优先，L19）；`forbidden_count == 1` |

**载荷规则类**（修复轮 1 补 —— 这两条钉的是「403 到底会不会封号」）

| # | 测试名 | 场景 | 期望 |
|---|---|---|---|
| D1 | `TestScheduler_ReleaseForbiddenUsesSchedulerSuspectWindow` | 调度器配 `SuspectWindow=2min`（**与状态机兜底的 30 分钟不同**），归还 `TriggerForbidden` | `status=suspect`；`status_until == base+2min`。⚠️ **调度器配的窗口必须与 `DefaultSuspectWindow` 不同** —— 否则「补齐」与「不补齐」行为一样，删掉补齐那两行也不会红 |
| D2 | `TestScheduler_ReleaseForbiddenZeroThresholdOnlyCounts` | 调度器配 `ForbiddenThreshold=0`、账号 `forbidden_count` 起点 **2**，归还 `TriggerForbidden` | `status=suspect`；`forbidden_count == 3`；**不封号**（阈值 0 ⇒ 只累计，L20） |

**续租 / 回收类**

| # | 测试名 | 场景 | 期望 |
|---|---|---|---|
| C1 | `TestScheduler_RenewExtendsExpiry` | 续租 | `ExpiresAt` 往后推 |
| C2 | `TestScheduler_RenewUnknownTokenReturnsLeaseLost` | 续一个错的 token | `ErrLeaseLost` |
| C3 | `TestScheduler_RenewExpiredLeaseRejected` | 租约已过期 | `ErrLeaseLost`（sqlite 的 `RenewLease` 有 `lease_expires_at > now` 守卫） |
| C4 | `TestScheduler_ReclaimReturnsExpiredToFresh` | 回收 | 返回 **1**；账号回 `fresh`；租约字段 NULL |
| C5 | `TestScheduler_ReclaimSkipsLiveLease` | 租约未过期 | 返回 **0**；状态不变 |
| C6 | `TestScheduler_ReclaimZeroNowUsesSchedulerClock` | `now` 零值 | 用调度器时钟回收成功 |

**额外要求**：

- 全部**离线**：用 `sqlite.Open` + 临时目录的 DSN（照抄 `internal/pool/sqlite/sqlite_test.go` 的 `testDSN` 写法），**不碰网络**。
- **不用 `time.Sleep`**：调度器的 `Now` 与 sqlite 的 `WithClock` **都**指向同一个固定 `baseTime`；要「租约已过期」就把时钟往前推。
- 断言要**断具体值**，不要只断「非 nil」。
- ⚠️ **租约字段不在 `pool.Account` 里**（领域模型不含租约）⇒ 要断言 `lease_token`/`lease_expires_at`，
  **必须直接查库**。`internal/pool` 的外部测试包**拿不到 `st.db`**（未导出）⇒
  **B14 与需要查租约字段的用例改用 `pool.Account` 能看到的等价信号，或把该用例放到 Task 1 的 sqlite 包里**。
  （实现者若发现外部包拿不到 `db`，**按下面「实现者的选择权」处理**，并在报告里说明。）

---

## 六、变异自证（**十四条都要自己跑，交不出证据等于没做**）

改完之后**故意把实现改坏，确认对应测试变红，再 `git checkout --` 还原**。每条在报告里贴**真实的 RED 输出**。

| # | 怎么改坏 | 哪个测试必须变红 |
|---|---|---|
| **M1** | `SetStatus` 的 `lease_token` 那行改成 `CASE WHEN ? <> 'in_use' THEN lease_token ELSE lease_token END`（**不清**租约字段；⚠️ **必须保留 `?` 占位符个数**，见下面「为什么占位符个数要紧」） | **S1** |
| **M2** | `SetStatus` 的 `lease_token` 那行改成 `CASE WHEN ? IS NOT NULL THEN NULL ELSE lease_token END`（**总是**清租约字段，连 `in_use` 也清；⚠️ **必须保留 `?` 占位符个数**） | **S2** |
| **M3** | `ReleaseLease` 的 WHERE 去掉 `AND status = 'in_use'`（M94 的修法） | **S3** |
| **M4** | `pickCandidates` 的排序去掉 `used_count`（只按 id 排） | **A4**（⚠️ 靠 A4 的夹具「按 id 排第一的那个不是被用得最少的」才测得出；⚠️ **前提是候选按调度器排好的顺序逐个领**（L21）—— 若把整串候选丢给 `AcquireLease`，存储层会按 id 重排，这个变异就**测不出东西**） |
| **M5** | `Acquire` 里去掉「回收后重试」（撞空就直接返回） | **A8** |
| **M6** | `Release` 里把 `ReleaseLease` 与 `SetStatus` 的**顺序调换**（先 `SetStatus` 后 `ReleaseLease`） | **B3**（归还会因令牌被清而失败；同一变异会连带 B4/B5/B6/B7 一起变红） |
| **M7** | `Release` 里去掉 `if t.CountForbidden { … }` 那一段 | **B5** |
| **M8** | `Release` 里去掉 `if t.Next != StatusFresh` 的条件（**总是** `SetStatus`） | **B1**（`last_error` 会变成 "ok"） |
| **M9** | `Release` 里忽略 `a.Step` 返回的 `ErrIllegalTransition`（强行继续） | **B12** |
| **M10** | `acquireOnce` 里去掉 `tx.IncrementUsed` | **A3** |
| **M11** | `Release` 里去掉 `if params.Now.IsZero() { params.Now = s.now() }` | **B4**（`status_until` 会用真实时钟，不再等于 `base+90s`） |
| **M12** | `Release` 里去掉「阈值/嫌疑窗口由调度器补齐」那两行 | **B6**（阈值退化成 0 ⇒ 不封号，账号停在 `suspect` 而不是 `banned`） |
| **M13** | `Release` 里**只**去掉「嫌疑窗口由调度器补齐」那两行（`params.SuspectWindow <= 0` ⇒ `s.suspectWindow`） | **D1**（`status_until` 退回状态机兜底的 30 分钟，而不是调度器配的 2 分钟） |
| **M14** | `Release` 里把「阈值 0 时不封号」改成**编一个阈值 1**（`params.ForbiddenThreshold = 1`）⇒ 403 一次就封号 | **D2**（`Next = "banned"`，而阈值 0 应当只落 `suspect`） |

> ⚠️ **M14 不能写成「删掉阈值补齐那两行」** —— D2 的调度器阈值**就是 0**，
> 删掉补齐 ⇒ `params.ForbiddenThreshold` 仍是 0 ⇒ **行为完全一样**（恒等变换）
> ⇒ **这条变异在数学上不可能让 D2 变红**。
> 要证的是「**调度器不许自己编阈值**」，所以变异得落在「编阈值」那一侧。（2026-12-02 实施者实测发现）

**临时探针跑完立刻 `git checkout --` 还原**，还原后 `go test ./internal/pool/... -count=1` 必须仍然全绿。

> ⚠️ **不要提交任何故意改坏的代码。**
> ⚠️ **M1~M3 改的是 `internal/pool/sqlite/sqlite.go`**，还原要 `git checkout -- internal/pool/sqlite/sqlite.go`。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

| 卡 | 义务 |
|---|---|
| **P3-5**（批量导入） | 导入的号必须是 `fresh` 且 `status_until` 为 NULL；`used_count` 从 0 起；`device_id`/`session_id` 的规则见 P3-5 卡片已有的「必须保证」一节 |
| **P3-6**（额度巡检） | 把**到期**的账号改回 `fresh`：用状态机的 `TriggerTimeElapsed`（P3-3 的迁移表里 `cooldown`/`quota_exhausted`/`suspect` 都有这一格）。⚠️ 零值 `status_until` 会被判成「已到期」⇒ 巡检捞它回来是对的 |
| **P3-8**（错误分级） | 把 `imgapi.Error` 映射成 `pool.Trigger`，然后调 `Scheduler.Release(ctx, lease, trigger, params)` 归还。**映射是 P3-8 的活，本卡不 import imgapi** |
| **P3-9**（403 阈值） | 阈值通过 `SchedulerOptions.ForbiddenThreshold` 配进去（`<= 0` ⇒ 不封号只累计）；**403 的状态与计数由本卡一次归还搞定**，不需要两步 |
| **P3-10**（额度恢复） | 额度到期回池用 `TriggerTimeElapsed` + `quota_exhausted` 的 `status_until`（**别自己另存一个恢复时间**） |
| **P4-1**（网关） | ① 后台定时回收器归 P4（谁拥有进程生命周期谁起定时器）；② **持有者必须在 TTL 内 `Renew`** —— 否则号会被回收并被别人领走；③ 网关层把「策略拒绝 ⇒ 对外 400、不换号」与「账号状态」分开处理；④ ⚠️ `Scheduler.Acquire` 撞空时的兜底回收是**全池范围**且**发生在事务外**（会把与本次请求无关的过期号也刷回 `fresh`）⇒ **P4 决定**是改成「只回收候选集合内」还是挪进定时器（账本 **M137**）；⑤ 归还时传的 `Lease` **必须来自同一次 `Acquire`** —— 调度层不校验 `lease.Account.ID` 与 `lease.Token` 是否同一对（账本 **M136**） |

---

## Global Constraints

（这些约束对**每一个 task** 都生效，逐字适用）

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里**不出现**真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test@example.com`、`test-access-token`）。
- **测试全部离线。** 本卡用 `sqlite.Open` + 临时目录的假库，**不碰网络** ——
  本卡**不需要** `httptest`（没有 HTTP 参与），但同样**不许**访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **错误信息里不回显凭据。** 错误文本里**只能出现 id 与状态名**，**绝不能出现邮箱**（邮箱是凭据的一半，见 `sqlite.go` 里既有的注释）。
- **注释与文档用中文**，代码标识符用英文；注释说「**为什么**」。
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来 —— **那不是缺陷**。判断格式用 `git show :<file> | gofmt -d`（无输出 = 干净）。**不要对全仓库跑 `gofmt -w`**。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **本卡额外要求**：`CGO_ENABLED=0 go build ./...` 也必须通过。
- **提交用显式路径**，**不要** `git add -A` / `git add .`。

---

### Task 1: 存储层的 M82 / M94（`internal/pool/sqlite/sqlite.go` + `sqlite_test.go`）

**Files:**
- Modify: `internal/pool/sqlite/sqlite.go`（`SetStatus` 的 UPDATE、`ReleaseLease` 的 WHERE）
- Modify: `internal/pool/sqlite/sqlite_test.go`（加 S1~S5）

**Interfaces:**
- Consumes: `pool.Status`、`pool.ErrLeaseLost`（P3-1 已有）
- Produces: **无新导出符号** —— 只改两个方法的 SQL。**`pool.Store` 接口一个字都不改。**

- [ ] **Step 1: 写失败的测试**

按上面「五、测试用例表」的 **S1~S5** 写进 `internal/pool/sqlite/sqlite_test.go`（包名 `sqlite`，复用文件里已有的 `newStore`/`newStoreClocked`/`insertFresh` 辅助函数）。

- [ ] **Step 2: 跑测试确认失败**

```bash
go test ./internal/pool/sqlite/ -run 'TestSetStatus_LeavingInUseClearsLease|TestSetStatus_ToInUseKeepsLease|TestReleaseLease_FromNonInUseStatusIsRejected|TestReleaseLease_FromFreshAccountIsRejected|TestSetStatus_ReasonStillRecorded' -count=1
```

Expected: **S1 / S3 失败**（S3 现在会把 `suspect` 洗回 `fresh`；S1 现在不清租约字段），**S2 / S4 / S5 通过**。
（⚠️ **S2 在旧实现下本来就绿** —— 旧实现根本不动租约字段。它是 **M2 的回归护栏**，不是「应该先红」的测试。
  —— 2026-12-02 实施者实测发现：brief 原先写「S1/S2/S3 失败」是**协调方的措辞错误**，已订正。）

- [ ] **Step 3: 改 `SetStatus`（M82）**

按上面「四、API 全文」里 `SetStatus` 的 SQL 改（加两个 CASE 表达式，参数多传两次 `string(st)`）。

- [ ] **Step 4: 改 `ReleaseLease`（M94）**

WHERE 后面加 `AND status = 'in_use'`。

- [ ] **Step 5: 跑测试确认通过**

```bash
go test ./internal/pool/... -count=1
```

Expected: 全绿。**既有 48 条 sqlite 测试不能受影响**（它们都先领用再归还，状态是 `in_use` ✓）。

- [ ] **Step 6: 跑 M1 / M2 / M3 三条变异**

每条贴真实 RED 输出，然后 `git checkout -- internal/pool/sqlite/sqlite.go` 还原。

- [ ] **Step 7: 提交**

```bash
git add internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go
git commit -m "fix(pool): SetStatus 离开 in_use 清租约字段,ReleaseLease 只认 in_use"
```

末尾加：

```
Co-Authored-By: Claude Code <noreply@anthropic.com>
```

---

### Task 2: 单节点调度器（`internal/pool/lease.go` + `internal/pool/lease_test.go`）

**Files:**
- Create: `internal/pool/lease.go`
- Create: `internal/pool/lease_test.go`（**包名 `pool_test`**）

**Interfaces:**
- Consumes: `pool.Store`（P3-1）、`pool.Trigger`/`pool.Params`/`pool.Transition`/`Account.Step`（P3-3）、`pool.DefaultLeaseTTL`/`pool.DefaultSuspectWindow`
- Produces:
  - `type Scheduler struct`
  - `type SchedulerOptions struct { TTL; ForbiddenThreshold; SuspectWindow; MaxCandidates; Now }`
  - `func NewScheduler(store Store, opts SchedulerOptions) *Scheduler`
  - `func (s *Scheduler) Acquire(ctx context.Context, candidates []int64) (Lease, error)`
  - `func (s *Scheduler) Release(ctx context.Context, lease Lease, trigger Trigger, params Params) (Transition, error)`
  - `func (s *Scheduler) Renew(ctx context.Context, token string, ttl time.Duration) (Lease, error)`
  - `func (s *Scheduler) Reclaim(ctx context.Context, now time.Time) (int64, error)`

- [ ] **Step 1: 写失败的测试**

按上面「五、测试用例表」的 **A1~A12 / B1~B15 / C1~C6 / D1~D2**（共 35 条）写 `internal/pool/lease_test.go`，**包名 `pool_test`**。

⚠️ **需要查 `lease_token`/`lease_expires_at` 的用例**：外部测试包拿不到 `sqlite.Store` 的未导出 `db` 字段。
**实现者的选择权**（两条路，选一条并在报告里说明）：
① 把该用例挪到 `internal/pool/sqlite/sqlite_test.go`（包 `sqlite`，能直接查 `st.db`）；
② 在外部测试包里用 `database/sql` **另开一个连接**查同一个库文件（DSN 是文件路径，能开）—— 记得 `db.SetMaxOpenConns(1)` 不适用于这条只读连接。
**推荐 ①**（更简单、也更接近「打真实代码」）。

- [ ] **Step 2: 跑测试确认失败**

```bash
go test ./internal/pool/ -run 'TestScheduler_' -count=1
```

Expected: **编译失败** —— `NewScheduler undefined`、`Scheduler undefined`。

- [ ] **Step 3: 实现 `internal/pool/lease.go`**

按上面「四、API 全文」照抄。

- [ ] **Step 4: 跑测试确认通过**

```bash
go test ./internal/pool/... -count=1
```

Expected: 全绿（`internal/pool` 的测试数 = 57（原有）+ 33（新增）= **90** 条左右，
`internal/pool/sqlite` = 41 + 5 = **46** 条）。

- [ ] **Step 5: 跑 M4~M12 九条变异**

每条贴真实 RED 输出，然后 `git checkout -- internal/pool/lease.go` 还原。

- [ ] **Step 6: 提交**

```bash
git add internal/pool/lease.go internal/pool/lease_test.go
git commit -m "feat(pool): 单节点取号/归还调度器(最少使用轮换 + 状态机落地)"
```

末尾加：

```
Co-Authored-By: Claude Code <noreply@anthropic.com>
```

---

## 明确**不做**的事（本卡范围外）

- **不改 `pool.Store` 接口** —— 需要的原语接口里全都有（见背景那张表）。
- **不 import `internal/imgapi`** —— 上游错误 → `pool.Trigger` 的映射是 P3-8 的活（P3-3 的决定 D5）。
- **不做后台定时回收器** —— 进程生命周期归 P4（L15）。本卡交付 `Reclaim` 原语 + 取号时的自动兜底。
- **不做分布式锁 / 多节点选号** —— 分布式阶段（P5）的事。
- **不猜额度**（不按 `image_remaining` 过滤候选）—— 额度由 P3-10 标状态（L17）。
- **不做可插拔的选号策略**（最少使用是写死的）—— 需要时再抽接口，别现在就过度设计。
- **不改 `internal/pool/state.go`** —— 状态机已定稿（P3-3 已归档）。
- **不实现手机短信验证码、不碰真实账号**。
