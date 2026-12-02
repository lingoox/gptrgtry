# P4-2 Task 1 实施报告 —— 多图拆分(n 次单请求)+ 内部重试

- **卡片**：`docs/orchestration/tasks/P4-2.md`（状态字段未动，由协调方统一改写）
- **需求书**：`.superpowers/sdd/2026-12-03-p4-2-multi-image-split/task-1-brief.md`
- **工作目录**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **分支**：`worktree-feature+p2-imgapi-fingerprint-templates`
- **状态**：**DONE**

---

## 一、改了什么

### 1.1 交付物（6 个文件，与执行契约第 2 条一致）

| 文件 | 动作 | 说明 |
|---|---|---|
| `internal/gateway/images.go` | **新建** | 216 行，**逐字照抄** brief §三·3.2 的参考实现（拆分 / 重试 / 聚合 + `*gatewayError`） |
| `internal/gateway/images_test.go` | **新建** | 625 行，T42.3~T42.17（15 条）+ §5.4 的三个假件 |
| `internal/gateway/openai.go` | 改 | brief §三·3.1 的三处：加 `MaxImages`、改 `N` 的字段注释、改 `Validate()` 的 n 校验 |
| `internal/gateway/openai_test.go` | 改 | T1.5 改名 + 断言改造（T42.1）、新增 T42.2 |
| `internal/gateway/server.go` | 改 | brief §三·3.3 的五处：`Server.maxAttempts`、`ServerOptions.MaxAttempts`、`NewServer` 接线、`handleImages` 后半段换成 `generateAll`、删掉 `errmap` 导入 |
| `internal/gateway/server_test.go` | 改 | **只动了 §5.2 表里的那 5 处**（T2.5 / T2.7 / T2.13 / T2.18 + T1.5 在 `openai_test.go`） |

`git diff --cached --stat`：

```
 internal/gateway/images.go      | 216 ++++++++++++++
 internal/gateway/images_test.go | 625 ++++++++++++++++++++++++++++++++++++++++
 internal/gateway/openai.go      |  17 +-
 internal/gateway/openai_test.go |  52 +++-
 internal/gateway/server.go      |  79 ++---
 internal/gateway/server_test.go |  39 ++-
 6 files changed, 949 insertions(+), 79 deletions(-)
```

### 1.2 协议层（`openai.go`）

```go
// MaxImages 是一次请求最多要几张图。
//
// ⚠️ 10 与 OpenAI 的接口约定一致;上限存在的实质理由是**账号额度** ——
// 每张图都要烧一个号的额度,n 越大越快把池子打空。
const MaxImages = 10
```

- `ImageRequest.N` 的注释换成「`<= 0 ⇒ 1;> MaxImages ⇒ 400`」+「上游没有 n 这个旋钮 ⇒ 由网关拆成 n 个单图子请求」。
- `Validate()` 里 `if r.N > 1 {…}` 整块换成 `if r.N > MaxImages {…}`，`Code` **仍叫 `unsupported_n`**（调用方的旧判据继续有效）。
- ⚠️ `ParseImageRequest` 的缺省落定（`if req.N <= 0 { req.N = 1 }`）**一个字都没改**。

### 1.3 编排层（`images.go`，新建）

- `const DefaultMaxAttempts = 3`（1 次首发 + 2 次重试）。
- `type gatewayError struct { status int; kind string; message string; retryable bool; cause error }` —— `cause` **只进日志，绝不进错误文本**。
- `(s *Server) generateAll(ctx, req) ([]imgapi.Image, error)` —— **串行**拆成 n 个子请求，任一失败 ⇒ 整请求失败（**不返回部分成功**）。
- `(s *Server) generateWithRetry(ctx, opts) (imgapi.Image, error)` —— 首发 + 最多 `MaxAttempts-1` 次重试；**每次重试都重新取号**；**ctx 只在重试前检查**；**重试期间池空 ⇒ 保留上一次的上游失败（502）而不是 503**。
- `(s *Server) generateOnce(ctx, opts) (imgapi.Image, error)` —— 与 P4-1 的单图路径**逐字同构**（「取号 → 建客户端 → 生图 → 归还」），差别只有一处：失败时**不写响应**，而是包成 `*gatewayError` 交回上层。
- ⚠️ **四条日志措辞一字未改**：`取号失败: 类型=%T` / `归还账号失败: id=%d 类型=%T` / `生图客户端构造失败: id=%d 类型=%T` / `生图失败: id=%d %s`。
- ⚠️ **策略拒绝不重试**（`retryable: trigger != pool.TriggerContentPolicy`）—— 账号无罪，换号也没用。
- ⚠️ **一个子请求只贡献一张图**（`res.Images[0]`）⇒ `len(data) == n` 是硬保证；上游真给多张时丢掉多余的并记一行只含张数的日志。

### 1.4 `server.go`（五处）

1. `Server` 加 `maxAttempts int` 字段。
2. `ServerOptions` 加 `MaxAttempts int`。
3. `NewServer` 把 `opts.MaxAttempts` 接进 `Server`。
4. `handleImages` 的后半段（`// 取号。` 起）整段换成 `s.generateAll(ctx, req)` + 按 `*gatewayError` 写响应；**前半段（读体 → `ParseImageRequest` → 400 分支）一个字未改**。
5. `import` 里删掉 `"gptrgtry/internal/pool/errmap"`（移到 `images.go`）；`context` / `errors` / `fmt` / `io` / `log` / `net/http` / `time` / `imgapi` / `pool` / `imgquota` 全部保留（`AccountPool` / `ImageClient` 接口签名里还在用 `context` 与 `pool`）。

---

## 二、T42.1~T42.17 逐条测试清单

| 编号 | 用例名 | 文件 | 断言（与 brief §5.1 一致） | 结果 |
|---|---|---|---|---|
| **T42.1** | `TestParseImageRequestAcceptsNUpToMax` | `openai_test.go` | `n=2` ⇒ 解析成功且 `req.N == 2`；`n=10` ⇒ 成功且 `req.N == 10`；`n=11` ⇒ `*BadRequest` 且 `Code == "unsupported_n"` | ✅ PASS |
| **T42.2** | `TestParseImageRequestDefaultsNToOne` | `openai_test.go` | 缺省 / `n=0` / `n=-3` ⇒ `req.N == 1` | ✅ PASS |
| **T42.3** | `TestServerSplitsRequestIntoNSingleCalls` | `images_test.go` | `n=3` ⇒ 生图 3 次、Acquire 3 次、Release 3 次；200；`data` 3 条，每条 b64 解回来等于对应子请求的字节 | ✅ PASS |
| **T42.4** | `TestServerAggregatesImagesInSubRequestOrder` | `images_test.go` | 3 个子请求各给不同字节 ⇒ `data[i]` 逐个对应第 i 个子请求（顺序不许乱） | ✅ PASS |
| **T42.5** | `TestServerTakesOnlyFirstImagePerSubRequest` | `images_test.go` | 上游一次给 2 张（字节不同）、`n=1` ⇒ `data` 只有 1 条，且等于**第一张** | ✅ PASS |
| **T42.6** | `TestServerSingleImageRequestStillUsesOneAccount` | `images_test.go` | `n=1` ⇒ Acquire 1、Release 1、trigger 是 `TriggerSuccess`、200、`data` 1 条、`created == fixedNow.Unix()` | ✅ PASS |
| **T42.7** | `TestServerRetriesFailedSubRequestWithAnotherAccount` | `images_test.go` | 首次 401、次次成功 ⇒ 200、`data` 1 条；生图 2 次、Acquire 2、Release 2；两次账号 id 不同；trigger 依次 `[TriggerUnauthorized, TriggerSuccess]` | ✅ PASS |
| **T42.8** | `TestServerDoesNotRetryContentPolicyRejection` | `images_test.go` | 策略拒绝 ⇒ 502；生图 1 次、Acquire 1、Release 1；trigger 是 `TriggerContentPolicy` | ✅ PASS |
| **T42.9** | `TestServerStopsAfterMaxAttempts` | `images_test.go` | 一直 401 ⇒ 502；生图恰好 `DefaultMaxAttempts` 次、Acquire 同样多次、Release 次数 == 尝试次数 | ✅ PASS |
| **T42.10** | `TestServerReturns503WhenPoolIsEmptyAndDoesNotRetry` | `images_test.go` | 首发就 `ErrNoAvailableAccount` ⇒ 503；Acquire 1、Release 0、生图 0 | ✅ PASS |
| **T42.11** | `TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry` | `images_test.go` | 首次 401、次次取号 `ErrNoAvailableAccount` ⇒ **502（不是 503）**；Acquire 2、生图 1 | ✅ PASS |
| **T42.12** | `TestServerWholeRequestFailsWhenOneSubRequestFails` | `images_test.go` | `n=3`、第 2 个子请求失败（重试也失败）⇒ 整请求 502、响应体是错误体（`data` 不存在）、第 1 张已生成的图被丢弃、所有领过的号都被归还 | ✅ PASS |
| **T42.13** | `TestServerMaxAttemptsIsConfigurable` | `images_test.go` | `MaxAttempts = 2` ⇒ 一直失败时生图恰好 2 次 | ✅ PASS |
| **T42.14** | `TestServerStopsRetryingAfterContextCancel` | `images_test.go` | 假客户端第一次调用后取消 ctx 并返回 401 ⇒ 502；Acquire 1、生图 1（不再重试） | ✅ PASS |
| **T42.15** | `TestServerNeverEchoesCredentialsWhileRetrying` | `images_test.go` | 可重试的上游错误文本里带占位秘密 ⇒ 响应体与日志都不含该秘密（状态码 502） | ✅ PASS |
| **T42.16** | `TestServerReturnsSingleCreatedForAllImages` | `images_test.go` | `n=3` ⇒ 响应里只有一个 `created`，值 == `fixedNow.Unix()`，三张图共用它 | ✅ PASS |
| **T42.17** | `TestServerRejectsNGreaterThanMaxWithoutAcquiring` | `images_test.go` | `n=11` ⇒ 400；Acquire 0、生图 0 | ✅ PASS |

**一条都不少**（执行契约第 10 条）：17 条函数名与 brief §5.1 的表**逐字一致**。

### 2.1 P4-1「不许改」的用例 —— 逐条确认原样绿

`go test ./internal/gateway/ -count=1 -v` 的全部 51 条用例 **PASS**（0 FAIL）。其中 brief §5.3 点名的：

- `TestServerEndToEndWithRealPool`（T2.15）✅ —— 真 sqlite 库里只有 1 个账号；上游 401 时第 1 次尝试把号领走并归还成 `need_refresh`，第 2 次尝试取不到号 ⇒ **保留上一次的上游失败 ⇒ 仍是 502**，账号仍是 `need_refresh`。**这条用例一个字未改**。
- `TestServerReleasesWithUncancelledContext` ✅ —— ctx 取消后仍 200 + 归还 1 次 ⇒ 正是「ctx 只在**重试前**检查、首发照打」的由来。
- `TestServerLogsEveryFailurePathWithoutSecrets`（T2.20）✅ —— 四条日志的措辞未变。
- 其余 T2.1~T2.4 / T2.6 / T2.8~T2.12 / T2.14~T2.17 / T2.19 / T2.20 与表外的 `TestNewImgapiClientReusesPoolMapping` / `TestNewImgapiClientCarriesAccountProxy` 全部原样绿。

---

## 三、P4-1 那 5 处改动（逐条说明）

| P4-1 用例 | 改了什么 | 为什么必须改 | 状态 |
|---|---|---|---|
| **T1.5** `TestParseImageRequestRejectsNGreaterThanOne` → **改名** `TestParseImageRequestRejectsNGreaterThanMax`（`openai_test.go`） | 断言改成：`n=2` **被接受**（`req.N == 2`）、`n=11` 被拒且 `Code == "unsupported_n"`；「缺省/0/负数 ⇒ 1」那段**搬进 T42.2** | `n>1 ⇒ 400` 是 P4-1 的语义，本卡把它废掉了 | ✅ |
| **T2.5** `TestServerBadRequestReturns400WithoutAcquiring`（`server_test.go`） | 子用例「n 大于 1」（body `{"prompt":"x","n":2}`）改成「n 大于 10」（body `{"prompt":"x","n":11}`） | `n=2` 现在合法，不能再当 400 的样本 | ✅ |
| **T2.7** `TestServerMapsUpstreamUnauthorized` | `client.calls != 1` ⇒ `client.calls != DefaultMaxAttempts`；**并加**一条 `p.acquireCalls != DefaultMaxAttempts` | 上游失败现在会重试（L5）⇒ 失败次数不再是 1 | ✅ |
| **T2.13** `TestServerReleasesAccountOnEveryPath` | 表里加一列 `wantReleases`：成功 1 / 上游失败 `DefaultMaxAttempts` / 客户端构造失败 1 / 上游没给图 `DefaultMaxAttempts`；断言改成 `p.releaseCalls != c.wantReleases` | 可重试的失败路径会重试 ⇒ 归还次数不再是 1 | ✅ |
| **T2.18** `TestServerHandlesNilResultWithoutPanic` | `p.releaseCalls != 1` ⇒ `p.releaseCalls != DefaultMaxAttempts` | 同上（`res == nil` 归类为可重试的瞬时失败） | ✅ |

⚠️ `server_test.go` 的 `git diff` **只有这 5 处**（外加它们必然带的字段声明与注释），其余一条都没动（已用 `git diff --cached -- internal/gateway/server_test.go` 逐行核对）。

---

## 四、红 → 绿的真实输出

### 4.1 Step 0 基线（改代码之前）

```
$ go build ./...          # exit 0
$ go vet ./...            # exit 0
$ go test ./... -count=1
ok  	gptrgtry/internal/gateway	0.397s
（其余 21 个包全 ok）
```

### 4.2 Step 2 —— 协议层用例红（**断言失败**，不是编译失败）

```
$ go test ./internal/gateway/ -run 'TestParseImageRequest' -count=1
--- FAIL: TestParseImageRequestRejectsNGreaterThanMax (0.00s)
    openai_test.go:169: n=2 应当被接受,实际 n=2 暂不支持(只支持 n=1)
--- FAIL: TestParseImageRequestAcceptsNUpToMax (0.00s)
    openai_test.go:193: n=2 应当被接受,实际 n=2 暂不支持(只支持 n=1)
FAIL
```

（T42.2 当时即绿 —— 缺省行为没变。）

### 4.3 Step 4 —— 协议层绿

```
$ go test ./internal/gateway/ -run 'TestParseImageRequest' -count=1
ok  	gptrgtry/internal/gateway	0.200s
```

### 4.4 Step 6 —— 拆分/聚合用例红

```
$ go test ./internal/gateway/ -run 'TestServer' -count=1
--- FAIL: TestServerSplitsRequestIntoNSingleCalls (0.00s)
    images_test.go:166: 生图被调 1 次,想要 3 次(一个子请求一次)
--- FAIL: TestServerAggregatesImagesInSubRequestOrder (0.00s)
    images_test.go:210: data 条数 = 1,想要 3
--- FAIL: TestServerTakesOnlyFirstImagePerSubRequest (0.00s)
    images_test.go:239: data 条数 = 2,想要 1(上游给了 2 张,只取第一张)
--- FAIL: TestServerWholeRequestFailsWhenOneSubRequestFails (0.00s)
    images_test.go:295: 状态码 = 200,想要 502;正文: {"created":1796292000,"data":[{"b64_json":"AQ=="}]}
--- FAIL: TestServerReturnsSingleCreatedForAllImages (0.00s)
    images_test.go:350: data 条数 = 1,想要 3
--- FAIL: TestServerBadRequestReturns400WithoutAcquiring (0.00s)
    --- FAIL: TestServerBadRequestReturns400WithoutAcquiring/n_大于_1 (0.00s)
        server_test.go:248: 状态码 = 502,想要 400;正文: {...}
FAIL
```

### 4.5 Step 8 —— 拆分绿，但 P4-1 的 4 条断言红（**预期**，Step 11 才改）

```
$ go test ./internal/gateway/ -count=1
--- FAIL: TestServerBadRequestReturns400WithoutAcquiring (0.00s)
    --- FAIL: .../n_大于_1
--- FAIL: TestServerMapsUpstreamUnauthorized (0.00s)
    server_test.go:296: 生图被调 3 次,想要 1 次
--- FAIL: TestServerReleasesAccountOnEveryPath (0.00s)
    --- FAIL: .../上游失败   server_test.go:429: Release 被调 3 次,想要 1 次(...)
    --- FAIL: .../上游没给图 server_test.go:429: Release 被调 3 次,想要 1 次(...)
--- FAIL: TestServerHandlesNilResultWithoutPanic (0.00s)
    server_test.go:858: Release 被调 3 次,想要 1 次
FAIL
```

⇒ **没有为了让它们绿去改实现**，按 Step 11 改断言。

### 4.6 Step 10 —— 重试用例（实现一次写完 ⇒ 应当已经绿）

```
$ go test ./internal/gateway/ -run 'TestServer(Retries|DoesNotRetry|Stops|Returns503|KeepsUpstream|MaxAttempts|NeverEchoes)' -count=1 -v
--- PASS: TestServerRetriesFailedSubRequestWithAnotherAccount (0.00s)
--- PASS: TestServerDoesNotRetryContentPolicyRejection (0.00s)
--- PASS: TestServerStopsAfterMaxAttempts (0.00s)
--- PASS: TestServerReturns503WhenPoolIsEmptyAndDoesNotRetry (0.00s)
--- PASS: TestServerKeepsUpstreamFailureWhenPoolRunsDryDuringRetry (0.00s)
--- PASS: TestServerMaxAttemptsIsConfigurable (0.00s)
--- PASS: TestServerStopsRetryingAfterContextCancel (0.00s)
--- PASS: TestServerNeverEchoesCredentialsWhileRetrying (0.00s)
--- PASS: TestServerNeverEchoesCredentials (0.00s)
ok  	gptrgtry/internal/gateway	0.232s
```

### 4.7 Step 12 —— 全量绿

```
$ go build ./...          # exit 0
$ go vet ./...            # exit 0
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.448s
ok  	gptrgtry/internal/auth	0.300s
ok  	gptrgtry/internal/browserfp	0.611s
ok  	gptrgtry/internal/fingerprint	0.591s
ok  	gptrgtry/internal/gateway	0.368s
ok  	gptrgtry/internal/httpclient	0.813s
ok  	gptrgtry/internal/imgapi	0.390s
ok  	gptrgtry/internal/mailbox	1.420s
ok  	gptrgtry/internal/pkce	0.611s
ok  	gptrgtry/internal/pool	4.445s
ok  	gptrgtry/internal/pool/authrefresh	0.202s
ok  	gptrgtry/internal/pool/errmap	0.667s
ok  	gptrgtry/internal/pool/imgquota	0.286s
ok  	gptrgtry/internal/pool/sqlite	2.888s
ok  	gptrgtry/internal/prooftoken	0.906s
ok  	gptrgtry/internal/proxy	0.316s
ok  	gptrgtry/internal/register	0.375s
ok  	gptrgtry/internal/sentinel	0.415s
ok  	gptrgtry/internal/so	0.569s
ok  	gptrgtry/internal/totp	0.585s
ok  	gptrgtry/internal/turnstile	0.974s
ok  	gptrgtry/internal/util	0.724s
```

⚠️ 测试前**剥掉了 `OPENAI_*` 环境变量**（`OPENAI_API_KEY` / `OPENAI_ACCESS_TOKEN` / `OPENAI_REFRESH_TOKEN` / `OPENAI_BASE_URL` / `OPENAI_ORG_ID` / `OPENAI_API_BASE`）⇒ `go test` 不会真的去 `auth.openai.com` 换 token、不会把运营的号轮换掉。

### 4.8 Step 13 —— 索引版 gofmt（**零输出**）

```
$ git add internal/gateway/images.go internal/gateway/images_test.go \
          internal/gateway/openai.go internal/gateway/openai_test.go \
          internal/gateway/server.go internal/gateway/server_test.go
$ for f in internal/gateway/images.go internal/gateway/images_test.go internal/gateway/openai.go internal/gateway/openai_test.go internal/gateway/server.go internal/gateway/server_test.go; do git show :$f | gofmt -d; done
--- internal/gateway/images.go
--- internal/gateway/images_test.go
--- internal/gateway/openai.go
--- internal/gateway/openai_test.go
--- internal/gateway/server.go
--- internal/gateway/server_test.go
GOFMT_DONE
```

⇒ **六个文件全部零输出**。（第一轮曾有 2 处对齐差异 —— `seqPool` 结构体字面量里 `accounts:` / `acquireErrs:` 两行 —— 已手工改齐后重跑，仍零输出。⚠️ 只看索引，没对全仓库跑 `gofmt -w`。）

---

## 五、变异自证（P42-M1 ~ P42-M8）

### 5.1 方法

- 变异在**仓库外的一份副本**上做：`D:/lingoox_workspace/_scratch_p42task1`（模块副本）+ `D:/lingoox_workspace/_scratch_p42pristine`（6 个文件的 pristine 副本）。
- 副本的基线：`go build` ✅ / `go vet` ✅ / `go test ./... -count=1` **全绿**（22 个包全 ok）。
- 每条变异：**先打印锚点命中数**（≠ 1 立即中止）⇒ 打上变异 ⇒ 跑 `go test ./internal/gateway/ -count=1` ⇒ 记录红因 ⇒ **用 pristine 副本 `cp` 回去 + md5 比对** ⇒ 确认还原后仍全绿。
- ⚠️ **全程没用 `git checkout --`**；临时脚本与副本在**仓库外**，用完即删、不提交。
- ⚠️ 红必须是**断言失败**（`--- FAIL:`），**不是编译失败、不是 panic** —— 脚本对每次输出都检查了 `[build failed]` 与 `panic:` 两个标记。

### 5.2 逐条结果

| 编号 | 变异 | 锚点命中数 | 红在哪些用例 | 红因（真实输出摘录） | 编译失败 | panic | 还原后 md5 | 还原后全绿 |
|---|---|---|---|---|---|---|---|---|
| **P42-M1** | 删掉 `Validate()` 里整块 `if r.N > MaxImages {…}` | **1** | `TestParseImageRequestAcceptsNUpToMax`(T42.1)、`TestParseImageRequestRejectsNGreaterThanMax`(T1.5')、`TestServerRejectsNGreaterThanMaxWithoutAcquiring`(T42.17)、`TestServerBadRequestReturns400WithoutAcquiring/n_大于_10`(T2.5) | `openai_test.go:202: n=11 不该被接受` / `images_test.go:617: 状态码 = 502,想要 400` | 否 | 否 | `bc52d8c31e458c8c14657a4c1c1d4ca2` = pristine ✅ | ✅ exit 0 |
| **P42-M2** | `if r.N > MaxImages` ⇒ `if r.N > 1` | **1** | T42.1、T1.5'、`TestServerSplitsRequestIntoNSingleCalls`(T42.3)、`TestServerAggregatesImagesInSubRequestOrder`(T42.4)、`TestServerWholeRequestFailsWhenOneSubRequestFails`(T42.12)、`TestServerReturnsSingleCreatedForAllImages`(T42.16) | `openai_test.go:193: n=2 应当被接受,实际 n=2 超出上限(最多 10 张)` / `images_test.go:167: 状态码 = 400,想要 200` | 否 | 否 | `bc52d8c…` ✅ | ✅ exit 0 |
| **P42-M3** | `generateAll` 的循环头 ⇒ `for i := 0; i < 1; i++` | **1** | T42.3、T42.4、T42.12、T42.16 | `images_test.go:170: 生图被调 1 次,想要 3 次(一个子请求一次)` / `images_test.go:214: data 条数 = 1,想要 3` | 否 | 否 | `c7838bdce0ef0c7ca7b73f321c1dc7f6` = pristine ✅ | ✅ exit 0 |
| **P42-M4** | 整段 `defer func(){…}()` ⇒ `defer func() { _ = trigger; _ = params }()`（**保留** `trigger`/`params` 的使用 ⇒ 不是编译失败） | **1** | T42.3、T42.9、T42.6、T42.7、T42.8、T42.12 +（连带）T2.2 / T2.7~T2.11 / T2.13 / T2.15 / T2.18 / T2.20 | `images_test.go:176: Release 被调 0 次,想要 3 次` / `images_test.go:450: Release 被调 0 次,想要 3 次(每次尝试都归还)` / `server_test.go:580: 成功后账号状态 = in_use,想要 fresh` | 否 | 否 | `c7838bdc…` ✅ | ✅ exit 0 |
| **P42-M5** | `retryable: trigger != pool.TriggerContentPolicy` ⇒ `retryable: true` | **1** | `TestServerDoesNotRetryContentPolicyRejection`(T42.8) +（连带）`TestServerEndToEndWithRealPool`(T2.15) | `images_test.go:417: 生图被调 3 次,想要 1 次(策略拒绝不该重试)` / `server_test.go:610: 策略拒绝后账号的 used_count = 3,想要 1` | 否 | 否 | `c7838bdc…` ✅ | ✅ exit 0 |
| **P42-M6** | `limit := attempts` ⇒ `limit := attempts + 1` | **1** | T42.9、T42.13、T42.12 +（连带）T2.7 / T2.13 / T2.18 | `images_test.go:444: 生图被调 4 次,想要 3 次` / `images_test.go:524: 生图被调 3 次,想要 2 次(MaxAttempts = 2)` / `server_test.go:296: 生图被调 4 次,想要 3 次(上游失败会换号重试)` | 否 | 否 | `c7838bdc…` ✅ | ✅ exit 0 |
| **P42-M7** | `generateAll` 失败时的 `return nil, err` ⇒ `return out, nil`（返回部分成功） | **1** | T42.12、T42.8、T42.9、T42.10、T42.11、T42.13、T42.14、T42.15 +（连带）一批 P4-1 用例 | `images_test.go:299: 状态码 = 200,想要 502;正文: {"created":1796292000,"data":[{"b64_json":"AQ=="}]}` / `images_test.go:470: 状态码 = 200,想要 503(不是 502);正文: {"created":1796292000,"data":[]}` | 否 | 否 | `c7838bdc…` ✅ | ✅ exit 0 |
| **P42-M8** | `return res.Images[0], nil` ⇒ `return res.Images[len(res.Images)-1], nil`（**取最后一张**） | **1** | **只** `TestServerTakesOnlyFirstImagePerSubRequest`(T42.5) | `images_test.go:246: data[0] 的字节 = [2 2],想要第一张 [1 1]` | 否 | 否 | `c7838bdc…` ✅ | ✅ exit 0 |

### 5.3 汇总（脚本最后打印的真实输出）

```
  P42-M1 锚点命中=1 真红=True 还原md5一致=True 还原后全绿=True 红在=TestServerRejectsNGreaterThanMaxWithoutAcquiring,TestParseImageRequestRejectsNGreaterThanMax,TestParseImageRequestAcceptsNUpToMax,TestServerBadRequestReturns400WithoutAcquiring,TestServerBadRequestReturns400WithoutAcquiring/n_大于_10
  P42-M2 锚点命中=1 真红=True 还原md5一致=True 还原后全绿=True 红在=TestServerSplitsRequestIntoNSingleCalls,TestServerAggregatesImagesInSubRequestOrder,TestServerWholeRequestFailsWhenOneSubRequestFails,TestServerReturnsSingleCreatedForAllImages,TestParseImageRequestRejectsNGreaterThanMax,TestParseImageRequestAcceptsNUpToMax
  P42-M3 锚点命中=1 真红=True 还原md5一致=True 还原后全绿=True 红在=TestServerSplitsRequestIntoNSingleCalls,TestServerAggregatesImagesInSubRequestOrder,TestServerWholeRequestFailsWhenOneSubRequestFails,TestServerReturnsSingleCreatedForAllImages
  P42-M4 锚点命中=1 真红=True 还原md5一致=True 还原后全绿=True 红在=...(21 个用例，见上表)
  P42-M5 锚点命中=1 真红=True 还原md5一致=True 还原后全绿=True 红在=TestServerDoesNotRetryContentPolicyRejection,TestServerEndToEndWithRealPool
  P42-M6 锚点命中=1 真红=True 还原md5一致=True 还原后全绿=True 红在=TestServerWholeRequestFailsWhenOneSubRequestFails,TestServerStopsAfterMaxAttempts,TestServerMaxAttemptsIsConfigurable,TestServerMapsUpstreamUnauthorized,TestServerReleasesAccountOnEveryPath,TestServerReleasesAccountOnEveryPath/上游失败,TestServerReleasesAccountOnEveryPath/上游没给图,TestServerHandlesNilResultWithoutPanic
  P42-M7 锚点命中=1 真红=True 还原md5一致=True 还原后全绿=True 红在=...(27 个用例，见上表)
  P42-M8 锚点命中=1 真红=True 还原md5一致=True 还原后全绿=True 红在=TestServerTakesOnlyFirstImagePerSubRequest
```

⇒ **8 条全部真红，无一条编译失败、无一条 panic、无一条假红**；锚点命中数全为 1；还原后 md5 与 pristine 逐字一致且全绿。

⚠️ **P42-M8 按 brief 用 `res.Images[len(res.Images)-1]`**（不是 `res.Images[1]`）—— 后者会在「上游只给 1 张图」的用例里越界 **panic**，把整个测试二进制带崩 ⇒ 那是**假红**。实跑证明：`len(res.Images)-1` 在 1 张图时等于 0（不越界）、2 张图时等于 1 ⇒ **只**让 T42.5 变红。

---

## 六、约束自查

| 约束 | 自查结果 |
|---|---|
| **只许动 6 个文件** | ✅ `git status --short` 只有这 6 个（+ 协调方要的报告文件，未提交）。`internal/pool/**`、`internal/imgapi/**`、`docs/**` 一律未动。 |
| **提交用显式路径，绝不 `git add -A`** | ✅ `git add <6 个显式路径>` + `git commit -F <msgfile> -- <6 个显式路径>`。 |
| **提交信息末尾带 Co-Authored-By** | ✅ 见下方 commit。 |
| **真实凭据只走 env / CLI** | ✅ 代码 / 测试 / 文档 / 提交里没有真实邮箱 / 密码 / token / 代理口令；测试一律用占位值（`test-lease-token` / `test-access-token` / `test-device-id` / `sup3rs3cret-proxy-pw` / `sk-test-token-abcdef123456` / `ops@example.invalid` / `test@example.invalid`）。 |
| **测试全部离线** | ✅ 只用 `net/http/httptest`（本地假服务器）与纯假件；不访问任何真实域名。 |
| **不实现手机短信验证码** | ✅ 未涉及。 |
| **临时辅助工具用完即删、不提交** | ✅ 变异脚本 `mutate.py` 与两份副本都在**仓库外**（`D:/lingoox_workspace/_scratch_p42task1` / `_scratch_p42pristine`），跑完已删除，未进 git。 |
| **错误信息里不回显凭据** | ✅ `cause` 只进日志；对外只有固定文案或 `imgapi.Error.Message`（已脱敏）。T42.15 专门钉住「重试路径」也不漏。 |
| **测试不许 `time.Sleep`** | ✅ 没有 `time.Sleep`；时钟全部注入（`ServerOptions.Now` ⇒ `fixedNow`）。 |
| **变异必须让「断言失败」变红** | ✅ 8/8 全部 `--- FAIL:`，无编译失败、无 panic（脚本自动检查了 `[build failed]` 与 `panic:`）。 |
| **注释中文、句号全角、逗号冒号分号括号半角** | ✅ 照抄 brief 的参考实现（原文即此风格）；新增注释同风格。 |
| **四条日志措辞一字不改** | ✅ `取号失败: 类型=%T` / `归还账号失败: id=%d 类型=%T` / `生图客户端构造失败: id=%d 类型=%T` / `生图失败: id=%d %s`；T2.20 原样绿。 |
| **P4-1 只许改那 5 处** | ✅ `server_test.go` 的 diff 已逐行核对，只有 T2.5 / T2.7 / T2.13 / T2.18 四处（第五处 T1.5 在 `openai_test.go`）。 |
| **不改卡片状态 / status.json / README.md** | ✅ 未动 `docs/orchestration/tasks/P4-2.md`、`docs/orchestration/status.json`、`docs/orchestration/README.md`。 |

---

## 七、顾虑清单

1. **T42.12 的数字与 brief 的措辞略有出入（已按「全部尝试次数」的口径实现）**
   brief 写「**3 个号都被归还**（Release 次数 == 全部尝试次数）」。但 `n=3` 且第 2 个子请求耗尽 `DefaultMaxAttempts = 3` 次重试时：
   - 生图 **4** 次（子请求 1 成功 1 次 + 子请求 2 失败 3 次）；
   - Acquire **4** 次、Release **4** 次；
   - 领到的号是 4 个（每个尝试一个不同的号）。
   ⇒ 「3 个号」与「全部尝试次数」这两个口径在 `n=3` 下不能同时成立（除非子请求 2 少试一次）。本卡**按括号里的操作口径**实现：断言 `Release 次数 == 生图尝试次数`，并**逐个断言「每个领过的号 id 都在归还列表里、顺序一一对应」** ⇒ 「所有号都归还」这条语义被**更强**地钉住了。评审若要求字面的「3 个」，把池子账号数改成 3 并调整断言即可（实现不用动）。

2. **`n` 的上限 10 与「账号额度」的实际口径**
   `MaxImages = 10` 意味着**一次请求最多烧掉 10 个号的额度**。P4-3 的限流必须按**张数**计（已写进 §七 的下游义务）。在 P4-3 落地前，`n=10` 的请求没有速率限制 —— 这是本卡范围外的既定债务，不是缺陷。

3. **同一账号可以承担多张图（L10）**
   串行 + 用完即归还 ⇒ 同一请求的多个子请求**可能**领到同一个号。池按「被用得最少」排序会把它排到后面，号级冷却负责挡住「短时间连续生图」，但**本卡不实现「一个请求内排除已用过的号」**。这是 brief L10 的明确决定，此处仅作提醒。

4. **重试会把上游失败放大到 3 次**
   每个子请求最多 3 次 ⇒ 整个请求的取号次数上限 = `n × 3`（`n=10` ⇒ 最多领 30 次号）。这与 brief L6 一致，但**额度消耗的上界比调用方以为的大** —— P4-6 记账（按张数）与 P4-3 限流（按张数 × 尝试）需要知道这件事。

5. **策略拒绝仍返回 502**
   本卡只保证「策略拒绝**不重试**」；对外错误码细分（策略拒绝 ⇒ 400、额度耗尽 ⇒ 429）是 **P4-7** 的活。**P4-7 要定稿「重试期间池空 ⇒ 保留上一次的上游失败（502）而不是 503」这条不对称口径**。

6. **`generateAll` 是 P4-6 的取数口**
   本卡按 brief 的 Produces 约定产出 `func (s *Server) generateAll(ctx context.Context, req ImageRequest) ([]imgapi.Image, error)` —— 返回值长度恒等于 `n` ⇒ P4-6 直接拿 `len(images)` 当张数即可（**不要**按 HTTP 请求数记）。

7. **变异副本目录曾踩到 Go 的「system temp root」限制**
   `D:/tmp/...` 与 `D:/lingoox_workspace/_scratch_...` 一度被 Go 报 `ignoring go.mod in system temp root`（`cmd/go/internal/modload/init.go` 的 `search.InDir(modRoot, os.TempDir())` 判定）。改用 `D:/lingoox_workspace/_scratch_p42task1` 后正常。**若协调方复现变异自证时遇到同样报错，把副本放到非 temp 根的目录即可**（与本卡实现无关）。
