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

---

# fix 轮 1

> 本段**追加**在上一轮内容之后(上一轮一个字没删)。
> 本轮依据:Task 2 任务评审(规格符合性 ❌ / 代码质量 ❌,**0 Critical / 2 Important / 10 Minor**)
> + 协调方补充说明 · fix 轮 1(9 条)+ 重建的 brief
> (`.superpowers/sdd/2026-12-03-p4-1-gateway-images-generations/task-2-brief.md`,1058 行)。
> - 状态:**DONE_WITH_CONCERNS**
> - 日期:2026-12-03

## F1. 一句话总结

按评审的两条 Important(I-1 / I-2)与协调方的五条裁决改了**编排层**:
**客户端构造失败 ⇒ 500**(不是 502)、**日志只记错误类型**(`%T`)不回显原始错误、
`failureSummary` **带状态码**、补 **`res == nil` 守卫**、补**构造失败的安全日志**;
并补了 **T2.14 的第三个子用例**(`*imgapi.Error` 那条分支真的被执行)+ 新用例 **T2.17**
(账号的代理真的到了客户端)。**只改了 `server.go` 与 `server_test.go` 两个文件。**

## F2. 本轮改了什么

| 文件 | 动作 | 改了什么 |
|---|---|---|
| `internal/gateway/server.go` | 改 | ①`取号失败`日志:`%v` ⇒ `类型=%T`(**不再回显原始错误文本**)②`归还账号失败`日志:`err=%v` ⇒ `类型=%T`③**客户端构造失败 ⇒ 500 / `internal_error`**(原 502 / `upstream_error`)④补**构造失败的安全日志**(`id=%d 类型=%T`)⑤补 **`res == nil` 守卫**⑥`failureSummary` **带状态码**(`分类/状态码`)⑦import 加 `fmt` |
| `internal/gateway/server_test.go` | 改 | ①T2.13 的「客户端构造失败」期望 **500**②T2.14 加**第三个子用例**③新增 **T2.17 `TestNewImgapiClientCarriesAccountProxy`** |

> `internal/gateway/scheduler.go` **本轮一个字没改**(P41-M10 只是临时变异,跑完即还原)。
> `openai.go` / `openai_test.go` / `internal/pool/**` / `internal/imgapi/**` 一律未动。

### F2.1 逐条对应协调方的要求

| 协调方要求 | 落地位置 | 备注 |
|---|---|---|
| **I-1**:`upstreamMessage` 的 `*imgapi.Error` 分支要有覆盖 | `server_test.go` 的 `TestServerNeverEchoesCredentials` **第三个子用例**「上游 imgapi.Error」 | 断言:响应体**出现**那条已脱敏的 `Message`(证明这条分支被执行)**且**不含 `imgapi: ` / `HTTP 401` 这类原始错误文本的修饰,**且**不含秘密占位值 |
| **I-2**:`NewImgapiClient` 不能丢掉账号的 `ProxyURL` | 新用例 **T2.17 `TestNewImgapiClientCarriesAccountProxy`** | 非法代理 `http://user:placeholder-pw@%zz` ⇒ 建客户端**报代理相关的错**、口令被 `redactProxy` 抹成 `***` ⇒ 清空 `ProxyURL` 后**同一账号**建客户端不再报错 |
| **裁决 1**:L12 优先 ⇒ 建客户端失败 **500** | `server.go` 的 `handleImages` | 响应 `500` + `type=internal_error` + 固定文案「生图客户端构造失败」;T2.13 期望同步改 |
| **裁决 2**:日志不回显原始错误 ⇒ 只记**错误类型** | `server.go` 的三处 `logf` | `取号失败: 类型=%T` / `归还账号失败: id=%d 类型=%T` / `生图客户端构造失败: id=%d 类型=%T` |
| **裁决 3**:`failureSummary` 带状态码 | `server.go` 的 `failureSummary` | `unauthorized/401`、`rate_limited/429`…;`Status <= 0` 时只给分类 ⇒ 5xx(`Kind == nil`)也能与「不是 `imgapi.Error`」区分开 |
| **裁决 4**:补 `res == nil` 守卫 | `server.go` | `if res == nil \|\| len(res.Images) == 0` |
| **裁决 5**:构造失败这条路径补一条安全日志 | `server.go` | `生图客户端构造失败: id=%d 类型=%T`(**账号 id + 错误类型**,不回显原始文本) |

## F3. T2.14 新子用例与 T2.17 的断言(逐条)

### F3.1 T2.14 的第三个子用例(仍是 `TestServerNeverEchoesCredentials`,**没新开函数名**)

子用例名:**「上游 imgapi.Error」**。

| 断言 | 具体内容 |
|---|---|
| 上游错误是什么 | `&imgapi.Error{Kind: imgapi.ErrUnauthorized, Status: 401, Message: "上游说 token=*** 无效"}` —— 模拟 `internal/imgapi` 的**真实形态**(上游正文带凭据 ⇒ `redactSecrets` 已抹成 `***`) |
| 状态码 | **502**(上游失败仍是 502;只有「建客户端失败」才 500) |
| ① **这条分支被执行** | 响应体**必须出现** `上游说 token=*** 无效` —— 若网关永远给固定文案,这里就不会出现 ⇒ **这条断言就是 I-1 的保护** |
| ② **只能是 Message 本身** | 响应体**不得**含 `imgapi: `(那是 `err.Error()` 的前缀)⇒ 拦 P41-M13 |
| ③ **不含状态码修饰** | 响应体**不得**含 `HTTP 401` ⇒ 拦 P41-M13 |
| ④ **不含秘密占位值** | 响应体与日志都不得含 `sup3rs3cret-proxy-pw` / `sk-test-token-abcdef123456` / `ops@example.invalid` |

### F3.2 T2.17 `TestNewImgapiClientCarriesAccountProxy`(新用例,名字逐字照抄 §五 的表)

| 断言 | 具体内容 |
|---|---|
| 账号 | `pool.Account{ID: 7, AccessToken: "test-access-token", DeviceID: "test-device-id", FingerprintID: 1, ProxyURL: "http://user:placeholder-pw@%zz"}` |
| ① 代理**确实被带进去了** | `NewImgapiClient(acc)` 返回**非 nil** 错误,且错误文本**含 `proxy`** —— 若代理被静默丢掉,建客户端就**不会**报错 |
| ② 口令**没有**外泄 | 错误文本**不含** `placeholder-pw`(`redactProxy` 把它抹成 `***`) |
| ③ **反证**:清空 `ProxyURL` 后错误**消失** | 同一个账号(`ProxyURL = ""`)建客户端**不再报错** ⇒ 上面那个错**确实是代理带来的** |

> 实测的错误文本(仓库外一次性探针,跑完即删,未入库):
> `imgapi: proxy not applied (want ***, got "")`
> —— `%zz` 让 `url.Parse` 失败 ⇒ `redactProxy` 只能返回 `***` ⇒ **整个地址(含口令)都不进错误文本**。

## F4. 变异自证(本轮六条:**P41-M6 / M7 / M9 / M10 / M13 / M14**)

> 流程与上一轮一致:pristine 副本在**仓库外** `D:/tmp/p41-task2-fix1/pristine/`(用完即删),
> 变异脚本 `D:/tmp/p41-task2-fix1/mutate.py` 也在**仓库外**;
> 每条变异**先打印锚点命中次数**(≠ 1 立即中止)⇒ 改文件 ⇒ `go vet` ⇒ 跑测试 ⇒ `cp` 还原 ⇒ `md5sum -c` 校验。
> **全程没用 `git checkout --`;仓库里零临时文件。**

**pristine 基线 md5**(本轮):

```
214fe13eb6fc4395334ce3fcb8324e19 *server.go
03a314a4d164220badbfd64b74e2ac09 *scheduler.go
ea0d82983f105b18d2f5a277133d81a0 *server_test.go
```

### P41-M6 —— 去掉 `handleImages` 里 `defer` 的那段归还

- **锚点命中次数 = 1**(`anchor [defer Release block] hits = 1`)
- **变红的用例**:`TestServerAcquiresAndReleasesOnce` / `TestServerMapsUpstreamUnauthorized` /
  `TestServerMapsUpstreamRateLimited` / `TestServerMapsUpstreamForbidden` /
  `TestServerMapsUpstreamQuotaExhausted` / `TestServerMapsUpstreamContentPolicy` /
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
    --- FAIL: TestServerReleasesAccountOnEveryPath/成功 (0.00s)
    --- FAIL: TestServerReleasesAccountOnEveryPath/上游失败 (0.00s)
    --- FAIL: TestServerReleasesAccountOnEveryPath/客户端构造失败 (0.00s)
    --- FAIL: TestServerReleasesAccountOnEveryPath/上游没给图 (0.00s)
```

  ⇒ 对得上:`Release` 一次都没被调 ⇒ 账号**永远挂在 `in_use`**。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`
- ⚠️ **写法说明**(同上一轮):**没有整段删光** —— 整段删光会让 `trigger` / `params` 变成
  「declared and not used」、`context` 导入变成「imported and not used」⇒ **红的是编译失败**(假红,违反硬约束 #13)。
  改成留一行 `_, _ = trigger, params` 的占位 ⇒ **可观测效果完全相同**,用例**真的**变红。

### P41-M7 —— 把错误路径的 trigger 写死成 `pool.TriggerTransient`

- **锚点命中次数 = 1**(`anchor [errmap.Map trigger] hits = 1`)
- **变红的用例**:`TestServerMapsUpstreamUnauthorized` / `TestServerMapsUpstreamRateLimited` /
  `TestServerMapsUpstreamForbidden` / `TestServerMapsUpstreamQuotaExhausted` /
  `TestServerMapsUpstreamContentPolicy` / `TestServerReleasesAccountOnEveryPath`(「上游失败」) /
  `TestServerEndToEndWithRealPool`
- **红因(真实输出)**:

```
    server_test.go:292: 归还的 trigger = transient,想要 unauthorized
    server_test.go:308: 归还的 trigger = transient,想要 rate_limited
    server_test.go:321: 归还的 trigger = transient,想要 forbidden
    server_test.go:334: 归还的 trigger = transient,想要 quota_exhausted
    server_test.go:348: 归还的 trigger = transient,想要 content_policy
    server_test.go:431: 归还的 trigger = transient,想要 unauthorized
    --- FAIL: TestServerReleasesAccountOnEveryPath/上游失败 (0.00s)
```

  ⇒ **按 brief 的要求写红因**:号**不会被误判死**(`TriggerTransient` 是「换号、账号无罪」),
  真正的后果是 —— **401 的号不再进 `need_refresh`(于是永远续不回来)**、
  **429 的号不再冷却(于是继续撞限流)**、策略拒绝不再被单独记账。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`
- ⚠️ 同样**保留 `errmap.Map` 的调用、只把取到的 trigger 丢掉** ⇒ `errmap` 导入仍被使用 ⇒ 红的是「触发对不上」。

### P41-M9 —— 把 `upstreamMessage` 改成直接返回 `err.Error()`

- **锚点命中次数 = 1**(`anchor [upstreamMessage body] hits = 1`)
- **变红的用例**:`TestServerNeverEchoesCredentials`(**两个**子用例红)
- **红因(真实输出)**:

```
    server_test.go:462: 响应体 里出现了凭据 "sup3rs3cret-proxy-pw";文本: {"error":{"message":"imgapi: set proxy: dial tcp 10.0.0.1:8080: proxy sup3rs3cret-proxy-pw@10.0.0.1:8080 token=sk-test-token-abcdef123456 mailbox=ops@example.invalid","type":"upstream_error","param":null,"code":null}}
    server_test.go:513: 响应体不该带原始错误文本;实际: {"error":{"message":"imgapi: token 无效 (HTTP 401): 上游说 token=*** 无效","type":"upstream_error","param":null,"code":null}}
    --- FAIL: TestServerNeverEchoesCredentials/上游错误 (0.00s)
    --- FAIL: TestServerNeverEchoesCredentials/上游_imgapi.Error (0.00s)
```

  ⇒ 对得上:**原始错误文本(含 token / 代理口令 / 邮箱)进了响应体**。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

### P41-M10 —— 把 `NewScheduler` 里「`MaxCandidates <= 0` ⇒ 填默认值」那段删掉

- **锚点命中次数 = 1**(`anchor [MaxCandidates <= 0 => default] hits = 1`)
- **变红的用例**:`TestNewSchedulerBoundsMaxCandidates`
- **红因(真实输出)**:

```
    server_test.go:633: 候选预算 = 0,想要 50(MaxCandidates <= 0 必须被落成有界值)
```

  ⇒ 对得上:`MaxCandidates` 变成**无界**(0 ⇒ 不限)⇒ 断言「有界」红。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`
- ⚠️ 该变异只碰 `scheduler.go`(本轮**没有**提交 `scheduler.go` 的改动 —— 跑完即还原,md5 已校验)。

### P41-M13 —— 把 `upstreamMessage` 里 `*imgapi.Error` 那条分支的 `return e.Message` 改成 `return err.Error()`

- **锚点命中次数 = 1**(`anchor [return e.Message] hits = 1`)
- **变红的用例**:`TestServerNeverEchoesCredentials`(子用例「上游 imgapi.Error」)
- **红因(真实输出)**:

```
    server_test.go:513: 响应体不该带原始错误文本;实际: {"error":{"message":"imgapi: token 无效 (HTTP 401): 上游说 token=*** 无效","type":"upstream_error","param":null,"code":null}}
    --- FAIL: TestServerNeverEchoesCredentials/上游_imgapi.Error (0.00s)
```

  ⇒ 对得上:响应体里出现**上游原文**(`imgapi.Error.Error()` 的整体形态)⇒
  L21「或已脱敏的 `imgapi.Error.Message`」那半句失守。
  ⚠️ 注意:`Message` **本身**仍在响应体里(它已脱敏)⇒ **光断言「出现 Message」抓不到这条变异**
  ⇒ 必须再断言「**不含** `imgapi: ` / `HTTP 401`」才抓得住 —— 这正是 T2.14 新子用例的第二、三条断言。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

### P41-M14 —— 把「客户端构造失败 ⇒ 500」改成 502

- **锚点命中次数 = 1**(`anchor [client build failure => 500] hits = 1`)
- **变红的用例**:`TestServerReleasesAccountOnEveryPath`(子用例「客户端构造失败」)/
  `TestServerNeverEchoesCredentials`(子用例「客户端构造失败」)
- **红因(真实输出)**:

```
    server_test.go:425: 状态码 = 502,想要 500;正文: {"error":{"message":"生图客户端构造失败","type":"upstream_error","param":null,"code":null}}
    server_test.go:478: 状态码 = 502,想要 500
    --- FAIL: TestServerReleasesAccountOnEveryPath/客户端构造失败 (0.00s)
    --- FAIL: TestServerNeverEchoesCredentials/客户端构造失败 (0.00s)
```

  ⇒ 对得上:状态码从 500 变成 502 ⇒ 上游**根本没被访问**却报「上游坏了」。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

### F4.1 变异小结

| 编号 | 锚点命中 | 变红的用例(条数) | 与 brief 预期一致? |
|---|---|---|---|
| P41-M6 | 1 | 10 | ✅(brief 预期 T2.13;实际**还**红 T2.2 / T2.7~T2.12 / T2.15 —— 那些用例同样断言「归还过」) |
| P41-M7 | 1 | 7 | ✅(brief 预期 T2.7~T2.11;实际**还**红 T2.13 / T2.15) |
| P41-M9 | 1 | 1(两个子用例) | ✅ |
| P41-M10 | 1 | 1 | ✅ |
| P41-M13 | 1 | 1 | ✅(**新增**,红的是 T2.14 的第三个子用例) |
| P41-M14 | 1 | 2(两个子用例) | ✅(**新增**,红的是 T2.13 的「客户端构造失败」子用例) |

## F5. build · vet · test 的真实输出

```
$ go build ./...
ok
$ go vet ./...
ok
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.647s
ok  	gptrgtry/internal/auth	0.378s
ok  	gptrgtry/internal/browserfp	0.677s
ok  	gptrgtry/internal/fingerprint	0.666s
ok  	gptrgtry/internal/gateway	0.441s
ok  	gptrgtry/internal/httpclient	0.817s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.476s
ok  	gptrgtry/internal/mailbox	1.863s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.668s
ok  	gptrgtry/internal/pool	4.700s
ok  	gptrgtry/internal/pool/authrefresh	0.237s
ok  	gptrgtry/internal/pool/errmap	0.613s
ok  	gptrgtry/internal/pool/imgquota	0.264s
ok  	gptrgtry/internal/pool/sqlite	2.896s
ok  	gptrgtry/internal/prooftoken	0.711s
ok  	gptrgtry/internal/proxy	0.248s
ok  	gptrgtry/internal/register	0.310s
ok  	gptrgtry/internal/sentinel	0.354s
ok  	gptrgtry/internal/so	0.499s
ok  	gptrgtry/internal/totp	0.481s
ok  	gptrgtry/internal/turnstile	0.729s
ok  	gptrgtry/internal/util	0.602s
```

`internal/gateway` 的逐条 PASS(T2.1~T2.17 + 两条补充,共 19 条):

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
--- PASS: TestServerEndToEndWithRealPool (0.10s)
--- PASS: TestNewSchedulerBoundsMaxCandidates (0.10s)
--- PASS: TestServerReleasesWithUncancelledContext (0.00s)
--- PASS: TestNewImgapiClientReusesPoolMapping (0.00s)
--- PASS: TestNewImgapiClientCarriesAccountProxy (0.00s)
ok  	gptrgtry/internal/gateway	0.433s
```

## F6. 索引版 gofmt 的真实输出

```
$ git add -- internal/gateway/server.go internal/gateway/server_test.go
$ git status --short
 M docs/orchestration/logs/2026-12-03.md      ← ⚠️ 协调方的日志文件,**不是**本实施者改的,未提交
M  internal/gateway/server.go
M  internal/gateway/server_test.go
$ git show :internal/gateway/server.go | gofmt -d
$ git show :internal/gateway/server_test.go | gofmt -d
(以上两处**无输出** = 索引干净)

$ git show :internal/gateway/server.go | md5sum
214fe13eb6fc4395334ce3fcb8324e19 *-          ← 与 pristine 副本一致
$ git show :internal/gateway/server_test.go | md5sum
ea0d82983f105b18d2f5a277133d81a0 *-          ← 与 pristine 副本一致
```

> ⚠️ **没有对全仓库跑 `gofmt -w`**;本轮**没有**改 `scheduler.go`,其索引内容与上一轮提交**逐字相同**。

## F7. 约束自查(本轮)

| # | 约束 | 怎么落的 |
|---|---|---|
| 1 | 本轮**只允许改两个文件** | 只改了 `internal/gateway/server.go` 与 `internal/gateway/server_test.go`;`scheduler.go` 没改(P41-M10 的临时改动已还原,md5 已校验) |
| 2 | `openai.go` / `openai_test.go` 一个字都不许改 | 未动 |
| 3 | `internal/pool/**` / `internal/imgapi/**` 不许动 | 未动(只**读**了 `imgapi` / `imgquota` 的既有行为) |
| 4 | 卡片状态字段不要改 | 未动 `docs/orchestration/tasks/P4-1.md` |
| 5 | 报告**追加**不许覆盖 | 本段是追加(上一轮 448 行一个字没删) |
| 6 | 测试函数名:T2.14 加**子用例**、不新开函数;新用例叫 `TestNewImgapiClientCarriesAccountProxy` | 照做(T2.17 名字逐字照抄 §五 的表) |
| 7 | 变异自证:六条、锚点命中 ≠ 1 立即中止、仓库外 pristine + `cp` + md5、**不用 `git checkout --`** | 六条全跑,锚点命中**全是 1**,还原后 md5 **全 OK**;脚本与副本在 `D:/tmp/p41-task2-fix1/`(跑完已删) |
| 8 | 提交用显式路径;**绝不 `git add -A`**;提交信息带 `Co-Authored-By` | `git add -- <显式路径>` + `git commit -F <msgfile> -- <显式路径>` |
| 9 | 完工前 build · vet · test 全绿 | §5 全绿 |
| 10 | 格式检查看索引 | §6(两处皆空) |
| 11 | 测试离线 / 不回显凭据 / 不许 `time.Sleep` | 未新增任何网络访问;新用例只碰**本地**的 `imgapi.New`(建代理拨号器**不发请求**);零 `time.Sleep`;零环境变量 |
| 12 | 临时探针用完即删、不提交 | 探针(`zz_tmp_probe_test.go`)跑完即删,仓库里只剩四个文件 |

## F8. 顾虑清单(**交给协调方裁**)

1. **P41-M13 的红因要求「比 Message 更严」的断言** —— 单靠「响应体出现已脱敏的 `Message`」**抓不住** P41-M13
   (因为 `err.Error()` 里也含 `Message`)。⇒ T2.14 的第三个子用例额外断言
   「响应体**不含** `imgapi: ` 与 `HTTP 401`」。
   ⚠️ 这两条断言是**针对 `imgapi.Error.Error()` 的拼装格式**的(「`imgapi: ` 前缀 + `(HTTP nnn)` 修饰」),
   若将来 `internal/imgapi` 改了 `Error()` 的拼装形状,这两条断言会**误报** ⇒
   建议将来由 `internal/imgapi` 那边改形状时**知会一下**(或者改判据为「不含 `(` + `HTTP` 的修饰」)。
2. **T2.17 依赖 `internal/imgapi` 的两条既有行为**:①`SetProxy` 失败时**静默回退直连并返回 nil**
   ⇒ 于是 `imgapi.New` 的「proxy not applied」核对分支才触发;②`redactProxy` 对**解析不了**的地址返回 `***`。
   若 `internal/imgapi` 将来改了这两条行为(比如改成直接报错、或改 `redactProxy` 的兜底),
   **T2.17 会红** —— 那时的红是「上游行为变了」,不是网关的 bug,但需要有人来看一眼。
3. **「取号失败」这条日志本轮改了写法(`%v` ⇒ `类型=%T`),但没有用例覆盖它** ——
   用例表里没有「Acquire 返回非 `ErrNoAvailableAccount` 的错误」这一条(取号失败 ⇒ 500)⇒
   本轮**没有**擅自新增用例(边界是「只做 I-1 / I-2 + 五条裁决」)⇒ 记在这里,留给协调方决定要不要补。
   同理,「归还账号失败」那条日志(带账号 id + 类型)也没有用例覆盖。
4. **`failureSummary` 带了状态码之后,5xx 与「不是 `imgapi.Error`」怎么区分** ——
   现在 5xx 记成 `unknown/500`,不是 `imgapi.Error` 记成 `unknown`(无状态码)。
   两者**仍能分开**(一个带 `/500`,一个不带)⇒ 符合裁决 3 的意图。
5. **上一轮的两条顾虑仍然有效**(见 §7):①多了一个导出符号 `NewImgapiClient`(本轮**保留**了它 ——
   评审的 I-2 正是冲着它来的,删掉它 T2.17 就没了 ⇒ **本轮明确保留**);
   ②T2.16 用了真 sqlite(刻意偏离「只有 T2.15 用真库」);③P41-M6 / M7 的等价写法;
   ④T2.11 的「状态回 fresh」断言在 T2.15;⑤`errmap.Map` 的 `else` 分支不可达。
6. **「客户端构造失败 ⇒ 500」与 P4-7 的边界** —— P4-7 要把上游错误拆成 400/429/403/502,
   **建客户端失败不在 P4-7 的范围内**(那是网关自己的错)⇒ 500 是稳定的语义。
   ⚠️ 但 P4-7 若把「上游错误」统一包一层,别把「建客户端失败」也裹进去(那会把它变成 502)。
7. **可观测性的损失已按协调方要求记进 §七·9**(日志只剩错误类型)——
   本实施者**没有**改 `docs/orchestration/tasks/P4-1.md`(边界:状态与账本由协调方统一改写)。

## F9. 提交清单(本轮)

| 文件 | 动作 |
|---|---|
| `internal/gateway/server.go` | 改(七个点,见 §F2) |
| `internal/gateway/server_test.go` | 改(T2.13 期望、T2.14 第三子用例、新增 T2.17) |
| `docs/orchestration/reports/P4-1-task2-report.md` | 追加本段(fix 轮 1) |

提交方式:`git add -- <三个显式路径>` + `git commit -F <msgfile> -- <三个显式路径>`;
**没有** `git add -A` / `git add .`;**没有 push**;**没有改 git 历史**;
**没有**提交 `docs/orchestration/logs/2026-12-03.md`(协调方的日志文件,不是本实施者改的)。

---

# fix 轮 2

> 本段**追加**在上一轮内容之后(前两轮一个字没删)。
> 依据:定向复审 `docs/orchestration/reports/P4-1-task2-rereview.md`(351 行)
> —— **I-1 / I-2 已关闭 ✅**,但裁决 **不通过**:还有 **1 条 Important**(`res == nil` 守卫零测试保护)
> + **4 条 Minor**(R-1 `failureSummary` 无断言 / R-2 三条日志的存在性与内容安全无保护 /
> R-3 T2.14 第三子用例的否定断言依赖 `internal/imgapi` 的 `Error()` 拼装形状 /
> R-4 T2.17 只**间接**证明代理被带上)。
> - 状态:**DONE**
> - 日期:2026-12-03
> - BASE = `df2cacc`(fix 轮 1 的提交)

## G1. 一句话总结

**纯测试侧**的一轮:补 **T2.18**(钉住 `res == nil` 守卫)、**T2.19**(直接断言 `failureSummary`)、
**T2.20**(三条日志「既存在又不回显秘密」);把 T2.14 第三子用例的两条**否定断言**换成
**逐字相等**判据(R-3);给 T2.17 补一条**直读**断言(生效的代理逐字等于账号的 `ProxyURL`)。
**`internal/gateway/server.go` 一个字都没改。**

## G2. 本轮改了什么

| 文件 | 动作 | 改了什么 |
|---|---|---|
| `internal/gateway/server_test.go` | 改 | ①T2.14 第三子用例:两条否定断言 ⇒ **逐字相等**②T2.17 加**直读**断言③新增 **T2.18**④新增 **T2.19**⑤新增 **T2.20**⑥import 加 `internal/httpclient/bogdanfinn` |
| `docs/orchestration/reports/P4-1-task2-report.md` | 追加 | 本段(fix 轮 2) |

> ⚠️ **`internal/gateway/server.go` 本轮一个字都没改**(`git status` 里它不在改动列表里;
> P41-M15 / P41-M16 / P41-M13 只是**临时**变异,跑完即用 pristine 副本 `cp` 还原 + md5 校验)。
> `openai.go` / `openai_test.go` / `scheduler.go` 同样未动。

## G3. 每条要求的对应落点(用例名 + 行号)

| 要求 | 落点 | 断言 |
|---|---|---|
| **【Important】`res == nil` 守卫要有测试保护** | **T2.18 `TestServerHandlesNilResultWithoutPanic`**(`server_test.go:832`) | 假客户端返回 `(nil, nil)` ⇒ **502**(`server_test.go:848`)+ `error.message` **逐字等于**固定文案「上游没有返回图片」(`server_test.go:855`)+ `Release` 被调 **1** 次(`server_test.go:858`);用例开头用 `defer` + `recover()` 把 panic 变成一条**干净的断言失败**(`server_test.go:835-839`) |
| **【R-3】T2.14 第三子用例换判据** | `TestServerNeverEchoesCredentials` 的「上游 imgapi.Error」子用例(`server_test.go:508-527`) | 解 JSON 出 `ErrorResponse` ⇒ 断言 `resp.Error.Message` **逐字等于** `safeMessage`(`server_test.go:521`)+ 保留 `assertNoSecrets`;**删掉**原来那两条依赖 imgapi 文案形状的否定断言 |
| **【R-1】`failureSummary` 的输出要有断言** | **T2.19 `TestFailureSummaryCarriesCategoryAndStatus`**(`server_test.go:868`) | 八种输入逐条断言:`unauthorized/401` / `rate_limited/429` / `forbidden/403` / `quota_exhausted/429` / `content_policy/400` / `unknown/500`(5xx 且 `Kind == nil`)/ `unauthorized`(`Status <= 0` ⇒ 只给分类)/ `unknown`(不是 `imgapi.Error`) |
| **【R-2】三条日志的存在性与内容安全** | **T2.20 `TestServerLogsEveryFailurePathWithoutSecrets`**(`server_test.go:901`) | 三个子用例:①假池 `Acquire` 返回带占位秘密的错误 ⇒ 日志含「取号失败」(`server_test.go:923`)、**不含**那个秘密、响应体也不含 ②假池 `Release` 返回带占位秘密的错误 ⇒ 日志含「归还账号失败」(`server_test.go:949`)、不含 ③工厂返回带占位秘密的错误 ⇒ 日志含「生图客户端构造失败」(`server_test.go:972`)、不含;**响应体同样不许含那三个秘密** |
| **【R-4】T2.17 加直读断言** | `TestNewImgapiClientCarriesAccountProxy`(`server_test.go:772`) | 用**有效**代理 `http://user:placeholder-pw@127.0.0.1:18080` 建客户端 ⇒ 类型断言成 `*imgapi.Client` ⇒ 再把 `c.HTTP` 断言成 `*bogdanfinn.TlsClient` ⇒ 断言 `GetProxy()` **逐字等于** `acc.ProxyURL`(`server_test.go:821`,含 user:password) |

### G3.1 T2.18 的写法要点

```go
func TestServerHandlesNilResultWithoutPanic(t *testing.T) {
	// ⚠️ **先把 panic 变成一条干净的断言失败** ——
	// 否则 panic 会冒出去,把**整个测试二进制**带崩(所有用例的结果都没了)。
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("handler panic: %v", r)
		}
	}()

	// ⚠️ result 与 err 都是 nil ⇒ Generate 返回 (nil, nil)。
	client := &fakeImageClient{}
	...
}
```

⇒ 变异后(P41-M15)红的是**这一条用例**、红因是「handler panic: …」这一行,
**不是**「用例超时」也不是「整个二进制崩了」(实测:**31 条 PASS + 1 条 FAIL**,见 §G4.1)。

## G4. 变异自证(**P41-M15 / P41-M16**,外加**复跑 P41-M13**)

> 流程:pristine 副本在**仓库外** `D:/tmp/p41-task2-fix2/pristine/`(用完即删),
> 脚本 `D:/tmp/p41-task2-fix2/mutate.py` 也在**仓库外**;
> 每条变异**先打印锚点命中次数**(≠ 1 立即中止)⇒ 改文件 ⇒ `go vet` ⇒ 跑测试 ⇒ `cp` 还原 ⇒ `md5sum -c` 校验。
> **全程没用 `git checkout --`;仓库里零临时文件。**
> ⚠️ 所有 `go test` 都**剥掉了 `OPENAI_*` 环境变量**(`env -u OPENAI_API_KEY …`)。

**pristine 基线 md5**(本轮):

```
214fe13eb6fc4395334ce3fcb8324e19 *server.go
03a314a4d164220badbfd64b74e2ac09 *scheduler.go
6f3a8fdb75ba3ca752ebe151840dde1d *server_test.go
```

### P41-M15 —— 把 `if res == nil || len(res.Images) == 0 {` 改成 `if len(res.Images) == 0 {`

- **锚点命中次数 = 1**(`anchor [res == nil guard] hits = 1`)
- **变红的用例**:`TestServerHandlesNilResultWithoutPanic`(**只有这一条**)
- **红因(真实输出)**:

```
=== RUN   TestServerHandlesNilResultWithoutPanic
    server_test.go:837: handler panic: runtime error: invalid memory address or nil pointer dereference
--- FAIL: TestServerHandlesNilResultWithoutPanic (0.00s)
```

  ⇒ 红因正是**handler panic**(nil 指针)—— 那个守卫要挡的故障形态。
  ⚠️ **不是编译失败**,**也不是**「用例超时」/「二进制崩了」:同一次运行里
  **31 条 PASS(含子用例)+ 1 条 FAIL**(`grep -c "^--- PASS" = 31`,`grep -c "^--- FAIL" = 1`)
  ⇒ panic 被用例里的 `recover()` 收住了。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

### P41-M16 —— 把 `failureSummary` 的 `fmt.Sprintf("%s/%d", category, e.Status)` 改成只返回 `category`

- **锚点命中次数 = 1**(`anchor [failureSummary status code] hits = 1`)
- **变红的用例**:`TestFailureSummaryCarriesCategoryAndStatus`(**只有这一条**)
- **红因(真实输出)**:

```
--- FAIL: TestFailureSummaryCarriesCategoryAndStatus (0.00s)
    server_test.go:886: failureSummary = "unauthorized",想要 "unauthorized/401"
    server_test.go:886: failureSummary = "rate_limited",想要 "rate_limited/429"
    server_test.go:886: failureSummary = "forbidden",想要 "forbidden/403"
    server_test.go:886: failureSummary = "quota_exhausted",想要 "quota_exhausted/429"
```

  ⇒ 实际输出少了 `/状态码` ⇒ 断言红。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

> ⚠️ **变异写法的一处修正(必须记下来)**:第一次跑这条时,新代码写的是裸的 `return category`
> ⇒ `fmt` 导入**没人用** ⇒ `go vet` 直接报 `"fmt" imported and not used`
> ⇒ **红的是编译失败,不是用例变红**(假红,违反硬约束 #13)。
> ⇒ 改成 `return fmt.Sprintf("%s", category)`(保持 `fmt` 被使用)后重跑,才得到上面这条**真红**。

### P41-M13(复跑)—— 把 `return e.Message` 改成 `return err.Error()`

- **锚点命中次数 = 1**(`anchor [return e.Message] hits = 1`)
- **变红的用例**:`TestServerNeverEchoesCredentials`(**只有「上游 imgapi.Error」那个子用例**)
- **红因(真实输出)**:

```
    server_test.go:521: error.message = "imgapi: token 无效 (HTTP 401): 上游说 token=*** 无效",想要逐字等于 "上游说 token=*** 无效"(不能是上游原文)
--- FAIL: TestServerNeverEchoesCredentials (0.00s)
```

  ⇒ **换判据之后 P41-M13 仍然变红** ⇒ R-3 的改法没有削弱覆盖。
  ⇒ 而且这条判据**不再依赖** `internal/imgapi` 的 `Error()` 拼装形状:
  即使 imgapi 改了前缀/状态码修饰(复审 §2.16 的「假绿」场景),
  只要网关下发的不再是 `e.Message` 本身,`resp.Error.Message != safeMessage` 就成立 ⇒ 仍会红。
- **还原后的 md5**:`server.go: OK` / `scheduler.go: OK` / `server_test.go: OK`

### G4.1 变异小结

| 编号 | 锚点命中 | 变红的用例 | 红因对得上? |
|---|---|---|---|
| P41-M15 | 1 | `TestServerHandlesNilResultWithoutPanic` | ✅「handler panic: runtime error: invalid memory address or nil pointer dereference」 |
| P41-M16 | 1 | `TestFailureSummaryCarriesCategoryAndStatus` | ✅「failureSummary = "unauthorized",想要 "unauthorized/401"」 |
| P41-M13(复跑) | 1 | `TestServerNeverEchoesCredentials/上游 imgapi.Error` | ✅「error.message = "imgapi: token 无效 (HTTP 401): …",想要逐字等于 "上游说 token=*** 无效"」 |

## G5. build · vet · test 的真实输出(剥掉 `OPENAI_*`)

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN -u OPENAI_PASSWORD \
      -u OPENAI_PROXY -u OPENAI_PROXY_USER -u OPENAI_PROXY_PASS -u OPENAI_PROXY_FILE \
      -u OPENAI_PROXY_API -u OPENAI_PROXY_API_TOKEN -u OPENAI_PROXY_STICKY -u OPENAI_PROXY_TOKEN \
      -u OPENAI_MAIL_PROXY -u OPENAI_TOTP_SECRET -u OPENAI_DEVICE_ID -u OPENAI_IMAGE_TOKEN \
      go build ./...
build ok
$ ... go vet ./...
vet ok
$ ... go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.544s
ok  	gptrgtry/internal/auth	0.288s
ok  	gptrgtry/internal/browserfp	0.650s
ok  	gptrgtry/internal/fingerprint	0.657s
ok  	gptrgtry/internal/gateway	0.354s
ok  	gptrgtry/internal/httpclient	0.767s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.399s
ok  	gptrgtry/internal/mailbox	1.528s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.612s
ok  	gptrgtry/internal/pool	4.685s
ok  	gptrgtry/internal/pool/authrefresh	0.194s
ok  	gptrgtry/internal/pool/errmap	0.684s
ok  	gptrgtry/internal/pool/imgquota	0.288s
ok  	gptrgtry/internal/pool/sqlite	2.933s
ok  	gptrgtry/internal/prooftoken	0.855s
ok  	gptrgtry/internal/proxy	0.321s
ok  	gptrgtry/internal/register	0.349s
ok  	gptrgtry/internal/sentinel	0.383s
ok  	gptrgtry/internal/so	0.577s
ok  	gptrgtry/internal/totp	0.536s
ok  	gptrgtry/internal/turnstile	0.796s
ok  	gptrgtry/internal/util	0.648s
```

`internal/gateway` 的**顶层用例 22 条**全绿(T2.1~T2.17 + T2.18/T2.19/T2.20 + 两条补充;含子用例共 32 条 PASS):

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
--- PASS: TestServerEndToEndWithRealPool (0.04s)
--- PASS: TestNewSchedulerBoundsMaxCandidates (0.04s)
--- PASS: TestServerReleasesWithUncancelledContext (0.00s)
--- PASS: TestNewImgapiClientReusesPoolMapping (0.00s)
--- PASS: TestNewImgapiClientCarriesAccountProxy (0.00s)
--- PASS: TestServerHandlesNilResultWithoutPanic (0.00s)
--- PASS: TestFailureSummaryCarriesCategoryAndStatus (0.00s)
--- PASS: TestServerLogsEveryFailurePathWithoutSecrets (0.00s)
ok  	gptrgtry/internal/gateway	0.433s
```

## G6. 索引版 gofmt 的真实输出

```
$ git add -- internal/gateway/server_test.go
$ git status --short
 M internal/gateway/server_test.go        ← **只有这一个文件**(server.go 一个字没改)
$ git show :internal/gateway/server_test.go | gofmt -d
(无输出 = 索引干净)
```

> ⚠️ **没有对全仓库跑 `gofmt -w`**;工作区里只对**本次改动的这一个文件**跑过一次 `gofmt -w`(仅对齐)。
> `server.go` / `scheduler.go` / `openai.go` / `openai_test.go` 的索引内容**一字未动**。

## G7. 遇到的意外

1. **P41-M16 的第一版写法造成「假红」** —— 裸 `return category` 让 `fmt` 导入没人用 ⇒
   `go vet` 报 `"fmt" imported and not used` ⇒ 红的是编译失败。
   ⇒ 改成 `fmt.Sprintf("%s", category)` 后重跑,得到真红(见 §G4)。**这一条记在这里,免得下轮再踩。**
2. **T2.14 第三子用例的「逐字相等」判据需要解 JSON** —— 原来那两条否定断言是纯字符串匹配;
   改成逐字相等后要解出 `ErrorResponse` ⇒ 用了**协议层已有的** `ErrorResponse` / `ErrorDetail`
   (不新增结构体、不动 `openai.go`)。
3. **T2.17 的直读断言要多绑一层内部实现**(`internal/httpclient/bogdanfinn`)——
   这是复审建议里的已知代价;`imgapi.Client.HTTP` 的静态类型是接口 `httpclient.AuroraHttpClient`,
   **接口里没有** `GetProxy()` ⇒ 必须先类型断言成 `*bogdanfinn.TlsClient` 才能调。
   ⇒ 代价:网关的测试从此多依赖一层内部实现(若 `internal/httpclient` 换实现,这条用例要跟着改)。

## G8. 顾虑清单

1. **T2.18 的 `recover()` 把 panic 变成 `t.Fatalf`** —— `t.Fatalf` 在 `defer` 里调用会
   `runtime.Goexit`,**该用例后续的断言不会执行**(这是**故意的**:panic 之后状态不可信)。
   ⇒ 代价:变异(P41-M15)下这条用例只报「handler panic」这一条红因,不再报状态码/文案那几条。
   若评审希望「panic 之后仍继续断言其它维度」,需要改成 `t.Errorf` + `return` 的写法 ——
   本实施者选了协调方给的写法(`t.Fatalf`),因为它更接近「这条用例整体失败」。
2. **T2.20 的三条日志断言用的是 `strings.Contains`** —— 断言的是**消息片段**
   (`取号失败` / `归还账号失败` / `生图客户端构造失败`)。
   ⇒ 若将来日志文案改了措辞(比如「取号失败」改成「取号出错」),这三条会**误报**;
   换来的好处是:文案里**多出来的任何原始错误文本**都会被抓到(这才是这条用例的本意)。
3. **T2.20 的「归还账号失败」子用例断言响应是 200** —— 因为生图本身成功、只是**归还**失败
   ⇒ 网关的响应**不受归还失败影响**(账号挂着,到期由回收器收回来)。
   这是当前实现的语义;若将来改成「归还失败也报错」,这条用例要跟着改。
4. **T2.17 多绑一层 `internal/httpclient/bogdanfinn`**(复审建议里的已知代价)——
   换实现时这条用例要改;但换来的是「生效的代理逐字等于账号的 `ProxyURL`」这条**直接**断言。
5. **上一轮/更早的顾虑仍然有效**:`NewImgapiClient` 这个导出符号(复审 §4 注 2 认为**该补进卡片 §八 的 Produces 清单**,
   本实施者**没有**改卡片 —— 那是协调方的活);T2.16 用真 sqlite;P41-M6 / M7 的等价写法;
   `errmap.Map` 的 `else` 分支不可达;`imgapi.Error.Message` 被当作「已脱敏」直接下发(L21 明确允许)。
6. **本轮没有动 `server.go`** ⇒ 复审的 Important(`res == nil` 守卫)由**新增的用例**关闭,
   实现侧一行没改 ⇒ 守卫本身仍是上一轮 fix 轮 1 加的那一行。

## G9. 提交清单(本轮)

| 文件 | 动作 |
|---|---|
| `internal/gateway/server_test.go` | 改(T2.14 判据、T2.17 直读断言、新增 T2.18 / T2.19 / T2.20) |
| `docs/orchestration/reports/P4-1-task2-report.md` | 追加本段(fix 轮 2) |

提交方式:`git add -- <两个显式路径>` + `git commit -F <msgfile> -- <两个显式路径>`;
**没有** `git add -A` / `git add .`;**没有 push**;**没有改 git 历史**;
**没有改** `docs/orchestration/` 下的任何其它文件(**报告除外**);
**没有改**卡片的任何状态字段;**没有**提交 `internal/gateway/server.go`(本轮没改它)。


