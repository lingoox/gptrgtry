# P3-3 账号状态机（9 态） Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把规格 §5 的 9 个账号状态变成**一张可执行的迁移表** —— 什么信号进来、从哪个状态出发、迁到哪个状态、迁移时要不要顺带释放租约/累计 403 次数，以及**哪些迁移是非法的**。

**Architecture:** 一个**纯函数**状态机，不碰数据库、不碰网络、不 import `internal/imgapi`。输入是「一条账号记录 + 一个触发信号 + 几个参数」，输出是「一个 `Transition`（新状态、解除时间、要不要释放租约、要不要累计 403、原因标签）」。调用方（P3-4 取号/归还、P3-8 错误分级、P3-9 403 阈值、P3-10 额度恢复）拿着 `Transition` 去执行存储层的写操作。

**Tech Stack:** Go 1.25（模块 `gptrgtry`）/ 无新依赖 / 只用 `internal/pool` 已有的 9 态词表（`internal/pool/store.go`）

---

## 背景：这一卡在整条链上的位置

```
P3-1 存储接口 + SQLite   →  P3-2 身份模型(Identity)  →  **P3-3 状态机(本卡)**
                                                          ↓
                          P3-4 取号/归还 → P3-5 批量导入 → P3-6 额度巡检
                          P3-7 动态加载 → P3-8 错误分级 → P3-9 403 阈值 → P3-10 额度恢复
```

**上游信号从哪来（已经做好了，不用重做）**：`internal/imgapi/errors.go` 已经把上游响应分类成 5 个 sentinel：

| sentinel | 含义 | 规格 §5.1 的动作 |
|---|---|---|
| `imgapi.ErrUnauthorized` | HTTP 401 | 换号；后台 refresh 续期 |
| `imgapi.ErrRateLimited` | HTTP 429 | 换号；`cooldown` |
| `imgapi.ErrForbidden` | HTTP 403 | 换号；`suspect` +1，超阈值 `banned` |
| `imgapi.ErrQuotaExhausted` | 正文 = 额度用完 | 换号；`quota_exhausted`（带 `reset_at`） |
| `imgapi.ErrContentPolicy` | 正文 = 策略拒绝 | **不换号**；状态不变 |
| （其它 = 5xx / 网络错） | 临时故障 | 换号；状态不变 |

`imgapi.Error` 还带 `RetryAfter`（429 用）、`ResetAt`（额度用完用）、`Status`、`Message`（**已脱敏**）。

⚠️ **本卡不 import `internal/imgapi`**（P3-2 的决定 D5：imgapi 是协议客户端，是账号池的**消费者**不是依赖）。
⇒ 本卡定义**自己的触发词表**（`pool.Trigger`），P3-8 的 `internal/pool/errors.go` 负责把
`imgapi.Error` 映射成 `pool.Trigger`。**映射是 P3-8 的活，不是本卡的。**

---

## 一、状态与它们的离开条件（9 态，词表已存在，不要重定义）

`internal/pool/store.go` 已经定义好了 9 个常量与 `Status.Valid()`。**本卡直接用，不要另建一套。**

| 状态 | 含义 | 谁能领用 | 自动恢复条件 |
|---|---|---|---|
| `fresh` | 可用 | ✅ | — |
| `in_use` | 持有租约，处理请求中 | ❌（已被领走） | 请求结束 / 租约超时 |
| `cooldown` | 收到 429，短冷却 | ❌ | `status_until` 到期 → `fresh` |
| `quota_exhausted` | 生图额度用完 | ❌ | `status_until`（= `reset_at`）到期 → `fresh` |
| `need_refresh` | 401，待续期 | ❌ | refresh 成功 → `fresh`；失败 → `dead` |
| `suspect` | 403 累计中 | ❌ | `status_until`（= 嫌疑窗口）到期 → `fresh`（**403 次数保留**） |
| `banned` | 被封禁 | ❌ | **人工**解禁 → `fresh` |
| `dead` | 明确不可用（refresh 失败） | ❌ | **人工**处理 → `fresh` |
| `disabled` | 人工禁用 | ❌ | **人工**启用 → `fresh` |

**三条贯穿全局的规则**（本卡的全部合法性都从这三条推出来）：

- **R1 · 只有 `fresh` 能被领用。** 其余 8 态一律不可领用。
- **R2 · 只有 `fresh` 与 `in_use` 能收到「请求结果类」信号**
  （成功 / 401 / 429 / 403 / 额度用完 / 策略拒绝 / 临时故障）。
  其余状态收到这些信号 = **非法迁移**（返回 `ErrIllegalTransition`）。
  ⇒ 现实依据：账号不在池子里 ⇒ 不会有请求打到它 ⇒ 不可能有请求结果。
- **R3 · 终态吸收一切上游信号**：`banned` / `dead` / `disabled` 收到任何请求结果类信号 ⇒ **原地不动**（不是错误）。
  它们只会被**人工**触发改变。

---

## 二、`suspect` 为什么要带窗口（这是本卡的一个明确决定）

规格 §5 只说 `suspect` 的离开条件是「未超阈值 → `fresh`；超阈值 → `banned`」，**没说什么时候离开**。
本卡定成：**`suspect` 带一个 `status_until`（嫌疑窗口），到期自动回 `fresh`，`forbidden_count` 原样保留。**

**为什么这么定**：

1. **不设窗口 ⇒ 一次 403 就永久下架这个号** ⇒ 403 计数永远涨不到阈值 ⇒
   规格里「累计到阈值才封」这个机制**整个失效**。所以必须有自动回到 `fresh` 的路。
2. **回到 `fresh` 时不清 `forbidden_count`** ⇒ 计数跨「`suspect` → `fresh` → 再 403」**继续累计** ✓
   （计数本来就存在独立的列 `forbidden_count` 里，与状态无关 —— 规格 §12.2）。
3. **窗口期把账号踢出池子** ⇒ 刚被 403 的号不会立刻再被打一次。
   代价是池子可能短暂变小 —— 这是容量问题，不是正确性问题。

**窗口多长**：默认 **30 分钟**，但它是 `Params.SuspectWindow` 参数，调用方（P3-9）可以配。
**阈值语义**：`forbidden_count + 1 >= 阈值` ⇒ 直接 `banned`（**第 N 次 403 就封**，阈值 = 允许的 403 次数上限）。
阈值由 `Params.ForbiddenThreshold` 给，**本卡不写死默认**（P3-9 负责配；本卡的测试自己传值）。

---

## 三、关键决定（本卡已拍板，实施者照做）

| 决定 | 内容 | 理由 |
|---|---|---|
| **S1** | 状态机是**纯函数**：`func (a Account) Step(t Trigger, p Params) (Transition, error)` | 不碰数据库、不碰网络 ⇒ 可穷举、可单测；调用方负责执行写操作 |
| **S2** | 输入用 **`Account` + `Trigger` + `Params`**，不是 `(Status, Trigger)` | 迁移要用到**当前账号的 `status_until`**（判断冷却到期没）与 **`forbidden_count`**（判断要不要封）—— 这两个字段都在 `Account` 上 |
| **S3** | 本卡**自己定义** `pool.Trigger` 词表，**不 import `internal/imgapi`** | 保持 D5；映射 imgapi 错误 → Trigger 是 **P3-8** 的活（`internal/pool/errors.go`） |
| **S4** | `Transition` 带 `ReleaseLease bool` | 规则：**账号当前是 `in_use` ⇒ 这次迁移必须同时释放租约**。否则租约悬空（M82 的病根）。调用方据此决定要不要调 `ReleaseLease` |
| **S5** | `Transition` 带 `CountForbidden bool` | 403 迁移要顺带 `+1`，**且必须与状态变更在同一个事务里**（P3-1 的 `WithTx` 就是为此准备的） |
| **S6** | **`ReleaseLease` 必须只允许从 `in_use` 迁出**（⇒ 落地 **M94**） | 决定「先标 suspect 再归还」这个顺序是否安全。见下方「四、三处拍板」 |
| **S7** | **`SetStatus` 离开 `in_use` 时必须清租约字段**（⇒ 落地 **M82**） | 任何把账号从「被持有」改成「不被持有」的路径，都必须同时结束租约。⇒ 迟到的归还（旧令牌）**匹配不到** ⇒ 天然防覆盖 |
| **S8** | **`ReleaseLease` 不校验租约是否过期**（⇒ **M93 明确不做**） | 见下方「四、三处拍板」 |
| **S9** | 非法迁移返回哨兵 **`pool.ErrIllegalTransition`** | 与 `ErrNotFound` / `ErrLeaseLost` 同风格；调用方用 `errors.Is` 判断 |
| **S10** | `Transition.Reason` 是**短标签**（如 `"http_403"`），不是上游原文 | 上游原文可能带凭据 ⇒ **凭据只走 env/CLI，错误文本不回显**。需要细节由调用方自己脱敏后放进 `last_error` |
| **S11** | `cooldown` 的时长用上游的 `RetryAfter`；**上游没给就用 60 秒**（`DefaultCooldown`） | 上游没给 `Retry-After` 时必须有个兜底，否则号会被立刻拉起来再失败 |
| **S12** | `quota_exhausted` 的时长用上游的 `ResetAt`；**解析不出来就用 6 小时**（`DefaultQuotaCooldown`） | 规格 §5.2 第 3 条原文：「都没有 → 保守冷却（比如 6 小时）」 |

---

## 四、三处拍板（M82 / M93 / M94 —— P3-1 收尾时带过来的）

P3-1 归档时发现三处**存储原语互相打架**的地方。P3-3 归档时必须给出结论，否则 P3-9 会踩。

### M82 · `SetStatus` 离开 `in_use` 时要不要清租约字段？

**结论：要清（决定 S7）。**

- 状态机规定「`in_use` 的离开条件 = 请求结束 / 租约超时」——
  **任何离开 `in_use` 的路径都必须同时结束租约**，否则租约字段悬空。
- 清掉之后，**迟到的归还（持旧令牌）匹配不到任何行** ⇒ 返回 `ErrLeaseLost` ⇒
  **覆盖不了上层刚写下的状态**（比如 `suspect`）。
- 实现口径：`SetStatus` 把状态改成**非 `in_use`** 时，一并把 `lease_token`/`lease_expires_at` 置 NULL；
  改成 `in_use` 时不动它们（`SetStatus` 本来也不该用来置 `in_use` —— 领用走 `AcquireLease`）。

### M93 · `ReleaseLease` 要不要校验租约是否过期？

**结论：不校验（决定 S8）。**

- 前提是 S6（只允许从 `in_use` 迁出）**已经落地**。
- 租约过期但**还没被回收**时：状态仍是 `in_use`、令牌仍匹配 ⇒ 迟到的归还**成功**。
  这是**安全的**：过期不等于被别人领走（别人要领它得先 `ReclaimExpiredLeases` 把状态改成 `fresh`，
  而那时令牌已被清空 ⇒ 归还会因令牌不匹配而失败 ⇒ ABA 防护仍然成立）。
- 加上过期校验会带来一个**更糟**的后果：一个**合法但很慢**的请求（超过 TTL）归还时会失败，
  账号只能等 `ReclaimExpiredLeases` 才回池 ⇒ 白白浪费一个可用号。
- ⇒ **慢请求的正确解法是续租**（`RenewLease` 已经在接口里），不是拒绝归还。

### M94 · `ReleaseLease` 要不要只允许从 `in_use` 迁出？

**结论：要（决定 S6）。**

- 这是 M94 的真正修法。加上 `AND status = 'in_use'` 之后：
  「403 → 标 suspect → 归还」这条**正常流程**里，归还那一步**匹配不到行** ⇒
  返回 `ErrLeaseLost` ⇒ **`suspect` 不会被洗回 `fresh`** ✓
- 加上 S7（`SetStatus` 清租约）之后是**双保险**：两条路径都堵住了。
- 顺带：`ReclaimExpiredLeases` 回收时把状态改成 `fresh` ⇒ 之后的迟到归还同样匹配不到 ⇒ 一致。

### 落地在哪个卡？

**本卡（P3-3）只做状态机本体，不改存储层。** S6 / S7 的**存储层改动落到 P3-4**（取号/归还，本卡的下游）——
它才是真正调用 `ReleaseLease` / `SetStatus` 的地方。

⇒ **P3-4 卡片已同步写入这两条义务**（见「九、交给下游的义务」）。

---

## 五、迁移表（**实现必须与这张表逐条一致**）

`current` × `trigger` → `Next` / `Until` / `CountForbidden` / `ReleaseLease` / `Reason`

**「请求结果类」信号**（R2：只在 `fresh` / `in_use` 合法；R3：终态原地不动）

| current | trigger | Next | Until | CountForbidden | ReleaseLease | Reason |
|---|---|---|---|---|---|---|
| `fresh` | Leased | `in_use` | — | ❌ | ❌ | `leased` |
| `fresh` / `in_use` | Success | `fresh` | — | ❌ | 仅 `in_use` | `ok` |
| `fresh` / `in_use` | Unauthorized | `need_refresh` | — | ❌ | 仅 `in_use` | `http_401` |
| `fresh` / `in_use` | RateLimited | `cooldown` | now + `RetryAfter`（0 ⇒ 60s） | ❌ | 仅 `in_use` | `http_429` |
| `fresh` / `in_use` | Forbidden | `suspect` **或** `banned` | now + `SuspectWindow`（`banned` 时不设） | ✅ | 仅 `in_use` | `http_403` |
| `fresh` / `in_use` | QuotaExhausted | `quota_exhausted` | `ResetAt`（零值 ⇒ now + 6h） | ❌ | 仅 `in_use` | `quota_exhausted` |
| `fresh` / `in_use` | ContentPolicy | `fresh`（**状态不变**） | — | ❌ | 仅 `in_use` | `content_policy` |
| `fresh` / `in_use` | Transient | `fresh`（**状态不变**） | — | ❌ | 仅 `in_use` | `transient` |

> **策略拒绝（ContentPolicy）为什么迁到 `fresh`**：策略拒绝是**调用方的锅**，账号本身没问题 ⇒
> 账号必须**回到可用状态**。规格 §5.1 说「不换号」—— 那是**网关层**的行为（不切号、直接把 400 返回给调用方），
> 不是账号状态的语义。**这两件事不要混。**
>
> ⚠️ **策略拒绝绝不进 403 计数**（规格 §4.2 原文：「否则一句违禁 prompt 会把好账号烧掉」）。
> ⇒ `TriggerContentPolicy` 的 `CountForbidden` **恒为 `false`**（T14 断言这一点）。

**「403 的两种结果」**（本表唯一有分支的一条）：

```
count = a.ForbiddenCount + 1
if Params.ForbiddenThreshold > 0 && count >= Params.ForbiddenThreshold:
    Next = banned, Until = 零值, CountForbidden = true
else:
    Next = suspect, Until = now + Params.SuspectWindow（0 ⇒ DefaultSuspectWindow）, CountForbidden = true
```

⚠️ `ForbiddenThreshold <= 0` 的含义 = **「不封号，只累计」**（`suspect` 一直挂着，到期回 `fresh`）。

**「时间类」信号**

| current | trigger | 条件 | Next | Reason |
|---|---|---|---|---|
| `cooldown` | TimeElapsed | `until` 零值 **或** `until <= now` | `fresh` | `cooldown_done` |
| `cooldown` | TimeElapsed | `until > now` | `cooldown`（**不变**） | `cooldown_not_elapsed` |
| `quota_exhausted` | TimeElapsed | `until` 零值 **或** `until <= now` | `fresh` | `quota_ready` |
| `quota_exhausted` | TimeElapsed | `until > now` | `quota_exhausted`（不变） | `quota_not_ready` |
| `suspect` | TimeElapsed | `until` 零值 **或** `until <= now` | `fresh`（**`forbidden_count` 保留**） | `suspect_expired` |
| `suspect` | TimeElapsed | `until > now` | `suspect`（不变） | `suspect_not_expired` |

> ⚠️ **裁定（2026-12-02，任务评审提请协调方拍板）**：
> **`status_until` 是零值 ⇒ 视为「已经到期」⇒ 立刻回 `fresh`。**
>
> 为什么这么定：
> 零值只可能出现在两种情况 —— ① 撕裂写 / 历史脏数据；② 调用方把「不限时」写成了零时间。
> 若按另一种读法（零值 ⇒ 未到期 ⇒ 停在 `cooldown`），一个 `status='cooldown'` 但
> `status_until` 为 NULL 的号会**永远不会被自动恢复路径捞回池** ⇒ **容量永久损失**。
> 而「提前回池」的最坏代价只是**多失败一次请求**。
> ⇒ **宁可多失败一次，不要永久少一个号。**
>
> ⚠️ 正常路径不会产生零值：进 `cooldown` / `quota_exhausted` / `suspect` 时 `Until` 一定非零。
> （`Transition.Until` 零值 ⇒ 调用方把 `status_until` 写成 NULL —— 这条义务在 [P3-4](tasks/P3-4.md) 卡片里。）

**「续期类」信号**

| current | trigger | Next | Reason |
|---|---|---|---|
| `need_refresh` | RefreshSucceeded | `fresh` | `refresh_ok` |
| `need_refresh` | RefreshFailed | `dead` | `refresh_failed` |

**「人工类」信号**

| current | trigger | Next | Reason |
|---|---|---|---|
| `disabled` | ManualEnable | `fresh` | `manual_enable` |
| `banned` | ManualEnable | `fresh` | `manual_unban` |
| `dead` | ManualEnable | `fresh` | `manual_revive` |
| 任意非终态 | ManualDisable | `disabled` | `manual_disable` |

> `ManualDisable` 的 `ReleaseLease`：当前是 `in_use` ⇒ **必须释放**（规则 S4）。
> 其余迁移里 `RefreshSucceeded`/`RefreshFailed`/`ManualEnable`/`TimeElapsed` 都**不可能**从 `in_use` 出发
> （那些状态下 `in_use` 都是非法迁移），所以它们的 `ReleaseLease` 恒为 `false`。

**非法迁移**（返回 `pool.ErrIllegalTransition`）—— **逐状态穷举，漏一格就是漏洞**：

| current | 非法收到的 trigger |
|---|---|
| `fresh` | `RefreshSucceeded` / `RefreshFailed` / `TimeElapsed` / `ManualEnable` |
| `in_use` | `RefreshSucceeded` / `RefreshFailed` / `TimeElapsed` / `ManualEnable` / `Leased` |
| `need_refresh` | 任何**请求结果类**信号 / `TimeElapsed` / `ManualEnable` / `Leased` |
| `cooldown` | 任何**请求结果类**信号 / `RefreshSucceeded` / `RefreshFailed` / `ManualEnable` / `Leased` |
| `quota_exhausted` | 同 `cooldown` |
| `suspect` | 同 `cooldown` |
| `banned` | `TimeElapsed` / `RefreshSucceeded` / `RefreshFailed` / `ManualDisable` / `Leased` |
| `dead` | 同 `banned` |
| `disabled` | 同 `banned` |

⚠️ **`Leased` 只有 `fresh` 合法**（R1）—— 一个号不能被领两次。
（实现对**任何**非 `fresh` 状态都判非法，比这张表更严；表里逐行写全是为了让下游看得懂。）

**两条人工触发的边界**（别搞混）：

- `ManualEnable` **只接受** `disabled` / `banned` / `dead` 三种 current ——
  给一个「等续期」(`need_refresh`) 或「在冷却」的号发人工启用**没有意义** ⇒ 非法。
- `ManualDisable` 接受**任何非终态**（含 `in_use`，此时必须释放租约），
  但**拒绝**已经是终态的 `banned` / `dead` / `disabled`（没得再禁）⇒ 非法。

⚠️ 终态收到**请求结果类**信号**不是**非法 —— 那是 R3 的**吸收**（原地不动）。

**终态吸收**（R3）：`banned` / `dead` / `disabled` 收到任何**请求结果类**信号 ⇒ **原地不动**（`Next = current`，
`ReleaseLease = false`，`Reason` 记 `terminal_ignored`）。**不是错误。**

⚠️ **`banned` 收到 `ManualEnable` → `fresh`**（人工解禁）；但 `banned` 的 `forbidden_count` **保留**
（它记录了这个号被封的原因，别清）。

---

## 六、API 全文（照抄）

新建 `internal/pool/state.go`：

```go
package pool

import (
	"errors"
	"time"
)

// ErrIllegalTransition 是不合法的状态迁移。
var ErrIllegalTransition = errors.New("不合法的状态迁移")

// Trigger 是驱动状态机的事件。
//
// ⚠️ 这是**本包自己的**词表,**不是** internal/imgapi 的错误 sentinel。
// 把上游错误映射成 Trigger 是 P3-8 的活(internal/pool/errors.go)。
// 这样本包不依赖 imgapi(imgapi 是协议客户端,是账号池的消费者不是依赖)。
type Trigger int

const (
	// TriggerLeased 账号被领用(fresh → in_use)。
	TriggerLeased Trigger = iota
	// TriggerSuccess 请求成功。
	TriggerSuccess
	// TriggerUnauthorized 上游 401 —— token 失效,待续期。
	TriggerUnauthorized
	// TriggerRateLimited 上游 429 —— 短冷却。
	TriggerRateLimited
	// TriggerForbidden 上游 403 —— 账号侧被拒,累计次数。
	TriggerForbidden
	// TriggerQuotaExhausted 正文 = 生图额度用完。
	TriggerQuotaExhausted
	// TriggerContentPolicy 正文 = 内容策略拒绝 —— **调用方的锅,账号没问题**。
	TriggerContentPolicy
	// TriggerTransient 5xx / 网络错 —— 换号,但账号本身没问题。
	TriggerTransient
	// TriggerRefreshSucceeded refresh 续期成功。
	TriggerRefreshSucceeded
	// TriggerRefreshFailed refresh 续期失败。
	TriggerRefreshFailed
	// TriggerTimeElapsed 状态自带的时间到期了。
	TriggerTimeElapsed
	// TriggerManualEnable 人工启用/解禁/复活。
	TriggerManualEnable
	// TriggerManualDisable 人工禁用。
	TriggerManualDisable
)

// String 给 Trigger 一个短名字,便于日志与测试输出。
func (t Trigger) String() string {
	switch t {
	case TriggerLeased:
		return "leased"
	case TriggerSuccess:
		return "success"
	case TriggerUnauthorized:
		return "unauthorized"
	case TriggerRateLimited:
		return "rate_limited"
	case TriggerForbidden:
		return "forbidden"
	case TriggerQuotaExhausted:
		return "quota_exhausted"
	case TriggerContentPolicy:
		return "content_policy"
	case TriggerTransient:
		return "transient"
	case TriggerRefreshSucceeded:
		return "refresh_succeeded"
	case TriggerRefreshFailed:
		return "refresh_failed"
	case TriggerTimeElapsed:
		return "time_elapsed"
	case TriggerManualEnable:
		return "manual_enable"
	case TriggerManualDisable:
		return "manual_disable"
	}
	return "unknown"
}

// 默认时长。
const (
	// DefaultCooldown 是 429 冷却的兜底时长(上游没给 Retry-After 时用)。
	DefaultCooldown = 60 * time.Second
	// DefaultQuotaCooldown 是额度恢复时间解析不出来时的兜底冷却。
	// ⚠️ 规格 §5.2 第 3 条:「都没有 → 保守冷却(比如 6 小时)」。
	DefaultQuotaCooldown = 6 * time.Hour
	// DefaultSuspectWindow 是 403 嫌疑窗口的兜底时长。
	DefaultSuspectWindow = 30 * time.Minute
)

// Params 是做一次迁移需要的外部参数。
type Params struct {
	// Now 是「现在」。零值 ⇒ 用 time.Now()。
	Now time.Time
	// RetryAfter 是上游建议的冷却时长(429 用)。零值 ⇒ DefaultCooldown。
	RetryAfter time.Duration
	// ResetAt 是额度恢复时刻(额度用完用)。零值 ⇒ Now + DefaultQuotaCooldown。
	ResetAt time.Time
	// ForbiddenThreshold 是 403 次数阈值。
	// ⚠️ **<= 0 表示「不封号,只累计」** —— suspect 一直挂着,到期回 fresh。
	ForbiddenThreshold int
	// SuspectWindow 是嫌疑窗口。零值 ⇒ DefaultSuspectWindow。
	SuspectWindow time.Duration
}

// Transition 是一次迁移的结果。
//
// ⚠️ 它是**纯数据**:调用方拿着它去执行存储层的写操作。
// 本包不碰数据库。
type Transition struct {
	// Next 是迁移后的状态。
	Next Status
	// Until 是新状态的解除时间(零值 = 不限时)。
	Until time.Time
	// CountForbidden 表示这次迁移要顺带把 forbidden_count +1。
	//
	// ⚠️ 必须与状态变更在**同一个事务**里(P3-1 的 WithTx 就是为此准备的),
	//    否则进程死在中间 ⇒ 次数涨了但状态没改。
	CountForbidden bool
	// ReleaseLease 表示这次迁移要顺带释放租约。
	//
	// ⚠️ 规则:**当前是 in_use ⇒ 必须释放**。否则租约字段悬空。
	ReleaseLease bool
	// Reason 是短标签(如 "http_403"),**不是上游原文**。
	//
	// ⚠️ 上游原文可能带 token/cookie/邮箱 —— 凭据绝不能进错误文本。
	Reason string
}

// Step 算出从账号当前状态出发、遇到某个触发信号之后的迁移。
//
// ⚠️ 这是**纯函数**:不读数据库、不改数据库、不发网络请求。
// 调用方负责把 Transition 执行到存储层。
func (a Account) Step(t Trigger, p Params) (Transition, error) {
	now := p.Now
	if now.IsZero() {
		now = time.Now()
	}
	switch t {
	case TriggerLeased:
		if a.Status != StatusFresh {
			return Transition{}, ErrIllegalTransition
		}
		return Transition{Next: StatusInUse, Reason: "leased"}, nil
	case TriggerSuccess, TriggerUnauthorized, TriggerRateLimited,
		TriggerForbidden, TriggerQuotaExhausted, TriggerContentPolicy, TriggerTransient:
		return a.stepRequestOutcome(t, now, p)
	case TriggerRefreshSucceeded:
		if a.Status != StatusNeedRefresh {
			return Transition{}, ErrIllegalTransition
		}
		return Transition{Next: StatusFresh, Reason: "refresh_ok"}, nil
	case TriggerRefreshFailed:
		if a.Status != StatusNeedRefresh {
			return Transition{}, ErrIllegalTransition
		}
		return Transition{Next: StatusDead, Reason: "refresh_failed"}, nil
	case TriggerTimeElapsed:
		return a.stepTimeElapsed(now)
	case TriggerManualEnable:
		// ⚠️ 三种人工恢复给**不同的 Reason** —— 解禁 / 复活 / 启用是三件事,
		//    日志里要能分辨是哪一种。
		switch a.Status {
		case StatusDisabled:
			return Transition{Next: StatusFresh, Reason: "manual_enable"}, nil
		case StatusBanned:
			return Transition{Next: StatusFresh, Reason: "manual_unban"}, nil
		case StatusDead:
			return Transition{Next: StatusFresh, Reason: "manual_revive"}, nil
		}
		return Transition{}, ErrIllegalTransition
	case TriggerManualDisable:
		switch a.Status {
		case StatusBanned, StatusDead, StatusDisabled:
			return Transition{}, ErrIllegalTransition
		}
		// ⚠️ in_use → disabled 同样要释放租约(规则:离开 in_use 必须结束租约)。
		return Transition{Next: StatusDisabled, ReleaseLease: a.Status == StatusInUse, Reason: "manual_disable"}, nil
	}
	return Transition{}, ErrIllegalTransition
}
```

**加上两个私有辅助函数**（照这张表的逻辑写，注释说清「为什么」）：

```go
// stepRequestOutcome 处理「请求结果类」信号。
func (a Account) stepRequestOutcome(t Trigger, now time.Time, p Params) (Transition, error) {
	// R3:终态吸收一切上游信号 —— 原地不动,不是错误。
	switch a.Status {
	case StatusBanned, StatusDead, StatusDisabled:
		return Transition{Next: a.Status, Reason: "terminal_ignored"}, nil
	}
	// R2:只有 fresh 与 in_use 能收到请求结果类信号。
	if a.Status != StatusFresh && a.Status != StatusInUse {
		return Transition{}, ErrIllegalTransition
	}
	release := a.Status == StatusInUse
	tr := Transition{ReleaseLease: release}
	switch t {
	case TriggerSuccess:
		tr.Next = StatusFresh
		tr.Reason = "ok"
	case TriggerUnauthorized:
		tr.Next = StatusNeedRefresh
		tr.Reason = "http_401"
	case TriggerRateLimited:
		d := p.RetryAfter
		if d <= 0 {
			d = DefaultCooldown
		}
		tr.Next = StatusCooldown
		tr.Until = now.Add(d)
		tr.Reason = "http_429"
	case TriggerForbidden:
		count := a.ForbiddenCount + 1
		tr.CountForbidden = true
		tr.Reason = "http_403"
		// 达到阈值 ⇒ 直接封禁;否则进嫌疑窗口。
		if p.ForbiddenThreshold > 0 && count >= p.ForbiddenThreshold {
			tr.Next = StatusBanned
		} else {
			w := p.SuspectWindow
			if w <= 0 {
				w = DefaultSuspectWindow
			}
			tr.Next = StatusSuspect
			tr.Until = now.Add(w)
		}
	case TriggerQuotaExhausted:
		tr.Next = StatusQuotaExhausted
		if p.ResetAt.IsZero() {
			tr.Until = now.Add(DefaultQuotaCooldown)
		} else {
			tr.Until = p.ResetAt
		}
		tr.Reason = "quota_exhausted"
	case TriggerContentPolicy:
		// 策略拒绝是调用方的锅 —— 账号没问题,必须回到可用状态。
		tr.Next = StatusFresh
		tr.Reason = "content_policy"
	case TriggerTransient:
		// 临时故障 —— 账号没问题,回到可用状态。
		tr.Next = StatusFresh
		tr.Reason = "transient"
	}
	return tr, nil
}

// stepTimeElapsed 处理「时间到期」。
func (a Account) stepTimeElapsed(now time.Time) (Transition, error) {
	switch a.Status {
	case StatusCooldown:
		if !a.StatusUntil.IsZero() && a.StatusUntil.After(now) {
			return Transition{Next: StatusCooldown, Until: a.StatusUntil, Reason: "cooldown_not_elapsed"}, nil
		}
		return Transition{Next: StatusFresh, Reason: "cooldown_done"}, nil
	case StatusQuotaExhausted:
		if !a.StatusUntil.IsZero() && a.StatusUntil.After(now) {
			return Transition{Next: StatusQuotaExhausted, Until: a.StatusUntil, Reason: "quota_not_ready"}, nil
		}
		return Transition{Next: StatusFresh, Reason: "quota_ready"}, nil
	case StatusSuspect:
		if !a.StatusUntil.IsZero() && a.StatusUntil.After(now) {
			return Transition{Next: StatusSuspect, Until: a.StatusUntil, Reason: "suspect_not_expired"}, nil
		}
		// ⚠️ forbidden_count **保留** —— 403 次数要跨窗口累计。
		return Transition{Next: StatusFresh, Reason: "suspect_expired"}, nil
	}
	return Transition{}, ErrIllegalTransition
}
```

---

## 七、测试用例表（**逐条都要有**）

新建 `internal/pool/state_test.go`（包名 `pool`）。

| # | 测试名 | 输入 | 期望 |
|---|---|---|---|
| T1 | `TestStep_LeasedFromFresh` | `fresh` + `Leased` | `in_use`；`ReleaseLease=false`；无错误 |
| T2 | `TestStep_LeasedTwiceIsIllegal` | `in_use` + `Leased` | `ErrIllegalTransition` |
| T3 | `TestStep_SuccessFromInUseReleasesLease` | `in_use` + `Success` | `fresh`；`ReleaseLease=true` |
| T4 | `TestStep_SuccessFromFreshKeepsFresh` | `fresh` + `Success` | `fresh`；`ReleaseLease=false` |
| T5 | `TestStep_UnauthorizedGoesNeedRefresh` | `in_use` + `Unauthorized` | `need_refresh`；`ReleaseLease=true`；`Until` 零值 |
| T6 | `TestStep_RateLimitedUsesRetryAfter` | `in_use` + `RateLimited`，`RetryAfter=90s` | `cooldown`；`Until = now+90s` |
| T7 | `TestStep_RateLimitedFallsBackToDefault` | `fresh` + `RateLimited`，`RetryAfter=0` | `cooldown`；`Until = now+60*time.Second`（**断字面值，不断常量**） |
| T8 | `TestStep_ForbiddenCountsAndSuspects` | `in_use`，`ForbiddenCount=0`，阈值 3 + `Forbidden` | `suspect`；`CountForbidden=true`；`Until = now+窗口` |
| T9 | `TestStep_ForbiddenAtThresholdBans` | `in_use`，`ForbiddenCount=2`，阈值 3 + `Forbidden` | **`banned`**；`CountForbidden=true`；`Until` 零值 |
| T10 | `TestStep_ForbiddenOverThresholdBans` | `in_use`，`ForbiddenCount=5`，阈值 3 + `Forbidden` | `banned`；`CountForbidden=true` |
| T11 | `TestStep_ForbiddenWithoutThresholdOnlyCounts` | `ForbiddenThreshold=0` + `SuspectWindow=0` + `Forbidden` | `suspect`；`CountForbidden=true`（**不封**）；`Until = now+30*time.Minute`（**断字面值，不断常量**） |
| T12 | `TestStep_QuotaExhaustedUsesResetAt` | `in_use` + `QuotaExhausted`，`ResetAt=某时刻` | `quota_exhausted`；`Until = ResetAt` |
| T13 | `TestStep_QuotaExhaustedFallsBackToSixHours` | `ResetAt` 零值 | `quota_exhausted`；`Until = now+6*time.Hour`（**断字面值，不断常量**） |
| T14 | `TestStep_ContentPolicyKeepsAccountUsable` | `in_use` + `ContentPolicy` | `fresh`；`ReleaseLease=true`；**不 CountForbidden** |
| T15 | `TestStep_TransientKeepsAccountUsable` | `in_use` + `Transient` | `fresh`；`ReleaseLease=true` |
| T16 | `TestStep_CooldownElapsesToFresh` | `cooldown`，`StatusUntil <= now` + `TimeElapsed` | `fresh` |
| T17 | `TestStep_CooldownNotElapsedStays` | `cooldown`，`StatusUntil > now` + `TimeElapsed` | `cooldown`；`Until` 不变（**不是错误**） |
| T18 | `TestStep_QuotaElapsesToFresh` | `quota_exhausted`，已到期 + `TimeElapsed` | `fresh` |
| T19 | `TestStep_QuotaNotElapsedStays` | `quota_exhausted`，未到期 + `TimeElapsed` | `quota_exhausted`（不变） |
| T20 | `TestStep_SuspectElapsesToFresh` | `suspect`，已到期 + `TimeElapsed` | `fresh`；**`CountForbidden=false`**（计数靠原值保留，不靠这次 +1） |
| T21 | `TestStep_SuspectNotElapsedStays` | `suspect`，未到期 + `TimeElapsed` | `suspect`（不变） |
| T22 | `TestStep_RefreshSucceededToFresh` | `need_refresh` + `RefreshSucceeded` | `fresh` |
| T23 | `TestStep_RefreshFailedToDead` | `need_refresh` + `RefreshFailed` | `dead` |
| T24 | `TestStep_RefreshSucceededOnFreshIsIllegal` | `fresh` + `RefreshSucceeded` | `ErrIllegalTransition` |
| T25 | `TestStep_RequestOutcomeOnCooldownIsIllegal` | `cooldown` + `Success` | `ErrIllegalTransition`（R2） |
| T26 | `TestStep_RequestOutcomeOnNeedRefreshIsIllegal` | `need_refresh` + `Success` | `ErrIllegalTransition`（R2） |
| T27 | `TestStep_RequestOutcomeOnSuspectIsIllegal` | `suspect` + `Forbidden` | `ErrIllegalTransition`（R2） |
| T28 | `TestStep_TerminalStatesAbsorbSignals` | `banned` / `dead` / `disabled` + `Forbidden` | **不报错**；`Next == 当前状态`；`Reason="terminal_ignored"` |
| T29 | `TestStep_ManualEnableFromDisabled` | `disabled` + `ManualEnable` | `fresh`；`Reason="manual_enable"` |
| T30 | `TestStep_ManualEnableFromBanned` | `banned` + `ManualEnable` | `fresh`；`Reason="manual_unban"` |
| T31 | `TestStep_ManualEnableFromDead` | `dead` + `ManualEnable` | `fresh`；`Reason="manual_revive"` |
| T32 | `TestStep_ManualDisableFromFresh` | `fresh` + `ManualDisable` | `disabled`；`ReleaseLease=false` |
| T33 | `TestStep_ManualDisableFromDisabledIsIllegal` | `disabled` + `ManualDisable` | `ErrIllegalTransition` |
| T34 | `TestStep_TimeElapsedOnFreshIsIllegal` | `fresh` + `TimeElapsed` | `ErrIllegalTransition` |
| T35 | `TestStep_ReasonNeverCarriesUpstreamText` | 任一触发 | `Reason` 是**固定短标签**；断言它不含邮箱/token/口令字样 |
| T36 | `TestStep_ZeroParamsNowUsesCurrentTime` | `Params{}`（`Now` 零值） | 不 panic；`Until` 在 `time.Now()` 之后 |
| T37 | `TestTrigger_String` | 每个 Trigger | 返回**非空且互不相同**的短名（`Trigger(999)` 返回 `"unknown"`） |
| T38 | `TestStep_ManualDisableFromInUseReleasesLease` | `in_use` + `ManualDisable` | `disabled`；**`ReleaseLease=true`** |
| T39 | `TestStep_ManualEnableFromInUseIsIllegal` | `in_use` + `ManualEnable` | `ErrIllegalTransition` |
| T40 | `TestStep_CooldownWithZeroUntilIsTreatedAsElapsed` | `cooldown`，`StatusUntil` **零值** + `TimeElapsed` | `fresh`；`Reason="cooldown_done"` |
| T41 | `TestStep_QuotaWithZeroUntilIsTreatedAsElapsed` | `quota_exhausted`，`StatusUntil` 零值 + `TimeElapsed` | `fresh`；`Reason="quota_ready"` |
| T42 | `TestStep_SuspectWithZeroUntilIsTreatedAsElapsed` | `suspect`，`StatusUntil` 零值 + `TimeElapsed` | `fresh`；`Reason="suspect_expired"` |
| T43 | `TestStep_RefreshSucceededOnInUseIsIllegal` | `in_use` + `RefreshSucceeded` | `ErrIllegalTransition` |
| T44 | `TestStep_RefreshFailedOnInUseIsIllegal` | `in_use` + `RefreshFailed` | `ErrIllegalTransition` |
| T45 | `TestStep_TimeElapsedOnInUseIsIllegal` | `in_use` + `TimeElapsed` | `ErrIllegalTransition` |
| T46 | `TestStep_TimeElapsedOnNeedRefreshIsIllegal` | `need_refresh` + `TimeElapsed` | `ErrIllegalTransition` |
| T47 | `TestStep_ManualEnableOnNeedRefreshIsIllegal` | `need_refresh` + `ManualEnable` | `ErrIllegalTransition` |
| T48 | `TestStep_ManualDisableOnBannedIsIllegal` | `banned` + `ManualDisable` | `ErrIllegalTransition` |
| T49 | `TestStep_ManualDisableOnDeadIsIllegal` | `dead` + `ManualDisable` | `ErrIllegalTransition` |
| T50 | `TestStep_TimeElapsedOnTerminalIsIllegal` | `banned` / `dead` / `disabled` + `TimeElapsed` | `ErrIllegalTransition`（**三种终态各测一遍**） |
| T51 | `TestStep_UnknownTriggerIsIllegal` | `Trigger(999)` | `ErrIllegalTransition` |

**额外要求**：

- 全部**离线**，不碰数据库、不碰网络。
- 断言要**断具体值**，不要只断「非 nil」。
- ⚠️ **默认值要断字面值**（60 秒 / 6 小时 / 30 分钟），**不要断常量自己** ——
  断常量等于恒真：把常量改掉测试照样绿。断字面值时**顺手写一句注释**说明
  「这是规格值，改它要先改规格」，免得后人「好心」改回断常量。
- T28 要**三种终态各测一遍**。
- T35 断言 `Reason` 里**不含** `test@example.com` / `token` / `password` 这类字样 —— 但**不要**断言「一定出现 `***`」（那是恒真断言）。

---

## 八、变异自证（**六条都要自己跑，交不出证据等于没做**）

改完之后**故意把实现改坏，确认对应测试变红，再 `git checkout --` 还原**。每条在报告里贴**真实的 RED 输出**。

| # | 怎么改坏 | 哪个测试必须变红 |
|---|---|---|
| **M1** | `stepRequestOutcome` 里删掉 R2 的检查（那两行 `if a.Status != StatusFresh && a.Status != StatusInUse`） | T25 / T26 / T27 |
| **M2** | `stepRequestOutcome` 里删掉 R3 的终态分支（`case StatusBanned, StatusDead, StatusDisabled:`） | T28 |
| **M3** | 403 分支里把 `count >= p.ForbiddenThreshold` 改成 `count > p.ForbiddenThreshold` | T9（阈值恰好等于时不该封，却封了 ⇒ 变红） |
| **M4** | `release := a.Status == StatusInUse` 改成 `release := false` | T3 / T5 |
| **M5** | `stepTimeElapsed` 里 `case StatusSuspect:` 的**整个 `if` 守卫删掉**（让 suspect 无论到期没到期都直接回 `fresh`） —— ⚠️ 只删 `&& a.StatusUntil.After(now)` **不会**变红（`IsZero()` 那一半仍会挡住） | **T21**（`T17` **不受影响** —— M5 只动 `suspect` 分支，`cooldown` 分支没碰） |
| **M6** | `TriggerQuotaExhausted` 分支里把 `if p.ResetAt.IsZero() { … } else { … }` **整块删掉**（`Until` 保持零值） | **T13**（T12 也一起红，属预期） |
| **M7** | `DefaultCooldown` 的 `60 * time.Second` 改成 `5 * time.Minute` | **T7** |
| **M8** | `DefaultQuotaCooldown` 的 `6 * time.Hour` 改成 `1 * time.Hour` | **T13** |
| **M9** | `DefaultSuspectWindow` 的 `30 * time.Minute` 改成 `1 * time.Hour` | **T11** |
| **M10** | `TriggerManualDisable` 里拒绝终态的 `case StatusBanned, StatusDead, StatusDisabled:` **整块删掉** | **T48 / T49** |
| **M11** | `TriggerManualEnable` 的守卫放宽成「任何 current 都接受」（`switch a.Status` 的三个 case 删掉，直接返回 `fresh`） | **T47**（T29/T30/T31 也会红，属预期） |
| **M12** | 把「零值 `status_until` ⇒ 已到期」改成「零值 ⇒ 未到期」：三处 `!a.StatusUntil.IsZero() && a.StatusUntil.After(now)` 改成 `a.StatusUntil.After(now) || a.StatusUntil.IsZero()` | **T40 / T41 / T42** |
| **M13** | `TriggerRefreshSucceeded` 的守卫改成 `if a.Status != StatusNeedRefresh && a.Status != StatusInUse` | **T43** |

**临时探针跑完立刻 `git checkout --` 还原**，还原后 `go test ./internal/pool/... -count=1` 必须仍然全绿。

> ⚠️ **不要提交任何故意改坏的代码。**

---

## 九、交给下游的义务（本卡只拍板，落地在别的卡）

| 卡 | 义务 | 来源 |
|---|---|---|
| **P3-4** | **`ReleaseLease` 的 WHERE 加 `AND status = 'in_use'`**（S6 / M94） | 否则「403 → 标 suspect → 归还」会把 suspect 洗回 fresh |
| **P3-4** | **`SetStatus` 把状态改成非 `in_use` 时，清 `lease_token`/`lease_expires_at`**（S7 / M82） | 否则任何离开 `in_use` 的路径都会留下悬空租约 |
| **P3-4** | 归还流程按 `Transition.ReleaseLease` 决定要不要调 `ReleaseLease`；**状态变更与 `forbidden_count + 1` 放同一个事务** | S4 / S5 |
| **P3-8** | 把 `imgapi.Error` 映射成 `pool.Trigger`（本卡**不**做） | S3 |
| **P3-9** | 配 `ForbiddenThreshold`；**「先标 suspect 还是先归还」的顺序按 P3-4 的结论来** | 本卡 §四 |
| **P3-10** | 额度到期回池用 `TriggerTimeElapsed` + `quota_exhausted` 的 `status_until` | 本卡 §五 |

---

## Global Constraints

（这些约束对**每一个 task** 都生效，逐字适用）

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里**不出现**真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test@example.com`）。
- **测试全部离线。** 本卡是纯函数状态机 —— **不碰数据库、不碰网络、不需要 `httptest`**。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **错误信息里不回显凭据。** `Transition.Reason` 只放**短标签**，不放上游原文。
- **注释与文档用中文**，代码标识符用英文；注释说「**为什么**」。
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来 —— **那不是缺陷**。判断格式用 `git show :<file> | gofmt -d`（无输出 = 干净）。**不要对全仓库跑 `gofmt -w`**。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **本卡额外要求**：`CGO_ENABLED=0 go build ./...` 也必须通过。
- **提交用显式路径**（`git add internal/pool`），**不要** `git add -A` / `git add .`。

---

### Task 1: 状态机（`internal/pool/state.go` + `internal/pool/state_test.go`）

**Files:**
- Create: `internal/pool/state.go`
- Create: `internal/pool/state_test.go`

**Interfaces:**
- Consumes: `pool.Account`（P3-1 已交付，在 `internal/pool/store.go`）、`pool.Status` 的 9 个常量（**已存在，不要重定义**）
- Produces:
  - `type Trigger int` + 13 个常量 + `func (t Trigger) String() string`
  - `type Params struct { Now; RetryAfter; ResetAt; ForbiddenThreshold; SuspectWindow }`
  - `type Transition struct { Next; Until; CountForbidden; ReleaseLease; Reason }`
  - `func (a Account) Step(t Trigger, p Params) (Transition, error)`
  - `var ErrIllegalTransition = errors.New("不合法的状态迁移")`
  - `const DefaultCooldown / DefaultQuotaCooldown / DefaultSuspectWindow`

- [ ] **Step 1: 写失败的测试**

按上面「七、测试用例表」的 **51 条**，写 `internal/pool/state_test.go`（包名 `pool`）。

- [ ] **Step 2: 跑测试确认失败**

```bash
go test ./internal/pool/ -run 'TestStep|TestTrigger_String' -count=1
```

Expected: **编译失败** —— `a.Step undefined`、`Trigger undefined`、`Transition undefined`。

- [ ] **Step 3: 实现 `internal/pool/state.go`**

按上面「六、API 全文」照抄。

- [ ] **Step 4: 跑测试确认通过**

```bash
go test ./internal/pool/... -count=1
```

Expected: 全绿。**注意**：`internal/pool/sqlite` 的既有 **41** 条测试**不能受影响**（本卡不改存储层）。

- [ ] **Step 5: 跑六条变异自证**

按上面「八、变异自证」逐条跑，每条贴真实 RED 输出，然后 `git checkout --` 还原。

- [ ] **Step 6: 提交**

```bash
git add internal/pool/state.go internal/pool/state_test.go
git commit -m "feat(pool): 账号状态机(9 态迁移表),非法迁移返回哨兵错误"
```

提交信息末尾加：

```
Co-Authored-By: Claude Code <noreply@anthropic.com>
```

---

## 明确**不做**的事（本卡范围外）

- **不改存储层**（`internal/pool/sqlite/*`）—— S6 / S7 的落地在 **P3-4**。
- **不 import `internal/imgapi`** —— 上游错误 → Trigger 的映射在 **P3-8**（S3）。
- **不实现取号 / 归还流程** —— 那是 P3-4。
- **不解析额度恢复时间** —— 规格 §5.2 的「读 `conversation/init` 的 `reset_after`」与
  「从消息文案里正则出 X 小时后重置」是**上游响应解析**，归 `internal/imgapi` / P3-8；
  本卡只**消费**已经算好的 `Params.ResetAt`。
- **不实现 403 计数与阈值的配置** —— 那是 P3-9（本卡只把阈值当**参数**）。
- **不实现额度巡检**（P3-6）与额度恢复的调度（P3-10）。
- **不实现 refresh 探针的调用**（P0-3 已有）—— 本卡只定义「成功 / 失败」两个信号。
- **不改 `internal/pool/store.go`** —— 9 态词表与 `Status.Valid()` 已在那里，**不要重定义**。
- **不写迁移框架、不改 schema。**
