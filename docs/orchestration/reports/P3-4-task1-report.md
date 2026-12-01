# P3-4 · Task 1 报告 —— 存储层的 M82 / M94

- **卡片**：`docs/orchestration/tasks/P3-4.md`（**未改动**，状态由协调方统一改写）
- **需求书**：`.superpowers/sdd/2026-12-02-p3-4-lease-scheduler/task-1-brief.md`
- **范围**：只做 Task 1 —— SQLite 存储层的两处 SQL 改动 + 五条测试。**不写调度器**。
- **状态**：DONE_WITH_CONCERNS（功能全部完成且全绿；顾虑见 §六，都是**brief 与实现现状的偏差**，不影响交付物）
- **实现 commit**：`3eb7d9e2ce4afb5ab7d6803e8cd9f7b007bc6b76`
  （`fix(pool): SetStatus 离开 in_use 清租约字段,ReleaseLease 只认 in_use`）
- **修复轮 1 commit**：`4979e8c33dfd6a8d7731eb12ac76f49055c5a2ed`
  （`test(pool): 补 M94 的 fresh+真令牌边界与 M82 的残留令牌边界` —— 评审 Important-2 + Minor-1，详见 **§七**）

---

## 一、改了哪两处 SQL（改后的**完整** SQL）

### 1.1 M82 · `SetStatus` 离开 `in_use` 时清租约字段

文件：`internal/pool/sqlite/sqlite.go`，方法 `SetStatus`。

```go
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  status = ?, status_until = ?, last_error = ?, updated_at = ?,
  lease_token      = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_token      END,
  lease_expires_at = CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_expires_at END
WHERE id = ?`,
		string(st), toDBTime(until), nullString(reason), toDBTime(now),
		string(st), string(st), id,
	)
```

- 判据是**新状态**：`?` 传的是 `string(st)`，**传两次**（两个 CASE 各一个）。
- 改成 `in_use` 时**保留**原租约字段。
- `last_error` / `status_until` / `updated_at` 的写法**一个字没动** —— reason 不会被写丢（S5 钉住）。
- 错误处理（`checkAffected`）**未改**。

### 1.2 M94 · `ReleaseLease` 只允许从 `in_use` 迁出

文件：`internal/pool/sqlite/sqlite.go`，方法 `ReleaseLease`。

```go
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET
  status = ?, status_until = ?, lease_token = NULL, lease_expires_at = NULL, updated_at = ?
WHERE lease_token = ? AND status = 'in_use'`,
		string(next), toDBTime(until), toDBTime(now), token,
	)
```

- WHERE **只加**了 `AND status = 'in_use'`。
- **没有**加 `lease_expires_at > now` 之类的过期校验（P3-3 的 M93 已拍板「不校验过期」，慢请求走 `RenewLease` 续租）。
- 错误处理**未改**：`RowsAffected() != 1` 依旧返回 `pool.ErrLeaseLost` —— 「令牌对不上」与「状态不是 `in_use`」都走这一条。

### 1.3 未改动的东西（逐条自查）

| 项 | 状态 |
|---|---|
| `internal/pool/store.go`（`pool.Store` 接口 15 个方法） | **一个字未改**，本任务不产生任何新导出符号 |
| `internal/pool/state.go`（P3-3 状态机） | **未改** |
| `internal/pool/sqlite/schema.sql` / `schema_index.sql` | **未改**（表结构不变） |
| `internal/pool/lease.go` | **未新建**（Task 2 的活） |
| `docs/orchestration/tasks/P3-4.md` | **未改**（含状态） |

新增的只有一个**未导出**的测试辅助函数 `leaseFields`（在测试文件里，同包可见）—— 不构成新的导出符号。

---

## 二、测试（`internal/pool/sqlite/sqlite_test.go`，包名 `sqlite`）

五条测试全部写齐，复用文件里已有的 `newStore` / `insertFresh` / `baseTime`：

| # | 测试名 | 场景 | 断言方式 |
|---|---|---|---|
| S1 | `TestSetStatus_LeavingInUseClearsLease` | 领用 → `SetStatus(suspect, …, "http_403")` | **直接查 `st.db`** 断言 `lease_token` / `lease_expires_at` 都是 NULL |
| S2 | `TestSetStatus_ToInUseKeepsLease` | 领用 → `SetStatus(in_use, …)` | 查库断言 `lease_token` **原样保留** |
| S3 | `TestReleaseLease_FromNonInUseStatusIsRejected` | 领用 → **裸 SQL** 把 `status` 改成 `'suspect'`（**不动 `lease_token`**）→ `ReleaseLease(token, fresh, …)` | `ErrLeaseLost` + `status` 仍是 `suspect` |
| S4 | `TestReleaseLease_FromFreshAccountIsRejected` | fresh 的号（没领用过）→ `ReleaseLease(随便一个 token, fresh, …)` | `ErrLeaseLost` + `status` 不变 |
| S5 | `TestSetStatus_ReasonStillRecorded` | `SetStatus(suspect, …, "http_403")` | `last_error == "http_403"` |

两个关键约束都遵守了：

- **S3 用裸 SQL**（`st.db.Exec("UPDATE accounts SET status = 'suspect' WHERE id = ?")`）改 `status`，
  **没有**用 `SetStatus` —— 用了的话 M82 会把令牌一起清掉，`ReleaseLease` 会因**令牌不匹配**失败，
  测的就不是 M94 了。
- **S2 先领用再 `SetStatus(in_use)`** —— 没领用过的话租约字段本来就是 NULL，测不出东西。
  S1/S2 都额外加了**前置条件断言**（领用后 `lease_token` 必须等于 `lease.Token`），
  避免断言变成空转。

### 2.1 Step 2：改实现**之前**的真实输出（RED）

```bash
go test ./internal/pool/sqlite/ -run 'TestSetStatus_LeavingInUseClearsLease|TestSetStatus_ToInUseKeepsLease|TestReleaseLease_FromNonInUseStatusIsRejected|TestReleaseLease_FromFreshAccountIsRejected|TestSetStatus_ReasonStillRecorded' -count=1 -v
```

```text
=== RUN   TestSetStatus_LeavingInUseClearsLease
    sqlite_test.go:886: lease_token = "55df2330-a262-42c8-b505-21dc0873812d",想要 NULL
    sqlite_test.go:889: lease_expires_at = 1796126460,想要 NULL
--- FAIL: TestSetStatus_LeavingInUseClearsLease (0.06s)
=== RUN   TestSetStatus_ToInUseKeepsLease
--- PASS: TestSetStatus_ToInUseKeepsLease (0.05s)
=== RUN   TestReleaseLease_FromNonInUseStatusIsRejected
    sqlite_test.go:942: 错误 = <nil>,想要 ErrLeaseLost
--- FAIL: TestReleaseLease_FromNonInUseStatusIsRejected (0.03s)
=== RUN   TestReleaseLease_FromFreshAccountIsRejected
--- PASS: TestReleaseLease_FromFreshAccountIsRejected (0.02s)
=== RUN   TestSetStatus_ReasonStillRecorded
--- PASS: TestSetStatus_ReasonStillRecorded (0.03s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.518s
FAIL
```

> **与 brief 的偏差（顾虑 1）**：brief 写「Expected: **S1 / S2 / S3** 失败（S4 / S5 通过）」。
> 实际是 **S1 / S3 失败**，S2 / S4 / S5 通过。
> 原因：S2 的语义（改成 `in_use` 时**保留**租约字段）在旧实现下**本来就成立** ——
> 旧 `SetStatus` 压根不碰租约字段。S2 是**对 M2 变异的回归护栏**，不是「当前就失败」的测试。
> brief 的 Step 6 也把 S2 指定为 M2 的必红测试 —— 那要求 S2 在正确实现下是**绿**的，
> 两者自洽，不影响交付。

### 2.2 Step 5：改实现**之后**的真实输出（GREEN）

```bash
go test ./internal/pool/sqlite/ -run 'TestSetStatus_LeavingInUseClearsLease|TestSetStatus_ToInUseKeepsLease|TestReleaseLease_FromNonInUseStatusIsRejected|TestReleaseLease_FromFreshAccountIsRejected|TestSetStatus_ReasonStillRecorded' -count=1 -v
```

```text
=== RUN   TestSetStatus_LeavingInUseClearsLease
--- PASS: TestSetStatus_LeavingInUseClearsLease (0.03s)
=== RUN   TestSetStatus_ToInUseKeepsLease
--- PASS: TestSetStatus_ToInUseKeepsLease (0.03s)
=== RUN   TestReleaseLease_FromNonInUseStatusIsRejected
--- PASS: TestReleaseLease_FromNonInUseStatusIsRejected (0.02s)
=== RUN   TestReleaseLease_FromFreshAccountIsRejected
--- PASS: TestReleaseLease_FromFreshAccountIsRejected (0.02s)
=== RUN   TestSetStatus_ReasonStillRecorded
--- PASS: TestSetStatus_ReasonStillRecorded (0.02s)
PASS
ok  	gptrgtry/internal/pool/sqlite	1.366s
```

---

## 三、变异自证（M1 / M2 / M3）—— 真实 RED 输出

### 3.0 先说清楚变异手法（顾虑 2）

brief 给的 M1/M2 写法是把 `CASE WHEN ? <> 'in_use'` 改成 `CASE WHEN 0` / `CASE WHEN 1`。
**这会把 SQL 里的两个 `?` 占位符去掉**，而参数个数仍然是 7 —— 于是
**modernc.org/sqlite 驱动不校验参数个数，多余参数被静默忽略**，
`args[4]`（状态字符串 `"suspect"`）被绑到了 `WHERE id = ?` 上，UPDATE 影响 0 行，
`SetStatus` 返回「账号不存在」。

> 这类变异**确实会红**，但红的原因不是「租约字段没被清掉」，
> 与 M82/M94 的语义**不自洽**（测到的是参数错位，不是清租约逻辑）。

所以我**额外**跑了一组**保留占位符个数**的**忠实变体**，让红的原因正是目标缺陷：

| 变异 | brief 的写法（占位符数变了） | **我用的忠实变体（占位符数不变）** |
|---|---|---|
| M1（不清租约字段） | `CASE WHEN 0` | `CASE WHEN ? <> 'in_use' AND 0`（条件恒假） |
| M2（总是清租约字段） | `CASE WHEN 1` | `CASE WHEN ? IS NOT NULL`（条件恒真） |
| M3（去掉 M94 的修法） | `WHERE lease_token = ?` | 同左（无占位符变化，brief 写法即忠实写法） |

**两组都红**，brief 要求的「M1→S1 红 / M2→S2 红 / M3→S3 红」全部满足。
下面 §3.1~§3.3 贴**忠实变体**的 RED 输出（红的原因正是目标缺陷），
§3.4 附上 brief 字面写法的输出备查。

每次变异后都用 **`git checkout -- internal/pool/sqlite/sqlite.go`** 还原
（实现先 `git add` 入索引，`checkout` 还原回来的是**新实现**而不是旧版本），
还原后重跑全量测试确认仍然全绿。

### 3.1 M1 —— `SetStatus` 不清租约字段 → **S1 红**

```bash
python .tmp_mutate.py M1   # CASE WHEN ? <> 'in_use'  ->  CASE WHEN ? <> 'in_use' AND 0
go test ./internal/pool/sqlite/ -run 'TestSetStatus_LeavingInUseClearsLease|TestSetStatus_ToInUseKeepsLease|TestReleaseLease_FromNonInUseStatusIsRejected|TestReleaseLease_FromFreshAccountIsRejected|TestSetStatus_ReasonStillRecorded' -count=1 -v
```

```text
mutated M1: 2 occurrence(s)
=== RUN   TestSetStatus_LeavingInUseClearsLease
    sqlite_test.go:886: lease_token = "ad352461-2029-49fe-972a-3d35b478f684",想要 NULL
    sqlite_test.go:889: lease_expires_at = 1796126460,想要 NULL
--- FAIL: TestSetStatus_LeavingInUseClearsLease (0.03s)
=== RUN   TestSetStatus_ToInUseKeepsLease
--- PASS: TestSetStatus_ToInUseKeepsLease (0.02s)
=== RUN   TestReleaseLease_FromNonInUseStatusIsRejected
--- PASS: TestReleaseLease_FromNonInUseStatusIsRejected (0.02s)
=== RUN   TestReleaseLease_FromFreshAccountIsRejected
--- PASS: TestReleaseLease_FromFreshAccountIsRejected (0.02s)
=== RUN   TestSetStatus_ReasonStillRecorded
--- PASS: TestSetStatus_ReasonStillRecorded (0.02s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.255s
FAIL
```

红的原因正是目标缺陷：**租约字段没被清掉**（`lease_token` / `lease_expires_at` 都有值）。
且**只有 S1 红** —— 精确命中。

### 3.2 M2 —— `SetStatus` 总是清租约字段 → **S2 红**

```bash
python .tmp_mutate.py M2   # CASE WHEN ? <> 'in_use'  ->  CASE WHEN ? IS NOT NULL
go test ./internal/pool/sqlite/ -run 'TestSetStatus_LeavingInUseClearsLease|TestSetStatus_ToInUseKeepsLease|TestReleaseLease_FromNonInUseStatusIsRejected|TestReleaseLease_FromFreshAccountIsRejected|TestSetStatus_ReasonStillRecorded' -count=1 -v
```

```text
mutated M2: 2 occurrence(s)
=== RUN   TestSetStatus_LeavingInUseClearsLease
--- PASS: TestSetStatus_LeavingInUseClearsLease (0.07s)
=== RUN   TestSetStatus_ToInUseKeepsLease
    sqlite_test.go:913: lease_token = NULL,想要原样保留
--- FAIL: TestSetStatus_ToInUseKeepsLease (0.06s)
=== RUN   TestReleaseLease_FromNonInUseStatusIsRejected
--- PASS: TestReleaseLease_FromNonInUseStatusIsRejected (0.07s)
=== RUN   TestReleaseLease_FromFreshAccountIsRejected
--- PASS: TestReleaseLease_FromFreshAccountIsRejected (0.05s)
=== RUN   TestSetStatus_ReasonStillRecorded
--- PASS: TestSetStatus_ReasonStillRecorded (0.06s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.543s
FAIL
```

红的原因正是目标缺陷：**改成 `in_use` 时租约字段被清掉了**。
且**只有 S2 红** —— 精确命中。

### 3.3 M3 —— `ReleaseLease` 去掉 `AND status = 'in_use'` → **S3 红**

```bash
python .tmp_mutate.py M3   # WHERE lease_token = ? AND status = 'in_use'  ->  WHERE lease_token = ?
go test ./internal/pool/sqlite/ -run 'TestSetStatus_LeavingInUseClearsLease|TestSetStatus_ToInUseKeepsLease|TestReleaseLease_FromNonInUseStatusIsRejected|TestReleaseLease_FromFreshAccountIsRejected|TestSetStatus_ReasonStillRecorded' -count=1 -v
```

```text
mutated M3: 1 occurrence(s)
=== RUN   TestSetStatus_LeavingInUseClearsLease
--- PASS: TestSetStatus_LeavingInUseClearsLease (0.07s)
=== RUN   TestSetStatus_ToInUseKeepsLease
--- PASS: TestSetStatus_ToInUseKeepsLease (0.06s)
=== RUN   TestReleaseLease_FromNonInUseStatusIsRejected
    sqlite_test.go:942: 错误 = <nil>,想要 ErrLeaseLost
--- FAIL: TestReleaseLease_FromNonInUseStatusIsRejected (0.07s)
=== RUN   TestReleaseLease_FromFreshAccountIsRejected
--- PASS: TestReleaseLease_FromFreshAccountIsRejected (0.05s)
=== RUN   TestSetStatus_ReasonStillRecorded
--- PASS: TestSetStatus_ReasonStillRecorded (0.06s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.541s
FAIL
```

红的原因正是目标缺陷：**状态是 `suspect`（撕裂写）时归还没有被拒**，`status` 被洗回 `fresh`。
且**只有 S3 红** —— 精确命中。

### 3.4 附：brief 字面写法的 RED 输出（备查）

M1 字面写法 `CASE WHEN 0`：

```text
mutated M1: 2 occurrence(s)
=== RUN   TestSetStatus_LeavingInUseClearsLease
    sqlite_test.go:881: SetStatus: 账号不存在: id=1
--- FAIL: TestSetStatus_LeavingInUseClearsLease (0.02s)
=== RUN   TestSetStatus_ToInUseKeepsLease
    sqlite_test.go:908: SetStatus: 账号不存在: id=1
--- FAIL: TestSetStatus_ToInUseKeepsLease (0.04s)
=== RUN   TestReleaseLease_FromNonInUseStatusIsRejected
--- PASS: TestReleaseLease_FromNonInUseStatusIsRejected (0.06s)
=== RUN   TestReleaseLease_FromFreshAccountIsRejected
--- PASS: TestReleaseLease_FromFreshAccountIsRejected (0.06s)
=== RUN   TestSetStatus_ReasonStillRecorded
    sqlite_test.go:979: SetStatus: 账号不存在: id=1
--- FAIL: TestSetStatus_ReasonStillRecorded (0.05s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.371s
FAIL
```

M2 字面写法 `CASE WHEN 1`：

```text
mutated M2: 2 occurrence(s)
=== RUN   TestSetStatus_ToInUseKeepsLease
    sqlite_test.go:908: SetStatus: 账号不存在: id=1
--- FAIL: TestSetStatus_ToInUseKeepsLease (0.02s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.182s
FAIL
```

两条都红（S1 / S2 必红的要求满足），但红的原因是**参数错位**而不是目标缺陷 —— 见 §3.0。

### 3.5 还原验证

每次变异后 `git checkout -- internal/pool/sqlite/sqlite.go` 还原，三条跑完后：

```bash
go test ./internal/pool/... -count=1
```

```text
ok  	gptrgtry/internal/pool	0.687s
ok  	gptrgtry/internal/pool/sqlite	4.029s
```

**故意改坏的代码没有进仓库**（实现 commit 的 diff 只有 §一 的两处 SQL + 注释 + 新测试）。

---

## 四、构建 / 测试输出摘要

```bash
go build ./...          # BUILD_OK
go vet ./...            # VET_OK
CGO_ENABLED=0 go build ./...   # CGO0_BUILD_OK
go test ./... -count=1
```

```text
ok  	gptrgtry/cmd/regtest	0.523s
ok  	gptrgtry/internal/auth	0.259s
ok  	gptrgtry/internal/browserfp	0.614s
ok  	gptrgtry/internal/fingerprint	0.584s
ok  	gptrgtry/internal/httpclient	0.838s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.404s
ok  	gptrgtry/internal/mailbox	1.725s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.566s
ok  	gptrgtry/internal/pool	0.600s
ok  	gptrgtry/internal/pool/sqlite	4.160s
ok  	gptrgtry/internal/prooftoken	0.798s
ok  	gptrgtry/internal/proxy	0.225s
ok  	gptrgtry/internal/register	0.307s
ok  	gptrgtry/internal/sentinel	0.368s
ok  	gptrgtry/internal/so	0.562s
ok  	gptrgtry/internal/totp	0.518s
ok  	gptrgtry/internal/turnstile	0.783s
ok  	gptrgtry/internal/util	0.654s
```

sqlite 包逐条统计（`go test ./internal/pool/sqlite/ -count=1 -v`）：

- `--- PASS`：**46** 条（既有 41 条 + 新增 5 条）
- `--- FAIL`：**0** 条

**既有 41 条 sqlite 测试未受影响** —— 它们都是「先领用（`status=in_use`）再归还」的路径，
M94 的 `AND status = 'in_use'` 对它们成立。

### 格式检查（`core.autocrlf=true`）

按 brief 的口径，用索引内容判断：

```bash
git show :internal/pool/sqlite/sqlite.go     | gofmt -d   # 无输出
git show :internal/pool/sqlite/sqlite_test.go | gofmt -d   # 无输出
```

→ **两个文件格式干净**。没有对全仓库跑 `gofmt -w`。

---

## 五、commit SHA

| SHA | 说明 |
|---|---|
| `3eb7d9e2ce4afb5ab7d6803e8cd9f7b007bc6b76` | `fix(pool): SetStatus 离开 in_use 清租约字段,ReleaseLease 只认 in_use` —— 实现 + 五条测试（S1~S5） |
| `974239e` | `docs(p3-4): Task 1 报告(存储层 M82/M94,含三条变异 RED 证据)` —— **本报告主体** |
| `4979e8c33dfd6a8d7731eb12ac76f49055c5a2ed` | `test(pool): 补 M94 的 fresh+真令牌边界与 M82 的残留令牌边界` —— **修复轮 1**（S6/S7，详见 §七） |

提交用**显式路径**（`git commit ... internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go`），
没有 `git add -A` / `git add .`。临时辅助脚本（`.tmp_mutate.py` 等）**用完即删**，未进仓库。

---

## 六、顾虑

1. **brief 的 Step 2 预期与实际不符（不影响交付）**
   brief 说 Step 2 应「S1 / S2 / S3 失败」，实际只有 **S1 / S3** 失败，S2 在旧实现下本来就成立
   （旧 `SetStatus` 不碰租约字段）。S2 是 **M2 的回归护栏**，brief 的 Step 6 也正是这么指定的 —— 两处自洽。
   建议协调方在 brief 里把 Step 2 的预期改成「S1 / S3 失败」。

2. **brief 的 M1 / M2 变异写法与实现路径不自洽（已用忠实变体补齐）**
   `CASE WHEN 0` / `CASE WHEN 1` 会去掉两个 `?` 占位符，而参数个数没变 →
   多余参数被驱动**静默忽略**，`WHERE id = ?` 被绑上状态字符串 → 影响 0 行 → 报「账号不存在」。
   测试确实红，但测到的是**参数错位**而不是 M82 的清租约逻辑。
   我另外跑了保留占位符个数的忠实变体（`AND 0` / `? IS NOT NULL`），红的原因正是目标缺陷（见 §3.1~§3.3）。
   **两组都红**，brief 的硬性要求满足。变异脚本与备份都是临时的，已删除。

3. **顺带发现：modernc.org/sqlite 不校验「参数个数 vs 占位符个数」**
   多余参数被静默忽略、参数按位置前绑，于是 **SQL 占位符一改就可能变成「影响 0 行」的迷惑错误**
   （本次变异就是这个现象），而不是明确的「参数个数不对」错误。
   本卡范围外、**未做处置**，仅记录给后续：如果存储层以后集中改动 SQL，
   建议加一条「占位符个数 == 参数个数」的自检，或改成参数与占位符一一对应的写法。

4. **M94 的 `'in_use'` 是硬编码字面量**
   与 sqlite 层既有的 `status = 'fresh'`（`claimAccount`）风格一致；
   若将来状态词表改名，这里要跟着改。风险低，暂不动。

5. **`SetStatus(id, in_use, …)` 在存储层不拦**
   改成 `in_use` 会**保留**原租约字段（这正是 M82 要的语义），但这意味着
   「把状态写成 `in_use` 却没领租约」这种半吊子状态在存储层是允许的。
   领用只走 `AcquireLease` —— 这是既有设计，**本卡不改接口、不做处置**，
   留给 Task 2 的调度器去保证调用顺序。

6. **工作区 CRLF / 索引 LF**
   按 `core.autocrlf=true` 的既有口径处理：改动通过脚本写入以保持工作区 CRLF，
   判断格式一律用 `git show :<file> | gofmt -d`。提交内容在索引里是 LF（干净）。

---

# 修复轮 1 —— 评审 Important-2 与 Minor-1

> 评审结论：规格符合度 ✅、无 Critical；**1 条 Important 必须修**（M94 边界没测试钉住），
> **1 条 Minor 经协调方授权一并修**（M82 判别力的盲区）。
>
> 协调方同时确认：**上一轮的顾虑 1/2 是 brief 的措辞缺陷，不是实现缺陷** ——
> 已在 `2b64d9e` 订正方案（Step 2 预期改成「S1/S3 失败，S2/S4/S5 通过」；
> M1/M2 改成保留 SQL 占位符个数的写法，并新增 §2.2 写死这条约定）。

- **本轮范围**：**只加测试**（S6 / S7）。**生产代码一个字节未改**。
- **本轮 commit**：`4979e8c33dfd6a8d7731eb12ac76f49055c5a2ed`
  — `test(pool): 补 M94 的 fresh+真令牌边界与 M82 的残留令牌边界`
- **改动文件**：`internal/pool/sqlite/sqlite_test.go`（**+77 行，0 删除**，纯增量）

## 七.1 两条新用例

### S6 · `TestReleaseLease_FreshAccountWithRealTokenIsRejected`（Important-2）

**钉住的语义**：M94 的边界 —— **一个 fresh 的号，即使手里握着真令牌，也不许归还**。

评审指出的缺口（成立）：S4 传的是 `"no-such-token"` ——
这个令牌**在库里根本不存在**，`WHERE lease_token = ?` 无论加不加 `AND status='in_use'`
都匹配不到行 ⇒ **S4 在改动前后都是绿的**，这条 M94 语义**一条测试都没钉住**。

做法（与评审给的形状一致）：

```go
	id := insertFresh(t, st, "test@example.com")
	const token = "tok-x"
	if _, err := st.db.Exec(
		`UPDATE accounts SET lease_token = ?, lease_expires_at = ? WHERE id = ?`,
		token, baseTime.Add(time.Minute).Unix(), id,
	); err != nil {
		t.Fatalf("裸 SQL 写残留令牌: %v", err)
	}
	// 前置条件:令牌确实在库里(否则这条又变成 S4 那种「令牌不存在」的情形)。
	got, _ := leaseFields(t, st, id)
	if !got.Valid || got.String != token {
		t.Fatalf("前置条件不成立:lease_token = %v,想要 %q", got, token)
	}

	if err := st.ReleaseLease(ctx, token, pool.StatusFresh, time.Time{}); !errors.Is(err, pool.ErrLeaseLost) {
		t.Fatalf("错误 = %v,想要 ErrLeaseLost", err)
	}
	a, err := st.GetAccount(ctx, id)
	...
	if a.Status != pool.StatusFresh {
		t.Errorf("status = %q,想要 %q", a.Status, pool.StatusFresh)
	}
```

- **必须用裸 SQL 写令牌** —— 用 `AcquireLease` 会把 `status` 一起改成 `in_use`，那就退化成 S3 了。
- 加了**前置条件断言**（令牌确实在库里），确保这条测的确实是「真令牌」而不是「不存在的令牌」。
- 断言两件事：`ErrLeaseLost` + **`status` 仍是 `fresh`**（没被洗成别的状态）。

### S7 · `TestSetStatus_NonInUseWithResidualTokenClearsLease`（Minor-1）

**钉住的语义**：M82 的判别力 —— **状态不是 `in_use` 的号，不许留残留令牌**。

评审指出的盲区（成立）：把 CASE 改成「**只有离开 `in_use` 才清**」
（`CASE WHEN ? <> 'in_use' AND status = 'in_use'`）时，**五条测试全绿**。

做法：

```go
	id := insertFresh(t, st, "test@example.com")
	const token = "tok-y"
	if _, err := st.db.Exec(
		`UPDATE accounts SET status = 'suspect', lease_token = ?, lease_expires_at = ? WHERE id = ?`,
		token, baseTime.Add(time.Minute).Unix(), id,
	); err != nil {
		t.Fatalf("裸 SQL 造撕裂写: %v", err)
	}
	// 前置条件:令牌确实残留(否则下面断言是空的)。
	before, _ := leaseFields(t, st, id)
	if !before.Valid || before.String != token {
		t.Fatalf("前置条件不成立:lease_token = %v,想要 %q", before, token)
	}

	if err := st.SetStatus(ctx, id, pool.StatusCooldown, baseTime.Add(10*time.Minute), "upstream 429"); err != nil {
		t.Fatalf("SetStatus: %v", err)
	}

	leaseToken, expires := leaseFields(t, st, id)
	if leaseToken.Valid {
		t.Errorf("lease_token = %q,想要 NULL", leaseToken.String)
	}
	if expires.Valid {
		t.Errorf("lease_expires_at = %d,想要 NULL", expires.Int64)
	}
```

- **裸 SQL** 造撕裂写形态：`status='suspect'` **且**留着一个残留令牌。
- 再 `SetStatus` 成**另一个非 `in_use` 状态**（`cooldown`）。
- **两列都断言**（`lease_token` 与 `lease_expires_at`）—— 只清一列骗不过这条测试。

## 七.2 七条测试的真实运行输出（正确实现 ⇒ 全绿）

```bash
go test ./internal/pool/sqlite/ -run 'TestSetStatus_LeavingInUseClearsLease|TestSetStatus_ToInUseKeepsLease|TestSetStatus_NonInUseWithResidualTokenClearsLease|TestReleaseLease_FromNonInUseStatusIsRejected|TestReleaseLease_FromFreshAccountIsRejected|TestReleaseLease_FreshAccountWithRealTokenIsRejected|TestSetStatus_ReasonStillRecorded' -count=1 -v
```

```text
=== RUN   TestSetStatus_LeavingInUseClearsLease
--- PASS: TestSetStatus_LeavingInUseClearsLease (0.04s)
=== RUN   TestSetStatus_ToInUseKeepsLease
--- PASS: TestSetStatus_ToInUseKeepsLease (0.06s)
=== RUN   TestReleaseLease_FromNonInUseStatusIsRejected
--- PASS: TestReleaseLease_FromNonInUseStatusIsRejected (0.06s)
=== RUN   TestReleaseLease_FromFreshAccountIsRejected
--- PASS: TestReleaseLease_FromFreshAccountIsRejected (0.06s)
=== RUN   TestReleaseLease_FreshAccountWithRealTokenIsRejected
--- PASS: TestReleaseLease_FreshAccountWithRealTokenIsRejected (0.06s)
=== RUN   TestSetStatus_ReasonStillRecorded
--- PASS: TestSetStatus_ReasonStillRecorded (0.06s)
=== RUN   TestSetStatus_NonInUseWithResidualTokenClearsLease
--- PASS: TestSetStatus_NonInUseWithResidualTokenClearsLease (0.06s)
PASS
ok  	gptrgtry/internal/pool/sqlite	1.580s
```

## 七.3 变异自证（修复轮 1 的两条）

⚠️ **两条变异都保持 SQL 占位符个数不变**（方案 §2.2 写死的约定）：
删掉 `?` 会让 modernc 驱动**静默忽略多余参数**，红因会变成「影响行数为 0」而不是被测缺陷。

### M4 · `ReleaseLease` 去掉 `AND status = 'in_use'` → **S6 红**（红因正确）

```bash
python .tmp_mutate2.py M4   # WHERE lease_token = ? AND status = 'in_use'  ->  WHERE lease_token = ?
go test ./internal/pool/sqlite/ -count=1 -v
```

```text
mutated M4: 1 occurrence(s)
    sqlite_test.go:942: 错误 = <nil>,想要 ErrLeaseLost
--- FAIL: TestReleaseLease_FromNonInUseStatusIsRejected (0.07s)
    sqlite_test.go:998: 错误 = <nil>,想要 ErrLeaseLost
--- FAIL: TestReleaseLease_FreshAccountWithRealTokenIsRejected (0.07s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	4.228s
FAIL
```

- **S6 红，红因正是目标缺陷**：「归还成功了（err = nil），想要 ErrLeaseLost」。
- S3 也红 —— M4 就是 M3 那个变异，S3 本来就该红（**新增测试不影响既有判别力**）。
- 全包只有这 **2** 条红（`grep -c '^--- FAIL'` = 2）。

### M5 · `SetStatus` 改成「只有离开 `in_use` 才清」 → **S7 红**（红因正确）

```bash
python .tmp_mutate2.py M5   # CASE WHEN ? <> 'in_use'  ->  CASE WHEN ? <> 'in_use' AND status = 'in_use'
go test ./internal/pool/sqlite/ -count=1 -v
```

```text
mutated M5: 2 occurrence(s)
    sqlite_test.go:1060: lease_token = "tok-y",想要 NULL
    sqlite_test.go:1063: lease_expires_at = 1796126460,想要 NULL
--- FAIL: TestSetStatus_NonInUseWithResidualTokenClearsLease (0.07s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	4.249s
FAIL
```

- **S7 红，红因正是目标缺陷**：残留令牌**没被清掉**（两列都有值）。
- 全包**只有这 1 条**红（`grep -c '^--- FAIL'` = 1）——
  **S1~S6 在这个变异下依然全绿**，正好印证评审说的「盲区」：S7 补上之前没人管这条语义。

### 还原

两条变异跑完都用 **`git checkout -- internal/pool/sqlite/sqlite.go`** 还原，
还原后 `git diff HEAD -- internal/pool/sqlite/sqlite.go` **为空**（生产代码与 HEAD 逐字节一致）：

```bash
go test ./internal/pool/... -count=1
```

```text
ok  	gptrgtry/internal/pool	0.711s
ok  	gptrgtry/internal/pool/sqlite	4.163s
```

**故意改坏的代码没有进仓库**：本轮 commit 的 diff 只有 `internal/pool/sqlite/sqlite_test.go`（+77/-0）。

## 七.4 构建 / 测试输出摘要

```bash
go build ./...               # BUILD_OK
go vet ./...                 # VET_OK
CGO_ENABLED=0 go build ./... # CGO0_BUILD_OK
go test ./... -count=1
```

```text
ok  	gptrgtry/cmd/regtest	0.485s
ok  	gptrgtry/internal/auth	0.224s
ok  	gptrgtry/internal/browserfp	0.617s
ok  	gptrgtry/internal/fingerprint	0.599s
ok  	gptrgtry/internal/httpclient	0.884s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.468s
ok  	gptrgtry/internal/mailbox	1.677s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.570s
ok  	gptrgtry/internal/pool	0.577s
ok  	gptrgtry/internal/pool/sqlite	4.227s
ok  	gptrgtry/internal/prooftoken	0.843s
ok  	gptrgtry/internal/proxy	0.219s
ok  	gptrgtry/internal/register	0.305s
ok  	gptrgtry/internal/sentinel	0.368s
ok  	gptrgtry/internal/so	0.589s
ok  	gptrgtry/internal/totp	0.578s
ok  	gptrgtry/internal/turnstile	0.952s
ok  	gptrgtry/internal/util	0.680s
```

sqlite 包逐条统计（`go test ./internal/pool/sqlite/ -count=1 -v`）：

- `--- PASS`：**48** 条（既有 41 + 第一轮 5 + 本轮 2）
- `--- FAIL`：**0** 条

格式检查（索引口径）：`git show :internal/pool/sqlite/sqlite_test.go | gofmt -d` → **无输出**（干净）。

## 七.5 本轮 commit SHA

| SHA | 说明 |
|---|---|
| `4979e8c33dfd6a8d7731eb12ac76f49055c5a2ed` | `test(pool): 补 M94 的 fresh+真令牌边界与 M82 的残留令牌边界` |

改动范围：`internal/pool/sqlite/sqlite_test.go`，**+77 / -0**（纯增量）。
**生产代码（`sqlite.go`）未改**，`store.go` / `state.go` / schema / `pool.Store` 接口 / 卡片 **全部未改**。

## 七.6 本轮顾虑 / 说明

1. **本轮无新增顾虑**。S6/S7 两条用例在正确实现下绿、在各自变异下红（红因正确），
   变异写法**保留了 SQL 占位符个数**（方案 §2.2 的约定）。

2. **上一轮 §六 的顾虑 1/2/3 仍然有效，但已被协调方订正/立项**：
   - 顾虑 1（Step 2 预期写成「S1/S2/S3 失败」）→ 协调方已在 `2b64d9e` 订正为「S1/S3 失败，S2/S4/S5 通过」；
   - 顾虑 2（M1/M2 的写法删占位符 → 红因错位）→ 协调方已在 `2b64d9e` 改成保留占位符个数的写法，
     本轮 M4/M5 **严格按新写法**执行；
   - 顾虑 3（modernc 不校验参数个数）→ 已立项为账本 **M116**，状态 todo（最终整枝评审 triage），
     本轮**不做处置**。

3. **评审提到的 Important-1（`store.go` 的接口契约注释与 M82 之后的实现漂移）**
   —— 协调方裁定**另开一张小卡**修，**不在本轮**，本轮**没有改 `store.go` 的任何字节**（含注释）。

4. **工作区里 `docs/orchestration/deferred-minors.md` 曾出现一处非本轮的未提交改动**
   （M117~M125 记录），是协调方会话并发写入的，随后由协调方以 `960b3a5` 提交。
   本轮**没有碰它**，也没有把它带进任何 commit（提交一律用显式路径）。
