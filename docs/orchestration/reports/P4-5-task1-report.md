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
