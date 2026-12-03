# P4-8 · Task 4 报告 —— `cmd/gateway` 的 `import`（账号导入）

- **状态**：完成
- **分支 / worktree**：`feature+p2-imgapi-fingerprint-templates`
- **commit**：`8c9abc5c1e6100117773f16cbb1b781e9d4241b0`
- **一句话测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿（26 个包；`cmd/gateway` 新增 6 条用例全过，Task 2 / Task 3 的既有用例一条没改、也没红）；P48-M10 真红在 **T48.28** 一条上、锚点命中数 = 1、无编译失败、无 panic、还原后全绿。

---

## 一、三个交付物各做了什么

| 文件 | 动作 | 说明 |
|---|---|---|
| `cmd/gateway/import.go` | **新建** | **逐字照抄** brief §二 的参考实现（`runImport`），一个字都没改 |
| `cmd/gateway/import_test.go` | **新建** | T48.23~T48.28 六条用例 + 七个辅助（自己写） |
| `cmd/gateway/main.go` | **改** | **只加了两行** + **只改了 `run()` 上方那段注释**（brief §一 明确允许的那一处） |

### 1. `cmd/gateway/main.go` —— 加了两行 + 改了一段注释

```diff
@@ -258,18 +258,17 @@ func registerFlags(fs *flag.FlagSet, o *options) {
 
 // run 按子命令分发。
 //
-// ⚠️ **Task 2 只装 `serve` 分支** —— `token` / `import` 的分支分别由
-// **Task 3** / **Task 4** 往这个 switch 里**各加一行**:
-// Task 3 加 `case cmdToken: return runToken(ctx, cmd, stdout, stderr)`;
-// Task 4 加 `case cmdImport: return runImport(ctx, cmd, stdout, stderr)`。
-// ⚠️ **这样每个 Task 单独交付时都编译得过** ——
-// 三个分支一次写齐的话,Task 2 会引用还不存在的 `runToken` / `runImport` ⇒ 编译不过。
+// ⚠️ **三个分支一次写齐** —— `serve` / `token` / `import`:
+// `serve` 起网关,`token` 管对外访问令牌,`import` 把一批账号灌进账号池。
+// ⚠️ **各分支的实现在各自的文件里** —— runServe / runToken / runImport。
 func run(ctx context.Context, cmd *command, stdout, stderr io.Writer) error {
 	switch cmd.name {
 	case cmdServe:
 		return runServe(ctx, cmd.opts, stdout, stderr)
 	case cmdToken:
 		return runToken(ctx, cmd, stdout, stderr)
+	case cmdImport:
+		return runImport(ctx, cmd, stdout, stderr)
 	default:
 		return fmt.Errorf("未知子命令 %q", cmd.name)
 	}
 }
```

- **代码**只多了 `case cmdImport:` 那两行，加在 `case cmdToken:` 之后、`default:` 之前；
- **注释**那一段是 brief §一 明确允许改的那一处（Task 3 之后它字面上已经过时，还在说「只装 serve 分支」）；
- `run()` 之外的 `main.go` 一个字都没动（`git diff --cached HEAD -- cmd/gateway/main.go` 的全部内容就是上面这一块）。

### 2. `cmd/gateway/import.go` —— 账号导入

**逐字照抄** brief §二 的参考实现，行为如下：

| 步骤 | 做什么 | 关键约束 |
|---|---|---|
| ① | `importFile` 为空 ⇒ `errors.New("import 需要 -file")` | 参数校验在开库之前 |
| ② | `openPoolStore(cmd.opts.accountsDB)` 开账号库，`defer store.Close()` | **复用 Task 2 的 `openPoolStore`**（没有另写一份开库代码） |
| ③ | 给了 `-proxy-sticky` ⇒ `proxy.NewEmailAllocator(proxy.StickyConfig{...})`；没给 ⇒ `alloc` 留空（`nil`） | 没给分配器时，**记录里必须自带 `proxy_url`**，否则导入器给出一句清楚的报错 |
| ④ | `os.Open(cmd.opts.importFile)` **只从路径读** | **文件本身不入库**；打开失败 ⇒ `打开导入文件: %w` |
| ⑤ | `pool.NewImporter(store, alloc, pool.ImportOptions{})` ⇒ `imp.Import(ctx, f)` | **整批一个事务**由 `internal/pool` 保证 |
| ⑥ | 成功 ⇒ stdout 打一行 `已导入账号数: N` | 失败 ⇒ 错误原样上抛（**不回显文件内容、不回显邮箱**） |

### 3. `cmd/gateway/import_test.go` —— 六条用例

- **全部离线**：只碰 `t.TempDir()` 里的真 SQLite 账号库与临时 JSONL，**一个网络请求都没有**（`proxy.NewEmailAllocator` 与 `proxy.AccountForEmail` 都是纯计算）；
- **导入文件写在 `t.TempDir()` 里**（`writeImportFile`）⇒ **绝不入库**，`t.TempDir()` 结束时会自己删；
- **开关走真的 `parseCommand`**（`runImportCmd`）⇒ 「`-file` 没给」那条不会绕过 `registerFlags`；
- **JSON 字段名逐字写死**（`rec` / `kv` / `kvInt` 三个小helper手拼 JSON，**不借 `pool.ImportRecord` 的 JSON 标签**）⇒ 字段名改了测试会红；
- **凭据一律占位**（`alice@example.invalid` / `placeholder-access-alice` / `http://127.0.0.1:18081`），**没有真实邮箱、token、口令**。

---

## 二、T48.23 ~ T48.28 的断言要点

| 编号 | 用例（函数名） | 断言什么 |
|---|---|---|
| T48.23 | `TestImportWritesFreshAccountsWithDistinctSessionIDs` | ① 导入 3 条**不报错**、**stderr 为空**；② stdout 含 `已导入账号数: 3`；③ **库里正好 3 个账号**（`ListAccounts` 的长度 == 3）；④ 每个号的 `Status == pool.StatusFresh`；⑤ 每个号的 `DeviceID` **非空**；⑥ 每个号的 `SessionID` **非空**；⑦ 每个号的 **`SessionID != DeviceID`**（硬约束 P3-2/D3）；⑧ 三个邮箱都在库里；⑨ **凭据真的落库**（alice 的 `AccessToken == placeholder-access-alice`） |
| T48.24 | `TestImportErrorTextHasLineNumberButNoCredentials`（两个子用例） | **① 缺邮箱**：导入报错；错误文本**含行号 `第 2 条`**；**逐字节查**不含 `alice@example.invalid`、不含 `placeholder-access-alice`、不含 `placeholder-access-nomail`、不含 `placeholder-refresh-nomail`（**别的记录的邮箱与 token 也不许漏进来**）。**② 指纹模板不存在**：导入报错；错误文本**含行号 `第 2 条`**、**含那个不存在的模板 id**；**逐字节查**不含 `alice@example.invalid` 与 `bob@example.invalid` |
| T48.25 | `TestImportKeepsRecordProxyURLVerbatim` | ① 记录自带 `proxy_url` 且**没给** `-proxy-sticky` ⇒ 导入**成功**（不需要分配器）；② 库里**正好 1 个账号**；③ 库里的 `ProxyURL` 与文件里**逐字相同**（`http://127.0.0.1:18081`，一字节不差） |
| T48.26 | `TestImportAllocatesStickyIdentityPerEmail` | ① 给了 `-proxy-sticky=http://127.0.0.1:2260` 且记录**没写** `proxy_url` ⇒ 导入**成功**；② 库里**正好 1 个账号**；③ 库里的 `ProxyIdentity == proxy.AccountForEmail("carol@example.invalid")`（**用线上真值算，不写死常量**）；④ 库里的 `ProxyURL` 非空；⑤ 库里的 `ProxyURL` **含那个身份串**（身份确实进了代理认证 ⇒ 「身份决定出口」这条接上了） |
| T48.27 | `TestImportWithoutProxyBindingReportsLineNumber` | ① 记录没写 `proxy_url` 且**没给** `-proxy-sticky` ⇒ 导入**报错**；② 错误文本**含行号 `第 2 条`**；③ 错误文本含「**没有代理绑定**」；④ 错误文本**不含邮箱** `bob@example.invalid` |
| T48.28 | `TestImportRollsBackWholeBatchOnDuplicateEmail` | ① 第 2 条邮箱与第 1 条重复 ⇒ 导入**报错**；② 错误文本**含行号 `第 2 条`**；③ ⚠️ **整批回滚**：导入失败后 `ListAccounts` 的长度 **== 0** —— **第 1 条也不在库里**（只查「库里没有第 2 条」不够：半批状态也满足那一条 ⇒ 恒真） |

> **说明（与 brief §三 的一处对齐）**：「回滚」这条断言**只放在 T48.28**（brief 把它明确划给 T48.28）。最初我还在 T48.24 / T48.27 里各加了一条「失败后库里是空的」——那两条会让 P48-M10 **连带红在 T48.24 上**，与「红在指定用例上」的证据要求冲突，已删掉；回滚语义由 T48.28 独占断言。

---

## 三、变异自证 —— P48-M10「导入不是一个事务」

| 项 | 结果 |
|---|---|
| **做法** | **仓库外副本**：`D:/tmp/p4-8-m10`（`cp -r cmd internal go.mod go.sum`）。**工作区全程没有放改坏的代码** |
| **锚点** | `cmd/gateway/import.go` 里的 `imp := pool.NewImporter(store, alloc, pool.ImportOptions{})` |
| **锚点命中数（变异前）** | **1**（`grep -c` ⇒ `1`，第 48 行） |
| **锚点命中数（变异后）** | **0** —— 那行 `imp := …` **随改动一起删掉了**（不删 ⇒ `declared and not used` ⇒ **编译失败** ⇒ 假红） |
| **怎么改坏的** | 绕开 `pool.Importer.Import`，**逐条自己写**：自己解析 JSONL、自己算模板 id / 设备 id / 会话 id / 代理绑定，然后**每条各自 `store.InsertAccount`**（各自自动提交）⇒ **整批不再是一个事务**。错误文案（行号、无邮箱）刻意保持不变，所以这条变异**只**动事务语义，不动别的 |
| **有无编译失败** | **无**：`go build ./...` **rc=0**、`go vet ./...` **rc=0** |
| **有无 panic** | **无** |
| **rc** | `go test ./cmd/gateway/ -count=1` ⇒ **rc=1**（FAIL） |
| **红在哪个用例** | **恰好 T48.28 一条**：`TestImportRollsBackWholeBatchOnDuplicateEmail`（连带红：**无** —— 全仓 `go test ./...` 只红这一条） |
| **还原** | **重新拷一份**（`rm -rf` 后重新 `cp -r`，**没用 `git checkout --`**）⇒ 锚点命中数回到 **1** ⇒ `go build` / `go vet` / `go test ./...` **全绿，rc=0** |
| **临时副本** | 证据取完**已删除**（`rm -rf D:/tmp/p4-8-m10`），**不入库** |

### 变异下的失败输出（逐字）

```
=== RUN   TestImportRollsBackWholeBatchOnDuplicateEmail
    import_test.go:391: 全批回滚后库里还有 1 个账号,想要 0 个: [{ID:1 Email:alice@example.invalid
    AccessToken: RefreshToken: Status:fresh ... DeviceID:ad03523b-4d0d-4327-adbc-71c32cb0d21d
    SessionID:513dbc91-d483-469e-a92f-69cbe038481a ... ProxyURL:http://127.0.0.1:18081 ...}]
--- FAIL: TestImportRollsBackWholeBatchOnDuplicateEmail (0.08s)
FAIL
FAIL	gptrgtry/cmd/gateway	0.759s
FAIL
rc=1
```

⇒ 变异下**第 1 条被留在了库里**（半批状态）⇒ T48.28 的「整批回滚」断言抓住了它。

### 变异下的其余用例（全部照旧通过 ⇒ 没有连带红）

```
--- PASS: TestImportWritesFreshAccountsWithDistinctSessionIDs (0.09s)
--- PASS: TestImportErrorTextHasLineNumberButNoCredentials (0.15s)
    --- PASS: TestImportErrorTextHasLineNumberButNoCredentials/缺邮箱 (0.07s)
    --- PASS: TestImportErrorTextHasLineNumberButNoCredentials/指纹模板不存在 (0.07s)
--- PASS: TestImportKeepsRecordProxyURLVerbatim (0.08s)
--- PASS: TestImportAllocatesStickyIdentityPerEmail (0.06s)
--- PASS: TestImportWithoutProxyBindingReportsLineNumber (0.05s)
--- FAIL: TestImportRollsBackWholeBatchOnDuplicateEmail (0.08s)
```

---

## 四、验收命令的真实输出

### 6.1 基线（动手之前）

```
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```

⇒ **全绿**（26 个包，`ok` / `? no test files` 全是 ok）—— 确认了 `OPENAI_*` 环境变量被剥掉（不剥的话 `go test` 会真去 `auth.openai.com` 换 token）。

### 6.2 完工

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID go build ./...
build OK
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID go vet ./...
vet OK
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID go test ./... -count=1
ok  	gptrgtry/cmd/gateway	1.819s
ok  	gptrgtry/cmd/regtest	0.828s
ok  	gptrgtry/internal/auth	0.318s
ok  	gptrgtry/internal/browserfp	0.707s
ok  	gptrgtry/internal/cliconf	0.744s
ok  	gptrgtry/internal/fingerprint	0.707s
ok  	gptrgtry/internal/gateway	0.608s
ok  	gptrgtry/internal/httpclient	0.932s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.837s
ok  	gptrgtry/internal/mailbox	2.085s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.715s
ok  	gptrgtry/internal/pool	4.979s
ok  	gptrgtry/internal/pool/authrefresh	0.263s
ok  	gptrgtry/internal/pool/errmap	0.661s
ok  	gptrgtry/internal/pool/imgquota	0.268s
ok  	gptrgtry/internal/pool/sqlite	3.000s
ok  	gptrgtry/internal/prooftoken	0.795s
ok  	gptrgtry/internal/proxy	0.247s
ok  	gptrgtry/internal/register	0.332s
ok  	gptrgtry/internal/sentinel	0.402s
ok  	gptrgtry/internal/so	0.591s
ok  	gptrgtry/internal/token	1.137s
ok  	gptrgtry/internal/totp	0.538s
ok  	gptrgtry/internal/turnstile	0.785s
ok  	gptrgtry/internal/usage	1.171s
ok  	gptrgtry/internal/util	0.840s
test rc=0
```

### 6.3 索引版 gofmt（三个文件都要为空）

```
$ for f in cmd/gateway/import.go cmd/gateway/import_test.go cmd/gateway/main.go; do
    git show ":$f" | gofmt -d
  done
--- cmd/gateway/import.go ---
--- cmd/gateway/import_test.go ---
--- cmd/gateway/main.go ---
=== gofmt 全部为空 = 干净 ===
```

⚠️ `core.autocrlf=true` ⇒ **只看索引版**（工作区是 CRLF，索引是 LF）；**没有对全仓库跑 `gofmt -w`**。

### 6.4 本 Task 的目标测试

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./cmd/gateway/ -count=1 -v -run 'Import'
=== RUN   TestImportWritesFreshAccountsWithDistinctSessionIDs
--- PASS: TestImportWritesFreshAccountsWithDistinctSessionIDs (0.07s)
=== RUN   TestImportErrorTextHasLineNumberButNoCredentials
=== RUN   TestImportErrorTextHasLineNumberButNoCredentials/缺邮箱
=== RUN   TestImportErrorTextHasLineNumberButNoCredentials/指纹模板不存在
--- PASS: TestImportErrorTextHasLineNumberButNoCredentials (0.13s)
    --- PASS: TestImportErrorTextHasLineNumberButNoCredentials/缺邮箱 (0.06s)
    --- PASS: TestImportErrorTextHasLineNumberButNoCredentials/指纹模板不存在 (0.07s)
=== RUN   TestImportKeepsRecordProxyURLVerbatim
--- PASS: TestImportKeepsRecordProxyURLVerbatim (0.07s)
=== RUN   TestImportAllocatesStickyIdentityPerEmail
--- PASS: TestImportAllocatesStickyIdentityPerEmail (0.06s)
=== RUN   TestImportWithoutProxyBindingReportsLineNumber
--- PASS: TestImportWithoutProxyBindingReportsLineNumber (0.05s)
=== RUN   TestImportRollsBackWholeBatchOnDuplicateEmail
--- PASS: TestImportRollsBackWholeBatchOnDuplicateEmail (0.06s)
PASS
ok  	gptrgtry/cmd/gateway	0.685s
rc=0
```

### 提交

```
$ git add -- cmd/gateway/import.go cmd/gateway/import_test.go cmd/gateway/main.go
$ git commit -m "feat(gateway): cmd/gateway 的 import —— 账号批量导入(一个事务)" -- \
    cmd/gateway/import.go cmd/gateway/import_test.go cmd/gateway/main.go
[worktree-feature+p2-imgapi-fingerprint-templates 8c9abc5] feat(gateway): cmd/gateway 的 import —— 账号批量导入(一个事务)
 3 files changed, 453 insertions(+), 6 deletions(-)
```

**显式 pathspec，没有 `git add -A`**。提交后 `git status --short` 为空（无残留、无漏进来的凭据文件 / 库文件）。

---

## 五、约束自查

| 约束 | 怎么落实的 |
|---|---|
| 真实凭据只走环境变量 / 命令行参数 | 代码、测试、报告里**没有真实邮箱、密码、token、TOTP 密钥、代理口令**；测试一律占位值（`alice@example.invalid` / `placeholder-*` / `http://127.0.0.1:18081`） |
| 测试全部离线 | 只碰 `t.TempDir()` 里的本地 SQLite 与 JSONL；`proxy.NewEmailAllocator` / `proxy.AccountForEmail` 是纯计算 ⇒ **零网络请求** |
| 导入文件不入库 | `writeImportFile` 一律写 `t.TempDir()`；仓库里**没有**任何 `.jsonl` / `.db` 残留（`git status --untracked-files=all` 已核） |
| 错误信息里不回显凭据 | 导入器自产的错误只有行号 / 模板 id；T48.24 / T48.27 **逐字节**查过错误文本里没有邮箱 |
| 注释与文档用中文 | 新增代码的注释全中文、说「为什么」；代码标识符用英文 |
| 不许改卡片状态 | `docs/orchestration/**` 一个字没动（状态由协调方统一改写） |
| 临时辅助工具用完即删 | 变异副本 `D:/tmp/p4-8-m10` 已在取完证据后 `rm -rf` 删掉 |
| 交付物只有三个文件 | `cmd/gateway/import.go`（新）、`cmd/gateway/import_test.go`（新）、`cmd/gateway/main.go`（改两行 + 一段注释）；`internal/**` 一个字没动，`go.mod` / `go.sum` 没动 |

---

## 六、顾虑

1. **`import.go` 顶上的注释被 Go 当成了 `package main` 的包注释**（`// cmd/gateway/import.go —— 账号导入。` 紧挨着 `package main`）。`main.go` 那边也有一个包注释 ⇒ 一个包里有两段包注释。**go build / go vet / gofmt 全绿**（`gofmt` 不管这事、`vet` 也不查），只是 `go doc` 的输出会取 `main.go` 那一段。因为 brief 要求「逐字照抄」，我**没有动它**；如果协调方介意，加一个空行把它降级成普通注释即可（不影响任何行为）。
2. **`import` 子命令的用法提示已经就位**（`main.go` 的包注释与 `printUsage` 里早就有 `gateway [-config path] import -file accounts.jsonl`），但**没有「导入文件长什么样」的运维文档** —— 本 Task 的允许清单只有三个文件，`docs/` 不在其中，所以**没写**。运维要照着某个格式导出账号时，现在只能看 `internal/pool.ImportRecord` 的字段。建议下一张卡补一段操作手册（字段表 + 一个示例文件，**示例里必须是占位凭据**）。
3. **`-proxy-sticky` 的代理口令（`-proxy-token`）会进进程命令行** ⇒ 会被 `ps` 看到。这是 Task 2 传下来的既有设计（`registerFlags` 里就有这个开关），**本 Task 没有改动**，只是提醒：走粘性网关时，口令最好走配置文件里的 `${NAME}` 引用而不是命令行。
4. **T48.28 用的「邮箱重复」是数据库 UNIQUE 约束兜住的**（`accounts.email` UNIQUE ⇒ `pool.ErrEmailExists`）—— 它同时也是**批内**重复：导入器自己的 `checkBatchDuplicates` 只查设备 id / 会话 id，**不查邮箱**（邮箱重复交给数据库约束）。所以这条用例证明的是「整批回滚」，**不是**「批内邮箱重复被提前拦下」—— 后者是 `internal/pool` 的行为，不在本 Task 的允许清单里。
5. **`pool.ImportOptions{}` 用的是零值** ⇒ 设备 id / 会话 id 由 `util.NewUUID()` 生成、指纹模板按批次内序号轮询。**轮询是「按条」而不是「按行」的**（`tpls[idx%len(tpls)]`，`idx` 是**解析出来的记录序号**，空行不算）—— 这一点在 brief 的事实表里没写清楚，测试里也没有断言它（断言了就会把 `internal/pool` 的实现细节钉死在 `cmd/gateway` 的测试里）。若将来模板库或轮询口径变了，本卡的用例不会红。
