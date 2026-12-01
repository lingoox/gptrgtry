# auth.openai.com 注册流程抓包报告

日期：2026-11-30
抓包工具：js-reverse MCP（Chrome DevTools + Patchright 反检测，带 cloak-profile）
浏览器出口：直连 auth.openai.com 返回 403，必须走代理 `http://127.0.0.1:7890`
被测账号：`outlook.txt` 第 1 行（Outlook 邮箱，验证码经 mailclient 自动取回）

---

## 0. 结论摘要

注册是 **passwordless（邮箱验证码即凭证）** 或 **password（邮箱+密码）** 两条路径，全程 **7~8 个 HTTP 交互**，无浏览器表单 Turnstile。

```
passwordless 注册:
1. GET  /api/accounts/authorize            → 302 → /log-in-or-create-account?auth_page=A
2. GET  /api/accounts/client_auth_session_dump
3. POST sentinel.openai.com/backend-api/sentinel/req   {p,id,flow:"authorize_continue"}
      ← {token, turnstile:{dx}, proofofwork:{seed,difficulty}, so:{collector_dx,snapshot_dx}}
      → 解三个挑战 → {p:gAAAAAB…, t, c, id, flow} + {so, c, id, flow}
4. POST /api/accounts/authorize/continue   → /email-verification?auth_page=B
5. POST /api/accounts/email-otp/validate   → /about-you?auth_page=C
6. POST /api/accounts/create_account       → continue_url = platform.openai.com/auth/callback?code=ac.1.…
7. POST /api/accounts/oauth/token           → access_token / refresh_token / id_token  ← code 一次性，必须立刻换

password 注册（在第 4 步后插入两步）:
4'. POST /api/accounts/user/register        {password,username} → continue_url=/api/accounts/email-otp/send
5'. GET  /api/accounts/email-otp/send       → 302（跳回 email-verification 页并发码）
   …之后与 passwordless 相同

密码登录:
1-3. 同上（authorize → sentinel → PoW）
4. POST /api/accounts/authorize/continue    → 账号已存在 ⇒ page.type="login_password"
5. POST sentinel/req flow=password_verify   → 解 challenge（响应无 so）
6. POST /api/accounts/password/verify       {password} → continue_url 带 code=ac.1.…
7. POST /api/accounts/oauth/token           → token

无密码登录（邮箱验证码）:
1-4. 同上（到 login_password 页）
5. POST /api/accounts/passwordless/send-otp （空 body）→ /email-verification?auth_page=B
6. POST /api/accounts/email-otp/validate     {code} → 推进 → code=ac.1.…
7. POST /api/accounts/oauth/token             → token
```

**每一步都要带三个头**（缺一不可）：

| 头 | 内容 | 来源 |
|---|---|---|
| `openai-auth-page` | 当前页 URL 的 `auth_page` 查询参数 | 302 跳转目标 |
| `openai-sentinel-token` | `{"p":<proof>,"t":<turnstile>,"c":<sentinel token>,"id":<device_id>,"flow":"authorize_continue"}` | 我们已有 `prooftoken.BuildSentinelTokenHeader` |
| `openai-sentinel-so-token` | `{"so":<so token>,"c":<sentinel token>,"id":<device_id>,"flow":"authorize_continue"}` | `internal/sentinel` 的 `Tokens.SOTokenHeader`(裸 JSON)。⚠️ `so.BuildToken` 是 chatgpt.com 域的 base64 格式,auth 域不能用 |

---

## 1. 常量

```
authBase            = https://auth.openai.com
platformBase        = https://platform.openai.com
client_id           = app_2SKx67EdpoN0G6j64rFvigXD
audience            = https://api.openai.com/v1
redirect_uri        = https://platform.openai.com/auth/callback
scope               = openid profile email offline_access
auth0Client         = eyJuYW1lIjoiYXV0aDAtc3BhLWpzIiwidmVyc2lvbiI6IjEuMjEuMCJ9
sentinelReqURL      = https://sentinel.openai.com/backend-api/sentinel/req
sentinelFrameURL    = https://sentinel.openai.com/backend-api/sentinel/frame.html?sv=20260810913b
sentinelSDKURL      = https://sentinel.openai.com/sentinel/20260810913b/sdk.js
sentinelFlow        = authorize_continue
```

**SDK 版本 `20260810913b`**（2026-08-10）。对照：Python 参考实现用 `20260124ceb8`，我们 Go 默认 `20260423af3c` —— 三个版本并存，抓包这个是最新的。

---

## 2. 逐步细节

### 2.1 GET /api/accounts/authorize

query：`issuer, client_id, audience, redirect_uri, device_id, screen_hint=login_or_signup, max_age=0,
scope, response_type=code, response_mode=query, state, nonce, code_challenge, code_challenge_method=S256, auth0Client`
（可选 `login_hint=<email>` 预填）

响应：**302** → `https://auth.openai.com/log-in-or-create-account?auth_page=<A>`

### 2.2 GET /api/accounts/client_auth_session_dump

响应：
```json
{"client_auth_session":{"app_name_enum":"api","auth_session_logging_id":"server_…",
 "country_code_hint":"US","destination_app_name":"OpenAI Platform",
 "openai_client_id":"app_2SKx67EdpoN0G6j64rFvigXD","promo":"",
 "requested_oauth_scopes":["email","offline_access","openid","profile"],
 "session_id":"authsess_bh_…","signup_source":""},
 "session_id":"authsess_bh_…"}
```

### 2.3 POST sentinel.openai.com/backend-api/sentinel/req

请求头：
```
accept: */*
content-type: text/plain;charset=UTF-8      ← 注意不是 application/json
origin: https://sentinel.openai.com
referer: https://sentinel.openai.com/backend-api/sentinel/frame.html?sv=20260810913b
sec-ch-ua: "Chromium";v="146", "Not-A.Brand";v="24", "Google Chrome";v="146"
sec-ch-ua-mobile: ?0
sec-ch-ua-platform: "Windows"
user-agent: …Chrome/146.0.0.0…
cookie: oaicom-stable-id=…; __cflb=…; oai-did=…; oai-sc=…
```

请求体（**text/plain**，内容是 JSON 字符串）：
```json
{"p":"gAAAAAC…~S","id":"<device_id>","flow":"authorize_continue"}
```

响应：
```json
{"persona":"chatgpt-noauth",
 "token":"gAAAAABrDQG7T3nwlSVPiLEStV7Cq1QNea7-BKRrh2Zzq2Dds30cyHEwY9YcKzuKA2y…",
 "expire_after":540,"expire_at":1796015099,
 "turnstile":{"required":true,"dx":"PBp5bWFybWNMYVd1GW1TElgfQlRFYn5XHWFUYVpwUhBGYSJ9R3VOYUpXBmBhXVVtWHcVeHYKQWNwUVttcnBBB3tFVAQHWRluQm18A3VFdQdeXAoaelRtZ3MSQGBwfxlucFwceEtlFXk0WxAXcGR6VB9QSFJpSFl…"},
 "proofofwork":{"required":true,"seed":"0.17884544569842986","difficulty":"067044"},
 "so":{"required":true,"collector_dx":"PBp5bWF5cXlLe1ttfBxfaTAJRExYdGNCB2FJdUltR383bVkVXXlWdVlDEXZ6WE9hSWAaMTA9Fy4wRSphYxpXB2JYQhl6TQ0bRHZkFW84axUrUQoYYlYca2t9XXl2ZRV7alNvYlo…",
        "snapshot_dx":"PBp5bWFydnlMfFttfBxfaTACQ0xfc2NCBmhJfkttR383bVkVXHBWfltDEXdhQU10RWJqCwk+EyQbFBgSLDYBUD5LKRl6LgoAX3V5GXlWfhtEUx4Wb1QeeGIUX24ffARgd1oebkN5G39dWxBuIHJ3BgESR1RqTAw…"}}
```

响应 Set-Cookie：`oai-sc=0gAAAAABrDQG7T3n…`（= `"0"` + token）、`__cf_bm=…`

> **重大修正**：auth 域 sentinel 与 chatgpt.com 的 `chat-requirements/prepare` **结构完全相同**（都有 dx / pow / so）。
> 我们 Go 的 `internal/turnstile`、`internal/so`、`internal/prooftoken` **在注册流里直接可用**，不需要另写 solver。

### 2.4 POST /api/accounts/authorize/continue

请求头：三个头 + `x-access-flow-invocation-id: <uuid>`（**每步换一个**）+ `x-openai-document-navigation-id: <uuid>`（**每次页面加载固定**）+ `accept: application/json` + `content-type: application/json`

请求体：
```json
{"username":{"value":"<email>","kind":"email"},"screen_hint":"login_or_signup"}
```

响应：
```json
{"continue_url":"https://auth.openai.com/email-verification?auth_page=<B>",
 "method":"GET",
 "page":{"type":"email_otp_verification","backstack_behavior":"default",
         "payload":{"email_verification_mode":"passwordless_signup"}},
 "oai-client-auth-session":{"…","session_id":"authsess_bh_…","signup_mode":"email_signup",
   "email_verification_mode":"passwordless_signup","passwordless_disabled":false,
   "passwordless_signup_from_default_redirect":true,"username":{"value":"<email>","kind":"email"}}}
```

Set-Cookie：`auth-session-minimized=<JWT>`、`auth-session-minimized-client-checksum=…`

### 2.5 POST /api/accounts/email-otp/validate

请求体：`{"code":"616515"}`（6 位数字验证码）

响应：
```json
{"continue_url":"https://auth.openai.com/about-you?auth_page=<C>",
 "method":"GET",
 "page":{"type":"about_you","backstack_behavior":"default"},
 "oai-client-auth-session":{"…","email":"<email>","email_verified":true,…}}
```

### 2.6 POST /api/accounts/create_account

请求体：`{"name":"Test User","birthdate":"1996-11-30"}`
（页面输入的是 **age**，提交前换算成 **birthdate**）

响应：
```json
{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.<redacted>&scope=openid+profile+email+offline_access&state=…&iss=https%3A%2F%2Fauth.openai.com",
 "method":"GET",
 "page":{"type":"external_url","backstack_behavior":"default","payload":{"url":"<同上>"}},
 "oai-client-auth-session":{"…","email_verified":true,…}}
```

Set-Cookie：`__Host-usc_<random>=<JWT>`、`__Host-unified_session_manifest=<JWT>`，并清除 `auth-session-minimized`

### 2.7 POST /api/accounts/oauth/token

请求体：
```json
{"client_id":"app_2SKx67EdpoN0G6j64rFvigXD",
 "code_verifier":"<PKCE verifier>",
 "grant_type":"authorization_code",
 "code":"ac.1.…",
 "redirect_uri":"https://platform.openai.com/auth/callback"}
```
响应：`{access_token, refresh_token, id_token, expires_in}`

**实测**：用错误 verifier 打过去返回 `HTTP 400 {"error":"invalid_grant"}` —— 端点路径与载荷形状正确。

---

## 3. `p`（指纹数组）实测布局 —— 25 字段，与我们 `fingerprint.Build25` 逐位对齐

```
[0]  3000                                   screen.width + screen.height
[1]  "Mon Nov 30 2026 12:55:54 GMT+0800 (中国标准时间)"   "" + new Date()
[2]  4294967296                             performance.memory.jsHeapSizeLimit
[3]  35                                     Math.random() → PoW nonce
[4]  "Mozilla/5.0 … Chrome/146.0.0.0 …"     navigator.userAgent
[5]  "https://sentinel.openai.com/sentinel/20260810913b/sdk.js"   document.scripts[].src
[6]  null                                   data-build
[7]  "zh-CN"                                navigator.language
[8]  "zh-CN,zh"                             navigator.languages.join(',')
[9]  81                                     performance.now() → PoW elapsed ms
[10] "managed−[object NavigatorManagedData]"  NPt() 随机 navigator 属性
[11] "__reactContainer$pwahaaz4c8"          jPt(Object.keys(document))
[12] "parent"                               jPt(Object.keys(window))
[13] 33360.09999999404                      performance.now()
[14] "ac19109d-9ea9-4159-8aa2-fe3d436da4e1" this.sid（SDK 会话 id）
[15] "auth_page"                            URLSearchParams(location.search).keys().join(',')
[16] 8                                      navigator.hardwareConcurrency
[17] 1796014520684.3                        performance.timeOrigin
[18-24] 0                                   7 个 "X in window" 探测
```

**前缀/后缀**：
- requirements（发给 sentinel）：`gAAAAAC` + base64(25 字段) + `~S`
- proof（放进 `openai-sentinel-token.p`）：`gAAAAAB` + base64(25 字段) + `~S`

### 3.1 与我们 Go 实现的差异（需要修）

| 字段 | 我们 Go | 实测 | 处理 |
|---|---|---|---|
| [14] | `prooftoken` 覆盖为 **DeviceID** | **SDK sid**（≠ device_id） | ⚠️ **要改**：改成独立的 session id |
| [15] | 恒为 `""` | `"auth_page"` | ⚠️ **要改**：从当前页 URL 的 query keys 生成 |
| [13] | `PageOpenedSeconds*1000`，默认 0 | 真实 `performance.now()` | 要给真实值（页面加载至今 ms） |
| [6] | BuildID 字符串 | `null`（auth 域无 data-build） | auth 域置 null |
| [1] | `jsDateToString` 英文格式 | 跟随浏览器 locale（本次是 zh-CN） | 与 UA/locale 保持一致即可 |

其余 21 个字段 **完全对齐**。

---

## 4. 抓包中观察到的行为细节

1. **注册默认 passwordless**：`email_verification_mode: "passwordless_signup"`，全程**没有设密码**。登录页另有「使用密码继续」入口（password 路径未抓）。
2. **不需要手机号**：登录/注册页都有「使用电话号码继续」，但本次流程未走。
3. **没有表单级 Cloudflare Turnstile**：注册链路全程没有 Turnstile widget，`t` 字段是 sentinel dx VM 的产物，不是 CF 的。
4. **sentinel 请求有 3 次**（req 255/274/276）：第 1 次对应 `authorize/continue`；后两次是后续页面（email-verification / about-you）各自**重新 prepare**——每一步都要用**当次**的 dx/pow/so 解出新的三个 token。所以协议实现应当是「**每步都跑一次 sentinel req + 解三个挑战**」。
5. **`auth_page` 每次页面跳转都换**：A(login) → B(email-verification) → C(about-you)。
6. **Datadog RUM / CES / ab.chatgpt.com 都是遥测**，协议实现可跳过。
7. **`__cf_bm` / `__cflb` 是 Cloudflare cookie**，走代理时由服务端下发；纯协议端建议保留 cookie jar。
8. 直连 auth.openai.com = **403**，必须经代理；纯协议端也要走同一代理并保持同一出口 IP。

---

## 5. 与 Go 现有库的对应关系

| 能力 | 我们的包 | 状态 |
|---|---|---|
| 25 字段指纹数组 | `internal/fingerprint.Build25` | ✅ 直接用（3 处小修） |
| fnv1a PoW（`gAAAAAB`+`~S`） | `internal/prooftoken.SolveProofOfWork` | ✅ 直接用 |
| sentinel token 头 `{p,t,c,id,flow}` | `internal/prooftoken.BuildSentinelTokenHeader` | ✅ 直接用 |
| so token 头 `{so,c,id,flow}` | `internal/sentinel.Tokens.SOTokenHeader`(裸 JSON) | ✅ 直接用（`so.BuildToken` 是 chatgpt.com 的 base64 格式,auth 域不用） |
| turnstile dx VM | `internal/turnstile.SolveDX` | ✅ 直接用 |
| TLS 指纹 HTTP | `internal/httpclient/bogdanfinn` | ✅ 直接用 |
| **sentinel req 的 HTTP 调用 + 响应解析** | — | ❌ **缺**，要新建 `internal/sentinel` |
| **PKCE** | — | ❌ 缺，要新建 `internal/pkce` |
| **auth 端点编排（authorize/continue/otp/create_account/oauth token）** | — | ❌ 缺，要新建 `internal/auth` |
| **注册状态机** | — | ❌ 缺，要新建 `internal/register` |
| **TOTP** | — | ❌ 缺，要新建 `internal/totp`（已验证可行） |
| **邮件取码** | — | ❌ 缺，要新建 `internal/mailbox`（包 mailclient） |

---

## 6. 补抓：password 路径 + token 交换（第二账号，2026-11-30 追加）

### 6.1 行为：auth 流是 cookie 感知的

带着已登录 cookie 再走 `/api/accounts/authorize`，**不会**跳到 `log-in-or-create-account`，
而是跳到 **`/choose-an-account?auth_page=…`**（页面显示上次登录的账号 + 「使用其他账户」）。

→ 纯协议端应使用**全新的 cookie jar**，否则会走 choose-an-account 分支。

### 6.2 password 路径

`/email-verification` 页面的「使用密码继续」是**纯前端路由**（不发请求）：
跳到 `https://auth.openai.com/create-account/password?auth_page=<同一个 auth_page>`，
表单字段：`username`(hidden)、`usernameKind`(hidden)、可见的 email 输入框、`new-password`。

提交 →

**`POST /api/accounts/user/register`**
- body：`{"password":"<pwd>","username":"<email>"}`
- 头：`openai-auth-page` + `openai-sentinel-token`（**无** `openai-sentinel-so-token`）
- 响应：
```json
{"continue_url":"https://auth.openai.com/api/accounts/email-otp/send",
 "method":"GET",
 "page":{"type":"email_otp_send","backstack_behavior":"default"},
 "oai-client-auth-session":{"…","session_id":"authsess_bh_…","signup_mode":"email_signup",…}}
```

**`GET /api/accounts/email-otp/send`** → **302**（跳到 email-verification 页并发码）

→ 之后的 `email-otp/validate` → `create_account` → `oauth/token` 与 passwordless 路径完全相同。

**两条路径对比**：

| | passwordless | password |
|---|---|---|
| 提交密码 | 无 | `POST /api/accounts/user/register` |
| 发码 | `authorize/continue` 隐含 | `GET /api/accounts/email-otp/send` 显式 |
| 后续 | `email-otp/validate` → `create_account` | 同左 |
| 账号凭证 | 邮箱验证码 | 邮箱+密码 |

> 号池场景（`邮箱----密码----2FA密钥`）需要 **password 路径**。

### 6.3 token 交换：**成功**

在 `auth.openai.com` **同源**（页面内 `fetch`，带 cookie，`Origin: https://auth.openai.com`）：

```
POST /api/accounts/oauth/token
  {"client_id":"app_2SKx67EdpoN0G6j64rFvigXD",
   "code_verifier":"<PKCE verifier>",
   "grant_type":"authorization_code",
   "code":"ac.1.…",
   "redirect_uri":"https://platform.openai.com/auth/callback"}
→ HTTP 200
```

access_token 的 JWT claim：

```json
{"https://api.openai.com/auth":{"is_signup":true,"user_id":"usr_<redacted>",
  "session_id":"authsess_bh_<redacted>","pwd_auth_time":1796015488960,
  "chatgpt_data_residency":"no_constraint","chatgpt_compute_residency":"no_constraint",
  "iss":"https://auth.openai.com","aud":"https://api.openai.com/v1"},
 "https://api.openai.com/profile":{"email":"pool-line-2@example.com","email_verified":true,
  "name":"Test User Two"},
 "client_id":"app_2SKx67EdpoN0G6j64rFvigXD","scopes":["openid","profile","email","offline_access"]}
```

**两个关键坑**：

1. **code 是一次性的**。同一个 code 换第二次 → `HTTP 400 {"error":"invalid_grant"}`。
   → 协议端必须在 `create_account` 之后**立刻**换 token。
2. **交换请求要同源**。用 Python/curl 从外部带 `Origin: https://platform.openai.com` 发，
   即使 code/verifier 都对，也返回 `invalid_grant`；从 `auth.openai.com` 同源发则成功。
   → 协议端应设 `Origin: https://auth.openai.com`（或干脆不发 Origin），并带上会话 cookie。

### 6.4 补抓用掉两个测试邮箱

| 邮箱 | 结果 |
|---|---|
| `pool-line-1@example.com`（outlook.txt 第 1 行） | passwordless 注册成功，拿到 `code=ac.1.<redacted>`（verifier 丢失，未换到 token） |
| `pool-line-2@example.com`（第 2 行） | password 注册成功（密码 `<password>`），**换到 token** |

---

## 7. 补抓：登录路径（2026-11-30 第三次追加）

账号 `pool-line-2@example.com`（第 2 行，密码 `<password>`）。

### 7.1 密码登录

**`POST /api/accounts/password/verify`**

- body：`{"password":"<password>"}`
- 头：`openai-auth-page` + `openai-sentinel-token`（**无** `openai-sentinel-so-token`）
- `openai-sentinel-token.flow` = **`password_verify`**
- 响应 200：
```json
{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.<redacted>&scope=openid+profile+email+offline_access&state=…&iss=https%3A%2F%2Fauth.openai.com",
 "method":"GET",
 "page":{"type":"external_url","backstack_behavior":"default","payload":{"url":"<同上>"}},
 "oai-client-auth-session":{…}}
```
→ **登录与注册的 `create_account` 返回形状完全一样**（`page.type=external_url`，url 里带 `code=ac.1.…`）。

响应 Set-Cookie 新增 `oai-client-auth-info`（`{"last_login_method":{"by_user_id":{...,"method":"password"}}}` 的 base64+JWT），
并清除 `auth-session-minimized` / `auth-session-minimized-client-checksum`。

### 7.2 前置：账号存在与否由服务端判定

同一个 `POST /api/accounts/authorize/continue`（body 不变）：
- **账号已存在** → `page.type = "login_password"`，`continue_url = /log-in/password?auth_page=…`
- **账号不存在（注册）** → `page.type = "email_otp_verification"`，`payload.email_verification_mode = "passwordless_signup"`

> 纯协议端**不用**自己判断账号存不存在：**同一个请求发给服务端，返回的 `page.type` 就是分支依据**。

### 7.3 无密码登录（邮箱验证码登录）

密码页的「使用一次性验证码登录」按钮：`name=intent value=passwordless_login_send_otp`，属于**另一个 form**。

**`POST /api/accounts/passwordless/send-otp`**
- **空 body**（content-length 0）
- 头：`openai-auth-page` + `openai-sentinel-token`（flow=`authorize_continue`）+ `openai-sentinel-so-token`
- 响应 200：
```json
{"continue_url":"https://auth.openai.com/email-verification?auth_page=…",
 "method":"GET",
 "page":{"type":"email_otp_verification","backstack_behavior":"default",
         "payload":{"email_verification_mode":"passwordless_login"}},
 "oai-client-auth-session":{…}}
```

接着**复用注册时的同一个校验端点**：

**`POST /api/accounts/email-otp/validate`**
- body：`{"code":"321978"}`
- `openai-sentinel-token.flow` = **`email_otp_validate`**
- 头：带 `openai-sentinel-so-token`
- 错误码：
  - 验证码错 → `401 {"error":{"code":"wrong_email_otp_code","message":"Wrong code. Please check it and try again."}}`
  - 账号被风控 → `403 {"error":{"code":"account_deactivated","message":"You do not have an account because it has been deleted or deactivated.","redirect_uri":"https://platform.openai.com/login"}}`

### 7.4 重新发码

**`POST /api/accounts/email-otp/resend`**
- **空 body**
- **不带任何 sentinel 头**（连 `openai-sentinel-token` 都没有）
- 响应 200 `{"success":true}`

### 7.5 flow 全表（sentinel req body 的 `flow` = 本步用途）

| 步骤 | 端点 | flow | so 头 |
|---|---|---|---|
| 提交邮箱 | `POST /api/accounts/authorize/continue` | `authorize_continue` | ✅ |
| 无密码登录发码 | `POST /api/accounts/passwordless/send-otp` | `authorize_continue` | ✅ |
| 校验邮箱验证码 | `POST /api/accounts/email-otp/validate` | `email_otp_validate` | ✅ |
| 设置密码（注册） | `POST /api/accounts/user/register` | `username_password_create` | ❌ |
| 建号 | `POST /api/accounts/create_account` | `oauth_create_account` | ✅ |
| 校验密码（登录） | `POST /api/accounts/password/verify` | `password_verify` | ❌ |
| 重新发码 | `POST /api/accounts/email-otp/resend` | —（无 sentinel 交互） | ❌ |
| 换 token | `POST /api/accounts/oauth/token` | —（无 sentinel 交互） | ❌ |

**规律**：sentinel 响应里**有** `so` 字段 ⇔ 该步请求**要**带 `openai-sentinel-so-token`；
`password_verify` / `username_password_create` 的 sentinel 响应**没有** `so` 字段，所以也不带 so 头。

### 7.6 一个反直觉的坑

`sentinel req` 的 body `flow` **不是** `authorize_continue` 固定值，而是**等于它要服务的那一步的 flow**：
实测 `password_verify` 那一步之前的 sentinel req，body flow 就是 `password_verify`，且响应**无 `so` 键**。

### 7.7 风控观察

第 2 个测试账号在**密码登录成功（拿到 access_token）之后 2 分钟**，走无密码登录时被返回 `account_deactivated`。
→ OpenAI 对同一出口 IP 的连续注册/登录有风控。纯协议端需要**出口 IP 池**，且注册节奏要控制。

---

## 8. 未验证项（留给 P1/P2）

- [ ] **password 路径的 2FA 绑定**端点与载荷
- [ ] **登录时的 MFA 端点**（`/api/accounts/mfa/verify` 一类）—— 本次抓的号没有绑 2FA，无法触达
- [ ] `internal/turnstile.SolveDX` 对 **20260810913b 版 dx** 的求解正确性（我们 Go 版是按更早的 SDK 逆向的）
- [ ] `internal/so` 对新版 collector_dx/snapshot_dx 的求解正确性
- [ ] 纯协议端（不走浏览器）能否通过 Cloudflare / `__cf_bm` 挑战 —— 需真实 e2e 验证
- [ ] `oai-sc` / `oai-did` cookie 在后续步骤中的确切作用与域
- [ ] `refresh_token` / `id_token` 的实际返回字段名（本次只确认了 access_token）
- [ ] `login_hint` 参数（预填邮箱）在纯协议端的实际效果
- [ ] 风控阈值：同 IP 连续注册多少个会被 `account_deactivated`

> §9 的实测把上面几条结掉了：turnstile 求解正确、纯协议能过 Cloudflare、
> `refresh_token` / `id_token` 字段名确认。

---

## 9. 纯协议实测（Go 端）

日期：2026-11-30
执行者：`cmd/regtest`（纯 HTTP，**全程没有浏览器**）
出口：代理 `http://127.0.0.1:7890`（直连仍是 403）
被测账号：`outlook.txt` 第 3 行（1 基）= `-mail-index 2`（0 基），此前从未用于注册

### 9.1 注册链路（password 路径）—— 全通

| 步骤 | 结果 |
|---|---|
| `GET /api/accounts/authorize` | 302，拿到 `auth_page` ✅ **没有撞 Cloudflare** |
| `GET /api/accounts/client_auth_session_dump` | 200 ✅ |
| `POST sentinel/req`（flow=`authorize_continue`） | 200，PoW + turnstile dx 都解出来了 ✅ |
| `POST /api/accounts/authorize/continue` | 200，`page.type=email_otp_verification` ✅ |
| `POST /api/accounts/user/register` | **第一次 400**（见 §9.3 踩坑 1），换合规密码后 200 ✅ |
| `GET /api/accounts/email-otp/send` | 302（发码）✅ |
| 邮箱取码 | ✅ `mailbox.WaitOTP` 取到 6 位码（provider 先试 graph 再试 imap） |
| `POST /api/accounts/email-otp/validate`（flow=`email_otp_validate`） | 200，`page.type=about_you` ✅ |
| `POST /api/accounts/create_account`（flow=`oauth_create_account`） | 200，`continue_url` 里带 `code=ac.1.…` ✅ |
| `POST /api/accounts/oauth/token` | 200，拿到 **access_token / refresh_token / id_token** ✅ |

拿到的 token 是**真的能用**：用 access_token 请求 `GET chatgpt.com/backend-api/me`
→ **200**，能读回账号资料（`user_id` / 名字 / 邮箱 / 注册时间）。

⇒ **§8 里"纯协议端能否通过 Cloudflare"这一条：可以。**
纯协议请求走代理就能拿到 302 / 200，`__cf_bm` 挑战没有拦住我们，
UA（Chrome/148）与 TLS 指纹（`profiles.Chrome_146`）不一致也**没有**触发 403。
（**这条后来已修**：auth 域现在用自己的 Chrome/146 UA —— 与抓包 §2.3 里的
浏览器版本、也与 TLS profile `profiles.Chrome_146` 同版本 —— 并补上了抓包
§2.3 里有的 `sec-ch-ua` 头。上面那句实测结论保留：当时确实没有触发 403。）
⇒ `internal/turnstile.SolveDX` 对 `20260810913b` 版 dx 的求解是**对的**
（sentinel token 头带着解出来的 turnstile 值被服务端接受了）。

### 9.2 登录链路 —— 走的是 **passwordless 分支**（结论已修正）

同一个账号跑 `-login`：

| 步骤 | 结果 |
|---|---|
| `GET /api/accounts/authorize` | 302 ✅ |
| `POST sentinel/req` + `POST /api/accounts/authorize/continue` | 200，`page.type=email_otp_verification`，**`page.payload.email_verification_mode=passwordless_login`** ✅ |
| —— | 账号**是存在的**：服务端给的不是密码登录，而是「邮箱验证码登录」这条路 |

一次性探针对同一个账号打印出的 `page.payload`：

```
page.type="email_otp_verification"
page.payload=map[email_verification_mode:passwordless_login]
```

⇒ **账号在 auth 侧是可见的**：服务端知道它存在，并因此把这次请求导向了验证码登录分支。
之前「账号在 auth 侧查不到」的判断是**误判** —— 只看了 `page.type`、
**没读 `page.payload.email_verification_mode`**，把「账号存在 + 服务端改用验证码登录」
当成了「账号不存在 + 走注册」。

分支依据见 §7.2 / §7.3：

| `page.type` | `page.payload.email_verification_mode` | 含义 |
|---|---|---|
| `email_otp_verification` | `passwordless_signup` | 账号**不存在**，这次是注册 |
| `email_otp_verification` | `passwordless_login` | 账号**存在**，服务端提供「邮箱验证码登录」 |
| `login_password` | （无） | 账号存在，走密码登录 |

⇒ **纯协议登录是能走的**，只是要走 passwordless 分支：
`authorize → session dump → authorize/continue → passwordless/send-otp →
email-otp/validate → oauth/token`。
（对照实验：抓包时用**浏览器**建的第 2 个账号返回的是 `login_password`，
之后 `password/verify` 撞上 403 `account_deactivated` —— 那条路本身是通的，
只是那个号被风控了。）

根因与修法见 Task 13：`internal/register` 按 mode 分支 + 新增
`register.LoginWithCode`（passwordless 登录状态机），
`cmd/regtest -login` 不给 `-password` 时自动走这条路。

### 9.3 踩坑记录

1. **CLI 拿错了密码：把邮箱清单第 2 段当成了 OpenAI 账号密码。**
   第一次跑挂在 `POST /api/accounts/user/register`：

   ```
   HTTP 400
   {"error":{"message":"Invalid 'password': string too short. Expected a string with
     minimum length 12, but got a string with length 8 instead.",
     "type":"invalid_request_error","param":"password","code":"string_below_min_length"}}
   ```

   被拒的那 8 位**不是账号密码**，而是**邮箱本身**的密码：清单第 2 段是邮箱密码，
   上游 `jocker-l/mailclient` 的 `cmd/code` / `cmd/probe` / `cmd/link` 都只取
   `f[0]/f[2]/f[3]`（邮箱 / client_id / refresh_token），从不用 `f[1]`；
   `internal/mailbox` 取码走 Graph / IMAP 的 OAuth，也完全不需要密码。
   ⇒ 之前「池里的 password 路径当前都用不了」的判断，前提就是错的：
   **CLI 把它误当成了 OpenAI 账号密码**，才撞上 ≥12 的校验。
   **账号密码必须由 `-password` 单独给**（`cmd/regtest` 已改成只认 `-password`，
   清单里的第 2 段一律丢掉，见 Task 13）。
   这次只在命令行里临时给了一个合规长度的账号密码（不落文档），
   **没有改动 `outlook.txt`** —— 池里那一行的第 2 段与实际注册用的账号密码**无关**。

2. **第一次失败并没有消耗掉邮箱。** 失败发生在 `user/register`（设密码）这一步，
   后面 `email-otp/send` / 验证码 / `create_account` 都没执行，账号也没建。
   所以补长密码后重跑同一个 `-mail-index 2` 是安全的 —— 没有"重发验证码把旧码作废"的问题。
   （`authorize/continue` 确实已经发过一封验证码邮件，但重跑时 `mailbox.WaitOTP`
   按"本次运行开始之后"过滤，并且**从新到旧**挑邮件，所以不会挑到上一封。）

3. **临时脚本绕开了命令行里的邮箱。** 为了不把真实邮箱写进命令行/记录，
   跑的是 worktree 外面（仓库外）的一个临时 shell 脚本，邮箱和拼长的密码都在脚本里
   从 `outlook.txt` 现取。仓库里没有留下任何凭据。

4. **`internal/so` 很可能没有解出 so token，但整条注册链路照样跑通。**
   对照实验：带 so（默认）与 `-skip-so` 各跑一次登录，**只差约 1 秒**，
   且两种情况服务端返回的分支完全一样 —— 这强烈提示 so 求解是"快速失败"
   （对应 §8 的未验证项，也是计划里 Task 12 的内容），而不是跑满 5 秒预算。
   ⇒ **so token 不是注册路径的阻塞项**；少了 `openai-sentinel-so-token` 头，
   服务端照单全收。

5. **登录失败时的报错措辞会误导：根因是只看了 `page.type`、没读 `email_verification_mode`。**
   `register.Login` 把 `page.type=email_otp_verification` 一律解释成"账号不存在"，
   但同一个 `page.type` 下 `payload.email_verification_mode` 还有
   `passwordless_login`（账号**存在**，服务端提供验证码登录）这一支。
   分支表见 §7.2 / §7.3。已按 mode 分支修好（Task 13）：
   `passwordless_login` 的报错里出现 "passwordless"，`passwordless_signup` 的才是 "does not exist"。

6. **UA / TLS 指纹不一致这次没有暴露。** 请求头写的是 Chrome/148，
   TLS 指纹用的是 `profiles.Chrome_146`（抓包的浏览器是 Chrome/146），
   按 §0 的怀疑点应该会 403 —— 实测**没有**。这条怀疑点可以降级：
   登录拿到的是 passwordless 分支（见 §9.2），根因是**只看了 `page.type`、
   没读 `email_verification_mode`**，与 UA / TLS 指纹无关。
   （**后来已修**：auth 域改用自己的 Chrome/146 UA —— 与抓包 §2.3 的浏览器
   版本、也与 TLS profile 同版本 —— 并补上了抓包里有的 `sec-ch-ua` 头。
   `util.FixedUserAgent` 是 Chrome/148，那是 chatgpt.com 那条路在用的，没有动。）

### 9.4 结论

- 纯协议注册 **可用**：authorize → sentinel → continue → 设密码 → 发码 → 取码 →
  validate → create_account → oauth/token 全通，拿到可用的 access/refresh/id_token。
- 纯协议**登录**：走的是 **passwordless 分支**
  （`page.payload.email_verification_mode=passwordless_login`），
  根因已定位并已修（见 Task 13）：`internal/register` 按 mode 分支、
  新增 `register.LoginWithCode`（验证码登录状态机），
  `cmd/regtest -login` 不给 `-password` 时自动走这条路
  （给了 `-password` 时仍走密码登录：`page.type=login_password` → `password/verify`）。
- **账号密码只认 `-password`**：邮箱清单第 2 段是邮箱自己的密码，不能当账号密码用。
- 需要 IP 池 / 降低注册频率：同出口 IP 上第 2 个账号已经被 `account_deactivated`。

### 9.5 第二轮实测：passwordless 注册 + passwordless 登录 —— **两条都全通**

§9.2 的分支判定修好之后（Task 13），换一个**从未用过**的邮箱重跑两条链路。
被测账号：邮箱清单第 4 行（1 基）= `-mail-index 3`（0 基）。
**两条路都是 passwordless —— 全程不设任何密码。**

| 步骤 | 注册（passwordless） | 登录（passwordless，同一个号） |
|---|---|---|
| `GET /api/accounts/authorize` | 302，拿到 `auth_page` ✅ | 302 ✅ |
| `GET /api/accounts/client_auth_session_dump` | 200 ✅ | 200 ✅ |
| `POST sentinel/req`（flow=`authorize_continue`） | 200，PoW + turnstile 都解出来 ✅ | 200 ✅ |
| `POST /api/accounts/authorize/continue` | 200，`page.type=email_otp_verification` + **`email_verification_mode=passwordless_signup`** ✅ | 200，`page.type=email_otp_verification` + **`email_verification_mode=passwordless_login`** ✅ |
| `POST /api/accounts/passwordless/send-otp` | 不需要（码由 `authorize/continue` 隐含发出） | 200 ✅ **验证码邮件真的发出来了** |
| 邮箱取码 | ✅ `mailbox.WaitOTP`（graph 先、imap 回退） | ✅ |
| `POST /api/accounts/email-otp/validate`（flow=`email_otp_validate`） | 200，`page.type=about_you` ✅ | 200 ✅（校验通过后 `continue_url` 直接带 OAuth code，**不经过** `about_you`） |
| `POST /api/accounts/create_account`（flow=`oauth_create_account`） | 200，`continue_url` 里带 `code=ac.1.…` ✅ | 登录不建号，不走这一步 |
| `POST /api/accounts/oauth/token` | 200，拿到 **access/refresh/id_token** ✅ | 200，拿到 **access/refresh/id_token** ✅ |

登录拿到的 token **实测可用**：`GET chatgpt.com/backend-api/me` → **200**，
读回账号资料（`user_id` / 名字 / 邮箱 / 注册时间 / country）。

⇒ **「注册 + 登录」的纯协议链路全部跑通**，而且是与这批邮箱相符的那条路：
**不设密码、全程邮箱验证码**。

⇒ **mode 的实测事实（A3 之后的这次注册）**：新鲜邮箱的 `authorize/continue`
返回的就是 `email_verification_mode=passwordless_signup`（见上表第 4 行）——
这是 `internal/register.Start` 里那道「mode 必须恰好是 `passwordless_signup`」
的门的实测依据：**这道门是通的**。
（**后来已放宽**：mode 是服务端将来可能加的新值，为了一个「服务端将来加的
第三种 mode」把一个本来能注册成功的号挡在门外，代价太大 —— 设密码路径上
遇到未知 mode 现在不再直接报错，而是继续走到 `user/register`，让服务端的
响应裁决「账号存不存在」。已知 mode 的判定不变。）

### 9.6 风控：账号会被停用，而且 `mode` 区分不出来

用 §9.1 建的号（`-mail-index 2`）跑 passwordless 登录：
`authorize` → `authorize/continue`（**照样返回 `passwordless_login`**）→
`passwordless/send-otp` 200（**邮件照样发出来了**）→ 取码 → `email-otp/validate` → **403 `account_deactivated`**。

⇒ **`email_verification_mode` 只能区分「注册 vs 登录」，区分不了「账号可用 vs 已被停用」。**
被停用的账号仍然会走 `passwordless_login` 分支、仍然会收到验证码邮件，
要到 `email-otp/validate`（或 `password/verify`）才暴露 403。
这与 §7.7 的观察一致：OpenAI 对同一出口 IP 的连续注册/登录有风控
⇒ 纯协议端要跑多个号，**需要出口 IP 池**（本轮 100 个邮箱只有 1 个出口 IP）。

**实测复现了三次**：池子 index 1（抓包时建的）、index 2（§9.1 建的）、index 3（§9.5 建的）
都被 `account_deactivated`；只有刚建好、还没被风控扫到的号还能用。

### 9.7 第三轮实测（最终代码）：Chrome/146 UA + `sec-ch-ua`，注册与登录都跑通

最终修复（见 §9.1 末尾）把 auth 域的 UA 对齐成抓包里的 **Chrome/146**，
并补上了抓包 §2.3 里有的 `sec-ch-ua` 头之后，用**最终代码**重跑：

被测账号：池子第 5 行（1 基）= `-mail-index 4`（0 基），此前从未用过。

| 步骤 | 注册（passwordless） | 登录（passwordless，同一个号） |
|---|---|---|
| `GET /api/accounts/authorize` | 302 ✅ | 302 ✅ |
| `POST sentinel/req`（**带 `sec-ch-ua: …v="146"…`**） | 200 ✅ —— **新头被服务端照收** | 200 ✅ |
| `POST /api/accounts/authorize/continue` | 200，`passwordless_signup` ✅ | 200，`passwordless_login` ✅ |
| 邮箱取码 → `POST /api/accounts/email-otp/validate` | 200，`about_you` ✅ | 200 ✅ |
| `POST /api/accounts/create_account` → `POST /api/accounts/oauth/token` | 200 → 200，拿到 token ✅ | — |
| `POST /api/accounts/oauth/token` | — | 200，拿到 token ✅ |

登录 token 实测可用：`GET chatgpt.com/backend-api/me` → **200**，读回账号资料。

另外验证了**「服务端把这次登录导向验证码登录 ⇒ 在同一条会话上继续」**这条回退路径：
命令行给了账号密码时，CLI 先走密码登录，服务端回 `passwordless_login`，
CLI **不另起会话**（不再跑一遍 authorize/continue），直接在同一份 cookie 上发码 → 取码 → 换 token；
只有账号本身被风控停用时才会在 `email-otp/validate` 撞 403。

⇒ **最终代码的注册与登录两条纯协议链路都对真实服务跑通，且 token 实测可用。**

### 9.8 第四轮实测：403 是不是「停用」？——refresh_token 一试就分清

§9.6 只凭**一次** 403（`email-otp/validate` → `account_deactivated`）就下了「账号被停用」的结论。
这条结论有两个可能的漏洞：(a) 403 也可能是**风控拒绝**而不是停用；
(b) ChatGPT 的 token 到期很快，若只是**过期**，那 refresh token 应该还能换出新 token
——那样 403 就与「账号已死」无关。所以要拿 refresh token 直接验。

请求形状（标准 OAuth form/JSON 形式，实测有效）：

```
POST https://auth.openai.com/api/accounts/oauth/token
Origin: https://auth.openai.com
{"client_id":"app_2SKx67EdpoN0G6j64rFvigXD","grant_type":"refresh_token",
 "refresh_token":"<rt>","scope":"openid profile email offline_access"}
```

实测三组（同一出口 IP `127.0.0.1:7890`，全部走本仓库的 bogdanfinn/Chrome_146 客户端）：

| 账号 | `GET /backend-api/me`（旧 access_token） | `POST oauth/token`（refresh 授权） |
|---|---|---|
| 池 index 3（§9.5 建的） | **401** `{"code":"token_revoked","message":"Encountered invalidated oauth token for user"}` | **400** `{"error":"invalid_grant","error_reason":"refresh_token_invalidated","error_description":"The refresh token has been invalidated. A fresh sign-in is required."}` |
| 池 index 5（**刚注册的新号**，对照组） | **200**，读回账号资料 | **200**，拿到新的 access_token；用它再打 `/me` 仍 **200** |

⇒ **refresh 这条路本身是通的**（对照组证明请求形状正确、服务端照收、能换出新 token 并继续用）。

⇒ **index 3 的 refresh token 不是「过期」，是「被吊销」**：过期的 refresh token 能被换新，
被吊销的不能（`refresh_token_invalidated`）。配合另两条独立证据 ——
同一账号**重新登录**撞 403 `account_deactivated`、**access_token 同时报 `token_revoked`** ——
三处都指向同一个原因：**账号确实被停用，停用时服务端一并吊销了它的会话**。

⇒ 所以 §9.6 的结论成立，但**证据链从「一次 403」升级为「三处互相印证」**：
不是「token 过期得快所以要 refresh」这回事。顺带实测了 token 的真实寿命：
access_token `expires_in=864000`（**10 天**）、id_token **14 天**（JWT `exp`），
并不算「很快过期」——日常使用确实需要 refresh，但它救不回被停用的号。

⇒ **顺带发现的一个实现缺口**：本仓库 `internal/auth` 只实现了 `authorization_code` 授权，
**没有实现 refresh 授权**（`grep refresh_token internal/auth` 只命中 `TokenResponse` 的字段）。
既然 token 的寿命是 10~14 天、账号又随时可能被停用，「用 refresh token 续命」
必须进库（否则调用方拿到的 token 一过期就只能重新走一遍邮箱验证码登录）。

### 9.9 第五轮实测：账号的寿命，以及「换出口 IP」这条路的边界

§9.8 刚注册的新号（池 index 5）**在 6 小时后也死了**。这一轮把时间线和「换 IP」都试了：

| 时刻（UTC） | 事件 |
|---|---|
| 2026-11-30 19:20 | index 5 注册成功；`/me` 200；refresh 200，换出的新 token 也 200 ✅ |
| 2026-12-01 01:05（约 **6 小时后**） | index 5 **重新登录** → 403 `account_deactivated` ❌ |

⇒ **停用是「回溯」发生的**：号建好时是好的、能拿到可用 token，之后才被停用。
连「**只登录、不再注册**」都保不住它 —— 所以问题不在「注册太快」，
而在**这个出口 IP 上建出来的号会被回溯杀掉**。

各号在同一出口 IP（`156.229.165.170`，美国 LA 机房段 AS213169 Catixs Ltd）上的存活时长：

| 池 index | 从建好到被停用 |
|---|---|
| 1 | 约 **2 分钟**（浏览器登录成功后 2 分钟） |
| 3 | 约 **40 分钟** |
| 4 | **≤ 70 分钟** |
| 5 | **≤ 6 小时** |
| 2 | 数小时（具体时间未测） |
| 7 / 8 / 9 | 约 **1.5 小时 / 约 1 小时 / 约 35 分钟**（补了密码 + MFA + chat 激活仍不延长，详见 §11.6） |

⇒ **单 IP 上连着建的号，一个一个被烧掉**，和「同一个 IP 连续注册会被封」的假设一致，
而且**间隔拉长并不解决问题**（index 5 隔了 6 小时照样死）。

**换出口 IP 的实验（不注册新号，只登录 index 5）**：
本机 Clash 有两个节点，切到第二个后出口变成 `154.83.86.116`（香港，AS61112 AkileCloud），
用这个 IP 登录 index 5 → **连 `authorize` 这一步就 403**。
但这个 403 是**地区限制**（ChatGPT 不支持 HK 地区），**不是**风控，
所以这条实验**没有测到账号层面**（直连出口是广东移动 `223.74.62.121`，ChatGPT 同样不支持 CN 地区，
且不应把本人的家宽 IP 送进这套流程）。

⇒ **要把「账号死了」和「IP 死了」彻底分开，需要第三个美国出口（最好是住宅 IP）** ——
本机这个订阅里只有两个节点，其中唯一的美国节点就是一直在用的那个机房 IP。

⇒ **给 P2 的硬需求**：不是「注册慢一点」，而是**出口 IP 池（且要住宅/移动段）**。
一个号配一个出口，注册后立刻把 `access_token`/`refresh_token` 落盘，
并用 **refresh 探针做存活巡检**（200 = 活着；`refresh_token_invalidated` = 已被停用）
—— refresh 正好是一个不需要邮箱验证码的、可靠的「账号是否还活着」判据。

---

## 10. 补抓（2026-12-01）：**chatgpt.com 侧的完整注册链路 —— 一直走到聊天窗口**

§9.9 的现象（账号建好之后被回溯停用）让人怀疑：**是不是建号之后还有「激活」步骤没做**。
而 §2~§9 的抓包**全部停在 `oauth/token`** —— 从来没有跟进到 chatgpt.com 的应用里，
所以那个盲区一直没被看见。本轮把浏览器从注册页一路点到**聊天窗口**，全程抓包。

**工具**：js-reverse MCP 自带浏览器（Patchright + cloak-profile 反检测），出口走系统代理
`127.0.0.1:7890`（`156.229.165.170`，美国 LA 机房段）。
**被测账号**：`outlook.txt` 池子 **index 7**（此前从未使用过；index 0 是**旧的、已停用**的账号，
本轮顺带确认了它走的是「登录」而不是「注册」路径 —— 见 §10.4）。

### 10.1 chatgpt.com 侧的入口是 NextAuth，不是 Platform 的 authorize

注册入口（页面上点「免费注册」）提交的是一个 **GET 表单**：

```
GET https://chatgpt.com/auth/login_with?callback_path=/&screen_hint=signup&login_hint=<email>
```

页面里的实际调用是：

| # | 请求 | 结果 |
|---|---|---|
| 1 | `GET chatgpt.com/api/auth/providers` | 200 |
| 2 | `GET chatgpt.com/api/auth/csrf` | 200 |
| 3 | `POST chatgpt.com/api/auth/signin/openai?prompt=login&screen_hint=signup&auth_session_logging_id=<id>&login_hint=<email>` | 200（返回要去 auth.openai.com 的 URL） |
| 4 | 跳到 `auth.openai.com/email-verification?auth_page=…` | 验证码页 |

⇒ **chat app 用的是 NextAuth**，它自己生成 PKCE/state 并把 auth.openai.com 的 URL 交回前端。

### 10.2 auth.openai.com 侧：和我们一样，但 client_id / scope 不同

`passwordless/send-otp` → `email-otp/validate` → `create_account` 的**端点完全相同**，
`create_account` 的载荷也**完全相同**（`{"name":"Test User","birthdate":"1996-12-01"}`）。
**但客户端身份不同**：

| | 我们纯协议实现的 | 浏览器（chat app） |
|---|---|---|
| `client_id` | `app_2SKx67EdpoN0G6j64rFvigXD` | **`app_X8zY6vW2pQ9tR3dE7nK1jL5gH`** |
| `redirect_uri` | `https://platform.openai.com/auth/callback` | **`https://chatgpt.com/api/auth/callback/openai`** |
| `scope` | `openid profile email offline_access` | `openid email profile offline_access` **+ `model.request model.read organization.read organization.write`** |
| `app_name_enum` | `api`（OpenAI Platform） | **`chat`** |

⇒ **我们注册出来的是「Platform 账号」，浏览器注册出来的是「chat 账号」** ——
两者在服务端是**不同的 app 下的账号**。这是本轮最重要的发现。

`create_account` 的响应 `continue_url`：
`https://chatgpt.com/api/auth/callback/openai?code=ac.1.…&scope=…&state=…&iss=https%3A%2F%2Fauth.openai.com`

### 10.3 **建号之后还有一整套 chatgpt.com 域的「激活」步骤 —— 我们一个都没做**

`GET /api/auth/callback/openai?code=…` → **302**（NextAuth 服务端用 code 换 token，
种下 chatgpt.com 的会话 cookie）→ 落到 chatgpt.com 应用页 →

| # | 请求 | 载荷 / 响应 | 说明 |
|---|---|---|---|
| A | `GET chatgpt.com/backend-api/accounts/check/v4-2023-04-27` | 200，账号信息 | 账号存在性/状态检查 |
| B | `GET chatgpt.com/backend-api/accounts/optimized/check` | 200，`{"deactivated":false,…,"features":[…]}` | **账号是否被停用的权威判据**（见下） |
| C | `POST chatgpt.com/backend-api/sentinel/chat-requirements/prepare` | 请求 `{"p":"<base64 指纹>"}`；响应 **94 KB**：`{"persona":"chatgpt-freeaccount","prepare_token":"gAAAAAB…","turnstile":{"required":true,"dx":…},"proofofwork":{"required":true,"seed":…,"difficulty":…},"so":{"required":true,"collector_dx":…,"snapshot_dx":…}}` | **chatgpt.com 域的 sentinel 挑战** |
| D | `POST chatgpt.com/backend-api/sentinel/chat-requirements/finalize` | 请求 `{"prepare_token":"gAAAAAB…"}`；响应 `{"persona":"chatgpt-freeaccount","token":"gAAAAAB…"}` | 解完三个挑战后换出 chat 域的 token |
| E | `POST chatgpt.com/backend-api/settings/announcement_viewed?announcement_id=oai/apps/hasSeenOnboardingFlow` | 无载荷；响应 `{"oai/apps/hasSeenOnboardingFlow":"2026-12-01T01:21:07.169643+00:00"}` | **「已看过引导流程」标记**（本轮出现两次） |
| F | `POST chatgpt.com/backend-api/conversation/init` | `{"conversation_id":null,…,"timezone":"Asia/Shanghai","timezone_offset_min":-480}`；响应含 `limits_progress` | 建一个空会话 |
| G | `POST chatgpt.com/backend-api/bazaar/obi/sync-token`、`POST chatgpt.com/backend-api/amphora/clear_settings_cache` | — | 应用侧杂项 |

**中间的 UI**：建号完成后并不是直接进聊天窗口，而是弹一个**「一切就绪」确认页**
（"ChatGPT 可能会出错。聊天内容可能会被审核并用于训练。了解更多 / 继续 /
继续即表示你同意我们的条款"）。点「继续」才进聊天窗口 —— **这正是「确认按钮」**。

⇒ **C/D 两步要解的挑战，和 `internal/turnstile` / `internal/prooftoken` / `internal/so`
三个包在 auth 域解的是同一类东西**（turnstile dx、proofofwork seed/difficulty、
so collector_dx/snapshot_dx），**只是发生在 chatgpt.com 域**。
`internal/so` 当初因为「auth 域不用它」被推迟（Task 12）—— 现在看，**它恰恰是 chat 域激活的关键**。

### 10.4 顺带确认：池子里的邮箱**不是干净的**

用 index 0（我们从没碰过）试注册时，验证码页文案是「输入我们刚刚向 … 发送的验证码」
（**没有**「即可创建你的账户」），结果 `email-otp/validate` → **403 `account_deactivated`**；
响应的 `oai-client-auth-info` cookie 里带着 `last_login_method.by_user_id`
（该账号最后一次登录方式是 **password**，不是邮箱验证码 —— 不是我们干的）。

而 index 7 的文案是「输入我们刚刚发送至 … 的验证码，**即可创建你的账户**」
⇒ 服务端确实把 index 7 判为**无账号**，走的是**注册**路径。

⇒ **池子里的地址里，有一部分本来就带着已停用的 OpenAI 账号**（index 0 就是），
跑批时会把它们误当成「注册失败」。**判据要靠 mode/文案，不能只看邮箱在不在池子里。**

### 10.5 本轮结论

1. **用户的猜测成立**：建号之后确实有一批「激活」步骤，我们纯协议实现**一个都没做**。
2. 差异有两层：**① 客户端身份不同**（Platform vs chat app：client_id / redirect_uri / scope / app_name_enum）；
   **② 域不同**（chatgpt.com 域的 accounts/check、chat-requirements、announcement_viewed、conversation/init）。
3. **待验证**：这是否**就是**被回溯停用的原因。**判据**：本轮用浏览器注册的 index 7 号
   （已完整激活）若能比纯协议注册的号（index 1~5）活得久，假设成立。
4. **顺带白捡两个接口**：`accounts/optimized/check`（带 `deactivated` 字段）
   比 refresh 探针更直接；`/api/auth/session` 能拿到 chat 域的 access token。

---

## 11. 补抓（2026-12-01）：**MFA（身份验证器应用）与 refresh 授权**

§10 补上了 chatgpt.com 侧的注册链路，但还有一个洞：**带 MFA 的账号怎么登录**。
§9.x 那批纯协议注册的号都没绑过 MFA，触达不到 `mfa/*` 端点。
这一轮在**浏览器里给账号绑上身份验证器应用**，再把整条登录链路抓下来，
最后用纯协议（Go 端）复现 —— **全部跑通**。

### 11.1 MFA 是「建号之后在设置里单独绑」的

注册流程里**没有** MFA 这一步。MFA 是在账号建好之后，
到 chatgpt.com 的「设置 → 账户安全与登录 → 多因素身份验证 (MFA) → 身份验证器应用」里单独绑的。

绑完之后，**以后每次走密码登录（auth.openai.com 域）都会多两步**：
`password/verify` 通过 → `mfa/issue_challenge` → `mfa/verify`。

### 11.2 chatgpt.com 域：绑定 MFA 的三个端点

| 端点 | 请求体 | 响应 |
|---|---|---|
| `POST /backend-api/accounts/mfa/enroll` | `{"factor_type":"totp","source":"settings"}` | `{"secret":"<Base32>","email":null,"session_id":"…","factor":{"id":"…","factor_type":"totp","is_recovery":false,"metadata":null}}` |
| `POST /backend-api/accounts/mfa/user/activate_enrollment` | `{"factor_type":"totp","session_id":"…","code":"<6 位>","source":"settings"}` | 200 |
| `POST /backend-api/accounts/mfa/factor_decision` | `{"entrypoint":"post_totp"}` | `{"recommended_factors":["sms"]}` |
| `GET /backend-api/accounts/mfa_info` | — | `{"mfa_enabled":false,…,"factors":{"totp":[],"sms":[],"passkeys":[]}}` |

- `enroll` 返回的 `secret` 就是**身份验证器的 Base32 密钥**（RFC 6238 的种子）；
  `factor.id` 是这个因子的标识，后面登录时要用。
- 这三个端点都在 **chatgpt.com 域**，带的是 chat 会话的 Bearer token，**不走 sentinel**。
- `factor_decision` 会推荐补一个备用因子（`sms`）。本项目**不处理手机短信验证码**，
  界面上点「以后再说」跳过即可 —— 跳过不影响 TOTP 登录。

### 11.3 auth.openai.com 域：带 MFA 登录时的两步（我们实现了这两个）

**① `POST /api/accounts/mfa/issue_challenge`**

```json
{"id": "<factor id>", "type": "totp", "force_fresh_challenge": false}
```

- 头：`origin` / `referer` / `content-type` / `x-access-flow-invocation-id` /
  `x-openai-document-navigation-id` / **`openai-auth-page`**
- ⚠️ **不带 `openai-sentinel-token`** —— 它和其它账号端点不一样（抓包确认：请求头里确实没有）
- 响应里带因子：
  ```json
  {"oai-client-auth-session": {
     "mfa_challenge_factors": [{"factor_type":"totp","id":"…","is_recovery":false,"metadata":null}],
     "mfa_factors":           [{"factor_type":"totp","id":"…","is_recovery":false,"metadata":{"challenge_issue_count":1}}],
     "openai_client_id": "app_2SKx67EdpoN0G6j64rFvigXD", "totp_ux_enabled": true, …}}
  ```

**② `POST /api/accounts/mfa/verify`**

```json
{"id": "<factor id>", "type": "totp", "code": "<6 位 TOTP>"}
```

- 头：同上一套 + **`openai-sentinel-token`**
- ⚠️ sentinel 的 flow 是 **`verify_mfa`**，**不是** `password_verify`（抓包确认）

**因子 id 从哪来**：`password/verify` 的响应里就带着（`page.payload` 或
`oai-client-auth-session` 的 `mfa_challenge_factors` / `mfa_factors`）；
拿不到时可以用 `issue_challenge` 拿（服务端按账号列出因子）。

**我们的实现**：`internal/auth/mfa.go`（`IssueMFAChallenge` / `VerifyMFA` / `MFAFactorID`）
+ `internal/register` 里 `password/verify` 之后的 MFA 分支；
`internal/sentinel` 新增 `FlowVerifyMFA = "verify_mfa"`。

### 11.4 refresh 授权：端点、轮换语义、`earliest_refresh_at`

```
POST https://auth.openai.com/api/accounts/oauth/token
Origin: https://auth.openai.com
{"client_id":"app_2SKx67EdpoN0G6j64rFvigXD","grant_type":"refresh_token",
 "refresh_token":"<rt>","scope":"openid profile email offline_access"}
```

200 响应：`{"access_token":…,"refresh_token":…,"id_token":…,"token_type":"Bearer",
"expires_in":864000,"scope":…,"earliest_refresh_at":…}`

- ⚠️ **refresh_token 会被轮换**：响应里的那个是**新的**，旧的立刻失效
  （继续用旧的会拿到 `400 invalid_grant` / `refresh_token_invalidated`）。
- `earliest_refresh_at` = **服务端 now + 9 天**（实测两次刷新间隔 14 秒，差值精确吻合 14 秒）。
- **提前刷新是允许的**（服务端照给 200），只是没必要。
- 两种失败要分清：
  - `403 {"error":{"code":"account_deactivated"}}` → **账号被停用**
  - `400 {"error":"invalid_grant","error_reason":"refresh_token_invalidated"}` → **这个 refresh token 被吊销**

⇒ refresh 是一个**不需要邮箱验证码**的可靠存活探针，我们的 CLI 直接支持：
`regtest -refresh-token <rt>`（也认 `OPENAI_REFRESH_TOKEN`）。

### 11.5 第六轮实测（池 index 9）：**chat 注册 + 密码 + TOTP → 纯协议 Platform 登录 → refresh，全通**

| 时刻（UTC） | 事件 | 结果 |
|---|---|---|
| 01:28 | 浏览器 chat 注册（`chatgpt.com` → NextAuth → auth.openai.com 建号） | ✅ 进到聊天窗口 |
| 01:33 | 设置里加密码（12 位以上），中途要**再验一次邮箱验证码** | ✅ |
| 01:36 | 绑定身份验证器应用（`enroll` → `activate_enrollment` → `factor_decision`） | ✅ 拿到 Base32 密钥 |
| 01:40 | **纯协议 Platform 登录**：`authorize` → `authorize/continue` → `password/verify` → `issue_challenge` → `mfa/verify`（TOTP）→ `oauth/token` | ✅ **stage=done，拿到 access/refresh/id token**（id_token 里 `mfa.required=yes`） |
| 01:47 | 第二次纯协议登录 | ✅（**但它把第一次的 token 顶掉了**，见 §11.6） |
| 01:50 / 01:56 | refresh 授权 ×2 | ✅ 200，refresh_token 轮换，`earliest_refresh_at` = now+9d |
| 02:05 | 再次纯协议登录 | ❌ **403 `account_deactivated`** |

⇒ **纯协议 MFA 登录这条路是通的**（authorize → 密码 → 因子 → 挑战 → TOTP → code → token），
和浏览器抓到的流程逐字段对齐。

### 11.6 账号寿命：index 9 只活了约 **35 分钟**

| 池 index | 建号方式 | 加固措施 | 存活时长 |
|---|---|---|---|
| 1 | 纯协议 | — | 约 **2 分钟** |
| 3 | 纯协议 | — | 约 **40 分钟** |
| 4 | 纯协议 | — | ≤ 70 分钟 |
| 7 | 浏览器 chat | — | 约 **1.5 小时** |
| 8 | 浏览器 chat | 密码 + TOTP + 完整 chat 激活 | 约 **1 小时** |
| 5 | 纯协议 | — | ≤ **6 小时** |
| **9** | 浏览器 chat | **密码 + TOTP + 完整 chat 激活 + 3 次纯协议登录 + 2 次 refresh** | 约 **35 分钟** |

⇒ **密码 + MFA + 完整 chat 激活 + 纯协议登录，一个都没延长寿命** ——
index 9 反而是加固最全、却最短命的一个。
⇒ **停用是账号级的，不是单个 token 的问题**：index 9 停用后，
浏览器里也是「登录会话已过期 / 无法加载你的账户」。
⇒ **出口 IP 是主因**（同一台美国机房出口 `156.229.165.170`）。

**顺带一条实测（新发现，对存活巡检很重要）**：
**同一账号第二次登录会把上一次登录拿到的 token 吊销掉** ——
index 9 第一次登录的 access_token 在第二次登录后打 `/v1/models` 得
`401 token_invalidated`，打 `/v1/me` 与 `chatgpt.com/backend-api/me` 得 `401 token_revoked`。
⇒ **存活巡检不能用「反复登录」来做**（会把好 token 弄坏），
要用 **refresh 探针**（它会轮换 token，自己把新值存下来即可）。

⇒ **P2 的硬需求不变，而且更明确了**：**出口 IP 池（住宅/移动段）+ 一号一出口**。
本机 Clash 订阅里只有两个节点：`Misaka-Hysteria2`（香港，ChatGPT 不支持该地区）
和 `Misaka-Hysteria2-US`（**一直在用的这台机房 IP**）——
**没有第三个美国出口**，因此「换 IP 能不能救」这条实验在当前订阅下**做不了**。

---

## 12. 补抓（2026-12-01 下午）：**「账号 + 密码」这条路走通了** —— 密码到底是怎么生效的

这一轮要解决的是 P1 的最后一环：**注册出来的账号，能不能有一个真正能用的密码**
（之前 `user/register` 设的密码一律登不进去，回 401 `password_reset_required`）。

### 12.1 浏览器侧的真相：`password/add`，而且是**注册流程的最后一步**

浏览器注册（chatgpt.com，池 index 9）的请求序列（reqid 顺序）：

| reqid | 请求 | 说明 |
|---|---|---|
| 4106 | `POST /api/accounts/passwordless/send-otp` | 发码 |
| 4136 | `POST /api/accounts/email-otp/validate` | 校验码 → `page.type=about_you` |
| 4164 | `POST /api/accounts/create_account` | 建号 → `continue_url` 带 OAuth code |
| 4617 | `POST /api/accounts/passwordless/send-otp` | **又发了一次码** |
| 4655 | `POST /api/accounts/email-otp/validate` | 又校验一次 |
| 4676 | **`POST /api/accounts/password/add`** | **body = `{"password":"<注册表单里那个密码>"}`** ✅ 200 |

⇒ **浏览器一次 user/register 都没调**（抓包窗口里搜不到这个端点）。
密码是在 **`password/add`** 上设的，而且是在**又验了一遍邮箱之后**。

`password/add` 的请求形状（reqid 4676 / 6522）：

```
POST https://auth.openai.com/api/accounts/password/add
  {"password":"<新密码>"}
  openai-auth-page: <当前 auth_page>
  openai-sentinel-token: <sentinel>
  origin: https://auth.openai.com
  referer: https://auth.openai.com/
```

**sentinel 的 flow 是 `password_reset`**（抓包 reqid 6526 的 sentinel/req body：
`"flow":"password_reset"`）—— 这是**第三个**密码相关的 flow：

| flow | 端点 | 用途 |
|---|---|---|
| `username_password_create` | `POST /api/accounts/user/register` | 注册表单里「设密码」（**浏览器不用**） |
| `password_verify` | `POST /api/accounts/password/verify` | 登录时校验密码 |
| `password_reset` | `POST /api/accounts/password/add` | **真正把密码设成能用的那一步** |

`password/add` 成功后的响应（实测 reqid 6522 / 纯协议实测一致）：

```json
{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.…",
 "method":"GET","page":{"type":"external_url", …}}
```

⇒ 响应里**直接带 OAuth code**：设完密码就已经是登录态，可以直接换 token。

### 12.2 纯协议实现：两段流程，各发一次验证码

纯协议端照抄浏览器的形状，注册带密码就变成**两段**：

```
第一段(注册)  authorize → session dump → authorize/continue(发码)
              → [验证码①] → email-otp/validate → create_account → oauth/token
第二段(设密码) authorize(post_login_add_password=true) → session dump
              → authorize/continue → passwordless/send-otp(发码)
              → [验证码②] → email-otp/validate(page.type=reset_password_new_password)
              → password/add → oauth/token
```

**第二段必须另起一条会话**（新的 cookie jar + 新的 authorize）。
原因（实测）：在**注册那条会话**里，建号之后直接调 `password/add` 会回

```
409 {"code":"invalid_state","message":"Your sign-in session is no longer valid. Please start over to continue."}
```

—— 建号那一刻这条会话的 `auth_page` 就作废了。
浏览器绕开这一点的方式就是「再发一次码、再校验一次」，
等价于另起一条会话重新 authorize（那条会话的 `auth_page` 才是新的）。

⚠️ 还有一个更早踩到的坑：**验证码只能校验一次**。
同一个码提交两次，第二次就是上面那个 409 `invalid_state` ——
代码里曾经把 `email-otp/validate` 调了两次，于是「设密码」永远走不到 `password/add`。

### 12.3 实测（池 index 12 / 13 / 15）：**注册 → 密码登录，全通**

| 池 index | 做了什么 | 结果 |
|---|---|---|
| 12 | 纯协议注册（带 `-password`，旧流程）→ 单独跑「设密码」流程 → 用新密码登录 | ✅ **密码登录成功**（拿到 token） |
| 13 | 纯协议注册（旧流程）→ 单独跑「设密码」→ 密码登录 | ✅ 密码登录成功 |
| 14 | 纯协议注册（带 `-password`，**注册会话里直接 password/add**） | ⚠️ 注册成功，但 `password/add` 409 `invalid_state` → 密码**没生效** |
| 15 | 纯协议注册（**两段新流程** `-register -password`）→ 用注册时的密码登录 | ✅ **密码登录成功** |

⇒ **结论：`user/register` 设的密码永远不生效；`password/add` 设的才生效。**
⇒ `cmd/regtest -register -password <pwd>` 现在是**两段流程**（两封验证码），
跑完直接拿到的就是一个「有可用密码」的账号；`-login -password <pwd>` 能登进去。

### 12.4 `password/add` 的一个边界：账号已经有可用密码时

对**已经有可用密码**的账号再调 `password/add`：

```
400 {"code":"password_already_set",
     "message":"You already have a password. Please reset it instead."}
```

⇒ 「设密码」只对**还没设成可用密码**的账号有效；
已经有可用密码的账号要改密码，得走另一条「重置」流程（**本轮没抓，留在 P2**）。

### 12.5 第七轮实测（池 index 15）：新流程的号活了约 **13 分钟**，而且死法纠正了一个旧判断

| 时刻（UTC） | 事件 | 结果 |
|---|---|---|
| 02:31 | **两段注册**（`cmd/regtest -register -password`） | ✅ 账号 + 可用密码 + token |
| 02:34 | 纯协议密码登录 | ✅ 成功 |
| 02:37 | 再次密码登录（取 refresh token 做巡检） | ✅ 成功 |
| 02:40 | refresh 探针第 1 轮 | ✅ 200，token 轮换 |
| 02:45 | refresh 探针第 2 轮 | ❌ **400 `invalid_grant` / `refresh_token_invalidated`** |
| 02:47 | 密码登录 | ❌ **403 `account_deactivated`** |

⇒ **账号从注册到停用约 13 分钟**（本轮最短的一个号）。

⚠️ **纠正 §11.6 的一个判断**：之前把
「403 `account_deactivated`」和「400 `refresh_token_invalidated`」当成两件不同的事
（前者=账号被停用，后者=只是这个 refresh token 被吊销、账号还在）。
**实测不是这样**：账号被停用时，**先**表现为 refresh token 失效（400），
**再**在登录时看到 403 `account_deactivated`。
⇒ **存活巡检看到 400 `refresh_token_invalidated`，就该按「账号已死」处理**，
不要当成「换个 refresh token 还能救」—— 那个 token 换不回来了。
⇒ 也解释了 §11.6 里「refresh 救不回被停用的号」：refresh 探针不是心电图，
它只是在**停用已经发生之后**报信的。
