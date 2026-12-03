# P4-5 Task 1 · 评审报告

> **评审者**：Claude Code（Task 1 评审者）
> **日期**：2026-12-03
> **工作树**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
> **被审对象**：提交 `73a13a4`（代码，5 个 `internal/token/` 文件）+ `2d3e054`（实施报告）
> **评审输入**：brief（`.superpowers/sdd/2026-12-03-p4-5-access-token/task-1-brief.md`）、
> 实施报告（`docs/orchestration/reports/P4-5-task1-report.md`）、diff 包（`review-package-task1.md`）、
> 卡片 `docs/orchestration/tasks/P4-5.md`（含执行细则 = 完整技术方案）
> **评审方式**：只读。未改任何代码/文档/卡片，未提交；探针放在仓库外（`D:/tmp/p45-review/`），跑完已删。

---

## 结论

- **规格符合性：✅ 通过**（无 ❌；有 3 条 Important 属「方案的参考实现本身就有的缺口」，需人工拍板，见 §E）
- **质量：✅ 通过**（可交付；有 3 条 Important + 10 条 Minor，建议进修复循环/记入 deferred-minors）
- **Critical：0 条 / Important：3 条 / Minor：10 条**
- **需要人工拍板的问题：3 条**
  1. `Store.Revoke(ctx, id, 零值时间)` **返回 nil 但令牌没有真的被吊销**（两个实现都如此）——
     是修实现（零值 ⇒ 当作"未指定"或直接报错），还是修接口（`Revoke` 不收时间，由存储自己取时钟）？**需拍板。**
  2. `Store.Create` 的「撞 id / 撞 secret_hash 返回错误」**契约没有任何用例钉住**，且两个实现的错误语义不一致
     （内存 = 每次新建的普通 error；SQLite = 包装的驱动错误）⇒ 要不要引入 sentinel（如 `ErrDuplicate`）统一？**需拍板。**
  3. 存储层**不校验 `SecretHash` 确实是哈希** ⇒ `Store.Create` 可以直接落明文（L4 的保证只由 `Service.Create` 单点维持）。
     是接受「服务层负责、存储层不校验」，还是让存储层也拒收非哈希？**需拍板**（P5-1 换 Postgres 时要照抄这个决定）。

**总评**：实现与方案参考实现**逐字一致**（我独立用脚本比对：归一化行尾后 5 个文件全部 byte-for-byte 相同），
全局约束（凭据不落文本、离线、纯 Go SQLite、gofmt、提交规范、只许新建 5 个文件）**全部守住**，
T45.1~T45.12 与六条变异的证据链成立（我核对了报告里的索引版 md5 与 `git show :file` 的 md5 **完全一致**
⇒ 变异确实跑在提交出去的那份代码上）。
问题集中在**存储契约的边界**上（零值时间、冲突错误语义、哈希校验），不是安全漏洞，也不影响本卡的验收结论。

---

## A. 规格符合性（逐条 ✅/❌ + 依据）

### A.0 全局约束

| # | 约束 | 结论 | 依据 |
|---|---|---|---|
| 1 | 真实凭据只走环境变量 / 命令行参数；代码/测试/文档/提交里不出现真实凭据 | ✅ | `internal/token/` 全文只有占位值（`给测试用` / `批量` / `tok_0000000000000000`）；`grep -rn "chatgpt.com\|openai.com\|@gmail\|http"` 命中 0；提交信息无凭据 |
| 2 | 测试全部离线，不访问真实域名 | ✅ | `internal/token` 的测试不发起任何网络请求（纯内存 + 本地 SQLite）；`internal/token/` 里无任何 URL |
| 3 | 不实现手机短信验证码 | ✅ | 无相关代码（不适用） |
| 4 | 临时辅助工具用完即删、不提交 | ✅ | `git show --stat 73a13a4` = 5 files changed，全在 `internal/token/`；`git status --short` 干净 |
| 5 | `core.autocrlf=true`；只在 `gofmt -d` 有真实差异时才 `gofmt -w` | ✅ | 我重跑索引版 `gofmt -d`：4 个 .go 文件全为空输出（干净）；未对全仓库动行尾 |
| 6 | 注释与文档用中文、标识符英文、注释说「为什么」 | ✅ | 如 `token.go:76-86`（为什么用 `crypto/rand`）、`token.go:98-106`（为什么 SHA-256 而非慢哈希）、`sqlite.go:128-129`（为什么只在 `revoked_at IS NULL` 时写） |
| 7 | **错误信息里不回显凭据**（secret / 哈希 / token id 一律不进错误文本与日志） | ✅ | 全部 sentinel 与包装错误文本均不含值（`token.go:37/39`、`memory.go:36/39`、`sqlite.go:57/69/88/101/112/133/137/144`）；**探针实测**：制造「撞 id / 撞 hash / 查不存在 / 吊销不存在」四类错误后逐条断言**错误文本里不出现 secret / 哈希 / id 的真实值** —— 通过。驱动原文只含列名（`UNIQUE constraint failed: access_token.id`），**不含值**。本包无任何 `log` 输出 |
| 8 | 完工前 `go build ./... && go vet ./... && go test ./... -count=1` 全绿 | ✅ | 我独立重跑：BUILD_OK / VET_OK / 25 个包全绿（含新增 `internal/token` 1.143s） |
| 9 | 测试前剥掉 `OPENAI_*` 环境变量 | ✅ | 当前环境 `env | grep -i openai` 无输出；我仍显式 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID` 跑的全部测试 |
| 10 | 提交信息末尾带 `Co-Authored-By`；提交用显式路径，绝不 `git add -A` | ✅ | `git log -2 --format=%B`：`73a13a4` 与 `2d3e054` 均带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`；`--stat` 显示 5+1 个显式路径 |
| 11 | 只许新建那 5 个文件（+ 报告文件） | ✅ | `73a13a4`：5 个文件；`2d3e054`：1 个报告文件。无越权 |
| 12 | `internal/gateway/**` 一个字都不许碰 | ✅ | `git show --stat 73a13a4` 无 `internal/gateway/` 路径 |
| 13 | 不许改卡片 / `status.json` / `README.md` / `logs/**` / `go.mod` / `go.sum` | ✅ | 两个提交都不含这些路径；`go.mod` 里 `modernc.org/sqlite v1.38.2` 本来就在，未改 |
| 14 | 卡片状态由协调方改 | ✅ | `73a13a4` / `2d3e054` 未含 `docs/orchestration/tasks/P4-5.md`；改卡片的是协调方自己的 `05ca98a` |
| 15 | 本卡范围：**无网关接线、无创建令牌的运维入口** | ✅ | 本卡只交付库级 API（`Service.Create/Revoke/List/Resolve`），没有 HTTP/CLI 入口，符合 L20 |

### A.1 关键决策逐条

| 决策 | 结论 | 依据 |
|---|---|---|
| **L1** 令牌是「id + secret」两个值 | ✅ | `token.go:45-56`（`Token{ID,Name,SecretHash,CreatedAt,RevokedAt}`，**结构体里没有明文 secret 字段**）；`token.go:128-147` `Service.Create` 返回 `(Token, string, error)` |
| **L2** id = `tok_` + 16 个小写 hex（不含斜杠、不像 IP） | ✅ | `token.go:24` `IDPrefix="tok_"`；`token.go:79-86` `crypto/rand` 取 8 字节 → `hex.EncodeToString` = 16 个小写 hex。**并且我核对了 P4-4 的白名单解析**（`internal/gateway/whitelist.go:202-231`）：条目含 `/` 才当网段、否则 `netip.ParseAddr` 成功才当 IP、**都不匹配才当精确身份** ⇒ `tok_xxx` 必然落到「精确身份」分支，两条义务**确实兑现**。用例：`token_test.go` `TestIDFormat` |
| **L3** secret = 32 字节 `crypto/rand` → base64url 无 padding（43 字符） | ✅ | `token.go:90-97`（`base64.RawURLEncoding`）；`token.go:30` `secretBytes=32`；用例 `TestSecretFormat`（长度 43、无 `=+/`、50 次不重复） |
| **L4** 只存 SHA-256 哈希；明文只在创建那一刻返回一次 | ✅（服务层）／⚠️（存储层，见 B-3） | `token.go:103-106` `HashSecret`（SHA-256 hex）；`token.go:128-147` 创建时算哈希落库、明文只作返回值；`Service` 没有任何「取回明文」的方法；`Resolve` 只按哈希查 |
| **L5** 用 SHA-256 而非慢哈希 | ✅ | `token.go:98-106`（注释写明理由：secret 是 256 位随机串 + 查表要确定性哈希）；`Store.GetByHash` 以哈希为索引（`schema.sql` `secret_hash UNIQUE`） |
| **L13** `Store` 接口里不出现实现专有类型 | ✅ | `token.go:65-74`：四个方法只出现 `context.Context` / `Token` / `string` / `time.Time` / `error`；**无 `*sql.DB`、无 `[]byte`、无 SQL 字符串** |
| **L14** 表 `access_token(id, name, secret_hash, created_at, revoked_at)`；时间列整数秒 | ✅ | `internal/token/schema.sql:8-14`：`id TEXT PRIMARY KEY` / `name TEXT NOT NULL` / `secret_hash TEXT NOT NULL UNIQUE` / `created_at INTEGER NOT NULL` / `revoked_at INTEGER`；写入用 `t.CreatedAt.Unix()`（`sqlite.go:83`）、读出用 `time.Unix(x,0).UTC()`（`sqlite.go:170/172`）⇒ **整数秒**。零值 `RevokedAt` ⇒ `nullableTime` 返回 `nil` ⇒ SQL `NULL`（`sqlite.go:178-183`），**不是 1970** |
| **L15** 吊销即时生效 / 重复吊销不改时刻 / 吊销不存在 ⇒ `ErrNotFound` | ✅（但有边界缺口，见 B-1） | 即时：`token.go:167-179` `Resolve` 查到后立刻判 `Revoked()` ⇒ `ErrRevoked`；重复不改时刻：内存 `memory.go:82-85` 显式判 `RevokedAt.IsZero()`，SQLite `sqlite.go:131` 用 `AND revoked_at IS NULL` 条件写；不存在 ⇒ `ErrNotFound`：内存 `memory.go:79-81`、SQLite `sqlite.go:139-148`（UPDATE 影响 0 行后再 COUNT）。**两个实现都满足** |
| **L16** `name` 仅标签、不参与鉴权、允许重复 | ✅ | `name` 只在 `Store.Create` 里落库（`sqlite.go:83`），`GetByHash` 不读它，鉴权只认 `secret_hash`；探针：同名创建两次均成功（`Create("")` 两次 err=nil） |

### A.2 用例与变异证据链

| 项 | 结论 | 依据 |
|---|---|---|
| T45.1~T45.12 逐条有用例 | ✅ | `token_test.go` 6 个测试函数；`go test ./internal/token/ -count=1 -v` 全 PASS |
| **T45.4~T45.10 两个实现共用同一套用例** | ✅ | `token_test.go` `TestStoreSuite` → `t.Run("内存实现")` / `t.Run("SQLite 实现")` → 同一个 `runStoreSuite(t, open)`；**没有**任何按实现分支的断言 |
| 六条变异（锚点命中=1、全红在断言失败、无编译失败/panic、还原后 md5 一致且全绿） | ✅ | 协调方已独立重跑；我**额外核对**了报告 §六 声称的「索引版 md5」与 `git show :internal/token/<file> | md5sum` 的实测值 **四个全部一致**（`a8e40863…` / `85098df0…` / `0be8283b…` / `d36d617c…`）⇒ **变异确实跑在提交出去的那份代码上** |
| 五个文件与方案参考实现逐字一致 | ✅ | 我独立用脚本抽取 brief §三/§4.2 的 5 个代码块（`go`/`sql` fenced block），归一化 CRLF→LF 后与磁盘文件逐字节比对：**5/5 MATCH** |

---

## B. 质量问题

> 严重度分档：Critical = 安全/数据正确性问题或规格被违反；Important = 真实缺陷（会出错、会误导、缺测试钉住关键行为）；
> Minor = 小瑕疵（措辞、风格、无用导出、命名）。

### B-1　【Important】`Store.Revoke` 传**零值时间** ⇒ 返回成功但令牌**没有被吊销**

- **文件:行号**：`internal/token/memory.go:75-89`（尤其 `memory.go:83-87`）；
  `internal/token/sqlite.go:127-151` + `sqlite.go:178-183`
- **问题**：`Revoke(ctx, id, at)` 直接把 `at` 当「吊销时刻」写下去。
  内存实现：`t.RevokedAt = at`（`memory.go:86`）——`at` 是零值 ⇒ `RevokedAt` 仍是零值 ⇒ `Token.Revoked()`（`token.go:59`）返回 **false**；
  SQLite 实现：`nullableTime(零值)` ⇒ `nil`（`sqlite.go:179-181`）⇒ `revoked_at` 被写成 `NULL` ⇒ 读回来仍是「没吊销」。
  **两处都返回 `nil`（成功）**。
- **探针实测**（仓库外副本）：
  ```
  [内存]   零值时间吊销: err=<nil>, RevokedAt=0001-01-01 00:00:00 +0000 UTC Revoked()=false
  [SQLite] 零值时间吊销: err=<nil>, RevokedAt=0001-01-01 00:00:00 +0000 UTC Revoked()=false
  ```
- **影响**：这是**安全语义**上的坑 —— 「吊销成功」但令牌仍然有效。
  当前唯一生产路径 `Service.Revoke`（`token.go:152-157`）传的是 `s.now()`，正常不会是零值，
  所以**当前不是活漏洞**；但 `Store` 是**导出接口**（P5-1 的 Postgres 实现要照抄它），任何直接调
  `SQLiteStore.Revoke` 的代码（或调用方传入零值时钟）都会拿到「假成功」。
  共享用例套件**完全没有覆盖**这个边界（用例表里没有对应条目）。
- **建议**：**需人工拍板**（见 §E-1）。可选修法：
  (a) `Store.Revoke` 的 `at` 为零值 ⇒ 返回一个明确错误（如 `ErrInvalidTime`），或
  (b) 存储层自己取时钟（那就得让 `now` 真正被用起来 ⇒ 顺带解决 B-4 的死代码 `WithClock`），或
  (c) 契约上写明「`at` 必须非零」并加一条共享用例钉住。

### B-2　【Important】`Store.Create` 的**冲突契约**既没有用例钉住，两个实现的错误语义还不一致

- **文件:行号**：`internal/token/token.go:66-67`（契约文字：「id 或 secret_hash 撞了返回错误」）；
  `internal/token/memory.go:35-40`；`internal/token/sqlite.go:80-89`
- **问题**：
  1. **无用例**：T45.1~T45.12 里**没有任何一条**覆盖「撞 id / 撞 secret_hash」；
     变异表里也没有对应变异点 ⇒ 这条契约**处于未钉住状态**。
  2. **两实现语义不一致**（探针实测）：
     ```
     [内存]   重复 id  的错误 = 令牌 id 已存在
     [内存]   重复 hash 的错误 = 令牌 secret 哈希已存在
     [SQLite] 重复 id  的错误 = 落令牌: constraint failed: UNIQUE constraint failed: access_token.id (1555)
     [SQLite] 重复 hash 的错误 = 落令牌: constraint failed: UNIQUE constraint failed: access_token.secret_hash (2067)
     ```
     内存实现每次 `errors.New` 一个**新实例**（`memory.go:36/39`）⇒ 调用方无法用 `errors.Is` 判别；
     SQLite 实现返回的是**包装的驱动错误** ⇒ 同样无法判别。
     ⇒ 调用方**分不清「已存在」与「数据库坏了」**，且**换实现就换语义**（正是 brief §4.1 强调要防的那件事）。
- **影响**：Service 路径上 id/secret 随机生成，碰撞几乎不会发生 ⇒ 当前无实际故障；
  但这是 `Store` 对外承诺的一部分，P5-1 换 Postgres 时没有可对照的基线，容易实现出第三种语义。
- **建议**：**需人工拍板**（见 §E-2）。建议加一个 sentinel（如 `ErrDuplicate`）并让两个实现都返回它，
  同时在共享用例里加一条「撞 id ⇒ `errors.Is(err, ErrDuplicate)`」。

### B-3　【Important】存储层**不校验 `SecretHash` 确实是哈希** ⇒ 「只存哈希」的保证只有单点

- **文件:行号**：`internal/token/token.go:128-147`（`Service.Create` 里算哈希）、
  `internal/token/memory.go:32-44`、`internal/token/sqlite.go:80-89`（存储层原样落库）
- **问题**：`Store.Create` 接受任意 `SecretHash` 字符串，**不检查它是不是 SHA-256 十六进制**。
  探针实测：直接给 `Store.Create` 传 `SecretHash: "THIS-IS-PLAINTEXT-NOT-A-HASH"`，
  **两个实现都收下了**，而且读回来的 `SecretHash` **就是那串明文**：
  ```
  [内存]   Store.Create(明文 hash) err=<nil>; 读回 SecretHash="THIS-IS-PLAINTEXT-NOT-A-HASH"
  [SQLite] Store.Create(明文 hash) err=<nil>; 读回 SecretHash="THIS-IS-PLAINTEXT-NOT-A-HASH"
  ```
- **影响**：L4「落库只存哈希」的保证**只由 `Service.Create` 一处维持**。
  将来任何绕过 `Service` 直接调 `Store.Create` 的代码（运维入口、P5-1 的 Postgres 实现、未来的批量导入）
  都可能把明文写进库，而且**没有任何测试会发现**（T45.5 走的是 Service 路径）。
  这属于**纵深防御缺口**，不是当前的漏洞 —— 但既然本卡的令牌就是凭据，值得记一笔。
- **建议**：**需人工拍板**（见 §E-3）。要么存储层拒收非 64 位小写 hex，要么在 `Store.Create` 的注释里
  写死「调用方必须传哈希」，并在共享用例里钉一条。

### B-4　【Minor】`SQLiteStore.now` 字段与 `WithClock` 是**死代码**

- **文件:行号**：`internal/token/sqlite.go:34-38`（`now func() time.Time` 字段）、
  `internal/token/sqlite.go:43-48`（`Option` / `WithClock`）、`internal/token/sqlite.go:66`（`now: time.Now`）
- **问题**：`now` 字段**被赋值但从未被读取**（四个方法一个都不用它 —— 吊销时刻由调用方经
  `Store.Revoke(ctx, id, at)` 传入）⇒ `WithClock` 这个**导出符号是空操作**，
  注释却写着「供测试确定性地控制吊销时刻」，容易被误读成「它能控制吊销时刻」。
- **影响**：功能无影响；但对外暴露了一个**看起来能用、实际无效**的 API。
- **建议**：删掉 `now` / `Option` / `WithClock`，或让 `Revoke` 真的用上它（与 B-1 的修法 (b) 天然合并）。
  ⚠️ **方案规定**：参考实现就是这样，实施者逐字照抄并已在报告 C2 如实登记 —— **不因「方案规定」而降级或忽略**。

### B-5　【Minor】两个存储实现的**吊销时刻精度不同**，共享用例测不出来

- **文件:行号**：`internal/token/memory.go:86`（`t.RevokedAt = at`，保留纳秒）vs
  `internal/token/sqlite.go:131`（`at.Unix()`，截断到秒）
- **问题**：同一次 `Revoke(at)`：内存实现存 `2026-12-03 10:30:45.999999999`，SQLite 存 `2026-12-03 10:30:45`。
  探针实测：
  ```
  内存实现 吊销时刻落库后 = 2026-12-03 10:30:45.999999999 +0000 UTC (纳秒=999999999)
  ```
  共享用例之所以测不出，是因为 `fixedNow`（`token_test.go:12`）**恰好是整秒** ⇒ 纳秒差异被掩盖。
- **影响**：测试替身与真实实现不等价 —— 「内存里过、SQLite 里不过」的那类 bug 会被这套用例放过。
  L14 规定「时间列一律整数秒」，所以 **SQLite 侧是对的，内存侧是宽的**。
- **建议**：内存实现也存 `at.Unix()` 语义（截断到秒），或在共享用例里把时钟换成**带纳秒**的值。

### B-6　【Minor】`Service.Create` 返回的 `Token` 与**持久化后读回的** `Token` 不相等

- **文件:行号**：`internal/token/token.go:128-147`（返回 `tok`，`CreatedAt: s.now()` 原值）vs
  `internal/token/sqlite.go:170/172`（读回 `time.Unix(x,0).UTC()`）
- **问题**：探针实测（时钟 = `2026-12-03 10:30:45.123456789 +0800`）：
  ```
  [SQLite] Create 返回 CreatedAt = 2026-12-03 10:30:45.123456789 +0800 CST
  [SQLite] List  返回 CreatedAt = 2026-12-03 02:30:45 +0000 UTC
  [SQLite] Equal = false, Unix 相等 = true
  ```
  同一张令牌，创建返回值与读回值 `Equal()` 为 **false**（纳秒 + 时区都不同；秒数相同）。
  内存实现则原样保留 ⇒ 与 SQLite 不一致。
- **影响**：调用方若把 `Create` 返回的 `Token` 拿去和 `List/GetByHash` 的结果比对（或把两者混着记到用量表里），
  会看到「同一张令牌时间对不上」。当前无人这么用 ⇒ 影响小。
- **建议**：要么 `Service.Create` 返回**从存储读回**的令牌，要么统一时间口径（都 UTC 整秒）。

### B-7　【Minor】T45.5 的「字段含明文」检查对 `SecretHash` 字段**近乎恒真**

- **文件:行号**：`internal/token/token_test.go:144-146`（`for _, f := range []string{ID, Name, SecretHash} { strings.Contains(f, secret) }`）
- **问题**：`SecretHash` 是 64 位十六进制，`secret` 是 43 位 base64url；
  一个 43 位的 base64url 串出现在 64 位 hex 串里的概率约为 0 ⇒ 这一项检查**几乎不可能失败**。
  真正钉住「只存哈希」的是 T45.4 的 `tok.SecretHash == secret`（`token_test.go:123-125`）。
- **影响**：断言不到位（但不是恒真断言 —— 它仍能钉住 `Name`/`ID` 字段藏明文的场景，M12 变异正是靠它红的）。
- **建议**：把 `SecretHash` 从「含明文」这一列里拿出来，改成「`SecretHash` 必须是 64 位小写 hex 且 `!= secret`」。

### B-8　【Minor】`MemoryStore` 缺**编译期接口断言**

- **文件:行号**：`internal/token/sqlite.go:40`（`var _ Store = (*SQLiteStore)(nil)` 有）
  vs `internal/token/memory.go:15-21`（`MemoryStore` **没有**对应断言）
- **问题**：两个实现的「我确实满足 `Store`」保障不对称。内存实现目前只是**间接**被验证
  （`token_test.go` 的 `runStoreSuite(t, func(t *testing.T) Store { return NewMemoryStore() })` 让编译器验了一次）。
- **建议**：补一行 `var _ Store = (*MemoryStore)(nil)`。⚠️ 方案规定：参考实现就是没有这行。

### B-9　【Minor】内存实现**完全忽略 `ctx`**（取消不生效），与 SQLite 不一致

- **文件:行号**：`internal/token/memory.go:32/47/58/75`（四个方法的 `ctx` 参数都未使用）
  vs `internal/token/sqlite.go:81/92/106/130`（用 `ExecContext` / `QueryContext` / `QueryRowContext`，**会**响应取消）
- **问题**：SQLite 侧在 ctx 取消后会返回 `context.Canceled`，内存侧照常成功 ⇒
  「同一套用例」在取消语义上不等价（当前无用例涉及）。
- **建议**：要么内存实现也检查 `ctx.Err()`，要么在 `Store` 契约里写明「实现可以忽略 ctx」。

### B-10　【Minor】`OpenSQLite(":memory:")` 的正确性**依赖 `SetMaxOpenConns(1)`**，注释没点明

- **文件:行号**：`internal/token/sqlite.go:53-73`（尤其 `sqlite.go:62` 的 `db.SetMaxOpenConns(1)`）
- **问题**：SQLite 的 `:memory:` 是**每连接一个独立库**；`SetMaxOpenConns(1)` 是唯一让多连接不分裂成多个库、
  多语句不看见「空库」的保障。将来若有人调高连接数、或引入连接回收策略，测试会**诡异地**变成空库。
- **建议**：在 `SetMaxOpenConns(1)` 旁补一句「⚠️ `:memory:` 每连接一个独立库 ⇒ 连接数必须压到 1」。

### B-11　【Minor】`DefaultDSN` 用**相对路径**，会在当前工作目录落库文件

- **文件:行号**：`internal/token/sqlite.go:31`（`file:tokens.db?...`）
- **问题**：`OpenSQLite("")` 会在**进程当前工作目录**创建 `tokens.db`（含哈希）。运维若随手调用，
  容易在意外目录留下凭据库文件（也容易和 P5-1 的多节点语义混淆）。
- **建议**：注释里点明「相对路径 ⇒ 落在当前工作目录」，或让默认路径挂在配置项上。

### B-12　【Minor】`Token` 结构带 `SecretHash` ⇒ `%+v` 打印整个 `Token` 会带出哈希

- **文件:行号**：`internal/token/token.go:45-56`（导出字段 `SecretHash`）
- **问题**：方案本身要求结构体里有这个字段（L1/L14），
  但下游（Task 2 的网关、未来的运维入口）若 `log.Printf("%+v", tok)` 就会把哈希写进日志，
  而约束明写「日志里也不记 secret 与哈希」。
- **建议**：在 `Token.SecretHash` 的字段注释上补一句「⚠️ 不要整体打印 `Token`（会带出哈希）」，
  并把它写进 Task 2 的义务清单。

### B-13　【Minor】实施报告的**顾虑条数自述不准**

- **文件:行号**：`docs/orchestration/reports/P4-5-task1-report.md:9`（「有 3 条……观察项」）与
  同文件 §八 的开头（「三条都……」）vs 实际列出的 **C1~C5 共 5 条**
- **问题**：报告自述少报（3 vs 5）。内容本身是如实登记的（C2/C3 两条确实是新发现的问题），只是计数写错。
- **建议**：改成 5 条。

### B.14　并发安全（未发现问题）

- `MemoryStore` 的 `Create`/`Revoke` 用写锁、`GetByHash`/`List` 用读锁（`memory.go:33-34/48-49/59/76-77`），
  `List` 在**排序前**释放读锁、只对快照排序 ⇒ 无竞态。
  探针跑了 20 goroutine × 20 轮「建/解析/列/吊销」并发，**未报 race、未报错**。
  ⚠️ 注意：我的探针只跑了普通 `go test`（未加 `-race`），**未**用 race detector 复验
  （见 §C）—— 结论仅到「逻辑上锁用对了 + 并发运行无异常」这一层。

### B.15　YAGNI / 范围（未发现问题）

- 本卡只交付「令牌本体 + 存储契约 + 两个存储实现 + 服务面」，**没有**网关接线、
  **没有**创建令牌的运维入口、**没有**过期时间（`expires_at`）、**没有**令牌与账号池的绑定
  ⇒ 全部符合 L20 与方案「明确不做的事」清单。
- 唯一的 YAGNI 味道是 B-4 的 `now` / `WithClock` / `Option`。

---

## C. 无法从 diff 判定的项（⚠️ 需要协调方确认）

1. **六条变异的「假红」判定**：我核对了报告 §六 的**锚点命中次数、还原后 md5 与索引版 md5 一致**
   （这三条都自洽且与提交内容对得上），但**没有独立重跑**六条变异（协调方已独立重跑过，我采信其结论）。
   ⚠️ 唯一的独立疑点已由实施者如实登记并经我复核为**真红**：P45-M11 的实际红点是
   **T45.11（`令牌 id 已存在`）+ T45.10（用例里的「不存在的 id」恰好就是固定 id `tok_0000000000000000`）**，
   与 brief §五 预判的措辞不同，但仍是**断言失败**（非编译失败/非 panic）⇒ 证据链成立。
2. **`docs/orchestration/logs/2026-12-03.md` 在开工前就处于 modified 状态**：实施者如此自述，
   从 diff **无法判定**（该文件不在任何提交里，且当前工作区已干净）⇒ 请协调方确认它确实是协调方自己写的。
3. **变异副本 `D:/tmp/p45-mut/` 是否已删**：实施者声明已整目录删除，我**无法从 diff 判定**
   （该目录现在确实不存在，只能证明「现在没有」，不能证明「当时删了」）。
4. **`-race` 检测**：本卡与我的探针都**没有**跑过 `go test -race`。考虑到 `MemoryStore` 是并发数据结构，
   建议协调方在收尾时补跑一次 `go test -race ./internal/token/ -count=1`（我在 §D 里未跑，理由见 B.14）。
5. **`Store` 接口的**最终形态**：若协调方采纳 B-1/B-2/B-3 的修法，`Store` 的签名会变
   （例如 `Revoke` 不再收 `at`、或新增 `ErrDuplicate`）⇒ **会影响 P5-1 的 Postgres 实现**，
   建议在拍板后再派发 P5-1。

---

## D. 我实际跑过的验证命令与输出

> 全部在 `D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates` 跑；
> 测试一律剥掉 `OPENAI_*`；探针副本在 `D:/tmp/p45-review/repo`（仓库外），**跑完已删**；
> **本评审未改任何仓库文件、未提交**。

```text
# 1) 提交与越权核查
$ git log --oneline -6
05ca98a docs(orchestration): P4-5 Task 1 实施交回,转评审
2d3e054 docs(report): P4-5 Task 1 实施报告(internal/token 领域层)
73a13a4 feat(token): 访问令牌的领域层 —— 本体/存储契约/两个存储实现/服务面
2d78eff docs(orchestration): P4-5 派发 Task 1(internal/token 包)
238c92b docs(plan): P4-5 访问 token 创建与绑定的技术方案 —— 令牌本体 + 网关接线

$ git show --stat --oneline 73a13a4
 internal/token/memory.go     |  89 +++++++++
 internal/token/schema.sql    |  15 +++
 internal/token/sqlite.go     | 183 ++++++++++++++++++++++++++
 internal/token/token.go      | 179 +++++++++++++++++++++++++++++++++
 internal/token/token_test.go | 229 +++++++++++++++++++++++++++++++++++++
 5 files changed, 695 insertions(+)

$ git show --stat --oneline 2d3e054
 docs/orchestration/reports/P4-5-task1-report.md | 495 ++++++++++++++++++++++++
 1 file changed, 495 insertions(+)

$ git log -2 --format='%B'      # 两个提交都带 Co-Authored-By: Claude Code <noreply@anthropic.com>
$ git status --short            # 空（工作区干净）

# 2) 与 brief 参考实现逐字比对（我自写脚本，抽 brief 的 5 个 fenced code block）
token.go go MATCH
memory.go go MATCH
sqlite.go go MATCH
schema.sql sql MATCH
token_test.go go MATCH
⇒ 5/5 归一化行尾后 byte-for-byte 相同

# 3) 索引版 md5（与实施报告 §六 声称的四个 md5 完全一致 ⇒ 变异跑在提交出去的那份代码上）
a8e408638c051e4fca338d75e702bbf0 *token.go
85098df0f0fba2d82ff743f8b5eb098a *memory.go
0be8283ba3d306a0fd759d814ac047b9 *sqlite.go
d36d617cd268011d25b70f1d307be451 *token_test.go

# 4) build / vet / test（剥掉 OPENAI_*）
$ env | grep -i openai        → (none)
$ go build ./...               → BUILD_OK
$ go vet ./...                 → VET_OK
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
ok  gptrgtry/internal/token  1.143s   （其余 24 个包全绿，无回归）

# 5) token 包逐条用例
$ go test ./internal/token/ -count=1 -v
--- PASS: TestIDFormat / TestSecretFormat / TestHashSecret
--- PASS: TestStoreSuite（内存实现 / SQLite 实现 两个子测试各跑一遍同一套用例）
--- PASS: TestServiceCreateIsUnique / TestServiceNeedsStore
ok  	gptrgtry/internal/token	1.718s

# 6) 索引版 gofmt
internal/token/token.go: clean      internal/token/memory.go: clean
internal/token/sqlite.go: clean     internal/token/token_test.go: clean

# 7) 纯 Go 驱动（无 cgo）
$ grep -n "sqlite" go.mod          → modernc.org/sqlite v1.38.2（无 mattn/go-sqlite3）
$ CGO_ENABLED=0 go build ./internal/token/   → CGO_ENABLED=0 build OK

# 8) 凭据/域名扫描
$ grep -rn "chatgpt.com\|openai.com\|@gmail\|@qq\|http://\|https://" internal/token/
→ (no domains/urls in internal/token)

# 9) P4-4 白名单解析复核（L2 的两条义务确实兑现）
internal/gateway/whitelist.go:202-231：含 "/" 才当网段 → netip.ParseAddr 成功才当 IP
→ 都不匹配才当「精确身份」⇒ "tok_xxx" 必然落进精确身份分支

# 10) 仓库外探针（D:/tmp/p45-review/repo，跑完已删）
[错误文本不含凭据]  断言错误文本里不出现 secret / 哈希 / id 的真实值 → PASS
[重复 id] 内存 = 令牌 id 已存在   | SQLite = 落令牌: constraint failed: UNIQUE constraint failed: access_token.id (1555)
[重复 hash] 内存 = 令牌 secret 哈希已存在 | SQLite = ... access_token.secret_hash (2067)   ← 错误类型不一致
[零值时间吊销] 内存/SQLite 均 err=<nil> 且 Revoked()=false   ← B-1
[Create/List 往返] SQLite: Equal=false, Unix 相等=true（ns + 时区差异）  ← B-6
[内存 Revoke 精度] 2026-12-03 10:30:45.999999999 (ns=999999999) vs SQLite 截断到秒  ← B-5
[Store.Create 塞明文 hash] 两个实现都收下并读回明文                ← B-3
[并发] 20 goroutine × 20 轮 建/解析/列/吊销 → 无报错、无数据竞争症状（未用 -race）
[边界] Revoke("")=ErrNotFound；Resolve("")=ErrNotFound；同名 Create 两次均成功（L16 允许重复）
```

---

## E. 需要人工拍板的问题（3 条）

| # | 问题 | 背景 | 拍板点 |
|---|---|---|---|
| **E-1** | `Store.Revoke(ctx, id, 零值时间)` 返回成功但**令牌没被吊销**（B-1） | 方案参考实现如此；`Service.Revoke` 正常路径不会触发，但 `Store` 是导出接口，P5-1 会照抄 | 修法三选一：(a) 零值时间 ⇒ 报错；(b) 存储自己取时钟（顺带激活 `now`/`WithClock`）；(c) 契约写明「`at` 必须非零」+ 加用例 |
| **E-2** | `Store.Create` 的冲突契约**无用例**且**两实现错误语义不一致**（B-2） | 方案 §五 用例表没有这一条；两个实现各自用自己的错误风格 | 要不要引入 sentinel（如 `ErrDuplicate`）并补共享用例？P5-1 的 Postgres 实现要不要照抄这个决定？ |
| **E-3** | 存储层**不校验 `SecretHash` 是哈希** ⇒ 明文可落库（B-3） | 方案参考实现如此；L4 的保证目前只在 `Service.Create` 一处 | 接受「服务层负责」并写进契约注释，还是让存储层拒收非 64 位小写 hex？ |

> 三条都不影响本卡的验收结论（规格符合、build/vet/test 全绿、六条变异真红、无越权），
> 但**建议在派发 P5-1（共享存储）之前拍完**，否则 Postgres 实现会把这些歧义原样复制一遍。
