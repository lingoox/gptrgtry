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
   ⚠️⚠️ **【更正 · 见 §9.8】这一条是我读错了门槛的作用范围**：长度门槛只管 `Scrub`，
   `Passwords` **没有门槛** ⇒ 极短口令**不会漏** ⇒ **不是缺口**。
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

---

## 9. F3 补充（协调方验收时发现的缺口 · M706）

> 本节是**补充派发**（`task-5-fix1-addendum-brief.md`）的内容。
> 协调方对 F1 / F2 的**独立验收已通过**（自己复做了两条变异、探针打到真实代码上）
> ⇒ 本节**不回退** F1 / F2，只补上 F3 那个缺口。
> 本轮提交：`122c9f4`（代码）+ 本节（报告文件）。
> 本轮**只改两个文件**：`internal/cliconf/cliconf.go` + `internal/cliconf/cliconf_test.go`。

### 9.1 改动形状 + 为什么选这个方向

#### 病根（协调方探针实测）

`internal/cliconf` 的 `redactLine` 只做两件事：① 抹 URL 形态的 userinfo；
② 用 `internal/pgdsn.Passwords` 抹 **DSN** 形态的口令。
⇒ **它只认识 DSN** ⇒ 别的一律原样留着：

| 漏了 `-` 的配置行 | 修之前 | 修之后 |
|---|---|---|
| `proxy=1.2.3.4:8080:bob:placeholder-proxy-pw` | **原样回显（代理口令在）** | `proxy=1.2.3.4:8080:bob:xxxxx` |
| `control-secret=placeholder-control-secret` | **原样回显（节点注册密钥在）** | `control-secret=***` |
| `proxy-token=placeholder-proxy-token` | **原样回显（粘性网关口令在）** | `proxy-token=***` |
| `accounts-dsn=postgres://u:placeholder-secret-pw@127.0.0.1:1/db` | `accounts-dsn=postgres://[口令已隐藏]@…` | **不变**（F2 没退） |
| `proxy-file=proxies.txt`（**不是**凭据） | 原样 | **原样**（没被误抹） |

⚠️ 触发条件恰好是最容易出事的那种：这一行之所以被回显，就是因为它**漏了 `-` 前缀**
⇒ 运维漏写一个横杠 ⇒ **整行连口令一起**进 stderr ⇒ 进日志/告警/工单。

#### 改法

**① 敏感键名表放在 `internal/cliconf` 本包里**：

```go
var sensitiveKeyNames = map[string]bool{
	"proxy":          true, // 代理地址（可能带 user:pass）
	"proxy-token":    true, // 粘性网关口令
	"proxy-sticky":   true, // 粘性网关地址（可能带 user:pass@host）
	"control-secret": true, // 节点注册密钥
	"apikey":         true, // 第三方服务的 api key
}

// sensitiveKeySuffixes 是「以这些后缀结尾 ⇒ 值是凭据」的开关名后缀。
var sensitiveKeySuffixes = []string{"-password", "-secret", "-token", "-key"}
```

**② 值的脱敏统一走 `internal/util.RedactProxy`**：

```go
func redactSensitiveValue(line string) string {
	i := strings.Index(line, "=")
	if i < 0 {
		return line
	}
	key, val := line[:i], line[i+1:]
	if !isSensitiveKey(key) {
		return line
	}
	return key + "=" + util.RedactProxy(val)
}
```

`redactLine` 变成**三步**（顺序不能反）：① 敏感开关的值 → `util.RedactProxy`；
② URL 形态的 userinfo → `[口令已隐藏]`；③ 其余 DSN 形态 → `pgdsn.Passwords` 逐字替换。

#### 为什么选这个方向

- **代理口令的形态不许自己另认** ⇒ 复用 `internal/util.RedactProxy`：
  它是 X-6 刚落地的**全仓唯一**的代理脱敏实现（`internal/proxy` 与 `internal/imgapi` 都调它）
  ⇒ 这里再认一份形态 ⇒ **迟早漂**（X-6 那次修复的起因就是两份手工对齐的实现漂了）。
- **键名表为什么放 `internal/cliconf`** —— 这张表认的是「**配置文件的结构化 `key=value`**」
  （开关名 ⇒ 值）；`internal/imgapi` 那个 `secretLabelPattern` 认的是「**上游正文里的任意文本**」
  ⇒ 两者不是一回事 ⇒ **不许**把 `internal/cliconf` 挂到 `internal/imgapi` 上
  （imgapi 是纯协议包，反向依赖一个配置解析器不合适）。
  ⚠️ **将来怎么收敛**（已写进代码注释）：若别的包也要认「开关名 ⇒ 值是凭据」，
  这张表应当**上移**到一个共同的配置层（例如 `internal/config`），
  而不是让各处各抄一份。
- **依赖成不成环** —— `internal/util` 是 **stdlib-only 的叶子包**
  （只依赖标准库 + 一个外部 tokenizer 库 `github.com/pkoukk/tiktoken-go`）：
  `go list -deps ./internal/util | grep gptrgtry` 的输出**只有 `gptrgtry/internal/util` 自己**
  ⇒ 它**不 import 任何 internal 包** ⇒ `internal/cliconf → internal/util` **不成环**；
  `internal/util` 也没有反过来 import `internal/cliconf`。
- **值的处理统一走 `RedactProxy`** ⇒ 认得出来的形态（`host:port:user:pass`）**保住 host:port、
  只抹口令**；认不出来的（`control-secret=…` 这种不是地址的值）⇒ **整段 `***`** ⇒ **安全方向**。
- **不许为了少抹而收窄** ⇒ 键名表带**后缀规则**（`*-password` / `*-secret` / `*-token` / `*-key`），
  新增同类开关不必记得往表里加一行。
- **诊断价值留住** ⇒ **键名照旧回显**（能认出是哪个开关）+ **行号**照旧 + **「不是开关」提示**照旧；
  放弃的只是**值里的凭据**本身。

### 9.2 新用例的真实输出

新增用例 `TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials`
（`internal/cliconf/cliconf_test.go`）—— **三个用例一个文件**：

> ⚠️ **为什么三个用例各写一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回
> ⇒ 三个非法行写同一个文件时,后两个根本不会被回显 ⇒ 断言会**恒真**、测不出东西。

**干净拷贝上的真实运行输出：**

```
$ go test ./internal/cliconf/ -count=1 -v -run 'TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials'
=== RUN   TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials
=== RUN   TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/代理口令(四段式)
=== RUN   TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/节点注册密钥
=== RUN   TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/粘性网关口令
--- PASS: TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials (0.01s)
    --- PASS: TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/代理口令(四段式) (0.00s)
    --- PASS: TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/节点注册密钥 (0.01s)
    --- PASS: TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/粘性网关口令 (0.01s)
PASS
ok  	gptrgtry/internal/cliconf	0.827s
```

**打到真实代码上的探针输出（脱敏后的真实错误文本）：**

```
原文: proxy=1.2.3.4:8080:bob:placeholder-proxy-pw
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "proxy=1.2.3.4:8080:bob:xxxxx"

原文: control-secret=placeholder-control-secret
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "control-secret=***"

原文: proxy-token=placeholder-proxy-token
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "proxy-token=***"

原文: accounts-dsn=postgres://u:placeholder-secret-pw@127.0.0.1:1/db
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "accounts-dsn=postgres://[口令已隐藏]@127.0.0.1:1/db"

原文: proxy-file=proxies.txt
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "proxy-file=proxies.txt"
```

⇒ 三个占位值**都不在**错误文本里；行号、「不是开关」提示、键名都还在；
**F2 的 DSN 脱敏没退**；**非凭据的 `proxy-file` 没被误抹**。

⚠️ 探针/用例**只断言「真实值不出现」**，**不**断言「`***` / `xxxxx` 出现没出现」（后者恒真）。

### 9.3 变异证据表（本轮 1 条）

变异**在「仓库外的干净拷贝」上做**：`git archive HEAD | tar -x -C <临时目录>/repo`
（⚠️ **多套了一层 `repo`** —— `go` 在系统临时根目录下会忽略 `go.mod`，golang.org/issue/26708）。
还原用**重新导出**（**绝不用** `git checkout --` / `git restore`），临时目录**用完即删**。

| 项 | 内容 |
|---|---|
| 锚点原文 | `k := strings.ToLower(strings.TrimSpace(key))`（`isSensitiveKey` 的第一行） |
| 锚点命中数 | **1** |
| 改成了什么 | `k := "" // 变异:让敏感键名表整体失效`（⇒ `isSensitiveKey` 恒为 false ⇒ F3 那一步失效） |
| 编译 | `go build ./...` → **BUILD_OK**（编译退出码 0） |
| 红在哪个用例 | `internal/cliconf` 的 `TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials` —— **三个子用例全红** |
| 失败输出行 | ① `cliconf_test.go:144: 错误文本里有凭据: "… 第 1 行不是开关(要以 - 开头): \"proxy=1.2.3.4:8080:bob:placeholder-proxy-pw\""`<br>② `cliconf_test.go:144: 错误文本里有凭据: "… \"control-secret=placeholder-control-secret\""`<br>③ `cliconf_test.go:144: 错误文本里有凭据: "… \"proxy-token=placeholder-proxy-token\""`<br>`--- FAIL: TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials (0.01s)`（三个子用例均 `--- FAIL`） |
| 还原后 sha1 | `internal/cliconf/cliconf.go` = `84d1d28f86b7da6ef968aaa1c302159d37433537`（改前 = 改后，**一致**）<br>`internal/cliconf/cliconf_test.go` = `e4bd056d65edc382b3ed6a7c0a6e34ccf5b670be`（**一致**） |

⚠️ 本机 `git archive` 导出的是 **LF**（`grep -c $'\r'` = 0），与简报里说的 CRLF 不同
⇒ 本次锚点是**单行**、不含换行符 ⇒ 行尾差异不影响命中数（命中数仍是 1）。

### 9.4 验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
$ go build ./...
(无输出 = 成功)

$ go vet ./...
(无输出 = 成功)

$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.738s
ok  	gptrgtry/cmd/gateway	5.870s
ok  	gptrgtry/cmd/regtest	0.483s
ok  	gptrgtry/internal/auth	0.225s
ok  	gptrgtry/internal/browserfp	0.647s
ok  	gptrgtry/internal/cliconf	0.942s
ok  	gptrgtry/internal/control	0.743s
ok  	gptrgtry/internal/control/agent	2.689s
ok  	gptrgtry/internal/control/master	2.959s
ok  	gptrgtry/internal/fingerprint	0.638s
ok  	gptrgtry/internal/gateway	0.443s
ok  	gptrgtry/internal/httpclient	0.917s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.614s
ok  	gptrgtry/internal/mailbox	1.756s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pgdsn	0.690s
ok  	gptrgtry/internal/pkce	0.680s
ok  	gptrgtry/internal/pool	5.802s
ok  	gptrgtry/internal/pool/authrefresh	0.314s
ok  	gptrgtry/internal/pool/errmap	0.814s
ok  	gptrgtry/internal/pool/imgquota	0.309s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	0.194s
ok  	gptrgtry/internal/pool/sqlite	3.718s
ok  	gptrgtry/internal/prooftoken	1.210s
ok  	gptrgtry/internal/proxy	0.220s
ok  	gptrgtry/internal/register	0.364s
ok  	gptrgtry/internal/sentinel	0.412s
ok  	gptrgtry/internal/so	0.593s
ok  	gptrgtry/internal/token	0.266s
ok  	gptrgtry/internal/totp	0.545s
ok  	gptrgtry/internal/turnstile	1.057s
ok  	gptrgtry/internal/usage	0.204s
ok  	gptrgtry/internal/util	0.856s
```

**全绿。**

### 9.5 `git show :<file> | gofmt -d` 的结果

```
$ git show :internal/cliconf/cliconf.go | gofmt -d
(无输出)
$ git show :internal/cliconf/cliconf_test.go | gofmt -d
(无输出)
```

⇒ 两个文件的**索引版**全部 gofmt 干净（工作区 CRLF、索引 LF ⇒ 一律看索引版）。
⚠️ 过程记录：本轮第一版注释里用了「`//` + 三空格缩进」的续行写法，
`gofmt -d` **有真实差异**（Go 1.19+ 的文档注释重排会把缩进行当成代码块重排）
⇒ 依简报「只有显示真实差异时才格式化」，把续行改成「`//` + 单空格」的写法，
**没有对全仓跑 `gofmt -w`**。

### 9.6 改动边界自检

```
$ git diff --name-only b70824d..HEAD
docs/orchestration/logs/2026-12-04.md
docs/orchestration/status.json
docs/orchestration/tasks/P5-3.md
internal/cliconf/cliconf.go
internal/cliconf/cliconf_test.go
```

⚠️ 清单里的三个 `docs/orchestration/*` 来自**协调方自己**在我之前落的提交
（`3059e77`「P5-3 修复轮 1/5 验收 ⇒ 发现 F3 缺口 ⇒ 派补充派发」）
⇒ **不是我改的**。按协调方那个提交再收一次窗口：

```
$ git show --name-only --oneline 122c9f4
122c9f4 fix(p5-3): Task 5 修复轮 1/5 补充 F3 —— 非 DSN 凭据（代理口令 / 节点注册密钥）也不进错误文本
internal/cliconf/cliconf.go
internal/cliconf/cliconf_test.go
```

⇒ **本轮代码改动边界干净**：只有简报允许的那 2 个文件（＋本报告文件）。
⚠️ `internal/imgapi/**`、`internal/proxy/**`、`internal/pool/**`、`internal/util/**`、
`cmd/gateway/main.go`、账本状态行、卡片状态 —— **一个都没动**。

### 9.7 本轮**没有**验证过的部分

1. ⚠️ **端到端层（`cmd/gateway` 的 `exitCode` → stderr）本轮没有补用例** ——
   简报 §2 只许改 `internal/cliconf` 那两个文件 ⇒ 端到端那一条仍由上一轮的
   `TestConfigFileWithoutDashNeverLeaksDSNPassword` 覆盖（它只覆盖 DSN 形态）。
   ⇒ **非 DSN 凭据目前只在解析器层（`internal/cliconf`）验过**，
   「解析错误 → `cmd/gateway` 的 `exitCode` → stderr」这条链在 F3 上**未加新断言**
   （但那条链本身已被上一轮那条端到端用例证明过）。
2. ⚠️ **敏感键名表是「白名单 + 后缀」** ⇒ **新造的、名字不含这些特征的凭据开关**
   （例如叫 `-credential` / `-auth` 的）**不会被这张表覆盖** ⇒ 仍会原样回显。
   ⇒ 这是**已知边界**（按协调方裁决的方向做），**未登记账本** ⇒
   是否补一条「未知键名 ⇒ 一律抹」的更保守策略，请协调方裁决。
3. ⚠️ **过度脱敏的边界没穷举** —— 例如 `proxy=<某个本地路径>` 会变成 `proxy=***`
   （`RedactProxy` 认不出来的写法一律 `***`）⇒ 诊断价值略降，但方向是安全的那一侧。
   ⇒ 未逐个开关枚举验证。
4. ⚠️ **`internal/util.RedactProxy` 的行为由 X-6 保证**，本轮**没有**为它补用例
   （`internal/util/**` 本轮不许动）⇒ 本轮只做了「引用它」的集成。
5. ⚠️ **本轮没有 Postgres 相关改动** ⇒ T53.23 ② / T53.25 仍是 **SKIP**（依旧**没验过**）。
6. ⚠️ **本轮没有 `go test -race`**（本机没有 gcc）。
7. ⚠️ **没有 push、没有改写 git 历史、没有 `git reset` / `git add -A` / `git commit -a` / `--amend`**
   —— 本轮只有两个提交：`122c9f4`（代码）+ 本报告文件。

### 9.8 对「短口令」那条顾虑的答复 —— **已复核，不是缺口**

上一轮我提的顾虑是「keyword/value 形态下口令很短时会不会漏」。
**协调方已独立复核，结论与我一致：不是缺口。** 我自己也复核了一遍：

- `internal/pgdsn` 的长度门槛 `minScrubPasswordLen = 4` **只用在 `Scrub` 里**
  （`internal/pgdsn/pgdsn.go:47`），**`Passwords` 没有门槛**；
  而 `internal/cliconf` 用的正是 `Passwords` ⇒ **短口令也会被逐字替换**。
- 实测（打到真实代码上）：

```
pgdsn.Passwords(2 字符口令)      = [ab]
pgdsn.Passwords(keyword 形态)    = [ab]
cliconf 错误: … 第 1 行不是开关(要以 - 开头): "accounts-dsn=postgres://[口令已隐藏]@127.0.0.1:1/db"
```

⇒ **2 个字符**的口令在 URL 形态与 keyword/value 形态下**都被抹掉了**。
⇒ 这条**不进本轮**，上一轮报告 §7 第 6 点那句「极短口令可能不被逐字替换」是**我读错了门槛的作用范围**，在此更正。

---

## 10. F3 补充二（协调方第二轮验收发现的三个缺口）

> 本节是**第二次补充派发**（`task-5-fix1-addendum2-brief.md`）的内容。
> F1 / F2 / F3 的现有实现**一律没有回退**（F3 那三条用例必须继续绿 ⇒ 本轮它们确实都绿）。
> 本轮提交：`b419376`（代码）+ 本节（报告文件）。
> 本轮**只改四个文件**：`internal/cliconf/cliconf.go`、`internal/cliconf/cliconf_test.go`
> ＋（协调方放行的）`internal/util/redact.go`、`internal/util/redact_test.go`。

### 10.1 三个缺口各自的改法 + 为什么这么改

#### 缺口 1 · 只切了**第一个** `=` ⇒ 改成**扫全行的每一个 `key=value` 片段**

**改法**（`internal/cliconf/cliconf.go`）：

```go
// redactFragments 扫**整行**的每一个 key=value 片段，把该脱敏的片段脱敏。
func redactFragments(line string) string {
	var b strings.Builder
	i := 0
	maskTail := false
	for i < len(line) {
		j := i
		for j < len(line) && !isSpaceByte(line[j]) {
			j++
		}
		tok := line[i:j]
		masked, ruleA := redactFragment(tok)
		if maskTail && !strings.Contains(tok, "=") {
			masked = fullyRedacted
		}
		b.WriteString(masked)
		…
	}
	return b.String()
}
```

**为什么这么切**：

- **口径必须与 DSN 那条一致** —— `internal/pgdsn.Passwords` 是**全行扫描**的
  ⇒ 新规则也要处理**整行里的每一个** `key=value` 片段（不是一个）。
- **片段之间用空白分隔** —— 配置文件本来就要求「一行一个开关」
  ⇒ 空白分隔的 token 就是「一个开关」；
  分隔符**原样保留**（行里的结构看得出来 ⇒ 诊断价值）。
- **一个片段只切键与值之间那一个 `=`** —— 值里可以带 `=`
  （base64 尾部 `==`）⇒ 后面的 `=` 属于**值**，不能切。
- ⚠️ **`maskTail`（额外加的一条）** —— 凭据值里**带空格**时
  （`control-secret=my secret`），后半截 `secret` 落在**另一个 token** 里
  ⇒ 那个 token 没有 `=` ⇒ 认不出键名 ⇒ 一并抹成 `***`（**宁可多抹**）。
  ⇒ 这条是简报没点名、但同类的漏法 ⇒ 自己补上了。

#### 缺口 2 · 「具体开关名白名单」⇒ 换成**规则 A（键名含凭据词）**

**改法**（`internal/cliconf/cliconf.go`）：

```go
// credentialKeyWords 是「**键名里含它 ⇒ 值就是凭据**」的词表（**规则 A**）。
//
// ⚠️ **要加词往这儿加** —— 表 + isSensitiveKey 里的匹配函数,加一行即可。
var credentialKeyWords = []string{
	"secret",
	"token",
	"password",
	"passwd",
	"passphrase",
	"apikey",
	"api-key",
	"key",
	"credential",
	"auth",
}

// isSensitiveKey 判断键名是不是「含凭据词」（**规则 A**）。
func isSensitiveKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.TrimLeft(k, "-")
	for _, w := range credentialKeyWords {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}
```

**为什么**：

- ① **与本包自己的设计原则冲突** —— `internal/cliconf` 的包文档写着
  「⚠️ **本包只做解析,不懂任何具体的开关名** —— 开关有哪些、默认值是什么,归各自的命令管。」
  ⇒ 上一版把 `control-secret` 这种**具体开关名**写进表里，就破了这条。
- ② **具体开关名永远列不全** ⇒ 将来新造一个凭据开关 = 开一个泄漏口
  （`credential` / `auth` / `-passphrase` 都会漏 —— 协调方探针实测就是这三类漏的）。
- **词表放在 `internal/cliconf` 本包** —— 它认的是「**配置文件的结构化 `key=value`**」
  ⇒ 与 `internal/imgapi` 那个「上游正文里的任意文本」不是一回事
  ⇒ **不把 cliconf 挂到 imgapi 上**（纯协议包，反向依赖不合适）。
- **误抹面与 `internal/imgapi` 的 `secretLabelPattern` 同款** —— `monkey=` / `valid=` 之类也会被抹
  ⇒ 卡片方向是「**宁可多抹一点散文,也不能漏凭据**」⇒ **认**，不必缩小。
  （实测：`monkey=placeholder-monkey` ⇒ `monkey=***`。）
- ⚠️ **规则里没有具体开关名** ⇒ 将来新造的同类开关**自动**被覆盖。

#### 规则 B · 「值是带凭据的代理地址」⇒ 判定放进 `internal/util`（协调方放行的两个文件）

**改法**（`internal/util/redact.go`）：

- 把「代理长什么样」的知识抽成**一个**内部函数 `analyzeProxy(raw) proxyInfo`
  ⇒ `RedactProxy` / `HasProxyCredentials` / `RedactProxyCredentials` **三个导出函数共用它**
  ⇒ **形状知识只有一份**（X-6 的教训：两份手工对齐的实现迟早漂）。
- 新导出两个函数（**语义与用法都写进注释**，供 X-10 直接复用）：

```go
// HasProxyCredentials 判断 raw 是不是「**带凭据**的代理地址」。
func HasProxyCredentials(raw string) bool

// RedactProxyCredentials 把 raw 里的**代理口令**抹掉,其余**原样保留**。
func RedactProxyCredentials(raw string) (string, bool)
```

**为什么这么放 / 为什么长这样**：

- ⚠️ **四段式判定不许在 cliconf 里另写一份** —— `internal/util` 才是代理形状的唯一 owner
  ⇒ 协调方放行改 `internal/util/redact.go` ⇒ 形状知识**只有一份**。
- ⚠️ **不能拿 `util.RedactProxy` 的返回值当「有没有凭据」的判定器** ——
  它对**认不出来**的形态返回 `***` ⇒ 那样**每个普通值**都会被抹成 `***`
  ⇒ 诊断价值全失 ⇒ 必须有一个**只回答是 / 不是**的判定器
  ⇒ 这就是 `HasProxyCredentials` 的由来（它**只**回答是 / 不是）。
- ⚠️ **`RedactProxyCredentials` 为什么单独一个函数** —— `RedactProxy` 是**保守版**：
  认不出来的写法一律 `***`，**并且抹掉 query / fragment**。
  而配置文件里的 DSN **带 query**（`?sslmode=disable`）
  ⇒ 直接用 `RedactProxy` 会把 query 一起抹掉 ⇒ 诊断价值损失。
  ⇒ 新函数**只抹口令**，host / port / 用户名 / path / query / fragment **一律原样保留**。
- ⚠️ **`internal/util` 仍然是 stdlib-only 叶子包** —— 本轮**没有**在里面 import 任何 `internal/*` 包
  （只用了 `net/url` + `strings`）⇒ `internal/cliconf → internal/util` **不成环**。
- ⚠️ **`RedactProxy` 的既有行为一个字没改** —— 它的输出由 `internal/util` 原有测试逐条钉住
  （`TestRedactProxy_*` 全部仍绿）⇒ X-6 已验收的行为**没有回退**。

**三条规则的分工**（`redactLine` 里的顺序）：

```go
func redactLine(line string) string {
	line = redactFragments(line)   // ① 逐个片段:规则 A（键名含凭据词）+ 规则 B（值是带凭据的代理地址）
	line = redactUserinfo(line)    // ② URL 形态的 userinfo → [口令已隐藏]
	for _, pw := range pgdsn.Passwords(line) { // ③ 其余 DSN 形态 → 逐字替换
		…
	}
	return line
}
```

⚠️ **① 要在 ②③ 之前** —— 规则 B 认的是「带凭据的地址」，DSN 也是这种地址
⇒ ① 用的是「**保住 query**」的那一版抹法 ⇒ query 不丢；②③ 再收尾。

### 10.2 新用例的真实输出

**新增用例**（`internal/cliconf/cliconf_test.go`）：

| 用例 | 钉住什么 |
|---|---|
| `TestConfigFileArgs_BadLineScansEveryFragment` | ① 一行里挤了多个开关（`foo=bar control-secret=…`）② `credential=` ③ `auth=` ④ `proxy-passphrase=` —— 四个占位值都不许出现在错误文本里 |
| `TestConfigFileArgs_BadLineKeepsNonSensitiveValues` | **不许误抹**：`proxy-file=proxies.txt` / `proxy=1.2.3.4:8080` / `accounts-dsn=postgres://127.0.0.1:1/db` 三处**原样保留** |

**新增用例**（`internal/util/redact_test.go`）：
`TestHasProxyCredentials`（12 个形态的「是 / 不是」判定）
与 `TestRedactProxyCredentials_KeepsEverythingElse`（只抹口令、query 与 host 一个字都不丢）。

⚠️ **每个用例一个文件** —— `ConfigFileArgs` 遇到**第一个**非法行就返回
⇒ 多个非法行写同一个文件时，后面的根本不会被回显 ⇒ 断言**恒真**、测不出东西。

**干净拷贝上的真实运行输出：**

```
$ go test ./internal/cliconf/ -count=1 -v -run 'TestConfigFileArgs_BadLine'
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
--- PASS: TestConfigFileArgs_BadLineReportsLineNumber (0.00s)
--- PASS: TestConfigFileArgs_BadLineNeverEchoesDSNPassword (0.00s)
--- PASS: TestConfigFileArgs_BadLineNeverEchoesKeywordValuePassword (0.00s)
ok  	gptrgtry/internal/cliconf	0.969s
```

**打到真实代码上的探针输出（脱敏后的真实错误文本）：**

```
原文: foo=bar control-secret=placeholder-multi-secret
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "foo=bar control-secret=***"

原文: credential=placeholder-credential
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "credential=***"

原文: auth=placeholder-auth
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "auth=***"

原文: proxy-passphrase=placeholder-passphrase
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "proxy-passphrase=***"

原文: proxy=1.2.3.4:8080:bob:placeholder-proxy-pw
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "proxy=1.2.3.4:8080:bob:xxxxx"

原文: proxy=http://bob:placeholder-proxy-pw@1.2.3.4:8080
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "proxy=http://[口令已隐藏]@1.2.3.4:8080"

原文: control-secret=YWJjZA==
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "control-secret=***"

原文: proxy-file=proxies.txt
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "proxy-file=proxies.txt"

原文: proxy=1.2.3.4:8080
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "proxy=1.2.3.4:8080"

原文: accounts-dsn=postgres://127.0.0.1:1/db
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "accounts-dsn=postgres://127.0.0.1:1/db"

原文: accounts-dsn=postgres://u:placeholder-secret-pw@127.0.0.1:1/db?sslmode=disable
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "accounts-dsn=postgres://[口令已隐藏]@127.0.0.1:1/db?sslmode=disable"

原文: accounts-dsn=host=127.0.0.1 port=5432 password=placeholder-secret-pw dbname=gptrgtry
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "accounts-dsn=host=127.0.0.1 port=5432 password=[口令已隐藏] dbname=gptrgtry"

原文: monkey=placeholder-monkey
错误: 配置文件 …\gateway.conf 第 1 行不是开关(要以 - 开头): "monkey=***"
```

⚠️ 探针/用例**只断言真实值不出现 / 该保留的还在**，**不**断言「`***` 出现没出现」。

### 10.3 变异证据表（本轮 3 条：2 条新的 + 上一版那条保留）

三条变异都在**仓库外的干净拷贝**上做：
`git archive HEAD | tar -x -C <临时目录>/repo`（⚠️ **多套了一层 `repo`** ——
`go` 在系统临时根目录下会忽略 `go.mod`，golang.org/issue/26708）。
还原用**重新导出**（**绝不用** `git checkout --` / `git restore`），临时目录**用完即删**。
⚠️ 本机 `git archive` 导出的是 **CRLF**（上一轮我误判成 LF，这里更正）⇒
锚点都是**单行**、不含换行符 ⇒ 行尾差异不影响命中数。

#### 变异 M1（**新**）· 缺口 1：把「全行扫描」退回成「只切第一个 `=`」

| 项 | 内容 |
|---|---|
| 锚点原文 | `return c == ' ' \|\| c == '\t' \|\| c == '\r' \|\| c == '\n'`（`isSpaceByte`） |
| 锚点命中数 | **1** |
| 改成了什么 | `return false`（⇒ 整行不再按空白切分 ⇒ 退回成「整行当一个片段，只切第一个 `=`」） |
| 编译 | `go build ./...` → **BUILD_OK** |
| 红在哪个用例 | `internal/cliconf` 的 `TestConfigFileArgs_BadLineScansEveryFragment` —— **只有「一行里挤了多个开关」那个子用例红**（其余三个子用例与其它用例仍绿 ⇒ 精准命中缺口 1） |
| 失败输出行 | `cliconf_test.go:211: 错误文本里有凭据: "… 第 1 行不是开关(要以 - 开头): \"foo=bar control-secret=placeholder-multi-secret\""`<br>`--- FAIL: TestConfigFileArgs_BadLineScansEveryFragment/一行里挤了多个开关 (0.00s)` |
| 还原后 sha1 | `internal/cliconf/cliconf.go` = `24deae1c335539604799244c344c8957aed0134a`（**一致**） |

#### 变异 M2（**上一版那条，保留**）· 规则 A：让凭据词表整体失效

| 项 | 内容 |
|---|---|
| 锚点原文 | `k := strings.ToLower(strings.TrimSpace(key))`（`isSensitiveKey` 的第一行） |
| 锚点命中数 | **1** |
| 改成了什么 | `k := ""`（⇒ 规则 A 恒假） |
| 编译 | `go build ./...` → **BUILD_OK** |
| 红在哪个用例 | `TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials` 的「节点注册密钥」「粘性网关口令」两个子用例<br>+ `TestConfigFileArgs_BadLineScansEveryFragment` 的**全部四个**子用例 |
| 失败输出行 | `cliconf_test.go:144: 错误文本里有凭据: "… \"control-secret=placeholder-control-secret\""`<br>`cliconf_test.go:144: 错误文本里有凭据: "… \"proxy-token=placeholder-proxy-token\""`<br>`cliconf_test.go:211: 错误文本里有凭据: "… \"foo=bar control-secret=placeholder-multi-secret\""` / `"credential=placeholder-credential"` / `"auth=placeholder-auth"` / `"proxy-passphrase=placeholder-passphrase"` |
| 还原后 sha1 | `internal/cliconf/cliconf.go` = `24deae1c335539604799244c344c8957aed0134a`（**一致**） |

⚠️ 这条**仍是上一版那条**（锚点与改法一字未变）⇒ 上一版的证据**继续有效**，
且现在它证明的是**规则 A**（而不是上一版的「具体开关名白名单」）。

#### 变异 M3（**新**）· 规则 B：让「带凭据的代理地址」判定恒假

| 项 | 内容 |
|---|---|
| 锚点原文 | `return info.hasCred`（`internal/util/redact.go` 的 `HasProxyCredentials`） |
| 锚点命中数 | **1** |
| 改成了什么 | `return false && info.hasCred`（⇒ 规则 B 恒假；⚠️ 写成 `return false` 会让 `info` 变成「declared and not used」⇒ **编译失败 = 假红**，所以保留了引用） |
| 编译 | `go build ./...` → **BUILD_OK** |
| 红在哪个用例 | `internal/cliconf` 的 `TestConfigFileArgs_BadLineNeverEchoesNonDSNCredentials/代理口令(四段式)`<br>+ `internal/util` 的 `TestHasProxyCredentials` 的 5 个「有凭据」子用例 |
| 失败输出行 | `cliconf_test.go:144: 错误文本里有凭据: "… \"proxy=1.2.3.4:8080:bob:placeholder-proxy-pw\""`<br>`redact_test.go:177: HasProxyCredentials("http://bob:placeholder-pass@1.2.3.4:8080")=false,想要 true`（另 4 个形态同样红） |
| 还原后 sha1 | `internal/util/redact.go` = `7d7bf20faf48318ffb75fd63bbdee88eeda71c55`（**一致**）<br>`internal/cliconf/cliconf.go` = `24deae1c335539604799244c344c8957aed0134a`（**一致**）<br>`internal/cliconf/cliconf_test.go` = `379cd86559a06cf2a4662696ed1567363cc5a873`（**一致**）<br>`internal/util/redact_test.go` = `17c57afc0a668041cd2aeb1cd827050fbd5e5a91`（**一致**） |

### 10.4 验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
$ go build ./...
(无输出 = 成功)

$ go vet ./...
(无输出 = 成功)

$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.920s
ok  	gptrgtry/cmd/gateway	6.394s
ok  	gptrgtry/cmd/regtest	0.945s
ok  	gptrgtry/internal/auth	0.342s
ok  	gptrgtry/internal/browserfp	0.783s
ok  	gptrgtry/internal/cliconf	1.243s
ok  	gptrgtry/internal/control	0.750s
ok  	gptrgtry/internal/control/agent	2.843s
ok  	gptrgtry/internal/control/master	3.278s
ok  	gptrgtry/internal/fingerprint	0.691s
ok  	gptrgtry/internal/gateway	0.546s
ok  	gptrgtry/internal/httpclient	0.967s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	1.600s
ok  	gptrgtry/internal/mailbox	2.289s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pgdsn	0.728s
ok  	gptrgtry/internal/pkce	0.696s
ok  	gptrgtry/internal/pool	6.312s
ok  	gptrgtry/internal/pool/authrefresh	0.234s
ok  	gptrgtry/internal/pool/errmap	0.921s
ok  	gptrgtry/internal/pool/imgquota	0.337s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	0.315s
ok  	gptrgtry/internal/pool/sqlite	4.058s
ok  	gptrgtry/internal/prooftoken	0.843s
ok  	gptrgtry/internal/proxy	0.257s
ok  	gptrgtry/internal/register	0.323s
ok  	gptrgtry/internal/sentinel	0.381s
ok  	gptrgtry/internal/so	0.682s
ok  	gptrgtry/internal/token	0.209s
ok  	gptrgtry/internal/totp	0.588s
ok  	gptrgtry/internal/turnstile	1.146s
ok  	gptrgtry/internal/usage	0.260s
ok  	gptrgtry/internal/util	0.897s
```

**全绿。**

### 10.5 `git show :<file> | gofmt -d` 的结果

```
$ git show :internal/cliconf/cliconf.go      | gofmt -d
(无输出)
$ git show :internal/cliconf/cliconf_test.go | gofmt -d
(无输出)
$ git show :internal/util/redact.go          | gofmt -d
(无输出)
$ git show :internal/util/redact_test.go     | gofmt -d
(无输出)
```

⇒ 四个文件的**索引版**全部 gofmt 干净（工作区 CRLF、索引 LF ⇒ 一律看索引版）。
⚠️ 过程记录：本轮第一版的注释里有「`//` + 三空格缩进」的续行写法与未对齐的 struct 字段，
`gofmt -d` **有真实差异** ⇒ 依简报「只有显示真实差异时才格式化」，
把**索引版**取出 → `gofmt` → 写回 → 重新 `git add`（**只对这四个文件**），
**没有对全仓跑 `gofmt -w`**。

### 10.6 改动边界自检

```
$ git diff --name-only 15999d7..b419376
internal/cliconf/cliconf.go
internal/cliconf/cliconf_test.go
internal/util/redact.go
internal/util/redact_test.go
```

⇒ **本轮代码改动边界干净**：只有简报允许的那 4 个文件（＋本报告文件）。
⚠️ `internal/imgapi/**`、`internal/proxy/**`、`internal/pool/**`、`cmd/gateway/main.go`、
账本状态行、卡片状态 —— **一个都没动**。
（`15999d7..HEAD` 的完整清单里另有协调方自己在 `9c9ec48` 落的
`docs/orchestration/status.json` 与 `docs/orchestration/tasks/P5-3.md`，**不是我改的**。）

### 10.7 过度脱敏清单（**哪些会被抹、哪些原样保留**）

#### 会被**整段抹成 `***`**（规则 A：键名含凭据词）

- 键名含 `secret` / `token` / `password` / `passwd` / `passphrase` / `apikey` / `api-key` /
  `key` / `credential` / `auth` 任一 ⇒ **整段值抹掉**。
- 覆盖：`control-secret` / `proxy-token` / `credential` / `auth` / `proxy-passphrase` /
  `apikey` / `xapi-key` / `*-credential` / `-auth` / …… 以及将来新造的同类开关。
- ⚠️ **同款误抹**（与 `internal/imgapi` 的 `secretLabelPattern` 同款，**认**）：
  - `monkey=…`（含 `key`）⇒ 抹
  - `valid=…`? —— 不含上表任一词（`valid` 里没有 `auth`/`key`…）⇒ **不抹**
  - `tokens-dsn=postgres://…`（含 `token`）⇒ 抹 ⇒ **诊断价值损失**：
    看不到 host/db 了（只看到 `tokens-dsn=***`）⇒ 安全方向，**已认**
  - `keyboard=` / `keymap=` 之类 ⇒ 抹
- ⚠️ **凭据值里带空格** ⇒ 空格之后没有 `=` 的碎片**一并抹成 `***`**（`maskTail`）。

#### 会被**只抹口令**（规则 B：值是带凭据的代理地址）

| 输入 | 输出 |
|---|---|
| `proxy=1.2.3.4:8080:bob:pw` | `proxy=1.2.3.4:8080:bob:xxxxx` |
| `proxy=http://bob:pw@1.2.3.4:8080` | `proxy=http://[口令已隐藏]@1.2.3.4:8080`（userinfo 整段被 ② 抹掉 ⇒ 用户名也没了） |
| `postgres://u:pw@host/db?sslmode=disable` | `postgres://[口令已隐藏]@host/db?sslmode=disable`（**query 留住**） |
| `[::1]:8080:bob:pw`（IPv6 四段式，形状认不准） | `***`（**整段**） |
| `bob:pw@1.2.3.4:8080`（裸 user:pass@host:port） | `bob:xxxxx@1.2.3.4:8080` |

#### **原样保留**（诊断价值）

- `proxy-file=proxies.txt`（文件路径）
- `proxy=1.2.3.4:8080`（没有凭据的代理地址）
- `accounts-dsn=postgres://127.0.0.1:1/db`（没有凭据的 DSN）
- `http://1.2.3.4:8080`（没有凭据的带协议地址）
- `bob@1.2.3.4:8080`（**只有用户名** ⇒ 用户名不是秘密）
- `[::1]:8080`（IPv6 无凭据）
- 任何**认不出代理形状**的值（普通文字、库名、中文说明）
  ⇒ ⚠️ 这也是**已知边界**：若某个凭据长得完全不像代理地址
  （例如 `control-secret` 的值是 `1.2.3.4:8080`），**规则 B 不会**抹它
  ⇒ 但**规则 A 会**（键名含凭据词）⇒ 双保险。

### 10.8 本轮**没有**验证到的部分

1. ⚠️ **非 DSN 凭据只在「解析器层」（`internal/cliconf`）验过** ——
   端到端层（配置文件 → `cmd/gateway` 的 `exitCode` → stderr）**没有**针对非 DSN 凭据的新断言
   ⇒ 详见 §10.9。
2. ⚠️ **规则 A 的词表没有穷举未来的开关名** ⇒ 新造一个**不含**上表任一词的凭据开关
   （例如 `-credential` 之外的 `-cred`、`-pass`、`-sig`…）**仍会原样回显**
   ⇒ 这是**按协调方裁决的方向**（词表 + 可扩展）做的，**不是**我自选的方向
   ⇒ 若将来要更严，得改**词表**（注释里写清了「要加词往哪儿加」）。
3. ⚠️ **过度脱敏的具体边界没有逐一枚举** —— 只实测了简报点名的三处 + 一处 `monkey=`；
   §10.7 那张表是**按代码推演**的（不是逐条跑出来的）。
4. ⚠️ **`internal/util` 的新函数没有在 X-10 的使用场景下验过** ——
   X-10 要复用 `HasProxyCredentials` / `RedactProxyCredentials` ⇒ 那边的用法**未验**。
5. ⚠️ **`RedactProxy` 的行为没变**这件事只由**它原有的测试**证明
   （`internal/util` 的 `TestRedactProxy_*` 全绿）⇒ 没有新增「行为不变」的回归用例。
6. ⚠️ **本轮没有 Postgres 相关改动** ⇒ T53.23 ② / T53.25 仍是 **SKIP**（依旧**没验过**）。
7. ⚠️ **本轮没有 `go test -race`**（本机没有 gcc）。
8. ⚠️ **没有 push、没有改写 git 历史、没有 `git reset` / `git add -A` / `git commit -a` / `--amend`**
   —— 本轮只有两个提交：`b419376`（代码）+ 本报告文件。
9. ⚠️ **本机 `git archive` 导出 CRLF**（上一轮报告里我写「本机导出 LF」是**误判** —— 当时的检测命令不可靠）
   ⇒ 本轮的锚点都是**单行**、不含换行符 ⇒ 不受影响；**跨行**的锚点在本机必须写成 `\r\n`。

### 10.9 对上一轮「顾虑 1（端到端层没补新断言）」的答复

- **协调方裁决**：端到端那条链（解析错误 → `cmd/gateway` 的 `exitCode` → stderr）
  **已由上一轮那条端到端用例**（`TestConfigFileWithoutDashNeverLeaksDSNPassword`）证明
  ⇒ 本轮**不要求**再加端到端用例 ⇒ **不进本轮**。**同意，不补。**
- ⚠️ **但边界要写清**：**非 DSN 凭据（代理口令 / 节点注册密钥 / 粘性网关口令）
  目前只在解析器层（`internal/cliconf` 的 `ConfigFileArgs`）验过** ——
  端到端层**没有**针对它们的专门断言。
  ⇒ 那条链上「解析器的错误文本 ⇒ stderr」的搬运逻辑**已被上一轮那条端到端用例证明**
  ⇒ 剩下没验的只是「非 DSN 凭据的那几条**新规则**是否也在链上」
  —— 而它们与 DSN 那条走的是**同一个** `redactLine` ⇒ 同一个错误文本 ⇒ 同一条搬运路径。
  ⇒ 风险很低，但**严格说没验**。


