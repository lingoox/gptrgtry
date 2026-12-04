# P5-3 Task 5 · 修复轮 5/5（最后一轮）报告

| 项 | 值 |
|---|---|
| 卡片 | P5-3 跨节点账号池 · Task 5 |
| 轮次 | 修复轮 **5/5**（最后一轮） |
| 简报 | `.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-5-fix5-brief.md` |
| 简报说的基线 | `d137d16`（上一轮最后一个提交） |
| **实际起点（HEAD）** | **`8dc77c0`**（协调方在本轮开工前落的「派发修复轮 5/5」提交，只动 `docs/orchestration/**`） |
| 本轮提交 | **`5a91d3b`**（`fix(cliconf): 代理片段之后的敏感键值不再原样回显(F9/F10/F11,修复轮 5/5)`）＋ 本报告的补交提交 |
| 改动文件 | `internal/cliconf/cliconf.go`、`internal/cliconf/cliconf_test.go`、本报告 |
| 状态 | **DONE_WITH_CONCERNS**（三条缺陷都修好了；顾虑见 §6.3 与 §12） |

> ⚠️ **F12 的确认**：协调方已把 N-1（尾巴里像四段式的普通文本被误认成代理）与
> N-2（规则 B 命中时同行后面的片段被吞）登记为 **M715 / M716**，`M712` 的前提也已更新
> ⇒ **本轮不需要我做这两条**，我只在这里确认已知悉，**没有**去动账本。

---

## 1. F9（Critical · 回退）· 代理片段**之后**的敏感键值被原样回显

### 1.1 改法

F9 的根因是**规则 B 把「值 → 行尾」整截交给脱敏器，然后 `break fragments`**：

- 交给 util 的是**整条尾巴** ⇒ util 的 `user:pass@host:port` 形态只把口令换成 `xxxxx`，
  **尾巴后半截（后面那些片段的原文）原样留在 `masked` 里**；
- `break fragments` ⇒ 后面的片段**再也没机会走规则 A**（规则 A = 键名含凭据词 ⇒ 值整段抹）。

本轮按协调方 §2 的三条方向实现：

**① 凭据区域切边界**（新增 `credentialRegionEnd`）：

```go
// credentialRegionEnd 算「凭据区域」的终点（**不含**）。
func credentialRegionEnd(frags []fragment, idx int, line string) int {
	end := len(line)
	for j := idx + 1; j < len(frags); j++ {
		if isSensitiveKey(frags[j].key) {
			end = frags[j].start
			break
		}
	}
	for end > 0 && isSpaceByte(line[end-1]) {
		end--
	}
	return end
}
```

- 「敏感键值片段」的判据 = **规则 A 的同一份判据**（`isSensitiveKey`，键名含凭据词）
  ⇒ 不会有第二套口径 ⇒ 将来加词表时两处自动同步。
- 尾巴里**没有**这样的片段时 ⇒ 区域 = **整条尾巴** ⇒ **F7 仍然达成**（代理口令里的空格被吃到）。
- 尾巴里**有**这样的片段时 ⇒ 区域停在它**之前** ⇒ 那个片段**不在**区域里 ⇒ 它仍要过规则 A。

**② 不许 `break fragments`**（`redactFragments` 用 `skipUntil` 代替）：

```go
		skipUntil := 0
		for i, f := range frags {
			if f.start < skipUntil {
				// 被凭据区域覆盖掉的片段 ⇒ 跳过。
				// ⚠️ **但不许把整个扫描停掉** —— 区域**之后**的片段还要继续走规则 A / 规则 B。
				continue
			}
```

区域**之内**的片段**跳过**（它们的原文已经由区域那一截的脱敏结果带上了），
区域**之后**的片段**继续**走规则 A / 规则 B。

**③ 判定与脱敏的「截」故意不同**（这是 F9 与 F7 能同时成立的��键）：

- **判定**看「自己的值」∪「值 → 行尾」
  （`hasProxyCredentialsIn(line[f.valStart:f.end]) || hasProxyCredentialsIn(line[f.valStart:])`）
  ⇒ 判定要**看得够远**（口令里可能有空格 ⇒ 形状要跨过空格才认得出）。
- **脱敏**只作用在「凭据区域」上 ⇒ 脱敏要**切得够短**（区域之后的敏感键值仍要过规则 A）。

**④ 整段抹完再逐片段抹一遍**（`maskFragmentsIndividually`）：

整段（区域）的形状判定在「区域里有好几个凭据」时可能挑**后面**那个
（util 的 userinfo 形态取的是**最后一个** `@`）⇒ 前面的凭据就留在区域里没被抹
⇒ 逐片段再抹一遍兜住 ⇒ **覆盖面与旧版（逐片段抹）一致** ⇒ 不会比旧版露出更多。

### 1.2 为什么这么改（为什么不会再漏后面的凭据）

| 环节 | 作用 |
|---|---|
| 区域切在「下一个敏感键值片段之前」 | 后面的 `control-secret=…` **不在**区域里 ⇒ 它不会被 util 的「保留尾巴」语义带出去 |
| 不 `break`，只 `skipUntil` | 后面的片段**仍会**走规则 A ⇒ 值整段抹成 `***` |
| 判定看「值 → 行尾」 | 口令带空格的形态（F7）不会因为切边界而漏掉后半截 |
| 整段抹完再逐片段抹一遍 | 区域里有好几个凭据时，每一个都被抹到 |
| 两个分支都有安全网 | 「判定说有凭据、却抹不动」⇒ 整段抹掉 ⇒ 最后一道保险 |

⚠️ **没有用「凡是值就抹」糊弄**：`proxy=1.2.3.4:8080` / `proxy-file=proxies.txt` /
`accounts-dsn=postgres://127.0.0.1:1/db` 全部**原样保留**（见 §4 的反向用例与 §10）。
⚠️ **代理形状的判定仍然只走 `internal/util`**（`util.HasProxyCredentials` /
`util.RedactProxyCredentials`）⇒ cliconf 里**没有**第二份四段式判定
（新增的 `credentialRegionEnd` 只判「键名含不含凭据词」，与代理形状无关）。

---

## 2. F10（Important）· 裸片段分支没有安全网

### 2.1 改法（两个分支**对称**）

「有 `=`」那一支本来就有「判定说有凭据、却抹不动 ⇒ 整段抹掉」；
本轮把**同一层**补到裸片段那一支：

```go
			regionEnd := credentialRegionEnd(frags, i, line)
			hasCred := hasProxyCredentialsIn(line[f.start:f.end]) || hasProxyCredentialsIn(line[f.start:])
			masked, ok := maskProxyRegion(line, f.start, regionEnd)
			if !ok && hasCred {
				// 安全网（与「有 `=`」那一支**对称**）：判定说有凭据、却抹不掉
				// ⇒ 宁可整段抹掉，也不能把凭据原样留着（F10）。
				masked, ok = fullyRedacted, true
			}
```

⇒ **摘掉它，裸形态的口令后半截会漏出去，而 `go test ./internal/cliconf/` 会变红**
（见 §6 的 **NEW-F** 变异：红在 `…BadLineMasksBareProxyPasswordWithAtSign`）。

### 2.2 顺带把「裸片段那一支」的**判定侧**也补成对称

裸片段的判定现在与「有 `=`」那一支**完全同形**：
`hasProxyCredentialsIn(自己这一截) || hasProxyCredentialsIn(自己 → 行尾)`。
（这一条是 F10 的根因 —— 上一轮裸形态的**判定侧**只看自己那一截 ⇒ 尾巴认得出的形态判不出来。）

---

## 3. F11（Minor）· 注释与实现不符（**行为按协调方裁决保留，不回退**）

协调方裁决：**不许**为了修 F11 把 userinfo 的处理缩回片段内（会打回 F7）⇒
本轮**只改注释**，把「这一层工作在凭据区域上、会跨片段吞内容、这是方向安全的取舍」写清楚。
共改 **4 处**注释，其中简报点名的两处原文如下（**改后**）：

**① `redactLine` 的 ① 块（原第 228 行那一带）**

```go
//	① **逐个片段**:规则 A(键名含凭据词)与规则 B(值是带凭据的代理地址),
//	   见 redactFragments;片段里的 URL 形态(`scheme://…@host`)也在这一步
//	   把整段 userinfo 抹掉,只留 `scheme://[口令已隐藏]@host`;
//	   ⚠️ **为什么整段抹** —— 口令里带 '@'(没做 percent 编码)时,
//	   「第一个 '@' 之前的那一截」**不是**完整的口令 ⇒ 只抹口令会漏掉后半截。
//	   ⚠️ **这一层可能跨片段** —— 规则 B 脱敏的那一截是「凭据区域」
//	   (可能跨片段)⇒ 散文会被一起吞掉 ⇒ **方向安全**的取舍(已登记 M716)。
```

**② `redactFragments` 的「三条规则」里的 ③**

```go
//	③ **URL 形态**：整段 userinfo 抹掉（**在凭据区域上**做 ⇒ 可能跨片段 ⇒ 见下面的说明）。
```

**③ `userinfoURLMasked` 的注释（末尾那一段）**

```go
// ⚠️ **这一层工作在「凭据区域」上，不是「一个片段」上** ——
//
//	区域可能**跨片段**（区域 = 值起点 → 下一个敏感键值片段之前），
//	⇒ 在区域上找 `://` 与 `@` 会把区域里**后面**的散文一起吞掉
//	（`foo=http://h -x=a:b@c` ⇒ `http://h -x=a:b` 都被吞掉）。
//	⇒ **这是方向安全的取舍**：不这么做就会漏掉口令的后半截
//	（口令里带 '@' 时，「第一个 '@' 之前的那一截」不是完整的口令）
//	⇒ **宁可多抹一点散文，也不能漏凭据**。
//	⇒ 这条过度脱敏已登记为账本条目 **M716**（不阻塞本卡）。
```

**④ `redactUserinfo` 的注释**

```go
// ⚠️ **拿到的这一截** ——
//
//	① **规则 B 命中时**：拿到的是「凭据区域」（可能**跨片段**）
//	   ⇒ 这一层会把区域里**后面**的散文一起吞掉
//	   （`foo=http://h -x=a:b@c` ⇒ `http://h -x=a:b` 都被吞掉）；
//	② **其它情形**：拿到的是**一个片段**的值 ⇒ 跨片段的散文保住（诊断价值）。
//
//	⇒ 跨片段吞内容是**方向安全**的取舍（不这么做就会漏口令的后半截），
//	已登记为账本条目 **M716**。
```

⇒ 行为**一个字没改**（`foo=http://h -x=a:b@c` 仍然输出 `foo=http://[口令已隐藏]@c`，见 §4）。

---

## 4. 新用例的**真实输出**（贴输出，不只是「通过」）

### 4.1 新补的用例

| 用例 | 位置 | 钉的是 |
|---|---|---|
| `TestConfigFileArgs_BadLineMasksSensitiveFragmentsAfterProxy` | `cliconf_test.go`（T53.50） | **F9** 的 8 种形态（有 `=` / 无 `=` / URL / 裸） |
| `TestConfigFileArgs_BadLineMasksBareProxyPasswordWithAtSign` | `cliconf_test.go`（T53.51） | **F10**（口令里带 `@` ＋ **安全网的牙**） |
| `TestConfigFileArgs_BadLineKeepsValuesWithoutCredentialsAfterProxy` | `cliconf_test.go`（T53.52） | **反向**：没有凭据的值不许被误抹 |
| `TestConfigFileArgs_BadLineMasksEveryCredentialInOneRegion` | `cliconf_test.go`（T53.53） | 一个凭据区域里**好几个**凭据时，每一个都得被抹掉 |

### 4.2 真实错误文本（`ConfigFileArgs` 的实际输出）

**F9 的五条（简报 §3 指定）**：

```
IN : proxy=bob:placeholder-pw@1.2.3.4:8080 control-secret=placeholder-multi-secret
OUT: … 第 1 行不是开关(要以 - 开头): "proxy=bob:xxxxx@1.2.3.4:8080 control-secret=***"

IN : proxy=http://bob:placeholder-pw@1.2.3.4:8080 control-secret=placeholder-multi-secret
OUT: … "proxy=http://[口令已隐藏]@1.2.3.4:8080 control-secret=***"

IN : bob:placeholder-pw@1.2.3.4:8080 control-secret=placeholder-multi-secret
OUT: … "bob:xxxxx@1.2.3.4:8080 control-secret=***"

IN : proxy=bob:placeholder-pw@1.2.3.4:8080 proxy-token=placeholder-proxy-token
OUT: … "proxy=bob:xxxxx@1.2.3.4:8080 proxy-token=***"

IN : proxy=bob:placeholder-pw@1.2.3.4:8080 control-secret placeholder-multi-secret
OUT: … "proxy=bob:xxxxx@1.2.3.4:8080 control-secret ***"
```

⇒ 后面的敏感值**全部**是 `***`；代理的 `host:port` 与用户名**留着**（诊断价值）。

**F10 的两条**：

```
IN : http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080
OUT: … "http://[口令已隐藏]@1.2.3.4:8080"          ← midpart 不出现 ✔

IN : http://bob:placeholder-pw control-secret=placeholder-x@y
OUT: … "*** control-secret=***"                    ← 安全网：判定说有凭据却抹不动 ⇒ 整段抹掉
```

**反向（不该被误抹的）**：

```
IN : proxy=1.2.3.4:8080
OUT: … "proxy=1.2.3.4:8080"
IN : proxy-file=proxies.txt
OUT: … "proxy-file=proxies.txt"
IN : accounts-dsn=postgres://127.0.0.1:1/db
OUT: … "accounts-dsn=postgres://127.0.0.1:1/db"
IN : foo=bar proxy=1.2.3.4:8080
OUT: … "foo=bar proxy=1.2.3.4:8080"
IN : proxy=1.2.3.4:8080 foo=bar
OUT: … "proxy=1.2.3.4:8080 foo=bar"
```

**T53.53（一个区域里两个凭据）**：

```
IN : proxy=bob:placeholder-alpha@1.2.3.4:8080 proxy=http://bob:placeholder-beta@1.2.3.4:8080
OUT: … "proxy=bob:xxxxx@1.2.3.4:8080 proxy=http://[口令已隐藏]@1.2.3.4:8080"
```

**F11（行为保留，注释改过）**：

```
IN : foo=http://h -x=a:b@c
OUT: … "foo=http://[口令已隐藏]@c"     ← 与上一轮一致（跨片段吞散文）⇒ 按裁决保留
```

### 4.3 断言纪律

- 只断言「**真实值不出现**」与「**该保留的还在**」；
  **没有**断言 `***` / `xxxxx` / `[口令已隐藏]` 出现没出现（那种断言恒真）。
- 占位值的尾巴**不带凭据词**（`placeholder-value-N` / `placeholder-alpha` / `placeholder-beta` /
  `placeholder-pw` / `zorblax wickerbasket` / `midpart` / `pw` / `x` —— 词表
  secret / token / password / passwd / passphrase / apikey / api-key / key / credential / auth
  一个都不含）⇒ 断言不是恒真。
- **一个用例一个文件**（`ConfigFileArgs` 遇到**第一个**非法行就返回）。

---

## 5. 新旧差分的结论（简报 §4.1）

- **基线**：`git show e562fb6:internal/cliconf/cliconf.go`（上一轮之前的那一版）。
- **差分程序**：**仓库外**的干净拷贝（`git archive HEAD | tar -x -C <临时目录>/repo`，多套一层 `repo`），
  两版各跑一遍 `redactLine`，逐行比较「哪些凭据原子在输出里还看得见」。
- **语料**：**949 行**（简报 §3 的全部输入 ＋ 现有测试文件里的全部输入
  ＋ 自生成的「代理片段 / 敏感键值片段 / 裸片段 / DSN」各种顺序组合）。

```
语料条数            : 949
新版露出更多的行数  : 0        ← 判据（必须 = 0）✔
新版露出更多的原子数: 0
新版露出更少的行数  : 133
新版露出更少的原子数: 200
两边一样的行数      : 816
```

⇒ **新版「露出更多」= 0 行**（上一轮复评测出的是 **45** 行 ⇒ 已降到 **0**）。
「露出更少」的 133 行 ⇒ 修好了哪些（摘录）：

```
IN : proxy=1.2.3.4:8080:bob:zpwgolf zulu
OLD: proxy=1.2.3.4:8080:bob:xxxxx zulu
NEW: proxy=1.2.3.4:8080:bob:xxxxx            ← 少露出 zulu（口令带空格的那一截被吃掉）

IN : proxy=bob:zpwhotel india@1.2.3.4:8080
OLD: proxy=bob:zpwhotel india@1.2.3.4:8080
NEW: proxy=bob:xxxxx@1.2.3.4:8080            ← 少露出 zpwhotel / india

IN : proxy=bob:zpwalpha@1.2.3.4:8080 proxy=bob:zpwhotel india@1.2.3.4:8080
OLD: proxy=bob:xxxxx@1.2.3.4:8080 proxy=bob:zpwhotel india@1.2.3.4:8080
NEW: proxy=bob:xxxxx@1.2.3.4:8080            ← 少露出 zpwhotel / india
```

⚠️ 差分程序、语料、探针**全在仓库外**（`C:\Users\admin\p53fix5\`），**用完即删**，**没有进仓库**。

---

## 6. 变异证据（简报 §4.2）

### 6.1 做法

- **仓库外的干净拷贝**：`C:\Users\admin\p53fix5\repo`（`git archive HEAD | tar -x -C …/repo`，
  多套一层 `repo`）；本机 `git archive` 导出是 **CRLF** ⇒ 锚点按 **CRLF** 写/匹配。
- 每条变异：**字面锚点**（命中数 = 1）、**编译得过**（`go test` 能跑起来）、
  红在**用例**上、**逐字节还原**（sha1 一致）、还原后再跑**全量测试**确认绿。
- 变异期间 `OPENAI_API_KEY / OPENAI_ACCESS_TOKEN / OPENAI_BASE_URL / OPENAI_SESSION_TOKEN`
  全部 `unset`（测试**不继承** `OPENAI_*`）。
- **绝没用** `git checkout --` / `git restore` / `git reset`（任何形式）。

**原始文件 sha1**（还原的基准）：

```
cliconf  cedde8b7ea6cc3a371d4bf256168d9b2a0eb9ece
util     7d7bf20faf48318ffb75fd63bbdee88eeda71c55
```

### 6.2 证据表

| # | 变异 | 锚点原文（字面） | 命中 | 改成了什么 | 红在哪个用例（失败输出行） | 还原 sha1 | 还原后全量测试 |
|---|---|---|---|---|---|---|---|
| **NEW-G** | 规则 B 吃掉区域后 `break fragments`（= 上一轮 F9 的 bug） | ① `for i, f := range frags {` ② `// 区域到此为止 ⇒ 后面的片段**继续**走规则 A / 规则 B（不许 `break`）。` + `prev = regionEnd` + `skipUntil = regionEnd` + `case f.hasEq:` | 1 / 1 | ① 加 `fragments:` 标签 ② `prev = regionEnd; break fragments` | **`TestConfigFileArgs_BadLineMasksSensitiveFragmentsAfterProxy`（父 + 7 个子用例全红）**；失败输出行：`cliconf_test.go:695: 错误文本里有凭据: "…: \"proxy=bob:xxxxx@1.2.3.4:8080 control-secret placeholder-value-8\""` | 一致 | GREEN |
| **NEW-F** | 摘掉**裸片段分支**的安全网 | `if !ok && hasCred {` + `// 安全网（与「有 `=`」那一支**对称**）：判定说有凭据、却抹不掉` + `// ⇒ 宁可整段抹掉，也不能把凭据原样留着（F10）。` + `masked, ok = fullyRedacted, true` + `}` | 1 | `_ = hasCred`（不整段抹） | **`TestConfigFileArgs_BadLineMasksBareProxyPasswordWithAtSign/裸形态、形状认不出但尾巴认得出(安全网的牙)`**；失败输出行：`cliconf_test.go:771: 错误文本里有口令的后半截: "…: \"http://bob:placeholder-pw control-secret=***\""` | 一致 | GREEN |
| **NEW-E** | 摘掉「凭据区域切边界」 | `end := len(line)` + `for j := idx + 1; j < len(frags); j++ {` + `if isSensitiveKey(frags[j].key) {` + `end = frags[j].start` + `break` + `}` + `}` | 1 | 不切边界（区域 = 整条尾巴） | **`TestConfigFileArgs_BadLineMasksSensitiveFragmentsAfterProxy/代理片段在前、敏感键没有等号`**；失败输出行：`cliconf_test.go:695: 错误文本里有凭据: "…: \"proxy=bob:xxxxx@1.2.3.4:8080 control-secret placeholder-value-8\""` | 一致 | GREEN |
| **NEW-I** | 摘掉「整段抹完再逐片段抹一遍」 | `return maskFragmentsIndividually(masked), true` | 1 | `return masked, true` | **`TestConfigFileArgs_BadLineMasksEveryCredentialInOneRegion/一个区域里有两个凭据(一个是 URL 形态)`**（本轮新补的 T53.53） | 一致 | GREEN |
| **NEW-J** | 裸片段整支不走规则 B（上一轮 N6 的忠实复现） | `regionEnd := credentialRegionEnd(frags, i, line)` + `hasCred := …` + `masked, ok := maskProxyRegion(line, f.start, regionEnd)` + 安全网整块 + `if ok {` … `b.WriteString(redactUserinfo(line[f.start:f.end]))` | 1 | 整支替换成 `b.WriteString(line[f.start:f.end])`（原文写出） | `…BadLineMasksBareProxyCredentials`（父 + 2 子）、`…BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令(裸形态)`、`…BadLineMasksBareProxyPasswordWithAtSign/裸形态的 URL 代理口令里带 @`；失败输出行：`cliconf_test.go:447: 错误文本里有凭据: "…: \"bob:placeholder-proxy-pw@1.2.3.4:8080\""` | 一致 | GREEN |
| **NEW-H** | 摘掉「有 `=`」那一支的安全网 | `if !ok {` + `// 判定说有凭据、却抹不掉 ⇒ 宁可整段抹掉（方向安全）。` + `masked = fullyRedacted` | 1 | `_ = ok`（不整段抹） | **没有用例红**（见 §6.3 的说明） | 一致 | GREEN |
| **M1** | 空白判定恒假 | `return c == ' ' \|\| c == '\t' \|\| c == '\r' \|\| c == '\n'` | 1 | `return false` | `…BadLineScansEveryFragment`、`…BadLineMasksBareProxyPasswordWithAtSign/…(安全网的牙)`、`…BadLineKeepsDSNQueryAndOtherFragments` | 一致 | GREEN |
| **M2** | 规则 A 词表判定恒假 | `k := strings.ToLower(strings.TrimSpace(key))` | 1 | `k := ""` | 规则 A 的**一大批**用例（30 条，含 T53.50 全部 8 条） | 一致 | GREEN |
| **M3** | `internal/util` 的代理凭据判定恒假 | `info := analyzeProxy(strings.TrimSpace(raw))` + `return info.hasCred` | 1 | `return false && info.hasCred` | `…NeverEchoesNonDSNCredentials/代理口令(四段式)`、`…WithSpacesAroundEquals/带空格的代理口令(四段式)`、`…MasksProxyPasswordWithSpaces`、`…MasksSensitiveFragmentsAfterProxy/代理片段在前、control-secret 在后` | 一致 | GREEN |
| **M4** | 规则 A（有 `=`）恒假 | `case f.hasEq && isSensitiveKey(f.key):` + `// 规则 A：键名含凭据词 ⇒ 值整段抹掉（键名照旧回显）。` | 1 | `case f.hasEq && false && isSensitiveKey(f.key):` | 规则 A 的**一大批**用例（24 条） | 一致 | GREEN |
| **N4a** | `maskAll` 消费点恒假（`redactFragments` 里那一处） | `case f.maskAll:` + `// 孤零零的一个含凭据词的片段：它自己更可能是**那个值**` | 1 | `case false && f.maskAll:` | **没有用例红**（见 §6.3） | 一致 | GREEN |
| **N4b** | `maskAll` 消费点恒假（`maskFragmentsIndividually` 里那一处） | `case f.maskAll:` + `b.WriteString(fullyRedacted)` | 1 | `case false && f.maskAll:` | **没有用例红**（见 §6.3） | 一致 | GREEN |
| **N4c** | **两处** `maskAll` 消费点一起摘掉 | 同上两处 | 1 / 1 | 两处都 `case false && f.maskAll:` | `…BadLineMasksLoneSensitiveFragment`（父 + 2 子） | 一致 | GREEN |
| **N6** | 裸片段不走规则 B（**只**摘 `maskProxyRegion` 那一行） | `masked, ok := maskProxyRegion(line, f.start, regionEnd)` | 1 | `masked, ok := "", false` | **没有用例红**（见 §6.3） | 一致 | GREEN |
| **N8** | 敏感键的值不吃到行尾（有 `=`） | `// ⚠️ **含凭据词的键，值一直吃到行尾**（见函数注释）。` + `if isSensitiveKey(f.key) {` + `f.val = line[valStart:]` + `f.end = len(line)` + `}` | 1 | 整块删掉 | `…BadLineWithSpacesAroundEquals/凭据值里带空格(尾巴不含凭据词)` | 一致 | GREEN |
| **N9** | 敏感键的值只取到空白处（没有 `=`） | `f.valStart = valStart` + `f.val = line[valStart:]` + `f.end = len(line)` | 1 | `f.val = line[valStart:v]` + `f.end = v` | `…BadLineWithSpacesAroundEquals/凭据值里带空格(没有等号,尾巴不含凭据词)` | 一致 | GREEN |
| **NEW-A** | 「有 `=`」那一支只看自己这一截 | `regionEnd := credentialRegionEnd(frags, i, line)` + `masked, ok := maskProxyRegion(line, f.valStart, regionEnd)` | 1 | `regionEnd := f.end` | `…BadLineMasksProxyPasswordWithSpaces`（父 + 4 子：带空格的四段式 / URL / user:pass@host / URL 带 @） | 一致 | GREEN |
| **NEW-B** | 裸片段那一支只看自己这一截 | `regionEnd := credentialRegionEnd(frags, i, line)` + `hasCred := hasProxyCredentialsIn(line[f.start:f.end]) \|\| hasProxyCredentialsIn(line[f.start:])` | 1 | `regionEnd := f.end` | `…BadLineMasksProxyPasswordWithSpaces/带空格的四段式代理口令(裸形态)`、`…带空格的 URL 形态代理口令(裸形态)`、`…BadLineMasksBareProxyPasswordWithAtSign/裸形态的 URL 代理口令里带 @` | 一致 | GREEN |
| **NEW-D** | userinfo 兜底的**判定侧**摘掉 | `at := strings.LastIndex(seg, "@")` + `if at < 0 {` + `return "", 0, false` + `}` | 1 | `if at < 0 \|\| true {` | `…BadLineMasksProxyPasswordWithSpaces/带空格的 URL 形态代理口令(口令里带 @)`、`…BadLineMasksBareProxyPasswordWithAtSign`（父 + 2 子） | 一致 | GREEN |

⇒ **简报 §4.2 要求的三条新的**（break-again / 摘掉裸片段安全网 / 摘掉区域切边界）
**全部红在新补的用例上**（NEW-G 红 8 条、NEW-F 红 2 条、NEW-E 红 2 条）。
⇒ 前几轮的变异（N4 / N6 / N8 / N9 / NEW-A / NEW-B / NEW-D / M1~M4）**全部保留**，
其中 **N4a / N4b / N6 三条单点变异现在不红**（原因见 §6.3，**没有**掩盖它们）。

### 6.3 三条「不红」的诚实说明

| 变异 | 为什么不红 | 我的判断 |
|---|---|---|
| **NEW-H**（摘掉「有 `=`」那一支的安全网） | 那条安全网只在「**区域里抹不动、但尾巴认得出有凭据**」时才会触发 ⇒ 触发时区域里其实**没有凭据**（凭据在区域之外）⇒ 摘掉它**不产生泄漏**，只是少抹一点 ⇒ **现有断言（「真实值不出现」）观测不到** | 这层是**纵深防御**。我没找到能让它「不红且有泄漏」的输入 ⇒ 记为**未观测到**，不硬凑 |
| **N4a / N4b**（单点摘掉 `maskAll` 消费点） | `maskAll` 的消费点现在有**两份**（`redactFragments` 一处、`maskFragmentsIndividually` 一处）⇒ 单点摘掉被另一处兜住 ⇒ **两处一起摘（N4c）就红**（`…BadLineMasksLoneSensitiveFragment` 父 + 2 子） | 「同一个消费点写两份」是个**维护隐患**（改一处忘另一处）⇒ 写进 §12，**本轮没有动它**（动它属于重构，超出本轮范围） |
| **N6**（只摘裸片段那一支的 `maskProxyRegion`） | 摘掉之后**安全网**接管 ⇒ 整段抹成 `***` ⇒ 不泄漏、只是过度脱敏 ⇒ 断言观测不到 | 上一轮 N6 的**忠实复现**是「整支删掉」⇒ 本轮用 **NEW-J** 做 ⇒ 红在 10 条（含 `…BadLineMasksBareProxyCredentials` 父 + 2 子） |

---

## 7. 验收命令的**真实输出**（简报 §6）

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
$ go build ./...
build OK
$ go vet ./...
vet OK
$ go test ./... -count=1
ok  	gptrgtry/internal/cliconf	1.402s
ok  	gptrgtry/internal/gateway	0.469s
ok  	gptrgtry/internal/httpclient	0.935s
ok  	gptrgtry/internal/imgapi	0.826s
ok  	gptrgtry/internal/mailbox	2.092s
ok  	gptrgtry/internal/pgdsn	0.699s
ok  	gptrgtry/internal/pkce	0.687s
ok  	gptrgtry/internal/pool	6.152s
ok  	gptrgtry/internal/pool/authrefresh	0.299s
ok  	gptrgtry/internal/pool/errmap	0.792s
ok  	gptrgtry/internal/pool/imgquota	0.328s
ok  	gptrgtry/internal/pool/postgres	0.281s
ok  	gptrgtry/internal/pool/sqlite	3.987s
ok  	gptrgtry/internal/prooftoken	0.833s
ok  	gptrgtry/internal/proxy	0.175s
ok  	gptrgtry/internal/register	0.281s
ok  	gptrgtry/internal/sentinel	0.303s
ok  	gptrgtry/internal/so	0.580s
ok  	gptrgtry/internal/token	0.176s
ok  	gptrgtry/internal/totp	0.512s
ok  	gptrgtry/internal/turnstile	1.182s
ok  	gptrgtry/internal/usage	0.222s
ok  	gptrgtry/internal/util	0.915s
ok  	gptrgtry/cmd/control	3.704s
ok  	gptrgtry/cmd/gateway	5.940s
ok  	gptrgtry/cmd/regtest	0.623s
```

（`?   … [no test files]` 的包：`internal/httpclient/bogdanfinn`、`internal/mailbox/mailclient`、
`internal/pool/pooltest`；**全量输出里 `FAIL` 计数 = 0**。）

**Postgres 相关用例仍是 SKIP**（本机没有 Postgres）：

```
$ go test ./cmd/gateway/ ./internal/pool/postgres/ -count=1 -v | grep '^--- SKIP'
--- SKIP: TestOpenStoresUsePostgresWhenDSNSet (0.00s)      ← T53.23 ②
--- SKIP: TestTwoSchedulersShareOnePostgresAccount (0.00s) ← T53.25
--- SKIP: TestStoreSuite (0.00s)                            ← internal/pool/postgres
```

⇒ **没有把 SKIP 当成「验过了」**（见 §11）。

---

## 8. `gofmt`（**从索引看**，worktree 是 CRLF）

```
$ git add internal/cliconf/cliconf.go internal/cliconf/cliconf_test.go
$ git show :internal/cliconf/cliconf.go | gofmt -d
(空 —— 无差异)
$ git show :internal/cliconf/cliconf_test.go | gofmt -d
(空 —— 无差异)
```

---

## 9. 改动边界自检

```
$ git diff --name-only 8dc77c0..5a91d3b
docs/orchestration/reports/P5-3-task5-fix5-report.md
internal/cliconf/cliconf.go
internal/cliconf/cliconf_test.go
```

⚠️ **与简报写的基线 `d137d16` 的差异**：本轮开工时 HEAD 已经是 **`8dc77c0`**
（协调方落的「派发修复轮 5/5」提交，**只动 `docs/orchestration/**`**）
⇒ `git diff --name-only d137d16..5a91d3b` 会**额外**列出协调方那 4 个 docs 文件：

```
docs/orchestration/deferred-minors.md      ← 8dc77c0（协调方的提交，不是我改的）
docs/orchestration/reports/P5-3-task5-fix4-rereview.md  ← 8dc77c0
docs/orchestration/reports/P5-3-task5-fix5-report.md   ← 本轮
docs/orchestration/status.json              ← 8dc77c0
docs/orchestration/tasks/P5-3.md            ← 8dc77c0
internal/cliconf/cliconf.go                 ← 本轮
internal/cliconf/cliconf_test.go            ← 本轮
```

⇒ **本轮只动了** `internal/cliconf/cliconf.go`、`internal/cliconf/cliconf_test.go` 与本报告。
**`internal/util` 本轮一个字没改**（git diff 可查）⇒ 代理形状的判定**仍然只走 util**。

改动规模：

```
 internal/cliconf/cliconf.go      | 206 ++++++++++++++++++++++++------
 internal/cliconf/cliconf_test.go | 265 +++++++++++++++++++++++++++++++++++++++
 2 files changed, 436 insertions(+), 35 deletions(-)
```

---

## 10. 过度脱敏清单（哪些被抹、哪些变 `xxxxx`、哪些原样保留）

### 10.1 抹成 `***`（整段抹掉）

| 形态 | 例子 → 输出 |
|---|---|
| 键名含凭据词的 `key=value` | `control-secret=…` ⇒ `control-secret=***`（键名保留） |
| 敏感键**没有等号**的写法 | `control-secret placeholder-value-8` ⇒ `control-secret ***` |
| 孤零零的含凭据词片段（键单独成行） | `control-secret` ⇒ `***` |
| 安全网（判定说有凭据、却抹不动） | `http://bob:placeholder-pw control-secret=…` ⇒ `*** control-secret=***` |
| `maskAll` 的两份消费点 | 同上两条 |

⚠️ 「敏感键的值吃到行尾」「孤零零片段整段抹」**都没有收窄**（简报 §7-10 明令不许收窄）。

### 10.2 变成 `host:port:user:xxxxx` / `[口令已隐藏]`

| 形态 | 例子 → 输出 |
|---|---|
| 四段式 `host:port:user:pass` | `proxy=1.2.3.4:8080:bob:pw` ⇒ `proxy=1.2.3.4:8080:bob:xxxxx` |
| userinfo 形态 `user:pass@host:port` | `proxy=bob:pw@1.2.3.4:8080` ⇒ `proxy=bob:xxxxx@1.2.3.4:8080` |
| URL 形态（util 认不出时走兜底） | `proxy=http://bob:pw@1.2.3.4:8080` ⇒ `proxy=http://[口令已隐藏]@1.2.3.4:8080`（**含用户名**） |
| 四段式「第三个冒号之后全替换」（util 的既有语义） | `proxy=1.2.3.4:8080:bob:zpwgolf zulu` ⇒ `proxy=1.2.3.4:8080:bob:xxxxx`（`zulu` 一起被吞） |

### 10.3 原样保留（诊断价值）

| 输入 | 输出 |
|---|---|
| `proxy=1.2.3.4:8080` | `proxy=1.2.3.4:8080` |
| `proxy-file=proxies.txt` | `proxy-file=proxies.txt` |
| `accounts-dsn=postgres://127.0.0.1:1/db` | `accounts-dsn=postgres://127.0.0.1:1/db` |
| `foo=bar proxy=1.2.3.4:8080` | `foo=bar proxy=1.2.3.4:8080` |
| `proxy=1.2.3.4:8080 foo=bar` | `proxy=1.2.3.4:8080 foo=bar` |
| `bob@1.2.3.4:8080`（只有用户名，没有口令） | `bob@1.2.3.4:8080` |
| `1.2.3.4:8080` | `1.2.3.4:8080` |
| `postgres://127.0.0.1:1/db` | `postgres://127.0.0.1:1/db` |
| `proxy=bob:pw@host:port foo=bar control-secret=x` | `proxy=bob:xxxxx@host:port foo=bar control-secret=***`（**散文 `foo=bar` 保住**） |
| `1.2.3.4:8080 control-secret=host:8080:bob:pw` | `1.2.3.4:8080 control-secret=***` |

### 10.4 跨片段吞散文（F11 · **已登记 M716**，本轮按裁决保留）

| 输入 | 输出 | 说明 |
|---|---|---|
| `foo=http://h -x=a:b@c` | `foo=http://[口令已隐藏]@c` | `http://h ` 与 `-x=a:b` 被吞（**方向安全**的取舍） |
| `proxy=1.2.3.4:8080:bob:zpwgolf zulu` | `proxy=1.2.3.4:8080:bob:xxxxx` | 区域末尾的散文被吞（util 四段式语义） |

---

## 11. 本轮**没有**验证到的部分

| 项 | 状态 |
|---|---|
| **Postgres 那一半**（T53.23 ② / T53.25 / `internal/pool/postgres` 的 `TestStoreSuite`） | **SKIP**（本机没有 Postgres，`GOPTRGTRY_TEST_PG_DSN` 没设）⇒ **不算验过**（硬判据 ② 归 P5-3-V 人工卡） |
| **真实凭据在真实配置文件里的端到端行为** | 只用**占位值**验证过（测试里**没有**真实凭据，也没有联网） |
| **`cmd/gateway` / `cmd/regtest` 的接线** | 本轮**没动**这两个包 ⇒ `go test ./...` 覆盖到的部分仍绿；**没做**人工端到端演练 |
| **N-1（尾巴里像四段式的普通文本被误认成代理）/ N-2（规则 B 命中时同行后面的片段被吞）** | 已由协调方登记为 **M715 / M716** ⇒ 本轮**没有**去动 |

---

## 12. 本轮**新发现**的问题（**没有**顺手去修）

1. **`maskAll` 的消费点有**两份**（`redactFragments` 与 `maskFragmentsIndividually` 各一处）
   ⇒ 单点摘掉不红（§6.3 的 N4a/N4b），**两处一起摘才红**（N4c）。
   ⇒ 「同一个消费点写两份」是**维护隐患**（改一处忘另一处）。
   **本轮没有合并它们** —— 那属于重构，且会动到 F4/F5/F6 的既有语义（简报明令不许回退）。
   ⇒ 建议协调方记一条账本条目。

2. **「有 `=`」那一支的安全网（NEW-H）在现有用例下观测不到**
   ⇒ 它触发时区域里其实没有凭据（凭据在区域之外）⇒ 摘掉它不产生泄漏。
   ⇒ 目前它是**纯纵深防御**，**没有**用例钉住。
   ⇒ 建议协调方记一条账本条目（或在下一轮补一个能观测它的用例）。

3. **「摘掉区域切边界」（NEW-E）时，只有「敏感键没有等号」那条用例会红**；
   「有等号」的那几条被「整段抹完再逐片段抹一遍」兜住了 ⇒
   **规则 A 的用例牙主要靠无等号那条**。⇒ T53.50 里的 8 条形态仍然**全部**被 NEW-G 覆盖。

4. **`credentialRegionEnd` 的边界判据是「键名含凭据词」** ⇒
   尾巴里若有「敏感键**不是**第一个 `=` 的形式」（例如 `control-secret : value`、
   `control-secret` 与值之间夹了 `=` 之外的写法），区域可能切得比预期早/晚。
   本轮没找到会漏的形态（语料 949 行里没有），**但也没找到能观测它的用例** ⇒ 记在这里。

5. **F11 的跨片段吞散文仍然在**（`foo=http://h -x=a:b@c` ⇒ `foo=http://[口令已隐藏]@c`）
   ⇒ 按协调方裁决**保留**（缩回片段内会打回 F7）⇒ 已登记 **M716**，本轮只改了注释。

6. **简报说的基线 `d137d16` 与实际 HEAD `8dc77c0` 不一致**
   ⇒ 边界自检两个基线都给了（§9）⇒ **不是**冲突，只是记录一下。

---

## 13. 临时物（**用完即删，未进仓库**）

| 路径 | 内容 | 处置 |
|---|---|---|
| `C:\Users\admin\p53fix5\repo` | `git archive HEAD` 导出的干净拷贝（多套一层 `repo`） | **已删** |
| `C:\Users\admin\p53fix5\oldrepo` | 基线 `e562fb6` 的拷贝（差分用） | **已删** |
| `C:\Users\admin\p53fix5\zz_dump_test.go` / `zz_probe_test.go` | 差分与探针（只在仓库外的拷贝里） | **已删** |
| `C:\Users\admin\p53fix5\mutate.py` / `diff.py` / `gen_corpus.py` / `corpus.tsv` / `out-*.tsv` | 变异与差分脚本、语料 | **已删** |

⇒ 仓库里**没有**任何探针/辅助文件（`git status` 只有那两个源文件 + 本报告）。
