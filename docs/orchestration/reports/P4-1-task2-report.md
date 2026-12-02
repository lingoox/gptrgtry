# P4-1 · Task 2 实现报告 —— 编排层(HTTP 接线 + 取号/生图/归还 + 池的接线点)

- 卡片:`docs/orchestration/tasks/P4-1.md`(状态字段**未改**,由协调方统一改写)
- brief:`.superpowers/sdd/2026-12-03-p4-1-gateway-images-generations/task-2-brief.md`
- 工作目录(worktree):`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- 状态:**DONE_WITH_CONCERNS**
- 日期:2026-12-03
- Task 1 的交付物(`internal/gateway/openai.go` / `openai_test.go`,commit `cb9ea5c` + `8dece31`)**一个字都没改**

---

## 0. 一句话总结

把网关的**编排层**做出来了:`POST /v1/images/generations` 的路由与处理器、
「从账号池取号 → 用这个号建生图客户端 → 生图 → **无论成败都归还账号**」这条链,
以及网关与账号池之间的**唯一接线点**(`NewScheduler`:403 阈值只从 `pool.ForbiddenPolicy` 来、
`MaxCandidates` 必须有界)。

产出:`internal/gateway/server.go`(编排层 + HTTP 接线)、`internal/gateway/scheduler.go`(池的接线点)、
`internal/gateway/server_test.go`(T2.1~T2.16 十六条 + 两条补充)。

---

## 1. 交付物:改了哪些文件

| 文件 | 动作 | 改了什么 |
|---|---|---|
| `internal/gateway/server.go` | 新建 | `AccountPool` / `ImageClient` / `ClientFactory` 三个接口 + `Server` / `ServerOptions` / `NewServer` / `ServeHTTP` / `handleImages` + `upstreamMessage` / `failureSummary` / `logf` + `NewImgapiClient`(见 §7 顾虑 1) |
| `internal/gateway/scheduler.go` | 新建 | `DefaultMaxCandidates = 50` + `NewScheduler(store, opts, policy)`(`policy.Apply(&opts)` + `MaxCandidates <= 0 ⇒ 填默认值`) |
| `internal/gateway/server_test.go` | 新建 | T2.1~T2.16 十六条 + `TestServerReleasesWithUncancelledContext` / `TestNewImgapiClientReusesPoolMapping` 两条补充 + 假池 / 假客户端 / 临时真库三件辅助 |
| `docs/orchestration/reports/P4-1-task2-report.md` | 新建 | 本报告 |

**只动了这三个代码文件 + 这个报告**;`internal/gateway/openai.go`、`internal/gateway/openai_test.go`、
`internal/pool/**`、`internal/imgapi/**`、`docs/orchestration/tasks/P4-1.md` 及其它 `docs/**` 一律未动
(`git status` 见 §5.4)。

### 1.1 与参考实现的关系

`server.go` / `scheduler.go` 的**主体逐字照抄** brief §三·3.2 / §三·3.3 的参考实现
(路由、状态码口径、`defer` 归还、`context.WithoutCancel`、`errmap.Map` 的触发映射、
`upstreamMessage` 的固定文案、`failureSummary` 的分类摘要、`NewScheduler` 的 `Apply` + 有界候选)。

**唯一的增补**是 `NewImgapiClient`(一个 4 行的类型适配闭包)—— 见 §7 顾虑 1。

---

## 2. T2.1~T2.16 测试清单(**逐条**)

> 全部在 `internal/gateway/server_test.go`,包名 `gateway`。
> 除 T2.15 / T2.16 外,其余用例用**假的** `AccountPool` 与**假的** `ClientFactory` ⇒ 不碰真上游、不碰真数据库。

| 编号 | 测试名 | 断言的是什么 | 实现/断言位置 |
|---|---|---|---|
| T2.1 | `TestServerGeneratesImage` | POST ⇒ **200**;`data[0].b64_json` 解回来**等于假上游给的图片字节**;`created` 是 unix 秒;提示词**原文**下发;model 换算成 `auto` | `server_test.go:126` |
| T2.2 | `TestServerAcquiresAndReleasesOnce` | `Acquire` **1** 次;`Release` **1** 次;trigger 是 `TriggerSuccess` | `server_test.go:167` |
| T2.3 | `TestServerUnknownPathReturns404` | 路径不对 ⇒ **404**,且**没有取号** | `server_test.go:188` |
| T2.4 | `TestServerWrongMethodReturns405` | 方法是 GET ⇒ **405**,且**没有取号** | `server_test.go:208` |
| T2.5 | `TestServerBadRequestReturns400WithoutAcquiring` | 六种非法请求(不是 JSON / 空提示词 / 纯空白提示词 / 不认识的 model / `n=2` / `response_format:"url"`)⇒ **400**,且**`Acquire` 一次都没被调**、没生图 | `server_test.go:227` |
| T2.6 | `TestServerNoAccountReturns503` | `ErrNoAvailableAccount` ⇒ **503**(不是 500 也不是 502);没生图;没归还 | `server_test.go:262` |
| T2.7 | `TestServerMapsUpstreamUnauthorized` | 上游 401 ⇒ trigger 是 **`TriggerUnauthorized`**,响应 **502** | `server_test.go:284` |
| T2.8 | `TestServerMapsUpstreamRateLimited` | 上游 429 ⇒ trigger 是 `TriggerRateLimited`,响应 **502** | `server_test.go:300` |
| T2.9 | `TestServerMapsUpstreamForbidden` | 上游 403 ⇒ trigger 是 `TriggerForbidden`,响应 **502** | `server_test.go:315` |
| T2.10 | `TestServerMapsUpstreamQuotaExhausted` | 上游额度用尽 ⇒ trigger 是 `TriggerQuotaExhausted`,响应 **502** | `server_test.go:329` |
| T2.11 | `TestServerMapsUpstreamContentPolicy` | 上游策略拒绝 ⇒ trigger 是 **`TriggerContentPolicy`**(账号无罪);响应 **502** | `server_test.go:343` |
| T2.12 | `TestServerMapsUpstreamServerError` | 上游 5xx ⇒ trigger 是 `TriggerTransient`,响应 **502** | `server_test.go:358` |
| T2.13 | `TestServerReleasesAccountOnEveryPath` | 成功 / 上游失败 / 客户端构造失败 / 上游没给图 **四条路径** ⇒ `Release` **都被调且只调一次**,trigger 各自对上 | `server_test.go:378` |
| T2.14 | `TestServerNeverEchoesCredentials` | 上游错误文本(代理口令 / token / 邮箱)与**客户端构造失败**的错误文本 ⇒ **响应体与日志里都没有** | `server_test.go:435` |
| T2.15 | `TestServerEndToEndWithRealPool` | **集成**:真 sqlite + 真 `pool.Scheduler` ⇒ 成功后账号**回 `fresh`**(且 `used_count=1` 证明确实领用过);上游 401 后账号落 **`need_refresh`**;策略拒绝后账号**回 `fresh`**(账号无罪) | `server_test.go:492` |
| T2.16 | `TestNewSchedulerBoundsMaxCandidates` | `MaxCandidates <= 0` ⇒ 候选预算被落成 **`DefaultMaxCandidates`(50)**;`ForbiddenPolicy` 的**阈值与嫌疑窗口被 `Apply` 进去**(用一份非默认策略:阈值 2、窗口 7 分钟 ⇒ 行为随策略变,证明值来自策略而不是网关自己抄的) | `server_test.go:556` |

**额外的两条**(不在 T2 表里,是本实施者补的):

| 测试名 | 钉住什么 |
|---|---|
| `TestServerReleasesWithUncancelledContext` | 归还用的 context **没有被取消**(L14:客户端断连不该让号一直挂在 `in_use`)—— 请求 context 已取消,归还的 context 仍 `ctx.Err() == nil` |
| `TestNewImgapiClientReusesPoolMapping` | 「账号 → 客户端」的映射走 `internal/pool/imgquota.NewClient`(唯一映射);模板不存在时**报错**、绝不悄悄回落成随机模板 |

---

## 3. 红 → 绿的真实输出

### 3.1 「掏空实现」一次 ⇒ 18 条全红

把 `server.go` 换成**只返回 500 的桩**、`scheduler.go` 换成**不做 `Apply`、不填候选默认值**的桩
(`ServeHTTP` 一律 `writeError(w, 500, ...)`;`NewScheduler` 直接 `pool.NewScheduler(store, opts)`),
其余(Test 文件、协议层)不动:

```
$ go vet ./internal/gateway/...        # 通过(桩仍能编译)
$ go test ./internal/gateway/... -count=1 -v > red-stub.log ; echo "stub exit=$?"
stub exit=1
$ grep -cE "^--- FAIL" red-stub.log
18
```

18 条 = T2.1~T2.16 十六条 + 两条补充,**一条不落**:

```
--- FAIL: TestServerGeneratesImage (0.00s)
--- FAIL: TestServerAcquiresAndReleasesOnce (0.00s)
--- FAIL: TestServerUnknownPathReturns404 (0.00s)
--- FAIL: TestServerWrongMethodReturns405 (0.00s)
--- FAIL: TestServerBadRequestReturns400WithoutAcquiring (0.00s)
--- FAIL: TestServerNoAccountReturns503 (0.00s)
--- FAIL: TestServerMapsUpstreamUnauthorized (0.00s)
--- FAIL: TestServerMapsUpstreamRateLimited (0.00s)
--- FAIL: TestServerMapsUpstreamForbidden (0.00s)
--- FAIL: TestServerMapsUpstreamQuotaExhausted (0.00s)
--- FAIL: TestServerMapsUpstreamContentPolicy (0.00s)
--- FAIL: TestServerMapsUpstreamServerError (0.00s)
--- FAIL: TestServerReleasesAccountOnEveryPath (0.00s)
--- FAIL: TestServerNeverEchoesCredentials (0.00s)
--- FAIL: TestServerEndToEndWithRealPool (0.02s)
--- FAIL: TestNewSchedulerBoundsMaxCandidates (0.02s)
--- FAIL: TestServerReleasesWithUncancelledContext (0.00s)
--- FAIL: TestNewImgapiClientReusesPoolMapping (0.00s)
FAIL	gptrgtry/internal/gateway	0.251s
```

红因样例(证明红的是**行为**不是编译):

```
    server_test.go:289: 状态码 = 500,想要 502
    server_test.go:592: 候选预算 = 0,想要 50(MaxCandidates <= 0 必须被落成有界值)
    server_test.go:676: 状态码 = 500,想要 200
```

### 3.2 还原 ⇒ 全绿

```
$ cp D:/tmp/p41-task2/pristine/*.go internal/gateway/      # 还原(pristine 副本在**仓库外**)
$ (cd internal/gateway && md5sum -c D:/tmp/p41-task2/logs/pristine.md5)
server.go: OK
scheduler.go: OK
server_test.go: OK
$ go test ./internal/gateway/... -count=1 -v > green.log ; echo "exit=$?"
exit=0
```

```
--- PASS: TestServerGeneratesImage (0.00s)
--- PASS: TestServerAcquiresAndReleasesOnce (0.00s)
--- PASS: TestServerUnknownPathReturns404 (0.00s)
--- PASS: TestServerWrongMethodReturns405 (0.00s)
--- PASS: TestServerBadRequestReturns400WithoutAcquiring (0.00s)
--- PASS: TestServerNoAccountReturns503 (0.00s)
--- PASS: TestServerMapsUpstreamUnauthorized (0.00s)
--- PASS: TestServerMapsUpstreamRateLimited (0.00s)
--- PASS: TestServerMapsUpstreamForbidden (0.00s)
--- PASS: TestServerMapsUpstreamQuotaExhausted (0.00s)
--- PASS: TestServerMapsUpstreamContentPolicy (0.00s)
--- PASS: TestServerMapsUpstreamServerError (0.00s)
--- PASS: TestServerReleasesAccountOnEveryPath (0.00s)
--- PASS: TestServerNeverEchoesCredentials (0.00s)
--- PASS: TestServerEndToEndWithRealPool (0.03s)
--- PASS: TestNewSchedulerBoundsMaxCandidates (0.04s)
--- PASS: TestServerReleasesWithUncancelledContext (0.00s)
--- PASS: TestNewImgapiClientReusesPoolMapping (0.00s)
PASS
ok  	gptrgtry/internal/gateway	0.307s
```

---

## 4. 变异自证:P41-M6 ~ P41-M10(**真实输出**)

> ⚠️ **流程**(全程不用 `git checkout --`):
> pristine 副本放在**仓库外** `D:/tmp/p41-task2/pristine/`(用完即删),
> 变异脚本 `D:/tmp/p41-task2/mutate.py` 也在**仓库外**;
> 每条变异**先打印锚点命中次数**(≠ 1 立即中止)⇒ 改文件 ⇒ 跑测试 ⇒ `cp` 还原 ⇒ `md5sum -c` 校验。
> **仓库里没有留下任何临时脚本/副本。**

**pristine 基线 md5**(还原后每次都比对这三个):

```
f1c102a7a9cec9c6043fb79de4c021f7 *server.go
03a314a4d164220badbfd64b74e2ac09 *scheduler.go
b3ac82120d728b35272ca54427d5709f *server_test.go
```

### P41-M6 —— 把 `handleImages` 里的 `defer Release(...)` 整段删掉

- **锚点命中次数 = 1**(`锚点 [defer Release(...) 整段] 命中次数 = 1`)
- **变红的用例**:
  `TestServerAcquiresAndReleasesOnce` / `TestServerMapsUpstreamUnauthorized` / `TestServerMapsUpstreamRateLimited` /
  `TestServerMapsUpstreamForbidden` / `TestServerMapsUpstreamQuotaExhausted` / `TestServerMapsUpstreamContentPolicy` /
  `TestServerMapsUpstreamServerError` / `TestServerReleasesAccountOnEveryPath` /
  `TestServerEndToEndWithRealPool` / `TestServerReleasesWithUncancelledContext`
- **红因(真实输出)**:

```
    server_test.go:180: Release 被调 0 次,想要 1 次
    server_test.go:292: 归还的 trigger = leased,想要 unauthorized
    server_test.go:308: 归还的 trigger = leased,想要 rate_limited
    server_test.go:321: 归还的 trigger = leased,想要 forbidden
    server_test.go:334: 归还的 trigger = leased,想要 quota_exhausted
    server_test.go:348: 归还的 trigger = leased,想要 content_policy
    server_test.go:360: 归还的 trigger = leased,想要 transient
    server_test.go:426: Release 被调 0 次,想要 1 次(只归还一次,且不能一次都不归还)
```

  ⇒ 对得上:`Release` 一次都没被调 ⇒ 账号**永远挂在 `in_use`**(真库里那条 `EndToEndWithRealPool` 也是红的:
  成功后账号状态不是 `fresh`)。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

> ⚠️ **本条变异没有「整段删光」**(见 §7 顾虑 3):整段删光会让 `trigger` / `params` 两个变量变成
> 「declared and not used」,并让 `context` 导入变成「imported and not used」⇒ **红的是编译失败,不是用例变红**
> (违反硬约束 #13)。实测(仓库外探针,已删):

```
$ go build ./...    # 只留 x := 1; x = 2
.\main.go:4:2: declared and not used: x
```

  ⇒ 改法:把 `defer` 那一段替换成 `_, _ = trigger, params`(变量仍被使用、导入仍在用),
  **可观测效果完全相同**(`Release` 一次都不被调)⇒ 用例**真的**变红。

### P41-M7 —— 把错误路径的 trigger 写死成 `pool.TriggerTransient`

- **锚点命中次数 = 1**(`锚点 [errmap.Map 的 trigger 取值] 命中次数 = 1`)
- **变红的用例**:
  `TestServerMapsUpstreamUnauthorized` / `TestServerMapsUpstreamRateLimited` / `TestServerMapsUpstreamForbidden` /
  `TestServerMapsUpstreamQuotaExhausted` / `TestServerMapsUpstreamContentPolicy` /
  `TestServerReleasesAccountOnEveryPath`(「上游失败」子用例) / `TestServerEndToEndWithRealPool`
- **红因(真实输出)**:

```
    server_test.go:292: 归还的 trigger = transient,想要 unauthorized
    server_test.go:308: 归还的 trigger = transient,想要 rate_limited
    server_test.go:321: 归还的 trigger = transient,想要 forbidden
    server_test.go:334: 归还的 trigger = transient,想要 quota_exhausted
    server_test.go:348: 归还的 trigger = transient,想要 content_policy
    server_test.go:429: 归还的 trigger = transient,想要 unauthorized
    server_test.go:536: 401 后账号状态 = fresh,想要 need_refresh
```

  ⇒ **按 brief 的要求写红因**:号**不会被误判死**(`TriggerTransient` 是「换号、账号无罪」),
  真正的后果是 —— **401 的号不再进 `need_refresh`(于是永远续不回来)**、
  **429 的号不再冷却(于是继续撞限流)**、**策略拒绝不再被单独记账**。
  最后一行 `401 后账号状态 = fresh,想要 need_refresh` 就是「401 的号不再进 `need_refresh`」的实证。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

> 同样的理由(`errmap` 导入不能没人用 ⇒ 不能整段删):改法是**保留 `errmap.Map` 的调用、只把取到的 trigger 丢掉**
> ⇒ `errmap` 仍在用、变量仍在用,红的是「触发对不上」。

### P41-M8 —— 把「`ErrNoAvailableAccount` ⇒ 503」改成 500

- **锚点命中次数 = 1**(`锚点 [ErrNoAvailableAccount ⇒ 503] 命中次数 = 1`)
- **变红的用例**:`TestServerNoAccountReturns503`
- **红因(真实输出)**:

```
    server_test.go:271: 状态码 = 500,想要 503(不是 500 也不是 502)
```

  ⇒ 对得上:状态码从 503 变成 500 ⇒ 客户端**不会退避重试**。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

### P41-M9 —— 把 `upstreamMessage` 改成直接返回 `err.Error()`

- **锚点命中次数 = 1**(`锚点 [upstreamMessage 的固定文案] 命中次数 = 1`)
- **变红的用例**:`TestServerNeverEchoesCredentials`(「上游错误」子用例)
- **红因(真实输出)**:

```
    server_test.go:460: 响应体 里出现了凭据 "sup3rs3cret-proxy-pw";文本: {"error":{"message":"imgapi: set proxy: dial tcp 10.0.0.1:8080: proxy sup3rs3cret-proxy-pw@10.0.0.1:8080 token=sk-test-token-abcdef123456 mailbox=ops@example.invalid","type":"upstream_error","param":null,"code":null}}
```

  ⇒ 对得上:**原始错误文本(含 token / 代理口令 / 邮箱)进了响应体**。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

### P41-M10 —— 把 `NewScheduler` 里「`MaxCandidates <= 0` ⇒ 填默认值」那段删掉

- **锚点命中次数 = 1**(`锚点 [MaxCandidates <= 0 ⇒ 填默认值] 命中次数 = 1`)
- **变红的用例**:`TestNewSchedulerBoundsMaxCandidates`
- **红因(真实输出)**:

```
    server_test.go:592: 候选预算 = 0,想要 50(MaxCandidates <= 0 必须被落成有界值)
```

  ⇒ 对得上:`MaxCandidates` 变成**无界**(0 ⇒ 不限)⇒ 断言「有界」红。
  (观测点见 §7 顾虑 2:`pool.Scheduler` 的字段是未导出的,唯一能观测候选预算的地方是
  **调度器传给候选源的 `max`** ⇒ 测试里装了一个记 limit 的假候选源。)
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

### 4.1 变异小结

| 编号 | 锚点命中 | 变红的用例(条数) | 与 brief 预期一致? |
|---|---|---|---|
| P41-M6 | 1 | 10 | ✅(brief 预期 T2.13;实际**还**红 T2.2 / T2.7~T2.12 / T2.15 —— 因为那些用例同样断言「归还过」) |
| P41-M7 | 1 | 7 | ✅(brief 预期 T2.7~T2.11;实际**还**红 T2.13 / T2.15) |
| P41-M8 | 1 | 1 | ✅ |
| P41-M9 | 1 | 1 | ✅ |
| P41-M10 | 1 | 1 | ✅ |

---

## 5. build · vet · test 的真实输出

### 5.1 `go build ./...`

```
$ go build ./...
build ok
```

### 5.2 `go vet ./...`

```
$ go vet ./...
vet ok
```

### 5.3 `go test ./... -count=1`(全仓 24 个包)

```
ok  	gptrgtry/cmd/regtest	0.584s
ok  	gptrgtry/internal/auth	0.275s
ok  	gptrgtry/internal/browserfp	0.638s
ok  	gptrgtry/internal/fingerprint	0.634s
ok  	gptrgtry/internal/gateway	0.359s
ok  	gptrgtry/internal/httpclient	0.750s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.401s
ok  	gptrgtry/internal/mailbox	1.511s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.618s
ok  	gptrgtry/internal/pool	4.793s
ok  	gptrgtry/internal/pool/authrefresh	0.207s
ok  	gptrgtry/internal/pool/errmap	0.625s
ok  	gptrgtry/internal/pool/imgquota	0.248s
ok  	gptrgtry/internal/pool/sqlite	2.947s
ok  	gptrgtry/internal/prooftoken	0.713s
ok  	gptrgtry/internal/proxy	0.158s
ok  	gptrgtry/internal/register	0.304s
ok  	gptrgtry/internal/sentinel	0.343s
ok  	gptrgtry/internal/so	0.506s
ok  	gptrgtry/internal/totp	0.491s
ok  	gptrgtry/internal/turnstile	0.709s
ok  	gptrgtry/internal/util	0.619s
```

### 5.4 索引版 gofmt(`core.autocrlf=true` ⇒ **只看索引**)

```
$ git add -- internal/gateway/server.go internal/gateway/scheduler.go internal/gateway/server_test.go
$ git status --short
A  internal/gateway/scheduler.go
A  internal/gateway/server.go
A  internal/gateway/server_test.go
$ git show :internal/gateway/server.go | gofmt -d
$ git show :internal/gateway/scheduler.go | gofmt -d
$ git show :internal/gateway/server_test.go | gofmt -d
(以上三处**无输出** = 索引干净)
```

> ⚠️ **没有对全仓库跑 `gofmt -w`**;只在**本次新增的三个文件**上跑过一次 `gofmt -w`(仅对齐)。
> 索引里三个文件的 md5 与 pristine 副本一致(见 §4 开头),即**索引内容 = 验过的那份**。

### 5.5 凭据扫描(新增行)

```
$ grep -nE "chatgpt\.com|auth\.openai\.com|openai\.com" internal/gateway/server.go internal/gateway/scheduler.go internal/gateway/server_test.go
(无命中)

$ grep -nE "[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}|://[^ \"'\\\\]*:[^ \"'\\\\]*@|password|passwd|secret|sk-[A-Za-z0-9]{16,}" internal/gateway/*.go
internal/gateway/server_test.go:440:	secretProxy = "sup3rs3cret-proxy-pw"
internal/gateway/server_test.go:441:	secretToken = "sk-test-token-abcdef123456"
internal/gateway/server_test.go:442:	secretMail  = "ops@example.invalid"
... (其余命中全是这三行占位值与 .invalid 域邮箱)
```

⇒ **全是占位值**:`.invalid` 保留域邮箱、`test-access-token` / `test-refresh-token` /
`test-device-id-*`、以及 T2.14 里**故意**塞进错误文本的假口令。**没有真凭据入库**。

---

## 6. 约束自查(逐条)

| # | 约束 | 怎么落的 | 证据 |
|---|---|---|---|
| 1 | 真实凭据只走 env/CLI;`outlook.txt` / `gptfree.txt` / `proxies*.txt` / `config/local.conf` 不得入库 | 新增代码只含占位值;没引用任何本地凭据文件 | §5.5 扫描 |
| 2 | 测试全部离线;不许访问真实域名 | 全部用 `net/http/httptest`(`httptest.NewRequest` / `httptest.NewRecorder`,不碰网络);唯一真库用例用 `modernc.org/sqlite` 的**临时文件**,库里只有占位数据;**不读任何环境变量**(全仓只有 `cmd/regtest` 读 `OPENAI_*`,网关包不读) | §5.5 + `grep os.Getenv` 在 `internal/gateway` / `internal/pool` / `internal/imgapi` 里**零命中** |
| 3 | 错误信息里不回显凭据(token / cookie / 邮箱一律不进错误文本;**账号 id 可以**) | 客户端只拿固定文案或已脱敏的 `imgapi.Error.Message`;日志只留「分类 + 账号 id」;T2.14 咬住响应体与日志两处 | T2.14 + P41-M9 |
| 4 | 不许 `time.Sleep` | 时钟注入(`ServerOptions.Now` / `SchedulerOptions.Now` / `sqlite.WithClock`),全文件零 `Sleep` 调用 | `grep -n "time.Sleep" internal/gateway/` 只有**注释里那句说明**,零调用 |
| 5 | 不处理手机短信验证码;不批量注册;不反复登录同一账号 | 本卡没有这些代码路径(网关只做取号/生图/归还) | — |
| 6 | 不许改 git 历史;不许 `git push` | 只做了新增提交;没碰历史;**没有 push** | §8 |
| 7 | 临时探针/脚本用完即删、绝不提交;变异 pristine 副本放**仓库外**;还原用 `cp` + md5;**全程不用 `git checkout --`** | pristine 与脚本都在 `D:/tmp/p41-task2/`;仓库里零临时文件;每条变异还原后 `md5sum -c` 通过 | §4 |
| 8 | 提交用显式路径;**绝不 `git add -A` / `git add .`**;提交信息带 `Co-Authored-By` | `git add -- <三个显式路径>` + `git commit -F <msgfile> -- <四个显式路径>` | §8 |
| 9 | 格式检查看索引;不要对全仓库跑 `gofmt -w` | 只跑 `git show :<file> \| gofmt -d`(三处皆空);`gofmt -w` 只作用于本次新增的三个文件 | §5.4 |
| 10 | T2.1~T2.16 的测试函数名与 brief §五的表**逐字一致**,一条都不能少 | 16 个名字逐字照抄(见 §2);另加两条补充 | §3.2 的 PASS 列表 |
| 11 | 硬约束 #13:变异自证必须与实现路径自洽,不可能变红的**不要硬凑** | 五条变异全部**真的**变红(见 §4);两条「整段删光」式的写法改成「保持变量/导入仍被使用」的等价写法,并在 §7 顾虑 3 里说明 | §4 |
| — | `writeError` 签名不许改、不许重新定义一份 | 直接用协议层(openai.go)的四参 `writeError`;**没有**在本包重新定义 | `grep -rn "func writeError" internal/gateway/` 只有 `openai.go` 一处 |
| — | `openai.go` / `openai_test.go` 一个字都不许改 | 没动;`git status` 里这两个文件无改动 | §5.4 |
| — | 403 阈值只从 `pool.ForbiddenPolicy` 来,网关里不许出现第二个 3 | `NewScheduler` 里 `policy.Apply(&opts)`;网关代码里**没有**任何 403 阈值字面量 | T2.16 用一份**非默认**策略(阈值 2 / 窗口 7 分钟)证明行为随策略变 |
| — | `MaxCandidates` 必须有界 | `NewScheduler` 在 `<= 0` 时填 `DefaultMaxCandidates = 50` | T2.16 + P41-M10 |
| — | 注释用中文;句号全角、逗号冒号分号括号半角 | 三个文件的中文注释照 brief 参考实现逐字沿用 | §5.4(gofmt 干净) |

---

## 7. 顾虑清单(**交给协调方裁**)

1. **多了一个导出符号 `NewImgapiClient`(4 行)** —— brief §五 的「Produces」清单里没有它。
   加它的理由:**L18** 要求「生产接线用一个适配闭包把 `imgquota.NewClient` 接上」,
   而本卡**没有 `cmd/` 入口**(明确不做),所以若不提供这个适配闭包,
   「账号 → 生图客户端」的唯一映射在本卡里就**没有任何一处被引用** ⇒ L18 无法自证。
   它只做**类型适配**(`*imgapi.Client` ⇒ `ImageClient`),**没有复制第二份映射**;
   并由 `TestNewImgapiClientReusesPoolMapping` 钉住。
   ⇒ 若协调方认为不该在本卡导出这个符号,删掉它 + 删掉那条补充测试即可,其余不受影响。
2. **T2.16 用了真 sqlite(临时库)+ 一个假候选源** —— brief §五 说「另有一条**集成**用例(T2.15)用真 sqlite + 真 Scheduler」,
   隐含 T2.16 应当用假件。但 `pool.Scheduler` 的字段(`maxCandidates` / `forbiddenThreshold` / `suspectWindow`)**全是未导出的**,
   外部包**没有任何观测口**;唯一能观测「候选预算」的地方是**调度器传给 `CandidateSource` 的 `max`**
   (`internal/pool/lease.go:174`)。
   ⇒ 为了让 T2.16 真的能观测(而不是只能断言一个自己内部的常量),测试里装了一个**记 limit 的假候选源**,
   并用真 sqlite 库当 `pool.Store`(否则 `Acquire` 走不到候选源那一行)。
   ⇒ 这条用例因此也是「集成」用例。**这是本实施者对 brief 的一处刻意偏离**,请协调方裁。
   (另一条路:在 `internal/pool` 加导出访问器 —— **本卡明令不许改 `internal/pool`**,故没做。)
3. **P41-M6 / P41-M7 的变异写法没有「整段删光」** —— 整段删光会让 `trigger` / `params` / `context` 变成
   「declared and not used」/「imported and not used」⇒ **红的是编译失败**(硬约束 #13 反对的假红)。
   实测证据见 §4 的 P41-M6。
   ⇒ 改法:保留变量与导入的使用(占位一行 / 保留 `errmap.Map` 的调用),**可观测效果完全相同**,用例**真的**变红。
4. **T2.11 的「状态回 `fresh`」断言放在 T2.15 而不是 T2.11** —— T2.11 用的是假池,假池**看不到账号状态**;
   真库那条(策略拒绝 ⇒ 账号回 `fresh`、且 `used_count=1` 证明确实领用过)写在 T2.15 里。
5. **参考实现的「取号失败」日志回显了池的原始错误**(`s.logf("取号失败: %v", err)`)——
   那是**池的内部错误**(不是上游原文),不含凭据;但严格说它与 L21「日志里也不回显」的口径有张力。
   本实施者**照参考实现逐字保留**,未擅自改动 ⇒ 请协调方裁是否要一并脱敏。
6. **`errmap.Map` 的 `else` 分支不可达** —— 协调方在卡片里已注明(`errmap.Map` 在 `err != nil` 时永远 `ok=true`)。
   本实施者照参考实现保留(防御性),**没有**把它当成一条有意义的分支,也没给它写用例。
7. **`imgapi.Error.Message` 被当作「已脱敏」直接下发** —— 这是 brief L21 的口径
   (`imgapi` 侧 `redactSecrets` 已经跑过)。T2.14 因此用**普通 error**(真实的
   `imgapi.New` 代理错误就是普通 error:`"imgapi: set proxy: %w"`)来验「不回显」;
   **没有**往 `imgapi.Error.Message` 里塞秘密去测(那测的是 `internal/imgapi` 的责任,不是网关的)。

---

## 8. 提交清单

| 文件 | 动作 |
|---|---|
| `internal/gateway/server.go` | 新增 |
| `internal/gateway/scheduler.go` | 新增 |
| `internal/gateway/server_test.go` | 新增 |
| `docs/orchestration/reports/P4-1-task2-report.md` | 新增(本报告) |

提交方式:`git add -- <四个显式路径>` + `git commit -F <msgfile> -- <四个显式路径>`;
**没有** `git add -A` / `git add .`;**没有 push**;**没有改 git 历史**;
**没有改** `docs/orchestration/tasks/P4-1.md` 的任何状态字段。
