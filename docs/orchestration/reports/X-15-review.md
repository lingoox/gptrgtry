# X-15 评审 · 生图链路的读取要有界、超限不丢整次调用

**卡**：`docs/orchestration/tasks/X-15.md`（M28 + M21 + M29）
**被评审范围**：`6f0c466..851d100`（`9bd3850` 实现 / `412d175` 用例断言顺序修正 / `851d100` 报告）
**评审者**：review=subagent
**评审目录**：`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
**评审临时副本**：`C:/Users/admin/AppData/Local/Temp/x15-rev-0ea3ba39c8b0/repo`（`git archive HEAD` 导出）

---

## 一、规格逐条裁决

### 项 1 · M28 · SSE 一帧超长 ⇒ 只跳那一帧、继续解析、已解析事件不丢、内存有界、跳过可观测、0 图 + 跳过必须报错

**裁决：ADDRESSED**

| 卡片的硬要求 | 实现 | 位置 | 结论 |
|---|---|---|---|
| 一帧超上限 ⇒ 只跳过这一帧，继续解析后面的帧 | `sseLineReader.next()` 把超长的行**内容丢弃**、继续读到下一个换行 | `internal/imgapi/sse.go:140-181` | ✅ |
| 已解析出来的事件不许丢 | `parseSSE` 返回 `(events, skipped, err)`；超长帧走 `continue`，**不**产生错误、**不**终止循环 | `internal/imgapi/sse.go:64-107` | ✅ |
| 内存仍然有界（不许无上限缓冲） | 行缓冲固定 64KB（`bufio.NewReaderSize(r, 64<<10)`），单帧累积上限 `maxSSEFrameBytes`（8MB），超限内容 `buf.Reset()` 丢掉 | `internal/imgapi/sse.go:118-133 / 162-170` | ✅（实测见下） |
| 跳过必须可观测 | `parseSSE` 第二个返回值 → `runConversation` → `Result.SkippedFrames`（**新增**字段，已有字段语义未动） | `internal/imgapi/conversation.go:35-45, 85-90` | ✅（包内层） |
| 一张图都没拿到 **且** 有帧被跳过 ⇒ 必须报错 | `Generate` 里的闸门：`res.SkippedFrames > 0` ⇒ 返回错误 | `internal/imgapi/conversation.go:117-133` | ✅ |
| 错误文本里不许回显被跳过的帧内容 | 错误文本只有帧数：`imgapi: 没有拿到任何图片(SSE 有 N 帧超长被跳过)` | `internal/imgapi/conversation.go:131` | ✅ |
| 用例必须**真的**构造超长帧 | `TestParseSSE_SkipsOverlongFrameAndKeepsFollowing` 用 `strings.Repeat("x", 8<<20)`（真 8MB，不调小上限）；另一条 `TestParseSSE_SkippedCountOnlyCountsOverlongFrames` 用**调小**的上限 ⇒ **能区分**「真超长」与「上限调小而超限」 | `internal/imgapi/sse_test.go` | ✅ |

**「内存有界」实测**（评审自建探针，生成器现场吐 40 帧 × 8MB = 320MB 输入，不预分配）：

```
PROBE frames=40 skipped=40 峰值存活堆=30035640 字节 (28.6 MB)
```

⇒ 峰值存活堆与**帧数无关**（320MB 输入 ⇒ 峰值 28.6MB），内存确实有界。

**⚠️ 实现者顾虑 1 的核实（卡片前提是否与代码相符）**

卡片 §项1 第 4 条写：「上层网关会把『一个图都没拿到』当成**一次成功**记账」。
评审**独立核实**（`internal/gateway/images.go:239-251`，逐行读过）：

```go
	if res == nil || len(res.Images) == 0 {
		// ⚠️ 上游说成功了却没给图(或给了个 nil)⇒ 算系统级失败(换号),不是调用方的锅。
		trigger = pool.TriggerTransient
		oc := outwardFor(catUpstreamFailure)
		oc.message = "上游没有返回图片"
		...
	}
```

⇒ **卡片的这句前提是错的**：网关**已经**把「0 张图」记成**系统级失败（换号、对外 502）**，不是成功。
⇒ 因此：**(a) 成立** —— 卡片的这条前提应当被订正，**不因此判实现不合格**；
实现者的说法（顾虑 1）与代码相符，**不是**「修法与卡片意图不符」的情况。
⇒ 同时：卡片 §项1 第 4 条的**可执行部分**（「0 图 且 有帧被跳过 ⇒ 必须报错」）
与「理由陈述」是两层东西。理由陈述虽然错了，**可执行部分实现者照做了、且做对了** ⇒ 不判 NOT ADDRESSED。
⇒ 附带效果：新闸门把网关这一层的对外文案从「上游没有返回图片」换成了「上游请求失败」
（`internal/gateway/server.go:254-261` `upstreamMessage` 对非 `*imgapi.Error` 给固定文案），
**状态码与账号池触发不变**（都是 `TriggerTransient`），属可接受的小差异，记在 Minor-5。

### 项 2 · M21 · 三处 `io.ReadAll` 改成有上限的读；能区分「刚好等于上限」与「超过上限」；超限给明确错误且不回显响应体；上限可被测试覆盖

**裁决：ADDRESSED**（但有一处**实现引入的回归** ⇒ 见 二 · Important-1）

| 卡片的硬要求 | 实现 | 位置 | 结论 |
|---|---|---|---|
| 三处一律改成有上限的读 | `postJSON` / `getJSON` / `runConversation` 错误分支全部改走 `readLimited` | `internal/imgapi/imgapi.go:305`、`internal/imgapi/assets.go:113`、`internal/imgapi/conversation.go:244` | ✅ |
| 上限取 8MB | `maxResponseBytes int64 = 8 << 20`（与 `maxSSEFrameBytes` 同值） | `internal/imgapi/imgapi.go:253-257` | ✅ |
| 能区分「刚好等于上限」与「超过上限」 | `io.LimitReader(r, limit+1)` 读完后判 `len(data) > limit` ⇒ **不静默截断** | `internal/imgapi/imgapi.go:274-284` | ✅（有专门用例，见下） |
| 超限返回明确的错误 | `errResponseTooLarge`（`errors.Is` 可认），文本 `响应体超过上限(N 字节)` | `internal/imgapi/imgapi.go:259-263, 281` | ✅ |
| 错误文本里不许回显响应体 | 超限时 `data` 直接丢弃（`return nil, …`）；实测错误文本 = `imgapi: read /backend-api/x: 响应体超过上限(64 字节)`，不含响应体 | 评审探针 `TestProbe_OversizedErrorTextNoBody` | ✅ |
| 上限要可被测试覆盖 | 包内变量 + `shrinkResponseLimit(t, n)`（`t.Cleanup` 复原，**没有** `t.Parallel()`） | `internal/imgapi/imgapi_test.go:176-182` | ✅ |
| 错误分支的响应体超限时，**状态码分类必须留着** | `httpErrorNoBody` 复用既有 `kindForStatus` / `retryAfter`，**没有**另写一份分类逻辑 | `internal/imgapi/errors.go:127-139`、`conversation.go:244-250` | ✅（仅 `runConversation` 一处做到了，见 Important-1） |

**用例有牙核验（评审自做变异，见三 · 变异 B）**：把 `>` 改成 `>=` ⇒
`TestPostJSON_AcceptsResponseAtLimit` 真红 ⇒ 「刚好等于上限」这条边界确实被钉住了。

### 项 3 · M29 · 资产元数据只有 `url` 时有**有牙**的用例

**裁决：ADDRESSED**

- `TestDownloadAsset_FallsBackToURL`：假服务器只给 `url`、不给 `download_url`；
  断言**可观察事实**：**下载请求确实打到了那个 url**（`estuaryHit`）+ **图片字节与夹具一致** + `Filename` + `MIME`。
  ⇒ 不是「`***` 出现没出现」那种恒真断言。位置：`internal/imgapi/assets_test.go`。
- **有牙核验（评审自做变异，见 三 · 变异 D）**：删掉回退分支 ⇒ 该用例真红
  （`assets_test.go:143: downloadAsset: imgapi: /backend-api/files/file_u/download 没返回 download_url`）。

---

## 二、代码质量

### Critical（0 条）

无。没有凭据泄漏、没有静默失败、没有越界改动既有语义。

**凭据纪律核验**：
- 对 `6f0c466..851d100` 全量 diff 做了邮箱 / JWT / `sk-` / `Bearer <token>` 正则扫描 ⇒ **0 命中**；
  新用例里的值全是占位（`test-access-token`、`device-under-test`、`pt`、`crt`、`conduit-abc`、
  `conv-s`、`file_s`、`BODY-CONTENT-MUST-NOT-LEAK`、`FRAME-CONTENT-MUST-NOT-LEAK`）。
- 新错误文本只含**帧数**与**字节数**，不含上游内容。`httpErrorNoBody` 的 `reason` 是固定字符串。
- `internal/util` **一字未改**（diff stat 里没有它）；脱敏仍然只有 `internal/util` 一份
  （`internal/imgapi/errors.go:331-333` 只是薄转发，本次未动）；
  `internal/cliconf` 未碰；掩码字面量 `xxxxx` 未碰。
- 测试全部离线（`net/http/httptest`），`internal/imgapi` 内没有任何真实域名；
  `internal/imgapi` 包**不读任何环境变量**（`os.Getenv` 只出现在 `proxy_test.go` 的清环境辅助里）。

### Important（2 条）

#### Important-1 · `postJSON` / `getJSON` 在响应体超限时**把状态码与响应头一起丢掉** ⇒ 429 的分类与 Retry-After 丢失（**本次改动引入的回归**）

- **位置**：`internal/imgapi/imgapi.go:305-308`（`postJSON`）、`internal/imgapi/assets.go:113-117`（`getJSON`）。
- **问题**：改动前这两处是 `io.ReadAll`（**无上限但能读完**）⇒ 一个 10MB 的 429 错误体
  会被完整读上来 ⇒ `prepareConversation` / `downloadAsset` 走 `c.httpError(path, status, header, raw)`
  ⇒ 得到 `*imgapi.Error{Kind: ErrRateLimited, RetryAfter: …}` ⇒ **账号池拿得到冷却时长**。
  改动后 `readLimited` 超限 ⇒ 直接 `return 0, nil, nil, fmt.Errorf("imgapi: read %s: %w", …)`
  ⇒ **状态码、响应头一起没了** ⇒ 429 退化成一句普通的 `fmt.Errorf` ⇒
  `internal/pool/errmap/errmap.go:From` 走「不是 `imgapi.Error` ⇒ `pool.FailureTransient`」
  ⇒ **限流账号不被冷却，直接换号再打**（同一个号可能立刻被重新拉起来）。
- **为什么重要**：`internal/imgapi/errors.go:107-120` 自己写着
  「**冷却时长静默变成 0**（不报错、不 panic，只是冷却没了 —— 额度耗尽的号 0 秒后又被拉起来，
  正是卡片『坑』段点名的最坏误判）」。本次改动**恰好在这个场景新增了一个触发点**：
  上限存在的意义正是防「异常 / 被劫持的中间层」，而这正是那种上游会出现的形态。
- **不一致**：实现者在 `runConversation` 的错误分支**已经做对了**（`conversation.go:244-250`
  → `httpErrorNoBody`，保住分类、丢掉内容），但 `postJSON` / `getJSON` 两条路没跟上。
  同一个包里两套语义，属于该收口没收口。
- **建议修法**（3 行 + 1 条用例）：
  ```go
  raw, err := readLimited(resp.Body)
  if err != nil {
      if errors.Is(err, errResponseTooLarge) {
          // 响应体超上限 ⇒ 内容丢掉,但**状态码分类必须留着**(429 → 限流;
          // 账号池靠它算冷却时长)。与 runConversation 的错误分支同一个形状。
          return resp.StatusCode, resp.Header, nil,
              fmt.Errorf("%w: %w", errResponseTooLarge,
                  c.httpErrorNoBody(path, resp.StatusCode, resp.Header,
                      fmt.Sprintf("响应体超过 %d 字节上限(内容已丢弃)", maxResponseBytes)))
      }
      return 0, nil, nil, fmt.Errorf("imgapi: read %s: %w", path, safeTransportError(c.BaseURL+path, err))
  }
  ```
  （`%w: %w` 让 `errors.Is(err, errResponseTooLarge)` 与 `errors.As(err, &*imgapi.Error)` 同时成立，
  既保住既有用例的断言，又保住分类。）
  用例：造一个 **429 + 超上限响应体** ⇒ 断言 `isKind(err, ErrRateLimited)` 仍成立、且错误文本不含响应体内容。

#### Important-2 · 「跳过可观测」在**生产路径**上断了（建议另开一卡，不阻塞本卡）

- **位置**：`internal/imgapi/conversation.go:35-45`（字段）、`internal/gateway/images.go:203-251`（唯一生产调用方）。
- **问题**：`Result.SkippedFrames` 加上了，但网关**不看它** ⇒
  ① **成功路径**（「拿到了图，但有 N 帧被跳过」）⇒ 网关日志里**一个字都没有** ⇒ 卡片项 1 第 5 条
  「跳过了几帧不许丢（要能观测到）」在生产链路上**没有兑现**；
  ② **失败路径**（0 图 + 跳过）⇒ 新错误是普通 `fmt.Errorf`，**不是** `*imgapi.Error`
  ⇒ `internal/gateway/server.go:262-285` 的 `failureSummary` 判不出 `imgapi.Error` ⇒ 日志只写
  `生图失败: id=N unknown`；帧数**也**丢了。
- **为什么不判 NOT ADDRESSED**：卡片对这一条给出的**指定做法**（「`parseSSE` 的返回值带上被跳过的帧数；
  `runConversation` 把它传上来；`Result` 上可以加一个字段」）实现者**一字不差地做了**，
  且「不许改动已有字段的语义」也守住了。缺的是**消费方**（网关）那一行日志，
  而网关不在本卡交付物里、且改它会牵动 `internal/gateway` 的既有语义 ⇒ 记为 Important + 建议另开卡。
- **建议修法**：① 网关成功路径加一行
  `if res.SkippedFrames > 0 { s.logf("生图成功但有 %d 帧超长被跳过: id=%d", res.SkippedFrames, lease.Account.ID) }`；
  ② 把闸门那个错误改成 `*imgapi.Error`（`Kind: nil` ⇒ `errmap` 仍判 `FailureTransient`，行为不变），
  `Message` 里带帧数 ⇒ 对外文案与日志都能看到「上游没给图 + 跳过了几帧」。

### Minor（5 条）

1. **`sseLineReader` 每行新建一个 `bytes.Buffer`** ⇒ 超长帧的**累计分配**随帧数线性涨
   （实测 20 帧 × 8MB ⇒ 累计分配 334MB），峰值存活堆虽有界（28.6MB）但 GC 压力明显。
   位置 `internal/imgapi/sse.go:141`（`var buf bytes.Buffer` 在 `next()` 内）。
   建议：把 `buf` 提到 `sseLineReader` 结构体里复用（`bytes.Buffer.Reset()` 保留容量，
   且 `buf.String()` 返回的是拷贝 ⇒ 复用安全）。
2. **`internal/imgapi/assets.go:67` estuary 的图片字节仍是 `io.ReadAll` 无上限读。**
   卡片明确只列了三处 ⇒ **不算越界、不算未完成**（实现者顾虑 4 已如实上报）；
   但它是同一类（M21）的口子，建议另开一卡定一个与 8MB JSON 上限不同量级的上限。
3. **`errResponseTooLarge` 未导出**（`internal/imgapi/imgapi.go:263`）⇒ 包外无法用 `errors.Is`
   区分「响应体超限」与其它失败。卡片未要求导出，记一笔。
4. **跳帧计数只数 `data:` 行**（`internal/imgapi/sse.go:186-194`）—— 语义上「帧 = data 行」站得住，
   但若上游将来用超长的 `event:` / `id:` 行承载信息，这个口径要跟着调（实现者顾虑 6 已上报）。
5. **对外文案的小差异**：0 图 + 跳过时，网关对外文案从「上游没有返回图片」变成「上游请求失败」
   （`internal/gateway/server.go:254-261`）。**状态码（502）与账号池触发（`TriggerTransient`）不变**，
   不影响正确性；但若按 Important-2 的建议把错误改成 `*imgapi.Error`，可以把这个差异一并修回来。

### 其它核验过、没有问题的点（记录在案）

- **`bufio` 用法确实「有界」**：`bufio.NewReaderSize(r, 64<<10)` + 单帧累积上限 8MB；
  超限后 `buf.Reset()` 且**不再写入** ⇒ 峰值有界（实测 28.6MB / 320MB 输入）。
- **`ReadLine` 的语义正确**（对照 `C:/Program Files/Go/src/bufio/bufio.go` 逐行读过）：
  `ErrBufferFull` ⇒ `isPrefix=true` 且 `err=nil`（继续读）；
  EOF 且有残余数据 ⇒ `err=nil`（**末尾没有换行符的最后一行不会丢**）；
  `"\r\n"` 会被剥掉（与旧的 `Scanner` 一致）。评审探针逐条验证过：
  末尾无换行 / CRLF / EOF 处超长行 / 超长非 data 行 / 长度刚好等于上限 —— 全部符合预期。
- **错误文本不回显上游内容**：新错误只有帧数 / 字节数；`httpErrorNoBody` 的 `reason` 是固定串；
  `snippet`/`redactSecrets` 的既有链路未动（`errors.go` 只**新增**了 `httpErrorNoBody`，未改既有语义）。
- **没有另写一份脱敏 / 分类**：`httpErrorNoBody` 复用 `kindForStatus` / `retryAfter`；
  `readLimited` 的错误经既有的 `safeTransportError` 包装（`errors.Is` 链未被切断 —— 评审探针验证过）。
- **既有用例只改了解构**：`internal/imgapi/sse_test.go` 里 5 处 `parseSSE` 调用改成
  `events, _, err := parseSSE(...)`，**断言一个字没动**（diff 逐行核过）。
  `412d175` 那次修正只调了断言顺序（先查 `res` 再查图），是为了「干净地红」而不是 panic —— 好评。
- **并发**：全包**没有** `t.Parallel()`；改包内变量的两条辅助函数都带 `t.Cleanup` 复原 ⇒ 无数据竞争。
- **注释说「为什么」**：新增注释基本都解释了动机（为什么不能用 Scanner、为什么不能调大上限、
  为什么脱敏只能发生在要塞进 Message 的那一刻…），符合仓库风格；注释与文档用中文，标识符用英文。
- **`Result` 已有字段语义未改**，只**新增**了 `SkippedFrames`。
- **提交信息**：3 个提交都带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`；
  无凭据；提交范围与 `--stat` 一致（只动了 `internal/imgapi/*` 与报告）。
  （`docs/orchestration/tasks/X-15.md` 的改动在 `2de9c3b`，是**协调方**的阶段变更，不在被评审范围内；
  评审确认该提交只改 frontmatter 与执行记录，**未碰实现**。）

---

## 三、评审自做的变异自证与真实输出

**做法**：照卡片的坑段 —— `git archive HEAD | tar -x -C <tmp>/repo`（两层目录，`go.mod` 不被忽略），
锚点**按 CRLF 写**（从落地文件里按行切字节取锚点 ⇒ 天然是 CRLF），
逐字节还原 + sha1 校验，**不用** `git checkout --` / `git restore` / `git reset`。

**还原校验**：4 条变异还原后的 sha1 与实现者报告里给出的 `orig` **完全一致**
（`sse.go` = `12e0698f…`、`conversation.go` = `390cc77d…`、`imgapi.go` = `9e376750…`、`assets.go` = `bbd6279d…`）
⇒ 证实实现者报告里的 sha1 是真实文件的 sha1，且工作区与提交内容一致。

### 变异 A · 去掉「0 图 + 有帧被跳过 ⇒ 报错」这道闸门

- 锚点：`internal/imgapi/conversation.go` 第 130-132 行整块（命中数 = **1**）
- 变异：整块删除
- 编译：BUILD OK
- 对应用例真红：

```
--- FAIL: TestGenerate_NoAssetsWithSkippedFramesIsError (0.00s)
    conversation_test.go:408: 一张图都没拿到 + 有帧被跳过,必须报错,却拿到 res=&{ConversationID: Images:[] Text: SkippedFrames:1}
FAIL	gptrgtry/internal/imgapi	0.243s
```

- 还原：`RESTORED sha1=390cc77d4bf72cb21fe81dc4bfe7de1c68c36e64 orig=390cc77d… match=True`

### 变异 B · 把超限判定的 `>` 改成 `>=`（**评审自加，实现者没做过**）

- 锚点：`internal/imgapi/imgapi.go` 第 280 行 `if int64(len(data)) > limit {`（命中数 = **1**）
- 编译：BUILD OK
- 对应用例真红：

```
--- FAIL: TestPostJSON_AcceptsResponseAtLimit (0.00s)
    imgapi_test.go:224: 刚好等于上限不该报错:imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限(256 字节)
FAIL	gptrgtry/internal/imgapi	0.242s
```

⇒ **「刚好等于上限 vs 超过上限」这条边界确实有牙**（不是恒真断言）。
- 还原：`RESTORED sha1=9e37675090df34305883c39a6c423e7153978b1b orig=9e376750… match=True`

### 变异 C · 把「跳帧续读」改回「超限即整条流失败」

- 锚点：`internal/imgapi/sse.go` 第 175-178 行整块（命中数 = **1**）
- 变异：`return "", true, nil` ⇒ `return "", false, bufio.ErrTooLong`
- 编译：BUILD OK
- 对应用例真红：

```
--- FAIL: TestGenerate_ReportsSkippedFrames (0.00s)
    conversation_test.go:363: 有一帧超长但后面出了图,不该报错:bufio.Scanner: token too long
--- FAIL: TestGenerate_NoAssetsWithSkippedFramesIsError (0.00s)
    conversation_test.go:411: 报错时也该把 res 带回来(跳过的帧数在里面)
--- FAIL: TestParseSSE_SkipsOverlongFrameAndKeepsFollowing (0.02s)
    sse_test.go:148: 超长的帧只该跳那一帧,不该让整条流失败:bufio.Scanner: token too long
--- FAIL: TestParseSSE_SkippedCountOnlyCountsOverlongFrames (0.00s)
    sse_test.go:178: parseSSE: bufio.Scanner: token too long
FAIL	gptrgtry/internal/imgapi	0.306s
```

- 还原：`RESTORED sha1=12e0698f3d2a1de890e55b81c362b9dcb5fd2dd4 orig=12e0698f… match=True`

### 变异 D · 删掉资产元数据的 `url` 回退分支

- 锚点：`internal/imgapi/assets.go` 第 49-52 行（命中数 = **1**）
- 编译：BUILD OK
- 对应用例真红：

```
--- FAIL: TestDownloadAsset_FallsBackToURL (0.00s)
    assets_test.go:143: downloadAsset: imgapi: /backend-api/files/file_u/download 没返回 download_url
FAIL	gptrgtry/internal/imgapi	0.234s
```

- 还原：`RESTORED sha1=bbd6279da29317c8d9cee79d678c86a1adf7e2cb orig=bbd6279d… match=True`

### 还原后的全量验证（评审自己跑的）

```
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
go build ./... && go vet ./...     → BUILD+VET OK
go test ./... -count=1             → 全绿（无 FAIL）
go test ./internal/imgapi/ -run 'TestParseSSE|TestGenerate|TestPostJSON|TestGetJSON|TestDownloadAsset' -count=1 -v
                                   → 32 条全 PASS
```

### 评审自建的边界探针（临时文件，已删；结论已写进本报告）

| 探针 | 结果 |
|---|---|
| 末尾无换行符的最后一行 | ✅ 事件不丢 |
| CRLF 换行 | ✅ 事件正常解析（与旧 `Scanner` 行为一致） |
| EOF 处超长且无换行符 | ✅ 记 1 次跳过 |
| 超长的**非** data 行 | ✅ 不计入跳过数，且后面的帧照常解析 |
| 长度**刚好等于上限** | ✅ 不算跳过 |
| 40 帧 × 8MB（320MB 输入）的峰值存活堆 | ✅ 28.6MB（有界，与帧数无关） |
| `readLimited` 恰好 100 / 101 字节 | ✅ 100 通过、101 报错 |
| `postJSON` 超限时的错误文本 | ✅ `imgapi: read /backend-api/x: 响应体超过上限(64 字节)`（不含响应体内容） |

---

## 四、结论

### 规格裁决

| 条目 | 裁决 |
|---|---|
| 项 1 · M28 · SSE 一帧超长 | **ADDRESSED** |
| 项 2 · M21 · 响应体有上限读 | **ADDRESSED** |
| 项 3 · M29 · `url` 回退用例有牙 | **ADDRESSED** |

### 质量裁决

| 级别 | 条数 |
|---|---|
| Critical | **0** |
| Important | **2**（Important-1 建议合入前修；Important-2 建议另开卡） |
| Minor | **5** |

### 总体结论：**不通过（带 1 条必须修）**

规格三条全部 ADDRESSED；实现忠实、注释说「为什么」、用例经独立变异验证有牙、
凭据纪律与脱敏单一来源均守住、无越界改动既有语义。
**唯一挡住合入的是 Important-1**：本次改动让 `postJSON` / `getJSON` 在「响应体超上限」时
**把状态码与响应头一起丢掉**，从而让一个 429 错误体**从「限流 + 冷却」退化成「瞬时故障 + 换号」**
—— 而这正是本包 `errors.go` 自己标注的「最坏误判」，也正是这条上限存在的意义（防异常/被劫持的上游）所覆盖的场景。
修法很小（3 行 + 1 条用例），修法与 `runConversation` 错误分支已经做对的形状一致。

### 必须修的清单

1. **`internal/imgapi/imgapi.go:305-308`（`postJSON`）与 `internal/imgapi/assets.go:113-117`（`getJSON`）**：
   响应体超上限时**保留 `resp.StatusCode` 与 `resp.Header`**，用 `httpErrorNoBody`
   （与 `internal/imgapi/conversation.go:244-250` 同一个形状）构造错误，
   让 429 仍然是 `ErrRateLimited`、`Retry-After` 仍然进得了 `Error.RetryAfter` ⇒ 账号池拿得到冷却时长；
   同时用 `fmt.Errorf("%w: %w", errResponseTooLarge, …)` 保证既有用例的
   `errors.Is(err, errResponseTooLarge)` 仍成立。
   并补一条用例：**429 + 超上限响应体** ⇒ 断言 `isKind(err, ErrRateLimited)` 成立 **且** 错误文本不含响应体内容。

### 建议但不阻塞（本卡可留，记账待办）

2. **`internal/gateway/images.go:203-251`**：成功路径记一行「生图成功但有 N 帧超长被跳过」；
   并把闸门那个错误改成 `*imgapi.Error`（`Kind: nil` ⇒ 账号池行为不变），让帧数进得了日志与对外文案
   （Important-2）。
3. **`internal/imgapi/sse.go:141`**：`bytes.Buffer` 提到 `sseLineReader` 里复用，压掉超长帧的分配抖动（Minor-1）。
4. **`internal/imgapi/assets.go:67`**：estuary 图片字节的无上限 `io.ReadAll` 另开一卡（Minor-2）。
5. **卡片订正**：`docs/orchestration/tasks/X-15.md` §项1 第 4 条里
   「上层网关会把『一个图都没拿到』当成**一次成功**记账」与代码不符
   （`internal/gateway/images.go:239-251` 已经当成系统级失败处理）—— 请协调方在卡片上订正这句话。

---
---

# 修复轮 1 复评（scoped re-review）

**被复评范围**：`7c73c66`（代码 + 新用例）、`1676050`（报告追加「修复轮 1」一节）。
**复评输入**：`C:/Users/admin/AppData/Local/Temp/x15-fix1-review.txt`（提交列表 + `7c73c66` 完整 diff）。
**评审临时副本**：`C:/Users/admin/AppData/Local/Temp/x15-rev2-bf64fdb2e511/repo`（`git archive HEAD`，CRLF）。
⚠️ **范围受限**：上轮已判的 **Minor-1…5** 与 **Important-2**（网关不消费 `Result.SkippedFrames`）
不在本轮范围（协调方登记账本），本节**不**把它们重新提成本轮的必须修。

---

## 一、Important-1 修好了没有 ⇒ **修好了**

评审自建探针（临时文件，已删）实测 `postJSON` 收到 **429 + `Retry-After: 120` + 超上限响应体**时的完整形状：

```
PROBE status=429 header非空=true raw=0
PROBE 错误文本=imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限: imgapi: 被限流 (HTTP 429) retry_after=2m0s: /backend-api/f/conversation/prepare: 响应体超过 256 字节上限(内容已丢弃)
PROBE Is(errResponseTooLarge)=true
PROBE As(*Error)=true Kind=imgapi: 被限流 Status=429 RetryAfter=2m0s Message="/backend-api/f/conversation/prepare: 响应体超过 256 字节上限(内容已丢弃)"
PROBE isKind(ErrRateLimited)=true
PROBE 文本含哨兵=false
```

**逐条对上我上轮的要求**：

| 要求 | 实测 | 结论 |
|---|---|---|
| 分类保住（`Kind` 仍是 `ErrRateLimited`） | `Kind=imgapi: 被限流`、`isKind(err, ErrRateLimited)=true` | ✅ |
| `Status` 保住 | `Status=429` | ✅ |
| `RetryAfter` 从响应头保住 | `RetryAfter=2m0s`（头里给的 120s） | ✅ |
| `errors.Is(err, errResponseTooLarge)` 还在 | `true` | ✅ |
| 响应体内容不进错误文本 | 哨兵串 `BODY-CONTENT-MUST-NOT-LEAK` 不出现（`文本含哨兵=false`） | ✅ |

**端到端核实**（探针放在 `internal/gateway` 包里，跑真实的 `errmap` / 网关摘要 / 对外文案）：

```
PROBE errmap ok=true trigger=rate_limited params={... RetryAfter:2m0s ...}
PROBE trigger==TriggerRateLimited: true
PROBE upstreamMessage="/backend-api/f/conversation/prepare: 响应体超过 256 字节上限(内容已丢弃)"
PROBE failureSummary="rate_limited/429"
```

⇒ **`errmap.Map` 判成 `TriggerRateLimited` 且带着 `RetryAfter=2m0s`** ⇒
账号池**重新拿得到冷却时长** ⇒ 上轮指出的「限流账号不被冷却、直接换号再打」这条**回归已消除**。
（`failureSummary` 也从 `"unknown"` 变回 `"rate_limited/429"` ⇒ 日志可读性顺带变好。）

---

## 二、新用例有没有牙 ⇒ **有牙**（评审自做 3 条变异）

### 变异 A · `postJSON` 的超限分支整块删掉（= 改回 `0, nil, nil, err`）

- 锚点：`internal/imgapi/imgapi.go` 第 307-321 行（命中数 = **1**，960 字节）
- 变异后 sha1 = `9e37675090df34305883c39a6c423e7153978b1b`
  ⇒ **与上一轮「修复前」的 `imgapi.go` sha1 完全相同** ⇒ 这条变异**精确复现了修复前的代码**
  （实现者报告里的同一个 sha1 也对上了 ⇒ 报告属实）。
- 编译：BUILD OK；对应用例真红：

```
--- FAIL: TestPostJSON_OversizedResponseKeepsClassification (0.00s)
    imgapi_test.go:283: 判成了 imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限(256 字节),想要限流(丢了分类 ⇒ 限流账号不被冷却)
    imgapi_test.go:287: 错误链里没有 *imgapi.Error:imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限(256 字节)
FAIL	gptrgtry/internal/imgapi	0.224s
```

- 还原：`RESTORED sha1=406a48ee26d726796e9f0c7770c546f0bc258d4f orig=406a48ee… match=True`

### 变异 B · `getJSON` 的超限分支整块删掉

- 锚点：`internal/imgapi/assets.go` 第 122-127 行（命中数 = **1**，314 字节）
- 变异后 sha1 = `0db4f3c6c9d8789cc28f852c7d85e5aa95cbe7dc`（与实现者报告一致）
- 真红：

```
--- FAIL: TestGetJSON_OversizedResponseKeepsClassification (0.00s)
    imgapi_test.go:324: 判成了 imgapi: read /backend-api/files/file_x/download: 响应体超过上限(256 字节),想要限流(丢了分类 ⇒ 限流账号不被冷却)
    imgapi_test.go:328: 错误链里没有 *imgapi.Error:imgapi: read /backend-api/files/file_x/download: 响应体超过上限(256 字节)
FAIL	gptrgtry/internal/imgapi	0.224s
```

- 还原：`RESTORED sha1=ecac95797f19e82e36b1d86eeb29ac407986cd22 orig=ecac9579… match=True`

### 变异 C · **只**去掉第二个 `%w`（保留 `errResponseTooLarge`、只丢分类）—— 评审自加

这条专门验「保住分类」那组断言**是不是有独立的牙**（而不是被 sentinel 断言顺带带出来的）：

- 锚点：`internal/imgapi/imgapi.go` 第 317-320 行（命中数 = **1**）
- 变异：`fmt.Errorf("imgapi: read %s: %w: %w", path, errResponseTooLarge, c.httpErrorNoBody(...))`
  ⇒ `fmt.Errorf("imgapi: read %s: %w", path, errResponseTooLarge)`
- 编译：BUILD OK；真红：

```
--- FAIL: TestPostJSON_OversizedResponseKeepsClassification (0.00s)
    imgapi_test.go:283: 判成了 imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限,想要限流(丢了分类 ⇒ 限流账号不被冷却)
    imgapi_test.go:287: 错误链里没有 *imgapi.Error:imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限
FAIL	gptrgtry/internal/imgapi	0.222s
```

⇒ `isKind` 与 `errors.As` 两条断言**都红**，而 `errors.Is(err, errResponseTooLarge)` 那条**仍绿**
（没有报它失败）⇒ **两件事分别被钉住了**，「保住分类」不是搭便车。

### 还原后的全量验证（评审自己跑的）

```
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
go build ./... && go vet ./...                       → BUILD+VET OK
go test ./... -count=1                                → 全绿（无 FAIL）
go test ./internal/imgapi/ -run 'TestParseSSE|TestGenerate|TestPostJSON|TestGetJSON|TestDownloadAsset' -count=1 -v
                                                      → 34 条全 PASS
```

---

## 三、本轮新引入的问题

**Critical 0 条 / Important 0 条 / Minor 4 条**（全部不阻塞）。

### Minor-R1 · 错误文本里「路径 2 次、`imgapi:` 2 次」（实现者顾虑 1）

实测文本：

```
imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限: imgapi: 被限流 (HTTP 429) retry_after=2m0s: /backend-api/f/conversation/prepare: 响应体超过 256 字节上限(内容已丢弃)
```

**评审判定：不构成问题（cosmetic）。** 理由：
1. **不含凭据** —— 两处路径都是固定常量（`/backend-api/f/conversation/prepare`），无 query、无 userinfo；
   响应体内容一个字没有（哨兵断言通过）。
2. **不违反卡片方向**（「宁可丢诊断信息，也不能漏凭据」）：冗余的是诊断信息，不是凭据。
3. **这段冗余对外不可见**：网关的 `upstreamMessage`（`internal/gateway/server.go:254-261`）取的是
   `e.Message`（= 路径 + 字节数），**不取** `err.Error()`；`failureSummary` 只取分类 ⇒
   冗余只留在内部错误链里。
4. 唯一的小张力：`internal/imgapi/errors.go:51-53` 明确写着「`Kind` 的文本已经带 `imgapi: ` 前缀
   ……再加一遍就成了 `imgapi: imgapi: 被限流`」—— 本轮不是**相邻**重复（形态是
   `imgapi: read …: 响应体超过上限: imgapi: 被限流`），但方向上是同一件事。
   ⇒ **建议下一轮顺手**把外层前缀去掉：`fmt.Errorf("%w: %w", errResponseTooLarge, c.httpErrorNoBody(...))`
   ⇒ 信息量不减（内层 `Message` 已自带路径与字节数），`imgapi:` 与路径各只出现一次。
   **不阻塞本轮。**

### Minor-R2 · 超限时把状态码与响应头也返回了（实现者顾虑 2）

**评审判定：不要紧（今天是惰性的）。** 逐一核对了包内**全部 5 个生产调用点**：

| 调用点 | 写法 | `err != nil` 时会不会读 status/header |
|---|---|---|
| `internal/imgapi/assets.go:32`（`downloadAsset`） | `if err != nil { return Image{}, err }` | 否 |
| `internal/imgapi/conversation.go:166`（`prepareConversation`） | `if err != nil { return "", err }` | 否 |
| `internal/imgapi/quota.go:37`（`Quota`） | `if err != nil { return Quota{}, err }` | 否 |
| `internal/imgapi/sentinel.go:43`（prepare） | `if err != nil { return nil, "", err }` | 否 |
| `internal/imgapi/sentinel.go:102`（finalize） | `if err != nil { return nil, "", err }` | 否 |

⇒ **全部是「先判 err」**，没有任何调用点在 `err != nil` 时还去读 status/header ⇒
新语义**不改变任何现有行为**；既有用例也全部先判 err ✓。
唯一要留一句给将来：**新增调用点时必须保持「先判 err」的次序**（否则会拿着一个「有状态码但 err 非空」的返回值往下走）。

### Minor-R3 · 三条路的错误链形状不一致（实现者顾虑 3）

- `postJSON` / `getJSON`：`fmt.Errorf("imgapi: read %s: %w: %w", path, errResponseTooLarge, *Error)`
  ⇒ `errors.Is(err, errResponseTooLarge)` **成立**、`errors.As(err, &*Error)` **成立**。
- `runConversation` 的错误分支：返回**纯** `httpErrorNoBody`
  ⇒ `errors.Is(err, errResponseTooLarge)` **不成立**、`errors.As` **成立**（分类照样保得住）。

**评审判定：不是缺陷**（本轮 brief 明确要求「只修这两条路，`runConversation` 不要动」，
且它那条路的**分类本来就是对的** —— 冷却时长保得住；今天没有任何调用方依赖那条路上的 sentinel）。
**但记一笔**：这是一个潜在的坑 —— 将来若写「响应体超限 ⇒ 特殊处理」的通用代码，
会在三条路上得到三种答案。⇒ 建议将来统一（让 `runConversation` 也包上 sentinel），**不阻塞本轮**。

### Minor-R4 · **200 + 超大响应体**时错误文本写成「imgapi: 上游错误 (HTTP 200): …」

实测：`kindForStatus(200)` 返回 nil ⇒ `Error.Error()` 走「上游错误」分支，而 `Status` 仍打印 200：

```
PROBE status=200 raw=0
PROBE 文本=imgapi: read /backend-api/f/conversation/prepare: 响应体超过上限: imgapi: 上游错误 (HTTP 200): /backend-api/f/conversation/prepare: 响应体超过 128 字节上限(内容已丢弃)
PROBE As=true Kind=<nil> Status=200
```

**分类上无影响**（`Kind=nil` ⇒ `errmap` 仍判 `pool.FailureTransient`，与修复前一致 ✓），
只是文案读着别扭。⇒ 小 nit，不阻塞。

### 附 · 信息项（非缺陷）：429 的冷却时长现在**只能来自 `Retry-After` 响应头**

响应体被丢弃（凭据安全，卡片的硬要求）⇒ body 里的 `resets_in_seconds` 之类的字段读不到 ⇒
若上游只把冷却时长放在 body 里，`RetryAfter` 会是 0。实测：

```
PROBE 429无头: Kind=imgapi: 被限流 RetryAfter=0s
```

这与**既有的** `runConversation` 错误分支（`httpErrorNoBody` → `retryAfter(header, nil)`）
是同一个形状，也与 `internal/imgapi/retry.go` 记的优先级（「响应头 Retry-After > body 字段」，
且 body 字段形态**未实测**）一致 ⇒ 属**可接受的后果**，不是回归。记一笔备查。

### 本轮改动没有引入其它问题（核验过）

- **纯增量**：`7c73c66` = 118 行插入、**0 行删除**（`git show --stat`）⇒ 没有改动任何既有语义。
- **范围**：只碰了 `internal/imgapi` 的 3 个文件（`imgapi.go` / `assets.go` / `imgapi_test.go`），
  `internal/util` / `internal/cliconf` / `runConversation` / 卡片 frontmatter **一律没碰** ✓。
- **脱敏仍只有一份**：新错误复用**已存在**的 `httpErrorNoBody`（它复用既有的 `kindForStatus` /
  `retryAfter`）⇒ `internal/imgapi` 里「状态码分类只有一份」这条规矩没破 ✓。
- **凭据纪律**：错误文本只有固定路径 + 字节数；响应体内容一律丢弃；
  全量 diff 扫描邮箱 / JWT / `sk-` / `Bearer <token>` ⇒ **0 命中**；新用例全是占位值 ✓。
- **测试全部离线**：`net/http/httptest` 假服务器；未继承 `OPENAI_*`（`internal/imgapi` 包不读任何环境变量）✓。
- **断言口径**：新用例只查**真实值不出现**（哨兵串）与**该保留的还在**
  （`isKind` / `e.Status` / `e.RetryAfter` / `errors.Is`）——
  **没有**「`***` 出现没出现」那种恒真断言 ✓。

---

## 四、实现者的 4 条顾虑 —— 逐条回应

| 顾虑 | 评审结论 |
|---|---|
| 1 · 错误文本里路径与 `imgapi:` 各出现两次 | **认同，判为 Minor-R1（cosmetic，不阻塞）**。冗余不含凭据、对外不可见；建议下一轮把外层前缀去掉，信息量不减。 |
| 2 · 超限时把状态码与响应头也返回（**新语义**） | **认同，且已核实不要紧**（5 个生产调用点全部先判 err ⇒ 惰性）。给将来留一句：新增调用点必须保持「先判 err」的次序。 |
| 3 · `runConversation` 不保留 `errResponseTooLarge` ⇒ 三条路形状不一致 | **认同，判为 Minor-R3（不是缺陷）**：那条路的分类本来就是对的、今天没有调用方依赖它；但「将来写通用代码会得到三种答案」这个坑记一笔，建议将来统一。 |
| 4 · 账本上的 Important-2 与 Minor-1…5 本轮没碰 | **认同** —— 与本轮 brief 一致（范围受限），本节也未把它们重提为必须修。 |

**没有「被当成小事放过」的顾虑** —— 4 条我都独立核验过（顾虑 2 用 5 个调用点的代码逐个核、
顾虑 3 用三条路的错误链实测核），没有一条被草率放过。

---

## 五、修复轮 1 结论

### 总体结论：**通过**

- ✅ **Important-1 已修好**：分类（`Kind=ErrRateLimited`）、`Status=429`、
  `RetryAfter`（响应头 → 2m0s）、`errors.Is(err, errResponseTooLarge)` **全部保住**；
  端到端核实 `errmap.Map` ⇒ `TriggerRateLimited` + `RetryAfter=2m0s`
  ⇒ **账号池重新拿得到冷却时长**，上轮指出的回归已消除。
- ✅ **新用例有牙**：3 条变异（其中 1 条是评审自加的「只去掉分类」的选择性变异）全部真红；
  还原后 sha1 与实现者报告**逐一吻合**；还原后全量绿。
- ✅ **没有新引入 Critical / Important**；本轮改动**纯增量**（0 行删除）、
  只碰 `internal/imgapi` 的 3 个文件、脱敏仍只有一份、无凭据。
- **Minor 4 条（Minor-R1…R4）全部不阻塞**，登记账本待办即可。

**本卡可以收口。** 上轮 §四 里列的 5 条建议待办（Important-2、Minor-1…5、卡片订正）维持不变，
由协调方登记账本；本轮不重复要求。

