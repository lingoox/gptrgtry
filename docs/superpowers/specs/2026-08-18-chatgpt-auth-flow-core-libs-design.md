# ChatGPT 登录/注册 核心库设计

日期：2026-08-18
项目：`gptrgtry`（Go 模块）
状态：设计定稿，待评审

---

## 1. 背景与目标

目标是搭建 ChatGPT 平台注册/登录代理的**基础核心库**，能力来源是 `aurora_upstream` 已经逆向好的一批库（浏览器指纹、sentinel/proof token、session-observer VM、turnstile VM、TLS 指纹 HTTP client）。本项目把这一批基础库落地到独立工程 `gptrgtry`，并新增一个**挑战库**，支撑上层"邮箱+密码登录"与"新账号注册"两条流程。

分层：

```
┌─────────────────────────────────────────────┐
│  上层流程（调用方/用户实现）                  │
│  登录流：L1 init → L2 submit → L3 code → L4 exchange │
│  注册流：R1 init → R2 submit → R3 verify → R4 exchange │
└─────────────────────────────────────────────┘
                      │ 消费
┌─────────────────────────────────────────────┐
│  本项目（gptrgtry 核心库）                    │
│  browserfp / fingerprint / prooftoken / so   │
│  / turnstile / httpclient / util（复制）      │
│  + solver（新增挑战库）                       │
└─────────────────────────────────────────────┘
```

## 2. 范围划分

| 交付 | 归属 | 状态 |
|---|---|---|
| 复制 7 个基础库到 gptrgtry 并落地编译 | **本项目（Claude）** | **当前里程碑** |
| 登录/注册流程步骤编排 | **用户** | 用户负责 |
| 服务壳 / HTTP API | **用户** | 用户负责 |
| 真实流程抓包（cloakbrowser + js-reverse MCP） | **用户** | 用户负责；抓包结果以 md 形式交本项目校准核心库 |
| 挑战库 `internal/solver`（接口 + CloakSolver + VMSolver + Router） | **本项目（Claude）** | **推迟**：用户尚未定集成方式，等定后另起里程碑 |

**当前里程碑 = 复制 7 个基础库并编译运行通过。**

**边界**：复制的库**原样落地**（只改 import 路径），不在 gptrgtry 内改进它们；改进回 aurora_upstream 做。

## 3. 项目布局

```
D:/lingoox_workspace/gptrgtry/
├── go.mod                        module gptrgtry
├── internal/
│   ├── browserfp/      [复制] 指纹数据池 + Profile
│   ├── fingerprint/    [复制] Build25 指纹算法
│   ├── prooftoken/     [复制] requirements / proof token + sentinel 头
│   ├── so/             [复制] session-observer VM（collector/snapshot）
│   ├── turnstile/      [复制] sentinel dx VM 求解器
│   ├── httpclient/     [复制] AuroraHttpClient 接口 + bogdanfinn TLS 实现
│   ├── util/           [复制] FixedUserAgent 等
│   └── solver/         [新增] 挑战库
│       ├── solver.go       Challenge / Solution / Solver 接口 / Router
│       ├── cloak.go        CloakSolver（HTTP 调 cloakbrowser 服务）
│       ├── vm.go           VMSolver（包装 internal/turnstile.SolveDX）
│       └── config.go       配置（CLOAKBROWSER_URL、超时）
└── docs/
    └── superpowers/specs/     本文件
```

**复制策略**：
- 源：`D:/lingoox_workspace/aurora_upstream`，模块路径 `aurora`。
- 复制后把 `aurora/...` import 改写为 `gptrgtry/...`。
- 传递依赖：`httpclient` 依赖 `bogdanfinn/tls-client`（外部，进 go.mod）；`prooftoken` 依赖 `internal/browserfp` + `util`；`so`/`turnstile` 依赖 `internal/browserfp`；`fingerprint` 依赖 `internal/browserfp`。均在复制范围内。
- 复制时保留各自的 `_test.go` 单测。

## 4. 复制库对外 API（消费面，供上层流程使用）

### 4.1 `internal/browserfp`
- `Init()` / `Get() *Profile` / `Generate(rng *rand.Rand) *Profile`
- 数据池：`UserAgents`、`Languages`、`Platforms`、`DocumentKeys`、`WindowKeys`、`NavigatorProbes`、`ScriptURLs`
- `LanguageJoin(code)` / `LanguageSlices()` / `VendorForPlatform(platform)`
- `Profile` 字段：WebGL、语言、平台、屏幕、硬件并发、设备内存、JS heap、网络、时区等

### 4.2 `internal/fingerprint`
- `Options`（UA/语言/平台/屏幕/时区/buildID/…）+ `DefaultOptions()`
- `Build25(opts Options) []any` — 25 元素指纹数组，对齐 sentinel SDK

### 4.3 `internal/prooftoken`
- `Config` + `NewConfig(userAgent)`、`c.GenerateRequirementsToken()`、`c.SolveProofOfWork(seed, difficulty)`
- 包级：`SolveProofToken(seed, difficulty, userAgent)`、`BuildFailToken(errMsg)`、`BuildSentinelRequestBody(p, deviceID, flow)`、`BuildSentinelTokenHeader(p, turnstileToken, sentinelToken, deviceID, flow)`
- 常量：`PrefixRequirements` / `PrefixProof` / `Suffix` / `DefaultFlow`

### 4.4 `internal/so`
- `Session` + `NewSession(reqToken, collectorDX)`、`s.Start()`、`s.Snapshot(snapshotDX)`
- `BuildToken(soResult, chatReqToken, deviceID, flow)`

### 4.5 `internal/turnstile`
- `SolveDX(requirementsToken, dx) (string, error)` — sentinel 型挑战求解

### 4.6 `internal/httpclient`
- `AuroraHttpClient` 接口：`Request(method, url, headers, cookies, body)`、`SetProxy(url)`、`SetCookies(rawUrl, cookies)`、`GetCookies(rawUrl)`
- `HttpMethod`（GET/POST/…）、`AuroraHeaders`
- `bogdanfinn.NewStdClient() *TlsClient`（TLS 指纹实现）

### 4.7 `internal/util`
- `FixedUserAgent` 等（按实际复制）

## 5. 挑战库 `internal/solver`（新增）

> **状态：推迟。** 本节保留设计作为参考；实现待用户定 cloakbrowser/solver 的集成方式后另起里程碑。

### 5.1 类型与接口

```go
type ChallengeKind int

const (
    KindForm     ChallengeKind = iota // 登录/注册表单的 Cloudflare Turnstile
    KindSentinel                      // sentinel dx 型挑战（VM 可解）
)

type Challenge struct {
    Kind    ChallengeKind
    SiteKey string   // KindForm
    PageURL string   // KindForm
    Proxy   string   // 必须与会话同一出口 IP；空 = 直连
    // KindSentinel 专用
    RequirementsToken string
    DX               string
}

type Solution struct {
    Token       string
    CfClearance string // 表单挑战种下的 cf_clearance cookie；可能为空
    Cookies     []*http.Cookie
}

type Solver interface {
    Solve(ctx context.Context, ch Challenge) (*Solution, error)
}
```

### 5.2 实现

- **`CloakSolver`**：HTTP POST 到 `CLOAKBROWSER_URL`，在真浏览器过表单挑战。
  - 请求体契约定死（见 §5.4），把 `SiteKey`/`PageURL`/`Proxy` 透传。
  - 返回 `Solution`（token + cf_clearance + cookies）。
  - cloakbrowser HTTP 服务由用户在后期单独启动；solver 侧只管对契约调用。
- **`VMSolver`**：包装 `internal/turnstile.SolveDX`，解 `KindSentinel`；`KindForm` 返回 `ErrUnsupported`。
- **`Router`**：按 `Challenge.Kind` 分发到注册的实现，未注册的 kind 返回 `ErrUnsupported`。
- 错误：`ErrUnsupported`、`ErrChallengeFailed`、`ErrSolverTimeout`。

### 5.3 配置

```env
CLOAKBROWSER_URL=            # CloakSolver 目标，空则 CloakSolver 返回 ErrUnsupported
SOLVER_TIMEOUT=60s
```

### 5.4 CloakSolver HTTP 契约（初定，Phase 1 抓包后校准）

```
POST {CLOAKBROWSER_URL}/v1/turnstile/solve
req:  {"sitekey":"...","page_url":"https://auth.openai.com/...","proxy":"http://..."}
resp: {"ok":true,"turnstile_token":"...","cf_clearance":"...","cookies":[{"name":"...","value":"...","domain":".chatgpt.com"}]}
```

> 传输层预留可替换：接口先行，HTTP 为默认实现；若 cloakbrowser 后续以别的方式暴露（如 MCP），新增传输实现即可，`Solver` 接口不变。

## 6. 消费面（上层流程如何用）

上层"登录/注册步骤"由用户实现，本项目的库提供：

- **请求**：`httpclient.NewStdClient()`，`client.SetProxy(proxy)`，`client.Request(POST, url, headers, cookies, body)`。
- **指纹**：`browserfp.Init()` / `browserfp.Get()` 拿 Profile；`fingerprint.Build25(opts)` 组装指纹数组。
- **挑战**：`solver.Solve(ctx, Challenge{Kind: KindForm, SiteKey, PageURL, Proxy})` 拿表单 turnstile token + cf_clearance；`solver.Solve(ctx, Challenge{Kind: KindSentinel, RequirementsToken, DX, Proxy})` 走 VM。
- **sentinel 头**：`prooftoken` 的 requirements / proof / header 构造函数。
- **so token**：`so.NewSession(...)` / `Snapshot` / `BuildToken`。
- **产物**：上层把 `access_token`、`session_token`、`cookies` 组织成自己的输出契约（本项目不定义 HTTP API）。

## 7. 测试

- 复制库：随库自带的 `_test.go` 全部保留并通过。
- `solver`：
  - `VMSolver`：用 aurora 里 turnstile 的既有样例（requirements token + dx）跑 `SolveDX`，断言非空。
  - `CloakSolver`：`httptest` mock 一个符合 §5.4 契约的服务器，验证请求体、proxy 透传、响应解析、错误路径；真实 cloakbrowser 的联调为 opt-in（环境变量）。
  - `Router`：kind 分发 + 未注册 kind 报错。
- 校准：用户抓包 md 到位后，按抓包补充契约/常量测试。

## 8. 开发流程（与用户协作）

1. **当前里程碑**：本项目落地复制 7 个基础库，改写 import 路径，`go build` + `go test` 通过。
2. 用户用 cloakbrowser/js-reverse 抓真实注册/登录流，产出 md。
3. 按 md 校准：常量表（sitekey、端点路径、header 名）、需要时补齐库的缺函数。
4. 用户在上层实现流程步骤并集成。
5. `solver` 挑战库：待用户定集成方式后，另起里程碑实现。

## 9. 边界与不做的

- 不实现登录/注册流程编排、不实现服务壳/HTTP API（用户负责）。
- 不做批量账号注册 / 临时邮箱自动开号（明确排除）。
- 不改写 aurora 的库逻辑；改库回 aurora 做，本项目定期同步。
- 表单 Turnstile 的纯代码 VM 求解（无浏览器）v1 不做——`CloakSolver`（真浏览器）是唯一表单挑战路径，`VMSolver` 仅解 sentinel 型。

## 10. 开放项（Phase 1 抓包后定）

- `solver` 挑战库的集成方式未定（cloakbrowser 通过 HTTP 服务还是 MCP 接入），实现整体推迟。
- CloakSolver 与 cloakbrowser 服务的确切请求/响应字段。
- 表单页 turnstile 的 sitekey、提交端点、csrf 机制。
- 邮箱验证是"验证码"还是"验证链接"。
- session_token → access_token 的确切端点在抓包时确认（对齐当前流程版本，带上抓包日期 + build ID）。
