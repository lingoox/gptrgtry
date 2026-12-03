---
id: P4-6-task2-report
card: P4-6
task: Task 2
status: DONE
commit: "b3eb8a2"
date: "2026-12-03"
---

# P4-6 Task 2 报告 —— 网关埋点与查询（`internal/gateway/usage.go` + `server.go` 改四处）

## 一、状态

**DONE** —— 实现与 brief **逐字一致**（参考实现照抄，未做任何「优化」）、验收全绿、
九条变异（P46-M8~M16）**每条都真的让测试变红**，且红在 brief 表里写的那条用例上。

- commit：`b3eb8a2`（`feat(gateway): 生图用量埋点 + 按 apikey 查用量`）
- 本报告单独提交一次（见 §八）。

## 二、交付物（只有 brief 指定的 3 个文件，不许多写）

| 文件 | 动作 | 行数 | 说明 |
|---|---|---|---|
| `internal/gateway/usage.go` | 新建 | 96 | `UsageSink` 接口、`usageSubject`（令牌 id / `ip:`+远端 IP）、`recordUsage`（响应写完后记、落库失败只记日志、用 `context.WithoutCancel`）、`UsageQuerier`（`SummaryBySubject` / `SummaryBySecret`） |
| `internal/gateway/usage_test.go` | 新建 | 397 | T46.10~T46.21 十二条用例 + `recordingSink` / `orderRecorder` 两个假件 |
| `internal/gateway/server.go` | 修改 | 285（+19 / -1） | **只改 §三·3.6 的四处**（见 §三） |

- **未新增依赖**：`go.mod` / `go.sum` **一字未动**（`internal/gateway` 只 import 标准库 +
  仓库内的 `internal/token` / `internal/usage`）。
- **未碰** `internal/gateway/token.go` / `whitelist.go` / `limiter.go` / `images.go` / `openai.go` /
  `clientaddr.go`，**未碰** `internal/usage/**`，**未新建**别的文件。
- 临时辅助工具（变异自证的副本目录 `C:\Users\admin\AppData\Local\Temp\p46mut` 与脚本
  `p46mut_harness.py`）**已删除**，**未进提交**（提交用显式 pathspec，见 §八）。

## 三、做了什么

1. **照抄** brief §三·3.5 的 `internal/gateway/usage.go` 全文（**逐字一致**，未做任何改写）。
2. **照抄** brief §三·3.6 的 `server.go` **四处**改动：
   - ① `Server` 结构体加 `usageSink UsageSink`（在 `authenticator` 之后）；
   - ② `ServerOptions` 加 `UsageSink UsageSink`（在 `Authenticator` 之后）；
   - ③ `NewServer` 加 `usageSink: opts.UsageSink,`；
   - ④ `handleImages` 改两处：
     - **④-a** 白名单块的注释从「**白名单在最前面**」改成**相对顺序**的表述
       （顺带闭合 **M506**：先认「你是谁」(令牌),再判「你能不能来」(名单)）；
     - **④-b** 成功与失败两处响应改写成「**先写响应，写完再记用量**」——
       失败路径记 `Images=0, OK=false, ErrorKind=<对外类别>`，
       成功路径记 `Images=len(images), OK=true, ErrorKind=""`。
3. **照抄** brief §五·5.5 的 `internal/gateway/usage_test.go` 全文（**逐字一致**）。
4. **跑完九条变异自证**（§四），再跑验收（§五），再提交（§八）。

### 端到端链路（brief §四）在实现里的落点

| 环节 | 实现位置 | 记不记 |
|---|---|---|
| ① 鉴权 401 | `handleImages` 开头的 `s.authenticator.Authenticate` 分支 | **不记**（没生图） |
| ② `ctx := r.Context()`（鉴权之后捕获） | `server.go` 已有（P4-5 的 T45.32 钉住） | — |
| ③ 白名单 403 | `s.whitelist.Allowed` 分支 | **不记** |
| ④ 解析请求体 400 | `ParseImageRequest` 分支 | **不记** |
| ⑤ 限流 429 | `s.limiter.Allow` 分支 | **不记** |
| ⑥ `generateAll(ctx, req)` | `images.go`（未改） | — |
| ⑦ 写响应 | `writeError(...)` / `writeJSON(...)` | — |
| ⑧ **记用量（一次请求一行）** | `s.recordUsage(...)`（成功/失败各一处） | **记** |

- 主体：`TokenFromContext(ctx)` 有令牌 ⇒ `tok.ID`；没有 ⇒ `usage.SubjectPrefixIP + defaultRateLimitKey(r)`
  （**复用限流/白名单的同一套地址解析**，L15）。
- 消耗额：**按张数**（`n=3` 三个子请求全成功 ⇒ `Images=3`，请求数仍是 1 行，L2/L19）。
- 落库：`context.WithoutCancel(ctx)`（L9）；落库失败**只记日志**，日志里**不回显原始错误**
  （只记 `%T` 与主体，L8）。
- 查询：`SummaryBySecret` ⇒ `token.HashSecret(secret)` ⇒ `token.Store.GetByHash`（**不判吊销**）
  ⇒ `tok.ID` ⇒ `usage.Store.Summary`（L11/L12）。

## 四、变异自证（brief §六 · P46-M8~M16）

**做法**：把工作副本**复制到仓库外**（`C:\Users\admin\AppData\Local\Temp\p46mut\work`）⇒ 逐条改坏 ⇒
跑 `go test ./internal/gateway/ -count=1` ⇒ 打印「锚点命中数 / 红在哪个用例 / 有无编译失败 / 有无 panic」
⇒ **还原副本**（md5 比对）⇒ 再跑一遍必须全绿。
⚠️ **全程没碰工作区**，**没用 `git checkout --`**；副本与脚本**已删除**。

**基线（未变异）**：`go test ./internal/gateway/ -count=1` ⇒ `rc = 0`，失败用例 `[]`；
基线 md5：`usage.go = ac814c93a5d8aa66ed23d9060af75733`、`server.go = 8d85151924795da79fbece0079ae1114`。

| 编号 | 改坏了什么 | 锚点命中数 | `go test` rc | 红在哪个用例 | 编译失败 | panic | 还原 md5 一致 | 还原后 rc |
|---|---|---|---|---|---|---|---|---|
| **P46-M8** | `usage.go`：`return tok.ID` ⇒ `return usage.SubjectPrefixIP + tok.ID` | **1** | **1** | `TestUsageSubjectIsTokenID`（= **T46.10**，表里指定的那条） | 无 | 无 | **是** | 0 |
| **P46-M9** | `usage.go`：`return usage.SubjectPrefixIP + defaultRateLimitKey(r)` ⇒ `return ""` | **1** | **1** | `TestUsageSubjectFallsBackToClientIP`（= **T46.11**） | 无 | 无 | **是** | 0 |
| **P46-M10** | `usage.go`：`s.logf("落用量失败: …")` ⇒ `_ = err` | **1** | **1** | `TestUsageFailureDoesNotBreakResponse`（= **T46.15**） | 无 | 无 | **是** | 0 |
| **P46-M11** | `server.go`：`writeJSON(...)` 与 `s.recordUsage(ctx, r, len(images), true, "")` **两整行互换**（注释留在中间） | **1 + 1**（两个锚点各 1） | **1** | `TestUsageRecordedAfterResponseWritten`（= **T46.16**） | 无 | 无 | **是** | 0 |
| **P46-M12** | `server.go`：`writeRateLimited(w, retryAfter)`（**三个 tab**）之后插入 `s.recordUsage(ctx, r, 0, false, kindRateLimited)` | **1** | **1** | `TestUsageIgnoresRejectedRequests` + 其子用例 `TestUsageIgnoresRejectedRequests/429`（= **T46.14**） | 无 | 无 | **是** | 0 |
| **P46-M13** | `usage.go`：`Record(context.WithoutCancel(ctx), e)` ⇒ `Record(ctx, e)` | **1** | **1** | `TestUsageRecordedEvenWhenClientDisconnects`（= **T46.17**） | 无 | 无 | **是** | 0 |
| **P46-M14** | `server.go`：`s.recordUsage(ctx, r, 0, false, ge.kind)` ⇒ `…, 0, true, ge.kind` | **1** | **1** | `TestUsageRecordsFailure`（= **T46.13**） | 无 | 无 | **是** | 0 |
| **P46-M15** | `server.go`：**删掉** `s.recordUsage(ctx, r, 0, false, ge.kind)` 那一行 | **1** | **1** | `TestUsageRecordsFailure`（= **T46.13**） | 无 | 无 | **是** | 0 |
| **P46-M16** | `usage.go`：`q.tokens.GetByHash(ctx, token.HashSecret(secret))` ⇒ `q.tokens.GetByHash(ctx, secret)` | **1** | **1** | `TestUsageQuerierResolvesSecret`（= **T46.18**，表里指定的那条）**且** `TestUsageQuerierFindsRevokedToken`（= T46.19） | 无 | 无 | **是** | 0 |

**九条全部满足硬约束**：锚点命中数 = 1（多锚点的 M11 是 1+1）· `rc != 0` · **无编译失败** ·
**无 panic** · **红在表里指定的那条用例上** · 还原后 md5 与基线**逐字一致**且测试全绿。

### 两处需要说明的细节（不是偏差，是事实描述）

1. **P46-M16 额外让 T46.19 也红了**。
   「忘了哈希」意味着**所有按明文 apikey 查的路径都查不到令牌** ⇒ T46.18（正向）与
   T46.19（吊销后仍可查）**必然一起红**。表里指定的 **T46.18 在红点集合里**，
   所以这条变异**成立**（不是「红在别的用例上」那种需要改写的情况）。
   T46.19 一并红反而说明它测的是**同一条**「先哈希再解析」的语义。
2. **P46-M12 的红点集合是两个名字**：`TestUsageIgnoresRejectedRequests`（父）与
   `TestUsageIgnoresRejectedRequests/429`（子）—— **同一条用例 T46.14**，不是两条用例。

### ⚠️ 关于 brief §六·6.2b 的三条「已改写」的变异

本次**直接采用改写后的形式**（§六·6.1 表里的锚点已是改写后的版本）：

- M8 用 `usage.SubjectPrefixIP + tok.ID`（`tok` 仍被使用 ⇒ 不产生「declared and not used」编译失败）；
- M16 用 `q.tokens.GetByHash(ctx, secret)`（`tok` 仍被使用 ⇒ 不产生编译失败）；
- M12 的锚点用**三个 tab** 的 `writeRateLimited(w, retryAfter)`（命中数 = 1）。

## 五、验收（真实输出）

⚠️ **跑测试前已剥掉 `OPENAI_*` 环境变量**（`env -u OPENAI_API_KEY -u OPENAI_TOKEN -u OPENAI_ACCESS_TOKEN
-u OPENAI_SECRET_KEY -u OPENAI_BASE_URL -u OPENAI_ORGANIZATION -u OPENAI_ORG_ID -u OPENAI_ORG_PROJECT`）。
（另注：本轮 shell 里**本来就没有** `OPENAI_*` 变量，`env | grep '^OPENAI_'` 输出为空。）

### `go build ./... && go vet ./... && go test ./... -count=1`

```
BUILD OK
VET OK
ok  	gptrgtry/cmd/regtest	0.690s
ok  	gptrgtry/internal/auth	0.428s
ok  	gptrgtry/internal/browserfp	0.715s
ok  	gptrgtry/internal/fingerprint	0.733s
ok  	gptrgtry/internal/gateway	0.445s
ok  	gptrgtry/internal/httpclient	0.955s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.639s
ok  	gptrgtry/internal/mailbox	2.093s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.702s
ok  	gptrgtry/internal/pool	5.076s
ok  	gptrgtry/internal/pool/authrefresh	0.350s
ok  	gptrgtry/internal/pool/errmap	0.803s
ok  	gptrgtry/internal/pool/imgquota	0.348s
ok  	gptrgtry/internal/pool/sqlite	2.973s
ok  	gptrgtry/internal/prooftoken	0.957s
ok  	gptrgtry/internal/proxy	0.266s
ok  	gptrgtry/internal/register	0.391s
ok  	gptrgtry/internal/sentinel	0.407s
ok  	gptrgtry/internal/so	0.630s
ok  	gptrgtry/internal/token	1.198s
ok  	gptrgtry/internal/totp	0.562s
ok  	gptrgtry/internal/turnstile	0.816s
ok  	gptrgtry/internal/usage	1.195s
ok  	gptrgtry/internal/util	0.715s
```

### `go test ./internal/gateway/... -count=1`

```
ok  	gptrgtry/internal/gateway	0.434s
```

### 新用例逐条（`-run 'TestUsage' -v`）

```
=== RUN   TestUsageSubjectIsTokenID
--- PASS: TestUsageSubjectIsTokenID (0.00s)
=== RUN   TestUsageSubjectFallsBackToClientIP
--- PASS: TestUsageSubjectFallsBackToClientIP (0.00s)
=== RUN   TestUsageCountsImagesNotRequests
--- PASS: TestUsageCountsImagesNotRequests (0.00s)
=== RUN   TestUsageRecordsFailure
--- PASS: TestUsageRecordsFailure (0.00s)
=== RUN   TestUsageIgnoresRejectedRequests
=== RUN   TestUsageIgnoresRejectedRequests/401
=== RUN   TestUsageIgnoresRejectedRequests/400
=== RUN   TestUsageIgnoresRejectedRequests/429
--- PASS: TestUsageIgnoresRejectedRequests (0.00s)
    --- PASS: TestUsageIgnoresRejectedRequests/401 (0.00s)
    --- PASS: TestUsageIgnoresRejectedRequests/400 (0.00s)
    --- PASS: TestUsageIgnoresRejectedRequests/429 (0.00s)
=== RUN   TestUsageFailureDoesNotBreakResponse
--- PASS: TestUsageFailureDoesNotBreakResponse (0.00s)
=== RUN   TestUsageRecordedAfterResponseWritten
--- PASS: TestUsageRecordedAfterResponseWritten (0.00s)
=== RUN   TestUsageRecordedEvenWhenClientDisconnects
--- PASS: TestUsageRecordedEvenWhenClientDisconnects (0.00s)
=== RUN   TestUsageQuerierResolvesSecret
--- PASS: TestUsageQuerierResolvesSecret (0.00s)
=== RUN   TestUsageQuerierFindsRevokedToken
--- PASS: TestUsageQuerierFindsRevokedToken (0.00s)
=== RUN   TestUsageQuerierRejectsUnknownSecret
--- PASS: TestUsageQuerierRejectsUnknownSecret (0.00s)
=== RUN   TestUsageOptional
--- PASS: TestUsageOptional (0.00s)
PASS
ok  	gptrgtry/internal/gateway	0.211s
```

### 格式检查（**以索引版为准**，`core.autocrlf=true`）

```
$ git show :internal/gateway/usage.go      | gofmt -d     # 输出为空
$ git show :internal/gateway/usage_test.go | gofmt -d     # 输出为空
$ git show :internal/gateway/server.go     | gofmt -d     # 输出为空
```

（未对全仓库跑 `gofmt -w`；工作区这三个文件是 LF，与仓库其余文件一致。）

### 边界自查

- **凭据**：新增代码/测试里**没有**真实邮箱、密码、token、TOTP 密钥、代理口令；
  测试一律用占位值（`错的令牌`、`没有这个密钥`、`203.0.113.7` 等）。
- **错误文本不回显凭据**：`recordUsage` 的日志只记 `主体=%s 类型=%T`（**不回显原始错误**）；
  `SummaryBySecret` 的错误沿用 `token.ErrNotFound`（无凭据）。
- **测试全部离线**：只用 `httptest` 假件，**没有任何测试访问真实域名**。
- **不实现手机短信验证码**（本 Task 未涉及）。
- **注释与文档用中文**，标识符用英文；注释说「为什么」。

## 六、与 brief 的偏差

**实现层面：零偏差。** `usage.go` 与 `usage_test.go` 是 brief §三·3.5 与 §五·5.5 的**逐字照抄**，
`server.go` 只改了 §三·3.6 的四处。

**执行层面的两点说明**（都不是方案偏差）：

1. **P46-M16 的红点集合比表里多一条**（T46.19 一并红）—— 原因见 §四，属客观事实，
   指定的 T46.18 在红点集合内。
2. **P46-M11 的锚点是「两行」**（`writeJSON` 与 `recordUsage`），
   所以它的锚点命中数记作 **1 + 1**（两行各 1），而不是单数 1 —— 变异方式就是互换这两行。

## 七、顾虑（交给协调方 / 下游）

1. **记账覆盖的是「进了生图」的那一段**，不是「所有进网关的请求」：
   401 / 403 / 400 / 429 **一行都不记**（L10）⇒ 用量里的 `Requests` **不是网关收到的请求总数**。
   运维看这张表时要记得这个口径（否则会以为「没记录 = 没请求」）。
2. **`ErrorKind` 目前用的是 P4-1 的对外类别**（`upstream_error` / `no_account_available` /
   `internal_error`）⇒ **P4-7 定稿对外错误码时必须与本卡对齐**（别各定一套）。
3. **失败请求在上游「已经烧掉」的额度不在本卡口径内**（本卡记 0 张）⇒ 那是**账号级**额度，
   由 `internal/pool/imgquota` 的额度探针负责（brief 里的 **M507**）。
4. **`ip:` 主体只是字符串**，`ip:` 前缀是与令牌 id 区分的**唯一标记**
   ⇒ 下游（P4-8 / P5-2）**不许**把 `ip:` 主体当令牌 id 用。
5. **P4-8 接线时不要自己拼 SQL、不要把 secret 当查询键** ⇒ 用
   `gateway.UsageQuerier.SummaryBySecret(ctx, secret)`。
6. **不要整体打印 `usage.Event` / `token.Token`**（`%+v` 会带出 `SecretHash`）。
7. **P5-1 换共享存储时**：网关侧只认 `usage.Store` 契约 ⇒ 换实现**不用重写网关**；
   但 `internal/usage` 的 SQLite 实现是单机版（一个 `usage.db`），多节点各建各的 ⇒ 必须换掉它。
8. **`internal/usage` 的 `Store.Summary` 在没有记录时返回零值摘要、不报错**（L20）⇒
   「还没用过」与「用量为 0」在查询侧是同一个答案，下游若要区分需另设接口。

## 八、提交

```bash
git add -- internal/gateway/usage.go internal/gateway/usage_test.go internal/gateway/server.go
git commit -m "feat(gateway): 生图用量埋点 + 按 apikey 查用量 …" -- internal/gateway/usage.go internal/gateway/usage_test.go internal/gateway/server.go
```

- 代码 commit：**`b3eb8a2`**（3 files changed, 511 insertions(+), 1 deletion(-)）
- 本报告单独提交一次（显式 pathspec：`git add -- docs/orchestration/reports/P4-6-task2-report.md`）。
- **未用 `git add -A` / `git add .`**；**未改卡片状态**（由协调方统一改写）。
