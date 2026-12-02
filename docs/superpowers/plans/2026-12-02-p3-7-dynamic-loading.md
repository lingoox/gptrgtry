# P3-7 动态加载账号 + 动态并发（n×2~n×3）实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 把「每次取号都把整张账号表读进内存」改成「按并发数**有界**地加载候选账号（并发 × 2~3）」。

**Architecture:** 三层。**存储层**加一条**有界查询**（`ListCandidates`：只取 fresh、按最少使用排序、最多 N 条）；**加载器**（`internal/pool/loader.go`）持有「并发数 × 倍数」这个窗口并把候选源实现出来；**调度器**（P3-4 的 `Scheduler`）多一个**可选**的候选源 —— 给了它就走有界加载，没给就保持现在的全量路径（向后兼容）。

**Tech Stack:** Go 1.25；`internal/pool`（契约 + 行为）；`internal/pool/sqlite`（`modernc.org/sqlite` v1.38.2，纯 Go 无 cgo，连接池上限 1、`_txlock=immediate`）。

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
- **`internal/pool` 不 import `internal/pool/sqlite`**（那是 import cycle）⇒ **`internal/pool` 包内**的测试文件必须是 **`package pool_test`**（用真 sqlite）；**`internal/pool/sqlite` 包内**的测试文件用 **`package sqlite`**（同包，不必 import 自己，没有循环问题）。
- **测试不要 `time.Sleep`**：需要「等一会儿」的地方一律注入时钟或注入 sleep 函数。

---

## 背景：这一卡在整条链上的位置

规格 §7 写死了三条：

- **并发上界** = `min(用户设置的并发上限, 当前可用账号数)`
- **常驻内存账号数** = **并发数 × 2~3**
- 冷加载代价 = 一次 refresh + 一次额度查询，**不能太频繁**

「一请求一账号 + 轮换」这个模型（P3-4 定的）有个**没人注意的代价**：

```go
// internal/pool/lease.go 的 pickCandidates（现在的样子）
func (s *Scheduler) pickCandidates(ctx context.Context, st Store, restrict []int64) ([]int64, error) {
	all, err := st.ListAccounts(ctx)   // ← **全量载入**：每次取号把整张账号表读进内存
	...
	sort.Slice(picked, ...)            // ← 再把整张表排一遍
```

账号池小的时候看不出问题；账号池一大（规格 §5 的目标是**注册成千上百个号**），
**每个请求都要把整表拉进内存排一遍** ⇒ 内存占用与账号数**线性相关**，而不是与并发数相关。
这正是本卡要解决的事：**加载量跟着并发数走，不跟着账号总数走**。

⚠️ 这也是「动态加载」在本仓的**确切含义**：不是「把账号预热进内存缓存」，
而是「**每次取号只加载够用的一小撮**」。

---

## 一、关键决定（本卡已拍板，实施者照做）

| # | 决定 | 理由 |
|---|---|---|
| **L1** | **根因是 `pickCandidates` 里的 `ListAccounts`（全量）** —— 修法是**有界候选**，不是「加个缓存」。 | 缓存会带来陈旧问题（额度、状态、`used_count` 都要失效重取），收益（省几次 DB 读）远小于风险；而「有界查询」直接把**每次取号的内存与 I/O** 从 O(账号数) 降到 O(并发数×倍数)。 |
| **L2** | **存储层加一条有界查询** `ListCandidates(ctx, limit)`：只返回 `status='fresh'` 的账号，按 **`(used_count ASC, id ASC)`** 排序，最多 `limit` 条；`limit <= 0` ⇒ 不限。 | 排序规则**与调度器现在的一致**（`pickCandidates` 的 L2 轮换规则：被用得最少的先出去）⇒ 存储层只是把这条规则**下推到 SQL**，不是另立一套策略。 |
| **L3** | **`internal/pool` 新增 `CandidateSource` 接口**；`SchedulerOptions` 多一个**可选**字段 `Candidates CandidateSource`。给了它 ⇒ 调度器走它；**没给 ⇒ 保持现在的全量路径**。 | **向后兼容**：P3-4 的既有测试与行为一个字都不变（不接候选源就还是老路）。 |
| **L4** | ⚠️ **候选源必须用调用方给的 `Store` 查询** —— 接口签名是 `Candidates(ctx, st Store, restrict []int64, max int)`，**不是** `Candidates(ctx, restrict, max)`。 | **这是硬约束**：调度器是在**事务里**调候选源的（`acquireOnce` 整个包在 `WithTx` 里）。sqlite 的连接池上限是 **1**，`_txlock=immediate` ⇒ 事务一开，那唯一一条连接就被占住。**候选源若拿自己那份 store 去查，会在事务里另开一条连接 ⇒ 死等**（`internal/pool/sqlite/sqlite.go` 的 `WithTx` 注释原文：「fn 里必须只用 fn 给的那个 Store —— 用外层那个会**死等**」）。 |
| **L5** | **`Loader`（`internal/pool/loader.go`）持有「并发数 × 倍数」这个窗口**，**不持有存储层**。 | 持有存储层就会诱发 L4 那个死锁（实现者会顺手用它自己那份）。不持有 ⇒ 编译期就不可能用错句柄。 |
| **L6** | **倍数默认 3**（`DefaultLoadMultiplier`），`LoaderOptions.Multiplier <= 0` ⇒ 回落 3。 | 卡片坑：「加载倍数 2~3 是经验值……**成功率低时要往高了调**」。3 是区间上沿（宁可多留几个，也别取不到号）。 |
| **L7** | **`SetConcurrency(n)` 运行时改并发** ⇒ 下一次取号立刻按新窗口加载（`n <= 0` ⇒ 视为 1）。 | 「并发上界 = min(用户设置的并发上限, 可用账号数)」—— 用户改设置**不能**要求重建进程。 |
| **L8** | **`restrict`（调用方点名要某些号）时走「按 id 逐个取」的分支**，不走有界查询；结果按 `(used_count, id)` 排序，**跳过非 fresh 与不存在的**（不报错）。 | 点名的号可能**不在「最少使用」的前 N 条里**（例如刚续期完、used_count 很大的号）⇒ 有界查询会漏掉它 ⇒ 调不动号。跳过而不是报错：号刚被别人领走是**正常情况**，不是错误。 |
| **L9** | **不引入「常驻账号缓存」** —— 规格 §7 的「常驻内存账号数」在本卡落成「**单次取号加载进内存的账号数上界**」。 | 真正的常驻缓存（网关进程长期持有账号对象）归 P4；那层的陈旧问题（额度、封禁、403 计数）比这一卡大得多。 |
| **L10** | ⚠️ **两条路径的条数上界不同**：**不限路径**（`restrict` 为空）⇒ `min(Target(), max)`（`max <= 0` ⇒ 只受 `Target()` 约束）；**点名路径**（`restrict` 非空）⇒ **只受 `max` 约束，不受 `Target()` 约束**（L8 优先：点名的号必须能取到，哪怕它排在「最少使用」的前 N 条之外）。 | `max` 是调度器的 `MaxCandidates`（P3-4 的既有旋钮）。⚠️ **点名路径不是有界的** —— 调用方点名 N 个就加载 N 个，而且是在写事务里 N 次 `GetAccount` 往返（`_txlock=immediate` 全程持写锁）⇒ **P4-1 别拿 `restrict` 当批量领号入口**（本卡 §七 已登记）。 |
| **L11** | **错误文本里只有 id / 计数，不带邮箱。** | 全局约束的延续；账号表里唯一能进错误文本的就是 id。 |
| **L12** | **`internal/pool` 不 import `internal/pool/sqlite`** ⇒ **`internal/pool` 包内**的测试文件是 **`package pool_test`**，用真 sqlite；**`internal/pool/sqlite` 包内**的测试文件用 **`package sqlite`**。 | 与 P3-6 同款约束（`internal/pool/sqlite` 依赖 `internal/pool`，同包测试 import sqlite ⇒ import cycle）。 |
| **L13** | **「被用得最少优先」的排序规则**在包内**只写一处**：抽一个包内小helper `sortLeastUsedFirst([]Account)`，**加载器的 restrict 分支**与**调度器的旧路径**都用它。 | 这两处是**逐字相同**的排序代码 ⇒ 轮换规则一改就可能只改一处、两处不一致（L2 轮换直接失效）。评审规则把「逐字重复的逻辑块」列为 Important，与其等评审打回，不如方案里就定死。 |

---

## 二、存储层要加的一处（L2：`ListCandidates`）

`internal/pool/store.go` 的 `Store` 接口（**加在「账号」那一段，`ListAccounts` 后面**）：

```go
	// ListCandidates 列出「最该被领走」的候选账号,最多 limit 条。
	//
	// ⚠️ **只返回 fresh 的账号**,按 (used_count 升序, id 升序) 排 ——
	// 「被用得最少」的号先出去(轮换规则,与 Scheduler.pickCandidates 一致)。
	//
	// ⚠️ **limit <= 0 表示不限**;limit > 0 时**只取这么多条**。
	//
	// ⚠️ 为什么需要它:调度器以前每次取号都 ListAccounts —— **全量载入**,
	// 账号池一大就把整表读进内存。这个方法是「**有界**」的那条路。
	ListCandidates(ctx context.Context, limit int) ([]Account, error)
```

`internal/pool/sqlite/sqlite.go` 的实现（**放在 `ListAccounts` 后面**）：

```go
// scanAccountRows 把查询结果扫成账号切片。
//
// ⚠️ **ListAccounts 与 ListCandidates 共用它** —— 两段扫描代码逐字相同,
// 抄两份的话,将来加列/换扫描策略容易只改一处。
//
// ⚠️ errPrefix 只进**错误文本**(「账号」/「候选账号」),
// **不带邮箱/token/任何行内容**。
func scanAccountRows(rows *sql.Rows, errPrefix string) ([]pool.Account, error) {
	out := make([]pool.Account, 0, 8)
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, fmt.Errorf("扫描%s行: %w", errPrefix, err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("遍历%s行: %w", errPrefix, err)
	}
	return out, nil
}

// ListAccounts 列出全部账号,按 id 升序。
func (s *Store) ListAccounts(ctx context.Context) ([]pool.Account, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT `+accountColumns+` FROM accounts ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("列账号: %w", err)
	}
	defer rows.Close()
	return scanAccountRows(rows, "账号")
}

// ListCandidates 列出 fresh 的候选账号,按 (used_count, id) 升序,最多 limit 条。
//
// ⚠️ **有界**:limit > 0 时 SQL 里带 LIMIT ⇒ **Go 侧**只有 limit 行进内存,
// 与账号总数无关。
//
// ⚠️ **DB 侧要靠索引**:只有 `idx_accounts_status(status)` 的话,SQLite 会把
// **所有 fresh 行**取出来做**临时 B 树排序**再截 LIMIT ⇒ DB 侧仍是 O(账号数)。
// 所以 schema_index.sql 里必须有复合索引 **(status, used_count, id)** ——
// 有了它,ORDER BY 直接走索引,不用临时 B 树,读取量也只到 limit 行。
// (实测证据:EXPLAIN QUERY PLAN 里 **不该再出现** `USE TEMP B-TREE FOR ORDER BY`)
//
// ⚠️ 排序与 Scheduler.pickCandidates 的轮换规则一致(被用得最少的先出去),
// 只不过这里把它**下推到 SQL**,不必把整表读进内存再排。
func (s *Store) ListCandidates(ctx context.Context, limit int) ([]pool.Account, error) {
	query := `SELECT ` + accountColumns + ` FROM accounts WHERE status = 'fresh' ORDER BY used_count ASC, id ASC`
	args := make([]any, 0, 1)
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("列候选账号: %w", err)
	}
	defer rows.Close()
	return scanAccountRows(rows, "候选账号")
}
```

### 2.1 必须同时补的**复合索引**（否则「有界」只兑现了一半）

`internal/pool/sqlite/schema_index.sql` 现在只有：

```sql
CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);
```

**光有它不够** —— `WHERE status='fresh' ORDER BY used_count, id LIMIT n` 会走
`SEARCH accounts USING INDEX idx_accounts_status` + **`USE TEMP B-TREE FOR ORDER BY`**
⇒ SQLite 把**所有 fresh 行**排一遍才截 LIMIT，**DB 侧仍是 O(账号数)**。
（实测证据见 Task 1 报告 §六-1。）

⇒ 追加这条复合索引：

```sql
-- 候选查询要「按 (used_count, id) 排」—— 光有 idx_accounts_status 仍要先把所有 fresh 行
-- 排一遍(temp b-tree)再截 LIMIT,DB 侧还是 O(账号数)。
CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id);
```

⚠️ `CREATE INDEX IF NOT EXISTS` 是**幂等**的，而且 `Open` **每次都会执行** `schema_index.sql`
⇒ **既有库下次 `Open` 就自动补上索引**，不需要迁移脚本。

⚠️ 代价：INSERT/UPDATE 多维护一个索引 —— 账号表写入极少（注册/导入），换来的取号加速值。

⚠️ **验收方式**：`EXPLAIN QUERY PLAN` 里应当**不再出现** `USE TEMP B-TREE FOR ORDER BY`。
这条**不要写成断言**（SQLite 各版本的查询计划文本会变）—— 把它当**证据**写进报告，
测试里只断言「索引存在」（T1.7）。

⚠️ `accountColumns` / `scanAccount` 是该包里现成的（`ListAccounts` 就在用）—— **不要另写一个**。
⚠️ 全仓**只有这一份** `pool.Store` 实现（`internal/pool/sqlite/sqlite.go` 的 `var _ pool.Store = (*Store)(nil)`）
⇒ 接口加方法只影响这一个实现。

---

## 三、取号流程（有界 vs 全量）

```
Scheduler.Acquire(ctx, restrict)
  └─ acquireOnce ── 一个事务(_txlock=immediate) ─────────────────┐
     ├─ pickCandidates(ctx, txStore, restrict)                   │
     │    ├─ **有候选源** ⇒ candidates.Candidates(ctx, txStore, restrict, maxCandidates)
     │    │     └─ Loader: 有界查询 txStore.ListCandidates(ctx, min(Target, max))
     │    │                   ⇒ **只把一小撮账号读进内存**
     │    └─ **无候选源** ⇒ 老路: txStore.ListAccounts(ctx) 全量 + 内存排序
     ├─ acquireFrom(ctx, txStore, ids)  ← 逐个试领(顺序有意义)  │
     └─ IncrementUsed                                                    │
  ────────────────────────────────────────────────────────────────────┘
```

⚠️ **候选源拿到的是 `txStore`（事务绑定的那份）**，不是外层那个 —— 见 **L4**。

---

## 四、API 全文（照抄）

### 4.1 `internal/pool/loader.go`（新文件，package `pool`）

```go
package pool

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// DefaultLoadMultiplier 是「加载多少个账号顶一个并发」的默认倍数。
//
// ⚠️ 2~3 是经验值(规格 §7「常驻内存账号数 = 并发数 × 2~3」):
// 多留几个是因为号会被占用/冷却,少留几个会让并发上不去。
//
//	**成功率低时要往高了调** —— 调高的代价是多占内存,调低的代价是取不到号。
const DefaultLoadMultiplier = 3

// CandidateSource 提供候选账号 id。
//
// ⚠️ **实现方必须「有界」**:返回的条数不能超过调用方要的量 ——
// 调度器会把它们逐个试着领用,全量候选会把整张账号表读进内存。
//
// ⚠️ **st 是调用方当前正在用的存储句柄**(在事务里就是事务绑定的那份):
// 实现方**必须用它查询**。
//
//	理由:sqlite 的连接池上限是 1,事务一开那条连接就被占住 ——
// 候选源若拿自己那份 store 去查,会等一条永远不来的连接 ⇒ 死等。
type CandidateSource interface {
	// Candidates 返回候选账号 id,按「该被领走」的顺序排好。
	//
	// restrict 限定候选账号 id;为空表示不限。
	// max 限制最多返回多少个;<= 0 表示不限。
	Candidates(ctx context.Context, st Store, restrict []int64, max int) ([]int64, error)
}

// Loader 是「按并发数决定加载多少账号」的候选源。
//
// ⚠️ **它不持有存储层** —— 查询一律走调用方给的 Store(可能是事务绑定的那份)
// ⇒ 结构上就不可能用错句柄、也就不会死等(见 CandidateSource 的说明)。
//
// ⚠️ 它**不缓存账号**:每次取号都是一次有界查询。
// 缓存会带来额度/状态/used_count 的陈旧问题,收益远小于风险。
type Loader struct {
	mu          sync.Mutex
	concurrency int
	multiplier  int
}

// LoaderOptions 是 Loader 的配置。
type LoaderOptions struct {
	// Concurrency 是当前的并发上界(用户设置的)。
	Concurrency int
	// Multiplier 是「加载多少个账号顶一个并发」;<= 0 ⇒ DefaultLoadMultiplier。
	Multiplier int
}

// NewLoader 造一个加载器。
func NewLoader(opts LoaderOptions) *Loader {
	mult := opts.Multiplier
	if mult <= 0 {
		mult = DefaultLoadMultiplier
	}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = 1
	}
	return &Loader{concurrency: conc, multiplier: mult}
}

// Target 返回本次应该加载的账号数上界 = 并发数 × 倍数。
func (l *Loader) Target() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.concurrency * l.multiplier
}

// SetConcurrency 改并发上界(用户改了设置时调用)。
//
// ⚠️ **下一次取号立刻生效** —— 不需要重建加载器。
//
// n <= 0 ⇒ 视为 1。
func (l *Loader) SetConcurrency(n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n <= 0 {
		n = 1
	}
	l.concurrency = n
}

// Candidates 返回候选账号 id(实现 CandidateSource)。
//
// ⚠️ **有界**:最多 Target() 条 —— 这就是本卡的核心。
//
// ⚠️ restrict 非空时**不走有界查询**:调用方点名要的号可能不在
// 「最少使用」的前 N 条里,漏了它就等于调不动号 ⇒ 这时按 id 逐个取。
//
// ⚠️⚠️ **这条路径的返回条数只受 `max` 约束,不受 `Target()` 约束**(L10)
// —— 点名 N 个就加载 N 个,而且是写事务里 N 次 `GetAccount` 往返。
// ⇒ 调用方**别拿 restrict 当批量领号入口**(P4-1 已知这条)。
func (l *Loader) Candidates(ctx context.Context, st Store, restrict []int64, max int) ([]int64, error) {
	if st == nil {
		// ⚠️ 文案要说清是**调用方**没给句柄 —— 加载器按设计就没有存储层(L5),
		// 写成「加载器没有存储层」会让人以为加载器坏了。
		return nil, errors.New("调用方没有提供存储句柄")
	}
	if len(restrict) > 0 {
		return l.restricted(ctx, st, restrict, max)
	}
	limit := l.Target()
	if max > 0 && max < limit {
		limit = max
	}
	accs, err := st.ListCandidates(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("列候选账号: %w", err)
	}
	ids := make([]int64, 0, len(accs))
	for _, a := range accs {
		ids = append(ids, a.ID)
	}
	return ids, nil
}

// restricted 是「调用方点名要某些号」的分支。
//
// ⚠️ **不存在或已经不是 fresh 的号直接跳过**,不报错 ——
// 号刚被别人领走是正常情况,不是错误。
func (l *Loader) restricted(ctx context.Context, st Store, restrict []int64, max int) ([]int64, error) {
	picked := make([]Account, 0, len(restrict))
	for _, id := range restrict {
		a, err := st.GetAccount(ctx, id)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			// ⚠️ 错误文本只带**账号 id**(不是凭据)—— 与本仓既有风格一致。
			return nil, fmt.Errorf("读账号 id=%d: %w", id, err)
		}
		if a.Status != StatusFresh {
			continue
		}
		picked = append(picked, a)
	}
	// ⚠️ 排序规则与存储层的有界查询一致(被用得最少的先出去)。
	sortLeastUsedFirst(picked)
	ids := make([]int64, 0, len(picked))
	for _, a := range picked {
		ids = append(ids, a.ID)
		if max > 0 && len(ids) >= max {
			break
		}
	}
	return ids, nil
}

// sortLeastUsedFirst 按「被用得最少优先」排序(used_count 升序,相同则 id 升序)。
//
// ⚠️ **轮换规则只写这一处** —— 存储层的有界查询(SQL 的 ORDER BY)、
// 调度器的旧路径、加载器的 restrict 分支,三处必须永远是同一条规则。
// 抄成两份的话,规则一改就可能只改一处 ⇒ L2 轮换悄悄失效。
func sortLeastUsedFirst(accounts []Account) {
	sort.Slice(accounts, func(i, j int) bool {
		if accounts[i].UsedCount != accounts[j].UsedCount {
			return accounts[i].UsedCount < accounts[j].UsedCount
		}
		return accounts[i].ID < accounts[j].ID
	})
}
```

### 4.2 `internal/pool/lease.go`（改两处：选项 + 取号）

**选项**（`SchedulerOptions` 里加一个字段）：

```go
	// Candidates 是候选账号来源;nil ⇒ 用默认路径(全量 ListAccounts)。
	//
	// ⚠️ 给了它 ⇒ 每次取号只加载**有界**的一小撮候选(见 internal/pool/loader.go),
	// 账号池再大也不会把整表读进内存。
	//
	// ⚠️ **候选源必须用调度器传给它的那个 Store 查询**
	// (在事务里就是事务绑定的那份)—— 用自己那份会死等。
	Candidates CandidateSource
```

**字段与接线**（`Scheduler` 结构体、`NewScheduler`、`pickCandidates`）：

```go
type Scheduler struct {
	store              Store
	candidates         CandidateSource
	ttl                time.Duration
	forbiddenThreshold int
	suspectWindow      time.Duration
	maxCandidates      int
	now                func() time.Time
}
```

```go
func NewScheduler(store Store, opts SchedulerOptions) *Scheduler {
	s := &Scheduler{
		store:              store,
		candidates:         opts.Candidates,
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
```

```go
func (s *Scheduler) pickCandidates(ctx context.Context, st Store, restrict []int64) ([]int64, error) {
	// ⚠️ **有候选源 ⇒ 走它**:候选源只加载有界的一小撮(并发 × 倍数),
	// 账号池再大也不会把整表读进内存(本卡的核心)。
	//
	// ⚠️ **st 必须原样传下去** —— st 是事务绑定的那份 Store,
	// 候选源若拿自己那份去查,会在事务里等一条永远不来的连接 ⇒ 死等。
	if s.candidates != nil {
		return s.candidates.Candidates(ctx, st, restrict, s.maxCandidates)
	}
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
	sortLeastUsedFirst(picked)
	ids := make([]int64, 0, len(picked))
	for _, a := range picked {
		ids = append(ids, a.ID)
		if s.maxCandidates > 0 && len(ids) >= s.maxCandidates {
			break
		}
	}
	return ids, nil
}
```

⚠️ **旧路径改成调 `sortLeastUsedFirst` 之后，`lease.go` 里的 `sort` import 很可能变成没人用**
（`lease.go` 全文只有这一处 `sort.Slice`）⇒ **必须把那个 import 删掉**，
否则 `go build` 报 `imported and not used: "sort"`。

---

## 五、测试用例表（**逐条都要有**）

### Task 1 的测试（`internal/pool/sqlite/sqlite_test.go`，**包名 `sqlite`**）

| # | 测试名 | 断言 |
|---|---|---|
| T1.1 | `TestListCandidates_OnlyFresh` | 造 3 个 fresh + 2 个非 fresh ⇒ 返回的**只有** fresh 的那些 |
| T1.2 | `TestListCandidates_OrdersByUsedCountThenID` | `used_count` 小的在前；相同则 **id 小的在前** |
| T1.3 | `TestListCandidates_RespectsLimit` | 5 个 fresh、limit=2 ⇒ **只回 2 条** |
| T1.4 | `TestListCandidates_LimitNonPositiveMeansUnlimited` | limit=0 与 limit=-1 ⇒ **全部返回** |
| T1.5 | `TestListCandidates_EmptyPool` | 空表 ⇒ 返回**空**（`len == 0`，不报错） |
| T1.6 | `TestListCandidates_ExcludesLeasedAccounts` | 一个 `in_use`（已领走）的号**不出现**在结果里 |
| T1.7 | `TestListCandidates_CompositeIndexExists` | 复合索引 `idx_accounts_status_used` **存在**（查 `sqlite_master`）—— 钉住「别让人把索引删了」 |

### Task 2 的测试（`internal/pool/loader_test.go`，**包名 `pool_test`**）

⚠️ **必须是 `package pool_test`**：`internal/pool/sqlite` 依赖 `internal/pool`，同包测试再 import sqlite 会 **import cycle**。

| # | 测试名 | 断言 |
|---|---|---|
| T2.1 | `TestLoader_TargetIsConcurrencyTimesMultiplier` | 并发 10、倍数 3 ⇒ `Target() == 30` |
| T2.2 | `TestLoader_DefaultMultiplierIsThree` | `Multiplier` 取 0 与 -1 ⇒ `Target() == 并发数 × 3` |
| T2.3 | `TestLoader_SetConcurrencyChangesTarget` | 并发 10 ⇒ 30；`SetConcurrency(20)` ⇒ 60 |
| T2.4 | `TestLoader_CandidatesAreBoundedByTarget` | 造 **100** 个 fresh 号、并发 10、倍数 3 ⇒ `Candidates` **只回 30 条** |
| T2.5 | `TestLoader_CandidatesAreLeastUsedFirst` | 返回顺序 = `used_count` 升序（相同则 id 升序） |
| T2.6 | `TestLoader_RestrictOverridesBoundedQuery` | 点名一个 `used_count` **最大**（排在有界查询之外）的号 ⇒ **仍能取到它** |
| T2.7 | `TestLoader_RestrictSkipsNonFreshAndMissing` | restrict 里含一个非 fresh 的号与一个不存在的 id ⇒ 都被**跳过**、**不报错**，其余照常返回 |
| T2.8 | `TestLoader_RespectsMax` | `max = 5` ⇒ 最多回 5 条 |
| T2.9 | `TestLoader_FollowsConcurrencyAtRuntime` | 造 200 个 fresh 号；并发 10 ⇒ 30 条；`SetConcurrency(50)` ⇒ **150 条** |
| T2.10 | `TestScheduler_UsesCandidateSource` | 调度器接上 `Loader` ⇒ **一次 `ListAccounts` 都不许调**（用计数 store 断言调用次数 == 0）；且能领到号 |
| T2.11 | `TestScheduler_WithoutCandidateSourceKeepsLegacyPath` | **不接**候选源 ⇒ 仍然调 `ListAccounts`（计数 ≥ 1）—— 旧行为不变；**且领到的账号 id ≠ 0**（旧路也得真领到号） |
| T2.12 | `TestLoader_NilStoreReturnsError` | `Candidates(ctx, **nil**, nil, 0)` ⇒ 返回**错误**（不 panic）—— 钉住 §4.1 那个分支 |
| T2.13 | `TestLoader_RestrictIsNotBoundedByTarget` | 并发 10、倍数 3 ⇒ `Target()==30`；**点名 50 个** fresh 号 ⇒ **返回 50 个**（只受 `max` 约束）—— 钉住 L8/L10 的取舍（点名路径**不是有界的**） |
| T2.14 | `TestLoader_DoesNotHoldStore` | 用反射断言 `Loader` 的字段里**没有** `pool.Store` 类型的字段 —— 钉住 L5（**结构上**保证不会用错句柄、也就不会死等） |

⚠️ **T2.10 / T2.11 的计数 store 怎么写**（`pool_test` 里自定义一个包装类型）：

```go
// countingStore 是一个「会计数」的存储层包装。
//
// ⚠️ **关键是 WithTx 也要包一层** —— 调度器是在**事务里**调 ListAccounts 的,
// 不包这一层的话计数永远是 0 ⇒ 测试变成恒真。
type countingStore struct {
	pool.Store
	listCalls *int32
}

func (c *countingStore) ListAccounts(ctx context.Context) ([]pool.Account, error) {
	atomic.AddInt32(c.listCalls, 1)
	return c.Store.ListAccounts(ctx)
}

func (c *countingStore) WithTx(ctx context.Context, fn func(pool.Store) error) error {
	return c.Store.WithTx(ctx, func(tx pool.Store) error {
		return fn(&countingStore{Store: tx, listCalls: c.listCalls})
	})
}
```

---

## 六、变异自证（**十六条都要自己跑，交不出证据等于没做**）

做法：按下面的描述**故意改坏实现**，跑对应测试，确认**它真的变红**，且**红因与被测的那条约束对得上**；**还原**后再跑一遍确认变绿。

⚠️ **写变异前先自己算一遍这个变异会不会改变可观察行为**（账本 M138 的教训）。下面每一条都设计成**一定会红**。

⚠️ **还原命令的坑**（账本 **M173**，P3-5/P3-6 各踩过一次）：`git checkout -- <文件>` **只对「已跟踪且本次没改过」的文件才安全**。
本卡两个 Task 都会**改已跟踪的文件**（`store.go` / `lease.go` / `sqlite.go` / `sqlite_test.go`）
⇒ `git checkout --` 会把**本次的改动一起退掉** ⇒ 编译不过。
⇒ **正确做法**：动手改之前先 `cp <文件> <临时目录>/<名字>.pristine` 留一份 pristine 副本，
改完 `cp` 回去，并用 `md5sum` 校验还原到位；**不要**依赖 `git checkout --`。

⚠️ **anchor 命中次数必须打印并在 ≠1 时中止**（账本 **M234**）：
本仓工作区是 **CRLF**、索引是 LF ⇒ 用 LF 写的 anchor 去匹配**已跟踪**文件会**命中 0 处** ⇒
那一轮是「**没改坏**」的空跑，测试当然绿 —— 看起来跟「变异是恒等变换」一模一样，很容易误读。
⇒ anchor **不带行尾**；命中数 ≠ 1 ⇒ **中止**并重写 anchor。

| # | 变异 | 期望变红的测试 | 红因应该是 |
|---|---|---|---|
| **M1** | `ListCandidates` 去掉 `WHERE status='fresh'` | T1.1 / T1.6 | 非 fresh 的号出现在结果里 |
| **M2** | `ORDER BY used_count ASC, id ASC` 改成 `ORDER BY id` | T1.2 | 顺序不对（被用得多的排前面） |
| **M3** | `ListCandidates` **忽略 limit**（不拼 `LIMIT`） | T1.3 | 返回条数超过 limit |
| **M4** | `limit > 0` 改成 `limit >= 0` | T1.4 | limit=0 时返回 0 条（而不是全部） |
| **M4b** | 把 `schema_index.sql` 里的复合索引 `idx_accounts_status_used` **删掉** | T1.7 | 索引不存在（T1.7 变红）—— 钉住「别让人把索引删了，DB 侧就退回 O(账号数)」 |
| **M5** | `Target()` 忽略倍数（返回 `concurrency`） | T2.1 / T2.4 | 窗口变小（30 变成 10） |
| **M6** | `NewLoader` 不回落倍数（`<= 0` 时照用 0/负数） | T2.2 | `Target()` 不是 并发×3 |
| **M7** | `SetConcurrency` 不更新 `concurrency` | T2.3 / T2.9 | 改了并发但窗口没变 |
| **M8** | `Candidates` 调 `ListCandidates(ctx, 0)`（不限条数） | T2.4 / T2.9 | 返回条数超过 Target（把整表拉进来了） |
| **M9** | `Candidates` **忽略 `restrict`**（一律走有界查询） | T2.6 | 点名的号取不到 |
| **M10** | `Scheduler.pickCandidates` 忽略 `s.candidates`（仍走老路） | T2.10 | `ListAccounts` 被调用了（计数 ≠ 0） |
| **M11** | `restricted` 分支**不跳过**非 fresh 的号 | T2.7 | 非 fresh 的号进了候选 |
| **M12** | `Candidates` 忽略 `max` | T2.8 | 返回条数超过 max |
| **M13** | 去掉 `Candidates` 里的 `st == nil` 分支 | T2.12 | nil 句柄不再返回错误（变成 panic/空指针） |
| **M14** | **点名路径也套上 `Target()` 约束**（把返回条数截到 `Target()`） | T2.13 | 点名的 50 个号被截成 30 个 ⇒ **点名要的号被悄悄丢掉**（L8 被破） |
| **M15** | 给 `Loader` 加一个 `store Store` 字段 | T2.14 | 反射断言发现 `Loader` 持有 `Store` 字段（L5 被破） |

（合计 **十六条**；M1~M4、M4b 属 Task 1，M5~M12、M13~M15 属 Task 2。）

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

1. **P4-1（网关）**：
   - ⚠️ **别拿 `restrict` 当批量领号入口** —— 点名路径的返回条数**只受 `max` 约束、不受 `Target()` 约束**（L10），且是写事务里 N 次 `GetAccount` 往返（`_txlock=immediate` 全程持写锁）⇒ 点名几百个号会把写锁按很久。   - ⚠️ 若上游真的要「批量点名大量账号」，需要**另加一条专用查询**，不要复用 `restrict`。
   - 网关起进程时按「用户设置的并发数」造 `Loader`（`NewLoader(pool.LoaderOptions{Concurrency: n, Multiplier: m})`），
     塞进 `pool.NewScheduler(store, pool.SchedulerOptions{Candidates: loader, ...})`；
   - 用户改并发 ⇒ 调 `loader.SetConcurrency(n)`，**不要**重建调度器；
   - 「倍数」建议**先按 3 起**，上线后按实际成功率调（成功率低就往高调，见 L6）。
2. **P4 / P5（限流）**：规格 §7 的「并发上界 = min(用户设置的并发上限, 当前可用账号数)」
   —— 「当前可用账号数」这一半要靠 `ErrNoAvailableAccount` 回压，**本卡不实现背压**。
3. **P5-1（分布式存储）**：本卡的有界查询是**单节点**语义；多节点下每个节点各查各的，
   候选集可能重叠 ⇒ 真正的互斥靠租约原语（已有）。
4. **账本**：本卡新发现的 Minor 与已修项，登记进 `docs/orchestration/deferred-minors.md`（编号接在现有最大号之后）。

---

### Task 1: 存储层的有界查询 `ListCandidates`

**任务目标**：让存储层能**有界**地给出「最该被领走」的候选账号 —— 现在调度器只能全量 `ListAccounts`。

**任务结果（完成的定义）**：
- `ListCandidates(ctx, limit)` 只返回 fresh 的账号，按 `(used_count, id)` 升序，最多 `limit` 条；
- **复合索引 `(status, used_count, id)` 已建** ⇒ `EXPLAIN QUERY PLAN` 里**不再有** `USE TEMP B-TREE FOR ORDER BY`（DB 侧才真正有界）；
- 扫描代码**只有一份**（`scanAccountRows` 被两个方法共用）；
- 本任务自己的 7 条测试全绿；全仓 `go build / go vet / go test` 全绿。

**Files:**
- Modify: `internal/pool/store.go`（`Store` 接口加方法 + 契约注释）
- Modify: `internal/pool/sqlite/sqlite.go`（实现 + 注释改准 + 抽 `scanAccountRows`）
- Modify: `internal/pool/sqlite/schema_index.sql`（**加复合索引** `(status, used_count, id)`）
- Modify: `internal/pool/sqlite/sqlite_test.go`（补 T1.1~T1.7）

**Interfaces:**
- Consumes: `accountColumns` / `scanAccount`（`internal/pool/sqlite` 包内现成的）。
- Produces: `pool.Store.ListCandidates(ctx context.Context, limit int) ([]Account, error)` —— **Task 2 的加载器依赖这个签名**。

- [ ] **Step 1: 改接口与实现**（照抄 §二 的两段 —— **含 `scanAccountRows` 抽出来的版本**）
- [ ] **Step 1b: 加复合索引**（照抄 §2.1）—— 缺了它 DB 侧就不是有界的
- [ ] **Step 1c: 验一下查询计划**：`EXPLAIN QUERY PLAN` **不应再出现** `USE TEMP B-TREE FOR ORDER BY`（**当证据写进报告**，不要写成断言）
- [ ] **Step 2: 补 T1.1~T1.7**（在 `internal/pool/sqlite/sqlite_test.go` 里）
- [ ] **Step 3: 跑测试**：`go test ./internal/pool/... -count=1` ⇒ 全绿
- [ ] **Step 4: 跑变异 M1、M2、M3、M4、M4b** ⇒ 都要**红**，且红因与 §六 一致；跑完按 §六 的「还原命令的坑」**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验；⚠️ **不要用 `git checkout --`**：这三个文件本次改过 ⇒ 它会把改动一起退掉）
- [ ] **Step 5: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :<file> | gofmt -d` 对每个改动的 .go 文件为空
- [ ] **Step 6: 提交**（显式路径）：
  ```bash
  git add internal/pool/store.go internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go internal/pool/sqlite/schema_index.sql
  git commit -m "feat(pool): 存储层加有界候选查询 ListCandidates —— 别再每次取号全量载入

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

---

### Task 2: 加载器 `Loader` + 调度器接线

**任务目标**：把「加载多少账号」这个窗口做出来（并发 × 倍数），并让调度器走它 ⇒ 取号时的内存占用与**账号总数**脱钩。

**任务结果（完成的定义）**：
- 并发 10、倍数 3、池里 100 个号 ⇒ 一次取号**只加载 30 个**；
- 调度器接上加载器 ⇒ **一次 `ListAccounts` 都不调**；
- 不接加载器 ⇒ 旧行为**一个字都没变**；
- 本任务自己的 14 条测试全绿。

**Files:**
- Create: `internal/pool/loader.go`
- Create: `internal/pool/loader_test.go`（**包名 `pool_test`**）

**Interfaces:**
- Consumes: `pool.Store`（**新增的 `ListCandidates`**、`GetAccount`）、`pool.Account`（`Status` / `UsedCount` / `ID`）、`pool.StatusFresh`、`pool.ErrNotFound`、`pool.DefaultLoadMultiplier`（本 Task 定义）、`pool.CandidateSource`（本 Task 定义）、`pool.SchedulerOptions`（**本 Task 要加 `Candidates` 字段**）、`pool.Scheduler.pickCandidates`（**本 Task 要改**）。
- Produces: `pool.CandidateSource` / `pool.Loader` / `pool.LoaderOptions` / `pool.NewLoader` / `(*Loader).Target` / `(*Loader).SetConcurrency` / `(*Loader).Candidates`；`pool.SchedulerOptions.Candidates`。

**Notes:**
- ⚠️ 测试文件**必须**是 `package pool_test`（`internal/pool/sqlite` 依赖 `internal/pool`，同包测试 import sqlite 会 **import cycle**）。
- ⚠️ **候选源必须用调度器传给它的那个 Store 查询**（L4）—— 调度器在事务里调它，
  用自己那份 store 会**死等**（连接池上限 1）。这条是**硬约束**，写完自己验一遍：
  跑一次接上 `Loader` 的取号，**不能挂住**。
- ⚠️ **不碰** `internal/pool/sqlite/`（Task 1 改过了）、**不碰** `internal/pool/quota.go`、`internal/pool/import.go`。

- [ ] **Step 1: 写失败的测试**（T2.1~T2.14 在 `internal/pool/loader_test.go`）
- [ ] **Step 2: 跑测试确认失败**：`go test ./internal/pool/ -count=1` ⇒ 期望 FAIL（`Loader` 还不存在）
- [ ] **Step 3: 实施 `internal/pool/loader.go`**（照抄 §4.1）
- [ ] **Step 4: 改 `internal/pool/lease.go`**（照抄 §4.2：选项字段 + 结构体字段 + `NewScheduler` + `pickCandidates`）
  ⚠️ 旧路径的排序改成调 `sortLeastUsedFirst`（L13）⇒ **`lease.go` 的 `sort` import 要删掉**，否则编译报「imported and not used」
- [ ] **Step 5: 跑测试确认通过**：`go test ./internal/pool/... -count=1` ⇒ 期望 PASS
- [ ] **Step 6: 跑变异 M5~M15** ⇒ 每条都要**红**，且红因与 §六 表里写的一致；跑完按 §六 的「还原命令的坑」**还原**（pristine 副本 + `cp` 回去 + `md5sum` 校验）
- [ ] **Step 7: 全仓自检**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ 全绿；`git show :<file> | gofmt -d` 对每个新增/改动的 .go 文件为空
- [ ] **Step 8: 提交**（显式路径）：
  ```bash
  git add internal/pool/loader.go internal/pool/loader_test.go internal/pool/lease.go
  git commit -m "feat(pool): 动态加载 —— 按并发数有界地取候选,调度器不再全量载入账号表

  Co-Authored-By: Claude Code <noreply@anthropic.com>"
  ```

---

## 明确**不做**的事（本卡范围外）

- **不做常驻账号缓存**（L9）—— 真正的常驻缓存归 P4。
- **不做背压**（并发上界 = min(设置值, 可用账号数) 的后半截）—— 归 P4 / P5 的限流。
- **不改 `internal/pool/state.go`**（状态机已定稿，P3-3 已归档）。
- **不改 `internal/pool/quota.go` / `internal/pool/import.go`**（P3-6 / P3-5 已归档）。
- **不改 `internal/imgapi` / `internal/proxy`**。
- **不实现手机短信验证码、不碰真实账号**。
- **不碰 git 历史里的凭据残留**（P0-8 / X-1）—— 未获用户拍板前不得改写历史，也不得 push。
