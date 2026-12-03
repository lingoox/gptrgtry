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

---

# 修复轮 2（Task 1）—— 把「唯一性冲突的扩展码判定」与「存储层的写入前归一」钉进用例

> **执行者**：Claude Code（Task 1 实施者，修复轮 2）
> **日期**：2026-12-03
> **工作树**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
> **分支**：`worktree-feature+p2-imgapi-fingerprint-templates`
> **开工 HEAD**：`c0d44e1`（协调方「修复轮 2 的执行者换成新实施者」那次提交）
> **代码提交**：`6200db3`（`test(token): 钉住「唯一性冲突的扩展码判定」与「存储层写入前的时间归一」`）
> **状态**：**DONE_WITH_CONCERNS**（两条 Important 已按 brief 钉住；但另有**两处存储层归一仍未被任何用例钉住**，
> 详见 §八·C1 —— **实现本身是对的**，是**范围**问题，交协调方拍板）
>
> ⚠️ 本节是**追加**，上文的实施报告原样保留。
> ⚠️ 本轮**只补测试**：实现文件（`token.go` / `memory.go` / `sqlite.go` / `schema.sql`）**一个字都没动**
> （§六 的索引版 md5 可证：`token.go` / `memory.go` / `sqlite.go` 与修复轮 1 声称的值**完全相同**）。

## 一、改了什么

**只动了一个文件**：`internal/token/token_test.go`（+81 行，0 行删除）。
本轮**没有**碰 `internal/token/token.go` / `memory.go` / `sqlite.go` / `schema.sql`，
**没有**碰 `internal/gateway/**`，**没有**碰 `go.mod` / `go.sum` / 卡片 / `status.json` / `logs/`。

| 位置 | 加了什么 | 钉住哪条 |
|---|---|---|
| `runStoreSuite` **末尾**（`readBack.CreatedAt` 那两句断言之后、函数收尾 `}` 之前） | **T45.30** —— 绕开 Service 直连 Store，写一张带纳秒且非 UTC 的令牌 | 复评 **B-2 / I-2**（存储层「写入前归一时间」） |
| `TestServiceCreateIsUnique` **之前**（顶层新测试） | **T45.29** —— 直接制造 NOT NULL / PRIMARYKEY / UNIQUE 三种约束冲突 | 复评 **B-1 / I-1**（唯一性冲突必须精确到扩展码） |

两段代码**逐字照抄** brief §四 的参考实现（未改变量名、注释、断言顺序、缩进）。

## 二、T45.29 / T45.30 逐条

### 2.1 T45.29 —— 唯一性冲突的判定必须**精确到扩展码**（`TestSQLiteUniqueViolationIsPrecise`）

- **钉住什么**：复评 B-1 / I-1。
  主码 `SQLITE_CONSTRAINT(19)` 是**所有约束共用**的（实测 `NOT NULL`=1299、`CHECK`=275、
  `UNIQUE`=2067、`PRIMARYKEY`=1555，`code & 0xff` **全都是 19**）
  ⇒ 只比主码的话，一个 `NOT NULL` 冲突会被误报成「令牌已存在」（`ErrDuplicate`），
  调用方会以为撞号而重试/换号，**实际是数据问题**。
- **怎么做**：同包（不越权）直接用 `SQLiteStore` 的包内非导出字段 `s.db` 绕开 Go 侧，
  用裸 `INSERT` 制造三种冲突：
  1. `name` 塞 `NULL` ⇒ `NOT NULL` 冲突（1299）⇒ **必须不是**唯一性冲突；
  2. 撞 `id` ⇒ `PRIMARYKEY` 冲突（1555）⇒ **必须被认出来**；
  3. 撞 `secret_hash` ⇒ `UNIQUE` 冲突（2067）⇒ **必须被认出来**。
- **为什么是顶层测试**：它测的是 `isUniqueViolation` 这个**包内私有函数**的判定精度，
  与「两个存储实现」无关 ⇒ 不放进 `runStoreSuite`（那里跑的是两个实现共用的契约）。
- ⚠️ `OpenSQLite` 的签名是 `OpenSQLite(dsn string)`（**只有一个参数**）—— 按 brief 用法调用。

### 2.2 T45.30 —— 存储层**自己**也要在写入前归一时间（`runStoreSuite` 末尾）

- **钉住什么**：复评 B-2 / I-2。F-4 拍板的是「**服务层与两个存储实现都在写入前**把时刻归一到 UTC 整秒」，
  而 T45.28 造时刻走的是 `svc.Create` —— **服务层自己已经归一过** ⇒ 存储层那半截**从未被独立观测到**。
- **怎么绕过 Service**：`runStoreSuite` 里**单独留着 `store` 句柄**（第 112 行），
  T45.30 用 `store.Create(ctx, raw)` / `store.GetByHash(ctx, raw.SecretHash)`
  —— **完全不走 `Service`** ⇒ 归一只可能发生在存储层。
- **断言三条**：读回来的 `CreatedAt` 纳秒必须为 0、时区必须**是 `time.UTC`**、
  且必须 `Equal(time.Unix(1700000000, 0).UTC())`。
- **因为放在 `runStoreSuite` 里** ⇒ **内存实现与 SQLite 实现各跑一遍**（表驱动，同一套用例）。

## 三、四条变异的真实输出

### 3.0 做法（符合 brief §六 的全部要求）

- 副本在**仓库外**：`D:/tmp/p45-fix2/repo`（**不在 `%TEMP%` 底下**、不在仓库里）。
  用 `git archive --format=tar HEAD` 从**已提交的 HEAD** 整份导出（含 `go.mod` / `go.sum`，模块缓存共用）
  ⇒ 副本与提交出去的那份代码**同源**。
- **全程没用 `git checkout --`**：还原一律 `cp` 自 `D:/tmp/p45-fix2/pristine/`，
  再用 `md5sum` **双向比对**（pristine vs 副本）。
- 每条都**先打印锚点命中次数**（≠ 1 立即中止）—— 四条全是 **1**。
- 跑 `go test ./internal/token/ -count=1`；每次都剥掉 `OPENAI_*`
  （`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID`）。
- **跑完即删副本**（§九），未提交任何副本文件。

### 3.1 P45-M19 —— 唯一性冲突**只比主码**（新增，钉 I-1）

锚点（`internal/token/sqlite.go` 的 `isUniqueViolation` 尾部）：
`code := se.Code()` / `if code&0xff != sqliteConstraint {` / `return false` / `}`
/ `return code == sqliteConstraintPrimaryKey || code == sqliteConstraintUnique`
⇒ 换成 `code := se.Code()` / `return code&0xff == sqliteConstraint`

```
ANCHOR_HITS[M19] sqlite.go = 1
MUTATION_APPLIED[M19] sqlite.go
--- go test ./internal/token/ -count=1 (mutated M19):
exit code = 1
--- FAIL: TestSQLiteUniqueViolationIsPrecise (0.00s)
    token_test.go:333: NOT NULL 冲突被误判成唯一性冲突: constraint failed: NOT NULL constraint failed: access_token.name (1299)
FAIL
FAIL	gptrgtry/internal/token	1.513s
FAIL
--- md5 after restore:
a767cc8500fdc60f87747da2a9080e13 */d/tmp/p45-fix2/pristine/sqlite.go
a767cc8500fdc60f87747da2a9080e13 */d/tmp/p45-fix2/repo/internal/token/sqlite.go
RESTORE_IDENTICAL[M19] OK
--- go test ./internal/token/ -count=1 (restored M19):
exit code = 0
ok  	gptrgtry/internal/token	1.582s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败**（`t.Fatalf`）✅ —— 不是编译失败、不是 panic
- **命中了预期的那条用例**：**T45.29**（`TestSQLiteUniqueViolationIsPrecise`）✅
- **还原后 md5**：`a767cc85…` 双向一致 ✅ ｜ **还原后全绿**：是（rc=0）✅
- ⚠️ **不会编译失败**：`sqliteConstraintPrimaryKey` / `sqliteConstraintUnique` 两个常量留着不用
  —— Go 允许**未使用的常量**（只有未使用的局部变量与 import 才编译不过）。（实测确实编译通过。）

### 3.2 P45-M20 —— **内存实现**写入前不归一时间（新增，钉 I-2）

锚点（`internal/token/memory.go` 的 `MemoryStore.Create`）：
`// ⚠️ **写入前归一时间** —— 与 SQLite 实现(整数秒)保持同一口径。` / `t = normalizeToken(t)` **整块**删掉

```
ANCHOR_HITS[M20] memory.go = 1
MUTATION_APPLIED[M20] memory.go
--- go test ./internal/token/ -count=1 (mutated M20):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 存储层没把纳秒截掉 = 2023-11-15 06:13:20.123456789 +0800 东八区
FAIL
FAIL	gptrgtry/internal/token	1.493s
FAIL
--- md5 after restore:
0da667840fd1c69ab72dd25693b9c788 */d/tmp/p45-fix2/pristine/memory.go
0da667840fd1c69ab72dd25693b9c788 */d/tmp/p45-fix2/repo/internal/token/memory.go
RESTORE_IDENTICAL[M20] OK
--- go test ./internal/token/ -count=1 (restored M20):
exit code = 0
ok  	gptrgtry/internal/token	1.731s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败** ✅ —— 不是编译失败、不是 panic
- **命中了预期的那条用例**：**T45.30**（「存储层没把纳秒截掉」）✅
- **还原后 md5**：`0da66784…` 双向一致 ✅ ｜ **还原后全绿**：是（rc=0）✅
- ⚠️ **不会编译失败**：`normalizeToken` 在 `token.go` 里定义、`sqlite.go` 里也在用
  ⇒ 删掉内存实现这一处调用**不会**造成「未使用」。（实测确实编译通过。）
- （只有**内存实现**子测试红 —— SQLite 实现那半截没动；**SQLite 侧存储层归一仍未被钉住**，见 §四·N-D 与 §八·C1。）

### 3.3 P45-M18 —— 唯一性冲突不映射成 `ErrDuplicate`（**重跑上一轮**）

锚点（`internal/token/sqlite.go` 的 `SQLiteStore.Create`）：
`if isUniqueViolation(err) {` / `return fmt.Errorf("%w: %w", ErrDuplicate, err)` / `}` **整块**删掉

```
ANCHOR_HITS[M18] sqlite.go = 1
MUTATION_APPLIED[M18] sqlite.go
--- go test ./internal/token/ -count=1 (mutated M18):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 撞 id 的错误 = 落令牌: constraint failed: UNIQUE constraint failed: access_token.id (1555),想要 ErrDuplicate
FAIL
FAIL	gptrgtry/internal/token	1.496s
FAIL
--- md5 after restore:
a767cc8500fdc60f87747da2a9080e13 */d/tmp/p45-fix2/pristine/sqlite.go
a767cc8500fdc60f87747da2a9080e13 */d/tmp/p45-fix2/repo/internal/token/sqlite.go
RESTORE_IDENTICAL[M18] OK
--- go test ./internal/token/ -count=1 (restored M18):
exit code = 0
ok  	gptrgtry/internal/token	1.483s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败**（T45.24 错误类型断言）✅
- **命中了预期的那条用例**：**T45.24** ✅ ｜ **还原后 md5**：`a767cc85…` 一致 ✅ ｜ **还原后全绿**：rc=0 ✅
- ⇒ **本轮新加的 T45.29 没有把 M18 的红点弄丢**（T45.29 调的是 `isUniqueViolation` **本身**，
  删掉的是**映射**那段 ⇒ T45.29 仍绿，红点仍落在 T45.24）。

### 3.4 P45-M16 —— 时间不归一到 UTC 整秒（**重跑上一轮**）

锚点（`internal/token/token.go` 的 `normalizeTime`）：
`return t.UTC().Truncate(time.Second)` ⇒ 换成 `return t`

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
FAIL	gptrgtry/internal/token	1.497s
FAIL
--- md5 after restore:
4375c96e873cdc943c8b6271b0b70db7 */d/tmp/p45-fix2/pristine/token.go
4375c96e873cdc943c8b6271b0b70db7 */d/tmp/p45-fix2/repo/internal/token/token.go
RESTORE_IDENTICAL[M16] OK
--- go test ./internal/token/ -count=1 (restored M16):
exit code = 0
ok  	gptrgtry/internal/token	1.667s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败**（T45.28 口径断言）✅
- **命中了预期的那条用例**：**T45.28** ✅ ｜ **还原后 md5**：`4375c96e…` 一致 ✅ ｜ **还原后全绿**：rc=0 ✅
- ⇒ **本轮新加的 T45.30 没有把 M16 的红点弄丢**（`normalizeTime` 是唯一归一入口 ⇒ 服务层与两个存储实现**同时**失准
  ⇒ 两个子测试都红，与上一轮现象一致）。

### 3.5 四条小结

| 编号 | 锚点命中 | 红了？ | 红的原因 | 假红？ | 命中预期用例？ | 还原 md5 一致？ | 还原后全绿？ |
|---|---|---|---|---|---|---|---|
| P45-M19 | 1 | 是 | 断言失败（T45.29） | 否 | 是 ✅ | 是（`a767cc85…`） | 是（rc=0） |
| P45-M20 | 1 | 是 | 断言失败（T45.30） | 否 | 是 ✅ | 是（`0da66784…`） | 是（rc=0） |
| P45-M18 | 1 | 是 | 断言失败（T45.24） | 否 | 是 ✅ | 是（`a767cc85…`） | 是（rc=0） |
| P45-M16 | 1 | 是 | 断言失败（T45.28） | 否 | 是 ✅ | 是（`4375c96e…`） | 是（rc=0） |

⇒ **4/4 真红**，**0 条编译失败、0 条 panic**，**4/4 还原后 md5 一致且全绿**。

## 四、额外的两条探针（**不属 brief 要求的四条**，用来如实回答「存储层归一还剩哪些没被钉住」）

⚠️ 这两条**不在** brief §六 的要求里，是我**主动多跑**的，用来给 §八·C1 提供**证据**而不是猜测。
做法与 §三 相同（仓库外副本、锚点命中计数、`cp` + md5 还原）。

| 编号 | 破坏 | 期望 | 实测 | 结论 |
|---|---|---|---|---|
| **N-D** | 删掉 `SQLiteStore.Create` 的 `t = normalizeToken(t)` | 应当红 | 🟢 **绿（rc=0）** | **SQLite 侧的存储层归一仍没被钉住** |
| **N-H** | 删掉 `MemoryStore.Revoke` 的 `at = normalizeTime(at)` | 应当红 | 🟢 **绿（rc=0）** | **存储层 Revoke 路径的归一仍没被钉住** |

```
ANCHOR_HITS[N-D] sqlite.go = 1
MUTATION_APPLIED[N-D] sqlite.go
--- go test ./internal/token/ -count=1 (mutated N-D):
exit code = 0
ok  	gptrgtry/internal/token	1.588s
RESTORE_IDENTICAL[N-D] OK
--- go test ./internal/token/ -count=1 (restored N-D): exit code = 0

ANCHOR_HITS[N-H] memory.go = 1
MUTATION_APPLIED[N-H] memory.go
--- go test ./internal/token/ -count=1 (mutated N-H):
exit code = 0
ok  	gptrgtry/internal/token	1.546s
RESTORE_IDENTICAL[N-H] OK
--- go test ./internal/token/ -count=1 (restored N-H): exit code = 0
```

- **N-D 为什么还是绿的**：SQLite 的 `created_at` / `revoked_at` 是**整数秒**列
  ⇒ `t.CreatedAt.Unix()` **本来就**把纳秒截掉、读回时又 `time.Unix(sec, 0).UTC()`
  ⇒ SQLite 的 `normalizeToken` 对 `Create` 路径而言**是冗余的、观测不到**。
- **N-H 为什么还是绿的**：T45.27 走的是 `store.Revoke(ctx, id, time.Time{})`（**零值** ⇒ 被守卫挡在归一之前），
  T45.9 走的是 `svc.Revoke`（**服务层**归一好了才传给存储层）⇒ 存储层 Revoke 的归一**从未被观测**。

⇒ 这两条**不是本轮引入的问题**，而是复评 B-2 建议里的**第 1 条（Create·SQLite 侧）**与**第 2 条（Revoke）**
**在 brief 规定的范围内无法被钉住**。详见 §八·C1。

## 五、build · vet · test（真实输出，提交 `6200db3` 之后）

命令（剥掉 `OPENAI_*`）：

```bash
go build ./... && go vet ./... && env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID go test ./... -count=1
```

真实输出：

```
BUILD OK rc=0
VET OK rc=0
ok  	gptrgtry/cmd/regtest	0.596s
ok  	gptrgtry/internal/auth	0.343s
ok  	gptrgtry/internal/browserfp	0.680s
ok  	gptrgtry/internal/fingerprint	0.676s
ok  	gptrgtry/internal/gateway	0.427s
ok  	gptrgtry/internal/httpclient	0.965s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.552s
ok  	gptrgtry/internal/mailbox	1.875s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.657s
ok  	gptrgtry/internal/pool	4.822s
ok  	gptrgtry/internal/pool/authrefresh	0.263s
ok  	gptrgtry/internal/pool/errmap	0.588s
ok  	gptrgtry/internal/pool/imgquota	0.242s
ok  	gptrgtry/internal/pool/sqlite	2.832s
ok  	gptrgtry/internal/prooftoken	0.713s
ok  	gptrgtry/internal/proxy	0.253s
ok  	gptrgtry/internal/register	0.296s
ok  	gptrgtry/internal/sentinel	0.345s
ok  	gptrgtry/internal/so	0.518s
ok  	gptrgtry/internal/token	1.089s
ok  	gptrgtry/internal/totp	0.501s
ok  	gptrgtry/internal/turnstile	0.695s
ok  	gptrgtry/internal/util	0.603s
```

⇒ **build / vet / test 全绿**（**25 个包**）；P4-1~P4-4 的既有用例一个没破（`internal/gateway` 0.427s 通过）。

### 5.1 `internal/token` 的逐条用例（`go test ./internal/token/ -count=1 -v`）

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
=== RUN   TestSQLiteUniqueViolationIsPrecise
--- PASS: TestSQLiteUniqueViolationIsPrecise (0.00s)
=== RUN   TestServiceCreateIsUnique
--- PASS: TestServiceCreateIsUnique (0.00s)
=== RUN   TestServiceNeedsStore
--- PASS: TestServiceNeedsStore (0.00s)
PASS
ok  	gptrgtry/internal/token	1.564s
```

## 六、索引版 gofmt 与 md5（真实输出）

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

⚠️ `core.autocrlf=true` ⇒ 工作区是 CRLF、**索引是 LF** ⇒ 工作区跑 `gofmt -l` 会把 CRLF 文件全列出来，**那不是问题**；
上面验的是**索引版**（`git show :…`）⇒ **四个文件全部干净**。
**没有对任何文件跑 `gofmt -w`**（brief 给的两段代码本身就是 gofmt 干净的，照抄即可）。

索引版 md5（`git show :internal/token/<f> | md5sum`）：

```
token.go       bc6ebea7ae4f2ba77c8e909f2db08357
memory.go      47188f59cf270ce0e08b31365c6be064
sqlite.go      f57abd4921d3cce637a09cf01dbcc4d5
token_test.go  1484e69c92a05238f6f356537fadacc7
```

- ⚠️ **`token.go` / `memory.go` / `sqlite.go` 的 md5 与修复轮 1 报告 §二·2.0 声称的值**逐字相同**
  ⇒ **本轮一个字节都没动实现**（硬约束成立）。
- `token_test.go` 的 md5 从 `973ebed6…` 变成 `1484e69c…` ⇒ 变的是测试文件（预期内）。

**变异副本与索引版的一致性**（`git archive HEAD` 导出时按 `core.autocrlf` 落成了 CRLF，故做行尾归一后比对）：

```
token.go       index_md5=bc6ebea7ae4f2ba77c8e909f2db08357  pristine_crlf_md5=4375c96e873cdc943c8b6271b0b70db7  pristine_lf_md5=bc6ebea7ae4f2ba77c8e909f2db08357  => 一致 OK
memory.go      index_md5=47188f59cf270ce0e08b31365c6be064  pristine_crlf_md5=0da667840fd1c69ab72dd25693b9c788  pristine_lf_md5=47188f59cf270ce0e08b31365c6be064  => 一致 OK
sqlite.go      index_md5=f57abd4921d3cce637a09cf01dbcc4d5  pristine_crlf_md5=a767cc8500fdc60f87747da2a9080e13  pristine_lf_md5=f57abd4921d3cce637a09cf01dbcc4d5  => 一致 OK
token_test.go  index_md5=1484e69c92a05238f6f356537fadacc7  pristine_crlf_md5=08f34a4282b0d1edcb46df893216dee2  pristine_lf_md5=1484e69c92a05238f6f356537fadacc7  => 一致 OK
```

⇒ **变异确实跑在提交出去的那份代码上**。

## 七、约束自查（逐条对照 brief §五）

| 约束 | 自查结果 |
|---|---|
| **只许改两个文件**（`internal/token/token_test.go` + 本报告） | ✅ 代码提交 `6200db3` = **1 file changed**（`internal/token/token_test.go`）；报告单独一个提交。 |
| **实现文件一个字都不许动** | ✅ `token.go` / `memory.go` / `sqlite.go` / `schema.sql` 的索引 md5 与修复轮 1 **完全相同**（§六）。 |
| **`internal/gateway/**` 一个字都不许碰** | ✅ 提交里没有任何 `internal/gateway/` 路径。 |
| **卡片 / status.json / README.md / logs / go.mod / go.sum 不许改** | ✅ 均未出现在任何提交里（`git show --stat 6200db3` 可证）。 |
| **错误信息里不回显凭据** | ✅ 本轮新增的两段用例的失败文案只有**占位值**与时刻：`「NOT NULL 冲突被误判成唯一性冲突: %v」`、`「存储层没把纳秒截掉 = %v」`、`「存储层没归一时区 = %v」`、`「存储层归一后的时刻 = %v,想要 %v」`、`「主键冲突没被认出来: %v」` 等。⚠️ `isUniqueViolation(err)` 的 `%v` 会带出**驱动原文** —— 实测原文是 `constraint failed: NOT NULL constraint failed: access_token.name (1299)`，**只有列名，没有 id 的值**，更没有 secret/哈希（与修复轮 1 的结论一致）。 |
| **真实凭据只走环境变量 / 命令行参数** | ✅ 代码 / 测试 / 报告 / 提交信息里**零**真实邮箱、密码、token、TOTP 密钥、代理口令。测试只用占位值（`直接写存储` / `先来的` / `塞 NULL 的` / `撞哈希的` / `tok_4444444444444444`）。 |
| **测试全部离线** | ✅ `internal/token` 的测试**不发起任何网络请求**，不访问 `chatgpt.com` 或任何真实域名。T45.29 用的是 `:memory:` 库。 |
| **临时辅助工具用完即删、不提交** | ✅ 副本与脚本全在 `D:/tmp/p45-fix2/`，**跑完即删**（§九）；提交里没有任何副本文件。 |
| **不许 `git checkout --` 还原** | ✅ 还原一律 `cp` 自 `D:/tmp/p45-fix2/pristine/` + `md5sum` 双向比对（§三·3.0）。**全程零次 `git checkout --`。** |
| **`core.autocrlf=true` ⇒ 验索引版 gofmt** | ✅ `git show :internal/token/token_test.go \| gofmt -d` ⇒ **空**（§六）。**没有对任何文件跑 `gofmt -w`。** |
| **注释与文档用中文，标识符用英文；注释说「为什么」** | ✅ 两段新代码的注释全是中文，且都说明了「为什么」（为什么必须比扩展码、为什么必须绕过 Service 直连 Store）。 |
| **完工前 build·vet·test 全绿再提交** | ✅ 见 §五（提交 `6200db3` 之后重跑仍全绿）。 |
| **测试不许继承 `OPENAI_*`** | ✅ 全程 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID`。 |
| **提交信息结尾加 `Co-Authored-By`** | ✅ 代码提交与报告提交都带。 |
| **提交只许显式列文件，不许 `git add -A`** | ✅ `git add internal/token/token_test.go` + `git commit -F <msg> -- internal/token/token_test.go`；报告提交亦为显式路径。**零次 `git add -A` / `git add .`。** |

## 八、顾虑清单（修复轮 2）

### C1（中）：**存储层的归一还剩两处没被任何用例钉住** —— 属**范围**问题，**实现是对的**

- 事实（**实测**，见 §四）：本轮补的 T45.30 钉住了**内存实现 `Create`** 的写入前归一（P45-M20 真红），
  但下面两处**依然全绿**：
  - **N-D**：删掉 `SQLiteStore.Create` 的 `t = normalizeToken(t)` ⇒ 测试**全绿**。
    原因：SQLite 的时间列是**整数秒** ⇒ `t.CreatedAt.Unix()` 本来就把纳秒截掉、读回又 `time.Unix(sec, 0).UTC()`
    ⇒ SQLite 的 `normalizeToken` 在 `Create` 路径上**是冗余的、观测不到**。
  - **N-H**：删掉 `MemoryStore.Revoke` 的 `at = normalizeTime(at)` ⇒ 测试**全绿**。
    原因：T45.27 走 `store.Revoke(ctx, id, time.Time{})`（**零值** ⇒ 被守卫挡在归一之前），
    T45.9 走 `svc.Revoke`（**服务层**归一好了才传给存储层）⇒ 存储层 Revoke 的归一**从未被观测**。
- 为什么**没顺手补掉**：brief §四 **逐字给定**了本轮要加的两段代码与插入位置，
  且 §三 的允许改动面写的是「`internal/token/token_test.go` 加**两段**测试」。
  ⇒ 本轮按 brief 执行，**没有自行加第三段**。
  （另：复评 B-2 建议的第 1 条「Create 路径 SQLite 侧」在 brief 规定的范围内**客观上钉不住** ——
  SQLite 的整数秒列会替它「兜住」。）
- **交协调方拍板**（三选一）：
  1. **接受现状**：F-4 的实际风险只剩「两个实现对不齐」这一个方向，而**内存实现**已被 T45.30 钉住
     ⇒ **最坏情况**是 SQLite 侧多一次 `Truncate`（无害）—— 风险已足够低。
  2. **再开一个很短的修复轮**：在 `runStoreSuite` 里补一条 `store.Revoke(ctx, id, 带纳秒的时刻)`
     ⇒ 读回 `RevokedAt` 必须 UTC 整秒（这条能钉住 N-H）；
     SQLite 的 `Create` 侧则**钉不住**（整数秒列）—— 若要钉它，得让 `CreatedAt` 走**非整数秒**的存储口径，
     那属于**改实现**，超出本卡范围。
  3. **把 `normalizeToken` / `normalizeTime` 的冗余讨论并入 P5-1**（共享存储）一起拍板
     —— 那里本来就要照抄 `Store` 契约。

### C2（低）：T45.29 直接用了包内非导出字段 `s.db`

- `SQLiteStore.db` 是**包内私有**字段，测试与实现**同包** ⇒ **不越权**（brief §四·② 已确认）。
- 但它把测试与「存储实现的具体形状」耦合在了一起：若将来把 `SQLiteStore` 改成包装另一个驱动、
  或把 `db` 改名，这条用例需要改写。
- ⇒ **未改动**（照抄 brief）。**影响很小**（同包测试，改名时顺手改即可）。

### C3（记录）：复评的 5 条 Minor 本轮**未处理**

- B-3（T45.27 的 `live.Revoked()` 恒真）、B-4（`isSecretHash` 的「小写 / 字符集」没钉住）、
  B-5（`normalizeTime` 零值守卫的注释因果说重了）、B-6（`ErrDuplicate` 的 `==` / 文本两实现不一致）、
  B-7（零值 `CreatedAt` 在 SQLite 里写成 `-62135596800`）
  —— **全部不在 brief 规定的本轮范围内**，本轮**一条都没动**。
- ⇒ B-5 是一条**注释与事实不符**的问题（不修会误导后来者），**建议协调方在下一轮顺手改掉**（改注释，不改行为）。
  B-6 与 B-7 需要**人工拍板**（已在复评的「需要拍板」清单里，仍未决）。

### C4（记录）：本轮**没有**动 `internal/gateway/**`，也没有动卡片状态

- 按 brief §三，本轮**只**改测试与报告；卡片 `docs/orchestration/tasks/P4-5.md` 的
  `status` / `stage` / `agent` / `commit` / `fix_round` 字段，以及 `status.json` / `README.md` / `logs/**`
  ⇒ **全部未改**（由协调方改）。

## 九、清理与交付（修复轮 2）

- **副本已删**：`D:/tmp/p45-fix2/`（含 `repo/`、`pristine/`、`logs/`、`mutate.py`、`probe.py`）**已整目录删除**。
- **仓库里没有任何临时文件**：`git status --short` 除本报告文件外为空。
- **提交**：
  - 代码：`6200db3`（**只含** `internal/token/token_test.go`）
  - 报告：本节（追加进 `docs/orchestration/reports/P4-5-task1-report.md`，独立提交）

---

# 修复轮 3（Task 1）—— 把「吊销时刻」的存储层归一钉住

> **执行者**：Claude Code（Task 1 实施者，修复轮 3）
> **日期**：2026-12-03
> **工作树**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
> **分支**：`worktree-feature+p2-imgapi-fingerprint-templates`
> **开工 HEAD**：`d744633`（协调方「P4-5 修复轮 2 交回 —— 进修复轮 3,补吊销时刻的归一用例」那次提交）
> **代码提交**：`2468658`（`test(token): 钉住「吊销时刻」在存储层的归一`）
> **状态**：**DONE_WITH_CONCERNS**
> （brief §四 的要求**已 100% 达成**；§八 的两条**都不是缺陷、都不需要改代码**，
> 是已被 `deferred-minors.md` 的 M494 / M495 覆盖的**参考信息** ⇒ **不需要再开一轮**）
>
> ⚠️ 本节是**追加**，上文的实施报告原样保留。
> ⚠️ 本轮**只补测试**：实现文件（`token.go` / `memory.go` / `sqlite.go` / `schema.sql`）**一个字都没动**
> （§六 的索引版 md5 可证：三个实现文件的 md5 与修复轮 1 声称的值**逐字相同**）。

## 一、改了什么

**只动了一个文件**：`internal/token/token_test.go`（+30 行，0 行删除）。
本轮**没有**碰 `internal/token/token.go` / `memory.go` / `sqlite.go` / `schema.sql`，
**没有**碰 `internal/gateway/**`，**没有**碰 `go.mod` / `go.sum` / 卡片 / `status.json` / `logs/`。

| 位置 | 加了什么 | 钉住哪条 |
|---|---|---|
| `runStoreSuite` **末尾**（T45.30 那三句 `readRaw.CreatedAt` 断言**之后**、函数收尾 `}` **之前**） | **T45.31** —— 落一条令牌，再**直连 Store** 用带纳秒、带非 UTC 时区的时刻吊销 | **N-H**（内存侧 `Revoke` 的 `at = normalizeTime(at)`）⇒ 补上 L24「两个存储实现在写入前归一」在**吊销路径**上的缺口 |

代码**逐字照抄** brief §四 的参考实现（未改变量名、注释、断言顺序、缩进）。

## 二、T45.31 的说明

- **钉住什么**：上一轮顾虑 C1 的 **N-H**。
  内存实现的 `Revoke` 存的是**原始时刻**（`t.RevokedAt = at`），SQLite 实现存的是 `at.Unix()`（**整数秒**）
  ⇒ **删掉内存那一行归一，两个实现就会分叉**（内存留纳秒 + 本地时区，SQLite 是整秒 UTC）
  ⇒ **违反 L24「两个存储实现在写入前归一」** ⇒ 这是**真缺口**，本轮补掉。
- **怎么绕过 Service**：**完全不走 `Service`** —— 用 `runStoreSuite` 里单独留着的 `store` 句柄：
  `store.Create(ctx, revokeRaw)` → `store.Revoke(ctx, revokeRaw.ID, revokeAt)` → `store.GetByHash(ctx, revokeRaw.SecretHash)`。
  走 Service 的话归一在服务层（`Service.Revoke` 里的 `normalizeTime(s.now())`）就做完了，
  **存储层那半截永远不会被观测到** —— 这正是要补的缺口。
- **造的时刻**：`time.Unix(1700000002, 987654321).In(time.FixedZone("东八区", 8*3600))`
  ⇒ **既带纳秒、又是非 UTC 时区**（两个维度都验）。
- **三条断言**：读回来的 `RevokedAt` 纳秒必须为 0、时区必须**是 `time.UTC`**、
  且必须 `Equal(time.Unix(1700000002, 0).UTC())`。
- **为什么两个实现都会跑它**：T45.31 塞在**共享的 `runStoreSuite`** 里
  ⇒ `TestStoreSuite/内存实现` 与 `TestStoreSuite/SQLite_实现` **各跑一遍**
  ⇒ 它同时钉住「**两个实现在吊销时刻上等价**」（内存与 SQLite 读回来的 `RevokedAt` 必须完全一致）。
- ⚠️ 断言文案里只有**占位值**（`直接吊销` / `tok_6666666666666666`）与时刻，**不含** secret / 哈希 / id 的真实值。

## 三、五条变异的真实输出

### 3.0 做法（符合 brief §六 的全部要求）

- 副本在**仓库外**：`D:/tmp/p45-fix3/repo`（**不在 `%TEMP%` 底下**、不在仓库里）。
  用 `git archive --format=tar HEAD` 从**已提交的 HEAD** 整份导出（含 `go.mod` / `go.sum`，模块缓存共用）
  ⇒ 副本与提交出去的那份代码**同源**。
- **全程没用 `git checkout --`**：还原一律 `cp` 自 `D:/tmp/p45-fix3/pristine/`，
  再用 `md5sum` **双向比对**（pristine vs 副本）。
- 每条都**先打印锚点命中次数**（≠ 1 立即中止）—— 五条全是 **1**。
- 跑 `go test ./internal/token/ -count=1`；每次都剥掉 `OPENAI_*`
  （`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID`）。
- **跑完即删副本**（§九），未提交任何副本文件。

### 3.1 P45-M21 —— **内存实现吊销时刻不归一**（新增，钉 N-H）

锚点（`internal/token/memory.go` 的 `MemoryStore.Revoke`）：
`// ⚠️ **写入前归一时间** —— 与 SQLite 实现(整数秒)保持同一口径。` / `at = normalizeTime(at)` **整块**删掉

```
ANCHOR_HITS[M21] memory.go = 1
MUTATION_APPLIED[M21] memory.go
--- go test ./internal/token/ -count=1 (mutated M21):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 存储层没把吊销时刻的纳秒截掉 = 2023-11-15 06:13:22.987654321 +0800 东八区
FAIL
FAIL	gptrgtry/internal/token	1.601s
FAIL
--- md5 after restore:
0da667840fd1c69ab72dd25693b9c788 */d/tmp/p45-fix3/pristine/memory.go
0da667840fd1c69ab72dd25693b9c788 */d/tmp/p45-fix3/repo/internal/token/memory.go
RESTORE_IDENTICAL[M21] OK
--- go test ./internal/token/ -count=1 (restored M21):
exit code = 0
ok  	gptrgtry/internal/token	1.583s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败**（`t.Fatalf`）✅ —— 不是编译失败、不是 panic
- **命中了预期的那条用例**：**T45.31**（「存储层没把吊销时刻的纳秒截掉」）✅
- **还原后 md5**：`0da66784…` 双向一致 ✅ ｜ **还原后全绿**：是（rc=0）✅
- ⚠️ **锚点只有一处命中**：`Create` 那处是 `t = normalizeToken(t)`，`Revoke` 那处才是 `at = normalizeTime(at)`
  ⇒ 命中数 = 1 ✅（脚本按**行**定位目标调用，并连带删掉紧邻的注释行）。
- ⚠️ **不会编译失败**：`normalizeTime` 在 `token.go` 里定义、`sqlite.go` 里也在用
  ⇒ 删掉内存实现这一处调用**不会**造成「未使用」。（实测确实编译通过。）
- ⚠️ **只对内存实现有红**：SQLite 侧写的是 `at.Unix()`（整数秒）⇒ 那一侧天然是整秒 UTC
  ⇒ **那不是缺陷，是冗余**（已记 `deferred-minors.md` **M494**，待 P5-1 拍板）。

### 3.2 P45-M19 —— 唯一性冲突**只比主码**（重跑上一轮）

锚点（`internal/token/sqlite.go` 的 `isUniqueViolation` 尾部）：
`code := se.Code()` / `if code&0xff != sqliteConstraint {` / `return false` / `}`
/ `return code == sqliteConstraintPrimaryKey || code == sqliteConstraintUnique`
⇒ 换成 `code := se.Code()` / `return code&0xff == sqliteConstraint`

```
ANCHOR_HITS[M19] sqlite.go = 1
MUTATION_APPLIED[M19] sqlite.go
--- go test ./internal/token/ -count=1 (mutated M19):
exit code = 1
--- FAIL: TestSQLiteUniqueViolationIsPrecise (0.00s)
    token_test.go:363: NOT NULL 冲突被误判成唯一性冲突: constraint failed: NOT NULL constraint failed: access_token.name (1299)
FAIL
FAIL	gptrgtry/internal/token	1.652s
FAIL
--- md5 after restore:
a767cc8500fdc60f87747da2a9080e13 */d/tmp/p45-fix3/pristine/sqlite.go
a767cc8500fdc60f87747da2a9080e13 */d/tmp/p45-fix3/repo/internal/token/sqlite.go
RESTORE_IDENTICAL[M19] OK
--- go test ./internal/token/ -count=1 (restored M19):
exit code = 0
ok  	gptrgtry/internal/token	1.513s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败** ✅ —— 不是编译失败、不是 panic
- **命中了预期的那条用例**：**T45.29** ✅ ｜ **还原后 md5**：`a767cc85…` 一致 ✅ ｜ **还原后全绿**：rc=0 ✅
- ⇒ **加 T45.31 没有把 M19 的红点弄丢**（行号从 333 挪到 363，用例本身不变）。

### 3.3 P45-M20 —— **内存实现**写入前不归一时间（重跑上一轮）

锚点（`internal/token/memory.go` 的 `MemoryStore.Create`）：
`// ⚠️ **写入前归一时间** —— 与 SQLite 实现(整数秒)保持同一口径。` / `t = normalizeToken(t)` **整块**删掉

```
ANCHOR_HITS[M20] memory.go = 1
MUTATION_APPLIED[M20] memory.go
--- go test ./internal/token/ -count=1 (mutated M20):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 存储层没把纳秒截掉 = 2023-11-15 06:13:20.123456789 +0800 东八区
FAIL
FAIL	gptrgtry/internal/token	1.610s
FAIL
--- md5 after restore:
0da667840fd1c69ab72dd25693b9c788 */d/tmp/p45-fix3/pristine/memory.go
0da667840fd1c69ab72dd25693b9c788 */d/tmp/p45-fix3/repo/internal/token/memory.go
RESTORE_IDENTICAL[M20] OK
--- go test ./internal/token/ -count=1 (restored M20):
exit code = 0
ok  	gptrgtry/internal/token	1.492s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败** ✅ ｜ **命中预期用例**：**T45.30** ✅
- **还原后 md5**：`0da66784…` 一致 ✅ ｜ **还原后全绿**：rc=0 ✅
- ⇒ **加 T45.31 没有把 M20 的红点弄丢**（T45.31 在 T45.30 之后，M20 仍先红在 T45.30）。

### 3.4 P45-M18 —— 唯一性冲突不映射成 `ErrDuplicate`（重跑上一轮）

锚点（`internal/token/sqlite.go` 的 `SQLiteStore.Create`）：
`if isUniqueViolation(err) {` / `return fmt.Errorf("%w: %w", ErrDuplicate, err)` / `}` **整块**删掉

```
ANCHOR_HITS[M18] sqlite.go = 1
MUTATION_APPLIED[M18] sqlite.go
--- go test ./internal/token/ -count=1 (mutated M18):
exit code = 1
--- FAIL: TestStoreSuite (0.00s)
    --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
        token_test.go:91: 撞 id 的错误 = 落令牌: constraint failed: UNIQUE constraint failed: access_token.id (1555),想要 ErrDuplicate
FAIL
FAIL	gptrgtry/internal/token	1.638s
FAIL
--- md5 after restore:
a767cc8500fdc60f87747da2a9080e13 */d/tmp/p45-fix3/pristine/sqlite.go
a767cc8500fdc60f87747da2a9080e13 */d/tmp/p45-fix3/repo/internal/token/sqlite.go
RESTORE_IDENTICAL[M18] OK
--- go test ./internal/token/ -count=1 (restored M18):
exit code = 0
ok  	gptrgtry/internal/token	1.615s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败**（T45.24 错误类型断言）✅
- **命中了预期的那条用例**：**T45.24** ✅ ｜ **还原后 md5**：`a767cc85…` 一致 ✅ ｜ **还原后全绿**：rc=0 ✅
- ⇒ **加 T45.31 没有把 M18 的红点弄丢**。

### 3.5 P45-M16 —— 时间不归一到 UTC 整秒（重跑上一轮）

锚点（`internal/token/token.go` 的 `normalizeTime`）：
`return t.UTC().Truncate(time.Second)` ⇒ 换成 `return t`

```
ANCHOR_HITS[M16] token.go = 1
MUTATION_APPLIED[M16] token.go
--- go test ./internal/token/ -count=1 (mutated M16):
exit code = 1
--- FAIL: TestStoreSuite (0.01s)
    --- FAIL: TestStoreSuite/内存实现 (0.00s)
        token_test.go:88: 创建时刻带纳秒 = 2023-11-15 06:13:20.123456789 +0800 东八区
    --- FAIL: TestStoreSuite/SQLite_实现 (0.01s)
        token_test.go:91: 创建时刻带纳秒 = 2023-11-15 06:13:20.123456789 +0800 东八区
FAIL
FAIL	gptrgtry/internal/token	1.513s
FAIL
--- md5 after restore:
4375c96e873cdc943c8b6271b0b70db7 */d/tmp/p45-fix3/pristine/token.go
4375c96e873cdc943c8b6271b0b70db7 */d/tmp/p45-fix3/repo/internal/token/token.go
RESTORE_IDENTICAL[M16] OK
--- go test ./internal/token/ -count=1 (restored M16):
exit code = 0
ok  	gptrgtry/internal/token	1.569s
```

- **锚点命中次数**：1 ✅ ｜ **红了**：是 ✅ ｜ **红的原因**：**断言失败**（T45.28 口径断言）✅
- **命中了预期的那条用例**：**T45.28** ✅ ｜ **还原后 md5**：`4375c96e…` 一致 ✅ ｜ **还原后全绿**：rc=0 ✅
- ⇒ **加 T45.31 没有把 M16 的红点弄丢**（`normalizeTime` 是唯一归一入口 ⇒ 服务层与两个存储实现**同时**失准
  ⇒ 两个子测试都红，与前两轮现象一致）。

### 3.6 五条小结

| 编号 | 锚点命中 | 红了？ | 红的原因 | 假红？ | 命中预期用例？ | 还原 md5 一致？ | 还原后全绿？ |
|---|---|---|---|---|---|---|---|
| P45-M21 | 1 | 是 | 断言失败（T45.31） | 否 | 是 ✅ | 是（`0da66784…`） | 是（rc=0） |
| P45-M19 | 1 | 是 | 断言失败（T45.29） | 否 | 是 ✅ | 是（`a767cc85…`） | 是（rc=0） |
| P45-M20 | 1 | 是 | 断言失败（T45.30） | 否 | 是 ✅ | 是（`0da66784…`） | 是（rc=0） |
| P45-M18 | 1 | 是 | 断言失败（T45.24） | 否 | 是 ✅ | 是（`a767cc85…`） | 是（rc=0） |
| P45-M16 | 1 | 是 | 断言失败（T45.28） | 否 | 是 ✅ | 是（`4375c96e…`） | 是（rc=0） |

⇒ **5/5 真红**，**0 条编译失败、0 条 panic**，**5/5 还原后 md5 一致且全绿**。

## 四、额外的两条探针（**不属 brief 要求的五条**，用来给协调方的裁定补上实测证据）

⚠️ 这两条**不在** brief §六 的要求里，是我**主动多跑**的 —— 目的是验证「协调方对 N-D 的裁定」是否也适用于
**同一文件里的另一处**，以及服务层那一层归一是否也观测得到。
做法与 §三 相同（仓库外副本、锚点命中计数、`cp` + md5 还原、全程没用 `git checkout --`）。

| 编号 | 破坏 | 实测 | 结论 |
|---|---|---|---|
| **N-D2** | 删掉 `SQLiteStore.Revoke` 的 `at = normalizeTime(at)` | 🟢 **绿（rc=0）** | **与 N-D 完全同类**：SQLite 写的是 `at.Unix()`（整数秒）⇒ **客观冗余、钉不住** ⇒ **不是缺陷** ⇒ 与协调方 **M494** 的裁定一致（M494 已同时列了 `Create` / `Revoke` 两处） |
| **N-I** | 把 `Service.Revoke` 的 `s.store.Revoke(ctx, id, normalizeTime(s.now()))` 换成 `s.store.Revoke(ctx, id, s.now())` | 🟢 **绿（rc=0）** | 对**当前两个实现**同样**观测不到**（存储层会再归一一次）⇒ **不是缺陷**；但它是**第三方 `Store` 实现的护栏** ⇒ 见 §八·C2 |

```
ANCHOR_HITS[N-D2] sqlite.go = 1
MUTATION_APPLIED[N-D2] sqlite.go
--- go test ./internal/token/ -count=1 (mutated N-D2):
exit code = 0
ok  	gptrgtry/internal/token	1.675s
RESTORE_IDENTICAL[N-D2] OK
--- go test ./internal/token/ -count=1 (restored N-D2): exit code = 0

ANCHOR_HITS[N-I] token.go = 1
MUTATION_APPLIED[N-I] token.go
--- go test ./internal/token/ -count=1 (mutated N-I):
exit code = 0
ok  	gptrgtry/internal/token	1.514s
RESTORE_IDENTICAL[N-I] OK
--- go test ./internal/token/ -count=1 (restored N-I): exit code = 0
```

⇒ **N-D2 给 M494 补上了 `Revoke` 侧的实测证据**（M494 原文只给了 `Create` 侧的论证）。

## 五、build · vet · test（真实输出，提交 `2468658` 之后）

命令（剥掉 `OPENAI_*`）：

```bash
go build ./... && go vet ./... && env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID go test ./... -count=1
```

真实输出：

```
BUILD OK rc=0
VET OK rc=0
ok  	gptrgtry/cmd/regtest	0.637s
ok  	gptrgtry/internal/auth	0.280s
ok  	gptrgtry/internal/browserfp	0.697s
ok  	gptrgtry/internal/fingerprint	0.685s
ok  	gptrgtry/internal/gateway	0.411s
ok  	gptrgtry/internal/httpclient	0.832s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.481s
ok  	gptrgtry/internal/mailbox	1.918s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.672s
ok  	gptrgtry/internal/pool	4.803s
ok  	gptrgtry/internal/pool/authrefresh	0.232s
ok  	gptrgtry/internal/pool/errmap	0.559s
ok  	gptrgtry/internal/pool/imgquota	0.209s
ok  	gptrgtry/internal/pool/sqlite	2.928s
ok  	gptrgtry/internal/prooftoken	0.803s
ok  	gptrgtry/internal/proxy	0.236s
ok  	gptrgtry/internal/register	0.313s
ok  	gptrgtry/internal/sentinel	0.347s
ok  	gptrgtry/internal/so	0.512s
ok  	gptrgtry/internal/token	1.124s
ok  	gptrgtry/internal/totp	0.497s
ok  	gptrgtry/internal/turnstile	0.723s
ok  	gptrgtry/internal/util	0.630s
```

⇒ **build / vet / test 全绿**（**25 个包** = 23 个有测试 + 2 个无测试）；
P4-1~P4-4 的既有用例一个没破（`internal/gateway` 0.411s 通过）。

### 5.1 `internal/token` 的逐条用例（`go test ./internal/token/ -count=1 -v`）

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
=== RUN   TestSQLiteUniqueViolationIsPrecise
--- PASS: TestSQLiteUniqueViolationIsPrecise (0.00s)
=== RUN   TestServiceCreateIsUnique
--- PASS: TestServiceCreateIsUnique (0.00s)
=== RUN   TestServiceNeedsStore
--- PASS: TestServiceNeedsStore (0.00s)
PASS
ok  	gptrgtry/internal/token	1.651s
```

## 六、索引版 gofmt 与 md5（真实输出）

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

⚠️ `core.autocrlf=true` ⇒ 工作区是 CRLF、**索引是 LF** ⇒ 工作区跑 `gofmt -l` 会把 CRLF 文件全列出来，**那不是问题**；
上面验的是**索引版**（`git show :…`）⇒ **四个文件全部干净**。
**没有对任何文件跑 `gofmt -w`**（brief 给的代码本身就是 gofmt 干净的，照抄即可）。

索引版 md5（`git show :internal/token/<f> | md5sum`）：

```
token.go       bc6ebea7ae4f2ba77c8e909f2db08357
memory.go      47188f59cf270ce0e08b31365c6be064
sqlite.go      f57abd4921d3cce637a09cf01dbcc4d5
token_test.go  adce2ea94dda9b088235ac288b470a75
```

- ⚠️ **`token.go` / `memory.go` / `sqlite.go` 的 md5 与修复轮 1、修复轮 2 报告声称的值**逐字相同
  ⇒ **本轮一个字节都没动实现**（硬约束成立）。
- `token_test.go` 的 md5 从 `1484e69c…`（修复轮 2）变成 `adce2ea9…` ⇒ 变的是测试文件（预期内）。

**变异副本与索引版的一致性**（`git archive HEAD` 导出时按 `core.autocrlf` 落成了 CRLF，故做行尾归一后比对）：

```
token.go       index_md5=bc6ebea7ae4f2ba77c8e909f2db08357  pristine_crlf_md5=4375c96e873cdc943c8b6271b0b70db7  pristine_lf_md5=bc6ebea7ae4f2ba77c8e909f2db08357  => 一致 OK
memory.go      index_md5=47188f59cf270ce0e08b31365c6be064  pristine_crlf_md5=0da667840fd1c69ab72dd25693b9c788  pristine_lf_md5=47188f59cf270ce0e08b31365c6be064  => 一致 OK
sqlite.go      index_md5=f57abd4921d3cce637a09cf01dbcc4d5  pristine_crlf_md5=a767cc8500fdc60f87747da2a9080e13  pristine_lf_md5=f57abd4921d3cce637a09cf01dbcc4d5  => 一致 OK
token_test.go  index_md5=adce2ea94dda9b088235ac288b470a75  pristine_crlf_md5=89e569736637fc22c7af8466db777b38  pristine_lf_md5=adce2ea94dda9b088235ac288b470a75  => 一致 OK
```

⇒ **变异确实跑在提交出去的那份代码上**。

## 七、约束自查（逐条对照 brief §五）

| 约束 | 自查结果 |
|---|---|
| **只许改两个文件**（`internal/token/token_test.go` + 本报告） | ✅ 代码提交 `2468658` = **1 file changed**（`internal/token/token_test.go`）；报告单独一个提交。 |
| **实现文件一个字都不许动** | ✅ `token.go` / `memory.go` / `sqlite.go` / `schema.sql` 的索引 md5 与修复轮 1 **完全相同**（§六）。 |
| **`internal/gateway/**` 一个字都不许碰** | ✅ 提交里没有任何 `internal/gateway/` 路径。 |
| **卡片 / status.json / README.md / logs / go.mod / go.sum 不许改** | ✅ 均未出现在任何提交里（`git show --stat 2468658` 可证）。 |
| **错误信息里不回显凭据** | ✅ T45.31 的失败文案只有**占位值**与时刻：`「落待吊销的令牌: %v」`、`「直接吊销: %v」`、`「读回被吊销的令牌: %v」`、`「存储层没把吊销时刻的纳秒截掉 = %v」`、`「存储层没把吊销时刻的时区归到 UTC = %v」`、`「存储层归一后的吊销时刻 = %v,想要 %v」` —— **不含 secret / 哈希 / id 的值**。 |
| **真实凭据只走环境变量 / 命令行参数** | ✅ 代码 / 测试 / 报告 / 提交信息里**零**真实邮箱、密码、token、TOTP 密钥、代理口令。测试只用占位值（`直接吊销` / `tok_6666666666666666`）。 |
| **测试全部离线** | ✅ `internal/token` 的测试**不发起任何网络请求**，不访问 `chatgpt.com` 或任何真实域名。 |
| **临时辅助工具用完即删、不提交** | ✅ 副本与脚本全在 `D:/tmp/p45-fix3/`，**跑完即删**（§九）；提交里没有任何副本文件。 |
| **不许 `git checkout --` 还原** | ✅ 还原一律 `cp` 自 `D:/tmp/p45-fix3/pristine/` + `md5sum` 双向比对（§三·3.0）。**全程零次 `git checkout --`。** |
| **`core.autocrlf=true` ⇒ 验索引版 gofmt** | ✅ `git show :internal/token/token_test.go \| gofmt -d` ⇒ **空**（§六）。**没有对任何文件跑 `gofmt -w`。** |
| **注释与文档用中文，标识符用英文；注释说「为什么」** | ✅ T45.31 的注释全是中文，且说明了「为什么」（为什么必须直连 Store —— 走 Service 归一在服务层就做完了）。 |
| **完工前 build·vet·test 全绿再提交** | ✅ 见 §五（提交 `2468658` 之后重跑仍全绿）。 |
| **测试不许继承 `OPENAI_*`** | ✅ 全程 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCOUNT_ID`。 |
| **提交信息结尾加 `Co-Authored-By`** | ✅ 代码提交与报告提交都带。 |
| **提交只许显式列文件，不许 `git add -A`** | ✅ `git add internal/token/token_test.go` + `git commit -F <msg> -- internal/token/token_test.go`；报告提交亦为显式路径。**零次 `git add -A` / `git add .`。** |

## 八、顾虑清单（修复轮 3）

> **两条都不是缺陷、都不需要改代码**，也**不需要再开一轮** —— 它们已被 `deferred-minors.md` 的
> **M494 / M495** 覆盖；这里如实列出，是给 **P5-1** 的参考信息。

### C1（记录，不需动作）：SQLite 侧 `Revoke` 的归一调用与 N-D **完全同类**

- **实测**（§四·N-D2）：删掉 `SQLiteStore.Revoke` 的 `at = normalizeTime(at)` ⇒ 测试**依然全绿**。
- **原因**：SQLite 写的是 `at.Unix()`（**整数秒**）⇒ 那一行归一**客观冗余、钉不住**。
- ⇒ 与协调方对 **N-D** 的裁定**完全一致**，且 `deferred-minors.md` **M494 的标题已同时列了
  `Create` / `Revoke` 两处** ⇒ **不需要新记一条**。
  本轮只是给 M494 **补上了 `Revoke` 侧的实测证据**（M494 原文的论证只落在 `Create` 侧）。

### C2（记录，建议 P5-1 留意）：服务层 `Service.Revoke` 的归一对当前两个实现**同样观测不到**

- **实测**（§四·N-I）：把 `s.store.Revoke(ctx, id, normalizeTime(s.now()))` 换成
  `s.store.Revoke(ctx, id, s.now())` ⇒ 测试**依然全绿**。
- **原因**：存储层会再归一一次 ⇒ 对**当前两个实现**它是冗余的。
- **但它不是「没用」**：它是对**将来 P5-1 的第三方 `Store` 实现**的**护栏**
  —— 若那个实现**不**在写入前归一，服务层这一层就是唯一的归一点。
- ⇒ **建议**（不改本卡任何代码）：P5-1 写 Postgres 实现时，**仍要自己在写入前归一**，
  别依赖服务层；并把这条写进 **M495** 要补的 `Store` 契约注释
  （M495 本来就要补「`Revoke` 的写入前归一到 UTC 整秒」这一条 ⇒ **恰好覆盖**）。
- ⚠️ 本轮**未改任何实现或契约注释**（brief 的硬约束是「只补测试，不改实现」）。

### C3（记录）：复评的 5 条 Minor（B-3~B-7）本轮**未动**

- 协调方已记进 `deferred-minors.md`（**M489~M493**）⇒ 本轮**一条都没碰**，也**不需要**碰。

### C4（记录）：本轮**没有**动 `internal/gateway/**`，也没有动卡片状态

- 按 brief §三，本轮**只**改测试与报告；卡片 `docs/orchestration/tasks/P4-5.md` 的
  `status` / `stage` / `agent` / `commit` / `fix_round` 字段，以及 `status.json` / `README.md` / `logs/**`
  ⇒ **全部未改**（由协调方改）。

## 九、清理与交付（修复轮 3）

- **副本已删**：`D:/tmp/p45-fix3/`（含 `repo/`、`pristine/`、`logs/`、`mutate.py`、`probe.py`）**已整目录删除**。
- **仓库里没有任何临时文件**：`git status --short` 除本报告文件外为空。
- **提交**：
  - 代码：`2468658`（**只含** `internal/token/token_test.go`）
  - 报告：本节（追加进 `docs/orchestration/reports/P4-5-task1-report.md`，独立提交）
