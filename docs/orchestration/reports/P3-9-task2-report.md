# P3-9 Task 2 实施报告 —— 403 端到端(累计、封禁、不再被取号、只能人工解禁)

> 任务卡:`docs/orchestration/tasks/P3-9.md`
> brief:`.superpowers/sdd/2026-12-02-p3-9-threshold/task-2-brief.md`
> 方案:`docs/superpowers/plans/2026-12-02-p3-9-forbidden-threshold.md`
> 实施者:Task 2 的 fresh subagent
> 日期:2026-12-02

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
| T2.6 | `TestBannedAccountIsNotPicked` | 封禁后:① `ListCandidates` 的结果**不含**它;② `Acquire` 拿到的是**别的号**(B),不是被封的 A。⚠️ 调度器接了 `pool.NewLoader` 候选源 ⇒ 取号路径会走到 sqlite 的 `ListCandidates` SQL |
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
--- PASS: TestReleaseForbiddenBelowThresholdSuspects (0.10s)
=== RUN   TestReleaseForbiddenAtThresholdBans
--- PASS: TestReleaseForbiddenAtThresholdBans (0.06s)
=== RUN   TestForbiddenCountAccumulatesAcrossSuspectWindow
--- PASS: TestForbiddenCountAccumulatesAcrossSuspectWindow (0.05s)
=== RUN   TestForbiddenWithoutThresholdNeverBans
--- PASS: TestForbiddenWithoutThresholdNeverBans (0.06s)
=== RUN   TestDefaultPolicyBansOnThirdForbidden
--- PASS: TestDefaultPolicyBansOnThirdForbidden (0.07s)
=== RUN   TestBannedAccountIsNotPicked
--- PASS: TestBannedAccountIsNotPicked (0.05s)
=== RUN   TestBannedAccountRecoversOnlyManually
--- PASS: TestBannedAccountRecoversOnlyManually (0.05s)
=== RUN   TestQuotaRecoveryIndependentFromForbiddenThreshold
--- PASS: TestQuotaRecoveryIndependentFromForbiddenThreshold (0.04s)
PASS
ok  	gptrgtry/internal/pool	0.721s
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

**红的测试与失败信息**:

```
=== RUN   TestReleaseForbiddenBelowThresholdSuspects
--- PASS: TestReleaseForbiddenBelowThresholdSuspects (0.12s)
=== RUN   TestReleaseForbiddenAtThresholdBans
    threshold_test.go:361: 迁移结果 = "suspect"; 想要 banned
--- FAIL: TestReleaseForbiddenAtThresholdBans (0.07s)
=== RUN   TestForbiddenCountAccumulatesAcrossSuspectWindow
    threshold_test.go:438: 第 3 次 403 后状态 = "suspect"; 想要 banned(跨窗口累计到了阈值)
--- FAIL: TestForbiddenCountAccumulatesAcrossSuspectWindow (0.12s)
=== RUN   TestForbiddenWithoutThresholdNeverBans
--- PASS: TestForbiddenWithoutThresholdNeverBans (0.16s)
=== RUN   TestDefaultPolicyBansOnThirdForbidden
    threshold_test.go:515: 第 3 次 403 后状态 = "suspect"; 想要 banned(默认阈值 3 真的接上了)
--- FAIL: TestDefaultPolicyBansOnThirdForbidden (0.14s)
FAIL
FAIL	gptrgtry/internal/pool	0.821s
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

**红的测试与失败信息**:

```
=== RUN   TestForbiddenCountAccumulatesAcrossSuspectWindow
    threshold_test.go:407: 窗口到期后 forbidden_count = 0; 想要 1(跨窗口累计,不许清零)
--- FAIL: TestForbiddenCountAccumulatesAcrossSuspectWindow (0.06s)
=== RUN   TestForbiddenWithoutThresholdNeverBans
    threshold_test.go:472: 第 2 次 403 后 forbidden_count = 1; 想要 2(计数照涨)
--- FAIL: TestForbiddenWithoutThresholdNeverBans (0.06s)
=== RUN   TestDefaultPolicyBansOnThirdForbidden
    threshold_test.go:515: 第 3 次 403 后状态 = "suspect"; 想要 banned(默认阈值 3 真的接上了)
--- FAIL: TestDefaultPolicyBansOnThirdForbidden (0.07s)
=== RUN   TestQuotaRecoveryIndependentFromForbiddenThreshold
    threshold_test.go:659: 额度用完后 forbidden_count = 0; 想要 5(额度路径不许动 403 计数)
--- FAIL: TestQuotaRecoveryIndependentFromForbiddenThreshold (0.05s)
FAIL
FAIL	gptrgtry/internal/pool	0.469s
```

**红因与方案 §六 一致**:指定的 **T2.3** 红,红因正是「跨窗口累计失效」(计数被清成 0)。
(T2.4 / T2.5 / T2.8 也一并红 —— 它们同样依赖「状态变化不清计数」这条不变式。)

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

**红的测试与失败信息**:

```
=== RUN   TestBannedAccountIsNotPicked
    threshold_test.go:563: 候选里出现了被封的号 id=1
--- FAIL: TestBannedAccountIsNotPicked (0.10s)
=== RUN   TestBannedAccountRecoversOnlyManually
--- PASS: TestBannedAccountRecoversOnlyManually (0.09s)
FAIL
FAIL	gptrgtry/internal/pool	0.418s
```

**红因与方案 §六 一致**:指定的 **T2.6** 红,红因正是「`banned` 号被取走(L11)」——
候选列表里出现了被封的号。

> ⚠️ 补充一条实现事实(不是方案的错,是我在写测试时发现的):
> `Scheduler.pickCandidates` 的**默认路径**走的是 `Store.ListAccounts` + Go 侧过滤 `status != fresh`,
> **不走** `ListCandidates` 的 SQL ⇒ 光改 `ListCandidates` 影响不到默认路径的取号。
> 要让这条变异被端到端抓住,T2.6 必须**显式断言 `ListCandidates` 的结果**,
> 并且把调度器接到候选源(`pool.NewLoader`)上 —— 后者走的就是 `ListCandidates` SQL。
> 这也是 T2.6 断言 ①(直接查 `ListCandidates`)与断言 ②(`Acquire` 拿到别的号)分开写的原因。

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

**红的测试与失败信息**:

```
=== RUN   TestReleaseForbiddenBelowThresholdSuspects
--- PASS: TestReleaseForbiddenBelowThresholdSuspects (0.11s)
=== RUN   TestReleaseForbiddenAtThresholdBans
    threshold_test.go:361: 迁移结果 = "suspect"; 想要 banned
--- FAIL: TestReleaseForbiddenAtThresholdBans (0.07s)
=== RUN   TestForbiddenCountAccumulatesAcrossSuspectWindow
    threshold_test.go:438: 第 3 次 403 后状态 = "suspect"; 想要 banned(跨窗口累计到了阈值)
--- FAIL: TestForbiddenCountAccumulatesAcrossSuspectWindow (0.12s)
=== RUN   TestForbiddenWithoutThresholdNeverBans
--- PASS: TestForbiddenWithoutThresholdNeverBans (0.10s)
=== RUN   TestDefaultPolicyBansOnThirdForbidden
    threshold_test.go:515: 第 3 次 403 后状态 = "suspect"; 想要 banned(默认阈值 3 真的接上了)
--- FAIL: TestDefaultPolicyBansOnThirdForbidden (0.06s)
=== RUN   TestBannedAccountIsNotPicked
    threshold_test.go:553: A 的状态 = "suspect"; 想要 banned
--- FAIL: TestBannedAccountIsNotPicked (0.04s)
=== RUN   TestBannedAccountRecoversOnlyManually
    threshold_test.go:596: 库里状态 = "suspect"; 想要 banned
--- FAIL: TestBannedAccountRecoversOnlyManually (0.04s)
=== RUN   TestQuotaRecoveryIndependentFromForbiddenThreshold
--- PASS: TestQuotaRecoveryIndependentFromForbiddenThreshold (0.05s)
FAIL
FAIL	gptrgtry/internal/pool	0.855s
```

**红因与方案 §六 一致**:指定的 **T2.2、T2.5** 都红了,红因正是「调度器配的阈值传不进去 ⇒ 永远不封」。

**还原校验**:

```
$ cp $TMP/pristine/lease.go internal/pool/lease.go
$ md5sum internal/pool/lease.go $TMP/pristine/lease.go
df2704bdaf5c7ae4535388ebb7dfae66 *internal/pool/lease.go
df2704bdaf5c7ae4535388ebb7dfae66 *.../pristine/lease.go
```

### 收尾:确认没留下任何变异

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

| 编号 | 改动落在哪 | 锚点命中 | 指定应红的测试 | 实际红的测试 | 红因是否与方案一致 |
|---|---|---|---|---|---|
| M5 | `internal/pool/state.go` | 1 | T2.2、T2.5 | **T2.2、T2.5**(+T2.3) | ✅ 一致(等于阈值时没封 ⇒ 晚一次触发) |
| M6 | `internal/pool/sqlite/sqlite.go`(`SetStatus`) | 1 | T2.3 | **T2.3**(+T2.4、T2.5、T2.8) | ✅ 一致(跨窗口累计失效) |
| M7 | `internal/pool/sqlite/sqlite.go`(`ListCandidates`) | 1 | T2.6 | **T2.6** | ✅ 一致(banned 号出现在候选里) |
| M8 | `internal/pool/lease.go`(`Release` 回落) | 1 | T2.2、T2.5 | **T2.2、T2.5**(+T2.3、T2.6、T2.7) | ✅ 一致(阈值传不进去 ⇒ 永远不封) |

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

4. **T2.6 的默认取号路径与候选源路径走的 SQL 不同**(见 §四 第 3 条)。
   ⇒ 「banned 不被取走」这条保证,在**默认路径**上目前由 `lease.go` 的 Go 侧过滤兜,
   在**候选源路径**上由 `ListCandidates` 的 SQL 兜。两条都在 T2.6 里有覆盖,
   但如果将来有人改了 `lease.go` 的 Go 侧过滤、T2.6 的断言 ② 仍会绿(因为断言 ① 走的是 SQL)——
   严格说 T2.6 断言 ② 的鉴别力**依赖**于调度器确实接了候选源。已在测试注释里写明这一点。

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
| `internal/pool/threshold_test.go` | **追加** T2.1 ~ T2.8 + 端到端 fixture(包名仍 `pool_test`);T1.1 ~ T1.4 一字未改 |
| `docs/orchestration/reports/P3-9-task2-report.md` | 本文件 |
| `internal/pool/threshold.go` | **未改**(Task 1 的定稿) |
| `internal/pool/state.go` / `lease.go` / `sqlite/sqlite.go` | **未改**(变异已全部还原,md5 校验过) |
