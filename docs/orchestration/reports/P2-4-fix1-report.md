# P2-4 · 修复轮 1 报告 —— 3 条 Important + 3 条搭车 Minor

- 卡片：`docs/orchestration/tasks/P2-4.md`（修复轮 1 brief：`.superpowers/sdd/2026-12-01-p2-imgapi-and-fingerprint-templates/p2-4-fix1-brief.md`）
- 上一轮报告：`docs/orchestration/reports/P2-4-report.md`
- 分支：`feature+p2-imgapi-fingerprint-templates`
- 状态：**DONE_WITH_CONCERNS**
- 日期：2026-12-01

---

## 0. 一句话总结

3 条 Important 全部修完（estuary 签名不再泄进错误文本、token 链路的 4 个头有了断言、
凭据断言改成查实际值），3 条搭车 Minor 也修完（map 遍历序固定、资产去重、空白提示词拦掉），
并做了 **7 处变异自证**，每一处都确认**变红**、还原后**变绿**。

### 提交布局（并发竞态的说明）

| 内容 | commit |
|---|---|
| 代码 + 测试（本轮全部改动） | `e1f0221` — `fix(imgapi): 抹掉 transport 错误里的 estuary 签名,补 token 链路断言,固定 SSE 遍历序` |
| 本报告 | 见本文件最后一次提交（`docs: …`） |

> 为什么报告不在 `e1f0221` 里：写完报告后我 `git add` 了它，紧接着协调方在同一秒里
> 提交了 `docs/orchestration/{logs,loop-prompt}.md` —— 协调方的 `git add -A`
> 把**我已经 staged 的报告文件**一并带进了那个提交（并发竞态）。
> 报告因此先出现在协调方的提交里，随后又被我自己的提交补上最终版。
> **代码与报告都在本分支上**，没有丢东西。

---

## 1. CRLF / 行尾（开头那条必读）

进场时按 brief 警告核对过：

```
$ git ls-files --eol internal/imgapi/
i/lf    w/crlf  internal/imgapi/assets.go
i/lf    w/crlf  internal/imgapi/conversation.go
i/lf    w/crlf  internal/imgapi/sse.go
```

`i/lf` 才是真相 —— index 里的 blob 全是 LF、格式干净；`w/crlf` 是工作区的物化产物。

**处理方式**：**没有对这 3 个文件跑过 `gofmt -w`**。为了让 `Edit`/行编辑能安全地改它们，
进场第一件事是用 `sed -i 's/\r$//'` 把**工作区**这 3 个文件转成 LF ——
这不碰 index（`git diff` 为空、`git diff --cached` 为空，blob 逐字节相同），
只是让工作区与 index 的行尾一致，编辑时不会踩 CRLF。

每次 `git checkout --` 还原后（会把文件重新物化成 CRLF），都重新跑一遍同样的 `sed`，
并用 `git diff --stat`（空）+ `git ls-files --eol`（`w/lf`）确认还原到位。

**格式验收用 brief 指定的方式**（从 index 读，不带 autocrlf 转换）：

```
$ git show :internal/imgapi/assets.go | gofmt -d
$ git show :internal/imgapi/conversation.go | gofmt -d
$ git show :internal/imgapi/sse.go | gofmt -d
$ git show :internal/imgapi/assets_test.go | gofmt -d
$ git show :internal/imgapi/conversation_test.go | gofmt -d
$ git show :internal/imgapi/sse_test.go | gofmt -d
（全部无输出 = index 干净）
```

---

## 2. 必修 1 · 抹掉 transport 错误里的 estuary URL

### 问题

`assets.go` 第二跳把 `c.HTTP.Request` 的 err 直接 `%w` 进错误文本。
Go 的 http 客户端（fhttp 也是）返回的是 `*url.Error`，它的 `Error()` 形如：

```
Get "http://127.0.0.1:1/backend-api/estuary/content?id=file_x&sig=SUPERSECRET": dial tcp ...
```

整条 URL（含 `sig=`，上游签发的一次性下载签名 = 资产级 bearer capability）被带了出来。

### 修法

在 `assets.go` 里新增三样东西（**不 import `internal/proxy`** —— imgapi 保持纯库）：

- `safeTransportError(rawURL string, err error) error` —— 造一个「文本安全、语义不变」的错误包装。
- `safeErr` —— `Error()` 给出去的是抹掉地址后的文本；`Unwrap()` 交回原错误，
  所以 `errors.Is(err, context.Canceled)` 之类**仍然可用**（包一层不能把语义弄丢）。
- `transportErrText(rawURL string, err error) string` —— 核心：
  1. 参照 `internal/proxy/normalize.go` 的 `parseReason`：**只取 `*url.Error` 的内层理由
     (`ue.Err`) 与 `Op`**，不带地址；
  2. 双保险：把文本里出现的 URL（含整条 rawURL、以及任何带 scheme 的 URL）过一遍
     `redactURL` —— 抹掉 **query 与 userinfo**，保留 scheme/host/path。
- `redactURL(raw string) string` —— 抹 query / userinfo / fragment，保留 host 与 path。

> 为什么保留 host 与 path：排查时要看得见「连的是哪个主机、哪条路径」；
> 要看不见的只是 query 里的一次性签名和 userinfo 里的口令。
> 评审明确说了不接受「一律换成 `***`」那种把排查线索也毁掉的修法。

### 作用范围（brief 说「自行判断并在报告里说明」）

| 位置 | 处理 | 理由 |
|---|---|---|
| `assets.go` estuary 第二跳 | **已包 `safeTransportError`** | brief 点名必须修：URL 里有 `sig=` |
| `assets.go` `getJSON` 第一跳 | **已包 `safeTransportError`** | 同一包内的姊妹路径，统一处理更干净；URL 是 `BaseURL+path`，无 query，但资产 id 在 path 里，抹 query 的规则一样适用 |
| `conversation.go` `runConversation` | **已包 `safeTransportError`** | 同上，URL 是 `BaseURL+/backend-api/f/conversation`，无凭据 |
| `imgapi.go` 的 `postJSON` | **未改** | ① 属 P2-3 已归档实现，brief 明确「不要动」；② 它的 URL 是 `BaseURL+固定路径`，**不带任何凭据**（`p` / `proofofwork` / `turnstile` 都在**请求体**里，不在 URL 里） |

### 测试

`assets_test.go` 新增 `TestDownloadAsset_EstuaryTransportErrorRedactsSignature`：
假服务器让第一跳返回一个**连不上的** estuary 地址
（`http://127.0.0.1:1/backend-api/estuary/content?id=file_x&sig=SUPERSECRET`），
断言三件事：

1. 错误文本**不含** `SUPERSECRET`；
2. 错误文本**不含**完整的 `download_url`；
3. 错误文本**仍然含**诊断信息（`dial tcp` 或 `connect`）。

修复后的实际文本（测试里 `t.Logf` 打出来的）：

```
imgapi: fetch estuary: Get dial tcp 127.0.0.1:1: connectex: No connection could be made because the target machine actively refused it.
```

签名没了、完整 URL 没了，host 与 `dial tcp` / `connectex` 都还在。

---

## 3. 必修 2 · 给 token 链路的头补断言

### 修法

`conversation_test.go`：

- `TestGenerate_EndToEnd` 里抓 `f/conversation` 的请求头，断言
  - `X-Conduit-Token` == `"conduit-abc"`（= `f/conversation/prepare` 返回的 `conduit_token`）
  - `OpenAI-Sentinel-Chat-Requirements-Token` == `"crt"`（= `finalize` 返回的 token）
- 新增 `TestGenerate_SendsProofAndTurnstileTokens`：让上游**要求** PoW 与 turnstile，
  于是 `ch.ProofToken` / `ch.TurnstileToken` 非空，那两个 `h.Set` 才会触发；
  断言 finalize 请求体里带上了 `proofofwork` 与 `turnstile`，
  且 `OpenAI-Sentinel-Proof-Token` / `OpenAI-Sentinel-Turnstile-Token`
  两个头的值与 finalize 请求体里的一致。

### 夹具怎么造的（turnstile 是重点）

**PoW**：`prepare` 响应里 `"proofofwork":{"required":true,"seed":"seed-under-test","difficulty":"f"}`。
`difficulty` 取 `"f"` —— 求解器比的是 `hash[:1] <= difficulty`，而哈希是 8 位小写十六进制，
首字符必 ≤ `"f"`，所以**第一次迭代就命中**，又快又确定（不会随机跑满 50 万次上限）。

**turnstile**：`dx` 是「明文队列与 requirements token 异或后再 base64」的东西，
而 requirements token（请求体里的 `p`）**每次调用都不一样**（`GenerateRequirementsToken` 里有随机数），
所以夹具没法预先写死 `dx` —— 只能在**收到 prepare 请求之后现造**：

```go
// 在 prepare 的 handler 里:
var req map[string]string
_ = json.NewDecoder(r.Body).Decode(&req)
dx := craftTurnstileDX(req["p"], turnstileQueue)
```

`craftTurnstileDX` 是 `internal/turnstile` 解码方向的反向（解码是
base64 → latin1 字节 → 与 requirements 异或；编码反过来），用 `base64` + 一个
latin1 取字节的小helper 就能写出来。**没有复制 turnstile 的私有函数，也没有改它。**

自造的队列是 `[[3,"hello"]]` —— opcode 3 是 VM 的成功出口，参数 `"hello"`，
所以产物是确定的 `base64("hello")` = `aGVsbG8=`。测试里对此做了精确断言：

```go
if want := base64.StdEncoding.EncodeToString([]byte("hello")); finalizeBody["turnstile"] != want {
```

### 耗时（brief 要求写清楚）

- 单次 `TestGenerate_SendsProofAndTurnstileTokens`：**约 1 ms**（`--- PASS: ... (0.00s)`）。
- 连跑 10 次：`go test ./internal/imgapi/ -count=10 -run 'TestGenerate_SendsProofAndTurnstileTokens'`
  → `ok  gptrgtry/internal/imgapi  0.258s`（含包级开销，单次仍是毫秒级）。

**turnstile 那条分支没有跳过**，是**真的被求解并断言了** —— 不需要协调方拍板。

---

## 4. 必修 3 · 恒真的凭据断言改成查实际值

### 修法

`assets_test.go` 的 `TestDownloadAsset_URLError`：

```go
// 查 token 的**实际值**。查 "Bearer" 这个字面量前缀是恒真的:
// 测试用的 token 是 "test-access-token",压根不含那三个字 ——
// 真的把 token 的值塞进错误文本,这条断言也不会响。
if strings.Contains(err.Error(), c.accessToken) {
	t.Errorf("错误信息里带出了 access token:%s", err.Error())
}
```

`sig=` 那条断言放在必修 1 的新测试里（同一个 `sig` 值），两条合起来守住了两类凭据。

### 顺带

`sse.go` / `conversation.go` 的改动没有引入新的凭据出口；
estuary 请求仍然只带 `User-Agent`（`TestDownloadAsset_TwoHops` 里的
「不带 `Origin` / `Sec-Fetch-Mode` / `Authorization`」三条断言继续守着）。

---

## 5. 搭车的 3 条 Minor

### M-1 · `walk` 遍历 map 按 key 排序

`sse.go` 的 `walk`：

```go
case map[string]any:
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		walk(t[k], fn)
	}
```

注释里写清了「为什么」：顺序一飘，P2-5 的 `classifyText` 若按「串里先匹配谁」判，
就会在 `ErrQuotaExhausted` 与 `ErrContentPolicy` 之间**随机翻转** ——
那正是规格 §3.4 点名的最坏误判。

**测试**（`sse_test.go`）：
- `TestParseSSE_TextOrderIsDeterministic`：同一事件里两个 text part，
  **跑 200 次**，每次都要等于 `"ALPHABRAVO"`（`"content"` < `"other"`，排序后 ALPHA 在前）。
- `TestParseSSE_AssetOrderIsDeterministic`：同样跑 200 次，断言资产顺序恒为 `file_a` 在前。

### M-2 · 资产指针去重

- `sse.go` 新增 `dedupeAssets(in []assetPointer) []assetPointer`（按 `Scheme + ID` 去重，保留首次出现的顺序），
  `collectAssets` 的返回值过一遍它。
- `conversation.go` 的 `Generate` 在汇总完所有事件的资产后再过一遍它 ——
  **跨事件**的重复（真实 SSE 有 26 个 `(no type)` 事件，重复回显完全可能）也挡住。

**测试**：
- `sse_test.go` `TestParseSSE_DedupesRepeatedAssetPointers`：一个事件里两个 map 指向同一个指针 → 只产出 1 个资产。
- `conversation_test.go` `TestGenerate_DedupesRepeatedAssetPointers`：SSE 两个事件回显同一个指针 →
  `res.Images` 长度为 1，**且资产定位端点只被打 1 次**（计数变量守的）。

### M-3 · 纯空白提示词也拦掉

`conversation.go`：`if opts.Prompt == ""` → `if strings.TrimSpace(opts.Prompt) == ""`。

**测试**：`TestGenerate_RejectsBlankPrompt` —— 提示词是 `"   \t\n "`，
断言**报错**且**一个字节都不打上游**（handler 里 `t.Error` 会让测试红）。

---

## 6. 变异自证（真实输出）

每一条都是：改坏 → 跑测试 → 贴输出 → `git checkout --` 还原 → 确认变绿。
**共 7 处**，其中 brief 点名要求的 3 处（删 `X-Conduit-Token` / 删
`OpenAI-Sentinel-Chat-Requirements-Token` / 注入 token 值）全部在内。

### 变异 1 · 删掉 `h.Set("X-Conduit-Token", conduit)` —— **变红 ✅**

```
$ sed -i '/h.Set("X-Conduit-Token", conduit)/d' internal/imgapi/conversation.go
$ grep -c "X-Conduit-Token" internal/imgapi/conversation.go
0
$ go test ./internal/imgapi/ -count=1 -run 'TestGenerate'
--- FAIL: TestGenerate_EndToEnd (0.01s)
    conversation_test.go:82: X-Conduit-Token="",想要 conduit-abc
FAIL
FAIL	gptrgtry/internal/imgapi	0.238s
FAIL
```

> 附注：评审报告里「删掉这一行 → 套件 GREEN」在本仓库**复现不出来** ——
> 删掉整行会让 `chatToken`/`conduit` 变成未使用变量，**编译就失败**：
>
> ```
> internal\imgapi\conversation.go:55:6: declared and not used: chatToken
> FAIL	gptrgtry/internal/imgapi [build failed]
> ```
>
> 也就是说评审那条变异多半是「删了但套件仍绿」—— 本轮把**头写错名字**也测了（见变异 2），
> 那种改法在旧测试下**确实是绿的**，现在会红。

### 变异 2 · 把 `OpenAI-Sentinel-Chat-Requirements-Token` **写错名字** —— **变红 ✅**

（brief 里点的失败场景是「删掉或写错名字」。删整行会编译失败，所以这里用「写错名字」，
它在旧测试下是**绿的** —— 正是要堵的那种回归。）

```
$ sed -i 's/h.Set("OpenAI-Sentinel-Chat-Requirements-Token", chatToken)/h.Set("OpenAI-Sentinel-Chat-Requirements", chatToken)/' internal/imgapi/conversation.go
$ go test ./internal/imgapi/ -count=1 -run 'TestGenerate'
--- FAIL: TestGenerate_EndToEnd (0.01s)
    conversation_test.go:85: OpenAI-Sentinel-Chat-Requirements-Token="",想要 crt
FAIL
FAIL	gptrgtry/internal/imgapi	0.236s
FAIL
```

### 变异 3 · 把 access token 的**值**注入错误文本 —— **变红 ✅**

（brief 指定的写法：`fmt.Errorf("%w [token=%s]", ..., c.accessToken)`）

```
$ sed -i 's|return Image{}, c.httpError(path, status, header, raw)|return Image{}, fmt.Errorf("%w [token=%s]", c.httpError(path, status, header, raw), c.accessToken)|' internal/imgapi/assets.go
$ go test ./internal/imgapi/ -count=1 -run 'TestDownloadAsset'
--- FAIL: TestDownloadAsset_URLError (0.00s)
    assets_test.go:127: 错误信息里带出了 access token:imgapi: 上游错误 (HTTP 404): /backend-api/files/file_x/download: {"detail":"not found"} [token=test-access-token]
FAIL
FAIL	gptrgtry/internal/imgapi	0.247s
FAIL
```

### 变异 4 · 撤掉 estuary 的地址抹除（把 `safeTransportError` 换回裸 `%w`）—— **变红 ✅**

这条直接复现了评审的 Important 1：

```
$ go test ./internal/imgapi/ -count=1 -run 'TestDownloadAsset_Estuary'
--- FAIL: TestDownloadAsset_EstuaryTransportErrorRedactsSignature (0.00s)
    assets_test.go:155: estuary transport 错误的文本:imgapi: fetch estuary: Get "http://127.0.0.1:1/backend-api/estuary/content?id=file_x&sig=SUPERSECRET": dial tcp 127.0.0.1:1: connectex: No connection could be made because the target machine actively refused it.
    assets_test.go:157: 错误文本里带出了 sig 的值:...
    assets_test.go:160: 错误文本里带出了完整的 download_url:...
FAIL
FAIL	gptrgtry/internal/imgapi	0.239s
FAIL
```

### 变异 5 · `walk` 改成逆序排序（模拟顺序不稳）—— **变红 ✅**

```
$ sed -i 's/\t\tsort.Strings(keys)/\t\tsort.Sort(sort.Reverse(sort.StringSlice(keys)))/' internal/imgapi/sse.go
$ go test ./internal/imgapi/ -count=1 -run 'TestParseSSE'
--- FAIL: TestParseSSE_TextOrderIsDeterministic (0.00s)
    sse_test.go:106: 第 0 次的文本="BRAVOALPHA",想要 "ALPHABRAVO"(顺序必须稳定)
--- FAIL: TestParseSSE_AssetOrderIsDeterministic (0.00s)
    sse_test.go:126: 第 0 次的资产顺序=[{Scheme:sediment ID:file_b} {Scheme:sediment ID:file_a}],想要 file_a 在前
FAIL
FAIL	gptrgtry/internal/imgapi	0.219s
FAIL
```

### 变异 6 · 撤掉 `Generate` 里的资产去重 —— **变红 ✅**

```
$ sed -i 's/^\tassets = dedupeAssets(assets)$/\t_ = dedupeAssets/' internal/imgapi/conversation.go
$ go test ./internal/imgapi/ -count=1 -run 'TestGenerate_Dedupes'
--- FAIL: TestGenerate_DedupesRepeatedAssetPointers (0.01s)
    conversation_test.go:230: 拿到 2 张图,想要 1
    conversation_test.go:233: 资产定位端点被打了 2 次,想要 1 次(重复指针不该重复下载)
FAIL
FAIL	gptrgtry/internal/imgapi	0.214s
FAIL
```

### 变异 7 · 把空白提示词的拦截改回只判 `== ""` —— **变红 ✅**

```
$ sed -i 's/if strings.TrimSpace(opts.Prompt) == "" {/if strings.TrimSpace(opts.Prompt) == "" \&\& opts.Prompt == "" {/' internal/imgapi/conversation.go
$ go test ./internal/imgapi/ -count=1 -run 'TestGenerate_RejectsBlankPrompt'
--- FAIL: TestGenerate_RejectsBlankPrompt (0.00s)
    conversation_test.go:130: 空白提示词不该打上游
FAIL
FAIL	gptrgtry/internal/imgapi	0.205s
FAIL
```

### 还原确认

每次变异后都跑了 `git checkout -- <file>` + `sed -i 's/\r$//'`（把工作区还原成 LF），
然后：

```
$ git diff --stat internal/imgapi/     # 每次还原后都为空
$ git ls-files --eol internal/imgapi/   # 全部 w/lf
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.441s
```

最终 `git diff HEAD --stat` 只剩协调方自己改的 `docs/orchestration/loop-prompt.md`
（**没有被我提交**）。

---

## 7. 验收命令的真实输出

```
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.447s

$ go vet ./...
VET_OK

$ go build ./...
BUILD_OK

$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.320s
ok  	gptrgtry/internal/auth	0.299s
ok  	gptrgtry/internal/browserfp	0.562s
ok  	gptrgtry/internal/fingerprint	0.593s
ok  	gptrgtry/internal/httpclient	0.833s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.394s
ok  	gptrgtry/internal/mailbox	1.666s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.533s
ok  	gptrgtry/internal/prooftoken	0.839s
ok  	gptrgtry/internal/proxy	0.228s
ok  	gptrgtry/internal/register	0.296s
ok  	gptrgtry/internal/sentinel	0.349s
ok  	gptrgtry/internal/so	0.559s
ok  	gptrgtry/internal/totp	0.526s
ok  	gptrgtry/internal/turnstile	0.928s
ok  	gptrgtry/internal/util	0.755s
```

本轮涉及的测试逐个跑（`-v`）：

```
$ go test ./internal/imgapi/ -count=1 -v -run 'TestParseSSE|TestGenerate|TestDownloadAsset'
=== RUN   TestDownloadAsset_TwoHops
--- PASS: TestDownloadAsset_TwoHops (0.01s)
=== RUN   TestDownloadAsset_SedimentUsesConversationPath
--- PASS: TestDownloadAsset_SedimentUsesConversationPath (0.00s)
=== RUN   TestDownloadAsset_FallsBackToContentType
--- PASS: TestDownloadAsset_FallsBackToContentType (0.00s)
=== RUN   TestDownloadAsset_URLError
--- PASS: TestDownloadAsset_URLError (0.00s)
=== RUN   TestDownloadAsset_EstuaryTransportErrorRedactsSignature
    assets_test.go:155: estuary transport 错误的文本:imgapi: fetch estuary: Get dial tcp 127.0.0.1:1: connectex: No connection could be made because the target machine actively refused it.
--- PASS: TestDownloadAsset_EstuaryTransportErrorRedactsSignature (0.00s)
=== RUN   TestGenerate_EndToEnd
--- PASS: TestGenerate_EndToEnd (0.01s)
=== RUN   TestGenerate_UsesAutoModel
--- PASS: TestGenerate_UsesAutoModel (0.00s)
=== RUN   TestGenerate_RejectsEmptyPrompt
--- PASS: TestGenerate_RejectsEmptyPrompt (0.00s)
=== RUN   TestGenerate_RejectsBlankPrompt
--- PASS: TestGenerate_RejectsBlankPrompt (0.00s)
=== RUN   TestGenerate_SendsProofAndTurnstileTokens
--- PASS: TestGenerate_SendsProofAndTurnstileTokens (0.00s)
=== RUN   TestGenerate_DedupesRepeatedAssetPointers
--- PASS: TestGenerate_DedupesRepeatedAssetPointers (0.00s)
=== RUN   TestParseSSE_ExtractsAssetsAndText
--- PASS: TestParseSSE_ExtractsAssetsAndText (0.00s)
=== RUN   TestParseSSE_MessageTypeWithoutType
--- PASS: TestParseSSE_MessageTypeWithoutType (0.00s)
=== RUN   TestParseSSE_IgnoresBadJSON
--- PASS: TestParseSSE_IgnoresBadJSON (0.00s)
=== RUN   TestParseSSE_TextOrderIsDeterministic
--- PASS: TestParseSSE_TextOrderIsDeterministic (0.06s)
=== RUN   TestParseSSE_AssetOrderIsDeterministic
--- PASS: TestParseSSE_AssetOrderIsDeterministic (0.07s)
=== RUN   TestParseSSE_DedupesRepeatedAssetPointers
--- PASS: TestParseSSE_DedupesRepeatedAssetPointers (0.00s)
PASS
ok  	gptrgtry/internal/imgapi	0.386s
```

格式（从 index 读）：

```
$ git show :internal/imgapi/assets.go | gofmt -d
$ git show :internal/imgapi/conversation.go | gofmt -d
$ git show :internal/imgapi/sse.go | gofmt -d
$ git show :internal/imgapi/assets_test.go | gofmt -d
$ git show :internal/imgapi/conversation_test.go | gofmt -d
$ git show :internal/imgapi/sse_test.go | gofmt -d
（全部无输出）
```

---

## 8. 改动清单

| 文件 | 改动 |
|---|---|
| `internal/imgapi/assets.go` | 新增 `safeTransportError` / `safeErr` / `transportErrText` / `redactURL` / `urlInTextRe`；estuary 与 `getJSON` 两跳的错误改成安全文本 |
| `internal/imgapi/conversation.go` | 空白提示词拦截（`TrimSpace`）；资产去重；`runConversation` 的 transport 错误安全化；新增 `strings` import |
| `internal/imgapi/sse.go` | `walk` 按 key 排序；新增 `dedupeAssets`；`collectAssets` 去重；新增 `sort` import |
| `internal/imgapi/assets_test.go` | `TestDownloadAsset_URLError` 改查 token 实际值；新增 `TestDownloadAsset_EstuaryTransportErrorRedactsSignature` |
| `internal/imgapi/conversation_test.go` | `TestGenerate_EndToEnd` 补两个头的断言；新增 `TestGenerate_SendsProofAndTurnstileTokens`、`TestGenerate_RejectsBlankPrompt`、`TestGenerate_DedupesRepeatedAssetPointers`；新增 turnstile 夹具 `craftTurnstileDX` / `latin1Bytes` |
| `internal/imgapi/sse_test.go` | 新增 `TestParseSSE_TextOrderIsDeterministic`、`TestParseSSE_AssetOrderIsDeterministic`、`TestParseSSE_DedupesRepeatedAssetPointers` |

**未动**：`internal/imgapi/{errors,retry,imgapi,quota,sentinel}.go`、
`internal/proxy`、`internal/browserfp`、卡片、规格文档、`classifyText` 的桩。

---

## 9. 顾虑

1. **评审的「删 `X-Conduit-Token` → 套件 GREEN」在本仓库复现不出来**：
   删整行会让 `conduit` 变成未使用变量 → **编译失败**，不是绿。
   本轮改用「把头写错名字」来复现那个失败场景（旧测试下确实是绿的，现在会红）。
   如果评审当时是在别处（比如把值改成空串）测的，结论一样：现在会红。
2. **`safeErr` 把 `*url.Error` 原样留在错误链里**（`Unwrap` 交回原错误）。
   好处是 `errors.Is/As` 语义不丢；代价是**谁要是直接 `errors.As(err, &urlErr)` 再打
   `urlErr.Error()`，就会把带 query 的原文打出来**。本包内部没有这种用法
   （`Error()` 链上最外层是我们自己的安全文本）。这条依赖「调用方只打最外层 `err.Error()`」，
   值得在下一轮 code review 里点名。
3. **`redactURL` 保留 host 与 path**。资产 id 在 path 里（`/backend-api/files/{id}/download`），
   所以资产 id 仍会出现在错误文本里 —— 它**不是** bearer capability
   （真正的能力是 estuary 的 `sig=`），但如果哪天判定「资产 id 也要藏」，
   这里需要再收紧一层。
4. **`postJSON`（`imgapi.go`，P2-3 归档）没有做同样的处理**。它的 URL 里确实没有凭据
   （`p` / `proofofwork` / `turnstile` 都在请求体里），但**这意味着「地址不进错误文本」
   这条规则目前不是包内统一的**。要么下轮把它也包上（要碰 P2-3 归档代码），
   要么在包文档里写明例外。本轮按 brief「不要动 P2-3 已归档的实现」选择了不改。
5. **`transportErrText` 依赖 `*url.Error`**。fhttp 确认返回 `*url.Error`
   （`fhttp/client.go`：`Any returned error will be of type *url.Error`），
   但这是**依赖上游库实现**的：如果哪天换成别的客户端、错误不是 `*url.Error`，
   就退化成「拿 `err.Error()` 全文 + 用正则抹 URL 里的 query」。
   正则那条兜底能挡住 `scheme://…?query` 的形态，但**挡不住**「错误文本里只有
   `sig=xxx` 而没有完整 URL」的形态 —— 真出现那种上游错误时签名还是会漏。
   本轮实测（`127.0.0.1:1` 连不上）走的是 `*url.Error` 分支，安全。
6. **turnstile 夹具是自造的字节码**，不是真实抓包的 `dx`。它验证的是
   「**夹具要求 turnstile 时，token 会被解出来并被发成请求头**」这条链路，
   不是「真实 dx 能被解出来」（后者由 `internal/turnstile` 自己的 golden 测试守着）。
   PoW 同理：`difficulty="f"` 是最松的难度，只验证分支被执行。
7. **M-1 的「顺序稳定」是相对 JSON key 的字典序**，不是上游的语义顺序。
   上游若把两个 text 块放在语义相反的 key 下，稳定但可能与「上游本来的意思」相反。
   这一点对 P2-5 的 `classifyText` 是**中性**的（关键词表按规则优先级判，不按位置判），
   但如果将来要还原上游语序，得靠上游的真实 key 名。
8. **上一轮报告里的顾虑仍然有效**（未在本轮范围内）：
   `classifyText` 恒返回 nil（P2-5 的活）、SSE 尾部额度未实现（协调方裁定 ③）、
   estuary 的 `Content-Type` 可能带 charset 参数、SSE 按行切 `data:`。

---

## 10. 需要实测确认

| # | 事项 | 说明 |
|---|---|---|
| 1 | estuary 真实 `download_url` 的 host 是否与 chatgpt.com 同域 | 本轮的错误文本保留了 host（`127.0.0.1:1` 形态）。真实 host 的形态要等实测确认，届时才知道「host + path」这个保留粒度合不合适 |
| 2 | `download_url` 过期时的失败形态 | 是 403 还是 404、body 长什么样 —— 决定 `estuary HTTP %d` 那条错误要不要带更多上下文（现在刻意不带 body） |
| 3 | 上游真实拒绝文案 | P2-5 的关键词表要等样本；本轮没动 `classifyText` |
| 4 | 真 429 的 `Retry-After` 形态 | 仍挂在 P2-7 清单上 |

---

## 11. 合规自查

- [x] 错误文本里不含 token / cookie / 邮箱 / `sig=` 签名 —— 有断言守着，且做了变异自证。
- [x] 未使用真实凭据；测试只用占位值（`test-access-token`）与 `httptest` 假服务器；
      estuary 不可达测试用 `127.0.0.1:1`（本机回环，非真实域名）。
- [x] 任何测试都不访问 `chatgpt.com` 或其它真实域名。
- [x] 未改 `internal/imgapi` 之外的文件；**未提交**协调方改的 `docs/orchestration/loop-prompt.md`。
- [x] 未改卡片 frontmatter、未改规格文档、未改卡片。
- [x] 未动 P2-3 已归档的实现（`errors.go` / `retry.go` / `imgapi.go` 的 `postJSON` / `quota.go` / `sentinel.go`）。
- [x] 未动 `classifyText` 的桩。
- [x] `internal/imgapi` 保持纯库 —— **未 import `internal/proxy`**
      （`transportErrText` 是照着 `internal/proxy/normalize.go` 的 `parseReason` 的做法**重新实现**的）。
- [x] 未新增依赖（`errors` / `net/url` / `regexp` / `sort` / `strings` 都是标准库）。
- [x] 未对这 3 个文件跑 `gofmt -w`；格式验收走 `git show :<file> | gofmt -d`，无输出。
- [x] 未处理短信验证码、未批量注册、未反复登录同一账号；本轮没有临时探针需要清理。
