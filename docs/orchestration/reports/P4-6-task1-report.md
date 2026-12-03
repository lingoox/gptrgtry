---
id: P4-6-task1-report
card: P4-6
task: Task 1
status: DONE_WITH_CONCERNS
commit: "f8239c4"
date: "2026-12-03"
---

# P4-6 Task 1 报告 —— `internal/usage` 包（领域模型 + 存储契约 + 两个实现 + 共享用例套）

## 一、状态

**DONE_WITH_CONCERNS** —— 实现与 brief **逐字一致**、验收全绿、七条变异全部真红；
但额外发现一处**两个实现在「亚秒边界」上的语义分歧**（见 §六），未擅自改动，提请协调方拍板。

- commit：`f8239c4`（`feat(usage): usage 领域模型 + 存储契约 + 内存/SQLite 两个实现 + 共享用例套`）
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
