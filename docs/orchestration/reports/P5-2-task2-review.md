# P5-2 Task 2 评审报告 —— 节点侧接收与版本比较（`internal/control/agent`）

> 评审对象：提交 `b476976`（BASE = `ae2fc48`）
> 任务书：`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-2-brief.md`
> 卡片 / 方案（第六次订正）：`docs/orchestration/tasks/P5-2.md` · `docs/superpowers/plans/2026-12-04-p5-2-config-pushdown.md`
> 实现者报告：`docs/orchestration/reports/P5-2-task2-report.md`
> 评审日期：2026-12-04

---

## 0. 结论摘要（先落盘）

| 闸门 | 结论 |
|---|---|
| **规格符合性** | **✅ 通过** —— 实现与 brief + 方案 §3.5 **逐字一致**；T52.10~T52.16 + T52.24 全部有牙；五条变异自证齐备 |
| **代码质量** | **需修改** —— **Critical 0 / Important 1 / Minor 2** |

**一句话**：功能、用例、变异、方案一致性全部达标；**唯一的 Important 是并发**
—— `applySnapshot` 的「比版本 → 应用 → 记版本」不是原子的，
并发调用 `Register`/`Heartbeat`（**文档明确承诺并发安全**）会把**旧配置也应用掉**，
节点于是「跑着旧配置、却报着新版本」——**正是这张卡要消灭的那种静默故障**。
该实现是 brief 参考实现的**逐字照抄** ⇒ 属**方案缺口**，判「**方案要订正**」。

---

## 1. 闸门一 · 规格符合性 —— ✅

### 1.1 允许改动清单 —— ✅ 无越界

`git diff --name-only ae2fc48..b476976` = 3 个文件：

```
internal/control/agent/agent.go
internal/control/agent/agent_test.go
docs/orchestration/reports/P5-2-task2-report.md      （新建）
```

⚠️ brief §7 的「不许碰」清单逐项核对：`internal/control/{config.go,config_test.go,protocol.go}`、
`internal/control/master/**`、`internal/gateway/**`、`cmd/gateway/**`、`cmd/control/**`、
`internal/pool/**`、`config/**`、`docs/orchestration/tasks/**`、
`docs/orchestration/deferred-minors.md`、`docs/superpowers/plans/**`
—— **一个都没出现在 diff 里**。
（`internal/control/config.go` 只在 P52-M4 变异期间被临时改过，跑完已还原，
sha1 `dd2e050db694549e0f921502f87f0956af90a6ba` 与变异前一致 ⇒ 未进提交。）

### 1.2 与参考实现（方案 §3.5）的一致性 —— ✅ 逐字

我把方案 §3.5 的 **7 个 go 代码块**逐个拿去和交付的 `agent.go` 做「逐字包含」判定：

```
3.5 go blocks = 7
  block 1..7 verbatim-in-agent.go: True True True True True True True
```

⇒ **方案 §3.5 与交付逐字一致**（含协调方第六轮订正补的那两处注释）。
实现者的顾虑 §7.2（`metrics` 首行注释已失真）**已由协调方在方案第六轮订正里闭环**，
交付代码不需要再动 —— 这条顾虑**不再成立**。

### 1.3 用例表 —— ✅ T52.10~T52.16 + T52.24 全部有牙

| 用例 | 测试（`file:line`） | 断言要点 |
|---|---|---|
| T52.10 | `agent_test.go:975` | 回调被调 **1** 次；拿到的是**整份** `NodeConfig`（全等比较）；本地版本 = 3 |
| T52.11 | `agent_test.go:1014` | 先 v5 再 v3 ⇒ 回调**只 1 次**、最后拿到的是 v5、本地版本仍 5 |
| T52.12 | `agent_test.go:1055` | 同一版本下发 3 次 ⇒ 回调**只 1 次**（幂等）、版本 = 5 |
| T52.13 | `agent_test.go:1089`（2 个子测试） | ① 无版本时收 v0 ⇒ 回调 **0** 次；② 已有 v5 后收 v0（**载荷非空**）⇒ 回调仍 **1** 次、版本仍 5 |
| T52.14 | `agent_test.go:1159` | ① `OnError` 被调 1 次；② 版本仍 **0**；③ 错误文本**不含密钥**；④ **第 2 次心跳会重试**（回调累计 2 次） |
| **T52.24**（实现者称 T52.14b） | `agent_test.go:1213` | 没有 `ApplyConfig` ⇒ 版本仍 0，且 `metrics()["config_version"] == 0` |
| T52.15 | `agent_test.go:1242` | **全程走 `Run`**：注册 v5 ⇒ 心跳 **404** ⇒ 重新注册 ⇒ 主控给**更小**的 v1。断言注册次数 = 2、**第二次 apply 在 register#2 之后**、回调共 2 次且最后拿到 v1、版本 = **1** |
| T52.16 | `agent_test.go:1322` | ① `config_version == 7`；② 业务指标 `busy` 原样带上；③ **调用方的 map 里不许多出 `config_version`**；④ **返回的是新 map**；⑤ **第 2 次心跳的请求体里真的带着 `config_version=7`** |
| T52.16b | `agent_test.go:1382` | `Metrics == nil` ⇒ `metrics()` **非 nil**、**只有** `config_version` 一个键 |

⚠️ **没有恒真断言、没有「只断言不报错」**；断言全是显式比较（次数 / 版本号 / 全等比较 / map 键集合）。

### 1.4 硬要求（brief §6）—— 逐条

| # | 硬要求 | 核对结果 |
|---|---|---|
| 1 | **「404 ⇒ 本地版本归零」必须在「重新注册」之前** | ✅ `agent.go:233` 的 `resetConfigVersion()` 在 `registered = false` **之前**；下一轮迭代才 `Register`。**我另做探针验证了这条真的有牙**（见 §2.1） |
| 2 | 应用配置是**整体替换**，不许合并 | ✅ `ApplyConfig(s.Config)` 交出**整份**快照，agent 侧零合并逻辑（合并是 Task 3 的事） |
| 3 | 语义越界只能在节点侧拒；**不许 import `internal/gateway`**；**不许加语义校验** | ✅ import 块只有 `gptrgtry/internal/control`；`applySnapshot` 只做版本比较 + 交出整份配置，**零语义判断** |
| 4 | `config_version` 必须能被主控看见；**没有回调就不许记版本** | ✅ `ApplyConfig == nil` 分支直接 `return`，**不记版本**；`metrics()` 恒带 `config_version` |
| 5 | **不许污染调用方的 map** | ✅ `metrics()` 先 `make` 一张新 map 再逐键拷贝 |
| 6 | `configVersion` 由 `mu` 保护 | ⚠️ **数据竞争层面成立**（所有读写都走 `currentConfigVersion`/`setConfigVersion`/`resetConfigVersion`），**但「比版本→应用→记版本」不是原子的** ⇒ 见 §3.2 **I-1** |

### 1.5 全局约束 —— ✅

| 约束 | 核对结果 |
|---|---|
| 真实凭据只走环境变量/命令行 | ✅ diff 新增行扫 `password\|token=\|secret=\|cookie\|@outlook\|@qq\|sk-` **零命中**（唯一命中是报告里的一行任务书路径） |
| 测试全部离线 | ✅ 全部 `httptest` 假服务器，**零真实域名** |
| 不许引第三方依赖 | ✅ `go.mod` / `go.sum` 未动 |
| 注释与文档用中文 | ✅ |
| **错误信息里不回显凭据** | ✅ `applySnapshot` 只包回调的 err；`post` 的既有「不回显响应体/密钥」没被破坏；T52.14 断言错误文本不含 `testSecret` |
| 测试里不许裸 `time.Sleep` | ✅ 新增行零 `time.Sleep`（用 `Config.Wait` 注入点 + 哨兵错误 `errStop`） |
| 索引版 gofmt | ✅ `git show :<file> \| gofmt -d` 两个文件**全空** |
| `Co-Authored-By` 尾行 | ✅ |
| 报告契约（状态/文件/用例表/变异/真实输出/顾虑） | ✅ 六项齐全；⚠️ **行号我逐条核过，9 个测试函数 + agent.go 的 8 处引用全部准确**（brief §9 特别提醒过这件事，实现者这次做对了）；**包数写的 30 个，实测也是 30 个** ✅ |

---

## 2. 我自己做的验证

### 2.1 探针 A · T52.15 的**顺序**真的有牙吗（不是只测「reset 存在」）

我把 `resetConfigVersion()` 从 404 分支**挪到「重新注册之后」**（`registered = true` 之前）：

```bash
$ go test ./internal/control/agent/ -count=1 -run 'TestAgentResetsConfigVersionOn404' -v
=== RUN   TestAgentResetsConfigVersionOn404
    agent_test.go:1314: 本地配置版本 = 0, 期望 1(404 之后归零,再接受主控的新版本)
                 (事件序列=[register#1 apply heartbeat#1 register#2 apply heartbeat#2])
--- FAIL: TestAgentResetsConfigVersionOn404 (0.01s)
```

⇒ **真红**，且红在**顺序**上（版本最终是 0 而不是 1）⇒ T52.15 不只是测「reset 那一行在不在」，
它**真的守住了「归零必须早于重新注册」**。还原后 sha1 `d224d45b16534a2905400a9e5b8efa3114924938` ✅。

（⇒ M653 记的「T52.15 用事件序列间接断言、不直接观测归零瞬间」这个顾虑，
**结论上仍然成立**，但「守不住」的担心可以排除。）

### 2.2 探针 B · **并发**下的版本比较（详见 §3.2 I-1）

探针（仓库外写的临时测试，跑完已删）：假主控第 1 次心跳给 **v6**、第 2 次给 **v5**（乱序的旧配置）。

**串行**跑两次心跳（对照）：

```
串行:ApplyConfig 被调 1 次,依次 = [{Concurrency:6 …}],本地版本 = 6
```

⇒ 正确：旧配置被拒 ✅。

**并发**跑两次心跳（回调里做栅栏，逼两个 `applySnapshot` 同时在飞）：

```
ApplyConfig 被调 2 次,依次 = [{Concurrency:6 …} {Concurrency:5 …}]
本地记录的配置版本 = 6
最后一次生效的配置 = {Concurrency:5 …}, 而本地版本记的是 6 ⇒ 两者可能对不上
```

⇒ ❌ **旧配置（v5）被应用了，而且生效在最后**；
**节点实际跑着 v5，却向主控报 version=6**。

### 2.3 探针 C · 仓库外小程序：确认 `dec.More` 之类的边界不是本任务的问题

不适用（本任务不改 JSON 解码）。

### 2.4 全仓验收（剥掉 `OPENAI_*`）

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
BUILD_OK
VET_OK
ok 包数 = 30        （FAIL 数 = 0）
```

⚠️ 附带核了一条**环境变量卫生**：实现者用的命令是
`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL`，
与 brief 的规范命令（4 个变量）**不完全一致**。我查了仓库：
`OPENAI_SESSION_TOKEN` / `OPENAI_ACCOUNT_ID` **全仓没有任何代码读**；
真正危险的 `OPENAI_REFRESH_TOKEN` / `OPENAI_PASSWORD` / `OPENAI_TOTP_SECRET` 等
由 `cmd/regtest` 自己的 `clearNetworkEnv`（`cmd/regtest/main_test.go:670-680`）
在每个测试里 `t.Setenv(key, "")` 清掉 ⇒ **不存在把运营的号轮换掉的风险**。
⇒ **不构成 finding**（brief 的规范命令漏掉了真正危险的那几个，反而是这条更该补进规范命令）。

### 2.5 未能完成的验证（如实记录）

- `go test -race` —— 本机无 gcc / cgo 不可用（已在 M651 记录）。
  ⇒ 并发正确性**只过了代码审查 + 我上面那条确定性探针**（探针 B 用栅栏把竞态逼成了必现，
  不依赖 race detector）。

---

## 3. 质量（闸门二）

### 3.1 Critical —— 0 条

没有功能错、安全问题、数据损坏、必然 panic/deadlock。
- `applySnapshot` 的 nil / version=0 / 版本比较三道守卫都在；
- `post` 的既有凭据卫生没被破坏；
- `metrics()` 不污染调用方的 map；
- 回调**在锁外**调用 ⇒ 没有「回调回调进 agent ⇒ 死锁」的现网风险。

### 3.2 Important —— 1 条

---

#### **I-1 · Important · `applySnapshot` 的「比版本 → 应用 → 记版本」不是原子的 ⇒ 并发下旧配置会被应用掉**

- **位置**：`internal/control/agent/agent.go:298-315`（`applySnapshot`）、
  `internal/control/agent/agent.go:84-86`（`Agent` 的并发承诺注释）
- **性质判定**：⚠️ **实现是 brief §3.3 / 方案 §3.5 参考实现的逐字照抄**
  ⇒ 按评审口径**不判实现有罪**，判「**方案要订正**」。
- **事实**：
  ```go
  func (a *Agent) applySnapshot(s *control.ConfigSnapshot) {
      if s == nil || s.Version == 0 { return }
      if !control.Newer(s.Version, a.currentConfigVersion()) { return }   // ← 读
      if a.cfg.ApplyConfig == nil { return }
      if err := a.cfg.ApplyConfig(s.Config); err != nil { …; return }      // ← 应用(锁外)
      a.setConfigVersion(s.Version)                                       // ← 写
  }
  ```
  **读版本**与**写版本**之间隔着一个**任意的、应用方的回调**，两者**没有在同一把锁里**。
  ⇒ 两个并发的 `applySnapshot` 可以**都**通过版本比较、**都**应用、**再各写各的版本**。
- **具体失败场景（我实测出来的，探针 B）**：
  1. 节点本地版本 = 0；两个 goroutine 并发跑 `Heartbeat`（文档承诺 `Heartbeat` 是并发安全的）。
  2. 主控这次给 **v6**（新），那次给 **v5**（乱序到达的旧配置）。
  3. 两个 `applySnapshot` 都读到 `currentConfigVersion() == 0` ⇒ `Newer(·, 0)` 都为真 ⇒ **两个都应用**。
  4. 实测结果：`ApplyConfig` 被调 **2 次**，**最后生效的是 v5（旧的那份）**，
     而**本地记录的版本是 6**。
  5. ⇒ **节点实际跑着 v5 的并发数/限流规则，却向主控报 `config_version=6`**。
  6. 后果链：① 主控以为 v6 已生效 ⇒ **不会重发 v6** ⇒ 节点**永远跑着旧配置**，
     而且**主控与节点两边都看不出异常**（这正是本卡要消灭的那一类静默故障）；
     ② 主控一旦重启（版本从 1 重来），节点本地版本是 6 ⇒ `Newer(1, 6) == false`
     ⇒ **新主控的配置被彻底拒掉** ⇒ 连「重启后自愈」这条兜底也没了。
- **为什么是 Important 而不是 Minor**：
  ① `Agent` 的文档注释（`agent.go:85-86`）**明确承诺**「导出的 Register / Heartbeat 是并发安全的」，
     而本任务恰恰给这两个方法加了**第三个写**（`configVersion`）——
     这条承诺现在**只做到了一半**（无数据竞争 ≠ 逻辑原子）；
  ② 失败后果是**静默 + 永久**的，且与本卡的核心目标正面冲突；
  ③ 触发条件只是「有人并发调用两个导出方法」——而 API 正在邀请这么做；
  ④ 修复很小。
- **为什么不是 Critical**：仓库内**今天没有任何并发调用者**
  （`grep` 全仓：非测试代码里没有 `agent.Register` / `agent.Heartbeat` 的调用点，
  唯一的驱动是 `Run`，它是**串行**的）⇒ 今天触发不了。
- **建议的修法（方案要订正 + 实现照做）**：**加一把独立的锁把这一串串行化**，
  ⚠️ **必须用独立的锁，不能复用 `a.mu`** ——
  `ApplyConfig` 是**调用方的回调**，它完全可能回调进 agent（例如取 `metrics()`），
  拿着 `a.mu` 调它会**死锁**（`sync.Mutex` 不可重入）：
  ```go
  // applyMu 把「比版本 → 应用 → 记版本」这一串串行化。
  //
  // ⚠️ **必须用独立的锁,不能复用 mu** —— ApplyConfig 是调用方的回调,
  // 它可能回调进 agent(例如取 metrics)⇒ 拿着 mu 调它会死锁。
  applyMu sync.Mutex
  ```
  ```go
  func (a *Agent) applySnapshot(s *control.ConfigSnapshot) {
      if s == nil || s.Version == 0 { return }
      a.applyMu.Lock()
      defer a.applyMu.Unlock()
      if !control.Newer(s.Version, a.currentConfigVersion()) { return }
      …
  }
  ```
  ⚠️ `resetConfigVersion()` 也应当**进同一把 `applyMu`**，
  否则「归零」可能插进「应用」的中间。
  ⚠️ 同时要**补一条并发用例**：两个版本并发到达 ⇒ `ApplyConfig` 只被调 **1** 次
  （且生效的是**较新**的那份）—— 这条用例现在**零护栏**（agent 包里的用例全是串行的）。
- **顺带**：修的时候把 `Agent` 的文档注释一并订正 ——
  「它们只读配置, 只写 session 与 interval」这句**已经过时**（现在还写 `configVersion`）。

### 3.3 Minor —— 2 条（**不进修复轮**）

| # | 位置 | 事实 | 为什么是 Minor | 建议 |
|---|---|---|---|---|
| **m1（新）** | `internal/control/agent/agent.go:84-86` | `Agent` 的文档注释**过时**：「导出的 Register / Heartbeat … 只写 session 与 interval(后者有锁保护)」—— 本任务新增了**第三个写** `configVersion`，注释没跟上；而那句「并发安全」正是 I-1 的承诺来源 | 只是注释；但它会把 I-1 的坑掩盖掉 | 随 I-1 一起订正 |
| **m2（新）** | `internal/control/agent/agent.go:228-236`（`Run` 的 `!registered` 分支） | **注册路径的 404 不清版本** —— `resetConfigVersion()` 只挂在**心跳**的 404 分支（`:233`）。若主控在**注册**端点回 404（当前主控不回；但换了主控 / 节点名对不上 / 代理到别的主控就会），节点会**保留旧版本** ⇒ 主控重启后的 v1 被 `Newer(1, 旧)` 拒掉 ⇒ **又是静默失效** | 触发面窄（当前主控的注册端点只回 200/400/401/403），且那条路径本来就要人介入 | 建议：**任何** `ErrUnknownNode`（注册或心跳）都清版本；或至少在注释里写明「注册路径的 404 不清版本」的取舍 |

**已在 `deferred-minors.md` 里的（我复核过，结论一致，不重复列）**：
M651（本机无 gcc ⇒ `-race` 跑不了）、M652（`metrics()` 永远非 nil ⇒ `omitempty` 失效）、
M653（T52.15 用事件序列间接断言归零顺序 —— 我用探针 A 证明它**仍然守得住顺序**，可降级）。

### 3.4 跨任务提醒（不是本卡的 finding）

- **Task 3 接线时**：`ApplyConfig` 回调**不许**在内部回调进 agent 的 `metrics()` 之类会取 `mu` 的方法，
  否则将来若把 `a.mu` 扩到应用路径上就会死锁（这正是 I-1 建议用独立锁的原因）。
- **Task 3 接线时**：`ApplyConfig` 返回错误 ⇒ 节点保留旧版本、**下次心跳会重试**
  ⇒ 回调必须是**幂等**的（同一个版本可能被反复下发）。
- **`config_version` 指标**：主控侧要能真的看到它（Task 1 的 `NodeInfo.Metrics` 会原样存）
  ⇒ Task 3/运维手册别把「metrics 为空」当判据（M652 已记）。

---

## 4. 给协调方的处置建议

1. **必须处理（Important）**：**I-1** ⇒ 走「**方案订正**」流程
   （方案 §3.5 的 `applySnapshot` 加一把独立的 `applyMu`，`resetConfigVersion` 同锁，
   并补一条并发用例）⇒ 然后由实现者（或 Task 3 顺带）把 `agent.go` 跟上。
   ⚠️ **不要**在 `a.mu` 里调 `ApplyConfig`（会死锁）。
2. **Minor** 2 条（m1 随 I-1 一起改；m2 单列）按流程记进 `docs/orchestration/deferred-minors.md`，
   **不进本轮修复**。
3. **不必返工的部分**：`internal/control/agent/agent.go` 的其余部分（版本比较三道守卫、
   404 归零的时序、`metrics()` 的拷贝语义、`ApplyConfig == nil` 不记版本、
   错误文本不回显凭据）**质量合格**，与方案 §3.5 逐字一致，不需要动。

---

## 5. 评审过程说明（诚实记录）

- 协调方已独立复核过的部分（范围、build/vet、全仓 30 包、gofmt、凭据扫描、
  P52-M4/M5/M6/M7/M13 五条变异、方案 §3.5 逐字一致性）**我没有重复跑耗时检查**，
  只做了独立复核与**另做**的探针。
- 我自己另做的探针（**都不在协调方那 5 条里**）：
  **A** = 把 `resetConfigVersion()` 挪到重新注册之后（T52.15 顺序有没有牙）；
  **B** = 并发心跳的 TOCTOU（用栅栏逼成必现，不依赖 `-race`）+ 串行对照。
- 改坏实现后**用仓库外 pristine 副本**（`/tmp/pristine_t2`）`cp` 回去，
  **没有用过** `git checkout --` / `git restore`；还原后 sha1 复核一致
  （`agent.go` = `d224d45b16534a2905400a9e5b8efa3114924938`）。
- 两个临时探针测试文件（`zz_probe_tou_test.go` / `zz_probe_seq_test.go`）**已删除**，
  **没有提交**任何探针改动；pristine 目录**已删**。
- 本评审**没有修改任何实现代码**，只新建了本报告；
  **没有动** `docs/orchestration/tasks/P5-2.md`、方案、`deferred-minors.md`。
- 评审结束时 `git status --porcelain`：**空**（除本报告这一个待提交文件外）。
