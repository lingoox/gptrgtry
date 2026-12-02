# P3-9 Task 1 报告 —— 策略对象与注入点

- **卡片**：`docs/orchestration/tasks/P3-9.md`
- **Task**：Task 1（策略对象与注入点）—— 只做 ① 策略对象 ② 注入点；端到端测试是 Task 2，**本卡未做**
- **commit**：`ebc88a1`（`feat(pool): 403 阈值策略 —— 默认值、校验与注入点`，初版实现）+ `5698f3d`（`style(pool): threshold 注释标点归一为仓库风格(句号全角,其余半角)`，修复轮 1）
- **工作目录**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **状态**：`DONE`（实现 + 修复轮 1 均已验收；4 条顾虑已由协调方裁定并闭环，见 §五 / §八）

---

## 一、改了哪些文件、每一处改动的「为什么」

本 Task 只**新增**两个文件，**没有修改**任何既有文件（`state.go` / `lease.go` / `errors.go` / `sqlite/**` / `imgapi/**` 一律未动）。

| 文件 | 改了什么 | 为什么 |
|---|---|---|
| `internal/pool/threshold.go`（新，78 行） | `DefaultForbiddenThreshold`（= 3）、`ForbiddenPolicy{Threshold int; Window time.Duration}`、`DefaultForbiddenPolicy()`、`(*ForbiddenPolicy).Validate() error`、`(*ForbiddenPolicy).Apply(*SchedulerOptions) error` | **L2**：阈值与嫌疑窗口总是一起出现，散成两个平铺参数早晚会配错一半 ⇒ 收成一个策略对象。**L3**：默认值 3 / 30 分钟来一个单一来源，下游（P4-1）照抄 `DefaultForbiddenPolicy()` 即可。**L4/L6**：`Apply` 把阈值**原样**写进 `SchedulerOptions`（含 0），窗口只在 `> 0` 时写 —— 0 是「明确不封号」/「用兜底」，不是「用默认值」。**L5**：`Validate` 对负阈值 / 负窗口响亮地失败（0 合法）。 |
| `internal/pool/threshold_test.go`（新，141 行，`package pool_test`） | T1.1 ~ T1.4 共 4 条测试 | **L13**：外部测试包 ⇒ 将来 Task 2 可以 import `internal/pool/sqlite` 做端到端而不产生 import cycle；同包的 `errors_test.go` 也是 `pool_test` ⇒ 无冲突。 |

**关键实现取舍（逐条对应方案决策）：**

- `Apply` 的**顺序**是：先 `opts == nil` 判空 → 再 `Validate()` → **然后才写字段**。
  ⇒ 非法策略**一个字段都不写**（T1.3 钉住）。若先写后校验，非法配置会留下「写了一半」的调度器配置 —— 那是最难查的一类 bug。
- `Apply(nil)` 返回 `errors.New("调度器配置为空")` —— 空指针不是「写不进去就算了」，是编程错误。
- 错误文案**不含任何凭据**（策略里根本没有凭据字段）：`"403 阈值不能为负(当前 %d)"` / `"403 嫌疑窗口不能为负(当前 %s)"`。
  文案**逐字照抄**方案 §三（方案明写「字符串照抄即可，别改逻辑」）。
  ⚠️ **注释**的标点：初版按当时 brief 的明文要求写成全角，**修复轮 1** 已按协调方订正后的约束归一为「句号 `。` 全角 + 逗号/冒号/分号/括号半角」（见 §八）。

---

## 二、每条测试：测试名 + 断言的是什么

文件：`internal/pool/threshold_test.go`（`package pool_test`）

| 编号 | 测试名 | 断言的是什么（逐条） |
|---|---|---|
| T1.1 | `TestDefaultForbiddenPolicy` | ① `pool.DefaultForbiddenThreshold == 3`（**字面量**钉住，避免「常量与构造函数对不上却互相印证」）；② `pool.DefaultSuspectWindow == 30 * time.Minute`；③ `DefaultForbiddenPolicy().Threshold == DefaultForbiddenThreshold`；④ `DefaultForbiddenPolicy().Window == DefaultSuspectWindow`；⑤ 默认策略 `Validate()` 必须通过。**为什么**：默认值要有**单一来源**，下游（P4-1 网关）照抄其中一处不会和另外两处对不上。 |
| T1.2 | `TestForbiddenPolicy_Validate` | ① 负阈值（-1）⇒ **必须报错**，且错误文本里**含阈值数字 `-1`**（运维一眼看出哪个值写错）；② 该错误文本**不含** `@` / `token` / `password` / `cookie`（凭据绝不能进错误文本）；③ 负窗口（-1 分钟）⇒ **必须报错**，且错误文本含 `-1m0s`；④ 零值策略（阈值 0、窗口 0）⇒ **不报错**（0 合法：阈值 0 = 不封号只累计，窗口 0 = 用兜底）。**为什么**：负阈值会让「count >= 阈值」恒成立 ⇒ 第一次 403 就封 —— 那不是「配置写错」，是「静默地做了一件用户没要求的事」，必须响亮地失败（L5）。 |
| T1.3 | `TestForbiddenPolicy_Apply` | ① 合法策略（阈值 5、窗口 45 分钟）`Apply` 后：`opts.ForbiddenThreshold == 5`、`opts.SuspectWindow == 45m`；② `Apply(nil)` ⇒ **报错**；③ 负阈值策略 `Apply` ⇒ **报错**，且**预先填好的两个字段（threshold=7、window=10m）一个都没被改**（不能写一半）；④ 窗口为 0 的策略 ⇒ **不覆盖**已有窗口（12m 保持不变），但阈值仍原样写入（2）。**为什么**：注入必须是**全有或全无**；窗口 0 的含义是「用兜底」，不是「窗口为零」。 |
| T1.4 | `TestForbiddenPolicy_ApplyKeepsZeroThreshold` | 阈值 0 的策略 `Apply` 后，`opts.ForbiddenThreshold` **仍是 0**（失败信息里同时打印实际值与默认阈值 3 便于对比）。**为什么**：钉住 **L4** —— 「明确不封号」绝不能被悄悄换成「默认封号」；一旦换成 3，用户设的「永不封号」就变成「第 3 次 403 封号」且**没有任何报错**。 |

> 本 Task **没有**覆盖 §五 的 T2.1~T2.8（端到端）—— 那是 Task 2 的范围，本卡未做（见 §六）。

---

## 三、变异自证（M1 ~ M4）

脚本：`D:/tmp/p39mut/mutate.py`（**临时工具，用完即删，不在仓库里**）。
规则遵守情况：
- 每次变异先打印 **锚点命中次数**，命中数 ≠ 1 立即中止（账本 M234）；
- 还原方式 = **pristine 副本 `cp` 回去 + md5sum 校验**，**全程未用 `git checkout --`**；
- pristine 副本 md5 = `5c5c6188f6c6cc7be5b9c8d32c3cef3e`（变异前后一致）。

### M1 —— `Apply` 里把阈值改成「<= 0 就用默认值」

- **锚点**：`\topts.ForbiddenThreshold = p.Threshold\n`（命中 **1** 次）
- **改法**：在其后追加 `if p.Threshold <= 0 { opts.ForbiddenThreshold = DefaultForbiddenThreshold }`
- **变红的测试**：`TestForbiddenPolicy_ApplyKeepsZeroThreshold`
- **红因**：`threshold_test.go:138: 阈值 0 必须原样传下去（0）；实际得到 3（默认阈值是 3）`
  ⇒ 正是「不封号」被悄悄变成「默认封号」（L4/L6）。
- **还原**：`还原校验: target=5c5c6188f6c6cc7be5b9c8d32c3cef3e pristine=5c5c6188f6c6cc7be5b9c8d32c3cef3e 一致 OK`

### M2 —— `Validate` 删掉负数检查

- **锚点**：两段负数检查（`p.Threshold < 0` 块 + `p.Window < 0` 块），命中 **1** 次
- **改法**：**第一次尝试**是把这两块整段删掉 ⇒ 结果 `FAIL gptrgtry/internal/pool [build failed]`。
  ⚠️ **红因与 §六 不符**：`fmt` 变成「导入未使用」⇒ 编译失败，红因是编译错误、不是「负阈值不再报错」⇒ **判定红因失真，不算数**。
  ⇒ **改成等价的 `if false { ... }`**（检查逻辑等价于被删掉，`fmt` 仍被引用）后重跑。
- **变红的测试**：`TestForbiddenPolicy_Validate`（另有 `TestForbiddenPolicy_Apply` 一并红）
- **红因**：`threshold_test.go:46: 负阈值必须报错；实际校验通过`（+ `threshold_test.go:105: 负阈值必须报错；实际返回 nil`）
  ⇒ 正是「负阈值不再报错 ⇒ 静默封号」（L5）。
- **还原**：`还原校验: target=5c5c6188f6c6cc7be5b9c8d32c3cef3e pristine=5c5c6188f6c6cc7be5b9c8d32c3cef3e 一致 OK`

### M3 —— `DefaultForbiddenThreshold` 改成 2

- **锚点**：`const DefaultForbiddenThreshold = 3`（命中 **1** 次）→ 改成 `= 2`
- **变红的测试**：`TestDefaultForbiddenPolicy`
- **红因**：`threshold_test.go:17: 默认 403 阈值应为 3；实际得到 2`
- **还原**：md5 与 pristine 一致（`…3cef3e 一致 OK`）

### M4 —— `Apply` 不写窗口（只写阈值）

- **锚点**：`\tif p.Window > 0 {\n\t\topts.SuspectWindow = p.Window\n\t}\n`（命中 **1** 次）→ 整段删掉
- **变红的测试**：`TestForbiddenPolicy_Apply`
- **红因**：`threshold_test.go:93: 窗口应写进 opts.SuspectWindow（45m）；实际得到 0s`
  ⇒ 窗口没进调度器配置 ⇒ 调度器会用兜底的 30 分钟，而不是策略给的值。
- **还原**：md5 与 pristine 一致（`…3cef3e 一致 OK`）

**脚本最终输出**：`全部 4 条变异均已变红并还原`。

### ⚠️ 与 §六 的一处差异（M4 的红因归属）

§六 说 M4 会让 **T2.1** 红（`TestReleaseForbiddenBelowThresholdSuspects`）。本 Task 只交付 T1.1~T1.4，**T2.1 尚不存在**，所以 M4 在本卡里让 **T1.3** 红。
**根因一致**（都是「Apply 没把窗口写进 `SchedulerOptions` ⇒ 实际用的是兜底 30 分钟」），只是「最早能抓住它的测试」在 Task 1 阶段是 T1.3；等 Task 2 的 T2.1 落地后，M4 会**同时**让 T1.3 与 T2.1 变红。
⇒ **协调方已接受并订正方案 §六**：M4 现在写的是「红 **T1.3**（Task 2 落地后 **T2.1** 也会红）」。

---

## 四、验收命令与结果

全部在 worktree 根目录执行：

```
$ go build ./...                                  → 通过（无输出）
$ go vet ./...                                    → 通过（无输出）
$ go test ./... -count=1                          → 21 个包全 ok（internal/pool ok 3.399s；无 FAIL）
$ git show :internal/pool/threshold.go | gofmt -d → 空（干净）
$ git show :internal/pool/threshold_test.go | gofmt -d → 空（干净）
$ git show :internal/pool/threshold.go | file -   → Unicode text, UTF-8 text（索引里是 LF ✓）
$ git status --short                              → 只有 A internal/pool/threshold.go / A internal/pool/threshold_test.go
```

新增测试数：**4 条**（T1.1~T1.4），全部通过。变异 **4 条**（M1~M4）全部按预期变红并还原。

**临时工具**：`D:/tmp/p39mut/`（mutate.py + pristine 副本）已删除；仓库内没有留下任何临时文件（`git status` 干净，除本 Task 两个新文件外）。

---

## 五、与方案 / 账本对不上的地方（**未擅自改动方案，交协调方裁定**）

### 5.1 ⚠️ 账本 M294 说「仓库既有风格是**全角**中文标点」，但 `internal/pool` 的既有文件其实是**半角**

方案 §三 与 brief 都要求「`threshold.go` 的注释必须用全角中文标点」，理由是「仓库既有风格是全角（`internal/pool/state.go` 等现有文件清一色全角，账本 M294）」。
**实测与该理由不符**（在 worktree 里逐文件统计）：

```
internal/pool/state.go  ：全角「，」0 处；「汉字 + 半角 ,」13 处
internal/pool/lease.go  ：全角「，」0 处；「汉字 + 半角 ,」28 处
internal/pool/errors.go ：全角「，」0 处；「汉字 + 半角 ,」14 处
internal/pool/quota.go  ：全角「，」0 处；「汉字 + 半角 ,」15 处
（state.go 的标点分布：':' 81、'.' 77、',' 74、'。' 61 —— 逗号是半角，句号是全角）
全仓 105 个含中文标点的 .go 文件里，只有 11 个含全角「，」
```

例（`internal/pool/state.go:100` 原文）：`// ⚠️ **<= 0 表示「不封号,只累计」** —— suspect 一直挂着,到期回 fresh。` —— **逗号是半角**，句号是全角。

**我的处理（初版）**：按 brief 与账本 M294 的明文要求执行 —— 注释用**全角**中文标点。
⇒ 后果：新文件与同包的 `state.go` / `lease.go` 在**逗号风格上不一致**（新文件全角、老文件半角）。

**⇒ 协调方裁定（已闭环，见 §八「修复轮 1」）**：**本报告的顾虑成立**，协调方确认账本 **M294 的前提是错的**（当时只数了全角标点就下断言，没同时数半角），
已订正账本（新增 **M299** 写正确定义、**M300** 记归一；**M297 回退**、**M298 判定接受**），
并把全局约束改成：**句号 `。` 全角，逗号/冒号/分号/括号一律半角**。
⇒ 两个新文件已在**修复轮 1** 里归一（见 §八）。**「按 brief 明文要求写全角」是服从指令，不是实施者的错。**

### 5.2 §六 M2 的「删掉负数检查」会因 `fmt` 变成未使用导入而**编译失败**

已在 §三 M2 里详述：按字面「删掉两段检查」得到的是 `[build failed]`，红因与 §六 写的「负阈值不再报错 ⇒ 静默封号」不符（那只是「红」，不是「被断言抓住」）。
本卡用**等价的 `if false { ... }`** 变体重跑，得到断言级红因。
⇒ **协调方已接受并改写方案 §六**：M2 现在写成「把负数检查改成**恒假**（如 `if false { ... }`）」⇒ 红因回到断言级。本卡跑出的红因证据**有效**。

### 5.3 卡片「交付物」列了 `internal/pool/errors.go`

按 brief 的**明确**指示（`errors.go` 是 P3-8 的产物、本卡只读不改；本卡允许的方向只有「新增 `threshold.go` 与 `threshold_test.go`」），本卡**未触碰** `errors.go`。

---

## 六、没有验证但认为有风险的地方

1. **端到端链路整体未验证**（T2.1~T2.8 未做，属 Task 2；协调方裁定：注入链由 **T2.5** 钉死、「阈值 0 ⇒ 不封号」由 **T2.4** 钉死，本卡不补测）。
   ⇒ `Apply` 写进 `SchedulerOptions.ForbiddenThreshold` 之后，`Scheduler.Release`（`internal/pool/lease.go:230-234`）是否真的把它带到 `Params`、再被 `state.go:218` 的 `p.ForbiddenThreshold > 0 && count >= p.ForbiddenThreshold` 用上，**本卡没有端到端证据**（只读了代码）。
   特别注意 **L4 的一处潜在冲突**：`lease.go:230` 的回落是「`params.ForbiddenThreshold <= 0` ⇒ 用调度器配的值」。
   ⇒ 调度器配的值若为 0（明确不封号），回落后仍是 0，行为正确；但若有人**只**调 `Apply` 而 `Params.ForbiddenThreshold` 传了 0，回落会用调度器的值 —— 语义一致，只是 Task 2 必须把这条链钉死。
2. **「阈值 0 原样传下去」只在 `Apply` 这一层被钉住**：`NewScheduler` 对 `forbiddenThreshold` **确实没有兜底**（`lease.go:56` 直接取 `opts.ForbiddenThreshold`，只有 `ttl` 与 `suspectWindow` 有兜底）—— 与 L4 要求一致。**我没有改 `lease.go`**（本卡禁止），也没有为「`NewScheduler` 不兜底阈值」写测试（协调方裁定：那条断言**本卡写不出来** —— `forbiddenThreshold` 是未导出字段，外部测试包 `pool_test` 读不到；改由 Task 2 的 **T2.4**（阈值 0 连打 5 次 403 ⇒ 永不 `banned`）与 **T2.5**（默认策略接上 ⇒ 第 3 次封）端到端钉死）。
3. **错误文案的「不含凭据」断言是弱断言**：只检查了 `@` / `token` / `password` / `cookie` 四个子串。策略对象里本来就没有凭据字段，所以这条断言基本是「防未来的回归」，不是「防现在的缺陷」。
4. **`Apply` 忽略 `opts` 里已有的 `ForbiddenThreshold`**：它**覆盖**而不是合并。这是 L6 的要求（阈值原样写），但如果调用方先 `Apply` 再手改 `opts`，会与策略脱节 —— 由调用方负责，本卡不管。
5. **工作区行尾**：新文件在工作区是 LF（`gofmt -l` 干净），而 `internal/pool` 的老文件在工作区是 CRLF。索引里两者都是 LF（`autocrlf=true` 归一化），**提交内容无差异**；等下次 checkout 时新文件会变成 CRLF，与同包一致。
6. **没有验证 `internal/pool` 仍不 import `internal/imgapi` / `internal/pool/sqlite`** —— 本卡新增的两个文件只 import 标准库 + `gptrgtry/internal/pool`（测试文件），未破坏边界；仓库里也没有本地 import 闭包守卫可跑（那类守卫在 P3-8 的报告里提到过，但不在本仓库中作为可执行检查存在）。

---

## 七、给下游的提醒（**未改方案，仅转述**）

- §七 第 1 条（P4-1 网关）：默认阈值取 `pool.DefaultForbiddenPolicy()`，**别在网关里再抄一个 3**；接线方式是 `pool.ForbiddenPolicy{...}` ⇒ `Apply(&opts)` ⇒ `pool.NewScheduler`。
- ⚠️ **P4-1 不要自己写第二份「403 几次封号」的判定** —— 那是 `internal/pool/state.go` 的事。
- ⚠️ P4-1 若想「明确不封号」，请显式写 `pool.ForbiddenPolicy{Threshold: 0}` 并 `Apply` —— **不要**靠「不设置阈值」来实现（`Apply` 会把 0 原样写下去，这正是 T1.4 钉住的行为）。

---

## 八、修复轮 1 —— 注释标点归一为仓库风格

**触发**：协调方对 §五.1 / §五.2 / §六 的 4 条顾虑做出裁定（顾虑 1 成立：规格写错了；顾虑 2/3/4 接受，规格已订正，本卡不用补测）。

### 8.1 改了什么文件的哪些行、为什么

只改了**两个新文件里的注释标点**，**逻辑、标识符、字符串一个字没动**：

| 文件 | 改动 | 为什么 |
|---|---|---|
| `internal/pool/threshold.go` | **18 行注释**的标点：`，`→`,`、`；`→`;`、`：`→`:`、`（`→`(`、`）`→`)`；**`。` 保持全角**、`、`（顿号）保持全角 | 协调方裁定：仓库既有风格是「句号 `。` 全角 + 逗号/冒号/分号/括号一律半角」（账本 M299/M300）。新文件必须与同包 `state.go` / `lease.go` / `errors.go` / `quota.go` 一致 |
| `internal/pool/threshold_test.go` | **19 行注释**同上归一 | 同上（测试文件的中文注释同样属于仓库风格范围） |

**改动方式**：脚本 `D:/tmp/p39style/style_fix.py`（临时工具，用完即删、不在仓库里），
**只处理「去掉行首空白后以 `//` 开头的整行注释」**，逐字符替换 `，；：（）` → `,;:()`。

**「没动逻辑」的证据**（脚本跑完当场比对备份）：

```
$ diff <(grep -v "^\s*//" /tmp/threshold.go.bak) <(grep -v "^\s*//" internal/pool/threshold.go)
threshold.go 非注释行完全一致
$ diff <(grep -v "^\s*//" /tmp/threshold_test.go.bak) <(grep -v "^\s*//" internal/pool/threshold_test.go)
threshold_test.go 非注释行完全一致
```

⇒ **代码行与字符串（含 `fmt.Errorf("403 阈值不能为负(当前 %d)")`、测试里的失败文案）逐字未变**。

**归一后的标点统计**（注释行内）：

```
internal/pool/threshold.go       ：全角，0 ；全角；0 ；全角：0 ；全角（0 ；全角）0 ；。17 ；、2
internal/pool/threshold_test.go  ：全角，0 ；全角；0 ；全角：0 ；全角（0 ；全角）0 ；。16 ；、7
```

⇒ 与同包老文件的分布（`。` 全角、其余半角）一致。

**额外一致性检查**：`internal/pool/threshold.go` 现在与方案 §三 的参考实现**逐字节一致**（协调方已订正 §三 的注释标点）：

```
$ python -c "...对比方案 §三 代码块与工作区文件..."
完全一致
```

### 8.2 重跑了哪些命令、输出

```
$ gofmt -l internal/pool/threshold.go internal/pool/threshold_test.go
（空 ⇒ 工作区格式干净）

$ go build ./...            → 通过（无输出）
$ go vet ./...              → 通过（无输出）
$ go test ./... -count=1    → 21 个包全 ok（internal/pool ok 3.219s；无 FAIL）

$ git show :internal/pool/threshold.go | gofmt -d        → 空
$ git show :internal/pool/threshold_test.go | gofmt -d   → 空
$ git show :internal/pool/threshold.go | file -          → Unicode text, UTF-8 text（索引里是 LF ✓）
```

**变异 M1~M4 复跑**（标点改动只碰注释，锚点全在代码里 ⇒ 结论应不变；复跑确认，脚本 `D:/tmp/p39style/mutate.py`，
pristine md5 = `f54a98d1b1bf6743fa66ee505d5fccb6`）：

```
[M1] 锚点命中次数：1 → --- FAIL: TestForbiddenPolicy_ApplyKeepsZeroThreshold
     阈值 0 必须原样传下去（0）；实际得到 3（默认阈值是 3）
     还原校验: target=f54a98d1b1bf6743fa66ee505d5fccb6 pristine=… 一致 OK
[M2] 锚点命中次数：1 → --- FAIL: TestForbiddenPolicy_Validate（+ TestForbiddenPolicy_Apply）
     负阈值必须报错；实际校验通过 / 负阈值必须报错；实际返回 nil
     还原校验: … 一致 OK
[M3] 锚点命中次数：1 → --- FAIL: TestDefaultForbiddenPolicy
     默认 403 阈值应为 3；实际得到 2
     还原校验: … 一致 OK
[M4] 锚点命中次数：1 → --- FAIL: TestForbiddenPolicy_Apply
     窗口应写进 opts.SuspectWindow（45m）；实际得到 0s
     还原校验: … 一致 OK
全部 4 条变异均已变红并还原
```

### 8.3 提交

```
$ git add internal/pool/threshold.go internal/pool/threshold_test.go     # 显式路径，未用 git add -A
$ git commit -m "style(pool): threshold 注释标点归一为仓库风格(句号全角,其余半角)
    Co-Authored-By: Claude Code <noreply@anthropic.com>"
[worktree-feature+p2-imgapi-fingerprint-templates 5698f3d] style(pool): threshold 注释标点归一为仓库风格(句号全角,其余半角)
 2 files changed, 37 insertions(+), 37 deletions(-)
```

⇒ **37 增 37 删**（纯标点替换，无增删行）。

**未碰**：`internal/pool/errmap/errmap.go`（协调方已归一）、`internal/pool/state.go`、`internal/pool/lease.go`、
`internal/pool/errors.go`、`internal/pool/sqlite/**`、`internal/imgapi/**`、卡片 `docs/orchestration/tasks/P3-9.md`（状态由协调方改写）。
**临时工具**：`D:/tmp/p39style/`（style_fix.py + mutate.py + pristine 副本）已删除。

---

## 九、修复轮 2 —— 加固 T1.4（I-1）+ 补 M1b 变异 + 文档措辞（M-1）

**触发**：Task 1 任务评审（规格 ✅ / 质量 ✅ / 无 Critical）开了 **1 条 Important（I-1）** ⇒ 修复轮 2。
评审结论是「**实现本身落地正确**，问题在测试强度」⇒ **实现逻辑一个字没改**。

**commit**：`0154ba26242bd39baf531d1c9128d170f4c34569`
（`test(pool): 加固 T1.4(预填非零阈值才断言被清零)并补 M1b 变异`，2 files changed, 13 insertions(+), 5 deletions(-)）

### 9.1 I-1 —— 加固 T1.4（`internal/pool/threshold_test.go`）

**问题**：原 T1.4 用**零值** `opts := pool.SchedulerOptions{}` 起手，断言「Apply 后阈值 == 0」。
⇒ 断言在两种实现下**都成立**：原实现（无条件写 0）⇒ 0 ✓；变异体「只在 `> 0` 时写」⇒ **不写、仍是 0** ⇒ **照样绿**。
⇒ 评审推演：T1.1/T1.2 根本不调 `Apply`；T1.3 的阈值取 5 和 2（都 > 0）、负阈值那条走报错分支
⇒ **该变异体会让 4 条测试全绿**，而它恰恰违反 L6 的明文（「把阈值**原样**写进 `SchedulerOptions`，**包括 0**」）。

**改法**（评审给的一行方案，实现照此落地）：

```go
// 改前：opts := pool.SchedulerOptions{}
// 改后：opts := pool.SchedulerOptions{ForbiddenThreshold: pool.DefaultForbiddenThreshold}
opts := pool.SchedulerOptions{ForbiddenThreshold: pool.DefaultForbiddenThreshold}
p := pool.ForbiddenPolicy{Threshold: 0, Window: 10 * time.Minute}
// Apply 之后断言 opts.ForbiddenThreshold == 0
```

**为什么这样才有鉴别力**：零值起步时「写 0」与「不写」的**可观测结果完全相同**（都是 0）⇒ 断言没区分力；
预填 3 之后，**只有「原样写 0」才能把 3 清掉**，「不写」的实现会把 3 留在原地 ⇒ 被断言抓住。
现实场景正是评审说的那个：网关先用默认值建好 `opts`（3），再拿配置里的 `ForbiddenPolicy{Threshold: 0}` 去 `Apply`
⇒ 变异体下 3 被留下 ⇒ 用户明确要的「永不封号」变成「第 3 次 403 封号」，且**没有任何报错**。

**同时补了意图注释**（在 T1.4 的函数注释里，写明「为什么必须预填」，避免后人「顺手」改回零值）：
「⚠️ **opts 必须预填成非零阈值**：从零值起步的话,断言「Apply 之后是 0」在「原样写 0」与「压根不写」两种实现下**都成立** ⇒ 没有鉴别力。」

**失败文案**同步改成能一眼看出「本该被清成 0，却留了 3」：
`阈值 0 必须原样写下去,把调用方已有的 3 清成 0；实际得到 3`（字符串，非注释）。

### 9.2 新增变异 **M1b**（方案 §六 已加进规格）

**变异**：`Apply` 里改成「**只在 `> 0` 时**才写阈值」
（`opts.ForbiddenThreshold = p.Threshold` ⇒ `if p.Threshold > 0 { opts.ForbiddenThreshold = p.Threshold }`）。
**锚点命中次数：1**。

**结果**：

```
[M1b] 变异：Apply 里改成「只在 > 0 时才写阈值」
    预期变红的测试：TestForbiddenPolicy_ApplyKeepsZeroThreshold
    预期红因：0 被忽略（不写 ⇒ 调用方已有的阈值留在原地）
    锚点命中次数：1
    go test 退出码：1
    断言失败详情：threshold_test.go:145: 阈值 0 必须原样写下去,把调用方已有的 3 清成 0；实际得到 3
    --- FAIL: TestForbiddenPolicy_ApplyKeepsZeroThreshold (0.00s)
    ✓ 变异后测试变红
    还原校验: target=a04a7f733ac642d0a77be18abb0caef3 pristine=a04a7f733ac642d0a77be18abb0caef3 一致 OK
```

⇒ **断言级红因**（不是编译失败、不是「没报错」），与 §六 一致。

⚠️ **一条要说明的事实**：M1 与 M1b 红在**同一条断言、同一句失败信息**（都是「实际得到 3」）。
**这不是漏网**：两者的**可观测状态确实相同**（阈值都停在 3 —— M1 是「写了默认值 3」，M1b 是「没写、预填的 3 还在」），
但它们是**两个不同的失败模式**（一个把 0 换成默认值，一个把 0 忽略掉），**两个都被抓住**。
（若要靠失败信息区分这两者，需要预填一个**不等于** `DefaultForbiddenThreshold` 的值；评审给的一行方案用的是 3，本卡照办。）

### 9.3 M-1 —— 两处**文档措辞**（`internal/pool/threshold.go`，**只改注释**）

**问题**：实际行为是 `Apply` 在 `Window == 0` 时**根本不动** `opts.SuspectWindow`；
只有当调用方的 `opts.SuspectWindow` 本来就是 0 时，结果才是 `DefaultSuspectWindow`（`lease.go:64-66` 兜底）。
⇒ 原措辞「`0 ⇒ DefaultSuspectWindow`」/「`0` 表示「用兜底」」**会误导调用方**（下一个消费者就是 P4-1 网关接线）。

**改前 → 改后**（两处，均为注释）：

| 位置 | 改前 | 改后 |
|---|---|---|
| `ForbiddenPolicy.Window` 字段注释 | `// ⚠️ 0 ⇒ DefaultSuspectWindow(state.go 里已有)。` | `// ⚠️ 0 ⇒ **不动** opts.SuspectWindow(调用方没设过时,`<br>`// 由 NewScheduler 兜底为 DefaultSuspectWindow)。` |
| `Apply` 的函数注释 | `// ⚠️ **窗口只在 > 0 时写** —— 0 表示「用兜底」,不是「窗口为零」。` | `// ⚠️ **窗口只在 > 0 时写** —— 0 表示**不动**调用方设的值,不是「窗口为零」。` |

**标识符、字符串、逻辑一个字都没动**（本轮 diff：`threshold.go` 5 行改动 = 2 处注释各删 1 行/增 1~2 行；无代码行变化）。

⚠️ 改完之后 `threshold.go` **不再与方案 §三 逐字相同** —— 这是**预期的**；
协调方会在交回后把方案 §三 同步成本卡这份（保持「方案 == 实现」不变式）。**本卡没有改任何方案/卡片文件。**

### 9.4 跑了哪些命令、输出

```
$ gofmt -l internal/pool/threshold.go internal/pool/threshold_test.go
（空 ⇒ 工作区格式干净）

$ go build ./...                      → 通过（无输出）
$ go vet ./...                        → 通过（无输出）
$ go test ./... -count=1              → 全部 ok（过滤 ok/no test files 后无任何 FAIL 行）
$ go test ./internal/pool/... -count=1 → internal/pool 3.395s / errmap 0.541s / imgquota 0.175s / sqlite 2.899s，全 ok

$ git show :internal/pool/threshold.go | gofmt -d       → 空
$ git show :internal/pool/threshold_test.go | gofmt -d  → 空
```

**变异 M1 / M1b / M2 / M3 / M4 五条全跑**（脚本 `D:/tmp/p39fix2/mutate.py`，pristine md5 = `a04a7f733ac642d0a77be18abb0caef3`，
**全程未用 `git checkout --`**，每条都打印锚点命中次数且命中数 = 1）：

```
[M1 ] 锚点命中次数：1 → --- FAIL: TestForbiddenPolicy_ApplyKeepsZeroThreshold
      阈值 0 必须原样写下去,把调用方已有的 3 清成 0；实际得到 3
      还原校验: target=a04a7f733ac642d0a77be18abb0caef3 pristine=… 一致 OK
[M1b] 锚点命中次数：1 → --- FAIL: TestForbiddenPolicy_ApplyKeepsZeroThreshold
      阈值 0 必须原样写下去,把调用方已有的 3 清成 0；实际得到 3
      还原校验: target=a04a7f733ac642d0a77be18abb0caef3 pristine=… 一致 OK
[M2 ] 锚点命中次数：1 → --- FAIL: TestForbiddenPolicy_Validate（+ TestForbiddenPolicy_Apply）
      负阈值必须报错；实际校验通过 / 负阈值必须报错；实际返回 nil
      还原校验: target=a04a7f733ac642d0a77be18abb0caef3 pristine=… 一致 OK
[M3 ] 锚点命中次数：1 → --- FAIL: TestDefaultForbiddenPolicy
      默认 403 阈值应为 3；实际得到 2
      还原校验: target=a04a7f733ac642d0a77be18abb0caef3 pristine=… 一致 OK
[M4 ] 锚点命中次数：1 → --- FAIL: TestForbiddenPolicy_Apply
      窗口应写进 opts.SuspectWindow（45m）；实际得到 0s
      还原校验: target=a04a7f733ac642d0a77be18abb0caef3 pristine=… 一致 OK
全部 5 条变异均已变红并还原
```

**提交**（显式路径spec，未用 `git add -A`）：

```
$ git add internal/pool/threshold.go internal/pool/threshold_test.go
$ git commit -m "test(pool): 加固 T1.4(预填非零阈值才断言被清零)并补 M1b 变异
    Co-Authored-By: Claude Code <noreply@anthropic.com>"
[worktree-feature+p2-imgapi-fingerprint-templates 0154ba2] test(pool): 加固 T1.4(预填非零阈值才断言被清零)并补 M1b 变异
 2 files changed, 13 insertions(+), 5 deletions(-)
```

**未碰**：`internal/pool/errmap/**`、`internal/pool/errors.go`、`internal/pool/state.go`、`internal/pool/lease.go`、
`internal/pool/sqlite/**`、`internal/imgapi/**`、任何方案/卡片文件（`docs/superpowers/plans/**`、`docs/orchestration/tasks/**`）。
**临时工具**：`D:/tmp/p39fix2/`（mutate.py + pristine 副本）已删除。

---

## 十、修复轮 3 —— 测试文件里的窗口措辞归一（M-1 的残留）

**触发**：修复轮 2 的定向复审 —— **I-1 已关闭 ✅ / M-1 已关闭 ✅ / 未引入新问题**；
复审只留下一条 **Minor**：M-1 在 `threshold.go` 改掉了，但**测试文件里的同类措辞没跟着改**。
⇒ 这**不是新问题**，是 M-1 修了一半的残留 ⇒ 协调方授权进修复轮 3。

**commit**：`7cbc7b0ae2fb0482dcd22b4216226b9eff3bb4a7`
（`test(pool): 统一 threshold_test.go 的窗口措辞,与 threshold.go 口径一致`，1 file changed, 4 insertions(+), 2 deletions(-)）

### 10.1 改了什么、为什么

只改 `internal/pool/threshold_test.go` 的**两处注释**（**纯注释，零行为影响**）：

| 位置 | 改前 | 改后 |
|---|---|---|
| T1.2 内（原 `:69`） | `// 0 都合法:阈值 0 = 「不封号,只累计」;窗口 0 = 「用兜底」。` | `// 0 都合法:阈值 0 = 「不封号,只累计」;窗口 0 = 「不动调用方已设的窗口」`<br>`// (调用方没设过时,由 NewScheduler 兜底为 DefaultSuspectWindow)。` |
| T1.3 内（原 `:112`） | `// 窗口为 0 ⇒ 不覆盖已有窗口(0 的含义是「用兜底」,不是「窗口为零」)。` | `// 窗口为 0 ⇒ 不动调用方已设的窗口(0 的含义是「不动」,不是「窗口为零」;`<br>`// 调用方没设过时,由 NewScheduler 兜底为 DefaultSuspectWindow)。` |

**为什么**：复审指出的问题成立 —— 严格说「用兜底」只在**调用方本来就没设窗口**时才成立；
而**同一个函数（T1.3）下面**的断言（`opts3.SuspectWindow != 12 * time.Minute`）恰恰是「**不覆盖**调用方已设的 12m」
⇒ **注释与断言在同一段里口径相反**，读者会被带偏成「`Apply` 会把窗口设成默认值」。
`threshold.go:66` 与 `lease.go:64-66` 已在修复轮 2 统一成「不动调用方设的值」⇒ 测试注释同步到同一口径。

**「只改了注释」的证据**（当场与 HEAD 版本比对非注释行）：

```
$ diff <(git show HEAD:internal/pool/threshold_test.go | grep -v "^\s*//") <(grep -v "^\s*//" internal/pool/threshold_test.go)
非注释行完全一致(只改了注释)

$ git diff --stat
 internal/pool/threshold_test.go | 6 ++++--
 1 file changed, 4 insertions(+), 2 deletions(-)

$ grep -n "用兜底" internal/pool/threshold_test.go internal/pool/threshold.go
无残留
```

**顺手确认（复审要求的第 3 点）**：改完之后，T1.3 里注释说的是「**不动**调用方已设的窗口」，
下面的断言是「窗口为 0 时不该覆盖已有窗口（12m）」⇒ **口径一致，不再相反**。
T1.2 的注释同样与它下面的断言（「阈值 0、窗口 0 必须合法」）一致。

### 10.2 跑了哪些命令、输出

```
$ gofmt -l internal/pool/threshold_test.go
（空 ⇒ 工作区格式干净）

$ go build ./...                      → 通过（无输出）
$ go vet ./...                        → 通过（无输出）
$ go test ./... -count=1              → 全部 ok（过滤 ok/no test files 后无任何 FAIL 行）

$ git show :internal/pool/threshold_test.go | gofmt -d   → 空（索引 LF 干净）
```

**提交**（显式路径spec，未用 `git add -A`）：

```
$ git add internal/pool/threshold_test.go
$ git commit -m "test(pool): 统一 threshold_test.go 的窗口措辞,与 threshold.go 口径一致
    Co-Authored-By: Claude Code <noreply@anthropic.com>"
[worktree-feature+p2-imgapi-fingerprint-templates 7cbc7b0] test(pool): 统一 threshold_test.go 的窗口措辞,与 threshold.go 口径一致
 1 file changed, 4 insertions(+), 2 deletions(-)
```

**未碰**：`internal/pool/threshold.go`（已定稿）、`internal/pool/errmap/**`、`internal/pool/errors.go`、
任何方案/卡片文件、任何实现文件。
**未重跑变异**：本轮只改注释，断言与实现一字未动 ⇒ M1/M1b/M2/M3/M4 的结论不受影响（上一轮的证据见 §九.4）。
