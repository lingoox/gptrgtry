# P3-6 额度巡检（conversation/init） Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 造一个**额度巡检器** —— 定期读每个账号的 `image_gen` 额度（remaining / reset_after）并落库；顺带把存储层一个**表达不了「未知」的接口**（`SetQuota` 只收 `int`）修好。

**Architecture:** 两层。**巡检层**（`internal/pool/quota.go`，新建）只管**策略**：谁该查、查完写什么、失败了怎么办、隔多久查一次；它**不碰网络协议** —— 真正的查询通过 `QuotaProber` 接口注入。**桥接层**（`internal/pool/imgquota/`，新建）把 `pool.Account` 接到 `internal/imgapi` 的 `conversation/init` 上，并把 `imgapi.Quota` 翻成 `pool.QuotaInfo`。因为规格 §12.3 规定「imgapi 不碰账号池」，`internal/pool` **不能 import `internal/imgapi`** ⇒ 这两层之间必须隔一个**同时依赖两边的桥接包**。

**Tech Stack:** Go 1.25；`internal/pool`（契约 + 行为）；`internal/pool/sqlite`（`modernc.org/sqlite` v1.38.2，纯 Go 无 cgo）；`internal/imgapi`（`Client.Quota(ctx)` 已经能查 `/backend-api/conversation/init`）；`internal/browserfp`（指纹模板库）。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`。**验格式要看索引**：`git show :<file> | gofmt -d`（空 = 干净）。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** token / cookie / 邮箱一律不进错误文本。**本卡额外要求**：账号 id 可以进（不是凭据），**邮箱不行**。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。**
- **协调方提交必须用显式路径**（`git commit -- <路径>`），**绝不 `git add -A`**。
- **`internal/pool` 不 import `internal/imgapi`**（规格 §12.3：imgapi 是账号池的**消费者**而不是依赖）。
- **测试不要 `time.Sleep`**：需要「等一会儿」的地方一律注入时钟或注入 sleep 函数。

---

## 背景：这一卡在整条链上的位置

规格 §12.3 与用户的原始需求都要求「**账号额度用完要有恢复时间和标记状态**」。这条链分两截：

- **P3-6（本卡）**：**读到额度并落库** —— `image_remaining` / `image_reset_at` / `quota_checked_at` 三个字段。
- **P3-10**：把额度事实**变成状态** —— 额度为 0 ⇒ 标 `quota_exhausted` + `status_until = reset_at`，到期自动回池。

上游的额度查询接口**已经有了**（`internal/imgapi` 的 `Client.Quota(ctx)`，P2-3 做的）：它 POST `/backend-api/conversation/init`，从 `limits_progress` 里挑 `feature_name == "image_gen"` 的那项，读 `remaining` 与 `reset_after`。**不消耗生图次数** ⇒ 可以放心轮询。

但**没有人调用它**，账号表里的额度字段永远是空的。本卡就是把那根线接上。

⚠️ **三个「额度」概念要分清**：

| 概念 | 字段 | 含义 |
|---|---|---|
| 剩余次数 | `image_remaining` | 还能生成几张图。**`0` = 用完了**，**`nil` = 未知**（还没查过，或上游没报限额） |
| 重置时刻 | `image_reset_at` | 额度什么时候回来。零值 = 未知 |
| 上次查询时刻 | `quota_checked_at` | 上次**查成功**的时刻。零值 = 没查过 |

**`0` 与 `nil` 必须能分开** —— `pool.Account.ImageRemaining` 是 `*int` 就是为了这件事（模型注释原文：「0 = 用完了(要下架)，未知 = 还没查过(不能当成 0 处理)」）。

---

## 一、关键决定（本卡已拍板，实施者照做）

| # | 决定 | 理由 |
|---|---|---|
| **L1** | **`internal/pool` 不 import `internal/imgapi`。** 额度查询通过 `QuotaProber` 接口注入。 | 规格 §12.3 明文：imgapi 是账号池的**消费者**。反过来 import 会让那条边界变成谎言（`internal/pool/model.go` 的注释已经这么写着了）。 |
| **L2** | 新建**桥接包 `internal/pool/imgquota/`**：它**同时**依赖 `internal/pool` 与 `internal/imgapi`，是全仓**唯一**允许这么做的包。 | L1 的必然结果。放在 `internal/pool/` 下面是因为它服务的是账号池；包注释里要写明这条边界的来历。 |
| **L3** | **`pool.Store.SetQuota` 的 `remaining` 参数改成 `*int`**（`nil` = 未知/无限，存 NULL）。 | 现在这个签名**表达不了「未知」** —— 它只能写一个整数。巡检遇到「上游没报限额」的账号（`imgapi.Quota.HasLimit == false`）时只能写 `0` ⇒ **那个号会被当成「额度用完」** ⇒ 正是模型注释里警告的误判。`Account.ImageRemaining` 本来就是 `*int`，存储层却写不进去 —— 这是个实打实的接口缺口。 |
| **L4** | `QuotaInfo.Remaining` 是 `*int`：`nil` = 未知/不限量；`ResetAt` 零值 = 未知。 | 与 `Account.ImageRemaining` 同一套语义。 |
| **L5** | **一个时间旋钮 `Interval`**（默认 **30 分钟**）：既是「同一个账号两次巡检的最小间隔」，也是「一轮巡检的周期」。 | 「轮询频率不能太高，否则本身会被上游限流」是本卡的坑。少一个旋钮少一份错配。 |
| **L6** | **跳过规则**：① `quota_checked_at` 距今不足 `Interval` ⇒ 跳过；② 状态是 `banned` / `dead` / `disabled` ⇒ 跳过。 | ①靠**数据模型**（`quota_checked_at`）保证频率，不靠调用方自觉；②人工排除的号查了也没用，还白耗上游额度。**`quota_exhausted` 的号要查** —— 正是要知道它什么时候恢复。 |
| **L7** | **探测失败不写库**：`quota_checked_at` 保持旧值 ⇒ 下一轮还会再查它。失败只出现在巡检报告里。 | 「查不到」与「查到是 0」必须分开。写 0 会把好号误判成用完；写 `last_error` 又要用 `UpdateAccount` 做读-改-写，**会把并发更新的额度抹掉** ⇒ 不写。 |
| **L8** | **一个账号失败不中断整轮** —— 记进报告，继续查下一个。 | 一个坏号不该毁掉整轮巡检。 |
| **L9** | **失败明细里只有账号 id + 脱敏后的原因**，**绝不出现邮箱**。 | 邮箱是凭据。`QuotaProber` 的契约里写死：返回的 error 不得含 token / cookie / 邮箱。 |
| **L10** | **巡检**不改账号状态**。只落额度三个字段。 | 「标记状态」是 P3-10 的活（P3-10 的依赖就是 P3-6）。中间态（P3-10 上线前，额度为 0 的号仍会被取到）是已知的、可以接受的。 |
| **L11** | **串行巡检**，账号之间 sleep `PerAccountDelay`（默认 **1 秒**，可注入）。⚠️ **测试要断言时长 ⇒ 必须设一个非零值**（如 `5*time.Millisecond`）：`NewQuotaChecker` 把 `<= 0` 一律换成 1 秒，**「置 0」不是「不延迟」**。 | 一次一个账号 ⇒ 不撞上游限流、行为可预期。并发留给 P4/P5。 |
| **L12** | **`Run(ctx, report)` 自己不起 goroutine** —— 谁需要谁 `go checker.Run(ctx)`。 | 进程生命周期归 P4（P3-4 的 L15 已定：不做后台定时回收器）。 |
| **L13** | `QuotaCheckerOptions` 带 `Now func() time.Time` 与 `Sleep func(ctx, d) error` 两个注入点。 | 测试不能 `time.Sleep`（flaky 的根源）。`Now` 还要与 store 的时钟**对齐**（见 §三 3.2）。 |
| **L14** | **桥接包同时提供 `NewClient(acc)`**（账号 → `*imgapi.Client` 的映射），P4-1 建客户端时**必须复用它**，不要自己再写一遍。 | 「账号 → 客户端」的映射规则（用哪个 device_id、session_id 怎么回落、指纹从哪来）复制两份迟早漂 —— `internal/pool/model.go` 开头就是这么告诫的。 |

---

## 二、存储层要改的一处（L3：`SetQuota` 的 `*int`）

现在（`internal/pool/store.go`）：

```go
	// SetQuota 记一次额度查询结果。
	SetQuota(ctx context.Context, id int64, remaining int, resetAt time.Time) error
```

**改成**：

```go
	// SetQuota 记一次额度查询结果。
	//
	// ⚠️ **remaining 是指针**:nil = 未知(还没查过,或上游没报限额),
	// 0 = 额度用完了 —— **两者必须能分开**。
	// 把它写成普通 int 的话,「未知」只能落成 0,
	// 于是「没查到额度」的号会被当成「额度用完」而白下架。
	SetQuota(ctx context.Context, id int64, remaining *int, resetAt time.Time) error
```

实现（`internal/pool/sqlite/sqlite.go` 的 `SetQuota`）：

```go
func (s *Store) SetQuota(ctx context.Context, id int64, remaining *int, resetAt time.Time) error {
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET image_remaining = ?, image_reset_at = ?, quota_checked_at = ?, updated_at = ?
WHERE id = ?`,
		nullInt(remaining), toDBTime(resetAt), toDBTime(now), toDBTime(now), id,
	)
	if err != nil {
		return fmt.Errorf("写额度 id=%d: %w", id, err)
	}
	return checkAffected(res, id)
}
```

⚠️ `nullInt` 是该包里现成的辅助函数（`nullInt(v *int) any`）—— **不要另写一个**。

⚠️ 唯一受影响的调用点：`internal/pool/sqlite/sqlite_test.go` 里的 `TestSetQuota`（`st.SetQuota(ctx, id, 42, resetAt)` ⇒ 改成传 `&fortyTwo`）。全仓**没有**别的实现（没有 mock Store），所以改动面就这三处：`store.go` / `sqlite.go` / `sqlite_test.go`。

---

## 三、巡检流程

```
Sweep(ctx)
  ├─ ListAccounts(ctx)                       ← 全部账号（按 id 升序）
  ├─ for each 账号:
  │    ├─ skip？ ── 是 ──► Skipped++，下一个
  │    ├─ (不是第一个探测) sleep PerAccountDelay
  │    ├─ prober.ProbeQuota(ctx, acc)
  │    │    ├─ 出错 ──► Failed++、记 Failures、**不写库**、下一个
  │    │    └─ 成功 ──► store.SetQuota(id, q.Remaining, q.ResetAt)
  │    │                 ├─ 出错 ──► Failed++、记 Failures、下一个
  │    │                 └─ 成功 ──► Checked++
  └─ 返回 QuotaSweepReport
```

### 3.1 为什么「探测失败不写库」

两种「查不到」必须分开：

- **查到了，是 0** ⇒ 额度用完了 ⇒ 写 0。
- **没查到**（网络断了、401、限流）⇒ **什么都不知道** ⇒ 写 0 就是撒谎。

不写库 ⇒ `quota_checked_at` 保持旧值 ⇒ 下一轮 `Sweep` 的跳过规则不会跳过它 ⇒ 自动重试。**「查不到」这件事本身由 `quota_checked_at` 的陈旧度表达**，不需要额外的字段。

### 3.2 时钟要对齐

跳过规则拿的是**巡检器的 `now`** 去比**库里的 `quota_checked_at`**（那是**存储层自己的时钟**写进去的）。生产里两者都是墙钟 ✓；**测试里必须对齐**：

- 存储层：`sqlite.Open(dsn, sqlite.WithClock(func() time.Time { return baseTime }))`
- 巡检器：`QuotaCheckerOptions.Now = func() time.Time { return baseTime }`

不对齐的话，跳过规则会失真（测试就会莫名其妙地跳过或重复查）。

### 3.3 三个时间线不要混

- **巡检时刻**：本卡。只读额度、写额度三个字段。
- **状态时刻**（P3-3/P3-8/P3-10）：把额度事实变成 `status` / `status_until`。**本卡不动。**
- **请求时刻**（P4）：真正去生图时上游也会报额度，那是另一条链路。

---

## 四、API 全文（照抄）

### 4.1 `internal/pool/quota.go`（新文件，package `pool`）

```go
package pool

import (
	"context"
	"errors"
	"time"
)

// QuotaInfo 是一个账号的生图额度。
type QuotaInfo struct {
	// Remaining 是剩余可生成次数。
	//
	// ⚠️ **nil = 未知**(还没查过,或上游没报限额)——
	// 与 0(额度用完了)必须能分开,理由见 Account.ImageRemaining 的注释。
	Remaining *int
	// ResetAt 是额度重置时刻;零值 = 未知。
	ResetAt time.Time
}

// QuotaProber 查一个账号的生图额度。
//
// ⚠️ **实现方必须保证返回的 error 里不含 token / cookie / 邮箱** ——
// 调用方会把它写进巡检报告。
type QuotaProber interface {
	// ProbeQuota 查这个账号的额度。
	ProbeQuota(ctx context.Context, acc Account) (QuotaInfo, error)
}

// QuotaFailure 是一次失败的探测。
type QuotaFailure struct {
	// ID 是账号 id。
	//
	// ⚠️ **不是邮箱** —— 邮箱是凭据,一律不进报告。
	ID int64
	// Reason 是**已脱敏**的短描述。
	Reason string
}

// QuotaSweepReport 是一次巡检的结果。
type QuotaSweepReport struct {
	// Checked 是成功查到并落库的账号数。
	Checked int
	// Skipped 是因为「刚查过」或「人工排除」而跳过的账号数。
	Skipped int
	// Failed 是探测失败(网络/鉴权/写库失败)的账号数。
	Failed int
	// Failures 是失败的明细。
	Failures []QuotaFailure
}

// QuotaChecker 是额度巡检器。
type QuotaChecker struct {
	store    Store
	prober   QuotaProber
	now      func() time.Time
	sleep    func(ctx context.Context, d time.Duration) error
	interval time.Duration
	delay    time.Duration
}

// QuotaCheckerOptions 是巡检器的可调项;零值即可用。
type QuotaCheckerOptions struct {
	// Interval 是同一个账号两次巡检之间的最小间隔,
	// 也是 Run 的巡检周期。默认 DefaultQuotaInterval(30 分钟)。
	//
	// ⚠️ 这是「轮询频率不能太高」这条约束的落点:
	// 靠 quota_checked_at(上次查成功的时刻)判断,不是靠调用方自觉。
	Interval time.Duration
	// PerAccountDelay 是一轮里两个**探测**之间的间隔;
	// 默认 DefaultQuotaDelay(1 秒)。
	//
	// ⚠️ **置 0 不等于「不延迟」**:NewQuotaChecker 把 <= 0 一律换成 1 秒。
	// 想在测试里断言「sleep 了多久」,就设一个**非零**的值(如 5ms);
	// 想真的不延迟,靠**注入的假 Sleep** —— 假实现不真等,时长只是个记录值。
	PerAccountDelay time.Duration
	// Now 是时钟;nil = time.Now。
	Now func() time.Time
	// Sleep 是等待函数;nil = 默认实现(可被 ctx 打断)。
	//
	// ⚠️ 测试注入一个计数用的假实现,不要 time.Sleep —— sleep 是 flaky 的根源。
	Sleep func(ctx context.Context, d time.Duration) error
}

const (
	// DefaultQuotaInterval 是默认的巡检间隔。
	DefaultQuotaInterval = 30 * time.Minute
	// DefaultQuotaDelay 是一轮里两个探测之间的默认间隔。
	DefaultQuotaDelay = 1 * time.Second
)

// NewQuotaChecker 构造巡检器。
func NewQuotaChecker(store Store, prober QuotaProber, opts QuotaCheckerOptions) *QuotaChecker {
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultQuotaInterval
	}
	delay := opts.PerAccountDelay
	if delay <= 0 {
		delay = DefaultQuotaDelay
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	sleep := opts.Sleep
	if sleep == nil {
		sleep = sleepCtx
	}
	return &QuotaChecker{
		store: store, prober: prober,
		now: now, sleep: sleep,
		interval: interval, delay: delay,
	}
}

// Refresh 查一个账号的额度并落库。
//
// ⚠️ 探测失败 ⇒ **不写库**(quota_checked_at 保持旧值 ⇒ 下轮还会再查)。
func (c *QuotaChecker) Refresh(ctx context.Context, id int64) (QuotaInfo, error) {
	if c.store == nil {
		return QuotaInfo{}, errors.New("巡检器没有存储层")
	}
	if c.prober == nil {
		return QuotaInfo{}, errors.New("巡检器没有额度查询器")
	}
	acc, err := c.store.GetAccount(ctx, id)
	if err != nil {
		return QuotaInfo{}, err
	}
	q, err := c.prober.ProbeQuota(ctx, acc)
	if err != nil {
		return QuotaInfo{}, err
	}
	if err := c.store.SetQuota(ctx, id, q.Remaining, q.ResetAt); err != nil {
		return QuotaInfo{}, err
	}
	return q, nil
}

// Sweep 巡检所有「该查」的账号。
//
// ⚠️ **一个账号失败不会中断整轮** —— 一个坏号不该毁掉整轮巡检。
// ⚠️ **探测失败不写库** —— 见 §三 3.1。
func (c *QuotaChecker) Sweep(ctx context.Context) (QuotaSweepReport, error) {
	var rep QuotaSweepReport
	if c.store == nil {
		return rep, errors.New("巡检器没有存储层")
	}
	if c.prober == nil {
		return rep, errors.New("巡检器没有额度查询器")
	}
	accs, err := c.store.ListAccounts(ctx)
	if err != nil {
		return rep, err
	}
	now := c.now()
	probed := 0
	for _, acc := range accs {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if c.skip(acc, now) {
			rep.Skipped++
			continue
		}
		// 账号之间的间隔:只在**探测**之间等,跳过的账号不占时间。
		if probed > 0 && c.delay > 0 {
			if err := c.sleep(ctx, c.delay); err != nil {
				return rep, err
			}
		}
		probed++
		q, err := c.prober.ProbeQuota(ctx, acc)
		if err != nil {
			rep.failed(acc, err)
			continue
		}
		if err := c.store.SetQuota(ctx, acc.ID, q.Remaining, q.ResetAt); err != nil {
			rep.failed(acc, err)
			continue
		}
		rep.Checked++
	}
	return rep, nil
}

// failed 记一次失败(不写库)。
func (r *QuotaSweepReport) failed(acc Account, err error) {
	r.Failed++
	r.Failures = append(r.Failures, QuotaFailure{
		ID:     acc.ID,
		Reason: err.Error(),
	})
}

// skip 判断这个账号这次要不要查。
func (c *QuotaChecker) skip(acc Account, now time.Time) bool {
	// 人工排除的号查了也没用(而且不该消耗上游额度)。
	switch acc.Status {
	case StatusBanned, StatusDead, StatusDisabled:
		return true
	}
	// 刚查过就别再查 —— 「轮询频率不能太高」这条约束的落点。
	if !acc.QuotaCheckedAt.IsZero() && now.Sub(acc.QuotaCheckedAt) < c.interval {
		return true
	}
	return false
}

// Run 周期性地巡检,直到 ctx 结束。
//
// ⚠️ **它自己不起 goroutine** —— 谁需要谁 `go checker.Run(ctx)`。
// 进程生命周期归 P4(P3-4 的 L15 已定)。
//
// ⚠️ 每一轮的结果通过 report 回调交出去(report 可以是 nil)。
// 巡检本身的错误**不让循环停下** —— 下一轮再试。
func (c *QuotaChecker) Run(ctx context.Context, report func(QuotaSweepReport, error)) error {
	t := time.NewTicker(c.interval)
	defer t.Stop()
	for {
		rep, err := c.Sweep(ctx)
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

// sleepCtx 是默认的等待实现:可被 ctx 打断。
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
```

### 4.2 `internal/pool/imgquota/imgquota.go`（新文件，package `imgquota`）

```go
// Package imgquota 把账号池的账号接到 imgapi 的额度查询上。
//
// ⚠️ **本包是「桥」**:它同时依赖 internal/pool 与 internal/imgapi,
// 是全仓唯一允许这么做的包。
//
// 为什么需要它:规格 §12.3 规定「imgapi 不碰账号池」(imgapi 是账号池的消费者),
// 所以 internal/pool 不能 import internal/imgapi;
// 而「账号 → imgapi 客户端」的映射又必须有一份 ——
// 复制两份迟早漂(见 internal/pool/model.go 开头的告诫)。
//
// 本包提供两样东西:
//   - NewClient:账号 → imgapi 客户端的映射(P4-1 建客户端时复用它);
//   - Prober:实现 pool.QuotaProber,查 image_gen 额度。
package imgquota

import (
	"context"

	"gptrgtry/internal/imgapi"
	"gptrgtry/internal/pool"
)

// Prober 用 imgapi 查生图额度。
type Prober struct {
	// BaseURL 覆盖后端根;留空用 imgapi.DefaultBaseURL。
	// 测试用它指向 httptest 假服务器。
	BaseURL string
}

// NewProber 构造额度查询器。
func NewProber() *Prober { return &Prober{} }

// NewClient 按账号的身份造一个生图客户端。
//
// ⚠️ **这是「账号 → 客户端」的唯一映射** —— P4-1 建客户端时用这个,
// 不要自己再写一遍(规则复制两份迟早漂)。
func NewClient(acc pool.Account) (*imgapi.Client, error) {
	id, err := acc.Identity()
	if err != nil {
		return nil, err
	}
	return imgapi.New(imgapi.Config{
		AccessToken: acc.AccessToken,
		Proxy:       acc.ProxyURL,
		Fingerprint: id.Template,
		DeviceID:    id.DeviceID,
		// ⚠️ 用 EffectiveSessionID:空 SessionID 时回落到 DeviceID,
		// 但**不能是空串**(空串会被当成「没有会话」)。
		SessionID: id.EffectiveSessionID(),
	})
}

// ProbeQuota 查这个账号的生图额度。
//
// ⚠️ **上游没报 image_gen 限额时返回 Remaining == nil** ——
// 不是 0。0 是「额度用完了」,两者必须能分开。
func (p *Prober) ProbeQuota(ctx context.Context, acc pool.Account) (pool.QuotaInfo, error) {
	c, err := NewClient(acc)
	if err != nil {
		return pool.QuotaInfo{}, err
	}
	if p.BaseURL != "" {
		c.BaseURL = p.BaseURL
	}
	q, err := c.Quota(ctx)
	if err != nil {
		return pool.QuotaInfo{}, err
	}
	out := pool.QuotaInfo{ResetAt: q.ResetAt}
	if q.HasLimit {
		remaining := q.Remaining
		out.Remaining = &remaining
	}
	return out, nil
}
```

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试（`internal/pool/sqlite/sqlite_test.go`，**包名 `sqlite`**，改现有 `TestSetQuota`）

| # | 测试名 | 断言 |
|---|---|---|
| T1.1 | `TestSetQuota_NilRemainingStoresNull` | `SetQuota(id, nil, resetAt)` ⇒ 读回来 `ImageRemaining == nil` |
| T1.2 | `TestSetQuota_ZeroRemainingStoresZero` | `SetQuota(id, &zero, resetAt)` ⇒ `ImageRemaining != nil` 且 `*ImageRemaining == 0` —— **0 与 nil 必须能分开** |
| T1.3 | `TestSetQuota_WritesResetAtAndCheckedAt` | `ImageResetAt` 等于传入的 `resetAt`；`QuotaCheckedAt` 非零 |
| T1.4 | `TestSetQuota_UnknownAccount` | 不存在的 id ⇒ 报错（`ErrNotFound` 语义） |
| T1.5 | `TestSetQuota_OverwritesPreviousValue` | 先写 5，再写 `nil` ⇒ 变 `nil`（不是残留 5） |

### Task 2 的测试（`internal/pool/quota_test.go`，**包名 `pool_test`**）

⚠️ **必须是 `package pool_test`**：`internal/pool/sqlite` 依赖 `internal/pool`，同包测试再 import sqlite 会 **import cycle**。

| # | 测试名 | 断言 |
|---|---|---|
| T2.1 | `TestQuotaChecker_RefreshStoresQuota` | 假 prober 返回 `remaining=3` + `resetAt` ⇒ 库里 `image_remaining == 3`、`image_reset_at == resetAt`、`quota_checked_at` 非零 |
| T2.2 | `TestQuotaChecker_RefreshUnknownStoresNull` | prober 返回 `Remaining == nil` ⇒ 库里 `image_remaining == nil`（**不是 0**） |
| T2.3 | `TestQuotaChecker_RefreshProberErrorDoesNotWrite` | prober 报错 ⇒ 报错返回，且库里 `quota_checked_at` **仍是零值**（没写） |
| T2.4 | `TestQuotaChecker_RefreshUnknownAccount` | id 不存在 ⇒ 报错 |
| T2.5 | `TestQuotaChecker_SweepProbesAllAccounts` | 3 个号（都没查过）⇒ `Checked == 3` |
| T2.6 | `TestQuotaChecker_SweepSkipsRecentlyChecked` | 一个号的 `quota_checked_at` = now ⇒ `Skipped == 1`、`Checked == 0` |
| T2.7 | `TestQuotaChecker_SweepSkipsHumanExcluded` | `banned` / `dead` / `disabled` 各一个 ⇒ 都被跳过（`Skipped == 3`） |
| T2.8 | `TestQuotaChecker_SweepContinuesAfterFailure` | 中间那个号探测失败 ⇒ `Failed == 1`、`Checked == 2`（其余照查） |
| T2.9 | `TestQuotaChecker_SweepFailureLeavesQuotaUnwritten` | 失败的号 `quota_checked_at` 保持零值（下一轮还会查它） |
| T2.10 | `TestQuotaChecker_SweepFailureHasNoEmail` | 账号邮箱是 `user@example.com` ⇒ `Failures` 里只有 id，**文本不含邮箱** |
| T2.11 | `TestQuotaChecker_SweepSleepsBetweenProbes` | 注入一个计数的假 `Sleep` ⇒ 2 个探测 ⇒ `Sleep` 被调用 **1 次**，且时长等于 `PerAccountDelay`。⚠️ `PerAccountDelay` **必须设非零值**（如 `5*time.Millisecond`）—— 置 0 会被 `NewQuotaChecker` 换成 1 秒，断言就对不上了；真不等待靠**假 `Sleep` 本身不真等** |
| T2.12 | `TestQuotaChecker_SweepRespectsContextCancel` | ctx 取消 ⇒ `Sweep` 返回 `ctx.Err()`；**且**第二个号**没有被探测**（假 prober 的调用次数 = 1）。⚠️ **取消的时机有讲究**（见下方「T2.12 的取消时机」）：必须在**第一次探测时**取消、且账号数 ≥ 2，否则 M11 那条变异**变不红** |
| T2.13 | `TestQuotaChecker_RunLoopsUntilContextDone` | 短的 `Interval`（如 `time.Millisecond`）⇒ `Run` 至少跑了两轮（用 report 回调计数）后返回 `ctx.Err()`。⚠️ `Run` 的循环由 **ticker（`c.interval`）**驱动、**不是**由 `Sleep` 驱动 ⇒ 用**短的真实 `Interval`**，由 report 回调在第 2 次被调用时 cancel 掉 ctx |
| T2.14 | `TestQuotaChecker_RefreshDoesNotChangeStatus` | 巡检前后账号的 `status` / `status_until` **不变**（L10 的边界护栏） |
| T2.15 | `TestQuotaChecker_ProberContractErrorTextIsUsedAsIs` | 假 prober 返回一个**干净的**错误 ⇒ `Failures[0].Reason` 含它，且**不含账号邮箱** |

#### T2.12 的取消时机（**写错了 M11 那条变异就变不红**）

`Sweep` 里 ctx 检查的位置是**循环体内**：

```
for _, acc := range accs {
    if err := ctx.Err(); err != nil { return rep, err }   ← M11 要拿掉的就是这一行
    ...
}
```

要让它**真的被命中**，ctx 必须在**循环跑到第二次迭代时**已经是取消态：

- ✅ **正确写法**：账号数 ≥ 2；假 prober 在**第一次**被调用时把 ctx 取消。
  真实实现 ⇒ 第二次迭代开头的 `ctx.Err()` 命中 ⇒ `Sweep` 返回 `ctx.Err()`（T2.12 绿）；
  M11 变异（拿掉那行）⇒ 第二次迭代照跑 ⇒ 循环走完返回 `nil` ⇒ **T2.12 变红** ✓
- ❌ **错误写法一**：**调用 `Sweep` 之前**就取消 ctx ⇒ `ListAccounts(ctx)` 先失败
  ⇒ 根本走不到循环里的检查 ⇒ M11 变异前后**返回值一样** ⇒ **变异永远不红**。
- ❌ **错误写法二**：假 `Sleep` 在 ctx 取消时**返回 `ctx.Err()`** ⇒ M11 变异下
  `Sweep` 仍然返回 `ctx.Err()` ⇒ **变异不红**。
  ⇒ **假 `Sleep` 必须忽略 ctx、固定返回 `nil`**（它只是个计数器）。

⚠️ 这正是硬约束 13（「变异自证的要求必须与实现路径自洽」）要求的：M11 要的证据是
「拿掉 `ctx.Err()` 检查 ⇒ 用例变红」，那用例**必须真的走到那行检查**。

`internal/pool/imgquota/imgquota_test.go`（**包名 `imgquota`** 或 `imgquota_test` 皆可）：

⚠️ **imgquota 的测试夹具有两个坑**（不钉死就拿不到该有的红）：
- **账号的 `session_id` 必须与 `device_id` 不同** —— `imgapi` 在 `SessionID` 为空时**回落成 `DeviceID`**（`imgapi.go:108-111`）。
  若夹具里两者相同 ⇒ M15（`imgquota` 不带 `SessionID`）**变不红**。
- **账号的 `proxy_url` 必须留空** —— `imgapi.New` 会把非空 `Proxy` 设成真代理
  ⇒ 请求发不到 `httptest` 假服务器 ⇒ 测试会以「连不上」失败，而不是断言失败。

| # | 测试名 | 断言 |
|---|---|---|
| T2.16 | `TestProber_ReadsImageGenLimit` | httptest 返回 `limits_progress` 里含 `image_gen` ⇒ `Remaining != nil && *Remaining == 5`；`ResetAt` 与 fixture 里的时刻**完全相等**（带小数，不截断） |
| T2.17 | `TestProber_NoImageGenLimitYieldsUnknown` | 没有 `image_gen` 项 ⇒ `Remaining == nil`（**不是 0**） |
| T2.18 | `TestProber_ZeroRemainingIsZeroNotNil` | `image_gen` 的 `remaining` 是 0 ⇒ `Remaining != nil && *Remaining == 0` |
| T2.19 | `TestProber_HTTPErrorReturnsError` | 401 ⇒ 报错，且错误文本**不含** access token。⚠️ **假服务器要回显 `Authorization` 头的值** —— 否则「不含 token」是**恒真**断言（响应体里本来就没有） |
| T2.20 | `TestNewClient_UsesAccountIdentity` | 账号的 `device_id` / `session_id` / 指纹 UA ⇒ httptest 收到的请求头里能对上（`oai-device-id`、`oai-session-id`、`User-Agent`）。⚠️ 夹具的 `session_id` **必须与 `device_id` 不同**（否则 M15 变不红） |
| T2.21 | `TestProber_UnknownTemplateErrors` | 账号的 `fingerprint_id` 不存在 ⇒ 报错（`Account.Identity()` 的那条） |
| T2.22 | `TestQuotaChecker_SweepProbesQuotaExhausted` | 一个 `quota_exhausted` 的号 ⇒ **要查**（`Checked == 1`、`Skipped == 0`）—— **L6 的例外**：额度用完的号正是要知道它什么时候恢复 |
| T2.23 | `TestQuotaChecker_SweepDoesNotChangeStatus` | `Sweep` 前后账号的 `status` / `status_until` **不变**（L10 在 **`Sweep` 这条主路径**上的护栏 —— T2.14 只护住了 `Refresh`） |
| T2.24 | `TestQuotaChecker_PerAccountDelayDefaultsToOneSecond` | `PerAccountDelay` 置 **0** ⇒ 实际用的间隔是 **1 秒**（L11：「**置 0 不是不延迟**」） |

---

## 六、变异自证（**二十一条都要自己跑，交不出证据等于没做**）

做法：按下面的描述**故意改坏实现**，跑对应测试，确认**它真的变红**，且**红因与被测的那条约束对得上**；**还原**后再跑一遍确认变绿。

⚠️ **还原命令的坑**（账本 **M173**，P3-6 的复现）：`git checkout -- <文件>` **只对「已跟踪且本次没改过语义」的文件才安全**：
  - **未跟踪的新文件**（Task 2 的 `internal/pool/quota.go`、`internal/pool/imgquota/imgquota.go`）
    ⇒ `git checkout` 是**空操作** ⇒ 变异**还原不掉** ⇒ 后面跑的测试跑的是**改坏的实现**。
  - **已跟踪但本次改过的文件**（Task 1 的 `internal/pool/sqlite/sqlite.go`、`sqlite_test.go`）
    ⇒ `git checkout` 会把**本次的改动一起退掉**（连签名改动与新写的测试一起）⇒ **包编译不过**。
  ⇒ **正确做法**：动手改之前先 `cp <文件> <临时目录>/<名字>.pristine` 留一份 pristine 副本，
    改完 `cp` 回去，并用 `md5sum` 校验还原到位；**不要**依赖 `git checkout --`。

⚠️ **写变异前先自己算一遍这个变异会不会改变可观察行为**（账本 M138 的教训：协调方自己指定过一条**恒等变换**的变异，实施者只能诚实报出 GREEN）。下面每一条都设计成**一定会红**。

| # | 变异 | 期望变红的测试 | 红因应该是 |
|---|---|---|---|
| **M1** | `SetQuota` 里把 `nullInt(remaining)` 换成写 `0` | T1.1 | 未知被写成了 0 |
| **M2** | `SetQuota` 忽略 `remaining`，永远写 5 | T1.2 / T1.5 | 值对不上；重写也没生效 |
| **M3** | `Refresh` 查完**不调** `SetQuota` | T2.1 | 库里额度字段还是空 |
| **M4** | `Refresh` 把 `nil` 的 `Remaining` 落成 `0` | T2.2 | 未知被写成 0 |
| **M5** | `Refresh` 探测失败时**也调** `SetQuota`（把零值写进去） | T2.3 | `quota_checked_at` 变成了非零（说明写过了）。⚠️ **只覆盖 `Refresh` 那条路径** —— `Sweep` 的失败分支由 **M5b** 覆盖 |
| **M5b** | `Sweep` 的探测失败分支**也调** `SetQuota`（把零值写进去） | T2.9 | `quota_checked_at` 变成了非零（说明写过了） |
| **M6** | `Sweep` 的失败分支改成 `return rep, err`（中断整轮） | T2.8 | 后面的账号没被查（`Checked` 少了） |
| **M7** | `skip` 去掉 `QuotaCheckedAt` 那一半 | T2.6 | 刚查过的号被重复查（`Checked == 1`、`Skipped == 0`） |
| **M8** | `skip` 去掉 `banned`/`dead`/`disabled` 那一半 | T2.7 | 人工排除的号被查了 |
| **M9** | `failed` 把账号邮箱写进 `Reason` | T2.10 / T2.15 | 报告里出现了邮箱 |
| **M10** | `Sweep` 不 sleep（去掉 `c.sleep` 调用） | T2.11 | 假 `Sleep` 一次都没被调用 |
| **M11** | `Sweep` 去掉 `ctx.Err()` 检查 | T2.12 | ctx 取消后仍然跑完（没返回 `ctx.Err()`）。⚠️ **T2.12 必须按「T2.12 的取消时机」那节写**（第一次探测时取消 ctx + 账号数 ≥ 2 + 假 `Sleep` 忽略 ctx）—— 否则这条变异**变不红**（`ListAccounts` 先失败、或错误从 `Sleep` 冒出来） |
| **M12** | `Run` 只跑一轮就返回 | T2.13 | report 回调只被调用一次 |
| **M13** | `Refresh` 顺手调 `SetStatus` 改状态 | T2.14 | 账号状态被改了 |
| **M14** | `imgquota` 把 `HasLimit == false` 当成 `remaining = 0` | T2.17 | `Remaining` 不是 nil |
| **M15** | `imgquota` 不带 `SessionID`（传空串） | T2.20 | 请求头里的 `oai-session-id` 不是账号的会话 id |
| **M16** | `imgquota` 把 `ResetAt` 截断到整秒 | T2.16 | `ResetAt` 与 fixture 的时刻不相等（fixture 带小数） |
| **M17** | `skip` 把 `StatusQuotaExhausted` 也加进跳过列表 | T2.22 | `quota_exhausted` 的号**没被查**（`Checked == 0`）—— L6 的例外被删掉 |
| **M18** | `Sweep` 的成功分支顺手调 `SetStatus` | T2.23 | 账号的 `status` 被改了（L10 被破） |
| **M19** | `NewQuotaChecker` 把 `delay <= 0` 改成 `delay < 0` | T2.24 | 置 0 时不再回落到 1 秒 ⇒ 间隔变成 0 |
| **M20** | `internal/imgapi` 的 `httpError` 原样回显响应体（**临时改 `internal/imgapi`，还原后不得提交任何改动**） | T2.19 | 错误文本里出现了 access token |

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

1. **P4-1（网关）—— 建客户端必须复用 `imgquota.NewClient`**：不要自己再写一遍「账号 → `imgapi.Config`」的映射（device_id 怎么取、session_id 怎么回落、指纹从哪来），复制两份迟早漂（L14）。
2. **P3-10（额度用尽标记与恢复时间）**：本卡只落**额度事实**（`image_remaining` / `image_reset_at` / `quota_checked_at`），**不改状态**（L10）。P3-10 负责：额度为 0 ⇒ 标 `quota_exhausted` + `status_until = image_reset_at`，到期自动回池。⚠️ **P3-10 上线前，额度为 0 的号仍会被取到** —— 这是已知的中间态。
3. **P3-7（动态加载账号）**：巡检会给账号写 `quota_checked_at`；动态加载的选号策略**不要**把它当「用过的次数」。
4. **P4 / P5（谁起巡检循环）**：`Run(ctx, report)` 自己不起 goroutine ⇒ 谁需要谁 `go checker.Run(ctx)`（L12）。网关单节点时是 P4，多节点时每个节点各巡各的（P5-3 的跨节点分配不覆盖这件事）。
5. **P2-8 / P4-2（多图）**：一次用户请求要 n 张图 ⇒ 上游要消耗 n 次额度 ⇒ **额度是按「张」计的**，巡检读到的 `remaining` 也是「张数」。
6. **账本**：本卡新发现的 Minor 与已修项，登记进 `docs/orchestration/deferred-minors.md`（编号接在现有最大号之后）。

---

### Task 1: 存储层的 `SetQuota` 改成 `*int`

**任务目标**：让存储层能表达「额度未知」（`nil`）—— 现在这个签名只能写整数，巡检遇到「上游没报限额」的账号时只能写 0，而 0 的含义是「额度用完了」。

**任务结果（完成的定义）**：
- `SetQuota(id, nil, t)` ⇒ 库里 `image_remaining` 是 NULL；
- `SetQuota(id, &zero, t)` ⇒ 库里是 0 —— **两者能分开**；
- 本任务自己的 5 条测试全绿；全仓 `go build / go vet / go test` 全绿。

**Files:**
- Modify: `internal/pool/store.go`（接口签名 + 契约注释）
- Modify: `internal/pool/sqlite/sqlite.go`（`SetQuota` 的实现）
- Modify: `internal/pool/sqlite/sqlite_test.go`（改现有 `TestSetQuota` + 补 T1.1~T1.5）

**Interfaces:**
- Consumes: `nullInt(v *int) any`（`internal/pool/sqlite` 包内的现成辅助函数）。
- Produces: `pool.Store.SetQuota(ctx context.Context, id int64, remaining *int, resetAt time.Time) error` —— **Task 2 的巡检器依赖这个签名**。

- [ ] **Step 1: 改签名与实现**（照抄 §二 的两段）
- [ ] **Step 2: 改现有 `TestSetQuota` 的调用点**（`42` ⇒ `&fortyTwo`，并在测试里 `fortyTwo := 42`），并补 T1.1~T1.5
- [ ] **Step 3: 跑测试**：`go test ./internal/pool/... -count=1` ⇒ 全绿
- [ ] **Step 4: 跑变异 M1、M2** ⇒ 都要**红**，且红因与 §六 一致；跑完按 §六 的「还原命令的坑」**还原**（留 pristine 副本 + `cp` 回去 + `md5sum` 校验；
  ⚠️ **不要用 `git checkout --`**：这两个文件本次改过 ⇒ 它会把签名改动与新写的 T1.1~T1.5 一起退掉 ⇒ 包编译不过）
- [ ] **Step 5: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :<file> | gofmt -d` 对每个改动的 .go 文件为空
- [ ] **Step 6: 提交**（显式路径）：
  ```bash
  git add internal/pool/store.go internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go
  git commit -m "feat(pool): SetQuota 的 remaining 改成 *int —— 0(用完)与 nil(未知)必须能分开

Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

---

### Task 2: 额度巡检器 + imgapi 桥接

**任务目标**：实现额度巡检器（`internal/pool/quota.go`）与桥接包（`internal/pool/imgquota/`），把账号表里空着的额度字段填上。

**任务结果（完成的定义）**：
- `Sweep` 能把每个账号的额度查出来落库，**一个坏号不毁掉整轮**；
- **「查到了是 0」与「没查到」在库里能分开**；
- 巡检**不改账号状态**；
- 失败报告里**没有邮箱**；
- 本任务自己的 24 条测试全绿。

**Files:**
- Create: `internal/pool/quota.go`
- Create: `internal/pool/quota_test.go`（**包名 `pool_test`**）
- Create: `internal/pool/imgquota/imgquota.go`
- Create: `internal/pool/imgquota/imgquota_test.go`

**Interfaces:**
- Consumes: `pool.Store`（`GetAccount` / `ListAccounts` / `SetQuota`）、`pool.Account`（`Identity()` / `Status` / `QuotaCheckedAt`）、`pool.Status`（`StatusBanned` / `StatusDead` / `StatusDisabled`）、`imgapi.New` / `imgapi.Config` / `imgapi.Quota`、**Task 1 改好的 `SetQuota(…, *int, …)`**。
- Produces: `pool.QuotaInfo` / `pool.QuotaProber` / `pool.QuotaFailure` / `pool.QuotaSweepReport` / `pool.QuotaChecker` / `pool.QuotaCheckerOptions` / `pool.NewQuotaChecker` / `(*QuotaChecker).Refresh` / `(*QuotaChecker).Sweep` / `(*QuotaChecker).Run`；`imgquota.NewProber` / `imgquota.NewClient` / `(*imgquota.Prober).ProbeQuota`。

**Notes:**
- ⚠️ 测试文件**必须**是 `package pool_test`（`internal/pool/sqlite` 依赖 `internal/pool`，同包测试 import sqlite 会 **import cycle**）。
- ⚠️ **测试里要让 store 的时钟与巡检器的 `Now` 对齐**（见 §三 3.2）：`sqlite.Open(dsn, sqlite.WithClock(func() time.Time { return baseTime }))` + `QuotaCheckerOptions.Now` 同一个 `baseTime`。
- ⚠️ **不要 `time.Sleep`** —— 用注入的 `Sleep` 函数计数。
- ⚠️ 假 prober 要能：返回指定的额度、返回错误、统计调用次数。
- ⚠️ `imgquota` 的测试用 `httptest.NewServer` + `Prober.BaseURL = srv.URL`；请求头断言在 handler 里收。

- [ ] **Step 1: 写失败的测试**（T2.1~T2.15、T2.22~T2.24 在 `internal/pool/quota_test.go`；T2.16~T2.21 在 `internal/pool/imgquota/imgquota_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/... -count=1` ⇒ 期望 FAIL（`QuotaChecker` 还不存在）
- [ ] **Step 3: 实施 `internal/pool/quota.go`**（照抄 §4.1）
- [ ] **Step 4: 跑测试确认通过**：`go test ./internal/pool/ -count=1` ⇒ 期望 PASS
- [ ] **Step 5: 实施 `internal/pool/imgquota/imgquota.go`**（照抄 §4.2）
- [ ] **Step 6: 跑测试确认通过**：`go test ./internal/pool/... -count=1` ⇒ 期望 PASS
- [ ] **Step 7: 跑变异 M3~M20（含 M5b、M17~M20）** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完按 §六 的「还原命令的坑」**还原**（留 pristine 副本 + `cp` 回去 + `md5sum` 校验；
  ⚠️ **不要用 `git checkout --`**：这两个文件此时**还没被跟踪** ⇒ 那是**空操作** ⇒ 变异还原不掉）
- [ ] **Step 8: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :<file> | gofmt -d` 对每个新增 .go 文件为空
- [ ] **Step 9: 提交**（显式路径）：
  ```bash
  git add internal/pool/quota.go internal/pool/quota_test.go internal/pool/imgquota/imgquota.go internal/pool/imgquota/imgquota_test.go
  git commit -m "feat(pool): 额度巡检器 —— 定期读 image_gen 额度并落库,坏号不毁整轮

Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

---

## 明确**不做**的事（本卡范围外）

- **不改账号状态**（额度为 0 ⇒ 标 `quota_exhausted`）—— 那是 P3-10 的活（L10）。
- **不做后台 goroutine** —— `Run` 自己不起 goroutine，进程生命周期归 P4（L12）。
- **不做并发巡检** —— 串行 + 账号间隔（L11）。
- **不实现手机短信验证码、不碰真实账号**。
- **不改 `internal/imgapi`** —— `Client.Quota(ctx)` 已经能用。
- **不改 `internal/pool/state.go`** —— 状态机已定稿（P3-3 已归档）。
- **不改 `internal/pool/lease.go`** —— 调度器已定稿（P3-4 已归档）。
- **不碰 git 历史里的凭据残留**（P0-8 / X-1）—— 未获用户拍板前不得改写历史，也不得 push。
