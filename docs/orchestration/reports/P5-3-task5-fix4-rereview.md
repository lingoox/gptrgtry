# P5-3 · Task 5 · 修复轮 4/5 · **范围复评**报告

> 复评者：代码范围复评者（scoped re-review）
> 依据简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-5-fix4-rereview-brief.md`
> 上一轮依据：`docs/orchestration/reports/P5-3-task5-fix3-rereview.md`（结论：修复轮 3/5 通过）
> 本轮执行者报告：`docs/orchestration/reports/P5-3-task5-fix4-report.md`
> 基线 `e562fb6` ⇒ 代码头 `d137d16`（`f3cd4c1` 只动了 `docs/orchestration/status.json` 与
> `docs/orchestration/tasks/P5-3.md`，**代码零差异** ⇒ 本报告的裁决对两个头都成立）

---

## 0. 复评方法与证据来源（先说清楚，便于复核）

| 项 | 做法 |
|---|---|
| 提交边界 | 自己跑 `git show --stat aa2fe78` / `git diff --name-only e562fb6..HEAD`（不只信 diff 包） |
| `internal/util` 未改的证明 | `git ls-tree e562fb6 internal/util/` 与 `git ls-tree HEAD internal/util/` 的 **7 个 blob 哈希逐个相同**（`redact.go` = `467ae315…`） |
| 探针 | 真实代码探针（`ConfigFileArgs` 实际调用）打在**仓库外拷贝**里，探针文件用完即删；**仓库内一个字节都没动**（`git status --short` 空） |
| 变异自证 | 全部在**仓库外**的干净拷贝上做（`git archive HEAD \| tar -x -C <临时目录>/repo`，**多套一层 `repo`**） |
| 锚点 | 本机导出是 **CRLF**（`git archive` 出来的 `cliconf.go` 全文 `\r\n`）⇒ 所有锚点按 CRLF 字节写 |
| 还原 | 每条变异跑完立刻从内存里的原始字节**逐字节**还原，并断言 sha1 一致（`cliconf.go` = `71762fdc6aab0841181bbd02b2f70add4e6e233d`，`internal/util/redact.go` = `7d7bf20faf48318ffb75fd63bbdee88eeda71c55`）；**全程未用** `git checkout --` / `git restore` / `git reset`（任何形式） |
| **旧版 vs 新版差分** | 自建 **2024 行**语料，在**仓库外**的「新版拷贝」与「`e562fb6` 版拷贝」上各跑一遍真实 `redactLine`，逐行比较**哪些原子被暴露**（见 §2.3） |
| 本机无 Postgres | T53.23 ② / T53.25 实测为 `--- SKIP` ⇒ **不计入「验过了」**，结论见 §2.5 |
| 临时目录 | `C:\Users\admin\p53fix4rr\`（含 `repo` / `oldrepo` / 探针 / 脚本）**已整体删除** |

### 0.1 验收（仓库外拷贝，独立复跑）

```
$ go build ./...   → BUILD OK
$ go vet ./...     → VET OK
$ go test ./... -count=1 → 32 个包 ok + 3 个 [no test files]，0 FAIL
$ go test ./cmd/gateway/ -v -run 'TestOpenStoresUsePostgresWhenDSNSet|TestTwoSchedulersShareOnePostgresAccount'
  --- SKIP: TestOpenStoresUsePostgresWhenDSNSet (0.00s)     ← T53.23 ②
  --- SKIP: TestTwoSchedulersShareOnePostgresAccount (0.00s) ← T53.25
```

⚠️ 每次 `go test` 都显式剔除了 `OPENAI_API_KEY / OPENAI_ACCESS_TOKEN / OPENAI_BASE_URL / OPENAI_SESSION_TOKEN`。

---

## 1. 发现裁决

### 1.1 F7（Important）· 代理口令带空格 ⇒ 尾巴漏出 ⇒ **ADDRESSED**

**实现（`internal/cliconf/cliconf.go`）**

| 位置 | 内容 |
|---|---|
| `cliconf.go:252` | `case f.hasEq && hasProxyCredentialsIn(line[f.valStart:]):` —— 判定侧看的是「值 → 行尾」 |
| `cliconf.go:257` | `masked, end, ok := maskProxyRegion(line, f.valStart, len(line))` —— **值区域 = 值 → 行尾** |
| `cliconf.go:258-261` | 安全网：判定说有凭据、却抹不动 ⇒ `masked, end = fullyRedacted, len(line)`（整段抹） |
| `cliconf.go:262-266` | 写回 `masked`，`prev = end`，`break fragments` |
| `cliconf.go:281` | 裸片段分支同样改成 `maskProxyRegion(line, f.start, len(line))` |
| `cliconf.go:418-425` | 新函数 `maskProxyRegion`（脱敏后的这一截 / 结束下标 / 有没有抹掉东西） |
| `cliconf.go:444-452` | `maskedProxy`：`util.RedactProxyCredentials` → 不成再走 `userinfoURLMasked` 兜底 |
| `cliconf.go:468-474` | `hasProxyCredentialsIn`：`util.HasProxyCredentials` ∪ `userinfoURLMasked` |
| `cliconf.go:492-499` / `:510-525` | 新函数 `userinfoURLMasked` / `splitUserinfo`（userinfo 段里同时有 `:` 与 `@` ⇒ 整段抹） |

**我的独立实测（真实代码，仓库外探针）** —— 简报要求的五种形态**全部**达成，
口令的**任何一个字**都不出现：

| 输入行 | 输出里的那一截 |
|---|---|
| `proxy=1.2.3.4:8080:bob:zorblax wickerbasket` | `proxy=1.2.3.4:8080:bob:xxxxx` ✔ |
| `1.2.3.4:8080:bob:zorblax wickerbasket`（裸） | `1.2.3.4:8080:bob:xxxxx` ✔ |
| `proxy=http://bob:zorblax wickerbasket@1.2.3.4:8080` | `proxy=http://[口令已隐藏]@1.2.3.4:8080` ✔ |
| `proxy=bob:zorblax wickerbasket@1.2.3.4:8080` | `proxy=bob:xxxxx@1.2.3.4:8080` ✔ |
| `proxy=http://bob:zorblax%20wickerbasket@1.2.3.4:8080` | `proxy=http://[口令已隐藏]@1.2.3.4:8080` ✔ |
| `http://bob:zorblax wickerbasket@1.2.3.4:8080`（裸 URL） | `http://[口令已隐藏]@1.2.3.4:8080` ✔ |
| `http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080` | `http://[口令已隐藏]@1.2.3.4:8080` ✔ |
| `bob:zorblax wickerbasket@1.2.3.4:8080` | `bob:xxxxx@1.2.3.4:8080` ✔ |
| `bob:zorblax wickerbasket@midpart@1.2.3.4:8080` | `bob:xxxxx@1.2.3.4:8080` ✔ |

**反向（无凭据 ⇒ 必须原样保留）** —— 我逐条实测，全部原样：
`proxy=1.2.3.4:8080` / `proxy-file=proxies.txt` / `accounts-dsn=postgres://127.0.0.1:1/db` /
裸 `1.2.3.4:8080` / 裸 `postgres://127.0.0.1:1/db` / 裸 `bob@1.2.3.4:8080` ✔

**我的独立变异自证**（仓库外拷贝，锚点 CRLF，逐字节还原 + sha1 一致）：

| 变异 | 改法 | 结果 |
|---|---|---|
| **NEW-A**（有 `=` 的分支：值区域退回「只到 token 尾」） | `maskProxyRegion(line, f.valStart, len(line))` → `… f.valStart, f.end)` | **红**，且**只**红在 `TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令` 一条；输出变成 `proxy=1.2.3.4:8080:bob:xxxxx wickerbasket`（F7 的原始症状）✔ |
| **NEW-B**（裸片段分支：值区域退回「只到 token 尾」） | `maskProxyRegion(line, f.start, len(line))` → `… f.start, f.end)` | **红**，且**只**红在 `…/带空格的四段式代理口令(裸形态)` 一条 ✔ |

⇒ 两条变异**各自只**打红对应的那一条子用例 ⇒ 牙是真的、定位精确（不是靠别的用例顺带红）。

**与 `e562fb6` 的对照（我实测）**：旧版上
`proxy=1.2.3.4:8080:bob:zorblax wickerbasket` ⇒ `…:bob:xxxxx wickerbasket`（F7 症状）；
`proxy=bob:zorblax wickerbasket@1.2.3.4:8080` ⇒ **整条口令原样**；
`bob:zorblax wickerbasket@1.2.3.4:8080`（裸）⇒ **整条口令原样**；
`http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080`（裸）⇒ `midpart` 原样。
⇒ 本轮不仅修好了 F7 描述的那一条，还**顺手关掉了三条更严重的整条泄漏**。

**⇒ 裁决：F7 ADDRESSED。**

---

### 1.2 F8（Minor）·「不许误抹」方向在**裸片段**上没有用例钉住 ⇒ **ADDRESSED**

**新增用例**：`internal/cliconf/cliconf_test.go:583-617`（T53.49
`TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials`），三条**裸片段**：

| 子用例 | 输入 | 断言的「该保留的还在」 |
|---|---|---|
| 裸的代理地址(没有凭据) | `1.2.3.4:8080` | `1.2.3.4:8080` |
| 裸的 DSN(没有凭据) | `postgres://127.0.0.1:1/db` | `postgres://127.0.0.1:1/db` |
| 裸的 user@host:port(只有用户名) | `bob@1.2.3.4:8080` | `bob@1.2.3.4:8080` |

另外补了 T53.48（`cliconf_test.go:551-581`）钉住**带 `=`** 的反向形态。

**我的独立变异自证**：

| 变异 | 改法 | 结果 |
|---|---|---|
| **NEW-4**（把裸片段**整段抹掉**） | `b.WriteString(redactUserinfo(line[f.start:f.end]))` → `b.WriteString(fullyRedacted)` | **红**，T53.49 的**三条子用例全部红**（输出 `…: "***", want 原样保留 "1.2.3.4:8080"`）✔ |

⇒ 「裸片段被整段抹掉 ⇒ 必红」成立 ⇒ 牙是真的。

**全局约束自查（简报 §3）**：

- **占位值尾巴自带凭据词 ⇒ 断言恒真**这个坑**没有踩**：新占位值 `zorblax wickerbasket`
  逐字核对词表（secret / token / password / passwd / passphrase / apikey / api-key / key /
  credential / auth）—— **一个都不含** ⇒ 尾巴不会被规则 A 顺手抹掉 ⇒ 断言不是恒真。
  且新用例**断的是后半截 `wickerbasket`**（真正会漏出去的那一截）✔
- **断言查真实值不出现 / 该保留的还在**：`grep 'xxx'` 全文件查不到对 `***` / `xxxxx`
  出现与否的断言 ✔
- **一个用例一个文件**：每个子用例各自 `writeConf(t, …)`（内部 `t.TempDir()`）✔
- **全离线 / 不继承 `OPENAI_*`** ✔；**无真实凭据** ✔；**注释中文、标识符英文** ✔
- **编号唯一**：`T53.47` / `T53.48` / `T53.49` 全仓只出现在 `cliconf_test.go`（已 grep）✔
- **`gofmt`**：从索引看 `gofmt -d` 差异 **0 字节**（两个文件都干净）✔

**⇒ 裁决：F8 ADDRESSED。**

---

### 1.3 F1 / F2 / F3 / F3' / F4 / F5 / F6 / Minor 1 / Minor 2 **有没有回退**？⇒ **F1 与 F3' 回退了**（见 §3.1 的 F9）

**依据一（旧变异仍然红）** —— 我在仓库外拷贝上把历轮变异全部重跑：

| 旧变异 | 改法 | 仍然红的用例 |
|---|---|---|
| **M1** `isSpaceByte` | `return c == ' ' \|\| …` → `return false` | `BadLineKeepsDSNQueryAndOtherFragments`（含 `userinfo_不许跨片段吞内容`）、`BadLineScansEveryFragment` |
| **M2** 规则 A 关键词判定 | `k := strings.ToLower(strings.TrimSpace(key))` → `k := ""` | 规则 A 的一大批用例（`BadLineNeverEchoesNonDSNCredentials` / `BadLineScansEveryFragment` / `BadLineWithSpacesAroundEquals` / `BadLineMasksLoneSensitiveFragment`） |
| **M3** `internal/util` 的代理形状判定 | `return info.hasCred` → `return false && info.hasCred` | `BadLineNeverEchoesNonDSNCredentials/代理口令(四段式)`、`BadLineWithSpacesAroundEquals/带空格的代理口令(四段式)`、**本轮新用例** `BadLineMasksProxyPasswordWithSpaces/{带空格的四段式代理口令, 带空格的 user:pass@host 形态代理口令}` |
| **M4** 规则 A（有 `=` 的分支） | `case f.hasEq && isSensitiveKey(f.key):` → `… && false && …` | 规则 A 的一大批用例 |
| **N4** `maskAll` 消费点 | `case f.maskAll:` → `case false && f.maskAll:` | `BadLineMasksLoneSensitiveFragment`（两条） |
| **N6** 裸片段不走规则 B | 裸片段分支的 `maskProxyRegion` 那一支改成恒不生效 | `BadLineMasksBareProxyCredentials`（两条）**＋** `BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令(裸形态)` |
| **N8** 有 `=` 的分支「值吃到行尾」 | `if isSensitiveKey(f.key) {` → `if false && …` | `BadLineWithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)` |
| **N9** 没有 `=` 的分支「值吃到行尾」 | `f.val = line[valStart:]` → `line[valStart:v]` | `BadLineWithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)` |

⇒ 历轮钉住 F1/F2/F3/F3'/F4/F5/F6/Minor 1/Minor 2 的用例**仍然有牙**，本轮没有把它们弄钝。

**依据二（新旧差分）** —— 见 §2.3：**F7/F8 这一轮的改动没有收窄任何一层**，
反而在 265 行上比旧版**抹得更狠**（F7 的目标）。

**依据三（「不许回退 maskTail」的等价检查）** —— 上一轮复评用 1226 行语料做过
「上一版 vs 本轮」差分，结论是「新版露出更多的行数 = 0」。
⚠️ **本轮我用自己的 2024 行语料重做了一遍**（§2.3）⇒ **结论不再成立**：
**新版露出更多的行数 = 45**（全部是同一个新形状，见 §3.1 F9）⇒
**F1 / F3' 那一层被本轮的实现改动回退了**。

---

### 1.4 NEW-C 的裁决（协调方点名要我独立裁决的那一条）

> 简报 §2 的 NEW-C：「兜底『形态像带 userinfo 的 URL ⇒ 整段抹』失效」⇒ 🟢 **没红**
> ⇒ 协调方分析：「被摘掉后，`maskProxyRegion` 的安全网（抹不动 ⇒ 调用方整段抹）会兜住
> ⇒ **不漏凭据** ⇒ 属于**冗余层**，因此『不需要测试牙』」

**我的裁决：协调方的结论不成立。** 我把 NEW-C 拆成**两个不同的变异**分别打，
结论与协调方给的证据**不一致**，而且「没红」的**真正原因**不是「冗余」：

| 变异 | 改法 | `go test ./internal/cliconf/` | 我探针里的**裸形态**输出 | 结论 |
|---|---|---|---|---|
| **NEW-C1**（**整层**失效：判定侧 + 脱敏侧一起没） | `splitUserinfo` 里 `at := strings.LastIndex(seg, "@")` → `at := -1` | **红** —— 且**只**红在 `BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令(口令里带 @)` 一条（输出 `proxy=http://bob:[口令已隐藏]@midpart@1.2.3.4:8080` ⇒ `midpart` 漏出） | — | ⇒ **这一层有牙**（与执行者自己报告里的 NEW-2 一致）⇒ **不是冗余层** |
| **NEW-C2**（**只摘脱敏侧**，判定侧还在） | `maskedProxy` 里 `if masked, ok := userinfoURLMasked(s); ok { return masked }` 整支删掉 | **绿**（一条都不红）—— 与协调方说的「没红」一致 | `http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080` ⇒ `http://bob:[口令已隐藏]@**midpart**@1.2.3.4:8080` ⇒ **`midpart`（口令的后半截）漏出** | ⇒ 「没红」= **覆盖缺口**，不是冗余 |

**「没红」的真正原因（协调方推理里的那个安全网）**：

- `maskProxyRegion` 的安全网（`cliconf.go:258-261`：判定说有凭据、却抹不动 ⇒ 整段抹）
  **只接在「有 `=`」那一个分支上**（`cliconf.go:252-266`）；
- **裸片段分支（`cliconf.go:275-287`）没有这层安全网** —— 它 `ok == false` 时直接
  `b.WriteString(redactUserinfo(line[f.start:f.end]))`（`cliconf.go:287`），
  而 `redactUserinfo` 只抹到**第一个** `@` ⇒ 口令里带 `@` 时后半截原样出去。
- ⇒ NEW-C2 之下：`proxy=` 形态被安全网兜住（输出 `proxy=***`，不漏），
  **裸形态没有兜底 ⇒ 漏**。而现有用例里「口令里带 `@`」那条用的是 **`proxy=` 形态**
  ⇒ **没有一条用例覆盖「裸形态 + 口令里带 `@`」** ⇒ 测试全绿，漏洞看不见。

**⇒ 裁决：NEW-C「没红」这件事本身**不是**问题**；但**「冗余层、不需要测试牙」这个结论是错的**
—— 这一层恰恰是**裸形态下唯一**挡住「口令后半截泄漏」的东西，而它**没有测试牙**
（见 §3.2 的 F10）。

---

### 1.5 硬判据 ②（Postgres）· **本机 SKIP，不算验过** ⇒ 仍归 P5-3-V 人工卡

- 实测：`go test ./cmd/gateway/ -v` 里 T53.23 ②（`TestOpenStoresUsePostgresWhenDSNSet`）
  与 T53.25（`TestTwoSchedulersShareOnePostgresAccount`）在没有 DSN 时都是 `--- SKIP`
  ⇒ **本轮我没有任何 Postgres 侧的真实验证**。
- 按简报 §5 做**代码审查级**核对「那两条用例的写法是不是真的与表状态无关」：

| 观察点 | 位置 | 结论 |
|---|---|---|
| 邮箱 / 设备号唯一性 | `cmd/gateway/main_test.go:1489`（T53.23 ②）与 `:1739`（T53.25）都用 `time.Now().UnixNano()` 拼 `email` 与 `deviceID` | ⇒ 两次运行不会撞 `accounts.email` / `device_id` 的 UNIQUE ⇒ **与表里已有状态无关** |
| T53.25 只认「指定的那一个账号」 | `acquireOnly(ctx, sch, accID)` 点名，loader 走 `restricted()` 只放行指定 id | ⇒ 不依赖「表里恰好只有 N 个 fresh 账号」⇒ **与表状态无关** |
| 抢占的原子性 | `internal/pool/postgres` 的 `claimAccount`：`UPDATE accounts SET status='in_use' … WHERE id = $5 AND status = 'fresh'` + `RowsAffected() == 1` 才算抢到 | ⇒ 并发下只有一个能抢到 ⇒ 断言「两个调度器共享同一个 Postgres 账号」是**确定性**的，不靠运气 |
| 候选集收缩 | `candidateIDs` 追加 `AND id IN (…)` | ⇒ 不会抢到别的账号 ⇒ 与表里其它 fresh 账号无关 |
| 断言强度 | T53.25 断言的是「领到的**就是** `accID`」 | ⇒ 比「恰好一个」更强 ⇒ 抢错号也会红 |

⇒ **代码审查结论**：T53.23 ② / T53.25 的写法**确实是表状态无关的**。
⇒ 但**本机没有 Postgres ⇒ 硬判据 ② 本轮仍未被执行过**（不允许把 SKIP 当「验过了」）
⇒ **该项继续挂 P5-3-V 人工卡**。

---

## 2. 测试牙矩阵（更新版）

自建 13 行矩阵（在仓库外拷贝上逐条变异 + 逐字节还原 + sha1 校验）。
**「有牙」= 摘掉这一层后，对应用例必红**。

| # | 层（实现位置） | 上一轮 | 本轮 | 钉住它的用例 | 我的变异结果 |
|---|---|---|---|---|---|
| N1 | 规则 A 整体（`cliconf.go:196-207`） | 有牙 | **仍成立** | `BadLineNeverEchoesNonDSNCredentials`、`BadLineScansEveryFragment`、`BadLineWithSpacesAroundEquals`、`BadLineMasksLoneSensitiveFragment` | M2 → 红 |
| N2 | 规则 A · 没有 `=` 的分支（`cliconf.go:377-397`） | 有牙 | **仍成立** | `BadLineWithSpacesAroundEquals/{根本没有等号, 凭据值里带空格(没有等号,尾巴不含凭据词)}`、`BadLineMasksLoneSensitiveFragment` | M2 → 红 |
| N3 | 规则 B · `util.HasProxyCredentials`（`internal/util/redact.go:105-108`） | 有牙 | **仍成立** | `BadLineNeverEchoesNonDSNCredentials/代理口令(四段式)`、`BadLineWithSpacesAroundEquals/带空格的代理口令(四段式)`、**本轮新用例** `BadLineMasksProxyPasswordWithSpaces/{带空格的四段式代理口令, 带空格的 user:pass@host 形态代理口令}` | M3 → 红 |
| N4 | `maskAll`（消费点 `cliconf.go:244` ＋ 设置点 `cliconf.go:393`） | 有牙 | **仍成立** | `BadLineMasksLoneSensitiveFragment`（两条） | N4 → 红（两条） |
| N5 | `redactUserinfo`（裸片段上，`cliconf.go:287`） | 无牙 | ❌ **仍无牙** | —— | 摘掉它**不产生泄漏** ⇒ 维持 **M712**（但见 §3.2 F10：M712 的前提已变） |
| N6 | 裸片段走规则 B（`cliconf.go:281`） | 有牙 | **仍成立** | `BadLineMasksBareProxyCredentials`（两条） | N6 → 红（两条） |
| N7 | 规则 A · 有 `=` 的分支（`cliconf.go:248`） | 有牙 | **仍成立** | `BadLineNeverEchoesNonDSNCredentials`、`BadLineScansEveryFragment`、`BadLineWithSpacesAroundEquals` | M4 → 红 |
| N8 | 值吃到行尾（有 `=`，`cliconf.go:368-371`） | 有牙 | **仍成立** | `BadLineWithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)` | N8 → **只**红这一条 |
| N9 | 值吃到行尾（没有 `=`，`cliconf.go:389-390`） | 有牙 | **仍成立** | `BadLineWithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)` | N9 → **只**红这一条 |
| **N10**（本轮新增） | **值区域吃到行尾（有 `=`）**（`cliconf.go:257`） | — | ✅ **有牙** | `BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令` | NEW-A → **只**红这一条 |
| **N11**（本轮新增） | **值区域吃到行尾（裸片段）**（`cliconf.go:281`） | — | ✅ **有牙** | `BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令(裸形态)` | NEW-B → **只**红这一条 |
| **N12**（本轮新增） | **userinfo 兜底 · 判定侧**（`cliconf.go:468-474`） | — | ✅ **有牙** | `BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令(口令里带 @)` | NEW-D → **只**红这一条 |
| **N13**（本轮新增） | **userinfo 兜底 · 脱敏侧**（`cliconf.go:448-450`） | — | ❌ **无牙** | —— | NEW-C2 → **绿**；但**裸形态会漏后半截** ⇒ §3.2 **F10** |
| **N14**（本轮新增） | **被规则 B 吃掉的尾巴里，后续片段仍走规则 A**（`cliconf.go:264-266` / `:284-285`） | — | ❌ **无牙 ⇒ 且有洞** | —— | 2024 行语料差分：**45 行新版露出更多** ⇒ §3.1 **F9** |
| **N15**（本轮新增） | **裸片段整段抹（反向牙）** | — | ✅ **有牙** | `BadLineKeepsBareFragmentsWithoutCredentials`（三条，T53.49） | NEW-4 → 红**三条** |
| X1 | `isSensitiveKey` 里的 `TrimLeft(k, "-")`（`cliconf.go:200`） | 无牙 | ❌ 仍无牙 | —— | 摘掉它**不产生泄漏** ⇒ 非泄漏项，不升级为发现 |

**汇总**：上一轮 11 行表里的 N4 / N6 / N8 / N9 四行**仍然成立**；N1/N2/N3/N7 仍然成立；
N5 / X1 仍无牙但都不产生泄漏 ⇒ 不升级为发现。
本轮新增 6 行：N10 / N11 / N12 / N15 **有牙**（各由一条指名道姓的用例钉住），
**N13 无牙**（F10）、**N14 无牙且有洞**（F9）。

---

## 3. 本轮 diff 里新引入的问题

### 3.1 F9 · **Critical** · 代理片段**之后**的敏感键值被**原样回显**（凭据泄漏 · **回退**）

- **位置**：`internal/cliconf/cliconf.go:252-266`（有 `=` 的分支）与 `cliconf.go:275-287`（裸片段分支）
  —— 具体是这两处的 **`prev = end` + `break fragments`**。
- **机制**：
  1. 规则 B 命中时，代码把「值 → 行尾」整截交给 `maskProxyRegion`，拿到 `masked`；
  2. `util.RedactProxyCredentials` 对 **`user:pass@host:port`** 形态的 `masked` 是
     「只把口令换成 `xxxxx`，**其余原样保留**」（`internal/util/redact.go:227-232`）
     ⇒ **`masked` 里还带着整条尾巴的后半截**（后面那些片段的原文）；
  3. 代码 `prev = end; break fragments` ⇒ **后面的片段再也没机会走规则 A**
     （规则 A = 键名含凭据词 ⇒ 值整段抹）；
  4. ⇒ **同一行里排在代理片段后面的敏感键，它的值原样进错误文本**。
- **我的实测（真实代码，仓库外探针）** —— 全部是 **HEAD `d137d16` 的输出**：

| 输入行 | **新版（HEAD）输出** | **旧版（`e562fb6`）输出** |
|---|---|---|
| `proxy=bob:placeholder-pw@1.2.3.4:8080 control-secret=placeholder-multi-secret` | `proxy=bob:xxxxx@1.2.3.4:8080 control-secret=**placeholder-multi-secret**` ❌ **泄漏** | `proxy=bob:xxxxx@1.2.3.4:8080 control-secret=***` ✔ |
| `proxy=http://bob:placeholder-pw@1.2.3.4:8080 control-secret=placeholder-multi-secret` | `proxy=http://[口令已隐藏]@1.2.3.4:8080 control-secret=**placeholder-multi-secret**` ❌ | `… control-secret=***` ✔ |
| `bob:placeholder-pw@1.2.3.4:8080 control-secret=placeholder-multi-secret`（裸） | `bob:xxxxx@1.2.3.4:8080 control-secret=**placeholder-multi-secret**` ❌ | `bob:xxxxx@1.2.3.4:8080 control-secret=***` ✔ |
| `proxy=bob:placeholder-pw@1.2.3.4:8080 proxy-token=placeholder-proxy-token` | `… proxy-token=**placeholder-proxy-token**` ❌ | `… proxy-token=***` ✔ |
| `proxy=bob:placeholder-pw@1.2.3.4:8080 credential=placeholder-credential` | `… credential=**placeholder-credential**` ❌ | `… credential=***` ✔ |
| `proxy=bob:placeholder-pw@1.2.3.4:8080 auth=placeholder-auth` | `… auth=**placeholder-auth**` ❌ | `… auth=***` ✔ |
| `proxy=bob:placeholder-pw@1.2.3.4:8080 apikey=placeholder-apikey` | `… apikey=**placeholder-apikey**` ❌ | `… apikey=***` ✔ |
| `proxy=bob:placeholder-pw@1.2.3.4:8080 control-secret placeholder-multi-secret`（无 `=`） | `… control-secret **placeholder-multi-secret**` ❌ | `… control-secret=***` ✔ |

- **不触发的形态**（我也实测了，便于缩小范围）：
  - 代理片段**没有凭据**（`proxy=1.2.3.4:8080 control-secret=…`）⇒ 规则 B 不命中 ⇒ 安全 ✔
  - **四段式**（`proxy=1.2.3.4:8080:bob:pw control-secret=…`）⇒ `util` 的四段式 `masked`
    把**第三个冒号之后全部**替换掉 ⇒ 后面的片段被整段吞掉 ⇒ **不漏**（但诊断价值全失，见 F11）
  - 敏感键**排在代理片段前面** ⇒ 规则 A 先命中并吃掉行尾 ⇒ 安全 ✔
  - 后面的片段是 **DSN 带口令** ⇒ 被 `redactLine` 的第 ② 步（`internal/pgdsn`）兜住 ✔
    （`proxy=…@… accounts-dsn=postgres://u:placeholder-pw2@…` ⇒ `postgres://[口令已隐藏]@…`）
- **为什么测试全绿看不见它**：现有的「一行里挤了多个开关」用例（T53.40，
  `cliconf_test.go:182-186`）输入是 `foo=bar control-secret=placeholder-multi-secret`
  —— **第一个片段不是代理** ⇒ 规则 B 不命中 ⇒ 走不到这条路径 ⇒ 用例照样绿。
  ⇒ **缺一条用例**：形如 `proxy=bob:pw@host:port control-secret=…` 必须被钉住。
- **为什么这条是**回退**：它破的正是 F1 / F3'（`BadLineScansEveryFragment` 那一层，
  「一行里挤了多个开关 ⇒ 后面的凭据不许原样出去」）。`e562fb6` 上是好的。
- **触发条件（运维视角）**：配置文件里**一行写了两个开关**（`proxy=… control-secret=…`）
  且**整行漏了 `-` 前缀**（那正是这个错误路径存在的理由）⇒ 整条 `control-secret` 的值
  进 stderr ⇒ 进日志 / 告警 / 工单。
- **建议（方向，不代劳）**：规则 B 吃掉尾巴之后，**尾巴里剩下的片段仍要过规则 A**。
  最小改法：在写出 `masked` 之前，对 `masked` 里**尚未脱敏的那部分**再走一遍
  「敏感键 ⇒ 值整段抹」（注意别递归回规则 B，否则 `bob:xxxxx@…` 会自激）。
  配套用例：`proxy=bob:pw@host:port control-secret=…` ⇒ 断言 `…` **不出现**。

### 3.2 F10 · **Important** · 裸片段分支**没有**「判定说有凭据、却抹不动 ⇒ 整段抹」的安全网 ⇒ URL 兜底层的**脱敏侧无牙**

- **位置**：`cliconf.go:257-261`（有 `=` 的分支**有**安全网）vs `cliconf.go:281-287`
  （裸片段分支**没有**：`ok == false` 时直接 `b.WriteString(redactUserinfo(line[f.start:f.end]))`）。
- **后果（实测）**：把 `maskedProxy` 里的 `userinfoURLMasked` 那一支摘掉（NEW-C2）⇒
  测试**全绿**，但**裸形态**的 URL 代理口令（口令里带 `@`）会**漏掉后半截**：
  `http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080`
  ⇒ `http://bob:[口令已隐藏]@**midpart**@1.2.3.4:8080`（`midpart` 是口令的一部分）。
- **为什么重要**：这一层是**裸形态下唯一**挡住「口令后半截泄漏」的东西，
  却**一条用例都没有** ⇒ 将来一次重构就能把它摘掉，**而测试不会红**。
  ⚠️ 与 **M712** 同族，但 **M712 的前提（「摘掉它**不漏凭据**」）在本轮已经不成立**
  ⇒ M712 的登记内容需要更新（它描述的是 `redactUserinfo`，而现在是新的一层）。
- **建议**：① 裸片段分支补上与有 `=` 分支对称的整段抹安全网；
  ② 补一条用例：裸形态 + 口令里带 `@` ⇒ 断言口令后半截**不出现**。
  （这两条做完，NEW-C2 就会红 ⇒ 这一层就有牙了。）

### 3.3 F11 · **Minor** · `userinfoURLMasked` 在**整条尾巴**上工作 ⇒ **跨片段吞内容**，破了 Minor 2 的不变量

- **位置**：`cliconf.go:492-499`（`userinfoURLMasked`）+ `cliconf.go:510-525`（`splitUserinfo`）
  —— 两者拿到的都是「值 → 行尾」这一整截。
- **实测**：`foo=http://h -x=a:b@c`
  - 旧版（`e562fb6`）⇒ `foo=http://h -x=a:[口令已隐藏]@c`（散文保住）
  - 新版（HEAD）⇒ `foo=http://[口令已隐藏]@c` ⇒ **`http://h ` 与 `-x=a:b` 都被吞掉**
- **为什么是问题**：Minor 2（T53.44，`cliconf_test.go:657-677`）写死的不变量是
  「userinfo **按片段处理** ⇒ 跨片段的散文保住」，而 `cliconf.go:228` 的注释
  「③ **URL 形态**：整段 userinfo 抹掉（**按片段**处理 ⇒ 不跨片段吞内容）」
  与 `redactUserinfo` 自己的注释（`cliconf.go:541-543`：「⚠️ **按片段调用,不按整行**
  —— 在整行上找 `://` 与 `@` 会**跨片段**吞内容」）
  **现在都与实现不符** ⇒ 新的这一层干的正是 `redactUserinfo` 注释里警告的那件事。
  ⚠️ 现有的 Minor 2 用例（`foo=http://h -x=a@b`，**没有冒号**）仍然绿
  ⇒ **这个回归没有测试牙**。
- **严重度说明**：方向安全（多抹、不漏）⇒ Minor；但它**破了先前一轮修好的不变量**，
  且**注释会骗人** ⇒ 至少要把 `cliconf.go:228` 与 `redactUserinfo` 的注释改成与实现一致，
  或把这一层限制在片段内（⚠️ 但限制在片段内会打回 F7，见 F9 的修复方向要一起想）。

### 3.4 F12 · **Minor** · 过度脱敏的两条（执行者已列 N-1 / N-2）**未登记进 `deferred-minors.md`**

- **N-1**（判定侧现在看的是「值 → 行尾」整截 ⇒ `util` 的四段式分析可能把尾巴里
  恰好长得像四段式的普通文本认成代理）：`foo=bar a=1:2:3:4` ⇒ `foo=bar a=1:2:3:xxxxx`。
- **N-2**（规则 B 命中时值区域吃到行尾 ⇒ 同行后面的片段被一起吞掉）：
  `proxy=1.2.3.4:8080:bob:zorblax -x=1` ⇒ `proxy=1.2.3.4:8080:bob:xxxxx`（`-x=1` 没了）；
  旧版是 `…xxxxx -x=1`。⚠️ 这也是 F9 修复时要一起权衡的点。
- 执行者报告 §10 已写这两条，但 `docs/orchestration/deferred-minors.md` **本轮只加了
  M713 / M714**（协调方的提交 `380bcdc` / `abb08e2` 带进来的）⇒ **N-1 / N-2 没有登记**
  ⇒ 建议补登记（Minor，不阻塞）。

### 3.5 其余全局约束（逐条自查，无问题）

- **真实凭据只走环境变量 / 命令行参数**：新用例只出现占位值
  （`zorblax wickerbasket` / `placeholder-multi-secret` / `placeholder-proxy-pw` …）✔
- **测试全部离线**：新用例不碰网络、不碰数据库 ✔
- **不实现手机短信验证码**：本轮无关 ✔
- **临时辅助工具用完即删、不提交**：探针与脚本都在仓库外，用完即删 ✔
- **注释与文档用中文、标识符英文；注释说「为什么」**：新注释质量高（把「为什么只取第一个空白
  会漏半个口令」「为什么取最后一个 `@`」「为什么整段抹（含用户名）」都写清楚了）✔
- **错误信息里不回显凭据**：❌ **被 F9 破了**（其余形态仍然成立）
- **`internal/util` 是 stdlib-only 叶子包**：未改，blob 哈希不变 ✔
- **`internal/cliconf` 包文档「本包只做解析,不懂任何具体的开关名」**：
  `credentialKeyWords`（`cliconf.go:182-193`）未动，仍是**通用凭据词**表，
  没有长成具体开关名白名单 ✔
- **形状判定只走 `internal/util`**：`cliconf.go` 里**没有**另写一份四段式判定 ✔
  （⚠️ 但新增的 `userinfoURLMasked` 是**第二处「代理形状」判定** —— 它判的是
  「URL 形态的 userinfo」，`util` 认不出（带裸空格的 URL ⇒ `url.Parse` 报错）才走它；
  简报 §3 禁的是「另写一份**四段式**判定」，这一条没被破，但「代理形状只有一份」这条
  大原则被**软化**了 ⇒ 记一笔观察。）

---

## 4. 范围外的观察

**完全在本轮 diff 之外的问题；不阻塞本卡。**

1. **Postgres 侧仍是 SKIP**（§1.5）⇒ 硬判据 ② 继续挂 **P5-3-V** 人工卡。
2. **M713**（值单独成一行且不含任何凭据词 ⇒ 原样回显）**依旧在**；本轮没碰它。
3. **M714**（键名被原样回显）**依旧在**；本轮没碰它。
4. **M712**（`redactUserinfo` 在裸片段上无牙）**依旧在**，但 ⚠️ **它的前提需要更新**：
   它写的是「摘掉它**不漏凭据**」；本轮新增的 `userinfoURLMasked` 在**裸形态**上
   摘掉**会**漏（§3.2 F10）⇒ 建议把 M712 改成「用户 info 兜底层（`redactUserinfo`
   与 `userinfoURLMasked`）在裸片段上无牙，且后者摘掉会漏口令后半截」。
5. **脱敏器的固有局限（不是本卡能修的）** —— 我在探测时顺手实测到两个**旧版就有**、
   本轮**没有变化**的形态（记在这里，免得将来被误记成新问题）：
   - `host.example:port:bob:zorblax` ⇒ **原样回显**（`util` 的四段式要求第二段是数字端口）
   - `proxy=http://bob:zorblax` ⇒ **原样回显**（`url.Parse` 报「invalid port」⇒ `util` 认不出，
     而 `userinfoURLMasked` 要求 userinfo 段里有 `@` ⇒ 也不触发）—— 形态本身是坏的代理 URL，
     但「认不出的写法」按 `util` 的契约是「宁可少抹」⇒ 属既有取舍。
6. **`internal/util` 的 `RedactProxy`（保守版）认不出的写法一律返回 `***`**
   ⇒ `cliconf` 用的是 `RedactProxyCredentials`（只抹口令那版）⇒ 形态认不出时**原样返回**
   ⇒ 这是 `util` 自己的契约（`redact.go:117-120` 写明）⇒ **不是本卡的问题**，
   但它正是 F10 那类「认不出 ⇒ 保守少抹」的来源之一。

---

## 5. 结论

**仍有发现未修 —— 修复轮 4/5 不通过。**

- **F7 → ADDRESSED**：五种（+四条）形态我独立实测全部达成；NEW-A / NEW-B 两条变异
  **各自只**打红对应的那一条子用例 ⇒ 牙是真的、定位精确；与旧版对照还顺手关掉了三条
  更严重的整条泄漏。
- **F8 → ADDRESSED**：T53.49 三条裸片段用例 + NEW-4 变异（三条全红）⇒ 有牙；
  「占位值尾巴自带凭据词 ⇒ 断言恒真」这个坑没踩。
- **但本轮 diff 引入了一个 Critical 的凭据泄漏回退**：
  **F9** —— 代理片段**之后**的敏感键值被**原样回显**（`proxy=bob:pw@host:port control-secret=…`
  ⇒ `control-secret` 的值整条进错误文本）。`e562fb6` 上是好的 ⇒ 这是**回退**，
  且**破的正是 F1 / F3' 那一层**（「一行里挤了多个开关」），而**现有测试看不见它**
  （T53.40 的输入第一个片段不是代理）。我的 2024 行语料差分给出硬证据：
  **新版露出更多的行数 = 45**（上一轮复评的同类差分结论是 0）。
- 另有 **F10（Important）**：裸片段分支缺「整段抹」安全网 ⇒ URL 兜底层的**脱敏侧无牙**
  （摘掉它，裸形态的口令后半截会漏，测试全绿）—— 这也**推翻了协调方对 NEW-C 的
  「冗余层、不需要测试牙」的分析**。
- 另有 **F11（Minor）**：新的 userinfo 兜底层跨片段吞内容，破了 Minor 2 的不变量
  且注释与实现不符；**F12（Minor）**：执行者的 N-1 / N-2 未登记进 `deferred-minors.md`。
- **没有回退的部分**：F2 / F3 / F4 / F5 / F6 / Minor 1 —— 旧变异全部仍然打红。
- **硬判据 ②（Postgres）**：本机 SKIP，**不算验过** ⇒ 继续挂 **P5-3-V** 人工卡；
  代码审查确认那两条用例的写法**与表状态无关**（唯一邮箱/设备号 + 命名账号 restrict +
  `UPDATE … WHERE id=$5 AND status='fresh'` + `RowsAffected()==1` + `AND id IN (…)`）。

**建议**：开**修复轮 5/5**，只修三条（按优先级）：
① **F9**（必须）：规则 B 吃掉尾巴后，尾巴里剩下的片段仍要过规则 A
＋ 补一条 `proxy=bob:pw@host:port control-secret=…` 的用例；
② **F10**：裸片段分支补上对称的整段抹安全网 ＋ 补一条「裸形态 + 口令里带 `@`」的用例
（做完 NEW-C2 就会红）；
③ **F11**：把 `cliconf.go:228` 与 `redactUserinfo` 的注释改成与实现一致（或把这一层
限制在片段内 ⇒ 需与 F9 的修法一起权衡）。
**另请**：把 N-1 / N-2 补登记进 `deferred-minors.md`，并更新 M712 的前提。

---

### 附：本次复评的合规声明

- **只读**：工作区 / 索引 / HEAD / 分支状态**未改**（`git status --short` 空，
  `git reflog` 里没有我的条目）；**未提交任何东西**；
  **唯一**新建/覆盖的文件是本报告 `docs/orchestration/reports/P5-3-task5-fix4-rereview.md`。
- 探针与变异**一律**打在仓库外的临时拷贝（`C:\Users\admin\p53fix4rr\`）上；
  探针文件（`zz_probe_test.go` / `zz_dump_test.go` / `zz_leak_test.go`）与脚本用完即删；
  该临时目录**已整体删除**。
- 变异还原**逐字节**完成并用 sha1 校验
  （`cliconf.go` = `71762fdc6aab0841181bbd02b2f70add4e6e233d`，
  `internal/util/redact.go` = `7d7bf20faf48318ffb75fd63bbdee88eeda71c55`）；
  **全程未使用** `git checkout --` / `git restore` / `git reset`（任何形式）。
- 本机无 Postgres ⇒ PG 用例的 SKIP **未**被当作「验过了」。
- ⚠️ 说明：复评期间仓库 HEAD 由 `d137d16` 前进到 `f3cd4c1`（协调方的**只改文档**提交：
  `docs/orchestration/status.json` + `docs/orchestration/tasks/P5-3.md`）⇒
  **代码零差异** ⇒ 本报告的全部裁决对两个头都成立。
