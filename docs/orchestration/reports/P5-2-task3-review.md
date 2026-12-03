# P5-2 Task 3 评审报告 —— 规格 ✅ / 质量 需修改（0 Critical / 3 Important / 6 Minor）

> ⚠️ **本文件由协调方代为落盘。**
> 原评审者 `ac6728c09d20bee57`（opus）**只把结论交回了会话，没有写报告文件**
> ⇒ 评审记录会断在「只有 transcript、没有档案」⇒ 违反「所有任务都有据可循，都要落盘入档」。
> ⇒ **协调方按评审者交回的结论原样落盘**（**不添不加、不改判**）；
> 原始交付在 `docs/orchestration/reports/P5-2-task3-fix1-review.md`（修复轮复评）里可对照。
>
> **评审者**：`ac6728c09d20bee57`（opus） · **Fix base**：`c63e41e` · **Head**：`f82541e`
> **diff 文件**：`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/review-c63e41e..f82541e.diff`
> **brief**：`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-3-brief.md`
> **实现者报告**：`docs/orchestration/reports/P5-2-task3-report.md`

---

## 0. 结论摘要

- **规格符合性：✅** —— brief §7 的 6 个文件不多不少；§3 的 10 个代码块 7 个逐字、3 个的出入**恰好**落在 §4 授权的 8 处之内（无越权、无漏改）；T52.17~T52.22 六条齐全且位置正确；P52-M8~M11 四条锚点唯一、只红指定用例；§8 全局约束逐条满足。
- **任务质量：需修改** —— 无 Critical；**3 条 Important**：① 新引入的 `ctx` 数据竞争 ② 生产接线零覆盖 ③ 「启动时装 Unlimited 限流器」这条 brief §2 的结果没被任何用例钉住。
- **统计：Critical 0 条 / Important 3 条 / Minor 6 条**，另加 §3 的 1 条待裁决项。

---

## 1. 规格符合性（逐条核对）

**① 允许改动的文件清单（brief §7）—— ✅ 无越界、无漏改**
- diff stat 只有 6 个文件：`cmd/gateway/main.go`、`cmd/gateway/main_test.go`、`cmd/gateway/worker_test.go`、`internal/gateway/limiter.go`、`internal/gateway/limiter_test.go` + 新建报告 `docs/orchestration/reports/P5-2-task3-report.md`。
- 禁改清单逐项核对为零改动：`internal/control/**`、`internal/control/agent/**`、`internal/pool/**`（含 `loader.go`）、`internal/gateway/` 其余文件、`cmd/control/**`、`cmd/gateway/` 其余文件、`config/**`、`docs/gateway-ops.md`、`docs/superpowers/plans/**`。
- `cmd/gateway/worker_test.go` 的 hunk 只有一处（`buildServer` 调用点）⇒ 符合「只许改调用点，一个字都不许多改」。

**② 参考实现（brief §3.1~§3.2）—— ✅ 7 处逐字、3 处出入全部落在 §4 授权内**
- `internal/gateway/limiter.go:63-72`（`Unlimited` 字段+注释）、`:153-160`（`validate()` 首行放行）、`:187-190`（`Allow` 短路）—— 与 §3.1 **逐字**。
- `cmd/gateway/main.go:147-158`（options 四字段）、`:311-318`（四个开关）、`:536-548`（`serverParts`）、`:557`（签名改 `(*serverParts, error)`）、`:679`（末尾 return）—— 与 §3.2 **逐字**。
- 3 处「出入」逐条核对（**没有超出授权，也没有漏改**）：
  - 限流器段：**删掉 `var lim *gateway.Limiter`**（§4① 明确授权这个方向）+ 补了「与从前互补 ⇒ 启动行为一模一样」的注释（§4⑥）⇒ 合规。
  - 内嵌 agent 段：补了 `ApplyConfig` 回调里那两条硬约束注释（§4⑤）+ 位置在 `srv := &http.Server{…}` 之前（§4④）+ 新增 import `control` / `agent`（§4③）⇒ 合规。
  - `applyControlConfig` / `limiterConfigFrom`：补了「`SetConcurrency(n<=0)` 视为 1」的注释（§4⑦）；顺序是 `SetConfig` → `SetConcurrency`（§4⑧ / P52-M11 的顺序**没反**）⇒ 合规。
- §4 其余各条：`workerDepsFactory(parts.Pool)` + `Handler: parts.Handler`；`runServe` 其它逻辑（worker 先起、defer 顺序、优雅关）未动 ⇒ 合规。

**③ 用例表 T52.17~T52.22 六条 —— ✅ 全在**
- T52.17（`limiter_test.go:519`）、T52.18（`main_test.go:942`）、T52.19（`main_test.go:966`，端到端：真主控 + 真 agent + 真 `buildServer`，并发按**比例**断言、没写死倍数）、T52.20（`main_test.go:1077`）、T52.21（`main_test.go:1137`，密钥不进错误文本/请求体/日志）、T52.22（`main_test.go:1214`）。
- §5.2 的 4 个 `buildServer` 调用点全部改到位。

**④ 变异自证 P52-M8~M11 —— ✅ 锚点唯一、只红指定用例**
- 锚点唯一性逐条复核通过（三行块 / `cfg.Unlimited = true` / `SetConcurrency` 两行块等，命中数 = 1 可信）。
- 报告引用的失败行号逐个核过，**全部对得上**。

**⑤ 全局约束（brief §8）—— ✅ 逐条满足**
- 凭据：改动文件里只有占位串 `test-control-secret` / `node-test-1` / `ops@example.invalid` / `placeholder-access-token`；正则扫 5 个改动文件，**无邮箱/token/口令形态**。
- 离线：新增用例只用 `httptest.NewServer` + 本地 `127.0.0.1:0`。
- 无第三方依赖（新增 import 只有 `fmt`、`sync/atomic`）。
- 注释中文、说「为什么」；错误文本不回显凭据。
- 新增测试代码里**没有裸 `time.Sleep`**。
- 格式：索引版 `git show :<file> | gofmt -d` 对 5 个改动文件**全空**。

---

## 2. 任务质量（findings）

### I-1 · 新引入的 `ctx` 数据竞争（且 brief §4④ 想要的语义没有被可靠实现）

- `cmd/gateway/main.go:499-504` 的 `go func() { ... a.Run(ctx) ... }()` **捕获的是变量 `ctx` 本身**；
  `cmd/gateway/main.go:519` 的 `ctx, stop := signal.NotifyContext(ctx, ...)` 位于函数体最外层作用域
  ⇒ `:=` **复用并重新赋值同一个 `ctx` 变量** ⇒ 主协程写、agent 协程读，**无 happens-before** ⇒ data race。
- 后果不止「理论上的竞争」：agent 到底拿到原始 ctx 还是信号派生 ctx **变成不确定** ⇒ brief §4④ 的语义没有可靠实现。
- 修法（**不动 `runServe` 的结构**）：把值先取出来再进协程 —— `agentCtx := ctx`。

### I-2 · 生产接线（`runServe` 内嵌 agent 的 `ApplyConfig` 回调体）零覆盖

- T52.19 **自建 agent**（`main_test.go:999-1021`），回调体是自己写的 `return applyControlConfig(parts, c)`
  ⇒ 它测的是 `applyControlConfig`，**不是** `main.go:488-494` 里那个回调。
- ⇒ 变异「把 `main.go:488-494` 的回调体改成 `return nil`」⇒ **六条用例全绿**。
- 补法：让测试驱动**生产接线真正会用的那个回调**。

### I-3 · 「启动时装的是 `Unlimited` 限流器」这条 brief §2 的结果没有被任何用例钉住

- `cmd/gateway/main.go:622` 的 `Unlimited: o.rate <= 0 && o.globalRate <= 0` 是
  「没给速率 ⇒ 行为与从前完全一致」这条承诺的**唯一实现点**，但**没有任何用例断言启动时它是 `Unlimited`**。
- ⇒ 变异「把判定写反 / 恒 false」⇒ 启动时装一个**有限流**限流器（每调用方 1.0/秒、全局 5.0/秒）
  ⇒ 产品行为从「不限流」变成「默默限速」—— 正是本卡承诺要避免的回归。

### Minor（6 条 ⇒ `deferred-minors.md` M658~M663）

- **M-1**：T52.19 的全局桶令牌预算只剩 5 个的余量（45/50）⇒ 将来容易误红。
- **M-2**：T52.19 里「全局速率」这个下发维度实际不可观测（`global_rate=0.001` 而用例只跑 0.2s）。
- **M-3**：T52.19 末尾的 agent 错误检查是「瞬时快照」。
- **M-4**：本报告（实现者报告）里 `cmd/gateway/main.go` 的 sha1 与交付文件对不上 ⇒ **已在 Task 3 修复轮 1/5 勘误**。
- **M-5**：节点上报给主控的地址是「配置值」而不是「实际监听地址」。
- **M-6**：T52.20 对「不限流规则变化」的覆盖偏弱 ⇒ **已由修复轮的 T52.27 补上**。

---

## 3. 需要协调方裁决的条目

### C-1 · 「协议注释说的『0 ⇒ 不限流』在混合情况下不成立」

- **事实**：`internal/control/config.go:14`（`Rate`：「每个调用方每秒的令牌数。**0 ⇒ 不限流**」）、`:18`（`GlobalRate`：「全网关每秒的令牌数。**0 ⇒ 不限流**」）；
  `cmd/gateway/main.go:706-717`（`limiterConfigFrom`）**只在 `c.Rate <= 0 && c.GlobalRate <= 0`（两个都是 0）时**才置 `Unlimited`；
  `internal/gateway/limiter.go:128-148`（`withDefaults`）任一维 `<= 0` ⇒ **填成默认值**（`PerKeyRate=1.0` / `GlobalRate=5.0`）。
  ⇒ 混合情况下 `{"rate":0,"global_rate":3}` ⇒ **每调用方被静默限到 1.0 张/秒**；
  `{"rate":2,"global_rate":0}` ⇒ **全网关被静默限到 5.0 张/秒**（这个方向更危险：下发者以为「不限全局」，实际全网关被限速 ⇒ 线上会出现来源不明的 429）。
- **不是本任务引入的**：改本任务之前 `cmd/gateway` 自己的 `-rate` / `-global-rate` 就是同一口径（帮助文本同样写「0 = 不限流」）⇒ **产品既有语义**。
- **方案 D7 把 `Unlimited` 设计成二元状态** ⇒ 方案**没有设计「单维不限流」**。
- **评审者的判断**：作为**本任务的代码缺陷不成立**；作为**协议/文档缺陷成立且是 Important**（字段注释是对运维的承诺，与实现不符）。
- **建议**：**不在本卡改**（`internal/control/config.go` 是 Task 1 的产物，不在本卡清单内）⇒ 记 follow-up，二选一：
  **(a) 改注释对齐现状**（最小、最安全）；**(b)** 若产品语义本应是「单维不限流」⇒ 给 `gateway.LimiterConfig` 增加两个独立的 unlimited 标志并改 `withDefaults` ⇒ **设计变更，另开卡**。
- **同族一条**：`internal/control/config.go:16` 说 `Burst`「0 ⇒ 用节点自己的默认值」，
  但 `limiterConfigFrom` 把 0 原样传下去 ⇒ `withDefaults` 填成硬编码的 `DefaultPerKeyBurst`(=10)
  ⇒ 节点的**本地 `-burst` 值被主控的一条「0」悄悄顶掉**。

---

## 4. 评审者实际做的检查

- 读了四份材料：brief、实现者报告、评审 diff，并交叉核对了 `internal/control/config.go`、`internal/control/agent/agent.go`、`internal/control/master/{config,registry,server}.go`、`internal/gateway/limiter.go`、`internal/pool/loader.go`、`internal/cliconf/cliconf.go`。
- **sha1 复核**：`sha1sum` 与 `git show :<file> | sha1sum` 双路核对 `internal/gateway/limiter.go`（= `9cdf0233…`，与报告一致）与 `cmd/gateway/main.go`（= `1532711c…`，**与报告的 `a35b7633…` 不一致** ⇒ M-4）；另试了 CRLF 假设，不匹配 ⇒ 排除换行符差异。
- **报告行号复核**：`limiter_test.go:539`、`main_test.go:945 / 1038 / 1244` 逐个定位，全部命中报告所指的断言行。
- **格式**：`git show :<file> | gofmt -d` 对 5 个改动文件 → 全部 0 行输出（只读，未做任何 `-w`）。
- **凭据扫描**：对 5 个改动文件跑邮箱 / `sk-` / `eyJ` / `password` 形态正则 → 0 命中。
- **聚焦跑了一条测试命令**（只跑 6 条新用例）：
  `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go test ./cmd/gateway/ ./internal/gateway/ -count=1 -run '…' -v` → **6/6 PASS**。
  **理由**：核实 T52.19 在当前 checkout 上稳定通过、报告引用的输出不是编的。
  **没跑整套**（协调方已跑过 30 包全绿），**没用 `-race`**（本机无 gcc）。
- **静态推演**（未跑代码）：I-1 的 `ctx` 捕获/重赋值竞争；I-3 的「`:622` 判定写反 ⇒ 六条用例仍绿」；M-1 的全局桶 45/50 令牌账。
- **工作区状态**：**没有改动任何文件、没有跑任何 git 写操作、没有新建文件**。

---

## 5. 协调方的处置（落档）

- 三条 Important **全部进修复轮 1/5**（见方案 §十 第八轮）；
  ⚠️ 其中 **I-1、I-2 的根因在方案 §3.8 的参考实现里** ⇒ **先订正方案（commit `62fccef`）、再派修复轮**。
- 6 条 Minor ⇒ `deferred-minors.md` **M658~M663**。
- **C-1 交用户拍板**（协调方建议 (a) 改注释对齐现状）。
- 修复轮结果：**`d0ddc60`** ⇒ 协调方独立验收通过 ⇒ 范围复评 **规格 ✅ / 质量 Approved / 0 Critical / 0 Important**
  ⇒ **Task 3 收口** ⇒ **P5-2 整卡收口**。
