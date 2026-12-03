# X-4a 报告 · 遗留 Minor 合并前分诊（前半 M1~M340）

- **卡**：[X-4a](docs/orchestration/tasks/X-4a.md) —— 把 `docs/orchestration/deferred-minors.md` 前一半（M1~M340）的每一条 Minor 归类成 `fixed` / `accepted` / `todo` 之一，并写明针对这一条的理由。
- **范围**：M1~M340（340 条）。后半段 M341~M669 归 [X-4b](docs/orchestration/tasks/X-4b.md)。
- **改动**：**只改了 `docs/orchestration/deferred-minors.md` 里 M1~M340 的 `- **状态**：` 行**（258 行），**一个字的 `internal/**` 代码都没改**，也没碰 `docs/superpowers/**` 与 `docs/orchestration/` 下的其它文件。
- **判断依据**：**只用已提交的代码** —— `git show HEAD:<path>` / `git log -S` / `git diff master...HEAD -- <path>`。
  ⚠️ **没有直接 Read 工作区里的 `internal/**`**（此刻工作区是 P5-3 修复轮的「故意改坏」现场），
  ⚠️ **没有跑 `go build` / `go vet` / `go test`**（会测一份坏实现，结论必然是假的）。
- **分诊结果（M1~M340 共 340 条）**：`fixed` **140** / `accepted` **66** / `todo` **134**（其中 `todo（**必须修**）` **11** 条 ⇒ 见 §三）。

---

## 一、分诊表（M1~M340，每条一行）

| M | 类别 | 理由（一句话） |
|---|---|---|
| M1 | todo | 覆盖缺口，不是缺陷 —— `internal/turnstile` 的 Linux 分支取值本身是对的 ⇒ 合入不影响正确性；补一条 Linux 画像断言成本极低，可并入合入后的一轮测试补齐 |
| M2 | todo | 已拆卡 → [P2-10](tasks/P2-10.md)；**为什么可以留**：只影响 turnstile 的 document mock 语义保真度，不影响生产行为；P2-10 是 `tier: later`，不在自动队列里 |
| M3 | todo | 已拆卡 → [P2-10](tasks/P2-10.md)；与 M2 同源的另一面 —— window 侧「非成员探测键一律登记成 nil」；同样只影响 mock 保真度 |
| M4 | todo | 已拆卡 → [P2-10](tasks/P2-10.md)；`browserfp.VendorForPlatform` 全仓零调用 ⇒ 不会被触发；留着是给后人的陷阱，与 P2-10 一并处理 |
| M5 | accepted | uTLS 的 `Chrome_144` 与 `Chrome_146` 的 ClientHello **逐字相同**，且 `tls-client v1.16.0` 里只有 `Chrome_150` / `Chrome_152` ⇒ 任何可用版本都没有 Chrome 147/148 的精确 profile ⇒ `Chrome_146` 是现有最好近似；能推翻这个判断的**唯一**办法是真实抓包，已记进 [P2-7](tasks/P2-7.md) 的检查项 |
| M6 | fixed | **（P2-5 修复轮 1，commit `3bdc055`） |
| M7 | todo | **必须修**：上游 `remaining` 为 null 与「0 次可用」在 `internal/imgapi` 的 `Quota.Remaining int` 里仍混成同一个值 —— P3-6 的桥包 `internal/pool/imgquota` 会把它直接当成「额度用完了」落库，破坏 pool 侧 L3「nil 必须落成 NULL」的保证 ⇒ **健康号可能被标成额度耗尽**；**为什么可以留**：触发条件是上游给出 `feature_name=image_gen` 但 `remaining` 为 null，与 P2-7 的实测一起定口径 |
| M8 | todo | **必须修**：`internal/proxy.Redact` 对无协议写法（`user:pass@host:port`）原样返回口令 —— 它是项目里「打印代理就一定安全」的 canonical helper，一旦有人拿它打印原始行就漏；**为什么可以留**：当前所有调用方传的都是 `Normalize` 规范化过的 URL ⇒ 生产不可达 |
| M9 | fixed | P2-5 修复轮 1，commit `3bdc055` —— 补了 `TestSnippet_Boundaries`（恰好等于 n 不截断 / 超过 n 截断 / 多字节字符不被劈开）与 `TestError_Error_Branches`（`Status` / `RetryAfter` / `ResetAt` / `Message` 四个可选字段各自出现时的输出）两条测试 |
| M10 | todo | P2-3 评审的 11 条 Minor 措辞只落了 diff 包；第 1 条（scoped re-review 重列，已产出 M12~M23）已完成，**第 2 条（X-4 整枝评审独立重推一遍）随本轮整枝评审一起做** ⇒ 留到合入后 |
| M11 | todo | `internal/imgapi.redactProxy` 与 `internal/proxy.Normalize` 是两份手工对齐的代码，`Normalize` 加新写法时 `redactProxy` 不会跟着变；**为什么可以留**：消重要动 import 边界（`internal/imgapi` 是纯库、不引 `internal/proxy`）⇒ 属跨卡结构决定，与 M8 建议合到同一张卡里做 |
| M12 | todo | **必须修**：`internal/imgapi/retry.go` 的重试时长没有上限钳制 ⇒ 极大值 `time.Duration` 溢出成负数，账号池拿到的是「立刻重试」⇒ 正在被限流的号被马上再打一次；**为什么可以留**：触发需要上游返回荒谬的秒数，现实里 429 不会那么大，但修法只是加一个上限钳制 |
| M13 | todo | 头是已过期的 HTTP-date 时不回退读 body，两种「无效头」口径不一致；**为什么可以留**：过期即「现在可以重试了」，语义上不算错 —— 属口径打磨项，不影响正确性 |
| M14 | todo | `httpError` 对非 429（503 等）也填 `RetryAfter`，实现比 spec 的「429 / cooldown 用」更宽；**为什么可以留**：要拍一个板 —— 是把 spec 注释改成「任何带 Retry-After 的错误」，还是把实现收窄到 `ErrRateLimited` |
| M15 | todo | body 里的重试字段只扫顶层 JSON，嵌套形态（`detail.retry_after` 等）认不出；**为什么可以留**：真实上游的 429 body 到底嵌不嵌套**未实测** ⇒ 阻塞在 [P2-7](tasks/P2-7.md)（`human` 卡，未交付），不要凭猜测把嵌套路径写死 |
| M16 | todo | `Config.Fingerprint.Profile.Language` 只判空、没把 trim 后的值写回 ⇒ 模板语言带空格时产出畸形的 `Accept-Language` / `Oai-Language`；**为什么可以留**：`internal/browserfp` 现有 12 条模板语言都干净 ⇒ 当前触发不了 |
| M17 | todo | `Config.UserAgent` 覆盖时不校验，`secCHUA` 匹配不到就退回硬编码 `"148"` ⇒ 产出「UA 说 A、sec-ch-ua 说 148」的自相矛盾头对；**为什么可以留**：属调用方误用，且默认值对 7/12 条模板恰好是对的 |
| M18 | todo | `internal/imgapi/errors.go` 的 `isKind` 生产零调用、且用指针比较 `e.Kind == kind` 而不是 `errors.Is`；**为什么可以留**：P2-4/P2-5 早已交付 ⇒ 现在的定性是「预留 API 还是该删」要拍一个板 |
| M19 | todo | `internal/imgapi/templates_test.go` 的模板条数硬断言 `== 12` ⇒ 往模板池加一条就得同步改测试；**为什么可以留**：这是有意的探针，改成「至少 12 条」的下界断言是打磨项 |
| M20 | todo | 「非 429 状态也填 `RetryAfter`」这个行为没有测试咬住；**为什么可以留**：与 M14 是一对 —— 先定了 M14 怎么收口再补这条测试，否则测试会把还没拍板的行为固化下来 |
| M21 | todo | `internal/imgapi/imgapi.go` 的 `postJSON` 用 `io.ReadAll` 无上限读响应体；**为什么可以留**：生图端点的响应本来就有界（额度查询几 KB、SSE 另算）⇒ 真实风险低 |
| M22 | todo | `imgapi.New` 只校验 `Fingerprint.ID > 0`、不核对模板是否真实存在 ⇒ 手搓的 `ID=999` 也能过；**为什么可以留**：模板是按 id 从 `internal/browserfp` 取的、调用方不会手搓，`internal/imgapi` 目前也没有外部调用方 |
| M23 | todo | **必须修**：HTTP 错误链路仍原样回显上游 body（`httpError` 的 `Message` 没过 `redactSecrets`）⇒ 凭据泄漏面；**为什么可以留**：剩下的大改（「按错误码归一化、只留可判定的信号」）依赖上游 4xx body 的形状 ⇒ 阻塞在 [P2-7](tasks/P2-7.md)（`human` 卡，未交付 |
| M24 | fixed | P2-4 修复轮 1，commit `e1f0221` —— `internal/imgapi/sse.go` 的 `walk` 改成按 key 排序遍历，文本与资产的拼接顺序不再飘 |
| M25 | fixed | P2-4 修复轮 1，commit `e1f0221` —— `internal/imgapi/sse.go` 新增 `dedupeAssets`，按 `Scheme + ID` 去重，同一张图不会被下载两次 |
| M26 | fixed | P2-4 修复轮 1，commit `e1f0221` —— `internal/imgapi/conversation.go` 的 `Generate` 改成 `strings.TrimSpace(opts.Prompt) == ""` 就报错，纯空白不再照打上游 |
| M27 | fixed | P2-5，commit `85a1fb0` —— 实现者已明确选边并写进 `internal/imgapi/errors.go` 的注释：无分隔符拼接是**刻意**的（上游流式吐字会把词拆到两个 part），代价由「关键词表只放成句短语」控制 |
| M28 | todo | `bufio.Scanner` 超 8MB 时 `parseSSE` 把已经解析出来的事件整个丢掉 ⇒ 一次生图白费（连同一个 sentinel token）；**为什么可以留**：属健壮性打磨项，不影响正常路径 |
| M29 | todo | `internal/imgapi/assets.go` 的 `meta.URL` 回退分支没有测试覆盖（评审做过变异验证：删掉它全套测试仍绿）；**为什么可以留**：该字段有实测依据，只是没进 spec §9.2 ⇒ 补一条断言即可 |
| M30 | todo | `internal/imgapi/conversation.go` 的 `model()` 把任意 `opts.Model` 原样透传；**为什么可以留**：「上游只认 auto」是**未实测**的 ⇒ 阻塞在 [P2-7](tasks/P2-7.md) |
| M31 | todo | `getJSON` 与 `postJSON` 近乎同构；**为什么可以留**：合并要改公共 helper 的形状，属重构项 ⇒ 归最终整枝评审 |
| M32 | todo | 资产定位的第一跳不检查 `Content-Type`；**为什么可以留**：只影响报错文案的直观程度，不影响正确性 |
| M33 | todo | 实现者报告里「`gofmt -l` 无输出」只在写报告那一刻成立（`core.autocrlf=true` 的 CRLF 伪影，提交的 blob 是干净的）；**为什么可以留**：已在 P2-4 修复轮 1 的 brief 里点名那 3 个文件并给了正确验法（`git show :<file> \| gofmt -d` |
| M34 | todo | P2-4 报告 §7「estuary 请求不含凭据」说过头 —— 共享 client 带 cookie jar、estuary 的 URL 在 chatgpt.com 域上 ⇒ cookie 照样会被带上；**为什么可以留**：是表述纠正不是缺陷，真实探针同样如此（无害 |
| M35 | todo | **必须修**：`internal/imgapi/assets.go` 的 `safeErr.Unwrap()` 交回原始 `*url.Error` ⇒ 它的 `URL` 字段里 `sig=` 还在，调用方 `errors.As` 之后再打印就漏；**为什么可以留**：目前没有任何调用方去 `errors.As` 掏 `*url.Error` 再单独渲染 ⇒ 是**潜在**路径不是正在漏 |
| M36 | todo | **必须修**：`transportErrText` 的兜底正则只认完整 URL ⇒ 上游错误文本里裸的 `sig=xxx` 挡不住（复审实测出两条漏网路径）；**为什么可以留**：漏的形态要求上游自己先泄漏，但方向是**不安全**的 ⇒ 该加一条按键名的兜底替换 |
| M37 | todo | **必须修**：`internal/imgapi/imgapi.go` 的 `postJSON` 没套 `safeTransportError` ⇒ 包内「凡是把 transport 错误拼进文本的地方一律走 `safeTransportError`」这条规则只落实了一半；**为什么可以留**：当前 `postJSON` 的 URL 里没有凭据（凭据在 header 里）⇒ 无实际泄漏，是规则缺口 |
| M38 | accepted | **理由：资产 id 非凭据，host/path 是诊断必需** |
| M39 | todo | `walk` 的排序是 JSON key 字典序、不是上游语义序；**为什么可以留**：字典序比上游序更可复现，且 P2-5 的 `classifyText` 按**规则优先级**判、不靠 part 先后 ⇒ 对下游无影响；等 P2-7 的真实样本显示 part 顺序有语义再回来对齐 |
| M40 | todo | `safeErr` 不实现 `net.Error` ⇒ 直接类型断言 `err.(net.Error)` 会失效（`errors.As` 路径没坏）；**为什么可以留**：仓内没有这种用法，也没有包外引用 ⇒ 暂无实际影响 |
| M41 | todo | `transportErrText` 的 `*url.Error` 分支把外层 URL 整个丢掉 ⇒ TLS/证书类失败时 host 可能不在文本里；**为什么可以留**：只影响诊断信息的完整度，不影响信息正确性 |
| M42 | todo | `urlInTextRe` 的匹配把 URL 后面的 `)` / `,` / `]` 一并吞掉；**为什么可以留**：只影响错误文本的美观，不影响信息完整性 |
| M43 | todo | **必须修**：`internal/imgapi/assets.go` 里 estuary 的 `io.ReadAll` 错误未经 `safeTransportError` ⇒ 与 M37 同源（规则只落实了一半）；**为什么可以留**：该错误是读 body 时的错、不含 URL ⇒ 没有实际泄漏 |
| M44 | fixed | P2-5 修复轮 1，commit `3bdc055` —— 补了 `Bearer` 形态的断言；修复轮 1 的变异自证里专门列了「删掉 `bearerSecretRe` ⇒ 必须变红」，删掉那一行确实会变红 |
| M45 | fixed | P2-5 修复轮 1，commit `3bdc055` —— 补了「规格 §3.4 点名的词必须在表里」的**正向断言**（额度侧「图像生成请求上限」「用量上限」、策略侧「内容政策」「防护限制」「违反」）⇒ 删掉「违反」会变红 |
| M46 | fixed | P2-5 修复轮 1，commit `3bdc055` —— 注释已改成实话：只保证**中文**散文不被误抹，英文散文里 `token: <字母>` 的标签值会被抹掉；门槛方向也澄清为**下调** |
| M47 | fixed | P2-5 修复轮 1，commit `3bdc055` —— 注释改成「**先脱敏，再截断**」，并补了「不是原文」的警示 |
| M48 | todo | 三个前提：① 拒绝文案一定在 text part 里 —— **上游形态未实测** ⇒ 阻塞在 [P2-7](tasks/P2-7.md)；② `res.Text` 跨事件无分隔符累加 —— 已由 M24/M27 定口径（按规则优先级判，不靠先后）；③ 保守冷却 6 小时归 P3-8/P3-10 —— 那两张卡已交付 |
| M49 | todo | 中文重置文案「N 天**以后**重置」不解析；**为什么可以留**：解析不出 ⇒ `ResetAt` 留空 ⇒ 账号池走**保守冷却**兜底 ⇒ **方向安全**（号多等一会儿，不会提前拉起）；等 P2-7 的真实文案再决定要不要放行「以后」 |
| M50 | todo | 英文重置文案「N days until it resets」不解析；**为什么可以留**：同 M49 —— 方向安全（宁可解析不出来）；等 P2-7 的真实样本 |
| M51 | accepted | **（理由：诊断信息 < 凭据安全；不修） |
| M52 | todo | 「有资产就不分类」闸门的两个残留盲区（既出图又给拒绝文案 / 无资产 + 正常正文含关键词）；**为什么可以留**：彻底修**必须知道真实文案形态** ⇒ 阻塞在 [P2-7](tasks/P2-7.md)；现在的关键词表是从 spec §3.4 的 magpie 观察抄来的半实测值 |
| M53 | fixed | P2-5 修复轮 2，commit `321c03b` —— 标签后加 `["']?` 闭引号容错、`secretLabelPattern` 抽出两条正则共用并扩了标签集合与前缀组；协调方表格 9 条 + 另 19 条 JSON 形态**全部抹净**，变异「去掉闭引号容错」「去掉前缀组」各自变红 |
| M54 | fixed | P2-5 修复轮 3，commit `e6746c4` —— 补了 `{"session_cookie":"..."}` 的断言；协调方**亲自做的变异**（去掉 `cookieSecretRe` 的前缀组）确认会变红 |
| M55 | fixed | P2-5 修复轮 3，commit `e6746c4` —— 补了 `TestHTTPError_RetryAfterNotAffectedByRedaction`（凭据在**顶层字段**的 body + `retry_after` 字段 ⇒ 断言 `RetryAfter == 30s` 且凭据不在 `Message` 里），并加强了 `httpError` 的注释 |
| M56 | fixed | P2-5 修复轮 3，commit `e6746c4` —— 补了含 `/` `+` `=` 的 base64 形态值级断言；实现者的变异自证「从值字符集去掉 `/` `+` `=`」确认变红 |
| M57 | fixed | P2-5 修复轮 3，commit `e6746c4` —— `sig` / `signature` 已进 `secretLabelPattern`；变异「去掉 `sig`」确认 `TestHTTPError_RedactsSignatureLabels` 三条全红；**残留**：扩表让 estuary URL 同时丢掉 `id` 与 `sig` ⇒ 与 M38 一起留给最终整枝评审 |
| M58 | todo | `redactSecrets` 是形态匹配、认不出**不带任何标签的裸 opaque token** ⇒ 全局硬约束说的「一律」比形态匹配更宽；**为什么可以留**：彻底解法是 M23 里「按错误码归一化」那套大改 ⇒ 与 M23 一起做，且它依赖上游 4xx body 形状（阻塞在 P2-7 |
| M59 | todo | 「429 的冷却时长能被解析出来」依赖上游 body 的形状，而形状未实测 ⇒ `RetryAfter == 0` 时额度耗尽的号 0 秒后又被拉起来；**为什么可以留**：响应头比 body 可靠得多（`retryAfter` 先看头），且这是 P2-7 的实测项；P3 的「冷却时长来源优先级：头 > body，两者都解析不到用保守兜底」这条约束已写进 P3-8/P3-10 的卡片 |
| M60 | todo | `httpError` 的注释「原始 body **必须是合法 JSON**」字面读起来像对 `raw` 的前置要求，实际是「只要 raw 是 JSON，脱敏就不能破坏它」；**为什么可以留**：改动是一句话的措辞纠正，不许顺手加 JSON 校验 |
| M61 | todo | `signature_of` 这个**负向**形态（不该被当成标签）没有断言钉住；**为什么可以留**：复审另行实测过行为是成立的 ⇒ 只是缺一条断言 |
| M62 | todo | **必须修**：`secretLabelPattern` 的关键词只认标签的**最后一段** ⇒ `password_hash` / `token_value` / `sig_value` 这类形态**不脱敏** —— 与已定的「宁可丢诊断信息也不能漏凭据」取舍方向相反，属设计缺口而不是取舍；**为什么可以留**：修法（允许关键词落在任意一段 / 纳入后缀型关键词）会显著扩大误抹面 ⇒ 要先定口径 |
| M63 | accepted | 卡片已决定；风险是「重建探针被误提交」，实际发生概率低 |
| M64 | fixed | P2-6 修复轮 3，commit `08f9972` —— Windows 保留名的大小写 + 多点名 + 「列目录」断言全部落地 |
| M65 | todo | `cmd/regtest/image_test.go` 里共享切片的互斥保护未经竞态检测器验证（本机无 gcc，`-race` 跑不起来）；**为什么可以留**：只在**测试代码**里，生产路径 `cmd/regtest/image.go` 没有共享可变状态 ⇒ 在有 gcc 的机器/CI 上跑一次即可 |
| M66 | todo | `-image -json` 的 JSON 形状与 `-refresh-token -json` 不一致 ⇒ `earliest_refresh_at` 在 `-image` 路径上丢了；**为什么可以留**：是 brief 的取舍不是实现缺陷，改法是 `-image` 也打整个 `RefreshResponse` |
| M67 | todo | `-image` 时 `-email` 与 refresh token 之间没有绑定校验 ⇒ 粘性网关的身份按 `-email` 派生、token 却是另一个号的；**为什么可以留**：CLI 侧没有账号表，做不到真校验 ⇒ 真正的解法是 P3 之后的账号表（rt → device-id → 指纹模板 → 出口 |
| M68 | todo | `Config.BaseURL` 是导出字段，将来接到 env/flag 上就是一个「base URL 覆盖」后门；**为什么可以留**：当前两个字段只被 `cmd/regtest` 的**未导出**字段设过，既没有注册 flag、也不能从配置文件设入 ⇒ 风险只在将来才变成真的 |
| M69 | todo | 重名去重只管「本批」，两次独立跑同一个 `-out` 目录仍会盖掉上次的同名文件；**为什么可以留**：跨进程去重需要 sidecar 状态文件（路径、清理策略）⇒ 复杂度上一个台阶 |
| M70 | accepted | 口径已写进卡片：**用了 `{email}` 就要给 `-email`** |
| M71 | todo | 净化后的文件名没有长度上限 ⇒ Windows `MAX_PATH` / ext4 单文件名上限仍可能让写盘失败；**为什么可以留**：修复轮 2 的 brief 明确不许洗长名 ⇒ 是**已知边界**，可在写盘失败时把「名字问题」与「磁盘问题」分开提示 |
| M72 | accepted | `filepath.Ext(".png")` 返回 `".png"` ⇒ base 被削成空串，重名时产出 `_2.png`（而不是 `.png_2`）—— **无害**，只是有点怪；上游不会给这种名字 |
| M73 | todo | `-image` + `-proxy`（把粘性网关当普通代理给）时「一号一出口」同样能被绕开；**为什么可以留**：CLI 侧无法区分「粘性网关」与「固定代理」⇒ 真正的解法是 P3 之后的账号表记录并核对出口 URL，与 M67 一起看 |
| M74 | todo | 直连提示是固定文案，分不清「本来就没配代理」与「配置文件丢了导致没代理」；**为什么可以留**：改一句文案即可，是打磨项 |
| M75 | todo | 设备名用例依赖 Windows —— Linux 上 `CON` 就是普通文件、真的会落盘 ⇒ 同一批用例在 Linux 上只剩「名字判定」那一半在起作用；**为什么可以留**：不是代码缺陷，是**测试的跨平台语义差异** ⇒ 可把「设备名判定」抽成平台无关的纯函数单测 |
| M76 | todo | `cmd/regtest/image_test.go` 的 `captureStdout`/`captureStderr` 里「先关管道、后恢复 stdout」的短窗口；**为什么可以留**：只在**测试**里出现，且需要并发写 stdout 才会命中 |
| M77 | todo | `captureStdout`/`captureStderr` 在 panic 路径下不关读端（fd 泄漏）；**为什么可以留**：panic 本来就带着整个测试进程一起崩 ⇒ 那条路径上无害；goroutine 本身不泄漏 |
| M78 | todo | `internal/...isWindowsDeviceName` 的 switch 里还缺 `CONIN$` / `CONOUT$` / `CLOCK$`；**为什么可以留**：与 M64 同族的漏网（M64 的主体已修），补进 switch 即可 ⇒ 留到合入后一并处理 |
| M79 | todo | stdout「不含图片路径」的断言不再覆盖「只打印了基名」的情形；**为什么可以留**：stdout 还必须是合法 JSON（同测试里有 `json.Unmarshal` 断言）⇒ 基名混进去会让 JSON 解析**先**失败 ⇒ 实际强度可接受 |
| M80 | todo | `internal/pool/sqlite` 的 `mapWriteError` 绑死 modernc 驱动的扩展错误码编码；**为什么可以留**：现在是对的（不修），但换驱动（`mattn/go-sqlite3` / Postgres）时**必须**重新验证这段映射 |
| M81 | fixed | 已转成 `docs/orchestration/loop-prompt.md` 的**硬约束 13**「变异自证要求必须与实现路径自洽」⇒ 本条已被该硬约束覆盖，不再是开放项 |
| M82 | fixed | P3-4 已落地 —— `internal/pool/sqlite/sqlite.go` 的 `SetStatus` 用 `CASE WHEN ? <> 'in_use' THEN NULL` 在离开 `in_use` 时清掉 `lease_token` / `lease_expires_at` |
| M83 | todo | `mapWriteError` 把所有约束错误都写成「唯一性冲突」（主码 19 覆盖 NOT NULL / CHECK / FK / UNIQUE）且 `device_id` 冲突返回每次新建的非 sentinel 错误 ⇒ 调用方无法 `errors.Is`；**为什么可以留**：措辞与可判别性问题，不影响正确性 ⇒ 归最终整枝评审 |
| M84 | todo | 邮箱归一化到写入侧 ⇒ 读回的 `Account.Email` 是小写、不等于调用方传的原串；**为什么可以留**：归一化本身**是对的**（否则 UNIQUE 拦不住大小写变体）⇒ 只差 `InsertAccount` 注释里一句「回读到的 Email 是小写」 |
| M85 | fixed | P3-2 已落地 —— `internal/pool/sqlite/sqlite.go` 的 `InsertAccount` 已挡空 `device_id`，报「设备 id 不能为空」，错误文本里不带邮箱 |
| M86 | accepted | 纯一致性；可留可改，不影响正确性 |
| M87 | todo | `InsertAccount` 挡词表外状态没有单写一条测试；**为什么可以留**：实现是对的（比 brief 更严），缺的是一条断言 ⇒ 打磨项 |
| M88 | fixed | P3-1 修复轮 1 的 F4 —— `internal/pool/store.go` 的 `Store.UpdateAccount` 接口注释已与实现对齐，列全了 `status_until` / 计数 / `email` / `created_at` 等不改项 |
| M89 | todo | 「空库 + 任意令牌」这条路径的断言强度不高 —— 它可能是因为库是空的才通过，而不是因为令牌校验才通过；**为什么可以留**：不是缺陷，是**断言强度**问题 ⇒ 租约相关测试里先塞两个账号即可 |
| M90 | todo | `errNestedTx` 是包内私有 sentinel ⇒ 外部调用方无法 `errors.Is` 判断「我是不是嵌套了」；**为什么可以留**：当前只有一个实现、调用方自己知道不会嵌套；分布式阶段换 Postgres 实现前必须拍板 |
| M91 | todo | `_txlock=immediate` ⇒ 事务期间独占写锁，事务里放一次生图请求会把整个库锁死；**为什么可以留**：不是代码缺陷，是**用法约束** ⇒ 在 `WithTx` 的接口注释里加一句「事务里绝不做网络调用」即可 |
| M92 | accepted | 用**推进时钟**模拟过期比墙钟真实跳变**更好**（不 flaky），而墙钟跳变（机器休眠 / 时钟被调 / NTP 校正）走**同一条 SQL 条件**、不产生额外分支 ⇒ 判定不修，留档备查 |
| M93 | accepted | P3-3 已拍板**明确不做**过期校验 —— 过期不等于被别人领走（别人要领它得先 `ReclaimExpiredLeases` 把状态改成 `fresh`，那时令牌已被清空 ⇒ ABA 防护仍成立）；慢请求的正确解法是**续租**而不是拒绝归还 ⇒ 判定接受不修 |
| M94 | fixed | P3-4 已落地 —— `internal/pool/sqlite/sqlite.go` 的 `ReleaseLease` 的 WHERE 加了 `AND status = 'in_use'` ⇒ 迟到/过期的归还匹配不到行、返回 `pool.ErrLeaseLost` ⇒ 洗不掉上层刚写下的 `suspect` |
| M95 | todo | `internal/pool/store.go` 的接口注释提「要换邮箱应该删除后重新插入」，但 `pool.Store` **没有 `Delete` 原语**（全包 grep 无 `Delete`）⇒ 下游照着找会落空；**为什么可以留**：注释与接口形状要一起改 ⇒ 归最终整枝评审 |
| M96 | todo | `TestReleaseLease_ABAStaleTokenCannotReleaseNewLease` 没断言 B 的 `lease_expires_at` / `status_until`「原封不动」；**为什么可以留**：brief 的措辞比断言宽，缺的是两条断言 ⇒ 打磨项 |
| M97 | todo | 私有函数里误用 `s.q` 的失败信号是「挂死」而不是「断言失败」（外层事务占着唯一连接时默认 10 分钟才 panic）⇒ 变异测试里会被误读成「测试卡住了」；**为什么可以留**：加一条 3 行断言即可，属测试基础设施打磨 |
| M98 | fixed | commit `7bf8402` —— `internal/pool/sqlite/sqlite.go` 的 `UpdateAccount` 已加与插入路径同款的挡空 `device_id` 守卫（报「设备 id 不能为空」 |
| M99 | fixed | commit `7bf8402` —— `mapWriteError` 已加 `accounts.session_id` 分支 ⇒ 撞车时报「会话 id 已被占用」而不是通用兜底 |
| M100 | todo | `TestInsertGet_EmptySessionIDRoundTripsAsEmpty` 的注释承诺了测试没验的事（存 NULL）；**为什么可以留**：「空 session 必须存 NULL」这条不变量其实被 P3-1 的 8 条既有测试钉住了（变异 `nullString` → 直传会让它们全红）⇒ 只是**归错了测试** |
| M101 | todo | `internal/pool/model.go` 的 `Account.Identity()` 返回裸 `fmt.Errorf` ⇒ 下游无法 `errors.Is` 区分「模板 id 不存在」；**为什么可以留**：这是方案 Step 4 明文规定的代码，加 `pool.ErrTemplateNotFound` 哨兵要动公共契约 ⇒ 归最终整枝评审 |
| M102 | fixed | 2026-12-02 由协调方订正了 `docs/orchestration/reports/P3-2-report.md` 头部措辞（「两条顾虑」实为 8 条 |
| M103 | accepted | 类型名 `Identity` 与方法名 `Account.Identity()` 同词 —— Go 合法、**方案钦定** ⇒ 纯可读性，不建议改 |
| M104 | fixed | 2026-12-02 协调方调整了 P3-9 的交付物（`internal/pool/state.go` 归 P3-3、P3-9 改 `internal/pool/threshold.go`），并给 P3-8 / P3-9 / P3-10 补了义务 |
| M105 | fixed | 设计缺口已在 P3-3 方案里补上 —— `suspect` 带 `status_until` 嫌疑窗口、到期自动回 `fresh` 且 `forbidden_count` 原样保留；**P3-3 已交付**，`internal/pool/state.go` 的 `TriggerTimeElapsed` 分支与 `DefaultSuspectWindow` 已落地 |
| M106 | todo | `internal/pool/state.go` 的 `Transition.Until` 字段注释没写「零值 ⇒ 调用方要把 `status_until` 清成 NULL」；**为什么可以留**：义务已落进 [P3-4](tasks/P3-4.md) 卡片（那才是真正调用方）⇒ 字段注释里加一句指回是可选的润色 |
| M107 | todo | `stepRequestOutcome` 的内层 `switch t` 没有 `default` 兜底 ⇒ 传非请求结果类 trigger 会返回空的 `Transition` 而非错误；**为什么可以留**：**当前不可达** —— 唯一调用点 `Step` 已经把 trigger 过滤过 |
| M108 | fixed | 2026-12-02 协调方把 `docs/orchestration/tasks/P3-3.md` 与方案同步订正为 **41** 条既有测试 |
| M109 | fixed | 2026-12-02 协调方改了 P3-3 卡片 §五：补上裁定说明（零值 `status_until` ⇒ 视为已到期 ⇒ 立刻回 `fresh`）+ 非法迁移改成逐状态穷举表，并新增 T40~T51 钉死零值语义与漏掉的非法格 |
| M110 | todo | `internal/pool/state.go` 的 `Transition.Until` 注释自相矛盾（「零值 = 不限时」vs「零值 ⇒ 写 NULL」），而 P3-3 已裁定零值 = **已到期**；**为什么可以留**：Minor 级的注释打磨，不进修复轮 |
| M111 | todo | 若干「非法迁移」格子没有测试钉住（复审实测把 `TriggerRefreshSucceeded` 的守卫放宽，57 条测试仍全绿）；**为什么可以留**：实现是对的（复审逐行核对过）⇒ 是**覆盖缺口**不是缺陷 |
| M112 | fixed | 2026-12-02 协调方给 P3-3 卡片 §五 的所有非 `fresh` 行补上了 `Leased`，并加了一句说明「`Leased` 只有 `fresh` 合法」 |
| M113 | todo | `internal/pool/store.go` 的 `StatusUntil` 字段注释仍写「零值 = 不限时」，与 P3-3 的「零值 ⇒ **已到期**」裁定**相反** ⇒ 分布式阶段换 Postgres 时照着写会与 SQLite 实现语义相反；**为什么可以留**：Minor 级接口契约注释订正，不进修复轮 |
| M114 | fixed | 2026-12-02 协调方把 M1 / M2 改成**保留占位符个数**的写法，并在方案里新增 §2.2「为什么『变异时必须保留 SQL 占位符个数』要紧」说明成因 |
| M115 | fixed | 2026-12-02 协调方把方案与卡片 Task 1 的 Step 2 预期改成「S1 / S3 失败，S2 / S4 / S5 通过」—— S2 是 M2 的回归护栏，本来就该绿 |
| M116 | todo | `modernc.org/sqlite` 不校验参数个数与占位符个数 ⇒ 参数错位会表现成「影响 0 行 / 账号不存在」，极具误导性；**为什么可以留**：当前**没有已知**的参数错位缺陷，只是缺一道防线 ⇒ Minor，不进修复轮 |
| M117 | todo | `internal/pool/store.go` 的 `UpdateAccount` 注释仍写「不改 lease_token / lease_expires_at」，而 M82 之后 `SetStatus` **也开始**动租约字段 ⇒ 这句从「约定」变成了**事实错误**；**为什么可以留**：接口契约注释订正，与 M113 一起在最终整枝评审里做 |
| M118 | fixed | P3-4 修复轮 1 补了 **S6** —— 「fresh 号 + 真令牌」也必须返回 `ErrLeaseLost` 且 `status` 仍是 `fresh`，这条用例对 M94 有鉴别力 |
| M119 | fixed | P3-4 修复轮 1 补了 **S7** —— 「状态是 `suspect` + 残留令牌」的撕裂写 ⇒ `SetStatus` 之后**两列**租约字段都必须清成 NULL |
| M120 | todo | **必须修**：`SetStatus` 允许把状态置成 `in_use` ⇒ 可造出「`status='in_use'` 但 `lease_expires_at IS NULL`」的号 —— `ReclaimExpiredLeases` 回收不到、`candidateIDs` 取不到 ⇒ 该号**永久卡在 `in_use`**；**为什么可以留**：造出它需要有人用 `SetStatus` 置 `in_use`（领用走 `AcquireLease`）⇒ 目前只有内部误用会触发 |
| M121 | todo | `RenewLease` 不检查 `status='in_use'`，与 M94 的归还闸方向不对称；**为什么可以留**：生产路径下 M82 已让令牌随状态一起消失，窗口很窄 ⇒ Minor，不进修复轮 |
| M122 | todo | `internal/pool/sqlite/sqlite_test.go` 的 `leaseFields` helper 与既有三处内联查询重复；**为什么可以留**：纯测试代码的 DRY，不阻塞任何卡 |
| M123 | todo | `docs/orchestration/reports/P3-4-task1-report.md` 里「既有 41 条 sqlite 测试都先领用再归还」的表述对全部 41 条不成立（`TestSetStatus*` 系列根本不领用）；**为什么可以留**：数字（41 → 46）准确、不影响结论 ⇒ 报告是过程产物 |
| M124 | todo | M82 × `AcquireLease` 的多进程并发行为**未实测**（只能从 SQL 推断「领用时 status 与租约字段在同一个 UPDATE 里原子落地」）；**为什么可以留**：Task 2 上线前做一次真并发压测即可 |
| M125 | todo | 「SQL 变异必须保留占位符个数」这条约定只写进了 P3-4 的方案，P3-5 及之后的卡看不到 ⇒ 可能重踩「删占位符 ⇒ 红因错位」的坑；**为什么可以留**：写进 `docs/orchestration/README.md` 的「硬护栏」一节即可 ⇒ Minor，不进修复轮 |
| M126 | todo | S4 / S6 的 `status` 断言是**死断言**（账号初始 `fresh`、传给 `ReleaseLease` 的 `next` 也是 `fresh`）；**为什么可以留**：两条用例的**主**断言（`ErrLeaseLost`）本来就有牙，附带那条空转 ⇒ 把 `next` 换成 `suspect` 即可，属打磨项 |
| M127 | todo | `internal/pool/store.go` 的 `AcquireLease` 契约没写「候选顺序**不**保证保留」（存储层按 id 重排）⇒ 调用方很容易以为「我排好的顺序会被照用」；**为什么可以留**：P3-4 已用私有 `acquireFrom` 绕开，不影响本卡正确性 ⇒ 归最终整枝评审 |
| M131 | fixed | Task 2 修复轮 1，commit `8345edb` —— 新增用例 **D1** `TestScheduler_ReleaseForbiddenUsesSchedulerSuspectWindow`（调度器配 2 分钟、与状态机兜底的 30 分钟不同 ⇒ 才有鉴别力 |
| M132 | fixed | Task 2 修复轮 1，commit `8345edb` —— 新增用例 **D2** `TestScheduler_ReleaseForbiddenZeroThresholdOnlyCounts`（阈值 0、计数起点 2 ⇒ 断 `suspect` + 计数 3 |
| M133 | fixed | Task 2 修复轮 1，commit `8345edb` —— `acquireFrom` 把 `now := s.now()` 提到循环外 |
| M134 | fixed | Task 2 修复轮 1，commit `8345edb` —— 删掉 A4/A5 两处不可达断言 |
| M135 | fixed | Task 2 修复轮 1，commit `412bd3f` —— 报告 §1.2 加订正说明、§0/§1.0 改成 **L1~L21** |
| M136 | todo | `internal/pool/lease.go` 的 `Release` 不校验 `lease.Account.ID` 与 `lease.Token` 是同一对；**为什么可以留**：正常路径（`Acquire` 返回的那一对）不可达、ABA 场景也被 token 守卫挡住 ⇒ 只在调用方编程错误时发生 |
| M137 | todo | `Acquire` 撞空后的兜底回收是**全池范围**且发生在事务之外；**为什么可以留**：这是 L4 定的行为、参考实现也如此 ⇒ 不算实现缺陷；已作为**下游义务**写进 P3-4 方案 §七 ⇒ 由 P4-1 决定 |
| M138 | fixed | 方案 §六 与 brief §三 已补 **M13/M14** 与告警「M14 不能写成『删掉补齐』」 |
| M128 | todo | `acquireFrom` 逐个候选领 ⇒ 最坏 N 次 `AcquireLease` 调用，事务时长与候选数成正比；**为什么可以留**：池子规模当前在百级、可接受；`MaxCandidates` 给有界默认值是后续优化 |
| M129 | todo | 「两个调度器抢同一批候选」的并发竞态没有测试；**为什么可以留**：原子性由存储层的单条 UPDATE 保证，缺的是**实测**而非实现 ⇒ 补一条真并发测试即可 |
| M130 | todo | L21「候选顺序不保证保留」与 M127 的契约注释只存在于 P3-4 的方案/卡片/brief 里，P3-5 与 P4 的下游卡看不到；**为什么可以留**：与 M125 一起写进 `docs/orchestration/README.md` 的硬护栏即可 |
| M139 | todo | `internal/pool/import.go` 的模板轮询是**批内**序号 ⇒ 跨批次会偏斜（每批都从模板 1 开始）；**为什么可以留**：模板分布只是「多个号共用一条模板」级别的弱信号，各批之间隔着真实时间 ⇒ 当前可接受 |
| M140 | todo | 导入文件里的未知字段被静默忽略（`json.Unmarshal` 未开 `DisallowUnknownFields`）⇒ 字段名拼错就静默变成零值，设备 id 甚至会被换成新生成的；**为什么可以留**：属**静默降级**，开 `DisallowUnknownFields` 会让导入文件不能带将来新增的字段 ⇒ 归最终整枝评审 |
| M141 | todo | `internal/proxy/alloc.go` 的 `PoolAllocator` 不给粘性身份 ⇒ 文件池场景的「一号一出口」只靠**分配那一刻**的出口去重，换池子文件重新导入就可能两个号共用一个出口 IP；**为什么可以留**：生产上应以粘性网关为主；把「用过的代理地址」落盘是存储层扩张 ⇒ 归最终整枝评审 |
| M142 | todo | `ImportResult` 只给 id 列表、不给「id ↔ 行号」的对应 ⇒ 出了事要靠猜「第几个 id 是哪一行」；**为什么可以留**：改 `IDs` 的类型是公共 API 变更 ⇒ 归最终整枝评审 |
| M143 | todo | 记录给的 `device_id` 与**库里**的旧号撞了 ⇒ 报错只有列名与失败行号，没有指出库里那条旧号的 id；**为什么可以留**：预检阶段多一次按 device id 的查询是存储层契约的扩张 |
| M144 | todo | 注册链路（`internal/auth` / `internal/prooftoken`）根本没绑指纹模板 ⇒ 导入时绑的模板与注册时的画像可能不是同一套；**归属 [P2-9](tasks/P2-9.md)**，它是 `tier: later`、需要人工提级 ⇒ 本卡不修 |
| M145 | fixed | P3-11 已落地 —— `cmd/regtest/manifest.go` 的清单落盘 `email` + `device_id`（`fingerprint_id` 槽位留给 P2-9），`cmd/regtest/main.go` 的 `printTokens` 也会打印设备 id ⇒ 导入文件里的 `device_id` 落得了地 |
| M146 | todo | `internal/pool/import.go` 的导入解析单行上限 1MB 是拍的；**为什么可以留**：1MB 足够放一个账号，超出时走 `sc.Err()` ⇒ 属于可接受的边界 |
| M147 | fixed | 方案 §一 L4 / §4.1 接口注释 / §4.2 `PoolAllocator.Allocate` 注释与两份 brief 均已改（并把全文**重新内联回卡片**、**重新生成两份 task brief**）⇒ L4 改写为「一次性分配器」口径 |
| M148 | fixed | **（方案 §六 与两份 brief 均已改） |
| M149 | fixed | P3-5 修复轮 3 —— `internal/proxy/alloc.go` 的 `proxyAllocator` 类型注释已改成订正后的 L4 措辞「一次性分配器 / 数据库保证稳定 / `EmailAllocator` 额外稳定 / `PoolAllocator` 不保证跨调用稳定」，账本引用也已从 M147 更新为 M147/M158 |
| M150 | fixed | 方案 §一 L11 / §4.1 注释 / §五 T2.11 行已改 —— 明确「**置 0 不等于不延迟**」，要断言时长就设非零值；参考实现**不动** |
| M151 | fixed | 方案 §五新增「**T2.12 的取消时机**」小节 + T2.11 / T2.12 / T2.13 三行 + §六 M11 行已改（并把两条「错误写法」明写出来 |
| M152 | fixed | **（报告措辞在修复轮 1 里改；跨包断言写进 Task 2 的 brief） |
| M153 | fixed | **（方案 §五 T1.11 行 + §六 M19 已改；修复轮 1 执行） |
| M154 | todo | **必须修**：`internal/proxy/sticky.go` 的 `renderIdentity` 错误文本把渲染结果带出来 ⇒ 占位符拼错时**原始邮箱**进错误文本，违反全局硬约束「邮箱一律不进错误文本」；**归属 [P3-12](tasks/P3-12.md)**，但它是 `tier: later`、不在自动队列 ⇒ 建议提级 |
| M155 | fixed | P3-5 修复轮 1 —— `internal/pool/sqlite/sqlite.go` 的 `UpdateAccount` 注释已补上「**调用方必须带上非空 `device_id`**」这条前置条件（只想改 token 的调用方也得把 device_id 原样带回来 |
| M156 | todo | 改写后的 T1.11 只覆盖「地址**内嵌凭据**且解析失败」这一种形态；将来若改 `internal/proxy` 的 `Normalize` 让它先 `url.Parse` 成功再在别处报错，这条测试会恒绿 ⇒ **必须重看这条测试** |
| M157 | todo | 改写后的 T1.11 不再单独区分「凭据从 endpoint 来」与「凭据从 `cfg.Token` 来」；**为什么可以留**：当前形态已经能抓住「凭据进错误文本」这件事，要分开测需另写一条用例 ⇒ 超出当轮授权范围 |
| M158 | fixed | 方案 L4 / L12 / 全局约束 / §4.1 注释已订正为「**不得含任何凭据**；带口令的代理 URL 不许出现，但**已脱敏**的 URL 是允许的」；代码行为一个字都不改 |
| M159 | todo | `internal/proxy/alloc.go` 的 `PoolAllocator` 错误透传路径没有自动化守卫；**部分已修**：修复轮 2 已把「error 不得含凭据」写进 `internal/proxy/probe.go` 的 `ExitProber` 接口契约；**剩下的一半**：自定义探活器的错误文本不受我们管 ⇒ 有牙的守卫在当前接口形状下写不出来（假探活器的错误文本是它自己的，走真探活器要联网）；**为什么可以留**：生产路径走默认 `Prober`（已 `Redact`），`PoolConfig.Prober` 全仓只在测试里被注入 |
| M160 | todo | `internal/proxy/normalize.go` 的 `Redact()` 只抹口令、不抹用户名；**为什么可以留**：粘性网关的用户名是 `acct-<sha256(email)>`（邮箱哈希派生，不含邮箱）⇒ 无害；真实代理源里用户名长什么样是**运营侧**的事 ⇒ 登记备查 |
| M161 | todo | `docs/orchestration/reports/P3-5-task1-report.md` §8.6 缺贴验收输出；**为什么可以留**：报告是**给人看**的过程记录，验收命令由实施者当场跑过、评审者也自己重跑过 |
| M162 | fixed | **（方案 §五 T1.11 行已改；修复轮 2 执行） |
| M163 | fixed | **（方案 §五 补 T1.14、§六 补 M20；修复轮 3 执行） |
| M164 | fixed | P3-5 修复轮 3 —— 报告 §9.7.2 的「`Redact()` 的行为**没有测试**」已改准：`internal/proxy/proxy_test.go` 的 `TestRedact_HidesPassword` 断言的正是 `http://user:xxxxx@1.2.3.4:8080` |
| M165 | fixed | P3-5 修复轮 3 —— 报告 §9.1 的「与订正后方案 §4.1 的注释**一字不差**」已改准：第 2~5 行字节级一致，只有第 1 行语义等价且放置位置不同 |
| M166 | fixed | P3-5 修复轮 3 —— `internal/proxy/alloc.go` 的 `proxyAllocator` 类型注释的账本引用已从 M147 更新为 **M147/M158** ⇒ 读者不会以为「L4 就是当前那段文本」 |
| M167 | fixed | P3-5 修复轮 3 —— `internal/proxy/alloc_test.go` 的第二条断言旁补了注释，说明它被上一条蕴含、是钉住契约那句话的**冗余断言**而不是第二条独立防线；测试本身未改 |
| M168 | todo | `internal/proxy/probe.go` 的 `probeOnce` 里**第二条** `Redact` 出口没有自动化守卫（`probe.go:90` 那条有 T1.14）；**为什么可以留**：今天两处 `Redact` 都在 ⇒ **没有实际泄漏**，缺的是「防未来误改」的护栏；配方已由复审给出（补一条离线测试 + 变异 |
| M169 | todo | `internal/proxy/probe_test.go` 里 T1.14 的 `httptest` server 是装饰性冗余（客户端先 CONNECT 到死端口就被拒）；**为什么可以留**：形态仍满足「完全离线」的硬约束，且 server 的存在**可读性更好** |
| M170 | todo | 上游 `tls-client` 若换成**真实 logger**，原始代理 URL（含口令）会进它的日志；**为什么可以留**：本仓 `internal/httpclient/bogdanfinn/tls_client.go` 用的是 `tls_client.NewNoopLogger()` ⇒ 今天没有输出、没有泄漏 ⇒ 换 logger 是独立决定，届时要连带看这条 |
| M171 | fixed | **（方案 §五 T2.2 行已钉死形状；实施者已按此实现并自证 M3 变红） |
| M172 | fixed | **（方案 §六 M10 / M15 行已订正） |
| M173 | fixed | **（方案 §Task 2 Step 5 已加注） |
| M174 | fixed | **（方案 §五 已补 T2.24 / T2.25；实施者已实现并自证） |
| M175 | fixed | **（方案 §五 T2.13 行已钉死；修复轮 1 执行） |
| M176 | fixed | P3-5 修复轮 1 —— 方案 §五 补 **T2.26**（断言落库账号原样带着 `access_token` / `refresh_token`），并让测试数据真的带 `refresh_token` 字段 ⇒ JSON tag 拼错就会红 |
| M177 | fixed | **（方案 §4.1 已补注释；修复轮 1 执行） |
| M178 | fixed | **（方案 §一 L1 已补「任何一行的失败都要带行号」；修复轮 1 执行） |
| M179 | fixed | **（方案 §一 L1 已补；修复轮 1 执行） |
| M180 | fixed | P3-5 修复轮 1 —— 报告 §四 的「额外 2 条守卫也有牙」证据已改成**可复现**的最小形态（把 prepare 挪进**同一个** `WithTx` |
| M181 | fixed | 协调方已把实施者报告 §六 的 6 条风险**补登记**进账本，拆成 M182~M187 —— 账本是协调方的职责，实施者不写账本是对的 |
| M182 | todo | 真分配器（`proxy.EmailAllocator` / `proxy.PoolAllocator`）只有**编译期断言**、没有运行时测试；**为什么可以留**：要真代理/真出口就违反「测试全部离线」⇒ 只能靠契约 + 评审纪律；下游卡（P3-7 / P4-1）建客户端时要认这条 |
| M183 | todo | 大批量 / 长文件的导入没有压测；**为什么可以留**：SQLite 的批量写入性能是 P5-1「分布式存储选型」的输入之一 ⇒ 本卡范围外 |
| M184 | todo | 失败路径上 `ImportResult` 的形状（`IDs` 为空）没有单独断言；**为什么可以留**：现状正确（返回零值），补一条断言的收益很低 |
| M185 | todo | 批内邮箱撞车时错误里只有「邮箱已存在」没有行号；**为什么可以留**：L8 已定（归一化函数在 `internal/pool/sqlite` 里是私有的，复制一份到 `internal/pool` 会漂）⇒ 是方案的**既定取舍** |
| M186 | todo | 导入的凭据空串 vs NULL：导入过的号与手工插的号在库里**无差别**；**为什么可以留**：符合预期（往返一致），只记一笔 |
| M187 | todo | 「导入 → 建客户端 → 发请求」的端到端链路未验证；**为什么可以留**：会消耗真实凭据与额度 ⇒ 归 [P2-7](tasks/P2-7.md) 那类 `human` 卡 |
| M188 | todo | 若干**弱 / 恒真**断言（T2.19「什么都没写」在空输入下空转、T2.17「不含任何邮箱」输入里本就没有邮箱、T2.16 没断言「什么都没写」）；**为什么可以留**：评审者明确说「不构成缺陷，但应登记」 |
| M189 | fixed | **（方案 §五 T2.26 行已钉死；修复轮 2 执行） |
| M190 | fixed | **（方案 §4.1 的注释已改；修复轮 2 执行） |
| M191 | fixed | **（方案 §五 T2.27 行已补；修复轮 2 执行） |
| M192 | fixed | **（方案 §五 T2.27 行已补；修复轮 2 执行） |
| M193 | fixed | P3-5 修复轮 2 —— 报告 R6 的红因列表补上了「**T2.13 也红（半批状态）**」，变异汇总表补齐为 T2.2/T2.3/T2.4/T2.5/T2.8 |
| M194 | fixed | **（方案 §五 已补 T2.27 / T2.28；卡片已重新内联） |
| M195 | todo | 「第 %d 条记录写入失败」用的是**物理行号**、不是记录序号 ⇒ 导入文件里有空行时会与「第 N 条**记录**」错位；**为什么可以留**：改动会波及一批错误文案与断言 ⇒ 本卡范围外 |
| M196 | todo | T2.27 的内容断言**不是独立的一颗牙**（畸形实现会先被「导入成功」那条断言抓住）；**为什么可以留**：评审者明确说「不算缺陷」⇒ 它是把「落库内容对不对」钉死的锚点，登记即可 |
| M197 | todo | 两条**行为对、测试缺**的边界形态（BOM 落在第 2 行 / 首行就超长）；**为什么可以留**：实测行为都正确，各补 1~3 行断言即可，但评审者建议不必再开修复轮 |
| M198 | todo | 1MB 的**边界值**（1048575 / 1048576）没被测试钉住；**为什么可以留**：行为无风险（注释已写准「一行**不到** 1MB」），可选补测 |
| M199 | fixed | **（方案 §六 / Task 1 Step 4 / Task 2 Step 7 已订正；卡片已重新内联） |
| M200 | fixed | **（方案 §五 已补；卡片已重新内联） |
| M201 | todo | `internal/pool/sqlite/sqlite.go` 的 `UpdateAccount` 也写三个额度字段 ⇒ 将来任何拿旧 `Account` 回写的调用都会把巡检刚写进去的额度盖回旧值；**为什么可以留**：全仓**没有** `UpdateAccount` 的生产调用方 ⇒ 暂时不是活的问题；已登记给 P3-10 / 下游卡定口径 |
| M202 | todo | Postgres 路径的 `*int → NULL` 翻译未经验证（本仓只有 SQLite 一份实现）；**为什么可以留**：没有实现可验 ⇒ P5-1（分布式存储选型）时定口径 |
| M203 | todo | `internal/pool/sqlite/sqlite_test.go` 的 `remainingValue` 辅助函数只在一处用、风格不统一；**为什么可以留**：辅助函数本身正确，只改失败信息的呈现，不改判定条件 |
| M204 | fixed | **（`store.go` 契约注释已补；修复轮 1 执行） |
| M205 | fixed | **（报告已更正；修复轮 1 执行） |
| M206 | fixed | **（报告已统一；修复轮 1 执行） |
| M207 | fixed | **（实现注释已改写；修复轮 1 执行） |
| M208 | fixed | **（§八 与报告头部都补了后续提交；修复轮 2 执行） |
| M209 | fixed | **（报告已改为「✅ 已登记（`630c26d`，M201~M207）」；修复轮 2 执行） |
| M210 | fixed | **（括注已改成「只有接口声明 + SQLite 实现，**无生产调用方**」；修复轮 2 执行） |
| M211 | accepted | **（判定接受，不修；理由见上） |
| M212 | accepted | 只动测试内部辅助符号的改名（`baseTime` → `quotaBaseTime` / `newStore` → `newQuotaStore`），不涉接口、不涉测试名与断言内容 ⇒ 判定接受不修 |
| M213 | accepted | **（判定接受，不修；理由见上） |
| M214 | fixed | **（方案 §六 已订正；卡片已重新内联） |
| M215 | todo | `internal/imgapi` 的脱敏不覆盖「裸的、非 JWT 形态」的 token；**为什么可以留**：真实 access token 是 JWT 形态（已被 `jwtRe` 覆盖），且「未知形态的凭据」没法用正则可靠识别 ⇒ P4/P5 落巡检报告时在出口加一道兜底脱敏 |
| M216 | todo | `internal/pool/quota.go` 的 `QuotaFailure.Reason` 原样存 `err.Error()` ⇒ 巡检报告的「已脱敏」全靠实现方自觉；**为什么可以留**：在 `imgquota` 里再写一份脱敏就是**复制安全逻辑** ⇒ 迟早漂；`internal/imgapi` 的脱敏函数是未导出的 ⇒ 出口兜底留给 P4/P5 |
| M217 | todo | 巡检器与「整条账号读-改-写」调用方之间的**覆盖窗口** = M201；**为什么可以留**：本卡已复核，仍无生产调用方 ⇒ 暂时不是活的问题 |
| M218 | todo | `image_reset_at` 落库被截断到整数秒，**截断方向是向过去** ⇒ 调度侧会以为额度早一点就放开了；**为什么可以留**：`toDBTime` 是既有存储层约定 ⇒ 登记给 P3-10 定 `status_until = image_reset_at` 时必须关注这个精度 |
| M219 | todo | `internal/pool/imgquota/imgquota.go` 的 `NewClient` 每次探测都新建 `imgapi.Client`（连接不复用）；**为什么可以留**：巡检频率低（默认 30 分钟）当前无所谓 |
| M220 | todo | `internal/pool/quota.go` 的 `Run` 的 ticker 与 `Sweep` 实际耗时重叠 ⇒ 巡检周期可能被拉长（**不会并发**，方向安全），但没有测试；**为什么可以留**：行为正确 ⇒ 登记备查 |
| M221 | todo | 系统时钟回拨时的跳过判定（`now.Sub(...)` 为负 ⇒ 仍跳过，**保守、方向安全**）没有测试钉住；**为什么可以留**：行为正确 ⇒ 登记备查 |
| M222 | accepted | `var _ pool.QuotaProber = (*Prober)(nil)` 这条编译期断言零行为变化，且比写在注释里**更硬**（桥接包的全部意义就是把 `pool.QuotaProber` 填上）⇒ 判定接受不修 |
| M223 | todo | `PerAccountDelay` 默认 1 秒够不够、真实上游「真的返回 `limits_progress`」没在真实环境验过；**为什么可以留**：测试全部离线是硬约束 ⇒ 真实环境验证要消耗真账号 ⇒ 归 `human` 卡那一类，由 P4 上线时量 |
| M224 | fixed | **（方案 §五 补 T2.22、§六 补 M17；修复轮 1 执行） |
| M225 | fixed | **（方案 §五 补 T2.23、§六 补 M18；修复轮 1 执行） |
| M226 | fixed | P3-6 修复轮 1 —— `internal/pool/quota.go` 的 `QuotaFailure.Reason` 注释已把「已脱敏」的责任主体写准：是 **`QuotaProber` 实现方**的契约，不是巡检器自己做的脱敏 |
| M227 | fixed | P3-6 修复轮 1 —— `internal/pool/quota.go` 的 `Refresh` 已补一句注释说明它**不**套用 `skip` 规则（显式刷新某一个号 ⇒ 对 `banned` 号也照查 |
| M228 | fixed | P3-6 修复轮 1 —— T2.12 补了断言「取消后**不再探测后面的号**」（假 prober 的调用次数 = 1 |
| M229 | accepted | **（判定接受，不修；理由见上） |
| M230 | fixed | **（方案 §五 已写准 T2.19 的夹具、§六 已补 M20；修复轮 1 执行） |
| M231 | fixed | **（方案 §五 补 T2.24、§六 补 M19；修复轮 1 执行） |
| M232 | todo | `internal/pool/imgquota/imgquota.go` 的 `NewClient` **完全没处理** `ProxyIdentity`（粘性身份）⇒ P4-1 复用它建客户端时会发现少了一维；**为什么可以留**：`imgapi.Config` 只有 `Proxy` 一个出口字段 ⇒ 怎么表达要 P4-1 与代理层一起定 |
| M233 | accepted | **（判定接受，不修；理由见上） |
| M234 | fixed | **（实施者已修脚本并如实记录；作为流程经验登记） |
| M235 | accepted | **（判定接受，不修；理由见上） |
| M236 | todo | ctx 取消瞬间产生的**伪失败**：探测成功后 `SetQuota` 失败被记成一次 `Failed` ⇒ 报告里的 `Failed` 会虚高；**为什么可以留**：方向无害（取消后本轮就该结束），取消路径的语义归 P3-10 / 谁起 `Run` 的那张卡一起定 |
| M237 | fixed | P3-7 修复轮 1 —— `internal/pool/sqlite/schema_index.sql` 已加 `CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id)`；`Open` 每次都执行该文件 ⇒ **既有库自动补上**，不需要迁移脚本 |
| M238 | fixed | P3-7 修复轮 1 —— `internal/pool/sqlite/sqlite.go` 的 `ListCandidates` 注释已改准（「内存与 I/O 都与账号总数无关」在 DB 侧不成立那句已改成实际形态 |
| M239 | fixed | P3-7 修复轮 1 —— `internal/pool/sqlite/sqlite.go` 已抽出包内 helper `scanAccountRows(rows, errPrefix)`，`ListAccounts` 与 `ListCandidates` 共用同一段扫描循环 |
| M240 | fixed | P3-7 修复轮 1 —— `internal/pool/sqlite/sqlite_test.go` 的 `insertFresh` 已删掉、调用点统一改成 `insertWithStatus(t, st, X, pool.StatusFresh)` ⇒ 只剩一个插号 helper |
| M241 | accepted | **（判定接受，不修；理由见上） |
| M242 | fixed | 方案已订正：Global Constraints 与 L12 改成「`internal/pool` **包内**的测试文件必须是 `package pool_test`；`internal/pool/sqlite` 包内的测试用 `package sqlite`」⇒ 写清了**适用范围** |
| M243 | fixed | 方案已订正：§六 的标题改成「**十三条**」，并在表尾写明各 Task 的归属 ⇒ 条数与表一致 |
| M244 | accepted | **（判定接受，不修；理由见上） |
| M245 | accepted | **（判定接受，不修；理由见上） |
| M246 | accepted | **（判定接受，不修；结论已被协调方独立复验） |
| M247 | accepted | **（判定接受，不修；理由见上） |
| M248 | accepted | **（判定接受，不修；理由见上） |
| M249 | accepted | **（判定接受，不修；理由见上） |
| M250 | todo | `idx_accounts_status(status)` 与复合索引 `(status, used_count, id)` 的最左列冗余；**为什么可以留**：`internal/pool/sqlite/schema_index.sql` 只有 `CREATE INDEX IF NOT EXISTS`（只增不删）⇒ 从 schema 里删掉那一行只影响新库、反而制造新旧库不一致；真要清理得写迁移 ⇒ 归 P5-1 换 Postgres 时一并处理 |
| M251 | accepted | **（判定接受，不修；理由见上） |
| M252 | fixed | **（方案 §4.1 已订正；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**） |
| M253 | fixed | **（方案 §4.1 已订正；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**） |
| M254 | fixed | **（方案已订正；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**） |
| M255 | fixed | **（方案 §五/§六 已补；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**） |
| M256 | fixed | **（方案 §五 已补；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**） |
| M257 | accepted | **（判定接受，不修；理由见上） |
| M258 | todo | `internal/pool/loader.go` 的点名路径是 O(len(restrict)) 次 `GetAccount` 往返，且 `_txlock=immediate` 全程持**写锁**；**为什么可以留**：不是全量载入（只查点名的号），但与「有界查询」不同路 ⇒ 已写成 P4-1 的交接义务：别拿 `restrict` 当批量领号入口 |
| M259 | fixed | 方案已订正：L10 分成两条路径分别写，并点明「**点名路径不是有界的**」（只受 `max` 约束，不受 `Target()` 约束 |
| M260 | fixed | **（脚本已改；工作区已核对与 HEAD 一致） |
| M261 | accepted | **（判定接受，不修；理由见上） |
| M262 | accepted | **（判定接受，不修；理由见上） |
| M263 | todo | `internal/pool/loader.go` 点名路径的 `max > 0` 截断分支没有任何测试覆盖（T2.13 只测 `max == 0`）；**为什么可以留**：该实现本轮未改、brief §五 未要求 ⇒ 留给 P4-1 或最终整枝评审 |
| M264 | fixed | 方案已订正：§二 换成实施者真写出来的那份 —— **gofmt 干净**；措辞一字未改，只改排版与标点 |
| M265 | fixed | 方案已订正：§八 的 Produces 改成「`pool.Failure.Classify`（值接收者 —— `Failure` 与 `*Failure` 都能调）」⇒ 文字写准，实现不动 |
| M266 | fixed | P3-8 已落地 —— `internal/pool/errmap/errmap_test.go` 的 `TestPoolPackageDoesNotImportImgapi` 存在，扫 `internal/pool/*.go` 的 import 段断言没有 `gptrgtry/internal/imgapi`；复审时又把它扩成查**本地 import 闭包** |
| M267 | accepted | Task 1 的三条测试比 brief 字面**更严**（多断言了 `≠ TriggerForbidden` / `FailureUnknown` 是零值 / 自己的时间线没丢）⇒ 加强而非削弱，删掉即可回到逐字对齐 ⇒ 判定接受不修 |
| M268 | accepted | **（协调方已核实，无需改动） |
| M269 | fixed | **（修复轮 1 `3f5db5a` 执行；定向复审 subagent(a30ec662b919c4c55) 已验证 ADDRESSED，行为零变化） |
| M270 | fixed | **（修复轮 1 `3f5db5a` 执行；定向复审 subagent(a30ec662b919c4c55) 已验证 ADDRESSED，行为零变化） |
| M271 | fixed | **（修复轮 1 `3f5db5a` 执行；定向复审 subagent(a30ec662b919c4c55) 已验证 ADDRESSED，行为零变化） |
| M272 | accepted | 工作区残留的空目录 `internal/pool/errmap/` **git 看不见**（git 不跟踪空目录），Task 2 已把它填上 ⇒ 无需处理 |
| M273 | accepted | 两个新文件在工作区是 LF、仓库其它跟踪文件是 CRLF —— 纯现象，**不影响提交**（索引是 LF，`git show :file \| gofmt -d` 干净，评审者已验）⇒ 无需处理 |
| M274 | accepted | 实施者报告是**当时的快照**，历史报告不必回改；评审要以**当前**的 brief 与实现为准 |
| M275 | fixed | 方案已订正：L2 改成「6 个实义分类 + 1 个零值 `FailureUnknown`」⇒ 与实现的 7 个值对得上 |
| M276 | fixed | P3-8 已落地 —— `TestMap_NilErrorTriggerCannotSilentlyTransition` 存在，且 §七 已把「`Map` 的第三个返回值必须先看」写成 P4-1 的义务 |
| M277 | accepted | 已证伪：两个 Trigger 常量若相等，`internal/pool/state.go` 的 `Step` 里两处同值常量会让 Go 报 `duplicate case` ⇒ **根本编译不过**；退一步还有 `state_test.go` 的两条互斥断言 + `TestTrigger_String` 的 13 个短名两两不同 ⇒ 三层防线，无需补测试 |
| M278 | accepted | 报告 §三 / §九 两处过时或笔误 —— 报告是**当时的快照**，修复轮 1 的内容另起 §九/§十 追加，历史描述留着比抹掉更可追溯 ⇒ 判定接受不做 |
| M279 | fixed | 方案已订正：§三 换成实施者真写的那份（gofmt 干净），措辞一字未动 —— 实施者自己跑的 `gofmt -w`，不是重写 |
| M280 | fixed | 方案已改写：§六 的 M15 拆成 **M15a**（普通 import ⇒ 编译红）与 **M15b**（空白导入 ⇒ T2.16 断言级红）⇒ 红因与 §六 表里写的完全一致 |
| M281 | fixed | 方案已订正：§八 Task 2 的 Step 1 改成 T2.1~T2.17、「任务结果」改成「**17 条**测试全绿 + **8 条**变异全红」⇒ 三个数不再打架 |
| M282 | accepted | 实施者已自改：T2.12 的断言从 `now + 6h`（**正是**状态机的兜底值 ⇒ 恒真）改成 `now + 3h` ⇒ 区分力恢复 ⇒ 判定接受 |
| M283 | todo | `internal/pool/errmap/errmap.go` 的 `From` 只认 `*imgapi.Error` ⇒ 上游若换成值类型（或任何不带 `Unwrap` 的包装），401 会**静默**退化成 transient（不再换号）；**为什么可以留**：已写进 P3-8 方案 §七 的 P4-1 义务（接线时用真 `imgapi.Generate` 产物补冒烟测试）—— P4-1 已交付，但 `internal/gateway/images_test.go` 里的错误仍是手搓的 `&imgapi.Error{…}` ⇒ 该冒烟测试**尚未补上** |
| M284 | todo | `internal/pool/errmap` 的端到端测试喂的是**手工构造**的 `&imgapi.Error{Kind: …}` ⇒ 不验「`imgapi` 真的产出这种形状的错误」；**为什么可以留**：本卡边界就是「池侧 + 桥包」⇒ 并入 M283 的那条 P4-1 义务一起做，尚未落地 |
| M285 | accepted | **（判定接受，不改代码；**方案措辞已订正**） |
| M286 | fixed | **（修复轮 1 已落地：T2.16 改成查**本地 import 闭包**；复审独立复现变体 c 会被抓住） |
| M287 | fixed | **（修复轮 1 已落地：模块名从 `go.mod` 读；复审用改名后的副本验证过守卫仍有效） |
| M288 | fixed | **（修复轮 1 已落地：`os.Getwd()` 兜底；复审实测 `go test -trimpath` 绿） |
| M289 | accepted | 镜像接口不住在它守护的包旁边是对的 —— 它扫的是**别人的文件**、住址与它守的东西无关；且 M286 的闭包检查落地后本条大部分被顺带解决；复制两份守卫会漂 ⇒ 判定接受不做 |
| M290 | fixed | **（修复轮 1 已落地：补了 `last_error` 断言 —— 429⇒`http_429`、401⇒`http_401`、403⇒`http_403`、额度⇒`quota_exhausted`、**策略拒绝⇒保持为空**（见 M295）） |
| M291 | fixed | **（修复轮 1 已落地：写成 `pool.TriggerLeased` 具名常量） |
| M292 | fixed | **（修复轮 1 已落地：补了 T2.18 两个账号的用例，断言 A 变、B 不变） |
| M293 | accepted | 报告 §五 的引用与 brief 对不上（16/17 条）—— 报告是**当时的快照**，不回改；brief 自己的计数不一致由 M281 改生成脚本修掉 ⇒ 判定接受不做 |
| M294 | fixed | **（约束已订正；M264 的结论不变，理由以本条为准） |
| M295 | accepted | **（判定接受，实现已按此落地） |
| M296 | accepted | 闭包检查把 `_test.go` 也算进依赖边 ⇒ **偏严**，但守的是**结构性硬约束**、宁可偏严也不要漏（漏的代价是边界悄悄破掉），且误红时错误信息会指名道姓指出是哪个文件哪条 import ⇒ 判定接受不改 |
| M297 | accepted | 前提被 **M299** 推翻 —— 仓库风格是「句号全角 + 逗号/冒号/分号半角」；`internal/pool/errmap/errmap.go` 已由 **M300** 归一 ⇒ 本条无需再处理 |
| M298 | accepted | **（不做 —— 复核后确认：那些**半角**标点**正是**仓库风格，见 M299） |
| M299 | fixed | **（约束已订正；M294 的结论不变，**理由以本条为准**） |
| M300 | fixed | 标点归一已做：`internal/pool/errmap/errmap.go` 改回仓库风格（**句号全角 `。` + 逗号/冒号/分号半角**），P3-9 的 `threshold.go` / `threshold_test.go` 与两份方案的 §三 代码块同步 ⇒ 保持「方案 == 实现」不变式 |
| M301 | fixed | P3-9 方案 §六 的 M2 已改写成「把负数检查改成**恒假**（`if false { … }`）」⇒ 红因回到**断言级**，与表里写的「负阈值不再报错」一致 |
| M302 | fixed | P3-9 方案 §六 的 M4 红因改成 **T1.3**（Task 2 落地后 **T2.1** 也会红），红因同根 ⇒ Task 1 阶段交得出这条证据 |
| M303 | fixed | **（修复轮 2，`0154ba2`：T1.4 预填 `ForbiddenThreshold: 3` 再断言被清成 0；新增变异 **M1b**；定向复审判定「I-1 已关闭」） |
| M304 | fixed | **（修复轮 2，`0154ba2`：两处注释改成「0 ⇒ **不动** `opts.SuspectWindow`」；定向复审独立核实 `lease.go:64-66` 的兜底逻辑后判定「M-1 已关闭」） |
| M305 | accepted | M-2：T2.2 的「错误文本不含凭据」是**弱断言**（只查 `@`/`token`/`password`/`cookie` 四个子串），但它是防未来回归的护栏 ⇒ 保留即可，别把它当成「凭据不进错误文本」已被证明；M-3：报告把值接收者写成指针接收者 —— 报告是当时的快照，代码与 §八 Produces 一致 ⇒ 两条都判定接受不做 |
| M306 | fixed | P3-8 的方案与卡片里多余的代码围栏已删（并给协调方自己的 `sync_sec3.py` 打了补丁）；已加体检脚本（围栏总数 / 空块 / 未闭合 / 标题是否落在代码块里），四个编排文档都过了 |
| M307 | fixed | 措辞已归正：M298 讨论的那些**半角**标点**无需处理**，真正要统一的是**全角**那几个文件 —— 已由 M300 归一 |
| M308 | fixed | 修复轮 3，`7cbc7b0` —— 两处「用兜底」措辞改成「**不动**调用方已设的窗口（调用方没设过时由 `NewScheduler` 兜底为 `DefaultSuspectWindow`）」；实施者当场 diff 验证**非注释行逐字未变**，`grep 用兜底` 在两个文件里**已无残留** |
| M309 | fixed | P3-9 方案 §六 的 M5「为什么会红」一栏已订正为「恰好等于阈值时**没封** ⇒ **晚一次**触发」；「会让哪条红」（T2.2、T2.5）不变 |
| M310 | fixed | P3-9 方案 §六 的 M6 落点改到 `sqlite.SetStatus`（suspect → fresh 时顺带清零 `forbidden_count`）⇒ 失败模式与原落点相同，且**不给** `Transition` 加字段 |
| M311 | accepted | 本卡的「红」的证据由变异 **M5~M8** 提供（每条都真红、且红因与 §六 一致）；新测试第一次跑就是绿，是因为隔离行为早已存在 ⇒ 实施者没有偷改方案、如实记录 ⇒ 判定接受不改 |
| M312 | fixed | P3-10 卡片 §七 的「必须保证」表已新增一行义务：P3-10 必须补一条**走扫描器**的测试，断言到期回池后 `forbidden_count` **仍被保留** |
| M313 | fixed | **（规格已补注；措辞已订正，缺口转 M315） |
| M314 | accepted | T2.8 把 `forbidden_count` 预置成 5（> 阈值 3）—— **强于**方案字面要求：预置 0/1 时「额度路径」与「suspect 路径」的差别看不出来 ⇒ 接受实施者的加强 |
| M315 | fixed | **（修复轮 1，`5bbddc4`：T2.6 拆成**两个子测试**（候选源路径 / 默认路径），各自自建 fixture；新增变异 **M9** 并实测红在「默认路径」子场景） |
| M316 | fixed | **（修复轮 1，`1b77e0e`：报告已补「M6 输出块为节选，实际 T2.2 也红」，汇总表 M6 行补齐为 T2.2/T2.3/T2.4/T2.5/T2.8，五条变异输出块换成整包 `-v` 输出） |
| M317 | accepted | T2.6「默认路径」子场景依赖「先排序再截断」的语义才能咬住 Go 侧过滤；该红因是**真信号**（不可用的号吃掉了取号预算 ⇒ 池子 starve），不是「为了红而红」⇒ 判定接受不改，留作提醒 |
| M318 | accepted | 实测确认 **M7 只有「候选源路径」子测试红、M9 只有「默认路径」子测试红** ⇒ 每条取号路径都有专属变异钉住，覆盖面不缺；将来真重构成一条路径时两个子场景里**必有一个会红** ⇒ 判定接受不改，留作提醒 |
| M319 | fixed | P3-10 方案 §六 的 M3 行与卡片内嵌版已订正为实测红因（非 fresh 的号被拉进下架路径 ⇒ `Step` 报「不合法的状态迁移」⇒ 整事务回滚）；实现保持不变 |
| M320 | accepted | 缺的是**测试断言**、实现本身正确（评审已确认代码逻辑对）：「`remaining > 0` ⇒ 状态仍是 fresh」这条反向护栏零断言 ⇒ 合入后补一条即可，不影响正确性 |
| M321 | accepted | 缺的是**测试断言**、实现本身正确：`applyQuota` 的 `cur.Status != StatusFresh` 守卫只有在 `in_use` 上才真正承重 ⇒ 合入后补一条 `StatusInUse` 用例即可 |
| M322 | accepted | 用例名与失败文案还是旧口径（`TestQuotaChecker_RefreshDoesNotChangeStatus` 现在只对非 fresh 成立）⇒ 一个名字 + 一句文案，纯表述问题 |
| M323 | accepted | `Refresh` 路径没断言「额度事实仍落库」（`image_remaining == 0`）⇒ 补一行断言即可，实现已由 T1.3 在 `Sweep` 路径上间接证明 |
| M324 | accepted | `remaining < 0` 的行为与 §3.3 参考实现不一致，实现的选择更稳（负数不是有意义的上游取值）⇒ 用一行断言或一行注释固定它即可 |
| M325 | accepted | `image_reset_at` 与 `status_until` 分叉是 **L3（到期只看 `status_until`）+ L11（只对 fresh 下架）** 的直接推论 —— 修它就要让下架时刷新 `status_until`，需要新增一条「重新标记」路径，超出本卡范围 ⇒ 设计使然，记录提醒不改 |
| M326 | fixed | **（方案与卡片已订正；验证脚本 `gofmt_check.py` 改成**逐块**检查） |
| M327 | fixed | P3-10 方案与卡片 §六 的 M9 行已改成实测形态：`SEARCH accounts USING INDEX idx_accounts_status (status=?)`（因为 `schema_index.sql` 里还有 `idx_accounts_status`），而不是全表 `SCAN accounts` |
| M328 | accepted | 到期查询走 `USE TEMP B-TREE FOR ORDER BY` 是**固有形态** —— 临时 B 树里装的**只是过滤后的候选行**，规模与账号总数无关 ⇒ 没有可优化的地方；T2.5 特意不断言「不含 TEMP B-TREE」，免得换个 SQLite 版本就红 |
| M329 | accepted | `internal/pool/store.go` 的 `ExpiringStatuses` 是**导出的可变切片**（全局可变状态）⇒ 风险是假设性的（全仓没有任何写者），且改它等于改 P3-10 拍板的形状 ⇒ 整枝评审时统一改成「未导出数组 + 导出函数返回副本」即可 |
| M330 | accepted | 协调方已核对方案 §3.4 的参考实现：`cutoff := now.Add(-ExpiryGrace)` ⇒ 1 秒保守余量确实加在**候选筛选**上、符合 L5 ⇒ 实现已符合，只需留给 Task 3 实施者一条提醒 |
| M331 | accepted | T2.5 的「不含全表 `SCAN accounts`」判据偏脆（文案敏感）；**方向对**，只是可能被 SQLite 的措辞变化误报 ⇒ 整枝评审时把判据收窄即可 |
| M332 | fixed | P3-10 协调方在派发 Task 2 评审**之前**就已订正（提交 `78b882b`、账本 M327）⇒ 评审者读到旧措辞是因为 Task 2 的 brief 不含 §六（M337），不是实现缺陷也不是遗漏 |
| M333 | accepted | 两个几乎逐行重复的测试插入 helper（`insertWithStatus` / `insertExpiring`）⇒ 纯测试代码的 DRY，不阻塞任何卡 |
| M334 | accepted | 包级测试变量 `expiredAt` 命名过泛、落在 `package sqlite` 的包级命名空间 ⇒ 改成局部变量或函数更稳，属打磨项 |
| M335 | accepted | `internal/pool/store.go` 的永久注释里留着临时口径词「本卡」⇒ 卡片归档后失去指代对象；仓库既有风格有 `P3-8` / `M82` 这类跨卡引用（可接受）⇒ 宜改成稳定表述 |
| M336 | accepted | 覆盖度两处小缺口（零候选与错误路径用例、`status_until IS NOT NULL` 这条过滤没有独立被钉）⇒ 两条都不阻塞本卡 |
| M337 | accepted | `scripts/task-brief` 按 `### Task N` 标题切段 ⇒ 只有**最后一个** Task 的 brief 含 §六~§八；M5~M9 的「红」与「还原」仍被评审者独立验证（逐条核对红因 + 复算三份文件的 md5 与 pristine 基线逐字节一致）⇒ 工具行为，不改 |
| M338 | accepted | `T3.5` 只钉了 `100.7` 这一个点 ⇒ 「`true` 恰好是整秒」的边界没测；**实现正确**（评审者独立重推了余量数学，确认恒不早放）⇒ 缺口只在测试覆盖，合入后补一条边界用例即可 |
| M339 | accepted | `ExpiryGrace` 是常量不是可配项，是 brief §3.4 拍板的；落库精度是**存储层实现**的事 ⇒ 精度一变就该重估整个 `internal/pool/sqlite`，不是扫描器一个旋钮的问题 ⇒ 设计使然，记录提醒不改 |
| M340 | accepted | `Run` 的语义是「**至少扫一轮**」（`Sweep` 在 `ctx.Err()` 检查之前）⇒ ctx 取消后最多滞后一轮是合理语义、不是 bug ⇒ 判定接受不改；已写进 P3-10 卡片 §七 的 P4-1 义务 |

---

## 二、核对脚本的输出（最后 20 行）

```text
  [未分诊]   M467 (第 6961 行) = **closed**（已修）
  [未分诊]   M468 (第 6973 行) = **deferred**（观察）
  [未分诊]   M469 (第 6986 行) = **deferred**（观察）
  [未分诊]   M470 (第 6998 行) = **deferred**（观察）
  [未分诊]   M471 (第 7010 行) = **deferred**（观察）
  [未分诊]   M472 (第 7024 行) = **deferred**（观察）
  [未分诊]   M473 (第 7037 行) = **deferred**（观察）
  [未分诊]   M474 (第 7049 行) = **deferred**（观察）
  [未分诊]   M475 (第 7062 行) = **deferred**（观察）
  [未分诊]   M476 (第 7074 行) = **deferred**（观察）
  [未分诊]   M485 (第 7170 行) = **deferred**（观察，义务已记在方案 §七）
  [未分诊]   M486 (第 7181 行) = **deferred**（观察）
  [未分诊]   M613 (第 8700 行) = **由协调方修**（Task 2 brief 纠正口径）；代码侧无需改动
  [未分诊]   M625 (第 8813 行) = **已修** —— 方案**第五轮订正**里，§3.4 与 `agent.go` **同步**把注释改成
  [未分诊]   M626 (第 8820 行) = **已修** —— 方案**第五轮订正**里，§3.4 与 `agent.go` **同步**改成
  [未分诊]   M654 (第 9119 行) = ✅ **已修**（P5-2 修复轮 1/5，commit `c5b5150`）——
  [未分诊]   M661 (第 9212 行) = done（已在 `P5-2` Task 3 修复轮 1/5 勘正）
  [未分诊]   M663 (第 9237 行) = done（已在 `P5-2` Task 3 修复轮 1/5 补上 T52.27）

⇒ 未全部分诊完。
```

⚠️ 退出码仍是 **1** —— 这是**预期的**：后半段（M341~M669，76 条仍是「deferred / 已修 / done」等别的形态）由 X-4b 负责。
**本段的验收标准已达成**：输出里的「状态未落三类 / 缺状态行」两个列表中**不出现任何 M1~M340 的条目**（脚本输出里最早的未分诊条目是 **M389**）。

---

## 三、建议新开的卡（所有判成「必须修」的条目）

> 卡号留给协调方分配。**这些条目本卡一行代码都没改**（卡片明令不许碰 `internal/**`）。

### 卡 A —— 代理地址脱敏收口：`internal/proxy.Redact` 与 `internal/imgapi.redactProxy` 下沉到共享叶子包

| M | 一句话 |
|---|---|
| **M8** | `internal/proxy.Redact` 对**无协议**写法（`user:pass@host:port`）原样返回口令 —— 它是项目里「打印代理就一定安全」的 canonical helper；当前所有调用方都传规范化过的 URL ⇒ 生产不可达，但一旦有人拿它打印**原始行**就漏。 |
| **M11** | `internal/imgapi.redactProxy` 与 `internal/proxy.Normalize` 是两份手工对齐的代码，`Normalize` 加新写法时 `redactProxy` 不会跟着变 —— 修法要么下沉到 `internal/util`，要么在两处互相指认。 |

**建议卡标题**：`feat(proxy): 把代理地址脱敏下沉到共享叶子包，收口 Redact 的无协议写法`

### 卡 B —— `internal/imgapi` 错误文本的凭据面收口

| M | 一句话 |
|---|---|
| **M23** | HTTP 错误链路仍原样回显上游 body（`httpError` 的 `Message` 没过 `redactSecrets`）⇒ 凭据泄漏面；剩下的大改依赖上游 4xx body 的形状 ⇒ 阻塞在 P2-7。 |
| **M35** | `safeErr.Unwrap()` 交回原始 `*url.Error` ⇒ 它的 `URL` 字段里 `sig=` 还在；调用方 `errors.As` 之后再打印就漏（当前无调用方这么做 ⇒ 是**潜在**路径）。 |
| **M36** | `transportErrText` 的兜底正则只认**完整 URL** ⇒ 上游错误文本里裸的 `sig=xxx` 挡不住（复审实测出两条漏网路径）。 |
| **M37** | `internal/imgapi/imgapi.go` 的 `postJSON` 没套 `safeTransportError` ⇒ 包内「凡是把 transport 错误拼进文本的地方一律走 `safeTransportError`」只落实了一半。 |
| **M43** | estuary 的 `io.ReadAll` 错误同样未经 `safeTransportError`（与 M37 同源）。 |
| **M62** | `secretLabelPattern` 的关键词只认标签的**最后一段** ⇒ `password_hash` / `token_value` / `sig_value` 这类形态**不脱敏** —— 与已定的「宁可丢诊断信息也不能漏凭据」方向相反，属**设计缺口**而不是取舍。 |

**建议卡标题**：`fix(imgapi): 收口错误文本的凭据面（sig= 兜底 / transport 错误一律脱敏 / 标签形状扩充）`

### 卡 C —— `internal/imgapi` 重试时长上限钳制

| M | 一句话 |
|---|---|
| **M12** | `internal/imgapi/retry.go` 的重试时长没有上限钳制 ⇒ 极大值 `time.Duration` **溢出成负数**，账号池拿到的是「立刻重试」⇒ 正在被限流的号被马上再打一次。 |

**建议卡标题**：`fix(imgapi): 重试时长加上限钳制（或饱和加法），杜绝 time.Duration 溢出成负数`

### 卡 D —— `imgapi.Quota.Remaining` 的 null / 0 区分

| M | 一句话 |
|---|---|
| **M7** | 上游 `remaining` 为 null 与「0 次可用」在 `internal/imgapi` 的 `Quota.Remaining int` 里仍混成同一个值 —— P3-6 的桥包 `internal/pool/imgquota` 会把它直接当成「额度用完了」落库，破坏 pool 侧 L3「nil 必须落成 NULL」的保证 ⇒ **健康号可能被标成额度耗尽**（规格 §4.1 要求这种号停小时~天）。 |

**建议卡标题**：`fix(imgapi,imgquota): 区分「上游没报 remaining」与「0 次可用」，别把 null 当成额度用完`

### 卡 E —— `pool.Store.SetStatus` 不得置 `in_use`

| M | 一句话 |
|---|---|
| **M120** | `SetStatus` 允许把状态置成 `in_use` ⇒ 可造出「`status='in_use'` 但 `lease_expires_at IS NULL`」的号 —— `ReclaimExpiredLeases` 回收不到、`candidateIDs` 取不到 ⇒ 该号**永久卡在 `in_use`**。 |

**建议卡标题**：`fix(pool): 挡住 SetStatus 置 in_use（或让回收路径覆盖「无到期时刻的 in_use 号」）`

### 已有卡需提级（不是新卡）

| M | 一句话 | 处置建议 |
|---|---|---|
| **M154** | `internal/proxy/sticky.go` 的 `renderIdentity` 错误文本把渲染结果带出来 ⇒ 占位符拼错时**原始邮箱**进错误文本，违反全局硬约束「邮箱一律不进错误文本」。 | 已归属 **[P3-12](docs/orchestration/tasks/P3-12.md)**，但它是 `tier: later`、不在自动队列 ⇒ **建议把 P3-12 提级**到 `tier: now` 并派一轮修复。 |

---

## 四、改了哪些小节

- **数量**：**258 个小节的状态行被改写**（M1~M340 里的 258 条）；其余 82 条的状态行**保持原样**（它们本来已落进三类且理由足够具体）。
  ⇒ 合计 **340 条全部有明确类别 + 一句针对这一条的理由**。
- **M 号范围**（被改写的）：
  M1~M5, M7~M37, M39~M50, M52~M62, M64~M69, M71~M85, M87~M147, M149~M151, M154~M161, M164~M170, M176, M180~M188, M193, M195~M198, M201~M203, M212, M215~M223, M226~M228, M232, M236~M240, M242~M243, M250, M258~M259, M263~M267, M272~M284, M289, M293, M296~M297, M300~M302, M305~M312, M314, M317~M325, M327~M340。
- **未改标题、未改正文、未改小节顺序、未新增/删除小节**：
  `git diff -U0 -- docs/orchestration/deferred-minors.md` 里所有 `+`/`-` 行**全部**是 `- **状态**：…` 行
  （258 增 / 258 删）。
- **另外新建**本文件 `docs/orchestration/reports/X-4a-report.md`。

---

## 五、顾虑

1. ⚠️ **卡片给的验收数字「已分诊比开工前至少多 161」在算术上不可能达成**，请协调方知悉：
   `check_minor_status.py` 判「已分诊」用的是**子串匹配**（状态里含 `fixed` / `accepted` / `todo` 就算），
   而开工前的 **142 条 `todo` 本来就被算进那 574 条里** ⇒ M1~M340 这一段**最多**只能把数字从 574 推到 **593**（+19 = 本段唯一不在三类里的 19 条「其它形态」）。
   实际结果：**574 → 593（+19，已是本段的理论上限）**。
   本段的**实质**验收标准是达成的：**M1~M340 无一出现在「状态未落三类 / 缺状态行」列表里**，且 340 条**全部**带一条针对这一条的理由。
   ⇒ 建议 X-4b 用同一条口径验收（**M341~M669 全绿**），并把「+161」这条改写成「本段无遗漏」。
2. ⚠️ **M7 是本卡最「重」的一次改判**：原状态是 `todo（P3-6 用到时回看）`，而 P3-6 **已交付**；
   我读了已提交的 `internal/pool/imgquota/imgquota.go`，发现桥包把 `imgapi.Quota.Remaining`（`int`）直接当成 `&remaining` 落库
   ⇒ 上游报 `remaining: null` 时会落成 **0（=额度用完）**，**破坏 pool 侧 L3「nil 必须落成 NULL」的保证** ⇒ 升级成「必须修」。
   **若协调方认为上游不会给出「有 feature_name 但 remaining 为 null」的形态**，这条可以降级回普通 `todo`。
3. ⚠️ **M23 / M58 / M15 / M30 / M48 / M49 / M50 / M52 / M59 这 9 条依赖 P2-7（`human` 卡，未交付）** ⇒ 它们的最终口径要等真实抓包样本，本卡只能定「留到合入后」。
4. ⚠️ **本卡没有跑过 `go build` / `go vet` / `go test`** —— 工作区此刻是 P5-3 修复轮的**故意改坏**现场，跑了必然得到假结论。
   所有代码判断都基于 **HEAD 的已提交版本**；**若 P5-3 的在途改动改变了 `internal/pool` / `internal/imgapi` 的行为，本卡的判断可能已过时**（尤其是卡 D / 卡 E 两条）。
5. ⚠️ **已分类的 179 条是「抽验」而非「逐条重判」**：抽验了 ~45 条（覆盖 P2-5 / P3-4 / P3-5 / P3-8 / P3-9 / P3-10 的各类代表条目），
   **没有发现类别判错**；但抽验时挑出了 **84 条状态行不合格**并已**改写成针对这一条的理由**：
   - **63 条理由过于笼统**（如 `todo（最终整枝评审 triage）`、`fixed（修复轮 1 执行）`、`accepted（判定接受，不修；理由见上）`）；
     例如 M149 的 `fixed（待修复轮执行；未修完之前不算修完）` 是**自相矛盾**的 —— 我核了已提交的
     `internal/proxy/alloc.go`，那段注释其实早已改好（已是订正后的 L4 措辞、账本引用已含 M147/M158）⇒ 改写成 `fixed`。
   - **21 条状态行在原文件里被**截断**（少了收尾的括号与理由尾巴，如 M9 的「……—— 补了」、
     M44~M47 / M53~M57 / M138 / M147 / M150 / M151 / M158 / M308）⇒ 已按各条正文补全。
   余下 **82 条**保持原样（类别与理由都已足够具体）。
6. ⚠️ **M120 我判了「必须修」但它需要「内部误用」才会触发**（领用走 `AcquireLease`）⇒ 若协调方认为风险等级不足，可以降级。
7. ⚠️ **凭据纪律**：本卡没有把分支历史里那 6 个含真实邮箱/密码/验证码的 blob 打印进本报告；
   **P0-8 / X-1 的人工决策本卡未代劳**（只把 M233「提交元数据里的仓库级 git config 邮箱」按原裁定留作 `accepted`）。
8. ⚠️ `core.autocrlf=true`：工作区该文件本次仍是 **LF**（`git ls-files --eol` → `i/lf w/lf`），
   提交前已用 `git show :docs/orchestration/deferred-minors.md` 核对**索引里**的版本仍是 LF、没有行尾噪声。
