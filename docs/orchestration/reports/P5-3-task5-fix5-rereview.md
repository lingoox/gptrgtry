# P5-3 · Task 5 · 修复轮 5/5 · **范围复评**报告

> 复评者：代码范围复评者（scoped re-review）
> 依据简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-5-fix5-rereview-brief.md`
> 上一轮依据：`docs/orchestration/reports/P5-3-task5-fix4-rereview.md`（结论：Needs fixes）
> 本轮执行者报告：`docs/orchestration/reports/P5-3-task5-fix5-report.md`
> 基线 `e562fb6`（修复轮 3/5 末）⇒ 代码头 `5a91d3b`（实现）＋ `0e186aa`（报告补交）
> ⚠️ 复评期间协调方又落了 `5f87b3d`（**只动 `docs/orchestration/**`**）⇒ **代码零差异** ⇒ 本报告的裁决对三个头都成立。

---

## 0. 复评方法与证据来源

| 项 | 做法 |
|---|---|
| 提交边界 | 自己跑 `git log` / `git diff --stat 8dc77c0..5a91d3b` / `git diff --stat e562fb6..HEAD -- internal/util/`（不只信 diff 包）⇒ **只动 `internal/cliconf` 两个文件**；`internal/util` 自 `e562fb6` 起**一字未改**（`git diff` 无输出）✔ |
| 探针 | 真实代码探针（`cliconf.ConfigFileArgs` 实际调用 ＋ 包内 `redactLine`）打在**仓库外拷贝**里，探针文件用完即删；**仓库内一个字节都没动**（`git status --short` 空） |
| 变异自证 | 全部在**仓库外**的干净拷贝上做（`git archive HEAD \| tar -x -C <临时目录>/repo`，**多套一层 `repo`**） |
| 锚点 | 本机导出是 **CRLF**（`git archive` 出来的 `cliconf.go` 全文 `\r\n`）⇒ 所有锚点按 CRLF 字节写 |
| 还原 | 每条变异跑完立刻从内存里的原始字节**逐字节**还原，并断言 sha1 一致（`cliconf.go` = `cedde8b7ea6cc3a371d4bf256168d9b2a0eb9ece`）；**全程未用** `git checkout --` / `git restore` / `git reset`（任何形式） |
| **新旧差分** | 自建 **6175 行**语料（18 种片段按 1~3 个**有序**组合），在**仓库外**的「新版拷贝」与「`e562fb6` 基线拷贝」上各跑一遍真实 `redactLine`，逐行比较**哪些凭据原子在输出里还看得见**（口径与简报 §2.3 一致） |
| 本机无 Postgres | T53.23 ② / T53.25 / `internal/pool/postgres` 的 `TestStoreSuite` 实测为 `--- SKIP` ⇒ **不计入「验过了」**（结论见 §5） |
| 临时目录 | `C:\Users\admin\p53fix5rr\`（`repo` / `oldrepo` / `f4` / `v_*` / `dir1_*` / `mut_*` / 探针 / 脚本）**已整体删除** |

### 0.1 验收（仓库外拷贝，独立复跑；`OPENAI_*` 全部 `unset`）

```
$ go build ./...   → BUILD OK
$ go vet ./...     → VET OK
$ go test ./... -count=1 → FAIL 计数 = 0（26 个包 ok）
$ go test ./cmd/gateway/ ./internal/pool/postgres/ -count=1 -v | grep '^--- SKIP'
--- SKIP: TestOpenStoresUsePostgresWhenDSNSet (0.00s)      ← T53.23 ②
--- SKIP: TestTwoSchedulersShareOnePostgresAccount (0.00s) ← T53.25
--- SKIP: TestStoreSuite (0.00s)                            ← internal/pool/postgres
```

---

## 1. 发现裁决

### 1.1 F9（Critical · 上一轮引入）· 代理片段**之后**的敏感键值被原样回显 ⇒ **ADDRESSED**

**实现（`internal/cliconf/cliconf.go`）**

| 位置 | 内容 |
|---|---|
| `:285` | `regionEnd := credentialRegionEnd(frags, i, line)` —— 凭据区域切边界 |
| `:286` | `masked, ok := maskProxyRegion(line, f.valStart, regionEnd)` —— 脱敏只作用在**区域**上 |
| `:293-295` | `prev = regionEnd` ＋ `skipUntil = regionEnd` ⇒ **没有 `break fragments`**（区域之后的片段继续走规则 A / 规则 B） |
| `:254-259` | `if f.start < skipUntil { continue }` ⇒ 被区域覆盖掉的片段**跳过**，但**不停止扫描** |
| `:350-362` | 新函数 `credentialRegionEnd`（切到**下一个敏感键值片段之前**；没有 ⇒ 整条尾巴） |
| `:243-244` / `:232-241` | 注释把「区域切边界」「不许 break」写清楚了 |

**我的独立实测（真实 `ConfigFileArgs`，仓库外探针）** —— 协调方点名的 8 条形态**全部**达成
（后面那个敏感键的值一个都不出现，代理的 host:port 与用户名留住）：

| 输入行 | HEAD 输出（真实） |
|---|---|
| `proxy=bob:zzM1@1.2.3.4:8080 control-secret=zzM2` | `proxy=bob:xxxxx@1.2.3.4:8080 control-secret=***` ✔ |
| `proxy=http://bob:zzM1@1.2.3.4:8080 control-secret=zzM2` | `proxy=http://[口令已隐藏]@1.2.3.4:8080 control-secret=***` ✔ |
| `bob:zzM1@1.2.3.4:8080 control-secret=zzM2`（裸） | `bob:xxxxx@1.2.3.4:8080 control-secret=***` ✔ |
| `proxy=bob:zzM1@1.2.3.4:8080 proxy-token=zzM2` | `… proxy-token=***` ✔ |
| `proxy=bob:zzM1@1.2.3.4:8080 credential=zzM2` | `… credential=***` ✔ |
| `proxy=bob:zzM1@1.2.3.4:8080 auth=zzM2` | `… auth=***` ✔ |
| `proxy=bob:zzM1@1.2.3.4:8080 apikey=zzM2` | `… apikey=***` ✔ |
| `proxy=bob:zzM1@1.2.3.4:8080 control-secret zzM2`（无 `=`） | `… control-secret ***` ✔ |

**我的独立变异自证**（仓库外拷贝，锚点字面且唯一、编译得过、逐字节还原 + sha1 一致）：

| 变异 | 改法 | 结果 |
|---|---|---|
| **MUT-G**（重新引入 `break fragments` ＝ F9 的老 bug） | 给 `for i, f := range frags` 加 `fragments:` 标签 ＋ `prev = regionEnd; break fragments` | **红**在 `BadLineMasksSensitiveFragmentsAfterProxy`（父 ＋ **7 个子用例全红**）✔ |
| **MUT-E**（摘掉「凭据区域切边界」） | `if isSensitiveKey(frags[j].key)` → `if false && …` | **红**在 `…/代理片段在前、敏感键没有等号` ✔（**只红这一条** —— 其余几条被「整段抹完再逐片段抹一遍」兜住，与执行者自陈 §12.3 一致） |

⇒ 两条变异**各自**打红对应用例 ⇒ **牙是真的**。

**⇒ 裁决：F9 ADDRESSED。**

---

### 1.2 F10（Important · 上一轮引入）· 裸片段分支缺安全网 ⇒ **ADDRESSED**

**实现**：`:312-319`（裸片段分支）现在与 `:285-290`（有 `=` 分支）**对称**：

```
regionEnd := credentialRegionEnd(frags, i, line)
hasCred := hasProxyCredentialsIn(line[f.start:f.end]) || hasProxyCredentialsIn(line[f.start:])
masked, ok := maskProxyRegion(line, f.start, regionEnd)
if !ok && hasCred {
    // 安全网（与「有 `=`」那一支**对称**）…
    masked, ok = fullyRedacted, true
}
```

**新用例**：`internal/cliconf/cliconf_test.go:738-782`（T53.51
`TestConfigFileArgs_BadLineMasksBareProxyPasswordWithAtSign`），两条子用例：

| 子用例 | 输入 | 断言的「真实值不出现」 |
|---|---|---|
| 裸形态的 URL 代理口令里带 `@` | `http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080` | `zorblax wickerbasket` ＋ `midpart` |
| 裸形态、形状认不出但尾巴认得出（**安全网的牙**） | `http://bob:placeholder-pw control-secret=placeholder-x@y` | `placeholder-pw` |

**我的独立变异自证**：

| 变异 | 改法 | 结果 |
|---|---|---|
| **MUT-F**（摘掉裸片段分支的安全网） | `if !ok && hasCred {` → `if false && hasCred {` | **红**在 `BadLineMasksBareProxyPasswordWithAtSign/裸形态、形状认不出但尾巴认得出(安全网的牙)` ✔ |

**我的独立实测**：裸形态 URL（口令里带 `@`）⇒ `http://[口令已隐藏]@1.2.3.4:8080`（`midpart` 消失）✔

**⇒ 裁决：F10 ADDRESSED。**

---

### 1.3 F11（Minor）· `userinfoURLMasked` 跨片段吞内容；注释与实现不符 ⇒ **ADDRESSED（按裁决只改注释）**

- 协调方裁决①「不许把 userinfo 的处理缩回片段内（会打回 F7）」**被遵守**：
  `foo=http://h -x=a:b@c` ⇒ HEAD 仍输出 `foo=http://[口令已隐藏]@c`（与修复轮 4/5 **完全一致**）✔ 行为**一个字没改**。
- 协调方裁决②「把注释改成与实现一致」**已完成**，共 4 处：
  - `cliconf.go:142-143`（`redactLine` 的 ① 块：「⚠️ **这一层可能跨片段** —— 规则 B 脱敏的那一截是「凭据区域」（可能跨片段）⇒ 散文会被一起吞掉 ⇒ **方向安全**的取舍（已登记 M716）」）
  - `cliconf.go:230`（规则 ③：「整段 userinfo 抹掉（**在凭据区域上**做 ⇒ 可能跨片段 ⇒ 见下面的说明）」）
  - `cliconf.go:613-621`（`userinfoURLMasked`：「⚠️ **这一层工作在「凭据区域」上，不是「一个片段」上**」＋ 举例 `foo=http://h -x=a:b@c` ⇒ `http://h -x=a:b` 都被吞掉 ＋ 已登记 M716）
  - `cliconf.go:671-679`（`redactUserinfo`：「⚠️ **拿到的这一截** —— ① **规则 B 命中时**：拿到的是「凭据区域」（可能**跨片段**）… ② **其它情形**：拿到的是**一个片段**的值」）

  ⇒ 注释与实现**现在一致**了 ✔

**⇒ 裁决：F11 ADDRESSED（注释已与实现对齐；行为按裁决保留，M716 已登记）。**

---

### 1.4 F1 / F2 / F3 / F3' / F4 / F5 / F6 / F7 / F8 有没有回退？⇒ **没有回退**

**依据一（旧变异仍然红）** —— 我在仓库外拷贝上把历轮的关键变异重跑：

| 变异 | 改法 | 结果（HEAD） |
|---|---|---|
| **MUT-M2**（规则 A 词表判定恒假） | `k := strings.ToLower(strings.TrimSpace(key))` → `k := ""` | **红 30 条** ✔（规则 A 那一大批用例） |
| **MUT-M3**（`internal/util` 的代理凭据判定恒假） | `internal/util/redact.go` 的 `return info.hasCred` → `return false && info.hasCred` | **红 9 条** ✔（`NeverEchoesNonDSNCredentials/代理口令(四段式)`、`WithSpacesAroundEquals/带空格的代理口令(四段式)`、`MasksProxyPasswordWithSpaces`、`MasksSensitiveFragmentsAfterProxy` …） |
| **MUT-N8**（敏感键（**有 `=`**）的值不吃到行尾） | 删掉 `scanFragments` 里 `if isSensitiveKey(f.key) { f.val = line[valStart:]; f.end = len(line) }` 整块 | **红**在 `WithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)` ✔（只红这一条） |
| **MUT-N9**（敏感键（**没有 `=`**）的值不吃到行尾） | `f.val = line[valStart:]` → `f.val = line[valStart:v]`；`f.end = len(line)` → `f.end = v` | **红**在 `WithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)` ✔（只红这一条） |
| **MUT-D**（userinfo 兜底**判定侧**摘掉） | `at := strings.LastIndex(seg, "@")` → `at := -1` | **红 5 条** ✔（`…带空格的 URL 形态代理口令(口令里带 @)`、`…BadLineMasksBareProxyPasswordWithAtSign` 父 ＋ 2 子） |
| **MUT-A'**（**有 `=`** 的分支：区域退回「只到自己这一截」） | `regionEnd := credentialRegionEnd(frags, i, line)` → `regionEnd := f.end` | **红**在 `BadLineMasksProxyPasswordWithSpaces`（父 ＋ **4 个子用例**）✔ ⇒ **F7 的牙还在** |
| **MUT-B'**（**裸片段**的分支：区域退回「只到自己这一截」） | 同上（裸片段那一支） | **红**在 `…带空格的四段式代理口令(裸形态)`、`…带空格的 URL 形态代理口令(裸形态)`、`…BadLineMasksBareProxyPasswordWithAtSign` ✔ |
| **MUT-I**（摘掉「整段抹完再逐片段抹一遍」） | `return maskFragmentsIndividually(masked), true` → `return masked, true` | **红**在 `BadLineMasksEveryCredentialInOneRegion`（父 ＋ 1 子）✔ |

**依据二（F7 的九条形态我逐条实测，HEAD 输出全部达成）**：
`proxy=1.2.3.4:8080:bob:zorblax wickerbasket` ⇒ `proxy=1.2.3.4:8080:bob:xxxxx` ✔ ·
裸四段式 ✔ · `proxy=http://bob:zorblax wickerbasket@1.2.3.4:8080` ⇒ `proxy=http://[口令已隐藏]@1.2.3.4:8080` ✔ ·
`proxy=bob:zorblax wickerbasket@1.2.3.4:8080` ⇒ `proxy=bob:xxxxx@1.2.3.4:8080` ✔ ·
percent 编码形态 ✔ · 裸 URL ✔ · 裸 URL（口令里带 `@`）✔ · 裸 userinfo ✔ · 裸 userinfo（口令里带 `@`）✔

**依据三（F8 的「不许误抹」方向我逐条实测，全部原样保留）**：
`proxy=1.2.3.4:8080` / `proxy-file=proxies.txt` / `accounts-dsn=postgres://127.0.0.1:1/db` /
`foo=bar proxy=1.2.3.4:8080` / `proxy=1.2.3.4:8080 foo=bar` / `bob@1.2.3.4:8080` /
`1.2.3.4:8080` / `postgres://127.0.0.1:1/db` ✔

**依据四（语料差分，见 §2.3）** —— HEAD 相对基线**只**多出**一个**泄漏家族（F13），
**F1~F8 那一层没有任何一行露出更多**。

⇒ **没有回退。**

---

## 2. §2 那条 Critical 候选（F13）的裁决

### 2.1 裁决：**成立 —— 这是 Critical 回退**（凭据原文进错误文本 ＋ 比基线差）

协调方的机制推断**正确**，我在仓库外拷贝上独立复现并逐环核对：

1. `postgres://u:pw@127.0.0.1:1/db` 这个片段的值被 `internal/util` 认成「带凭据的 URL」
   （`analyzeProxy` 的 `://` 分支：`u.User` 有口令 ⇒ `hasCred = true`）⇒ **规则 B 命中** ✔；
2. `internal/util/redact.go:194` 的 `info.masked = u.String()`
   ⇒ **`url.URL.String()` 把区域里的空格 percent 编码成 `%20`** ✔
   （`postgres://u:pw@127.0.0.1:1/db bob:pw2@1.2.3.4:8080`
   的 path 是 `/db bob:pw2@…` ⇒ 空格变 `%20`）
   ⇒ **区域里原本靠空格分开的若干片段被拼成了「一个片段」** ✔；
3. `maskFragmentsIndividually`（`cliconf.go:504`）再扫这一截时**已经没有空格了** ⇒ 扫不出第二个片段 ✔
   ⇒ 第二个片段的凭据**没有任何一层会处理它** ⇒ **原样留在错误文本里** ✔。

### 2.2 独立复现（真实 `cliconf.ConfigFileArgs`，仓库外拷贝，HEAD `5a91d3b`）

```
$ ZZ_LINES='accounts-dsn=postgres://u:zzM1@127.0.0.1:1/db bob:zzM2@1.2.3.4:8080
             accounts-dsn=postgres://u:zzM1@127.0.0.1:1/db 1.2.3.4:8080:bob:zzM2
             accounts-dsn=postgres://u:zzM1@127.0.0.1:1/db http://bob:zzM2@1.2.3.4:8080
             accounts-dsn=postgres://u:zzM1@127.0.0.1:1/db accounts-dsn=postgres://u:zzM2@127.0.0.1:1/db
             accounts-dsn=postgres://u:zzM1@127.0.0.1:1/db proxy=bob:zzM2@1.2.3.4:8080
             accounts-dsn=postgres://u:zzM1@127.0.0.1:1/db control-secret=zzM2
             accounts-dsn=postgres://u:zzM1@127.0.0.1:1/db foo=bar' go test ./internal/cliconf/ -run TestZZConfigFileArgs -v -count=1
```

| # | 输入行 | **HEAD（`5a91d3b`）** | **基线（`e562fb6`）** | 裁决 |
|---|---|---|---|---|
| 0 | `…/db bob:zzM2@1.2.3.4:8080` | `…/db%20bob:`**`zzM2`**`@1.2.3.4:8080` ❌ **口令原样** | `…/db bob:xxxxx@1.2.3.4:8080` ✔ | **泄漏** |
| 1 | `…/db 1.2.3.4:8080:bob:zzM2` | `…/db%201.2.3.4:8080:bob:`**`zzM2`** ❌ | `…/db 1.2.3.4:8080:bob:xxxxx` ✔ | **泄漏** |
| 2 | `…/db http://bob:zzM2@1.2.3.4:8080` | `…/db%20http://bob:`**`zzM2`**`@1.2.3.4:8080` ❌ | `…/db http://bob:[口令已隐藏]@1.2.3.4:8080` ✔ | **泄漏** |
| 3 | 两个 DSN | `…%20accounts-dsn=postgres://[口令已隐藏]@…` ✔ | 两个都 `[口令已隐藏]` ✔ | **不漏** |
| 4 | `…/db proxy=bob:zzM2@…` | `…%20proxy=bob:xxxxx@…` ✔ | `… proxy=bob:xxxxx@…` ✔ | **不漏** |
| 5 | `…/db control-secret=zzM2` | `… control-secret=***` ✔ | 同 ✔ | **不漏** |
| 6 | `…/db foo=bar` | `…/db%20foo=bar`（空格变 `%20`） | `…/db foo=bar` | **可读性回退**（见 §2.6） |

⇒ 协调方补的形态清单**逐条复核通过**（第 3/4/5 条确实不漏；第 6 条的可读性回退也复现）。

⚠️ **占位串的小坑（复评者补充）**：占位串里**带 `#`** 时（`zzMARKERzz#####`）
`url.Parse` 会把 `#` 当 fragment 分隔符 ⇒ `url.Parse` 报「invalid port」⇒
`util` 认不出 ⇒ 走 `userinfoURLMasked` 兜底 ⇒ **空格不被 percent 编码 ⇒ 泄漏不复现**。
⇒ 用 `zzM1` / `zzM2` / `zzS0zz` 这类**不含 `#`** 的占位串才复现得出来（我第一轮就踩了这个坑，
先记一笔，免得下一个复评者误判成「误报」）。

### 2.3 语料差分（我的独立语料，**6175 行**）

**语料构造**：18 种片段（DSN 带/不带口令、userinfo 代理、URL 代理、四段式代理、裸四段式、
裸 userinfo、裸 URL、敏感键（带/不带 `=`）、普通值、代理池文件、DSN 带 query、
带路径的 URL、带 `-` 前缀的开关、两个 DSN）按 **1~3 个有序组合**穷举 ⇒ **6175 行**；
每行的口令占位符都唯一（`zzS0zz` / `zzS1zz` …，**尾巴不带任何凭据词**）
⇒ **凭据原子 14325 个**，逐个检查「它在新版/旧版的输出里还看不看得见」。

| 版本 | 相对基线 `e562fb6`「露出更多」的行数 | 露出更多的原子数 | 「露出更少」 |
|---|---|---|---|
| `d1a7e4e`（修复轮 3/5） | **0** | 0 | 0 |
| `aa2fe78`（修复轮 4/5） | **4146** | 6074 | 0 |
| `5a91d3b`（**本轮 HEAD**） | **423** | 459 | 0 |
| `e562fb6`（基线） | — | — | — |

⇒ **引入点 = `aa2fe78`（修复轮 4/5）**，与协调方一致；
本轮（5/5）把泄漏从 **4146 行降到 423 行**，**但没降到 0** ⇒
**简报 §4.1 的验收判据（「新版露出更多 = 0」）破了**。

**423 行的归类（我逐行归因）**：

| 类别 | 行数 | 说明 |
|---|---|---|
| **A：首片段是 `://` 形态（DSN / URL 代理），泄漏的是**后面**那个片段的凭据 | **423（100%）** | 就是 F13 家族 |
| 其它（敏感键值被原样回显、裸片段被漏、四段式口令漏 …） | **0** | ⇒ F1~F8 那几层**没有回退** |

样例（NEW = HEAD，OLD = 基线）：

```
IN : accounts-dsn=postgres://u:zzS0zz@127.0.0.1:1/db bob:zzS1zz@1.2.3.4:8080
NEW: accounts-dsn=postgres://[口令已隐藏]@127.0.0.1:1/db%20bob:zzS1zz@1.2.3.4:8080   ← zzS1zz 原样
OLD: accounts-dsn=postgres://[口令已隐藏]@127.0.0.1:1/db bob:xxxxx@1.2.3.4:8080

IN : accounts-dsn=postgres://u:zzS0zz@127.0.0.1:1/db accounts-dsn=postgres://127.0.0.1:1/db proxy=1.2.3.4:8080:bob:zzS1zz
NEW: …%20accounts-dsn=postgres://127.0.0.1:1/db%20proxy=1.2.3.4:8080:bob:zzS1zz     ← zzS1zz 原样
OLD: … accounts-dsn=postgres://127.0.0.1:1/db proxy=1.2.3.4:8080:bob:xxxxx
```

### 2.4 「是不是回退」的三条判据 ⇒ **是回退**

| 判据 | 结论 |
|---|---|
| 凭据**原文**进错误文本（⇒ stderr ⇒ 日志/告警/工单） | **是**（`zzM2` / `zzS1zz` 逐字出现在错误文本里） |
| 比基线 `e562fb6` **更差** | **是**（基线抹掉、HEAD 不抹） |
| 形态是否现实 | **现实**：`-accounts-dsn=postgres://user:口令@host:5432/db` 是**最标准**的 DSN 写法（authority 后面**一定**有 `/db` ⇒ 尾巴落进 path ⇒ `url.Parse` 成功 ⇒ 触发）；而「运维把 `-` 漏掉、又在一行里挤了第二个开关」正是这个错误路径存在的理由 |

⇒ **裁决：F13 是 Critical 回退**（不是协调方误判、不是形态特殊）。
⇒ 修复轮 5/5（**最后一轮**）**不通过**。

### 2.5 最小修法方向（**不写代码，只给方向 + 风险**）

**根因一句话**：`internal/util` 的 **`://` 分支**用 `url.URL.String()` **重新序列化**了整段凭据区域
⇒ ① 区域的**片段结构（空格）被摧毁** ⇒ 后续片段再也切不出来 ⇒ 它们的凭据没人管；
② 即使**不涉及任何凭据**，空格也变成 `%20` ⇒ 错误文本不可读。
（四段式分支与 userinfo 分支是**字符串拼接**，不重新序列化 ⇒ **不触发** ⇒ 这也是为什么
100% 的泄漏行首片段都是 `://` 形态。）

**方向 1（最小、只在 `internal/cliconf` 改，推荐先试）—— 凭据区域在「下一个自带凭据的片段」之前也停一次**

- 做法：`credentialRegionEnd` 的停止条件从「下一个**敏感键值**片段」扩成
  「下一个**敏感键值**片段 ∪ 下一个**自己那一截就带凭据**的片段」，判据复用**规则 B 的同一份**
  （`hasProxyCredentialsIn(片段自己那一截)`）⇒ **不引入第二套形状口径**。
- **我已在仓库外拷贝上做了原型验证**（改动只有一行判定）：
  - 语料差分：**新版露出更多 = 0 行 / 0 原子**（相对基线）⇒ **泄漏全灭** ✔
  - `go test ./... -count=1`：**FAIL 计数 = 0**（26 个包 ok）✔ ⇒ **F7 / F8 / F9 / F10 / F11 的用例一条没被打回** ✔
  - F7 的九条形态、反向的八条形态：**输出与 HEAD 逐字一致** ✔
  - ⚠️ **唯一的形状变化**：`foo=http://h -x=a:b@c` ⇒ HEAD `foo=http://[口令已隐藏]@c`，
    原型 ⇒ `foo=*** -x=a:xxxxx@c` ⇒ **多抹一点散文**（**方向安全**，属 M716 家族，不阻塞）。
- **风险 1（判据必须用「片段自己那一截」）**：我把判据换成「值 → 行尾」试过一次
  ⇒ **语料里仍剩 279 行泄漏** ⇒ **判据放宽就会漏** ⇒ 必须是「该片段自己带凭据」。
- **风险 2（F7 会不会被打回）**：区域被切早 ⇒ 「口令带空格」的后半截可能落在区域外。
  实测 F7 的四种带空格形态**都安全**（后半截本身不是凭据形态 ⇒ 不触发停止条件），
  且万一真的切早，`:315-319` 的**安全网**（判定说有凭据、抹不动 ⇒ 整段抹）会兜住
  ⇒ **不会漏**（宁可多抹）。
- **风险 3**：这个方向**不修** `%20` 的可读性问题（见 §2.6）⇒ 可读性那条要单独决策。

**方向 2（治根，但动 `internal/util` ⇒ 影响面更大）—— 别让 util 重新序列化整段**

- 让 util 的 `://` 分支**在原文上就地替换口令**（保留原文的空白与结构），而不是 `u.String()` 重新序列化。
- 好处：F13 **与** `%20` 可读性**一起**修掉；cliconf 侧不用改判定。
- 风险：`internal/util` 是**全仓唯一的代理形状 owner**、被 `internal/proxy` / `internal/imgapi` 共用
  ⇒ 改它的行为要连带回归那几处；且「就地替换」需要拿到口令在原文里的偏移（`url.Parse` 不给偏移）
  ⇒ 实现上比方向 1 麻烦。
- 若走这条，**cliconf 侧仍然建议同时做方向 1**（纵深防御）。

**方向 3（兜底，不建议单独用）—— 区域交给 util 之前先按片段切**

- 单纯「先逐片段抹、再整段抹」会**打回 F7**（`1.2.3.4:8080:bob:zorblax wickerbasket`
  逐片段抹完是 `1.2.3.4:8080:bob:xxxxx wickerbasket` ⇒ **半个口令漏出**）⇒ **不可单独采用**。

⇒ **建议**：走**方向 1**（一行判定的改动，我已验证不破 F7、语料泄漏归零），
`%20` 可读性那条另立账本条目（或顺带走方向 2）。

### 2.6 协调方补的第 8 条（`%20` 可读性回退）—— **成立，但属 Minor，且不是本轮引入**

- 复现：`accounts-dsn=postgres://u:zzM1@127.0.0.1:1/db foo=bar`
  ⇒ 基线 `…/db foo=bar`（空格保住、行结构看得出来）
  ⇒ HEAD `…/db%20foo=bar`（**空格被 percent 编码**）。
- **裁决**：
  - 成立 ✔（我实测复现）；
  - **不涉及任何凭据** ⇒ **不是泄漏**，是**诊断价值**回退 ⇒ **Minor**；
  - **不是本轮 diff 引入的** —— 与 F13 **同根因、同引入点**（`aa2fe78`）⇒ 建议**与 F13 一起修**
    （方向 1 顺带修不了它；方向 2 能一起修），
    或者**单独登记成账本条目**（与 M716 同族：过度/错误脱敏方向）。
  - ⚠️ 提醒：**别把它当成「安全」** —— `%20` 只是不可读，**不等于**内容被抹了；
    同一段代码里，`%20` 后面**可能**跟着原样的口令（这正是 F13）。

### 2.7 本节附带的两条 Minor 观察（**本轮 diff 引入/留下的**）

1. **T53.50 硬编码了 `internal/util` 的掩码标记**：`cliconf_test.go:647` 的
   `keep: "bob:xxxxx@1.2.3.4:8080"` 把 util 的 `xxxxx` 写进了 cliconf 的用例
   ⇒ util 哪天改标记 ⇒ **假红**。建议改成断言「host:port 与用户名还在」
   （例如断言 `1.2.3.4:8080` 与 `bob@`），别绑死掩码字面量。
   （断言「`xxx` 出现没出现」本身**不是**恒真 —— 整段抹掉时它就不出现 ⇒ 断言有牙；
   但它**耦合了别的包的实现细节**。）
2. **`userinfoURLMasked` 的脱敏侧现在也没有牙了**（见 §4 牙矩阵 MUT-C）：
   摘掉它 ⇒ 测试全绿、**语料里也没有新增泄漏**（423 行不变）
   ⇒ 这一层现在**靠 `:315-319` 的安全网兜底**才不出事
   ⇒ **M712 的登记内容需要再改一次**（上一轮写的是「摘掉它会漏口令后半截」，
   **本轮实测已经不漏了** —— 原因换成了安全网，不是这一层自己变强了）。

---

## 3. 测试牙矩阵（本轮新增的几层）

**「有牙」＝ 摘掉这一层后，对应用例必红**；全部在仓库外拷贝上做，锚点字面且唯一、编译得过、
逐字节还原 + sha1 一致、还原后 `go test ./internal/cliconf/` 全绿
（另在**未变异**的 HEAD 拷贝上跑过**全仓** `go test ./... -count=1` ⇒ FAIL 计数 = 0）。

| # | 层（实现位置） | 本轮状态 | 钉住它的用例 | **我的变异结果** |
|---|---|---|---|---|
| **N10** | **凭据区域切边界**（`cliconf.go:285` ＋ `:350-362`） | ✅ **有牙**（弱） | `BadLineMasksSensitiveFragmentsAfterProxy/…敏感键没有等号` | **MUT-E** → 红**这一条**（其余几条被「整段抹完再逐片段抹一遍」兜住） |
| **N11** | **区域之后不许 `break`**（`cliconf.go:254-259` ＋ `:293-295`） | ✅ **有牙** | `BadLineMasksSensitiveFragmentsAfterProxy`（父 ＋ **7 子**） | **MUT-G** → 红**8 条** ✔ |
| **N12** | **裸片段分支的安全网**（`cliconf.go:315-319`） | ✅ **有牙** | `BadLineMasksBareProxyPasswordWithAtSign/…(安全网的牙)` | **MUT-F** → 红**这一条** ✔ |
| N13 | 「整段抹完再逐片段抹一遍」（`cliconf.go:504`） | ✅ 有牙 | `BadLineMasksEveryCredentialInOneRegion` | **MUT-I** → 红**这一条** ✔ |
| N14 | 「有 `=`」那一支的**安全网**（`cliconf.go:287-290`） | ❌ **无牙**（**但也不泄漏**） | —— | **MUT-H'**（整段抹改成原样）→ **绿**；语料差分仍是 423 行 ⇒ **不产生新泄漏** ⇒ 纯纵深防御（执行者 §12.2 已自陈 ⇒ 已登记 **M718**） |
| N15 | `userinfoURLMasked` 的**脱敏侧**（`cliconf.go:562-564`） | ❌ **无牙**（**本轮起**也不泄漏） | —— | **MUT-C**（摘掉脱敏侧）→ **绿**；语料差分仍是 423 行 ⇒ **不产生新泄漏** ⇒ 靠 N12 的安全网兜底 ⇒ **M712 的前提要更新** |
| N16 | 规则 A 的凭据词判定（`cliconf.go:198-209`） | ✅ 有牙 | 规则 A 的一大批用例 | **MUT-M2** → 红 **30 条** ✔ |
| N17 | 规则 A（有 `=` 的分支）（`cliconf.go:268`） | ✅ 有牙 | 同上 | 同上（与 N16 同一处判据） |
| N18 | 规则 B 的**判定**看「值 → 行尾」（`cliconf.go:272` / `:313`） | ✅ 有牙 | `BadLineMasksProxyPasswordWithSpaces`（父 ＋ 4 子） | **MUT-A' / MUT-B'** → 红 ✔ |
| N19 | userinfo 兜底的**判定侧**（`cliconf.go:650`） | ✅ 有牙 | `…带空格的 URL 形态代理口令(口令里带 @)` 等 | **MUT-D** → 红 5 条 ✔ |
| N21 | `internal/util` 的代理凭据判定（`internal/util/redact.go:105-108`） | ✅ 有牙 | `NeverEchoesNonDSNCredentials/代理口令(四段式)` 等 | **MUT-M3** → 红 9 条 ✔ |
| N22 | 敏感键的值吃到行尾（**有 `=`**，`cliconf.go:438-441`） | ✅ 有牙 | `WithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)` | **MUT-N8** → 红**这一条** ✔ |
| N23 | 敏感键的值吃到行尾（**没有 `=`**，`cliconf.go:459-460`） | ✅ 有牙 | `WithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)` | **MUT-N9** → 红**这一条** ✔ |
| N20 | `maskFragmentsIndividually` 里的 `maskAll` 消费点（`cliconf.go:523-524`） | ❌ 无牙（单点） | —— | **MUT-N4b** → 绿（另一处消费点兜住 ⇒ 执行者已登记 **M717**） |

**汇总**：本轮新增的三层（切边界 / 不许 break / 裸片段安全网）**全部有牙**；
另外两层（`有 =` 的安全网、userinfo 脱敏侧）**无牙但不泄漏** ⇒ 属纵深防御 / 冗余层，
不构成泄漏，但**账本描述要更新**（M712 的前提本轮又变了）。
⚠️ `maskAll` 的**两个**消费点**单点摘掉都不红**（MUT-N4a：摘 `redactFragments` 那一处 → 绿；
MUT-N4b：摘 `maskFragmentsIndividually` 那一处 → 绿）⇒ **两处一起摘才红** ⇒ 与执行者自陈一致，
已登记 **M717**（维护隐患，不阻塞）。

---

## 4. 本轮 diff 里新引入的问题

**本轮 diff（`8dc77c0..5a91d3b`）只动 `internal/cliconf/cliconf.go`（+206/-35）与
`internal/cliconf/cliconf_test.go`（+265）；`internal/util` 一字未改。**

| 级别 | 发现 | 位置 | 状态 |
|---|---|---|---|
| **Critical** | **F13：带口令的 DSN（`://` 形态）在前、后面还有带凭据的片段时，后面那个片段的凭据原样进错误文本** | `internal/cliconf/cliconf.go:272`（判定）+ `:285-295`（区域/不 break）+ `:493-505`（`maskProxyRegion`）+ `internal/util/redact.go:194`（`u.String()` 重新序列化） | ❌ **未修**（**不是本轮引入** —— 引入点 `aa2fe78`；本轮把它从 4146 行降到 423 行，**没降到 0**） |
| Minor | `%20` 可读性回退（空格被 percent 编码） | 同上（`u.String()`） | ❌ 未修（**不是本轮引入**，同引入点）⇒ 建议登记账本 |
| Minor | T53.50 硬编码 util 的 `xxxxx` 掩码标记 ⇒ 跨包耦合、可能假红 | `internal/cliconf/cliconf_test.go:647` | ⚠️ 本轮新用例引入 |
| Minor | `userinfoURLMasked` 的脱敏侧本轮起无牙（靠安全网兜底）⇒ M712 的前提过期 | `internal/cliconf/cliconf.go:562-564` | ⚠️ 本轮状态变化（**不阻塞**） |

⇒ **本轮 diff 本身没有引入新的泄漏**；它**修好了 F9 / F10 / F11**，但**没有补上 F13**。

---

## 5. 范围外的观察（不阻塞本卡）

1. **Postgres 侧仍是 SKIP**（§0.1）⇒ 硬判据 ② 继续挂 **P5-3-V** 人工卡。
   **代码审查级复核（按简报 §6 的要求）**：本轮 `cmd/gateway` **一个字没改**
   （`git diff --stat e562fb6..HEAD -- cmd/gateway/` 无输出）⇒ 上一轮复评的结论**继续成立**：
   - `cmd/gateway/main_test.go:1505` / `:1756` 用 `time.Now().UnixNano()` 拼 `email` 与 `deviceID`
     ⇒ 两次运行不撞 `accounts.email` / `device_id` 的 UNIQUE ⇒ **与表里已有状态无关** ✔
   - T53.25 用 `acquireOnly(ctx, sch, accID)` **点名**领号、loader 走 `restricted()`
     ⇒ 不依赖「表里恰好只有 N 个 fresh 账号」✔
   - `internal/pool/postgres` 的 `claimAccount` 用
     `UPDATE accounts SET status='in_use' … WHERE id = $5 AND status = 'fresh'` ＋ `RowsAffected() == 1`
     ⇒ 抢占是原子的、断言「领到的就是 `accID`」比「恰好一个」更强 ✔
   ⇒ **写法确实与表状态无关**；但**本机没有 Postgres ⇒ 这两条本轮仍未被执行过**
   ⇒ **不许**把 SKIP 当成「验过了」。
2. **M713 / M714 / M715 / M716 / M717 / M718** 均在本轮范围外，本轮未动。
3. **`internal/util` 是全仓唯一的代理形状 owner** —— 本轮未改 ✔；
   ⚠️ 但 **F13 的根因就在 util 的 `://` 分支**（`u.String()` 重新序列化）
   ⇒ 若走**方向 2**，那就是改 util ⇒ 属本卡范围之外 ⇒ 需协调方拍板。

---

## 6. 结论

**仍有发现未修 —— 修复轮 5/5 不通过。**

- **F9 → ADDRESSED**：`credentialRegionEnd` 切边界 ＋ `skipUntil` 代替 `break`
  ⇒ 代理片段之后的敏感键值不再原样回显（8 条形态我实测全过）；
  **MUT-G / MUT-E** 两条变异**各自**打红对应用例 ⇒ 牙是真的。
- **F10 → ADDRESSED**：裸片段分支补上与「有 `=`」分支**对称**的整段抹安全网 ＋ T53.51 两条用例；
  **MUT-F** → 红 ⇒ 牙是真的。
- **F11 → ADDRESSED**（按协调方裁决）：**行为一个字没改**（`foo=http://h -x=a:b@c` 输出与上一轮一致），
  **4 处注释已改成与实现一致**（含 M716 的登记引用）。
- **F1 / F2 / F3 / F3' / F4 / F5 / F6 / F7 / F8 ⇒ 没有回退**：
  旧变异（MUT-M2 / MUT-M3 / MUT-N8 / MUT-N9 / MUT-D / MUT-A' / MUT-B' / MUT-I / MUT-E）
  **全部仍然打红**；
  F7 的九条形态与反向的八条形态**逐条实测**全对；语料差分里**除 F13 外零新增泄漏**。
- ❌ **但 §2 那条 Critical 候选成立**：**F13 是真的 Critical 回退**
  （凭据原文进错误文本 ＋ 比基线 `e562fb6` 差），
  **引入点是修复轮 4/5 的 `aa2fe78`，本轮（5/5）没有补上** ⇒
  简报 §4.1 的验收判据（「新版露出更多 = 0」）**破了**。
  我的独立语料：**6175 行 / 14325 个凭据原子** ⇒ HEAD 相对基线**露出更多 = 423 行 / 459 个原子**，
  **423 行 100% 是 F13 家族**（首片段是 `://` 形态、泄漏的是后面那个片段的凭据）；
  `d1a7e4e` = 0 行、`aa2fe78` = 4146 行 ⇒ 引入点与协调方一致。
- **最小修法方向（已验证）**：把「凭据区域」的停止条件扩成
  「下一个敏感键值片段 ∪ **下一个自己那一截就带凭据的片段**」；
  我在仓库外拷贝上做了原型：**语料泄漏 423 → 0**、`go test ./...` **FAIL = 0**、
  F7 / F8 的形态输出**逐字不变**；风险是 F11 的形状会**多抹一点散文**（方向安全）
  与 `%20` 可读性**不归它修**（要另立账本或改 util）。
- **硬判据 ②（Postgres）**：本机 SKIP，**不算验过** ⇒ 继续挂 **P5-3-V** 人工卡；
  代码审查确认那两条用例的写法**与表状态无关**（唯一邮箱/设备号 + 点名领号 +
  `UPDATE … WHERE id=$5 AND status='fresh'` + `RowsAffected()==1`）。

**修复轮已到 5/5（上限）⇒ 按简报 §2.4 的约定，由协调方上报人工裁决。**

---

### 附：本次复评的合规声明

- **只读**：工作区 / 索引 / HEAD / 分支状态**未改**（`git status --short` 空）；
  **未提交任何东西**；**唯一**新建/覆盖的文件是本报告
  `docs/orchestration/reports/P5-3-task5-fix5-rereview.md`。
- 探针、语料、变异、原型**一律**打在仓库外的临时拷贝（`C:\Users\admin\p53fix5rr\`）上；
  探针文件（`zz_probe_test.go`）与脚本（`gen_corpus.py` / `diff.py` / `mutate.py` / `apply_dir1.py`）
  用完即删；该临时目录**已整体删除**。
- 变异还原**逐字节**完成并用 sha1 校验（`cliconf.go` = `cedde8b7ea6cc3a371d4bf256168d9b2a0eb9ece`）；
  **全程未使用** `git checkout --` / `git restore` / `git reset`（任何形式）。
- 本机无 Postgres ⇒ PG 用例的 SKIP **未**被当作「验过了」。
- 报告与测试里**没有真实凭据**：全部用 `zzM1` / `zzM2` / `zzS0zz` / `placeholder-*` /
  `zorblax wickerbasket` 这类占位值，**尾巴不带凭据词**
  （secret / token / password / passwd / passphrase / apikey / api-key / key / credential / auth）
  ⇒ 断言不是恒真。
- ⚠️ 说明：复评期间仓库 HEAD 由 `0e186aa` 前进到 `5f87b3d`
  （协调方的**只改 `docs/orchestration/**`** 提交）⇒ **代码零差异**
  ⇒ 本报告的全部裁决对 `5a91d3b` / `0e186aa` / `5f87b3d` 三个头都成立。
