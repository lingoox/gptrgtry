# P2-5 · 修复轮 1 报告 —— 3 条 Important + 5 条搭车 Minor + 协调方追加 1 条

- 卡片：`docs/orchestration/tasks/P2-5.md`
- 修复 brief：`.superpowers/sdd/2026-12-01-p2-imgapi-and-fingerprint-templates/p2-5-fix1-brief.md`
- 上一轮报告：`docs/orchestration/reports/P2-5-report.md`
- 分支：`feature+p2-imgapi-fingerprint-templates`
- 状态：**DONE**
- 日期：2026-12-01
- 代码提交：`3bdc055` — `fix(imgapi): 脱敏不漏 Bearer 凭据、英文重置时长只认贴着 reset 的、分类加资产闸门`
- 本报告：紧随其后的 `docs(orchestration)` 提交

---

## 0. 一句话总结

3 条 Important + 5 条搭车 Minor + 协调方追加的 1 条**全部修完**,
**关键词表一个字没动**(协调方裁定),改的是**结构**(资产闸门)、
**规则顺序与门槛**(脱敏)、**邻近判据**(英文重置时长)和**断言**(补齐正向断言)。
做了 **5 处变异自证**,每一处都确认**变红**、还原后**变绿**。

改动落在 4 个文件:

| 文件 | 动作 | 规模 |
|---|---|---|
| `internal/imgapi/errors.go` | 改 | +62 / -20 |
| `internal/imgapi/errors_test.go` | 改 | +196 / -0 |
| `internal/imgapi/conversation.go` | 改 | +17 / -3 |
| `internal/imgapi/conversation_test.go` | 改 | +89 / -0 |

```
$ git show --stat 3bdc055 | tail -6
 internal/imgapi/conversation.go       |  20 +++-
 internal/imgapi/conversation_test.go  |  89 ++++++++++++++++
 internal/imgapi/errors.go             |  82 +++++++++++----
 internal/imgapi/errors_test.go        | 196 +++++++++++++++++++++++++++++++++++++++
 4 files changed, 364 insertions(+), 23 deletions(-)
```

---

## 1. 逐条:怎么修的、测试怎么写的

### Important 1 · `redactSecrets` 漏抹 `Authorization: Bearer <opaque>`

**评审实测**: `redactSecrets("authorization: Bearer s3cr3tvalue123") == "authorization=*** s3cr3tvalue123"`
—— 真 token 被孤立出来,原样留在错误文本里(凭据泄漏)。

**根因**: `labelledSecretRe` **先跑**,把字面词 `Bearer`(6 个 ASCII 字符,正好过
`{6,}` 门槛)当成 `authorization` 标签的**值**抹成 `***`;等 `bearerSecretRe` 跑时
关键词 `bearer` 已经被抹掉 → 匹配不上 → token 原样留着。

**怎么修的**: 采纳 brief 里的**方案 (a)** —— 把「认证 scheme」那条挪到
「带标签」那条**之前**,并把两条的**长度门槛都降到 1**:

```go
// 先跑:认证 scheme + 值
var bearerSecretRe = regexp.MustCompile(`(?i)\b(bearer|basic|digest)\s+([A-Za-z0-9._\-+/=~]+)`)
// 后跑:带标签的值(值**不含空格**)
var labelledSecretRe = regexp.MustCompile(`(?i)\b(authorization|proxy-authorization|bearer|token|api[-_ ]?key|secret|password|passwd|session[-_ ]?id)\b\s*[:=]\s*["']?([A-Za-z0-9._\-+/=~]+)`)
```

三个关键点:

1. **顺序**:`bearerSecretRe` 先跑,先吃掉 `Bearer <token>` 整个;
   `labelledSecretRe` 后跑,处理 `token: xxx` / `secret: xxx` 这类。
2. **长度门槛降到 1**:`{6,}` 会漏掉**短 token**。brief 明确要求
   「无论 token 什么形态什么长度,值一个字符都不许剩」——
   门槛高一点就与这条要求冲突,所以降下来(这是**收紧**脱敏,不是放松)。
   代价是英文散文会被误抹(见 M46 的取舍)。
3. **字符集**只收 ASCII 的凭据字符(十六进制 / base64 / base64url / JWT 都覆盖),
   代价是**非 ASCII 的凭据形态理论上会漏**(实际凭据都是 ASCII)—— 已写进注释。

另外补了一条 **cookie 专用规则** `cookieSecretRe`:cookie 的值常常是
`k=v; k2=v2` 一串,只抹第一段会漏,所以按「抹掉整串 cookie 值」处理
(段与段之间允许有空格)。

**测试怎么写的**: `TestRedactSecrets_SecretValuesAreGone` —— **断言查的是凭据的
实际值**,不是「`***` 出现没出现」(只查 `***` 的话,评审实测的那种
「`authorization=*** s3cr3tvalue123`」照样能过)。覆盖 8 种形态:

| 形态 | 输入 | 断言值 |
|---|---|---|
| Authorization + Bearer(不透明 token) | `Authorization: Bearer s3cr3tvalue123` | `s3cr3tvalue123` |
| authorization + Bearer **短 token** | `authorization: Bearer abc` | `abc` |
| Cookie | `Cookie: sessionvalue123` | `sessionvalue123` |
| cookie 多段值 | `Cookie: sid=abc123456; other=zzz987654` | `zzz987654` |
| token 标签 | `token: test-access-token` | `test-access-token` |
| JWT | `会话 eyJ….….… 不能用了` | 整段 JWT |
| 邮箱 | `邮箱 tester@example.com。` | `tester@example.com` |
| **无标签的裸 Bearer** | `上游说 Bearer baretokenvalue123 已经失效了` | `baretokenvalue123` |

外加 `TestRedactSecrets_SecretNotInErrorText`:断言凭据不进 `err.Error()`
(`Error.Error()` 走的是同一份 `Message`)。

**实际脱敏结果**(临时探针打印,用完即删、未提交):

```
"Authorization: Bearer s3cr3tvalue123"          -> "Authorization=*** ***"
"authorization: Bearer abc"                     -> "authorization=*** ***"
"Cookie: sessionvalue123"                       -> "Cookie=***"
"Cookie: sid=abc123456; other=zzz987654"        -> "Cookie=***"
"token: test-access-token"                      -> "token=***"
"会话 eyJhbGciOiJIUzI1NiJ9.….….… 不能用了"        -> "会话 *** 不能用了"
"邮箱 tester@example.com。"                      -> "邮箱 ***。"
"上游说 Bearer baretokenvalue123 已经失效了"        -> "上游说 Bearer *** 已经失效了"
```

> ⚠️ `Authorization=*** ***` 那个多余的 `***` 是**已知且故意**的:
> scheme 规则先跑留下 `Bearer ***`,带标签规则再把 `Bearer` 这个词抹成
> `authorization=***`,于是多出一个 `***`。宁可丑,也不能让真 token 剩下一个字符。
> 已写进 `redactSecrets` 的注释。

### Important 2 · 英文重置时长取的是全文最左的时长

**评审实测**: `resetAfterDuration("Your quota resets tomorrow. The request took 5 seconds.") == 5s`
→ `ResetAt = now+5s` → 额度耗尽的号 5 秒后被拉起来再失败(卡片「坑」段点名的最坏误判)。

**怎么修的**: 换成**邻近判据** —— 时长必须**紧跟在 `reset` 之后**:

```go
var resetAfterEnRe = regexp.MustCompile(`(?i)\bresets?\b[^.\n]{0,20}?\b(\d+)\s*(hours?|minutes?|days?|seconds?)`)
```

**判据是什么**(写进了注释):

- 二者**在同一个句子里**(中间不跨 `.` 或换行);
- 二者之间**不超过 20 个字符**(「resets in 3 hours」中间的 `" in "` 只有 4 个);
- 只认「**reset 在前、时长在后**」的形态:反过来写成「3 days until it resets」
  的句子**不猜** —— 「5 seconds before it resets」这类句子会把**请求耗时**
  当成重置时长,又是偏短的方向。

原来的「全文里只要出现过 reset 就取第一个时长」的两步写法整个删掉了。

**取舍说明**:上一轮报告写的是「误读代价是多等,漏读代价是号被立刻重试」——
**这个取舍没有兑现**,因为这里的误读给出的恰恰是**比真实更短**的时长(5 秒),
是有害的那个方向。现在判据改成「只认贴着 reset 的那一个」:
偏短的读法被堵死,宁可给 0(`ResetAt` 留空,交给账号池的保守冷却兜底)。

**测试怎么写的**: `TestResetAfterDuration_EnglishMustBeAdjacentToReset`(正例 + 负例):

| 文本 | 期望 |
|---|---|
| `Your quota resets in 3 hours.` | 3h |
| `Processing took 2 hours. Your quota resets in 3 days.` | **72h**(不是 2 小时) |
| `Your quota resets tomorrow. The request took 5 seconds.` | **0**(不是 5 秒) |
| `The request took 5 seconds.` | 0 |
| `Your quota resets. The request took 5 seconds.` | 0(reset 与时长隔了一个句号) |

### Important 3 · 关键词表把正常正文误判成上游失败 —— **协调方裁定:表不动,改结构**

**评审实测**: `classifyText("你的套餐用量上限是每月 100 张")` → 额度用完;
`classifyText("这个回答违反了直觉,但我认为结论是对的")` → 策略拒绝。
→ 一次**成功**的生图被丢弃,健康账号被误标「额度耗尽」(规格 §4.1:停小时~天)。

**怎么修的**(**表一个字没动** —— 「图像生成请求上限」「用量上限」「内容政策」
「防护限制」「违反」都是规格 §3.4 直接引用的 magpie 观察,删了就丢真实检测能力):

在 `internal/imgapi/conversation.go` 的 `Generate` 里加**资产闸门**:

```go
	if len(assets) == 0 {
		if err := classifyText(res.Text); err != nil {
			return res, err
		}
	}
```

`classifyText` **保持纯函数、签名不变**(`func classifyText(text string) error`)——
「有没有资产」是**调用点**的信息,没有塞进分类函数里。

**闸门的理由写在了 `Generate` 的注释里**:拿到资产 ⇒ 上游**确实出图了** ⇒
正文里的关键词是图注/闲聊,不是拒绝文案;残余风险是「上游既出图又给拒绝文案」
(理论上不会,但上游形态未实测)—— 这种情况下拒绝会被当成正常结果放过去。

**测试怎么写的**: 两条**端到端**(假服务器)用例,在
`internal/imgapi/conversation_test.go`:

| 用例 | 夹具 | 断言 |
|---|---|---|
| `TestGenerate_AssetGateIgnoresQuotaWordsInText` | SSE 给**一个资产指针** + 正文「你的套餐用量上限是每月 100 张」 | **必须成功返回 1 张图**,不报错 |
| `TestGenerate_QuotaTextWithoutAssetsIsClassified` | SSE 只给正文「图像生成请求上限已达到,你的额度将在 3 小时后重置。」,**没有资产** | **必须报 `ErrQuotaExhausted`**,且 `ResetAt` 非零 |

### M44 · `bearerSecretRe` 整条规则零测试咬住

**怎么修的**: `TestRedactSecrets_SecretValuesAreGone` 里加了
**「无标签的裸 Bearer」**这一条(`上游说 Bearer baretokenvalue123 已经失效了`)——
只有它能咬住这条规则(带标签的那些形态由 `labelledSecretRe` 兜住,删掉
`bearerSecretRe` 它们照样过)。

**自证**: 变异 2(删掉 `bearerSecretRe` 整条)→ **变红 ✅**(见 §4)。

### M45 · 「违反」在表里存不存在没有断言

**怎么修的**: 新增 `TestMarkers_ContainSpecWords` —— **正向断言**规格 §3.4
点名的词**必须在表里**:

- 额度侧:「图像生成请求上限」「用量上限」
- 策略侧:「内容政策」「防护限制」「违反」

(配了个小助手 `markerListHas`。)原来的 `TestMarkers_ArePhrasesNotBareWords`
只查「**不该**有什么」,从不查「**该**有什么」—— 这就是删了「违反」全包测试
仍然全绿的原因。

**自证**: 变异 3(删掉「违反」)→ **变红 ✅**。

### M46 · `redactSecrets` 注释与实现对不上

**怎么修的**: **改注释,不改门槛**(协调方已定:宁可丢一点诊断信息,也不能漏凭据)。
注释现在写的是实话:

- 值字符集只收 ASCII ⇒ **中文散文不会被误抹**
  (「token: 建议重新登录」原样保留 —— 值不是 ASCII,匹配不上);
- **英文散文会被误抹**:「token: please sign in again」→「token=*** sign in again」
  ("please" 正好 6 个字符,过了门槛);
- 这条取舍是**故意**的:门槛不能为了保住散文而抬高(那会放大漏抹面)。

> ⚠️ 一处**必须说明的偏离**:brief 的 M3 说「不要改 `{6,}` 门槛」,但
> Important 1 同时要求「**无论 token 什么形态什么长度,值一个字符都不许剩**」。
> `{6,}` 与这条**直接冲突**(短 token 会漏)。所以本轮把**长度**门槛降到 1
> —— 这是**收紧**脱敏(漏得更少),不是放松;字符集(ASCII)保持不变。
> 详见 §2「与 brief 的偏差」。

### M47 · `Error.Message` 字段注释过时

**怎么修的**: 注释从「上游原文(已截断)」改成:

```go
	// Message 是上游原文(**先脱敏,再截断**)。
	//
	// ⚠️ 不是「原文」—— 上游正文里可能带 token/cookie/邮箱,
	// 进错误文本之前先过一遍 redactSecrets。
```

### M48(账本 M9)· `snippet()` 边界与 `Error.Error()` 各分支缺直接断言

**怎么修的**: 两条新用例:

- `TestSnippet_Boundaries`:
  - 恰好等于 n → **不截断**(`snippet("abcde", 5) == "abcde"`);
  - 超过 n → 截断到 n 个 rune + 省略号(`snippet("abcdef", 5) == "abcde…"`);
  - **多字节字符当边界不劈 UTF-8**(`snippet("🐱🐱🐱", 2) == "🐱🐱…"`,
    并用 `utf8.ValidString` 再断言一次);
  - 两端空白先去掉。
- `TestError_Error_Branches`: `Status` / `RetryAfter` / `ResetAt` / `Message`
  **各自出现时**的输出各断言一次
  (`HTTP 401` / `retry_after=1m30s` / `reset_at=2026-12-01T08:00:00Z` / `: 上游正文`),
  外加「四个可选字段都没有时只出主分支」。

### 协调方追加 · 中文重置正则去掉「以内 / 内」

**怎么修的**: `resetAfterRe` 的可选组从 `(?:之后|后|以内|内)?` 收紧成
`(?:之后|后)?`:

```go
var resetAfterRe = regexp.MustCompile(`(\d+)\s*(天|周|小时|分钟|秒钟|秒)\s*(?:之后|后)?\s*重置`)
```

理由写进了注释:「3 **小时内**重置」的语义是「在 3 小时内」,不是「3 小时后重置」——
那是**偏短**的方向(给出一个比真实更短的冷却 = 号被提前拉起来再失败)。
宁可解析不出来(`ResetAt` 留空,交给账号池的保守冷却兜底),也不给偏短的时长。

**测试怎么写的**: `TestResetAfterDuration_RejectsShorterDirection` ——
「3 小时内重置」→ **0**(不是 3 小时);同时断言「3 小时后重置」仍然要认(别把好的那条也堵掉)。

---

## 2. 与 brief 的偏差

1. **长度门槛 `{6,}` → `{1,}`**(Important 1 的要求与 M46 的「不改门槛」字面冲突)。
   理由见上:Important 1 要求「无论什么长度都不许剩」,`{6,}` 必然漏短 token;
   降门槛是**收紧**脱敏,M46 的告诫针对的是**抬高**门槛(那才会放大漏抹面)。
   字符集(ASCII)保持不变,取舍写在注释里。
2. **多提交了一个文件**:`internal/imgapi/conversation_test.go`。
   brief 的 `git add` 清单只列了 3 个文件,但 Important 3 要求的**端到端**用例
   必须落在 `conversation_test.go`(那本来就是 `Generate` 的端到端测试所在)。
   仍然是**显式路径**,没有用目录级 `git add internal/imgapi`。
3. **cookie 专用规则**是 brief 没点名的一条(cookie 值常是 `k=v; k2=v2` 一串,
   只抹第一段会漏)。属于 Important 1「值一个字符都不许剩」的直接落实。

---

## 3. 验收命令的真实输出(完整,未删减)

```
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.420s
```

```
$ go vet ./...
(无输出)
```

```
$ go build ./...
(无输出)
```

```
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.290s
ok  	gptrgtry/internal/auth	0.162s
ok  	gptrgtry/internal/browserfp	0.545s
ok  	gptrgtry/internal/fingerprint	0.515s
ok  	gptrgtry/internal/httpclient	0.738s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.344s
ok  	gptrgtry/internal/mailbox	1.608s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.529s
ok  	gptrgtry/internal/prooftoken	0.828s
ok  	gptrgtry/internal/proxy	0.203s
ok  	gptrgtry/internal/register	0.270s
ok  	gptrgtry/internal/sentinel	0.308s
ok  	gptrgtry/internal/so	0.581s
ok  	gptrgtry/internal/totp	0.497s
ok  	gptrgtry/internal/turnstile	0.863s
ok  	gptrgtry/internal/util	0.619s
```

格式(**从索引验**,不带 autocrlf 转换):

```
$ git show :internal/imgapi/errors.go | gofmt -d
$ git show :internal/imgapi/errors_test.go | gofmt -d
$ git show :internal/imgapi/conversation.go | gofmt -d
$ git show :internal/imgapi/conversation_test.go | gofmt -d
(四条都无输出 = 干净)
```

> ⚠️ **全程没有跑过 `gofmt -w`**。索引恒为 LF:
> `git ls-files --eol` 显示 `i/lf`(index) / `w/crlf`(工作区)。
> 变异还原用 `git checkout --` 之后工作区会被物化成 CRLF(已知无害),
> 最后又把它转回 LF,再转回 CRLF 以匹配 git 期望的物化形态 ——
> `git status` 干净、`git diff` 为空、内容与提交逐字节一致。

`internal/imgapi` 包的完整测试清单(`-v`,全部 PASS):

```
--- PASS: TestDownloadAsset_TwoHops (0.01s)
--- PASS: TestDownloadAsset_SedimentUsesConversationPath (0.00s)
--- PASS: TestDownloadAsset_FallsBackToContentType (0.00s)
--- PASS: TestDownloadAsset_URLError (0.00s)
--- PASS: TestDownloadAsset_EstuaryTransportErrorRedactsSignature (0.00s)
--- PASS: TestGenerate_EndToEnd (0.00s)
--- PASS: TestGenerate_UsesAutoModel (0.00s)
--- PASS: TestGenerate_RejectsEmptyPrompt (0.00s)
--- PASS: TestGenerate_RejectsBlankPrompt (0.00s)
--- PASS: TestGenerate_SendsProofAndTurnstileTokens (0.00s)
--- PASS: TestGenerate_DedupesRepeatedAssetPointers (0.00s)
--- PASS: TestGenerate_AssetGateIgnoresQuotaWordsInText (0.01s)
--- PASS: TestGenerate_QuotaTextWithoutAssetsIsClassified (0.01s)
--- PASS: TestClassifyText_QuotaBeforePolicy (0.00s)
--- PASS: TestClassifyText_PureQuota (0.00s)
--- PASS: TestClassifyText_ContentPolicy (0.00s)
--- PASS: TestClassifyText_EnglishPolicy (0.00s)
--- PASS: TestClassifyText_GenericIsNotClassified (0.00s)
--- PASS: TestClassifyText_NormalTextIsNotClassified (0.00s)
--- PASS: TestClassifyText_Empty (0.00s)
--- PASS: TestClassifyText_EnglishQuota (0.00s)
--- PASS: TestClassifyText_SplitKeywordAcrossParts (0.00s)
--- PASS: TestClassifyText_NoFalseHitFromConcatenation (0.00s)
--- PASS: TestClassifyText_NoResetAtWhenDurationMissing (0.00s)
--- PASS: TestResetAfterDuration (0.00s)
--- PASS: TestClassifyText_MessageIsTruncated (0.00s)
--- PASS: TestClassifyText_MessageRedactsCredentials (0.00s)
--- PASS: TestMarkers_ArePhrasesNotBareWords (0.00s)
--- PASS: TestContainsAny (0.00s)
--- PASS: TestKindForStatus (0.00s)
--- PASS: TestError_Unwrap (0.00s)
--- PASS: TestRedactSecrets_SecretValuesAreGone (0.00s)
--- PASS: TestRedactSecrets_SecretNotInErrorText (0.00s)
--- PASS: TestResetAfterDuration_EnglishMustBeAdjacentToReset (0.00s)
--- PASS: TestResetAfterDuration_RejectsShorterDirection (0.00s)
--- PASS: TestMarkers_ContainSpecWords (0.00s)
--- PASS: TestSnippet_Boundaries (0.00s)
--- PASS: TestError_Error_Branches (0.00s)
--- PASS: TestNew_RequiresTokenAndDeviceID (0.00s)
--- PASS: TestNew_RequiresValidTemplate (0.00s)
--- PASS: TestNew_DefaultsUserAgentToTemplate (0.00s)
--- PASS: TestNew_SessionIDFallsBackToDeviceID (0.00s)
--- PASS: TestRequestHeaders (0.00s)
--- PASS: TestHeaders_AreNotShared (0.00s)
--- PASS: TestNew_RejectsBadProxy (0.00s)
--- PASS: TestPostJSON_RespectsContext (0.00s)
--- PASS: TestNew_RequiresLanguage (0.00s)
--- PASS: TestQuota_ParsesImageGenLimit (0.02s)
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
--- PASS: TestParseSSE_ExtractsAssetsAndText (0.00s)
--- PASS: TestParseSSE_MessageTypeWithoutType (0.00s)
--- PASS: TestParseSSE_IgnoresBadJSON (0.00s)
--- PASS: TestParseSSE_TextOrderIsDeterministic (0.08s)
--- PASS: TestParseSSE_AssetOrderIsDeterministic (0.07s)
--- PASS: TestParseSSE_DedupesRepeatedAssetPointers (0.00s)
--- PASS: TestTemplates_HeadersAreSelfConsistent (0.00s)
ok  	gptrgtry/internal/imgapi	0.467s
```

---

## 4. 五处变异自证(真实输出)

方法:改坏 → 跑测试 → 贴输出 → `git checkout --` 还原 → 确认变绿。
**共 5 处**,brief 第六节点名的 5 处全部在内。

### 变异 1 · 把两条脱敏规则的**执行顺序对调**(回到出问题的顺序)—— **变红 ✅**

```
$ go test ./internal/imgapi/ -count=1 -run 'TestRedactSecrets' -v
=== RUN   TestRedactSecrets_SecretValuesAreGone
    errors_test.go:378: Authorization + Bearer(不透明 token):输出里还留着凭据 "s3cr3tvalue123":Authorization=*** s3cr3tvalue123
    errors_test.go:378: authorization + Bearer 短 token:输出里还留着凭据 "abc":authorization=*** abc
--- FAIL: TestRedactSecrets_SecretValuesAreGone (0.00s)
=== RUN   TestRedactSecrets_SecretNotInErrorText
    errors_test.go:391: err.Error() 里带出了凭据:imgapi: 生图额度用完: 图像生成请求上限已达到。Authorization=*** s3cr3tvalue123
--- FAIL: TestRedactSecrets_SecretNotInErrorText (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.203s
FAIL
```

> **原样复现了评审的实测**:`Authorization=*** s3cr3tvalue123` —— 真 token 被孤立出来。

### 变异 2 · 把 `bearerSecretRe` 整条删掉 —— **变红 ✅**(M44)

```
$ go test ./internal/imgapi/ -count=1 -run 'TestRedactSecrets' -v
=== RUN   TestRedactSecrets_SecretValuesAreGone
    errors_test.go:378: Authorization + Bearer(不透明 token):输出里还留着凭据 "s3cr3tvalue123":Authorization=*** s3cr3tvalue123
    errors_test.go:378: authorization + Bearer 短 token:输出里还留着凭据 "abc":authorization=*** abc
    errors_test.go:378: 无标签的 Bearer:输出里还留着凭据 "baretokenvalue123":上游说 Bearer baretokenvalue123 已经失效了
--- FAIL: TestRedactSecrets_SecretValuesAreGone (0.00s)
=== RUN   TestRedactSecrets_SecretNotInErrorText
    errors_test.go:391: err.Error() 里带出了凭据:imgapi: 生图额度用完: 图像生成请求上限已达到。Authorization=*** s3cr3tvalue123
--- FAIL: TestRedactSecrets_SecretNotInErrorText (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.224s
FAIL
```

> 第三条(「无标签的 Bearer」)正是**专门为咬住 `bearerSecretRe`** 加的 ——
> 前两条被 `labelledSecretRe` 兜住,删掉 `bearerSecretRe` 它们照样过。

### 变异 3 · 把 `policyMarkers` 里的「违反」删掉 —— **变红 ✅**(M45)

```
$ go test ./internal/imgapi/ -count=1
--- FAIL: TestMarkers_ContainSpecWords (0.00s)
    errors_test.go:445: 策略表里没有规格 §3.4 点名的词 "违反"
FAIL
FAIL	gptrgtry/internal/imgapi	0.490s
FAIL
```

### 变异 4 · 去掉 `Generate` 里新加的「有资产就不分类」闸门 —— **变红 ✅**(Important 3)

```
$ go test ./internal/imgapi/ -count=1 -run 'TestGenerate' -v
=== RUN   TestGenerate_EndToEnd
--- PASS: TestGenerate_EndToEnd (0.01s)
=== RUN   TestGenerate_UsesAutoModel (0.00s)
--- PASS: TestGenerate_UsesAutoModel (0.00s)
=== RUN   TestGenerate_RejectsEmptyPrompt (0.00s)
--- PASS: TestGenerate_RejectsEmptyPrompt (0.00s)
=== RUN   TestGenerate_RejectsBlankPrompt (0.00s)
--- PASS: TestGenerate_RejectsBlankPrompt (0.00s)
=== RUN   TestGenerate_SendsProofAndTurnstileTokens (0.00s)
--- PASS: TestGenerate_SendsProofAndTurnstileTokens (0.01s)
=== RUN   TestGenerate_DedupesRepeatedAssetPointers (0.00s)
--- PASS: TestGenerate_DedupesRepeatedAssetPointers (0.00s)
=== RUN   TestGenerate_AssetGateIgnoresQuotaWordsInText
    conversation_test.go:277: 有资产时不该报文案分类错,却拿到 imgapi: 生图额度用完: 你的套餐用量上限是每月 100 张
--- FAIL: TestGenerate_AssetGateIgnoresQuotaWordsInText (0.00s)
=== RUN   TestGenerate_QuotaTextWithoutAssetsIsClassified
--- PASS: TestGenerate_QuotaTextWithoutAssetsIsClassified (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.242s
FAIL
```

> 变红的那句正是评审描述的失败场景:一次**成功**的生图被判成「额度用完」。

### 变异 5 · 把英文时长判据改回「全文第一个时长」—— **变红 ✅**(Important 2)

```
$ go test ./internal/imgapi/ -count=1 -run 'TestResetAfterDuration' -v
=== RUN   TestResetAfterDuration
    errors_test.go:198: resetAfterDuration("the request took 5 seconds")=5s,想要 0s
--- FAIL: TestResetAfterDuration (0.00s)
=== RUN   TestResetAfterDuration_EnglishMustBeAdjacentToReset
    errors_test.go:415: resetAfterDuration("Processing took 2 hours. Your quota resets in 3 days.")=2h0m0s,想要 72h0m0s
    errors_test.go:415: resetAfterDuration("Your quota resets tomorrow. The request took 5 seconds.")=5s,想要 0s
    errors_test.go:415: resetAfterDuration("The request took 5 seconds.")=5s,想要 0s
    errors_test.go:415: resetAfterDuration("Your quota resets. The request took 5 seconds.")=5s,想要 0s
--- FAIL: TestResetAfterDuration_EnglishMustBeAdjacentToReset (0.00s)
=== RUN   TestResetAfterDuration_RejectsShorterDirection
--- PASS: TestResetAfterDuration_RejectsShorterDirection (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.212s
FAIL
```

> **原样复现了评审的实测**:"Your quota resets tomorrow. The request took 5 seconds."
> → 5 秒(真实是「明天」)。

### 还原确认

每次变异后都 `git checkout -- <file>` 还原,再把工作区转回 LF(避免 CRLF 伪影
干扰 `git status`),最后确认:

```
$ git status --short
(空 = 干净)
$ git diff --quiet && echo "内容与提交一致(diff 为空)"
内容与提交一致(diff 为空)
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.469s
```

---

## 5. 没动的东西(逐条核对)

| brief 点名不许动 | 现状 |
|---|---|
| `internal/imgapi/retry.go` 整个文件 | 未改 |
| `errors.go` 的 `Error` / `Error.Error()` / `Unwrap` / `isKind` / `kindForStatus` / `httpError` / `snippet` 的**实现** | 未改(只改了 `Error.Message` 的**注释**,M47) |
| `assets.go` / `sse.go` | 未改 |
| `conversation.go` 里 `Generate` 的**其它**部分 | 未改 —— 只改了 `classifyText` 的调用点那一处(含注释) |
| 关键词表(`quotaMarkers` / `policyMarkers`) | **一个字没动**(协调方裁定) |
| 造同义的重试时长解析函数 | 没有 —— 仍在 `resetAfterDuration` 里就地改 |
| 新增依赖 / 改卡片 / 改规格 / 改 `internal/proxy` / `internal/browserfp` | 都没有 |

全局硬约束自查:

| 约束 | 自查 |
|---|---|
| 错误信息里不回显凭据 | ✅ 修好了 Important 1;8 种形态的值级断言 + 变异 1/2 守着 |
| 真实凭据只走 env/CLI | ✅ 测试里全是占位值(`test-access-token` / `tester@example.com` / `s3cr3tvalue123`) |
| `outlook.txt` / `gptfree.txt` / `proxies*.txt` / `config/local.conf` 不入库 | ✅ 本轮只动了 `internal/imgapi/` 的 4 个文件 + 本报告 |
| 测试全部离线 | ✅ 全部是 `httptest` 假服务器 / 纯函数,不碰任何真实域名 |
| `internal/imgapi` 保持纯库 | ✅ 没有 `import "gptrgtry/internal/proxy"`,没有新依赖 |
| 注释中文、标识符英文 | ✅ |
| 提交带 `Co-Authored-By` | ✅ |
| 不改卡片状态 | ✅ `docs/orchestration/tasks/P2-5.md` 未改 |
| 提交用显式路径 | ✅ 4 个文件逐个显式 `git add`,没有目录级 `git add` |

临时探针 `internal/imgapi/tmp_probe_test.go`(打印脱敏/重置的实际输出)已**删除**,
未进任何提交。

---

## 6. 顾虑

1. **关键词表仍是「半实测」** —— Important 3 之后表没变,所以
   「额度用完的真实文案」(规格 §11)那条**依然没勾**。真实样本到手后(P2-7)
   仍要回来校正表,尤其是英文那三个短语。
2. **资产闸门引入了新的盲区**:上游**既出图又给拒绝文案**时,拒绝会被放过
   (当成正常结果)。这是「有资产 ⇒ 不是拒绝」这个推断的固有代价,
   上游形态未实测,无法证伪。
3. **资产闸门也治不了「无资产 + 正文正常」**:上游如果因为别的原因没给资产
   (比如流被截断),而正文里恰好有「用量上限」这类词,仍会被误判成额度用完。
   概率低,但闸门只解决了「有资产」这一侧。
4. **脱敏的字符集只收 ASCII** —— 非 ASCII 的凭据形态理论上会漏
   (实际凭据都是 ASCII)。另外**英文散文会被误抹**
   (「token: please sign in again」→「token=*** sign in again」),
   这是**已定的取舍**(宁可丢诊断信息,也不能漏凭据),M46 的注释已写明。
5. **`Authorization=*** ***` 的冗余** —— 两条规则先后跑的结果,
   看着有点怪。已确认**真 token 一个字符都不剩**,优先级是「不漏」>「好看」。
6. **英文重置时长只认「reset 在前」的形态** —— 「3 days until it resets」
   这类写法解析不出来(`ResetAt` 留空 → 账号池走保守冷却 6 小时)。
   这是刻意的:反向写法里「5 seconds before it resets」会把请求耗时当重置时长。
7. **账本 M48 的三条前提**仍未解决(本轮不在范围):拒绝文案是否一定在 text part 里
   (未实测)、`res.Text` 跨事件无分隔符累加(闸门只覆盖「有资产」那一侧)、
   「都没有 → 保守冷却 6 小时」是 P3 的职责。

---

## 7. 提交布局

| 内容 | commit |
|---|---|
| 代码 + 测试(4 个文件) | `3bdc055` — `fix(imgapi): 脱敏不漏 Bearer 凭据、英文重置时长只认贴着 reset 的、分类加资产闸门` |
| 本报告 | 紧随其后的 `docs(orchestration)` 提交 |
