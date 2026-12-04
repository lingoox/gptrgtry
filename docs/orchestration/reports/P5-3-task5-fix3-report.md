# P5-3 Task 5 · **修复轮 3/5** 报告

> **本轮只补「测试牙」，不改实现。**
> 依据：`docs/orchestration/reports/P5-3-task5-fix2-rereview.md` 的 **F5** / **F6** 两条发现。
> 简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-5-fix3-brief.md`
> 基线：`2cbe356`　｜　代码提交：`d1a7e4e`　｜　本报告提交：（见文末 §11）

---

## 1. 结论一句话

F5 / F6 两条**都是「这一层没有测试牙」的覆盖缺口**，不是活跃泄漏。
本轮补了 **2 条 F5 用例 + 2 组 F6 用例（4 条子用例）**，
并用 **4 条新变异（N8 / N9 / N4 / N6）** 证明每一层**现在真的有牙**（摘掉即红、且只红在对应新用例上），
上一轮的 **4 条旧变异（M1 / M2 / M3 / M4）** 全部保留并重跑一遍。
**`internal/cliconf/cliconf.go` 本轮一个字没改**（sha1 与上一轮完全一致）。

---

## 2. 本轮改了什么（只测试文件）

| 文件 | 改动 |
|---|---|
| `internal/cliconf/cliconf_test.go` | **+122 / -1**（新提交 `d1a7e4e`） |
| `internal/cliconf/cliconf.go` | **未改**（sha1 `916b9ca206575774272acfc03e855499973b9a62`，与上一轮报告 §4 记的值一致） |
| `internal/util/redact.go` | **未改**（sha1 `7d7bf20faf48318ffb75fd63bbdee88eeda71c55`，与上一轮报告 §4 记的值一致） |

### 2.1 F5 —— 「敏感键的值吃到行尾」这层（**两处**）补牙

`scanFragments` 里「值吃到行尾」有**两处**实现（有 `=` 的分支 / 没有 `=` 的分支），
上一轮**两处都没有牙**：把任一处摘掉，`go test ./internal/cliconf/` 仍然全绿。

**根因（为什么上一轮那条用例抓不住）**：上一轮那条「凭据值里带空格」的占位值尾巴是
`placeholder-space-secret` ⇒ **尾巴自带 `secret` 这个凭据词**
⇒ 即便「值不吃到行尾」，尾巴也会被**另一条规则**（孤零零的含凭据词片段 ⇒ `maskAll`）顺手抹掉
⇒ **那条断言恒真**。

**修法**：补两条**尾巴不含任何凭据词**（`secret`/`token`/`password`/`passwd`/`passphrase`/
`apikey`/`api-key`/`key`/`credential`/`auth`）的用例 ⇒ 尾巴只可能被「值吃到行尾」这一层挡住。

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

⚠️ 上一轮那条**没有删**，只是**改名 + 加注释**为「凭据值里带空格(尾巴自带凭据词)」，
并在注释里写明它**测不到哪一层**（免得后人误以为它是「值吃到行尾」的守卫）。

### 2.2 F6 —— 另外两层新机制补牙

| 层 | 新用例 | 钉住什么 |
|---|---|---|
| **N4**「孤零零的含凭据词片段整段抹（`maskAll`）」 | `TestConfigFileArgs_BadLineMasksLoneSensitiveFragment`（T53.45，2 条子用例） | 运维把**值**单独写一行时，那一行会被回显 ⇒ 整条凭据进 stderr |
| **N6**「裸片段走规则 B（`maskedProxy`）」 | `TestConfigFileArgs_BadLineMasksBareProxyCredentials`（T53.46，2 条子用例） | 一行里只有一个裸代理地址时，它自己就是值 ⇒ 口令不许原样出去 |

- 两个新测试都遵守 **「一个用例一个文件」**（`ConfigFileArgs` 遇到**第一个**非法行就返回 ⇒
  同一个文件里放多行会让后面的断言变恒真）。
- 断言一律是「**占位值不出现**」＋「**该保留的还在**」（行号、「不是开关」提示）；
  **没有**「`***` 出现没出现」这种恒真断言。

---

## 3. 四条新用例的真实输出

### 3.1 脱敏后的真实效果（仓库外干净拷贝上的探针，跑完即删）

```
原文: control-secret=my placeholder-tail-value
脱敏: control-secret=***
原文: control-secret my placeholder-tail-value
脱敏: control-secret ***
原文: control-secret=my placeholder-space-secret
脱敏: control-secret=***
原文: control-secret
脱敏: ***
原文: placeholder-credential
脱敏: ***
原文: 1.2.3.4:8080:bob:placeholder-proxy-pw
脱敏: 1.2.3.4:8080:bob:xxxxx
原文: bob:placeholder-proxy-pw@1.2.3.4:8080
脱敏: bob:xxxxx@1.2.3.4:8080
```

⇒ 两条 F5 用例的**尾巴整段被吞掉**（不是只吞到第一个空格）；
两条 F6 用例里**凭据本体一个字符都不剩**（连键名一起抹 / 只留 host:port 与用户名）。

### 3.2 `go test -v` 的真实输出

```
$ go test ./internal/cliconf/ -count=1 -v \
    -run 'TestConfigFileArgs_BadLineWithSpacesAroundEquals|TestConfigFileArgs_BadLineMasksLoneSensitiveFragment|TestConfigFileArgs_BadLineMasksBareProxyCredentials'

=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/等号两侧都有空格
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/等号前有空格
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/等号后有空格
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/根本没有等号
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/制表符当分隔
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/凭据值里带空格(尾巴自带凭据词)
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/带空格的代理口令(四段式)
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/带空格的凭据开关(credential)
=== RUN   TestConfigFileArgs_BadLineWithSpacesAroundEquals/带空格的代理口令(URL_形态)
--- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals (0.04s)
=== RUN   TestConfigFileArgs_BadLineMasksLoneSensitiveFragment
=== RUN   TestConfigFileArgs_BadLineMasksLoneSensitiveFragment/孤零零的凭据键名
=== RUN   TestConfigFileArgs_BadLineMasksLoneSensitiveFragment/孤零零的凭据值
--- PASS: TestConfigFileArgs_BadLineMasksLoneSensitiveFragment (0.01s)
=== RUN   TestConfigFileArgs_BadLineMasksBareProxyCredentials
=== RUN   TestConfigFileArgs_BadLineMasksBareProxyCredentials/裸的四段式代理地址
=== RUN   TestConfigFileArgs_BadLineMasksBareProxyCredentials/裸的_user:pass@host:port
--- PASS: TestConfigFileArgs_BadLineMasksBareProxyCredentials (0.01s)
PASS
ok  	gptrgtry/internal/cliconf	0.937s
```

---

## 4. 变异自证（**4 条新 + 4 条旧 = 8 条**）

### 4.1 纪律（与上一轮一致）

- 变异**只在仓库外的干净拷贝**上做：
  `git archive HEAD | tar -x -C <临时目录>/repo`（**多套一层 `repo`** —— `go` 在系统临时根目录下会忽略 `go.mod`，golang.org/issue/26708）。
- 本机 `git archive` 导出 **CRLF** ⇒ 锚点按 **CRLF** 写/匹配。
- 锚点**字面且唯一**（命中数必须 = 1，脚本里断言，≠1 直接跳过该条）。
- 每条变异都跑 `go build ./...` → `go vet ./...` → `go test ./internal/cliconf/ -count=1 -v`。
- 还原用**备份文件逐字节拷回**（**绝不用** `git checkout --` / `git restore` / **`git reset`（任何形式）**），
  还原后校验 **sha1**，并**再跑一遍全量** `go build ./... && go vet ./... && go test ./... -count=1`。
- 临时目录与脚本**用完即删**（本轮跑完已 `rm -rf`，仓库里不留任何探针/脚本）。

### 4.2 四条**新**变异的完整证据

| 项 | **N8** |
|---|---|
| 变异 | 摘掉「**敏感键的值吃到行尾**」（**有 `=` 的分支**） |
| 锚点原文 | `"\t\t\tif isSensitiveKey(f.key) {\r\n\t\t\t\tf.val = line[valStart:]\r\n\t\t\t\tf.end = len(line)\r\n\t\t\t}\r\n"` |
| 锚点命中数 | **1** |
| 改成了什么 | `if false && isSensitiveKey(f.key) {`（其余不变 ⇒ 编译得过，行为只在这一层变） |
| 编译 | `go build ./...` → **BUILD_OK**；`go vet ./...` → **VET_OK** |
| 红在哪个用例 | **只有 1 条**：`TestConfigFileArgs_BadLineWithSpacesAroundEquals` 的子用例 **「凭据值里带空格(尾巴不含凭据词)」** |
| 失败输出行 | `cliconf_test.go:346: 错误文本里有凭据: "… 第 1 行不是开关(要以 - 开头): \"control-secret=*** placeholder-tail-value\""` |
| 还原后 sha1 | `internal/cliconf/cliconf.go` = `916b9ca206575774272acfc03e855499973b9a62`（**与 pristine 一致**） |
| 还原后全量测试 | `go build ./... && go vet ./... && go test ./... -count=1` → **GREEN**（无 FAIL 行） |

| 项 | **N9** |
|---|---|
| 变异 | 摘掉「**敏感键的值吃到行尾**」（**没有 `=` 的分支**） |
| 锚点原文 | `"\t\t\t\tf.valStart = valStart\r\n\t\t\t\tf.val = line[valStart:]\r\n\t\t\t\tf.end = len(line)\r\n"` |
| 锚点命中数 | **1**（4 空格缩进 ⇒ 与有 `=` 分支的 3 空格版本区分得开） |
| 改成了什么 | `f.val = line[valStart:v]` + `f.end = v`（值不再吃到行尾） |
| 编译 | **BUILD_OK** / **VET_OK** |
| 红在哪个用例 | **只有 1 条**：`TestConfigFileArgs_BadLineWithSpacesAroundEquals` 的子用例 **「凭据值里带空格(没有等号,尾巴不含凭据词)」** |
| 失败输出行 | `cliconf_test.go:346: 错误文本里有凭据: "… 第 1 行不是开关(要以 - 开头): \"control-secret *** placeholder-tail-value\""` |
| 还原后 sha1 | `916b9ca206575774272acfc03e855499973b9a62`（**一致**） |
| 还原后全量测试 | **GREEN** |

| 项 | **N4** |
|---|---|
| 变异 | 摘掉「**孤零零的含凭据词片段整段抹**（`maskAll`）」 |
| 锚点原文 | `"\t\tcase f.maskAll:\r\n"` |
| 锚点命中数 | **1** |
| 改成了什么 | `case false && f.maskAll:`（`switch` 无 tag ⇒ 布尔 case，编译得过） |
| 编译 | **BUILD_OK** / **VET_OK** |
| 红在哪个用例 | **只有** `TestConfigFileArgs_BadLineMasksLoneSensitiveFragment` 的 **2 条**子用例（孤零零的凭据键名 / 孤零零的凭据值） |
| 失败输出行 | `cliconf_test.go:396: 错误文本里有凭据: "… \"control-secret\""`<br>`cliconf_test.go:396: 错误文本里有凭据: "… \"placeholder-credential\""` |
| 还原后 sha1 | `916b9ca206575774272acfc03e855499973b9a62`（**一致**） |
| 还原后全量测试 | **GREEN** |

| 项 | **N6** |
|---|---|
| 变异 | 摘掉「**裸片段走规则 B**（`maskedProxy`）」 |
| 锚点原文 | `"\t\t\tb.WriteString(redactUserinfo(maskedProxy(line[f.start:f.end])))\r\n"` |
| 锚点命中数 | **1** |
| 改成了什么 | `b.WriteString(redactUserinfo(line[f.start:f.end]))`（裸片段不再过规则 B） |
| 编译 | **BUILD_OK** / **VET_OK** |
| 红在哪个用例 | **只有** `TestConfigFileArgs_BadLineMasksBareProxyCredentials` 的 **2 条**子用例（裸的四段式代理地址 / 裸的 user:pass@host:port） |
| 失败输出行 | `cliconf_test.go:447: 错误文本里有凭据: "… \"1.2.3.4:8080:bob:placeholder-proxy-pw\""`<br>`cliconf_test.go:447: 错误文本里有凭据: "… \"bob:placeholder-proxy-pw@1.2.3.4:8080\""` |
| 还原后 sha1 | `916b9ca206575774272acfc03e855499973b9a62`（**一致**） |
| 还原后全量测试 | **GREEN** |

> **四条新变异都「只红一条、只红在新用例上」** —— 说明新用例**精确地**钉住了自己那一层，
> 没有被别的规则「顺手兜住」（这正是上一轮那条用例恒真的原因）。

### 4.3 上一轮四条**旧**变异的完整证据（本轮重跑，保留）

| 项 | **M1**（上一轮保留） |
|---|---|
| 变异 | `isSpaceByte` 恒假 |
| 锚点原文 | `return c == ' ' \|\| c == '\t' \|\| c == '\r' \|\| c == '\n'` |
| 锚点命中数 | **1** |
| 改成了什么 | `return false` |
| 编译 | **BUILD_OK** / **VET_OK** |
| 红在哪个用例 | **2 个测试函数**：`BadLineScansEveryFragment`（一行里挤了多个开关）＋ `BadLineKeepsDSNQueryAndOtherFragments`（userinfo 不许跨片段吞内容） |
| 失败输出行 | `cliconf_test.go:211: 错误文本里有凭据: "… \"foo=bar control-secret=placeholder-multi-secret\""`<br>`cliconf_test.go:533: 错误 = … "foo=http://[口令已隐藏]@b", want 原样保留 "foo=http://h -x=a@b"` |
| 还原后 sha1 | `916b9ca206575774272acfc03e855499973b9a62`（**一致**） |
| 还原后全量测试 | **GREEN** |

| 项 | **M2**（上一轮保留） |
|---|---|
| 变异 | 规则 A 失效：`isSensitiveKey` 的 `k := ""` |
| 锚点原文 | `k := strings.ToLower(strings.TrimSpace(key))` |
| 锚点命中数 | **1** |
| 改成了什么 | `k := ""`（⇒ 规则 A 恒假） |
| 编译 | **BUILD_OK** / **VET_OK** |
| 红在哪个用例 | **4 个测试函数 / 16 条失败输出行**：`BadLineNeverEchoesNonDSNCredentials`、`BadLineScansEveryFragment`、`BadLineWithSpacesAroundEquals`、`BadLineMasksLoneSensitiveFragment`（**本轮新增的那组也被规则 A 罩住** ⇒ 互相印证） |
| 失败输出行（节选） | `cliconf_test.go:144: … \"control-secret=placeholder-control-secret\"` / `\"proxy-token=placeholder-proxy-token\"`<br>`cliconf_test.go:211: … \"credential=placeholder-credential\"` / `\"auth=placeholder-auth\"` / `\"proxy-passphrase=placeholder-passphrase\"`<br>`cliconf_test.go:346: … \"control-secret = placeholder-space-secret\"` / `\"control-secret=*** placeholder-space-secret\"` / `\"control-secret my placeholder-tail-value\"` / `\"control-secret=my placeholder-tail-value\"` / `\"credential = placeholder-credential\"`<br>`cliconf_test.go:396: … \"control-secret\"` / `\"placeholder-credential\"` |
| 还原后 sha1 | `916b9ca206575774272acfc03e855499973b9a62`（**一致**） |
| 还原后全量测试 | **GREEN** |

| 项 | **M3**（上一轮保留） |
|---|---|
| 变异 | 规则 B 失效：`HasProxyCredentials` 恒假（**打在 `internal/util/redact.go`** —— 该文件本轮一个字没改，sha1 与上一轮报告 §4 记的一致） |
| 锚点原文 | `return info.hasCred` |
| 锚点命中数 | **1** |
| 改成了什么 | `return false && info.hasCred`（保留引用，否则 `info` 变成 declared and not used ⇒ 编译失败 = 假红） |
| 编译 | **BUILD_OK** / **VET_OK** |
| 红在哪个用例 | **3 个测试函数**：`BadLineNeverEchoesNonDSNCredentials`（代理口令四段式）、`BadLineWithSpacesAroundEquals`（带空格的代理口令四段式）、**`BadLineMasksBareProxyCredentials`（本轮新增的那组 ⇒ 裸代理地址确实靠规则 B 兜底）** |
| 失败输出行 | `cliconf_test.go:144: … \"proxy=1.2.3.4:8080:bob:placeholder-proxy-pw\"`<br>`cliconf_test.go:346: … \"proxy = 1.2.3.4:8080:bob:placeholder-proxy-pw\"`<br>`cliconf_test.go:447: … \"1.2.3.4:8080:bob:placeholder-proxy-pw\"` / `\"bob:placeholder-proxy-pw@1.2.3.4:8080\"` |
| 还原后 sha1 | `internal/util/redact.go` = `7d7bf20faf48318ffb75fd63bbdee88eeda71c55`（**一致**） |
| 还原后全量测试 | **GREEN** |

| 项 | **M4**（上一轮保留） |
|---|---|
| 变异 | 把片段识别**退回「按空白切 token + 只在 token 内找 `=`」**（= 上一版的切法） |
| 锚点原文 | 整个 `scanFragments` 函数（函数首行 `func scanFragments(line string) []fragment {`，旧函数体 **1707 字节**） |
| 锚点命中数 | **1** |
| 改成了什么 | 旧版实现：按空白切 token；token 内有 `=` 才切键/值，否则整块当作「键」（无值） |
| 编译 | **BUILD_OK** / **VET_OK** |
| 红在哪个用例 | **3 个测试函数**：`BadLineWithSpacesAroundEquals`（9 条子用例）、`BadLineMasksLoneSensitiveFragment`（2 条，**本轮新增**）、`BadLineKeepsDSNQueryAndOtherFragments`（Minor 1 回归） |
| 失败输出行（节选） | `cliconf_test.go:346: … \"control-secret = placeholder-space-secret\"` / `\"control-secret=*** placeholder-space-secret\"` / `\"control-secret placeholder-space-secret\"` / `\"control-secret=*** placeholder-tail-value\"` / `\"control-secret my placeholder-tail-value\"` / `\"credential = placeholder-credential\"`<br>`cliconf_test.go:396: … \"control-secret\"` / `\"placeholder-credential\"`<br>`cliconf_test.go:533: 错误 = … \"accounts-dsn = postgres://u:[口令已隐藏]@127.0.0.1:1/db?sslmode=***\", want 原样保留 \"sslmode=disable\"` |
| 还原后 sha1 | `916b9ca206575774272acfc03e855499973b9a62`（**一致**） |
| 还原后全量测试 | **GREEN** |

> ⚠️ **M4 的诚实说明**：上一轮那条 M4 的**变异脚本**按纪律已删除（临时脚本用完即删），
> 本轮是**照上一轮报告 §4 的描述重新实现**同一类变异（按空白切 token）⇒
> **失败清单与上一轮不完全一致**（上一轮记的是「7 条正向用例里红了 7 条」），
> 但**结论一致**：退回旧切法 ⇒ 大面积红；本轮还多证了一条 ——
> 旧切法下**两条新的 F5 用例也会红**（`control-secret=*** placeholder-tail-value` / `control-secret my placeholder-tail-value`），
> 说明新用例对「扫描器退步」同样有牙。

### 4.4 八条变异汇总

| 变异 | 摘掉的层 | 命中数 | 编译 | 红了几个测试函数 | 还原后 sha1 一致 | 还原后全量绿 |
|---|---|---|---|---|---|---|
| **N8** | 值吃到行尾（有 `=`） | 1 | OK | **1**（只红新用例 1 条） | ✔ | ✔ |
| **N9** | 值吃到行尾（无 `=`） | 1 | OK | **1**（只红新用例 1 条） | ✔ | ✔ |
| **N4** | 孤零零片段整段抹 | 1 | OK | **1**（新用例 2 条） | ✔ | ✔ |
| **N6** | 裸片段走规则 B | 1 | OK | **1**（新用例 2 条） | ✔ | ✔ |
| M1 | `isSpaceByte` | 1 | OK | 2 | ✔ | ✔ |
| M2 | 规则 A | 1 | OK | 4（16 条失败行） | ✔ | ✔ |
| M3 | 规则 B | 1 | OK | 3 | ✔ | ✔ |
| M4 | 片段扫描器退回旧切法 | 1 | OK | 3 | ✔ | ✔ |

---

## 5. 验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
$ go build ./...
(无输出 = 成功)                       exit=0
$ go vet ./...
(无输出 = 成功)                       exit=0
$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.764s
ok  	gptrgtry/cmd/gateway	5.980s
ok  	gptrgtry/cmd/regtest	0.594s
ok  	gptrgtry/internal/auth	0.280s
ok  	gptrgtry/internal/browserfp	0.677s
ok  	gptrgtry/internal/cliconf	1.193s
ok  	gptrgtry/internal/control	0.760s
ok  	gptrgtry/internal/control/agent	2.649s
ok  	gptrgtry/internal/control/master	2.959s
ok  	gptrgtry/internal/fingerprint	0.675s
ok  	gptrgtry/internal/gateway	0.411s
ok  	gptrgtry/internal/httpclient	0.950s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.767s
ok  	gptrgtry/internal/mailbox	2.217s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pgdsn	0.705s
ok  	gptrgtry/internal/pkce	0.673s
ok  	gptrgtry/internal/pool	6.064s
ok  	gptrgtry/internal/pool/authrefresh	0.291s
ok  	gptrgtry/internal/pool/errmap	0.793s
ok  	gptrgtry/internal/pool/imgquota	0.313s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	0.282s
ok  	gptrgtry/internal/pool/sqlite	3.886s
ok  	gptrgtry/internal/prooftoken	0.796s
ok  	gptrgtry/internal/proxy	0.192s
ok  	gptrgtry/internal/register	0.255s
ok  	gptrgtry/internal/sentinel	0.306s
ok  	gptrgtry/internal/so	0.561s
ok  	gptrgtry/internal/token	0.174s
ok  	gptrgtry/internal/totp	0.500s
ok  	gptrgtry/internal/turnstile	1.046s
ok  	gptrgtry/internal/usage	0.214s
ok  	gptrgtry/internal/util	0.844s
```

`gofmt -l internal/cliconf/` → **无输出**（干净）。

---

## 6. `gofmt`（**从索引看**）

```
$ git show :internal/cliconf/cliconf_test.go | gofmt -d
(无输出 = 干净)
```

---

## 7. 改动边界自检

```
$ git diff --name-only 2cbe356..d1a7e4e
docs/orchestration/deferred-minors.md          ← 协调方的
docs/orchestration/reports/P5-3-task5-fix2-rereview.md  ← 协调方的
docs/orchestration/status.json                 ← 协调方的
docs/orchestration/tasks/P5-3.md               ← 协调方的
internal/cliconf/cliconf_test.go               ← ★ 本轮的代码改动（只有这一个）
```

**说明**：前 4 个文件是**协调方自己**在这两轮之间提交的
（`79f9b46` 派发复评、`fe81708` 派发本轮简报），**不是本轮执行者改的**；
本轮执行者**只动了** `internal/cliconf/cliconf_test.go`（+ 本报告文件）。
`internal/cliconf/cliconf.go` / `internal/util` / `internal/imgapi` / `internal/proxy` /
`internal/pool` / `internal/pgdsn` / `cmd/gateway/**` —— **一个字节都没动**
（sha1 见 §2）。**卡片状态 / 账本状态行也没动**（由协调方统一改写）。

---

## 8. 「测试牙矩阵」更新版

| # | 被摘掉的那一层 | 位置 | 上一轮 | **本轮** | 钉住它的新用例 |
|---|---|---|---|---|---|
| N1 | 规则 A（全部） | `cliconf.go:197` | 红（16 条） ✔ | 红 ✔ | （旧用例，仍有牙） |
| N2 | 规则 A（**没有 `=`** 的那一支） | `cliconf.go:351` | 红（2 条） ✔ | 红 ✔ | （旧用例） |
| N3 | 规则 B（`HasProxyCredentials` 恒假） | `internal/util/redact.go` | 红（4 条） ✔ | 红 ✔ | （旧用例 + 本轮 `BadLineMasksBareProxyCredentials`） |
| N7 | 规则 A（**有 `=`** 的那一支） | `cliconf.go:241` | 红（15 条） ✔ | 红 ✔ | （旧用例） |
| **N8** | **敏感键的值吃到行尾（有 `=` 的分支）** | `cliconf.go:342` | 🟢 绿（没有牙） | **🔴 红（1 条）✔ 有牙** | **`BadLineWithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)`** |
| **N9** | **敏感键的值吃到行尾（没有 `=` 的分支）** | `cliconf.go:363-364` | 🟢 绿（没有牙） | **🔴 红（1 条）✔ 有牙** | **`BadLineWithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)`** |
| **N4** | **孤零零的含凭据词片段整段抹（`maskAll`）** | `cliconf.go:237-240` / `:367` | 🟢 绿（没有牙） | **🔴 红（2 条）✔ 有牙** | **`BadLineMasksLoneSensitiveFragment`（孤零零的凭据键名 / 孤零零的凭据值）** |
| **N6** | **裸片段走规则 B（`maskedProxy`）** | `cliconf.go:258-261` / `:384-390` | 🟢 绿（没有牙） | **🔴 红（2 条）✔ 有牙** | **`BadLineMasksBareProxyCredentials`（裸的四段式代理地址 / 裸的 user:pass@host:port）** |

⇒ **N4 / N6 / N8 / N9 四层现在都有牙了**，且每条变异**只红在对应的新用例上**（互不串台）。

---

## 9. 本轮**没有**验证到的部分

1. **Postgres 侧那两条仍是 SKIP** —— 本机没有 Postgres（`internal/pool/postgres` 的 `ok` 只代表
   非 PG 的用例跑过了）。⇒ **不许**把 SKIP 当成「验过了」；
   **硬判据 ② 仍归 P5-3-V 人工卡**。
2. **没有做真实的端到端回显验证** —— 本轮只验证「配置解析器返回的错误文本里没有凭据」，
   没有起真网关、真代理、真注册流程去观察 stderr/日志。
3. **没有覆盖「凭据出现在 `=` 之前」的形态** —— 例如 `my-secret-value=1`（键名本身带凭据词、
   但右边是数字）。当前实现会把**值**整段抹掉、键名照旧回显 ⇒ 键名里的凭据词仍会出现在错误文本里。
   这是**上一轮就存在、本轮没碰**的行为（复评也没提），本轮**没有为它写用例，也没有改实现**。
4. **没有 fuzz / 竞态验证** —— 本轮只加测试与变异，没做新的 fuzz 跑。
5. **`internal/cliconf/cliconf.go` 未做任何改动** ⇒ 本轮**没有**引入新的实现风险，
   但也**没有**为「实现有 bug」这件事提供任何新的证据（简报要求的「若发现实现有 bug 写进报告」
   —— 本轮**没有发现实现 bug**，只发现了 §10 那条「覆盖面」的新观察）。

---

## 10. 本轮**新发现**的问题（**只记录，没动代码**）

### 10.1 裸的 `user:pass@host:port`（**没有 scheme**）只靠**规则 B** 兜底

- 现象：`redactUserinfo`（`cliconf.go:409-420`）要求片段里**含 `://`** 才认 userinfo：
  `i := strings.Index(fragmentText, "://"); if i < 0 { return fragmentText }`。
  ⇒ **裸的** `bob:placeholder-proxy-pw@1.2.3.4:8080`（没有 `http://`）**过不了 userinfo 这层**，
  它今天**完全靠规则 B**（`util.HasProxyCredentials` + `maskedProxy`）把口令抹掉。
  （仓库外探针，跑完即删）：

  ```
  原文: bob:placeholder-proxy-pw@1.2.3.4:8080
  脱敏: bob:xxxxx@1.2.3.4:8080        ← 规则 B 抹的（口令 → xxxxx）
  原文: http://bob:placeholder-proxy-pw@1.2.3.4:8080
  脱敏: http://[口令已隐藏]@1.2.3.4:8080  ← userinfo 这层抹的（带 scheme 才认）
  ```
- 证据：本轮变异 **N6**（摘掉裸片段的规则 B）下，这条用例立刻红：
  `… \"bob:placeholder-proxy-pw@1.2.3.4:8080\"` ⇒ **口令原文出去了**。
- 现状**不是 bug**（pristine 下确实是 `bob:xxxxx@1.2.3.4:8080`），
  但**这两层是「同一个事实的两个实现」** —— 哪天规则 B 的识别范围一变（它归 `internal/util` 管），
  裸 userinfo 就会**原样出去**，而 `cliconf` 这边不会拦。
- ⇒ 建议（**交协调方裁决，本轮不动**）：要么把 `redactUserinfo` 的识别放宽到「`@` 前有 `:`」
  （代价：可能误伤 `a@b` 这类邮件地址形态），要么在 `internal/util` 侧把「裸 user:pass@host:port」
  明确纳入规则 B 的口径并加注释说明**依赖关系**。**这是设计取舍，不是本轮该顺手改的。**

### 10.2 「键名本身带凭据词」的形态没被当作凭据抹掉（**上一轮就有，本轮没碰**）

- `my-secret-value=1` ⇒ 键名 `my-secret-value` 含 `secret` ⇒ 规则 A 把**值**（`1`）抹掉，
  但**键名照旧回显**（探针实测：`my-secret-value=1` ⇒ `my-secret-value=***`）⇒ 错误文本里仍有 `my-secret-value`。
- 这与「键名就是凭据本身」的现实形态（运维把 secret 写在了 `=` 左边）相关。
  复评没提这条 ⇒ **本轮不动**，仅记录。

---

## 11. 提交

| 提交 | 内容 |
|---|---|
| `d1a7e4e` | `test(p5-3): Task 5 修复轮 3/5 —— 给四层防泄漏机制补上测试牙（F5 / F6）` —— **只改** `internal/cliconf/cliconf_test.go`（+122 / -1） |
| （本报告） | `docs(orchestration): P5-3 Task 5 修复轮 3/5 报告（F5 / F6 补牙）` —— **只加** 本报告文件 |

提交方式：`git add <显式路径>` + `git commit --only -F - -- <显式路径>`；
**未**使用 `git add -A` / `git add .` / `git commit -a` / `git commit --amend` / **`git reset`（任何形式）**。
