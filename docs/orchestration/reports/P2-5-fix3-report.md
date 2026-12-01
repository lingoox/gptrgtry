# P2-5 · 修复轮 3 报告 —— M54 / M55 / M56 / M57

- 卡片：`docs/orchestration/tasks/P2-5.md`
- brief：`.superpowers/sdd/2026-12-01-p2-imgapi-and-fingerprint-templates/p2-5-fix3-brief.md`
- 账本条目：M54 / M55 / M56 / M57 —— 本轮**全部结掉**
- 上一轮报告：`docs/orchestration/reports/P2-5-fix2-report.md`
- 分支：`feature+p2-imgapi-fingerprint-templates`
- 日期：2026-12-01
- 状态：**DONE**

---

## 0. 一句话总结

这一轮**没有功能缺陷**,只有 4 条覆盖缺口 + 1 处不对称:

- **M55（★ 本轮最重要）**：「`raw` 不得被脱敏」这个**不变量**此前**没有任何测试守着** ——
  把它破坏掉（`retryAfter(header, []byte(redactSecrets(string(raw))))`）全包仍然全绿，
  而真实后果是 **429 的冷却时长从 30s 静默变成 0s**（额度耗尽的号 0 秒后又被拉起来）。
  本轮**补了用例**（代码那行 `retryAfter(header, raw)` **一个字没动**），
  并把 `httpError` 的注释加强到把「为什么」写清楚。
- **M54**：`cookieSecretRe` 的前缀组零断言 → 补 `{"session_cookie":"..."}` 用例。
- **M56**：值字符集里的 `/` `+` `=` 零断言 → 补纯 base64 值用例（**查后缀残片**，不只查整个值）。
- **M57**：`sig` / `signature` 不在标签集里 → **加进 `secretLabelPattern`** + 三种形态的断言，
  并补一条「`design` / `signal` / `assigned` 不许被误当成标签」的负向用例。

做了 **4 处变异自证**（brief 第四节要求「每处都必须变红」），**四处都变红**，
还原后**变绿**。

改动落在 2 个文件：

```
$ git diff --cached --numstat
17	3	internal/imgapi/errors.go
120	0	internal/imgapi/errors_test.go
```

---

## 1. M55（★）· 「`raw` 不得被脱敏」这个不变量没有测试守住

### 问题

`httpError` 里有两行，各用各的 body：

```go
RetryAfter: retryAfter(header, raw),                        // ← 原始 body
Message:    ... snippet([]byte(redactSecrets(string(raw))), 300),  // ← 脱敏后的 body
```

这个「**脱敏只作用于 Message，不许碰 `raw`**」是**修复轮 2 的核心不变量**
（brief 明确要求过「不要修改 `raw` 变量」），但**没有任何一条用例守着它**。
复审实测的变异：

```go
RetryAfter: retryAfter(header, []byte(redactSecrets(string(raw)))),
```

⇒ **全包测试仍然全绿**。

而这个变异的真实后果不是理论上的：

```
raw    = {"token":"sk-abcdef123456","retry_after":30}
脱敏后 = {"token=***,"retry_after":30}      ← 不再是合法 JSON
```

`internal/imgapi/retry.go` 的 `parseRetryAfterBody`（`retry.go:66-75`）：

```go
var m map[string]json.RawMessage
if err := json.Unmarshal(raw, &m); err != nil {
    // body 不是 JSON —— 忽略,不报错(错误分类不能被它影响)。
    return 0
}
```

⇒ unmarshal 报错 ⇒ **返回 0** ⇒ `RetryAfter` 从 **30s 静默变成 0s**。
**不报错、不 panic，只是冷却没了** —— 额度耗尽的号 0 秒后又被拉起来，
正是卡片「坑」段点名的最坏误判。整个项目的账号轮换机制就建立在
「429 的冷却时长能被解析出来」之上。

**现有用例为什么看不见它**：那条用例的 body 是
`{"detail":"authorization: Bearer ...","retry_after":30}` ——
脱敏发生在**字符串值内部**，脱敏后 JSON 仍然合法 ⇒ 看不出差别。
**凭据在顶层字段时**才会把 JSON 结构弄坏。

### 怎么修的

**代码一行没动**（brief 第二节明确：「不要动 `httpError` 里
`retryAfter(header, raw)` 这一行的写法 —— 这一轮的 M55 只是补测试把这条不变量守住」）。

改的是**注释**（把「为什么」写清楚）和**测试**（把不变量钉住）。

### 注释加强后的全文

`internal/imgapi/errors.go` 的 `httpError` 函数体（索引版本全文）：

```go
func (c *Client) httpError(path string, status int, header http.Header, raw []byte) error {
	return &Error{
		Kind:       kindForStatus(status),
		Status:     status,
		RetryAfter: retryAfter(header, raw),
		// ⚠️ body 要**先脱敏、再截断** —— 顺序反了会把凭据**劈成两半**:
		// 截断切在凭据中间时,剩下那半截不带完整形态(比如 JWT 少了三段结构),
		// 脱敏规则认不出来,半截凭据就以「裸片段」的形式留在错误文本里。
		//
		// ⚠️ 脱敏**只作用于 Message**:`raw` 本身不能动 ——
		// `retryAfter(header, raw)` 要用**原始 body** 算冷却时长。
		//
		// 而且原始 body **必须是合法 JSON** —— `parseRetryAfterBody`
		// 靠 `json.Unmarshal` 解析它,**脱敏后的文本不是合法 JSON**
		// (`{"token":"x"}` → `{"token=***"}`)⇒ unmarshal 失败 ⇒
		// **冷却时长静默变成 0**(不报错、不 panic,只是冷却没了 ——
		//  额度耗尽的号 0 秒后又被拉起来,正是卡片「坑」段点名的最坏误判)。
		//
		// **所以:脱敏只能发生在「要塞进 `Message` 的那一刻」,不能提前。**
		//
		// 跟 classifyText 保持同一个形状,别搞出第二种风格。
		Message: fmt.Sprintf("%s: %s", path, snippet([]byte(redactSecrets(string(raw))), 300)),
	}
}
```

新增的部分是中间那一段「而且原始 body **必须是合法 JSON** ……」与结尾的
「**所以:脱敏只能发生在「要塞进 `Message` 的那一刻」,不能提前。**」。
前半段「先脱敏、再截断」是修复轮 2 的内容，原样保留。

### 测试怎么写的

在既有的 `TestHTTPError_RetryAfterNotAffectedByRedaction` 里**补了两个 case**
（①②是修复轮 2 写的，③④是本轮新增）：

```go
	// ③ ★ 凭据在**顶层字段**时,脱敏会把 body 弄成**非法 JSON**:
	//    `{"token":"sk-abcdef123456","retry_after":30}` 脱敏后是
	//    `{"token=***,"retry_after":30}` —— unmarshal 失败 ⇒ 冷却时长
	//    **静默变成 0** ⇒ 额度耗尽的号 0 秒后又被拉起来。
	//    这条用例同时守住两件事:脱敏生效 **且** 脱敏没伤到 JSON 解析。
	err = c.httpError("/backend-api/f/conversation", http.StatusTooManyRequests, http.Header{},
		[]byte(`{"token":"sk-abcdef123456","retry_after":30}`))
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.RetryAfter != 30*time.Second {
		t.Errorf("RetryAfter=%v,想要 30s(脱敏后的 body 不是合法 JSON,解析会失败)", e.RetryAfter)
	}
	if strings.Contains(e.Error(), "sk-abcdef123456") {
		t.Errorf("错误文本里带出了凭据:%s", e.Error())
	}

	// ④ 纯 JSON、顶层没有任何凭据字段 —— 解析路径本身没被改坏。
	err = c.httpError("/backend-api/f/conversation", http.StatusTooManyRequests, http.Header{},
		[]byte(`{"detail":"quota exceeded","retry_after":30}`))
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.RetryAfter != 30*time.Second {
		t.Errorf("RetryAfter=%v,想要 30s", e.RetryAfter)
	}
```

③ 断言**两件事**：`RetryAfter == 30s`（脱敏没伤到 JSON 解析）**且**
凭据不在 `err.Error()` 里（脱敏还是生效了）。—— 断言走的是**端到端**
（`httpError` → `err.Error()`），不是只测 `redactSecrets` 自己。

④ 是 brief 要求 2 的那条：body 是纯 JSON、顶层没有任何凭据字段时，
`RetryAfter` 也必须是 30s —— 确认解析路径本身没被上一轮改坏。

---

## 2. M54 · `cookieSecretRe` 的前缀组没有任何断言

### 问题

`cookieSecretRe` 的前缀组 `(?:[a-z0-9]+[_\-])*` 用于认
`session_cookie` / `set-cookie` 这类**带前缀的 cookie 标签**。
去掉这个前缀组 ⇒ 全包仍绿；此时 `{"session_cookie":"abc123def456"}` 会**漏**
（`cookie` 前面是 `_`＝单词字符 ⇒ `\bcookie\b` 无词边界）。

**当前实现是对的**，但没有用例守着它。

### 怎么修的

实现**不动**，只补断言 —— 在既有的 `TestHTTPError_RedactsJSONBodies`
的用例表里加一行：

```go
		// ⚠️ 「session_cookie」:cookie 前面带前缀(下划线是单词字符)
		// ⇒ `\bcookie\b` 没有词边界,靠的是 cookieSecretRe 的**前缀组**。
		// 去掉前缀组这条就会漏,所以这里必须有断言守着。
		{"session_cookie", `{"session_cookie":"abc123def456"}`, "abc123def456"},
```

断言查的是**凭据原值** `abc123def456` 不在 `err.Error()` 里。

---

## 3. M56 · 脱敏值的字符集里 `/` `+` `=` 无断言

### 问题

值字符集是 `[A-Za-z0-9._\-+/=~]`。从里面去掉 `/` `+` `=` ⇒ 全包仍绿。
此时 `token: ab/cd+ef=` 只抹掉 `ab`，**`/cd+ef=` 残留** ——
而 **base64 凭据含 `/` 和 `+` 是常态**（标准 base64 的 `+/`，base64url 的 `-_`）。

### 怎么修的

实现**不动**，补一条用例 `TestHTTPError_RedactsBase64ValueCharset`：

```go
func TestHTTPError_RedactsBase64ValueCharset(t *testing.T) {
	// 纯 base64 串(含 `/`、`+`、`=`),刻意把 `/` `+` 放在靠前的位置 ——
	// 字符集一坏,后面那一大截就会残留。
	const value = "aB3d+/Ef9hIjKlMnOpQrStUvWxYz0="

	cases := []struct {
		name string
		body string
	}{
		{"带标签", `{"token":"` + value + `"}`},
		{"cookie 标签", `{"session_cookie":"` + value + `"}`},
	}
	c := &Client{}
	for _, tc := range cases {
		err := c.httpError("/backend-api/f/conversation", http.StatusBadRequest, nil, []byte(tc.body))
		out := err.Error()
		if strings.Contains(out, value) {
			t.Errorf("%s:错误文本里带出了完整的 base64 值 %q:%s", tc.name, value, out)
			continue
		}
		// 后缀残片也不许在 —— 长度 4 起查(太短的片段容易与
		// 路径里的 `/`、JSON 里的 `=` 撞上)。
		for n := 4; n <= len(value); n++ {
			if strings.Contains(out, value[len(value)-n:]) {
				t.Errorf("%s:错误文本里带出了 base64 值的残片 %q:%s",
					tc.name, value[len(value)-n:], out)
				break
			}
		}
	}
}
```

**为什么查后缀而不只查整个值** —— 这是这条用例的关键设计：
字符集一坏，形态是「**前半截没了、后半截还在**」（`token: ab/cd+ef=` → `token=***/cd+ef=`），
**整个值已经不在输出了**，只查整个值会漏掉这种情况。
所以这里额外逐个后缀查（长度 4 起查，太短的片段容易与路径里的 `/`、JSON 里的 `=` 撞上）。

用例覆盖了**两条**正则：`labelledSecretRe`（`token` 标签）与
`cookieSecretRe`（`session_cookie` 标签）—— brief 说字符集在**两条**规则里都有，
两条都该有断言。

---

## 4. M57 · `sig=` / `signature` 不在标签集里，仍会进错误文本

### 问题

复审实测：

```
sig=ABCDEF123456                                       → 原样留着
{"sig":"abc123def"}                                     → 原样留着
https://x/estuary/content?id=file_x&sig=ABCDEF123456    → id 被抹了,sig 没有(不对称)
```

**为什么该管**：

- 修复轮 2 的 brief 自己的失败场景里点名过「或带 `sig=` 签名参数」；
- `internal/imgapi/assets.go:59-61` 自己把 estuary 的 sig 称作
  「**等同资产级 bearer capability**」—— 按项目自己的描述，它就是凭据。

### 怎么修的

**加进标签表**（`internal/imgapi/errors.go` 的 `secretLabelPattern`）：

```go
const secretLabelPattern = `(?:[a-z0-9]+[_\-])*(?:authorization|token|secret|password|passwd|key|id|bearer|signature|sig)`
```

`signature` 排在 `sig` **前面** —— Go 的 `regexp` 是**左优先**（leftmost-first）
语义，两者顺序其实都能工作（`\bsig\b` 匹配不到 `signature`，因为 `g` 后面是
单词字符 `n`、没有词边界），但把长的写在前面更直观。

配套的注释（说明「为什么」而不只是「是什么」）：

```go
// 关键词:authorization / token / secret / password / passwd / key / id / bearer /
// signature / sig。
//
// ⚠️ 「sig」是 estuary 的**资产级一次性下载签名** ——
// `internal/imgapi/assets.go` 自己写着它「等同资产级 bearer capability」,
// 按项目自己的描述它就是凭据,不许留在错误文本里。
//
// ⚠️ 「cookie」**不在**这里 —— cookie 有自己的规则(cookieSecretRe),
// 它要抹的是**整串** cookie 值("k=v; k2=v2"),不是第一段。
//
// ⚠️ 扩表会**多抹一点散文**(比如 {"id":"file_x"} 里的 id 也会被抹)——
// 这是**已知且可接受**的取舍:宁可丢一点诊断信息,也不能漏凭据。
```

### 测试怎么写的

**正向**（`TestHTTPError_RedactsSignatureLabels`）—— brief 要求的三种形态全在，
另加 `signature` 的两种形态：

```go
	cases := []struct {
		name   string
		body   string
		secret string
	}{
		{"sig= 形态", `sig=ABCDEF123456`, "ABCDEF123456"},
		{"JSON 里的 sig", `{"sig":"abc123def"}`, "abc123def"},
		{"estuary URL 里的 sig", `https://x/estuary/content?id=file_x&sig=ABCDEF123456`, "ABCDEF123456"},
		{"signature= 形态", `signature=ABCDEF123456`, "ABCDEF123456"},
		{"JSON 里的 signature", `{"signature":"abc123def"}`, "abc123def"},
	}
```

**负向**（`TestRedactSecrets_SigSubstringsAreNotLabels`）—— brief 要求
「确认不会误伤」，这条守住 `\b` 词边界：

```go
func TestRedactSecrets_SigSubstringsAreNotLabels(t *testing.T) {
	cases := []string{
		"the design of the signal is fine, signature mismatch",
		"design=abc123 signal=def456 assigned=ghi789",
	}
	for _, text := range cases {
		out := redactSecrets(text)
		if out != text {
			t.Errorf("含 sig 的普通词被当成标签抹掉了:\n输入:%s\n输出:%s", text, out)
		}
	}
}
```

这里断言的是**输出与输入完全相同**（不只是「凭据不在」）——
因为要求是「不许被当成标签」，而标签规则会连**值**一起抹掉，
所以「有没有被抹」比「值在不在」更能说明问题。

`design` / `signal` / `assigned` 里的 "sig" 前后都是单词字符 ⇒ 没有词边界 ⇒
`\bsig\b` 匹配不到 ⇒ 不该被当成标签。第二条用例里它们后面还带着 `=`，
专门验证「即使后面就是分隔符，也因为没有词边界而不许匹配」。

> ⚠️ 一处**取舍说明**：`signature` 本身**是**标签（brief 要求 1 明写
> 「把 `sig` / `signature` 加进 `secretLabelPattern`」），
> 所以 `signature=xxx` 这种形态**会**被抹掉（这正是我们要的 —— 它是凭据）。
> 负向用例里的「signature mismatch」**没有**跟 `:`/`=`，标签规则匹配不上 ⇒ 原样保留。
> 也就是说：**散文里的「signature」不抹，带值形态的「signature: xxx」抹**。

---

## 5. 验收命令的真实输出

```
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.494s
```

```
$ go vet ./...
（无输出）
```

```
$ go build ./...
（无输出）
```

```
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.268s
ok  	gptrgtry/internal/auth	0.218s
ok  	gptrgtry/internal/browserfp	0.572s
ok  	gptrgtry/internal/fingerprint	0.584s
ok  	gptrgtry/internal/httpclient	0.824s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.403s
ok  	gptrgtry/internal/mailbox	1.618s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.503s
ok  	gptrgtry/internal/prooftoken	0.854s
ok  	gptrgtry/internal/proxy	0.226s
ok  	gptrgtry/internal/register	0.297s
ok  	gptrgtry/internal/sentinel	0.342s
ok  	gptrgtry/internal/so	0.561s
ok  	gptrgtry/internal/totp	0.523s
ok  	gptrgtry/internal/turnstile	0.897s
ok  	gptrgtry/internal/util	0.698s
```

格式（**从索引看**，不跑 `gofmt -w`）：

```
$ git show :internal/imgapi/errors.go | gofmt -d
（无输出）
$ git show :internal/imgapi/errors_test.go | gofmt -d
（无输出）
```

> `gofmt -l` 会把这两个文件列出来 —— 那是 `core.autocrlf=true` 的**伪影**
> （工作区 CRLF、索引 LF），不是格式问题。索引版本 `gofmt -d` 无输出即干净。

测试总数：`internal/imgapi` 包共 72 个顶层 test、112 条 test 运行（含子测试），全部通过。

---

## 6. 四处变异自证

方法：用脚本按字节替换 `internal/imgapi/errors.go` 里的一处，跑对应的测试，
**记录真实输出**，然后把文件**按字节还原**（脚本的 `finally` 块），
再跑一次确认变绿。

### 变异 1 · 把 `raw` 换成脱敏后的版本（M55）

```go
- RetryAfter: retryAfter(header, raw),
+ RetryAfter: retryAfter(header, []byte(redactSecrets(string(raw)))),
```

真实输出：

```
=== MUTATION m1 test=TestHTTPError_RetryAfterNotAffectedByRedaction exit=1
--- FAIL: TestHTTPError_RetryAfterNotAffectedByRedaction (0.00s)
    errors_test.go:619: RetryAfter=0s,想要 30s(脱敏后的 body 不是合法 JSON,解析会失败)
FAIL
FAIL	gptrgtry/internal/imgapi	0.211s
FAIL
```

⇒ **变红**。`RetryAfter=0s` 正是 brief 描述的**静默失效**：
不报错、不 panic，只是冷却没了。

### 变异 2 · 去掉 `cookieSecretRe` 的前缀组（M54）

```go
- var cookieSecretRe = regexp.MustCompile(`(?i)\b((?:[a-z0-9]+[_\-])*cookie)\b
+ var cookieSecretRe = regexp.MustCompile(`(?i)\b(cookie)\b
```

真实输出：

```
=== MUTATION m2 test=TestHTTPError_RedactsJSONBodies exit=1
--- FAIL: TestHTTPError_RedactsJSONBodies (0.00s)
    errors_test.go:674: session_cookie:错误文本里带出了凭据 "abc123def456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"session_cookie":"abc123def456"}
FAIL
FAIL	gptrgtry/internal/imgapi	0.213s
FAIL
```

⇒ **变红**。

### 变异 3 · 从值字符集去掉 `/` `+` `=`（M56）

```go
- var labelledSecretRe = ...([A-Za-z0-9._\-+/=~]+)
+ var labelledSecretRe = ...([A-Za-z0-9._\-~]+)
```

真实输出：

```
=== MUTATION m3 test=TestHTTPError_RedactsBase64ValueCharset exit=1
--- FAIL: TestHTTPError_RedactsBase64ValueCharset (0.00s)
    errors_test.go:768: 带标签:错误文本里带出了 base64 值的残片 "Yz0=":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"token=***+/Ef9hIjKlMnOpQrStUvWxYz0="}
FAIL
FAIL	gptrgtry/internal/imgapi	0.239s
FAIL
```

⇒ **变红**。可以看到残片形态正是「前半截被抹、后半截残留」：
`{"token=***+/Ef9hIjKlMnOpQrStUvWxYz0="}`。**如果这条用例只查「整个值」，
它是抓不到这个变异的** —— 这就是为什么断言里要逐个查后缀。

### 变异 4 · 从关键词表去掉 `sig`（M57）

```go
- (?:authorization|token|secret|password|passwd|key|id|bearer|signature|sig)
+ (?:authorization|token|secret|password|passwd|key|id|bearer|signature)
```

真实输出：

```
=== MUTATION m4 test=TestHTTPError_RedactsSignatureLabels exit=1
--- FAIL: TestHTTPError_RedactsSignatureLabels (0.00s)
    errors_test.go:797: sig= 形态:错误文本里带出了签名 "ABCDEF123456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: sig=ABCDEF123456
    errors_test.go:797: JSON 里的 sig:错误文本里带出了签名 "abc123def":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: {"sig":"abc123def"}
    errors_test.go:797: estuary URL 里的 sig:错误文本里带出了签名 "ABCDEF123456":imgapi: 上游错误 (HTTP 400): /backend-api/f/conversation: https://x/estuary/content?id=***&sig=ABCDEF123456
FAIL
FAIL	gptrgtry/internal/imgapi	0.214s
FAIL
```

⇒ **变红**，三条 brief 要求的形态**同时**变红。

（注意 estuary URL 那条的输出里 `id=file_x` **已经被抹成 `id=***`**，
而 `sig=ABCDEF123456` 还在 —— 这正是复审指出的**不对称**现场。）

### 还原确认

四次变异脚本的 `finally` 块都把 `internal/imgapi/errors.go` **按字节还原**
（不是 `git checkout --`，避免把工作区文件变成别的行尾形态），
还原后：

```
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.494s
```

临时脚本 `tmp_mut.py` 与四份输出文件 `tmp_mut_out_m*.txt` **用完即删**
（全局硬约束第 4 条），未入库。

---

## 7. 顾虑

1. **M55 的用例是「回归夹具」，不是「证明」。**
   它只能证明**当前实现**对这两条 body 给出 30s，
   证明不了**上游真实 body 的形状**（brief 自己也标了「字段形态未实测」）。
   如果上游的 429 body 不是合法 JSON、或者 `retry_after` 不是顶层字段，
   `RetryAfter` 一样会是 0 —— **那属于 P2-7 的实测范畴**，
   本轮不越界去猜。**在这件事落地之前，429 的冷却时长不能当成可靠信号**。

2. **`sig` 进标签表 ⇒ estuary 的资产 id 也会被连带抹掉。**
   `https://x/estuary/content?id=file_x&sig=...` 现在两条都抹，
   错误文本里就看不出是哪个资产了。已知的取舍（「宁可丢一点诊断信息」）。

3. **`signature` 进了标签表 ⇒ 散文里 `signature: xxx` 形态的字段名会被误伤。**
   例如上游若返回 `{"signature":"invalid"}`（校验失败的原因，
   不是凭据），诊断信息就没了。**已定取舍，不纠结**，但记一笔。

4. **`secretLabelPattern` 的关键词表已经扩到 11 个**，散文误伤面持续变大
   （`id` / `key` 早就在表里，这轮又加了 `signature` / `sig`）。
   如果后续 P2-7 实测发现某类字段被误伤频繁，值得回头收窄。

5. **M23 的「按错误码归一化、只留可判定的信号」那套大改没做** ——
   brief 第二节明写「不要顺手做」，它依赖上游 4xx body 的形状，
   归 P2-7。本轮 4 条 Minor 与它无冲突。

6. **`redactSecrets` 的整体形状没动**（仍是 5 条正则按顺序跑），
   `snippet` / `Error` / `Error.Error()` / `Unwrap` / `isKind` / `kindForStatus`
   全部未动；`internal/imgapi/retry.go` / `assets.go` / `sse.go` / `conversation.go`
   **一个字节没改**。
