# X-15 报告 · 生图链路的读取要有界、超限不丢整次调用

**卡**：`docs/orchestration/tasks/X-15.md`（M28 + M21 + M29）
**分支**：`worktree-feature+p2-imgapi-fingerprint-templates`
**commit**：`9bd3850`（实现）、`412d175`（用例断言顺序修正）、本文件所在 commit（报告）
**状态**：DONE_WITH_CONCERNS（顾虑见文末「顾虑」一节）

---

## 1. 三个条目分别怎么实现的

### 项 1 · M28 · SSE 一帧超长 ⇒ 只跳那一帧，不丢已解析的事件

**问题**：`bufio.Scanner` 撞到 `ErrTooLong` 会**终止扫描**，不会把超长的那一帧跳过去 ⇒
一帧超长 = 整条流作废（连同已经解析出来的事件一起被上层丢掉）。

**做法**：把 `bufio.Scanner` 换成自写的 `sseLineReader`（`internal/imgapi/sse.go`）：

- 行读取用 `bufio.Reader.ReadLine()`（64KB 行缓冲）。`ReadLine` 在行缓冲不够时返回
  `isPrefix=true`，**继续读下一块** ⇒ 可以逐块地把一个超长的行读完，**内存不随帧长膨胀**。
- 累积到 `maxSSEFrameBytes`（8MB）仍没读完 ⇒ 这一行**超限**：
  **内容立刻丢弃**（`buf.Reset()`，只保留「有这一行」这件事），**继续读直到下一个换行**
  ⇒ 只跳这一帧，后面的帧照常解析。
- 上限是**硬的**：没有「把上限调大」或「无上限缓冲」的后门（卡片明确禁止）。
- 跳过**可观测**：
  - `parseSSE` 的返回值从 `([]streamEvent, error)` 变成 `([]streamEvent, int, error)`，
    第二个返回值 = **被跳过的超长帧数**；
  - `runConversation` 一路传上来（签名同样变成三返回值）；
  - `Result` 上**新增**字段 `SkippedFrames int`（**已有字段的语义一个字没改**），
    上层（网关）可以看得到「这次生图有几帧被丢掉」。
- 只数 `data:` 行（`takeSSEPrefix` 只留行首 5 字节来判断前缀，**不留内容**）：
  一个超长的空行 / 注释行不代表「少了一个事件」。
- **不许静默返回空结果**：`Generate` 里加了一道闸门 ——
  `len(assets) == 0` **且** `SkippedFrames > 0` ⇒ **返回错误**。
  错误文本只报**帧数**：`imgapi: 没有拿到任何图片(SSE 有 N 帧超长被跳过)`
  ⇒ **不回显被跳过的帧内容**（它可能带凭据）。
- 拿到了图 ⇒ 仍然成功，但 `SkippedFrames` 带出来，跳过不会静默。

⚠️ 顺带说明：`parseSSE` / `runConversation` 的返回值个数变了 ⇒
`internal/imgapi/sse_test.go` 里 5 处既有调用点改成了 `events, _, err := parseSSE(...)`。
**只改了调用点的解构方式，没改任何既有用例的断言。**

### 项 2 · M21 · 响应体无上限读

**做法**：新增 `readLimited`（`internal/imgapi/imgapi.go`）+ 两个包内变量：

```go
var maxResponseBytes int64 = 8 << 20   // 响应体上限（与 SSE 帧上限一致）
var errResponseTooLarge = errors.New("响应体超过上限")
```

- `readLimited` 用 `io.LimitReader(r, 上限+1)` 读，**读完后判长度**：
  `len(data) > 上限` ⇒ 超限。
  ⇒ **能区分「刚好等于上限」与「超过上限」**（用 `LimitReader(上限)` 的话超限响应会被
  **静默截断**成一份「合法但错误」的 JSON —— 更难查）。
- 三处调用点全部改掉：
  - `internal/imgapi/imgapi.go` `postJSON`（原 `io.ReadAll`）
  - `internal/imgapi/assets.go` `getJSON`（原 `io.ReadAll`）
  - `internal/imgapi/conversation.go` `runConversation` 的**错误分支**（原 `io.ReadAll`）
- 超限时返回**明确的错误**（`errResponseTooLarge`，可被 `errors.Is` 认 ——
  用例靠结构事实认，不去错误文本里找字眼）；**错误文本里不回显响应体内容**。
- `runConversation` 的错误分支多照顾了一层：**响应体超限时内容一律丢掉**
  （诊断信息让位给凭据安全），但**状态码分类必须留着**（429 → 限流；账号池靠它算冷却时长）
  ⇒ 新增 `httpErrorNoBody`（`internal/imgapi/errors.go`），复用既有的
  `kindForStatus` / `retryAfter`，**不新写一份分类逻辑**。
- 上限是**包内可覆盖的变量**（默认 8MB），用例里临时改小并用 `t.Cleanup` 复原；
  改包内变量的用例**没有** `t.Parallel()`。

### 项 3 · M29 · 资产元数据 `url` 回退分支的用例有牙

**做法**：在 `internal/imgapi/assets_test.go` 补 `TestDownloadAsset_FallsBackToURL`：

- 假服务器返回的资产元数据**只给 `url`、不给 `download_url`**；
- 断言**可观察事实**：**下载请求确实打到了那个 `url`**（假服务器收到 estuary 请求）
  **且拿到了图片字节**（`img.Data` 与夹具字节一致），外加 `Filename` / `MIME`；
- **没有**断言「`***` 出现没出现」这类恒真断言。

---

## 2. 新增 / 改了哪些用例

| 用例 | 文件 | 守的是什么 |
|---|---|---|
| `TestParseSSE_SkipsOverlongFrameAndKeepsFollowing` | `sse_test.go` | **真的造一条超过 8MB 的帧**（不是把上限调小）⇒ 只跳那一帧、后面的帧照样解析出来、被跳过帧数 = 1 |
| `TestParseSSE_SkippedCountOnlyCountsOverlongFrames` | `sse_test.go` | 跳过计数只数**真的超限**的帧；上限内的帧不算跳过 |
| `TestGenerate_ReportsSkippedFrames` | `conversation_test.go` | 超长帧之后出了图 ⇒ **必须成功**，且 `SkippedFrames` 可观测 |
| `TestGenerate_NoAssetsWithSkippedFramesIsError` | `conversation_test.go` | 一张图都没拿到 **且** 有帧被跳过 ⇒ **必须报错**；错误文本里**不许**出现被跳过的帧内容（用占位标记查真实值不出现） |
| `TestGenerate_OversizedErrorBodyKeepsClassification` | `conversation_test.go` | 错误分支的响应体超上限 ⇒ 明确报错、**状态码分类要留着**（429 → 限流）、响应体内容不进错误文本 |
| `TestPostJSON_RejectsOversizedResponse` | `imgapi_test.go` | 响应体超上限 ⇒ 明确报错、**不交出截断的内容**、`errors.Is(err, errResponseTooLarge)` |
| `TestPostJSON_AcceptsResponseAtLimit` | `imgapi_test.go` | 响应体**刚好等于上限** ⇒ 不许报错（区分「等于」与「超过」） |
| `TestGetJSON_RejectsOversizedResponse` | `imgapi_test.go` | `getJSON` 同样有上限 |
| `TestDownloadAsset_FallsBackToURL` | `assets_test.go` | 元数据只给 `url` ⇒ 下载请求**确实打到那个 url**、拿到图片字节 |

辅助函数（`imgapi_test.go`）：`shrinkSSELimit(t, n)` / `shrinkResponseLimit(t, n)`
—— 改包内变量并用 `t.Cleanup` 复原。

既有用例只改了 `parseSSE` 的解构（`events, _, err :=`），**断言一个字没动**。

---

## 3. 变异自证（4 条，全部在仓库外做）

**做法**（照卡片要求）：

```bash
TMP="/c/Users/admin/AppData/Local/Temp/x15-impl-a7f3"
rm -rf "$TMP/repo"; mkdir -p "$TMP/repo"
git archive HEAD | tar -x -C "$TMP/repo"
cd "$TMP/repo" && python mutate.py <file> <anchor> <repl> 1   # 备份原字节 + 校验锚点唯一 + 打变异
go build ./... && go test ./internal/imgapi/ -run '<对应用例>' -count=1
python restore.py <file>                                      # 逐字节还原 + sha1 校验
go test ./... -count=1
```

⚠️ **锚点必须按 CRLF 写**：`git archive` 导出的文件是 **CRLF**（工作区转换），
而索引/HEAD blob 是 LF ⇒ 用 LF 写的多行锚点命中数是 **0**。
（第一版锚点用 LF 写，命中数 0 ⇒ 改成从落地文件里按字节切片取锚点。）

### 变异 1 · 把「跳帧续读」改回「超限即整条流失败」

- **锚点**：`internal/imgapi/sse.go`，`if over { r.countSkipped(prefix); return "", true, nil }`
  （命中数 = **1**）
- **变异**：`return "", true, nil` ⇒ `return "", false, bufio.ErrTooLong`
- **编译**：BUILD OK
- **对应用例真红**：

```
--- FAIL: TestGenerate_ReportsSkippedFrames (0.01s)
    conversation_test.go:363: 有一帧超长但后面出了图,不该报错:bufio.Scanner: token too long
--- FAIL: TestGenerate_NoAssetsWithSkippedFramesIsError (0.00s)
    conversation_test.go:411: 报错时也该把 res 带回来(跳过的帧数在里面)
--- FAIL: TestParseSSE_SkipsOverlongFrameAndKeepsFollowing (0.02s)
    sse_test.go:148: 超长的帧只该跳那一帧,不该让整条流失败:bufio.Scanner: token too long
--- FAIL: TestParseSSE_SkippedCountOnlyCountsOverlongFrames (0.00s)
    sse_test.go:178: parseSSE: bufio.Scanner: token too long
FAIL	gptrgtry/internal/imgapi	0.247s
```

- **逐字节还原 + sha1 校验**：

```
restored sha1 = 12e0698f3d2a1de890e55b81c362b9dcb5fd2dd4
orig     sha1 = 12e0698f3d2a1de890e55b81c362b9dcb5fd2dd4
```

- **还原后全量绿**：`ok  	gptrgtry/internal/imgapi	0.478s`（`go test ./... -count=1` 无 FAIL）

### 变异 2 · 去掉「没拿到资产且有帧被跳过 ⇒ 报错」这道闸门

- **锚点**：`internal/imgapi/conversation.go`，整块
  `if res.SkippedFrames > 0 { return res, fmt.Errorf(...) }`（命中数 = **1**）
- **变异**：整块删除
- **编译**：BUILD OK
- **对应用例真红**：

```
--- FAIL: TestGenerate_NoAssetsWithSkippedFramesIsError (0.01s)
    conversation_test.go:408: 一张图都没拿到 + 有帧被跳过,必须报错,却拿到 res=&{ConversationID: Images:[] Text: SkippedFrames:1}
FAIL	gptrgtry/internal/imgapi	0.228s
```

- **逐字节还原 + sha1 校验**：

```
restored sha1 = 390cc77d4bf72cb21fe81dc4bfe7de1c68c36e64
orig     sha1 = 390cc77d4bf72cb21fe81dc4bfe7de1c68c36e64
```

- **还原后全量绿**：`ok  	gptrgtry/internal/imgapi	0.423s`

### 变异 3 · 去掉「超限判定」（改回无上限读）

- **锚点**：`internal/imgapi/imgapi.go`，
  `if int64(len(data)) > limit { return nil, fmt.Errorf("%w(%d 字节)", ...) }`（命中数 = **1**）
- **变异**：整块删除 ⇒ `readLimited` 只剩 `LimitReader(上限+1)` 的静默截断
- **编译**：BUILD OK
- **对应用例真红**：

```
--- FAIL: TestGenerate_OversizedErrorBodyKeepsClassification (0.01s)
    conversation_test.go:459: 错误文本里带出了响应体内容:imgapi: 被限流 (HTTP 429): /backend-api/f/conversation: {"detail":"BODY-CONTENT-MUST-NOT-LEAK","pad":"pppppp...
--- FAIL: TestPostJSON_RejectsOversizedResponse (0.00s)
    imgapi_test.go:194: 超上限的响应体应该报错
--- FAIL: TestGetJSON_RejectsOversizedResponse (0.00s)
    imgapi_test.go:241: 超上限的响应体应该报错
FAIL	gptrgtry/internal/imgapi	0.252s
```

（注意：这条变异把响应体内容**放进了错误文本** —— 这正是卡片「坑」段点名的那条路。）

- **逐字节还原 + sha1 校验**：

```
restored sha1 = 9e37675090df34305883c39a6c423e7153978b1b
orig     sha1 = 9e37675090df34305883c39a6c423e7153978b1b
```

- **还原后全量绿**：`ok  	gptrgtry/internal/imgapi	0.450s`

### 变异 4 · 删掉资产元数据的 `url` 回退分支

- **锚点**：`internal/imgapi/assets.go`，
  `u := meta.DownloadURL / if u == "" { u = meta.URL }`（命中数 = **1**）
- **变异**：删掉回退，只留 `u := meta.DownloadURL`
- **编译**：BUILD OK
- **对应用例真红**：

```
--- FAIL: TestDownloadAsset_FallsBackToURL (0.00s)
    assets_test.go:143: downloadAsset: imgapi: /backend-api/files/file_u/download 没返回 download_url
FAIL	gptrgtry/internal/imgapi	0.225s
```

- **逐字节还原 + sha1 校验**：

```
restored sha1 = bbd6279da29317c8d9cee79d678c86a1adf7e2cb
orig     sha1 = bbd6279da29317c8d9cee79d678c86a1adf7e2cb
```

- **还原后全量绿**：`ok  	gptrgtry/internal/imgapi	0.431s`

---

## 4. 验收命令（在仓库根目录跑）

```
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
go build ./... && go vet ./...          # 通过
go test ./... -count=1                  # 全绿（26 个包，imgapi 0.478s）
go test ./internal/imgapi/ -run 'TestParseSSE|TestGenerate|TestPostJSON|TestGetJSON|TestDownloadAsset' -count=1
                                          # 全绿（29 条用例全 PASS）
```

- 测试全部离线：一律 `net/http/httptest` 假服务器，**没有任何用例访问真实域名**。
- 真实凭据：代码 / 用例 / 提交信息里**没有**真实邮箱、token、口令；
  测试用的都是占位值（`test-access-token`、`device-under-test`、
  `BODY-CONTENT-MUST-NOT-LEAK` 之类的标记串）。
- 没有碰 `internal/cliconf`；`internal/util` 的既有语义一个字没改
  （本包新增的错误文本仍然走 `util.RedactSecrets`，**没有另写一份脱敏**）。
- 没有改 `internal/imgapi` 的其它既有语义（脱敏口径、分类规则、模型 slug 映射都没动）。

---

## 5. 顾虑

1. **卡片对「上层网关会把『一个图都没拿到』当成一次成功记账」的说法与代码对不上。**
   `internal/gateway/images.go:239` 是
   `if res == nil || len(res.Images) == 0 { ... trigger = pool.TriggerTransient; oc.message = "上游没有返回图片" }`
   ⇒ 网关**已经**把「0 张图」记成**系统级失败（换号）**，不是成功。
   所以新闸门在网关这一层的**净收益**是「错误更准 + 带跳帧数」，
   而不是「把静默失败变成显式失败」。
   但 imgapi 包自己的契约**确实**是「0 张图 + `err == nil`」这个静默形态
   （卡片 §现状 引的 `conversation.go:106-119` 属实），新闸门把它收掉了，
   对**任何**调用 `Generate` 的上层都成立 —— 闸门本身按卡片要求实现。

2. **`Generate` 遇到 runConversation 的**非超限**错误时，仍然丢掉已解析出来的事件**
   （`return nil, err`）。这是**既有语义**，卡片明确说「不许顺手改其它既有语义」，
   所以没动。M28 的场景（超长帧）已不再产生错误 ⇒ 不再丢事件。
   如果要连「读到一半连接断了」也保住已解析的事件，那是另一件事（需要重入/续读设计），
   **建议单开一卡**，别塞进本卡。

3. **「0 张图 + 没有帧被跳过」仍然是 `err == nil` 的空结果**（既有行为）。
   卡片第 4 条把闸门限定在「**且**有帧被跳过」，所以照办。
   如果要把「0 张图」一律变成错误，那是更大的语义变更（会影响既有用例
   `TestGenerate_UsesAutoModel`，它就是靠 `data: [DONE]` 拿到 0 张图且不报错的）。

4. **`internal/imgapi/assets.go` 里 estuary 的图片字节仍是 `io.ReadAll` 无上限读**
   （`downloadAsset`）。卡片列的三处**不含**它 —— 图片字节是这次调用的**产物**，
   给它加上限会把「大图」变成一次失败。**按卡片口径没动**，但如果将来要统一
   「所有响应体都有界」，这一处需要单独定上限（与 8MB 的 JSON 上限不是一个量级）。

5. **响应体上限与 SSE 帧上限是两个独立的包内变量**（都默认 8MB）。
   卡片写的是「上限取 8MB（与 SSE 帧上限一致）」—— 两者**值**一致，但**变量**分开，
   这样用例改一个不会影响另一个（改包内变量的用例不能 `t.Parallel()`，
   分开更安全）。若协调方希望「一个变量管两处」，改起来只有两行。

6. **SSE 跳帧计数只数 `data:` 行**。一个超长的**非** data 行（空行 / 注释行）被丢弃时
   **不计数** —— 语义上「帧」就是 data 行。但如果将来上游开始用超长的
   `event:` / `id:` 行承载信息，这个口径要跟着调整。

7. **`Result.SkippedFrames` 还没有被网关消费** —— 字段已经在了，
   但 `internal/gateway/images.go` 还没把它写进日志。
   卡片只要求「`Result` 上可以加一个字段让上层观测」，没要求改网关
   （且改网关会牵动 `internal/gateway` 的既有语义）。**建议后续补一条日志**：
   `生图成功但有 N 帧超长被跳过`。

8. **`git archive` 导出的是 CRLF、索引里是 LF** —— 卡片「坑」段提醒了多行锚点要按 CRLF 写，
   这里补一句实测：**`git archive` 的输出也走工作区转换（CRLF）**，
   所以在临时目录里做变异时锚点必须按 CRLF 写（用 LF 写命中数是 0）。

9. **`parseSSE` / `runConversation` 的返回值个数变了**（多一个跳过帧数）。
   这两个函数都是**包内**的（`internal/gateway` 用不到），改动面只在
   `internal/imgapi` 内部；既有 5 处调用点只改了解构方式。

---

# 修复轮 1/5 · Important-1：响应体超限时把状态码与响应头丢了

**评审**：`docs/orchestration/reports/X-15-review.md`（Important-1，**本次改动引入的回归**）
**修复 commit**：`7c73c66`
**状态**：DONE_WITH_CONCERNS（顾虑见本节末尾）

## 1. 改了什么

**缺陷**：上一轮把 `postJSON` / `getJSON` 的 `io.ReadAll` 改成 `readLimited` 之后，
**响应体超上限**时走的是

```go
return 0, nil, nil, fmt.Errorf("imgapi: read %s: %w", path, safeTransportError(c.BaseURL+path, err))
```

⇒ **状态码与响应头一起没了**（返回 `0, nil, nil, err`）⇒ 429 退化成一句普通错误
⇒ `internal/pool/errmap` 的 `From`（`errors.As(err, &*imgapi.Error)` 失败）
判成 `pool.FailureTransient` ⇒ **限流账号不被冷却，直接换号再打**
（同一个号可能立刻被重新拉起来）。

改动前是 `io.ReadAll`（无上限但**能读完**）⇒ 10MB 的 429 错误体也能被完整读上来
⇒ 调用方走 `c.httpError(path, status, header, raw)`
⇒ 拿到 `*imgapi.Error{Kind: ErrRateLimited, RetryAfter: …}` ⇒ 账号池拿得到冷却时长。

**修法**（`internal/imgapi/imgapi.go` 的 `postJSON`、`internal/imgapi/assets.go` 的 `getJSON`，
两处**同一个形状**，与 `runConversation` 的错误分支一致）：

```go
raw, err := readLimited(resp.Body)
if err != nil {
	if errors.Is(err, errResponseTooLarge) {
		return resp.StatusCode, resp.Header, nil, fmt.Errorf("imgapi: read %s: %w: %w", path,
			errResponseTooLarge,
			c.httpErrorNoBody(path, resp.StatusCode, resp.Header,
				fmt.Sprintf("响应体超过 %d 字节上限(内容已丢弃)", maxResponseBytes)))
	}
	return 0, nil, nil, fmt.Errorf("imgapi: read %s: %w", path, safeTransportError(c.BaseURL+path, err))
}
```

- ⚠️ **两个 `%w`**：错误链里**同时**保留
  - 「超限」这个事实 —— `errors.Is(err, errResponseTooLarge)`（**既有用例靠它认**，没改）
  - 分类 —— `errors.As(err, &*imgapi.Error)` ⇒ `errmap` 认得出 ⇒ 冷却时长保得住
- **没有另写一份错误构造**：用的是**已存在**的 `httpErrorNoBody`
  （它复用既有的 `kindForStatus` / `retryAfter`）——
  ⇒ `internal/imgapi` 里「状态码分类只有一份」这条规矩没破。
- **响应体内容一律丢掉**（可能带凭据）⇒ 错误文本里**只报字节数**。
- `Status` 保留、`RetryAfter` 从**响应头**取（`retryAfter(header, nil)`）。
- 顺带把**状态码与响应头也照常返回**给调用方（原来是 `0, nil, nil`）——
  既有用例在 `err != nil` 时都直接返回，不受影响。
- ⚠️ **`runConversation` 的错误分支一个字没动**（它本来就对）。

**实测的错误文本**（`429` + `Retry-After: 120` + 超上限响应体）：

```
imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限: imgapi: 被限流 (HTTP 429) retry_after=2m0s: /backend-api/f/conversation/prepare: 响应体超过 256 字节上限(内容已丢弃)
```

⇒ 分类、状态码、冷却时长、字节数都在；**响应体内容一个字没有**。

## 2. 新增用例

| 用例 | 文件 | 守的是什么 |
|---|---|---|
| `TestPostJSON_OversizedResponseKeepsClassification` | `imgapi_test.go` | 429 + 超上限响应体 ⇒ `Kind` 仍是 `ErrRateLimited`、`Status` = 429、`RetryAfter` 从响应头取到（120s）、`errors.Is(err, errResponseTooLarge)` 仍成立、**错误文本里没有响应体内容**（哨兵占位串 `BODY-CONTENT-MUST-NOT-LEAK` 不出现） |
| `TestGetJSON_OversizedResponseKeepsClassification` | `imgapi_test.go` | 同上（`getJSON` 那条路，Retry-After 90s） |

- ⚠️ 上限是包内变量 `maxResponseBytes` ⇒ 用例里 `shrinkResponseLimit(t, 256)` 临时改小、
  `t.Cleanup` 复原；**没有**真造 8MB 响应；**没有** `t.Parallel()`。
- ⚠️ 断言只查**真实值不出现**（哨兵串）与**该保留的还在**
  （`isKind(err, ErrRateLimited)` / `e.Status` / `e.RetryAfter`）——
  **没有**断言「`***` 出现没出现」那种恒真断言。

## 3. 变异自证（2 条，仓库外做）

做法与上一轮相同：`git archive HEAD | tar -x -C <tmp>/repo`（**导出是 CRLF** ⇒ 锚点按 CRLF 写）、
锚点命中数 = 1 → 编译过 → 对应用例真红 → 逐字节还原 + sha1 校验 → 还原后全量绿。
临时目录：`C:/Users/admin/AppData/Local/Temp/x15-fix1-mut-8b3d/repo`（用完即删）。

### 变异 A · `postJSON` 的超限分支改回「返回 `0, nil, nil, err`」

```
start-marker count = 1
anchor bytes = 960
orig sha1 = 406a48ee26d726796e9f0c7770c546f0bc258d4f
mutated sha1 = 9e37675090df34305883c39a6c423e7153978b1b
BUILD OK
--- FAIL: TestPostJSON_OversizedResponseKeepsClassification (0.00s)
    imgapi_test.go:283: 判成了 imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限(256 字节),想要限流(丢了分类 ⇒ 限流账号不被冷却)
    imgapi_test.go:287: 错误链里没有 *imgapi.Error:imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限(256 字节)
FAIL	gptrgtry/internal/imgapi	0.248s
```

（变异后的 sha1 `9e3767…` 与**上一轮修复前**的 `imgapi.go` sha1 **完全相同**
⇒ 这次变异精确复现了修复前的代码。）

还原 + sha1 校验：

```
restored sha1 = 406a48ee26d726796e9f0c7770c546f0bc258d4f
orig     sha1 = 406a48ee26d726796e9f0c7770c546f0bc258d4f
```

还原后全量绿：`ok  	gptrgtry/internal/imgapi	0.832s`（`go test ./... -count=1` 无 FAIL）。

### 变异 B · `getJSON` 的超限分支改回「返回 `0, nil, nil, err`」

```
start-marker count = 1
anchor bytes = 314
orig sha1 = ecac95797f19e82e36b1d86eeb29ac407986cd22
mutated sha1 = 0db4f3c6c9d8789cc28f852c7d85e5aa95cbe7dc
BUILD OK
--- FAIL: TestGetJSON_OversizedResponseKeepsClassification (0.00s)
    imgapi_test.go:324: 判成了 imgapi: read /backend-api/files/file_x/download: 响应体超过上限(256 字节),想要限流(丢了分类 ⇒ 限流账号不被冷却)
    imgapi_test.go:328: 错误链里没有 *imgapi.Error:imgapi: read /backend-api/files/file_x/download: 响应体超过上限(256 字节)
FAIL	gptrgtry/internal/imgapi	0.217s
```

还原 + sha1 校验：

```
restored sha1 = ecac95797f19e82e36b1d86eeb29ac407986cd22
orig     sha1 = ecac95797f19e82e36b1d86eeb29ac407986cd22
```

还原后全量绿：`ok  	gptrgtry/internal/imgapi	0.508s`

## 4. 验收命令

```
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
go build ./... && go vet ./...          # 通过
go test ./... -count=1                  # 全绿
go test ./internal/imgapi/ -run 'TestParseSSE|TestGenerate|TestPostJSON|TestGetJSON|TestDownloadAsset' -count=1
                                          # 全绿
```

本轮**只改了三处**：`internal/imgapi/imgapi.go`（`postJSON`）、
`internal/imgapi/assets.go`（`getJSON`）、`internal/imgapi/imgapi_test.go`（两条新用例）。
**没碰** `runConversation` 的错误分支、**没碰** 账本上登记的 Important-2 / Minor-1…5、
**没碰** `internal/util` / `internal/cliconf` / 卡片的 frontmatter。

## 5. 本轮顾虑

1. **错误文本里路径出现两次**（外层 `imgapi: read %s:` 一次、内层 `Error.Message` 一次），
   且 "imgapi:" 也出现两次。这是**刻意**的：外层前缀是本包既有的读错误形状
   （`"imgapi: read %s: %w"`），内层 `httpErrorNoBody` 自带路径 ——
   两个都是给排查的人看的，冗余好过含糊。评审给的形状
   （`fmt.Errorf("%w: %w", …)`，不带外层前缀）在信息量上等价，
   本轮选了**与包内既有前缀一致**的写法。
2. **`postJSON` / `getJSON` 在超限时把状态码与响应头也返回了**（原来返回 `0, nil, nil`）。
   既有用例在 `err != nil` 时都直接返回，不受影响；但这**是新语义** ——
   如果将来有调用方在 `err != nil` 时还去读 `status`，行为与修复前不同。
   （本包现有的 5 个调用点都不这么用。）
3. **`runConversation` 的错误分支仍然不保留 `errResponseTooLarge`**（它返回的是纯
   `httpErrorNoBody`）⇒ 那一路上 `errors.Is(err, errResponseTooLarge)` **不成立**。
   这是上一轮就有的形状，brief 明确说「已经是对的，不要动」，本轮没动 ——
   但**记一笔**：三条路的错误链形状并不完全一致（分类都有，「超限」这个事实只有两条路有）。
4. 账本上登记的 Important-2（网关不消费 `Result.SkippedFrames`）与 Minor-1…5
   **本轮一律没碰**，按 brief 登记待办。
