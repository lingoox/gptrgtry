# P5-3 · Task 2 修复轮 1/5 报告 —— 修任务评审的 3 条 Important

- 卡片:`docs/orchestration/tasks/P5-3.md`(Task 2 的修复轮)
- 简报:`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/task-2-fix1-brief.md`(**唯一需求来源**)
- 方案:`docs/superpowers/plans/2026-12-04-p5-3-cross-node-account-pool.md`(§3.1 / §3.2 / §十 第八轮)
- 分支:`worktree-feature+p2-imgapi-fingerprint-templates`(worktree 隔离分支,无远端)
- 状态:**DONE_WITH_CONCERNS**(顾虑见 §7)
- 日期:2026-12-04
- 提交:实现 `efbba21` · 补用例 `d545d19` · 报告(见文末「提交清单」)

---

## 0. 一句话总结

修掉任务评审的 **3 条 Important**:

1. **I-1**:`ctx` 取消时,`RefreshWorker.Sweep` / `ExpiryScanner.Sweep` 现在把**本批还没处理**的 claim
   **全部归还**(归还要用 `context.WithoutCancel(ctx)`)⇒ 一次认领 ⇒ 恰好一次收尾;
2. **I-2**:`RefreshOne` **只有当前状态就是 `need_refresh` 才认领**;存储层 `claimMaintenanceByID`
   的守卫从 `status <> 'fresh'` 改成 **`status NOT IN ('fresh','in_use')`**(方案第八轮订正后的原文);
3. **I-3**:`releaseClaim` **不再吞掉非 `ErrLeaseLost` 的归还错误** ⇒ 计入 `Failed` + 进失败明细
   (带账号 id,**不带任何凭据**);`ErrLeaseLost` 仍然归 `Skipped`(简报 §4.0 的规则二没动)。

新增用例 **T53.26**(共享契约套件)、**T53.27 / T53.28 / T53.29**(`internal/pool/maintenance_test.go`),
另加**两条不占编号**的到期扫描器同款用例(`expiry.go` 的同形改动也得有用例钉住);
变异 **P53-M19~P53-M22**(四条)+ **P53-M19b / P53-M22b**(两条附加)全部在**仓库外的干净拷贝**上复做。

**既有测试一个断言都没改**(`refresh_test.go` / `expiry_test.go` / `quota_test.go` / `sqlite/sqlite_test.go` /
`sqlite/schema.sql` / `internal/pool/quota.go` / `cmd/**` / `internal/pool/state.go` / `internal/pool/lease.go`
/ `internal/pool/quota.go` 全部零改动)。

---

## 1. 交付物:改了哪些文件

| 文件 | 动作 | 改了什么 |
|---|---|---|
| `internal/pool/store.go` | 改 | `ClaimForMaintenanceIDs` 的**接口注释**:「守卫与 ClaimForMaintenance 同一套」⇒ 逐字换成方案第八轮订正后的那一段(「永不碰 fresh、永不碰 in_use」+ 完整理由链) |
| `internal/pool/sqlite/sqlite.go` | 改 | `claimMaintenanceByID` 的**守卫**:`status <> ?` ⇒ `status NOT IN (?, ?)`(参数多一个,同步改);`ClaimForMaintenanceIDs` 的方法注释同步 |
| `internal/pool/refresh.go` | 改 | ① `Sweep`:ctx 取消时归还本批未处理的 claim;② `RefreshOne`:只有 `need_refresh` 才认领;③ `releaseClaim` 改为**返回错误** + 新增 `releaseClaims` / `releaseFailureReason`;④ TTL 注释补 Minor 1 |
| `internal/pool/expiry.go` | 改 | ① `Sweep`:ctx 取消时归还本批未处理的 claim;② `releaseClaim` 改为**返回错误** + 新增 `releaseClaims`;③ TTL 注释补 Minor 1 |
| `internal/pool/pooltest/suite.go` | 改 | 新增 **T53.26**(**共享契约套件** —— Task 3 的 Postgres 实现也要跑它);已有 15 条一字未改 |
| `internal/pool/maintenance_test.go` | 改 | 新增 **T53.27 / T53.28 / T53.29** + 两条不占编号的到期扫描器同款用例 + 三个夹具(`cancelAfterTxStore` / `claimSpyStore` / `releaseFailStore`) |
| `docs/orchestration/reports/P5-3-task2-fix1-report.md` | **新建** | 本报告 |

### 1.1 改动边界自检(实测输出)

⚠️ **本分支上有别的执行者在并发提交**(X-5 / imgapi 那条线)⇒ **按提交**看边界,不能按区间看:

```
$ git diff --name-only 652757b efbba21      # 我的第一个提交(实现 + 4 条新用例)
internal/pool/expiry.go
internal/pool/maintenance_test.go
internal/pool/pooltest/suite.go
internal/pool/refresh.go
internal/pool/sqlite/sqlite.go
internal/pool/store.go

$ git diff --name-only 555e769 d545d19      # 我的第二个提交(补的到期扫描器同款用例)
internal/pool/maintenance_test.go
```

⇒ **只有简报 §3 清单里的文件**。`cmd/**`、`internal/pool/quota.go`、`internal/pool/refresh_test.go`、
`internal/pool/expiry_test.go`、`internal/pool/quota_test.go`、`internal/pool/sqlite/sqlite_test.go`、
`internal/pool/sqlite/schema.sql`、`internal/pool/state.go`、`internal/pool/lease.go`、
`docs/superpowers/**` **一个字节都没动**。

### 1.2 gofmt 自检(按简报 §6 的格式,看**索引**里的版本 ⇒ LF)

```
$ git show :internal/pool/store.go            | gofmt -d   # 空 = 干净
$ git show :internal/pool/sqlite/sqlite.go    | gofmt -d   # 空 = 干净
$ git show :internal/pool/refresh.go          | gofmt -d   # 空 = 干净
$ git show :internal/pool/expiry.go           | gofmt -d   # 空 = 干净
$ git show :internal/pool/pooltest/suite.go   | gofmt -d   # 空 = 干净
$ git show :internal/pool/maintenance_test.go | gofmt -d   # 空 = 干净
```

⇒ **六条全部无输出**(干净)。

⚠️ **工作区是 CRLF**(`core.autocrlf=true`)⇒ 直接 `gofmt -d <工作区文件>` 会把整个文件列出来
⇒ **只有索引版本(LF)的 `gofmt -d` 才作数**(这也是简报为什么给的是 `git show :<file>`)。

---

## 2. 三条 Important 的逐条收口

### 2.1 I-1 · `ctx` 取消时本批已认领但未处理的 claim 被泄漏

**改在哪**

- `internal/pool/refresh.go:207-221`(`RefreshWorker.Sweep` 的循环)
- `internal/pool/expiry.go:155-166`(`ExpiryScanner.Sweep` 的循环)
- 新增 `internal/pool/refresh.go:405`(`releaseClaims`)与 `internal/pool/expiry.go:276`(同形的 `releaseClaims`)

**怎么改**

```go
	for i, claim := range claims {
		if err := ctx.Err(); err != nil {
			// ⚠️ **本批还没处理的 claim 全部归还** —— 一次认领 ⇒ **恰好一次**收尾。
			fails := w.releaseClaims(context.WithoutCancel(ctx), claims[i:])
			rep.Failed += len(fails)
			rep.Failures = append(rep.Failures, fails...)
			return rep, err
		}
		...
```

**为什么这样改**

- **归还要逐个做**(简报 §2.3 的第三条)⇒ `releaseClaims` 内部是 `for` 循环,一个失败不影响后面的;
- **归还要用不被取消的 ctx**(简报 §2.3 的警告)⇒ `context.WithoutCancel(ctx)`(Go 1.21+,本仓 Go 1.25)
  —— 用已取消的 ctx 归还 ⇒ `ReleaseMaintenance` 自己就立刻失败 ⇒ **归还等于没做**;
- **只归还还没处理的那些** ⇒ 切的是 `claims[i:]`(`i` = 当前这一轮的下标)⇒
  已处理完的那些(已被 `SetStatusGuarded` 消费、或已被归还)**不会再被归还一次**
  ⇒ **一次认领 ⇒ 恰好一次收尾**(归还两次会拿到 `ErrLeaseLost`,无害但违反规则一);
- **取消仍然往上传** ⇒ `return rep, err` 里的 `err` 仍是 `ctx.Err()`,调用方照样知道 worker 停了。

**哪个用例钉住它**:`T53.27`(`TestRefreshWorkerReleasesUnprocessedClaimsOnCancel`)+
附加的 `TestExpiryScannerReleasesUnprocessedClaimsOnCancel`(到期扫描器同款)。

### 2.2 I-2 · `RefreshOne` 的认领面过宽,能把在途请求的号永久毁掉

**改在哪**

- `internal/pool/refresh.go:273-288`(`RefreshOne` 的前置判断)
- `internal/pool/sqlite/sqlite.go:964-973`(`claimMaintenanceByID` 的守卫)
- `internal/pool/store.go:304-318`(`ClaimForMaintenanceIDs` 的接口注释,**照抄方案第八轮订正后的原文**)

**怎么改**

① worker 层(**简报 §2.2**):

```go
	acc, err := w.store.GetAccount(ctx, id)
	if err != nil {
		return false, err
	}
	// ⚠️ **只有当前状态就是 need_refresh 才认领** ——
	if acc.Status != StatusNeedRefresh {
		return acc.Status == StatusFresh, nil
	}
	claims, err := w.store.ClaimForMaintenanceIDs(ctx, []int64{id}, RefreshMaintenanceTTL)
```

⇒ **读到的状态不是 `need_refresh` ⇒ 不认领、不调上游**,直接按它现在的状态算返回值
(`RefreshOne` 的返回值语义是「它现在是不是 `fresh`」⇒ **不许变**,与今天一致)。

② 存储层(**方案 §3.2 的订正后原文**,与 Postgres 实现要照抄的措辞一致):

```sql
WHERE id = ? AND status NOT IN (?, ?) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)
```

参数同步变成 `..., id, string(pool.StatusFresh), string(pool.StatusInUse), toDBTime(now)`。
接口注释(`internal/pool/store.go:304`)逐字抄了方案 §3.1 的那一段,
**包括「永不碰 `in_use`」的完整理由链**(租约已过期但还没被回收的 `in_use` 号 ⇒ 维护认领覆盖它的
`lease_token` ⇒ 归还清空租约两列 ⇒ 号停在 `in_use` + `lease_expires_at IS NULL` ⇒
`ReclaimExpiredLeases` 要求 `lease_expires_at IS NOT NULL` ⇒ **永远收不回来** ⇒ **号永久退出池子**)。

**哪个用例钉住它**:`T53.28`(`TestRefreshOneSkipsNonNeedRefreshAccounts`)+ `T53.26`(存储层契约)。

### 2.3 I-3 · `releaseClaim` 把所有归还错误吞掉(含写库失败)

**改在哪**

- `internal/pool/refresh.go:394`(`releaseClaim` 改为**返回错误**)+ `:405`(`releaseClaims`)+ `:422`(`releaseFailureReason`)
- `internal/pool/expiry.go:265`(`releaseClaim` 改为**返回错误**)+ `:276`(`releaseClaims`)
- 五个调用点(`refresh.go` 的跳过 / 系统级失败 / 空 token / `applyTokens` / `markDead`,`expiry.go` 的跳过 / 系统级失败)

**怎么改**

- `ErrLeaseLost` ⇒ **仍然忽略**(简报 §4.0 的规则二)⇒ 归 `Skipped`,**不是** `Failed` ⇒ **这条没动**;
- 其它错误 ⇒ **计入 `Failed`** + **进失败明细**:
  - 有主错误时:主错误 + `"归还维护租约失败 id=<id>: <err>"` 拼成**一条**明细(报告是按账号看的,
    一个号至多一条明细 ⇒ 不重复计数);
  - 没有主错误时(纯跳过分支):归还失败本身就是那条明细;
- 失败明细**只带账号 id**,**不带 token / cookie / 邮箱**(措辞由 `releaseFailureReason` 一处出)。

**哪个用例钉住它**:`T53.29`(`TestRefreshWorkerCountsReleaseFailure`,两个子场景:
写库失败 ⇒ `Failed=1` + 明细里有 id + 明细里没有凭据;`ErrLeaseLost` ⇒ 只算 `Skipped`)
+ 附加的 `TestExpiryScannerCountsReleaseFailure`(到期扫描器同款)。

---

## 3. 四条新用例(T53.26~T53.29):断言清单 + 真实输出行

### 3.1 T53.26 · 契约 · 按 id 认领**绝不领 `in_use`**(`internal/pool/pooltest/suite.go:955`)

⚠️ **放在共享契约套件里** —— Task 3 的 Postgres 实现也要跑它;**只用 `pool.Store` 的公开方法 + 注入的 `clk`**
(零 SQLite 专属 SQL)。

**断言清单**

| # | 断言 | 判据 |
|---|---|---|
| 1 | 请求路径领号 ⇒ 那个号变成 `in_use`,带一把**请求租约**(1 分钟) | `AcquireLease` 返回的 `req.Account.ID == id` |
| 2 | **租约已过期、但还没被回收**(状态仍是 `in_use`) | `clk.Advance(2 * time.Minute)`(推注入的时钟,**不用 sleep**) |
| 3 | **维护认领(按 id)领不到它** | `ClaimForMaintenanceIDs` 返回 **0 条** |
| 4 | **状态一个字都没变** | 回读账号 `Status == StatusInUse` |
| 5 | **它的请求租约没被动过** | `ReleaseLease(req.Token, fresh, 零值)` **返回 nil**(⚠️ `Account` 不带租约列 ⇒ 唯一的公开抓手就是令牌:维护认领若覆盖了 `lease_token`,这次归还拿到 `ErrLeaseLost`) |
| 6 | 收尾 | 第 5 步即收尾(归还请求租约) |

**真实输出行**

```
=== RUN   TestStoreSuite/T53.26_按_id_认领绝不领_in_use
    --- PASS: TestStoreSuite/T53.26_按_id_认领绝不领_in_use (0.07s)
```

### 3.2 T53.27 · worker · `ctx` 取消时归还没处理的租约(`internal/pool/maintenance_test.go:393`)

**夹具**:`cancelAfterTxStore`(内嵌 `pool.Store`,**只覆写 `WithTx`**)——
在**第一个账号的事务提交之后**取消 ctx(⚠️ 取消必须发生在第一个账号彻底处理完之后:
它的租约已被 `SetStatusGuarded` 消费;若在续期器里取消,第一个账号自己的事务也会跟着失败)。

**断言清单**

| # | 断言 |
|---|---|
| 1 | `Sweep` 返回的 error **是 `ctx.Err()`**(取消仍然要往上传) |
| 2 | **第一个账号已被处理**:状态 `fresh` + `rep.Refreshed == 1`(租约已被 `SetStatusGuarded` 消费) |
| 3 | **第二、三个账号的租约已被归还** ⇒ 立刻用 `ClaimForMaintenanceIDs` 再认领它们 ⇒ **认领得到 2 条**(租约两列已被清空)—— **本用例的牙** |
| 4 | 它们的 `status` **仍是 `need_refresh`**(状态一个字都不许动) |

⚠️ 这条用例**同时钉住「归还要用不被取消的 ctx」**:实现若用已取消的 ctx 去归还 ⇒ 归还失败 ⇒ 第 3 步就红。

**真实输出行**

```
=== RUN   TestRefreshWorkerReleasesUnprocessedClaimsOnCancel
--- PASS: TestRefreshWorkerReleasesUnprocessedClaimsOnCancel (0.12s)
```

### 3.3 T53.28 · worker · `RefreshOne` 对非 `need_refresh` 的号**不续期**(`internal/pool/maintenance_test.go:482`)

**夹具**:`claimSpyStore`(内嵌 `pool.Store`,**只覆写 `ClaimForMaintenanceIDs`**,把「认领请求」记下来)。

**断言清单**

| # | 断言 |
|---|---|
| 1 | 点名 `cooldown` 的号 ⇒ 返回值 `false`(它不在池子里),**不报错** |
| 2 | 点名 `dead` 的号 ⇒ 返回值 `false` |
| 3 | **假续期器一个都没被调用**(`calls == 0`) |
| 4 | **连认领都不许发起**(`spy.claimed` 为空)—— **本用例的牙之二** |
| 5 | B、C 的 **状态与 token 一个字都没变** |
| 6 | 再点名 `need_refresh` 的 A ⇒ 续期器被调 **1 次** + 返回 `true` + 认领请求恰好 `[A]`(不许把正常的续期路径一起改坏) |

⚠️ **为什么第 4 条是必须的**:旧实现(先无条件认领、再在 `refreshOne` 里跳过)**同样不会调续期器**
⇒ 只断言 `calls == 0` **咬不住 M21** ⇒ 必须把「认领请求」记下来才能区分
「从没认领」与「认领了又归还」(后者正是毁掉在途请求的号的那条路)。

**真实输出行**

```
=== RUN   TestRefreshOneSkipsNonNeedRefreshAccounts
--- PASS: TestRefreshOneSkipsNonNeedRefreshAccounts (0.08s)
```

### 3.4 T53.29 · worker · 归还失败**不被静默吞掉**(`internal/pool/maintenance_test.go:627`)

**夹具**:`releaseFailStore`(内嵌 `pool.Store`,**只覆写 `ReleaseMaintenance`** 与认领方法;
认领之后把状态改成 `in_use` ⇒ 模拟「另一个节点把这个号抢走了」⇒ worker 走**跳过**那条路 ⇒ 那条路要归还租约)。

> ⚠️ 改成 `in_use` 是有意的:`SetStatus` 对 `in_use` **保留租约两列**(M82:离开 `in_use` 才清)
> ⇒ 那把维护租约还在我们手上 ⇒ 这次归还**真的要还** ⇒ 它的失败才有意义。

**断言清单**

| # | 断言 | 子场景 |
|---|---|---|
| 1 | **`rep.Failed == 1`** | 写库失败 —— **本用例的牙** |
| 2 | `rep.Failures` 里有这个账号的 **id** | 写库失败 |
| 3 | 失败明细里**没有凭据**(不许出现 access token / refresh token / 邮箱) | 写库失败 |
| 4 | 失败明细里提到「归还维护租约失败」 | 写库失败 |
| 5 | **`ErrLeaseLost` ⇒ 仍然只算 `Skipped`**(`Failed == 0`、`Skipped == 1`、明细为空)—— **不许被 I-3 的修复改坏** | `ErrLeaseLost` |

**真实输出行**

```
=== RUN   TestRefreshWorkerCountsReleaseFailure
=== RUN   TestRefreshWorkerCountsReleaseFailure/写库失败_⇒_计入_Failed_并进失败明细
=== RUN   TestRefreshWorkerCountsReleaseFailure/ErrLeaseLost_⇒_仍然只算_Skipped
--- PASS: TestRefreshWorkerCountsReleaseFailure (0.15s)
    --- PASS: TestRefreshWorkerCountsReleaseFailure/写库失败_⇒_计入_Failed_并进失败明细 (0.02s)
    --- PASS: TestRefreshWorkerCountsReleaseFailure/ErrLeaseLost_⇒_仍然只算_Skipped (0.03s)
```

### 3.5 附加的两条(**不占 T53 编号** —— T53.20~T53.25 归 Task 4/5、T53.26~29 归本轮)

⚠️ **为什么还要写**:I-1 / I-3 在 `internal/pool/expiry.go` 里也有一份**同形的代码**
⇒ 没有用例的话,那两份改动就是**没人验证过的代码**。

| 用例 | 内容 | 真实输出行 |
|---|---|---|
| `TestExpiryScannerReleasesUnprocessedClaimsOnCancel`(`maintenance_test.go:714`) | T53.27 的到期扫描器同款:三个到期的 `cooldown` 号 ⇒ 第一个回池(`Recovered==1`、状态 `fresh`)⇒ 后两个的租约被归还(再认领得到 2 条)⇒ 状态仍是 `cooldown` | `--- PASS: TestExpiryScannerReleasesUnprocessedClaimsOnCancel (0.09s)` |
| `TestExpiryScannerCountsReleaseFailure`(`maintenance_test.go:774`) | T53.29 的到期扫描器同款:归还失败 ⇒ `Failed==1` + 明细里有 id + 明细里没有凭据;`ErrLeaseLost` ⇒ 只算 `Skipped` | `--- PASS: TestExpiryScannerCountsReleaseFailure (0.05s)` |

---

## 4. 变异自证:四条(另加两条附加)

### 4.0 纪律与做法

- **变异与探针都在仓库外的干净拷贝上做**:
  `git archive HEAD | tar -x -C <临时目录>` ⇒ 临时目录在 `%TEMP%\gptrgtry-p53-fix1\base`;
- ⚠️ `git archive` 会按 `core.autocrlf=true` **导出 CRLF** ⇒ 临时拷贝统一转成 LF(422 个文件)
  ⇒ 下面的 sha1 都是 **LF 版**的;
- **锚点必须字面且唯一**:每次施加前先打印**命中数**,不是 1 就**立刻中止**;
- **变异必须编译得过**(`go build ./...` 通过才算数,编译失败/panic = 假红);
- **还原逐字节**:用 pristine 副本 `cp` 回去,再 `sha1sum` 核对(❌ 没用 `git checkout --` / `git restore`);
- **临时目录用完即删**(见 §6)。

### 4.1 P53-M19 · `Sweep` 里 ctx 取消时**不归还**本批未处理的 claim

- **在哪改**:`internal/pool/refresh.go`(`RefreshWorker.Sweep`)
- **锚点原文**(唯一):

```go
	for i, claim := range claims {
		if err := ctx.Err(); err != nil {
			...
			fails := w.releaseClaims(context.WithoutCancel(ctx), claims[i:])
			rep.Failed += len(fails)
			rep.Failures = append(rep.Failures, fails...)
			return rep, err
		}
```

  用的正则:`\tfor i, claim := range claims \{\n\t\tif err := ctx\.Err\(\); err != nil \{.*?\n\t\t\treturn rep, err\n\t\t\}\n`
- **命中数**:`命中数 = 1`
- **改成了什么**:整段「提前返回前的归还」去掉(`for i,` ⇒ `for _,`,免得 `i` 变成未使用变量 ⇒ 编译不过 ⇒ 假红):

```diff
- 	for i, claim := range claims {
+ 	for _, claim := range claims {
  	if err := ctx.Err(); err != nil {
- 		fails := w.releaseClaims(context.WithoutCancel(ctx), claims[i:])
- 		rep.Failed += len(fails)
- 		rep.Failures = append(rep.Failures, fails...)
  		return rep, err
  	}
```

- **编译**:`BUILD OK`(⇒ 不是假红)
- **红在**:**T53.27**

```
=== RUN   TestRefreshWorkerReleasesUnprocessedClaimsOnCancel
    maintenance_test.go:441: 再认领数 = 0,想要 2(未处理的 claim 必须被归还 ⇒ 立刻能再认领)
--- FAIL: TestRefreshWorkerReleasesUnprocessedClaimsOnCancel (0.09s)
FAIL	gptrgtry/internal/pool	0.279s
```

- **有没有别的用例跟着红**:**没有**。全包只有它红:

```
--- FAIL: TestRefreshWorkerReleasesUnprocessedClaimsOnCancel (0.03s)
FAIL	gptrgtry/internal/pool	5.229s
ok  	gptrgtry/internal/pool/authrefresh	0.124s
ok  	gptrgtry/internal/pool/errmap	0.456s
ok  	gptrgtry/internal/pool/imgquota	0.138s
ok  	gptrgtry/internal/pool/sqlite	3.634s
```

- **还原后 sha1**:

```
8ee1f6ba3a94380146978f113c28290c9abd48d3 *internal/pool/refresh.go
8ee1f6ba3a94380146978f113c28290c9abd48d3 */tmp/gptrgtry-p53-fix1/pristine/refresh.go
```

### 4.2 P53-M20 · `claimMaintenanceByID` 里去掉「永不碰 `in_use`」

- **在哪改**:`internal/pool/sqlite/sqlite.go`(`claimMaintenanceByID`)
- **锚点原文**(唯一):

```go
	query := `UPDATE accounts SET lease_token = ?, lease_expires_at = ?, updated_at = ?
WHERE id = ? AND status NOT IN (?, ?) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh), string(pool.StatusInUse), toDBTime(now))
```

- **命中数**:`命中数 = 1`
- **改成了什么**:守卫退回 `status <> 'fresh'`(⚠️ **参数个数一起改**,否则是运行时 SQL 错误 ⇒ 假红):

```diff
-WHERE id = ? AND status NOT IN (?, ?) AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
-	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh), string(pool.StatusInUse), toDBTime(now))
+WHERE id = ? AND status <> ? AND (lease_token IS NULL OR lease_expires_at IS NULL OR lease_expires_at <= ?)`
+	res, err := q.ExecContext(ctx, query, token, toDBTime(expires), toDBTime(now), id, string(pool.StatusFresh), toDBTime(now))
```

- **编译**:`BUILD OK`
- **红在**:**T53.26**

```
=== RUN   TestStoreSuite/T53.26_按_id_认领绝不领_in_use
    suite.go:984: 按 id 认领数 = 1,想要 0(in_use 的号永远不许被维护认领)
    --- FAIL: TestStoreSuite/T53.26_按_id_认领绝不领_in_use (0.08s)
FAIL	gptrgtry/internal/pool/sqlite	2.678s
```

- **有没有别的用例跟着红**:**没有**(契约套件里另外 15 条逐条 PASS):

```
    --- PASS: TestStoreSuite/T53.1_基本_CRUD (0.09s)
    ...(T53.2 ~ T53.15 逐条 PASS)...
    --- FAIL: TestStoreSuite/T53.26_按_id_认领绝不领_in_use (0.07s)
FAIL	gptrgtry/internal/pool/sqlite	2.678s
```

- **还原后 sha1**:

```
bb8c073184ca0b38b3a8698265c8fedf271e4645 *internal/pool/sqlite/sqlite.go
bb8c073184ca0b38b3a8698265c8fedf271e4645 */tmp/gptrgtry-p53-fix1/pristine/sqlite.go
```

### 4.3 P53-M21 · `RefreshOne` 里去掉「只有 need_refresh 才认领」的前置判断

- **在哪改**:`internal/pool/refresh.go`(`RefreshOne`)
- **锚点原文**(唯一):

```go
	acc, err := w.store.GetAccount(ctx, id)
	if err != nil {
		return false, err
	}
	...
	if acc.Status != StatusNeedRefresh {
		return acc.Status == StatusFresh, nil
	}
```

  用的正则:`\tacc, err := w\.store\.GetAccount\(ctx, id\)\n\tif err != nil \{\n\t\treturn false, err\n\t\}\n.*?\n\tif acc\.Status != StatusNeedRefresh \{\n\t\treturn acc\.Status == StatusFresh, nil\n\t\}\n`
- **命中数**:`命中数 = 1`
- **改成了什么**:前置判断整段去掉(⚠️ `acc` 会变成未使用变量 ⇒ 编译不过 ⇒ 假红 ⇒ 改成 `_, err :=`):

```diff
-	acc, err := w.store.GetAccount(ctx, id)
-	if err != nil {
+	if _, err := w.store.GetAccount(ctx, id); err != nil {
 		return false, err
 	}
-	if acc.Status != StatusNeedRefresh {
-		return acc.Status == StatusFresh, nil
-	}
```

- **编译**:`BUILD OK`
- **红在**:**T53.28**

```
=== RUN   TestRefreshOneSkipsNonNeedRefreshAccounts
    maintenance_test.go:532: 发起了认领请求 [2 3],想要 0(不是 need_refresh 的号一律不许认领)
    maintenance_test.go:568: 发起的认领请求 = [2 3 1],想要恰好 [1]
--- FAIL: TestRefreshOneSkipsNonNeedRefreshAccounts (0.04s)
FAIL	gptrgtry/internal/pool	0.263s
```

- **有没有别的用例跟着红**:**没有**。⚠️ 注意「续期器调用次数 == 0」那条断言**没有红**
  (旧实现也不会调续期器)⇒ 真正咬住 M21 的是「**连认领都不许发起**」那条(见 §3.3 的说明)。
- **还原后 sha1**:

```
8ee1f6ba3a94380146978f113c28290c9abd48d3 *internal/pool/refresh.go
8ee1f6ba3a94380146978f113c28290c9abd48d3 */tmp/gptrgtry-p53-fix1/pristine/refresh.go
```

### 4.4 P53-M22 · `releaseClaim` 里重新吞掉所有归还错误

- **在哪改**:`internal/pool/refresh.go`(`RefreshWorker.releaseClaim`)
- **锚点原文**(唯一):`	return w.store.ReleaseMaintenance(ctx, claim.Token)`
  (用的正则:`\treturn w\.store\.ReleaseMaintenance\(ctx, claim\.Token\)\n`)
- **命中数**:`命中数 = 1`
- **改成了什么**:

```diff
-	return w.store.ReleaseMaintenance(ctx, claim.Token)
+	_ = w.store.ReleaseMaintenance(ctx, claim.Token)
+	return nil
```

- **编译**:`BUILD OK`
- **红在**:**T53.29**

```
=== RUN   TestRefreshWorkerCountsReleaseFailure/写库失败_⇒_计入_Failed_并进失败明细
    maintenance_test.go:667: Failed=0,想要 1(归还失败必须计入 Failed)
    maintenance_test.go:670: 失败明细条数 = 0,想要 1
    --- FAIL: TestRefreshWorkerCountsReleaseFailure/写库失败_⇒_计入_Failed_并进失败明细 (0.03s)
    --- PASS: TestRefreshWorkerCountsReleaseFailure/ErrLeaseLost_⇒_仍然只算_Skipped (0.03s)
FAIL	gptrgtry/internal/pool	0.243s
```

- **有没有别的用例跟着红**:**没有**。⚠️ `ErrLeaseLost` 那个子场景**照常 PASS**(它本来就不该红)
  ⇒ 说明这条修复**没有把规则二改坏**。
- **还原后 sha1**:

```
8ee1f6ba3a94380146978f113c28290c9abd48d3 *internal/pool/refresh.go
8ee1f6ba3a94380146978f113c28290c9abd48d3 */tmp/gptrgtry-p53-fix1/pristine/refresh.go
```

### 4.5 附加:P53-M19b / P53-M22b(`expiry.go` 的同形改动)

⚠️ **这两条不在简报的清单里** —— 加它们是因为 `expiry.go` 里也有 I-1 / I-3 的同形代码,
不验就等于**改完没人知道对不对**。

| 变异 | 锚点原文 | 命中数 | 改成什么 | 红在 | 还原后 sha1 |
|---|---|---|---|---|---|
| **P53-M19b** | `internal/pool/expiry.go` 的 `for i, claim := range claims {` + `fails := s.releaseClaims(context.WithoutCancel(ctx), claims[i:])` + `rep.Failed += len(fails)` + `rep.Failures = append(rep.Failures, fails...)` | `命中数 = 1` | 整段「提前返回前的归还」去掉(`for i,` ⇒ `for _,`) | `TestExpiryScannerReleasesUnprocessedClaimsOnCancel`:`maintenance_test.go:757: 再认领数 = 0,想要 2(未处理的 claim 必须被归还 ⇒ 立刻能再认领)` ⇒ `--- FAIL: TestExpiryScannerReleasesUnprocessedClaimsOnCancel` | `a3f4be9c4568115c140a545bb75387db5d06af31`(与 pristine 一致) |
| **P53-M22b** | `internal/pool/expiry.go` 的 `	return s.store.ReleaseMaintenance(ctx, claim.Token)` | `命中数 = 1` | `_ = s.store.ReleaseMaintenance(ctx, claim.Token)` + `return nil` | `TestExpiryScannerCountsReleaseFailure/写库失败…`:`maintenance_test.go:808: Failed=0,想要 1(归还失败必须计入 Failed)`、`maintenance_test.go:811: 失败明细条数 = 0,想要 1` | `a3f4be9c4568115c140a545bb75387db5d06af31`(与 pristine 一致) |

两条都是 `BUILD OK` ⇒ 不是假红;还原后临时拷贝 `go test ./internal/pool/... -count=1` **全绿**:

```
ok  	gptrgtry/internal/pool	5.241s
ok  	gptrgtry/internal/pool/authrefresh	0.152s
ok  	gptrgtry/internal/pool/errmap	0.540s
ok  	gptrgtry/internal/pool/imgquota	0.154s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.412s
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
ok  	gptrgtry/internal/auth	0.316s
ok  	gptrgtry/internal/browserfp	0.710s
ok  	gptrgtry/internal/cliconf	0.718s
ok  	gptrgtry/internal/control	0.746s
ok  	gptrgtry/internal/control/agent	2.837s
ok  	gptrgtry/internal/control/master	3.086s
ok  	gptrgtry/internal/fingerprint	0.678s
ok  	gptrgtry/internal/gateway	0.365s
ok  	gptrgtry/internal/httpclient	0.934s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.621s
ok  	gptrgtry/internal/mailbox	2.251s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.693s
ok  	gptrgtry/internal/pool	5.955s
ok  	gptrgtry/internal/pool/authrefresh	0.258s
ok  	gptrgtry/internal/pool/errmap	0.741s
ok  	gptrgtry/internal/pool/imgquota	0.305s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.724s
ok  	gptrgtry/internal/prooftoken	0.908s
ok  	gptrgtry/internal/proxy	0.283s
ok  	gptrgtry/internal/register	0.345s
ok  	gptrgtry/internal/sentinel	0.394s
ok  	gptrgtry/internal/so	0.668s
ok  	gptrgtry/internal/token	1.622s
ok  	gptrgtry/internal/totp	0.483s
ok  	gptrgtry/internal/turnstile	0.885s
ok  	gptrgtry/internal/usage	1.569s
ok  	gptrgtry/internal/util	0.651s
```

⇒ **全绿**。

### 5.3 `go test ./internal/pool/sqlite/ -run TestStoreSuite -count=1 -v`(**十六条子用例逐条 PASS**)

```
--- PASS: TestStoreSuite (1.23s)
    --- PASS: TestStoreSuite/T53.1_基本_CRUD (0.03s)
    --- PASS: TestStoreSuite/T53.2_状态与计数 (0.07s)
    --- PASS: TestStoreSuite/T53.3_原子领号 (0.07s)
    --- PASS: TestStoreSuite/T53.4_租约归还与续租 (0.08s)
    --- PASS: TestStoreSuite/T53.5_到期回收(维护租约不许被误伤) (0.08s)
    --- PASS: TestStoreSuite/T53.6_维护认领 (0.08s)
    --- PASS: TestStoreSuite/T53.7_维护认领互斥 (0.07s)
    --- PASS: TestStoreSuite/T53.8_维护归还 (0.07s)
    --- PASS: TestStoreSuite/T53.9_维护租约可过期 (0.08s)
    --- PASS: TestStoreSuite/T53.10_事务内可调用 (0.10s)
    --- PASS: TestStoreSuite/T53.11_维护不碰_fresh (0.08s)
    --- PASS: TestStoreSuite/T53.12_落状态带租约守卫 (0.08s)
    --- PASS: TestStoreSuite/T53.13_归还不核对过期 (0.09s)
    --- PASS: TestStoreSuite/T53.14_落状态不核对过期 (0.08s)
    --- PASS: TestStoreSuite/T53.15_按_id_认领维护租约 (0.09s)
    --- PASS: TestStoreSuite/T53.26_按_id_认领绝不领_in_use (0.07s)
PASS
ok  	gptrgtry/internal/pool/sqlite	2.480s
```

### 5.4 `go test ./internal/pool/ -run 'TestRefreshWorker|TestExpiryScanner|TestRefreshOne|TestClaimForMaintenanceIDs' -count=1 -v`

```
--- PASS: TestExpiryScannerRecoversQuotaExhaustedAccount (0.07s)
--- PASS: TestExpiryScannerRecoversCooldownAndSuspect (0.08s)
--- PASS: TestExpiryScannerClearsStatusUntil (0.07s)
--- PASS: TestExpiryScannerKeepsForbiddenCount (0.07s)
--- PASS: TestExpiryScannerDoesNotReleaseBeforeResetInstant (0.08s)
--- PASS: TestExpiryScannerRecoversAtMostLimitPerRound (0.08s)
--- PASS: TestExpiryScannerIsolatesFailures (0.09s)
--- PASS: TestExpiryScannerRunSweepsImmediatelyAndStopsOnContext (0.07s)
--- PASS: TestExpiryScannerEndToEndQuotaLifecycle (0.08s)
--- PASS: TestExpiryScannerIgnoresImageResetAt (0.06s)
--- PASS: TestExpiryScannerIsIdempotent (0.07s)
--- PASS: TestRefreshWorkerClaimsBeforeRefreshing (0.07s)
--- PASS: TestRefreshWorkerMarkDeadChecksMaintenanceLease (0.07s)
--- PASS: TestExpiryScannerClaimsOnlyExpiredIDs (0.07s)
--- PASS: TestExpiryScannerRecoverUsesGuardedStatus (0.08s)
--- PASS: TestRefreshWorkerReleasesUnprocessedClaimsOnCancel (0.12s)
--- PASS: TestRefreshOneSkipsNonNeedRefreshAccounts (0.08s)
--- PASS: TestRefreshWorkerCountsReleaseFailure (0.15s)
    --- PASS: TestRefreshWorkerCountsReleaseFailure/写库失败_⇒_计入_Failed_并进失败明细 (0.02s)
    --- PASS: TestRefreshWorkerCountsReleaseFailure/ErrLeaseLost_⇒_仍然只算_Skipped (0.03s)
--- PASS: TestExpiryScannerReleasesUnprocessedClaimsOnCancel (0.09s)
--- PASS: TestExpiryScannerCountsReleaseFailure (0.05s)
... (其余既有续期用例逐条 PASS,含 T1.16 / T1.17 / T1.19)
--- PASS: TestRefreshWorkerRejectsEmptyAccessToken (0.07s)
--- PASS: TestRefreshWorkerRefreshOneReportsCurrentFreshness (0.08s)
PASS
ok  	gptrgtry/internal/pool	3.209s
```

⚠️ **既有护栏仍在**:断言 `rep.Candidates` 的那几条(T1.x / T53.16)**照常 PASS**
⇒ 候选数 == 认领数(单节点下二者相等)⇒ 同时证明「认领真的发生了」。

---

## 6. 临时目录与辅助工具

- 变异副本:`%TEMP%\gptrgtry-p53-fix1\base`(`git archive HEAD` 解出来的干净拷贝);
- 辅助工具:`mut2.py`(按正则锚点替换,**命中数 != 1 直接退出**)、`run_mut.sh`(施加→编译→跑用例→还原→核对 sha1)、
  若干 `.pat` / `.rep` 锚点文件 —— **全部在仓库外**;
- ⚠️ **跑完即删** —— 变异全部做完、证据抄进本报告之后,
  `%TEMP%\gptrgtry-p53-fix1` **整个目录已删除**(`ls /tmp | grep -c gptrgtry-p53-fix1` ⇒ `0`)
  ⇒ 辅助工具一个都没留在仓库里;
- ⚠️ **仓库里 `internal/**` 一个字节都没被改坏**(`git status` 只剩本报告一个未跟踪文件
  ⇒ 变异只发生在临时副本里;还原用的是 pristine 副本 + sha1 核对,没用 `git checkout --` / `git restore`)。

---

## 7. 顾虑

1. ⚠️ **提交是三个,不是简报说的两个** —— 原因:补的两条**到期扫描器同款用例**(`expiry.go` 的同形改动也得有用例钉住)
   是在第一个提交**之后**才写的,改写历史会连带别人(X-5 / imgapi 那条线)的提交号 ⇒ **不敢重写** ⇒
   拆成 `efbba21`(实现 + T53.26~T53.29)、`d545d19`(补的两条用例)、本报告。
   ⇒ 如果协调方要求严格两个提交,可以由协调方 `git rebase --rebase-merges` 合并(内容不受影响)。
2. ⚠️ **本轮中途出了一次事故并已修好**:另一个执行者(X-5)在我 `git commit --amend` 的**同一瞬间**把
   `docs/orchestration/reports/X-5-report.md` 压进了索引 ⇒ 我的 `--amend --only` 把它**一起提交**了
   (⇒ `--amend --only` **不**像普通 `--only` 那样忽略索引里的其它文件)。
   **处置**:`git reset --soft` 把对方的提交还回去(对方随后自己提交了 `555e769`),
   我的提交重新拆成 `efbba21` + `d545d19`,**双方的文件都没丢**;
   ⇒ **教训**:`--amend` 与别人共用索引时**不要用 `--only`**(普通提交可以,实测有效)。
3. ⚠️ **T53.28 的「牙」比简报写的多一条**:简报 §4.3 只要求断言「续期器一个都没被调用」,
   但**那条断言咬不住 M21**(旧实现同样不调续期器)⇒ 我加了「**连认领都不许发起**」
   (用 `claimSpyStore` 记认领请求)⇒ M21 才真的红(见 §4.3)。⇒ **简报这条断言本身不够硬**。
4. ⚠️ **TTL 的那条 Minor 1 只补了注释、没改行为**(按简报要求)⇒ **「批量 20 个 × 上游 600 秒 ≫ 1200 秒」
   ⇒ 后面的号漏保护**这个问题**仍然存在** ⇒ 留给 Task 5 / 后续卡。
5. ⚠️ **`RefreshOne` 的前置判断与存储层守卫是**两道**独立的闸**:本轮两道都加了
   (worker 层判状态 + 存储层挡 `in_use`)⇒ Task 3 的 Postgres 实现**必须照抄**
   `internal/pool/store.go:304-318` 的接口注释与 `claimMaintenanceByID` 的守卫,
   否则两套实现的语义会漂。
6. ⚠️ **`internal/pool/quota.go` 维持现状**(`QuotaChecker` 一字未改)—— 简报 §4.3 的裁决。
7. ⚠️ **`cmd/gateway/worker.go:280`、`:309` 的「候选 %d」文案仍是错的**(`Candidates` 现在是**认领数**)
   —— 本卡不许改 `cmd/**` ⇒ 仍挂在 **Task 5** 的义务上。

---

## 8. 提交清单

| # | 提交号 | 内容 | 文件 |
|---|---|---|---|
| 1 | `efbba21` | `fix(pool): 修任务评审的 3 条 Important(取消时归还 / 认领面收窄 / 归还失败可见)` | `internal/pool/{store.go,sqlite/sqlite.go,pooltest/suite.go,refresh.go,expiry.go,maintenance_test.go}` |
| 2 | `d545d19` | `test(pool): 补到期扫描器的同款用例(不占 T53 编号)` | `internal/pool/maintenance_test.go` |
| 3 | 见下 | `docs(orchestration): P5-3 Task 2 修复轮 1/5 报告` | `docs/orchestration/reports/P5-3-task2-fix1-report.md` |

两个提交信息末尾都有:

```
Co-Authored-By: Claude Code <noreply@anthropic.com>
```
