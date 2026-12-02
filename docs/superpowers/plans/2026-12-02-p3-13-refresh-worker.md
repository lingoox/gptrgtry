# P3-13 后台续期工作者（need_refresh → fresh / dead）—— 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把 401 之后落成 `need_refresh` 的账号**自动续期回来**：续期成功 ⇒ 回 `fresh` 重新可用；续期失败（凭据已作废 / 账号被停用）⇒ 打 `dead` 标签退池，不再被取号。

**Architecture:** 状态机那边**早就把迁移规则定好了**（`TriggerRefreshSucceeded` → `fresh`，`TriggerRefreshFailed` → `dead`，见 `internal/pool/state.go`），但**没有任何代码去执行它** —— `need_refresh` 的号只能等人工。本卡补上执行者：`internal/pool/refresh.go` 里的 `RefreshWorker` 周期性地把 `need_refresh` 的号捞出来，用 `refresh_token` 换一组新 token，成功就落库回池，失败就打 `dead`；**「怎么换、什么错算死了」这份知识放在桥包** `internal/pool/authrefresh`（与既有的 `errmap`、`imgquota` 同款「桥」），因为池不该知道上游协议的形状。

**Tech Stack:** Go 1.25、标准库、`net/http/httptest`（本卡全部离线）、`modernc.org/sqlite`（真库夹具）。

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token` / `test-refresh-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com`、`auth.openai.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF。**验格式要看索引**：`git show :<file> | gofmt -d`（空 = 干净）。不要对全仓库跑 `gofmt -w`。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。Go 注释里的中文句子：**句号用全角 `。`**，而**逗号、冒号、分号、括号一律用半角** `,` `:` `;` `(` `)` —— 这是**仓库既有风格**（账本 **M299**；⚠️ **只有句号是全角**）。
- **错误信息里不回显凭据。** token / cookie / 邮箱一律不进错误文本（账号 **id** 可以）。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- **提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。**
- **协调方提交必须用显式路径**（`git commit -- <路径>`），**绝不 `git add -A`**。
- **测试不要 `time.Sleep`**：需要「等一会儿」的地方一律注入时钟或注入 sleep 函数。

---

## 一、现状（**代码事实**，不是推测）

| 事实 | 位置 |
|---|---|
| 状态机**已经有**续期的两个触发：`TriggerRefreshSucceeded`（`need_refresh → fresh`）与 `TriggerRefreshFailed`（`need_refresh → dead`） | `internal/pool/state.go:150-159` |
| 这两个触发**只在 `status == need_refresh` 时合法**，别的状态返回 `ErrIllegalTransition` | `internal/pool/state.go:150-159` |
| `need_refresh` **没有到期语义**：`TriggerTimeElapsed` 对它是非法迁移（用例已钉住） | `internal/pool/state_test.go:614-618` |
| 9 个状态：`fresh` / `in_use` / `cooldown` / `quota_exhausted` / `need_refresh` / `suspect` / `banned` / `dead` / `disabled` | `internal/pool/store.go:29-48` |
| 账号表存两份凭据：`AccessToken` / `RefreshToken`（**没有** id_token，**没有** token 到期时刻） | `internal/pool/store.go:104-106` |
| 401 → `need_refresh` 是 **P3-8** 做的：`errmap.Map` ⇒ `TriggerUnauthorized` ⇒ 账号落 `need_refresh` | `internal/pool/errmap/errmap.go:74-84`；`internal/pool/state.go:202-204` |
| ⚠️ **`Store` 接口没有「按状态取一批」的方法**：`ListCandidates` 只给 `fresh`，`ListExpired` 只给 `ExpiringStatuses` 那三种，`ListAccounts` 是**全量** | `internal/pool/store.go:210-251` |
| ⚠️ **`UpdateAccount` 是宽写**：会连带写 `fingerprint_id` / `device_id` / `session_id` / `last_error` / `proxy_url` / `proxy_identity` | `internal/pool/sqlite/sqlite.go:361-386` |
| ⚠️ **`UpdateAccount` 已经不写额度字段了**（额度只归 `SetQuota` 管）⇒ **卡片「坑」里那条「会连带写额度字段」已经过时** | `internal/pool/store.go:200-205`；`internal/pool/sqlite/sqlite.go:371-379` |
| `SetQuota` 是**窄写**的先例（一个事实只归一个方法管） | `internal/pool/store.go:262-272` |
| `auth.Client.Refresh` **会轮换** refresh_token（旧值立刻失效）；两种死法：400 `refresh_token_invalidated`、403 `account_deactivated` | `internal/auth/refresh.go:27-47` |
| ⚠️ 抓包实测：**账号被停用时先看到 400 `refresh_token_invalidated`**，再登录才看到 403 `account_deactivated` ⇒ 两者都是「死」 | `internal/auth/refresh.go:40-47` |
| `auth.APIError` 带 `Status` 与 `Code`；`Code` 优先取 `error_reason` / `error_detail`（`invalid_grant` 是大类，`refresh_token_invalidated` 才是结论） | `internal/auth/errors.go:78-93`、`:117-165` |
| `auth.APIError.Error()` 的文本是**脱敏截断**过的 ⇒ 可以进报告 | `internal/auth/errors.go:100-115` |
| ⚠️ `auth.Client.Refresh` **不吃 ctx** ⇒ 续期请求**不可取消** | `internal/auth/refresh.go:48` |
| `auth.NewClient` 支持 `Config.BaseURL`（测试指向 httptest）、`Config.Proxy`、`Config.DeviceID`；UA 默认 `auth.Chrome146UserAgent` | `internal/auth/auth.go:66-84`、`:111-137` |
| `auth.NewClient` 把设备 id 写成 `oai-did` cookie（Domain `.openai.com`） | `internal/auth/auth.go:199-209` |
| ⚠️ sqlite 的 DSN 带 `_txlock=immediate` 且 `SetMaxOpenConns(1)` ⇒ **事务一开就持写锁**；事务里发网络请求会把整个库锁住 | `internal/pool/sqlite/sqlite.go:39`、`:94` |
| 池侧两个巡检器**都不自己起 goroutine**：`QuotaChecker.Run` / `ExpiryScanner.Run` 由调用方 `go` 起来 | `internal/pool/quota.go:283-300`；`internal/pool/expiry.go:180-199` |
| 池与上游之间已有**两个桥包**（`errmap`、`imgquota`）⇒ 本卡是第三个 | `internal/pool/errmap/errmap.go`；`internal/pool/imgquota/imgquota.go` |
| `imgquota.NewClient` 是「账号 → imgapi 客户端」的**唯一**映射（不许复制第二份） | `internal/pool/imgquota/imgquota.go:34-51` |
| 测试夹具 `insertAccount` 在 `internal/pool/quota_test.go`（**package pool_test**）⇒ 本卡的测试文件可直接复用 | `internal/pool/quota_test.go:58-83` |
| ⚠️ 池的测试文件**必须**是 `package pool_test`（同包 import `internal/pool/sqlite` 会成 import cycle） | `internal/pool/expiry_test.go:1-4` |

---

## 二、决策

**L1 —— 交付形态：池侧一个文件 + 桥包一个目录。**
`internal/pool/refresh.go`（工作者、接口、报告）与 `internal/pool/authrefresh/`（把 `internal/auth` 的续期接到池上）。
理由：与 P3-6（`imgquota`）、P3-8（`errmap`）的既有分工一致 —— **池侧管契约与状态，上游的知识放桥包里**。

**L2 —— `internal/pool` 不 import `internal/auth`。**
池是「契约 + 状态机」，不该知道上游协议的形状（规格 §12.3 的同一条纪律）。
⇒ 池侧定义一个**接口**（`TokenRefresher`），桥包来实现它。

**L3 —— 候选集 = `status == need_refresh`，且必须**有界**。**
`ListCandidates` 只给 `fresh`、`ListExpired` 只给「自带到期时间」的那三种 ⇒ 没有别的入口能取 `need_refresh`。
⇒ **给 `pool.Store` 加 `ListByStatus(ctx, statuses, limit)`**：SQL 侧 `WHERE status IN (...)` + `LIMIT`，靠已有的 `idx_accounts_status` 索引。
**不用 `ListAccounts` 全量过滤**：那会把**整张表连同所有账号的 token** 读进内存（`ListCandidates` 当初就是为了这个才加的，见 `internal/pool/store.go:215-219`）。

**L4 —— 落 token 用**窄写**的 `Store.SetTokens`，不用 `UpdateAccount`。**
`UpdateAccount` 是宽写（9 个字段），「只换两个 token」用它属于顺带改别的字段 ⇒ 与本仓「窄写」的口径相反（`SetQuota` 就是这个口径的先例）。
⚠️ **卡片「坑」里那条「落 token 用 `UpdateAccount`」的理由已经过时**（它说的是「会连带写额度字段」，而额度字段早就不归 `UpdateAccount` 管了）⇒ 本卡**改口径**：加 `SetTokens`。

**L5 —— 网络调用在事务外，事务里只做「重读 + 落库」。**
账本 M91：`_txlock=immediate` + 连接池上限 1 ⇒ 事务一开就持写锁 ⇒ 事务里发网络请求会把整个库锁住（别的进程整个卡死）。

**L6 —— 事务内必须重读账号，并确认「现在还是 `need_refresh`」。**
候选列表是事务外读的，可能已经过时（别的 worker / 人工动过）⇒ 与 `applyQuota`（`internal/pool/quota.go:175-204`）同一个口径。

**L7 —— 失败分三类，**系统级失败绝不打 `dead`**。**

| 情况 | 判据 | 处置 |
|---|---|---|
| 成功 | 拿到新 token | 落库 + 回 `fresh` |
| 账号侧终态 | 400 `refresh_token_invalidated` / `invalid_grant`，403 `account_deactivated` | 打 `dead`，退池 |
| 系统级失败 | 网络错 / 5xx / 解析错 / ctx 取消 | **状态一律不动**，下一轮再来 |

⚠️ **把好号打死是不可逆的损失**（要人工复活才回得来）⇒ 系统级失败宁可多等一轮。

**L8 —— 判死前必须在事务里重读状态。**
`refresh_token` 会轮换 ⇒ 两个 worker 同时续期同一个号时，**后到的那个必然拿到 400 `invalid_grant`**（前一个已经把 token 轮换走了）。
⇒ 事务里发现状态已经不是 `need_refresh` ⇒ **跳过，什么都不做**。
⚠️ **口径订正（2026-12-03 任务评审实测）**：这道守卫的真实价值是「**跳过**」语义（正确的计数与语义），
**不是**「防打死」—— 真正兜住「打死」的是**状态机**（`TriggerRefreshFailed` 只在 `need_refresh` 合法 ⇒
非法迁移会被挡住，号死不了）。
⇒ 所以 P313-M3 的红因**不是**「号被打成 dead」，而是「判死动作变成一次系统级失败（`Failed=1` / `Skipped=0`）」。

**L9 —— 落库失败 ⇒ 状态不动。**
续期成功但写库失败 ⇒ 库里那份 refresh_token **已经被服务端作废**（轮换过了）⇒ 下一轮拿旧 rt 去续必然 400 ⇒ 自然会走判死那条路。
⇒ 本轮**不要**额外把它标 dead（写库都失败了，多半是库的问题，不是号的问题）。

**L10 —— 「换 token」与「改状态」必须同一个事务。**
只换 token 不改状态 ⇒ 下一轮又续一次（而 rt 已被轮换,那次必失败）；只改状态不换 token ⇒ 号回到池里却拿着作废的 token ⇒ 又 401，进死循环。

**L11 —— 空 `refresh_token` ⇒ 判死（`no_refresh_token`），而且**只在池侧判**。**
空 rt 的号不是「凭据被作废」，是「压根没带」⇒ 判死是准确的（它救不回来，只能人工重新导入）。
⚠️ **桥包不重复这个判断** —— 「账号有没有续期凭据」是池知道的，复制两份迟早漂。

**L12 —— 续期必须走账号自己的代理与设备 id。**
每个账号绑定一个出口 IP（项目前提）⇒ 续期也必须从那个出口发出去，否则上游看到的 IP 变了；设备 id 同理（换设备 id 等于换了一台设备登这个号）。

**L13 —— 池侧接口的形态：`RefreshTokens(ctx, acc) (RefreshOutcome, error)`。**
`err != nil` ⇒ **系统级失败**；账号侧的终态用 `(outcome.Dead = true, err = nil)` 表达。
理由：把「判死的权限」交给池侧，桥包只负责**如实分类** ⇒ 分类规则只有一份（`deadCode`）。

**L14 —— 报告形态：`Candidates / Refreshed / Dead / Skipped / Failed / Failures / Deaths`。**
失败与判死都**只有账号 id，没有邮箱**（邮箱是凭据）。
`Deaths` 单独一条线，是为了能回答「哪个号死了、为什么」—— 库里 `last_error` 只存状态机的短标签（`refresh_failed`），具体错误码只在报告里。

**L15 —— 周期 1 分钟、批量 20。**
`need_refresh` 的号在回池前一直不可用 ⇒ 回得越快损失越小。
批量上限同时是**对上游的速率上限**（每分钟最多 20 次续期请求）。

**L16 —— 工作者不自己起 goroutine。**
与 `QuotaChecker.Run` / `ExpiryScanner.Run` 一致：谁需要谁 `go worker.Run(ctx)`，进程生命周期归 P4。

**L17 —— 分类规则只在桥包里一份。**
`auth.APIError` → 死 / 不死 的映射写在 `deadCode`（`internal/pool/authrefresh`），池侧不认上游的错误码。

**L18 —— `last_error` 写状态机的 reason（`refresh_failed` / `refresh_ok`），具体错误码只进报告。**
状态机的 `Transition.Reason` 是**短标签词表**（`http_403` 那一类）⇒ 别把上游的自由文本写进去。

**L19 —— 续期返回的 token 必须非空，空的一律当**系统级失败**（2026-12-03 任务评审补）。**
`SetTokens` 落库用 `nullString` ⇒ **空串会落成 SQL NULL** ⇒ 号回池却拿着空凭据 ⇒
下一轮按「压根没带 refresh_token」把这个**好号**判死（不可逆的损失）。
⚠️ 这条链**真能走通**：`internal/auth/refresh.go` 只校验了 `access_token` 非空，**没校验 `refresh_token` 非空**
⇒ 上游 200 但没给新 rt 时，`auth` 层**不报错**。
⇒ 两道防线：① `refreshOne` 里判空 ⇒ **状态与凭据都不动**（系统级失败，下一轮再来）；
② `SetTokens` 拒绝空 token ⇒ **任何**调用方都写不进空凭据。

---

## 三、参考实现

> ⚠️ **下面是参考实现，不是「抄完就完事」的答案。** 协调方已把它**放进一份真实仓库副本里编译过**（`go build` / `go vet` / `go test ./internal/pool/...` 全绿、四个文件索引版 `gofmt -d` 全干净）⇒ 它**能编译**，但**测试必须你自己写**。
> ⚠️ 参考实现里**每一段注释都在说「为什么」** —— 抄的时候别把注释删了，那些是这一卡的知识。

### 3.1 `internal/pool/refresh.go` —— 续期工作者（池侧）

```go
package pool

import (
	"context"
	"errors"
	"time"
)

const (
	// DefaultRefreshInterval 是续期工作者的默认周期。
	//
	// ⚠️ 1 分钟:need_refresh 的号在回池之前一直不可用,回得越快,损失越小。
	//
	// ⚠️ 而**续期本身是轮换操作**(旧的 refresh_token 立刻失效),
	// 所以周期再短也没有意义 —— 续期成功的号立刻回池,不会反复续。
	DefaultRefreshInterval = time.Minute

	// DefaultRefreshBatch 是一轮里最多续期多少个账号。
	//
	// ⚠️ 有界 ⇒ 一轮里进内存的候选数与账号总数无关。
	//
	// ⚠️ 它同时是**对上游的速率上限**(每分钟最多 DefaultRefreshBatch 次续期请求)。
	DefaultRefreshBatch = 20
)

// RefreshOutcome 是一次续期的结果。
//
// ⚠️ 它是**纯数据**:不带上游原文,也不带任何凭据。
type RefreshOutcome struct {
	// AccessToken 是新的 access token(成功时才有)。
	AccessToken string
	// RefreshToken 是新的 refresh token(成功时才有)。
	//
	// ⚠️ **服务端会轮换 refresh_token** —— 旧的那一个**立刻失效**。
	// 调用方必须用它覆盖库里存的那份,否则下一轮续期必然拿到
	// 400 invalid_grant。
	RefreshToken string
	// Dead 表示「这个号的续期凭据已经废了」——
	// 只有这种情况才允许把号打成 dead。
	//
	// ⚠️ **网络错 / 5xx 不算 dead** —— 那是系统抖了一下;
	// 把好号打死是不可逆的损失(要人工复活才回得来)。
	Dead bool
	// Reason 是短标签(如 "refresh_token_invalidated"),**不是上游原文**。
	//
	// ⚠️ 上游原文可能带 token / cookie / 邮箱 ⇒ 一律不进这里。
	Reason string
}

// TokenRefresher 用 refresh_token 给一个账号换一组新 token。
//
// ⚠️ **实现方必须保证返回的 error 里不含 token / cookie / 邮箱** ——
// 调用方会把它写进巡检报告。
type TokenRefresher interface {
	// RefreshTokens 给这个账号续期。
	//
	// ⚠️ **err != nil 表示「系统级失败」**(网络错 / 解析错 / ctx 取消)——
	// 调用方**不许**因此把号打成 dead。
	//
	// ⚠️ **账号侧的终态**(refresh_token 被作废 / 账号被停用)
	// 要用 (outcome.Dead = true, err = nil) 表达。
	RefreshTokens(ctx context.Context, acc Account) (RefreshOutcome, error)
}

// RefreshFailure 是一次失败的续期。
type RefreshFailure struct {
	// ID 是账号 id(不是邮箱 —— 邮箱是凭据,一律不进报告)。
	ID int64
	// Reason 是失败的短描述。
	//
	// ⚠️ 系统级失败时这里存的是 err.Error();
	// 判死时这里存的是**具体错误码**(如 "refresh_token_invalidated")。
	Reason string
}

// RefreshSweepReport 是一轮续期的结果。
type RefreshSweepReport struct {
	// Candidates 是候选账号数(存储层返回的条数)。
	Candidates int
	// Refreshed 是续期成功、重新回到池子里的账号数。
	Refreshed int
	// Dead 是续期失败被判死、退池的账号数。
	Dead int
	// Skipped 是「状态已经不是 need_refresh」的账号数
	// (别的 worker 刚处理过 / 人工动过)。
	Skipped int
	// Failed 是**系统级失败**的账号数(网络错 / 落库失败)——
	// 这类账号**状态不变**,下一轮还会再来。
	Failed int
	// Failures 是系统级失败的明细。
	Failures []RefreshFailure
	// Deaths 是被判死的明细(带具体错误码)。
	Deaths []RefreshFailure
}

// RefreshWorker 是后台续期工作者:把 need_refresh 的账号续期回来。
//
// ⚠️ 它**只做这一件事** —— 「401 之后的号怎么回来」。
// 401 是怎么落成 need_refresh 的,是 P3-8 的事(见 internal/pool/errmap)。
//
// ⚠️ **它绝不重新登录** —— 二次登录会吊销该账号其它会话的 token
// (规格 §4.7,已实测)⇒ 只能走 refresh_token 续期。
type RefreshWorker struct {
	store     Store
	refresher TokenRefresher
	now       func() time.Time
	limit     int
	interval  time.Duration
}

// RefreshWorkerOptions 是工作者的可调项;零值即可用。
type RefreshWorkerOptions struct {
	// Now 是时钟;nil = time.Now。
	Now func() time.Time
	// Limit 是一轮里最多续期多少个账号;<= 0 ⇒ DefaultRefreshBatch(20)。
	Limit int
	// Interval 是 Run 的周期;<= 0 ⇒ DefaultRefreshInterval(1 分钟)。
	Interval time.Duration
}

// NewRefreshWorker 构造续期工作者。
func NewRefreshWorker(store Store, refresher TokenRefresher, opts RefreshWorkerOptions) *RefreshWorker {
	limit := opts.Limit
	if limit <= 0 {
		limit = DefaultRefreshBatch
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = DefaultRefreshInterval
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	return &RefreshWorker{
		store:     store,
		refresher: refresher,
		now:       now,
		limit:     limit,
		interval:  interval,
	}
}

// refreshOutcome 是一个账号这一轮的处置结果(内部用,不是对外的报告)。
type refreshOutcome struct {
	// skipped 表示「事务里重读时状态已经不是 need_refresh」⇒ 什么都没动。
	skipped bool
	// dead 表示这个号被判死退池。
	dead bool
	// reason 是判死的具体错误码(短标签)。
	reason string
}

// Sweep 续期一轮。
//
// ⚠️ **一个账号失败不会中断整轮** —— 一个坏号不该毁掉整轮续期。
func (w *RefreshWorker) Sweep(ctx context.Context) (RefreshSweepReport, error) {
	var rep RefreshSweepReport
	if w.store == nil {
		return rep, errors.New("续期工作者没有存储层")
	}
	if w.refresher == nil {
		return rep, errors.New("续期工作者没有续期器")
	}
	accs, err := w.store.ListByStatus(ctx, []Status{StatusNeedRefresh}, w.limit)
	if err != nil {
		return rep, err
	}
	rep.Candidates = len(accs)
	for _, acc := range accs {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		outcome, err := w.refreshOne(ctx, acc)
		if err != nil {
			rep.Failed++
			rep.Failures = append(rep.Failures, RefreshFailure{ID: acc.ID, Reason: err.Error()})
			continue
		}
		switch {
		case outcome.skipped:
			rep.Skipped++
		case outcome.dead:
			rep.Dead++
			rep.Deaths = append(rep.Deaths, RefreshFailure{ID: acc.ID, Reason: outcome.reason})
		default:
			rep.Refreshed++
		}
	}
	return rep, nil
}

// RefreshOne 续期一个指定的账号,返回「它现在能不能取号」。
//
// ⚠️ 返回值看的是**这个号现在的状态**(`fresh` ⇒ 能取号 ⇒ true):
//   - 续期成功 ⇒ fresh ⇒ true;
//   - 被判死 ⇒ dead ⇒ false;
//   - 它已经不是 need_refresh(别人刚处理过 / 本来就不是)⇒ **什么都没做**,
//     返回值按它现在的状态算(fresh ⇒ true,dead ⇒ false)。
//
// ⚠️ 点名了一个不是 need_refresh 的号**不算错误** —— 工作者只是什么都不做,
// 返回该号当前的状态。这与 Sweep 的语义一致。
//
// ⚠️ 判死时返回 false —— 账号退池了,不在池子里。
func (w *RefreshWorker) RefreshOne(ctx context.Context, id int64) (bool, error) {
	if w.store == nil {
		return false, errors.New("续期工作者没有存储层")
	}
	if w.refresher == nil {
		return false, errors.New("续期工作者没有续期器")
	}
	acc, err := w.store.GetAccount(ctx, id)
	if err != nil {
		return false, err
	}
	if _, err := w.refreshOne(ctx, acc); err != nil {
		return false, err
	}
	// ⚠️ **重读一次状态** —— 续期的结果(成功 / 判死 / 跳过)都会改状态,
	// 而「跳过」的那两种情形只有重读才分得开。
	cur, err := w.store.GetAccount(ctx, id)
	if err != nil {
		return false, err
	}
	return cur.Status == StatusFresh, nil
}

// refreshOne 给一个账号续期,并把结果落库。
//
// ⚠️ **网络调用在事务外** —— sqlite 的事务一开就持写锁(账本 M91:
// `_txlock=immediate` + 连接池上限 1)⇒ 事务里发网络请求会把整个库锁住。
func (w *RefreshWorker) refreshOne(ctx context.Context, acc Account) (refreshOutcome, error) {
	// ⚠️ **不是 need_refresh 的号一律不续** —— 续期会**轮换** refresh_token,
	// 对一个还在池子里干活的号续期,等于白白作废它现在这份凭据。
	if acc.Status != StatusNeedRefresh {
		return refreshOutcome{skipped: true}, nil
	}
	// ⚠️ **没有 refresh_token 的号续不了期** —— 它不是「凭据被作废」,
	// 是「压根没带」⇒ 判死是准确的(它救不回来,只能人工重新导入)。
	if acc.RefreshToken == "" {
		return w.markDead(ctx, acc.ID, "no_refresh_token")
	}
	outcome, err := w.refresher.RefreshTokens(ctx, acc)
	if err != nil {
		// ⚠️ **系统级失败** —— 状态一律不动,下一轮再来。
		return refreshOutcome{}, err
	}
	if outcome.Dead {
		return w.markDead(ctx, acc.ID, outcome.Reason)
	}
	return w.applyTokens(ctx, acc.ID, outcome)
}

// applyTokens 把新 token 落库,并把账号放回池子。
//
// ⚠️ **「换 token」与「改状态」必须在同一个事务里**:
// 只换 token 不改状态 ⇒ 下一轮又续一次(而 refresh_token 已被轮换,那次必然失败);
// 只改状态不换 token ⇒ 号回到池里却拿着作废的 token ⇒ 又 401,进死循环。
//
// ⚠️ **事务里必须重读账号** —— 候选列表是事务外读的,可能已经过时
// (别的进程可能刚把它改成了别的状态)⇒ 只有「现在还是 need_refresh」才动它。
//
// ⚠️ **事务里只准用事务绑定的那份 Store** —— 用外层那份会死等
// (连接池上限 1,唯一那条连接正被这个事务占着)。
func (w *RefreshWorker) applyTokens(ctx context.Context, id int64, outcome RefreshOutcome) (refreshOutcome, error) {
	var res refreshOutcome
	err := w.store.WithTx(ctx, func(tx Store) error {
		cur, err := tx.GetAccount(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status != StatusNeedRefresh {
			res.skipped = true
			return nil
		}
		if err := tx.SetTokens(ctx, id, outcome.AccessToken, outcome.RefreshToken); err != nil {
			return err
		}
		tr, err := cur.Step(TriggerRefreshSucceeded, Params{Now: w.now()})
		if err != nil {
			return err
		}
		if err := tx.SetStatus(ctx, id, tr.Next, tr.Until, tr.Reason); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return refreshOutcome{}, err
	}
	return res, nil
}

// markDead 把续期失败的账号打成 dead,退池。
//
// ⚠️ **事务里必须重读,而且状态不是 need_refresh 就不许判死**:
// refresh_token 会轮换 ⇒ 两个 worker 同时续期同一个号时,后到的那个必然拿到
// 400 invalid_grant(因为前一个已经把 token 轮换走了)。
// 若不重读,后到的那个会把**刚被另一个 worker 续期成功的号**打死。
func (w *RefreshWorker) markDead(ctx context.Context, id int64, reason string) (refreshOutcome, error) {
	var res refreshOutcome
	err := w.store.WithTx(ctx, func(tx Store) error {
		cur, err := tx.GetAccount(ctx, id)
		if err != nil {
			return err
		}
		if cur.Status != StatusNeedRefresh {
			res.skipped = true
			return nil
		}
		tr, err := cur.Step(TriggerRefreshFailed, Params{Now: w.now()})
		if err != nil {
			return err
		}
		if err := tx.SetStatus(ctx, id, tr.Next, tr.Until, tr.Reason); err != nil {
			return err
		}
		res.dead = true
		return nil
	})
	if err != nil {
		return refreshOutcome{}, err
	}
	res.reason = reason
	return res, nil
}

// Run 周期性地续期,直到 ctx 结束。
//
// ⚠️ **它自己不起 goroutine** —— 谁需要谁 `go worker.Run(ctx)`。
// 进程生命周期归 P4。
//
// ⚠️ 每一轮的结果通过 report 回调交出去(report 可以是 nil)。
// 续期本身的错误**不让循环停下** —— 下一轮再试。
func (w *RefreshWorker) Run(ctx context.Context, report func(RefreshSweepReport, error)) error {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		rep, err := w.Sweep(ctx)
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

### 3.2 `internal/pool/store.go` —— `Store` 接口新增两个方法

> ⚠️ 插在 `ListCandidates` 之后（同一节「账号」里）。**只加这两个方法，别动接口里其它任何东西。**

```go
	// ListByStatus 列出「状态在这几个值里」的账号,最多 limit 条。
	//
	// ⚠️ **有界**:limit > 0 时上限必须在**存储侧**生效
	// (不许把全表读进内存再截)。
	//
	// ⚠️ **排序按 id 升序** —— 同一批里先处理先进来的号。
	//
	// ⚠️ 为什么需要它:ListCandidates 只给 fresh,ListExpired 只给「自带到期时间」
	// 的那三种;「按状态取一批」(例如续期工作者要 need_refresh 的号)没有别的入口,
	// 而 ListAccounts 是**全量** —— 账号池一大就把整表(含所有凭据)读进内存。
	ListByStatus(ctx context.Context, statuses []Status, limit int) ([]Account, error)

	// SetTokens 覆盖账号的 access_token 与 refresh_token。
	//
	// ⚠️ **窄写**:只动这两个字段,别的字段一概不碰 ——
	// 额度只归 SetQuota 管,状态只归 SetStatus 管(与 UpdateAccount 同一个口径)。
	//
	// ⚠️ **为什么不用 UpdateAccount**:它是**宽写**(会连带写 fingerprint_id /
	// device_id / session_id / last_error / proxy_url / proxy_identity),
	// 「只换两个 token」用它属于顺带改别的字段 ⇒ 与本仓「窄写」的口径相反。
	SetTokens(ctx context.Context, id int64, accessToken, refreshToken string) error
```

### 3.3 `internal/pool/sqlite/sqlite.go` —— 上面两个方法的实现

> ⚠️ 插在 `// ---- 租约原语 ----` 之前（`ListExpired` 后面）。
> ⚠️ `nullString` / `toDBTime` / `mapWriteError` / `checkAffected` / `accountColumns` / `scanAccountRows` **都是这个包里已有的东西**，直接用，不要重新造。

```go
// ListByStatus 列出「状态在这几个值里」的账号,最多 limit 条。
//
// ⚠️ **有界**:limit > 0 时 SQL 里带 LIMIT ⇒ Go 侧只有 limit 行进内存。
//
// ⚠️ **DB 侧要靠索引**:schema_index.sql 里有 idx_accounts_status。
func (s *Store) ListByStatus(ctx context.Context, statuses []pool.Status, limit int) ([]pool.Account, error) {
	if len(statuses) == 0 {
		return []pool.Account{}, nil
	}
	holders := make([]string, len(statuses))
	args := make([]any, 0, len(statuses)+1)
	for i, st := range statuses {
		holders[i] = "?"
		args = append(args, string(st))
	}
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE status IN (` +
		strings.Join(holders, ",") + `) ORDER BY id ASC`
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("列指定状态的账号: %w", err)
	}
	defer rows.Close()
	return scanAccountRows(rows, "指定状态的账号")
}

// SetTokens 覆盖账号的 access_token 与 refresh_token。
//
// ⚠️ **窄写**:只动这两个字段 + updated_at。
func (s *Store) SetTokens(ctx context.Context, id int64, accessToken, refreshToken string) error {
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET access_token = ?, refresh_token = ?, updated_at = ? WHERE id = ?`,
		nullString(accessToken), nullString(refreshToken), toDBTime(now), id)
	if err != nil {
		return mapWriteError(err)
	}
	return checkAffected(res, id)
}
```

### 3.4 `internal/pool/authrefresh/authrefresh.go` —— 桥包

> ⚠️ 新建目录 `internal/pool/authrefresh/`，包名 `authrefresh`。
> ⚠️ `internal/pool` **不许** import `internal/auth` ⇒ 这就是本包存在的理由。

```go
// Package authrefresh 把 internal/auth 的续期接到账号池上。
//
// ⚠️ **本包是「桥」**:它同时依赖 internal/pool 与 internal/auth,
// 是全仓的**第三个**桥包(另两个是 internal/pool/errmap 与 internal/pool/imgquota)。
//
// 为什么需要它:internal/pool 是「契约 + 状态机」,不该知道上游协议的形状;
// 而「怎么用 refresh_token 换新 token、什么错误算账号死了」这份知识
// 必须只有**一份** —— 复制两份迟早漂。
//
// ⚠️ 本包**只读** internal/auth:错误码的形状归 auth 所有,本包只做翻译。
package authrefresh

import (
	"context"
	"errors"

	"gptrgtry/internal/auth"
	"gptrgtry/internal/pool"
)

// Refresher 用 internal/auth 续期。
type Refresher struct {
	// BaseURL 覆盖 auth 域根;留空用 auth.Base。
	//
	// ⚠️ **测试必须把它指向 httptest 假服务器** ——
	// 否则测试会真的打 auth.openai.com(违反「测试全部离线」)。
	BaseURL string
}

// NewRefresher 构造续期器。
func NewRefresher() *Refresher { return &Refresher{} }

// newClient 按账号的身份造一个 auth 客户端。
//
// ⚠️ **代理必须用这个号自己的** —— 每个账号绑定一个出口 IP(项目前提),
// 续期也必须从那个出口发出去,否则上游看到的 IP 变了。
//
// ⚠️ **设备 id 用账号自己的** —— 换设备 id 等于换了一台设备登这个号。
func (r *Refresher) newClient(acc pool.Account) (*auth.Client, error) {
	cfg := auth.Config{
		Proxy:    acc.ProxyURL,
		DeviceID: acc.DeviceID,
	}
	if r.BaseURL != "" {
		cfg.BaseURL = r.BaseURL
	}
	return auth.NewClient(cfg)
}

// RefreshTokens 给账号续期(实现 pool.TokenRefresher)。
//
// ⚠️ **账号侧的终态用 (Dead=true, err=nil) 表达** ——
// 池的契约是:err != nil ⇒ 系统级失败,不许判死。
//
// ⚠️ 「账号没有 refresh_token」这条**不在这里判** —— 那是池的决策
// (池知道账号有没有续期凭据),本包只管「拿着凭据去换」。
func (r *Refresher) RefreshTokens(ctx context.Context, acc pool.Account) (pool.RefreshOutcome, error) {
	c, err := r.newClient(acc)
	if err != nil {
		// ⚠️ 代理不生效之类 ⇒ **系统级失败**,不是账号死了。
		return pool.RefreshOutcome{}, err
	}
	resp, err := c.Refresh(acc.RefreshToken)
	if err != nil {
		if code, dead := deadCode(err); dead {
			return pool.RefreshOutcome{Dead: true, Reason: code}, nil
		}
		return pool.RefreshOutcome{}, err
	}
	return pool.RefreshOutcome{
		AccessToken:  resp.AccessToken,
		RefreshToken: resp.RefreshToken,
	}, nil
}

// deadCode 判断这个续期错误是不是「账号侧终态」。
//
// ⚠️ **只有这两类算死**:
//   - 400 refresh_token_invalidated / invalid_grant:refresh_token 被作废;
//   - 403 account_deactivated:账号被停用。
//
// ⚠️ **5xx / 网络错 / 解析错都不算死** —— 那是系统抖了一下。
// 把好号打死是不可逆的损失(要人工复活才回得来)。
//
// ⚠️ invalid_grant 也算死:它既可能是「token 被作废」,也可能是「token 已被用掉」
// (并发续期时的轮换竞态)。后者由**池侧**的事务内重读挡住 ——
// 若另一个 worker 刚续期成功,账号已经不是 need_refresh ⇒ 不会判死。
func deadCode(err error) (string, bool) {
	var e *auth.APIError
	if !errors.As(err, &e) {
		return "", false
	}
	switch e.Status {
	case 400:
		switch e.Code {
		case "refresh_token_invalidated", "invalid_grant":
			return e.Code, true
		}
	case 403:
		if e.Code == "account_deactivated" {
			return e.Code, true
		}
	}
	return "", false
}
```

---

## 四、端到端链路（本卡要证明的那条）

1. 上游 401 ⇒ `errmap.Map` 翻成 `pool.TriggerUnauthorized`（**P3-8 做的，不在本卡**）⇒ 账号落 `need_refresh`。
2. `RefreshWorker.Sweep` ⇒ `store.ListByStatus(ctx, [need_refresh], limit)` ⇒ 候选（**有界**）。
3. 逐个候选：**事务外**调 `refresher.RefreshTokens(ctx, acc)`（网络）。
   - 空 `refresh_token` ⇒ 直接判死（不调 refresher）。
   - 成功 ⇒ 拿到新的 access / refresh token。
   - 账号侧终态 ⇒ `Dead = true`。
   - 系统级失败 ⇒ `err != nil` ⇒ **状态不动**，记 `Failures`，继续下一个。
   - **成功但 token 为空** ⇒ **系统级失败** ⇒ 状态与凭据都不动（L19）⇒ 下一轮再来。
4. 成功 ⇒ **事务内**：重读账号 → 确认还是 `need_refresh` → `SetTokens(新 access, 新 refresh)` → `Step(TriggerRefreshSucceeded)` → `SetStatus(fresh, "refresh_ok")` ⇒ **原子**。
5. 账号侧终态 ⇒ **事务内**：重读账号 → 确认还是 `need_refresh`（否则**跳过**，见 L8）→ `Step(TriggerRefreshFailed)` → `SetStatus(dead, "refresh_failed")`。
6. 号回到 `fresh` ⇒ 立刻能被取号（`AcquireLease` 只领 `fresh`）⇒ 下一轮生图就用上了**新的 access_token**。

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试（新建 `internal/pool/refresh_test.go`，**包名 `pool_test`**）

> ⚠️ **必须是 `pool_test`** —— 同包 import `internal/pool/sqlite` 会成 import cycle。
> ⚠️ 直接复用 `internal/pool/quota_test.go` 里的 `insertAccount`（同包）✓。
> ⚠️ 假续期器要能**逐个账号给不同结果**，还要能**记录调用次数**（T1.12 要断言「压根没调」）。

| 编号 | 测试名 | 断言的是什么 |
|---|---|---|
| T1.1 | `TestRefreshWorkerRefreshesNeedRefreshAccount` | `need_refresh` 的号 + 续期成功 ⇒ 库里 **access/refresh token 换成新的**、状态 `fresh`、`last_error = "refresh_ok"`、报告 `Refreshed=1` |
| T1.2 | `TestRefreshWorkerMarksDeadOnDeadOutcome` | 续期返回 `Dead` ⇒ 状态 `dead`、`last_error = "refresh_failed"`、报告 `Dead=1`、`Deaths[0].ID` 是那个 id |
| T1.3 | `TestRefreshWorkerKeepsStatusOnTransientFailure` | 续期返回 `err`（网络错）⇒ 状态**仍是** `need_refresh`、**token 没变**、报告 `Failed=1`、`Failures[0].ID` 是那个 id（**不是** dead） |
| T1.4 | `TestRefreshWorkerOnlyTouchesNeedRefreshAccounts` | `fresh` / `in_use` / `banned` / `dead` 的号**不进候选** ⇒ 它们的 token 与状态**一个字节都没变**、续期器**一次都没被调** |
| T1.5 | `TestRefreshWorkerSkipsWhenStatusChanged` | 候选读出来之后、落库之前状态被改成 `fresh` ⇒ **什么都不动**（状态还是 `fresh`、token 没换）、报告 `Skipped=1` |
| T1.6 | `TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh` | 判死那条路上，事务里重读发现状态已是 `fresh` ⇒ **不判死**（L8 的并发守卫） |
| T1.7 | `TestRefreshWorkerRotatesRefreshToken` | 库里的 `refresh_token` 变成**新值**（旧值已作废 ⇒ 下一轮拿旧值去续必然失败） |
| T1.8 | `TestSetTokensOnlyWritesTokenFields` | `SetTokens` **只**动 `access_token` / `refresh_token` / `updated_at` ⇒ `status` / `status_until` / `image_remaining` / `image_reset_at` / `quota_checked_at` / `last_error` / `fingerprint_id` / `device_id` / `proxy_url` **全都不变** |
| T1.9 | `TestListByStatusFiltersAndLimits` | 只返回指定状态的号；`limit` 上限在**存储侧**生效（返回条数 ≤ limit，且库里还有更多同状态的号 ⇒ 证明不是内存里截的） |
| T1.10 | `TestRefreshWorkerOneFailureDoesNotStopSweep` | 一个号失败 ⇒ **其余号照常续期**（报告 `Refreshed` 照数、`Failed=1`） |
| T1.11 | `TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext` | `Run` **立刻**扫第一轮（`report` 回调被调用）；ctx 取消后 `Run` 返回 `ctx.Err()` |
| T1.12 | `TestRefreshWorkerMarksDeadWhenNoRefreshToken` | `refresh_token` 为空的号 ⇒ **续期器一次都没被调**、判死、`Deaths[0].Reason == "no_refresh_token"` |
| T1.13 | `TestRefreshWorkerRefreshesOutsideTransaction` | **续期期间数据库不被锁住**：假续期器在被调用的那一刻用**外层** store 查一次账号，必须**立刻成功**（若实现把网络调用放进事务 ⇒ 连接池上限 1 ⇒ 外层查询被卡住 ⇒ 这里红） |
| T1.14 | `TestRefreshWorkerRefreshOne` | `RefreshOne` 续期指定的号 ⇒ 返回 `true`、库里 token 更新、状态 `fresh`；⚠️ 返回值的定义是「**它现在是不是 `fresh`（能取号）**」⇒ 续期后**重读一次状态**再判 |
| T1.15 | `TestRefreshWorkerEndToEndAfterUnauthorized` | **全链闭环**：账号落 `need_refresh` ⇒ `Sweep` ⇒ 回 `fresh` ⇒ `AcquireLease` **能取到它**（证明「回池」这件事真的连上了取号那条路） |
| T1.16 | `TestRefreshWorkerRejectsEmptyAccessToken` | 续期返回 `outcome{AccessToken:"", RefreshToken:"new-refresh-token"}` ⇒ **系统级失败**：`Failed=1`、状态**仍是** `need_refresh`、库里 token **一个字节都没变**、续期器**被调了 1 次**（不是 0 次） |
| T1.17 | `TestRefreshWorkerRejectsEmptyRefreshToken` | 续期返回 `outcome{AccessToken:"new-access-token", RefreshToken:""}` ⇒ 同 T1.16（**不许**把空 rt 落成 NULL、**不许**回 `fresh`） |
| T1.18 | `TestSetTokensRejectsEmptyTokens` | `SetTokens` 传空 token ⇒ **报错**，且库里的行**一个字段都没变** |
| T1.19 | `TestRefreshWorkerRefreshOneReportsCurrentFreshness` | 点名一个**不是** `need_refresh` 的号（`fresh`）⇒ **什么都不做**（续期器 0 次）、返回值 = 「它现在是不是 `fresh`」⇒ `true`；点名一个 `dead` 的号 ⇒ `false`；点名一个 `need_refresh` 的号而续期判死 ⇒ `false` 且号真的变成 `dead` |

### Task 2 的测试（新建 `internal/pool/authrefresh/authrefresh_test.go`，**包名 `authrefresh`**）

> ⚠️ **必须**把 `Refresher.BaseURL` 指向 `httptest` 假服务器 ⇒ 测试**不碰** `auth.openai.com`。
> ⚠️ 断言用的 token 一律占位值（`RT1` / `AT2`），邮箱用 `x@example.com` 形状。

| 编号 | 测试名 | 断言的是什么 |
|---|---|---|
| T2.1 | `TestRefresherUsesAccountDeviceIDAndProxy` | 账号的设备 id ⇒ 请求带 `oai-did` cookie（值 = 账号的 device id）；账号的代理 ⇒ 客户端用的就是它（`c.Cfg.Proxy` / `c.Cfg.DeviceID`） |
| T2.2 | `TestRefresherReturnsRotatedTokens` | 假服务器回一组新 token ⇒ `outcome.AccessToken` / `outcome.RefreshToken` 是**新值**、`Dead == false`、`err == nil` |
| T2.3 | `TestRefresherMarksDeadOnInvalidatedRefreshToken` | 400 `refresh_token_invalidated` ⇒ `Dead == true`、`Reason == "refresh_token_invalidated"`、**`err == nil`**（不是系统级失败） |
| T2.4 | `TestRefresherMarksDeadOnDeactivatedAccount` | 403 `account_deactivated` ⇒ `Dead == true`、`Reason == "account_deactivated"`、`err == nil` |
| T2.5 | `TestRefresherTreatsServerErrorAsTransient` | 500 ⇒ **`err != nil`**、`Dead == false`（**不许**当成死） |
| T2.6 | `TestRefresherTreatsNetworkErrorAsTransient` | 服务器直接关掉（连不上）⇒ `err != nil`、`Dead == false` |
| T2.7 | `TestRefresherErrorTextCarriesNoCredentials` | 错误文本里**没有** refresh token、没有邮箱、没有 token 字段的值 |
| T2.8 | `TestRefresherHitsFakeServerOnly` | 假服务器**确实**收到了 `POST /api/accounts/oauth/token`（证明 `BaseURL` 覆盖生效 ⇒ 测试打不到真服务器）；请求体里的 `refresh_token` 是占位值 |
| T2.9 | `TestRefresherTreatsMissingRefreshTokenAsSystemFailure` | 假服务器回 **200** 但 body 里**没有** `refresh_token`（**上游没给全**）⇒ **系统级失败**：`err != nil`、`outcome.Dead == false`、两个 token 字段为空、**错误文本里不含 access token / 不含邮箱** |
| T2.10 | `TestRefresherDoesNotJudgeEmptyRefreshToken` | 账号的 `refresh_token` 是**空** ⇒ **桥包不许自己判死**（那是池侧 L11 的决策）⇒ `err != nil`、`outcome.Dead == false`、错误文本里不含邮箱、且错误来自 `internal/auth` 的「refresh token is empty」 |

> ⚠️ **T2.9 / T2.10 是 2026-12-03 任务评审补的**（原 8 条用例**一条都没覆盖**这两条边界 ⇒
> 评审实测跑 P313-M9 时，「空 rt 被判死」的回归**从现有用例里溜过去了**）。

---

## 六、变异自证（**每条都要自己跑，交不出证据等于没做**）

> ⚠️ 编号用 **P313-Mn**，**不要**跟账本里的全局 `Mnnn` 混。
> ⚠️ 每条变异**先打印锚点命中次数**，命中数 ≠ 1 立即中止（账本 M234）。
> ⚠️ 还原用 **pristine 副本 `cp` 回去 + md5sum 校验**，**全程不用 `git checkout --`**。

| 编号 | 变异 | 预期变红的测试 | 红因（应当能对上） |
|---|---|---|---|
| P313-M1 | 删掉 `applyTokens` 里的 `tx.SetTokens(...)` 那一行 | T1.1、T1.7 | 状态回了 `fresh` 但 **token 还是旧的** ⇒ 用旧 token 会又 401 |
| P313-M2 | `applyTokens` 里**不重读**账号（拿事务外那份候选直接判、直接写） | T1.5 | 状态已经被别人改过的号**也被改了** ⇒ 越权 |
| P313-M3 | `markDead` 里去掉「状态不是 `need_refresh` 就跳过」的守卫 | T1.6 | 守卫的效果没了 ⇒ 报告里 `Skipped` 变 0、`Failed` 变 1（`TriggerRefreshFailed` 在非 `need_refresh` 状态上是**非法迁移** ⇒ 被当成系统级失败）。⚠️ **号并没有被打成 dead** —— 真正兜住的是**状态机**，不是那道守卫（口径订正见 §二 L8） |
| P313-M4 | 把续期调用**挪进事务里**（`WithTx` 内调 refresher） | T1.13 | 事务持写锁 ⇒ 外层 store 的查询被卡住 ⇒ 数据库被锁住 |
| P313-M5 | 系统级失败（`err != nil`）也去判死 | T1.3 | 网络抖一下就把好号打死 ⇒ 不可逆的损失 |
| P313-M6 | `SetTokens` 写成宽写（连带写 `status` / `last_error` / `image_remaining`） | T1.8 | 窄写的口径被破坏 ⇒ 顺带改掉了别的字段 |
| P313-M7 | `ListByStatus` 不带 `LIMIT`（改成查完在 Go 侧截） | T1.9 | 上限不在存储侧生效 ⇒ 全表进内存 |
| P313-M8 | 桥包里把 5xx 也当成 dead | T2.5 | 系统故障被当成账号死亡 |
| P313-M9 | 桥包里 `deadCode` 的 default 分支返回「死」 | T2.6、T2.5 | **分不出来的错一律当死** ⇒ 网络错也打死号 |
| P313-M11 | 删掉桥包里那条「新 token 不全 ⇒ 系统级失败」的守卫 | T2.9 | 缺 `refresh_token` 被当成成功返回 ⇒ `err == nil`（而要的是 `err != nil`）⇒ 红 |

> ⚠️ **P313-M11 是 2026-12-03 任务评审补的**。
> ⚠️ **P313-M9 之所以要求「一条变异同时打红 T2.6 与 T2.5」** ⇒ 桥包的 `deadCode` 必须把
> 「`errors.As` 失败（网络错）」与「码不命中」两条路径**汇到同一个兜底出口**
> ⇒ 参考实现那种「两处 early return」的结构**做不到**这条变异。
| P313-M10 | 删掉 `refreshOne` 里「新 token 为空 ⇒ 系统级失败」的**池侧**守卫 | T1.16、T1.17 | 空 token 落到存储层 ⇒ 被 `SetTokens` 的**第二道防线**挡住（错误文案变成「账号 id=N: 新 token 不能为空」）⇒ T1.16/T1.17 断言的池侧守卫文案对不上 ⇒ 红。⚠️ **红因不是「凭据被写成 NULL」** —— 那是**两道守卫都删**才会发生 ⇒ 见 P313-M10b |
| P313-M10b | **两道守卫都删**（池侧 `refreshOne` 的 + 存储层 `SetTokens` 的） | T1.16、T1.17 | 空 token 真落库（`refresh_token` 落成 NULL）⇒ 状态却回了 `fresh` ⇒ 断言「状态仍是 need_refresh」「库里 token 一个字节都没变」红 |

> ⚠️ **明确禁止的一个变异**：「把 `cfg.BaseURL = r.BaseURL` 那行去掉」——
> 那会让测试**真的打到 `auth.openai.com`** ⇒ 违反「测试全部离线」。
> ⇒ 这一条改用 **T2.8 的正向断言**覆盖（假服务器收到了请求 ⇒ BaseURL 覆盖生效）。

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

1. **P4-1（网关）**要 `go worker.Run(ctx, report)` 把这个工作者挂起来 —— 本卡**只交付库，不接线**（与 `QuotaChecker` / `ExpiryScanner` 的现状一致）。
2. **P5（分布式）**必须解决「多节点并发续期同一个号」：本卡的守卫（L8）只挡得住「另一个 worker **已经改完状态**」这一种；
   两个节点**同时**发起续期时，后到的那个拿到 400 `invalid_grant`，它的判死会被事务内重读挡住（因为前一个已把状态改成 `fresh`）——
   但**若前一个写库失败**，号就会带着一份**已被作废的** refresh_token 留在 `need_refresh` ⇒ 分布式阶段要用**租约 / CAS 认领**。
3. **access_token 的到期时刻没有落库**（`accounts` 表没有这一列）⇒ 想做「提前续期」（过期前主动刷）得先加列 ⇒ 另开一张卡。
4. `auth.Client.Refresh` **不吃 ctx** ⇒ 续期请求**不可取消** ⇒ 批量大时没法及时中断 ⇒ 另开一张卡给 `internal/auth` 加一个带 ctx 的入口。
5. 每个号每次续期都**新建一个 auth 客户端**（TLS 客户端 + PKCE + sentinel）⇒ 批量大时浪费 ⇒ 可以按账号缓存客户端。
6. **Task 2 的桥包也要加一道「新 rt 非空」的校验**（双保险）—— 但**池侧那道不能省**：
   池侧才拥有「空 rt ⇒ 判死」这条规则，只有池侧能挡住「自己写的 NULL 变成判死依据」这个自噬（见 L19）。

---

## 八、Task 划分

### Task 1: 池侧 —— 存储层的两个窄方法 + 续期工作者

**Files:**
- Modify: `internal/pool/store.go`（`Store` 接口加 `ListByStatus` 与 `SetTokens`）
- Modify: `internal/pool/sqlite/sqlite.go`（上面两个方法的实现）
- Create: `internal/pool/refresh.go`
- Create: `internal/pool/refresh_test.go`（**包名 `pool_test`**）

**Produces:**
- `pool.Store.ListByStatus(ctx, statuses []Status, limit int) ([]Account, error)`
- `pool.Store.SetTokens(ctx, id int64, accessToken, refreshToken string) error`
- `pool.TokenRefresher` 接口、`pool.RefreshOutcome`、`pool.RefreshFailure`、`pool.RefreshSweepReport`
- `pool.RefreshWorker`、`pool.NewRefreshWorker`、`pool.RefreshWorkerOptions`
- `pool.DefaultRefreshInterval`、`pool.DefaultRefreshBatch`

**Interfaces:**
- Consumes: `pool.Account`、`pool.Status`（含 `StatusNeedRefresh`）、`pool.Transition`、
  `pool.Trigger`（`TriggerRefreshSucceeded` / `TriggerRefreshFailed`）、`pool.Store.WithTx`、
  `pool.ErrIllegalTransition`；`internal/pool/sqlite` 的 `nullString` / `toDBTime` / `mapWriteError` / `checkAffected` / `accountColumns` / `scanAccountRows`。
- Produces（给 Task 2 用）：`pool.TokenRefresher` 与 `pool.RefreshOutcome` —— **Task 2 的桥包实现这个接口**。

### Task 2: 桥包 —— 把 `internal/auth` 的续期接到池上

**Files:**
- Create: `internal/pool/authrefresh/authrefresh.go`（包名 `authrefresh`）
- Create: `internal/pool/authrefresh/authrefresh_test.go`（**包名 `authrefresh`**）

**Produces:**
- `authrefresh.Refresher`、`authrefresh.NewRefresher()`
- `(*authrefresh.Refresher).RefreshTokens(ctx, pool.Account) (pool.RefreshOutcome, error)` —— 实现 `pool.TokenRefresher`
- `(*authrefresh.Refresher).newClient(pool.Account) (*auth.Client, error)` —— 「账号 → auth 客户端」的映射（**只此一份**，不许复制）

**Interfaces:**
- Consumes: Task 1 的 `pool.TokenRefresher` / `pool.RefreshOutcome`；
  `internal/auth` 的 `auth.NewClient` / `auth.Config` / `auth.Client.Refresh` / `auth.APIError`。
- Produces: 无（这一卡是终点）。

---

## 明确**不做**的事（本卡范围外）

- **不做重新登录。** 401 只走 `refresh_token` 续期 —— 二次登录会吊销该账号其它会话的 token（规格 §4.7，已实测）。
- **不做「提前续期」。** 没有 token 到期时刻可依据（见 §七·3）。
- **不接线到 `cmd/regtest` / 网关。** 那是 P4-1 的活。
- **不改状态机的迁移规则。** `TriggerRefreshSucceeded` / `TriggerRefreshFailed` 是 P3-3 定好的，本卡只执行。
- **不动 `ExpiringStatuses`。** `need_refresh` **没有**到期语义（`TriggerTimeElapsed` 对它是非法迁移）。
- **不存 id_token。** 池里只有 access / refresh 两份凭据；imgapi 的 25 字段 [14] 是 **DeviceID**，不是 id_token。
- **不改 P3-8 的 `errmap`。** 「401 → `need_refresh`」是它的事。
- **不给 `auth.Client.Refresh` 加 ctx。** 那是另开一张卡的事（见 §七·4）。
