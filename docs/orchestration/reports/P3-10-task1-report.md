# P3-10 Task 1 报告 —— 额度事实 ⇒ 下架(标记)

> 本报告对应 `docs/orchestration/tasks/P3-10.md` 的 **Task 1**
> (任务书:`.superpowers/sdd/2026-12-02-p3-10-quota-expiry-scanner/task-1-brief.md`)。
> **卡片本身未改动**(状态由协调方统一改写)。
> Task 2(存储层 `ListExpired` / 额度写入口径)与 Task 3(到期扫描器)**不在本任务范围**。

---

## 1. 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE_WITH_CONCERNS**(顾虑见 §7,只有 1 条且是**轻微**的:卡片 §六 M3 的**红因表述**与实际可观测症状有出入,详见 §6.3) |
| 改动文件 | `internal/pool/quota.go`(新增 `applyQuota`,`Refresh` / `Sweep` 两处改调它)、`internal/pool/quota_test.go`(追加 T1.1~T1.6;**改** P3-6 的 T2.14 / T2.23,见 §3.3) |
| 提交 | `b606630` feat(pool): 额度用完即下架 —— 巡检事实落成账号状态 |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿** |
| 格式 | `git show :internal/pool/quota.go \| gofmt -d` ⇒ **空**;`git show :internal/pool/quota_test.go \| gofmt -d` ⇒ **空** |
| 变异自证 | M1、M2、M3、M4 **四条全部按预期变红**,每条都用 pristine 副本 `cp` 回去 + `md5sum` 校验还原(见 §6) |
| import 边界 | `internal/pool` **没有新增任何 import**(`internal/pool` 仍不 import `internal/imgapi`) |

---

## 2. 实现了什么

### 2.1 一句话

**额度巡检(P3-6)查到 `remaining == 0` 且账号还是 `fresh` 时,在同一个事务里
「写额度 + 把号标成 `quota_exhausted`」⇒ 这个号当轮就不再被取号(不再撞 429)。**

恢复时刻(`status_until`)只有一个来源:**上游给的 `reset_at`**;
上游没给 ⇒ 由状态机兜底 `now + pool.DefaultQuotaCooldown`(6 小时)。

### 2.2 `internal/pool/quota.go` —— 新增 `applyQuota`

```go
func (c *QuotaChecker) applyQuota(ctx context.Context, acc Account, q QuotaInfo) error {
	return c.store.WithTx(ctx, func(tx Store) error {
		cur, err := tx.GetAccount(ctx, acc.ID)
		if err != nil {
			return err
		}
		if err := tx.SetQuota(ctx, acc.ID, q.Remaining, q.ResetAt); err != nil {
			return err
		}
		// ⚠️ **nil = 额度未知**,不是「用完了」⇒ 不许下架。
		if q.Remaining == nil {
			return nil
		}
		// ⚠️ **只对 fresh 的账号下架**(理由见上面的注释)。
		if cur.Status != StatusFresh {
			return nil
		}
		// ⚠️ **额度用完(remaining == 0)才下架** —— 额度还有(n > 0)就不动它。
		if *q.Remaining == 0 {
			tr, err := cur.Step(TriggerQuotaExhausted, Params{Now: c.now(), ResetAt: q.ResetAt})
			if err != nil {
				return err
			}
			return tx.SetStatus(ctx, acc.ID, tr.Next, tr.Until, tr.Reason)
		}
		return nil
	})
}
```

**逐条设计理由**(卡片 §二 L11 / L12,§3.3):

| 设计 | 为什么 |
|---|---|
| **额度写入与下架在同一个事务里** | 只写额度不写状态,中间崩了 ⇒ 库里「额度 0」但账号还是 `fresh` ⇒ 照旧被取号 ⇒ 撞 429(L12)。 |
| **事务里重读账号**(`cur`) | 事务外读到的状态可能已经过时(比如刚被别人领走)⇒ 只有「现在还是 fresh」才下架。 |
| **`q.Remaining == nil` ⇒ 直接返回** | **nil = 额度未知**(还没查过 / 上游没报限额),**不是「用完了」** ⇒ 不许下架。把它当成 0 会把好号白下架。 |
| **`cur.Status != StatusFresh` ⇒ 不动** | L11:① 状态机的 `TriggerQuotaExhausted` 是**请求结果类**信号,受 R2 约束(只有 `fresh` / `in_use` 能吃)—— 对 `cooldown` 的号调它会**报非法迁移**;② 已经在池外的号本来就不会被取号 ⇒ 早标晚标不影响「不被取」;③ 改 `status_until` 会把「冷却时间线」与「额度时间线」串成一条(规格 §4.1)。 |
| **下架走状态机**(`cur.Step(TriggerQuotaExhausted, …)`) | 迁移规则是 P3-3 拍板的(`internal/pool/state.go` **一个字没改**)。`ResetAt` 零值 ⇒ 状态机自己兜底 `now + DefaultQuotaCooldown`(6 小时);非零 ⇒ 直接用上游给的恢复时刻。 |
| **事务里只用 `tx` 绑定的那份 Store** | 用外层那份会**死等**(连接池上限 1,唯一那条连接正被本事务占着)。 |

### 2.3 `Refresh` 与 `Sweep` **两处**都改调 `applyQuota`

- `Refresh`:`c.store.SetQuota(...)` ⇒ `c.applyQuota(ctx, acc, q)`;
- `Sweep`:`c.store.SetQuota(...)` ⇒ `c.applyQuota(ctx, acc, q)`(失败仍走 `rep.failed(acc, err)` ⇒ **一个坏号不毁掉整轮**,与 P3-6 口径一致)。

⚠️ **两处都改是硬要求** —— 只改一处 ⇒ 另一条路径仍然不下架(定时巡检走的是 `Sweep`)。

### 2.4 明确**没有**做的事

- **没有改** `internal/pool/state.go`(一个字符都没有);
- **没有改** `internal/pool/store.go` / `internal/pool/sqlite/`(Task 2 的);
- **没有新建** `internal/pool/expiry.go`(Task 3 的);
- **没有动** `quota.go` 里与下架无关的部分:`skip` 规则、巡检间隔(`DefaultQuotaInterval`)、
  账号间隔(`DefaultQuotaDelay`)、`QuotaProber` 契约、`Run` 循环、`failed` 辅助函数全部原样;
- **没有做**「到期自动回池」(Task 3 的事);
- **没有碰**真实账号、真实域名、真实凭据。

---

## 3. 测了什么

### 3.1 新增 T1.1 ~ T1.6(追加到 `internal/pool/quota_test.go`,包名 `package pool_test`)

> 复用了该文件既有的夹具:`newQuotaStore` / `insertAccount` / `fakeProber` / `ptrInt` /
> `newChecker`,固定时钟 `quotaBaseTime`(2026-12-01 12:00:00 UTC)。
> **没有另造一套夹具。**

| 编号 | 测试名 | 断言 | 走的路径 |
|---|---|---|---|
| T1.1 | `TestQuotaCheckerMarksQuotaExhaustedAccount` | `remaining = 0` + `fresh` ⇒ 落库 `status = 'quota_exhausted'`、`image_remaining = 0`、`image_reset_at = reset_at` | `Sweep` |
| T1.2 | `TestQuotaCheckerQuotaExhaustedUsesUpstreamResetAt` | `status_until` **等于上游给的 `reset_at`**(整数秒比),且**不是**兜底的 6 小时 | `Refresh` |
| T1.3 | `TestQuotaCheckerDoesNotMarkNonFreshAccount` | `cooldown` 的号:状态不变、`status_until` 不变(额度事实照旧落库) | `Sweep` |
| T1.4 | `TestQuotaCheckerQuotaExhaustedWithoutResetAtUsesSixHours` | 上游没给 `reset_at` ⇒ `status_until = now + pool.DefaultQuotaCooldown`(并断言该常量 = 6h) | `Refresh` |
| T1.5 | `TestQuotaCheckerDoesNotMarkWhenRemainingUnknown` | `remaining = nil` ⇒ **不下架**,状态仍 `fresh`、`status_until` 零值、`image_remaining` 仍是 NULL | `Sweep` |
| T1.6 | `TestQuotaCheckerMarkedAccountIsNotLeased` | 标记后:`ListCandidates` **不含**它;`Scheduler.Acquire` **拿不到**它(返回 `ErrNoAvailableAccount`) | `Refresh` |

⚠️ **路径分布**:`Refresh` 与 `Sweep` **各三条** ⇒ 两条调用路径都被覆盖
(卡片 Notes:「`Refresh` 与 `Sweep` **两处**都要改」)。

⚠️ **`status_until` 一律按**整数秒**比**(sqlite 落库就是整数秒,`toDBTime` 截断方向是向过去)。

### 3.2 改动了两条 **P3-6 的既有测试**(必要的,不是顺手重构)

⚠️ **P3-6 的 T2.14 / T2.23 与 P3-10 的新口径直接冲突** —— 它们的原意是
「巡检**不改账号状态**」,而 P3-10 恰恰要求「额度事实 ⇒ 下架」。
不改 ⇒ `go test ./...` 必然红 ⇒ 本卡的验收命令过不了。
因此这两条**按新口径收敛**,护栏的**意图**(护住不该动的状态)完整保留:

| 编号 | 原来 | 现在 | 为什么必须改 |
|---|---|---|---|
| **T2.14** `TestQuotaChecker_RefreshDoesNotChangeStatus` | `cooldown` 的号额度为 0 ⇒ 状态不变 | **断言不变**(只改了注释:护栏从「不改状态」改成「不改**非 fresh** 账号的状态」) | 断言本身仍然成立(cool-down 不是 fresh)⇒ **只改注释**,行为未动。 |
| **T2.23** `TestQuotaChecker_SweepDoesNotChangeStatus` | `cooldown` + `fresh` 两个号额度为 0 ⇒ **两个都不许改** | 改名 `TestQuotaChecker_SweepDoesNotChangeNonFreshStatus`,改成断言 `cooldown` 与 **`suspect`** 两个**非 fresh** 的号状态与 `status_until` 都不变 | ⚠️ 原来那条里那个 **`fresh` 的号**,在新口径下**必须**被标成 `quota_exhausted` ⇒ 原断言必红。护栏改成「非 fresh 的号不许被额度时间线覆盖」,由 `cool` + `suspect` 两个号承担;`fresh` 的号由 T1.1 / T1.2 盯(不重复断言)。 |

**这条顾虑我也写进了 §7**,请协调方知悉:严格按 brief 的「**追加** T1.1~T1.6」字面执行
会让测试集变红;我的处理是**收敛护栏而不是删用例**。

### 3.3 测试结果

```
$ go test ./internal/pool/ -count=1 -v | grep -c '^--- PASS'
180                      # 整个 internal/pool 包 180 条全过

$ go test ./internal/pool/ -count=1
ok      gptrgtry/internal/pool      4.175s

$ go build ./... && go vet ./... && go test ./... -count=1
（全部 ok,无 FAIL）
```

---

## 4. TDD 证据

### 4.1 RED(实现**之前**跑测试)

顺序:先追加 T1.1~T1.6(并收敛 T2.14 / T2.23)⇒ **此时 `quota.go` 还是 P3-6 的原样**
⇒ `go test ./internal/pool/ -count=1`:

```
--- FAIL: TestQuotaCheckerMarksQuotaExhaustedAccount (0.02s)
    quota_test.go:725: status="fresh",想要 "quota_exhausted"(额度用完就该下架)
--- FAIL: TestQuotaCheckerQuotaExhaustedUsesUpstreamResetAt (0.02s)
    quota_test.go:759: status="fresh",想要 "quota_exhausted"
--- FAIL: TestQuotaCheckerQuotaExhaustedWithoutResetAtUsesSixHours (0.02s)
    quota_test.go:832: status="fresh",想要 "quota_exhausted"
--- FAIL: TestQuotaCheckerMarkedAccountIsNotLeased (0.02s)
    quota_test.go:897: ListCandidates 返回了 1 个候选,想要 0(额度用完的号不该再被取)
FAIL
FAIL    gptrgtry/internal/pool      3.747s
```

**红因与预期一致**:额度用完的号**没有被下架**(`status` 仍是 `fresh`)、
**仍然被取号**(`ListCandidates` 还能看到它)。
T1.3 / T1.5 在 RED 阶段就是绿的(它们断言「**不**下架」)⇒ 它们是**护栏**,
作用要靠 §6 的变异 M1 / M3 来证明「有牙」。

### 4.2 GREEN(实现之后)

```
$ go test ./internal/pool/ -count=1 -run 'T1 系列' -v
--- PASS: TestQuotaCheckerMarksQuotaExhaustedAccount (0.07s)
--- PASS: TestQuotaCheckerQuotaExhaustedUsesUpstreamResetAt (0.07s)
--- PASS: TestQuotaCheckerDoesNotMarkNonFreshAccount (0.07s)
--- PASS: TestQuotaCheckerQuotaExhaustedWithoutResetAtUsesSixHours (0.07s)
--- PASS: TestQuotaCheckerDoesNotMarkWhenRemainingUnknown (0.07s)
--- PASS: TestQuotaCheckerMarkedAccountIsNotLeased (0.07s)
PASS
ok      gptrgtry/internal/pool      0.623s
```

---

## 5. 改了哪些文件

| 文件 | 改动 |
|---|---|
| `internal/pool/quota.go` | ① 新增 `applyQuota`(§2.2);② `Refresh` 改调它;③ `Sweep` 改调它;④ `Refresh` 的文档注释补一句「额度用完 ⇒ 当轮下架」。**其余一行未动。** |
| `internal/pool/quota_test.go` | ① 追加 T1.1~T1.6(§3.1);② 收敛 T2.14(只改注释)与 T2.23(改名 + 改断言,§3.2)。 |
| `docs/orchestration/reports/P3-10-task1-report.md` | 本报告(单独一次提交)。 |

⚠️ **没有动**:`internal/pool/state.go`、`internal/pool/store.go`、`internal/pool/sqlite/**`、
`docs/orchestration/tasks/P3-10.md`(卡片由协调方改写)。
`docs/orchestration/logs/2026-12-02.md` 是协调方自己改的,**没有**被我提交。

---

## 6. 变异自证(M1~M4)

**执行方式**(账本 M234 + 卡片 §六的硬性要求):

- 脚本 `/tmp/p310_mut/run_mutations.py`(临时工具,**用完即删、不提交**);
- 每条变异先打印 **「锚点命中次数」**,**命中数 ≠ 1 就中止**(说不清改的是哪一行就不算数);
- 还原一律用 **pristine 副本 `cp` 回去 + `md5sum` 校验**,
  **全程没用过 `git checkout --`**;
- 每条变异跑完整的 `go test ./internal/pool/ -count=1 -v`,记录**红了哪几条**与**断言原文**;
- 变异前先跑一次基线,确认「未变异时无失败用例」。

```
pristine md5 = 67e0eac7f734b0c7059996b067abb82e
基线(未变异)失败用例: 无
```

### 6.1 M1 —— 把「额度用完」的判定改成恒假

- **改了什么**:`if *q.Remaining == 0 {` ⇒ `if *q.Remaining < 0 {`
  (锚点命中次数 **1**)。
- **红了哪条**:`TestQuotaCheckerMarksQuotaExhaustedAccount`(**卡片指定的 T1.1** ✅),
  以及 `TestQuotaCheckerQuotaExhaustedUsesUpstreamResetAt`、
  `TestQuotaCheckerQuotaExhaustedWithoutResetAtUsesSixHours`、
  `TestQuotaCheckerMarkedAccountIsNotLeased`(这三条都建立在「号被下架了」之上 ⇒ 一并红,合理)。
- **红因**:
  ```
  quota_test.go:759: status="fresh",想要 "quota_exhausted"
  ```
  ⇒ **额度用完的号没有下架**,仍是 `fresh` ⇒ 照旧被取号(与卡片 §六 M1 的红因**一致**)。
- **还原**:md5 校验通过(`67e0eac7f734b0c7059996b067abb82e`)。

### 6.2 M2 —— 丢掉 `Params.ResetAt`

- **改了什么**:`Params{Now: c.now(), ResetAt: q.ResetAt}` ⇒ `Params{Now: c.now()}`
  (锚点命中次数 **1**)。
- **红了哪条**:`TestQuotaCheckerQuotaExhaustedUsesUpstreamResetAt`(**卡片指定的 T1.2** ✅),
  **且只有这一条**。
- **红因**:`status_until` 变成兜底的 6 小时,而不是上游给的恢复时刻
  ⇒ 断言「`status_until` 的 Unix 秒 == `reset_at.Unix()`」不成立
  (卡片 §六 M2 的红因**一致**:L11 的时间来源被破坏)。
- **还原**:md5 校验通过。

### 6.3 M3 —— 删掉「只对 fresh 的账号下架」那道守卫

- **改了什么**:删掉
  ```go
  		if cur.Status != StatusFresh {
  			return nil
  		}
  ```
  (锚点命中次数 **1**)。
- **红了哪条**:`TestQuotaCheckerDoesNotMarkNonFreshAccount`(**卡片指定的 T1.3** ✅),
  另外 `TestQuotaChecker_RefreshDoesNotChangeStatus`(T2.14)、
  `TestQuotaChecker_SweepDoesNotChangeNonFreshStatus`(收敛后的 T2.23)、
  `TestQuotaChecker_SweepProbesQuotaExhausted`(T2.22)也一并红
  —— 这四条**全部**是「非 fresh 的号」的护栏 ⇒ 一并红,合理。
- **红因**(实测,临时探针跑出来的):
  ```
  基线(带守卫):err=<nil> Checked=1 Failed=0 Failures=[]
  变异后(无守卫):err=<nil> Checked=0 Failed=1 Failures=[{ID:1 Reason:不合法的状态迁移}]
  ```
  即:非 fresh 的号被拉进了额度下架路径 ⇒ `cur.Step(TriggerQuotaExhausted, …)`
  撞上状态机的 R2 规则(只有 `fresh` / `in_use` 能吃请求结果类信号)⇒
  **整个事务回滚** ⇒ 该账号的**额度事实也没写进去**,整轮多记一次失败。
  断言原文:
  ```
  quota_test.go:794: Checked=0,想要 1
  quota_test.go:627: Checked=0,想要 2
  ```
- ⚠️ **与卡片 §六 的表述有一处出入(唯一的顾虑,见 §7)**:
  卡片写的是「`cooldown` 里的号**被改成** `quota_exhausted` ⇒ 两条时间线被串成一条」。
  在**本实现路径**下这**字面上不可能发生** —— 因为下架是**走状态机**的,
  而 P3-3 的 R2 规则(状态机一个字不许改)会**独立地**把那次迁移拒掉。
  ⇒ **根因一致**(「非 fresh 的号被拉进额度下架路径」正是那道守卫要防的事),
  **可观测症状**是「写库失败 + 额度事实没写进去」而不是「状态被串成一条」。
  我**没有硬凑**:改实现去迎合卡片措辞(比如绕开状态机直接 `SetStatus`)
  会违反「状态机的迁移规则 P3-3 已拍板、`state.go` 一个字不许改」这条硬约束。
- **还原**:md5 校验通过。

### 6.4 M4 —— `SetStatus` 的 `until` 传成零值

- **改了什么**:`return tx.SetStatus(ctx, acc.ID, tr.Next, tr.Until, tr.Reason)`
  ⇒ `return tx.SetStatus(ctx, acc.ID, tr.Next, time.Time{}, tr.Reason)`
  (锚点命中次数 **1**)。
- **红了哪条**:`TestQuotaCheckerQuotaExhaustedUsesUpstreamResetAt`、
  `TestQuotaCheckerQuotaExhaustedWithoutResetAtUsesSixHours`
  (**卡片指定的 T1.2、T1.4** ✅,**精确一致**,没有多红也没有少红)。
- **红因**:`status_until` 落成 **NULL** ⇒ 恢复时刻丢了
  (T1.2 期望上游时刻、T1.4 期望 6 小时,都红)—— 与卡片 §六 M4 一致。
- **还原**:md5 校验通过。

### 6.5 汇总与还原校验

```
汇总:
  M1 变红=[T1.1, T1.2, T1.4, T1.6]                     符合预期=True
  M2 变红=[T1.2]                                      符合预期=True
  M3 变红=[T1.3, T2.14, T2.23, T2.22]                  符合预期=True
  M4 变红=[T1.2, T1.4]                                符合预期=True
最终 md5 = 67e0eac7f734b0c7059996b067abb82e (pristine = 67e0eac7f734b0c7059996b067abb82e) => 一致
```

⚠️ **临时辅助工具已删除**:`/tmp/p310_mut/run_mutations.py` 与 pristine 副本在报告写完后删除,
仓库里**没有**残留任何临时文件(临时探针 `internal/pool/zz_tmp_probe_test.go` 用完即删,已确认删除)。

---

## 7. 顾虑(交协调方裁定)

### 7.1 【轻微】卡片 §六 M3 的红因表述与本实现路径的**可观测症状**有出入

- 卡片说 M3 会让「`cooldown` 里的号**被改成** `quota_exhausted`」;
- 实测:因为下架**走状态机**,P3-3 的 R2 规则先一步拒掉了那次迁移
  ⇒ 号**不会**被改成 `quota_exhausted`,
  可观测症状是「该账号的额度写库**失败**(不合法的状态迁移)+ 整轮多记一次失败」。
- **T1.3 确实变红、根因一致**(都是「非 fresh 的号被拉进额度下架路径」),
  只是症状形态不同。**没有为了让症状「看起来一样」去改实现** ——
  绕开状态机会违反「`state.go` 一个字不许改」这条硬约束。
- **裁定请求**:若协调方认为 M3 必须字面命中「状态被串成一条」,
  那只能改 P3-3 的状态机(不在本卡范围),或者把 M3 挪到 Task 3 的扫描器上。

### 7.2 【已处理,知会】P3-6 的 T2.23 与新口径冲突,已**收敛**而不是删除

见 §3.2。原来的护栏意图(「额度用完不许顺手改冷却中的号」)**完整保留**,
只是护栏的适用对象从「所有号」改成「非 fresh 的号」—— 因为 fresh 的号**本来就该**被标。
T2.14 只改了注释,断言未动。

### 7.3 【知会,非本卡】§七 第 4 条的残留窗口

额度事实 ⇒ 下架**只覆盖 `fresh` 的号**(L11)。冷却中/嫌疑中的号即便额度已用完,
本卡也**不改**它的状态 ⇒ 它冷却结束后会回到 `fresh` 并被取一次(撞 429 ⇒ 请求路径再标)。
⇒ **最坏浪费一次请求,不是风暴**。这是卡片 §七 第 4 条**已经写明的取舍**,本卡照办,不是新引入的。

---

## 8. 自查发现

1. **`internal/pool` 的 import 边界没破**:本卡**没有新增任何 import**;
   `internal/pool` 依然**不 import** `internal/imgapi`(规格 §12.3)。
2. **凭据没进代码/测试/文档**:测试邮箱一律占位值(`t11@example.com` 之类),
   token 走夹具的 `test-access-token`;错误文本里只有账号 id,没有邮箱。
3. **没有 `time.Sleep`**:新测试全部用既有的固定时钟 `quotaBaseTime` 与注入的假 `Sleep`。
4. **测试全离线**:只连本地 sqlite(`t.TempDir()`),**不碰任何真实域名**。
5. **`gofmt`**:验的是**索引**(`git show :internal/pool/quota.go | gofmt -d` ⇒ 空;
   `git show :internal/pool/quota_test.go | gofmt -d` ⇒ 空),没有对全仓库跑 `gofmt -w`。
6. **注释风格**:中文注释,句号用全角 `。`,逗号/冒号/分号/括号用半角
   (与 `internal/pool` 既有文件一致,账本 M299)。
7. **提交用显式路径**:`git add internal/pool/quota.go internal/pool/quota_test.go` +
   `git commit -- <同样的两个路径>`;**没有** `git add -A` / `git add .`。
8. **自查时发现并已修正的一处**:`Sweep` 的失败分支要保持 `rep.failed(acc, err)`
   —— 改调 `applyQuota` 之后,「写库失败」这个原因从 `SetQuota` 变成了
   「写额度 + 下架」整段 ⇒ 失败语义变宽了(非法迁移也会进 `Failures`),
   这与 P3-6「一个坏号不毁掉整轮」的口径**一致**,不需要额外处理。
9. **`applyQuota` 的事务里只用了 `tx`**:没有在外层 Store 上再开事务/查库 ⇒ 不会死等。

---

## 9. 给下游的提醒

- **Task 3(到期扫描器)**:`quota_exhausted` 的号现在**真的会被标出来**了 ⇒
  扫描器的候选集(`cooldown` / `quota_exhausted` / `suspect`)**必须真的处理这一类**,
  否则被下架的号永远回不来(卡片 §七 第 1 条已经写明「巡检器与扫描器必须一起起」)。
- **Task 2(存储层)**:`ListExpired` 的判据是 `status_until`(整数秒),
  而 `applyQuota` 写进去的 `status_until` = 上游 `reset_at`(可能带小数 ⇒ 落库被截断)
  ⇒ Task 3 的 **1 秒保守余量(`ExpiryGrace`)** 在这条链路上是必需的。
- **P4-1(网关)**:额度字段的写入口径(L13)在 Task 2 落地;
  在那之前,「读-改-写」账号资料的代码**仍可能**把额度盖回旧值。

---

## 10. 执行记录

| 时间 | 动作 | 执行者 | commit | 结果 |
|---|---|---|---|---|
| 2026-12-02 | 读卡片(P3-10 §一~§八)与任务书(task-1-brief.md) | 本任务执行者 | — | 需求确认 |
| 2026-12-02 | 追加 T1.1~T1.6;收敛 T2.14 / T2.23 | 本任务执行者 | — | 测试写完 |
| 2026-12-02 | **RED**:`go test ./internal/pool/ -count=1` | 本任务执行者 | — | **FAIL**(4 条红,见 §4.1) |
| 2026-12-02 | 实施 `applyQuota` + 改 `Refresh` / `Sweep` | 本任务执行者 | — | — |
| 2026-12-02 | **GREEN**:`go test ./internal/pool/ -count=1` | 本任务执行者 | — | **PASS**(180 条全过) |
| 2026-12-02 | 变异 M1~M4 + 还原校验 | 本任务执行者 | — | **4/4 按预期变红**,md5 一致 |
| 2026-12-02 | 全仓自检 + 提交 | 本任务执行者 | `b606630` | `build`/`vet`/`test` 全绿 |
| 2026-12-02 | 写本报告并提交 | 本任务执行者 | (本提交) | 账本落账 |
