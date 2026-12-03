# P5-1 Task 1 评审 —— 协议 + 主控侧（节点目录 / 存活状态机 / HTTP 面）

- 被评审范围：`b724f5e..14214ee`（实现提交 `61d9c07` / `98eaafa` / 报告 `14214ee`）
- 需求书：`.superpowers/sdd/2026-12-03-p5-1-node-registration-health/task-1-brief.md`
- 评审视角：diff 包 `review-b724f5e..14214ee.diff`（未另行读取改动过的文件，除为取行号做只读 grep）
- 评审时间：2026-12-03

---

### Spec Compliance: ✅（一处 Important 测试缺口 + 一处 Important 健壮性缺口）

**被满足的需求（逐条）**

| brief 要求 | 结论 | 证据 |
|---|---|---|
| Step 1 `internal/control/protocol.go` 照 §3.1 逐字抄 | ✅ **逐字一致** | sha1 `145c3823…` = 交付文件 sha1；`gofmt -d` 对 brief 片段与交付文件均为空 |
| Step 2 `internal/control/master/registry.go` 照 §3.2 逐字抄 | ⚠️ **差一个空格，但交付方是对的** | brief 片段 sha1 `8c8a7b8b…` ≠ 交付文件 `c7d85e7f…`；唯一差异 = `OK:` 后的对齐空格（见下方「校验结论修正」） |
| Step 3 `internal/control/master/server.go` 照 §3.3 逐字抄 | ✅ **逐字一致** | sha1 `987cc117…` = 交付文件 sha1；`gofmt -d` 空 |
| Step 4 `registry_test.go` 覆盖 T51.1~T51.7、T51.11 | ✅ | `registry_test.go:49`(T51.1) / `:100`(T51.2) / `:139`(T51.3) / `:189`(T51.4) / `:229`(T51.5) / `:255`(T51.6) / `:295`(T51.7) / `:323`(T51.11)；固定时钟 `testClock`（`:12`）零 `time.Sleep` |
| Step 4 断言要**非恒真**（T51.4 先 suspect 再 lost） | ✅ | `registry_test.go:189-217` 三段断言（healthy → suspect → lost），不是单点断言 |
| Step 5 `server_test.go` 覆盖 T51.8/T51.9/T51.12/T51.13 | ✅ | `server_test.go:87`(T51.8) / `:161`(T51.9) / `:192`(T51.12) / `:252`(T51.13) |
| Step 5 T51.12 断言**真实密钥值不出现**（不是断言 `***`） | ✅ | `server_test.go:192-249`：4 条子用例逐条 `strings.Contains(body, testSecret)` 取反 |
| Step 7 变异自证 P51-M1/M2/M3/M4/M5/M7/M8 | ✅ **抽查 2 条复现，且都是真红** | 我在仓库外的干净副本上实测（见下方「变异抽查」） |
| 边界：只许新建 5 个文件 | ✅ **无越界** | `git log --name-only b724f5e..14214ee`：实现者的 3 个提交只碰 `internal/control/**` + 报告；`docs/orchestration/tasks/P5-1.md` 的改动来自 `213f8b3`（20:50:49，早于卡片 `started: 20:52`，是派发前的协调方记账提交，**不是实现者的**） |
| 边界：不许引第三方依赖 | ✅ | `go.mod` 未出现在任何提交的文件列表里 |
| 全局约束：真实凭据只走环境变量 | ✅ | 全卡只有占位值 `test-control-secret` / `wrong-secret`（`server_test.go:18`） |
| 全局约束：错误文本不回显凭据 | ✅ | `server.go` 里所有错误文本是固定中文短语，无变量拼接；`ErrUnknownNode` 分支更是在 `server.go:113-115` 换成了固定文案 |
| 全局约束：测试离线 | ✅ | 全部 `httptest`（`server_test.go:32`），零真实域名 |
| 全局约束：测试里不许裸 `time.Sleep` | ✅ | 全卡无 `time.Sleep`（只有注释提到它：`registry.go:43`、`registry_test.go:11`） |
| 全局约束：注释中文、标识符英文 | ✅ | 全部注释为中文，且解释「为什么」 |
| `Produces` 清单（6 个类型 / 4 个路径 / 4 个状态 / 3 个默认值 / 7 个 Registry 方法 / 2 个 Server 方法 / 2 个 error） | ✅ 全部存在 | `protocol.go` 全文；`registry.go:77/86/94/123/155/178/191`；`server.go:23/55` |
| T51.10 / T51.14 | ⚠️ 本卡不做，正确 | 分属 agent / cmd/control，见下方「⚠️ 任务归属矛盾」 |

**Missing（真实缺口）**

- **T51.8 的覆盖只落在注册路径，心跳路径的 403 身份校验完全没测。** 用例表 T51.8 写的是「正确密钥 + **别的 `node_id`** ⇒ 403」，没有限定是注册；`server_test.go:107` 只测了 `/register`。`server.go:107`（心跳里的 `req.NodeID != caller`）这条分支**没有任何用例经过**。我实测把这条校验删掉（改成 `_, ok := s.authenticate(r)` 保证编译），**整套 `internal/control/master` 测试仍然全绿**。这是本卡唯一一条「安全护栏无测试」的缺口 —— 而按 D7，这条护栏正是「拿着 A 的密钥不能冒充 B」的**唯一**防线（见 Minor 第 1 条：`session_id` 会经列表接口泄露给任意节点，所以 `session_id` 本身不能当第二因子）。

**Extra**

- 协议字段名契约测试（`TestProtocolJSONContract` / `TestProtocolPaths`，`server_test.go:365`）不在用例表里，但**只加在允许的文件内**（`server_test.go`），是纯测试、不产生新依赖、不扩接口面 —— 属合理加固，不算越界。
- `TestRegistryGraceZeroUsesDefault`（`registry_test.go:375`）是 brief 未列的守护用例，盯的是 brief 明确点名的那个坑（`Grace` 零值兜底），值得留。

**Misunderstood**

- 未发现。

**⚠️ 无法从 diff 验证 / 需协调方拍板**

1. **任务归属矛盾（brief 与评审说明对不上）**：brief 附六写「`cmd/control` 与 `internal/control/agent` 是 **Task 2 / Task 3** 的活」，而本次评审说明写的是「Task 2 = `internal/control/agent`，Task 3 = `cmd/control`」。两者**相反**。实现者的报告（P5-1-task1-report.md:46-47、:218、:222）是**跟着 brief 写的**（说 agent 是 Task 3、cmd/control 是 Task 2），并因此把 T51.10 标成「不属本 Task」。⇒ **不是实现者的错**，但下一个实现者照这份报告走会以为 agent 不归自己。建议协调方统一口径后，修正 brief 附六或报告第 2/6 节。
2. **「节点注册密钥一个字都不许进错误文本、日志、URL」**：本卡没有任何日志设施（`server.go` 全文无 log 调用），所以这条**平凡满足**；将来 Task 2/3 加日志时需要重新核对。
3. **主控侧「后台扫描 goroutine」不做**：与 brief §3.2 的注释一致（方案明写「不需要」），不是 Missing。代价见 Minor 第 4 条。

---

### Strengths

- **协议层边界干净**：`internal/control/protocol.go` 全文只有类型 / 常量 / 默认时间参数，零业务逻辑（`protocol.go:1-9` 的包注释把这条禁令写在了最显眼处）。agent（Task 2）与 master 共享同一套类型，不会漂 —— 这是 brief D6 的核心诉求，落实到位。
- **状态机由主控算、节点不许自报**：`protocol.go:29-40` 的常量注释直接写明「由主控算,不许节点自己上报 —— 一个失联的节点永远说自己健康」，`registry.go:155-175` 的 `Sweep` 严格执行 TTL / TTL+Grace 两级判定，**draining 在扫描里被跳过**（`registry.go:161-163`）⇒ 终态语义成立。
- **构造期拦下危险配置**：`registry.go:77-83` 在 `New` 里就拒掉 `TTL <= 心跳间隔`，符合 brief D9「不留到运行时」的要求；并且 `withDefaults` 的兜底是 `<= 0`（`registry.go:55`）⇒ 没给宽限 = 默认 30s，不是 0。brief 里点名的那个坑没有被踩。
- **错误文本零凭据**：所有 4xx/5xx 的 body 都是固定中文短语（`server.go:71`「未授权」、`server.go:81`「node_id 与密钥不匹配」、`server.go:115`「主控不认识这个节点,请重新注册」），**没有一处把 `err` 里的节点名/密钥拼进去**；`ErrUnknownNode` 分支尤其干净（`server.go:113-117` 直接换成固定文案）。
- **鉴权用常量时间比对**：`server.go:46-50` 逐把 `subtle.ConstantTimeCompare`，并刻意不用 map 直接查（注释解释了原因）。这是 brief D7 明写的要求。
- **测试断言质量高、非恒真**：`registry_test.go:189-217` 的状态机三段断言、`registry_test.go:175-179` 的「前移且等于新时刻」双断言、`registry_test.go:100-137` 的 upsert「仍是一条 + session 已更新 + RegisteredAt 已刷新」，都是能真正杀掉坏实现的断言，不是凑数。
- **零 `time.Sleep`、零真实域名**：时钟可注入（`Options.Now`），状态机边界（31s / 31s / 120s）全部用固定时钟推进 ⇒ 不会 flaky。

---

### Issues

#### Critical (Must Fix)

无。

#### Important (Should Fix)

**I-1 · 心跳路径的「`node_id` 必须与密钥对应节点一致」校验没有任何测试，删掉它整套测试仍全绿**
- 位置：`internal/control/master/server.go:107`（`if req.NodeID != caller { … 403 … }`，在 `handleHeartbeat` 里）；对照已覆盖的注册路径 `server.go:80` 与用例 `server_test.go:107`。
- 错在哪：T51.8 只对 `/register` 做了「正确密钥 + 别的 `node_id` ⇒ 403」。心跳是**节点存活的唯一来源**，它上面的同一条护栏却零覆盖。
- 为什么重要：D7 的核心安全属性是「拿着 A 的密钥注册不成 B、也心跳不成 B」。而 `session_id` 会经 `/control/v1/nodes` 列表接口暴露给**任意**已鉴权节点（`protocol.go:59` + `server.go:133`），所以 `session_id` 不是第二因子，`node_id != caller` 这条检查就是唯一的冒充防线。一条完全没有测试的冒充防线 = 没人知道它还在不在。
- 证据（我自己跑的，不是引用报告）：在仓库外的干净副本上，把 `server.go:107` 的 4 行 403 分支删掉、把 `caller` 换成 `_`，然后 `go test ./internal/control/master/ -count=1` ⇒ **`ok  gptrgtry/internal/control/master 1.529s`，全绿**。
- 怎么改：在 `server_test.go` 的 `TestServerAuth` 里加一条子用例 —— 用 `testSecret`（属于 `node-a`）向 `/control/v1/nodes/heartbeat` 发 `node_id = "node-b"` 的心跳，断言 **403**。顺带把它加进变异表（对应 P51-M5 的邻选用例）。

**I-2 · 请求体没有大小上限 ⇒ 单个节点就能把主控内存打爆**
- 位置：`internal/control/master/server.go:75`（注册）与 `server.go:103`（心跳）—— `json.NewDecoder(r.Body).Decode(&req)`，两侧都没有 `http.MaxBytesReader` / `io.LimitReader`。
- 错在哪：任何持有**任意一把合法节点密钥**的对端，都能 POST 一个超大 body（或一个超大的 `Metrics` map），主控会把它整份读进内存。
- 为什么重要：本卡的目的就是多节点部署 —— 主控被 OOM 打挂 ⇒ 所有节点的心跳立刻 404 ⇒ 全部重新注册风暴 ⇒ 同时整个节点目录（健康视图）清零。单个节点的故障放大成全网故障，这正是本卡想避免的形态。（`Metrics` 是 `map[string]int64` 且无上限，见 `protocol.go:75`。）
- ⚠️ 说明：这两行是 brief §3.3 的参考实现**原样**，所以这是**方案层面的缺口**而非实现者跑偏；改它需要协调方点头（会偏离「逐字照抄」）。
- 怎么改：`w` 可用时套一层 `http.MaxBytesReader(w, r.Body, 1<<20)`（1MB 足够），超限即 400；在 `handleRegister` / `handleHeartbeat` 各一处。若暂不改，至少在 `Server` 的文档注释里写明「请求体大小由调用方的 http.Server 限制」。

#### Minor (Nice to Have)

**M-1 · `session_id` 会随节点列表泄露给任意已鉴权节点**
- 位置：`protocol.go:59`（`NodeInfo.SessionID` 带 `json:"session_id"`，无 omitempty）+ `server.go:133`（`handleList` 只要**任意一把**合法密钥就返回全部 `NodeInfo`）。
- 说明：任何一个节点都能读到其它所有节点的 `session_id` / `addr` / `version` / `metrics`。目前不构成冒充（`server.go:80`/`:107` 的 `node_id != caller` 拦着，见 I-1），但它把 I-1 的那条护栏变成了唯一防线。
- 怎么改（择一，供协调方决定）：列表接口单独用一把管理员密钥；或 `NodeInfo` 的 `SessionID` 加 `json:"-"` / 拆一个对外的精简视图类型；或给 `handleList` 加「只返回自己」的选项。

**M-2 · `draining` 不是严格终态：只要节点继续发不带 `draining` 的心跳，状态就被改回 `healthy`**
- 位置：`registry.go:139`（`Heartbeat` 的 else 分支无条件 `info.State = control.StateHealthy`）。
- 说明：`Sweep` 会跳过 draining 节点（终态成立 ✅），但 `Heartbeat` 会把它推翻。brief D6 的原文是「节点宣告下线后就不再被扫成 suspect/lost；节点**重启后重新注册**就回到 healthy」⇒ 按字面这是符合的（宣告下线后 agent 就该停止心跳）。但若 agent 因为 bug 继续发心跳，运维看到的会是 healthy 而不是 draining。
- 怎么改：若要严格终态，`Heartbeat` 里对「当前已是 draining」的状态应拒绝或保持 draining（需要新的 session/重新注册来复位）。

**M-3 · `handleHealth` 为了取一个数量，走了完整的 `List()`（全量扫描 + 排序）**
- 位置：`server.go:140`（`"nodes": len(s.reg.List())`）。
- 说明：健康检查通常是高频探针，这里每次都做一次 O(n log n) 排序。节点数不多时无所谓，但这是纯浪费。
- 怎么改：给 `Registry` 加一个只做计数（可顺带 `Sweep`）的 `Count() int`。

**M-4 · `List()` / `Get()` 是「先 `Sweep()` 再加锁读」两步**
- 位置：`registry.go:178-189`（`List`）、`registry.go:191-201`（`Get`），两者都先调 `r.Sweep()`（自己加锁）再自己加锁。
- 独立判定（实现者的顾虑 #2）：**没有功能后果**。状态是 `LastHeartbeat` 的纯函数，每次读之前都会重算 ⇒ 读到的值最多比「当下」晚一个极窄窗口，且窗口内发生的写入只会让状态更准。代价只是多一次加解锁往返与一次多余排序（与 M-3 同源）。**不需要改**；若哪天真要做后台扫描器，届时应把「扫」和「读」合并进同一次持锁。

**M-5 · `authenticate` 整体上并不是常量时间，注释的措辞略强于实现**
- 位置：`server.go:33-35`（注释）、`server.go:46-50`（线性扫描 + 命中即 `return`）。
- 说明：注释说「按 map 查表则比对的耗时随命中位置变化」，但改成线性扫描后**早退仍然是位置相关的**（命中第几把密钥就比对几次），差别只在「不命中时固定比对全部」。另外 `subtle.ConstantTimeCompare` 在长度不等时**直接返回 0**（泄露长度）。就远程网络时序攻击的现实可行性而言都不构成漏洞，但注释读起来像是「完全消除了时序侧信道」。
- 怎么改：把注释改成实际做到的（"逐把常量时间比对，避免单次字符串比较的前缀长度短路"）；若要真正恒定，可比对全部密钥后再决定命中项（代价 O(n) 但 n 很小）。

**M-6 · 协议契约测试没有钉住 `metrics` 这个字段名**
- 位置：`server_test.go:365-431`（`TestProtocolJSONContract`）、`server_test.go:423`（`len(fields) != len(tc.want)`）。
- 说明：`Metrics` 带 `omitempty`（`protocol.go:75` / `:91` / `:113`），零值结构体序列化后**根本没有这个字段** ⇒ 契约测试既没断言它的名字，字段总数断言也发现不了改名。把 `json:"metrics"` 改成 `json:"metric"`，测试依然全绿 —— 而这正是这个测试想防的漂移。
- 怎么改：对带 `omitempty` 的字段，额外断言一次「非零值结构体序列化后字段名正确」（例如 `NodeInfo{Metrics: map[string]int64{"a":1}}` ⇒ 必须出现 `metrics`）。

**M-7 · 两处小瑕疵**
- `registry_test.go:203`：`if info, _ := reg.Get("node-a"); …` 忽略了 `Get` 的错误（该处 `Get` 不会失败，但风格上与本文件其余处不一致）。
- `registry_test.go:43-47`：`regOpts` 只是 `reg.Options()` 的空壳包装，没有增加任何东西，可以直接调用。

**M-8 · 报告与 brief 的 Task 归属颠倒（需协调方统一，不是实现者的错）**
- 位置：`docs/orchestration/reports/P5-1-task1-report.md:46-47`、`:218`、`:222`。
- 说明：报告说「`internal/control/agent` 是 Task 3 的活」「`cmd/control` 是 Task 2 的活」—— 这是**照抄 brief 附六**的写法（brief 附六确实这么写），但与本次评审说明、以及 brief 自己变异表里「P51-M6 属 Task 2」的归属互相矛盾（见 Spec Compliance 的 ⚠️ 第 1 条）。
- 怎么改：协调方统一口径后修正 brief 附六或报告第 2/6 节，避免 Task 2 的实现者按报告认为 agent 不归自己。

---

### 附：我自己做的验证（不引用实现者的主张）

1. **逐字比对**：`git show :<file> | sha1sum` 与 brief 各节抽出的代码块 `sha1sum` 对比 ⇒ §3.1、§3.3 **完全一致**；§3.2 **差一个空格**（见下）。
2. **变异抽查（2 条，在仓库外的干净副本上做，全程未碰工作区、未用 `git checkout --` / `git restore`）**
   - **P51-M2**（去掉 `info.SessionID != req.SessionID`）：⇒ `TestRegistryHeartbeatSessionMismatch` 与 `TestServerHeartbeatSessionMismatchIs404` **都红**，红字是断言失败（`registry_test.go:247` / `server_test.go:156`），**不是编译失败也不是 panic** ⇒ 真红 ✅。
   - **P51-M7**（把 `o.TTL <= o.HeartbeatInterval` 改成 `o.TTL <= 0`）：⇒ `TestNewRejectsTTLNotGreaterThanHeartbeat`（2 个子用例）与 `TestNewRejectsTTLWithDefaults` **全红**，红字是断言失败 ⇒ 真红 ✅。
   - 隔离方式：把 `cmd config internal go.mod go.sum` 拷到仓库外的 `/tmp` 目录，在副本上改、跑、丢弃；工作区 `git diff --stat HEAD -- internal/` 为空，`git status --short` 只有派发前就存在的 `docs/orchestration/logs/2026-12-03.md`。
3. **自查变异（用来证明 I-1 的缺口）**：删掉 `server.go:107` 的 403 分支 ⇒ 整套 `internal/control/master` 测试**仍全绿** ⇒ 该分支无测试覆盖。
4. **brief 与交付文件的差异定位**：`gofmt -d` 对 brief 的 §3.2 代码块输出**一处**差异（`OK:` 后的对齐空格），对 §3.1 / §3.3 输出为空。

> ⚠️ **给协调方的校验结论修正**：先前「§3.1 / §3.2 / §3.3 与交付文件逐字一致（sha1 相同）」这条**对 §3.2 不成立**。实测：brief 的 §3.2 片段 sha1 = `8c8a7b8b45ef4fab66de2ecb36facd45df53f72c`，交付的 `registry.go` sha1 = `c7d85e7fcd40b0b7af100d18ed3b7222945e2144`，唯一差异是 `registry.go:146` 处 `OK:` 后的一个对齐空格。**实现者的报告（P5-1-task1-report.md:24、:205-207、:230-232）在这一点上是准确的，交付文件也是对的**（brief 那份片段本身**不是 gofmt-clean**，直接照抄会违反仓库的格式约束）⇒ 真正该修的是 **brief 的 §3.2 片段**，后面几张卡若照抄它会踩同一个坑。

---

### Assessment

**Task quality:** Needs fixes

**Reasoning:** 规格主体（协议、目录、状态机、鉴权、边界、变异自证）实现得干净且与 brief 对齐，凭据卫生与可注入时钟都做扎实，交付代码本身只有 §3.2 一处空格级的有意偏差（且实现者的报告是准确的、协调方的 sha1 结论反而有误）。但有两条必须修：**I-1** 心跳路径的冒充护栏零覆盖（实测删掉后整套测试仍全绿），**I-2** 请求体无大小上限会让单节点打爆主控内存 —— 后者虽是 brief 参考实现的原样、需协调方拍板，但它是「多节点部署」这一目标的真实反例。
