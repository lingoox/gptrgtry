# P3-8 429 / 401 / 403 分级动作（上游错误 → 池的 Trigger）实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把「上游生图失败」翻译成账号池认得的 `(Trigger, Params)`，并给出「这次失败要不要换号」的分级判定 —— 429 切号并冷却、401 切号并转 `need_refresh`、403 切号并计数、额度用完切号并下架、策略拒绝**不切号**。

**Architecture:** 两层。**池侧**（`internal/pool/errors.go`）定义自己的失败词表 `FailureKind` 与映射规则 `Failure.Classify()`；**桥包**（`internal/pool/errmap/`）认 `internal/imgapi` 的 sentinel，把它翻译成池侧的 `Failure`。池侧不认识上游的类型、桥包不认识状态机 —— 各自只有一个理由。

**Tech Stack:** Go 1.25；`internal/pool`（词表 + 映射规则）；`internal/pool/errmap`（桥包）；`internal/imgapi`（上游错误 sentinel，只读不改）。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`、`acct-1@example.invalid`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`。**验格式要看索引**：`git show :<file> | gofmt -d`（空 = 干净）。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** token / cookie / 邮箱一律不进错误文本。**本卡额外要求**：账号 id 可以进（不是凭据），**邮箱不行**；**上游原文也不进**（上游原文可能带凭据，`internal/imgapi` 已脱敏，但本卡仍不搬运它）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。**
- **提交用显式路径spec**（`git add <file>...`），**绝不 `git add -A`**。
- ⚠️ **`internal/pool` 不 import `internal/imgapi`**（规格 §12.3 / P3-2 决定 D5）——
  `internal/pool/model.go` 与 `internal/pool/state.go` 的注释都写着这条边界。**本卡也不许破这条**。
- ⚠️ **`internal/pool` 不 import `internal/pool/sqlite`**（那是 import cycle）⇒
  **`internal/pool` 包内**的测试文件必须是 **`package pool_test`**；
  **`internal/pool/sqlite` 包内**的测试文件用 **`package sqlite`**。
- **测试不要 `time.Sleep`**：需要「等一会儿」的地方一律注入时钟。
- **变异还原用 pristine 副本**（`cp` 一份留底 + 改完 `cp` 回去 + `md5sum` 校验）——
  ⚠️ `git checkout --` 在本卡会出事（会把本卡的改动一起退掉）。
- **变异脚本必须打印 anchor 命中次数，并在 ≠1 时中止**（账本 M234 的教训）。

---

## 背景：这一卡在整条链上的位置

规格 §5.1 把上游信号与账号状态一一对应：

| 上游信号 | 动作 | 账号状态 | 对调用方 |
|---|---|---|---|
| HTTP 401 | 换号;后台 refresh 续期 | `need_refresh` → 成功 `fresh` / 失败 `dead` | 内部重试,终态 502 |
| HTTP 429 | 换号 | `cooldown` | 内部重试,终态 429 |
| HTTP 403 | 换号 | `suspect` +1;超阈值 `banned` | 内部重试,终态 502 |
| 普通消息 = 额度用完 | 换号 | `quota_exhausted`(带 `reset_after`) | 内部重试,终态 429 |
| 普通消息 = 策略拒绝 | **不换号** | 不变 | 终态 400 |
| 5xx / 网络错 | 换号 | 不变 | 内部重试,终态 502 |

**但「账号状态怎么变」已经做完了**（P3-3 的 `internal/pool/state.go`：`Trigger` 词表 + `Account.Step()`），
**「取号/归还」也做完了**（P3-4 的 `internal/pool/lease.go`：`Scheduler.Release(ctx, lease, trigger, params)` 一把梭：状态、租约、`last_error`、403 计数全在一个事务里）。

**缺的正是中间那一层**：上游的错误长得是 `imgapi.ErrRateLimited`，
而调度器要的是 `pool.TriggerRateLimited` + `pool.Params{RetryAfter: …}`。
没有这一层，P4-1（网关）就得在自己的代码里手写一遍映射 —— 映射规则散落在网关里，
既没法单测，也没有第二份对照。

**为什么这层现在才做**：P3-3 定义 `Trigger` 词表时**故意不 import `internal/imgapi`**（`state.go` 的注释原文：
「把上游错误映射成 Trigger 是 P3-8 的活(internal/pool/errors.go)」）。本卡就是那件事。

---

## 一、关键决定（本卡已拍板，实施者照做）

| # | 决定 | 为什么 |
|---|---|---|
| **L1** | 映射分**两层**：**池侧词表与规则**（`internal/pool/errors.go`）+ **桥包识别上游 sentinel**（`internal/pool/errmap/`）。 | `internal/pool` 不能 import `internal/imgapi`（规格 §12.3 / P3-2 决定 D5），而「上游 sentinel ⇒ 池的分类」这份对应关系又必须**只有一份**。⇒ 只能拆成「池侧讲规则」+「桥包讲认谁」。**先例**：P3-6 的 `internal/pool/imgquota` 就是同一个形状的桥包。 |
| **L2** | 池侧词表 `pool.FailureKind`（**6 个实义分类 + 1 个零值 `FailureUnknown`** = 7 个值）与 `imgapi` 的 5 个 sentinel **一一对应，但不是同一个类型**。 | 池侧不认上游的 sentinel 身份（那要 import），只认**自己**的词表。桥包负责两边的对应关系。 |
| **L3** | `pool.Failure` 只带 `{Kind, Status, RetryAfter, ResetAt}` —— **不含上游原文、不含任何凭据**。 | 上游原文已被 `internal/imgapi` 脱敏过，但**本卡不搬运它**：搬运就多一份「原文会不会带凭据」的风险面，而池侧只需要「什么错 + 冷却多久 + 额度什么时候恢复」。 |
| **L4** | 映射入口是**方法**：`func (f Failure) Classify() (Trigger, Params)`。 | 规则跟着数据走，调用方一行拿到 `(Trigger, Params)`。 |
| **L5** | ⚠️ **两套时间线互不赋值**（规格 §4.1）：429 ⇒ **只**设 `Params.RetryAfter`；额度用完 ⇒ **只**设 `Params.ResetAt`；**另一种一律不设**（哪怕 `Failure` 里带着它）。 | 混用会把「额度耗尽的号」提前拉起来再失败 —— 正是卡片「坑」段点名的最坏误判。做成**结构上不可能混**（而不是靠调用方记得别传错）。 |
| **L6** | ⚠️ **策略拒绝绝不进 403 计数**（规格 §4.2）：策略 ⇒ `TriggerContentPolicy`（状态机那条路 `CountForbidden` 恒为 `false`）。 | 「一句违禁 prompt 把好账号烧掉」。**状态机已经保证**（P3-3），本卡的责任是**别把策略错映射成 403** —— 要有测试咬住。 |
| **L7** | 换号判定是**池侧的一个函数**：`pool.SwitchAccount(kind) bool` —— 只有内容策略拒绝返回 `false`，其余（含分不出来的）返回 `true`。 | 规格 §5.1 的「对调用方」那一列就是换号策略。它是**池的策略**，不是网关的 ⇒ 放池侧，网关只问一句。 |
| **L8** | **分不出来的一律按瞬时故障**（`FailureTransient`）：5xx、网络错、别的包的错、`Kind == nil` 的 `imgapi.Error`。 | 规格 §5.1 最后一行：「5xx / 网络错 ⇒ 换号，状态不变（账号无罪）」。**注意 `imgapi.kindForStatus` 对 5xx 返回 `nil`** ⇒ `imgapi.Error.Kind` 是 `nil` ⇒ 桥包必须显式处理这一支。 |
| **L9** | ⚠️ **额度用完的判定排在策略拒绝之前** —— 这条**已经实现**在 `internal/imgapi` 的 `classifyText` 里（且有测试 `TestClassifyText_QuotaBeforePolicy`）。**本卡不改 `internal/imgapi`**，只保证桥包**照它说的转**（额度 sentinel ⇒ 额度分类）。 | 判定顺序是**文案层**的事（只有文案才会同时命中两套关键词）；到了池侧 `Kind` 只有一个值，顺序不再有歧义。 |
| **L10** | `Failure.Status` 只作**诊断信息**带过来，**不做判定依据**。 | 「HTTP 200 + 文案拒绝」那两种失败**没有**有意义的状态码；判定必须以 `Kind` 为准。 |
| **L11** | 本卡**不实现后台续期**（401 → `need_refresh` 之后的 refresh 工作者）—— 归**新卡 P3-13**。 | 续期要动 token 落库、且 `refresh_token` **会被轮换**（`internal/auth/refresh.go` 的注释：「响应里的 refresh_token 是新的,旧的那个立刻失效」）—— 这是独立一块，塞进来会把本卡撑爆。**本卡的责任到「把它标成 `need_refresh`」为止。** |
| **L12** | 本卡的「状态怎么变」**一个字都不重写**：`pool.Trigger` 词表（P3-3）、`Account.Step()`（P3-3）、`Scheduler.Release()`（P3-4）全部原样调用。 | 卡片「必须保证」明写：「本卡**只做映射**」。 |
| **L13** | ⚠️ **「`internal/pool` 不 import `internal/imgapi`」要有自动化守卫**：T2.16 查 `internal/pool` 的**本地 import 闭包**（不只自己的 import 段 —— 只看一层的话**传递依赖**会静默放行）+ 变异 M15 的**三个变体**证明这条守卫真的会红。 | 这条边界**最容易被破**（顺手 import 一行就完了），而破了的后果是「协议客户端」与「账号池」耦在一起 —— 分布式阶段换 Postgres 时这条边界要重画。 |
| **L14** | 桥包 `internal/pool/errmap` 的测试是 **`package errmap_test`**（要 import `pool` + `imgapi` + `pool/sqlite`）。⚠️ 顺带把 `internal/pool/imgquota/imgquota.go` 的包注释里「是全仓**唯一**允许这么做的包」改成「是全仓**两个**桥包之一」—— 否则代码里留着一句假话。 | 假注释比没有注释更糟；改的是**包注释**，不改行为。 |

---

## 二、池侧：失败词表与映射规则（`internal/pool/errors.go`，新文件，package `pool`）

```go
package pool

import "time"

// FailureKind 是「上游这次请求失败的原因」的**池侧词表**。
//
// ⚠️ 它与 internal/imgapi 的 sentinel **一一对应,但不是同一个类型** ——
// internal/pool 不能 import internal/imgapi(规格 §12.3 / P3-2 决定 D5)。
// 两边的对应关系由桥包 internal/pool/errmap 维护。
type FailureKind int

const (
	// FailureUnknown 是「还没分类」的失败。
	//
	// ⚠️ 它是**零值**:一个没设过 Kind 的 Failure 落在这儿。
	// Classify 会把它按瞬时故障处理(换号、账号无罪)。
	FailureUnknown FailureKind = iota
	// FailureUnauthorized 是上游 401 —— token 失效,待续期。
	FailureUnauthorized
	// FailureRateLimited 是上游 429 —— 短冷却。
	FailureRateLimited
	// FailureForbidden 是上游 403 —— 账号侧被拒,累计次数。
	FailureForbidden
	// FailureQuotaExhausted 是生图额度用完 —— 等 reset_at。
	FailureQuotaExhausted
	// FailureContentPolicy 是内容策略拒绝 —— **调用方的锅,账号没问题**。
	FailureContentPolicy
	// FailureTransient 是 5xx / 网络错 / 分不出来的错 —— 换号,但账号本身没问题。
	FailureTransient
)

// String 给 FailureKind 一个短名字,便于日志与测试输出。
func (k FailureKind) String() string {
	switch k {
	case FailureUnauthorized:
		return "unauthorized"
	case FailureRateLimited:
		return "rate_limited"
	case FailureForbidden:
		return "forbidden"
	case FailureQuotaExhausted:
		return "quota_exhausted"
	case FailureContentPolicy:
		return "content_policy"
	case FailureTransient:
		return "transient"
	}
	return "unknown"
}

// Failure 是一次上游失败的可移植描述。
//
// ⚠️ **它不含上游原文,也不含任何凭据** ——
// 上游正文可能带 token/cookie/邮箱(internal/imgapi 那边已脱敏,
// 但本卡**不搬运它**:池侧只需要「什么错 + 冷却多久 + 额度什么时候恢复」)。
type Failure struct {
	// Kind 是失败分类。
	Kind FailureKind
	// Status 是上游的 HTTP 状态码;0 = 不是 HTTP 错误(网络错 / 文案拒绝)。
	//
	// ⚠️ 只作**诊断信息**,**不做判定依据** ——
	// 「HTTP 200 + 文案拒绝」那两种失败没有有意义的状态码。
	Status int
	// RetryAfter 是上游建议的冷却时长(429 用)。零值 ⇒ 状态机用 DefaultCooldown。
	RetryAfter time.Duration
	// ResetAt 是额度恢复时刻(额度用完用)。零值 ⇒ 状态机用 now + DefaultQuotaCooldown。
	ResetAt time.Time
}

// Classify 把一次上游失败映射成 (Trigger, Params)。
//
// ⚠️ **两套时间线互不赋值**(规格 §4.1):
// 429 ⇒ 只设 Params.RetryAfter;额度用完 ⇒ 只设 Params.ResetAt。
//
// 哪怕 Failure 里两个时长都带着,只按分类取那一个 ——
// 混用会把「额度耗尽的号」提前拉起来再失败。
//
// ⚠️ **策略拒绝绝不进 403 计数**(规格 §4.2):它映射成 TriggerContentPolicy,
// 状态机那条路的 CountForbidden 恒为 false。
//
// ⚠️ **Params.Now 故意留零值** —— 由调用方(Scheduler.Release)用调度器的时钟填。
// 这里再取一次 time.Now() 就会有两个「现在」。
//
// ⚠️ **阈值与嫌疑窗口也不在这里设** —— 那是策略:
// Params.ForbiddenThreshold 归 P3-9,SuspectWindow 归 P3-4 的调度器默认值。
func (f Failure) Classify() (Trigger, Params) {
	var p Params
	switch f.Kind {
	case FailureUnauthorized:
		return TriggerUnauthorized, p
	case FailureRateLimited:
		p.RetryAfter = f.RetryAfter
		return TriggerRateLimited, p
	case FailureForbidden:
		return TriggerForbidden, p
	case FailureQuotaExhausted:
		p.ResetAt = f.ResetAt
		return TriggerQuotaExhausted, p
	case FailureContentPolicy:
		return TriggerContentPolicy, p
	default:
		// ⚠️ 分不出来的一律按「瞬时故障」:换号,但账号无罪(规格 §5.1 最后一行)。
		//	**FailureTransient 也走这里**(它与 default 同义,不必单开 case)。
		//	⚠️ default **不能删**:只留 case 的话,越界的 Kind 会落回**零值 TriggerLeased** ⇒ 静默出错。
		return TriggerTransient, p
	}
}

// SwitchAccount 判断这次失败要不要**换号**。
//
// ⚠️ **只有内容策略拒绝不换号**(规格 §5.1「不换号」)——
// 账号没问题,换号只是白白消耗别的号。
// 其余一律换号:401/429/403/额度用完/瞬时故障,当前号这次都用不了了。
func SwitchAccount(k FailureKind) bool {
	return k != FailureContentPolicy
}
```

---

## 三、桥包：认上游 sentinel（`internal/pool/errmap/errmap.go`，新文件，package `errmap`）

```go
// Package errmap 把 internal/imgapi 的上游错误翻译成 internal/pool 的失败分类。
//
// ⚠️ **本包是「桥」**:它同时依赖 internal/pool 与 internal/imgapi。
//
// 为什么需要它:规格 §12.3 规定「imgapi 不碰账号池」(imgapi 是账号池的**消费者**
// 不是依赖),所以 internal/pool 不能 import internal/imgapi;
// 而「上游错误 ⇒ 池的分类」这份对应关系又必须有**一份** —— 复制两份迟早漂。
//
// 另一个桥包是 internal/pool/imgquota(P3-6 的额度查询)。
//
// ⚠️ 本包**只读** internal/imgapi:分类规则归它所有,本包只做翻译。
package errmap

import (
	"errors"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
)

// From 把一个上游错误翻译成 pool.Failure。
//
// ⚠️ **分不出来的(5xx / 网络错 / 别的包的错)一律当 transient** ——
//
//	换号、账号无罪(规格 §5.1 最后一行)。
//
// ⚠️ 第二个返回值 false 只表示 **err 是 nil**(「没有失败」);
//
//	「分不出来」是 transient,不是 false。
//
// ⚠️ **判定顺序照规格 §12.5**:额度用完排在策略拒绝之前。
//
//	(桥包这边 Kind 只有一个值、不会同时命中两套,但顺序照写,
//	是为了让「顺序不能反」这条规矩在**每一条链路上都看得见**。)
func From(err error) (pool.Failure, bool) {
	if err == nil {
		return pool.Failure{}, false
	}
	var e *imgapi.Error
	if errors.As(err, &e) {
		switch {
		case errors.Is(err, imgapi.ErrUnauthorized):
			return pool.Failure{Kind: pool.FailureUnauthorized, Status: e.Status}, true
		case errors.Is(err, imgapi.ErrRateLimited):
			return pool.Failure{
				Kind:       pool.FailureRateLimited,
				Status:     e.Status,
				RetryAfter: e.RetryAfter,
			}, true
		case errors.Is(err, imgapi.ErrForbidden):
			return pool.Failure{Kind: pool.FailureForbidden, Status: e.Status}, true
		case errors.Is(err, imgapi.ErrQuotaExhausted):
			return pool.Failure{
				Kind:    pool.FailureQuotaExhausted,
				Status:  e.Status,
				ResetAt: e.ResetAt,
			}, true
		case errors.Is(err, imgapi.ErrContentPolicy):
			return pool.Failure{Kind: pool.FailureContentPolicy, Status: e.Status}, true
		}
		// ⚠️ 走到这儿 = 是 imgapi.Error,但 Kind 不认识 ——
		//	**5xx 时 Kind 就是 nil**(imgapi 的 kindForStatus 只认 401/403/429)。
		return pool.Failure{Kind: pool.FailureTransient, Status: e.Status}, true
	}
	// ⚠️ 不是 imgapi.Error(网络错 / context 取消 / 别的包的错)⇒ 瞬时故障。
	return pool.Failure{Kind: pool.FailureTransient}, true
}

// Map 是 From + Classify 的合体 —— 上层(网关)最常用的入口。
//
// ⚠️ err == nil ⇒ (零 Trigger,零 Params,false);
//
//	调用方**必须**先看第三个返回值,别拿零 Trigger 去调状态机。
func Map(err error) (pool.Trigger, pool.Params, bool) {
	f, ok := From(err)
	if !ok {
		// ⚠️ **写具名常量,不写字面量 0** ——
		//	state.go 的 iota 顺序一变,字面量 0 就悄悄变成另一个触发信号,
		//	而「零值 = TriggerLeased」这句话也就失真了。
		return pool.TriggerLeased, pool.Params{}, false
	}
	tr, p := f.Classify()
	return tr, p, true
}
```
```
```
```

---

## 四、端到端路径（这张卡真正的验收面）

```
上游错误 (imgapi.Error)
   │  errmap.From(err)          ← 桥包：认 sentinel
   ▼
pool.Failure{Kind, Status, RetryAfter, ResetAt}
   │  f.Classify()              ← 池侧：规则（两套时间线不串）
   ▼
(pool.Trigger, pool.Params)
   │  pool.SwitchAccount(kind)  ← 池侧：换不换号
   ▼
Scheduler.Release(ctx, lease, trigger, params)   ← P3-4：状态/租约/last_error/403 计数，一个事务
   ▼
落库：cooldown / need_refresh / suspect(+count) / quota_exhausted / fresh
```

**六条路径各自落到哪儿**（本卡的端到端测试要逐条钉住）：

| 上游 | Trigger | 落库状态 | 换号 |
|---|---|---|---|
| 401 | `TriggerUnauthorized` | `need_refresh` | 是 |
| 429 | `TriggerRateLimited` | `cooldown`（`until = now + retry_after`） | 是 |
| 403 | `TriggerForbidden` | `suspect`（`forbidden_count + 1`） | 是 |
| 额度用完 | `TriggerQuotaExhausted` | `quota_exhausted`（`until = ResetAt`） | 是 |
| 策略拒绝 | `TriggerContentPolicy` | `fresh`（**账号无罪**，`forbidden_count` **不变**） | **否** |
| 5xx / 网络错 | `TriggerTransient` | `fresh`（账号无罪） | 是 |

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试（`internal/pool/errors_test.go`，**包名 `pool_test`**）

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T1.1 | `TestClassify_Unauthorized` | 401 ⇒ `TriggerUnauthorized` |
| T1.2 | `TestClassify_RateLimitedCarriesRetryAfter` | 429 ⇒ `TriggerRateLimited`，且 `Params.RetryAfter` **等于上游给的值**（冷却时长不能丢） |
| T1.3 | `TestClassify_Forbidden` | 403 ⇒ `TriggerForbidden` |
| T1.4 | `TestClassify_QuotaExhaustedCarriesResetAt` | 额度 ⇒ `TriggerQuotaExhausted`，且 `Params.ResetAt` **等于上游给的值** |
| T1.5 | `TestClassify_ContentPolicy` | 策略 ⇒ `TriggerContentPolicy`（**不是** `TriggerForbidden`） |
| T1.6 | `TestClassify_TransientAndUnknown` | 瞬时与 `FailureUnknown` ⇒ `TriggerTransient` |
| T1.7 | `TestClassify_TwoTimelinesNeverCross` | 429 的 `Failure` **即使带着 `ResetAt`** ⇒ `Params.ResetAt` 仍是零；额度的 `Failure` **即使带着 `RetryAfter`** ⇒ `Params.RetryAfter` 仍是零（两套时间线不串） |
| T1.8 | `TestSwitchAccount_OnlyContentPolicyKeepsAccount` | 策略 ⇒ `false`；其余（401/429/403/额度/瞬时/未知）⇒ `true` |
| T1.9 | `TestClassify_LeavesNowAndThresholdsToCaller` | `Params.Now` 留零；`Params.ForbiddenThreshold` / `SuspectWindow` **不被映射设置**（归 P3-9 / P3-4） |
| T1.10 | `TestFailureKind_String` | 六种分类各有一个稳定短名；`FailureUnknown` ⇒ `"unknown"` |

### Task 2 的测试（`internal/pool/errmap/errmap_test.go`，**包名 `errmap_test`**）

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T2.1 | `TestFrom_Unauthorized` | `imgapi.ErrUnauthorized` ⇒ `FailureUnauthorized`，`Status` 带过来 |
| T2.2 | `TestFrom_RateLimitedKeepsRetryAfter` | `imgapi.ErrRateLimited` ⇒ `FailureRateLimited`，**`RetryAfter` 原样带过来**（30s） |
| T2.3 | `TestFrom_Forbidden` | `imgapi.ErrForbidden` ⇒ `FailureForbidden` |
| T2.4 | `TestFrom_QuotaExhaustedKeepsResetAt` | `imgapi.ErrQuotaExhausted` ⇒ `FailureQuotaExhausted`（**不是策略**），`ResetAt` 原样带过来 |
| T2.5 | `TestFrom_ContentPolicy` | `imgapi.ErrContentPolicy` ⇒ `FailureContentPolicy` |
| T2.6 | `TestFrom_UnknownKindIsTransient` | `&imgapi.Error{Status: 500}`（**`Kind == nil`**，5xx 的真实形态）⇒ `FailureTransient` |
| T2.7 | `TestFrom_NonImgapiErrorIsTransient` | 一个普通 `errors.New` ⇒ `FailureTransient` |
| T2.8 | `TestFrom_NilError` | `From(nil)` ⇒ `ok == false` |
| T2.9 | `TestEndToEnd_RateLimitedGoesCooldown` | 429 ⇒ 归还后落库 `cooldown`，`status_until = now + retry_after` |
| T2.10 | `TestEndToEnd_UnauthorizedGoesNeedRefresh` | 401 ⇒ 落库 `need_refresh` |
| T2.11 | `TestEndToEnd_ForbiddenGoesSuspectAndCounts` | 403 ⇒ 落库 `suspect`，且 `forbidden_count == 1` |
| T2.12 | `TestEndToEnd_QuotaExhaustedGoesQuotaExhausted` | 额度 ⇒ 落库 `quota_exhausted`，`status_until == ResetAt` |
| T2.13 | `TestEndToEnd_ContentPolicyKeepsAccountAndDoesNotCount` | 策略 ⇒ 落库 `fresh`，且 **`forbidden_count == 0`**（账号无罪） |
| T2.14 | `TestEndToEnd_TransientKeepsAccount` | 瞬时 ⇒ 落库 `fresh` |
| T2.15 | `TestMap_CombinesFromAndClassify` | `Map` 返回的 `(Trigger, Params)` 与 `From`+`Classify` 一致；`Map(nil)` ⇒ `ok == false` |
| T2.16 | `TestPoolPackageDoesNotImportImgapi` | ⚠️ **查 `internal/pool` 的**本地 import 闭包**：沿 `internal/pool/*.go` 的 import 递归跟进**本模块内**的包，断言闭包里任何文件都**没有** import `<module>/internal/imgapi` —— 钉住「池不依赖协议客户端」这条最容易被破的边界。⚠️ **只看直接 import 是不够的**：将来某个被池 import 的新包自己 import 了 imgapi，池就间接依赖协议客户端了，而只看一层的守卫**照样绿**（**会静默失效的守卫比没有守卫更坏**）。⚠️ 模块名**从 `go.mod` 读**（写死的话模块改名后守卫变成永绿空守卫）；⚠️ 包目录用 **`os.Getwd()` 兜底**（`go test -trimpath` 下 `runtime.Caller` 给的是模块相对路径）；⚠️ 扫不到任何文件 / 闭包里没有池自己的文件 ⇒ **硬失败**（不许变成永绿空守卫） |
| T2.17 | `TestMap_NilErrorTriggerCannotSilentlyTransition` | 把 `Map(nil)` 返回的 `(Trigger, Params)` 喂给一个 **`in_use` 账号**的 `Account.Step` ⇒ **必须报错**（不许静默迁移）—— ⚠️ `pool.Trigger` 的**零值是 `TriggerLeased`**（iota 从 0 起），所以「忽略 `Map` 的第三个返回值」会变成一次「领用」信号 ⇒ 把这条误用钉成**响亮地失败**（评审 §4.2）。⚠️ **「响亮」的前提是账号处于 `in_use`** —— 那正是归还路径上的状态；账号若是 `fresh`，`Step(TriggerLeased)` 是**合法迁移**（fresh → in_use）⇒ 不报错，而是静默领走（账本 M285） |
| T2.18 | `TestEndToEnd_ReleaseTouchesOnlyTheReturnedAccount` | **两个账号**（B 先插、A 后插 ⇒ A 的 id 更大；**只领 A**）⇒ 归还 A（429）后：A ⇒ `cooldown` + `last_error == "http_429"`；**B ⇒ `fresh` + `status_until` 为 NULL + `forbidden_count == 0` + `used_count == 0` + `last_error` 为空** —— 钉住「落库到**正确的那一行**」（库里只有一个号时这件事是平凡成立的）|

---

## 六、变异自证（**十五条都要自己跑，交不出证据等于没做**）

| # | 怎么改坏 | 哪个测试变红 | 红因 |
|---|---|---|---|
| **M1** | `Classify` 把 429 映射成 `TriggerTransient` | T1.2 | 触发类型不对（冷却变成换号了事） |
| **M2** | `Classify` 在 429 时**也**把 `f.ResetAt` 塞进 `Params` | T1.7 | 两套时间线串了 |
| **M3** | `Classify` 把额度映射成 `TriggerRateLimited` | T1.4 | 额度与冷却被混成一条线 |
| **M4** | `Classify` 把策略映射成 `TriggerForbidden` | T1.5 | 策略拒绝会进 403 计数（烧好号） |
| **M5** | `Classify` 把瞬时映射成 `TriggerContentPolicy` | T1.6 | 瞬时故障被当成「不该换号」 |
| **M6** | `Classify` 把 401 映射成 `TriggerRefreshFailed` | T1.1 | 401 直接判死（续期机会没了） |
| **M7** | `SwitchAccount` 对策略拒绝返回 `true` | T1.8 | 策略拒绝也换号（白烧别的号） |
| **M8** | `From` 把 `ErrRateLimited` 映射成 `FailureForbidden` | T2.2 | 限流被当成封禁 |
| **M9** | `From` 丢掉 `e.RetryAfter` | T2.2 | 冷却时长归零（号 0 秒后又被拉起来） |
| **M10** | `From` 把 `ErrQuotaExhausted` 映射成 `FailureContentPolicy` | T2.4 | 额度用完被当成策略拒绝（号被白踢） |
| **M11** | `From` 对 `Kind == nil` 返回 `FailureUnauthorized` | T2.6 | 5xx 被当成 token 失效（好号被踢去续期） |
| **M12** | `From` 对非 `imgapi.Error` 返回 `FailureContentPolicy` | T2.7 | 网络错被当成「不该换号」 |
| **M13** | `From(nil)` 返回 `ok == true` | T2.8 | 「没有失败」被当成失败 |
| **M14** | `From` 丢掉 `e.ResetAt` | T2.4 | 额度恢复时刻归零（兜底 6 小时，号白躺 6 小时） |
| **M15** | 在 `internal/pool/errors.go` 顶部 import `gptrgtry/internal/imgapi` —— ⚠️ **分三个变体，三个都要红**：**变体 a（普通 import）** ⇒ **编译红**（`imported and not used`）；**变体 b（空白导入 `_ "gptrgtry/internal/imgapi"`）** ⇒ **编译过**，T2.16 报出边界违规；**变体 c（传递依赖：造一个本模块内的新包，它 import imgapi，池 import 它）** ⇒ **编译过**，T2.16 报出闭包里出现了 imgapi | 变体 a：池一旦 import 协议客户端，这仓根本编不过；变体 b：边界守卫发现池**直接**依赖了协议客户端（规格 §12.3 的边界被破）；变体 c：边界守卫发现池**间接**依赖了协议客户端（只看一层就会漏掉的那一类） |

（合计 **十五条**；M1~M7 属 Task 1，M8~M15 属 Task 2 —— **M15 分三个变体** ⇒ Task 2 实跑 **10 次**变异。）

⚠️ **每条变异都要**：改坏 → 跑对应测试确认**红**且**红因与上表一致** → **还原**（pristine 副本 `cp` 回去 + `md5sum` 校验）。
⚠️ **变异脚本必须打印 anchor 命中次数，≠1 就中止**（账本 M234）。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

1. **P3-9（403 阈值）**：阈值来源是 `Params.ForbiddenThreshold` —— **本卡不设它**（映射层不碰阈值）。
   `Scheduler.Release` 在 `params.ForbiddenThreshold <= 0` 时用调度器配的值（P3-4 的 L19）。
2. **P3-10（额度用尽）**：本卡只**传**算好的 `ResetAt`；判定顺序（额度在策略之前）由 `internal/imgapi` 保证。
   `Params.ResetAt` 留零 ⇒ 状态机兜底 `now + DefaultQuotaCooldown`（6 小时，规格 §5.2 第 3 条）。
3. **P4-1（网关）**：拿到 `imgapi.Generate` 的错误后 ⇒ `errmap.Map(err)` 拿 `(Trigger, Params)`
   ⇒ `Scheduler.Release(ctx, lease, trigger, params)`；**要不要换号**问 `pool.SwitchAccount(kind)`。
   ⚠️ 网关**不要**自己写第二份映射。
   ⚠️ **`Map` 的第三个返回值必须先看** —— `pool.Trigger` 的**零值是 `TriggerLeased`**
   （`internal/pool/state.go` 的 iota 从 0 起）⇒ 忽略 `ok` 会把「没有失败」变成一次「领用」信号。
   （Task 2 的 T2.17 会钉住：这种误用喂给 `Account.Step` 必须**报错**，不是静默迁移。⚠️ 「报错」的前提是账号处于 `in_use` —— 归还路径上正是如此；账号若是 `fresh`，零值 Trigger 会被当成一次**合法领用**（账本 M285）。）
   ⚠️ **接线时必须补一条「真上游产物」的冒烟测试** —— 用**真的 `imgapi.Generate` 返回的错误**（不是手搓的 `&imgapi.Error{}`）过一遍 `errmap.Map` ⇒ 确认 401 真的翻成 `need_refresh`、429 真的带上 `RetryAfter`、额度真的带上 `ResetAt`。
   ⚠️ 原因：桥包**只认 `*imgapi.Error`**（`errors.As`）—— 上游若把 `Error` 改成**值类型**（或任何不带 `Unwrap` 的包装），`From` 会**静默退化**成 `FailureTransient` ⇒ **401 不再换号**（不报错、不崩，只是号一直吃 401）。那条冒烟测试就是这条降级的**红灯**。
   ⚠️ **协调方已用真 `imgapi` 产物独立验过一遍**（临时探针，已删、未提交）：真的 401 ⇒ `unauthorized`、真的 429（`Retry-After: 42`）⇒ `rate_limited` 且 **42 秒不丢**、真的 403 ⇒ `forbidden`、真的 500 ⇒ `transient`、access token **不进错误文本**。⇒ 但**探针没进仓**，P4-1 仍要补一条**常驻**的冒烟测试。
4. **P4-7（对外错误码）**：对外 HTTP 码按 `Kind` 映射：额度用完 ⇒ 429；策略拒绝 ⇒ 400；其余 ⇒ 502。
   ⚠️ 对外码与内部 `forbidden_count` **必须解耦**（规格 §4.2）。
5. **P3-13（后台续期工作者，本轮新建）**：401 → `need_refresh` 之后的**续期**归它 ——
   用 `refresh_token` 换新 token（`internal/auth` 的 `Refresh`）⇒ 成功写回并回 `fresh`；
   失败 ⇒ 打 `dead` 标签退池。⚠️ **401 绝不能走重新登录**（二次登录会吊销现有 token）。
6. **X-2（可观测性）**：日志里可以打 `Kind` / `Status` / 账号 id；**不能**打上游原文。

---

## 八、Task 划分

### Task 1: 池侧的失败词表与映射规则

**Files:**
- Create: `internal/pool/errors.go`
- Create: `internal/pool/errors_test.go`（**包名 `pool_test`**）

**Interfaces:**
- Consumes: `pool.Trigger`（P3-3 已有）、`pool.Params`（P3-3 已有）、`pool.DefaultCooldown` / `DefaultQuotaCooldown`（P3-3 已有）。
- Produces: `pool.FailureKind`（`FailureUnknown` / `FailureUnauthorized` / `FailureRateLimited` / `FailureForbidden` / `FailureQuotaExhausted` / `FailureContentPolicy` / `FailureTransient`）、`pool.Failure`、**`pool.Failure.Classify`（值接收者 —— `Failure` 与 `*Failure` 都能调）**、`pool.FailureKind.String`、`pool.SwitchAccount`。

**Notes:**
- ⚠️ **不 import `internal/imgapi`**（硬约束）。
- ⚠️ **不改 `internal/pool/state.go`**（词表与迁移规则是 P3-3 的，本卡只调用）。
- ⚠️ 测试文件包名必须是 **`package pool_test`**（`internal/pool/sqlite` 依赖 `internal/pool`，同包测试 import sqlite ⇒ import cycle）。

- [ ] **Step 1: 写失败的测试**（T1.1~T1.10 在 `internal/pool/errors_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/ -count=1` ⇒ 期望 FAIL（`Failure` 还不存在）
- [ ] **Step 3: 实施 `internal/pool/errors.go`**（照抄 §二）
- [ ] **Step 4: 跑测试确认通过**：`go test ./internal/pool/... -count=1` ⇒ 期望 PASS
- [ ] **Step 5: 跑变异 M1~M7** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验）
- [ ] **Step 6: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :<file> | gofmt -d` 对两个新增文件为空
- [ ] **Step 7: 提交**（显式路径）：
  ```bash
  git add internal/pool/errors.go internal/pool/errors_test.go
  git commit -m "feat(pool): 上游失败的池侧词表与映射规则 —— 429/401/403/额度/策略各走各的

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

**任务结果（完成的定义）**：
- 六个分类各自映射到正确的 `Trigger`；
- **两套时间线结构上不可能串**（429 只带 `RetryAfter`，额度只带 `ResetAt`）；
- 策略拒绝映射成 `TriggerContentPolicy`（**不进 403 计数**）；
- 换号判定只对策略拒绝返回 `false`；
- 本任务自己的 10 条测试全绿 + 7 条变异全红。

---

### Task 2: 桥包 `errmap` + 端到端落库路径

**Files:**
- Create: `internal/pool/errmap/errmap.go`
- Create: `internal/pool/errmap/errmap_test.go`（**包名 `errmap_test`**）
- Modify: `internal/pool/imgquota/imgquota.go`（**只改包注释**：「全仓唯一允许这么做的包」⇒「全仓两个桥包之一」）

**Interfaces:**
- Consumes: `pool.Failure` / `pool.FailureKind` / `pool.Failure.Classify`（**Task 1 的产物**，值接收者）、`pool.Trigger` / `pool.Params`（P3-3）、`pool.NewScheduler` / `Scheduler.Acquire` / `Scheduler.Release`（P3-4）、`pool.Store` / `pool.Account`（P3-1）、`imgapi.Error` / `imgapi.ErrUnauthorized` / `ErrRateLimited` / `ErrForbidden` / `ErrQuotaExhausted` / `ErrContentPolicy`（P2-5，**只读不改**）。
- Produces: `errmap.From(err) (pool.Failure, bool)`、`errmap.Map(err) (pool.Trigger, pool.Params, bool)`。

**Notes:**
- ⚠️ **本包是桥**：import `internal/pool` + `internal/imgapi` 都要 import。
- ⚠️ **只读 `internal/imgapi`** —— 不许改它的 sentinel、不许改它的分类规则。
- ⚠️ 测试要 import `internal/pool/sqlite`（真库）⇒ 测试文件在 `internal/pool/errmap/` 下，**没有 import cycle**（sqlite 不 import errmap）。
- ⚠️ 端到端测试要用**注入的固定时钟**（`sqlite.WithClock` + `SchedulerOptions.Now`），
  `status_until` 落库是**整数秒**（sqlite 的 `toDBTime` 截断）⇒ 断言要按秒比。

- [ ] **Step 1: 写失败的测试**（T2.1~T2.18 在 `internal/pool/errmap/errmap_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/errmap/ -count=1` ⇒ 期望 FAIL（`errmap` 还不存在）
- [ ] **Step 3: 实施 `internal/pool/errmap/errmap.go`**（照抄 §三）
- [ ] **Step 4: 改 `internal/pool/imgquota/imgquota.go` 的包注释**（照抄 §三 的包注释说明）
- [ ] **Step 5: 跑测试确认通过**：`go test ./internal/pool/... -count=1` ⇒ 期望 PASS
- [ ] **Step 6: 跑变异 M8~M15** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完**还原**
  ⚠️ **M15 要临时改 `internal/pool/errors.go`**（只加一行 import）—— 那是 **Task 1 的文件**，改完**立刻**用 pristine 副本 `cp` 回去 + `md5sum` 校验，**不许留在提交里**。
  ⚠️ **M15 分三个变体，三个都要红**（详见 §六 的 M15 行）：
  变体 a = **普通 import**（⇒ 编译红）；变体 b = **空白导入** `_ "gptrgtry/internal/imgapi"`（⇒ 编译过，T2.16 红）；
  变体 c = **传递依赖**（造一个本模块内的新包 import imgapi，池 import 它 ⇒ 编译过，T2.16 红）。⚠️ 变体 c 的临时新包**必须删干净**（`git status` 干净 + `go build ./...` 通过）。
- [ ] **Step 7: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :<file> | gofmt -d` 对改动文件为空
- [ ] **Step 8: 提交**（显式路径）：
  ```bash
  git add internal/pool/errmap/errmap.go internal/pool/errmap/errmap_test.go internal/pool/imgquota/imgquota.go
  git commit -m "feat(pool): 错误映射桥 —— 上游 sentinel 翻成池的分类,六条路径各自落库

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

**任务结果（完成的定义）**：
- 六个上游失败各自翻译成正确的池侧分类，**冷却时长与额度恢复时刻不丢**；
- 分不出来的一律 transient（5xx 的 `Kind == nil` 那一支）；
- 端到端：429→`cooldown`、401→`need_refresh`、403→`suspect`+计数、
  额度→`quota_exhausted`、策略→`fresh`+**不计数**、瞬时→`fresh`；
- 本任务自己的 **18 条测试**全绿 + 8 条变异全红（M8~M15，其中 M15 有**三个变体** ⇒ 实跑 10 次）。

---

## 明确**不做**的事（本卡范围外）

- **不做后台续期**（401 之后的 refresh 工作者）—— 归 **P3-13**（L11）。
- **不做对外错误码映射**（400 / 429 / 502）—— 归 **P4-7**。
- **不做 403 阈值配置** —— 归 **P3-9**。
- **不做额度到期回池** —— 归 **P3-10**（状态机与 `TriggerTimeElapsed` 已就位）。
- **不改 `internal/pool/state.go`**（词表与迁移规则是 P3-3 的）。
- **不改 `internal/imgapi`**（分类规则与脱敏是 P2-5 的）。
- **不改 `internal/pool/lease.go`**（归还与计数是 P3-4 的）。
- **不实现手机短信验证码、不碰真实账号**。
- **不碰 git 历史里的凭据残留**（P0-8 / X-1）—— 未获用户拍板前不得改写历史，也不得 push。
