# P3-9 Task 2 实施报告 —— 403 端到端(累计、封禁、不再被取号、只能人工解禁)

> 任务卡:`docs/orchestration/tasks/P3-9.md`
> brief:`.superpowers/sdd/2026-12-02-p3-9-threshold/task-2-brief.md`
> 方案:`docs/superpowers/plans/2026-12-02-p3-9-forbidden-threshold.md`
> 实施者:Task 2 的 fresh subagent
> 日期:2026-12-02
> 修订:**修复轮 1**(任务评审 Important-1 + Minor)—— T2.6 补「默认路径」子场景 + 新增变异 M9;
> M6 的证据补齐(第一轮的输出块是节选,漏了 T2.2)。详见 **§十一**。

---

## 一、做了什么

**只交付一处改动**:`internal/pool/threshold_test.go` **追加**端到端测试(包名仍是 `pool_test`)。
**没有碰任何实现文件** —— `internal/pool/threshold.go`(Task 1 的产物)、`internal/pool/state.go`(P3-3)、
`internal/pool/lease.go`(P3-4)、`internal/pool/sqlite/sqlite.go`(P3-1)一个字节都没改
(`git diff --stat` 对这四个文件为空,见 §三)。

新增内容分两块:

1. **端到端 fixture**(符号一律带 `thr` 前缀 —— 同目录的 `lease_test.go` 已经占了
   `fixture` / `newFixture` / `baseTime` / `rawRow`,同包重名会编译不过):
   - `thrBaseTime`:固定「现在」的基准时刻(整秒 —— `status_until` 按秒截断);
   - `thrWindow = 10 * time.Minute`:测试用的嫌疑窗口,**刻意不等于** `DefaultSuspectWindow`(30 分钟)——
     用同一个值的话,「策略给的窗口生效」与「`NewScheduler` 兜底成 30 分钟」结果一样,断言就没有鉴别力;
   - `thrFixture`:真 sqlite 库(`sqlite.WithClock` 固定时钟)+ 调度器 + **只读旁路连接**;
   - `thrFixture.expireWindow`:**用真状态机**模拟「窗口到期」——
     读账号 ⇒ `Step(TriggerTimeElapsed, Params{Now: 窗口之后})` ⇒ `SetStatus` 写回库。
     ⚠️ **没有**直接 `UPDATE accounts SET status='fresh'`(那绕过了状态机,测不到「计数保留」);
   - `thrFixture.advanceTo`:推进固定时钟 —— 一律**不用 `time.Sleep`**;
   - `thrFixture.raw`:走**只读旁路连接**查 `status` / `status_until` / `forbidden_count` / `last_error`
     (`pool.Account` 里读不全 `forbidden_count`;在开着的写事务里查同一个库会死锁,
     本项目 `db.SetMaxOpenConns(1)`)。

2. **8 条端到端测试 T2.1 ~ T2.8**(见 §二)。

### 逐条测试与断言要点

| 编号 | 测试名 | 断言的是什么 |
|---|---|---|
| T2.1 | `TestReleaseForbiddenBelowThresholdSuspects` | 计数 0 + 阈值 3 ⇒ 落库 `suspect`、`forbidden_count = 1`、`status_until = now + 窗口`(按**秒**比,因为 `toDBTime` 截断) |
| T2.2 | `TestReleaseForbiddenAtThresholdBans` | 计数 2 + 阈值 3 ⇒ 第 3 次 403 落库 **`banned`**、`forbidden_count = 3`;顺带断言 `Transition.Next == StatusBanned` |
| T2.3 | `TestForbiddenCountAccumulatesAcrossSuspectWindow` | ⚠️ 钉住 **L9**:① 第 1 次 403 ⇒ `suspect`/count=1;② 窗口到期(真状态机)⇒ `fresh`,**count 仍是 1**;③ 再 403 ⇒ count=2;④ 再到期 ⇒ `fresh`,count 仍是 2;⑤ 第 3 次 403 ⇒ **`banned`**/count=3 —— **跨窗口累计到了阈值** |
| T2.4 | `TestForbiddenWithoutThresholdNeverBans` | 阈值 0 ⇒ 连打 **5** 次 403 ⇒ 每次都 `suspect`、`forbidden_count` 照涨(1→5)、**永不 `banned`**。⚠️ `opts` **预填** `ForbiddenThreshold: 3` 再用零阈值策略 `Apply` 覆盖 —— 不预填的话「阈值确实是 0」没有鉴别力 |
| T2.5 | `TestDefaultPolicyBansOnThirdForbidden` | 用 `DefaultForbiddenPolicy()` 经 **`Apply`** 接到 `SchedulerOptions`(不是手填常量)⇒ 第 3 次 403 ⇒ `banned` —— **证明默认值真的接上了** |
| T2.6 | `TestBannedAccountIsNotPicked` | 封禁后**两条取号路径**都要拿不到这个号:① **候选源(loader)路径**(`opts.Candidates` 接上 `pool.NewLoader`)—— `ListCandidates` 的结果**不含**它,`Acquire` 拿到的是**别的号**;② **默认路径**(**不接**候选源 ⇒ `ListAccounts` + Go 侧 `Status != StatusFresh` 过滤)—— `Acquire` **必须成功**且拿到**别的号**。⚠️ 两个子场景**各自自建 fixture**(不共用被候选源污染的调度器) |
| T2.7 | `TestBannedAccountRecoversOnlyManually` | `banned` ⇒ `Step(TriggerManualEnable)` ⇒ `fresh`(并写回库复核);而 `Step(TriggerTimeElapsed)` 对 `banned` ⇒ **`ErrIllegalTransition`**(取 3 天后的时刻,证明等再久也不会自己回来)—— 没有「到期自动回池」的路(L12) |
| T2.8 | `TestQuotaRecoveryIndependentFromForbiddenThreshold` | ⚠️ 钉住 **L8**:① 额度用完走 `quota_exhausted` + **自己的**恢复时刻(`ResetAt`),`forbidden_count` 不动;② 额度到期回 `fresh` 也**不清** `forbidden_count`。⚠️ 计数**预置成 5**(已超过阈值 3)—— 计数低于阈值时,「额度路径会不会被 403 阈值影响」看不出来 |

> T2.1 ~ T2.8 全部用 `pool.ForbiddenPolicy{...}.Apply(&opts)` 接线 —— 阈值与窗口都是**注入**进去的,
> 不是直接手填常量(除 T2.5 用 `DefaultForbiddenPolicy()` 外)。

---

## 二、命令与关键输出

### `go build ./...`

```
=== go build ./... ===
OK
```

### `go vet ./...`

```
=== go vet ./... ===
OK
```

### `go test ./... -count=1`(全仓)

```
ok  	gptrgtry/cmd/regtest	0.536s
ok  	gptrgtry/internal/auth	0.264s
ok  	gptrgtry/internal/browserfp	0.650s
ok  	gptrgtry/internal/fingerprint	0.624s
ok  	gptrgtry/internal/httpclient	0.897s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.489s
ok  	gptrgtry/internal/mailbox	1.729s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.587s
ok  	gptrgtry/internal/pool	3.540s
ok  	gptrgtry/internal/pool/errmap	0.609s
ok  	gptrgtry/internal/pool/imgquota	0.241s
ok  	gptrgtry/internal/pool/sqlite	3.078s
ok  	gptrgtry/internal/prooftoken	0.847s
ok  	gptrgtry/internal/proxy	0.231s
ok  	gptrgtry/internal/register	0.268s
ok  	gptrgtry/internal/sentinel	0.313s
ok  	gptrgtry/internal/so	0.500s
ok  	gptrgtry/internal/totp	0.474s
ok  	gptrgtry/internal/turnstile	0.700s
ok  	gptrgtry/internal/util	0.612s
```

### 本卡新增的 8 条(单独跑一遍)

```
=== RUN   TestReleaseForbiddenBelowThresholdSuspects
--- PASS: TestReleaseForbiddenBelowThresholdSuspects (0.08s)
=== RUN   TestReleaseForbiddenAtThresholdBans
--- PASS: TestReleaseForbiddenAtThresholdBans (0.10s)
=== RUN   TestForbiddenCountAccumulatesAcrossSuspectWindow
--- PASS: TestForbiddenCountAccumulatesAcrossSuspectWindow (0.12s)
=== RUN   TestForbiddenWithoutThresholdNeverBans
--- PASS: TestForbiddenWithoutThresholdNeverBans (0.14s)
=== RUN   TestDefaultPolicyBansOnThirdForbidden
--- PASS: TestDefaultPolicyBansOnThirdForbidden (0.14s)
=== RUN   TestBannedAccountIsNotPicked
=== RUN   TestBannedAccountIsNotPicked/候选源路径
=== RUN   TestBannedAccountIsNotPicked/默认路径
--- PASS: TestBannedAccountIsNotPicked (0.23s)
    --- PASS: TestBannedAccountIsNotPicked/候选源路径 (0.11s)
    --- PASS: TestBannedAccountIsNotPicked/默认路径 (0.12s)
=== RUN   TestBannedAccountRecoversOnlyManually
--- PASS: TestBannedAccountRecoversOnlyManually (0.10s)
=== RUN   TestQuotaRecoveryIndependentFromForbiddenThreshold
--- PASS: TestQuotaRecoveryIndependentFromForbiddenThreshold (0.09s)
PASS
ok  	gptrgtry/internal/pool	1.253s
```

### 索引的 `gofmt -d`(`core.autocrlf=true`,只能验索引)

```
$ git show :internal/pool/threshold_test.go | gofmt -d
(空 = 干净)
```

工作区那份也干净:

```
$ gofmt -d internal/pool/threshold_test.go | head -40
(空)
```

---

## 三、变异自证(M5 ~ M8)

### 做法

- 改之前先 `cp` 出 **pristine 副本**(临时目录 `C:\Users\admin\AppData\Local\Temp\p3-9-mut\pristine\`),
  改完用 `cp` 拷回去 + `md5sum` 校验 —— **没有用 `git checkout --`**;
- 变异脚本(临时工具,`mut.py`,**用完即删、不提交**)会**打印「锚点命中次数」**,命中数 ≠ 1 就**中止、不改文件**;
- 脚本按目标文件的实际行尾(CRLF)转换锚点,避免多行锚点在 CRLF 工作区里匹配不上。

pristine 副本与工作区的初始 md5(改之前):

```
cdbbe690aa677a5b236cc8ba9d63e6ff *internal/pool/state.go
df2704bdaf5c7ae4535388ebb7dfae66 *internal/pool/lease.go
bd57dea36988efc592102e35d01ce668 *internal/pool/sqlite/sqlite.go
```

### M5 —— `state.go`:`count >= p.ForbiddenThreshold` 改成 `count > p.ForbiddenThreshold`

**锚点命中次数:1**

```
锚点命中次数: 1
已改: internal/pool/state.go
```

**红的测试(整包 `go test ./internal/pool/ -count=1 -v`)**:

```
--- FAIL: TestStep_ForbiddenAtThresholdBans (0.00s)
--- FAIL: TestScheduler_ReleaseForbiddenAtThresholdBans (0.07s)
--- FAIL: TestScheduler_ReleaseCallerThresholdOverridesScheduler (0.07s)
--- FAIL: TestReleaseForbiddenAtThresholdBans (0.07s)
--- FAIL: TestForbiddenCountAccumulatesAcrossSuspectWindow (0.13s)
--- FAIL: TestDefaultPolicyBansOnThirdForbidden (0.12s)
--- FAIL: TestBannedAccountIsNotPicked (0.11s)
    --- FAIL: TestBannedAccountIsNotPicked/候选源路径 (0.06s)
    --- FAIL: TestBannedAccountIsNotPicked/默认路径 (0.04s)
--- FAIL: TestBannedAccountRecoversOnlyManually (0.06s)
FAIL
FAIL	gptrgtry/internal/pool	5.133s
```

**我这 8 条里的失败信息**:

```
    threshold_test.go:361: 迁移结果 = "suspect"; 想要 banned
    threshold_test.go:438: 第 3 次 403 后状态 = "suspect"; 想要 banned(跨窗口累计到了阈值)
    threshold_test.go:515: 第 3 次 403 后状态 = "suspect"; 想要 banned(默认阈值 3 真的接上了)
    threshold_test.go:566: A 的状态 = "suspect"; 想要 banned
    threshold_test.go:627: A 的状态 = "suspect"; 想要 banned
    threshold_test.go:674: 库里状态 = "suspect"; 想要 banned
```

**红因与方案 §六 一致**:「恰好等于阈值时不该封却封了 ⇒ 提前一次」——
实际红因是**反过来的方向**:恰好等于阈值时**没封**(3 > 3 为假)⇒ 该封的没封 ⇒ 阈值实际晚一次才触发。
方案表写的「会让哪条红」= T2.2、T2.5,**都红了**(T2.3 也一并红,因为它的第 3 次 403 同样打在阈值上)。

**还原校验**:

```
$ cp $TMP/pristine/state.go internal/pool/state.go
$ md5sum internal/pool/state.go $TMP/pristine/state.go
cdbbe690aa677a5b236cc8ba9d63e6ff *internal/pool/state.go
cdbbe690aa677a5b236cc8ba9d63e6ff *.../pristine/state.go
```

### M6 —— `sqlite.SetStatus` 在改状态时**清零 `forbidden_count`**

> ⚠️ **落点与方案 §六 写的不一样,详见 §五「与方案不一致的地方」。**
> 方案写的是「`state.go` 的 `stepTimeElapsed` 里 `suspect` → `fresh` 时清零 `forbidden_count`」,
> 但 `state.go` 的 `Transition` 只有 `Next` / `Until` / `CountForbidden` / `ReleaseLease` / `Reason` 五个字段,
> **没有任何字段能表达「把计数清零」** —— 状态机只产出迁移,不写库。
> 真正落库这一步是 `sqlite.SetStatus`(方案 §一 自己写的:
> 「`SetStatus` **不碰** `forbidden_count` ⇒ 状态变化不会清计数」,`sqlite.go:709`)。
> ⇒ M6 的**可执行落点**是 `sqlite.SetStatus` 的 UPDATE。**红因与方案表写的完全一致**:
> 「跨窗口累计失效 ⇒ 永远攒不到阈值(L9)」。

**锚点命中次数:1**

```
锚点命中次数: 1
已改: internal/pool/sqlite/sqlite.go
```

改动(`SetStatus` 的 UPDATE 多一列 `forbidden_count = 0,`):

```sql
UPDATE accounts SET
  status = ?, status_until = ?, last_error = ?, updated_at = ?,
  forbidden_count = 0,          -- ← 变异注入
  lease_token      = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_token      END,
```

**红的测试(整包 `go test ./internal/pool/ -count=1 -v`)**:

```
--- FAIL: TestScheduler_ReleaseForbiddenAtThresholdBans (0.04s)
--- FAIL: TestScheduler_ReleaseForbiddenZeroThresholdOnlyCounts (0.04s)
--- FAIL: TestReleaseForbiddenAtThresholdBans (0.06s)
--- FAIL: TestForbiddenCountAccumulatesAcrossSuspectWindow (0.04s)
--- FAIL: TestForbiddenWithoutThresholdNeverBans (0.05s)
--- FAIL: TestDefaultPolicyBansOnThirdForbidden (0.05s)
--- FAIL: TestQuotaRecoveryIndependentFromForbiddenThreshold (0.04s)
FAIL
FAIL	gptrgtry/internal/pool
```

**我这 8 条里的失败信息**:

```
    threshold_test.go:368: forbidden_count = 1; 想要 3
    threshold_test.go:407: 窗口到期后 forbidden_count = 0; 想要 1(跨窗口累计,不许清零)
    threshold_test.go:472: 第 2 次 403 后 forbidden_count = 1; 想要 2(计数照涨)
    threshold_test.go:515: 第 3 次 403 后状态 = "suspect"; 想要 banned(默认阈值 3 真的接上了)
    threshold_test.go:737: 额度用完后 forbidden_count = 0; 想要 5(额度路径不许动 403 计数)
```

> ⚠️ **修复轮 1 更正(评审指出)**:本卡**第一轮**交回时,这段输出是**节选**(只列了 4 条 `=== RUN`),
> **漏了 T2.2**。评审者复跑确认 **T2.2 在 M6 下也红**(红因 `forbidden_count = 1; 想要 3`)——
> 与上面的完整输出一致。机理:`Scheduler.Release` 里 `SetStatus`(被变异清零)在
> `IncrementForbidden` **之前**调用 ⇒ 计数先被清成 0、再 +1 ⇒ 净结果是 1 而不是 3。
> ⇒ 下面汇总表的 M6 行已按完整输出补齐。

**红因与方案 §六 一致**:指定的 **T2.3** 红,红因正是「跨窗口累计失效」(计数被清成 0)。
(T2.2 / T2.4 / T2.5 / T2.8 也一并红 —— 它们同样依赖「状态变化不清计数」这条不变式。)

**还原校验**:

```
$ cp $TMP/pristine/sqlite.go internal/pool/sqlite/sqlite.go
$ md5sum internal/pool/sqlite/sqlite.go $TMP/pristine/sqlite.go
bd57dea36988efc592102e35d01ce668 *internal/pool/sqlite/sqlite.go
bd57dea36988efc592102e35d01ce668 *.../pristine/sqlite.go
```

### M7 —— `sqlite.ListCandidates` 的 SQL 去掉 `WHERE status = 'fresh'`

**锚点命中次数:1**

```
锚点命中次数: 1
已改: internal/pool/sqlite/sqlite.go
```

改动:

```go
// 变异前
query := `SELECT ` + accountColumns + ` FROM accounts WHERE status = 'fresh' ORDER BY used_count ASC, id ASC`
// 变异后
query := `SELECT ` + accountColumns + ` FROM accounts ORDER BY used_count ASC, id ASC`
```

**红的测试(整包 `go test ./internal/pool/ -count=1 -v`)**:

```
--- FAIL: TestBannedAccountIsNotPicked (0.08s)
    --- FAIL: TestBannedAccountIsNotPicked/候选源路径 (0.04s)
FAIL
FAIL	gptrgtry/internal/pool
```

**我这 8 条里的失败信息**:

```
    threshold_test.go:576: 候选里出现了被封的号 id=1
```

> ⚠️ **只有「候选源路径」子场景红**,「默认路径」子场景仍绿 —— 这是**对的**:
> M7 拆的是 **SQL 侧**那道过滤,默认路径走的是 `ListAccounts`,根本不经过那条 SQL。
> ⇒ M7 与 M9 恰好是**一对**:M7 拆 SQL 侧、M9 拆 Go 侧,两个都要红,互不替代。

**红因与方案 §六 一致**:指定的 **T2.6** 红,红因正是「`banned` 号被取走(L11)」——
候选列表里出现了被封的号。

> ⚠️ 补充一条实现事实(不是方案的错,是我在写测试时发现的):
> `Scheduler.pickCandidates` 的**默认路径**走的是 `Store.ListAccounts` + Go 侧过滤 `status != fresh`,
> **不走** `ListCandidates` 的 SQL ⇒ 光改 `ListCandidates` 影响不到默认路径的取号。
> 要让这条变异被端到端抓住,T2.6 必须**显式断言 `ListCandidates` 的结果**,
> 并且把调度器接到候选源(`pool.NewLoader`)上 —— 后者走的就是 `ListCandidates` SQL。
> 这也是 T2.6 断言 ①(直接查 `ListCandidates`)与断言 ②(`Acquire` 拿到别的号)分开写的原因。
>
> ⚠️ **修复轮 1 补齐**:任务评审指出这条描述只覆盖了**候选源路径**,
> **默认路径**(Go 侧那道过滤)**零断言** ⇒ 删掉它全套测试照样全绿。
> ⇒ 已在 T2.6 里补「默认路径」子场景 + 新增变异 **M9**(见 §十一)。

**还原校验**:

```
$ cp $TMP/pristine/sqlite.go internal/pool/sqlite/sqlite.go
$ md5sum internal/pool/sqlite/sqlite.go $TMP/pristine/sqlite.go
bd57dea36988efc592102e35d01ce668 *internal/pool/sqlite/sqlite.go
bd57dea36988efc592102e35d01ce668 *.../pristine/sqlite.go
```

### M8 —— `lease.go`:`Scheduler.Release` 里去掉 `params.ForbiddenThreshold` 的回落

**锚点命中次数:1**

```
锚点命中次数: 1
已改: internal/pool/lease.go
```

改动(整块回落被摘掉;留下 `_ = s.forbiddenThreshold` 是为了让字段仍被引用,
**语义与「删掉回落」完全相同**,且不会让编译报未使用):

```go
// 变异前
		if params.ForbiddenThreshold <= 0 {
			params.ForbiddenThreshold = s.forbiddenThreshold
		}
// 变异后
		_ = s.forbiddenThreshold
```

**红的测试(整包 `go test ./internal/pool/ -count=1 -v`)**:

```
--- FAIL: TestScheduler_ReleaseForbiddenAtThresholdBans (0.03s)
--- FAIL: TestReleaseForbiddenAtThresholdBans (0.02s)
--- FAIL: TestForbiddenCountAccumulatesAcrossSuspectWindow (0.07s)
--- FAIL: TestDefaultPolicyBansOnThirdForbidden (0.04s)
--- FAIL: TestBannedAccountIsNotPicked (0.09s)
    --- FAIL: TestBannedAccountIsNotPicked/候选源路径 (0.04s)
    --- FAIL: TestBannedAccountIsNotPicked/默认路径 (0.04s)
--- FAIL: TestBannedAccountRecoversOnlyManually (0.04s)
FAIL
FAIL	gptrgtry/internal/pool
```

**我这 8 条里的失败信息**:

```
    threshold_test.go:361: 迁移结果 = "suspect"; 想要 banned
    threshold_test.go:438: 第 3 次 403 后状态 = "suspect"; 想要 banned(跨窗口累计到了阈值)
    threshold_test.go:515: 第 3 次 403 后状态 = "suspect"; 想要 banned(默认阈值 3 真的接上了)
    threshold_test.go:566: A 的状态 = "suspect"; 想要 banned
    threshold_test.go:627: A 的状态 = "suspect"; 想要 banned
    threshold_test.go:674: 库里状态 = "suspect"; 想要 banned
```

**红因与方案 §六 一致**:指定的 **T2.2、T2.5** 都红了,红因正是「调度器配的阈值传不进去 ⇒ 永远不封」。

**还原校验**:

```
$ cp $TMP/pristine/lease.go internal/pool/lease.go
$ md5sum internal/pool/lease.go $TMP/pristine/lease.go
df2704bdaf5c7ae4535388ebb7dfae66 *internal/pool/lease.go
df2704bdaf5c7ae4535388ebb7dfae66 *.../pristine/lease.go
```

### M9 —— `lease.go`:`pickCandidates` **默认路径**里删掉 Go 侧过滤 `if a.Status != StatusFresh { continue }`

> ⚠️ 这条是**修复轮 1 新增**的(任务评审 Important-1 引进,方案 §六 已加)。
> **M7 与 M9 是一对**:M7 拆 **SQL 侧**那道过滤(`ListCandidates` 的 `WHERE status = 'fresh'`),
> M9 拆 **Go 侧**那道(`pickCandidates` 默认路径的 `a.Status != StatusFresh`)——
> **两个都要红,互不替代**。

**锚点命中次数:1**

```
锚点命中次数: 1
已改: internal/pool/lease.go
```

改动(默认路径的候选筛选里去掉状态判断;`_ = a.Status` 是无副作用的占位,让循环体保持合法):

```go
// 变异前
		if a.Status != StatusFresh {
			continue
		}
// 变异后
		_ = a.Status
```

**红的测试(整包 `go test ./internal/pool/ -count=1 -v`)**:

```
--- FAIL: TestBannedAccountIsNotPicked (0.10s)
    --- FAIL: TestBannedAccountIsNotPicked/默认路径 (0.05s)
FAIL
FAIL	gptrgtry/internal/pool
```

**我这 8 条里的失败信息**:

```
    threshold_test.go:645: 取号: 没有可用的账号
```

**红因与方案 §六 一致**:指定的 **T2.6** 红,红因正是「默认路径把 `banned` 号取走了」——
更准确地说,是默认路径**把取号预算浪费在不可用的号上**,导致池子 starve ⇒ `Acquire` 直接失败。

> ⚠️ **为什么 M9 在整包里只红了 T2.6 一条**:Go 侧那道过滤此前**没有任何断言咬它**
> —— 删掉它,其余 12 条测试(含 `lease_test.go` 的 `TestScheduler_AcquireSkipsNonFresh`)照样全绿
> (存储层 `claimAccount` 的 `WHERE id = ? AND status = 'fresh'` 兜住了「领走封号」这件事,
> 但**兜不住「预算被封号吃掉」**)。⇒ 这正是任务评审 Important-1 指出的覆盖缺口,现已补上。
>
> ⚠️ 顺带确认 M7 与 M9 **互不替代**:M7 跑完**只有「候选源路径」子场景红**,
> M9 跑完**只有「默认路径」子场景红** —— 两条取号路径各自被自己的变异抓住。

**还原校验**:

```
$ cp $TMP/pristine/lease.go internal/pool/lease.go
$ md5sum internal/pool/lease.go $TMP/pristine/lease.go
df2704bdaf5c7ae4535388ebb7dfae66 *internal/pool/lease.go
df2704bdaf5c7ae4535388ebb7dfae66 *.../pristine/lease.go
```

### 收尾:确认没留下任何变异

> ⚠️ 下面是**第一轮交回时**的快照(测试文件当时已 `git add`);**修复轮 1** 的同类快照见 §十一.3。

```
$ git status --porcelain
M  internal/pool/threshold_test.go

$ git diff --stat -- internal/pool/state.go internal/pool/lease.go internal/pool/sqlite/sqlite.go internal/pool/threshold.go
(以上为空 = 没动过)

$ md5sum internal/pool/state.go internal/pool/lease.go internal/pool/sqlite/sqlite.go ...
cdbbe690aa677a5b236cc8ba9d63e6ff *internal/pool/state.go
df2704bdaf5c7ae4535388ebb7dfae66 *internal/pool/lease.go
bd57dea36988efc592102e35d01ce668 *internal/pool/sqlite/sqlite.go
```

（三个 md5 与改之前的 pristine 完全一致 ⇒ 还原到位。）

### 变异结果汇总

| 编号 | 改动落在哪 | 锚点命中 | 指定应红的测试 | 实际红的测试(限我这 8 条) | 红因是否与方案一致 |
|---|---|---|---|---|---|
| M5 | `internal/pool/state.go` | 1 | T2.2、T2.5 | **T2.2、T2.3、T2.5、T2.6、T2.7** | ✅ 一致(等于阈值时没封 ⇒ 晚一次触发) |
| M6 | `internal/pool/sqlite/sqlite.go`(`SetStatus`) | 1 | T2.3 | **T2.2、T2.3、T2.4、T2.5、T2.8** | ✅ 一致(跨窗口累计失效) |
| M7 | `internal/pool/sqlite/sqlite.go`(`ListCandidates`) | 1 | T2.6 | **T2.6 / 候选源路径** | ✅ 一致(banned 号出现在候选里) |
| M8 | `internal/pool/lease.go`(`Release` 回落) | 1 | T2.2、T2.5 | **T2.2、T2.3、T2.5、T2.6、T2.7** | ✅ 一致(阈值传不进去 ⇒ 永远不封) |
| M9 | `internal/pool/lease.go`(`pickCandidates` Go 侧过滤) | 1 | T2.6 | **T2.6 / 默认路径** | ✅ 一致(默认路径把封号排进候选 ⇒ 预算被吃掉 ⇒ 池子 starve) |

> M6 那一行的「实际红的测试」在**修复轮 1** 里补齐过 —— 第一轮交回时那格只写了 T2.3(+T2.4、T2.5、T2.8),
> **漏了 T2.2**(评审者复跑确认 T2.2 也红)。现在按整包 `-v` 的完整输出填。
>
> M7 与 M9 各自**只**红自己那条路径的子场景 ⇒ 两条取号路径**各自被自己的变异咬住**,
> 互不替代、互不覆盖。

---

## 四、遇到的问题与解决方式

### 1. brief 的 Step 2「跑测试确认失败 ⇒ 期望 FAIL」在本轮**不适用**

brief §八 Task 2 的 Step 2 写的是「跑测试确认失败 ⇒ 期望 FAIL(隔离行为还不成立)」。
但**隔离行为其实已经存在**:迁移规则(P3-3 的 `state.go`)、阈值回落(P3-4 的 `lease.go`)、
原子计数(P3-1 的 `IncrementForbidden`)、`banned` 不在候选 SQL 里(P3-1 的 `ListCandidates`)
—— 本卡(Task 1 + Task 2)只补了**阈值的来源**与**端到端证明**。
⇒ 8 条测试**第一次跑就是绿的**,没有「先红后绿」的过程。
**「红」的证据由变异自证(M5 ~ M8)提供** —— 这也是本卡真正想证明的:这些测试**有鉴别力**,
不是恒绿的摆设。**没有偷偷改方案**,在这里如实报告。

### 2. 同包重名:`fixture` / `newFixture` / `baseTime` / `rawRow` 已被 `lease_test.go` 占用

`internal/pool` 的外部测试包里,`lease_test.go` 已经声明了 `fixture`、`newFixture`、`baseTime`、
`rawRow`、`acctOpt`;`errors_test.go` 有 `errBaseTime`;`quota_test.go` 有 `quotaBaseTime`。
⇒ 本文件的新符号一律带 `thr` 前缀(`thrFixture` / `newThrFixture` / `thrBaseTime` / `thrWindow` / `thrRow`),
避免同包重名。**没有改任何既有测试文件。**

### 3. `internal/pool` 的 `pickCandidates` 默认路径**不走** `ListCandidates` 的 SQL

默认路径是 `Store.ListAccounts` + Go 侧过滤 `status != fresh` ⇒ 变异 M7(改 `ListCandidates` 的 SQL)
**抓不到**默认路径的取号。
⇒ T2.6 做两件事:① **显式断言 `ListCandidates` 的结果不含被封的号**;
② 把调度器接到 `pool.NewLoader` 候选源上,让取号路径真的走 `ListCandidates` SQL。
（这条是实现事实,不是方案错了 —— 但方案 §六 M7 只说了「去掉 `WHERE status = 'fresh'`」,
没说清默认路径走哪条 SQL。）

⚠️ **修复轮 1 补上另一半**:任务评审(Important-1)指出 —— 光有 ①②,Go 侧那道过滤**零断言**
⇒ 删掉它全套测试照样全绿。⇒ 已补「默认路径」子场景 + 变异 **M9**(见 §十一)。

### 4. `status_until` 落库是整数秒(`toDBTime` 截断)

⇒ 全部断言按**秒**比(`thrBaseTime.Add(window).Unix()`),不用 `time.Time` 直接比。

### 5. 「窗口到期」目前没有扫描器(P3-10 才做)

⇒ 用**真状态机**模拟:读账号 ⇒ `Step(TriggerTimeElapsed, Params{Now: 窗口之后})` ⇒ `SetStatus` 写回库。
**没有**直接 `UPDATE accounts SET status='fresh'` —— 那条路绕过了状态机,测不到「计数保留」。

### 6. 读 `forbidden_count` 不能在开着的写事务里查

本项目 `db.SetMaxOpenConns(1)` ⇒ 在写事务里用旁路连接查同一个库会**死锁**。
⇒ 所有 `forbidden_count` / `status_until` 的读取都走**独立的只读旁路连接**
(`sql.Open("sqlite", dsn)` + `SetMaxOpenConns(1)`),且**不在**任何事务里查。

### 7. M6 的落点(state.go → sqlite.SetStatus)与方案 §六 不一致

见 §五。**没有改方案**,在这里报告,由协调方裁定。

---

## 五、与方案不一致的地方(交协调方裁定)

| # | 方案 §六 写的 | 实际落点 | 原因 | 红因是否一致 |
|---|---|---|---|---|
| 1 | **M6**:`state.go` 的 `stepTimeElapsed` 里 `suspect` → `fresh` 时清零 `forbidden_count` | `internal/pool/sqlite/sqlite.go` 的 `SetStatus`(UPDATE 多一列 `forbidden_count = 0`) | `state.go` 的 `Transition` 只有 `Next` / `Until` / `CountForbidden` / `ReleaseLease` / `Reason`,**没有字段能表达「清零计数」** —— 状态机只产出迁移,不写库;真正落库这一步是 `SetStatus`(方案 §一 自己也写了「`SetStatus` 不碰 `forbidden_count` ⇒ 状态变化不会清计数」,`sqlite.go:709`)。按方案原文改 `state.go` **在当前数据结构下不可执行** | ✅ 一致(T2.3 红,红因「跨窗口累计失效」) |

除此之外,测试名、断言要点、注入方式(`Apply`)、包名(`pool_test`)、固定时钟、只读旁路连接、
真状态机模拟窗口到期 —— 全部照方案 §五 的表格逐条落地。

---

## 六、顾虑

1. **M6 的落点与方案 §六 不一致**(见 §五)—— 请协调方裁定:是把方案 §六 M6 的描述改成
   「`sqlite.SetStatus` 在改状态时清零 `forbidden_count`」,还是给 `Transition` 加一个
   「清零计数」的字段(那是**实现变更**,不属于本卡的纯测试范围)。
   本卡按前者执行,红因与方案表写的完全一致。

2. **M5 的红因方向与方案表的措辞相反**:方案写「恰好等于阈值时不该封却封了 ⇒ 提前一次」,
   但把 `>=` 改成 `>` 之后的实际现象是「恰好等于阈值时**没封** ⇒ 阈值**晚**一次才触发」。
   指定的 T2.2、T2.5 都红了、红因同族(该封的没封),但措辞需要更正 —— 建议协调方把方案 §六 M5 的
   「为什么会红」一栏改成「恰好等于阈值时**没封** ⇒ 晚一次触发」。

3. **「窗口到期」靠测试里手工调状态机模拟**,仓库里**还没有扫描器**(P3-10 才做)。
   ⇒ 这 8 条测试**不能**替代 P3-10 的扫描器:真上线后,suspect/额度到期是由后台扫描器落库的,
   那条路径目前**没有**端到端覆盖。建议在 P3-10 的卡片里点名「补一条扫描器落库的端到端」。

4. ~~**T2.6 的默认取号路径与候选源路径走的 SQL 不同**~~ —— ⚠️ **修复轮 1 已解决**:
   原来 T2.6 只接了候选源,默认路径(Go 侧那道 `Status != StatusFresh` 过滤)**零断言**
   ⇒ 删掉它全套测试照样全绿(任务评审 Important-1)。
   ⇒ 现在 T2.6 有**两个子场景**、各自自建 fixture:
   ① 候选源路径(`opts.Candidates = pool.NewLoader(...)`)⇒ 咬住 **SQL 侧**过滤(变异 M7);
   ② 默认路径(`opts.Candidates` **不设** + `MaxCandidates: 1`)⇒ 咬住 **Go 侧**过滤(变异 M9)。

5. **T2.8 我把 `forbidden_count` 预置成 5(超过阈值 3)**,比方案表的字面要求更强 ——
   方案只说「额度用完的账号走 `quota_exhausted` + 自己的恢复时刻,403 阈值不影响它」。
   预置成 5 才能真的测出「额度路径不被 403 阈值插手」(预置 0 或 1 时,额度路径与 suspect 路径的差别看不出来)。
   如果协调方要求严格照方案字面,把预置值改回 0 即可(测试仍会绿,但那条断言会变弱)。

6. **`Schedule.Release` 的回落只在 `params.ForbiddenThreshold <= 0` 时发生**(P3-4 的既有语义)。
   T2.1 ~ T2.8 全部传 `pool.Params{}`(阈值 0)⇒ 走的正是**回落**这条路 ⇒ 端到端证明了
   「阈值是从调度器配置注入的」。但**没有**覆盖「调用方显式给阈值 ⇒ 调用方优先」那条分支
   —— `lease_test.go` 的 `TestScheduler_ReleaseCallerThresholdOverridesScheduler` 已经覆盖了它,
   本卡不重复。

7. **临时辅助工具**(`mut.py` 与 pristine 副本)放在 `C:\Users\admin\AppData\Local\Temp\p3-9-mut\`,
   **不在仓库里**、不提交;跑完已删除。

---

## 七、交付物清单

| 文件 | 状态 |
|---|---|
| `internal/pool/threshold_test.go` | **追加** T2.1 ~ T2.8 + 端到端 fixture(包名仍 `pool_test`);T1.1 ~ T1.4 一字未改。**修复轮 1**:T2.6 拆成「候选源路径 / 默认路径」两个子场景 |
| `docs/orchestration/reports/P3-9-task2-report.md` | 本文件 |
| `internal/pool/threshold.go` | **未改**(Task 1 的定稿) |
| `internal/pool/state.go` / `lease.go` / `sqlite/sqlite.go` | **未改**(变异已全部还原,md5 校验过) |

---

## 十一、修复轮 1(任务评审 Important-1 + Minor)

> 评审结论:**代码质量 ✅ 通过**,8 条测试与 4 条变异逐条核对过、无假绿;
> **规格符合性 ❌ 不符合** —— 1 条 Important ⇒ 走 ① 补默认路径子场景。

### 11.1 改了什么、为什么

| 项 | 内容 |
|---|---|
| **Important-1** | **T2.6 只覆盖了「候选源(loader)路径」,默认路径(`ListAccounts` + Go 侧 `Status != StatusFresh` 过滤,`lease.go:186`)零断言** ⇒ 删掉那道过滤,全套测试照样全绿 ⇒ 它是 **L11 的承重实现**却没人钉住 |
| **修法(协调方裁定走 ①)** | T2.6 改成**两个子测试**(`t.Run`),**各自自建 fixture**,不共用被候选源污染的调度器 |
| **新变异 M9** | `lease.go` 的 `pickCandidates` 默认路径里删掉 Go 侧过滤 ⇒ **T2.6 必须红**。M7 与 M9 是一对(M7 拆 SQL 侧、M9 拆 Go 侧),**两个都要红** |
| **Minor** | 报告 §三 的 M6 输出块只列了 4 条 `=== RUN`,**漏了 T2.2**(评审者复跑确认 T2.2 也红,红因 `forbidden_count = 1; 想要 3`)⇒ 补一句说明 + 把汇总表补齐。**只改报告,不动代码** |

### 11.2 T2.6 的新结构

```
func TestBannedAccountIsNotPicked(t *testing.T) {
	t.Run("候选源路径", ...)  // opts.Candidates = pool.NewLoader(...)  ⇒ 咬住 SQL 侧过滤(变异 M7)
	t.Run("默认路径",   ...)  // opts.Candidates 不设 + MaxCandidates:1 ⇒ 咬住 Go 侧过滤(变异 M9)
}
```

**默认路径子场景的流程与「为什么它能咬住 Go 侧那道过滤」**:

1. `opts := pool.SchedulerOptions{MaxCandidates: 1}` —— ⚠️ **`opts.Candidates` 不设**(走默认路径),
   并且 `MaxCandidates = 1`(**这是关键**,理由见下);
2. 插 A(id 更小)、B;领 A ⇒ 打 403 封掉它(阈值 1 ⇒ 第一次就封)⇒ A `banned`、`used_count = 1`;
3. 再领 B 并**正常归还** ⇒ B `fresh`、`used_count = 1`
   —— ⚠️ 这一步让**两个号的 `used_count` 相同**,而 A 的 id 更小 ⇒ 若不过滤,A 会排在 B **前面**;
4. 再取号 ⇒ **必须成功**且拿到的必须是 **B**(不是 A)。

⚠️ **为什么必须有 `MaxCandidates = 1`**:

- 默认路径先把候选按「最少使用」排序,**再**截到 `MaxCandidates`;
- 删掉 Go 侧过滤后,被封的 A 会混进候选列表 —— 它与 B 的 `used_count` 相同、id 更小 ⇒ 排在前面
  ⇒ **把 `MaxCandidates = 1` 的预算整个吃掉**;
- `AcquireLease` 内部还有一道 `status = 'fresh'` 守卫(`sqlite.go` 的 `claimAccount`),
  所以 A 最终**领不走** —— 但 **B 也轮不到** ⇒ 池子 starve ⇒ `Acquire` 直接失败。

也就是说:Go 侧那道过滤**不是「多此一举的重复检查」**,它是**唯一**保证
「不可用的号不会吃掉取号预算」的东西 —— 这正是评审说的「承重」。

### 11.3 跑了哪些命令、输出

#### M9(新增变异)

**锚点命中次数:1**

```
锚点命中次数: 1
已改: internal/pool/lease.go
```

**红的测试(整包 `go test ./internal/pool/ -count=1 -v`)**:

```
--- FAIL: TestBannedAccountIsNotPicked (0.10s)
    --- FAIL: TestBannedAccountIsNotPicked/默认路径 (0.05s)
FAIL
FAIL	gptrgtry/internal/pool
```

**失败信息**:

```
    threshold_test.go:645: 取号: 没有可用的账号
```

**整仓 `go test ./... -count=1`(变异未还原时)**:

```
--- FAIL: TestBannedAccountIsNotPicked (0.09s)
    --- FAIL: TestBannedAccountIsNotPicked/默认路径 (0.04s)
        threshold_test.go:645: 取号: 没有可用的账号
FAIL
FAIL	gptrgtry/internal/pool	3.739s
FAIL
```

**还原校验**:

```
$ cp $TMP/pristine/lease.go internal/pool/lease.go
$ md5sum internal/pool/lease.go $TMP/pristine/lease.go
df2704bdaf5c7ae4535388ebb7dfae66 *internal/pool/lease.go
df2704bdaf5c7ae4535388ebb7dfae66 *.../pristine/lease.go
```

> ⚠️ **M9 不是「跑完全绿」** —— 它**红了**,红在 T2.6 的「默认路径」子场景上。
> ⇒ 默认路径子场景**真的咬到了** Go 侧那道过滤,没有「改规格硬凑」。
> ⚠️ 另外确认:M9 跑完**只有**「默认路径」红,「候选源路径」仍绿(反之 M7 只有「候选源路径」红)
> ⇒ 两条取号路径**各自**被自己的变异抓住,互不替代。

#### M5 / M6 / M7 / M8 复跑(测试文件已改 ⇒ 全部重跑,输出见 §三)

| 编号 | 锚点命中 | 红的测试(我这 8 条) | 还原 md5 |
|---|---|---|---|
| M5 | 1 | T2.2、T2.3、T2.5、T2.6、T2.7 | `cdbbe690aa677a5b236cc8ba9d63e6ff`(state.go) |
| M6 | 1 | T2.2、T2.3、T2.4、T2.5、T2.8 | `bd57dea36988efc592102e35d01ce668`(sqlite.go) |
| M7 | 1 | T2.6 / 候选源路径 | `bd57dea36988efc592102e35d01ce668`(sqlite.go) |
| M8 | 1 | T2.2、T2.3、T2.5、T2.6、T2.7 | `df2704bdaf5c7ae4535388ebb7dfae66`(lease.go) |
| M9 | 1 | T2.6 / 默认路径 | `df2704bdaf5c7ae4535388ebb7dfae66`(lease.go) |

还原后三个文件的 md5 与改之前完全一致:

```
cdbbe690aa677a5b236cc8ba9d63e6ff *internal/pool/state.go
df2704bdaf5c7ae4535388ebb7dfae66 *internal/pool/lease.go
bd57dea36988efc592102e35d01ce668 *internal/pool/sqlite/sqlite.go
```

#### 全仓自检(还原后)

```
$ git status --porcelain
 M internal/pool/threshold_test.go

$ git diff --stat -- internal/pool/state.go internal/pool/lease.go internal/pool/sqlite/sqlite.go internal/pool/threshold.go
(空 = 没动过)

$ go build ./... && go vet ./... && go test ./... -count=1
(全绿,21 个包 ok)

$ git show :internal/pool/threshold_test.go | gofmt -d
(空 = 干净)
```

### 11.4 提交

```
5bbddc4 test(pool): T2.6 补默认路径子场景,并加 M9 变异
Co-Authored-By: Claude Code <noreply@anthropic.com>
```

(显式路径spec:`git add internal/pool/threshold_test.go`;**没有** `git add -A`。)

### 11.5 修复轮 1 的顾虑

1. **默认路径子场景必须设 `MaxCandidates = 1` 才能咬住 Go 侧过滤** —— 这不是「凑」出来的,
   但它确实让这个场景**依赖 `MaxCandidates` 的截断语义**。
   如果将来有人改了 `pickCandidates` 的「先排序再截断」顺序(比如改成先截断再排序),
   这条测试会**误红**(被封的 A 排在 B 前面不再成立)。⇒ 已在测试注释里把这条机理写清楚,
   改动那一段的人能看懂为什么红。
2. **两条取号路径各自只被自己的变异抓住** —— 说明覆盖面是「刚好够」,不是「双保险」。
   若将来 `pickCandidates` 重构成只有一条路径,两个子场景里会有一个变成永绿 ⇒ 需要有人记得收敛。
3. **M6 落点与方案 §六 不一致**(§五)—— 仍待协调方裁定,本轮**没有**改动那条结论。
4. **M5 红因方向与方案措辞相反**(§六 第 2 条)—— 仍待协调方裁定措辞。
5. **「窗口到期」仍靠测试里手工调状态机模拟**(§六 第 3 条)—— 仓库里**还没有扫描器**(P3-10 才做),
   本轮**没有**改变这一点。
