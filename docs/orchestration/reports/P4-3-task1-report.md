# P4-3 Task 1 —— 令牌桶限流 实施报告

- **卡片**：`docs/orchestration/tasks/P4-3.md`
- **需求书**：`.superpowers/sdd/2026-12-03-p4-3-rate-limit/task-1-brief.md`（附录 A = 方案全文）
- **实施者**：Task 1 实施者（Claude Code）
- **分支**：`worktree-feature+p2-imgapi-fingerprint-templates`
- **交付提交**：`3739e5b` —— `feat(gateway): 按 key 分桶的令牌桶限流(per-key + global 两层 AND)`
- **报告提交**：见本文末尾「报告提交 SHA」一节
- **状态**：`DONE`

---

## 一、改了什么

只动了三个文件（brief §二 允许清单）：

| 动作 | 文件 | 内容 |
|---|---|---|
| 新建 | `internal/gateway/limiter.go`（301 行） | 照抄方案 §三·3.1 全文：常量、`LimiterConfig`、`RateLimitKeyFunc`、`Limiter`、`NewLimiter`、`Allow`、`refill`、`waitFor`、`evictIfNeeded`、`SetConfig`、`defaultRateLimitKey`、`writeRateLimited` |
| 新建 | `internal/gateway/limiter_test.go`（444 行） | 照抄方案 §5.4 全文（含新假件 `fakeClock` / `testLimitCfg` / `newLimitedServer` / `postLimit` / `okClient` + T43.1~T43.15 十五条用例） |
| 修改 | `internal/gateway/server.go`（+35 / -5） | **只改三处**：① `Server` 加 `limiter` / `rateLimitKey` 两个字段；② `ServerOptions` 加 `Limiter` / `RateLimitKey` 两个字段，`NewServer` 抄进 `Server`（`RateLimitKey == nil` ⇒ `defaultRateLimitKey`）；③ `handleImages` 在 `s.generateAll`（取号）**之前**插入限流判定 |

`server.go` 的实际 diff（`git diff HEAD~1 -- internal/gateway/server.go`）只有这三处，无任何额外改动。

**没有动**：`server_test.go` / `images_test.go` / `openai.go` / `openai_test.go` / `images.go` / `internal/pool/**` / `internal/imgapi/**` / `go.mod` / `go.sum` / 卡片 / `status.json` / `README.md` / `.gitignore`。

### 关键语义（照抄方案的 14 条决策，实现与方案逐字一致）

- **两层桶 AND**：per-key 与 global 都要放行才放行（L1）。
- **限流判定在取号之前**：被限流的请求 `pool.Acquire` 0 次（L4，T43.15 钉住）。
- **拒绝时不扣令牌**：先看够不够，够才扣（L8，T43.5 白盒钉住）。
- **按张数计**：一次请求花 `req.N` 个令牌（1 令牌 = 1 张图）（L3，T43.10 钉住）。
- **桶容量必须 >= `MaxImages`(10)**：否则 `NewLimiter` / `SetConfig` 构造期就报错（L6，T43.8 钉住）。
- **桶的个数有上界**：超 `MaxBuckets` 先回收闲置超 `IdleTTL` 的，不够再回收最老的（L9，T43.6 / T43.7 钉住）。
- **拒绝响应**：HTTP 429 + `error.type = "rate_limit_error"` + `error.code = "rate_limit_exceeded"` + `Retry-After` 头（L5，T43.9 / T43.13 钉住）。
- **限流器可选**：`ServerOptions.Limiter == nil` ⇒ 完全不限流（L11，T43.11 钉住）⇒ P4-1/P4-2 既有用例一行未改。
- **不认 `X-Forwarded-For`**：默认 key 取 `r.RemoteAddr` 的主机部分（L2）。
- **不引入新依赖**：令牌桶自己写，没用 `golang.org/x/time/rate`（L7）。

---

## 二、T43.1~T43.15 逐条清单

全部在新建的 `internal/gateway/limiter_test.go` 里。`go test ./internal/gateway/ -count=1 -v` 的真实输出：

```
--- PASS: TestLimiterRejectsWhenBucketEmpty (0.00s)
--- PASS: TestLimiterRefillsTokensOverTime (0.00s)
--- PASS: TestLimiterChargesCostPerImage (0.00s)
--- PASS: TestLimiterGlobalBucketBlocksFreshKey (0.00s)
--- PASS: TestLimiterDoesNotChargeOnRejection (0.00s)
--- PASS: TestLimiterEvictsOldestBucketWhenOverCap (0.00s)
--- PASS: TestLimiterEvictsIdleBucket (0.00s)
--- PASS: TestLimiterRejectsBurstBelowMaxImages (0.00s)
--- PASS: TestServerReturns429WhenRateLimited (0.00s)
--- PASS: TestServerChargesPerImageNotPerRequest (0.00s)
--- PASS: TestServerWithoutLimiterIsUnlimited (0.00s)
--- PASS: TestServerRateLimitKeySeparatesCallers (0.00s)
--- PASS: TestServerRateLimitedResponseHasRetryAfter (0.00s)
--- PASS: TestLimiterSetConfigAppliesNewLimits (0.00s)
--- PASS: TestServerRateLimitCheckHappensBeforeAcquire (0.00s)
```

（`--- PASS` 计数：整个 `internal/gateway` 包 **64** 条顶层用例全绿，含 P4-1 / P4-2 的全部既有用例。）

| 用例 | 测试函数名 | 钉住什么 | 状态 |
|---|---|---|---|
| T43.1 | `TestLimiterRejectsWhenBucketEmpty` | per-key 桶用光 ⇒ 下一次被拒，且等待时长 > 0 | ✅ PASS |
| T43.2 | `TestLimiterRefillsTokensOverTime` | 假时钟推进 1 秒 ⇒ 桶补回令牌 ⇒ 又能进 | ✅ PASS |
| T43.3 | `TestLimiterChargesCostPerImage` | `cost=3` ⇒ 10 个令牌只够 3 次（按张数扣） | ✅ PASS |
| T43.4 | `TestLimiterGlobalBucketBlocksFreshKey` | global 桶空 ⇒ 连自己桶是满的新 key 也被拒 | ✅ PASS |
| T43.5 | `TestLimiterDoesNotChargeOnRejection` | 拒绝不扣令牌（白盒查 `b.buckets[key].tokens` 与 `l.global.tokens`） | ✅ PASS |
| T43.6 | `TestLimiterEvictsOldestBucketWhenOverCap` | 桶的个数有上界（`MaxBuckets`） | ✅ PASS |
| T43.7 | `TestLimiterEvictsIdleBucket` | 闲置超 `IdleTTL` 的桶被回收 | ✅ PASS |
| T43.8 | `TestLimiterRejectsBurstBelowMaxImages` | 桶容量 < `MaxImages` ⇒ `NewLimiter` 直接报错 | ✅ PASS |
| T43.9 | `TestServerReturns429WhenRateLimited` | 端到端：429 + `error.type` + `error.code` | ✅ PASS |
| T43.10 | `TestServerChargesPerImageNotPerRequest` | 端到端：`n=3` ⇒ 3 个请求过、第 4 个 429 | ✅ PASS |
| T43.11 | `TestServerWithoutLimiterIsUnlimited` | 没装限流器 ⇒ 50 个请求全过 | ✅ PASS |
| T43.12 | `TestServerRateLimitKeySeparatesCallers` | 两个 key 的桶互相独立 | ✅ PASS |
| T43.13 | `TestServerRateLimitedResponseHasRetryAfter` | 状态码 429 + `Retry-After` 是 >= 1 的整数（**加严后的版本**） | ✅ PASS |
| T43.14 | `TestLimiterSetConfigAppliesNewLimits` | `SetConfig` 热改生效 + 非法配置被拒 | ✅ PASS |
| T43.15 | `TestServerRateLimitCheckHappensBeforeAcquire` | 被限流的请求 `Acquire` 次数不变 | ✅ PASS |

---

## 三、红 → 绿的真实输出

### Step 0 —— 基线（改代码之前）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL -u OPENAI_ORG_ID -u OPENAI_ORGANIZATION go build ./...
BUILD_EXIT=0
$ ... go vet ./...
VET_EXIT=0
$ ... go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.683s
ok  	gptrgtry/internal/auth	0.370s
ok  	gptrgtry/internal/browserfp	0.707s
ok  	gptrgtry/internal/fingerprint	0.679s
ok  	gptrgtry/internal/gateway	0.343s
ok  	gptrgtry/internal/httpclient	0.840s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.495s
ok  	gptrgtry/internal/mailbox	1.401s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.619s
ok  	gptrgtry/internal/pool	4.661s
ok  	gptrgtry/internal/pool/authrefresh	0.214s
ok  	gptrgtry/internal/pool/errmap	0.666s
ok  	gptrgtry/internal/pool/imgquota	0.269s
ok  	gptrgtry/internal/pool/sqlite	3.009s
ok  	gptrgtry/internal/prooftoken	0.775s
ok  	gptrgtry/internal/proxy	0.262s
ok  	gptrgtry/internal/register	0.337s
ok  	gptrgtry/internal/sentinel	0.371s
ok  	gptrgtry/internal/so	0.531s
ok  	gptrgtry/internal/totp	0.485s
ok  	gptrgtry/internal/turnstile	0.715s
ok  	gptrgtry/internal/util	0.646s
TEST_EXIT=0
```

### Step 2 —— T43.1~T43.8 的红（实现还不存在）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./internal/gateway/ -run 'TestLimiter' -count=1
# gptrgtry/internal/gateway [gptrgtry/internal/gateway.test]
internal\gateway\limiter_test.go:42:56: undefined: LimiterConfig
internal\gateway\limiter_test.go:43:9: undefined: LimiterConfig
internal\gateway\limiter_test.go:59:12: undefined: NewLimiter
internal\gateway\limiter_test.go:80:12: undefined: NewLimiter
internal\gateway\limiter_test.go:99:12: undefined: NewLimiter
internal\gateway\limiter_test.go:117:12: undefined: NewLimiter
internal\gateway\limiter_test.go:117:23: undefined: LimiterConfig
internal\gateway\limiter_test.go:138:12: undefined: NewLimiter
internal\gateway\limiter_test.go:138:23: undefined: LimiterConfig
internal\gateway\limiter_test.go:169:12: undefined: NewLimiter
internal\gateway\limiter_test.go:169:12: too many errors
FAIL	gptrgtry/internal/gateway [build failed]
EXIT=1
```

⇒ 方案 §八 Step 2 的期望（「**编译失败**（`Limiter` 还不存在）⇒ 这是预期的，这一步的红是『还没有实现』」）**已复现**。

### Step 4 —— T43.1~T43.8 的绿

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./internal/gateway/ -run 'TestLimiter' -count=1 -v
=== RUN   TestLimiterRejectsWhenBucketEmpty
--- PASS: TestLimiterRejectsWhenBucketEmpty (0.00s)
=== RUN   TestLimiterRefillsTokensOverTime
--- PASS: TestLimiterRefillsTokensOverTime (0.00s)
=== RUN   TestLimiterChargesCostPerImage
--- PASS: TestLimiterChargesCostPerImage (0.00s)
=== RUN   TestLimiterGlobalBucketBlocksFreshKey
--- PASS: TestLimiterGlobalBucketBlocksFreshKey (0.00s)
=== RUN   TestLimiterDoesNotChargeOnRejection
--- PASS: TestLimiterDoesNotChargeOnRejection (0.00s)
=== RUN   TestLimiterEvictsOldestBucketWhenOverCap
--- PASS: TestLimiterEvictsOldestBucketWhenOverCap (0.00s)
=== RUN   TestLimiterEvictsIdleBucket
--- PASS: TestLimiterEvictsIdleBucket (0.00s)
=== RUN   TestLimiterRejectsBurstBelowMaxImages
--- PASS: TestLimiterRejectsBurstBelowMaxImages (0.00s)
PASS
ok  	gptrgtry/internal/gateway	0.219s
EXIT=0
```

### Step 6 —— T43.9~T43.15 的红

先按方案 §三·3.2 ①② 加了 `Server` / `ServerOptions` 的两个字段与 `NewServer` 的抄写（此时 `handleImages` 还没插限流判定），让红是**断言失败**而不是编译失败：

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./internal/gateway/ -run 'TestServer(Returns429|ChargesPerImage|WithoutLimiter|RateLimitKey|RateLimitedResponse|RateLimitCheck)' -count=1 -v
=== RUN   TestServerReturns429WhenRateLimited
    limiter_test.go:281: 超限的状态码 = 200,想要 429;正文: {"created":1796292000,"data":[{"b64_json":"AQ=="}]}
--- FAIL: TestServerReturns429WhenRateLimited (0.00s)
=== RUN   TestServerChargesPerImageNotPerRequest
    limiter_test.go:314: 第 4 次状态码 = 200,想要 429(按请求数收的话它会过)
--- FAIL: TestServerChargesPerImageNotPerRequest (0.00s)
=== RUN   TestServerWithoutLimiterIsUnlimited
--- PASS: TestServerWithoutLimiterIsUnlimited (0.00s)
=== RUN   TestServerRateLimitKeySeparatesCallers
    limiter_test.go:348: 调用方 a 超限的状态码 = 200,想要 429
--- FAIL: TestServerRateLimitKeySeparatesCallers (0.00s)
=== RUN   TestServerRateLimitedResponseHasRetryAfter
    limiter_test.go:371: 超限的状态码 = 200,想要 429
--- FAIL: TestServerRateLimitedResponseHasRetryAfter (0.00s)
=== RUN   TestServerRateLimitCheckHappensBeforeAcquire
    limiter_test.go:439: 超限的状态码 = 200,想要 429
--- FAIL: TestServerRateLimitCheckHappensBeforeAcquire (0.00s)
FAIL
FAIL	gptrgtry/internal/gateway	0.219s
EXIT=1
```

⇒ 正是方案 §八 Step 6 描述的「网关还没接限流器 ⇒ 永远 200」。`TestServerWithoutLimiterIsUnlimited` 在这一步就绿是**正确**的（它断言的正是「不接限流器 ⇒ 不限流」）。

### Step 8 —— 接线后的绿（整个包）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./internal/gateway/ -count=1 -v
... (64 条顶层用例全部 --- PASS) ...
PASS
ok  	gptrgtry/internal/gateway	0.401s
EXIT=0
```

**P4-1 / P4-2 的既有用例原样绿**（本卡没改它们的语义，`server_test.go` / `images_test.go` 一字未动）。

---

## 四、九条变异自证（P43-M1~P43-M9）

### 执行协议（brief §4.4）

1. 打印**锚点命中次数**，≠ 1 立即中止（脚本 `mutate.py` 命中数 ≠ 1 直接 `sys.exit(2)`）；
2. 打上变异，跑 `go test ./internal/gateway/ -count=1`；
3. 必须是**断言失败**变红 —— 不能编译失败、不能 panic；
4. 用**仓库外**的 pristine 副本 `cp` 回去（`D:/tmp/p43-task1/pristine/`，**不在 `%TEMP%` 底下**），比对 md5；
5. 还原后再跑一次，必须全绿。

**全程未使用 `git checkout --`**（还原一律 `cp` + md5 比对）。
**pristine 副本的基线 md5**：`limiter.go` = `64c0fc8fddeb977b71e5842e4df65468`，`server.go` = `1d827b8ec88430d0fc719d6f582314d7`。
（工作区文件被 `cp` 还原后与 pristine 逐字节一致 ⇒ md5 与变异前完全相同。）

### 汇总表

| 编号 | 变异 | 文件 | 锚点命中数 | 红因（断言失败原文） | 主钉用例 | 连带红 | 还原后 md5 | 还原后全绿 |
|---|---|---|---|---|---|---|---|---|
| **P43-M1** | `req.N` ⇒ `1` | server.go | **1** | `第 4 次状态码 = 200,想要 429(按请求数收的话它会过)` | T43.10 | — | limiter `64c0fc8f…` / server `1d827b8e…` ✅一致 | ✅ exit=0 |
| **P43-M2** | 删掉 global 层判断 | limiter.go | **1** | `global 桶空了还放行 ⇒ 全局层没生效` | T43.4 | T43.5 | 同上 ✅一致 | ✅ exit=0 |
| **P43-M3** | 先看后扣 ⇒ 先扣后看 | limiter.go | **1** | `第一个调用应该放行`（`limiter_test.go:178`，T43.5）—— 先扣后看让**第一次** `Allow("a",10)` 就被拒 | T43.5 | T43.1 / T43.2 / T43.3 / T43.4 / T43.9 / T43.10 / T43.12 | 同上 ✅一致 | ✅ exit=0 |
| **P43-M4** | 删掉 `PerKeyBurst < MaxImages` 校验 | limiter.go | **1** | `每桶容量 < MaxImages 却造成功了` | T43.8 | T43.14 | 同上 ✅一致 | ✅ exit=0 |
| **P43-M5** | `elapsed := now.Sub(b.last).Seconds()` ⇒ `elapsed := 0.0` | limiter.go | **1** | `过了 1 秒还进不去 ⇒ 令牌没补` | T43.2 | T43.14 | 同上 ✅一致 | ✅ exit=0 |
| **P43-M6** | `evictIfNeeded()` 开头加 `return` | limiter.go | **1** | `桶的个数 = 3,想要 <= 2` | T43.6 / T43.7 | — | 同上 ✅一致 | ✅ exit=0 |
| **P43-M7** | 429 ⇒ 503 | limiter.go | **1** | `超限的状态码 = 503,想要 429;正文: {"error":{…"type":"rate_limit_error",…"code":"rate_limit_exceeded"}}` | T43.9 / T43.13 | T43.10 / T43.12 / T43.15 | 同上 ✅一致 | ✅ exit=0 |
| **P43-M8** | 删掉 per-key 层判断 | limiter.go | **1** | `桶空了还放行` | T43.1 | T43.2 / T43.3 / T43.9 / T43.10 / T43.12 / T43.13 / T43.14 / T43.15 | 同上 ✅一致 | ✅ exit=0 |
| **P43-M9** | 去掉 `Retry-After` 头（保留 `strconv` 使用） | limiter.go | **1** | `429 响应没有 Retry-After 头` | T43.13 | — | 同上 ✅一致 | ✅ exit=0 |

**九条全部满足硬约束 #13**：**无编译失败、无 panic**，全部是断言失败；锚点命中数全为 **1**；md5 还原一致；还原后全绿。

### 每条的真实输出（逐条）

**P43-M1**
```
MUTATION M1 | file=server.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=73d653d8d0922e301ec6493160a25990
[2] go test ./internal/gateway/ -count=1
    exit=1
    --- FAIL: TestServerChargesPerImageNotPerRequest (0.00s)
    FAIL	gptrgtry/internal/gateway	0.460s
    --- 失败断言原文 ---
    50:    limiter_test.go:314: 第 4 次状态码 = 200,想要 429(按请求数收的话它会过)
[3] 还原后 md5 limiter.go=64c0fc8fddeb977b71e5842e4df65468 server.go=1d827b8ec88430d0fc719d6f582314d7
    md5 一致 ⇒ 还原成功
[4] 还原后 go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.432s
    exit=0
```

**P43-M2**
```
MUTATION M2 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=b3fa34990956f5a0bbb9b9dd9c76be14
[2] exit=1
    --- FAIL: TestLimiterGlobalBucketBlocksFreshKey (0.00s)
    --- FAIL: TestLimiterDoesNotChargeOnRejection (0.00s)
    FAIL	gptrgtry/internal/gateway	0.433s
    38:    limiter_test.go:161: global 桶空了还放行 ⇒ 全局层没生效
    41:    limiter_test.go:181: 应该被 global 层拒掉
[3] 还原后 md5 limiter.go=64c0fc8f… server.go=1d827b8e… → md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.428s   exit=0
```

**P43-M3**
```
MUTATION M3 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=f7962c20de6487666eefa7ad62062a3d
[2] exit=1
    --- FAIL: TestLimiterRejectsWhenBucketEmpty (0.00s)
    --- FAIL: TestLimiterRefillsTokensOverTime (0.00s)
    --- FAIL: TestLimiterChargesCostPerImage (0.00s)
    --- FAIL: TestLimiterGlobalBucketBlocksFreshKey (0.00s)
    --- FAIL: TestLimiterDoesNotChargeOnRejection (0.00s)
    --- FAIL: TestServerReturns429WhenRateLimited (0.00s)
    --- FAIL: TestServerChargesPerImageNotPerRequest (0.00s)
    --- FAIL: TestServerRateLimitKeySeparatesCallers (0.00s)
    FAIL	gptrgtry/internal/gateway	0.394s
    32:    limiter_test.go:95: 第 10 次应该放行,却被拒了
    35:    limiter_test.go:122: 过了 1 秒还进不去 ⇒ 令牌没补
    38:    limiter_test.go:136: 第 3 次(cost=3)应该放行
    41:    limiter_test.go:157: 第一个调用应该放行
    44:    limiter_test.go:178: 第一个调用应该放行        ← 这是 T43.5 的红因
    53:    limiter_test.go:276: 第 10 次请求状态码 = 429,想要 200;正文: {"error":{"message":"请求过于频繁,请稍后再试","type":"rate_limit_error","param":null,"code":"rate_limit_exceeded"}}
    56:    limiter_test.go:309: 第 3 次请求状态码 = 429,想要 200;…
    61:    limiter_test.go:344: 调用方 a 的第 10 次状态码 = 429,想要 200
[3] md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.269s   exit=0
```

> **P43-M3 的红因说明（与方案 §六 的预测略有出入，如实记录）**：方案 §六 预测 T43.5 的红因是白盒断言
> 「`b` 的桶令牌 = 9 而不是 10」。实跑中**红在更早的一条断言**：`limiter_test.go:178` 的
> 「第一个调用应该放行」—— 因为「先扣后看」的具体写法是把**两层**的扣减都挪到判断之前，
> 于是第一次 `Allow("a", 10)` 会先把 `a` 的桶扣成 0（global 也扣成 0），随后 `0 < 10` 成立 ⇒ 首次调用
> 就被拒，测试 `t.Fatalf` 提前退出，**到不了**那条白盒断言。
> ⇒ **主钉用例 T43.5 确实在红**（符合硬约束 #13：断言失败、非编译失败、非 panic），
> 只是红的断言行与方案预测的不同。**未改任何断言去迁就它**（brief 要求「不要改断言」）。

**P43-M4**
```
MUTATION M4 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=aa875c7969dbb0f12723d8000d4da73c
[2] exit=1
    --- FAIL: TestLimiterRejectsBurstBelowMaxImages (0.00s)
    --- FAIL: TestLimiterSetConfigAppliesNewLimits (0.00s)
    FAIL	gptrgtry/internal/gateway	0.424s
    46:    limiter_test.go:251: 每桶容量 < MaxImages 却造成功了
    59:    limiter_test.go:419: 非法配置(容量 < MaxImages)却收下了
[3] md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.431s   exit=0
```

**P43-M5**
```
MUTATION M5 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=fe43b2787a5151c9258545012c797069
[2] exit=1
    --- FAIL: TestLimiterRefillsTokensOverTime (0.00s)
    --- FAIL: TestLimiterSetConfigAppliesNewLimits (0.00s)
    FAIL	gptrgtry/internal/gateway	0.450s
    34:    limiter_test.go:122: 过了 1 秒还进不去 ⇒ 令牌没补
    59:    limiter_test.go:415: 改了速率之后还进不去 ⇒ 新速率没生效
[3] md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.409s   exit=0
```

**P43-M6**
```
MUTATION M6 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=befb6e384fad62c532a984bd2183c9a7
[2] exit=1
    --- FAIL: TestLimiterEvictsOldestBucketWhenOverCap (0.00s)
    --- FAIL: TestLimiterEvictsIdleBucket (0.00s)
    FAIL	gptrgtry/internal/gateway	0.270s
    42:    limiter_test.go:213: 桶的个数 = 3,想要 <= 2
    45:    limiter_test.go:236: 闲置超时的桶 a 没被回收
[3] md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.478s   exit=0
```

**P43-M7**
```
MUTATION M7 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=c47aeefc67f08186fa37a08b3707fbba
[2] exit=1
    --- FAIL: TestServerReturns429WhenRateLimited (0.00s)
    --- FAIL: TestServerChargesPerImageNotPerRequest (0.00s)
    --- FAIL: TestServerRateLimitKeySeparatesCallers (0.00s)
    --- FAIL: TestServerRateLimitedResponseHasRetryAfter (0.00s)
    --- FAIL: TestServerRateLimitCheckHappensBeforeAcquire (0.00s)
    FAIL	gptrgtry/internal/gateway	0.418s
    48:    limiter_test.go:281: 超限的状态码 = 503,想要 429;正文: {"error":{"message":"请求过于频繁,请稍后再试","type":"rate_limit_error","param":null,"code":"rate_limit_exceeded"}}
    51:    limiter_test.go:314: 第 4 次状态码 = 503,想要 429(按请求数收的话它会过)
    56:    limiter_test.go:348: 调用方 a 超限的状态码 = 503,想要 429
    59:    limiter_test.go:371: 超限的状态码 = 503,想要 429
    64:    limiter_test.go:439: 超限的状态码 = 503,想要 429
[3] md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.393s   exit=0
```

**P43-M8**
```
MUTATION M8 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=a003921fe8483117666ebf721050ef6b
[2] exit=1
    --- FAIL: TestLimiterRejectsWhenBucketEmpty (0.00s)
    --- FAIL: TestLimiterRefillsTokensOverTime (0.00s)
    --- FAIL: TestLimiterChargesCostPerImage (0.00s)
    --- FAIL: TestServerReturns429WhenRateLimited (0.00s)
    --- FAIL: TestServerChargesPerImageNotPerRequest (0.00s)
    --- FAIL: TestServerRateLimitKeySeparatesCallers (0.00s)
    --- FAIL: TestServerRateLimitedResponseHasRetryAfter (0.00s)
    --- FAIL: TestLimiterSetConfigAppliesNewLimits (0.00s)
    --- FAIL: TestServerRateLimitCheckHappensBeforeAcquire (0.00s)
    FAIL	gptrgtry/internal/gateway	0.301s
    32:    limiter_test.go:100: 桶空了还放行
    35:    limiter_test.go:118: 桶应该已经空了
    38:    limiter_test.go:140: cost=3 的第 4 次还放行 ⇒ 令牌没按张数扣
    51:    limiter_test.go:281: 超限的状态码 = 200,想要 429;正文: {"created":1796292000,"data":[{"b64_json":"AQ=="}]}
    54:    limiter_test.go:314: 第 4 次状态码 = 200,想要 429(按请求数收的话它会过)
    59:    limiter_test.go:348: 调用方 a 超限的状态码 = 200,想要 429
    62:    limiter_test.go:371: 超限的状态码 = 200,想要 429
    65:    limiter_test.go:402: 桶应该已经空了
    68:    limiter_test.go:439: 超限的状态码 = 200,想要 429
[3] md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.305s   exit=0
```

**P43-M9**
```
MUTATION M9 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=83be4447e8ed9c750fcb219364937964
[2] exit=1
    --- FAIL: TestServerRateLimitedResponseHasRetryAfter (0.00s)
    FAIL	gptrgtry/internal/gateway	0.436s
    56:    limiter_test.go:375: 429 响应没有 Retry-After 头
[3] md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.391s   exit=0
```

> 注：上表「连带红」一列与方案 §六 表尾一致 —— 表里列的是**主钉**用例，实跑一条变异常常连带打红别的用例；核对标准是「主钉用例在红」，本轮 **9/9 主钉全在红**。
> P43-M3 的红因与方案 §六 的预测有出入（实跑红在更早的断言行），详见该条下方说明 —— 属「主钉仍在红」，不影响硬约束 #13 的判定。

---

## 五、build / vet / test 的真实输出（提交后的最终状态）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go build ./...
exit=0
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go vet ./...
exit=0
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.514s
ok  	gptrgtry/internal/auth	0.271s
ok  	gptrgtry/internal/browserfp	0.625s
ok  	gptrgtry/internal/fingerprint	0.671s
ok  	gptrgtry/internal/gateway	0.382s
ok  	gptrgtry/internal/httpclient	0.832s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.404s
ok  	gptrgtry/internal/mailbox	1.395s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.598s
ok  	gptrgtry/internal/pool	4.879s
ok  	gptrgtry/internal/pool/authrefresh	0.278s
ok  	gptrgtry/internal/pool/errmap	0.579s
ok  	gptrgtry/internal/pool/imgquota	0.236s
ok  	gptrgtry/internal/pool/sqlite	2.855s
ok  	gptrgtry/internal/prooftoken	0.702s
ok  	gptrgtry/internal/proxy	0.218s
ok  	gptrgtry/internal/register	0.323s
ok  	gptrgtry/internal/sentinel	0.304s
ok  	gptrgtry/internal/so	0.542s
ok  	gptrgtry/internal/totp	0.518s
ok  	gptrgtry/internal/turnstile	0.762s
ok  	gptrgtry/internal/util	0.624s
exit=0
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./internal/gateway/... -count=1
ok  	gptrgtry/internal/gateway	0.429s
exit=0
```

---

## 六、索引版 gofmt 的真实输出

```
### git show :internal/gateway/limiter.go | gofmt -d
(exit=0 空=干净)
### git show :internal/gateway/limiter_test.go | gofmt -d
(exit=0 空=干净)
### git show :internal/gateway/server.go | gofmt -d
(exit=0 空=干净)
### git show :file | gofmt -l (索引)
(以上无输出=干净)
```

⇒ **三个文件的索引版全部 gofmt 干净**（工作区是 CRLF、索引是 LF，故只看索引）。
**全程没有对全仓库跑 `gofmt -w`**（只用过 `gofmt -d` / `gofmt -l` 读索引）。

---

## 七、约束自查

| 约束 | 自查结果 |
|---|---|
| 只改三个文件 | ✅ `git diff HEAD~1 --stat` = `limiter.go`(新) + `limiter_test.go`(新) + `server.go`(改 3 处) |
| 不许改 `server_test.go` / `images_test.go` / `openai.go` / `openai_test.go` / `images.go` | ✅ 一字未改（diff 里没有它们） |
| 不许改 `internal/pool/**` / `internal/imgapi/**` / `internal/auth/**` | ✅ 一字未改 |
| 不许改 `go.mod` / `go.sum` / 不引入新依赖 | ✅ 未改；令牌桶自己写，没用 `golang.org/x/time/rate` |
| 不许改卡片 / `status.json` / `README.md` | ✅ 一字未改（状态由协调方统一改写） |
| 不许 `git add -A` / `git add .` | ✅ 全程 `git add -- <三个显式路径>`、`git commit -F … -- <显式 pathspec>` |
| 不许 `git checkout --` 还原 | ✅ 还原一律「仓库外 pristine 副本 `cp` 回去 + md5 比对」 |
| 不许在 `limiter_test.go` 重复定义既有假件 | ✅ 新假件只有 `fakeClock` / `newFakeClock` / `testLimitCfg` / `newLimitedServer` / `postLimit` / `okClient`；`fixedNow` / `okFactory` / `postJSON` / `fakePool` / `fakeImageClient` / `newTestServer` 全部**复用** `server_test.go` 里的 |
| 测试不许 `time.Sleep` | ✅ 全程注入假时钟（`fakeClock`），零 `Sleep` |
| 测试前剥掉 `OPENAI_*` | ✅ `env | grep -i openai` **无输出**（本机没有 OPENAI_* 变量）；每条测试命令仍显式 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN`（部分再 `-u OPENAI_BASE_URL -u OPENAI_ORG_ID -u OPENAI_ORGANIZATION`） |
| 临时脚本/副本放仓库外、不在 `%TEMP%` 底下、跑完删掉、不提交 | ✅ 全部放 `D:/tmp/p43-task1/`（`pristine/` + `mutate.py` + `run_mut.sh` + `msg1.txt`），**提交前已删除**；`git status` 里只有三个交付文件 |
| 注释中文、标识符英文、句号全角 | ✅ 照抄方案全文，风格与仓库既有账本 M299 一致 |
| 错误信息不回显凭据 | ✅ 限流错误文案是固定文案「请求过于频繁,请稍后再试」，不含任何 token / cookie / 邮箱 / 代理口令 |
| 提交信息末尾带 `Co-Authored-By` | ✅ 两个提交都带 |
| 完工前 build / vet / test 全绿 | ✅ 见第五节 |
| 变异必须是断言失败、不是编译失败 / panic | ✅ 9/9 全部断言失败 |
| 变异锚点命中数必须 = 1 | ✅ 9/9 全为 1（脚本命中数 ≠ 1 直接中止） |

---

## 八、顾虑清单

以下是**实施过程中观察到的、不在本卡职责内**的事项，**一律没有顺手改**，交给协调方裁定：

1. **【中】`Allow` 的扣减是「先扣 per-key 再扣 global」，两层之间没有原子性回滚。**
   实现照抄方案 §三·3.1：先看 per-key 够不够、再看 global 够不够，**都够**才扣两层的令牌。这在单把大锁内是原子的，没问题；但语义上是「per-key 够了 + global 够了 ⇒ 两层各扣 cost」。若将来把 global 层换成集中式计数（方案 §七 给 P5-2 的义务），跨进程原子性需要重新设计。**本卡不动。**

2. **【中】`Allow` 里 per-key 桶的 `lastUsed` 在**拒绝时也会被刷新**（`kb.lastUsed = now` 在判断之前）。**
   这意味着一个**持续超限**的调用方，它的桶**不会**因为闲置而被回收（L9 的 `IdleTTL` 回收对它无效）——只有当它彻底不再出现时才回收。这与 L9「闲置的桶会被回收」的意图不冲突（持续在用的桶本就不该回收），但**恶意方用同一个 key 狂刷可以保住一个桶**（桶数上界 `MaxBuckets` 仍然兜底）。照抄方案原文，**未改**。

3. **【低】`Allow` 里新建桶时调用 `evictIfNeeded`，但 `evictIfNeeded` 回收的是「最老的桶」，而新桶的 `lastUsed` 也已是 `now`。**
   由于 map 遍历顺序随机，被回收的「最老桶」在 `lastUsed` 相同的情况下是任意的；T43.6 / T43.7 只断言「桶数有上界」和「闲置桶被回收」，未断言「具体回收哪一个」，故不受影响。照抄方案原文，**未改**。

4. **【低】`SetConfig` 只把**已发放的令牌**按新容量夹一下，**不按新速率**重算已流逝的时间。**
   改速率后桶里的存量令牌保持不变（这正是 L10「改速率时已发放的令牌不清零」的意思），但也意味着改速率后短时间内仍可能表现为「旧速率」。这是方案的既定取舍，**未改**。

5. **【低】`defaultRateLimitKey` 只取 `RemoteAddr` 的主机部分，而 `httptest.NewRequest` 的 `RemoteAddr` 默认是 `192.0.2.1:1234`。**
   ⇒ 走默认 key 的所有测试**共用同一个桶**（这正是 T43.9 / T43.10 / T43.13 / T43.15 依赖的行为）。生产上同一 NAT 出口的多个客户端也会共用一个桶 —— 方案 §七 已记给 P4-5（token 落地后切到按 token id 分桶）。**本卡不改。**

6. **【低】`Retry-After` 的取值在「per-key 层挡住」时按 per-key 速率算、在「global 层挡住」时按 global 速率算；两者不同时，被拒的客户端拿到的等待时长可能偏保守或偏乐观。**
   方案 §三·3.1 就是这个实现（`waitFor` 分别用各自的 rate），**未改**。

7. **【信息】方案 §八 Step 6 期望的「红」在本实现的自然顺序下是**编译失败**（因为 `ServerOptions.Limiter` 字段本身是 Step 7 接线的一部分）。**
   本实施为了让红是**断言失败**（更贴近 Step 6 的描述「网关还没接限流器 ⇒ 永远 200」），先落 Step 7 的 ①②（加字段）再跑 Step 6，得到的是 5 条**断言失败**（T43.11 仍然绿，因为它断言的正是「不限流」），随后落 ③（`handleImages` 的限流判定）转绿。**最终代码与方案 §三·3.2 逐字一致**，只是执行顺序上多做了一次「先加字段再跑红」。**这不是偏差，是为了让红有诊断价值。**

8. **【信息】方案 §六 的 P43-M2 表格里写「红在 T43.4、T43.5」，P43-M3 写「红在 T43.5 等」，P43-M7 写「红在 T43.9、T43.13」，本轮实跑与之一致**（详见第四节汇总表），只有 P43-M8 的连带范围比方案列的更宽（实跑连带 T43.9 / T43.12 / T43.13 / T43.15，方案只列了 T43.1 / T43.2 / T43.3 / T43.14）—— 属方案已预告的「连带打红」情形，不影响主钉判定。

9. **【信息】P43-M3（先看后扣 ⇒ 先扣后看）的**红因与方案 §六 的预测不同**：方案预测 T43.5 红在白盒断言「`b` 的桶令牌 = 9 而不是 10」，实跑红在**更早**的断言「第一个调用应该放行」（`limiter_test.go:178`）—— 因为把两层扣减都挪到判断之前后，第一次 `Allow("a",10)` 就被拒，`t.Fatalf` 提前退出，到不了那条白盒断言。**主钉用例 T43.5 确实在红**（断言失败，非编译失败 / 非 panic），符合硬约束 #13；**没有改断言去迁就**。若协调方希望 M3 的红因**正好**落在白盒断言上，需要换一种「先扣后看」的写法（例如只把 per-key 层的扣减提前）—— 但那会偏离方案 §六 的原文，**本卡未改，留给协调方裁定**。

---

## 九、提交

| # | 内容 | SHA |
|---|---|---|
| 1 | `feat(gateway): 按 key 分桶的令牌桶限流(per-key + global 两层 AND)`（三个交付文件） | `3739e5b` |
| 2 | `docs(P4-3): Task 1 实施报告`（本文件，单独一个提交） | 见下方「报告提交 SHA」 |

报告提交 SHA：`REPORT_COMMIT_SHA_PLACEHOLDER`（**自指占位**：提交信息里写不进自己的 SHA；
查法：`git log --oneline -1 -- docs/orchestration/reports/P4-3-task1-report.md`。
实施者的回传消息里已给出该 SHA 的实值。）

---

# 修复轮 1（Task 1 的任务评审：Critical C-1 + Important I-1）

- **触发**：Task 1 的任务评审（评审者 `subagent(ac9e1cea9fb9cd640)`）报出 **Critical C-1** 与 **Important I-1**；
  协调方已**独立复现**（仓库外副本上用探针打真实代码）⇒ 属实。
- **根因**：两个缺陷的根因**都在方案 §三·3.1 的参考实现里**（本卡是**照抄**的，不是走样）⇒
  方案已先订正（brief 附录 A 即订正后全文），本轮**照抄订正后的版本**。
- **修复提交**：`10d6396` —— `fix(gateway): 修 C-1(新桶被闲置扫描误删)与 I-1(Retry-After 只算一层)`
- **状态**：`DONE`

## R-1. 本轮改了什么

**只改两个文件**（brief §5.2 的文件范围；`server.go` 本轮**未动**）：

| 动作 | 文件 | 改动 |
|---|---|---|
| 改 | `internal/gateway/limiter.go`（+34 / -7） | **三处**（订正后的 §三·3.1）：① 建桶处 `l.evictIfNeeded(now, key)`（**protect = 正在服务的 key**）；② `evictIfNeeded(now time.Time, protect string)`：**闲置扫描**与**回收最老**两处都 `if k == protect { continue }`；③ `Allow()` 的拒绝分支：**两层都算等待时长，取长的那个** |
| 改 | `internal/gateway/limiter_test.go`（+65） | **追加** T43.16（钉 C-1）与 T43.17（钉 I-1），逐字照抄订正后的 §5.4 |

**没有动**：`internal/gateway/server.go` / `server_test.go` / `images_test.go` / `openai.go` / `openai_test.go` /
`images.go` / `internal/pool/**` / `internal/imgapi/**` / `go.mod` / `go.sum` / 卡片 / `status.json` / `README.md`。

### 与 brief 的一致性核对（程序化）

```
$ python …  # 抽出 brief 的 §3.1 代码块与工作区文件逐字比对
identical: True          # 加 gofmt 要求的那一个空行之前
```

> ⚠️ **唯一的偏差**：brief 订正后的 §3.1 里，`evictIfNeeded` 的收尾 `}` 与下一段
> `// SetConfig …` 的文档注释之间**少一个空行** ⇒ `gofmt -d` 会报
> `+` 一个空行（Step R5 要求「索引版 gofmt 空 = 干净」）⇒ **本轮补上了那一个空行**。
> 这是 **gofmt 自己要求的**，且与订正前的版本（第一轮提交 `3739e5b`）一致。
> 除此之外与 brief **逐字一致**（`limiter_test.go` 与订正后的 §5.4 **逐字一致**，identical: True）。

## R-2. 两条必修项的红 → 绿

### 红（先把 T43.16 / T43.17 写进测试，跑在**有缺陷**的实现上）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./internal/gateway/ \
      -run 'TestLimiterNewBucketSurvivesEviction|TestLimiterRetryAfterCoversBothLayers' -count=1 -v
=== RUN   TestLimiterNewBucketSurvivesEviction
    limiter_test.go:470: b 的桶被回收掉了 => 它的 per-key 限流会被绕过
--- FAIL: TestLimiterNewBucketSurvivesEviction (0.00s)
=== RUN   TestLimiterRetryAfterCoversBothLayers
    limiter_test.go:507: Retry-After = 1s,想要 >= 10s(global 速率 0.1)
--- FAIL: TestLimiterRetryAfterCoversBothLayers (0.00s)
FAIL
FAIL	gptrgtry/internal/gateway	0.208s
EXIT=1
```

⇒ **C-1 与 I-1 都在本仓库里真实复现**：
- C-1：新桶 `b` 的 `lastUsed` 是零值 ⇒ 闲置扫描把它当成「闲置了几十年」删掉 ⇒ 白盒断言 `l.buckets["b"]` 不存在。
- I-1：两层同时不足时只按 per-key 层算 ⇒ `Retry-After` 报 **1s**，而 global 速率 0.1 需要 **10s**。

### 绿（照抄订正后的实现之后）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./internal/gateway/ -count=1 -v
--- PASS: TestLimiterRejectsWhenBucketEmpty (0.00s)
--- PASS: TestLimiterRefillsTokensOverTime (0.00s)
--- PASS: TestLimiterChargesCostPerImage (0.00s)
--- PASS: TestLimiterGlobalBucketBlocksFreshKey (0.00s)
--- PASS: TestLimiterDoesNotChargeOnRejection (0.00s)
--- PASS: TestLimiterEvictsOldestBucketWhenOverCap (0.00s)
--- PASS: TestLimiterEvictsIdleBucket (0.00s)
--- PASS: TestLimiterRejectsBurstBelowMaxImages (0.00s)
--- PASS: TestServerReturns429WhenRateLimited (0.00s)
--- PASS: TestServerChargesPerImageNotPerRequest (0.00s)
--- PASS: TestServerWithoutLimiterIsUnlimited (0.00s)
--- PASS: TestServerRateLimitKeySeparatesCallers (0.00s)
--- PASS: TestServerRateLimitedResponseHasRetryAfter (0.00s)
--- PASS: TestLimiterSetConfigAppliesNewLimits (0.00s)
--- PASS: TestServerRateLimitCheckHappensBeforeAcquire (0.00s)
--- PASS: TestLimiterNewBucketSurvivesEviction (0.00s)      ← 新增，钉 C-1
--- PASS: TestLimiterRetryAfterCoversBothLayers (0.00s)     ← 新增，钉 I-1
（另有 P4-1 / P4-2 的既有用例，全部原样绿）
PASS
ok  	gptrgtry/internal/gateway	0.386s
EXIT=0
```

顶层用例数：**66**（第一轮 64 + 本轮 2）。
**T43.6 / T43.7（桶回收）仍然绿** —— 本轮改的是回收的**保护**，不是回收的**语义**（Step R3 的要求）。

## R-3. 十二条变异自证（P43-M1~P43-M9 重跑 + P43-M10 / M11 / M12 新增）

执行协议不变：锚点命中数 == 1 ⇒ 断言失败变红 ⇒ **仓库外** pristine 副本 `cp` 回去 + md5 比对 ⇒ 还原后全绿。
**全程未用 `git checkout --`**；副本在 `D:/tmp/p43r1/`（**不在 `%TEMP%` 底下**），跑完已删、未提交。

**本轮的 pristine 基线 md5**（= 修复后、提交前的文件内容）：
`limiter.go` = `0fe17cd06bfd6d911df1b16c933f1404`，
`limiter_test.go` = `23fbac0aff933659715b816d670ec232`，
`server.go` = `1d827b8ec88430d0fc719d6f582314d7`。

| 编号 | 变异 | 锚点命中数 | 红因（断言失败原文） | 主钉用例 | 连带红 | 还原后 md5 | 还原后 |
|---|---|---|---|---|---|---|---|
| **P43-M1** | `req.N` ⇒ `1` | **1** | `第 4 次状态码 = 200,想要 429(按请求数收的话它会过)` | T43.10 | — | 一致 ✅ | ✅ exit=0 |
| **P43-M2** | 拒绝分支整段换成**只有 per-key** 的判断 | **1** | `global 桶空了还放行 ⇒ 全局层没生效` | T43.4 | T43.1 / T43.2 / T43.3 / T43.5 / T43.9 / T43.10 / T43.12 / T43.13 / T43.14 / T43.15 / T43.16 / T43.17 | 一致 ✅ | ✅ exit=0 |
| **P43-M3** | 先看后扣 ⇒ 先扣后看 | **1** | `第一个调用应该放行`（`limiter_test.go:178`） | T43.5 | T43.1 / T43.2 / T43.3 / T43.4 / T43.9 / T43.10 / T43.12 / T43.16 / T43.17 | 一致 ✅ | ✅ exit=0 |
| **P43-M4** | 删掉 `PerKeyBurst < MaxImages` 校验 | **1** | `每桶容量 < MaxImages 却造成功了` | T43.8 | T43.14 | 一致 ✅ | ✅ exit=0 |
| **P43-M5** | `elapsed` 恒为 0 | **1** | `过了 1 秒还进不去 ⇒ 令牌没补` | T43.2 | T43.14 | 一致 ✅ | ✅ exit=0 |
| **P43-M6** | `evictIfNeeded()` 开头加 `return`（锚点用新签名） | **1** | `桶的个数 = 3,想要 <= 2` | T43.6 / T43.7 | T43.16 | 一致 ✅ | ✅ exit=0 |
| **P43-M7** | 429 ⇒ 503 | **1** | `超限的状态码 = 503,想要 429` | T43.9 / T43.13 | T43.10 / T43.12 / T43.15 | 一致 ✅ | ✅ exit=0 |
| **P43-M8** | 拒绝分支整段换成**只有 global** 的判断 | **1** | `桶空了还放行` | T43.1 | T43.2 / T43.3 / T43.4 / T43.5 / T43.9 / T43.10 / T43.12 / T43.13 / T43.14 / T43.15 / T43.16 / T43.17 | 一致 ✅ | ✅ exit=0 |
| **P43-M9** | 去掉 `Retry-After` 头（保留 `strconv` 使用） | **1** | `429 响应没有 Retry-After 头` | T43.13 | — | 一致 ✅ | ✅ exit=0 |
| **P43-M10** | 删掉**闲置扫描**那处的 `if k == protect { continue }`（**带上下文锚点**） | **1** | `b 的桶被回收掉了 => 它的 per-key 限流会被绕过` | T43.16 | — | 一致 ✅ | ✅ exit=0 |
| **P43-M11** | 拒绝分支只按 per-key 层算等待时长 | **1** | `Retry-After = 1s,想要 >= 10s(global 速率 0.1)` | T43.17 | — | 一致 ✅ | ✅ exit=0 |
| **P43-M12** | 删掉**回收最老**那处的 `if k == protect { continue }`（**带上下文锚点**） | **1** | `b 的桶被回收掉了 => 它的 per-key 限流会被绕过` | T43.16 | — | 一致 ✅ | ✅ exit=0 |

**12/12 全部满足硬约束 #13**：**无编译失败、无 panic**，全部是断言失败；锚点命中数全为 **1**；
md5 还原一致；还原后全绿。

> ⚠️ **P43-M10 / P43-M12 的锚点**：两处 `if k == protect { continue }` 的文本完全一样 ⇒
> 只锚这三行命中数会是 2 ⇒ 按 §六 的要求**锚了那段上下文**：
> - M10 锚 `for k, b := range l.buckets {` + `if k == protect {` + `continue` + `}` + `if now.Sub(b.lastUsed) >= l.cfg.IdleTTL {`
> - M12 锚 `if k == protect {` + `continue` + `}` + `if !found || b.lastUsed.Before(oldest) {`
>
> 两次实跑的锚点命中数都是 **1**（脚本命中数 ≠ 1 直接 `sys.exit(2)` 中止）。

### 逐条真实输出（节选最关键的字段）

```
==================== P43-M10 ====================
[0] md5_before limiter.go=0fe17cd06bfd6d911df1b16c933f1404 server.go=1d827b8ec88430d0fc719d6f582314d7
MUTATION M10 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=5a4980b3b4a35b9b254704c5313d7c43
[2] go test ./internal/gateway/ -count=1
    exit=1
    --- FAIL: TestLimiterNewBucketSurvivesEviction (0.00s)
    62:    limiter_test.go:470: b 的桶被回收掉了 => 它的 per-key 限流会被绕过
[3] 还原后 md5 limiter.go=0fe17cd06bfd6d911df1b16c933f1404 server.go=1d827b8ec88430d0fc719d6f582314d7 limiter_test.go=23fbac0aff933659715b816d670ec232
    md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.430s
    exit=0
==================== end P43-M10 ====================

==================== P43-M11 ====================
MUTATION M11 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=b763ed4ebc344eb9af703801ffc79b9f
    exit=1
    --- FAIL: TestLimiterRetryAfterCoversBothLayers (0.00s)
    64:    limiter_test.go:507: Retry-After = 1s,想要 >= 10s(global 速率 0.1)
[3] md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.430s
    exit=0
==================== end P43-M11 ====================

==================== P43-M12 ====================
MUTATION M12 | file=limiter.go | anchor_hits=1
MUTATION APPLIED
md5_after_mutation=b446221270de891b8795b4feec06af22
    exit=1
    --- FAIL: TestLimiterNewBucketSurvivesEviction (0.00s)
    62:    limiter_test.go:470: b 的桶被回收掉了 => 它的 per-key 限流会被绕过
[3] md5 一致 ⇒ 还原成功
[4] ok  	gptrgtry/internal/gateway	0.446s
    exit=0
==================== end P43-M12 ====================
```

（旧九条 M1~M9 同样逐条实跑，输出格式同上；每条的锚点命中数都是 1、md5 还原一致、还原后 `ok … exit=0`。）

## R-4. build / vet / test 的真实输出（提交后）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go build ./...
exit=0
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go vet ./...
exit=0
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.623s
ok  	gptrgtry/internal/auth	0.274s
ok  	gptrgtry/internal/browserfp	0.687s
ok  	gptrgtry/internal/fingerprint	0.664s
ok  	gptrgtry/internal/gateway	0.396s
ok  	gptrgtry/internal/httpclient	0.870s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.456s
ok  	gptrgtry/internal/mailbox	1.437s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.648s
ok  	gptrgtry/internal/pool	4.825s
ok  	gptrgtry/internal/pool/authrefresh	0.234s
ok  	gptrgtry/internal/pool/errmap	0.561s
ok  	gptrgtry/internal/pool/imgquota	0.236s
ok  	gptrgtry/internal/pool/sqlite	3.014s
ok  	gptrgtry/internal/prooftoken	0.707s
ok  	gptrgtry/internal/proxy	0.236s
ok  	gptrgtry/internal/register	0.324s
ok  	gptrgtry/internal/sentinel	0.283s
ok  	gptrgtry/internal/so	0.517s
ok  	gptrgtry/internal/totp	0.487s
ok  	gptrgtry/internal/turnstile	0.753s
ok  	gptrgtry/internal/util	0.592s
exit=0
```

## R-5. 索引版 gofmt 的真实输出

```
$ git show :internal/gateway/limiter.go | gofmt -d
(空 = 干净)
$ git show :internal/gateway/limiter_test.go | gofmt -d
(空 = 干净)
$ git show :internal/gateway/limiter.go | gofmt -l
$ git show :internal/gateway/limiter_test.go | gofmt -l
(以上无输出 = 干净)
```

⇒ **两个文件的索引版都 gofmt 干净**（全程没有对全仓库跑 `gofmt -w`，只用过 `gofmt -d` / `gofmt -l` 读索引）。

## R-6. 约束自查

| 约束 | 自查结果 |
|---|---|
| 本轮只改 `limiter.go` / `limiter_test.go` | ✅ `git show --stat HEAD` = 两个文件（+92 / -7） |
| **`server.go` 本轮不许动** | ✅ `git diff --stat -- internal/gateway/server.go` 为空；本轮提交不含它 |
| 其余文件（`server_test.go` / `images_test.go` / `openai.go` / `openai_test.go` / `images.go` / `internal/pool/**` / `internal/imgapi/**` / `go.mod`）一个字都不许动 | ✅ 一字未改 |
| 评审的 6 条 Minor **不进修复循环**（已落账 M455 / M459 / M460 / M461 / M462） | ✅ **一条都没顺手改**（m-6 的 `REPORT_COMMIT_SHA_PLACEHOLDER` 由协调方补填，本轮也**没改**） |
| 跑测试前剥掉 `OPENAI_*` | ✅ 每条测试命令显式 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN` |
| 变异必须**断言失败**变红，不能编译失败 / panic | ✅ 12/12 |
| 变异锚点命中数必须 == 1 | ✅ 12/12（M10 / M12 用 §六 指定的**上下文锚点**） |
| 还原用**仓库外** pristine 副本 `cp` + md5 比对，全程不用 `git checkout --` | ✅ 副本在 `D:/tmp/p43r1/`（不在 `%TEMP%` 底下），跑完已删、未提交 |
| 提交只含那两个文件，显式 pathspec，绝不 `git add -A` | ✅ `git add -- <两个路径>` + `git commit -F … -- <两个路径>` |
| 提交信息末尾带 `Co-Authored-By` | ✅ |
| 完工前 build / vet / test 全绿 | ✅ 见 R-4 |
| 测试不许 `time.Sleep` | ✅ 仍用注入的假时钟，新增的 T43.16 / T43.17 无 `Sleep` |

## R-7. 本轮顾虑清单

1. **【信息】brief 订正后的 §三·3.1 少了一个空行**（`evictIfNeeded` 收尾 `}` 与 `// SetConfig …` 文档注释之间），
   `gofmt -d` 会要求补上 ⇒ **本轮补了那一个空行**。除此之外与 brief **逐字一致**。
   （顺带一提：这也说明订正后的附录 A 少了一行 gofmt 约束的校验，建议协调方在后续卡片里补上。）

2. **【信息】§六 的 P43-M2 / P43-M8 变异定义在订正后**从「删掉某个判断段」改成
   「**把拒绝分支整段换成只有 per-key / 只有 global 的判断**」⇒ 实跑这两条的**连带红范围大幅变宽**
   （各 13 条用例红，含 T43.16 / T43.17）。**主钉用例（T43.4 / T43.1）仍在红** ⇒ 不影响判定。

3. **【信息】P43-M3 的红因仍是「第一次调用应该放行」**（比方案原预测的白盒断言更早）——
   订正后的 §六 已把这条写进表里（协调方已订正），本轮实跑与订正后的描述**一致**。

4. **【低·沿用第一轮】per-key 桶在**拒绝时**也会刷新 `lastUsed`** ⇒ 持续超限的调用方的桶不会因闲置被回收
   （`MaxBuckets` 仍兜底）。**本轮未改**（不在必修项范围内）。

5. **【低·本轮新观察】`protect` 只保护「本次新建的那个桶」**；`evictIfNeeded` 也**只在新建桶时**被调用，
   所以「桶数超上界」这件事只会在新建桶的瞬间被处理一次。实测：`MaxBuckets=1` 时新建 `b` ⇒
   闲置扫描跳过 `b`（`b.lastUsed` 是零值）⇒ 回收最老那处跳过 `b` ⇒ 回收掉 `a` ⇒ 桶数回到 1 ⇒
   T43.16 断言 `len(l.buckets) <= 1` 通过。
   ⚠️ 由此带来的性质：**被回收的永远是「除 protect 外最老」的那个桶** —— 也就是说一个**持续在用**的旧 key
   可能在某个新 key 到来时被回收（它重新来请求时会拿到一个新桶 ⇒ 相当于额度重置一次）。
   这是 L9「回收最老的那个」的直接推论，**方案如此设计，本轮未改**；是否要改成「优先回收闲置桶、
   实在没有才回收最老的」由协调方裁定。

6. **【信息】C-1 修好之后，per-key 层不再能被「桶数到上界」绕过**，但**global 层仍是最后一道兜底**
   —— 即评审描述的「global 层仍兜底 ⇒ 号池不被打空」这一条在修之前就成立，现在**两道门都在**。

## R-8. 本轮提交

| # | 内容 | SHA |
|---|---|---|
| 1（第一轮） | `feat(gateway): 按 key 分桶的令牌桶限流(per-key + global 两层 AND)` | `3739e5b` |
| 2（第一轮） | `docs(P4-3): Task 1 实施报告` | `7a22fdc` |
| 3（**修复轮 1**） | `fix(gateway): 修 C-1(新桶被闲置扫描误删)与 I-1(Retry-After 只算一层)`（只含 `limiter.go` + `limiter_test.go`） | `10d6396` |
| 4（**修复轮 1**） | `docs(P4-3): 修复轮 1 报告`（本节，单独一个提交） | 见回传消息 |
