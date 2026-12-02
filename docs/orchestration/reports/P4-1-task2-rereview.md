# P4-1 Task 2 定向复审（fix 轮 1）

- **复审对象**：fix 轮 1 的**那一小段**（BASE `c985d35` → HEAD `df2cacc`），**不重审整个 Task 2**。
- **复审包**：`.superpowers/sdd/2026-12-03-p4-1-gateway-images-generations/review-task2-fix1.diff`
  —— 复审**独立核对**过：它与 `git diff c985d35 df2cacc -- internal/gateway/` **逐字节相同**（归一化行尾后 `diff` 无输出），
  且 `git show --stat df2cacc` 显示该提交**只动了** `internal/gateway/server.go`、`internal/gateway/server_test.go` 与本报告的上一版
  ⇒ **复审包没有漏、也没有多**。
- **工作目录**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **复审方式**：**读真实代码 + 自己动手重跑**（不信报告，信命令）。
  把 `git archive df2cacc` 抽到**仓库外**的 `D:/tmp/p41-rereview/`（12 份副本），
  在副本上施加变异、**锚点先打印命中次数（≠1 立即中止）**、还原用 **pristine 副本 `cp` 回去 + md5 校验**、
  **全程没用 `git checkout --`**；**没有改动工作区里的 `internal/gateway/`**；临时副本与探针脚本**已删除、不提交**。
  另做了：索引版 `gofmt -d`、全仓 `build/vet/test`、新增行的**凭据扫描**与**标点口径扫描**、
  以及**四组一次性探针**（`(nil, nil)` 客户端 / 取号失败日志 / 归还失败日志 / `failureSummary` 摘要 / 生效代理直读）。

> ⚠️ **本报告里的凭据占位值**：实施者的测试里用的是 `sup3rs3cret-proxy-pw` / `sk-test-token-abcdef123456` / `ops@example.invalid`。
> 本报告引用红因输出时**统一抹成** `<placeholder-proxy-pw>` / `<placeholder-token>` / `<placeholder-mail>`；
> 全文**没有任何真实邮箱、密码、token、TOTP 密钥或代理口令**。

---

## §0 结论

| 项 | 结论 |
|---|---|
| **总裁决** | ❌ **不通过** —— 还有 **1 条 Important**（M-d 的覆盖缺口）未关闭。 |
| **I-1**（`upstreamMessage` 的 `*imgapi.Error` 分支要有测试保护） | ✅ **关闭** —— 双向都真红（§2·1/§2·2），红因逐字对得上。 |
| **I-2**（`NewImgapiClient` 必须把账号的 `ProxyURL` 带进客户端） | ✅ **关闭** —— 两种丢代理的写法都真红（§2·3/§2·4），且复审用**真客户端**直读出「生效代理 == 账号的 `ProxyURL`」（§2·13）。 |
| **发现计数** | **0 Critical / 1 Important / 4 Minor**（§3）。 |

**定级尺子**（本报告贯穿使用，写在前面以便复核）：

> **覆盖缺口的定级按「缺口一旦被利用会造成什么」分档** ——
> - 会造成**错误行为**（panic / 状态错乱 / 客户端拿到错误结果）或**漏凭据** ⇒ **Important**；
> - 只造成**可观测性退化**（日志少几个字段 / 少一行日志）⇒ **Minor**。

---

## §1 逐条核对表

| 编号 | 声称 | 我的验证方法 | 实际结果 | 裁决 |
|---|---|---|---|---|
| **I-1** | `upstreamMessage` 的 `*imgapi.Error` 分支**有测试保护**（T2.14 第三个子用例：响应体**出现**已脱敏的 `Message`，且**不含** `imgapi: ` 与 `HTTP 401`） | ① 副本里把 `return e.Message` 改成 `return err.Error()`；② 副本里把**整条** `*imgapi.Error` 分支删掉（永远返回固定文案）⇒ 两条都必须**红**，且红因要能对上 | ① **红**（只有 `TestServerNeverEchoesCredentials/上游 imgapi.Error` 红），红因 = `server_test.go:513 响应体不该带原始错误文本;实际: {"error":{"message":"imgapi: token 无效 (HTTP 401): 上游说 token=*** 无效",…}}`；② **红**（同一条子用例），红因 = `server_test.go:508 响应体应出现已脱敏的 Message "上游说 token=*** 无效";实际: {"error":{"message":"上游请求失败",…}}`。**两次都不是编译失败**（其余 28 条 PASS） | ✅ **关闭** |
| **I-2** | `NewImgapiClient` 现在把账号的 `ProxyURL` 带进了客户端（新增 T2.17） | ① 副本里让 `NewImgapiClient` **丢掉** `acc.ProxyURL`；② 副本里让 `NewImgapiClient` **自己拼一份映射**（`imgapi.New(imgapi.Config{…})` 不带 `Proxy`）⇒ 两条都必须**红** | ① **红**：`--- FAIL: TestNewImgapiClientCarriesAccountProxy`，红因 `server_test.go:781 非法代理应该让建客户端失败`；② **红**：同一条、同一个红因（第二次跑之前先把 `imgquota` 导入保持被使用，避免「编译失败」这种假红，见 §5）。**另外**用真客户端直读复核：生效代理逐字等于账号的 `ProxyURL`（§2·13） | ✅ **关闭**（但手法的强度有缺口，见 **R-4**） |
| **M-a** | 三条日志（取号失败 / 归还账号失败 / 客户端构造失败）**不再回显原始错误**，只记 `%T` + 账号 id（L21） | 逐行核对 `internal/gateway/` 里**全部**日志调用与**全部** `writeError` 调用；再在副本里把三条日志**逐条**改回 `%v` 跑测试 | 代码层面：`internal/gateway` 里**一共只有 4 处**日志（`取号失败` / `归还账号失败` / `生图客户端构造失败` / `生图失败`），全部只输出 `%T`、账号 id 与 `failureSummary(err)`；`handleImages` 里**没有别的日志**。响应体侧：除固定文案外，只有 `upstreamMessage(err)` 会带 `imgapi.Error.Message`（**已脱敏**，L21 明确允许）。变异复跑：「构造失败」那条改回 `%v` ⇒ **红**（`日志 里出现了凭据 "<placeholder-proxy-pw>"`，保护到位）；「取号失败」「归还账号失败」两条改回 `%v` ⇒ **全绿**（**无保护**） | ✅ **代码已关闭**；⚠️ 两条日志的**覆盖缺口**见 §3·R-2 与 §4 注 1 |
| **M-b** | `failureSummary` 改成 `分类/状态码` | 读代码 + 探针直接调用 `failureSummary`（8 种输入）+ 变异（把状态码去掉） | 探针实测：`unauthorized/401`、`rate_limited/429`、`forbidden/403`、`quota_exhausted/429`、`content_policy/400`、`unknown/500`（5xx 且 `Kind==nil`）、`unauthorized`（`Status<=0` ⇒ 只给分类）、`unknown`（不是 `imgapi.Error`）⇒ **5 种分类 + 状态码 + `e.Status<=0` 的分支全部正确**，且 5xx 与「不是 `imgapi.Error`」**可区分**（一个带 `/500`，一个不带）。⚠️ 但把状态码去掉 ⇒ **全绿**（**无任何用例保护**） | ✅ **代码已关闭**；⚠️ 覆盖缺口见 §3·R-1 |
| **M-c** | 「客户端构造失败」⇒ **500 / `internal_error`**（L12 优先于参考实现的 502） | 读代码 + 核对**测试期望** + grep 全包确认没有别处还按 502 走 + 复跑 P41-M14 | 代码：`server.go:161` = `writeError(w, http.StatusInternalServerError, "internal_error", "生图客户端构造失败")`；测试：`server_test.go:406`（T2.13「客户端构造失败」⇒ 500）与 `server_test.go:477`（T2.14「客户端构造失败」⇒ 500）**一致**；全包 `StatusBadGateway` 只剩**上游失败**与**上游没给图**两处 ⇒ **没有别处**按 502 走。P41-M14 复跑 ⇒ **红**，红因 `server_test.go:425 状态码 = 502,想要 500` | ✅ **关闭** |
| **M-d** | 补了 `res == nil` 守卫（`ImageClient` 返回 `(nil, nil)` 不再 panic） | 守卫在位性（读代码）+ **自己验一次**：副本里加一条一次性探针，让假客户端返回 `(nil, nil)`；再把守卫删掉看 panic | 守卫在位：`server.go:178` = `if res == nil \|\| len(res.Images) == 0`。探针（守卫在位）⇒ **502** + `{"error":{"message":"上游没有返回图片",…}}`，**不 panic**，且 `Release` 仍被调 1 次。把守卫删掉 ⇒ **panic: runtime error: invalid memory address or nil pointer dereference**（栈顶 `gateway.(*Server).handleImages` `server.go:178`）⇒ 证明守卫**有意义**。⚠️ 但**把守卫删掉后整包仍然全绿** ⇒ **没有任何用例咬住它** | ✅ **代码已关闭**；❌ **覆盖缺口 = Important**，见 §3·**I-1**（本报告里唯一的 Important） |
| **M-e** | 「客户端构造失败」这条路径补了一条**安全**日志 | 读日志内容 + 变异（改回 `%v` / 整条删掉） | 日志在位：`server.go:160` = `s.logf("生图客户端构造失败: id=%d 类型=%T", lease.Account.ID, err)` ⇒ **不含原始错误文本**，只含账号 id 与错误类型。改回 `%v` ⇒ **红**（`日志 里出现了凭据 "<placeholder-proxy-pw>"`）⇒ **内容安全有保护**。整条删掉 ⇒ **全绿** ⇒ **存在性无保护** | ✅ **代码已关闭**；⚠️ 存在性缺口见 §3·R-2 |
| **P41-M13** | `return e.Message` ⇒ `return err.Error()`，T2.14 红 | 副本里重跑，锚点命中计数先打印 | 锚点命中 = **1**；**红**：`--- FAIL: TestServerNeverEchoesCredentials/上游 imgapi.Error`（其余 28 条 PASS，**不是编译失败**）；红因 `server_test.go:513 响应体不该带原始错误文本;实际: {"error":{"message":"imgapi: token 无效 (HTTP 401): 上游说 token=*** 无效",…}}` ⇒ **与实施者报告 §F4 的红因逐字一致** | ✅ **属实**，红因对得上 |
| **P41-M14** | 「客户端构造失败」500 ⇒ 502，T2.13 红 | 副本里重跑 | 锚点命中 = **1**；**红**（**两个**子用例）：`TestServerReleasesAccountOnEveryPath/客户端构造失败`（`server_test.go:425 状态码 = 502,想要 500`）与 `TestServerNeverEchoesCredentials/客户端构造失败`（`server_test.go:478 状态码 = 502,想要 500`）⇒ **与实施者报告 §F4 的红因逐字一致**（报告写的是「2 条」也对） | ✅ **属实**，红因对得上 |

---

## §2 变异自证的复跑证据（**复审自己跑出来的**）

### 2.0 前置：pristine 基线（**未变异**必须绿，否则结论无意义）

```
$ git archive df2cacc | tar -x -C D:/tmp/p41-rereview/base
$ cd D:/tmp/p41-rereview/base && go build ./...            → OK
$ go vet ./internal/gateway/...                             → 无输出
$ go test ./internal/gateway/... -count=1                   → ok  gptrgtry/internal/gateway  0.341s
$ go test ./... -count=1                                    → 22 个包 ok + 2 个 [no test files],全绿
```

> ⚠️ 所有 `go test` 都**剥掉了 `OPENAI_*` 环境变量**（`env -u OPENAI_API_KEY …`），
> 避免测试继承运营侧的凭据去换 token。**全部离线**（`net/http/httptest`），未访问任何真实域名。

### 2.1 I-1 方向①（= P41-M13）：`return e.Message` ⇒ `return err.Error()`

```
anchor hit count: 1
=== P41-M13: exit=1  FAIL=2 PASS=28 ===
    --- FAIL: TestServerNeverEchoesCredentials/上游_imgapi.Error
    > server_test.go:513: 响应体不该带原始错误文本;实际: {"error":{"message":"imgapi: token 无效 (HTTP 401): 上游说 token=*** 无效","type":"upstream_error","param":null,"code":null}}
```
⇒ **红的只有 T2.14 的第三个子用例**；红因正是「响应体带上了上游原文」。

### 2.2 I-1 方向②：把**整条** `*imgapi.Error` 分支删掉（永远返回固定文案）

```
anchor hit count: 1
=== I-1 反向:删掉整条 *imgapi.Error 分支: exit=1  FAIL=2 PASS=28 ===
    --- FAIL: TestServerNeverEchoesCredentials/上游_imgapi.Error
    > server_test.go:508: 响应体应出现已脱敏的 Message "上游说 token=*** 无效";实际: {"error":{"message":"上游请求失败","type":"upstream_error","param":null,"code":null}}
```
⇒ 红因是「**响应体里没有那条已脱敏的 Message**」，**不是**别的 ⇒ 与要求的红因对得上。

### 2.3 I-2 方向①：`NewImgapiClient` 丢掉 `acc.ProxyURL`

```
anchor hit count: 1
=== I-2:NewImgapiClient 丢掉 acc.ProxyURL: exit=1  FAIL=1 PASS=28 ===
    --- FAIL: TestNewImgapiClientCarriesAccountProxy
    > server_test.go:781: 非法代理应该让建客户端失败
```

### 2.4 I-2 方向②：`NewImgapiClient` 自己拼一份映射（`imgapi.New` 不带 `Proxy`）

```
anchor hit count: 1
=== I-2:NewImgapiClient 自己拼映射(不带 Proxy): exit=1  FAIL=1 PASS=28 ===
    --- FAIL: TestNewImgapiClientCarriesAccountProxy
    > server_test.go:781: 非法代理应该让建客户端失败
```
> ⚠️ 第一次跑这条时红的是**编译失败**（`imgquota` 导入没人用）⇒ **假红**。
> 复审把 `_ = imgquota.NewClient` 补进去（保持导入被使用）后重跑，**才得到上面这条真红**。
> ⇒ **这条也是「锚点命中 1 但红因不对」的典型**。
> ⚠️ 卡片 §六 的变异表里**只有 P41-M13（单向）**，**没有**「整条分支删掉」这条反向变异 ⇒
> 实施者报告 §F4 列的六条变异里自然也没有它 ⇒ **本报告把它补上**（它正是 I-1 的「双向」要求）。

### 2.5 P41-M14：客户端构造失败 500 ⇒ 502

```
anchor hit count: 1
=== P41-M14: exit=1  FAIL=4 PASS=27 ===
    --- FAIL: TestServerReleasesAccountOnEveryPath/客户端构造失败
    --- FAIL: TestServerNeverEchoesCredentials/客户端构造失败
    > server_test.go:425: 状态码 = 502,想要 500;正文: {"error":{"message":"生图客户端构造失败","type":"upstream_error","param":null,"code":null}}
    > server_test.go:478: 状态码 = 502,想要 500
```

### 2.6 M-a 反向：构造失败的日志改回 `err=%v`

```
anchor hit count: 1
=== exit=1  FAIL=2 PASS=28 ===
    --- FAIL: TestServerNeverEchoesCredentials/客户端构造失败
    > server_test.go:481: 日志 里出现了凭据 "<placeholder-proxy-pw>";文本: 生图客户端构造失败: id=7 err=imgapi: set proxy: http://user:<placeholder-proxy-pw>@10.0.0.1:8080
```
⇒ **M-a 的这一条有测试保护**。

### 2.7 M-a 反向：取号失败的日志改回 `%v` ⇒ **全绿**

```
anchor hit count: 1
=== exit=0  FAIL=0 PASS=29 ===
```
⇒ **无保护**（协调方已声明的已知项，本复审不重复计数，见 §4 注 1）。

### 2.8 M-a 反向：归还失败的日志改回 `%v` ⇒ **全绿**

```
anchor hit count: 1
=== exit=0  FAIL=0 PASS=29 ===
```
⇒ **无保护**。

### 2.9 M-e 反向：把「客户端构造失败」那条安全日志**整条删掉** ⇒ **全绿**

```
anchor hit count: 1
=== exit=0  FAIL=0 PASS=30 ===
```
⇒ 日志的**存在性**无保护（内容安全有保护，见 §2.6）。

### 2.10 M-b 反向：把 `failureSummary` 的状态码去掉 ⇒ **全绿**

```
anchor hit count: 1
=== exit=0  FAIL=0 PASS=29 ===
```
⇒ **M-b 没有任何用例保护**。

### 2.11 M-d 反向：把 `res == nil` 守卫去掉 ⇒ **全绿**

```
anchor hit count: 1
=== exit=0  FAIL=0 PASS=29 ===
```
⇒ **M-d 没有任何用例保护**（但守卫**确实有意义**，见 §2.12）。

### 2.12 M-d 的正向证据：`(nil, nil)` 客户端 ⇒ **502 而不是 panic**

**守卫在位**（pristine 副本 + 一次性探针）：

```
=== RUN   TestZZProbeNilResult
    状态码 = 502,正文: {"error":{"message":"上游没有返回图片","type":"upstream_error","param":null,"code":null}}
--- PASS: TestZZProbeNilResult
```
（探针同时断言 `Release` 被调 1 次 ⇒ 账号照样归还。）

**守卫被去掉**（同一份探针）：

```
--- FAIL: TestZZProbeNilResult
panic: runtime error: invalid memory address or nil pointer dereference [recovered, repanicked]
[signal 0xc0000005 code=0x0 addr=0x18 ...]
gptrgtry/internal/gateway.(*Server).handleImages(...)
	D:/tmp/p41-rereview/m_resnil/internal/gateway/server.go:178 +0x8f2
```
⇒ 守卫**真的在挡一次 panic**；只是**没有用例在挡它被删掉**。

### 2.13 I-2 的正向证据：**生效**的代理逐字等于账号的 `ProxyURL`

（一次性探针：用**真** `imgquota.NewClient` + 真 `imgapi.New` 建客户端，直接读 HTTP 客户端的代理）

```
生效的代理 = "http://user:placeholder-pw@127.0.0.1:18080"（账号的 = "http://user:placeholder-pw@127.0.0.1:18080"）
--- PASS
```
⇒ 与协调方探针 B 的结论一致：**代理没被丢、口令也没漏**。

### 2.14 M-a 的正向证据：两条「无保护」日志的**实际输出**（探针）

```
取号失败: 类型=*errors.errorString                ← 响应 500 + {"error":{"message":"网关内部错误",…}}
归还账号失败: id=7 类型=*errors.errorString        ← 响应 200（成功路径，只记了归还失败）
```
⇒ 两条日志**确实**不再回显原始错误文本（即使池返回带秘密的错误）。

### 2.15 M-b 的正向证据：`failureSummary` 的 8 种输入（探针）

```
unauthorized      => "unauthorized/401"
rate_limited      => "rate_limited/429"
forbidden         => "forbidden/403"
quota_exhausted   => "quota_exhausted/429"
content_policy    => "content_policy/400"
5xx(Kind==nil)    => "unknown/500"
Status<=0         => "unauthorized"
不是 imgapi.Error => "unknown"
```
⇒ 5 种分类 + 状态码 + `e.Status<=0` 的分支**全部正确**。

### 2.16 R-3 的证据：若 `internal/imgapi` 改了 `Error()` 的**拼装形状**，P41-M13 会变成**假绿**

在副本里把 `imgapi.Error.Error()` 改成「去掉 `imgapi: ` 前缀」+「`(HTTP nnn)` ⇒ `(nnn)`」，
**再叠加 P41-M13 变异**：

```
imgapi.Error() 形状已改（去 imgapi: 前缀 + (HTTP nnn)→(nnn)）
P41-M13 已叠加
--- PASS: TestServerNeverEchoesCredentials            ← 全绿!!
    --- PASS: TestServerNeverEchoesCredentials/上游错误
    --- PASS: TestServerNeverEchoesCredentials/客户端构造失败
    --- PASS: TestServerNeverEchoesCredentials/上游_imgapi.Error
```
此时响应体实际是：

```
{"error":{"message":"token 无效 (401): 上游说 token=*** 无效","type":"upstream_error","param":null,"code":null}}
```
⇒ **响应体已经被上游原文污染了，用例却全绿** ⇒ T2.14 第三子用例的判据**依赖 `imgapi.Error.Error()` 的文案形状**。
⇒ 而**更强、且与 imgapi 文案无关**的判据（解 JSON 后断言 `error.message` **逐字等于**那条已脱敏的 `Message`）**抓得住**
（同一份副本里实测：`error.message` = `"token 无效 (401): 上游说 token=*** 无效"` ⇒ **≠** `safeMessage` ⇒ 会红）。

### 2.17 其余硬性约束的复核

| 约束 | 结论 | 复核方式 |
|---|---|---|
| 测试全部离线、不访问真实域名 | ✅ | 复审的每一次 `go test` 都在**仓库外的副本**里跑，并剥掉 `OPENAI_*`；新增行扫描 `chatgpt.com / auth.openai.com / openai.com` **零命中** |
| 真实凭据只走 env/CLI；代码·测试·文档里不许出现真凭据 | ✅ | 新增 107 行里只有 `const badProxy = "http://user:placeholder-pw@%zz"` 一处命中凭据形状的扫描 ⇒ **占位值** |
| **索引版** `gofmt -d`（`core.autocrlf=true`） | ✅ | `git show :internal/gateway/server.go \| gofmt -d` 与 `server_test.go` **零输出**（**没有**对全仓库跑 `gofmt -w`） |
| 标点口径（句号全角 `。`，逗号/冒号/分号/括号半角） | ✅ | 对 fix 的**全部新增行**扫描：全角 `，：；（）、！？` **零命中**；中文后跟半角 `.`/`!`/`?` **零命中** |
| 403 阈值只能来自 `pool.ForbiddenPolicy`（网关里不许有第二个字面量 3） | ✅ | `internal/gateway` 里 `Threshold` 只出现在 T2.16 用的**策略对象**上；字面量 `3` 的命中全是无关内容（注释、模型名、测试数据） |
| `SchedulerOptions.MaxCandidates` 必须有界 | ✅ | `scheduler.go` 未被本轮改动；`DefaultMaxCandidates = 50` + `<= 0 ⇒ 填默认值` 仍在位 |
| 状态码口径（L12） | ✅ | 400 / 404 / 405 / 503 / 502 / 500 逐条核对（§1·M-c），**客户端构造失败 = 500** |
| 账号无论成败都归还、只归还一次 | ✅ | 本轮未动 `defer` + `context.WithoutCancel`；§2.12 的探针额外确认 `(nil,nil)` 路径也归还了 1 次 |
| 提交信息带 `Co-Authored-By` | ✅ | `git log -1 --format=%B df2cacc` 末尾有该行 |
| 本复审没改卡片状态字段、没提交 | ✅ | `docs/orchestration/tasks/P4-1.md` 未被本复审触碰；**本复审一个 commit 都没做**（§5） |

---

## §3 发现

> **0 Critical / 1 Important / 4 Minor。**

### Critical

**无。**

### Important

| 编号 | 位置 | 为什么是问题 | 具体失败场景 | 建议改法 |
|---|---|---|---|---|
| **I-1** | `internal/gateway/server.go:178`（`if res == nil \|\| len(res.Images) == 0 {`）—— fix 轮 1 新增的 `res == nil` 守卫 | 守卫**在位**且**真的挡得住一次 panic**（§2.12），但**没有任何用例咬住它**：把 `res == nil \|\|` 删掉 ⇒ **整包仍然全绿**（§2.11）。这与 I-1 / I-2 是**同一个物种**的问题——「本轮声称关掉的东西没有变异保护」。按本报告 §0 的尺子，这个缺口的**后果是错误行为（panic）而不是可观测性退化**，故定 Important。 | 将来有人把 `res == nil \|\| len(res.Images) == 0` 简化成 `len(res.Images) == 0`（这在重构时非常自然），**29 条用例照样全绿** ⇒ 合入。届时一旦有 `ImageClient` 实现返回 `(nil, nil)`（例如将来新写的包装实现），`handleImages` 会 **panic**：`net/http` 会吞掉这个 panic 并**掐断连接**（客户端拿不到任何 HTTP 响应，而不是干净的 502），日志里只有一条 stack trace。账号倒还是会归还（panic 会展开 `defer`），所以**不漏号**，但客户端侧是「连接被重置」这种极难排查的故障。 | 在 `server_test.go` 里补一条**钉住行为**的用例（放在 T2.13 的「上游没给图」旁边即可）：让假客户端返回 `(nil, nil)` ⇒ 断言 **502** + 正文是固定文案「上游没有返回图片」+ `Release` 被调 **1** 次。复审已实测这条断言可行（§2.12 的探针就是这么写的，跑完即删）。若不想加新函数，也可以在 T2.13 的用例表里加一个 `wantStatus: 502` 的子用例。 |

### Minor

| 编号 | 位置 | 为什么是问题 | 具体失败场景 | 建议改法 |
|---|---|---|---|---|
| **R-1** | `internal/gateway/server.go:206-229`（`failureSummary`） | 本轮按裁决 3 把它改成「`分类/状态码`」，但**没有任何用例断言它的输出**（`failureSummary` 在测试里**一次都没被调用**）。把状态码去掉 ⇒ **全绿**（§2.10）。按尺子这是**可观测性退化**（日志少一个字段），故定 Minor。 | 将来有人「顺手清理」这段 `if e.Status <= 0 {…} / fmt.Sprintf` ⇒ 日志从 `unauthorized/401` 退化成 `unauthorized` ⇒ 运营侧再也分不出「401」和「5xx(Kind==nil)」的差别（L21 要求日志带状态码正是为了这个）⇒ **没有任何测试会报警**。 | 加一条**直接**断言 `failureSummary` 的小用例（它是不导出的，包内测试可以直接调），至少覆盖：`unauthorized/401`、`unknown/500`（`Kind==nil`）、`Status<=0` ⇒ 只给分类、**不是** `imgapi.Error` ⇒ `unknown`。复审已实测这 8 种输入的当前输出（§2.15），照抄即可。 |
| **R-2** | `internal/gateway/server.go:136`（`取号失败: 类型=%T`）、`:150`（`归还账号失败: id=%d 类型=%T`）、`:160`（`生图客户端构造失败: id=%d 类型=%T`） | 三条日志的**内容安全**只有「构造失败」那条被用例咬住（§2.6 红）；「取号失败」「归还账号失败」两条**改回 `%v` 也全绿**（§2.7 / §2.8）；而且**没有任何用例断言这三条日志存在**（「构造失败」那条整条删掉也全绿，§2.9）。按尺子属**可观测性退化** ⇒ Minor。（其中「取号失败」那条若被利用会回显池的原始错误 ⇒ 可能带凭据 ⇒ 按尺子够得上 Important，但它是**协调方已声明的已知项**，本复审不重复计数，见 §4 注 1。） | 运营侧遇到「取号失败」时，日志里只有 `取号失败: 类型=*errors.errorString` ⇒ **看不出原因**（本卡明说池/sqlite 的错误文本是否带凭据判不了 ⇒ 无法证伪就不放行 ⇒ 这条是**有意**的取舍）⇒ 但连「有没有这条日志」都没有用例保证 ⇒ 将来一次重构就能把它删掉，且没人知道。 | 若下一轮愿意补，建议**一条**用例同时覆盖三条：让假池 `Acquire` 返回带秘密的错误、让假池 `Release` 返回带秘密的错误、让工厂返回带秘密的错误 ⇒ 断言**响应体与日志里都没有那些秘密**，且断言日志里**出现了**这三条消息（用 `strings.Contains(log, "取号失败")` 之类）。复审已实测这条日志的当前输出形态（§2.14）。 |
| **R-3** | `internal/gateway/server_test.go:504-517`（T2.14 第三个子用例的两条否定断言：「不含 `imgapi: `」「不含 `HTTP 401`」） | 这两条判据**依赖 `internal/imgapi` 的 `Error()` 拼装形状**（当前是 `Kind.Error()`（带 `imgapi: ` 前缀）+ ` (HTTP %d)`）。实施者 §F8 顾虑 1 已自陈这一点，但**没给出更强判据**。复审**实测**：若 imgapi 改了形状（去前缀 + `(401)`），**P41-M13 会变成假绿**（§2.16）—— 响应体已经被上游原文污染，用例却全绿。 | `internal/imgapi` 某次重构把 `Error()` 改成 `token 无效 (401): …`（去掉 `imgapi: ` 前缀）⇒ 同一时刻网关侧有人把 `return e.Message` 改回 `return err.Error()` ⇒ **两条否定断言全部落空** ⇒ 上游原文（含 `imgapi` 侧漏网的任何内容）直接进响应体，而**CI 全绿**。 | 把两条否定断言换成**逐字相等**断言：解 JSON 出 `ErrorResponse`，断言 `resp.Error.Message == safeMessage`（外加保留 `assertNoSecrets`）。复审已在同一份副本里实测这条判据**抓得住**该变异（§2.16 末）。这样判据只依赖「网关下发的是 `e.Message` 本身」这一条**语义**，不再依赖 imgapi 的文案。 |
| **R-4** | `internal/gateway/server_test.go:767-796`（T2.17 `TestNewImgapiClientCarriesAccountProxy`） | T2.17 的手法是「非法代理 ⇒ 报错提到 proxy ⇒ 清空代理 ⇒ 不报错」，它能抓住「代理**被丢掉**」（§2.3 / §2.4 两种写法都红）⇒ **I-2 的诉求已达成**。但它**没有直接断言「生效的代理 == 账号的 `ProxyURL`」**，因此抓不住「代理被**篡改/裁剪**」。 | 将来有人把 `imgquota.NewClient` 改成「剥掉代理里的 user:password」（例如以为凭据不该往下游传）⇒ 代理**非空**、仍会解析失败、错误里仍带 `proxy` ⇒ **T2.17 照样全绿** ⇒ 而出口 IP 的**身份**（本项目「粘性会话：一个账号一个身份」的前提）已经被换掉了 ⇒ 每个号从**同一个 IP** 出去，且**没有任何用例会红**。 | 加一条**直读**断言（复审已实测可行，§2.13）：用**有效**代理 `http://user:placeholder-pw@127.0.0.1:18080` 建客户端，把 `c` 断言成 `*imgapi.Client`，再把 `c.HTTP` 断言成 `*bogdanfinn.TlsClient`，断言 `GetProxy() == acc.ProxyURL`（**逐字相等**，含 user:password）。⚠️ 代价：测试会 import `internal/httpclient/bogdanfinn`（多绑一层内部实现）。若不接受这个耦合，退而求其次：至少把 T2.17 的「反证」那步改成「换成**另一个**非法代理 ⇒ 错误里的 `want` 部分随之改变」，用来证明**代理的值**（而不只是「非空」）确实被带下去了。 |

---

## §4 「⚠️ 无法从 diff 判定」的项

1. **「取号失败」这条日志没有用例覆盖**（协调方已声明的已知项，本复审不重复计数）。**复审的判断**：按本报告 §0 的尺子（缺口被利用 ⇒ **漏凭据** ⇒ Important），它其实**够得上 Important** —— 因为把它改回 `%v` 之后，**池/sqlite 的原始错误文本会回到日志里**，而本卡已经明确写了「池/sqlite 的错误文本是否带凭据**本卡判不了** ⇒ 无法证伪就不放行」⇒ 那条 `%v` 一旦被合回来，**正是这条决策要防的事**。**建议下一轮顺手补掉**（与 R-2 同一处补，成本极低：假池 `Acquire` 返回一条带占位秘密的错误 ⇒ 断言日志里没有它）。
2. **`NewImgapiClient` 这个导出符号是实施者加的**（brief §八 的 Produces 清单里没有它）。**复审的判断**：**它不是多余的** —— L18 要求「账号 → 生图客户端」的映射全仓只有一份，而本卡**没有 `cmd/` 入口**，若没有这个适配闭包，那份唯一映射在本卡里**一处都不会被引用** ⇒ L18 无法自证；而且 **I-2 正冲着它**，T2.17 也挂在它身上。⇒ 建议协调方**把它补进卡片 §八 的 Produces 清单**（文档一致性），而不是删掉它。
3. **T2.16 用了真 sqlite**（实施者的顾虑）。复审未复评这一条（不在本轮修复范围内），但**注意**：它与 T2.15 一起让 `internal/gateway` 的测试**依赖真 sqlite** ⇒ CI 上跑这两条会开临时文件。属已知取舍。
4. **`errmap.Map` 的 `else` 分支实际不可达**（协调方已注明）。本轮未改动它（`server.go:168-173` 仍是参考实现原样）⇒ 复审**不重复报**，只确认它在 `df2cacc` 里**一字未动**。
5. **`imgapi.Error.Message` 被当作「已脱敏」直接下发**（实施者 §7 顾虑 7）：这是 **L21 明确允许**的口径，卡片 §七·7 也把「imgapi 侧脱敏回退」列为**另开一卡**的事 ⇒ **不是网关的缺陷**。但本轮的 R-3 指出：**网关侧现在有一条依赖 imgapi 文案形状的间接判据**，建议把它换成逐字相等（§3·R-3）。

---

## §5 我改过什么（副本里的变异清单 + 还原证明）

### 5.1 复审的**所有**改动都在**仓库外**的副本里

| 副本 | 施加的变异 | 锚点命中 | 结果 |
|---|---|---|---|
| `base` | **无**（pristine 基线） | — | 全绿 |
| `m13` | `return e.Message` ⇒ `return err.Error()` | 1 | **红**（T2.14 第三子用例） |
| `m_i1_del` | 删掉**整条** `*imgapi.Error` 分支 | 1 | **红**（T2.14 第三子用例） |
| `m_i2a` | `NewImgapiClient` 里 `acc.ProxyURL = ""` | 1 | **红**（T2.17） |
| `m_i2b` | `NewImgapiClient` 自己拼 `imgapi.New`（不带 `Proxy`）+ `_ = imgquota.NewClient` 保活导入 | 1 | **红**（T2.17） |
| `m14` | 客户端构造失败 500 ⇒ 502 | 1 | **红**（2 个子用例） |
| `m_logctor` | 构造失败日志 `类型=%T` ⇒ `err=%v` | 1 | **红**（T2.14「客户端构造失败」） |
| `m_logacq` | 取号失败日志 `类型=%T` ⇒ `%v` | 1 | **全绿**（无保护） |
| `m_logrel` | 归还失败日志 `类型=%T` ⇒ `err=%v` | 1 | **全绿**（无保护） |
| `m_nolog` | 删掉「构造失败」那条安全日志 | 1 | **全绿**（存在性无保护） |
| `m_nostatus` | `failureSummary` 去掉状态码（保活 `fmt`） | 1 | **全绿**（无保护） |
| `m_resnil` | 删掉 `res == nil` 守卫 | 1 | **全绿**（无保护） |
| `base2`（第二轮） | 改 `imgapi.Error.Error()` 的**拼装形状** + 叠加 P41-M13 | 1 | **全绿（假绿）** ⇒ R-3 的证据 |

一次性探针（**跑完即删**，只在副本里）：`zz_probe_nilresult_test.go`、`zz_probe_logs_test.go`、`zz_probe_goodproxy_test.go`、`zz_probe_body_test.go`。

### 5.2 还原证明

- **pristine 基线的 md5**（工作区，**未被我改过**）：

```
214fe13eb6fc4395334ce3fcb8324e19 *internal/gateway/server.go
ea0d82983f105b18d2f5a277133d81a0 *internal/gateway/server_test.go
```
⇒ 与实施者报告 §F4 写的 pristine md5 **逐字相同** ⇒ 我抽的副本与实施者验过的那份是同一份内容。

- **仓库外副本**：`D:/tmp/p41-rereview/` 与 `D:/tmp/p41-rereview2/`（含 `base` + 11 份变异副本 + `mutate.py` / `run_mutations.py` / 探针源码）
  —— **已 `rm -rf` 删除**（`ls D:/tmp/` 里已看不到这两个目录）。
- **工作区**：**写这份报告之前** `git status --short` **干净**（无任何未跟踪/已修改文件）；
  现在**只有本报告这一个新文件**（`?? docs/orchestration/reports/P4-1-task2-rereview.md`）；
  `internal/gateway/` 的**索引 md5** 与上表逐字相同 ⇒ **工作区的代码一个字节都没被我动过**。
- **没有提交任何东西**：本复审**一个 commit 都没做**，`git log --oneline -1` 仍是协调方自己的 `fdd7431`。
- **没有碰卡片状态字段**：`docs/orchestration/tasks/P4-1.md` 的 `status` / `stage` / `agent` / `updated` **未被我修改**。
- **全程没用 `git checkout --`**：所有还原都是「重新 `git archive` 出 pristine ⇒ 覆盖副本」，或「直接从 pristine 重新 `copytree`」。

---

## §6 给协调方的处置建议

1. **I-1、I-2 已关闭**，可以收 —— 复审亲自复现了**双向**红（I-1 的两个方向）与**两种丢代理写法**的红，红因逐字对得上。
2. **本轮还剩 1 条 Important（§3·I-1：`res == nil` 守卫无测试保护）** ⇒ 进 fix 轮 2 的话，**一条 10 行的子用例**即可关闭（复审已把探针写好并验证过）。
3. **4 条 Minor** 建议按仓库惯例记进 `docs/orchestration/deferred-minors.md`；其中 **R-3** 值得顺手一起做（把两条否定断言换成 `error.message` 逐字相等），**R-1 / R-2** 可以等下一轮统一补日志断言时一起做。
4. **§4 注 1**（「取号失败」日志无覆盖）建议**下一轮顺手补掉** —— 它是本轮所有覆盖缺口里**唯一**一个「被利用后会漏凭据」的。
5. **卡片 §八 的 Produces 清单**建议补上 `gateway.NewImgapiClient`（§4 注 2）。
