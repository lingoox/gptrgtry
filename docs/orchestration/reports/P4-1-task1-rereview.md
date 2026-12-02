# P4-1 Task 1 复审（fix 轮 1）

- **复审对象**：fix 轮 1 的**那一小段**（BASE `963b771` → HEAD `8dece31`），**不重审整个 Task 1**。
- **工作目录**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **唯一待修项**：任务评审的 **I-1**（`internal/gateway/openai_test.go` 里「Model 缺省落定」没有任何用例咬住）。
- **协调方指定的改法**（**评审原来的 T1.10 改法已被协调方驳回，不作为缺陷**）：
  1. T1.4 的空 model 分支改成断言**解析结果** `req.Model == ModelAuto`；
  2. T1.10 里与 `opts.Model != ModelAuto` 重复的 `req.UpstreamModel() != ModelAuto` 删掉；
  3. 新增两条变异 **P41-M11**（删 Model 缺省落定 ⇒ T1.4 红）与 **P41-M12**（`UpstreamModel()` 改成透传 ⇒ T1.10 红）。
- **复审方式**：**读真实代码 + 自己动手重跑**（不是只读 diff）。
  把 `git archive HEAD` 抽到**仓库外**的 `D:/tmp/p41rereview/`（三份副本：`base` / `m11` / `m12`，另加一份 `m13` 跑组合变异），
  在副本里施加变异、**锚点先打印命中次数（≠1 立即中止）**、还原用 **pristine 副本 `cp` 回去 + md5 校验**、
  **全程没用 `git checkout --`**；**没有改动工作区里的 `internal/gateway/`**；临时副本与探针脚本**已删除、不提交**。
  另做了 brief §3.1 的**归一化逐字比对**、索引版 `gofmt -d`、全仓 `build/vet/test`、标点口径脚本扫描。

---

## 一、三条问题的结论

| 问题 | 结论 |
|---|---|
| **1. I-1 关闭了吗?** | ✅ **关闭** —— 亲自跑出来的红→绿证据见 §二。 |
| **2. fix 轮 1 有没有引入新问题?** | ✅ **没有新 Critical / 新 Important**（**0 Critical / 0 Important / 3 Minor**，逐条见 §三）。 |
| **3. 实施者报告末尾「fix 轮 1」一节的证据是否属实?** | ✅ **属实** —— 抽了一条（P41-M11）亲自复跑，**逐字对得上**；另抽查了 P41-M12、锚点次数、md5、勘误（§四）。 |

---

## 二、I-1 的关闭证据（**复审自己跑出来的**，不是引用实施者的输出）

### 2.1 前置：pristine 副本基线

```
$ git archive HEAD | tar -x -C D:/tmp/p41rereview/base
$ cd D:/tmp/p41rereview/base && go test ./internal/gateway/... -count=1
ok  	gptrgtry/internal/gateway	1.253s
```

### 2.2 P41-M11 —— 删掉 `ParseImageRequest` 里的「空 model ⇒ auto」缺省落定

```
=== 变异 P41-M11 ===
anchor hit count: 1
mutation written to internal/gateway/openai.go
--- RED (expect fail) ---
=== RUN   TestParseImageRequestReadsOpenAIFields
--- PASS: TestParseImageRequestReadsOpenAIFields (0.00s)
=== RUN   TestParseImageRequestRejectsBadJSON
--- PASS: TestParseImageRequestRejectsBadJSON (0.00s)
=== RUN   TestParseImageRequestRejectsBlankPrompt
--- PASS: TestParseImageRequestRejectsBlankPrompt (0.00s)
=== RUN   TestParseImageRequestRejectsUnknownModel
    openai_test.go:157: 空 model 解析后 = "",想要 "auto"
--- FAIL: TestParseImageRequestRejectsUnknownModel (0.00s)
=== RUN   TestParseImageRequestRejectsNGreaterThanOne
--- PASS: TestParseImageRequestRejectsNGreaterThanOne (0.00s)
=== RUN   TestParseImageRequestRejectsUnsupportedResponseFormat
--- PASS: TestParseImageRequestRejectsUnsupportedResponseFormat (0.00s)
=== RUN   TestParseImageRequestIgnoresUnknownFields
--- PASS: TestParseImageRequestIgnoresUnknownFields (0.00s)
=== RUN   TestBuildImageResponseIsOpenAIShaped
--- PASS: TestBuildImageResponseIsOpenAIShaped (0.00s)
=== RUN   TestErrorResponseShape
--- PASS: TestErrorResponseShape (0.00s)
=== RUN   TestGenerateOptionsKeepsPromptVerbatim
--- PASS: TestGenerateOptionsKeepsPromptVerbatim (0.00s)
FAIL
FAIL	gptrgtry/internal/gateway	1.275s
FAIL
```

- **红的只有一条**：`TestParseImageRequestRejectsUnknownModel`（**就是 T1.4**），其余 **9 条全 PASS**。
  ⇒ **不是编译失败**（`strings` 等导入没受影响），**也不是别的用例红**。
- **红因对得上**：`openai_test.go:157: 空 model 解析后 = "",想要 "auto"`
  ⇒ 正是「删掉缺省落定 ⇒ `req.Model` 是空串」这个洞，**与 brief §六 P41-M11 行写的红因一字不差**。
- **还原**（`cp` pristine 副本回去 + md5 校验）：

```
$ md5sum m11/internal/gateway/openai.go m11/internal/gateway/openai_test.go
d47d69e8263c2bf3acc985b9a9598d69  m11/internal/gateway/openai.go
bd98d60f204c3cddd77ab75303be4356  m11/internal/gateway/openai_test.go
$ (cd m11 && go test ./internal/gateway/... -count=1)
ok  	gptrgtry/internal/gateway	1.379s
```

  （md5 与 pristine 副本逐字相同 ⇒ 还原无误。）

### 2.3 P41-M12 —— 把 `UpstreamModel()` 改成透传（`return r.Model`）

```
=== 变异 P41-M12 ===
anchor hit count: 1
mutation written to internal/gateway/openai.go
--- RED (expect fail) ---
（其余 9 条全 PASS,略）
=== RUN   TestGenerateOptionsKeepsPromptVerbatim
    openai_test.go:350: 下发的 model = "gpt-image-2",想要 "auto"
--- FAIL: TestGenerateOptionsKeepsPromptVerbatim (0.00s)
FAIL
FAIL	gptrgtry/internal/gateway	1.293s
FAIL
```

- **红的只有一条**：`TestGenerateOptionsKeepsPromptVerbatim`（**就是 T1.10**），其余 **9 条全 PASS** ⇒ 同样**不是编译失败**。
- **红因对得上**：`openai_test.go:350: 下发的 model = "gpt-image-2",想要 "auto"`
  ⇒ 正是「输入是 `gpt-image-2` 时下发的不再是 `auto`」。
- **还原 + 重绿**：

```
$ (cd m12 && go test ./internal/gateway/... -count=1)
ok  	gptrgtry/internal/gateway	1.265s
```

### 2.4 结论

> **I-1 已关闭。**
> 「Model 缺省落定」现在**有**用例咬住：**T1.4 的 `req.Model != ModelAuto`**。
> 评审原来的 **EXTRA-M6**（删掉那三行 ⇒ 十条用例仍全绿）**现在会真红**。

**并且**：协调方驳回的 T1.10 改法（「断言 `opts.Model` 与 `req.UpstreamModel()` 的关系」）**确实不能采纳** —— 复审**独立核实**了这一点：
`internal/gateway/openai.go:187-193` 里 `GenerateOptions()` 的 `Model` 字段**就是** `r.UpstreamModel()` 的返回值
（`Model: r.UpstreamModel()`，全仓**唯一**一处赋值）⇒ 关系断言在 `UpstreamModel()` 改成透传时**两边一起变** ⇒ 照样全绿。
**协调方的裁决成立，当前改法（绝对值断言 `opts.Model != ModelAuto`）把覆盖补上了。**

---

## 三、fix 轮 1 有没有引入新问题？

> **0 Critical / 0 Important / 3 Minor。**（3 条 Minor 全部**不进修复循环**，只记账。）

### 3.1 重点核查：删掉 T1.10 那条断言之后，**有没有**丢掉原来被它覆盖的东西？

**结论：没有丢掉实质覆盖，只丢了一条「直接调用路径」。**

| 项 | 核查结果 |
|---|---|
| 两条断言断言的是不是同一件事？ | **是。** 复审独立核实：`openai.go:191` 是 `Model: r.UpstreamModel()`（`GenerateOptions()` 里**唯一**一处给 `Model` 赋值）⇒ `opts.Model` **恒等于** `req.UpstreamModel()`。报告 §F-2 的这个说法**属实**。 |
| 删掉的那条能抓到「`UpstreamModel()` 改成透传」吗？ | **能**（`req.UpstreamModel()` 也会变成 `"gpt-image-2"`）⇒ 与留下那条**红在同一处**、**红因同一条**。 |
| 留下的那条能抓到吗？ | **能** —— 复审已实测（P41-M12 就是它红的）。 |
| 那两条中有没有哪条能抓到**另一条**抓不到的单点变异？ | **单点变异下没有。** 两条都只依赖 `UpstreamModel()` 的返回值 ⇒ 对 `UpstreamModel()` 的任何单点变异**同时红**。 |
| 有没有**别的**东西被顺带删掉？ | diff 里只删了 `if req.UpstreamModel() != ModelAuto { ... }` 这 3 行（含注释），**没有动任何别的断言**；`opts.Prompt` 的原文比对、`req.Prompt` 的原文比对都还在。 |

### 3.2 新增的 3 条 Minor

| 编号 | 位置 | 问题 | 影响 | 建议 |
|---|---|---|---|---|
| **R-1** | `internal/gateway/openai_test.go`（fix 轮 1 删掉的那 3 行） | 删掉 `req.UpstreamModel() != ModelAuto` 之后，**测试里对导出方法 `UpstreamModel()` 的直接调用没有了** —— 它的覆盖变成**纯传递**（只能靠 `GenerateOptions()` 顺带覆盖）。**复审实测的残留缺口**：把 `UpstreamModel()` 改成透传（`return r.Model`）**同时**把 `GenerateOptions()` 里的 `Model: r.UpstreamModel()` 改成硬写 `Model: ModelAuto` ⇒ **十条用例仍然全绿**（复审在第四份副本 `m13` 上实跑确认）。 | **不是缺陷** —— 双变异下**生产路径（`GenerateOptions()`）的行为仍然正确**，所以「静默换模型」的风险并没有真的出现。⚠️ 但 brief §本 Task 的「产出」清单里把 `UpstreamModel()` 列为 Task 2 **可能直接使用**的符号 ⇒ **将来若 Task 2 直接调 `req.UpstreamModel()`，它的回归就抓不到了**。 | 记一笔账（建议进 `docs/orchestration/deferred-minors.md`）。若协调方想要零成本补强：把留下的那条写成 `opts.Model != ModelAuto` **并且**另加一条**直接**断言 `req.UpstreamModel() != ModelAuto` —— 但那就回到「两条恒真」的老问题，**不建议**；本轮按协调方裁决**保持现状**即可。 |
| **R-2** | `docs/orchestration/reports/P4-1-task1-report.md` §F-1 表 | 「改动文件 \| **只改了一个**：`internal/gateway/openai_test.go`」—— 该提交实际动了**两个**文件（`openai_test.go` + **本报告自己**，271 行追加）。§F-6 的 `git diff --cached --numstat` 已如实列出两个文件 ⇒ **不矛盾**，但表头那一格单看会误导。 | 极小 —— 读者在 §F-6 能看到完整清单。 | 措辞改成「**改动文件（代码）**：只改了一个」即可。**不必修**。 |
| **R-3** | `.superpowers/sdd/2026-12-03-p4-1-gateway-images-generations/task-1-brief.md` §六 | brief 工作副本的 §六 变异表里**只有 P41-M1~P41-M5 的表格行**，**没有 P41-M11 / P41-M12 两行**（只有第 520 行的分工说明提到「Task 1 做 P41-M1~M5、**P41-M11、P41-M12**」）。而**卡片** `docs/orchestration/tasks/P4-1.md:818-819` 与**已跟踪的方案** `docs/superpowers/plans/2026-12-03-p4-1-gateway-images-generations.md:746-747` **两行都在**。⇒ brief 工作副本相对卡片/方案**缺两行**。 | **不影响本轮结论** —— 实施者按卡片/方案的口径执行了这两条变异，**红因与卡片写的逐字一致**（复审已实测）。但 brief 是实施者的**第一手需求源**，缺行会让「对照 brief 逐条核对」的人漏掉两条。 | 协调方重新生成 brief 时把这两行补进 §六 表格。⚠️ **不是实施者的锅** —— brief 工作副本在 `.superpowers/`（`.gitignore` 第 33 行忽略），**没有 git 历史**，复审无法确认它是「什么时候掉的」。 |

**没有发现**新的 Critical / Important：**fix 轮 1 只动测试断言的强度**，`internal/gateway/openai.go` **一个字节没动**
（`git show --numstat 8dece31` 显示 `openai.go` 不在改动文件列表里）。

---

## 四、实施者报告 §F 节的证据是否属实？（**抽查一条亲自复跑**）

| 报告里的说法 | 复审的核查 | 结论 |
|---|---|---|
| **§F-4 P41-M11 的红→绿输出** | 复审**亲自在 `D:/tmp/p41rereview/m11` 跑了一遍**（§二·2.2）：红因 `openai_test.go:157: 空 model 解析后 = "",想要 "auto"`、只有 T1.4 红、还原后重新绿 ⇒ **与报告逐字一致**。 | ✅ **属实**（**抽查通过**） |
| §F-4 P41-M12 的红→绿输出 | 复审也跑了（§二·2.3）：红因 `openai_test.go:350: 下发的 model = "gpt-image-2",想要 "auto"`、只有 T1.10 红、还原后绿 ⇒ **与报告逐字一致**。 | ✅ 属实 |
| §F-4「锚点命中次数都是 1」 | 复审用同样的手法（先打印命中数、≠1 中止）跑两条：**各 1 次**。 | ✅ 属实 |
| §F-2 / §F-4 的 md5（`openai.go` = `22ad7fea3913811f0bc61e5b020056b9`、`openai_test.go` = `af8f630e897f2fb33e836ff52bd4877c`） | 复审在工作区实测 `md5sum internal/gateway/openai.go internal/gateway/openai_test.go` ⇒ **两个 md5 与报告逐字相同**（`22ad7f…` / `af8f63…`）⇒ 报告里那个「改动后的 md5」是**真的**，且 `openai.go` 的 md5 与 fix 前一致 ⇒ **确实一个字没动**。 | ✅ 属实 |
| §F-2「两者断言的是同一件事（`GenerateOptions()` 的 `Model` 就是 `UpstreamModel()` 的返回值）」 | 复审**独立核实**：`openai.go:187-193`，`Model: r.UpstreamModel()` 是**唯一**赋值点。 | ✅ 属实 |
| §F-2 贴出来的「改完的 `openai_test.go` 相关片段」 | 复审与工作区实际文件**逐字比对**（T1.4 片段 `openai_test.go:149-158`、T1.10 片段 `:342-351`）⇒ **完全一致**。 | ✅ 属实 |
| §F-1 / §F-6「`go build ./... && go vet ./... && go test ./... -count=1` 全绿」 | 复审在工作区复跑（`env -u OPENAI_*`）：build OK、vet 无输出、test **22 个包 ok + 2 个 `[no test files]`**（合计 24 行）全绿。 | ✅ 属实 |
| §F-6「索引版 gofmt 干净」 | `git show :internal/gateway/openai_test.go \| gofmt -d` **零输出**；`openai.go` 同样零输出。 | ✅ 属实 |
| §F-6「提交内容只两个文件，且 `openai.go` 未改动」 | `git show --numstat 8dece31` ⇒ `271/0` 报告 + `7/5` `openai_test.go`，**没有 `openai.go`**。 | ✅ 属实 |
| §F-4「临时脚本与 pristine 副本在仓库外 `D:/tmp/p41-fix1/`、跑完已删除、不提交」 | `ls -d D:/tmp/p41-fix1` ⇒ **不存在**（已删）；提交里也没有任何临时文件。 | ✅ 属实 |
| §F-5 **勘误 1**（「不许用 `net/http/httptest`」这条禁令已作废） | 复审核实：当前 brief 的**补充说明 10**（第 624-627 行）与**执行契约第 3 条**（第 641-643 行）写的都是「**允许**用 httptest」；任务卡 `P4-1.md:952` 也记着「另记 **M409**（Task 1 brief 里「不许引入 httptest」与方案 Global Constraints 自相矛盾 ⇒ brief 已重新生成，那句禁令作废）」。 ⇒ 勘误**准确**，且**归因到 `f99cb1b` 属实**。⚠️ 报告也如实指出 `openai_test.go:16-17` 的注释仍写着「不用 `net/http/httptest`」（= 评审的 **M-1**，按裁决留到最终整枝评审 triage）。 | ✅ 属实 |
| §F-5 **勘误 2**（§2.3「偏离 ②」已过时） | 复审核实：`git show f99cb1b -- docs/superpowers/plans/…` ⇒ 该提交**确实把 `writeError` 补进了 §3.1 代码块**（并加注「`writeError` 在**协议层** —— 本文件直接用它,不要再定义一份」）；当前 brief §3.1 里也**有** `writeError` ⇒ 勘误**准确**。 | ✅ 属实 |
| §F-3「9 条 Minor 本轮一条都没动」 | 复审核对 `git show --numstat 8dece31` ⇒ `openai.go` **零改动**，`openai_test.go` 只动了 T1.4 / T1.10 各一处 ⇒ **属实**（账本 M409 / M411~M418 已收，见 `docs/orchestration/deferred-minors.md:6097/6140/6156/6170/6183/6195/6207/6220/6232`）。 | ✅ 属实 |
| §F-6「`openai.go` 与现行 brief §3.1 **逐字一致**」 | 复审做**归一化逐字比对**（抽取 brief §3.1 的 `go` 块，CRLF→LF 归一化后与工作区 `openai.go` diff）：**唯一差异是文件末尾多一个换行**（`}` 之后）⇒ 代码**零偏差**。 | ✅ 属实（末尾换行属文件末尾换行，无实质差异） |

---

## 五、硬性约束复核（fix 轮 1 这一小段）

| 约束 | 结论 | 复核方式 |
|---|---|---|
| 测试全部离线、不访问真实域名 | ✅ | 复审的每一次 `go test` 都在**仓库外的副本**里跑；`internal/gateway` 无任何网络调用；复跑时 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN …`（不让测试继承 `OPENAI_*`） |
| 真实凭据只走 env / CLI；错误信息不回显凭据 | ✅ | 新增的断言文案只含 `%q` 的 `req.Model` / `opts.Model`（**模型名，不是凭据**） |
| 注释与文档用中文、标识符英文 | ✅ | 新增注释全中文 |
| 标点口径（句号全角 `。`，逗号/冒号/分号/括号半角） | ✅ | 脚本扫 fix 轮 1 **全部新增行** ⇒ 全角 `，：；（）、！？` **零命中**；「中文后跟半角 `.`/`!`/`?`」**零命中** |
| `core.autocrlf=true` ⇒ 格式看索引 | ✅ | `git show :internal/gateway/openai_test.go \| gofmt -d` **零输出**（`openai.go` 同样） |
| 提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>` | ✅ | `git log -1 --format=%B 8dece31` 末尾有此行 |
| 临时探针用完即删、绝不提交 | ✅ | `D:/tmp/p41rereview/`（含 `mutate.py` 与四份副本）**已删除**；提交里没有任何临时文件；**工作区的 `internal/gateway/` 一个字节没动**（`git status` 干净） |
| 9 条 Minor 是有意留到最终整枝评审 triage 的 | ✅ | 本轮**未**把它们报成缺陷；只在本报告 §三 列出 **fix 轮 1 自身**新增的 3 条 Minor |

---

## 六、测试摘要（**复审自己跑的**）

```
$ go build ./...                                  → OK
$ go vet ./...                                    → 无输出
$ go test ./... -count=1                          → 22 个包 ok + 2 个 [no test files],全绿
$ go test ./internal/gateway/... -count=1         → ok  gptrgtry/internal/gateway
$ git show :internal/gateway/openai_test.go | gofmt -d   → 空
$ git show :internal/gateway/openai.go      | gofmt -d   → 空

变异自证(仓库外副本,锚点命中 1/1,pristine cp 还原 + md5 校验):
  P41-M11(删 Model 缺省落定)   → 红:仅 T1.4,红因 openai_test.go:157「空 model 解析后 = "",想要 "auto"」  → 还原后绿
  P41-M12(UpstreamModel 透传)  → 红:仅 T1.10,红因 openai_test.go:350「下发的 model = "gpt-image-2",想要 "auto"」→ 还原后绿
```

---

## 七、给协调方的处置建议

1. **I-1 关闭**，fix 轮 1 的改法**可以收** —— 复审亲自复现了 P41-M11 / P41-M12 的红→绿，红因逐字对得上。
2. **评审原来的 T1.10 改法确实不能采纳**（协调方驳回是对的）：`opts.Model` **恒等于** `req.UpstreamModel()`（`openai.go:191`），
   关系断言在透传变异下**两边一起变** ⇒ 照样全绿。
3. **fix 轮 1 新增的 3 条 Minor 不进修复循环**（R-1 / R-2 / R-3），
   建议按仓库惯例记进 `docs/orchestration/deferred-minors.md`（**本复审没有替协调方改账本**）。
4. ⚠️ **需要协调方裁决（不是缺陷，是文档一致性）**：brief 工作副本（`.superpowers/…/task-1-brief.md`）的 §六 变异表
   **缺 P41-M11 / P41-M12 两行**（卡片 `docs/orchestration/tasks/P4-1.md:818-819` 与已跟踪方案里都有）——
   重新生成 brief 时补上即可，**本轮不影响结论**。
5. Task 1 可以进下一步（**Task 2 的 brief 已按 `writeError` 四参签名写好，L23 已拍板**，无遗留阻塞项）。
