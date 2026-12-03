---
id: X-4a
title: 遗留 Minor 的合并前分诊（前半 M1~M340）
phase: X
tier: next
status: done
stage: "archive"
deps: [P4-8]
goal: "把 deferred-minors.md 里前一半（M1~M340）的每一条 Minor 都归类成 fixed / accepted / todo 之一，并写明理由。"
result: "M1~M340 每一条都有明确状态与一句理由；核对脚本对这一段全绿。"
human_only: false
estimate: "3h"
agent: "exec1=subagent(ab8359de9bd7b7a95)"
started: "2026-12-04"
updated: "2026-12-04"
commit: "8d74aaf"
plan: ""
acceptance:
  - python docs/orchestration/check_minor_status.py --list   # 本段无遗漏：输出里不出现 M1~M340
  - git diff --stat -- docs/orchestration/deferred-minors.md  # 只动了状态行
---

# X-4a 遗留 Minor 的合并前分诊（前半 M1~M340）

**层级**：`next` · **状态**：`done` · **依赖**：[P4-8]
## 全局约束（对本卡同样生效）

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`（会把几十个无关文件的行尾改掉，污染 diff）。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
  ⚠️ **但本卡是文档卡**：此刻工作区里躺着的是 **P5-3 修复轮正在做的变异自证**（故意改坏的实现）
  ⇒ **本卡不许跑 `go build` / `go test`** ⇒ 验收只看分诊状态（见 §验收）。
  ⇒ **`go build/vet/test` 的全绿验收留到本卡归档时**（那时工作区应当是干净的）。

## 目标
把 `docs/orchestration/deferred-minors.md` 里**前一半**（M1~M340）的每一条 Minor 都归类，
并**写明这一条为什么落在这个类**。

## 结果（完成的定义）
- M1~M340 每一条的 `- **状态**：` 行都落进 **fixed / accepted / todo** 三类之一；
- 每一条都带一句**针对这一条**的理由（不许「其余同上」「同前」）；
- 核对脚本的输出里**不再出现 M1~M340**；
- ⚠️ **一个字的 `internal/**` 代码都不许改。**

## 交付物
- `docs/orchestration/deferred-minors.md`（**只改 M1~M340 那些小节的状态行**）
- `docs/orchestration/reports/X-4a-report.md`（分诊表 + 核对输出 + 顾虑）
- `docs/orchestration/check_minor_status.py`（**已由协调方写好**，你**只读不改**）

## 验收
```bash
python docs/orchestration/check_minor_status.py --list
```
⚠️ **退出码 0**（= 全部 669 条都已分诊完才算 0 —— 分两段做时，**后半段没做完之前退出码必然是 1**），
⇒ 所以你**真正的验收标准是**：
**输出里的「状态未落三类 / 缺状态行」列表中不出现任何 `M1`~`M340` 的条目**
⇒ 即「**本段无遗漏**」。

⚠️ **不要拿「已分诊计数增加了多少」当判据** ——
`check_minor_status.py` 判「已分诊」用的是**子串匹配**（状态里含 `fixed` / `accepted` / `todo` 就算），
而开工前那 **142 条 `todo` 本来就被算进那 574 条里**
⇒ 本段**最多**只能把数字从 574 推到 **593（+19）** ⇒ 「**+161**」在算术上**不可能**达成。
⚠️ **协调方已确认这一点**（执行者 §五 顾虑 1）⇒ 归档时本卡的判据已订正为「本段无遗漏」，
**X-4b 沿用同一条口径**（它的卡片里那句「+243」同样作废）。

```bash
git diff --stat -- docs/orchestration/deferred-minors.md
```
⚠️ **只应该动状态行** —— 不许动标题、不许动正文、不许改小节顺序。

## 依赖
- P4-8（本分支的 P4 阶段收尾）

## 坑 / 注意事项

- ⚠️ **本卡不许碰 `internal/**`** —— 发现某条 Minor 该修，**不许自己动手**：
  ⇒ 写成 `todo（**必须修**：理由…）` 并**在报告里单列一张「建议新开的卡」清单**（卡号留给协调方分配）。
- ⚠️ **判断依据只准用「已提交的代码」** ——
  用 `git show HEAD:<path>`、`git diff master...HEAD -- <path>`，
  ⚠️ **不许直接 `Read` 工作区里的源文件**：此刻工作区是 **P5-3 修复轮的变异自证现场**（**故意改坏的实现**）
  ⇒ 读了会误判（把「故意改坏」当成「缺陷」）。
- ⚠️ **不许跑 `go build` / `go vet` / `go test`** —— 同上（会测一份故意改坏的实现，结论必然是假的）。
- ⚠️ ⚠️ **提交必须带 pathspec** —— 此刻**索引里压着别的执行者的文件**
  （`internal/pool/store.go` / `internal/pool/sqlite/sqlite.go` / `internal/pool/pooltest/suite.go` /
  `internal/pool/sqlite/sqlite_test.go` —— 那是 **P5-3 修复轮正在做的变异自证**，**不是你的东西**）
  ⇒ **不带 pathspec 的 `git commit`（或 `git commit -a`）会把它们一起提交进去** ⇒ **绝对不许**。
  ⇒ 只提交你这两个文件：
  ```bash
  git add -- docs/orchestration/deferred-minors.md docs/orchestration/reports/X-4a-report.md
  git commit --only -m "..." -- docs/orchestration/deferred-minors.md docs/orchestration/reports/X-4a-report.md
  ```
  ⚠️ **`git commit --only -- <paths>`** = 只提交列出的文件，**索引里别人的暂存内容原样留着**。
- ⚠️ **不许改 `docs/orchestration/` 里的其它文件**（卡片、status.json、README、sync.py、check_minor_status.py）。
- ⚠️ **不许改 `docs/superpowers/**`**（方案与简报）。
- ⚠️ **「已拆卡 → 见 [P2-10]」这种形态不算归类** —— 要改写成三类之一：
  「已拆卡」⇒ `todo（已拆卡 → [P2-10]；**为什么可以留到合入后**：…）」。
- ⚠️ **「已修（…）」这种形态要归一**成 `fixed（commit …）`。
- ⚠️ **凭据纪律**：分支历史里有 6 个提交的文档含真实邮箱/密码/验证码
  ⇒ **不要把那些 blob 打印进报告**；处置见 **P0-8 / X-1**（**人工决策卡**，本卡不许代劳）。
- ⚠️ **`core.autocrlf=true`** ⇒ 提交前用 `git show :docs/orchestration/deferred-minors.md` 核对**索引里**的版本，
  别在 Windows 编辑器里把行尾搞乱。

## 来源

- `docs/orchestration/deferred-minors.md` 头部：「**最终整枝评审必须先读这份清单**，再决定要不要派修复。」
- **X-4**（分支整枝评审）的**执行细则第 4 步**（逐条分诊）拆出来的独立卡 ——
  理由：**整枝评审必须等 P5-3 交付完毕**（P5-3 还有 Task 2~5 没落 ⇒ 分支不是终态），
  而**分诊本身只针对已交付的 P0~P4**，与 P5-3 无关 ⇒ 拆出来先做，**别让 669 条的尾巴卡住合并**。
- 后半段（M341~M669）另开 **X-4b**。

## 执行细则

### 一、三类判据（每条必须落一个）

| 类别 | 什么时候落它 | 必须写什么 |
|---|---|---|
| **fixed** | 这条**已经修好了** | 修它的 **commit**（或明确的「已由哪张卡/哪条硬约束覆盖」） |
| **accepted** | 判定「**接受，不修**」 | **为什么现在不用改**（安全/正确性无关、或收益低于成本、或已被更好的机制取代） |
| **todo** | **留到合入后** | **为什么可以留**（不影响正确性 / 依赖未交付的卡 / 已被别的卡覆盖 / 是打磨项） |

⚠️ **「安全 / 正确性」相关的 ⇒ 不能落 accepted** ⇒ 只能落 `todo（**必须修**）` 并在报告里**单列新卡建议**。

### 二、怎么判

1. **先读这一条的「问题 / 为什么重要 / 建议」三段** —— 大多数条目自带「这是覆盖缺口，不是缺陷」这类判断 ⇒ 直接落 accepted 并引用它。
2. **拿不准就去已提交的代码里看一眼**（`git show HEAD:<path>`）—— ⚠️ **不许读工作区**。
3. **三段都读不出来 ⇒ 落 `todo` 并写明「需要人拍板」** ⇒ 协调方下一轮统一列给用户。

### 三、怎么改文件

- **只改 `- **状态**：` 这一行**，每个小节一行。
- 推荐的写法（**把理由放在同一行**，理由里带文件名/函数名 ⇒ 将来有人能直接定位）：
  ```
  - **状态**：accepted（覆盖缺口，非缺陷；`internal/browserfp` 的模板已覆盖该取值）
  - **状态**：todo（**必须修**：错误文本里可能带邮箱 ⇒ 见 P3-12；**为什么可以留**：P3-12 已在队列里，且本分支不新增该路径）
  - **状态**：fixed（`08f9972`；已由 P3-2 的修复轮 3 落地）
  ```
- ⚠️ **不许删条目、不许合并条目、不许改标题、不许重排**。
- ⚠️ **不许引入新的小节**（`## M…`）—— 也不许删。

### 四、报告（写到 `docs/orchestration/reports/X-4a-report.md`）

必须包含：
1. **分诊表**（每条一行）：`| M<n> | 类别 | 理由（一句话） |`
2. **核对脚本的输出**（`python docs/orchestration/check_minor_status.py --list` 的最后 20 行）。
3. **「建议新开的卡」清单**（所有你判成「**必须修**」的条目，逐条列出：M 号 / 一句话 / 建议卡标题）。
4. **改了哪些小节**（只报数量 + M 号范围即可）。
5. **顾虑**（哪些条你不确定、为什么）。

⚠️ 你的**回话**只要：**状态（DONE / DONE_WITH_CONCERNS / NEEDS_CONTEXT / BLOCKED）** + **提交号** + **一行分诊小结** + **顾虑**。

## 执行记录
| 时间 | 动作 | 执行者 | commit | 结果 |
|---|---|---|---|---|
| 2026-12-04 | 建卡（从 X-4 拆出；分诊只针对已交付的 P0~P4，不等 P5-3） | 协调方 | — | 已登记 |
| 2026-12-04 | **派发分诊（前半 M1~M340）** | 协调方 | — | `status: doing` · `stage: impl` · `agent: exec1=subagent(ab8359de9bd7b7a95)`；基线 669 条 / 已分诊 574 / 本段待判 **161** 条；核对脚本已就位 |
| 2026-12-04 | **协调方独立验收 ⇒ 通过 ⇒ 归档** | 协调方 | `8d74aaf` | 执行者状态 **DONE_WITH_CONCERNS**（8 条顾虑）。协调方**不信报告、信命令**重跑：条目数 669→669 · M 集合不变 · **M1~M340 无一**落在「未落三类 / 缺状态行」列表 · `git diff -U0` 里全部增删行**都**是状态行（258 增 / 258 删）· 抽验 6 条分类有据（M25/M38/M78/M166/M203/M334）⇒ **通过**。<br>⚠️ **协调方订正了本卡的验收判据**：原「已分诊比开工前至少多 161」**在算术上不可能**（子串匹配 ⇒ 上限 +19，执行者已实测 574→593）⇒ 改为「**本段无遗漏**」。<br>⇒ 顾虑 2（M7）**升级成新卡 [X-5]**；顾虑 3/4/5/6/7/8 见 `docs/orchestration/reports/X-4a-report.md` §五。 |
