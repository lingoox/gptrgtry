# P4-8 · Task 2 **修复轮 1** 报告 —— 补 T48.29 + 登记模板 + 两处「断言跟着实现漂」

- **状态**：完成
- **commit SHA**：`d027250271bbaa1b0275a43cc06becd81795a09f`（短 `d027250`）
- **改动范围**：**只有** `cmd/gateway/main_test.go` + `config/README.md` 两个文件
- **一句话测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿（27 个包；`cmd/gateway` 16 个顶层用例 + 7 个子用例，新增的 `TestCommandLineOverridesConfigFile` 通过）；索引版 gofmt 空、`config/README.md` 无行尾空格。

---

## 一、F1 —— 补 T48.29（覆盖方向）

**新用例名**：`TestCommandLineOverridesConfigFile`（放在文件末尾的新小节「─── T48.29 ─── 覆盖方向(文件参数在前 ⇒ 命令行覆盖文件)」下）

**做法**（严格按 brief §二 F1）：

- 配置文件写进 `t.TempDir()`，内容**只有一行**：`-addr=127.0.0.1:1111\n`（`os.WriteFile(path, …, 0o600)`）。
- ⚠️ **不用 `parseOptions` 那个 helper** —— 它会把三个库路径塞进命令行，测的就不是覆盖方向了。
- ⚠️ **不碰数据库、不起服务器、不发任何网络请求** —— 只直接调 `parseCommand(args, io.Discard)`。

**两条断言各自断言了什么**：

| # | 调用 | 断言 |
|---|---|---|
| ① | `parseCommand([]string{"-config", path, "serve", "-addr=127.0.0.1:2222"}, io.Discard)` | `err == nil` **且** `cmd.opts.addr == "127.0.0.1:2222"` —— 文件与命令行**都**给 `-addr` 时，**命令行的那个生效**（文件参数在前 ⇒ 命令行覆盖文件） |
| ② | `parseCommand([]string{"-config", path, "serve"}, io.Discard)` | `err == nil` **且** `cmd.opts.addr == "127.0.0.1:1111"` —— **只**给文件时，用**文件里**的值 |

**为什么这条非补不可**（已写进用例的注释里）：顺序写反 ⇒ 覆盖方向反过来 ⇒ 运维在命令行临时改 `-addr` **却不生效**，**不报错、不进日志、不留痕迹** ⇒ 运维级的静默错误，极难发现。

---

## 二、F2 —— `config/README.md` 的模板文件表加一行

加的这一行**逐字**如下（紧跟在 `regtest.example.conf` 那一行之后）：

```
| [`gateway.example.conf`](gateway.example.conf) | 网关的配置文件模板(一行一个开关,含鉴权/限流/白名单的写法) |
```

**表格的其余一个字都没改**（`git diff` 只显示 1 行新增、0 行删除）：

```diff
 | 文件 | 用途 |
 |---|---|
 | [`regtest.example.conf`](regtest.example.conf) | CLI 的配置文件(一行一个开关,含三种代理来源的写法) |
+| [`gateway.example.conf`](gateway.example.conf) | 网关的配置文件模板(一行一个开关,含鉴权/限流/白名单的写法) |
 | [`proxies.example.txt`](proxies.example.txt) | 代理池文件(每行一个代理,列了所有支持的写法) |
 | [`resin/`](resin/) | 粘性会话网关 [Resinat/Resin](https://github.com/Resinat/Resin) 的部署配置 |
 | [`v6-proxy/`](v6-proxy/) | IPv6 段代理 [learnLi/v6-proxy](https://github.com/learnLi/v6-proxy) 的 systemd 配置 |
```

写法与已有的 `regtest.example.conf` 那一行同风格（同样的 `|` 对齐、同样的**半角**逗号）。`config/README.md` 的正文、表格的其它行、「上手三步」那一节、`docs/proxy-setup.md` 的链接**一个字都没动**。

---

## 三、F3 / F4 —— 改动的前后对照

### F3（插号的指纹模板 id 不写死）

**前**：

```go
// ⚠️ **FingerprintID 必须是 1** —— pool.Account.Identity() 要去查指纹模板,
//
//	模板不存在 ⇒ 取号那一步就失败(模板 id=1 是 browserfp 模板库里的第一条)。
…
		FingerprintID: 1,
```

**后**：

```go
// ⚠️ **FingerprintID 必须是模板库里真有的那个** —— pool.Account.Identity()
// 要去查指纹模板,模板不存在 ⇒ 取号那一步就失败(失败表现很含糊,看不出是模板的问题)。
// 所以这里从 browserfp 的模板库里取,**不写死 id** —— 模板库改了 id,这条也不会失效。
…
		FingerprintID: browserfp.Templates()[0].ID,
```

**加上 import**（在 import 块里按字母序插在 `internal/gateway` 之前）：

```go
	"gptrgtry/internal/browserfp"
```

⚠️ `insertAccount` 的**其它**行为一个字没动（邮箱、`AccessToken`、`RefreshToken`、`Status`、`DeviceID` 原样）。

**行为等价性已核对**：`browserfp.Templates()` 当前返回 12 条模板，`Templates()[0].ID == 1`（名字 `win-chrome148-1920x1080-en-US`）⇒ **今天改前改后插进去的值完全一样**，只是从今往后不再跟着模板库漂。

### F4（T48.8 的 DSN 断言要写「线上真实值」）

**原断言保留**（它证明「查询参数逐字保留」）：

```go
		want := "file:" + path + def[strings.Index(def, "?"):]
		if got != want {
			t.Fatalf("%s: DSN = %q,想要 %q", name, got, want)
		}
```

**在其后新增一条字面量断言**（两个**字面量**，照抄 `internal/pool/sqlite.DefaultDSN` 里的原文写法）：

```go
		// ⚠️ **字面量断言** —— 上面的期望值是**从被测常量自己推导**的,
		//   哪天 DefaultDSN 自己掉了 journal_mode / _txlock,那条断言**不会红**。
		//   所以再钉两个**字面量**:它们缺了,SQLite 就会出「database is locked」
		//   或事务升级死锁(照抄 internal/pool/sqlite.DefaultDSN 里的原文写法)。
		for _, literal := range []string{"_txlock=immediate", "journal_mode(WAL)"} {
			if !strings.Contains(got, literal) {
				t.Fatalf("%s: DSN = %q,里面必须有字面量 %q", name, got, literal)
			}
		}
```

两条都在（pool / token / usage 三个默认 DSN 各走一遍）。

---

## 四、验收命令的真实输出

### 4.1 基线（动手之前）

```
ok  	gptrgtry/cmd/gateway	1.354s
ok  	gptrgtry/cmd/regtest	0.737s
ok  	gptrgtry/internal/auth	0.268s
ok  	gptrgtry/internal/browserfp	0.770s
ok  	gptrgtry/internal/cliconf	0.772s
ok  	gptrgtry/internal/fingerprint	0.716s
ok  	gptrgtry/internal/gateway	0.501s
ok  	gptrgtry/internal/httpclient	0.898s
ok  	gptrgtry/internal/imgapi	0.663s
ok  	gptrgtry/internal/mailbox	1.772s
ok  	gptrgtry/internal/pkce	0.718s
ok  	gptrgtry/internal/pool	5.047s
ok  	gptrgtry/internal/pool/authrefresh	0.228s
ok  	gptrgtry/internal/pool/errmap	0.630s
ok  	gptrgtry/internal/pool/imgquota	0.262s
ok  	gptrgtry/internal/pool/sqlite	2.822s
ok  	gptrgtry/internal/prooftoken	0.786s
ok  	gptrgtry/internal/proxy	0.233s
ok  	gptrgtry/internal/register	0.291s
ok  	gptrgtry/internal/sentinel	0.332s
ok  	gptrgtry/internal/so	0.514s
ok  	gptrgtry/internal/token	1.119s
ok  	gptrgtry/internal/totp	0.470s
ok  	gptrgtry/internal/turnstile	0.710s
ok  	gptrgtry/internal/usage	1.532s
ok  	gptrgtry/internal/util	0.555s
```

（全绿，无 `FAIL`。）

### 4.2 完工

```
=== build ===
OK
=== vet ===
OK
=== test ===
ok  	gptrgtry/cmd/gateway	1.274s
ok  	gptrgtry/cmd/regtest	0.640s
ok  	gptrgtry/internal/auth	0.296s
ok  	gptrgtry/internal/browserfp	0.722s
ok  	gptrgtry/internal/cliconf	0.735s
ok  	gptrgtry/internal/fingerprint	0.689s
ok  	gptrgtry/internal/gateway	0.371s
ok  	gptrgtry/internal/httpclient	0.858s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.637s
ok  	gptrgtry/internal/mailbox	1.673s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.686s
ok  	gptrgtry/internal/pool	5.000s
ok  	gptrgtry/internal/pool/authrefresh	0.295s
ok  	gptrgtry/internal/pool/errmap	0.689s
ok  	gptrgtry/internal/pool/imgquota	0.307s
ok  	gptrgtry/internal/pool/sqlite	2.778s
ok  	gptrgtry/internal/prooftoken	0.806s
ok  	gptrgtry/internal/proxy	0.293s
ok  	gptrgtry/internal/register	0.359s
ok  	gptrgtry/internal/sentinel	0.310s
ok  	gptrgtry/internal/so	0.477s
ok  	gptrgtry/internal/token	1.077s
ok  	gptrgtry/internal/totp	0.446s
ok  	gptrgtry/internal/turnstile	0.699s
ok  	gptrgtry/internal/usage	1.530s
ok  	gptrgtry/internal/util	0.528s
```

（无 `FAIL`。）

### 4.3 索引版 gofmt + README 格式检查

```
$ git show :cmd/gateway/main_test.go | gofmt -d
(空 = 干净)

$ python -c "import io,sys; s=io.open('config/README.md',encoding='utf-8').read(); sys.exit(0 if not any(l.rstrip()!=l for l in s.splitlines()) else 1)"
rc=0 (干净)
```

### 4.4 本 Task 的目标测试（`-v`）

```
--- PASS: TestParseCommandRecognizesSubcommands (0.00s)
--- PASS: TestExitCodeForUsageAndUnknownSubcommand (0.00s)
--- PASS: TestDsnWithPathKeepsQuery (0.00s)
--- PASS: TestDsnWithPathEmptyPathKeepsDefault (0.00s)
--- PASS: TestDsnWithPathRejectsSeparatorChars (0.00s)
--- PASS: TestRequireTokenDefaultsToTrue (0.00s)
--- PASS: TestResolveWhitelistBy (0.00s)
--- PASS: TestBuildServerRejectsTokenWhitelistWithoutAuth (0.03s)
--- PASS: TestBuildServerRejectsUnknownWhitelistBy (0.03s)
--- PASS: TestServerRequiresValidToken (0.08s)
    --- PASS: TestServerRequiresValidToken/没有_Authorization_头 (0.00s)
    --- PASS: TestServerRequiresValidToken/已吊销的令牌 (0.00s)
    --- PASS: TestServerRequiresValidToken/有效的令牌 (0.00s)
--- PASS: TestWhitelistByTokenID (0.06s)
--- PASS: TestWhitelistByIP (0.11s)
    --- PASS: TestWhitelistByIP/名单里的_IP (0.00s)
    --- PASS: TestWhitelistByIP/名单外的_IP (0.00s)
--- PASS: TestRateLimitRejectsSecondRequest (0.11s)
--- PASS: TestUsageRecordedForTokenID (0.08s)
--- PASS: TestNoAccountReturns503WithoutLeakingSecrets (0.14s)
    --- PASS: TestNoAccountReturns503WithoutLeakingSecrets/账号库是空的 (0.00s)
    --- PASS: TestNoAccountReturns503WithoutLeakingSecrets/有号但领不到(已封禁) (0.00s)
--- PASS: TestRunServeShutsDownGracefully (0.05s)
--- PASS: TestCommandLineOverridesConfigFile (0.01s)   ← 新增(T48.29)
PASS
ok  	gptrgtry/cmd/gateway	0.914s
```

**16 个顶层用例 + 7 个子用例**，全 PASS。

### 4.5 改动范围自检

```
$ git status --short
M  cmd/gateway/main_test.go
M  config/README.md
```

（只有这两个；提交后 `git status --short` 为空。）

```
$ git commit --stat
 cmd/gateway/main_test.go | 50 +++++++++++++++++++++++++++++---
 config/README.md      |  1 +
 2 files changed, 55 insertions(+), 4 deletions(-)
```

### 4.6 本轮**不做**变异自证

按 brief §四：本轮只动**测试文件**与**一行 markdown** ⇒ 变异会落在测试上 ⇒ **是假红**（违反 loop-prompt 硬约束 #13）⇒ **没有建任何仓库外副本，也没有改坏过任何代码**。

---

## 五、顾虑

1. **`config/README.md` 的新增行用 CRLF 落盘**（工作区是 CRLF，与该文件原有行一致）⇒ 索引里仍是 LF（`core.autocrlf=true` 归一），`git diff` 只显示 1 行新增。
2. **F3 是行为等价的**（今天 `browserfp.Templates()[0].ID == 1`）⇒ 本轮**没有改变任何已有用例的行为**，只是把写死的 id 换成从模板库取。已用一次性小程序核对过（模板 12 条，第一条 ID=1），核对完临时文件已删。
3. **T48.29 只钉了 `-addr` 一个开关的覆盖方向**。机制上是通用的（`parseArgs = append(fileArgs, rest...)` 对所有开关一视同仁），但**别的开关没单独钉** —— 例如「文件里写了 `-require-token=false`、命令行写 `-require-token=true`」这类**布尔开关**的覆盖方向，值得下一轮顺手补一条（很便宜）。
4. **`config/gateway.example.conf` 里绝大多数行是注释掉的** ⇒ 用它当 `-config` 传进去时其实**没有设置任何开关**（实测 `go run ./cmd/gateway -config config/gateway.example.conf` 报「用法不对:要给子命令」）。这不影响本轮，但**运维照着模板取消注释时**要记得命令行里仍要写子命令。
5. **评审者的 5 条 Minor（M548~M552）本轮一律没碰**（brief §五 明确不许顺手改）。其中 **M548**（`TestUsageRecordedForTokenID` 没有 `defer closeAll()`）是唯一带**资源泄漏**性质的 —— `t.Fatalf` 提前退出时三个库还开着（进程退出时会关，不影响正确性，但会让 `-count=1` 之外的场景留句柄）。**建议下一轮优先处理这一条**。
6. **`docs/orchestration/deferred-minors.md`** 我没有动（不在本轮范围）—— M548~M552 是协调方记的，我也没去核对那份文件是否已更新。
7. **本轮没有跑真进程冒烟**（上一轮跑过，本轮只改测试与 markdown ⇒ 行为零变化 ⇒ 没有必要重跑）。
