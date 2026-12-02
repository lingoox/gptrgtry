# P4-2 Task 1 任务评审报告 —— 多图拆分(n 次单请求)+ 内部重试

- **评审对象**：commit `dfad4e0`（BASE `dc95a0f`），范围 `internal/gateway/`
- **需求书**：`.superpowers/sdd/2026-12-03-p4-2-multi-image-split/task-1-brief.md`
- **实施者报告**：`docs/orchestration/reports/P4-2-task1-report.md`
- **评审包**：`.superpowers/sdd/2026-12-03-p4-2-multi-image-split/review-dc95a0f..dfad4e0.diff`
- **工作目录**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **评审者**：任务评审者（只出结论，**未改任何实现代码**）

---

## 〇、两个结论（速览）

| 结论项 | 结果 |
|---|---|
| **1. 规格符合性** | ✅ **符合** |
| **2. 任务质量** | **Critical 0 条 / Important 0 条 / Minor 6 条**（另有 2 条「观察」建议记进账本） |

**一句话总体判断**：实现与 brief 的参考实现逐字一致，17 条新用例 + 5 处 P4-1 改动全部到位，三条「不对称」语义与 P4-1 的四条日志措辞一字未动，变异自证经我独立复现两条后**可信**；剩余问题**全部是 Minor**，其中 4 条是「测试断言缺口」（实现本身是对的，缺的是回归保护），2 条是死代码/注释与事实不符。

---

## 一、规格符合性逐条结论

### 1.1 「协调方补充说明」10 条

| # | 要求 | 结论 | 证据 |
|---|---|---|---|
| 1 | 参考实现照抄即可，但仍要自己跑一遍 | ✅ | `internal/gateway/images.go` 与 brief §三·3.2 逐字一致（协调方已核，本评审复核：结构、注释、错误分类、每条日志全部对齐）；实施者报告给出 build/vet/test/gofmt 的真实输出 |
| 2 | P42-M8 只能写 `res.Images[len(res.Images)-1]` | ✅ | 实施者的变异脚本用的就是这个写法（报告 §5.2 P42-M8 行）。**我独立复现**：改后只有 T42.5 变红（`--- FAIL: TestServerTakesOnlyFirstImagePerSubRequest`），**无 panic、无编译失败**，还原 md5 一致且全绿 |
| 3 | `images_test.go` 的 import 清单照抄，别漏 `net/http/httptest`；`fixedNow`/`okFactory`/`postJSON`/`assertNoSecrets` 不许重复定义 | ✅ | `images_test.go:11` 有 `"net/http/httptest"`；全包 grep 未发现重复定义（`fixedNow`/`okFactory`/`postJSON`/`assertNoSecrets` 各只在 `server_test.go` 定义一次） |
| 4 | P4-1 的用例只许改 5 处；三条护栏用例不许动 | ✅ | `server_test.go` 的 diff 只有 4 个 hunk 组（T2.5 / T2.7 / T2.13 / T2.18），全部落在 §5.2 表内；`openai_test.go` 的 6 个 hunk 全部是 T1.5 改名 + 新增 T42.1/T42.2 + `strconv` 导入。**三条护栏用例零 hunk**：`TestServerEndToEndWithRealPool` / `TestServerReleasesWithUncancelledContext` / `TestServerLogsEveryFailurePathWithoutSecrets` 在 diff 里完全没出现 |
| 5 | P4-1 的四条日志措辞一字不改 | ✅ | `images.go:142` `取号失败: 类型=%T` / `:160` `归还账号失败: id=%d 类型=%T` / `:170` `生图客户端构造失败: id=%d 类型=%T` / `:188` `生图失败: id=%d %s` —— 四条逐字一致，位置在「取号→建客户端→生图→归还」的同一时机 |
| 6 | `server.go` 的 import 删 `errmap`，其余全留 | ✅ | `server.go:12-14` 只剩 `imgapi` / `pool` / `imgquota`；`context`/`errors`/`fmt`/`io`/`log`/`net/http`/`time` 全部保留（`context`/`pool` 仍被 `AccountPool` 接口签名使用，`imgapi` 仍被 `ImageClient` 使用，`imgquota` 仍被 `NewImgapiClient` 使用） |
| 7 | 重试的三条「不对称」不许被顺手统一 | ✅ | ① 策略拒绝不重试：`images.go:195` `retryable: trigger != pool.TriggerContentPolicy`；② 首发池空 503 / 重试期池空保留 502：`images.go:130-140`（503）+ `:104-106`（保留 `last`）；③ ctx 只在重试前检查：`images.go:84-92`（`if attempt > 1` 才查 `ctx.Err()`）—— 三条**都在**，且各自都有注释解释「为什么」 |
| 8 | `n` 上限 10，越界机器码仍叫 `unsupported_n` | ✅ | `openai.go:48` `const MaxImages = 10`；`openai.go:166-174` `if r.N > MaxImages { … Code: "unsupported_n" }` |
| 9 | 不要动 `internal/pool/**` 与 `internal/imgapi/**` | ✅ | `git show --stat dfad4e0` 只有 6 个 `internal/gateway/` 文件；`errmap` / `imgquota` 只被调用未修改 |
| 10 | 参考实现是「照抄」不是「照抄+润色」，不要删注释、不要改措辞 | ✅ | `images.go` 的注释逐条保留（含「重试期间池空 ⇒ 保留上一次失败」那段解释为什么不是 503 的注释，`:101-103`） |

### 1.2 「执行契约」11 条

| # | 要求 | 结论 | 证据 |
|---|---|---|---|
| 1 | 工作目录 = 本 worktree | ✅ | 全部命令在 `.claude/worktrees/feature+p2-imgapi-fingerprint-templates` 下执行 |
| 2 | 只许建/改那 6 个文件 | ✅ | 提交 `dfad4e0` 的 stat 恰为 6 个文件；`git status --short` 干净 |
| 3 | 测试必须离线（`net/http/httptest`，不许访问真实域名） | ✅ | `images_test.go` 里只有 `httptest.NewRequest`/`NewRecorder`；全文件 grep `chatgpt.com`/`auth.openai.com` **零命中**；假件全是内存态（`seqPool`/`seqClient`），不发网络请求 |
| 4 | 测试不许 `time.Sleep` | ✅ | `images_test.go` grep `time.Sleep` **零命中**；时钟走 `ServerOptions.Now` 注入的 `fixedNow` |
| 5 | 完工前 `go build ./... && go vet ./... && go test ./... -count=1` 全绿（剥掉 `OPENAI_*`） | ✅（**⚠️ 采信报告 + 协调方独立验收**） | 报告 §4.7 给出 22 个包全 ok 的真实输出；协调方账本记载已独立复跑全绿。**本评审未重跑全量**（按评审方法要求不重复跑同一份测试），改用**定向探针**打在真实代码上验证 |
| 6 | 格式检查看索引（`git show :<file> \| gofmt -d`） | ✅ | **我独立跑了一遍**：6 个文件**全部零输出**（clean） |
| 7 | 显式路径提交、不 `git add -A`；提交信息带 Co-Authored-By；不改卡片/`status.json`/`README.md` | ✅ | `git show --stat dfad4e0` 只有 6 个 `internal/gateway/` 文件；`6574be3` 只含报告一个文件；卡片与 `status.json` 未出现在任何提交里 |
| 8 | 报告写进 `docs/orchestration/reports/P4-2-task1-report.md`，含指定章节 | ✅ | 报告 346 行，含：改了什么 / T42.1~T42.17 逐条清单 / 5 处改动逐条说明 / 红→绿真实输出 / P42-M1~M8 逐条真实输出（锚点命中数 + 还原 md5）/ build·vet·test 输出 / 索引版 gofmt 输出 / 约束自查 / 顾虑清单 |
| 9 | 变异自证：先打印锚点命中次数；还原用 pristine 副本 + md5；不用 `git checkout --`；临时物在仓库外 | ✅（**方法论经我独立复现两条后确认可信**） | 报告 §5.1 方法说明与 §5.2 汇总表（8 条锚点命中数全为 1，还原 md5 全一致，还原后全绿）。**我独立复现了 P42-M5 与 P42-M8 两条**，红因与表一致（见 §三·探针记录） |
| 10 | T42.1~T42.17 的测试函数名必须与 §五 表**完全一致**，一条都不能少 | ✅ | **我逐条比对**：17 个函数名与 §5.1 表**逐字一致**；旧名 `TestParseImageRequestRejectsNGreaterThanOne` 已彻底消失（grep 零命中）；全包 49 个测试函数**无重名** |
| 11 | 变异必须让「断言失败」变红，不能编译失败/panic | ✅ | 报告 8/8 均标注「否/否」；我复现的两条同样是 `--- FAIL:` 而非 `[build failed]` / `panic:` |

### 1.3 方案 §二 的 14 条决策（L1~L14）

| 决策 | 结论 | 落点 |
|---|---|---|
| L1 `1 <= n <= 10`，`n<=0 ⇒ 1` 不变，越界 400 + `unsupported_n` | ✅ | `openai.go:48` + `:166`；`ParseImageRequest` 的缺省落定（`openai.go:146-148`）**一字未改**（`Validate()` 在缺省落定**之前**调用 ⇒ `n=0/-3` 不会被误拒，探针 P-A/T42.2 双向确认） |
| L2 `n>1` 不再是错误，不许静默只返一张 | ✅ | `Validate()` 的 `if r.N > 1` 整块删除，换成 `if r.N > MaxImages`；拆分后 `len(data)==n` 是硬保证（探针 P-A 实测 n=10 ⇒ data 恰好 10 条、字节逐个对应） |
| L3 拆分在编排层且**串行** | ✅ | `images.go:58-69` `generateAll` 是普通 `for` 循环，串行 |
| L4 一个子请求 = 一次完整的「取号→建客户端→生图→归还」，与 P4-1 逐字同构 | ✅ | `images.go:127-216` `generateOnce`；差别只有一处（不写响应，包成 `*gatewayError`） |
| L5 可重试性由池的 trigger 决定；`TriggerContentPolicy` 不重试；每次重试都重新取号 | ✅ | `images.go:189-197`；**探针/变异双证**：M5 变异后 T42.8 与 P4-1 的 T2.15 同时变红 ⇒ 这条不变量被两条用例钉住 |
| L6 `DefaultMaxAttempts = 3`（首发+2 重试），**每个子请求各自一份预算**，可配 | ✅ | `images.go:18` 常量 + `:95-99` 落定；`ServerOptions.MaxAttempts`（`server.go:79-82`）→ `Server.maxAttempts`（`server.go:67-70`）→ `NewServer` 接线（`server.go:97-103`）。「各自一份预算」由 T42.12 间接钉住（4 次尝试 = 1 成功 + 3 失败，若共享预算则只有 3 次） |
| L7 状态码口径：400/404/405/503(首发池空)/502(上游)/500(网关内部)/重试期池空保留 502 | ✅ | 逐条落在 `gatewayError.status`；探针 P-B 实测：首发池空 ⇒ `503 + type=no_account_available`；401 后重试期池空 ⇒ `502 + type=upstream_error + message="上游说凭据无效"`（**不是** 503、**不含**「账号」字样） |
| L8 任一子请求耗尽重试 ⇒ 整个请求失败；已生成的图丢弃；所有号都归还 | ✅ | `images.go:58-69` `return nil, err`（不返回部分成功）；`generateOnce` 内 `defer` 归还（`images.go:154-162`）；探针 P-D 实测：首个子请求失败 ⇒ 恰好 3 次尝试，后续子请求**不再取号** |
| L9 `data` 长度恒等于 `n`；`created` 只有一个；上游多图丢掉多余的并记一行只含张数的日志 | ✅ | `images.go:210-215` 只取 `res.Images[0]`；`server.go:152` `buildImageResponse(s.now().Unix(), images)` 整请求一个 created；探针 P-C 实测日志恰为 `上游给了 2 张图,只取第一张`（不含图像字节） |
| L10 同一账号可以承担多张图；不实现「请求内排除已用过的号」 | ✅ | 实现里没有任何「已用号排除」逻辑，池按 `used_count` 升序自然轮换 |
| L11 三个文件落点（新建 `images.go`、改 `openai.go` 三处、改 `server.go` 五处）+ import 搬家 | ✅ | `server.go` 五处改动逐条对上 §三·3.3（`maxAttempts` 字段 / `ServerOptions.MaxAttempts` / `NewServer` 接线 / `handleImages` 后半段 / 删 `errmap` 导入）；`handleImages` 的**前半段**（读体 → Parse → 400 分支）**一字未改**（`server.go:123-137`） |
| L12 P4-1 的四条日志措辞与出现时机一字不改 | ✅ | 见 §1.1 第 5 条 |
| L13 限流（P4-3）应按「张数」计 | ✅（义务转交） | 报告 §七 顾虑 2 已写明；方案 §七 已列下游义务 |
| L14 不做部分成功/并行/`url`/usage/细分错误码 | ✅ | 实现里没有任何相关代码；`n=1` 路径与 P4-1 一致（`generateAll` 只跑一轮） |

### 1.4 §五.1 的 17 条新用例 —— 逐条核对断言完整性

| 编号 | 函数名 | 断言是否**完整覆盖 brief 的要求** |
|---|---|---|
| T42.1 | `TestParseImageRequestAcceptsNUpToMax` | ✅ n=2 成功且 `req.N==2`、n=10 成功且 `req.N==10`、n=11 拒且 `Code=="unsupported_n"` —— 三项齐 |
| T42.2 | `TestParseImageRequestDefaultsNToOne` | ✅ 缺省/0/-3 ⇒ 1 |
| T42.3 | `TestServerSplitsRequestIntoNSingleCalls` | ✅ 生图 3 次 / Acquire 3 次 / Release 3 次 / 200 / data 3 条 / 每条 b64 解回来逐个对应 |
| T42.4 | `TestServerAggregatesImagesInSubRequestOrder` | ✅ 顺序逐个对应 |
| T42.5 | `TestServerTakesOnlyFirstImagePerSubRequest` | ✅（断言部分齐；**日志那条没断言** ⇒ M-3） |
| T42.6 | `TestServerSingleImageRequestStillUsesOneAccount` | ✅ Acquire 1 / Release 1 / trigger=Success / 200 / data 1 条 / `created==fixedNow.Unix()` |
| T42.7 | `TestServerRetriesFailedSubRequestWithAnotherAccount` | ✅ 200 / data 1 条 / 生图 2 / Acquire 2 / Release 2 / **两个 id 不同** / trigger 依次 `[Unauthorized, Success]` |
| T42.8 | `TestServerDoesNotRetryContentPolicyRejection` | ✅ 502 / 生图 1 / Acquire 1 / Release 1 / trigger=ContentPolicy |
| T42.9 | `TestServerStopsAfterMaxAttempts` | ✅ 502 / 生图恰好 3 / Acquire 3 / Release 3 |
| T42.10 | `TestServerReturns503WhenPoolIsEmptyAndDoesNotRetry` | ✅ 503 / Acquire 1 / Release 0 / 生图 0（**error.type 没断言** ⇒ M-6） |
| T42.11 | `TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry` | ✅ 502 / Acquire 2 / 生图 1（**error.type/message 没断言** ⇒ M-5） |
| T42.12 | `TestServerWholeRequestFailsWhenOneSubRequestFails` | ✅ 502 / 错误体（无 `data`）/ 生图 4 / Acquire 4 / Release 4 / **逐个领过的号 id 都在归还列表、顺序一一对应**（⇒ 严于 brief 的字面要求，见 §四） |
| T42.13 | `TestServerMaxAttemptsIsConfigurable` | ✅ MaxAttempts=2 ⇒ 生图恰好 2 次 |
| T42.14 | `TestServerStopsRetryingAfterContextCancel` | ✅ 502 / Acquire 1 / 生图 1 |
| T42.15 | `TestServerNeverEchoesCredentialsWhileRetrying` | ✅ 502 / 响应体与日志都不含三个占位秘密 / 且先断言日志里确有「生图失败」这一行（防空断言） |
| T42.16 | `TestServerReturnsSingleCreatedForAllImages` | ✅ `"created"` 在响应体里**只出现 1 次** / 值 == `fixedNow.Unix()` / 三张图共用 |
| T42.17 | `TestServerRejectsNGreaterThanMaxWithoutAcquiring` | ✅ 400 / Acquire 0 / 生图 0 |

### 1.5 §五.2 的 5 处 P4-1 改动 —— 逐条核对

| P4-1 用例 | 要求 | 实际 | 结论 |
|---|---|---|---|
| T1.5 | 改名 + n=2 被接受 / n=11 被拒且 `unsupported_n` / 缺省段搬进 T42.2 | `openai_test.go:166` 改名 `TestParseImageRequestRejectsNGreaterThanMax`，断言同要求；缺省段在 `:214` 的 T42.2 | ✅ |
| T2.5 | 子用例 body 改成 `{"prompt":"x","n":11}` | `server_test.go` 表项改为 `{"n 大于 10", `{"prompt":"x","n":11}`}` | ✅ |
| T2.7 | `client.calls != DefaultMaxAttempts` + **加** `p.acquireCalls != DefaultMaxAttempts` | 两条都在 | ✅ |
| T2.13 | 表里加 `wantReleases` 列：成功 1 / 上游失败 3 / 构造失败 1 / 没给图 3 | 四行数值与要求**逐字相同** | ✅ |
| T2.18 | `releaseCalls != DefaultMaxAttempts` | 已改 | ✅ |

---

## 二、质量发现（三档）

### 🔴 Critical —— **0 条**

无。

### 🟠 Important —— **0 条**

无。

### 🟡 Minor —— **6 条**

> 全部是**非阻塞**：不修不影响本卡验收，也不影响下游卡。协调方可记进账本留给最终评审。

---

**M-1｜`gatewayError.cause` 是「只写字段」，注释与事实不符（死代码 + 误导）**
- 位置：`internal/gateway/images.go:34`（注释）、`:47-48`（字段）、`:137` / `:147` / `:175` / `:196`（4 处赋值）
- 事实：`grep -rn "cause" internal/gateway/` 显示 —— `cause` **只有赋值、零次读取**。它**从来没有进过任何日志**：日志用的是 `failureSummary(err)`（「分类/状态码」摘要）与 `%T`（类型）。
- 为什么是问题：字段注释写「**cause 只进日志**」/「cause 是原始错误 —— **只进日志**」，会让后来的维护者以为「日志里能看到原始错误」，从而**不敢再往里加内容**（而原始错误恰恰可能带 token / 代理口令，见全局约束「错误信息里不回显凭据」）。这与 L21 的实际做法（日志只记类型/摘要）**说法相反**。
- 违反 brief 的哪一条：不违反任何硬性要求（brief §三·3.2 的参考实现原文就长这样）⇒ **属需求书自身的措辞缺陷被照抄**，**不判实施者违规**。
- 建议：把注释改成「cause 保留原始错误，**当前未进日志**（日志只留类型/摘要）」；或者干脆把 `cause` 删掉、把 `cause: err` 四处一并去掉（但那会偏离「照抄」的要求 ⇒ 建议改注释，成本最低）。

---

**M-2｜两处不可达分支（噪音代码）**
- 位置：`internal/gateway/images.go:98-101`（`if !errors.As(err, &ge) { return imgapi.Image{}, err }`）、`:112-119`（`if last == nil { …兜底 500… }`）
- 事实：`generateOnce` 的**每一个**错误出口都返回 `*gatewayError` ⇒ `errors.As` 永远命中 ⇒ 第 98-101 行不可达；`limit >= 1` ⇒ 循环至少跑一轮 ⇒ `last` 必非 nil ⇒ 第 112-119 行不可达。
- 为什么是问题：无功能影响，但这两处是「防御性代码」的味道 —— 读者会以为 `generateOnce` 可能返回别的错误类型，从而**不敢简化**。且第 112-119 行那段兜底 500 与「`last` 一定非 nil」的注释（`:108`）自相矛盾。
- 违反 brief 的哪一条：不违反（brief 的参考实现原文如此）。
- 建议：可留可删。若留，把注释改成「**兜底：理论上不可达**，只为不让 `nil` 逃出去」；若删，注意别引入未使用变量（硬约束 #13）。

---

**M-3｜【测试断言缺口】「上游给了 N 张图，只取第一张」这行日志无任何断言**
- 位置：`internal/gateway/images.go:213`（实现）/ `internal/gateway/images_test.go:228`（T42.5）
- brief 的要求：§二 **L9**「⚠️ 上游真给了多张图时，**丢掉多余的**（并记一行日志：只记张数，不含任何凭据）」。
- 事实：T42.5 只断言了 `data` 只有 1 条且等于第一张，**没有断言这行日志存在、也没有断言日志里不含图像字节**。
- 为什么是问题：这行日志是**唯一**会把「上游给了几张」写进日志的地方；将来有人改成 `s.logf("上游给了 %d 张图: %v", len(res.Images), res.Images)`（把图塞进日志）**不会有任何测试变红** ⇒ 直接违反全局约束「错误信息里不回显凭据」的精神（图像字节不是凭据，但同属「不该进日志的大块数据」）。
- 我的探针 P-C 实测：当前日志**恰好**是 `上游给了 2 张图,只取第一张`，不含图像字节 ⇒ **实现是对的，缺的是回归保护**。
- 建议：在 T42.5 里加 2 行 —— 日志含「上游给了 2 张图」且不含第二张图的字节。

---

**M-4｜【测试断言缺口】`n = 10`（上限本身）没有端到端用例**
- 位置：`internal/gateway/openai_test.go:189`（T42.1 只覆盖**协议层**解析）/ 编排层无人覆盖
- brief 的要求：§二 **L1**「上限 **10**」+ **L9**「`data` 的长度恒等于 `n`」。
- 事实：编排层只打过 n=2（T42.3 是 3）/ n=3 / n=11。**没有任何用例跑过 n=10** ⇒ 「`n=10` 能拆出 10 张图、取 10 次号、还 10 次号」这条不变量没有回归保护；一个 off-by-one（例如把上限写成 9、或把循环写成 `i < n-1`）在 n=3 上是看不见的。
- 我的探针 P-A 实测：`n=10` ⇒ 生图 10 次 / 取号 10 次 / 归还 10 次 / `data` 恰好 10 条且字节**逐个对应** ⇒ **实现是对的，缺的是回归保护**。
- 建议：加一条 `TestServerHandlesMaxNEndToEnd`（复用现成的 `seqPool`/`seqClient`，成本很低）。

---

**M-5｜【测试断言缺口】T42.11 只断言状态码，没断言错误体的 `type`/`message`**
- 位置：`internal/gateway/images_test.go:489`（T42.11）
- brief 的要求：§二 **L8**「重试期间池空 ⇒ **保留上一次的上游失败（502）**」+ 协调方补充说明第 7 条②（不对称口径）。
- 事实：T42.11 断言了 `502` / `Acquire 2` / `生图 1`，但**没断言 `error.type`**。而「保留上一次的上游失败」这句话的准确含义恰恰是：**错误体仍然是上游错误（`upstream_error`）**，而不是「池空」（`no_account_available`）—— 后者同样是 502 但语义完全不同（P4-7 要按 `type` 细分状态码）。
- 我的探针 P-B 实测：当前实现给出 `type="upstream_error"`、`message="上游说凭据无效"` ⇒ **实现是对的**。但注意 `images.go:130-140` 里 503 的 `kind` 是 `kindNoAccount`，若将来有人把「重试期池空」也写成 `kindNoAccount` + `status=502`，**T42.11 仍会绿** ⇒ 这条不对称口径就失去保护了。
- 建议：在 T42.11 里加 `error.type == "upstream_error"` 与「message 不含『账号』」两条断言。

---

**M-6｜【测试断言缺口】T42.10 只断言 503，没断言 `error.type == "no_account_available"`**
- 位置：`internal/gateway/images_test.go:460`（T42.10）
- brief 的要求：§二 **L7** 状态码表（首发池空 ⇒ 503）+ L8（首发池空 ⇒ 503 而不是 502）。
- 事实：只断言了状态码 503 / Acquire 1 / Release 0 / 生图 0。`error.type` 没断言。
- 我的探针 P-B 实测：当前为 `type="no_account_available"`、`message="当前没有可用的账号"` ⇒ **实现是对的**。但 `kindNoAccount` 这个常量目前**没有任何一处测试钉住** —— 而 P4-7 要靠 `error.type` 做对外细分 ⇒ 值得现在就钉住。
- 建议：在 T42.10 里加 `error.type == "no_account_available"`。

---

### 👀 观察（不是缺陷；建议协调方记进账本 `deferred-minors.md`）

**O-1｜Transient 类失败**不换号** —— brief §二 L5 的论证有一处不完整**
- 事实：`internal/pool/state.go:240-242` ⇒ `TriggerTransient` 让账号**回到 `fresh`**（账号无罪）；而 `pool.Scheduler.pickCandidates` 只领 `fresh` 的号（`internal/pool/lease.go:186`）。
- 推论：「重试换号」这条**只对 401/403/429/额度用尽成立**（它们把号踢出 `fresh`）。对 **5xx / 网络错 / 未知错误**（`errmap` 归为 `TriggerTransient`）：
  - 池里只有 1 个号 ⇒ **3 次尝试全打在同一个号上**（烧它 3 次额度）；
  - 池里 ≥2 个号 ⇒ 靠 `used_count` 升序（`lease.go:163`，领用时 +1）把刚用过的号排到后面，**才换得开**。
- **不判为缺陷**：本卡实现**完全符合 brief**（每次重试都重新取号 ✅；且 §二 **L10** 已明确「不实现『一个请求内排除已用过的号』」⇒ 复用是**明文允许**的）。这是**需求书 L5 那句「换号是天然的」的论证不完整**，不是实现走样。
- 建议：记进账本，供 **P4-6（按张数记账）** 与 **P4-7（错误码定稿）** 知道「一次请求最多可能烧**同一个**号 3 次额度」。

**O-2｜ctx 取消后，子请求之间不查 ctx ⇒ 断连的客户端最多白领 n-1 个号**
- 事实：`generateAll`（`images.go:58-69`）在子请求之间**没有** ctx 检查；ctx 只在 `generateWithRetry` 里、且**只在 `attempt > 1` 时**查（`images.go:84-92`）。
- 推论：客户端断连后，剩下的每个子请求仍会各取一次号、发起一次（会因 ctx 已取消而立刻失败的）生图，然后归还。
- 我的探针 P-E 实测：`n=2`、第 1 次调用后取消 ctx ⇒ **取号 2 次 / 生图 2 次 / 归还 2 次**，终态 502 `upstream_error`。
- **不判为缺陷**：这正是 brief 补充说明第 7 条③「ctx 只在重试前检查」的**直接推论**，**符合规格**。代价只是「断连后多领几次号」（每次都快速失败并归还，不烧上游额度）。
- 建议：记进账本，供 **P4-3（限流）** 参考「断连流量对号池的额外扰动」。

---

## 三、我实际跑过的探针及其输出

> **纪律**：探针全部打在**真实代码**上（`git archive HEAD` 导出到仓库外的 `D:/lingoox_workspace/_review_p42`），**跑完已删除、未提交**；**没有改任何实现代码**；**没有用 `git checkout --`**（还原一律 `cp` pristine 副本 + `md5sum` 校验）；测试前**剥掉了 `OPENAI_*` 环境变量**。

### 3.1 探针文件（一次性，跑完已删）

`D:/lingoox_workspace/_review_p42/internal/gateway/zz_probe_test.go`（5 条探针，复用包内已有的 `seqPool` / `seqClient` / `imgResult` / `postJSON` / `okFactory` / `fixedNow`）

### 3.2 探针输出（真实）

```
$ env -u OPENAI_REFRESH_TOKEN -u OPENAI_ACCESS_TOKEN -u OPENAI_PROXY_API -u OPENAI_PROXY_FILE \
    go test ./internal/gateway/ -run 'TestProbe' -count=1 -v

--- PASS: TestProbeN10EndToEnd (0.00s)
--- PASS: TestProbeErrorKinds (0.00s)
    zz_probe_test.go:58: B1: status=503 type="no_account_available" message="当前没有可用的账号"
    zz_probe_test.go:70: B2: status=502 type="upstream_error" message="上游说凭据无效"
--- PASS: TestProbeMultiImageLog (0.00s)
    zz_probe_test.go:94: C: status=200 日志="上游给了 2 张图,只取第一张\n"
--- PASS: TestProbeStopsAfterFailedSubRequest (0.00s)
    zz_probe_test.go:114: D: status=502 取号=3 生图=3 归还=3
--- PASS: TestProbeCtxCancelAcrossSubRequests (0.00s)
    zz_probe_test.go:142: E: status=502 取号=2 生图=2 归还=2 正文={"error":{"message":"上游请求失败","type":"upstream_error",...}}
ok  	gptrgtry/internal/gateway	0.223s
```

| 探针 | 打的是什么 | 结论 |
|---|---|---|
| **P-A** `n=10` 端到端 | L1 上限 + L9 `len(data)==n` | 生图 10 / 取号 10 / 归还 10 / `data` 10 条且字节逐个对应 ⇒ **实现正确，但无回归保护**（M-4） |
| **P-B** 错误体的 `type`/`message` | L7/L8 的状态码与类别 | 首发池空 ⇒ `503 + no_account_available`；401 后重试期池空 ⇒ `502 + upstream_error + message="上游说凭据无效"`（**不含**「账号」字样）⇒ **实现正确，但断言缺口**（M-5 / M-6） |
| **P-C** 多图时的日志 | L9「记一行日志：只记张数，不含任何凭据」 | 日志**恰好**是 `上游给了 2 张图,只取第一张`，不含图像字节 ⇒ **实现正确，但无断言**（M-3） |
| **P-D** 子请求失败后的收尾 | L8「整个请求失败」 | 首个子请求失败 ⇒ 恰好 3 次尝试，**后续子请求不再取号** ⇒ 符合规格 |
| **P-E** ctx 取消跨子请求 | 补充说明第 7 条③ 的推论 | 取号 2 / 生图 2 / 归还 2 ⇒ 符合规格（O-2） |

### 3.3 变异自证的**独立复现**（2 条）

> 目的：不重复实施者已跑的 8 条，而是**独立验证「变异自证」这套方法本身可信**。

**P42-M5**（把 `retryable: trigger != pool.TriggerContentPolicy` 改成 `retryable: true`）：

```
锚点命中数 = 1
--- FAIL: TestServerDoesNotRetryContentPolicyRejection (0.00s)
--- FAIL: TestServerEndToEndWithRealPool (0.11s)
FAIL	gptrgtry/internal/gateway	0.449s
```

⇒ 与实施者报告 §5.2 的 P42-M5 行**完全一致**（红在 T42.8 + P4-1 的 T2.15）；**是断言失败，不是 panic、不是编译失败**。

**P42-M8**（`res.Images[0]` ⇒ `res.Images[len(res.Images)-1]`）：

```
锚点命中数 = 1
--- FAIL: TestServerTakesOnlyFirstImagePerSubRequest (0.00s)
--- FAIL: TestProbeMultiImageLog (0.00s)      ← 这条是**我自己加的探针**，也会红（同样断言「取第一张」）
FAIL	gptrgtry/internal/gateway	0.448s
```

⇒ 除我自己的探针外**只** T42.5 变红，**无 panic、无编译失败** ⇒ 印证了 brief 补充说明第 2 条（`res.Images[1]` 会越界 panic ⇒ 假红）的判断是对的。

**还原校验**（两次都一样）：

```
cp pristine_images.go → internal/gateway/images.go
md5 = cde8861fb3480aa2206c987212bf8c15   （= 变异前的 pristine md5 ✅ 一致）
go test ./internal/gateway/ -count=1  ⇒  ok  gptrgtry/internal/gateway  0.437s / 0.433s  （全绿）
```

⇒ **全程没用 `git checkout --`**；还原后 md5 与 pristine 逐字一致且全绿 ⇒ **实施者的变异自证可信**。

### 3.4 其它独立核验（不涉及跑测试）

| 检查项 | 命令 | 结果 |
|---|---|---|
| 索引版 gofmt（6 个文件） | `git show :<file> \| gofmt -d` | **6 个全部零输出** ✅ |
| 中文标点风格（M299） | Python 扫 `，：；（）` | **0 命中** ✅（句号用全角 `。`，其余半角） |
| 无 `time.Sleep` / 无真实域名 | grep | 零命中 ✅ |
| 无真实凭据 | 正则扫邮箱 / `sk-*` / `Bearer ` | 仅 `ops@example.invalid`（RFC 2606 保留域 `.invalid`，是占位值）✅ |
| 提交范围 | `git show --stat dfad4e0` / `6574be3` | 前者恰好 6 个 `internal/gateway/` 文件；后者只有报告 1 个文件 ✅ |
| 工作区干净 | `git status --short` | 空 ✅ |

---

## 四、T42.12 的口径（协调方 M442 裁定）核对

**裁定**：「以括号里的口径为准（Release 次数 == 全部尝试次数 == **4**）」，理由是括号那句可断言、正文的「3」是算术笔误、§二 L8 的不变量是「所有领过的号都要归还（不许漏号）」。

**实现的实际口径**（`internal/gateway/images_test.go:287` T42.12）：
- 生图 **4** 次 / 取号 **4** 次 / 归还 **4** 次 ⇒ **Release 次数 == 全部尝试次数 == 4 ✅ 与裁定一致**；
- 并且**加严**：逐个断言「每个领过的号 id 都在归还列表里、顺序一一对应」（`:322-328`）⇒ 「不许漏号」这条 L8 不变量被**更强**地钉住；
- 账本 M442 记的「实施者还**加严**了：逐个断言……」与实现**逐字对得上**。

**⇒ 实现与澄清后的口径完全一致，且比字面要求更强。裁定本身我也认可**：
「3 个号」在 `n=3`、子请求 2 耗尽 3 次尝试的情形下确实是算术笔误（真实值是 `1 + 3 = 4`），且「所有领过的号都要归还」这条不变量的准确形式本就是「归还次数 == 取号次数 == 全部尝试次数」。**无异议。**

（唯一可挑的一点：brief 的**正文**那一行仍留着一个自相矛盾的「3 个号」字样 —— 卡片已按 M442 改写，brief 若是唯一副本需同步，否则下一个实施者会再撞一次。**已记入 §六 建议 3**。）

---

## 五、⚠️ 无法从 diff 判定的项（不猜）

| # | 项 | 为什么判不了 | 建议 |
|---|---|---|---|
| U-1 | **全量 `go build ./... && go vet ./... && go test ./... -count=1` 全绿** | 评审方法明确要求「不要重复跑实施者已经跑过的同一份测试」；我采信报告 §4.7 的真实输出 + 协调方账本记载的独立验收结论 | 无需处理（协调方已独立复跑过） |
| U-2 | **P4-1 那批「不许改」的用例在 P4-2 之后仍原样绿** | 同上；且其中三条护栏用例（T2.15 / `TestServerReleasesWithUncancelledContext` / T2.20）在 diff 里**零 hunk**（我已逐 hunk 核对），它们若不绿只能是**实现**变了 —— 而实现的四处日志措辞我已逐字比对过 | 无需处理 |
| U-3 | **`internal/pool` / `internal/imgapi` 的行为在本卡前后是否完全一致** | 本卡没动这两个包（`git show --stat` 已证），但它们的行为（例如 `TriggerTransient ⇒ fresh`、`pickCandidates` 的排序）我是**读当前代码**推断的，没有在 P4-1 的基线上复跑对照 | O-1 已把推断的依据与结论写清，供协调方判断是否需要单独立卡 |
| U-4 | **真 sqlite 池 + 真上游的端到端行为** | 本卡全部用例都是假件/假客户端（符合 brief），**真池 × 真上游的组合路径**只有 P4-1 留下的 T2.15 一条，且它在上游 401 后就断了（没有覆盖「真池里有多号 + 真上游成功」的组合） | 若 P4-6/P4-7 需要，建议在那两张卡里补一条真池 × 假上游的多号用例 |
| U-5 | **`n=10` 在真实部署下的额度影响** | 需要真实账号池与真实上游，超出本卡范围 | 已由方案 §二 L13 + §七 转交 P4-3/P4-6（账本 M443 第 2 条已升级为硬前置） |

---

## 六、我建议协调方怎么处置

1. **本卡可以置 `done`**（规格 ✅、Critical 0 / Important 0）。M-1~M-6 全部进 `deferred-minors.md`，**不进修复循环**。
2. **账本要新增 3 条**（我已把正文写好，协调方按格式落账即可）：
   - **M4xx｜`gatewayError.cause` 是只写字段 + 注释说「只进日志」但它从未进过日志**（`images.go:34/47-48`）—— 建议改注释（一行成本），或与方案一起统一删字段。**注意**：这是 brief §三·3.2 参考实现的原话 ⇒ 若改，要同步改方案/卡片，否则下个实施者又会照抄回去。
   - **M4xx｜Transient 失败不换号**（`state.go:240-242`）—— §二 L5 的「换号是天然的」只对 401/403/429/额度用尽成立；transient 时池里只有 1 个号就会连打它 3 次。**供 P4-6/P4-7 记账与定稿时参考**（L10 已明文允许复用 ⇒ 不是缺陷）。
   - **M4xx｜ctx 取消后子请求之间不查 ctx** ⇒ 断连流量最多白领 n-1 个号（每次快速失败并归还，不烧上游额度）。**供 P4-3 参考**。
3. **brief 的正文小尾巴**：brief §五 T42.12 那一行仍写着「3 个号都被归还」（卡片已按 M442 改写、账本已裁定）。**建议把 brief 也同步改成「全部尝试过的号 == 4」**，否则下一个读 brief 的人会再被那个「3」绊一次。
4. **若协调方愿意花 20 分钟**，把 M-3/M-4/M-5/M-6 四条断言缺口补上（一条 `TestServerHandlesMaxNEndToEnd` + 三处各加 1~2 行断言即可，全在 `images_test.go` 里，不碰实现）。这四条是本卡**唯一**还有改进空间的地方 —— 实现本身是对的，缺的只是回归保护。
5. **不要**因为本评审就改 `internal/gateway/**` 的实现：M-1 改注释、M-2 删死代码都属于「照抄」纪律的例外，若要动请先改方案（brief 的 §三·3.2 是逐字参考实现）。

---

*（本报告由任务评审者出具；**未修改任何实现代码**；探针与副本已删除、未提交；仓库工作区保持干净。）*
