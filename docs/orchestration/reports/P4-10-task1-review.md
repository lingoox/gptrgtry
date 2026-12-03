# P4-10 · Task 1 评审 —— `cmd/gateway/usage.go`（网关的用量查询命令）

- **评审对象**：commit `8a1f95d`（BASE = `fe7334f`）
- **评审者**：任务评审者（独立复核，未复用实现者的自证结论）
- **评审时间**：2026-12-03
- **一句话结论**：**规格符合性 ✅ · 质量 Approved** —— 交付就是 brief/方案要求的那一个东西，十条性质全部被真断言覆盖，独立变异复核全部能红，**0 条 Critical / 0 条 Important**，5 条 Minor（**全部「不必进修复循环」**，留给 X-4 的整枝 triage）。

---

## 一、规格符合性（逐条对着 brief 与方案核）

### 1.1 交付物与形状

| brief/方案要求 | 实际 | 结论 |
|---|---|---|
| 新建 `cmd/gateway/usage.go`，**逐字照抄 §3.1** | sha1 = `dff0dff615376b831896acdef8e404ee04ec86c9`（评审者**独立重算**，与方案 §十 记录的 `dff0dff61537` 一致） | ✅ |
| 新建 `cmd/gateway/usage_test.go`（T50.1~T50.10） | 10 个测试函数 + 5 个夹具，全在 `usage_test.go` | ✅ |
| 改 `cmd/gateway/main.go` **五处**，逐字照抄 §3.2 | 评审者**独立程序化比对**：§3.2 的 **8 个 ```go 代码块全部逐字出现在 `main.go` 里** | ✅ |
| 不许 import `internal/usage` | `usage.go` 的 import 只有 7 个：`context`/`errors`/`fmt`/`io`/`strings`/`internal/gateway`/`internal/token` | ✅ |
| `runUsage` 不收 `stderr` | `cmd/gateway/usage.go:23` `func runUsage(ctx context.Context, cmd *command, stdout io.Writer) error` | ✅ |
| `usage` 没有二级动作（L9） | `parseCommand` 里摘二级动作的那段仍只对 `cmdToken` 生效（diff 未触碰） | ✅ |
| 不许改清单（`internal/**`、`main_test.go`、`token*.go`、`import*.go`、`worker*.go`、`config/gateway.example.conf`、`go.mod`/`go.sum`） | `git show --stat 8a1f95d` = **恰好 4 个文件**（`usage.go` / `usage_test.go` / `main.go` / 报告），其余一个字节没动 | ✅ |
| 显式 pathspec 提交 | `git commit ... -- cmd/gateway/usage.go cmd/gateway/usage_test.go cmd/gateway/main.go` | ✅ |
| 复用 `token_test.go` 里的 `fieldOf` / `openTokenSvc` / `tokenDBPath`，不许重抄 | `usage_test.go` 全部复用，未重抄 | ✅ |
| 一律同步查询，不引入 `time.Sleep` | 无 `Sleep`（`time` 只用于 `time.Now()` 造用量时刻） | ✅ |
| 凭据一律占位 | 只有 `placeholder-access-token` 与本地临时造的假令牌 | ✅ |

### 1.2 方案 §五 的十条性质（**函数名由实现者自定，只核性质是否被真覆盖**）

| # | 性质 | 落在哪个用例（`usage_test.go`） | 断言形态 | 覆盖 |
|---|---|---|---|---|
| T50.1 | 四个数字对得上 | `TestUsageSummaryMatchesRecordedEvents`（:92） | 逐字段**等值**断言 `3/2/1/5`（用 `fieldOf` 取值，缺行即 `t.Fatalf`） | ✅ |
| T50.2 | 吊销的令牌也查得到（L3） | `TestUsageFindsRevokedToken`（:131） | `svc.Revoke` 之后断言 **err == nil** 且 `requests=1`/`images=2` | ✅ |
| T50.3 | 输出里没有 secret、也没有哈希（L4） | `TestUsageOutputLeaksNoCredential`（:163） | `strings.Contains(stdout, secret)` / `strings.Contains(stdout, token.HashSecret(secret))` —— **断言真实值「不出现」**，不是断言 `***` 出现没出现 ⇒ **非恒真** | ✅ |
| T50.4 | 查不到令牌（L5） | `TestUsageUnknownTokenFailsWithoutEchoingSecret`（:189） | 断言报错 + 文案含「查不到这个令牌」+ **错误文本不含该 secret** + 走 `exitCode` 得退出码 **1** 且 stderr 不含 secret | ✅ |
| T50.5 | 没给 `-apikey`（L2） | `TestUsageRequiresAPIKey`（:222） | 断言报错 + 文案含「需要 -apikey」 | ✅ |
| T50.6 | 一条用量都没有是零值不是错误（L7） | `TestUsageWithoutEventsReturnsZero`（:239） | 断言**不报错** + 四个字段**全 0** | ✅ |
| T50.7 | 用量库打不开 ⇒ 报错 | `TestUsageFailsWhenUsageDBUnopenable`（:262） | `-usage-db` 指向**不存在的目录** ⇒ 断言 err != nil 且错误不含 secret | ✅ |
| T50.8 | 走**真的**命令行解析 | `TestUsageSubcommandIsWiredIntoRun`（:281） | **过 `parseCommand` + `run`**；断言 `cmd.name == cmdUsage`、`cmd.opts.apiKey/tokensDB/usageDB` 都接上了、`run` 不返回错误 | ✅ |
| T50.9 | 输出恰好四行（L4） | `TestUsageOutputHasExactlyFourLines`（:320） | 行数**精确等于 4** + 四个行首前缀按序 | ✅ |
| T50.10 | 消耗额按**张数**记（L8） | `TestUsageCountsImagesNotRequests`（:351） | 一条 `Images=3` ⇒ `images=3` **且** `requests=1` | ✅ |

⇒ **十条性质全覆盖，没有一条是「跑得绿就算」的占位用例。**

### 1.3 卡片「坑」五条硬约束

| 硬约束 | 核法 | 结论 |
|---|---|---|
| ⚠️ 必须走 `gateway.UsageQuerier`，不许自己查 `usage.Store` / 自己拿 secret 当查询键 | `cmd/gateway/usage.go:42` `gateway.NewUsageQuerier(usageStore, tokenStore)`、`:47` `q.SummaryBySecret(ctx, secret)`；全文件**没有** `usage.Store` / `token.Store` 的查询调用（`openUsageStore`/`openTokenStore` 只是构造存储，查询一律在 querier 里） | ✅ 未违反 |
| ⚠️ 先哈希再解析 | 由 `SummaryBySecret` 内部 `token.HashSecret` → `GetByHash` 完成（`internal/gateway/usage.go`）；实现侧**没有**自己拿 secret 当查询键 | ✅ |
| ⚠️ 吊销的令牌也查得到，不许用 `token.Service.Resolve` | 全仓搜 `Resolve` —— `cmd/gateway/usage.go` **没有**调用；`internal/token/sqlite.go:103 GetByHash` 不判吊销；变异 **REV-H**（在 querier 后自己判吊销）**红在 T50.2** ⇒ 该性质被真钉住 | ✅ 未违反 |
| ⚠️ 输出里不许出现哈希或 secret | stdout 只有 `requests/successes/failures/images` 四个数字（`usage.go:58-61`）；变异 **REV-B**（多打一行 secret）**红在 T50.3** ⇒ 非恒真断言 | ✅ 未违反 |
| ⚠️ 「消耗额」是张数不是钱 | 输出里只有 `images`（张数），**没有任何金额字段**；变异 **REV-F**（张数打成请求数）**红在 T50.10** | ✅ 未违反 |

### 1.4 全局硬约束

- **真实凭据只走环境变量/命令行参数**：`git show 8a1f95d` 的新增内容里只有 `placeholder-access-token` 一个占位串，无邮箱/口令/token ✅
- **测试全部离线**：`usage_test.go` 的 import 里**没有** `net/http`，只碰 `t.TempDir()` 里的真 SQLite ✅
- **错误信息里不回显凭据**：查不到令牌 ⇒ 固定文案「查不到这个令牌」（`usage.go:51`）；实测 stderr 只有 `error: 查不到这个令牌` ✅
- **注释与文档用中文、标识符英文、注释说「为什么」**：`usage.go` 的每段注释都带「⚠️ 为什么」 ✅
- **输出「只打统计数字」**：连令牌 id / 名字都没打（L4 更严的口径也满足） ✅
- **没编金额** ✅

---

## 二、逐条发现

### Critical —— 0 条

### Important —— 0 条

### Minor —— 5 条（**全部属于「Minor，不必进修复循环」**）

---

#### M1（Minor）· 缺 `-apikey` 的退出码是 **1**，不是 L11 说的「用法错 = 2」

- **位置**：`cmd/gateway/usage.go:24-27`（`return errors.New("usage 需要 -apikey")`）
- **事实依据（实测）**：
  ```
  $ gw usage
  error: usage 需要 -apikey
  rc=1
  ```
  `cmd/gateway/main.go:164-183` 的 `exitCode` 语义是「`errUsage` ⇒ 2，其它错 ⇒ 1」；方案 **L11** 明写「用法错 = 2，其它错 = 1」。「忘了给 `-apikey`」按这条口径应该算**用法错**（2），现在是 1。
- **根因不在实现**：方案 §3.1 的参考实现逐字就是 `errors.New("usage 需要 -apikey")`（**不包 `errUsage`**），实现者逐字照抄是**忠实的**。⇒ 这是**方案 §3.1 与 L11 的自相矛盾**，要改必须**同时改方案 §3.1**（否则「逐字照抄」这条验收就不成立）。
- **影响**：运维脚本按退出码分流（2=用法错重试/改命令，1=真失败）时会走错分支；不影响正确性。
- **处置**：**Minor，不必进修复循环**。建议协调方在方案/卡片上记一句（改 L11 的措辞或改 §3.1 加 `fmt.Errorf("%w: ...", errUsage)`），放到 P4-11 手册或下一轮一并处理。

#### M2（Minor）· 「只读」命令会在**当前目录创建** `tokens.db` / `usage.db`

- **位置**：`cmd/gateway/usage.go:30`（`openUsageStore(cmd.opts.usageDB)`）、`:36`（`openTokenStore(cmd.opts.tokensDB)`）—— 两个 DSN 的默认文件名是相对路径（`main.go:73-75` `tokens.db` / `usage.db`），`OpenSQLite` 是「没有就建」。
- **事实依据（实测，空目录）**：
  ```
  $ cd /d/tmp/gwrun && gw usage -apikey=placeholder-access-token
  error: 查不到这个令牌
  $ ls -la
  -rw-r--r-- 16384 tokens.db
  -rw-r--r-- 16384 usage.db
  ```
  （WAL 副文件在关库时被清掉了，没残留。）
- **影响**：① 「只读」的语义在文件系统层面不成立；② 在**错的目录**里跑，会得到「查不到这个令牌」而不是「库路径不对」，有一点误导。**没有**写入任何业务数据（只建了空表）。
- **处置**：**Minor，不必进修复循环**（要改就动 `openUsageStore`/`openTokenStore`，属 P4-8 地盘）。

#### M3（Minor）· `-apikey` 落在**共享开关表**上 ⇒ 别的子命令也认它（静默忽略）

- **位置**：`cmd/gateway/main.go:289-290`（`registerFlags` 是一张表，注释里已写明「所有子命令共用这一张开关表」）。
- **事实依据（实测）**：
  ```
  $ gw token list -apikey=whatever
  rc=0        # 静默接受、静默忽略，不报错
  ```
- **判断**：这是**既有开关表的性质**，不是本卡引入的（`-name`/`-id`/`-file` 早就如此），实现者的顾虑 2 表述准确。**但**本卡新增的是一个**承载明文凭据**的开关，别的子命令会把它收进 `options.apiKey` 并**留在内存里**，同时明文还会出现在 `ps` 的命令行里 ⇒ 值得记一条。
- **处置**：**Minor，不必进修复循环**（要拦得改 `parseCommand` 的分命令校验，超出本卡范围；真要治本见方案 L10 的 `${NAME}` 路线）。

#### M4（Minor）· 实现者报告 §二 的表格把 T50.1 写成「**三个令牌** + 3 条用量」，代码与方案都是**一个**令牌

- **位置**：`docs/orchestration/reports/P4-10-task1-report.md:62`（表格「T50.1」行：「三个令牌 + 3 条用量」）。
- **事实依据**：`cmd/gateway/usage_test.go:92-105` 只 `createTestToken` 了 **一个**令牌；方案 §五 T50.1 写的也是「造**一个**令牌 + 落 3 条用量」。⇒ **报告的措辞与实现/方案都不符**（实现本身没问题，是报告的转述错误）。
- **处置**：**Minor，不必进修复循环**（报告文字，改一行即可；下次有人按报告复现会先愣一下）。

#### M5（Minor）· 三处**测试覆盖的小缺口**（不影响当前实现的正确性）

1. `cmd/gateway/usage_test.go:208` —— `exitCode(...)` 内部的 stdout 是 `os.Stdout`（`main.go:179`），**不被测试捕获**。当前这条路径必然先报错、不打 stdout ⇒ 无碍；但将来若有人在报错前多打一行统计，会**漏到终端**而测试看不见。
2. `cmd/gateway/usage_test.go:262` —— T50.7 只断言「err != nil 且错误不含 secret」，**没有**断言错误确实指向用量库（`打开用量库: …`）。断言偏弱但符合 §五 的口径（「不是 panic、不是静默 0」）。
3. 全卡**没有**用例断言「输出里不含令牌 id / 名字」（L4 写死「连令牌 id / 名字都不打」）。当前实现确实没打 ⇒ 属于**将来**的回归缺口。

- **处置**：**Minor，不必进修复循环**（三条都记进 X-4 的 triage 清单即可）。

---

## 三、评审者自己做的验证（命令 + 结果）

> 全部在 worktree `feature+p2-imgapi-fingerprint-templates`（HEAD `8a1f95d`）与**仓库外副本** `D:/tmp/rev410-*` 上做的；**没有**动 worktree 的任何被评审文件（`git status` 全程 clean）。

### 3.1 构建 / 静态检查 / 全仓测试

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID go build ./...
BUILD_OK
$ ... go vet ./...
VET_OK
$ ... go test ./... -count=1
26 个包 ok（cmd/gateway 4.567s、internal/gateway 0.513s、internal/usage 1.174s …），
另 2 个 [no test files]，0 个 FAIL
```

### 3.2 索引版 gofmt（×3，全空）

```
$ git show :cmd/gateway/usage.go     | gofmt -d     # 空
$ git show :cmd/gateway/usage_test.go| gofmt -d     # 空
$ git show :cmd/gateway/main.go      | gofmt -d     # 空
```

### 3.3 逐字一致性（**独立程序化比对**，不采信报告的自述）

```
$ python  # 从方案 §3.1 的 ```go 代码块与 cmd/gateway/usage.go 各取 sha1
plan block sha1: dff0dff615376b831896acdef8e404ee04ec86c9
usage.go   sha1: dff0dff615376b831896acdef8e404ee04ec86c9
逐字一致: True
$ python  # 方案 §3.2 的 8 个 ```go 代码块是否逐字出现在 cmd/gateway/main.go 里
block 1..8 逐字在 main.go 里: True ×8
```

### 3.4 新增用例全绿（`-v` 名单）

```
--- PASS: TestUsageSummaryMatchesRecordedEvents        (T50.1)
--- PASS: TestUsageFindsRevokedToken                   (T50.2)
--- PASS: TestUsageOutputLeaksNoCredential             (T50.3)
--- PASS: TestUsageUnknownTokenFailsWithoutEchoingSecret (T50.4)
--- PASS: TestUsageRequiresAPIKey                      (T50.5)
--- PASS: TestUsageWithoutEventsReturnsZero            (T50.6)
--- PASS: TestUsageFailsWhenUsageDBUnopenable          (T50.7)
--- PASS: TestUsageSubcommandIsWiredIntoRun            (T50.8)
--- PASS: TestUsageOutputHasExactlyFourLines           (T50.9)
--- PASS: TestUsageCountsImagesNotRequests             (T50.10)
```

### 3.5 **独立变异复核**（评审者自己写的脚本，**不复用实现者的六条**）

- 干净副本：`git archive 8a1f95d` → `D:/tmp/rev410-base`（LF，无 CRLF 污染）；每条变异**新拷一份**副本，**没有**用 `git checkout --` / `git restore`。
- 判据：锚点命中数 == 1（不等就当场中止）⇒ 变异后 **build rc=0 + vet rc=0**（无编译失败 ⇒ 不是假红）⇒ **test rc=1** ⇒ **红在指定用例上** ⇒ **无 panic**。

| # | 变异 | build | vet | test | 主钉用例红？ | 连带红 | 判定 |
|---|---|---|---|---|---|---|---|
| REV-A | `SummaryBySecret(ctx, secret)` → `SummaryBySubject(ctx, secret)` | 0 | 0 | 1 | ✅ `TestUsageSummaryMatchesRecordedEvents` | T50.2/T50.4/T50.10 | ✅ |
| REV-B | 输出里多打一行 `secret: %s` | 0 | 0 | 1 | ✅ `TestUsageOutputLeaksNoCredential` | T50.9 | ✅ |
| REV-C | 删掉 `if secret == "" { … }` 整块 | 0 | 0 | 1 | ✅ `TestUsageRequiresAPIKey` | — | ✅ |
| REV-D | 错误改成 `查不到这个令牌 %s`（回显 secret） | 0 | 0 | 1 | ✅ `TestUsageUnknownTokenFailsWithoutEchoingSecret` | — | ✅ |
| REV-E | 删掉 `main.go` 的 `case cmdUsage:` 两行 | 0 | 0 | 1 | ✅ `TestUsageSubcommandIsWiredIntoRun` | 另 8 条 | ✅ |
| REV-F | `images: %d` 的实参换成 `sum.Requests` | 0 | 0 | 1 | ✅ `TestUsageCountsImagesNotRequests` | T50.1/T50.2 | ✅ |
| REV-G | **多打一行非凭据**（`extra: 1`）——**评审者自加**，专测 T50.9 | 0 | 0 | 1 | ✅ `TestUsageOutputHasExactlyFourLines` | **仅此一条** | ✅ |
| REV-H | 在 querier 之后自己判吊销并拒绝 | 0 | 0 | 1 | ✅ `TestUsageFindsRevokedToken` | — | ✅ |

⇒ **八条全部「能红、红在指定用例上、无编译失败、无 panic」** ⇒ **T50.1~T50.10 的断言都非恒真**。
（REV-G 特别值得记一笔：只多打一行**不含凭据**的输出 ⇒ **只有** T50.9 变红 ⇒ T50.9 与其它用例**正交**，没有被 T50.3 的连带红掩盖。）

### 3.6 端到端 CLI 实测（用 `go build` 出来的真二进制）

```
$ gw usage                                   # 缺 -apikey
error: usage 需要 -apikey                    rc=1        ← 见 M1
$ gw usage -apikey=placeholder-access-token  # 库里没有
error: 查不到这个令牌                        rc=1        # 固定文案，不回显 secret ✅
$ gw token list -apikey=whatever             # 别的子命令也认 -apikey
rc=0                                         # 静默忽略  ← 见 M3
$ printf -- "-apikey=\${MYTOKEN}\n-tokens-db=tokens.db\n-usage-db=usage.db\n" > gw.conf
$ MYTOKEN=<刚建的明文> gw -config gw.conf usage
requests: 0 / successes: 0 / failures: 0 / images: 0   rc=0   # L10 的 ${NAME} 路线端到端通 ✅
```

### 3.7 越界改动核查

- `git show --stat 8a1f95d` = **恰好 4 个文件**：`cmd/gateway/usage.go`（新）、`cmd/gateway/usage_test.go`（新）、`cmd/gateway/main.go`（改）、报告（新）。
- `internal/**`、`main_test.go`、`token*.go`、`import*.go`、`worker*.go`、`config/gateway.example.conf`、`go.mod`/`go.sum` —— **一个字节都没动** ✅
- `main.go` 的改动逐条对得上方案 §3.2 的五处，**没有**第六处 ✅
- diff 包里 `docs/orchestration/{README.md,status.json,tasks/P4-10.md}` 的改动来自 **协调方的派发提交 `60a303d`**，不是实现者提交 ⇒ **不计入越界** ✅
- 提交里无真实凭据（扫 `sk-`/`eyJ`/`@`/`password` 等）✅

---

## 四、结论

- **规格符合性**：✅（交付物形状、§3.1 逐字一致、§3.2 八块逐字一致、§五 十条性质全覆盖、卡片「坑」五条硬约束全部未违反、方案 §九「明确不做」全部没做）
- **质量结论**：**Approved**（可以进修复循环之外的正常流程；本卡**无需**修复循环）
- **Critical 0 条 / Important 0 条 / Minor 5 条**
- **属于「Minor，不必进修复循环」的是**：**M1（缺 `-apikey` 的退出码 1≠2，根因在方案 §3.1 与 L11 冲突）、M2（只读命令会建空库文件）、M3（`-apikey` 落在共享开关表上）、M4（报告把 T50.1 写成「三个令牌」）、M5（三处测试覆盖小缺口）** —— 五条**全部**不进本卡的修复循环，M2/M3/M5 记进 X-4 的整枝 triage，M1/M4 由协调方择机在方案/报告层面订正即可。
- ⚠️ **无法从 diff 判定**的：无（所有结论都有可复现的实测支撑）。

### 遗留待办（交给下游）

- **P4-11（运维手册）**：手册要写 `gateway [-config path] usage -apikey <明文 apikey>`（用法、`${NAME}` 怎么配、四个数字各是什么口径、`images` 是**张数不是钱**、库里查不到时的固定文案「查不到这个令牌」）。⚠️ 手册里**别**写「查不到就是令牌不存在」——吊销的令牌**照样查得到**。
- **P5-4（远程管理面）**：远程查询端点归它；本卡只做本地命令。
- **X-4（整枝评审）**：M2 / M3 / M5 三条 Minor 进合并前 triage。
- ✅ **P4-6 的下游义务已销** —— `internal/gateway.UsageQuerier` 终于有调用点了。
