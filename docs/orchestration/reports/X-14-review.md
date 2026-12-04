# X-14 评审报告 —— 让验收可信：计时 flake、死分支断言、注释重复（M742 + M740 + M743）

- **评审对象**：提交 `6cc07df`（BASE `aa47967`），工作树
  `D:\lingoox_workspace\gptrgtry\.claude\worktrees\feature+p2-imgapi-fingerprint-templates`
- **评审人**：review=subagent
- **评审方式**：**只依据卡片 + diff**（实现者报告缺失，不作为规格问题看待）＋ 仓库外独立复跑（变异 / 延迟注入 / 负载测量）
- ⚠️ **本评审没有改动任何实现代码、没有改卡片状态、没有提交任何东西**（本报告文件按协调方要求**不提交**）。

---

## 〇、结论摘要

| 维度 | 结论 |
|---|---|
| **① 规格符合性** | **通过** —— M742 / M740 / M743 三条 **逐条 ADDRESSED**，卡片「明令不许做的」**一条没被碰** |
| **② 代码质量** | **通过** —— 无 Critical、无 Important；**4 条 Minor**（均为可选改进 / 措辞 / 账本登记，不影响验收可信度） |

一句话：**卡片的三个条目都真做了，且新断言确实有牙（我用 4 条变异独立验过）；唯一需要登记账本的是新增的 `firstDelay` 上界断言——它有约 700~1000 倍的实测余量，不构成 flake 回归。**

---

## 一、规格符合性（逐条对卡片）

### 项 1 · **M742** —— 计时用例的下界断言改成「从 worker 启动时刻起算」 ⇒ **ADDRESSED**

**卡片要求**：

1. 在起 goroutine **之前**取 `start := time.Now()`；
2. 断言 `stamps[2].Sub(start) + 容差 < 2*interval` ⇒ 红；
3. ⚠️ 不许放大容差糊弄；⚠️ 不许删掉这条断言；⚠️ `stamps[0]` 不许顺手删；
4. 变异自证：`worker.go` 的 `time.NewTicker(interval)` → `interval/10` ⇒ 本用例必须红。

**实现对照**（`cmd/gateway/worker_test.go:561-605`）：

| 卡片要求 | 实现 | 判定 |
|---|---|---|
| `start` 在起 goroutine **之前**取 | `start := time.Now()` 在 `go func(){` **之前**（第 569 行） | ✅ |
| 断言改成 `stamps[2].Sub(start)` | `elapsed := stamps[2].Sub(start)`（第 589 行） | ✅ |
| 容差不许放大 | 仍为 **1 毫秒**（`elapsed+time.Millisecond < 2*interval`） | ✅ |
| 断言不许删 | 保留（第 594-596 行） | ✅ |
| `stamps[0]` 不许删 | 保留，并**新增**一条断言真正用它 | ✅ |

**「真下界」的推导经得起推敲**：ticker 在 `runWorker` **内部**创建（`cmd/gateway/worker.go:192`）⇒ 创建时刻晚于 `start` ⇒ 第 N 次 tick 不早于 `start + N×interval` ⇒ `stamps[2] ≥ start + 2×interval`。**与调度延迟无关**（延迟只会让它更晚）。这条断言**不可能假红**。

**变异自证（我独立跑过）**：`worker.go` 的 `time.NewTicker(interval)` → `time.NewTicker(interval / 10)`：

```
anchor count = 1
sha1 after = eb7c89337f0bacc134de9f41d679fbf9c18ff1e0
--- FAIL: TestWorkerLoopRunsOnInterval (0.02s)
    worker_test.go:595: 循环跑得太快:启动到第 3 次只过了 10.8409ms(至少要 100ms)
FAIL
=== restore ===
restored cmd/gateway/worker.go 7861d31a81246ea77283489a45e9c6529a5c945a
```

⇒ **真红，且红在「新下界」那条断言上**（不是靠别的地方凑红）；逐字节还原 sha1 一致。

#### ⚠️ 重点问题：新增的 `firstDelay >= interval` 断言是不是「把 flake 换了个地方」？

**结论：不是。** 理由分三层（数据见第五节）：

**① 量级差两个数量级以上。**
旧写法的失效条件是 `d0 − d2 > 1ms`（**两次调度延迟之差**）—— 这是**噪声量级**，几乎任何抖动都能触发（X-13 评审就撞到过）。
新写的 `firstDelay` 失效条件是 **「goroutine 起步到第 1 次 sweep」≥ 50ms（一个完整 interval）**——这是**绝对延迟**。
⇒ 新的失效条件比旧的**宽 50 倍以上**，且旧的那个阈值本质上是「比 0 大一点点就红」。

**② 实测余量 ~700~1000 倍。**（我的探针，模拟真实用例时序：起 goroutine 后主 goroutine 用 `waitFor` 的 10ms 轮询）

| 场景 | p50 | p99 | max | ≥50ms 的样本 |
|---|---|---|---|---|
| 默认 GOMAXPROCS=20 + 80 个忙 goroutine | 0s | 0s | 0s | 0/200 |
| `GOMAXPROCS=1`（单核，最坏调度） | 0s | 135.2µs | **549.4µs** | 0/200 |
| **24 个外部忙进程**（超过本机 20 核）满负载 | 0s | 72.3µs | **72.3µs** | 0/100 |

⇒ 真实抖动下 `firstDelay` 在**几十微秒**量级，阈值 50ms ⇒ **余量 700~1000 倍**。
（附带发现：本机 `time.Now()` 的**单调钟**有约 0.5ms 的粗粒度，相邻两次 `time.Now()` 可以返回**完全相同**的值——这正是旧写法容易假红的机制来源。）

**③ 唯一能让它红的场景是「整个进程被冻结 > 50ms」**（OS 抢占 / CPU 配额耗尽 / 虚拟化 steal / 超大堆 GC STW）。这种级别的冻结是**环境级事件**，而且此时 `elapsed` 那条**不会**红（下界只会更晚）⇒ 新断言会把一次环境抖动**单独暴露**成一条红。
⇒ 这是**新增的观测面**，不是**新增的 flake 面**：它报的是**真实发生过的事**（第 1 次 sweep 确实晚了 ≥50ms），不是误报。

**⚠️ 但我要修正协调方报告里的一处结论**：报告第 127 行写「新写法的红集合 ⊆ 旧写法的红集合 ⇒ 不构成回归」。
**这个结论只在「延迟注入进第 1 次 sweep 回调」这一个模型下成立。** 我用第二个模型（「goroutine 起步被延迟」，同样真实——进程冻结就是这种形态）实测：

| 扰动模型 | 新写法 | 旧写法 |
|---|---|---|
| ① 第 1 次 sweep 回调晚 30ms（在回调里 sleep） | 🟢 绿 | 🔴 **红**（假红：「第 1 次到第 3 次只过了 70.1323ms」） |
| ① 第 1 次 sweep 回调晚 60ms | 🔴 红（红在 `firstDelay`） | 🔴 红 |
| ② **goroutine 起步晚 60ms**（`runWorker` 之前 sleep） | 🔴 **红**（红在 `firstDelay`：「启动后过了 60.7972ms」） | 🟢 **绿** |

⇒ 在模型②下**新写法多出一条旧写法看不见的红**。但这**不构成回归**：旧写法之所以绿，是因为它**量错了量**（它压根看不见「worker 起步晚了」这件事），而不是因为旧写法更正确；且实测余量 700~1000 倍 ⇒ 概率极低。
⇒ **判定：Minor（登记账本），不进修复循环。** 账本条目建议文字：
> `firstDelay ≥ interval` 是**上界**断言（与卡片的「真下界」不同类）：阈值 = 一个 interval；实测余量 700~1000 倍（p99 ≈ 72µs）；残留风险 = **进程级冻结 > 50ms**（OS 抢占 / CPU 配额 / 虚拟化 steal）⇒ 建议失败信息里点明「先分清是『循环体挪到 tick 之后』还是『进程被调度冻结』」。

**另外两点「留着的」检查**：
- `stamps[0]` **没有被删**（第 588 行仍在用）✅ —— 卡片第 103 行的要求满足。
- 卡片第 101-102 行「不许放大容差 / 不许删断言」✅。

---

### 项 2 · **M740** —— 「两边输出必然不同」那条死断言 ⇒ **ADDRESSED**（选 **(b)**）

**卡片要求**：二选一，**报告里必须说明选了哪个、为什么**；(b) = 取一个**没有首尾空白**的输入，断言两边输出**逐字相同**；⚠️ 不许只是换个写法（那还是死分支）；⚠️ 不许改 `RedactText` / `proxyErrText` / `RedactSecrets` / `RedactProxy` 的既有语义。

**实现对照**（`internal/util/text_test.go:170-183`）：
- 旧死分支 `if got == want { t.Fatalf("两边的输出逐字相同……") }` **被删** ✅
- 新增 `plain`（无首尾空白）⇒ `gotPlain != wantPlain` ⇒ `t.Fatalf` ✅ —— **正是卡片 (b) 的写法**

**这条新断言「有牙吗」？—— 有。我用变异独立证明：**

| 变异 | 结果 |
|---|---|
| ② `proxyerr.go` 的 `text = RedactText(text)` → `text = RedactSecrets(text)` | 🔴 **真红**，且**红的正是新断言**（`text_test.go:178`）：`proxyErrText = "连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db, 账号 ***"` ← DSN 口令没被抹 ⇒ 两边不一致 ⇒ 断言炸 |
| ③ 去掉末尾 `strings.TrimSpace` | 🔴 真红（红在「空白口径差」那条，`text_test.go:202`） |
| ④（我加的）把 `RedactText` 变成恒等（不抹任何东西） | 🔴 真红（红在「真实值不出现」那条，`text_test.go:185`）—— 证明「两条路径一起变弱」时**仍有牙** |

⇒ 变异②正是**卡片为 (b) 指定的变异自证**，我独立复现：**新断言确实真红** ⇒ **不是恒真**。
⇒ 变异④还额外说明了一个**正确的分工**：新断言钉的是「**两条路径口径一致**」（分叉就红），而「真实值不出现」钉的是「**两边一起变弱**」（一起弱就红）——两者互补，缺一不可。

**语义未被改动** ✅：`internal/util/` 下**只有 `text_test.go` 变了**（`git diff --name-only aa47967..6cc07df -- internal/util/` ⇒ 仅 `internal/util/text_test.go`）⇒ `RedactText` / `RedactSecrets` / `RedactProxy` / `RedactProxyCredentials` / `HasProxyCredentials` 的**既有语义与既有用例一字未改**。

**「选了哪个、为什么」是否写下来了**：卡片要求写在**报告**里。实现者失联，**现由协调方补写的 `docs/orchestration/reports/X-14-report.md` 第 49-67 行**已明确写「选 (b)」并给了理由 ⇒ 交付物齐备 ✅（内容见下节 Minor-3 的一处措辞问题）。

---

### 项 3 · **M743** —— `internal/pool` 的规则只写一遍 ⇒ **ADDRESSED**

**卡片要求**：
- 包级（`store.go`）：规则 + 为什么**留在那里**，只许更清楚、不许削弱；
- 三处字段注释（`expiry.go` / `quota.go` / `refresh.go` 的 `Reason`）：把重复的规则正文换成**一句指回包级**；
- ⚠️ **字段特有的信息要留着**：refresh 的「判死时存的是具体错误码」、quota 的「两道防线」、三处各自的「抹的是凭据,不是诊断信息」、「ID 不是邮箱」。

**逐项核对**（当前 HEAD 实际内容）：

| 卡片列的「必须留着」 | expiry.go | quota.go | refresh.go | 判定 |
|---|---|---|---|---|
| 「⚠️ **抹的是凭据,不是诊断信息**」 | ✅ 第 58-59 行 | ✅ 第 47-49 行 | ⚠️ **本来就没有**（X-13 之前就没有；卡片第 166 行写「三处各自的」，与代码实际不符） | ✅ 没被删（不存在的东西不算删）—— 记 Minor-3 |
| 「⚠️ **判死时这里存的是具体错误码**(如 "refresh_token_invalidated")…」 | — | — | ✅ 第 95-96 行 | ✅ |
| 「⚠️ **两道防线** —— 这道是巡检器侧的(第二道)…」 | — | ✅ 第 44-45 行 | — | ✅ |
| 「ID 不是邮箱」 | ✅ 第 52 行 | ✅ 第 38-39 行 | ✅ 第 90 行 | ✅ |

**规则只写一遍了吗？** —— 卡片给的判据是「**『写入前一律过 util.RedactText』在 `internal/pool` 下只应出现在包级注释里**」，实测：

```
$ grep -rn "写入前一律过 util.RedactText" internal/pool/
internal/pool/store.go:18:  ⚠️ **本包产出的报告 / 失败明细里的每一段文本,写入前一律过 util.RedactText。**
```
⇒ **只有包级一处** ✅。三处字段注释现在统一是**一句指回包级**：
```
internal/pool/expiry.go:55   // ⚠️ **写入前必须过 util.RedactText** —— 规则见**包注释**「报告文本的硬规则」。
internal/pool/quota.go:42    // ⚠️ **写入前必须过 util.RedactText** —— 规则见**包注释**「报告文本的硬规则」。
internal/pool/refresh.go:93  // ⚠️ **写入前必须过 util.RedactText** —— 规则见**包注释**「报告文本的硬规则」。
```
⇒ 与卡片第 162 行给出的示例**逐字同形** ✅。

**包级注释有没有被削弱？** 没有，反而**更清楚**了：新增小标题 `# 报告文本的硬规则` ⇒ 三处字段注释里那句「见包注释『报告文本的硬规则』」**有了可解析的锚点**（改之前包级没有标题，指回去只能靠猜）。四条「为什么」（范围 / 为什么 / 为什么在写入点做 / 为什么写在这里）**一字未动** ✅。
（`gofmt` 校验：`internal/pool/store.go` 去 CRLF 后 `gofmt -d` **无输出** ⇒ 文档注释小标题的写法合法 ✅）

---

### 卡片「明令不许做的」—— 逐条核对 ⇒ **一条没被碰**

| 卡片约束 | 实测 | 判定 |
|---|---|---|
| `util.RedactSecrets` / `RedactProxy` / `RedactProxyCredentials` / `HasProxyCredentials` 的**既有语义**一字不许改 | `internal/util/` 下只有 `text_test.go` 变 | ✅ |
| 掩码标记字面量 `xxxxx` 不许改 | `internal/util/redact.go` 未变（`xxxxx` 仍在 190/219/231 行等处） | ✅ |
| `internal/cliconf` 不许碰 | `git diff --name-only aa47967..6cc07df -- internal/cliconf` ⇒ **空** | ✅ |
| M731 / M734 / M738 / M739 / M741 / M744 不在范围 | diff 涉及的文件只有 `cmd/gateway/worker_test.go`、`internal/util/text_test.go`、`internal/pool/{expiry,quota,refresh,store}.go` ＋ 协调方的 3 个 docs 文件 | ✅ |
| 不许引入真实邮箱 / 口令 / token | diff 里只有 `leaky@example.invalid`、`placeholder-pass`、`127.0.0.1` ⇒ 全是占位值；`grep -Ei "sk-[a-zA-Z0-9]{10}|password=|token=[a-zA-Z0-9]{10}|eyJ"` **无命中** | ✅ |
| `.git-rewrite/` 不许碰 / 不许提交 | 不在 diff 里 | ✅ |
| 提交用显式 pathspec / 不许 `git add -A` | 提交 `6cc07df` 只含上表 6 个代码/文档文件；工作区干净 | ✅ |

---

## 二、代码质量结论

**通过。** 理由：

1. **没有恒真断言**：新增的两条断言都能真红（变异②/③/④ + 变异①，见下）；删掉的那条是**真死分支**（被前两条逻辑蕴含）⇒ 删得对。
2. **没有「只改测试来迁就实现」**：新断言钉的是**卡片指定的契约**（下界从启动时刻起算 / 无首尾空白时两边口径一致），变异②证明它对实现改动**敏感**。
3. **注释在讲「为什么」**：新增注释解释了「为什么不能量相邻两次之差」「为什么 start 要在起 goroutine 之前取」「为什么必然逐字相同」「为什么这条放最前」；**中文**、emoji 标记与周围风格一致；`gofmt` 干净。
4. **失败信息能帮读者定位**：`「循环跑得太快:启动到第 3 次只过了 %v(至少要 %v)」`、`「第 1 次 sweep 来得太晚:启动后过了 %v(不该接近 %v)」`、`「无首尾空白时两边的输出不逐字相同:…」`（并把两边输出都打出来）—— 都含具体数值与判据。
   ⚠️ 两处可改进（见 Minor-1 / Minor-2）。
5. **测试离线**：本卡改的两个用例都不发任何网络请求；`internal/util` 纯函数；`cmd/gateway` 用假 sweep 回调。
6. **不继承 `OPENAI_*`**：本卡改的两个文件里**没有任何 `os.Getenv`**；`cmd/gateway` 整包没有 `OPENAI_*` 引用（全仓只有 `cmd/regtest` 引用，且那边已有显式清空表 `main_test.go:669-679`）⇒ **本卡没有引入继承风险**。

---

## 三、分级问题清单

### 🔴 Critical —— **0 条**

### 🟠 Important —— **0 条**

（没有需要进修复循环的项。唯一接近的是 `firstDelay` 的上界语义，实测余量 700~1000 倍 ⇒ 不够 Important 的门槛。）

### 🟡 Minor —— **4 条**

**Minor-1（`cmd/gateway/worker_test.go:599-601`）** —— `firstDelay` 断言的**失败信息**没告诉读者「先分清两种成因」。
- **事实**：`t.Fatalf("第 1 次 sweep 来得太晚:启动后过了 %v(不该接近 %v)", firstDelay, interval)`
- **为什么重要**：这条红有**两种**成因 —— ①代码把循环体挪到了 tick 之后（真 bug）②**进程被 OS 调度/CPU 配额冻结**（环境抖动）。信息里只说「来得太晚」，读者容易误判成 bug 并去改生产代码。
- **建议改法**：信息里加一句提示，例如
  `「第 1 次 sweep 来得太晚:启动后过了 %v(不该 ≥ %v)——先分清是『循环体被挪到 tick 之后』还是『进程被调度延迟冻结』」`；同时把「不该接近」改成「不该 ≥」（判据是 `>=`，「接近」措辞不准）。

**Minor-2（`cmd/gateway/worker_test.go:592-596`）** —— 下界断言的**容差说明**与真下界的实际关系可以更准。
- **事实**：注释写「留 1 毫秒的容差:定时器的触发时刻可能比名义值早一丁点」。
- **为什么重要**：ticker **不会提前**触发 ⇒ 这个 1ms 容差在数学上**不必要**（留着无害，但注释给了一个站不住的理由，容易让人以为「timer 会提前」是 Go 的行为）。
- **建议改法**：改成「⚠️ **容差只留 1 毫秒**（ticker 实际不会提前触发 ⇒ 这点容差只是保险）—— **不许放大**：放大等于把断言改成恒真」。

**Minor-3（`docs/orchestration/reports/X-14-report.md:76`）** —— 报告里「三处各自的:『抹的是凭据,不是诊断信息』」**与代码实际不符**。
- **事实**：`internal/pool/refresh.go` 的 `RefreshFailure.Reason` 字段**从来没有过**「抹的是凭据,不是诊断信息」那一句（X-13 之前就没有）；expiry.go / quota.go 有。
- **为什么重要**：报告是交付物，写「三处各自的」会让下一个人以为 refresh.go 也有、或者以为实现漏了一处。
- **建议改法**：改成「**expiry.go / quota.go 各自的**:『抹的是凭据,不是诊断信息』（refresh.go 本来就没有这句）」。
  （**实现本身没错** —— 卡片要求的是「不许一起删掉」，实现者没有删任何存在的东西。）

**Minor-4（`internal/pool/{expiry,quota,refresh}.go` 共 7 处）** —— 规则句虽已去重，但**第三种措辞**仍在写点注释里重复同一条规则。
- **事实**（`grep -rn "写入前" internal/pool/`）：
  `expiry.go:174` / `expiry.go:316` / `quota.go:257` / `quota.go:263` / `refresh.go:228` / `refresh.go:237` / `refresh.go:461` 仍写着「⚠️ **写入前过 util.RedactText** —— 报告是产品产物,不许带凭据」这类**同义重复**。
- **为什么重要**：卡片 M743 的**目标**是「同一条规则说了四遍 ⇒ 将来措辞会漂 ⇒ 漂的是凭据面上的东西」。现在**规则句**只写一遍了（卡片判据满足 ✅），但同一规则在**另一种措辞**下还剩 7 遍 ⇒ 漂的口子没完全堵上。
- **建议改法**：**不是本卡的必修项**（卡片只点了三处字段注释，且这 7 处是「写入点就地提醒」，有其价值）⇒ 建议**登记账本**，将来整枝评审（X-4）时把这 7 处也统一成「见包注释『报告文本的硬规则』」。

---

## 四、我跑过的命令与真实输出

### 4.1 工作树内（只读：build / vet / test / gofmt）

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_REFRESH_TOKEN \
        OPENAI_PROXY OPENAI_MAIL_PROXY OPENAI_PROXY_FILE OPENAI_PROXY_API OPENAI_PROXY_API_TOKEN \
        OPENAI_PROXY_STICKY OPENAI_PROXY_TOKEN OPENAI_PASSWORD OPENAI_TOTP_SECRET OPENAI_DEVICE_ID
$ go build ./...        → BUILD_OK（无输出）
$ go vet ./...          → VET_OK（无输出）
$ go test ./... -count=1
ok  gptrgtry/cmd/gateway      6.053s
ok  gptrgtry/internal/pool    6.183s
ok  gptrgtry/internal/util    0.548s
…（37 个包全部 ok，0 FAIL）
```

⚠️ `gofmt -l` 会把本仓库大量文件列出来（`internal/pool/*.go` 等）—— 这是 **checkout 的 CRLF** 造成的假阳性（`core.autocrlf=true`）。逐文件去 CRLF 后再跑 `gofmt -d`：
```
cmd/gateway/worker_test.go  → 无输出
internal/util/text_test.go  → 无输出
internal/pool/expiry.go     → 无输出
internal/pool/quota.go      → 无输出
internal/pool/refresh.go    → 无输出
internal/pool/store.go      → 无输出
```
⇒ 本卡改的 6 个文件**全部 gofmt 干净** ✅

### 4.2 仓库外沙箱（变异 / 延迟注入 / 负载测量）

- 沙箱：`C:/Users/admin/AppData/Local/Temp/x14-rev-mf/repo`（`git archive 6cc07df | tar -x -C …/repo`，**在仓库外**、**目录名唯一**、含 `go.mod` ⇒ 不触发 golang.org/issue/26708）
- 改动方式：**Python 逐字节替换**（锚点命中数必须 = 1，多行锚点按 **CRLF** 编码），还原 = 复制备份 + **sha1 校验**，**没用** `git checkout --` / `git restore` / `git reset`
- 收尾：`diff -r --brief` 与 `git archive` 的参照拷贝 **逐文件一致**（无残留变异），临时探针文件已删

**变异①（卡片指定）**：`worker.go` 的 `time.NewTicker(interval)` → `interval/10`
```
anchor count = 1
--- FAIL: TestWorkerLoopRunsOnInterval (0.02s)
    worker_test.go:595: 循环跑得太快:启动到第 3 次只过了 10.8409ms(至少要 100ms)
=== restore === 7861d31a81246ea77283489a45e9c6529a5c945a（= 原 sha1）
```

**变异②（卡片为 M740(b) 指定）**：`proxyerr.go` 的 `RedactText(text)` → `RedactSecrets(text)`
```
--- FAIL: TestRedactText_SameRedactionAsProxyErrText (0.00s)
    text_test.go:178: 无首尾空白时两边的输出不逐字相同:
         RedactText     = "连库失败: postgres://user:xxxxx@127.0.0.1:1/db, 账号 ***"
         proxyErrText   = "连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db, 账号 ***"
=== restore === dcc15d2056eb990ee91c2b29713ad5950044f28b（= 原 sha1）
```
⇒ **红的正是 M740 的新断言** ⇒ **有牙** ✅

**变异③**：`proxyerr.go` 去掉末尾 `strings.TrimSpace`
```
--- FAIL: TestRedactText_SameRedactionAsProxyErrText (0.00s)
    text_test.go:202: proxyErrText(...) = "  连库失败: postgres://user:xxxxx@127.0.0.1:1/db, 账号 ***  ",想要去掉首尾空白
=== restore === dcc15d2056eb990ee91c2b29713ad5950044f28b
```

**变异④（我加的，验「两边一起变弱」）**：`RedactText` 变恒等
```
--- FAIL: TestRedactText_SameRedactionAsProxyErrText (0.00s)
    text_test.go:185: RedactText 的输出里出现了真实值 "placeholder-pass": "  连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db, 账号 leaky@example.invalid  "
=== restore === f798b819560692f9eac70011e31a8dcb4b88d154
```

**延迟注入探针（三个模型）**：

| 模型 | 新写法（HEAD） | 旧写法（`8efc6e0`） |
|---|---|---|
| ① 第 1 次 sweep 回调晚 30ms | 🟢 `ok gptrgtry/cmd/gateway 0.348s` | 🔴 `worker_test.go:582: 循环跑得太快:第 1 次到第 3 次只过了 70.1323ms(至少要 100ms)` |
| ① 第 1 次 sweep 回调晚 60ms | 🔴 `worker_test.go:605: 第 1 次 sweep 来得太晚:启动后过了 60.3683ms(不该接近 50ms)` | — |
| ② goroutine 起步晚 60ms | 🔴 `worker_test.go:601: 第 1 次 sweep 来得太晚:启动后过了 60.7972ms(不该接近 50ms)` | 🟢 `ok gptrgtry/cmd/gateway 0.436s` |

**负载 / 余量测量**（临时探针，跑完即删）：
```
默认 GOMAXPROCS + 80 忙 goroutine：n=200 p50=0s p90=0s p99=0s max=0s          over25ms=0 over50ms=0
GOMAXPROCS=1                       ：n=200 p50=0s p90=0s p99=135.2µs max=549.4µs over25ms=0 over50ms=0
24 个外部忙进程（> 20 核）满负载    ：n=100 p50=0s p90=0s p99=72.3µs  max=72.3µs  over50ms=0
   └ 同负载下真实用例 -count=30：ok gptrgtry/cmd/gateway 3.316s（第二遍 3.274s）⇒ 0 FAIL
```

**还原后全量**：`go test ./... -count=1` ⇒ **0 FAIL**；沙箱与 `git archive 6cc07df` 参照拷贝 `diff -r` **完全一致**。

---

## 五、无法从 diff / 无法在本卡范围内判定的事项

1. **实现者的原始意图与它自己的变异证据**：实现者 API 超时失联 ⇒ 它当时怎么想的、是否跑过变异**不可复原**。我只能按「已提交的 diff」判定实现本身（**符合协调方的要求**）。
2. **`firstDelay` 断言在真实 CI（容器 CPU 配额 / 虚拟化 steal / Windows 域控机器）上的实际假红率**：本机实测余量 700~1000 倍，但**异构环境的真实分布我没有条件测** ⇒ 该风险只能**登记账本 + 建议在失败信息里点明成因**，不能凭本机数据断言「绝不会红」。
3. **`internal/pool` 里另外 7 处写点注释的同义重复**：卡片只点了三处字段注释 ⇒ 我按「不扩大范围」处理，登记为 Minor-4（**不是**实现缺陷）。
4. **协调方补写的 `X-14-report.md`** 的真实性/完备性我没法对照实现者的原始版本（原件不存在）⇒ 我只核对了它与**代码实际**是否一致（发现 Minor-3 一处措辞不符）。
5. **卡片第 122 行的「白盒依赖」问题**（`RedactText` 与 `proxyErrText` 两条路径共用同一实现 ⇒ 「口径一致」这条断言在**实现不变**时天然成立）：这不是本卡引入的（X-13 的 M736 已裁定为契约）⇒ 本卡**照卡片 (b) 的写法**实现即合规，不另作判罚。

---

## 六、给协调方的建议动作

1. **M742 / M740 / M743 全部 ADDRESSED** ⇒ 三个条目**可以关**（卡片 frontmatter 由协调方统一改）。
2. **账本登记 1 条**（Minor 级别）：
   `M74x` —— `cmd/gateway/worker_test.go` 的 `firstDelay >= interval` 是**上界**断言（阈值 = 一个 interval），实测余量 700~1000 倍；残留风险 = 进程级冻结 > 50ms；建议失败信息点明两种成因、并考虑将来改成「独立用例 + 更宽 interval」以把余量再拉大。
3. **账本登记 1 条**（Minor 级别）：`internal/pool` 7 处写点注释仍以第三种措辞重复报告文本的硬规则 ⇒ 留给 X-4 整枝评审统一。
4. **报告措辞修 1 处**（Minor-3）：协调方补写的 `X-14-report.md` 第 76 行「三处各自的」⇒ 改成「expiry.go / quota.go 各自的」。
5. ⚠️ **本卡验收硬指标复现**：基线 build/vet/全量 test 0 FAIL；`-count=30` 我在**24 进程满负载**下连跑两遍 0 FAIL ⇒ 卡片「连续 30 次全绿」达成 ✅。
