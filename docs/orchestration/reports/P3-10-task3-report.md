# P3-10 Task 3 实施报告 —— 到期扫描器(自动回池)

- 分支:`worktree-feature+p2-imgapi-fingerprint-templates`
- 卡:`docs/orchestration/tasks/P3-10.md` 的 Task 3
- 需求书:`.superpowers/sdd/2026-12-02-p3-10-quota-expiry-scanner/task-3-brief.md`(§3.4 参考实现照抄)
- 状态:**DONE_WITH_CONCERNS**(顾虑见第五节)

---

## 一、改了什么

### 新增文件

| 文件 | 行数 | 内容 |
|---|---|---|
| `internal/pool/expiry.go` | 197 | 到期扫描器本体(照抄 brief §3.4) |
| `internal/pool/expiry_test.go` | 542 | T3.1~T3.11(包名 `package pool_test`) |

### 导出的新符号(与 brief 的「Produces」逐条对齐)

`pool.ExpiryScanner` / `pool.NewExpiryScanner` / `pool.ExpiryScannerOptions` /
`pool.ExpirySweepReport` / `pool.ExpiryFailure` / `pool.ExpiryGrace` /
`pool.DefaultExpiryInterval` / `pool.DefaultExpiryBatch`

### ⚠️ **没有改任何既有文件**

- `internal/pool/state.go`:**一个字都没改**(硬约束)。
- Task 1 的 `internal/pool/quota.go`、Task 2 的 `internal/pool/store.go` /
  `internal/pool/sqlite/sqlite.go` / `schema_index.sql`:**都没改**。
  唯一的例外是 M12 变异期间临时改过 `internal/pool/sqlite/sqlite.go`,
  改完立刻用 pristine 副本还原并用 `md5sum` 校验(证据见第三节),
  **没有留在提交里**(`git show --stat` 的文件清单里没有它)。

### 关键决策

1. **1 秒保守余量加在候选筛选上,不加在状态机上**(L5 / 账本 M218)。
   `cutoff := now.Add(-ExpiryGrace)`,而 `recover` 里 `acc.Step(TriggerTimeElapsed,
   Params{Now: now})` 拿的是**真实 now**。
   理由:sqlite 的 `toDBTime` 把时刻**向过去**截断到秒 ⇒ 落库的 `status_until`
   比真实重置时刻**早**至多 1 秒 ⇒ 不留余量就会**早放**(那个窗口会撞 429)。
   **宁可晚放一秒,不可早放一秒。**
2. **「读-判-写」整个在一个事务里**,事务里**只准用事务绑定的那份 Store**
   (`tx`),绝不用外层那份 —— sqlite 连接池上限是 1,
   在打开的事务里查外层 store 会**死等**。
   事务里**重读**账号再判:候选列表是事务外读的,可能已经过时
   (别的节点可能刚把它改成别的状态)。
3. **失败隔离**:一个账号失败 ⇒ 记 `Failed` + `Failures`,**`continue` 下一个**,
   不中断整轮(账本 L8)。
4. **候选集只含 `pool.ExpiringStatuses`**(`cooldown` / `quota_exhausted` / `suspect`)
   —— 由 Task 2 的 `ListExpired` 保证,本卡**不复制**一份状态字面量。
   ⚠️ `in_use` 不在其中(它的 `status_until` 是租约到期时间)。
5. **`forbidden_count` 不清零**:到期回池走 `SetStatus`,而 `SetStatus` 不碰计数
   ⇒ 403 次数跨到期保留(账本 M312)。T3.4 把它钉住。
6. **`tr.Until` 是零值** ⇒ `status_until` 落成 NULL ⇒ 号不再带到期时间。
   (T3.3 钉住。)
7. **`Run` 自己不起 goroutine**,也不等第一个 tick 就先扫一轮;
   扫描错误**不让循环停下**(下一轮再试)。
8. **`ExpiryFailure.Reason` 不做脱敏**(照抄 brief):脱敏是存储层实现方的责任;
   `ExpiryFailure` 里只有**账号 id**,没有邮箱。

---

## 二、测试(T3.1~T3.11)

⚠️ 包名 `package pool_test`(要 import `internal/pool/sqlite` 做真库夹具,
同包会成 import cycle)。
⚠️ 全程**不用 `time.Sleep`** —— 时钟一律注入。
⚠️ 邮箱一律占位值(`t31@example.com` 之类)。
⚠️ 夹具复用 `quota_test.go` 里的 `insertAccount`(同包)与 `fakeProber` /
`ptrInt` / `newChecker`(端到端那条用)。

| 编号 | 测试名 | 断言了什么 |
|---|---|---|
| **T3.1** | `TestExpiryScannerRecoversQuotaExhaustedAccount` | `quota_exhausted` 且到期 ⇒ 报告 `Candidates=1` / `Recovered=1` / `Failed=0`,库里 `status` 变成 `fresh`。 |
| **T3.2** | `TestExpiryScannerRecoversCooldownAndSuspect` | **三条时间线一台机器**:`cooldown` / `suspect` / `quota_exhausted` 三个号都到期 ⇒ `Candidates=3`、`Recovered=3`,三个都回 `fresh`。 |
| **T3.3** | `TestExpiryScannerClearsStatusUntil` | 恢复后 `status_until` 是**零值(NULL)** —— 不是「带到期时间的 fresh」。 |
| **T3.4** | `TestExpiryScannerKeepsForbiddenCount` | 账本 M312 那条:`forbidden_count` **预置 5** 的 `suspect` 号到期恢复成 `fresh` 后,`forbidden_count` **仍是 5**(不许被清零)。 |
| **T3.5** | `TestExpiryScannerDoesNotReleaseBeforeResetInstant` | 账本 M218 那条:上游恢复时刻 = 基准 + **100.7 秒**(落库截断成 100)⇒ `now = 基准+100.5s` 时 **`Recovered=0` 且状态仍是 `quota_exhausted`**;`now = 基准+101.0s` 时才 `Recovered=1` 且回 `fresh`。 |
| **T3.6** | `TestExpiryScannerRecoversAtMostLimitPerRound` | `Limit = 1` ⇒ 一轮 `Candidates=1` / `Recovered=1`;到期更早的那个先回池,另一个**留到下一轮**(第二轮再 `Recovered=1`)。 |
| **T3.7** | `TestExpiryScannerIsolatesFailures` | 用内嵌 `pool.Store` 的假存储(`failingStore`)让某个 id 的 `GetAccount` 失败 ⇒ `Sweep` **不返回错误**、`Failed=1`、`Failures[0].ID` 是那个 id、**其它两个号照常恢复**(`Recovered=2`)、失败那个号状态不变(事务回滚)。 |
| **T3.8** | `TestExpiryScannerRunSweepsImmediatelyAndStopsOnContext` | `Run` **立刻**扫第一轮(`report` 回调被调用,第一轮 `Recovered=1`)⇒ ctx 取消后 `Run` 返回 `context.Canceled`。 |
| **T3.9** | `TestExpiryScannerEndToEndQuotaLifecycle` | **全链闭环**:巡检(`QuotaChecker.Refresh`)查到 `remaining = 0` ⇒ 落成 `quota_exhausted` + `status_until = reset_at` ⇒ `Scheduler.Acquire` 拿到 `ErrNoAvailableAccount`(取不到)⇒ 时钟推进到 `reset_at + 2s` ⇒ 扫描器 `Recovered=1` ⇒ `Acquire` **又能取到**且拿到的是同一个 id。 |
| **T3.10** | `TestExpiryScannerIgnoresImageResetAt` | 钉住 L3:`status_until` 在**未来**(+1h)、`image_reset_at` 已过期(-1h)⇒ `Candidates=0` / `Recovered=0`,状态**不变**(额度事实不参与到期判断)。 |
| **T3.11** | `TestExpiryScannerIsIdempotent` | 同一批号扫两轮 ⇒ 第一轮 `Recovered=1`,第二轮 **`Recovered=0` / `Candidates=0`**(已是 `fresh` ⇒ 不在候选集)⇒ 不会重复恢复。 |

### 红 → 绿的过程(Step 2 的证据)

先写测试、**把 `expiry.go` 移出工作区**再跑:

```
$ mv internal/pool/expiry.go .tmp_red/expiry.go && go test ./internal/pool/ -count=1
# gptrgtry/internal/pool_test [gptrgtry/internal/pool.test]
internal\pool\expiry_test.go:41:71: undefined: pool.ExpiryScanner
internal\pool\expiry_test.go:42:14: undefined: pool.NewExpiryScanner
internal\pool\expiry_test.go:42:40: undefined: pool.ExpiryScannerOptions
internal\pool\expiry_test.go:398:20: undefined: pool.ExpirySweepReport
internal\pool\expiry_test.go:399:14: undefined: pool.NewExpiryScanner
internal\pool\expiry_test.go:399:40: undefined: pool.ExpiryScannerOptions
internal\pool\expiry_test.go:402:28: undefined: pool.ExpirySweepReport
FAIL	gptrgtry/internal/pool [build failed]
```

(移走的文件随后立刻放回。)

实施后:

```
$ go test ./internal/pool/ -count=1 -run 'TestExpiry' -v
--- PASS: TestExpiryScannerRecoversQuotaExhaustedAccount (0.03s)
--- PASS: TestExpiryScannerRecoversCooldownAndSuspect (0.03s)
--- PASS: TestExpiryScannerClearsStatusUntil (0.03s)
--- PASS: TestExpiryScannerKeepsForbiddenCount (0.02s)
--- PASS: TestExpiryScannerDoesNotReleaseBeforeResetInstant (0.02s)
--- PASS: TestExpiryScannerRecoversAtMostLimitPerRound (0.02s)
--- PASS: TestExpiryScannerIsolatesFailures (0.02s)
--- PASS: TestExpiryScannerRunSweepsImmediatelyAndStopsOnContext (0.03s)
--- PASS: TestExpiryScannerEndToEndQuotaLifecycle (0.03s)
--- PASS: TestExpiryScannerIgnoresImageResetAt (0.03s)
--- PASS: TestExpiryScannerIsIdempotent (0.02s)
PASS
ok  	gptrgtry/internal/pool	0.516s
```

---

## 三、变异自证(M10~M14)

⚠️ 脚本放在**仓库外**(`%TEMP%/gptrgtry_mut/mutate.py`),pristine 副本也在仓库外;
每条变异:还原 pristine → 改 → 跑目标测试 → **还原 pristine → md5 校验**。
⚠️ 锚点命中次数 ≠ 1 ⇒ 立即中止(账本 M234)。

### pristine 副本与 md5 基准

```
=== pristine md5 ===
expiry.go  60b2964d56b53dbd196039e8dedae200
sqlite.go  6836126f91e3085b70acfb7560e4d822
```

### M10 —— 去掉 1 秒保守余量(改 `internal/pool/expiry.go`)

- 锚点:`cutoff := now.Add(-ExpiryGrace)` → `cutoff := now`
- **锚点命中次数 = 1**
- 目标测试:`TestExpiryScannerDoesNotReleaseBeforeResetInstant`(T3.5)
- **红因原文**:
  ```
  === RUN   TestExpiryScannerDoesNotReleaseBeforeResetInstant
      expiry_test.go:213: Recovered=1,想要 0(真实重置时刻还没到,早放会撞 429)
  --- FAIL: TestExpiryScannerDoesNotReleaseBeforeResetInstant (0.07s)
  FAIL	gptrgtry/internal/pool	0.262s
  ```
- 还原证据:`expiry.go` md5 = `60b2964d56b53dbd196039e8dedae200`(与 pristine 一致)。

### M11 —— 恢复时保留旧的 `status_until`(改 `internal/pool/expiry.go`)

- 锚点:`tx.SetStatus(ctx, id, tr.Next, tr.Until, tr.Reason)`
  → `tx.SetStatus(ctx, id, tr.Next, acc.StatusUntil, tr.Reason)`
- **锚点命中次数 = 1**
- 目标测试:`TestExpiryScannerClearsStatusUntil`(T3.3)
- **红因原文**:
  ```
  === RUN   TestExpiryScannerClearsStatusUntil
      expiry_test.go:152: status_until=2026-12-02 11:59:00 +0000 UTC,想要零值(NULL)(恢复后不该再带到期时间)
  --- FAIL: TestExpiryScannerClearsStatusUntil (0.02s)
  FAIL	gptrgtry/internal/pool	0.222s
  ```
- 还原证据:`expiry.go` md5 = `60b2964d56b53dbd196039e8dedae200`(与 pristine 一致)。

### M12 —— `sqlite.SetStatus` 顺带清零 `forbidden_count`(临时改 `internal/pool/sqlite/sqlite.go`)

- 锚点:`status = ?, status_until = ?, last_error = ?, updated_at = ?,`
  → `status = ?, status_until = ?, last_error = ?, updated_at = ?, forbidden_count = 0,`
- **锚点命中次数 = 1**
- 目标测试:`TestExpiryScannerKeepsForbiddenCount`(T3.4)
- **红因原文**:
  ```
  === RUN   TestExpiryScannerKeepsForbiddenCount
      expiry_test.go:185: forbidden_count=0,想要 5(403 次数要跨到期保留)
  --- FAIL: TestExpiryScannerKeepsForbiddenCount (0.07s)
  FAIL	gptrgtry/internal/pool	0.290s
  ```
- 还原证据:`sqlite.go` md5 = `6836126f91e3085b70acfb7560e4d822`(与 pristine 一致),
  且**该文件不在本次提交的变更清单里**。

### M13 —— 一个账号失败就中断整轮(改 `internal/pool/expiry.go`)

- 锚点:`\t\t\tcontinue\n` → `\t\t\treturn rep, err\n`
- **锚点命中次数 = 1**
- 目标测试:`TestExpiryScannerIsolatesFailures`(T3.7)
- **红因原文**:
  ```
  === RUN   TestExpiryScannerIsolatesFailures
      expiry_test.go:348: Sweep 不该因为一个账号失败就中断整轮: 读账号失败(注入)
      expiry_test.go:361: Recovered=1,想要 2(失败不许毁掉整轮)
  --- FAIL: TestExpiryScannerIsolatesFailures (0.09s)
  FAIL	gptrgtry/internal/pool	0.321s
  ```
- 还原证据:`expiry.go` md5 = `60b2964d56b53dbd196039e8dedae200`(与 pristine 一致)。

### M14 —— 传给 `ListExpired` 的 limit 传 0(不限)(改 `internal/pool/expiry.go`)

- 锚点:`s.store.ListExpired(ctx, cutoff, s.limit)` → `s.store.ListExpired(ctx, cutoff, 0)`
- **锚点命中次数 = 1**
- 目标测试:`TestExpiryScannerRecoversAtMostLimitPerRound`(T3.6)
- **红因原文**:
  ```
  === RUN   TestExpiryScannerRecoversAtMostLimitPerRound
      expiry_test.go:264: Candidates=2,想要 1(一轮最多只看 1 个)
      expiry_test.go:267: Recovered=2,想要 1(一轮最多恢复 1 个)
  --- FAIL: TestExpiryScannerRecoversAtMostLimitPerRound (0.13s)
  FAIL	gptrgtry/internal/pool	0.361s
  ```
- 还原证据:`expiry.go` md5 = `60b2964d56b53dbd196039e8dedae200`(与 pristine 一致)。

### 总结

```
=== 总结 ===
失败项: 无
```

⇒ **M10~M14 五条全部变红,红因与 brief §六 表里写的一致;全部还原,md5 与 pristine 一致。**

### 工作区复核(变异跑完之后)

```
$ git status --porcelain
A  internal/pool/expiry.go
A  internal/pool/expiry_test.go
```

⇒ **没有残留任何变异**(M12 动过的 `sqlite.go` 已回到原样,`git diff` 为空)。

---

## 四、`go build` / `go vet` / `go test` 的真实输出摘要

```
$ go build ./...
(无输出,退出码 0)

$ go vet ./...
(无输出,退出码 0)

$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.588s
ok  	gptrgtry/internal/auth	0.274s
ok  	gptrgtry/internal/browserfp	0.643s
ok  	gptrgtry/internal/fingerprint	0.651s
ok  	gptrgtry/internal/httpclient	0.933s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.474s
ok  	gptrgtry/internal/mailbox	1.821s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.613s
ok  	gptrgtry/internal/pool	4.378s
ok  	gptrgtry/internal/pool/errmap	0.887s
ok  	gptrgtry/internal/pool/imgquota	0.236s
ok  	gptrgtry/internal/pool/sqlite	3.277s
ok  	gptrgtry/internal/prooftoken	0.691s
ok  	gptrgtry/internal/proxy	0.204s
ok  	gptrgtry/internal/register	0.275s
ok  	gptrgtry/internal/sentinel	0.304s
ok  	gptrgtry/internal/so	0.527s
ok  	gptrgtry/internal/totp	0.509s
ok  	gptrgtry/internal/turnstile	0.748s
ok  	gptrgtry/internal/util	0.630s
```

### 索引里的格式检查(CRLF 陷阱)

```
$ git show :internal/pool/expiry.go | gofmt -d
(空)
$ git show :internal/pool/expiry_test.go | gofmt -d
(空)
```

⇒ 索引(LF)里格式干净;工作区文件是 LF 落盘,git 已按 `core.autocrlf=true`
提示「下次 checkout 会转成 CRLF」—— **不影响索引内容**。

### 其它硬约束自查

- `internal/pool` **没有** import `internal/imgapi`(规格 §12.3):`expiry.go` 只 import
  `context` / `errors` / `time`。
- 测试**全部离线**:只连本地 SQLite 文件,没有任何网络访问,更没有真实域名。
- 测试里**没有真实邮箱 / token / TOTP / 代理口令**:邮箱一律 `t3x@example.com`
  形状的占位值;token 由夹具填 `test-access-token`。
- 错误文本里**没有凭据**:`ExpiryFailure` 只有账号 id。
- **没有 `time.Sleep`**。
- 中文注释的**句号用全角 `。`**,逗号/冒号/分号/括号用半角(仓库既有风格)。

---

## 五、顾虑(有话直说)

1. ⚠️ **T3.5 的「100.7 秒」是**整数秒粒度**下的精确边界**,不是任意小数都能覆盖。
   我的推导:`toDBTime` 是 `t.Truncate(time.Second)`(向过去截断),
   `ListExpired` 的比较是 `status_until <= cutoff.Unix()`(整数秒),
   `cutoff = now - 1s`。
   - 落库值 `S = floor(true)`;
   - 候选条件 `S <= floor(now - 1) = floor(now) - 1` ⇒ `S < floor(now)` ⇒
     `true <= S + 1 <= floor(now) <= now` ⇒ **放行时刻一定不早于真实重置时刻**。
   ⇒ 结论对**任意**小数成立(不是只对 100.7 成立),但我的**测试**只钉了 100.7 这一个点。
   ⇒ **缺口**:没测「`true` 恰好落在整秒上(如 100.0)」这条边界 ——
   那时 `S = true = 100`,放行条件 `100 <= floor(now)-1` ⇒ `now >= 101` ⇒
   晚整整 1 秒(安全,但更保守)。这条**没有测试钉住**。
   ⇒ 建议整枝评审补一条:`true` 是整秒的边界用例。
2. ⚠️ **`ExpiryGrace` 是常量,不是可配项**。brief §3.4 就是这么定的(照抄),
   但如果将来发现落库时间精度变了(比如 Postgres 存微秒),这个 1 秒余量就
   **不再需要**(甚至多余 1 秒)。⇒ 扫描器没有暴露「余量」旋钮,
   改它要改常量。**本卡不改**(brief 说照抄),留给整枝评审 triage。
3. ⚠️ **`ExpiryScanner` 没有任何「启动/停止」的护栏**:`Run` 在 `ctx` 已取消时
   仍会进 `Sweep` 一次再返回 `ctx.Err()`(因为 `Sweep` 在 `ctx.Err()` 检查之前)。
   ⚠️ **准确说法**(评审订正):`Sweep` 里的 `ListExpired` 会**立刻**返回 ctx 错误
   ⇒ **并不是真的扫完一轮**;真实差异只是 `report` 回调被**多调一次**
   (拿到一个 ctx 错误)。
   ⇒ 这不是 bug(`Run` 的语义是「至少进一次 `Sweep`」),但**调用方**若指望
   「ctx 一取消就立刻停手」,会有一次回调的滞后。**我没写测试钉这个行为**
   (brief 没要求)。P4-1 起这个循环时值得知道。
4. ⚠️ **`pool.ExpiringStatuses` 是导出的可变切片**(账本 M329 已记)。
   本卡的扫描器**依赖它**(经由 `ListExpired`)⇒ 别人往那个切片里塞 `in_use`,
   扫描器就会开始误恢复正在干活的号。
   ⇒ **本卡不改**(brief §七 第 8 条明确留给整枝评审),但**本卡是它的第二个消费者**
   ⇒ 风险面比 Task 2 时大了一点点。**已在报告里标出来**。
5. ⚠️ **`status_until` 与 `image_reset_at` 会随轮次分叉**(账本 M325 已记):
   号被标成 `quota_exhausted` 之后,后续每轮巡检仍会覆写 `image_reset_at`,
   而 `status_until` 保持**首次标记**时的取值。
   ⇒ 本卡的扫描器**只按 `status_until` 放号**(L3)⇒ 可能**早于**上游实际恢复。
   ⇒ 这是 L3 + L11 的直接推论,**本卡不改**(要改就得让下架时刷新 `status_until`)。
   ⇒ 但**本卡让这个风险第一次真的生效了**(以前没人放号)⇒ 建议整枝评审
   把这条的优先级往上提。
6. ⚠️ **T3.7 的假存储层用的是「读失败」而不是「写失败」**。
   brief 的措辞是「一个账号写库失败(用内嵌 `pool.Store` 的 fake 让某个 id 的读失败)」——
   括号里给的就是**读失败**的做法,我照做了。
   ⇒ **「`SetStatus` 写失败」这条路径没有单独钉住**。
   我推断它也会被隔离(同一个 `recover` 函数的同一个错误分支),
   但**没有测试证据**。⇒ 属覆盖度小缺口,整枝评审可补。
7. ⚠️ **`expiry_test.go` 复用了 `quota_test.go` 的 `insertAccount` / `fakeProber` /
   `newChecker` / `ptrInt`**(同一个 `package pool_test`)。
   ⇒ 好处是不重复;风险是**那两个文件耦合了** ——
   将来谁改了 `insertAccount` 的签名,本文件也会一起编译失败。
   (不会静默出错,但会一起红。)⇒ 我认为可接受,记一笔。
8. ⚠️ **本次提交没有改 `docs/orchestration/tasks/P3-10.md`**(状态/stage/agent 字段
   由协调方统一改写)—— 按要求执行。
9. ⚠️ **提交里带了本报告文件**(`docs/orchestration/reports/P3-10-task3-report.md`)。
   依据是仓库既有惯例:Task 2 的实现提交 `2b65559` 就是**实现 + 报告**同一个提交。
   提交仍用**显式路径** `git add`,**没有** `git add -A` / `git add .`。
