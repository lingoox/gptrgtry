# P4-8 · Task 3 报告 —— `cmd/gateway` 的 `token` 管理面

- **状态**：完成
- **分支 / worktree**：`feature+p2-imgapi-fingerprint-templates`
- **一句话测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿（26 个包；`cmd/gateway` 新增 5 条用例全过，Task 2 的既有用例一条没改、也没红）；三条变异全部真红、锚点命中数 = 1、无编译失败、无 panic、还原后全绿。

---

## 一、三个交付物各做了什么

| 文件 | 动作 | 说明 |
|---|---|---|
| `cmd/gateway/token.go` | **新建** | **逐字照抄** brief §二 的参考实现（`runToken` / `tokenCreate` / `tokenList` / `tokenRevoke`），一个字都没改 |
| `cmd/gateway/token_test.go` | **新建** | T48.18~T48.22 五条用例 + 五个辅助（自己写） |
| `cmd/gateway/main.go` | **改** | **只加了两行**（`git diff --cached` 的全部内容） |

### 1. `cmd/gateway/main.go` —— 只加了两行

```diff
@@ -268,6 +268,8 @@ func run(ctx context.Context, cmd *command, stdout, stderr io.Writer) error {
 	switch cmd.name {
 	case cmdServe:
 		return runServe(ctx, cmd.opts, stdout, stderr)
+	case cmdToken:
+		return runToken(ctx, cmd, stdout, stderr)
 	default:
 		return fmt.Errorf("未知子命令 %q", cmd.name)
 	}
```

加在 `case cmdServe:` 之后、`default:` 之前；**其余一个字都没动**（`run()` 上方那段「Task 2 只装 `serve` 分支 / Task 3 加 `case cmdToken:`」的注释是 Task 2 的原文，按 brief 的硬约束**保持原样**，它描述的正是本次要做的事）。

### 2. `cmd/gateway/token.go` —— 令牌管理面

照抄 brief §二 的四个函数：

| 函数 | 做什么 | 关键约束（注释里已写明） |
|---|---|---|
| `runToken` | 开令牌库（复用 Task 2 的 `openTokenStore`）⇒ 造 `token.Service` ⇒ 按二级动作分发 | 三个动作**都走 `token.Service`**，不许直接调 `token.Store`（L2）—— 绕过 Service 就绕过了「明文只返回一次」 |
| `tokenCreate` | 校验 `-name` 非空 ⇒ `svc.Create` ⇒ 打 `id:` / `secret:` / `created_at:` 三行到 **stdout** | **明文只在这里出现一次**(L3)；**输出里不含哈希**(L4) |
| `tokenList` | `svc.List` ⇒ 每行四列 `ID \t 名字 \t 创建时刻 \t 状态` | 状态 = `有效` 或 `已吊销 <RFC3339>`；**绝不整体打印 `token.Token`**（`%+v` 会带出 `SecretHash`） |
| `tokenRevoke` | 校验 `-id` 非空 ⇒ `svc.Revoke` ⇒ 打 `已吊销: <id>` | 吊销是即时的 —— 之后 `Resolve` 返回 `token.ErrRevoked` |

### 3. `cmd/gateway/token_test.go` —— 五条用例

- **全部离线**：只碰本地临时目录里的真 SQLite 令牌库（`t.TempDir()`），一个网络请求都没有；
- **真 DSN**：走 `dsnWithPath(token.DefaultDSN, 路径)` ⇒ 与生产同一套查询参数；
- **开关走真的 `parseCommand`** ⇒ 「`-name` / `-id` 没给」那两条不会绕过 `registerFlags`；
- **凭据一律占位**（名字 `ops` / `ci`；secret 由 `token.NewSecret()` 随机生成，**没有写死成常量**）。

---

## 二、T48.18 ~ T48.22 的断言要点

| 编号 | 用例（函数名） | 断言什么 |
|---|---|---|
| T48.18 | `TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash` | ① `token create` 不报错；② **stderr 为空**（`stderr.Len() == 0`）；③ 打出来的 `id` 带 `token.IDPrefix` 前缀；④ **明文 secret 在 stdout 里恰好出现一次**（`strings.Count(stdout, secret) == 1`）；⑤ **stdout 里不含哈希**（`strings.Contains(stdout, token.HashSecret(secret))` 为假）；⑥ 库里**只有 1 条**记录，其 `SecretHash == token.HashSecret(明文)`、`ID`/`Name` 与输出对得上；⑦ 打出来的 `created_at` **等于**库里那条的 `CreatedAt`（真值，不写死常量）；⑧ **`svc.Resolve(明文)` 能解析出这条令牌**（⇒ 库里存的哈希真的就是这个明文的哈希） |
| T48.19 | `TestTokenCreateIsOneTime` | 同一个库里建两次 ⇒ ① 两次的**明文不同**；② 两次的 **id 不同**；③ **第一次的明文不出现在第二次的输出里**；④ 库里两条记录、**哈希互不相同**；⑤ 两条记录的哈希里都**不含明文** |
| T48.20 | `TestTokenListShowsColumnsWithoutCredentials` | ① 输出里**不含两个明文 secret**、**不含任一条记录的哈希**（逐字节 `strings.Contains` 查）；② **行数 == 记录数**；③ **每行 4 列**（`strings.Split(line, "\t")` 的长度 == 4）；④ 四列逐列对真值：ID 在库里、`名字 == Name`、`创建时刻 == CreatedAt.UTC().Format(RFC3339)`、`状态 == 有效 / 已吊销 <RevokedAt 的 RFC3339>`；⑤ 两条令牌**一条已吊销一条有效**都要看到（`已吊销 ` 前缀 + 含吊销时刻） |
| T48.21 | `TestTokenRevokeTakesEffectAndIsIdempotent` | ① 吊销前 `Resolve` 成功；② `token revoke` 不报错、stderr 空、输出含 `已吊销: <id>`；③ 吊销后 **`Resolve` 返回 `token.ErrRevoked`**（`errors.Is`）；④ **再吊销一次不报错**（幂等）；⑤ **吊销不存在的 id ⇒ `exitCode(...) == 1`** 且 stderr 含「令牌不存在」 |
| T48.22 | `TestTokenCreateAndRevokeRequireFlags` | 四个组合（`create` 不给 `-name` / `-name=   `；`revoke` 不给 `-id` / `-id=  `）**都报错**且错误文本含 `-name` / `-id`；**每个都再走一遍 `exitCode` ⇒ 退出码 1** |

**踩坑规避**（brief §三 的四条）：

1. 「stdout 里不含哈希」用的是 `strings.Contains(stdout, token.HashSecret(secret))` 与 `strings.Contains(stdout, tok.SecretHash)` —— **逐字节查**，不是「出现了 `***` 就算过」那种恒真断言；
2. 「明文恰好出现一次」用的是 `strings.Count(stdout, secret) == 1` —— secret 是随机生成的，**没有写死成常量**；
3. stderr 用**独立的 `bytes.Buffer`** 接，断言 `stderr == ""`；
4. 「吊销不存在的 id ⇒ 退出码 1」走的是 **`exitCode(args, stderr)`**。

**辅助函数**（都放在 `token_test.go` 里，名字不与 Task 2 的 `main_test.go` 撞）：`tokenDBPath` / `runTokenCmd` / `openTokenSvc` / `storedTokens` / `fieldOf`。

---

## 三、三条变异的自证

**做法**（brief §四）：**仓库外副本** `D:/tmp/p48-mut/`（只拷 `cmd/` `internal/` `go.mod` `go.sum`）上改坏 ⇒ 跑测试 ⇒ 打印证据 ⇒ **重新拷一份原件还原**（**没有用 `git checkout --`**）⇒ 还原后全绿。
**工作区全程没有放改坏的代码** —— 副本在 `D:/tmp/`，仓库里的 `cmd/gateway/token.go` 自始至终是原件。

变异脚本 `D:/tmp/p48-mutate.py`（**仓库外**，用完即删）。

| 编号 | 变异 | 锚点命中数 | `go build` rc | `go vet` rc | **红在哪个用例** | 连带红 | 编译失败 | panic | 还原后 |
|---|---|---|---|---|---|---|---|---|---|
| P48-M7 | 令牌创建绕过 `token.Service`（`svc.Create(ctx, o.tokenName)` ⇒ 手搓 `store.Create(...)` + 自己造 secret） | **1**（`svc.Create(ctx, o.tokenName)`）／另有 1 处调用点 | **0** | **0** | **T48.18** `TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash` | T48.19 / T48.20 / T48.21（create 整个失败 ⇒ 连带红） | **无** | **无** | **全绿**（26 个包 `ok`、rc=0） |
| P48-M8 | 整体打印 `token.Token`（`state := "有效"` ~ `Fprintf` **整块**换成 `fmt.Fprintf(stdout, "%+v\n", t)`） | **1**（整块） | **0** | **0** | **T48.20** `TestTokenListShowsColumnsWithoutCredentials` | **无**（只红这一条） | **无** | **无** | **全绿** |
| P48-M9 | 明文也打到 stderr（`fmt.Fprintf(stdout, "secret: %s\n", secret)` ⇒ `stderr`） | **1** | **0** | **0** | **T48.18** `TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash` | T48.19 / T48.20 / T48.21（stdout 里没有 secret ⇒ 连带红） | **无** | **无** | **全绿** |

### 证据（原文摘录）

**P48-M7** —— 锚点命中：

```
锚点 M7 调用点 `tokenCreate(ctx, svc, cmd.opts, stdout)` 命中次数 = 1
锚点 M7 锚点 `svc.Create(ctx, o.tokenName)` 命中次数 = 1
build rc=0
vet rc=0
```

红在 **T48.18**：

```
=== RUN   TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash
    token_test.go:101: token create: 令牌 secret 哈希格式不对
--- FAIL: TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash (0.02s)
FAIL	gptrgtry/cmd/gateway	0.263s
```

⇒ **存储层挡住了明文**（`SQLiteStore.Create` 的 `isSecretHash` 守卫）—— 这正是「绕过 Service」的代价。
连带红：T48.19 / T48.20 / T48.21（`token create` 整个失败 ⇒ 建不出令牌）。

**P48-M8** —— 锚点命中（**整块**）：

```
锚点 M8 锚点(整块 `state := ...` ~ `Fprintf`) 命中次数 = 1
build rc=0
vet rc=0
```

红在 **T48.20**（**只有这一条红**）：

```
=== RUN   TestTokenListShowsColumnsWithoutCredentials
    token_test.go:247: 输出里含哈希: "{ID:tok_698697f97f3acf93 Name:ci SecretHash:8da89147fb00327fb8846a77827a54ab9034071a009d2f4bfebe41ee4798c1c7 CreatedAt:2026-12-03 08:48:54 +0000 UTC RevokedAt:2026-12-03 08:48:54 +0000 UTC}\n{ID:tok_f3305283686deec7 Name:ops SecretHash:1adae53f58f9be581ff9b2349774e1e5ac835c685c1b253c1ca775c7f8547ea6 CreatedAt:2026-12-03 08:48:54 +0000 UTC RevokedAt:0001-01-01 00:00:00 +0000 UTC}\n"
--- FAIL: TestTokenListShowsColumnsWithoutCredentials (0.12s)
```

⇒ `%+v` 把 `SecretHash` 带出来了。

**P48-M9** —— 锚点命中：

```
锚点 M9 调用点 命中次数 = 1
锚点 M9 形参表 命中次数 = 1
锚点 M9 锚点 `fmt.Fprintf(stdout, "secret: %s\n", secret)` 命中次数 = 1
build rc=0
vet rc=0
```

红在 **T48.18**：

```
=== RUN   TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash
    token_test.go:104: stderr 不该有内容: "secret: qabJ4mtgrEQnHdVIeXtYZAbNZ1FPi8ry2TXjLj2CUCU\n"
--- FAIL: TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash (0.07s)
```

### 还原

```
$ diff -r cmd/gateway <worktree>/cmd/gateway
还原后 cmd/gateway 与原件逐字节相同
$ go build ./... && go vet ./... && go test ./... -count=1
全量测试 rc=0
26
无 FAIL / 无 panic
```

---

## 四、验收命令的真实输出

### 4.1 基线（动手之前）

```
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```

全部 `ok`（26 个包 + `? internal/httpclient/bogdanfinn [no test files]`）⇒ **基线全绿**。

### 4.2 完工

```
$ go build ./...        # build rc=0
$ go vet ./...          # vet rc=0
$ go test ./cmd/gateway/ -count=1
ok  	gptrgtry/cmd/gateway	1.186s
```

全量：

```
ok  	gptrgtry/cmd/gateway	1.556s
ok  	gptrgtry/cmd/regtest	0.730s
ok  	gptrgtry/internal/auth	0.258s
ok  	gptrgtry/internal/browserfp	0.725s
ok  	gptrgtry/internal/cliconf	0.731s
ok  	gptrgtry/internal/fingerprint	0.726s
ok  	gptrgtry/internal/gateway	0.440s
ok  	gptrgtry/internal/httpclient	0.895s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.647s
ok  	gptrgtry/internal/mailbox	1.821s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.696s
ok  	gptrgtry/internal/pool	4.769s
ok  	gptrgtry/internal/pool/authrefresh	0.303s
ok  	gptrgtry/internal/pool/errmap	0.656s
ok  	gptrgtry/internal/pool/imgquota	0.265s
ok  	gptrgtry/internal/pool/sqlite	2.748s
ok  	gptrgtry/internal/prooftoken	0.768s
ok  	gptrgtry/internal/proxy	0.248s
ok  	gptrgtry/internal/register	0.294s
ok  	gptrgtry/internal/sentinel	0.346s
ok  	gptrgtry/internal/so	0.564s
ok  	gptrgtry/internal/token	1.123s
ok  	gptrgtry/internal/totp	0.497s
ok  	gptrgtry/internal/turnstile	0.738s
ok  	gptrgtry/internal/usage	1.098s
ok  	gptrgtry/internal/util	0.860s
```

### 4.3 索引版 gofmt（三个文件都为空）

```
$ for f in cmd/gateway/token.go cmd/gateway/token_test.go cmd/gateway/main.go; do git show ":$f" | gofmt -d; done
--- cmd/gateway/token.go
--- cmd/gateway/token_test.go
--- cmd/gateway/main.go
（三处都**没有任何输出** = 干净）
```

### 4.4 本 Task 的目标测试

```
$ go test ./cmd/gateway/ -count=1 -v -run 'TestToken'
=== RUN   TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash
--- PASS: TestTokenCreatePrintsPlaintextOnceAndStoresOnlyHash (0.08s)
=== RUN   TestTokenCreateIsOneTime
--- PASS: TestTokenCreateIsOneTime (0.09s)
=== RUN   TestTokenListShowsColumnsWithoutCredentials
--- PASS: TestTokenListShowsColumnsWithoutCredentials (0.12s)
=== RUN   TestTokenRevokeTakesEffectAndIsIdempotent
--- PASS: TestTokenRevokeTakesEffectAndIsIdempotent (0.12s)
=== RUN   TestTokenCreateAndRevokeRequireFlags
--- PASS: TestTokenCreateAndRevokeRequireFlags (0.08s)
PASS
ok  	gptrgtry/cmd/gateway	0.702s
```

---

## 五、顾虑

1. **P48-M9 的变异需要额外一行管道** —— 参考实现里 `tokenCreate` **没有 `stderr` 形参**（`runToken` 有，但没往下传）。
   所以「只把 `stdout` 换成 `stderr`」这句在**编译层面**做不到 ⇒ 变异里额外把 `stderr` 加进 `tokenCreate` 的形参并从 `runToken` 传下来，
   **锚点行本身（格式串与参数）一个字没动**。交付的实现**保持逐字照抄**（`tokenCreate` 不收 `stderr`）—— 没为此改动参考实现。
2. **「绕过 Service 但哈希算对」的变异在行为上不可区分** —— 若有人手搓 `store.Create` 却把 `HashSecret(secret)` 算对了，
   那它与 `Service.Create` **行为完全等价**（同一个 `NewID` / `NewSecret` / `HashSecret` / 同一套归一化）⇒ 任何黑盒测试都抓不到。
   本次 P48-M7 取的是**有缺陷的绕过**（明文直接进 `SecretHash`），它被存储层的 `isSecretHash` 守卫挡下 ⇒ T48.18 真红。
   另外 T48.18 里的 **`svc.Resolve(明文)` 成功**那条断言能兜住「哈希算错 / 存了别的哈希」这一类走偏。
3. **`run()` 上方那段注释仍写着「Task 2 只装 `serve` 分支」** —— 按 brief 的硬约束「`main.go` 其余一个字都不许改」**保持原样**。
   它描述的正是本次要做的事（Task 3 加 `case cmdToken:`），但字面上已经有点过时；若协调方希望改成「已装 `serve` / `token` 两个分支」，
   请在 Task 4（加 `case cmdImport:`）时一并改。
4. **`token create` 的明文只打一次** —— 运维必须自己把 stdout 存下来；**丢了就只能重建令牌**（没有「找回明文」的命令）。这是设计如此（一次性），不是缺陷。
5. **`token list` 的顺序是「创建时间升序、同刻按 id 排」**（存储层的 `ORDER BY created_at, id`）—— 同一秒内建的两个令牌顺序**不保证**是先建的那个。
   所以 T48.20 **不按顺序断言**，而是**按 ID 回查库里的记录**再逐列比对。
6. **临时产物**：`D:/tmp/p48-mut/`（副本）与 `D:/tmp/p48-mutate.py`（变异脚本）—— **仓库外**，用完已删，**未提交**。
