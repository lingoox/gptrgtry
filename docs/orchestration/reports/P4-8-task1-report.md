# P4-8 · Task 1 报告 —— `internal/cliconf`（共享的配置文件入口）

- **状态**：DONE
- **执行者**：Task 1 worker（`superpowers:subagent-driven-development` 派发）
- **日期**：2026-12-03
- **分支 / worktree**：`worktree-feature+p2-imgapi-fingerprint-templates`
  （`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`）
- **commit**：`3101890081c70da9855ed02abfd2f626d9202600`
  （`refactor(cli): 配置文件的读取实现搬到 internal/cliconf,两个命令共用一份`）

---

## 一、四个文件各做了什么

| 文件 | 动作 | 说明 |
|---|---|---|
| `internal/cliconf/cliconf.go` | **新建** | 实现从 `cmd/regtest/config.go` **原样搬过来**：`splitConfigArg`/`configFileArgs`/`expandEnv` + `envVarRe` 导出为 `SplitConfigArg`/`ConfigFileArgs`/`ExpandEnv`。原文件顶部那段「配置文件支持」的说明注释也搬进了本文件的包注释（那是它的家）。**逐字照抄 brief §2**，只把导出名与注释位置做了上述调整 |
| `internal/cliconf/cliconf_test.go` | **新建** | 用例 **T48.1 ~ T48.5**（另加两条相邻用例），断言写**字面量**（`"local.conf"` / `"placeholder-secret"` / `"第 2 行"` …），不引用实现里的常量 |
| `cmd/regtest/config.go` | **改** | **整体替换**成同名薄封装（brief §3 逐字照抄）：本地实现与 `envVarRe` 整个删掉，`splitConfigArg`/`configFileArgs` 只做转发。`cmd/regtest/main.go`、`cmd/regtest/config_test.go` **一个字未改** |
| `cmd/regtest/config_cliconf_test.go` | **新建** | 用例 **T48.6**：「两份实现不许漂」——同一份配置文件，`cliconf.ConfigFileArgs` 的产出与 `cmd/regtest` 的 `parseFlags` 实际吃进去的开关逐个比对 |

**既有文件改动数 = 1**（只有 `cmd/regtest/config.go`）。`cmd/regtest/main.go`、
`cmd/regtest/config_test.go`、`internal/gateway`、`internal/token`、`internal/pool`、
`internal/usage`、`internal/proxy` 一律未动。**新增依赖 = 0**（只用标准库 + 自己的
`gptrgtry/internal/cliconf`）。本 Task **没有碰 `cmd/gateway`**（那是 Task 2 的活）。

---

## 二、用例与断言要点

### `internal/cliconf/cliconf_test.go`

| 编号 | 用例名 | 断言什么 |
|---|---|---|
| **T48.1** | `TestSplitConfigArg` | 四种写法 `-config x` / `-config=x` / `--config x` / `--config=x` 都摘出路径 `"local.conf"`；剩下的参数里**不许**还留着含 `config` 的串（否则会被 flag 包当开关吃掉） |
| **T48.1** | `TestSplitConfigArg_NoConfig` | 没有 `-config` 时：路径是**空串**，参数**原样**返回（长度与逐个元素都相等，顺序不变） |
| **T48.1** | `TestSplitConfigArg_MissingPath` | `-config` / `--config` 后面没跟路径 ⇒ **报错**（不能悄悄当成空路径） |
| **T48.2** | `TestConfigFileArgs` | `#` 注释与空行**被忽略**；`--proxy-platform=Default` 产出的是 **`-proxy-platform=Default`**（单横线）；产出的参数个数与内容逐个等于期望值 |
| **T48.2** | `TestConfigFileArgs_BadLineReportsLineNumber` | 不是开关的行 ⇒ 报错，且错误里**必须提到「第 2 行」**（行号从 1 开始；第 1 行是 `# 注释`，坏行在第 2 行） |
| **T48.3** | `TestConfigFileArgs_EmptySwitch` | 单独一个 `-` 的一行 ⇒ 报错（并指出行号「第 2 行」） |
| **T48.3** | `TestConfigFileArgs_MissingFile` | 文件读不到 ⇒ 报错，且错误里**带文件路径**（不然用户不知道是哪个文件） |
| **T48.4** | `TestExpandEnv` | `${CLICONF_TEST_TOKEN}` 被换成环境变量的值 ⇒ `"proxy-token=placeholder-token-value"` |
| **T48.4** | `TestExpandEnv_MissingVariable` | 没设置的环境变量 ⇒ **报错**，且错误里**提到变量名**（不许静默换成空串）。先 `t.Setenv` 再 `os.Unsetenv`（`t.Setenv` 负责结束后恢复原值），并先断言 `os.LookupEnv` 确实查不到，避免测成「其实设着」 |
| **T48.5** | `TestConfigFileArgs_ExpandsEnv` | 配置文件里写 `-proxy-token=${CLICONF_TEST_PROXY_TOKEN}` ⇒ 产出的参数是 **`-proxy-token=placeholder-secret`**（展开后的值），且**不含 `${`** |
| **T48.5** | `TestConfigFileArgs_MissingEnv` | 配置文件里引用没设置的环境变量 ⇒ **报错**并提到变量名（`ConfigFileArgs` 这一层也要守住） |

### `cmd/regtest/config_cliconf_test.go`

| 编号 | 用例名 | 断言什么 |
|---|---|---|
| **T48.6** | `TestConfigFileArgs_MatchesRegtestParseFlags` | 同一份配置文件（`-proxy-file=proxies.txt` / `--proxy-platform=Default` / `-proxy-check=false` / `-proxy-token=${TEST_CONFIG_TOKEN}`）：<br>① `cliconf.ConfigFileArgs(path)` 与 `cmd/regtest` 自己的 `configFileArgs(path)` 产出**逐个相同**（防「又抄一份实现」）；<br>② `parseFlags([]string{"-config", path})` 落到 `options` 上的值 —— `proxyFile="proxies.txt"`、`proxyPlatform="Default"`、`proxyCheck=false`（**默认值是 true**，能变成 false 才证明文件里的值真被吃进去了）、`proxyToken="placeholder-secret"`、`configPath=path`；<br>③ 把 `cliconf` 产出的每个开关拆成「名字=值」，与期望表逐个比对（同一个开关名、同一个值），且开关个数相等（不许多也不许少） |

---

## 三、两条变异的自证

做法：**仓库外副本** `D:/tmp/p48/m1`、`D:/tmp/p48/m2`（`git archive HEAD` 展开 + 覆盖本 Task 的四个文件）
上改坏 ⇒ 跑测试 ⇒ 打印证据 ⇒ **用工作区的 pristine 文件重新拷回还原**
（**没有用 `git checkout --`**）⇒ 还原后必须全绿。
**工作区全程没有放改坏的代码**（改坏只发生在 `D:/tmp/p48/**`）。
跑完副本与脚本已 `rm -rf` 删除（`D:/tmp/p48`）。

变异脚本 `D:/tmp/p48/mutate.py` 在动手前先数锚点命中次数，**不是 1 就拒绝变异**。

| 编号 | 变异 | 锚点命中数 | rc | 红在哪个用例 | 编译失败 | panic | 还原后全绿 |
|---|---|---|---|---|---|---|---|
| **P48-M1** | `ExpandEnv` 里 `missing` 的收集**整块删掉**（没设置的环境变量静默换成空串） | **1** | **1** | `TestExpandEnv_MissingVariable`（**T48.4**） | 否 | 否 | 是（rc=0） |
| **P48-M2** | `ConfigFileArgs` 里 `lineNo := i + 1` ⇒ `lineNo := i`（行号从 0 开始） | **1** | **1** | `TestConfigFileArgs_BadLineReportsLineNumber`（**T48.2**） | 否 | 否 | 是（rc=0） |

### P48-M1 的证据

锚点（`ExpandEnv` 里收集 `missing` 的整块，命中 1 次）：

```
	var missing []string
	out := envVarRe.ReplaceAllStringFunc(s, func(m string) string {
		name := strings.TrimSuffix(strings.TrimPrefix(m, "${"), "}")
		v, ok := os.LookupEnv(name)
		if !ok {
			missing = append(missing, name)
			return ""
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("引用了没设置的环境变量: %s", strings.Join(missing, ", "))
	}
```

改坏后（静默换成空串）：

```
anchor hit count = 1
mutation applied: m1
--- gofmt check ---            # 无输出（格式仍干净 ⇒ 不会因为格式被提前发现）
--- build/vet ---              # go build ./... 通过，go vet ./internal/cliconf/ 通过 ⇒ 无编译失败
--- test ---
rc=1
--- FAIL: TestExpandEnv_MissingVariable (0.00s)
    cliconf_test.go:162: 引用了没设置的环境变量应该报错
--- FAIL: TestConfigFileArgs_MissingEnv (0.00s)
    cliconf_test.go:197: 引用了没设置的环境变量应该报错
FAIL	gptrgtry/internal/cliconf	0.716s
--- FAIL: TestParseFlags_ConfigMissingEnv (0.00s)     ← 连带红（cmd/regtest 的既有用例）
FAIL	gptrgtry/cmd/regtest	0.501s
panic 出现次数 = 0
```

连带红一并贴出：`TestConfigFileArgs_MissingEnv`（本 Task 新增，同一条规则的另一层入口）与
**既有的** `cmd/regtest` `TestParseFlags_ConfigMissingEnv` —— 三处都指向同一条规则
（「没设置的环境变量必须报错」），说明这条规则被多层守住。

还原（重新拷回 pristine 的 `cliconf.go`，**不用 `git checkout --`**）：

```
ok  	gptrgtry/internal/cliconf	0.686s
ok  	gptrgtry/cmd/regtest	0.504s
rc=0
```

### P48-M2 的证据

锚点（`lineNo := i + 1`，命中 1 次）⇒ 改成 `lineNo := i`：

```
anchor hit count = 1
mutation applied: m2
--- build/vet ---              # go build ./... 通过，go vet ./internal/cliconf/ 通过 ⇒ 无编译失败
--- test ---
rc=1
--- FAIL: TestConfigFileArgs_BadLineReportsLineNumber (0.00s)
    cliconf_test.go:106: 错误 = 配置文件 ...\local.conf 第 1 行不是开关(要以 - 开头): "proxy-file=proxies.txt", want 提到「第 2 行」
--- FAIL: TestConfigFileArgs_EmptySwitch (0.00s)
    cliconf_test.go:118: 错误 = 配置文件 ...\local.conf 第 1 行是个空的开关, want 提到「第 2 行」
FAIL	gptrgtry/internal/cliconf	0.631s
--- FAIL: TestParseFlags_ConfigBadLine (0.00s)        ← 连带红（cmd/regtest 的既有用例）
FAIL	gptrgtry/cmd/regtest	0.501s
panic 出现次数 = 0
```

连带红一并贴出：`TestConfigFileArgs_EmptySwitch`（同一处行号的另一条断言）与
**既有的** `cmd/regtest` `TestParseFlags_ConfigBadLine`（它本来就在断言「第 2 行」）。

还原后：

```
ok  	gptrgtry/internal/cliconf	0.735s
ok  	gptrgtry/cmd/regtest	0.450s
rc=0
```

---

## 四、验收命令的真实输出

### 4.1 基线（动手之前）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.707s
ok  	gptrgtry/internal/auth	0.371s
ok  	gptrgtry/internal/browserfp	0.684s
ok  	gptrgtry/internal/fingerprint	0.692s
ok  	gptrgtry/internal/gateway	0.453s
ok  	gptrgtry/internal/httpclient	0.834s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.592s
ok  	gptrgtry/internal/mailbox	1.933s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.653s
ok  	gptrgtry/internal/pool	4.664s
ok  	gptrgtry/internal/pool/authrefresh	0.234s
ok  	gptrgtry/internal/pool/errmap	0.574s
ok  	gptrgtry/internal/pool/imgquota	0.226s
ok  	gptrgtry/internal/pool/sqlite	2.723s
ok  	gptrgtry/internal/prooftoken	0.728s
ok  	gptrgtry/internal/proxy	0.244s
ok  	gptrgtry/internal/register	0.285s
ok  	gptrgtry/internal/sentinel	0.329s
ok  	gptrgtry/internal/so	0.523s
ok  	gptrgtry/internal/token	1.177s
ok  	gptrgtry/internal/totp	0.551s
ok  	gptrgtry/internal/turnstile	0.742s
ok  	gptrgtry/internal/usage	1.134s
ok  	gptrgtry/internal/util	0.642s
```

### 4.2 完工

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
build OK
vet OK
ok  	gptrgtry/cmd/regtest	0.783s
ok  	gptrgtry/internal/auth	0.420s
ok  	gptrgtry/internal/browserfp	0.679s
ok  	gptrgtry/internal/cliconf	0.703s
ok  	gptrgtry/internal/fingerprint	0.710s
ok  	gptrgtry/internal/gateway	0.424s
ok  	gptrgtry/internal/httpclient	0.830s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.589s
ok  	gptrgtry/internal/mailbox	1.835s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.681s
ok  	gptrgtry/internal/pool	4.776s
ok  	gptrgtry/internal/pool/authrefresh	0.227s
ok  	gptrgtry/internal/pool/errmap	0.578s
ok  	gptrgtry/internal/pool/imgquota	0.250s
ok  	gptrgtry/internal/pool/sqlite	2.773s
ok  	gptrgtry/internal/prooftoken	0.736s
ok  	gptrgtry/internal/proxy	0.268s
ok  	gptrgtry/internal/register	0.301s
ok  	gptrgtry/internal/sentinel	0.336s
ok  	gptrgtry/internal/so	0.518s
ok  	gptrgtry/internal/token	1.090s
ok  	gptrgtry/internal/totp	0.461s
ok  	gptrgtry/internal/turnstile	0.722s
ok  	gptrgtry/internal/usage	1.508s
ok  	gptrgtry/internal/util	0.530s
```

### 4.3 索引版 gofmt（四个文件**全部为空**）

```
$ for f in internal/cliconf/cliconf.go internal/cliconf/cliconf_test.go \
           cmd/regtest/config.go cmd/regtest/config_cliconf_test.go; do
    git show ":$f" | gofmt -d          # 必须为空
  done
--- internal/cliconf/cliconf.go
--- internal/cliconf/cliconf_test.go
--- cmd/regtest/config.go
--- cmd/regtest/config_cliconf_test.go
=== gofmt 结束(以上为空即干净) ===
```

⚠️ 期间发现 `internal/cliconf/cliconf_test.go` 有一处 gofmt 不满意
（`"..." + name + "..."` 在字符串拼接里的空格），**只对这一个文件**跑了 `gofmt -w`
（没有对全仓库跑），随后重新入索引、重新验，四处仍为空。

### 4.4 本 Task 的目标测试

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./internal/cliconf/ ./cmd/regtest/ -count=1
ok  	gptrgtry/internal/cliconf	0.703s
ok  	gptrgtry/cmd/regtest	0.467s
```

`internal/cliconf` 的逐条用例（`-v`）：

```
--- PASS: TestSplitConfigArg (0.00s)
--- PASS: TestSplitConfigArg_NoConfig (0.00s)
--- PASS: TestSplitConfigArg_MissingPath (0.00s)
--- PASS: TestConfigFileArgs (0.01s)
--- PASS: TestConfigFileArgs_BadLineReportsLineNumber (0.00s)
--- PASS: TestConfigFileArgs_EmptySwitch (0.00s)
--- PASS: TestConfigFileArgs_MissingFile (0.00s)
--- PASS: TestExpandEnv (0.00s)
--- PASS: TestExpandEnv_MissingVariable (0.00s)
--- PASS: TestConfigFileArgs_ExpandsEnv (0.01s)
--- PASS: TestConfigFileArgs_MissingEnv (0.00s)
PASS
ok  	gptrgtry/internal/cliconf	0.766s
```

**`cmd/regtest` 的既有测试全部照旧通过**（`config_test.go` 一个字未改），
新增的 `TestConfigFileArgs_MatchesRegtestParseFlags` 也通过：

```
--- PASS: TestConfigFileArgs_MatchesRegtestParseFlags (0.01s)
--- PASS: TestParseFlags_ConfigFile (0.00s)
--- PASS: TestParseFlags_CommandLineOverridesConfig (0.00s)
--- PASS: TestParseFlags_ConfigEnvExpansion (0.00s)
--- PASS: TestParseFlags_ConfigMissingEnv (0.00s)
--- PASS: TestParseFlags_ConfigBadLine (0.00s)
--- PASS: TestParseFlags_ConfigMissingFile (0.00s)
--- PASS: TestSplitConfigArg (0.00s)
--- PASS: TestSplitConfigArg_MissingValue (0.00s)
```

### 4.5 其它约束自查

- **凭据**：代码、测试、报告里没有任何真实邮箱 / 密码 / token / TOTP 密钥 / 代理口令；
  测试里一律是 `placeholder-token-value`、`placeholder-secret`、`local.conf`、`proxies.txt` 这类占位值。
- **离线**：全部用例只读写 `t.TempDir()` 下的临时文件与环境变量，**不访问任何域名**。
- **无短信验证码**：本 Task 未涉及。
- **临时工具**：`D:/tmp/p48/**`（两份副本 + `mutate.py`）已删除，**未提交**。
- **提交**：显式 pathspec，**没有** `git add -A` / `git add .`：

```
$ git add -- internal/cliconf/cliconf.go internal/cliconf/cliconf_test.go \
            cmd/regtest/config.go cmd/regtest/config_cliconf_test.go
$ git commit -m "refactor(cli): 配置文件的读取实现搬到 internal/cliconf,两个命令共用一份

Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
    internal/cliconf/cliconf.go internal/cliconf/cliconf_test.go \
    cmd/regtest/config.go cmd/regtest/config_cliconf_test.go
[worktree-feature+p2-imgapi-fingerprint-templates 3101890] refactor(cli): 配置文件的读取实现搬到 internal/cliconf,两个命令共用一份
 4 files changed, 443 insertions(+), 98 deletions(-)
 create mode 100644 cmd/regtest/config_cliconf_test.go
 create mode 100644 internal/cliconf/cliconf.go
 create mode 100644 internal/cliconf/cliconf_test.go
```

- **卡片状态**：`docs/orchestration/tasks/P4-8.md` **未碰**（由协调方统一改写）。

---

## 五、顾虑

1. **包注释有一处重复**：brief §3 要求把 `cmd/regtest/config.go` 顶部那段「配置文件支持」的说明
   搬进 `internal/cliconf/cliconf.go`，而 brief §2 的参考实现里 `ConfigFileArgs` 的函数注释
   已经写了一遍「格式/规则」。我**两份都留了**（包注释保留原文，`ConfigFileArgs` 的注释照抄 §2），
   以免「§3 说的搬家」被当成漏做。代价是「格式规则」在同一个文件里出现了两遍。
   如果协调方更想要「只留一份」，删掉包注释里的「格式/规则」那段即可，行为不变。
2. **`cmd/regtest` 侧的薄封装是「重复」而非「实现」**：`splitConfigArg`/`configFileArgs` 两个同名函数
   仍然在 `cmd/regtest` 里（转发）。这是**故意的** —— `cmd/regtest/main.go` 与既有的
   `cmd/regtest/config_test.go` 一个字都不用改，是「行为逐字不变」的最强证据。
   T48.6 会盯住它们与 `cliconf` 的产出是否一致；将来若有人在这两个薄封装里重新写实现，T48.6 会红。
3. **`cmd/regtest` 的既有测试 `TestSplitConfigArg` 与新的 `internal/cliconf` 用例有重叠**
   （同一个函数、同样的四种写法）。这是**故意保留**的：既有用例证明「行为没变」，
   新用例证明「搬过去的实现是对的」。重复的代价很小。
4. **`ExpandEnv` 的错误信息里带的是环境变量名**（不是值）—— 符合「错误里不回显凭据」；
   但环境变量名本身会出现在错误里（例如 `CLICONF_TEST_MISSING_TOKEN`），
   变量名通常不含秘密，暂按可接受处理。
5. **`ConfigFileArgs` 只做「一行一个开关」，不懂具体开关名**（这是 brief 的要求），
   所以「命令行覆盖配置文件」这条规则仍由各命令自己保证（`cmd/regtest` 靠
   `parseArgs = append(fileArgs, rest...)`）。Task 2 的 `cmd/gateway` 需要照抄这个顺序，
   否则覆盖规则会反过来 —— **这一点已写进 `internal/cliconf` 的包注释**（说明本包只做解析）。
6. **本 Task 没有碰 `cmd/gateway`**：网关进程入口（Task 2~4）现在可以直接
   `import "gptrgtry/internal/cliconf"` 读同一种格式的配置文件。


---

# P4-8 · Task 1 修复轮 1 —— 订正「格式规则写两遍」+ 测试环境隔离

- **状态**：DONE
- **执行者**：Task 1 worker（`superpowers:subagent-driven-development` 派发）
- **日期**：2026-12-03
- **分支 / worktree**：`worktree-feature+p2-imgapi-fingerprint-templates`
  （`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`）
- **commit**：`0baa0c67017fef0e0e20532bda499b6d6a423c62`
  （`refactor(cli): 格式规则只留一份(包文档),ConfigFileArgs 注释不再重复;测试先清环境变量`）

> 本轮背景：Task 1 的评审结论是 **Approved**（零 Critical、零 Important，7 条全是 Minor）。
> 本轮**不是**修那些 Minor，而是**修方案自身的缺陷**（方案 §3.1 的参考代码与 §3.2 的说明文字
> 自相矛盾 ⇒ 格式规则在同一个文件里写了两遍），再让代码跟上**协调方已订正**的方案。
> ⚠️ 本轮**只动注释**（外加测试里两处调用方式）⇒ **代码语义一个字没变**
> ⇒ 按 brief §五 **不做变异自证**（注释上的变异是假红，违反 loop-prompt 硬约束 #13）。

---

## 一、两个文件各改了什么

### 1.1 `internal/cliconf/cliconf.go`（**整体替换成订正后的方案 §3.1 全文**）

**逐字照抄** brief §二（= 订正后的 `docs/superpowers/plans/2026-12-03-p4-8-gateway-cmd-token-admin.md` §3.1；
动手前已用 `diff` 核对两者**逐字一致**，`rc=0`）。与上一版的差异**全是注释**，共四类：

1. 包文档新增「⚠️ **配置文件的格式规则只写在这一处**(下面各函数的注释里**不重复**)」那一段；
2. 包文档里「格式:**一行一个开关**,**和命令行一模一样**」改成
   「与命令行**用同一个开关名**」，并新增「⚠️ **只认 `-开关=值` 这一种写法**」那一段
   （flag 包支持 `-开关 值` 空格分隔，**本解析器不支持** ⇒ 写错时报「flag provided but not defined」，
   完全不指向真正原因，值得点破）；
3. 包文档里「命令行里给的开关**覆盖**配置文件里的同名开关」补上了
   「**这条由调用方保证**:文件读出来的参数必须排在命令行参数**前面**」+
   `cmd/regtest` 的做法 `parseArgs = append(fileArgs, rest...)`；
4. **`ConfigFileArgs` 的注释不再重复那几条规则**，只留一句「规则见包文档」+
   「本函数**只返回文件里的参数**,不负责合并」。

⇒ **上一轮顾虑 1（格式规则在同一个文件里写了两遍）已消除**：现在**唯一真源是包文档**。

**语义未变的自证**（去掉注释行与空行后逐字比对 HEAD 版与新版）：

```
$ grep -v '^\s*//' internal/cliconf/cliconf.go | grep -v '^\s*$' > /d/tmp/new_code.txt
$ git show HEAD:internal/cliconf/cliconf.go | grep -v '^\s*//' | grep -v '^\s*$' > /d/tmp/old_code.txt
$ diff /d/tmp/old_code.txt /d/tmp/new_code.txt && echo "代码语义(去注释后)逐字未变"
代码语义(去注释后)逐字未变
```

函数签名、解析逻辑、错误文本、行号计算（`lineNo := i + 1`）全部原样。

### 1.2 `cmd/regtest/config_cliconf_test.go`（**只改两处**）

| 改动 | 内容 |
|---|---|
| import | 加 `"io"`（`os` 保留，`os.WriteFile` 在用） |
| 调 `parseFlags` 之前 | 加 `clearNetworkEnv(t)`；`parseFlags(..., os.Stderr)` ⇒ `parseFlags(..., io.Discard)` |

配套注释（**brief §三 明确要求写明**，否则下一个人很可能「顺手修成」`parseFlagsOffline`）：

```go
	// ⚠️ 必须**先**清环境变量再调 parseFlags:旗标的默认值是在
	// **注册旗标那一刻**读的环境变量,清晚了就来不及了。
	// (同 cmd/regtest/main_test.go 里 parseFlagsOffline 的做法。)
	//
	// ⚠️ **不能用 parseFlagsOffline**:它会断言 opts.proxyFile == "",
	// 而本用例的配置文件**恰恰**设了 proxy-file ⇒ 用它会当场 Fatalf,把测试改坏。
	clearNetworkEnv(t)
	o, err := parseFlags([]string{"-config", path}, io.Discard)
```

- `clearNetworkEnv` **直接调 `cmd/regtest/main_test.go` 里同一个包的那个**，**没有复制一份**；
- `clearNetworkEnv` 清的是 `networkEnvVars` 那张表（`OPENAI_REFRESH_TOKEN` / `OPENAI_ACCESS_TOKEN` /
  `OPENAI_PROXY*` / `OPENAI_PASSWORD` / `OPENAI_TOTP_SECRET` 等），
  **不含**本用例的 `TEST_CONFIG_TOKEN` ⇒ 用例断言不受影响；
- `writeSharedConfig` **留着**（评审提的「与 `config_test.go` 的 `writeConfig` 重复」是 Minor，
  记在 `docs/orchestration/deferred-minors.md` 里，留给整分支评审裁定，**本轮不处理**）；
- **断言一个字未改**。

---

## 二、验收命令的真实输出

### 2.1 完工（`go build` / `go vet` / `go test` 全仓）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
build OK
vet OK
ok  	gptrgtry/cmd/regtest	0.649s
ok  	gptrgtry/internal/auth	0.316s
ok  	gptrgtry/internal/browserfp	0.677s
ok  	gptrgtry/internal/cliconf	0.710s
ok  	gptrgtry/internal/fingerprint	0.672s
ok  	gptrgtry/internal/gateway	0.349s
ok  	gptrgtry/internal/httpclient	0.858s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.593s
ok  	gptrgtry/internal/mailbox	1.685s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.673s
ok  	gptrgtry/internal/pool	4.768s
ok  	gptrgtry/internal/pool/authrefresh	0.227s
ok  	gptrgtry/internal/pool/errmap	0.658s
ok  	gptrgtry/internal/pool/imgquota	0.297s
ok  	gptrgtry/internal/pool/sqlite	2.959s
ok  	gptrgtry/internal/prooftoken	0.875s
ok  	gptrgtry/internal/proxy	0.274s
ok  	gptrgtry/internal/register	0.316s
ok  	gptrgtry/internal/sentinel	0.326s
ok  	gptrgtry/internal/so	0.554s
ok  	gptrgtry/internal/token	1.176s
ok  	gptrgtry/internal/totp	0.454s
ok  	gptrgtry/internal/turnstile	0.743s
ok  	gptrgtry/internal/usage	1.099s
ok  	gptrgtry/internal/util	0.838s
```

**`cmd/regtest` 的既有测试全部照旧通过**（`cmd/regtest/config_test.go`、`cmd/regtest/main.go` 一字未改）。

### 2.2 索引版 gofmt（**两个文件都为空**）

```
$ for f in internal/cliconf/cliconf.go cmd/regtest/config_cliconf_test.go; do
    git show ":$f" | gofmt -d          # 必须为空
  done
--- internal/cliconf/cliconf.go
--- cmd/regtest/config_cliconf_test.go
=== 结束 ===
```

### 2.3 本 Task 的目标测试

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./internal/cliconf/ ./cmd/regtest/ -count=1
ok  	gptrgtry/internal/cliconf	0.752s
ok  	gptrgtry/cmd/regtest	0.448s
```

逐条（`-v`）：

```
--- PASS: TestSplitConfigArg (0.00s)
--- PASS: TestSplitConfigArg_NoConfig (0.00s)
--- PASS: TestSplitConfigArg_MissingPath (0.00s)
--- PASS: TestConfigFileArgs (0.00s)
--- PASS: TestConfigFileArgs_BadLineReportsLineNumber (0.00s)
--- PASS: TestConfigFileArgs_EmptySwitch (0.00s)
--- PASS: TestConfigFileArgs_MissingFile (0.00s)
--- PASS: TestExpandEnv (0.00s)
--- PASS: TestExpandEnv_MissingVariable (0.00s)
--- PASS: TestConfigFileArgs_ExpandsEnv (0.00s)
--- PASS: TestConfigFileArgs_MissingEnv (0.00s)
ok  	gptrgtry/internal/cliconf	0.749s
--- PASS: TestConfigFileArgs_MatchesRegtestParseFlags (0.00s)
--- PASS: TestParseFlags_ConfigFile (0.00s)
--- PASS: TestParseFlags_CommandLineOverridesConfig (0.00s)
--- PASS: TestParseFlags_ConfigEnvExpansion (0.01s)
--- PASS: TestParseFlags_ConfigMissingEnv (0.00s)
--- PASS: TestParseFlags_ConfigBadLine (0.00s)
--- PASS: TestParseFlags_ConfigMissingFile (0.00s)
--- PASS: TestSplitConfigArg (0.00s)
--- PASS: TestSplitConfigArg_MissingValue (0.00s)
ok  	gptrgtry/cmd/regtest	0.448s
```

### 2.4 改动范围与提交

```
$ git diff --cached --stat
 cmd/regtest/config_cliconf_test.go | 11 ++++++++++-
 internal/cliconf/cliconf.go        | 32 ++++++++++++++++++--------------
 2 files changed, 28 insertions(+), 15 deletions(-)

$ git status --short
M  cmd/regtest/config_cliconf_test.go
M  internal/cliconf/cliconf.go
```

⇒ **只动了 brief §一 允许的两个文件**；`internal/cliconf/cliconf_test.go`、`cmd/regtest/config.go`、
`cmd/regtest/config_test.go`、`cmd/regtest/main.go` **一律未动**。

提交（显式 pathspec，**没有** `git add -A` / `git add .`）：

```
$ git add -- internal/cliconf/cliconf.go cmd/regtest/config_cliconf_test.go
$ git commit -m "refactor(cli): 格式规则只留一份(包文档),ConfigFileArgs 注释不再重复;测试先清环境变量

Co-Authored-By: Claude Code <noreply@anthropic.com>" --   internal/cliconf/cliconf.go cmd/regtest/config_cliconf_test.go
[worktree-feature+p2-imgapi-fingerprint-templates 0baa0c6] refactor(cli): 格式规则只留一份(包文档),ConfigFileArgs 注释不再重复;测试先清环境变量
 2 files changed, 28 insertions(+), 15 deletions(-)
```

- 临时辅助文件 `/d/tmp/brief_cliconf.go`、`/d/tmp/plan_cliconf.go`、`/d/tmp/old_code.txt`、
  `/d/tmp/new_code.txt` 已删，**未提交**；
- **本轮没有造任何变异副本**（按 brief §五）；
- 卡片 `docs/orchestration/tasks/P4-8.md` **未碰**。

---

## 三、顾虑

1. **上一轮的顾虑 1 已消除**（格式规则只留包文档一处）；**顾虑 5 的落点更明确了** ——
   包文档现在明确写着「命令行覆盖文件」**这条由调用方保证**（文件参数排在前面），
   并点名 `cmd/regtest` 的做法 `parseArgs = append(fileArgs, rest...)`。
   ⇒ **Task 2 的 `cmd/gateway` 必须照抄这个顺序**，否则覆盖方向会反过来；
   方案 §3.3 的参考代码已经是这个顺序（已核）。
2. **包文档里「只认 `-开关=值` 这一种写法」是新的行为约束说明**，但**代码本来就是这样**
   （`ConfigFileArgs` 只在 `=` 处拆，flag 包支持而本解析器不支持的 `-开关 值` 会被当成
   一个整体的开关名 ⇒ flag 报「flag provided but not defined」）。
   ⇒ 这条只是把**既有行为写清楚**，不是新加的限制；但**写进文档就等于承诺**：
   将来若有人想支持空格分隔，得同时改实现与这段文案。
3. **本轮改动全在注释层 ⇒ 行为无变化 ⇒ 没有变异自证**。
   按 loop-prompt 硬约束 #13，注释上的变异是「假红」，**故本轮不做**；
   上一轮（代码语义层面的 P48-M1 / P48-M2）的自证证据仍然有效（代码一字未改）。
4. **`clearNetworkEnv(t)` 用的是 `t.Setenv`**（把网络类环境变量置空串），
   它把 `OPENAI_PROXY_FILE` 等也置空了 —— 这正是我们要的（防止默认值把测试带进真实网络）。
   副作用：旗标的**默认值**在本用例里全是空串，因此断言里「配置文件里的值覆盖了默认值」
   这一层反而更干净。**没有**把 `clearNetworkEnv` 复制到本文件（直接调 `main_test.go` 里那个）。
5. **评审提的 7 条 Minor 本轮一条未处理**（按 brief §三 §3.2，`writeSharedConfig` 的重复
   明确留给整分支评审裁定）。其中「与 `config_test.go` 的 `writeConfig` 重复」记在
   `docs/orchestration/deferred-minors.md`。
