# P4-5 · Task 2 评审报告 —— 网关接线(鉴权 + 白名单/限流按令牌)

- **被评审**：代码提交 `2e02023`（`internal/gateway/token.go` + `internal/gateway/token_test.go` + `internal/gateway/server.go`）/ 报告提交 `d3d88bf`
- **需求来源**：`docs/superpowers/plans/2026-12-03-p4-5-access-token.md`（§二 L1~L24 / §三·3.4 / §三·3.5 / §三·3.6 / §五·5.1 / §五·5.4 / §六）
- **评审员**：任务评审员（只读；除本报告外未改动仓库任何文件）
- **评审日期**：2026-12-03

---

## 一、结论

| 维度 | 判定 | 说明 |
|---|---|---|
| **规格符合性** | ✅ | §二 的 L1~L24 与 §五 的 T45.13~T45.23 **逐条**满足；`token.go` / `token_test.go` 与方案**逐字一致**（md5 相同） |
| **代码质量** | ✅ | 命名、注释、错误处理、测试卫生均达标；无凭据外泄 |
| **新引入的问题** | — | **Critical 0 条 / Important 1 条 / Minor 3 条**（详见第四节） |

**是否通过：通过（附条件）。**

- 条件：把 **I-1**（鉴权后 `ctx` 里没有令牌）写进 **P4-6 的义务**（方案 §七）并在卡片里留痕。
  本 Task 的代码**不必返工** —— 实现与方案 §3.5 ④ 逐字一致是本卡的硬要求，I-1 是方案层面的口径问题，不是实施偏差。
- **需要人工拍板 1 条**：I-1 要么留在 P4-6 处理，要么本卡破例补一行（会打破「逐字照抄」）。见第七节。

---

## 二、T45.13 ~ T45.23 逐条核对（**逐条核对，未抽样**）

| 编号 | 用例 | 钉住什么 | 评审员核对 | 结果 |
|---|---|---|---|---|
| T45.13 | `TestAuthValidToken` | 带对令牌的请求照常生图(200) | 实现里 `Authenticate` → `Resolve` 成功 ⇒ 200；实测 PASS | ✅ |
| T45.14 | `TestAuthSchemeIsCaseInsensitive` | scheme 大小写不敏感 | `BearerSecret` 用 `strings.EqualFold` 比 `"bearer "` ⇒ `Bearer`/`bearer`/`BEARER`/`BeArEr` 全认；实测 PASS | ✅ |
| T45.15 | `TestAuthRejects` | 缺头/非 bearer/空 bearer/只有 bearer 一词/未知 secret/已吊销 ⇒ 一律 401 | 六个子用例实测全 PASS；`Authenticate` 对「没头 / scheme 不对 / 空 secret / 查不到 / 已吊销」一律返回同一个 `errInvalidToken` | ✅ |
| T45.16 | `TestAuthErrorBodyLeaksNothing` | 401 正文不含 secret / 哈希 / id，`type`/`code` 正确 | 实测正文 = `{"error":{"message":"访问令牌无效","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}`；含 secret=false / 含 hash=false / 含 id=false | ✅ |
| T45.17 | `TestAuthOptional` | 不装鉴权器 ⇒ 行为与本卡之前完全一致(200) | `authenticator == nil` ⇒ 整个鉴权块跳过，`server.go` 相对基线只多了字段与装配两项 ⇒ P4-1~P4-4 的既有调用方零影响；既有六个测试文件一个字节没动，随全量测试全绿 | ✅ |
| T45.18 | `TestAuthBeforeWhitelist` | 令牌不对 ⇒ 401(不是 403) | 鉴权块在白名单检查**之前** ⇒ 实测 401 | ✅ |
| T45.19 | `TestWhitelistByToken` | 白名单按 token id 判定 | `TokenWhitelistKey` 返回 `(零地址, tok.ID)`；`whitelistEntry.matches` 的默认分支命中 id ⇒ 名单内 200 / 名单外 403；实测 PASS | ✅ |
| T45.20 | `TestRateLimitPerToken` | 限流按令牌分桶 | `TokenRateLimitKey` 返回 `tok.ID` ⇒ 甲乙各一个桶；实测 PASS | ✅ |
| T45.21 | `TestAuthFailureDoesNotConsumeLimiter` | 401 的请求不消耗限流令牌(一个桶都不建) | 鉴权在限流块**之前** ⇒ `limiter.Allow` 根本没被调用 ⇒ `len(lim.buckets) == 0`；实测 PASS | ✅ |
| T45.22 | `TestBearerSecret` | 边界：空头 / `Basic` / `BearerXabc` / 多余空白 | 十个用例全 PASS；`Bearer`（无空格）被 `len(header) <= len(prefix)` 挡掉、`"Bearer "` 被 TrimSpace 后为空挡掉 | ✅ |
| T45.23 | `TestTokenFromContext` | 令牌能进 context 也能取回来 | `WithToken` 用私有空结构体键 `tokenCtxKey{}`；实测 PASS。**另经副本探针实测**：`r.Context()` 里**确实**有令牌 | ✅ |

### 决策逐条（L1~L24 中属本 Task 的部分）

| 决策 | 核对 | 结果 |
|---|---|---|
| L6 请求头 `Authorization: Bearer <secret>`，scheme 大小写不敏感但只认 bearer | `BearerSecret` = `EqualFold("bearer ")` + 只取 bearer | ✅ |
| L7 鉴权失败一律 401，`type=invalid_request_error` / `code=invalid_api_key`，固定文案 | `writeInvalidAPIKey` 固定文案，正文不含 secret/哈希/id | ✅ |
| L8 鉴权在 `handleImages` 最前面(白名单之前、读请求体之前) | 实现顺序：鉴权 → 白名单 → 读体 → 解析 → 限流 → 取号 | ✅ |
| L9 鉴权可选，不装 ⇒ 行为一个字不变 | `authenticator == nil` 时整块跳过 | ✅ |
| L10 令牌放进 request 的 context | `WithToken` / `TokenFromContext` | ✅ |
| L11 白名单按令牌判定，返回(零地址, token id) | `TokenWhitelistKey` | ✅ |
| L12 限流按令牌分桶，没有令牌时退化到按 IP | `TokenRateLimitKey` | ✅ |
| L16 `name` 不参与鉴权 | `token.Service.Resolve` 只按 secret 哈希查 | ✅ |
| L17 给 P4-6 留 `TokenFromContext` 口子 | 已留（**但见 I-1**） | ⚠️ |
| L18 三组错误码不许混 | 401=`invalid_api_key` / 403=`ip_not_allowed` / 429=`rate_limit_error`，三组常量各归各文件 | ✅ |
| L19 仓库位置 `internal/gateway/token.go` | 一致 | ✅ |
| L20 不做运维入口 | 本 Task 未做 | ✅ |

---

## 三、实现与方案的逐字比对

### 3.1 `internal/gateway/token.go` 对方案 §三·3.4

从**索引版**方案（`git show :docs/superpowers/plans/…`）抽出 §3.4 的代码块，与索引版实现逐字节比对：

```
$ sed -n '721,877p' plan_lf.md > plan_34.go   # 方案 §3.4 代码块
$ git show :internal/gateway/token.go > impl_token.go
$ diff plan_34.go impl_token.go    # 无输出
$ md5sum plan_34.go impl_token.go
c6438501ca9db220424fc101850d2698  plan_34.go
c6438501ca9db220424fc101850d2698  impl_token.go
```

**⇒ 逐字一致，零差异。**

### 3.2 `internal/gateway/token_test.go` 对方案 §五·5.4

```
$ sed -n '1443,1751p' plan_lf.md > plan_54.go  # 方案 §5.4 代码块
$ git show :internal/gateway/token_test.go > impl_token_test.go
$ diff plan_54.go impl_token_test.go   # 无输出
$ md5sum plan_54.go impl_token_test.go
444e0334302a46a0c1741354b3ed7cad  plan_54.go
444e0334302a46a0c1741354b3ed7cad  impl_token_test.go
```

**⇒ 逐字一致，零差异。**

### 3.3 `internal/gateway/server.go` 对「基线 + §三·3.5 四处」

`git diff f58c4fd 2e02023 -- internal/gateway/server.go` 共 **4 个 hunk**，与 §3.5 的四处**一一对应**：

| §3.5 | 位置 | 核对 |
|---|---|---|
| ① `Server` 结构体加 `authenticator *TokenAuthenticator` | `whitelist *Whitelist` 之后 | ✅ 逐字一致 |
| ② `ServerOptions` 加 `Authenticator *TokenAuthenticator` | `Whitelist *Whitelist` 之后 | ✅ 逐字一致 |
| ③ `NewServer` 里装配 `authenticator: opts.Authenticator` | `whitelist: opts.Whitelist,` 之后 | ✅ 逐字一致 |
| ④ `handleImages` 最前面加鉴权块 | `ctx := r.Context()` 之后、白名单检查之前 | ✅ 逐字一致（含注释与空行） |

**唯一的多余 hunk 是 `&Server{…}` 复合字面量的空白对齐重排**（8 行，纯空白）：
新增键名 `authenticator`(14 字符) 比原有的 `rateLimitKey`(12 字符) 长 ⇒ `gofmt` 必然重排整个字面量的对齐列。
**只动空白，不动任何键名、值或语句** ⇒ 不是「第五处功能改动」。协调方已在方案 §八·第六轮明确裁定「保 gofmt 干净」。

**⇒ 除 gofmt 的机械空白重排外，逐字一致，零语义差异。**

### 3.4 越权检查

| 检查 | 结果 |
|---|---|
| `git diff --stat f58c4fd 2e02023` | **只有** `internal/gateway/server.go` / `token.go` / `token_test.go` 三个文件 |
| `git diff --stat 2e02023 HEAD` | 只有报告文件 + 方案 + 卡片（协调方提交的文档） |
| `internal/token/**`、`internal/pool/**`、`internal/imgapi/**`、`go.mod` / `go.sum` | **一个字节未动**（diff 为空） |
| `internal/gateway/` 下的六个既有测试文件（含 P4-4 的 `TestWhitelistMatchesExactIdentity`） | **一个字节未动**（diff 为空）；实测该用例仍 PASS |
| 提交方式 | 代码提交 `2e02023` 只含那三个文件；报告提交 `d3d88bf` 只含报告文件；两个提交都带 `Co-Authored-By: Claude Code <noreply@anthropic.com>` |
| 评审期间 | 评审员**未改动仓库任何文件**（`git status --porcelain` 为空） |

---

## 四、新引入的问题

### Critical —— **0 条**

无。

### Important —— **1 条**

**I-1（重要，不阻塞本卡）：鉴权之后 `ctx` 里其实没有令牌，而 `generateAll` 拿到的就是它。**

- **事实**：`handleImages` 的第一行是 `ctx := r.Context()`，**在鉴权块之前**；鉴权块里做的是 `r = WithToken(r, tok)` ——
  `r` 被换成了带令牌的新 request，但**局部变量 `ctx` 仍指向旧的 context**。
  随后 `s.generateAll(ctx, req)` 传下去的就是这个**不带令牌**的 `ctx`。
- **副本探针实测（仓库外副本，已删）**：
  ```
  PROBE: 鉴权后的 ctx 里没有令牌(generateAll 拿到的就是它)
  PROBE: r.Context() 里有令牌
  ```
- **为什么重要**：方案 §七 把 **`gateway.TokenFromContext(ctx)`** 指定为 P4-6（按 apikey 查用量）的取数口子，
  并写明「用量记账按 token id 归集」。若 P4-6 在 `generateAll` 这条链上记账，**`TokenFromContext(ctx)` 恒为空**
  ⇒ 用量会静默归不到 token id 上（退化成按 IP / 匿名），而且**不报错、不告警**。
- **为什么不算实施偏差**：方案 §3.5 ④ 的参考实现就是**逐字如此**，实施者照抄没有错。
  ⇒ 这是**方案层面的口径问题**，修它就打破「逐字照抄」这条硬要求 ⇒ 需要协调方拍板（见第七节）。
- **最小修法（仅供拍板参考）**：把 `ctx := r.Context()` 挪到鉴权块**之后**，或在鉴权块里补一句 `ctx = r.Context()`。

### Minor —— **3 条**

**M-1（按令牌判白名单/限流是纯 opt-in，漏配就静默退回按 IP）。**
`NewServer` 里**没有**「装了鉴权器 ⇒ 默认按令牌分桶 / 按令牌判白名单」的联动：
`ServerOptions.RateLimitKey` 不给 ⇒ 仍是 `defaultRateLimitKey`(按 IP)；`WhitelistOptions.Key` 不给 ⇒ 仍是按 IP。
⇒ 装了鉴权器但漏配限流 key 时，限流仍按 IP 算 —— **静默、无告警**。
方案 L11/L12 只规定了这两个 key func 的语义，没有规定「装鉴权器就自动切过去」⇒ 属配置面观察，不是缺陷；
建议在 P5-2（配置下发）时把「令牌维度必须一起下发」写进义务。

**M-2（白名单按令牌判时，名单里的 IP 条目永远不匹配且无提示）。**
`TokenWhitelistKey` 返回**零地址** ⇒ `whitelistEntry.matches` 的 IP 分支要求地址有效 ⇒ **IP 条目永远不命中**。
一份「IP + token id 混装」的名单在按令牌判定下 ⇒ IP 条目**静默失效**，表现为「明明在名单里却是 403」。
方向是 fail-closed（安全上没问题），但方案 L11 明写「一份名单里不混装」，而实现**既不阻止也不告警**。
（方案 §一 已说明这是 P4-4 白名单结构决定的、本卡不改白名单实现 ⇒ 只记为观察。）

**M-3（实施报告的变异条数口径已过时）。**
报告第三章写「十四条：Task 2 的八条 + Task 1 的六条」，但方案 §六 在**修复轮 3 之后**，Task 1 的变异已变成**十三条**
（修复轮新增的 M15 / M16 / M17 / M18 / M19 / M20 / M21 未被复跑）。
本 Task **没有改 `internal/token/**`**（diff 为空、md5 未变）⇒ **无代码风险**；只是报告的条数与方案 §六 对不上，建议在卡片里订正口径。

**另外两条观察（不单列档位）**：
- 401 响应**没有** `WWW-Authenticate` 头（RFC 7235 建议 401 带该头）。OpenAI 兼容接口不强制 ⇒ 仅记录。
- `TokenResolver` 的注释写着「测试要能塞假解析器」，但 §5.4 的测试**全部用真的 `*token.Service`** ⇒ 该接口的解耦价值没有被用例覆盖（YAGNI 角度的小冗余）。方案 §3.4 逐字如此 ⇒ 只记录。

### 逐项回答派单里的专项检查

| 检查项 | 结论 |
|---|---|
| 401 的正文有没有夹带 secret / 哈希 / token id？ | **没有**。正文实测 `{"error":{"message":"访问令牌无效","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}`；`writeInvalidAPIKey` 无任何插值 |
| 鉴权的顺序对不对(401 在白名单之前 ⇒ 401 不消耗限流令牌)？ | **对**。顺序 = 鉴权 → 白名单 → 读体 → 解析 → 限流 → 取号；401 时 `limiter.Allow` 压根没被调用（`lim.buckets` 长度为 0，实测） |
| 不装鉴权器时行为与 P4-5 之前完全一致？ | **一致**。`server.go` 相对基线只多一个字段 + 一行装配；P4-1~P4-4 的既有测试文件一个字节未动且全绿 |
| scheme 大小写不敏感 / 空 bearer / 多余空白钉住了没有？ | **都钉住了**（T45.22 的十个用例） |
| 令牌有没有真的进 context？ | **进了**（副本探针：`r.Context()` 里有令牌；`TokenFromContext` 取得到） |
| 白名单与限流是不是**都**按 token id 判定？ | **都是**：`TokenWhitelistKey` 返回 `tok.ID`；`TokenRateLimitKey` 返回 `tok.ID` |
| 白名单按令牌判时会不会和按 IP 判混装？ | **不会误判**（IP 条目永远不命中 ⇒ fail-closed），但**会静默失效且无提示** ⇒ 见 M-2 |
| `server.go` 的四处改动有没有第五处？ | **没有第五处功能改动**；只有 gofmt 机械重排的 8 行空白（协调方已裁定） |
| 既有测试文件有没有被改？ | **没有**（`git diff f58c4fd HEAD -- internal/gateway/` 只含 `server.go` / `token.go` / `token_test.go`） |
| `go test ./... -count=1` 清掉 `OPENAI_*` 后是不是全绿？ | **全绿**（实测，见第六节） |

---

## 五、八条变异（评审员独立复跑）

**做法**：仓库**外**的副本 `D:/tmp/p45t2review/`（`git archive HEAD | tar -x`），另备 pristine 快照；
每条：打印锚点命中次数（必须 = 1）⇒ 打上变异 ⇒ `go test ./internal/token/ ./internal/gateway/ -count=1`（剥掉 `OPENAI_*`）
⇒ 判定**红在断言失败**（编译失败 / panic 都算假红）⇒ `cp` 回 pristine + md5 比对 ⇒ 还原后重跑必须全绿。
⚠️ **全程零 `git checkout`**；副本**跑完即删**（`rm -rf D:/tmp/p45t2review`），**未入库**。

> ⚠️ **评审员的第一版脚本有 bug 并已改正**（与协调方第一版犯的是同一类错，特此记录）：
> ① 第一版用「`鉴权在最前面` / `白名单在最前面`」这种**中文短语**当锚点 ——
>    而 `ServerOptions` 的注释里也写着「⚠️ **装了就必须带令牌** —— 鉴权在最前面…」⇒ **锚点命中 2 次**，
>    剪块剪错了地方 ⇒ **编译失败 = 假红**。
> ② 改成**代码行锚点**（`\tif s.authenticator != nil {` / `\tif s.whitelist != nil && …` / `\tif s.limiter != nil {`，
>    各命中 1 次）后重跑 ⇒ 8/8 真红。
> **该 bug 只在副本里，仓库里的实现一个字节都没动过。**

| 编号 | 变异点 | 锚点命中 | 红点类型 | 红的用例 | 变异后 md5 | 还原后 md5 一致 | 还原后 |
|---|---|---|---|---|---|---|---|
| **P45-M4** | 鉴权失败写 403（`writeInvalidAPIKey(w)` → `writeIPNotAllowed(w)`） | **1** | **断言失败**(无编译失败/无 panic) | `TestAuthRejects`(6 子用例) / `TestAuthErrorBodyLeaksNothing` / `TestAuthBeforeWhitelist` / `TestAuthFailureDoesNotConsumeLimiter` | `186be0d429ed49bb5859f846822defab` | ✅ | rc=0 |
| **P45-M5** | 鉴权块与白名单块**整块对调** | 鉴权块 1 / 白名单块 1 | **断言失败** | `TestAuthBeforeWhitelist` / `TestWhitelistByToken` | `68d486789ad46e2bb640c6dc37cfdeb6` | ✅ | rc=0 |
| **P45-M6** | 白名单 key 不给 token id（加 `ip:` 前缀） | **1** | **断言失败** | `TestWhitelistByToken` | `22b6e445205fa2f772419634cd67e62b` | ✅ | rc=0 |
| **P45-M7** | 限流 key 退回按 IP（整块换成 `return defaultRateLimitKey(r)`） | **1** | **断言失败** | `TestRateLimitPerToken` | `a000c6a818f7fbe45698804ff2d6654b` | ✅ | rc=0 |
| **P45-M8** | 令牌没进 context（`WithToken` 直接 `return r`） | **1** | **断言失败** | `TestWhitelistByToken` / `TestRateLimitPerToken` / `TestTokenFromContext` | `b3952956defbe557887ac16404a74b2a` | ✅ | rc=0 |
| **P45-M9** | 不剥 scheme（整个头当 secret） | **1** | **断言失败** | `TestAuthValidToken` / `TestAuthSchemeIsCaseInsensitive` / `TestBearerSecret` / `TestWhitelistByToken` / `TestRateLimitPerToken` | `c4780490b194e1a598a1595c09351b6d` | ✅ | rc=0 |
| **P45-M13** | 鉴权挪到**限流块之后**（限流块与 `generateAll` 之间） | 鉴权块 1 / 限流块 1 | **断言失败** | `TestAuthFailureDoesNotConsumeLimiter` / `TestAuthBeforeWhitelist` / `TestWhitelistByToken` / `TestRateLimitPerToken` | `ac6dc3a995ca71c306b6cd8198a13505` | ✅ | rc=0 |
| **P45-M14** | 解析失败就放过（**只换中间那一行**：`return token.Token{}, errInvalidToken` → `return token.Token{}, nil`，保留 `if err != nil {` 与 `}`） | **1** | **断言失败** | `TestAuthRejects`(未知 secret / 已吊销) / `TestAuthErrorBodyLeaksNothing` / `TestAuthBeforeWhitelist` / `TestAuthFailureDoesNotConsumeLimiter` | `778714382b335998a84441817e549dc1` | ✅ | rc=0 |

**⇒ 8/8 真红**：锚点命中数全为 1、**红在断言失败**（**无编译失败、无 panic**）、md5 还原一致、还原后全绿。**

补充说明两点：
- **M13 的位置**：鉴权块只挪到**限流块之后**（限流块与 `generateAll` 之间）——
  限流块里用了 `req.N`，挪到限流块**之前**会让 `req` 还没定义 ⇒ 编译失败 = 假红。本轮就是这么做的，**编译通过、红在断言**。
- **M5 / M13 的变异后 md5 与实施报告里的不同**（报告 `55945630…` / `45a81707…`，本轮 `68d48678…` / `ac6dc3a9…`）——
  因为**剪块时空白行的处理方式不同**，**变异语义完全相同** ⇒ 不影响结论。

**Task 1 的变异**：本轮评审范围是 Task 2 的八条；Task 1 的 `internal/token/**` 在本 Task **一个字节未动**（diff 为空）⇒ 方案 §八 Task 2 Step 6 要求的「重跑 Task 1 的变异」在代码层面无新风险（实施报告已重跑六条；口径问题见 M-3）。

---

## 六、评审员实际跑过的命令与真实输出

### 6.1 全量 build / vet / test（**剥掉 `OPENAI_*`**）

```
$ cd D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates
$ go build ./...          # rc=0，无输出
$ go vet ./...            # rc=0，无输出
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.663s
ok  	gptrgtry/internal/auth	0.340s
ok  	gptrgtry/internal/browserfp	0.695s
ok  	gptrgtry/internal/fingerprint	0.688s
ok  	gptrgtry/internal/gateway	0.413s
ok  	gptrgtry/internal/httpclient	0.846s
ok  	gptrgtry/internal/imgapi	0.527s
ok  	gptrgtry/internal/mailbox	1.824s
ok  	gptrgtry/internal/pkce	0.706s
ok  	gptrgtry/internal/pool	4.572s
ok  	gptrgtry/internal/pool/authrefresh	0.254s
ok  	gptrgtry/internal/pool/errmap	0.605s
ok  	gptrgtry/internal/pool/imgquota	0.248s
ok  	gptrgtry/internal/pool/sqlite	3.152s
ok  	gptrgtry/internal/prooftoken	0.641s
ok  	gptrgtry/internal/proxy	0.162s
ok  	gptrgtry/internal/register	0.229s
ok  	gptrgtry/internal/sentinel	0.311s
ok  	gptrgtry/internal/so	0.481s
ok  	gptrgtry/internal/token	1.527s
ok  	gptrgtry/internal/totp	0.400s
ok  	gptrgtry/internal/turnstile	0.653s
ok  	gptrgtry/internal/util	0.532s
test rc=0
```

### 6.2 T45.13~T45.23 逐个跑（`-v`）

```
--- PASS: TestAuthValidToken (0.00s)
--- PASS: TestAuthSchemeIsCaseInsensitive (0.00s)
--- PASS: TestAuthRejects (0.00s)          [6/6 子用例全 PASS]
--- PASS: TestAuthErrorBodyLeaksNothing (0.00s)
--- PASS: TestAuthOptional (0.00s)
--- PASS: TestAuthBeforeWhitelist (0.00s)
--- PASS: TestWhitelistByToken (0.00s)
--- PASS: TestRateLimitPerToken (0.00s)
--- PASS: TestAuthFailureDoesNotConsumeLimiter (0.00s)
--- PASS: TestBearerSecret (0.00s)
--- PASS: TestTokenFromContext (0.00s)
ok  	gptrgtry/internal/gateway	0.205s
```

### 6.3 索引版 gofmt（**输出全为空 = 干净**）

```
$ for f in internal/gateway/token.go internal/gateway/token_test.go internal/gateway/server.go; do git show :$f | gofmt -d; done
--- internal/gateway/token.go ---
(end)        ← 空
--- internal/gateway/token_test.go ---
(end)        ← 空
--- internal/gateway/server.go ---
(end)        ← 空
```

### 6.4 401 正文取证（仓库外副本上的临时探针，跑完即删）

```
401 正文 = {"error":{"message":"访问令牌无效","type":"invalid_request_error","param":null,"code":"invalid_api_key"}}
含 secret=false 含 hash=false 含 id=false
名单内令牌状态码 = 200
```

### 6.5 `ctx` 与 `r.Context()` 的差别取证（副本探针，I-1 的依据）

```
PROBE: 鉴权后的 ctx 里没有令牌(generateAll 拿到的就是它)
PROBE: r.Context() 里有令牌
```

### 6.6 逐字比对（见第三节）

```
$ diff plan_34.go impl_token.go        # 无输出
$ diff plan_54.go impl_token_test.go   # 无输出
md5: c6438501ca9db220424fc101850d2698 / 444e0334302a46a0c1741354b3ed7cad  （方案与实现各一对，同值）
```

### 6.7 既有文件未被改 / 仓库未被评审员改动

```
$ git diff --stat f58c4fd 2e02023
 internal/gateway/server.go     |  37 +++--
 internal/gateway/token.go      | 157 +++++++++++++++++++++
 internal/gateway/token_test.go | 309 +++++++++++++++++++++++++++++++++++++++++
 3 files changed, 495 insertions(+), 8 deletions(-)

$ git diff --stat 2e02023 HEAD
 docs/orchestration/reports/P4-5-task2-report.md | 476 +++
 docs/orchestration/tasks/P4-5.md                   |  48 ++-
 .../plans/2026-12-03-p4-5-access-token.md          |  40 ++-
 3 files changed, 558 insertions(+), 6 deletions(-)

$ git status --porcelain      # 空 —— 评审员未改动仓库任何文件
```

### 6.8 清理

```
$ rm -rf D:/tmp/p45t2review      # 变异副本与脚本已删除，未入库
```

---

## 七、需要人工拍板的问题

**1 条：I-1（鉴权后 `ctx` 里没有令牌）怎么收口？**

- **选项 A（本轮建议）**：**不改本卡的代码** —— 实现与方案 §3.5 ④ 逐字一致是本卡硬要求。
  把 I-1 写进**方案 §七 的「交给下游的义务」**，明确告诉 P4-6：
  「用量记账点若落在 `generateAll` 这条链上，**不能**用 `TokenFromContext(ctx)`（那里恒为空），要用 `TokenFromContext(r.Context())`，
  或者在记账点把 request 一并传下去」；同时在 `docs/orchestration/tasks/P4-5.md` 里留痕。
- **选项 B**：本卡破例补一行（把 `ctx := r.Context()` 挪到鉴权块之后，或在鉴权块里补 `ctx = r.Context()`）⇒ **打破「逐字照抄」**，
  需要相应改方案 §3.5 ④ 并重跑 M13 等与鉴权块位置相关的变异。
- **选项 C**：认定这不是问题（P4-6 的记账点另起炉灶，不走 `generateAll`）⇒ 那也要在卡片里写明，否则下游还会踩。

**其余无。**（M-1 / M-2 / M-3 均为记录性观察，不需拍板；M-3 建议在卡片里订正变异条数口径。）

---

## 八、给协调方的一句话

> Task 2 的实现与方案**逐字一致**（两个新文件 md5 相同、`server.go` 只多出 gofmt 的空白重排），
> T45.13~T45.23 **十一条逐条**通过、八条变异 **8/8 真红**、全仓 build/vet/test 全绿、越权检查干净 ⇒ **通过**；
> 唯一需要在方案层面收口的是 **I-1**：鉴权后 `ctx` 里没有令牌，而 P4-6 的取数口子恰恰是 `TokenFromContext(ctx)`。
