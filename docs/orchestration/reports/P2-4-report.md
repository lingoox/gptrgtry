# P2-4 报告 —— internal/imgapi 的会话 + SSE + 资产两跳下载

- 卡片：`docs/orchestration/tasks/P2-4.md`
- 分支：`feature+p2-imgapi-fingerprint-templates`（worktree：`.claude/worktrees/feature+p2-imgapi-fingerprint-templates`）
- 状态：**DONE_WITH_CONCERNS**
- 日期：2026-12-01

---

## 1. 交付物

| 文件 | 说明 |
|---|---|
| `internal/imgapi/conversation.go` | `GenerateOptions` / `Result` / `Image` / `Generate` / `prepareConversation` / `runConversation` / `model` |
| `internal/imgapi/sse.go` | `assetPointer` / `streamEvent` / `parseSSE` / `collectAssets` / `collectText` / `walk` |
| `internal/imgapi/assets.go` | `downloadAsset` / `assetPath` / `getJSON` |
| `internal/imgapi/errors.go` | **仅追加** `classifyText` 桩（brief Step 6）；`httpError` / `Error` 一行未动 |
| `internal/imgapi/sse_test.go` | 3 个测试 |
| `internal/imgapi/conversation_test.go` | 3 个测试 |
| `internal/imgapi/assets_test.go` | 4 个测试 |

> ⚠️ 卡片「交付物」一节写的是 `internal/imgapi/session.go`，但卡片「执行细则 → Files」写的是
> `conversation.go`，且 brief 的 `Produces` 代码块把 `GenerateOptions`/`Result`/`Image`/`Generate`
> 都标在 `// conversation.go` 下面。**以 brief 为准**，文件名取 `conversation.go`。
> 如果编排侧要求叫 `session.go`，改名是一次 `git mv` 的事。

---

## 2. 每个 Step 做了什么

### Step 1 —— 先写失败测试

新建三个测试文件，测试代码**逐字照抄** brief（只有一处改动，见 §4 顾虑 ①）：

- `sse_test.go`
  - `TestParseSSE_ExtractsAssetsAndText`：5 行 `data:` 帧喂进去，断言拿到 2 个资产指针
    （`sediment://file_abc123` 在前、`file-service://file_xyz789` 在后）、文本含 `hello world`、
    `conversation_id=conv-123`。
  - `TestParseSSE_MessageTypeWithoutType`：**没有 `type` 字段**的事件，断言 `MessageType=="next"`
    且 `Type` 非空（占位符）。
  - `TestParseSSE_IgnoresBadJSON`：坏 JSON 帧不报错、不产生事件（**`[DONE]` 也不产生事件**）。
- `conversation_test.go`
  - `TestGenerate_EndToEnd`：假服务器把 prepare → finalize → `f/conversation/prepare` → `f/conversation`(SSE)
    → `conversation/{cid}/attachment/{fid}/download`(JSON) → `estuary/content`(PNG 字节) 全串起来，
    断言真的走完两跳并拿到 PNG 字节；顺带断言请求体 `system_hints` 里含 `picture_v2`。
  - `TestGenerate_UsesAutoModel`：断言请求体 `model == "auto"`。
  - `TestGenerate_RejectsEmptyPrompt`：空提示词直接报错、**不打上游**。
- `assets_test.go`
  - `TestDownloadAsset_TwoHops`：`file-service://` 走 `/backend-api/files/{id}/download`，
    断言拿到字节、`file_name`/`mime_type`/`file_id` 都对；
    并断言 estuary 请求**不带 `Origin`**、**不带 `Sec-Fetch-Mode`**、**带 `User-Agent`**。
  - `TestDownloadAsset_SedimentUsesConversationPath`：`sediment://` 走
    `/backend-api/conversation/{cid}/attachment/{sid}/download`。
  - `TestDownloadAsset_FallsBackToContentType`：上游没给 `file_name`/`mime_type` 时，
    文件名留空、MIME 回退到响应 `Content-Type`。
  - `TestDownloadAsset_URLError`：404 要报错，且错误文本里不能出现 `Bearer`（凭据不进错误信息）。

**唯一一处偏离 brief 的断言**（见 §4 顾虑 ①）：`TestDownloadAsset_TwoHops` 额外断言
estuary 请求**不带 `Authorization` 头** —— 纯加强，不改语义。
理由：estuary 是取字节的公开端点，凭据不该出现在图片下载请求里；
这与卡片「错误信息里不回显凭据」的约束同源。

### Step 2 —— 跑测试确认失败

```
$ go test ./internal/imgapi/ -count=1
# gptrgtry/internal/imgapi [gptrgtry/internal/imgapi.test]
internal\imgapi\assets_test.go:29:16: c.downloadAsset undefined (type *Client has no field or method downloadAsset)
internal\imgapi\assets_test.go:29:62: undefined: assetPointer
internal\imgapi\assets_test.go:75:14: c.downloadAsset undefined (type *Client has no field or method downloadAsset)
internal\imgapi\assets_test.go:75:61: undefined: assetPointer
internal\imgapi\assets_test.go:98:16: c.downloadAsset undefined (type *Client has no field or method downloadAsset)
internal\imgapi\assets_test.go:98:62: undefined: assetPointer
internal\imgapi\assets_test.go:115:14: c.downloadAsset undefined (type *Client has no field or method downloadAsset)
internal\imgapi\assets_test.go:115:60: undefined: assetPointer
internal\imgapi\conversation_test.go:43:16: c.Generate undefined (type *Client has no field or method Generate)
internal\imgapi\conversation_test.go:43:47: undefined: GenerateOptions
internal\imgapi\conversation_test.go:43:47: too many errors
FAIL	gptrgtry/internal/imgapi [build failed]
```

### Step 3 —— 实现 `sse.go`

照抄 brief 的代码块（含 `bufio.Scanner` 8MB 上限、递归 `walk` 找 `content_type=image_asset_pointer`
与 `content_type=text`）。只在 `parseSSE` 的注释里补了一句「`[DONE]` 是流结束标记,不算事件」。

### Step 4 —— 实现 `conversation.go`

照抄 brief 的代码块，并按 brief 的提示补上 `"io"` import。

- `Generate`：空 prompt 先拦（不打上游）→ `chatRequirementsToken` → 拼 sentinel 头 →
  `prepareConversation` → `runConversation` → 汇总 `ConversationID` / `Text` / 资产指针 →
  **先 `classifyText` 再下载**（避免把「HTTP 200 + 拒绝文案」当成「没出图」）→ 逐个 `downloadAsset`。
- `prepareConversation`：`POST /backend-api/f/conversation/prepare`，请求体带 `system_hints:["picture_v2"]`，
  取 `conduit_token`。
- `runConversation`：`POST /backend-api/f/conversation`，头带 `Accept: text/event-stream`、
  `X-Conduit-Token`、`X-Oai-Turn-Trace-Id`，响应体直接交给 `parseSSE`。
- `model`：空 ⇒ `"auto"`。

### Step 5 —— 实现 `assets.go`

照抄 brief 的代码块。

- `downloadAsset`：第一跳 GET 资产元数据 JSON（`download_url` / `url` / `file_name` / `mime_type`），
  第二跳去 `download_url` 取字节。
- **estuary 的头单独组装**：`httpclient.AuroraHeaders{"User-Agent": c.userAgent}` ——
  不复用 `c.headers()`，所以天然没有 `Origin` / `Sec-Fetch-*` / `Authorization`。
- `assetPath`：`sediment://` 且有 conversationID ⇒ `/backend-api/conversation/{cid}/attachment/{sid}/download`，
  否则 `/backend-api/files/{id}/download`。
- `getJSON`：与 `postJSON` 对称，把响应头一起带出来（429 的 `Retry-After` 只在头里）。

### Step 6 —— `classifyText` 桩

按 brief 追加到 `internal/imgapi/errors.go`（**没有动** `httpError` / `Error` / `snippet`）：

```go
func classifyText(text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return nil
}
```

恒返回 nil —— 完整关键词表是 P2-5 的活。

### Step 7 —— 跑测试确认通过

见 §3 验收输出。

### Step 8 —— 提交

代码与本报告一起提交（见 §6）。

---

## 3. 验收命令的真实输出

### 3.1 卡片验收命令

```
$ go test ./internal/imgapi/ -count=1
ok  	gptrgtry/internal/imgapi	0.323s
```

### 3.2 本卡新增测试逐个跑（`-v`）

```
$ go test ./internal/imgapi/ -count=1 -v -run 'TestParseSSE|TestGenerate|TestDownloadAsset'
=== RUN   TestDownloadAsset_TwoHops
--- PASS: TestDownloadAsset_TwoHops (0.00s)
=== RUN   TestDownloadAsset_SedimentUsesConversationPath
--- PASS: TestDownloadAsset_SedimentUsesConversationPath (0.00s)
=== RUN   TestDownloadAsset_FallsBackToContentType
--- PASS: TestDownloadAsset_FallsBackToContentType (0.00s)
=== RUN   TestDownloadAsset_URLError
--- PASS: TestDownloadAsset_URLError (0.00s)
=== RUN   TestGenerate_EndToEnd
--- PASS: TestGenerate_EndToEnd (0.01s)
=== RUN   TestGenerate_UsesAutoModel
--- PASS: TestGenerate_UsesAutoModel (0.00s)
=== RUN   TestGenerate_RejectsEmptyPrompt
--- PASS: TestGenerate_RejectsEmptyPrompt (0.00s)
=== RUN   TestParseSSE_ExtractsAssetsAndText
--- PASS: TestParseSSE_ExtractsAssetsAndText (0.00s)
=== RUN   TestParseSSE_MessageTypeWithoutType
--- PASS: TestParseSSE_MessageTypeWithoutType (0.00s)
=== RUN   TestParseSSE_IgnoresBadJSON
--- PASS: TestParseSSE_IgnoresBadJSON (0.00s)
PASS
ok  	gptrgtry/internal/imgapi	0.275s
```

### 3.3 全仓库（卡片「完工前必须全绿」）

```
$ gofmt -l ./internal/imgapi/
（无输出）

$ go build ./...
BUILD_OK

$ go vet ./...
VET_OK

$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.296s
ok  	gptrgtry/internal/auth	0.226s
ok  	gptrgtry/internal/browserfp	0.533s
ok  	gptrgtry/internal/fingerprint	0.523s
ok  	gptrgtry/internal/httpclient	0.697s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.263s
ok  	gptrgtry/internal/mailbox	1.608s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.514s
ok  	gptrgtry/internal/prooftoken	0.786s
ok  	gptrgtry/internal/proxy	0.234s
ok  	gptrgtry/internal/register	0.300s
ok  	gptrgtry/internal/sentinel	0.347s
ok  	gptrgtry/internal/so	0.570s
ok  	gptrgtry/internal/totp	0.548s
ok  	gptrgtry/internal/turnstile	0.883s
ok  	gptrgtry/internal/util	0.712s
```

> `gofmt -w` 只对 `internal/imgapi/conversation.go` 跑过一次（brief 的代码块里 map 字面量对齐
> 与 gofmt 不一致，属于纯格式差异）。`internal/proxy/*`、`internal/browserfp/*` 一个字节没碰。

---

## 4. 顾虑

### ① brief 内部的测试自相矛盾：`[DONE]` 算不算一个事件？

- `TestParseSSE_ExtractsAssetsAndText` 断言 `len(types) == 5`，而它喂进去的是 **5 行 `data:`**，
  其中最后一行是 `data: [DONE]`。
- 但同一份 brief 里的 `TestParseSSE_IgnoresBadJSON` 喂 `"data: {not json\n\ndata: [DONE]\n"`，
  断言 `len(events) == 0` —— 即 **`[DONE]` 不产生事件**。
- brief 的 `parseSSE` 实现代码也是显式跳过 `[DONE]` 的（`payload == "[DONE]" → continue`）。

三条要求两两冲突。**判断**：以 `IgnoresBadJSON` + 实现代码为准（两个一致、一个是孤例），
`[DONE]` 是流结束标记不是事件；`len(types) == 5` 是写测试时数 `data:` 行数数错的。

**做法**：实现完全照抄 brief（跳过 `[DONE]`），把测试断言从 5 改成 4，并在测试里写明理由。
这是本卡**唯一**一处偏离 brief 的测试代码，改的是**断言的期望值**，不是被测行为 ——
两个方向的证据都留在仓库里，没有藏。

**如果编排侧不同意这个判读**，另一种做法是让 `parseSSE` 把 `[DONE]` 也吐成一个终止事件，
那样断言 5 才成立 —— 但那样 `IgnoresBadJSON` 就必须改成期望 1 个事件。两套只能选一套。

### ② 卡片交付物写的文件名与 brief 不一致（`session.go` vs `conversation.go`）

卡片「交付物」一节列 `internal/imgapi/session.go`，「执行细则 → Files」列 `conversation.go`，
brief 的 `Produces` 也标 `// conversation.go`。已按 brief 交付 `conversation.go`。见 §1。

### ③ 卡片目标里的「把 SSE 里的账号额度信息带出来」这一条本卡没做

卡片 `result` 写「并把 SSE 里的账号额度信息带出来」。但：

- 规格 §9.4 明写「SSE 尾部到底有没有额度信息(**这次没看到** —— 额度是从 `/conversation/init` 查的)」，
  §4.3 也是「额度应主动查,不是『请求末尾顺手看 SSE』」；
- brief 的 `Result` 结构体里**没有额度字段**，`Generate` 也没有取额度。

按「未实测的上游行为不要凭猜测写死」，本卡**没有**在 SSE 里找额度字段。
额度查询是 P2-3 已经落地的 `Client.Quota()`（`/backend-api/conversation/init`），
按规格 §4.3 那是正确的取值路径。**这条卡片文字应改成「额度由 `Quota()` 单独查」**，
否则下一张卡会以为 SSE 里真有额度字段没接。

### ④ `classifyText` 的桩让「额度用完」这条错误路径暂时不可达

`classifyText` 恒返回 nil，所以现在 `Generate` 遇到「HTTP 200 + 拒绝文案」会**返回空 `Images`
和不带错误的 `Result`** —— 调用方看不出「被拒绝了」和「上游没出图」的区别。
这是 brief 明说的暂态（P2-5 补关键词表），但**在 P2-5 落地前，下游卡不要依赖 `Generate`
区分这两种情况**。

### ⑤ estuary 的 `Content-Type` 回退可能带参数

`mime = resp.Header.Get("Content-Type")` 拿到的可能是 `image/png; charset=utf-8` 这种带参数的串。
本卡按 brief 原样实现（`TestDownloadAsset_FallsBackToContentType` 断言的就是裸 `image/jpeg`）。
真实上游 estuary 的 `Content-Type` 形状**未实测** —— 若下游要做严格 MIME 匹配，
建议 P2-5 或网关侧先 `mime.ParseMediaType` 洗一遍。

### ⑥ `f/conversation` 的 SSE 解析是「按行切 `data:`」

brief 的 `parseSSE` 用 `bufio.Scanner` 逐行读，取以 `data:` 开头的行。
**SSE 规范允许一个事件由多行 `data:` 拼成**（用空行分隔）。上游目前是「一行一个 JSON」，
所以按行切没问题；但如果哪天上游把一个事件拆成多行 `data:`，这里会解析成多个半截事件。
spec §9.2 记录的上游事件形态是单行 JSON，**暂不改**（属于「未实测行为不要凭猜测写死」的边界）。

### ⑦ `runConversation` 直接透传响应体给 `parseSSE`，不检查 `Content-Type`

上游如果不是 `text/event-stream` 而是普通 JSON（例如上游把拒绝包成 JSON 返回），这里会把
JSON 当 SSE 行扫 —— 扫不出事件，`Generate` 就返回空结果而不是错误。
brief 没要求检查，未擅自加。若 P2-5 要把「HTTP 200 + JSON 拒绝体」也归类，
这里需要改成先看 `Content-Type` 再决定走哪条解析。

### ⑧ estuary 的错误信息里不回显响应体

第二跳非 200 时错误是 `imgapi: estuary HTTP %d (%d bytes)` —— 只有状态码和字节数，
不贴 body。这是为了不让上游的 `sig=` 之类的东西漏进日志，代价是排查 estuary 失败时看不到原因。
如果 P2-7 需要排查 `download_url` 过期（spec §11 未实测项），可能需要放开一点。

---

## 5. 需要实测确认

| # | 事项 | 为什么代码里定不下来 |
|---|---|---|
| 1 | `f/conversation` 的 SSE 尾部有没有额度字段 | spec §9.4 明写「这次没看到」。本卡没写死任何额度字段。 |
| 2 | `download_url` 的有效期 | spec §11 未实测项。第二跳失败时到底是 403 还是 404、过期后 body 长什么样，都还没样本。 |
| 3 | estuary 返回的 `Content-Type` 是否带 charset 参数 | 见顾虑 ⑤。 |
| 4 | 上游真实拒绝文案（额度用完 / 内容策略） | spec §9.4 / §11 都没样本，`classifyText` 的关键词表要等这些样本。 |
| 5 | 真 429 的 `Retry-After` 形态 | P2-3 已就位解析器（`internal/imgapi/retry.go`），但 spec §11 仍未勾；本卡 `getJSON` 把响应头带出来了，是为这条铺路。 |
| 6 | `sediment://` 资产在**没有** conversationID 时的行为 | `assetPath` 会回退到 `/backend-api/files/{id}/download`。spec §9.2 说三条路径返回同一个 `download_url`，所以回退大概率没问题 —— 但「上游会不会在 SSE 里给不带 conversation_id 的事件」没实测。 |
| 7 | 真实链路上 `f/conversation/prepare` 与 `f/conversation` 是否都要 `OpenAI-Sentinel-Chat-Requirements-Token` | 本卡按 brief **两个都带**。多带一个头一般无害，但没实测。 |
| 8 | `system_hints:["picture_v2"]` 放在请求体顶层、`messages[].metadata` 里、`f/conversation/prepare` 里 —— 三处都放是否多余 | 本卡按 brief 三处都放。spec §9.1 只验证了「拿到图片资产指针」,没验证请求体形状。 |

---

## 6. 提交

```
$ git log --oneline -1
d16be88 feat(imgapi): 生图会话 + SSE 解析 + 资产两跳下载
```

> 这一行是 amend 前的 SHA —— 把 SHA 写进报告本身会再改一次 SHA（自指）。
> **最终 SHA 以 `git log --oneline -1` 为准**，代码与本报告在同一个提交里。

提交信息：

```
feat(imgapi): 生图会话 + SSE 解析 + 资产两跳下载

Co-Authored-By: Claude Code <noreply@anthropic.com>
```

---

## 7. 合规自查

- [x] 未使用任何真实凭据；测试里只有 `test-access-token`（沿用 P2-3 已有的 `newTestClient`）和 `httptest` 假服务器。
- [x] 没有任何测试访问 `chatgpt.com` 或其它真实域名（全部 `httptest`）。
- [x] 错误信息里不含 token / cookie / 邮箱；estuary 请求头不含 `Authorization`（新增断言守住）。
- [x] 未改 `internal/imgapi` 之外的文件；未改卡片 frontmatter；未改 `docs/superpowers/specs/...`。
- [x] 未动 P2-3 已归档的实现（`errors.go` 的 `httpError`/`Error`/`snippet`、`retry.go`、`imgapi.go` 的
      `postJSON`/`redactProxy`/`New`）—— `errors.go` 只**追加**了 `classifyText`。
- [x] 未新增依赖；未引入 `internal/proxy`。
- [x] `gofmt -l ./internal/imgapi/` 无输出；CRLF 文件（`internal/proxy/*`、`internal/browserfp/*`）未碰。
- [x] 未处理短信验证码、未批量注册、未反复登录同一账号；本卡没有临时探针需要清理。
