# P4-9 网关后台 worker（续期 / 额度巡检 / 租约回收）· 技术方案

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 网关进程在 `serve` 的同时把账号池的三个后台 worker 挂起来：401 的号自动续期回来、额度状态自动更新、到期的号自动放回池子。

**Architecture:** 新增 `cmd/gateway/worker.go` —— 只做**装配与生命周期**：起三个 `pool` 的 worker、给每一轮操作一个**不受停机取消影响**的 ctx、停机时先 cancel 再等它们收尾。三个库（`pool.RefreshWorker` / `pool.QuotaChecker` / `pool.ExpiryScanner`）的**行为一个字都不改**。

**Tech Stack:** Go 1.25；`internal/pool`（三个 worker，P3-13 / P3-6 / P3-10 已交付）；`internal/pool/authrefresh`（续期桥）；`internal/pool/imgquota`（额度桥）；`internal/pool/errmap`（上游错误分类）；`cmd/gateway`（P4-8 已交付）；驱动 `modernc.org/sqlite`（纯 Go，无 cgo）。

---

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`（会把几十个无关文件的行尾改掉，污染 diff）。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- ⚠️ **跑测试前先剥掉 `OPENAI_*` 环境变量**（否则 `go test` 会真的去 `auth.openai.com` 换 token，把运营的号轮换掉）：
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
  ```
- ⚠️ **索引版 gofmt**：工作区是 CRLF、索引是 LF ⇒ 验格式要看**索引**：`git show :<file> | gofmt -d`（空 = 干净）。
- ⚠️ **提交一律用显式 pathspec，绝不 `git add -A` / `git add .`。**

---

## 一、背景与范围

### 1.1 现在的问题

P4-8 把网关的进程入口装起来了，但**网关跑着的时候，账号池是死的**：

- `pool.RefreshWorker`（P3-13，`internal/pool/refresh.go`）**零调用点** ⇒ 401 的号落成 `need_refresh` 之后**永远回不来**。
- `pool.QuotaChecker`（P3-6，`internal/pool/quota.go`）**零调用点** ⇒ 额度状态不会自动更新 ⇒ 额度用完的号不会被下架、恢复了也不会被拉起来。
- `pool.ExpiryScanner`（P3-10，`internal/pool/expiry.go`）**零调用点** ⇒ 冷却到期 / 额度重置的号**不会被放回池子**。

⇒ 「账号池自己会动」这件事**只存在于库里**,**没有任何进程拥有它**。

而 401 → `need_refresh` → 续期 → 回池这条链的**前半截已经有了**（P3-8 的 `internal/pool/errmap` + P4-1 的 `internal/gateway/images.go`）⇒ **缺的只是最后那一段**。

### 1.2 本卡要做什么

1. **`cmd/gateway/worker.go`** —— 三个 worker 的**装配与生命周期**：
   - 起 `RefreshWorker` / `QuotaChecker` / `ExpiryScanner`；
   - 给每一轮操作一个**不受停机取消影响**的 ctx（理由见 L3）；
   - 停机时**先 cancel 再等它们收尾**；
   - 每轮的结果**只记计数与失败分类**，绝不记上游原文（L7）。
2. **`cmd/gateway/main.go` 的接线** —— `serve` 子命令在 `buildServer` 之后、`http.Server.Serve` 之前把 worker 挂起来（卡片的「坑」第 5 条 ⇒ **fail-fast**）。

### 1.3 本卡**不**做什么（明确排除）

| 不做 | 为什么 |
|---|---|
| **改那三个库的行为** | P3-13 / P3-6 / P3-10 已交付 ⇒ 本卡只装配，不重写（卡片的「坑」第 1 条） |
| **改网关的请求路径** | 401 → `need_refresh` 那条链 P3-8 + P4-1 已经接好了 ⇒ 本卡不碰 `internal/gateway` |
| **改 `internal/auth` / `internal/imgapi`** | 本卡不碰上游协议 |
| **远程管理 / 多节点** | P5-2 / P5-4 |
| **用量查询命令** | P4-10 |
| **可观测性（指标 / 面板）** | X-2 |

---

## 二、决策

### L1 · 本卡**只做装配与生命周期**

三个库的行为一个字都不许改 ⇒ 本卡交付的是「谁起它们、什么时候停、结果怎么记」。

### L2 · **不用库的 `Run(ctx)`** —— 本卡自己写循环

三个库的 `Run(ctx)` 都是同一个形状：

```go
for {
    rep, err := w.Sweep(ctx)      // ← 操作 ctx 与停止信号是**同一个** ctx
    report(rep, err)
    if ctx.Err() != nil { return ctx.Err() }
    select { case <-ctx.Done(): return ctx.Err(); case <-t.C: }
}
```

⇒ **停机时 cancel 那个 ctx ⇒ 正在飞的那一轮被取消。**

续期那一路的后果是**不可逆**的：

1. `internal/auth` 的 `Refresh` **不吃 ctx**（`internal/pool/authrefresh/authrefresh.go`：「续期请求不可取消」）⇒ **上游已经轮换了 `refresh_token`**,新的 token 已经拿到手；
2. 紧接着库里的 `applyTokens(ctx, …)` 用**同一个已被取消的 ctx** 写库 ⇒ `internal/pool/sqlite` 用的是 `ExecContext(ctx, …)` ⇒ **写入被取消** ⇒ 新 token 丢了；
3. 库里那份 `refresh_token` **已经被上游作废** ⇒ 下一轮续期拿到 `invalid_grant` ⇒ `markDead` ⇒ **那个号被判死**;
4. ⇒ **要人工重新导入才回得来。**

⇒ ⇒ **本卡自己写循环**：**停止看 `ctx.Done()`,操作跑在 `context.WithoutCancel(ctx)` 上**。

> ⚠️ 这是**本卡最重要的一个决策**。它在方案里必须写清楚，否则实现者会顺手用 `Run` —— 那就把一个「偶尔丢号」的问题引进来了。

### L3 · **每一轮操作一个自己的 ctx**：`context.WithoutCancel(ctx)` + 超时

- `context.WithoutCancel(ctx)` ⇒ 保留 ctx 的**值**,丢掉**取消与超时** ⇒ 停机时 cancel **不会打断在飞的那一轮**;
- 再套一层 `context.WithTimeout(…, worker-timeout)` ⇒ **上游挂死不会把这一轮永远吊住**（本仓的 HTTP 客户端**没有超时**——`internal/httpclient`、`internal/auth`、`internal/imgapi` 里都搜不到 `Timeout`）。

### L4 · **worker 缺的依赖 ⇒ 整个进程起不来**（fail-fast）

`startWorkers` 缺 store / refresher / prober ⇒ **返回错误** ⇒ `runServe` 返回错误 ⇒ 进程起不来。

⇒ 理由：悄悄不续期的网关**比起不来的网关危险得多** —— 运维会以为它在续期。

### L5 · 停机：**先 cancel,再等,有上界**

- **先 cancel** ⇒ 三个循环不再开始新一轮;
- **再等**（`wg.Wait()`）⇒ 在飞的那一轮跑完、库写完;
- **等有上界**（`-worker-drain`,默认 30 秒）⇒ 停机不能无限等（一轮巡检最长跑 `-worker-timeout`）。

⚠️ **等不到的后果要说清楚**：在飞的那一轮被截断 ⇒ 若是续期那一路,新 token 可能没落库 ⇒ 那个号会被判死（要人工重新导入）。⇒ 想要零风险就把 `-worker-drain` 调大到**覆盖一轮续期的最长时间**。

⚠️⚠️ **默认值的错配（Task 1 评审后补写）**：默认 `drain` = **30 秒**，默认 `timeout` = **10 分钟**
⇒ **默认配置下,只要在飞的那一轮超过 30 秒,停机就会截断它**。
而一轮续期的最坏时长 = `RefreshBatch`(默认 20) 个号 × 单号续期耗时 ⇒ **完全可能超过 30 秒**。

⇒ ⇒ **`-worker-drain` 必须 ≥ 一轮续期的最长时间**,否则吃的就是那条**不可逆**路径。

⇒ **处置（分工）**：① **Task 2** 的 `-worker-drain` **开关说明里必须写明这一条**;
② **P4-11** 的运维手册里**必须写明这一条**;
③ **本卡不改 `worker.go`** —— 它要与 §3.1 **逐字一致**（⇒ 不许在 Task 2 里顺手改它）。

### L6 · **间隔 / 批量走 `cmd/gateway` 那张开关表**（卡片的「坑」第 4 条）

八个新开关,与 `registerFlags` 里已有的开关**同一张表、同一套写法**（`-开关=值`）。

⚠️ **三个开关的含义与库里的字段不是一一对应**,必须写清楚：

| 开关 | 本卡用它做什么 | 库里的对应字段 |
|---|---|---|
| `-refresh-interval` | **续期循环的周期** | `RefreshWorkerOptions.Interval` **只对 `Run` 有用** ⇒ 本卡**不传**给库 |
| `-refresh-batch` | **一轮最多续期多少个号** | `RefreshWorkerOptions.Limit`（`Sweep` 里 `ListByStatus` 的 limit）✓ 传给库 |
| `-quota-interval` | **额度循环的周期** + **同一个账号两次巡检的最小间隔** | `QuotaCheckerOptions.Interval`（`skip()` 用它）✓ 传给库 |
| `-quota-delay` | 一轮里两个**探测**之间的间隔 | `QuotaCheckerOptions.PerAccountDelay` ✓ 传给库 |
| `-expiry-interval` | **到期循环的周期** | `ExpiryScannerOptions.Interval` **只对 `Run` 有用** ⇒ 本卡**不传**给库 |
| `-expiry-batch` | 一轮最多恢复多少个号 | `ExpiryScannerOptions.Limit` ✓ 传给库 |
| `-worker-timeout` | 一轮巡检的最长时长 | ——（本卡自己的） |
| `-worker-drain` | 停机时最多等 worker 收尾多久 | ——（本卡自己的） |

### L7 · **日志只记「计数 + 失败分类」,绝不记上游原文**

`pool.QuotaFailure.Reason` / `pool.RefreshFailure.Reason` 里装的是 `err.Error()` **原文** ⇒ `internal/pool/imgquota` 那一路**没有脱敏层** ⇒ 原文里可能有 token / cookie / 邮箱。

⇒ ⇒ worker 的日志**只打**：
- 各报告里的**计数**（候选 / 成功 / 判死 / 跳过 / 失败）;
- 失败时的**分类短名**（`unauthorized` / `rate_limited` / `forbidden` / `quota_exhausted` / `content_policy` / `transient` / `unknown`）—— 用 `internal/pool/errmap` 的 `From(err)` 拿 ⇒ `pool.FailureKind.String()`。

⇒ **绝不**把 `rep.Failures[i].Reason` / `rep.Deaths[i].Reason` 打进日志。

⇒ ⇒ 三个日志回调写成**具名函数**（`refreshReport` / `quotaReport` / `expiryReport`）——
**它们是这一路的可测缝**：用例能单独调它们、喂一个带秘密串的 error，验证日志里没有原文（T49.9）。
（判死的原因码是安全的短码——`refresh_token_invalidated` 之类——但它混在 `Failures` 里,本卡**一律不打**。）

### L8 · 参数的**零值要兜住**

`time.NewTicker(0)` **会 panic** ⇒ 间隔 <= 0 必须在进循环前换成库的默认值（`pool.DefaultRefreshInterval` 等）。

⇒ 兜底写在 `cmd/gateway/worker.go` 里（**参数的归属方兜底**）⇒ 调用方传 0 不会炸。

### L9 · `buildServer` 要把**账号库交出来**

三个 worker 都要用账号池的存储层 ⇒ `buildServer` 现在只返回 `(handler, closeAll, err)` ⇒ **改签名**成 `(handler, poolStore, closeAll, err)`。

⚠️ **必须是网关自己开的那一个库** ⇒ **不许**为 worker 另开一个连接（那就是两个写者）。

⇒ `cmd/gateway/main_test.go` 里有 **3 处** `buildServer` 调用 ⇒ 要跟着改（只许加一个 `_`）。

### L10 · **worker 在 `buildServer` 之后、`Serve` 之前起**

- 起在 `buildServer` **之前** ⇒ 网关还没装配好就开始改账号池 ⇒ 半装配状态;
- 起在 `Serve` **之后** ⇒ 有一小段时间网关在服务、账号池却不动。

⇒ 落在 `runServe` 里 `buildServer` 之后、`srv.Serve` 之前。

### L11 · **停机的 defer 顺序**

`runServe` 里两个 `defer`：

```go
defer closeAll()        // 先注册 ⇒ 后执行
...
defer workers.Stop()    // 后注册 ⇒ 先执行 ⇒ worker 先停,再关库
```

⇒ **worker 先停、库后关** ⇒ 在飞的那一轮不会写到已经关掉的库上。

### L12 · 测试里**一律用带超时的等待**,不许裸 `time.Sleep`

⇒ 变异把循环卡死时,用例要**红成断言失败**（“没在 2 秒内停”）,而不是**挂死**整个测试进程。

---

## 三、参考实现

> ⚠️ **下面的代码是本卡的实现真源** —— 实现者**逐字照抄**,只许在测试文件里加东西。

### 3.1 `cmd/gateway/worker.go`（新建）

```go
// cmd/gateway/worker.go —— 网关进程的后台 worker(续期 / 额度巡检 / 租约回收)。
//
// ⚠️ **本文件只做「装配与生命周期」** ——
// `pool.RefreshWorker`(P3-13) / `pool.QuotaChecker`(P3-6) / `pool.ExpiryScanner`(P3-10)
// 三个库的**行为一个字都不许改**;本文件只决定「谁起它们、什么时候停、结果怎么记」。
//
// ⚠️ **为什么不用库的 `Run(ctx)`** ——
// `Run` 把「停止信号」与「操作 ctx」绑在同一个 ctx 上:
// 停机时 cancel ⇒ 正在飞的那一轮被取消 ⇒
// 续期那一路最坏的情况是:上游已经轮换了 refresh_token,而落库那一步被取消
// ⇒ 新 token 丢了 ⇒ 库里那份已经作废 ⇒ 下一轮 invalid_grant ⇒ 号被判死
// ⇒ **那个号要人工重新导入才回得来**(不可逆的损失)。
// ⇒ 所以本文件自己写循环:**停止看 ctx.Done(),操作跑在 context.WithoutCancel(ctx) 上**。
package main

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/pool/authrefresh"
	"gptrgtry/internal/pool/errmap"
	"gptrgtry/internal/pool/imgquota"
)

// 本卡自己的两个默认值。
//
// ⚠️ **为什么放在 worker.go 而不是 main.go** ——
// 本卡(Task 1)不许碰 main.go,却要**单独编译得过** ⇒
// 这两个常量必须与用它们的代码放在一起。
// (后续 Task 若在 main.go 里再声明一遍,会撞「重复声明」⇒ 只许保留这一份。)
const (
	// defaultWorkerTimeout 是一轮巡检的最长时长。
	//
	// ⚠️ **10 分钟**:一轮额度巡检要跑「账号数 × -quota-delay」那么久
	// ⇒ 账号多的时候要调大,否则排在后面的账号一直轮不到
	// (每一轮都从同一处开始 ⇒ 尾巴上的号永远轮不到)。
	defaultWorkerTimeout = 10 * time.Minute
	// defaultWorkerDrain 是停机时最多等后台 worker 收尾多久。
	//
	// ⚠️ **30 秒**:一轮续期通常几秒就完了 ⇒ 够用。
	// ⚠️ 等不到 ⇒ 在飞的那一轮被截断 ⇒ 若是续期,新 token 可能丢
	// (那个号会被判死,要人工重新导入)。
	defaultWorkerDrain = 30 * time.Second
)

// workerParams 是三个 worker 的可调项。
//
// ⚠️ **零值是合法的** —— normalize 会把非正值换成库的默认值
// (间隔为 0 会让 time.NewTicker panic)。
type workerParams struct {
	// RefreshInterval 是续期循环的周期。
	RefreshInterval time.Duration
	// RefreshBatch 是一轮最多续期多少个账号。
	RefreshBatch int
	// QuotaInterval 是额度循环的周期,也是同一个账号两次巡检的最小间隔。
	QuotaInterval time.Duration
	// QuotaDelay 是一轮里两个额度探测之间的间隔。
	QuotaDelay time.Duration
	// ExpiryInterval 是到期扫描的周期。
	ExpiryInterval time.Duration
	// ExpiryBatch 是一轮最多恢复多少个账号。
	ExpiryBatch int
	// Timeout 是一轮巡检的最长时长。
	Timeout time.Duration
	// Drain 是停机时最多等 worker 收尾多久。
	Drain time.Duration
}

// normalize 把非正值换成库的默认值。
//
// ⚠️ **间隔为 0 ⇒ time.NewTicker panic** ⇒ 必须在进循环前兜住。
// ⚠️ **Timeout 也一样**:<= 0 会让每一轮都立刻超时。
func (p workerParams) normalize() workerParams {
	if p.RefreshInterval <= 0 {
		p.RefreshInterval = pool.DefaultRefreshInterval
	}
	if p.RefreshBatch <= 0 {
		p.RefreshBatch = pool.DefaultRefreshBatch
	}
	if p.QuotaInterval <= 0 {
		p.QuotaInterval = pool.DefaultQuotaInterval
	}
	if p.QuotaDelay <= 0 {
		p.QuotaDelay = pool.DefaultQuotaDelay
	}
	if p.ExpiryInterval <= 0 {
		p.ExpiryInterval = pool.DefaultExpiryInterval
	}
	if p.ExpiryBatch <= 0 {
		p.ExpiryBatch = pool.DefaultExpiryBatch
	}
	if p.Timeout <= 0 {
		p.Timeout = defaultWorkerTimeout
	}
	if p.Drain <= 0 {
		p.Drain = defaultWorkerDrain
	}
	return p
}

// workerDeps 是三个 worker 需要的依赖。
//
// ⚠️ **测试要替换它们** —— 生产走真上游(auth 域根 / imgapi 的默认根),
// 测试塞假实现,免得真去访问上游。
type workerDeps struct {
	// store 是账号池的存储层。
	//
	// ⚠️ **必须是网关自己开的那一个** —— 另开一个连接就是两个写者。
	store pool.Store
	// refresher 给账号续期;生产是 authrefresh,测试塞假的。
	refresher pool.TokenRefresher
	// prober 查生图额度;生产是 imgquota,测试塞假的。
	prober pool.QuotaProber
}

// defaultWorkerDeps 造生产用的依赖。
//
// ⚠️ **BaseURL 留空** ⇒ 用各包自己的默认根。
// 测试要指向 httptest 假服务器 ⇒ 那就自己造 workerDeps,别用这个。
func defaultWorkerDeps(store pool.Store) workerDeps {
	return workerDeps{
		store:     store,
		refresher: authrefresh.NewRefresher(),
		prober:    imgquota.NewProber(),
	}
}

// workerDepsFactory 是「造后台 worker 依赖」的接线点。
//
// ⚠️ **测试要替换它** —— 生产走真上游(auth 域根 / imgapi 的默认根),
// 测试塞假实现,免得真去访问上游。
// (与 main.go 里的 clientFactory 同一个套路。)
var workerDepsFactory = defaultWorkerDeps

// workerGroup 是三个后台 worker 的集合。
type workerGroup struct {
	// cancel 停掉三个循环。
	cancel context.CancelFunc
	// wg 等三个循环收尾。
	wg sync.WaitGroup
	// drain 是停机时最多等多久。
	drain time.Duration
	// logger 记巡检结果。
	logger *log.Logger
}

// Stop 停掉所有 worker 并等它们收尾。
//
// ⚠️ **顺序是「先 cancel 再等」** ——
// 只等不 cancel ⇒ 循环在等下一次 tick,永远等不到;
// 只关库不等 ⇒ 在飞的那一轮会写到一半的库上。
//
// ⚠️ **等是有上界的**(drain)—— 一轮巡检最长跑 worker-timeout,停机不能无限等。
// ⚠️ **等不到的后果**:在飞的那一轮被截断 ⇒ 若是续期那一路,
// 新 token 可能没落库 ⇒ 那个号会被判死(要人工重新导入)。
func (g *workerGroup) Stop() {
	if g == nil {
		return
	}
	g.cancel()
	done := make(chan struct{})
	go func() {
		g.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(g.drain):
		g.logger.Printf("后台 worker 没在 %s 内收尾,继续关库(在飞的那一轮可能被截断)", g.drain)
	}
}

// runWorker 跑一个周期任务,直到 ctx 结束。
//
// ⚠️ **操作 ctx 与停止信号是分开的** ——
// sweep 跑在 context.WithoutCancel(ctx) 上 ⇒ 停机时 cancel 不会打断在飞的那一轮。
// sweep 另有自己的超时(timeout)⇒ 上游挂死不会把这一轮永远吊住。
//
// ⚠️ **第一轮立刻跑**(不等一个 interval)——
// 上次进程崩掉时留下的 need_refresh 账号,起来就该续期。
func runWorker[T any](
	ctx context.Context,
	interval time.Duration,
	timeout time.Duration,
	sweep func(context.Context) (T, error),
	report func(T, error),
) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		opCtx, cancelOp := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		rep, err := sweep(opCtx)
		cancelOp()
		if report != nil {
			report(rep, err)
		}
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// startWorkers 起三个后台 worker。
//
// ⚠️ **起不来就报错** —— 依赖缺失 ⇒ 整个进程起不来(fail-fast):
// 悄悄不续期的网关比起不来的网关危险得多(运维会以为它在续期)。
func startWorkers(ctx context.Context, p workerParams, deps workerDeps, logger *log.Logger) (*workerGroup, error) {
	if deps.store == nil {
		return nil, errors.New("后台 worker 没有账号库")
	}
	if deps.refresher == nil {
		return nil, errors.New("后台 worker 没有续期器")
	}
	if deps.prober == nil {
		return nil, errors.New("后台 worker 没有额度查询器")
	}
	p = p.normalize()
	workerCtx, cancel := context.WithCancel(ctx)
	g := &workerGroup{cancel: cancel, drain: p.Drain, logger: logger}

	// ① 续期:401 之后的号靠它回池(P3-13)。
	//
	// ⚠️ **Interval 不传给库** —— 库的 Interval 只对它自己的 Run 有用,
	// 本卡自己跑循环 ⇒ 周期由 -refresh-interval 决定。
	refresh := pool.NewRefreshWorker(deps.store, deps.refresher, pool.RefreshWorkerOptions{
		Limit: p.RefreshBatch,
	})
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		runWorker(workerCtx, p.RefreshInterval, p.Timeout, refresh.Sweep, refreshReport(logger))
	}()

	// ② 额度巡检:额度状态自动更新(P3-6)。
	//
	// ⚠️ **Interval 要传给库** —— 库的 skip() 用它判断
	// 「这个号刚查过没有」(轮询频率不能太高这条约束的落点)。
	quota := pool.NewQuotaChecker(deps.store, deps.prober, pool.QuotaCheckerOptions{
		Interval:        p.QuotaInterval,
		PerAccountDelay: p.QuotaDelay,
	})
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		runWorker(workerCtx, p.QuotaInterval, p.Timeout, quota.Sweep, quotaReport(logger))
	}()

	// ③ 到期扫描:到期的号自动放回池子(P3-10)。
	expiry := pool.NewExpiryScanner(deps.store, pool.ExpiryScannerOptions{
		Limit: p.ExpiryBatch,
	})
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		runWorker(workerCtx, p.ExpiryInterval, p.Timeout, expiry.Sweep, expiryReport(logger))
	}()
	return g, nil
}

// refreshReport 是续期巡检结果的记录函数。
//
// ⚠️ **只记计数与失败分类,绝不记原文** —— 失败明细里的 Reason
// 是 `err.Error()` 原文(可能带 token / cookie / 邮箱)⇒ 一律不进日志。
func refreshReport(logger *log.Logger) func(pool.RefreshSweepReport, error) {
	return func(rep pool.RefreshSweepReport, err error) {
		if err != nil {
			logger.Printf("续期巡检出错: %s", failureKind(err))
			return
		}
		logger.Printf("续期巡检: 候选 %d 续回 %d 判死 %d 跳过 %d 失败 %d",
			rep.Candidates, rep.Refreshed, rep.Dead, rep.Skipped, rep.Failed)
	}
}

// quotaReport 是额度巡检结果的记录函数。
//
// ⚠️ **同 refreshReport** —— 额度那一路的错误**没有脱敏层**
// (internal/pool/imgquota 原样存 err.Error())⇒ 更不能进日志。
func quotaReport(logger *log.Logger) func(pool.QuotaSweepReport, error) {
	return func(rep pool.QuotaSweepReport, err error) {
		if err != nil {
			logger.Printf("额度巡检出错: %s", failureKind(err))
			return
		}
		logger.Printf("额度巡检: 查了 %d 跳过 %d 失败 %d",
			rep.Checked, rep.Skipped, rep.Failed)
	}
}

// expiryReport 是到期扫描结果的记录函数。
//
// ⚠️ **同 refreshReport** —— 只记计数。
func expiryReport(logger *log.Logger) func(pool.ExpirySweepReport, error) {
	return func(rep pool.ExpirySweepReport, err error) {
		if err != nil {
			logger.Printf("到期扫描出错: %s", failureKind(err))
			return
		}
		logger.Printf("到期扫描: 候选 %d 恢复 %d 跳过 %d 失败 %d",
			rep.Candidates, rep.Recovered, rep.Skipped, rep.Failed)
	}
}

// failureKind 把一个错误归成池侧的失败分类(短名)。
//
// ⚠️ **只取分类,不取原文** —— 上游错误文本可能带 token/cookie/邮箱
// (internal/pool/imgquota 那一路没有脱敏层)
// ⇒ 日志里只留 "unauthorized" / "transient" 这种短名。
func failureKind(err error) string {
	if err == nil {
		return ""
	}
	// ⚠️ **errmap.From 对任何非 nil 的错都返回 ok=true** ——
	// 分不出来的(网络错 / 别的包的错)一律当 transient ⇒ 这里不用再兜一层。
	f, _ := errmap.From(err)
	return f.Kind.String()
}
```

### 3.2 `cmd/gateway/main.go` 的改动（四处）

#### 3.2.1 ⚠️ **两个默认值常量** —— **不许在 `main.go` 里再声明一遍**

`defaultWorkerTimeout` / `defaultWorkerDrain` **已经在 §3.1 的 `cmd/gateway/worker.go` 里了**
（它们被 `workerParams.normalize()` 用到，而 Task 1 不许碰 `main.go` ⇒ 常量必须与用它的代码放在一起）。

⇒ **`main.go` 里一个都不许加** —— 再声明一遍会撞「重复声明」⇒ **编译不过**。

`main.go` 这边要做的只是**读它们**：

```go
	fs.DurationVar(&o.workerTimeout, "worker-timeout", defaultWorkerTimeout, "一轮巡检的最长时长")
	fs.DurationVar(&o.workerDrain, "worker-drain", defaultWorkerDrain, "停机时最多等后台 worker 收尾多久")
```

#### 3.2.2 `options` 结构体（加在「---- import ----」那一组之后）

```go
	// ---- 后台 worker(P4-9)----
	refreshInterval time.Duration
	refreshBatch    int
	quotaInterval   time.Duration
	quotaDelay      time.Duration
	expiryInterval  time.Duration
	expiryBatch     int
	workerTimeout   time.Duration
	workerDrain     time.Duration
```

#### 3.2.3 `registerFlags`（加在 `suspectWindow` 那行之后）

```go
	// ⚠️ **后台 worker 的间隔 / 批量 / 超时 / 收尾** —— 走的是同一张开关表(L6)。
	fs.DurationVar(&o.refreshInterval, "refresh-interval", pool.DefaultRefreshInterval, "续期巡检周期")
	fs.IntVar(&o.refreshBatch, "refresh-batch", pool.DefaultRefreshBatch, "一轮最多续期多少个账号")
	fs.DurationVar(&o.quotaInterval, "quota-interval", pool.DefaultQuotaInterval, "额度巡检周期(也是同一个账号两次巡检的最小间隔)")
	fs.DurationVar(&o.quotaDelay, "quota-delay", pool.DefaultQuotaDelay, "一轮里两个额度探测之间的间隔")
	fs.DurationVar(&o.expiryInterval, "expiry-interval", pool.DefaultExpiryInterval, "到期扫描周期")
	fs.IntVar(&o.expiryBatch, "expiry-batch", pool.DefaultExpiryBatch, "一轮最多恢复多少个账号")
	fs.DurationVar(&o.workerTimeout, "worker-timeout", defaultWorkerTimeout, "一轮巡检的最长时长")
	// ⚠️ **-worker-drain 必须 >= 一轮续期的最长时间** ——
	// 停机时 cancel **不会**打断在飞的那一轮(那轮操作跑在 context.WithoutCancel 上)
	// ⇒ drain 等不到它 ⇒ 那一轮被截断 ⇒ 若那一轮是续期:
	// **上游已经轮换了 refresh_token,新 token 落不了库**
	// ⇒ 库里那份已作废 ⇒ 下一轮 invalid_grant ⇒ **号被判死、不可逆**(要人工重新导入)。
	// ⚠️ **默认的 drain(30 秒)小于默认的 timeout(10 分钟)** ⇒ 默认配置下就有这个风险
	// ⇒ 一轮续期的最长时间 = -refresh-batch 个号 × 单号续期耗时 ⇒ 按这个数调 drain。
	fs.DurationVar(&o.workerDrain, "worker-drain", defaultWorkerDrain,
		"停机时最多等后台 worker 收尾多久;必须 >= 一轮续期的最长时间(否则在飞的那一轮被截断,已轮换的 token 落不了库,号会被判死)")
```

#### 3.2.4 `buildServer` 的签名 + `runServe` 的接线

`buildServer` 的签名改成：

```go
func buildServer(o options, logger *log.Logger) (http.Handler, pool.Store, func(), error) {
```

⚠️ **函数体里 12 处 return 全都要改成四个返回值** —— **11 处错误 return**（`return nil, nil, err` ⇒ `return nil, nil, nil, err`）+ **末尾 1 处成功 return**（`return gw, closeAll, nil` ⇒ `return gw, poolStore, closeAll, nil`）。
（`grep -c "return nil, nil, " cmd/gateway/main.go` 现在是 **11** —— 改完再数一遍，数目对不上就是漏了。）

⚠️ 账号库那一段改成：

```go
	// ① 账号池
	poolStore, err := openPoolStore(o.accountsDB)
	if err != nil {
		closeAll()
		return nil, nil, nil, err
	}
	closers = append(closers, poolStore.Close)
```

⚠️ **末尾的 return 改成 `return gw, poolStore, closeAll, nil`** —— worker 要用**同一个**库（不许另开连接 ⇒ 两个写者）。

`runServe` 改成：

```go
func runServe(ctx context.Context, o options, stdout, stderr io.Writer) error {
	logger := log.New(stderr, "gateway ", log.LstdFlags|log.LUTC)

	handler, poolStore, closeAll, err := buildServer(o, logger)
	if err != nil {
		return err
	}
	defer closeAll()

	// ⚠️ **worker 在 Serve 之前起** —— 网关对外服务的同时,
	// 账号池自己在续期 / 巡检额度 / 回收租约。
	// ⚠️ **起不来就整个进程起不来**(fail-fast)—— 悄悄不续期的网关更危险。
	workers, err := startWorkers(ctx, workerParams{
		RefreshInterval: o.refreshInterval,
		RefreshBatch:    o.refreshBatch,
		QuotaInterval:   o.quotaInterval,
		QuotaDelay:      o.quotaDelay,
		ExpiryInterval:  o.expiryInterval,
		ExpiryBatch:     o.expiryBatch,
		Timeout:         o.workerTimeout,
		Drain:           o.workerDrain,
	}, workerDepsFactory(poolStore), logger)
	if err != nil {
		return err
	}
	// ⚠️ **defer 的顺序**:后注册的先执行 ⇒ worker 先停,再关库。
	defer workers.Stop()

	srv := &http.Server{
		Addr:              o.addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
	}
	ln, err := net.Listen("tcp", o.addr)
	if err != nil {
		return fmt.Errorf("监听 %s: %w", o.addr, err)
	}
	fmt.Fprintf(stderr, "网关已启动: %s\n", ln.Addr())

	// 退出信号 ⇒ 优雅关(L15)。
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutCtx)
}
```

### 3.3 不许改清单

- ❌ **不许**改 `internal/pool/**`（那三个库的行为一个字都不许动 —— 卡片的「坑」第 1 条）。
- ❌ **不许**改 `internal/gateway/**`、`internal/auth/**`、`internal/imgapi/**`、`internal/usage/**`、`internal/token/**`。
- ❌ **不许**改 `cmd/regtest/**`。
- ❌ **不许**改 `go.mod` / `go.sum`。
- ❌ **不许**改 `config/gateway.example.conf`（本卡不加新开关的模板 —— 那是 P4-11 运维手册的活；⚠️ 若要在模板里登记这八个开关，**先跟协调方说**）。

---

## 四、端到端链路

### 4.1 401 → 续期 → 回池

```
客户端请求
  → internal/gateway（鉴权 / 限流 / 白名单）
  → internal/gateway/images.go 取号（pool.Scheduler + pool.Loader）
  → imgapi 生图
  → 上游 401
  → internal/pool/errmap.Map(err) ⇒ (TriggerUnauthorized, …)
  → pool.Scheduler.Release(…, TriggerUnauthorized) ⇒ 账号落成 need_refresh
  → ── 隔一会儿 ──
  → pool.RefreshWorker.Sweep（**本卡挂起来的**）
  → internal/pool/authrefresh.Refresher.RefreshTokens ⇒ 新 token
  → pool.RefreshWorker.applyTokens ⇒ 同一个事务里换 token + 落状态 ⇒ 账号回 fresh
```

### 4.2 额度巡检 → 下架 / 回池

```
pool.QuotaChecker.Sweep（**本卡挂起来的**）
  → internal/pool/imgquota.Prober.ProbeQuota ⇒ 剩余次数 + 重置时刻
  → applyQuota ⇒ 同一个事务里写额度 + (remaining == 0 ⇒ 把 fresh 的号下架成 quota_exhausted)
  → ── 到了 reset_at ──
  → pool.ExpiryScanner.Sweep（**本卡挂起来的**）⇒ 到期的号放回 fresh
```

### 4.3 停机

```
SIGINT / SIGTERM
  → ctx 取消
  → srv.Shutdown(10s)         ← HTTP 服务先收
  → （runServe 返回）defer workers.Stop()  ← worker 先停:cancel + 等收尾(≤ -worker-drain)
  → defer closeAll()          ← 再关三个库
```

---

## 五、用例表

| 编号 | 用例 | 断言 |
|---|---|---|
| **T49.1** | 续期 worker 把 `need_refresh` 的号续回池子 | 一个 `need_refresh` 的账号 + 假 refresher 返回新 token ⇒ 跑一轮后：**状态 == `fresh`**、**库里的 access/refresh token 是新的那一份** |
| **T49.2** | 额度 worker 把额度落库 | 一个 `fresh` 的账号 + 假 prober 返回 `remaining=3` ⇒ 跑一轮后：**`image_remaining == 3`**、**`quota_checked_at` 非零** |
| **T49.3** | 额度用完 ⇒ 账号被下架 | 假 prober 返回 `remaining=0` ⇒ 跑一轮后：**状态 == `quota_exhausted`**、`status_until` 非零 |
| **T49.4** | 到期扫描把到期的号放回池子 | 一个 `quota_exhausted` 且 `status_until` 已过期的账号 ⇒ 跑一轮后：**状态 == `fresh`** |
| **T49.5** | 停机后循环真的停了 | cancel 之后 ⇒ 循环在**有界时间**内返回（≤ 2 秒）且**不再 sweep**（计数不再涨） |
| **T49.6** | **在飞的那一轮不被停机取消** | sweep 里记下 `ctx.Err()` ⇒ 停机（cancel）之后它**仍然是 nil**（⇒ 操作 ctx 与停止信号是分开的） |
| **T49.7** | 依赖缺失 ⇒ fail-fast | `store` / `refresher` / `prober` 分别置 nil ⇒ `startWorkers` **返回错误**（不是 nil group） |
| **T49.8** | 参数全 0 ⇒ 不 panic | `workerParams{}` ⇒ `startWorkers` **不 panic**（间隔被兜底成库的默认值） |
| **T49.9** | **日志里没有上游原文** | 直接调 `refreshReport(logger)` / `quotaReport(logger)` / `expiryReport(logger)`（**这三个是日志那一路的可测缝**）：① 喂一个**带秘密串**的 error（如 `errors.New("upstream secret: secret-token-abc")`）⇒ 日志里**逐字节查不到** `secret-token-abc`，但**查得到**分类短名 `transient`；② 喂一个 `Failures` 里带秘密串的报告 ⇒ 日志里同样**查不到**那个秘密串 |
| **T49.10** | 循环按间隔跑 | 假 sweep 计数 ⇒ 跑到第 N 次时**经过的时间 >= (N-1) × interval**（ticker 不会提前 ⇒ 这是确定的下界） |
| **T49.11** | **批量上限真的生效** | 三个 `need_refresh` 的号 + `RefreshBatch=2` ⇒ 一轮之后**只有 2 个**被续回（第三个还是 `need_refresh`） |
| **T49.12** | **接线**：`buildServer` 交出账号库、`serve` 起 worker、停机先停 worker 再关库 | ① `buildServer` 返回的 `pool.Store` **非 nil**，且往它写的账号**再用另一个连接读得到**（⇒ 它是网关真在用的那个库）；② 把 `workerDepsFactory` 换成假的（记下它拿到的库）再起 `runServe` ⇒ 假的**拿到了非 nil 的库**、且**轮次计数在涨**（worker 真在跑）；③ 停机之后**轮次计数不再涨**（worker 停了）、**库才关** |

---

## 六、变异表

### 6.1 变异（每条都要能**红在指定用例上**）

| 编号 | 变异 | 改法（**锚点必须逐字取自 §三 的参考实现、且在那个文件里唯一**） | 期望红在 |
|---|---|---|---|
| **P49-M1** | **续期 worker 不干活** | `cmd/gateway/worker.go`：`refresh.Sweep,` ⇒ 换成 `func(context.Context) (pool.RefreshSweepReport, error) { _ = refresh.Sweep; return pool.RefreshSweepReport{}, nil },`（⚠️ **必须带 `_ = refresh.Sweep`** —— 直接换成空函数会让 `refresh` 变成「declared and not used」⇒ **编译失败 ⇒ 假红**） | T49.1 |
| **P49-M2** | **额度 worker 不干活** | `cmd/gateway/worker.go`：`quota.Sweep,` ⇒ 换成 `func(context.Context) (pool.QuotaSweepReport, error) { _ = quota.Sweep; return pool.QuotaSweepReport{}, nil },`（同上，**别把 `quota` 变成未使用变量**） | T49.2 / T49.3 |
| **P49-M3** | **到期扫描不干活** | `cmd/gateway/worker.go`：`expiry.Sweep,` ⇒ 换成 `func(context.Context) (pool.ExpirySweepReport, error) { _ = expiry.Sweep; return pool.ExpirySweepReport{}, nil },`（同上） | T49.4 |
| **P49-M4** | **循环不响应停机** | `cmd/gateway/worker.go`：**两处一起改** —— ① 删掉 `if ctx.Err() != nil {` / `return` / `}` 这三行；② `case <-ctx.Done():` ⇒ 换成 `case <-time.After(time.Hour):`（**只换这一处**）⇒ 停机后循环不再提前退出，卡在下一次 tick 上 | T49.5 |

⚠️ **M4 的两处必须一起改** —— **只改 ② ⇒ 不会红**：快路径 `if ctx.Err() != nil { return }` 还在
⇒ 循环照样提前退出 ⇒ 停机照样停得掉 ⇒ **T49.5 仍然绿**（Task 1 评审者实测）。
| **P49-M5** | **操作 ctx 用了会取消的 ctx** | `cmd/gateway/worker.go`：`context.WithTimeout(context.WithoutCancel(ctx), timeout)` ⇒ 换成 `context.WithTimeout(ctx, timeout)` ⇒ 停机时在飞的那一轮被取消（⚠️ **锚点要带 `WithTimeout` 那一段** —— 光写 `context.WithoutCancel(ctx)` 在这个文件里**命中 3 次**：代码里 1 次 + 两处注释里 2 次） | T49.6 |
| **P49-M6** | **fail-fast 没了** | `cmd/gateway/worker.go`：`return nil, errors.New("后台 worker 没有账号库")` ⇒ 换成 `return nil, nil`（**只换这一处**） | T49.7 |
| **P49-M7** | **日志打上游原文** | `cmd/gateway/worker.go`：`logger.Printf("续期巡检出错: %s", failureKind(err))` ⇒ 换成 `logger.Printf("续期巡检出错: %v", err)` | T49.9 |
| **P49-M8** | **间隔被写死** | `cmd/gateway/worker.go`：`t := time.NewTicker(interval)` ⇒ 换成 `t := time.NewTicker(time.Millisecond)` | T49.10 |
| **P49-M9** | **批量上限被写死** | `cmd/gateway/worker.go`：`Limit: p.RefreshBatch,` ⇒ 换成 `Limit: pool.DefaultRefreshBatch,` | T49.11 |
| **P49-M10** | **`buildServer` 不交出账号库** | `cmd/gateway/main.go`：`	return gw, poolStore, closeAll, nil` ⇒ 换成 `	return gw, nil, closeAll, nil` ⇒ worker 拿到 nil 库 ⇒ fail-fast ⇒ **网关起不来** | T49.12 |

⚠️ **P49-M10 会连带点红 T48.17**（`TestRunServeShutsDownGracefully`）—— 变异让网关彻底起不来 ⇒ 连累「优雅退出」那条 ⇒ **连带红、不是假红**（协调方与实现者都实测过）。

⚠️ **表里的 `|` 不许出现**（有的话要转义成 `\|`）—— 否则那一行的列会串位。

### 6.2 硬约束（**与前几卡同款**）

- 做法：**仓库外副本**上改坏 ⇒ 跑测试 ⇒ 打印证据 ⇒ **还原**（重新拷一份，**不许用 `git checkout --`**）⇒ 还原后必须全绿。**工作区全程不要放改坏的代码。**
- **锚点必须逐字取自参考实现、且在那个文件里唯一**；表里**不许**出现 `…` 缩写 ⇒ **grep 命中数 ≠ 1 就当场中止**。
  - ⚠️ **短片段在注释里也会命中** —— 例：`context.WithoutCancel(ctx)` 在 `worker.go` 里**命中 3 次**（代码 1 次 + 注释 2 次）⇒ 锚点要带足上下文。
- **变异不许让某个变量变成「declared and not used」** —— 那会**编译失败** ⇒ 假红。
  - 例：`refresh.Sweep,` 换成空函数 ⇒ `refresh` 就没人用了 ⇒ 编译失败 ⇒ **替换文本里必须带 `_ = refresh.Sweep`**。
- **变异不许是编译失败、也不许是 panic** —— 那是**假红**（违反硬约束 #13）。
  - P49-M4 会让循环不退出 ⇒ 用例必须**红成断言失败**（“没在 2 秒内停”）,**不许挂死** ⇒ 用例里的等待一律带超时（L12）。
  - P49-M10 的替换写法**不许**留下未使用的变量 ⇒ 照 §6.1 那句写。
- 表格里的 `|` **必须转义**（否则锚点列与「期望红在」列串位）。

### 6.3 故意**不**设的变异

- **「续期 worker 用了另一个账号库」** ⇒ 本卡根本不可能写出来（`startWorkers` 只收一个 store）⇒ 不设。
- **「停机时先关库再停 worker」** ⇒ 需要观察「关库之后还有写入」⇒ 本仓的存储层不暴露这种观测点 ⇒ 改用 T49.12 的接线断言覆盖。

---

## 七、下游义务

- **P3-13 / P3-6 / P3-10（三个库）** —— 它们的 `Run(ctx)` 把「停止信号」与「操作 ctx」绑在一起 ⇒ **一个进程只要有「停机时不能打断在飞的操作」的需求,就不能直接用 `Run`**。
  ⇒ 要么各库增加一个 `RunDetached` 之类的入口，要么明确写死「调用方自己写循环」。
  ⇒ **本卡用后者**（自己写循环）⇒ **不改库** ⇒ 记为**下游义务**（将来若要统一,再开卡）。
- **P4-11（网关运维手册）** —— 本卡新增了**八个开关** ⇒ 手册里要补上它们的说明（**本卡不做**，P4-11 的卡里已有「手册里的每个开关都要对得上 `registerFlags`」这条验收）。
- **X-2（可观测性）** —— 本卡的 worker 日志只有**计数与失败分类** ⇒ 指标与面板归 X-2。

---

## 八、Task

### Task 1: `cmd/gateway/worker.go` —— 三个 worker 的装配与生命周期

**Files:**
- Create: `cmd/gateway/worker.go`（**逐字照抄 §3.1**）
- Create: `cmd/gateway/worker_test.go`（T49.1~T49.11）

**Interfaces:**
- Consumes: `pool.RefreshWorker` / `pool.QuotaChecker` / `pool.ExpiryScanner` / `pool.TokenRefresher` / `pool.QuotaProber` / `pool.Store`（`internal/pool`）；`authrefresh.NewRefresher()` / `imgquota.NewProber()` / `errmap.From`（三个桥包）。
- Produces: `workerParams` / `workerDeps` / `defaultWorkerDeps` / `workerDepsFactory` / `startWorkers` / `runWorker` / `workerGroup` / `failureKind` / `refreshReport` / `quotaReport` / `expiryReport`（**全部在 package main 里,Task 2 直接用**）。

⚠️ **本 Task 不许碰 `cmd/gateway/main.go`** ⇒ Task 1 单独交付时**编译得过**（`worker.go` 自足）。

- [ ] **Step 1**: 写 `cmd/gateway/worker_test.go` —— T49.1~T49.11。
  - ⚠️ **测试要用的假实现**（写在 `worker_test.go` 里）：
    - 假 refresher：实现 `pool.TokenRefresher`，返回固定的新 token；
    - 假 prober：实现 `pool.QuotaProber`，返回固定的 `pool.QuotaInfo`；
    - **真 SQLite 账号库**（`internal/pool/sqlite`，`t.TempDir()` 里的库文件）—— 三个 worker 都要真库才能验落库。
  - ⚠️ **一律用带超时的等待**（L12）—— 不许裸 `time.Sleep`。
  - ⚠️ **日志那一路的用例直接调 `refreshReport` / `quotaReport` / `expiryReport`**（T49.9）
    —— 它们是**具名函数**，就是为了能单独测「日志里有没有原文」。
  - ⚠️ **凭据一律占位**（`ops@example.invalid` / `placeholder-access-token` / `placeholder-refresh-token`）。
- [ ] **Step 2**: 写 `cmd/gateway/worker.go` —— **逐字照抄 §3.1**。
- [ ] **Step 3**: 跑测试确认绿 ——
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./cmd/gateway/ -count=1
  ```
- [ ] **Step 4**: 索引版 gofmt ——
  ```bash
  git show :cmd/gateway/worker.go | gofmt -d
  git show :cmd/gateway/worker_test.go | gofmt -d
  ```
  （**空 = 干净**。）
- [ ] **Step 5**: 变异自证 —— **P49-M1 ~ P49-M9**（九条）。
  - 每条：仓库外副本 ⇒ 改坏 ⇒ `go build` + `go vet` **必须 rc=0** ⇒ `go test ./cmd/gateway/ -count=1` **rc=1**
    ⇒ **红在指定的那条用例上** ⇒ **无编译失败、无 panic** ⇒ 重新拷一份还原 ⇒ 全绿。
  - **锚点命中数必须 == 1**，否则**当场中止**（§6.2）。
- [ ] **Step 6**: 全仓验收 ——
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
  ```
- [ ] **Step 7**: 提交（**显式 pathspec**）：
  ```bash
  git add -- cmd/gateway/worker.go cmd/gateway/worker_test.go
  git commit -m "feat(gateway): 网关后台 worker 的装配与生命周期(续期/额度巡检/租约回收)

Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
    cmd/gateway/worker.go cmd/gateway/worker_test.go
  ```

### Task 2: `cmd/gateway/main.go` —— 把 worker 挂进 `serve`

**Files:**
- Modify: `cmd/gateway/main.go`（**四处**，逐字照抄 §3.2）
- Modify: `cmd/gateway/main_test.go`（**只许改 3 处 `buildServer` 调用点** —— 各加一个 `_`；
  **另外**（第七轮订正）只许在 `TestRunServeShutsDownGracefully`（T48.17）里装一个
  **永不联网**的假 worker 依赖（`workerDepsFactory` 的假实现 + `t.Cleanup` 还原）——
  为此**允许加一行 import**（`errors`）与**新增那个辅助函数**；
  **其余一个字都不许改**）
- Modify: `cmd/gateway/worker_test.go`（**只许加 T49.12**；已有的用例一个字都不许改）

**Interfaces:**
- Consumes: Task 1 的 `workerParams` / `workerDeps` / `defaultWorkerDeps` / `startWorkers`。
- Produces: `buildServer` 的新签名 `(http.Handler, pool.Store, func(), error)`。

- [ ] **Step 1**: 改 `cmd/gateway/main.go` 的 **options 结构体**（加八个字段）与 **`registerFlags`**（加八个开关）—— 逐字照抄 §3.2.2 / §3.2.3。
  - ⚠️ **八个开关与其它开关同一张表、同一套写法**（L6）。
  - ⚠️⚠️ **`main.go` 里不许再声明 `defaultWorkerTimeout` / `defaultWorkerDrain`** —— 它们**已经在 `worker.go` 里了**（§3.2.1）⇒ 重复声明 ⇒ **编译不过**。
  - ⚠️⚠️ **`-worker-drain` 的开关说明必须写明「它必须 ≥ 一轮续期的最长时间」**（L5 的默认值错配：
    默认 `drain` 30 秒 **小于** 默认 `timeout` 10 分钟 ⇒ 默认配置下停机可能截断在飞的那一轮
    ⇒ 丢已轮换的 token ⇒ **号被判死、不可逆**）⇒ **这句话是 Task 2 的交付内容之一**。
- [ ] **Step 2**: 改 `buildServer` 的**签名与 12 处 return**（**11 处错误 return + 1 处成功 return**）—— 逐字照抄 §3.2.4。
  - ⚠️ **末尾的 return 必须带上 `poolStore`** ⇒ worker 用的是**同一个库**（L9）。
  - ⚠️ **改完再数一遍** —— ⚠️ **别用 `grep -c "return nil, nil, "`**（**它是子串**，改后的 `return nil, nil, nil, err` **仍然以它开头** ⇒ 改前改后都是 11 ⇒ **照字面数会误判成漏改**）。
    ⇒ **正确的检查**：`grep -c "return nil, nil, nil, " cmd/gateway/main.go` = **11** **且** `grep -c "return nil, nil, err" cmd/gateway/main.go` = **0**。
- [ ] **Step 3**: 改 `runServe` —— 起 worker + `defer workers.Stop()`，逐字照抄 §3.2.4。
  - ⚠️ **`defer workers.Stop()` 必须在 `defer closeAll()` **之后**注册** ⇒ LIFO ⇒ worker 先停、库后关（L11）。
  - ⚠️ **起 worker 失败 ⇒ `return err`** ⇒ 进程起不来（L4）。
- [ ] **Step 4**: 改 `cmd/gateway/main_test.go` 的 **3 处** `buildServer` 调用点（各加一个 `_`），
  **并且**给 `TestRunServeShutsDownGracefully`（T48.17）装上**永不联网**的假 worker 依赖；
  **其余一个字都不许改**。
  - ⚠️ **为什么**（第七轮订正）—— `runServe` 无条件用**真的** `workerDepsFactory`
    ⇒ 网关一起来，三个 worker **立刻**开跑（`runWorker` 的第一轮不等 interval），扫的是**真账号库**。
    T48.17 只装了 `useFakeClient(t)`（换的是 `clientFactory`，**不是** `workerDepsFactory`）
    ⇒ 现在之所以还离线，**纯粹因为那条用例的账号库是空的**
    ⇒ 一旦有人往那条用例的库里插一个号，测试就会**真的**打到
    `auth.openai.com` / `chatgpt.com` ⇒ 续期是**轮换操作** ⇒ 运营的号被轮换掉（**不可逆**）
    ⇒ **「测试全部离线」这条全局硬约束不能靠「库恰好是空的」这种隐式前提维持**。
  - ⚠️ **允许的方向**（不许动生产代码）：**只许动测试侧**，且**只许动 `cmd/gateway/main_test.go`**；
    **不许**改 `worker.go` / `main.go` 的**生产代码**来关这个缝。
  - ⚠️ **怎么装**（与 `useFakeClient(t)` 同一个套路：换掉全局接线点 + `t.Cleanup` 还原）：
    ```go
    // useFakeWorkerDeps 把 workerDepsFactory 换成**永不联网**的假依赖,测试结束自动还原。
    //
    // ⚠️ **为什么要有它**:runServe 无条件用真的 workerDepsFactory
    // ⇒ 网关一起来,三个 worker 就立刻开跑,扫的是**真账号库**
    // ⇒ 测试一旦往那条用例的库里插一个号,就会真的打到 auth.openai.com / chatgpt.com
    // ⇒ 续期是**轮换操作** ⇒ 运营的号会被轮换掉(不可逆)。
    func useFakeWorkerDeps(t *testing.T) {
        t.Helper()
        old := workerDepsFactory
        workerDepsFactory = func(store pool.Store) workerDeps {
            return workerDeps{
                store:     store,
                refresher: &fakeRefresher{err: errors.New("占位续期失败:测试不许联网")},
                prober:    &fakeProber{err: errors.New("占位额度失败:测试不许联网")},
            }
        }
        t.Cleanup(func() { workerDepsFactory = old })
    }
    ```
    - `fakeRefresher` / `fakeProber` **复用 `worker_test.go` 里已有的那两个**
      （同一个 package `main` ⇒ 直接可用）⇒ **不许**在 `main_test.go` 里再抄一份。
    - 两个假实现都**恒失败** ⇒ 不改任何账号的状态，也不发任何网络请求。
    - ⚠️ `main_test.go` 的 import 块当前**没有** `"errors"` ⇒ **允许加这一行**。
    - ⚠️ `TestRunServeShutsDownGracefully` 里**加一行 `useFakeWorkerDeps(t)`**
      （紧挨 `useFakeClient(t)`）。
    - ⚠️ 凭据一律占位；错误文本里**不许**出现任何真实邮箱 / token。
- [ ] **Step 5**: 在 `cmd/gateway/worker_test.go` 里**加 T49.12**。
- [ ] **Step 6**: 跑测试确认绿 ——
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./cmd/gateway/ -count=1
  ```
- [ ] **Step 7**: 索引版 gofmt ——
  ```bash
  git show :cmd/gateway/main.go | gofmt -d
  git show :cmd/gateway/main_test.go | gofmt -d
  git show :cmd/gateway/worker_test.go | gofmt -d
  ```
- [ ] **Step 8**: 变异自证 —— **P49-M10**（其余九条在 Task 1 已验过 ⇒ **本轮只验新的一条**）。
- [ ] **Step 9**: 全仓验收 ——
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
  ```
- [ ] **Step 10**: 提交（**显式 pathspec**）：
  ```bash
  git add -- cmd/gateway/main.go cmd/gateway/main_test.go cmd/gateway/worker_test.go
  git commit -m "feat(gateway): serve 把三个后台 worker 挂起来(起不来就整个进程起不来)

Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
    cmd/gateway/main.go cmd/gateway/main_test.go cmd/gateway/worker_test.go
  ```

---

## 九、明确不做

- **不改那三个库**（P3-13 / P3-6 / P3-10）—— 只装配。
- **不改网关的请求路径** —— 401 → `need_refresh` 那条链已经有了。
- **不做远程管理 / 多节点** —— P5-2 / P5-4。
- **不做指标与面板** —— X-2。
- **不在 `config/gateway.example.conf` 里登记新开关** —— P4-11 的活（先跟协调方说）。

---

## 十、协调方订正与验证记录

### 第一轮（落盘前的自查 + 仓库外副本实测）

方案在落盘过程中被自查出**四处缺陷**，全部**先订正方案**再继续（**不动任何已交付的代码**）：

| # | 缺陷 | 订正 |
|---|---|---|
| 1 | `failureKind` 里有一行**永远走不到**的死代码 —— `errmap.From` 对任何非 nil 的错都返回 ok=true ⇒ `pool.FailureUnknown` 那行是死的 | 删掉那一行，改成 `f, _ := errmap.From(err); return f.Kind.String()` |
| 2 | §3.2.4 写「共 7 处 return」是**错的** | 实际是 **11 处错误 return + 1 处成功 return**（`grep -c "return nil, nil, " cmd/gateway/main.go` = **11**）⇒ 改对，并写明「改完再数一遍」 |
| 3 | ⚠️ **P49-M1 / M2 / M3 是假红** —— 把 `refresh.Sweep` 换成空函数 ⇒ `refresh` 变成 *declared and not used* ⇒ **编译失败**（**P48-M10 那个坑的翻版**） | 改法补上 `_ = refresh.Sweep`（M2 / M3 同理） |
| 4 | ⚠️ **P49-M5 的锚点不唯一** —— `context.WithoutCancel(ctx)` 在 `worker.go` 里**命中 3 次**（代码 1 次 + **注释里 2 次**） | 锚点加长成 `context.WithTimeout(context.WithoutCancel(ctx), timeout)` |

另两处**加固**：

- §6.2 增两条硬约束：**短片段在注释里也会命中**（锚点要带足上下文）；**变异不许留下未使用变量**（否则是编译失败 ⇒ 假红）。
- **三个日志回调提成具名函数**（`refreshReport` / `quotaReport` / `expiryReport`）——
  否则 **P49-M7 抓不到**：`%v` 只出现在「整轮出错」那条路上，回调写成闭包就没法单独喂一个带秘密串的 error。

**仓库外副本实测**（`D:/tmp/p49`，**用完即删**、**没用 `git checkout --`**）：

- 从方案**逐字抽取**的 §3.1 参考实现 + §3.2 的 main.go 改动 ⇒
  `go build ./...` **rc=0**、`go vet ./...` **rc=0**、`go test ./cmd/gateway/` **全绿**;
- **十条变异逐条验**：**锚点命中数全部 == 1**、变异后 **build rc=0 + vet rc=0**
  （**无编译失败、无 panic** ⇒ 不是假红）、还原后全绿。

### 第二轮（Task 1 交回后 —— **方案的缺陷，实现是对的**）

Task 1 实现者交回时提了一条顾虑：**§3.2.1 要求把 `defaultWorkerTimeout` / `defaultWorkerDrain`
加进 `main.go`，但 §3.1 的参考实现在 `worker.go` 里就引用了它们**，而 Task 1 **不许碰 `main.go`**
⇒ 按方案字面做，**Task 1 单独交付编译不过**。

⇒ **是方案的错，不是实现的错**（§3.1 **不自足**）。**订正**：

- §3.1 的参考实现里**补上这两个常量**（与用它们的 `normalize()` 放在一起）;
- §3.2.1 改成「**不许在 `main.go` 里再声明一遍**」（并写清「再声明会撞重复声明 ⇒ 编译不过」）;
- §八 Task 2 的 Step 1 加同一条硬提醒。

订正后 **§3.1 与交付的 `cmd/gateway/worker.go` 逐字一致**（协调方已核）。

### 第三轮（本轮：协调方独立验收 + 派评审）

- 交付范围 = **恰好 2 个文件**（`cmd/gateway/worker.go` 326 行 + `cmd/gateway/worker_test.go` 663 行）；
  报告另提交。**`main.go` / `main_test.go` / `internal/**` 一个都没动**（Task 1 的「不许碰」守住了）。
- `go build ./...` **rc=0**、`go vet ./...` **rc=0**、`go test ./... -count=1` **全绿**（26 个包）。
- **协调方独立复现四条变异**（仓库外副本 `D:/tmp/p49v`，**用完即删**、**没用 `git checkout --`**）：
  **P49-M1 / M5 / M7 / M9** —— 锚点命中数全部 **== 1**、变异后 **build rc=0 + vet rc=0**
  （**无编译失败、无 panic**）、**test rc=1**、**目标用例都红了**、还原后全绿 ⇒ **真红**。
  ⚠️ **P49-M1 会顺带点红 T49.11** —— T49.11 本质依赖「续期这一路在干活」⇒ **连带红，不是假红**
  （方案 §6.1 那一行的「期望红在」写的是 T49.1，实现者如实报了连带）。
- 实现者自报的另两条属**记录性**说明：① 「在飞的那一轮不被停机取消」⇒ 停机会等它跑完 ⇒
  `-quota-delay` × 账号数 是一轮额度巡检的时长下界（L5 已有）；② T49.11 额外加了
  「第一轮候选数 == 2」的断言并把第三个号的续期设为恒失败 ⇒ 对「循环跑得快」不敏感 ⇒ **未发明新用例编号**。

### 第四轮（Task 1 评审交回 —— **规格 ✅ / 质量 Approved**）

评审者 `a2fe21c29f2420575`：**零 Critical**、**一条 Important（卡片级设计风险）**、**13 条 Minor**。

- **规格合规 ✅**：`worker.go` 与**订正后**的 §3.1 **逐字一致**（评审者程序化抽取代码块后行级 diff = IDENTICAL）；
  T49.1~T49.11 一条不缺且**断言非恒真**（评审者**逐条用对应变异实证会红**）；
  P49-M1~M9 锚点命中数全 == 1、变异后 build/vet rc=0（**无编译失败、无 panic**）、test rc=1 且红在指定用例；
  **越界改动为零**。
- **代码质量 Approved**（零 Critical）。

**那条 Important（I-1）的处置** —— **默认 `drain`(30s) < 默认 `timeout`(10min)**：
默认配置下只要在飞的那一轮超过 30 秒，停机就会截断它 ⇒ 若是续期那一路 ⇒ 丢已轮换的 token ⇒
**号被判死、不可逆**。⇒ **不是 Task 1 的缺陷**（`worker.go` 要与 §3.1 逐字一致）⇒
**改 L5（写清这个不变量）+ Task 2 的开关说明 + P4-11 的手册**，**本卡不改代码**（已落进 L5 与 Task 2 Step 1）。

**13 条 Minor** 按 SDD 规则**不进修复循环** ⇒ 全部记入 `docs/orchestration/deferred-minors.md`（**M569~M581**），
留给 [X-4](X-4.md) 的整枝评审 triage。其中两条**已在本轮就地订正**：
**M-12**（§6.1 的 M4 行补「两处必须一起改，只改一半不会红」）与 **M-13**（实现者报告 §五·1 回填「已被订正消解」）。

### 第五轮（Task 2 派发前 —— 又抓出一处方案自相矛盾）

Task 2 的 brief 生成出来后，发现 **§八 Task 2 的 Step 2 还写着「七处 return」**，
而 §3.2.4 早已订正成「**11 处错误 return + 1 处成功 return**」⇒ **方案内部两处对不上**
⇒ 照 Step 2 的字面做会漏改 4 处 ⇒ 编译不过。
⇒ **订正**：Step 2 改成「**12 处 return（11 + 1）**」，并写明「**改完再数一遍**
（`grep -c "return nil, nil, " cmd/gateway/main.go` 改前是 11，改后应为 0）」。

### 第六轮（Task 2 交回后 —— **又一处方案缺陷 + 一处 §3.2 与交付不同步**）

Task 2 实现者交回时提的三条顾虑里，**第一条是方案的错**：

- ⚠️ **方案给的「改完再数一遍」检查是错的** —— 方案写
  `grep -c "return nil, nil, " cmd/gateway/main.go` 改后应为 **0**，
  但**改后的 `return nil, nil, nil, err` 仍然以 `return nil, nil, ` 开头** ⇒
  那个 pattern 改前改后都是 **11** ⇒ **照字面数会误判成漏改**。
  ⇒ **订正**：正确的检查是
  **`grep -c "return nil, nil, nil, "` = 11** **且** **`grep -c "return nil, nil, err"` = 0**。

- ⚠️ **§3.2.3 与交付不同步** —— Task 2 Step 1 要求「`-worker-drain` 的开关说明必须写明
  『它必须 ≥ 一轮续期的最长时间』」，而 §3.2.3 的代码块里**没有这句话**
  ⇒ 实现者**照 Step 1 的要求**加上了 ⇒ §3.2.3 与交付不一致 ⇒ 「逐字照抄」这条对不上。
  ⇒ **订正**：§3.2.3 的代码块**换成实际交付的那一段**（含解释性注释与 drain 的说明文字）⇒ 恢复一致。

- **P49-M10 的连带红**已补进 §6.1 的那一行（T48.17 `TestRunServeShutsDownGracefully` 连带红 ⇒ 不是假红）。

⚠️ **默认值的错配仍未消**（卡片级，`worker.go` 与 §3.1 逐字一致 ⇒ 本卡不改它）：
Task 2 已把该不变量**写进 `-worker-drain` 的开关说明**（L5 的 ① 已销），
**L5 的 ②（P4-11 的运维手册）尚未销** ⇒ 义务留给 P4-11。

⚠️ **Task 2 已实现，待评审**。

### 第七轮（Task 2 评审交回后 —— **「测试离线」这条硬约束不能靠隐式前提维持**）

Task 2 评审者 `a469e10c7237ad006`：**规格 ✅ / 质量 Approved**（**零 Critical**、**一条 Important**、**9 条 Minor**）。

- ⚠️ **Important-1** —— `runServe` 无条件用**真的** `workerDepsFactory`（`main.go:423`），
  而 T48.17（`main_test.go:705`）只装了 `useFakeClient(t)`（换的是 `clientFactory`，**不是** `workerDepsFactory`）
  ⇒ 网关一起来，三个 worker **立刻**开跑，扫的是**真账号库**。
  ⇒ **当前之所以仍然离线，纯粹是因为那条用例的账号库是空的** ——
  一旦有人往那条用例的库里插一个 `need_refresh` 或 `fresh` 的号，
  测试就会**真的**去 `auth.openai.com` / `chatgpt.com` 发请求，
  而**续期是轮换操作** ⇒ 那是记忆里「`go test` 真去 auth.openai.com 把运营的号轮换掉」的**同款事故**。
  ⇒ 评审者判定：**不阻塞**（不是规格违规，当前也没有任何测试会打到真上游），
  但它指出：**「测试全部离线」这条全局硬约束现在靠一个隐式前提维持着** ——
  隐式前提最容易被下一个人无意破坏，而破坏的后果是**不可逆的号损失**。

- ⇒ **第七轮订正**（**先订正方案，再修代码**；**不动已交付的生产代码**）：
  ① **Task 2 的 Files 行**放开 `main_test.go` 的**第二类**改动：
     「在 `TestRunServeShutsDownGracefully` 里装一个**永不联网**的假 worker 依赖
     （`workerDepsFactory` 的假实现 + `t.Cleanup` 还原），并为此加一行 `errors` import」；
  ② **Task 2 的 Step 4** 重写：写明**为什么**（含「离线靠隐式前提维持」这条论证）、
     **允许的方向**（**只许动测试侧、只许动 `main_test.go`、
     不许动 `worker.go`/`main.go` 的生产代码**）、以及**怎么装**
     （给出 `useFakeWorkerDeps` 的完整代码 + 复用 `worker_test.go` 已有的
     `fakeRefresher`/`fakeProber` ⇒ **不许重抄一份**）。
  ⇒ 修的是评审者建议的**第 2 条**（「给 T48.17 补上与 `useFakeClient(t)` 同款的 `t.Cleanup` 假工厂」）。

- ⚠️ 评审者另两条建议**本卡不做**：
  - 第 1 条（`TestMain` 全局兜底）—— 会改**整个 package** 的默认行为，
    与 T49.12 自己换 `workerDepsFactory` 的做法叠在一起 ⇒ 风险大于收益；
  - 第 3 条（守卫用例：把 `authrefresh`/`imgquota` 的 `BaseURL` 指到不可路由地址）——
    要动 `internal/pool/authrefresh` / `internal/pool/imgquota` 的构造
    ⇒ 撞 **§3.3 不许改清单**（`internal/pool/**` 一个字都不许动）⇒ 记入后续卡。
