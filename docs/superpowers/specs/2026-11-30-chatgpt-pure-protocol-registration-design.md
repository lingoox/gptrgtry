# 纯协议注册/登录 设计（gptrgtry）

日期：2026-11-30
项目：`gptrgtry`（Go 模块）
状态：设计定稿，待评审
前序 spec：`2026-08-18-chatgpt-auth-flow-core-libs-design.md`（核心库设计，已完成 7 库移植）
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

| 缺口 | 来源 | 说明 |
|---|---|---|
| `internal/pkce` | `utils/pkce.py` | verifier / S256 challenge |
| auth 客户端 | `auth_worker.py` | authorize URL → `password/verify` → `mfa/verify` → `oauth/token` |
| `internal/sentinel` | `sentinel.py` | **发请求 + 解析响应**。我们目前只有 builder（`BuildSentinelRequestBody`），没有 HTTP 调用与 `proofofwork{required,seed,difficulty}` 解析。**flow 必须参数化**：Python 用 `password_verify`/`verify_mfa`，我们 `prooftoken.DefaultFlow="chatgpt"` 是 chatgpt.com 会话流专用，**不可复用** |
| `internal/totp` | `get_totp` | MFA 用。**已验证**（见 §6.2） |
| JWT payload 解析 | `parse_jwt_payload` | 免验签取 claim |

### 3.3 注册链路：谁都没有，必须抓

- 账号创建端点状态机（邮箱可用性 → 建号 → 推进 `continue_url` → 邮箱验证码 → 取 code）
- 注册 flow 名（可能 `username_password_create`）
- **auth 域 `p` 配置格式：19 字段 vs 25 字段** —— 两个版本并存，抓包定
- 表单级 CF Turnstile → 需要 `internal/solver`（前序 spec §5 已设计接口但推迟）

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

- 新增 `internal/sentinel` 时 **flow 是入参**，`prooftoken.DefaultFlow` 保持 `"chatgpt"` 不动（那是 chatgpt.com 会话流）。
- 若抓包确认 auth 域用 19 字段 `p`：**在 `internal/sentinel` 内建变体**，不改 `internal/prooftoken`（前序 spec §3 的"原样复制、不改库逻辑"原则继续适用）。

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
 └─ auth.Login(ctx, cfg{Email, Password, TOTPSecret, Proxy})
     1-3. 同注册（authorize → sentinel → PoW）
     4. POST /api/accounts/password/verify  body={"password"}
        → 响应含 continue_url（取 code=）
        → 或 page.type=="mfa_challenge" → POST /api/accounts/mfa/verify {id,type:"totp",code}
     5. POST /api/accounts/oauth/token → token
```

### 6.3 邮件读取（已验证可用）

`outlook.txt` 格式：`email----password----client_id----refresh_token`（100 组），正好对上 `mailclient.Payload{Email, ClientID, RefreshToken}`。

实测：`[graph] success=true protocol=graph count=6`；`[imap] error: unexpected status 501`（**该账号只支持 graph 协议**，两种协议需按账号择一 —— 与 mailclient README 描述一致）。

---

## 7. 阶段划分

| 阶段 | 内容 | 产物 | 依赖 |
|---|---|---|---|
| **P0** | cloakbrowser + js-reverse 抓注册流程 | md：端点、payload、flow 名、`p` 字段数、验证码形式（码/链接）、2FA 绑定端点 | MCP 已就绪 |
| **P1** | 实现 `pkce`/`sentinel`/`totp`/`auth`/`register` + `cmd/regtest` | 库 + CLI，跑通到「验证码待注入」 | P0 |
| **P2** | `mailbox` 自动取码 | 全自动单账号注册 | P1 |
| **P3** | 批量 / 代理池 / 其他挑战形态 | 可选 | P2 |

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

---

## 12. 开放项（P0 抓包后定）

- 注册端点全路径 + payload 字段
- 注册 sentinel flow 名
- auth 域 `p` 配置是 19 还是 25 字段、SDK 版本号
- 邮箱验证是验证码还是验证链接
- 2FA 绑定端点与 payload
- 注册是否需要表单级 CF Turnstile（决定 `internal/solver` 是否必须）
- `oai-sc` / `oai-did` 在注册流中的确切设置时机
