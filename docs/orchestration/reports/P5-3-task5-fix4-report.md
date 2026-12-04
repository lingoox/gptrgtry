# P5-3 Task 5 · 修复轮 4/5（收尾轮）执行报告

| 项 | 值 |
|---|---|
| 卡片 / 任务 | P5-3（跨节点账号池）· Task 5 · **修复轮 4/5（收尾轮）** |
| 本轮只修 | **F7**（Important · 配置行错误回显里「代理口令带空格 ⇒ 后半截漏出」）、**F8**（Minor · 「不许误抹」方向缺**裸片段**用例） |
| 基线 | `e562fb6`（上一轮最后一个提交） |
| 本轮起点 HEAD | `abb08e2`（协调方的复评通过 + 派发提交） |
| 改动文件 | `internal/cliconf/cliconf.go`、`internal/cliconf/cliconf_test.go`、本报告 |
| 未动 | `internal/util`、`internal/pgdsn`、`internal/imgapi`、`internal/proxy`、`internal/pool`、`cmd/gateway/**`、卡片状态、账本状态行 |

---

## 0. 结论摘要

- **F7 已修**：`proxy=1.2.3.4:8080:bob:zorblax wickerbasket` 这类**口令里带空格**的代理地址，
  现在**整条尾巴**（值 → 行尾）都交给 `internal/util` 脱敏 ⇒ 口令的**每一个字**都不出现在错误文本里；
  `internal/util` 吃不下带**裸空格**的 URL（`url.Parse` 报错）⇒ 加了一层**保守兜底**
  （形态上像带 userinfo 的 URL ⇒ 整段 userinfo 抹掉）。
- **F8 已修**：补了 3 条**裸片段**反向用例（`1.2.3.4:8080` / `postgres://127.0.0.1:1/db` / `bob@1.2.3.4:8080`）
  ＋ 1 条把它们**整段抹掉**的变异 ⇒ 诊断价值这一层现在有牙了。
- **没有**做成「凡是值就抹」：`proxy=1.2.3.4:8080` / `proxy-file=proxies.txt` /
  `accounts-dsn=postgres://127.0.0.1:1/db` 三条**原样保留**（有用例钉住）。
- **没有**改 `internal/util`；代理形状判定**仍然只走 util**（本轮只加了「util 认不出时的保守兜底」，
  兜底的判据写在 cliconf 里，且**不重复** util 的四段式知识）。
- 验收：`go build ./...` / `go vet ./...` / `go test ./... -count=1` **全绿**；
  14 条变异全部 **RED 在指定的用例上**、还原**逐字节一致**、还原后全量测试**绿**。
- ⚠️ **Postgres 那半仍是 SKIP**（本机没有 Postgres）⇒ 不算验过，见 §9。

---

## 1. F7 的改法 ＋ 为什么这么改

### 1.1 机制回顾（漏在哪）

`scanFragments` 取的值 = **`=` 之后的下一个非空白片段** ⇒ 代理口令里的空格把口令切成两段：

```
输入行: proxy=1.2.3.4:8080:bob:zorblax wickerbasket
片段1: key=proxy      value=1.2.3.4:8080:bob:zorblax
片段2: key=wickerbasket（裸片段）
```

规则 B 原来只对**片段 1 的值**调 `util.RedactProxyCredentials` ⇒ 只抹掉 `zorblax`；
`wickerbasket` 作为**下一个裸片段**原样出去 ⇒ **半个口令泄漏**。
代理键名 `proxy` 里没有凭据词 ⇒ 吃不到「敏感键的值吃到行尾」那一层 ⇒ 兜不住。

### 1.2 【主】规则 B 命中时：把值**延伸到行尾**再交给 `internal/util`

改法（`internal/cliconf/cliconf.go`）：

- 新增 `maskProxyRegion(line string, valStart, valEnd int) (string, int, bool)`：
  把 `line[valStart:valEnd]` 这一截交给 `maskedProxy`（= util + URL 兜底），
  返回「脱敏后的这一截 / 这一截在原文里的结束下标 / 有没有抹掉东西」。
- 规则 B 分支（`f.hasEq`）改成：`maskProxyRegion(line, f.valStart, len(line))`
  —— **值区域 = 值 → 行尾** ⇒ 口令里的空格不再把口令切成两段。
- **裸片段分支**（`!f.hasEq`）同样改成 `maskProxyRegion(line, f.start, len(line))`
  ⇒ `1.2.3.4:8080:bob:zorblax wickerbasket` 这种**一行只有一个值**的写法也修好了。

**为什么这么改（为什么不选别的）**：

1. **`internal/util` 本来就吃得下整条尾巴** —— 协调方实测：
   `util.RedactProxyCredentials("1.2.3.4:8080:bob:my pw")` = `1.2.3.4:8080:bob:xxxxx`（干净）。
   ⇒ cliconf 欠的只是「**把整条尾巴交过去**」这一件事 ⇒ **不需要改 util**，
   也**不需要在 cliconf 里另写一份四段式判定**（抄一份迟早漂）。
2. **「值 → 行尾」这个思路与已被复评认可的「敏感键的值吃到行尾」完全一致** ⇒
   不是新发明的一层，是同一层在代理分支上的应用 ⇒ 诊断价值（看得见 host:port:user）也保住了。
3. **「有没有抹掉东西」这个返回值是安全网** —— 判定说「有凭据」而这一层却抹不动时，
   调用方**宁可整段抹成 `***`**（方向安全），也不把凭据原样留着。
4. **判定侧与脱敏侧用同一份判据**（`hasProxyCredentialsIn` / `maskedProxy` 一一对应）⇒
   「判出来有凭据」就一定抹得掉 ⇒ 两者不可能不一致（详见 §1.5）。

### 1.3 【兜底】util 认不出、但形态上像带 userinfo 的 URL ⇒ 保守整段抹

`internal/util` 认不出的形态：**带裸空格的 URL**（`url.Parse` 直接报错）：

```
http://bob:zorblax wickerbasket@1.2.3.4:8080
```

这一条里**确实藏着口令**，但 util 认不出来 ⇒ 加一层**兜底**
（`userinfoURLMasked` + `splitUserinfo`）：

- **userinfo 段** = 「`://` 之后、第一个 `/` `?` `#` 之前」那一截（URL 的 userinfo 到那里就结束）；
- **取最后一个 `@`** —— 口令里可能带 `@`（没做 percent 编码）
  ⇒ 「第一个 `@` 之前的那一截」**不是**完整的口令 ⇒ 只抹它会漏掉后半截；
- **判据：userinfo 段里同时有 `:` 与 `@`** ⇒ 有 `@` 说明有「用户名@」，
  又有 `:` 说明用户名后面还跟着**口令** ⇒ 里面藏着凭据 ⇒ **整段 userinfo 抹掉**（含用户名）；
- **只有用户名没有口令 ⇒ 不算**（`bob@1.2.3.4:8080`、`http://bob@h`）
  ⇒ 用户名不是秘密（与 `internal/util` 的取舍一致：用户名保留、只抹口令）。

**为什么这是方向安全的**：这条兜底只在「util 都认不出来」时才走 ⇒ 属于「宁可多抹，也不能漏凭据」的一侧；
而且它**整段抹**（连用户名一起），不存在「只抹了一半」的可能。

### 1.4 为什么**不会**误伤无凭据的写法

| 输入 | util 认得吗 | 兜底触发吗 | 结果 |
|---|---|---|---|
| `proxy=1.2.3.4:8080` | 认得（host:port，**无口令** ⇒ `hasCred=false`） | 否（无 `://`） | **原样保留** |
| `proxy-file=proxies.txt` | 认不出（普通文本 ⇒ `hasCred=false`） | 否（无 `://`） | **原样保留** |
| `accounts-dsn=postgres://127.0.0.1:1/db` | 认得（URL，**无口令**） | 否（userinfo 段里**没有 `@`**） | **原样保留** |
| `bob@1.2.3.4:8080` | 认得（userinfo，**只有用户名** ⇒ `hasCred=false`） | 否（无 `://`） | **原样保留** |
| `postgres://127.0.0.1:1/db`（裸片段） | 同上 | 否 | **原样保留** |

⇒ 兜底**必须同时含 `://` 和「userinfo 段里同时含 `:` 与 `@`」**才触发 ⇒ 无凭据 DSN / 无凭据代理地址不受影响。

### 1.5 判定与脱敏的一致性

`hasProxyCredentialsIn(s)`：

```go
if util.HasProxyCredentials(s) { return true }      // util 那半边
_, ok := userinfoURLMasked(s); return ok             // 兜底那半边
```

`maskedProxy(s)`：

```go
if masked, ok := util.RedactProxyCredentials(s); ok { return masked }   // util 那半边
if masked, ok := userinfoURLMasked(s); ok { return masked }            // 兜底那半边
return s
```

⇒ 两边**一一对应**：util 的 `HasProxyCredentials` ↔ `RedactProxyCredentials` 是 `internal/util` 自己的契约
（同一份 `analyzeProxy`）；兜底那半边**只有一个函数** `userinfoURLMasked` 说了算
⇒ 「判出来有凭据」就一定抹得掉 ⇒ **判定与脱敏不可能不一致**。

---

## 2. F8 的改法

F8 是**方向安全**的问题（不是泄漏），修法是**补用例 + 补变异**，代码侧不需要额外逻辑：

- 新增 **T53.49** `TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials`：
  三条**裸片段**（一行里只有一个值、没有 `=`）且**没有凭据** ⇒ 必须**原样保留**：
  - `1.2.3.4:8080`
  - `postgres://127.0.0.1:1/db`
  - `bob@1.2.3.4:8080`
  （这三个形态协调方已实测：`util.HasProxyCredentials` 都是 false ⇒ 不该被抹）
- 断言的是「**该保留的还在**」，**不是**「`***` 出现没出现」（后者恒真）。
- 配变异 **NEW-4**：把裸片段的脱敏那一支换成「整段抹掉」⇒ 三条**必红**（见 §4）。

⇒ 效果：将来有人把裸片段整段抹掉（诊断价值悄悄抹平），`go test ./internal/cliconf/` **不再全绿**。

---

## 3. 新用例的**真实输出**

### 3.1 新用例的运行结果（真实输出）

```
$ go test ./internal/cliconf/ -count=1 -v -run 'TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces|TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials|TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials'

=== RUN   TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces
=== RUN   TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令
=== RUN   TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令(裸形态)
=== RUN   TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令
=== RUN   TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令(裸形态)
=== RUN   TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 user:pass@host 形态代理口令
=== RUN   TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令(口令里带 @)
--- PASS: TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces (0.04s)
    --- PASS: TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令 (0.01s)
    --- PASS: TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令(裸形态) (0.00s)
    --- PASS: TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令 (0.01s)
    --- PASS: TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令(裸形态) (0.01s)
    --- PASS: TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 user:pass@host 形态代理口令 (0.01s)
    --- PASS: TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令(口令里带 @) (0.01s)
=== RUN   TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials
=== RUN   TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials/没有凭据的代理地址
=== RUN   TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials/代理池文件路径
=== RUN   TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials/没有凭据的 DSN
--- PASS: TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials (0.01s)
    --- PASS: TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials/没有凭据的代理地址 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials/代理池文件路径 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineKeepsValuesWithoutCredentials/没有凭据的 DSN (0.00s)
=== RUN   TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials
=== RUN   TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials/裸的代理地址(没有凭据)
=== RUN   TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials/裸的 DSN(没有凭据)
=== RUN   TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials/裸的 user@host:port(只有用户名)
--- PASS: TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials (0.02s)
    --- PASS: TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials/裸的代理地址(没有凭据) (0.00s)
    --- PASS: TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials/裸的 DSN(没有凭据) (0.00s)
    --- PASS: TestConfigFileArgs_BadLineKeepsBareFragmentsWithoutCredentials/裸的 user@host:port(只有用户名) (0.01s)
PASS
ok  	gptrgtry/internal/cliconf  0.986s
```

### 3.2 错误文本的**真实样子**（仓库外拷贝上的临时探针，用完即删）

输入行 ⇒ 错误文本（临时路径省略）：

| 输入行 | 错误文本里的那一截 |
|---|---|
| `proxy=1.2.3.4:8080:bob:zorblax wickerbasket` | `proxy=1.2.3.4:8080:bob:xxxxx` |
| `1.2.3.4:8080:bob:zorblax wickerbasket` | `1.2.3.4:8080:bob:xxxxx` |
| `proxy=http://bob:zorblax wickerbasket@1.2.3.4:8080` | `proxy=http://[口令已隐藏]@1.2.3.4:8080` |
| `http://bob:zorblax wickerbasket@1.2.3.4:8080` | `http://[口令已隐藏]@1.2.3.4:8080` |
| `proxy=bob:zorblax wickerbasket@1.2.3.4:8080` | `proxy=bob:xxxxx@1.2.3.4:8080` |
| `proxy=http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080` | `proxy=http://[口令已隐藏]@1.2.3.4:8080` |
| `proxy=1.2.3.4:8080` | `proxy=1.2.3.4:8080`（原样） |
| `proxy-file=proxies.txt` | `proxy-file=proxies.txt`（原样） |
| `accounts-dsn=postgres://127.0.0.1:1/db` | `accounts-dsn=postgres://127.0.0.1:1/db`（原样） |
| `1.2.3.4:8080` | `1.2.3.4:8080`（原样） |
| `postgres://127.0.0.1:1/db` | `postgres://127.0.0.1:1/db`（原样） |
| `bob@1.2.3.4:8080` | `bob@1.2.3.4:8080`（原样） |
| `control-secret=zorblax wickerbasket` | `control-secret=***`（规则 A，未变） |
| `accounts-dsn=postgres://bob:zorblax@127.0.0.1:1/db?sslmode=disable` | `accounts-dsn=postgres://[口令已隐藏]@127.0.0.1:1/db?sslmode=disable`（DSN 规则，未变） |

错误文本的完整形态（以第一条为例）：

```
配置文件 C:\...\Temp\...\001\local.conf 第 1 行不是开关(要以 - 开头): "proxy=1.2.3.4:8080:bob:xxxxx"
```

⇒ **口令的任何一个字（`zorblax` / `wickerbasket`）都不出现**，而 host:port:user **留着**（诊断价值保住）。

### 3.3 与简报的**一处偏离**（占位值）

简报建议的正向占位值是 `my passwordword`。⚠️ **它不能用**：`passwordword` 里**含 `password`**
⇒ 它会被**规则 A（键名含凭据词 ⇒ 值整段抹）**这一层顺手抹掉 ⇒
「口令不出现」的断言变成**恒真** ⇒ 测试没有牙。

⇒ 改用 **`zorblax wickerbasket`**（含空格、不含任何凭据词：
`secret`/`token`/`password`/`passwd`/`passphrase`/`apikey`/`api-key`/`key`/`credential`/`auth` 都没有）
⇒ 断言才有效。
⇒ 另外断言「**后半截**不出现」（`wickerbasket`）—— 这才是「漏出一半」的那颗牙。

---

## 4. 变异证据表

**变异环境**（严格按简报要求，**仓库外**的干净拷贝）：

```
git archive HEAD | tar -x -C C:\Users\admin\p53fix4\repo      ← 多套了一层 repo
```

- 本机 `git archive` 导出 **CRLF** ⇒ 锚点按 **CRLF** 写/匹配（脚本里统一把 `\n` 转成 `\r\n` 再比对）；
- 锚点**字面且唯一**：每条变异都先打印「锚点命中数」，**必须 == 1** 才继续；
- 变异后跑指定的 `go test ./internal/cliconf/ -count=1 -run <pattern>`，收集 `--- FAIL:` 的用例名；
- 还原：从备份**逐字节**复制回来，打印 **sha1**（必须与变异前一致），再跑**全量** `go test ./internal/cliconf/ -count=1` 确认**绿**；
- **绝未**使用 `git checkout --` / `git restore` / `git reset`（任何形式）。

还原基准 sha1：

| 文件 | sha1（变异前 == 还原后） |
|---|---|
| `internal/cliconf/cliconf.go` | `71762fdc6aab0841181bbd02b2f70add4e6e233d` |
| `internal/util/redact.go` | `7d7bf20faf48318ffb75fd63bbdee88eeda71c55` |

### 4.1 本轮新增的 5 条

| 变异 | 锚点原文（缩进照抄） | 改成 | 命中数 | **红在哪个用例** | 失败输出行（截取） | 还原后 sha1 | 还原后全量 |
|---|---|---|---|---|---|---|---|
| **NEW-1**（摘掉「规则 B 命中时值延伸到行尾」这一层） | `masked, end, ok := maskProxyRegion(line, f.valStart, len(line))` | `masked, end, ok := maskProxyRegion(line, f.valStart, f.end)` | **1** | `TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令` | `cliconf_test.go:538: 错误文本里有口令的后半截: "...\"proxy=1.2.3.4:8080:bob:xxxxx wickerbasket\""` | `71762fd…` 一致 | **GREEN** |
| **NEW-2**（摘掉「util 认不出但形态像带 userinfo 的 URL ⇒ 整段抹」这层） | `func userinfoURLMasked(s string) (string, bool) { … }`（整个函数体） | `func userinfoURLMasked(s string) (string, bool) { return s, false }` | **1** | `TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令(口令里带 @)` | `cliconf_test.go:538: 错误文本里有口令的后半截: "...\"proxy=http://…"` | `71762fd…` 一致 | **GREEN** |
| **NEW-3**（只摘掉**判定侧**的兜底，脱敏侧还在） | `_, ok := userinfoURLMasked(s)` / `return ok` | `return false` | **1** | `TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令(口令里带 @)` | `cliconf_test.go:538: 错误文本里有口令的后半截: "...\"proxy=http://…"` | `71762fd…` 一致 | **GREEN** |
| **NEW-4**（把裸片段**整段抹掉**） | `b.WriteString(redactUserinfo(line[f.start:f.end]))` | `b.WriteString(fullyRedacted)` | **1** | `…KeepsBareFragmentsWithoutCredentials` 的**全部三条**（裸的代理地址 / 裸的 DSN / 裸的 user@host:port） | `cliconf_test.go:613: 错误 = … "***", want 原样保留 "1.2.3.4:8080"`（三条同款） | `71762fd…` 一致 | **GREEN** |
| **NEW-5**（裸片段分支里把「值延伸到行尾」摘掉） | `masked, end, ok := maskProxyRegion(line, f.start, len(line))` | `masked, end, ok := maskProxyRegion(line, f.start, f.end)` | **1** | `TestConfigFileArgs_BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令(裸形态)` | `cliconf_test.go:538: 错误文本里有口令的后半截: "...\"1.2.3.4:8080:…"` | `71762fd…` 一致 | **GREEN** |

> 注 1：**NEW-1 / NEW-5 之所以用「把范围收窄到 `f.end`」而不是「删掉这一行」** ——
> 删掉整层会让这一分支**无分支可走**，等于把规则 B 整个删了（那样红的是别的用例，不精准）；
> 收窄到 `f.end` 恰好**重现 F7 的原始症状**（只抹前半截、尾巴作为下一个片段原样出去）⇒ 红得最精准。
> 注 2：**NEW-2 只让「口令里带 `@`」那条红**，不是「带空格的 URL」那条 ——
> 因为 `internal/pgdsn` 已经能抹掉**第一个 `@` 之前**的 userinfo ⇒ 普通那条被 pgdsn 兜住了；
> **口令里带 `@`** 的那条 pgdsn 抹不干净 ⇒ **正是这一条**证明新加的 URL 兜底层是**有牙的**（不是恒真）。

### 4.2 上一轮那几条（**继续保留**作为证据）

| 变异 | 锚点原文（缩进照抄） | 改成 | 命中数 | **红在哪个用例** | 还原后 sha1 | 还原后全量 |
|---|---|---|---|---|---|---|
| **N8**（敏感键的值不吃到行尾） | `// ⚠️ **含凭据词的键，值一直吃到行尾**（见函数注释）。` + `if isSensitiveKey(f.key) {` | `if false && isSensitiveKey(f.key) {` | **1** | `TestConfigFileArgs_BadLineWithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)` | `71762fd…` 一致 | **GREEN** |
| **N9**（敏感键的值只取到空白处） | `f.val = line[valStart:]` / `f.end = len(line)` | `f.val = line[valStart:v]` / `f.end = v` | **1** | `TestConfigFileArgs_BadLineWithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)` | `71762fd…` 一致 | **GREEN** |
| **N4a**（孤零零片段不整段抹） | `case f.maskAll:` | `case false && f.maskAll:` | **1** | `TestConfigFileArgs_BadLineMasksLoneSensitiveFragment` 的**两条** | `71762fd…` 一致 | **GREEN** |
| **N4b**（孤零零片段不整段抹 · 另一处） | `f.maskAll = true` | `f.maskAll = false` | **1** | `TestConfigFileArgs_BadLineMasksLoneSensitiveFragment` 的**两条** | `71762fd…` 一致 | **GREEN** |
| **N6**（裸片段不走规则 B） | `masked, end, ok := maskProxyRegion(line, f.start, len(line))` 那一支 | 整支删除 | **1** | `TestConfigFileArgs_BadLineMasksBareProxyCredentials` 的**两条**（裸的四段式 / 裸的 user:pass@host:port） | `71762fd…` 一致 | **GREEN** |
| **M1**（空白判定） | `return c == ' ' \|\| c == '\t' \|\| c == '\r' \|\| c == '\n'` | `return false` | **1** | `TestConfigFileArgs_BadLineScansEveryFragment/一行里两个键值对` ＋ `…BadLineKeepsDSNQueryAndOtherFragments/userinfo_在别的片段后面` | `71762fd…` 一致 | **GREEN** |
| **M2**（敏感键判定） | `k := strings.ToLower(strings.TrimSpace(key))` | `k := ""` | **1** | 规则 A 的**一大批**用例（含 `…NeverEchoesNonDSNCredentials/带空格的值` 等） | `71762fd…` 一致 | **GREEN** |
| **M3**（`internal/util` 的代理形状判定） | `info := analyzeProxy(strings.TrimSpace(raw))` / `return info.hasCred` | `return false && info.hasCred` | **1** | `…NeverEchoesNonDSNCredentials/代理口令(四段式)`、`…WithSpacesAroundEquals/带空格的代理口令(四段式)`、**以及本轮新用例** `…BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令` ＋ `/带空格的 user:pass@host 形态代理口令` | `7d7bf20…` 一致 | **GREEN** |
| **M4**（规则 A 分支） | `case f.hasEq && isSensitiveKey(f.key):` | `case f.hasEq && false && isSensitiveKey(f.key):` | **1** | 规则 A 的**一大批**用例 | `71762fd…` 一致 | **GREEN** |

> 注 3：**N6 的锚点随 F7 的改动重新定位**（原文那一支在 F7 里被重构成 `maskProxyRegion` 的形式），
> 但**语义完全等价**：「摘掉裸片段分支里的规则 B」—— 仍是原来那条变异，只是贴在新代码上。
> 注 4：**N8 的锚点上一轮记录的是两格缩进**，本轮代码里是**三格缩进**（在 `if eqAt >= 0 {` 之内），
> 上一轮跑的锚点命中数 = 0 ⇒ 本轮**重新锚定**为三格缩进后命中数 = 1 ⇒ **重跑并确认 RED**（见上表）。
> 注 5：**M3 的锚点在 `internal/util/redact.go`** ⇒ 它是**仓库外拷贝**里的临时变异，
> 真实仓库的 `internal/util` **一个字节都没改**（sha1 与基线一致）。

---

## 5. 验收命令的**真实输出**

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
$ go build ./... && go vet ./...
BUILD OK
VET OK
```

（`go build ./...` 与 `go vet ./...` 都**无输出、退出码 0**。）

```
$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.769s
ok  	gptrgtry/cmd/gateway	6.199s
ok  	gptrgtry/cmd/regtest	0.597s
ok  	gptrgtry/internal/auth	0.254s
ok  	gptrgtry/internal/browserfp	0.701s
ok  	gptrgtry/internal/cliconf	1.319s
ok  	gptrgtry/internal/control	0.735s
ok  	gptrgtry/internal/control/agent	2.731s
ok  	gptrgtry/internal/control/master	…
ok  	gptrgtry/internal/fingerprint	…
ok  	gptrgtry/internal/gateway	…
ok  	gptrgtry/internal/httpclient	…
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	…
ok  	gptrgtry/internal/mailbox	…
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pgdsn	…
ok  	gptrgtry/internal/pkce	…
ok  	gptrgtry/internal/pool	…
ok  	gptrgtry/internal/pool/authrefresh	…
ok  	gptrgtry/internal/pool/errmap	…
ok  	gptrgtry/internal/pool/imgquota	…
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	…
ok  	gptrgtry/internal/pool/sqlite	…
ok  	gptrgtry/internal/prooftoken	…
ok  	gptrgtry/internal/proxy	…
ok  	gptrgtry/internal/register	…
ok  	gptrgtry/internal/sentinel	…
ok  	gptrgtry/internal/so	…
ok  	gptrgtry/internal/token	…
ok  	gptrgtry/internal/totp	…
ok  	gptrgtry/internal/turnstile	…
ok  	gptrgtry/internal/usage	…
ok  	gptrgtry/internal/util	…
```

统计：**32 个包 `ok`、0 个 `FAIL`、0 个 panic**（`go test ./... -count=1` 退出码 **0**）。

⚠️ **两条 Postgres 用例仍是 SKIP**（本机没有 Postgres）：

```
$ go test ./cmd/gateway/ -count=1 -v | grep SKIP
--- SKIP: TestOpenStoresUsePostgresWhenDSNSet (0.00s)          ← T53.23 ②
--- SKIP: TestTwoSchedulersShareOnePostgresAccount (0.00s)     ← T53.25
```

⇒ **SKIP 不等于验过** ⇒ 见 §9。

---

## 6. `gofmt`（**从索引看**）

```
$ git show :internal/cliconf/cliconf.go | gofmt -d
(无输出)
$ git show :internal/cliconf/cliconf_test.go | gofmt -d
(无输出)
```

⇒ 两个文件**从索引看**都是 `gofmt` 干净的（worktree 是 CRLF，所以必须从索引看）。

---

## 7. 改动边界自检

```
$ git diff --name-only abb08e2..aa2fe78
docs/orchestration/reports/P5-3-task5-fix4-report.md
internal/cliconf/cliconf.go
internal/cliconf/cliconf_test.go
```

⇒ **只有** 两个 cliconf 文件 ＋ 本报告。

```
$ git diff --name-only e562fb6..aa2fe78
docs/orchestration/deferred-minors.md
docs/orchestration/reports/P5-3-task5-fix3-rereview.md
docs/orchestration/reports/P5-3-task5-fix4-report.md
docs/orchestration/status.json
docs/orchestration/tasks/P5-3.md
internal/cliconf/cliconf.go
internal/cliconf/cliconf_test.go
```

⇒ `e562fb6..aa2fe78` 里**另外**含 `docs/orchestration/tasks/P5-3.md`、`docs/orchestration/status.json`、
`docs/orchestration/deferred-minors.md`、`docs/orchestration/reports/P5-3-task5-fix3-rereview.md`
—— 这四个是**协调方**在 `380bcdc` / `abb08e2` 两个提交里动的，**不是本轮动的**；
本轮提交（`aa2fe78`）的对象里**只含**上面那三个文件。

> 本报告的 §7 是在提交**之后**补上真实 sha 的，因此另有一个**只改本报告**的补提交；
> 补提交不碰代码 ⇒ 边界自检结果不变（仍是同样那三个文件）。

**卡片状态 / 账本状态行：未动**（`docs/orchestration/status.json` 与 `docs/orchestration/tasks/P5-3.md`
都不在本轮提交的改动清单里）。

---

## 8. 过度脱敏清单（哪些被抹、哪些变成 `host:port:user:xxxxx`、哪些原样保留）

| 形态 | 结果 | 说明 |
|---|---|---|
| `control-secret=zorblax wickerbasket` | `control-secret=***` | 规则 A（**未变**，「敏感键的值吃到行尾」这一层**没有收窄**） |
| `credential` / `auth` / `passphrase` 等凭据词开头的键 | 值整段 `***` | 规则 A（**未变**） |
| `proxy=1.2.3.4:8080:bob:zorblax wickerbasket` | `proxy=1.2.3.4:8080:bob:xxxxx` | 规则 B：**只抹口令**，host:port:user **留着** |
| `1.2.3.4:8080:bob:zorblax wickerbasket`（裸） | `1.2.3.4:8080:bob:xxxxx` | 同上（裸片段分支） |
| `proxy=bob:zorblax wickerbasket@1.2.3.4:8080` | `proxy=bob:xxxxx@1.2.3.4:8080` | 同上（user:pass@host 形态） |
| `proxy=http://bob:zorblax wickerbasket@1.2.3.4:8080` | `proxy=http://[口令已隐藏]@1.2.3.4:8080` | **兜底层**（util 吃不下裸空格）⇒ **整段 userinfo 抹掉**（用户名也一起抹） |
| `proxy=http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080` | `proxy=http://[口令已隐藏]@1.2.3.4:8080` | 同上（口令里带 `@` ⇒ 取**最后一个** `@`） |
| `accounts-dsn=postgres://bob:zorblax@127.0.0.1:1/db?sslmode=disable` | `accounts-dsn=postgres://[口令已隐藏]@127.0.0.1:1/db?sslmode=disable` | DSN 规则（`internal/pgdsn`，**未变**） |
| `proxy=1.2.3.4:8080` | **原样** | 无凭据 ⇒ 不抹 |
| `proxy-file=proxies.txt` | **原样** | 无凭据 ⇒ 不抹 |
| `accounts-dsn=postgres://127.0.0.1:1/db` | **原样** | 无凭据 ⇒ 不抹 |
| `1.2.3.4:8080`（裸） | **原样** | 无凭据 ⇒ 不抹（**F8 钉住**） |
| `postgres://127.0.0.1:1/db`（裸） | **原样** | 无凭据 ⇒ 不抹（**F8 钉住**） |
| `bob@1.2.3.4:8080`（裸） | **原样** | **只有用户名、没有口令** ⇒ 用户名不是秘密（与 util 取舍一致） |
| `foo=http://h -x=a@b` | **原样** | userinfo 段里**没有 `:`** ⇒ 不算有口令 ⇒ 不抹 |

**本轮新引入的过度脱敏（方向安全，但请协调方知悉）**：

1. **规则 B 命中时，值区域吃到行尾** ⇒ 同一行里**跟在后面的其它片段会被一起吞掉**。
   例：`proxy=1.2.3.4:8080:bob:pw -x=1` ⇒ 输出 `proxy=1.2.3.4:8080:bob:xxxxx`
   （`-x=1` 被吞掉）。这是「敏感键的值吃到行尾」那一层的**同一取舍**（已被复评认可），
   本轮只是把它**用到代理分支**上 ⇒ 与简报给的方向一致。
2. **判定侧现在看的是「值 → 行尾」这一整截** ⇒ `internal/util` 的四段式分析
   （`host:port:user:pass`，第二段是数字就算 port）可能把**尾巴里恰好长得像四段式的普通文本**
   认成代理 ⇒ 触发规则 B ⇒ 那一截被 `xxxxx` 覆盖。
   例：`foo=bar a=1:2:3:4` ⇒ `foo=bar a=1:2:3:xxxxx`（多抹了一个 `4`）。
   ⚠️ 方向安全（多抹、不是少抹）⇒ **本轮不修**（收尾轮，不扩范围），见 §10。

---

## 9. 本轮**没有验证到**的部分

1. ⚠️ **Postgres 那半仍是 SKIP** —— 本机没有 Postgres：
   - `TestOpenStoresUsePostgresWhenDSNSet`（**T53.23 ②**）→ SKIP
   - `TestTwoSchedulersShareOnePostgresAccount`（**T53.25**）→ SKIP
   ⇒ **SKIP ≠ 验过** ⇒ 硬判据 ② 仍归 **P5-3-V** 人工卡。
2. **真实 Postgres 上的 SQL** 一条也没跑过（**M690** 依旧背着）。
3. **真实代理服务器**没连过 —— 本轮只验证「错误文本里不出现凭据」，
   不验证「脱敏后的值还能不能被 proxy 包解析」（脱敏只作用于**错误文本**，不作用于实际配置值）。
4. **没有测**「口令里带换行 / 制表符 / 非 ASCII 空白」的形态
   （`scanFragments` 是**逐行**处理的，制表符算空白 ⇒ 与空格同形）。
5. 本轮**没有**验证 `internal/util` 对**带裸空格的 URL** 的行为是否将来会变
   （协调方已实测：现在 `url.Parse` 报错 ⇒ `hasCred=false` ⇒ 靠本轮的兜底层挡住）。
   ⚠️ 如果将来 util 认得带裸空格的 URL ⇒ 本轮的兜底层就变成**双保险**（不冲突）。

---

## 10. 本轮**新发现**的问题（**未修**，交协调方裁决）

> 按简报要求：收尾轮**不扩范围**，发现别的问题只写进报告。

| 编号 | 现象 | 影响 | 建议 |
|---|---|---|---|
| **N-1** | 判定侧现在看的是「值 → 行尾」整截 ⇒ `internal/util` 的四段式分析（第二段是数字就算 port）可能把尾巴里**恰好长得像四段式的普通文本**认成代理 ⇒ 触发规则 B ⇒ 多抹（例：`foo=bar a=1:2:3:4` ⇒ `foo=bar a=1:2:3:xxxxx`） | 方向安全（多抹不是少抹），但**诊断价值**有损失 | 与协调方确认是否接受；若不接受，可在 `maskProxyRegion` 里**先按空白切第一段**再判 util、判不出再整体判（但那样就回到 F7 的老路）⇒ 建议**先不动** |
| **N-2** | 规则 B 命中时值区域吃到行尾 ⇒ 同一行里跟在后面的**非敏感片段**被一起吞掉（例：`proxy=1.2.3.4:8080:bob:pw -x=1` ⇒ `-x=1` 没了） | 同上，方向安全 | 与「敏感键的值吃到行尾」保持一致即可 ⇒ 建议**接受** |
| **N-3** | 兜底层把**整个 userinfo（含用户名）**抹掉，而 util 那条路是**只抹口令、保留用户名** ⇒ 两条路输出的**形态不一致**（`bob:xxxxx@host` vs `http://[口令已隐藏]@host`） | 不影响安全性，只影响可读性 | 若协调方要求形态统一，需要 `internal/util` 认得带空格的 URL（**本轮明确不许改 util**）⇒ 建议**先不动** |
| **N-4** | **M713**（值单独成一行且不含任何凭据词 ⇒ 原样回显）**依旧在**；本轮的改动**没有**碰它 | 已知局限 | 维持登记，本轮**明确不修** |
| **N-5** | **M714**（键名被原样回显）**依旧在** | 已知局限 | 维持登记，本轮**明确不修** |

---

## 附：临时资产清理

- 变异沙箱 `C:\Users\admin\p53fix4\{repo,pristine,backup,scripts}` 与临时探针
  （`internal/cliconf/zz_probe_test.go`）**在收集完证据后已删除**，**没有**进仓库
  （`git status` 里只有两个 cliconf 文件 ＋ 本报告）。
- 本轮**没有**在真实仓库里留下任何探针文件或辅助脚本。
