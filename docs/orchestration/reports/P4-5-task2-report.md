# P4-5 · Task 2 实施报告 —— 网关接线(鉴权 + 白名单/限流按令牌)

- **卡片**：`docs/orchestration/tasks/P4-5.md` · Task 2
- **需求来源**：`.superpowers/sdd/2026-12-03-p4-5-access-token/task-2-brief.md`
- **worktree**：`D:\lingoox_workspace\gptrgtry\.claude\worktrees\feature+p2-imgapi-fingerprint-templates`
- **代码提交**：`2e02023`
- **报告提交**：（见本文件提交后的 SHA）
- **状态**：DONE

---

## 一、改了什么

| 文件 | 动作 | 内容 |
|---|---|---|
| `internal/gateway/token.go` | **新建** | 全文照抄 brief §A（方案 §三·3.4）：`TokenResolver` 接口、`TokenAuthenticator` + `NewTokenAuthenticator`、`BearerSecret`、`WithToken` / `TokenFromContext`、`TokenWhitelistKey` / `TokenRateLimitKey`、`writeInvalidAPIKey` |
| `internal/gateway/token_test.go` | **新建** | 全文照抄 brief §D（方案 §5.4）：T45.13~T45.23 十一个用例 + 四个测试辅助函数 |
| `internal/gateway/server.go` | **改四处** | 见下 |
| `docs/orchestration/reports/P4-5-task2-report.md` | **新建** | 本报告 |

### `server.go` 的四处改动（其余一个字未动）

1. **`Server` 结构体加字段**（`whitelist *Whitelist` 之后）：
   ```go
   	// authenticator 是访问令牌鉴权;nil ⇒ **不要求令牌**(P4-5 之前的行为)。
   	authenticator *TokenAuthenticator
   ```
2. **`ServerOptions` 加字段**（`Whitelist *Whitelist` 之后）：
   ```go
   	// Authenticator 是访问令牌鉴权;nil ⇒ **不要求令牌**。
   	//
   	// ⚠️ **装了就必须带令牌** —— 鉴权在最前面,令牌不对的请求连白名单都进不去。
   	// ⚠️ **不装就是老行为** —— P4-1~P4-4 的既有调用方不受影响。
   	Authenticator *TokenAuthenticator
   ```
3. **`NewServer` 里装配**（`whitelist: opts.Whitelist,` 之后）：
   ```go
   		authenticator: opts.Authenticator,
   ```
4. **`handleImages` 最前面加鉴权**（`ctx := r.Context()` 之后、白名单检查之前）：
   ```go
   	// ⚠️ **鉴权在最前面** —— 令牌不对的请求连白名单都不该进(L12:两道门独立,
   	// 但**先后是有讲究的**:先认「你是谁」,再判「你能不能来」)。
   	// ⚠️ **令牌一旦装上就是强制的** —— 少了它就没有身份,后面两道门都无从谈起。
   	if s.authenticator != nil {
   		tok, err := s.authenticator.Authenticate(r)
   		if err != nil {
   			writeInvalidAPIKey(w)
   			return
   		}
   		// ⚠️ **把令牌放进 context** —— 白名单与限流都从 context 里取它(L8)。
   		r = WithToken(r, tok)
   	}
   ```

> ⚠️ **一处必要的连带改动（不是第五处功能改动）**：第 3 处新增字段名 `authenticator`（14 字符）比原有的
> `rateLimitKey`（12 字符）长 ⇒ `gofmt` 会把 `&Server{…}` 那个复合字面量里**所有**键值对的对齐列重新排一次。
> 这是 `gofmt` 的机械要求，不改的话索引版 `gofmt -d` 就不为空（brief Step 5 的验收项）。
> 该连带改动**只动空白**，任何键名、值或语句；`git diff` 里表现为 8 行空白对齐变化。
> 除此之外 `server.go` 里没有第五处改动。

### 没有碰的文件（一个字节都没动）

`internal/token/**`、`internal/gateway/` 下的其它文件（`server_test.go` / `images_test.go` / `limiter_test.go` /
`openai_test.go` / `clientaddr_test.go` / `whitelist_test.go`，含 P4-4 的 `TestWhitelistMatchesExactIdentity`）、
`internal/pool/**`、`internal/imgapi/**`、`go.mod` / `go.sum`、方案与卡片文件本身。

---

## 二、T45.13 ~ T45.23 逐条

| 编号 | 用例 | 钉住什么 | 结果 |
|---|---|---|---|
| T45.13 | `TestAuthValidToken` | 带对令牌的请求照常生图（200） | ✅ PASS |
| T45.14 | `TestAuthSchemeIsCaseInsensitive` | scheme 大小写不敏感（`Bearer`/`bearer`/`BEARER`/`BeArEr`） | ✅ PASS |
| T45.15 | `TestAuthRejects` | 缺头 / 非 bearer / 空 bearer / 只有 bearer 一词 / 未知 secret / 已吊销 ⇒ 一律 401（6 个子用例全红即算破） | ✅ PASS（6/6 子用例） |
| T45.16 | `TestAuthErrorBodyLeaksNothing` | 401 正文不含 secret / 哈希 / token id，`type=invalid_request_error` / `code=invalid_api_key` | ✅ PASS |
| T45.17 | `TestAuthOptional` | 不装鉴权器 ⇒ 行为与本卡之前完全一致（200） | ✅ PASS |
| T45.18 | `TestAuthBeforeWhitelist` | 令牌不对 ⇒ 401（不是 403）—— 鉴权在白名单之前 | ✅ PASS |
| T45.19 | `TestWhitelistByToken` | 白名单按令牌 id 判定：名单内 200 / 名单外 403 | ✅ PASS |
| T45.20 | `TestRateLimitPerToken` | 限流按令牌分桶：甲超额 429，乙不受连带 | ✅ PASS |
| T45.21 | `TestAuthFailureDoesNotConsumeLimiter` | 401 的请求不消耗限流令牌（`lim.buckets` 长度为 0） | ✅ PASS |
| T45.22 | `TestBearerSecret` | `BearerSecret` 的十个边界（大小写、多余空白、`Basic`、`BearerX abc`、空头…） | ✅ PASS |
| T45.23 | `TestTokenFromContext` | 令牌能进 context 也能取回来（放之前取不到、放之后 id 对得上） | ✅ PASS |

### 新用例的真实运行输出（`go test ./internal/gateway/ -count=1 -v`）

```
=== RUN   TestAuthValidToken
--- PASS: TestAuthValidToken (0.00s)
=== RUN   TestAuthSchemeIsCaseInsensitive
--- PASS: TestAuthSchemeIsCaseInsensitive (0.00s)
=== RUN   TestAuthRejects
=== RUN   TestAuthRejects/没有_Authorization_头
=== RUN   TestAuthRejects/不是_bearer
=== RUN   TestAuthRejects/bearer_后面是空的
=== RUN   TestAuthRejects/只有_bearer_这个词
=== RUN   TestAuthRejects/未知_secret
=== RUN   TestAuthRejects/已吊销的令牌
--- PASS: TestAuthRejects (0.00s)
    --- PASS: TestAuthRejects/没有_Authorization_头 (0.00s)
    --- PASS: TestAuthRejects/不是_bearer (0.00s)
    --- PASS: TestAuthRejects/bearer_后面是空的 (0.00s)
    --- PASS: TestAuthRejects/只有_bearer_这个词 (0.00s)
    --- PASS: TestAuthRejects/未知_secret (0.00s)
    --- PASS: TestAuthRejects/已吊销的令牌 (0.00s)
=== RUN   TestAuthErrorBodyLeaksNothing
--- PASS: TestAuthErrorBodyLeaksNothing (0.00s)
=== RUN   TestAuthOptional
--- PASS: TestAuthOptional (0.00s)
=== RUN   TestAuthBeforeWhitelist
--- PASS: TestAuthBeforeWhitelist (0.00s)
=== RUN   TestWhitelistByToken
--- PASS: TestWhitelistByToken (0.00s)
=== RUN   TestRateLimitPerToken
--- PASS: TestRateLimitPerToken (0.00s)
=== RUN   TestAuthFailureDoesNotConsumeLimiter
--- PASS: TestAuthFailureDoesNotConsumeLimiter (0.00s)
=== RUN   TestBearerSecret
--- PASS: TestBearerSecret (0.00s)
=== RUN   TestTokenFromContext
--- PASS: TestTokenFromContext (0.00s)
PASS
ok  	gptrgtry/internal/gateway	0.241s
```

### 既有用例一个没坏

P4-1 ~ P4-4 的全部既有用例（含 P4-4 的 `TestWhitelistMatchesExactIdentity`）随 `go test ./internal/gateway/ -count=1` 全绿。

---

## 三、变异自证（十四条：Task 2 的八条 + Task 1 的六条重跑）

**做法**：仓库**外**的副本（`D:/tmp/p45t2/`），另备一份 pristine 快照（`D:/tmp/p45t2_pristine/`）。
每条：打印锚点命中次数（必须 = 1）⇒ 打上变异 ⇒ 跑 `go test`（剥掉 `OPENAI_*`）
⇒ 判定**红在断言失败**（编译失败 / panic 都不算）⇒ **`cp` 回 pristine + md5 比对** ⇒ 还原后重跑必须全绿。

⚠️ **全程没有用 `git checkout --`**；副本跑完即删，**绝不入库**。

### Task 2 的八条（brief §E）

| 编号 | 变异点 | 锚点命中 | 红的形态 | 命中的预期用例 | 变异后 md5 | 还原后 md5（变异前同值） | 还原后 |
|---|---|---|---|---|---|---|---|
| **P45-M4** | 鉴权失败写 403（`writeInvalidAPIKey(w)` → `writeIPNotAllowed(w)`） | **1** | 断言失败 | `TestAuthRejects`（+ `TestAuthErrorBodyLeaksNothing` / `TestAuthBeforeWhitelist` / `TestAuthFailureDoesNotConsumeLimiter`） | `186be0d429ed49bb5859f846822defab` | `f1a800a8a38d02f9b313a61eb0f2e482` → **一致** | 全绿 |
| **P45-M5** | 鉴权块与白名单块整块对调 | 鉴权块 1 / 白名单块 1 | 断言失败 | `TestAuthBeforeWhitelist`（+ `TestWhitelistByToken`） | `55945630e2660cf341ec6076b53c45c1` | `f1a800a8a38d02f9b313a61eb0f2e482` → **一致** | 全绿 |
| **P45-M6** | 白名单 key 不给 token id（加 `ip:` 前缀） | **1** | 断言失败 | `TestWhitelistByToken` | `22b6e445205fa2f772419634cd67e62b` | `c6438501ca9db220424fc101850d2698` → **一致** | 全绿 |
| **P45-M7** | 限流 key 退回按 IP（整块换成 `return defaultRateLimitKey(r)`） | **1** | 断言失败 | `TestRateLimitPerToken` | `a000c6a818f7fbe45698804ff2d6654b` | `c6438501ca9db220424fc101850d2698` → **一致** | 全绿 |
| **P45-M8** | 令牌没进 context（`WithToken` 直接 `return r`） | **1** | 断言失败 | `TestWhitelistByToken`（+ `TestRateLimitPerToken` / `TestTokenFromContext`） | `b3952956defbe557887ac16404a74b2a` | `c6438501ca9db220424fc101850d2698` → **一致** | 全绿 |
| **P45-M9** | 不剥 scheme（整个头当 secret） | **1** | 断言失败 | `TestAuthValidToken`（+ `TestAuthSchemeIsCaseInsensitive` / `TestWhitelistByToken` / `TestRateLimitPerToken` / `TestBearerSecret`） | `c4780490b194e1a598a1595c09351b6d` | `c6438501ca9db220424fc101850d2698` → **一致** | 全绿 |
| **P45-M13** | 鉴权挪到限流块**之后**（限流块与 `generateAll` 之间） | 鉴权块 1 / 限流块 1 | 断言失败 | `TestAuthFailureDoesNotConsumeLimiter`（+ `TestAuthBeforeWhitelist` / `TestWhitelistByToken` / `TestRateLimitPerToken`） | `45a81707af829617544741f881eca006` | `f1a800a8a38d02f9b313a61eb0f2e482` → **一致** | 全绿 |
| **P45-M14** | 解析失败就放过（`err != nil` ⇒ `return token.Token{}, nil`） | **1** | 断言失败 | `TestAuthRejects`（子用例「未知 secret」「已吊销的令牌」）（+ `TestAuthErrorBodyLeaksNothing` / `TestAuthBeforeWhitelist` / `TestAuthFailureDoesNotConsumeLimiter`） | `778714382b335998a84441817e549dc1` | `c6438501ca9db220424fc101850d2698` → **一致** | 全绿 |

> ⚠️ **P45-M13 的位置**：鉴权块只挪到**限流块之后**（限流块与 `generateAll` 之间）—— 限流块里用了 `req.N`，
> 挪到限流块**之前**会让 `req` 还没定义 ⇒ 编译失败 = 假红。本次就是这么做的，**编译通过、红在断言**。

### Task 1 的六条（代码没动也重跑一遍）

| 编号 | 变异点 | 锚点命中 | 红的形态 | 命中的预期用例 | 变异后 md5 | 还原后 md5（变异前同值） | 还原后 |
|---|---|---|---|---|---|---|---|
| **P45-M1** | 落库存明文（`SecretHash: secret,`） | **1** | 断言失败 | `TestStoreSuite`（内存实现 + SQLite 实现两个子用例）（+ `TestServiceCreateIsUnique`） | `f64c2f4f9aaaeb743e5fec668fde0eff` | `bc6ebea7ae4f2ba77c8e909f2db08357` → **一致** | 全绿 |
| **P45-M2** | id 不带前缀 | **1** | 断言失败 | `TestIDFormat` | `ddb549660ff27a76c7359f9d54c275ab` | `bc6ebea7ae4f2ba77c8e909f2db08357` → **一致** | 全绿 |
| **P45-M3** | 解析时不查吊销状态（整块删掉） | **1** | 断言失败 | `TestStoreSuite`（内存实现 + SQLite 实现） | `04e1aafed21605d33e184e51041b1573` | `bc6ebea7ae4f2ba77c8e909f2db08357` → **一致** | 全绿 |
| **P45-M10** | 重复吊销会改时刻（`AND revoked_at IS NULL` 去掉） | **1** | 断言失败 | `TestStoreSuite`（SQLite 实现子用例） | `cade2094c224cc4399ad9efd04464091` | `f57abd4921d3cce637a09cf01dbcc4d5` → **一致** | 全绿 |
| **P45-M11** | id 固定不变（**整函数换**成固定返回） | 整函数 1 处 | 断言失败 | `TestServiceCreateIsUnique`（+ `TestStoreSuite` 内存实现 + SQLite 实现） | `6b73b6fd622ffdbe5aced570fee4d6ac` | `bc6ebea7ae4f2ba77c8e909f2db08357` → **一致** | 全绿 |
| **P45-M12** | name 里藏明文（`Name: name + secret,`） | **1** | 断言失败 | `TestStoreSuite`（内存实现 + SQLite 实现） | `0916ff583bc7c48a22f0eae29d99bc87` | `bc6ebea7ae4f2ba77c8e909f2db08357` → **一致** | 全绿 |

### 逐条原始输出（节选自跑批日志）

```
==============================================================================
P45-M4  鉴权失败写 403
  文件      : internal/gateway/server.go
  锚点命中  : 1  (要求 = 1)
  变异后 md5: 186be0d429ed49bb5859f846822defab
  go test rc: 1
  红的形态  : 断言失败
  关键输出  :
      --- FAIL: TestAuthRejects (0.00s)
          --- FAIL: TestAuthRejects/没有_Authorization_头 (0.00s)
          --- FAIL: TestAuthRejects/不是_bearer (0.00s)
          --- FAIL: TestAuthRejects/bearer_后面是空的 (0.00s)
          --- FAIL: TestAuthRejects/只有_bearer_这个词 (0.00s)
          --- FAIL: TestAuthRejects/未知_secret (0.00s)
          --- FAIL: TestAuthRejects/已吊销的令牌 (0.00s)
      --- FAIL: TestAuthErrorBodyLeaksNothing (0.00s)
      --- FAIL: TestAuthBeforeWhitelist (0.00s)
      --- FAIL: TestAuthFailureDoesNotConsumeLimiter (0.00s)
      FAIL
      FAIL	gptrgtry/internal/gateway	0.411s
  还原后 md5: f1a800a8a38d02f9b313a61eb0f2e482  (变异前 f1a800a8a38d02f9b313a61eb0f2e482) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M5  鉴权挪到白名单之后
  锚点命中  : 块级锚点(鉴权块/白名单块 各 1)  (要求 = 1)
  变异后 md5: 55945630e2660cf341ec6076b53c45c1
  go test rc: 1
  红的形态  : 断言失败
      --- FAIL: TestAuthBeforeWhitelist (0.00s)
      --- FAIL: TestWhitelistByToken (0.00s)
  还原后 md5: f1a800a8a38d02f9b313a61eb0f2e482  (变异前 f1a800a8a38d02f9b313a61eb0f2e482) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M6  白名单 key 不给 token id
  锚点命中  : 1  (要求 = 1)
  变异后 md5: 22b6e445205fa2f772419634cd67e62b
  红的形态  : 断言失败
      --- FAIL: TestWhitelistByToken (0.00s)
  还原后 md5: c6438501ca9db220424fc101850d2698  (变异前 c6438501ca9db220424fc101850d2698) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M7  限流 key 退回按 IP
  锚点命中  : 1  (要求 = 1)
  变异后 md5: a000c6a818f7fbe45698804ff2d6654b
  红的形态  : 断言失败
      --- FAIL: TestRateLimitPerToken (0.00s)
  还原后 md5: c6438501ca9db220424fc101850d2698  (变异前 c6438501ca9db220424fc101850d2698) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M8  令牌没进 context
  锚点命中  : 1  (要求 = 1)
  变异后 md5: b3952956defbe557887ac16404a74b2a
  红的形态  : 断言失败
      --- FAIL: TestWhitelistByToken (0.00s)
      --- FAIL: TestRateLimitPerToken (0.00s)
      --- FAIL: TestTokenFromContext (0.00s)
  还原后 md5: c6438501ca9db220424fc101850d2698  (变异前 c6438501ca9db220424fc101850d2698) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M9  不剥 scheme
  锚点命中  : 1  (要求 = 1)
  变异后 md5: c4780490b194e1a598a1595c09351b6d
  红的形态  : 断言失败
      --- FAIL: TestAuthValidToken (0.00s)
      --- FAIL: TestAuthSchemeIsCaseInsensitive (0.00s)
      --- FAIL: TestWhitelistByToken (0.00s)
      --- FAIL: TestRateLimitPerToken (0.00s)
      --- FAIL: TestBearerSecret (0.00s)
  还原后 md5: c6438501ca9db220424fc101850d2698  (变异前 c6438501ca9db220424fc101850d2698) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M13  鉴权挪到限流之后
  锚点命中  : 块级锚点(鉴权块/限流块 各 1)  (要求 = 1)
  变异后 md5: 45a81707af829617544741f881eca006
  go test rc: 1
  红的形态  : 断言失败
      --- FAIL: TestAuthBeforeWhitelist (0.00s)
      --- FAIL: TestWhitelistByToken (0.00s)
      --- FAIL: TestRateLimitPerToken (0.00s)
      --- FAIL: TestAuthFailureDoesNotConsumeLimiter (0.00s)
  还原后 md5: f1a800a8a38d02f9b313a61eb0f2e482  (变异前 f1a800a8a38d02f9b313a61eb0f2e482) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M14  解析失败就放过
  锚点命中  : 1  (要求 = 1)
  变异后 md5: 778714382b335998a84441817e549dc1
  go test rc: 1
  红的形态  : 断言失败
      --- FAIL: TestAuthRejects (0.00s)
          --- FAIL: TestAuthRejects/未知_secret (0.00s)
          --- FAIL: TestAuthRejects/已吊销的令牌 (0.00s)
      --- FAIL: TestAuthErrorBodyLeaksNothing (0.00s)
      --- FAIL: TestAuthBeforeWhitelist (0.00s)
      --- FAIL: TestAuthFailureDoesNotConsumeLimiter (0.00s)
  还原后 md5: c6438501ca9db220424fc101850d2698  (变异前 c6438501ca9db220424fc101850d2698) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M1  落库存明文
  锚点命中  : 1  (要求 = 1)
  变异后 md5: f64c2f4f9aaaeb743e5fec668fde0eff
  红的形态  : 断言失败
      --- FAIL: TestStoreSuite (0.00s)
          --- FAIL: TestStoreSuite/内存实现 (0.00s)
          --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
      --- FAIL: TestServiceCreateIsUnique (0.00s)
      FAIL	gptrgtry/internal/token	1.507s
      --- FAIL: TestAuthValidToken (0.00s)
      --- FAIL: TestAuthSchemeIsCaseInsensitive (0.00s)
      --- FAIL: TestAuthRejects (0.00s)
      --- FAIL: TestAuthErrorBodyLeaksNothing (0.00s)
      --- FAIL: TestWhitelistByToken (0.00s)
      --- FAIL: TestRateLimitPerToken (0.00s)
  还原后 md5: bc6ebea7ae4f2ba77c8e909f2db08357  (变异前 bc6ebea7ae4f2ba77c8e909f2db08357) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M2  id 不带前缀
  锚点命中  : 1  (要求 = 1)
  变异后 md5: ddb549660ff27a76c7359f9d54c275ab
  红的形态  : 断言失败
      --- FAIL: TestIDFormat (0.00s)
  还原后 md5: bc6ebea7ae4f2ba77c8e909f2db08357  (变异前 bc6ebea7ae4f2ba77c8e909f2db08357) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M3  解析时不查吊销状态
  锚点命中  : 1  (要求 = 1)
  变异后 md5: 04e1aafed21605d33e184e51041b1573
  红的形态  : 断言失败
      --- FAIL: TestStoreSuite (0.00s)
          --- FAIL: TestStoreSuite/内存实现 (0.00s)
          --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
      --- FAIL: TestAuthRejects (0.00s)
          --- FAIL: TestAuthRejects/已吊销的令牌 (0.00s)
  还原后 md5: bc6ebea7ae4f2ba77c8e909f2db08357  (变异前 bc6ebea7ae4f2ba77c8e909f2db08357) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M10  重复吊销会改时刻
  锚点命中  : 1  (要求 = 1)
  变异后 md5: cade2094c224cc4399ad9efd04464091
  红的形态  : 断言失败
      --- FAIL: TestStoreSuite (0.00s)
          --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
  还原后 md5: f57abd4921d3cce637a09cf01dbcc4d5  (变异前 f57abd4921d3cce637a09cf01dbcc4d5) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M11  id 固定不变
  锚点命中  : 整函数 1 处  (要求 = 1)
  变异后 md5: 6b73b6fd622ffdbe5aced570fee4d6ac
  红的形态  : 断言失败
      --- FAIL: TestStoreSuite (0.00s)
          --- FAIL: TestStoreSuite/内存实现 (0.00s)
          --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
      --- FAIL: TestServiceCreateIsUnique (0.00s)
      --- FAIL: TestWhitelistByToken (0.00s)
      --- FAIL: TestRateLimitPerToken (0.00s)
  还原后 md5: bc6ebea7ae4f2ba77c8e909f2db08357  (变异前 bc6ebea7ae4f2ba77c8e909f2db08357) -> 一致
  还原后测试: 全绿
==============================================================================
P45-M12  name 里藏明文
  锚点命中  : 1  (要求 = 1)
  变异后 md5: 0916ff583bc7c48a22f0eae29d99bc87
  红的形态  : 断言失败
      --- FAIL: TestStoreSuite (0.00s)
          --- FAIL: TestStoreSuite/内存实现 (0.00s)
          --- FAIL: TestStoreSuite/SQLite_实现 (0.00s)
  还原后 md5: bc6ebea7ae4f2ba77c8e909f2db08357  (变异前 bc6ebea7ae4f2ba77c8e909f2db08357) -> 一致
  还原后测试: 全绿
==============================================================================
汇总:
  P45-M4    RED-OK   断言失败   expect=TestAuthRejects                      md5=一致
  P45-M5    RED-OK   断言失败   expect=TestAuthBeforeWhitelist              md5=一致
  P45-M6    RED-OK   断言失败   expect=TestWhitelistByToken                 md5=一致
  P45-M7    RED-OK   断言失败   expect=TestRateLimitPerToken                md5=一致
  P45-M8    RED-OK   断言失败   expect=TestWhitelistByToken                 md5=一致
  P45-M9    RED-OK   断言失败   expect=TestAuthValidToken                   md5=一致
  P45-M13   RED-OK   断言失败   expect=TestAuthFailureDoesNotConsumeLimiter md5=一致
  P45-M14   RED-OK   断言失败   expect=TestAuthRejects                      md5=一致
  P45-M1    RED-OK   断言失败   expect=TestStoreSuite                       md5=一致
  P45-M2    RED-OK   断言失败   expect=TestIDFormat                         md5=一致
  P45-M3    RED-OK   断言失败   expect=TestStoreSuite                       md5=一致
  P45-M10   RED-OK   断言失败   expect=TestStoreSuite                       md5=一致
  P45-M11   RED-OK   断言失败   expect=TestServiceCreateIsUnique            md5=一致
  P45-M12   RED-OK   断言失败   expect=TestStoreSuite                       md5=一致
```

> **十四条的 md5 归位值**（变异前 = 还原后，逐一比对一致）：
> `internal/gateway/server.go` = `f1a800a8a38d02f9b313a61eb0f2e482` ·
> `internal/gateway/token.go` = `c6438501ca9db220424fc101850d2698` ·
> `internal/token/token.go` = `bc6ebea7ae4f2ba77c8e909f2db08357` ·
> `internal/token/sqlite.go` = `f57abd4921d3cce637a09cf01dbcc4d5`。

---

## 四、`go build` / `go vet` / `go test` 的真实输出

### `go build ./...` && `go vet ./...`

```
BUILD OK
VET OK
```

### 验收命令 `go test ./internal/gateway/... -count=1`

```
ok  	gptrgtry/internal/gateway	0.417s
```

### 全仓 `go test ./... -count=1`

```
ok  	gptrgtry/cmd/regtest	0.786s
ok  	gptrgtry/internal/auth	0.345s
ok  	gptrgtry/internal/browserfp	0.690s
ok  	gptrgtry/internal/fingerprint	0.680s
ok  	gptrgtry/internal/gateway	0.414s
ok  	gptrgtry/internal/httpclient	0.851s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.531s
ok  	gptrgtry/internal/mailbox	1.804s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.649s
ok  	gptrgtry/internal/pool	4.706s
ok  	gptrgtry/internal/pool/authrefresh	0.283s
ok  	gptrgtry/internal/pool/errmap	0.614s
ok  	gptrgtry/internal/pool/imgquota	0.234s
ok  	gptrgtry/internal/pool/sqlite	2.936s
ok  	gptrgtry/internal/prooftoken	0.717s
ok  	gptrgtry/internal/proxy	0.287s
ok  	gptrgtry/internal/register	0.309s
ok  	gptrgtry/internal/sentinel	0.328s
ok  	gptrgtry/internal/so	0.473s
ok  	gptrgtry/internal/token	1.554s
ok  	gptrgtry/internal/totp	0.397s
ok  	gptrgtry/internal/turnstile	0.644s
ok  	gptrgtry/internal/util	0.567s
```

⚠️ **全部测试都是剥掉 `OPENAI_*` 环境变量后跑的**：
`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN go test ...`
（否则 `go test` 会真的去 `auth.openai.com` 换 token，把运营的号轮换掉。）

---

## 五、索引版 gofmt 的真实输出

```bash
git show :internal/gateway/token.go      | gofmt -d   # 空
git show :internal/gateway/token_test.go | gofmt -d   # 空
git show :internal/gateway/server.go     | gofmt -d   # 空
```

三个文件**输出全为空 = 索引版干净**。

```bash
$ git ls-files --eol internal/gateway/token.go internal/gateway/token_test.go internal/gateway/server.go
i/lf    w/lf    attr/                 	internal/gateway/server.go
i/lf    w/lf    attr/                 	internal/gateway/token.go
i/lf    w/lf    attr/                 	internal/gateway/token_test.go
```

⚠️ 本仓 `core.autocrlf=true`，但这三个文件的工作区副本实际是 **LF**（`w/lf`）⇒ `gofmt -l` 不会把它们列出来；
即便被列出来也只是行尾的假象，**验格式一律看索引版**。

---

## 六、约束自查（逐条对照 brief 第五节）

| 约束 | 自查结果 |
|---|---|
| **错误信息里不回显凭据** | ✅ 401 正文固定文案「访问令牌无效」，只带 `type` / `code`；`errInvalidToken` 文案固定，不带 secret / 哈希 / token id；T45.16 钉住「正文不含 secret / 哈希 / id」 |
| **真实凭据只走环境变量 / 命令行参数** | ✅ 代码与测试里只有占位值（`test-access-token`、`tok_not_a_real_secret`、「不是真令牌」等），无真实邮箱 / 密码 / token / TOTP 密钥 / 代理口令 |
| **测试全部离线** | ✅ 全部用 `net/http/httptest`，不访问 `chatgpt.com` 或任何真实域名 |
| **临时辅助工具用完即删、不提交** | ✅ 变异副本与脚本都在 `D:/tmp/` 下，跑完即 `rm -rf` 删除；**未进仓库**（`git status` 只剩三个代码文件 + 本报告） |
| **不许 `git checkout --` 还原** | ✅ 还原一律用 pristine 副本 `cp` 回去 + md5 比对；全程零 `git checkout` |
| **注释与文档用中文，标识符用英文** | ✅ 照抄 brief 原文 |
| **句号全角 `。`，逗号/冒号/分号/括号半角** | ✅ 照抄 brief 原文 |
| **`core.autocrlf=true` ⇒ 验索引版 gofmt** | ✅ 三个文件的索引版 `gofmt -d` 全空 |
| **gofmt 会重排文档注释 ⇒ 照抄别自调缩进** | ✅ 两个新文件是**用 `sed` 从 brief 里原样抽出**后落盘的，一个字节都没手改 |
| **完工前 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交** | ✅ 提交前跑过，全部全绿（见第四节） |
| **测试不许继承 `OPENAI_*`** | ✅ 所有测试命令都带 `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN` |
| **提交信息结尾加 `Co-Authored-By`** | ✅ 两个提交都带 |
| **提交只许显式列文件，不许 `git add -A`** | ✅ `git add internal/gateway/token.go internal/gateway/token_test.go internal/gateway/server.go` + 报告文件；提交用 `git commit -F … -- <显式路径>` |
| **不许改卡片状态** | ✅ `docs/orchestration/tasks/P4-5.md` 与 `docs/orchestration/status.json` 一个字未动 |

---

## 七、顾虑清单

**一处**（不阻塞交付，交回协调方裁量）：

1. **`server.go` 的 `NewServer` 装配处有一处纯空白的连带改动。**
   brief §B 规定「只改四处」，但第 3 处新增的键名 `authenticator`（14 字符）比原有的 `rateLimitKey`（12 字符）长，
   `gofmt` 必然把 `&Server{…}` 那个复合字面量里所有键值对的对齐列重排一次。
   若强行保持原对齐，索引版 `gofmt -d` 就**不为空** —— 而 brief Step 5 明确要求索引版 gofmt 为空。
   ⇒ 本次选择**保留 gofmt 干净**（两处硬约束里 gofmt 那一条是可直接验收的，空白重排又不动任何语义），
   连带改动只涉及 8 行的空白对齐。**没有任何第五处功能改动。**
   ⚠️ 若是评审口径上「空白也不许动」，那就只能反过来放弃索引版 gofmt 干净 —— 二者不可兼得，请协调方拍板。

**另记两条观察（不算顾虑，仅供 P4-6 / P4-7 参考）**：

- `TokenFromContext` 的取数口子已经留好（P4-6 按 apikey 查用量可直接用它归集）；
  但 `internal/gateway` 里**还没有用量记录的那一层** ⇒ P4-6 的记账点还不存在。
- 401 这一组错误码（`type=invalid_request_error` / `code=invalid_api_key`）按方案 §七是**待 P4-7 收进对外错误码表**的
  ⇒ 本轮沿用方案给的文案，不自行改动。

**无其它顾虑。**

---

# 修复轮 1（Task 2）

- **需求来源**：`.superpowers/sdd/2026-12-03-p4-5-access-token/task-2-fix1-brief.md`
- **背景**：Task 2 的任务评审给出 **规格 ✅ / 质量 ✅、Critical 0 / Important 1 / Minor 3**。
  那 1 条 Important（F-1）住在**方案自己的参考实现**里 ⇒ 按本项目先例**先订正方案、再改代码**
  （方案已订正并在仓库外副本上复验完毕）⇒ 本轮把实现改成与订正后的方案**逐字一致**，
  并用一条新用例把这条行为**钉住**。
- **代码提交**：`707ee9a`
- **报告提交**：（见本节提交后的 SHA）

## 一、改了哪三处（`internal/gateway/server.go`）

### ④-a　删掉函数第一行的 `ctx := r.Context()` **和它后面那个空行**

```diff
 func (s *Server) handleImages(w http.ResponseWriter, r *http.Request) {
-	ctx := r.Context()
-
 	// ⚠️ **鉴权在最前面** —— 令牌不对的请求连白名单都不该进(L12:两道门独立,
```

### ④-b　鉴权块**原样保留**，一个字未改

```go
	// ⚠️ **鉴权在最前面** —— 令牌不对的请求连白名单都不该进(L12:两道门独立,
	// 但**先后是有讲究的**:先认「你是谁」,再判「你能不能来」)。
	// ⚠️ **令牌一旦装上就是强制的** —— 少了它就没有身份,后面两道门都无从谈起。
	if s.authenticator != nil {
		tok, err := s.authenticator.Authenticate(r)
		if err != nil {
			writeInvalidAPIKey(w)
			return
		}
		// ⚠️ **把令牌放进 context** —— 白名单与限流都从 context 里取它(L8)。
		r = WithToken(r, tok)
	}
```

### ④-c　在鉴权块的结束大括号之后（白名单块之前）**插入**

```go
	// ⚠️ **ctx 在鉴权之后捕获** —— 令牌在 `r.Context()` 里
	// (L10/L17:P4-6 的取数口子就是 `gateway.TokenFromContext(ctx)`)
	// ⇒ 早 capture 会拿不到令牌,用量会静默归不到 token id。
	ctx := r.Context()
```

> ⚠️ ④-c 里的那个**空行**（插在鉴权块之后、`ctx := r.Context()` 之前）**留着** ——
> 方案 §三·3.5 ④-c 的参考实现里有它，本轮**逐字一致**是硬要求。
> ⚠️ **三处缺一不可**：只删不插 ⇒ `ctx` 未定义 ⇒ 编译失败；只插不删 ⇒ `ctx` 重复声明 ⇒ 编译失败。
> 本次三处**同时**做了，编译通过。

### 为什么必须挪（F-1 的机制）

`WithToken` 返回的是**带新 context 的新 request** ⇒ 令牌在 **`r.Context()`** 里，
而**早捕获的 `ctx` 变量里没有令牌** ⇒ 下游走 `s.generateAll(ctx, req)` ⇒ 传下去的是那个**旧的 `ctx`**
⇒ 方案 §七 指定的取数口子 **`gateway.TokenFromContext(ctx)` 恒为空**
⇒ **用量会静默归不到 token id**（不报错，只是记不上）。

## 二、`internal/gateway/token_test.go` 的新增

| 改动 | 内容 |
|---|---|
| `import` 块 | 加 `"context"`（**排在 `"encoding/json"` 前面** —— gofmt 的排序要求） |
| 新增类型 | `ctxClient`（会**记住 context** 的假生图客户端） |
| 新增用例 | `TestTokenReachesDownstreamContext`（T45.32）—— **插在 T45.23 之前** |

两处代码块均用脚本从 fix1 brief **原样抽出**后落盘（与方案逐字一致），未手改任何字符。

`TestTokenReachesDownstreamContext` 钉住的正是 F-1：
`ctxClient` 记住 `Generate` 收到的 ctx ⇒ 断言**下游拿到的 context 里有令牌、且 id 对得上**。

## 三、测试结果（真实输出）

### `go build ./...` && `go vet ./...`

```
BUILD OK
VET OK
```

### `go test ./internal/gateway/ -count=1`

```
ok  	gptrgtry/internal/gateway	0.336s
```

### 新用例 + 相关用例的 `-v` 输出

```
=== RUN   TestAuthSchemeIsCaseInsensitive
--- PASS: TestAuthSchemeIsCaseInsensitive (0.00s)
=== RUN   TestAuthRejects
--- PASS: TestAuthRejects (0.00s)
    --- PASS: TestAuthRejects/没有_Authorization_头 (0.00s)
    --- PASS: TestAuthRejects/不是_bearer (0.00s)
    --- PASS: TestAuthRejects/bearer_后面是空的 (0.00s)
    --- PASS: TestAuthRejects/只有_bearer_这个词 (0.00s)
    --- PASS: TestAuthRejects/未知_secret (0.00s)
    --- PASS: TestAuthRejects/已吊销的令牌 (0.00s)
=== RUN   TestAuthErrorBodyLeaksNothing
--- PASS: TestAuthErrorBodyLeaksNothing (0.00s)
=== RUN   TestAuthOptional
--- PASS: TestAuthOptional (0.00s)
=== RUN   TestAuthBeforeWhitelist
--- PASS: TestAuthBeforeWhitelist (0.00s)
=== RUN   TestAuthFailureDoesNotConsumeLimiter
--- PASS: TestAuthFailureDoesNotConsumeLimiter (0.00s)
=== RUN   TestTokenReachesDownstreamContext
--- PASS: TestTokenReachesDownstreamContext (0.00s)
=== RUN   TestTokenFromContext
--- PASS: TestTokenFromContext (0.00s)
PASS
ok  	gptrgtry/internal/gateway	0.228s
```

⚠️ 测试全部**剥掉 `OPENAI_*` 环境变量**后跑的
（`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN`）。

## 四、变异自证（真实输出）

**做法**：仓库**外**的副本（`D:/tmp/p45t2fix1/`）+ 一份 pristine 快照（`D:/tmp/p45t2fix1_pristine/`）。
变异 = **把 `ctx := r.Context()` 挪回鉴权块之前**（删掉 ④-c 那块 + 在函数第一行插回 `ctx := r.Context()`）。
⚠️ **只删不插会让 `ctx` 未定义 ⇒ 编译失败 ⇒ 那是假红** ⇒ 本次**删与插同时做**。

```
==============================================================================
变异: 把 `ctx := r.Context()` 挪回鉴权块之前
  锚点命中(④-c 的 ctx 块): 1  (要求 = 1)
  锚点命中(handleImages 首行): 1  (要求 = 1)
  变异后 md5: f1a800a8a38d02f9b313a61eb0f2e482
  go test rc: 1
  关键输出  :
      --- FAIL: TestTokenReachesDownstreamContext (0.00s)
      FAIL
      FAIL	gptrgtry/internal/gateway	0.426s
      FAIL
  红的形态  : 断言失败
  还原后 md5: 130bfe7128d17f79d4673ecb912ac4c2  (变异前 130bfe7128d17f79d4673ecb912ac4c2) => 一致
  还原后测试: 全绿
==============================================================================
判定: 断言失败
```

| 验收项 | 结果 |
|---|---|
| 锚点命中次数 | **1**（④-c 的 ctx 块）与 **1**（`handleImages` 首行） |
| 红了没有 | **红了**（`go test rc: 1`） |
| 红在什么上 | **断言失败**（`--- FAIL: TestTokenReachesDownstreamContext`）—— **不是**编译失败、**不是** panic |
| 命中预期用例 | ✅ `TestTokenReachesDownstreamContext`（且**只**红这一条） |
| md5 还原 | ✅ 还原后 `130bfe7128d17f79d4673ecb912ac4c2` = 变异前同值 ⇒ **一致** |
| 还原后测试 | ✅ **全绿** |
| 还原方式 | **pristine 副本 `cp` 回去 + md5 比对**；全程**零 `git checkout --`** |
| 脚本与副本 | 跑完即 `rm -rf` 删除，**绝不入库** |

> 📌 一个顺带的交叉验证：变异后的 md5 `f1a800a8a38d02f9b313a61eb0f2e482`
> **正是修复前那个 `server.go` 的 md5**（见上文 Task 2 的变异表）
> ⇒ 说明这次变异**精确地**把文件还原成了「ctx 在鉴权之前捕获」的原状态，没有引入别的改动。

## 五、有没有越权改别的文件

**没有。** 本轮的全部改动只有三个文件：

| 文件 | 改动 |
|---|---|
| `internal/gateway/server.go` | **只改 `handleImages` 里的三处**（④-a / ④-b / ④-c），见 §一 |
| `internal/gateway/token_test.go` | **只加** `context` import + `ctxClient` 类型 + `TestTokenReachesDownstreamContext` |
| `docs/orchestration/reports/P4-5-task2-report.md` | **追加**本节 |

```bash
$ git diff --stat HEAD~1
 internal/gateway/server.go     |  7 ++++--
 internal/gateway/token_test.go | 52 ++++++++++++++++++++++++++++++++++++++++++
 2 files changed, 57 insertions(+), 2 deletions(-)
```

明确**不许改**的 `internal/gateway/token.go`、`whitelist.go`、`limiter.go`、`internal/gateway/` 下其它文件、
`internal/token/**`、`internal/pool/**`、`docs/superpowers/plans/**`、`docs/orchestration/tasks/**`
—— 本轮**一个字节都没动**。

## 六、gofmt

```bash
$ gofmt -l internal/gateway/
(输出为空)
$ git show :internal/gateway/server.go     | gofmt -d   # 空
$ git show :internal/gateway/token_test.go | gofmt -d   # 空
```

索引版与工作区**都**干净。

## 七、顾虑

**无。**

（上一轮那条 `NewServer` 空白对齐的顾虑**依然有效且未被本轮改动触及** —— 本轮 `server.go` 的 diff
不含 `NewServer` 那一段，那 8 行空白对齐保持原样。）
