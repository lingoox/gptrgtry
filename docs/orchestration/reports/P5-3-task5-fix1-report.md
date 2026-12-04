# P5-3 Task 5 · 修复轮 1/5 报告（2026-12-04）

> 本轮只修评审的 **两条 Important**：
> **F1** = 两个 Postgres 用例不隔离表状态（必然假红）；
> **F2** = 配置文件路径上的 DSN 口令会进错误文本。
> 其余 7 条 Minor 已由协调方登记进账本 `M697~M701`，**不在本轮范围**。
> 评审报告：`docs/orchestration/reports/P5-3-task5-review.md`。

- 提交：`32dfd1c`（代码）＋ 本报告文件（`docs/orchestration/reports/P5-3-task5-fix1-report.md`，随本轮提交）
- 改动文件：**只有** 3 个 —— `cmd/gateway/main_test.go` / `internal/cliconf/cliconf.go` / `internal/cliconf/cliconf_test.go`
- ⚠️ **本机没有 Postgres** ⇒ T53.23 ② / T53.25 **在本机是 SKIP**，**没有**被验过（见 §7）

---

## 1. F1（Important #1）· 让两条 Postgres 用例不依赖「表是空的」

### 1.1 评审指出的病根（复述）

- T53.23 ②（`cmd/gateway/main_test.go`）插的是**固定邮箱** `t5323@example.invalid` 且**不清表**
  ⇒ Postgres 持久 ⇒ **第二次跑**撞 `accounts.email` 的 `UNIQUE` 约束 ⇒ 直接 fatal。
- T53.25 插固定邮箱 `t5325@example.invalid`，同样不清表。
- `internal/pool/lease.go` 的 `pickCandidates` 在**没有候选源**时列出**全库**的 fresh 号
  ⇒ T53.25 依赖的「全库只有一个 fresh 号」这个前提在**持久库 / 共享库**上**不成立**。
- 而且 T53.23 ② 与 T53.25 **同一次运行**里都会跑（T53.23 ② 先跑）⇒ T53.25 看到**两个** fresh 号
  ⇒ 两个调度器各领走**不同的**号 ⇒ `acquired == 2` ⇒ **确定性假红**。

### 1.2 改动形状（本轮实际做的）

**(a) T53.25 改成「点名领号」**（方向 A）—— 两个调度器都只认一个账号 id：

```go
// cmd/gateway/main_test.go
func acquireOnly(ctx context.Context, sch *pool.Scheduler, accID int64) (pool.Lease, error) {
	return sch.Acquire(ctx, []int64{accID})
}
```

T53.25 里两个并发调度器都走 `acquireOnly(context.Background(), sch, accID)`
（原来是 `sch.Acquire(context.Background(), nil)`）。

同时把两个调度器**各自**装一个候选源（模拟两个进程）：

```go
s1 := pool.NewScheduler(st1, pool.SchedulerOptions{
	Candidates: pool.NewLoader(pool.LoaderOptions{Concurrency: 1}),
})
s2 := pool.NewScheduler(st2, pool.SchedulerOptions{
	Candidates: pool.NewLoader(pool.LoaderOptions{Concurrency: 1}),
})
```

⇒ 这样 T53.25 走的是「**有候选源**」那条路（`internal/pool/loader.go` 的 `restricted` 分支），
而离线镜像走的是「**无候选源**」那条路（`internal/pool/lease.go` 的 `pickCandidates`）
⇒ **两条取号路径的 restrict 语义都被覆盖**。

**(b) T53.23 ② 与 T53.25 的邮箱 / 设备 id 每次运行唯一**（方向 C）：

```go
uniq := fmt.Sprintf("%d", time.Now().UnixNano())
email := "t5323-" + uniq + "@example.invalid"
deviceID := "test-device-id-t5323-" + uniq
```

（T53.25 同形，前缀 `t5325-`。）

**(c) 断言不削弱，反而收紧**（硬判据 1）：

```go
case r.err == nil:
	acquired++
	// ⚠️ 领到的必须是「我们点名的那一个号」
	if r.lease.Account.ID != accID {
		t.Errorf("领到的账号 id = %d,想要 %d(两个调度器点名的是同一个号)", r.lease.Account.ID, accID)
	}
```

「**恰好一个**调度器拿到租约」这条核心断言**原样保留**（`acquired != 1` ⇒ 报错），
另外加了一条「领到的**就是**那个号」的更严断言。

**(d) 补一条离线镜像** `TestSchedulerRestrictPicksOnlyTheNamedAccount`（SQLite，`t.TempDir()`）
—— 理由见 §1.4。

### 1.3 为什么新写法**不依赖「表是空的」**（代码审查级推理）

1. **候选集合被 allow 列表钉死**。
   `Scheduler.Acquire(ctx, candidates)` 的第二个参数就是 **restrict（allow 列表）**：
   - 无候选源时：`internal/pool/lease.go` 的 `pickCandidates(ctx, st, restrict)`
     先 `ListAccounts` 取全库，再 `allow` 过滤 —— `len(allow) > 0 && !allow[a.ID]` 就跳过
     ⇒ **不在名单里的号永远进不了候选**。
   - 有候选源时：`internal/pool/loader.go` 的 `Candidates` 见到 `len(restrict) > 0`
     ⇒ 直接走 `restricted`，**按 id 逐个 GetAccount**，返回的就是名单里那几个 id
     ⇒ 同样**不可能**带进别的号。
   ⇒ **无论库里躺着多少残留的 fresh 号**，两个调度器的候选集合都**只有 `accID`**。
   ⇒ 评审担心的「两个调度器各领走不同的号」这一情形**在结构上被排除**。

2. **「恰好一个」由数据库的原子认领保证，而不是由「库里只有一号」保证**。
   `internal/pool/postgres/postgres.go` 的 `claimAccount` 是
   `UPDATE accounts SET status='in_use', … WHERE id = $5 AND status = 'fresh'`
   + `res.RowsAffected() == 1` ⇒ 两个并发事务里**只有一个**能把 `fresh` 改成 `in_use`
   ⇒ 另一个影响 0 行 ⇒ 顺次试完候选后返回 `pool.ErrNoAvailableAccount`。
   ⇒ `acquired == 1 && noAccount == 1` 是**由 UPDATE 守卫**保证的，
   **与表里还有多少别的行无关**（别的行既不在候选里，也改不动 `accID` 的守卫）。

3. **「第二次跑撞 UNIQUE」被消除**。
   `accounts.email` 与 `accounts.device_id` 都是 `UNIQUE`；两次运行用的是**不同的**邮箱与设备 id
   ⇒ 本次插入的行**不会与历史残留行相撞** ⇒ 连跑两遍都绿。
   （残留行只会越来越多，但它们既不影响候选集合，也不影响 UNIQUE。）

4. **T53.23 ② 与残留行无关**。
   它只断言「`openPoolStore` 在 DSN 非空时返回 `*poolpostgres.Store`」
   ＋「插入一个账号再读回来，读回来的邮箱等于自己插的那个」
   ⇒ 都是**按 id / 按自己插入的值**取，不依赖「全库有几行」。

### 1.4 为什么还要补一条离线镜像

T53.25 需要 Postgres ⇒ **本机 SKIP** ⇒ 它「有牙」这件事在离线环境里**验不了**。
所以把「点名这一步」抽成 `acquireOnly`（**T53.25 与离线镜像共用同一处逻辑**），
再用一条 SQLite 用例把它的语义钉住：

`TestSchedulerRestrictPicksOnlyTheNamedAccount` 插两个 fresh 号 A、B，
给 A 记一次使用（`IncrementUsed`）⇒ **不点名**时调度器按「最少使用优先」会挑 **B**
⇒ 点名 A 就必须拿到 **A** ⇒ **去掉「点名」这一步 ⇒ 本条变红**（见 §3 变异 1 的真实失败行）。

⇒ 「点名有没有牙」现在**在本机就能验**，不必等到有 Postgres 的机器。

### 1.5 在**有 Postgres 的机器**上怎么验（命令）

```bash
# 0) 准备一个一次性 Postgres（账号表由 poolpostgres.Open 自己建）
export GOPTRGTRY_TEST_PG_DSN='postgres://gptrgtry:placeholder-secret-pw@127.0.0.1:5432/gptrgtry_test?sslmode=disable'

# 1) 跑那两条用例（必须**连跑两遍**——硬判据 2）
go test ./cmd/gateway/ -count=1 -v -run 'TestOpenStoresUsePostgresWhenDSNSet|TestTwoSchedulersShareOnePostgresAccount'
go test ./cmd/gateway/ -count=1 -v -run 'TestOpenStoresUsePostgresWhenDSNSet|TestTwoSchedulersShareOnePostgresAccount'

# 2) 连跑两遍仍绿 ⇒ 说明「不依赖表是空的」成立
# 3) 顺手看看表里确实堆了残留行（证明不是靠「表干净」蒙对的）
psql "$GOPTRGTRY_TEST_PG_DSN" -c 'select id,email,status from accounts order by id;'
```

⚠️ 期望：`TestOpenStoresUsePostgresWhenDSNSet` / `TestTwoSchedulersShareOnePostgresAccount`
两遍都是 **PASS**（本机是 SKIP），且第 3 步能看到**一行比一行多**的残留账号
⇒ 这正是「不依赖表是空的」的现场证据。

---

## 2. F2（Important #2）· 配置文件路径上的 DSN 口令不进错误文本

### 2.1 改动形状

`internal/cliconf/cliconf.go` 原来这一行：

```go
return nil, fmt.Errorf("配置文件 %s 第 %d 行不是开关(要以 - 开头): %q", path, lineNo, line)
```

现在：

```go
return nil, fmt.Errorf("配置文件 %s 第 %d 行不是开关(要以 - 开头): %q", path, lineNo, redactLine(line))
```

新增两个小函数：

```go
const redactedMarker = "[口令已隐藏]"

// redactLine 抹掉一行里可能出现的凭据。
func redactLine(line string) string {
	line = redactUserinfo(line)          // ① URL 形态:抹掉整段 userinfo
	for _, pw := range pgdsn.Passwords(line) { // ② 其余形态:复用 internal/pgdsn
		if pw == "" { continue }
		line = strings.ReplaceAll(line, pw, redactedMarker)
	}
	return line
}

// redactUserinfo 把 URL 形态里的整段 userinfo 抹掉。
func redactUserinfo(line string) string {
	i := strings.Index(line, "://")
	if i < 0 { return line }
	rest := line[i+3:]
	at := strings.Index(rest, "@")
	if at < 0 { return line }
	return line[:i+3] + redactedMarker + rest[at:]
}
```

**行号、文件路径照旧** ⇒ 运维照着「第 N 行」就能找到那一行。

### 2.2 为什么选这个方向

- **「不许原样回显整行」是硬要求** ⇒ 整行 `%q` 必须去掉。
- **「行号 + 提示」也够**（简报明说可以）⇒ 但那会**放弃行内容**：
  运维只知道「第 7 行坏了」，不知道那一行大概想干什么（是 DSN？代理池文件？端口？）
  ⇒ 本轮**保留脱敏后的行内容**，只把凭据抹掉 ⇒ **诊断价值基本不丢**。
- **方向选择**：优先复用 `internal/pgdsn`（简报点名要求），
  但 `pgdsn.Passwords` 只抠「口令」这一段，**URL 形态里 userinfo 的用户名部分不含口令**
  ⇒ 单靠它会出现「`postgres://user:口令@host` → 只抹口令、留下用户名」的情况。
  更要紧的是：**口令里带 `@`（没做 percent 编码）时**，
  「第一个 `@` 之前那一截」**不是**完整口令 ⇒ 只抹口令会漏掉后半截。
  ⇒ 故 **URL 形态整段抹 userinfo**（先做），**其余形态再用 `pgdsn.Passwords` 逐字替换**（后做，顺序不能反）。
- **引依赖成不成环**：`internal/pgdsn` 只依赖标准库（`errors` / `net/url` / `strings`），
  `go list -deps ./internal/pgdsn | grep gptrgtry` 的输出**只有 `gptrgtry/internal/pgdsn` 自己**
  ⇒ 它**不依赖任何本仓包** ⇒ `internal/cliconf → internal/pgdsn` **不成环**；
  也没有让 `internal/pgdsn` 反过来 import `internal/cliconf`。
- **「什么算口令」只留一份实现** ⇒ `redactLine` 只做替换，不自己另认 DSN 形态 ⇒ 抄一份迟早漂。

### 2.3 放弃的诊断价值（明确写清）

- 放弃的是：**原始行内容在「凭据那一段」的逐字可见性**。
  脱敏后看到的是 `postgres://[口令已隐藏]@127.0.0.1:1/db?sslmode=disable`
  ⇒ 口令本身、以及「用户名是啥」在 URL 形态下都看不到了（整段 userinfo 被一个标记替掉）。
- 保留的是：**行号、文件路径、开关名、值里非凭据的部分（主机/端口/库名/参数）**。
- 若运维必须确认「口令写对没」，只能回去看源配置文件（那个文件是运维自己写的、权限自己控）。

### 2.4 新补的用例与真实输出

离线（不访问任何真实域名，`t.TempDir()` 的临时文件用完即删）：

| 用例 | 位置 | 钉住什么 |
|---|---|---|
| `TestConfigFileArgs_BadLineNeverEchoesDSNPassword` | `internal/cliconf/cliconf_test.go` | URL 形态（`postgres://u:pw@…`）的口令不进错误文本；**且**行号「第 2 行」还在 |
| `TestConfigFileArgs_BadLineNeverEchoesKeywordValuePassword` | `internal/cliconf/cliconf_test.go` | keyword/value 形态（`host=… password=…`）的口令不进错误文本 |
| `TestConfigFileWithoutDashNeverLeaksDSNPassword` | `cmd/gateway/main_test.go` | **端到端**：配置文件 → `exitCode` → stderr 里没有口令；且退出码非 0 |

⚠️ 探针**只断言「真实值不出现」**（`strings.Contains(out, secret)` 为 false），
**不**断言「`[口令已隐藏]` 出现没出现」（那种断言恒真、测不出东西）。

**脱敏后的真实 stderr（`cmd/gateway` 端到端那条走的就是这条路径）：**

```
error: 配置文件 C:\Users\admin\AppData\Local\Temp\probe3553386336\gateway.conf 第 1 行不是开关(要以 - 开头): "accounts-dsn=postgres://[口令已隐藏]@127.0.0.1:1/db?sslmode=disable"
```

⇒ 口令没了，**行号、路径、开关名、主机/端口/库名/参数全在**。

---

## 3. 变异自证（2 条）

⚠️ 两条变异**都在「仓库外的干净拷贝」上做**：
`git archive HEAD | tar -x -C /tmp/p53fix1.XXXXXX`（临时目录**用完即删**，
**绝不用** `git checkout --` / `git restore`）。
两条变异**都编译得过**（编译失败 = 假红）。

### 变异 1 —— 把 F1 的「点名」退回（`Acquire(ctx, nil)`）

| 项 | 内容 |
|---|---|
| 锚点原文 | `return sch.Acquire(ctx, []int64{accID})` |
| 锚点命中数 | **1** |
| 改成了什么 | `return sch.Acquire(ctx, nil)`（= 不限制 = 点名这一步被拿掉） |
| 编译 | `go build ./...` → **BUILD_OK** |
| 红在哪个用例 | `cmd/gateway` 的 `TestSchedulerRestrictPicksOnlyTheNamedAccount`（离线镜像） |
| 失败输出行 | `main_test.go:1728: 领到的账号 id = 2,想要 1(点名了就只许领那一个;不点名会挑最少使用的 2)`<br>`--- FAIL: TestSchedulerRestrictPicksOnlyTheNamedAccount (0.12s)` |
| 还原后 sha1 | `261b99a3f8dc4191c88f3d1f2cfc5c429f4ea68b`（改前 = 改后，**一致**） |

> ⚠️ 这条红**证明「点名」这一步有牙**：去掉它，调度器就会按「最少使用优先」挑走 B 号
> ⇒ 离线也**验不了**「两个节点不会同时领走同一个号」的**跨节点**语义，
> 但**验得了**「点名只领那一个号」这个前置语义（也就是 F1 的修法本身）。

### 变异 2 —— 把 F2 的脱敏去掉（恢复 `%q` 原样回显整行）

| 项 | 内容 |
|---|---|
| 锚点原文 | `lineNo, redactLine(line))` |
| 锚点命中数 | **1** |
| 改成了什么 | `lineNo, line)`（= 恢复 `%q` 原样回显整行） |
| 编译 | `go build ./...` → **BUILD_OK** |
| 红在哪个用例 | ① `internal/cliconf` 的 `TestConfigFileArgs_BadLineNeverEchoesDSNPassword`<br>② `internal/cliconf` 的 `TestConfigFileArgs_BadLineNeverEchoesKeywordValuePassword`<br>③ `cmd/gateway` 的 `TestConfigFileWithoutDashNeverLeaksDSNPassword`（端到端） |
| 失败输出行 | ① `cliconf_test.go:126: 错误文本里有口令: "配置文件 … 第 2 行不是开关(要以 - 开头): \"accounts-dsn=postgres://u:placeholder-secret-pw@127.0.0.1:1/db?sslmode=disable\""`<br>② `cliconf_test.go:146: 错误文本里有口令: "… password=placeholder-secret-pw dbname=gptrgtry\""`<br>③ `main_test.go:1675: stderr 里有口令: "error: 配置文件 … 第 1 行不是开关(要以 - 开头): \"accounts-dsn=postgres://u:placeholder-secret-pw@127.0.0.1:1/db?sslmode=disable\"\n"` |
| 还原后 sha1 | `86d1f888947f58134f01305b08fc591dbfd59c40`（改前 = 改后，**一致**） |

⇒ 三条用例同时变红 ⇒ 简报要求的「**新补的那条用例必须变红**」满足。

---

## 4. 验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
$ go build ./...
(无输出 = 成功)

$ go vet ./...
(无输出 = 成功)

$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.732s
ok  	gptrgtry/cmd/gateway	6.011s
ok  	gptrgtry/cmd/regtest	0.768s
ok  	gptrgtry/internal/auth	0.253s
ok  	gptrgtry/internal/browserfp	0.668s
ok  	gptrgtry/internal/cliconf	0.776s
ok  	gptrgtry/internal/control	0.760s
ok  	gptrgtry/internal/control/agent	2.171s
ok  	gptrgtry/internal/control/master	2.437s
ok  	gptrgtry/internal/fingerprint	0.727s
ok  	gptrgtry/internal/gateway	0.372s
ok  	gptrgtry/internal/httpclient	0.894s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	1.141s
ok  	gptrgtry/internal/mailbox	1.814s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pgdsn	0.704s
ok  	gptrgtry/internal/pkce	0.662s
ok  	gptrgtry/internal/pool	5.878s
ok  	gptrgtry/internal/pool/authrefresh	0.223s
ok  	gptrgtry/internal/pool/errmap	0.787s
ok  	gptrgtry/internal/pool/imgquota	0.306s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	0.756s
ok  	gptrgtry/internal/pool/sqlite	3.796s
ok  	gptrgtry/internal/prooftoken	0.684s
ok  	gptrgtry/internal/proxy	0.201s
ok  	gptrgtry/internal/register	0.270s
ok  	gptrgtry/internal/sentinel	0.283s
ok  	gptrgtry/internal/so	0.526s
ok  	gptrgtry/internal/token	0.160s
ok  	gptrgtry/internal/totp	0.495s
ok  	gptrgtry/internal/turnstile	0.778s
ok  	gptrgtry/internal/usage	0.160s
ok  	gptrgtry/internal/util	0.911s
```

**全绿**（`internal/util` / `internal/proxy` / `internal/imgapi` 也是绿的 ——
本轮提交前另一个执行者（X-6 修复轮）的在途改动尚未落到本工作区）。

---

## 5. `git show :<file> | gofmt -d` 的结果

（工作区是 CRLF、索引是 LF ⇒ 一律看**索引里**的版本。）

```
$ git show :cmd/gateway/main_test.go | gofmt -d
(无输出)
$ git show :internal/cliconf/cliconf.go | gofmt -d
(无输出)
$ git show :internal/cliconf/cliconf_test.go | gofmt -d
(无输出)
```

⇒ 三个文件**索引版**全部 gofmt 干净。

⚠️ 过程记录：本轮最初 `git show :cmd/gateway/main_test.go | gofmt -d` 与
`git show :internal/cliconf/cliconf.go | gofmt -d` **有真实差异**
（Go 1.19+ 的文档注释重排：列表项要缩进成代码块）⇒ 依简报「只有显示真实差异时才格式化」，
把**索引版**取出 → `gofmt` → 写回 → 重新 `git add`（**只对这三个文件**），
**没有对全仓跑 `gofmt -w`**。

---

## 6. 改动的边界自检

```
$ git diff --name-only 7f2cc06..HEAD
cmd/gateway/main_test.go
docs/orchestration/deferred-minors.md
docs/orchestration/logs/2026-12-04.md
docs/orchestration/reports/P5-3-task5-review.md
docs/orchestration/reports/X-6-review.md
docs/orchestration/status.json
docs/orchestration/tasks/P5-3.md
docs/orchestration/tasks/X-6.md
internal/cliconf/cliconf.go
internal/cliconf/cliconf_test.go
```

⚠️ 清单里的 **`docs/orchestration/*` 那 8 个文件全部来自协调方自己在我之前落的两个提交**
（`03c36dd`、`d4035f7`），**不是我改的**——本轮我**没有**碰任何 `docs/orchestration/` 下的文件
（除本报告文件本身）。按协调方给的最后一个提交再收一次窗口：

```
$ git diff --name-only 03c36dd..32dfd1c
cmd/gateway/main_test.go
internal/cliconf/cliconf.go
internal/cliconf/cliconf_test.go
```

⇒ **本轮代码改动边界干净**：只有简报允许的那 3 个文件
（＋本报告文件 `docs/orchestration/reports/P5-3-task5-fix1-report.md`）。
⚠️ 卡片 `docs/orchestration/tasks/P5-3.md` **未被我触碰**（状态由协调方统一改写）。

---

## 7. 本轮**没有**验证过的部分（**重要**）

1. ⚠️ **T53.23 ②（`TestOpenStoresUsePostgresWhenDSNSet`）在本机是 SKIP**
   —— `GOPTRGTRY_TEST_PG_DSN` 没设、本机没有 Postgres ⇒
   「改完之后连跑两遍都绿」这条**硬判据 2 本机无法验证**，
   验证命令见 §1.5 ⇒ **不许把 SKIP 当成验过了**。
2. ⚠️ **T53.25（`TestTwoSchedulersShareOnePostgresAccount`）在本机也是 SKIP**
   ⇒ 「两个节点不会同时领走同一个号」这个**跨节点**语义本机**未验**；
   本机验的只是它的**前置语义**（点名只领那一个号），用离线镜像 `TestSchedulerRestrictPicksOnlyTheNamedAccount` 钉住。
3. ⚠️ **Postgres 侧的 `claimAccount` 守卫、`RowsAffected()==1`、候选源 `restricted` 分支**
   ⇒ 本轮只做了**代码阅读级**的推理（§1.3），**没有**在真 Postgres 上跑过。
4. ⚠️ **F2 的端到端用例走的是 SQLite/本地路径**（`-config` 解析 + `exitCode` → stderr），
   **没有**真的连 Postgres；口令泄漏的断言与「连不连得上 Postgres」无关 ⇒ 不受影响。
5. ⚠️ **`internal/cliconf` 之外的配置文件读取器**（若将来有第二个）**未审计** ——
   本轮只钉住 `internal/cliconf` 这一份实现。
6. ⚠️ **短口令（长度 < 4）**：`internal/pgdsn` 对**逐字替换**有长度门槛
   （`minScrubPasswordLen = 4`，避免把 "syntax error" 打碎），
   ⇒ 极短口令在 **keyword/value 形态**下**可能**不被逐字替换；
   URL 形态因为**整段抹 userinfo**，不受该门槛影响。
   本轮**没有**为极短口令补用例（属已知边界，未登记账本 ⇒ 建议协调方裁决是否登记）。
7. ⚠️ **本轮没有 `go test -race`**（本机没有 gcc，简报已说明）。
8. ⚠️ **没有 push、没有改写 git 历史、没有 `git reset`/`git add -A`/`git commit -a`/`--amend`**
   —— 本轮只有一个提交 `32dfd1c`（代码）+ 一个提交（本报告文件）。

---

## 8. 本轮改动的文件清单（显式 pathspec 提交）

| 文件 | 改了什么 |
|---|---|
| `cmd/gateway/main_test.go` | F1：T53.23 ② / T53.25 邮箱与设备 id 每次唯一；T53.25 两个调度器各自装 Loader + 点名同一个号 + 断言收紧；新增 `acquireOnly` 助手、离线镜像 `TestSchedulerRestrictPicksOnlyTheNamedAccount`；F2：新增端到端用例 `TestConfigFileWithoutDashNeverLeaksDSNPassword` |
| `internal/cliconf/cliconf.go` | F2：`%q` 回显改成回显 `redactLine(line)`；新增 `redactedMarker` / `redactLine` / `redactUserinfo`；引入 `internal/pgdsn` |
| `internal/cliconf/cliconf_test.go` | F2：新增两条脱敏用例（URL 形态 / keyword=value 形态） |
| `docs/orchestration/reports/P5-3-task5-fix1-report.md` | 本报告 |
