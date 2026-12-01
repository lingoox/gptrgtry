# P3-1 修复轮 1 —— 实施报告

- **卡**：`docs/orchestration/tasks/P3-1.md`（修复轮 brief：`.superpowers/sdd/2026-12-01-p3-account-pool-storage/fix1-brief.md`）
- **上一轮报告**：`docs/orchestration/reports/P3-1-report.md`
- **状态**：**DONE_WITH_CONCERNS**（F1~F4 全部修完，四条变异自证全红；顾虑见第 5 节）
- **commit**：`65953d5` fix(pool): 事务内可用租约原语,补齐过期续租与 ABA 的测试

> **本轮不碰网络、没跑任何真实端到端。** 存储层没有上游，全部测试离线、全部用 `t.TempDir()` 里的真 SQLite 文件。
> 本轮改动里**没有**任何真实邮箱、密码、token、TOTP 密钥、代理口令 —— 一律占位值。
> 本轮**没有新建任何临时探针文件**：四条变异都是「就地改一行代码 → 跑测试 → `git checkout --` 还原」。

---

## 1. F1~F4 逐条对照

### F1（Important）· `WithTx` 里调不动 `AcquireLease` / `RenewLease` / `IncrementForbidden`

**位置**：`internal/pool/sqlite/sqlite.go`。

**根因确认**：协调方说得对 —— 我上一轮把三个方法的**整个方法体**塞进了 `runInTx` 的回调，
事务内的 Store 再调一次就撞上 `runInTx` 的 `inTx` 早退。
计划文件里那句「**事务内的 Store 走同一条路径**」在我这版代码里**没有落实到结构上**。

**改法**（照 brief 照做）：三个方法各自拆成「公开方法 + 接受 `querier` 的私有函数」。

| 公开方法 | 新增私有函数 | 公开方法的形状 |
|---|---|---|
| `AcquireLease` | `acquireLease(ctx, req, q)` | `if s.inTx { return s.acquireLease(ctx, req, s.q) }`，否则 `runInTx` 开事务后调 `s.acquireLease(ctx, req, q)` |
| `RenewLease` | `renewLease(ctx, token, ttl, q)` | 同上 |
| `IncrementForbidden` | `incrementForbidden(ctx, id, q)` | 同上 |

原来的方法体整体搬进私有函数，只把 `s.q` 换成形参 `q`；事务内的 Store 与顶层走**同一段代码**。

**`runInTx` 的 `inTx` 早退语义被收窄**：现在它**只拦嵌套 `WithTx`**（`TestWithTx_NestedRejected` 仍绿），
不再拦这三个方法。已在 `runInTx` 与 `WithTx` 的注释里写清这条边界。

**顺带把 `WithTx` 的注释补全**（下游要用）：回调里给的那个 Store 现在**可以**调
`AcquireLease` / `RenewLease` / `ReleaseLease` / `IncrementForbidden` / `IncrementUsed` /
`SetStatus` / `SetQuota` / `UpdateAccount`（它们在事务内复用外层事务）；
唯独再调 `WithTx` 会报错。原来那条「fn 里必须只用 fn 给的那个 Store，用外层 Store 会死等」的警告**保留**。

**新增测试**（5 条，见第 2 节）覆盖：事务内领号能跑、事务内领号回滚无痕迹、
事务内 +1 能跑、事务内 +1 回滚无痕迹、事务内续租能跑。

### F2（Important）· 「已过期的租约不许续」没有测试

**位置**：`internal/pool/sqlite/sqlite.go` 的 `renewLease`（条件
`WHERE lease_token = ? AND lease_expires_at IS NOT NULL AND lease_expires_at > ?`）。

**改法**：补 `TestRenewLease_ExpiredLeaseIsRejected`。
为了让时钟可推进，给测试辅助函数加了 `newStoreClocked(t) (*Store, *time.Time)`
（返回库 + 时钟指针，改时钟只需 `*clock = ...`）；
`newStore(t)` 改成它的包装，行为不变。

测试走法：领 1 分钟租约（到期 = `baseTime+1m`）→ 把时钟推到 `baseTime+2m` →
`RenewLease` 必须返回 `pool.ErrLeaseLost` → 且库里 `lease_expires_at` **必须还是**原来的到期时刻。
**没有用 `time.Sleep`**。

### F3（Important）· ABA 那条测试没走到 ABA 场景

**位置**：`internal/pool/sqlite/sqlite_test.go`。

**保留**旧的 `TestReleaseLease_StaleToken`（它钉的是「不能重复归还」，是另一条不变量），
**另加** `TestReleaseLease_ABAStaleTokenCannotReleaseNewLease` 走真正的 ABA 路径：

1. A 领号 → `tokenA`（到期 `baseTime+1m`）；
2. 时钟推到 `baseTime+2m`，跑 `ReclaimExpiredLeases` ⇒ 回收 1 条，账号回到 `fresh`、租约清空；
3. B 领走**同一个**号 → `tokenB`（断言 `tokenB != tokenA`，否则这个测试没走到 ABA 场景）；
4. 用 `tokenA` 归还 ⇒ 必须 `pool.ErrLeaseLost`；
5. 账号状态必须**仍是 `in_use`**，`lease_token` 必须**仍是 B 的令牌**。

### F4（协调方追加）· 接口注释与实现一致

**位置**：`internal/pool/store.go` 的 `Store.UpdateAccount` 注释。**只改注释，没改签名。**

改成与实现一致，并逐条说明「为什么」：
不改 `status` / `status_until`（状态只能经 `SetStatus` 或租约操作改）；
不改 `forbidden_count` / `used_count`（各有原子原语，写回会抹掉并发累加）；
不改 `email`（身份键，改它会让 `GetAccountByEmail` 指向漂移，要换应该删除后重插）；
不改 `created_at`（入库时间，不可变）；也不改租约字段。

---

## 2. 测试证据

### 2.1 验收命令（全部在 worktree 根跑）

```
### go build ./...
OK
### go vet ./...
OK
### go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool	0.477s
ok  	gptrgtry/internal/pool/sqlite	2.587s
### CGO_ENABLED=0 go build ./...
OK
### go test ./... -count=1
（全部 ok,无 FAIL —— 全仓 20 个包,含 cmd/regtest）
### go test ./internal/pool/... -count=1 -v | grep -c "^--- PASS"
39
### git status --short
(空 —— 工作区干净)
```

`go test ./... -count=1` 里**没有任何 FAIL**；`CGO_ENABLED=0 go build ./...` 通过。

### 2.2 本轮新增的测试（7 条）

| # | 测试名 | 对应 | 断言要点 |
|---|---|---|---|
| 1 | `TestWithTx_AcquireLeaseWorks` | F1 | 事务内 `AcquireLease` 不报错、拿到非空令牌；**提交后**状态是 `in_use` |
| 2 | `TestWithTx_AcquireLeaseRollsBack` | F1 | 事务内领号后 fn 返回错误 ⇒ 回滚；事务外看状态仍 `fresh`、`lease_token` 是 `NULL` |
| 3 | `TestWithTx_IncrementForbiddenWorks` | F1 | 事务内 `IncrementForbidden` 返回新计数 **1**；提交后库里 `forbidden_count == 1` |
| 4 | `TestWithTx_IncrementForbiddenRollsBack` | F1 | 事务内 +1 后回滚 ⇒ 事务外 `forbidden_count == 0` |
| 5 | `TestWithTx_RenewLeaseWorks` | F1 | 事务内 `RenewLease` 不报错、`ExpiresAt` 变大；提交后库里 `lease_expires_at` 就是续租后的值 |
| 6 | `TestRenewLease_ExpiredLeaseIsRejected` | F2 | 时钟推过到期点 ⇒ `RenewLease` 返回 `ErrLeaseLost`；且 `lease_expires_at` **没被推后** |
| 7 | `TestReleaseLease_ABAStaleTokenCannotReleaseNewLease` | F3 | A 的旧令牌归还被拒（`ErrLeaseLost`）；B 的租约原封不动（`in_use` + 令牌仍是 B 的） |

**辅助函数改动**：`newStoreClocked(t) (*Store, *time.Time)`（新增，时钟可推进），
`newStore(t)` 改为它的包装（行为不变）。
**接口改动**：`internal/pool/store.go` 只改了 `UpdateAccount` 的**注释**，签名未动。

**测试总数**：32（上一轮）→ **39**（本轮后）。
**仍然全部离线、无 `time.Sleep`**。

### 2.3 格式

`core.autocrlf=true`，工作区 CRLF / 索引 LF，所以按 brief 用索引版本复核：

```
$ git show :internal/pool/sqlite/sqlite.go | gofmt -d
（无输出）
$ git show :internal/pool/sqlite/sqlite_test.go | gofmt -d
（无输出）
$ git show :internal/pool/store.go | gofmt -d
（无输出）
```

只对本卡新增/修改的三个文件跑过 `gofmt -w`，没碰全仓库其它文件。

---

## 3. 变异自证（brief 要求的四条，每条都是 RED 的真实输出）

### 变异 A · 去掉 `claimAccount` UPDATE 里的 `AND status = 'fresh'`

```
WHERE id = ?`,
=== 变异 A:去掉 claimAccount 的 AND status='fresh' ===
--- FAIL: TestAcquireLease_SecondCallTakesAnother (0.08s)
    sqlite_test.go:468: 候选已经过时(不是 fresh),claimAccount 却把它领走了
--- FAIL: TestAcquireLease_ClaimGuardRejectsStaleCandidate (0.06s)
    sqlite_test.go:468: 候选已经过时(不是 fresh),claimAccount 却把它领走了
FAIL	gptrgtry/internal/pool/sqlite	3.423s
```

### 变异 B · 去掉 `ReleaseLease` 的令牌校验

```
WHERE id = (SELECT id FROM accounts WHERE 1 = 1 LIMIT 1)`,
=== 变异 B:去掉 ReleaseLease 的令牌校验 ===
--- FAIL: TestReleaseLease_StaleToken (0.03s)
    sqlite_test.go:667: 错误 = <nil>,想要 ErrLeaseLost
--- FAIL: TestReleaseLease_ABAStaleTokenCannotReleaseNewLease (0.02s)
    sqlite_test.go:723: 错误 = <nil>,想要 ErrLeaseLost
FAIL	gptrgtry/internal/pool/sqlite	1.994s
```

> brief 要求的「`TestReleaseLease_StaleToken` **与新的 ABA 测试**都变红」——**两条都红了** ✓

### 变异 C · 去掉 `RenewLease` 条件里的 `lease_expires_at > ?`

```
=== 变异 C:去掉 RenewLease 的 lease_expires_at > ? ===
--- FAIL: TestRenewLease_ExpiredLeaseIsRejected (0.07s)
    sqlite_test.go:576: 错误 = <nil>,想要 ErrLeaseLost
FAIL	gptrgtry/internal/pool/sqlite	3.607s
```

> 这条守卫现在**有测试钉住了**（评审实测时它是完全未覆盖的）。

### 变异 D · 破坏 F1 的新结构（让 `inTx` 时又去开事务）

把三个方法里的 `if s.inTx {` 改成 `if false {`（`runInTx` 的嵌套守卫**故意不动**）：

```
=== 变异 D:破坏 F1 的事务内分支(让 inTx 时又去开事务) ===
--- FAIL: TestWithTx_AcquireLeaseWorks (0.02s)
    sqlite_test.go:984: WithTx: 不能在事务里再开事务
--- FAIL: TestWithTx_AcquireLeaseRollsBack (0.02s)
    sqlite_test.go:1017: 错误 = 不能在事务里再开事务,想要 boom
--- FAIL: TestWithTx_IncrementForbiddenWorks (0.02s)
    sqlite_test.go:1052: WithTx: 不能在事务里再开事务
--- FAIL: TestWithTx_IncrementForbiddenRollsBack (0.02s)
    sqlite_test.go:1080: 错误 = 不能在事务里再开事务,想要 boom
--- FAIL: TestWithTx_RenewLeaseWorks (0.02s)
    sqlite_test.go:1112: WithTx: 不能在事务里再开事务
FAIL	gptrgtry/internal/pool/sqlite	1.907s
```

> F1 的 5 条新测试**全部变红**；同时 `TestWithTx_NestedRejected` **仍然绿**
> （`runInTx` 的嵌套守卫没被动过）—— 符合 brief「嵌套 WithTx 仍然要报错」的要求。

### 还原与终态

四条变异**逐一跑完立刻 `git checkout -- internal/pool/sqlite/sqlite.go` 还原**，
没有留下任何探针文件。还原后核对：

```
$ grep -n "if s.inTx {" internal/pool/sqlite/sqlite.go
116:	if s.inTx {      (Close)
222:	if s.inTx {      (runInTx —— 嵌套 WithTx 的守卫,还在)
401:	if s.inTx {      (AcquireLease)
529:	if s.inTx {      (RenewLease)
663:	if s.inTx {      (IncrementForbidden)
```

还原后重跑：`go build ./... && go vet ./... && go test ./... -count=1` 全绿、
`CGO_ENABLED=0 go build ./...` 通过、`git status --short` **为空**。

---

## 4. 本轮没做的（按 brief 留在账本里）

`M-A` ~ `M-F` 明确不进本轮，我**一个字没动**：

- **M-A** `SetStatus` 不清租约字段；
- **M-B** `mapWriteError` 把所有约束错误都写成「唯一性冲突」；`device_id` 冲突不是 sentinel；
- **M-C** 邮箱归一化扩到写入侧，`Account.Email` 往返不等于原串；
- **M-D** `InsertAccount` 不校验 `device_id` 非空；
- **M-E** `AcquireLease` 用 `s.now()` 而非 `s.nowSec()`；
- **M-F** `InsertAccount` 挡词表外状态没有单写测试。

（`M-G` = F4，本轮已修。）

---

## 5. 顾虑

### 顾虑 1 · F1 让 `SetStatus` 变得**更容易**踩到 M-A

F1 之后，P3-9 可以在一个事务里连着做「`IncrementForbidden` +1」与「`SetStatus` → suspect/banned」。
而 **M-A（`SetStatus` 不清租约字段）** 恰好在这个组合旁边：
把 `in_use` 的号直接改成 `fresh`/`banned` 会**留下陈旧的 `lease_token`**，
而 `ReclaimExpiredLeases` 的 WHERE 要求 `status='in_use'` ⇒ 这个号**永远不会被回收**。

也就是说：**F1 把 P3-9 想要的组合打开了，也把 M-A 的坑放到了同一条路上。**
建议下一轮（或 triage 时）优先处理 M-A ——
最小改法是 `SetStatus` 在状态离开 `in_use` 时顺手清租约字段，或 `ReclaimExpiredLeases` 的
WHERE 放宽成「`lease_expires_at` 已过期」而不看 `status`。
**我没有在这一轮动它**（brief 明确说不进本轮，且它属于状态迁移语义 = P3-3 的地盘）。

### 顾虑 2 · `errNestedTx` 是不导出的 sentinel

嵌套 `WithTx` 报的 `errNestedTx` 是包内私有变量，**下游没法 `errors.Is`** ，只能靠错误文本认。
如果 P3-4/P3-9 想判断「是不是嵌套事务」，建议把它提到 `pool` 包里做成导出的 sentinel
（例如 `pool.ErrNestedTx`）。这属于**改接口包**，本轮没做，请协调方拍板。

### 顾虑 3 · 事务内 `AcquireLease` 返回的 `Account` 是**那一刻的快照**

事务内领号返回的 `pool.Account` 是领用瞬间的行内容；同一个事务里后续再改这个号，
返回的那份 `Account` 不会跟着变。这是事务隔离的正常语义，但下游若拿它当「当前状态」用会踩。
要在事务内拿到最新值就再 `GetAccount` 一次（同事务内可见未提交改动）。

### 顾虑 4 · `AcquireLease` 在事务内用的是**外层事务的快照**

`_txlock=immediate` 下事务一开始就持有写锁 ⇒ 并发的另一个取号事务被 SQLite 挡在外面（串行）。
所以事务内领号不会与外部领号「撞车」，但**代价是整个事务期间独占写锁** ——
事务里别放慢操作（网络调用绝对不行）。

### 顾虑 5 · F2 的测试用「把时钟往前推」模拟过期，不是真的过期

这是刻意为之（brief 要求不用 `time.Sleep`）。真实场景里租约过期是**墙钟**推进，
而本测试把 `Store.now` 推到将来。两者对 `RenewLease` 的判定是同一条 SQL 条件，
所以覆盖是等价的；但**它没有覆盖「墙钟真的走过」的路径**（例如机器休眠后时钟跳变）。
考虑到这属于时间语义，不是本卡的不变量，留给 triage。

### 顾虑 6 · 我这一轮仍然**没碰**任何别的卡

状态迁移规则（P3-3）、取号策略（P3-4）、导入流程（P3-5）、额度巡检（P3-6）、
429/401/403 分级动作（P3-8/P3-9）都没实现。
本轮只把**存储层的机械能力**补齐（F1 的事务内可用性）+ 补测试（F2/F3）+ 补注释（F4）。

---

## 6. 提交前自查（照 brief 的清单逐条核对）

- [x] F1：事务内 `AcquireLease` / `RenewLease` / `IncrementForbidden` **都不报「不能在事务里再开事务」**；
      嵌套 `WithTx` **仍然报**（`TestWithTx_NestedRejected` 绿，变异 D 下也没受影响）。
- [x] F2：去掉 `lease_expires_at > ?` ⇒ F2 的新测试**变红**（变异 C 实测）。
- [x] F3：去掉 `ReleaseLease` 的令牌校验 ⇒ F3 的新测试**变红**（变异 B 实测）。
- [x] F4：`store.go` 的 `UpdateAccount` 注释与实现一致（**只改注释，未改签名**）。
- [x] `go build ./... && go vet ./... && go test ./... -count=1` 全绿；`CGO_ENABLED=0 go build ./...` 通过。
- [x] `git status` 除了要提交的文件没有别的残留（空）。
- [x] 提交用显式路径 `git add internal/pool`；**没有** `git add -A` / `git add .`。
- [x] 提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。
- [x] 临时探针跑完立刻删/还原，**绝不提交**（本轮是就地改一行 → 跑 → `git checkout --`，没建文件）。
- [x] **真实网络端到端没跑**（本卡本来也不该跑）。
