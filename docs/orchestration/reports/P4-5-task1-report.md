# P4-5 · Task 1 实施报告 —— `internal/token` 包（令牌本体 + 存储）

> **执行者**：Claude Code（Task 1 实施者）
> **日期**：2026-12-03
> **工作树**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
> **分支**：`worktree-feature+p2-imgapi-fingerprint-templates`
> **开工 HEAD**：`238c92b539c822023f7b4920854623adc7fd5f72`
> **代码提交**：`73a13a48d688841df371e192e6bc61a1212994ee`（`feat(token): 访问令牌的领域层 ……`）
> **状态**：**DONE**（见 §七「顾虑清单」—— 有 3 条**不影响本卡验收**的观察项，已如实列出待协调方拍板）

---

## 一、改了什么

### 1.1 新建文件（本卡只许新建这 5 个 + 本报告，逐个符合）

| 文件 | 行数 | 内容 |
|---|---|---|
| `internal/token/token.go` | 179 | 令牌本体：`Token` / `Revoked()`、`IDPrefix`、`NewID` / `NewSecret` / `HashSecret`、`Store` 接口、`Service`（`Create` / `Revoke` / `List` / `Resolve`）、sentinel `ErrNotFound` / `ErrRevoked` |
| `internal/token/memory.go` | 89 | `MemoryStore`（`Create` / `GetByHash` / `List` / `Revoke`），RWMutex + 两个 map |
| `internal/token/sqlite.go` | 183 | `SQLiteStore`（同上四个方法）+ `OpenSQLite` / `WithClock` / `Option` / `DefaultDSN` + `scanToken` / `nullableTime` + `//go:embed schema.sql` |
| `internal/token/schema.sql` | 15 | 表 `access_token(id PK, name, secret_hash UNIQUE, created_at, revoked_at)`，时间列一律整数秒 |
| `internal/token/token_test.go` | 229 | T45.1~T45.12（`TestIDFormat` / `TestSecretFormat` / `TestHashSecret` / `TestStoreSuite`（两个实现共用）/ `TestServiceCreateIsUnique` / `TestServiceNeedsStore`） |

### 1.2 **逐字照抄**的说明

- `internal/token/token.go`、`memory.go`、`sqlite.go`、`schema.sql`、`token_test.go` **全部照抄** brief §三 / §四 的参考实现全文
  —— **未改任何变量名、函数签名、注释、结构体字段**。
- ⚠️ **唯一一处必要的技术性微调**（已在此登记，请协调方过目）：
  **P45-M11 的变异实现**（在仓库外的副本上打，不在提交里）把 `NewID` 整函数换成「固定返回 `tok_0000000000000000`」时，
  若**照字面**替换，`crypto/rand` 导入会变成未使用 ⇒ **编译失败 = 假红**（brief §五 的硬约束）。
  ⇒ 变异体保留 `b := make([]byte, idBytes)` 与 `rand.Read(b)` 两行、只把返回值换成固定值
  （多了 `_ = b`），**行为与「整函数固定返回」完全等价**，且保证红在**断言失败**上。
  **提交的实现代码本身没有被改过。**

### 1.3 **没有**碰的东西（逐条自查）

- `internal/gateway/**` —— **一个字都没碰**（Task 2 的活）。
  验证：`git show --stat 73a13a4` 只列出 `internal/token/` 下 5 个文件。
- `docs/orchestration/tasks/P4-5.md`（状态字段由协调方改）、`docs/orchestration/status.json`、
  `docs/orchestration/README.md`、`docs/orchestration/logs/**` —— **未改**。
  ⚠️ 注：`docs/orchestration/logs/2026-12-03.md` 在我开工**之前**工作区里就已是 modified 状态（协调方写的），
  我**没有** add 它、也**没有**改它。
- `go.mod` / `go.sum` —— **未改**（`modernc.org/sqlite v1.38.2` 本来就在依赖里）。
- 没有新建任何 `cmd/` 入口、没有临时辅助工具留在仓库里（变异脚本在 `D:/tmp/`，已删）。

---

## 二、T45.1~T45.12 逐条

| 编号 | 讲什么 | 在哪儿 | 状态 | 钉住什么 | 破了会红在哪 |
|---|---|---|---|---|---|
| T45.1 | 令牌 id 形如 `tok_` + 16 个小写 hex，不含斜杠、不像 IP | `token_test.go`:`TestIDFormat` | ✅ 通过 | L2（兑现 P4-4 的两条义务） | 前缀/长度/字符集断言失败 |
| T45.2 | secret 是 43 字符 base64url（无 `=` `+` `/`），每次都不一样 | `token_test.go`:`TestSecretFormat` | ✅ 通过 | L3 | 长度/字符集/重复断言失败 |
| T45.3 | 哈希是 64 位十六进制，不等于明文，且稳定 | `token_test.go`:`TestHashSecret` | ✅ 通过 | L5 | 「哈希等于明文」断言失败 |
| T45.4 | 创建返回明文 secret，存储里只有哈希 | `token_test.go`:`TestStoreSuite` | ✅ 通过（两个实现各一遍） | L1/L4 | 「令牌里存的是明文」断言失败 |
| T45.5 | 存储里**任何字段**都不含明文 secret | `token_test.go`:`TestStoreSuite` | ✅ 通过（两个实现各一遍） | L4 | 字段含明文 ⇒ 失败 |
| T45.6 | 按明文解析 ⇒ 得到**同一个 id** | `token_test.go`:`TestStoreSuite` | ✅ 通过（两个实现各一遍） | L1 | id 对不上 ⇒ 失败 |
| T45.7 | 错的 secret / 空 secret ⇒ `ErrNotFound` | `token_test.go`:`TestStoreSuite` | ✅ 通过（两个实现各一遍） | L4 | 错误类型断言失败 |
| T45.8 | **吊销后立刻失效** ⇒ `ErrRevoked` | `token_test.go`:`TestStoreSuite` | ✅ 通过（两个实现各一遍） | L15 | 错误类型断言失败 |
| T45.9 | **重复吊销不改吊销时刻**（两次吊销在不同时刻） | `token_test.go`:`TestStoreSuite` | ✅ 通过（两个实现各一遍） | L15 | 时刻变了 ⇒ 失败 |
| T45.10 | 吊销不存在的 id ⇒ `ErrNotFound` | `token_test.go`:`TestStoreSuite` | ✅ 通过（两个实现各一遍） | L15 | 错误类型断言失败 |
| T45.11 | 多次创建的 id 与 secret 互不相同 | `token_test.go`:`TestServiceCreateIsUnique` | ✅ 通过 | L2/L3 | 重复断言失败 |
| T45.12 | 没有存储 ⇒ 造不出服务 | `token_test.go`:`TestServiceNeedsStore` | ✅ 通过 | L13 | 造出了服务 ⇒ 失败 |

### 2.1 逐条测试的真实输出（`go test ./internal/token/ -count=1 -v`）

```
=== RUN   TestIDFormat
--- PASS: TestIDFormat (0.00s)
=== RUN   TestSecretFormat
--- PASS: TestSecretFormat (0.00s)
=== RUN   TestHashSecret
--- PASS: TestHashSecret (0.00s)
=== RUN   TestStoreSuite
=== RUN   TestStoreSuite/内存实现
=== RUN   TestStoreSuite/SQLite_实现
--- PASS: TestStoreSuite (0.00s)
    --- PASS: TestStoreSuite/内存实现 (0.00s)
    --- PASS: TestStoreSuite/SQLite_实现 (0.00s)
=== RUN   TestServiceCreateIsUnique
--- PASS: TestServiceCreateIsUnique (0.00s)
=== RUN   TestServiceNeedsStore
--- PASS: TestServiceNeedsStore (0.00s)
PASS
ok  	gptrgtry/internal/token	1.673s
```

⚠️ **T45.4~T45.10 在「内存实现」与「SQLite 实现」两个子测试里各跑一遍**（表驱动，同一套用例）
⇒ 换实现不许偷偷改语义这一条被钉住了。

---

## 三、红 → 绿（真实输出）

**红**：`go test ./internal/token/ -count=1` —— 六个变异各自把测试打红（详见 §四，逐条贴真实输出）。

**绿**（每条还原后都重跑，全部 `exit code = 0`）：

```
--- go test ./internal/token/ -count=1 (restored M1):
exit code = 0
ok  	gptrgtry/internal/token	1.511s
--- go test ./internal/token/ -count=1 (restored M2):
exit code = 0
ok  	gptrgtry/internal/token	1.508s
--- go test ./internal/token/ -count=1 (restored M3):
exit code = 0
ok  	gptrgtry/internal/token	1.515s
--- go test ./internal/token/ -count=1 (restored M10):
exit code = 0
ok  	gptrgtry/internal/token	1.598s
--- go test ./internal/token/ -count=1 (restored M11):
exit code = 0
ok  	gptrgtry/internal/token	1.529s
--- go test ./internal/token/ -count=1 (restored M12):
exit code = 0
ok  	gptrgtry/internal/token	1.676s
```

---

## 四、变异自证 —— 本 Task 的六条（真实输出）

### 4.0 做法（符合 brief §五 的全部要求）

- 副本在**仓库外**：`D:/tmp/p45-mut/repo`（**不在 `%TEMP%` 底下**，不在仓库里）。
  用 `tar --exclude=.git` 从工作树整份拷出（含 `go.mod` / `go.sum`，模块缓存共用）。
- **全程没用 `git checkout --`**：还原一律用 `cp` 从 `D:/tmp/p45-mut/pristine/` 拷回，
  再用 `md5sum` **双向比对**（pristine vs 副本）。
- 每条都**先打印锚点命中次数**（≠ 1 立即中止并报告）—— 六条全是 **1**。
- 跑的是 `go test ./internal/token/ -count=1`（Task 1 的代码；`internal/gateway` 是 Task 2 的，不在本 Task 范围）。
- **跑完即删副本**（§八），未提交任何副本文件。
- ⚠️ 每次跑测试都剥掉 `OPENAI_*` 环境变量（`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID`）。
  （开工前 `env | grep -i OPENAI` 无输出，环境里本来就没有 `OPENAI_*`，但仍显式剥。）

### 4.1 P45-M1 —— 落库存明文（哈希那一栏直接放 secret）

锚点：`internal/token/token.go` 的 `SecretHash: HashSecret(secret),` ⇒ 换成 `SecretHash: secret,`

```
ANCHOR_HITS[M1] token.go = 1
MUTATION_APPLIED[M1] token.go
--- go test ./internal/token/ -count=1 (mutated M1):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 令牌里存的是明文
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 令牌里存的是明文
FAIL
FAIL	gptrgtry/internal/token	1.493s
FAIL
--- md5 after restore:
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/pristine/token.go
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/repo/internal/token/token.go
RESTORE_IDENTICAL[M1] OK
```

- **锚点命中次数**：1 ✅
- **红了**：是 ✅
- **红的原因**：**断言失败**（`t.Fatalf`）✅ —— 不是编译失败、不是 panic
- **还原后 md5**：pristine `a8e408638c051e4fca338d75e702bbf0` == 副本 `a8e408638c051e4fca338d75e702bbf0` ✅ 一致
- **期望红**：T45.4 / T45.5「令牌里存的是明文」⇒ **实际红在 T45.4 的那一行**（T45.5 的检查排在 T45.4 之后，先红即停）

### 4.2 P45-M2 —— id 不带前缀

锚点：`return IDPrefix + hex.EncodeToString(b), nil` ⇒ 换成 `return hex.EncodeToString(b), nil`

```
ANCHOR_HITS[M2] token.go = 1
MUTATION_APPLIED[M2] token.go
--- go test ./internal/token/ -count=1 (mutated M2):
exit code = 1
--- FAIL: TestIDFormat (0.00s)
    token_test.go:26: id 没有前缀 "tok_": "31d772946cfc85d3"
FAIL
FAIL	gptrgtry/internal/token	1.611s
FAIL
--- md5 after restore:
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/pristine/token.go
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/repo/internal/token/token.go
RESTORE_IDENTICAL[M2] OK
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：断言失败（T45.1 前缀断言）✅
- **还原后 md5**：`a8e408638c051e4fca338d75e702bbf0` 双向一致 ✅

### 4.3 P45-M3 —— 解析时不查吊销状态

锚点：`if tok.Revoked() {` / `return Token{}, ErrRevoked` / `}` **整块**删掉

```
ANCHOR_HITS[M3] token.go = 1
MUTATION_APPLIED[M3] token.go
--- go test ./internal/token/ -count=1 (mutated M3):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 吊销后的错误 = <nil>,想要 ErrRevoked
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 吊销后的错误 = <nil>,想要 ErrRevoked
FAIL
FAIL	gptrgtry/internal/token	1.495s
FAIL
--- md5 after restore:
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/pristine/token.go
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/repo/internal/token/token.go
RESTORE_IDENTICAL[M3] OK
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：断言失败（T45.8 错误类型断言）✅
- **还原后 md5**：`a8e408638c051e4fca338d75e702bbf0` 双向一致 ✅

### 4.4 P45-M10 —— 重复吊销会改时刻（SQLite 实现）

锚点：`WHERE id = ? AND revoked_at IS NULL` ⇒ 换成 `WHERE id = ?`

```
ANCHOR_HITS[M10] sqlite.go = 1
MUTATION_APPLIED[M10] sqlite.go
--- go test ./internal/token/ -count=1 (mutated M10):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 重复吊销改了吊销时刻: 2023-11-14 22:13:20 +0000 UTC ⇒ 2023-11-14 22:14:20 +0000 UTC
FAIL
FAIL	gptrgtry/internal/token	1.547s
FAIL
--- md5 after restore:
0be8283ba3d306a0fd759d814ac047b9 */d/tmp/p45-mut/pristine/sqlite.go
0be8283ba3d306a0fd759d814ac047b9 */d/tmp/p45-mut/repo/internal/token/sqlite.go
RESTORE_IDENTICAL[M10] OK
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：断言失败（T45.9 时刻比较）✅
- **还原后 md5**：`0be8283ba3d306a0fd759d814ac047b9` 双向一致 ✅
- （内存实现本来就有「重复吊销不改时间」的显式判断，所以只有 SQLite 子测试红 —— 与预期一致。）

### 4.5 P45-M11 —— id 固定不变（整个 `NewID` 函数）

锚点：`NewID` **整个函数** ⇒ 换成固定返回 `IDPrefix + "0000000000000000"`
（⚠️ 见 §1.2 的说明：变异体保留了 `rand.Read` 那两行以免 `crypto/rand` 变成未使用导入导致**编译失败 = 假红**）

```
ANCHOR_HITS[M11] token.go = 1
MUTATION_APPLIED[M11] token.go
--- go test ./internal/token/ -count=1 (mutated M11):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 吊销不存在的令牌 = <nil>,想要 ErrNotFound
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 吊销不存在的令牌 = <nil>,想要 ErrNotFound
--- FAIL: TestServiceCreateIsUnique (0.00s)
    token_test.go:211: 创建令牌: 令牌 id 已存在
FAIL
FAIL	gptrgtry/internal/token	1.553s
FAIL
--- md5 after restore:
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/pristine/token.go
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/repo/internal/token/token.go
RESTORE_IDENTICAL[M11] OK
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败**（`t.Fatalf`）✅ —— 不是编译失败、不是 panic
- **还原后 md5**：`a8e408638c051e4fca338d75e702bbf0` 双向一致 ✅
- ⚠️ **实际红的位置与 brief 预判的不完全一样**（brief 预判「id 重复 ⇒ 唯一性断言失败」）：
  实际红在 **T45.11**（`创建令牌: 令牌 id 已存在` —— 第二次 `Create` 撞 id，存储直接报错）
  **以及** T45.10（`吊销不存在的令牌 = <nil>,想要 ErrNotFound` —— 因为用例里「不存在的 id」恰好就是
  `tok_0000000000000000`，固定 id 之后它就存在了）。
  ⇒ **仍然是「真红」（断言失败）**，只是失败点与 brief 的措辞不同 —— 如实记录，不硬凑。

### 4.6 P45-M12 —— name 里藏明文

锚点：`Name:       name,` ⇒ 换成 `Name:       name + secret,`

```
ANCHOR_HITS[M12] token.go = 1
MUTATION_APPLIED[M12] token.go
--- go test ./internal/token/ -count=1 (mutated M12):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 存储里有字段含明文 secret
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 存储里有字段含明文 secret
FAIL
FAIL	gptrgtry/internal/token	1.502s
FAIL
--- md5 after restore:
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/pristine/token.go
a8e408638c051e4fca338d75e702bbf0 */d/tmp/p45-mut/repo/internal/token/token.go
RESTORE_IDENTICAL[M12] OK
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：断言失败（T45.5 字段含明文）✅
- **还原后 md5**：`a8e408638c051e4fca338d75e702bbf0` 双向一致 ✅

### 4.7 六条小结

| 编号 | 锚点命中 | 红了？ | 红的原因 | 假红？ | 还原 md5 一致？ | 还原后全绿？ |
|---|---|---|---|---|---|---|
| P45-M1 | 1 | 是 | 断言失败（T45.4） | 否 | 是（`a8e40863…`） | 是（rc=0） |
| P45-M2 | 1 | 是 | 断言失败（T45.1） | 否 | 是（`a8e40863…`） | 是（rc=0） |
| P45-M3 | 1 | 是 | 断言失败（T45.8） | 否 | 是（`a8e40863…`） | 是（rc=0） |
| P45-M10 | 1 | 是 | 断言失败（T45.9） | 否 | 是（`0be8283b…`） | 是（rc=0） |
| P45-M11 | 1 | 是 | 断言失败（T45.11 + T45.10） | 否 | 是（`a8e40863…`） | 是（rc=0） |
| P45-M12 | 1 | 是 | 断言失败（T45.5） | 否 | 是（`a8e40863…`） | 是（rc=0） |

⇒ **6/6 真红**，**0 条编译失败、0 条 panic**，**6/6 还原后 md5 一致且全绿**。

---

## 五、build · vet · test（真实输出）

### 5.1 Step 0 基线（改代码之前，`238c92b`）

```
ok  	gptrgtry/cmd/regtest	0.554s
ok  	gptrgtry/internal/auth	0.262s
ok  	gptrgtry/internal/browserfp	0.662s
ok  	gptrgtry/internal/fingerprint	0.644s
ok  	gptrgtry/internal/gateway	0.401s
ok  	gptrgtry/internal/httpclient	0.771s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.422s
ok  	gptrgtry/internal/mailbox	1.742s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.624s
ok  	gptrgtry/internal/pool	4.856s
ok  	gptrgtry/internal/pool/authrefresh	0.232s
ok  	gptrgtry/internal/pool/errmap	0.560s
ok  	gptrgtry/internal/pool/imgquota	0.258s
ok  	gptrgtry/internal/pool/sqlite	2.889s
ok  	gptrgtry/internal/prooftoken	0.743s
ok  	gptrgtry/internal/proxy	0.171s
ok  	gptrgtry/internal/register	0.330s
ok  	gptrgtry/internal/sentinel	0.339s
ok  	gptrgtry/internal/so	0.562s
ok  	gptrgtry/internal/totp	0.501s
ok  	gptrgtry/internal/turnstile	0.753s
ok  	gptrgtry/internal/util	0.632s
```

⇒ 基线全绿（22 个包 + 2 个无测试包）。

### 5.2 完工验收（提交 `73a13a4` 之后）

命令（剥掉 `OPENAI_*`）：

```bash
go build ./... && go vet ./... && env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID go test ./... -count=1
```

真实输出：

```
BUILD OK rc=0
VET OK rc=0
ok  	gptrgtry/cmd/regtest	0.753s
ok  	gptrgtry/internal/auth	0.451s
ok  	gptrgtry/internal/browserfp	0.703s
ok  	gptrgtry/internal/fingerprint	0.742s
ok  	gptrgtry/internal/gateway	0.330s
ok  	gptrgtry/internal/httpclient	0.838s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.586s
ok  	gptrgtry/internal/mailbox	1.890s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.660s
ok  	gptrgtry/internal/pool	4.695s
ok  	gptrgtry/internal/pool/authrefresh	0.246s
ok  	gptrgtry/internal/pool/errmap	0.596s
ok  	gptrgtry/internal/pool/imgquota	0.241s
ok  	gptrgtry/internal/pool/sqlite	2.875s
ok  	gptrgtry/internal/prooftoken	0.757s
ok  	gptrgtry/internal/proxy	0.213s
ok  	gptrgtry/internal/register	0.321s
ok  	gptrgtry/internal/sentinel	0.338s
ok  	gptrgtry/internal/so	0.544s
ok  	gptrgtry/internal/token	1.162s
ok  	gptrgtry/internal/totp	0.512s
ok  	gptrgtry/internal/turnstile	0.746s
ok  	gptrgtry/internal/util	0.630s
```

⇒ **build / vet / test 全绿**；新增包 `gptrgtry/internal/token` 1.162s 通过；**既有的 P4-1~P4-4 用例一个没破**。

---

## 六、索引版 gofmt（真实输出）

命令：

```bash
for f in token.go memory.go sqlite.go token_test.go; do
  printf "internal/token/%s: " $f
  out=$(git show :internal/token/$f | gofmt -d)
  if [ -z "$out" ]; then echo "clean (gofmt -d 无输出)"; else echo "$out"; fi
done
```

真实输出：

```
internal/token/token.go: clean (gofmt -d 无输出)
internal/token/memory.go: clean (gofmt -d 无输出)
internal/token/sqlite.go: clean (gofmt -d 无输出)
internal/token/token_test.go: clean (gofmt -d 无输出)
```

⚠️ **没有对全仓库跑 `gofmt -w`**；工作区版本同样 `gofmt -d` 无输出（CRLF/LF 差异不构成 `gofmt -d` 差异）。

索引版 md5（与 §四 变异用的 pristine 副本**完全一致** ⇒ 变异确实跑在提交出去的那份代码上）：

```
a8e408638c051e4fca338d75e702bbf0  internal/token/token.go
85098df0f0fba2d82ff743f8b5eb098a  internal/token/memory.go
0be8283ba3d306a0fd759d814ac047b9  internal/token/sqlite.go
d36d617cd268011d25b70f1d307be451  internal/token/token_test.go
```

---

## 七、约束自查

| 约束 | 自查结果 |
|---|---|
| **真实凭据只走环境变量 / 命令行参数** | ✅ 代码、测试、报告、提交信息里**零**真实邮箱/密码/token/TOTP/代理口令。测试只用占位值（`给测试用` / `批量` / `tok_0000000000000000`）。 |
| **测试全部离线** | ✅ `internal/token` 的测试**不发起任何网络请求**（连 `httptest` 都不需要 —— 全是纯本地存储 + 哈希运算）。不访问 `chatgpt.com` 或任何真实域名。 |
| **不实现手机短信验证码** | ✅ 无。 |
| **临时辅助工具用完即删、不提交** | ✅ 变异脚本（`mutate.py` / `run_mutations.sh`）与仓库副本全在 `D:/tmp/p45-mut/`，**跑完即删**（§八）；`git show --stat 73a13a4` 只有 5 个 `internal/token/` 文件。 |
| **`core.autocrlf=true`** | ✅ 只在 `gofmt -d` 显示真实差异时才格式化（本处**无差异**，未执行任何 `gofmt -w`）；未对全仓库动行尾。 |
| **注释与文档用中文，标识符用英文；注释说「为什么」** | ✅ 注释全部中文，且保留「为什么」型说明（如「为什么要分开 id 与 secret」「为什么要 SHA-256 而不是慢哈希」「为什么重复吊销不改时间」）。 |
| **错误信息里不回显凭据**（secret / 哈希 / token id 一律不进错误文本与日志） | ✅ `ErrNotFound` = 「令牌不存在」、`ErrRevoked` = 「令牌已被吊销」、`「令牌服务没有存储」`、`「令牌 id 已存在」`、`「令牌 secret 哈希已存在」`、`「打开 sqlite 库: %w」`、`「落令牌: %w」`、`「吊销令牌: %w」` —— **均不含 secret / 哈希 / token id**。⚠️ SQLite 的 `%w` 会把驱动错误原文带出来（驱动原文里只含 SQL 语句与参数位，不含本包的 secret 值；`Create` 冲突时驱动报的是 `UNIQUE constraint failed: access_token.id`，只有列名，**没有值**）。`NewID` / `NewSecret` 的失败文案（「生成令牌 id 失败」/「生成令牌 secret 失败」）也不含任何值。**本包没有日志输出**（不 `log` 任何东西）。 |
| **完工前 build·vet·test 全绿再提交** | ✅ 见 §5.2（提交后重跑仍全绿）。 |
| **测试前剥掉 `OPENAI_*`** | ✅ `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID`（另外开工前 `env | grep -i OPENAI` 本就无输出）。 |
| **提交信息末尾带 `Co-Authored-By`** | ✅ 两个提交都带。 |
| **提交用显式路径，绝不 `git add -A` / `git add .`** | ✅ `git add -- internal/token/...`（5 个显式路径）+ `git commit -F <msg> -- internal/token/...`（5 个显式路径）；报告提交亦为显式路径。 |
| **只许新建 5 个文件（+ 报告）** | ✅ 见 §1.1、§1.3。 |
| **`internal/gateway/**` 一个字都不许碰** | ✅ `git show --stat 73a13a4` = 5 files changed，路径全在 `internal/token/`。 |
| **不许改卡片 / status.json / README.md / logs / go.mod / go.sum** | ✅ 均未改（`git show --stat` 可证；`go.mod`/`go.sum` 未出现在任何提交里）。 |
| **卡片状态由协调方改** | ✅ 本 Task **没有**动 `docs/orchestration/tasks/P4-5.md` 的 `status`/`stage`/`agent`/`commit`/`fix_round` 字段，也**没有**动 `status.json` / `README.md`。 |

---

## 八、顾虑清单

> 三条都**不影响**本卡的验收结论（build / vet / test 全绿、六条变异全真红），
> 但按 brief §七 的要求「参考实现若有问题不要自己默默改」，如实列出，**交协调方拍板**。

### C1（中）：`token.Service.Revoke` 对**空 id** 返回 `ErrNotFound`，但**存储层**对空 id 的语义可能不一致

- 现象：`Service.Revoke(ctx, "")` 直接返回 `ErrNotFound`（参考实现的既定行为，**符合** L15「吊销不存在的 id ⇒ `ErrNotFound`」）。
- 观察：`MemoryStore.Revoke(ctx, "", at)` 也返回 `ErrNotFound`；`SQLiteStore.Revoke(ctx, "", at)` 会先执行
  `UPDATE ... WHERE id = ''`（0 行）⇒ 再 `SELECT COUNT(1) WHERE id = ''` ⇒ 0 ⇒ 同样 `ErrNotFound`。**三者一致，无 bug。**
- ⇒ **撤回为「无需改动」**，仅作记录，供后续卡片对照。

### C2（低）：`SQLiteStore.now` 字段目前**没有任何调用点**（`WithClock` 也只有定义）

- 现象：`SQLiteStore` 结构体带 `now func() time.Time` 与 `Option` / `WithClock`，但四个方法**没有一个用它**
  —— 吊销时刻是由调用方（`Service.Revoke`）通过 `Store.Revoke(ctx, id, at)` 传进来的。
- 影响：**功能上没有影响**（吊销时刻仍然正确、可控 —— 测试 T45.9 就是靠 `Service` 的可变时钟钉住的）。
  只是 `WithClock` 这个对外导出符号目前**是空操作**，容易被误读成「它能控制吊销时刻」。
- ⇒ **未改动**（逐字照抄）。建议协调方决定：Task 2 之后再要么删掉 `WithClock`/`now`，要么在文档里注明它当前不生效。

### C3（低）：`MemoryStore.List` 的读锁释放时机（`m.mu.RUnlock()` 在 `sort.Slice` **之前**）

- 现象：快照已拷进 `out` 切片后再排序，排序期间不持锁 —— **这其实是更安全的写法**（排序时不持锁，避免长时间占着读锁）。
- 影响：无功能影响。
- ⇒ **未改动**（逐字照抄）。仅记录。

### C4（记录）：P45-M11 的**实际红点**与 brief 的措辞不同（详见 §4.5）

- brief 预判「id 重复 ⇒ 唯一性断言失败」；实际红在 **T45.11**（`创建令牌: 令牌 id 已存在`）
  **加** **T45.10**（固定 id 与用例里「不存在的 id」撞了）。
- ⇒ 仍然是**断言失败**（真红）。若协调方希望 M11 的红点更贴近措辞，可在 brief 里补一句说明；
  **本 Task 没有为了迎合措辞去改实现或改用例**。

### C5（记录）：P45-M11 变异体的写法微调（详见 §1.2）

- 变异体保留 `rand.Read` 两行 + 固定返回值，是为了避免 `crypto/rand` 未使用导入导致**编译失败 = 假红**。
- 行为与「整函数固定返回」等价。**提交的实现代码一字未改。**

---

## 九、清理与交付

- **副本已删**：`D:/tmp/p45-mut/`（含 `repo/`、`pristine/`、`logs/`、`mutate.py`、`run_mutations.sh`）**已整目录删除**。
- **仓库里没有任何临时文件**：`git status --short` 除协调方自己的 `docs/orchestration/logs/2026-12-03.md`
  （开工前就 modified，我未 add）外，只有本报告这一条新增。
- **提交**：
  - 代码：`73a13a48d688841df371e192e6bc61a1212994ee`（5 个 `internal/token/` 文件）
  - 报告：本文件（独立提交）

---

# 修复轮 1（2026-12-03）—— 把「存储契约的边界」补齐

> **执行者**：Claude Code（Task 1 实施者，继续）
> **开工 HEAD**：`0ce9af8`（协调方「先订正方案」的那次提交）
> **代码提交**：`f0ae6c56cbe1e298e87f2a1b818f0ffc45be11f2`（`fix(token): 把存储契约的边界补齐 ……`）
> **状态**：**DONE**（顾虑清单见 §十·2）
>
> ⚠️ 本节是**追加**，上文的实施报告原样保留。

## 一、F-1~F-8 逐条怎么落的

| 编号 | 拍板 | 落到代码 | 钉住它的用例 |
|---|---|---|---|
| **F-1** | 零值时刻 ⇒ `ErrInvalidTime`，**两个实现都要** | `memory.go`:`MemoryStore.Revoke` 开头 `if at.IsZero() { return ErrInvalidTime }`；`sqlite.go`:`SQLiteStore.Revoke` 开头同一段守卫 | T45.27（+ P45-M17） |
| **F-2** | 统一 sentinel `ErrDuplicate`，**两个实现都返回它** | `token.go`:新增 `ErrDuplicate = errors.New("令牌已存在")`；`memory.go`:撞 id / 撞哈希都返回 `ErrDuplicate`（原来每次 `errors.New` 一个新实例）；`sqlite.go`:新增 `isUniqueViolation(err)`（读 `*msqlite.Error.Code()`，比扩展码 1555/2067）⇒ `fmt.Errorf("%w: %w", ErrDuplicate, err)` | T45.24 / T45.25（+ P45-M18） |
| **F-3** | 存储层拒收非 64 位小写 hex 的 `SecretHash` ⇒ `ErrInvalidSecretHash` | `token.go`:新增 `ErrInvalidSecretHash` + `isSecretHash(s)`（长度 64 且全是小写 hex）；`memory.go` / `sqlite.go` 的 `Create` 开头各加一道 `if !isSecretHash(t.SecretHash) { return ErrInvalidSecretHash }` | T45.26（+ P45-M15） |
| **F-4** | 时间口径统一为 **UTC 整秒** | `token.go`:新增 `normalizeTime(t)`（零值原样保留，否则 `t.UTC().Truncate(time.Second)`）与 `normalizeToken(t)`；`Service.Create` / `Service.Revoke` 归一；`memory.go` / `sqlite.go` 的 `Create` / `Revoke` **写入前**再归一一次 | T45.28（+ P45-M16） |
| **F-5** | 删掉 `SQLiteStore.now` / `Option` / `WithClock` | `sqlite.go`:结构体只剩 `db *sql.DB`；`Option` / `WithClock` 类型与函数**整体删除**；`OpenSQLite(dsn string)` 不再收 `opts ...Option` | —（删掉即完成；`WithClock` 本来就是空操作） |
| **F-6** | `MemoryStore` 补编译期接口断言 | `memory.go`:`var _ Store = (*MemoryStore)(nil)` | 编译期 |
| **F-7** | T45.5 的「字段含明文」只留 `ID` / `Name`；`SecretHash` 一栏单独查 | `token_test.go`:「含明文」的循环改成 `[]string{list[0].ID, list[0].Name}`；另加两条 —— `SecretHash == secret` ⇒ 失败、`!isSecretHash(SecretHash)` ⇒ 失败 | T45.5 |
| **F-8** | 点明 `:memory:` 是每连接一个独立库 | `sqlite.go`:`SetMaxOpenConns(1)` 旁的注释补一句「`:memory:` 是**每连接一个独立库** ⇒ 连接数必须压到 1，否则同一个进程会连到好几个互不相干的空库」 | —（注释） |

### 1.1 照抄与微调

- `token.go` / `memory.go` / `sqlite.go` / `token_test.go` **全部照抄** brief §三 的订正后参考实现全文，
  **未改任何变量名、函数签名、注释、结构体字段**。
- ⚠️ **一处必要的格式微调**：brief 里 `sqlite.go` 的常量块
  ```go
  const (
      sqliteConstraint            = 19
      sqliteConstraintPrimaryKey = 1555
      sqliteConstraintUnique     = 2067
  )
  ```
  的**对齐不符合 gofmt**（`gofmt -d` 会报这一处）⇒ 按全局约束「**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**」
  对**这一个文件**执行了 `gofmt -w`，改的只是 `=` 前的空格数（1 个字符）⇒ 语义零变化。
  **没有对全仓库跑 `gofmt -w`。**
- ⚠️ **P45-M11 变异体**（在仓库外的副本上打，不在提交里）保留 `rand.Read` 那两行、只把返回值换成固定值
  —— 否则 `crypto/rand` 变成未使用导入 ⇒ **编译失败 = 假红**。**提交的实现代码本身没有被改过。**
- `internal/token/schema.sql` —— **未改**（brief：本轮不改）。
- `internal/gateway/**` —— **一个字都没碰**。

### 1.2 用例表的变化

- **T45.1~T45.12** 全部保留（`TestIDFormat` / `TestSecretFormat` / `TestHashSecret` / `TestStoreSuite` / `TestServiceCreateIsUnique` / `TestServiceNeedsStore`）。
- **T45.5** 按 F-7 改写（见上表）。
- **新增 T45.24~T45.28**，全部写在**共享**的 `runStoreSuite` 里 ⇒ **内存实现与 SQLite 实现跑同一套**。
  ⚠️ T45.24~T45.27 走的是 **`Store` 层**（`runStoreSuite` 里把 `store` 句柄单独留着），
  因为它们钉的是**存储契约** —— 走 Service 层就绕过了它们。

| 编号 | 讲什么 | 钉住什么 | 本轮实现里对应的断言 |
|---|---|---|---|
| T45.24 | 存储层**撞 id** ⇒ `ErrDuplicate` | L21 | `errors.Is(err, ErrDuplicate)` |
| T45.25 | 存储层**撞 secret 哈希** ⇒ `ErrDuplicate` | L21 | `errors.Is(err, ErrDuplicate)` |
| T45.26 | 存储层收到**非哈希**的 `SecretHash` ⇒ `ErrInvalidSecretHash`，且**没落库** | L22 | `errors.Is(err, ErrInvalidSecretHash)` + 遍历列表确认没有落库 |
| T45.27 | 存储层用**零值时刻**吊销 ⇒ `ErrInvalidTime`，且**令牌既没被吊销、也没失效** | L23 | `errors.Is(err, ErrInvalidTime)` + `svc.Resolve` 仍成功 + `!live.Revoked()` |
| T45.28 | 时间口径统一为 **UTC 整秒** | L24 | 纳秒为 0、时区是 UTC、**读回来的**与**返回的**完全相等 |

### 1.3 逐条测试的真实输出（`go test ./internal/token/ -count=1 -v`）

```
=== RUN   TestIDFormat
--- PASS: TestIDFormat (0.00s)
=== RUN   TestSecretFormat
--- PASS: TestSecretFormat (0.00s)
=== RUN   TestHashSecret
--- PASS: TestHashSecret (0.00s)
=== RUN   TestStoreSuite
=== RUN   TestStoreSuite/内存实现
=== RUN   TestStoreSuite/SQLite_实现
--- PASS: TestStoreSuite (0.01s)
    --- PASS: TestStoreSuite/内存实现 (0.00s)
    --- PASS: TestStoreSuite/SQLite_实现 (0.01s)
=== RUN   TestServiceCreateIsUnique
--- PASS: TestServiceCreateIsUnique (0.00s)
=== RUN   TestServiceNeedsStore
--- PASS: TestServiceNeedsStore (0.00s)
PASS
ok  	gptrgtry/internal/token	1.603s
```

## 二、十条变异的真实输出（锚点命中次数 + 还原后的 md5）

### 2.0 做法

- 副本在**仓库外**：`D:/tmp/p45-fix1/repo`（**不在 `%TEMP%` 底下**、不在仓库里），用 `tar --exclude=.git` 从工作树整份拷出。
- **全程没用 `git checkout --`**：还原一律 `cp` 自 `D:/tmp/p45-fix1/pristine/`，再用 `md5sum` **双向比对**。
- 每条都**先打印锚点命中次数**（≠ 1 立即中止）—— 十条全是 **1**。
- 跑 `go test ./internal/token/ -count=1`（`internal/gateway` 属 Task 2，不在本 Task 范围）。
- 每次跑测试都剥掉 `OPENAI_*`（`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID`）。
- **跑完即删副本**（§十一），未提交任何副本文件。
- ⚠️ **pristine 副本的 md5 与本轮提交后的索引 md5 完全一致** ⇒ 变异确实跑在**将要提交的那份代码**上：
  `token.go bc6ebea7ae4f2ba77c8e909f2db08357` / `memory.go 47188f59cf270ce0e08b31365c6be064` /
  `sqlite.go f57abd4921d3cce637a09cf01dbcc4d5` / `token_test.go 973ebed615b72fbd328a93d7fc99c29d`。

### 2.1 P45-M1 —— 落库存明文

```
ANCHOR_HITS[M1] token.go = 1
MUTATION_APPLIED[M1] token.go
--- go test ./internal/token/ -count=1 (mutated M1):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 创建令牌: 令牌 secret 哈希格式不对
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 创建令牌: 令牌 secret 哈希格式不对
--- FAIL: TestServiceCreateIsUnique (0.00s)
    token_test.go:299: 创建令牌: 令牌 secret 哈希格式不对
FAIL
FAIL	gptrgtry/internal/token	1.489s
FAIL
--- md5 after restore:
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/pristine/token.go
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/repo/internal/token/token.go
RESTORE_IDENTICAL[M1] OK
--- go test ./internal/token/ -count=1 (restored M1):
exit code = 0
ok  	gptrgtry/internal/token	1.780s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败**（`t.Fatalf`）✅ —— 不是编译失败、不是 panic
- **还原后 md5**：`bc6ebea7ae4f2ba77c8e909f2db08357` 双向一致 ✅ ｜ **还原后全绿**：是（rc=0）✅
- ⚠️ **红的位置与 brief 预判不同**（详见 §十 · C1）：brief 预判红在 T45.4/T45.5 的「令牌里存的是明文」，
  实际红在**更靠前的**「创建令牌: 令牌 secret 哈希格式不对」——
  因为 **F-3 新增的存储层守卫**先一步把明文拒了（这正是 F-3 想要的效果）。**仍然是真红。**

### 2.2 P45-M2 —— id 不带前缀

```
ANCHOR_HITS[M2] token.go = 1
MUTATION_APPLIED[M2] token.go
--- go test ./internal/token/ -count=1 (mutated M2):
exit code = 1
--- FAIL: TestIDFormat (0.00s)
    token_test.go:26: id 没有前缀 "tok_": "69b314dddf0c3e3a"
FAIL
FAIL	gptrgtry/internal/token	1.729s
FAIL
--- md5 after restore:
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/pristine/token.go
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/repo/internal/token/token.go
RESTORE_IDENTICAL[M2] OK
--- go test ./internal/token/ -count=1 (restored M2):
exit code = 0
ok  	gptrgtry/internal/token	1.647s
```

- 锚点命中 1 ✅ ｜ 红了 ✅ ｜ 断言失败（T45.1 前缀断言）✅ ｜ md5 一致 `bc6ebea7…` ✅ ｜ 还原后 rc=0 ✅

### 2.3 P45-M3 —— 解析时不查吊销状态

```
ANCHOR_HITS[M3] token.go = 1
MUTATION_APPLIED[M3] token.go
--- go test ./internal/token/ -count=1 (mutated M3):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 吊销后的错误 = <nil>,想要 ErrRevoked
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 吊销后的错误 = <nil>,想要 ErrRevoked
FAIL
FAIL	gptrgtry/internal/token	1.514s
FAIL
--- md5 after restore:
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/pristine/token.go
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/repo/internal/token/token.go
RESTORE_IDENTICAL[M3] OK
--- go test ./internal/token/ -count=1 (restored M3):
exit code = 0
ok  	gptrgtry/internal/token	1.669s
```

- 锚点命中 1 ✅ ｜ 红了 ✅ ｜ 断言失败（T45.8 错误类型断言）✅ ｜ md5 一致 `bc6ebea7…` ✅ ｜ 还原后 rc=0 ✅

### 2.4 P45-M10 —— 重复吊销会改时刻（SQLite 实现）

```
ANCHOR_HITS[M10] sqlite.go = 1
MUTATION_APPLIED[M10] sqlite.go
--- go test ./internal/token/ -count=1 (mutated M10):
exit code = 1
--- FAIL: TestStoreSuite (0.01s)
    --- FAIL: TestStoreSuite/SQLite_实现 (0.01s)
        token_test.go:91: 重复吊销改了吊销时刻: 2023-11-14 22:13:20 +0000 UTC ⇒ 2023-11-14 22:14:20 +0000 UTC
FAIL
FAIL	gptrgtry/internal/token	1.777s
FAIL
--- md5 after restore:
f57abd4921d3cce637a09cf01dbcc4d5 */d/tmp/p45-fix1/pristine/sqlite.go
f57abd4921d3cce637a09cf01dbcc4d5 */d/tmp/p45-fix1/repo/internal/token/sqlite.go
RESTORE_IDENTICAL[M10] OK
--- go test ./internal/token/ -count=1 (restored M10):
exit code = 0
ok  	gptrgtry/internal/token	1.531s
```

- 锚点命中 1 ✅ ｜ 红了 ✅ ｜ 断言失败（T45.9 时刻比较）✅ ｜ md5 一致 `f57abd49…` ✅ ｜ 还原后 rc=0 ✅

### 2.5 P45-M11 —— id 固定不变（整个 `NewID` 函数）

```
ANCHOR_HITS[M11] token.go = 1
MUTATION_APPLIED[M11] token.go
--- go test ./internal/token/ -count=1 (mutated M11):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 吊销不存在的令牌 = <nil>,想要 ErrNotFound
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 吊销不存在的令牌 = <nil>,想要 ErrNotFound
--- FAIL: TestServiceCreateIsUnique (0.00s)
    token_test.go:299: 创建令牌: 令牌已存在
FAIL
FAIL	gptrgtry/internal/token	1.600s
FAIL
--- md5 after restore:
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/pristine/token.go
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/repo/internal/token/token.go
RESTORE_IDENTICAL[M11] OK
--- go test ./internal/token/ -count=1 (restored M11):
exit code = 0
ok  	gptrgtry/internal/token	1.603s
```

- 锚点命中 1 ✅ ｜ 红了 ✅ ｜ 断言失败 ✅ ｜ md5 一致 `bc6ebea7…` ✅ ｜ 还原后 rc=0 ✅
- ⚠️ 与上一轮同样的观察：实际红在 **T45.11**（`创建令牌: 令牌已存在` —— 第二次 `Create` 撞 id，
  存储按 F-2 返回 `ErrDuplicate`）**以及** T45.10（固定 id 与用例里「不存在的 id」撞了）。
  brief 的措辞是「id 重复 ⇒ 唯一性断言失败」⇒ 仍是真红，但红点措辞不同（如实记录，见 §十 · C2）。

### 2.6 P45-M12 —— name 里藏明文

```
ANCHOR_HITS[M12] token.go = 1
MUTATION_APPLIED[M12] token.go
--- go test ./internal/token/ -count=1 (mutated M12):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 存储里有字段含明文 secret
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 存储里有字段含明文 secret
FAIL
FAIL	gptrgtry/internal/token	1.600s
FAIL
--- md5 after restore:
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/pristine/token.go
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/repo/internal/token/token.go
RESTORE_IDENTICAL[M12] OK
--- go test ./internal/token/ -count=1 (restored M12):
exit code = 0
ok  	gptrgtry/internal/token	1.661s
```

- 锚点命中 1 ✅ ｜ 红了 ✅ ｜ 断言失败（T45.5 字段含明文）✅ ｜ md5 一致 `bc6ebea7…` ✅ ｜ 还原后 rc=0 ✅

### 2.7 P45-M15 —— 存储层不校验哈希格式（只删内存实现那一处）

```
ANCHOR_HITS[M15] memory.go = 1
MUTATION_APPLIED[M15] memory.go
--- go test ./internal/token/ -count=1 (mutated M15):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 落明文的错误 = <nil>,想要 ErrInvalidSecretHash
FAIL
FAIL	gptrgtry/internal/token	1.649s
FAIL
--- md5 after restore:
47188f59cf270ce0e08b31365c6be064 */d/tmp/p45-fix1/pristine/memory.go
47188f59cf270ce0e08b31365c6be064 */d/tmp/p45-fix1/repo/internal/token/memory.go
RESTORE_IDENTICAL[M15] OK
--- go test ./internal/token/ -count=1 (restored M15):
exit code = 0
ok  	gptrgtry/internal/token	1.701s
```

- 锚点命中 1 ✅ ｜ 红了 ✅ ｜ 断言失败（T45.26 错误类型断言）✅ ｜ md5 一致 `47188f59…` ✅ ｜ 还原后 rc=0 ✅
- （只有内存子测试红 —— SQLite 实现的那道守卫没动，符合预期。）

### 2.8 P45-M16 —— 时间不归一到 UTC 整秒

```
ANCHOR_HITS[M16] token.go = 1
MUTATION_APPLIED[M16] token.go
--- go test ./internal/token/ -count=1 (mutated M16):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 创建时刻带纳秒 = 2023-11-15 06:13:20.123456789 +0800 东八区
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 创建时刻带纳秒 = 2023-11-15 06:13:20.123456789 +0800 东八区
FAIL
FAIL	gptrgtry/internal/token	1.596s
FAIL
--- md5 after restore:
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/pristine/token.go
bc6ebea7ae4f2ba77c8e909f2db08357 */d/tmp/p45-fix1/repo/internal/token/token.go
RESTORE_IDENTICAL[M16] OK
--- go test ./internal/token/ -count=1 (restored M16):
exit code = 0
ok  	gptrgtry/internal/token	1.516s
```

- 锚点命中 1 ✅ ｜ 红了 ✅ ｜ 断言失败（T45.28 口径断言）✅ ｜ md5 一致 `bc6ebea7…` ✅ ｜ 还原后 rc=0 ✅
- （`normalizeTime` 是唯一的归一入口 ⇒ 服务层与两个存储实现**同时**失准 ⇒ 两个子测试都红，与 brief 的说明一致。）

### 2.9 P45-M17 —— 零值时刻吊销静默失效（只删内存实现那一处）

```
ANCHOR_HITS[M17] memory.go = 1
MUTATION_APPLIED[M17] memory.go
--- go test ./internal/token/ -count=1 (mutated M17):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 零值时刻吊销的错误 = <nil>,想要 ErrInvalidTime
FAIL
FAIL	gptrgtry/internal/token	1.759s
FAIL
--- md5 after restore:
47188f59cf270ce0e08b31365c6be064 */d/tmp/p45-fix1/pristine/memory.go
47188f59cf270ce0e08b31365c6be064 */d/tmp/p45-fix1/repo/internal/token/memory.go
RESTORE_IDENTICAL[M17] OK
--- go test ./internal/token/ -count=1 (restored M17):
exit code = 0
ok  	gptrgtry/internal/token	1.675s
```

- 锚点命中 1 ✅ ｜ 红了 ✅ ｜ 断言失败（T45.27 错误类型断言）✅ ｜ md5 一致 `47188f59…` ✅ ｜ 还原后 rc=0 ✅
- （只有内存子测试红 —— SQLite 实现的那道守卫没动，符合预期。）

### 2.10 P45-M18 —— 唯一性冲突不映射成 `ErrDuplicate`

```
ANCHOR_HITS[M18] sqlite.go = 1
MUTATION_APPLIED[M18] sqlite.go
--- go test ./internal/token/ -count=1 (mutated M18):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 撞 id 的错误 = 落令牌: constraint failed: UNIQUE constraint failed: access_token.id (1555),想要 ErrDuplicate
FAIL
FAIL	gptrgtry/internal/token	1.487s
FAIL
--- md5 after restore:
f57abd4921d3cce637a09cf01dbcc4d5 */d/tmp/p45-fix1/pristine/sqlite.go
f57abd4921d3cce637a09cf01dbcc4d5 */d/tmp/p45-fix1/repo/internal/token/sqlite.go
RESTORE_IDENTICAL[M18] OK
--- go test ./internal/token/ -count=1 (restored M18):
exit code = 0
ok  	gptrgtry/internal/token	1.486s
```

- 锚点命中 1 ✅ ｜ 红了 ✅ ｜ 断言失败（T45.24 错误类型断言）✅ ｜ md5 一致 `f57abd49…` ✅ ｜ 还原后 rc=0 ✅
- ⚠️ 顺带确认了一件好事：驱动原文里出现的是**列名** `access_token.id`（SQLite 的约束错误只带列名，
  **不带值**）⇒ 撞 id 时错误文本里**没有 token id 的值**、更没有 secret/哈希。

### 2.11 十条小结

| 编号 | 锚点命中 | 红了？ | 红的原因 | 假红？ | 还原 md5 一致？ | 还原后全绿？ |
|---|---|---|---|---|---|---|
| P45-M1 | 1 | 是 | 断言失败（`创建令牌: 令牌 secret 哈希格式不对`，F-3 守卫先拦） | 否 | 是（`bc6ebea7…`） | 是（rc=0） |
| P45-M2 | 1 | 是 | 断言失败（T45.1） | 否 | 是（`bc6ebea7…`） | 是（rc=0） |
| P45-M3 | 1 | 是 | 断言失败（T45.8） | 否 | 是（`bc6ebea7…`） | 是（rc=0） |
| P45-M10 | 1 | 是 | 断言失败（T45.9） | 否 | 是（`f57abd49…`） | 是（rc=0） |
| P45-M11 | 1 | 是 | 断言失败（T45.11 + T45.10） | 否 | 是（`bc6ebea7…`） | 是（rc=0） |
| P45-M12 | 1 | 是 | 断言失败（T45.5） | 否 | 是（`bc6ebea7…`） | 是（rc=0） |
| P45-M15 | 1 | 是 | 断言失败（T45.26） | 否 | 是（`47188f59…`） | 是（rc=0） |
| P45-M16 | 1 | 是 | 断言失败（T45.28） | 否 | 是（`bc6ebea7…`） | 是（rc=0） |
| P45-M17 | 1 | 是 | 断言失败（T45.27） | 否 | 是（`47188f59…`） | 是（rc=0） |
| P45-M18 | 1 | 是 | 断言失败（T45.24） | 否 | 是（`f57abd49…`） | 是（rc=0） |

⇒ **10/10 真红**，**0 条编译失败、0 条 panic**，**10/10 还原后 md5 一致且全绿**。

## 三、build · vet · test（真实输出）

命令（剥掉 `OPENAI_*`）：

```bash
go build ./... && go vet ./... && env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID go test ./... -count=1
```

真实输出（提交 `f0ae6c5` 之后）：

```
BUILD OK rc=0
VET OK rc=0
ok  	gptrgtry/cmd/regtest	0.624s
ok  	gptrgtry/internal/auth	0.353s
ok  	gptrgtry/internal/browserfp	0.688s
ok  	gptrgtry/internal/fingerprint	0.681s
ok  	gptrgtry/internal/gateway	0.319s
ok  	gptrgtry/internal/httpclient	0.853s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.509s
ok  	gptrgtry/internal/mailbox	1.928s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.644s
ok  	gptrgtry/internal/pool	4.730s
ok  	gptrgtry/internal/pool/authrefresh	0.247s
ok  	gptrgtry/internal/pool/errmap	0.580s
ok  	gptrgtry/internal/pool/imgquota	0.224s
ok  	gptrgtry/internal/pool/sqlite	2.949s
ok  	gptrgtry/internal/prooftoken	0.692s
ok  	gptrgtry/internal/proxy	0.250s
ok  	gptrgtry/internal/register	0.314s
ok  	gptrgtry/internal/sentinel	0.348s
ok  	gptrgtry/internal/so	0.505s
ok  	gptrgtry/internal/token	1.133s
ok  	gptrgtry/internal/totp	0.467s
ok  	gptrgtry/internal/turnstile	0.731s
ok  	gptrgtry/internal/util	0.581s
```

⇒ **build / vet / test 全绿**；P4-1~P4-4 的既有用例一个没破（`internal/gateway` 0.319s 通过）。

## 四、索引版 gofmt（真实输出）

```
internal/token/token.go: clean (gofmt -d 无输出)
internal/token/memory.go: clean (gofmt -d 无输出)
internal/token/sqlite.go: clean (gofmt -d 无输出)
internal/token/token_test.go: clean (gofmt -d 无输出)
```

索引版 md5（与 §二 里变异用的 pristine 副本**完全一致** ⇒ 变异跑在提交出去的那份代码上）：

```
token.go       bc6ebea7ae4f2ba77c8e909f2db08357
memory.go      47188f59cf270ce0e08b31365c6be064
sqlite.go      f57abd4921d3cce637a09cf01dbcc4d5
token_test.go  973ebed615b72fbd328a93d7fc99c29d
```

## 五、约束自查（修复轮 1）

| 约束 | 自查结果 |
|---|---|
| **真实凭据只走环境变量 / 命令行参数** | ✅ 代码 / 测试 / 提交信息 / 报告里**零**真实邮箱、密码、token、TOTP 密钥、代理口令。测试只用占位值（`给测试用` / `批量` / `撞 id 用的` / `THIS-IS-PLAINTEXT-NOT-A-HASH`）。 |
| **测试全部离线** | ✅ `internal/token` 的测试**不发起任何网络请求**，不访问 `chatgpt.com` 或任何真实域名。 |
| **不实现手机短信验证码** | ✅ 无。 |
| **临时辅助工具用完即删、不提交** | ✅ 变异脚本与仓库副本全在 `D:/tmp/p45-fix1/`，**跑完即删**（§十一）；提交只含 4 个 `internal/token/` 文件。 |
| **`core.autocrlf=true`** | ✅ **只**在 `gofmt -d` 显示真实差异时，对**那一个文件**（`internal/token/sqlite.go`）执行 `gofmt -w`；**没有对全仓库跑 `gofmt -w`**。 |
| **注释与文档用中文，标识符用英文；注释说「为什么」** | ✅ 全部中文注释，且新增的四处都说明了「为什么」（为什么零值时刻要报错、为什么两个实现要给同一个错误、为什么存储层也要守「只存哈希」、为什么 `:memory:` 必须压到 1 连接）。 |
| **错误信息里不回显凭据**（secret / 哈希 / token id 一律不进错误文本与日志） | ✅ 新增的三个 sentinel 都不含任何值：`ErrInvalidTime = errors.New("令牌时刻无效")`、`ErrDuplicate = errors.New("令牌已存在")`、`ErrInvalidSecretHash = errors.New("令牌 secret 哈希格式不对")`。⚠️ `SQLiteStore.Create` 撞 id 时会 `fmt.Errorf("%w: %w", ErrDuplicate, err)` 把**驱动原文**带出来 —— 实测原文是 `constraint failed: UNIQUE constraint failed: access_token.id (1555)`，**只有列名，没有 id 的值**，更没有 secret/哈希。**本包没有日志输出。** |
| **完工前 build·vet·test 全绿再提交** | ✅ 见 §三。 |
| **测试前剥掉 `OPENAI_*`** | ✅ 全程 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID`。 |
| **提交信息末尾带 `Co-Authored-By`** | ✅ 两个提交都带。 |
| **提交用显式路径，绝不 `git add -A` / `git add .`** | ✅ `git add -- <4 个显式路径>` + `git commit -F <msg> -- <4 个显式路径>`；报告提交亦为显式路径。 |
| **只许改 4 个文件** | ✅ `git show --stat f0ae6c5` = 4 files changed，全在 `internal/token/`。**`schema.sql` 未改**。 |
| **`internal/gateway/**` 不许碰** | ✅ 提交里没有任何 `internal/gateway/` 路径。 |
| **卡片 / status.json / README.md / logs / go.mod / go.sum 不许改** | ✅ 均未出现在任何提交里。 |

## 十、顾虑清单（修复轮 1）

### C1（记录）：P45-M1 的**红点变了** —— 因为 F-3 的守卫先一步把明文拒了

- brief 预判：红在 T45.4/T45.5 的「令牌里存的是明文」。
- 实际：红在**更靠前的** `创建令牌: 令牌 secret 哈希格式不对` —— 因为 `Store.Create` 现在会先校验
  `SecretHash` 是不是合法哈希（F-3 / L22），明文压根落不下去 ⇒ **测试更早地炸了**。
- ⇒ **仍然是「真红」**（`t.Fatalf` 断言级失败，非编译失败、非 panic），且**正是 F-3 想要的效果**。
  若协调方希望 M1 的期望文案与实际对齐，可在 brief 里把 M1 的「期望红」改成「创建令牌失败（存储层拒收明文）」。
  **我没有为了迎合措辞去改实现或改用例。**

### C2（记录）：P45-M11 的红点措辞与 brief 不同（与上一轮同一现象）

- 实际红在 T45.11（`创建令牌: 令牌已存在`，即 F-2 的 `ErrDuplicate`）**与** T45.10（固定 id 与用例里「不存在的 id」撞了）。
- ⇒ 真红，措辞不同，如实记录。

### C3（记录）：`SQLiteStore.Create` 撞 id 时，错误文本里会带**列名** `access_token.id`

- 这是驱动原文（SQLite 的约束错误只带列名，**不带值**）⇒ **不泄露 token id 的值**，也不涉及 secret/哈希。
- 但它确实让错误文本比纯 sentinel 啰嗦。若将来要求「错误文本里连列名都不出现」，
  可以改成只回 `ErrDuplicate`（不带驱动原文）—— **本轮按方案照抄，未改**。

### C4（低）：`isSecretHash` 是**包内私有**（小写），外部无法复用

- `Store` 是导出接口，但「哈希格式校验」只对**本包的两个实现**生效。
- ⇒ 若将来 P5-1 在**别的包**里写 Postgres 实现，它**没法**调用 `isSecretHash` ⇒ 得自己再写一遍（或者协调方把它导出）。
- ⇒ **本轮按方案照抄，未改**。**建议协调方在 P5-1 拍板**：是否把 `isSecretHash` 导出成 `IsSecretHash`。

### C5（低）：`Service.Create` 的 `CreatedAt` 归一了，但 `Token` 结构体本身**不保证**自己被归一

- `normalizeToken` 只在**两个存储实现的写入路径**上调用 ⇒ 任何**绕过存储**直接构造 `Token` 的代码
  仍可能带着纳秒/非 UTC 时刻。
- ⇒ 影响很小（存储层会再归一一次），**按方案照抄，未改**。

### C6（记录）：`schema.sql` **未改** —— 本轮不需要改

- F-1/F-2/F-3 都不涉及表结构（`revoked_at` 仍是可空的 INTEGER、`secret_hash` 仍是 UNIQUE）
  ⇒ **本轮 `schema.sql` 一字未动**（brief 明确要求）。

### C7（记录）：上一轮顾虑 C2（`WithClock` 空操作）**本轮已消解**

- F-5 把 `SQLiteStore.now` / `Option` / `WithClock` 整体删掉 ⇒ 空操作的 API 不再存在。
- ⚠️ **连带影响**：`OpenSQLite` 的签名从 `OpenSQLite(dsn string, opts ...Option)` 变成 `OpenSQLite(dsn string)`
  ⇒ **这是一个导出 API 的破坏性变更**。当前仓库里**只有 `internal/token/token_test.go` 调用它**
  （已同步照抄），`internal/gateway/**` 里没有调用点（Task 2 才接线）⇒ **本仓库内无破坏**。
  但若外部有调用者，需要通知。**按方案照抄，未改。**

## 十一、清理与交付（修复轮 1）

- **副本已删**：`D:/tmp/p45-fix1/`（含 `repo/`、`pristine/`、`logs/`、`mutate.py`、`run_mutations.sh`）**已整目录删除**。
- **仓库里没有任何临时文件**：`git status --short` 除本报告文件外为空。
- **提交**：
  - 代码：`f0ae6c56cbe1e298e87f2a1b818f0ffc45be11f2`（4 个 `internal/token/` 文件）
  - 报告：本节（追加进 `docs/orchestration/reports/P4-5-task1-report.md`，独立提交）
