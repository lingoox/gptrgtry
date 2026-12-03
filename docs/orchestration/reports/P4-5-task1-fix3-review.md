# P4-5 Task 1 · 修复轮 2 + 修复轮 3 · 范围化复评报告

> **复评者**：Claude Code（修复轮 2 / 3 · 范围化复评者）
> **日期**：2026-12-03
> **工作树**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
> **被审对象**：`f0ae6c5`（修复轮 1 的实现）之后的**两轮只补测试**的改动：
> `6200db3`（T45.29 / T45.30）+ `2468658`（T45.31），
> 以及实施报告追加 `7b4baf9` / `ced9ac2`
> **复评输入**：review package（`.superpowers/sdd/2026-12-03-p4-5-access-token/review-package-fix3.md`）、
> 修复轮 1 复评报告（`docs/orchestration/reports/P4-5-task1-fix1-review.md`）、
> 实施报告（`docs/orchestration/reports/P4-5-task1-report.md`）、
> 订正后方案（`docs/superpowers/plans/2026-12-03-p4-5-access-token.md`）
> **复评方式**：只读。**未改任何实现/测试/卡片、未提交**；探针与反向变异副本在**仓库外**（`D:/tmp/p45-f3r/`），**跑完已删**。

---

## 一、结论

### 1.1 规格符合性：✅

- 两轮改动**只碰了一个文件**（实测 `git show --stat`）：
  `6200db3` = `internal/token/token_test.go | 81 ++++`，
  `2468658` = `internal/token/token_test.go | 30 ++++` ⇒ 合计 **111 insertions**，
  与 review package 的 diff-stat **一致**。
- `git diff --stat f0ae6c5 2468658 -- internal/token/token.go internal/token/memory.go internal/token/sqlite.go internal/token/schema.sql`
  ⇒ **输出为空** ⇒ **实现文件一字未动**（「只补测试，不改实现」的硬约束**守住了**）。
- 改动包里的测试代码与方案 §5.3 的参考实现**逐字一致**（实测见 §五·5.1，**428 行 byte-for-byte 相同**）。
- 方案 §六 的三条新变异 **M19 / M20 / M21** 的锚点，在**当前这份实现**上**命中次数都是 1**（实测见 §五·5.2）。

### 1.2 质量：✅

- `go build ./...` ✅ ／ `go vet ./...` ✅ ／ `go test ./... -count=1` **23 个包全绿**（剥掉 `OPENAI_*`）。
- 索引版 `gofmt -d` 对 4 个文件**全部无输出**（含新加的**文档注释**）。
- 测试**全离线**：`internal/token` 整个包**零** `net/http` / `httptest` / 真实域名引用。
- 新增代码**无凭据**：只有占位 id（`tok_4444444444444444` 等）与运行时算出的 `HashSecret("…")`。
- 标点合规：新增区域**零**全角逗号/分号/冒号/括号；句号全角 `。`（11 处）。

### 1.3 问题计数

| 级别 | 条数 | 说明 |
|---|---|---|
| **Critical** | **0** | — |
| **Important** | **0** | 上一轮的两条 Important（I-1 / I-2）**都已闭合** |
| **Minor** | **3** | 全部是**断言强度 / 覆盖面**的小瑕疵，**没有行为缺陷**（详见 §四） |

### 1.4 是否通过复评

**✅ 通过**

- 上一轮的 **2 条 Important 全部闭合**，且**不是靠放宽断言糊过去的** ——
  三条新变异 **M19 / M20 / M21 我独立跑过**：锚点命中 = 1、**红在断言失败**（无编译失败、无 panic）、
  md5 还原一致、还原后全绿。
- 实现层面**无行为缺陷**；两轮**没有引入**新的 Important / Critical。
- 遗留的 3 条 Minor 全部是「**测试还能再强一点**」的方向，**不阻塞** P5-1 派发。

---

## 二、I-1 逐条：闭合了吗？

### I-1 ✅ **已闭合**（T45.29 真能钉住「唯一性冲突的判定精确到扩展码」）

- **上一轮的原始描述**：`isUniqueViolation` 若只比**主码** `SQLITE_CONSTRAINT`(19)，**整套用例照样全绿**
  （`NOT NULL`=1299 / `CHECK`=275 / `UNIQUE`=2067 / `PRIMARYKEY`=1555，**低 8 位全是 19**）
  ⇒ `NOT NULL` 冲突会被误报成「令牌已存在」（`ErrDuplicate`）。
- **本轮的修法**：新增顶层用例 `TestSQLiteUniqueViolationIsPrecise`（`token_test.go:343-396`），
  三种冲突各钉一次：① `NOT NULL` ⇒ **必须不算**唯一性冲突；② `PRIMARYKEY` ⇒ **必须算**；③ `UNIQUE` ⇒ **必须算**。

**依据一：变异真红（我自己跑的，不是采信报告）**

```
### P45-M19 唯一性冲突只比主码(sqlite.go)
  锚点命中次数 = 1 (要求 =1)
  变异后 rc=1
    token_test.go:363: NOT NULL 冲突被误判成唯一性冲突: constraint failed: NOT NULL constraint failed: access_token.name (1299)
--- FAIL: TestSQLiteUniqueViolationIsPrecise (0.00s)
  还原后 md5 一致 = True
  还原后 rc=0
```

⇒ 红在**断言失败**（不是编译失败 / panic）⇒ 假红排除；命中次数 = 1 ⇒ 变异只改了这一处。

**依据二：`NOT NULL` 冲突**真的**被驱动报成 1299**（探针实测，仓库外副本）

```
PROBE[NOT NULL]     code=1299 low8=19 isUnique=false msg="constraint failed: NOT NULL constraint failed: access_token.name (1299)"
PROBE[PRIMARYKEY]   code=1555 low8=19 isUnique=true  msg="constraint failed: UNIQUE constraint failed: access_token.id (1555)"
PROBE[UNIQUE]       code=2067 low8=19 isUnique=true  msg="constraint failed: UNIQUE constraint failed: access_token.secret_hash (2067)"
```

⇒ 驱动**确实**返回扩展码 1299 / 1555 / 2067，`low8` 都是 19（与上一轮复评的分布表**完全吻合**），
`isUniqueViolation` 对三者分别给出 false / true / true ⇒ **T45.29 的三条断言都是真的断言，不是恒真**。

**依据三：不是恒真断言**

- ① 若 `NOT NULL` 没触发，`err == nil` ⇒ `t.Fatalf("没触发 NOT NULL 约束冲突")` ⇒ 红。
- ② ③ 若没触发主键 / 唯一冲突，同样先红在 `err == nil` 分支。
- 变异 M19 直接把这三条打成红 ⇒ **断言有区分力**。

**依据四：错误文本不带凭据**（探针实测）

```
PROBE[NOT NULL]   文本含哈希值=false 含id值=false
PROBE[PRIMARYKEY] 文本含id值=false 含哈希=false
PROBE[UNIQUE]     文本含哈希=false
```

⇒ 驱动原文**只有列名**（`access_token.name` / `.id` / `.secret_hash`），**没有 id 的值、没有哈希**；
新用例的失败文案 `「NOT NULL 冲突被误判成唯一性冲突: %v」` 也**只印错误**，不印任何凭据 ✓。

**依据五：方案符合性**

- 方案 §5.1 的 T45.29 行、§5.3 的参考实现、§六 的 P45-M19 三者**互相一致**；
  §5.3 的整份 `token_test.go` 与磁盘文件**逐字相同**（§五·5.1）。

> ⚠️ I-1 闭合，但**留了一个尾巴**（不影响闭合判定）：T45.29 钉的是**辅助函数** `isUniqueViolation`，
> **不是** `SQLiteStore.Create` 这个**调用点**。见 §四·N-1（Minor）。

---

## 三、I-2 逐条：闭合了吗？

### I-2 ✅ **已闭合**（T45.30 / T45.31 真能钉住「存储层写入前归一」）

- **上一轮的原始描述**：「两个存储实现都在写入前归一时间」这半截**没被钉住** —— 服务层先归一了，
  存储层那半截**永远观测不到**。
- **本轮的修法**：T45.30（写入路径）/ T45.31（吊销路径），两条都塞进**共享的 `runStoreSuite`**，
  **绕开 Service、直连 `Store`**。

**依据一：确实绕开了 Service**（读代码确认，不是猜）

- T45.30：`store.Create(ctx, raw)` → `store.GetByHash(ctx, raw.SecretHash)` —— `store` 是
  `runStoreSuite` 里**单独留着的存储句柄**（`token_test.go:112`），**不经过 `Service`** ✓。
- T45.31：`store.Revoke(ctx, revokeRaw.ID, revokeAt)` —— **直接调 `Store.Revoke`**，**不经过 `Service.Revoke`** ✓。
  （`Service.Revoke` 的入参时刻来自 `s.now()`，与服务层归一纠缠在一起；直连 Store 才观测得到存储层那半截。）

**依据二：两个存储实现跑的是同一份用例**（实测输出）

```
--- FAIL: TestStoreSuite (0.01s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
    --- PASS: TestStoreSuite/SQLite 实现 (0.00s)
```

⇒ 两条新用例都在 `runStoreSuite` 里，**没有任何按实现分支的断言** ⇒ **同一份用例、两个实现都跑** ✓。

**依据三：变异真红（我自己跑的）**

```
### P45-M20 内存实现写入前不归一(memory.go)
  锚点命中次数 = 1 (要求 =1)
  变异后 rc=1
    token_test.go:88: 存储层没把纳秒截掉 = 2023-11-15 06:13:20.123456789 +0800 东八区
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
  还原后 md5 一致 = True
  还原后 rc=0

### P45-M21 内存实现吊销时刻不归一(memory.go)
  锚点命中次数 = 1 (要求 =1)
  变异后 rc=1
    token_test.go:88: 存储层没把吊销时刻的纳秒截掉 = 2023-11-15 06:13:22.987654321 +0800 东八区
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
  还原后 md5 一致 = True
  还原后 rc=0
```

⇒ **红在断言失败**（无编译失败 / panic）⇒ 假红排除；
红点分别是 T45.30 的「存储层没把纳秒截掉」与 T45.31 的「存储层没把吊销时刻的纳秒截掉」 ⇒ **正是要钉的那两条** ✓。

**依据四：当前实现下两实现的读回值确实一致**（探针实测）

```
PROBE[T45.30][内存]   CreatedAt=2023-11-14 22:13:20 +0000 UTC ns=0 loc=UTC equalWant=true
PROBE[T45.31][内存]   RevokedAt=2023-11-14 22:13:22 +0000 UTC ns=0 loc=UTC equalWant=true
PROBE[T45.30][SQLite] CreatedAt=2023-11-14 22:13:20 +0000 UTC ns=0 loc=UTC equalWant=true
PROBE[T45.31][SQLite] RevokedAt=2023-11-14 22:13:22 +0000 UTC ns=0 loc=UTC equalWant=true
PROBE[列原始值][SQLite] created_at=int64:1700000001 revoked_at=int64:1700000002
```

⇒ ns = 0、loc = UTC、等于期望值，**两个实现完全一致** ✓。

**依据五：没有踩 id / 没有互相干扰**

- `runStoreSuite` 内新用的 id：`tok_4444444444444444`（T45.30）、`tok_6666666666666666`（T45.31），
  与既有用例的 `tok_1111111111111111` / `tok_2222222222222222` / 随机 id **都不冲突**；
  两个用例的 `SecretHash` 也各不相同（`HashSecret("直接写存储")` / `HashSecret("直接吊销")`）。
- T45.29 是**顶层测试**、自开一个 `:memory:` 库，它用的 `tok_3333333333333333` / `tok_4444444444444444` /
  `tok_5555555555555555` 与 `runStoreSuite` **不在同一个库** ⇒ 无冲突。
- 两条新用例在 `runStoreSuite` 的**末尾**，其后**没有任何 `svc.List` 的条数断言** ⇒ 不会踩到 T45.5 那类计数断言 ✓。

> ⚠️ I-2 闭合，但**只闭合了「可观测的那一半」**：SQLite 侧那两行归一调用**行为上冗余** ⇒ **钉不住**。
> 这一点**不是缺陷**，但**测试侧的后果之前没被写下来** ⇒ 见 §四·N-2（Minor）。

---

## 四、新问题逐条（3 条 Minor，**无 Important / Critical**）

### N-1　【Minor】T45.29 钉的是**辅助函数**，不是 `SQLiteStore.Create` 这个**调用点**

- **文件:行号**：`internal/token/sqlite.go:94`（`if isUniqueViolation(err) {`）、`internal/token/token_test.go:348-396`
- **事实（反向变异，实测）**：把 `sqlite.go:94` 的 `if isUniqueViolation(err) {` 换成 `if err != nil {`
  （=「任何写入错误都当成重复」）⇒ **整套 `internal/token` 用例全绿**（锚点命中 1、还原后 md5 一致、还原后全绿）。
- **为什么**：T45.29 直接测 `isUniqueViolation(err)` 这个**函数**，T45.24 / T45.25 测的是
  「`Create` 把 UNIQUE / PRIMARYKEY 冲突映射成 `ErrDuplicate`」——
  **中间那一环「`Create` 必须用 `isUniqueViolation` 这个精确判定」没人钉**。
  ⇒ 将来若有人把 `Create` 改成「拿主码 19 判」或「任何错误都算重复」，**T45.29 照样绿**。
- **当前可达性**：**低**。`schema.sql` 的 `name` / `secret_hash` / `created_at` 都是 `NOT NULL`，
  Go 侧传的是 `string` / `int64` ⇒ **`NOT NULL` 冲突当前不可达**（上一轮复评 B-1 已指出）；
  但「`Create` 把**任意** DB 错误（库被关、busy 超时）报成『令牌已存在』」是**当前可达**的
  —— 那种情况下调用方会以为撞号而重试/换号，**实际是数据或环境问题**。
- **建议（很便宜，不用改 schema）**：在 T45.29 里补一条
  「把 `s.db` 关掉后再 `s.Create(...)` ⇒ 错误**不得**是 `ErrDuplicate`」——
  这一条就能钉住「`Create` 只在唯一性冲突时才报 `ErrDuplicate`」这个**调用点契约**。

### N-2　【Minor / 观察】T45.30 / T45.31 对 **SQLite 实现**是**恒真断言**（与 M494 同源，但**测试侧**的后果之前没记）

- **文件:行号**：`internal/token/token_test.go:286-340`（T45.30 / T45.31）；实现侧 `internal/token/sqlite.go:87` / `:147`
- **事实（反向变异，实测）**：
  - 删掉 `sqlite.go:87` 的 `t = normalizeToken(t)`（探针 **N-D**）⇒ **全绿**；
  - 删掉 `sqlite.go:147` 的 `at = normalizeTime(at)`（探针 **N-D2**）⇒ **全绿**。
- **原因**：SQLite 写进去的是**整数秒**（`t.CreatedAt.Unix()` / `at.Unix()`），读出来是
  `time.Unix(x, 0).UTC()` ⇒ **ns 必为 0、loc 必为 UTC**，与存储层有没有归一**无关**
  （探针实测列里的原始值 = `int64:1700000001` / `int64:1700000002`）。
  ⇒ **T45.30 / T45.31 的三条断言对 SQLite 实现没有任何区分力**（它们只对内存实现有区分力）。
- **性质**：**不是缺陷** —— 协调方已裁定「SQLite 侧是冗余不是缺陷」，并记进
  `deferred-minors.md` **M494**（`Create` / `Revoke` 两处都列了）。
  本条**只补一件事**：把**测试侧**的后果也写下来 ——
  「这两条用例**保护的是内存实现**；SQLite 侧的保护力 = 0」。
- **风险窗口（何时会变成真问题）**：如果将来把 `created_at` / `revoked_at` 改成存
  RFC3339 字符串或毫秒整数（为了保留亚秒精度），SQLite 侧那两行归一就**从冗余变成承重**，
  而**那时没有任何用例会红** ⇒ 两个实现会悄悄对不齐。
- **建议**：并进 **M494**，在 P5-1 拍板时**连列格式一起拍** ——
  ① 删掉 SQLite 侧那两行冗余调用并注明「整数秒列已经兜住」；或
  ② 保留（防御性）**并把「列格式 = 整数秒」写进 `Store` 契约注释**（M495 正好要补这条注释）。

### N-3　【Minor / 观察】T45.29 的第 ① 条断言**只判「有错且不是唯一性冲突」**，不判「错误码确实是 1299」

- **文件:行号**：`internal/token/token_test.go:355-364`
- **事实（我构造的「空转」变异，实测）**：把 ① 的 INSERT 列名写错（`name` ⇒ `nameX`）
  ⇒ 该 INSERT 因 `no such column` 失败 ⇒ `err != nil` 且 `isUniqueViolation(err) == false`
  ⇒ **① 的两条断言照样通过** ⇒ **整套 `TestSQLiteUniqueViolationIsPrecise` 仍然全绿**（实测 `rc=0`）。
- **为什么**：① 只断言「出了错」+「不是唯一性冲突」，**没断言「出的是 `NOT NULL` 冲突」**
  ⇒ 它**分不清**「NOT NULL 冲突」与「任何别的错误」。
  （注：整体用例**不是**空转的 —— ② ③ 用的列名是对的，列名写错会在 ② 处红；
  但 ① 本身**没有把 `NOT NULL` 这个语义钉住**。）
- **对 I-1 判定的影响**：**没有**。M19 变异确实把 ① 打成红 ⇒ **I-1 的目的达到了**；
  这只是「① 可以再强一点」。
- **建议**：① 里补一条「错误码必须**恰好**是 1299」的断言（测试里能直接取驱动码），
  这样 ① 就同时钉住了「**是 `NOT NULL` 冲突**」+「**不是唯一性冲突**」两件事。

> **无其它新问题**：断言强度、id 冲突、错误文本凭据、文档注释 gofmt、离线测试、标点 —— 逐项核查均通过
> （证据见 §五·5.4）。

---

## 五、对实施者两条新观察的裁定（协调方的裁定**对不对**）

实施者在修复轮 3 多跑了两条探针（实施报告 §四）：**N-D2**（SQLite 侧 `Revoke` 的归一也钉不住）、
**N-I**（服务层 `Service.Revoke` 的归一对当前两个实现观测不到）。
协调方的裁定：**SQLite 侧是冗余不是缺陷**（整数秒列兜住了）；**服务层那处是第三方 `Store` 实现的护栏**。

### 5.1 裁定：✅ **对**，且**没有漏掉真缺陷**（我独立复跑了这两条探针 + 补跑了同族的 N-D）

```
### N-D  SQLite 写入前不归一(额外)      锚点命中次数 = 1 → rc=0 GREEN
### N-D2 SQLite 吊销时刻不归一(额外)    锚点命中次数 = 1 → rc=0 GREEN
### N-I  服务层吊销不归一(额外)          锚点命中次数 = 1 → rc=0 GREEN
（每条都做了：pristine 副本 cp 回 + md5 比对 = 一致 + 还原后 rc=0 全绿）
```

**「SQLite 侧是冗余不是缺陷」—— 我独立核对，裁定成立**：

- 归一调用在 SQLite 路径上**完全不改变可观测行为**：
  `t.CreatedAt.Unix()` 与 `at.Unix()` **与时区无关**、**天然截到秒**
  （`time.Unix(1700000000, 123456789).Unix() == 1700000000 == normalizeTime(...).Unix()`）；
  `nullableTime` 的零值分支也不受影响（`normalizeTime` 对零值原样返回）。
  探针实测列里的原始值 = `int64:1700000001` / `int64:1700000002` ⇒ **整数秒列确实兜住了**。
- ⇒ **删掉那两行不会改变任何可观测行为** ⇒ **客观上钉不住**（不是测试写得不好）⇒ **不是缺陷，是冗余**。
- ⇒ 已经在 `deferred-minors.md` **M494**（标题同时列了 `Create` / `Revoke` 两处）里留档，**P5-1 拍板** ⇒ 账目完整。

**「服务层那处是第三方 `Store` 实现的护栏」—— 裁定成立，但我要把话说全**：

- 现状**不是缺陷**：当前两个存储实现**都会自己再归一一次** ⇒ 服务层那次归一删了也观测不到（N-I 全绿）。
- 它**确实是护栏**：`Store` 是**导出接口**，P5-1 的 Postgres 实现会**照抄契约**；
  若第三方实现不归一，服务层这次归一就是**唯一的归一点** ⇒ 删掉它就等于「把口径寄托在实现自觉上」。
- ⚠️ **但要如实指出**：这个护栏**目前一行用例都没有**（N-I 全绿）⇒ **它是可以被无声删掉的**。
  本轮两个新用例**没有覆盖它**（也不该覆盖 —— 它与 T45.30 / T45.31 的目标不同）。
- ⇒ 已由 `deferred-minors.md` **M495** 第三条留档（「P5-1 的 Postgres 实现必须自己在写入前归一，
  不能依赖服务层 ⇒ 这一句要写进 `Store.Revoke` 的契约注释」）。
- **本轮要不要补？** 我的判断：**不必在本轮补**（补它需要造一个「捕获 `at` 的假 Store」，
  属于**第三方实现准备好之后**才有意义的护栏测试，且 M495 已经在 P5-1 的待办里）。
  但我把它记成本报告的 §四·N-3 之外的**一条观察**（不占 Minor 名额，因为**不是缺陷、且已有账**）。

**有没有被漏掉的真缺陷？—— 我逐条排查，结论是「没有」**：

| 排查项 | 结论 |
|---|---|
| SQLite 侧删掉归一调用会不会改变行为？ | **不会**（`Unix()` 与时区无关、天然整秒）⇒ 不是缺陷 |
| 服务层删掉归一调用会不会影响当前两个实现？ | **不会** ⇒ 不是缺陷 |
| 服务层删掉归一调用会不会影响**第三方**实现？ | **会** ⇒ 已由 **M495** 留档，P5-1 拍板 |
| `normalizeTime` 的零值分支在新用例下会不会被误触发？ | 不会 —— T45.30 / T45.31 传的都是**非零**时刻；零值那条由 T45.27 单独钉 |
| T45.30 / T45.31 会不会因为新增令牌而踩到别的用例？ | 不会 —— 两条都在 `runStoreSuite` **末尾**，其后无 `svc.List` 计数断言 |
| 新用例会不会踩 id / 哈希？ | 不会 —— 见 §三·依据五 |

---

## 六、我实际跑过的命令与真实输出

> 全部在 `D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates` 跑（**只读**）；
> 探针与反向变异副本在**仓库外** `D:/tmp/p45-f3r/`（仓库副本 + `mutate*.py` + 探针文件），**跑完即删**。
> **本次复评只写了本报告一个文件**，未提交、未 `git add`、未用 `git checkout --`（还原一律用 pristine 副本 `cp` + md5 比对）。

### 6.1 全量 build / vet / test（完工标准）

```text
$ go build ./...            → BUILD_OK
$ go vet ./...              → VET_OK
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN go test ./... -count=1
ok  gptrgtry/cmd/regtest            0.769s
ok  gptrgtry/internal/auth          0.403s
ok  gptrgtry/internal/browserfp     0.713s
ok  gptrgtry/internal/fingerprint   0.685s
ok  gptrgtry/internal/gateway       0.406s
ok  gptrgtry/internal/httpclient    0.865s
ok  gptrgtry/internal/imgapi        0.612s
ok  gptrgtry/internal/mailbox       1.981s
ok  gptrgtry/internal/pkce          0.682s
ok  gptrgtry/internal/pool          5.035s
ok  gptrgtry/internal/pool/authrefresh 0.275s
ok  gptrgtry/internal/pool/errmap   0.630s
ok  gptrgtry/internal/pool/imgquota 0.240s
ok  gptrgtry/internal/pool/sqlite   2.949s
ok  gptrgtry/internal/prooftoken    0.843s
ok  gptrgtry/internal/proxy         0.257s
ok  gptrgtry/internal/register      0.329s
ok  gptrgtry/internal/sentinel      0.368s
ok  gptrgtry/internal/so            0.576s
ok  gptrgtry/internal/token         1.207s     ← 本轮改动的包
ok  gptrgtry/internal/totp          0.571s
ok  gptrgtry/internal/turnstile     0.807s
ok  gptrgtry/internal/util          0.705s
⇒ 23 个包全绿（+2 个 [no test files]）
```

### 6.2 越权核查 + gofmt（索引版）

```text
$ git show --stat --oneline 6200db3 → internal/token/token_test.go | 81 ++++++ (1 file changed)
$ git show --stat --oneline 2468658 → internal/token/token_test.go | 30 +++++ (1 file changed)
$ git diff --stat f0ae6c5 2468658 -- internal/token/{token,memory,sqlite}.go internal/token/schema.sql
  (输出为空 ⇒ 实现文件一字未动)

$ for f in token.go memory.go sqlite.go token_test.go; do git show :internal/token/$f | gofmt -d; done
  token.go / memory.go / sqlite.go / token_test.go → 4 个全部无输出（含新加的文档注释）
```

### 6.3 方案 §5.3 参考实现 vs 磁盘文件（逐字比对）

```text
$ sed -n '1006,1433p' docs/superpowers/plans/2026-12-03-p4-5-access-token.md > plan_full.txt   # 428 行
$ git show :internal/token/token_test.go > impl_full.txt                                          # 428 行
$ diff plan_full.txt impl_full.txt → FULL_TOKEN_TEST_IDENTICAL（无输出）
⇒ 方案 §5.3 与磁盘上的 token_test.go **byte-for-byte 相同**
```

### 6.4 方案 §六 的变异锚点，在**当前实现**上的命中次数（全部 = 1）

```text
M19  sqlite.go  `code := se.Code()`                                          命中=1
M19  sqlite.go  `if code&0xff != sqliteConstraint {`                         命中=1
M19  sqlite.go  `return code == sqliteConstraintPrimaryKey || ...Unique`   命中=1
M20  memory.go  注释 + `\tt = normalizeToken(t)`                             命中=1（注释单独出现 2 次 ⇒ 锚点必须带代码行）
M21  memory.go  注释 + `\tat = normalizeTime(at)`                            命中=1
N-D  sqlite.go  注释 + `\tt = normalizeToken(t)`                             命中=1
N-D2 sqlite.go  注释 + `\tat = normalizeTime(at)`                            命中=1
N-I  token.go   `return s.store.Revoke(ctx, id, normalizeTime(s.now()))`     命中=1
N-CALL sqlite.go `if isUniqueViolation(err) {`                               命中=1
```

### 6.5 反向变异（仓库外副本；每条都打印锚点命中次数 → 打补丁 → 跑测试 → pristine cp 回 + md5 比对 → 还原后再跑一遍）

```text
BASELINE rc=0 → GREEN

P45-M19 唯一性冲突只比主码(sqlite.go)      锚点=1  rc=1  ASSERT_FAIL  token_test.go:363: NOT NULL 冲突被误判成唯一性冲突: ... (1299)
P45-M20 内存实现写入前不归一(memory.go)    锚点=1  rc=1  ASSERT_FAIL  token_test.go:88: 存储层没把纳秒截掉 = 2023-11-15 06:13:20.123456789 +0800 东八区
P45-M21 内存实现吊销时刻不归一(memory.go)  锚点=1  rc=1  ASSERT_FAIL  token_test.go:88: 存储层没把吊销时刻的纳秒截掉 = 2023-11-15 06:13:22.987654321 +0800 东八区
（以上三条：--- FAIL: TestSQLiteUniqueViolationIsPrecise / --- FAIL: TestStoreSuite/内存实现 ⇒ 无编译失败、无 panic）
  还原后 md5 一致 = True；还原后 rc=0（每条都是）

—— 同族的三条「钉不住」确认（与实施者/协调方的判断一致）——
N-D    SQLite 写入前不归一      锚点=1  rc=0  GREEN
N-D2   SQLite 吊销时刻不归一    锚点=1  rc=0  GREEN
N-I    服务层吊销不归一          锚点=1  rc=0  GREEN
—— 我另外加的两条 ——
N-CALL Create 用「任何错误都算重复」代替 isUniqueViolation(sqlite.go)  锚点=1  rc=0  GREEN  ⇒ §四·N-1
（把 T45.29 的 ① 列名写错 name→nameX ⇒ rc=0 GREEN ⇒ §四·N-3）

—— 上一轮的十条老变异，顺手复跑，确认「加新用例没有弄丢老红点」——
P45-M1  落库存明文(token.go)          锚点=1  ASSERT_FAIL  token_test.go:88: 创建令牌: 令牌 secret 哈希格式不对
P45-M2  id 不带前缀(token.go)          锚点=1  ASSERT_FAIL  token_test.go:26: id 没有前缀 "tok_": "1c0ab3185cd1cc59"
P45-M3  解析时不查吊销状态(token.go)    锚点=1  ASSERT_FAIL  token_test.go:88: 吊销后的错误 = <nil>,想要 ErrRevoked
P45-M10 重复吊销会改时刻(sqlite.go)    锚点=1  ASSERT_FAIL  token_test.go:91: 重复吊销改了吊销时刻: ...22:13:20 ⇒ ...22:14:20
P45-M11 id 固定不变(token.go NewID)    锚点=1  ASSERT_FAIL  token_test.go:410: 创建令牌: 令牌已存在
P45-M12 name 里藏明文(token.go)        锚点=1  ASSERT_FAIL  token_test.go:88: 存储里有字段含明文 secret
P45-M15 存储层不校验哈希格式(memory.go) 锚点=1  ASSERT_FAIL  token_test.go:88: 落明文的错误 = <nil>,想要 ErrInvalidSecretHash
P45-M16 时间不归一(token.go)          锚点=1  ASSERT_FAIL  token_test.go:88: 创建时刻带纳秒 = 2023-11-15 06:13:20.123456789 +0800 东八区
P45-M17 零值时刻吊销静默失效(memory.go) 锚点=1  ASSERT_FAIL  token_test.go:88: 零值时刻吊销的错误 = <nil>,想要 ErrInvalidTime
P45-M18 唯一性冲突不映射成 ErrDuplicate(sqlite.go) 锚点=1 ASSERT_FAIL  token_test.go:91: 撞 id 的错误 = 落令牌: ... (1555),想要 ErrDuplicate
⇒ **方案 §六 的十三条（M1/M2/M3/M10/M11/M12/M15/M16/M17/M18/M19/M20/M21）我独立复跑 13/13 全部真红**
  （锚点命中 = 1、红在断言失败、无编译失败 / 无 panic、md5 还原一致、还原后全绿）
```

### 6.6 探针（仓库外副本里的临时测试文件，跑完已删）

```text
PROBE[NOT NULL]     code=1299 low8=19 isUnique=false msg="constraint failed: NOT NULL constraint failed: access_token.name (1299)"
PROBE[PRIMARYKEY]   code=1555 low8=19 isUnique=true  msg="constraint failed: UNIQUE constraint failed: access_token.id (1555)"
PROBE[UNIQUE]       code=2067 low8=19 isUnique=true  msg="constraint failed: UNIQUE constraint failed: access_token.secret_hash (2067)"
PROBE[NOT NULL]   文本含哈希值=false 含id值=false
PROBE[PRIMARYKEY] 文本含id值=false 含哈希=false
PROBE[UNIQUE]     文本含哈希=false
PROBE[T45.30][内存]   CreatedAt=2023-11-14 22:13:20 +0000 UTC ns=0 loc=UTC equalWant=true
PROBE[T45.31][内存]   RevokedAt=2023-11-14 22:13:22 +0000 UTC ns=0 loc=UTC equalWant=true
PROBE[T45.30][SQLite] CreatedAt=2023-11-14 22:13:20 +0000 UTC ns=0 loc=UTC equalWant=true
PROBE[T45.31][SQLite] RevokedAt=2023-11-14 22:13:22 +0000 UTC ns=0 loc=UTC equalWant=true
PROBE[列原始值][SQLite] created_at=int64:1700000001 revoked_at=int64:1700000002
```

### 6.7 全局约束复核

```text
离线     : grep "net/http|httptest|http\.|chatgpt|openai|url\." internal/token/*.go → 无输出
           grep "http|://" internal/token/token_test.go → 无输出
凭据     : 新增区域无真实邮箱 / 密码 / token / TOTP 密钥 / 代理口令；只有占位 id 与运行时 HashSecret("…")
错误文本 : 三种冲突的驱动原文只含**列名**，不含 id 的值 / 哈希（探针实测 false/false/false）
标点     : 新增区域（286-396 行）全角逗号/分号/冒号/括号 = 0；句号「。」= 11（合规）；顿号「、」= 3（与既有代码一致）
注释     : 新增注释全中文，且都说明了「为什么」（为什么必须直连 Store）
gofmt    : 索引版 4 个文件 `gofmt -d` 全部无输出（文档注释未被重排）
工作树   : git status --short → 空（本复评只写了本报告这一个文件）
清理     : D:/tmp/p45-f3r/（仓库副本 + mutate*.py + 探针文件）→ 整目录已删除
```

---

## 七、需要人工拍板的问题

**无（本轮无新增）。**

- 上一轮复评留的 2 条拍板项**原样挂着**，都已在 `deferred-minors.md` 留档、待 P5-1 拍板，本轮**没有触碰**：
  ① **M488**：`isSecretHash` 要不要导出（`token.IsSecretHash`）—— 取决于 P5-1 的 Postgres 实现放哪个包；
  ② **M492**：`ErrDuplicate` 的错误身份（`==` 与错误文本）要不要两实现统一。
- 本轮的 3 条 Minor（§四 N-1 / N-2 / N-3）**都是「建议补强」的方向，不是分歧**，
  其中 N-2 建议并进 **M494**、N-1 与 N-3 可在 P5-1 一并处理；**都不阻塞 P5-1 派发**。

---

## 八、附：给协调方看的一页

1. **上一轮的 2 条 Important（I-1 / I-2）全部闭合**：
   - **I-1**：T45.29（`TestSQLiteUniqueViolationIsPrecise`）把 `NOT NULL`=1299 / `PRIMARYKEY`=1555 /
     `UNIQUE`=2067 各钉一次；**M19 变异真红**（红在 `token_test.go:363`「NOT NULL 冲突被误判成唯一性冲突」），
     且探针实测驱动**确实**报 1299 ⇒ **不是恒真断言**。
   - **I-2**：T45.30 / T45.31 都塞在**共享的 `runStoreSuite`** 里、**直连 `Store` 绕开 Service**；
     **M20 / M21 变异真红**（红在「存储层没把纳秒截掉」/「存储层没把吊销时刻的纳秒截掉」），
     且两个实现**跑的是同一份用例**。
2. **两轮只碰了 `internal/token/token_test.go`（+111 行），实现文件一字未动**；
   改动包与方案 §5.3 的参考实现 **byte-for-byte 相同**（428 行）。
3. **方案 §六 的十三条变异我独立复跑 13/13 全部真红**（锚点命中 = 1、红在断言失败、无编译失败 / panic、
   md5 还原一致、还原后全绿）。
4. **实施者两条新观察的裁定（协调方）是对的**：SQLite 侧归一**客观冗余**（`Unix()` 与时区无关、天然整秒，
   探针实测列里就是 `int64:1700000001`）⇒ **不是缺陷**，M494 已留档；
   服务层 `Service.Revoke` 的归一是**第三方 Store 实现的护栏**，**不是缺陷**，M495 已留档。
   **没有漏掉的真缺陷**。
5. **新问题：Critical 0 / Important 0 / Minor 3**（全是断言强度方向）：
   N-1 T45.29 钉的是 helper 不是 `Create` 的**调用点**（N-CALL 变异全绿）；
   N-2 T45.30/31 对 **SQLite 实现是恒真断言**（N-D / N-D2 全绿，与 M494 同源，补记**测试侧**后果）；
   N-3 T45.29 的 ① 只判「有错且不是唯一性冲突」、**不判错误码恰好是 1299**（列名写错 ⇒ 仍全绿）。
6. **需要人工拍板：无**（上一轮的 2 条仍挂在 M488 / M492，等 P5-1）。
