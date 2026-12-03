# P5-2 Task 3 · 修复轮 1/5 · 范围复评报告

> 卡片:P5-2「主控统一下发并发数与限流规则,各节点热生效」· Task 3 · **修复轮 1/5**
> 复评范围:上一轮评审提的 **3 条 Important**(I-1 / I-2 / I-3)
> 修复需求书:`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-3-fix1-brief.md`
> 实现者报告:`docs/orchestration/reports/P5-2-task3-fix1-report.md`
> 评审 diff 包:`review-8d83eed..d0ddc60.diff`(提交 `d0ddc60`)
> BASE = `8d83eed` · HEAD = `d0ddc60` · 改动 4 个文件
> ⚠️ **按协调方订正后的方案核对**(订正提交 `62fccef`,方案 §3.8 + §十 第八轮)⇒ 不按旧方案判「偏离」。

---

## 0. 结论摘要

- **规格判定：✅ 通过**
- **质量判定：Approved**（0 Critical / 0 Important / 3 Minor + 1 条观察备案）
- **三条 Important 逐条判定：I-1 ADDRESSED / I-2 ADDRESSED / I-3 ADDRESSED（3/3）**
- 计数：**Critical 0 / Important 0 / Minor 3**（另 1 条观察备案，非缺陷）
- 一句话：**三条洞都堵上了，修复严格照订正后的方案落地，无越界；剩 3 条 Minor 全部是「将来会静默失去牙 / 理论 flaky / 残余覆盖缺口」类，可登记 deferred-minors，不必再开修复轮。**

---

## 1. 三条 Important 的逐条判定

### I-1 · `ctx` 数据竞争 ⇒ **ADDRESSED**

- 修复落点：`cmd/gateway/main.go:478` `agentCtx := ctx`（**进协程之前把 ctx 取成值**），
  协程内改为 `cmd/gateway/main.go:481` `a.Run(agentCtx)`。
- 与订正后的方案 §3.8（`docs/superpowers/plans/2026-12-04-p5-2-config-pushdown.md:807-821`）**逐字一致**；
  与 brief §2.1 给定的代码块逐字一致 ⇒ 不存在「按旧方案判偏离」的空间。
- **我独立做的 `ctx` 全量审计**（`grep -n "ctx" cmd/gateway/main.go`）：
  | 行 | 用途 | 是否捕获变量 |
  |---|---|---|
  | `:449` `startWorkers(ctx, …)` | **按值**传参 | 否 |
  | `:478` `agentCtx := ctx` | **按值**拷贝 | 否（新变量） |
  | `:481` `a.Run(agentCtx)` | 协程内读 `agentCtx` | 否（读的是新变量） |
  | `:499` `ctx, stop := signal.NotifyContext(ctx, …)` | **唯一的写**（主协程内） | — |
  | `:509` `case <-ctx.Done():` | 主协程内读 | 否 |
  - ⇒ **`runServe` 里已经没有任何 goroutine 捕获 `ctx` 这个变量** ⇒ `:499` 的重新赋值不再与任何 goroutine 并发
    ⇒ **竞争彻底消除**（不只是「概率降低」）。
  - 对照组成立：`cmd/gateway/worker.go:227` `workerCtx, cancel := context.WithCancel(ctx)` 本来就是「进协程之前派生一份」，
    本轮把 agent 这边改成同一写法 ⇒ 与方案 §十 第八轮的第一条订正一致。
- **附带的语义收益**：修复后 agent 拿到的 ctx **确定**是「原始 ctx」⇒ 恢复了 brief §4④ 明写要的行为
  （上一轮是「不确定」，因为闭包捕获变量）。本轮把它从「随机」变成「确定」，方向与方案一致。
- **判定：ADDRESSED。** 唯一的遗憾是本机没有工具背书（见 §3.1 的表态）。

### I-2 · 生产接线零覆盖 ⇒ **ADDRESSED**

- 根因修掉：agent 的配置抽成具名函数 `cmd/gateway/main.go:668` `controlAgentConfig(parts, logger, o) agent.Config`，
  **生产侧唯一调用点** `cmd/gateway/main.go:468` `a, err := agent.New(controlAgentConfig(parts, logger, o))`。
- 与方案 §3.8（plan:836）/ brief §2.2 的代码块**逐字一致**；函数放在 `applyControlConfig`（`:708`）上面，符合 brief §2.2。
- 护栏补上：**T52.26** `cmd/gateway/main_test.go:1257` `TestControlAgentConfigAppliesConcurrencyAndLimits`
  —— 调的是 **`controlAgentConfig(...)` 返回的那个 `agent.Config` 的 `ApplyConfig`**（`main_test.go:1276-1286`），
  **不是**自己另写的回调 ⇒ 上一轮那个「把生产回调体改成 `return nil` ⇒ 六条用例全绿」的洞被堵上。
- **两条断言都在**（brief §3.1 要求「缺一条就只堵了一半」）：
  - 并发数：`main_test.go:1283-1285` `parts.Loader.Target()*2 == baseTarget`（**比例断言，没写死倍数** ✓）；
  - 限流规则：`main_test.go:1288` `assertBurst(t, parts.Limiter, "k", 10)`（桶 10 ⇒ 第 11 次被拒 ✓）。
  - `GlobalBurst: 50` ≥ `gateway.MaxImages`(10) ⇒ `SetConfig` 不会被 `validate()` 拒 ⇒ **不会红在错误的地方** ✓（brief §3.1 的坑已避开）。
- **变异自证**：P52-M15（回调体改成 `return nil`）⇒ 只红 T52.26；报告贴的失败输出 `main_test.go:1284: 并发数没变: Target() = 24,想要 12(基准 24 的一半)` —— 我核了行号：`main_test.go:1284` 正是 `t.Fatalf("并发数没变: …")` 那一行 ✓（报告行号准确）。
- **判定：ADDRESSED。** 残余缺口见 §3.2 的表态（判为 Minor、可接受）。

### I-3 · 启动时 `Unlimited` 无护栏 ⇒ **ADDRESSED**

- 护栏补上：**T52.27** `cmd/gateway/main_test.go:1299` `TestGatewayStartsUnlimited`
  —— `testOptions(ts)`（rate=0 / global_rate=0）⇒ `buildServer` 装 `Unlimited` 限流器
  ⇒ **同一个 key 连发 11 次全部放行**（`main_test.go:1313-1317`），另加 `parts.Limiter != nil` 断言（`:1310-1312`，
  钉住「已装、但不限流」这个状态本身）。
- **牙齿核对**：有限流时每调用方桶容量 = `DefaultPerKeyBurst` = `MaxImages` = **10** ⇒ 第 11 次必被拒
  ⇒ 变异「`Unlimited` 判定恒 false」**必定打红**（实测：`main_test.go:1318: 启动时不限流 ⇒ 第 11 次应当放行`，行号我核过 ✓）。
- 上一轮 M-6（T52.20 对「不限流规则变化」覆盖偏弱）由本条一并补上 ⇒ 覆盖面完整。
- **判定：ADDRESSED。** 但断言的「11」是硬编码、且**有一条一行可修的加固路径**（见 §2 的 F-1）。

---

## 2. 质量 findings（本轮新增）

### Minor

**F-1 · T52.27 的「11」可以换成导出常量 ⇒ 现在不改，将来会**静默**失去牙** — `cmd/gateway/main_test.go:1313`
- 事实：`gateway.DefaultPerKeyBurst` 是**导出常量**（`internal/gateway/limiter.go:21`，`DefaultPerKeyBurst = MaxImages`），
  `cmd/gateway/main_test.go` 已经 import 了 `gptrgtry/internal/gateway` ⇒ 一行即可改成
  `for i := 0; i < gateway.DefaultPerKeyBurst+1; i++`。
- 为什么重要：实现者的顾虑 #4 担心「将来 `DefaultPerKeyBurst` 改成 20 ⇒ 这条用例失去牙」——
  **这个担心成立，但解法就在手边**：用常量就不会失去牙（桶容量跟着常量走，第 N+1 次必被拒）。
  ⇒ 现在改是「零成本防将来静默失效」；不改的话，风险是**静默**的（用例一直绿，但不再验证任何东西）。
- 严重度：**Minor**（今天 11 是对的：`DefaultPerKeyBurst` = `MaxImages` = 10，我已核实）。

**F-2 · T52.26 的 `Rate: 2` 留了一个 0.5 秒的补令牌窗口（理论 flaky）** — `cmd/gateway/main_test.go:1285`
- 事实：T52.26 下发的配置是 `Rate: 2`（每调用方 2 令牌/秒）⇒ 桶抽干后**每 0.5 秒回 1 个令牌**。
  `assertBurst` 连打 11 次（`main_test.go:1288`）⇒ 若这 11 次之间进程被调度出去 >0.5s（极端 GC 停顿 / CI 机器过载），
  第 11 次会因补回 1 个令牌而**被放行** ⇒ 用例误红。
- 概率极低（两次相邻调用之间要停 0.5s），但加固成本为零：把 `Rate: 2` 改成 `Rate: 0.001`
  （与 T52.19 同款）⇒ 补一个令牌要 1000 秒 ⇒ 窗口消失。
- 严重度：**Minor**（可选加固）。

**F-3 · 残余覆盖缺口：`runServe` 里那行 `agent.New(controlAgentConfig(…))` 仍只有「编译过」的保障** — `cmd/gateway/main.go:468`
- 事实成立：T52.26 调的是 `controlAgentConfig` **这个函数**，不是 `runServe` 里那次**调用**。
  ⇒ 若有人把 `runServe` 改成**内联另一份** `agent.Config`（不再走 `controlAgentConfig`），T52.26 仍绿。
- 我的判断：**可接受，不必进下一轮必修**（详见 §3.2 的表态）。建议登记进 `docs/orchestration/deferred-minors.md`，
  并附上闭合路径（把「起 agent」整段抽成 `startControlAgent(parts, logger, o, ctx) (*agent.Agent, error)`，
  测试调**那个**入口 ⇒ 生产调用点与被测入口合一，缺口自然闭合；改动约 5 行 + 调整 T52.26 的取回调方式）。

### 观察备案（非缺陷）

**F-4 · 修复后 agent 的 ctx 确定 = 原始 ctx ⇒ 生产环境 SIGTERM 时 agent 协程不会被取消**
- `cmd/gateway/main.go:478` 取的是 `runServe` 的**入参 ctx**（生产里来自 `context.Background()`，永不取消），
  而 `:499` 的 signal 派生 ctx 是它的**子** ⇒ 取消子不会取消父。
- 这是 **brief §4④ / 方案明文接受**的行为（「进程会退出、协程随之消失 ⇒ 可以接受」），
  本轮只是把它从「随机」变成「确定」⇒ **不是本轮引入的问题，也不算缺陷**。
- 备案一句即可：优雅关期间 agent 可能还会发一次心跳、也可能改一次内存里的两个参数（`Limiter.SetConfig` /
  `Loader.SetConcurrency` 各自有锁 ⇒ 无害）。

---

## 3. 三处特别表态

### 3.1 P52-M17 无法自证 ⇒ 「如实记录」这个做法 **成立**，且**不应**用源码级断言来补

- **做法本身正确且是方案钦定的**：brief §4（P52-M17 处置）与 **方案 §6.4**（`plan:1053-1059`）都逐字写着
  「数据竞争没有『红』的用例 ⇒ 靠代码审查 ⇒ 报告里如实写『本条无法自证』⇒ **不许编一条假的红用例、不许假装跑过 `-race`**」。
  实现者完全照做，**并且多做了一步**：把这条变异**真的打上去**、跑完整仓，贴出「ok 包数 = 30 / FAIL 数 = 0」
  ⇒ 这是**证明了「没有可用的红用例」**，而不是口头宣称「我写不出来」。报告里还贴了 `-race` 的真实报错
  （`cgo: C compiler "gcc" not found`）⇒ **没有假装跑过 `-race`**。
- **我独立复核了「结构上确实没有红用例」这个结论**（不靠实现者的说法）：
  - 在测试里，`runServe` 的入参 ctx 与 `:499` 派生的 ctx **取消时机完全相同**
    （测试 `cancel()` 的是外层 ctx ⇒ 子 ctx 一并取消）⇒ 两种写法下 agent 的生命周期**可观测行为一致**
    ⇒ 任何用例都区分不出来；
  - 在生产里，两者只在 SIGTERM 那一刻才有差别，且是**时序相关**（取决于协程何时读到变量）⇒ 同样不可确定性断言。
  ⇒ **「无法自证」是结构事实，不是借口。**
- **不建议补源码级断言**（例如「grep `main.go` 里必须有 `a.Run(agentCtx)`」）：
  它钉的是**源码文本**而不是行为 ⇒ 一次重命名/改写就误红、一次「改回 `a.Run(ctx)` 但保留注释」就误绿
  ⇒ **脆弱且零行为价值**。真正的工具是 race detector。
- **建议协调方做的（替代「补断言」）**：
  1. **把 M651 的处置范围扩到 `./cmd/gateway/...`** —— 现在 `docs/orchestration/deferred-minors.md:9076` 的 M651
     只写了 `go test -race ./internal/control/...`（Task 2 的范围），而**方案 §6.4 要求的是
     `go test -race ./cmd/gateway/... ./internal/control/...`** ⇒ 这一条**已登记但范围不全**，需要协调方补一行
     （`deferred-minors.md` 在本轮的「不许碰」清单里 ⇒ 只能由协调方改）。
  2. 在**任何有 gcc 的机器**（CI / Docker / 开发机）上补跑一次 `go test -race ./cmd/gateway/... ./internal/control/... -count=1`，
     并把结果贴进 P5-2 卡片的收口记录 ⇒ **这是本条唯一的正确闭合方式**。
  3. **不要**因为「本机跑不了」就把 I-1 记成「未修复」—— 我已用代码审计判定它**已修复**（§1 的 ctx 审计表）。

### 3.2 顾虑 #3（`runServe` 里那行只有编译保障）⇒ **成立，但可接受，不必进下一轮必修**

- **事实成立**（见 F-3）：T52.26 测的是 `controlAgentConfig` 这个**函数**，不是 `runServe` 里那次**调用**。
- **为什么可接受**：
  1. 调用点只有**一行**（`cmd/gateway/main.go:468`），且函数自身的注释里已经写了红线
     「**回调体不许在 runServe 里另写一份**」（`cmd/gateway/main.go:665-667`）⇒ 违规会被 code review 直接看见；
  2. 这个缺口的**爆炸半径小且吵闹**：真发生了就是「网关不再应用下发的配置」⇒ 主控看 `config_version` 不动、
     运维立刻发现，**不是静默劣化**；
  3. 真正闭合它需要**用真 `runServe` + 真主控**跑一遍热生效（≈ 把 T52.19 的机器搬到生产路径上），
     成本明显高于它挡住的洞（而那个洞已经被 T52.26 堵掉 95%）。
- **建议**：登记为 deferred minor，并附闭合路径（抽 `startControlAgent(...)` 具名入口，测试调那个入口），
  等真要动 `runServe` 的装配结构时一并做。

### 3.3 顾虑 #4（T52.27 依赖 `DefaultPerKeyBurst == MaxImages == 10`）⇒ **担心成立，但有一行解法 ⇒ 可当场消除**

- 担心成立：`DefaultPerKeyBurst` 改成 20 ⇒ 硬编码的 11 次全部放行 ⇒ 用例**恒绿、失去牙**（且是**静默**失效）。
- **解法就在手边**：`gateway.DefaultPerKeyBurst` 是**导出常量**（`internal/gateway/limiter.go:21`），
  `cmd/gateway/main_test.go` 已 import `gptrgtry/internal/gateway` ⇒ 把
  `for i := 0; i < 11; i++` 改成 `for i := 0; i < gateway.DefaultPerKeyBurst+1; i++` 即可
  ⇒ **默认值变了这条用例自动跟上、不会失去牙**（桶容量跟着常量走 ⇒ 第 N+1 次必被拒）。
- ⇒ 建议协调方把这一行纳入下一轮（或直接并进 deferred-minors 的 F-1，一行改动）。

---

## 4. 规格符合性核对（brief §6 允许改动清单 / §5 六条 Minor 不许改 / 方案订正）

- **改动文件**：diff stat = `cmd/gateway/main.go`、`cmd/gateway/main_test.go`、新建 `docs/orchestration/reports/P5-2-task3-fix1-report.md`、
  `docs/orchestration/reports/P5-2-task3-report.md`（勘误）—— **正好 4 个，全在 brief §6 清单内** ✓。
- **禁改清单**：`internal/gateway/**`、`internal/control/**`、`internal/pool/**`、`cmd/gateway/worker_test.go`、
  `cmd/control/**`、`config/**`、`docs/orchestration/deferred-minors.md`、`docs/superpowers/plans/**` 等
  ⇒ **零改动** ✓（diff 里没有它们）。
- **`applyControlConfig` / `limiterConfigFrom` 一个字没改**（brief §2.2 的硬要求）✓
  —— diff 的 hunk 只在它们**前面**插入了新函数，函数体本身未出现在 diff 里。
- **六条 Minor 一条都没改**（brief §5）✓ —— `main_test.go` 的 diff **纯增量**（只有两个新用例），
  既有断言/辅助一字未动。
- **方案一致性**：brief §2.1/§2.2 的两个代码块与**订正后**方案 §3.8（plan:807-821 / plan:836+）**逐字一致**，
  交付代码与二者**逐字一致** ⇒ 不存在「按旧方案判偏离」的问题 ✓。
- **全局约束**：无真实凭据（只有占位 `test-control-secret` / `node-test-1`）；新增用例**全离线**
  （只碰内存里的 `parts.Limiter` / `parts.Loader`，不发任何网络请求）；**无裸 `time.Sleep`**；
  注释中文、说「为什么」；错误文本不含凭据；索引版 `gofmt -d` 两个改动文件**全空**（我实测）✓。

### 上一轮报告的 sha1 勘误（M-4）—— **改对了，且改动范围合规**

- **数值正确**：`git show f82541e:cmd/gateway/main.go | sha1sum` = **`1532711c62e0af53768c5640ea2d3c1afafcb7ac`**
  ⇒ 与勘误后写入的值**完全一致**（勘误指向的正是上一轮交付 `f82541e` 的那个文件）✓。
- **改动范围合规**：`git diff --numstat 8d83eed..d0ddc60 -- docs/orchestration/reports/P5-2-task3-report.md`
  = **7 insertions / 6 deletions** ⇒ 3 处 §4.2/4.3/4.4 的 sha1 行 + §4.5 汇总表的 3 格 + 1 行勘误说明，
  **其余一个字都没动** ✓（与 fix1 报告 §6 的自述一致）。
- **勘误说明写得对**：新增的那一行明确指出「M9/M10/M11 那三处写错了（原写 a35b7633…6328）⇒ 正确值是 1532711c…」✓
  —— 没有把错误痕迹抹掉，而是留了痕迹 ✓。

---

## 5. 需要协调方裁决的项

1. **M651 的处置范围要补一行**：`docs/orchestration/deferred-minors.md:9076` 的 M651 现在只写
   `go test -race ./internal/control/...`；方案 §6.4 要求的是
   `go test -race ./cmd/gateway/... ./internal/control/...` ⇒ **I-1 的工具背书要靠这一条闭合**，
   请协调方把范围补上（该文件在本轮禁改清单里 ⇒ 只能协调方改）。
2. **F-1（一行加固）**：T52.27 的 `11` → `gateway.DefaultPerKeyBurst+1`。
   建议**下一轮一并带上**（或并进 deferred-minors 时注明「一行可改」）。
3. **F-3（残余缺口）**：登记为 deferred minor，附闭合路径（抽 `startControlAgent` 具名入口）。
   **我的意见：不必为此再开一轮修复**（爆炸半径小且吵闹、红线已在注释里）。
4. **F-2（可选加固）**：T52.26 的 `Rate: 2` → `0.001`，消掉 0.5s 补令牌窗口。
5. **上一轮遗留的 C-1（协议「0 ⇒ 不限流」在混合情况下不成立）** —— **本轮未处理，也不在本轮范围**
   （`internal/control/config.go` 在禁改清单内）⇒ 仍挂在协调方手上，等上一轮复评 §3 的裁决。

---

## 6. 我实际做的检查

- 读了四份输入：fix1 brief、fix1 报告、评审 diff 包（全文）、订正后的方案
  `docs/superpowers/plans/2026-12-04-p5-2-config-pushdown.md` 的 §3.8（plan:807-845）与 §十 第八轮（plan:1432-1436）
  与 §6.4（plan:1050-1060）—— 用**订正后的方案**判定，未按旧方案判偏离。
- **逐字比对**：`controlAgentConfig`（`main.go:662-697`）与 agent 块（`main.go:465-485`）对照 brief §2.1/§2.2
  与 plan §3.8 ⇒ 一致。
- **`ctx` 全量审计**：`grep -n "ctx" cmd/gateway/main.go`（12 处命中，逐个归类：入参 / 按值传参 / 按值拷贝 / 唯一写点 / 主协程读）
  ⇒ 确认 `runServe` 内**再无 goroutine 捕获 `ctx` 变量** ⇒ 竞争消除（§1 的表）。
- **对照 worker**：`cmd/gateway/worker.go:216-227` 确认 `workerCtx, cancel := context.WithCancel(ctx)` 是既有正确写法。
- **行号核对**：报告引用的 `main.go:478/481/499/468`、`main_test.go:1257/1284/1299/1318`、
  `controlAgentConfig` 的 662-697、`applyControlConfig` 708、`limiterConfigFrom` 723 —— **全部命中**（报告行号准确）。
- **sha1 三处独立核对**：
  `git show f82541e:cmd/gateway/main.go | sha1sum` = `1532711c…cb7ac`（勘误写的值 ✓）；
  `sha1sum cmd/gateway/main.go` = `342193fd…fab42`（fix1 报告的变异基线 ✓）；
  `git diff --numstat` 确认勘误只有 7/6 行 ✓。
- **格式**：`git show :cmd/gateway/main.go | gofmt -d` 与 `git show :cmd/gateway/main_test.go | gofmt -d` ⇒ **各 0 行**（只读）。
- **聚焦跑了一条测试命令**（只跑本轮两条新用例，不是整套）：
  `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go test ./cmd/gateway/ -count=1 -run 'TestControlAgentConfigAppliesConcurrencyAndLimits|TestGatewayStartsUnlimited' -v`
  ⇒ **2/2 PASS**（0.06s / 0.05s）。
- **没有做**：没有跑 `-race`（本机无 gcc）、没有跑整套（协调方已跑：30 包全绿 / 0 FAIL）、
  没有重跑 P52-M15/M16/M17（协调方已独立复跑 M15/M16；M17 需要改文件，超出只读范围 ⇒ 我用代码审计代替）、
  **没有改动任何源文件**（本轮唯一的写操作是新建本复评报告并按协调方要求提交）。
