# X-14 报告 —— 让验收可信：计时 flake、死分支断言、注释重复

> ⚠️ **这份报告由协调方补写。**
> 实现者 subagent 在写报告前**连续两次因 API 超时中断**（第二次恢复后仍超时）⇒ 代码与测试**已提交**（`6cc07df`），
> 但**报告没写出来、变异证据没跑完**。按 `loop-prompt` 的判据 3（`stage: impl` + 提交在 ⇒ 实现者做完了，只是没回写状态）
> **协调方接管这张卡**（不另开新卡）：下面的「实现」一节按**已提交的 diff**还原，
> 「独立验收」一节是协调方**自己跑出来的真实输出**。

- **BASE commit**：`aa47967`（开卡提交）
- **实现提交**：`6cc07df` —— `test(gateway,util,pool): X-14 —— 计时下界改成从启动时刻起算,删死分支断言,pool 规则只写一遍`
- **改动文件**（6 个）：
  `cmd/gateway/worker_test.go`（+31/−4）、`internal/util/text_test.go`（+32/−8）、
  `internal/pool/expiry.go`（+1/−3）、`internal/pool/quota.go`（+1/−3）、`internal/pool/refresh.go`（+1/−3）、
  `internal/pool/store.go`（+3/−1）

---

## 一、实现（按已提交的 diff 还原）

### 项 1 · **M742** · 计时用例的下界断言改成「从 worker 启动时刻起算」

**问题**（卡片里协调方写的分析，实现者的提交信息里也复述了）：
`runWorker`（`cmd/gateway/worker.go:185`）先 `time.NewTicker(interval)`，循环体**先跑一次 sweep**、再等 ticker
⇒ `stamps[0]` 是「第一次 sweep 的回调时刻」，它相对 ticker 创建时刻有一个**调度延迟 d0**
⇒ `stamps[2] − stamps[0] = 2×interval + d2 − d0` ⇒ **d0 > d2 时这个差值就短于 2×interval**
⇒ 负载一高就**假红**（X-13 评审撞到过一次）。

**改法**：

```go
// ⚠️ **start 在起 goroutine 之前取** —— 它是下界的起点
start := time.Now()
go func() { ... runWorker(ctx, interval, ...) ... }()
...
firstDelay := stamps[0].Sub(start)
elapsed := stamps[2].Sub(start)
if elapsed+time.Millisecond < 2*interval { t.Fatalf("循环跑得太快:启动到第 3 次只过了 %v(至少要 %v)", elapsed, 2*interval) }
// ⚠️ **第 1 次 sweep 立刻发生** —— 若循环体被挪到 tick 之后,这一条就会等到接近一整个 interval 才发生 ⇒ 这里红。
if firstDelay >= interval { t.Fatalf("第 1 次 sweep 来得太晚:启动后过了 %v(不该接近 %v)", firstDelay, interval) }
```

**为什么这是真下界**：ticker 在 `runWorker` **内部**创建 ⇒ 创建时刻**晚于** `start`
⇒ 第 N 次 tick 不早于 `start + N×interval` ⇒ 第 3 次 sweep 回调不早于 `start + 2×interval`
⇒ 与调度延迟无关（负载再高也只是**更晚**，不会更早）。

⚠️ **容差仍只留 1 毫秒**（没有放大容差来糊弄）。
⚠️ `stamps[0]` **保留**，并**新增**一条断言钉「第 1 次 sweep 立刻发生」。

### 项 2 · **M740** · 死分支断言换成**能真正触发**的断言（选 (b)）

旧用例里有一条 `if got == want { t.Fatalf("两边的输出逐字相同……") }`
—— 它被前面两条断言（「`RedactText` 保留首尾空白」+「`proxyErrText` 去掉首尾空白」）**逻辑蕴含** ⇒ 死分支。

改法（选卡片给的 **(b)** 方案）：**新增**一个**没有首尾空白**的输入，断言两边的输出**逐字相同**
（`proxyErrText` 末尾那步 `TrimSpace` 对这种输入是**空操作**）⇒ 这才是「脱敏口径一致」的**可观察点**：

```go
plain := "连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db, 账号 leaky@example.invalid"
gotPlain := RedactText(plain)
wantPlain := proxyErrText(nil, errString(plain))
if gotPlain != wantPlain { t.Fatalf("无首尾空白时两边的输出不逐字相同:...") }
```

⇒ **死分支被删掉**，且新断言**能红**：把 `proxyErrText` 里的 `RedactText` 换成 `RedactSecrets`
⇒ DSN 口令会留下 ⇒ 这条红（协调方已实测，见第三节变异②）。

⚠️ `RedactText` / `proxyErrText` / `RedactSecrets` / `RedactProxy` 的**既有语义一字未改**。

### 项 3 · **M743** · `internal/pool` 的规则只写一遍

- **包级**（`internal/pool/store.go`）：X-13 写下的「报告文本的硬规则」保留，并加了小标题「报告文本的硬规则」。
- **字段级**（`expiry.go` / `quota.go` / `refresh.go` 三处 `Reason` 字段）：把重复的规则正文换成**一句指回包级**。
- **字段特有的信息全部保留**：
  - `refresh.go`：「判死时这里存的是具体错误码(如 "refresh_token_invalidated")…」；
  - `quota.go`：「两道防线 —— 这道是巡检器侧的(第二道);`QuotaProber` 的契约…是第一道」；
  - `expiry.go` / `quota.go` 各自的：「抹的是凭据,不是诊断信息」（⚠️ **`refresh.go` 本来就没有这一句** —— 它那处讲的是判死错误码）；
  - 三处 `ID` 字段的：「不是邮箱 —— 邮箱是凭据,一律不进报告」。

---

## 二、实现者失联的经过

| 时间 | 事件 |
|---|---|
| 2026-12-04 18:44 | 派发实现（`impl=subagent(a8b483e8404465e1a)`），BASE `aa47967` |
| 2026-12-04 18:20(提交时间) | 实现者提交 `6cc07df`（代码 + 测试） |
| 2026-12-05 00:0x | 实现者**第一次**因 API 超时中断（已提交代码，未写报告） |
| 2026-12-05 00:0x | 协调方**恢复**该实现者，让它把剩下的变异证据与报告补完 |
| 2026-12-05 00:1x | 实现者**第二次**因 API 超时中断 ⇒ **判定失联** ⇒ 协调方按判据 3 **接管**这张卡 |

⇒ **不是**「实现做错了」，是**执行者掉线**；代码本身已在 git 里（`6cc07df`），工作区干净。

---

## 三、协调方独立验收（真实输出）

验收在**仓库外独占拷贝**里做：`C:/Users/admin/AppData/Local/Temp/coacc-x14-c31d/repo`
（`git archive HEAD` 解包 ⇒ 满足「`go` 在系统临时根目录会忽略 `go.mod`」的坑），
全程**全树 manifest（逐文件 sha1）校验**，**没有** `git checkout --` / `git restore` / `git reset`。

### 3.1 基线

```
build rc = 0
vet rc = 0
基线: 全量 test FAIL 数 = 0
计时用例 -count=30: FAIL 数 = 0 (卡片硬指标: 必须 0)
负载下 -count=30: FAIL 数 = 0
```

⚠️ 「负载下」那一条是在 **2 个 CPU 空转进程**（`python` 忙循环）同时跑的情况下重跑 `-count=30` ⇒ 仍 **0 FAIL**。

### 3.2 确定性探针：**假红到底修没修掉**（这是本卡的核心问题）

手法：把「第 1 次 sweep 的回调」在**取戳之前**睡 N 毫秒（模拟「第 1 次回调起得比后面的晚」= flake 的机制）。

| 写法 | 第 1 次 sweep 晚 30ms | 第 1 次 sweep 晚 60ms |
|---|---|---|
| **旧写法**（`stamps[2] − stamps[0]`，取自 `8efc6e0`） | 🔴 **红**：「循环跑得太快:第 1 次到第 3 次只过了 70.0306ms(至少要 100ms)」 | 🔴 红 |
| **新写法**（`stamps[2] − start`） | 🟢 **绿** | 🔴 **红**，红在**新增的** `firstDelay` 断言：「第 1 次 sweep 来得太晚:启动后过了 60.8793ms(不该接近 50ms)」 |

**协调方的判读**：

- 旧写法在 **30ms** 的扰动下就红 ⇒ 那正是 X-13 评审撞到的假红机制；
- 新写法在同样 30ms 下**绿** ⇒ **下界换成从启动时刻起算，确实修掉了主因**；
- 新写法仍有一条**自己带阈值**的断言（`firstDelay ≥ interval`）⇒ 60ms 扰动下会红。

⚠️ **一处结论的修正（评审指出）**：上面「旧写法在 60ms 下同样红 ⇒ 新写法的红集合 ⊆ 旧写法的红集合 ⇒ 不构成回归」
**只在「把延迟注入进第 1 次 sweep 回调」这一个模型下成立**。
在**另一个模型**（**goroutine 起步本身被延迟** ⇒ `firstDelay` 被拉长，而旧写法压根量不到这件事）下，
**新写法会红、旧写法会绿** ⇒ 「不构成回归」这句话**不能无条件成立**。

⇒ 评审据此做了**余量实测**（结论仍是 Minor，不进修复循环）：
`GOMAXPROCS=1` ⇒ 第 1 次 sweep 的延迟 max **549µs**；**24 个外部忙进程满负载** ⇒ max **72.3µs**（p99 72µs）
⇒ 距 `interval`（50ms）那个阈值还有 **700~1000 倍**余量 ⇒ 实务上几乎撞不到。
- ⇒ M742 的「结果」定义（下界从启动时刻起算、连跑 N 次全绿）**达成**；
  残留的那条阈值 ⇒ 登记账本（Minor），不进修复循环。

### 3.3 变异自证（3 条，全部真红）

| # | 变异 | 结果 |
|---|---|---|
| ① | `cmd/gateway/worker.go`：`time.NewTicker(interval)` → `time.NewTicker(interval / 10)` | 🔴 **真红** —— `TestWorkerLoopRunsOnInterval` |
| ② | `internal/util/proxyerr.go`：`text = RedactText(text)` → `text = RedactSecrets(text)` | 🔴 **真红** —— `TestRedactText_SameRedactionAsProxyErrText`（M740 的新断言有牙） |
| ③ | `internal/util/proxyerr.go`：`return strings.TrimSpace(text)` → `return text` | 🔴 **真红** —— 同一条用例（空白口径差那条） |

三条均：**锚点命中 1 → 编译过 → 对应用例真红 → 逐字节还原 sha1 一致 → 还原后全量 FAIL 数 = 0 → 全树 manifest 一致**。

### 3.4 凭据复扫

本卡 diff 里**无真实邮箱 / 无口令形态**；测试里只有占位值
（`leaky@example.invalid`、`postgres://user:placeholder-pass@127.0.0.1:1/db`、`x13-death@example.invalid`…）。

---

## 四、顾虑 / 遗留

1. ⚠️ **`firstDelay` 断言自带一个「一个 interval」的阈值**（60ms 扰动下会红）⇒ 已在第三节量化。
   ⚠️ 「不构成回归」这个结论**有条件**（只在「延迟注入进第 1 次 sweep 回调」这一个模型下成立；
   另一个模型下新写法红、旧写法绿）⇒ 评审**实测余量**：`GOMAXPROCS=1` ⇒ max 549µs；
   **24 个忙进程满负载** ⇒ max 72.3µs ⇒ 距 50ms 阈值还有 **700~1000 倍**余量
   ⇒ 实务上几乎撞不到 ⇒ 判 **Minor（登记账本）**，不进修复循环。
2. ⚠️ **实现者的报告与它自己的变异证据缺失**（API 超时）⇒ 本卡的这部分由协调方补齐，
   实现者的原始视角（它当时想怎么做）**已经不可复原**。
3. ⚠️ **`internal/util` 的 `TrimSpace` 口径差被钉成用例**（M741）—— 本卡**不许**动（归整枝评审 X-4）。
4. ⚠️ **归档时顺手订正了评审提的两处措辞**（都在 `cmd/gateway/worker_test.go`）：
   ① `firstDelay` 的失败信息原先只说「不该接近」且没区分**两种成因**（代码 bug vs 进程被调度冻结）
   ⇒ 改成「不该 ≥」并把两种成因写进信息里；
   ② 1 毫秒容差的理由原先写成「定时器可能提前触发」—— **ticker 不会提前**（那正是下界成立的前提）
   ⇒ 改成「这 1 毫秒是给测量与取整误差留的余量」，并写明**不许放大它**。
   ⚠️ 两处都只动**注释与失败信息**，**没有**动断言的判定逻辑 ⇒ 改完复跑 `-count=10` 全绿。
