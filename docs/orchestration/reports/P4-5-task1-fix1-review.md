# P4-5 Task 1 · 修复轮 1 · 复评报告

> **复评者**：Claude Code（修复轮 1 · 范围化复评者）
> **日期**：2026-12-03
> **工作树**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
> **被审对象**：方案订正 `0ce9af8` → 代码修复 `f0ae6c5`（4 个 `internal/token/` 文件）+ 实施报告追加 `8f73172` + 协调方验收/措辞订正 `9807adf`
> **复评输入**：修复轮 brief（`task-1-fix1-brief.md`）、首轮评审报告（`P4-5-task1-review.md`）、
> diff 包（`review-package-fix1.md`）、订正后方案（`docs/superpowers/plans/2026-12-03-p4-5-access-token.md`）、
> 实施报告末尾一节（`P4-5-task1-report.md`）
> **复评方式**：只读。**未改任何代码/文档/卡片、未提交**；探针与反向变异副本在仓库外（`D:/tmp/p45-f1r/`），**跑完已删**。

---

## 结论

### F-1 ~ F-8 逐条

| 编号 | 结论 | 一句话依据 |
|---|---|---|
| **F-1** 零值时刻 ⇒ `ErrInvalidTime`，两个实现都有守卫，报错后令牌不吊销也不失效 | ✅ 已修好且正确 | `memory.go:88-90` / `sqlite.go:143-145` 各有一个零值守卫（都在写之前）；探针实测：两实现都返回 `ErrInvalidTime`，且**从存储读回**的令牌 `RevokedAt` 仍是零值、`Revoked()`=false |
| **F-2** 撞 id / 撞 secret 哈希 ⇒ 同一个 `ErrDuplicate`，`errors.Is` 可判别 | ✅ 已修好且正确 | `memory.go:44-49` 返回**裸** `ErrDuplicate`；`sqlite.go:94-96` 返回 `fmt.Errorf("%w: %w", ErrDuplicate, err)`；探针：撞 id ⇒ 1555、撞 hash ⇒ 2067，两实现 `errors.Is(err, ErrDuplicate)` 均 true |
| **F-3** 存储层拒收非 64 位小写 hex 的 `SecretHash` ⇒ `ErrInvalidSecretHash`，且没落库 | ✅ 已修好且正确 | `memory.go:37-39` / `sqlite.go:83-85` 都在**任何写入之前**返回 `ErrInvalidSecretHash`；守卫在 INSERT 之前 ⇒ 结构上不可能落库 |
| **F-4** 时间口径统一为 UTC 整秒；`Create` 返回的那张与读回来的那张相等 | ✅ 已修好且正确 | `token.go:166-181`（`normalizeTime`/`normalizeToken`）+ 服务层 `token.go:218/234` + 两个存储实现 `memory.go:41/92`、`sqlite.go:87/147`；探针：两实现读回值**完全相等**（`Equal` 与 `==` 都 true），纳秒=0、loc=UTC |
| **F-5** 删掉 `SQLiteStore.now` / `Option` / `WithClock`；`OpenSQLite(dsn)`；无残留死引用 | ✅ 已修好且正确 | `sqlite.go:44-46`（结构体只剩 `db`）、`sqlite.go:55`（签名）、`Option`/`WithClock` 已无定义；全仓 `grep WithClock` 只剩**另一个包** `internal/pool/sqlite` 的同名 API（且那边的 `now` **是**活的，不在本次范围） |
| **F-6** `var _ Store = (*MemoryStore)(nil)` | ✅ 已修好 | `memory.go:10-11` |
| **F-7** T45.5 的「含明文」只查 `ID`/`Name`；`SecretHash` 单独查「合法哈希且不是明文」 | ✅ 已修好 | `token_test.go:150-159` |
| **F-8** `SetMaxOpenConns(1)` 旁的注释点明「`:memory:` 每连接一个独立库」 | ✅ 已修好 | `sqlite.go:63-65` |

⇒ **8/8 全部修好，且修法与订正后的方案逐字一致**（我独立比对：brief §三 的 4 个代码块与磁盘文件归一化行尾后 **byte-for-byte 相同**）。

### 新引入的问题

- **Critical 0 条 / Important 2 条 / Minor 5 条**
- 两条 Important 都是**测试缺口**（不是行为缺陷）：本轮新立的两条契约里，有两处**没有任何用例钉住** ——
  用反向变异证明：把实现改坏，测试套件**照样全绿**。
  ⇒ **实现本身是对的**，但「契约 = 行为」的绑定没焊死。

### 是否通过复评

**✅ 通过（附条件）**

- 实现层面**无行为缺陷**：F-1~F-8 全部正确落地，契约在两个实现上**实测等价**，错误文本不带凭据，
  `isUniqueViolation` 的扩展码判定**实测不会**把 NOT NULL / CHECK 误判成唯一性冲突。
- 附条件：**2 条 Important（测试缺口）建议在派发 P5-1（共享存储）之前补齐** ——
  因为 P5-1 要照抄这个 `Store` 契约，照抄的基线必须是被用例钉住的。
  可以并进 Task 2，也可以开一个很短的「修复轮 1.5」。

### 需要人工拍板的问题

**2 条**（都是「要不要为这两条契约补用例」的取舍，不是实现分歧）：

1. **是否把 `isSecretHash` 导出**（`token.IsSecretHash`）——
   `Store` 是导出接口，但哈希格式校验是**包内私有** ⇒ P5-1 若在**别的包**里写 Postgres 实现，
   要么复制这份校验，要么导出它。（实施者顾虑 C4 已记入 `deferred-minors.md` M488，本轮未改。）
2. **`ErrDuplicate` 的错误身份要不要统一**（两个实现都只返回裸 sentinel，还是允许 SQLite 侧带驱动原文）——
   现状：`errors.Is` 两边都成立，但 `err == ErrDuplicate` **只有内存实现成立**，错误**文本**两边也不同。
   契约里写了「只用 `errors.Is`」，但没写「别用 `==`、别比文本」。

---

## A. F-1 ~ F-8 逐条复评（✅/⚠️/❌ + 依据）

### F-1 ✅ 零值时刻 ⇒ `ErrInvalidTime`；报错后令牌不吊销也不失效

- **实现**：`internal/token/memory.go:88-90`、`internal/token/sqlite.go:143-145`
  —— 两个实现的守卫都**在写之前**返回 `ErrInvalidTime`，位置正确（不会先写后报错）。
- **契约文字**：`internal/token/token.go:104-105`（`Store.Revoke` 的三条契约之一）。
- **探针实测**（仓库外副本，`Store` 层直接调用）：
  ```
  [mem]    零值吊销 err=令牌时刻无效  Is(ErrInvalidTime)=true
  [mem]    读回 RevokedAt=0001-01-01 00:00:00 +0000 UTC  Revoked()=false
  [sqlite] 零值吊销 err=令牌时刻无效  Is(ErrInvalidTime)=true
  [sqlite] 读回 RevokedAt=0001-01-01 00:00:00 +0000 UTC  Revoked()=false
  ```
  ⇒ 「报错」与「令牌既没被吊销、也没失效」两条都成立，**两个实现一模一样**。
- **反向验证**：删掉 `MemoryStore.Revoke` 的零值守卫 ⇒ 测试**红**（T45.27 断言失败）；
  删掉 `SQLiteStore.Revoke` 的零值守卫 ⇒ 测试**红**（SQLite 子测试）。
  ⇒ 两个实现的守卫**都**被钉住。

### F-2 ✅ 撞 id / 撞 secret 哈希 ⇒ 同一个 `ErrDuplicate`，`errors.Is` 可判别

- **实现**：`internal/token/memory.go:44-49`（先查 id 再查 hash，都返回 `ErrDuplicate`）；
  `internal/token/sqlite.go:94-96`（`isUniqueViolation` 命中 ⇒ `fmt.Errorf("%w: %w", ErrDuplicate, err)`）。
- **探针实测**：
  ```
  撞 id : code=1555 (0x613) msg="constraint failed: UNIQUE constraint failed: access_token.id (1555)"
          isUniqueViolation=true   errors.Is(ErrDuplicate)=true
  撞 hash: code=2067 (0x813) msg="constraint failed: UNIQUE constraint failed: access_token.secret_hash (2067)"
          isUniqueViolation=true   errors.Is(ErrDuplicate)=true
  ```
  ⇒ 1555 = SQLITE_CONSTRAINT_PRIMARYKEY、2067 = SQLITE_CONSTRAINT_UNIQUE，**判定与常量表一致**；
  两个实现的 `errors.Is` 语义**完全一致**。
- **用例**：T45.24 / T45.25 走 **Store 层**（`token_test.go:209-220`）⇒ 钉的是存储契约，不是服务层。
- **反向验证**：删掉 `SQLiteStore.Create` 的 `isUniqueViolation` 映射 ⇒ 测试**红**（T45.24）✓。

### F-3 ✅ 存储层拒收非 64 位小写 hex 的 `SecretHash`；没落库

- **实现**：`internal/token/memory.go:37-39`、`internal/token/sqlite.go:83-85` —— **都在任何写入之前**返回
  `ErrInvalidSecretHash` ⇒ 结构上不可能落库（SQLite 侧在 `ExecContext` 之前就返回了）。
- **用例**：T45.26（`token_test.go:222-235`）：错误类型断言 + 「列表里没有明文那一行」。
- **反向验证**：删掉 `SQLiteStore.Create` 的守卫 ⇒ 测试**红**（SQLite 子测试）✓；
  删掉 `MemoryStore.Create` 的守卫 ⇒ 测试**红**（内存子测试，即 brief 的 P45-M15）✓。
- ⚠️ 但「**小写**」那一半没被钉住 ⇒ 见 §B-4。

### F-4 ✅ 时间口径统一为 UTC 整秒；返回值与读回值相等

- **实现**：
  - `internal/token/token.go:166-175` `normalizeTime`（零值原样保留；否则 `UTC().Truncate(time.Second)`）；
    `:177-183` `normalizeToken`（`CreatedAt` + `RevokedAt` 都归一）；
  - 服务层：`token.go:218`（`Create`）、`token.go:234`（`Revoke`）都归一；
  - 存储层：`memory.go:41`（Create）、`memory.go:92`（Revoke）、`sqlite.go:87`（Create）、`sqlite.go:147`（Revoke）。
- **探针实测**（**绕过 Service，直接走 Store 层**建一张带纳秒、非 UTC 的令牌）：
  ```
  [mem]    读回 CreatedAt = 2023-11-14 22:13:20 +0000 UTC (ns=0 loc=UTC)
  [sqlite] 读回 CreatedAt = 2023-11-14 22:13:20 +0000 UTC (ns=0 loc=UTC)
  [mem]    读回 RevokedAt = 2023-11-14 22:13:20 +0000 UTC (ns=0 loc=UTC) Revoked=true
  [sqlite] 读回 RevokedAt = 2023-11-14 22:13:20 +0000 UTC (ns=0 loc=UTC) Revoked=true
  ```
  ⇒ **两个实现在 Store 层也确实对齐**（`Equal` 与 `==` 都 true）。
- **`Service.Create` 返回值 vs 读回值**（F-4 的后半句）：
  ```
  [mem]    Create返回 created=2023-11-14 22:13:20 +0000 UTC | 读回 同上 | Equal=true ==true
  [sqlite] Create返回 created=2023-11-14 22:13:20 +0000 UTC | 读回 同上 | Equal=true ==true
  ```
  ⇒ 首轮评审的 B-6 已彻底消解。
- ⚠️ 但「**存储层那半截归一**」没被用例钉住 ⇒ 见 §B-2。

### F-5 ✅ `now`/`Option`/`WithClock` 已删；`OpenSQLite(dsn)`；无残留死引用

- `internal/token/sqlite.go:44-46`：`SQLiteStore` 现在**只有** `db *sql.DB`；
  `:55`：`func OpenSQLite(dsn string) (*SQLiteStore, error)`；
  `Option` / `WithClock` **全仓已无定义**（`grep -rn "WithClock"` 只命中 `internal/pool/sqlite` 的同名 API ——
  那是**另一个包、另一张卡**，且那边的 `now` 是**活的**（`internal/pool/sqlite/sqlite.go:144` `nowSec()`），不在本轮范围）。
- 全仓 `OpenSQLite` 调用点**只有** `internal/token/token_test.go:92` ⇒ 仓库内无破坏。
  （实施者顾虑 C7 已记录；属导出 API 变更，但 `internal/` 下的包不承诺外部兼容 ⇒ 可接受。）

### F-6 ✅ `var _ Store = (*MemoryStore)(nil)`

`internal/token/memory.go:10-11`。与 `sqlite.go:49-50` 的断言对称了。

### F-7 ✅ T45.5 的「含明文」只查 `ID`/`Name`；`SecretHash` 单独查

`internal/token/token_test.go:150-159`：
「含明文」这一列现在只有 `list[0].ID` 与 `list[0].Name`；
`SecretHash` 单独两条断言：`== secret` ⇒ 失败；`!isSecretHash(...)` ⇒ 失败。符合 F-7 的要求。

### F-8 ✅ `SetMaxOpenConns(1)` 旁的注释

`internal/token/sqlite.go:63-65`：
```
// ⚠️ 单机场景下把连接数压到 1:SQLite 的写是整库串行的。
//   ⚠️ `:memory:` 是**每连接一个独立库** ⇒ 连接数必须压到 1,
//   否则同一个进程会连到好几个互不相干的空库。
```
点明了这条。首轮 M483 关闭。

---

## B. 新引入的问题

> 说明：本轮**没有引入行为缺陷**。下面 7 条里，2 条 Important 是**测试缺口**（实现是对的，但没被钉住），
> 5 条 Minor 是小瑕疵。全部是**本轮新代码**上的问题。

### B-1　【Important】`isUniqueViolation` 的**扩展码精确判定**没有任何用例钉住

- **文件:行号**：`internal/token/sqlite.go:177-187`（关键行 `sqlite.go:186`：
  `return code == sqliteConstraintPrimaryKey || code == sqliteConstraintUnique`）
- **事实（反向变异，实测）**：把 `sqlite.go:186` 换成 `return true`（= 只判主码 19，不区分扩展码）
  ⇒ **`internal/token` 整个测试套件全绿**（锚点命中 1、还原后 md5 一致、还原后全绿）。
  ⇒ 也就是说：**主码 19 是所有约束共用的**这件事，**没有任何用例在守**。
- **为什么重要**：我实测过 SQLite 的扩展码分布：

  | 冲突类型 | 扩展码 | `code&0xff` | 现状判定 | 简化成「只看主码」之后 |
  |---|---|---|---|---|
  | id 主键冲突 | **1555** | 19 | ✅ 命中 `ErrDuplicate` | ✅ 仍命中 |
  | secret_hash UNIQUE 冲突 | **2067** | 19 | ✅ 命中 `ErrDuplicate` | ✅ 仍命中 |
  | NOT NULL 冲突（`access_token.name`） | **1299** | 19 | ✅ **不**命中 | ❌ **会被误判成 `ErrDuplicate`** |
  | CHECK 冲突 | **275** | 19 | ✅ **不**命中 | ❌ **会被误判成 `ErrDuplicate`** |
  | 表不存在 | 1 | 1 | ✅ 不命中 | ✅ 不命中 |

  ⇒ 现状**正确**（brief §B.1 的疑问：主码 19 确实被所有约束共用；扩展码 1555/2067 确实对得上），
  但**这个正确性没有任何测试保护**。一旦有人「简化」成 `code&0xff == 19`，
  一个 NOT NULL 冲突就会被报成「令牌已存在」⇒ 调用方会以为撞号而重试/换号，**实际是数据问题**。
- **当前可达性**：`Store.Create` 的列 `name TEXT NOT NULL` / `created_at INTEGER NOT NULL`，
  而 Go 侧传的是 `string` / `int64` ⇒ **永远不会是 NULL** ⇒ 这条误判路径**当前不可达**（属潜在风险，非活缺陷）。
  但 `schema.sql` 是可改的（加一个 NOT NULL 列、或将来把某列改成可空/加 CHECK）⇒ 风险会复活。
- **建议**：
  1. 加一条共享用例（走 Store 层）制造一个 NOT NULL 冲突 ⇒ 断言 **不是** `ErrDuplicate`；
     或直接单测 `isUniqueViolation`（同包可测）。
  2. 在方案 §六 的变异表里补一条对应的变异点（把 `sqlite.go:186` 换成 `return true`），
     让它成为 Task 1 的第十一条变异。

### B-2　【Important】F-4 的「**两个存储实现都在写入前归一**」没有任何用例钉住

- **文件:行号**：
  - `internal/token/memory.go:41`（`MemoryStore.Create` 的 `normalizeToken`）
  - `internal/token/sqlite.go:87`（`SQLiteStore.Create` 的 `normalizeToken`）
  - `internal/token/memory.go:92`（`MemoryStore.Revoke` 的 `normalizeTime`）
  - `internal/token/token.go:234`（`Service.Revoke` 的 `normalizeTime`）
  - 用例侧：`internal/token/token_test.go:254-282`（T45.28）
- **事实（反向变异，实测；五种破坏，测试套件一律全绿）**：

  | 编号 | 破坏 | 结果 |
  |---|---|---|
  | N-C | 删掉 `MemoryStore.Create` 的 `t = normalizeToken(t)` | 🟢 **绿（没被钉住）** |
  | N-D | 删掉 `SQLiteStore.Create` 的 `t = normalizeToken(t)` | 🟢 **绿（没被钉住）** |
  | N-H | 删掉 `MemoryStore.Revoke` 的 `at = normalizeTime(at)` | 🟢 **绿（没被钉住）** |
  | N-M | 把 `MemoryStore.Revoke` 的归一改成只 `.UTC()`（保留纳秒） | 🟢 **绿（没被钉住）** |
  | N-I | 删掉 `Service.Revoke` 的 `normalizeTime(s.now())` | 🟢 **绿（没被钉住）** |

- **为什么重要**：F-4 拍板的是「**服务层与两个存储实现都在写入前**把时刻归一到 UTC 整秒」，
  理由明写「内存实现若留着纳秒、SQLite 截断到秒 ⇒ 两个实现对不齐 ⇒『同一套用例跑两个实现』会失真」。
  而 T45.28 造时刻走的是 **`svc.Create`** —— Service 层**自己已经归一过**了 ⇒
  **存储层那半截归一从未被独立观测到**。
  ⇒ 现在把两个存储实现的归一**同时**删掉，测试照样全绿；一旦将来有人「清理」掉存储层的归一，
  两个实现就会悄悄对不齐（内存留纳秒、SQLite 截到秒）—— **正是 F-4 要防的那件事**。
  而且存储层的归一只对**直接调 `Store` 的调用方**有意义（`Store` 是导出接口，P5-1 的 Postgres 实现、
  未来的运维入口/批量导入都会直接调它）⇒ 那正是它该被钉住的地方。
- **建议**：补一条走 **Store 层**的共享用例（两个实现都跑）：
  1. `store.Create` 一张 `CreatedAt` = **带纳秒且非 UTC**（如 `time.Unix(1700000000, 123456789).In(+08:00)`）的令牌
     ⇒ `GetByHash`/`List` 读回来必须是 **UTC 整秒**（纳秒=0、loc=UTC），且**两个实现完全相等**；
  2. `store.Revoke(id, 带纳秒的时刻)` ⇒ 读回的 `RevokedAt` 必须是 UTC 整秒，两个实现完全相等。
  （我探针里就是这么写的，**当前实现能通过** —— 说明这是**补测试**而不是**改实现**。）

### B-3　【Minor】T45.27 里的 `if live.Revoked()` 是**恒真断言**

- **文件:行号**：`internal/token/token_test.go:250-252`
- **问题**：`live` 是 `svc.Create` 返回的**本地副本**（值传递），存储层**不会**改它 ⇒
  无论存储层把零值时刻写成了什么（零值 / 现在 / 别的），`live.Revoked()` **恒为 false** ⇒ 这条断言永远通过。
- **实测**：我把 `MemoryStore.Revoke` 的零值守卫删掉后，测试红在**上一句**
  `errors.Is(err, ErrInvalidTime)`（`token_test.go:242`）⇒ 说明「不许假成功」这条**有**钉住力，
  恒真的只是这**多出来的一句**。
- **「令牌没被失效」那半句**（`svc.Resolve(ctx, liveSecret)`，`token_test.go:246-249`）**是真断言** ✓
  —— 我实测：删掉守卫后若它被吊销了，`Resolve` 会返回 `ErrRevoked` ⇒ 红。
- **建议**：把 `live.Revoked()` 换成「**从存储里读回来**再判 `Revoked()`」（如
  `back, _ := store.GetByHash(ctx, live.SecretHash); if back.Revoked() { ... }`）——
  这样「令牌既没被吊销」才真的被钉住，而不是钉一个本地副本。

### B-4　【Minor】`isSecretHash` 的**字符集 / 小写**判定没有任何用例钉住

- **文件:行号**：`internal/token/token.go:146-158`（`isSecretHash`）、`internal/token/token_test.go:222-235`（T45.26）
- **事实（反向变异，实测）**：
  - N-A：把字符集循环改成空转（**只剩长度判定**）⇒ **绿（没被钉住）**；
  - N-B：把字符集从 `"0123456789abcdef"` 放宽成 `"0123456789abcdefABCDEF"`（**允许大写**）⇒ **绿（没被钉住）**。
- **为什么**：T45.26 的样本是 `"THIS-IS-PLAINTEXT-NOT-A-HASH"` —— **只有 28 个字符** ⇒
  它是被**长度**判定挡住的，**字符集那一半从未被触发过**。
  而契约（L22 / `token.go:94`）写的是「64 位**小写** hex」——「小写」和「hex」两个限定词**都没有用例**。
- **当前行为是对的**（实现确实拒收大写与非 hex 字符）⇒ 属**测试缺口**。
- **建议**：在 T45.26 里补两条样本：① 64 位**大写** hex；② 64 位**含非 hex 字符**（如 64 个 `g`）
  ⇒ 两者都必须是 `ErrInvalidSecretHash` 且没落库。

### B-5　【Minor】`normalizeTime` 的**零值守卫不可观测**，注释把因果说得比实际重

- **文件:行号**：`internal/token/token.go:160-175`（`normalizeTime`）
- **事实**：零值 `time.Time{}` 截断到秒后**仍然是**零值 ⇒ 那个 `if t.IsZero() { return t }` 分支
  对结果**没有任何影响** ⇒ 反向变异 N-K（删掉它）⇒ **测试全绿**。
- **问题在注释**：注释写「⚠️ **零值原样保留** —— 零值是「没有这个时刻」，不是 1970。**归一后若变成别的值，
  吊销的零值守卫就失效了**。」—— 「吊销的零值守卫失效」这个因果**不成立**：
  真正保证零值被拒的是 `Revoke` 里的 `at.IsZero()` 守卫（`memory.go:88` / `sqlite.go:143`），
  与 `normalizeTime` 无关（零值截断后仍是零值）。
- **影响**：无行为影响；但这段注释会误导后来者以为「零值守卫的正确性依赖 `normalizeTime` 的这个分支」，
  进而在重构时**不敢动**它、或者反过来**误以为**可以简化它。
- **建议**：把注释改成实话（「保留原样，免得零值被写成别的时刻；这是防御性写法」）。

### B-6　【Minor】`ErrDuplicate` 的**错误身份**在两个实现之间不一致（`==` 与文本）

- **文件:行号**：`internal/token/memory.go:45`、`:48`（返回**裸** sentinel）
  vs `internal/token/sqlite.go:95`（返回 `fmt.Errorf("%w: %w", ErrDuplicate, err)`）
- **事实**：
  ```
  [mem]    err 文本 = "令牌已存在"                                   err == ErrDuplicate → true
  [sqlite] err 文本 = "令牌已存在: constraint failed: UNIQUE constraint failed: access_token.id (1555)"
                                                                 err == ErrDuplicate → false
  ```
  ⇒ `errors.Is` 两边**都**成立 ✓（契约也明写「调用方只用 `errors.Is` 判」），
  但 **`==` 比较**和**按文本匹配**在换实现时会静默失效。
- **建议**：在 `Store.Create` 的契约注释（`token.go:90-97`）里补一句
  「**必须用 `errors.Is` 判，别用 `==`、也别比错误文本**」；或者两个实现都只返回裸 sentinel
  （代价是丢掉「撞的是 id 还是 secret_hash」这个诊断信息）。⇒ 这条需要**人工拍板**（见 §结论）。

### B-7　【Minor / 观察】SQLite 的 `created_at` 列在 `CreatedAt` 为零值时会写入 `-62135596800`

- **文件:行号**：`internal/token/sqlite.go:90`（`t.CreatedAt.Unix()`）
- **事实**：`time.Time{}.Unix()` = `-62135596800`（公元 1 年）⇒ 该列里躺着一个「负的 UNIX 时间戳」。
  内存实现直接存零值 `time.Time`。
- **实测不构成实现差异**：
  ```
  [mem]    零值 CreatedAt 读回 = 0001-01-01 00:00:00 +0000 UTC | IsZero=true | ==time.Time{}: true
  [sqlite] 零值 CreatedAt 读回 = 0001-01-01 00:00:00 +0000 UTC | IsZero=true | ==time.Time{}: true
  SQLite 里 created_at 列的原始值 = -62135596800
  ```
  ⇒ 两边读回**完全一致**，`IsZero()` 也都为 true，`Revoked()` 不受影响 ⇒ **无功能影响**。
- **建议**：`Store.Create` 要么也拒收零值 `CreatedAt`（`ErrInvalidTime`，与 `Revoke` 同口径），
  要么在 `nullableTime` 旁边加一句注释点明「零值 CreatedAt 会写成 -62135596800」。
  （`Store` 的契约目前**只**对 `Revoke` 的 `at` 提了零值要求，`Create` 的 `CreatedAt` 没提 ⇒ 属契约留白。）

---

## C. 契约与约束复核

### C.1 错误码判定（`isUniqueViolation`）

- **主码 19 是不是所有约束共用的？** —— **是**。实测：`NOT NULL`=1299、`CHECK`=275、`UNIQUE`=2067、
  `PRIMARYKEY`=1555，四者的 `code & 0xff` **都是 19**。只判主码会把 NOT NULL / CHECK **一起算进去**。
- **现状实现不会误判** ✓（`sqlite.go:183-186` 比的是**精确扩展码**）。
- **扩展码 1555 / 2067 对不对？** —— **对**：`1555 = SQLITE_CONSTRAINT_PRIMARYKEY`（撞 id）、
  `2067 = SQLITE_CONSTRAINT_UNIQUE`（撞 secret_hash），与 `schema.sql` 的
  `id TEXT PRIMARY KEY` / `secret_hash TEXT NOT NULL UNIQUE` 对得上，实测报的也正是这两个。
- **驱动原文只含列名、不含值** ✓：`"constraint failed: UNIQUE constraint failed: access_token.id (1555)"`
  —— 只有**列名**，没有 id 的值。
- ⚠️ **但没有用例钉住这个判定** ⇒ §B-1（Important）。

### C.2 零值

- `normalizeTime(零值)` **原样返回零值** ✓（`token.go:166-170`）；实测 `== time.Time{}` 为 true。
- `normalizeToken` 归一后 `RevokedAt` 仍是零值 ✓（`token.go:177-183`）。
- `nullableTime(归一后的零值)` ⇒ `nil` ⇒ SQL `NULL`，**不是 1970** ✓（`sqlite.go:214-219`）。
- 「零值时刻吊销 ⇒ 令牌既没被吊销、也没失效」两个实现都成立 ✓（实测见 F-1）。

### C.3 时间口径

- 服务层 + 两个存储实现**四处**写入路径全部归一 ✓（`token.go:218/234`、`memory.go:41/92`、`sqlite.go:87/147`）。
- 实测：创建时刻**无纳秒**、**loc = UTC**；`Service.Create` 返回的那张与读回来的那张 **`Equal` 与 `==` 都 true**。
- 两个实现**直接走 Store 层**（带纳秒、非 UTC 的输入）读回的值也**完全相等** ✓。

### C.4 凭据不进错误文本（全局硬约束）

探针逐条断言「错误文本里**不出现** secret / 哈希 / token id 的**真实值**」
（只断言真实值不出现，不断言 `***` 出现没出现）：

```
[mem]    撞 id   → "令牌已存在"
[mem]    撞 hash → "令牌已存在"
[mem]    明文    → "令牌 secret 哈希格式不对"
[mem]    零值时刻 → "令牌时刻无效"
[mem]    吊销不存在 → "令牌不存在"
[mem]    查不到  → "令牌不存在"
[sqlite] 撞 id   → "令牌已存在: constraint failed: UNIQUE constraint failed: access_token.id (1555)"
[sqlite] 撞 hash → "令牌已存在: constraint failed: UNIQUE constraint failed: access_token.secret_hash (2067)"
[sqlite] 明文    → "令牌 secret 哈希格式不对"
[sqlite] 零值时刻 → "令牌时刻无效"
[sqlite] 吊销不存在 → "令牌不存在"
[sqlite] 查不到  → "令牌不存在"
```

⇒ **12/12 通过**：错误文本里只有**列名**（`access_token.id` / `access_token.secret_hash`），
**没有 id 的值、没有 secret、没有哈希** ✓。本包无任何日志输出 ✓。
（实施者顾虑 C3 已如实记录；我把它降为 Minor/观察 —— 见 §B-6 的另一半。）

### C.5 两个存储实现是否真的等价

同一串操作（创建 / 撞 id / 撞 hash / 明文 hash / 空 id / 零值 CreatedAt / 吊销 / 重复吊销 / 吊销不存在 /
零值时刻吊销）逐步对拍，**10/10 步的错误类型完全一致**：

| 操作 | 内存 | SQLite |
|---|---|---|
| 创建 | nil | nil |
| 撞 id | `ErrDuplicate` | `ErrDuplicate`（+驱动原文） |
| 撞 secret 哈希 | `ErrDuplicate` | `ErrDuplicate`（+驱动原文） |
| 明文 hash | `ErrInvalidSecretHash` | `ErrInvalidSecretHash` |
| 空 id | nil（接受） | nil（接受） |
| 零值 CreatedAt | nil | nil |
| 吊销 | nil | nil |
| 重复吊销（不改时刻） | nil | nil |
| 吊销不存在的 id | `ErrNotFound` | `ErrNotFound` |
| 零值时刻吊销 | `ErrInvalidTime` | `ErrInvalidTime` |

⇒ **等价** ✓（唯一差别是错误的**文本/身份**，见 §B-6）。
并发：20 个 goroutine 同时建**同一个 id** ⇒ **恰好 1 个成功、19 个 `ErrDuplicate`**，存储里只有 1 条 ✓
（内存实现的锁用法没被本轮改动破坏：校验/归一在锁外、查重与写库在写锁内）。

### C.6 导出面

- 本轮**新增导出符号**：`ErrDuplicate`、`ErrInvalidSecretHash`、`ErrInvalidTime`（都是调用方需要的 sentinel）✓。
- 本轮**删除导出符号**：`Option`、`WithClock`（死代码）✓；`OpenSQLite` 的可变参数 ⇒ 签名变更（仓库内无其它调用点）✓。
- `isSecretHash` / `normalizeTime` / `normalizeToken` 保持**包内私有** ✓ ——
  没有「该暴露却没暴露」的**本轮新增**问题（`isSecretHash` 的跨包复用问题实施者已记为 M488，见 §结论拍板项 1）。
- 顺带核对：`internal/pool/sqlite` 的 `WithClock` **是活的**（`sqlite.go:144 nowSec()` 有被用），
  **不是**同类死代码 ⇒ 本轮删 `internal/token` 的那份没有删错。

### C.7 全局约束复核（修复轮 1 范围）

| 约束 | 结论 | 依据 |
|---|---|---|
| 只许改 4 个 `internal/token/` 文件 | ✅ | `git show --stat f0ae6c5` = 4 files changed，全在 `internal/token/`；`schema.sql` 一字未动 |
| `internal/gateway/**` 一个字不许碰 | ✅ | 提交里无该路径 |
| 卡片 / `status.json` / `README.md` / `logs/**` / `go.mod` / `go.sum` 不许改 | ✅ | 代码提交 `f0ae6c5` 里都没有；协调方的 `0ce9af8` / `9807adf` 只动 docs（那是协调方自己的权限） |
| 测试前剥掉 `OPENAI_*` | ✅ | 我自己跑的时候也显式剥了；`env | grep -i openai` 无输出 |
| 完工前 build/vet/test 全绿 | ✅ | 我独立重跑：`BUILD_OK` / `VET_OK` / **25 个包全绿**（`internal/token 1.190s`） |
| 索引版 gofmt 干净 | ✅ | 4 个文件 `git show :file \| gofmt -d` 全部无输出 |
| 错误文本不回显凭据 | ✅ | 见 §C.4 |
| 注释中文、标识符英文、说「为什么」 | ✅ | 新增的四处守卫/归一都写了「为什么」 |
| 实现 = 订正后方案的参考实现 | ✅ | 我独立比对 brief §三 的 4 个代码块与磁盘文件（归一化行尾）**byte-for-byte 相同** |
| 变异证据链 | ✅ | 索引版 md5 与实施报告 §四 声称的四个 md5 **完全一致**（`bc6ebea7…` / `47188f59…` / `f57abd49…` / `973ebed6…`）⇒ 变异确实跑在提交出去的那份代码上 |

---

## D. 测试质量复核

### D.1 T45.24 ~ T45.28 是不是真的钉住了它们声称的行为

| 用例 | 断言 | 判定 |
|---|---|---|
| **T45.24** 撞 id ⇒ `ErrDuplicate` | `errors.Is(store.Create(dupID), ErrDuplicate)` | ✅ 有效（**走 Store 层**） |
| **T45.25** 撞 secret 哈希 ⇒ `ErrDuplicate` | `errors.Is(store.Create(dupHash), ErrDuplicate)` | ✅ 有效（**走 Store 层**） |
| **T45.26** 非哈希 ⇒ `ErrInvalidSecretHash` 且没落库 | 错误类型断言 + 列表里没有那一行 | ✅ 有效（**走 Store 层**）；但**只钉住了「长度」**，字符集/小写没钉住（§B-4） |
| **T45.27** 零值时刻 ⇒ `ErrInvalidTime`，令牌既没被吊销也没失效 | 错误类型断言 ✅ 有效；`svc.Resolve` 仍成功 ✅ 有效；**`live.Revoked()` 恒真** ⚠️（§B-3） |
| **T45.28** UTC 整秒，返回值与读回值相等 | 纳秒=0、loc=UTC、读回值 `Equal` | ⚠️ **半有效**：钉住了**服务层**的归一，**没钉住存储层**的归一（§B-2） |

### D.2 是不是两个实现都跑

✅ `TestStoreSuite` → `t.Run("内存实现")` / `t.Run("SQLite 实现")` → 同一个 `runStoreSuite(t, open)`，
**没有任何按实现分支的断言**。T45.24~T45.27 走的是**单独留着的 `store` 句柄**（`token_test.go:112`），
不是 Service 层 ⇒ 绕不过存储契约 ✓。

### D.3 有没有变异能骗过它们

我另跑了 **12 条「反向变异」**（破坏新契约，看测试会不会红）：

| 编号 | 破坏 | 结果 | 说明 |
|---|---|---|---|
| N-E | 删掉 `SQLiteStore.Create` 的哈希格式守卫 | 🔴 红 | T45.26 钉住了 SQLite 侧 ✓ |
| N-F | 删掉 `SQLiteStore.Revoke` 的零值时刻守卫 | 🔴 红 | T45.27 钉住了 SQLite 侧 ✓ |
| N-G | 删掉 `SQLiteStore.Create` 的 `isUniqueViolation` 映射 | 🔴 红 | T45.24 钉住了 ✓ |
| N-A | `isSecretHash` 只查长度（字符集循环空转） | 🟢 **绿** | ⇒ 字符集没钉住（§B-4） |
| N-B | `isSecretHash` 允许大写 hex | 🟢 **绿** | ⇒ 「小写」没钉住（§B-4） |
| N-C | 删掉 `MemoryStore.Create` 的 `normalizeToken` | 🟢 **绿** | ⇒ 存储层归一没钉住（§B-2） |
| N-D | 删掉 `SQLiteStore.Create` 的 `normalizeToken` | 🟢 **绿** | ⇒ 同上（§B-2） |
| N-H | 删掉 `MemoryStore.Revoke` 的 `normalizeTime` | 🟢 **绿** | ⇒ 同上（§B-2） |
| N-M | `MemoryStore.Revoke` 的归一改成保留纳秒 | 🟢 **绿** | ⇒ 同上（§B-2） |
| N-I | 删掉 `Service.Revoke` 的 `normalizeTime` | 🟢 **绿** | ⇒ 同上（§B-2） |
| N-J | `isUniqueViolation` 只看主码 19 | 🟢 **绿** | ⇒ 扩展码判定没钉住（§B-1） |
| N-K | 删掉 `normalizeTime` 的零值守卫 | 🟢 **绿** | ⇒ 无害（零值截断后仍是零值），见 §B-5 |

⇒ **7 条能骗过测试**，全部落在**本轮新立的契约**上 ⇒ §B-1、§B-2（Important）与 §B-4（Minor）。
（brief §六 的十条变异 M1/M2/M3/M10/M11/M12/M15/M16/M17/M18 我采信协调方的复跑结论 —— 锚点命中=1、
全红在断言失败、无编译失败/无 panic、md5 还原一致；我另外核对了索引版 md5 与报告声称值完全一致。）

---

## E. 无法从 diff 判定的项（⚠️ 需要协调方确认）

1. **`-race` 检测**：本机无 C 工具链 ⇒ `go test -race` 跑不了（已知限制，M487）⇒
   `MemoryStore` 的并发结论只到「**锁用对了 + 并发运行无异常**」这一层。
   我的并发探针（20 goroutine 同 id 建令牌）**没有**用 race detector。
   ⚠️ 建议在有 gcc 的机器/CI 上补跑 `go test -race ./internal/token/ -count=1`。
2. **P5-1 的 Postgres 实现放哪个包** —— 决定 `isSecretHash` 要不要导出（§结论拍板项 1）。
   若放 `internal/token` 包内（同包同文件）⇒ 现状即可；若是**别的包** ⇒ 必须导出或复制。
3. **`Store.Create` 对零值 `CreatedAt` 的期望** —— 契约留白（§B-7）：是也拒（`ErrInvalidTime`），
   还是允许（现状：允许，且两实现读回一致）？这一条建议在 P5-1 之前钉死。
4. **实施者的顾虑 C3**（SQLite 侧错误文本里带**列名** `access_token.id`）——
   需拍板「错误文本里连列名都不许出现」是否算硬要求。我在 §C.4 实测：**不含任何值**，只有列名 ⇒ 我判为可接受。

---

## F. 我实际跑过的验证命令与输出

> 全部在 `D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates` 跑（**只读**）；
> 探针与反向变异副本在**仓库外** `D:/tmp/p45-f1r/`（含 `repo/` 副本 + `mutate.py`），**跑完即删**；
> **本次复评未改任何仓库文件（除本报告）、未提交、未 `git add`**。

```text
# 1) 提交与越权核查
$ git log --oneline -8
9807adf docs(plan,orchestration): P4-5 修复轮 1 交回 —— 协调方独立验收通过,订正两处变异措辞
8f73172 docs(report): 追加 P4-5 Task 1 修复轮 1 的实施报告
f0ae6c5 fix(token): 把存储契约的边界补齐 —— 零值时刻/冲突语义/哈希校验/时间口径
0ce9af8 docs(plan,orchestration): P4-5 Task 1 评审交回 → 先订正方案,再进修复轮 1
05ca98a docs(orchestration): P4-5 Task 1 实施交回,转评审
2d3e054 docs(report): P4-5 Task 1 实施报告(internal/token 领域层)
73a13a4 feat(token): 访问令牌的领域层 —— 本体/存储契约/两个存储实现/服务面

$ git show --stat --oneline f0ae6c5
 internal/token/memory.go     | 23 +++++++++--
 internal/token/sqlite.go     | 74 ++++++++++++++++++++++++++---------
 internal/token/token.go      | 86 ++++++++++++++++++++++++++++++++++++++--
 internal/token/token_test.go | 94 ++++++++++++++++++++++++++++++++++++++++++--
 4 files changed, 248 insertions(+), 29 deletions(-)

$ git status --short
(空 —— 工作树干净；本复评只写了这一个报告文件)

# 2) 与订正后方案的参考实现逐字比对（我自己抽 brief §三 的 4 个 go 代码块）
token.go     MATCH  6238
memory.go    MATCH  2332
sqlite.go    MATCH  5667
token_test.go MATCH 8175
⇒ 4/4 归一化行尾后 byte-for-byte 相同

# 3) 索引版 md5（与实施报告 §四 声称的四个完全一致 ⇒ 变异跑在提交出去的那份代码上）
bc6ebea7ae4f2ba77c8e909f2db08357 *token.go
47188f59cf270ce0e08b31365c6be064 *memory.go
f57abd4921d3cce637a09cf01dbcc4d5 *sqlite.go
973ebed615b72fbd328a93d7fc99c29d *token_test.go

# 4) build / vet / test（剥掉 OPENAI_*，全仓）
$ go build ./...   → BUILD_OK
$ go vet ./...     → VET_OK
$ go test ./... -count=1 → 25 个包全绿（internal/token 1.190s；internal/gateway 0.323s 无回归）

# 5) 索引版 gofmt
token.go / memory.go / sqlite.go / token_test.go → 4 个全部 clean（gofmt -d 无输出）

# 6) 死引用扫描
$ grep -rn "WithClock|token.Option|OpenSQLite" --include=*.go .
→ WithClock 只剩 internal/pool/sqlite（另一个包，其 now 是活的：sqlite.go:144 nowSec()）
→ token.OpenSQLite 的调用点只有 internal/token/token_test.go:92
→ internal/token 内已无 now 字段 / Option / WithClock

# 7) 仓库外探针（错误码 / 零值 / 凭据 / 两实现等价 / 并发）
撞 id    : code=1555 (0x613) "constraint failed: UNIQUE constraint failed: access_token.id (1555)"      isUniqueViolation=true
撞 hash  : code=2067 (0x813) "constraint failed: UNIQUE constraint failed: access_token.secret_hash (2067)" isUniqueViolation=true
NOT NULL : code=1299 (0x513) → isUniqueViolation=false   ← 不会被误判
CHECK    : code=275  (0x113) → isUniqueViolation=false   ← 不会被误判
表不存在 : code=1            → isUniqueViolation=false
normalizeTime(零值) → 仍是零值（== time.Time{}）；nullableTime(归一后零值) → nil
零值吊销 [mem]/[sqlite] → err=令牌时刻无效；读回 RevokedAt=0001-01-01… Revoked()=false
错误文本 12/12 不含 secret / 哈希 / id 的真实值（SQLite 侧只带列名）
两实现对拍 10/10 步错误类型完全一致
Service.Create 返回值 vs 读回值：mem/sqlite 均 Equal=true 且 ==true
Store 层（绕过 Service）带纳秒+非 UTC 的输入：两实现读回值完全相等（ns=0 loc=UTC）
并发：20 goroutine 建同一个 id → 成功 1 / ErrDuplicate 19 / 存储 1 条
零值 CreatedAt：mem 与 sqlite 读回都 == time.Time{}；SQLite 列里的原始值 = -62135596800

# 8) 反向变异（仓库外副本，跑完即删；每条跑完用 pristine 副本 cp 回 + md5 比对 + 还原后全绿）
N-E 删 SQLiteStore.Create 的哈希守卫              → 红（T45.26）
N-F 删 SQLiteStore.Revoke 的零值守卫              → 红（T45.27）
N-G 删 SQLiteStore.Create 的 isUniqueViolation 映射 → 红（T45.24）
N-A isSecretHash 只查长度（字符集空转）            → 绿（!! 没被钉住）
N-B isSecretHash 允许大写 hex                     → 绿（!! 没被钉住）
N-C 删 MemoryStore.Create 的 normalizeToken        → 绿（!! 没被钉住）
N-D 删 SQLiteStore.Create 的 normalizeToken        → 绿（!! 没被钉住）
N-H 删 MemoryStore.Revoke 的 normalizeTime         → 绿（!! 没被钉住）
N-M MemoryStore.Revoke 归一改成只 .UTC()（留纳秒） → 绿（!! 没被钉住）
N-I 删 Service.Revoke 的 normalizeTime             → 绿（!! 没被钉住）
N-J isUniqueViolation 只看主码 19                  → 绿（!! 没被钉住）
N-K 删 normalizeTime 的零值守卫                    → 绿（无害，零值截断后仍是零值）
RESTORE rc=0 GREEN（md5 与 pristine 一致）

# 9) 清理
D:/tmp/p45-f1r/（含 repo 副本 + mutate.py）→ 已整目录删除
```

---

## 附：结论摘要（给协调方看的一页）

1. **F-1 ~ F-8 全部修好且正确**（8/8 ✅），实现与订正后的方案**逐字一致**。
2. **实现层面无行为缺陷**：两个存储实现在 10 个操作上**错误语义完全等价**；
   `isUniqueViolation` 实测**不会**把 NOT NULL / CHECK 误判成 `ErrDuplicate`；
   错误文本 12/12 不含凭据；`Create` 返回值与读回值**完全相等**；并发建同 id 恰好 1 成功。
3. **7 条反向变异能骗过测试**，全部落在本轮新立的契约上 ⇒ 两条 Important：
   - **B-1**：`isUniqueViolation` 的**扩展码精确判定**没被钉住（简化成「只看主码 19」测试照样全绿）。
   - **B-2**：F-4 的「**两个存储实现在写入前归一**」没被钉住（存储层的归一被 Service 层的归一**遮住了**）。
   ⇒ 建议**在派发 P5-1 之前**补掉这两条用例（补测试即可，**不用改实现** —— 我探针里已经写好并验证当前实现能通过）。
4. 另有 5 条 Minor：T45.27 的 `live.Revoked()` 恒真、`isSecretHash` 的「小写/字符集」没钉住、
   `normalizeTime` 零值守卫的注释因果说重了、`ErrDuplicate` 的 `==`/文本两实现不一致（需拍板）、
   零值 `CreatedAt` 在 SQLite 里写成 -62135596800（观察项）。
5. **需要拍板 2 条**：① `isSecretHash` 要不要导出（`token.IsSecretHash`）—— 取决于 P5-1 的 Postgres 实现放哪个包；
   ② `ErrDuplicate` 的错误身份/文本要不要两实现统一（还是明确写「只用 `errors.Is`」）。
