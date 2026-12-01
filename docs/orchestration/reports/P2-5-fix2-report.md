# P2-5 · 修复轮 2 报告 —— HTTP 错误链路的脱敏(+ 追加条目:JSON 形态)

- 卡片：`docs/orchestration/tasks/P2-5.md`
- brief：`.superpowers/sdd/2026-12-01-p2-imgapi-and-fingerprint-templates/p2-5-fix2-brief.md`
- 追加 brief：`.superpowers/sdd/2026-12-01-p2-imgapi-and-fingerprint-templates/p2-5-fix2-addendum-json.md`
- 账本条目：M23(错误文本回显上游原始 body)—— 本轮结掉它的 **HTTP 错误链路那一半**
- 上一轮报告：`docs/orchestration/reports/P2-5-fix1-report.md`
- 分支：`feature+p2-imgapi-fingerprint-templates`
- 状态：**DONE**
- 日期：2026-12-01
- 代码提交：`321c03b` — `fix(imgapi): HTTP 错误链路的 body 先脱敏再截断,JSON 形态的凭据也认得出来`
- 本报告：紧随其后的 `docs(orchestration)` 提交

---

## 0. 一句话总结

`httpError` 的 `Message` 原来是 `snippet(raw, 300)` —— 上游响应体**原样**进
`err.Error()` → 账号池日志,违反全局硬约束第 1 条。
改成 `snippet([]byte(redactSecrets(string(raw))), 300)`:**先脱敏整段,再截断**
(反了会把凭据劈成两半);`RetryAfter` 仍用**原始 `raw`** 算。

追加条目(协调方实测):`redactSecrets` 认不出 **JSON 形态**的错误体,9 条里漏 7 条 ——
于是「把 body 过一遍脱敏」这件事在真实威胁模型下本来**基本不生效**。
两条正则(`labelledSecretRe` / `cookieSecretRe`)已改:标签容忍**闭引号**、
标签允许**下划线/连字符前缀**。

做了 **4 处变异自证**(原 brief 2 处 + 追加 brief 2 处),每一处都确认**变红**、
还原后**变绿**。

改动落在 2 个文件:

```
$ git show --numstat --format="" 321c03b
35	3	internal/imgapi/errors.go
188	0	internal/imgapi/errors_test.go
```

---

## 1. 原 brief 的条目 · `httpError` 的 `Message` 原样回显上游 body

### 问题

```go
Message: fmt.Sprintf("%s: %s", path, snippet(raw, 300)),
```

上游响应体的前 300 个 rune **一个字都没脱敏**。而 `Message` 经 `Error.Error()`
进 `err.Error()` → **账号池日志**。上游 4xx 的 body 若回显了请求里的
`Authorization` / `Cookie` / 邮箱 / `sig=` 签名,就等于把凭据抄进日志。

触发路径有 5 处(同一个包内):`assets.go:36`(estuary)、
`conversation.go:148`(`/f/conversation/prepare`)、`conversation.go:218`(`/f/conversation`)、
`quota.go:35`(`/conversation/init`)、`sentinel.go:49` / `:107`(sentinel)。

### 怎么修的

**只改 `httpError` 一个函数体**:

```go
		// ⚠️ body 要**先脱敏、再截断** —— 顺序反了会把凭据**劈成两半**:
		// 截断切在凭据中间时,剩下那半截不带完整形态(比如 JWT 少了三段结构),
		// 脱敏规则认不出来,半截凭据就以「裸片段」的形式留在错误文本里。
		//
		// ⚠️ 脱敏**只作用于 Message**:`raw` 本身不能动 ——
		// retryAfter(header, raw) 要用**原始 body** 算冷却时长。
		//
		// 跟 classifyText 保持同一个形状,别搞出第二种风格。
		Message: fmt.Sprintf("%s: %s", path, snippet([]byte(redactSecrets(string(raw))), 300)),
```

三处要点:

1. **先脱敏、后截断**(brief 点名的坑)。反了(`snippet(redactSecrets(snippet(raw,300)),300)`)
   会把凭据切在中间,剩下那半截**不带完整形态**,脱敏规则认不出来 ——
   半截凭据以「裸片段」的形式留在错误文本里。
2. **`raw` 变量本身没动** —— `retryAfter(header, raw)` 用的仍是原始 body,
   冷却时长的计算不受脱敏影响。
3. **和 `classifyText` 同一个形状**(`snippet([]byte(redactSecrets(...)), 300)`),
   没搞出第二种风格。

### 测试怎么写的(端到端)

断言的是 **`httpError` 造出来的 `*Error` ⇒ `err.Error()`** 里没有凭据 ——
中间隔着 `snippet` 的截断,所以不能只测 `redactSecrets` 自己。
`httpError` 不用 client 的任何字段,所以这几条用例直接给零值 client,
**一个网络包都不发**。

| 用例 | 覆盖 |
|---|---|
| `TestHTTPError_RedactsSecretsFromBody` | 5 种形态:`Authorization: Bearer <opaque>` / `Cookie: xxx` / `token: xxx` / 邮箱 / JWT —— 断言**凭据原值**不在 `err.Error()` 里(不是查 `"***"` 出现没出现);顺带断言**路径没被抹掉**(别把整个 Message 抹空) |
| `TestHTTPError_RetryAfterNotAffectedByRedaction` | ① 响应头 `Retry-After: 90` + body 带凭据 ⇒ `RetryAfter == 90s`;② body 顶层 `retry_after: 30` + body 带凭据 ⇒ `RetryAfter == 30s`。两条都同时断言凭据不在 `Message` 里 |
| `TestHTTPError_NoHalfCredentialAtBoundary` | 凭据**正好跨过第 300 个 rune** ⇒ 断言错误文本里既没有完整凭据,也**没有任何前缀残片**(逐个前缀长度 4..len-1 查) |

边界那条的构造要点:填充到凭据跨过第 300 个 rune,填充与凭据之间留一个空格 ——
真实 body 里凭据前面总有个分隔符,而且脱敏规则认标签靠的是**词边界**
(「aaaBearer」是**一个词**,标签根本认不出来 —— 那是填充的伪影,不是真实形态)。

两个边界用例:

- **JWT(无标签)** —— 截断切在中间时剩下那半截**不带三段结构**,`jwtRe` 认不出来。
  这是「顺序反了」真正会漏的那一种(也是让变异 2 变红的那一条)。
- **Bearer(带标签)** —— 标签后面的值同样不许剩下任何前缀残片。

---

## 2. 追加条目 · JSON 形态的错误体脱敏几乎全漏

### 协调方实测(9 条里漏 7 条)

| 输入 body | 修复前 | 修复后 |
|---|---|---|
| `{"token":"sk-abcdef123456"}` | ❌ 泄漏 | ✅ `{"token=***"}` |
| `{"access_token":"abc123def456"}` | ❌ 泄漏 | ✅ `{"access_token=***"}` |
| `{"cookie":"sessionvalue123"}` | ❌ 泄漏 | ✅ `{"cookie=***"}` |
| `{"password":"hunter2"}` | ❌ 泄漏 | ✅ `{"password=***"}` |
| `{"set-cookie":"sid=abc123; path=/"}` | ❌ 泄漏 | ✅ `{"set-cookie=***"}` |
| `{"secret":"shhh-9f8e7d"}` | ❌ 泄漏 | ✅ `{"secret=***"}` |
| `{"api_key":"AKIAIOSFODNN7EXAMPLE"}` | ❌ 泄漏 | ✅ `{"api_key=***"}` |
| `{"error":"Authorization: Bearer s3cr3tvalue123"}` | ✅(靠 scheme 规则) | ✅ `{"error":"Authorization=*** ***"}` |
| `{"message":"contact user@example.com"}` | ✅(靠 email 规则) | ✅ `{"message":"contact ***"}` |

**为什么这不是吹毛求疵**:上游 `/backend-api/*` 的错误体**最可能就是 JSON**
(`{"error":{"message": …}}` 这种形状),而 `httpError` 的 5 处触发路径收的正是这些 JSON。
也就是说:修复轮 2 做的事是「把 body 过一遍脱敏」,但**以 JSON 形态出现的凭据,
`redactSecrets` 之前几乎一个都认不出来** —— 成果在真实威胁模型下本来**基本不生效**。

### 两个根因

1. **JSON 的闭引号卡在标签和冒号之间**:`\b(token)\b\s*[:=]` 匹配不上 `"token":`
   —— 标签后面多了一个**闭引号**。(值那边的 `["']?` 是给「`token: "abc"`」准备的,
   **标签那边没有闭引号的容错** —— 这就是缺口。)
2. **带下划线前缀的标签根本不在词边界上**:`access_token` 的 `token` 前面是 `_`,
   而下划线是**单词字符** ⇒ `\btoken\b` **压根匹配不到**。
   同类:`refresh_token` / `id_token` / `session_token` / `client_secret` /
   `private_key` / `api_key` / `session_id` / `x-api-key`。

### 怎么修的(改现有两条正则,没有另起同义规则)

**标签形状**抽成一个常量,两条规则共用:

```go
const secretLabelPattern = `(?:[a-z0-9]+[_\-])*(?:authorization|token|secret|password|passwd|key|id|bearer)`
```

- **前缀组 `(?:[a-z0-9]+[_\-])*`**:允许「若干个 `词 + 分隔符`」的前缀 ——
  `access_token` → 前缀 `access_` + 关键词 `token`;
  `x-api-key` → 前缀 `x-api-` + 关键词 `key`;
  `proxy-authorization` → 前缀 `proxy-` + 关键词 `authorization`。
  前缀组要求后面跟**分隔符**,所以 `monkey` / `valid` 这类**不会**被误认成
  `key` / `id`(词边界帮不上忙,但分隔符能)。
- **关键词表**:`authorization` / `token` / `secret` / `password` / `passwd` /
  `key` / `id` / `bearer`。
  ⚠️ **`cookie` 不在关键词表里** —— cookie 有自己的规则,它要抹的是**整串**
  cookie 值(`k=v; k2=v2`),不是第一段。

**两条正则各自加了「标签后容忍一个闭引号」**:

```go
var labelledSecretRe = regexp.MustCompile(`(?i)\b(` + secretLabelPattern + `)\b["']?\s*[:=]\s*["']?([A-Za-z0-9._\-+/=~]+)`)
var cookieSecretRe = regexp.MustCompile(`(?i)\b((?:[a-z0-9]+[_\-])*cookie)\b["']?\s*[:=]\s*["']?[A-Za-z0-9._\-+/=~]+(?:\s*;\s*[A-Za-z0-9._\-+/=~]+)*`)
```

- 标签与分隔符之间的 `["']?` —— **闭引号在标签之后**(JSON 形状);
  值那边的 `["']?` 保留(「`token: "abc"`」那种形状)。
- 值字符集**不含引号** ⇒ 值后面的 JSON 结构(`"`, `,`)不会被吃进去。

**取舍**(协调方已定,不用纠结):扩表会**多抹一点散文**
(比如 `{"id":"file_x"}` 里的 `id` 也会被抹)—— 上一轮已定
「**宁可丢一点诊断信息,也不能漏凭据**」。

**没有动**:`redactSecrets` 的**函数体结构**(只是两条正则变了,没有另起同义规则)、
`bearerSecretRe` / `jwtRe` / `emailRe` / `snippet` / `Error` 家族 /
`retry.go` / `assets.go` / `sse.go` / `conversation.go`。

### 新增断言

`TestHTTPError_RedactsJSONBodies` —— **端到端**(经 `httpError` ⇒ `err.Error()`),
把协调方表格里那 9 条**全部**写成断言(断言**凭据原值**不在输出里),
外加两条:

- **嵌 JSON**:`{"error":{"message":"denied","token":"sk-abcdef123456"}}` ⇒ 值不在输出里;
- **值后面还有 JSON 尾巴**:`{"token":"sk-abcdef123456","expires":3600}` ⇒
  值不在输出里,**且**断言 `expires` 与 `3600` **还在**
  (证明值字符集没把 JSON 结构一起吃掉,尾巴也没被当成值)。

### 已有形态没被改坏(自己又核了一遍)

| 形态 | 结果 |
|---|---|
| `authorization: Bearer s3cr3tvalue123`(非 JSON,靠 scheme 规则) | ✅ 抹掉 |
| `token: test-access-token`(非 JSON,标签后直接是冒号) | ✅ 抹掉 |
| `Cookie: sessionvalue123` | ✅ 抹掉 |
| `Authorization: Bearer abc`(**短 token**) | ✅ 抹掉 |
| 邮箱、JWT | ✅ 抹掉 |

修复轮 1 已有的 `TestRedactSecrets_SecretValuesAreGone`(8 种形态)、
`TestRedactSecrets_SecretNotInErrorText`、`TestClassifyText_MessageRedactsCredentials`
**全部仍然通过**。

另外用临时探针(用完即删、未提交)确认了 19 种 JSON 形态的实际输出,包括
`refresh_token` / `id_token` / `session_token` / `client_secret` / `private_key` /
`session_id` / `x-api-key` / `proxy-authorization` —— 全部抹成 `***`,
JSON 的其余结构保留:

```
{"token":"sk-abcdef123456"}                              -> {"token=***"}
{"access_token":"abc123def456"}                          -> {"access_token=***"}
{"cookie":"sessionvalue123"}                             -> {"cookie=***"}
{"password":"hunter2"}                                   -> {"password=***"}
{"set-cookie":"sid=abc123; path=/"}                      -> {"set-cookie=***"}
{"secret":"shhh-9f8e7d"}                                 -> {"secret=***"}
{"api_key":"AKIAIOSFODNN7EXAMPLE"}                       -> {"api_key=***"}
{"error":"Authorization: Bearer s3cr3tvalue123"}         -> {"error":"Authorization=*** ***"}
{"message":"contact user@example.com"}                   -> {"message":"contact ***"}
{"error":{"message":"denied","token":"sk-abcdef123456"}} -> {"error":{"message":"denied","token=***"}}
{"token":"sk-abcdef123456","expires":3600}               -> {"token=***","expires":3600}
{"refresh_token":"r3fr3sh-value"}                        -> {"refresh_token=***"}
{"id_token":"1d-t0k3n-value"}                            -> {"id_token=***"}
{"session_token":"s3ss10n-value"}                        -> {"session_token=***"}
{"client_secret":"cl13nt-s3cret"}                        -> {"client_secret=***"}
{"private_key":"pr1vat3-k3y"}                            -> {"private_key=***"}
{"session_id":"s3ss10n-1d"}                              -> {"session_id=***}
{"x-api-key":"x4p1-k3y"}                                 -> {"x-api-key=***}
{"proxy-authorization":"pr0xy-auth-value"}               -> {"proxy-authorization=***"}
```

---

## 3. 验收命令的真实输出(完整,未删减)

```
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.485s
```

```
$ go vet ./...
(无输出)
```

```
$ go build ./...
(无输出)
```

```
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.303s
ok  	gptrgtry/internal/auth	0.176s
ok  	gptrgtry/internal/browserfp	0.525s
ok  	gptrgtry/internal/fingerprint	0.511s
ok  	gptrgtry/internal/httpclient	0.761s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.356s
ok  	gptrgtry/internal/mailbox	1.621s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.540s
ok  	gptrgtry/internal/prooftoken	0.775s
ok  	gptrgtry/internal/proxy	0.221s
ok  	gptrgtry/internal/register	0.281s
ok  	gptrgtry/internal/sentinel	0.334s
ok  	gptrgtry/internal/so	0.594s
ok  	gptrgtry/internal/totp	0.532s
ok  	gptrgtry/internal/turnstile	0.934s
ok  	gptrgtry/internal/util	0.741s
```

格式(**从索引验**,不带 autocrlf 转换):

```
$ git show :internal/imgapi/errors.go | gofmt -d
$ git show :internal/imgapi/errors_test.go | gofmt -d
(两条都无输出 = 干净)
```

> ⚠️ **全程没有跑过 `gofmt -w`**。索引恒为 LF(`git ls-files --eol` 显示 `i/lf`),
> 工作区是 `w/crlf`(git 的物化形态)。变异还原用 `git checkout --` 之后工作区会被
> 重新物化成 CRLF(已知无害),最后确认过 `git diff` 为空、`git status` 干净、
> 工作区文件的 hash 与索引里的 blob **逐字节一致**。

---

## 4. 四处变异自证(真实输出)

方法:改坏 → 跑测试 → 贴输出 → `git checkout --` 还原 → 确认变绿。
共 4 处:原 brief 的 2 处 + 追加 brief 的 2 处。

> 📌 **输出里那一长串 `aaaa…` 是 285 个填充字符**(边界用例的构造),
> 原样贴会有几百个 `a`,这里用 `…` 缩写了 —— **变红的用例名与断言消息是原样贴的**。

### 变异 1 · 把 `httpError` 的 `Message` 改回 `snippet(raw, 300)`(去掉脱敏)—— **变红 ✅**

```
$ go test ./internal/imgapi/ -count=1 -run 'TestHTTPError' -v
--- FAIL: TestHTTPError_RedactsSecretsFromBody (0.00s)
=== RUN   TestHTTPError_RetryAfterNotAffectedByRedaction
    errors_test.go:592: 错误文本里带出了凭据:/backend-api/f/conversation: {"detail":"token: test-access-token 被拒绝了"}
    errors_test.go:605: 错误文本里带出了凭据:/backend-api/f/conversation: {"detail":"authorization: Bearer s3cr3tvalue123","retry_after":30}
--- FAIL: TestHTTPError_RetryAfterNotAffectedByRedaction (0.00s)
=== RUN   TestHTTPError_RedactsJSONBodies
    errors_test.go:643: token:错误文本里带出了凭据 "sk-abcdef123456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"token":"sk-abcdef123456"}
    errors_test.go:643: access_token:错误文本里带出了凭据 "abc123def456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"access_token":"abc123def456"}
    errors_test.go:643: cookie:错误文本里带出了凭据 "sessionvalue123":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"cookie":"sessionvalue123"}
    errors_test.go:643: password:错误文本里带出了凭据 "hunter2":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"password":"hunter2"}
    errors_test.go:643: set-cookie:错误文本里带出了凭据 "sid=abc123":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"set-cookie":"sid=abc123; path=/"}
    errors_test.go:643: secret:错误文本里带出了凭据 "shhh-9f8e7d":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"secret":"shhh-9f8e7d"}
    errors_test.go:643: api_key:错误文本里带出了凭据 "AKIAIOSFODNN7EXAMPLE":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"api_key":"AKIAIOSFODNN7EXAMPLE"}
    errors_test.go:643: error 里的 Bearer:错误文本里带出了凭据 "s3cr3tvalue123":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"error":"Authorization: Bearer s3cr3tvalue123"}
    errors_test.go:643: message 里的邮箱:错误文本里带出了凭据 "user@example.com":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"message":"contact user@example.com"}
    errors_test.go:643: 嵌套 JSON:错误文本里带出了凭据 "sk-abcdef123456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"error":{"message":"denied","token":"sk-abcdef123456"}}
    errors_test.go:643: 带尾巴:错误文本里带出了凭据 "sk-abcdef123456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"token":"sk-abcdef123456","expires":3600}
--- FAIL: TestHTTPError_RedactsJSONBodies (0.00s)
=== RUN   TestHTTPError_NoHalfCredentialAtBoundary
    errors_test.go:695: JWT(无标签):错误文本里带出了凭据的前缀残片 "eyJh":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: aaaa… eyJhbGciOiJIUzI1NiJ9.eyJz…
    errors_test.go:695: Bearer(带标签):错误文本里带出了凭据的前缀残片 "secr":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: aaaa… Bearer secret…
--- FAIL: TestHTTPError_NoHalfCredentialAtBoundary (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.213s
FAIL
```

### 变异 2 · 把脱敏与截断的**顺序对调**(先截断再脱敏)—— **变红 ✅**

```
$ go test ./internal/imgapi/ -count=1 -run 'TestHTTPError_NoHalfCredentialAtBoundary' -v
=== RUN   TestHTTPError_NoHalfCredentialAtBoundary
    errors_test.go:695: JWT(无标签):错误文本里带出了凭据的前缀残片 "eyJh":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: aaaa… eyJhbGciOiJIUzI1NiJ9.eyJz…
--- FAIL: TestHTTPError_NoHalfCredentialAtBoundary (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.174s
FAIL
```

> 复现的正是 brief 描述的坑:截断把 JWT 切在中间,剩下那半截**不带三段结构**,
> `jwtRe` 认不出来,半截凭据以「裸片段」的形式留在错误文本里。

### 变异 3 · 去掉**闭引号容错**(标签后不允许 `"`)—— **变红 ✅**

```
$ go test ./internal/imgapi/ -count=1 -run 'TestHTTPError' -v
=== RUN   TestHTTPError_RedactsSecretsFromBody
--- PASS: TestHTTPError_RedactsSecretsFromBody (0.00s)
=== RUN   TestHTTPError_RetryAfterNotAffectedByRedaction
--- PASS: TestHTTPError_RetryAfterNotAffectedByRedaction (0.00s)
=== RUN   TestHTTPError_RedactsJSONBodies
    errors_test.go:643: token:错误文本里带出了凭据 "sk-abcdef123456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"token":"sk-abcdef123456"}
    errors_test.go:643: access_token:错误文本里带出了凭据 "abc123def456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"access_token":"abc123def456"}
    errors_test.go:643: cookie:错误文本里带出了凭据 "sessionvalue123":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"cookie":"sessionvalue123"}
    errors_test.go:643: password:错误文本里带出了凭据 "hunter2":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"password":"hunter2"}
    errors_test.go:643: set-cookie:错误文本里带出了凭据 "sid=abc123":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"set-cookie":"sid=abc123; path=/"}
    errors_test.go:643: secret:错误文本里带出了凭据 "shhh-9f8e7d":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"secret":"shhh-9f8e7d"}
    errors_test.go:643: api_key:错误文本里带出了凭据 "AKIAIOSFODNN7EXAMPLE":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"api_key":"AKIAIOSFODNN7EXAMPLE"}
    errors_test.go:643: 嵌套 JSON:错误文本里带出了凭据 "sk-abcdef123456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"error":{"message":"denied","token":"sk-abcdef123456"}}
    errors_test.go:643: 带尾巴:错误文本里带出了凭据 "sk-abcdef123456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"token":"sk-abcdef123456","expires":3600}
--- FAIL: TestHTTPError_RedactsJSONBodies (0.00s)
=== RUN   TestHTTPError_NoHalfCredentialAtBoundary
--- PASS: TestHTTPError_NoHalfCredentialAtBoundary (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.211s
FAIL
```

> 协调方表格里那 7 条 JSON 形态**全部变红**;
> 「error 里的 Bearer」「message 里的邮箱」两条仍绿 —— 它们本来就靠
> scheme 规则 / email 规则,不靠标签 ✓(与协调方的实测一致)。

### 变异 4 · 去掉**下划线/连字符前缀**的处理 —— **变红 ✅**

```
$ go test ./internal/imgapi/ -count=1 -run 'TestHTTPError' -v
=== RUN   TestHTTPError_RedactsSecretsFromBody
--- PASS: TestHTTPError_RedactsSecretsFromBody (0.00s)
=== RUN   TestHTTPError_RetryAfterNotAffectedByRedaction
--- PASS: TestHTTPError_RetryAfterNotAffectedByRedaction (0.00s)
=== RUN   TestHTTPError_RedactsJSONBodies
    errors_test.go:643: access_token:错误文本里带出了凭据 "abc123def456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"access_token":"abc123def456"}
    errors_test.go:643: api_key:错误文本里带出了凭据 "AKIAIOSFODNN7EXAMPLE":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"api_key":"AKIAIOSFODNN7EXAMPLE"}
--- FAIL: TestHTTPError_RedactsJSONBodies (0.00s)
=== RUN   TestHTTPError_NoHalfCredentialAtBoundary
--- PASS: TestHTTPError_NoHalfCredentialAtBoundary (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.206s
FAIL
```

> `access_token` 与 `api_key` 变红 —— 关键词前面是**下划线**时没有词边界,
> `\btoken\b` 压根匹配不到。
> (`set-cookie` 这条仍绿:去掉前缀组之后 `\bcookie\b` 仍能命中 "set-cookie" 里的
> "cookie" —— 连字符是非单词字符,词边界还在。)

### 还原确认

每次变异后都 `git checkout -- <file>` 还原,最后确认:

```
$ git status --short
(空 = 干净)
$ git diff --quiet && echo "diff 为空(内容与提交一致)"
diff 为空(内容与提交一致)
$ git hash-object --path=internal/imgapi/errors_test.go internal/imgapi/errors_test.go
fdac7fa3ded92218fd86ec28aa42450c5d13f0d4
$ git rev-parse :internal/imgapi/errors_test.go
fdac7fa3ded92218fd86ec28aa42450c5d13f0d4
(两个 hash 相同 = 逐字节一致)
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.481s
```

---

## 5. 没动的东西(逐条核对)

| brief 点名不许动 | 现状 |
|---|---|
| `internal/imgapi/retry.go` | 未改 |
| `internal/imgapi/assets.go` / `sse.go` | 未改 |
| `internal/imgapi/conversation.go` | 未改 |
| `redactSecrets` 的**函数体结构**(不另起同义规则) | 未改(只改了两条正则) |
| `bearerSecretRe` / `jwtRe` / `emailRe` / `snippet` / `Error` / `Error.Error()` / `Unwrap` / `isKind` / `kindForStatus` 的实现 | 未改 |
| 「按错误码归一化、只留可判定的信号」那套大改(账本 M23) | **没做** —— 它依赖上游 4xx 的 body 形状(未实测),仍归 P2-7 |
| 新增依赖 / 改卡片 / 改规格 / 改 `internal/proxy` / `internal/browserfp` | 都没有 |
| 造第二个脱敏函数 | 没有 —— 改的是现有两条正则 |

全局硬约束自查:

| 约束 | 自查 |
|---|---|
| 错误信息里不回显凭据 | ✅ HTTP 错误链路这半边补上了;5 种非 JSON 形态 + 11 种 JSON 形态的值级断言 + 4 处变异守着 |
| 真实凭据只走 env/CLI | ✅ 测试里全是占位值(`s3cr3tvalue123` / `test-access-token` / `AKIAIOSFODNN7EXAMPLE` / `user@example.com`) |
| `outlook.txt` / `gptfree.txt` / `proxies*.txt` / `config/local.conf` 不入库 | ✅ 本轮只动了 `internal/imgapi/` 的 2 个文件 + 本报告 |
| 测试全部离线 | ✅ 这几条用例连 `httptest` 都不用 —— `httpError` 不发请求,直接给零值 client |
| `internal/imgapi` 保持纯库、不新增依赖 | ✅ |
| 注释中文、标识符英文 | ✅ |
| 提交带 `Co-Authored-By` | ✅ |
| 不改卡片状态 | ✅ `docs/orchestration/tasks/P2-5.md` 未改 |
| 提交用显式路径 | ✅ 2 个文件逐个显式 `git add` |

临时探针 `internal/imgapi/tmp_probe_test.go`(打印 JSON 形态脱敏后的实际输出)
已**删除**,未进任何提交。

---

## 6. 顾虑

1. **账本 M23 只结了一半** —— 「按错误码归一化、只留可判定的信号」那套大改
   **没做**(本轮明确不做):现在错误文本里仍然是上游 body 的前 300 rune
   (脱敏 + 截断之后)。上游 4xx 的 body 形状**未实测**,归一化方案等 P2-7。
2. **脱敏仍是「形态匹配」,不是「语义识别」** —— 认不出标签的**裸**凭据
   (比如 body 里直接出现一串没有标签、没有 JWT 结构的 opaque token)照样会漏。
   本轮把 JSON 形态补齐了,但「无标签的裸 token」这一类仍然只靠 jwt / email
   两条规则兜。要彻底解决得靠「按错误码归一化」那套大改。
3. **扩表带来更多误抹** —— `{"id":"file_x"}` 里的 `id`、`{"key":...}`、
   `{"secret":...}` 这类**非凭据**字段也会被抹;散文里 `token: <6+ 字母>`
   同样会被抹(上一轮 M46 已定的取舍)。诊断信息会丢一点。
4. **值的字符集只收 ASCII** —— 非 ASCII 的凭据形态理论上会漏(实际凭据都是 ASCII)。
5. **标签靠词边界 + 分隔符** —— 像「aaaBearer secret」这种**与前面的词粘连**的形态,
   标签认不出来(实测确认)。真实 body 里凭据前面总有个分隔符(引号、空格、逗号),
   但这不是 100% 的保证。
6. **脱敏后的文本不再是合法 JSON** —— `{"token":"x"}` 会变成 `{"token=***"}`。
   错误文本只给人看,不影响解析(账号池那边也不解析它),但如果有谁想对
   `Error.Message` 做 JSON 解析,会解析失败。

---

## 7. 提交布局

| 内容 | commit |
|---|---|
| 代码 + 测试(2 个文件) | `321c03b` — `fix(imgapi): HTTP 错误链路的 body 先脱敏再截断,JSON 形态的凭据也认得出来` |
| 本报告 | 紧随其后的 `docs(orchestration)` 提交 |
