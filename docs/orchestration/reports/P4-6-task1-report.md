---
id: P4-6-task1-report
card: P4-6
task: Task 1
status: DONE
commit: "f8239c4"
fix1_commit: "8bbb3af"
date: "2026-12-03"
---

# P4-6 Task 1 报告 —— `internal/usage` 包（领域模型 + 存储契约 + 两个实现 + 共享用例套）

## 一、状态

**DONE** —— 实现与 brief **逐字一致**、验收全绿、七条变异全部真红；
实施阶段额外发现的「两个实现在亚秒边界上的语义分歧」（见 §六）**已在**「修复轮 1」**修掉**
（方案订正 `256dbe5` ⇒ 实现 `8bbb3af`，见本文件末尾的「修复轮 1」一节）。

- commit：`f8239c4`（`feat(usage): usage 领域模型 + 存储契约 + 内存/SQLite 两个实现 + 共享用例套`）
- 修复轮 1 commit：`8bbb3af`（`fix(usage): 查询边界也归一到整秒,两个实现同一口径`）
- 本报告单独提交一次（见 §八）。

## 二、交付物（只有 brief 指定的 5 个文件，不许多写）

| 文件 | 行数 | 说明 |
|---|---|---|
| `internal/usage/usage.go` | 114 | 领域模型 `Event` / `Summary`、存储契约 `Store`、`ErrInvalidEvent`、`SubjectPrefixIP`、时间归一与校验 |
| `internal/usage/memory.go` | 76 | `MemoryStore`（内存实现，测试用） |
| `internal/usage/sqlite.go` | 143 | `SQLiteStore`（`modernc.org/sqlite`，纯 Go 驱动）、`DefaultDSN`、`//go:embed schema.sql` |
| `internal/usage/schema.sql` | 9 | `usage_event` 流水表 + `(subject, at)` 索引 |
| `internal/usage/usage_test.go` | 176 | 共享用例套 `runStoreSuite` + 两个实现的入口 `TestMemoryStore` / `TestSQLiteStore` |

**未改动任何已有文件**：本包只依赖标准库与 `modernc.org/sqlite`（`go.mod` 里已是既有依赖，**未新增依赖**）。
**未碰 `internal/gateway/**`**（网关埋点与查询是 Task 2）。

## 三、做了什么

1. **照抄** brief §三·3.1/3.2/3.3/3.4 四段参考实现（`usage.go` / `memory.go` / `schema.sql` / `sqlite.go`），
   与 brief **逐字一致**（未做任何「优化」或改写）。
2. **照抄** brief §五·5.4 的 `usage_test.go` 全文（`runStoreSuite` 共享用例套 + 两个实现各跑一遍）。
3. 覆盖用例 **T46.1 ~ T46.9**：
   - T46.1 记一次成功请求 ⇒ `{1,1,0,2}`
   - T46.2 记一次失败请求 ⇒ `{1,0,1,0}`
   - T46.3 按张数记（`Images=3` ⇒ `Requests=1`、`Images=3`）
   - T46.4 两个主体不串
   - T46.5 没有记录 ⇒ 零值摘要、不报错
   - T46.6 空主体 / 负张数 ⇒ `ErrInvalidEvent`
   - T46.7 时间窗口闭区间 + 零值边界不限 + 只返回本主体
   - T46.8 时刻归一到 UTC 整秒
   - T46.9 两个实现跑**同一套**用例（`runStoreSuite`）⇒ 语义一致
4. **变异自证**七条（见 §五），在**独立工作副本**上做，**工作区全程未被改动**（md5 比对确认）。
5. 提交（**显式 pathspec**，未用 `git add -A` / `git add .`）+ 写本报告。

## 四、验收命令的真实输出

工作目录：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
（分支 `worktree-feature+p2-imgapi-fingerprint-templates`）。

**跑测试前已剥掉 `OPENAI_*` 环境变量**（本次 shell 里本就没有 `OPENAI_*`，仍显式 `unset` 了 12 个常见变量名做保险）：

```bash
unset OPENAI_API_KEY OPENAI_API_BASE OPENAI_BASE_URL OPENAI_TOKEN OPENAI_ACCESS_TOKEN \
      OPENAI_ORG_ID OPENAI_ORGANIZATION OPENAI_API_ORG OPENAI_ACCOUNT_ID \
      OPENAI_EMAIL OPENAI_PASSWORD
go build ./... && go vet ./... && go test ./... -count=1
```

真实输出：

```
BUILD OK
VET OK
ok  	gptrgtry/cmd/regtest	0.657s
ok  	gptrgtry/internal/auth	0.348s
ok  	gptrgtry/internal/browserfp	0.683s
ok  	gptrgtry/internal/fingerprint	0.698s
ok  	gptrgtry/internal/gateway	0.397s
ok  	gptrgtry/internal/httpclient	0.952s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.548s
ok  	gptrgtry/internal/mailbox	1.909s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.710s
ok  	gptrgtry/internal/pool	4.711s
ok  	gptrgtry/internal/pool/authrefresh	0.214s
ok  	gptrgtry/internal/pool/errmap	0.582s
ok  	gptrgtry/internal/pool/imgquota	0.280s
ok  	gptrgtry/internal/pool/sqlite	3.103s
ok  	gptrgtry/internal/prooftoken	0.800s
ok  	gptrgtry/internal/proxy	0.263s
ok  	gptrgtry/internal/register	0.284s
ok  	gptrgtry/internal/sentinel	0.363s
ok  	gptrgtry/internal/so	0.523s
ok  	gptrgtry/internal/token	1.567s
ok  	gptrgtry/internal/totp	0.408s
ok  	gptrgtry/internal/turnstile	0.683s
ok  	gptrgtry/internal/usage	1.532s
ok  	gptrgtry/internal/util	0.536s
```

**格式检查以索引版为准**（`core.autocrlf=true`）：

```bash
for f in usage.go memory.go sqlite.go usage_test.go; do git show :internal/usage/$f | gofmt -d; done
```

真实输出：**四个文件全部为空**（无任何 diff）。

## 五、变异自证（P46-M1 ~ M46-M7）

**做法**：把工作副本 `tar` 复制到**系统临时目录下的独立副本**（`$MUTROOT/repo`），
在副本上改坏 ⇒ 跑 `go test ./internal/usage/ -count=1` ⇒ 还原副本并 md5 比对 ⇒ 再跑一遍必须全绿。
**工作区文件全程未被改动**（变异前后工作区 md5 与 pristine 一致，见 §七）。

**Task 2 的九条变异（M8~M16）本轮未跑**（要改 `internal/gateway/**`，本 Task 不许碰）。

| 编号 | 变异名 | 锚点 | **锚点命中数** | `go test` rc | 编译失败 | panic | **红在哪个用例** | 还原 md5 |
|---|---|---|---|---|---|---|---|---|
| P46-M1 | 不记张数 | `e.At.Unix(), e.Subject, e.Images, ok, e.ErrorKind` | **1** | 1（≠0） | 无 | 无 | `TestSQLiteStore/记一次成功请求`（**T46.1**，首要）<br>`TestSQLiteStore/按张数记不是按请求数记`（T46.3）<br>`TestSQLiteStore/主体之间不串`（T46.4，被连带打红） | 一致 ✓ |
| P46-M2 | 失败数算错 | `out.Failures = out.Requests - out.Successes` | **1** | 1 | 无 | 无 | `TestSQLiteStore/记一次成功请求`（**T46.1 先红**，与变异表注明一致） | 一致 ✓ |
| P46-M3 | 成功数算反 | `COALESCE(SUM(ok), 0)` | **1** | 1 | 无 | 无 | `TestSQLiteStore/记一次成功请求`（T46.1）<br>`TestSQLiteStore/记一次失败请求`（T46.2） | 一致 ✓ |
| P46-M4 | 时间窗口用开区间 | `WHERE subject = ? AND at >= ? AND at <= ?` | **1** | 1 | 无 | 无 | `TestSQLiteStore/时间窗口是闭区间且只返回本主体`（**T46.7**）<br>失败信息：`闭区间内的记录数 = 0,想要 2` | 一致 ✓ |
| P46-M5 | 不过滤主体 | `WHERE subject = ? AND at >= ? AND at <= ?` | **1** | 1 | 无 | 无 | `TestSQLiteStore/时间窗口是闭区间且只返回本主体`（**T46.7**）<br>失败信息：`闭区间内的记录数 = 3,想要 2`（`tok_b` 的记录串进来了） | 一致 ✓ |
| P46-M6 | 不校验记录 | `if err := validate(e); err != nil {` / `return err` / `}` 整块 | **1** | 1 | 无 | 无 | `TestSQLiteStore/空主体与负张数都不许落`（**T46.6**）<br>失败信息：`空主体的错误 = <nil>,想要 ErrInvalidEvent` | 一致 ✓ |
| P46-M7 | 内存实现不归一时刻 | `e = normalizeEvent(e)` 删掉 | **1** | 1 | 无 | 无 | `TestMemoryStore/时刻归一到 UTC 整秒`（**T46.8**）<br>失败信息：`读回的时刻 = 2026-12-03 10:00:00.5 +0000 UTC,想要 2026-12-03 10:00:00 +0000 UTC` | 一致 ✓ |

**每条都满足四条硬约束**：锚点命中数 = 1 ✔ / 不是编译失败 ✔ / 不是 panic ✔ / 红在变异表写的那条用例上 ✔
（P46-M1 除 T46.1/T46.3 外连带打红 T46.4 —— 这是「不记张数」必然会波及「主体之间不串」用例里那句
`got.Images != 2` 的必然结果，**首要红点仍是 T46.1**，与变异表一致）。

**还原后全绿校验**（七条全部还原后再跑一次）：

```
ok  	gptrgtry/internal/usage	1.570s
rc=0
```

**临时辅助工具已删除**：变异用的副本目录与脚本（`$MUTROOT/`、`run_mut.sh`、`run_all.sh`）已 `rm -rf` 删除，
**未进提交**（`git show --stat f8239c4` 只有 5 个文件）。

## 六、与 brief 的偏差

**实现本身：零偏差。** 五个文件与 brief §三/§五 **逐字一致**，没有改写、没有「优化」、没有额外文件。

**唯一需要协调方拍板的一处**（**不是本 Task 引入的偏差**，是照抄方案后暴露出来的**既有语义分歧**）：

### 6.1 两个实现对「亚秒级 `since` 边界」的处理不一致（L16 的语义漂移）

- `internal/usage/memory.go` 的 `Events` 用**原始** `since`/`until` 比较（`e.At.Before(since)`）；
- `internal/usage/sqlite.go` 的 `Events` 先 `normalizeTime(since)`（**截到整秒**）再比较。

⇒ 传入**带纳秒**的 `since` 时，两个实现给出**不同结果**。

**实测（在系统临时目录的独立副本上跑，工作区未动）**：

```
base  = 2026-12-03 10:00:00 UTC
since = 2026-12-03 10:00:00.5 UTC
落一条 At = base 的记录后,查 Events(subject, since, 零值):

    内存实现条数=0, SQLite实现条数=1
```

**为什么没在共享用例套里暴露**：T46.7 用的边界都是**整秒**（`baseTime`、`baseTime+1min`），
两个实现在整秒边界上**行为一致** ⇒ 用例套看不出分歧。

**影响面**：
- 正常查询（网关传整秒时刻）**不受影响**；
- 但「同一套用例跑两个实现 ⇒ 语义必须一致」（L16）这条**在亚秒边界上是不成立的**，
  将来 P5-1 换 Postgres 时若照抄 SQLite 的口径，就会与内存实现漂移。

**建议修法（**未擅自实施**，因 brief 明确要求「照抄、不要自己优化」**）**：二选一，**任选其一即可**：

- 方案 A（推荐，改内存实现对齐 SQLite）：`memory.go` 的 `Events` 里把边界先 `normalizeTime(since)` / `normalizeTime(until)`；
- 方案 B（改 SQLite 对齐内存实现）：`sqlite.go` 的 `Events` 里不要 `normalizeTime(since)`，直接 `since.Unix()`
  —— ⚠️ 但 `Unix()` 本身就会截断纳秒，**方案 B 改不动**，真正能对齐的只有方案 A。

⇒ **只有方案 A 能让两者一致**（除非把两个实现都改成用纳秒级比较，那与 L17「UTC 整秒」口径冲突，不建议）。
改动量：`internal/usage/memory.go` 的 `Events` 里加两行归一 + 补一条亚秒边界的用例。
**请协调方决定是否在 Task 2 之前补一个 fix 提交。**

> ✅ **已处理**：协调方复核确认本顾虑成立，**方案已订正**（提交 `256dbe5`，新增 L22 / T46.9b / P46-M7b，
> 裁决为「归一，方向 = 截到整秒（向下取整）」），**「方案 A」已在「修复轮 1」落地**（commit `8bbb3af`）。
> 详见本文件末尾的「修复轮 1」一节。

### 6.2 其它已知的、不构成阻塞的小观察

- `Summary` 的 `Failures` 在 SQLite 侧是 `Requests - Successes` 算出来的（不单独存列），
  内存侧是逐行累加的 —— 两者在**合法输入**下等价（`ok` 只可能是 0/1），
  但若将来允许 `ok` 取其它值，SQLite 侧会失真。**当前不受影响**。
- `Record` 里 `Images` 只校验「非负」，**不校验 `OK == false ⇒ Images == 0`**（L5 的口径目前靠调用方保证）。
  当前唯一的写入方是 Task 2 的网关埋点，**本 Task 不越界去加这条约束**（会偏离 brief 的逐字实现）。

## 七、顾虑与自证

1. **两个实现的亚秒边界语义分歧（§6.1）** —— 唯一实质性的顾虑，建议 Task 2 之前补一个 fix 提交。
2. **`internal/usage` 与仓库里任何包都没有耦合** —— 这是本 Task 刻意为之（brief §八「Consumes: 无」）。
   代价是：**`SubjectPrefixIP` 目前还没有任何生产方**（Task 2 的网关埋点才会用），
   `go vet` 不会报「未使用的常量」，但 Task 2 落地前这个常量确实是「死代码」—— **符合计划，不是缺陷**。
3. **工作区洁净度**：全程只有 `internal/usage/` 是新增（`git status --short` 只显示 `?? internal/usage/`），
   **未改动任何已有文件**；`docs/orchestration/logs/2026-12-03.md` 的改动是协调方在此期间提交的（`eb8c12e`），**不是我改的**。
4. **凭据卫生**：本包**不涉及任何凭据** —— 库里只有主体 id（`tok_xxx`）与 `ip:` 前缀地址，
   没有 secret、没有 `SecretHash`；错误文本只有中文短语 + `%w` 包装的驱动错误，**不回显主体以外的东西**；
   `Event` 里只有 `ErrorKind`（类别，不放错误原文）⇒ 天然满足「secret / 令牌 id 不进错误文本与日志」。
5. **测试全部离线**：本包测试**不发起任何网络请求**（只开 `:memory:` SQLite），不访问任何真实域名。
6. **依赖**：未新增任何依赖（`modernc.org/sqlite v1.38.2` 是 `go.mod` 里**既有**的直接依赖，
   与 `internal/token/sqlite` 共用同一个 `sqlite` 驱动名 —— 与 brief L14/§3.4 的说明一致）。
7. **提交方式**：全部**显式 pathspec**（`git add -- <5 个文件>` + `git commit -m ... -- <5 个文件>`），
   **未用** `git add -A` / `git add .`；提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`。
8. **卡片状态未改**：`docs/orchestration/tasks/P4-6.md` 的 `status` **保持原样**（`doing`），由协调方统一改写。

## 八、提交

| commit | 内容 |
|---|---|
| `f8239c4` | `feat(usage): usage 领域模型 + 存储契约 + 内存/SQLite 两个实现 + 共享用例套` —— 5 个文件，518 行新增 |
| （本报告） | `docs(orchestration/reports/P4-6-task1-report.md` —— 显式 pathspec 单独提交 |

`git show --stat f8239c4`：

```
 internal/usage/memory.go     |  76 +++++++++++++++++++
 internal/usage/schema.sql    |   9 +++
 internal/usage/sqlite.go     | 143 +++++++++++++++++++++++++++++++++++
 internal/usage/usage.go      | 114 ++++++++++++++++++++++++++++
 internal/usage/usage_test.go | 176 +++++++++++++++++++++++++++++
 5 files changed, 518 insertions(+)
```

---

# 修复轮 1 —— 查询边界归一（L22 / T46.9b / P46-M7b）

## 〇、状态

**DONE** —— 协调方已独立验收实施部分（`f8239c4` + 报告 `3440168`）；
本轮把**方案订正（提交 `256dbe5`，新增 L22 / T46.9b / P46-M7b）**落进仓库，并交出**八条变异**的新证据。

- 本轮 commit：`8bbb3af`（`fix(usage): 查询边界也归一到整秒,两个实现同一口径`）
- **只改了 2 个文件**：`internal/usage/memory.go`、`internal/usage/usage_test.go`
  （`usage.go` / `sqlite.go` / `schema.sql` **一字未动**；未碰 `internal/gateway/**`；无新文件、无新依赖）

## 一、背景：缺陷住在方案自己的参考实现里

原参考实现里：

- `internal/usage/memory.go` 的 `Events` 拿**原始** `since`/`until` 比较（`e.At.Before(since)`）；
- `internal/usage/sqlite.go` 的 `Events` 先 `normalizeTime(since)`（**截到整秒**）再比较。

⇒ 传入**带纳秒**的 `since` 时两个实现给出**不同结果**（内存 0 条 / SQLite 1 条）⇒ 违反 L16。

按本仓先例（先订正方案，再改代码），方案已由协调方订正并复验（`256dbe5`），
本轮把订正后的实现与用例落进仓库。**裁决：归一，方向 = 截到整秒（向下取整）** ——
`since = 10:00:00.5` ⇒ `10:00:00` ⇒ 这一秒的记录**算进来**。

## 二、改了什么（与订正后的方案**逐字一致**）

### 2.1 `internal/usage/memory.go` —— `Events` 里加边界归一

插在 `defer m.mu.Unlock()` 之后、`out := []Event{}` 之前（**零值边界仍表示「不限」，只对非零边界归一**）：

```go
	// ⚠️ **查询边界也要归一到整秒** —— 与写入同一口径(L17),
	// 也与 SQLite 实现对齐(它对边界先 normalizeTime)。
	// ⚠️ 不归一 ⇒ 传入带纳秒的 since 时,两个实现会给出**不同结果**(L22)。
	if !since.IsZero() {
		since = normalizeTime(since)
	}
	if !until.IsZero() {
		until = normalizeTime(until)
	}
```

### 2.2 `internal/usage/usage_test.go` —— 共享用例套加一个子测试

加在「时刻归一到 UTC 整秒」子测试**之后**、`runStoreSuite` 收尾 `}` **之前**：

```go
	t.Run("亚秒级边界与另一个实现对齐", func(t *testing.T) {
		s := newStore(t)
		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_a", Images: 1, OK: true}); err != nil {
			t.Fatalf("落记录: %v", err)
		}
		// ⚠️ **边界带纳秒** —— 归一到整秒后,baseTime 这一条**要算进来**。
		// ⚠️ 这条用例是「两个实现同一语义」的守门人(L16/L22):
		// 内存实现若拿原始 since 直接比,这里就会少一条 ⇒ 与 SQLite 不一致。
		got, err := s.Events(ctx, "tok_a", baseTime.Add(500*time.Millisecond), time.Time{})
		if err != nil {
			t.Fatalf("列记录: %v", err)
		}
		if len(got) != 1 {
			t.Fatalf("亚秒边界内的记录数 = %d,想要 1(边界要先归一到整秒)", len(got))
		}
	})
```

### 2.3 实际 diff（`git show 8bbb3af`）

```diff
--- a/internal/usage/memory.go
+++ b/internal/usage/memory.go
@@ -56,6 +56,15 @@ func (m *MemoryStore) Summary(ctx context.Context, subject string) (Summary, err
 func (m *MemoryStore) Events(ctx context.Context, subject string, since, until time.Time) ([]Event, error) {
 	m.mu.Lock()
 	defer m.mu.Unlock()
+	// ⚠️ **查询边界也要归一到整秒** —— 与写入同一口径(L17),
+	// 也与 SQLite 实现对齐(它对边界先 normalizeTime)。
+	// ⚠️ 不归一 ⇒ 传入带纳秒的 since 时,两个实现会给出**不同结果**(L22)。
+	if !since.IsZero() {
+		since = normalizeTime(since)
+	}
+	if !until.IsZero() {
+		until = normalizeTime(until)
+	}
 	out := []Event{}

--- a/internal/usage/usage_test.go
+++ b/internal/usage/usage_test.go
@@ -154,6 +154,23 @@ func runStoreSuite(t *testing.T, newStore func(t *testing.T) Store) {
 			t.Fatalf("读回的时刻时区 = %v,想要 UTC", got[0].At.Location())
 		}
 	})
+
+	t.Run("亚秒级边界与另一个实现对齐", func(t *testing.T) {
+		s := newStore(t)
+		if err := s.Record(ctx, Event{At: baseTime, Subject: "tok_a", Images: 1, OK: true}); err != nil {
+			t.Fatalf("落记录: %v", err)
+		}
+		// ⚠️ **边界带纳秒** —— 归一到整秒后,baseTime 这一条**要算进来**。
+		// ⚠️ 这条用例是「两个实现同一语义」的守门人(L16/L22):
+		// 内存实现若拿原始 since 直接比,这里就会少一条 ⇒ 与 SQLite 不一致。
+		got, err := s.Events(ctx, "tok_a", baseTime.Add(500*time.Millisecond), time.Time{})
+		if err != nil {
+			t.Fatalf("列记录: %v", err)
+		}
+		if len(got) != 1 {
+			t.Fatalf("亚秒边界内的记录数 = %d,想要 1(边界要先归一到整秒)", len(got))
+		}
+	})
 }
```

⇒ **与订正后的方案逐字一致**，共 **2 个文件、26 行新增**。

## 三、验收命令的真实输出

工作目录：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`。

**跑测试前已剥掉 `OPENAI_*` 环境变量**：

```bash
unset OPENAI_API_KEY OPENAI_API_BASE OPENAI_BASE_URL OPENAI_TOKEN OPENAI_ACCESS_TOKEN \
      OPENAI_ORG_ID OPENAI_ORGANIZATION OPENAI_API_ORG OPENAI_ACCOUNT_ID \
      OPENAI_EMAIL OPENAI_PASSWORD
go build ./... && go vet ./... && go test ./... -count=1
```

真实输出：

```
BUILD OK
VET OK
ok  	gptrgtry/cmd/regtest	0.757s
ok  	gptrgtry/internal/auth	0.329s
ok  	gptrgtry/internal/browserfp	0.733s
ok  	gptrgtry/internal/fingerprint	0.681s
ok  	gptrgtry/internal/gateway	0.419s
ok  	gptrgtry/internal/httpclient	0.864s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.646s
ok  	gptrgtry/internal/mailbox	1.914s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.661s
ok  	gptrgtry/internal/pool	4.752s
ok  	gptrgtry/internal/pool/authrefresh	0.263s
ok  	gptrgtry/internal/pool/errmap	0.618s
ok  	gptrgtry/internal/pool/imgquota	0.210s
ok  	gptrgtry/internal/pool/sqlite	2.817s
ok  	gptrgtry/internal/prooftoken	0.742s
ok  	gptrgtry/internal/proxy	0.269s
ok  	gptrgtry/internal/register	0.331s
ok  	gptrgtry/internal/sentinel	0.372s
ok  	gptrgtry/internal/so	0.525s
ok  	gptrgtry/internal/token	1.131s
ok  	gptrgtry/internal/totp	0.473s
ok  	gptrgtry/internal/turnstile	0.740s
ok  	gptrgtry/internal/usage	1.098s
ok  	gptrgtry/internal/util	0.670s
```

**`internal/usage` 逐用例输出**（9 个子测试 × 2 个实现 = **18/18 PASS**）：

```
--- PASS: TestMemoryStore (0.00s)
    --- PASS: TestMemoryStore/记一次成功请求 (0.00s)
    --- PASS: TestMemoryStore/记一次失败请求 (0.00s)
    --- PASS: TestMemoryStore/按张数记不是按请求数记 (0.00s)
    --- PASS: TestMemoryStore/主体之间不串 (0.00s)
    --- PASS: TestMemoryStore/没有任何记录时给零值 (0.00s)
    --- PASS: TestMemoryStore/空主体与负张数都不许落 (0.00s)
    --- PASS: TestMemoryStore/时间窗口是闭区间且只返回本主体 (0.00s)
    --- PASS: TestMemoryStore/时刻归一到_UTC_整秒 (0.00s)
    --- PASS: TestMemoryStore/亚秒级边界与另一个实现对齐 (0.00s)
--- PASS: TestSQLiteStore (0.01s)
    --- PASS: TestSQLiteStore/记一次成功请求 (0.01s)
    --- PASS: TestSQLiteStore/记一次失败请求 (0.00s)
    --- PASS: TestSQLiteStore/按张数记不是按请求数记 (0.00s)
    --- PASS: TestSQLiteStore/主体之间不串 (0.00s)
    --- PASS: TestSQLiteStore/没有任何记录时给零值 (0.00s)
    --- PASS: TestSQLiteStore/空主体与负张数都不许落 (0.00s)
    --- PASS: TestSQLiteStore/时间窗口是闭区间且只返回本主体 (0.00s)
    --- PASS: TestSQLiteStore/时刻归一到_UTC_整秒 (0.00s)
    --- PASS: TestSQLiteStore/亚秒级边界与另一个实现对齐 (0.00s)
PASS
ok  	gptrgtry/internal/usage	1.522s
```

**格式检查以索引版为准**（`core.autocrlf=true`）：

```bash
for f in memory.go usage_test.go; do git show :internal/usage/$f | gofmt -d; done
```

真实输出：**两个文件全部为空**（无任何 diff）。

## 四、变异自证（**八条全跑** —— P46-M1 ~ M46-M7 + 新增 P46-M7b）

**做法**：`memory.go` 变了 ⇒ 八条全部重跑。把工作副本 `tar` 复制到**系统临时目录下的独立副本**（`$MUTROOT/repo`），
在副本上改坏 ⇒ 跑 `go test ./internal/usage/ -count=1` ⇒ 打印证据 ⇒ 还原副本并 md5 比对 ⇒ 再跑一遍必须全绿。
**工作区全程没有放改坏的代码**（`git status` 只显示两个目标文件被修改）。

| 编号 | 变异名 | 锚点 | **锚点命中数** | `go test` rc | 编译失败 | panic | **红在哪个用例** | 还原 md5 |
|---|---|---|---|---|---|---|---|---|
| P46-M1 | 不记张数 | `sqlite.go`: `e.At.Unix(), e.Subject, e.Images, ok, e.ErrorKind` | **1** | 1（≠0） | 无 | 无 | `TestSQLiteStore/记一次成功请求`（**T46.1**）<br>`TestSQLiteStore/按张数记不是按请求数记`（T46.3）<br>`TestSQLiteStore/主体之间不串`（T46.4，被连带打红） | 一致 ✓ |
| P46-M2 | 失败数算错 | `sqlite.go`: `out.Failures = out.Requests - out.Successes` | **1** | 1 | 无 | 无 | `TestSQLiteStore/记一次成功请求`（**T46.1 先红**，与变异表注明一致） | 一致 ✓ |
| P46-M3 | 成功数算反 | `sqlite.go`: `COALESCE(SUM(ok), 0)` | **1** | 1 | 无 | 无 | `TestSQLiteStore/记一次成功请求`（T46.1）<br>`TestSQLiteStore/记一次失败请求`（T46.2） | 一致 ✓ |
| P46-M4 | 时间窗口用开区间 | `sqlite.go`: `WHERE subject = ? AND at >= ? AND at <= ?` | **1** | 1 | 无 | 无 | `TestSQLiteStore/时间窗口是闭区间且只返回本主体`（**T46.7**）<br>`TestSQLiteStore/亚秒级边界与另一个实现对齐`（T46.9b，被连带打红） | 一致 ✓ |
| P46-M5 | 不过滤主体 | `sqlite.go`: `WHERE subject = ? AND at >= ? AND at <= ?` | **1** | 1 | 无 | 无 | `TestSQLiteStore/时间窗口是闭区间且只返回本主体`（**T46.7**）<br>失败信息：`闭区间内的记录数 = 3,想要 2` | 一致 ✓ |
| P46-M6 | 不校验记录 | `sqlite.go`: `if err := validate(e); err != nil {` / `return err` / `}` 整块删 | **1** | 1 | 无 | 无 | `TestSQLiteStore/空主体与负张数都不许落`（**T46.6**）<br>失败信息：`空主体的错误 = <nil>,想要 ErrInvalidEvent` | 一致 ✓ |
| P46-M7 | 内存实现不归一时刻 | `memory.go`: `e = normalizeEvent(e)` 删掉 | **1** | 1 | 无 | 无 | `TestMemoryStore/时刻归一到_UTC_整秒`（**T46.8**）<br>失败信息：`读回的时刻 = 2026-12-03 10:00:00.5 +0000 UTC,想要 2026-12-03 10:00:00 +0000 UTC` | 一致 ✓ |
| **P46-M7b** | **内存实现不归一查询边界** | `memory.go`: `if !since.IsZero() {` / `since = normalizeTime(since)` / `}` / `if !until.IsZero() {` / `until = normalizeTime(until)` / `}` 整块删 | **1** | 1 | 无 | 无 | `TestMemoryStore/亚秒级边界与另一个实现对齐`（**T46.9b**）<br>失败信息：`亚秒边界内的记录数 = 0,想要 1(边界要先归一到整秒)` | 一致 ✓ |

**八条全部满足四条硬约束**：锚点命中数 = 1 ✔ / 不是编译失败 ✔ / 不是 panic ✔ / 红在变异表写的那条用例上 ✔。

**P46-M4 的连带红点说明**：变异表写的是 T46.7，实际**首要红点仍是 T46.7**
（`闭区间内的记录数 = 0,想要 2`）；**T46.9b 也被连带打红** —— 这是必然的：
开区间 `at > since` 会把 `since` 那一秒的记录（`baseTime`）排除掉，而 T46.9b 恰好要这一条。
⇒ 两者都是**期望的红**，不构成「红在别的用例上」。

**八条全部还原后全绿校验**（还原副本的 md5 与 pristine 逐一比对一致）：

```
4531c102c328db68b4d817c1f74f73ab  repo/internal/usage/memory.go
e87f9b210799d40b0f095b081d21c7e5  repo/internal/usage/sqlite.go
373b958607c600441ed72efabfe0ae66  repo/internal/usage/usage.go
d69d14ac70cfc41cb4964ec4ee5cd36d  repo/internal/usage/usage_test.go

ok  	gptrgtry/internal/usage	1.561s
rc=0
```

**临时辅助工具已删除**：变异副本目录与脚本（`$MUTROOT/`、`run_mut.sh`、`run_all.sh`）已 `rm -rf` 删除，
**未进提交**（`git show --stat 8bbb3af` 只有 2 个文件）。

## 五、修复轮 1 的顾虑

1. **本轮的唯一顾虑（来自 §一 的裁决本身，不是实现问题）**：
   **归一方向是「向下取整到整秒」** ⇒ `since = 10:00:00.5` 会把 `10:00:00` 那一秒的记录**算进来**
   （即窗口实际比调用方要的**宽了**最多 1 秒）。这是协调方拍板的裁决，**两个实现现在口径完全一致**
   （这才是 L16 要的），但**语义上**它不是「精确从 10:00:00.5 起」。
   ⇒ 若将来要做**精确到亚秒**的窗口查询，需要**另立口径**（且要同时改两个实现），**不能在某一侧单改**。
2. **`until` 边界的同款后果**：`until = 10:00:00.5` ⇒ 归一到 `10:00:00` ⇒ `10:00:00` 那一秒**算在里面**
   （闭区间 + 向下取整 ⇒ 上界最多多含 1 秒）。与 `since` 的方向一致，两个实现也一致。
3. **T46.7 的整秒边界未受影响**：既有用例仍全绿（§三 逐用例输出 18/18 PASS）⇒ 本轮**只修亚秒边界**，没动既有口径。
4. **`Record` 的写入前归一、`Summary` 的口径、SQLite 侧的边界归一** —— 协调方明确要求**不要动**，本轮**一字未动**。
5. **`usage.go` / `sqlite.go` / `schema.sql` 未动** —— 本轮 diff 只有 `memory.go` 与 `usage_test.go` 两个文件。
6. **未改卡片状态**：`docs/orchestration/tasks/P4-6.md` 的 `status` 保持原样，由协调方统一改写。
7. **凭据与离线约束**：本轮改动**不涉及任何凭据**、**不发起任何网络请求**（只开 `:memory:` SQLite），
   测试里只有占位主体（`tok_a`）。

## 六、修复轮 1 的提交

| commit | 内容 |
|---|---|
| `8bbb3af` | `fix(usage): 查询边界也归一到整秒,两个实现同一口径` —— **2 个文件，26 行新增**（`memory.go` +9 / `usage_test.go` +17） |
| （本节追加） | `docs/orchestration/reports/P4-6-task1-report.md` —— 显式 pathspec 单独提交 |

`git show --stat 8bbb3af`：

```
 internal/usage/memory.go     |  9 +++++++++
 internal/usage/usage_test.go | 17 +++++++++++++++++
 2 files changed, 26 insertions(+)
```
