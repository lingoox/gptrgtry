# P2-3 修复轮 1 报告 —— 两条 Important(代理口令泄漏 / RetryAfter 恒为 0)+ 三条搭车 Minor

- 状态：**DONE_WITH_CONCERNS**
- 分支：`feature+p2-imgapi-fingerprint-templates`
- 范围：**只动 `internal/imgapi/`**（4 个文件改 + 4 个文件新增），另加本报告文件。
  没碰 `internal/proxy`、`internal/browserfp`、`internal/httpclient`、规格文档、任何编排卡片。
- 测试全离线：一律 `net/http/httptest` 假服务器，没有任何一个测试访问真实域名；
  凭据一律占位值（`test-access-token` / `device-under-test` / 假口令 `supersecret` / 假 IP `1.2.3.4`）。

---

## 1. 逐条修复说明

### I-1（Important）· 代理口令泄漏进错误文本

**位置**：`internal/imgapi/imgapi.go` 的 `redactProxy`（唯一的调用点仍是 `New` 里的代理核对分支）。

**原来的洞**：只在 `url.Parse` 成功**且** `u.User != nil` 时才遮口令。
`user:pass@host:port`（`internal/proxy.Normalize` 明确支持的第 2 种写法）解析出来是
`Scheme="user"` / `Opaque="pass@1.2.3.4:8080"`，`u.User` 是 nil —— 于是**带口令的原文被原样返回**，
再被 `New` 拼进 `imgapi: proxy not applied (want user:supersecret@1.2.3.4:8080, got "")`。

**怎么修**：把 `redactProxy` 改成「按 `internal/proxy.Normalize` 支持的写法逐个认」，
但**不引入 `internal/proxy`**（那是代理池子系统：文件源 / API 源 / 出口探活；`imgapi` 保持纯库）：

| 写法 | 处理 |
|---|---|
| `http://` / `https://` / `socks5://` 带凭据 | `url.Parse` → `u.User.Password()` 存在就换成 `url.UserPassword(user, "xxxxx")`；**只遮口令，用户名保留**（与 `url.URL.Redacted()` 一致） |
| 裸 `user:pass@host:port` | 按**最后一个** `@` 切（口令里可以带 `@`），userinfo 按**第一个** `:` 切 → `user:xxxxx@host:port` |
| 裸四段式 `host:port:user:pass` | `strings.SplitN(s, ":", 4)`（只切前三个冒号，口令留在第 4 段，口令里可以带 `:`）→ `host:port:user:xxxxx` |
| 裸 `host:port`（无凭据） | 原样输出 |
| 裸 `user@host:port`（只有用户名） | **不遮用户名**，原样输出 |
| IPv6 `[::1]:8080` | 原样输出（方括号写法，里面全是冒号，不能当四段式切） |
| 认不出来的写法 / `url.Parse` 失败 | 返回 `***`（**不回显原文**） |

关键取舍：以前「解析失败 → `***`」只覆盖了带协议的写法；现在**裸写法认不出来也一律 `***`** ——
宁可少说，不能把口令说出去。

**测试**（`internal/imgapi/redact_test.go`，新增）：表驱动，15 个子用例覆盖上表全部写法
+ 3 个畸形输入（端口不是数字、缺协议、方括号没闭合）+ 2 个口令被混淆的变体
（四段式口令含 `:`、`@` 写法口令含 `@`）。每条断言：
输出**不含**口令原文 `supersecret`；有口令时**含** `xxxxx`；无凭据的写法输出与输入**等价**；
有用户名的写法**保留**用户名。

### I-2（Important）· `Error.RetryAfter` 永远是 0

**怎么修**（4 处改动，1 个新文件）：

1. `postJSON` 的签名从 `(int, []byte, error)` 改成 `(int, http.Header, []byte, error)` ——
   把响应头带出来。**所有调用点一起改**：`quota.go:25`、`sentinel.go:43`、`sentinel.go:102`、
   `imgapi_test.go:158`。
   `internal/httpclient` **没有改**：`bogdanfinn.convertResponse` 已经把 `resp.Header`
   映射成 `http.Header`，头是现成可用的。
2. `httpError` 的签名加上 `header http.Header`，把 `retryAfter(header, raw)` 填进 `Error.RetryAfter`。
3. 新增 `internal/imgapi/retry.go`：解析器（见下）。
4. 注释里写明「**字段形态未实测**，解析器按容错写，实测后回来校正」。

**解析规则**（`internal/imgapi/retry.go`）：

- **优先级**：响应头 `Retry-After` > body 字段；body 三个字段之间
  `retry_after` > `resets_in_seconds` > `clears_in`。
- **响应头**：认两种形态 —— delta-seconds（`"120"` → 120 秒）与 HTTP-date
  （用 `http.ParseTime`；时刻已经过去就取 **0**，不返回负数）。
- **body**：数值（JSON number）→ 当**秒**；字符串 → 先试纯数字（当秒），再试 `time.ParseDuration`
  （`"1m30s"` → 90 秒）。
- **容错**：字段不存在 / 类型怪 / 认不出来 → **忽略这个字段**；
  body 不是合法 JSON → 直接忽略 body 字段，**不报错**；
  任何情况下都**不会**让请求失败，也**不会** panic。
- **分类不受影响**：429 无论能不能解析出重试时长，`kindForStatus(429)` 仍然是 `ErrRateLimited`，
  `errors.Is(err, ErrRateLimited)` 恒为真。

**测试**（`internal/imgapi/retry_test.go`，新增）：用 `httptest` 起一个返回 429 的假服务器，
表驱动 13 个子用例：头 delta-seconds、头 HTTP-date（取 `time.Now().Add(2*time.Minute)`，
误差容差 2 秒）、body `retry_after` 数字 / `resets_in_seconds` / `clears_in` 时长串 /
`retry_after` 纯数字串、body 两级优先级、头优先于 body、body 值认不出来、body 不是 JSON、
body 没有重试字段、完全没有重试信息。每条都断言 `errors.Is(err, ErrRateLimited)` 为真
**且** `Error.RetryAfter` 等于期望值。

### M-1 · 模板自洽性零覆盖

**测试**（`internal/imgapi/templates_test.go`，新增）：遍历 `browserfp.Templates()` 的**全部 12 条**
（断言条数 == 12，模板池变了这条测试会红并提醒更新），每条模板建一个 `Client`，
取 `c.headers("application/json")` 后断言：

- `Sec-Ch-Ua` 里的 `"Google Chrome";v="(\d+)"` == UA 里 `Chrome/(\d+)` 的版本；
- `Sec-Ch-Ua-Platform` == 独立复述的期望值（`MacIntel` → `"macOS"`；
  `Linux x86_64` / `Linux armv8l` / `Linux i686` → `"Linux"`；其他 → `"Windows"`）；
- `Accept-Language` 的第一个语言码 == `Profile.Language`；
- `Oai-Client-Version` == `Profile.BuildID`；
- `Oai-Language` == `Profile.Language`。

判据写在测试里（`wantSecPlatform` 独立复述一遍），**没有改** `secCHUA` / `secCHUAPlatform` /
`acceptLanguage` 三个函数的语义。

### M-4 · `New` 不校验 `Profile.Language`

`New` 里加了一条校验：`strings.TrimSpace(cfg.Fingerprint.Profile.Language) == ""` → 返回
`errors.New("imgapi: Fingerprint.Profile.Language 不能为空")`。
错误文本里**不含**任何凭据、也不回显整个模板（测试里断言错误文本不含
`test-access-token` / `device-under-test` / 模板 UA）。

### M-10 · 错误文本里 `imgapi: ` 前缀重复

`Error.Error()` 改成：`Kind != nil` 时直接写 `e.Kind.Error()`（它已经带 `imgapi: ` 前缀），
`Kind == nil` 时才自己写 `"imgapi: 上游错误"`。
**没有动** `errors.go:15-25` 那五个 sentinel 的字面量（规格钉死的）。
改完输出：`imgapi: 被限流 (HTTP 429) retry_after=2s: 正文`（测试里断言的就是这个精确字符串）。

---

## 2. 红 / 绿自检（确认新测试真的能挡住回归）

把实现临时改回修复前的版本（`redactProxy` 退回「只认 `url.Parse` + `u.User != nil`」、
`httpError` 里的 `RetryAfter` 硬写 0），跑测试：

```
--- FAIL: TestRedactProxy_NeverEchoesPassword (0.00s)
    --- FAIL: TestRedactProxy_NeverEchoesPassword/裸_user:pass@host:port (0.00s)
        redact_test.go:48: 输出泄漏了口令:"bob:supersecret@1.2.3.4:8080"
    --- FAIL: TestRedactProxy_NeverEchoesPassword/四段式_host:port:user:pass (0.00s)
        redact_test.go:51: 输出="***",应该含遮蔽后的口令 xxxxx
    --- FAIL: TestRedactProxy_NeverEchoesPassword/无凭据_host:port (0.00s)
        redact_test.go:57: 输出="***",应该与输入等价 "1.2.3.4:8080"
    --- FAIL: TestRedactProxy_NeverEchoesPassword/只有用户名(用户名不是秘密) (0.00s)
        redact_test.go:60: 输出="***",应该保留用户名 "bob"
    --- FAIL: TestRedactProxy_NeverEchoesPassword/IPv6_无凭据 (0.00s)
        redact_test.go:57: 输出="***",应该与输入等价 "[::1]:8080"
    --- FAIL: TestRedactProxy_NeverEchoesPassword/四段式口令含冒号 (0.00s)
        redact_test.go:51: 输出="***",应该含遮蔽后的口令 xxxxx
    --- FAIL: TestRedactProxy_NeverEchoesPassword/at_写法口令含_at (0.00s)
        redact_test.go:51: 输出="bob:super@secret@1.2.3.4:8080",应该含遮蔽后的口令 xxxxx
--- FAIL: TestRedactProxy_ObfuscatedPassword (0.00s)
    redact_test.go:74: 输出泄漏了口令:"bob:super@secret@1.2.3.4:8080"
--- FAIL: TestRateLimited_RetryAfter (0.02s)
    --- FAIL: TestRateLimited_RetryAfter/头_delta-seconds (0.00s)
        retry_test.go:71: RetryAfter=0s,想要 2m0s(容差 0s)
    --- FAIL: TestRateLimited_RetryAfter/头_http-date (0.00s)
        retry_test.go:71: RetryAfter=0s,想要 2m0s(容差 2s)
    --- FAIL: TestRateLimited_RetryAfter/body_retry_after_数字 (0.00s)
        retry_test.go:71: RetryAfter=0s,想要 30s(容差 0s)
    --- FAIL: TestRateLimited_RetryAfter/body_resets_in_seconds (0.00s)
        retry_test.go:71: RetryAfter=0s,想要 45s(容差 0s)
    --- FAIL: TestRateLimited_RetryAfter/body_clears_in_时长串 (0.00s)
        retry_test.go:71: RetryAfter=0s,想要 1m30s(容差 0s)
    --- FAIL: TestRateLimited_RetryAfter/body_retry_after_纯数字串 (0.00s)
        retry_test.go:71: RetryAfter=0s,想要 2m0s(容差 0s)
    --- FAIL: TestRateLimited_RetryAfter/body_优先级_retry_after_>_resets_in_seconds (0.00s)
        retry_test.go:71: RetryAfter=0s,想要 30s(容差 0s)
    --- FAIL: TestRateLimited_RetryAfter/body_优先级_resets_in_seconds_>_clears_in (0.00s)
        retry_test.go:71: RetryAfter=0s,想要 45s(容差 0s)
    --- FAIL: TestRateLimited_RetryAfter/头优先于_body (0.00s)
        retry_test.go:71: RetryAfter=0s,想要 2m0s(容差 0s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.275s
```

红完之后把实现改回来，再跑就是全绿（下面第 3 节）。

---

## 3. 验收命令的真实输出

```
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.248s

$ go vet ./...
(无输出 = OK)

$ gofmt -l ./internal/imgapi/
(无输出 = OK)

$ go build ./...
(无输出 = OK)
```

全仓库（确认没碰坏别的包）：

```
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.331s
ok  	gptrgtry/internal/auth	0.259s
ok  	gptrgtry/internal/browserfp	0.497s
ok  	gptrgtry/internal/fingerprint	0.534s
ok  	gptrgtry/internal/httpclient	0.738s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.279s
ok  	gptrgtry/internal/mailbox	1.584s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.517s
ok  	gptrgtry/internal/prooftoken	0.842s
ok  	gptrgtry/internal/proxy	0.195s
ok  	gptrgtry/internal/register	0.269s
ok  	gptrgtry/internal/sentinel	0.322s
ok  	gptrgtry/internal/so	0.522s
ok  	gptrgtry/internal/totp	0.498s
ok  	gptrgtry/internal/turnstile	0.886s
ok  	gptrgtry/internal/util	0.702s
```

`go test ./internal/imgapi/ -count=1 -v` 的用例清单（全部 PASS）：

```
--- PASS: TestNew_RequiresTokenAndDeviceID (0.00s)
--- PASS: TestNew_RequiresValidTemplate (0.00s)
--- PASS: TestNew_DefaultsUserAgentToTemplate (0.00s)
--- PASS: TestNew_SessionIDFallsBackToDeviceID (0.00s)
--- PASS: TestRequestHeaders (0.00s)
--- PASS: TestHeaders_AreNotShared (0.00s)
--- PASS: TestNew_RejectsBadProxy (0.00s)
--- PASS: TestPostJSON_RespectsContext (0.00s)
--- PASS: TestNew_RequiresLanguage (0.00s)
--- PASS: TestQuota_ParsesImageGenLimit (0.03s)
--- PASS: TestQuota_NoImageGenLimit (0.00s)
--- PASS: TestQuota_HTTPError (0.00s)
--- PASS: TestRedactProxy_NeverEchoesPassword (0.00s)
--- PASS: TestRedactProxy_ObfuscatedPassword (0.00s)
--- PASS: TestRedactProxy_Empty (0.00s)
--- PASS: TestRateLimited_RetryAfter (0.02s)
--- PASS: TestError_NoDuplicatePrefix (0.00s)
--- PASS: TestError_NoKind (0.00s)
--- PASS: TestChatRequirementsToken_FullFlow (0.00s)
--- PASS: TestChatRequirementsToken_PrepareFails (0.00s)
--- PASS: TestTemplates_HeadersAreSelfConsistent (0.00s)
PASS
ok  	gptrgtry/internal/imgapi	0.269s
```

`internal/imgapi` 下的文件仍然是 **LF**（`git ls-files --eol internal/imgapi/` 全部 `w/lf`），
没有对 `internal/proxy/*` / `internal/browserfp/*` 跑 `gofmt -w`。

---

## 4. 需要实测确认（**字段形态未实测**，解析器是按容错写的）

1. **429 的 `Retry-After` / body 字段真实取值**（规格 §9.4「真 429 的 `Retry-After` 表现」
   与 §11「待实测清单」的「429 的 `Retry-After` / body 字段实际取值」两项都还没勾）。
   要确认的是：
   - 上游到底给不给 `Retry-After` 响应头？给的话是 delta-seconds 还是 HTTP-date？
   - body 里到底有没有 `retry_after` / `resets_in_seconds` / `clears_in`？哪个先出现？
   - **单位**：本实现按**字段名推断**把 `resets_in_seconds` 当秒、把 `clears_in` 当时长串
     （`"1m30s"` → 90 秒），这是**推断，未实测**。实测后要回来校正。
   - 实测校正的落点：`internal/imgapi/retry.go` 的 `retryAfterFields`（字段优先级）、
     `parseRetryValue`（单位）、`parseRetryAfterHeader`（头形态）。
2. **`Retry-After` 头是否真的能穿过 tls-client** —— 本轮测试证明
   `bogdanfinn.convertResponse` 映射的 `http.Header` 能拿到头（假服务器上成立），
   但**没有对真实 chatgpt.com 验证过**。真 429 走的是同一条 `postJSON` 路径，理论上没问题。
3. **代理写法的覆盖面**：`redactProxy` 现在认的是 `internal/proxy.Normalize` 支持的 4 种写法。
   如果实际使用的代理清单里还有别的写法（比如带 IPv6 的 `user:pass@[::1]:8080` 裸写法、
   或者 `socks5h://`），认不出来会退化成 `***`（安全但信息量为零）。需要拿真实代理清单的**形状**
   （不是内容）对一遍。

---

## 5. 顾虑

1. **没有引入 `internal/proxy`，所以两边的写法认知是「手工对齐」的。**
   `redactProxy` 复刻了 `internal/proxy.Normalize` 的判断顺序（先四段式、再 `@`），
   但**两边是两份代码** —— 以后 `Normalize` 加了新写法，`redactProxy` 不会跟着变，
   而漏掉的写法会退化成 `***`（安全方向，但错误信息里就看不到地址了）。
   想彻底消掉这个重复，得让 `imgapi` 依赖 `internal/proxy` ——
   但 brief 明确要求 `imgapi` 保持纯库，本轮照办。
2. **`internal/proxy` 里有同类的洞，本轮没动**（按 brief 的要求）：它的 `Redact` 只做
   `url.Parse` + `u.Redacted()`，对裸写法同样会漏。当前**不可达**（调用方传进来的都是
   `Normalize` 规范化过的 URL），但如果将来有人绕过 `Normalize` 直接调 `proxy.Redact`，
   就会复现 I-1。请协调方记成 Minor。
3. **`Error.RetryAfter` 现在对非 429 状态也会被填充**（只要响应里有 `Retry-After`）。
   这是有意的（503 之类也该冷却），但规格里 `RetryAfter` 只写了「429 / cooldown 用」。
   如果账号池只打算在 429 时读它，行为没有区别；如果它按「非零即冷却」处理，
   503 的 `Retry-After` 也会生效 —— 语义上是对的，但值得知道。
4. **M-1 的测试断言了模板库条数 == 12**。以后往模板池加模板，这条测试会红并提示更新 ——
   这是故意的（新增模板必须补断言），但会让「加模板」这个动作多一步。
5. **工作区在本轮开始时不是完全干净的**：`docs/orchestration/loop-prompt.md` 有一处未提交的改动
   （硬约束 7 的 `Co-Authored-By` 从 `Claude Opus 4.8 (1M context)` 改成 `Claude Code`），
   **不是我改的**。我在写的过程中它被另一个会话提交成了 `64e72ed`，
   所以本轮提交是叠在它上面的，没有把它带进我的 commit，也没碰它。
6. **`Error.ResetAt` 本轮没动**（生产者在 P2-4/P2-5 从正文文案解析），
   规格 §3.4 说的「额度用完不是 429 而是普通消息里的文案」这条缺口仍然在。

---

## 6. 交付清单

| 文件 | 动作 | 说明 |
|---|---|---|
| `internal/imgapi/imgapi.go` | 改 | `redactProxy` 重写、`New` 校验 Language、`postJSON` 带上响应头、新增 `isDigits` |
| `internal/imgapi/errors.go` | 改 | `Error.Error()` 去重复前缀、`httpError` 收响应头并填 `RetryAfter` |
| `internal/imgapi/retry.go` | 新增 | 429 重试时长的容错解析器（头 + body） |
| `internal/imgapi/quota.go` | 改 | `postJSON` 调用点 |
| `internal/imgapi/sentinel.go` | 改 | `postJSON` 两处调用点 |
| `internal/imgapi/redact_test.go` | 新增 | I-1 的表驱动测试 |
| `internal/imgapi/retry_test.go` | 新增 | I-2 + M-10 的测试 |
| `internal/imgapi/templates_test.go` | 新增 | M-1 的 12 条模板自洽测试 |
| `internal/imgapi/imgapi_test.go` | 改 | `postJSON` 调用点 + M-4 的测试 |
| `docs/orchestration/reports/P2-3-fix1-report.md` | 新增 | 本报告 |

自检：

- [x] 只动 `internal/imgapi/` + 本报告文件
- [x] 没有真实邮箱 / 密码 / token / 代理口令（测试全用假口令假 IP）
- [x] 测试全部离线（`httptest` 假服务器），不访问任何真实域名
- [x] 没有实现手机短信验证码、没有批量注册、没有反复登录同一账号
- [x] 没有临时探针残留
- [x] 没有新增依赖
- [x] 注释与文档中文，标识符英文；注释说「为什么」
- [x] 错误信息不回显凭据（代理口令按 4 种写法全覆盖脱敏，认不出来就 `***`）
- [x] `gofmt -l ./internal/imgapi/` 无输出；没有对 CRLF 文件跑 `gofmt -w`
