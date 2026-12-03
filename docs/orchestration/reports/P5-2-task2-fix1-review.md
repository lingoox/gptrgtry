# P5-2 Task 2 修复轮 1/5 复评报告 —— 并发 TOCTOU（I-1）

> 复评者：`acfd680ba5a5aba32`（general-purpose）
> **Fix base**：`137f8ae` · **Head**：`c5b5150`
> **diff 文件**：`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/review-137f8ae..c5b5150.diff`
> **brief**：`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-2-fix1-brief.md`
> **实现者报告**：`docs/orchestration/reports/P5-2-task2-fix1-report.md`

---

## Finding 结论

### I-1 · Important · `applySnapshot` 的「比版本 → 应用 → 记版本」不是原子的 — **ADDRESSED**

- `internal/control/agent/agent.go:101-109`：新增**独立**的 `applyMu sync.Mutex`（不是复用 `a.mu`）。
- `internal/control/agent/agent.go:312-331`：`applyMu.Lock()` 在 `s == nil || s.Version == 0` 守卫**之后**、版本比较**之前**（:316-317），`defer Unlock()` 覆盖到 `setConfigVersion`（:330）之后 ⇒ 「比 → 应用 → 记版本」整串在同一把锁里。
- `internal/control/agent/agent.go:354-360`：`resetConfigVersion` 进**同一把** `applyMu`，再进 `mu` ⇒ 归零不可能插进应用中间。
- 语义核过：`control.Newer(incoming, local) = incoming > local`（`internal/control/config.go:40-42`）⇒ 串行化后，**后到的旧版本必然被拒**（先应用 v6 → `Newer(5,6)=false` 丢弃；先应用 v5 → 记 5，随后 `Newer(6,5)=true` 应用 v6，最终版本 6）⇒「旧配置后到先赢」这条路径**不再可达**。
- 锁序核过：全仓**没有**「持 `mu` 再去取 `applyMu`」的路径 —— `Register` 在 `agent.go:183-187` 先释放 `mu` 再调 `applySnapshot`（:189）；`applySnapshot` 内部只在 `currentConfigVersion`/`setConfigVersion` 里短暂持 `mu`；`ApplyConfig` 回调期间**不持 `mu`** ⇒ 锁序恒为 `applyMu → mu`，无死锁环。
- 护栏核过：新用例 `agent_test.go:1409-1528`（T52.25）断言「同一时刻在回调里的最大个数 == 1」（:1515）+「回调被调 2 次」（:1518）+「最后生效的是新配置」（:1522）+「本地版本 == 6」（:1525）；协调方已独立验证：去掉 `applyMu` ⇒ **只有这条**变红。⇒ 有牙齿。

### m1 · Minor · `Agent` 的文档注释过时 — **ADDRESSED**

- `internal/control/agent/agent.go:85-87`：原句「只写 session 与 interval(后者有锁保护)」改成「只写 session、interval 与 configVersion(都有锁保护);applyMu 负责把「比版本 → 应用 → 记版本」这一串串行化。」
- 改动**只限于那一句**（diff 里 `agent.go` 的另一个 hunk 是 `applyMu` 字段的新注释 `agent.go:101-108`、一个在 `applySnapshot` 上（:309-311）、一个在 `resetConfigVersion` 上（:352-353）—— 这三处是 brief §2.1/§2.2/§2.3 **逐字给定的新代码自带的注释**，不是「顺手改别的注释」）。
- 内容与事实相符：`configVersion` 由 `mu` 保护（`agent.go:334-345`）、`applyMu` 负责串行化那三步（:312-331）—— 与新代码一致。
- 措辞风格：仍是「⚠️ **…** —— …」+ 半角括号/分号的混排，与全文件既有注释一致（对照 `agent.go:84-85`、`:73`）⇒ 没走样。

### m2 · Minor · 注册路径的 404 不清版本 — **NOT ADDRESSED（但按 brief 不该改，实现者也没改 ⇒ 不算缺陷）**

- 核过：`Register`（`agent.go:169-191`）的 404 路径**没有** `resetConfigVersion()`；唯一的调用点仍是 `Run` 的心跳 404 分支（`agent.go:243`）。diff 里 `agent.go` 的三个 hunk 都没碰这两处 ⇒ **没越界**。
- 是否被修复轮**变得更严重**：**没有**。修复轮新增的路径只有 `applyMu` 本身；404 处理点一个没加、一个没减；`resetConfigVersion` 的新阻塞只影响**心跳** 404 分支，且上界是 `ApplyConfig` 回调耗时 ⇒ m2 的触发面与后果**原样保留**（仍是「潜伏」，当前主控注册端点不回 404）。
- 该条仍留在 `docs/orchestration/deferred-minors.md`（M655，协调方处置）—— 实现者**没碰**这个文件（diff 只有 3 个文件）✅。

---

## 修复 diff 里的新问题

**Minor A · `OnError` 现在在 `applyMu` 内被调用 ⇒ 回调回调进 agent 会自死锁**

`agent.go:327` 的 `a.reportError(...)` 落在 `applyMu` 的 defer 区间（:316-317）内 ⇒ `Config.OnError` 这个**用户回调**现在**可能**在持 `applyMu` 时运行；若它在回调里调 `a.Register/a.Heartbeat`（→ `applySnapshot` → `a.applyMu.Lock()`）⇒ **同一个 goroutine 自死锁**（`sync.Mutex` 不可重入）。修复前 `OnError` 从不在任何 agent 锁内被调用。

⚠️ **与 brief §2.2 的参考实现逐字一致** ⇒ **不是实现者偏离**，是方案层缺口；本轮不许改 ⇒ 交协调方登记（建议 M656）。

**Minor B · 回调的「再入 / 快速返回」约束没有写进文档**

- `applyMu` 的注释（`agent.go:103-104`）只警告了「持 `mu` 调回调会死锁」，**没警告**「回调里再调 `Register/Heartbeat` 会自死锁在 `applyMu` 上」—— 而 T52.25b 恰恰把「回调可以回调进 agent」变成了**被鼓励的行为**（只允许取 `metrics()` 这类不碰 `applyMu` 的方法）。
- `Config.ApplyConfig` 的注释（`agent.go:56-61`）**没有** `OnError` 那句「回调必须快速返回、不要阻塞」（`agent.go:72-73`）⇒ 现在回调在锁内跑，慢回调会同时堵住「并发心跳」与「404 归零」两条路（见下面的顾虑 2）。补这一句本轮被 brief §6 排除 ⇒ 记为 Minor。

**无 Critical / Important 级的新问题。**

---

## 对实现者顾虑的表态

**T52.25b（`TestAgentApplyConfigMayReenterAgent`）是否越界 —— 结论：可接受，建议保留。**

理由：
1. 改的文件在 brief §6 的允许清单内（`internal/control/agent/agent_test.go` 明确允许改），只**增测试、不动任何生产代码**；
2. 它钉的正是 brief §2.1/§2.4 用 ⚠️ 标出的**根因约束**（「必须独立、不能复用 `mu`」「不许复用 `mu` 去调调用方回调」）—— 这条约束原先**只有代码审查**兜着，现在有可执行护栏；
3. 核过它**不是恒真**：`agent_test.go:1549` 的回调走 `metrics() → currentConfigVersion() → 持 mu`，把 `applyMu` 换成 `mu` 必然死锁 ⇒ 用例超时红（协调方已独立复现：5.00s 超时红）；
4. 它的断言（回调期间 `config_version` 仍为 0，:1567）还顺带钉住了「记版本发生在回调**之后**」这条语义。

⇒ **不算越界，不建议删**；若协调方要求严格对齐 brief，可把它登记进用例表（T52.25b）即可。

**`resetConfigVersion` 阻塞在 `applyMu` 上的取舍 —— 结论：成立，不必改；但要把「回调必须快速返回」写进文档。**

理由：
1. **不归零的后果更严重**：`resetConfigVersion` 若不与 `applySnapshot` 同锁，「归零」可能插在「比 → 应用 → 记」中间 ⇒ **刚应用完的版本号被抹掉**（brief §2.3 原话）—— 那是「主控重启后新版本被永久拒掉」的静默失效；而「多等一会儿」只是延迟。
2. **不会死锁**：`applyMu` 只被 `applySnapshot`/`resetConfigVersion` 持有，且全仓没有「持 `mu` 再取 `applyMu`」的路径（`Register` 在 `agent.go:186-189` 先释放 `mu`）⇒ 阻塞是**等待**而非**互锁**。
3. **阻塞时长上界 = `ApplyConfig` 回调耗时**，而回调是**调用方自己的代码** ⇒ 责任边界在调用方；文档侧本就该有「必须快速返回、不要阻塞」这句（`OnError` 有，`ApplyConfig` 没有）——补这句被 brief §6 排除 ⇒ 记为 Minor。
4. 「用代际号/epoch 代替归零」之类更干净的写法属于**设计变更**，超出本轮范围，不建议在本卡引入。

---

## 需要协调方裁决的条目

1. **`OnError` 在 `applyMu` 内被调用（Minor A）** —— brief §2.2 的参考实现就是这样，实现者**无权偏离**（brief 明说「照抄」）⇒ 需协调方决定：是否登记为 M656（`OnError`/`ApplyConfig` 回调不得回调进 `Register/Heartbeat`），以及是否在 Task 3 接线时把这条写进 `cmd/gateway` 的回调注释。
2. **`Config.ApplyConfig` 缺「回调必须快速返回、不要阻塞」这句（Minor B）** —— 同属 brief §6 未授权改动的文件 ⇒ 需协调方决定是否在下一轮/Task 3 补上，与 `OnError` 的注释对齐。
3. **无 findings 与 brief 文本互相矛盾之处**：I-1 的修法 brief §2 逐字给定，实现逐字照做；m1 属 brief §5 明许的例外；m2 属 brief §5 明禁 ⇒ 三条都没有「互相矛盾」需要裁决。

---

## Out-of-Scope Observations

- `agent.go:86-87` 保留的「只写 session」本身不准：`session` 只在 `New`（`agent.go:137`）写一次，`Register/Heartbeat` 从不写它 ⇒ 这是**旧注释自带**的偏差，brief 只许改那一句的**这一事实**，故未追改 ⇒ 不阻塞本卡，可留给整分支评审。
- `agent.go:83-87` 那句承诺现在**技术上仍成立**（`Register/Heartbeat` 并发调用 ⇒ 互斥、无数据竞争、版本比较正确）⇒ 「并发安全」的措辞不需要再收窄。
- 上一轮的 M653 经协调方探针 A 复核仍守得住顺序 ⇒ 不必在本卡处理。
- `deferred-minors.md` 的 M654 状态仍是 `todo`，而它本轮**已被修掉** ⇒ 协调方收尾时可把它标成已解决（实现者按 brief §6 不得碰该文件 ⇒ 不算实现者缺陷）。

---

## 我实际做的检查

- **读**：`task-2-fix1-brief.md`（全文）、`P5-2-task2-fix1-report.md`（全文）、`review-137f8ae..c5b5150.diff`（全文）、`P5-2-task2-review.md`（全文）、`internal/control/agent/agent.go`（全文 431 行）、`internal/control/agent/agent_test.go:1380-1572`（两条新用例全文）、`docs/orchestration/deferred-minors.md` 的 M654/M655 条目、`internal/control/config.go:11-42`（`NodeConfig` / `Newer`）。
- **只读 git**：`git log --oneline -3` ⇒ HEAD = `1552597`（含 `c5b5150`）；`git status --porcelain` ⇒ **空**（工作区干净，修复内容已入库）；`git diff --stat 137f8ae..c5b5150` ⇒ 只有 3 个文件（`agent.go` 23 行 / `agent_test.go` 177 行 / 报告新建 429 行）⇒ **无越界文件**。
- **跑了 1 个聚焦用例组**（只跑新增的两条，不跑整包、不跑全仓）：
  `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go test ./internal/control/agent/ -count=1 -run 'TestAgentApplySnapshotIsSerialized|TestAgentApplyConfigMayReenterAgent' -v`
  ⇒ `--- PASS: TestAgentApplySnapshotIsSerialized (0.30s)` / `--- PASS: TestAgentApplyConfigMayReenterAgent (0.00s)` / `ok`。**理由**：报告声称这两条通过、且我要独立判断它们是否有牙；单跑这两条足以回答，无需整包。
- **没有跑变异自证**（协调方已独立跑过 P52-M14 与「复用 `mu`」两条变异，结论精准；不重复消耗，也不改工作区）—— 代码审查层面另推了一遍交错：v5/v6 两种到达顺序都收敛到「最终生效 v6、版本记 6」。
- **没有跑 `-race`**（本机无 gcc；按约束也不使用）。
- **报告与 diff 对账**：报告 §2 引用的行号逐条核对**准确**（`applyMu` 字段 :101-109 ✓、`applySnapshot` :303-331 / Lock :316-317 ✓、`resetConfigVersion` :347-360 ✓、注释 :83-87 ✓、T52.25 :1397-1528 ✓、T52.25b :1530-1572 ✓）；报告 §4 的失败输出行号也**对得上**（`agent_test.go:1493` = 「两个 applySnapshot 同时进入回调」tFatal ✓、`:1481` = 「旧的没进入回调」tFatal ✓、`:1562` = 死锁 tFatal ✓）。报告 §5.3 的「30 个包全绿 / 2 个包无测试文件 / 共 32 个包」与协调方的独立验收一致。
- **未改动工作区、索引、HEAD、分支的任何状态**（只用了 `git log`/`git status`/`git diff` 三条只读命令）。
