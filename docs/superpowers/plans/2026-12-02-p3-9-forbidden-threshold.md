# P3-9 403 次数累计与阈值隔离 —— 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 给 403 的处置策略一个**来源**（可配置、有默认值、可校验），并把「累计 → 超阈封禁 → 不再被取号 → 跨窗口累计」这条链端到端钉住。

**Architecture:** 状态机的迁移规则 **P3-3 已经做完了**（`internal/pool/state.go` 的 `stepRequestOutcome`：`forbidden_count + 1 >= 阈值 ⇒ banned`，否则 ⇒ `suspect`）；存储层的原子计数也做完了（P3-1 的 `IncrementForbidden`）。**本卡只补三样东西**：① 一个策略对象（阈值 + 嫌疑窗口 + 默认值 + 校验）；② 一个把它注入调度器的入口；③ 一整套端到端测试，证明「跨窗口累计 ⇒ 第 N 次封 ⇒ 封了不再被取号 ⇒ 只能人工解禁」。

**Tech Stack:** Go 1.25、`modernc.org/sqlite`（纯 Go 驱动）、`net/http/httptest`（本卡用不到，纯离线）。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF。**验格式要看索引**：`git show :<file> | gofmt -d`（空 = 干净）。不要对全仓库跑 `gofmt -w`。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。Go 注释里的中文句子：**句号用全角 `。`**，而**逗号、冒号、分号、括号一律用半角** `,` `:` `;` `(` `)` —— 这是**仓库既有风格**（`internal/pool` 现有文件清一色如此，账本 **M299**；⚠️ **只有句号是全角**，别把整句都改成全角）。
- **错误信息里不回显凭据。** token / cookie / 邮箱一律不进错误文本（账号 **id** 可以）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **`internal/pool` 不得 import `internal/imgapi`**（规格 §12.3）；本卡同样不许破这条边界。

---

## 一、现状（**代码事实**，不是推测）

| 事实 | 位置 |
|---|---|
| `Params.ForbiddenThreshold int`（**<= 0 ⇒ 不封号，只累计**）与 `Params.SuspectWindow` 已存在 | `internal/pool/state.go:99` / `:103` |
| `SchedulerOptions.ForbiddenThreshold int` 与 `SchedulerOptions.SuspectWindow` 已存在 | `internal/pool/lease.go:28` / `:31` |
| `Scheduler.Release` 在 `params.ForbiddenThreshold <= 0` 时**回落到调度器配的值** | `internal/pool/lease.go:230` |
| 迁移规则：`count >= p.ForbiddenThreshold ⇒ banned`，否则 `suspect` + 窗口 | `internal/pool/state.go:213-227` |
| `suspect` 时间到期回 `fresh`，**`forbidden_count` 原样保留**（跨窗口累计） | `internal/pool/state.go:261-266` |
| `IncrementForbidden` 在事务里「+1 并读回新值」（原子） | `internal/pool/sqlite/sqlite.go:732` |
| `SetStatus` **不碰** `forbidden_count` ⇒ 状态变化不会清计数 | `internal/pool/sqlite/sqlite.go:709` |
| `ListCandidates` 的 SQL 是 `WHERE status = 'fresh'` ⇒ `banned` 号**结构上**不会被取到 | `internal/pool/sqlite/sqlite.go:431` |
| `banned` 是终态：只吃 `TriggerManualEnable`（人工解禁），`TriggerTimeElapsed` 对它**报错** | `internal/pool/state.go:164-180`、`:250-268` |

**缺口（就是本卡要做的）：**

1. ⚠️ **阈值没有来源**。`SchedulerOptions.ForbiddenThreshold` 没人填 —— 仓库里**还没有网关二进制**，
   于是默认值是 `0` ⇒ `NewScheduler` 不兜底 ⇒ `Release` 拿到的阈值也是 `0`
   ⇒ **永远不封号**（`count >= 0` 恒真？—— 不：`state.go` 的条件是 `p.ForbiddenThreshold > 0 && count >= p.ForbiddenThreshold`，
   所以 `0` ⇒ 只进 `suspect`，计数照涨，**号永远不下架**）。
   ⇒ 「超阈账号被隔离」这条结果**今天没有实现**，只是状态机留了位置。
2. **没有可配置面**：一个「阈值策略」的类型、默认值、校验都不存在。
3. **没有端到端证明**：`forbidden_count` 的跨窗口累计、封禁后不再被取号、封禁只能人工解禁 —— 这三条都**没有测试**。

---

## 二、决策

| 编号 | 决策 | 理由 |
|---|---|---|
| **L1** | **不改迁移规则**：`internal/pool/state.go` 一个字都不改。 | P3-3 已拍板「`forbidden_count + 1 >= 阈值 ⇒ banned`」。本卡只提供**阈值从哪来**。 |
| **L2** | 新增 `internal/pool/threshold.go`，承载 `ForbiddenPolicy{Threshold int; Window time.Duration}`。 | 策略是**一个东西**（两个字段总是一起出现），散成两个平铺参数早晚会配错一半。 |
| **L3** | **默认阈值 = 3**（第 3 次 403 封号），默认窗口 = `DefaultSuspectWindow`（30 分钟，`state.go` 已有）。 | ① 不是 1：上游偶发 403 未必是账号被封，一次就封会把好号误杀；② 不是更大：阈值越大越晚发现被封的号，它们会一直被领用、一直失败。③ **可配置** ⇒ 这个数只是默认值，不是承诺。 |
| **L4** | ⚠️ **`Threshold == 0` 的含义是「不封号，只累计」，不是「用默认值」。** | `state.go` 与 `lease.go` 都已经这么定义（`<= 0 ⇒ 不封`）。**所以 `NewScheduler` 不能给 `forbiddenThreshold` 兜默认值** —— 兜了就把「明确不封号」这个能力悄悄变成「默认封号」。⚠️ 注意 `NewScheduler` 对 `ttl` 与 `suspectWindow` **是有兜底的**，这个不对称是**故意的**，别"顺手"抹平。 |
| **L5** | `ForbiddenPolicy.Validate()`：`Threshold < 0` ⇒ 报错；`Window < 0` ⇒ 报错；`0` 都合法。 | 负阈值会让 `count >= threshold` 恒成立 ⇒ 第一次 403 就封 —— 那不是「配置写错了」，那是「静默地做了一件用户没要求的事」，必须响亮地失败。 |
| **L6** | `ForbiddenPolicy.Apply(opts *SchedulerOptions) error`：把阈值**原样**写进 `opts.ForbiddenThreshold`（**包括 0**），窗口只在 `> 0` 时写。 | L4 的落地：0 原样传下去，「不封号」才传得到调度器。窗口写 0 也无所谓（`state.go` 会用兜底），但写 0 会让「我就是要 30 分钟」与「我就是要 0」分不清 ⇒ 非 0 才写。 |
| **L7** | ⚠️ **配置文件怎么读，不在本卡**（仓库还没有网关二进制）⇒ 义务交给 **P4-1**。 | 配置读取属于**边缘层**（cmd/网关），`internal/pool` 是纯逻辑包，不该去读环境变量/文件。本卡交付的是**可注入的策略**与**默认值**。 |
| **L8** | **两条时间线不串**（规格 §4.1）：403 的嫌疑窗口（秒~分）与额度恢复（小时~天）互不影响。 | 用户的规格明确要求「429 切账号打冷却标记，**但和额度时间不相干**」。 |
| **L9** | **计数跨窗口累计**：`suspect` 到期回 `fresh` 时 `forbidden_count` **不清零**。 | 否则阈值永远触发不了（每次窗口都从 0 开始）。`state.go` 已经这么实现，本卡用端到端测试**钉住它**。 |
| **L10** | **原子性**：`forbidden_count + 1` 与状态变更在**同一个事务**里（`Scheduler.Release` 的 `WithTx`）。 | P3-1 的 `WithTx` 就是为此准备的；进程死在中间 ⇒ 次数涨了但状态没改。⚠️ `_txlock=immediate` ⇒ **事务里绝不能放网络调用**（账本 M91）。 |
| **L11** | **隔离后不再被取号**：`banned` 不在候选里（SQL 过滤 `fresh`）。 | 结构上已经成立，本卡用**端到端测试**钉住（不是靠读代码相信）。 |
| **L12** | **封禁只能人工解禁**：没有「到期自动回池」的路。 | 额度到期自动回池是另一条线（P3-10）；403 封禁等人工（`TriggerManualEnable`）。 |
| **L13** | 测试文件包名 **`package pool_test`**（可以 import `internal/pool/sqlite` 做端到端）。 | `internal/pool/sqlite` 依赖 `internal/pool` ⇒ **同包**测试 import sqlite 会成 import cycle；外部测试包不会。`errors_test.go`（P3-8）已经是 `package pool_test` ✓ 同包无冲突。 |
| **L14** | 端到端测试复用 **P3-8 的 fixture 形态**（`internal/pool/errmap/errmap_test.go` 里那套：固定时钟的 sqlite 库 + 调度器 + 一条**只读旁路连接**查 `forbidden_count` / `status_until`）。 | 旁路连接是必须的：`pool.Account` 里读不全 `forbidden_count`，外部测试包又拿不到 `sqlite.Store` 的未导出字段。 |
| **L15** | 交付物只有 **`internal/pool/threshold.go`** 与 **`internal/pool/threshold_test.go`**；**不改** `internal/pool/errors.go`（P3-8 的产物，只读）。 | 本卡不碰上游错误的映射，那属于 P3-8。 |

---

## 三、参考实现（`internal/pool/threshold.go`，新文件）

> ⚠️ 这段是**参考实现**，`gofmt` 干净（照抄就能过 `git show :<file> | gofmt -d`）。
> 但**实现仍要自己写测试** —— 参考实现不是抄写答案之外的唯一来源。
>
> ⚠️ **注释的标点**：**句号用全角 `。`**，**逗号/冒号/分号/括号一律半角**
> `,` `:` `;` `(` `)` —— 这是**仓库既有风格**（`internal/pool` 现有文件清一色如此，账本 **M299**）。
> ⚠️ 这一段参考实现里的注释**已经按这个风格写好**了 ⇒ 逐字抄即可。
> ⚠️ **代码本身**（标识符、字符串、`fmt.Errorf` 里的文案）照抄，别改逻辑。

```go
package pool

import (
	"errors"
	"fmt"
	"time"
)

// DefaultForbiddenThreshold 是 403 次数阈值的默认值:第 3 次 403 就封号。
//
// ⚠️ 语义(P3-3 拍板):`forbidden_count + 1 >= 阈值` ⇒ 封禁。
// 所以阈值 = 3 意味着「前两次 403 只进嫌疑窗口,第三次封」。
//
// ⚠️ 为什么不是 1:上游偶发的 403 未必是账号被封(也可能是请求本身的问题),
// 一次就封会把好号误杀;为什么不是更大:阈值越大越晚发现被封的号,
// 它们会一直被领用、一直失败。
//
// ⚠️ **这个数只是默认值** —— 真正的值由配置给(见 §七 的 P4-1 义务)。
const DefaultForbiddenThreshold = 3

// ForbiddenPolicy 是「403 怎么处置」的策略。
//
// ⚠️ 它是**纯数据**:真正的迁移规则在 internal/pool/state.go(P3-3),
// 本结构只回答两个问题:「封几次」与「嫌疑窗口多长」。
type ForbiddenPolicy struct {
	// Threshold 是 403 次数阈值。
	//
	// ⚠️ **0 的含义是「不封号,只累计」,不是「用默认值」** ——
	// 想用默认值请调 DefaultForbiddenPolicy()。
	Threshold int
	// Window 是嫌疑窗口:进了 suspect 多久后回到 fresh。
	//
	// ⚠️ 0 ⇒ **不动** opts.SuspectWindow(调用方没设过时,
	// 由 NewScheduler 兜底为 DefaultSuspectWindow)。
	Window time.Duration
}

// DefaultForbiddenPolicy 返回默认策略:阈值 3、窗口 30 分钟。
func DefaultForbiddenPolicy() ForbiddenPolicy {
	return ForbiddenPolicy{
		Threshold: DefaultForbiddenThreshold,
		Window:    DefaultSuspectWindow,
	}
}

// Validate 检查策略讲不讲得通。
//
// ⚠️ **0 是合法的**(不封号,只累计);**负数是配置错误** ——
// 负阈值会让「count >= threshold」恒成立 ⇒ 第一次 403 就封,
// 那不是「配置写错了」,那是「静默地做了一件用户没要求的事」。
func (p ForbiddenPolicy) Validate() error {
	if p.Threshold < 0 {
		return fmt.Errorf("403 阈值不能为负(当前 %d)", p.Threshold)
	}
	if p.Window < 0 {
		return fmt.Errorf("403 嫌疑窗口不能为负(当前 %s)", p.Window)
	}
	return nil
}

// Apply 把策略写进调度器配置。
//
// ⚠️ **阈值原样写,包括 0** —— 0 是「明确不封号」,
// 把它悄悄换成默认值,等于替用户做了决定。
//
// ⚠️ **窗口只在 > 0 时写** —— 0 表示**不动**调用方设的值,不是「窗口为零」。
func (p ForbiddenPolicy) Apply(opts *SchedulerOptions) error {
	if opts == nil {
		return errors.New("调度器配置为空")
	}
	if err := p.Validate(); err != nil {
		return err
	}
	opts.ForbiddenThreshold = p.Threshold
	if p.Window > 0 {
		opts.SuspectWindow = p.Window
	}
	return nil
}
```

---

## 四、端到端链路（本卡要证明的那条）

```
上游 403
   │  (P3-8 的 errmap:imgapi.ErrForbidden ⇒ pool.FailureForbidden)
   ▼
errmap.Map(err) ⇒ (pool.TriggerForbidden, pool.Params{})
   │  (Params.ForbiddenThreshold = 0 ⇒ Scheduler.Release 回落到调度器配的值)
   ▼
Scheduler.Release(ctx, lease, TriggerForbidden, params)
   │  ├─ 读**库里现读**的账号(不是租约快照)⇒ forbidden_count 用现值
   │  ├─ params.ForbiddenThreshold <= 0 ⇒ 用 s.forbiddenThreshold(L4/L6 的注入点)
   │  ├─ Account.Step(TriggerForbidden, params) ⇒ count+1 >= 阈值 ? banned : suspect
   │  ├─ tx.ReleaseLease(状态 + 清租约)
   │  ├─ tx.SetStatus(last_error)
   │  └─ tx.IncrementForbidden(forbidden_count + 1)   ← 同一事务(L10)
   ▼
accounts 表:status / status_until / forbidden_count
   │
   ├─ suspect 到期 ⇒ TriggerTimeElapsed ⇒ fresh,**forbidden_count 保留**(L9)
   ├─ banned ⇒ 不在 ListCandidates 的 SQL 里 ⇒ 不再被取号(L11)
   └─ banned ⇒ 只吃 TriggerManualEnable ⇒ 人工解禁(L12)
```

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试（`internal/pool/threshold_test.go`，**包名 `pool_test`**）

| 编号 | 测试名 | 断言 |
|---|---|---|
| T1.1 | `TestDefaultForbiddenPolicy` | 默认策略：阈值 = `DefaultForbiddenThreshold`（3）、窗口 = `DefaultSuspectWindow` |
| T1.2 | `TestForbiddenPolicy_Validate` | 负阈值 ⇒ 报错（**错误文本里有阈值数字，不带任何凭据**）；负窗口 ⇒ 报错；阈值 0 / 窗口 0 ⇒ **不报错** |
| T1.3 | `TestForbiddenPolicy_Apply` | `Apply` 把阈值写进 `opts.ForbiddenThreshold`、窗口写进 `opts.SuspectWindow`；`Apply(nil)` ⇒ 报错；负阈值 ⇒ **报错且不写任何字段**（不能写一半） |
| T1.4 | `TestForbiddenPolicy_ApplyKeepsZeroThreshold` | ⚠️ **钉住 L4**：策略阈值 = 0 ⇒ `Apply` 之后 `opts.ForbiddenThreshold` **仍是 0**（**不是** 3）—— 「不封号」不能被悄悄换成「默认封号」。⚠️ **`opts` 必须**预填**非零阈值**（如 `ForbiddenThreshold: 3`）再断言它被写成 **0** —— ⚠️ **从零值 `opts` 起步的断言没有鉴别力**：「写 0」与「**不写** 0」两种实现都让它绿；而后者会让调用方先前设的 3 留下来 ⇒ **悄悄恢复封号**（这正是 L4/L6 要防的失败模式）|

### Task 2 的测试（端到端，`internal/pool/threshold_test.go`，**包名 `pool_test`**）

> ⚠️ 端到端测试用 **sqlite 真库 + 固定时钟**（L14 的 fixture 形态）+ **只读旁路连接**查 `forbidden_count`。

| 编号 | 测试名 | 断言 |
|---|---|---|
| T2.1 | `TestReleaseForbiddenBelowThresholdSuspects` | 计数 0 + 阈值 3 ⇒ 落库 `suspect`、`forbidden_count = 1`、`status_until = now + 窗口` |
| T2.2 | `TestReleaseForbiddenAtThresholdBans` | 计数 2 + 阈值 3 ⇒ 落库 **`banned`**、`forbidden_count = 3` |
| T2.3 | `TestForbiddenCountAccumulatesAcrossSuspectWindow` | ⚠️ **钉住 L9**：① 第 1 次 403 ⇒ `suspect`(count=1)；② 模拟窗口到期（`Step(TriggerTimeElapsed)` ⇒ `fresh`，**再写回库**）⇒ **count 仍是 1**；③ 再 403 ⇒ count=2；④ 再到期 ⇒ fresh；⑤ 第 3 次 403 ⇒ **`banned`**(count=3) —— **跨窗口累计到了阈值** |
| T2.4 | `TestForbiddenWithoutThresholdNeverBans` | 阈值 0 ⇒ 连打 5 次 403 ⇒ 每次都 `suspect`、`forbidden_count` 照涨、**永不 `banned`** |
| T2.5 | `TestDefaultPolicyBansOnThirdForbidden` | 用 `DefaultForbiddenPolicy()` 接线（`Apply` 到 `SchedulerOptions`）⇒ 第 3 次 403 ⇒ `banned` —— **证明默认值真的接上了**（不是只写在常量里） |
| T2.6 | `TestBannedAccountIsNotPicked` | 封禁后：`Acquire` **拿不到**这个号（拿的是别的号）；`ListCandidates` 的结果**不含**它。⚠️ **必须覆盖两条取号路径**：① **候选源(loader)路径**（`opts.Candidates` 接上 `pool.NewLoader`）；② **默认路径**（**不接**候选源 ⇒ `ListAccounts` + Go 侧 `Status != StatusFresh` 过滤，`lease.go:186`）。⚠️ **只覆盖①的后果**：Go 侧那道过滤**没有任何断言咬它** —— 把它删掉，全部测试**照样全绿**（评审者实测）⇒ 覆盖缺口 |
| T2.7 | `TestBannedAccountRecoversOnlyManually` | `banned` ⇒ `Step(TriggerManualEnable)` ⇒ `fresh`；而 `Step(TriggerTimeElapsed)` 对 `banned` ⇒ **报错**（没有自动回池的路，L12） |
| T2.8 | `TestQuotaRecoveryIndependentFromForbiddenThreshold` | ⚠️ **钉住 L8**：额度用完的账号走 `quota_exhausted` + 自己的恢复时刻，**403 阈值不影响它**；反过来，额度到期回 `fresh` 也**不清** `forbidden_count`。⚠️ 实施时把 `forbidden_count` **预置成 5**（> 阈值 3）—— 预置 0/1 时额度路径与 suspect 路径的差别看不出来 ⇒ 强于方案字面要求 |

---

## 六、变异自证（**每条都要自己跑，交不出证据等于没做**）

| 编号 | 变异 | 会让哪条红 | 为什么会红 |
|---|---|---|---|
| **M1** | `Apply` 里把阈值改成「<= 0 就用默认值」 | T1.4 | 「不封号」被悄悄变成「默认封号」（L4/L6） |
| **M1b** | `Apply` 里改成「**只在 `> 0` 时**才写阈值」（`if p.Threshold > 0 { ... }`）| T1.4 | 「0 被**忽略**」⇒ 调用方先前设的阈值被原样留下 ⇒ **悄悄恢复封号**（L6）。⚠️ 与 M1 是**两个不同的失败模式**（M1 = 0 被换成默认值；M1b = 0 被忽略）⇒ **两个都要红** |
| **M2** | `Validate` 里把**负数检查改成恒假**（如 `if false { ... }`）| T1.2 | 负阈值不再报错 ⇒ 静默封号（L5）。⚠️ **不要字面「删掉那几行」** —— 删了 `fmt` 就变成未使用导入 ⇒ 红因是**编译错误**，与本表写的「负阈值不再报错」**红因错位**（硬约束 #13）⇒ 改成恒假即可 |
| **M3** | `DefaultForbiddenThreshold` 改成 2 | T1.1、T2.5 | 默认值变了（T2.5 会提前一次封号） |
| **M4** | `Apply` 不写窗口（只写阈值） | **T1.3**（Task 2 落地后 **T2.1** 也会红）| 窗口变成兜底的 30 分钟而不是策略给的值。⚠️ T2.1 属 **Task 2**（端到端），**Task 1 阶段**抓住它的是 T1.3（红因同根：窗口没进 `SchedulerOptions`）|
| **M5** | `state.go` 里 `count >= p.ForbiddenThreshold` 改成 `count > p.ForbiddenThreshold` | T2.2、T2.5 | 恰好等于阈值时**没封** ⇒ **晚一次**触发。⚠️ 原措辞「不该封却封了 ⇒ 提前一次」**方向写反了**（实施者实测后订正，`state.go:218` 是 `count >= 阈值`）|
| **M6** | ⚠️ **落点已订正**：`sqlite.SetStatus` 在 suspect → fresh 时**顺带清零** `forbidden_count` | T2.3 | 跨窗口累计失效 ⇒ 永远攒不到阈值（L9）。⚠️ 原落点写的是「`state.go` 的 `stepTimeElapsed` 里清零」—— **不可执行**：`Transition` 只有 `Next/Until/CountForbidden/ReleaseLease/Reason`（`state.go:117` 只有「+1」的 `CountForbidden`），**没有字段能表达「清零」**；状态机只产出迁移、**不写库**；`sqlite.SetStatus` / `sqlite.UpdateAccount` 都**明确不碰** `forbidden_count`（`sqlite.go:342`）⇒ 落点改到 `sqlite.SetStatus`，**失败模式与原落点相同**（到期清零计数）|
| **M7** | `sqlite.ListCandidates` 的 SQL 去掉 `WHERE status = 'fresh'` | T2.6 | `banned` 号被取走（L11）。⚠️ 该 SQL 只在**候选源(loader)路径**上被调用；`Scheduler.pickCandidates` 的**默认路径**（`lease.go:176`）走 `ListAccounts` + Go 侧 `Status != StatusFresh` 过滤⇒ L11 由**两处**各自保证 ⇒ **M7 拆 SQL 侧那道、**M9** 拆 Go 侧那道** |
| **M8** | `Scheduler.Release` 里删掉 `params.ForbiddenThreshold` 的回落 | T2.5、T2.2 | 调度器配的阈值传不进去 ⇒ 永远不封 |
| **M9** | `lease.go` 的 `pickCandidates` **默认路径**里删掉 Go 侧过滤`if a.Status != StatusFresh { continue }` | T2.6 | `banned` 号被默认路径取走（L11）。⚠️ 这是 **M7 的另一半**（M7 拆 SQL 侧那道过滤，M9 拆 Go 侧这道）。⚠️ **T2.6 若不覆盖默认路径，这条变异会「全绿」** ⇒ M9 正是「T2.6 必须覆盖默认路径」的**理由** |

（合计 **九条**。）

⚠️ **M5 / M6 / M7 要临时改别人的文件**（`internal/pool/state.go`、`internal/pool/sqlite/sqlite.go`）——
那是 P3-3 / P3-1 的产物 ⇒ 改完**立刻**用 pristine 副本 `cp` 回去 + `md5sum` 校验，**不许留在提交里**。

⚠️ **变异脚本必须打印「锚点命中次数」，命中数 ≠ 1 就中止**（账本 M234）——
否则「改的是哪一行」没人说得清，红得莫名其妙。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

1. **P4-1（网关）**：**配置读取归它** ⇒ 网关从配置读阈值与窗口 ⇒ `pool.ForbiddenPolicy{...}` ⇒ `Apply(&opts)` ⇒ `pool.NewScheduler`。
   ⚠️ 网关**不要**自己写第二份「403 几次封号」的判定 —— 那是 `internal/pool/state.go` 的事。
   ⚠️ **默认值取 `pool.DefaultForbiddenPolicy()`**，别在网关里再抄一个 3。
2. **P4-1（网关）**：⚠️ **`Map` 的第三个返回值必须先看**（P3-8 的 M276）——「没有失败」与「领用」不能混。
3. **P4-x（可观测性）**：封禁事件要能查（`forbidden_count` + `banned` 状态 + `last_error`）—— 本卡不产出日志。
4. **P3-10（额度）**：⚠️ **两条时间线不许串**（L8）——额度到期回 `fresh` 时**不许**清 `forbidden_count`，
   也不许因为 403 计数高就把额度恢复提前。
5. **P4-1（网关）**：⚠️ **`SchedulerOptions.MaxCandidates` 必须有界**（不能是 0/负数 ⇒ 候选不限量）——`pickCandidates` **默认路径**里 Go 侧那道 `status != fresh` 过滤的作用是「**不可用的号不会吃掉取号预算**」；候选预算**无界**时这个效应显现不出来，隔离保证就只剩 `claimAccount` 那道 SQL 守卫兜着。⇒ 网关接线时**必须**给一个有界的候选上限（账本 M317 / Task 2 评审 ⚠️ 项）。

---

## 八、Task 划分

### Task 1: 策略对象与注入点

**Files:**
- Create: `internal/pool/threshold.go`
- Create: `internal/pool/threshold_test.go`（**包名 `pool_test`**）

**Interfaces:**
- Consumes: `pool.SchedulerOptions`（P3-4 已有：`ForbiddenThreshold` / `SuspectWindow`）、`pool.DefaultSuspectWindow`（P3-3 已有）、`pool.Status`（P3-1 已有）。
- Produces: `pool.ForbiddenPolicy`、`pool.DefaultForbiddenPolicy()`、`pool.ForbiddenPolicy.Validate() error`、`pool.ForbiddenPolicy.Apply(*SchedulerOptions) error`、`pool.DefaultForbiddenThreshold`。

**Notes:**
- ⚠️ **不 import `internal/imgapi`**（硬约束）。
- ⚠️ **不改 `internal/pool/state.go`、`internal/pool/lease.go`、`internal/pool/errors.go`** —— 只**新增**一个文件。
- ⚠️ `DefaultSuspectWindow` 已经存在（`state.go`）⇒ **不要重复定义**。

- [ ] **Step 1: 写失败的测试**（T1.1~T1.4 在 `internal/pool/threshold_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/ -count=1` ⇒ 期望 FAIL（`ForbiddenPolicy` 还不存在）
- [ ] **Step 3: 实施 `internal/pool/threshold.go`**（照抄 §三）
- [ ] **Step 4: 跑测试确认通过**：`go test ./internal/pool/... -count=1` ⇒ 期望 PASS
- [ ] **Step 5: 跑变异 M1~M4（含 M1b，共 5 次）** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验）
- [ ] **Step 6: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :internal/pool/threshold.go | gofmt -d` 为空
- [ ] **Step 7: 提交**（显式路径）：
  ```bash
  git add internal/pool/threshold.go internal/pool/threshold_test.go
  git commit -m "feat(pool): 403 阈值策略 —— 默认值、校验与注入点

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

**任务结果（完成的定义）**：
- 默认阈值 3、默认窗口 30 分钟，有**单一来源**；
- 负阈值/负窗口**响亮地失败**；
- ⚠️ **阈值 0 原样传下去**（「不封号」不被悄悄改成「默认封号」）；
- 本任务自己的 4 条测试全绿 + 4 条变异全红。

---

### Task 2: 端到端 —— 累计、封禁、不再被取号、只能人工解禁

**Files:**
- Modify: `internal/pool/threshold_test.go`（**追加**端到端测试；文件包名仍是 `pool_test`）

**Interfaces:**
- Consumes: `pool.Scheduler` / `pool.NewScheduler` / `pool.SchedulerOptions`（P3-4）、`pool.Store`（P3-1）、`internal/pool/sqlite`（P3-1）、`pool.Trigger` / `pool.Params` / `pool.Account.Step`（P3-3）、`pool.StatusBanned` / `StatusSuspect` / `StatusFresh`（P3-1）。
- Produces: 无（**纯测试**）。

**Notes:**
- ⚠️ **端到端测试要 import `internal/pool/sqlite`** ⇒ 文件包名必须是 **`package pool_test`**（同包会 import cycle）。
- ⚠️ **固定时钟**（`sqlite.WithClock` + `SchedulerOptions.Now`）—— 一律不用 `time.Sleep`。
- ⚠️ `status_until` 落库是**整数秒**（`toDBTime` 截断）⇒ 断言按秒比。
- ⚠️ 「窗口到期」目前**没有扫描器**（P3-10 才做）⇒ 测试里用**真状态机**模拟：
  读账号 ⇒ `Step(TriggerTimeElapsed, Params{Now: 窗口之后})` ⇒ `SetStatus(写回库)`。
  ⚠️ **不许**直接 `UPDATE accounts SET status='fresh'` —— 那绕过了状态机，测不到「计数保留」。

- [ ] **Step 1: 写失败的测试**（T2.1~T2.8 追加到 `internal/pool/threshold_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/ -count=1` ⇒ 期望 FAIL（隔离行为还不成立）
- [ ] **Step 3: 跑变异 M5~M8** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验）
- [ ] **Step 4: 跑测试确认通过**：`go test ./internal/pool/... -count=1` ⇒ 期望 PASS
- [ ] **Step 5: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :internal/pool/threshold_test.go | gofmt -d` 为空
- [ ] **Step 6: 提交**（显式路径）：
  ```bash
  git add internal/pool/threshold_test.go
  git commit -m "test(pool): 403 端到端 —— 跨窗口累计、超阈封禁、不再被取号

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

**任务结果（完成的定义）**：
- 第 N 次 403 ⇒ `banned`；不到 N 次 ⇒ `suspect`；
- ⚠️ **跨窗口累计**（到期回 `fresh` 不清计数）⇒ 阈值终会触发；
- 阈值 0 ⇒ 永远只累计、**永不封**；
- `banned` **不再被取号**，且**只能人工解禁**；
- 本任务自己的 8 条测试全绿 + 4 条变异全红。

---

## 明确**不做**的事（本卡范围外）

- **不做配置文件读取**（阈值从哪个文件/环境变量来）—— 归 **P4-1**（§七 第 1 条）。
- **不做状态机迁移规则**（`internal/pool/state.go` 一个字不改）—— 归 **P3-3**。
- **不做到期扫描器**（suspect / quota_exhausted 到期自动回池）—— 归 **P3-10**。
- **不做上游错误映射**（403 怎么变成 `TriggerForbidden`）—— 归 **P3-8**。
- **不碰真实账号、不注册、不发真实请求。**
