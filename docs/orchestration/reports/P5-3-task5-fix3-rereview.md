# P5-3 · Task 5 · 修复轮 3/5 · **范围复评**报告

> 复评者：代码范围复评者（scoped re-review）
> 依据简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-5-fix3-rereview-brief.md`
> 上一轮依据：`docs/orchestration/reports/P5-3-task5-fix2-rereview.md`（结论 Needs fixes：F5 / F6 未修）
> 本轮执行者报告：`docs/orchestration/reports/P5-3-task5-fix3-report.md`
> 基线 `2cbe356` ⇒ 当前头 `d1a7e4e`（仓库 HEAD = `380bcdc`，只多一个编排文档提交）

---

## 0. 复评方法与证据来源（先说清楚，便于复核）

| 项 | 做法 |
|---|---|
| 提交边界 | 自己跑了 `git ls-tree` 对比 blob 哈希（不只信 diff 包） |
| 实现未改的证明 | `internal/cliconf/cliconf.go` 与 `internal/util/redact.go` 在 `d20155c` / `2cbe356` / `d1a7e4e` / `HEAD` 四个点上的 blob 哈希**完全相同** |
| 变异自证 | 全部在**仓库外**的干净拷贝上做（`git archive HEAD \| tar -x` → 临时目录，**多套一层 `repo`**） |
| 锚点 | 本机导出是 **CRLF**（`git archive` 出来的 `cliconf.go` 有 441 处 `\r\n`）⇒ 所有锚点按 CRLF 字节写 |
| 还原 | 每条变异跑完立刻从备份**逐字节**还原，并断言 sha1 一致（`cliconf.go` = `916b9ca206575774272acfc03e855499973b9a62`）；**全程未用** `git checkout --` / `git restore` / `git reset` |
| 探针 | 真实代码探针（`ConfigFileArgs` 实际调用）打在**仓库外拷贝**里，探针文件用完即删；**仓库内一个字节都没动**（`git status --short` 空） |
| 临时目录 | `C:\Users\admin\p53fix3probe\`（含 `repo` / `repo.bak` / `scripts\`）**已整体删除** |
| 本机无 Postgres | T53.23 ② / T53.25 实测为 `--- SKIP` ⇒ **不计入「验过了」**，结论见 §1.4 |

### 0.1 实现未改（blob 哈希级）

```
d20155c  6d49149c93d072771b7edb2b78f45448e19c12d2  internal/cliconf/cliconf.go
2cbe356  6d49149c93d072771b7edb2b78f45448e19c12d2  internal/cliconf/cliconf.go
d1a7e4e  6d49149c93d072771b7edb2b78f45448e19c12d2  internal/cliconf/cliconf.go
HEAD     6d49149c93d072771b7edb2b78f45448e19c12d2  internal/cliconf/cliconf.go

d20155c..HEAD  467ae3151438a504eb9652d43737dc8dc8568b86  internal/util/redact.go   （四点全同）

internal/cliconf/cliconf_test.go:
d20155c / 2cbe356  4234982a350d57680dda3f4c5fbb2856f0dba9f3
d1a7e4e / HEAD     170c0254e392dba1bc096a3f6c47793eb8edf658   ← 本轮唯一的实现侧改动就是这个测试文件
```

⇒ 本轮 diff **只动测试**（`+122/-1`）⇒ 上一轮对实现行为的所有裁决**原样延续**，不需要重做。

---

## 1. 发现裁决

### 1.1 F5（Important）·「敏感键的值吃到行尾」没有测试牙 ⇒ **ADDRESSED**

**机制（未改）**：`internal/cliconf/cliconf.go`

- 有 `=` 的分支「值吃到行尾」：`cliconf.go:341-345`
  ```go
  // ⚠️ **含凭据词的键，值一直吃到行尾**（见函数注释）。
  if isSensitiveKey(f.key) {
      f.val = line[valStart:]
      f.end = len(line)
  }
  ```
- 没有 `=` 的分支「值吃到行尾」：`cliconf.go:361-364`

**本轮补的用例**：`internal/cliconf/cliconf_test.go:305-320`

| 用例 | 行 | 输入 | 断言的「真实值」 |
|---|---|---|---|
| `凭据值里带空格(尾巴不含凭据词)` | `cliconf_test.go:305-312` | `control-secret=my placeholder-tail-value` | `placeholder-tail-value` |
| `凭据值里带空格(没有等号,尾巴不含凭据词)` | `cliconf_test.go:313-320` | `control-secret my placeholder-tail-value` | `placeholder-tail-value` |

**「尾巴自带凭据词 ⇒ 断言恒真」这个坑，本轮确实避开了**（简报 §3 最后一条）：

- 词表（`cliconf.go:182-193`）= secret / token / password / passwd / passphrase / apikey / api-key / key / credential / auth。
- 新占位值 `placeholder-tail-value` 里**一个都没有**（逐字核对：`placeholder` / `tail` / `value` 均不含上述任一子串）⇒ 尾巴**不会**被另一条规则顺手抹掉 ⇒ 断言不是恒真。
- 旧的那条恒真用例**没删**，改名为 `凭据值里带空格(尾巴自带凭据词)` 并加了说明注释（`cliconf_test.go:296-304`）⇒ 历史线索留着，且注释把「为什么它恒真」写清楚了。

**我的独立变异自证**（仓库外拷贝，锚点按 CRLF 写，逐字节还原且 sha1 一致）：

| 变异 | 改法（字节级） | 结果 |
|---|---|---|
| **N8**（有 `=` 的分支摘掉吃到行尾） | `if isSensitiveKey(f.key) {` → `if false && isSensitiveKey(f.key) {`（`cliconf.go:342`） | `go test ./internal/cliconf/` **红**，且**只**红在 `TestConfigFileArgs_BadLineWithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)` 一个子用例上；该子用例的输出变成 `control-secret=*** placeholder-tail-value` ⇒ **尾巴漏出被抓住了** |
| **N9**（没有 `=` 的分支摘掉吃到行尾） | `f.val = line[valStart:]` → `f.val = line[valStart:v]`；`f.end = len(line)` → `f.end = v`（`cliconf.go:363-364`） | **红**，且**只**红在 `TestConfigFileArgs_BadLineWithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)` 一个子用例上；输出变成 `control-secret *** placeholder-tail-value` |

⇒ 两条变异**各自只**打红对应的那一条用例 ⇒ 「摘掉这一处 ⇒ 对应用例必红」成立，且定位精确（不是靠别的用例顺带红）。
⇒ 还原后 sha1 = `916b9ca206575774272acfc03e855499973b9a62`（与 pristine 逐字节一致），还原后复跑全绿。

**⇒ 裁决：F5 ADDRESSED。**

---

### 1.2 F6（Important）· 另外两层新机制没有测试牙 ⇒ **ADDRESSED**

#### N4 · 孤零零的含凭据词片段整段抹（`maskAll`）

**机制（未改）**：`cliconf.go:237-240`（消费点 `case f.maskAll:`）+ `cliconf.go:366-367`（设置点 `f.maskAll = true`）

**本轮补的用例**：`cliconf_test.go:359-407`（`TestConfigFileArgs_BadLineMasksLoneSensitiveFragment`，T53.45）

| 子用例 | 输入 | 断言的「真实值」 |
|---|---|---|
| `孤零零的凭据键名` | `control-secret` | `control-secret` |
| `孤零零的凭据值` | `placeholder-credential` | `placeholder-credential` |

**我的独立变异自证**（我把 N4 **拆成两半**分别打，比执行者的一条更严）：

| 变异 | 改法 | 结果 |
|---|---|---|
| **N4a**（消费点） | `case f.maskAll:` → `case false && f.maskAll:`（`cliconf.go:237`） | **红**，`BadLineMasksLoneSensitiveFragment` **两条子用例都红**；输出分别是 `control-secret` 与 `placeholder-credential` 原文 ⇒ 凭据全文漏出被抓住 |
| **N4b**（设置点） | `f.maskAll = true` → `f.maskAll = false`（`cliconf.go:367`） | **红**，同上两条子用例 |

⇒ 这一层的**两个入口**（摘消费点、摘设置点）现在**都有牙**。

#### N6 · 裸片段走规则 B（`maskedProxy`）

**机制（未改）**：`cliconf.go:258-261`（`default:` 分支）+ `cliconf.go:384-390`（`maskedProxy`）

**本轮补的用例**：`cliconf_test.go:409-458`（`TestConfigFileArgs_BadLineMasksBareProxyCredentials`，T53.46）

| 子用例 | 输入 | 断言的「真实值」 |
|---|---|---|
| `裸的四段式代理地址` | `1.2.3.4:8080:bob:placeholder-proxy-pw` | `placeholder-proxy-pw` |
| `裸的 user:pass@host:port` | `bob:placeholder-proxy-pw@1.2.3.4:8080` | `placeholder-proxy-pw` |

**变异自证**：

| 变异 | 改法 | 结果 |
|---|---|---|
| **N6** | `b.WriteString(redactUserinfo(maskedProxy(line[f.start:f.end])))` → `b.WriteString(redactUserinfo(line[f.start:f.end]))`（`cliconf.go:261`） | **红**，`BadLineMasksBareProxyCredentials` **两条子用例都红**；输出分别是 `1.2.3.4:8080:bob:placeholder-proxy-pw` 与 `bob:placeholder-proxy-pw@1.2.3.4:8080` ⇒ 代理口令原文漏出被抓住 |

**⇒ 裁决：F6 ADDRESSED。**

---

### 1.3 F1 / F2 / F3 / F3' / F4 / Minor 1 / Minor 2 **有没有回退**？⇒ **没有**

**依据一（实现未动）**：`internal/cliconf/cliconf.go` 与 `internal/util/redact.go` 的 blob 哈希在 `d20155c`（上一轮修完 F4/Minor 的那版）与本轮 HEAD 上**完全相同** ⇒ 上一轮复评给出的行为裁决（全部 ADDRESSED）**一字不改地延续**。

**依据二（上一轮的变异仍然红）**：我在同一份仓库外拷贝上把上一轮的旧变异重跑了一遍，全部仍然打红：

| 旧变异 | 改法 | 仍红的用例函数 |
|---|---|---|
| **M1** `isSpaceByte` | `return c == ' ' \|\| c == '\t' \|\| c == '\r' \|\| c == '\n'` → `return false`（`cliconf.go:397`） | `BadLineKeepsDSNQueryAndOtherFragments`、`BadLineScansEveryFragment` |
| **M2** 规则 A 整体 | `k := strings.ToLower(strings.TrimSpace(key))` → `k := ""`（`cliconf.go:197`） | `BadLineNeverEchoesNonDSNCredentials`、`BadLineScansEveryFragment`、`BadLineWithSpacesAroundEquals`、**`BadLineMasksLoneSensitiveFragment`**（新增的那组也被规则 A 罩住） |
| **M3** 规则 B | `return info.hasCred` → `return false && info.hasCred`（`internal/util/redact.go`） | `BadLineNeverEchoesNonDSNCredentials`、`BadLineWithSpacesAroundEquals`、**`BadLineMasksBareProxyCredentials`** |
| **M4** 规则 A（有 `=` 分支） | `case f.hasEq && isSensitiveKey(f.key):` → `case f.hasEq && false && isSensitiveKey(f.key):`（`cliconf.go:241`） | `BadLineNeverEchoesNonDSNCredentials`、`BadLineScansEveryFragment`、`BadLineWithSpacesAroundEquals` |

⇒ 上一轮钉住 F1/F2/F3/F3'/F4/Minor 1/Minor 2 的用例**仍然有牙**，本轮没有把它们弄钝。

**依据三（不许回退 `maskTail`）**：上一轮用 1226 行语料做的「上一版 vs 本轮」差分结论是「新版露出更多 = 0 行」；本轮实现一个字没改 ⇒ 该结论**原样有效**，本轮也没有借「收紧过度脱敏」的名义收窄它（实现未改是硬证据）。

**依据四（新用例没踩全局约束）**：

- 断言形式：新增用例只断言「**真实值不出现**」＋「**第 1 行**」＋「**不是开关**」；**全文件 grep 不到任何对 `***` / `xxxxx` 出现与否的断言**（`cliconf_test.go` 里这两个串只出现在**注释**里，`:108/:229/:264/:367/:418/:463/:465/:495`）⇒ 符合 §3「不要断言 `***` 出现没出现」。
- 一个用例一个文件：每个子用例都自己调 `writeConf(t, …)`（`cliconf_test.go:11-18`，内部用 `t.TempDir()`）⇒ 子用例之间不共用文件 ⇒ 不存在「后面几行根本不会被回显 ⇒ 断言恒真」。
- 全部离线：无网络、无数据库、不继承 `OPENAI_*`（我的每次 `go test` 都显式剔除了这四个环境变量）。
- 占位值不含真实凭据；无真实邮箱/口令/token。
- 编号唯一：`T53.45` / `T53.46` 全仓唯一（已 grep）。
- 格式：`gofmt -l internal/cliconf/` 无输出；`git show :internal/cliconf/cliconf_test.go \| gofmt` 也无输出。

**⇒ 裁决：无回退。**

---

### 1.4 硬判据 ②（Postgres）· **本机 SKIP，不算验过** ⇒ 仍归 P5-3-V 人工卡

- 实测：`go test ./cmd/gateway/` 中 T53.23 ②（`TestOpenStoresUsePostgresWhenDSNSet`）与 T53.25（`TestTwoSchedulersShareOnePostgresAccount`）在没有 `GOPTRGTRY_TEST_PG_DSN` 时都是 `--- SKIP` ⇒ **本轮我没有任何 Postgres 侧的真实验证**。
- 按简报 §5 做**代码审查级**核对「那两条用例的写法是不是真的与表状态无关」：

| 观察点 | 位置 | 结论 |
|---|---|---|
| 邮箱/设备号唯一性 | `cmd/gateway/main_test.go` 的 T53.23 ② / T53.25 都用 `time.Now().UnixNano()` 拼邮箱与 device_id | ⇒ 两次运行不会撞行 ⇒ **与表里已有状态无关** |
| T53.25 只认「指定的那一个账号」 | 用 `acquireOnly(ctx, sch, accID)` 命名单个账号，loader 走 `restricted()` 只放行指定 id | ⇒ 不依赖「表里恰好只有 N 个 fresh 账号」⇒ **与表状态无关** |
| 抢占的原子性 | `internal/pool/postgres/postgres.go` 的 `claimAccount`：`UPDATE accounts SET status='in_use' … WHERE id = $5 AND status = 'fresh'` + `RowsAffected() == 1` 才算抢到 | ⇒ 并发下只有一个能抢到 ⇒ 断言「两个调度器共享同一个 Postgres 账号」是**确定性**的，不靠运气 |
| 候选集收缩 | `candidateIDs` 追加 `AND id IN (…)` | ⇒ 不会抢到别的账号 ⇒ 与表里其它 fresh 账号无关 |

⇒ **代码审查结论**：T53.23 ② / T53.25 的写法**确实是表状态无关的**（唯一键 + 命名账号 + 原子条件更新）。
⇒ 但**本机没有 Postgres ⇒ 硬判据 ② 本轮仍未被执行过**（不允许把 SKIP 当「验过了」）⇒ **该项继续挂 P5-3-V 人工卡**。

---

## 2. 测试牙矩阵（更新版）

自建 11 行矩阵（在仓库外拷贝上逐条变异 + 逐字节还原 + sha1 校验）。**「有牙」= 摘掉这一层后，对应用例必红**。

| # | 层（实现位置） | 上一轮 | 本轮 | 钉住它的用例 | 备注 |
|---|---|---|---|---|---|
| N1 | 规则 A 整体（`cliconf.go:196-207`） | 有牙 | **仍成立** | `BadLineNeverEchoesNonDSNCredentials`、`BadLineScansEveryFragment`、`BadLineWithSpacesAroundEquals`、`BadLineMasksLoneSensitiveFragment` | 变异 M2 复现 |
| N2 | 规则 A · 没有 `=` 的分支（`cliconf.go:351-372`） | 有牙 | **仍成立** | `BadLineWithSpacesAroundEquals/{根本没有等号, 凭据值里带空格(没有等号,尾巴不含凭据词)}`、`BadLineMasksLoneSensitiveFragment/{两条}` | 变异 N2 复现 |
| N3 | 规则 B · `util.HasProxyCredentials`（`internal/util/redact.go`） | 有牙 | **仍成立** | `BadLineNeverEchoesNonDSNCredentials/代理口令(四段式)`、`BadLineWithSpacesAroundEquals/带空格的代理口令(四段式)`、`BadLineMasksBareProxyCredentials/{两条}` | 变异 N3 复现 |
| **N4** | `maskAll`（消费点 `cliconf.go:237-240` ＋ 设置点 `cliconf.go:366-367`） | ❌ 无牙 | ✅ **有牙（本轮补）** | `TestConfigFileArgs_BadLineMasksLoneSensitiveFragment`（T53.45，`cliconf_test.go:359-407`）的**两条**子用例 | 我把它**拆成 N4a/N4b 两条变异**分别打，两个入口都红 |
| N5 | `redactUserinfo`（裸片段上，`cliconf.go:261`） | ❌ 无牙 | ❌ 仍无牙 | —— | 摘掉它**不产生泄漏**（规则 B 仍抹代理口令）⇒ 维持上一轮登记的 **M712**，**不是发现** |
| **N6** | 裸片段走规则 B（`maskedProxy`，`cliconf.go:384-390`，被 `cliconf.go:261` 调用） | ❌ 无牙 | ✅ **有牙（本轮补）** | `TestConfigFileArgs_BadLineMasksBareProxyCredentials`（T53.46，`cliconf_test.go:409-458`）的**两条**子用例 | 变异 N6 打红两条子用例 |
| N7 | 规则 A · 有 `=` 的分支（`cliconf.go:241-244`） | 有牙 | **仍成立** | `BadLineNeverEchoesNonDSNCredentials`、`BadLineScansEveryFragment`、`BadLineWithSpacesAroundEquals` | 变异 M4 复现 |
| **N8** | 值吃到行尾（有 `=`，`cliconf.go:341-345`） | ❌ 无牙 | ✅ **有牙（本轮补）** | `BadLineWithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)`（`cliconf_test.go:305-312`） | 变异 N8 **只**打红这一条子用例 |
| **N9** | 值吃到行尾（没有 `=`，`cliconf.go:361-364`） | ❌ 无牙 | ✅ **有牙（本轮补）** | `BadLineWithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)`（`cliconf_test.go:313-320`） | 变异 N9 **只**打红这一条子用例 |
| X1 | `isSensitiveKey` 里的 `TrimLeft(k, "-")`（`cliconf.go:200`） | ❌ 无牙 | ❌ 仍无牙 | —— | 摘掉它**不产生泄漏** ⇒ 只是「`-` 开头与漏掉 `-` 两种形态是否等价」没有断言，非泄漏项 |

**汇总**：上一轮 9 行表里的 **N4 / N6 / N8 / N9 四行本轮全部变成「有牙」**，且各自都有**指名道姓**的用例钉住；N1 / N2 / N3 / N7 四行**仍然成立**（我复跑了旧变异确认仍红）；N5 / X1 两行**仍无牙但都不产生泄漏** ⇒ 不升级为发现。

**整体验证**（仓库外拷贝，`go build ./... && go vet ./... && go test ./... -count=1`）：**33 个包 ok + 3 个 `[no test files]`，0 FAIL**；`internal/cliconf` 用 `-count=5` 复跑无抖动（本机无 cgo ⇒ `-race` 不可用）。

---

## 3. 本轮 diff 里新引入的问题

**无。**

- 本轮 diff 只动 `internal/cliconf/cliconf_test.go`（+122/-1），**实现零改动**（blob 哈希见 §0.1）⇒ 不可能引入实现行为变化。
- 新增/改动的用例逐条核对简报 §3 的全局约束：**占位值不含凭据尾巴** ✔、**断言查真实值不出现**（不查 `***`）✔、**一个用例一个文件** ✔、**全离线** ✔、**不出现真实凭据** ✔、**注释中文、标识符英文** ✔、`gofmt` 干净 ✔、**测试编号唯一** ✔。
- 「不许回退」清单（F1/F2/F3/F3'/F4/Minor 1/Minor 2）**全部未回退**（§1.3）。
- 规则词表 `credentialKeyWords`（`cliconf.go:182-193`）**未动** ⇒ 仍是**通用凭据词**、没有长成具体开关名白名单 ⇒ `internal/cliconf` 包文档「本包只做解析,不懂任何具体的开关名」这条约束仍然成立。
- `internal/util` 仍是 stdlib-only 叶子包；`internal/cliconf` 只 import `internal/pgdsn` + `internal/util` ⇒ 不成环。

---

## 4. 范围外的观察

**都不在本轮 diff 里（实现未改）⇒ 不阻塞本卡**，登记备查：

1. **代理口令里带空格 ⇒ 尾巴漏出（潜在的部分泄漏，Important 级但非本轮引入）**
   实测真实代码：`1.2.3.4:8080:bob:my pw` ⇒ 输出 `1.2.3.4:8080:bob:xxxxx pw`。
   原因：规则 B（`cliconf.go:245-249`）只在**单个片段**内生效，而片段的值在**第一个空白**处结束 ⇒ 口令的第二个词 `pw` 落到了下一个裸片段里，而 `pw` 不在凭据词表里 ⇒ 原样留下。
   ⇒ 与 F5 是同一类（「值里带空格」），但**发生在代理分支**（代理键名不含凭据词 ⇒ 吃不到行尾）。本轮 diff 没有碰这块；建议下一轮单开一条。

2. **值单独写一行、且不含任何凭据词 / 代理结构 ⇒ 原样回显**
   实测真实代码：`hunter2` ⇒ `hunter2`；`sk-live-0123456789abcdef` ⇒ 原样。
   原因：`maskAll` 只在**片段名含凭据词**时才触发（`cliconf.go:366-367`）⇒ 无结构的裸秘密**结构上就检测不出来**。
   ⇒ 属通用脱敏器的固有局限（任何关键词/结构匹配都做不到），**不作为本卡发现**；执行者报告 §10 也已记过同族现象。

3. **键名会被原样回显**：`my-secret-value=1` ⇒ `my-secret-value=***`（键名不是凭据，回显键名是刻意的诊断价值取舍）——执行者报告 §10.2 已记录，此处只作确认。

4. **「不许误抹」方向仍无用例（Minor 级，非泄漏）**
   `TestConfigFileArgs_BadLineKeepsNonSensitiveValues`（`cliconf_test.go:230-253`）与 `…KeepsNonSensitiveValues`（`cliconf_test.go:466-489`）覆盖的全是**带 `=`** 的形态；**裸片段**被整体抹成 `***`（诊断价值损失）这件事仍无用例钉住。
   ⇒ 我实测确认：把裸片段整段抹掉、或把裸片段上的 `redactUserinfo` 关掉，**测试仍全绿** ⇒ 该方向无牙。
   ⇒ **不是泄漏**，且**不是本轮引入**（裸片段形态是上一轮引入的）⇒ 归范围外观察，不阻塞本卡。

5. **N5（`redactUserinfo` 在裸片段上）仍无牙**：摘掉它不产生泄漏（规则 B 仍抹代理口令）⇒ 维持上一轮登记的 **M712**。

6. **Postgres 侧仍是 SKIP**：见 §1.4 ⇒ 硬判据 ② 继续挂 **P5-3-V** 人工卡。

---

## 5. 结论

**修复轮 3/5 通过。**

- **F5 → ADDRESSED**：两处「值吃到行尾」都有**尾巴不含凭据词**的用例钉住，且我独立做的 N8 / N9 变异**各自只**打红对应的那一条子用例 ⇒ 牙是真的、定位精确。
- **F6 → ADDRESSED**：N4（`maskAll`，我拆成消费点/设置点两条变异）与 N6（裸片段走规则 B）都有**指名道姓**的用例钉住，两条变异都打红对应子用例。
- **无回退**：F1 / F2 / F3 / F3' / F4 / Minor 1 / Minor 2 全部未回退（实现 blob 未变 + 旧变异复跑仍红 + 新用例不踩全局约束）。
- **本轮 diff 未引入新问题**（Critical / Important / Minor 均无）。
- **未修发现：无。**

**唯一仍挂着的是环境性的硬判据 ②**（Postgres 侧 T53.23 ② / T53.25 本机 SKIP，未被执行）⇒ **继续归 P5-3-V 人工卡**；代码审查已确认那两条用例的写法**与表状态无关**（唯一邮箱/设备号 + 命名账号 restrict + `UPDATE … WHERE id=$5 AND status='fresh'` + `RowsAffected()==1` + `AND id IN (…)`）。

**遗留登记（范围外，不阻塞）**：§4 的 6 条观察，其中第 1 条（代理口令带空格 ⇒ 尾巴漏出）建议下一轮单开一条处理。

---

### 附：本次复评的合规声明

- 只读：工作区/索引/HEAD/分支状态**未改**（`git status --short` 空）；**唯一**新建/覆盖的文件是本报告 `docs/orchestration/reports/P5-3-task5-fix3-rereview.md`；未提交任何东西。
- 探针与变异**一律**打在仓库外的临时拷贝（`C:\Users\admin\p53fix3probe\`）上；探针文件用完即删；该临时目录**已整体删除**。
- 变异还原**逐字节**完成并用 sha1 校验（`cliconf.go` = `916b9ca206575774272acfc03e855499973b9a62`）；**全程未使用** `git checkout --` / `git restore` / `git reset`（任何形式）。
- 本机无 Postgres ⇒ PG 用例的 SKIP **未**被当作「验过了」。
