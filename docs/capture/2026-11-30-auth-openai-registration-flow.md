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
{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.AABn5VAtns_VdapB21R1t1kXo6A4eO2k-…&scope=openid+profile+email+offline_access&state=…&iss=https%3A%2F%2Fauth.openai.com",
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
{"https://api.openai.com/auth":{"is_signup":true,"user_id":"usr_41qRa7YREkZgNyzsOIZ0Cm5Vib",
  "session_id":"authsess_bh_PCFvEvGzl7wzdLafZS8qHa14","pwd_auth_time":1796015488960,
  "chatgpt_data_residency":"no_constraint","chatgpt_compute_residency":"no_constraint",
  "iss":"https://auth.openai.com","aud":"https://api.openai.com/v1"},
 "https://api.openai.com/profile":{"email":"ColetonCelik2039@hotmail.com","email_verified":true,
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
| `AlmediaGeisert3090@hotmail.com`（outlook.txt 第 1 行） | passwordless 注册成功，拿到 `code=ac.1.AABn5VAtns_…`（verifier 丢失，未换到 token） |
| `ColetonCelik2039@hotmail.com`（第 2 行） | password 注册成功（密码 `Tg7#xQm2vLp9!Rk4`），**换到 token** |

---

## 7. 补抓：登录路径（2026-11-30 第三次追加）

账号 `ColetonCelik2039@hotmail.com`（第 2 行，密码 `Tg7#xQm2vLp9!Rk4`）。

### 7.1 密码登录

**`POST /api/accounts/password/verify`**

- body：`{"password":"Tg7#xQm2vLp9!Rk4"}`
- 头：`openai-auth-page` + `openai-sentinel-token`（**无** `openai-sentinel-so-token`）
- `openai-sentinel-token.flow` = **`password_verify`**
- 响应 200：
```json
{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.AACHgN9xdulww1qlG1pRIGf3Twk0ZNz_Rutl8IoaVrbNu8iSDkStbUwekiFP8B6FQnnj3QUCundKH6Gca70UueiTF8lKOZzMbte7WeNwflxzHmUys-363d4iHYQ&scope=openid+profile+email+offline_access&state=…&iss=https%3A%2F%2Fauth.openai.com",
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
