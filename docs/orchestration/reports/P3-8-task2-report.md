# P3-8 Task 2 实施报告：桥包 `internal/pool/errmap` + 端到端落库路径

- **实施者**：subagent(a53600abeb74cf87e 的继任者，本轮新实施者)
- **分支 / worktree**：`worktree-feature+p2-imgapi-fingerprint-templates`
- **commit**：`e9d2238` — `feat(pool): 错误映射桥 —— 上游 sentinel 翻成池的分类,六条路径各自落库`
- **需求书**：`.superpowers/sdd/2026-12-02-p3-8-errors/task-2-brief.md`
- **状态**：**DONE_WITH_CONCERNS**（实现与验收全绿；顾虑见文末「顾虑与未验证的风险」）

---

## 一、改了哪些文件、每一处改动的**为什么**

| 文件 | 改动 | 为什么 |
|---|---|---|
| `internal/pool/errmap/errmap.go`（新，81 行） | 新增 package `errmap`，导出 `From(err) (pool.Failure, bool)` 与 `Map(err) (pool.Trigger, pool.Params, bool)` | 本卡的核心产物：把 `internal/imgapi` 的五个 sentinel 翻译成池侧的 `pool.Failure`。**本包同时 import `internal/pool` 与 `internal/imgapi`（桥包）**，`internal/pool` 本体一行未动（规格 §12.3 / P3-2 决定 D5） |
| `internal/pool/errmap/errmap_test.go`（新，533 行，package `errmap_test`） | T2.1 ~ T2.17 共 17 条测试 | 外部测试包才能 import `pool` + `imgapi` + `pool/sqlite`（同包测试 import sqlite ⇒ import cycle）。含 6 条端到端（错误 → 桥 → 池侧 → `Scheduler.Release` → 真的落库）与 1 条边界守卫 |
| `internal/pool/imgquota/imgquota.go`（改 1 行注释） | 「是全仓唯一允许这么做的包」→「是全仓**两个**桥包之一(另一个是 internal/pool/errmap,把上游错误翻成池的分类)」 | 桥包已经有第二个了，代码里留着一句假话比没有注释更糟。**只改包注释，一个行为字节没变**（`git diff` 显示 1 行改动） |

**没有碰的文件**（按硬性约束）：`internal/pool/errors.go`、`internal/pool/errors_test.go`（Task 1 的产物）、`internal/pool/state.go`、`internal/pool/lease.go`、`internal/pool/store.go`、`internal/pool/model.go`、`internal/imgapi/*`（只**读** sentinel 与 `Error` 字段）、`docs/orchestration/tasks/P3-8.md`（卡片状态由协调方改写）。

`git show --stat e9d2238`：

```
 internal/pool/errmap/errmap.go      |  81 ++++++
 internal/pool/errmap/errmap_test.go | 533 ++++++++++++++++++++++++++++++++++++
 internal/pool/imgquota/imgquota.go |   2 +-
 3 files changed, 615 insertions(+), 1 deletion(-)
```

---

## 二、每条测试：**测试名 + 断言的是什么**

测试文件：`internal/pool/errmap/errmap_test.go`（`package errmap_test`）。
夹具：`baseTime = 2026-12-02 10:00:00 UTC` 固定时钟（`sqlite.WithClock` + `SchedulerOptions.Now` 同源），**全程不用 `time.Sleep`**；断言 `status_until` 按**整数秒**比（sqlite 的 `toDBTime` 截断到秒）；落库值经**只读旁路连接**查（`status_until` 的 NULL/零值与 `forbidden_count` 在 `pool.Account` 里读不全）。凭据一律占位值（`test-access-token` / `acct-1@example.invalid`）。

### 桥包单测（T2.1 ~ T2.8）

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T2.1 | `TestFrom_Unauthorized` | `imgapi.ErrUnauthorized` ⇒ `FailureUnauthorized`，且 `Status == 401` 带过来 |
| T2.2 | `TestFrom_RateLimitedKeepsRetryAfter` | `imgapi.ErrRateLimited` ⇒ `FailureRateLimited`，**`RetryAfter == 30s` 原样带过来**（冷却时长不能丢），`Status == 429` |
| T2.3 | `TestFrom_Forbidden` | `imgapi.ErrForbidden` ⇒ `FailureForbidden`，`Status == 403` |
| T2.4 | `TestFrom_QuotaExhaustedKeepsResetAt` | `imgapi.ErrQuotaExhausted` ⇒ `FailureQuotaExhausted`（并显式断言**不是** `FailureContentPolicy`），且 `ResetAt` **原样带过来** |
| T2.5 | `TestFrom_ContentPolicy` | `imgapi.ErrContentPolicy` ⇒ `FailureContentPolicy` |
| T2.6 | `TestFrom_UnknownKindIsTransient` | `&imgapi.Error{Status: 500}`（**先断言它的 `Kind == nil`** —— 5xx 的真实形态）⇒ `FailureTransient`，`Status == 500` |
| T2.7 | `TestFrom_NonImgapiErrorIsTransient` | 普通 `errors.New`（网络错形态）⇒ `FailureTransient` |
| T2.8 | `TestFrom_NilError` | `From(nil)` ⇒ **`ok == false`**，且 `Kind` 是零值（`FailureUnknown`） |

### 端到端（T2.9 ~ T2.14）：错误 → 桥 → 池侧映射 → `Scheduler.Release` → **真的落库**

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T2.9 | `TestEndToEnd_RateLimitedGoesCooldown` | 429 ⇒ 触发类型 `TriggerRateLimited`、**落库 `status == cooldown`**、**`status_until == now + retry_after`（30s）**；并断言 `pool.SwitchAccount(kind) == true`（换号） |
| T2.10 | `TestEndToEnd_UnauthorizedGoesNeedRefresh` | 401 ⇒ `TriggerUnauthorized`、**落库 `status == need_refresh`**；换号 |
| T2.11 | `TestEndToEnd_ForbiddenGoesSuspectAndCounts` | 403 ⇒ `TriggerForbidden`、**落库 `status == suspect`** 且 **`forbidden_count == 1`**；换号 |
| T2.12 | `TestEndToEnd_QuotaExhaustedGoesQuotaExhausted` | 额度 ⇒ `TriggerQuotaExhausted`、**落库 `status == quota_exhausted`** 且 **`status_until == ResetAt`**；换号。⚠️ 这里 `ResetAt` 取 **now+3h**（**故意不等于**状态机 6 小时兜底）—— 否则「带过来了」与「兜底 6 小时」落库结果一样，断言白写 |
| T2.13 | `TestEndToEnd_ContentPolicyKeepsAccountAndDoesNotCount` | 策略 ⇒ `TriggerContentPolicy`、**落库 `status == fresh`** 且 **`forbidden_count == 0`**（账号无罪、不进 403 计数）；并断言 `pool.SwitchAccount(kind) == false`（**不换号**） |
| T2.14 | `TestEndToEnd_TransientKeepsAccount` | 5xx（`Kind == nil`）⇒ `TriggerTransient`、**落库 `status == fresh`**、`forbidden_count == 0`；换号 |

### 组合入口与边界（T2.15 ~ T2.17）

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T2.15 | `TestMap_CombinesFromAndClassify` | 七种错误（401/429/403/额度/策略/5xx/网络错）逐个断言 **`Map(err)` 的 `(Trigger, Params)` 与 `From(err)+Classify()` 完全一致**；`Map(nil)` ⇒ `ok == false` |
| T2.16 | `TestPoolPackageDoesNotImportImgapi` | 用 `go/parser` 扫 **`internal/pool` 目录下（不含子目录）的全部 `.go` 文件的 import 段**，断言**没有一条** import `gptrgtry/internal/imgapi` —— 钉住「池不依赖协议客户端」这条最容易被破的边界。⚠️ 用 AST 而不是文本扫描：池侧的注释里到处写着「internal/imgapi」这几个字，文本扫描会误报；AST 只看真 import，且**空白导入（`_`）也照样认出来** |
| T2.17 | `TestMap_NilErrorTriggerCannotSilentlyTransition` | 先断言前提 `pool.Trigger(0) == pool.TriggerLeased`；再把 `Map(nil)` 返回的 `(Trigger, Params)` 喂给一个**已被领用（`in_use`）**的账号的 `Account.Step` ⇒ **必须返回 `pool.ErrIllegalTransition`**（不许静默迁移成一次「领用」信号） |

---

## 三、变异自证（M8 ~ M15）

**通用手法**：先把目标文件 `cp` 一份 pristine 副本（`/tmp/mut/pristine/`，**不在仓库内**），改坏 → 跑指定测试（确认红）+ 跑整包（记录还有哪些红）→ **`cp` pristine 回去** → **`md5sum` 校验两边一致**。
⚠️ **全程没用 `git checkout --`**。
⚠️ 变异脚本（`/tmp/mut/mut.py`，**用完即删、不提交**）**打印 anchor 命中次数**，≠1 就 `ABORT`（账本 M234 的教训）—— 下面每条的「anchor 命中次数 = 1」都是脚本自己打印的。

pristine 的 md5（变异前后一致，即「还原到位」的凭据）：

```
7f275ab1b7a9a28f43f747bfa933f6bc  internal/pool/errmap/errmap.go   (M8~M14)
b15fd27132e1c158769605a46e4c1a92  internal/pool/errors.go           (M15)
```

### M8 —— `From` 把 `ErrRateLimited` 映射成 `FailureForbidden`

- **怎么改坏**：`errmap.go` 里 429 分支的 `Kind: pool.FailureRateLimited` ⇒ `Kind: pool.FailureForbidden`。
- **哪个测试红了**：**T2.2** `TestFrom_RateLimitedKeepsRetryAfter`（整包另红 T2.9 `TestEndToEnd_RateLimitedGoesCooldown`）。
- **红因**：`errmap_test.go:181: Kind = forbidden,想要 rate_limited` —— 限流被当成封禁，正是 §六 表里写的那条。
- **还原**：`md5sum` 两边同为 `7f275ab1b7a9a28f43f747bfa933f6bc`。

### M9 —— `From` 丢掉 `e.RetryAfter`

- **怎么改坏**：删掉 429 分支里的 `RetryAfter: e.RetryAfter,` 那一行。
- **哪个测试红了**：**T2.2**（整包另红 T2.9）。
- **红因**：`errmap_test.go:184: RetryAfter = 0s,想要 30s` —— 冷却时长归零（号 0 秒后又被拉起来）。
- **还原**：md5 一致（同上）。

### M10 —— `From` 把 `ErrQuotaExhausted` 映射成 `FailureContentPolicy`

- **怎么改坏**：额度分支的 `Kind: pool.FailureQuotaExhausted` ⇒ `Kind: pool.FailureContentPolicy`。
- **哪个测试红了**：**T2.4** `TestFrom_QuotaExhaustedKeepsResetAt`（整包另红 T2.12）。
- **红因**：`errmap_test.go:215: Kind = content_policy,想要 quota_exhausted` —— 额度用完被当成策略拒绝（号被白踢、还不换号）。
- **还原**：md5 一致。

### M11 —— `From` 对 `Kind == nil` 返回 `FailureUnauthorized`

- **怎么改坏**：末尾那支 `return pool.Failure{Kind: pool.FailureTransient, Status: e.Status}, true` ⇒ `FailureUnauthorized`。
- **哪个测试红了**：**T2.6** `TestFrom_UnknownKindIsTransient`（整包另红 T2.14）。
- **红因**：`errmap_test.go:251: Kind = unauthorized,想要 transient` —— 5xx 被当成 token 失效（好号被踢去续期）。
- **还原**：md5 一致。

### M12 —— `From` 对非 `imgapi.Error` 返回 `FailureContentPolicy`

- **怎么改坏**：非 imgapi 错误那一支的 `return pool.Failure{Kind: pool.FailureTransient}, true` ⇒ `FailureContentPolicy`。
- **哪个测试红了**：**T2.7** `TestFrom_NonImgapiErrorIsTransient`。
- **红因**：`errmap_test.go:265: Kind = content_policy,想要 transient` —— 网络错被当成「不该换号」。
- **还原**：md5 一致。

### M13 —— `From(nil)` 返回 `ok == true`

- **怎么改坏**：`return pool.Failure{}, false` ⇒ `return pool.Failure{}, true`。
- **哪个测试红了**：**T2.8** `TestFrom_NilError`（整包另红 T2.15、T2.17 —— 「没有失败」被当成失败，一路传到状态机）。
- **红因**：`errmap_test.go:273: From(nil) 的 ok = true,想要 false`。
- **还原**：md5 一致。

### M14 —— `From` 丢掉 `e.ResetAt`

- **怎么改坏**：删掉额度分支里的 `ResetAt: e.ResetAt,` 那一行。
- **哪个测试红了**：**T2.4** `TestFrom_QuotaExhaustedKeepsResetAt`（整包**另红 T2.12** —— 端到端那条也被咬到了，见下面「发现并修掉的一处断言失效」）。
- **红因**：`errmap_test.go:221: ResetAt = 0001-01-01 00:00:00 +0000 UTC,想要 2026-12-02 16:00:00 +0000 UTC` —— 额度恢复时刻归零（兜底 6 小时，号白躺 6 小时）。
- **还原**：md5 一致。

### M15 —— 在 `internal/pool/errors.go` 顶部 import `gptrgtry/internal/imgapi`

⚠️ 这是**唯一一条要动 Task 1 的文件**的变异，做了**两个变体**（理由见下）：

- **M15a（主证据，空白导入）**：把 `import "time"` 改成
  ```go
  import (
      "time"

      _ "gptrgtry/internal/imgapi"
  )
  ```
  - **哪个测试红了**：**T2.16** `TestPoolPackageDoesNotImportImgapi`。
  - **红因**（与 §六 表里写的**完全一致**）：
    ```
    --- FAIL: TestPoolPackageDoesNotImportImgapi (0.00s)
        errmap_test.go:498: errors.go import 了 gptrgtry/internal/imgapi —— 池不许依赖协议客户端(规格 §12.3 / 决定 D5)
    ```
  - **还原**：`cp` pristine 回去 + `md5sum` 两边同为 `b15fd27132e1c158769605a46e4c1a92`；`git status` 里 **`internal/pool/errors.go` 没有任何改动**（`git diff --stat internal/pool/errors.go` 为空）。

- **M15b（按 brief 字面的普通导入）**：`"gptrgtry/internal/imgapi"`（非空白）。
  - **结果**：**红**，但红因**不是守卫**，而是编译器：
    ```
    internal\pool\errors.go:6:2: "gptrgtry/internal/imgapi" imported and not used
    FAIL	gptrgtry/internal/pool/errmap [build failed]
    ```
  - **为什么两个变体都做**：brief 写的是「顶部 import `gptrgtry/internal/imgapi`」；按字面加一条**普通** import，Go 会因为「imported and not used」**编译不过** ⇒ 守卫测试根本没机会跑，红因是编译器而不是「边界守卫发现池依赖了协议客户端」。为了让守卫**自己**报出那条边界被破的消息（也就是 §六 表里写的红因），M15a 用**空白导入**（`_ "..."`）—— 它同样在 import 段里、同样建立了依赖边、但能编译 ⇒ 守卫真的红了。两条都跑、都留了证据、都还原了。
  - **还原**：md5 一致（同上）。

⚠️ **M15 的两处临时改动都没有留在提交里**：`git show --stat e9d2238` 只有三个文件（errmap.go / errmap_test.go / imgquota.go），`internal/pool/errors.go` 在这个 commit 里**一个字都没动**。

---

## 四、发现并修掉的一处「断言失效」（自陈）

**T2.12 最初写成 `ResetAt = now + 6h`**，而状态机在 `Params.ResetAt` 为零时的兜底**恰好也是 `now + DefaultQuotaCooldown = 6h`** ⇒ 「恢复时刻带过来了」与「没带过来、状态机兜底 6 小时」两种情况**落库结果一模一样**，这条断言当时**没有鉴别力**（M14 跑出来只有 T2.4 红、T2.12 不红，就是这个原因）。
**已改**：T2.12 的 `ResetAt` 改成 **`now + 3h`**，并加注释说明「必须与兜底值不同」。
**改完重跑 M14**：T2.4 **与** T2.12 一起红（上表里的证据就是改完之后重跑的），红因仍是 `ResetAt = 0001-01-01 ...`。

---

## 五、与 brief **不一致**的地方（不偷改 brief，交协调方裁定）

1. **测试条数**：brief 开头写「T2.1 ~ T2.15 共 15 条」，但 §五 的表里实际列了 **T2.1 ~ T2.17（17 条）**，§八 Step 1 又写「T2.1~T2.15」，「任务结果」一节写「16 条测试全绿 + 8 条变异全红」，而 §六 说「合计十五条；M1~M7 属 Task 1，M8~M15 属 Task 2」（**8 条**变异属 Task 2）。⇒ 判定为 brief 的**计数笔误**（Task 1 的 T2.16/T2.17 是后补的，见 commit `234ef91`/`8379465` 的订正记录），本轮按 **17 条测试 / 8 条变异（M8~M15）** 交付。
2. **M15 的改法**：brief 写「顶部 import `gptrgtry/internal/imgapi`」（普通导入）。按字面做会**编译不过**、守卫没机会跑 ⇒ 红因与 §六 表里写的对不上。本轮**两个变体都跑了**（普通导入 = 编译红；空白导入 = 守卫红、红因与表一致），见 §三。**未擅自改 brief**。
3. **§三 的参考实现不是 gofmt 干净的**：brief 的代码块里有几行**以 tab 缩进的续行注释**（`//	换号、账号无罪…`），Go 1.19+ 的 doc comment 规则要求这类行前面加空行，否则 `gofmt -d` 会报差异。本轮**照抄语义**、但用 `gofmt -w` 规范化了这两个新文件（只改注释排版，**代码一个字没动**），以满足「验格式要看索引：`git show :<file> | gofmt -d` 为空」这条硬约束。
4. **T2.12 的 `ResetAt` 取值**：brief 只说「`status_until == ResetAt`」，没规定取值。本轮取 **now+3h**（理由见 §四），**这是本轮主动加强**，请协调方确认是否接受。

---

## 六、验收命令与结果

```
go build ./...                    → OK
go vet ./...                      → OK
go test ./... -count=1            → 全绿(20 个包 ok,0 个 FAIL)
git show :internal/pool/errmap/errmap.go      | gofmt -d   → 空
git show :internal/pool/errmap/errmap_test.go | gofmt -d   → 空
git show :internal/pool/imgquota/imgquota.go  | gofmt -d   → 空
```

单包明细：`go test ./internal/pool/errmap/ -count=1 -v` ⇒ **17 个顶层测试全 PASS**（T2.15 另有 7 个子用例全 PASS）。

**约束自查**：测试全离线（sqlite 临时库 + 无网络）；凭据只有占位值（`test-access-token` / `acct-1@example.invalid`）；错误文本里没有邮箱、没有 token、没有上游原文（`pool.Failure` 本身就不含上游原文）；未实现短信验证码；未碰真实账号；`internal/pool` **本体没有** import `internal/imgapi`（T2.16 守着，且 M15a/M15b 证明这条守卫会红）；提交用**显式路径 spec**（`git add internal/pool/errmap/errmap.go internal/pool/errmap/errmap_test.go internal/pool/imgquota/imgquota.go`），**没有 `git add -A`**；提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`；**没有改卡片状态**。

---

## 七、顾虑与**没有验证但认为有风险**的地方

1. **⚠️ 端到端只覆盖了「桥 → 池侧 → 归还」这一段，没有真的发过一次上游请求。**
   六条端到端测试的输入是**手工构造的 `*imgapi.Error`**，不是 `imgapi.Generate` 真实返回的错误 ⇒ 「上游到底会不会把 401 包成 `ErrUnauthorized`」这条**没有端到端验证**（上游那侧 P2-5 已有自己的测试，但从没和池侧连起来跑过）。
   **风险**：如果上游某条路径返回的是**没被 `errors.Is` 认出来**的错误包装，桥包会把它归成 transient（换号、账号无罪）—— **后果温和**（不会误封号），但「401 被当成瞬时故障」就意味着**不会进 `need_refresh`**，号会一直靠换号兜着，直到 P3-13 的续期逻辑上线也接不上。
   **建议**：P4-1（网关）接线时补一条「真实 imgapi 错误 → errmap.From」的冒烟用例（可以对着 `httptest` 假服务器跑）。
2. **⚠️ `From` 只认 `*imgapi.Error`（`errors.As`）。** 若上游错误被再包一层**自定义类型**（而不是 `fmt.Errorf("%w")`），`errors.As` 仍能穿透（它走 `Unwrap` 链）—— 但如果哪天上游改成了**不实现 `Unwrap` 的值类型**（比如把 `Error` 从指针改成值并只实现 `Error()`），桥包会**静默**退化成 transient。**没有守卫**（没有测试钉住「上游形态变了要有人喊」）。P2-5 那边改 `Error` 形态时，本卡需要跟着看。
3. **⚠️ `imgapi.Error.Kind` 是 `nil` 的那一支，本轮只钉了「直接构造 `&imgapi.Error{Status: 500}`」。** 若上游将来给 5xx 也补一个 sentinel，`kindForStatus` 的行为会变 ⇒ 桥包的 `switch` 里 `errors.Is` 那五支的顺序仍然是安全的（sentinel 互不相同），但**「5xx ⇒ transient」这条语义**会变成「5xx ⇒ 某个新 sentinel ⇒ 若不在五支里 ⇒ 仍落最后那支 transient」—— 结果不变，安全。
4. **⚠️ T2.16 守卫只扫 `internal/pool/*.go`（不含子目录），也不扫「模块依赖图」。** 若有人通过**第三种方式**破边界（比如在 `internal/pool` 里用 `//go:generate` 或反射去碰 imgapi），守卫看不见。**现状是够的**（这条边界的破法就是顺手加一行 import）。
5. **⚠️ `Map` 的零值 `Trigger` 隐患只在 T2.17 里钉住了一处。** T2.17 证明的是「零值 Trigger 喂给**已被领用**的账号会报错」。**没有**覆盖「零值 Trigger 喂给一个 **fresh** 的账号」—— 那会**合法地**迁移成 `in_use`（不报错）。也就是说：**调用方若在归还路径上误用 `Map` 的零值，且账号恰好不是 `in_use`，不会被任何测试拦住。** 真正的护栏是「调用方必须先看第三个返回值」，这在 P4-1 接线时要靠代码评审保证，**本卡管不了**。
6. **⚠️ `pool.Failure` 不含上游原文 ⇒ 排障时会少一块信息。** 这是 brief L3 的**刻意**取舍（避免「原文带凭据」的风险面），本轮遵守；但代价是「池侧日志里只有一个 `Kind` + `Status`」，P4-7 做对外错误码时，如果要区分「额度用完 vs 策略拒绝」的**具体文案**，只能靠 `Kind`——够用，但别指望有细节。
7. **`imgquota` 的包注释改动只改了一行**，但那句注释里的「另一个是 internal/pool/errmap」现在**指向一个本轮新建的包** —— 若 errmap 将来被改名/搬家，这句注释就会过期。与 `internal/pool/model.go`、`internal/pool/state.go` 里同样的「本包不 import internal/imgapi」告诫一样，**靠人维护**，没有自动化守卫。

---

## 八、临时工具

变异脚本与 pristine 副本都放在 **`/tmp/mut/`**（**仓库之外**），用完已删；**仓库里没有留下任何辅助文件**（`git status` 只有那三个文件）。
