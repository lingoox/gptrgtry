# P4-9 · Task 1 报告 —— `cmd/gateway/worker.go`（三个后台 worker 的装配与生命周期）

- **状态**：完成（DONE_WITH_CONCERNS —— 顾虑见 §六，只有一条**需要 Task 2 配合改一处**）
- **分支 / worktree**：`feature+p2-imgapi-fingerprint-templates`（worktree `worktree-feature+p2-imgapi-fingerprint-templates`）
- **commit**：`281eda8ee6a870bd86f137e018b29cfe7be87609`
- **一句话测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿（26 个包；`cmd/gateway` 新增 11 条用例 T49.1~T49.11 全过）；九条变异（P49-M1~M9）**锚点命中数全部 = 1**、变异后 **build rc=0 + vet rc=0**（无编译失败、无 panic）、`go test ./cmd/gateway/` **rc=1** 且**红在指定用例上**、还原后全绿。

---

## 一、交付了什么

| 文件 | 动作 | 说明 |
|---|---|---|
| `cmd/gateway/worker.go` | **新建** | **逐字照抄**卡片 §3.1 的参考实现；**只多加了一个 const 块**（见 §五·1「常量归属」） |
| `cmd/gateway/worker_test.go` | **新建** | T49.1~T49.11 十一条用例 + 测试替身与夹具 |

**没碰**：`cmd/gateway/main.go`、`cmd/gateway/main_test.go`、`internal/**`、`go.mod` / `go.sum`、`docs/**`（本报告除外）、卡片 `docs/orchestration/tasks/P4-9.md`。
⇒ **Task 1 单独交付时编译得过**（`worker.go` 自足，不依赖 `main.go` 的任何改动）。

`git show --stat HEAD`：

```
 cmd/gateway/worker.go      | 326 ++++++++++++++++++++++
 cmd/gateway/worker_test.go | 663 +++++++++++++++++++++++++++++++++++++++++++++
 2 files changed, 989 insertions(+)
```

### 产出的符号（Task 2 直接用）

`workerParams` / `workerDeps` / `defaultWorkerDeps` / `workerDepsFactory` / `startWorkers` / `runWorker` / `workerGroup`（含 `Stop`）/ `failureKind` / `refreshReport` / `quotaReport` / `expiryReport` —— **全部在 `package main` 里**。

### 装配语义（逐条对着卡片的决策核过）

| 决策 | 本实现的落点 |
|---|---|
| L1 只装配不改库 | `internal/pool/**` 一个字没动 |
| L2 不用库的 `Run(ctx)` | `runWorker` 自己写循环：**停止看 `ctx.Done()`，操作跑在 `context.WithoutCancel(ctx)` 上** |
| L3 每轮自己的 ctx | `context.WithTimeout(context.WithoutCancel(ctx), timeout)`（超时 + 不受停机取消影响） |
| L4 缺依赖 ⇒ fail-fast | `startWorkers` 对 `store` / `refresher` / `prober` 各判一次 `nil` ⇒ 返回错误 + `nil` group |
| L5 先 cancel 再等、有上界 | `workerGroup.Stop()`：`cancel()` → `wg.Wait()`（带 `drain` 上界，超时打一行日志） |
| L6 参数归 `cmd/gateway` 那张开关表 | `workerParams` 只是**数据**，开关登记是 Task 2 的活 |
| L7 日志只记计数与失败分类 | `refreshReport` / `quotaReport` / `expiryReport` **只打计数**；出错时只打 `failureKind(err)` 的**短名** |
| L8 零值兜住 | `workerParams.normalize()`：间隔/批量/超时/收尾时间全部换成库默认值（`time.NewTicker(0)` 会 panic） |

---

## 二、T49.1~T49.11 —— 每条用什么断言钉住

> 全部**离线**：只碰 `t.TempDir()` 里的**真 SQLite 账号库**（`internal/pool/sqlite`）与两个**注入的假实现**（`pool.TokenRefresher` / `pool.QuotaProber`），**一个网络请求都没有**。
> 全部**用带超时的等待**（L12）：统一的 `waitFor(t, 超时, 说明, 条件)` 轮询助手，超时 ⇒ **断言失败**（`t.Fatalf`），**不会挂死**测试进程；**没有裸 `time.Sleep`**（只有轮询助手内部 10ms 的步进）。

| 编号 | 用例函数 | 断言（钉住它的**那一条**） | 用的真库落库效果 |
|---|---|---|---|
| **T49.1** | `TestWorkerRefreshesNeedRefreshAccount` | 一个 `need_refresh` 账号 + 假续期器 ⇒ 跑一轮后 **状态 == `fresh`** 且 **库里 access/refresh token 是新的那一份**（`new-access-token` / `new-refresh-token`）；另外断言续期器**只被调 1 次** | `SetTokens` + `SetStatus` 落库 |
| **T49.2** | `TestWorkerWritesQuota` | 一个 `fresh` 账号 + 假探针返回 `remaining=3` ⇒ **`image_remaining == 3`** 且 **`quota_checked_at` 非零** | `SetQuota` 落库 |
| **T49.3** | `TestWorkerTakesAccountOfflineWhenQuotaExhausted` | 假探针返回 `remaining=0` ⇒ **状态 == `quota_exhausted`** 且 **`status_until` 非零** | `SetQuota` + `SetStatus`（同一事务） |
| **T49.4** | `TestWorkerRecoversExpiredAccount` | 一个 `quota_exhausted` 且 `status_until` **已过期 10 分钟**的账号 ⇒ 跑一轮后 **状态 == `fresh`** | `SetStatus` 回池 |
| **T49.5** | `TestWorkerLoopStopsAfterCancel` | cancel 之后：循环**在 2 秒内返回**（`select` + `time.After(2s)` ⇒ 红成「没在 2 秒内停」）**且** 之后 300ms 内**计数不再涨** | 无（直接调 `runWorker` + 计数假 sweep） |
| **T49.6** | `TestWorkerInFlightRoundIsNotCancelled` | 假 sweep 在被停机之后记录**它自己那个 ctx 的 `Err()`** ⇒ 断言 **== nil**（⇒ 操作 ctx 与停止信号分开） | 无 |
| **T49.7** | `TestStartWorkersFailsFastOnMissingDeps` | `store` / `refresher` / `prober` **分别置 nil**（三个子用例）⇒ `startWorkers` **返回错误**（`err != nil`）**且返回 `nil` group** | 无 |
| **T49.8** | `TestStartWorkersToleratesZeroParams` | `workerParams{}`（**全 0**）⇒ `startWorkers` **不 panic**、不返回错误、返回非 nil group，随后 `Stop()` 正常收尾 | 无（空库） |
| **T49.9** | `TestWorkerLogsCarryNoUpstreamText` | **直接调** `refreshReport(logger)` / `quotaReport(logger)` / `expiryReport(logger)`，日志写进 **`bytes.Buffer`**：① 喂带秘密串的 error（`upstream secret: secret-token-abc`）⇒ 日志里**逐字节查不到** `secret-token-abc`，**查得到**分类短名 `transient`；② 喂 `Failures` / `Deaths` 里带秘密串的报告 ⇒ 日志里**同样查不到** | 无 |
| **T49.10** | `TestWorkerLoopRunsOnInterval` | 假 sweep 记时刻 ⇒ 跑到**第 3 次**时 **第 1 次到第 3 次经过的时间 >= 2 × interval**（`ticker` 不会提前 ⇒ 确定的下界；留 1ms 容差） | 无 |
| **T49.11** | `TestWorkerRespectsRefreshBatchLimit` | 三个 `need_refresh` 号 + `RefreshBatch=2` ⇒ **第一轮续期巡检报告的「候选」数 == 2**（钉「批量上限真的传给了库」）**且** 状态是 **2 个 `fresh` + 1 个 `need_refresh`** | `ListByStatus` 的 limit 落库效果 |

### 两条断言的取舍（值得下一轮知道）

1. **T49.11 为什么有两条断言**：
   「一轮之后第三个还是 `need_refresh`」这条**状态断言**只有在「只跑一轮」时才是确定的 —— 而「间隔被写死成毫秒级」那种变异会让循环跑很多轮 ⇒ 状态断言会跟着漂。
   ⇒ 所以额外加了**第一条断言**：从 worker 记下来的**第一轮**巡检报告里抠出「候选」数（`firstRefreshCandidates` 助手，只看第一条日志）⇒ 它与「后面跑了几轮」无关，只与「这一轮的批量上限」有关。
   另外，**第三个号的续期一律失败**（假续期器对它返回错误 ⇒ 系统级失败**不改状态**）⇒ 哪怕循环跑了很多轮，第三个号也永远停在 `need_refresh` ⇒ 状态断言对「循环跑得快」不敏感。
2. **T49.6 / T49.10 刻意不断言「循环退出」**：那是 T49.5 的活。
   混在一起会让「循环不响应停机」（P49-M4）把**三条**用例一起点红 ⇒ 现在 P49-M4 只红 T49.5 一条。

### 其它实现细节

- **三个 worker 的周期在测试里给一小时** ⇒ 只跑第一轮 ⇒ 断言是「一轮之后」的事实，不会因为多跑几轮而漂；
- **额度探测之间的间隔在测试里给 1 毫秒**（库里默认 1 秒）—— 因为「在飞的那一轮不被停机取消」意味着这个等待**不响应停机** ⇒ 用例会被拖成秒级；
- 夹具账号的**邮箱各不相同**（`ops1/2/3@example.invalid`，`example.invalid` 是保留域）、**设备 id 各不相同**（库里 `email` 与 `device_id` 都是 UNIQUE）；
- 凭据一律占位：`placeholder-access-token` / `placeholder-refresh-token` / `new-access-token` / `new-refresh-token`；**没有任何真实邮箱 / 口令 / token**（已用 grep 自查过常见形态）。

---

## 三、九条变异的实测结果

**做法**：仓库外副本 `D:\tmp\p49-task1`（**不含 `.git`**，从工作区整树拷过去）⇒ 逐条改坏 `cmd/gateway/worker.go` ⇒ 跑 `go build ./...` / `go vet ./...` / `go test ./cmd/gateway/ -count=1` ⇒ **重新拷一份还原**（**没有用 `git checkout --`**）⇒ 还原后重跑确认全绿。**工作区全程没有放改坏的代码。**

**前置**：基线（未改坏）`go test ./cmd/gateway/ -count=1` **rc=0**；九条全部结束后再还原，**rc=0**。

| 编号 | 变异 | 锚点 | **锚点命中数** | **build rc** | **vet rc** | **test rc** | **红在哪个用例** | 期望 | 结论 |
|---|---|---|---|---|---|---|---|---|---|
| **P49-M1** | 续期 worker 不干活 | `refresh.Sweep,` | **1** | **0** | **0** | **1** | `TestWorkerRefreshesNeedRefreshAccount`（**+ `TestWorkerRespectsRefreshBatchLimit`**） | T49.1 | ✅ |
| **P49-M2** | 额度 worker 不干活 | `quota.Sweep,` | **1** | **0** | **0** | **1** | `TestWorkerWritesQuota` + `TestWorkerTakesAccountOfflineWhenQuotaExhausted` | T49.2 / T49.3 | ✅ |
| **P49-M3** | 到期扫描不干活 | `expiry.Sweep,` | **1** | **0** | **0** | **1** | `TestWorkerRecoversExpiredAccount` | T49.4 | ✅ |
| **P49-M4** | 循环不响应停机 | ① `"\t\tif ctx.Err() != nil {\n\t\t\treturn\n\t\t}"`（删除）<br>② `case <-ctx.Done():` | **1** / **1** | **0** | **0** | **1** | `TestWorkerLoopStopsAfterCancel` | T49.5 | ✅ |
| **P49-M5** | 操作 ctx 用了会取消的 ctx | `context.WithTimeout(context.WithoutCancel(ctx), timeout)` | **1** | **0** | **0** | **1** | `TestWorkerInFlightRoundIsNotCancelled` | T49.6 | ✅ |
| **P49-M6** | fail-fast 没了 | `return nil, errors.New("后台 worker 没有账号库")` | **1** | **0** | **0** | **1** | `TestStartWorkersFailsFastOnMissingDeps` | T49.7 | ✅ |
| **P49-M7** | 日志打上游原文 | `logger.Printf("续期巡检出错: %s", failureKind(err))` | **1** | **0** | **0** | **1** | `TestWorkerLogsCarryNoUpstreamText` | T49.9 | ✅ |
| **P49-M8** | 间隔被写死 | `t := time.NewTicker(interval)` | **1** | **0** | **0** | **1** | `TestWorkerLoopRunsOnInterval` | T49.10 | ✅ |
| **P49-M9** | 批量上限被写死 | `Limit: p.RefreshBatch,` | **1** | **0** | **0** | **1** | `TestWorkerRespectsRefreshBatchLimit` | T49.11 | ✅ |

**逐条的硬约束核对**：

- ✅ **锚点命中数全部 == 1**（没有一条需要「当场中止」）；
- ✅ **九条全部 build rc=0 + vet rc=0** ⇒ **没有编译失败、没有 panic**（不是假红）；
- ✅ **九条全部 test rc=1**，且**每条都红在指定的那条用例上**；
- ✅ M1/M2/M3 的替换文本**都带了 `_ = refresh.Sweep` / `_ = quota.Sweep` / `_ = expiry.Sweep`** ⇒ 变量没有变成「declared and not used」；
- ✅ M5 的锚点用的是**长的那个字面量**（`context.WithTimeout(context.WithoutCancel(ctx), timeout)`）—— 短的 `context.WithoutCancel(ctx)` 在 `worker.go` 里命中 3 次（代码 1 + 注释 2），已核实；
- ✅ M4 的红是**断言失败**（「停机后循环没在 2 秒内返回」），**没有挂死**测试进程；
- ✅ **还原靠重新拷一份**（`shutil.copyfile` 从工作区的原始文件拷回去），**没有用 `git checkout --`**；
- ✅ 临时目录 `D:\tmp\p49-task1` 与脚本 `D:\tmp\p49-mutate.py` **用完即删**（见 §七）。

**唯一的「额外红」**：P49-M1 除了 T49.1，还把 **T49.11** 一起点红了。
这是**用例依赖的必然结果**：T49.11 断言的就是「续期这一路真的在干活」（两个号被续回）⇒ 续期整体不干活时它必然红。
**指定的用例（T49.1）确实红了**，且 build/vet 仍是 rc=0 ⇒ 不是假红。
其余八条**只红指定的那一条**。

---

## 四、验收命令的真实输出摘要

### 1. 全仓验收（brief Step 6）

```bash
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```

```
BUILD+VET OK
ok  	gptrgtry/cmd/gateway	2.332s
ok  	gptrgtry/cmd/regtest	0.857s
ok  	gptrgtry/internal/auth	0.342s
ok  	gptrgtry/internal/browserfp	0.722s
ok  	gptrgtry/internal/cliconf	0.791s
ok  	gptrgtry/internal/fingerprint	0.711s
ok  	gptrgtry/internal/gateway	0.590s
ok  	gptrgtry/internal/httpclient	0.905s
ok  	gptrgtry/internal/imgapi	0.850s
ok  	gptrgtry/internal/mailbox	2.082s
ok  	gptrgtry/internal/pkce	0.699s
ok  	gptrgtry/internal/pool	4.744s
ok  	gptrgtry/internal/pool/authrefresh	0.271s
ok  	gptrgtry/internal/pool/errmap	0.724s
ok  	gptrgtry/internal/pool/imgquota	0.252s
ok  	gptrgtry/internal/pool/sqlite	2.872s
ok  	gptrgtry/internal/prooftoken	0.793s
ok  	gptrgtry/internal/proxy	0.256s
ok  	gptrgtry/internal/register	0.319s
ok  	gptrgtry/internal/sentinel	0.379s
ok  	gptrgtry/internal/so	0.623s
ok  	gptrgtry/internal/token	1.174s
ok  	gptrgtry/internal/totp	0.548s
ok  	gptrgtry/internal/turnstile	0.818s
ok  	gptrgtry/internal/usage	1.152s
ok  	gptrgtry/internal/util	0.837s
```

**全绿**（`?` 的两个包无测试文件：`internal/httpclient/bogdanfinn`、`internal/mailbox/mailclient`）。

### 2. 索引版 gofmt（brief Step 4）

```bash
git show :cmd/gateway/worker.go | gofmt -d
git show :cmd/gateway/worker_test.go | gofmt -d
```

**两处都是空输出**（= 干净）。⚠️ 没有对全仓库跑 `gofmt -w`。

### 3. 新增用例逐条（`go test ./cmd/gateway/ -count=1 -run 'TestWorker|TestStartWorkers' -v`）

```
--- PASS: TestWorkerRefreshesNeedRefreshAccount (0.08s)
--- PASS: TestWorkerWritesQuota (0.08s)
--- PASS: TestWorkerTakesAccountOfflineWhenQuotaExhausted (0.08s)
--- PASS: TestWorkerRecoversExpiredAccount (0.07s)
--- PASS: TestWorkerLoopStopsAfterCancel (0.32s)
--- PASS: TestWorkerInFlightRoundIsNotCancelled (0.00s)
--- PASS: TestStartWorkersFailsFastOnMissingDeps (0.06s)
    --- PASS: .../没有账号库 (0.00s)
    --- PASS: .../没有续期器 (0.00s)
    --- PASS: .../没有额度查询器 (0.00s)
--- PASS: TestStartWorkersToleratesZeroParams (0.03s)
--- PASS: TestWorkerLogsCarryNoUpstreamText (0.00s)
--- PASS: TestWorkerLoopRunsOnInterval (0.10s)
--- PASS: TestWorkerRespectsRefreshBatchLimit (0.04s)
ok  	gptrgtry/cmd/gateway	1.099s
```

---

## 五、顾虑

### 1. ⚠️【**要 Task 2 配合**】两个常量放哪儿 —— 卡片 §3.2.1 会与本文件**撞重复声明**

卡片 §3.2.1 要求把 `defaultWorkerTimeout` / `defaultWorkerDrain` **加到 `main.go` 的常量块里**；
但 §3.1 的参考实现（`worker.go` 逐字照抄）在 `normalize()` 里**引用了这两个常量**，
而本 Task **不许碰 `main.go`** ⇒ **Task 1 单独交付时编译不过** ⇒ 违背「Task 1 单独交付必须编译得过」。

⇒ **本轮的处理**：把这两个常量**放在 `worker.go`**（注释与取值逐字取自卡片 §3.2.1），`worker.go` 因此自足。

⇒ **Task 2 必须二选一（不能都做）**：
- **推荐**：**跳过 §3.2.1 那一段**（常量已经在 `worker.go` 里了）—— 改 `main.go` 时不要再声明这两个常量，否则 `defaultWorkerTimeout redeclared in this block` 直接编译不过；
- 或者：把 `worker.go` 里那个 const 块删掉、挪进 `main.go` —— 但那样 **Task 1 与 Task 2 之间的中间提交编译不过**（不合「每个 Task 单独交付都编译得过」的规矩）。

**这一条请协调方在派 Task 2 之前明确**（卡片 §3.2.1 需要相应订正）。

> ✅ **协调方 2026-12-03 已明确并订正**（方案 §十「第二轮」）：**采纳本轮的做法** ——
> 两个常量**留在 `worker.go`**；卡片 §3.2.1 已改成
> 「⚠️ **不许在 `main.go` 里再声明一遍**（再声明会撞重复声明 ⇒ 编译不过）」，
> §八 Task 2 的 Step 1 也加了同一条硬提醒。
> ⇒ **Task 2 照订正后的卡片做即可，不要按本节上半段的旧文字做**。

### 2. 「在飞的那一轮不被停机取消」⇒ 停机会等它跑完（**这是设计意图，不是 bug**，但值得记一笔）

`Stop()` 的 `drain`（默认 30 秒）是**唯一**的上界：额度那一轮若正在「账号数 × `-quota-delay`」的等待里，**那个等待不响应停机** ⇒ `Stop()` 会一直等到那一轮跑完（或者 `drain` 到点）。
⇒ **一轮巡检的时间越长，停机越慢**。卡片 L5 已经写了这条（「等不到的后果」），这里只是把**实测口径**记下来：
**`-quota-delay` 的默认值（1 秒）× 账号数，就是一轮额度巡检的时长下界**。

### 3. P49-M1 会**顺带**点红 T49.11（见 §三末尾）

已在 §三 说明：这是用例依赖的必然结果，**指定的 T49.1 确实红了**，不是假红。若协调方要求「一条变异只许红一条用例」，需要把 T49.11 拆成「只看第一轮报告的候选数」与「看状态」两条用例（会多用一个用例编号，**本轮没有发明新编号**）。

### 4. 本轮**没有**做的（留给 Task 2 / 后续卡）

- 八个开关（`-refresh-interval` … `-worker-drain`）**没有登记** —— 那是 Task 2 改 `main.go` 的活；
- `buildServer` **没有**改成交出 `pool.Store`、**`serve` 没有**起 worker —— 那是 Task 2 的活；
- `workerDepsFactory` 这个接线点**已经留好**（`var workerDepsFactory = defaultWorkerDeps`），Task 2 接 `serve` 时直接用；
- `config/gateway.example.conf` **没动**（卡片 §九 明确不做）。

### 5. 一处**实现真源**的说明

`worker.go` 的正文（除那个 const 块外）与卡片 §3.1 **逐字一致** —— 函数名、注释、顺序、逻辑都没改。
唯一的增补是 §五·1 说的那个 const 块。

---

## 六、临时文件与清理

- 仓库外副本：`D:\tmp\p49-task1`（**已删**）；
- 变异脚本：`D:\tmp\p49-mutate.py`（**已删**）；
- **没有**在工作区里放改坏的代码；**没有**用 `git checkout --` 还原；
- 工作区**只多了**那两个文件（已提交），没有其它改动。

## 七、执行记录

| 时间 | 动作 | 执行者 | commit | 结果 |
|---|---|---|---|---|
| 2026-12-03 | 交付 Task 1：`cmd/gateway/worker.go` + `cmd/gateway/worker_test.go`，T49.1~T49.11，P49-M1~M9 九条变异自证 | agent | `281eda8` | ✅ 全绿 |
