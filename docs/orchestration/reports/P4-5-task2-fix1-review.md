# P4-5 · Task 2 · 修复轮 1 · **范围化复评**

- **对象**：`707ee9a`（代码） + `0e2a7d2`（报告） · 差异包 `.superpowers/sdd/2026-12-03-p4-5-access-token/review-a1be377..0e2a7d2.diff`
- **需求来源**：`.superpowers/sdd/2026-12-03-p4-5-access-token/task-2-fix1-brief.md`（本轮唯一规格来源）
- **复评范围**：上一轮任务评审留下的**唯一一条 Important（I-1）**是否闭合 + 是否引入新问题
- **worktree**：`D:\lingoox_workspace\gptrgtry\.claude\worktrees\feature+p2-imgapi-fingerprint-templates`
- **复评人**：复评子代理（scoped re-review）

---

## 一、结论

| 维度 | 结论 |
|---|---|
| **规格符合性** | **✅** —— brief §三（三处编辑）与 §四（新增用例）**逐字一致**，且**只**动了允许的三个文件 |
| **代码质量** | **✅** —— 改动正确、注释与行为相符、新用例**真的有区分力**（变异实测）、命名与仓库既有风格一致 |

| 分档 | 条数 |
|---|---|
| **Critical** | **0** |
| **Important** | **0** |
| **Minor** | **3**（M-1 / M-2 / M-3，全部不阻塞；M-3 是**上一轮遗留**，非本轮引入） |

**I-1 是否闭合：✅ 已闭合。**
`ctx` 的捕获确实挪到了鉴权**之后**；鉴权块**原样保留**（令牌仍装进 `r.Context()`）；
`generateAll(ctx, req)` 现在拿到的 `ctx` **带令牌**；新用例 **T45.32** 有**真实区分力**
（我独立做的变异把它打红，**红在断言失败**，不是编译失败、不是 panic）。

---

## 二、I-1 闭合情况（逐问回答）

### Q1：`ctx := r.Context()` 现在在鉴权块之后吗？—— ✅ 是

`internal/gateway/server.go:150-167` 现状（实测打印）：

```go
func (s *Server) handleImages(w http.ResponseWriter, r *http.Request) {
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

	// ⚠️ **ctx 在鉴权之后捕获** —— 令牌在 `r.Context()` 里
	// (L10/L17:P4-6 的取数口子就是 `gateway.TokenFromContext(ctx)`)
	// ⇒ 早 capture 会拿不到令牌,用量会静默归不到 token id。
	ctx := r.Context()
	…
```

### Q2：鉴权块有没有被顺手改坏？—— ✅ 没有，一字未改

- 鉴权块**逐字保留**（brief §三 ④-b）：我把 brief 里那段代码块剥掉示意性的
  `func …{` 首行与末尾的 `…（白名单块、限流块、generateAll 块）` 之后，用脚本做**子串比对**，
  结果 `core in server.go: True`。
- 令牌装进 context 那句**还在**：`r = WithToken(r, tok)`（`internal/gateway/server.go:163`）。
- **顺序对**：鉴权 → 捕获 ctx → 白名单 → 读体 → 限流 → `generateAll`。
- 机制复核：`internal/gateway/token.go:110-112` 的 `WithToken` 是
  `r.WithContext(context.WithValue(r.Context(), tokenCtxKey{}, tok))`
  ⇒ **返回新 request + 新 context**，令牌只在**新的** `r.Context()` 里
  ⇒ **这正是原缺陷的成因**，本轮改法（挪捕获点）是对的。

### Q3：`generateAll(ctx, req)` 拿到的 ctx 现在带令牌吗？—— ✅ 带

传递链实测（读码 + 用例实测双重确认）：

```
handleImages: ctx := r.Context()        ← 鉴权后捕获,带令牌
  → s.generateAll(ctx, req)              internal/gateway/server.go:205
    → s.generateWithRetry(ctx, opts)     internal/gateway/images.go:62
      → s.generateOnce(ctx, opts)        internal/gateway/images.go:93
        → client.Generate(ctx, opts)     internal/gateway/images.go:179
```

`ctx` **原样透传**（中间只有 `context.WithoutCancel(ctx)` 的一次**派生**，用于归还账号，不影响主链）
⇒ `gateway.TokenFromContext(ctx)` 在下游**恒非空**。

### Q4：T45.32 有没有区分力？—— ✅ 有（**我自己做了变异**）

见第四节「变异自证」。要点：

- 变异 = 把 `ctx := r.Context()` **挪回鉴权之前**（**删 ④-c 那块 + 在函数首行插回**，
  两件事**同时**做 ⇒ 编译仍通过，避免「只删不插 ⇒ 编译失败」的假红）。
- 变异后 `go vet` **rc=0**（编译通过），`go test` **rc=1**，
  **红在断言**：`token_test.go:337: 下游拿到的 context 里没有令牌` ⇒ `--- FAIL: TestTokenReachesDownstreamContext`。
- **只有这一条**用例变红，其余全绿 ⇒ 区分力干净、无连带噪声。
- 变异后的 `server.go` md5 = `f1a800a8a38d02f9b313a61eb0f2e482`
  —— **正是修复前那个文件的 md5**（与实施报告 §四 声称的数值**完全一致**，也与 Task 2 那轮变异表里的数值一致）
  ⇒ 说明这次变异**精确复原**了「ctx 在鉴权之前捕获」的原状态，没掺进别的改动。
- 变异副本与脚本**跑完即删**（`D:/tmp/p45rev/` 已 `rm -rf`），**没进仓库**；
  **仓库本身自始至终没被改**（复评结束后 `md5sum` 仍是 `130bfe7128d17f79d4673ecb912ac4c2`）。
- 还原方式：**pristine 副本 `cp` 回去 + md5 比对**（`130bfe…` = `130bfe…`），
  **全程零 `git checkout --`**；还原后测试**全绿**（`ok gptrgtry/internal/gateway`）。

---

## 三、规格符合性（逐条对照 brief）

### §二「允许改动的文件（只有这三个）」—— ✅

```
$ git show --stat --oneline 707ee9a
 internal/gateway/server.go     |  7 ++++--
 internal/gateway/token_test.go | 52 ++++++++++++++++++++++++++++++++++++++++++
 2 files changed, 57 insertions(+), 2 deletions(-)

$ git show --stat --oneline 0e2a7d2
 docs/orchestration/reports/P4-5-task2-report.md | 200 ++++++++++++++++++++++++
 1 file changed, 200 insertions(+)
```

- 代码提交**只碰** `server.go` + `token_test.go`；报告提交**只碰**报告文件。
- 报告提交是**纯追加**（`200 insertions(+)`、**0 deletions**）⇒ 报告原有章节**一字未删未改** ✅。
- 明确不许改的 `internal/gateway/token.go` / `whitelist.go` / `limiter.go` / 其它 `internal/gateway/*.go` /
  `internal/token/**` / `internal/pool/**` / `docs/superpowers/plans/**` / `docs/orchestration/tasks/**`
  —— **一个字节都没动** ✅（`git diff --stat a1be377..0e2a7d2` 只有 3 个文件）。

> ⚠️ 复评期间 `git status` 显示 `docs/orchestration/tasks/P4-5.md` 处于**已修改**状态
> （stage 改 `impl`→`review`、commit 列表补 4 个 SHA、追加 3 行时间线）。
> 该改动**不在** `a1be377..0e2a7d2` 差异包里，是**协调方**在派发本轮复评时写的
> （工作区未提交），**不是实施者的越权改动** ⇒ 不计入本轮发现。

### §三 三处编辑 —— ✅ **逐字一致**

| 项 | 要求 | 实测 |
|---|---|---|
| **④-a** | 删掉函数第一行 `ctx := r.Context()` **和它后面那个空行** | ✅ diff 里 `-	ctx := r.Context()` 与 `-`（空行）两行都在 |
| **④-b** | 鉴权块**原样保留，一个字不许改** | ✅ 子串比对 `core in server.go: True` |
| **④-c** | 在鉴权块结束大括号之后、白名单块之前插入（**含那个空行**） | ✅ brief 里那段代码块作为**整段子串**在 `server.go` 里**存在**；该子串以 `"\n\t// ⚠"` 开头 ⇒ **前置空行保留** ✅ |

`git show 707ee9a -- internal/gateway/server.go` 的两处 hunk 与 brief §三 的示意**逐字吻合**，
**没有**第四处改动。

### §四 新增用例 —— ✅ **逐字一致**

| 项 | 要求 | 实测 |
|---|---|---|
| §4.1 | `import` 加 `"context"`，排在 `"encoding/json"` **前面** | ✅ `"context"` 位置 < `"encoding/json"` 位置 |
| §4.2 | `ctxClient` 类型 + `TestTokenReachesDownstreamContext`，**插在 T45.23 之前** | ✅ brief §4.2 代码块作为整段子串在 `token_test.go` 里**存在**；其位置（偏移 8574）< T45.23 注释（偏移 10076）✅ |
| §4.2 | **不许改** `newTokenService` / `newAuthServer` / `postAuth` / `makeToken` / `fakePool` / `okFactory` | ✅ diff 里 `token_test.go` 的 hunk 只有**两处新增**（import 一行 + 尾部 51 行），既有辅助函数**零改动** ✅ |

**交叉验证**：订正后的方案 `docs/superpowers/plans/2026-12-03-p4-5-access-token.md`
的 §3.5 ④-a/④-b/④-c 与 §5.4 的 T45.32 参考实现，与 brief **同源**；
我把方案里的 T45.32 代码块拿去与 `token_test.go` 比对 ⇒ **verbatim: True**，
即**实现 = brief = 方案**三方逐字一致。

---

## 四、我实际跑过的命令与真实输出

> 全部命令都在本 worktree 根目录跑；**跑测试前一律剥掉 `OPENAI_*`**：
> `env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN`。

### 1. `go build ./...` / `go vet ./...`

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN go build ./...
build rc=0
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN go vet ./...
vet rc=0
```

（两处**无任何输出**，rc 均为 0。）

### 2. `go test ./internal/gateway/ -count=1`

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_REFRESH_TOKEN go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.464s
```

### 3. 新用例 + 相关用例 `-v`

```
$ ... go test ./internal/gateway/ -count=1 -run 'TestTokenReachesDownstreamContext|TestTokenFromContext' -v
=== RUN   TestTokenReachesDownstreamContext
--- PASS: TestTokenReachesDownstreamContext (0.00s)
=== RUN   TestTokenFromContext
--- PASS: TestTokenFromContext (0.00s)
PASS
ok  	gptrgtry/internal/gateway	0.225s
```

### 4. 全仓 `go test ./... -count=1`（21 个包全绿）

```
ok  	gptrgtry/cmd/regtest	0.744s
ok  	gptrgtry/internal/auth	0.396s
ok  	gptrgtry/internal/browserfp	0.715s
ok  	gptrgtry/internal/fingerprint	0.709s
ok  	gptrgtry/internal/gateway	0.359s
ok  	gptrgtry/internal/httpclient	0.903s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.598s
ok  	gptrgtry/internal/mailbox	1.551s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.673s
ok  	gptrgtry/internal/pool	4.812s
ok  	gptrgtry/internal/pool/authrefresh	0.219s
ok  	gptrgtry/internal/pool/errmap	0.558s
ok  	gptrgtry/internal/pool/imgquota	0.164s
ok  	gptrgtry/internal/pool/sqlite	2.882s
ok  	gptrgtry/internal/prooftoken	0.745s
ok  	gptrgtry/internal/proxy	0.234s
ok  	gptrgtry/internal/register	0.284s
ok  	gptrgtry/internal/sentinel	0.348s
ok  	gptrgtry/internal/so	0.581s
ok  	gptrgtry/internal/token	1.128s
ok  	gptrgtry/internal/totp	0.471s
ok  	gptrgtry/internal/turnstile	0.707s
ok  	gptrgtry/internal/util	0.589s
```

### 5. gofmt（工作区 + **索引版**）

```
$ gofmt -l internal/gateway/
(输出为空)
$ git show :internal/gateway/server.go     | gofmt -d
(输出为空)
$ git show :internal/gateway/token_test.go | gofmt -d
(输出为空)
$ git ls-files --eol internal/gateway/server.go internal/gateway/token_test.go
i/lf    w/lf    attr/                 	internal/gateway/server.go
i/lf    w/lf    attr/                 	internal/gateway/token_test.go
```

（索引版两个 `gofmt -d` **输出均为空** ⇒ 格式干净 ✅。）

### 6. **变异自证（我自己做的）**

副本：`D:/tmp/p45rev/`（**仓库外**），另备 `server.go.pristine`。

```
=== pristine md5: 130bfe7128d17f79d4673ecb912ac4c2
=== mutated md5: f1a800a8a38d02f9b313a61eb0f2e482
=== mutated ctx occurrences: 1
```

变异 diff（**删与插同时做**）：

```
--- internal/gateway/server.go.pristine
+++ internal/gateway/server.go
@@ -150,6 +150,8 @@
 // handleImages 处理一次生图请求。
 func (s *Server) handleImages(w http.ResponseWriter, r *http.Request) {
+	ctx := r.Context()
+
 	// ⚠️ **鉴权在最前面** —— 令牌不对的请求连白名单都不该进(L12:两道门独立,
@@ -163,11 +165,6 @@
 		r = WithToken(r, tok)
 	}
 
-	// ⚠️ **ctx 在鉴权之后捕获** —— 令牌在 `r.Context()` 里
-	// (L10/L17:P4-6 的取数口子就是 `gateway.TokenFromContext(ctx)`)
-	// ⇒ 早 capture 会拿不到令牌,用量会静默归不到 token id。
-	ctx := r.Context()
-
 	// ⚠️ **白名单在最前面** —— 不在名单里的请求连请求体都不读(L4):
```

编译与测试：

```
$ env -u OPENAI_* go vet ./internal/gateway/
vet rc=0                       ← 编译通过,不是假红
$ env -u OPENAI_* go test ./internal/gateway/ -count=1 -v
    ...
=== RUN   TestTokenReachesDownstreamContext
    token_test.go:337: 下游拿到的 context 里没有令牌
--- FAIL: TestTokenReachesDownstreamContext (0.00s)
=== RUN   TestTokenFromContext
--- PASS: TestTokenFromContext (0.00s)
    ...（其余全部 PASS）
FAIL
FAIL	gptrgtry/internal/gateway	0.437s
FAIL
test rc=1
```

⇒ **红在断言失败**（`下游拿到的 context 里没有令牌`），**不是**编译失败、**不是** panic，
且**只有** `TestTokenReachesDownstreamContext` 一条变红 ⇒ 区分力干净。

还原（pristine 副本 `cp` 回去 + md5 比对，**零 `git checkout --`**）：

```
$ cp internal/gateway/server.go.pristine internal/gateway/server.go
$ md5sum internal/gateway/server.go internal/gateway/server.go.pristine
130bfe7128d17f79d4673ecb912ac4c2 *internal/gateway/server.go
130bfe7128d17f79d4673ecb912ac4c2 *internal/gateway/server.go.pristine
$ env -u OPENAI_* go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.448s        restored test rc=0
```

清理与仓库完整性：

```
$ rm -rf /d/tmp/p45rev
$ md5sum internal/gateway/server.go internal/gateway/token_test.go
130bfe7128d17f79d4673ecb912ac4c2 *internal/gateway/server.go
97456f806b992b4517164388ea39537b *internal/gateway/token_test.go
$ git status --porcelain
 M docs/orchestration/tasks/P4-5.md        ← 协调方写的,非本轮实施者的改动
```

### 7. 逐字比对（brief / 方案 / 实现 三方）

```
fenced blocks in brief: 4
=== ④-c block verbatim match in server.go: True
=== block starts with newline+tab-comment: '\n\t// ⚠'      ← 前置空行保留
=== ④-b auth block core in server.go: True                ← 鉴权块逐字未改
=== §四 test block verbatim in token_test.go: True
=== placed before T45.23 comment: True (8574 < 10076)
=== import order context before encoding/json: True
=== plan §5.4 T45.32 block verbatim in token_test.go: True
```

### 8. 凭据扫描

```
$ git diff a1be377..0e2a7d2 | grep -nEi "@[a-z0-9.-]+\.(com|cn|org)|password|passwd|sk-[A-Za-z0-9]{10}"
(输出为空)
```

⇒ 差异包里**没有**真实邮箱 / 密码 / token / TOTP 密钥。
新增测试里的令牌名是「传到下游」，secret 由 `makeToken` 现场生成 ⇒ 无固定凭据。

---

## 五、分档发现

### Critical：**0 条**

### Important：**0 条**

### Minor：**3 条**

#### M-1（新用例没有复用既有的 `newAuthServer` 辅助函数，自己造了一遍网关）

- **事实**：`internal/gateway/token_test.go:311-325`（`TestTokenReachesDownstreamContext` 内）
  自己 `NewTokenAuthenticator` + `NewServer` 造了一套；而同文件 `token_test.go:29-45`
  已有 `newAuthServer(t, svc, opts)` 干同样的事。
- **为什么重要（弱）**：**不是缺陷** —— brief §四明令「**不要改** `newTokenService` / `newAuthServer` / … 这些已有的辅助函数 —— 直接复用」，
  而 `newAuthServer` **不接受注入 client** 的参数，想复用就**必须改它** ⇒ brief 的约束与复用在此**互斥**，
  实施者选了「不改辅助函数、自己造」这一条**符合 brief**的路。
  代价只是一小段样板重复，且**逻辑正确**（实测通过、变异可杀）。
- **建议怎么改**：**本轮不用改**。若将来要收敛，给 `newAuthServer` 加一个「注入 client」的可选参数
  （例如 `opts.Client ImageClient`），再把本用例切过去；或直接留在原地 ——
  **它不影响任何行为**，别为它单开一轮修复。

#### M-2（`ctxClient` 记 context 的字段没有同步保护）

- **事实**：`internal/gateway/token_test.go:296-302`
  ```go
  type ctxClient struct {
  	gotCtx context.Context
  }
  func (c *ctxClient) Generate(ctx context.Context, opts imgapi.GenerateOptions) (*imgapi.Result, error) {
  	c.gotCtx = ctx
  	…
  }
  ```
- **为什么重要（弱）**：当前 `generateAll` 是**串行**的（`internal/gateway/images.go:61`），
  一次请求只调一次 `Generate` ⇒ **没有数据竞争**，`go test -race` 也不会报。
  但这是个**测试替身**，`gotCtx` 是**无锁的共享可变状态**；若将来 `generateAll` 改并发
  （方案里 P4-1 的串行是「待定问题」），这个替身会**静默**变成数据竞争源。
- **建议怎么改**：**本轮不用改**（当前无风险）。若哪天真要并发化，给 `ctxClient` 加个 `sync.Mutex`，
  或让 `Generate` 只在第一次写入（`if c.gotCtx == nil { c.gotCtx = ctx }`）。

#### M-3（**上一轮遗留**，非本轮引入）：白名单块的注释「白名单在最前面」与实际顺序已经不符）

- **事实**：`internal/gateway/server.go:169-171`
  ```go
  // ⚠️ **白名单在最前面** —— 不在名单里的请求连请求体都不读(L4):
  // 不消耗限流令牌、不领号、不解析参数。
  if s.whitelist != nil && !s.whitelist.Allowed(r) {
  ```
  但**上面**已经有鉴权块（`server.go:153-165`）⇒ 在 `handleImages` 内部，白名单**不是**最前面。
- **为什么重要（弱）**：纯**注释口径**问题，不影响行为。**它是 Task 2 上一轮加鉴权块时留下的**
  （本轮 `server.go` 的 diff 只动了 `ctx` 的捕获位置，**没碰**这段注释）。
  留着会让后来人误判「白名单是第一道门」，而 `TestAuthBeforeWhitelist` 明明钉的是**鉴权在前**。
- **建议怎么改**：**不属于本轮范围**（本轮 brief 明确「只改 `handleImages` 里的三处」，
  §二 也不许改别的文件）⇒ **不要在本轮顺手改**。建议在 **P4-6 或 Task 2 的下一轮**里，
  把这句改成「**白名单在限流与取号之前**」（语义不变，只把「最前面」的绝对说法改成相对顺序），
  与上方鉴权块的注释口径对齐。

---

## 六、⚠️ 无法从 diff 判断的项（单独列出）

| 项 | 为什么无法判断 | 现状 |
|---|---|---|
| **方案 §七 给 P4-6 的义务是否真的被满足** | `internal/gateway` 里**目前没有用量记账那一层**（实施报告 §七 也自己记了这条）⇒ 「用量按 apikey 归集」**在本轮根本不存在可测对象**，只能验证「取数口子拿到手了」 | 本轮**可验证的部分已验证**：口子非空（变异实测）⇒ **不阻塞**；真正的记账归集属 P4-6 |
| **新用例在 `-race` 下的表现** | 我没跑 `-race`（本轮只跑了常规 `go test`）；按当前串行实现推理无竞争 | 推断无风险（M-2 已记）；**建议 P4-6 若改并发化时补跑 `-race`** |
| **`docs/orchestration/tasks/P4-5.md` 工作区那处改动是谁写的** | 它**不在** `a1be377..0e2a7d2` 差异包里，无法从 diff 判断来源 | 从内容看是**协调方**维护的阶段/时间线字段（stage `impl`→`review`、补 commit SHA），**不是**实施者的越权改动 ⇒ 不计入本轮发现 |
| **实施报告里那些「上一轮」的变异数据（M1~M14）** | 本轮**没有**重跑它们（它们针对的是**未被本轮触碰**的 `token.go` / `internal/token/**`） | 本轮 diff 只动 `server.go` 的 `ctx` 捕获位置 ⇒ 那些变异**不受影响**；**不算未验证的欠账** |

---

## 七、复评结论（交回用）

1. **规格符合性 ✅**、**代码质量 ✅**；**Critical 0 / Important 0 / Minor 3**。
2. **I-1 已闭合**：实现改对了（`ctx` 的捕获挪到鉴权之后、鉴权块逐字未动、
   `generateAll(ctx, req)` 拿到的 ctx 带令牌），新用例 **T45.32 有真实区分力**
   （我独立变异 ⇒ 编译通过、**红在断言**、只红这一条；还原后全绿、md5 一致、零 `git checkout`）。
3. **没有越权**：两个提交只碰了允许的三个文件；报告是**纯追加**；新增代码无凭据；
   测试全离线；索引版 `gofmt -d` 全空；`build` / `vet` / `go test ./...` 全绿。
4. 3 条 Minor **都不阻塞**，且 **M-1 / M-2 本轮不必改**，**M-3 属上一轮遗留**、
   本轮 brief 不许改 ⇒ **建议不在本轮处理**，留给 P4-6 或下一轮。
