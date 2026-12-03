# P4-9 · Task 1 评审 —— `cmd/gateway/worker.go` + `cmd/gateway/worker_test.go`

- **评审对象**：commit `281eda8`（代码） + `07c12b2`（报告），diff 包 `eecaf86..07c12b2`
- **评审人**：评审者（隔离 worktree，未改任何代码、未提交任何东西）
- **评审日期**：2026-12-03

---

## 结论

| 维度 | 结论 |
|---|---|
| **规格合规** | ✅ **合规**（brief + 卡片 §二/§五/§六 逐条核对，无一不满足） |
| **代码质量** | ✅ **Approved**（无 Critical；Important 1 条属卡片级设计风险、记录给 Task 2 / P4-11，不阻塞本 Task；其余为 Minor） |

> ⚠️ 卡片 §十「第二轮」的订正（两个常量搬进 §3.1、§3.2.1 改成「不许在 `main.go` 里再声明」）**已生效**，本评审**以订正后的方案为准**。实测：订正后的 §3.1 与交付的 `cmd/gateway/worker.go` **逐字一致**（见下「证据 1」）。

---

## 一、规格合规逐条核对

### 1.1 `cmd/gateway/worker.go` 与卡片 §3.1 逐字一致 —— ✅

我从卡片 `docs/orchestration/tasks/P4-9.md` 的 §3.1 代码块**逐字抽取**（不手工转录），与交付文件做行级 diff：

```
extracted lines: 325   （+1 结尾换行 = 326 行）
ref 327 行 vs worker.go 327 行
IDENTICAL          ← 无任何差异
```

⇒ **允许的差异只有「§十 第二轮记录的那一处常量归属调整」这一条**，而实际上**连这条差异都不存在**（订正后的 §3.1 已含 `defaultWorkerTimeout` / `defaultWorkerDrain` 的 const 块，交付文件与之逐字相同）。

### 1.2 T49.1~T49.11 —— 一条不缺，且**断言非恒真** —— ✅

| 编号 | 用例 | 该钉的东西 | 断言非恒真的证据 |
|---|---|---|---|
| T49.1 | `TestWorkerRefreshesNeedRefreshAccount` | 状态 == `fresh`、库里 token 是新的那一份 | P49-M1 ⇒ **红**（`worker_test.go:271` 超时 / `:629` 候选数 0） |
| T49.2 | `TestWorkerWritesQuota` | `image_remaining == 3`、`quota_checked_at` 非零 | P49-M2 ⇒ **红**（`:302` 超时） |
| T49.3 | `TestWorkerTakesAccountOfflineWhenQuotaExhausted` | 状态 == `quota_exhausted`、`status_until` 非零 | P49-M2 ⇒ **红**（`:330` 超时） |
| T49.4 | `TestWorkerRecoversExpiredAccount` | 状态回到 `fresh` | P49-M3 ⇒ **红**（`:360` 超时） |
| T49.5 | `TestWorkerLoopStopsAfterCancel` | 有界时间（≤2s）返回 + 之后不再 sweep | P49-M4（两处一起改）⇒ **红**（`:389`「停机后循环没在 2 秒内返回」） |
| T49.6 | `TestWorkerInFlightRoundIsNotCancelled` | 在飞的那一轮 `ctx.Err() == nil` | P49-M5 ⇒ **红**（`:429`「在飞的那一轮被停机取消了: context canceled」） |
| T49.7 | `TestStartWorkersFailsFastOnMissingDeps`（3 个子用例） | 缺 store / refresher / prober ⇒ 返回错误 + 返回 nil group | P49-M6 ⇒ **红**（`:458`） |
| T49.8 | `TestStartWorkersToleratesZeroParams` | 全 0 参数不 panic（`time.NewTicker(0)` 会 panic ⇒ 兜底生效） | 去掉 `normalize()` ⇒ goroutine 里 panic ⇒ 整个测试二进制挂掉 ⇒ 必红 |
| T49.9 | `TestWorkerLogsCarryNoUpstreamText` | 日志逐字节查不到秘密串、查得到 `transient`；`Failures`/`Deaths` 里的秘密串同样查不到 | P49-M7 ⇒ **红**（`:499` 日志里出现 `upstream secret: secret-token-abc`） |
| T49.10 | `TestWorkerLoopRunsOnInterval` | 第 1 次到第 3 次 ≥ 2 × interval | P49-M8 ⇒ **红**（`:577` 实测只过了 2.34ms） |
| T49.11 | `TestWorkerRespectsRefreshBatchLimit` | 一轮候选 == 2、2 个 fresh + 1 个 need_refresh | P49-M9 ⇒ **红**（`:629` 候选数 3） |

**「断言非恒真」的额外抽查**（不靠变异也能看出问题的那些）：
- T49.1 的 `ref.Calls() != 1`：续期成功后账号变 `fresh` ⇒ 后续轮次没有候选 ⇒ 计数不会漂 ⇒ 该断言在「循环跑得快」时仍成立（**不是**恒真也不是恒假）。
- T49.9 的 `strings.Contains(log, "transient")`：`failureKind` 对非 `imgapi.Error` 一律返回 `FailureTransient` ⇒ 日志里必须出现 `transient`；`failureKind` 若返回空串则红 ⇒ 非恒真。
- T49.8：断言「不 panic + 不返回错误 + group 非 nil + `Stop()` 能收尾」四件事，缺一即红。

### 1.3 P49-M1~P49-M9 与 §6.1 的改法自洽 —— ✅（我独立复现了九条 + M4 的两半合改）

锚点命中数**全部 == 1**（逐条实测）；变异后 **build rc=0、vet rc=0**（⇒ 无编译失败、无 panic，不是假红）；**test rc=1** 且**红在指定用例上**；还原后全绿。

| 编号 | 锚点 | 命中 | build/vet | test | 红的用例 | 与 §6.1 的期望 |
|---|---|---|---|---|---|---|
| P49-M1 | `refresh.Sweep,` | 1 | 0/0 | 1 | T49.1 **+ T49.11** | 符合（连带红已记录） |
| P49-M2 | `quota.Sweep,` | 1 | 0/0 | 1 | T49.2 + T49.3 | 一致 |
| P49-M3 | `expiry.Sweep,` | 1 | 0/0 | 1 | T49.4 | 一致 |
| P49-M4（**两处一起**） | ①`"\t\tif ctx.Err() != nil {\n\t\t\treturn\n\t\t}"` ②`case <-ctx.Done():` | 1 / 1 | 0/0 | 1 | **只有 T49.5** | 一致 |
| P49-M5 | `context.WithTimeout(context.WithoutCancel(ctx), timeout)` | 1 | 0/0 | 1 | T49.6 | 一致（长字面量，避开了注释里那 2 处命中） |
| P49-M6 | `return nil, errors.New("后台 worker 没有账号库")` | 1 | 0/0 | 1 | T49.7 | 一致 |
| P49-M7 | `logger.Printf("续期巡检出错: %s", failureKind(err))` | 1 | 0/0 | 1 | T49.9 | 一致 |
| P49-M8 | `t := time.NewTicker(interval)` | 1 | 0/0 | 1 | **只有 T49.10** | 一致 |
| P49-M9 | `Limit: p.RefreshBatch,` | 1 | 0/0 | 1 | **只有 T49.11** | 一致 |

**我额外做的一个自洽性检查**：P49-M4 的**任何一半单独改**都不会让任何用例变红（删掉 `ctx.Err()` 检查但保留 `case <-ctx.Done():` ⇒ 仍然退出；只把 `ctx.Done()` 换成 `time.After(time.Hour)` 但保留 `ctx.Err()` 检查 ⇒ 仍然退出）。
⇒ **卡片 §6.1「两处一起改」的写法是必需的，不是多余的**；卡片与实现者的报告都没写错，但**这条依赖关系值得在卡片里点明**（否则后来人只改一半会得到「变异不红」的假象）。**记为 Minor（卡片措辞）**，不阻塞。

**M1/M2/M3 的替换文本都带 `_ = refresh.Sweep` / `_ = quota.Sweep` / `_ = expiry.Sweep`** ⇒ 变量没有变成 *declared and not used* ⇒ 不是编译失败 ⇒ 不是假红。**符合 §6.2 的硬约束。**

### 1.4 不许改清单 —— ✅

```
git diff --name-only eecaf86..07c12b2
  cmd/gateway/worker.go
  cmd/gateway/worker_test.go
  docs/orchestration/reports/P4-9-task1-report.md
```

`cmd/gateway/main.go` / `cmd/gateway/main_test.go` / `internal/**` / `go.mod` / `go.sum` / `config/**` **一个都没动**（`git diff --stat` 也只有这 3 个文件）。

### 1.5 凭据纪律 / 测试离线 / 错误不回显凭据 —— ✅

- 测试里的凭据一律占位：`ops@example.invalid` / `ops1..3@example.invalid` / `placeholder-access-token` / `placeholder-refresh-token` / `new-access-token` / `new-refresh-token` / `placeholder-device-N` / `secret-token-abc` ⇒ **无真实邮箱 / 口令 / token**（`example.invalid` 是保留域）。
- **测试全离线**：续期器与额度查询器都是注入的假实现；账号库是 `t.TempDir()` 里的本地 SQLite 文件；**没有任何 HTTP 请求**（连 `httptest` 都不需要）。
- **日志不回显凭据**：`refreshReport` / `quotaReport` / `expiryReport` 只打计数与 `failureKind(err)` 的短名（`unauthorized` / `rate_limited` / `forbidden` / `quota_exhausted` / `content_policy` / `transient` / `unknown`），**从不打** `rep.Failures[i].Reason` / `rep.Deaths[i].Reason` ⇒ `internal/pool/imgquota` 那条**没有脱敏层**的路径也安全。
- 注释与文档用中文、标识符用英文、注释说「为什么」；风格与 `cmd/gateway/main.go`、`internal/pool/*` 一致。

### 1.6 L1~L12 逐条 —— ✅

| 决策 | 落点 | 结论 |
|---|---|---|
| L1 只装配不改库 | `internal/pool/**` 一个字没动 | ✅ |
| **L2 不用库的 `Run(ctx)`** | `worker.go` 里**零个 `.Run(` 调用**（grep 只有测试里的 `t.Run(`）⇒ 自己写循环 | ✅ |
| **L3 每轮自己的 ctx** | `worker.go:195` `opCtx, cancelOp := context.WithTimeout(context.WithoutCancel(ctx), timeout)`；停止信号只看 `ctx.Err()`（`:201`）与 `ctx.Done()`（`:205`） | ✅ **「在飞的那一轮不被停机取消」真的做到了** |
| L4 缺依赖 fail-fast | `:217-225` 三个 `nil` 检查 ⇒ 返回错误 + nil group | ✅ |
| L5 先 cancel 再等、有上界 | `:160-175` `cancel()` → `wg.Wait()`（`drain` 上界，超时打一行日志） | ✅（默认值的风险见 Important-1） |
| L6 开关走同一张表 | 本 Task 不登记开关（卡片 §八 Task 2 的活） | ✅（Task 1 范围外） |
| L7 日志只记计数与分类 | `:273-311` | ✅ |
| L8 零值兜住 | `:77-103` `normalize()`（间隔 / 批量 / 超时 / 收尾时间全兜） | ✅ |

---

## 二、逐条发现

### Critical

**无。**

### Important

**I-1 · 默认 `drain`(30s) < 默认 `timeout`(10min) ⇒ 默认配置下停机会截断在飞的那一轮**
- 位置：`cmd/gateway/worker.go:41`（`defaultWorkerTimeout = 10 * time.Minute`）、`:47`（`defaultWorkerDrain = 30 * time.Second`）；卡片 L5。
- 问题：一轮续期的时长上界是 `timeout`（10 分钟），而停机最多只等 `drain`（30 秒）。**默认配置下，只要在飞的那一轮超过 30 秒，停机就会截断它** —— 而续期那一路正是「上游已经轮换 `refresh_token`、新 token 落不了库 ⇒ 下一轮 `invalid_grant` ⇒ 号被判死 ⇒ 要人工重新导入」的那条不可逆路径。一轮续期最坏是 `RefreshBatch`(默认 20) 个号 × 单个续期请求耗时，**完全可能超过 30 秒**。
- 为什么是问题：卡片 L5 已经写明「等不到的后果」，但**没有把「默认 drain 比默认 timeout 短」这件事写出来** ⇒ 运维按默认值跑 unknowingly 就吃这个亏。
- 建议怎么改：**本 Task 不许改 `worker.go`（要逐字照抄）** ⇒ 修法归到 **Task 2 / P4-11**：① 在 `-worker-drain` 的开关说明与运维手册里写明「drain 必须 ≥ 一轮续期的最长时间（否则会丢号）」；② 或把 `defaultWorkerDrain` 调到覆盖 `defaultWorkerTimeout`（改卡片常量 ⇒ **先跟协调方说**）。**不阻塞 Task 1。**

### Minor

**M-1 · `runWorker` 进循环前不检查 ctx ⇒ 停机会多跑一整轮**
- 位置：`cmd/gateway/worker.go:194-209`。
- 问题：(a) 循环体第一件事就是 `sweep(opCtx)`，**没有先看 `ctx.Err()`** ⇒ 若停机恰好落在「worker 刚起来、第一轮还没跑完」的窗口里，三个 worker 仍会**跑完第一整轮**（额度那一路 = 全量账号 × `quota-delay`，**还可能真的打出上游请求**），然后才在 `:201` 退出；(b) `:204-208` 的 `select` 在 `ctx.Done()` 与 ticker 同时就绪时**可能选中 ticker** ⇒ 停机后再多跑一整轮。
- 为什么是问题：与 L5「停机有上界」的意图相冲突（多出来的这一轮会把停机拖到 `drain` 才会被砍），也让「停机后不再 sweep」这条语义有例外。
- 建议怎么改：循环体开头加一句 `if ctx.Err() != nil { return }`。
- ⚠️ **注意**：改这里会让 §6.1 的 **P49-M4 锚点命中数从 1 变成 2** ⇒ 若采纳，**必须同步改卡片 §6.1 的 M4 锚点**（或把新增的那句写成不同措辞）。

**M-2 · `Stop()` 在 drain 到点后留下一个等 `wg` 的 goroutine**
- 位置：`cmd/gateway/worker.go:164-174`。
- 问题：drain 到点后 `Stop()` 直接返回，但那个 `go func(){ g.wg.Wait(); close(done) }()` 还在等 ⇒ 直到三个 worker 真的结束才退出（进程退出时无碍，长跑进程里会攒 goroutine）。同时 `Stop()` 没有幂等保护（重复调用会重复 `cancel()`，无害但也没标注）。
- 建议：注释里点明「这个 goroutine 会等到 worker 真结束为止」；或改成 `select` 里直接轮询 `wg.Wait()` 的替代方案（不改也行，只是要说清楚）。

**M-3 · `Stop()` 与三个 report 回调都没有 nil `logger` 保护**
- 位置：`cmd/gateway/worker.go:173`（`g.logger.Printf`）、`:276` / `:291` / `:307`（`logger.Printf`）。
- 问题：`startWorkers` 收了 `*log.Logger` 但不校验；传 nil 时**第一次 sweep 就会 panic**（`logger.Printf` 是 nil 接收者 ⇒ 空指针）。
- 建议：`startWorkers` 里加一句 `if logger == nil { logger = log.New(io.Discard, "", 0) }`（或在参数注释里写死「不许 nil」）。**Task 2 一定传非 nil 的 logger ⇒ 现实风险低。**

**M-4 · `deps.store == nil` 挡不住 typed-nil**
- 位置：`cmd/gateway/worker.go:217`。
- 问题：接口的 nil 检查对 `(*poolsqlite.Store)(nil)` 这类「有类型但值为 nil」无效 ⇒ fail-fast 失效（后续 panic 在别处）。
- 建议：用反射或让调用方保证；**Task 1 不必处理**，记录即可。

**M-5 · sweep panic 时 `cancelOp()` 不会执行**
- 位置：`cmd/gateway/worker.go:195-197`。
- 问题：`cancelOp()` 在 `sweep` 返回之后才调；sweep panic ⇒ 这个 timer 不被释放（`context.WithTimeout` 的 timer 会等到超时才释放）⇒ 泄漏一个 timer。
- 建议：`defer cancelOp()` 放在循环内（每次迭代一个闭包），或用 `defer` 包一层。

**M-6 · 测试里有三处「只写不读」的字段**
- 位置：`cmd/gateway/worker_test.go:78-84`（`fakeProber.remaining` 有用，`resetAt` / `calls` 无读者）、`:42-43`（`fakeRefresher.err` 从没被赋过非 nil）。
- 问题：死字段 ⇒ 后人以为「探针调用次数」是可断言的，其实没有 `Calls()` 方法。
- 建议：删掉 `fakeProber.calls` / `resetAt` / `fakeRefresher.err`，或补上 `fakeProber.Calls()` 并在 T49.2 里断言「探针只被调 1 次」（与 T49.1 对称）。

**M-7 · 邮箱拼法太巧**
- 位置：`cmd/gateway/worker_test.go:603`：`"ops" + string(rune('1'+i)) + "@example.invalid"`。
- 建议：改成 `fmt.Sprintf("ops%d@example.invalid", i+1)` —— 更直白，也不会有 `i>8` 时拼出奇怪字符的隐患。

**M-8 · T49.11 的断言靠解析中文日志文案（测试与日志措辞耦合）**
- 位置：`cmd/gateway/worker_test.go:647-663` `firstRefreshCandidates`（靠 `"续期巡检: 候选 "` 这个字面量取数）。
- 问题：这是 Task 1 **唯一**能观测到「一轮候选数」的地方（`startWorkers` 不把报告交出来），所以只能这么写；但一旦有人改了日志措辞（行为没变），T49.11 会莫名其妙地红。
- 建议：保留亦可，但**在注释里点明这层耦合**（现在是「只看第一条」，没提「靠文案解析」）；更稳的做法是让 `startWorkers` 多返回一个可测缝（例如把最后一次报告交出来），但那会改 §3.1 的逐字实现 ⇒ **要改就得改卡片**。

**M-9 · brief 说「不许裸 `time.Sleep`」，测试里有两处 `time.Sleep(10ms)`**
- 位置：`cmd/gateway/worker_test.go:192`（`waitFor` 助手内部）、`:399`（T49.5 的「计数不再涨」检查）。
- 问题：字面上与 brief Step 1 的「⚠️ 一律用带超时的等待（L12）—— 不许裸 `time.Sleep`」有出入。**实质上不违反 L12**：两处都在**有上界**的循环里（`waitFor` 有 deadline；T49.5 的循环用 `deadline := time.Now().Add(300ms)` 兜着）⇒ 变异卡死时红成断言失败而不是挂死。实现者的报告也点明了这一点。
- 建议：把「这两处 sleep 在有界循环里，不违反 L12」写进注释（现在只有 `waitFor` 那处有注释，T49.5 那处没有）。

**M-10 · T49.8 的失败形态是「整个测试进程 panic」而不是「这一条用例红」**
- 位置：`cmd/gateway/worker_test.go:470-484`。
- 问题：`time.NewTicker(0)` 的 panic 发生在 **worker goroutine 里** ⇒ Go 的 goroutine panic 会**打死整个测试二进制** ⇒ 将来若有一条针对 L8（零值兜底）的变异，红的会是整个测试进程而不是这一条用例 —— 与 §6.2「变异不许是 panic」的取向相冲。
- 建议：测试里显式 `recover()` 后断言（把 panic 转成 `t.Fatalf`），或改成直接断言 `workerParams{}.normalize()` 的返回值（`normalize()` 是纯函数，好断言）。**不影响本轮结论**（当前没有针对 L8 的变异）。

**M-11 · `Stop()` 的两条分支没有用例覆盖**
- 位置：`cmd/gateway/worker.go:161-163`（`g == nil` 早退）、`:172-173`（drain 到点打日志）。
- 问题：T49.8 调了 `g.Stop()`，但 worker 很快就收尾 ⇒ drain 超时那条**永远不会走** ⇒ 「后台 worker 没在 X 内收尾,继续关库」这条日志路径无覆盖；`Stop(nil)` 也没覆盖。
- 建议：不阻塞（卡片没要求）；若要覆盖，加一条「用一个卡死的 sweep + 极小 drain」的用例即可（记得用带超时的等待）。

**M-12 · 卡片 §6.1 的 M4 措辞没点明「两处必须一起改」**
- 位置：卡片 `docs/orchestration/tasks/P4-9.md` §6.1 的 P49-M4 行（写的是「**两处一起改**」，但没写「只改一半不会红」）。
- 问题：我实测**只改一半 ⇒ 全绿**（见 §1.3）⇒ 后来人只改一半会得到「变异不红」的假象，误判成实现有问题。
- 建议：在卡片该行补一句「⚠️ 只改其中一处 ⇒ 循环仍然会退出 ⇒ 任何用例都不会红」。

**M-13 · 实现者报告的 §五·1 顾虑已被卡片订正消解，但报告没回填**
- 位置：`docs/orchestration/reports/P4-9-task1-report.md:194-206`。
- 问题：报告里那条「⚠️【要 Task 2 配合】两个常量放哪儿」读起来像是**待办**；而卡片 §3.2.1 已经订正成「**不许在 `main.go` 里再声明一遍**」⇒ 照报告的旧文字去 Task 2 会在 `main.go` 里再声明一次 ⇒ **`defaultWorkerTimeout redeclared in this block` ⇒ 编译不过**。
- 建议：协调方在报告里补一句「已由卡片 §十 第二轮订正 ⇒ 保留 `worker.go` 这一份，`main.go` 不许再声明」。

---

## 三、我自己做的验证（证据）

| # | 验证 | 方法 | 结果 |
|---|---|---|---|
| 1 | `worker.go` == 卡片 §3.1 | 从卡片**程序化抽取** §3.1 代码块 → 行级 diff | **IDENTICAL**（327 行 vs 327 行，零差异） |
| 2 | 交付范围 | `git diff --name-only eecaf86..07c12b2` / `--stat` | 只有 3 个文件（2 代码 + 1 报告）；工作区 `git status --porcelain` **空** |
| 3 | 索引版 gofmt | `git show :cmd/gateway/worker.go \| gofmt -d`、`git show :cmd/gateway/worker_test.go \| gofmt -d` | **两处都空** = 干净 |
| 4 | 全仓验收 | `env -u OPENAI_* go build ./... && go vet ./... && go test ./... -count=1` | **BUILD_OK / VET_OK / 24 个包 ok + 2 个无测试文件**（全绿） |
| 5 | 稳定性 | `go test ./cmd/gateway/ -count=5` | `ok 19.741s`，**5 轮无抖动** |
| 6 | 九条变异 + M4 两半合改 | **仓库外副本** `D:/tmp/p49rev`（整树拷贝，无 `.git`）⇒ 逐条改坏 ⇒ build/vet/test ⇒ **重新拷一份还原**（**没用 `git checkout --`**）⇒ 还原后重跑 | 锚点命中数全 == 1；**build rc=0 + vet rc=0**（无编译失败、无 panic）；**test rc=1**；红在指定用例（详见 §1.3）；还原后 rc=0 |
| 7 | 「不用库的 `Run(ctx)`」 | grep `\.Run(` 于 `cmd/gateway/worker.go` | **零命中**（只有测试里的 `t.Run(`）⇒ L2 成立 |
| 8 | `main.go` 无重复声明 | grep `defaultWorkerTimeout\|defaultWorkerDrain` 于 `cmd/gateway/*.go` | 只在 `worker.go` 出现 ⇒ **Task 2 不会撞重复声明** |
| 9 | 计划文件与卡片内联一致 | 逐行比对 `docs/superpowers/plans/2026-12-03-p4-9-gateway-workers.md` 与卡片「执行细则」 | 只差一个标题行（切片方式造成）⇒ **一致**；且 plan 文件里 §3.1 **已含**那两个常量、§3.2.1 **已改成**「不许再声明」⇒ **订正已同步到两处** |
| 10 | 清理 | 删掉 `D:/tmp/p49rev`、脚本与中间文件 | **已删**；**未在工作区改坏任何代码；未提交任何东西** |

⚠️ **环境限制（诚实说明）**：本机**没有 gcc** ⇒ `go test -race` 无法运行（`cgo: C compiler "gcc" not found`）⇒ **数据竞争只能靠代码审查判断**。我人工核过：测试替身（`fakeRefresher` / `fakeProber`）的字段访问都在 `sync.Mutex` 下；`workerLogBuffer` 的 `Write`/`String` 都加锁；`deviceSeq` 用 `atomic.Int64` ⇒ **没发现竞争**，但**没有 race detector 的背书**。

---

## 四、规格里哪些要求我**没能在本 diff 里验证**、为什么

| 规格要求 | 为什么没验 |
|---|---|
| **L6**（八个开关走 `cmd/gateway` 那张开关表、同一套写法） | **Task 2 的活**：本 diff 没有 `main.go`；开关登记按卡片 §八 明确排在 Task 2 |
| **L9**（`buildServer` 改签名交出 `pool.Store`、且是网关自己开的那一个库） | Task 2 的活（§3.2.4） |
| **L10**（worker 起在 `buildServer` 之后、`Serve` 之前） | Task 2 的活 |
| **L11**（`defer` 顺序：worker 先停、库后关） | Task 2 的活；本 diff 里没有 `runServe` |
| **L4 的进程侧**（起 worker 失败 ⇒ 整个进程起不来） | 本 diff 只能验 `startWorkers` 返回错误；「进程起不来」要看 Task 2 的 `runServe` |
| **T49.12**（接线用例：`buildServer` 交出非 nil 库、假 deps 拿到库、停机后计数不再涨） | 卡片 §八 明确排在 **Task 2** |
| **P49-M10**（`buildServer` 不交出账号库） | 同上，Task 2 |
| **§九 / 卡片「坑」第 4 条**（`config/gateway.example.conf` 不许登记新开关） | 本 diff 没碰 `config/**` ⇒ **遵守**（这条是「不做」，不需正面验证） |
| **卡片 §十 第一/二/三轮的「协调方自证」结论** | 我**独立复现**了（§1.3 + 证据 6）⇒ 结论一致；但「协调方已核 §3.1 逐字一致」这句我是**自己重新核**的（证据 1） |
| **全局硬约束里的「git 历史里的凭据残留」** | 不在本次 diff 范围（是已登记的已知问题）；我只核了**本次 diff 内**无真实凭据（§1.5） |
| **L3 的超时语义在真实上游下的表现** | 测试全离线（按硬约束），**真实上游的挂死行为无法在本卡验证**；只能靠 `context.WithTimeout` 的语义保证 |

---

## 五、给协调方的行动项（**不是**要改 Task 1 的代码）

1. **Task 2 派发前**：把 I-1（默认 drain < 默认 timeout）写进 Task 2 的 brief / P4-11 的运维手册要求里；**不要**在 `main.go` 里再声明那两个常量（卡片 §3.2.1 已订正）。
2. 卡片 §6.1 的 P49-M4 行补一句「只改一半不会红」（M-12）。
3. 报告 `P4-9-task1-report.md` §五·1 回填「已被卡片 §十 第二轮订正消解」（M-13）。
4. M-1（循环体开头加 `ctx.Err()` 检查）**若要采纳**，必须同步改卡片的 M4 锚点（否则锚点命中数会变成 2）⇒ 建议**留到下一张卡**，别在 Task 2 里顺手改 `worker.go`（那会破坏「§3.1 逐字」这条不变量）。

---

## 六、评审操作记录

- 只读了 brief / 卡片 / diff 包 / 实现者报告 / `internal/pool` 的相关源码；
- 只在**仓库外副本** `D:/tmp/p49rev` 做过破坏性实验（已删）；
- **没有**改 `cmd/gateway/**` 的任何代码、**没有**改卡片状态、**没有**提交任何东西；
- 本文件写完就放着，**由协调方提交**。
