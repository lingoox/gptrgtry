# P4-1 Task 1 报告 —— 协议层(OpenAI 兼容的请求/响应/错误体)

> 本报告对应 `docs/orchestration/tasks/P4-1.md` 的 **Task 1**
> (任务书:`.superpowers/sdd/2026-12-03-p4-1-gateway-images-generations/task-1-brief.md`)。
> **卡片本身未改动**(状态由协调方统一改写)。
> Task 2(编排层 `server.go` / `scheduler.go`)**不在本任务范围**,本 Task 一个文件都没建。
> 本报告文件是执行契约第 8 条要求的产出,不是「顺手改的 docs」。

---

## 1. 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE_WITH_CONCERNS**(顾虑见 §8,共 5 条;**没有一条会挡住 Task 2**,但有 **2 条要协调方拍板**) |
| 改动文件 | **只建了两个**:`internal/gateway/openai.go`(236 行)、`internal/gateway/openai_test.go`(350 行) |
| 提交 | `cb9ea5c` feat(gateway): P4-1 Task 1 —— OpenAI 兼容的生图协议层 |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**(§7) |
| 格式 | `git show :internal/gateway/openai.go \| gofmt -d` ⇒ **空**;`git show :internal/gateway/openai_test.go \| gofmt -d` ⇒ **空**(§7) |
| 变异自证 | P41-M1~P41-M5 **五条全部按预期变红**(真红,不是编译错),每条都用 pristine 副本 `cp` 回去 + `md5sum` 校验还原(§6) |
| import 边界 | `internal/gateway` 只 import `gptrgtry/internal/imgapi`(**只读**它的类型);`internal/pool` 与 `internal/imgapi` **一个字节没动**(§7.4) |

---

## 2. 改了什么

### 2.1 一句话

**新建 `internal/gateway` 包(本卡第一次出现这个包),只做协议层**:
把 OpenAI 形状的生图请求解析/校验成内部形状,把生图结果拼成 OpenAI 形状的响应,
把错误拼成 OpenAI 形状的错误体。**全是纯函数** —— 不碰账号池、不碰上游、不发任何网络请求。

### 2.2 产出的符号(Task 2 按这些名字调,**一个都没改名**)

| 符号 | 说明 |
|---|---|
| `gateway.ImagesPath` | `"/v1/images/generations"` |
| `gateway.ModelGPTImage2` / `gateway.ModelAuto` | 放行的两个公开模型名 |
| `gateway.ResponseFormatB64` | `"b64_json"`(本卡唯一支持的响应格式) |
| `gateway.ImageRequest` | 请求体,字段名**照 OpenAI 规范**:`model` / `prompt` / `n` / `size` / `response_format` / `quality` / `style` / `user` |
| `gateway.ImageRequest.Validate()` | 校验:prompt 非空、model 在支持集、`n <= 1`、`response_format` 只支持 `b64_json` |
| `gateway.ImageRequest.UpstreamModel()` | **恒返回 `"auto"`**(上游只认 auto,`internal/imgapi` 不会替我们换) |
| `gateway.ImageRequest.GenerateOptions()` | → `imgapi.GenerateOptions`,**提示词原文下发** |
| `gateway.ImageData` / `gateway.ImageResponse` | `{"created": <unix 秒>, "data":[{"b64_json":...}]}` |
| `gateway.ErrorDetail` / `gateway.ErrorResponse` | `{"error":{"message","type","param","code"}}`,`param`/`code` 序列化出来是 **null** |
| `gateway.BadRequest` | `Message` / `Type` / `Code` 三个字段 + `Error()` 方法(映射 400) |
| `gateway.ParseImageRequest(body []byte) (ImageRequest, error)` | 解析 + 校验 |
| 包内 `buildImageResponse(created int64, images []imgapi.Image) ImageResponse` | 拼响应(Task 2 同包用) |
| 包内 `writeJSON(w http.ResponseWriter, status int, body any)` | 写 JSON(Task 2 同包用) |
| 包内 `writeError(w http.ResponseWriter, status int, errType, message string)` | 写错误体(Task 2 同包用) |

### 2.3 参考实现的两处**刻意偏离**(都要协调方知情)

#### 偏离 ① —— `ParseImageRequest` 里把缺省值**落定**(3 段)

```go
	if req.Model == "" {
		req.Model = ModelAuto
	}
	if req.N <= 0 {
		req.N = 1
	}
	if req.ResponseFormat == "" {
		req.ResponseFormat = ResponseFormatB64
	}
```

**为什么**:结构体字段注释本来就写着「`Model` 是模型名;空 ⇒ ModelAuto」「`N` 是要几张图;`<= 0` ⇒ 1」
「`ResponseFormat` 是响应格式;空 ⇒ ResponseFormatB64」,而 §五 的用例表也要求
「空 model ⇒ **接受**(当 auto)」「`n` 缺省 ⇒ **1**」「缺省 ⇒ 当 `b64_json`」。
参考实现把空串 / 0 原样留在结构体里 ⇒ 这三条断言**在实现上无从观测**(返回的是 `""` 与 `0`)。
⇒ 「解析一次、落定一次,下游只读确定的值」——否则「缺省到底等于什么」会变成每个调用点各自的解读。

**影响 Task 2**:Task 2 拿到的 `req.N` 恒为 1、`req.Model` 恒为 `"auto"`、`req.ResponseFormat` 恒为 `"b64_json"`
⇒ 语义不变,只是把「解读」提前到协议层。

#### 偏离 ② —— 自己实现了 `writeError`(参考实现的代码块里**没有**它)

§三·3.1 的参考实现代码块只有 `buildImageResponse` 与 `writeJSON`;
但 §「产出」清单与 §Task 1 的 `Produces` 都要求包内有
`writeError(w http.ResponseWriter, status int, errType, message string)`。
⇒ 按卡片给的签名自己实现(内部调 `writeJSON` + `ErrorResponse`,`Param`/`Code` 留 nil ⇒ 序列化成 `null`):

```go
func writeError(w http.ResponseWriter, status int, errType, message string) {
	writeJSON(w, status, ErrorResponse{
		Error: ErrorDetail{
			Message: message,
			Type:    errType,
			// ⚠️ param / code 在 OpenAI 的响应里就是 null ⇒ 用 any 的零值承载。
		},
	})
}
```

### 2.4 逐条对应的决策(brief §二)

| 决策 | 落地位置 |
|---|---|
| L4 字段名照 OpenAI 规范、**未知字段忽略** | `ImageRequest` 的 json tag;`ParseImageRequest` 用 `json.Unmarshal`(**没有** `DisallowUnknownFields`) |
| L5 只放行 `gpt-image-2` / `auto`,其余 400 | `Validate` 的 `switch r.Model` |
| L6 prompt 空(空串/纯空白)⇒ 400 | `Validate` 的 `strings.TrimSpace(r.Prompt) == ""` |
| L7 `n` 缺省 1、`<1` 当 1、`>1` ⇒ 400(`Code=unsupported_n`) | `Validate` + `ParseImageRequest` 的落定 |
| L8 `response_format` 只支持 `b64_json`,`url` ⇒ 400 | `Validate` 的 `switch r.ResponseFormat` |
| L9 `size`/`quality`/`style`/`user` 接受但忽略 | 结构体里有字段、校验里**不拦** |
| L10 响应体 `{"created": <unix 秒>, "data":[{"b64_json": 标准 base64}]}` | `buildImageResponse`(`base64.StdEncoding`) |
| L11 错误体 `{"error":{message,type,param,code}}`,`param`/`code` 是 **null** | `ErrorDetail.Param/Code` 是 `any` 的 nil |
| L20/L21 不回显原始错误 | `writeError` 只写调用方给的文案;本卡不碰上游错误 |
| L22 检查用 `TrimSpace`、下发用原文 | `Validate` 用 `TrimSpace`;`GenerateOptions` 用 `r.Prompt` 原文 |

---

## 3. 测试清单(T1.1~T1.10,**函数名与卡片 §五 表逐字一致**)

测试文件:`internal/gateway/openai_test.go`,包名 `gateway`(同包测 ⇒ 能测到包内函数)。
**纯函数 ⇒ 不发网络请求、没用 `net/http/httptest`、没有 `time.Sleep`。**

| 编号 | 测试函数名 | 断言的是什么 | 实现里对应的点 |
|---|---|---|---|
| T1.1 | `TestParseImageRequestReadsOpenAIFields` | `model`/`prompt`/`n`/`size`/`response_format` **按 OpenAI 字段名**读对(外加 `quality`/`style`/`user` 接受但忽略) | `ImageRequest` 的 json tag |
| T1.2 | `TestParseImageRequestRejectsBadJSON` | 4 种坏 body ⇒ `*BadRequest`(且 `Type == "invalid_request_error"`) | `ParseImageRequest` 的 Unmarshal 错误分支 |
| T1.3 | `TestParseImageRequestRejectsBlankPrompt` | `prompt` 为空串 / 空格 / 换行+制表 / 整个字段缺省 ⇒ `*BadRequest` 且信息里提到 `prompt` | `Validate` 的 `TrimSpace` 检查 |
| T1.4 | `TestParseImageRequestRejectsUnknownModel` | `dall-e-3` / `gpt-image-1` / `GPT-IMAGE-2` / `auto2` ⇒ `*BadRequest`;两个公开名放过;**空 model 接受**且 `UpstreamModel() == "auto"` | `Validate` 的 `switch r.Model` |
| T1.5 | `TestParseImageRequestRejectsNGreaterThanOne` | `n=2` ⇒ `*BadRequest` 且 `Code == "unsupported_n"`;缺省 / `0` / `-3` ⇒ 1 | `Validate` 的 `if r.N > 1` + 缺省落定 |
| T1.6 | `TestParseImageRequestRejectsUnsupportedResponseFormat` | `response_format="url"` ⇒ `*BadRequest`(`Code == "unsupported_response_format"`);缺省 ⇒ `b64_json` | `Validate` 的 `switch r.ResponseFormat` |
| T1.7 | `TestParseImageRequestIgnoresUnknownFields` | 带 `background`/`output_format`/`partial_images`/`stream`/`moderation` ⇒ **不报错** | 没有 `DisallowUnknownFields` |
| T1.8 | `TestBuildImageResponseIsOpenAIShaped` | `created` 是 unix 秒;`b64_json` 用**标准 base64** 解回**原始字节**;`data` 是数组;空结果时 `data` 是 `[]` **不是 `null`**;`url` 恒空 | `buildImageResponse` |
| T1.9 | `TestErrorResponseShape` | 错误体逐字等于 `{"error":{"message":...,"type":...,"param":null,"code":null}}`;`param`/`code` 是 `null`(不是空串、不是省略);`writeError` 的状态码 400 / `Content-Type: application/json` / 同样的形状 | `ErrorDetail` / `writeError` |
| T1.10 | `TestGenerateOptionsKeepsPromptVerbatim` | 提示词**首尾的空白与换行原样下发**(JSON 转义 `\n`/`\t` ⇒ 解出来带空白);`Model` 换算成 `auto` | `GenerateOptions` / `UpstreamModel` |

**测试里的辅助物**:自写的 `p41Recorder`(最小 `http.ResponseWriter` 实现)——
执行契约第 3 条**不许引入 `net/http/httptest`**,所以自己写一个。
命名统一带 `p41` 前缀 ⇒ **不和 Task 2 的 `server_test.go`(同包)撞名**。

### 3.1 全绿输出(`go test ./internal/gateway/ -count=1 -v`)

```
=== RUN   TestParseImageRequestReadsOpenAIFields
--- PASS: TestParseImageRequestReadsOpenAIFields (0.00s)
=== RUN   TestParseImageRequestRejectsBadJSON
--- PASS: TestParseImageRequestRejectsBadJSON (0.00s)
=== RUN   TestParseImageRequestRejectsBlankPrompt
--- PASS: TestParseImageRequestRejectsBlankPrompt (0.00s)
=== RUN   TestParseImageRequestRejectsUnknownModel
--- PASS: TestParseImageRequestRejectsUnknownModel (0.00s)
=== RUN   TestParseImageRequestRejectsNGreaterThanOne
--- PASS: TestParseImageRequestRejectsNGreaterThanOne (0.00s)
=== RUN   TestParseImageRequestRejectsUnsupportedResponseFormat
--- PASS: TestParseImageRequestRejectsUnsupportedResponseFormat (0.00s)
=== RUN   TestParseImageRequestIgnoresUnknownFields
--- PASS: TestParseImageRequestIgnoresUnknownFields (0.00s)
=== RUN   TestBuildImageResponseIsOpenAIShaped
--- PASS: TestBuildImageResponseIsOpenAIShaped (0.00s)
=== RUN   TestErrorResponseShape
--- PASS: TestErrorResponseShape (0.00s)
=== RUN   TestGenerateOptionsKeepsPromptVerbatim
--- PASS: TestGenerateOptionsKeepsPromptVerbatim (0.00s)
PASS
ok  	gptrgtry/internal/gateway	1.367s
```

---

## 4. 「先红后绿」的证据是怎么来的

**做法**:对每一条测试,先施加一条**只破坏它要断言的那一处行为**的变异 ⇒ 跑该测试看它**真红** ⇒
用 pristine 副本 `cp` 回去 + `md5sum` 校验 ⇒ 再跑一次看它**绿**。

**卡片要求的 P41-M1~M5 覆盖 T1.3 / T1.4 / T1.5 / T1.6 / T1.8**;
剩下五条(T1.1 / T1.2 / T1.7 / T1.9 / T1.10)卡片没有给变异 ⇒ 我**自己补了 S1~S5**,
让十条测试**每条都有红→绿的证据**。

| 测试 | 用哪条变异把它打红 | 编号 |
|---|---|---|
| T1.1 | `prompt` 的 json tag 改成自造的 `prompt_text` | S1(补充) |
| T1.2 | JSON 语法错误**原样返回**(不再包成 `*BadRequest`) | S2(补充) |
| T1.3 | prompt 的空白检查失效 | **P41-M3**(要求) |
| T1.4 | model 支持集检查删掉 | **P41-M4**(要求) |
| T1.5 | `n > 1` 那段删掉 | **P41-M1**(要求) |
| T1.6 | `response_format` 那段删掉 | **P41-M2**(要求) |
| T1.7 | 改成 `json.NewDecoder` + `DisallowUnknownFields()` | S3(补充) |
| T1.8 | `base64.StdEncoding` ⇒ `base64.URLEncoding` | **P41-M5**(要求) |
| T1.9 | `param`/`code` 的 tag 加 `omitempty` ⇒ 字段被省略 | S4(补充) |
| T1.10 | `GenerateOptions` 里把提示词 `TrimSpace` 掉 | S5(补充) |

---

## 5. 变异自证:做法与纪律

- **锚点命中次数先打印**:脚本 `mutate.py` 对每个锚点先 `count` 再改,**命中数 ≠ 1 立即中止**(账本 M234)。
- **还原用 pristine 副本 `cp` 回去 + `md5sum` 校验**,**全程没用 `git checkout --`**。
- **临时脚本与 pristine 副本放在仓库外**:`D:/tmp/p41-task1/`(`mutate.py` / `run.sh` / `openai.go.pristine` / `openai_test.go.pristine`),
  **跑完已删除、绝不提交**(`git show --stat cb9ea5c` 只有两个文件)。
- **pristine 的 md5(还原后每次都比对)**:
  - `internal/gateway/openai.go` ⇒ `22ad7fea3913811f0bc61e5b020056b9`
  - `internal/gateway/openai_test.go` ⇒ `94621e5d9cb40e4d275f5ef751902f0d`

### 5.1 P41-M1 —— 删掉 `Validate` 里「`n > 1` ⇒ 400」那一段

```
=== 变异 P41-M1 ===
锚点 1/1 命中次数: 1
变异 P41-M1 已写入 .../internal/gateway/openai.go
--- RED (期望失败) ---
--- FAIL: TestParseImageRequestRejectsNGreaterThanOne (0.00s)
    openai_test.go:163: n=2 不该被接受,实际解析成 {Model:auto Prompt:x N:2 Size: ResponseFormat:b64_json Quality: Style: User:}
FAIL
FAIL	gptrgtry/internal/gateway	1.282s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.391s
```

**红因对上**:n=2 被当成合法放行(结构体里 `N:2`)⇒ 用例要的 `*BadRequest` 拿不到。

### 5.2 P41-M2 —— 删掉 `Validate` 里「`response_format` 只支持 `b64_json`」那一段

```
=== 变异 P41-M2 ===
锚点 1/1 命中次数: 1
变异 P41-M2 已写入 .../internal/gateway/openai.go
--- RED (期望失败) ---
--- FAIL: TestParseImageRequestRejectsUnsupportedResponseFormat (0.00s)
    openai_test.go:190: response_format=url 不该被接受,实际解析成 {Model:auto Prompt:x N:1 Size: ResponseFormat:url Quality: Style: User:}
FAIL
FAIL	gptrgtry/internal/gateway	1.300s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.275s
```

**红因对上**:`"url"` 被放行 ⇒ 用例要的 `*BadRequest` 拿不到。

### 5.3 P41-M3 —— 把 `Validate` 里 prompt 的空白检查去掉

> ⚠️ **变异写法改过,理由见 §8 顾虑 3**:把整段删光会让 `strings` 导入没人用 ⇒ **编译失败** ⇒
> 红的是「编译不过」而不是「用例真的变红」(硬约束 #13 明确反对这种假红)。
> ⇒ 改成「比较一个 `TrimSpace` 永远不等于的哨兵值 `"\x00"`」,效果同样是**空白 prompt 被放行**,
> 且 `strings` 仍被用着 ⇒ 用例**真的**变红。

```
=== 变异 P41-M3 ===
锚点 1/1 命中次数: 1
变异 P41-M3 已写入 .../internal/gateway/openai.go
--- RED (期望失败) ---
--- FAIL: TestParseImageRequestRejectsBlankPrompt (0.00s)
    openai_test.go:118: body "{\"prompt\": \"\"}" 不该被接受,实际解析成 {Model:auto Prompt: N:1 Size: ResponseFormat:b64_json Quality: Style: User:}
FAIL
FAIL	gptrgtry/internal/gateway	1.392s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.331s
```

**红因对上**:纯空白的 prompt(`""`)被放行(结构体里 `Prompt:` 为空)⇒ 用例要的 `*BadRequest` 拿不到。

### 5.4 P41-M4 —— 把 `Validate` 里 model 的支持集检查去掉

```
=== 变异 P41-M4 ===
锚点 1/1 命中次数: 1
变异 P41-M4 已写入 .../internal/gateway/openai.go
--- RED (期望失败) ---
--- FAIL: TestParseImageRequestRejectsUnknownModel (0.00s)
    openai_test.go:133: model "dall-e-3" 不该被接受,实际解析成 {Model:dall-e-3 Prompt:x N:1 Size: ResponseFormat:b64_json Quality: Style: User:}
FAIL
FAIL	gptrgtry/internal/gateway	1.314s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.254s
```

**红因对上**:乱写的 model(`dall-e-3`)被放行 ⇒ 用例要的 `*BadRequest` 拿不到。

### 5.5 P41-M5 —— `base64.StdEncoding` ⇒ `base64.URLEncoding`

```
=== 变异 P41-M5 ===
锚点 1/1 命中次数: 1
变异 P41-M5 已写入 .../internal/gateway/openai.go
--- RED (期望失败) ---
--- FAIL: TestBuildImageResponseIsOpenAIShaped (0.00s)
    openai_test.go:252: 标准 base64 解不开 "-_8AEA==":illegal base64 data at input byte 0
FAIL
FAIL	gptrgtry/internal/gateway	1.339s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.414s
```

**红因对上**:URL-safe 变体(`-_8AEA==`)用**标准 base64 解不开** ⇒ 解出来的字节对不上。

### 5.6 补充变异 S1~S5(为 T1.1 / T1.2 / T1.7 / T1.9 / T1.10 补红→绿证据)

**S1(T1.1)** —— `prompt` 的 json tag 改成自造的 `prompt_text`:
```
锚点 1/1 命中次数: 1
--- RED (期望失败) ---
--- FAIL: TestParseImageRequestReadsOpenAIFields (0.00s)
    openai_test.go:71: 不该报错,实际 prompt 不能为空
FAIL
FAIL	gptrgtry/internal/gateway	1.270s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.311s
```

**S2(T1.2)** —— JSON 语法错误**原样返回**(不再包成 `*BadRequest`):
```
锚点 1/1 命中次数: 1
--- RED (期望失败) ---
--- FAIL: TestParseImageRequestRejectsBadJSON (0.00s)
    openai_test.go:101: 期望 *BadRequest,实际是 *json.SyntaxError(unexpected end of JSON input)
FAIL
FAIL	gptrgtry/internal/gateway	1.255s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.264s
```

**S3(T1.7)** —— 改成 `json.NewDecoder` + `DisallowUnknownFields()`:
```
锚点 1/2 命中次数: 1
锚点 2/2 命中次数: 1
--- RED (期望失败) ---
--- FAIL: TestParseImageRequestIgnoresUnknownFields (0.00s)
    openai_test.go:220: 带未知字段不该报错,实际 请求体不是合法的 JSON
FAIL
FAIL	gptrgtry/internal/gateway	1.303s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.299s
```

**S4(T1.9)** —— `param`/`code` 的 tag 加 `omitempty` ⇒ 字段被省略:
```
锚点 1/2 命中次数: 1
锚点 2/2 命中次数: 1
--- RED (期望失败) ---
--- FAIL: TestErrorResponseShape (0.00s)
    openai_test.go:302: 错误体 =
        {"error":{"message":"prompt 不能为空","type":"invalid_request_error"}}
        想要
        {"error":{"message":"prompt 不能为空","type":"invalid_request_error","param":null,"code":null}}
    openai_test.go:306: 错误体 {...} 里缺 "param":null(param/code 必须是 null,不是空串也不是省略)
    openai_test.go:306: 错误体 {...} 里缺 "code":null(param/code 必须是 null,不是空串也不是省略)
    openai_test.go:320: writeError 的响应体 = {"error":{"message":"prompt 不能为空","type":"invalid_request_error"}},想要 param/code 都是 null
FAIL
FAIL	gptrgtry/internal/gateway	1.332s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.312s
```

**S5(T1.10)** —— `GenerateOptions` 里把提示词 `TrimSpace` 掉:
```
锚点 1/1 命中次数: 1
--- RED (期望失败) ---
--- FAIL: TestGenerateOptionsKeepsPromptVerbatim (0.00s)
    openai_test.go:342: 下发的 prompt = "一只戴眼镜的猫\n  在写代码",想要原文 "\n  一只戴眼镜的猫\n  在写代码  \t"
FAIL
FAIL	gptrgtry/internal/gateway	1.350s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.273s
```

---

## 6. 验收命令的真实输出

### 6.1 `go build ./...`

```
=== go build ===
(build ok)
```

### 6.2 `go vet ./...`

```
=== go vet ===
(vet ok)
```

### 6.3 `go test ./... -count=1`

```
ok  	gptrgtry/cmd/regtest	0.546s
ok  	gptrgtry/internal/auth	0.300s
ok  	gptrgtry/internal/browserfp	0.625s
ok  	gptrgtry/internal/fingerprint	0.698s
ok  	gptrgtry/internal/gateway	1.546s
ok  	gptrgtry/internal/httpclient	0.784s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.355s
ok  	gptrgtry/internal/mailbox	1.523s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.598s
ok  	gptrgtry/internal/pool	4.677s
ok  	gptrgtry/internal/pool/authrefresh	0.243s
ok  	gptrgtry/internal/pool/errmap	0.611s
ok  	gptrgtry/internal/pool/imgquota	0.254s
ok  	gptrgtry/internal/pool/sqlite	2.971s
ok  	gptrgtry/internal/prooftoken	0.781s
ok  	gptrgtry/internal/proxy	0.289s
ok  	gptrgtry/internal/register	0.344s
ok  	gptrgtry/internal/sentinel	0.326s
ok  	gptrgtry/internal/so	0.581s
ok  	gptrgtry/internal/totp	0.551s
ok  	gptrgtry/internal/turnstile	0.814s
ok  	gptrgtry/internal/util	0.679s
```

### 6.4 索引版 gofmt(**看索引,不看工作区**)

```
$ git show :internal/gateway/openai.go | gofmt -d
(空 = 干净)
$ git show :internal/gateway/openai_test.go | gofmt -d
(空 = 干净)
```

> ⚠️ **没有对全仓库跑 `gofmt -w`**。

### 6.5 提交内容(只有两个文件)

```
$ git show --stat --oneline cb9ea5c
 cb9ea5c feat(gateway): P4-1 Task 1 —— OpenAI 兼容的生图协议层
 internal/gateway/openai.go      | 236 ++++++++++++++++++++++++++++++++++++++++
 internal/gateway/openai_test.go | 350 ++++++++++++++++++++++++++++++++++++++++
 2 files changed, 586 insertions(+)
```

---

## 7. 约束自查

| 约束 | 自查结果 |
|---|---|
| **只允许建/改两个文件** | ✅ 只建了 `internal/gateway/openai.go` 与 `internal/gateway/openai_test.go` |
| **不许建 `server.go` / `scheduler.go` / `server_test.go`** | ✅ 一个都没建(Task 2 的) |
| **`internal/pool/**`、`internal/imgapi/**` 一个字节不许动** | ✅ `git show --stat cb9ea5c` 只有两个新文件;`internal/gateway` 只 import `gptrgtry/internal/imgapi`(**只读** `GenerateOptions` / `Image`) |
| **不许用 `net/http/httptest`** | ✅ 自写 `p41Recorder`;`grep httptest` 只命中**两处注释**(「不用它」的说明),**无任何调用** |
| **测试不发网络请求、不访问真实域名** | ✅ 全是纯函数(解析/校验/序列化/拼响应) |
| **不许 `time.Sleep`** | ✅ 无命中 |
| **不许 `json.Decoder.DisallowUnknownFields()`** | ✅ 用 `json.Unmarshal`;S3 变异专门验证了这条 |
| **未知字段忽略** | ✅ T1.7 |
| **真实凭据只走环境变量** | ✅ 代码/测试/文档里没有邮箱、密码、token、TOTP 密钥、代理口令;测试只用了 `"x"` / `"a red panda coding"` 这类占位提示词 |
| **错误信息不回显凭据** | ✅ 本卡不碰上游错误;`writeError` 只写调用方给的文案 |
| **注释中文、句号全角、逗号冒号半角** | ✅ 照抄参考实现的写法(参考实现本身用的就是半角逗号冒号);续行**不缩进**(协调方补充说明 4) |
| **`core.autocrlf=true`,验格式看索引** | ✅ `git show :<file> | gofmt -d` 两处都空 |
| **不对全仓库跑 `gofmt -w`** | ✅ 只对索引里的两个文件做了 `gofmt -d` |
| **完工前 build / vet / test 全绿** | ✅ 见 §6 |
| **提交用显式路径,绝不 `git add -A`** | ✅ `git commit -F <msg> -- internal/gateway/openai.go internal/gateway/openai_test.go` |
| **提交信息带 `Co-Authored-By`** | ✅ |
| **不改 `docs/orchestration/tasks/P4-1.md` 的状态字段** | ✅ 没碰(本 Task 只新增了本报告文件) |
| **变异自证:锚点命中次数先打印、≠1 中止** | ✅ 十条变异全部打印了命中次数(都是 1) |
| **变异自证:用 pristine `cp` 还原 + md5sum 校验,不用 `git checkout --`** | ✅ 每次还原后都打印 md5,与 pristine 一致 |
| **临时脚本放仓库外、跑完删掉、不提交** | ✅ 全在 `D:/tmp/p41-task1/`,已删除;提交里只有两个 `.go` 文件 |
| **测试函数名与 §五 表逐字一致,一条不少** | ✅ T1.1~T1.10 十条,名字逐字对上(见 §3) |
| **不碰 `internal/imgapi` 的 `model()`** | ✅ 只读 |

---

## 8. 顾虑清单

### 顾虑 1(**要协调方拍板**)**—— 我对参考实现加了三行「缺省值落定」**

参考实现把空串 / 0 原样留在 `ImageRequest` 里;但字段注释与 §五 的用例表都要求
「空 model ⇒ auto」「`n` 缺省 ⇒ 1」「缺省 ⇒ `b64_json`」。
⇒ 我在 `ParseImageRequest` 里补了三段把缺省值落定(§2.3 偏离 ①)。
**若协调方要求严格逐字照抄参考实现**,删掉这三段即可 —— 但 T1.4 / T1.5 / T1.6 的
「缺省 ⇒ 某个确定值」三条断言要相应改写成「保持空值」。

### 顾虑 2(**要协调方拍板**)**—— `writeError` 参考实现里没有,是我自己实现的**

§三·3.1 的代码块只给了 `buildImageResponse` 与 `writeJSON`,但卡片两处要求包内有 `writeError`。
⇒ 按卡片给的签名 `writeError(w http.ResponseWriter, status int, errType, message string)` 实现(§2.3 偏离 ②)。
**Task 2 请按这个签名调用**;错误 `type` 的取值沿用参考实现的 `"invalid_request_error"`
(上游错误类别的细分是 P4-7 的活,见卡片 §七·5)。

### 顾虑 3(**已处理,但要说明**)**—— P41-M3 的变异不能「整段删光」**

卡片写「把 `Validate` 里 prompt 的空白检查去掉」。**整段删光 ⇒ `strings` 导入没人用 ⇒ 编译失败**
⇒ 红的是「编译不过」,不是「用例真的变红」—— 我第一版就是这样,
输出是 `internal\gateway\openai.go:18:2: "strings" imported and not used` + `build failed`。
⇒ 按硬约束 #13(变异自证必须与实现路径自洽),改成「比较一个 `TrimSpace` 永远不等于的哨兵值 `"\x00"`」,
**效果完全相同**(空白 prompt 被放行),且 `strings` 仍被用着 ⇒ 用例真红(§5.3)。

### 顾虑 4(**提请评审注意,不影响正确性**)**—— T1.2 的断言只区分「是不是 `*BadRequest`」**

我给 T1.2 准备的**第一版**补充变异(把 Unmarshal 的错误条件改成恒假)没能让用例变红:
非法 JSON 被放行后**继续走到 `Validate`**,一样返回 `*BadRequest`(「prompt 不能为空」)⇒ 用例照样绿。
⇒ 换成「原样返回 `*json.SyntaxError`」才真红(§5.6 的 S2)。
⇒ 也就是说:**T1.2 断言的是「坏 JSON 也返回 `*BadRequest`」,不区分是哪一条检查拒的**。
这符合卡片「body 不是合法 JSON ⇒ `*BadRequest`」的原文;但若评审希望更严,
可以再加一条「错误信息里含 JSON」——我没加,是为了不把用例绑死在文案上。

### 顾虑 5(**范围提示,不是本 Task 的问题**)**—— Task 2 的几个坑,本卡已经铺好但没实现**

- `n > 1` 现在是 **400**(P4-2 才改成拆分聚合);
- `response_format: "url"` 是 **400**(资产服务器另开卡);
- 上游错误**一律 502**(P4-7 才细分 400/429/403/502);
- **不鉴权、不限流、不落 usage** ⇒ 在 P4-4 / P4-5 落地前**不许暴露到公网**;
- `internal/gateway` **还没有 `cmd/` 入口**(另开卡);
- `imgapi.New` / `auth.NewClient` 的代理错误分支**没有脱敏**(另开卡);
  本卡的做法是**网关自己不回显原始错误**,但那只是兜底,根因还在上游那两个包里。

---

## 9. 给 Task 2 的交接说明

1. **调用方式不变**:`req, err := gateway.ParseImageRequest(body)`;`err` 是 `*BadRequest` ⇒ **400**,
   其余错误 ⇒ 500(本卡只产 `*BadRequest` 这一种可预期的请求错误)。
2. **包内三件套**:`buildImageResponse(created, images)` / `writeJSON(w, status, body)` /
   `writeError(w, status, errType, message)` —— 同包直接调,不用导出。
3. **`created` 用 unix 秒**(`serverOptions.Now().Unix()`),别用 RFC3339。
4. **不要在 handler 里再判 `n` / `model` / `response_format`** —— 协议层已经判过了。
5. **注意 `req.N` 恒为 1、`req.Model` 恒为 `"auto"`、`req.ResponseFormat` 恒为 `"b64_json"`**(顾虑 1)。
6. **`req.GenerateOptions()` 的 `Prompt` 是原文**(带首尾空白)—— 直接下发,别再 TrimSpace。
7. **本卡没有限流/鉴权/usage 钩子** —— P4-3/P4-4/P4-5/P4-6 要包在 handler **外面**。

---

# fix 轮 1（2026-12-03）

> ⚠️ **本节是追加,不改写上面的正文** —— 上面是**当时的记录**(含当时的事实与当时的 brief)。
> 本节记录:任务评审(`docs/orchestration/reports/P4-1-task1-review.md`)的 **1 条 Important(I-1)** 的修复、
> 协调方新增的两条变异(P41-M11 / P41-M12)的自证,以及**报告勘误**。

## F-1 · 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE** |
| 改动文件 | **只改了一个**:`internal/gateway/openai_test.go`(`openai.go` **一个字没动**) |
| 提交 | 见 §F-6(本次提交) |
| 评审结论落地 | **I-1**(唯一一条 Important)——「Model 缺省落定」没有用例咬住 ⇒ 已补断言 |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**(§F-5) |
| 格式 | `git show :internal/gateway/openai_test.go \| gofmt -d` ⇒ **空**(§F-5) |
| 变异自证 | **P41-M11 / P41-M12 两条都真红**,锚点命中次数都是 1,pristine 副本 `cp` 回去 + `md5sum` 校验还原(§F-4) |

## F-2 · I-1 的问题与改法

**评审实测(EXTRA-M6)**:删掉 `ParseImageRequest` 里的

```go
	if req.Model == "" {
		req.Model = ModelAuto
	}
```

⇒ **十条用例仍然全绿** ⇒ 协调方补充说明 8 点名要写的「缺省落定」三段里,
**`Model` 这一项没有任何用例咬住**(`N` 与 `ResponseFormat` 有,评审的 EXTRA-M7 / EXTRA-M8 已证)。

**根因**:T1.4 的空 model 分支断言的是 `req.UpstreamModel() != ModelAuto`,
而 `UpstreamModel()` **无条件 `return ModelAuto`**、完全不看 receiver ⇒
这条断言**对任何输入都不可能失败** ⇒ 它是**恒真断言**,不是断言。

### 改法 1 —— T1.4 的空 model 分支改成断言**解析结果**

```go
	// 空 model ⇒ 接受,并按 auto 处理。
	req, err := ParseImageRequest([]byte(`{"prompt": "x"}`))
	if err != nil {
		t.Fatalf("空 model 应当被接受,实际 %v", err)
	}
	// ⚠️ **这条断言不能省** —— 它钉住「缺省落定」。
	// 没有它,删掉 ParseImageRequest 里「空 model ⇒ auto」那三行,十条用例仍然全绿(评审实测)。
	if req.Model != ModelAuto {
		t.Errorf("空 model 解析后 = %q,想要 %q", req.Model, ModelAuto)
	}
```

### 改法 2 —— T1.10 删掉那条**重复的摆设**

T1.10 原来有两条断言:

```go
	if opts.Model != ModelAuto { ... }          // ← 留下
	if req.UpstreamModel() != ModelAuto { ... } // ← 删掉
```

两者**断言的是同一件事**(`GenerateOptions()` 的 `Model` 就是 `UpstreamModel()` 的返回值)⇒
第二条是重复的摆设 ⇒ 删掉。

⚠️ **留下的那条 `opts.Model != ModelAuto` 是唯一能咬住「`UpstreamModel()` 改成透传」的断言** ——
它断言的是**绝对值**(`auto`),不是「两边相等」这种关系。
⚠️ 评审建议的「改成 `opts.Model != req.UpstreamModel()` 那种关系断言」**不采纳**(协调方已裁决):
关系断言在 `UpstreamModel()` 改成透传时**两边一起变** ⇒ **照样全绿** ⇒ 会削弱覆盖。
⇒ 代码里留了一条注释把这个坑写明,免得后来人「好心」改成关系断言。

**改完的 `openai_test.go` 相关片段**:

```go
	opts := req.GenerateOptions()
	if opts.Prompt != prompt {
		t.Errorf("下发的 prompt = %q,想要原文 %q", opts.Prompt, prompt)
	}
	// ⚠️ **这条钉的是「公开名 → 上游名」的映射**:输入是 gpt-image-2,下发必须是 auto。
	// 若 UpstreamModel() 改成透传,这条会红 —— 所以**不能**改成
	// 「opts.Model == req.UpstreamModel()」那种关系断言(两边一起变 ⇒ 照样全绿)。
	if opts.Model != ModelAuto {
		t.Errorf("下发的 model = %q,想要 %q", opts.Model, ModelAuto)
	}
```

**改动后的 md5**:`internal/gateway/openai_test.go` ⇒ `af8f630e897f2fb33e836ff52bd4877c`
(`openai.go` 仍是 `22ad7fea3913811f0bc61e5b020056b9`,**没动**)。

### 改完的全量输出(`go test ./internal/gateway/ -count=1 -v`)

```
=== RUN   TestParseImageRequestReadsOpenAIFields
--- PASS: TestParseImageRequestReadsOpenAIFields (0.00s)
=== RUN   TestParseImageRequestRejectsBadJSON
--- PASS: TestParseImageRequestRejectsBadJSON (0.00s)
=== RUN   TestParseImageRequestRejectsBlankPrompt
--- PASS: TestParseImageRequestRejectsBlankPrompt (0.00s)
=== RUN   TestParseImageRequestRejectsUnknownModel
--- PASS: TestParseImageRequestRejectsUnknownModel (0.00s)
=== RUN   TestParseImageRequestRejectsNGreaterThanOne
--- PASS: TestParseImageRequestRejectsNGreaterThanOne (0.00s)
=== RUN   TestParseImageRequestRejectsUnsupportedResponseFormat
--- PASS: TestParseImageRequestRejectsUnsupportedResponseFormat (0.00s)
=== RUN   TestParseImageRequestIgnoresUnknownFields
--- PASS: TestParseImageRequestIgnoresUnknownFields (0.00s)
=== RUN   TestBuildImageResponseIsOpenAIShaped
--- PASS: TestBuildImageResponseIsOpenAIShaped (0.00s)
=== RUN   TestErrorResponseShape
--- PASS: TestErrorResponseShape (0.00s)
=== RUN   TestGenerateOptionsKeepsPromptVerbatim
--- PASS: TestGenerateOptionsKeepsPromptVerbatim (0.00s)
PASS
ok  	gptrgtry/internal/gateway	1.258s
```

## F-3 · 评审的 9 条 Minor:本轮**一条都没动**

协调方已裁决:9 条 Minor(M-1~M-9)**进账本**(M409 / M411~M418),由最终整枝评审 triage。
⇒ 本轮**只改 I-1**,`openai.go` **一个字没动**,`p41Recorder` / `writeJSON` 的 Content-Type /
坏 JSON 文案 / `bytes.Equal` / `"invalid_request_error"` 字面量 / `omitempty` / 包文档 **全部保持原样**。

⚠️ 唯一例外是**本报告的勘误**(见 §F-5),不是代码。

## F-4 · 变异自证:P41-M11 / P41-M12

**纪律不变**:锚点命中次数**先打印**(≠1 立即中止,账本 M234)、
还原用 **pristine 副本 `cp` 回去 + `md5sum` 校验**、**全程没用 `git checkout --`**、
临时脚本与 pristine 副本在**仓库外** `D:/tmp/p41-fix1/`、**跑完已删除、不提交**。

**pristine 的 md5**:
- `internal/gateway/openai.go` ⇒ `22ad7fea3913811f0bc61e5b020056b9`
- `internal/gateway/openai_test.go` ⇒ `af8f630e897f2fb33e836ff52bd4877c`

### P41-M11 —— 删掉 `ParseImageRequest` 里的「空 model ⇒ auto」缺省落定

```
=== 变异 P41-M11 ===
锚点 1/1 命中次数: 1
变异 P41-M11 已写入 .../internal/gateway/openai.go
--- RED (期望失败) ---
--- FAIL: TestParseImageRequestRejectsUnknownModel (0.00s)
    openai_test.go:157: 空 model 解析后 = "",想要 "auto"
FAIL
FAIL	gptrgtry/internal/gateway	1.301s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.325s
```

**红因对上**:空 model 解析后 `req.Model` 是**空串**而不是 `"auto"` ⇒ 正是评审 EXTRA-M6 说的那个洞,
现在**被 T1.4 咬住了** ⇒ 变异下红、还原后绿。

### P41-M12 —— 把 `UpstreamModel()` 改成**透传**(`return r.Model`)

```
=== 变异 P41-M12 ===
锚点 1/1 命中次数: 1
变异 P41-M12 已写入 .../internal/gateway/openai.go
--- RED (期望失败) ---
--- FAIL: TestGenerateOptionsKeepsPromptVerbatim (0.00s)
    openai_test.go:350: 下发的 model = "gpt-image-2",想要 "auto"
FAIL
FAIL	gptrgtry/internal/gateway	1.449s
--- RESTORE (cp pristine) ---
22ad7fea3913811f0bc61e5b020056b9 *.../internal/gateway/openai.go
--- GREEN (期望通过) ---
ok  	gptrgtry/internal/gateway	1.343s
```

**红因对上**:输入是 `gpt-image-2` 时**下发的不再是 `auto`** ⇒ 上游会收到它不认的名字
(`internal/imgapi` 的 `model()` 只把空串换成 `auto`,别的名字原样下发)⇒ 正是 L5 说的
「静默换一个模型是最难查的一类错」。

## F-5 · 报告勘误(不改写正文,只在这里订正)

**勘误 1 —— 「不许用 `net/http/httptest`」这条禁令**:
- 上面 **§3 末段**与 **§7 约束表**里那句「**不许用 `net/http/httptest`**」,
  **当时(2026-12-03 第一轮)是协调方 brief 的原话**(旧版执行契约第 3 条),
  我当时是**照办**的(自写 `p41Recorder` 而不用 httptest)。
- ⚠️ **现已作废**:协调方在 `f99cb1b` 里把它改成「**允许**用 httptest」
  (补充说明 10 / 执行契约第 3 条:`httptest.NewRecorder()` / `httptest.NewRequest()` **不碰网络**)。
  ⇒ 真正的硬约束是「**不许访问任何真实域名**」。
- ⇒ §7 约束表那一行的自查结论应读作「**httptest 允许但没用**(纯函数用不上)」,
  而不是「不许用」。
- ⚠️ `internal/gateway/openai_test.go:16-17` 那段注释仍写着「**不用 `net/http/httptest`**」——
  按协调方裁决,评审的 M-1(自写 recorder 重复实现了标准库 / 注释误导)本轮**不改**,
  留给最终整枝评审 triage。**这里只是把「那是个禁令」的误解澄清掉**:那**不是**仓库规矩。

**勘误 2 —— §2.3「偏离 ②」**:
- 上面 §2.3 说「参考实现的代码块里**没有** `writeError`」——
  ⚠️ 这在**实施时属实**(我拿到的 Task 1 brief 的 §三·3.1 代码块里确实只有
  `buildImageResponse` 与 `writeJSON`),但**协调方随后在 `f99cb1b` 里把 `writeError`
  补进了 §3.1**(补充说明 9:`writeError` 放协议层,Task 2 **不许再定义一份**)。
- ⇒ 评审的归一化逐字比对确认:当前 `openai.go` 与**现行** §3.1 **逐字一致**。
  ⇒ §2.3 的两条「待协调方拍板的偏离」**已被协调方拍掉**(偏离 ① 的三段现已是 §3.1 的一部分),
  **不是**遗留分歧。

## F-6 · 验收命令的真实输出

### `go build ./...`

```
=== go build ./... ===
(OK)
```

### `go vet ./...`

```
=== go vet ./... ===
(无输出 = OK)
```

### `go test ./... -count=1`

```
ok  	gptrgtry/cmd/regtest	0.529s
ok  	gptrgtry/internal/auth	0.284s
ok  	gptrgtry/internal/browserfp	0.650s
ok  	gptrgtry/internal/fingerprint	0.667s
ok  	gptrgtry/internal/gateway	1.626s
ok  	gptrgtry/internal/httpclient	0.820s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.430s
ok  	gptrgtry/internal/mailbox	1.762s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.637s
ok  	gptrgtry/internal/pool	4.666s
ok  	gptrgtry/internal/pool/authrefresh	0.203s
ok  	gptrgtry/internal/pool/errmap	0.596s
ok  	gptrgtry/internal/pool/imgquota	0.227s
ok  	gptrgtry/internal/pool/sqlite	2.889s
ok  	gptrgtry/internal/prooftoken	0.768s
ok  	gptrgtry/internal/proxy	0.269s
ok  	gptrgtry/internal/register	0.319s
ok  	gptrgtry/internal/sentinel	0.361s
ok  	gptrgtry/internal/so	0.527s
ok  	gptrgtry/internal/totp	0.505s
ok  	gptrgtry/internal/turnstile	0.760s
ok  	gptrgtry/internal/util	0.645s
```

### 索引版 gofmt(**看索引,不看工作区**)

```
$ git show :internal/gateway/openai_test.go | gofmt -d
(以上无输出 = 干净)
$ git show :internal/gateway/openai.go | gofmt -d
(以上无输出 = 干净)
```

> ⚠️ **没有对全仓库跑 `gofmt -w`**。

### 提交内容(只两个文件,且 `openai.go` 未改动)

```
$ git diff --cached --numstat
271	0	docs/orchestration/reports/P4-1-task1-report.md
7	5	internal/gateway/openai_test.go
```

⇒ `openai.go` **一行没动**(与现行 brief §3.1 逐字一致);
`openai_test.go` 只动了 T1.4 与 T1.10 各一处断言(共 +7 / -5 行);
报告是**纯追加**(§F-1 起,271 行,0 删除)。

## F-7 · 本轮的顾虑

**无新顾虑**。fix 轮 1 只涉及测试断言的强度,不涉及实现;
`internal/gateway/openai.go` **与现行 brief §3.1 逐字一致**,Task 2 的交接说明不变(§9)。
