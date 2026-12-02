# P3-7 Task 2 报告：加载器 `Loader` + 调度器接线

> 卡：`docs/orchestration/tasks/P3-7.md`（Task 2）
> brief：`.superpowers/sdd/2026-12-02-p3-7-dynamic-loading/task-2-brief.md`
> 范围：**只做 Task 2**（Task 1 的存储层 `ListCandidates` 只消费、不改）

---

## 一、结论速览

| 项 | 结果 |
|---|---|
| 状态 | **DONE** |
| 实现提交 | 见文末「提交」一节 |
| 测试 | T2.1~T2.11 共 **11 条**，全绿；全仓 `go build / go vet / go test ./... -count=1` 全绿 |
| 变异自证 | M5~M12 共 **8 条**（M6 跑了两种写法），**每条都真的红过**，全部按 pristine 副本还原且 md5 一致 |
| 碰过的文件 | `internal/pool/loader.go`（新）、`internal/pool/loader_test.go`（新）、`internal/pool/lease.go`（改）—— **只有这 3 个** |

---

## 二、改了哪些文件、每一处**为什么**

### 2.1 `internal/pool/loader.go`（新建，package `pool`）

照抄 brief §4.1 全文，**一字未改**。构成：

| 元素 | 为什么有它 |
|---|---|
| `DefaultLoadMultiplier = 3` | 规格 §7「常驻内存账号数 = 并发数 × 2~3」；3 取区间上沿（宁可多留几个也别取不到号，L6） |
| `CandidateSource` 接口 | L3：调度器的**可选**候选源；签名带 `st Store` 是 **L4 的硬约束**（见 2.3） |
| `Loader`（**不持有存储层**） | L5：持有存储层就会诱发 L4 的死等（实现者会顺手用它自己那份） |
| `NewLoader` / `Target` / `SetConcurrency` | L6（倍数回落 3）、L7（运行时改并发，下一次取号立刻生效，`n<=0` 视为 1） |
| `Candidates` | 本卡核心：**有界**（最多 `Target()` 条）；`max` 与 `Target()` 取小的上界（L10） |
| `restricted` | L8：`restrict` 非空时**按 id 逐个取**，跳过非 fresh 与不存在的（跳过而非报错：号刚被别人领走是正常情况） |
| `sortLeastUsedFirst` | **L13：轮换规则只写这一处**（存储层 SQL 的 ORDER BY、调度器旧路径、加载器 restrict 分支三处必须是同一条规则） |

### 2.2 `internal/pool/lease.go`（改）

| 改动 | 为什么 |
|---|---|
| 删掉 `"sort"` import | 旧路径的排序改成调 `sortLeastUsedFirst` 之后，`lease.go` 全文再无 `sort.Slice` ⇒ 不删会报 `imported and not used: "sort"` |
| `Scheduler` 结构体加字段 `candidates CandidateSource` | L3：调度器要多一个候选源 |
| `SchedulerOptions` 加字段 `Candidates CandidateSource` | L3：**可选** ⇒ 不给就保持现在的全量路径（向后兼容，P3-4 的既有行为一个字都不变） |
| `NewScheduler` 里 `candidates: opts.Candidates` | 接线 |
| `pickCandidates` 开头分支：`if s.candidates != nil { return s.candidates.Candidates(ctx, st, restrict, s.maxCandidates) }` | 本卡核心：走候选源 ⇒ 每次取号只加载**有界**的一小撮（并发 × 倍数），账号池再大也不全量载入 |
| 旧路径的 `sort.Slice(...)` → `sortLeastUsedFirst(picked)` | L13：轮换规则只写一处 |
| `pickCandidates` 的文档注释加一行「有候选源时排序由候选源负责；下面这段排序规则只管默认路径」 | 方案外**纯注释**补充：加了候选源之后，原注释里的「排序」已不是全局事实，不改会误导读者 |

### 2.3 `internal/pool/loader_test.go`（新建，package `pool_test`）

⚠️ **包名必须是 `pool_test`**：`internal/pool/sqlite` 依赖 `internal/pool`，同包测试再 import sqlite ⇒ **import cycle**（L12）。

---

## 三、每条测试：**测试名 + 断言的是什么**

文件：`internal/pool/loader_test.go`（`package pool_test`）

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T2.1 | `TestLoader_TargetIsConcurrencyTimesMultiplier` | 并发 10、倍数 3 ⇒ `Target() == 30`（窗口公式本身） |
| T2.2 | `TestLoader_DefaultMultiplierIsThree` | `DefaultLoadMultiplier == 3`；且 `Multiplier` 取 **0 与 -1** 两条都回落成 `并发 × 3`（只测 0 的话，「<= 0 才回落」写成「== 0 才回落」测不出来） |
| T2.3 | `TestLoader_SetConcurrencyChangesTarget` | 并发 10 ⇒ 30；`SetConcurrency(20)` ⇒ **60**（同一个加载器实例，不重建） |
| T2.4 | `TestLoader_CandidatesAreBoundedByTarget` | 池里 **100** 个 fresh 号、并发 10、倍数 3 ⇒ `Candidates` **只回 30 条**（钉住「内存与账号总数脱钩」：回 100 条就红） |
| T2.5 | `TestLoader_CandidatesAreLeastUsedFirst` | 返回顺序 = `used_count` 升序、相同则 **id 升序**（造 used_count `3,1,2,1` ⇒ 期望顺序 `ids[1], ids[3], ids[2], ids[0]`；第 0 与第 3 个同分 ⇒ 钉住 id 决胜） |
| T2.6 | `TestLoader_RestrictOverridesBoundedQuery` | 点名一个 `used_count` **最大**（必然排在有界窗口之外）的号 ⇒ **仍能取到它**（L8：有界查询会漏掉它 ⇒ 调不动号） |
| T2.7 | `TestLoader_RestrictSkipsNonFreshAndMissing` | restrict 里含一个非 fresh 的号与一个**不存在**的 id ⇒ 两者都被**跳过**、**不报错**，两个 fresh 号照常返回 |
| T2.8 | `TestLoader_RespectsMax` | 窗口 30、调用方 `max=5` ⇒ 只回 **5** 条（L10：两个上界取小的那个） |
| T2.9 | `TestLoader_FollowsConcurrencyAtRuntime` | 200 个 fresh 号；并发 10 ⇒ **30** 条；`SetConcurrency(50)` ⇒ **150** 条（同一个实例的第二次调用） |
| T2.10 | `TestScheduler_UsesCandidateSource` | 调度器接上 `Loader` ⇒ **一次 `ListAccounts` 都不许调**（计数 store，调用次数 == 0）**且能领到号**（`lease.Account.ID != 0`） |
| T2.11 | `TestScheduler_WithoutCandidateSourceKeepsLegacyPath` | **不接**候选源 ⇒ 仍然调 `ListAccounts`（计数 ≥ 1）—— 旧行为不变（L3 的向后兼容） |

### 3.1 计数 store 怎么写的

与 brief §五 给的写法一致，关键点是 **`WithTx` 也要包一层**：

```go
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

⚠️ 不包 `WithTx` 的话，调度器在**事务里**调 `ListAccounts`，计数永远是 0 ⇒ T2.10/T2.11 都变成恒真。

### 3.2 **L4 的自验：接上 `Loader` 取一次号没有挂住**

`TestScheduler_UsesCandidateSource` 走的是真路径：调度器 → `WithTx` →（事务绑定的那份 Store）→ `Loader.Candidates` → `st.ListCandidates(ctx, limit)`。
sqlite 的连接池上限是 1、`_txlock=immediate` ⇒ 若候选源拿**自己那份** store 去查，此刻会**死等**（挂住，不是报错）。
实测：**该用例 0.02s 通过**（整包 `go test ./internal/pool/` 3.0s，无超时）。⇒ L4 成立。

---

## 四、变异自证（M5~M12）：**逐条证据**

### 4.1 做法（按 brief §六 的两条硬约束）

1. **动手前先留 pristine 副本**：`<file>.pristine`（`cp` 语义），**不用 `git checkout --`**（本卡改过 `lease.go` 三个已跟踪文件中的两个，`git checkout --` 会把本次改动一起退掉）。
2. **变异脚本打印 anchor 命中次数，≠1 即中止**（账本 M234）。本仓 `core.autocrlf=true`（工作区 CRLF、索引 LF）⇒ **anchor 一律不带行尾**（单行、无换行）⇒ 命中数稳定为 1。
3. 变异 → 跑对应测试 → **要求变红** → 用 pristine 副本 `cp` 回去 → **md5 校验还原到位**（脚本同时打印「变异前 md5 / pristine md5 / 还原后 md5」三个值）。

脚本为临时工具，跑完已删除，**未提交**。

### 4.2 逐条结果

| # | 怎么改的（anchor → replacement） | 期望变红的测试 | 实际变红的测试 | 红因（关键输出） | 还原校验 |
|---|---|---|---|---|---|
| **M5** | `loader.go`：`return l.concurrency * l.multiplier` → `return l.concurrency` | T2.1 / T2.4 | **T2.1 + T2.4** | `Target() = 10, 期望 30`；`Candidates 返回 10 条, 期望 30`（窗口变小） | pristine md5=`c41c0e531744b03aab2262b9a0172358` ⇒ 还原后 md5=`c41c0e531744b03aab2262b9a0172358` **一致** |
| **M6** | `loader.go`：`if mult <= 0 {` → `if mult < 0 {`（不回落 0 的那条） | T2.2 | **T2.2** | `Multiplier=0 时 Target() = 0, 期望 21` | 同上 **一致** |
| **M6b** | `loader.go`：`mult = DefaultLoadMultiplier` → `mult = 0`（**完全不回落**，更贴近 M6 原文） | T2.2 | **T2.2** | `Multiplier=0 时 Target() = 0, 期望 21` **且** `Multiplier=-1 时 Target() = 0, 期望 21`（两条分支都咬住） | 同上 **一致** |
| **M7** | `loader.go`：`l.concurrency = n` → `l.concurrency = l.concurrency`（`SetConcurrency` 不更新） | T2.3 / T2.9 | **T2.3 + T2.9** | `SetConcurrency(20) 后 Target() = 30, 期望 60`；`改并发后取到 30 条, 期望 150` | 同上 **一致** |
| **M8** | `loader.go`：`accs, err := st.ListCandidates(ctx, limit)` → `…ListCandidates(ctx, 0)`（**不限条数** ⇒ 整表进内存） | T2.4 / T2.9 | **T2.4 + T2.9** | `Candidates 返回 100 条, 期望 30`；`第一次取到 200 条, 期望 30` | 同上 **一致** |
| **M9** | `loader.go`：`if len(restrict) > 0 {` → `if len(restrict) > 0 && false {`（**忽略 restrict**，一律走有界查询） | T2.6 | **T2.6** | `候选 = 2, 期望 1(点名的号必须能取到)` | 同上 **一致** |
| **M10** | `lease.go`：`if s.candidates != nil {` → `if s.candidates != nil && false {`（调度器**忽略候选源**，仍走老路） | T2.10 | **T2.10** | `ListAccounts 被调用了 1 次, 期望 0(接了候选源就不该全量载入)` | pristine md5=`df2704bdaf5c7ae4535388ebb7dfae66` ⇒ 还原后 md5=`df2704bdaf5c7ae4535388ebb7dfae66` **一致** |
| **M11** | `loader.go`：`if a.Status != StatusFresh {` → `if false {`（`restricted` 分支**不跳过**非 fresh） | T2.7 | **T2.7** | `Candidates 返回 3 条, 期望 2(非 fresh 与不存在的都被跳过)` | 同上 **一致** |
| **M12** | `loader.go`：`if max > 0 && max < limit {` → `if false {`（**不理会调用方给的 `max`**） | T2.8 | **T2.8** | `Candidates 返回 30 条, 期望 5(max 更小,取小的那个上界)` | 同上 **一致** |

⚠️ **M8 与 M12 没有搞混**：
- **M8** 改的是**传给存储层的 `limit`**（`ListCandidates(ctx, limit)` → `ListCandidates(ctx, 0)`）⇒ 效果是「把整表拉进来」，红在 **条数超过 Target**；
- **M12** 改的是**不理会调用方的 `max`**（不把 `max` 折进 `limit`）⇒ 效果是「返回条数超过 max」，红在 **T2.8（max=5 却回 30 条）**。

⚠️ **M10 跑了两遍**：第一遍跑完之后我又给 `pickCandidates` 加了一行文档注释（§2.2 末行）⇒ `lease.go` 的 md5 变了 ⇒ **重跑了 M10**，让「pristine md5 = 还原后 md5」对应的是**最终提交的那份文件**（上表里记的是重跑那一遍的值）。
（`loader.go` 在 M5~M12 之间**没有再改动过** ⇒ 它的 md5 全程是 `c41c0e53…`。）

### 4.3 还原的最终确认

```
$ md5sum internal/pool/loader.go internal/pool/lease.go   # 全部还原后
c41c0e531744b03aab2262b9a0172358  internal/pool/loader.go
df2704bdaf5c7ae4535388ebb7dfae66  internal/pool/lease.go
$ git status --short
 M internal/pool/lease.go
?? internal/pool/loader.go
?? internal/pool/loader_test.go     # ← 只有预期的三个文件,没有 .pristine 残留
```

（`.pristine` 副本跑完已删除，未提交。）

---

## 五、验收命令与输出

```
$ go build ./...            # 无输出 = 通过
$ go vet ./...              # 无输出 = 通过
$ go test ./... -count=1 -timeout 300s
ok  gptrgtry/internal/auth           ok  gptrgtry/internal/browserfp     ok  gptrgtry/internal/fingerprint
ok  gptrgtry/internal/httpclient     ok  gptrgtry/internal/imgapi        ok  gptrgtry/internal/mailbox
ok  gptrgtry/internal/pkce           ok  gptrgtry/internal/pool          ok  gptrgtry/internal/pool/imgquota
ok  gptrgtry/internal/pool/sqlite    ok  gptrgtry/internal/prooftoken    ok  gptrgtry/internal/proxy
ok  gptrgtry/internal/register       ok  gptrgtry/internal/sentinel      ok  gptrgtry/internal/so
ok  gptrgtry/internal/totp           ok  gptrgtry/internal/turnstile     ok  gptrgtry/internal/util
```

Task 2 的 11 条（`-v`）：

```
--- PASS: TestLoader_TargetIsConcurrencyTimesMultiplier (0.00s)
--- PASS: TestLoader_DefaultMultiplierIsThree (0.00s)
--- PASS: TestLoader_SetConcurrencyChangesTarget (0.00s)
--- PASS: TestLoader_CandidatesAreBoundedByTarget (0.14s)
--- PASS: TestLoader_CandidatesAreLeastUsedFirst (0.02s)
--- PASS: TestLoader_RestrictOverridesBoundedQuery (0.03s)
--- PASS: TestLoader_RestrictSkipsNonFreshAndMissing (0.03s)
--- PASS: TestLoader_RespectsMax (0.08s)
--- PASS: TestLoader_FollowsConcurrencyAtRuntime (0.25s)
--- PASS: TestScheduler_UsesCandidateSource (0.02s)
--- PASS: TestScheduler_WithoutCandidateSourceKeepsLegacyPath (0.03s)
ok  	gptrgtry/internal/pool	0.830s
```

**格式（看索引）**：

```
$ git show :internal/pool/loader.go      | gofmt -d   # 空
$ git show :internal/pool/loader_test.go | gofmt -d   # 空
$ git show :internal/pool/lease.go       | gofmt -d   # 空
```

---

## 六、与方案**不一致**的地方（请协调方裁定）

方案本身**没有被偷偷改**：`internal/pool/loader.go` 与 `internal/pool/lease.go` 的实现**逐字照抄** brief §4.1 / §4.2。以下三处是**方案未覆盖**的落地细节：

1. **测试文件复用同包已有的 `newStore` helper**（来自 `internal/pool/import_test.go`）。
   `loader_test.go` 与 `import_test.go` 同属 `package pool_test`（同目录的外部测试包共享顶层标识符）⇒ 复用同一个 `newStore` 而不是再写一个 `sqlite.Open` 包装。
   ⇒ **副作用**：`loader_test.go` 与 `import_test.go` 有编译期耦合（后者被删/改名会连带前者编译失败）。判断：可接受（同包共享 helper 是 Go 惯例，本仓 `quota_test.go` / `lease_test.go` 已在同包共享 `ptrInt` 等）。

2. **测试造号用了一个全局序号 `loaderSeedSeq`**。
   起因：第一版按「第几个」造邮箱/设备 id/会话 id，同一测试里造两批号时撞上「会话 id 已被占用」（`UNIQUE` 约束）⇒ 改成全局递增序号保证唯一。
   ⇒ 这是**实现细节的修正**，不改变任何断言。

3. **`pickCandidates` 的文档注释加了一行**（见 §2.2 末行）。
   原文只描述了旧路径的排序规则；加了候选源之后那不再是全局事实，不改会误导。**纯注释**，不动行为。

**没有做的事**（确认本卡边界）：没碰 `internal/pool/sqlite/`、`internal/pool/store.go`、`internal/pool/quota.go`、`internal/pool/import.go`；没做常驻缓存（L9）、没做背压、没改卡片状态、没碰 git 历史。

---

## 七、我**没有**验证、但认为有风险的地方

1. **「`Loader` 不持有存储层」只有结构保证，没有自动化守卫**。
   L5 靠的是「`Loader` 结构体里没有 `Store` 字段」⇒ 编译期就不可能用错句柄。但**没有任何测试/编译期断言**钉住「将来不许给它加一个 `Store` 字段」。
   （对比：`internal/pool/import_test.go` 里有 `var _ pool.ProxyAllocator = ...` 这类跨包编译期断言的先例。）
   ⇒ 若要更硬的护栏，可在 `loader_test.go` 加一条「用反射断言 `Loader` 没有 `Store` 类型的字段」——**方案未要求，本卡未做**，留给你裁定。

2. **`Candidates` 的 `st == nil` 分支没有测试覆盖**。
   方案 §4.1 里有 `if st == nil { return nil, errors.New("加载器没有存储层") }`，但 §五 的 11 条测试里没有对应用例 ⇒ 该分支目前**未被验证**。按方案实现，未擅自加测试。

3. **`restricted` 分支是 O(len(restrict)) 次 `GetAccount`**。
   在事务里逐个查（每次一次往返）。点名几十个号时会有几十次查询。
   ⚠️ 这**不是**「全量载入」（只查点名的号，与账号总数无关），但与「有界查询」不同路。**未做性能测量**；若上游真的频繁点名大量账号，值得再评估。

4. **「内存占用与账号总数脱钩」只在 Go 侧验证了**。
   本卡证明的是「**每次取号加载进内存的账号数**有界」（T2.4：100 个号只加载 30 条；M8 变异证明不限条数会退化成 100 条）。
   DB 侧的有界性（复合索引、不出现 `USE TEMP B-TREE FOR ORDER BY`）是 **Task 1** 的证据，本卡未重测。

5. **`Scheduler.MaxCandidates` 与 `Loader.Target()` 的交互在「restrict 非空」时只有一个上界生效**。
   `restricted` 分支里 `max` 生效（截断到 `max`），但**不再受 `Target()` 约束**（方案 L8 的原意：点名的号要能取到，哪怕超过窗口）。
   ⇒ 若调用方点名 100 个号，加载器会返回 100 个（不是 30 个）。
   这是**方案 L8 与 L10 的既定取舍**（L8 优先），不是本卡的实现偏差；但它是「有界」这个目标上的**已知缺口**，**未做测试**（方案 §五 也没这条）。**建议下游（P4-1）注意**：调用方别拿 `restrict` 当批量领号的入口。

---

## 八、提交

```
$ git add internal/pool/loader.go internal/pool/loader_test.go internal/pool/lease.go
$ git commit -m "feat(pool): 动态加载 —— 按并发数有界地取候选,调度器不再全量载入账号表

Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

（提交用**显式路径**，未用 `git add -A`；报告文件单独一个 docs 提交。）
