# P4-10 · Task 1 报告 —— `cmd/gateway/usage.go`（网关的用量查询命令）

- **状态**：完成（DONE_WITH_CONCERNS —— 顾虑见 §六，都是**行为层面的小事**，没有一条是缺陷）
- **分支 / worktree**：`feature+p2-imgapi-fingerprint-templates`（worktree `.claude/worktrees/feature+p2-imgapi-fingerprint-templates`）
- **commit**：见 §五（一次性提交 `cmd/gateway/usage.go` + `cmd/gateway/usage_test.go` + `cmd/gateway/main.go`）
- **一句话测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿（**26 个包**）；新增 **T50.1~T50.10 十条用例**全过；六条变异（P50-M1~M6）**锚点命中数全部 == 1**、变异后 **build rc=0 + vet rc=0**（无编译失败、无 panic）、`go test ./cmd/gateway/ -count=1` **rc=1** 且**红在指定用例上**、重新拷干净副本还原后**全绿**。

---

## 一、交付了什么

| 文件 | 动作 | 说明 |
|---|---|---|
| `cmd/gateway/usage.go` | **新建** | **逐字照抄**方案 §3.1 的参考实现（**一个字都没改**） |
| `cmd/gateway/usage_test.go` | **新建** | T50.1~T50.10 十条用例 + 夹具 |
| `cmd/gateway/main.go` | **改** | **恰好五处**，逐字照抄方案 §3.2 |

**没碰**：`internal/**`（一个字节都没动）、`cmd/gateway/main_test.go`、`cmd/gateway/token*.go`、`cmd/gateway/import*.go`、`cmd/gateway/worker*.go`、`config/gateway.example.conf`、`go.mod` / `go.sum`、卡片 `docs/orchestration/tasks/P4-10.md`、`docs/orchestration/status.json`、`docs/orchestration/README.md`。

⇒ **本卡是一张卡、一个 Task、一次提交** —— `usage.go` 依赖 `main.go` 里的 `options.apiKey` 与 `cmdUsage`，拆开的话中间那版编译不过。

### §3.1 逐字一致的证据

`cmd/gateway/usage.go` 是**用 `sed` 从方案 §3.1 的代码块里原样抽出来的**（不是手抄）：

```
$ sed -n '152,214p' docs/superpowers/plans/2026-12-03-p4-10-gateway-usage-query.md > cmd/gateway/usage.go
$ sha1sum cmd/gateway/usage.go
dff0dff615376b831896acdef8e404ee04ec86c9 *cmd/gateway/usage.go
```

⇒ **sha1 前缀 `dff0dff61537`** 与协调方实测记录（`dff0dff61537`）**完全一致** ⇒ §3.1 逐字照抄就是对的。

> ⚠️ 变异用的那份仓库外副本，第一次用 `git checkout-index` 导出时带了 **CRLF**（`core.autocrlf=true` 的 smudge）⇒ 多行锚点一个都没命中。**改用 `git -c core.autocrlf=false checkout-index` 重新导出**（LF）之后，六条锚点全部命中数 == 1。**不是代码问题，是导出方式问题**，记录在案以免下次再踩。

`usage.go` 的 import 只有 `context` / `errors` / `fmt` / `io` / `strings` / `internal/gateway` / `internal/token` ——
**没有 import `internal/usage`**（`sum` 的类型是推断出来的，import 了就是「导入未使用」的编译错误）；
**`runUsage(ctx, cmd, stdout)` 不收 `stderr`**（没有要往 stderr 写的东西）。

### `main.go` 的五处（`git diff` 实录，逐条对上 §3.2）

| # | 位置 | 改了什么 |
|---|---|---|
| ① | `const` 块（`cmd/gateway/main.go:45-49`） | 加 `cmdUsage = "usage"` |
| ② | `options` 结构体（`cmd/gateway/main.go:120-127`） | `// ---- token ----` 那一组后面加 `apiKey string` + 两行中文注释 |
| ③ | `registerFlags`（`cmd/gateway/main.go:286-291`） | 紧挨 `-name` / `-id` 加 `fs.StringVar(&o.apiKey, "apikey", "", ...)`，说明里写清「建议写 `-apikey=${NAME}` 走配置文件，别直接敲在命令行上（ps 看得见）」 |
| ④ | `parseCommand`（`cmd/gateway/main.go:205-210` 与 `236-241`） | 两处「子命令名单」各加一个 `cmdUsage`（缺子命令的提示 + 未知子命令的提示） |
| ⑤ | `run`（`cmd/gateway/main.go:309-314`）+ `printUsage`（`cmd/gateway/main.go:191-194`）+ 文件头用法清单（`cmd/gateway/main.go:7-10`） | `case cmdUsage: return runUsage(ctx, cmd, stdout)`；用法清单加一行；文件头加一行 |

⚠️ **没有给 `usage` 加二级动作**（L9）—— `parseCommand` 里摘二级动作的那一段仍然只对 `token` 生效。

---

## 二、T50.1~T50.10 —— 每条用什么断言钉住

> 全部**离线**：只碰 `t.TempDir()` 里的**真 SQLite 令牌库与用量库**（`internal/token` / `internal/usage` 的 SQLite 实现），**一个网络请求都没有**，更不会去 `chatgpt.com`。
> 全部**同步查询** ⇒ **没有 `time.Sleep`**，没有轮询助手。
> **凭据一律占位**：用例里出现的明文都是本地临时库里 `token.NewService` 造的假令牌；查不到令牌那条用的是 `placeholder-access-token`。

| 编号 | 用例函数 | 钉住的那一条断言 | 夹具 |
|---|---|---|---|
| **T50.1** | `TestUsageSummaryMatchesRecordedEvents` | 三个令牌 + 3 条用量（2 成功 Images=2/3，1 失败 Images=0、OK=false）⇒ `requests=3` / `successes=2` / `failures=1` / `images=5` | 真令牌库 + 真用量库 |
| **T50.2** | `TestUsageFindsRevokedToken` | `svc.Revoke` 之后**照样**查到 `requests=1` / `images=2`，**不是错误**（L3） | 同上 |
| **T50.3** | `TestUsageOutputLeaksNoCredential` | stdout **不含**明文 secret、**不含** `token.HashSecret(secret)`（L4） | 同上 |
| **T50.4** | `TestUsageUnknownTokenFailsWithoutEchoingSecret` | 库里没有的 secret ⇒ **报错**、文案含「查不到这个令牌」、**错误文本不含**那个 secret（L5）；再走一遍 `exitCode` ⇒ 退出码 **1** 且 stderr 也不含 secret | 空库 |
| **T50.5** | `TestUsageRequiresAPIKey` | 不给 `-apikey` ⇒ **报错**，文案含「需要 -apikey」（L2） | 空库 |
| **T50.6** | `TestUsageWithoutEventsReturnsZero` | 令牌存在但一条用量没有 ⇒ **不报错**，四个数字全 **0**（L7） | 只有令牌库 |
| **T50.7** | `TestUsageFailsWhenUsageDBUnopenable` | `-usage-db` 指到**不存在的目录**下 ⇒ **报错**（不是 panic、不是静默 0），错误里不含 secret | 无 |
| **T50.8** | `TestUsageSubcommandIsWiredIntoRun` | **过 `parseCommand` + `run`**：子命令名 == `usage`、`-apikey` / `-tokens-db` / `-usage-db` 都接进了 `options`、`run` **不返回错误**（子命令接进 `run`） | 真令牌库 |
| **T50.9** | `TestUsageOutputHasExactlyFourLines` | stdout **恰好四行**，行首依次 `requests: ` / `successes: ` / `failures: ` / `images: `（L4） | 真令牌库 + 真用量库 |
| **T50.10** | `TestUsageCountsImagesNotRequests` | 一条 `Images=3` 的成功记录 ⇒ `images=3` **且** `requests=1`（L8：消耗额是张数，不是请求数） | 同上 |

### 夹具（写在 `usage_test.go` 里）

- `usageDBPath(t)` —— 用量库路径（`t.TempDir()` 里的真文件）。
- `runUsageCmd(t, tokensDB, usageDB, args...)` —— **过 `parseCommand` + `run`**（照 `token_test.go` 里 `runTokenCmd` 的套路）。
- `openUsageStoreForTest(t, path)` —— 复用 `main.go` 里已有的 `openUsageStore`（不重抄一份 DSN 拼装）。
- `createTestToken(t, svc)` —— 复用 `token_test.go` 里已有的 `openTokenSvc`（`token.NewService`）⇒ 拿到**明文** secret。
- `recordUsage(t, st, subject, images, ok)` —— 用 `usage.SQLiteStore.Record` 落记录，**主体是令牌 id**（网关记账时的主体就是令牌 id，见 `internal/gateway/usage.go` 的 `usageSubject`）。
- ⚠️ **复用了 `token_test.go` 里已有的 `fieldOf` 辅助**（同一个 package `main`）⇒ **没有重抄一份**。

---

## 三、变异自证（P50-M1 ~ P50-M6）

### 怎么做

- 干净副本：`git -c core.autocrlf=false checkout-index -a --prefix=D:/tmp/p410-base/`（导出**索引** = 本卡的最终代码）。
- 每条变异**都在新拷一份的副本上做**（`shutil.copytree`）⇒ **还原靠重新拷一份干净的**，**没有用 `git checkout --` / `git restore`**。
- 跑测试前**剥掉了 `OPENAI_*` 环境变量**（`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID`）。
- 临时脚本与副本在 `D:/tmp` 下，**用完即删、不提交**。

### 证据

| # | 锚点（字面、唯一） | 命中数 | build rc | vet rc | test rc | **红在哪个用例上**（主钉） | 连带红 | panic / 编译失败 | 还原后 |
|---|---|---|---|---|---|---|---|---|---|
| **P50-M1** | `q.SummaryBySecret(ctx, secret)` | **1** | **0** | **0** | **1** | **T50.1** `TestUsageSummaryMatchesRecordedEvents` | T50.2 / T50.4 / T50.10 | 无 / 无 | **rc=0 全绿** |
| **P50-M2** | `q, err := gateway.NewUsageQuerier(usageStore, tokenStore)` | **1** | **0** | **0** | **1** | **T50.2** `TestUsageFindsRevokedToken` | 无 | 无 / 无 | **rc=0 全绿** |
| **P50-M3** | `fmt.Fprintf(stdout, "images: %d\n", sum.Images)` | **1** | **0** | **0** | **1** | **T50.10** `TestUsageCountsImagesNotRequests` | T50.1 / T50.2 | 无 / 无 | **rc=0 全绿** |
| **P50-M4** | `if secret == "" {`（连同那三行整块） | **1** | **0** | **0** | **1** | **T50.5** `TestUsageRequiresAPIKey` | 无 | 无 / 无 | **rc=0 全绿** |
| **P50-M5** | `fmt.Fprintf(stdout, "requests: %d\n", sum.Requests)` | **1** | **0** | **0** | **1** | **T50.3** `TestUsageOutputLeaksNoCredential` | T50.9 | 无 / 无 | **rc=0 全绿** |
| **P50-M6** | `case cmdUsage:`（连同那两行） | **1** | **0** | **0** | **1** | **T50.8** `TestUsageSubcommandIsWiredIntoRun` | 另 8 条（整个子命令没接进 `run` ⇒ 全部走「未知子命令」） | 无 / 无 | **rc=0 全绿** |

- **六条的锚点命中数全部 == 1**（命中数不等就当场中止 —— 实际跑下来六条都 == 1）。
- 六条的 `go build ./...` 与 `go vet ./...` **全部 rc=0** ⇒ **没有编译失败、没有未使用变量、没有 panic** ⇒ **不是假红**。
- 六条的 `go test ./cmd/gateway/ -count=1` **全部 rc=1** ⇒ 用例真的红。
- 六条都**红在指定的那条用例上**；连带红别的用例在方案 §6.2 里是允许的（只有主钉用例必须红）。
- 每条变异后**重新从 base 拷一份干净的**再跑 ⇒ `go test ./cmd/gateway/ -count=1` **rc=0**。

---

## 四、全仓验收（真实输出）

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./...
build rc=0

$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go vet ./...
vet rc=0

$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
ok  	gptrgtry/cmd/gateway	4.839s
ok  	gptrgtry/cmd/regtest	0.750s
ok  	gptrgtry/internal/auth	0.307s
ok  	gptrgtry/internal/browserfp	0.694s
ok  	gptrgtry/internal/cliconf	0.725s
ok  	gptrgtry/internal/fingerprint	0.706s
ok  	gptrgtry/internal/gateway	0.489s
ok  	gptrgtry/internal/httpclient	0.924s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.851s
ok  	gptrgtry/internal/mailbox	2.244s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.679s
ok  	gptrgtry/internal/pool	5.396s
ok  	gptrgtry/internal/pool/authrefresh	0.268s
ok  	gptrgtry/internal/pool/errmap	0.707s
ok  	gptrgtry/internal/pool/imgquota	0.255s
ok  	gptrgtry/internal/pool/sqlite	3.161s
ok  	gptrgtry/internal/prooftoken	0.864s
ok  	gptrgtry/internal/proxy	0.266s
ok  	gptrgtry/internal/register	0.346s
ok  	gptrgtry/internal/sentinel	0.385s
ok  	gptrgtry/internal/so	0.675s
ok  	gptrgtry/internal/token	1.383s
ok  	gptrgtry/internal/totp	0.633s
ok  	gptrgtry/internal/turnstile	1.026s
ok  	gptrgtry/internal/usage	1.400s
ok  	gptrgtry/internal/util	1.100s
test rc=0
```

**26 个包 `ok`**（另 2 个 `[no test files]`），**0 个 FAIL**。

### 索引版 gofmt（`gofmt -l` 对 CRLF 工作区会误报 ⇒ 看索引）

```bash
$ git add -- cmd/gateway/usage.go cmd/gateway/usage_test.go cmd/gateway/main.go
$ git show :cmd/gateway/usage.go     | gofmt -d
$ git show :cmd/gateway/usage_test.go | gofmt -d
$ git show :cmd/gateway/main.go       | gofmt -d
```

**三处输出全为空** ⇒ 索引里的三个文件格式干净。（没有对全仓库跑 `gofmt -w`。）

---

## 五、提交

- **一次提交**（显式 pathspec，**没有** `git add -A` / `git add .`）：
  ```
  git add -- cmd/gateway/usage.go cmd/gateway/usage_test.go cmd/gateway/main.go
  git commit -m "feat(gateway): usage 子命令(按对外访问令牌查历史用量)" -- \
      cmd/gateway/usage.go cmd/gateway/usage_test.go cmd/gateway/main.go
  ```
- 报告 `docs/orchestration/reports/P4-10-task1-report.md` **一并提交**（显式 pathspec）。
- ⚠️ **`docs/orchestration/tasks/P4-10.md` 的改动是协调方做的**（工作区里本来就有 `M`），**我没有碰它**，也没有把它带进提交。

---

## 六、自查结论与顾虑

### 自查结论（逐条对着硬约束）

| 约束 | 结论 |
|---|---|
| 真实凭据只走环境变量 / 命令行参数 | ✅ 代码、测试、文档、提交里**没有**真实邮箱 / 密码 / token / TOTP 密钥 / 代理口令；测试里只有 `placeholder-access-token` 与本地临时造的假令牌 |
| 测试全部离线 | ✅ 只碰 `t.TempDir()` 里的真 SQLite；**零网络请求**；没有任何测试访问 `chatgpt.com` 或别的真实域名 |
| 错误信息里不回显凭据 | ✅ 查不到令牌 ⇒ 固定文案「查不到这个令牌」；错误文本、stderr、stdout **都不含** secret / 哈希 |
| `usage.go` 不许 import `internal/usage` | ✅ import 只有 7 个（`context`/`errors`/`fmt`/`io`/`strings`/`gateway`/`token`） |
| `runUsage` 不收 `stderr` | ✅ 签名是 `runUsage(ctx context.Context, cmd *command, stdout io.Writer) error` |
| `usage` 没有二级动作 | ✅ `parseCommand` 里摘二级动作的那段仍然只对 `cmdToken` 生效 |
| 不许改清单 | ✅ `internal/**`、`main_test.go`、`token*.go`、`import*.go`、`worker*.go`、`config/gateway.example.conf`、`go.mod`/`go.sum` **一个字节都没动**（`git diff --stat` 只有三个文件） |
| 新测试全放 `usage_test.go` | ✅ T50.1~T50.10 全在 `cmd/gateway/usage_test.go` |
| 不实现手机短信验证码 | ✅ 没碰 |
| 临时辅助工具用完即删、不提交 | ✅ 变异脚本与副本都在 `D:/tmp`，**已删**，不在仓库里 |
| 跑测试前剥掉 `OPENAI_*` | ✅ 每一条 build / vet / test 都是 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID` |
| 显式 pathspec 提交 | ✅ |
| 不许 `git checkout --` / `git restore` | ✅ 变异还原靠**重新拷一份干净的副本** |

### 顾虑（**都是小事，不是缺陷**；但直说，不粉饰）

1. **「只读」命令仍会创建两个空的库文件。** `usage.OpenSQLite` / `token.OpenSQLite` 都是「没有就建」⇒ 在一个空目录里跑 `gateway usage -apikey=…` 会**留下 `tokens.db` / `usage.db` 两个空库**（还有 WAL 副文件）。命令本身不写任何业务数据（`Summary` / `GetByHash` 都是读），但**「只读」的语义在文件系统层面不完全成立**。
   - 要不要改成「库文件不存在 ⇒ 直接报『查不到这个令牌』」，留给协调方拍板 —— **本卡没改**（会碰 `openUsageStore` / `openTokenStore`，属 P4-8 地盘）。
2. **`-apikey` 落在共享开关表上 ⇒ 别的子命令也会认它。** `registerFlags` 是**一张表**（L22），所以 `gateway serve -apikey=xxx` 也会被接受（**静默忽略**，不是错误）。这是既有开关表的性质，**不是本卡引入的**；`-name` / `-id` 早就这样。真要拦，得改 `parseCommand` 的分命令校验 —— **本卡没碰**（会扩大改动面）。
3. **M1 / M3 / M6 会连带红多条用例。** 这是方案 §6.2 明确允许的（「连带红别的用例可以，但主钉用例必须红」）—— 但它意味着**这些用例之间有耦合**：M1（用明文 secret 当主体）会让 T50.4 也红，因为 `SummaryBySubject` 根本不返回 `ErrNotFound`。这不算问题，只是**用例不是完全正交的**。
4. **`-apikey` 的明文会出现在 `ps` 里**（命令行参数的固有性质）。本卡的缓解只有两条：**开关说明里写清**「建议写 `-apikey=${NAME}` 走配置文件」，以及 `internal/cliconf` 已经支持的 `${NAME}` 展开（**这不是本卡实现的，是 P0-5 的既有能力**）。真要根治得靠文件描述符 / 环境变量读值，**不在本卡范围**。
5. **用量主体只有令牌 id 一种。** 网关在 `-require-token=false` 时按 `ip:<地址>` 归集用量 —— 那部分用量**本命令查不到**（`SummaryBySecret` 只能按令牌）。方案 §1.3 已明写「不按 IP 主体查」，这里只是提醒运维：**这条命令只覆盖带令牌的流量**。

### 下游义务（方案 §七）

- **P4-11（运维手册）**：新增了 `gateway [-config path] usage -apikey <明文 apikey>` ⇒ 手册要写它（怎么用、`${NAME}` 怎么配、四个数字各是什么口径）。
- **P5-4（远程管理面）**：远程查询端点归它；本卡只做本地命令。
- **X-4（整枝评审）**：本卡产生的 Minor 交给它做合并前 triage。
- ✅ **P4-6 的下游义务已销** —— `internal/gateway.UsageQuerier` 终于有调用点了。
