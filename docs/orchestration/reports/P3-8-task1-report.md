# P3-8 Task 1 报告 —— 池侧的失败词表与映射规则

- 卡:`docs/orchestration/tasks/P3-8.md`(技术方案 `.superpowers/sdd/2026-12-02-p3-8-errors/task-1-brief.md` §一~§八)
- 范围:Task 1(池侧词表 + 映射规则 + 10 条测试 + 变异 M1~M7);**不做**桥包(Task 2)、不做对外错误码、不做 403 阈值、不做后台续期。
- 分支/工作区:`.claude/worktrees/feature+p2-imgapi-fingerprint-templates`(worktree),分支 `worktree-feature+p2-imgapi-fingerprint-templates`。

---

## 一、改了哪些文件、为什么

| 文件 | 动作 | 为什么 |
|---|---|---|
| `internal/pool/errors.go` | **新增**(package `pool`) | 池侧的失败词表 `FailureKind`、可移植描述 `Failure`、映射方法 `Failure.Classify()`、换号判定 `SwitchAccount(kind)`。这一层是「上游错误 ⇒ 池的状态机触发」中间那片缺失的层:池的 `Trigger`/`Params` 词表是 P3-3 定的,`Scheduler.Release` 是 P3-4 定的,谁把上游错误翻译成 `(Trigger, Params)` 一直空着 ⇒ P4-1 网关只能自己手写一份映射(没法单测、也会漂)。 |
| `internal/pool/errors_test.go` | **新增**(package `pool_test`) | brief §五 的 T1.1~T1.10 共 10 条测试。包名必须是 `pool_test`:`internal/pool/sqlite` 依赖 `internal/pool`,若在 `package pool` 内的测试文件 import sqlite ⇒ import cycle。 |

**没有改**任何既有文件:`internal/pool/state.go`(P3-3 的词表与迁移规则)、`internal/pool/lease.go`(P3-4 的归还与计数)、`internal/pool/imgquota/`(Task 2 要改它的包注释)、`internal/imgapi`(P2-5 的分类规则,只读)、`docs/orchestration/tasks/P3-8.md`(卡片状态由协调方统一改写)。

**边界自证**:`internal/pool` **不 import `internal/imgapi`**(规格 §12.3 / P3-2 决定 D5)。`internal/pool/errors.go` 的 import 块只有一行 `import "time"`;`grep -rn "internal/imgapi" internal/pool/` 的命中全部是注释里的说明文字(`internal/pool/imgquota/imgquota.go` 是**另一个包**、它是 P3-6 的桥包,不在本 Task 范围)。本 Task 根本用不到 imgapi,没有顺手 import。

**凭据面**:`Failure` 只带 `{Kind, Status, RetryAfter, ResetAt}` —— **不含上游原文、不含任何凭据**(L3)。两个新文件里没有任何邮箱 / token / 真实域名;测试里没有账号数据,不需要占位凭据(纯函数映射,零 IO、零网络 ⇒ 全离线)。

---

## 二、实现要点(与 brief §二 的对应)

`internal/pool/errors.go` 的结构与 brief §二 的参考实现一致:

- `FailureKind`:`FailureUnknown`(零值)/ `FailureUnauthorized` / `FailureRateLimited` / `FailureForbidden` / `FailureQuotaExhausted` / `FailureContentPolicy` / `FailureTransient`,7 个值,`iota` 排列。
- `FailureKind.String()`:6 个非 unknown 分类各一个稳定短名;`FailureUnknown` ⇒ `"unknown"`。
- `Failure{Kind, Status, RetryAfter, ResetAt}`:`Status` **只作诊断信息**(L10),判定一律以 `Kind` 为准。
- `Failure.Classify() (Trigger, Params)`:
  - 401 ⇒ `TriggerUnauthorized`;429 ⇒ `TriggerRateLimited` + **只**设 `Params.RetryAfter`;403 ⇒ `TriggerForbidden`;
    额度 ⇒ `TriggerQuotaExhausted` + **只**设 `Params.ResetAt`;策略 ⇒ `TriggerContentPolicy`;
    其余(含 `FailureTransient`、`FailureUnknown`、任何未来新增的 kind)⇒ `TriggerTransient`。
  - `Params.Now` / `Params.ForbiddenThreshold` / `Params.SuspectWindow` **一律留零值**(P3-9 / P3-4 的事)。
  - ⚠️ **两套时间线结构上不可能串**:switch 分支里每个分支只读自己那一个时长字段,跨分支没有共用变量 ⇒ 429 分支根本看不到 `f.ResetAt`。
- `SwitchAccount(k FailureKind) bool`:**只有** `FailureContentPolicy` 返回 `false`,其余(含 `FailureUnknown`)返回 `true`(L7)。

---

## 三、测试清单(每条断言的是什么)

文件:`internal/pool/errors_test.go`(package `pool_test`)。

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T1.1 | `TestClassify_Unauthorized` | `Failure{Kind: FailureUnauthorized, Status: 401}.Classify()` 的 Trigger **等于** `pool.TriggerUnauthorized`(401 要走「待续期」那条路,不能直接判死)。 |
| T1.2 | `TestClassify_RateLimitedCarriesRetryAfter` | 429 ⇒ Trigger **等于** `pool.TriggerRateLimited`,且 `Params.RetryAfter` **等于**上游给的 `30s`(冷却时长不能丢;丢了号 0 秒后又被拉起来)。 |
| T1.3 | `TestClassify_Forbidden` | 403 ⇒ Trigger **等于** `pool.TriggerForbidden`(进 403 计数那条路)。 |
| T1.4 | `TestClassify_QuotaExhaustedCarriesResetAt` | 额度 ⇒ Trigger **等于** `pool.TriggerQuotaExhausted`,且 `Params.ResetAt` **等于**上游给的恢复时刻(丢了就退化成兜底 6 小时)。 |
| T1.5 | `TestClassify_ContentPolicy` | 策略 ⇒ Trigger **等于** `pool.TriggerContentPolicy`,并**额外**断言它 **不等于** `pool.TriggerForbidden`(策略拒绝绝不能进 403 计数)。 |
| T1.6 | `TestClassify_TransientAndUnknown` | `FailureTransient` **与** 零值 `Failure{}`(落在 `FailureUnknown`)⇒ Trigger **都是** `pool.TriggerTransient`(分不出来的一律按瞬时故障:换号、账号无罪);并**额外**断言 `FailureUnknown` 是零值(`int(pool.FailureUnknown) == 0`)。 |
| T1.7 | `TestClassify_TwoTimelinesNeverCross` | 429 的 `Failure` **即使带着 `ResetAt`** ⇒ `Params.ResetAt` **仍是零**、且 `Params.RetryAfter` 仍是自己那条线的 `30s`;额度的 `Failure` **即使带着 `RetryAfter`** ⇒ `Params.RetryAfter` **仍是零**、且 `Params.ResetAt` 仍是上游给的那个时刻(两套时间线不串)。 |
| T1.8 | `TestSwitchAccount_OnlyContentPolicyKeepsAccount` | `SwitchAccount`:策略 ⇒ `false`;401/429/403/额度/瞬时/未知 ⇒ **全部** `true`(逐个 kind 断,不是只断一个)。 |
| T1.9 | `TestClassify_LeavesNowAndThresholdsToCaller` | 对**全部 7 个 kind** 断:`Params.Now` 留零、`Params.ForbiddenThreshold == 0`、`Params.SuspectWindow == 0`(映射只做映射;阈值归 P3-9、嫌疑窗口归 P3-4)。 |
| T1.10 | `TestFailureKind_String` | 7 个 kind 逐个断短名:`unknown` / `unauthorized` / `rate_limited` / `forbidden` / `quota_exhausted` / `content_policy` / `transient`(短名进日志,改名就是改日志格式)。 |

TDD 顺序:先写测试 → `go test ./internal/pool/ -count=1` ⇒ **FAIL**(`undefined: pool.Failure` 等 10 处编译错误,证明 `Failure` 尚不存在)→ 写实现 → **PASS**。

---

## 四、变异自证(M1~M7)逐条证据

工具:临时脚本 `.tmp-p38-mut/mut.py`(Python3),**用完即删、不提交**(已 `rm -rf` 并从 `git status` 确认工作区只剩两个目标文件)。

脚本纪律(账本 M234):
1. pristine 副本 `cp` 一份留底(`internal/pool/errors.go` ⇒ `.tmp-p38-mut/pristine_errors.go`,md5 = `b7f07f8fc8bd03eeb79e81984d82ff1d`);
2. **每条**变异前后都从 pristine 还原并 **md5 校验**工作区 == pristine;
3. 每条变异**打印 anchor 命中次数**,≠1 立即中止(不等 1 就不算「改坏」);
4. 跑对应测试,记录红/绿与失败断言原文;
5. 收尾再还原一次并校验 md5。
   ⚠️ 全程**没有**用 `git checkout --`。

**基线**:还原后的 pristine 版本 `go test ./internal/pool/ -count=1` ⇒ **PASS**(不绿就中止,不跑变异)。

### M1 —— `Classify` 把 429 映射成 `TriggerTransient`

- 改法:anchor `return TriggerRateLimited, p` ⇒ `return TriggerTransient, p`
- anchor 命中:**1 次**
- 变红:`TestClassify_RateLimitedCarriesRetryAfter` ⇒ **RED**
- 红因(测试输出原文):`errors_test.go:30: 429 失败 ⇒ TriggerRateLimited;实际得到 transient` —— 与表里「触发类型不对(冷却变成换号了事)」一致
- 还原:`pristine md5=b7f07f8f…  worktree md5=b7f07f8f…  => 一致`

### M2 —— `Classify` 在 429 时**也**把 `f.ResetAt` 塞进 `Params`

- 改法:anchor `p.RetryAfter = f.RetryAfter` ⇒ 该行 + 新增一行 `p.ResetAt = f.ResetAt`
- anchor 命中:**1 次**
- 变红:`TestClassify_TwoTimelinesNeverCross` ⇒ **RED**
- 红因:`errors_test.go:114: 429 的失败不许带出 Params.ResetAt(两套时间线不能串);实际得到 2026-12-02 16:00:00 +0000 UTC` —— 与表里「两套时间线串了」一致
- 还原:md5 一致

### M3 —— `Classify` 把额度映射成 `TriggerRateLimited`

- 改法:anchor `return TriggerQuotaExhausted, p` ⇒ `return TriggerRateLimited, p`
- anchor 命中:**1 次**
- 变红:`TestClassify_QuotaExhaustedCarriesResetAt` ⇒ **RED**
- 红因:`errors_test.go:54: 额度用完 ⇒ TriggerQuotaExhausted;实际得到 rate_limited` —— 与表里「额度与冷却被混成一条线」一致
- 还原:md5 一致

### M4 —— `Classify` 把策略映射成 `TriggerForbidden`

- 改法:anchor `return TriggerContentPolicy, p` ⇒ `return TriggerForbidden, p`
- anchor 命中:**1 次**
- 变红:`TestClassify_ContentPolicy` ⇒ **RED**
- 红因:`errors_test.go:67: 策略拒绝 ⇒ TriggerContentPolicy;实际得到 forbidden` —— 与表里「策略拒绝会进 403 计数(烧好号)」一致
- 还原:md5 一致

### M5 —— `Classify` 把瞬时映射成 `TriggerContentPolicy`

- 改法:anchor `return TriggerTransient, p`(default 分支)⇒ `return TriggerContentPolicy, p`
- anchor 命中:**1 次**
- 变红:`TestClassify_TransientAndUnknown` ⇒ **RED**
- 红因:`errors_test.go:88: 瞬时故障 ⇒ TriggerTransient;实际得到 content_policy` 与 `errors_test.go:88: 未分类 ⇒ TriggerTransient;实际得到 content_policy` —— 与表里「瞬时故障被当成『不该换号』」一致
- 还原:md5 一致

### M6 —— `Classify` 把 401 映射成 `TriggerRefreshFailed`

- 改法:anchor `return TriggerUnauthorized, p` ⇒ `return TriggerRefreshFailed, p`
- anchor 命中:**1 次**
- 变红:`TestClassify_Unauthorized` ⇒ **RED**
- 红因:`errors_test.go:19: 401 失败 ⇒ TriggerUnauthorized;实际得到 refresh_failed` —— 与表里「401 直接判死(续期机会没了)」一致
- 还原:md5 一致

### M7 —— `SwitchAccount` 对策略拒绝返回 `true`

- 改法:anchor `return k != FailureContentPolicy` ⇒ `return true`
- anchor 命中:**1 次**
- 变红:`TestSwitchAccount_OnlyContentPolicyKeepsAccount` ⇒ **RED**
- 红因:`errors_test.go:154: content_policy 的换号判定应为 false;实际得到 true` —— 与表里「策略拒绝也换号(白烧别的号)」一致
- 还原:md5 一致

### 收尾

```
[还原] 收尾  pristine md5=b7f07f8fc8bd03eeb79e81984d82ff1d  worktree md5=b7f07f8fc8bd03eeb79e81984d82ff1d  => 一致
pristine md5 = b7f07f8f… ;收尾 md5 = b7f07f8f…
全部 7 条变异都变红,且工作区已还原到 pristine。
```

> 中途有一次脚本自身崩了(Windows 控制台 GBK 编码打不出 `⇒` ⇒ `UnicodeEncodeError`),**崩在改坏之后、还原之前**,工作区当时确实留着 M1 的变异。已从 pristine 副本 `cp` 回去并用 md5 校验一致(`b7f07f8f…` = `b7f07f8f…`),之后才修脚本(改用 ASCII 箭头 + `PYTHONIOENCODING=utf-8`、并修掉「重跑时把上次没还原干净的文件当成新基线」的隐患)重跑,上面这份输出是**修好之后**的完整一轮。

---

## 五、验收命令的实测输出

```
$ go build ./...                      ⇒ BUILD OK
$ go vet ./...                        ⇒ VET OK
$ go test ./... -count=1              ⇒ 全部 ok(cmd/regtest, internal/auth, browserfp, fingerprint,
                                        httpclient, imgapi, mailbox, pkce, pool, pool/imgquota, pool/sqlite,
                                        prooftoken, proxy, register, sentinel, so, totp, turnstile, util)
$ go test ./internal/pool/ -count=1   ⇒ ok   gptrgtry/internal/pool  3.3s
$ go test ./internal/pool/ -count=1 -run 'TestClassify_|TestSwitchAccount_|TestFailureKind_' -v
                                      ⇒ 10 条新测试全 PASS
```

格式验法(**看索引**,因为 `core.autocrlf=true`):

```
$ gofmt -l internal/pool/errors.go internal/pool/errors_test.go   ⇒ (无输出 = 干净)
$ git show :internal/pool/errors.go     | gofmt -d               ⇒ (无输出 = 干净)
$ git show :internal/pool/errors_test.go | gofmt -d               ⇒ (无输出 = 干净)
```

---

## 六、与 brief **不一致**的地方(不偷改 brief,交协调方裁定)

1. **注释排版被 gofmt 改了形状(唯一一处文字层面的偏离)。**
   brief §二 的参考实现里 `Classify` 的文档注释用了「`- ` 列表项 + Tab 缩进续行」的写法;Go 1.25 的 gofmt 会把这种 doc comment 重排(列表项与续行之间插 `//` 空行、Tab 续行被并进列表项),结果**语义被读歪**了(例如「哪怕 Failure 里两个时长都带着…」被读成 429 那条列表项的续行)。
   ⇒ 我把同一段话改成**平铺的段落**(去掉列表符号与 Tab 缩进),**措辞一字未改**,只换排版,`gofmt -d` 干净且语义不变。
   **brief §二 的代码块若照抄进仓库,`git show :file | gofmt -d` 会有真实差异** ⇒ 建议 brief 后续同步这一处排版(或明确「以 gofmt 为准」)。

2. **`Classify` 的接收者用值接收者 `func (f Failure) Classify()`**(brief §二 的代码块),而 brief §八 Task 1 的 Produces 写的是 `(*pool.Failure).Classify`。
   两者不冲突:值接收者的方法同时在 `Failure` 与 `*Failure` 的方法集里,`f.Classify()` 与 `(&f).Classify()` 都能调。**按 §二 的代码块实现**(值接收者),因为 `Failure` 是个小结构(≤ 40 字节)、值接收体没有额外分配。若评审要求指针接收者,改一行即可,测试不用动。

3. **三条测试比 brief 的字面要求更严(加强,不是削弱)**:
   - T1.6 额外断言 `FailureUnknown` 是零值(brief §二 的注释明确它是零值,但测试表没列);
   - T1.5 额外显式断言策略拒绝 **不等于** `TriggerForbidden`(brief 表格里那句「(不是 TriggerForbidden)」本身就是断言内容);
   - T1.7 额外断言「自己那条时间线仍然在」(429 ⇒ `Params.RetryAfter == 30s`;额度 ⇒ `Params.ResetAt` 保留)—— 两套时间线**不串**只保证「对面那条是零」,补上这条才能同时保证「自己那条没被弄丢」。
   若评审要求严格逐字对齐,删掉这三处多余断言即可,不影响任何变异结论。

4. **变异脚本放在 worktree 内的临时目录**(` .tmp-p38-mut/`,用完 `rm -rf` 已删),不是 `/tmp`。因为 Python 脚本要读工作区文件、又要用 `go test` 在 worktree 里跑。已确认 `git status` 只剩两个目标文件,临时脚本**没有进索引**。

5. **本报告文件本身没有提交。** 按任务要求「只提交 `internal/pool/errors.go` 与 `internal/pool/errors_test.go` 这两个文件」,报告写在工作区但**留在索引之外**,请协调方决定何时以 `docs(...)` 提交。

---

## 七、我**没有**验证、但认为有风险的地方

1. **与 `Scheduler.Release`(P3-4)的接线没在本 Task 验过。** 本 Task 只保证「`Classify` 产出的 `Params` 里 `Now` 是零」;真机上 `Params.Now` 由调度器时钟填、429 的 `status_until = now + retry_after`、额度的 `status_until = ResetAt` 这些**落库行为**属 Task 2 的端到端测试(T2.9~T2.14)。若将来发现 `Scheduler.Release` 在 `Params.RetryAfter == 0` 时的兜底与 `Failure.RetryAfter == 0` 的语义不一致(一个用 `DefaultCooldown`、另一个用上游兜底),出问题在这里 —— 本 Task 的 `Classify` 只做搬运。
2. **`Failure.Status` 不参与判定 ⇒ 调用方若自己按 `Status` 分支,就会绕过本卡的规则。** `Status` 存在的唯一理由是诊断(L10)。Task 2 的 `errmap` 与 P4-1 的网关都**不要**再写第二份「按状态码分支」的逻辑。
3. **`FailureKind` 的零值语义**:任何**未来新增**的 kind(比如上游加了 402)落到 `Classify` 的 `default` 分支 ⇒ `TriggerTransient`(换号、账号无罪)。这是有意为之(L8),但意味着**新增 kind 必须同时改 `Classify` 与 `String()`**,否则日志里会显示成 `"unknown"` 而排查时看不出是哪一类。建议 Task 2/后续卡片在 `internal/imgapi` 侧新增 sentinel 时,同步在本文件加一条 kind + 一条 `String()` + 一条测试。
4. **`Failure` 里两个时长字段同时存在**,靠「分支只读自己那个字段」来保证不串 —— 这是**结构上的**保证(不是靠调用方记得别传错),但它依赖「`Classify` 的 switch 分支不共享局部变量」这一写法约定。将来有人重构成分支表驱动时,**极易**把两条时间线揉进同一个 `Params`。T1.7 正是钉这一点的测试,重构时必须让它继续红。
5. **`SwitchAccount` 收的是 `FailureKind` 而不是 `Failure`**,网关侧要先从 `Failure` 里取 `Kind`;如果调用方手上只有 `Trigger`(比如 `errmap.Map` 的返回值),就**问不到**换号判定 —— 那条路径上换号与否是**内建的**(每个 Trigger 只对应一个 Kind)。P4-1 的网关建议走 `errmap.From` 拿 `Failure` 再问 `SwitchAccount`,别只用 `Map`。
6. **没有端到端验证「策略拒绝 ⇒ 落库 `fresh` 且 `forbidden_count` 不变」** —— 这条是 Task 2 的 T2.13。本 Task 只保证映射成 `TriggerContentPolicy`(不是 `TriggerForbidden`);**状态机那侧恒不计数**是 P3-3 已经做过的保证(读 `internal/pool/state.go` 的 `stepRequestOutcome`:`TriggerContentPolicy` 分支不设 `CountForbidden`),我**只读过**这段代码,没有在本 Task 里跑测试证明它。
7. **`internal/imgapi` 侧的实际 sentinel 形状没有核。** 我按 brief §三 的描述假定 `imgapi.Error` 有 `Status`/`RetryAfter`/`ResetAt` 字段、且 5xx 时 `Kind == nil`(`kindForStatus` 只认 401/403/429)。**没有读 `internal/imgapi` 的源码去核实**(本 Task 不该碰它)。若实际字段名或 `Kind` 的类型不同,Task 2 的 `errmap` 需要改,但 Task 1 的产物不受影响。
8. **`internal/pool` 不 import `internal/imgapi` 这条边界,本 Task 没有任何自动化守卫测试**(只有我的 grep + 编译通过)。真正的守卫(比如一个「pool 包不得 import imgapi」的检查)不在本卡范围 —— 但**它是最容易破的一条**。至少 Task 2 的 `errmap` 落地后,应当有一条反向检查(`grep`/架构测试)盯着这条。

---

## 八、提交

只提交两个文件(显式路径 spec,无 `git add -A`):

```bash
git add internal/pool/errors.go internal/pool/errors_test.go
git commit -m "feat(pool): 上游失败的池侧词表与映射规则 —— 429/401/403/额度/策略各走各的

Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

提交 SHA:**`8379465d4ad985d4c65948b66133b80d7ead0f13`**(`feat(pool): 上游失败的池侧词表与映射规则 —— 429/401/403/额度/策略各走各的`),
提交里**只有** `internal/pool/errors.go` 与 `internal/pool/errors_test.go` 两个文件(323 行新增)。
(本报告文件当时未进索引;修复轮 1 后由**单独一个提交**收录 —— 见 §九。)

---

## 九、修复轮 1(评审 Approved / Critical 0 / Important 0 / Minor 7)

评审结论:**Approved**(Critical 0 / Important 0 / Minor 7),并由评审者**独立复现**了本报告 §四 的 M1~M7(7/7 全红、红因与 brief §六 表三方一致、无恒真变异、还原 md5 一致)。

协调方授权改其中 **3 条 Minor**(账本 M269 / M270 / M271),其余 4 条登记进账本、不改。
**约束:只改 `internal/pool/errors.go` 与 `internal/pool/errors_test.go`;行为一个字都不许变**(映射结果、签名、API 面全部原样)。

### M269 —— 删掉 `TestClassify_ContentPolicy` 里那条恒假的断言

- 删掉:

  ```go
  	if tr == pool.TriggerForbidden {
  		t.Fatal("策略拒绝绝不能映射成 TriggerForbidden(那会进 403 计数)")
  	}
  ```

  它永远进不去(前一条断言已把 `tr` 钉死在 `TriggerContentPolicy`,两者是不同常量)⇒ 不增加任何检出能力,却占着「证据」的位置。
- **理由没有一起删掉**,改成一条注释留在原处:

  ```go
  	// ⚠️ 为什么策略拒绝**不能**等于 TriggerForbidden:
  	//	Forbidden 那条路会 forbidden_count +1,超阈值封号 —— 一句违禁 prompt 就烧掉一个好号。
  	//	(策略拒绝 ⇒ TriggerContentPolicy 这条断言本身就钉住了它;这里不再写一条恒假的断言。)
  ```

- **检出能力未变**:M4(策略 ⇒ `TriggerForbidden`)仍然让 `TestClassify_ContentPolicy` 变红 —— 见下面 §十 的重跑证据。

### M270 —— `Classify` 的 `default` 分支注释点一句「`FailureTransient` 也走这里」

```go
	default:
		// ⚠️ 分不出来的一律按「瞬时故障」:换号,但账号无罪(规格 §5.1 最后一行)。
		//	**FailureTransient 也走这里**(它与 default 同义,不必单开 case)。
		//	⚠️ default **不能删**:只留 case 的话,越界的 Kind 会落回**零值 TriggerLeased** ⇒ 静默出错。
		return TriggerTransient, p
```

- **没有**加显式 `case FailureTransient:`(会和 `default` 重复);
- **没有**删 `default`(只留 case 的话,越界的 `Kind` 会落回**零值 `TriggerLeased`** ⇒ 静默出错,比现在更糟);
- 只是注释,`return TriggerTransient, p` 一个字没动 ⇒ **行为不变**。

### M271 —— 基准时刻变量改名 `errBase` ⇒ `errBaseTime`

- 与同包 `internal/pool/quota_test.go` 的 `quotaBaseTime` 命名对齐(同包 `pool_test` 里避免「两个不同用途的 base」观感)。
- 文件内**全部 7 处**引用都改了(变量声明 1 处 + 使用 6 处:`T1.4`、`T1.7` 三处、`T1.9` 一处):
  `errBase` → `errBaseTime`(改名由脚本按词边界 `\berrBase\b` 全量替换,共 7 处,改完 grep 确认无残留 `errBase`)。
- 纯改名,断的仍是同一批断言 ⇒ **行为不变**。

### 本轮验收

```
$ gofmt -l internal/pool/errors.go internal/pool/errors_test.go   ⇒ (无输出 = 干净)
$ git show :internal/pool/errors.go     | gofmt -d               ⇒ (无输出 = 干净)
$ git show :internal/pool/errors_test.go | gofmt -d               ⇒ (无输出 = 干净)
$ go build ./...                      ⇒ OK
$ go vet ./...                        ⇒ OK
$ go test ./... -count=1              ⇒ 19 个包全 ok
$ go test ./internal/pool/ -count=1 -run 'TestClassify_|TestSwitchAccount_|TestFailureKind_' -v
                                      ⇒ 10 条新测试全 PASS
```

提交(显式路径 spec,无 `git add -A`;只含那两个文件):

```
3f5db5a5af41ca1782f4161199b15a590966cbe2
style(pool): 评审 Minor 三条 —— 去掉恒假断言、点明 Transient 走 default、基准时刻改名
 internal/pool/errors.go      |  2 ++
 internal/pool/errors_test.go | 20 ++++++++++----------
```

---

## 十、修复轮 1 的变异重跑(M1~M7 检出能力复核)

因为 M269 动了一条测试的断言,本轮**重跑了全部 7 条变异**,确认检出能力没变。
纪律同前(pristine 副本 + md5 校验 + anchor 命中次数 ≠1 即中止;临时脚本用完即删、不提交):

| 变异 | anchor(命中次数) | 变红的测试 | 结果 |
|---|---|---|---|
| M1 | `return TriggerRateLimited, p`(1) | `TestClassify_RateLimitedCarriesRetryAfter` | RED |
| M2 | `p.RetryAfter = f.RetryAfter`(1) | `TestClassify_TwoTimelinesNeverCross` | RED |
| M3 | `return TriggerQuotaExhausted, p`(1) | `TestClassify_QuotaExhaustedCarriesResetAt` | RED |
| M4 | `return TriggerContentPolicy, p`(1) | `TestClassify_ContentPolicy` | RED |
| M5 | `return TriggerTransient, p`(1) | `TestClassify_TransientAndUnknown` | RED |
| M6 | `return TriggerUnauthorized, p`(1) | `TestClassify_Unauthorized` | RED |
| M7 | `return k != FailureContentPolicy`(1) | `TestSwitchAccount_OnlyContentPolicyKeepsAccount` | RED |

关键一条:**M4 仍然让 `TestClassify_ContentPolicy` 变红** ⇒ 被删掉的那条断言确实是恒假的、没有承担任何检出职责(删它不损失任何检出能力)。
每条变异前后都从 pristine 还原并校验 md5 一致(`b15fd27132e1c158769605a46e4c1a92` = `b15fd27132e1c158769605a46e4c1a92`),收尾再还原一次仍一致。全程未用 `git checkout --`。
