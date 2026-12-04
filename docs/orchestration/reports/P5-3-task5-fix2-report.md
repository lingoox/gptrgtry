# P5-3 Task 5 · **修复轮 2/5** 报告（F4 + 两条 Minor）

- 执行者：本轮 worker（修复轮 2/5）· 简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-5-fix2-brief.md`
- 依据：`docs/orchestration/reports/P5-3-task5-fix1-rereview.md` §F4（范围复评裁决 + 修法方向）
- 基线：`bfd8af4`（上一轮最后一个提交）· 本轮提交：`d20155c`（代码）+ 本报告文件
- 状态：**DONE**（F4 + 两条 Minor 全部修掉；F1 / F2 / F3 / F3' 的现有用例一条没变红）

---

## 0. 边界（先说清楚本轮动了什么）

| 文件 | 动作 |
|---|---|
| `internal/cliconf/cliconf.go` | 改（**唯一**的实现文件） |
| `internal/cliconf/cliconf_test.go` | 改（只加新用例，既有用例**一个字没动**） |
| `docs/orchestration/reports/P5-3-task5-fix2-report.md` | 新建（本文件） |

- ⚠️ **`internal/util` 本轮一字未动**（F4 的修法全在 `internal/cliconf` 内部 ⇒ 不需要理由）
- ⚠️ `internal/imgapi` / `internal/proxy` / `internal/pool` / `internal/pgdsn` / `cmd/gateway/**` / 卡片 / 账本 **一个字都没动**
- ⚠️ 卡片状态与账本状态行**没有改**（由协调方统一改写）

---

## 1. F4（Important · 上一轮引入的回归）的改法 + 为什么这么改

### 1.1 根因（复评者的裁决，本轮核实无误）

上一轮（`bfd8af4`）的 `redactFragments` **按空白把整行切成 token**，
而 `redactFragment` **只在 token 内部找 `=`**
⇒ `key = value` 被切成 `key` / `=` / `value` **三个** token
⇒ 没有任何 token 含 `=` ⇒ **规则 A 拿不到键名、规则 B 拿不到值**
⇒ 整行**原样**回显（节点注册密钥 / 代理口令 / 粘性网关口令进 stderr ⇒ 进日志/告警/工单）。

### 1.2 【根因·推荐】片段识别改成「键 + 可选空白 + `=` + 可选空白 + 值」

**改法**：新增 `scanFragments`（`internal/cliconf/cliconf.go:297-378`）—— 一个小扫描器，
把整行切成**片段**，每个片段是「键 + 值」：

| 步骤 | 做什么 | 为什么 |
|---|---|---|
| ① 读键 | 从当前位置读到**空白**或 **`=`** 为止 | 键名是开关名；`=` 只切**键与值之间那一个** |
| ② 找 `=` | 键后面**紧跟** `=`，或**隔着空白**再是 `=` | ⇒ `key = v` / `key =v` / `key= v` / `key=v` **四种写法行为一致** |
| ③ 读值 | `=` 之后的**下一个非空白片段**（一整段） | 值里可以带 `=`（base64 尾部 `==`）⇒ **只切一个 `=`**，其余属于**值** |
| ④ 回写 | `键 + 原样的间隔 + 脱敏后的值` | **分隔形态原样保留** ⇒ 行里的结构看得出来（诊断价值不丢） |

**为什么值是「一整段非空白」而不是「切到下一个空白为止的一小截」**：
值的边界必须是「非空白到空白」——否则 `postgres://u:pw@h/db?sslmode=disable`
会在**里面**那个 `sslmode=` 处被切成「键 = 值」（上一轮的 Minor 1，见 §2.1）。

### 1.3 【兜底一】规则 A **不依赖 `=`**

**改法**（`scanFragments:350-372`）：键名含凭据词、而**没有 `=`** 时，
值取**下一个非空白片段** ⇒ `control-secret placeholder-space-secret`
被认成「键 + 值」⇒ 规则 A 照旧生效 ⇒ 值抹成 `***`，**键名照旧回显**。

**为什么这么判**：`control-secret` 这个**键名**本身就是凭据开关名；
它后面那个不是 `=` 的片段，只可能是它的值（配置文件本来就要求「一行一个开关」）。
⇒ 认出键名 ⇒ 认出值 ⇒ 规则 A 与 `=` 无关地成立。

### 1.4 【兜底二·整行兜底】含凭据词的键，**值一直吃到行尾**

**改法**（`scanFragments:341-345` 与 `361-364`）：
键名含凭据词时，**值的范围一路吃到行尾**（不再只取一个非空白片段）。

**为什么**：
- 凭据值里**可能有空格**（`control-secret=my secret` 的 `secret` 落在另一个片段里）
  ⇒ 只抹第一个片段会**漏掉后半截**；
- 这一条同时是简报里的「整行兜底」：**凭据键名之后的一切都不许原样出去**
  （诊断价值只掉「行号 + 键名」这一层，方向与卡片一致：「宁可多抹一点散文，也不能漏凭据」）。

⚠️ **关于上一轮的 `maskTail`**（复评者 Minor 3：**不许顺手收窄**）——
本轮**不是收窄，是换成更强的机制**：
`maskTail` 原来只抹「凭据片段之后**不含 `=`** 的碎片」；
现在**凭据键的值覆盖到行尾** ⇒ 凭据键之后**含 `=` 的碎片也一并被抹**
⇒ 覆盖范围是 `maskTail` 的**严格超集** ⇒ **没有收窄**，只可能更严。

### 1.5 孤零零的一个含凭据词的片段 ⇒ 整段抹掉

**改法**（`scanFragments:365-368` + `redactFragments:237-240`）：
行尾**没有**别的片段时，那个含凭据词的片段**整段抹成 `***`**。

**为什么**：这种写法里它**自己更可能是那个值**（键不会单独成行），
而「键名照旧回显」这条规则是为「键 + 值」准备的 ⇒ 单个片段无键值可分 ⇒ **宁可多抹**。

### 1.6 规则 B 跟着新扫描器一起生效

值由新扫描器给出 ⇒ 照旧交给 `util.HasProxyCredentials` / `util.RedactProxyCredentials`
⇒ `proxy = 1.2.3.4:8080:bob:pw` ⇒ `proxy = 1.2.3.4:8080:bob:xxxxx` ✔
（判定仍然只在 `internal/util` 一处 ⇒ 没有抄第二份「代理长什么样」）。

### 1.7 URL 形态的 userinfo：改成**按片段**抹

`redactUserinfo` 现在接收的是**一个片段的文本**（值或裸片段），不再接收整行
⇒ 不再跨片段吞内容（顺带修掉 Minor 2，见 §2.2）。

### 1.8 三条规则在新扫描器上的分工（`redactFragments:229-266`）

| 情形 | 处理 | 例子 |
|---|---|---|
| 片段有 `=` 且**键名含凭据词** | 规则 A：值整段抹成 `***`（键名照旧回显） | `credential = x` ⇒ `credential = ***` |
| 片段有 `=` 且**值是带凭据的代理地址** | 规则 B：只抹口令 | `proxy = h:p:u:pw` ⇒ `proxy = h:p:u:xxxxx` |
| 片段有 `=` 且其它 | 原样（URL 形态按片段抹 userinfo） | `proxy = 1.2.3.4:8080` ⇒ 原样 |
| 片段**没有 `=`**、键名含凭据词 | 规则 A（不依赖 `=`） | `control-secret x` ⇒ `control-secret ***` |
| 片段**没有 `=`**、键名不含凭据词 | 裸片段：它自己就是值 ⇒ 规则 B + URL 兜底 | `1.2.3.4:8080:bob:pw` ⇒ `…:xxxxx` |
| 孤零零的含凭据词的片段 | 整段抹掉 | `control-secret` ⇒ `***` |

---

## 2. 两条 Minor 的改法

### 2.1 Minor 1 · 裸值被误当成「键 + 值」（`sslmode=disable` 被误抹）

- **旧行为**：`accounts-dsn = postgres://u:pw@…/db?sslmode=disable`
  ⇒ 值被从**里面**那个 `=`（`sslmode=`）切开 ⇒ 非敏感值 `disable` 被抹成 `***`
  ⇒ 输出 `…?sslmode=***`（诊断价值损失；而且「键」那一截里含不含凭据词会**偶然**决定规则 A 是否触发 ⇒ 行为不可预期）。
- **新行为**：值是**一整段非空白**（只切键与值之间那一个 `=`）
  ⇒ `sslmode=disable` **原样留住** ✔（用例 `TestConfigFileArgs_BadLineKeepsDSNQueryAndOtherFragments/DSN 的 query 不许被误抹`）。

### 2.2 Minor 2 · `redactUserinfo` 跨片段边界

- **旧行为**：在**整行**上找第一个 `://` 与其后第一个 `@`
  ⇒ `foo=http://h -x=a@b` ⇒ `-x=a` 被一起吞掉（跨片段）。
- **新行为**：`redactUserinfo` **按片段**调用（`redactFragments:249/252/261`）
  ⇒ `foo=http://h -x=a@b` **原样保留** ✔（用例 `…/userinfo 不许跨片段吞内容`）。
- ⚠️ **取舍**：跨片段的 URL（例如 userinfo 被空白劈开）现在**不再**被抹
  ⇒ 但**含 userinfo 的 URL 本身一定在一个片段里**（URL 里不能有空白）
  ⇒ **没有真实泄漏口**；代价只是「诊断价值不降」。

---

## 3. 新用例的真实输出

### 3.1 新增用例（`internal/cliconf/cliconf_test.go`）

| 用例 | 钉住什么 |
|---|---|
| `TestConfigFileArgs_BadLineWithSpacesAroundEquals` | **8 条正向**：`=` 两侧都有空格 / 等号前有空格 / 等号后有空格 / **根本没有 `=`** / 制表符 / 凭据值里带空格 / 带空格的代理口令（四段式）/ 带空格的凭据开关（credential）/ 带空格的代理口令（URL 形态）—— 断言只查「**真实值不出现**」+ 行号/「不是开关」还在 |
| `TestConfigFileArgs_BadLineWithSpacesKeepsNonSensitiveValues` | **3 条反向**：`proxy = 1.2.3.4:8080` / `proxy-file = proxies.txt` / `accounts-dsn = postgres://127.0.0.1:1/db` —— 断言「**原样保留**」 |
| `TestConfigFileArgs_BadLineKeepsDSNQueryAndOtherFragments` | **2 条 Minor 回归**：DSN 的 `sslmode=disable` 不许被误抹 / userinfo 不许跨片段吞内容 |

⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回
⇒ 多个非法行写同一个文件时，后面的根本不会被回显 ⇒ 断言会**恒真**、测不出东西
⇒ 每个子用例各自 `writeConf` 一个临时文件。
⚠️ **断言只查「真实值不出现」/「该保留的还在」** —— **不**断言「`***` 出现没出现」（那种断言恒真）。

### 3.2 真实运行输出（`go test ./internal/cliconf/ -count=1 -v -run 'TestConfigFileArgs_BadLine'`）

```
--- PASS: TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials (0.02s)
    --- PASS: TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/代理口令(四段式) (0.01s)
    --- PASS: TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/节点注册密钥 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/粘性网关口令 (0.00s)
--- PASS: TestConfigFileArgs_BadLineScansEveryFragment (0.02s)
    --- PASS: TestConfigFileArgs_BadLineScansEveryFragment/一行里挤了多个开关 (0.01s)
    --- PASS: TestConfigFileArgs_BadLineScansEveryFragment/凭据词表外的开关名(credential) (0.00s)
    --- PASS: TestConfigFileArgs_BadLineScansEveryFragment/凭据词表外的开关名(auth) (0.00s)
    --- PASS: TestConfigFileArgs_BadLineScansEveryFragment/后缀表漏掉的开关名(passphrase) (0.01s)
--- PASS: TestConfigFileArgs_BadLineKeepsNonSensitiveValues (0.01s)
    --- PASS: TestConfigFileArgs_BadLineKeepsNonSensitiveValues/代理池文件路径 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineKeepsNonSensitiveValues/没有凭据的代理地址 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineKeepsNonSensitiveValues/没有凭据的_DSN (0.00s)
--- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals (0.03s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals/等号两侧都有空格 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals/等号前有空格 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals/等号后有空格 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals/根本没有等号 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals/制表符当分隔 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals/凭据值里带空格 (0.01s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals/带空格的代理口令(四段式) (0.00s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals/带空格的凭据开关(credential) (0.00s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesAroundEquals/带空格的代理口令(URL_形态) (0.00s)
--- PASS: TestConfigFileArgs_BadLineWithSpacesKeepsNonSensitiveValues (0.01s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesKeepsNonSensitiveValues/没有凭据的代理地址 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesKeepsNonSensitiveValues/代理池文件路径 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineWithSpacesKeepsNonSensitiveValues/没有凭据的_DSN (0.00s)
--- PASS: TestConfigFileArgs_BadLineKeepsDSNQueryAndOtherFragments (0.01s)
    --- PASS: TestConfigFileArgs_BadLineKeepsDSNQueryAndOtherFragments/DSN_的_query_不许被误抹 (0.00s)
    --- PASS: TestConfigFileArgs_BadLineKeepsDSNQueryAndOtherFragments/userinfo_不许跨片段吞内容 (0.00s)
--- PASS: TestConfigFileArgs_BadLineReportsLineNumber (0.00s)
--- PASS: TestConfigFileArgs_BadLineNeverEchoesDSNPassword (0.00s)
--- PASS: TestConfigFileArgs_BadLineNeverEchoesKeywordValuePassword (0.00s)
ok  	gptrgtry/internal/cliconf	0.936s
```

### 3.3 打到真实代码上的探针输出（仓库外拷贝，真实 `internal/cliconf` 代码）

```
原文: control-secret = placeholder-space-secret
脱敏: control-secret = ***
原文: control-secret =placeholder-space-secret
脱敏: control-secret =***
原文: control-secret= placeholder-space-secret
脱敏: control-secret= ***
原文: control-secret placeholder-space-secret
脱敏: control-secret ***
原文: control-secret	=	placeholder-tab-secret
脱敏: control-secret	=	***
原文: control-secret=my placeholder-space-secret
脱敏: control-secret=***
原文: proxy = 1.2.3.4:8080:bob:placeholder-proxy-pw
脱敏: proxy = 1.2.3.4:8080:bob:xxxxx
原文: credential = placeholder-credential
脱敏: credential = ***
原文: proxy = http://bob:placeholder-proxy-pw@1.2.3.4:8080
脱敏: proxy = http://[口令已隐藏]@1.2.3.4:8080
原文: proxy = 1.2.3.4:8080
脱敏: proxy = 1.2.3.4:8080
原文: proxy-file = proxies.txt
脱敏: proxy-file = proxies.txt
原文: accounts-dsn = postgres://127.0.0.1:1/db
脱敏: accounts-dsn = postgres://127.0.0.1:1/db
原文: accounts-dsn = postgres://u:placeholder-secret-pw@127.0.0.1:1/db?sslmode=disable
脱敏: accounts-dsn = postgres://[口令已隐藏]@127.0.0.1:1/db?sslmode=disable
原文: accounts-dsn=host=127.0.0.1 port=5432 password=placeholder-secret-pw dbname=gptrgtry
脱敏: accounts-dsn=host=127.0.0.1 port=5432 password=[口令已隐藏]
原文: foo=bar control-secret=placeholder-multi-secret
脱敏: foo=bar control-secret=***
原文: credential=placeholder-credential
脱敏: credential=***
原文: auth=placeholder-auth
脱敏: auth=***
原文: proxy-passphrase=placeholder-passphrase
脱敏: proxy-passphrase=***
原文: proxy-file=proxies.txt
脱敏: proxy-file=proxies.txt
原文: proxy=1.2.3.4:8080
脱敏: proxy=1.2.3.4:8080
原文: accounts-dsn=postgres://127.0.0.1:1/db
脱敏: accounts-dsn=postgres://127.0.0.1:1/db
原文: control-secret=YWJjZA==
脱敏: control-secret=***
原文: monkey=placeholder-monkey
脱敏: monkey=***
原文: foo=http://h -x=a@b
脱敏: foo=http://h -x=a@b
原文: control-secret
脱敏: ***
原文: placeholder-secret
脱敏: ***
原文: 1.2.3.4:8080:bob:placeholder-proxy-pw
脱敏: 1.2.3.4:8080:bob:xxxxx
原文: postgres://u:placeholder-secret-pw@127.0.0.1:1/db
脱敏: ***
```

⚠️ 探针/用例**只断言真实值不出现 / 该保留的还在**，**不**断言「`***` 出现没出现」。

---

## 4. 变异证据表

四条变异**全部**在**仓库外的干净拷贝**上做：
`git archive HEAD | tar -x -C <临时目录>/repo`（⚠️ **多套了一层 `repo`** ——
`go` 在系统临时根目录下会忽略 `go.mod`，golang.org/issue/26708）；
⚠️ 本机 `git archive` 导出 **CRLF** ⇒ 被改的两个文件也**归一化成 CRLF**后放进副本
⇒ 锚点按 CRLF 写/匹配。
还原用**备份文件逐字节拷回**（**绝不用** `git checkout --` / `git restore` / **`git reset`（任何形式）**），
还原后 sha1 与 pristine **逐条相同**；临时目录**用完即删**。

| 项 | 内容 |
|---|---|
| **变异 M4（本轮新增）** | **把片段识别退回「按空白切 token + 只在 token 内找 `=`」**（= 上一版的切法） |
| 锚点原文 | 整个 `scanFragments` 函数（文档注释 + 函数体，2191 字）—— 锚点首行 `// scanFragments 把整行切成「键 + 值」的片段。` |
| 锚点命中数 | **1** |
| 改成了什么 | 旧版实现：按空白切 token；token 内有 `=` 才切键/值，否则整块当作「键」（无值） |
| 编译 | `go build ./...` → **BUILD_OK** |
| 红在哪个用例 | `TestConfigFileArgs_BadLineWithSpacesAroundEquals` 的 **7 个子用例**（等号两侧都有空格 / 等号前有空格 / 等号后有空格 / 根本没有等号 / 制表符当分隔 / 凭据值里带空格 / 带空格的凭据开关(credential)）<br>+ `TestConfigFileArgs_BadLineKeepsDSNQueryAndOtherFragments/DSN 的 query 不许被误抹`（Minor 1 的回归）<br>⇒ **8 条正向用例里红了 7 条**（要求 ≥6） |
| 失败输出行 | `cliconf_test.go:326: 错误文本里有凭据: "… 第 1 行不是开关(要以 - 开头): \"control-secret = placeholder-space-secret\""`<br>`cliconf_test.go:326: … \"control-secret =placeholder-space-secret\"` / `\"control-secret=*** placeholder-space-secret\"` / `\"control-secret placeholder-space-secret\"` / `\"control-secret\\t=\\tplaceholder-tab-secret\"` / `\"credential = placeholder-credential\"`<br>`cliconf_test.go:412: 错误 = … "accounts-dsn = postgres://u:[口令已隐藏]@127.0.0.1:1/db?sslmode=***", want 原样保留 "sslmode=disable"` |
| 没红的（为什么） | 两条代理用例（`proxy = 1.2.3.4:8080:bob:…` / `proxy = http://bob:…@…`）**仍绿** —— 退回旧切法后它们变成**裸片段**，而裸片段**也走规则 B** ⇒ 口令照样被抹（这是本轮**额外**收紧的一处，见 §8） |
| 还原后 sha1 | `internal/cliconf/cliconf.go` = `916b9ca206575774272acfc03e855499973b9a62`（**与 pristine 一致**） |
| 还原后全量测试 | `go build ./... && go vet ./... && go test ./... -count=1` **全绿**（无 FAIL 行） |

| 项 | 内容 |
|---|---|
| **变异 M1（上一轮保留）** | `isSpaceByte` 恒假 |
| 锚点原文 | `return c == ' ' \|\| c == '\t' \|\| c == '\r' \|\| c == '\n'` |
| 锚点命中数 | **1** |
| 改成了什么 | `return false` |
| 编译 | **BUILD_OK** |
| 红在哪个用例 | `TestConfigFileArgs_BadLineScansEveryFragment/一行里挤了多个开关`（**上一轮那条仍然有牙**）<br>+ 本轮新用例 `TestConfigFileArgs_BadLineKeepsDSNQueryAndOtherFragments/userinfo 不许跨片段吞内容`（切片彻底坏掉 ⇒ 整行成一个片段 ⇒ userinfo 抹过头） |
| 失败输出行 | `cliconf_test.go:211: 错误文本里有凭据: … "foo=bar control-secret=placeholder-multi-secret"`<br>`cliconf_test.go:412: 错误 = … "foo=http://[口令已隐藏]@b", want 原样保留 "foo=http://h -x=a@b"` |
| 还原后 sha1 | `916b9ca206575774272acfc03e855499973b9a62`（**一致**） |

| 项 | 内容 |
|---|---|
| **变异 M2（上一轮保留）** | 规则 A 失效：`isSensitiveKey` 的 `k := ""` |
| 锚点原文 | `k := strings.ToLower(strings.TrimSpace(key))` |
| 锚点命中数 | **1** |
| 改成了什么 | `k := ""`（⇒ 规则 A 恒假） |
| 编译 | **BUILD_OK** |
| 红在哪个用例 | **16 条**：既有 `BadLineNeverEchoesNonDSNCredentials` 的 2 个子用例 + `BadLineScansEveryFragment` 的 4 个子用例 + **本轮新用例 `BadLineWithSpacesAroundEquals` 的 6 个子用例** |
| 失败输出行 | `cliconf_test.go:144: 错误文本里有凭据: … "control-secret=placeholder-control-secret"` / `"proxy-token=placeholder-proxy-token"`<br>`cliconf_test.go:211: … "credential=placeholder-credential"` / `"auth=placeholder-auth"` / `"proxy-passphrase=placeholder-passphrase"`<br>`cliconf_test.go:326: … "control-secret = placeholder-space-secret"` / `"control-secret =placeholder-space-secret"` / `"control-secret= placeholder-space-secret"` / `"control-secret placeholder-space-secret"` / `"control-secret\t=\tplaceholder-tab-secret"` / `"control-secret=my placeholder-space-secret"` |
| 还原后 sha1 | `916b9ca206575774272acfc03e855499973b9a62`（**一致**） |

| 项 | 内容 |
|---|---|
| **变异 M3（上一轮保留）** | 规则 B 失效：`HasProxyCredentials` 恒假 |
| 锚点原文 | `return info.hasCred`（**在 `internal/util/redact.go`** —— 本轮该文件一个字没改，变异只打在仓库外的副本上） |
| 锚点命中数 | **1** |
| 改成了什么 | `return false && info.hasCred`（保留引用，否则 `info` 变成 declared and not used ⇒ 编译失败 = 假红） |
| 编译 | **BUILD_OK** |
| 红在哪个用例 | `internal/cliconf` 的 `BadLineNeverEchoesNonDSNCredentials/代理口令(四段式)` + **本轮新用例 `BadLineWithSpacesAroundEquals/带空格的代理口令(四段式)`** + `internal/util` 的 `TestHasProxyCredentials` 的 5 个「有凭据」子用例 |
| 失败输出行 | `cliconf_test.go:144: 错误文本里有凭据: … "proxy=1.2.3.4:8080:bob:placeholder-proxy-pw"`<br>`cliconf_test.go:326: 错误文本里有凭据: … "proxy = 1.2.3.4:8080:bob:placeholder-proxy-pw"` |
| 还原后 sha1 | `internal/util/redact.go` = `7d7bf20faf48318ffb75fd63bbdee88eeda71c55`（**与上一轮报告 §10.3 M3 记的值一致** ⇒ 该文件本轮确实没动） |

---

## 5. 验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
$ go build ./...
(无输出 = 成功)          exit=0
$ go vet ./...
(无输出 = 成功)          exit=0
$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.780s
ok  	gptrgtry/cmd/gateway	6.018s
ok  	gptrgtry/cmd/regtest	0.668s
ok  	gptrgtry/internal/auth	0.310s
ok  	gptrgtry/internal/browserfp	0.708s
ok  	gptrgtry/internal/cliconf	1.205s
ok  	gptrgtry/internal/control	0.767s
ok  	gptrgtry/internal/control/agent	2.759s
ok  	gptrgtry/internal/control/master	3.025s
ok  	gptrgtry/internal/fingerprint	0.680s
ok  	gptrgtry/internal/gateway	0.501s
ok  	gptrgtry/internal/httpclient	0.983s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.982s
ok  	gptrgtry/internal/mailbox	2.106s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pgdsn	0.710s
ok  	gptrgtry/internal/pkce	0.679s
ok  	gptrgtry/internal/pool	6.184s
ok  	gptrgtry/internal/pool/authrefresh	0.298s
ok  	gptrgtry/internal/pool/errmap	0.743s
ok  	gptrgtry/internal/pool/imgquota	0.322s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	0.290s
ok  	gptrgtry/internal/pool/sqlite	3.955s
ok  	gptrgtry/internal/prooftoken	0.836s
ok  	gptrgtry/internal/proxy	0.202s
ok  	gptrgtry/internal/register	0.290s
ok  	gptrgtry/internal/sentinel	0.333s
ok  	gptrgtry/internal/so	0.575s
ok  	gptrgtry/internal/token	0.196s
ok  	gptrgtry/internal/totp	0.530s
ok  	gptrgtry/internal/turnstile	1.093s
ok  	gptrgtry/internal/usage	0.252s
ok  	gptrgtry/internal/util	0.852s
exit=0
```

---

## 6. `git show :internal/cliconf/cliconf.go | gofmt -d`（**从索引看**）

```
$ git show :internal/cliconf/cliconf.go | gofmt -d
（无输出）
$ git show :internal/cliconf/cliconf_test.go | gofmt -d
（无输出）
```

⇒ **gofmt 干净**。

---

## 7. 改动边界自检

```
$ git show --name-only --oneline d20155c | tail -n +2
internal/cliconf/cliconf.go
internal/cliconf/cliconf_test.go

$ git diff --name-only bfd8af4..d20155c
docs/orchestration/deferred-minors.md          ← 协调方的提交 2a9a604
docs/orchestration/reports/P5-3-task5-fix1-rereview.md  ← 协调方的提交 2a9a604
docs/orchestration/status.json                  ← 协调方的提交 6f82001 / 2a9a604
docs/orchestration/tasks/P5-3.md                ← 协调方的提交 6f82001 / 2a9a604
internal/cliconf/cliconf.go                     ← 本轮
internal/cliconf/cliconf_test.go                ← 本轮
```

⚠️ **那四个 `docs/orchestration/**` 是协调方自己在这期间提交的两个提交
（`6f82001` / `2a9a604`），不是本轮动的** ——
本轮**自己的提交**只碰了 `internal/cliconf/cliconf.go` + `internal/cliconf/cliconf_test.go`
（外加本报告文件）。**卡片状态与账本状态行本轮一个字都没改。**

本轮的**两个**提交：

| 提交 | 内容 |
|---|---|
| `d20155c` | `internal/cliconf/cliconf.go` + `internal/cliconf/cliconf_test.go` |
| `e5a0615` | `docs/orchestration/reports/P5-3-task5-fix2-report.md`（本文件） |

⇒ 含本报告的最终边界：

```
$ git diff --name-only bfd8af4..e5a0615
docs/orchestration/deferred-minors.md                    ← 协调方的提交 2a9a604
docs/orchestration/reports/P5-3-task5-fix1-rereview.md  ← 协调方的提交 2a9a604
docs/orchestration/status.json                          ← 协调方的提交 6f82001 / 2a9a604
docs/orchestration/tasks/P5-3.md                        ← 协调方的提交 6f82001 / 2a9a604
internal/cliconf/cliconf.go                             ← 本轮 d20155c
internal/cliconf/cliconf_test.go                        ← 本轮 d20155c
docs/orchestration/reports/P5-3-task5-fix2-report.md    ← 本轮 e5a0615
```

---

## 8. 过度脱敏清单

### 会被**整段抹成 `***`**（规则 A：键名含凭据词；键名照旧回显，**值**整段没）

- 键名含 `secret` / `token` / `password` / `passwd` / `passphrase` / `apikey` / `api-key` /
  `key` / `credential` / `auth` 任一 ⇒ **值整段抹掉**（`key=***` / `key = ***`）。
- 覆盖：`control-secret` / `proxy-token` / `credential` / `auth` / `proxy-passphrase` /
  `apikey` / `*-credential` / `-auth` / …… 以及将来新造的同类开关。
- ⚠️ **同款误抹**（与 `internal/imgapi` 的 `secretLabelPattern` 同款，**认**）：
  `monkey=…`（含 `key`）⇒ 抹；`keyboard=` / `keymap=` 之类 ⇒ 抹；`valid=` ⇒ **不抹**。
- ⚠️ **凭据键之后的一切都被抹**（值吃到行尾）⇒ 例如
  `accounts-dsn=host=… port=… password=… dbname=gptrgtry`
  ⇒ 输出 `accounts-dsn=host=127.0.0.1 port=5432 password=[口令已隐藏]`
  ⇒ **`dbname=gptrgtry` 不见了**（上一轮的报告里它是可见的）⇒ **诊断价值下降，方向安全，已认**。
- ⚠️ **孤零零的含凭据词的片段整段抹掉**（`control-secret` ⇒ `***`；`placeholder-secret` ⇒ `***`）
  ⇒ 这一条是「宁可多抹」：那种写法里它更可能是那个值。

### 会被**只抹口令**（规则 B：值是带凭据的代理地址）

| 输入 | 输出 |
|---|---|
| `proxy=1.2.3.4:8080:bob:pw` | `proxy=1.2.3.4:8080:bob:xxxxx` |
| `proxy = 1.2.3.4:8080:bob:pw` | `proxy = 1.2.3.4:8080:bob:xxxxx`（**带空格的写法现在也认**） |
| `proxy=http://bob:pw@1.2.3.4:8080` | `proxy=http://[口令已隐藏]@1.2.3.4:8080`（userinfo 整段被抹 ⇒ 用户名也没了） |
| `1.2.3.4:8080:bob:pw`（**裸**代理地址，没有键名） | `1.2.3.4:8080:bob:xxxxx`（**本轮新增**：裸片段也走规则 B） |
| `postgres://u:pw@host/db?sslmode=disable` | `postgres://[口令已隐藏]@host/db?sslmode=disable`（**query 留住**） |

### **原样保留**（诊断价值）

- `proxy-file=proxies.txt` / `proxy-file = proxies.txt`（文件路径）
- `proxy=1.2.3.4:8080` / `proxy = 1.2.3.4:8080`（没有凭据的代理地址）
- `accounts-dsn=postgres://127.0.0.1:1/db` / `accounts-dsn = postgres://127.0.0.1:1/db`
- `http://1.2.3.4:8080`（没有凭据的带协议地址）
- `bob@1.2.3.4:8080`（**只有用户名** ⇒ 用户名不是秘密）
- `[::1]:8080`（IPv6 无凭据）
- `foo=http://h -x=a@b`（**跨片段** ⇒ 不再被 userinfo 抹法跨片段吞掉）
- 任何**认不出代理形状**的值（普通文字、库名、中文说明）
  ⇒ ⚠️ 这也是**已知边界**：若某个凭据长得完全不像代理地址
  （例如 `control-secret` 的值是 `1.2.3.4:8080`），**规则 B 不会**抹它
  ⇒ 但**规则 A 会**（键名含凭据词）⇒ 双保险。

---

## 9. 本轮**没有**验证到的部分

1. ⚠️ **Postgres 那一半仍然 SKIP** —— 本机没有 Postgres：
   `TestOpenStoresUsePostgresWhenDSNSet` 与 `TestTwoSchedulersShareOnePostgresAccount`
   实测是 `--- SKIP`（**不把 SKIP 当成验过了**）⇒ 硬判据 ②（连跑两遍都绿）**仍归 P5-3-V 人工卡**。
2. ⚠️ **端到端层没有新断言** —— 本轮只改了 `internal/cliconf`；`cmd/gateway/main_test.go`
   的 T53.37 那条端到端用例**原样保留且仍绿**（它证明的是「解析器的错误文本 ⇒ stderr」这条搬运链）。
   ⚠️ **非 DSN 凭据（代理口令 / 节点注册密钥 / 粘性网关口令）在带空格的写法下**，
   本轮**仍然只验到解析器层**（`internal/cliconf`）⇒ 与上一轮同样的边界（上一轮报告 §10.9 已登记）。
3. ⚠️ **规则 A 的词表没有穷举未来的开关名** —— 新造一个**不含**上表任一词的凭据开关
   （例如 `-cred`、`-pass`、`-sig`…）**仍会原样回显** ⇒ 方向是协调方裁决的「词表 + 可扩展」。
4. ⚠️ **变异是在 CRLF 归一化的副本上做的**（本机 `git archive` 导出 CRLF ⇒ 被改的两个文件也归一化成 CRLF）
   ⇒ 内容与提交一致，**只差行尾**；提交里的 sha1（LF）：`cliconf.go` = `b511cae1dd3a64788b62ff6bedc391fd4d6bd8b5`、
   `cliconf_test.go` = `1e6117618185fffbf0e2dfbb6fe29489787c17b7`。
5. ⚠️ **没有 `go test -race`**（本机没有 gcc）。
6. ⚠️ **没有 push、没有改写 git 历史、没有 `git reset` / `git add -A` / `git add .` /
   `git commit -a` / `git commit --amend`** —— 本轮只有两个提交：
   `d20155c`（代码）+ 本报告文件。

---

## 10. 本轮**新发现**的问题（登记，**没有**顺手去修）

1. 🟡 **裸 DSN 的脱敏结果「看运气」** ——
   `postgres://u:placeholder-secret-pw@127.0.0.1:1/db`（整行只有一个片段）实测输出 **`***`**（整段），
   而 `postgres://u:pw@127.0.0.1:1/db`（口令不含凭据词）输出 `postgres://[口令已隐藏]@127.0.0.1:1/db`。
   ⇒ 差别来自「口令里恰好含 `secret` 这个词」⇒ 裸片段被当成**敏感键名**（§1.5）而不是值。
   ⇒ **两个方向都安全**（都不漏口令）⇒ **不是泄漏口**，但**行为不一致**（诊断价值忽高忽低）。
   ⇒ 要不要统一（例如「裸 URL 一律只抹口令」）**留给评审**；本轮**不改**（改它要动 `internal/util` 的判定口径，超出本轮范围）。
2. 🟡 **keyword/value 形态的 DSN 里，`dbname=gptrgtry` 现在看不见了**（§8）
   —— 这是「凭据键的值吃到行尾」的直接后果 ⇒ 诊断价值下降，方向安全 ⇒ **已认，不改**。
3. 🟡 **跨片段的 URL（userinfo 被空白劈开）不再被抹**（§2.2 的取舍）
   —— URL 里不能有空白 ⇒ **没有真实形态** ⇒ 只登记，不改。
4. 🟢 **`internal/cliconf` 里「代理长什么样」的知识仍只有一份**（`internal/util`）
   —— 本轮**没有**在 cliconf 里另写一份四段式判定 ✔（`maskedProxy` 只是调 `util` 的两个导出函数）。

---

## 11. 回给协调方的结论

- **F4（Important · 上一轮引入的回归）已修掉**：片段识别改成「键 + 可选空白 + `=` + 可选空白 + 值」；
  规则 A 不再依赖 `=`；凭据键的值吃到行尾；规则 B 跟着新扫描器一起生效。
  ⇒ 简报要求的 **8 条正向 + 3 条反向**用例全部补齐并**真绿**。
- **两条 Minor 一并修掉**：Minor 1（`sslmode=disable` 不再被误抹）、Minor 2（userinfo 不再跨片段吞内容）。
- **F1 / F2 / F3 / F3' 的现有用例一条没变红**（`internal/cliconf` 与 `cmd/gateway` 全绿）。
- **变异自证**：本轮新增 1 条（M4，8 条正向里红 7 条）+ 上一轮 3 条全部保留（M1 / M2 / M3 仍各有牙）。
- **边界**：`internal/util` / `internal/imgapi` / `internal/proxy` / `internal/pool` /
  `internal/pgdsn` / `cmd/gateway/**` / 卡片 / 账本 **一字未动**。
