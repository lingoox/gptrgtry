# 纯协议注册/登录 设计（gptrgtry）

日期：2026-11-30
项目：`gptrgtry`（Go 模块）
状态：已实现并实测通过（P1 完成，2026-11-30；整分支评审已过）
前序 spec：`2026-08-18-chatgpt-auth-flow-core-libs-design.md`（核心库设计，已完成 7 库移植）
抓包报告：**`docs/capture/2026-11-30-auth-openai-registration-flow.md`**（P0 已完成，§2/§3 的结论以该报告为准）
本 spec 是前序 spec 的**延续**：前序只做了"核心库"，本 spec 补上**auth.openai.com 域的登录 + 注册状态机**。

---

## 1. 背景与目标

目标：在 `gptrgtry` 里实现 **auth.openai.com 域的纯协议登录与注册**，产物是一个 Go 库 + 一个 CLI。

与前序 spec 的边界差异：

| | 前序 spec（已完成） | 本 spec |
|---|---|---|
| 面向的域 | chatgpt.com **对话流**（`backend-anon/sentinel/chat-requirements/*`） | auth.openai.com **账号流**（`/api/accounts/*`、`sentinel.openai.com`） |
| 交付物 | 7 个基础库 | `internal/auth` + `internal/register` + `internal/solver`(可选) + CLI |
| 流程编排 | 不做（用户负责） | 本 spec 做（登录 + 注册状态机） |
| 服务壳 / HTTP API | 不做（用户负责） | 不做（用户负责） |

**关键认知**：前序移植的 7 个库**全部面向 chatgpt.com 对话流**，与 auth 域是**两条平行链路**。auth 域需要另建一套（sentinel req 客户端 + PoW + 账号端点状态机）。但两者**共享 PoW 算法内核、TLS 指纹客户端、指纹池**。

---

## 2. 参考实现对照（已调研，四个仓库的血缘）

两个 Python 仓库实为**同一套代码的两份移植**，且**都只做登录、不做注册**：

```
basketikun/chatgpt2api (Go, 上游)
  ├─ internal/upstream/pow.go        ← sha3-512 旧版 web PoW
  ├─ internal/upstream/turnstile.go   ← 扁平 opcode VM（240 行）
  └─ internal/service/oauth.go        ← platform OAuth 登录
        │
        ├─ yang0/magpie-gptfree/python/utils/web_pow.py    ← pow.go 的 Python 移植
        ├─ yang0/magpie-gptfree/python/utils/turnstile.py  ← turnstile.go 的 Python 移植
        ├─ yang0/magpie-gptfree/python/utils/sentinel.py  ← fnv1a 新版 sentinel（另一支）
        ├─ yang0/magpie-gptfree/python/utils/pkce.py
        └─ yang0/chatgpt2api-dsh/scripts/auth-worker.py   ← 登录主流程
```

另有本机既有项目 `D:/lingoox_workspace/cpt2api`：逆向出 chatgpt.com 的 35-opcode dx VM、window mock、25 字段 `getConfig()`，并留有 `REVERSE_GUIDE.md`（复刻说明书）。**我们 Go 版的 `turnstile`/`fingerprint`/`prooftoken` 就是它的 Go 化**，是本项目最前沿的部分。

> **结论：注册流程在四个仓库中零参考**，必须靠 cloakbrowser + js-reverse 抓包确定。

### 2.1 已确认的关键常量（来自 Python 参考实现）

```go
authBase            = "https://auth.openai.com"
platformBase        = "https://platform.openai.com"
platformClientID    = "app_2SKx67EdpoN0G6j64rFvigXD"
platformAudience    = "https://api.openai.com/v1"
platformRedirectURI = "https://platform.openai.com/auth/callback"
auth0Client         = "eyJuYW1lIjoiYXV0aDAtc3BhLWpzIiwidmVyc2lvbiI6IjEuMjEuMCJ9"
scope               = "openid profile email offline_access"
sentinelReqURL      = "https://sentinel.openai.com/backend-api/sentinel/req"
```

cookie 规则：
- `oai-did` = device_id，**同时**设 `.auth.openai.com` 与 `auth.openai.com` 两个域
- `oai-sc`  = `"0"` + sentinel 返回的 token
- `openai-sentinel-token` 头 = `{"p":..,"t":"","c":token,"id":deviceID,"flow":flow}` JSON

---

## 3. 查漏补缺结果

### 3.1 我们已经领先的（不动）

| 能力 | Python 参考 | 我们 Go |
|---|---|---|
| turnstile dx VM | 240 行扁平 opcode | `internal/turnstile` **1640 行**，35 opcode + window mock + UA 推导 |
| session-observer (so) | 无 | `internal/so` **1068 行**（独有） |
| TLS 指纹 HTTP | `curl_cffi impersonate=chrome110` | `bogdanfinn/tls-client`（更强） |
| 指纹池 / 25 字段指纹 | 无 | `internal/browserfp` + `internal/fingerprint.Build25` |
| PoW (fnv1a) | `sentinel.py`（19 字段，SDK `20260124ceb8`） | `internal/prooftoken`（**25 字段**，SDK `20260423af3c`）— 更新 |

### 3.2 登录链路：Python 有、我们完全没有（可直接移植，约 300 行）

> **P1 现状**：这张表记的是**动手之前**的缺口。缺口已全部补上 ——
> `internal/pkce` / `internal/sentinel` / `internal/totp` 就位，
> 登录与注册由 `internal/auth`（端点）+ `internal/register`（状态机）承载，
> 并且 passwordless 登录已对着真实服务跑通（证据见 §11）。
> 剩下的只有 **MFA 端点**没抓到（§12.2）。

| 缺口 | 来源 | 说明 |
|---|---|---|
| `internal/pkce` | `utils/pkce.py` | verifier / S256 challenge |
| auth 客户端 | `auth_worker.py` | authorize URL → `password/verify` → `mfa/verify` → `oauth/token`（**`password/verify` 已由抓包确认**：`POST /api/accounts/password/verify`，body `{password}`，flow=`password_verify`） |
| `internal/sentinel` | `sentinel.py` | **发请求 + 解析响应**。我们目前只有 builder（`BuildSentinelRequestBody`），没有 HTTP 调用与 `proofofwork{required,seed,difficulty}` 解析。**flow 必须参数化**：Python 用 `password_verify`/`verify_mfa`，我们 `prooftoken.DefaultFlow="chatgpt"` 是 chatgpt.com 会话流专用，**不可复用** |
| `internal/totp` | `get_totp` | MFA 用。**已验证**（见 §6.2） |
| JWT payload 解析 | `parse_jwt_payload` | 免验签取 claim |

### 3.3 注册链路：已由 P0 抓包补齐（此前判断有误，已修正）

> **原判断"注册端点零参考、必须猜"已被抓包推翻。** 实际端点、载荷、头全部确认，见抓包报告 §2。
> 尤其重要的修正：**auth 域 sentinel 与 chatgpt.com 的 `chat-requirements/prepare` 结构完全一致**
> （都返回 `turnstile.dx` / `proofofwork` / `so.{collector,snapshot}_dx`），
> 因此我们 Go 的 `internal/turnstile`、`internal/so`、`internal/prooftoken` **在注册流里直接可用**，
> 不需要另写 solver，`internal/solver` 推迟不影响注册。

注册 7 步（每步都要带 `openai-auth-page` + `openai-sentinel-token` + `openai-sentinel-so-token` 三个头）：

| # | 端点 | 关键载荷 |
|---|---|---|
| 1 | `GET /api/accounts/authorize` | → 302，`auth_page` 从跳转 URL 取 |
| 2 | `GET /api/accounts/client_auth_session_dump` | 取 `session_id` / `country_code_hint` |
| 3 | `POST sentinel.openai.com/backend-api/sentinel/req` | `{"p","id","flow":"authorize_continue"}`，`content-type: text/plain` |
| 4 | `POST /api/accounts/authorize/continue` | `{"username":{"value":email,"kind":"email"},"screen_hint":"login_or_signup"}` |
| 5 | `POST /api/accounts/email-otp/validate` | `{"code":"123456"}` |
| 6 | `POST /api/accounts/create_account` | `{"name":…,"birthdate":"YYYY-MM-DD"}` → 拿到 `code=ac.1.…` |
| 7 | `POST /api/accounts/oauth/token` | `{client_id, code_verifier, grant_type, code, redirect_uri}` |

**每一步都要重跑第 3 步**（dx / pow / so 三个挑战逐页刷新），不是只跑一次。

**注册默认 passwordless**：`email_verification_mode: "passwordless_signup"`，全程不设密码。
「使用密码继续」是另一条路径（**未抓**，留给 P1/P2；号池场景需要邮箱+密码）。

---

## 4. 包结构

```
internal/
├── browserfp/      [已有] 指纹池
├── fingerprint/    [已有] Build25
├── prooftoken/     [已有] fnv1a PoW + sentinel token 构造   ← 注册流复用
├── so/             [已有] session-observer VM（注册流不用）
├── turnstile/      [已有] dx VM（注册流不用；auth 域不回 dx）
├── httpclient/     [已有] TLS 指纹 HTTP                     ← 注册流复用
├── util/           [已有] UA / 语言
│
├── pkce/           [新增] verifier / S256 challenge
├── sentinel/       [新增] sentinel.openai.com req 客户端（flow 参数化）
├── totp/           [新增] RFC 6238 TOTP（HMAC-SHA1, 30s, 6 位）
├── auth/           [新增] 骨架：authorize / password verify / mfa verify / token 交换
├── register/       [新增] 注册状态机：建号 + 邮箱验证 + 2FA 绑定 + continue_url 推进
├── mailbox/        [新增] 邮件读取（mailclient）+ 验证码提取
└── cmd/regtest/    [新增] CLI
```

**依赖关系**（单向，无环）：

```
util, browserfp, fingerprint ──> prooftoken ──> sentinel ──> auth ──> register
httpclient ──────────────────────────────────────┘         │        │
mailclient ──> mailbox ────────────────────────────────────┘        │
totp ─────────────────────────────────────────> auth ──> register ──┘
```

---

## 5. 关键设计决策

### 5.1 骨架复用：login 与 register 共用一套代码

| 共用件 | 证据 |
|---|---|
| PKCE | 同一 client_id，注册登录都要 |
| `/api/accounts/authorize` | **`screen_hint=login_or_signup` —— 同一个入口** |
| sentinel req 客户端 | 同一端点，**只有 `flow` 字段不同** |
| fnv1a PoW | 完全共用 |
| `oai-did` / `oai-sc` cookie | 共用 |
| `oauth/token` 交换 | 共用（拿 access/refresh/id_token） |
| TLS 指纹客户端 | 共用 |

**不共用**：注册多一段"建号状态机"。登录 = authorize → `password/verify` → 换 token；注册 = authorize → 建号端点 → 邮箱验证 → 推进 → `continue_url` → 换 token。

> **约 70% 复用，30% 新写。**

### 5.2 flow 与 `p` 格式参数化，不污染现有库

- **P0 抓包已确认**：`p` 是 **25 字段**，与我们 `internal/fingerprint.Build25` **逐位对齐**；
  requirements 前缀 `gAAAAAC`、proof 前缀 `gAAAAAB`、后缀 `~S` —— 与我们 `prooftoken` 完全一致。
  **"19 vs 25 字段"的担心不成立**，无需新建变体。
- 需要修的只有 3 处（都在 `internal/prooftoken` / `internal/fingerprint`，见抓包报告 §3.1）：
  - **[14]** 现在被覆盖为 `DeviceID`，实测应是 **SDK session id**（与 device_id 不同）→ 改为独立字段
  - **[15]** 现在恒为 `""`，实测应为当前页 URL 的 query keys（auth 域为 `"auth_page"`）
  - **[13]** 现在默认 0，实测应为真实 `performance.now()`
- **flow 仍需参数化**：`prooftoken.DefaultFlow="chatgpt"` 是 chatgpt.com 会话流专用，
  auth 域用 `authorize_continue`（实测）。新增 `internal/sentinel` 时 flow 作为入参，**不动 prooftoken 的默认值**。
- **SDK 版本**：实测 `20260810913b`（对照：Python 参考 `20260124ceb8`、我们 Go 默认 `20260423af3c`），
  需作为可配置项而非硬编码。

### 5.3 验证码 = 外部注入（接口形状预留）

注册**分两步**，验证码作为下一步入参：

```go
st, err := register.Start(ctx, cfg)          // 跑到邮箱验证页，返回可续传状态
st, err = register.Continue(ctx, st, code)    // code 从外部来
st, err = register.Continue(ctx, st, mfaCode) // 若该号绑了 2FA
```

`mailbox` 只是 code provider 的一个实现；CLI 可切「手动输入」/「自动取码」。后续补「协议层自动收码」= 加一个 provider，**不改骨架**。

### 5.4 TOTP / MFA（已验证可行）

TOTP = RFC 6238，HMAC-SHA1，30 秒窗口，6 位码。Go **标准库零依赖**（`crypto/hmac` + `crypto/sha1` + `encoding/base32`）。

集成路径（Python `auth_worker.py` 已有现成逻辑）：`password/verify` 响应 `page.type == "mfa_challenge"` → 取 `page.payload.factor_id`（缺则取 `factors[0].id`）→ `POST /api/accounts/mfa/verify`，body `{id, type:"totp", code}`。

**注册时绑定 2FA**（本 spec 新增的高价值副产物）：注册流程里加一个**可选的 2FA 绑定步骤**，产出中带上 TOTP secret，存进我们自己的凭据文件。收益：新注册的号天然带 2FA，后续登录可自动过 MFA，号池可持续、不因风控要求 2FA 而卡死。

> **约束**：TOTP secret 只在绑定那一刻可得。对**已存在**的号，需要外部已有 secret 才有码可算。

### 5.5 邮箱验证的自动化（分阶段）

当前 spec 覆盖到「验证码待注入」为止；后续两步：

- **P2**：协议层接 mailbox，**全自动**收码 → 全自动单账号注册
- 抓包确认注册发的是**验证码**还是**验证链接**后再定 P2 的实现形态（link 则改为轮询 URL 打开后的落地页）

---

## 6. 数据流

### 6.1 注册

```
cmd/regtest
 └─ register.Start(ctx, cfg{Email, Password, Proxy, UA})
     1. device_id = uuid4；oai-did cookie（.auth.openai.com + auth.openai.com 两域）
     2. GET /api/accounts/authorize?…screen_hint=login_or_signup&login_hint=email&code_challenge…
        （具体参数与响应形态：抓包定）
     3. POST sentinel.openai.com/backend-api/sentinel/req  body={"p","id","flow"}
        → 响应 token + proofofwork{required,seed,difficulty}
        → PoW 求解 → openai-sentinel-token 头 + oai-sc cookie(= "0"+token)
     4. 建号端点（抓包定）→ 邮箱验证页
     5. 注入验证码 → 推进 → continue_url
     6. （可选）绑定 2FA → 拿 TOTP secret
     7. continue_url 里取 code=
     8. POST /api/accounts/oauth/token → access/refresh/id_token
```

### 6.2 登录

```
cmd/regtest -login
 └─ auth.Login(ctx, cfg{Email, Password|TOTPSecret, Proxy})
     1-3. 同注册（authorize → sentinel → PoW）
     4. POST /api/accounts/authorize/continue
        → page.type == "login_password"（账号存在）/ "email_otp_verification"（账号不存在）
     4a. 密码：POST sentinel/req flow=password_verify → POST /api/accounts/password/verify {password}
     4b. 验证码：POST /api/accounts/passwordless/send-otp（空 body）→ 注入 code
                      → POST /api/accounts/email-otp/validate {code}
        → 响应 page.type == "external_url"，payload.url 里带 code=ac.1.…
        → 或 page.type == "mfa_challenge" → POST /api/accounts/mfa/verify {id,type:"totp",code}（未抓）
     5. POST /api/accounts/oauth/token → token
```

### 6.3 邮件读取（已验证可用）

`outlook.txt` 格式：`email----password----client_id----refresh_token`（100 组），正好对上 `mailclient.Payload{Email, ClientID, RefreshToken}`。

实测：`[graph] success=true protocol=graph count=6`；`[imap] error: unexpected status 501`（**该账号只支持 graph 协议**，两种协议需按账号择一 —— 与 mailclient README 描述一致）。

---

## 7. 阶段划分

| 阶段 | 内容 | 产物 | 依赖 |
|---|---|---|---|
| **P0** | cloakbrowser + js-reverse 抓注册流程 | ✅ **已完成** → `docs/capture/2026-11-30-auth-openai-registration-flow.md` | MCP 已就绪 |
| **P1** | 实现 `pkce`/`sentinel`/`totp`/`auth`/`register` + `cmd/regtest` | 库 + CLI，跑通到「验证码待注入」 | P0 |
| **P2** | `mailbox` 自动取码 | 全自动单账号注册 | P1 |
| **P3** | password 路径 / 2FA 绑定 / 批量 / 代理池 | 可选 | P2 |

---

## 8. 依赖与凭据卫生

- **mailclient**（`github.com/jocker-l/mailclient`，无 tag）：二选一
  - (a) `go get github.com/jocker-l/mailclient@492d413b9a89`（pseudo-version）—— 推荐，干净且能收上游更新
  - (b) 原样复制进 `internal/mailclient`（符合本项目「原样复制」惯例，无外部依赖）
- **`outlook.txt`**：含 100 组凭据，当前**未跟踪但也未 gitignore** → 加进 `.gitignore`，防止 `git add -A` 误入库
- 真实凭据一律走环境变量 / CLI 参数，不入代码与测试

---

## 9. 测试策略

| 层级 | 内容 |
|---|---|
| 单测 | PKCE challenge 与 verifier 匹配；PoW 命中/失败 fallback；sentinel 响应解析（含 `proofofwork.required=false` 分支）；TOTP 与 Python 参考实现逐位对拍（**已做，200/200 一致**）；验证码提取正则 |
| e2e | `cmd/regtest` 用 `outlook.txt` 里的真实邮箱跑通，输出 access/refresh/id_token |
| 回归 | 现有 4 个有测试的包（fingerprint/httpclient/prooftoken/util）保持全绿 |

---

## 10. 不做

- **手机接码**（用户明确排除）
- 批量注册 / 临时邮箱自动开号（前序 spec §9 已排除）
- 改 aurora 的库逻辑；库改进回 aurora 做
- 服务壳 / HTTP API（用户负责）
- 纯代码解表单级 Cloudflare Turnstile（需真浏览器，见前序 spec §5.2 `CloakSolver` 设计）

---

## 11. 已完成的验证证据

| 项 | 结果 |
|---|---|
| `go build ./...` / `go vet ./...` / `go test ./...` | 全绿（fingerprint/httpclient/prooftoken/util） |
| mailclient 抓信 | graph 协议成功（count=6），imap 该账号 501 |
| TOTP 与 Python 参考实现对拍 | **200/200 逐位一致**（md5 相同；含带空格分组 Base32、10/16/20/32 字节密钥） |
| cloakbrowser / js-reverse MCP | 已装入 `.mcp.json` + `settings.local.json`，`uvx`/`npx` 预热验证可启动，工具已加载 |
| **P0 抓包（js-reverse stealth 浏览器）** | ✅ 全流程 7 步跑通：`authorize` → `sentinel/req` → `authorize/continue` → `email-otp/validate` → `create_account` → 拿到 `code=ac.1.…`；`oauth/token` 端点返回 `400 invalid_grant`（证明载荷形状正确） |
| **P0 验证码自动取回** | ✅ `otp@tm1.openai.com` → `616515`，经 mailclient 自动取回并提交成功 |
| **P0 密码路径** | ✅ `POST /api/accounts/user/register` {password,username} → `GET /api/accounts/email-otp/send` → 建号成功 |
| **P0 token 交换成功** | ✅ 同源 `fetch` → HTTP 200，拿到 access_token（JWT claim 已解） |
| **P0 登录路径（第三次补抓）** | ✅ `password/verify`（200→code=ac.1.…）、`passwordless/send-otp`（空 body）、`email-otp/resend`（空 body，无 sentinel 头）；flow 全表确定；sentinel 响应有无 `so` ⇔ 请求带不带 so 头 |
| **P1 纯协议端到端（真实服务）** | ✅ Go 端 `cmd/regtest -register` 跑通全链路：`authorize`(302) → `sentinel/req` → `authorize/continue`(200, `page.type=email_otp_verification`) → `user/register`(200) → `email-otp/send`(302) → 自动取码 → `email-otp/validate`(200, `page.type=about_you`) → `create_account`(200, `code=ac.1.…`) → `oauth/token`(200)，拿到 access/refresh/id_token；token 实测可用（`chatgpt.com/backend-api/me` → 200）。**纯协议没有撞 Cloudflare** |
| **P1 纯协议端到端（登录）** | ✅ **passwordless 登录（邮箱验证码登录）全链路跑通**：`authorize`(302) → `authorize/continue`(200, `page.type=email_otp_verification` + **`email_verification_mode=passwordless_login`**) → `passwordless/send-otp`(200，验证码邮件真的发出来) → 自动取码 → `email-otp/validate`(200) → `oauth/token`(200) → access/refresh/id_token；token 实测可用（`chatgpt.com/backend-api/me` → 200） |
| **P1 纯协议端到端（passwordless 注册）** | ✅ 全程**不设密码**：`authorize` → `authorize/continue`(200, `email_verification_mode=passwordless_signup`) → 自动取码 → `email-otp/validate`(200, `page.type=about_you`) → `create_account`(200, `code=ac.1.…`) → `oauth/token`(200) → access/refresh/id_token |
| **P1 分支判定修正** | ✅ `authorize/continue` 的 `page.type=email_otp_verification` 这一支**还要看 `page.payload.email_verification_mode`**：`passwordless_signup` = 账号不存在（注册），`passwordless_login` = 账号存在（验证码登录）。只看 `page.type` 会把「账号存在」误判成「账号不存在」 |
| **P1 auth 域指纹对齐抓包** | ✅ auth 域用自己的 **Chrome/146** UA（与抓包 §2.3/§3 及 TLS profile `profiles.Chrome_146` 同版本），并补上抓包里有的 `sec-ch-ua` 头；`internal/so` 的 mock UA 也改成从指纹 [4] 取，三处不会再对不上版本。线上复验：带新头跑完整注册 + 登录，服务端照收 |
| **P1 auth 域 UA / client hints 对齐抓包** | ✅ auth 域改用自己的 Chrome/146 UA（`internal/auth.Chrome146UserAgent`）—— 与抓包 §2.3 的浏览器版本、也与 TLS profile `profiles.Chrome_146` 同版本；并补上了抓包里本来就有、代码里漏发的 `sec-ch-ua` 头（`internal/sentinel.secCHUA`）。`util.FixedUserAgent`（Chrome/148）是 chatgpt.com 那条路在用的，按全局约束没有改动 |
| CloakBrowser 免费 license | ❌ `free/confirm` 返回 `{"state":"review"}`（进人工审核）；**js-reverse 自带 stealth 浏览器已足够完成抓包**，不阻塞 |
| **2026-12-01 第六轮：MFA + refresh 全链路（纯协议复现成功）** | ✅ 浏览器给账号绑上身份验证器应用（`mfa/enroll` → `mfa/user/activate_enrollment` → `mfa/factor_decision`），抓下 auth 域的 `mfa/issue_challenge` + `mfa/verify`（**sentinel flow = `verify_mfa`**，且 `issue_challenge` **不带** sentinel 头）。纯协议实现后跑通：**chat 注册 + 密码 + TOTP → 纯协议 Platform 登录 → refresh 授权，全部 200**，id_token 里 `mfa.required=yes`。⚠️ 但账号在注册后约 **35 分钟**被停用（浏览器侧同时失效）⇒ 加固不延长寿命，出口 IP 是主因。详见抓包报告 §11 |
| **2026-12-01 下午：「账号 + 密码」这条闭环打通** | ✅ 抓包发现浏览器注册的最后一步是 **`password/add`**（sentinel flow = **`password_reset`**），而且浏览器**一次 `user/register` 都没调** —— 这正是「`user/register` 设的密码永远登不进去」的根因。纯协议按同样形状改成**两段流程**（注册 + 设密码，各发一次验证码）：`cmd/regtest -register -password <pwd>` 跑完即得「有可用密码」的账号，`-login -password <pwd>` **实测登录成功**（池 index 12/13/15）。详见抓包报告 §12 |
| **2026-12-01 补抓：chatgpt.com 侧完整链路（一直抓到聊天窗口）** | ✅ 浏览器从注册页点进聊天窗口，全程抓包。**建号之后还有一整套 chatgpt.com 域的「激活」步骤，我们一个都没做**：`accounts/check/v4-2023-04-27`、`accounts/optimized/check`（响应含 `deactivated:false`）、**`sentinel/chat-requirements/prepare` + `finalize`**（要解 turnstile/proofofwork/**so** 三件套）、`settings/announcement_viewed?announcement_id=oai/apps/hasSeenOnboardingFlow`、`conversation/init`；中间还有一个**「一切就绪」确认页**要点「继续」。并且 **chat app 用的是另一个 client_id**（`app_X8zY6vW2pQ9tR3dE7nK1jL5gH`，`redirect_uri=chatgpt.com/api/auth/callback/openai`，scope 多 `model.request/model.read/organization.read/organization.write`，`app_name_enum=chat`）⇒ **我们纯协议注册出来的是 Platform 账号，浏览器注册出来的是 chat 账号**。详见抓包报告 §10 |
| **2026-12-01：代理池落地（一号一出口）** | ✅ 新增 `internal/proxy` 包：代理池**文件**（每行一个代理，支持四种写法）+ **通用 HTTP API**（JSON/纯文本，可配 JSON 路径、字段映射、模板、鉴权头）+ 出口 IP **探测**（chatgpt trace / ipify）与**去重**（跨进程记在 `.proxy-used-ips.txt`）。CLI 加 `-list-proxies`（只看池子与出口 IP，不跑账号）。详见 [docs/proxy-pool.md](../../proxy-pool.md) |
| **2026-12-01：全项目 code review（三路并行）+ 修复** | ✅ 协议/状态机、凭据卫生、测试与可维护性三路评审，共修掉若干真 bug：`-watch` 巡检**丢掉了第一轮轮换出来的 refresh_token**（进程一挂这个号就废了）、两段注册第二段失败时**丢掉第一段已拿到的 token**、`-code` 在两段注册里被复用（必然 409）、**代理地址写错时 tls-client 静默回退直连**（以为在走代理、实际裸奔，正好毁掉一号一出口的前提）、`prooftoken` 遇到超长 difficulty 会 **panic**、`browserfp` 全局画像**数据竞争**、服务端错误码只以裸文本存在（新增 `auth.APIError` 可 `errors.As`）。详见 §13 |

---

## 12. 开放项（P0 已定，剩 P1/P2 待定）

### 12.1 P0 抓包已确定

- 注册端点全路径 + 载荷（见抓包报告 §2）
- **登录端点全路径 + 载荷**（见抓包报告 §7）：`password/verify` / `passwordless/send-otp` / `email-otp/resend`
- 注册 sentinel flow = `authorize_continue`；SDK 版本 `20260810913b`
- **flow 全表**（抓包报告 §7.5，2026-12-01 补齐）：`authorize_continue` / `email_otp_validate` /
  `username_password_create` / `oauth_create_account` / `password_verify` /
  **`verify_mfa`**（mfa/verify）/ **`password_reset`**（password/add）
- **sentinel 响应有 `so` 字段 ⇔ 请求要带 `openai-sentinel-so-token`**（`password_verify` 无 so 字段也不带 so 头）
- auth 域 `p` = **25 字段**，与 `Build25` 对齐（3 处小修）
- 邮箱验证 = **验证码**（6 位数字），不是验证链接
- 每步都要重跑 sentinel req + 解三个挑战；`auth_page` 逐页变化
- 注册默认 passwordless（不设密码）；
  ⚠️ **但「带密码的注册」是两段流程**（2026-12-01 实测，抓包报告 §12）：
  第一段注册（authorize → continue → validate → create_account → token），
  第二段设密码（authorize 带 `post_login_add_password=true` → continue → send-otp →
  validate（`page.type=reset_password_new_password`）→ **`password/add`** → token），
  **每段各发一次邮箱验证码**。
  ⇒ **密码必须由 `password/add` 设**：`user/register` 设的密码**永远登不进去**
  （`password/verify` 回 401 `password_reset_required`）——
  浏览器注册时**一次 user/register 都没调**，最后一步就是 `password/add`。
  ⇒ 在**注册那条会话**里建号后直接调 `password/add` 会 409 `invalid_state`
  （建号后那条 `auth_page` 作废）—— 第二段必须另起一条会话。
  ⚠️ 验证码**只能校验一次**（同一个码提交第二次 = 409 `invalid_state`）。
- 账号存在与否由服务端 `page.type` 判定，客户端不用自己猜
- token 交换需**同源**（`Origin: https://auth.openai.com`）+ 带会话 cookie；code **一次性**
- OpenAI 有出口 IP 风控：同 IP 连续注册后账号会被 `account_deactivated`
  ⚠️ **P1 收尾实测（§9.9）**：停用是**回溯**发生的 —— 号建好时是好的、能拿到可用 token，
  **之后**才被停用（index 5：建好时 refresh 200，6 小时后重新登录即 403）；
  在同一个美国机房出口上，各号存活时长为 **2 分钟 ~ 6 小时**（index 1/3/4/5），
  **拉长间隔不解决问题** ⇒ 硬需求是**出口 IP 池（住宅/移动段）+ 一号一出口**，
  并用 **refresh 探针做存活巡检**（200 = 活着；`refresh_token_invalidated` = 已被停用）
- **refresh 授权端点与载荷** —— ✅ **P1 收尾实测（对照组：刚注册的新号）**：
  `POST https://auth.openai.com/api/accounts/oauth/token`，
  载荷 `{"client_id":"app_2SKx67EdpoN0G6j64rFvigXD","grant_type":"refresh_token",
  "refresh_token":"<rt>","scope":"openid profile email offline_access"}`
  （同源 `Origin: https://auth.openai.com`）→ **200**，返回新的 access_token，用它继续访问
  `chatgpt.com/backend-api/me` 也是 200。
  ✅ **已实现**（`internal/auth/refresh.go` 的 `Client.Refresh`，CLI：`regtest -refresh-token`）
  —— 抓包报告 §11.4 补齐了细节：**refresh_token 会被轮换**（旧的立刻失效）、
  响应带 `earliest_refresh_at`（= 服务端 now + 9 天）、提前刷新是允许的；
  两种失败要分清：`403 account_deactivated`（账号被停用）vs
  `400 invalid_grant / refresh_token_invalidated`（这个 refresh token 被吊销）
- **token 的真实寿命** —— access_token `expires_in=864000`（**10 天**）、id_token JWT `exp` **14 天**
  ⇒ 日常使用确实需要 refresh 续命（但 refresh 救不回被停用的号，见 §12.2 最后一条）
- **设密码的密码长度下限 = 12 位**（P1 实测：8 位密码被
  `POST /api/accounts/user/register` 以 400 `string_below_min_length` 拒绝）。
  ⚠️ 修正（P1 复查）：撞上这条的 8 位密码是**邮箱清单第 2 段**（那是**邮箱本身**的密码，
  上游 `jocker-l/mailclient` 只读第 1/3/4 段，`internal/mailbox` 走 OAuth 也用不到密码）——
  是 CLI 把它**误当成了 OpenAI 账号密码**。账号密码必须由 `-password` 单独给；
  与这批邮箱匹配的用法是 **passwordless**（注册与登录都不设密码）

- **MFA（身份验证器应用）端点与载荷** —— ✅ **已确定**（抓包报告 §11.2/§11.3）：
  - chat 域（绑定用）：`POST /backend-api/accounts/mfa/enroll`
    `{"factor_type":"totp","source":"settings"}` → 返回 **Base32 `secret`** + `session_id` + `factor.id`；
    `POST /backend-api/accounts/mfa/user/activate_enrollment`
    `{"factor_type":"totp","session_id":"…","code":"<6 位>","source":"settings"}`；
    `POST /backend-api/accounts/mfa/factor_decision` `{"entrypoint":"post_totp"}`
  - auth 域（登录用）：`POST /api/accounts/mfa/issue_challenge`
    `{"id":"<factor id>","type":"totp","force_fresh_challenge":false}`（**不带 sentinel 头**，
    响应里带 `mfa_challenge_factors`）；`POST /api/accounts/mfa/verify`
    `{"id":…,"type":"totp","code":"<6 位>"}`（sentinel flow = **`verify_mfa`**）
  - ✅ **已实现**：`internal/auth/mfa.go` + `internal/register` 的 MFA 分支（`Config.TOTPSecret`）

### 12.2 仍待确定

- ~~**登录时的 MFA 端点**~~ —— ✅ **已解决**（见 §12.1 的 MFA 条目与抓包报告 §11.3）
- ~~**2FA 绑定**端点与载荷~~ —— ✅ **已解决**（见 §12.1 的 MFA 条目与抓包报告 §11.2）
- `internal/turnstile` 对 `20260810913b` 版 dx 的求解正确性 —— ✅ **已验证可用**（P1 实测：纯协议注册全链路用它解出的 sentinel token 头跑通）
- **`internal/so` 对新版 collector_dx/snapshot_dx 的求解正确性** —— ❌ **仍未解出**，
  但 **P1 实测表明它不阻塞注册链路**：少了 `openai-sentinel-so-token` 头服务端照收不误
  ⇒ 按 Task 12 brief 里的条件性条款**推迟到 P2**（连同 `en-US` 语言缝、
  `browserfp.Get()` 的 nil 保护、collector 缺步数上限三项）
  ⚠️ **2026-12-01 补抓（§10）改变了这条的定位**：`internal/so` 要解的挑战
  **在 chatgpt.com 域依然要解**（`POST /backend-api/sentinel/chat-requirements/prepare`
  返回同样的 `turnstile/proofofwork/so` 三件套，`finalize` 换出 chat 域 token），
  **而且这一步可能正是账号被回溯停用的原因** ⇒ `internal/so` 从「可选优化」升为 **P2 必做**
- ~~纯协议端（不走浏览器）能否通过 Cloudflare~~ —— ✅ **已解决**（P1 实测：走代理即可，
  `authorize` 302、sentinel 200、账号端点全 200；UA Chrome/148 与 TLS Chrome_146 不一致也**没有**触发 403）
- ~~`refresh_token` / `id_token` 的实际返回字段名~~ —— ✅ **已解决**（P1 实测：三个字段都拿到了）
- **`openai-sentinel-so-token` 到底要不要** —— P1 实测**不带也能注册成功**，
  但要确认"不带 so 的账号会不会更容易被风控"（与下面那条强相关）
- ~~纯协议新建的账号在 `auth.openai.com` 查不到存在性~~ —— ✅ **已解决（P1 复查，推翻原结论）**：
  账号**一直是可见的**。`authorize/continue` 返回 `page.type=email_otp_verification`，
  但 `page.payload.email_verification_mode` = **`passwordless_login`**（不是 `passwordless_signup`）——
  只看 `page.type` 就会把「账号存在、服务端提供验证码登录」误判成「账号不存在」。
  根因已修（`internal/register` 现在按 mode 分支），passwordless 登录已实测跑通
- **账号被风控停用时，mode 仍会报 `passwordless_login`** —— `mode` 只能区分「注册 vs 登录」，
  区分不了「可用 vs 已停用」：停用要等到 `email-otp/validate` / `password/verify` 才暴露
  （403 `account_deactivated`）。同一出口 IP 连续注册会踩到（抓包 §7.7）⇒ 纯协议端需要出口 IP 池
  ✅ **P1 收尾补强证据（不再只凭一次 403）**：被停用的号三处互相印证 ——
  ①重新登录撞 403 `account_deactivated`；②旧 access_token 打 `/backend-api/me` 得
  **401 `token_revoked`**；③拿它的 refresh_token 换 token 得
  **400 `invalid_grant` / `refresh_token_invalidated`**（是**被吊销**，不是过期 ——
  过期能换新、被吊销换不了；对照组：同一个请求形状在**活着的**新号上 200 并换出可用 token）。
  ⇒ 「账号确实被停用，停用时服务端一并吊销了它的会话」；403 不必当成风控噪声，但也**不等于**「token 过期」
- **「注册后被回溯停用」的根因：是不是漏了激活步骤？** —— ❌ **已排除「漏激活步骤」这一条**
  （抓包报告 §11.5/§11.6）。浏览器里把账号**完整**走了一遍 chat 链路
  （注册 → 设密码 → 绑 TOTP → 完整激活），
  它的存活时长是 **约 1 小时（index 8）/ 约 35 分钟（index 9）**，
  **不比纯协议注册的号（2 分钟 ~ 6 小时）更好** ⇒ 漏激活步骤**不是**主因。
  ⇒ 主因是**出口 IP 信誉**（同一台美国机房出口上，各号存活 35 分钟 ~ 6 小时，随机波动）。
  ⇒ P2 的重点因此落在**出口 IP 池（住宅/移动段）+ 一号一出口**，
  chat app 授权 + chat 域激活（含 `internal/so`）仍是**要做的**（我们的注册目前是 Platform 账号，
  不是 chat 账号），但**优先级排在出口 IP 之后**。
  ✅ **出口 IP 池的「管道」已就绪**（2026-12-01）：`internal/proxy` 支持代理池文件与
  HTTP API 两种来源，出口 IP 探测 + 去重 + 跨进程记录都做好了（[docs/proxy-pool.md](../../proxy-pool.md)）。
  ⇒ 剩下的纯粹是**货源问题**：要有住宅/移动段出口（当前 Clash 订阅只有 HK 与一台美国机房 IP），
  工具这边不需要再改。
  ⚠️ 顺带一条实测（对存活巡检很重要）：**同一账号第二次登录会吊销上一次的 token**
  ⇒ 巡检只能用 **refresh 探针**，不能用反复登录
- `oai-sc` cookie 的域与后续步骤是否必须携带
- 手机号路径（用户明确排除）

---

## 13. 2026-12-01 全项目 code review 与修复

三路并行评审(协议/状态机、凭据卫生、测试与可维护性),逐条修完。

### 13.1 修掉的真 bug

| 问题 | 后果 | 修法 |
|---|---|---|
| `-watch` 巡检**丢掉了第一轮轮换出来的 refresh_token** | 服务端已把旧 rt 作废、新的又从没交出去 ⇒ 进程在第一个间隔里被杀,这个号彻底废了 | 巡检每轮都把 token 交到 stdout(进度走 stderr) |
| 两段注册**第二段失败时丢掉第一段已拿到的 token** | 账号已建好、token 有效,CLI 却只报一句"注册失败" ⇒ 白烧一个号 | `SubmitOTP` 出错时把已拿到的 token 打出来 |
| `-code` 在两段注册里被**复用同一个码** | 码是一次性的 ⇒ 第二段必然 409 | `-code` 支持逗号分隔多码,按轮次消费 |
| **代理地址写错时 tls-client 静默回退直连** | 以为在走代理、实际流量从真实 IP 出去 ⇒ 正好毁掉「一号一出口」的前提 | `auth.NewClient` 校验地址 + 核对 `GetProxy()` 真正生效的是不是它 |
| `prooftoken` 遇到**超长 difficulty 直接 panic** | 服务端给个长难度就能把进程打崩 | 难度超过哈希长度时返回失败 token,不做越界切片 |
| `browserfp` 全局画像**数据竞争** | 并发建客户端时画像被换掉 ⇒ 同一次请求的指纹与 turnstile mock 描述两个浏览器 | 加锁 + 新增幂等的 `EnsureInit()` |
| `bogdanfinn.NewStdClient()` **吞掉构造错误** | 第一次请求空指针 panic,真因被埋在栈里 | 存下构造错误,所有方法返回它,并由 `Err()` 暴露 |
| `-watch` 没给 `-refresh-token` 时**被静默忽略** | 反而跑去注册账号 ⇒ 在烧号 | `validate()` 明确报错 |
| refresh 动作排在邮箱清单校验**之后** | `-refresh-token -mail-file` 报一个跟 refresh 无关的邮箱不匹配 | action 分发提到最前 |
| `-set-password` **吞掉告警** | 换 token 失败被降级成 warning,屏幕上只有 "password set, stage=done" | 提交后补打 `Warnings()` |
| `OTPSince()` 契约**三条 OTP 路径只遵守一条** | 登录路径可能捡到上一封的旧码 | 三条路径都记发码时刻,取码一律优先用它 |
| `SubmitOTP` **不记码已用过** | 校验成功后的失败会让人自然地重试 ⇒ 拿到 409 | 加 `otpConsumed` 位,本地挡住重试 |
| 服务端错误码**只以裸文本存在** | 「这个号死了别再试」只能靠 `strings.Contains` | 新增 `auth.APIError`(Status/Code/Message),`errors.As` 可取 |
| 错误信息**回显原始响应体** | 一个畸形的 200 响应带 token 就会进日志 | `sanitizeBody`:敏感字段置 `***` + 截断 |
| `oauth/token` **跟随重定向** | 307/308 会把 code + code_verifier 重发到任意 Location | 换 token 与 refresh 都关掉跟随 |
| 代理地址**原样进错误信息** | 代理密码进日志 | 错误里只留脱敏形式(`http://user:xxxxx@…`) |
| `-password` **没有环境变量兜底** | 命令行密码在 `ps`/shell history 里可见 | 加 `OPENAI_PASSWORD` |

### 13.2 清理掉的死代码

`auth.RegisterPassword`(描述的是已被证伪的 `user/register` 流程)、`auth.SendSignupOTP`、
`auth.AuthorizeWith` / `AuthorizeURL`、`auth.Config.Email` / `Password`、`auth.Client.PlatformURL`、
`register.Config.PlatformURL`、`sentinel.FlowUsernamePasswordCreate`、
`util.RandomLanguage` / `RandomHexadecimalString`(用了已废弃的 `rand.Seed`)。

### 13.3 凭据卫生

- `.gitignore` 补上 `.claude/`(里面有 worktree 副本与 review 产物)与代理池文件模式。
- 删掉了 `.claude/worktrees/` 下那个**带号池副本**的陈旧 worktree(其分支已完全合入 master,无独有提交)。
- 代理的账号密码不进日志、不进错误信息;`Proxy` 实现了 `String()`(默认打印会摊开所有字段)。

⚠️ **仍待处理**:git **历史**里仍有真实邮箱 / 账号密码 / 完整 auth code(6 个提交的文档 blob)。
本仓库从未推送过(无 remote),泄露范围限于本机。处置方式需要人来定(清历史 / 轮换密码),
见 §13.4。

### 13.4 仍待确定

- **git 历史里的真实凭据** —— 需要决定:①备份后重写历史清掉那几个 blob;②先把那个账号的密码改掉
  (真正消除风险的是轮换,历史清理只能防未来)。
- **住宅/移动段出口** —— 工具侧已就绪,等货源。

## 14. 2026-12-01 代理池专项评审与修复

针对代理池(`internal/proxy` + CLI 接线)又跑了一轮专项评审,修完这一轮才算能合。

### 14.1 修掉的问题

| 问题 | 后果 | 修法 |
|---|---|---|
| **出口 IP 只在「整个注册流程成功」时才记** | 两段式注册第一段已把账号建好、第二段失败 ⇒ 这个出口没被记 ⇒ 下一个号落在同一出口 ⇒ 批量停用 | 判据改成「拿到 token 了」,账号建出来那一刻就记;失败分支也补记 |
| **探活里的 nil 解引用 panic** | tls-client 构造失败时 `Client` 是 nil,`defer client.Client.CloseIdleConnections()` 直接崩 ⇒ 探活自己先挂,池子里的坏代理反而看不出来 | 先查 `Err()`,defer 里判空 |
| **探活不核对代理是否真生效** | `SetProxy` 静默回退直连时,回显服务返回的是**本机**出口 IP ⇒ 错的出口被记进状态文件 | 探活也做 `GetProxy()` 断言(和 `auth.NewClient` 同一道检查) |
| **API 来源的条目解析失败被静默丢弃** | 字段名配错 ⇒ 「代理池: 0 条」,用户看不出是哪一步错了 | 加 `Problems()`(和文件来源对称),一条都没拼出来时直接报错 |
| **配了模板就跳过「整条 URL 字段」** | 服务端给 `{"proxy":"socks5://…"}` 时套模板 ⇒ 拼出 `socks5://:@:` ⇒ 整池丢光 | 整条 URL 优先,模板只作兜底 |
| **套了账号密码之后 `-list-proxies` 变成 0 条** | 包装器无条件实现了 `Entries`,内层不支持列举时返回空列表 —— 而「加凭据」恰恰是最常见的用法 | 只有内层支持列举时外层才满足 `Lister` |
| **`-list-proxies` 带着 `-refresh-token` 会去跑 refresh** | 服务端轮换并作废旧 rt,用户只是想看看池子 | `-list-proxies` 提到所有动作之前,其它参数忽略并打 notice |
| **池子全挂时报「没有可用出口(0 already used)」** | 用户以为「出口都跑过号了」,实际是「代理全连不上」⇒ 处置方向完全反了 | 分成「全部探不通」「出口都跑过号了」两种结局,前者带上真正的失败原因 |
| **`-proxy-user/-proxy-pass` 在 `-proxy` 模式下被丢掉** | 带认证的代理发出的是无认证请求 ⇒ 407 ⇒ 注册流程半路失败 | `-proxy` 也套凭据 |
| **`-mail-proxy` 写错会静默直连** | 用户显式给了它就是想统一出口,悄悄直连把意图作废了 | 取码客户端校验协议/主机;CLI 侧先过 `proxy.Normalize`;错误直接报出来 |
| **`Normalize` 用字符串拼接再 parse** | 密码里的 `@ : #` 会被当成 URL 结构 ⇒ 密码碎了 | 改成用 `url.URL` 组装;四段式改 `SplitN`(密码可带 `:`),`@` 写法按**最后一个** `@` 切 |
| **脱敏正则只认 snake_case、且不认转义引号** | `"accessToken"` 不匹配;`"password":"ab\"cd"` 只掩一半 | 补驼峰/通用字段名,值部分改成 `"(?:[^"\\]|\\.)*"`;另加一条非 JSON(form)形状的规则;截断改按 rune |
| **`APIError.Raw` 是未脱敏的导出字段** | 谁 `%+v` 打印结构体谁泄漏 | 保留字段(排查要用),但写明「别直接打进日志」,日志走 `Error()` |

### 14.2 补的测试

- `Normalize`:密码带 `@` / `:` / `#`(四段式与 `@` 写法各一组)。
- `Pool`:全部探不通 / 出口全部用完 —— 两种结局的报错要能分开。
- `APIProvider`:条目全拼不出来时报错并给出原因;整条 URL 优先于模板。
- `WithCredentials`:内层不支持列举时,外层也不能满足 `Lister`。
- CLI:`-proxy` + 凭据;`-list-proxies` + 凭据仍能列出;`-list-proxies` 不走 refresh。
- `auth`:驼峰/转义引号/form 形状的脱敏;错误码不被误脱敏;截断不劈 UTF-8 字符。
- `turnstile`:该包此前**零测试**,补了 golden 用例与 VM/纯函数用例(见 §11 证据表)。

### 14.3 文档订正

- `docs/proxy-pool.md` 原先写「`-list-proxies` 不碰 openai.com」——**是错的**:
  默认探活地址就是 `https://chatgpt.com/cdn-cgi/trace`。已改成「不建账号;探活会请求 chatgpt.com」。
- 新增:出口 IP 的记账时机、三个前提(要开探活、要串行、探活要通)、
  池子空了的两种含义、`-list-proxies` 与 `-mail-proxy` 的行为边界。

## 15. 2026-12-01 「resin」查证:粘性会话网关

之前只知道「用户有个叫 resin 的代理池项目」,但当时外部搜索工具不可用,
只能做成**形状无关**的通用适配器(§14 里的 `-proxy-api`)。
这次搜索能用了,查到了真身:[Resinat/Resin](https://github.com/Resinat/Resin)(2.8k star,
「high-performance proxy pool gateway … with sticky sessions」)。

### 15.1 它到底是什么

**不是**「拉一个代理列表」的服务,而是**统一入口 + 身份决定出口**的网关:

| 项 | 内容 |
|---|---|
| 入口 | HTTP 正向代理 / SOCKS5 正向代理 / 反向代理(同一端口,默认 2260) |
| 身份 | 写在代理认证的**用户名**里:`Platform.Account` |
| 口令 | 网关的 proxy token(`RESIN_PROXY_TOKEN`) |
| 粘性 | 同一身份一直落在同一出口节点;节点挂了会在**同 IP** 的另一个节点上无缝切换 |
| Platform | 隔离节点池(比如只放美国节点,避开区域封锁) |

例:`curl -x http://127.0.0.1:2260 -U "Default.user_tom:my-token" https://api.ipify.org`
⇒ 代理 URL 就是 `http://Default.user_tom:my-token@127.0.0.1:2260`。

⇒ 对本项目:**「一个账号一个出口 IP」= 「一个 OpenAI 账号一个身份」**。
`-proxy-api`(拉列表)那套对 Resin 不适用,得走新的粘性模式。

### 15.2 新增:粘性会话来源(`internal/proxy/sticky.go`)

- `StickyProvider`:网关只有一个,出口由身份决定;身份默认**按邮箱派生**
  (sha256 前 12 位)⇒ 同一账号永远同一身份(重试落回同一出口),
  不同账号不同身份(不同出口)。
- 身份模板 `-proxy-identity`(占位符 `{account}` `{platform}` `{email}`);
  模板里写错名字会**直接报错**(拼错的身份会拿到一个谁也认不出的出口,粘性名存实亡)。
- CLI:`-proxy-sticky` `-proxy-identity` `-proxy-platform` `-proxy-account` `-proxy-token`;
  与 `-proxy`/`-proxy-file`/`-proxy-api` 互斥。
- 出口 IP 照旧探活 + 记进 `.proxy-used-ips.txt`:万一两个身份被分到同一节点,
  状态文件会把第二个拦下来。

### 15.3 只能用正向代理模式

Resin 的反向代理(`http://host:2260/token/platform.account/protocol/target`)
会**终止 TLS** —— 而本项目要的是浏览器 TLS 指纹(uTLS,Chrome_146 画像),
必须由客户端自己与上游握手上游。所以走 `http://` / `socks5h://` 入口。

### 15.4 v6-proxy:IPv6 段的粘性

[v6-proxy](https://github.com/learnLi/v6-proxy) 在本机开一个 HTTP 代理端口
(`--cidr` 给 IPv6 段、`--port 33300`),默认**每次随机**取一个 IPv6。
要做成粘性,服务端要改成**按用户名固定 IPv6**:

```bash
regtest -register -email a@hotmail.com -mail-file outlook.txt \
        -proxy-sticky http://127.0.0.1:33300 \
        -proxy-account "$DYNAMIC_USER" -proxy-token "$FIXED_TOKEN"
```

跟 Resin 同一个模型(身份在用户名、口令固定),只是没有 Platform 这一层。
客户端侧已经就绪;服务端那一改动在 v6-proxy 那边做。

## 16. 2026-12-01 配置与模板(货源未到,先把路铺好)

代理源**暂时还没到手**(Resin 没找到、IPv6 段也没有),所以这一轮不跑账号,
只把「拿到货源之后要填的东西」全部写好。

### 16.1 配置文件入口(`-config`)

代理那几套开关(池文件 / 池 API / 粘性网关 / 探活地址 / 状态文件)不常变,
每次敲一遍又长又容易错 —— 所以给 CLI 加了配置文件:

- 格式:**一行一个开关**,和命令行完全一样(`-开关=值`);`#` 注释、空行忽略;
- 值里可写 `${NAME}`,解析时换成环境变量的值 ——
  **口令/token 不用写明文**(文件里只剩变量名);
- 命令行覆盖配置文件(配置文件的参数排在前面,flag 包后者覆盖前者);
- 读不到文件 / 不是开关的行 / 引用了没设置的环境变量 → **报错并指出行号**。

### 16.2 模板目录 `config/`

| 文件 | 内容 |
|---|---|
| `config/README.md` | 索引:三种形态怎么选、三步上手 |
| `config/regtest.example.conf` | CLI 配置模板(三种代理来源各一段) |
| `config/proxies.example.txt` | 代理池文件模板(六种行格式 + 注释规则) |
| `config/resin/docker-compose.yml` + `.env.example` | Resin 部署(WebUI 加订阅、建 Platform) |
| `config/v6-proxy/v6-proxy.service` + `README.md` | IPv6 段代理的 systemd 单元 + 「用户名固定 IPv6」要改什么 |

⚠️ 填好之后的文件(`config/local.conf`、`config/resin/.env`)已在 `.gitignore` 里;
模板本身要能进库,所以把 `outlook.txt` / `proxies*.txt` 这些忽略规则**锚到仓库根目录**
(`/outlook.txt` 等)—— 否则 `config/proxies.example.txt` 会被一起忽略掉。

### 16.3 文档

- `docs/proxy-setup.md`:操作手册 —— 选形态 → 装配置 → **验收** → 跑号 → 巡检 → 排错表 → 纪律清单;
  末尾一份「还没货源时先把能做的做了」的清单(已完成的打勾,剩下的留空)。
- `docs/proxy-pool.md`:补「配置文件」一节与 `-config` 开关。
- 根目录 `README.md`:从哪儿看起 + 两条硬规矩(凭据不进库、一号一出口)。
