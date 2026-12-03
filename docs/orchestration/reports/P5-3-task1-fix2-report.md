# P5-3 · Task 1 修复轮 2/5 报告

> 范围：**只关 N-1（Important）与 N-4（Minor）** —— 都是「接口注释 + 一条契约用例」。
> **实现代码一个字都没改**（协调方已拍板：不加过期守卫、不加租约类型校验）。
>
> - 依据简报：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-1-fix2-brief.md`
> - 依据复评：`docs/orchestration/reports/P5-3-task1-fix1-review.md` §2 N-1 / N-4

---

## 1. 改了什么

### 1.1 `internal/pool/store.go` —— 只改 `SetStatusGuarded` 的注释（**实现一行未动**）

**改前**（`store.go:316~318`，原文照抄）：

```go
	// ⚠️ **令牌对不上 ⇒ pool.ErrLeaseLost** —— 与 RenewLease / ReleaseLease 同一个口径。
	// ⚠️ **这是「维护租约」专用的原语** —— 请求租约(in_use 的号)不要用它。
	// ⚠️ **事务内可调用** —— 同一个口径。
```

**改后**（原文照抄）：

```go
	// ⚠️ **令牌对不上 ⇒ pool.ErrLeaseLost** —— 与 RenewLease / ReleaseLease 同一个口径。
	//
	// ⚠️ **只核对 `lease_token`,不核对租约是否过期** —— 与 `ReleaseMaintenance` 同口径。
	//   ⇒ 「已过期但**还没被别人接管**」的租约**仍然可以落状态**(返回 nil);
	//   ⇒ 「已过期**且已被接管**」⇒ 令牌对不上 ⇒ `pool.ErrLeaseLost`(ABA 防护)。
	//   ⚠️ **为什么不过期也能安全落状态**:过期只说明「持有人在 TTL 内没回来」,
	//     **不**说明「已经有别人接管了同一个号」—— 接管必然换掉令牌,
	//     而那一条已经被上面的令牌守卫挡住 ⇒ 不构成重复借出。
	//   ⚠️ **这是契约,不是实现细节**:实现**不许**在这里加过期守卫
	//     (那会让「过期后能否收尾」有两种语义,worker 会拿到一个
	//     看起来像「租约被抢」的假 `pool.ErrLeaseLost`),
	//     且两套实现会静默分叉 —— 契约套件的 **T53.14** 把这条钉住。
	//
	// ⚠️ **实现不校验租约类型** —— 拿**请求租约**(in_use 的号)的令牌调它
	//   **也会成功**(并把那个请求租约清掉)。
	//   ⇒ **调用方自己保证只用维护租约的令牌**;
	//   授权即「持有令牌」(请求路径本来就有 `ReleaseLease` 这个能力)⇒ 不新增越权面。
	// ⚠️ **事务内可调用** —— 同一个口径。
```

**对应关系**：

| finding | 改动 |
|---|---|
| **N-1**（注释没说「过不过期」） | 新增「⚠️ **只核对 `lease_token`,不核对租约是否过期** —— 与 `ReleaseMaintenance` 同口径」段，并把**两条边界**写明（过期未被接管 ⇒ 仍可落状态 / 过期且已被接管 ⇒ `ErrLeaseLost`） |
| **N-4**（注释比实现强：宣称「维护租约专用」但实现不校验类型） | 把「⚠️ **这是「维护租约」专用的原语** —— 请求租约(in_use 的号)不要用它。」改成「⚠️ **实现不校验租约类型** —— 拿**请求租约**(in_use 的号)的令牌调它**也会成功**(并把那个请求租约清掉)⇒ **调用方自己保证只用维护租约的令牌**」 |

⚠️ `store.go` 里**其它**方法的注释与签名、`SetStatus` / `ReleaseMaintenance` / `AcquireLease` 等**一个字都没动**；
`internal/pool/sqlite/sqlite.go`、`schema.sql`、`internal/pool/{refresh,lease,quota,expiry}.go`、
`internal/pool/sqlite/sqlite_test.go`、`docs/orchestration/tasks/P5-3.md` **全部未改**（见 §3.4 的 `git status` 证据）。

### 1.2 `internal/pool/pooltest/suite.go` —— 新增 T53.14（**已有的 T53.1~T53.13 一条未改**）

在 `runMaintenanceCases` 末尾、T53.13 之后追加一条子用例（完整代码见 §2）。

---

## 2. T53.14 的用例代码（完整照抄）

```go
	t.Run("T53.14 落状态不核对过期", func(t *testing.T) {
		s, clk := open(t)
		id := insertAccount(t, s, "maint-guarded-expired", pool.StatusNeedRefresh)

		claims, err := s.ClaimForMaintenance(ctx, []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)
		if err != nil {
			t.Fatalf("认领维护租约 id=%d: %v", id, err)
		}
		// ⚠️ 认领数必须 == 1 —— 否则这条用例证明不了任何事。
		if len(claims) != 1 {
			t.Fatalf("维护认领数 = %d,想要 1", len(claims))
		}

		// ⚠️ **推注入的时钟,不是 sleep** —— 把实现自己的时钟推过租约的 TTL。
		clk.Advance(2 * time.Minute)

		// ⚠️ **过期但还没被接管** ⇒ 落状态**必须成功** ——
		//   SetStatusGuarded 只核对 lease_token,不核对租约是否过期(与 ReleaseMaintenance 同口径)。
		if err := s.SetStatusGuarded(ctx, id, pool.StatusFresh, time.Time{}, "续期完成", claims[0].Token); err != nil {
			t.Fatalf("过期但未被接管的租约落状态的错误 = %v,想要 nil(id=%d)", err, id)
		}

		// ⚠️ 不许只看返回值 —— 状态**真的**要落成 fresh。
		a, err := s.GetAccount(ctx, id)
		if err != nil {
			t.Fatalf("取账号 id=%d: %v", id, err)
		}
		if a.Status != pool.StatusFresh {
			t.Fatalf("过期租约落状态后的状态 = %q,想要 %q(id=%d)", a.Status, pool.StatusFresh, id)
		}
		// ⚠️ **不许**在落状态之后再 ReleaseMaintenance ——
		//   SetStatusGuarded **消费**租约 ⇒ 再归还会拿到 ErrLeaseLost(那是 N-6 的语义,不是这条用例要钉的)。
	})
```

**逐条对照简报 §4 的要求**：

| 要求 | 本用例 |
|---|---|
| 名字 `T53.14 落状态不核对过期` | ✅ 完全一致 |
| `insertAccount(t, s, "<名字>", pool.StatusNeedRefresh)` | ✅ `maint-guarded-expired` / `StatusNeedRefresh` |
| `ClaimForMaintenance(..., []pool.Status{pool.StatusNeedRefresh}, 10, time.Minute)` | ✅ |
| **断言认领数 == 1** | ✅ 有（`len(claims) != 1` ⇒ `t.Fatalf`） |
| `clk.Advance(2 * time.Minute)`（**不许 time.Sleep**） | ✅ 用注入的时钟；全程无 `time.Sleep` |
| 用**原令牌**调 `SetStatusGuarded` | ✅ `claims[0].Token` |
| 断言返回 `nil`（不是 `ErrLeaseLost`） | ✅ `err != nil` ⇒ Fatalf |
| 再断言状态**真的**落成 `fresh`（读回来） | ✅ `GetAccount` 读回比 `a.Status != pool.StatusFresh` |
| **不许**落完状态再 `ReleaseMaintenance` | ✅ 没有 |
| **不许**用 SQLite 专属 SQL / 实现细节 | ✅ 只用 `pool.Store` 公开方法 + 注入的 `clk` ⇒ Task 3 的 Postgres 实现可原样跑 |

---

## 3. 验收命令的真实输出

> 所有 `go test` 之前都执行了
> `unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID`
> （测试全部离线，不访问任何真实域名；凭据一律占位值 `test-access-token` / `test-refresh-token` / `*@example.invalid`）。

### 3.1 `go build ./... && go vet ./...`

```
BUILD OK
VET OK
```

### 3.2 `go test ./internal/pool/... ./internal/token/... ./internal/usage/... -count=1`

```
ok  	gptrgtry/internal/pool	4.950s
ok  	gptrgtry/internal/pool/authrefresh	0.179s
ok  	gptrgtry/internal/pool/errmap	0.449s
ok  	gptrgtry/internal/pool/imgquota	0.175s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.614s
ok  	gptrgtry/internal/token	1.510s
ok  	gptrgtry/internal/usage	1.501s
```

### 3.3 `go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v`（十四条子用例逐条 PASS）

```
=== RUN   TestStoreSuite
=== RUN   TestStoreSuite/T53.1_基本_CRUD
=== RUN   TestStoreSuite/T53.2_状态与计数
=== RUN   TestStoreSuite/T53.3_原子领号
=== RUN   TestStoreSuite/T53.4_租约归还与续租
=== RUN   TestStoreSuite/T53.5_到期回收(维护租约不许被误伤)
=== RUN   TestStoreSuite/T53.6_维护认领
=== RUN   TestStoreSuite/T53.7_维护认领互斥
=== RUN   TestStoreSuite/T53.8_维护归还
=== RUN   TestStoreSuite/T53.9_维护租约可过期
=== RUN   TestStoreSuite/T53.10_事务内可调用
=== RUN   TestStoreSuite/T53.11_维护不碰_fresh
=== RUN   TestStoreSuite/T53.12_落状态带租约守卫
=== RUN   TestStoreSuite/T53.13_归还不核对过期
=== RUN   TestStoreSuite/T53.14_落状态不核对过期
--- PASS: TestStoreSuite (0.60s)
    --- PASS: TestStoreSuite/T53.1_基本_CRUD (0.05s)
    --- PASS: TestStoreSuite/T53.2_状态与计数 (0.10s)
    --- PASS: TestStoreSuite/T53.3_原子领号 (0.07s)
    --- PASS: TestStoreSuite/T53.4_租约归还与续租 (0.08s)
    --- PASS: TestStoreSuite/T53.5_到期回收(维护租约不许被误伤) (0.07s)
    --- PASS: TestStoreSuite/T53.6_维护认领 (0.02s)
    --- PASS: TestStoreSuite/T53.7_维护认领互斥 (0.03s)
    --- PASS: TestStoreSuite/T53.8_维护归还 (0.02s)
    --- PASS: TestStoreSuite/T53.9_维护租约可过期 (0.02s)
    --- PASS: TestStoreSuite/T53.10_事务内可调用 (0.04s)
    --- PASS: TestStoreSuite/T53.11_维护不碰_fresh (0.02s)
    --- PASS: TestStoreSuite/T53.12_落状态带租约守卫 (0.02s)
    --- PASS: TestStoreSuite/T53.13_归还不核对过期 (0.02s)
    --- PASS: TestStoreSuite/T53.14_落状态不核对过期 (0.02s)
PASS
ok  	gptrgtry/internal/pool/sqlite	1.738s
```

### 3.4 M82 回归 + 全仓 + 格式

```
$ go test ./internal/pool/sqlite/ -count=1 -run TestSetStatus_NonInUseWithResidualTokenClearsLease -v
=== RUN   TestSetStatus_NonInUseWithResidualTokenClearsLease
--- PASS: TestSetStatus_NonInUseWithResidualTokenClearsLease (0.07s)
PASS
ok  	gptrgtry/internal/pool/sqlite	1.215s
```

```
$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.507s
ok  	gptrgtry/cmd/gateway	5.516s
ok  	gptrgtry/cmd/regtest	0.904s
ok  	gptrgtry/internal/auth	0.262s
ok  	gptrgtry/internal/browserfp	0.726s
ok  	gptrgtry/internal/cliconf	0.816s
ok  	gptrgtry/internal/control	0.760s
ok  	gptrgtry/internal/control/agent	2.199s
ok  	gptrgtry/internal/control/master	2.543s
ok  	gptrgtry/internal/fingerprint	0.756s
ok  	gptrgtry/internal/gateway	0.478s
ok  	gptrgtry/internal/httpclient	0.911s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	1.106s
ok  	gptrgtry/internal/mailbox	1.780s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.690s
ok  	gptrgtry/internal/pool	5.240s
ok  	gptrgtry/internal/pool/authrefresh	0.249s
ok  	gptrgtry/internal/pool/errmap	0.847s
ok  	gptrgtry/internal/pool/imgquota	0.198s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.691s
ok  	gptrgtry/internal/prooftoken	0.677s
ok  	gptrgtry/internal/proxy	0.193s
ok  	gptrgtry/internal/register	0.251s
ok  	gptrgtry/internal/sentinel	0.282s
ok  	gptrgtry/internal/so	0.529s
ok  	gptrgtry/internal/token	1.579s
ok  	gptrgtry/internal/totp	0.466s
ok  	gptrgtry/internal/turnstile	0.799s
ok  	gptrgtry/internal/usage	1.567s
ok  	gptrgtry/internal/util	0.561s
```

格式（**看索引**，工作区是 CRLF）：

```
$ git show :internal/pool/store.go          | gofmt -d   # 无输出
$ git show :internal/pool/pooltest/suite.go | gofmt -d   # 无输出
GOFMT CLEAN
```

改动边界（提交后）：

```
$ git diff --name-only HEAD~1 HEAD
internal/pool/pooltest/suite.go
internal/pool/store.go
docs/orchestration/reports/P5-3-task1-fix2-report.md
```

---

## 4. 变异自证（M-F2-1 · 给 `SetStatusGuarded` 加过期守卫）

### 4.1 纪律

| 纪律 | 落实 |
|---|---|
| 必须在**仓库外**的干净拷贝上做 | ✅ 临时目录 `/tmp/gptrgtry-mut-fix2/clean`，由 `git archive HEAD` 解出，再把**索引里**的 `store.go` / `pooltest/suite.go` 覆盖进去（`git show :<path>` ⇒ LF 版本）⇒ **仓库里的 `internal/**` 一个字节都没被改** |
| 锚点**字面且唯一**（命中数 ≠ 1 ⇒ 立刻中止） | ✅ 两个锚点命中数**都是 1**（见下），脚本里有 `assert count==1` ⇒ 不满足就抛异常中止，不硬改 |
| 变异必须**编译得过**（编译失败/panic = 假红，不算证据） | ✅ `go build ./...` ⇒ `BUILD OK`；`go vet ./internal/pool/...` ⇒ `VET OK` ⇒ **不是假红** |
| 还原必须**逐字节**（pristine 副本 + sha1 核对；❌ 不许 `git checkout --` / `git restore`） | ✅ 用 `cp` 从 pristine 副本还原，还原后 sha1 与原件一致（见 §4.5） |
| 临时目录**用完即删** | ✅ 做完即 `rm -rf /tmp/gptrgtry-mut-fix2` |

### 4.2 锚点原文与命中数

改的是 `internal/pool/sqlite/sqlite.go` 的 `SetStatusGuarded`（第 990~1013 行）。两个锚点：

**锚点 1（SQL 的 WHERE 子句）**

```
原文：WHERE id = ? AND lease_token = ?`,
命中数：1
```

**锚点 2（ExecContext 的实参列表 —— 同步多传一个参数，否则是运行时 SQL 错误 ⇒ 假红）**

```
原文：string(st), toDBTime(until), nullString(reason), toDBTime(now), id, leaseToken,
命中数：1
```

（`grep -c 'WHERE id = ? AND lease_token = ?' internal/pool/sqlite/sqlite.go` ⇒ `1`；
`grep -c 'string(st), toDBTime(until), nullString(reason), toDBTime(now), id, leaseToken,' …` ⇒ `1`。）

### 4.3 改成了什么

```diff
--- internal/pool/sqlite/sqlite.go   (pristine, sha1 1eaa1e2ea55dddc0ed71bc5386dea7097a77e7fd)
+++ internal/pool/sqlite/sqlite.go   (mutated)
@@ 999,1000c999,1000
< WHERE id = ? AND lease_token = ?`,
< 		string(st), toDBTime(until), nullString(reason), toDBTime(now), id, leaseToken,
---
> WHERE id = ? AND lease_token = ? AND lease_expires_at > ?`,
> 		string(st), toDBTime(until), nullString(reason), toDBTime(now), id, leaseToken, toDBTime(now),
```

（整份 diff 只有这两行 —— 其余字节完全一致，验证过 `diff` 的输出。）

### 4.4 红在哪个用例

在**变异后的仓库外拷贝**里跑共享契约套件：

```
$ cd /tmp/gptrgtry-mut-fix2/clean && go build ./... && go vet ./internal/pool/...
BUILD OK
VET OK

$ go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v
=== RUN   TestStoreSuite/T53.1_基本_CRUD
...
=== RUN   TestStoreSuite/T53.13_归还不核对过期
=== RUN   TestStoreSuite/T53.14_落状态不核对过期
    suite.go:849: 过期但未被接管的租约落状态的错误 = 租约已失效,想要 nil(id=1)
--- FAIL: TestStoreSuite (1.29s)
    --- PASS: TestStoreSuite/T53.1_基本_CRUD (0.24s)
    --- PASS: TestStoreSuite/T53.2_状态与计数 (0.10s)
    --- PASS: TestStoreSuite/T53.3_原子领号 (0.07s)
    --- PASS: TestStoreSuite/T53.4_租约归还与续租 (0.08s)
    --- PASS: TestStoreSuite/T53.5_到期回收(维护租约不许被误伤) (0.09s)
    --- PASS: TestStoreSuite/T53.6_维护认领 (0.08s)
    --- PASS: TestStoreSuite/T53.7_维护认领互斥 (0.08s)
    --- PASS: TestStoreSuite/T53.8_维护归还 (0.07s)
    --- PASS: TestStoreSuite/T53.9_维护租约可过期 (0.08s)
    --- PASS: TestStoreSuite/T53.10_事务内可调用 (0.10s)
    --- PASS: TestStoreSuite/T53.11_维护不碰_fresh (0.08s)
    --- PASS: TestStoreSuite/T53.12_落状态带租约守卫 (0.07s)
    --- PASS: TestStoreSuite/T53.13_归还不核对过期 (0.09s)
    --- FAIL: TestStoreSuite/T53.14_落状态不核对过期 (0.07s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	2.500s
```

⇒ **恰好 T53.14 变红，T53.1~T53.13 仍然全绿**。
⇒ 这**正面推翻了复评的 RX-6**（「加过期守卫 ⇒ 一个都不红」）：现在加了守卫，**T53.14 必红** ⇒ 新用例「有牙」。
⇒ 失败原因是 `pool.ErrLeaseLost`（中文错误文本「租约已失效」）—— 正是「过期守卫把「过期但未被接管」的收尾变成假 `ErrLeaseLost`」。

### 4.5 还原与 sha1 核对

```
$ cp /tmp/gptrgtry-mut-fix2/sqlite.go.pristine /tmp/gptrgtry-mut-fix2/clean/internal/pool/sqlite/sqlite.go
$ sha1sum /tmp/gptrgtry-mut-fix2/sqlite.go.pristine /tmp/gptrgtry-mut-fix2/clean/internal/pool/sqlite/sqlite.go
1eaa1e2ea55dddc0ed71bc5386dea7097a77e7fd */tmp/gptrgtry-mut-fix2/sqlite.go.pristine
1eaa1e2ea55dddc0ed71bc5386dea7097a77e7fd */tmp/gptrgtry-mut-fix2/clean/internal/pool/sqlite/sqlite.go
```

还原后套件恢复全绿：

```
$ cd /tmp/gptrgtry-mut-fix2/clean && go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1
ok  	gptrgtry/internal/pool/sqlite	1.925s
```

随后 `rm -rf /tmp/gptrgtry-mut-fix2`（临时目录已删）。
**仓库里的 `internal/pool/sqlite/sqlite.go` 自始至终没有被改动过**（`git status` 里 `internal/` 下只有 `store.go` 与 `pooltest/suite.go` 两个改动）。

---

## 5. 顾虑

1. **T53.14 与 T53.13 现在是「同一条语义的两个面」** —— T53.13 钉的是 `ReleaseMaintenance`「不核对过期」，
   T53.14 钉的是 `SetStatusGuarded`「不核对过期」。两条**独立**（各自变异的锚点不同），
   但**将来若有人只改其中一条的语义，另一条会红** —— 这是想要的行为（防止两套实现分叉），
   只是提醒 Task 3 的 Postgres 实现者：**这两个原语必须同口径**，别只照抄注释里的一半。
2. **N-4 的口径仍留着一条「靠自觉」的缝** —— 实现不校验租约类型 ⇒ 拿请求租约的令牌调 `SetStatusGuarded`
   仍会成功并清掉请求租约（复评探针 P3 实测过）。本轮只把它从「注释比实现强」改成「注释=实现」，
   **没有**加校验（协调方裁决）。⇒ **Task 2 的 worker 纪律必须写死「只用维护租约的令牌」**，
   否则在途请求的租约会被静默清掉（归还时拿到 `ErrLeaseLost`）。建议协调方把这条写进 Task 2 的 brief。
3. **`store.go` 的注释现在相当长**（`SetStatusGuarded` 这一段比原来长了约 15 行）。
   这是「接口即规格」的代价（Task 3 的 Postgres 实现要照着抄），但如果后续还有 P5-3 的原语要补，
   可以考虑把「维护租约三原语（认领/归还/落状态）的共同口径」抽成一段**共享注释**，
   避免三处各写一遍、日后改一处忘另一处。**本轮没做**（会动到 `ReleaseMaintenance` / `ClaimForMaintenance`
   的注释，超出「只改 `SetStatusGuarded` 注释」的允许范围）。
4. **`SetStatusGuarded` 消费租约**这条（N-6）本轮**没有**钉进套件 —— T53.12 里是**顺带**验到的
   （落完状态再 `ReleaseMaintenance` ⇒ `ErrLeaseLost`）。T53.14 特意**不**再调用 `ReleaseMaintenance`，
   以免把「消费租约」这条语义混进「不核对过期」这条用例里（一条用例只钉一条语义）。
   如果 Task 2 之前希望把 N-6 也独立钉住，可以另加一条 T53.15。
5. **临时目录用 `/tmp`（Git Bash ⇒ `C:\Users\admin\AppData\Local\Temp`）** —— 已删干净，
   仓库内没留任何临时辅助文件。
