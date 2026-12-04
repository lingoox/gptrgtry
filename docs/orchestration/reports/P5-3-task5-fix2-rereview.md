# P5-3 Task 5 · 修复轮 2/5 · 范围复评报告（2026-12-04）

- 复评对象：基线 `bfd8af4` → 本轮代码提交 `d20155c`（当前头 `79f9b46` 只补了 `docs/orchestration/**`，`internal/`、`cmd/` 与 `d20155c` **逐字节相同** ⇒ 本报告的代码证据对当前头成立）
- 复评人：范围复评者 · 任务书：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-5-fix2-rereview-brief.md`
- 上一轮复评：`docs/orchestration/reports/P5-3-task5-fix1-rereview.md`（结论 Needs fixes，唯一未修 **F4**）
- 本轮修复报告：`docs/orchestration/reports/P5-3-task5-fix2-report.md`
- 本轮 diff 包：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/review-task5-fix2.diff`（只含 `internal/cliconf/cliconf.go` + `internal/cliconf/cliconf_test.go` ⇒ 与 `git diff --name-only bfd8af4..d20155c` 一致）

## 我怎么验的（方法与边界）

- **只读**：工作区、索引、HEAD、分支状态**我都没动**（开工时 `git status` 干净；期间协调方自己提交了 `79f9b46`，只碰 `docs/orchestration/status.json` 与 `docs/orchestration/tasks/P5-3.md` ⇒ 代码未变）。本报告文件是本轮**唯一**新建的文件。
- **探针一律打在真实代码上**：把工作区整份拷到**仓库外**的临时目录（`C:\Users\admin\p53probe`，`tar` 排除 `.git`；⚠️ **没有**放在系统临时根目录下 —— golang.org/issue/26708：go 在系统临时根目录下会忽略 `go.mod`），在那里加临时 `*_test.go` 探针跑真实函数，跑完**整个临时目录删掉**。**没有**在任何仓内文件里塞探针。
- **变异全部在仓库外拷贝上做**，每次都**逐字节还原**（备份文件拷回），还原后 sha1 与 pristine 一致（`internal/cliconf/cliconf.go` = `b511cae1dd3a64788b62ff6bedc391fd4d6bd8b5`，与修复报告 §9 记的提交内 sha1 相同 ⇒ 副本与提交内容一致）。
- **全量验收**：仓库外拷贝上 `go build ./... && go vet ./... && go test ./... -count=1` **全绿**（`unset OPENAI_*`；34 个包，含 `cmd/gateway`）。
- **Postgres 那一半本机没有**：`TestOpenStoresUsePostgresWhenDSNSet`（T53.23 ②）与 `TestTwoSchedulersShareOnePostgresAccount`（T53.25）实测仍是 `--- SKIP` ⇒ **不把 SKIP 当成验过了**（硬判据 ② 仍归 P5-3-V 人工卡）；我按简报 §5 做了**代码审查级核对**（结论见「范围外的观察」§1）。
- **本轮新增的独立手法**（协调方 §2 没做过）：**1226 行语料的「上一版 vs 本轮」差分**，用来回答「本轮有没有把上一轮抹得更狠的地方收窄」（Minor 3 明令不许收窄）；外加**9 条变异的「测试牙矩阵**（每层防泄漏机制各摘一次，看现有用例会不会红）。
- **没有重复**协调方 §2 已经给过证据的复核（提交边界、全量验收、26 条探针、4 条变异）；对其中「没红」的那两条我**重做了并加深了**（见 F5 / F6）。

---

## 发现裁决

### F4（Important · 上一轮引入的回归）· `=` 两侧有空格 / 没有 `=` 时凭据原样回显 —— **ADDRESSED**

**根因层（简报要求的三层都做了）**

| 层 | 位置 | 实现 |
|---|---|---|
| ① 根因：片段识别改成「键 + 可选空白 + `=` + 可选空白 + 值」 | `internal/cliconf/cliconf.go:297-378`（`scanFragments`） | 键扫到空白或 `=` 为止（`:309-313`）；`=` 允许隔着空白（`:315-326`）；值 = `=` 之后的**下一个非空白片段**（`:329-340`）；回写时**保留原分隔形态**（`f.start:f.valStart` 原样输出，`:243`/`:248`/`:251`/`:256`） |
| ② 兜底：规则 A **不依赖 `=`** | `:350-372` + `:253-257` | 没有 `=` 时，键名含凭据词 ⇒ 取**下一个非空白片段**当值 ⇒ `control-secret placeholder-x` ⇒ `control-secret ***` |
| ③ 整行兜底：含凭据词的键，值**吃到行尾** | `:341-345`（有 `=`）/ `:363-364`（没有 `=`） | 凭据值带空格时后半截也不漏出去 |
| 规则 B 跟着新扫描器一起生效 | `:245-249` | 值交给 `util.HasProxyCredentials` / `util.RedactProxyCredentials`（判定仍只在 `internal/util` 一处 ⇒ 没有抄第二份「代理长什么样」） |

**硬判据「8 条正向」—— 我在仓库外拷贝上打到真实 `ConfigFileArgs` 复测，逐条对上（占位值一个都没出现）**

| 输入行（漏了 `-`） | 真实输出 | 判定 |
|---|---|---|
| `control-secret = placeholder-space-secret` | `control-secret = ***` | ✔ |
| `control-secret =placeholder-space-secret` | `control-secret =***` | ✔ |
| `control-secret= placeholder-space-secret` | `control-secret= ***` | ✔ |
| `control-secret placeholder-space-secret`（**没有 `=`**） | `control-secret ***` | ✔ |
| `control-secret\t=\tplaceholder-tab-secret` | `control-secret\t=\t***` | ✔ |
| `proxy = 1.2.3.4:8080:bob:placeholder-proxy-pw` | `proxy = 1.2.3.4:8080:bob:xxxxx` | ✔（规则 B 生效） |
| `credential = placeholder-credential` | `credential = ***` | ✔ |
| `proxy = http://bob:placeholder-proxy-pw@1.2.3.4:8080` | `proxy = http://[口令已隐藏]@1.2.3.4:8080` | ✔ |

**硬判据「3 条反向」—— 全部原样保留** ✔：`proxy = 1.2.3.4:8080` / `proxy-file = proxies.txt` / `accounts-dsn = postgres://127.0.0.1:1/db`。

**用例**：`internal/cliconf/cliconf_test.go:265`（`BadLineWithSpacesAroundEquals`，9 个子用例，`:267-316`）、`:345`（`BadLineWithSpacesKeepsNonSensitiveValues`，3 个子用例）、`:380`（`BadLineKeepsDSNQueryAndOtherFragments`，2 个子用例）⇒ **每个子用例各写一个临时文件**（`:319`），符合「一个用例一个文件」的规矩（`ConfigFileArgs` 遇第一个非法行就返回，多行同文件会让后面几行**断言恒真**）。

**断言质量**：新用例断言的是「占位值不出现」+「行号在」+「`不是开关` 在」，**没有**断言「`***` 出现没出现」✔（`:325-334`、`:363-366`、`:407-414`）。

**⇒ F4 判 ADDRESSED。**（F4 的功能缺口已经闭合；剩下的只是**测试牙**问题，见 F5 / F6。）

---

### Minor 1 · 裸值被误当成「键 + 值」⇒ `sslmode=disable` 被误抹 —— **ADDRESSED**

- 值现在取**一整段非空白**（`:335-337` 只在空白处停，**不在值里面的 `=` 处停**）⇒ `postgres://u:pw@h/db?sslmode=disable` 整体是一个值。
- 实测：`accounts-dsn = postgres://u:placeholder-secret-pw@127.0.0.1:1/db?sslmode=disable` ⇒ `accounts-dsn = postgres://[口令已隐藏]@127.0.0.1:1/db?sslmode=disable` ⇒ **`sslmode=disable` 原样留住** ✔（口令仍被抹 ✔）。
- 用例：`internal/cliconf/cliconf_test.go:388-392`（「DSN 的 query 不许被误抹」，断言 `sslmode=disable` **还在** + 占位口令**不在**）。
- ⇒ **ADDRESSED**。

### Minor 2 · `redactUserinfo` 跨片段吞内容 —— **ADDRESSED**

- `redactUserinfo` 现在**按片段**调用（`:249`、`:252`、`:261`），函数内部只在**一个片段**里找 `://` 与 `@`（`:409-420`）。
- 实测：`foo=http://h -x=a@b` ⇒ **原样保留** ✔。
- 用例：`internal/cliconf/cliconf_test.go:394-397`。
- ⚠️ **这条用例有牙**（我核过）：若把 `redactUserinfo` 退回「整行找」，输出会变成 `foo=http://[口令已隐藏]@b` ⇒ 该用例**必红**。
- ⇒ **ADDRESSED**。

---

### F5（协调方本轮新发现）· 「敏感键的值吃到行尾」这层**没有独立的测试牙** —— **NOT ADDRESSED（我独立复现，并发现它是**两层**）**

#### ① 裁决一：是不是真实的测试覆盖缺口？—— **是。**

我在仓库外拷贝上做了**两条独立变异**（各自逐字节还原，sha1 一致）：

| 变异 | 改了什么 | `go test ./internal/cliconf/ -count=1` | 探针（真实代码） |
|---|---|---|---|
| **M5a** | 有 `=` 的分支里把 `if isSensitiveKey(f.key) { f.val = line[valStart:]; f.end = len(line) }` 改成 `if false && ...`（`cliconf.go:342`） | **exit = 0（全绿！）** | `control-secret=my value` ⇒ **`control-secret=*** value`** 🔴 凭据后半截原样出去<br>`control-secret=my value here` ⇒ **`control-secret=*** value here`** 🔴 |
| **M5b** | 没有 `=` 的分支里把 `f.val = line[valStart:]; f.end = len(line)` 改成 `f.val = line[valStart:v]; f.end = v`（`cliconf.go:363-364`） | **exit = 0（全绿！）** | `control-secret my value` ⇒ **`control-secret *** value`** 🔴 |

⇒ **协调方 §2 的那条变异证据成立**，而且**比简报写的还多一层**：
`scanFragments` 里有**两处**「值吃到行尾」（`:341-345` 有 `=` 的分支、`:361-364` 没有 `=` 的分支），**两处都没有测试牙**。

#### ② 为什么现有那条「凭据值里带空格」的用例抓不住（简报 §F5 的推断，我核实成立）

`internal/cliconf/cliconf_test.go:295-300` 的那条用例用的是 `control-secret=my placeholder-space-secret` ⇒ **尾巴自带 `secret` 这个凭据词** ⇒ 即使不吃到行尾，尾巴也会被**另一条规则**（孤零零的含凭据词片段 ⇒ `maskAll`）顺手抹掉 ⇒ 这条用例**测的不是它想测的东西**。实测（M5a 下）：`control-secret=my placeholder-space-secret` ⇒ `control-secret=*** ***` ⇒ 占位值仍然不出现 ⇒ **断言恒真**。

#### ③ 裁决二：严重度 —— **Important**（是**测试覆盖缺口**，不是今天的活跃泄漏口）

- 今天**没有**活跃泄漏：pristine 代码下 `control-secret=my value` ⇒ `control-secret=***`（实测）。
- 但这一层是**本轮新代码**、是代码注释与修复报告 §1.4 **明确承诺**的防泄漏机制（「凭据值里可能有空格 ⇒ 只抹第一个片段会漏掉后半截」），**却一层测试牙都没有** ⇒ 将来任何一次重构都可能把它悄悄摘掉而**没有任何用例变红** ⇒ 直接把凭据后半截放进 stderr。
- 与 F4/F2/F3 同源（凭据 ⇒ stderr ⇒ 日志/告警/工单），且与 F4 **同一个函数、同一个文件** ⇒ 按「本卡口径」处理。
- 我按 Important 判（与协调方的看法一致）；**它不像 F4 那样是「现在就漏」**，所以修法也只要**补用例 + 补变异**，**不需要改实现**。

#### ④ 裁决三：属不属于本卡范围？—— **属于**

同一个文件（`internal/cliconf/cliconf.go`）、同一个函数（`scanFragments`）、同一句全局约束（「错误信息里不回显凭据」）；且这一层是**本轮新代码** ⇒ 不该另开卡。

#### ⑤ 修法方向（**我已实测验证过**，可直接照抄）

> ⚠️ 关键：**占位值的尾巴不许再自带凭据词**，否则又会被别的规则顺手抹掉 ⇒ 断言恒真。

在 `internal/cliconf/cliconf_test.go` 的 `TestConfigFileArgs_BadLineWithSpacesAroundEquals`（`:265`）的 `cases` 里**补两条**：

```go
{
    name:   "凭据值里带空格(尾巴不含凭据词)",
    line:   "control-secret=my placeholder-tail-value",
    secret: "placeholder-tail-value",
},
{
    name:   "凭据值里带空格(没有等号,尾巴不含凭据词)",
    line:   "control-secret my placeholder-tail-value",
    secret: "placeholder-tail-value",
},
```

- `placeholder-tail-value` **不含** `secret`/`token`/`password`/`passwd`/`passphrase`/`apikey`/`api-key`/`key`/`credential`/`auth` 任一 ⇒ 不会被别的规则顺手抹掉。
- 断言沿用现有的「**占位值不出现**」（`strings.Contains(msg, c.secret)` ⇒ `:325-327`）⇒ **不是**断言「`***` 出现没出现」。

**变异（必须配）**

| 变异 | 期望 |
|---|---|
| 有 `=` 的分支摘掉「吃到行尾」（`cliconf.go:342` ⇒ `if false && isSensitiveKey(f.key)`） | 第一条**必红**，失败文本形如 `… "control-secret=*** placeholder-tail-value"` |
| 没有 `=` 的分支摘掉「吃到行尾」（`cliconf.go:363-364`） | 第二条**必红**，失败文本形如 `… "control-secret *** placeholder-tail-value"` |

**我在仓库外拷贝上实测过这一套**：pristine ⇒ 两条**全绿**；M5a ⇒ 第一条**红**（`cliconf_test.go:336: 错误文本里有凭据: … "control-secret=*** placeholder-tail-value"`）；M5b ⇒ 第二条**红**（`… "control-secret *** placeholder-tail-value"`）；两次都逐字节还原、sha1 一致。**⇒ 这套修法可用。**

---

### F1 / F2 / F3 / F3' 有没有回退？—— **没有回退**（逐条核过）

| 项 | 证据 |
|---|---|
| **提交边界** | `git diff --name-only bfd8af4..d20155c` 只有 `internal/cliconf/cliconf.go` + `internal/cliconf/cliconf_test.go`（外加协调方自己的 4 个 `docs/orchestration/**`）⇒ `internal/util` / `internal/pgdsn` / `internal/pool` / `internal/proxy` / `internal/imgapi` / `cmd/gateway/**` **一个字没动**（`git diff --stat bfd8af4..HEAD -- cmd/gateway/ internal/util/ internal/pgdsn/ internal/pool/ internal/proxy/ internal/imgapi/` **无输出**）✔ |
| **F1（PG 用例与表状态无关）** | 那两个文件本轮**没动** ⇒ 上一轮复评的推理继续成立（见「范围外的观察」§1 的复核）✔ |
| **F2（DSN 口令）** | URL 形态与 keyword/value 形态**都仍被抹**：实测 `accounts-dsn=postgres://u:placeholder-secret-pw@…?sslmode=disable` ⇒ `postgres://[口令已隐藏]@…`；`accounts-dsn=host=127.0.0.1 port=5432 password=placeholder-secret-pw dbname=gptrgtry` ⇒ `… password=[口令已隐藏]`（`dbname=gptrgtry` 不见了 ⇒ 这是「吃到行尾」的直接后果，方向安全，执行者已登记，见修复报告 §10.2）✔ 用例 `cliconf_test.go:438`/`:459` 仍绿 ✔ |
| **F3（代理口令 / 节点注册密钥）** | 点名的三种形态仍被抹：`proxy=1.2.3.4:8080:bob:pw` ⇒ `:xxxxx`；`control-secret=…` ⇒ `***`；`proxy-token=…` ⇒ `***`；`proxy=http://bob:pw@h` ⇒ `[口令已隐藏]` ✔ |
| **F3' 缺口 1（扫全行 / 只切一个 `=`）** | 仍扫全行；`foo=bar control-secret=placeholder-multi-secret` ⇒ `foo=bar control-secret=***` ✔；`control-secret=YWJjZA==` ⇒ `control-secret=***`（base64 尾部的 `==` 仍属于值）✔ 用例 `:175` 仍绿 ✔ |
| **F3' 缺口 2（规则 A / 规则 B，不许具体开关名白名单）** | 词表 `credentialKeyWords`（`:182-193`）仍是**含凭据词**（10 个词），**没有** `control-secret` 这种具体开关名 ⇒ 包文档「本包只做解析,不懂任何具体的开关名」**未被破坏** ✔；规则 B 的判定仍在 `internal/util`（`util.HasProxyCredentials` / `util.RedactProxyCredentials`），**没有**在 cliconf 里另写一份四段式判定 ✔；`credential=`/`auth=`/`proxy-passphrase=` 仍被抹 ✔；无凭据的 `proxy=1.2.3.4:8080` **原样** ✔ |
| **F3' 缺口 3（过度脱敏清单）** | 修复报告 §8 的三档清单与真实行为**一致**（我逐条复跑过）✔ |
| **Minor 3（`maskTail` 不许收窄）** | ⚠️ 本轮**不是收窄，是换成更强的机制**（吃到行尾 ⊇ 旧 `maskTail` 的覆盖范围）—— 我用 **1226 行语料**做「上一版 `bfd8af4` vs 本轮」的**差分**验证：**新版露出更多的行数 = 0**（旧版抹掉而新版没抹掉的 = 0 条；旧版漏而新版抹掉的 = 248 条）⇒ **只可能更严，不可能收窄** ✔ |

### 我自己做的「测试牙矩阵」（9 条变异，每条都逐字节还原）

> 目的：找出**本轮新引入的每一层防泄漏机制**到底有没有用例钉住。**红了 = 有牙；绿了 = 没有牙。**

| # | 被摘掉的那一层 | 位置 | 现有用例会不会红 | 摘掉后的真实输出（探针） |
|---|---|---|---|---|
| N1 | 规则 A（全部） | `:197` | **红（16 条）** | — |
| N2 | 规则 A（**没有 `=`** 的那一支） | `:351` | **红（2 条）** | `control-secret placeholder-space-secret` 原样 |
| N3 | 规则 B（`HasProxyCredentials` 恒假） | `internal/util/redact.go` | **红（4 条）** | `proxy=1.2.3.4:8080:bob:pw` 原样 |
| N7 | 规则 A（**有 `=`** 的那一支） | `:241` | **红（15 条）** | `control-secret=…` 原样 |
| **N8** | **敏感键的值吃到行尾（有 `=` 的分支）** | `:342` | **🟢 绿（没有牙）** | `control-secret=my value` ⇒ **`control-secret=*** value`** 🔴 |
| **N9** | **敏感键的值吃到行尾（没有 `=` 的分支）** | `:363-364` | **🟢 绿（没有牙）** | `control-secret my value` ⇒ **`control-secret *** value`** 🔴 |
| **N4** | **孤零零的含凭据词片段整段抹（`maskAll`）** | `:237-240` / `:367` | **🟢 绿（没有牙）** | `control-secret` ⇒ **原样**；`placeholder-secret` ⇒ **原文** 🔴 |
| **N6** | **裸片段走规则 B（`maskedProxy`）** | `:258-261` / `:384-390` | **🟢 绿（没有牙）** | `1.2.3.4:8080:bob:placeholder-proxy-pw` ⇒ **代理口令原文** 🔴 |
| N5 | URL userinfo 兜底（`redactUserinfo`） | `:409` | 🟢 绿 | `http://bob:pw@h:8080` ⇒ `http://bob:[口令已隐藏]@…` ⇒ **口令仍被规则 B 抹掉 ⇒ 没有凭据泄漏** ⇒ **不作为发现** |

⇒ **N8 / N9 = F5**；**N4 / N6 = 我新发现的 F6**；N5 不算发现（只登记）。

---

## 本轮 diff 里新引入的问题

### F6（Important）· 本轮**另外两层**新引入的防泄漏机制同样**没有测试牙**，摘掉后是**完整**凭据泄漏

- **N4 · 孤零零的含凭据词片段整段抹**（`cliconf.go:237-240` 的 `case f.maskAll:` + `:365-368` 设置 `f.maskAll`）
  - 这层是**本轮新代码**（修复报告 §1.5 自己登记了：「行尾没有别的片段时，那个含凭据词的片段整段抹成 `***`」）。
  - **变异**：`case f.maskAll:` ⇒ `case false && f.maskAll:` ⇒ `go test ./internal/cliconf/ -count=1` **仍然 exit = 0（全绿）** ⇒ **没有测试牙**。
  - **摘掉后的真实泄漏**（探针）：`control-secret` ⇒ **输出 `control-secret`（原文）**；`placeholder-secret` ⇒ **输出 `placeholder-secret`（凭据全文）** ⇒ **整条凭据**进 stderr。
  - **现实形态**：运维把**值**单独写一行（`-` 漏了、键也漏了）—— 正是这一行会被回显的场景 ⇒ 不是假想。
- **N6 · 裸片段走规则 B**（`cliconf.go:258-261` 的 `default` 分支 + `maskedProxy` `:384-390`）
  - 这层也是**本轮新代码**（修复报告 §1.8 的表：「裸片段：它自己就是值 ⇒ 规则 B 与 URL 兜底照旧适用」；修复报告 §8 也把「`1.2.3.4:8080:bob:pw`（**裸**代理地址）⇒ `…:xxxxx`」列进了清单）。
  - **变异**：`redactUserinfo(maskedProxy(line[f.start:f.end]))` ⇒ `redactUserinfo(line[f.start:f.end])` ⇒ `go test ./internal/cliconf/ -count=1` **仍然 exit = 0（全绿）** ⇒ **没有测试牙**。
  - **摘掉后的真实泄漏**（探针）：`1.2.3.4:8080:bob:placeholder-proxy-pw` ⇒ **代理口令原文** ⇒ **整条代理口令**进 stderr。
- **严重度：Important。** 理由：① 今天**没有**活跃泄漏（pristine 代码是对的）；② 但这两层与 F5 是**同一类**问题 —— 本轮引入的防泄漏层**普遍没有测试牙**，一旦被重构掉就是**完整**凭据泄漏（比 F5 的「半截」更重）；③ 属**本卡范围**（同一个文件、同一个函数、同一句全局约束）。
- **修法方向**（与 F5 一起做，**不需要改实现**，只补用例 + 补变异）：
  1. 在 `internal/cliconf/cliconf_test.go` 补两条用例（同样**一个用例一个文件**）：
     - `control-secret`（**孤零零**的含凭据词片段）⇒ 断言 `control-secret` **不出现**；
     - `1.2.3.4:8080:bob:placeholder-proxy-pw`（**裸**代理地址）⇒ 断言 `placeholder-proxy-pw` **不出现**。
     ⚠️ 断言要挑**真正会被摘掉的那一段**：`control-secret` 这条若断言整个片段不出现，摘掉 `maskAll` 后输出仍是 `control-secret` ⇒ **会红** ✔（实测：M5a 之外的 N4 变异下该用例红）。
  2. 补两条变异（N4 / N6）⇒ 各自必红。
  3. **不要**用「`***` 出现没出现」当断言（恒真）。

### 其余本轮 diff：**无新问题**

- **无 panic 风险**：我在仓库外拷贝上对 `redactLine` 跑了 **20 万条随机串** fuzz（字符集含 `=` `-` 空格 `tab` `:` `@` `/` `\` `[` `]` `%` `&` `?` `#` 与中文无关字节）⇒ **零 panic**（切片下标 `line[prev:f.start]` / `line[f.start:f.valStart]` / `line[f.start:f.end]` 在 `prev ≤ f.start ≤ f.valStart ≤ f.end ≤ len(line)` 下都成立）。
- **扫描器不会死循环**：每一轮 `i` 都严格前进（键至少 1 字节；`=` 开头的行走 `eqAt` 分支）。
- **包边界没破**：`internal/util` 仍是 **stdlib-only 叶子包**（本轮一个字没动）；`internal/cliconf → {internal/pgdsn, internal/util}` **不成环**。
- **`gofmt` 干净**：`gofmt -l internal/cliconf/` **无输出**。
- **注释与文档用中文、标识符用英文** ✔；注释说「为什么」（例如 `:294-296` 解释为什么值要吃到行尾）✔。
- **测试全部离线** ✔（`t.TempDir()` 写真实文件 + 纯字符串断言，**不碰任何数据库**）。

---

## 范围外的观察

1. **Postgres 那一半仍然 SKIP —— 不算验过**（简报 §5 要求的代码审查级核对）：
   - 本机实测 `TestOpenStoresUsePostgresWhenDSNSet`（T53.23 ②）与 `TestTwoSchedulersShareOnePostgresAccount`（T53.25）都是 `--- SKIP`（`cmd/gateway/main_test.go:1345-1347` 的 `pgDSNOrSkip` 在 `GOPTRGTRY_TEST_PG_DSN` 没设时 `t.Skip`）⇒ **硬判据 ②（连跑两遍都绿）仍归 P5-3-V 人工卡**。
   - **「写法是不是真的与表状态无关」—— 复核结论：仍然成立。** 依据：`cmd/gateway/main_test.go` 在 `bfd8af4..79f9b46` 之间**一个字没动**（`git diff --stat` 无输出）⇒ 上一轮复评的推理逐字继续适用：候选集合被 allow 列表钉死（`internal/pool/loader.go:108-110` / `internal/pool/lease.go:180-193`）⇒ 存储层 `candidateIDs` 再加一道 `AND id IN (...)`（`internal/pool/postgres/postgres.go:698-707`）⇒ 「恰好一个」由 `UPDATE … WHERE id=$5 AND status='fresh'` + `RowsAffected()==1` 的**原子认领**保证（`:676-691`）⇒ 输家的重试不会收走赢家的租约（租约 TTL 5 分钟，`internal/pool/store.go:79`）⇒ 两条用例每次运行都用 `time.Now().UnixNano()` 作邮箱/设备 id（`main_test.go:1505`、`:1756`）⇒ 连跑两遍不撞 UNIQUE。
2. **`internal/pool/postgres/postgres.go:102` 与 `:144`**：打开库/建表的错误都走 `scrubDSN(dsn, err)`（→ `pgdsn.Scrub`）⇒ **DSN 口令不进错误文本** ✔（顺手核过，**不是**发现）。
3. **代理口令里带空格时，规则 B 之后仍会露出尾巴**：`proxy = 1.2.3.4:8080:bob:my pw` ⇒ `proxy = 1.2.3.4:8080:bob:xxxxx pw`（尾巴 ` pw` 出去）。原因：「值吃到行尾」这条规则**只对含凭据词的键**生效，规则 B 拿到的值只是**第一个非空白片段**。现实中代理口令不带空格（URL 形态更不可能带空格）⇒ **登记为观察，不作为发现**；若协调方要收紧，可让规则 B 的值也吃到行尾（但那会扩大过度脱敏面）。
4. **`redactLine` 的第二步（`pgdsn.Passwords`）跑在**已脱敏**的行上** ⇒ 它会把规则 A 写下的 `***` **再改写**成 `[口令已隐藏]`（实测：`accounts-dsn=host=h password=abc dbname=***` ⇒ `… password=[口令已隐藏]`），并且因为是 `strings.ReplaceAll`，行里其它 `***` 也会一并被替换。**只影响观感，不泄漏**（只减不增）⇒ 登记为观察。
5. **裸 DSN 的输出形态「看运气」**（执行者修复报告 §10.1 已登记，我复核成立）：口令里含凭据词 ⇒ 整段 `***`；不含 ⇒ `postgres://[口令已隐藏]@…`。两个方向都**不漏口令** ⇒ 只登记。
6. **`proxy-file = proxies.txt` / `proxy = 1.2.3.4:8080` / `accounts-dsn = postgres://127.0.0.1:1/db` 三条反向用例**在 1226 行语料里也**没有被误抹**（含 `accounts-dsn = postgres://u:pw@h/db?sslmode=disable` 的 query 也保住）✔。

---

## 结论

**修复轮 2/5 的既定范围（F4 + 两条 Minor + 13 条用例）已全部修掉并复核通过；但仍有发现未修 ⇒ 本轮仍判 Needs fixes（剩下的只是「补用例 + 补变异」，不需要改实现）。**

**未修的发现（2 条）**

- **F5（Important，协调方本轮自己发现）—— 「敏感键的值吃到行尾」这层**没有测试牙**：把它摘掉，`go test ./internal/cliconf/` **仍然全绿**，而 `control-secret=my value` 会变成 `control-secret=*** value`（凭据后半截原样出去）。**而且它是两层**（`cliconf.go:342` 有 `=` 的分支 + `:363-364` 没有 `=` 的分支），**两层都没有牙**。根因：现有那条「凭据值里带空格」的用例的占位值尾巴**自带 `secret`** ⇒ 被别的规则顺手抹掉 ⇒ 断言恒真。**修法（我已实测验证）**：补两条尾巴**不含凭据词**的用例（`control-secret=my placeholder-tail-value` / `control-secret my placeholder-tail-value`）+ 两条变异（摘掉「吃到行尾」⇒ 各红一条）。
- **F6（Important，本轮新发现）—— 本轮另外两层新引入的防泄漏机制同样没有测试牙，摘掉后是「完整」凭据泄漏**：
  - 孤零零的含凭据词片段整段抹（`maskAll`，`cliconf.go:237-240`/`:367`）：摘掉后 `control-secret` ⇒ **原文**；
  - 裸片段走规则 B（`maskedProxy`，`cliconf.go:258-261`/`:384-390`）：摘掉后 `1.2.3.4:8080:bob:pw` ⇒ **代理口令原文**。
  **修法**：补两条用例（`control-secret` 单独一行 / 裸代理地址）+ 两条变异。

**已修并复核通过的**

| 编号 | 裁决 | 复核方式 |
|---|---|---|
| F4 | **ADDRESSED** | 仓库外拷贝，真实 `ConfigFileArgs` 复测：8 条正向的占位值一个都不出现、3 条反向原样保留；规则 B 跟着新扫描器生效；「=` 两侧有空格 / 没有 `=`」四类写法行为一致 |
| Minor 1 | **ADDRESSED** | 值改成「一整段非空白」⇒ `sslmode=disable` 保住（用例 `:388`） |
| Minor 2 | **ADDRESSED** | `redactUserinfo` 按片段调用 ⇒ `foo=http://h -x=a@b` 原样（用例 `:394`；退回整行处理必红） |
| F1 | **无回退** | 相关文件本轮未动 ⇒ 上一轮推理继续成立；硬判据 ② 仍待 P5-3-V 在真 PG 上验 |
| F2 | **无回退** | URL 形态与 keyword/value 形态的口令仍都不出现 |
| F3 | **无回退** | 代理口令 / 节点注册密钥 / 粘性网关口令三种形态都仍被抹 |
| F3' 缺口 1/2/3 | **无回退** | 扫全行 + 只切一个 `=`（base64 `==` 不受影响）；规则 A 仍是「含凭据词」无具体开关名；规则 B 判定仍在 `internal/util`；过度脱敏三档清单与真实行为一致 |
| Minor 3（`maskTail` 不许收窄） | **未收窄** | 1226 行语料差分：**新版露出更多的行数 = 0**；旧版漏而新版抹掉的 248 条 |

**修完 F5 + F6 的验收清单**（都只动 `internal/cliconf/cliconf_test.go`）：① 补 4 条用例（两条尾巴不含凭据词 + 两条孤零零/裸片段）；② 补 4 条变异（N8 / N9 / N4 / N6）⇒ 各红一条；③ `go build ./... && go vet ./... && go test ./... -count=1` 全绿；④ `gofmt -l internal/cliconf/` 无输出；⑤ **不许**动 `internal/util` / `cmd/gateway/**` / 其它包。
