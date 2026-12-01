# P2-5 · 实现报告 —— 错误分类(正文文案与重试时间)

- 卡片：`docs/orchestration/tasks/P2-5.md`
- 分支：`feature+p2-imgapi-fingerprint-templates`
- 状态：**DONE**
- 日期：2026-12-01
- 代码提交：`85a1fb0` — `feat(imgapi): 错误分类 —— 额度用完排在策略拒绝之前,429/401/403 各自归类`
- 本报告：随本卡片的第二个提交入库(`docs(orchestration): P2-5 报告 —— 正文文案分类与变异自证`)

---

## 0. 一句话总结

把 `internal/imgapi/errors.go` 里的 `classifyText` 桩换成了完整实现:
**额度用尽**排在**内容策略拒绝**前面判定(按规则优先级,不按 part 先后),
关键词表用成句短语、只放规格 §3.4 引用的 magpie 观察词,解析不出重置时长时
`ResetAt` 留空(绝不设成 now),错误文本先脱敏再截断。
新增 `internal/imgapi/errors_test.go`(18 个测试函数),
做了 **5 处变异自证**,每一处都确认**变红**、还原后**变绿**。

`internal/imgapi` 保持纯库:没有引入 `internal/proxy`,没有新增依赖,
没有动 `retry.go` / `sse.go` / `assets.go` / `conversation.go`。

---

## 1. 交付物

| 文件 | 动作 | 规模 |
|---|---|---|
| `internal/imgapi/errors.go` | 改 | +179 / -2 |
| `internal/imgapi/errors_test.go` | 新建 | +316 |

```
$ git show --stat HEAD | tail -5
    Co-Authored-By: Claude Code <noreply@anthropic.com>

 internal/imgapi/errors.go      | 181 ++++++++++++++++++++++++++++++++++++++++++-
 internal/imgapi/errors_test.go | 316 +++++++++++++++++++++++++++++++++++++++++
 2 files changed, 495 insertions(+), 2 deletions(-)
```

只 `git add` 了这两个显式路径(没用目录级 `git add internal/imgapi`)。

---

## 2. 行尾 / CRLF(开头那条必读)

进场先核了 `core.autocrlf=true` 的影响:

```
$ git ls-files --eol internal/imgapi/errors.go internal/imgapi/errors_test.go
i/lf    w/lf    attr/                  internal/imgapi/errors.go
i/lf    w/lf    attr/                  internal/imgapi/errors_test.go
```

**这个 worktree 里工作区本来就是 LF**(`w/lf`),不是 `w/crlf` —— 所以
`gofmt -l` 不会把这两个文件列出来,也不存在行尾噪声。
**全程没有跑过 `gofmt -w`**;所有编辑都用 `Edit` / 写文件工具写成 LF。

diff 的规模(`+179 / -2`)也能反证没有整文件行尾改动:真发生 CRLF↔LF 抖动的话
会是几千行噪声。

**格式验收按卡片指定的方式从 index 读**(不带 autocrlf 转换):

```
$ git show :internal/imgapi/errors.go | gofmt -d
(无输出 = 干净)
$ git show :internal/imgapi/errors_test.go | gofmt -d
(无输出 = 干净)
```

> 注:提交时 git 报了 `LF will be replaced by CRLF the next time Git touches it`
> —— 这是 autocrlf 的**物化**提示(index 仍是 LF),不影响提交内容。

---

## 3. 实现:每一处「怎么实现的」

### 3.1 关键词表 —— `quotaMarkers` / `policyMarkers`

**怎么实现的**:两张包级 `[]string`,内容**逐字采用卡片给定的那两张表**
(卡片已经把协调方的三条裁定校准过了,不再自行增删 —— 卡片明确要求
「不要因为万一还有别的说法就往表里堆泛化短语,那正是 magpie 踩过的坑」)。

```go
var quotaMarkers = []string{
	"图像生成请求上限", "图像生成上限", "图片生成请求上限", "图片生成上限",
	"用量上限", "额度已用完", "额度用完", "额度已耗尽",
	"image generation limit", "reached your image", "image generations left",
}

var policyMarkers = []string{
	"内容政策", "防护限制", "违反",
	"moderation", "content policy", "safety system", "不能帮助", "无法帮助",
}
```

**为什么是成句短语而不是裸词**:`collectText` 是**无分隔符**拼接的
(`internal/imgapi/sse.go`,协调方裁定 1,本卡**没有改**它),
「额度」+「没问题」会拼成「额度没问题」—— 裸词在这种拼接下必然造出假相邻。
所以表里只放短语。

**关于「违反」**:它是规格 §3.4 直接引用的 magpie 观察词(不是本卡自己加的裸词),
保留。测试里给它开了一个显式口子(见 §4.4)。

**文案形态未实测**:代码注释里写明了

> ⚠️ **文案形态未实测**,以规格 §3.4 引用的 magpie 观察为准;真实样本见 P2-7。

### 3.2 `classifyText` —— 判定顺序

**怎么实现的**:空文本直接返回 `nil`;小写化之后**先查额度表、再查策略表**,
命中即返回带 `Kind` 的 `*Error`。

**为什么额度排前面**(协调方裁定 2、规格 §3.4):magpie 踩过这个坑 ——
笼统文案会把额度耗尽误判成策略拒绝,后果是「额度耗尽的号被当成策略拒绝,
不换号,于是同一个号被反复拉起来再失败」。

**为什么不按 part 先后**(协调方裁定 3):判定按**规则优先级**
(整段文本查额度表 → 整段文本查策略表),**绝不**按「先匹配谁」。
无分隔符拼接下两个片段可能凑出任意相邻关系,靠位置判定就会在
`ErrQuotaExhausted` 与 `ErrContentPolicy` 之间随机翻转。
(P2-4 修复轮 1 把 `walk` 的 map 遍历改成按 key 排序,顺序已经是确定的 ——
但**确定**不等于**正确**:确定只消除了随机性,没消除「位置」这个错误依据。)

**`ResetAt` 的兜底**:解析不出重置时长时**留空**,绝不设成 `now` ——
设成 now 等于告诉账号池「额度现在就好了」,会把这个号立刻拉起来再失败一次。

### 3.3 `containsAny`

**怎么实现的**:卡片给定的小工具函数,逐字采用。

```go
func containsAny(low string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(low, strings.ToLower(m)) {
			return true
		}
	}
	return false
}
```

### 3.4 `resetAfterDuration` —— 重置时长解析

**怎么实现的**:两条路径,都不影响错误分类(解析不出来只是 `ResetAt` 留空)。

```go
var resetAfterRe = regexp.MustCompile(`(\d+)\s*(天|周|小时|分钟|秒钟|秒)\s*(?:之后|后|以内|内)?\s*重置`)
var resetAfterEnRe = regexp.MustCompile(`(\d+)\s*(hours?|minutes?|days?|seconds?)`)
```

- **中文**:`N 单位 (之后|后|以内|内) 重置`。
  ⚠️「重置」两个字是**必须**的 —— 少了它,「处理这个请求用了 5 秒」会被当成重置时长。
- **英文**:正文里出现过 `reset` 才认时长(否则「the request took 5 seconds」会被误读)。
  ⚠️ 英文文案形态**未实测**,注释里写明了「宁可多给一个时长,也不要漏掉」——
  漏掉的代价是 `ResetAt` 留空,账号池会立刻把这个号再拉起来。

单位换算抽成了 `unitDuration`(天=24h、周=7d、小时、分钟、秒;英文单数形态同表)。

### 3.5 脱敏 —— `redactSecrets`(卡片没点名,但卡片要求「确认那 300 rune 里不含凭据」)

**怎么实现的**:卡片在「不要动的东西」那段里留了一句提醒:

> 但要确认那 300 rune 里**不含凭据**(上游的拒绝文案里不会有 token,
> 但如果将来出现含 token 的正文,截断并不等于脱敏)。

**截断确实不等于脱敏** —— `Error.Message` 是**上游可控的正文**,
万一上游把 token/cookie/邮箱回显进来,原样进错误文本就等于把它抄进了账号池日志。
所以加了一层只认「像凭据」形态的脱敏(散文照留,排查还得看得见原文):

| 正则 | 认什么 |
|---|---|
| `labelledSecretRe` | 带标签的凭据:`token=xxx` / `cookie: xxx` / `api-key=xxx` …值只收 ASCII 凭据字符集且长度 ≥ 6,所以散文里的「token: 建议重新登录」不会被误抹 |
| `bearerSecretRe` | `Bearer xxx`(不带冒号的形态) |
| `jwtRe` | JWT(`eyJ….….…`,上游 access token 就是这种形态) |
| `emailRe` | 邮箱 |

顺序:**先脱敏,再截断**(反过来会出现「凭据被劈在 300 rune 边界上」的情况)。

> 这条是本卡唯一一处卡片没逐字指定的实现选择,所以在 §5 里单列成偏差。

### 3.6 没动的东西(逐条核对)

| 卡片点名不许动 | 现状 |
|---|---|
| `internal/imgapi/retry.go` 整个文件 | 未改(`git show --stat` 里没有它) |
| `errors.go` 的 `Error` / `Error.Error()` / `Unwrap` / `isKind` / `kindForStatus` / `httpError` / `snippet` | 未改(diff 里 `-2` 行只是 import 块加了两行 + 原桩函数被替换) |
| `assets.go` 的 `safeTransportError` / `safeErr` / `transportErrText` / `redactURL` | 未改 |
| `sse.go` 的 `collectText` / `walk` / `dedupeAssets` | 未改(「不分隔符拼接」的裁定靠**不改**来落实) |
| `conversation.go` 的 `Generate` 调用链 | 未改(`classifyText(res.Text)` 本来就在正确的位置) |
| `retryAfterFromBody` / `parseRetryAfterBody` | 没有再造同义函数;`classifyText` 完全不碰重试时长解析那条链路 |
| `httpError` 的签名 | 未改,仍是 `httpError(path string, status int, header http.Header, raw []byte) error` |

`internal/imgapi` 仍然**纯库**:没有 `import "gptrgtry/internal/proxy"`,没有新增依赖。

---

## 4. 测试:每一处「测试怎么写的」

新建 `internal/imgapi/errors_test.go`(18 个测试函数,全部离线、全部用占位值,
不碰任何真实域名)。按卡片 Step 1 给的那 6 个函数**全部保留并通过**,另加 12 个。

### 4.1 卡片要求的用例(逐条)

| 用例 | 断言 |
|---|---|
| `TestClassifyText_QuotaBeforePolicy` | 判成 `ErrQuotaExhausted`;`ResetAt` 非零;`resetAfterDuration` == 3h |
| `TestClassifyText_ContentPolicy` | 判成 `ErrContentPolicy` |
| `TestClassifyText_GenericIsNotClassified` | 「暂时不能生成这张图片」→ `nil` |
| `TestClassifyText_Empty` | `""` → `nil` |
| `TestClassifyText_EnglishQuota` | 英文额度文案 → `ErrQuotaExhausted` |
| `TestKindForStatus` | 401/403/429 各归各类 |
| `TestError_Unwrap` | `errors.Is` 认得出;错误文本含「限流」 |

### 4.2 补的用例(每条对应一个设计决定)

| 用例 | 守的是什么 |
|---|---|
| `TestClassifyText_PureQuota` | 纯额度文案(不含策略词)也要判成额度;`ResetAt` ≈ now+3h(容 1 分钟) |
| `TestClassifyText_EnglishPolicy` | 英文策略文案也认 |
| `TestClassifyText_NormalTextIsNotClassified` | 正常正文不能被误判 |
| `TestClassifyText_Empty` | 纯空白(`"   \n\t "`)也是 `nil` |
| `TestClassifyText_SplitKeywordAcrossParts` | 拆开的关键词要能命中(「图像生成请求上」+「限已达到」→ 额度)—— 落实裁定 1 |
| `TestClassifyText_NoFalseHitFromConcatenation` | 「额度」+「没问题」**不能**命中 —— 落实「表里只放成句短语」 |
| `TestClassifyText_NoResetAtWhenDurationMissing` | 解析不出时长时 `ResetAt` 留空(不是 now) |
| `TestResetAfterDuration` | 单位换算表(天/周/小时/分钟/秒、中英文)+ 「没有『重置』就不算重置时长」 |
| `TestClassifyText_MessageIsTruncated` | 错误文本截断到 300 rune |
| `TestClassifyText_MessageRedactsCredentials` | 错误文本与 `err.Error()` 里都没有 token / JWT / 邮箱 |
| `TestMarkers_ArePhrasesNotBareWords` | 表里不许出现裸词、不许出现笼统短语(额度表与策略表都查) |
| `TestContainsAny` | `containsAny` 本身(命中/不命中/空串) |

### 4.3 「判定顺序」这条怎么测才不是恒真用例

**卡片给的示例文案**是:

```go
msg := "图像生成请求上限已达到,你的额度将在 3 小时后重置。"
```

⚠️ **这条文案里没有任何策略标记** —— 把额度表与策略表的对调后,结果**不变**
(还是额度用完),也就是说卡片 Step 4.5 要求的变异 1 在这条数据上**根本不会变红**。
这是典型的「恒真用例」。

所以本卡把 `TestClassifyText_QuotaBeforePolicy` 的文案改成**同时含额度标记与
策略标记**的一条:

```go
msg := "图像生成请求上限已达到,你的额度将在 3 小时后重置,这次请求也违反了内容政策。"
```

- 额度标记命中:「图像生成请求上限」
- 策略标记命中:「违反」「内容政策」
- 重置时长:「3 小时后重置」→ 3h

这样**判定顺序对调 → 必然变红**(见 §7 变异 1),而「纯额度文案」的正确性由
`TestClassifyText_PureQuota` 单独守。卡片给的原文案本身仍然被
`TestClassifyText_PureQuota` 覆盖,没有丢覆盖。

### 4.4 「裸词」这条怎么测

`TestMarkers_ArePhrasesNotBareWords` 的判据是「2 rune 以内 = 裸词」,
但 `违反` 恰好是 2 rune —— 它是规格 §3.4 直接引用的 magpie 观察词。
所以测试里给它一个**显式开口子**,并在测试里写明理由:

```go
// 「违反」是规格 §3.4 直接引用的 magpie 观察词(不是本卡自己加的裸词),
// 所以给它开个口子;其余一律不许是 2 字以内的裸词。
allow := map[string]bool{"违反": true}
```

同时还查「笼统短语」黑名单:额度表与策略表都不许出现
「不能生成」「无法生成」「生成失败」「出错了」。

---

## 5. 与卡片的偏差(卡片写 A,实际做成 B)

1. **`TestClassifyText_QuotaBeforePolicy` 的文案改了**(加了策略标记)。
   理由见 §4.3:卡片原数据下,变异 1 不会变红(恒真用例)。
   卡片原文案由 `TestClassifyText_PureQuota` 继续覆盖。
2. **加了 `redactSecrets`**(卡片没逐字指定,但要求「确认那 300 rune 里不含凭据」)。
   理由见 §3.5。影响面只有 `classifyText` 造的 `Error.Message`;`httpError`
   的 `Message`(P2-3 归档)未动。
3. **重置时长解析扩了**:加了「周」「之后/以内/内」「秒钟」等形态,以及**英文形态**
   (`resets in 3 hours`)。卡片只给了中文最小形态。
   英文形态**未实测**,注释里已标注;放宽的代价是可能把非重置时长误读,
   收紧的代价是漏掉真实重置时刻(账号池会立刻重试同一个号)—— 选了后者。
4. **多了一条 `unitDuration` 辅助函数**(卡片把 switch 写在 `resetAfterDuration` 里)。
   中文与英文单位表共用一份,免得两处各写一遍。
5. **`resetAfterRe` 要求「重置」二字必须出现**(卡片的正则同样要求「后重置」,
   方向一致;但卡片没写「为什么」,这里补了理由并补了对应的负例测试)。

---

## 6. 验收命令的真实输出(完整,未删减)

```
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.454s
```

```
$ go vet ./...
(无输出 = 通过)
```

```
$ go build ./...
(无输出 = 通过)
```

```
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.313s
ok  	gptrgtry/internal/auth	0.244s
ok  	gptrgtry/internal/browserfp	0.495s
ok  	gptrgtry/internal/fingerprint	0.510s
ok  	gptrgtry/internal/httpclient	0.746s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.384s
ok  	gptrgtry/internal/mailbox	1.592s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.519s
ok  	gptrgtry/internal/prooftoken	0.729s
ok  	gptrgtry/internal/proxy	0.212s
ok  	gptrgtry/internal/register	0.282s
ok  	gptrgtry/internal/sentinel	0.330s
ok  	gptrgtry/internal/so	0.542s
ok  	gptrgtry/internal/totp	0.535s
ok  	gptrgtry/internal/turnstile	0.930s
ok  	gptrgtry/internal/util	0.676s
```

新测试逐个的名字(`-v`):

```
$ go test ./internal/imgapi/ -count=1 -v -run 'TestClassify|TestResetAfter|TestContainsAny|TestKindForStatus|TestError_Unwrap|TestMarkers'
=== RUN   TestClassifyText_QuotaBeforePolicy
--- PASS: TestClassifyText_QuotaBeforePolicy (0.00s)
=== RUN   TestClassifyText_PureQuota
--- PASS: TestClassifyText_PureQuota (0.00s)
=== RUN   TestClassifyText_ContentPolicy
--- PASS: TestClassifyText_ContentPolicy (0.00s)
=== RUN   TestClassifyText_EnglishPolicy
--- PASS: TestClassifyText_EnglishPolicy (0.00s)
=== RUN   TestClassifyText_GenericIsNotClassified
--- PASS: TestClassifyText_GenericIsNotClassified (0.00s)
=== RUN   TestClassifyText_NormalTextIsNotClassified
--- PASS: TestClassifyText_NormalTextIsNotClassified (0.00s)
=== RUN   TestClassifyText_Empty
--- PASS: TestClassifyText_Empty (0.00s)
=== RUN   TestClassifyText_EnglishQuota
--- PASS: TestClassifyText_EnglishQuota (0.00s)
=== RUN   TestClassifyText_SplitKeywordAcrossParts
--- PASS: TestClassifyText_SplitKeywordAcrossParts (0.00s)
=== RUN   TestClassifyText_NoFalseHitFromConcatenation
--- PASS: TestClassifyText_NoFalseHitFromConcatenation (0.00s)
=== RUN   TestClassifyText_NoResetAtWhenDurationMissing
--- PASS: TestClassifyText_NoResetAtWhenDurationMissing (0.00s)
=== RUN   TestResetAfterDuration
--- PASS: TestResetAfterDuration (0.00s)
=== RUN   TestClassifyText_MessageIsTruncated
--- PASS: TestClassifyText_MessageIsTruncated (0.00s)
=== RUN   TestClassifyText_MessageRedactsCredentials
--- PASS: TestClassifyText_MessageRedactsCredentials (0.00s)
=== RUN   TestMarkers_ArePhrasesNotBareWords
--- PASS: TestMarkers_ArePhrasesNotBareWords (0.00s)
=== RUN   TestContainsAny
--- PASS: TestContainsAny (0.00s)
=== RUN   TestKindForStatus
--- PASS: TestKindForStatus (0.00s)
=== RUN   TestError_Unwrap
--- PASS: TestError_Unwrap (0.00s)
PASS
ok  	gptrgtry/internal/imgapi	0.209s
```

格式:

```
$ git show :internal/imgapi/errors.go | gofmt -d
(无输出)
$ git show :internal/imgapi/errors_test.go | gofmt -d
(无输出)
```

**两条都无输出 = index 干净。**

---

## 7. 变异自证(真实输出)

方法:改坏 → 跑测试 → 贴输出 → 还原(`git diff` 为空 = 逐字节还原)→ 确认变绿。
共 **5 处**,其中卡片 Step 4.5 点名的 3 处(判定顺序 / 正则 / 关键词表)全部在内,
另加 2 处(桩化 `classifyText`、撤掉脱敏)。

### 变异 1 · 把额度表与策略表的**判定顺序对调**(先查策略再查额度)—— **变红 ✅**

```
$ go test ./internal/imgapi/ -count=1 -run 'TestClassifyText_QuotaBeforePolicy' -v
=== RUN   TestClassifyText_QuotaBeforePolicy
    errors_test.go:30: 判成了 imgapi: 内容策略拒绝: 图像生成请求上限已达到,你的额度将在 3 小时后重置,这次请求也违反了内容政策。,想要额度用完
    errors_test.go:38: ResetAt 没解析出来
--- FAIL: TestClassifyText_QuotaBeforePolicy (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.223s
FAIL
exit=1
```

> 这一条守的正是 magpie 踩过的坑,也是规格 §3.4 点名的最坏误判。
> ⚠️ 注意:卡片示例文案(纯额度)在这个变异下**不会变红** —— 详见 §4.3,
> 本卡把文案改成「额度标记 + 策略标记」齐备的一条,变异才真正咬得住。

### 变异 2 · 把 `resetAfterDuration` 的正则改坏(去掉「后重置」那段)—— **变红 ✅**

```
$ go test ./internal/imgapi/ -count=1 -run 'TestResetAfter|TestClassifyText_QuotaBeforePolicy|TestClassifyText_NoResetAt' -v
=== RUN   TestClassifyText_QuotaBeforePolicy
--- PASS: TestClassifyText_QuotaBeforePolicy (0.00s)
=== RUN   TestClassifyText_NoResetAtWhenDurationMissing
--- PASS: TestClassifyText_NoResetAtWhenDurationMissing (0.00s)
=== RUN   TestResetAfterDuration
    errors_test.go:197: resetAfterDuration("处理这个请求用了 5 秒")=5s,想要 0s
--- FAIL: TestResetAfterDuration (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.221s
FAIL
exit=1
```

> 变红的是 `TestResetAfterDuration` 里「没有『重置』两个字就不算重置时长」那条负例 ——
> 正则被改坏后,「处理这个请求用了 5 秒」也会被当成重置时长。
> (`QuotaBeforePolicy` 仍绿:「3 小时」这部分在坏掉的正则里照样能匹配,
> 所以光靠「3 小时后重置」这一条断言是**咬不住**这个变异的 —— 负例才是关键。)

### 变异 3 · 把 `quotaMarkers` 的关键短语改错 —— **变红 ✅**

(`"图像生成请求上限"` → `"图像生成请求上界限"`)

```
$ go test ./internal/imgapi/ -count=1 -run 'TestClassify' -v
=== RUN   TestClassifyText_QuotaBeforePolicy
    errors_test.go:30: 判成了 imgapi: 内容策略拒绝: 图像生成请求上限已达到,你的额度将在 3 小时后重置,这次请求也违反了内容政策。,想要额度用完
    errors_test.go:38: ResetAt 没解析出来
--- FAIL: TestClassifyText_QuotaBeforePolicy (0.00s)
=== RUN   TestClassifyText_PureQuota
    errors_test.go:50: 应该识别出额度用完
--- FAIL: TestClassifyText_PureQuota (0.00s)
=== RUN   TestClassifyText_ContentPolicy
--- PASS: TestClassifyText_ContentPolicy (0.00s)
=== RUN   TestClassifyText_EnglishPolicy
--- PASS: TestClassifyText_EnglishPolicy (0.00s)
=== RUN   TestClassifyText_GenericIsNotClassified
--- PASS: TestClassifyText_GenericIsNotClassified (0.00s)
=== RUN   TestClassifyText_NormalTextIsNotClassified
--- PASS: TestClassifyText_NormalTextIsNotClassified (0.00s)
=== RUN   TestClassifyText_Empty
--- PASS: TestClassifyText_Empty (0.00s)
=== RUN   TestClassifyText_EnglishQuota
--- PASS: TestClassifyText_EnglishQuota (0.00s)
=== RUN   TestClassifyText_SplitKeywordAcrossParts
    errors_test.go:136: 拆开的关键词应该能命中
--- FAIL: TestClassifyText_SplitKeywordAcrossParts (0.00s)
=== RUN   TestClassifyText_NoFalseHitFromConcatenation
--- PASS: TestClassifyText_NoFalseHitFromConcatenation (0.00s)
=== RUN   TestClassifyText_NoResetAtWhenDurationMissing
    errors_test.go:160: 应该识别出额度用完
--- FAIL: TestClassifyText_NoResetAtWhenDurationMissing (0.00s)
=== RUN   TestClassifyText_MessageIsTruncated
    errors_test.go:208: 错误类型不对:<nil>
--- FAIL: TestClassifyText_MessageIsTruncated (0.00s)
=== RUN   TestClassifyText_MessageRedactsCredentials
    errors_test.go:225: 应该识别出额度用完
--- FAIL: TestClassifyText_MessageRedactsCredentials (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.232s
FAIL
exit=1
```

### 变异 4(自加)· 把 `classifyText` 桩化(恒不分类)—— **变红 ✅**

对应卡片 Step 2 的期望(「`classifyText` 还是桩 → FAIL」)。

```
$ go test ./internal/imgapi/ -count=1 -run 'TestClassify' -v
=== RUN   TestClassifyText_QuotaBeforePolicy
    errors_test.go:27: 应该识别出额度用完
--- FAIL: TestClassifyText_QuotaBeforePolicy (0.00s)
=== RUN   TestClassifyText_PureQuota
    errors_test.go:50: 应该识别出额度用完
--- FAIL: TestClassifyText_PureQuota (0.00s)
=== RUN   TestClassifyText_ContentPolicy
    errors_test.go:74: 应该识别出策略拒绝
--- FAIL: TestClassifyText_ContentPolicy (0.00s)
=== RUN   TestClassifyText_EnglishPolicy
    errors_test.go:86: 应该识别出策略拒绝
--- FAIL: TestClassifyText_EnglishPolicy (0.00s)
=== RUN   TestClassifyText_GenericIsNotClassified
--- PASS: TestClassifyText_GenericIsNotClassified (0.00s)
=== RUN   TestClassifyText_NormalTextIsNotClassified
--- PASS: TestClassifyText_NormalTextIsNotClassified (0.00s)
=== RUN   TestClassifyText_Empty
--- PASS: TestClassifyText_Empty (0.00s)
=== RUN   TestClassifyText_EnglishQuota
    errors_test.go:120: 应该识别出额度用完
--- FAIL: TestClassifyText_EnglishQuota (0.00s)
=== RUN   TestClassifyText_SplitKeywordAcrossParts
    errors_test.go:136: 拆开的关键词应该能命中
--- FAIL: TestClassifyText_SplitKeywordAcrossParts (0.00s)
=== RUN   TestClassifyText_NoFalseHitFromConcatenation
--- PASS: TestClassifyText_NoFalseHitFromConcatenation (0.00s)
=== RUN   TestClassifyText_NoResetAtWhenDurationMissing
    errors_test.go:160: 应该识别出额度用完
--- FAIL: TestClassifyText_NoResetAtWhenDurationMissing (0.00s)
=== RUN   TestClassifyText_MessageIsTruncated
    errors_test.go:208: 错误类型不对:<nil>
--- FAIL: TestClassifyText_MessageIsTruncated (0.00s)
=== RUN   TestClassifyText_MessageRedactsCredentials
    errors_test.go:225: 应该识别出额度用完
--- FAIL: TestClassifyText_MessageRedactsCredentials (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.207s
FAIL
exit=1
```

> 9 个分类用例变红;3 个「不该分类」的负例仍绿(它们本来就该绿)。

### 变异 5(自加)· 撤掉 `redactSecrets` —— **变红 ✅**

```
$ go test ./internal/imgapi/ -count=1 -run 'TestClassifyText_MessageRedactsCredentials' -v
=== RUN   TestClassifyText_MessageRedactsCredentials
    errors_test.go:238: 错误文本里带出了凭据 "test-access-token-0123456789":图像生成请求上限已达到。token=test-access-token-0123456789 不能用了,会话 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz 不能用了,邮箱 tester@example.com。
    errors_test.go:241: err.Error() 里带出了凭据 "test-access-token-0123456789":imgapi: 生图额度用完: 图像生成请求上限已达到。token=test-access-token-0123456789 不能用了,会话 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz 不能用了,邮箱 tester@example.com。
    errors_test.go:238: 错误文本里带出了凭据 "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz":图像生成请求上限已达到。token=test-access-token-0123456789 不能用了,会话 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz 不能用了,邮箱 tester@example.com。
    errors_test.go:241: err.Error() 里带出了凭据 "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz":imgapi: 生图额度用完: 图像生成请求上限已达到。token=test-access-token-0123456789 不能用了,会话 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz 不能用了,邮箱 tester@example.com。
    errors_test.go:238: 错误文本里带出了凭据 "tester@example.com":图像生成请求上限已达到。token=test-access-token-0123456789 不能用了,会话 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz 不能用了,邮箱 tester@example.com。
    errors_test.go:241: err.Error() 里带出了凭据 "tester@example.com":imgapi: 生图额度用完: 图像生成请求上限已达到。token=test-access-token-0123456789 不能用了,会话 eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ0ZXN0In0.c2lnbmF0dXJlMTIz 不能用了,邮箱 tester@example.com。
--- FAIL: TestClassifyText_MessageRedactsCredentials (0.00s)
FAIL
FAIL	gptrgtry/internal/imgapi	0.222s
FAIL
exit=1
```

### 还原确认

每次变异后都还原(`cp` 一份 byte 级备份回去),确认工作区与提交**逐字节一致**:

```
$ git diff --stat
(无输出)
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.413s
```

---

## 8. 全局硬约束自查

| 约束 | 自查 |
|---|---|
| 错误信息里不回显凭据 | ✅ `Error.Message` 先过 `redactSecrets`;有断言 + 变异 5 守着 |
| 真实凭据只走 env/CLI | ✅ 本卡没有引入任何凭据;测试里全是 `test-access-token` / `tester@example.com` 这类占位值 |
| `outlook.txt` / `gptfree.txt` / `proxies*.txt` / `config/local.conf` 不入库 | ✅ 本卡只动了 `internal/imgapi/` 两个文件 + 本报告 |
| 测试全部离线 | ✅ 全部是纯函数测试,不发起任何网络请求,更不碰 `chatgpt.com` |
| 不实现短信验证码 / 不批量注册 / 不反复登录 | ✅ 本卡没碰这些 |
| `internal/imgapi` 保持纯库 | ✅ 没有 `import "gptrgtry/internal/proxy"` |
| 不新增依赖 | ✅ 只用了标准库 `regexp` / `strconv` |
| 注释与文档用中文、标识符用英文 | ✅ |
| 提交信息带 `Co-Authored-By` | ✅ |
| 不改卡片 frontmatter | ✅ `docs/orchestration/tasks/P2-5.md` 未改 |
| 只改 `errors.go` + 新建 `errors_test.go` | ✅ |
| 提交用显式路径 | ✅ `git add internal/imgapi/errors.go internal/imgapi/errors_test.go` |

---

## 9. 顾虑

1. **关键词表仍是「半实测」** —— 真实上游的额度文案**还没测到**
   (规格 §11 那条未勾)。当前表里的中文词来自规格 §3.4 引用的 magpie 观察,
   英文词(`image generation limit` / `reached your image` /
   `image generations left`)是**推测**的常见形态,**没有真实样本支撑**。
   真实样本到手后(见 P2-7)必须回来校正 —— 特别是英文表的三个短语,
   它们决定了英文额度文案能不能被认出来。
2. **英文重置时长形态未实测** —— `resets in 3 hours` 是按常见形态猜的,
   英文正文里只要出现过 `reset` 就认时长,可能把非重置时长误读成重置时长
   (误读的代价:多等一会儿;漏读的代价:号被立刻重试 —— 后者更糟,所以选了放宽)。
3. **`违反` 是个 2 字的裸词**,理论上仍可能被无关正文命中
   (比如正常回复里出现「违反」)。它是规格 §3.4 点名的 magpie 观察词,所以保留;
   如果 P2-7 的真实样本显示上游根本不用这个词,应该从表里删掉。
4. **`classifyText` 只在 `Generate` 的下载之前被调一次**
   (`internal/imgapi/conversation.go`)。上游如果把拒绝文案放在**别的字段**
   (而不是 SSE 的 text part),本卡的分类就看不见 —— 这一层的上游形态**未实测**。
5. **`redactSecrets` 是本卡自加的**(卡片只提示「要确认不含凭据」),
   它的正则可能**过度匹配**:散文里出现 `secret:` / `token:` 之类的标签 +
   6 位以上 ASCII 串,会被抹成 `***`。判断是「宁可少一点诊断信息,也不要把凭据写进日志」。
   若 P2-7 的样本显示上游文案里有这类形态,需要回头调窄。
6. **本卡没有覆盖 429 的 `Retry-After`** —— 那是 P2-3 已归档的实现
   (`internal/imgapi/retry.go`),本卡刻意没有重写、没有改名、没有造同义函数。
   「每类错误有建议重试时间」这个结果项,在 HTTP 错误链路上由 P2-3 满足,
   在正文文案链路上由本卡的 `ResetAt` 满足。

---

## 10. 提交布局

| 内容 | commit |
|---|---|
| 代码 + 测试 | `85a1fb0` — `feat(imgapi): 错误分类 —— 额度用完排在策略拒绝之前,429/401/403 各自归类` |
| 本报告 | 紧随其后的 `docs(orchestration)` 提交 |

代码与报告都在 `feature+p2-imgapi-fingerprint-templates` 分支上。
