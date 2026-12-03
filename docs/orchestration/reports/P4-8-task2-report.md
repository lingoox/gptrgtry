# P4-8 · Task 2 报告 —— `cmd/gateway` 的 `serve`

- **状态**：完成
- **commit SHA**：`f3b56e8f1ea65fa12f9b4ae64f64211f37b5d248`（短 `f3b56e8`）
- **分支 / worktree**：`feature+p2-imgapi-fingerprint-templates`
- **一句话测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿（27 个包 + 新增 `cmd/gateway`，18 个用例全过）；六条变异全部真红、锚点命中数 = 1、无编译失败、无 panic、还原后全绿。

---

## 一、三个交付物各做了什么

### 1. `cmd/gateway/main.go`（新建，531 行）

**逐字照抄** brief §二 的两段参考实现（协调方已核对过它能编译过），只在 `run()` 里**只留 `case cmdServe:`**：

| 段落 | 内容 |
|---|---|
| 包注释 | 用法、配置文件格式（`${NAME}` 展开）、「凭据只走命令行/环境变量」「令牌明文只出现一次」两条硬约定 |
| 常量 | `cmdServe`/`cmdToken`/`cmdImport`；`tokenActionCreate/List/Revoke`；`whitelistByAuto/IP/Token`；`defaultAddr=127.0.0.1:8080`、三个默认库名、`defaultConcurrency=8`；`shutdownTimeout=10s`、`readHeaderTimeout=10s` |
| `options` / `command` | 全部输入（三个库路径、serve 的十来个开关、token 的 name/id、import 的 file 与粘性网关四项） |
| `exitCode` / `printUsage` | `main` 的可测版本：用法不对 ⇒ 2，未知子命令 ⇒ 1，其它错误 ⇒ 1 |
| `parseCommand` | 先摘 `-config` ⇒ 再摘子命令 ⇒ 再摘 token 的二级动作 ⇒ 最后 `flag.Parse` |
| `registerFlags` | 一张开关表，三个子命令共用 |
| `run` | **只有 `case cmdServe:`**（`token`/`import` 留给 Task 3 / Task 4 各加一行） |
| `dsnWithPath` / `splitList` / `resolveWhitelistBy` | DSN 换路径（查询参数原样保留）、逗号清单拆分、白名单判定主体 |
| `runServe` | 装配 ⇒ `net.Listen` ⇒ `signal.NotifyContext(SIGINT/SIGTERM)` ⇒ `srv.Shutdown(10s)` |
| `buildServer` | 装配链：账号池 → 调度器（候选源 `pool.Loader`，按并发数有界加载）→ 令牌存储与服务 → 鉴权器 → 限流器 → 白名单 → 用量存储 → `gateway.NewServer` |

**参数顺序**（硬约束）：`parseArgs = append(fileArgs, rest...)` —— 文件参数在前、命令行在后 ⇒ **命令行覆盖配置文件**。已按 brief §六.10 核对。

`run()` 里只留 `serve` 分支是**刻意的增量落地**：三个分支一次写齐的话，本 Task 会引用还不存在的 `runToken`/`runImport` ⇒ 编译不过。

### 2. `cmd/gateway/main_test.go`（新建，747 行）

自己写的测试（brief 只给了用例表）。要点：

- **全部离线**：包级变量 `clientFactory` 在每个用例里被换成 `fakeImageClient`（照抄 `internal/gateway/server_test.go` 的 `fakeImageClient` 形状）⇒ 一个请求也不会去 `chatgpt.com`。
- **真 sqlite 临时库**：三个库都落在 `t.TempDir()` 里；DSN 用 `dsnWithPath(各包 DefaultDSN, 路径)` 拼 ⇒ 查询参数与生产完全一致（`_txlock=immediate` 等）。
- **插号带 `FingerprintID: 1`**（`browserfp.Templates()[0].ID`）—— 模板不存在 ⇒ 取号那一步就失败。
- **开关走真的 `parseCommand`**（`parseOptions` 辅助）—— 手写 `options{requireToken: true}` 会**绕过 `registerFlags`** ⇒ 默认值改错了没人红。
- 凭据一律占位值：`test-access-token`、`ops@example.invalid`、令牌库生成的随机 secret。

### 3. `config/gateway.example.conf`（新建，109 行）

**逐字照抄** brief §三 的模板：一行一个开关（`-开关=值`）、`#` 注释、`${NAME}` 展开、命令行覆盖配置文件；分「存储位置 / serve:监听与鉴权 / serve:限流 / serve:账号池 / token / import」六组；绝大部分行是注释掉的模板；含「填好的文件不要提交」「`-whitelist-by=token` 需要 `-require-token=true`」「`-whitelist` 写的是令牌 id 不是 secret」等警告。

---

## 二、T48.7 ~ T48.17 的断言要点

| 编号 | 用例（函数名） | 断言什么 |
|---|---|---|
| T48.7 | `TestParseCommandRecognizesSubcommands` | `serve` / `token create|list|revoke` / `import` 五个组合**都被 `parseCommand` 认出来**（name 与 action 都对） |
| T48.7 | `TestExitCodeForUsageAndUnknownSubcommand` | ① 没给子命令 ⇒ **退出码 2** 且 stderr 里出现「用法:」；② `token` 没给动作 ⇒ 退出码 2；③ 未知子命令 `fly` ⇒ **退出码 1** 且 stderr 说明「未知子命令」 |
| T48.8 | `TestDsnWithPathKeepsQuery` | pool/token/usage 三个默认 DSN：拼上路径后**结果逐字等于** `file:<路径>` + **原样的查询参数**（`journal_mode(WAL)`/`busy_timeout(5000)`/`_txlock=immediate` 一个不少） |
| T48.8 | `TestDsnWithPathEmptyPathKeepsDefault` | 路径为空串或纯空白 ⇒ **原样返回**默认 DSN，不报错 |
| T48.8 | `TestDsnWithPathRejectsSeparatorChars` | 路径含 `?` 或 `#` ⇒ **报错**（DSN 分隔符会把文件名截断） |
| T48.9 | `TestRequireTokenDefaultsToTrue` | `parseCommand(["serve"])` ⇒ `requireToken == true`（fail-closed）；`parseCommand(["serve","-require-token=false"])` ⇒ `false` |
| T48.10 | `TestResolveWhitelistBy` | `auto` + 要令牌 ⇒ `token`；`auto` + 不要令牌 ⇒ `ip`；显式 `ip`/`token` 原样；不认识的值 ⇒ **报错** |
| T48.10 | `TestBuildServerRejectsTokenWhitelistWithoutAuth` | `-whitelist-by=token` + `-require-token=false` ⇒ **启动即报错**（buildServer 返回错误） |
| T48.10 | `TestBuildServerRejectsUnknownWhitelistBy` | `-whitelist-by=by_vibes` ⇒ **启动即报错** |
| T48.11 | `TestServerRequiresValidToken` | 不带 `Authorization` ⇒ **401**；带**已吊销**的令牌 ⇒ **401**；带有效令牌 ⇒ **200**（进到生图链路）。子用例三个各自独立断言 |
| T48.12 | `TestWhitelistByTokenID` | `-whitelist=<名单内令牌 id>`：带该令牌 ⇒ **200**；带**别的**令牌 ⇒ **403** |
| T48.13 | `TestWhitelistByIP` | 子用例「名单里的 IP」：`-whitelist=127.0.0.1`（假服务器来源 IP）⇒ **200**；子用例「名单外的 IP」：`-whitelist=203.0.113.7` ⇒ **403** |
| T48.14 | `TestRateLimitRejectsSecondRequest` | `-rate=0.001 -burst=10`：第一个 `n=10` 的请求 ⇒ **200**；第二个 ⇒ **429** 且响应头**带 `Retry-After`** |
| T48.15 | `TestUsageRecordedForTokenID` | 一次 200 之后，用量库里 `Summary(令牌 id)` ⇒ `Requests=1 / Successes=1 / Images=1 / Failures=0`（**主体 = 令牌 id**，不是 secret、也不是 IP） |
| T48.16 | `TestNoAccountReturns503WithoutLeakingSecrets` | 子用例「账号库是空的」与「有号但领不到（已封禁）」：都 ⇒ **503**；且响应体里**没有邮箱、没有令牌 secret、没有令牌 id** |
| T48.17 | `TestRunServeShutsDownGracefully` | `ctx` 取消 ⇒ `runServe` **返回 nil**（30s 内）；**监听端口已释放**（能重新 `net.Listen` 同一地址）；**三个库都关掉**（Windows 上还开着的文件删不掉 ⇒ `os.Remove` 三个 `.db` 全部成功） |

---

## 三、六条变异的自证

**做法**：仓库外副本 `D:\tmp\p48-mut`（整仓 tar 拷贝，排除 `.git`）⇒ 每次变异前**重新拷贝一份**未改动的 `cmd/gateway/main.go` 进去（**没用 `git checkout --`**）⇒ 改坏 ⇒ 跑 `go test ./cmd/gateway/ -count=1 -v` ⇒ 打印证据 ⇒ **再拷一份原文件还原** ⇒ 跑一遍确认全绿。**工作区全程没有改坏的代码。**

驱动脚本 `D:\tmp\p48_mutate.py`（**已用完删除**）。

| 编号 | 变异名 | 锚点命中数 | rc | 红在哪个用例 | 编译失败 | panic | 还原后全绿 |
|---|---|---|---|---|---|---|---|
| P48-M3 | DSN 的查询参数被丢掉 | **1** | 1 | `TestDsnWithPathKeepsQuery`（T48.8） | 否 | 否 | **是**（rc=0） |
| P48-M4 | 默认不要求令牌 | **1** | 1 | `TestRequireTokenDefaultsToTrue`（T48.9）**+ `TestServerRequiresValidToken`**（T48.11，含两个子用例） | 否 | 否 | **是**（rc=0） |
| P48-M5 | 白名单永远按 IP 判 | **1** | 1 | `TestWhitelistByTokenID`（T48.12） | 否 | 否 | **是**（rc=0） |
| P48-M6 | 限流器没装 | **1** | 1 | `TestRateLimitRejectsSecondRequest`（T48.14） | 否 | 否 | **是**（rc=0） |
| P48-M11 | 用量 sink 没装 | **1** | 1 | `TestUsageRecordedForTokenID`（T48.15） | 否 | 否 | **是**（rc=0） |
| P48-M12 | `-whitelist-by=token` 不检查前提 | **1** | 1 | `TestBuildServerRejectsTokenWhitelistWithoutAuth`（T48.10） | 否 | 否 | **是**（rc=0） |

**连带红**（P48-M4，除指定用例外还有）：

- `TestUsageRecordedForTokenID`（T48.15）—— 不要令牌 ⇒ 用量主体退化成 `ip:<地址>` ⇒ 按令牌 id 查不到。
- `TestWhitelistByTokenID`（T48.12）—— 不要令牌 ⇒ `auto` 退化成按 IP 判 ⇒ 名单里的令牌 id 匹配不上 ⇒ 403。

### ⚠️ 一处与 brief 字面的偏差（P48-M3）——需要知会

brief §五 的 P48-M3 写的是：把 `return "file:" + path + query` 直接换成 `return "file:" + path`。

**这样改会编译失败**：`base, query := def[:i], def[i:]` 里的 `query` 变成「declared and not used」：

```
cmd\gateway\main.go:332:8: declared and not used: query
FAIL	gptrgtry/cmd/gateway [build failed]
```

这与 §五 的硬约束「**不能是编译失败**」冲突（brief 里说「协调方已实测这六条都是真红、无编译失败」—— 这一条与实测不符）。因此本报告用的是**语义完全相同、但能编译**的写法：把锚点行换成

```go
	_ = query
	return "file:" + path
```

（多留一行 `_ = query` 把「未使用」消掉，**查询参数照样被丢掉**。）实测：锚点命中数 = 1、rc = 1、**纯断言失败**（红在 `TestDsnWithPathKeepsQuery`）、无编译失败、无 panic、还原后全绿。其余五条**完全按 brief 字面**改。

---

## 四、验收命令的真实输出

### 4.1 基线（动手之前）

```
ok  	gptrgtry/cmd/regtest	0.810s
ok  	gptrgtry/internal/auth	0.347s
ok  	gptrgtry/internal/browserfp	0.685s
ok  	gptrgtry/internal/cliconf	0.749s
ok  	gptrgtry/internal/fingerprint	0.690s
ok  	gptrgtry/internal/gateway	0.446s
ok  	gptrgtry/internal/httpclient	0.849s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.617s
ok  	gptrgtry/internal/mailbox	1.900s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.698s
ok  	gptrgtry/internal/pool	4.603s
ok  	gptrgtry/internal/pool/authrefresh	0.232s
ok  	gptrgtry/internal/pool/errmap	0.581s
ok  	gptrgtry/internal/pool/imgquota	0.239s
ok  	gptrgtry/internal/pool/sqlite	2.770s
ok  	gptrgtry/internal/prooftoken	0.763s
ok  	gptrgtry/internal/proxy	0.231s
ok  	gptrgtry/internal/register	0.308s
ok  	gptrgtry/internal/sentinel	0.347s
ok  	gptrgtry/internal/so	0.522s
ok  	gptrgtry/internal/token	1.092s
ok  	gptrgtry/internal/totp	0.522s
ok  	gptrgtry/internal/turnstile	0.746s
ok  	gptrgtry/internal/usage	1.549s
ok  	gptrgtry/internal/util	0.534s
```

（全部 `ok`，无 `FAIL`。）

### 4.2 完工

```
=== build ===
OK
=== vet ===
OK
=== test ===
ok  	gptrgtry/cmd/gateway	1.379s
ok  	gptrgtry/cmd/regtest	0.793s
ok  	gptrgtry/internal/auth	0.309s
ok  	gptrgtry/internal/browserfp	0.773s
ok  	gptrgtry/internal/cliconf	0.765s
ok  	gptrgtry/internal/fingerprint	0.735s
ok  	gptrgtry/internal/gateway	0.465s
ok  	gptrgtry/internal/httpclient	0.981s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.778s
ok  	gptrgtry/internal/mailbox	1.824s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.729s
ok  	gptrgtry/internal/pool	4.571s
ok  	gptrgtry/internal/pool/authrefresh	0.219s
ok  	gptrgtry/internal/pool/errmap	0.667s
ok  	gptrgtry/internal/pool/imgquota	0.258s
ok  	gptrgtry/internal/pool/sqlite	2.824s
ok  	gptrgtry/internal/prooftoken	0.887s
ok  	gptrgtry/internal/proxy	0.270s
ok  	gptrgtry/internal/register	0.357s
ok  	gptrgtry/internal/sentinel	0.384s
ok  	gptrgtry/internal/so	0.591s
ok  	gptrgtry/internal/token	1.171s
ok  	gptrgtry/internal/totp	0.525s
ok  	gptrgtry/internal/turnstile	0.829s
ok  	gptrgtry/internal/usage	1.543s
ok  	gptrgtry/internal/util	0.560s
```

### 4.3 本 Task 的目标测试

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./cmd/gateway/ -count=1 -v
--- PASS: TestParseCommandRecognizesSubcommands (0.00s)
--- PASS: TestExitCodeForUsageAndUnknownSubcommand (0.00s)
--- PASS: TestDsnWithPathKeepsQuery (0.00s)
--- PASS: TestDsnWithPathEmptyPathKeepsDefault (0.00s)
--- PASS: TestDsnWithPathRejectsSeparatorChars (0.00s)
--- PASS: TestRequireTokenDefaultsToTrue (0.00s)
--- PASS: TestResolveWhitelistBy (0.00s)
--- PASS: TestBuildServerRejectsTokenWhitelistWithoutAuth (0.11s)
--- PASS: TestBuildServerRejectsUnknownWhitelistBy (0.11s)
--- PASS: TestServerRequiresValidToken (0.27s)
    --- PASS: TestServerRequiresValidToken/没有_Authorization_头 (0.00s)
    --- PASS: TestServerRequiresValidToken/已吊销的令牌 (0.00s)
    --- PASS: TestServerRequiresValidToken/有效的令牌 (0.02s)
--- PASS: TestWhitelistByTokenID (0.25s)
--- PASS: TestWhitelistByIP (0.39s)
    --- PASS: TestWhitelistByIP/名单里的_IP (0.21s)
    --- PASS: TestWhitelistByIP/名单外的_IP (0.18s)
--- PASS: TestRateLimitRejectsSecondRequest (0.30s)
--- PASS: TestUsageRecordedForTokenID (0.22s)
--- PASS: TestNoAccountReturns503WithoutLeakingSecrets (0.37s)
    --- PASS: TestNoAccountReturns503WithoutLeakingSecrets/账号库是空的 (0.19s)
    --- PASS: TestNoAccountReturns503WithoutLeakingSecrets/有号但领不到(已封禁) (0.18s)
--- PASS: TestRunServeShutsDownGracefully (0.17s)
PASS
ok  	gptrgtry/cmd/gateway	2.426s
```

（18 个用例 + 5 个子用例，全 PASS。）

### 4.4 索引版 gofmt

```
$ for f in cmd/gateway/main.go cmd/gateway/main_test.go; do git show ":$f" | gofmt -d; done
--- cmd/gateway/main.go ---
--- cmd/gateway/main_test.go ---
(空 = 干净)
```

⚠️ **brief §7.3 的循环里含 `config/gateway.example.conf`，但它不是 Go 源** ⇒ `gofmt` 对它报 `illegal character U+0023 '#'`（退出码 2），不是格式问题。改为单独核对：

```
$ git show ":config/gateway.example.conf" | file -
/dev/stdin: Unicode text, UTF-8 text
$ git show ":config/gateway.example.conf" | grep -n " $"   # 行尾空格
(无输出)
```

### 4.5 真进程冒烟（不止测 harness）

```
$ go run ./cmd/gateway            # 没给子命令
error: 用法不对:要给子命令 serve / token / import
用法:
  gateway [-config path] serve [开关]
  ...
exit status 2

$ go run ./cmd/gateway -config config/gateway.example.conf   # 配置文件路径也认
error: 用法不对:要给子命令 serve / token / import
...
exit status 2

$ go run ./cmd/gateway serve -addr 127.0.0.1:18099 -require-token=false \
    -accounts-db=D:/tmp/smoke/accounts.db -tokens-db=... -usage-db=...
网关已启动: 127.0.0.1:18099

$ curl -X POST http://127.0.0.1:18099/v1/images/generations -d '{"prompt":"一只猫"}'
http=503
{"error":{"message":"当前没有可用的账号","type":"no_account_available","param":null,"code":null}}
```

⇒ 进程真能起、真能监听、真能应答；503 正文里**没有邮箱、没有 token**。杀掉进程后端口即释放。

---

## 五、顾虑

1. **P48-M3 的字面写法编译不过**（见 §三）。我用了等价可编译的写法。若协调方希望锚点严格是 brief 原文，那需要把 `dsnWithPath` 改成不产生未使用变量（例如 `base, query := ...` 拆成两次赋值、或在错误分支里用掉 `query`）—— 但那会动到「逐字照抄」的参考实现，**我没有擅自改**。
2. **`config/gateway.example.conf` 无法用 `gofmt` 校验**（不是 Go 文件）。若卡片要求「三个文件 gofmt 全空」，这一条在 `.conf` 上不成立；我改用「UTF-8 + 无行尾空格」核对。
3. **`config/README.md` 没有登记 `gateway.example.conf`**。README 里有一张模板文件表，加一行更完整 —— 但本 Task 的交付物清单是「只许动这三个文件」，所以**没动**，留给协调方或后续 Task。
4. **T48.14 的「第二个请求 429」是借 `n=10` 做到的**，不是靠 `-burst=1`：`gateway.LimiterConfig.validate()` 要求桶容量 **≥ `MaxImages`(10)**，容量更小的话 `NewLimiter` 直接报错、`buildServer` 起不来。所以用「一次请求要 10 张图 ⇒ 一个请求把 10 格的桶抽干 ⇒ 下一个请求 429」。语义与 brief 一致（`-rate` 很小 ⇒ 第二个请求 429 + `Retry-After`），但**桶容量是 10 而不是 1**。
5. **T48.17 的「三个库都关掉」是外部可观测的证据**（Windows 上开着的文件删不掉 ⇒ `os.Remove` 三个 `.db` 全成功），不是靠读内部状态。跨平台到 Linux 时这条断言会变弱（Linux 允许删已打开的文件）—— 但那个平台上的 `runServe` 返回 + 端口释放这两条仍在。
6. **`run()` 只有 `serve` 分支** ⇒ `gateway token create` / `gateway import` 现在会走 `run()` 的 `default` 分支，报「未知子命令」。这是**刻意的**（Task 3 / Task 4 各加一行），但**运维现在还不能用这两个子命令** —— 卡片落地前别对外宣称「一条命令能管令牌」。
7. **`-config` 的覆盖方向**已按硬约束实现（文件参数在前、命令行在后 ⇒ 命令行覆盖文件），但**没有专门的用例钉这一条**（brief 的用例表里没有这一格）。要钉的话，加一条「配置文件写 `-addr=A`、命令行写 `-addr=B` ⇒ 生效的是 B」即可 —— 我可以补，等协调方确认是否算越界。
8. **临时辅助物已清理**：变异副本 `D:\tmp\p48-mut`、驱动脚本 `D:\tmp\p48_mutate.py`、冒烟目录 `D:\tmp\smoke`、输出 `D:\tmp\p48_out.txt` 全部删除；**仓库里只多了那三个文件**（`git status` 干净，commit 只含这三条路径）。
