# P5-3 · Task 2 修复轮 2/5 报告 —— 收口「单条归还路径的 ctx 取消缺口」(F-4)

- 卡片:`docs/orchestration/tasks/P5-3.md`(Task 2 的修复轮 2/5)
- 简报:`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-2-fix2-brief.md`(**唯一需求来源**)
- 上一轮:简报 `task-2-fix1-brief.md` · 报告 `docs/orchestration/reports/P5-3-task2-fix1-report.md` ·
  提交 `efbba21`(实现) / `d545d19`(补的到期扫描器同款用例) / `0b39314`(报告)
- 分支:`worktree-feature+p2-imgapi-fingerprint-templates`(worktree 隔离分支,无远端)
- 状态:**DONE**(顾虑见 §7)
- 日期:2026-12-04
- 提交:实现+测试 `69ebc2f` · 报告(见文末「提交清单」)

---

## 0. 一句话总结

上一轮修复轮 1/5 修的三条 Important **复评判定全部收口、本轮一个字都没动**;
本轮只补**复评留下的最后一处缺口**(F-4):

**单条归还路径**(`releaseClaim`)还在拿**可被取消的 ctx** 去归还维护租约
⇒ 网关优雅停机时,取消恰好落在**某个号正在处理**的那一刻
⇒ `database/sql` 的 ctx 检查把这次归还**直接拒掉** ⇒ **归还等于没做**
⇒ 那个号的租约挂到 TTL(续期 20 分钟 / 到期 2 分钟)
⇒ **「一次认领 ⇒ 恰好一次收尾」在这一条上仍不成立**。

**改法**:在 `releaseClaim` **内部**统一套一层 `context.WithoutCancel`
—— 一次改动覆盖全部 9 个调用点(续期 7 + 到期 2),不会漏改;
批量路径 `releaseClaims` **一个字都没动**(它本来就是对的)。

新增 **T53.30**(续期 worker:ctx 在**处理某个号的过程中**被取消 ⇒ 那个号的租约仍被归还)
+ 一条**到期扫描器同款**用例(`expiry.go` 里也有一份同形的单条归还路径);
变异 **P53-M23 / P53-M23b** 在**仓库外的干净拷贝**上复做,全部红在指定用例。

---

## 1. 交付物:改了哪些文件

| 文件 | 动作 | 改了什么 |
|---|---|---|
| `internal/pool/refresh.go` | 改 | `releaseClaim`(`:406-408`)**内部**套 `context.WithoutCancel`;补一段「为什么套在里面 / 为什么不能逐个改调用点」的注释(`:395-405`) |
| `internal/pool/expiry.go` | 改 | `releaseClaim`(`:278-280`)**内部**套 `context.WithoutCancel`;同款注释(`:266-277`) |
| `internal/pool/maintenance_test.go` | 改 | 新增 **T53.30**(`:858`)+ 到期扫描器同款用例(`:988`)+ 两个夹具(`cancelSharedState` `:945` / `cancelOnGuardedStatusStore` `:961`) |
| `docs/orchestration/reports/P5-3-task2-fix2-report.md` | **新建** | 本报告 |

⚠️ **上一轮的三条 Important 一个字都没动**(`RefreshOne` 的前置判断、`claimMaintenanceByID` 的守卫、
`releaseClaim` 的错误可见性、`releaseClaims` 的批量路径)⇒ **复评结论原样保留**。

⚠️ **不许改的文件一个字节都没动**:`internal/pool/sqlite/sqlite.go`、`internal/pool/store.go`、
`internal/pool/pooltest/suite.go`、`internal/pool/refresh_test.go`、`internal/pool/expiry_test.go`、
`internal/pool/quota_test.go`、`internal/pool/quota.go`、`internal/pool/state.go`、`internal/pool/lease.go`、
`cmd/**`、`docs/superpowers/**`、`docs/orchestration/tasks/**`、`docs/orchestration/deferred-minors.md`。

### 1.1 改动边界自检(实测输出)

```
$ git diff --name-only HEAD~1 HEAD
internal/pool/expiry.go
internal/pool/maintenance_test.go
internal/pool/refresh.go
```

⇒ **只有简报 §4 清单里的文件**。

⚠️ **按提交看边界,不能按区间看** —— 这个 worktree 上有别的执行者在并发提交(X-5 / imgapi 那条线)
⇒ 本轮只提交了一个实现提交 `69ebc2f`,`git diff --name-only HEAD~1 HEAD` 就是它的全部文件。

### 1.2 gofmt 自检(按简报 §5 的格式,看**索引**里的版本 ⇒ LF)

```
$ git show :internal/pool/refresh.go          | gofmt -d   # 空 = 干净
$ git show :internal/pool/expiry.go           | gofmt -d   # 空 = 干净
$ git show :internal/pool/maintenance_test.go | gofmt -d   # 空 = 干净
```

⇒ **三条全部无输出**(干净)。

⚠️ **工作区是 CRLF**(`core.autocrlf=true`)⇒ 直接 `gofmt -d <工作区文件>` 会把整个文件列出来
⇒ **只有索引版本(LF)的 `gofmt -d` 才作数**。

---

## 2. F-4 的收口:单条归还路径改用「不被取消的 ctx」

### 2.1 改在哪

- `internal/pool/refresh.go:406-408`(`RefreshWorker.releaseClaim`)
- `internal/pool/expiry.go:278-280`(`ExpiryScanner.releaseClaim`)

### 2.2 怎么改

```go
func (w *RefreshWorker) releaseClaim(ctx context.Context, claim Lease) error {
	return w.store.ReleaseMaintenance(context.WithoutCancel(ctx), claim.Token)
}

func (s *ExpiryScanner) releaseClaim(ctx context.Context, claim Lease) error {
	return s.store.ReleaseMaintenance(context.WithoutCancel(ctx), claim.Token)
}
```

### 2.3 为什么这样改(为什么套在 `releaseClaim` 内部,而不是逐个改调用点)

- **为什么必须改** —— 网关每次优雅停机都会用 ctx 取消 worker(`cmd/gateway` 用 ctx 取消 worker)。
  若取消恰好落在**某个号正在处理**的那一刻(上游续期调用 / 事务),
  单条归还路径就拿着**已取消的 ctx** 去写库 ⇒ `database/sql` 的 ctx 检查(`ctx.Err()`)
  **直接把它拒掉** ⇒ `ReleaseMaintenance` 返回错误 ⇒ **归还等于没做**
  ⇒ 那个号的维护租约一直挂到 TTL(续期 20 分钟 / 到期 2 分钟)才释放
  ⇒ **「一次认领 ⇒ 恰好一次收尾」在这一条上不成立**。
  (批量路径 `releaseClaims` 上一轮已经在调用点套了 `context.WithoutCancel` ⇒ 只有单条路径漏了。)
- **为什么套在函数内部** —— 单条归还的**调用点有 9 处**
  (`refresh.go` 的 跳过 / 系统级失败 / 空 token / 事务失败 / 事务内跳过 / 判死 / 判死后跳过,
  `expiry.go` 的 系统级失败 / 跳过)⇒ **逐个改调用点迟早会漏一处**,而漏掉的那一处
  恰好就是「某个号正在处理时被取消」的那条 ⇒ **一次改动覆盖全部**才是稳的。
- **为什么不改 `releaseClaims`** —— 它在调用点已经套了 `context.WithoutCancel`
  (`refresh.go:216` / `expiry.go:162`)⇒ **一个字都没动**(简报 §1 明文不许动)。
- **不变的东西**(简报 §1 的硬约束,逐条守住):
  - `ErrLeaseLost` 的语义**不变** ⇒ 仍然归 `Skipped`,**不算失败**;
  - 「一次认领 ⇒ 恰好一次收尾」的**其它分支**(成功消费 / 跳过 / 系统级失败 / 空 token)行为**一律不变**;
  - **归还失败仍然要计入 `Failed` + 进失败明细**(I-3 的收口**没有**被改回去)
    —— 本轮只改了「拿什么 ctx 去归还」,**没有**改「归还失败看不看得见」。

### 2.4 哪个用例钉住它

- **T53.30**(`TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight`)—— 钉 `refresh.go` 的那处;
- **`TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight`**(到期扫描器同款)—— 钉 `expiry.go` 的那处。

⚠️ **为什么「再认领得到」就是牙** —— 维护租约的两列(`lease_token` / `lease_expires_at`)被清空
⇒ `ClaimForMaintenanceIDs` 的守卫(`lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?`)
才认得到 ⇒ **认领得到 ⇔ 租约确实被归还了**。
反过来:若实现拿**已取消的 ctx** 去归还 ⇒ `ReleaseMaintenance` 被 ctx 检查拒掉
⇒ 租约两列还在 ⇒ 再认领**认不到** ⇒ 断言红。

---

## 3. 新用例:断言清单 + 真实输出行

### 3.1 T53.30 · worker · ctx 在**处理某个号的过程中**被取消 ⇒ 那个号的租约仍被归还

- **位置**:`internal/pool/maintenance_test.go:858`
- **函数名**:`TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight`
- **夹具**:**假续期器**(`fakeRefresher{refresh: ...}`)—— ⚠️ **取消点落在「续期器被调用的那一刻」**
  (不是 `time.Sleep` 定时取消)⇒ 此刻第一个号的**租约已经盖上**、**状态还没落**、**租约还没归还**
  ⇒ 正是「一次认领 ⇒ 恰好一次收尾」最脆的那个窗口。
- **与 T53.27 的区别**:T53.27 的取消点在「一号处理完、二号未处理」**之间** ⇒ 验**批量**路径;
  本条在「**某个号正在处理时**」⇒ 验**单条**归还路径。

**断言清单**

| # | 断言 | 判据 |
|---|---|---|
| 1 | `Sweep` 返回的 error **是 `ctx.Err()`**(取消仍然要往上传) | `errors.Is(err, ctx.Err())` |
| 2 | 续期器**只被调了 1 次**(取消之后不该再动手) | `f.calls == 1` |
| 3 | ⚠️ **牙**:取消时**正在处理**的那个号(第一个)的租约**已被归还** ⇒ **立刻能再认领** | `ClaimForMaintenanceIDs(ids[:1])` 返回 **1 条** |
| 4 | 那个号的 **status 仍是 `need_refresh`**(取消时不该落状态) | `acc.Status == StatusNeedRefresh` |
| 5 | 那个号的 **token 一个字都没变** | access/refresh token 与插入时一致 |
| 6 | ⚠️ **失败明细里没有凭据**(token / 邮箱一个字都不许出现) | 逐条扫 `rep.Failures[*].Reason` |
| 7 | ⚠️ **失败明细里没有「归还维护租约失败」** ⇒ 归还真的一次都没失败 | `!strings.Contains(reason, "归还维护租约失败")` |
| 8 | **系统级失败仍然要看得见**(不许因为「取消」就把失败也吞掉) | `rep.Failed == 1` 且 `len(rep.Failures) == 1` 且 `Failures[0].ID == ids[0]` |

**真实输出行**

```
=== RUN   TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight
--- PASS: TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight (0.03s)
```

### 3.2 到期扫描器同款(**不占 T53 编号** —— T53.20~T53.25 归 Task 4/5、T53.26~29 归修复轮 1)

- **位置**:`internal/pool/maintenance_test.go:988`
- **函数名**:`TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight`
- **为什么还要写**:`internal/pool/expiry.go` 里也有一份**同形**的单条归还路径(`releaseClaim`)
  ⇒ 不验就等于**改完没人知道对不对**(上一轮评审就是这么提的)。
- **夹具**:`cancelOnGuardedStatusStore`(内嵌 `pool.Store`,**只覆写 `WithTx` 与 `SetStatusGuarded`**)
  —— ⚠️ 到期扫描器的「处理」全在事务里(读 → 判 → 带守卫落状态)
  ⇒ 「处理某个号的过程中」= 事务里的那一刻 ⇒ 取消放在 `SetStatusGuarded` 里
  ⇒ 事务回滚(状态一个字都没变)⇒ worker 走「系统级失败 ⇒ 归还租约」那条路
  ⇒ **那正是单条归还路径**。
- **断言清单**:与 T53.30 同款(取消往上传 / **再认领得到 1 条** / status 仍是 `cooldown` /
  失败明细里没有凭据、没有「归还维护租约失败」)。

**真实输出行**

```
=== RUN   TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight
--- PASS: TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight (0.03s)
```

---

## 4. 变异自证:两条(简报只要求一条 P53-M23,另一条是同形的附加)

### 4.0 纪律与做法

- **变异与探针都在仓库外的干净拷贝上做**:
  `git archive HEAD | tar -x -C /tmp/gptrgtry-p53-fix2/base`
  ⇒ ⚠️ `git archive` 会按 `core.autocrlf=true` **导出 CRLF** ⇒ 临时拷贝统一转成 LF(423 个文件)
  ⇒ 下面的 sha1 都是 **LF 版**的;
- ⚠️ **仓库里的 `internal/**` 一个字节都没被改坏** —— 变异只发生在临时拷贝里;
- **锚点必须字面且唯一**:每次施加前先打印**命中数**,不是 1 就**立刻中止**;
- **变异必须编译得过**(`go build ./...` 通过才算数,编译失败/panic = 假红);
- **还原逐字节**:用 pristine 副本 `cp` 回去,再 `sha1sum` 核对
  (❌ **没用** `git checkout --` / `git restore`);
- **临时目录用完即删**(见 §6)。

### 4.1 P53-M23 · `refresh.go` 的单条归还路径去掉「不被取消的 ctx」

- **在哪改**:`internal/pool/refresh.go`(`RefreshWorker.releaseClaim`)
- **锚点原文**(唯一):

```go
	return w.store.ReleaseMaintenance(context.WithoutCancel(ctx), claim.Token)
```

- **命中数**:`anchor hits = 1`
- **改成了什么**:

```diff
-	return w.store.ReleaseMaintenance(context.WithoutCancel(ctx), claim.Token)
+	return w.store.ReleaseMaintenance(ctx, claim.Token)
```

- **编译**:`BUILD OK`(⇒ 不是假红)
- **红在**:**T53.30**(`TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight`):

```
### TARGET TESTS
=== RUN   TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight
    maintenance_test.go:903: 再认领数 = 0,想要 1(正在处理的那个号的租约必须被归还 ⇒ 立刻能再认领)
    maintenance_test.go:927: 失败明细里出现了「归还维护租约失败」: "上游续期失败; 归还维护租约失败 id=1: 归还维护租约: context canceled"(归还不许被 ctx 取消打掉)
--- FAIL: TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight (0.09s)
=== RUN   TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight
--- PASS: TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight (0.09s)
FAIL
FAIL	gptrgtry/internal/pool	0.422s
```

- **有没有别的用例跟着红**:**没有**。全包逐条跑,只有它红:

```
$ go test ./internal/pool/ -count=1 -v 2>&1 | grep -E '^--- FAIL'
--- FAIL: TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight (0.03s)
```

- **还原后 sha1**(用 pristine 副本 `cp` 回去,再核对):

```
c3885995f76b564a4cea2ea1cbf106732137b51d *internal/pool/refresh.go
c3885995f76b564a4cea2ea1cbf106732137b51d */tmp/gptrgtry-p53-fix2/pristine/refresh.go
```

### 4.2 P53-M23b · `expiry.go` 的单条归还路径去掉「不被取消的 ctx」(附加,同形)

⚠️ **这一条不在简报的清单里** —— 加它是因为 `expiry.go` 里也有同一处缺口(复评原文点名了
`internal\pool\expiry.go:235,243`),不验就等于**改完没人知道对不对**。

- **在哪改**:`internal/pool/expiry.go`(`ExpiryScanner.releaseClaim`)
- **锚点原文**(唯一):

```go
	return s.store.ReleaseMaintenance(context.WithoutCancel(ctx), claim.Token)
```

- **命中数**:`anchor hits = 1`
- **改成了什么**:

```diff
-	return s.store.ReleaseMaintenance(context.WithoutCancel(ctx), claim.Token)
+	return s.store.ReleaseMaintenance(ctx, claim.Token)
```

- **编译**:`BUILD OK`(⇒ 不是假红)
- **红在**:`TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight`:

```
### TARGET TESTS
=== RUN   TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight
--- PASS: TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight (0.03s)
=== RUN   TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight
    maintenance_test.go:1021: 再认领数 = 0,想要 1(正在处理的那个号的租约必须被归还 ⇒ 立刻能再认领)
    maintenance_test.go:1041: 失败明细里出现了「归还维护租约失败」: "测试:带租约改状态失败; 归还维护租约失败 id=1: 归还维护租约: context canceled"(归还不许被 ctx 取消打掉)
--- FAIL: TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight (0.03s)
FAIL
FAIL	gptrgtry/internal/pool	0.285s
```

- **有没有别的用例跟着红**:**没有**:

```
$ go test ./internal/pool/ -count=1 -v 2>&1 | grep -E '^--- FAIL'
--- FAIL: TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight (0.03s)
```

- **还原后 sha1**:

```
32eaac47f6ec870618fcf7ff7c439f6da2e731cd *internal/pool/expiry.go
32eaac47f6ec870618fcf7ff7c439f6da2e731cd */tmp/gptrgtry-p53-fix2/pristine/expiry.go
```

- **两条都还原之后,临时拷贝全包绿**:

```
ok  	gptrgtry/internal/pool	5.378s
ok  	gptrgtry/internal/pool/authrefresh	0.145s
ok  	gptrgtry/internal/pool/errmap	0.493s
ok  	gptrgtry/internal/pool/imgquota	0.155s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.348s
```

---

## 5. 验收命令的真实输出

⚠️ **跑之前先清环境变量**(否则 `go test` 会真的去 `auth.openai.com` 换 token,把运营的号轮换掉):

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN OPENAI_ACCOUNT_ID
```

### 5.1 `go build ./...` 与 `go vet ./...`

```
### go build ./...
(exit=0)
### go vet ./...
(exit=0)
```

⇒ **两者都无输出 = 通过**。

### 5.2 `go test ./... -count=1`(全仓)

```
ok  	gptrgtry/cmd/control	3.614s
ok  	gptrgtry/cmd/gateway	5.606s
ok  	gptrgtry/cmd/regtest	0.700s
ok  	gptrgtry/internal/auth	0.277s
ok  	gptrgtry/internal/browserfp	0.685s
ok  	gptrgtry/internal/cliconf	0.787s
ok  	gptrgtry/internal/control	0.701s
ok  	gptrgtry/internal/control/agent	2.254s
ok  	gptrgtry/internal/control/master	2.507s
ok  	gptrgtry/internal/fingerprint	0.650s
ok  	gptrgtry/internal/gateway	0.435s
ok  	gptrgtry/internal/httpclient	0.953s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.987s
ok  	gptrgtry/internal/mailbox	1.787s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.711s
ok  	gptrgtry/internal/pool	5.708s
ok  	gptrgtry/internal/pool/authrefresh	0.297s
ok  	gptrgtry/internal/pool/errmap	0.961s
ok  	gptrgtry/internal/pool/imgquota	0.272s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.768s
ok  	gptrgtry/internal/prooftoken	0.715s
ok  	gptrgtry/internal/proxy	0.201s
ok  	gptrgtry/internal/register	0.256s
ok  	gptrgtry/internal/sentinel	0.300s
ok  	gptrgtry/internal/so	0.532s
ok  	gptrgtry/internal/token	1.573s
ok  	gptrgtry/internal/totp	0.507s
ok  	gptrgtry/internal/turnstile	0.966s
ok  	gptrgtry/internal/usage	1.647s
ok  	gptrgtry/internal/util	0.684s
```

⇒ **全绿**。

### 5.3 `go test ./internal/pool/ -run 'TestRefreshWorker|TestExpiryScanner|TestRefreshOne|TestClaimForMaintenanceIDs' -count=1 -v`

```
--- PASS: TestExpiryScannerClaimsOnlyExpiredIDs (0.02s)
--- PASS: TestExpiryScannerRecoverUsesGuardedStatus (0.03s)
--- PASS: TestRefreshWorkerReleasesUnprocessedClaimsOnCancel (0.03s)
--- PASS: TestRefreshOneSkipsNonNeedRefreshAccounts (0.03s)
--- PASS: TestRefreshWorkerCountsReleaseFailure (0.05s)
    --- PASS: TestRefreshWorkerCountsReleaseFailure/写库失败_⇒_计入_Failed_并进失败明细 (0.02s)
    --- PASS: TestRefreshWorkerCountsReleaseFailure/ErrLeaseLost_⇒_仍然只算_Skipped (0.03s)
--- PASS: TestExpiryScannerReleasesUnprocessedClaimsOnCancel (0.03s)
--- PASS: TestExpiryScannerCountsReleaseFailure (0.04s)
    --- PASS: TestExpiryScannerCountsReleaseFailure/写库失败_⇒_计入_Failed_并进失败明细 (0.02s)
    --- PASS: TestExpiryScannerCountsReleaseFailure/ErrLeaseLost_⇒_仍然只算_Skipped (0.02s)
--- PASS: TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight (0.03s)
--- PASS: TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight (0.03s)
--- PASS: TestRefreshWorkerRefreshesNeedRefreshAccount (0.02s)
--- PASS: TestRefreshWorkerMarksDeadOnDeadOutcome (0.03s)
--- PASS: TestRefreshWorkerKeepsStatusOnTransientFailure (0.03s)
--- PASS: TestRefreshWorkerOnlyTouchesNeedRefreshAccounts (0.02s)
--- PASS: TestRefreshWorkerSkipsWhenStatusChanged (0.02s)
--- PASS: TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh (0.03s)
--- PASS: TestRefreshWorkerRotatesRefreshToken (0.03s)
--- PASS: TestRefreshWorkerOneFailureDoesNotStopSweep (0.03s)
--- PASS: TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext (0.02s)
--- PASS: TestRefreshWorkerMarksDeadWhenNoRefreshToken (0.03s)
--- PASS: TestRefreshWorkerRefreshesOutsideTransaction (0.03s)
--- PASS: TestRefreshWorkerRefreshOne (0.02s)
--- PASS: TestRefreshWorkerEndToEndAfterUnauthorized (0.02s)
--- PASS: TestRefreshWorkerRejectsEmptyRefreshToken (0.02s)
--- PASS: TestRefreshWorkerRejectsEmptyAccessToken (0.02s)
--- PASS: TestRefreshWorkerRefreshOneReportsCurrentFreshness (0.03s)
PASS
ok  	gptrgtry/internal/pool	1.273s
```

⚠️ **上一轮写的护栏一条都没被改坏**
(`TestRefreshWorkerReleasesUnprocessedClaimsOnCancel` / `TestRefreshWorkerCountsReleaseFailure` /
`TestExpiryScannerReleasesUnprocessedClaimsOnCancel` / `TestExpiryScannerCountsReleaseFailure`
⇒ 全部照常 PASS)。

---

## 6. 临时目录与辅助工具

- 变异副本:`/tmp/gptrgtry-p53-fix2/base`(`git archive HEAD` 解出来的干净拷贝);
- 辅助工具:`mut.py`(按字面锚点替换,**命中数 != 1 直接退出**)、`run.sh`(施加 → 编译 → 跑用例 → 全包),
  外加 `pristine/` 里的两份原件 —— **全部在仓库外**;
- ⚠️ **跑完即删** —— 变异全部做完、证据抄进本报告之后,
  `/tmp/gptrgtry-p53-fix2` **整个目录已删除**(`ls /tmp | grep -c gptrgtry-p53-fix2` ⇒ `0`)
  ⇒ 辅助工具一个都没留在仓库里;
- ⚠️ **仓库里 `internal/**` 一个字节都没被改坏**
  (`git status --porcelain` ⇒ 空)⇒ 变异只发生在临时副本里;
  还原用的是 pristine 副本 + sha1 核对,**没用** `git checkout --` / `git restore`。
- ⚠️ 另外:提交前还做过一次**仓库外预检**(把工作区整份拷到 `/tmp` 再变异)——
  用来在提交之前就确认「用例有牙」,预检目录也已删除。

---

## 7. 顾虑

1. ⚠️ **本轮比简报多写了一条用例 + 一条变异**(到期扫描器同款)——
   简报 §2 只要求 T53.30 一条,但 §1 的 finding 明确点名了 `expiry.go:235,243`
   ⇒ `expiry.go` 的 `releaseClaim` 也改了 ⇒ **不验就等于改完没人知道对不对**
   ⇒ 补了 `TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight`(不占 T53 编号,
   与上一轮的两条到期扫描器同款用例同一个做法)与变异 P53-M23b。
   ⇒ **如果协调方要求严格照简报**,这条用例与这条变异可以直接删掉(实现本身不受影响)。
2. ⚠️ **`expiry.go` 的单条归还路径,本轮只在「系统级失败」这一支上被钉住**——
   到期扫描器的「跳过」那一支(状态机说还没到期)走的是**同一个** `releaseClaim`
   ⇒ 同一个 `WithoutCancel` ⇒ 覆盖是等价的;但严格说「跳过」那一支没有单独的中途取消用例。
3. ⚠️ **T53.30 的失败明细断言是「反向断言」**(`不许出现「归还维护租约失败」`)——
   它成立的前提是**归还真的一次都没失败**;若将来归还路径改了措辞,这条断言要同步改。
   ⇒ 它**不**替代 T53.29(归还失败**要**看得见)—— 两条是**互补**的,本轮两条都在。
4. ⚠️ **`context.WithoutCancel` 会把 deadline 也一起去掉**(它保留 values,不保留 deadline)
   ⇒ 归还这条写库操作**不再有超时上限**。这是**故意的**(归还要在停机时也做完),
   但它意味着:存储层卡住时,worker 的停机会被拖住。
   ⇒ 本仓的归还只是一条 `UPDATE`,卡住的风险低;但**这是一个取舍**,记在这里。
5. ⚠️ **复评的另外两条 Minor 本轮仍然不做**(按简报 §4 的记档):
   「`releaseClaims` 与 `releaseClaim` 的判定逻辑重复两份」·
   「错误文案构造方式不一致(`fmt.Errorf("%s", …)` vs `errors.New(…)`)」
   ⇒ 留到合入前统一处置。
6. ⚠️ **上一轮的 Minor 1(TTL 只覆盖一次调用)仍然存在** —— 本轮没碰(也不该碰):
   「批量 20 个 × 上游 600 秒 ≫ 1200 秒 ⇒ 后面的号漏保护」⇒ 留给 Task 5 / 后续卡。
7. ⚠️ **`cmd/gateway/worker.go` 的「候选 %d」文案仍是错的**(`Candidates` 现在是**认领数**)
   —— 本卡不许改 `cmd/**` ⇒ 仍挂在 **Task 5** 的义务上。

---

## 8. 提交清单

| # | 提交号 | 内容 | 文件 |
|---|---|---|---|
| 1 | `69ebc2f` | `fix(pool): 单条归还路径改用不被取消的 ctx(F-4)` | `internal/pool/{refresh.go,expiry.go,maintenance_test.go}` |
| 2 | `af2062c` | `docs(orchestration): P5-3 Task 2 修复轮 2/5 报告(F-4 收口 + 变异证据)` | `docs/orchestration/reports/P5-3-task2-fix2-report.md` |

⚠️ **提交 3**(`补记本报告自己的提交号`)是**第三个小提交** ——
原因:**不许 `--amend`**(§6 的硬约束)⇒ 报告在写的时候还不知道自己的提交号
⇒ 只能事后补记(与上一轮同一个做法:上一轮也是三个提交)。

三个提交信息末尾都有:

```
Co-Authored-By: Claude Code <noreply@anthropic.com>
```
