# P4-1 Task 1 评审 —— 协议层(OpenAI 兼容的生图请求/响应/错误体)

- **评审对象**:代码 `cb9ea5c`(两个文件)+ 实施者报告 `c7b7d7a`;BASE `577fa37`,HEAD `f99cb1b`
- **工作目录**:`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **需求(唯一事实来源)**:`.superpowers/sdd/2026-12-03-p4-1-gateway-images-generations/task-1-brief.md`
- **实施者报告**:`docs/orchestration/reports/P4-1-task1-report.md`
- **评审包**:`.superpowers/sdd/2026-12-03-p4-1-gateway-images-generations/review-task1-impl.diff`(616 行)
- **评审方式**:**读真实代码 + 自己重跑**(不是只读 diff):
  `go build ./... && go vet ./... && go test ./... -count=1`(24 个包全绿)、
  `git show :<file> | gofmt -d`(两文件零输出)、
  把工作树整份拷到**仓库外** `D:/tmp/p41-review/` 后**独立重跑了 P41-M1~P41-M5 五条变异 + 三条自加变异**
  (锚点先打印命中数、≠1 中止、pristine 副本 `cp` 回去 + md5 校验、**全程没用 `git checkout --`**),
  并把 `internal/gateway/openai.go` 与 brief §三·3.1 的参考实现代码块做了**归一化逐字比对**。
  评审**没有改动** `internal/gateway/` 下的任何文件;临时副本已删除。

---

## 一、两条裁决

| 项 | 裁决 |
|---|---|
| **规格符合性** | ❌ **不符合(1 条)** —— 实现本身与 brief 逐字一致、决策 L4~L11/L22 全部落地、10 条用例函数名逐字一致、P41-M1~M5 五条变异真红且红因对得上;**唯一的不符项在 T1.4**:它的「空 model ⇒ 接受(当 auto)」断言是**恒真**的 ⇒ 协调方补充说明 8 明确要求的「Model 缺省落定**可观测**」实际**没有测试覆盖**(实测:删掉那段,十条用例照样全绿)。详见 §二·2.4 |
| **代码质量** | ❌ **不通过** —— **0 条 Critical、1 条 Important**(上面那条恒真断言/覆盖缺口)、**9 条 Minor**。Minor 不进修复循环,进账本 |

**总体结论:需要进 fix 循环,但只有 1 条 Important,且是**一行**测试改动**
(`internal/gateway/openai_test.go` 的 T1.4 空 model 分支补一条 `req.Model != ModelAuto` 的断言)。
**代码本身不需要动** —— `internal/gateway/openai.go` 与 brief §三·3.1 的参考实现**逐字一致**(归一化比对 IDENTICAL)。

---

## 二、规格符合性逐条对照

### 2.1 brief §三·3.1 参考实现 —— 逐字比对

评审把 brief 里的 `go` 代码块抽出来,与索引里的 `internal/gateway/openai.go` 做**换行归一化后的逐字比对**:

```
IDENTICAL      (difflib 归一化后零差异)
```

⇒ 协调方在 `f99cb1b` 里已把「缺省值落定三段」与 `writeError` 补进 §3.1 代码块,
**实施者照抄 ⇒ 与 brief 零偏差**。这条同时说明:**任务提示里点名的三条「有意偏离」都不是偏离**,
且评审确认当前 brief 的 §3.1 **确实包含** `writeError`(第 451~463 行)。

### 2.2 brief §五 的 T1.1~T1.10 —— 十条都在,函数名逐字一致

| 编号 | brief 要求的断言 | 实现的断言 | 评审结论 |
|---|---|---|---|
| T1.1 | `model`/`prompt`/`n`/`size`/`response_format` 按 OpenAI 字段名读对 | `openai_test.go:57` 逐字段比对,**外加** `quality`/`style`/`user` 也读进来了 | ✅ |
| T1.2 | body 不是合法 JSON ⇒ `*BadRequest` | 4 种坏 body(`{"model":` / `not json at all` / 空 / 尾逗号)⇒ `errors.As` 到 `*BadRequest` + `Type` 断言 | ✅ |
| T1.3 | prompt 空串/纯空白 ⇒ `*BadRequest` | 空串 / 3 空格 / `\n\t ` / 字段缺省 四种;并断言错误信息含 "prompt" | ✅ |
| T1.4 | 不认识的 model ⇒ `*BadRequest`;空 model ⇒ **接受**(当 auto) | 4 个非法 model 被拒、2 个公开名放过、**空 model 被接受**;但「当 auto」断言的是 `req.UpstreamModel()` | ❌ **见 §二·2.4** |
| T1.5 | `n=2` ⇒ `*BadRequest` 且 `Code=="unsupported_n"`;缺省/0/负数 ⇒ 1 | 三种 body 都断言 `req.N == 1` | ✅ |
| T1.6 | `response_format="url"` ⇒ `*BadRequest`;缺省 ⇒ `b64_json` | 断言 `Code=="unsupported_response_format"` + 缺省 `req.ResponseFormat == ResponseFormatB64` | ✅ |
| T1.7 | 带未知字段 ⇒ **不报错** | `background`/`output_format`/`partial_images`/`stream`/`moderation` 五个字段 | ✅ |
| T1.8 | `created` 是 unix 秒;`b64_json` 是**标准 base64** 且解回原始字节;`data` 是数组不是 null | 用 `0xfb 0xff 0x00 0x10` —— 标准 `+/8AEA==` 与 URL-safe `-_8AEA==` **确实可区分**(评审独立算过);另加空结果时 `"data":[]` | ✅ |
| T1.9 | `{"error":{message,type,param,code}}`,`param`/`code` 序列化出来是 **null** | 逐字比对整个 JSON 串 + `writeError` 的状态码/Content-Type | ✅ |
| T1.10 | 提示词首尾空白与换行**原样**;`Model` 换算成 `auto` | `\n  一只戴眼镜的猫\n  在写代码  \t` 原文比对(JSON 转义解出来带空白) | ⚠️ prompt 部分扎实;`Model` 那两条断言恒真(见 §三·M-1) |

### 2.3 brief §六 的 P41-M1~P41-M5 —— 五条**真红**、红因**对得上**(评审独立复现)

评审把整份工作树拷到 `D:/tmp/p41-review/`(仓库外),逐条施加变异,锚点先打印命中次数、
命中数 ≠ 1 立即中止,还原用 pristine 副本 `cp` 回去 + md5 校验:

| 编号 | 锚点命中 | 评审实测的红因 | 与 brief 说的红因 | 结论 |
|---|---|---|---|---|
| P41-M1 | 1/1 | `--- FAIL: TestParseImageRequestRejectsNGreaterThanOne`:`n=2 不该被接受,实际解析成 {… N:2 …}` | 「n=2 被当成 1 放行 ⇒ 拿不到 `*BadRequest`」 | ✅ 红因对上(实现里 `N` 落定为 2 而不是 1,但**缺的正是 `*BadRequest`**,与 brief 的红因同指) |
| P41-M2 | 1/1 | `--- FAIL: TestParseImageRequestRejectsUnsupportedResponseFormat`:`response_format=url 不该被接受…{… ResponseFormat:url …}` | 「`"url"` 被放行 ⇒ 拿不到 `*BadRequest`」 | ✅ |
| P41-M3 | 1/1 | `--- FAIL: TestParseImageRequestRejectsBlankPrompt`:`body "{\"prompt\": \"\"}" 不该被接受,实际解析成 {… Prompt: …}` | 「纯空白的 prompt 被放行」 | ✅ **真红,不是编译错** |
| P41-M4 | 1/1 | `--- FAIL: TestParseImageRequestRejectsUnknownModel`:`model "dall-e-3" 不该被接受…` | 「乱写的 model 被放行」 | ✅ |
| P41-M5 | 1/1 | `--- FAIL: TestBuildImageResponseIsOpenAIShaped`:`标准 base64 解不开 "-_8AEA==":illegal base64 data at input byte 0` | 「标准 base64 解不开 ⇒ 解出来的字节对不上」 | ✅ |

- 五条还原后 md5 全部回到 `22ad7fea3913811f0bc61e5b020056b9`,**重新绿**。
- ⚠️ **P41-M3 的改写是否等价?评审独立判断:等价。**
  `strings.TrimSpace(r.Prompt) == "\x00"` 对任何输入都不可能成立(`TrimSpace` 只产生 Unicode 空白,不可能产出 NUL)
  ⇒ **空白 prompt 100% 被放行** ⇒ 与「整段删掉」的行为完全相同;且 `strings` 仍被引用 ⇒ **不会**退化成编译失败。
  评审实跑确认:红在 `TestParseImageRequestRejectsBlankPrompt` 的**断言**上,不是 build failed。**不作为偏离上报**。
- 实施者补的 S1~S5(给 T1.1/T1.2/T1.7/T1.9/T1.10 补红→绿证据)**超出 brief 要求**,方向也对;
  其中 S4(`param`/`code` 加 `omitempty` ⇒ 字段被省略)确实让 T1.9 真红 —— 说明 T1.9 的 null 断言**不是恒真**。

### 2.4 ❌ 唯一的不符项 —— T1.4 的「空 model ⇒ 接受(当 auto)」是**恒真断言**,「Model 缺省落定」无覆盖

- **brief 依据**:
  - §五 T1.4:「`model` 不在 {`gpt-image-2`, `auto`, 空} ⇒ `*BadRequest`;**空 model ⇒ 接受(当 auto)**」
  - **协调方补充说明 8**:「T1.4 / T1.5 / T1.6 要求「缺省 ⇒ 某个确定值」**可观测**
    ⇒ 参考实现早期版本(把空串/0 原样留着)**过不了那三条断言**。**别删这三段。**」
- **实现现状**(`internal/gateway/openai_test.go:149-156`):
  ```go
  // 空 model ⇒ 接受,并按 auto 处理。
  req, err := ParseImageRequest([]byte(`{"prompt": "x"}`))
  ...
  if req.UpstreamModel() != ModelAuto {   // ← 恒真
      t.Errorf(...)
  }
  ```
  `UpstreamModel()` 的实现(`internal/gateway/openai.go:182-184`)**无条件 `return ModelAuto`**,
  **完全不看 receiver** ⇒ 这条断言对**任何**输入都不可能失败 ⇒ 恒真。
- **实证**(评审自加变异 **EXTRA-M6**:只删掉 `ParseImageRequest` 里的 `if req.Model == "" { req.Model = ModelAuto }`):
  ```
  === EXTRA-M6 去 Model 缺省落定 ===
  锚点命中次数: 1
  --- RED? rc=0 ---            ← 全部测试照常通过!
  ok  	gptrgtry/internal/gateway	1.242s
  ```
  对照组(证明同一手法是有效的):
  ```
  === EXTRA-M7 去 ResponseFormat 缺省落定 ===  rc=1  FAIL: 缺省 response_format = "",想要 "b64_json"
  === EXTRA-M8 去 N 缺省落定 ===              rc=1  FAIL: n = 0,想要 1 / n = -3,想要 1
  ```
  ⇒ **N 与 ResponseFormat 的缺省落定有测试咬住,唯独 Model 没有。**
- **为什么算不符**:协调方补充说明 8 的**理由句**是「T1.4 要求『缺省 ⇒ 某个确定值』**可观测**」;
  实现里的 T1.4 **没有让 Model 的缺省落定变成可观测**(它观测的是恒定的上游 slug),
  ⇒ 这条被写进代码、又被协调方点名要求写的行为,**删掉不会有任何用例变红**。
  这正是「断言的是不是它该断言的东西」这一条要抓的东西。
- **建议改法(一行)**:在 T1.4 的空 model 分支把断言换成解析结果的落定值:
  ```go
  if req.Model != ModelAuto {
      t.Errorf("空 model 的 Model = %q,想要落定为 %q", req.Model, ModelAuto)
  }
  ```
  ⇒ 补上后 EXTRA-M6 会真红(与 M7/M8 同等保护)。
- **注**:这是**测试断言强度**的问题,**不是实现缺陷** —— 实现里 `ParseImageRequest` 确实把空 model 落定成了 `auto`
  (`openai.go:136-138`),行为是对的。

### 2.5 brief §二 的决策 —— 逐条落地

| 决策 | 落地位置 | 结论 |
|---|---|---|
| **L4** 字段名照 OpenAI 规范;**未知字段一律忽略**(不许 `DisallowUnknownFields`) | `ImageRequest` 的 json tag(`model`/`prompt`/`n`/`size`/`response_format`/`quality`/`style`/`user`);`ParseImageRequest` 用 `json.Unmarshal` | ✅ |
| **L5** `model` 只接受 `gpt-image-2` 与 `auto`,其余 400;换算**由网关自己做** | `Validate` 的 `switch r.Model`(`""`/`auto`/`gpt-image-2` 三选一);`UpstreamModel()` 恒返回 `auto` | ✅ |
| **L6** prompt 空(空串或纯空白)⇒ 400,本地拦 | `Validate` 的 `strings.TrimSpace(r.Prompt) == ""` | ✅ |
| **L7** `n` 缺省 1;`<1` 当 1;`>1` ⇒ 400 且不许静默只返一张 | `Validate` 的 `if r.N > 1` + `Code: "unsupported_n"`;`ParseImageRequest` 的落定 | ✅ |
| **L8** `response_format` 只支持 `b64_json`;`url` ⇒ 400(不许糊 `data:` URL) | `Validate` 的 `switch r.ResponseFormat` + `Code: "unsupported_response_format"` | ✅ |
| **L9** `size`/`quality`/`style`/`user` **接受但忽略**,不许因此 400 | 结构体有字段、校验不拦;`GenerateOptions` 只映射 `Prompt`+`Model` | ✅ |
| **L10** 响应体 `{"created": <unix 秒>, "data":[{"b64_json": 标准 base64}]}`;`data` 是数组不是 null | `buildImageResponse`:参数是 `int64 created`;`base64.StdEncoding`;`make([]ImageData, 0, len(images))` ⇒ 空结果是 `[]` | ✅ |
| **L11** 错误体 `{"error":{message,type,param,code}}`,`param`/`code` 是 **null** | `ErrorDetail.Param/Code` 是 `any` 的 nil ⇒ 序列化成 `null` | ✅ |
| **L20** 时钟注入 | 协议层只收 `created int64`(unix 秒);`ServerOptions.Now` 是 **Task 2** 的事 ⇒ **Task 1 无落地义务** | ✅ 不适用 |
| **L22** 提示词:**检查用 `TrimSpace`,下发用原文** | `Validate` 用 `TrimSpace`;`GenerateOptions` 用 `r.Prompt` 原文 | ✅ |

### 2.6 协调方补充说明 1~11 / 执行契约 1~11

| 条目 | 结论 | 证据 |
|---|---|---|
| 补充 1:建 `internal/gateway` 包,包名 `gateway` | ✅ | `openai.go:11` `package gateway`;`openai_test.go:1` `package gateway` |
| 补充 2:`writeJSON` 第一参数是 `http.ResponseWriter` | ✅ | `openai.go:211` |
| 补充 3:import 块 = base64/json/fmt/net/http/strings + imgapi,**没有 `"bytes"`** | ✅ | `openai.go:13-21` 逐行对上 |
| 补充 4:文档注释续行不缩进(gofmt 1.19 不重排) | ✅ | `git show :internal/gateway/openai.go \| gofmt -d` **零输出** |
| 补充 5:`UpstreamModel()` **必须恒返回 `"auto"`** | ✅ | `openai.go:182-184` |
| 补充 6:`buildImageResponse`/`writeJSON`/`writeError` 是**包内**函数、名字不许改 | ✅ | 三个都在 `openai.go`,小写开头,签名与卡片一致 |
| 补充 7:不许改 `internal/pool` 与 `internal/imgapi` | ✅ | `git show --name-only cb9ea5c` 只有两个新文件;`internal/gateway` 只 import `gptrgtry/internal/imgapi`(只读 `GenerateOptions`/`Image`) |
| 补充 8:**缺省值落定三段要写** | ✅ 代码写了 | ⚠️ 但 T1.4 没让它**可观测**(§二·2.4)⇒ 本条**只落地了一半** |
| 补充 9:`writeError` 放协议层 | ✅ | `openai.go:228` |
| 补充 10:`net/http/httptest` **允许**用 | ✅ 代码没用,也不违规(允许 ≠ 必须) | ⚠️ 但实施者报告把它当成禁令(§三·M-2) |
| 契约 1:工作目录 = 本 worktree | ✅ | 评审与实施都在同一 worktree |
| 契约 2:只许建/改两个文件;不许建 `server.go`/`scheduler.go`/`server_test.go` | ✅ | 提交只含 `openai.go` + `openai_test.go`;`internal/gateway/` 下**只有这两个文件** |
| 契约 3:测试必须离线,不许访问真实域名 | ✅ | 两个文件里**没有 `http.Client`、没有 `net.Dial`、没有域名**;`httptest` 也只是**注释**里出现 |
| 契约 4:不许 `time.Sleep` | ✅ | `grep time.Sleep` 零命中 |
| 契约 5:完工前 build/vet/test 全绿 | ✅ | 评审复跑:`go build ./...` OK、`go vet ./...` 无输出、`go test ./... -count=1` **24 个包全绿** |
| 契约 6:格式检查看索引 | ✅ | 评审复跑 `git show :<file> \| gofmt -d` 两个文件**都空** |
| 契约 7:显式路径提交 + `Co-Authored-By` + 不改任务卡状态字段 | ✅ | `cb9ea5c` 的 message 末尾有 `Co-Authored-By: Claude Code <noreply@anthropic.com>`;任务卡状态字段是协调方在 `f99cb1b` 改的 |
| 契约 8:报告内容齐备 | ⚠️ 见 §三·M-2、M-3(两处引用过时/失准) | |
| 契约 9:锚点命中次数先打印、≠1 中止;pristine `cp` + md5;不用 `git checkout --` | ✅ | 报告 §5/§6 有锚点次数与 md5;**评审独立复算的 pristine md5 与报告里的完全一致**(`22ad7fea…` / `94621e5d…`) ⇒ 报告里的 md5 是真的 |
| 契约 10:T1.1~T1.10 函数名逐字一致,一条不少 | ✅ | 评审按名字逐个找到,十个都在 |
| 契约 11:不许顺手改 `internal/imgapi` 的 `model()` | ✅ | 零改动 |

### 2.7 硬性约束复核(评审自己查的)

| 约束 | 结论 | 复核方式 |
|---|---|---|
| **真实凭据只走 env/CLI;代码/测试/文档/提交信息里不出现真实邮箱、密码、token、TOTP 密钥、代理口令** | ✅ | 两个新文件扫 `password|secret|token|totp|proxy://|Authorization|@` ⇒ **零命中**;测试里只有 `"a red panda coding"`、`"user-123"`、`"file-1"`、`"image.png"`、`"image/png"` 这类占位值 |
| **测试全部离线** | ✅ | 无任何网络调用;纯函数 |
| **错误信息里不回显凭据** | ✅ | `writeError` 只写调用方给的文案;`badRequest` 的文案是固定的中文短语 + 客户端自己传的 `model`/`response_format`/`n`(**不是凭据**) |
| **注释与文档用中文,标识符英文;注释说「为什么」** | ✅ | 注释全是中文,且大量解释了「为什么」(如「不许静默只返一张 —— 客户端要 3 张却只拿到 1 张,比直接报错难查得多」) |
| **标点口径(句号全角 `。`,逗号/冒号/分号/括号半角)** | ✅ | 脚本扫全角 `，：；（）、` ⇒ 命中的 3 处全是**顿号「、」**(仓库既有风格,`internal/auth`、`internal/browserfp`、`internal/imgapi` 等 10+ 个文件都在用,brief 的规则也**没有**把顿号列进去)⇒ 不算违规;另扫「中文后跟半角 `.`/`!`/`?`」⇒ **零命中** |
| **本 Task 只许建/改两个文件** | ✅ | `git show --name-only cb9ea5c` = 2 个文件;`internal/pool/**`、`internal/imgapi/**` **零改动**;`server.go`/`scheduler.go`/`server_test.go` **不存在** |
| **`core.autocrlf=true`,格式看索引** | ✅ | 索引版 `gofmt -d` 两个文件都空 |
| **提交信息带 `Co-Authored-By`** | ✅ | `cb9ea5c` 有 |
| **变异自证:锚点次数先打印、≠1 中止;pristine + md5;不用 `git checkout --`** | ✅ | 评审独立复现五条,md5 对得上 |
| **临时探针用完即删、绝不提交** | ✅ | 提交里只有两个 `.go`;实施者的临时目录 `D:/tmp/p41-task1/` **已不存在**;评审自己的临时副本 `D:/tmp/p41-review/` **已删除** |

---

## 三、发现

### Critical

**无。**

### Important

#### I-1 · `internal/gateway/openai_test.go:154`(连带 `:344`、`:347`)—— 恒真断言 ⇒ 「Model 缺省落定」无覆盖

- **问题**:`UpstreamModel()` 无条件返回 `"auto"`(`openai.go:182-184`),
  所以 `req.UpstreamModel() != ModelAuto`(`:154`)、`opts.Model != ModelAuto`(`:344`)、`req.UpstreamModel() != ModelAuto`(`:347`)
  这三条断言**对任何输入都不可能失败** ⇒ 它们不是「断言」,是「摆设」。
  连带后果:协调方补充说明 8 点名要写的「空 model ⇒ `auto` 落定」这段代码**没有任何用例咬住**
  (评审实测 EXTRA-M6:删掉它 ⇒ **十条用例全绿**)。
- **建议改法**:
  1. T1.4 的空 model 分支改成断言**解析结果**:`if req.Model != ModelAuto { t.Errorf(...) }`;
  2. T1.10 里那两条恒真断言,改成断言「`GenerateOptions` 用的就是 `UpstreamModel()` 的结果」这一**关系**
     (`opts.Model != req.UpstreamModel()`),或直接删掉其中一条(留一条即可)——
     否则将来有人把 `UpstreamModel()` 改成按 model 分派,这两条断言仍然不会红。
- **为什么会出事**:本卡的 `model` 换算是**网关自己的活**(协调方补充说明 5、账本 M408 的根因就是
  「`internal/imgapi` 不会替我们换」)。若这条链路将来被改坏(例如有人让 `UpstreamModel()` 透传 `gpt-image-2`),
  **现有十条用例一条都不会红** ⇒ 上游收到它不认的名字 ⇒ 生图静默失败或走错模型,
  而这正是 brief L5 说「静默换一个模型是最难查的一类错」的那一类。

### Minor(进账本,不进修复循环)

| 编号 | 位置 | 问题 | 建议 | 为什么重要 |
|---|---|---|---|---|
| **M-1** | `openai_test.go:16-17` | 自写 `p41Recorder`(25 行)重复实现了标准库 `httptest.NewRecorder()`;注释写「不必把测试依赖拖到 httptest 上」—— 但 `httptest` 是**标准库**,零额外依赖,这个理由站不住。⚠️ 账本 **M409** 已明确「不许引入 httptest」那句禁令**作废**,现在的 brief(补充说明 10 / 执行契约 3)写的是**允许** | 换成 `httptest.NewRecorder()`,删掉 `p41Recorder`;或至少把注释改成「本 Task 用例是纯函数,自写一个最小 recorder 以免多引一个包」这种**不引用已作废禁令**的说法 | 注释误导后来人:读代码的人会以为「仓库禁止 httptest」,从而继续复制这段自制实现 |
| **M-2** | 实施者报告 §3 末段、§7 约束表「**不许用 `net/http/httptest`** \| ✅ 自写 `p41Recorder`」 | **报告失准**:当前 brief 的执行契约第 3 条与协调方补充说明 10 写的是「**允许**用 httptest」,报告把**已作废**的旧禁令当成了硬约束来自查 | 报告改成「httptest 允许但没用(纯函数用不上)」 | 账本里会留下一条**与 brief 相反**的「自查通过」,后续 Task 2 的实施者读到会以为规则还在 |
| **M-3** | 实施者报告 §2.3「偏离 ② —— 自己实现了 `writeError`(参考实现的代码块里**没有**它)」 | **事实已过时**:当前 brief 的 §三·3.1 代码块**已经包含** `writeError`(第 451~463 行),协调方在 `f99cb1b` 里补进去了。评审比对确认实现与 §3.1 **逐字一致** | 把「偏离 ②」改成「照抄 §3.1(含 `writeError`)」 | 报告把**已经裁决的事项**仍记成「待协调方拍板的偏离」⇒ 账本里会多一条假分歧 |
| **M-4** | `openai.go:211-222` | `writeJSON` 的**序列化失败分支**直接写裸 JSON 字符串,**没设 `Content-Type`**(⇒ 客户端拿到的是 `text/plain` 的 500),且这段字面量与 `ErrorResponse` 的形状**重复维护**(将来给 `ErrorDetail` 加/改字段,这里不会跟着变) | 在写 500 前先 `w.Header().Set("Content-Type", "application/json")`;字面量改成 `writeJSON`-式的结构体(或留注释说明「手写是因为不能递归调 `writeJSON`」) | 客户端按 `Content-Type: application/json` 解析会炸;形状漂移后两种错误体的字段名会对不上 |
| **M-5** | `openai.go:128` | 坏 JSON 的文案「请求体不是合法的 JSON」把**语法错**与**类型错**混为一谈:`{"n": "2"}`、`[1,2]`、`"x"` 都是**合法 JSON**,却也被说成「不是合法的 JSON」 | 文案改成「请求体不是合法的 JSON 对象」(或按 `json.Unmarshal` 的错误类型分开措辞) | 客户端/运维看到「不是合法 JSON」会去查网络层(截断/编码),而真实原因是字段类型不对 ⇒ 查错方向 |
| **M-6** | `openai_test.go:254` | 用 `string(got) != string(raw)` 比较字节切片 | 换 `bytes.Equal(got, raw)` | 惯用法;`string()` 转换每次都分配,测试里无所谓但示范作用差 |
| **M-7** | `openai.go:161-165`、`:170-174` vs `:114-119` | 两处手写 `&BadRequest{Message:…, Type: "invalid_request_error", Code: …}`,`"invalid_request_error"` 这个字面量在**三处**重复(prompt/model 两条走 `badRequest()` 助手,另两条手写) | 给 `badRequest()` 加一个带 code 的变体(如 `badRequestCode(code, format, args...)`),或让助手接受 code | 错误类型改口径时要改三处,漏一处就会出现「有的 400 是 `invalid_request_error`、有的是别的」 |
| **M-8** | `openai.go:71-73` | `ImageData.B64JSON` / `URL` 带 `omitempty` ⇒ 若某张图的 `Data` 为空(上游给了空字节),`b64_json` 会被**整个省略**,客户端收到 `{}` 而不是 `{"b64_json":""}` | 去掉 `B64JSON` 的 `omitempty`(参考实现也是这样,故只记账) | 客户端按 `data[0].b64_json` 取值会拿到 `undefined` 而不是空串 ⇒ 解码报错的位置离原因很远 |
| **M-9** | `openai.go:1-10` | 包文档注释提到 `server.go` / `internal/pool/imgquota.NewClient` / `errmap.Map`,但**本包此刻没有**这些依赖、也没有 `server.go` | Task 2 落地时这段注释才成立;Task 2 完成后一并核对即可(参考实现原文如此) | godoc 会指向不存在的文件;但 Task 2 马上会补上 ⇒ 记一笔即可 |

### ⚠️ 需要协调方裁决(不是缺陷,是下游要不要多一个口子)

1. **`BadRequest.Code` 目前**没有任何**下发到 HTTP 响应体的入口**:`ErrorDetail.Code` 恒为 `nil`
   ⇒ 协议层辛苦区分的 `unsupported_n` / `unsupported_response_format` 到不了客户端。
   - brief **L11** 明确说 OpenAI 的 `code` 就是 `null` ⇒ **按 brief 现状即合规**,评审不替协调方改规格;
   - 但 OpenAI 真实行为是会把 `model_not_found` 之类的机器码放进 `code`,而且 **P4-7** 还要细分上游错误
     ⇒ **建议协调方明确**:Task 2 的 `writeError` 要不要再加一个带 code 的变体?
     (现在是 `writeError(w, status, errType, message)` 四参,加 code 就是第五参或换签名 —— **Task 2 的 brief 会按这个签名写代码**,
     所以**必须在派 Task 2 之前拍板**,否则 Task 2 落地后再改就是破坏性变更。)
2. **T1.4 的恒真断言要不要进 fix 循环?** 评审判 **要**(一行改动,见 §三·I-1):
   理由是它让协调方自己刚裁决的「缺省落定」里的 Model 一项**没有保护**。
   若协调方认为「Model 的缺省落定只是内部表示、不必被测试咬住」,也可以接受现状 ——
   但那就该把补充说明 8 的措辞改一下(它现在把 T1.4 当成「可观测」的依据),否则文档与实现长期不一致。

---

## 四、测试摘要(评审自己的复跑)

```
$ go build ./...                     → OK
$ go vet ./...                       → 无输出
$ go test ./... -count=1             → 24 个包全绿(internal/gateway 1.564s)
$ go test ./internal/gateway/ -count=1 -v
    TestParseImageRequestReadsOpenAIFields            PASS
    TestParseImageRequestRejectsBadJSON                PASS
    TestParseImageRequestRejectsBlankPrompt            PASS
    TestParseImageRequestRejectsUnknownModel           PASS
    TestParseImageRequestRejectsNGreaterThanOne        PASS
    TestParseImageRequestRejectsUnsupportedResponseFormat PASS
    TestParseImageRequestIgnoresUnknownFields          PASS
    TestBuildImageResponseIsOpenAIShaped               PASS
    TestErrorResponseShape                             PASS
    TestGenerateOptionsKeepsPromptVerbatim             PASS
    ok  gptrgtry/internal/gateway  1.341s
$ git show :internal/gateway/openai.go      | gofmt -d   → 空
$ git show :internal/gateway/openai_test.go | gofmt -d   → 空
```

**变异复现(评审独立跑,pristine 在仓库外,md5 校验还原)**:
P41-M1 / M2 / M3 / M4 / M5 五条**全部真红**,红因与 brief 说的**一一对上**(详见 §二·2.3);
自加三条:EXTRA-M7(去 `ResponseFormat` 落定)→ 红、EXTRA-M8(去 `N` 落定)→ 红、
**EXTRA-M6(去 `Model` 落定)→ 全绿 ⇒ 这就是 I-1**。

---

## 五、给协调方的处置建议

1. **派一个 fix 轮**,只改 `internal/gateway/openai_test.go`(1~3 行):T1.4 断言 `req.Model == ModelAuto`;
   T1.10 那两条恒真断言改成关系断言或合并。
2. **Minor 九条进 `docs/orchestration/deferred-minors.md`**,不进修复循环。
3. **§三·「需要协调方裁决」第 1 条(`writeError` 要不要带 code)在派 Task 2 之前必须拍板** ——
   Task 2 的 brief 会照抄这个签名。
4. 实施者报告 §2.3 的两条「待拍板顾虑」**已被协调方在 `f99cb1b` 拍掉**,报告里的措辞可以顺手订正(§三·M-2、M-3)。
5. **Task 2 的交接提示**(实施者报告 §9)评审确认可用,并补一条:
   `req.Model` / `req.N` / `req.ResponseFormat` **恒为** `auto` / `1` / `b64_json`(**前提是 `ParseImageRequest` 走的路**),
   `req.UpstreamModel()` 恒为 `auto`;**handler 里不要再判一遍** `n`/`model`/`response_format`。
