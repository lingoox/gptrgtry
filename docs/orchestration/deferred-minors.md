# 遗留 Minor 清单

> 这份清单汇总各张卡片里**已归档但不阻塞**的 Minor。
> 按 SDD 规则，Minor 不进修复循环，由**最终整枝评审** triage 决定哪些必须在合入前修。
>
> **最终整枝评审必须先读这份清单**，再决定要不要派修复。

状态：`todo` = 待 triage；`fixed` = 已修（记 commit）；`accepted` = 判定接受，不修（记理由）。

---

## M1 · turnstile 的 Linux 分支零测试覆盖

- **来源卡**：[P2-2](tasks/P2-2.md)（修复轮 2 的 scoped re-review）
- **位置**：`internal/turnstile/turnstile.go` 的 `deriveBrowserHints` 的 Linux 分支
  （`platformName="Linux"` / `platformVersion=""` / `architecture="x86"`）
- **问题**：变异 `x86` → `x86_64` 后**全仓测试仍绿** —— 这条分支没有任何断言咬住它。
- **为什么重要**：该分支**生产可达** —— `internal/browserfp/templates.go` 里有 3 条
  `Linux x86_64` 模板（id 10 / 11 / 12）。将来若有人误把 `x86_64` 写回去，没有测试会红。
- **当前取值本身是对的** —— 这是**覆盖缺口**，不是缺陷。
- **建议**：补一条 Linux 画像断言（`architecture == "x86"`、`platformVersion == ""`）。
- **状态**：todo（覆盖缺口，不是缺陷 —— `internal/turnstile` 的 Linux 分支取值本身是对的 ⇒ 合入不影响正确性；补一条 Linux 画像断言成本极低，可并入合入后的一轮测试补齐）

---

## M2 · turnstile 的 mock 对「真实浏览器属性」覆盖不足

- **来源卡**：[P2-2](tasks/P2-2.md) → 已拆到 [P2-10](tasks/P2-10.md)
- **问题**：`browserfp.DocumentKeys` 池里的 `cookie` / `referrer` / `head` / `currentScript` /
  `document` 在 turnstile 的 document mock 上**没有成员**，按「键在不在」规则会登记成 `nil`；
  而真实浏览器读出来分别是 `""` / `""` / element / `null` / document 本身。
  document 侧 11 个池名里 **5 个语义不对**，命中概率约 5/11。
  window 侧同理（`console` / `fetch` / `crypto` / `Promise` / `Image` / `matchMedia` 等
  真浏览器上是对象或函数，mock 给 nil）。
- **注意**：事件 handler 类（`onchange` / `onclick` …）真值**就是** `null`，
  「登记成 nil」是对的 —— 判据是「真浏览器读出来是不是 null」，不是「mock 有没有它」。
- **状态**：todo（已拆卡 → [P2-10](tasks/P2-10.md)；**为什么可以留**：只影响 turnstile 的 document mock 语义保真度，不影响生产行为；P2-10 是 `tier: later`，不在自动队列里）

---

## M3 · turnstile 的 window mock 对「非成员探测键」一律登记成 nil

- **来源卡**：[P2-2](tasks/P2-2.md)（修复轮 2 的 scoped re-review，列为超出本轮范围）
- **问题**：探测键命中一个 mock 没有、但真浏览器有且真值不是 null 的名字时，
  mock 给 `nil`。这与 M2 是同一件事的两面，M2 已拆到 P2-10。
- **状态**：todo（已拆卡 → [P2-10](tasks/P2-10.md)；与 M2 同源的另一面 —— window 侧「非成员探测键一律登记成 nil」；同样只影响 mock 保真度）

---

## M4 · `browserfp.VendorForPlatform` 全仓零调用且语义错误

- **来源卡**：[P2-10](tasks/P2-10.md)
- **问题**：对 `MacIntel` 返回 `"Apple Computer, Inc."` —— 那是 **Safari** 的
  `navigator.vendor`；Chrome 在 macOS 上是 `"Google Inc."`。留着是给后人的陷阱。
  （P2-2 的实现明确**没有**用它。）
- **状态**：todo（已拆卡 → [P2-10](tasks/P2-10.md)；`browserfp.VendorForPlatform` 全仓零调用 ⇒ 不会被触发；留着是给后人的陷阱，与 P2-10 一并处理）

---

## M5 · `internal/httpclient/bogdanfinn` 的 TLS profile 写死 `Chrome_146`

- **来源卡**：[P2-3](tasks/P2-3.md)（实现者的顾虑，协调方核实后判为**非缺陷**）
- **问题**：模板库 UA 是 Chrome/146 三条、147 五条、148 七条，而 TLS profile 写死
  `profiles.Chrome_146`。看似「UA 与 JA3 不同源」。
- **协调方的核实结论**：uTLS 的 `Chrome_144` 与 `Chrome_146` 的 ClientHello **逐字相同**
  （只差一个 `0xca34` trust-anchors 扩展与 HTTP/3 设置）；模块缓存里的
  `tls-client v1.16.0` 也只有 `Chrome_150` / `Chrome_152` —— **任何可用版本都没有
  Chrome_147/148 的精确 profile**。Chrome 的 ClientHello 跨版本极少变动，
  `Chrome_146` 对 `Chrome/148` 的 UA 是现有最好的近似。
- **唯一能推翻这个判断的办法**：真实抓包对比。已记到
  [P2-7](tasks/P2-7.md)（真实账号验收）的检查项里 —— 若那时出现连接相关的异常表现，
  回来改这个结论，并给 `internal/httpclient/bogdanfinn` 另开卡。
- **状态**：accepted（uTLS 的 `Chrome_144` 与 `Chrome_146` 的 ClientHello **逐字相同**，且 `tls-client v1.16.0` 里只有 `Chrome_150` / `Chrome_152` ⇒ 任何可用版本都没有 Chrome 147/148 的精确 profile ⇒ `Chrome_146` 是现有最好近似；能推翻这个判断的**唯一**办法是真实抓包，已记进 [P2-7](tasks/P2-7.md) 的检查项）

---

## M6 · `internal/imgapi` 的 `ErrQuotaExhausted` / `ErrContentPolicy` 暂无产生路径

- **来源卡**：[P2-3](tasks/P2-3.md)
- **问题**：这两个语义分类定义好了，但按规格 §3.4，额度用完与策略拒绝都走**普通消息文案**、
  不走 HTTP 状态码，所以要等生图调用链才能接上。
- **预期**：P2-4 / P2-5 会接上。若那之后仍未接上，说明分类设计与上游行为不符，需要重新设计。
- **进展（P2-5，2026-12-01）**：✅ **已接上** ——
  `internal/imgapi/errors.go` 的 `classifyText` 现在会产出 `ErrQuotaExhausted` / `ErrContentPolicy`，
  `internal/imgapi/conversation.go:94` 的 `Generate` 会调用它。
  **但**：P2-5 的任务评审查出 3 条 Important（其中 Important 3 是「正常正文被误判成上游失败」，
  修法是在 `Generate` 里加「**没有资产才分类**」的闸门）——
  所以**这条在 P2-5 修复轮 1 归档前**不算彻底结案。
- **进展（P2-5 修复轮 1，2026-12-01）**：✅ **彻底结案** ——
  闸门已落地（`conversation.go` 的 `Generate` 里 `len(assets) == 0` 才分类），
  并有两条端到端测试钉住：
  `TestGenerate_AssetGateIgnoresQuotaWordsInText`（有资产 + 正文含额度词 → 成功返回图片）
  与 `TestGenerate_QuotaTextWithoutAssetsIsClassified`（无资产 + 拒绝文案 → 报 `ErrQuotaExhausted` 且
  `ResetAt` 非零）。
  **残留**：闸门自身的两个盲区已单独记为 **M52**（等 P2-7 实测），不挡本条结案。
- **状态**：**fixed**（P2-5 修复轮 1，commit `3bdc055`）

---

## M7 · `Quota.Remaining` 的 `null` 与 `0` 被混成同一个值

- **来源卡**：[P2-3](tasks/P2-3.md)（任务评审的重点判断项）
- **问题**：上游的 `remaining` 是 `*int`，`null` 时落成 `0` ——
  「0 次可用」与「上游没给这个数」变成同一个值。调度侧无法区分「额度真的用完了」
  与「上游没报数」。
- **待定**：是否需要在 `Quota` 上加一个显式的「未知」标志，取决于 P3 账号池的额度巡检怎么用。
- **状态**：**fixed**（X-5，commit `62f34ba`）——
  `internal/imgapi.Quota` 加了 `RemainingKnown bool` 单独表达「上游有没有报 `remaining` 这个数」
  （`HasLimit` 的语义不变：它说的是「上游给了 `image_gen` 这一项」）；
  桥包 `internal/pool/imgquota.ProbeQuota` 改成 `if q.HasLimit && q.RemainingKnown` 才落 `&remaining`
  ⇒ 上游 `remaining` 为 `null` 时池侧额度字段落 NULL（未知），`applyQuota` 的「nil ⇒ 不下架」守卫得以生效，
  **健康号不会再被当成额度耗尽下架**；上游真报 `0` 时照旧落 0 ⇒ fresh 账号仍被下架成 `quota_exhausted`。

---

## M8 · `internal/proxy.Redact` 对「无协议」写法同样失效（与 P2-3 的 I-1 同源）

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 期间，协调方独立复核时发现
- **位置**：`internal/proxy/normalize.go:184-190` —— `Redact` 就是 `url.Parse` + `u.Redacted()`
- **问题**：
  - 对 `user:pass@host:port`（**不带协议**），`url.Parse` 得到 `Scheme="user"` /
    `Opaque="pass@host:port"` → `u.User == nil` → `u.Redacted()` **原样返回**，口令泄漏；
  - 对 `host:port`，`url.Parse` 报「first path segment in URL cannot contain colon」
    → 返回 `<invalid proxy url>` —— 不泄漏，但把一种**合法写法**当成非法。
- **当前可达性：不可达。** `Redact` 的调用方（`internal/auth/auth.go:155`、
  `internal/proxy/proxy.go:57`、`internal/proxy/probe.go:82,101`、
  `cmd/regtest/main.go:460,733`、`cmd/regtest/proxy.go:300`）传进来的**都是 `Normalize`
  规范化过的 URL**（`Proxy.URL` 的文档明写「规范化后的代理地址」），
  所以线上暂时漏不出来 —— 按 SDD 规则算 **Minor**，不进修复循环。
- **为什么仍然要记**：它是项目里「打印代理就一定安全」的 canonical helper，
  注释还写着「日志和 CLI 输出里一律用这个」。P2-3 的 I-1 正是**照着它抄了一份**
  放进 `internal/imgapi` 才出的事。哪天有人拿它去打印**原始行**，就会漏。
- **建议**（二选一）：
  1. 让 `Redact` 对无协议写法也成立 —— 与 P2-3 修好的 `internal/imgapi.redactProxy`
     用同一套判据（协议形式 / `user:pass@host:port` / `host:port:user:pass` / `host:port`）；
  2. 或者至少在注释里写明「**只对已规范化的 URL 有效**」，并在 `Normalize` 的
     文档里把这条依赖关系点明。
- **状态**：fixed（commit ffd9e7d）—— 代理脱敏已下沉到叶子包 `internal/util.RedactProxy`，`internal/proxy.Redact` 改调它 ⇒ 四种写法（`scheme://…` / `user:pass@host:port` / `host:port:user:pass` / `host:port`）都只留 `xxxxx`，认不出来的一律 `***` ⇒ 无协议写法不再漏口令。

---

## M9 · `internal/imgapi` 的 `snippet` 与 `Error.Error()` 分支缺直接测试

- **来源卡**：[P2-3](tasks/P2-3.md) 任务评审的 Minor
- **位置**：`internal/imgapi/errors.go` 的 `snippet()`（按 rune 截断）与 `Error.Error()`
  的各格式化分支
- **问题**：
  - `snippet()` 的边界没被断言：恰好等于 n、超过 n、多字节字符被截在中间时不该劈开 UTF-8；
  - `Error.Error()` 的 `Status` / `RetryAfter` / `ResetAt` / `Message` 四个可选字段
    各自出现时输出长什么样，没有直接断言（评审指出这块覆盖不足）。
- **部分已被修复轮 1 覆盖**：M-10（`imgapi: ` 前缀重复）的修复必然给 `Error.Error()`
  补了断言，`Kind != nil` / `Kind == nil` 两条主分支此后有测试咬住。
  `snippet()` 的边界仍然没有断言。
- **状态**：fixed（P2-5 修复轮 1，commit `3bdc055` —— 补了 `TestSnippet_Boundaries`（恰好等于 n 不截断 / 超过 n 截断 / 多字节字符不被劈开）与 `TestError_Error_Branches`（`Status` / `RetryAfter` / `ResetAt` / `Message` 四个可选字段各自出现时的输出）两条测试）
  `TestSnippet_Boundaries`（恰好等于 n 不截断 / 超过 n 截断 / 多字节字符不被劈开）
  与 `TestError_Error_Branches`（`Status` / `RetryAfter` / `ResetAt` / `Message`
  四个可选字段各自出现时的输出））

---

## M10 · P2-3 任务评审的其余 Minor 原文措辞丢失，需要重列

- **来源卡**：[P2-3](tasks/P2-3.md) 任务评审
- **问题**：那次评审一共给了 11 条 Minor，但**评审者只落了 diff 包**
  （`.superpowers/sdd/p2-3/review-p2-3.md`），**结论只在回传里，没有落盘**。
  协调方只独立复核并复述了其中 3 条（模板自洽性覆盖、`Profile.Language` 校验、
  `Error.Error()` 前缀重复 —— 前两条搭车进了修复轮 1，第三条也进了）。
  **其余编号的原文措辞在会话上下文压缩后丢失。**
- **风险**：这些 Minor 可能被**静默丢弃** —— 谁都不知道它们说了什么，也就没人能修。
- **处置（阻塞项）**：
  1. P2-3 修复轮 1 之后的 **scoped re-review** 必须在当前 diff 上**重新列一遍**
     仍然开放的 Minor，把措辞落盘；
  2. **最终整枝评审**也要独立重推一遍，不能只信这份清单。
- **进展**：✅ 第 1 条已完成 —— 修复轮 1 的 scoped re-review
  （subagent(a1c8afc7194e3c832)）在当前 diff 上重列了一遍，
  产出 **M12 ~ M23 共 12 条新条目**（见下节），本条原文缺失造成的漏洞已补上。
  第 2 条（最终整枝评审独立重推）仍待办。
- **状态**：todo（P2-3 评审的 11 条 Minor 措辞只落了 diff 包；第 1 条（scoped re-review 重列，已产出 M12~M23）已完成，**第 2 条（X-4 整枝评审独立重推一遍）随本轮整枝评审一起做** ⇒ 留到合入后）

---

## M11 · `imgapi.redactProxy` 与 `internal/proxy.Normalize` 是两份手工对齐的代码

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 —— 实现者的顾虑，协调方判定为**真实但当前无害**
- **背景**：P2-3 的 I-1 要求 `internal/imgapi` 保持纯库、**不引入 `internal/proxy`**
  （那是代理池子系统：文件源 / API 源 / 出口探活）。于是 `redactProxy` 自己按
  `internal/proxy.Normalize` 文档里列的写法（协议形式 / `user:pass@host:port` /
  `host:port:user:pass` / `host:port`）**手工对齐**了一遍。
- **问题**：`Normalize` 以后**加新写法**时，`redactProxy` **不会跟着变**。
  漏掉的写法会退化成 `"***"` —— **安全**（不会泄口令），但错误信息里看不到地址，
  排查时少了「到底哪个地址不合法」这条线索。
- **为什么现在不修**：要消掉这份重复，就得让 `internal/imgapi` 依赖 `internal/proxy`，
  或者把脱敏函数下沉成一个两边都引用的叶子包（比如 `internal/util`）——
  两者都是**跨卡的结构性决定**，不该在 P2-3 的修复轮里顺手做。
- **建议**（二选一，留给最终整枝评审 triage）：
  1. 把脱敏下沉到 `internal/util`（那里是 stdlib-only 的叶子包），
     `internal/proxy.Redact` 与 `internal/imgapi.redactProxy` 都调它 —— 顺带把
     M8 那个同源漏洞一起解决；
  2. 或者在 `internal/proxy.Normalize` 的文档里写明「新增写法时要同步 `redactProxy`」，
     并在两处各留一条互相指认的注释。
- **状态**：fixed（commit ffd9e7d）—— 脱敏实现下沉到 `internal/util.RedactProxy`（stdlib-only 的叶子包，不引入新依赖边、不成环），`internal/proxy.Redact` 与 `internal/imgapi.redactProxy` **都调它** ⇒ 全仓只剩一份实现，`Normalize` 以后加新写法不会再漂。

---

# P2-3 修复轮 1 的 scoped re-review 产出的新 Minor

> 来源：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（subagent(a1c8afc7194e3c832)）。
> 那一轮把 5 条 findings 全部判为 ADDRESSED、无新 Critical/Important；
> 下面是它同时重列出来的、**当时仍然开放**的 Minor。
> ★ 标记的是这一轮**新**发现的，其余是在册但仍开放。

---

## M12 · 重试时长无上限钳制，`time.Duration` 会溢出

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新）
- **位置**：`internal/imgapi/retry.go` 的 delta-seconds 分支与 JSON number 分支
- **问题**：解析出的秒数**直接**乘成 `time.Duration`，没有上限。
  极大值（delta-seconds 或 JSON number）会 int64 溢出成**负数或乱值** ——
  账号池拿到的是错误的冷却时长（可能立刻又打过去）。
  `time.ParseDuration` 那条路径自带溢出保护，只有这两条没有。
- **为什么是 Minor 而不是 Important**：触发它需要上游返回一个荒谬的秒数；
  现实里 429 的 `Retry-After` 不会那么大。但溢出成**负数**的后果是
  「立刻重试」—— 对一个正在被限流的账号来说不太妙。
- **建议**：钳一个上限（例如 1 小时），或改成饱和加法。
- **状态**：fixed（commit `b3f0ea0`）—— `internal/imgapi/retry.go` 新增具名常量 `maxRetryAfter`（1 小时），并在**出口** `retryAfter`（所有来源的汇合点）统一把时长钳到 `[0, 上限]` ⇒ 荒谬的秒数不再溢出成**负数**（负数在账号池里等于「立刻重试」），且**只压上限**：HTTP-date「时刻已过去 ⇒ 取 0」的下限语义原样不动。

---

## M13 · HTTP-date 已过期时会吞掉 body 里的重试时长

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新）
- **位置**：`internal/imgapi/retry.go` —— 头的解析返回 `(0, true)`，于是
  `retryAfter()` 认为「头里有值」，**不再回退**去读 body。
- **问题**：两种「头无效」的处理**不一致**：
  - 头是**乱值** → 返回 `(0, false)` → 回退读 body（合理）；
  - 头是**已过期的 HTTP-date** → 返回 `(0, true)` → **不回退**，
    body 里的 `retry_after` 被白白丢掉。
- **为什么是 Minor**：已过期的 `Retry-After` 本身就说明「现在可以重试了」，
  语义上不算错 —— 但两种无效头行为不一致，是**说不清**而不是**做错**。
- **建议**：统一成「头认不出 → 一律回退读 body」，或者明确注释说明
  「过期的头表示立即可重试，故不再看 body」。
- **状态**：todo（头是已过期的 HTTP-date 时不回退读 body，两种「无效头」口径不一致；**为什么可以留**：过期即「现在可以重试了」，语义上不算错 —— 属口径打磨项，不影响正确性）

---

## M14 · `RetryAfter` 对非 429 状态也会被填

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新）
- **位置**：`internal/imgapi/errors.go` 的 `httpError` —— 无条件 `RetryAfter: retryAfter(header, raw)`
- **问题**：spec `:555` 写的是 `RetryAfter time.Duration  // 429 / cooldown 用`。
  现在 503 的 `Retry-After` 头也会生效，body 字段解析也对 401/403/500 的 body 一律执行。
- **为什么可能是好事**：503 + `Retry-After` 是标准 HTTP 语义，填上是有用的信息。
- **但要有意识地选**：要么把 spec `:555` 的注释改成「任何带 `Retry-After` 的错误」，
  要么在 `httpError` 里按 `Kind == ErrRateLimited` 收窄。
  **现在两边不一致** —— 实现比 spec 宽。
- **状态**：todo（`httpError` 对非 429（503 等）也填 `RetryAfter`，实现比 spec 的「429 / cooldown 用」更宽；**为什么可以留**：要拍一个板 —— 是把 spec 注释改成「任何带 Retry-After 的错误」，还是把实现收窄到 `ErrRateLimited`）

---

## M15 · body 里的重试字段只扫顶层 JSON，嵌套形态认不出

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新）
- **位置**：`internal/imgapi/retry.go` 的 body 解析 —— 只扫顶层 map
- **问题**：上游若把重试时长嵌在 `detail.retry_after` / `error.resets_in_seconds`
  之类的子对象里，就认不出来。
  （P2-5 原本的 brief 里那份 `retryAfterFromBody` **是**覆盖嵌套的 ——
  已被 P2-3 抢先做掉，嵌套这一半随之落空，见 P2-5 卡片的协调方注记。）
- **为什么现在不能补**：真实上游的 429 body 到底嵌不嵌套 —— **未实测**
  （spec §9.4 `:340` / §11 `:373` 两项都还没勾）。
  **不要凭猜测把嵌套路径写死。**
- **处置**：等 P2-7 拿到真实样本再决定要不要补。届时另开卡。
- **状态**：todo（body 里的重试字段只扫顶层 JSON，嵌套形态（`detail.retry_after` 等）认不出；**为什么可以留**：真实上游的 429 body 到底嵌不嵌套**未实测** ⇒ 阻塞在 [P2-7](tasks/P2-7.md)（`human` 卡，未交付），不要凭猜测把嵌套路径写死）

---

## M16 · `Profile.Language` 只判空，没把 trim 后的值写回

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新）
- **位置**：`internal/imgapi/imgapi.go` 的 `New` —— 用 `strings.TrimSpace(...)` 判空，
  但**没有**把 trim 后的值写进 `Config.Fingerprint.Profile.Language`
- **问题**：模板语言带前后空格时（如 `" en-US "`），校验能过，
  但 `acceptLanguage` / `Oai-Language` 拿到的是**带空格的**原值，
  产出畸形的 `Accept-Language` / `Oai-Language` 头。
- **现状**：`internal/browserfp` 的 12 条模板语言都干净，所以**当前触发不了**。
  属于「将来有人手搓模板才会踩」的坑。
- **建议**：要么 `New` 里把 trim 后的值写回去，要么在 `browserfp` 侧保证模板语言永远干净
  并加断言。
- **状态**：todo（`Config.Fingerprint.Profile.Language` 只判空、没把 trim 后的值写回 ⇒ 模板语言带空格时产出畸形的 `Accept-Language` / `Oai-Language`；**为什么可以留**：`internal/browserfp` 现有 12 条模板语言都干净 ⇒ 当前触发不了）

---

## M17 · `Config.UserAgent` 覆盖时不校验，`secCHUA` 退回硬编码 `"148"`

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新）
- **位置**：`internal/imgapi/imgapi.go` 的 `New`（UA 覆盖）+ `secCHUA`（默认值 `"148"`）
- **问题**：`Config.UserAgent` 文档写的是「覆盖模板的 UA,一般不填」。
  若调用方填了一个**不含 `Chrome/`** 的 UA，`secCHUA` 的正则匹配不到，
  就退回硬编码的 `"148"` —— 产出「UA 说 A、`sec-ch-ua` 说 148」的自相矛盾头对。
- **为什么是 Minor**：这是**调用方误用**，且默认值对 7/12 的模板恰好是对的。
  但「自相矛盾的头」正是这套指纹模板库要消灭的那类缺陷。
- **建议**：`New` 校验覆盖的 UA 含 `Chrome/`，或 `secCHUA` 在匹配不到时返回错误而不是猜一个版本。
- **状态**：todo（`Config.UserAgent` 覆盖时不校验，`secCHUA` 匹配不到就退回硬编码 `"148"` ⇒ 产出「UA 说 A、sec-ch-ua 说 148」的自相矛盾头对；**为什么可以留**：属调用方误用，且默认值对 7/12 条模板恰好是对的）

---

## M18 · `isKind` 只被测试调用，且用指针比较而不是 `errors.Is`

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新）
- **位置**：`internal/imgapi/errors.go` 的 `isKind`
- **问题**：
  - 生产代码**零调用** —— 只有测试在用。要么它是给 P2-4/P2-5 预留的，要么该删。
  - 它用 `e.Kind == kind`（指针相等）判断，而不是 `errors.Is`。
    现在 `e.Kind` 是直接赋的 sentinel，指针相等成立；
    但一旦有人把它包一层（`fmt.Errorf("...: %w", ErrRateLimited)`），这个判断就失效。
- **建议**：改成 `errors.Is(e.Kind, kind)`；并明确它是「预留 API」还是「该删」。
- **状态**：todo（`internal/imgapi/errors.go` 的 `isKind` 生产零调用、且用指针比较 `e.Kind == kind` 而不是 `errors.Is`；**为什么可以留**：P2-4/P2-5 早已交付 ⇒ 现在的定性是「预留 API 还是该删」要拍一个板）

---

## M19 · 模板条数硬断言 == 12，模板池一改就红

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新）
- **位置**：`internal/imgapi/templates_test.go` 的模板条数断言
- **问题**：这是**有意为之**的探针（提醒「加模板要同步更新断言」），
  但它把「往模板池加一条模板」变成**必须同步改测试**的动作 ——
  加模板本来是纯数据操作。
- **权衡**：探针的价值（提醒同步）vs 摩擦（加模板要改测试）。
- **建议**：改成「至少 12 条」之类的下界断言，另加一条「每条模板的语言非空」的自洽断言 ——
  既保住探针价值，又不挡着加模板。
- **状态**：todo（`internal/imgapi/templates_test.go` 的模板条数硬断言 `== 12` ⇒ 往模板池加一条就得同步改测试；**为什么可以留**：这是有意的探针，改成「至少 12 条」的下界断言是打磨项）

---

## M20 · 「非 429 状态也填 `RetryAfter`」这一新行为没有测试

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新）
- **位置**：`internal/imgapi/retry_test.go`
- **问题**：M14 说的那个行为（503 也填 `RetryAfter`）目前是**隐式**的 ——
  没有测试咬住它。将来有人把 `httpError` 收窄成只对 429 填，
  或者反过来，全都不会有测试变红。
- **关联**：与 M14 是一对 —— **先定了 M14 怎么收口，再补这条测试**，
  否则测试会把还没拍板的行为固化下来。
- **状态**：todo（「非 429 状态也填 `RetryAfter`」这个行为没有测试咬住；**为什么可以留**：与 M14 是一对 —— 先定了 M14 怎么收口再补这条测试，否则测试会把还没拍板的行为固化下来）

---

## M21 · `postJSON` 用 `io.ReadAll` 无上限读响应体

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（越界观察 3）
- **位置**：`internal/imgapi/imgapi.go` 的 `postJSON`
- **问题**：响应体多大都全读进内存。修复轮 1 又在同一个 body 上多做了一次 JSON 解析
  （`parseRetryAfterBody`）—— 内存里同时存在原始字节和解出来的 map。
- **现状**：生图端点的响应本来就有界（额度查询是几 KB、SSE 是流式另算），
  真实风险低。
- **建议**：`io.LimitReader` 封个上限（例如 8 MB），超了报错。
- **状态**：fixed（`9bd3850`（X-15）—— `postJSON` / `getJSON` / `runConversation` 的错误分支全部改成 `readLimited`（`io.LimitReader(上限+1)` + 长度判定 ⇒ **能区分「刚好等于上限」与「超过上限」**），上限 8MB（包内变量 `maxResponseBytes`，用例可临时改小）；超限返回明确错误（`errors.Is(err, errResponseTooLarge)`）且**错误文本里不回显响应体**）

---

## M22 · `New` 只校验 `Fingerprint.ID > 0`，不校验模板是否真实存在

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（越界观察 4）
- **位置**：`internal/imgapi/imgapi.go` 的 `New`
- **问题**：手搓一个 `ID=999`、`UA` 为空的 `browserfp.Template` 能通过 `New` ——
  然后 `util.FixedUserAgent` 兜底、`secCHUA` 猜一个 `"148"`，
  产出一整套「看起来像那么回事」但**库里根本没有**的画像。
- **为什么现在无害**：模板是按 id 从 `internal/browserfp` 取的，
  调用方不会手搓。`internal/imgapi` 目前也没有外部调用方。
- **建议**：用 `browserfp.TemplateByID(cfg.Fingerprint.ID)` 核对一遍。
  但要注意 `browserfp` 是 **append-only** 库，模板只会加不会改 ——
  核对「这个 id 存在」是安全的。
- **状态**：todo（`imgapi.New` 只校验 `Fingerprint.ID > 0`、不核对模板是否真实存在 ⇒ 手搓的 `ID=999` 也能过；**为什么可以留**：模板是按 id 从 `internal/browserfp` 取的、调用方不会手搓，`internal/imgapi` 目前也没有外部调用方）

---

## M23 · 错误文本回显上游原始 body（上限 300 rune）

- **来源卡**：[P2-3](tasks/P2-3.md) 修复轮 1 的 scoped re-review（★ 新 / 越界观察 2）
- **位置**：`internal/imgapi/errors.go` 的 `httpError` → `Message: fmt.Sprintf("%s: %s", path, snippet(raw, 300))`
- **问题**：上游 400 的错误体若**回显请求内容**（有些上游会把收到的字段原样退回），
  或错误体里带邮箱 / token，那就会随 `err.Error()` 落进日志 ——
  与全局约束「上游返回的 token / cookie / 邮箱一律不进错误文本」**擦边**。
- **重要**：这是**修复前就存在**的行为（修复轮 1 只改了缩进），不是本轮引入。
- **为什么还没定性**：要看上游 4xx 的错误体到底长什么样 —— 同样是**未实测**
  （spec §11「403 的响应体形状(有没有可判定的封禁信号)」也还没勾）。
- **建议**：等真实样本到手再定 —— 如果上游 4xx 的 body 里确实会带凭据，
  那 `Message` 要改成「按错误码归一化 + 只留可判定的信号」，不能原样回显。
- **补充（P2-4 scoped re-review 的范围外观察 1）**：这条在 P2-4 的复审里被**再次独立指出**，
  并且给出了更具体的触发路径 ——
  `internal/imgapi/conversation.go:204` 的 `f/conversation` 非 200 响应**也走 `httpError`**，
  与 `assets.go` 的 estuary 是同一个源头。
  若上游在错误 body 里回显带 `sig=` 的 `download_url` 或 token，会原样进错误文本。
  **仍未实测**（上游 4xx 的 body 形状未知）—— 结论不变，**但这条现在有两个独立来源，应优先处理**。
- **补充（P2-5 任务评审，2026-12-01）**：**这条的范围比原来写的更宽 —— 有两条链路。**
  ① **HTTP 错误链路**：`httpError` 回显上游 body（本条原文描述的那条）。
  ② **正文文案链路**：`classifyText` 造的 `Error.Message` 走的是 `snippet(redactSecrets(text), 300)`，
  **有脱敏** —— 但评审实测发现 `redactSecrets` 自己**漏抹**了一种形态
  （`Authorization: Bearer <opaque>` → token 原样留下），
  所以「正文链路有脱敏」这句话在修复轮 1 之前**并不成立**。
  **修复轮 1 修完 Important 1 之后，这条才能真正收敛。**
- **补充（P2-5 修复轮 1 之后，2026-12-01）**：正文文案链路 ✅ **已脱敏** ——
  `redactSecrets` 的执行顺序已改成「scheme 规则先跑、带标签后跑、cookie 单独一条」，
  值门槛下调到 `{1,}`，短 token 也不漏（协调方独立抽验 10 种凭据形态全过）。
  **但 HTTP 错误链路（①）仍然原样回显上游 body** ——
  `httpError` 的 `Message: fmt.Sprintf("%s: %s", path, snippet(raw, 300))`
  **没有过 `redactSecrets`**。这是本条**剩下的唯一一半**。
- **处置（P2-5 修复轮 2，2026-12-01 派发）**：**HTTP 错误链路（①）在修** ——
  `httpError` 的 `Message` 改成**先脱敏整段 body、再截断**
  （`snippet([]byte(redactSecrets(string(raw))), 300)`）。
  修法要求写进了 `p2-5-fix2-brief.md`，含「脱敏必须在截断之前」的坑
  （反了会把凭据劈成半截）与「不许动 `raw` 变量（`retryAfter` 要用原始 body）」。
  **注意**：M23 里「按错误码归一化、只留可判定的信号」那套大改**不在这一轮** ——
  它依赖上游 4xx 的 body 形状（未实测），仍归 P2-7。
- **进展（P2-5 修复轮 2，2026-12-01）**：HTTP 错误链路（①）✅ **已修** ——
  `httpError` 的 `Message` 改成**先脱敏整段 body、再截断**
  （commit `321c03b`）。scoped re-review 实测：5 种凭据形态 + 端到端 + 边界半截凭据
  全部通过，「去掉脱敏」「脱敏与截断对调」两个变异各自变红。
  **本条剩下的**：只有「按错误码归一化」那套大改（等 P2-7 实测）。
- **状态**：fixed（commit ffd9e7d）—— `httpError` 的 body 链路仍过 `redactSecrets`（**顺序不变**：先脱敏、后截断；`raw` 本身不动，`retryAfter` 照旧用原始 body），并补一条用例钉住「HTTP 错误链路必须过 `redactSecrets`」+ 包级规则写进 `internal/imgapi` 包注释；「按错误码归一化 + 只留可判定的信号」仍等 P2-7 的真实抓包样本。
  **已被三轮评审独立指出，优先度最高**）

---

# P2-4 任务评审产出的 Minor

> 来源：[P2-4](tasks/P2-4.md) 的任务评审（subagent(a5621ad6f5cb1111c)）。
> 那一轮 spec ✅、无 Critical、**3 条 Important**（进修复循环）、12 条 Minor。
> 标「已搭车修复」的 3 条跟着修复轮 1 一起做了；其余留在这里由最终整枝评审 triage。

---

## M24 · `walk` 遍历 map 用的是随机序 → 文本与资产的顺序会飘

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 1（**已搭车进修复轮 1**）
- **位置**：`internal/imgapi/sse.go` 的 `walk` —— `for k, v := range m`（Go 的 map 迭代序随机）
- **问题**：同一个事件里多个 text 块的拼接顺序、多个资产的顺序**都是不确定的**。
  评审实测 200 次：`"ALPHABRAVO"` 出现 177 次、`"BRAVOALPHA"` 23 次；
  资产顺序 `"file_A,file_B"` 168 次、`"file_B,file_A"` 32 次。
- **为什么重要**：P2-5 的 `classifyText` 如果按「串里先匹配谁」而不是按「规则优先级」实现，
  就会在 `ErrQuotaExhausted` 与 `ErrContentPolicy` 之间**随机翻转** ——
  这正是规格 §3.4 点名的最坏误判（额度耗尽被误判成策略拒绝）。
  `res.Images` 的顺序飘也会影响 P4 的多图聚合。
- **建议**：`walk` 遍历 map 时**按 key 排序**再走。
- **状态**：fixed（P2-4 修复轮 1，commit `e1f0221` —— `internal/imgapi/sse.go` 的 `walk` 改成按 key 排序遍历，文本与资产的拼接顺序不再飘）

---

## M25 · 资产指针不去重 → 同一张图可能被下载两次

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 2（**已搭车进修复轮 1**）
- **位置**：`internal/imgapi/sse.go` 的 `collectAssets` + `internal/imgapi/conversation.go` 的 `Generate`
- **问题**：上游若在两个事件里重复回显同一个指针（真实 SSE 有 **26 个 `(no type)` 事件**，
  重复回显完全可能），同一张图会被**下载两次**并进 `res.Images` 两次。
- **影响**：白白多一次两跳下载（每次都要过 estuary），还可能撞上限流。
- **建议**：按 `Scheme + ID` 去重。
- **状态**：fixed（P2-4 修复轮 1，commit `e1f0221` —— `internal/imgapi/sse.go` 新增 `dedupeAssets`，按 `Scheme + ID` 去重，同一张图不会被下载两次）

---

## M26 · 空提示词只判 `== ""`，纯空白会照打上游

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 6（**已搭车进修复轮 1**）
- **位置**：`internal/imgapi/conversation.go` 的 `Generate`
- **问题**：`opts.Prompt == ""` 才报错，`"   "` 这种纯空白会照发上游 ——
  白白浪费一次生图额度，还可能拿到上游的一个无意义错误。
- **建议**：`strings.TrimSpace(opts.Prompt) == ""` 就报错。
- **状态**：fixed（P2-4 修复轮 1，commit `e1f0221` —— `internal/imgapi/conversation.go` 的 `Generate` 改成 `strings.TrimSpace(opts.Prompt) == ""` 就报错，纯空白不再照打上游）

---

## M27 · `collectText` 把多个 parts 无分隔符拼起来

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 3
- **位置**：`internal/imgapi/sse.go` 的 `collectText`
- **问题**：parts 之间**不加任何分隔符**（`"ALPHABRAVO"`）。
  真实探针是**按 list 收集、打印时才用空格 join** 的 —— 所以 parts 是**独立片段**，
  无分隔符拼接会制造出**原文里不存在的相邻关系**。
- **两面性**：既可能帮 P2-5 命中被拆开的关键词（`"用量"`+`"上限"` → `"用量上限"`），
  也可能把两个无关片段凑成假命中。
- **谁拥有这个决定**：**P2-5** —— 文本匹配语义是那张卡的活。
  已在 P2-5 卡片里记下，让它的实现者明确选一边并写进注释。
- **状态**：fixed（P2-5，commit `85a1fb0` —— 实现者已明确选边并写进 `internal/imgapi/errors.go` 的注释：无分隔符拼接是**刻意**的（上游流式吐字会把词拆到两个 part），代价由「关键词表只放成句短语」控制）

---

## M28 · `bufio.Scanner` 超 8MB 时整条 SSE 流被丢弃

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 4
- **位置**：`internal/imgapi/sse.go` 的 `parseSSE`（8MB 行上限）
  + `internal/imgapi/conversation.go` 的 `runConversation`（`return parseSSE(...)` 直接把 err 抛掉）
- **问题**：一帧超长 → `parseSSE` 返回 `(out, err)` → 上层**把已经解析出来的事件整个丢掉**
  → 一次生图白费（连同那个 540 秒有效期的 sentinel token）。
- **建议**：超限时**跳过该帧**继续解析，而不是放弃整条流。
- **状态**：fixed（`9bd3850`（X-15）—— 弃用 `bufio.Scanner`（它在 `ErrTooLong` 后**无法续读**），改自写 `sseLineReader`（`bufio.Reader.ReadLine` + 64KB 行缓冲）：超长的帧**只丢那一帧的内容**、读到下一个换行继续解析 ⇒ 已解析出来的事件不丢、内存仍有界（8MB 硬上限）；跳过数由 `parseSSE` → `runConversation` → `Result.SkippedFrames` 一路带出（**可观测**），且「**一张图都没拿到 + 有帧被跳过** ⇒ 必须报错」（不许静默返回空结果））

---

## M29 · `meta.URL` 这个回退字段没有测试覆盖

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 5
- **位置**：`internal/imgapi/assets.go` —— `download_url` 缺失时回退到 `url` 字段
- **问题**：删掉这个回退分支，测试套件仍然全绿（评审做了变异验证）。
  它来自真实探针（有实测依据），但**不是**规格 §9.2 点名的字段。
- **状态**：fixed（`9bd3850`（X-15）—— 补 `TestDownloadAsset_FallsBackToURL`：假服务器的资产元数据**只给 `url`、不给 `download_url`** ⇒ 断言下载请求**确实打到了那个 url** + 拿到图片字节；协调方与评审各自独立做过变异（删掉回退分支 ⇒ 真红））

---

## M30 · `model()` 把任意 `opts.Model` 原样透传

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 7
- **位置**：`internal/imgapi/conversation.go` 的 `model()`
- **问题**：注释里写「上游只认 auto（gpt-image-2 这类名字会被换算成 auto）」——
  但这**未实测**（规格 §9.2 没提）。若上游不认，会退化成一次无谓的 400。
- **状态**：todo（`internal/imgapi/conversation.go` 的 `model()` 把任意 `opts.Model` 原样透传；**为什么可以留**：「上游只认 auto」是**未实测**的 ⇒ 阻塞在 [P2-7](tasks/P2-7.md)）

---

## M31 · `getJSON` 与 `postJSON` 近乎同构

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 8
- **位置**：`internal/imgapi/assets.go` 的 `getJSON` + `internal/imgapi/imgapi.go` 的 `postJSON`
- **问题**：两个函数结构几乎一样，只差 method、body 与 `Accept` 头。
- **建议**：合并成一个带 method 参数的助手。
- **状态**：todo（`getJSON` 与 `postJSON` 近乎同构；**为什么可以留**：合并要改公共 helper 的形状，属重构项 ⇒ 归最终整枝评审）

---

## M32 · 资产定位的第一跳不检查 `Content-Type`

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 9
- **位置**：`internal/imgapi/assets.go` 的 `downloadAsset`
- **问题**：万一上游哪天直接回字节，报错会是
  `parse asset meta: invalid character ...` —— 不如「第一跳不是 JSON」直观。
- **状态**：todo（资产定位的第一跳不检查 `Content-Type`；**为什么可以留**：只影响报错文案的直观程度，不影响正确性）

---

## M33 · 实现者报告里 `gofmt -l` 「无输出」的说法只在一个时刻成立（**账本准确性**）

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 10
- **位置**：`docs/orchestration/reports/P2-4-report.md` §3.3
- **真相**：报告写「`gofmt -l ./internal/imgapi/` 无输出」—— **在报告写下的那一刻是真的**
  （实现者刚写完文件，工作区是 LF）。但任务评审者做**变异测试**后用 `git checkout --` 还原，
  那一还原经 `core.autocrlf=true` 把 3 个新文件重新物化成 **CRLF**，
  于是 `gofmt -l` 开始列它们。
- **结论**：**提交的 blob 是干净的** —— `git ls-files --eol` 显示
  `i/lf`（index 全是 LF），`w/crlf` 只出现在工作区。**这不是格式问题，是 CRLF 伪影。**
- **为什么记它**：账本里的输出与事实不符会误导下一个执行者 ——
  下一个要改 `assets.go`/`conversation.go`/`sse.go` 的人若照着报告跑 `gofmt -w`，
  会把整个文件的行尾改掉，产生巨大噪声 diff。
- **处置**：已在 P2-4 修复轮 1 的 brief 里点名这 3 个文件并给了正确的验格式方法
  （`git show :<file> | gofmt -d` 验 **index 版本**）。
- **状态**：todo（实现者报告里「`gofmt -l` 无输出」只在写报告那一刻成立（`core.autocrlf=true` 的 CRLF 伪影，提交的 blob 是干净的）；**为什么可以留**：已在 P2-4 修复轮 1 的 brief 里点名那 3 个文件并给了正确验法（`git show :<file> | gofmt -d`））

---

## M34 · 「estuary 请求不含凭据」这个说法说过头了 —— cookie 照样会被带上

- **来源卡**：[P2-4](tasks/P2-4.md) 任务评审的 Minor 11
- **位置**：`internal/imgapi/assets.go` 的 estuary 请求（只组装了 `User-Agent` 头）
  + `docs/orchestration/reports/P2-4-report.md` §7
- **问题**：报告 §7 写「estuary 请求头不含 Authorization……凭据不该出现在图片下载请求里」。
  **前半句对**（Authorization 头确实没有），**后半句说过头**：
  共享的 bogdanfinn client **带 cookie jar**，而 estuary 的 URL 在 **chatgpt.com 域上**，
  **cookie 照样会被自动带上**。真实探针也如此（无害）。
- **影响**：测试只查 header，**看不到 cookie** —— 所以「没有凭据」这个结论
  在测试层面是**无法证伪**的，别把它当成已验证的性质。
- **状态**：todo（P2-4 报告 §7「estuary 请求不含凭据」说过头 —— 共享 client 带 cookie jar、estuary 的 URL 在 chatgpt.com 域上 ⇒ cookie 照样会被带上；**为什么可以留**：是表述纠正不是缺陷，真实探针同样如此（无害））

---

## M35 · `safeErr.Unwrap()` 把带 `sig=` 的原始 `*url.Error` 留在错误链里

- **来源卡**：[P2-4](tasks/P2-4.md) 修复轮 1 的实现者顾虑（协调方裁定：接受为 Minor）
- **位置**：`internal/imgapi/assets.go` 的 `safeErr.Unwrap()`
- **问题**：`safeErr.Error()` 给出的文本**没有地址**（这是修复轮 1 的成果，Important 1 已修），
  但 `Unwrap()` 交回的是**原始的 `*url.Error`** —— 那个结构体的 `URL` 字段里
  `sig=` 还在。调用方若写 `var ue *url.Error; errors.As(err, &ue)`，
  再打印 `ue.Error()` 或 `ue.URL`，**签名又出来了**。
- **为什么不是 Important**：`err.Error()` 是本仓唯一的日志出口，
  且目前**没有任何调用方**去 `errors.As` 掏 `*url.Error` 再单独渲染。
  这是一条**潜在**泄漏路径，不是正在漏。
- **将来怎么修**：`ue2 := *ue; ue2.URL = redactURL(ue.URL)` ——
  复制一份脱敏的 `*url.Error` 再包进去，`errors.As` 照样认得出 `*url.Error`，
  但它自己的 `Error()` 里已经没有 `sig=`。**改的时候别忘了 `errors.Is(context.Canceled)` 仍要成立。**
- **状态**：fixed（commit ffd9e7d）—— `safeErr.Unwrap()` 交回的是 `*url.Error` 的**脱敏副本**（`URL` 的 query / userinfo 与内层错误文本都抹掉），`errors.As` 照样认得出 `*url.Error`，`errors.Is(context.Canceled)` 与 `Timeout()` / `Temporary()` 语义不变。

---

## M36 · `transportErrText` 的兜底正则拦不住「没有完整 URL 的裸 `sig=xxx`」

- **来源卡**：[P2-4](tasks/P2-4.md) 修复轮 1 的实现者顾虑（协调方裁定：接受为 Minor）
- **位置**：`internal/imgapi/assets.go` 的 `transportErrText` / `urlInTextRe`
- **问题**：兜底逻辑 `urlInTextRe` 只认**形如 `scheme://…` 的完整 URL**。
  上游错误文本里若单独出现 `sig=xxx`（没有完整 URL 兜着），正则**匹配不到**，
  那段文本会原样留在错误里。
- **为什么是 Minor**：`sig=` 在本仓里**只出现在 `download_url` 的 query 里**，
  而那条路径一定带完整 URL，第一道 `strings.ReplaceAll(text, rawURL, redactURL(rawURL))`
  就已经把它抹掉了。裸 `sig=` 只可能来自上游**自己**在错误文本里回显 ——
  那需要上游先自己泄漏，不是本仓引入的。
- **⚠️ P2-4 scoped re-review 实测：这条比上面写的更宽。**
  复审用临时探针实测出**两条**漏网路径：
  1. **不走 `*url.Error` 的路径**：`upstream said: sig=SUPERSECRET is invalid`
     → 原样保留（兜底正则只认完整 URL）。
  2. **走 `*url.Error` 分支的路径**：该分支只丢**外层** URL、不做键值对兜底，
     所以**内层**错误里的裸 `sig=` 同样保留（`Get sig=SUPERSECRET expired`）。
  内层错误带**完整 URL** 时会被正确抹掉（实测 → `Get failed on http://127.0.0.1:1/backend-api/estuary/content`）。
  **即：当前的实际泄漏面 = 上游自己在错误文本里回显裸 `sig=`。**
- **将来怎么修**：在 `transportErrText` 末尾加一条针对 `sig=` / `token=` / `key=`
  这类**键名**的兜底替换（只抹键值对，不动其余文本）——
  两条漏网路径都要被这一条兜住。
- **状态**：fixed（commit ffd9e7d）—— `transportErrText` 末尾加了一条**按键名**的兜底替换（`sig=` / `token=` / `key=` / `secret=` / `password=` 等）⇒ 上游错误文本里裸的键值对（含 `*url.Error` 的**内层**错误）一律抹掉，且只抹键值对、其余诊断文本一个字不动。

---

## M37 · 「地址不进错误文本」这条规则在包内**不统一**

- **来源卡**：[P2-4](tasks/P2-4.md) 修复轮 1 的实现者顾虑（协调方裁定：接受为 Minor）
- **位置**：`internal/imgapi/imgapi.go` 的 `postJSON`（**P2-3 归档的实现，本卡 brief 明令不许动**）
- **问题**：修复轮 1 把 `assets.go` 的 `getJSON` / `downloadAsset`、
  `conversation.go` 的 `runConversation` 都套上了 `safeTransportError`，
  但 `imgapi.go` 的 `postJSON` **没有**。同一条规则，包内一半管一半不管。
- **为什么不是 Important**：`postJSON` 打的是 `c.BaseURL + path`，
  path 是 `/backend-api/sentinel/chat-requirements/prepare|finalize` 这类路径，
  **URL 里没有凭据**（凭据在 header 里，不在 URL 里）。
- **为什么仍然要记**：① 规则不统一，下一个改 `postJSON` 的人不知道该守哪条；
  ② 将来若把某个带 query 参数的端点走 `postJSON`，就漏了。
- **将来怎么修**：给 `postJSON` 也套上 `safeTransportError`，
  顺手在 `internal/imgapi` 放一条包级注释说明「**凡是把 transport 错误拼进文本的地方，
  一律走 `safeTransportError`**」。
- **状态**：fixed（commit ffd9e7d）—— `postJSON` 的两处 transport 错误都套上了 `safeTransportError`，并在 `internal/imgapi` 的包注释里写下包级规则「凡是把 transport 错误拼进文本的地方，一律走 `safeTransportError`」⇒ 包内规则不再只落实一半。

---

## M38 · `redactURL` 保留 host 与 path → 资产 id 仍留在路径里

- **来源卡**：[P2-4](tasks/P2-4.md) 修复轮 1 的实现者顾虑（协调方裁定：接受）
- **位置**：`internal/imgapi/assets.go` 的 `redactURL`
- **问题**：脱敏只抹 `query` 与 `userinfo`，`/backend-api/estuary/content?id=file_x`
  里的 `file_x`（资产 id）**留在路径中**。
- **为什么接受**：资产 id **不是** bearer capability ——
  estuary 的下载凭证是 `sig=`，那个已经被抹了。只有 id 没有 sig，
  上游不会把字节给出来。而 host 与 path 是**排查必须的信息**
  （「连的是哪个主机、哪条路径」），抹掉等于把诊断线索也毁掉 ——
  正是修复轮 1 brief 明确禁止的修法。
- **状态**：accepted（**理由：资产 id 非凭据，host/path 是诊断必需**）

---

## M39 · `walk` 的排序是 **JSON key 字典序**，不是上游语义序

- **来源卡**：[P2-4](tasks/P2-4.md) 修复轮 1 的实现者顾虑（协调方裁定：接受为 Minor）
- **位置**：`internal/imgapi/sse.go` 的 `walk`
- **问题**：修复轮 1 把 map 遍历改成**按 key 排序**，顺序因此**确定**了 ——
  但那是**字典序**，不一定是上游原本的语义顺序
  （真实 SSE 里各 part 的先后是上游定的，字典序可能与它相反）。
- **为什么不是缺陷**：本轮的目标只是「**顺序必须可复现**」，
  字典序达到了这个目标 —— 而且字典序**比上游语义序更可复现**。
  真实顺序要等 P2-7 的真实样本到手才谈得上「对齐」。
- **对下游的影响**：**无**。P2-5 的 `classifyText` 按**规则优先级**判
  （额度先于策略），不靠 part 先后 —— 这正是修复轮 1 修 M-1 的原因。
- **状态**：todo（`walk` 的排序是 JSON key 字典序、不是上游语义序；**为什么可以留**：字典序比上游序更可复现，且 P2-5 的 `classifyText` 按**规则优先级**判、不靠 part 先后 ⇒ 对下游无影响；等 P2-7 的真实样本显示 part 顺序有语义再回来对齐）

---

---

## M40 · `safeErr` 不再实现 `net.Error` —— `Timeout()` / `Temporary()` 丢了

- **来源卡**：[P2-4](tasks/P2-4.md) scoped re-review 的「新问题」1
- **位置**：`internal/imgapi/assets.go` 的 `safeErr`
- **问题**：`safeErr` 只实现了 `Error()` 与 `Unwrap()`。
  原来的 `*url.Error` **实现了 `net.Error`**（`Timeout()` / `Temporary()`），
  包一层之后，`err.(net.Error)` 这种**类型断言**（不是 `errors.As`）会**失效**。
- **影响**：`errors.As(err, &netErr)` 仍然能取到内层的 `*url.Error`（因为 `Unwrap` 交回了它），
  所以 `errors.As` 路径**没坏**。坏的是**直接类型断言**那条路。
  当前仓内 `internal/imgapi` **没有**这种用法，也没有包外引用（复审已 grep 确认），**暂无实际影响**。
- **将来怎么修**：给 `safeErr` 加两个转发方法：
  ```go
  func (e *safeErr) Timeout() bool { var ne net.Error; return errors.As(e.err, &ne) && ne.Timeout() }
  func (e *safeErr) Temporary() bool { ... }
  ```
  —— 转发到内层，语义不变。
- **状态**：todo（`safeErr` 不实现 `net.Error` ⇒ 直接类型断言 `err.(net.Error)` 会失效（`errors.As` 路径没坏）；**为什么可以留**：仓内没有这种用法，也没有包外引用 ⇒ 暂无实际影响）

---

## M41 · `*url.Error` 分支把**外层 URL 整个丢掉** —— TLS/证书类失败时 host 可能不在文本里

- **来源卡**：[P2-4](tasks/P2-4.md) scoped re-review 的「新问题」2
- **位置**：`internal/imgapi/assets.go` 的 `transportErrText`
- **问题**：`errors.As(err, &ue)` 分支取的是 `ue.Op + " " + ue.Err.Error()` ——
  **外层 URL 被整个丢掉**。`dial tcp` / DNS 失败时 host 还在**内层**错误里，
  但 **TLS 握手 / 证书类失败时，内层错误未必带 host** ——
  于是「连的是哪个主机」这条诊断线索就没了。
- **为什么是 Minor**：修复轮 1 的 finding 要求「诊断信息必须留着」，
  而测试覆盖的是 `dial tcp` 形态（host 在内层），所以 **finding 要求的形态已达标**；
  这只是**比修复前少一截**的诊断信息（修复前整个 URL 都在）。
- **将来怎么修**：把**脱敏后的** host 也带上，例如
  `ue.Op + " " + redactURL(ue.URL) + ": " + ue.Err.Error()` ——
  **注意不能用未脱敏的 `ue.URL`**（那会把 `sig=` 带回来，正是本轮要修的东西）。
- **状态**：todo（`transportErrText` 的 `*url.Error` 分支把外层 URL 整个丢掉 ⇒ TLS/证书类失败时 host 可能不在文本里；**为什么可以留**：只影响诊断信息的完整度，不影响信息正确性）

---

## M42 · `urlInTextRe` 的匹配把 URL 后面的标点一并吞掉

- **来源卡**：[P2-4](tasks/P2-4.md) scoped re-review 的「新问题」3
- **位置**：`internal/imgapi/assets.go` 的 `urlInTextRe` + `ReplaceAllStringFunc`
- **问题**：正则 `[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+` 会把 URL 后面紧跟的
  `)` / `,` / `]` 一并吃进匹配，然后 `ReplaceAllStringFunc` 用整个重写 ——
  于是那个标点也**消失了**。
- **影响**：**只影响错误文本的美观**，不影响信息完整性（标点不是信息）。
- **将来怎么修**：正则改成排除结尾的标点：
  `[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]*[^\s"'<>.,;:!?)\]}]`
  —— 或者重写时把尾部标点找回来。
- **状态**：todo（`urlInTextRe` 的匹配把 URL 后面的 `)` / `,` / `]` 一并吞掉；**为什么可以留**：只影响错误文本的美观，不影响信息完整性）

---

## M43 · `read estuary` 的 `io.ReadAll` 错误未经 `safeTransportError` 处理

- **来源卡**：[P2-4](tasks/P2-4.md) scoped re-review 的范围外观察 4
- **位置**：`internal/imgapi/assets.go` 的 estuary 读取（`io.ReadAll(resp.Body)`）
- **问题**：这一处的错误**直接**进了错误文本，没走 `safeTransportError`。
  与 M37（`postJSON` 同样问题）同源 —— **「凡是把 transport 错误拼进文本的地方
  一律走 `safeTransportError`」这条规则目前只落实了一半。**
- **为什么是 Minor**：`io.ReadAll` 的错误是**读取 body 时**的错（连接被重置、超时），
  **不含 URL**，所以**没有实际泄漏**。纯粹是规则不统一。
- **将来怎么修**：跟 M37 一起改 —— 在 `internal/imgapi` 放一条包级注释说明这条规则，
  然后把剩下两处（`postJSON`、`io.ReadAll`）补齐。
- **状态**：fixed（commit ffd9e7d）—— estuary 的 `io.ReadAll` 错误已套上 `safeTransportError`（`getJSON` 的那一处一并统一）⇒ 与 M37 同源的两处都补齐，包级规则在包内完全落地。

---

---

# P2-5 任务评审产出的 Minor（M44 ~ M48）

> 来源：[P2-5](tasks/P2-5.md) 任务评审（subagent(ada27255e51086f27)）。
> M44 ~ M47 **搭车进了 P2-5 的修复轮 1**（同文件、改动小、堵的是真实缺口）——
> 挂在这里是为了**万一修复轮没覆盖到，它们不会静默消失**（账本 M10 记的就是这个教训）。

---

## M44 · `bearerSecretRe` 整条规则**零测试咬住**

- **来源卡**：[P2-5](tasks/P2-5.md) 任务评审的 Minor 1
- **位置**：`internal/imgapi/errors.go` 的 `bearerSecretRe`
- **问题**：评审实测 —— 把 `bearerSecretRe.ReplaceAllString` 那一行删掉，
  `go test ./internal/imgapi/ -count=1` **仍然全绿**。
  脱敏测试只覆盖 `token=` / JWT / 邮箱三种形态。
- **为什么当时重要**：这条规则是**唯一**能正确处理 `Bearer xxx` 的路径 ——
  而评审的 Important 1 正是它被前一条规则废掉了一半。
- **处置**：**P2-5 修复轮 1 的 Important 1 修完后**，补的 `Bearer` 断言会自然覆盖这条。
  修复轮 1 的变异自证里专门列了「删掉 `bearerSecretRe` → 必须变红」。
- **状态**：fixed（P2-5 修复轮 1，commit `3bdc055` —— 补了 `Bearer` 形态的断言；修复轮 1 的变异自证里专门列了「删掉 `bearerSecretRe` ⇒ 必须变红」，删掉那一行确实会变红）
  删掉 `bearerSecretRe` 那行会变红）

---

## M45 · 「违反」等规格词**在表里存不存在**没有任何断言

- **来源卡**：[P2-5](tasks/P2-5.md) 任务评审的 Minor 2
- **位置**：`internal/imgapi/errors_test.go` 的 `TestMarkers_ArePhrasesNotBareWords`
- **问题**：该测试只查「≤2 rune 且不在白名单」与一张笼统短语黑名单，
  **从不检查某个标记存在**。评审实测：把 `policyMarkers` 里的「违反」删掉 → **全包测试仍绿**。
- **失败场景**：真实文案「该请求违反了政策」（不含「内容政策」）→ 删表后 `classifyText` 返回 `nil`
  → `conversation.go` 不报错 → 请求**静默返回空结果**，而不是 400 语义。
- **处置**：**P2-5 修复轮 1** 要补一条**正向断言** ——
  规格 §3.4 点名的词（额度侧「图像生成请求上限」「用量上限」；
  策略侧「内容政策」「防护限制」「违反」）**必须在表里存在**。
- **状态**：fixed（P2-5 修复轮 1，commit `3bdc055` —— 补了「规格 §3.4 点名的词必须在表里」的**正向断言**（额度侧「图像生成请求上限」「用量上限」、策略侧「内容政策」「防护限制」「违反」）⇒ 删掉「违反」会变红）
  正向断言，删掉「违反」会变红）

---

## M46 · `redactSecrets` 的注释与实现对不上（散文会被误抹）

- **来源卡**：[P2-5](tasks/P2-5.md) 任务评审的 Minor 3
- **位置**：`internal/imgapi/errors.go` 的 `redactSecrets` 注释
- **问题**：注释写「散文里的「token: 建议重新登录」不会被误抹」——
  那个例子是**中文**，值字符集只吃 ASCII，所以中文例子恰好成立；
  但**英文散文照样被抹**：
  ```
  redactSecrets("token: please sign in again") == "token=*** sign in again"
  ```
  （`please` 正好 6 个字符，过 `{6,}` 门槛。）
- **取舍（协调方已定）**：**宁可丢一点诊断信息，也不能漏凭据** ——
  所以**改注释，不改 `{6,}` 门槛**（改门槛会放大 Important 1 的漏抹面）。
- **状态**：fixed（P2-5 修复轮 1，commit `3bdc055` —— 注释已改成实话：只保证**中文**散文不被误抹，英文散文里 `token: <字母>` 的标签值会被抹掉；门槛方向也澄清为**下调**；**补充（2026-12-04，X-6 修复轮 1 / 范围复评）**：F2 把这条取舍**扩到了 transport 路径**（`transportErrText` 末尾也过 `redactSecrets`）⇒ transport 错误文本里的 `invalid:` / `id=` / `key=` 这类**段尾命中关键词**的散文也会被改写成 `invalid=***` 之类 ⇒ 方向仍是卡片钉死的「宁可丢诊断信息」，但**将来调 `secretLabelPattern` 时要把 transport 路径一并考虑**）
  「只保证**中文**散文不被误抹；英文散文里 `token: <字母>` 的标签值会被抹掉」；
  门槛方向也澄清为**下调**（收紧漏抹面），与 M46 的取舍一致。相关取舍见 **M51**）

---

## M47 · `Error.Message` 的字段注释已过时

- **来源卡**：[P2-5](tasks/P2-5.md) 任务评审的 Minor 4
- **位置**：`internal/imgapi/errors.go` 的 `Error.Message` 字段注释
- **问题**：仍写「上游原文(已截断)」，现在实际是「**先脱敏再截断**」。
- **处置**：P2-5 修复轮 1 顺手改。
- **状态**：fixed（P2-5 修复轮 1，commit `3bdc055` —— 注释改成「**先脱敏，再截断**」，并补了「不是原文」的警示）
  并补了「不是原文」的警示）

---

## M48 · `classifyText` 的三个输入面前提**未实测** / 未实现

- **来源卡**：[P2-5](tasks/P2-5.md) 任务评审的「⚠️ 无法从 diff 判定的项」
- **三个前提**：

  1. **拒绝文案一定在 text part 里** —— `classifyText` 只在 `conversation.go:94`
     被调一次，喂的是 `res.Text`（SSE 的 text part 累加）。
     若上游把拒绝文案放在**非 text part** 的字段里，本卡的分类**看不见**。
     **上游形态未实测。**
  2. **`res.Text` 是跨事件无分隔符累加**（`conversation.go:83` 的 `res.Text += ev.Text`，
     P2-4 的产物，本卡未动）—— 它会**放大**关键词表的假相邻风险。
     这一点与 Important 3 修的「有资产就不分类」闸门**互补但不重叠**：
     闸门管的是「有资产时别判」，这条管的是「没资产时跨事件拼出来的文本可能假相邻」。
  3. **规格 §5.2「额度恢复时间第 3 档：都没有 → 保守冷却 6 小时」没实现** ——
     那是**账号池（P3）的职责**，不是 `internal/imgapi` 的。
     P2-5 在解析不出时长时**故意**把 `ResetAt` 留空（`errors.go:199`），
     谁来兜底（保守冷却 6 小时）**本卡看不到**。
- **为什么现在记**：这三条都是**跨卡的空白** —— 不记就会在上下文压缩后消失。
- **关联**：第 3 条对应 P3-10（额度用尽标记与恢复时间）与 P3-8（分级动作）；
  第 1、2 条要等 P2-7 的真实样本。
- **状态**：todo（三个前提：① 拒绝文案一定在 text part 里 —— **上游形态未实测** ⇒ 阻塞在 [P2-7](tasks/P2-7.md)；② `res.Text` 跨事件无分隔符累加 —— 已由 M24/M27 定口径（按规则优先级判，不靠先后）；③ 保守冷却 6 小时归 P3-8/P3-10 —— 那两张卡已交付）

---

## M49 · 中文重置文案「N 天**以后**重置」不解析（覆盖缺口，方向安全）

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 1（协调方裁定后的收紧）
- **位置**：`internal/imgapi/errors.go` 的 `resetAfterRe`
- **现状**：正则只允许「之后 / 后」两个连接词 ——
  `(\d+)\s*(天|周|小时|分钟|秒钟|秒)\s*(?:之后|后)?\s*重置`。
  「3 天**以后**重置」里的「以」不在允许集里 ⇒ **匹配不上** ⇒ `ResetAt` 留空。
- **为什么现在这样是对的**：「以内 / 内」被去掉是因为「3 小时内重置」的语义是
  「在 3 小时内」，解析成 3 小时是**偏短**的方向（号被提前拉起来再失败）。
  「以后」语义上**等于**「之后」，本可以放行，但**当前不放行**。
- **失败场景**：上游真给出「3 天以后重置」→ 解析不出 → `ResetAt` 空 →
  账号池走**保守冷却**兜底（规格 §5.2 第 3 档）⇒ **号多等一会儿**，不会提前拉起。
  **方向安全，只是少用了一点信息。**
- **处置**：等 P2-7 拿到**真实文案**样本后再决定要不要放行「以后」——
  现在放行是猜，猜错的方向是偏短。
- **状态**：todo（中文重置文案「N 天**以后**重置」不解析；**为什么可以留**：解析不出 ⇒ `ResetAt` 留空 ⇒ 账号池走**保守冷却**兜底 ⇒ **方向安全**（号多等一会儿，不会提前拉起）；等 P2-7 的真实文案再决定要不要放行「以后」）

---

## M50 · 英文重置文案「N days until it resets」不解析（方向安全）

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 1
- **位置**：`internal/imgapi/errors.go` 的 `resetAfterEnRe`
- **现状**：只认「**reset 在前、时长在后**」：
  `(?i)\bresets?\b[^.\n]{0,20}?\b(\d+)\s*(hours?|minutes?|days?|seconds?)`。
  反过来写的「3 days until it resets」**匹配不上** ⇒ `ResetAt` 留空。
- **为什么这样是对的**：「5 seconds before it resets」这类句子会把**请求耗时**
  当成重置时长 —— 又是**偏短**的方向。宁可解析不出来。
- **失败场景**：上游真给「3 days until it resets」→ `ResetAt` 空 → 保守冷却 ⇒ 多等。
- **处置**：同 M49，等 P2-7 的真实样本。
- **状态**：todo（英文重置文案「N days until it resets」不解析；**为什么可以留**：同 M49 —— 方向安全（宁可解析不出来）；等 P2-7 的真实样本）

---

## M51 · 脱敏规则会抹掉英文散文里的普通词（已知取舍，方向安全）

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 1
- **位置**：`internal/imgapi/errors.go` 的 `bearerSecretRe` / `labelledSecretRe`
- **现状**：值门槛从 `{6,}` 降到 `{1,}`（Important 1 要求「无论什么长度都不许剩」）；
  `bearerSecretRe` 现在也吃 `basic` / `digest` 两个 scheme。
  于是 `token: please sign in again` → `token=*** sign in again`，
  `basic authentication failed` → `basic *** authentication failed`。
- **取舍**：**宁可丢一点诊断信息，也不能漏凭据** —— 这是 P2-5 修复轮 1 的明确取舍，
  也是全局约束「错误信息里不回显凭据」的直接推论。
- **为什么不是缺陷**：抹掉的只是**诊断信息**，漏掉的会是**凭据**。
  两者不对等。
- **关联**：M46（同一取舍的另一面：注释与实现对不上，已在修复轮 1 改注释）。
- **状态**：**accepted**（理由：诊断信息 < 凭据安全；不修）

---

## M52 · 「有资产就不分类」闸门的两个残留盲区

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 1（实现者顾虑 ②，协调方裁定）
- **位置**：`internal/imgapi/conversation.go` 的 `Generate` 里的资产闸门
- **盲区 (a)**：上游**既出图又给拒绝文案** ⇒ 拒绝被当成正常结果放过去。
  理论上不会，但**上游形态未实测**（见 M48）。
- **盲区 (b)**：**无资产 + 正常正文含关键词** ⇒ 仍会误判。
  但「无资产」**本身就是失败**（本来就要报错），错的只是**分类标签**
  （可能标成 `ErrQuotaExhausted` 而不是别的），后果是**健康账号被标「额度耗尽」**
  ⇒ 规格 §4.1 要求这种号停小时~天 ⇒ **白扔一个健康号**。
- **为什么现在不修**：彻底修**必须知道真实文案形态**（额度用完到底长什么样）
  ⇒ 那是 P2-7 的活。现在的关键词表是**从规格 §3.4 的 magpie 观察抄来的半实测值**。
- **处置**：P2-7 拿到真实样本后回看这两条盲区；届时可能要按「文案强度」分级，
  而不只是「包含即命中」。
- **关联**：M48（第 1、2 条）、P2-7。
- **状态**：todo（「有资产就不分类」闸门的两个残留盲区（既出图又给拒绝文案 / 无资产 + 正常正文含关键词）；**为什么可以留**：彻底修**必须知道真实文案形态** ⇒ 阻塞在 [P2-7](tasks/P2-7.md)；现在的关键词表是从 spec §3.4 的 magpie 观察抄来的半实测值）

---

## M53 · `redactSecrets` 认不出 **JSON 形态**的错误体（上游最可能的形状）

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 2（协调方在派发后、实现者工作期间实测发现）
- **位置**：`internal/imgapi/errors.go` 的 `labelledSecretRe` / `cookieSecretRe`
- **问题**：协调方用**正则副本**（独立小程序，不动包内代码）实测 9 条用例 —— **漏 7 条**：

  | body | 结果 |
  |---|---|
  | `{"token":"sk-abcdef123456"}` | ❌ 泄漏 |
  | `{"access_token":"abc123def456"}` | ❌ 泄漏 |
  | `{"cookie":"sessionvalue123"}` | ❌ 泄漏 |
  | `{"password":"hunter2"}` | ❌ 泄漏 |
  | `{"set-cookie":"sid=abc123; path=/"}` | ❌ 泄漏 |
  | `{"secret":"shhh-9f8e7d"}` | ❌ 泄漏 |
  | `{"api_key":"AKIAIOSFODNN7EXAMPLE"}` | ❌ 泄漏 |
  | `{"error":"Authorization: Bearer s3cr3tvalue123"}` | ✅（靠 scheme 规则） |
  | `{"message":"contact user@example.com"}` | ✅（靠邮箱规则） |

- **两个根因**：
  1. **JSON 的闭引号**卡在标签与冒号之间 —— `\b(token)\b\s*[:=]` 匹配不上 `"token":`。
     （值那边的 `["']?` 只管「冒号**后**带引号」，**标签后**的闭引号没有容错。）
  2. **下划线前缀**让词边界失效 —— `access_token` 的 `token` 前面是 `_`（单词字符）⇒
     `\btoken\b` 压根匹配不到。`refresh_token` / `id_token` / `client_secret` 同理。
- **为什么重要**：上游 `/backend-api/*` 的错误体**最可能就是 JSON**，
  而 `httpError` 的 **5 处触发路径**（`assets.go:36` / `conversation.go:148` / `:218` /
  `quota.go:35` / `sentinel.go:49`+`:107`）收的**正是**这些 JSON。
  不修 ⇒ **修复轮 2「把 body 过一遍脱敏」的成果在真实威胁模型下基本不生效**。
  `access_token` 恰恰是上游最可能回显的东西 ⇒ 正面违反全局硬约束第 1 条。
- **取舍（协调方已定）**：扩表会多抹一点散文（「`"token":"please"`」→ `"token":"***"`）——
  沿用「**宁可丢一点诊断信息，也不能漏凭据**」。**不必再纠结**。
- **处置**：**P2-5 修复轮 2** 的追加条目
  （brief = `p2-5-fix2-addendum-json.md`）—— 改 `labelledSecretRe` 与 `cookieSecretRe`
  两条正则 + 扩标签集合 + 补断言 + 两处变异自证。
- **状态**：fixed（P2-5 修复轮 2，commit `321c03b` —— 标签后加 `["']?` 闭引号容错、`secretLabelPattern` 抽出两条正则共用并扩了标签集合与前缀组；协调方表格 9 条 + 另 19 条 JSON 形态**全部抹净**，变异「去掉闭引号容错」「去掉前缀组」各自变红）
  标签集合加 `(?:[a-z0-9]+[_\-])*` 前缀组、`secretLabelPattern` 抽成两条正则共用；
  scoped re-review 实测协调方表格 9 条 + 另 19 条 JSON 形态**全部抹净**，
  变异「去掉闭引号容错」「去掉前缀组」各自变红）

---

## M54 · `cookieSecretRe` 的前缀组**没有任何断言**（覆盖缺口）

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 2 的 scoped re-review（新破坏 1）
- **位置**：`internal/imgapi/errors.go` 的 `cookieSecretRe`
  （前缀组 `(?:[a-z0-9]+[_\-])*`）
- **问题**：变异 —— 去掉这个前缀组 ⇒ **全包测试仍绿**。
  此时 `{"session_cookie":"abc123def456"}` 会**漏**
  （`cookie` 前面是 `_`＝单词字符 ⇒ `\bcookie\b` 无词边界）。
  **当前实现是对的**（前缀组在，所以认得出来），但**没有任何用例守着它**。
- **为什么重要**：这与 F4/M44（`bearerSecretRe` 零覆盖）、F5/M45（「违反」零覆盖）
  是**同一类**覆盖缺口 —— 上一次就是靠这种缺口漏掉的。
- **处置**：**P2-5 修复轮 3** 补一条 `{"session_cookie":"..."}` 断言。
- **状态**：fixed（P2-5 修复轮 3，commit `e6746c4` —— 补了 `{"session_cookie":"..."}` 的断言；协调方**亲自做的变异**（去掉 `cookieSecretRe` 的前缀组）确认会变红）
  协调方**亲自做的变异**（去掉 `cookieSecretRe` 的前缀组）确认会变红）

---

## M55 · 「`raw` 不得被脱敏」这个不变量**没有测试守住**（★ 静默失效陷阱）

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 2 的 scoped re-review（新破坏 2）
- **位置**：`internal/imgapi/errors.go` 的 `httpError`（`errors.go:104`）
  与 `internal/imgapi/retry.go` 的 `parseRetryAfterBody`（`retry.go:66-75`）
- **问题**：变异 —— 把 `retryAfter(header, raw)` 改成
  `retryAfter(header, []byte(redactSecrets(string(raw))))` ⇒ **全包测试仍绿**。
  **而这个变异的真实后果不是理论上的**：

  ```
  raw   = {"token":"sk-abcdef123456","retry_after":30}
  脱敏后 = {"token=***,"retry_after":30}      ← 不再是合法 JSON
  json.Unmarshal 报 "invalid character ',' after object key"
  ⇒ parseRetryAfterBody 返回 0
  ⇒ RetryAfter 从 30s 静默变成 0s
  ```

  **现有用例看不见它**，因为那条用例的 body 是
  `{"detail":"authorization: Bearer ...","retry_after":30}` ——
  脱敏发生在**字符串值内部**，JSON 仍然合法。
  凭据在**顶层字段**时才会把 JSON 结构弄坏。
- **为什么这是本轮最该修的一条**：整个项目的**账号轮换机制**就建立在
  「429 的冷却时长能被解析出来」之上。冷却时长**静默变成 0** 意味着
  **额度耗尽的号 0 秒后又被拉起来** —— 正是卡片「坑」段点名的最坏误判，
  而且**没有任何错误信号**。
  当前实现是**对的**（`raw` 没被动），但**这个不变量没人守** ——
  将来任何一次「顺手把 raw 也脱敏一下」的改动都会**静默**踩中。
- **处置**：**P2-5 修复轮 3** 补一条用例：
  凭据在**顶层字段**的 body + `retry_after` 字段 ⇒ 断言 `RetryAfter == 30s`
  **且**凭据不在 `Message` 里。（这条用例会让上面那个变异变红。）
- **状态**：fixed（P2-5 修复轮 3，commit `e6746c4` —— 补了 `TestHTTPError_RetryAfterNotAffectedByRedaction`（凭据在**顶层字段**的 body + `retry_after` 字段 ⇒ 断言 `RetryAfter == 30s` 且凭据不在 `Message` 里），并加强了 `httpError` 的注释）
  协调方**亲自做了那个核心变异**（`retryAfter(header, raw)` →
  `retryAfter(header, []byte(redactSecrets(string(raw))))`），
  `TestHTTPError_RetryAfterNotAffectedByRedaction` **变红**
  （`RetryAfter=0s,想要 30s(脱敏后的 body 不是合法 JSON,解析会失败)`）。
  `httpError` 的注释也已加强，写明了「脱敏只能发生在要塞进 `Message` 的那一刻」。
  **残留**：这条用例证明的是「**脱敏不破坏 JSON 解析**」，
  **不是**「上游真的会给这样的 body」⇒ 另记 **M59**。

---

## M56 · 脱敏值的字符集里 `/` `+` `=` **无断言**（覆盖缺口）

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 2 的 scoped re-review（新破坏 3）
- **位置**：`internal/imgapi/errors.go` 的 `labelledSecretRe` / `cookieSecretRe`
  的值字符集 `[A-Za-z0-9._\-+/=~]`
- **问题**：变异 —— 从值字符集里去掉 `/` `+` `=` ⇒ **全包测试仍绿**。
  此时 `token: ab/cd+ef=` 只抹掉 `ab`，**`/cd+ef=` 残留** ——
  而 **base64 凭据含 `/` 和 `+` 是常态**（标准 base64 的 `+/`，base64url 的 `-_`）。
- **处置**：**P2-5 修复轮 3** 补一条含 `/` `+` `=` 的 base64 形态值级断言。
- **状态**：fixed（P2-5 修复轮 3，commit `e6746c4` —— 补了含 `/` `+` `=` 的 base64 形态值级断言；实现者的变异自证「从值字符集去掉 `/` `+` `=`」确认变红）
  实现者的变异自证「从值字符集去掉 `/` `+` `=`」确认变红

---

## M57 · `sig=` / `signature` **不在标签集里**，仍会进错误文本

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 2 的 scoped re-review（新破坏 4）
- **位置**：`internal/imgapi/errors.go` 的 `secretLabelPattern`
- **问题**：实测 —— `sig=ABCDEF123456` 原样留在输出里；
  `{"sig":"abc123def"}` 原样；URL 里的
  `https://x/estuary/content?id=file_x&sig=ABCDEF123456` ——
  `id` 被抹了（进了标签集）、**`sig` 没有**（**不对称**）。
- **为什么该管**：
  - 修复轮 2 的 brief 自己的失败场景里点名过「或带 `sig=` 签名参数」；
  - `internal/imgapi/assets.go:59-61` 自己把 estuary 的 sig 称作
    「**等同资产级 bearer capability**」——
    **按项目自己的描述，它就是凭据**。
- **为什么只记 Minor**：它**不违反**全局硬约束第 1 条**列举**的三类
  （token / cookie / 邮箱）；而且 estuary 那一跳的 sig 由 `safeTransportError`
  兜住（那是 P2-4 的成果，**不在本 diff 内**）。
  漏的是 `httpError` 这条路径。
- **处置**：**P2-5 修复轮 3** 把 `sig` / `signature` 加进标签集
  （扩表会多抹一点 —— 沿用已定的取舍）。
- **关联**：M38（`redactURL` 保留 host/path，资产 id 仍在 —— **accepted**）。
- **状态**：fixed（P2-5 修复轮 3，commit `e6746c4` —— `sig` / `signature` 已进 `secretLabelPattern`；变异「去掉 `sig`」确认 `TestHTTPError_RedactsSignatureLabels` 三条全红；**残留**：扩表让 estuary URL 同时丢掉 `id` 与 `sig` ⇒ 与 M38 一起留给最终整枝评审）
  `sig` / `signature` 已进 `secretLabelPattern`；
  协调方**亲自做的变异**（去掉 `sig`）确认 `TestHTTPError_RedactsSignatureLabels`
  三条全红（含 estuary URL 那条：`id=***&sig=ABCDEF123456`）。
  **反向也验了**：`design` / `signal` / `signature_of` **未被误当成标签**（词边界生效）。
  **残留**：扩表让 estuary URL 同时丢掉 `id` 与 `sig` 两个信息 ⇒
  与 M38 一起留给最终整枝评审

---

## M58 · 「**认不出标签的裸 opaque token**」这条边界**没有单独入账**

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 2 —— 实现者顾虑 ②，协调方裁定接受
- **问题**：`redactSecrets` 是**形态匹配**、不是语义识别。
  上游若回显一个**不带任何标签**的裸 token（如 `eyJ...` 之外的任意不透明串），
  **认不出来** ⇒ 会进错误文本。
  全局硬约束第 1 条说「上游返回的 token / cookie / 邮箱**一律**不进错误文本」——
  「一律」比形态匹配更宽。
- **为什么当时没单独记**：M53 只覆盖了「JSON 形态」这一种漏法。
  这是**另一种**漏法。
- **彻底解法**：M23 里那条「按错误码归一化、只留可判定的信号」的大改 ——
  它**不依赖实测**，依赖的是「上游 4xx body 的形状」，
  而形状**确实**要等 P2-7 实测才能定归一化成什么样。
- **处置**：等 P2-7 拿到真实样本后回看；在此之前**明确知道这条边界存在**
  （不要误以为「脱敏做完了就安全了」）。
- **状态**：todo（`redactSecrets` 是形态匹配、认不出**不带任何标签的裸 opaque token** ⇒ 全局硬约束说的「一律」比形态匹配更宽；**为什么可以留**：彻底解法是 M23 里「按错误码归一化」那套大改 ⇒ 与 M23 一起做，且它依赖上游 4xx body 形状（阻塞在 P2-7））

---

## M59 · 「429 的冷却时长能被解析出来」**依赖上游 body 的形状**，而形状未实测

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 3 —— 实现者顾虑 ①，协调方裁定成立
- **位置**：`internal/imgapi/errors.go` 的 `httpError`（`RetryAfter: retryAfter(header, raw)`）
  与 `internal/imgapi/retry.go` 的 `parseRetryAfterBody`（`retry.go:66-75`）
- **问题**：修复轮 3 的 M55 用例
  （`{"token":"sk-abcdef123456","retry_after":30}` ⇒ `RetryAfter == 30s`）
  是**回归夹具** —— 它证明的是「**脱敏不会破坏 JSON 解析**」，
  **不是**「上游真的会给这样的 body」。
  上游真实 429 body 如果：
  - **不是合法 JSON**（比如纯文本、或 HTML 错误页）⇒ `json.Unmarshal` 失败 ⇒ `RetryAfter == 0`；
  - **`retry_after` 不在顶层**（比如嵌在 `{"error":{"retry_after":30}}` 里）⇒ 同样解析不到；
  - 用的是**别的字段名**（`retryAfter` / `backoff` / `wait` …）⇒ 同样解析不到；
  ⇒ **`RetryAfter` 一律是 0**，而且**不报错、不降级**。
- **为什么重要**：**整个项目的账号轮换机制**都建立在「429 的冷却时长能被解析出来」之上。
  `RetryAfter == 0` ⇒ **额度耗尽的号 0 秒后又被拉起来** ——
  正是卡片「坑」段点名的最坏误判。
  **在 P2-7 实测之前，429 的冷却时长不能当可靠信号。**
- **现在的兜底在哪**：`retryAfter(header, raw)` **先看响应头**
  （`Retry-After` 头，`retry.go` 的 `parseRetryAfterHeader` 支持 delta-seconds 与 HTTP-date），
  body 只是**补充**。所以只要上游肯发 `Retry-After` 头，冷却时长就有着落 ——
  **头是比 body 可靠得多的来源**，这一点要写进 P3 的规格。
- **处置**：
  1. **P2-7 实测**时专门抓 429 的**完整响应头与 body 样本**
     （含 `Retry-After` 头有没有、body 是不是 JSON、时长字段叫什么、在不在顶层）；
  2. P3 账号池的规格要写明「**冷却时长的来源优先级**：响应头 > body；
     两者都解析不到时用**保守兜底**（不要用 0 = 立刻重试）」；
  3. `retryAfterFields`（`retry.go` 里那张字段名表）可能要按实测结果扩充 ——
     **现在它是猜的**。
- **关联**：P2-7、P3-8（分级动作）、P3-10（额度用尽标记与恢复时间）。
- **状态**：todo（「429 的冷却时长能被解析出来」依赖上游 body 的形状，而形状未实测 ⇒ `RetryAfter == 0` 时额度耗尽的号 0 秒后又被拉起来；**为什么可以留**：响应头比 body 可靠得多（`retryAfter` 先看头），且这是 P2-7 的实测项；P3 的「冷却时长来源优先级：头 > body，两者都解析不到用保守兜底」这条约束已写进 P3-8/P3-10 的卡片）

---

## M60 · `httpError` 的注释「原始 body **必须是合法 JSON**」措辞误导

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 3 的 scoped re-review 第二轮（新破坏 1）
- **位置**：`internal/imgapi/errors.go` 的 `httpError` 注释（约 `:112`）
- **问题**：注释写「而且原始 body **必须是合法 JSON** —— `parseRetryAfterBody`
  靠 `json.Unmarshal` 解析它」。
  **字面读起来像是对 `raw` 的前置要求**；实际上 `raw` **常常不是 JSON**
  （上游返 HTML 错误页 / 纯文本），此时 `RetryAfter == 0` 是**合法结果**，不是缺陷。
  原意是「**只要 `raw` 是 JSON，它就必须保持是合法 JSON**」。
- **为什么记**：这正是本项目账本里反复出现的那一类 ——
  **留个误导性的注释给后人**（M8 / M38 / M47 都是同一族）。
  复审明确指出：措辞可能**误导后续维护者去给 `raw` 加 JSON 校验** ——
  而那会把「上游返 HTML」误判成 bug。
- **处置**：改成「**只要 `raw` 是 JSON，脱敏就不能破坏它**」这种表述
  （把「必须」改成「只要…就…」），**不要**加代码校验。
- **状态**：todo（`httpError` 的注释「原始 body **必须是合法 JSON**」字面读起来像对 `raw` 的前置要求，实际是「只要 raw 是 JSON，脱敏就不能破坏它」；**为什么可以留**：改动是一句话的措辞纠正，不许顺手加 JSON 校验）

---

## M61 · `signature_of` 这个**负向**形态没有断言钉住

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 3 的 scoped re-review 第二轮（新破坏 2）
- **位置**：`internal/imgapi/errors_test.go` 的负向用例（`:803-819`）
- **问题**：修复轮 3 的 brief 要求「确认 `design` / `signal` / `signature_of`
  这类含 `sig` 但不是 `sig` 的词**仍然不被当成标签**」，
  但测试只钉了 `design` / `signal` / `assigned` ——
  **没有钉 `signature_of`**。
- **好消息**：复审**另行实测**过 —— `signature_of=abc123456` 与
  `{"signature_of":"abc123456"}` **都不被脱敏**（`signature` 后接 `_` ⇒ 尾 `\b` 不成立），
  即**要求的行为是成立的**，只是**没有断言把它钉住**。
- **附注**：`design` 那个用例其实**不含 `sig` 子串**（d-e-s-i-g-n），
  是 brief 里的**伪负例**；真正覆盖 `sig` 词边界的是 `signal` / `assigned`。
- **处置**：补一条 `signature_of` 的负向断言。
- **状态**：todo（`signature_of` 这个**负向**形态（不该被当成标签）没有断言钉住；**为什么可以留**：复审另行实测过行为是成立的 ⇒ 只是缺一条断言）

---

## M62 · 关键词**必须落在标签的最后一段**，且与前词粘连时认不出

- **来源卡**：[P2-5](tasks/P2-5.md) 修复轮 3 的 scoped re-review 第二轮（范围外观察）
- **位置**：`internal/imgapi/errors.go` 的 `secretLabelPattern`
- **问题**：关键词只认作标签的**最后一段**（前缀组在关键词**之前**）。实测：

  | 形态 | 结果 |
  |---|---|
  | `my_sig=abc` | ✅ 脱敏 |
  | `sig_value=abc` | ❌ **不脱敏** |
  | `token_value=abc` | ❌ **不脱敏** |
  | `password_hash=abc` | ❌ **不脱敏** |
  | `mysig=abc` | ❌ **不脱敏**（与前词**粘连**，无分隔符） |
  | `xsignature=abc` | ❌ **不脱敏** |

  **每加一个关键词，这张不对称面就大一分。**
- **为什么记**：这是 `secretLabelPattern` 的**既有形状**（不在修复轮 3 的 diff 里），
  但**扩表把它放大了** —— 标签表现在有 **11 个关键词**。
  `password_hash` / `token_value` 这类形态在真实 JSON 里**并不罕见**。
- **取舍背景**：扩表本身是**已定的取舍**（「宁可丢诊断信息，也不能漏凭据」），
  方向对（多抹比漏好）。但**漏**的这些形态方向是**不安全**的 ——
  与已定取舍相悖，属于**设计缺口**而不是取舍。
- **可能的修法**（留给最终整枝评审 triage，不在这里定）：
  - 允许关键词出现在标签的**任意一段**（`password_hash` 的 `password` 在**前**）；
  - 或把「后缀型」关键词（`_value` / `_hash` / `_id` / `_secret`）也纳入；
  - 或改成「先按分隔符切词，再看**任一段**是否命中关键词」。
- **状态**：fixed（commit ffd9e7d）—— `secretLabelPattern` 改成「标签按分隔符切词、**任一段以关键词结尾**」⇒ `password_hash` / `token_value` / `sig_value`（后缀型）与 `mysig` / `xsignature`（粘连型）都认得出；同时把 cookie 规则排到带标签规则**前面**（否则带标签的 `***` 会把 cookie 的整串值截断、后半截留在错误文本里）。

---

---
## M63 · `.gitignore` 删掉 `/cmd/imgprobe/` 后，将来重建探针目录会被误提交

- **来源卡**：[P2-6](tasks/P2-6.md) 任务评审
- **位置**：`.gitignore`（原第 16 行 `/cmd/imgprobe/` 规则，2026-12-01 由 P2-6 删除）
- **问题**：那条规则不只是「防误提交」，它还是**探针目录的隔离带**。
  探针被 gitignore 之后，`cmd/imgprobe/` 里的代码**从来不在 git 里**，
  协调方删的是**主仓库的工作区副本**。删掉规则之后，
  将来若有人重建 `cmd/imgprobe/`（调试时很常见），它会**直接出现在 git status 里**，
  而探针里通常有真实的请求形状与调试逻辑。
- **为什么接受**：卡片明写「留着无害，但会误导 —— 已经没有这个目录了」，
  协调方按卡片执行。**取舍方向对**：一条指向不存在目录的规则，
  会让人以为「这里有个东西被藏着」，比「重建后要自己记得别提交」更误导。
- **替代的兜底**（不归本卡管，留给最终整枝评审 triage）：
  - 在 `CLAUDE.md` / `docs/orchestration/README.md` 的硬护栏里写明
    「临时探针目录一律用 `git status` 自查，不靠 .gitignore 兜底」；
  - 或保留一条更宽的规则（如 `/cmd/*probe*/`）覆盖将来可能出现的探针目录。
- **状态**：accepted（卡片已决定；风险是「重建探针被误提交」，实际发生概率低）

---

---
## M64 · `filepath.Base` 之后仍可能撞上 Windows 保留名（`CON`/`NUL`/`PRN`…）

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 1（实施者顾虑 4）
- **位置**：`cmd/regtest/image.go` 的 `writeImageFiles`
- **问题**：`filepath.Base` 挡住了目录穿越，但**保留设备名挡不住** ——
  上游若返回 `CON` / `NUL` / `AUX` / `COM1`（或它们的多点/小写变体），
  Windows 上 `os.WriteFile` **返回 nil**，但数据**写进了设备** ——
  **目录里一个文件都没有，图静默丢失**（复审与协调方各自用 `os.ReadDir` 列目录实测确认）。
  ⚠️ 验证时**不能只看 `os.WriteFile` 的 err，也不能只看 `os.Stat`** ——
  **对设备名 `os.Stat` 也返回成功**（stat 的是设备，不是磁盘上的文件）。
  **只有列目录能看出真相。**
  （协调方第一次就是用 `os.Stat` 判断的，得出了「写成了真文件、没问题」的**错误结论**，
  差点让两条真 bug 被当成「不需要修」。）
- **为什么记**：属**上游给名的极端情况**（真实上游返回的是 `image_*.png` 这类），
  概率极低；但后果与 F1 同级，所以不忽略。
- **可能的修法**（留给最终整枝评审 triage）：
  - 在 `writeImageFiles` 里对 base 名做一遍保留名检查，命中就退回 `image_%d.png`；
  - 或统一「文件名只允许 `[A-Za-z0-9._-]`」，其余字符替换掉。
- **状态**：fixed（P2-6 修复轮 3，commit `08f9972` —— Windows 保留名的大小写 + 多点名 + 「列目录」断言全部落地）
  协调方独立变异验证三条均变红（含决定性的 A/B：把设备名识别关掉后，
  **只有列目录断言报错**，名字断言是通过的）。剩余的**长度上限**是另一条，见 M71

---

## M65 · 共享切片的互斥保护未经竞态检测器验证（本机无 gcc，`-race` 跑不起来）

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 1（实施者顾虑 5）
- **位置**：`cmd/regtest/image_test.go` 的 `TestRunImage_EndToEndOffline`
  （假服务器 handler 往共享切片 `seen` 里 append，用 `sync.Mutex` 包着）
- **问题**：`-race` 需要 cgo + gcc，**本机没有 gcc**，所以
  `go test -race ./...` 跑不起来 ⇒ 那把 `sync.Mutex` 有没有被正确用上，
  **没有任何工具验证过**。
- **为什么记**：这是**测试代码**里的问题，不是生产代码 ——
  生产路径 `cmd/regtest/image.go` 里没有共享可变状态。
  但「用 `-race` 跑一遍」是本项目该做而没做的事（构建环境缺 gcc）。
- **可能的修法**（留给最终整枝评审 triage）：
  - 在有 gcc 的机器/CI 上跑一次 `go test -race ./...`；
  - 或把那个共享切片换成 `httptest` 的请求记录器（`httptest.Server` 自带 `ConnState`）
    / 干脆用 `sync.Map`。
- **状态**：todo（`cmd/regtest/image_test.go` 里共享切片的互斥保护未经竞态检测器验证（本机无 gcc，`-race` 跑不起来）；**为什么可以留**：只在**测试代码**里，生产路径 `cmd/regtest/image.go` 没有共享可变状态 ⇒ 在有 gcc 的机器/CI 上跑一次即可）

---

---
## M66 · `-image -json` 的 JSON 形状与 `-refresh-token -json` 不一致

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 1 的 scoped re-review（N7）
- **位置**：`cmd/regtest/image.go` 的 `emitRefreshedTokens` → `emitTokens(o, &resp.TokenResponse)`
  对比 `cmd/regtest/main.go` 的 `refreshTokens` → `json.MarshalIndent(resp, ...)`（整个 `RefreshResponse`）
- **问题**：`-refresh-token -json` 的 stdout 含 `earliest_refresh_at`
  （服务端说的「最早能再刷的时刻」），而 `-image -json` 只有 `TokenResponse` 的三个 token
  ⇒ **这条信息在 `-image` 路径上丢了**。
- **为什么记**：修复轮的 brief 明确指定用 `emitTokens`，实现**按 brief 做对了**；
  这是 brief 的取舍，不是实现的缺陷。而 `earliest_refresh_at` 对「什么时候能再刷」有参考价值。
- **可能的修法**（留给最终整枝评审 triage）：
  `-image` 也用 `json.MarshalIndent(resp, ...)` 打整个 `RefreshResponse`，
  非 `-json` 时仍走 `printTokensTo`（三个 token）。
- **状态**：todo（`-image -json` 的 JSON 形状与 `-refresh-token -json` 不一致 ⇒ `earliest_refresh_at` 在 `-image` 路径上丢了；**为什么可以留**：是 brief 的取舍不是实现缺陷，改法是 `-image` 也打整个 `RefreshResponse`）

---

## M67 · `-image` 时 `-email` 与 refresh token 之间没有绑定校验

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 1 的 scoped re-review（N8）
- **位置**：`cmd/regtest/image.go` 的 `runImage`（`-email` 只用于派生粘性身份）
- **问题**：`regtest -image -email a@b.com -refresh-token <另一个号的 rt>` 时，
  粘性网关的身份按 `a@b.com` 派生（出口 A），token 却是另一个号的（该号注册时在出口 B）
  ⇒ **出口与号不匹配**，正是「一号一出口」要防的事。
- **为什么记**：CLI 侧**没有账号表**，做不到真校验 ——
  「这个 rt 属于哪个邮箱 / 哪个 device-id / 哪个出口」要到 P3 的账号表里才查得到。
  现在的 notice 只说「`-email` 只用于派生粘性身份」，**没说派生出来是什么**。
- **可能的修法**（留给最终整枝评审 triage）：
  - stderr 打出**派生出来的身份串**（`proxy` 包已有 `Identity()` 方法），让人能肉眼核对；
  - P3 之后由账号表做真校验（rt → device-id → 指纹模板 → 出口）。
- **状态**：todo（`-image` 时 `-email` 与 refresh token 之间没有绑定校验 ⇒ 粘性网关的身份按 `-email` 派生、token 却是另一个号的；**为什么可以留**：CLI 侧没有账号表，做不到真校验 ⇒ 真正的解法是 P3 之后的账号表（rt → device-id → 指纹模板 → 出口））

---

## M68 · `Config.BaseURL` 是导出字段，将来接到 env/flag 上就是一个「base URL 覆盖」后门

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 1 的 scoped re-review（N9）
- **位置**：`internal/imgapi/imgapi.go` 的 `Config.BaseURL`、`internal/auth/auth.go` 的 `Config.BaseURL`
- **问题**：任何调用方都能把一个**带着 Bearer token** 的客户端指向任意主机
  ⇒ 凭据会发给那个主机。**当前不构成风险**：两个字段只被
  `cmd/regtest` 的**未导出** `options.authBaseURL` / `imgBaseURL` 设过，
  而这两个字段**没有注册 flag、也不能从配置文件设入**
  （`config.go` 把配置行变成 `-key=value`，未注册的 flag 名会直接报错）。
  `internal/mailbox` 已有同样的先例。
- **为什么记**：风险**只在将来有人把它接到 env/flag 上**时才会变成真的 ——
  而那时不会有任何测试拦住它。
- **可能的修法**（留给最终整枝评审 triage）：
  给这两个字段加一条注释，明确「**测试专用，不得接到 env/flag**」；
  或在 `internal/imgapi` / `internal/auth` 里加一道校验：
  `BaseURL` 非空且 scheme 不是 `http` 时报错（生产路径只允许 https）。
- **状态**：todo（`Config.BaseURL` 是导出字段，将来接到 env/flag 上就是一个「base URL 覆盖」后门；**为什么可以留**：当前两个字段只被 `cmd/regtest` 的**未导出**字段设过，既没有注册 flag、也不能从配置文件设入 ⇒ 风险只在将来才变成真的）

---

---
## M69 · 重名去重只管「本批」，两次独立跑同一个 `-out` 目录仍会盖掉上次的同名文件

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 2（实施者顾虑 3）
- **位置**：`cmd/regtest/image.go` 的 `uniqueImageName(name, taken)` —— `taken` 是**每次调用新建**的 map
- **问题**：`regtest -image ... -out ./out` 跑两次，第二次的图会盖掉第一次的同名文件
  （路径照样打印，磁盘上只剩第二张）。
- **为什么接受**：查磁盘上已有的文件会把「上次跑的结果」也算进来，
  行为**不可预期**（同一个 `-out` 目录跑两次，第二次的文件名依赖第一次留下了什么），
  且会与「重置输出目录」的习惯冲突。brief 明确要求「只管本批内部的重名」。
- **可能的修法**（留给最终整枝评审 triage）：
  - 给 `-out` 加一个「目录非空就拒绝」的开关（要用户自己清空）；
  - 或把「本批已用」的状态**写进一个 sidecar 文件**，跨进程去重
    —— 但那就需要状态文件路径、清理策略，复杂度上一个台阶。
- **状态**：todo（重名去重只管「本批」，两次独立跑同一个 `-out` 目录仍会盖掉上次的同名文件；**为什么可以留**：跨进程去重需要 sidecar 状态文件（路径、清理策略）⇒ 复杂度上一个台阶）

---

---
## M70 · `-image` 的身份模板含 `{email}` 却没给 `-email` 时被拒 —— 误伤 `{account}-{email}` 这类模板

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 2 的 scoped re-review（M1）
- **位置**：`cmd/regtest/main.go` 的 `validate()` 里那条「模板用了 `{email}` 但没给 `-email`」的检查
- **问题**：模板写成 `{account}-{email}`、只给 `-proxy-account` 不给 `-email` 时会被拒，
  但**运行期其实能正常渲染**成 `acct-1-`（非空，且身份仍按号绑定）——
  这一条比前两条（F3 的账号/邮箱必填）**更严**，属于误伤。
- **为什么记账而不是修**：修复轮 2 的复审建议**保持现状**（语义更直白：
  「用了 `{email}` 就要给 `-email`」），协调方同意 ——
  宁可多问一句，也不要渲染出一个含空段的奇怪身份。
- **可能的修法**（留给最终整枝评审 triage）：
  把条件改成「模板含 `{email}` 且**不含** `{account}` 时才要求 `-email`」。
- **状态**：accepted（口径已写进卡片：**用了 `{email}` 就要给 `-email`**）

---

## M71 · 净化后的文件名没有长度上限

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 2 的 scoped re-review（M4）
- **位置**：`cmd/regtest/image.go` 的 `sanitizeImageName`
- **问题**：Windows 的 `MAX_PATH`（260）与 ext4 的单文件名上限（255 字节）仍可能让写盘失败，
  而失败形态还是老的：**图已生成、额度已花，报错像「生图失败」**。
- **为什么记**：修复轮 2 的 brief 明确**不许洗长名**（上游给什么名字就用什么），
  所以这不是实现跑偏，是**已知边界**。可以在**写盘失败时**把「名字问题」与「磁盘问题」分开提示，
  那比事后读错误码更省事。
- **状态**：todo（净化后的文件名没有长度上限 ⇒ Windows `MAX_PATH` / ext4 单文件名上限仍可能让写盘失败；**为什么可以留**：修复轮 2 的 brief 明确不许洗长名 ⇒ 是**已知边界**，可在写盘失败时把「名字问题」与「磁盘问题」分开提示）

---

## M72 · 以点开头的名字（`.png`）在重名去重后变成 `_2.png`

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 2 的 scoped re-review（M5）
- **位置**：`cmd/regtest/image.go` 的 `uniqueImageName`
- **问题**：`filepath.Ext(".png")` 返回 `".png"` ⇒ base 被削成空串 ⇒
  重名时产出 `_2.png`（而不是 `.png_2`）。**无害**，只是有点怪。
- **状态**：accepted（`filepath.Ext(".png")` 返回 `".png"` ⇒ base 被削成空串，重名时产出 `_2.png`（而不是 `.png_2`）—— **无害**，只是有点怪；上游不会给这种名字）

---

## M73 · `-image` + `-proxy`（把粘性网关当普通代理给）时，「一号一出口」同样能被绕开

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 2 的 scoped re-review（M6）
- **位置**：`cmd/regtest/main.go` 的 `validate()` —— 只对 `-proxy-sticky` 做了身份检查
- **问题**：`-proxy http://user:pass@gateway:port` 这种写法，
  身份来自 URL 里的固定 userinfo ⇒ **所有账号共用同一个出口**，
  与「一号一出口」相反 —— 而 `validate()` 只管 `-proxy-sticky`，管不到它。
- **为什么记**：**CLI 侧无法区分「粘性网关」与「固定代理」** ——
  两者都是 `-proxy`，区别只在 URL 的形状。真正的解法是
  P3 之后由账号表记录「这个号的出口 URL」并核对，
  而不是靠 CLI 在参数层面猜。
- **状态**：todo（`-image` + `-proxy`（把粘性网关当普通代理给）时「一号一出口」同样能被绕开；**为什么可以留**：CLI 侧无法区分「粘性网关」与「固定代理」⇒ 真正的解法是 P3 之后的账号表记录并核对出口 URL，与 M67 一起看）

---

## M74 · 直连提示是固定文案，分不清「本来就没配代理」与「配置文件丢了导致没代理」

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 2 的 scoped re-review（M7）
- **位置**：`cmd/regtest/image.go` 的 `runImage` else 分支
- **问题**：提示固定是「没有指定代理,本次直连 —— 确认这个号注册时是不是也走的直连」，
  但**看不出**是「用户本来就没配代理」还是「配置文件里的代理项没读到」。
  后一种情况才是真问题。
- **可能的修法**：提示改成「没有指定代理（-proxy / -proxy-sticky 都没给），本次直连」——
  让操作者能一眼看出是**参数没给**还是**配置没读到**。
- **状态**：todo（直连提示是固定文案，分不清「本来就没配代理」与「配置文件丢了导致没代理」；**为什么可以留**：改一句文案即可，是打磨项）

---

---

## M75 · 设备名相关的用例依赖 Windows —— 在 Linux CI 上只能守到「名字判定」那一半

- **来源卡**：[P2-6](tasks/P2-6.md) 修复轮 3 的实施者顾虑 1
- **位置**：`cmd/regtest/image_test.go` 的 `TestWriteImageFiles_SanitizesBadNames`
- **问题**：Windows 保留设备名（`CON`/`NUL`/`COM1`…）**静默丢图**是 **Windows 行为**；
  Linux 上 `CON` 就是个普通文件名、**真的会落盘** ⇒
  同一批用例在 Linux CI 上**天然通过**（落盘断言恒成立），
  **只剩「名字判定」那一半在起作用**。
- **为什么记**：不是代码缺陷，是**测试的跨平台语义差异**。
  现在 `go test ./...` 全绿不代表在 Linux 上也验过「静默丢图」——
  那件事**在 Linux 上根本不会发生**。
- **可能的修法**（留给最终整枝评审 triage）：
  ① 把「设备名判定」抽成一个**平台无关的纯函数**单测（输入名字 ⇒ 期望是否保留名），
  这样跨平台都守得住判定；② 或者把该测试包固定在 Windows 上跑（运营约定）。
- **状态**：todo（设备名用例依赖 Windows —— Linux 上 `CON` 就是普通文件、真的会落盘 ⇒ 同一批用例在 Linux 上只剩「名字判定」那一半在起作用；**为什么可以留**：不是代码缺陷，是**测试的跨平台语义差异** ⇒ 可把「设备名判定」抽成平台无关的纯函数单测）

---

---

## M76 · `captureStdout`/`captureStderr` 里「先关管道、后恢复 stdout」的短窗口

- **来源卡**：[P2-6](tasks/P2-6.md) scoped re-review 3 的 Minor 1
- **位置**：`cmd/regtest/image_test.go` 的 `captureStdout` / `captureStderr`
- **问题**：显式的那次 `_ = w.Close()` 发生在 `os.Stdout = orig` **之前**
  ⇒ 存在一个「`os.Stdout` 指向已关闭的管道」的短窗口
  （改前是「先恢复再关闭」，没有这个窗口）。窗口内任何并发写 stdout 会被**静默丢弃**
  （`fmt.Fprintln` 的错误被忽略）。
- **可能的修法**：在显式 Close **之前**先 `os.Stdout = orig`（`defer` 里再兜一次，幂等）。
- **为什么记账**：只在**测试**里出现，且需要并发写 stdout 才会命中；本轮不改。
- **状态**：todo（`cmd/regtest/image_test.go` 的 `captureStdout`/`captureStderr` 里「先关管道、后恢复 stdout」的短窗口；**为什么可以留**：只在**测试**里出现，且需要并发写 stdout 才会命中）

---

## M77 · `captureStdout`/`captureStderr` 在 panic 路径下不关读端（fd 泄漏）

- **来源卡**：[P2-6](tasks/P2-6.md) scoped re-review 3 的 Minor 2
- **位置**：`cmd/regtest/image_test.go` 的 `captureStdout` / `captureStderr`
- **问题**：`fn` panic 时读端 `r` 不会关闭（fd 泄漏）。
  goroutine 本身**不泄漏**（`done` 是 cap=1 的缓冲 channel，发送不会阻塞）。
- **为什么记账**：原有问题，本轮只把 stdout/stderr 的恢复挪进 `defer`。
  panic 路径本来就带着整个测试进程一起崩，fd 泄漏在那条路径上无害。
- **状态**：todo（`captureStdout`/`captureStderr` 在 panic 路径下不关读端（fd 泄漏）；**为什么可以留**：panic 本来就带着整个测试进程一起崩 ⇒ 那条路径上无害；goroutine 本身不泄漏）

---

## M78 · Windows 保留名还剩 `CONIN$` / `CONOUT$` / `CLOCK$` 没挡

- **来源卡**：[P2-6](tasks/P2-6.md) scoped re-review 3 的 Minor 3
- **位置**：`cmd/regtest/image.go` 的 `isWindowsDeviceName`
- **问题**：Windows 除了 `CON`/`PRN`/`AUX`/`NUL`/`COM1-9`/`LPT1-9`，还有
  `CONIN$` / `CONOUT$` / `CLOCK$` 这类**带 `$` 的**保留名。
  复审实测：这三个现在 `device=false` ⇒ **与 M64 同族的漏网**。
- **为什么记账**：上游文件名一般不会撞这三个；且 `$` 结尾的名字已经能被
  `sanitizeImageName` 的非法字符规则之外的路径挡住一部分风险（但没挡住）。
- **可能的修法**：在 `isWindowsDeviceName` 的 switch 里补这三个（含 `CONIN$`、`CONOUT$`）。
- **状态**：todo（`internal/...isWindowsDeviceName` 的 switch 里还缺 `CONIN$` / `CONOUT$` / `CLOCK$`；**为什么可以留**：与 M64 同族的漏网（M64 的主体已修），补进 switch 即可 ⇒ 留到合入后一并处理）

---

## M79 · stdout「不含图片路径」的断言不再覆盖「只打印了基名」的情形

- **来源卡**：[P2-6](tasks/P2-6.md) scoped re-review 3 的 Minor 4
- **位置**：`cmd/regtest/image_test.go` 的 `TestRunImage_EndToEndOfflineJSON`
- **问题**：断言从「stdout 不含 `evil.png`」改成「stdout 不含 `o.outDir` 前缀」
  ⇒ 如果代码只打印了**基名**（没打印目录），这条断言**不会**报错。
- **为什么记账**：stdout 还必须是**合法 JSON**（`json.Unmarshal` 断言在同一测试里），
  基名混进 stdout 会让 JSON 解析**先**失败 ⇒ 实际强度可接受。
- **可能的修法**：再补一条 —— 断言 `outDir` 里任一文件的**基名**也不出现在 stdout。
- **状态**：todo（stdout「不含图片路径」的断言不再覆盖「只打印了基名」的情形；**为什么可以留**：stdout 还必须是合法 JSON（同测试里有 `json.Unmarshal` 断言）⇒ 基名混进去会让 JSON 解析**先**失败 ⇒ 实际强度可接受）
---

---

## M80 · `mapWriteError` 依赖驱动的扩展错误码，换驱动必须复验

- **来源卡**：[P3-1](tasks/P3-1.md) 实施者顾虑 6
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `mapWriteError`
- **问题**：modernc 驱动返回的 UNIQUE 冲突是**扩展错误码 2067**
  （`SQLITE_CONSTRAINT_UNIQUE` 是主码 19，2067 = 19 | (8<<8)），
  实现取**低 8 位**来判主码。
  ⇒ 这段逻辑**绑死在 modernc 的错误码编码方式上**。
  换成别的 SQLite 驱动（`mattn/go-sqlite3`、`ncruces/go-sqlite3`）
  或将来换 Postgres 时，**必须重新验证这段映射** ——
  否则「邮箱重复」会变成一个看不懂的原始驱动错误。
- **为什么记**：不修（现在是对的），但**换驱动时是必查项**。
  建议在 `mapWriteError` 的注释里写明「这段依赖驱动的错误码编码，换驱动要复验」。
- **状态**：todo（`internal/pool/sqlite` 的 `mapWriteError` 绑死 modernc 驱动的扩展错误码编码；**为什么可以留**：现在是对的（不修），但换驱动（`mattn/go-sqlite3` / Postgres）时**必须**重新验证这段映射）

---

## M81 · brief 的变异自证要求写错时，执行者交不出它要交的证据

- **来源卡**：[P3-1](tasks/P3-1.md) 实施者顾虑 1（**协调方的错**）
- **位置**：P3-1 brief 的 Step 7 与 Step 9
- **问题**：Step 7 要求候选 SELECT 带 `WHERE status='fresh'`；
  Step 9 要求「去掉 UPDATE 里的 `AND status='fresh'` ⇒
  `TestAcquireLease_SecondCallTakesAnother` 必须变红」。
  **单线程下这两条不可兼得** —— 候选 SELECT 本身只取 fresh，
  去掉 UPDATE 的守卫并不改变端到端行为 ⇒ 那条自证**根本不可能变红**。
- **后果**：执行者按字面做，第一次变异时整包仍全绿，
  只好自己另加一条白盒测试才能让自证成立。
  **执行者没有做错，但协调方的 brief 逼它做了一件本该由协调方想清楚的事。**
- **教训**：**变异自证要求必须与实现路径自洽** ——
  要求「去掉 X ⇒ 某测试变红」之前，先确认「在实现路径下，X 真的影响那个测试的**观测点**」。
  自证要求写错 = 要求执行者交一份它交不出来的证据。
- **状态**：fixed（已转成 `docs/orchestration/loop-prompt.md` 的**硬约束 13**「变异自证要求必须与实现路径自洽」⇒ 本条已被该硬约束覆盖，不再是开放项）
  账本留一条备查
---

---

## M82 · `SetStatus` 不清租约字段 —— `in_use` 直接改成 `fresh` 会留下陈旧 `lease_token`

- **来源卡**：[P3-1](tasks/P3-1.md) 任务评审的 Minor A
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `SetStatus`
- **问题**：`SetStatus` 只改 `status`/`status_until`/`last_error`，**不清** `lease_token`/`lease_expires_at`。
  ⇒ 可以把一个 `in_use` 的号直接改成 `fresh`/`suspect`/`banned`，**留下陈旧的 `lease_token`**；
  而 `ReclaimExpiredLeases` 的 WHERE 要求 `status='in_use'` ⇒ **这个号不会被 `ReclaimExpiredLeases` 回收**。
- **⚠️ 2026-12-02 描述订正（scoped re-review 1 提出，协调方已独立复现）**：
  原文写的「**这个号永远不会被回收**」**是错的**，不要照着这个症状去修。
  账号变回 `fresh` 后**能**被 `candidateIDs` 选中并被下一次 `AcquireLease` 重新领走
  （`claimAccount` 的 `AND status='fresh'` 会直接覆盖那个陈旧令牌）。
  **真正的风险不是「收不回来」，而是「陈旧令牌在那段窗口期里仍然有效」** ——
  一个迟到的 `ReleaseLease` 能用旧令牌把上层刚写下的状态改回去（见 **M94**，
  协调方已用临时探针实测复现）。
- **为什么记账**：本卡**没有状态迁移规则**（那是 P3-3），
  所以「谁负责清租约」现在没有定义。
- **可能的修法**（留给最终整枝评审 triage）：
  ① `SetStatus` 在**离开 `in_use`** 时一并清租约字段；
  ② 或者在 `SetStatus` 的注释里写明「状态迁移与租约字段的清理由上层（P3-3）保证」。
- **✅ 裁定（2026-12-02，P3-3 拍板，决定 S7）**：**要清** —— `SetStatus` 把状态改成**非 `in_use`** 时一并把 `lease_token`/`lease_expires_at` 置 NULL；改成 `in_use` 时不动它们（领用走 `AcquireLease`）。
  理由：任何离开 `in_use` 的路径都必须同时结束租约；清掉之后**迟到的归还匹配不到任何行** ⇒ 返回 `ErrLeaseLost` ⇒ **覆盖不了上层刚写下的状态**（与 M94 一起构成双保险）。
- **落地卡**：**[P3-4](tasks/P3-4.md)**（P3-3 只做纯函数状态机，**不改存储层**）；义务已写进 P3-4 卡片的「必须落地」一节。
- **状态**：fixed（P3-4 已落地 —— `internal/pool/sqlite/sqlite.go` 的 `SetStatus` 用 `CASE WHEN ? <> 'in_use' THEN NULL` 在离开 `in_use` 时清掉 `lease_token` / `lease_expires_at`）

---

## M83 · `mapWriteError` 把所有约束错误都写成「唯一性冲突」；`device_id` 冲突不是 sentinel

- **来源卡**：[P3-1](tasks/P3-1.md) 任务评审的 Minor B
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `mapWriteError`
- **问题**：
  ① `SQLITE_CONSTRAINT` 的**主码 19** 覆盖 NOT NULL / CHECK / FK / UNIQUE ——
  现在统统报成「唯一性冲突」，**措辞会误导后来人**；
  ② `device_id` 冲突返回的是每次新建的 `error`（**非 sentinel**），
  调用方**无法 `errors.Is`**。
- **可能的修法**：① 措辞改成「写入账号违反约束」；
  ② 在 sqlite 包里导出 `ErrDeviceIDExists`（或归到 `pool` 包里）。
- **状态**：todo（`mapWriteError` 把所有约束错误都写成「唯一性冲突」（主码 19 覆盖 NOT NULL / CHECK / FK / UNIQUE）且 `device_id` 冲突返回每次新建的非 sentinel 错误 ⇒ 调用方无法 `errors.Is`；**为什么可以留**：措辞与可判别性问题，不影响正确性 ⇒ 归最终整枝评审）

---

## M84 · 邮箱归一化到写入侧 ⇒ `Account.Email` 往返不等于调用方传的原串

- **来源卡**：[P3-1](tasks/P3-1.md) 任务评审的 Minor C
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `InsertAccount`（`normalizeEmail`）
- **问题**：写入前把邮箱转成小写 ⇒ 读回来的 `Account.Email` **是归一化后的**，
  不等于调用方传的原串。
- **为什么记账**：归一化本身**是对的**（否则 UNIQUE 拦不住大小写变体，同一个号能存成两条）。
  代价只是「往返不相等」，不是缺陷。
- **可能的修法**：在 `InsertAccount` 的注释里写明「**回读到的 Email 是小写**」，
  别让 P3-5 的批量导入踩坑。
- **状态**：todo（邮箱归一化到写入侧 ⇒ 读回的 `Account.Email` 是小写、不等于调用方传的原串；**为什么可以留**：归一化本身**是对的**（否则 UNIQUE 拦不住大小写变体）⇒ 只差 `InsertAccount` 注释里一句「回读到的 Email 是小写」）

---

## M85 · `InsertAccount` 不校验 `device_id` 非空

- **来源卡**：[P3-1](tasks/P3-1.md) 任务评审的 Minor D
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `InsertAccount`
- **问题**：空 `device_id` 能插进去；插第二条没填 `device_id` 的账号时，
  报的是「设备 id 已被占用」—— **错误信息完全指错方向**。
- **为什么记账**：`device_id` 每号唯一是规格 §12.2 的硬要求，但**空串**在库里能存在，
  批量导入（**P3-5**）时很容易踩。
- **可能的修法**：像 `email` 一样先挡空串。
- **状态**：fixed（P3-2 已落地 —— `internal/pool/sqlite/sqlite.go` 的 `InsertAccount` 已挡空 `device_id`，报「设备 id 不能为空」，错误文本里不带邮箱）
  `InsertAccount` 挡空 `device_id`，报错文案「设备 id 不能为空」，**错误文本里不带邮箱**。
  （落点：`internal/pool/sqlite/sqlite.go` 的 `InsertAccount`；变异自证 M5 钉住。）
  ⚠️ **但只挡了插入路径** —— 更新路径的缺口见 **M98**。

---

## M86 · `AcquireLease` 用 `s.now()` 而非 `s.nowSec()`

- **来源卡**：[P3-1](tasks/P3-1.md) 任务评审的 Minor E
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `AcquireLease`
- **问题**：**行为等价**（后面截断了），但与其它地方不一致 ——
  读代码会以为有时钟语义差别。
- **状态**：accepted（纯一致性；可留可改，不影响正确性）

---

## M87 · `InsertAccount` 挡词表外状态没有单写测试

- **来源卡**：[P3-1](tasks/P3-1.md) 任务评审的 Minor F（实施者顾虑 4）
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `InsertAccount`
- **问题**：实现是对的（比 brief 更严），但**少一条测试**。
- **状态**：todo（`InsertAccount` 挡词表外状态没有单写一条测试；**为什么可以留**：实现是对的（比 brief 更严），缺的是一条断言 ⇒ 打磨项）

---

## M88 · 接口 `UpdateAccount` 的注释与实现不一致

- **来源卡**：[P3-1](tasks/P3-1.md) 任务评审的 Minor G
- **位置**：`internal/pool/store.go` 的 `Store.UpdateAccount` 注释
- **问题**：接口注释只说「不改 status、也不改租约字段」，
  而实现还额外不改 `status_until`/`forbidden_count`/`used_count`/`email`/`created_at`。
- **为什么重要**：接口注释是**下游唯一的契约说明** ——
  P3-4/P3-5/P3-9 的人照着它写代码，注释与实现不一致他们会踩坑。
- **状态**：fixed（P3-1 修复轮 1 的 F4 —— `internal/pool/store.go` 的 `Store.UpdateAccount` 接口注释已与实现对齐，列全了 `status_until` / 计数 / `email` / `created_at` 等不改项）

---

## M89 · 「空库 + 任意令牌」这条路径的测试强度不高

- **来源卡**：[P3-1](tasks/P3-1.md) 任务评审的变异观察
- **位置**：`internal/pool/sqlite/sqlite_test.go` 的租约相关测试
- **问题**：评审变异时发现，把 WHERE 改成 `id = (SELECT id FROM accounts WHERE 1=1 LIMIT 1)` 这类形式后，
  `TestRenewLease_StaleToken` 在**空库**上**仍然**返回 `ErrLeaseLost`（子查询返回 NULL ⇒ 0 行）。
  ⇒ 「空库 + 任意令牌」这条路径的断言强度不高 —— 它可能是**因为库是空的**才通过，
  而不是**因为令牌校验**才通过。
- **为什么记账**：不是缺陷，是**断言强度**的问题。
  要让「令牌校验」这条不变量真正被钉住，测试库里**必须有别的行**（否则「匹配不到任何行」和「匹配不到这个令牌」分不开）。
- **可能的修法**：租约相关测试里**先塞两个账号**，再拿其中一个的令牌去操作另一个。
- **状态**：todo（「空库 + 任意令牌」这条路径的断言强度不高 —— 它可能是因为库是空的才通过，而不是因为令牌校验才通过；**为什么可以留**：不是缺陷，是**断言强度**问题 ⇒ 租约相关测试里先塞两个账号即可）
---

---

## M90 · `errNestedTx` 不导出 —— 下游没法 `errors.Is` 判断「嵌套事务」

- **来源卡**：[P3-1](tasks/P3-1.md) 修复轮 1 的实施者顾虑 2
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `errNestedTx`
- **问题**：嵌套 `WithTx` 会返回这个**包内私有**的 sentinel 错误，
  外部调用方**无法 `errors.Is`** 判断「我是不是嵌套了」。
- **为什么记账**：当前只有一个实现、调用方自己知道不会嵌套，**不急**。
  但分布式阶段换 Postgres 实现后，第二个实现要复现这个语义 ⇒ 届时需要共享的 sentinel。
- **可能的修法**：提到 `pool` 包里导出（如 `pool.ErrNestedTx`）。
- **状态**：todo（`errNestedTx` 是包内私有 sentinel ⇒ 外部调用方无法 `errors.Is` 判断「我是不是嵌套了」；**为什么可以留**：当前只有一个实现、调用方自己知道不会嵌套；分布式阶段换 Postgres 实现前必须拍板）

---

## M91 · 事务期间独占写锁 —— 事务里绝不能放网络调用

- **来源卡**：[P3-1](tasks/P3-1.md) 修复轮 1 的实施者顾虑 3
- **位置**：`internal/pool/sqlite/sqlite.go`（`_txlock=immediate` ⇒ 事务期间独占写锁）
- **问题**：F1 打开了「事务里能调租约原语」这条路（这是 P3-9 需要的），
  但**同一扇门也通向了危险**：`_txlock=immediate` 下事务期间**独占写锁**，
  事务里放一次生图请求（几百毫秒到几十秒）会把整个库**锁死**在那段时间。
  且事务内 `AcquireLease` 返回的 `Account` 是**领用瞬间的快照** ——
  事务里发生的变化它看不到。
- **为什么记账**：不是代码缺陷，是**用法约束**，但必须写下来 ——
  否则 P3-4 的人很可能顺手在事务里塞一次生图。
- **可能的修法**：在 `WithTx` 的接口注释里加一句
  「**事务里绝不做网络调用**；事务只用来把**几次存储写**绑成一个原子动作」。
- **状态**：todo（`_txlock=immediate` ⇒ 事务期间独占写锁，事务里放一次生图请求会把整个库锁死；**为什么可以留**：不是代码缺陷，是**用法约束** ⇒ 在 `WithTx` 的接口注释里加一句「事务里绝不做网络调用」即可）

---

## M92 · F2 用「推时钟」模拟过期 —— 未覆盖墙钟真实跳变

- **来源卡**：[P3-1](tasks/P3-1.md) 修复轮 1 的实施者顾虑 4
- **位置**：`internal/pool/sqlite/sqlite_test.go` 的 `TestRenewLease_ExpiredLeaseIsRejected`
- **问题**：测试用**推进时钟**来制造「租约已过期」，没有覆盖**墙钟真实跳变**
  （机器休眠、时钟被调、NTP 校正）。
- **为什么记账**：可控时钟是**更好**的测法（不 flaky）；墙钟跳变会走**同一条 SQL 条件**，
  不会产生额外分支。但机器休眠这种真实场景值得记一笔。
- **状态**：accepted（用**推进时钟**模拟过期比墙钟真实跳变**更好**（不 flaky），而墙钟跳变（机器休眠 / 时钟被调 / NTP 校正）走**同一条 SQL 条件**、不产生额外分支 ⇒ 判定不修，留档备查）
---

---

## M93 · `ReleaseLease` **不校验租约是否过期** —— 过期令牌仍能归还、仍能改状态

- **来源卡**：[P3-1](tasks/P3-1.md) scoped re-review 1（顾虑 1 的补充）
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `ReleaseLease` —— WHERE 只有 `lease_token = ?`
- **问题**：租约**已过期但尚未被 `ReclaimExpiredLeases` 回收**的令牌，
  **仍然能成功归还**，返回 `nil`，并把 `status` 改成调用方给的 `next`。
  ⇒ 一个已经超时、按规定早该让位的持有者，**仍能改账号的状态**。
- **协调方独立复现（2026-12-02，临时探针，跑完即删）**：
  领 1 分钟租约 → 时钟推到 2 分钟（不跑回收）→ `ReleaseLease` 返回 `err=<nil>`、
  `ErrLeaseLost? false`、`status` 被改回 `fresh`。
- **可能的修法**：`ReleaseLease` 的 WHERE 加 `AND status = 'in_use'`（归还只能从 `in_use` 迁出）；
  或加 `AND lease_expires_at > ?`（过期令牌一律归还不了）。
  ⚠️ 两个条件语义不同，要哪个取决于 P3-3 定的状态机 —— **别先拍板**。
- **✅ 裁定（2026-12-02，P3-3 拍板，决定 S8）**：**不校验过期** —— `ReleaseLease` 的 WHERE **不加** `AND lease_expires_at > ?`。
  理由：① 过期不等于被别人领走（别人要领它得先 `ReclaimExpiredLeases` 把状态改成 `fresh`，那时令牌已被清空 ⇒ 归还会因令牌不匹配而失败 ⇒ **ABA 防护仍然成立**）；② 加过期校验会让**合法但很慢**的请求（超过 TTL）归还失败，账号只能等回收才回池 ⇒ **白白浪费可用号**。
  ⇒ **慢请求的正确解法是续租**（`RenewLease` 已在接口里），不是拒绝归还。
  ⚠️ 此裁定**以 M94 的裁定为前提**（`ReleaseLease` 只允许从 `in_use` 迁出）。
- **落地卡**：**不改代码**（M93 本身不做修复）—— 义务「不要加过期校验」已写进 [P3-4](tasks/P3-4.md)。
- **状态**：accepted（P3-3 已拍板**明确不做**过期校验 —— 过期不等于被别人领走（别人要领它得先 `ReclaimExpiredLeases` 把状态改成 `fresh`，那时令牌已被清空 ⇒ ABA 防护仍成立）；慢请求的正确解法是**续租**而不是拒绝归还 ⇒ 判定接受不修）

---

## M94 · 迟到/过期的归还能**覆盖上层刚写下的状态**（实测 `suspect` 被改回 `fresh`）

- **来源卡**：[P3-1](tasks/P3-1.md) scoped re-review 1（顾虑 1 的实测部分）
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `ReleaseLease` + `SetStatus`
- **问题**：`ReleaseLease` 无条件 `SET status = ?`，
  而 `SetStatus` **不清** `lease_token`（M82）⇒
  「标了 suspect → 归还租约」这一串里，**归还那一步会把 `suspect` 改回 `fresh`**，
  而且**返回 `nil`**（上层根本不知道自己踩了）。
- **协调方独立复现（2026-12-02，临时探针，跑完即删）**：
  领号 → `SetStatus(suspect)` → `ReleaseLease(token, fresh)` ⇒
  `err=<nil>`、`status=fresh`。**已复现。**
- **为什么这不是纯理论**：
  P3-9 的正常流程就是「403 → 标 suspect → 归还租约」。
  **归还那一步会把 suspect 盖掉** —— 除非归还时传的 `next` 本身就是 `suspect`。
  ⇒ 这是 P3-9 的**必经之路**，不是罕见时序。
- **可能的修法**：与 M93 同一个（`ReleaseLease` 只允许从 `in_use` 迁出），
  加上 M82 的 ①（`SetStatus` 离开 `in_use` 时清租约字段）。
  **两者取其一即可堵住**，但一起做更稳。
- **✅ 裁定（2026-12-02，P3-3 拍板，决定 S6）**：**要** —— `ReleaseLease` 的 UPDATE 加 `AND status = 'in_use'`（归还只能从 `in_use` 迁出）。
  效果：「403 → 标 suspect → 归还」这条**正常流程**里，归还那一步**匹配不到行** ⇒ 返回 `ErrLeaseLost` ⇒ **`suspect` 不会被洗回 `fresh`** ✓
  （与 M82 的裁定一起做 = 双保险：`SetStatus` 清租约 + 归还只认 `in_use`。）
- **落地卡**：**[P3-4](tasks/P3-4.md)**；义务已写进 P3-4 卡片的「必须落地」一节。
- **状态**：fixed（P3-4 已落地 —— `internal/pool/sqlite/sqlite.go` 的 `ReleaseLease` 的 WHERE 加了 `AND status = 'in_use'` ⇒ 迟到/过期的归还匹配不到行、返回 `pool.ErrLeaseLost` ⇒ 洗不掉上层刚写下的 `suspect`）

---

## M95 · 接口注释提到「删除后重新插入」，但接口**没有删除原语**

- **来源卡**：[P3-1](tasks/P3-1.md) scoped re-review 1 的 Minor M-1
- **位置**：`internal/pool/store.go`（`UpdateAccount` 的接口注释）与 `internal/pool/sqlite/sqlite.go`（实现里的同一句）
- **问题**：注释写「要换邮箱应该删除后重新插入」，
  但 `pool.Store` **没有 `Delete` 方法**（全包 grep 无 `Delete`）⇒ 下游照着找会落空。
- **可能的修法**：① 注释改成「（删除原语待补）」；② 或者给接口补一个 `DeleteAccount`。
- **状态**：todo（`internal/pool/store.go` 的接口注释提「要换邮箱应该删除后重新插入」，但 `pool.Store` **没有 `Delete` 原语**（全包 grep 无 `Delete`）⇒ 下游照着找会落空；**为什么可以留**：注释与接口形状要一起改 ⇒ 归最终整枝评审）

---

## M96 · F3 的 ABA 测试没断言 `lease_expires_at` / `status_until`「原封不动」

- **来源卡**：[P3-1](tasks/P3-1.md) scoped re-review 1 的 Minor M-2
- **位置**：`internal/pool/sqlite/sqlite_test.go` 的 `TestReleaseLease_ABAStaleTokenCannotReleaseNewLease`
- **问题**：测试只断言了 B 的 `status` 与 `lease_token`，
  没断言 `lease_expires_at` / `status_until` 也没被动过 ——
  而 brief 的措辞是「**B 的租约原封不动**」。
- **状态**：todo（`TestReleaseLease_ABAStaleTokenCannotReleaseNewLease` 没断言 B 的 `lease_expires_at` / `status_until`「原封不动」；**为什么可以留**：brief 的措辞比断言宽，缺的是两条断言 ⇒ 打磨项）

---

## M97 · 私有函数里误用 `s.q` 的失败信号是「挂死」而不是「断言失败」

- **来源卡**：[P3-1](tasks/P3-1.md) scoped re-review 1 的 Minor M-3
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `acquireLease` / `renewLease` / `incrementForbidden`
- **问题**：这三个私有函数必须**只接受形参 `q`**、不得回落到 `s.q`。
  但如果回归成 `s.q`（= `*sql.DB`），在外层事务占着唯一连接时
  （`SetMaxOpenConns(1)`）会**无限等待** —— 默认要 10 分钟才 panic，
  变异测试里表现为「测试超时」而不是「断言失败」。
  ⇒ 失败信号不友好，容易被误读成「测试卡住了」而不是「实现坏了」。
- **复审实测**：变异 F（把 `candidateIDs(ctx, s.q, …)` 塞回私有函数）
  挂到 `-timeout 40s` 才出 goroutine dump，**不是红**。
- **可能的修法**：加一条 3 行断言 —— `inTx == true ⇒ s.q` 必须是 `*sql.Tx`
  （测试文件是 `package sqlite`，`q` 字段可直接访问）。
- **状态**：todo（私有函数里误用 `s.q` 的失败信号是「挂死」而不是「断言失败」（外层事务占着唯一连接时默认 10 分钟才 panic）⇒ 变异测试里会被误读成「测试卡住了」；**为什么可以留**：加一条 3 行断言即可，属测试基础设施打磨）

---

## M98 · `UpdateAccount` 能把 `device_id` 改成空串 —— D7 的保证只在插入路径成立

- **来源卡**：[P3-2](tasks/P3-2.md) 任务评审的 Minor 1（实施者顾虑 3）
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `UpdateAccount`
- **问题**：`InsertAccount` 挡空 `device_id`（D7），但 `UpdateAccount` **不挡** ⇒
  能把一个号的 `device_id` 改成 `""`，且**返回 `nil`**。
  **实测**：第一个号改成空串成功；第二个号再改报「设备 id 已被占用」。
- **为什么记账（危害有限，但不是零）**：
  ① UNIQUE 约束把「全批账号共用空 device_id」限成**最多一个号** ——
  卡里 M85 要防的那个灾难场景**被挡住了**；
  ② 现实调用路径是读-改-写（`GetAccount` → `UpdateAccount`），`device_id` 会从库里带回原值，不会被误抹；
  ③ 残留危害：**那一个号**的 `Identity.DeviceID` 变成 `""`，
  若 `session_id` 也空 ⇒ `EffectiveSessionID()` 返回 `""` ⇒
  发出**空的 `oai-session-id` 头** —— 正是 `model.go` 注释里警告「空串会被当成『没有会话』」的情形。
- **可能的修法**：`UpdateAccount` 里加与插入同款的挡空检查（4 行 + 1 条测试）。
- **状态**：fixed（commit `7bf8402` —— `internal/pool/sqlite/sqlite.go` 的 `UpdateAccount` 已加与插入路径同款的挡空 `device_id` 守卫（报「设备 id 不能为空」））

---

## M99 · `session_id` 撞 UNIQUE 的错误文本是通用兜底 —— `mapWriteError` 少一条分支

- **来源卡**：[P3-2](tasks/P3-2.md) 任务评审的 Minor 2（实施者顾虑 2）
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `mapWriteError`
- **问题**：`mapWriteError` 只映射了 `accounts.email` 与 `accounts.device_id`；
  `accounts.session_id` 撞车时走通用兜底：
  `写入账号违反唯一性约束: constraint failed: UNIQUE constraint failed: accounts.session_id (2067)`
- **为什么记账**：**不泄漏凭据**（无邮箱/token/口令），也点名了列名 ⇒ 不是安全缺陷，只是可读性差。
  实施者「不擅自加映射」是对的 —— 方案 Task 2 没列这个改动点。
- **可能的修法**：`mapWriteError` 加一条 `accounts.session_id` → 「会话 id 已被占用」。
- **状态**：fixed（commit `7bf8402` —— `mapWriteError` 已加 `accounts.session_id` 分支 ⇒ 撞车时报「会话 id 已被占用」而不是通用兜底）

---

## M100 · `TestInsertGet_EmptySessionIDRoundTripsAsEmpty` 的注释承诺了测试没验的事

- **来源卡**：[P3-2](tasks/P3-2.md) 任务评审的 Minor 3
- **位置**：`internal/pool/sqlite/sqlite_test.go`
- **问题**：注释写「没设 session id 的账号：**存成 NULL**，读回来是空串」，
  但断言只查了读回值 `== ""` —— 存 `''` 也一样通过，**这条测试验不出 NULL**。
- **为什么记账**：不是覆盖缺失 —— 评审的变异 V1（`nullString` → 直传）让
  **8 条 P3-1 既有测试**变红（多个无 session 的号撞 `accounts.session_id` UNIQUE），
  所以「空 session 必须存 NULL」这条不变量**确实被钉住了**，只是**归错了测试**。
- **可能的修法**：① 给这条测试补一句直查 `typeof(session_id)='null'`；② 或把注释改成实际断言的内容。
- **状态**：todo（`TestInsertGet_EmptySessionIDRoundTripsAsEmpty` 的注释承诺了测试没验的事（存 NULL）；**为什么可以留**：「空 session 必须存 NULL」这条不变量其实被 P3-1 的 8 条既有测试钉住了（变异 `nullString` → 直传会让它们全红）⇒ 只是**归错了测试**）

---

## M101 · `Identity()` 返回裸 `fmt.Errorf` —— 下游没法用 `errors.Is` 判断「模板不存在」

- **来源卡**：[P3-2](tasks/P3-2.md) 任务评审的 Minor 4
- **位置**：`internal/pool/model.go` 的 `Account.Identity()`
- **问题**：模板 id 不存在时返回 `fmt.Errorf(...)`，**没有哨兵错误** ⇒
  下游（P3-4 取号、P3-5 导入）无法 `errors.Is` 区分「模板 id 不存在」与其他错误，只能字符串匹配。
- **为什么记账**：这是**方案 Step 4 明文规定的代码**（照抄），实施者不该擅自改。
- **可能的修法**：加 `pool.ErrTemplateNotFound` 哨兵。
- **状态**：todo（`internal/pool/model.go` 的 `Account.Identity()` 返回裸 `fmt.Errorf` ⇒ 下游无法 `errors.Is` 区分「模板 id 不存在」；**为什么可以留**：这是方案 Step 4 明文规定的代码，加 `pool.ErrTemplateNotFound` 哨兵要动公共契约 ⇒ 归最终整枝评审）

---

## M102 · 实施者报告的自述与正文不一致（「两条顾虑」实为 8 条）

- **来源卡**：[P3-2](tasks/P3-2.md) 任务评审的 Minor 5
- **位置**：`docs/orchestration/reports/P3-2-report.md` 的头部状态行
- **问题**：头部写「有两条非阻塞顾虑，见 §4」，§4 实际列了 **8 条** ⇒
  读者按「两条」理解会漏看第 3~8 条。
- **状态**：fixed（2026-12-02 由协调方订正了 `docs/orchestration/reports/P3-2-report.md` 头部措辞（「两条顾虑」实为 8 条））

---

## M103 · 类型名 `Identity` 与方法名 `Account.Identity()` 同词

- **来源卡**：[P3-2](tasks/P3-2.md) 任务评审的 Minor 6
- **位置**：`internal/pool/model.go`
- **问题**：调用处 `a.Identity()` 返回一个 `Identity`。Go 合法，**方案钦定**，纯可读性。
- **状态**：accepted（类型名 `Identity` 与方法名 `Account.Identity()` 同词 —— Go 合法、**方案钦定** ⇒ 纯可读性，不建议改）

---

## M104 · P3-8 与 P3-9 的交付物撞车（同一个文件被两张卡认领）

- **来源卡**：协调方 2026-12-02 写 P3-3 方案时的自查
- **位置**：[P3-8](tasks/P3-8.md) / [P3-9](tasks/P3-9.md) 的「交付物」一节
- **问题**：两张卡都把 `internal/pool/errors.go` 列为交付物；P3-9 还把 `internal/pool/state.go`
  列为交付物 —— 而 `state.go` 是 **P3-3** 的交付物。
  ⇒ 两张卡并行做时会**互相覆盖文件**，且评审时说不清该看哪个 diff。
- **处理**：
  ① `internal/pool/errors.go` 归 **P3-8**（它才是「上游错误 → 状态机信号」的映射落地卡，
  已写进 P3-3 方案的「交给下游的义务」一节，并同步进 P3-8 卡片）；
  ② `internal/pool/state.go` 归 **P3-3**（已交付），**P3-9 的交付物改为 `internal/pool/threshold.go`**；
  ③ 两张卡都新增了「必须保证」一节，把 P3-3 的决定写进下游，避免下游重新发明规则。
- **状态**：fixed（2026-12-02 协调方调整了 P3-9 的交付物（`internal/pool/state.go` 归 P3-3、P3-9 改 `internal/pool/threshold.go`），并给 P3-8 / P3-9 / P3-10 补了义务）

---

## M105 · `suspect` 没有自动回到 `fresh` 的路径 ⇒ 403 阈值机制会整个失效

- **来源卡**：协调方 2026-12-02 写 P3-3 方案时的自查（**规格缺口，非代码缺陷**）
- **位置**：规格 §5 的状态表 —— `suspect` 的离开条件只写了「未超阈值 → `fresh`；超阈值 → `banned`」，
  **没说什么时候离开**
- **问题**：如果 `suspect` 只能靠人工改回 `fresh` ⇒ 一次 403 就把这个号**永久**下架 ⇒
  `forbidden_count` 再也涨不到阈值 ⇒ 规格里「累计到阈值才封」这个机制**整个失效**。
- **裁定（2026-12-02，P3-3 拍板）**：`suspect` 带一个 `status_until`（**嫌疑窗口**，默认 30 分钟），
  到期**自动**回 `fresh`，且 **`forbidden_count` 原样保留**（跨窗口累计）。
  窗口期把账号踢出池子，避免刚被 403 的号立刻再被打一次。
- **落地**：P3-3 方案（`internal/pool/state.go` 的 `TriggerTimeElapsed` 分支 + `DefaultSuspectWindow`）；
  窗口长度由 P3-9 配。
- **状态**：fixed（设计缺口已在 P3-3 方案里补上 —— `suspect` 带 `status_until` 嫌疑窗口、到期自动回 `fresh` 且 `forbidden_count` 原样保留；**P3-3 已交付**，`internal/pool/state.go` 的 `TriggerTimeElapsed` 分支与 `DefaultSuspectWindow` 已落地）

---

## M106 · `Transition.Until` 的注释没写「零值 ⇒ 调用方要把 `status_until` 清成 NULL」

- **来源卡**：[P3-3](tasks/P3-3.md) 实施者的顾虑 4 / 任务评审的 Minor 1
- **位置**：`internal/pool/state.go` 的 `Transition.Until` 字段注释
- **问题**：注释只写「零值 = 不限时」，没说**调用方该怎么做**。
  若调用方把零值时间原样写进 `status_until`，DB 里就存了一个「公元 1 年」而不是 NULL ——
  「到期判断」拿到一个非零的零时间，语义就乱了。
- **处理**：**义务已落进 [P3-4](tasks/P3-4.md) 卡片的「必须落地」一节**（那是真正调用方）。
  字段注释里加一句指回 P3-4 是**可选**的润色 —— **Minor，不进修复轮**。
- **状态**：todo（`internal/pool/state.go` 的 `Transition.Until` 字段注释没写「零值 ⇒ 调用方要把 `status_until` 清成 NULL」；**为什么可以留**：义务已落进 [P3-4](tasks/P3-4.md) 卡片（那才是真正调用方）⇒ 字段注释里加一句指回是可选的润色）

---

## M107 · `stepRequestOutcome` 的内层 `switch t` 没有 `default` 兜底

- **来源卡**：[P3-3](tasks/P3-3.md) 任务评审的 Minor 2
- **位置**：`internal/pool/state.go` 的 `stepRequestOutcome`
- **问题**：若将来有人直接调用这个私有函数并传入**非请求结果类** trigger，
  会返回 `Next=""` / `Reason=""` 的**空 Transition 而非错误** ⇒ 上层拿到一个「空状态」，
  可能把账号写成空字符串状态。
  ⚠️ **当前不可达** —— 唯一调用点 `Step` 已经把 trigger 过滤过。
- **可能的修法**：内层 `switch` 加 `default: return Transition{}, ErrIllegalTransition`。
- **状态**：todo（`stepRequestOutcome` 的内层 `switch t` 没有 `default` 兜底 ⇒ 传非请求结果类 trigger 会返回空的 `Transition` 而非错误；**为什么可以留**：**当前不可达** —— 唯一调用点 `Step` 已经把 trigger 过滤过）

---

## M108 · 卡片里的既有测试条数漂移（sqlite 39 → 实测 41）

- **来源卡**：[P3-3](tasks/P3-3.md) 实施者的顾虑 3 / 任务评审的 Minor 3
- **位置**：`docs/orchestration/tasks/P3-3.md` 的「既有 39 条测试」一句
- **问题**：P3-1 归档时 sqlite 包是 39 条，后来又加了 2 条 ⇒ 卡片计数过期。
  不是缺陷，但会让「既有测试不能受影响」这句话对不上号。
- **状态**：fixed（2026-12-02 协调方把 `docs/orchestration/tasks/P3-3.md` 与方案同步订正为 **41** 条既有测试）

---

## M109 · 卡片 §五 与 §六 曾经自相矛盾（零值 `status_until` 的语义）

- **来源卡**：[P3-3](tasks/P3-3.md) 任务评审（提请协调方拍板）
- **位置**：卡片 §五 的「时间类」表 vs §六 的「API 全文」参考代码
- **问题**：§五 写「零值 `until` ⇒ 停在 `cooldown`」，§六 的代码写「零值 ⇒ 视为已到期 ⇒ `fresh`」。
  实施者照 §六 抄（对），但**这一格零测试覆盖** ⇒ 谁对谁错都没被钉住。
  另外 §五 原文「任何非终态收到 `TimeElapsed`」**本身是错的** ——
  `cooldown` / `quota_exhausted` / `suspect` 收到 `TimeElapsed` 是**合法**的。
- **裁定**：零值 `status_until` ⇒ **视为已到期 ⇒ 立刻回 `fresh`**（保留实现）。
  理由：零值只可能来自撕裂写 / 脏数据 / 调用方把「不限时」写成零时间；
  按另一种读法，`status='cooldown'` 但 `status_until` 为 NULL 的号会**永远回不了池** ⇒ 容量永久损失；
  而「提前回池」的最坏代价只是多失败一次请求。**宁可多失败一次，不要永久少一个号。**
- **状态**：fixed（2026-12-02 协调方改了 P3-3 卡片 §五：补上裁定说明（零值 `status_until` ⇒ 视为已到期 ⇒ 立刻回 `fresh`）+ 非法迁移改成逐状态穷举表，并新增 T40~T51 钉死零值语义与漏掉的非法格）
  新增 T40~T51 把零值语义与漏掉的非法格钉死）

---

## M110 · `Transition.Until` 的注释自相矛盾（「零值 = 不限时」 vs 「零值 ⇒ 写 NULL」）

- **来源卡**：[P3-3](tasks/P3-3.md) 修复轮 1 的 scoped 复审（New Breakage 里的 Minor）
- **位置**：`internal/pool/state.go` 的 `Transition.Until` 字段注释
- **问题**：老注释写「零值 = **不限时**」，本轮新加的那行写「零值 ⇒ 调用方把 `status_until` 写成 NULL」。
  而协调方的裁定与实现（`stepTimeElapsed`）说明：零值在**到期判断**里 = **已到期** ⇒ 回 `fresh`，
  **不是**「不限时」。两半句放在一起会误导人。
- **可能的修法**：把「零值 = 不限时」改成「零值 ⇒ **已到期**（见下方裁定）」或直接删掉那半句。
- **状态**：todo（`internal/pool/state.go` 的 `Transition.Until` 注释自相矛盾（「零值 = 不限时」vs「零值 ⇒ 写 NULL」），而 P3-3 已裁定零值 = **已到期**；**为什么可以留**：Minor 级的注释打磨，不进修复轮）

---

## M111 · 仍有若干「非法迁移」格子没有测试钉住

- **来源卡**：[P3-3](tasks/P3-3.md) 修复轮 1 的 scoped 复审（Out-of-Scope Observation 2）
- **位置**：`internal/pool/state_test.go`（卡片 §五 列了、但 §七 没排对应用例的格子）
- **未覆盖的格子**：`fresh`+`RefreshFailed`、`fresh`+`ManualEnable`、
  三种终态 + `RefreshSucceeded` / `RefreshFailed`、非 `fresh` 状态 + `Leased`、
  `quota_exhausted` + 请求结果类信号。
- **问题**：这些格子实现是**对的**（复审逐行核对过：卡片标非法的每一格实现都返回
  `ErrIllegalTransition`），但**没有测试证明**。
  复审实测：把 `TriggerRefreshSucceeded` 的守卫放宽成「允许 `banned`」这样的变异，57 条测试**全绿**。
- **状态**：todo（若干「非法迁移」格子没有测试钉住（复审实测把 `TriggerRefreshSucceeded` 的守卫放宽，57 条测试仍全绿）；**为什么可以留**：实现是对的（复审逐行核对过）⇒ 是**覆盖缺口**不是缺陷）

---

## M112 · 卡片 §五 的非法迁移表漏了 `Leased` 行（7 个状态）

- **来源卡**：[P3-3](tasks/P3-3.md) 修复轮 1 的 scoped 复审（Out-of-Scope Observation 1）
- **位置**：`docs/orchestration/tasks/P3-3.md` 的「非法迁移」逐状态表
- **问题**：表自称「逐状态穷举，漏一格就是漏洞」，但只在 `in_use` 行写了 `Leased`，
  `need_refresh` / `cooldown` / `quota_exhausted` / `suspect` / `banned` / `dead` / `disabled` + `Leased` 没列。
  实现（`state.go:143`）对**任何**非 `fresh` 状态都判非法 ⇒ **实现比表更严，不是代码缺陷**，
  但表会误导下游。
- **状态**：fixed（2026-12-02 协调方给 P3-3 卡片 §五 的所有非 `fresh` 行补上了 `Leased`，并加了一句说明「`Leased` 只有 `fresh` 合法」）
  「`Leased` 只有 `fresh` 合法（R1）」）

---

## M113 · `store.go` 里 `Account.StatusUntil` 的注释与「零值 = 已到期」裁定冲突

- **来源卡**：[P3-4](tasks/P3-4.md)（协调方出方案时发现）
- **位置**：`internal/pool/store.go:99-100` —— `StatusUntil` 字段注释：
  「StatusUntil 是状态解除时间;零值 = 不限时(比如 fresh、banned)。」
- **问题**：P3-3 已裁定「**零值 `status_until` ⇒ 视为已到期**」（见 P3-3 卡片与
  `docs/superpowers/plans/2026-12-02-p3-3-account-state-machine.md` 的 S7/S8 一节）。
  两条注释对同一个零值给出**相反**的读法：`store.go` 说「不限时」，
  状态机说「已到期」。P3-3 当时只改了 `state.go` 里 `Transition.Until` 的注释（账本 M110），
  **没回头改 `store.go` 这条接口契约注释**。
- **为什么重要**：`store.go` 是**存储层契约**。分布式阶段换 Postgres 时，
  照着这条注释实现的人会把零值写成「永不超时」，与 SQLite 实现语义相反 ⇒
  同一套调度代码在两种存储上表现不一样。
- **可能的修法**：把「零值 = 不限时」改成「零值 ⇒ **已到期**（零值只可能来自撕裂写/脏数据，
  本项目按『宁可多失败一次，不要永久少一个号』处理）」。
- **状态**：todo（`internal/pool/store.go` 的 `StatusUntil` 字段注释仍写「零值 = 不限时」，与 P3-3 的「零值 ⇒ **已到期**」裁定**相反** ⇒ 分布式阶段换 Postgres 时照着写会与 SQLite 实现语义相反；**为什么可以留**：Minor 级接口契约注释订正，不进修复轮）

---

## M114 · 变异写法删掉 SQL 占位符 ⇒ 红因错位（不是被测缺陷）

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的实施者顾虑 2（协调方独立复现）
- **位置**：`docs/superpowers/plans/2026-12-02-p3-4-lease-scheduler.md` §六 的 **M1 / M2** 两行
- **问题**：brief 要求把 `CASE WHEN ? <> 'in_use' THEN NULL ELSE lease_token END`
  改成 `CASE WHEN 0`（**M1**）/ `CASE WHEN 1`（**M2**）。
  这两种写法**删掉了两个 `?` 占位符**，而参数仍是 7 个 ——
  **`modernc.org/sqlite` 驱动不校验参数个数**，**静默忽略多余参数**
  ⇒ `WHERE id = ?` 被绑上**状态字符串** ⇒ 影响 **0 行** ⇒ 报「账号不存在」。
  **测试确实红，但红因是参数错位，不是 M82 的语义** ——
  正是 loop-prompt 硬约束 13（「变异自证必须与实现路径自洽」）要防的**假证据**。
- **协调方实测对照**：
  - 删占位符的写法 ⇒ 红在「`SetStatus: 设置状态 id=1: 影响行数为 0`」（红因错位）；
  - **保留占位符**的写法（`? IS NOT NULL` 恒真 / `? IS NULL` 恒假 / 两分支都保留）
    ⇒ 红在「`lease_token = "…", 想要 NULL`」（**红因正是目标缺陷**）。
- **状态**：fixed（2026-12-02 协调方把 M1 / M2 改成**保留占位符个数**的写法，并在方案里新增 §2.2「为什么『变异时必须保留 SQL 占位符个数』要紧」说明成因）
  并在方案里新增 §2.2「为什么『变异时必须保留 SQL 占位符个数』要紧」一节说明成因）。
  实施者在交付前就自己发现了这一点并跑了忠实变体 —— **分寸正确，没有硬凑证据**。

---

## M115 · 方案 Task 1 Step 2 的预期写「S1/S2/S3 失败」，S2 本就该绿

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的实施者顾虑 1
- **位置**：方案（与卡片）Task 1 的 Step 2「Expected: S1 / S2 / S3 失败」
- **问题**：**S2**（`SetStatus` 改成 `in_use` 时**保留**租约字段）在**旧实现下本来就成立**
  —— 旧实现根本不动租约字段。它是 **M2 的回归护栏**，不是「应该先红」的测试。
  brief 的 Step 2 与 Step 6（M2 → S2）本来就不自洽。
- **为什么重要**：照字面预期去凑「S2 应该先红」会让实施者**改坏测试来迎合预期**
  （P2-5 修复轮 1 的同类教训）。实施者没有这么做，而是如实报告 —— **分寸正确**。
- **状态**：fixed（2026-12-02 协调方把方案与卡片 Task 1 的 Step 2 预期改成「S1 / S3 失败，S2 / S4 / S5 通过」—— S2 是 M2 的回归护栏，本来就该绿）
  并加了一句「S2 是 M2 的回归护栏，不是『应该先红』的测试」）。

---

## M116 · `modernc.org/sqlite` 不校验参数个数与占位符个数

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的实施者顾虑 3
- **位置**：`modernc.org/sqlite` v1.38.2 驱动层（本项目**全部** SQLite 调用都走它）
- **问题**：SQL 的 `?` 占位符个数与实参个数**不一致**时，驱动**不报错**，
  而是**静默忽略多余参数** ⇒ 后面的 `?` 被绑上**错位的值** ⇒
  通常表现为「影响行数为 0」⇒ `checkAffected` 报「账号不存在」/「租约已失效」，
  **错误信息完全指不到真正的原因**（参数错位）。
- **为什么重要**：这是**整个 P3 存储层的共性陷阱** —— 任何一张卡改 SQL 时都可能踩到，
  而且症状（"不存在"/"影响 0 行"）极具误导性，容易被误判成并发问题或数据问题。
- **可能的修法**：① 在 `internal/pool/sqlite` 里加一个**薄封装**统一执行 SQL，
  执行前断言「占位符个数 == 参数个数」；或 ② 至少在方案/卡片里明确写死这条约束
  （本卡已在 §2.2 写死，但**其它卡还没写**）。
- **状态**：todo（`modernc.org/sqlite` 不校验参数个数与占位符个数 ⇒ 参数错位会表现成「影响 0 行 / 账号不存在」，极具误导性；**为什么可以留**：当前**没有已知**的参数错位缺陷，只是缺一道防线 ⇒ Minor，不进修复轮）
  当前没有**已知**的参数错位缺陷，只是缺一道防线）

---

## M117 · `store.go` 的接口契约注释与 M82 之后的实现漂移

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的任务评审（Important-1）
- **位置**：`internal/pool/store.go`
  - 第 188 行附近（`UpdateAccount` 条目）：「⚠️ **也不改租约字段**(lease_token / lease_expires_at)：
    **租约只归租约原语管**」—— M82 之后，`SetStatus` **也开始动租约字段**了，
    这句话从「约定」变成了**事实错误**；
  - 第 212~213 行附近（`SetStatus` 条目）：**完全没有**提到租约语义。
- **为什么重要**：Task 2 的实施者如果只读 `store.go`，会以为 `SetStatus` 不碰租约，
  从而写出「**先 `SetStatus` 后 `ReleaseLease`**」的错误顺序 ——
  **那正是卡片 §3.2 反复强调会出事的那一段**（M82 会清令牌 ⇒ 后面的 `ReleaseLease` 匹配不到行 ⇒ 归还失败）。
  ⇒ 协调方已在 **Task 2 的 brief** 里显式警告这一点（临时的对冲），
  但**根本修法**是把这几条注释改对。
- **为什么不在本卡改**：Task 1 的 brief 明令「`pool.Store` 接口一个字都不改」，
  实施者**合规**；评审自己也建议「另开一张小卡修 `store.go` 注释（**本卡不改是对的**）」。
  ⇒ 沿用 **M113** 的先例（接口契约注释留给最终整枝评审），
  **M113 与本条一起在最终整枝评审里修**。
- **状态**：todo（`internal/pool/store.go` 的 `UpdateAccount` 注释仍写「不改 lease_token / lease_expires_at」，而 M82 之后 `SetStatus` **也开始**动租约字段 ⇒ 这句从「约定」变成了**事实错误**；**为什么可以留**：接口契约注释订正，与 M113 一起在最终整枝评审里做）

---

## M118 · M94 的「fresh 号 + 真令牌」边界无测试钉住

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的任务评审（Important-2）
- **位置**：`internal/pool/sqlite/sqlite_test.go`
- **问题**：S4 传的是 `"no-such-token"` —— 这个令牌在库里根本不存在，
  `WHERE lease_token = ?` 无论加不加 `AND status = 'in_use'` 都匹配不到行
  ⇒ **S4 在改动前后都是绿的**，对 M94 **完全没有鉴别力**。
  ⇒「**一个 fresh 的号即使手里有真令牌，也不许归还**」这条 M94 语义**一条测试都没有**。
- **状态**：fixed（P3-4 修复轮 1 补了 **S6** —— 「fresh 号 + 真令牌」也必须返回 `ErrLeaseLost` 且 `status` 仍是 `fresh`，这条用例对 M94 有鉴别力）
  裸 SQL 给 fresh 号写入真实 `lease_token` ⇒ `ReleaseLease` 必须返回 `ErrLeaseLost`
  且 `status` 仍是 `fresh`；协调方已独立验证该用例在正确实现下绿、
  去掉 `AND status = 'in_use'` 后红）

---

## M119 · M82 的判别力有个盲区：残留令牌

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的任务评审（Minor-1）
- **位置**：`internal/pool/sqlite/sqlite_test.go`
- **问题**：把 CASE 改成「**只有离开 `in_use` 才清**」
  （`CASE WHEN ? <> 'in_use' AND status = 'in_use'`，占位符个数不变）时，
  **五条测试全绿** —— 测试分不清「新状态非 `in_use` 就清」与「只有离开 `in_use` 才清」。
  ⇒「**非 `in_use` 的号不许留残留令牌**」这条语义没被钉住。
  （当前实现**是对的** —— 这是**覆盖缺口**，不是缺陷。）
- **状态**：fixed（P3-4 修复轮 1 补了 **S7** —— 「状态是 `suspect` + 残留令牌」的撕裂写 ⇒ `SetStatus` 之后**两列**租约字段都必须清成 NULL）
  裸 SQL 造「状态是 `suspect` + 残留令牌」的撕裂写 ⇒ `SetStatus` 到另一个非 `in_use` 状态
  ⇒ **两列**租约字段都必须被清成 NULL；协调方已独立验证该用例在正确实现下绿、
  叠上述变异后红）

---

## M120 · `SetStatus(id, in_use)` 能造出永远回收不掉的号

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的任务评审（Minor-2）
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `SetStatus`
- **问题**：`SetStatus` 允许把状态置成 `in_use`。于是可以造出
  「`status='in_use'` 但 `lease_expires_at IS NULL`」的号 ——
  `ReclaimExpiredLeases` 要求 `lease_expires_at IS NOT NULL` ⇒ **回收不到**；
  `candidateIDs` 只挑 `status='fresh'` ⇒ **取不到** ⇒ 该号**永久卡在 `in_use`**。
  （`SetStatus` 本来就不该用来置 `in_use` —— 领用走 `AcquireLease`。）
- **为什么重要**：这是**既有洞**（M82 之前 `SetStatus(in_use)` 也允许），本卡未引入也未修。
- **可能的修法**：存储层直接**挡掉** `SetStatus(id, in_use)`（报错），
  或者让 `ReclaimExpiredLeases` 也回收「`in_use` 但没有租约到期时刻」的号。
- **状态**：todo（**必须修**：`SetStatus` 允许把状态置成 `in_use` ⇒ 可造出「`status='in_use'` 但 `lease_expires_at IS NULL`」的号 —— `ReclaimExpiredLeases` 回收不到、`candidateIDs` 取不到 ⇒ 该号**永久卡在 `in_use`**；**为什么可以留**：造出它需要有人用 `SetStatus` 置 `in_use`（领用走 `AcquireLease`）⇒ 目前只有内部误用会触发）

---

## M121 · `RenewLease` 不检查 `status='in_use'`（与 M94 方向不对称）

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的任务评审（Minor-3）
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `RenewLease`（WHERE 只看令牌与过期时间）
- **问题**：M94 给**归还**补了状态闸，**续租**没补。生产路径下 M82 已让令牌随状态一起消失，
  窗口很窄；但方向不对称。
- **状态**：todo（`RenewLease` 不检查 `status='in_use'`，与 M94 的归还闸方向不对称；**为什么可以留**：生产路径下 M82 已让令牌随状态一起消失，窗口很窄 ⇒ Minor，不进修复轮）

---

## M122 · `leaseFields` helper 与既有三处内联查询重复

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的任务评审（Minor-4）
- **位置**：`internal/pool/sqlite/sqlite_test.go`（新增的 `leaseFields` vs 既有 305/581/616 行的内联 SQL）
- **状态**：todo（`internal/pool/sqlite/sqlite_test.go` 的 `leaseFields` helper 与既有三处内联查询重复；**为什么可以留**：纯测试代码的 DRY，不阻塞任何卡）

---

## M123 · 报告里「既有 41 条 sqlite 测试都先领用再归还」的表述不准确

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的任务评审（Minor-5）
- **位置**：`docs/orchestration/reports/P3-4-task1-report.md`
- **问题**：数字（41 → 46）准确，但「它们都先领用再归还」对**全部** 41 条不成立
  （`TestSetStatus*` 系列根本不领用）。不影响结论。
- **状态**：todo（`docs/orchestration/reports/P3-4-task1-report.md` 里「既有 41 条 sqlite 测试都先领用再归还」的表述对全部 41 条不成立（`TestSetStatus*` 系列根本不领用）；**为什么可以留**：数字（41 → 46）准确、不影响结论 ⇒ 报告是过程产物）

---

## M124 · M82 × `AcquireLease` 的多进程并发行为未实测

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 的任务评审（⚠️ 无法从 diff 判定的项 2）
- **问题**：只能从 SQL 推断「领用时 `status` 与租约字段在**同一个 UPDATE** 里原子落地」，
  **无法从 diff 判定多进程下的实际行为**。
- **建议**：Task 2 上线前做一次**真并发压测**（两个进程同时领同一个号 + 归还）。
- **状态**：todo（M82 × `AcquireLease` 的多进程并发行为**未实测**（只能从 SQL 推断「领用时 status 与租约字段在同一个 UPDATE 里原子落地」）；**为什么可以留**：Task 2 上线前做一次真并发压测即可）

---

## M125 · 「SQL 变异必须保留占位符个数」这条约定只写进了 P3-4 的方案

- **来源卡**：[P3-4](tasks/P3-4.md) 协调方裁定（方案 §2.2）
- **问题**：§2.2 的约定**只**在 P3-4 的方案/卡片里。**P3-5 及之后的卡**改 SQL 时看不到它
  ⇒ 可能重踩「删占位符 ⇒ 红因错位」的坑。
- **可能的修法**：把这条写进 `docs/orchestration/README.md` 的「硬护栏」一节（一处，全局生效）。
- **状态**：todo（「SQL 变异必须保留占位符个数」这条约定只写进了 P3-4 的方案，P3-5 及之后的卡看不到 ⇒ 可能重踩「删占位符 ⇒ 红因错位」的坑；**为什么可以留**：写进 `docs/orchestration/README.md` 的「硬护栏」一节即可 ⇒ Minor，不进修复轮）

---

## M126 · S6（与既有的 S4）的 `status` 断言是**死断言**

- **来源卡**：[P3-4](tasks/P3-4.md) Task 1 修复轮 1 的 scoped re-review（新增 Minor）
- **位置**：`internal/pool/sqlite/sqlite_test.go` 的
  `TestReleaseLease_FreshAccountWithRealTokenIsRejected`（S6）与
  `TestReleaseLease_FromFreshAccountIsRejected`（S4）
- **问题**：这两个用例里账号初始 `status='fresh'`，而 `ReleaseLease` 传的 `next` **也是** `fresh`
  ⇒ 无论归还成功与否，`a.Status` 必然是 `fresh`
  ⇒ `a.Status != pool.StatusFresh` **永远不可能为真** ⇒ 这条断言**没有鉴别力**。
  对照 S3 的同类断言是**活的**（账号是 `suspect`、`next` 是 `fresh`，
  去掉 M94 的闸后 `suspect` 会被洗回 `fresh` 而被抓到）。
  brief 原文写的就是「status 仍是 fresh」，实施者是照抄的，**不算违规**。
- **可能的修法**：把 `next` 换成 `pool.StatusSuspect`（或 `StatusCooldown`）——
  归还一旦被错误放行，`status` 会被改掉 ⇒ 这条断言就被抓到。
  （注意：`ReleaseLease` 会校验 `next` 在词表里，`suspect` 是合法的。）
- **状态**：todo（S4 / S6 的 `status` 断言是**死断言**（账号初始 `fresh`、传给 `ReleaseLease` 的 `next` 也是 `fresh`）；**为什么可以留**：两条用例的**主**断言（`ErrLeaseLost`）本来就有牙，附带那条空转 ⇒ 把 `next` 换成 `suspect` 即可，属打磨项）
  S6 的**主**断言（`ErrLeaseLost`）本来就有牙，这只是附带的第二条断言空转）

---

## M127 · `pool.Store.AcquireLease` 的契约没写「候选顺序**不**保证保留」

- **来源卡**：[P3-4](tasks/P3-4.md) Task 2 实施者实测发现（协调方裁定）
- **位置**：`internal/pool/store.go` 里 `AcquireLease` 的契约注释；行为在
  `internal/pool/sqlite/sqlite.go` 的 `candidateIDs`（`ORDER BY id`）
- **问题**：`AcquireRequest.Candidates` 的语义只是「**从这些候选里原子地领用一个**」，
  **没有承诺保留传入顺序** —— 存储层会**按 id 重新排序**。
  契约注释里没写这一条 ⇒ **调用方很容易以为「我排好的顺序会被照用」**。
  本卡就是踩了这个坑：原方案把整串候选丢进去 ⇒ **L2（最少使用轮换）直接失效**，
  而且 **M4 变异会变成假证据**（测不出东西却以为测出来了）。
- **当前状态**：本卡已用**私有 `acquireFrom`**（逐个候选领）绕开，方案/卡片/brief 补了 **L21**；
  但**根子在 `store.go` 的契约注释**，别的卡（P3-5、P4 网关）照旧可能踩。
- **可能的修法**：在 `store.go` 的 `AcquireLease` 条目加一句「**候选顺序不保证保留，
  调用方若需要顺序语义请自行逐个领**」。
- **状态**：todo（`internal/pool/store.go` 的 `AcquireLease` 契约没写「候选顺序**不**保证保留」（存储层按 id 重排）⇒ 调用方很容易以为「我排好的顺序会被照用」；**为什么可以留**：P3-4 已用私有 `acquireFrom` 绕开，不影响本卡正确性 ⇒ 归最终整枝评审）
  本卡已绕开，不影响本卡正确性）

---

## M131 · `SchedulerOptions.SuspectWindow` 零覆盖 ⇒ L19 的「嫌疑窗口」半边没有鉴别力

- **来源卡**：[P3-4](tasks/P3-4.md) Task 2 的任务评审（Minor 1）
- **位置**：`internal/pool/lease.go` 的 `if params.SuspectWindow <= 0 { params.SuspectWindow = s.suspectWindow }`
- **问题**：`NewScheduler` 的默认值就是 `DefaultSuspectWindow`（`state.go` 的兜底也是同一个值）
  ⇒ 调度器补齐与不补齐**行为完全相同** ⇒ **把那两行整段删掉，33 条测试依然全绿**。
  L19 的阈值半边有牙（B15/B6 钉住了），**嫌疑窗口半边没有**。
  ⇒ 这是「载荷规则没有鉴别力」，不是泛泛的「覆盖率可以更广」。
- **修法**：加一条 —— 调度器配 `SuspectWindow: 2*time.Minute`，归还 `TriggerForbidden`
  ⇒ 断 `status_until == base+2min`。
- **状态**：fixed（Task 2 修复轮 1，commit `8345edb` —— 新增用例 **D1** `TestScheduler_ReleaseForbiddenUsesSchedulerSuspectWindow`（调度器配 2 分钟、与状态机兜底的 30 分钟不同 ⇒ 才有鉴别力））
  `TestScheduler_ReleaseForbiddenUsesSchedulerSuspectWindow`（调度器配 2 分钟，与状态机兜底的 30 分钟**不同** ⇒ 才有鉴别力）；
  变异 M13（删掉嫌疑窗口补齐整段）⇒ 真红 `status_until = 1796128200, 想要 1796126520`

---

## M132 · L20（零阈值 ⇒ 不封号只累计）没有用例钉住

- **来源卡**：[P3-4](tasks/P3-4.md) Task 2 的任务评审（Minor 2）
- **位置**：`internal/pool/lease.go` 的阈值补齐 + `internal/pool/state.go` 的 `threshold > 0` 守卫
- **问题**：机制是对的（阈值 0 ⇒ 落 `suspect` 不封号），但**没有一条测试直接断**
  「调度器阈值 0 时 403 只累计不封号」⇒ 这条载荷规则**没有鉴别力**。
- **修法**：加一条 —— 调度器 `ForbiddenThreshold: 0`，归还 `TriggerForbidden`
  ⇒ 断 `status == suspect` 且 `forbidden_count == 1`。
- **状态**：fixed（Task 2 修复轮 1，commit `8345edb` —— 新增用例 **D2** `TestScheduler_ReleaseForbiddenZeroThresholdOnlyCounts`（阈值 0、计数起点 2 ⇒ 断 `suspect` + 计数 3））
  `TestScheduler_ReleaseForbiddenZeroThresholdOnlyCounts`（阈值 0、计数起点 2 ⇒ 断 `suspect` + 计数 3）；
  变异 **M14**（调度器把阈值 0 编成 1）⇒ 真红 `Next = "banned", 想要 suspect`。
  ⚠️ 协调方原先要求的变异形式**数学上不可能变红** ⇒ 见 **M138**

---

## M133 · `acquireFrom` 每个候选重算一次 `s.now()`

- **来源卡**：[P3-4](tasks/P3-4.md) Task 2 的任务评审（Minor 3）
- **位置**：`internal/pool/lease.go` 的 `acquireFrom` 循环体内
- **问题**：一次逻辑上的「领用」应当只有一个 now。存储层会 `Truncate(time.Second)`，
  误差被截断 ⇒ **不是 bug**，但语义不干净（同一批候选可能落在两个不同的秒里）。
- **修法**：把 `now := s.now()` 提到循环外。
- **状态**：fixed（Task 2 修复轮 1，commit `8345edb` —— `acquireFrom` 把 `now := s.now()` 提到循环外）

---

## M134 · 测试里有两处不可达的重复断言

- **来源卡**：[P3-4](tasks/P3-4.md) Task 2 的任务评审（Minor 6）
- **位置**：`internal/pool/lease_test.go` 的 A4（`l.Account.ID == id1 || == id3`）
  与 A5（`l.Account.ID == id2`）
- **问题**：前一行已经用 `!=` 断过相等 ⇒ 这两处**永远不成立** ⇒ 纯噪音。
- **修法**：删掉这两行。
- **状态**：fixed（Task 2 修复轮 1，commit `8345edb` —— 删掉 A4/A5 两处不可达断言）

---

## M135 · Task 2 报告 §1.2 / §0 与**订正后**的 brief 对不上

- **来源卡**：[P3-4](tasks/P3-4.md) Task 2 的任务评审（Minor 7）
- **位置**：`docs/orchestration/reports/P3-4-task2-report.md` 的 §1.2（`:152-165`）与 §0/§1.0（`:12`、`:71-76`）
- **问题**：报告写「本实现偏离了参考实现（归还顺序）」，但**brief 在实施者交回之后已被协调方订正**
  ⇒ 实施者的代码与现行 brief **完全一致**，**没有任何偏差**。
  照旧文会让人去追一个不存在的偏差。同样，§0/§1.0 写「L1~L20」，现行 brief 已加 **L21**。
- **修法**：报告里加一句「brief 已于 2026-12-02 订正，§1.2 所述偏差现已被 brief 吸收」，
  并把「L1~L20」改成「L1~L21」。
- **状态**：fixed（Task 2 修复轮 1，commit `412bd3f` —— 报告 §1.2 加订正说明、§0/§1.0 改成 **L1~L21**）

---

## M136 · `Release` 不校验 `lease.Account.ID` 与 `lease.Token` 是同一对

- **来源卡**：[P3-4](tasks/P3-4.md) Task 2 的任务评审（Minor 4）
- **位置**：`internal/pool/lease.go` —— `GetAccount` 用 `lease.Account.ID`，
  `ReleaseLease` 用 `lease.Token`，`SetStatus`/`IncrementForbidden` 又用 `lease.Account.ID`
- **问题**：手工构造的错配 Lease（ID=A + token=B）会让 `ReleaseLease` 释放 B，
  而 `SetStatus`/`IncrementForbidden` 写到 **A** 上。
  正常路径（`Acquire` 返回的那一对）不可达，ABA 场景也被 token 守卫挡住
  ⇒ **只在调用方编程错误时发生**，故列 Minor；但这一层**没有任何交叉校验**。
- **可能的修法**：归还时用**库里现读**到的账号 id 去核对 token 所属，或让 `ReleaseLease`
  返回它实际改动的 id，调度器用**那个 id** 去写状态/计数。
- **状态**：todo（`internal/pool/lease.go` 的 `Release` 不校验 `lease.Account.ID` 与 `lease.Token` 是同一对；**为什么可以留**：正常路径（`Acquire` 返回的那一对）不可达、ABA 场景也被 token 守卫挡住 ⇒ 只在调用方编程错误时发生）

---

## M137 · `Acquire` 撞空后的兜底回收是**全池范围**，且在事务外

- **来源卡**：[P3-4](tasks/P3-4.md) Task 2 的任务评审（Minor 5）
- **位置**：`internal/pool/lease.go` 的 `Acquire` → `s.store.ReclaimExpiredLeases(ctx, s.now())`
- **问题**：调用方只限定了候选 A，`Acquire` 撞空后的兜底回收却会把**全池**过期的 `in_use` 号
  刷回 `fresh`（**含与本次请求无关的号**）。这是 L4 定的行为、参考实现也如此
  ⇒ **不算实现缺陷**，但这是**有副作用的机械动作**，且发生在**事务之外**。
- **可能的修法**：① 改为「只回收候选集合内」；或 ② 挪到后台定时器（P4-1），
  `Acquire` 只做「撞空 ⇒ 直接报错，让上层重试」。
- **状态**：todo（`Acquire` 撞空后的兜底回收是**全池范围**且发生在事务之外；**为什么可以留**：这是 L4 定的行为、参考实现也如此 ⇒ 不算实现缺陷；已作为**下游义务**写进 P3-4 方案 §七 ⇒ 由 P4-1 决定）
  已作为**下游义务**写进 P3-4 的方案 §七「交给下游的义务」表 ⇒ **P4-1 决定**）

---

## M138 · 协调方给 D2 定的变异**在数学上不可能变红**（恒等变换）

- **来源卡**：[P3-4](tasks/P3-4.md) Task 2 修复轮 1 实施者报出的顾虑 1（协调方自己的缺陷）
- **问题**：协调方要求「删掉 `lease.go` 里的**阈值补齐**整段 ⇒ 新用例必须红」。
  但新用例 **D2** 用的调度器阈值**就是 0** ⇒ 删掉补齐之后 `params.ForbiddenThreshold` **仍是 0**
  ⇒ 行为**完全一样**（恒等变换）⇒ **这条变异永远不可能让 D2 变红**。
  这正是硬约束 13（「变异自证要求必须与实现路径自洽」）要防的事：
  **要求一份数学上不存在的证据**，实施者就会被迫交一份假证据。
- **实施者的处理（正确）**：原样跑了那条变异、把**真实的 GREEN 输出**贴进报告，
  并补了一条**真正有牙**的替代变异 **M14**（把「阈值 0」编成「阈值 1」⇒ 403 一次就封号）⇒ D2 真红。
- **裁定**：**采纳实施者的 M14**，并把 M13/M14 写进方案 §六与 brief §三，
  连同「**M14 不能写成删掉补齐**」的告警一起写死。
- **一般化的教训**：**变异要落在「行为会变」的那一侧** ——
  当被测分支的输入值**恰好等于**缺省值时，「删掉补齐」这类变异就是恒等变换。
  下次给实施者指定变异前，协调方**自己先算一遍**这个变异会不会改变可观察行为。
- **状态**：fixed（方案 §六 与 brief §三 已补 **M13/M14** 与告警「M14 不能写成『删掉补齐』」）
  但**这条教训本身**是留给最终整枝评审的：**「变异自证」的指定方式应写进硬护栏**（同 M125 一处）

---

## M128 · `acquireFrom` 逐个领 ⇒ 最坏 N 次 `AcquireLease` 调用

- **来源卡**：[P3-4](tasks/P3-4.md) 协调方裁定（L21）
- **位置**：`internal/pool/lease.go` 的 `Scheduler.acquireFrom`
- **问题**：为保住 L2 的顺序语义，调度器对**每个候选**调一次 `AcquireLease`
  ⇒ 候选越多，事务内的写放大越明显（每次一条 UPDATE）。
  `MaxCandidates` 默认 `<= 0 ⇒ 不限` ⇒ 池子大时**一次取号可能扫全池**。
  好在每次调用都在**同一个事务**里（`_txlock=immediate`）⇒ 对外仍是原子的，
  但事务时长与候选数成正比。
- **可能的修法**：`MaxCandidates` 给个有界默认值（如 32），
  或在 `pickCandidates` 里按 `used_count` 取前 N 就够（轮换只需在「用得最少的一批」里选）。
- **状态**：todo（`acquireFrom` 逐个候选领 ⇒ 最坏 N 次 `AcquireLease` 调用，事务时长与候选数成正比；**为什么可以留**：池子规模当前在百级、可接受；`MaxCandidates` 给有界默认值是后续优化）
  池子规模当前在百级，可接受）

---

## M129 · 「两个调度器抢同一批候选」的并发竞态没有测试

- **来源卡**：[P3-4](tasks/P3-4.md) 协调方验收（M124 同族）
- **位置**：`internal/pool/lease.go` 的 `Scheduler.acquireFrom` / `Acquire`
- **问题**：`acquireFrom` 逐个候选领时，**中途那个候选可能已被别的进程领走**
  ⇒ 继续试下一个（逻辑正确）。但**没有任何测试真的并发过两个 `Scheduler`**。
  现在全靠「`AcquireLease` 内部是原子 UPDATE」这句话撑着，没有实测。
- **建议**：补一条**真并发**测试（两个 `Scheduler` 同时对同一批候选取号）
  ⇒ 断言**同一个号不会被两个持有者同时领到**。
- **状态**：todo（「两个调度器抢同一批候选」的并发竞态没有测试；**为什么可以留**：原子性由存储层的单条 UPDATE 保证，缺的是**实测**而非实现 ⇒ 补一条真并发测试即可）
  原子性由存储层的单条 UPDATE 保证，缺的是实测而非实现）

---

## M130 · 「候选顺序契约」这条约定只写进了 P3-4 的方案/卡片/brief

- **来源卡**：[P3-4](tasks/P3-4.md) 协调方裁定（L21）
- **问题**：L21（候选顺序不保证保留 ⇒ 逐个领）与 M127（契约注释没写）
  目前**只**存在于 P3-4 的方案、卡片与 brief 里。
  **P3-5（批量导入）/ P4（网关）等下游卡看不到它** ⇒ 可能重踩「以为顺序会被保留」的坑。
- **可能的修法**：与 **M125**（「SQL 变异必须保留占位符个数」）一起，
  写进 `docs/orchestration/README.md` 的「硬护栏」一节（一处，全局生效）。
- **状态**：todo（L21「候选顺序不保证保留」与 M127 的契约注释只存在于 P3-4 的方案/卡片/brief 里，P3-5 与 P4 的下游卡看不到；**为什么可以留**：与 M125 一起写进 `docs/orchestration/README.md` 的硬护栏即可）
---

## M139 · 模板轮询**跨批次**会偏斜（每批都从模板 1 开始）

- **来源卡**：[P3-5](tasks/P3-5.md) 协调方裁定（L5 / L16）
- **位置**：`internal/pool/import.go` 的 `prepare`（模板分配）
- **问题**：轮询是**批内**序号 `i % len(templates)` ⇒ 每导入一批都从模板 1 重新开始。
  连续导入 3 批 × 12 条 ⇒ 模板 1 拿到 3 个号，模板 5~12 各 2 个。
  批内是均衡的，**跨批不均衡**。
- **影响**：模板分布只是「多个号共用一条模板」级别的弱信号（`browserfp` 的注释说共用不构成异常），
  且各批之间隔着真实时间，**当前可接受**。
- **可能的修法**：模板池里放一个「上次用到哪条」的游标（存库或存文件），
  或直接改成按 `device_id` 哈希取模板下标（天然跨批均衡且确定）。
- **状态**：todo（`internal/pool/import.go` 的模板轮询是**批内**序号 ⇒ 跨批次会偏斜（每批都从模板 1 开始）；**为什么可以留**：模板分布只是「多个号共用一条模板」级别的弱信号，各批之间隔着真实时间 ⇒ 当前可接受）

---

## M140 · 导入文件里的**未知字段被静默忽略**（字段名拼错 ⇒ 静默变成空值）

- **来源卡**：[P3-5](tasks/P3-5.md) 协调方裁定（L1）
- **位置**：`internal/pool/import.go` 的 `parseRecords`（`json.Unmarshal` 未开 `DisallowUnknownFields`）
- **问题**：把 `email` 拼成 `emial`、把 `device_id` 拼成 `deviceId` ⇒ **不报错**，
  那个字段静默变成零值 ⇒ 要么报「缺少邮箱」，要么**设备 id 被换成新生成的**
  （注册时用的那个设备 id 就丢了，而「注册一套、生图另一套」正是最该避免的）。
- **为什么重要**：这是**静默**降级 —— 导入看起来成功了，画像却没对上。
- **可能的修法**：开 `json.Decoder.DisallowUnknownFields`（代价：导入文件不能带将来新增的字段），
  或至少对「非空但拼不出来」的常见字段名做提示。
- **状态**：todo（导入文件里的未知字段被静默忽略（`json.Unmarshal` 未开 `DisallowUnknownFields`）⇒ 字段名拼错就静默变成零值，设备 id 甚至会被换成新生成的；**为什么可以留**：属**静默降级**，开 `DisallowUnknownFields` 会让导入文件不能带将来新增的字段 ⇒ 归最终整枝评审）

---

## M141 · `PoolAllocator` 不给粘性身份 ⇒ 文件池场景的「一号一出口」只靠**分配那一刻**的去重

- **来源卡**：[P3-5](tasks/P3-5.md) 协调方裁定（L18）
- **位置**：`internal/proxy/alloc.go` 的 `PoolAllocator.Allocate`
- **问题**：文件/API 源没有「身份决定出口」这回事 ⇒ 分配器只返回 `proxy_url`，`proxy_identity` 留空。
  「一号一出口」靠的是 `proxy.Pool.Next` 在**分配那一刻**的出口去重
  （P0-4 的 `UsedIPs` / `usedURLs`）。**换一个池子文件重新导入** ⇒ 同一个代理地址可能
  再被分配给另一个号 ⇒ **两个号共用一个出口 IP**（同一出口上批量注册 ⇒ 批量停用）。
- **为什么重要**：这是用户规格里「每个账号一个 IPv6」这条硬要求在**文件池**模式下的一处松口。
  粘性网关模式（`EmailAllocator`）没有这个问题 —— 身份由邮箱哈希派生，天然稳定。
- **可能的修法**：`PoolAllocator` 把「用过的代理地址」落盘（`proxy` 包已有 `state.go` 的落盘范式），
  导入时读回来当 `UsedIPs`/`UsedURLs`；或直接让 P1-3 的 v6-proxy 粘性身份成为唯一模式。
- **状态**：todo（`internal/proxy/alloc.go` 的 `PoolAllocator` 不给粘性身份 ⇒ 文件池场景的「一号一出口」只靠**分配那一刻**的出口去重，换池子文件重新导入就可能两个号共用一个出口 IP；**为什么可以留**：生产上应以粘性网关为主；把「用过的代理地址」落盘是存储层扩张 ⇒ 归最终整枝评审）

---

## M142 · `ImportResult` 只给 id 列表，不给「id ↔ 行号」的对应

- **来源卡**：[P3-5](tasks/P3-5.md) 协调方
- **位置**：`internal/pool/import.go` 的 `ImportResult`
- **问题**：`IDs` 按写入顺序排，理论上可与记录顺序一一对应，但没有显式给出。
  出了事（某条记录写坏了）要靠猜「第几个 id 是哪一行」。
- **可能的修法**：`IDs` 改成 `[]ImportedAccount{Line int; ID int64}`。
- **状态**：todo（`ImportResult` 只给 id 列表、不给「id ↔ 行号」的对应 ⇒ 出了事要靠猜「第几个 id 是哪一行」；**为什么可以留**：改 `IDs` 的类型是公共 API 变更 ⇒ 归最终整枝评审）

---

## M143 · 记录给的 `device_id` 与**库里**的旧号撞了 ⇒ 报错只有列名，没有行号

- **来源卡**：[P3-5](tasks/P3-5.md) 协调方
- **位置**：`internal/pool/import.go`（批内预检只管批内，`checkBatchDuplicates`）
- **问题**：批内撞了会报「第 N 条与第 M 条的设备 id 相同」；**撞的是库里的旧号**时
  走数据库的 UNIQUE ⇒ 报「第 N 条记录写入失败: 设备 id 已被占用」——
  有行号，但**没有指出库里那条旧号的 id**。
- **可能的修法**：预检阶段对每条记录查一次 `GetAccountByEmail`（或按 device id 查），
  给出「与库里 id=X 的号撞了」。
- **状态**：todo（记录给的 `device_id` 与**库里**的旧号撞了 ⇒ 报错只有列名与失败行号，没有指出库里那条旧号的 id；**为什么可以留**：预检阶段多一次按 device id 的查询是存储层契约的扩张）

---

## M144 · **注册链路根本没绑指纹模板** ⇒ 导入时绑的模板与注册时的画像可能不是同一套

- **来源卡**：[P3-5](tasks/P3-5.md) 协调方验收时发现（方案 §七 第 4 条）
- **问题**：P3-5 给账号绑了 `fingerprint_id`，但**注册流程**（`internal/auth` / `internal/prooftoken`）
  用的是 `browserfp.UserAgents` 那个池，**不是** `internal/browserfp` 的模板库
  ⇒ 同一个账号，注册时是一套画像，生图时是另一套。
  `internal/browserfp/templates.go` 的注释自己就写了：「改了模板 → 已绑定的老账号指纹跟着变 →
  同一账号前后指纹不一致(注册一套、生图另一套)→ 比指纹随机更可疑」。
- **归属**：这正是 [P2-9](tasks/P2-9.md)「注册/登录链路也走模板画像」要解决的事。
  **P3-5 不修**（不在交付物里），但它让 P2-9 的必要性上升了一档。
- **状态**：todo（注册链路（`internal/auth` / `internal/prooftoken`）根本没绑指纹模板 ⇒ 导入时绑的模板与注册时的画像可能不是同一套；**归属 [P2-9](tasks/P2-9.md)**，它是 `tier: later`、需要人工提级 ⇒ 本卡不修）

---

## M145 · `cmd/regtest` **不输出 device_id** ⇒ 导入文件里的 `device_id` 字段落不了地

- **来源卡**：[P3-5](tasks/P3-5.md) 协调方验收时发现（方案 §七 第 5 条）
- **问题**：注册流程内部会生成一个 `device_id`（`internal/auth` 里 `cfg.DeviceID` 为空则 `util.NewUUID()`），
  但 `cmd/regtest` **不把它打印出来** ⇒ 运营手上只有邮箱与 token，
  **拿不到「注册时用的那一个设备 id」** ⇒ P3-5 的 L6（沿用注册时的设备 id）在流程上落不了地，
  只能手填或留空（留空 = 导入时另生成一个 ⇒ 回到 M144 那个不一致）。
- **归属**：新建卡 [P3-11](tasks/P3-11.md)「注册结果落盘清单（device_id + 模板 id）」。
- **状态**：fixed（P3-11 已落地 —— `cmd/regtest/manifest.go` 的清单落盘 `email` + `device_id`（`fingerprint_id` 槽位留给 P2-9），`cmd/regtest/main.go` 的 `printTokens` 也会打印设备 id ⇒ 导入文件里的 `device_id` 落得了地）

---

## M146 · 导入解析的单行上限 1MB 是拍的

- **来源卡**：[P3-5](tasks/P3-5.md) 协调方
- **位置**：`internal/pool/import.go` 的 `parseRecords`（`sc.Buffer(..., 1024*1024)`）
- **问题**：1MB 足够放一个账号，但这个数没有依据；超出时 `bufio.Scanner` 会返回
  `bufio.ErrTooLong` ⇒ 被包成「读取导入文件: ...」。
- **状态**：todo（`internal/pool/import.go` 的导入解析单行上限 1MB 是拍的；**为什么可以留**：1MB 足够放一个账号，超出时走 `sc.Err()` ⇒ 属于可接受的边界）
---

## M147 · 协调方给 P3-5 的 brief 里 **L4 与 §4.2 直接冲突**（实施者报出的顾虑 1）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 实施者报出的顾虑 1（**协调方自己的缺陷**）
- **问题**：brief §4.1 给 `ProxyAllocator` 写的注释是
  「**同一 email 重复调用必须给出同一个绑定** —— 身份稳定 ⇒ 出口稳定」，
  而 brief §4.2 的 `PoolAllocator.Allocate` 实现是**顺序发牌**（调一次取一条）——
  **同一个 email 第二次调用会拿到另一条代理**。
  两条要求**同时成立是不可能的**。
- **实施者的处理（正确）**：**没有硬凑**，把冲突原样报给协调方，让协调方裁定 —— 这正是 brief 里
  「与方案不一致的地方写进报告，由协调方裁定」那条要求的用法。
- **裁定**：L4 改写为「**一次性分配器**」：导入时每个账号调**一次**，绑定随账号落库，
  **之后由数据库保证稳定**；`EmailAllocator` **额外**保证「同一 email 多次调用给出同一身份」
  （身份由邮箱哈希派生 —— 粘性网关的性质）；`PoolAllocator` **不**保证跨调用稳定。
  已同步改：方案 §一 L4 行、§4.1 接口注释、§4.2 `PoolAllocator.Allocate` 注释，
  并把全文**重新内联回卡片**、**重新生成两份 task brief**。
- **一般化的教训**：**「稳定」的载体要写清楚是谁在保证** —— 一次性的分配器 + 落库的行，
  和一个有状态的分配器，是两件不同的事；brief 里的契约句必须与参考实现逐字对得上。
- **状态**：fixed（方案 §一 L4 / §4.1 接口注释 / §4.2 `PoolAllocator.Allocate` 注释与两份 brief 均已改（并把全文**重新内联回卡片**、**重新生成两份 task brief**）⇒ L4 改写为「一次性分配器」口径）
  卡片「执行细则」已按订正后的方案重新内联）

---

## M148 · 协调方指定的 M16 变异**期望的红因写错了一半**（实施者报出的顾虑 2）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 实施者报出的顾虑 2（**协调方自己的缺陷**）
- **问题**：brief §六的 M16 写「期望变红 = T1.8 / T1.9」。
  实施者实测发现**只有 T1.8 会红** —— T1.9 的断言是「两个不同 email 拿到**不同**身份」，
  而「随机身份」对两个不同 email **几乎必然不同** ⇒ 即使把分配器改成随机，T1.9 **照样绿**。
  这是硬约束 13（「变异自证的要求必须与实现路径自洽」）的另一种形态：
  **变异能变红，但红因与brief 声称的不是同一个** —— 那份证据是碰巧的，不是证明。
- **裁定**：拆成两条 ——
  **M16**（期望红 = **T1.8**：断言同一 email 两次调用给出**同一个**身份 ⇒ 随机化必红），
  **M16b**（期望红 = **T1.9**：把身份改成**与邮箱无关的恒定值** ⇒ 两个 email 拿到同一身份 ⇒ T1.9 红）。
  方案 §六 已加「⚠️ 2026-12-02 订正」段落说明拆分理由，卡片与 brief 已重新内联。
- **状态**：**fixed**（方案 §六 与两份 brief 均已改）

---

## M149 · `internal/proxy/alloc.go` 的**镜像接口** `proxyAllocator`：裁定保留，但它的注释仍带旧 L4 措辞

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 实施者的顾虑 3（协调方裁定）
- **问题**：实施者在 `internal/proxy/alloc.go` 里**又写了一份** `ProxyAllocator` 的镜像接口
  （方法签名一样、返回基本类型），并用编译期断言
  `_ proxyAllocator = (*EmailAllocator)(nil)` / `(*PoolAllocator)(nil)` 咬住契约。
  实施者问：这份镜像该留还是该删？
- **裁定**：**保留**。理由：① Go 的接口是**结构化**的，镜像是这条「两边互不 import」硬护栏的
  **可执行证据**（删了就没有任何编译期检查防止 `internal/proxy` 漂移出 import 边）；
  ② 它把「这个方法签名必须只用基本类型」这条约定**写在了代码里**。
  **但**：镜像接口的注释是实施者按**旧 L4** 写的
  （「同一 email 重复调用必须给出同一个绑定」）⇒ 与订正后的 L4 冲突（见 M147）
  ⇒ 这是**实现与 brief 不一致**，进修复轮修掉（**不进本清单的待 triage 队列**）。
- **要改的地方**：`internal/proxy/alloc.go` 里 `proxyAllocator` 接口的注释，
  改成与订正后的 L4 一致（一次性分配器 / 数据库保证稳定 / `EmailAllocator` 额外稳定 /
  `PoolAllocator` 不保证跨调用稳定）。
- **状态**：fixed（P3-5 修复轮 3 —— `internal/proxy/alloc.go` 的 `proxyAllocator` 类型注释已改成订正后的 L4 措辞「一次性分配器 / 数据库保证稳定 / `EmailAllocator` 额外稳定 / `PoolAllocator` 不保证跨调用稳定」，账本引用也已从 M147 更新为 M147/M158）
---

## M150 · P3-6 方案里 `PerAccountDelay`「测试置 0」与参考实现**直接矛盾**（协调方预检自查发现）

- **来源卡**：[P3-6](tasks/P3-6.md) —— 协调方**派发前**的预检自查（不是实施者报的）
- **问题**：方案 §一 L11 写「默认 1 秒，可注入，**测试置 0**」，
  §4.1 `QuotaCheckerOptions.PerAccountDelay` 的注释也写「测试置 0」；
  但 §4.1 的 `NewQuotaChecker` 是 `if delay <= 0 { delay = DefaultQuotaDelay }`
  ⇒ **「置 0」根本不是「不延迟」，而是被换成 1 秒**。
  而 T2.11 断言的是「`Sleep` 的时长 **等于 `PerAccountDelay`**」
  ⇒ 测试若按 L11 置 0，断言的是 0、实际记到的是 1 秒 ⇒ **T2.11 必然失败**，
  实施者会以为自己写错了。
- **裁定**：L11 与 §4.1 的注释改成「**置 0 不等于不延迟**；要断言时长就设**非零**值（如 5ms），
  真不等待靠**注入的假 `Sleep` 本身不真等**」；T2.11 的断言行加上同一条告警。
  参考实现**不动**（`delay <= 0 ⇒ 1 秒` 本身是合理的默认值策略）。
- **一般化的教训**：**「零值」在 Go 里不是「未设置」** ——
  任何「零值 ⇒ 取默认」的构造器，都必须在 brief 里说清「想关掉它该怎么写」。
- **状态**：fixed（方案 §一 L11 / §4.1 注释 / §五 T2.11 行已改 —— 明确「**置 0 不等于不延迟**」，要断言时长就设非零值；参考实现**不动**）
  参考实现重新编译验证 `go build` / `go vet` / `gofmt` 全过；卡片已重新内联）

---

## M151 · P3-6 的 M11 变异**按原样的 T2.12 写就变不红**（协调方预检自查发现）

- **来源卡**：[P3-6](tasks/P3-6.md) —— 协调方**派发前**的预检自查
- **问题**：M11 变异是「拿掉 `Sweep` 循环体里的 `ctx.Err()` 检查」，期望 T2.12 变红。
  但按 T2.12 原来的写法（「ctx 取消 ⇒ `Sweep` 返回 `ctx.Err()`」），**怎么写都可能不变红**：
  - 若在**调用 `Sweep` 之前**取消 ctx ⇒ `ListAccounts(ctx)` 先失败
    ⇒ 根本走不到循环里那行检查 ⇒ 变异前后返回值一样；
  - 若假 `Sleep` 在取消时**返回 `ctx.Err()`** ⇒ 变异下错误仍从 `Sleep` 冒出来 ⇒ 照样不变红。
- **裁定**：方案 §五 新增「**T2.12 的取消时机**」小节，把写法钉死 ——
  **账号数 ≥ 2 + 假 prober 在第一次被调用时取消 ctx + 假 `Sleep` 忽略 ctx（固定返回 nil）**；
  并把两条「错误写法」明写出来。M11 那行也加同样的告警。
  （顺带把 T2.13 的「假 `Sleep`」措辞订正：`Run` 的循环由 **ticker（`c.interval`）**驱动，
  **不是**由 `Sleep` 驱动 ⇒ 用短的真实 `Interval`，由 report 回调在第 2 次被调用时 cancel。）
- **一般化的教训**：**「拿掉一行检查」这类变异，只有在用例真的把那行代码走到时才有意义** ——
  写变异表时要把「用例怎么走到那一行」一起想清楚（这是 M138 / M148 的同族教训）。
- **状态**：fixed（方案 §五新增「**T2.12 的取消时机**」小节 + T2.11 / T2.12 / T2.13 三行 + §六 M11 行已改（并把两条「错误写法」明写出来））
  卡片已重新内联）
---

## M152 · 镜像接口 `proxyAllocator` 的保护范围被**报告说过头了**（真正的跨包断言留给 Task 2）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 任务评审的 Minor 2
- **问题**：实施者报告 §2.2 / §5.2 说镜像接口「把『Task 2 定义的 `pool.ProxyAllocator` 与 proxy 侧的签名会不会漂』
  从运行期问题变成编译期问题」。**说过头了** —— 镜像接口**定义在 `internal/proxy` 包内**、
  断言的是 proxy 侧自己的类型 ⇒ 它只能挡住 **proxy 侧**的方法签名漂移；
  **pool 侧改了签名，proxy 包不会编译失败**。
- **裁定**：镜像接口**保留**（它锁住 proxy 侧，仍然有价值，且不新增 import 边）；
  报告措辞改成「只锁住 proxy 侧」。**真正的跨包护栏**放在 Task 2 ——
  `internal/pool/import_test.go`（`package pool_test`）可以 import `internal/proxy`
  而**不产生循环**（`internal/proxy` 不 import `internal/pool`），在那里写
  `var _ pool.ProxyAllocator = (*proxy.EmailAllocator)(nil)` 才是有效的跨包断言。
- **状态**：**fixed**（报告措辞在修复轮 1 里改；跨包断言写进 Task 2 的 brief）

---

## M153 · T1.11 的断言**对任何实现都不可能失败**（装了个假的「验过口令不泄漏」的招牌）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 任务评审的 Minor 3
- **位置**：`internal/proxy/alloc_test.go` 的 `TestEmailAllocator_ConfigErrorDoesNotLeakToken`
- **问题**：`NewStickyProvider` 的错误路径顺序是
  `Normalize(endpoint)` → `renderIdentity` → `ApplyCredentials`，
  而 `Token` 字段**只参与第三步**。T1.11 用「少端口的 endpoint」触发的是**第一步**的错误，
  那时 token 根本没进过任何数据结构 ⇒ `strings.Contains(err.Error(), token)` **恒为 false**
  ⇒ **这条断言对任何 `EmailAllocator` 实现都是绿的**，没有判别力。
  它给人「口令泄漏这条路验过了」的安全感，实际没验到。
- **裁定**：**授权进修复轮 1**（不按 Minor 留在清单里）——
  理由：这条测试的**存在意义**就是「口令不进错误文本」，
  一条恒真的断言比没有这条测试更坏（它把没验过的东西说成验过了）。
  改法：endpoint 改成**内嵌凭据**且解析失败的形态
  （如 `http://user:<token>@127.0.0.1:not-a-port`），断言错误文本**既不含** token
  **也不含** `user:` 这一段凭据；并用新增的 **M19**（把 `parseReason` 改成直接返回 `err.Error()`）
  证明它**有牙**：那条变异下 T1.11 必须变红。
- **状态**：**fixed**（方案 §五 T1.11 行 + §六 M19 已改；修复轮 1 执行）

---

## M154 · `renderIdentity` 的错误文本**会把原始邮箱带出来**（配置写错时暴露）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 任务评审的 Minor 4
- **位置**：`internal/proxy/sticky.go` 的 `renderIdentity`
  （`fmt.Errorf("proxy: 身份模板 %q 里有没被替换的占位符(渲染结果 %q)", tmpl, out)`）
- **问题**：`out` 是**渲染结果**。若配置里的 `Identity` 模板写成 `{email}{acc` 这种
  （占位符拼错），`out` 里就有**原始邮箱** ⇒ 邮箱进了错误文本。
  而全局硬约束是「**邮箱一律不进错误文本**」。默认模板 `"{account}"` 不触发，
  ⇒ 属**配置出错时才暴露**的边角，但违反的是硬约束。
- **为什么不在本卡修**：`internal/proxy` 的既有行为不在 P3-5 的交付物里
  （方案「明确不做的事」写了不改 `internal/proxy` 的既有行为）。
- **归属**：新建卡 [P3-12](tasks/P3-12.md)「`renderIdentity` 的错误文本不带邮箱」。
- **状态**：fixed（commit ffd9e7d）—— `renderIdentity` 的错误文本**不再带渲染结果**，只说模板与**未识别的占位符名**（占位符名从**模板**里取，不从渲染结果里取）⇒ 模板写成 `{email}{acc` 这种时原始邮箱不进错误文本；模板本身仍保留（它是配置文本，不含真实邮箱）。

---

## M155 · `UpdateAccount` 的文档注释**没写新增的前置条件**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 任务评审的 Minor 5
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `UpdateAccount` 上方注释
- **问题**：那段注释详列了「不改 forbidden_count / used_count / email / created_at」，
  但**没写**「调用方必须带上非空 `device_id`」。新的 M98 守卫让
  「只想改 token 的调用方」必须先把 device_id 也带回来。
  今天没有生产调用方（全仓非测试调用点为 0）⇒ **零风险**，但注释成本最低。
- **裁定**：**授权进修复轮 1**（一行注释，与同批改动一起提，免得下次再想起来）。
- **状态**：fixed（P3-5 修复轮 1 —— `internal/pool/sqlite/sqlite.go` 的 `UpdateAccount` 注释已补上「**调用方必须带上非空 `device_id`**」这条前置条件（只想改 token 的调用方也得把 device_id 原样带回来））
---

## M156 · T1.11 只覆盖「地址**内嵌凭据**且解析失败」这一种形态（实施者报出的观察）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 1 实施者的顾虑 1
- **问题**：改写后的 T1.11 守的是 `internal/proxy/normalize.go` 里 `parseReason` 这条**既有**逻辑
  （剥掉 `url.Error` 里的地址）。它**间接**也保护了 `ApplyCredentials` 与 `expandBare` 那两条路
  —— 但**只**在「地址内嵌凭据且解析失败」这一种形态下成立。
  若将来有人改 `Normalize`，让它**先 `url.Parse` 成功、再在别处报错**，
  这条测试会**恒绿**（不再有任何凭据进过那条错误路径）。
- **裁定**：**不修**（本轮范围外，且这是**既有**代码的行为，不在本卡交付物里）。
  实施者已把这条边界写进报告 §8.2。
  将来若动 `Normalize` 的错误路径，**必须重看这条测试**。
- **状态**：todo（改写后的 T1.11 只覆盖「地址**内嵌凭据**且解析失败」这一种形态；将来若改 `internal/proxy` 的 `Normalize` 让它先 `url.Parse` 成功再在别处报错，这条测试会恒绿 ⇒ **必须重看这条测试**）

---

## M157 · T1.11 不再单独覆盖「`cfg.Token` 这一个字段泄漏」（实施者报出的观察）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 1 实施者的顾虑 2
- **问题**：改写后的 T1.11 里，endpoint 里的凭据与 `cfg.Token` 是**同一个字符串**。
  这让「文本不含 token」这条断言有了牙，但也意味着这条测试
  **不再单独区分**「凭据是从 endpoint 进来的」与「凭据是从 `cfg.Token` 进来的」——
  端点里的凭据就足以让断言炸。
- **裁定**：**不修**（当前形态已经能抓住「凭据进错误文本」这件事；
  要把两个来源**分开**测，需要另写一条用例，超出本轮授权范围）。
  ⚠️ 将来若给 `ApplyCredentials` 的口令路径补测试，别忘了 `cfg.Token` 这一路。
- **状态**：todo（改写后的 T1.11 不再单独区分「凭据从 endpoint 来」与「凭据从 `cfg.Token` 来」；**为什么可以留**：当前形态已经能抓住「凭据进错误文本」这件事，要分开测需另写一条用例 ⇒ 超出当轮授权范围）
---

## M158 · 契约措辞「error 不得含代理 URL」比实现的实际行为**更严**（scoped re-review 的遗留 Minor 1）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 scoped re-review 的遗留项 1
- **位置**：方案 §一 **L4** 行、§4.1 的 `ProxyAllocator` 文档注释、
  以及 `internal/proxy/alloc.go` 里 `proxyAllocator` 镜像接口的同名注释
- **问题**：契约原文写「返回的 error **不得含代理 URL 与任何凭据**」。
  但 `internal/proxy/probe.go:82` 的探活错误是
  `fmt.Errorf("proxy: probe %s failed: %w", Redact(proxyURL), lastErr)`
  —— `Redact()` 只把**口令**抹成 `xxxxx`，**host 与端口原样保留**
  ⇒ 真实的错误文本里**会**出现一个 URL。
  契约的字面强度**高于**实现的实际行为 ⇒ 方案与代码之间留了一条字面不一致
  （而这正是本卡修复轮 1 刚修掉的那一类毛病：契约固化旧措辞）。
- **裁定**：**协调方在方案层面软化措辞**（这是评审者自己给的建议：
  「更合适的修法是协调方在 L4/方案层面把措辞软化，而不是改代码」）。
  新措辞：**「不得含任何凭据」（口令 / token / 邮箱）；带口令的代理 URL 不许出现，
  但已脱敏的 URL（`Redact()` 把口令抹成 `xxxxx`）是允许的」**。
  ⚠️ **代码行为一个字都不改** —— `Redact` 的行为是对的（口令已经没了）。
  但 `internal/proxy/alloc.go` 的镜像注释**授权进修复轮 2**，
  让代码里写的契约与方案一致（否则代码仍然是旧措辞）。
- **影响面**：L12（导入错误文本规范）原先写「代理 URL 一律不许出现」，
  比 L4 更严 ⇒ **同批订正**（见 M159）。全局约束里那条「代理 URL 也不许进错误文本」
  也一并改成「**带口令的**代理 URL 不许进错误文本」。
- **状态**：fixed（方案 L4 / L12 / 全局约束 / §4.1 注释已订正为「**不得含任何凭据**；带口令的代理 URL 不许出现，但**已脱敏**的 URL 是允许的」；代码行为一个字都不改）
  代码侧 `alloc.go` 的镜像注释在修复轮 2 改）

---

## M159 · `PoolAllocator` 的错误透传路径**没有测试守卫**（scoped re-review 的遗留 Minor 2）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 scoped re-review 的遗留项 2
- **位置**：`internal/proxy/alloc.go` 的 `PoolAllocator.Allocate`
- **问题**：`PoolAllocator.Allocate` 把 `pool.Next` 的错误**原样透传**
  （`return "", "", err`）。真实的 `Prober.Probe` 走 `Redact()`（口令已抹成 `xxxxx`）
  ⇒ 真实路径不漏。但 `PoolConfig.Prober` **明确支持**换成自定义 `ExitProber`，
  而自定义探活器返回的错误文本**不受我们管** ⇒ 它会原样进错误链，
  再被 Task 2 的导入器 `%w` 透传进导入报告。
  T1.11 只覆盖 `EmailAllocator` 的 endpoint 解析失败路径，
  `PoolAllocator` 这条路**既无断言、也无「error 不含凭据」的护栏**。
- **裁定**：**在 `ExitProber` 的接口契约上补一条**（修复轮 2 改 `internal/proxy/probe.go`
  的接口注释）：它返回的 error **不得含凭据**；要带代理地址**必须**先 `Redact()`。
  ⇒ 把洞堵在**接口层**，而不是在调用方。
  ⚠️ **不在 `PoolAllocator` 侧补测试** —— 理由：那只能用一个「假探活器」，
  而假探活器的错误文本是**它自己的**，断言只能验到假探活器，**验不到 `PoolAllocator`**；
  走真探活器则要联网，违反「测试全部离线」的硬约束。
  ⇒ 这类「有牙的守卫」在当前接口形状下**写不出来**，只能靠契约 + 评审纪律。
- **状态**：todo（`internal/proxy/alloc.go` 的 `PoolAllocator` 错误透传路径没有自动化守卫；**部分已修**：修复轮 2 已把「error 不得含凭据」写进 `internal/proxy/probe.go` 的 `ExitProber` 接口契约；**剩下的一半**：自定义探活器的错误文本不受我们管 ⇒ 有牙的守卫在当前接口形状下写不出来（假探活器的错误文本是它自己的，走真探活器要联网）；**为什么可以留**：生产路径走默认 `Prober`（已 `Redact`），`PoolConfig.Prober` 全仓只在测试里被注入）
  残余风险（自定义探活器违约）登记在案，**最终整枝评审 triage**

---

## M160 · `Redact()` 只抹**口令**，不抹**用户名**（M159 的延伸观察）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 scoped re-review 之后协调方自查
- **位置**：`internal/proxy/normalize.go` 的 `Redact`
- **问题**：`Redact(proxyURL)` = `u.Redacted()` ⇒ **只**把 password 换成 `xxxxx`；
  **username 与 host:port 原样保留**。
  粘性网关的用户名是 `acct-<sha256(email)>`（邮箱哈希派生，**不含邮箱**）⇒ 无害。
  但**文件代理池源**若用户名是真实账号名，它会进错误文本。
- **裁定**：**不修**（本卡范围外；真实代理源里用户名长什么样是**运营侧**的事，
  不是代码能替他们决定的）。登记，**最终整枝评审 triage**；
  运营须知里可以补一句「代理用户名本身也是凭据，别用真实账号名」。
- **状态**：todo（`internal/proxy/normalize.go` 的 `Redact()` 只抹口令、不抹用户名；**为什么可以留**：粘性网关的用户名是 `acct-<sha256(email)>`（邮箱哈希派生，不含邮箱）⇒ 无害；真实代理源里用户名长什么样是**运营侧**的事 ⇒ 登记备查）

---

## M161 · 报告 §8.6 **缺贴验收输出**（scoped re-review 的遗留 Minor 4）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 scoped re-review 的遗留项 4
- **问题**：报告 §8.6「验收」一节没有贴出实际命令输出，评审者无法从报告本身核对结论。
- **裁定**：**不修**（报告是**给人看**的过程记录，验收命令由实施者当场跑过、
  评审者也自己重跑过；缺一段贴图不影响代码正确性）。
  改进方向：以后写报告时，验收一节**贴关键输出**。
- **状态**：todo（`docs/orchestration/reports/P3-5-task1-report.md` §8.6 缺贴验收输出；**为什么可以留**：报告是**给人看**的过程记录，验收命令由实施者当场跑过、评审者也自己重跑过）

---

## M162 · T1.11 用**通用子串** `"user:"` 做断言（scoped re-review 的遗留 Minor 3 + 协调方二次发现）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 scoped re-review 的遗留项 3
- **位置**：`internal/proxy/alloc_test.go` 的 `TestEmailAllocator_ConfigErrorDoesNotLeakToken`
- **问题**：`strings.Contains(err.Error(), "user:")` 断言的是**通用子串**
  —— 将来任何英文错误文本里出现 "user:" 都会误炸（比如 "unknown user: ..."）。
  另一头：它比契约**更严**（契约 L4 允许**已脱敏**的 URL，
  而「user:xxxxx」这种形态按契约是允许的）⇒ 测试在守一条契约之外的规则。
- **裁定**：**授权进修复轮 2** —— 断言改成守**带口令的那一整段**
  （`user:<token>`），这样：① 不再是通用子串；② 与契约一致
  （守「凭据不许出现」，不守「用户名不许出现」）。
- **状态**：**fixed**（方案 §五 T1.11 行已改；修复轮 2 执行）
---

## M163 · `ExitProber` 契约里那句「✅ 默认的 `Prober` 已经这么做」**没有自动化守卫**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 2 的 scoped re-review 的 Minor 1
- **位置**：`internal/proxy/probe.go` 的 `ExitProber.Probe` 注释（修复轮 2 新加的那句 ✅）、
  实现点是 `Prober.Probe` 里的 `fmt.Errorf("proxy: probe %s failed: %w", Redact(proxyURL), lastErr)`
- **问题**：修复轮 2 把错误契约写到了**接口**上（这个位置是对的 —— 义务在实现方），
  并顺带给**默认实现**打了一个 ✅：「默认的 `Prober` 已经这么做」。
  但这句 ✅ **没有任何自动化守卫** ⇒ 它是那条契约里**唯一带具体行为承诺**的一句，
  却只靠人读。将来有人把 `Redact(proxyURL)` 改成 `proxyURL`，测试**不会报**，
  口令会直接进错误文本、再被下游 `%w` 透传进导入报告。
- **裁定**：**授权进修复轮 3**。理由：守卫**极便宜且完全离线**
  （死端口 `127.0.0.1:9` + 回显地址也只给 `127.0.0.1`，不触达任何外部域名；
  re-review 已实测可行），而本项目的验收标准是**每条行为承诺都要有带变异的测试**。
  做法：新增 **T1.14**（`TestProber_ProbeErrorDoesNotLeakPassword`）+
  **M20**（把 `Redact(proxyURL)` 改成 `proxyURL` ⇒ 必须变红）。
  ⚠️ **自定义探活器那条守卫不写** —— 实施者的判断成立：假探活器的错误文本是它自己的，
  断言只能验到假探活器；走真探活器则要联网。
  两条兜底方案（`Pool.Next` 出口统一 scrub / 导入器侧过滤）都属**行为变更**，
  留给 Task 2 决策 —— 现状风险不高：`PoolConfig.Prober` 全仓**只在测试里被注入**，
  生产路径走默认 `Prober`（已 `Redact`）。
- **状态**：**fixed**（方案 §五 补 T1.14、§六 补 M20；修复轮 3 执行）

---

## M164 · 报告说「`Redact()` 的行为**没有测试**」—— **不准确**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 2 的 scoped re-review 的 Minor 2
- **位置**：`docs/orchestration/reports/P3-5-task1-report.md` §9.7.2
- **问题**：报告里写「`Redact()` 把口令抹成 `xxxxx`（保留 host 与端口）」这句**本身没有测试** ——
  **不准确**：`internal/proxy/proxy_test.go` 的 `TestRedact_HidesPassword`
  断言的正是 `http://user:xxxxx@1.2.3.4:8080`（口令抹掉、host 与端口保留）。
  实施者把风险**报大了**。
- **裁定**：**授权进修复轮 3** 改准（报告是给人看的过程记录，把已有的守卫说成没有，
  会让后来的人重复去补 —— 或者反过来不敢信已有的测试）。
- **状态**：fixed（P3-5 修复轮 3 —— 报告 §9.7.2 的「`Redact()` 的行为**没有测试**」已改准：`internal/proxy/proxy_test.go` 的 `TestRedact_HidesPassword` 断言的正是 `http://user:xxxxx@1.2.3.4:8080`）

---

## M165 · 报告说注释与方案「**一字不差**」—— **不准确**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 2 的 scoped re-review 的 nit 1
- **位置**：报告 §9.1
- **问题**：报告写「与订正后方案 §4.1 的 `ProxyAllocator` 注释**一字不差**」。
  re-review 逐行比对后：第 2~5 行**字节级一致**，**只有第 1 行不同**
  （方案写「实现方必须保证返回的 error 里不含任何凭据」，
  代码写「返回的 error **不得含任何凭据**」—— 语义等价），
  另外**放置位置**也不同（方案：一次性契约在方法级、错误契约在类型级；
  镜像侧：类型级=一次性契约、方法级=错误契约）。两组语句都在、**不矛盾**，
  但确实不是「一字不差」。
- **裁定**：**授权进修复轮 3** 改准（代码**无缺陷**，是报告的措辞过头了）。
- **状态**：fixed（P3-5 修复轮 3 —— 报告 §9.1 的「与订正后方案 §4.1 的注释**一字不差**」已改准：第 2~5 行字节级一致，只有第 1 行语义等价且放置位置不同）

---

## M166 · `alloc.go` 类型级契约注释的账本引用**没更新到 M158**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 2 的 scoped re-review 的 nit 2
- **位置**：`internal/proxy/alloc.go` 的 `proxyAllocator` 类型注释
  （「⚠️⚠️ **契约(订正后的 L4,账本 M147)**」）
- **问题**：L4 的措辞本轮已被 **M158** 二次订正，而注释还只引 M147
  ⇒ 读者会以为「L4 就是当前那段文本」。
- **裁定**：**授权进修复轮 3**（一行注释）。
- **状态**：fixed（P3-5 修复轮 3 —— `internal/proxy/alloc.go` 的 `proxyAllocator` 类型注释的账本引用已从 M147 更新为 **M147/M158** ⇒ 读者不会以为「L4 就是当前那段文本」）

---

## M167 · T1.11 的两条断言有**包含关系**（第二条被第一条蕴含）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 2 的 scoped re-review
  （实施者顾虑 2 ⇒ 评审者判定「表述冗余，不构成缺陷」）
- **问题**：`strings.Contains(err, token)` **蕴含** `strings.Contains(err, "user:"+token)`
  ⇒ 第二条**永远不会**在第一条绿的时候单独变红 ⇒ 它不是「第二条独立防线」。
  代价只是**给人「多验了一条」的错觉**。实施者已在报告 §9.7.3 点破，
  但**测试文件本身**没写这层关系 ⇒ 只读测试的人仍可能误会。
- **裁定**：**授权进修复轮 3** —— 在 `alloc_test.go` 的第二条断言旁补一句注释
  （「这条被上一条蕴含，是把契约那句话钉住的冗余断言，不是第二条独立防线」）。
  **测试本身不改**（评审者明确说它无害）。
- **状态**：fixed（P3-5 修复轮 3 —— `internal/proxy/alloc_test.go` 的第二条断言旁补了注释，说明它被上一条蕴含、是钉住契约那句话的**冗余断言**而不是第二条独立防线；测试本身未改）
---

## M168 · `probeOnce` 里**第二条** `Redact` 出口没有自动化守卫（且报告给的理由**不成立**）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 3 的 scoped re-review 的新 Minor 1
- **位置**：`internal/proxy/probe.go` 的 `probeOnce`：
  `fmt.Errorf("proxy not applied (want %s, got %q)", Redact(proxyURL), Redact(got))`
- **问题**：这与 `probe.go:90`（`Prober.Probe` 的那条出口）是**同等级**的凭据泄漏面 ——
  今天两处都写对了（`Redact` 都在），但 `probe.go:90` 那条在修复轮 3 补上了 T1.14 守卫，
  **这条没有**。将来有人把这里的 `Redact(proxyURL)` 改成 `proxyURL`，口令会原样泄漏。
- ⚠️ **实施者报告 §10.7 给的理由「要触发它得真挂一个 HTTP 代理 ⇒ 要么联网、要么造假探活器」是错的**：
  re-review 实测**完全离线**就能触发 —— 上游 tls-client 的 `SetProxy` 解析失败会**静默回退直连**
  ⇒ `GetProxy()` 返回空 ⇒ 必然不等 ⇒ 直接命中这条分支。
  可用的两个 URL 形态（都不触网）：
  - `ftp://user:<占位口令>@127.0.0.1:8080`（不支持的 scheme）
  - `http://user:<占位口令>@127.0.0.1:not-a-port`（非法端口）
- **裁定**：**不修**（**Minor**，不阻塞 Task 1 置 done）。
  理由：① 今天**没有实际泄漏**（两处 `Redact` 都在）；② 缺的是「防未来误改」的护栏；
  ③ 本卡已在修复轮 3 收尾，再开一轮只为一处护栏不划算。
  ⇒ 登记进账本，**最终整枝评审 triage**（配方已由 re-review 给出，照做即可：
  补一条离线测试，变异 `Redact(proxyURL)` → `proxyURL` 即红）。
- **状态**：todo（`internal/proxy/probe.go` 的 `probeOnce` 里**第二条** `Redact` 出口没有自动化守卫（`probe.go:90` 那条有 T1.14）；**为什么可以留**：今天两处 `Redact` 都在 ⇒ **没有实际泄漏**，缺的是「防未来误改」的护栏；配方已由复审给出（补一条离线测试 + 变异））

---

## M169 · T1.14 里的 `httptest` server 是**装饰性冗余**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 3 的 scoped re-review 的新 Minor 2
- **位置**：`internal/proxy/probe_test.go` 的 `httptest.NewServer(...)`
- **问题**：客户端先 CONNECT 到死端口 `127.0.0.1:9` 就被拒 ⇒ **那个 server 永远收不到请求**；
  它唯一的作用是给 `Prober.URLs` 一个「合法、离线、必然失败」的地址。
  ⇒ 用 `http://127.0.0.1:1/` 这样的字面量就够。
  （实施者已在报告 §10.1 里如实说明了这一点。）
- **裁定**：**不修**（形态仍满足「完全离线」的硬约束，且 server 的存在**可读性更好**）。
  ⇒ 登记，**最终整枝评审 triage**。
- **状态**：todo（`internal/proxy/probe_test.go` 里 T1.14 的 `httptest` server 是装饰性冗余（客户端先 CONNECT 到死端口就被拒）；**为什么可以留**：形态仍满足「完全离线」的硬约束，且 server 的存在**可读性更好**）

---

## M170 · 上游 tls-client 若换成**真实 logger**，原始代理 URL（含口令）会进日志

- **来源卡**：[P3-5](tasks/P3-5.md) Task 1 修复轮 3 的 scoped re-review 的**范围外观察**
- **位置**：上游 `tls-client` 的 `newConnectDialer`（URL 解析失败时返回的错误文本形如
  ``invalid url `http://user:pass@host` ``，**含原始凭据**），
  以及 `SetProxy` 会把它交给 `logger.Error("failed to apply new proxy…: %v")`
  与 `logger.Debug("proxy url %s supplied…")`（后者直接打印**原始代理 URL**）。
- **今天的状况**：本仓库 `internal/httpclient/bogdanfinn/tls_client.go:29` 用的是
  `tls_client.NewNoopLogger()` ⇒ **没有输出、没有泄漏**；
  且上游 `SetProxy` 的回滚逻辑让那个错误**不会**进入我们自己的错误文本
  （`probe.go:103` 的 `set proxy: %w` 分支近乎不可达）。
- **风险**：一旦有人换成真实 logger，原始代理 URL（含口令）会进日志。
- **裁定**：**本卡不修**（不在交付物里，本卡也没碰 `bogdanfinn`）。
  ⇒ 登记，**最终整枝评审 triage** —— 那里正是该问「`NewNoopLogger()` 是不是应该钉死」的地方。
- **状态**：todo（上游 `tls-client` 若换成**真实 logger**，原始代理 URL（含口令）会进它的日志；**为什么可以留**：本仓 `internal/httpclient/bogdanfinn/tls_client.go` 用的是 `tls_client.NewNoopLogger()` ⇒ 今天没有输出、没有泄漏 ⇒ 换 logger 是独立决定，届时要连带看这条）
---

## M171 · T2.2 的 UUID 生成器形状**测不出 M3**（实施者报出的顾虑 1，协调方裁定采纳）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者的顾虑 1
- **位置**：方案 §五 T2.2 行、§六 M3 行
- **问题**：T2.2 原文写「注入一个返回**固定两个不同值**的 UUID 生成器」。
  若照字面写成「**交替**返回 A / B」：
  - 设备 id = 第 1 次的值 = A；
  - 会话 id = 第 2 次的值 = B ≠ A ⇒ 断言照样成立；
  - **M3**（`newSessionID` 去掉「与设备 id 比较」，直接返回第一次生成的值）下
    会话 id 仍是 B（**第 2 次**调用）⇒ **测试照样绿** ⇒ **M3 测不出来**。
  ⇒ 这是账本 **M138** 的老教训（变异自证必须与实现路径自洽）在 Task 2 的复现。
- **裁定**：**采纳实施者的加强** —— 生成器固定返回
  `["same-value", "same-value", "second-value"]`（**前两次同值、第三次另一个值**）：
  - 设备 id = `same-value`（第 1 次）；
  - 会话 id 的候选依次是第 2 次（`same-value`，撞 ⇒ 被拒）、第 3 次（`second-value`）⇒ 取它；
  - **M3** 下会话 id = 第 2 次的值 = `same-value` = 设备 id ⇒ **变红** ✅。
  ⚠️ 这**不违反** T2.2 原文（「固定两个不同值」= 两个**不同**的值；「`session_id` 是第二个值」
  = 第二个**不同的**值）—— 原文只是**不够具体**，钉死后反而更准。
- **状态**：**fixed**（方案 §五 T2.2 行已钉死形状；实施者已按此实现并自证 M3 变红）

---

## M172 · M10 / M15 的**红因**与方案表里写的不一样（实施者报出的顾虑 3）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者的顾虑 3
- **位置**：方案 §六 M10 / M15 行
- **问题**：两条变异**都真的变红了**，但红因与表里写的不是同一处：
  - **M10**（去掉批内重复预检）：表里写「**行号消失**」；实测是
    **与失败行相撞的那一条**的行号消失，**失败行自己的行号仍在**
    （导入器的包裹文案「第 N 条记录写入失败」带着它）。
  - **M15**（去掉空行过滤）：表里写「`Imported` 多了 1，或报『缺少邮箱』」；
    实测空行在 **JSON 解析那一步**就炸了 ⇒ 报「第 N 行不是合法的 JSON」。
- **裁定**：**订正方案措辞**（不是改实现，也不是逼实施者交一份交不出来的证据）。
  依据是硬约束 #13：**变异能红，但红因与表里写的不一致时，要改的是表**。
  ⇒ M10 / M15 两行改成实测的准确红因。
- **状态**：**fixed**（方案 §六 M10 / M15 行已订正）

---

## M173 · 变异还原命令 `git checkout -- <未跟踪文件>` 是**空操作**（实施者报出的顾虑 4）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者的顾虑 4
- **位置**：方案 §Task 2 的 Step 5
- **问题**：`git checkout -- internal/pool/import.go` 在**提交之前**是**空操作** ——
  那时 `import.go` 还没被跟踪，`git checkout` 拿它没辙 ⇒ 变异**还原不掉**
  ⇒ 后面跑的测试跑的是**改坏的**实现。
  本卡的实施者改用「留一份 pristine 副本 + `cp` 回去 + `md5sum` 校验」绕过了。
- **裁定**：**订正方案**（Step 5 加一条注：还原命令的适用范围与两种正确做法）。
  这条对**后续每一张卡**都成立 —— 凡是「变异一个还没被跟踪的新文件」的卡都会踩。
- **状态**：**fixed**（方案 §Task 2 Step 5 已加注）

---

## M174 · L10 / L11 两条硬约束此前**只有注释里的承诺**，没有自动化守卫（实施者自加的 2 条测试）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者的顾虑 2
- **位置**：`internal/pool/import_test.go` 的
  `TestImport_ProxyAllocationHappensOutsideTransaction`（守 L11）与
  `TestImport_UsesExactlyOneTransaction`（守 L10）
- **问题**：方案 §一 **L11**（代理分配全部在事务之外）与 **L10**（整批一个事务）
  是**硬约束**，但方案 §五 的 23 条测试里**没有任何一条**守它们 ——
  只有 §4.1 的**注释**在承诺。
  实施者自加了 2 条守卫并**自证它们有牙**。
- **裁定**：**采纳**（超出方案 23 条，但补的是两条硬约束的**自动化守卫**，
  与账本 **M163** 的判断同构：「注释里的承诺不能只靠人读」）。
  ⇒ 方案 §五 补 **T2.24 / T2.25** 两行。
- **状态**：**fixed**（方案 §五 已补 T2.24 / T2.25；实施者已实现并自证）
---

## M175 · T2.13「整批回滚」的断言**恒真**（重复邮箱放在了第一条）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 任务评审的 **Important 2**
- **位置**：`internal/pool/import_test.go` 的 `TestImport_DuplicateEmailInDB_RollsBackWholeBatch`
- **问题**：T2.13 原文写「先插一条邮箱 X；再导入 2 条（含 X）⇒ 第二条没被写进去」。
  实施者把 **X 放在第一条** ⇒ 失败发生在事务的**第一次** INSERT ⇒
  库里本来就没东西可回滚 ⇒ 「数量不变」这条断言**恒真**。
  评审者实测：把实现改成「**完全不用事务**」（逐条 `InsertAccount`、遇错即返）
  ⇒ **T2.13 依然绿**（只有 T2.25 红）⇒ 它根本区分不了「回滚了」与「什么都没写」。
  把重复邮箱**挪到第二条** ⇒ 同样的变异下立刻变红 ⇒ **是测试数据的顺序**让它失去了牙。
- **为什么重要**：L10 是硬约束（「任一条失败 ⇒ 全批回滚，不留半批状态」），
  而**「半批状态」这个场景（第一条已写、第二条失败）在导入层一条测试都没覆盖**。
  （真正的回滚语义由 `internal/pool/sqlite` 自己的 `TestWithTx_Rollback` 守着 ——
  评审者把 `runInTx` 改成「出错也 Commit」，sqlite 包立刻红 3 条，**而 `internal/pool` 一条不红**。）
- **裁定**：**授权进修复轮 1**（测试侧改动，不动实现）：
  重复邮箱挪到**第二条**，并断言 `ListAccounts` 数量与导入前**相同**（**第一条也必须被回滚**）。
  ⚠️ **实施者无过** —— 评审者判**brief 的措辞有歧义** ⇒ 方案 §五 T2.13 行已钉死成「重复邮箱在第二条」。
- **状态**：**fixed**（方案 §五 T2.13 行已钉死；修复轮 1 执行）

---

## M176 · 导入的**凭据**落库**零断言** ⇒ 静默丢弃凭据，全套测试照样全绿

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 任务评审的 **Important 1**
- **位置**：`internal/pool/import.go` 的
  `AccessToken: p.rec.AccessToken, RefreshToken: p.rec.RefreshToken,`
- **问题**：**导入器唯一的业务载荷就是凭据** —— 而 25 条测试里**没有一条**断言凭据被落库。
  评审者实测（变异 MUT-A）：把落库那两行改成 `AccessToken: ""` / `RefreshToken: ""`
  ⇒ `go test ./internal/pool/... -count=1` **全绿**。
  连带后果：`refresh_token` 这个 **L1 钉死的字段名**在全仓**一次都没被用过**
  ⇒ JSON tag 拼错（如 `refreshToken`）也不会被发现。
- **裁定**：**授权进修复轮 1**（测试侧）：
  新增 **T2.26**（断言落库账号原样带着 `access_token` / `refresh_token`），
  并让**某条测试数据真的带 `refresh_token` 字段** ⇒ tag 拼错就会红。
- **状态**：fixed（P3-5 修复轮 1 —— 方案 §五 补 **T2.26**（断言落库账号原样带着 `access_token` / `refresh_token`），并让测试数据真的带 `refresh_token` 字段 ⇒ JSON tag 拼错就会红）

---

## M177 · `ImportOptions.Templates` 与 `browserfp.TemplateByID` 是**两套坐标系**（brief 缺陷）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 任务评审的 Minor 3
- **位置**：`internal/pool/import.go` —— 轮询用 `im.opts.Templates`（`import.go:203`），
  记录指定的 id 却按**全局** `browserfp.TemplateByID` 校验（`import.go:211`）
- **问题**：注入一份自定义模板列表时，「轮询得到的 id」与「记录指定的 id」可能来自两套编号体系。
  ⚠️ 评审者判**brief 的 §4.1 参考实现本身就有此缺陷**，实施者照抄**无过**。
- **裁定**：**不改行为，只补注释**（授权进修复轮 1）。
  理由：**模板库是画像的唯一事实源** —— 记录指定的 `fingerprint_id` 必须按**全局库**校验
  （那才是「绑到某个真实模板上」）；注入的 `Templates` 只是**轮询候选集**。
  ⇒ 在 `ImportOptions.Templates` 的注释里写明这条分工（方案 §4.1 已同步）。
  ⚠️ 另一种修法（把 `ImportOptions.Templates` 整个删掉、测试改用全局库）也可行，
  但那会**改掉方案 §4.1 的 API**，且测试要依赖 12 条模板的全局顺序 ⇒ 本轮不选。
- **状态**：**fixed**（方案 §4.1 已补注释；修复轮 1 执行）

---

## M178 · 超长行（>1MB）的报错**没有行号**（与 L1 的理由冲突）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 任务评审的 Minor 1
- **位置**：`internal/pool/import.go` 的 `parseRecords` —— `fmt.Errorf("读取导入文件: %w", err)`
- **问题**：单行超过 `sc.Buffer` 的 1MB 上限 ⇒ 走 `sc.Err()` ⇒ 报错
  `读取导入文件: bufio.Scanner: token too long` —— **没有行号**。
  而 L1 的理由恰恰是「一行坏掉能精确定位到**行号**」⇒ 这条路径上把行号丢了。
  （账本 M146 只记了「1MB 是拍的」，没记「没有行号」。）
- **裁定**：**授权进修复轮 1**（一行改动：`读取导入文件` 带上当前行号）。
- **状态**：**fixed**（方案 §一 L1 已补「任何一行的失败都要带行号」；修复轮 1 执行）

---

## M179 · UTF-8 **BOM** 直接让整批导入失败

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 任务评审的 Minor 2
- **位置**：`internal/pool/import.go` 的 `parseRecords` —— `json.Unmarshal([]byte(text), &rec)`
- **问题**：首行带 BOM（Windows 侧工具导出的 JSONL 很常见）⇒
  `json.Unmarshal` 直接失败 ⇒ 报「第 1 行不是合法的 JSON」⇒ **整批导入失败**。
  本仓 `core.autocrlf=true` 也是 Windows 工作流 ⇒ 不是假想场景。
- **裁定**：**授权进修复轮 1**（一行改动：`strings.TrimPrefix(text, "﻿")`）。
- **状态**：**fixed**（方案 §一 L1 已补；修复轮 1 执行）

---

## M180 · 报告贴的「额外 2 条守卫也有牙」的证据**不可复现**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 任务评审的 Minor 4
- **位置**：`docs/orchestration/reports/P3-5-task2-report.md` §四
- **问题**：报告贴的证据是「把 prepare 挪进事务 ⇒ **两条一起红**、`WithTx` 被调用 2 次」。
  评审者按**最小形态**（prepare 挪进**同一个** `WithTx`）复现 ⇒
  **只有 T2.24 红**，T2.25 仍绿（`WithTx` 只被调 1 次）。
  结论不受影响（两条守卫各自有效、互补），但那条**证据**不可复现。
- **裁定**：**授权进修复轮 1**（把证据改成**可复现**的最小形态，或改成自证两条各自有效的两个变异）。
- **状态**：fixed（P3-5 修复轮 1 —— 报告 §四 的「额外 2 条守卫也有牙」证据已改成**可复现**的最小形态（把 prepare 挪进**同一个** `WithTx`））

---

## M181 · 实施者自报的 6 条风险**没有登记进账本**（brief §七 第 8 条要求）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 任务评审的 Minor 5
- **问题**：brief §七 第 8 条要求「本卡新发现的 Minor 登记进 `docs/orchestration/deferred-minors.md`」，
  而实施者报告 §六 的 6 条风险**一条都没进账本**（账本里只有协调方自己登记的条目）。
- **裁定**：**协调方补登记**（账本是协调方的职责，实施者不该去改）⇒ 拆成 **M182~M187**。
- **状态**：fixed（协调方已把实施者报告 §六 的 6 条风险**补登记**进账本，拆成 M182~M187 —— 账本是协调方的职责，实施者不写账本是对的）

---

## M182 · 真分配器只有**编译期断言**，没有运行时测试

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者报告 §六-1
- **问题**：`proxy.EmailAllocator` / `proxy.PoolAllocator` 只有 **M152 的编译期断言**，
  **没有运行时测试** ⇒ 「导入器对真分配器的行为假设」未被运行时验证。
  ⚠️ 例：`PoolAllocator` 返回的 `proxy_identity` 是**空串** ⇒ 落库 `proxy_identity` 为空
  ⇒ 是否影响下游建客户端？**由 P3-7 / P4-1 负责**。
- **裁定**：**不修**（要真代理/真出口，违反「测试全部离线」）。
  ⇒ 登记，**最终整枝评审 triage**；下游卡（P3-7 / P4-1）建客户端时要认这条。
- **状态**：todo（真分配器（`proxy.EmailAllocator` / `proxy.PoolAllocator`）只有**编译期断言**、没有运行时测试；**为什么可以留**：要真代理/真出口就违反「测试全部离线」⇒ 只能靠契约 + 评审纪律；下游卡（P3-7 / P4-1）建客户端时要认这条）

---

## M183 · 大批量 / 长文件的导入没有压测

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者报告 §六-2
- **问题**：没压测（例如 1 万条 JSONL）。已知边界：单行上限 1MB（超了走 `sc.Err()`
  ⇒ **原来没有行号**，已由 **M178** 修掉）；事务内逐条 `InsertAccount` 在 SQLite 上够用，
  但大批量下的耗时 / 锁持有时间未测。
- **裁定**：**不修**（本卡范围外；SQLite 的批量写入性能是 P5-1「分布式存储选型」的输入之一）。
  ⇒ 登记，**最终整枝评审 triage**。
- **状态**：todo（大批量 / 长文件的导入没有压测；**为什么可以留**：SQLite 的批量写入性能是 P5-1「分布式存储选型」的输入之一 ⇒ 本卡范围外）

---

## M184 · 失败路径上 `ImportResult` 的形状**没有单独断言**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者报告 §六-3
- **问题**：失败时返回**零值** `ImportResult{}`（不含部分成功的 id）；
  T2.12 / T2.13 间接覆盖了「库里没东西」，但「`IDs` 为空」这一点**没有单独断言**。
- **裁定**：**不修**（现状正确；补一条断言的收益很低）。
  ⇒ 登记，**最终整枝评审 triage**。
- **状态**：todo（失败路径上 `ImportResult` 的形状（`IDs` 为空）没有单独断言；**为什么可以留**：现状正确（返回零值），补一条断言的收益很低）

---

## M185 · 批内邮箱撞车时**报错里只有邮箱已存在，没有行号**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者报告 §六-4
- **问题**：导入器**不做**批内邮箱预检（L8 注：归一化函数在 `internal/pool/sqlite` 里是私有的，
  不复制一份到 `internal/pool`）⇒ 批内两个「大小写不同的同一邮箱」要等数据库的 UNIQUE 报错
  ⇒ 报错**看不出是哪两条撞的**（只有包裹文案里的失败行号）。
  这是方案的**既定取舍**，但用户体验较差。
- **裁定**：**不修**（L8 已定；复制归一化规则到 `internal/pool` 会漂 —— 见 L8 注的理由）。
  ⇒ 登记，**最终整枝评审 triage**。
- **状态**：todo（批内邮箱撞车时错误里只有「邮箱已存在」没有行号；**为什么可以留**：L8 已定（归一化函数在 `internal/pool/sqlite` 里是私有的，复制一份到 `internal/pool` 会漂）⇒ 是方案的**既定取舍**）

---

## M186 · 落库的凭据空串 vs NULL：导入过的号与手工插的号**无差别**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者报告 §六-5
- **问题**：导入器原样传空串给 `InsertAccount`，存储层 `nullString` 把空串转成 NULL。
  往返一致，但「导入过的号」与「后来手工插的号」在 NULL/空串上**无差别** —— 符合预期，只是记一笔。
- **裁定**：**不修**（符合预期）。⇒ 登记，**最终整枝评审 triage**。
- **状态**：todo（导入的凭据空串 vs NULL：导入过的号与手工插的号在库里**无差别**；**为什么可以留**：符合预期（往返一致），只记一笔）

---

## M187 · 「导入 → 建客户端 → 发请求」的端到端链路未验证

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 实施者报告 §六-6
- **问题**：按方案范围外处理，没有拿真账号跑一遍导入。
  ⇒ 「导入 → 建客户端 → 发请求」的端到端链路未验证。
- **裁定**：**不修**（会消耗真实凭据与额度 ⇒ 归 **P2-7** 那类 `human` 卡）。
  ⇒ 登记，**最终整枝评审 triage**。
- **状态**：todo（「导入 → 建客户端 → 发请求」的端到端链路未验证；**为什么可以留**：会消耗真实凭据与额度 ⇒ 归 [P2-7](tasks/P2-7.md) 那类 `human` 卡）

---

## M188 · 若干**弱 / 恒真**断言（评审者点名）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 任务评审的 Minor 6
- **位置**：`internal/pool/import_test.go`
  - **T2.19**「什么都没写」：空输入下**本就无物可写** ⇒ 断言空转。
  - **T2.17**「不含任何邮箱」：输入里**根本没有邮箱**（那条记录就是缺邮箱）⇒ 断言空转。
  - **T2.16** 只断言了行号，**没断言「什么都没写」**。
  - T2.4 / T2.5 依赖真 `util.NewUUID` 的随机性（**可接受**，不判为缺陷）。
- **裁定**：**不修**（评审者明确说「不构成缺陷，但应登记」）。
  ⇒ 登记，**最终整枝评审 triage** —— 若将来要收紧，优先收紧 T2.17（让它带一个**别的**邮箱进去）。
- **状态**：todo（若干**弱 / 恒真**断言（T2.19「什么都没写」在空输入下空转、T2.17「不含任何邮箱」输入里本就没有邮箱、T2.16 没断言「什么都没写」）；**为什么可以留**：评审者明确说「不构成缺陷，但应登记」）
---

## M189 · T2.26 的「等值断言」分不清「原样落库」与「写死成同一个常量」

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 1 的 scoped re-review 的 Minor **N-1**
- **位置**：`internal/pool/import_test.go` 的 `TestImport_PersistsCredentials`
- **问题**：测试的**输入值恰好就是**那个常量 ⇒ 把实现改成
  `AccessToken: "test-access-token"` / `RefreshToken: "test-refresh-token"`（**写死**）
  ⇒ **全套测试全绿**。
  ⇒ 报告与卡片里「断言到具体值 ⇒ 不是恒真」这句**说过头了**。
  连带：报告称「T2.18 的断言 + T2.26 一起抓到 tag 拼错」——
  实测 **T2.18 抓不住**（tag 错 ⇒ 值根本没进 record ⇒ 那条断言空转），**只有 T2.26 抓得住**。
- **裁定**：**授权进修复轮 2**（测试侧，两行）：
  T2.26 导入**两条**带**不同值**的记录（`token-A` / `token-B`），**分别**断言落库值
  ⇒ 写死常量的实现至少有一条会红。
  报告里两处措辞一并改准。
- **状态**：**fixed**（方案 §五 T2.26 行已钉死；修复轮 2 执行）

---

## M190 · 名义「1MB 上限」与实际行为**差 1 字节**（恰好 1MB 会被拒）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 1 的 scoped re-review 的 Minor **N-2**
- **位置**：`internal/pool/import.go` 的 `sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)`
  与它上面「一行最多 1MB」的注释
- **问题**：实测行长 **1048575 字节 OK**、**1048576 字节（恰好 1MB）就被拒**
  （`bufio.Scanner: token too long`）—— bufio 要留判定边界的余量
  ⇒ **实际可用上限是「严格小于 1MB」**。
  实施者自报的风险 1 写的是「恰好等于上限的行**未测**」，实测是「**恰好等于上限会被拒**」。
- **裁定**：**授权进修复轮 2**（**只改注释**：改成「一行**不到** 1MB」并写明原因）——
  改**上限值**属于行为变更，不在本轮授权范围。
- **状态**：**fixed**（方案 §4.1 的注释已改；修复轮 2 执行）

---

## M191 · 没有测试守住「BOM 只从第一个非空行剥」

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 1 的 scoped re-review 的 Minor **N-3**
- **位置**：`internal/pool/import.go` 的 BOM 剥离（`firstContent` 那段）
- **问题**：当前行为是**对的**（中间行的 BOM 不剥 ⇒ 仍报「第 N 行不是合法的 JSON」，
  **不掩盖**数据损坏），但**没有任何测试守这条边界**
  ⇒ 实测把剥离改成「**每行都剥**」⇒ **全套测试仍全绿**。
- **裁定**：**授权进修复轮 2**（在 T2.27 旁边补一条断言：
  「中间行带 BOM ⇒ 必须报「第 2 行不是合法的 JSON」」）。
- **状态**：**fixed**（方案 §五 T2.27 行已补；修复轮 2 执行）

---

## M192 · T2.27 只断言「成功 + 1 条」，没断言**内容**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 1 的 scoped re-review 的 Minor **N-4**
- **位置**：`internal/pool/import_test.go` 的 `TestImport_FirstLineBOMIsTolerated`
- **问题**：一个「把第一个 `{` 之前的内容**全剥掉**」的畸形实现仍会过。
- **裁定**：**授权进修复轮 2**（补一条 `accounts[0].Email == "acct-1@example.invalid"` 之类的**内容**断言）。
- **状态**：**fixed**（方案 §五 T2.27 行已补；修复轮 2 执行）

---

## M193 · 报告 R6 的红因列表**少列一条**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 1 的 scoped re-review 的 Minor **N-5**
- **位置**：`docs/orchestration/reports/P3-5-task2-report.md` 的「R6」节
- **问题**：R6（每条记录各开一个事务）实测 ⇒ **T2.25 红，且 T2.13 也红**（半批状态）；
  报告只贴了 T2.25 ⇒ 应补一句「T2.13 也红 —— 半批状态」。
  （结论不变，反而更强。）
- **裁定**：**授权进修复轮 2**（报告措辞）。
- **状态**：fixed（P3-5 修复轮 2 —— 报告 R6 的红因列表补上了「**T2.13 也红（半批状态）**」，变异汇总表补齐为 T2.2/T2.3/T2.4/T2.5/T2.8）

---

## M194 · 卡片 §五 未收录 **T2.27 / T2.28**

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 1 的 scoped re-review 的 Minor **N-6**
- **问题**：T2.27 / T2.28 是实施者自加的两条守卫（与 T2.24 / T2.25 同款），
  但**卡片里没有** ⇒ 卡片不是「方案全文」的完整账本。
- **裁定**：**协调方补录**（照 M174 的处理：方案 §五 补两行，卡片随重新内联同步）。
- **状态**：**fixed**（方案 §五 已补 T2.27 / T2.28；卡片已重新内联）

---

## M195 · 「第 %d 条记录写入失败」用的是**物理行号**，不是记录序号（预存在）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 1 的 scoped re-review 的 Minor **N-7**
- **位置**：`internal/pool/import.go` 的 `it.line`（物理行号，**空行也计数**）
- **问题**：本轮把「第 2 条」写进了卡片契约（T2.13）与断言
  ⇒ 若导入文件里有空行，「第 N 条」会与「第 N 条**记录**」**错位**。
  属措辞层面的老问题。
- **裁定**：**不修**（改动会波及一批错误文案与断言；本卡范围外）。
  ⇒ 登记，**最终整枝评审 triage** —— 若将来要改，**文案与断言要一起改**。
- **状态**：todo（「第 %d 条记录写入失败」用的是**物理行号**、不是记录序号 ⇒ 导入文件里有空行时会与「第 N 条**记录**」错位；**为什么可以留**：改动会波及一批错误文案与断言 ⇒ 本卡范围外）
---

## M196 · T2.27 的「内容断言」**不是独立的一颗牙**（纵深防御）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 2 的 scoped re-review 的 Minor **M-a**
- **位置**：`internal/pool/import_test.go` 的 `TestImport_FirstLineBOMIsTolerated` 子用例①
  （`Email` / `DeviceID` / `SessionID` 断言）
- **问题**：评审者**诚实**指出：他试过的「把第一个 `{` 之前的内容全剥掉」「剥多一个字节」这类畸形实现
  **都会先被「导入成功」那条断言抓住**（JSON 变畸形 ⇒ 解析失败）
  ⇒ 内容断言**不是独立的一颗牙**。
  但它**不是缺陷** —— 它是把「落库内容对不对」**钉死**的锚点
  （将来若有人改解析 / 字段映射，它会红）。
- **裁定**：**不修**（评审者明确说「不算缺陷，登记即可，不必再改」）。
  ⇒ 登记，**最终整枝评审 triage**。
- **状态**：todo（T2.27 的内容断言**不是独立的一颗牙**（畸形实现会先被「导入成功」那条断言抓住）；**为什么可以留**：评审者明确说「不算缺陷」⇒ 它是把「落库内容对不对」钉死的锚点，登记即可）

---

## M197 · 两条**行为对、测试缺**的边界形态（BOM 在第 2 行 / 首行就超长）

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 2 的 scoped re-review 的 Minor **M-c**
  （实施者自报风险 2 / 3）
- **问题**：两条路径的行为**实测都正确**，但**没有测试**钉住：
  - 「开头有空行、BOM 落在**第 2 行**」⇒ 实测**导入成功（1 条）** ✅（`firstContent` 只剥第一个**非空行**）；
  - 「**首行**就超长」⇒ 实测报「第 **1** 行」 ✅（`line+1` 在 `line == 0` 时算术正确）。
- **裁定**：**不修**（各补 1~3 行断言即可，但评审者建议不必再开修复轮）。
  ⇒ 登记，**最终整枝评审 triage** —— 若要补，这两处最便宜。
- **状态**：todo（两条**行为对、测试缺**的边界形态（BOM 落在第 2 行 / 首行就超长）；**为什么可以留**：实测行为都正确，各补 1~3 行断言即可，但评审者建议不必再开修复轮）

---

## M198 · 1MB 的**边界值**（1048575 / 1048576）没被测试钉住

- **来源卡**：[P3-5](tasks/P3-5.md) Task 2 修复轮 2 的 scoped re-review 的 Minor **M-d**
  （实施者自报风险 4）
- **问题**：实测 **1048575 OK / 1048576 被拒**；注释已写准（「一行**不到** 1MB」）。
  **行为无风险**，只是边界值没被测试钉住。
- **裁定**：**不修**。⇒ 登记，**最终整枝评审 triage**（可选补测）。
- **状态**：todo（1MB 的**边界值**（1048575 / 1048576）没被测试钉住；**为什么可以留**：行为无风险（注释已写准「一行**不到** 1MB」），可选补测）

---

## M199 · P3-6 的**变异还原命令**是空操作 / 会把改动一起退掉（M173 的复现）

- **来源卡**：[P3-6](tasks/P3-6.md)（协调方派发前扫描方案时发现）
- **位置**：方案 §六 开头、Task 1 Step 4、Task 2 Step 7 的还原命令
- **问题**：方案原文统一写「跑完 `git checkout -- <文件>` 还原」，但：
  - Task 2 的 `internal/pool/quota.go` / `internal/pool/imgquota/imgquota.go`
    在**提交之前未被跟踪** ⇒ `git checkout --` 是**空操作** ⇒ 变异**还原不掉**
    ⇒ 后面跑的测试跑的是**故意改坏的实现**；
  - Task 1 的 `internal/pool/sqlite/sqlite.go` / `sqlite_test.go`
    **本次改过**（签名 + 新写的 T1.1~T1.5）⇒ `git checkout --` 把**本次改动一起退掉**
    ⇒ `SetQuota` 的签名与测试对不上 ⇒ **包编译不过**。
  这正是账本 **M173**（P3-5 Task 2 的同类教训）在 P3-6 的复现。
- **裁定**：**订正方案**（不是逼实施者交一份交不出来的证据 ——
  依据硬约束 13「变异自证的要求必须与实现路径自洽」）：
  §六 开头加一段「还原命令的坑」，两处 Step 改成
  「留 pristine 副本 + `cp` 回去 + `md5sum` 校验」，并点名 `git checkout --` 在这两处的具体危害。
- **状态**：**fixed**（方案 §六 / Task 1 Step 4 / Task 2 Step 7 已订正；卡片已重新内联）

---

## M200 · `imgquota` 的**测试夹具**有两个坑（不钉死就拿不到该有的红）

- **来源卡**：[P3-6](tasks/P3-6.md)（协调方派发前核对 `internal/imgapi` 的实际实现时发现）
- **位置**：`internal/pool/imgquota/imgquota_test.go` 的账号夹具
- **问题**：
  - **`session_id` 必须与 `device_id` 不同** —— `imgapi.New` 在 `SessionID` 为空时
    **回落成 `DeviceID`**（`imgapi.go:108-111`），而 `imgquota.NewClient` 走的是
    `id.EffectiveSessionID()`（同一条回落规则）⇒ 若夹具里两者相同，
    变异 **M15**（`imgquota` 不带 `SessionID`）**变不红**；
  - **`proxy_url` 必须留空** —— `imgapi.New` 会把非空 `Proxy` 设成**真代理**
    ⇒ 请求发不到 `httptest` 假服务器 ⇒ 测试以「连不上」失败，而不是断言失败。
- **裁定**：**订正方案**（§五 imgquota 小节加一段「测试夹具的两个坑」，T2.20 行再点一次）。
  这属于**方案缺陷**，实施者照抄无过。
- **状态**：**fixed**（方案 §五 已补；卡片已重新内联）

---

## M201 · `UpdateAccount` 也写**三个额度字段** ⇒ 将来可能把巡检刚写的额度盖回旧值

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 实施者的顾虑 1 / 任务评审的 ⚠️ 2
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `UpdateAccount`
  （`image_remaining = ?, image_reset_at = ?, quota_checked_at = ?`）
- **问题**：`UpdateAccount` 是「整条账号读-改-写」⇒ 将来任何拿旧 `Account` 结构体回写的调用
  （改 token / 改代理 / 改指纹）都会**把巡检刚写进去的额度盖回旧值** ⇒ 「额度用完」的号可能又变成「额度充足」。
  ⚠️ 实施者**主动上报**了这条（他没擅自改 `UpdateAccount` 的行为，做得对）。
- **现状**：全仓**没有** `UpdateAccount` 的**生产调用方**（只有接口声明 `store.go:189` + SQLite 实现 `sqlite.go:355` + 测试）⇒ **暂时不是活的问题**。
- **裁定**：**不修**（本卡范围外；现在改会动到别的卡的地基）。
  ⇒ 登记，**P3-10（额度用尽标记）/ 下游卡建客户端时定口径**：要么给额度字段单独一条更新路径，
  要么在 `UpdateAccount` 的契约里写明「调用方必须带最新的额度字段」。
- **状态**：todo（`internal/pool/sqlite/sqlite.go` 的 `UpdateAccount` 也写三个额度字段 ⇒ 将来任何拿旧 `Account` 回写的调用都会把巡检刚写进去的额度盖回旧值；**为什么可以留**：全仓**没有** `UpdateAccount` 的生产调用方 ⇒ 暂时不是活的问题；已登记给 P3-10 / 下游卡定口径）

---

## M202 · Postgres 路径的 `*int → NULL` 翻译**未经验证**（本仓只有 SQLite）

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 实施者的顾虑 4 / 任务评审的 ⚠️ 3
- **问题**：契约现在写死了「nil 必须落成 SQL NULL（不是 0）」，
  但**只有 SQLite 一份实现**（`modernc.org/sqlite`，纯 Go）⇒ Postgres 实现（若将来上）没人验过。
- **裁定**：**不修**（没有实现可验）。⇒ 登记，**P5-1（分布式存储选型）**时定口径。
- **状态**：todo（Postgres 路径的 `*int → NULL` 翻译未经验证（本仓只有 SQLite 一份实现）；**为什么可以留**：没有实现可验 ⇒ P5-1（分布式存储选型）时定口径）

---

## M203 · `remainingValue` 辅助函数只在一处用、风格不统一

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 任务评审的 Minor 4
- **位置**：`internal/pool/sqlite/sqlite_test.go` 的 `remainingValue`
- **问题**：T1.1 / T1.5 走 `%d` 解引用打印，只有 T1.1 用了这个辅助函数 ⇒ 风格不统一。
  （辅助函数**本身正确**，只改失败信息的呈现，不改判定条件。）
- **裁定**：**不修**（评审者明确说不是缺陷、登记即可）。
  ⇒ 登记，**最终整枝评审 triage**。
- **状态**：todo（`internal/pool/sqlite/sqlite_test.go` 的 `remainingValue` 辅助函数只在一处用、风格不统一；**为什么可以留**：辅助函数本身正确，只改失败信息的呈现，不改判定条件）

---

## M204 · `SetQuota` 的**契约注释**没写「nil 必须落成 SQL NULL」

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 任务评审的 **Important 1**
- **位置**：`internal/pool/store.go` 的 `SetQuota` 契约注释
- **问题**：方案 §一 **L3** 定了「`nil` = 未知 ⇒ **存 NULL**」，但 §二 给的注释原文只写了
  「nil = 未知 / 0 = 用完了」⇒ **没写「实现必须落成 NULL 而不是 0」**。
  未来的 Postgres 实现照契约写就可能把 nil 翻译成 0 ⇒ **「未知」被静默降级成「用完」**。
  ⚠️ 实施者**主动上报**并请协调方裁定（做得好；这是**方案的口径差**，不是实施者的过错）。
- **裁定**：**授权进修复轮 1**（协调方拍板：**要补** —— §一 L3 本来就这么定）。
- **状态**：**fixed**（`store.go` 契约注释已补；修复轮 1 执行）

---

## M205 · 报告里「`*int` 传进驱动不会自动变成 SQL NULL」的**理由是错的**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 任务评审的 Minor 1
- **位置**：`docs/orchestration/reports/P3-6-task1-report.md` §一.2
- **问题**：评审者的探针 F 实测：**直接传 `*int` 也照样是 NULL** ——
  `database/sql` 的默认转换器会**解引用指针**，nil 指针即 NULL。
  ⇒ **代码用 `nullInt` 依然正确**，错的是**报告里的理由**（一个已入库的文档里的错误技术说法）。
- **裁定**：**授权进修复轮 1**（只改报告措辞，不改代码）。
- **状态**：**fixed**（报告已更正；修复轮 1 执行）

---

## M206 · 报告里的**测试条数** 62 / 60 不一致

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 任务评审的 Minor 2
- **位置**：同上报告的 §三（62）与 §八（60）
- **问题**：实测 **60** 条。
- **裁定**：**授权进修复轮 1**（统一成实测值）。
- **状态**：**fixed**（报告已统一；修复轮 1 执行）

---

## M207 · `SetQuota` 实现注释「remaining 传 0」在签名变 `*int` 后**措辞过时**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 任务评审的 Minor 3
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `SetQuota` 实现注释
- **问题**：老措辞来自 `int` 时代（「传 0 是额度用完了」）；新签名下必须能区分
  「传 nil ⇒ NULL」与「传**非 nil** 的 0 ⇒ 0」。
- **裁定**：**授权进修复轮 1**（**只改注释**，一行代码都不动）——
  理由：与 Important 1 在同一处、同一类问题，合并进同一轮最省事。
- **状态**：**fixed**（实现注释已改写；修复轮 1 执行）

---

## M208 · 报告 §八 的 `commit SHA` **只到上一轮** ⇒ 交接链断在半路

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 修复轮 1 的 scoped re-review 的 Minor 1
- **位置**：`docs/orchestration/reports/P3-6-task1-report.md` §八
- **问题**：§八 交接用的 `commit SHA` 只有代码提交 `0b4d2ce`，
  **不含修复轮 1 的契约注释改动**（那在 `e867cfa`）⇒ 照 §八 交接的人会取到**缺 Important 1 修复**的提交。
- **裁定**：**授权进修复轮 2**（只改报告文字）。
  理由：这份报告是本 Task 的**归档证据**且已入库 ⇒ 陈旧的 SHA 会误导下一个读它的人。
- **状态**：**fixed**（§八 与报告头部都补了后续提交；修复轮 2 执行）

---

## M209 · 报告里「账本登记本轮没做……请协调方补登记」**已过时**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 修复轮 1 的 scoped re-review 的 Minor 2
- **位置**：同上报告「修复轮 1」小节末尾
- **问题**：协调方已在 `630c26d` 登记 **M201~M207**（M204 状态已写 `fixed（修复轮 1 执行）`）
  ⇒ 报告里那条待办已经完成，留着会让人以为账本缺条目。
- **裁定**：**授权进修复轮 2**（只改报告文字）。
- **状态**：**fixed**（报告已改为「✅ 已登记（`630c26d`，M201~M207）」；修复轮 2 执行）

---

## M210 · 报告 §八 顾虑 1 的括注「（只有接口声明）」**写窄了**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 修复轮 1 的 scoped re-review 的 Minor 3
- **位置**：同上报告 §八
- **问题**：仓库里还有 SQLite 实现（`internal/pool/sqlite/sqlite.go:355`）⇒ 括注不准确。
  ⚠️ 复审确认**实质主张「无生产调用方」成立**，只是括注写窄了。
- **裁定**：**授权进修复轮 2**（只改报告文字）。
- **状态**：**fixed**（括注已改成「只有接口声明 + SQLite 实现，**无生产调用方**」；修复轮 2 执行）

---

## M211 · 实施者**超出授权**多改了报告的 2 处（同类、零 .go 改动）

- **来源卡**：[P3-6](tasks/P3-6.md) Task 1 修复轮 2 的实施者顾虑 1
- **问题**：修复轮 2 授权改 3 处，实施者改了 5 处（多改的 2 处：§六.1 结尾加「✅ 已在修复轮 1 解决」标记、
  「修复轮 1」小节里**同一处**措辞一并改）。
  理由是「与授权的 3 处属**同一类问题**（报告文字已不反映仓库现状）」。
- **裁定**：**接受**（改动只在这份报告里、只加状态标记与写准括注、**没有改动任何结论**、**零 .go 改动**；
  定向复审确认可接受）。⇒ 登记，作为**流程经验**：报告类文档的「同类订正」可以放宽，
  但**必须只动报告、只加标记、不改结论**，并在回传里**主动说明越界处数**（实施者做到了）。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M212 · brief 漏写：`internal/pool` 下**同包测试的辅助符号已被占用**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的偏离 1
- **问题**：`internal/pool/lease_test.go` 与 `internal/pool/import_test.go` 也是 `package pool_test`，
  且已声明 `baseTime` 与 `newStore` ⇒ 本卡的测试只能改名（`quotaBaseTime` / `newQuotaStore`），
  否则 `go vet` 报 `baseTime redeclared in this block`。
  ⇒ **brief 漏写了这条实现约束**（不是实施者的错）。
- **裁定**：**接受**（只动测试内部辅助符号，不涉接口、不涉测试名与断言内容）。
- **状态**：accepted（只动测试内部辅助符号的改名（`baseTime` → `quotaBaseTime` / `newStore` → `newQuotaStore`），不涉接口、不涉测试名与断言内容 ⇒ 判定接受不修）

---

## M213 · T2.8 / T2.13 的断言**致命性与顺序**被调整

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的偏离 2
- **问题**：按 brief 的原始写法，M6 会先炸在「Sweep 返回了错误」、M12 会先炸在
  「Run 应该返回 `context.Canceled`」⇒ **红因与 §六 描述的对不上**（虽然同样是红）。
  实施者把 T2.8 的 `t.Fatalf` 改成 `t.Errorf`、T2.13 把「轮数」断言排前面。
- **裁定**：**接受**（**断言内容与阈值一个没变**，只改致命性与顺序；依据硬约束 13 ——
  变异要红且**红因对得上**）。⇒ 登记，**最终整枝评审 triage**（若将来统一测试风格）。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M214 · 变异表 **M5 的覆盖面写错**（只覆盖 `Refresh`，却写了 T2.9）

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的偏离 3
- **位置**：方案 §六 的 M5 行
- **问题**：M5 的改法（「`Refresh` 探测失败时也调 `SetQuota`」）**只影响 `Refresh` 那条路径**，
  而 **T2.9 测的是 `Sweep` 的失败路径** ⇒ 只跑 M5 时 **T2.9 不会红** ⇒ 表里写错了。
  实施者**补跑了 M5b**（`Sweep` 的失败分支也写库）⇒ T2.9 变红 ✅。
- **裁定**：**订正方案**（不是逼实施者交一份交不出来的证据 —— 依据硬约束 13）：
  M5 行改成「只覆盖 `Refresh`（T2.3）」，并把 **M5b 正式并入变异表**；
  §六 的条数 16 → **17**；Task 2 Step 7 改成「M3~M16（含 M5b）」。
- **状态**：**fixed**（方案 §六 已订正；卡片已重新内联）

---

## M215 · `imgapi` 的脱敏**不覆盖「裸的、非 JWT 形态」的 token**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的候选 Minor **A**
- **位置**：`internal/imgapi/errors.go` 的 `redactSecrets`（JWT / `Bearer` / 带标签 / cookie / 邮箱 五条规则）
- **问题**：若上游把一个**裸的、不带标签、也非 JWT 形态**的 token 原样回显在响应体里，
  它不会被抹掉 ⇒ 该文本会经 `QuotaFailure.Reason` 进入巡检报告。
- **裁定**：**不是本卡的缺陷** —— ① `internal/imgapi` 的脱敏是**既有取舍**（P2-5 的账本 M46：
  「宁可丢诊断信息，也不能漏凭据」，但覆盖的是**可识别的形态**）；
  ② 真实 access token 是 **JWT 形态** ⇒ 已被 `jwtRe` 覆盖；
  ③ 本卡明文不改 `internal/imgapi`（超范围），且「未知形态的凭据」**没法用正则可靠识别**。
  ⇒ 登记，**P4/P5（巡检报告真正落进日志时）**加一道兜底脱敏。
- **状态**：todo（`internal/imgapi` 的脱敏不覆盖「裸的、非 JWT 形态」的 token；**为什么可以留**：真实 access token 是 JWT 形态（已被 `jwtRe` 覆盖），且「未知形态的凭据」没法用正则可靠识别 ⇒ P4/P5 落巡检报告时在出口加一道兜底脱敏）

---

## M216 · `QuotaFailure.Reason` **原样存 `err.Error()`** ⇒ 「已脱敏」全靠实现方自觉

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的候选 Minor **B**
- **问题**：巡检报告的「已脱敏」承诺**完全依赖 `QuotaProber` 实现方**（契约注释里写死了，
  但契约不是机制）。本卡只有一个实现方（`imgquota`），其风险见 **M215**。
- **裁定**：**不改**（在 `imgquota` 里再写一份脱敏 = **复制安全逻辑** ⇒ 迟早漂；
  而 `internal/imgapi` 的脱敏函数是**未导出**的，桥接包用不上）。
  ⇒ 登记，**P4/P5 落报告时**在**出口**加一道兜底（那时可能有导出的公共脱敏函数）。
- **状态**：todo（`internal/pool/quota.go` 的 `QuotaFailure.Reason` 原样存 `err.Error()` ⇒ 巡检报告的「已脱敏」全靠实现方自觉；**为什么可以留**：在 `imgquota` 里再写一份脱敏就是**复制安全逻辑** ⇒ 迟早漂；`internal/imgapi` 的脱敏函数是未导出的 ⇒ 出口兜底留给 P4/P5）

---

## M217 · 巡检器与「整条账号读-改-写」调用方之间的**覆盖窗口**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的候选 Minor **C**
- **问题**：= 账本 **M201**（`UpdateAccount` 也写三个额度字段）。本卡实施者已复核：
  **仍无生产调用方** ⇒ 暂时不是活的问题；本卡也**没碰** `UpdateAccount`（额度只走 `SetQuota`）。
- **裁定**：**不修**（同 M201 的裁定）。⇒ 登记（与 M201 互为印证）。
- **状态**：todo（巡检器与「整条账号读-改-写」调用方之间的**覆盖窗口** = M201；**为什么可以留**：本卡已复核，仍无生产调用方 ⇒ 暂时不是活的问题）

---

## M218 · `image_reset_at` 落库被**截断到整数秒**（方向是**向过去**）

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的 §八.2-6
- **问题**：`sqlite` 的 `toDBTime` 截断到秒，而 `imgquota` 侧保留上游给的小数（`.504559`）
  ⇒ 落库后小数丢失，且**截断方向是向过去** ⇒ 调度侧会以为额度**早一点**就放开了。
  ⚠️ `internal/imgapi/quota.go` 的注释正是为这个才强调「**不要截断**」。
  该截断是 **Task 1 之前就存在**的 `toDBTime` 实现带来的。
- **裁定**：**不修**（本卡范围外；`toDBTime` 是既有存储层约定）。
  ⇒ 登记，**P3-10 定 `status_until = image_reset_at` 时**必须关注这个精度。
- **状态**：todo（`image_reset_at` 落库被截断到整数秒，**截断方向是向过去** ⇒ 调度侧会以为额度早一点就放开了；**为什么可以留**：`toDBTime` 是既有存储层约定 ⇒ 登记给 P3-10 定 `status_until = image_reset_at` 时必须关注这个精度）

---

## M219 · `imgquota.NewClient` **每次探测都新建** `imgapi.Client`（连接不复用）

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的 §八.2-5
- **问题**：每个账号一次探测 ⇒ 新建一个 `imgapi.Client`（含新的 TLS 客户端与 cookie jar）
  ⇒ 连接不复用。巡检频率低（默认 30 分钟）⇒ 当前无所谓；
  但若将来 `Interval` 被调到秒级，这会成为可观的开销。
- **裁定**：**不修**（本卡范围外）。⇒ 登记，最终整枝评审 triage。
- **状态**：todo（`internal/pool/imgquota/imgquota.go` 的 `NewClient` 每次探测都新建 `imgapi.Client`（连接不复用）；**为什么可以留**：巡检频率低（默认 30 分钟）当前无所谓）

---

## M220 · `Run` 的 **ticker 与 `Sweep` 实际耗时重叠** ⇒ 巡检周期可能被拉长

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的 §八.2-3
- **问题**：一轮 `Sweep` 耗时超过一个 `Interval` 时，`time.Ticker` 会缓冲一次 tick
  ⇒ 周期被拉长（**不会并发** —— `Run` 是串行的）⇒ 方向**安全**，但没有测试。
- **裁定**：**不修**。⇒ 登记，最终整枝评审 triage。
- **状态**：todo（`internal/pool/quota.go` 的 `Run` 的 ticker 与 `Sweep` 实际耗时重叠 ⇒ 巡检周期可能被拉长（**不会并发**，方向安全），但没有测试；**为什么可以留**：行为正确 ⇒ 登记备查）

---

## M221 · **系统时钟回拨**时的跳过判定（方向安全、无测试）

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的 §八.2-4
- **问题**：`skip` 里 `now.Sub(acc.QuotaCheckedAt) < c.interval`，时钟回拨时 `Sub` 为负
  ⇒ 仍然 `< interval` ⇒ **跳过**（保守、**安全方向**），但没有测试钉住。
- **裁定**：**不修**（行为正确）。⇒ 登记，最终整枝评审 triage。
- **状态**：todo（系统时钟回拨时的跳过判定（`now.Sub(...)` 为负 ⇒ 仍跳过，**保守、方向安全**）没有测试钉住；**为什么可以留**：行为正确 ⇒ 登记备查）

---

## M222 · 补了一条**编译期断言**（桥接包的存在意义）

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的偏离 5
- **问题**：brief §4.2 的参考实现没有这一行，实施者加了 `var _ pool.QuotaProber = (*Prober)(nil)`。
- **裁定**：**接受**（桥接包的全部意义就是把 `pool.QuotaProber` 填上 —— 写成编译期断言比写在注释里硬；
  与 P3-5 的 M152 同款做法）。零行为变化。
- **状态**：accepted（`var _ pool.QuotaProber = (*Prober)(nil)` 这条编译期断言零行为变化，且比写在注释里**更硬**（桥接包的全部意义就是把 `pool.QuotaProber` 填上）⇒ 判定接受不修）

---

## M223 · `PerAccountDelay` 默认 **1 秒够不够**、真实上游行为**未在真实环境验证**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 实施者的 §八.2-1 / §八.2-2
- **问题**：所有 HTTP 交互都对着 `httptest` 假服务器 ⇒「上游真的返回 `limits_progress`」没在真实环境验过；
  「N 个号 × 1 秒」的频率是否会被上游限流也**必须**在真实环境量。
- **裁定**：**不修**（本卡测试全部离线是硬约束；真实环境验证要消耗真账号 ⇒ 归 `human` 卡那一类）。
  ⇒ 登记，**P4（网关上线时）**在真实环境量。
- **状态**：todo（`PerAccountDelay` 默认 1 秒够不够、真实上游「真的返回 `limits_progress`」没在真实环境验过；**为什么可以留**：测试全部离线是硬约束 ⇒ 真实环境验证要消耗真账号 ⇒ 归 `human` 卡那一类，由 P4 上线时量）

---

## M224 · L6 的「`quota_exhausted` 的号**要查**」没有红灯

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 **Important 1**
- **位置**：`internal/pool/quota.go` 的 `skip`（L6 的例外分支）
- **问题**：L6 明写「`quota_exhausted` 的号**要查** —— 正是要知道它什么时候恢复」，
  但**没有测试钉住**：评审者实测把 `StatusQuotaExhausted` 加进 `skip` 的 case 列表
  ⇒ **全仓测试全绿** ⇒ 这条硬约束随时会被改坏而无人发现。
- **裁定**：**授权进修复轮 1**（测试侧）：补 **T2.22**（`quota_exhausted` 的号**要查**）+ 变异 **M17**。
  理由：这是**硬约束没有红灯**（本仓反复吃过的亏，见账本 M138 / M153 / M171 / M175 / M189）。
- **状态**：**fixed**（方案 §五 补 T2.22、§六 补 M17；修复轮 1 执行）

---

## M225 · L10「巡检**不改账号状态**」只护住 `Refresh`，`Sweep` 主路径**无护栏**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 **Important 2**
- **位置**：`internal/pool/quota_test.go` 的 T2.14
- **问题**：`Sweep` 才是 P4/P5 真正会定时调的主路径，但它**没有**状态不变的断言：
  评审者实测给 `Sweep` 的成功分支加一句 `SetStatus` ⇒ **全仓测试全绿**。
- **裁定**：**授权进修复轮 1**（测试侧）：把 T2.14 扩一段 `Sweep` 的断言 + 变异 **M18**。
- **状态**：**fixed**（方案 §五 补 T2.23、§六 补 M18；修复轮 1 执行）

---

## M226 · `QuotaFailure.Reason` 的注释写「**已脱敏**」，实现却是原样 `err.Error()`

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 **Important 3**
- **位置**：`internal/pool/quota.go` 的 `QuotaFailure.Reason` 注释
- **问题**：注释承诺「已脱敏」，但巡检器**不做任何脱敏** ⇒ 承诺的主体其实**是 `QuotaProber` 实现方**
  （契约里写死了，但不是机制）。注释与现实不符 = 下一个读代码的人会被误导。
- **裁定**：**授权进修复轮 1**（**只改注释**，把承诺的主体写准；**不改行为** ——
  行为改动要改 `internal/imgapi` 的脱敏，超出本卡范围，见 **M215**）。
- **状态**：fixed（P3-6 修复轮 1 —— `internal/pool/quota.go` 的 `QuotaFailure.Reason` 注释已把「已脱敏」的责任主体写准：是 **`QuotaProber` 实现方**的契约，不是巡检器自己做的脱敏）

---

## M227 · `Refresh` **不套用**跳过规则，语义没写明

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 Minor 1
- **位置**：`internal/pool/quota.go` 的 `Refresh`
- **问题**：`Refresh` 是「显式刷新某一个号」⇒ 不套用 `skip`（对 `banned` 号也照查）——
  这是**合理**的设计，但**没写在注释里** ⇒ 读代码的人会以为它漏了。
- **裁定**：**授权进修复轮 1**（**只补一句注释**）。
- **状态**：fixed（P3-6 修复轮 1 —— `internal/pool/quota.go` 的 `Refresh` 已补一句注释说明它**不**套用 `skip` 规则（显式刷新某一个号 ⇒ 对 `banned` 号也照查））

---

## M228 · T2.12 没断言「取消后**第二个号没被探测**」

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 Minor 2
- **位置**：`internal/pool/quota_test.go` 的 T2.12
- **问题**：只断言了返回值是 `ctx.Err()`；没断言「取消后不再探测后面的号」⇒ 断言偏弱。
- **裁定**：**授权进修复轮 1**（补一条断言：假 prober 的调用次数 = 1）。
- **状态**：fixed（P3-6 修复轮 1 —— T2.12 补了断言「取消后**不再探测后面的号**」（假 prober 的调用次数 = 1））

---

## M229 · T2.10 的「连 `@` 都不许有」**比 brief 严**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 Minor 3
- **问题**：brief 只要求「不含**邮箱**」，实施者断言成了「不含 `@`」⇒ 更严。
  将来若合法错误文本含 `@`，这条测试会**误报**。
- **裁定**：**不改**。理由：这条断言作用在**测试自造**的错误文本上（假 prober 造的），
  不会出现合法的 `@`；而「更严」方向是**安全**的（邮箱必带 `@`）。
  ⇒ 登记，最终整枝评审 triage（若将来要放宽，改成「不含邮箱」即可）。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M230 · T2.19 的「错误文本不含 access token」**近乎恒真**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 Minor 4
- **位置**：`internal/pool/imgquota/imgquota_test.go` 的 T2.19
- **问题**：假服务器**根本没回显** token ⇒ 「错误文本不含 token」这条断言**没有东西可抓**。
- **裁定**：**授权进修复轮 1**（测试侧）：让假服务器**回显 `Authorization` 头的值**
  ⇒ 断言变成**真在测脱敏**；配变异 **M20**（临时改 `internal/imgapi` 的 `httpError` 让它原样回显响应体，
  **只做变异、还原后不得提交任何 `internal/imgapi` 的改动**）。
- **状态**：**fixed**（方案 §五 已写准 T2.19 的夹具、§六 已补 M20；修复轮 1 执行）

---

## M231 · `PerAccountDelay <= 0 ⇒ 1 秒`（L11）**没有测试**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 Minor 5
- **问题**：L11 明写「**置 0 不是「不延迟」**」，但没测试钉住：
  评审者实测把 `<= 0` 改成 `< 0` ⇒ **全仓测试全绿**。
- **裁定**：**授权进修复轮 1**（测试侧）：补 **T2.24** + 变异 **M19**。
- **状态**：**fixed**（方案 §五 补 T2.24、§六 补 M19；修复轮 1 执行）

---

## M232 · `imgquota.NewClient` **完全没处理** `ProxyIdentity`（粘性身份）

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 Minor 6
- **位置**：`internal/pool/imgquota/imgquota.go` 的 `NewClient`
- **问题**：L14 说「P4-1 建客户端时**必须复用**这个唯一映射」，
  但这个映射**丢掉了 `ProxyIdentity`**（粘性身份）⇒ P4-1 复用它时会发现少了一维。
- **裁定**：**不改**（`imgapi.Config` 只有 `Proxy` 一个出口字段，粘性身份怎么表达要 P4-1 与代理层一起定）。
  ⇒ 登记，**P4-1 / P3-7 接手**时必须认这条。
- **状态**：todo（`internal/pool/imgquota/imgquota.go` 的 `NewClient` **完全没处理** `ProxyIdentity`（粘性身份）⇒ P4-1 复用它建客户端时会发现少了一维；**为什么可以留**：`imgapi.Config` 只有 `Proxy` 一个出口字段 ⇒ 怎么表达要 P4-1 与代理层一起定）

---

## M233 · 提交**元数据**里带着仓库级 git config 的邮箱

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 任务评审的 ⚠️ 6
- **问题**：每个提交的 **author/committer 元数据**里是本仓 git config 的邮箱；
  提交**正文**里没有邮箱/token（已核对）。
- **裁定**：**不修**（这是**仓库级既有事实**，不是本卡引入；处理它属于
  「git 历史里的凭据残留」那一类 ⇒ **P0-8 / X-1**，**未获用户拍板前不得改写历史**）。
  ⇒ 登记，提醒：**正文**里不出现凭据这条规矩照常执行。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M234 · 变异脚本的 anchor **必须匹配工作区行尾**，且**命中数 ≠1 必须中止**

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 修复轮 1 的实施者顾虑 1
- **问题**：M20 第一次跑时 anchor **命中 0 处**（`ANCHOR-COUNT=0`）⇒ 那一轮**根本没改坏**实现
  ⇒ 测试当然绿。根因：`internal/imgapi/errors.go` 是**已跟踪**文件、工作区 **CRLF**，
  而 anchor 文件是 **LF** ⇒ 二进制匹配不上。
  ⚠️ **危险在于**：这种空跑看起来与「变异是恒等变换 / 实现对得很」**完全一样** ⇒
  很容易被误读成 GREEN 证据（账本 M138 的老教训的变体）。
- **裁定**：**已修**（实施者改用不带行尾的 anchor，并**如实把那次空跑记进报告与日志**——这点做得对）。
  ⇒ 登记为**流程经验**（对后续每一张卡都成立）：
  **变异脚本必须打印 anchor 命中次数，并在 ≠1 时中止**；命中 0 ⇒ 不是「变异不红」，是「变异没生效」。
- **状态**：**fixed**（实施者已修脚本并如实记录；作为流程经验登记）

---

## M235 · T2.19 现在**耦合**到 `internal/imgapi` 的脱敏规则

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 修复轮 1 的实施者顾虑 5
- **位置**：`internal/pool/imgquota/imgquota_test.go` 的 T2.19
- **问题**：T2.19 让假服务器回显 `Authorization` 头的值 ⇒ 它验的是
  **`internal/imgapi` 的 `bearerSecretRe` 脱敏契约**，**不是**巡检器的脱敏。
  ⇒ 将来认证头形态变了（或 imgapi 改了规则），这条测试会红 —— 这是**想要**的行为，
  但要知道它**测的是谁**。
- **裁定**：**接受**（把恒真断言变成真断言是本轮的目的；耦合到上游契约是这条测试的**本质**）。
  ⇒ 登记，最终整枝评审 triage。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M236 · ctx 取消瞬间产生的**伪失败**：探测成功后 `SetQuota` 失败被记成一次 `Failed`

- **来源卡**：[P3-6](tasks/P3-6.md) Task 2 修复轮 1 的 scoped re-review 的 Minor 1（观察）
- **位置**：`internal/pool/quota.go` 的 `Sweep` 成功分支（探测成功后调 `SetQuota(ctx, …)`）
- **问题**：探测成功、但 ctx 在此期间被取消 ⇒ `SetQuota` 带已取消的 ctx ⇒ 失败
  ⇒ 被记成一次 `Failed`（`Failures` 里多一条）⇒ 这是**巡检器自己**在取消瞬间产生的**伪失败**，
  不是账号的问题。方向上无害（取消后本轮就该结束），但报告里的 `Failed` 会**虚高**。
- **裁定**：**不修**（本卡范围外；取消路径的语义归 P3-10 / 谁起 `Run` 的那张卡一起定）。
  ⇒ 登记，最终整枝评审 triage。
- **状态**：todo（ctx 取消瞬间产生的**伪失败**：探测成功后 `SetQuota` 失败被记成一次 `Failed` ⇒ 报告里的 `Failed` 会虚高；**为什么可以留**：方向无害（取消后本轮就该结束），取消路径的语义归 P3-10 / 谁起 `Run` 的那张卡一起定）

---

## M237 · **缺复合索引** ⇒ DB 侧仍 O(账号数)，「有界加载」只兑现了一半

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 实施者顾虑 1（报告 §六-1）+ 任务评审 ⚠️ 1（独立复核确认）
- **位置**：`internal/pool/sqlite/schema_index.sql` / `ListCandidates` 的 SQL
- **问题**：`schema_index.sql` 只有 `idx_accounts_status(status)`。
  `WHERE status='fresh' ORDER BY used_count, id LIMIT n` 会走
  `SEARCH accounts USING INDEX idx_accounts_status` + **`USE TEMP B-TREE FOR ORDER BY`**
  ⇒ SQLite 把**所有 fresh 行**取出来排一遍**再**截 LIMIT ⇒ **DB 侧仍是 O(账号数)**。
  实测（EXPLAIN QUERY PLAN，临时测试已删）：确实出现 `USE TEMP B-TREE FOR ORDER BY`。
  ⇒ Go 侧内存是有界的（本卡目标达成），但**取号代价没有随并发走**。
- **裁定**：**授权进修复轮 1** —— 加 `CREATE INDEX IF NOT EXISTS idx_accounts_status_used
  ON accounts(status, used_count, id)`（幂等，且 `Open` 每次都执行 `schema_index.sql`
  ⇒ **既有库自动补上**，不需要迁移脚本），并把「内存与 I/O 都与账号总数无关」这句**不实的注释**改准。
  理由：卡片目标就是「让加载量跟着并发走」；DB 侧不有界 = 承诺只兑现一半。
- **状态**：fixed（P3-7 修复轮 1 —— `internal/pool/sqlite/schema_index.sql` 已加 `CREATE INDEX IF NOT EXISTS idx_accounts_status_used ON accounts(status, used_count, id)`；`Open` 每次都执行该文件 ⇒ **既有库自动补上**，不需要迁移脚本）

---

## M238 · 实现注释「内存与 I/O 都与账号总数无关」**在 DB 侧不成立**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 任务评审 Minor 3
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `ListCandidates` 注释
- **问题**：这句话是**方案 §二 照抄**的（实施者没有自由发挥空间），但它**随代码进了生产文件**，
  而它对 DB 侧是**假的**（见 M237）⇒ 注释与事实不符 = 下一个读代码的人会被误导。
- **裁定**：**授权进修复轮 1**（**只改注释**，不单独改行为；行为由 M237 的索引解决）。
  理由：注释承诺的东西必须成立；这是**方案缺陷**，不是实施者的错。
- **状态**：fixed（P3-7 修复轮 1 —— `internal/pool/sqlite/sqlite.go` 的 `ListCandidates` 注释已改准（「内存与 I/O 都与账号总数无关」在 DB 侧不成立那句已改成实际形态））

---

## M239 · `ListAccounts` 与 `ListCandidates` 的**扫描代码逐字重复**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 任务评审 Minor 1
- **位置**：`internal/pool/sqlite/sqlite.go` 两个方法的行扫描循环（约 10 行逐字相同）
- **问题**：两段 `rows.Next() → scanAccount → rows.Err() → append` 完全一样，只有错误前缀不同
  ⇒ 将来加列/换扫描策略容易只改一处。
- **裁定**：**授权进修复轮 1** —— 抽包内 helper `scanAccountRows(rows *sql.Rows, errPrefix string)`，
  两个方法共用。理由：与方案 **L13** 同类（**逐字重复的逻辑块**），
  且就在本卡改动的文件里 —— 同一张卡里一处去重、另一处留重复，自相矛盾。
  （列映射本身已由 `scanAccount` 共享兜住，残余风险不大，故原为 Minor。）
- **状态**：fixed（P3-7 修复轮 1 —— `internal/pool/sqlite/sqlite.go` 已抽出包内 helper `scanAccountRows(rows, errPrefix)`，`ListAccounts` 与 `ListCandidates` 共用同一段扫描循环）

---

## M240 · `sqlite_test.go` 里 `insertFresh` 与 `insertWithStatus` **除 Status 外完全重复**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 任务评审 Minor 2
- **位置**：`internal/pool/sqlite/sqlite_test.go`（约 1835 行 vs 约 52 行）
- **裁定**：**授权进修复轮 1** —— 让 `insertFresh` 收敛成
  `insertWithStatus(t, st, email, pool.StatusFresh)`，只留一个插号 helper。
  理由：同 M239，且是本卡新增的重复。
- **状态**：fixed（P3-7 修复轮 1 —— `internal/pool/sqlite/sqlite_test.go` 的 `insertFresh` 已删掉、调用点统一改成 `insertWithStatus(t, st, X, pool.StatusFresh)` ⇒ 只剩一个插号 helper）

---

## M241 · Task 1 报告里账本路径写成 `internal/pool/deferred-minors.md`（该目录不存在）

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 任务评审 Minor 4
- **问题**：实际路径是 `docs/orchestration/deferred-minors.md`。属文档瑕疵，不影响代码。
- **裁定**：**接受**（报告是过程产物；已由协调方代为登记账本条目，实施者不写账本是对的 ——
  账本 M181 的裁定）。⇒ 登记，最终整枝评审 triage。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M242 · brief 的「测试文件必须是 `package pool_test`」**适用范围写宽了**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 实施者顾虑 1（报告 §五-1）
- **问题**：方案 Global Constraints 那条写「本卡的测试文件必须是 `package pool_test`」，
  但它**只约束 `internal/pool` 包内**的测试（同包测试再 import sqlite ⇒ import cycle）；
  `internal/pool/sqlite` 包内的测试用 `package sqlite`（同包，不必 import 自己）。
  实施者按 §五 走 `package sqlite`，**判断正确**。
- **裁定**：**已修**（方案 Global Constraints 与 L12 都改准）。
  ⇒ 登记为**流程经验**：「包名/包边界这类约束要写清**适用范围**，否则实施者要自己猜」。
- **状态**：fixed（方案已订正：Global Constraints 与 L12 改成「`internal/pool` **包内**的测试文件必须是 `package pool_test`；`internal/pool/sqlite` 包内的测试用 `package sqlite`」⇒ 写清了**适用范围**）

---

## M243 · 方案 §六 的标题写「九条」但表里 12 条

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 实施者顾虑 2（报告 §五-2）
- **问题**：变异表实际 12 条（M1~M12），标题写「九条」⇒ 条数对不上。
  （账本 M231 的老教训：条数必须与表一致，否则读者按标题数会漏。）
- **裁定**：**已修**（加 M4b 后统一改成「十三条」，并在表尾写明各 Task 的归属）。
- **状态**：fixed（方案已订正：§六 的标题改成「**十三条**」，并在表尾写明各 Task 的归属 ⇒ 条数与表一致）

---

## M244 · `status = 'fresh'` 用**字面量**而不是 `pool.StatusFresh` 常量

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 实施者顾虑 4（报告 §六-4）
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `ListCandidates`
- **问题**：包名常量改了、SQL 里的字面量不会跟着改。
- **裁定**：**不改**（`candidateIDs` / `claimAccount` **都是字面量**，沿用包内既有写法才是一致的；
  改成常量是**存储层一致性重构**，超出本卡范围，且要动到多处 SQL）。
  ⇒ 登记，最终整枝评审 triage。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M245 · 没测 `limit` 极大值（如 `math.MaxInt`）

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 实施者顾虑 5（报告 §六-5）
- **问题**：SQLite 的 `LIMIT ?` 传超大整数不报错，但没专门测过。
- **裁定**：**不改**（`limit` 来自 `min(并发×倍数, maxCandidates)`，不会是极大值；
  要真出问题会表现为「返回全部」而不是错 ⇒ T1.3/T1.4 已经钉住了 limit 的语义边界）。
  ⇒ 登记，最终整枝评审 triage。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M246 · EXPLAIN 的证据用的是**投影查询**，报告却称它是「ListCandidates 的那条 SQL」

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 修复轮 1 的定向复审 Minor 2（协调方独立抽验时**也**发现）
- **位置**：`docs/orchestration/reports/P3-7-task1-report.md` 的修复轮 1 §一
- **问题**：证据跑的是 `SELECT id FROM accounts WHERE status='fresh' ORDER BY used_count, id LIMIT 5`，
  而 `ListCandidates` 选的是 `accountColumns` **21 列全选** ⇒ 真实查询的计划是
  `SEARCH accounts USING INDEX ...`（**不是** COVERING，索引不含那些列）。
  报告写「查询就是 `ListCandidates` 的那条 SQL」**不准确**。
  ⚠️ **结论本身是对的**（排序不再需要临时 B 树，与选哪些列无关）——
  错的是**证据的表述**，这类事最容易被误读成「查错了/没查真东西」。
- **裁定**：**协调方已用真实 21 列查询独立复验**（临时探针跑真实表 + `PRAGMA table_info` 取列，
  跑完即删）：计划 = `SEARCH accounts USING INDEX idx_accounts_status_used (status=?)`，
  **无 TEMP B-TREE** ⇒ 结论成立。
  ⇒ 登记（**证据表述精度**问题；与账本 M234「anchor 命中 0 的空跑看起来跟 GREEN 一样」同类，
  下次评审要盯住「证据是在真东西上跑的吗」）。
- **状态**：**accepted**（判定接受，不修；结论已被协调方独立复验）
  —— 报告是过程产物，最终整枝评审 triage。

---

## M247 · 报告的 md5 汇总对 `sqlite_test.go` **过度概括**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 修复轮 1 的定向复审 Minor 3
- **位置**：报告修复轮 1 的 §八 汇总表
- **问题**：该表把 M1~M4b 五条统一标成「md5 一致 ✓」，但其中 `sqlite_test.go` 的 md5 与其
  pristine 快照**不相等**（那份快照是更早的版本：写 T1.7 / 换 `slices.Equal` 之前）。
  ⚠️ **不构成「变异没还原」**：该文件**从来不是变异目标**，
  被变异的 `sqlite.go` / `schema_index.sql` 两个文件复审已核为**逐字一致**。
- **裁定**：**不改代码**（代码没问题，是汇总表的措辞过度概括）。
  ⇒ 登记，最终整枝评审 triage。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M248 · T1.7 的 `sqlite_master` 查询未限定 `tbl_name='accounts'`

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 修复轮 1 的定向复审 Minor 1
- **位置**：`internal/pool/sqlite/sqlite_test.go` 的 `TestListCandidates_CompositeIndexExists`
- **问题**：只按 `type='index' AND name='idx_accounts_status_used'` 查。
  SQLite 的索引名在 schema 内唯一 ⇒ 误命中别的表的概率极低；再加上「列顺序」断言，残余误判空间可忽略。
- **裁定**：**不改**（加严只是锦上添花；本卡已有一条「列顺序」的强断言兜着）。
  ⇒ 登记，最终整枝评审 triage。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M249 · 报告里**修复前的事实**还留在 §五-3 / §六-1（与修复轮 1 矛盾）

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 修复轮 1 的定向复审 Out-of-Scope
- **问题**：那两段写的是「照抄了 brief 的不实注释」「建议补复合索引」—— 修复轮 1 之后已**不成立**。
  实施者在报告 §十-4 显式说明了「按评审要求只改那一处，事实以修复轮 1 为准」。
- **裁定**：**不改**（实施者的处理方式是对的：报告是**追加式**的过程记录，历史段落保留原文是惯例，
  由后面的章节说明「事实以哪一节为准」即可）。
  ⇒ 登记，最终整枝评审 triage。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M250 · `idx_accounts_status` 与复合索引的**最左列冗余**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 修复轮 1 的定向复审 Out-of-Scope（实施者自己也登记了）
- **问题**：复合索引 `(status, used_count, id)` 的最左列就是 `status`
  ⇒ `idx_accounts_status(status)` 已被复合索引**覆盖**，多占写入与空间。
- **裁定**：**不改**（`schema_index.sql` 只有 `CREATE INDEX IF NOT EXISTS`（**只增不删**）——
  从 schema 文件里删掉这一行，**只影响新库**，既有库里的旧索引还在 ⇒ 反而制造「新旧库不一致」。
  真要清理得写迁移，属存储层演进（P5-1 换 Postgres 时一并处理）。
  ⇒ 登记，**P5-1 接手**时认这条。
- **状态**：todo（`idx_accounts_status(status)` 与复合索引 `(status, used_count, id)` 的最左列冗余；**为什么可以留**：`internal/pool/sqlite/schema_index.sql` 只有 `CREATE INDEX IF NOT EXISTS`（只增不删）⇒ 从 schema 里删掉那一行只影响新库、反而制造新旧库不一致；真要清理得写迁移 ⇒ 归 P5-1 换 Postgres 时一并处理）

---

## M251 · M240 的收敛路线让 **60 处调用点变啰嗦**（取舍，已接受）

- **来源卡**：[P3-7](tasks/P3-7.md) Task 1 修复轮 1 的定向复审 F4（Minor nit）
- **问题**：实施者按 brief 字面（「只留一个插号 helper」）**删掉** `insertFresh`，
  把 58~60 处调用点全改成 `insertWithStatus(t, st, X, pool.StatusFresh)`
  ⇒ 重复的代码体确实只剩一份，但**每个调用点多了一个显式参数**，
  测试文件本次 213 行变更里绝大多数是这批机械改名。
  另一条路是「保留 `insertFresh` 作一行转发」—— 调用点不动，改动量小得多。
- **裁定**：**接受现状**。理由：(a) 字面满足 brief；(b) 行为零变化、代码仍是单实现；
  (c) 造非 fresh 号时显式写状态更直白。
  ⇒ 登记，最终整枝评审 triage（若将来要更干净，改成一行转发即可）。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M252 · 错误文案「加载器没有存储层」**与事实相反**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 任务评审 Minor 1（**brief 要求的**）
- **位置**：`internal/pool/loader.go` 的 `Candidates` 里 `st == nil` 分支
- **问题**：条件是「**调用方**没传 Store」，文案却写「加载器没有存储层」——
  而 `Loader` **按设计**就没有存储层（L5）⇒ 照字面读会以为加载器坏了。
- **裁定**：**授权进修复轮 1**（**只改文案**，不改行为）——
  改成「调用方没有提供存储句柄」。理由：这是**brief/方案的措辞缺陷**，不是实施者的错；
  错误文案指错对象，比没有文案更误导。
- **状态**：**fixed**（方案 §4.1 已订正；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**）

---

## M253 · `Candidates` 里的错误**未包上下文**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 任务评审 Minor 2
- **位置**：`internal/pool/loader.go` 的 `ListCandidates` / `GetAccount` 调用处
- **问题**：错误原样返回 ⇒ 调用方看不出是哪一步失败；与本仓既有风格
  （`sqlite.go` 的 `fmt.Errorf("列候选账号: %w", err)`）不一致。
- **裁定**：**授权进修复轮 1**（按本仓风格各包一层：`列候选账号: %w` / `读账号 id=%d: %w`）。
  ⚠️ 错误文本里只带**账号 id**（不是凭据）—— 与本卡约束一致。
- **状态**：**fixed**（方案 §4.1 已订正；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**）

---

## M254 · 点名路径「**不受 `Target()` 约束**」在代码注释里只说了一半

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 任务评审 Minor 3 + 实施者顾虑 §七-5
- **位置**：`internal/pool/loader.go` 的 `Candidates` 文档注释
- **问题**：注释写了「不走有界查询」，但没写「**返回条数也不受 `Target()` 约束**」。
  实际后果：点名 100 个号就返回 100 个候选，并在写事务里做 100 次 `GetAccount` 往返
  （`_txlock=immediate` 全程持写锁）⇒ 下游 P4-1 若误以为点名路径也是有界的，会踩坑。
- **裁定**：**授权进修复轮 1**（补注释）**+ 方案 L10 改准**（原来写「条数上界 = min(Target, max)」，
  但**两条路径的上界不同**：不限路径 = min(Target, max)；点名路径**只受 max 约束**）。
  ⇒ 这是**方案措辞缺陷**，实现本身是对的（L8 优先：点名的号必须能取到）。
- **状态**：**fixed**（方案已订正；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**）

---

## M255 · L5（「`Loader` 不持有存储层」）与 `st == nil` **两条契约没有守卫**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 任务评审 Minor 4 + 实施者顾虑 §七-1/§七-2
- **问题**：
  ① L5 靠的是「`Loader` 结构体里没有 `Store` 字段」⇒ **结构上**就不可能用错句柄、也就不会死等；
  但**没有任何测试/编译期断言**钉住「将来不许给它加一个 `Store` 字段」。
  ② `Candidates` 的 `st == nil` 分支**没有测试覆盖**。
  ⚠️ 这正是本仓反复吃过的亏：**硬约束没有红灯**（账本 M138/M153/M171/M175/M189/M224/M225/M231）。
  L4 是本卡**最难的一条**约束，而它的结构保证部分**没有任何自动化守卫**。
- **裁定**：**授权进修复轮 1**（测试侧）：补 **T2.12**（`st == nil` 返回错误）与
  **T2.14**（反射断言 `Loader` 没有 `Store` 类型的字段），配变异 **M13 / M15**。
  —— 评审也提到反射断言的先例（`import_test.go` 里的 `var _ pool.ProxyAllocator = ...`）。
- **状态**：**fixed**（方案 §五/§六 已补；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**）

---

## M256 · T2.11 只断言了 `listCalls >= 1` 与 `err == nil`，没断言「真领到号」

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 任务评审 Minor 5
- **位置**：`internal/pool/loader_test.go` 的 `TestScheduler_WithoutCandidateSourceKeepsLegacyPath`
- **问题**：与 T2.10 不对称（T2.10 断言了领到的账号 id ≠ 0）。行为侧其实已被 `err == nil` 覆盖，
  但补一句更对称。
- **裁定**：**授权进修复轮 1**（补一句断言）。
- **状态**：**fixed**（方案 §五 已补；修复轮 1 执行；**定向复审 subagent(a9ba3515349cf5972) 已验证 ADDRESSED**）

---

## M257 · `loader_test.go` 复用 `import_test.go` 的 `newStore`（跨文件编译期耦合）

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 任务评审 Minor 6 + 实施者报告 §六-1
- **问题**：同属 `package pool_test` ⇒ 共享顶层标识符；`import_test.go` 被删/改名会连带
  `loader_test.go` 编译失败。
- **裁定**：**不改**（同包共享 helper 是 Go 惯例；本仓 `quota_test.go` / `lease_test.go`
  已在同包共享 `ptrInt` 等；每个测试用独立临时库 ⇒ 隔离没问题）。
  ⇒ 登记，最终整枝评审 triage。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M258 · 点名路径是 **O(len(restrict)) 次 `GetAccount` 往返**，且**全程持写锁**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 实施者顾虑 §七-3
- **位置**：`internal/pool/loader.go` 的 `restricted` 分支
- **问题**：在事务里逐个查（每次一次往返）。点名几十个号 ⇒ 几十次查询，
  而 `_txlock=immediate` 全程持**写锁** ⇒ 这段时间里别的写操作全被挡。
  ⚠️ 这**不是**「全量载入」（只查点名的号，与账号总数无关），但与「有界查询」不同路。
- **裁定**：**不改**（本卡不引入「按 id 批量取」的新查询 —— 那是存储层契约的扩张）。
  ⇒ 登记，**P4-1 接手**：调用方别拿 `restrict` 当批量领号入口；
  若上游真的要批量点名大量账号，需要**另加一条专用查询**（方案 §七 已写成交接义务）。
- **状态**：todo（`internal/pool/loader.go` 的点名路径是 O(len(restrict)) 次 `GetAccount` 往返，且 `_txlock=immediate` 全程持**写锁**；**为什么可以留**：不是全量载入（只查点名的号），但与「有界查询」不同路 ⇒ 已写成 P4-1 的交接义务：别拿 `restrict` 当批量领号入口）

---

## M259 · 方案 **L10 的措辞**把两条路径的上界混成了一条

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 实施者顾虑 §七-5（方案缺陷，非实现偏差）
- **问题**：L10 原写「**条数上界 = `min(Target(), max)`**」⇒ 读起来像**两条路径都受 `Target()` 约束**，
  而实际点名路径**只受 `max` 约束**（L8 优先）。
- **裁定**：**已修**（L10 改成分两条路径分别写，并点明「点名路径**不是有界的**」）。
- **状态**：fixed（方案已订正：L10 分成两条路径分别写，并点明「**点名路径不是有界的**」（只受 `max` 约束，不受 `Target()` 约束））

---

## M260 · 协调方的**编译验证脚本不幂等** —— 方案落地后重跑会把已提交的新文件**删掉**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 方案订正时，**协调方自己踩的**
- **问题**：验证脚本 `.superpowers/sdd/2026-12-02-p3-7-dynamic-loading/verify_code.py`
  的模型是「方案里新建的文件 = 工作区里还没有」⇒ 还原时**直接删掉**。
  但 Task 2 落地后 `internal/pool/loader.go` **已经是已提交的文件** ⇒
  脚本重跑把它当成临时文件**删掉了**（工作区变成 `D internal/pool/loader.go`）。
  ⚠️ 幸好它**已提交**（`git checkout -- internal/pool/loader.go` 即恢复，工作区与 HEAD 一致）——
  **若它当时是未提交的新文件，这一下就真丢了**。
- **裁定**：**已修**（脚本改成幂等）：
  - 已存在的文件一律**先备份再覆盖**，还原时 `cp` 回去（**不删**）；
  - 补丁只在「目标内容还不在」时才打（避免重复声明 `candidates redeclared`）。
  ⇒ 登记为**流程经验**（对后续每一张卡都成立）：
  **凡是在工作区里临时落地方案的脚本，都必须假设「方案已经落地过」** ——
  还原动作只能是 `cp` 回去，**不能是删除**。
- **状态**：**fixed**（脚本已改；工作区已核对与 HEAD 一致）

---

## M261 · 加载器的错误前缀与**存储层已有文案重复**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 定向复审（修复轮 1 的新发现）
- **位置**：`internal/pool/loader.go` 的 `列候选账号: %w` / `读账号 id=%d: %w`
- **问题**：存储层 `internal/pool/sqlite/sqlite.go` 里**已经有**同样两句 ⇒ 最终错误文本变成
  「列候选账号: 列候选账号: …」「读账号 id=5: 读账号 id=5: …」（**账号 id 出现两次**）。
  ⚠️ 这不是实施者的失误 —— 是 brief §4.1 与 M253 裁定里**指定的措辞**，它照抄了。
- **裁定**：**本卡不改**。理由：① 文本冗余但**无信息错误**，账号 id 重复不涉及凭据；
  ② 要改就得改存储层或让加载器**原样透传**（不加前缀）—— 后者会把
  「哪一层失败的」信息丢掉，与本仓既有风格相反；
  ③ 改存储层文案会波及其它调用方（不在本卡范围）。
  ⇒ 登记为 **Minor**，最终整枝评审 triage；若届时认为该改，改法是
  **加载器只透传存储层的错误**（去掉自己的前缀），**不动存储层**。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M262 · T2.12 断言了中文文案「调用方」⇒ 改措辞就红

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 实施者顾虑 + 定向复审登记
- **位置**：`internal/pool/loader_test.go` 的 `TestLoader_NilStoreReturnsError`
- **问题**：断言错误文本**含「调用方」** ⇒ 测试与措辞**强耦合**：日后只改文案（不改行为）
  就会红，看起来像行为回归。
- **裁定**：**不改**。理由：M252 修的就是「文案与事实相反」⇒ **文案本身就是被测约束**，
  钉住它是有意的；且断言的是「含某个词」而不是「完全等于」，容错面还算宽。
  ⚠️ 真要松耦合，正确做法是断言 `err != nil` 且**另外**断言文案里**没有**「加载器」这种
  指错对象的说法 —— 那要等整枝评审统一权衡。
- **状态**：**accepted**（判定接受，不修；理由见上）

---

## M263 · 点名路径的 `max > 0` **截断分支没有任何测试覆盖**

- **来源卡**：[P3-7](tasks/P3-7.md) Task 2 定向复审的越界观察
- **位置**：`internal/pool/loader.go` 的 `restricted` 分支（`if max > 0 && len(ids) >= max`）
- **问题**：T2.13 只测了 `max == 0`（不限）的情形；**`max > 0` 的截断**没测。
  ⚠️ 这条实现**本轮未改**，且 brief §五 未要求 ⇒ 不阻塞本卡。
- **裁定**：**登记**（**Minor**）。补一条测试的成本很低，但**不在本卡的 brief 范围内** ——
  顺手加测试会让「本卡做了什么」变得不可核验。
  ⇒ 留给 **P4-1**（真正用点名路径的卡）或最终整枝评审。
- **状态**：todo（`internal/pool/loader.go` 点名路径的 `max > 0` 截断分支没有任何测试覆盖（T2.13 只测 `max == 0`）；**为什么可以留**：该实现本轮未改、brief §五 未要求 ⇒ 留给 P4-1 或最终整枝评审）

---

## M264 · 方案 §二 的**参考实现不是 gofmt 干净的**，且注释标点与仓库风格不符

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 实施者顾虑 1（协调方独立复核确认）
- **位置**：方案 §二 的 `internal/pool/errors.go` 代码块
- **问题**：① doc comment 用了「`-` 列表项 + Tab 缩进续行」的排版，
  **Go 1.25 的 gofmt 会把它重排** ⇒ 照抄进仓就带着格式差异（`gofmt -d` 非空）；
  ② 重排后**语义读歪**（「哪怕 Failure 里两个时长都带着…」被并进 429 那条列表项）；
  ③ 注释用**全角标点**，与**本仓既有风格**（Go 注释里用半角 `,` `:` `;`）不符。
- **裁定**：**已修**（方案 §二 换成实施者真写出来的那份 —— **gofmt 干净**且与仓库风格一致）。
  理由：参考实现的第一职责是「**照抄就能过 `gofmt -d`**」；
  措辞一字未改，只改排版与标点。
- **状态**：fixed（方案已订正：§二 换成实施者真写出来的那份 —— **gofmt 干净**；措辞一字未改，只改排版与标点）

---

## M265 · 方案 §八 的 Produces 写的是 `(*pool.Failure).Classify`，实现用的是**值接收者**

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 实施者顾虑 2
- **问题**：§二 的代码块是 `func (f Failure) Classify()`（值接收者），§八 的 Produces 却写 `(*pool.Failure).Classify`。
  ⚠️ **两者不冲突**（值接收者的方法在 `*Failure` 的方法集里），但文字要写准 —— 否则读者会以为要改实现。
- **裁定**：**已修**（§八 订正为「`pool.Failure.Classify`（值接收者 —— `Failure` 与 `*Failure` 都能调）」）。
  ⇒ **不改实现**：值接收者是对的（`Failure` 是小结构体，值接收不会意外复制可变状态）。
- **状态**：fixed（方案已订正：§八 的 Produces 改成「`pool.Failure.Classify`（值接收者 —— `Failure` 与 `*Failure` 都能调）」⇒ 文字写准，实现不动）

---

## M266 · 「`internal/pool` 不 import `internal/imgapi`」这条边界**没有自动化守卫**

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 实施者顾虑 6
- **问题**：这条是本卡**最容易被破**的硬约束（顺手 import 一行就完了），
  目前只有「实施者 grep 一次 + 编译通过」这种**一次性人工检查** ⇒ 下一张卡就可能破。
  ⚠️ 本仓反复吃过这个亏：**硬约束没有红灯**（账本 M138/M153/M171/M175/M189/M224/M225/M231）。
- **裁定**：**授权进 Task 2**：补 **T2.16**（扫 `internal/pool/*.go`（不含子目录）的 import 段，
  断言没有 `gptrgtry/internal/imgapi`）+ 变异 **M15**（临时在 `internal/pool/errors.go` 加一行 import ⇒ 守卫必须红）。
  —— 与 P3-7 的 M15（反射断言 `Loader` 没有 `Store` 字段）同款：结构性的约束要有结构性的守卫。
- **状态**：fixed（P3-8 已落地 —— `internal/pool/errmap/errmap_test.go` 的 `TestPoolPackageDoesNotImportImgapi` 存在，扫 `internal/pool/*.go` 的 import 段断言没有 `gptrgtry/internal/imgapi`；复审时又把它扩成查**本地 import 闭包**）

---

## M267 · Task 1 的三条测试**比 brief 字面更严**

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 实施者顾虑 3
- **问题**：T1.5 额外断言了 `≠ TriggerForbidden`、T1.6 额外断言了 `FailureUnknown` 是零值、
  T1.7 额外断言了「自己那条时间线没丢」。
- **裁定**：**不改**（加强而非削弱；删掉即可回到逐字对齐）。
  ⇒ 登记，让最终整枝评审知道「测试比 brief 严」这件事。
- **状态**：accepted（Task 1 的三条测试比 brief 字面**更严**（多断言了 `≠ TriggerForbidden` / `FailureUnknown` 是零值 / 自己的时间线没丢）⇒ 加强而非削弱，删掉即可回到逐字对齐 ⇒ 判定接受不修）

---

## M268 · 实施者**没有独立核实** `imgapi.Error` 的字段形状（按 brief §三 的描述假定）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 实施者顾虑 4
- **问题**：Task 1 不该碰 `internal/imgapi`，所以 `Error.Status` / `RetryAfter` / `ResetAt` 三个字段名
  与「5xx 时 `Kind == nil`」都是**照 brief 抄的**。
- **裁定**：**协调方已独立核实**（读 `internal/imgapi/errors.go`）：
  字段名确实是 `Status` / `RetryAfter` / `ResetAt`；
  `kindForStatus` 只认 401/403/429 ⇒ **5xx 时 `Kind` 为 `nil`** ⇒ brief §三 与 L8 的说法**属实**。
  ⇒ 顾虑解除；Task 2 直接按这个形状写即可。
- **状态**：**accepted**（协调方已核实，无需改动）

---

## M269 · T1.5 的第二条断言是**恒假死分支**（`tr == pool.TriggerForbidden` 永远不成立）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 任务评审 Minor 1
- **位置**：`internal/pool/errors_test.go` 的 `TestClassify_ContentPolicy`
- **问题**：前一条断言已把 `tr` 钉死在 `TriggerContentPolicy`，而两者是**不同的常量**
  ⇒ 这条 `if` **永远进不去**，它**不增加任何检出能力**（M4 由前一条断言抓）。
  留着无害，但会让人误以为「策略 ≠ 403」有**两条独立证据**。
- **裁定**：**授权进修复轮 1**（删掉那三行，把「为什么不等于 Forbidden」的理由留成注释）。
  理由：一条**恒假的断言比没有断言更误导** —— 它占着「证据」的位置却什么都不验。
- **状态**：**fixed**（修复轮 1 `3f5db5a` 执行；定向复审 subagent(a30ec662b919c4c55) 已验证 ADDRESSED，行为零变化）

---

## M270 · `Classify` 的 `default` 分支没有**显式**点出 `FailureTransient`

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 任务评审 Minor 2
- **位置**：`internal/pool/errors.go` 的 `Classify` 的 `default` 分支
- **问题**：语义正确（L8：分不出来的一律瞬时），但读者要做一次「Transient 也走 default」的推断。
  ⚠️ 将来若有人把 `default` 改成「未知 ⇒ 报错」，**瞬时故障会静默改变行为**。
- **裁定**：**授权进修复轮 1**（在 `default` 的注释里点一句「`FailureTransient` 也走这里」）——
  **不加显式 `case`**：加了会与 `default` 重复（YAGNI），
  而只留 `case` 不留 `default` 更糟（越界的 `Kind` 会落回**零值 `TriggerLeased`**，静默出错）。
- **状态**：**fixed**（修复轮 1 `3f5db5a` 执行；定向复审 subagent(a30ec662b919c4c55) 已验证 ADDRESSED，行为零变化）

---

## M271 · 测试基准时刻的变量名 `errBase` 与仓库既有命名不一致

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 任务评审 Minor 3
- **位置**：`internal/pool/errors_test.go`
- **问题**：同包既有命名是 `baseTime`（lease_test.go）/ `quotaBaseTime`（quota_test.go）/ `base`（state_test.go），
  本文件用 `errBase`；且它的取值与 `state_test.go` 的 `base` **完全相同**
  ⇒ 将来若把文件挪进 `package pool`，两个同值不同名的基准会让人误以为是同一个。
- **裁定**：**授权进修复轮 1**（改名 `errBaseTime`，与 `quotaBaseTime` 对齐）。纯风格，一行。
- **状态**：**fixed**（修复轮 1 `3f5db5a` 执行；定向复审 subagent(a30ec662b919c4c55) 已验证 ADDRESSED，行为零变化）

---

## M272 · 工作区残留空目录 `internal/pool/errmap/`

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 任务评审 Minor 4
- **裁定**：**无需处理**（git 看不见空目录；Task 2 会把它填上）。
- **状态**：accepted（工作区残留的空目录 `internal/pool/errmap/` **git 看不见**（git 不跟踪空目录），Task 2 已把它填上 ⇒ 无需处理）

---

## M273 · 两个新文件在工作区是 **LF**，仓库其它跟踪文件是 CRLF

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 任务评审 Minor 5
- **问题**：纯现象。**不影响提交**（索引是 LF，`git show :file | gofmt -d` 干净，评审者已验）。
- **裁定**：**无需处理**。但**记住这条规矩**：验格式一律**看索引**，别在工作区直接 `gofmt -w`。
- **状态**：accepted（两个新文件在工作区是 LF、仓库其它跟踪文件是 CRLF —— 纯现象，**不影响提交**（索引是 LF，`git show :file | gofmt -d` 干净，评审者已验）⇒ 无需处理）

---

## M274 · 实施者报告 §六 第 1、5 条**已过时**（协调方订正方案后）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 任务评审 Minor 6
- **问题**：报告写的时候，brief §二 与实现还有排版差异；协调方订正后两者已逐字一致。
- **裁定**：**无需处理**（历史报告不必回改；报告本身已提交进仓）。
  ⇒ 但**记住**：实施者的报告是**当时的快照**，评审要以**当前**的 brief 与实现为准。
- **状态**：accepted（实施者报告是**当时的快照**，历史报告不必回改；评审要以**当前**的 brief 与实现为准）

---

## M275 · 方案 **L2 的措辞**「6 个值」与实现（7 个）不符

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 任务评审 Minor 7
- **问题**：`FailureKind` 实际是 **6 个实义分类 + 1 个零值 `FailureUnknown`** = 7 个值；
  L2 写「6 个值」，实施者按 §二/§八 做了 7 个（**对的**）。
- **裁定**：**已修**（L2 改成「6 个实义分类 + 1 个零值 `FailureUnknown`」）。
- **状态**：fixed（方案已订正：L2 改成「6 个实义分类 + 1 个零值 `FailureUnknown`」⇒ 与实现的 7 个值对得上）

---

## M276 · ⚠️ `pool.Trigger` 的**零值是 `TriggerLeased`** ⇒ `errmap.Map(nil)` 返回的 `0` 就是它

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 任务评审 §4.2（跨卡风险）
- **位置**：`internal/pool/state.go:20`（`TriggerLeased Trigger = iota` ← **iota 从 0 起**）
  与方案 §三 的 `errmap.Map`（`err == nil` ⇒ 返回 `(0, pool.Params{}, false)`）
- **问题**：调用方若**忽略第三个返回值**（`ok`），拿到的 `0` 就是 `TriggerLeased`
  ⇒ 等于对账号发一次「领用」信号，而不是「没有失败」。
  ⚠️ 与 L5「做成结构上不可能混」的思路相反：这里靠的是**纪律**（先看 `ok`）。
  （实际后果：账号是 `in_use` 时 `Step(TriggerLeased)` 会返回 `ErrIllegalTransition` ⇒ 归还**响亮地失败**，
  不是静默改状态 —— 但仍是「靠调用方记得」。）
- **裁定**：**授权进 Task 2**（不是修复轮）：
  - 补 **T2.17**：把 `Map(nil)` 的返回值喂给 `Account.Step`，**必须报错**（不许静默迁移）
    ⇒ 把「误用」钉成**响亮地失败**，而不是靠注释提醒；
  - §七 补一条 **P4-1 的义务**：`Map` 的第三个返回值**必须**先看。
  ⇒ **不改 API 形状**（改成返回指针会让「忽略 ok」变成 nil 解引用 panic ——
  那更响，但**改签名是 P4-1 之前就要定的契约**，不值得为一条纪律改）。
- **状态**：fixed（P3-8 已落地 —— `TestMap_NilErrorTriggerCannotSilentlyTransition` 存在，且 §七 已把「`Map` 的第三个返回值必须先看」写成 P4-1 的义务）

---

## M277 · 「两个 Trigger 常量若相等 ⇒ T1.5 仍绿」的软肋 —— **证伪：那种状态编译不过**

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 修复轮 1 实施者顾虑 3（+ 定向复审的独立复核）
- **问题**：实施者担心：若将来有人把 `TriggerContentPolicy` 与 `TriggerForbidden` 改成同一个常量值，
  `Classify` 与状态机会一起退化，而 T1.5（只断「== TriggerContentPolicy」）仍然绿。
  ⇒ 这是「硬约束没有红灯」的典型形态。
- **裁定**：**不需要补测试**（证伪，不是「不管」）：
  - **首选**：两个常量相等**根本编译不过** —— `internal/pool/state.go` 的 `Step` 里有
    `case TriggerContentPolicy:` 与 `case TriggerForbidden:` 两处同值常量 ⇒ Go 报
    `duplicate case ... in expression switch` ⇒ **任何测试都跑不起来**，T1.5 绿不绿无意义；
  - **退一步**（将来把两个 Trigger 合并成一个）：`internal/pool/state_test.go` 的
    `TestStep_ContentPolicyKeepsAccountUsable`（断 `CountForbidden == false`）与
    `TestStep_ForbiddenCountsAndSuspects`（断 `CountForbidden == true`）**互相排他**，
    同值时必有一条红；另有 `TestTrigger_String` 断 13 个短名**两两不同**。
  ⇒ 防线**有三层**（编译器 / 状态机测试 / 端到端 `lease_test.go` 的 `TestScheduler_ReleaseContentPolicyKeepsAccountUsable`）。
- **状态**：accepted（已证伪：两个 Trigger 常量若相等，`internal/pool/state.go` 的 `Step` 里两处同值常量会让 Go 报 `duplicate case` ⇒ **根本编译不过**；退一步还有 `state_test.go` 的两条互斥断言 + `TestTrigger_String` 的 13 个短名两两不同 ⇒ 三层防线，无需补测试）

---

## M278 · 实施者报告里两处**过时/笔误**（§三 的 T1.5 描述、§九 的引用处数）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 1 定向复审的文档级发现 1、2
- **问题**：① 报告 §三 的 T1.5 行仍写「并**额外**断言它**不等于** `TriggerForbidden`」——
  那是**修复前**的描述（该断言已在修复轮 1 删掉，理由改成注释）；
  ② 报告 §九 的 M271 段写「使用 6 处」，实际是 **1 声明 + 5 使用**。
- **裁定**：**不回改**（报告是**当时的快照**；修复轮 1 的内容另起 §九/§十 追加，
  历史描述留着比抹掉更可追溯）。⇒ 登记，让读报告的人知道以 §九/§十 为准。
- **状态**：accepted（报告 §三 / §九 两处过时或笔误 —— 报告是**当时的快照**，修复轮 1 的内容另起 §九/§十 追加，历史描述留着比抹掉更可追溯 ⇒ 判定接受不做）

---

## M279 · 方案 §三 的**参考实现不是 gofmt 干净的**（与 M264 同款缺陷）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 实施者顾虑 4（协调方独立复核确认）
- **位置**：方案 §三 的 `internal/pool/errmap/errmap.go` 代码块
- **问题**：doc comment 的排版（列表项 + Tab 缩进续行）**Go 1.25 的 gofmt 会重排**
  ⇒ 协调方实测 `gofmt -d` 有 **871 字节**真实重排差异（另有 93 字节是我抽取代码块时少带的行尾换行，剔除后如上）；实施者真写出来的那份**是干净的**（`gofmt -d` 为空）。
- **裁定**：**已修**（方案 §三 换成实施者真写的那份）。
  理由同 M264：参考实现的第一职责是「**照抄就能过 `gofmt -d`**」；
  **只改排版，措辞一字未动**（实施者自己跑的 `gofmt -w`，不是重写）。
- **状态**：fixed（方案已订正：§三 换成实施者真写的那份（gofmt 干净），措辞一字未动 —— 实施者自己跑的 `gofmt -w`，不是重写）

---

## M280 · ⚠️ **M15 按字面写会编译不过** ⇒ 红因与 §六 表里写的不是一回事

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 实施者顾虑 1
- **问题**：M15 原文是「在 `internal/pool/errors.go` 顶部 import `gptrgtry/internal/imgapi`」。
  ⚠️ **普通 import 会让编译期就报 `imported and not used`**（`imgapi` 在那个文件里没被用到）
  ⇒ 守卫生不起，**红因是「编译不过」而不是表里写的「T2.16 报出边界违规」**。
  ⇒ 这正是硬约束 #13 说的「**变异自证要求必须与实现路径自洽**」：
  一条变异如果**因错误的原因变红**，要**改写要求**，不是硬凑。
- **裁定**：**已改写**（方案 §六 的 M15 分两个变体，**两个都要红**）：
  - **M15a（普通 import）** ⇒ **编译红**（`imported and not used`）——
    证明「池一旦 import 协议客户端，这仓根本编不过」；
  - **M15b（空白导入 `_ "gptrgtry/internal/imgapi"`）** ⇒ **编译过**，
    T2.16 扫 import 段**报出边界违规** ⇒ **红因与 §六 表里写的完全一致**。
  ⇒ 实施者**两个变体都跑了**（编译红 + T2.16 红），并**如实报告了字面写法与实现路径不自洽**，
  没有偷偷改 brief —— 这个处理是对的，登记以示肯定。
- **状态**：fixed（方案已改写：§六 的 M15 拆成 **M15a**（普通 import ⇒ 编译红）与 **M15b**（空白导入 ⇒ T2.16 断言级红）⇒ 红因与 §六 表里写的完全一致）

---

## M281 · brief / 方案里的**测试条数自相矛盾**（15 / 16 / 17 三个数）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 实施者顾虑 2
- **问题**：§八 Task 2 的 Step 1 写「T2.1~T2.15」，§五 实列到 **T2.17**，
  §八 的「任务结果」又写「**16 条**测试全绿」⇒ 三个数打架。
  根因：T2.16/T2.17 是**评审之后**补进方案的，补的时候没把另外两处一起改。
- **裁定**：**已修**（Step 1 改成 T2.1~T2.17；§八 改成「**17 条**测试全绿 + **8 条**变异全红」——
  变异仍是 8 条：M8~M15，其中 M15 按 M280 拆成两个**变体**而不是两条新的行）。
  ⇒ 实施者交付 **17 条测试 + 8 条变异**，与订正后的数字一致。
- **状态**：fixed（方案已订正：§八 Task 2 的 Step 1 改成 T2.1~T2.17、「任务结果」改成「**17 条**测试全绿 + **8 条**变异全红」⇒ 三个数不再打架）

---

## M282 · T2.12 原断言**没有区分力**（实施者自发现的真问题）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 实施者顾虑 3
- **问题**：T2.12 原本断言 `status_until == now + 6h`，而 `6h` **正是状态机的兜底值**
  （`DefaultQuotaCooldown`）⇒ 「ResetAt 带过来了」与「ResetAt 没带过来、状态机兜底 6 小时」
  **两种情况落库结果一样** ⇒ 这条断言**白写**，检不出 M14（`From` 丢掉 `e.ResetAt`）。
- **裁定**：**接受实施者的自改**（改成 `now + 3h`，并在注释里写明「必须与 6 小时兜底值不同」）
  ⇒ 改完 M14 会让 **T2.4 与 T2.12 双双变红**，区分力恢复了。
  ⇒ **不改代码**（实施者已经改好并提交）；登记，让最终整枝评审知道这条断言是**加严后**的版本。
- **状态**：accepted（实施者已自改：T2.12 的断言从 `now + 6h`（**正是**状态机的兜底值 ⇒ 恒真）改成 `now + 3h` ⇒ 区分力恢复 ⇒ 判定接受）

---

## M283 · ⚠️ 桥包**只认 `*imgapi.Error`** ⇒ 上游换类型会**静默退化**成 transient

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 实施者顾虑 5
- **位置**：`internal/pool/errmap/errmap.go` 的 `From`（`errors.As(err, &e)`，`e` 是 `*imgapi.Error`）
- **问题**：`errors.As` 匹配不上时，`From` 落到最后一行 ⇒ 返回 **`FailureTransient`**。
  ⇒ 上游若把 `imgapi.Error` 改成**值类型**（或任何不带 `Unwrap` 的包装），
  **401 会静默变成 transient** —— 不报错、不崩，只是**不再换号**（号会一直吃 401 却不退池）。
  ⚠️ 这是「静默降级」而不是「响亮地失败」，属本仓反复吃过的亏（账本 M138/M153/M171/M175/M189/M224/M225/M231）。
- **裁定**：**不改本卡**（上游类型是 P2-5 的，且**本卡只读不改** `internal/imgapi`）；
  ⇒ **§七 补一条 P4-1 的义务**：接线时补一条**用真 `imgapi.Generate` 产物**的冒烟测试，
  确认 401 真的翻成 `need_refresh`（⇒ 一旦上游换类型，这条冒烟会红）。
- **状态**：todo（`internal/pool/errmap/errmap.go` 的 `From` 只认 `*imgapi.Error` ⇒ 上游若换成值类型（或任何不带 `Unwrap` 的包装），401 会**静默**退化成 transient（不再换号）；**为什么可以留**：已写进 P3-8 方案 §七 的 P4-1 义务（接线时用真 `imgapi.Generate` 产物补冒烟测试）—— P4-1 已交付，但 `internal/gateway/images_test.go` 里的错误仍是手搓的 `&imgapi.Error{…}` ⇒ 该冒烟测试**尚未补上**）

---

## M284 · 端到端测试的输入是**手搓的 `*imgapi.Error`**，不是真 `imgapi.Generate` 的产物

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 实施者顾虑 5（同源）
- **问题**：六条端到端路径喂的是**手工构造**的 `&imgapi.Error{Kind: ...}`
  ⇒ 它们验的是「**桥包 + 状态机 + 落库**」这条链路，**不验**「`imgapi` 真的产出这种形状的错误」。
  ⚠️ 两处可能脱节：`Kind` 字段的语义（`imgapi.ErrQuotaExhausted` 到底带不带 `ResetAt`）、
  以及**真实 HTTP 响应的 `Status`/`RetryAfter` 是不是这么填的**。
- **裁定**：**接受**（本卡的边界就是「池侧 + 桥包」，真上游产物属于 P2-5 / P4-1 的验收面）；
  ⇒ 并入 M283 的那条 **P4-1 义务**：接线时用真产物补一条冒烟测试。
- **状态**：todo（`internal/pool/errmap` 的端到端测试喂的是**手工构造**的 `&imgapi.Error{Kind: …}` ⇒ 不验「`imgapi` 真的产出这种形状的错误」；**为什么可以留**：本卡边界就是「池侧 + 桥包」⇒ 并入 M283 的那条 P4-1 义务一起做，尚未落地）

---

## M285 · T2.17 只钉住了 `in_use` **一种**状态 —— 账号是 `fresh` 时误用**不响亮**

- **来源卡**：[P3-8](tasks/P3-8.md) 协调方独立探针（Task 2 评审之外的独立抽验）
- **位置**：`internal/pool/errmap/errmap_test.go` 的 `TestMap_NilErrorTriggerCannotSilentlyTransition`
- **问题**：T2.17 断言「把 `Map(nil)` 的返回值喂给 `Account.Step` ⇒ 必须报错（不许静默迁移）」，
  实现用的是**一个 `in_use` 的账号** ⇒ `Step(TriggerLeased)` 在 `in_use` 上是**非法迁移** ⇒ 报错 ✓。
  ⚠️ 但**协调方探针用 `fresh` 账号跑同一条误用** ⇒ `Step(TriggerLeased)` 在 `fresh` 上是
  **合法迁移**（fresh → in_use）⇒ **不报错**，而是**静默地把号领走了**。
  ⇒ 方案 §五 与 §七 说的「误用必须响亮地失败」**只在 `in_use` 账号上成立**。
- **裁定**：**接受实现，不改代码**，理由三条：
  1. **真实误用点是响亮的** —— `Map` 只在**归还**路径上被调（`Scheduler.Release`），
     那时账号**正是 `in_use`** ⇒ 误用会撞上 `ErrIllegalTransition`；
  2. `fresh` → `in_use` 本来就是**合法的领用迁移** —— 状态机**无法区分**
     「一次真领用」与「一个被误用的零值 Trigger」；要区分就得改 `Trigger` 的零值语义
     （改成指针或加哨兵）⇒ 那是**契约变更**，方案 §七 已明确**不改 API 形状**；
  3. 这正是「**第三个返回值必须先看**」这条纪律存在的理由 —— 记在账本里，
     提醒 P4-1 接线时别忽略 `ok`。
  ⇒ **但方案的措辞过claim 了** ⇒ 已订正（§五 T2.17 行 + §七 第 3 条），
  说清「响亮」的前提是账号处于 `in_use`。
- **状态**：**accepted**（判定接受，不改代码；**方案措辞已订正**）

---

## M286 · ⚠️ **I-1：T2.16 的边界守卫只看「直接 import」⇒ 传递依赖会静默放行**（Important）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 任务评审 Important I-1
- **位置**：`internal/pool/errmap/errmap_test.go` 的 `TestPoolPackageDoesNotImportImgapi`
- **问题**：守卫只解析 `internal/pool/*.go` **自己**的 import 段。
  将来若出现一个**新包**（被 `internal/pool` import）自己 import 了 `internal/imgapi`，
  那么池就**传递依赖**协议客户端了，而这条守卫**照样绿**（它看不到那一层）。
  ⚠️ 一个**会静默失效的守卫比没有守卫更坏** —— 它给的是虚假的安全感。
  （评审者已用 `go list -deps ./internal/pool` 核实：**今天没有这个洞**，纯未来风险。）
- **裁定**：**授权进修复轮 1** —— 把 T2.16 扩成**本地 import 闭包**检查
  （解析 `internal/pool/*.go` 的 import ⇒ 把 `gptrgtry/internal/...` 解析成目录 ⇒ 递归 ⇒
  断言闭包里任何文件都不 import `internal/imgapi`；只用 `go/parser`，不引外部依赖）。
  ⇒ 与本仓反复吃过的那碗饭（账本 M138/M153/M171/M175/M189/M224/M225/M231）同一个道理：
  **硬约束要有能真正抓住它的红灯**。
- **状态**：**fixed**（修复轮 1 已落地：T2.16 改成查**本地 import 闭包**；复审独立复现变体 c 会被抓住）

---

## M287 · **M-1：守卫把模块路径 `gptrgtry/internal/imgapi` 写死** ⇒ 改名后变成永绿空守卫

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 任务评审 Minor M-1
- **问题**：模块一旦改名（例如换成 `github.com/x/y`），守卫会去比一个**永远匹配不上**的旧路径
  ⇒ 变成**永绿**的空守卫 —— 与 M286 叠加起来更危险。
- **裁定**：**授权进修复轮 1**（从 `go.mod` 读 module 行拼出 `<module>/internal/imgapi`，
  或改成 `strings.HasSuffix(path, "/internal/imgapi")`）。一处小改，收益明确。
- **状态**：**fixed**（修复轮 1 已落地：模块名从 `go.mod` 读；复审用改名后的副本验证过守卫仍有效）

---

## M288 · **M-2：`-trimpath` 构建下守卫会「响亮地误红」**

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 任务评审 Minor M-2（评审者实测）
- **问题**：守卫用 `runtime.Caller(0)` 定位包目录；`go test -trimpath` 下拿到的是**模块相对路径**
  ⇒ 扫不到任何 `.go` 文件 ⇒ 测试**直接红**（不是静默放过，这点比强），
  但任何 `-trimpath` 的构建/CI 会直接挂。
- **裁定**：**授权进修复轮 1**。改法提示：`go test` 运行时**当前工作目录就是包目录**
  ⇒ 用 `os.Getwd()` 兜底（不依赖 `runtime.Caller` 的绝对路径），或在两者间取其一。
- **状态**：**fixed**（修复轮 1 已落地：`os.Getwd()` 兜底；复审实测 `go test -trimpath` 绿）

---

## M289 · **M-3：守卫住在它守护的包旁边**（`internal/pool/errmap` 被删/改名 ⇒ 守卫跟着消失）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 任务评审 Minor M-3
- **问题**：评审者建议在 `internal/pool` 自己的 `package pool_test` 文件里也放一份。
- **裁定**：**不做**（登记）。理由三条：
  ① 守卫扫的是**别人的文件**（`internal/pool/*.go`），不是自己的家 ⇒
  它的「住址」与它守的东西无关；
  ② `internal/pool/errmap` 是本卡的核心产物，**没有**被删的计划；
  ③ **复制两份守卫会漂** —— 两份规则各改一处，就有一份在骗人。
  ⇒ 若 M286 的闭包检查落地，本条**大部分被顺带解决**（闭包检查天然覆盖「池本体 + 它依赖的包」）。
- **状态**：accepted（镜像接口不住在它守护的包旁边是对的 —— 它扫的是**别人的文件**、住址与它守的东西无关；且 M286 的闭包检查落地后本条大部分被顺带解决；复制两份守卫会漂 ⇒ 判定接受不做）

---

## M290 · **M-4：`lastError` 字段扫出来但从不断言**（死字段）⇒ 顺带钉住「库里不出现上游正文」

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 任务评审 Minor M-4
- **问题**：`rawRow.lastError` 读了不用。
- **裁定**：**授权进修复轮 1** —— **不是删掉，是补上断言**
  （403 ⇒ `last_error == "http_403"`；策略拒绝 ⇒ `"content_policy"`；冷却 ⇒ `"http_429"` …）。
  理由：这条断言顺带钉住一条**凭据约束** —— 库里只落**短标签**，
  **上游原文绝不进库**（规格 §4.2）。⚠️ 目前这条约束**只由结构保证**
  （`pool.Failure` 没有承载原文的字段），**没有任何测试直接断言它**。
- **状态**：**fixed**（修复轮 1 已落地：补了 `last_error` 断言 —— 429⇒`http_429`、401⇒`http_401`、403⇒`http_403`、额度⇒`quota_exhausted`、**策略拒绝⇒保持为空**（见 M295））

---

## M291 · **M-5：`Map` 用字面量 `0` 表示 `TriggerLeased`**（自证性差）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 任务评审 Minor M-5
- **裁定**：**授权进修复轮 1**（改成 `pool.TriggerLeased`，一个词）。
  理由：`state.go` 的 iota 顺序一旦变了，注释里「零值 = TriggerLeased」这句会**悄悄失真**；
  写成具名常量则**编译期**就会发现。
- **状态**：**fixed**（修复轮 1 已落地：写成 `pool.TriggerLeased` 具名常量）

---

## M292 · **M-6：库里只有一个账号 ⇒ 「落库到正确的行」是平凡成立的**

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 任务评审 Minor M-6
- **问题**：`insert(t, email)` 的 `email` 形参在 6 个用例里恒为 `acct-1@example.invalid`，
  且库里只有这一个号 ⇒ 「被更新的是**归还的那个**号」这件事**没有真正被验过**。
- **裁定**：**授权进修复轮 1**（补一条**两个账号**的用例 T2.18：
  归还 A ⇒ 断言 **A 变了、B 没变**）。
  理由：这是「更新错了行」这类缺陷的唯一防线，成本 ~30 行。
- **状态**：**fixed**（修复轮 1 已落地：补了 T2.18 两个账号的用例，断言 A 变、B 不变）

---

## M293 · **M-7：报告 §五 的引用与 brief 对不上**（「16 条」/「17 条」）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 任务评审 Minor M-7
- **裁定**：**不回改**（报告是**当时的快照**；M274/M278 已有先例）。
  ⇒ 登记，让读报告的人知道以**当前 brief**（17 条）为准。
  ⇒ brief 自己的计数不一致（15/17、M8~M14/M8~M15）由**协调方改生成脚本**修掉（M281）。
- **状态**：accepted（报告 §五 的引用与 brief 对不上（16/17 条）—— 报告是**当时的快照**，不回改；brief 自己的计数不一致由 M281 改生成脚本修掉 ⇒ 判定接受不做）

---

## M294 · ⚠️ **M264 的理由写反了**：仓库既有风格是**全角**中文标点，不是半角

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 任务评审（独立核实）+ 协调方复核
- **问题**：M264 的第 ③ 条写「注释用全角标点，与**本仓既有风格**（Go 注释里用半角 `,` `:` `;`）不符」。
  ⚠️ **这句是反的** —— 仓库既有风格恰恰是**全角**：
  `internal/pool/state.go` 56 处、`quota.go` 52 处、`lease.go` 50 处、`loader.go` 35 处、`errors.go` 33 处
  （全角 `，` `。` `：` `；`）。**实施者写的那份正是全角** ⇒ 与仓库一致，**不构成偏离**。
  ⇒ 错误的只有**理由**（不是结论）：M264 的结论「换成实施者真写的那份」依然正确 ——
  真正的理由是 **gofmt 排版**（列表项 + Tab 缩进续行会被重排），**不是标点**。
- **裁定**：**不回改 M264 的历史**（账本条目是当时的判断），**追加本条订正**。
  ⇒ **全局约束同步订正**：凡写「Go 注释用半角标点」的地方，改为「**全角中文标点**（仓库既有风格）」。
- **状态**：**fixed**（约束已订正；M264 的结论不变，理由以本条为准）

---

## M295 · 策略拒绝 ⇒ 库里**不写** `last_error`（`Scheduler.Release` 只在离开 `fresh` 时写）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 修复轮 1 实施者顾虑 1
- **问题**：M-4 原计划断言「策略拒绝 ⇒ `last_error == "content_policy"`」，
  但 `Scheduler.Release` **只在 `t.Next != StatusFresh` 时**调 `SetStatus`，
  而策略拒绝回到 `fresh` ⇒ **一次都不写 `last_error`**（实施者探针实测：
  `status="fresh" last_error 为空 forbidden=0`）。
  ⇒ 断言若照原样写就是**假断言**（要求库里有一个库不写的东西）。
- **裁定**：**接受实施者的改法**（断言改成「`last_error` **保持为空**」），**不改 `lease.go`**：
  1. 本卡**明令不许碰** `internal/pool/lease.go`（P3-4 的文件）；
  2. 「回到 fresh 就不写 last_error」在语义上**对** —— 策略拒绝**不是账号的错**
     （规格 §4.2：账号无罪），给它记一条「错误」反而会污染那一列；
  3. 这条断言反而**更强**地钉住了凭据约束 —— 「策略文案绝不进库」。
  ⇒ 若将来要「回到 fresh 但也记原因」，那是 **P3-4 / P4-1 的契约变更**，需单独拍板。
- **状态**：**accepted**（判定接受，实现已按此落地）

---

## M296 · 闭包检查把 `_test.go` 也算进「依赖边」⇒ **偏严**

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 修复轮 1 实施者顾虑 2
- **问题**：`importClosure` 用 `*.go` 通配 ⇒ **测试文件**也算依赖边。
  ⇒ 将来若池的某个测试文件 import 了 `internal/imgapi`，守卫会**误红**
  （那条依赖对生产构建其实不存在）。
- **裁定**：**接受**（**故意取舍**，实施者已在注释里写明）。理由：
  ① 这条守卫守的是**结构性的硬约束**，宁可偏严也不要漏 ——
  「漏」的代价是边界悄悄破掉（正是 M286 那条 Important 的由来）；
  ② 真被误红时，报错信息会**指名道姓**告诉你是哪个文件哪条 import ⇒ 改法一眼可见；
  ③ 当前耗时 0.01s ⇒ 偏严的代价可忽略。
  ⇒ 登记，让最终整枝评审知道这条守卫的**已知边界**。
- **状态**：accepted（闭包检查把 `_test.go` 也算进依赖边 ⇒ **偏严**，但守的是**结构性硬约束**、宁可偏严也不要漏（漏的代价是边界悄悄破掉），且误红时错误信息会指名道姓指出是哪个文件哪条 import ⇒ 判定接受不改）

---

## M297 · 复审新发现：修复轮新增的注释用了**半角**标点（与仓库**全角**风格不一致）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 修复轮 1 **定向复审**（新增问题，Minor）
- **位置**：`internal/pool/errmap/errmap.go` 的 `Map` 内注释（修复轮 1 新写的那三行）
  与 `Map` 的 doc 注释第一行。
- **问题**：新注释沿用了 brief §三 里的**半角** `,`，而该文件其余注释全是**全角** `，`
  ⇒ **同一文件内风格不一致**。
  ⚠️ 根因在**规格源头**：方案 §三 那段参考实现本身就是半角 ⇒ 实施者是**逐字抄**的，
  **不是执行者抄错**，是规格的风格不对。
- **裁定**：**协调方直接修**（一个词的改动，不进修复轮 2）。
  理由三条：
  ① 复审把它定级为 **Minor**（不影响行为、不影响可读性）⇒ 按 SDD 规矩它**本不必进修复循环**；
  ② 但它是**修复轮 1 亲手引入的** ⇒ 与「修复自身没留下新东西」这条标准直接相关，
     顺手清掉比留给整枝评审更省事（改动 = 5 个标点字符）；
  ③ **方案 §三 必须同步改**，否则下一轮实施者还会照抄半角 ⇒ 改源码 + 改方案一起做。
  ⇒ 已把 `internal/pool/errmap/errmap.go` 的**注释里半角标点清零**，
    方案 §三 同步换成同一份（保持「方案 == 实现」不变式）。
- **状态**：accepted（前提被 **M299** 推翻 —— 仓库风格是「句号全角 + 逗号/冒号/分号半角」；`internal/pool/errmap/errmap.go` 已由 **M300** 归一 ⇒ 本条无需再处理）

---

## M298 · P3-8 **新增**文件里还有大量**半角**标点（`errors.go` / `errmap_test.go`）

- **来源卡**：[P3-8](tasks/P3-8.md) Task 2 修复轮 1 **定向复审**（Out-of-Scope Observation）
- **问题**：`internal/pool/errmap/errmap_test.go` 的注释里半角标点约 **125** 处、
  `internal/pool/errors.go` 约 **30** 处 ⇒ 这两个是 P3-8 **自己新增**的文件，
  风格与仓库老文件（`state.go` / `quota.go` / `lease.go` / `loader.go` 的**全角**）不一致。
- **裁定**：**本轮不修，留给整枝评审统一处理**。理由：
  ① **纯风格、零行为影响**，且复审者自己把它归到「Out-of-Scope / 非阻塞」；
  ② 改动面大（上百行注释）⇒ 在**收尾归档**前动它，会把一次干净的收尾变成一次大 diff，
     反而增加回归面；
  ③ 全仓标点统一是**跨卡的横切事项**，该由整枝评审统一定调（连同 P3-9 方案 §三 里的 23 处）。
  ⇒ 登记在此，让整枝评审知道这件事**还没做**。
- **状态**：**accepted**（不做 —— 复核后确认：那些**半角**标点**正是**仓库风格，见 M299）

---

## M299 · ⚠️ **订正 M294：「仓库既有风格是全角」这个前提是错的**

- **来源卡**：[P3-9](tasks/P3-9.md) Task 1 **实施者主动提出**（报告 §5.1）⇒ 协调方复核确认：**实施者是对的**
- **M294 当时怎么得出的**：只数了**全角**标点的出现次数
  （`state.go` 61 个 `。`、`quota.go` 53 个 `。` …）就断言「仓库既有风格是**全角**」，
  ⚠️ **没有同时数半角** ⇒ 结论只对了一半。
- **真相（协调方复测）**：仓库既有风格是
  **句号 `。` 全角 + 逗号 `,` / 冒号 `:` / 分号 `;` / 括号 `(``)` 半角**。
  证据（**注释行**里的计数）：
  | 文件 | `。` | `,`（半角） | `，`（全角） |
  |---|---|---|---|
  | `internal/pool/state.go` | 61 | 15 | **0** |
  | `internal/pool/lease.go` | 50 | 38 | **0** |
  | `internal/pool/errors.go`（P3-8 Task 1）| 35 | 18 | **0** |
  | `internal/pool/quota.go` | 53 | 19 | **0** |
  | `internal/pool/errmap/errmap_test.go`（P3-8 Task 2）| 81 | 38 | **0** |
  | 全仓（105 个含中文标点的 .go 文件）| 3452 | 2121 | **54** |

  ⇒ **全角逗号只有 54 处，且基本都集中在最近几轮新写的文件里**（`errmap.go` 12 + `threshold.go` 13 + `threshold_test.go` 14）。
- **裁定**：**全局约束订正为**「Go 注释里的中文句子：**句号用全角 `。`**，**逗号/冒号/分号/括号一律半角**」。
  ⇒ M294 的**结论**（「换成实施者真写的那份」）**仍然成立**，但**理由是 gofmt 排版，不是标点**。
- **状态**：**fixed**（约束已订正；M294 的结论不变，**理由以本条为准**）

---

## M300 · 标点归一：`errmap.go` + P3-9 的两个新文件 + 两份方案的 §三 代码块

- **来源卡**：[P3-9](tasks/P3-9.md) Task 1（实施者顾虑 1）+ [P3-8](tasks/P3-8.md)（M297 的回退）
- **问题**：因为 M294 的错误前提，最近几轮产出的文件里混进了**全角逗号/冒号/分号**，
  与同包老文件（`state.go` / `lease.go` / `errors.go` / `quota.go`）**不一致**。
  ⚠️ `errmap.go` 更是**整个文件**都是全角（它是从**方案 §三**抄来的，而 §三 抄自实施者上一次写的那份）。
- **裁定**：**做归一**（纯注释标点、**零行为影响**）。理由：
  1. 同包内风格不一致 ⇒ 读代码的人会以为两种标点**有语义差别**（其实没有）；
  2. 账本里已经写错了前提（见 M299）⇒ 光改账本不改文件，下次还会有人照着错的前提写；
  3. 改动是**机械的**（`，`→`,`、`：`→`:`、`；`→`;`、`（`→`(`、`）`→`)`），
     **只作用于注释行**，代码与字符串一个字不动 ⇒ 回归面 ≈ 0。
  ⇒ 做法：**以「方案 §三 的参考实现」为准**（它本来就是对的），
  实施者把 `threshold.go` / `threshold_test.go` 的注释改回去；协调方把 `errmap.go` 改回去
  并把两份方案的 §三 同步。
- **状态**：fixed（标点归一已做：`internal/pool/errmap/errmap.go` 改回仓库风格（**句号全角 `。` + 逗号/冒号/分号半角**），P3-9 的 `threshold.go` / `threshold_test.go` 与两份方案的 §三 代码块同步 ⇒ 保持「方案 == 实现」不变式）

---

## M301 · P3-9 方案 §六 的 **M2** 写得太字面 ⇒ 按字面做会**编译红**（红因错位）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 1 实施者顾虑 2
- **问题**：§六 的 M2 写「`Validate` **删掉负数检查**」——
  删掉那几行之后 `fmt` 就变成**未使用导入** ⇒ **编译红**，而不是本表承诺的
  「负阈值不再报错 ⇒ T1.2 **断言级**红」。
  ⇒ **红因错位**（硬约束 #13：变异自证的要求必须与实现路径自洽）。
- **裁定**：**改写规格**（不逼实施者交一份交不出来的证据）：
  M2 改成「把负数检查改成**恒假**（如 `if false { ... }`）」⇒ 红因回到**断言级**，
  与 §六 表里写的「负阈值不再报错」一致。**实施者已经用这个等价改法跑出了断言级红** ⇒ 证据有效。
- **状态**：fixed（P3-9 方案 §六 的 M2 已改写成「把负数检查改成**恒假**（`if false { … }`）」⇒ 红因回到**断言级**，与表里写的「负阈值不再报错」一致）

---

## M302 · P3-9 方案 §六 的 **M4** 红因归属写错（T2.1 属 Task 2）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 1 实施者顾虑 3
- **问题**：§六 的 M4 写「红 T2.1」，但 **T2.1 是 Task 2 的端到端测试** ——
  Task 1 阶段它**还不存在** ⇒ Task 1 交不出这条证据。
- **裁定**：**改写规格**：M4 的红因改成「**T1.3**（Task 2 落地后 **T2.1** 也会红）」——
  红因同根（窗口没进 `SchedulerOptions`）。Task 1 阶段由 T1.3 抓住，Task 2 落地后 T2.1 也会红。
- **状态**：fixed（P3-9 方案 §六 的 M4 红因改成 **T1.3**（Task 2 落地后 **T2.1** 也会红），红因同根 ⇒ Task 1 阶段交得出这条证据）

---

## M303 · ⚠️ **I-1：T1.4 从零值 `opts` 起步 ⇒ 分不清「写 0」与「不写 0」**（Important）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 1 任务评审 Important I-1
- **位置**：`internal/pool/threshold_test.go` 的 `TestForbiddenPolicy_ApplyKeepsZeroThreshold`
- **问题**：`opts := pool.SchedulerOptions{}` 是**零值**，策略阈值也是 0
  ⇒ 断言 `opts.ForbiddenThreshold == 0` 在两种实现下都成立：
  - 原实现（**无条件写**）⇒ 0 ✓
  - 变异体 `if p.Threshold > 0 { opts.ForbiddenThreshold = p.Threshold }` ⇒ **不写**、仍是 0 ⇒ **照样绿**
  ⚠️ 而 T1.1 / T1.2 根本不调 `Apply`；T1.3 的阈值取 5 和 2（都 > 0）、负阈值那条走报错分支
  ⇒ **这个变异体会让 4 条测试全绿**，而它恰恰违反 L6 的明文。
  ⚠️ **现实场景**：网关先从别处拿到 `ForbiddenThreshold: 3`，再 `Apply(ForbiddenPolicy{Threshold: 0})`
  ⇒ 变异体下 3 被留下 ⇒ 用户明确要的「永不封号」变成「第 3 次 403 封号」，**且不报错**。
- **裁定**：**授权进修复轮 2** —— T1.4 改成**预填**非零阈值再断言它被写成 0；
  并在 §六 **新增一条变异 M1b**（`Apply` 只在 `> 0` 时写阈值）⇒ 把「0 被忽略」这个失败模式钉死。
  理由：这条测试是**本卡唯一**为 L4/L6 设计的测试，它不封住 ⇒ 本卡的核心保证没有证据。
- **状态**：**fixed**（修复轮 2，`0154ba2`：T1.4 预填 `ForbiddenThreshold: 3` 再断言被清成 0；新增变异 **M1b**；定向复审判定「I-1 已关闭」）

---

## M304 · **M-1：两处文档措辞与实际行为不一致**（「0 ⇒ DefaultSuspectWindow」）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 1 任务评审 Minor M-1（规格自带措辞）
- **问题**：`threshold.go` 的 `Window` 字段注释写「`0 ⇒ DefaultSuspectWindow`」、
  `Apply` 的注释写「`0` 表示「用兜底」」——
  但 `Apply` 在 `Window == 0` 时**根本不动** `opts.SuspectWindow`；
  只有当调用方的 `opts.SuspectWindow` 本来就是 0 时，
  结果才是 `DefaultSuspectWindow`（`lease.go:64-66` 兜底）。
  ⇒ 调用方若先设了 `opts.SuspectWindow = 45m` 再 `Apply(Window: 0)`，拿到的是 **45m**，不是 30 分钟。
- **裁定**：**授权改**（**只改注释**，零行为影响）。理由：
  ① 这是**会误导调用方**的措辞，而下一个消费者正是 P4-1（网关接线）；
  ② 改的是**注释**，不碰逻辑 ⇒ 回归面 ≈ 0；
  ③ 方案 §三 同步改（保持「方案 == 实现」不变式）。
- **状态**：**fixed**（修复轮 2，`0154ba2`：两处注释改成「0 ⇒ **不动** `opts.SuspectWindow`」；定向复审独立核实 `lease.go:64-66` 的兜底逻辑后判定「M-1 已关闭」）

---

## M305 · **M-2 / M-3 两条 Minor 判定接受**

- **M-2**：T1.2 的「错误文本不含凭据」是**弱断言**（只查 `@`/`token`/`password`/`cookie` 四个子串，
  而策略结构体里根本没有凭据字段 ⇒ 今天不可能触发，纯属防未来回归的护栏）。
  ⇒ **判定接受**：保留即可，但**不要**把它当成「凭据不进错误文本」已被证明
  （真正的证明在网关侧 P4-1）。
- **M-3**：报告 `P3-9-task1-report.md:17` 把**值接收者**写成了指针接收者（`(*ForbiddenPolicy).Validate()`）
  ⇒ **判定接受**（报告是**当时的快照**，代码与 §八 Produces 一致，无需回改）。
- **状态**：accepted（M-2：T2.2 的「错误文本不含凭据」是**弱断言**（只查 `@`/`token`/`password`/`cookie` 四个子串），但它是防未来回归的护栏 ⇒ 保留即可，别把它当成「凭据不进错误文本」已被证明；M-3：报告把值接收者写成指针接收者 —— 报告是当时的快照，代码与 §八 Produces 一致 ⇒ 两条都判定接受不做）

---

## M306 · P3-8 方案/卡片里的**多余代码围栏** ⇒ §四 之后的整段都渲染成了代码块

- **来源卡**：[P3-9](tasks/P3-9.md) Task 1 任务评审 Out-of-Scope Observation M-4
- **问题**：P3-8 的方案与卡片里各有一串**多余的 ```** ⇒
  ① 「## 四、端到端路径」这个标题被塞进代码块；
  ② 端到端路径图变成纯文本；
  ③ **§五/§六/§七/§八 整段都落在代码块里**（围栏奇偶性不对）——
     ⇒ 实施者读卡片时看到的是一大坨等宽字，很难读。
  ⚠️ **两个来源**：① **原始方案里本来就多一个**（写方案时漏了）；
  ② 协调方的 `sync_sec3.py` 替换 §三 代码块时**又多写了一个**
  （它自己补了一个闭合围栏，又把原来那个也留下了）⇒ 每跑一次多一个，本轮跑了两次。
- **裁定**：**已修**（删掉多余围栏，并给协调方自己的脚本打了补丁）。
  ⇒ 教训登记：**改 markdown 里的代码块**时，替换要**连围栏一起替换**，不要「补一个 + 留一个」。
  ⇒ 已加体检脚本（围栏总数 / 空块 / 未闭合 / 标题是否落在代码块里），四个编排文档都过了。
- **状态**：fixed（P3-8 的方案与卡片里多余的代码围栏已删（并给协调方自己的 `sync_sec3.py` 打了补丁）；已加体检脚本（围栏总数 / 空块 / 未闭合 / 标题是否落在代码块里），四个编排文档都过了）

---

## M307 · **M298 的措辞归正**（结论不变，措辞要跟 M299 一致）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 1 任务评审 Out-of-Scope Observation M-4
- **问题**：M298 写的是「P3-8 **新增**文件里还有大量**半角**标点 ⇒ 留待整枝评审统一处理」——
  ⚠️ 按 **M299** 的结论，那些**半角**标点**正是仓库风格** ⇒ M298 的**前提**写反了。
- **裁定**：**不回改 M298 的原文**（账本条目是当时的判断），**追加本条归正**：
  M298 讨论的那些半角标点**无需处理**；真正需要统一的是**全角**那几个文件，
  已由 **M300** 归一（`errmap.go`、`threshold.go`、`threshold_test.go`）。
  ⇒ 整枝评审时按本条读 M298。
- **状态**：fixed（措辞已归正：M298 讨论的那些**半角**标点**无需处理**，真正要统一的是**全角**那几个文件 —— 已由 M300 归一）

---

## M308 · **复审 Minor：`threshold_test.go` 里同类「用兜底」措辞还留着两处**（Minor，但**授权进修复轮 3**）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 1 **定向复审**（修复轮 2）新发现 Minor
- **位置**：`internal/pool/threshold_test.go`（`TestForbiddenPolicy_Apply` 内，约 69 行与 112 行）
- **问题**：M-1 只改了 `threshold.go`，**测试文件里的同类措辞没跟着改** ——
  「窗口 0 = 「用兜底」」与「0 的含义是「用兜底」，不是「窗口为零」」。
  ⚠️ 严格说「用兜底」只在**调用方本来就没设窗口**时才成立；
  而**同一个函数下面**的断言恰恰是「不覆盖调用方已设的 12m」
  ⇒ **注释与断言在同一段里口径相反**，读者会被带偏成「`Apply` 会把窗口设成默认值」。
- **裁定**：**授权进修复轮 3**（**只改注释**，零行为影响）。理由：
  ① 它**不是新问题**，而是 **M-1 修了一半**的残留 —— 同一种缺陷、同一个目的；
  ② 若只改 `threshold.go` 不改测试文件 ⇒ 「M-1 已关闭」这个结论**只对了一半**，
     而下一个消费者 P4-1 的人**会同时读这两个文件**；
  ③ 成本 = 2 行注释，回归面 ≈ 0，且实施者上下文还在（修复轮 ≤3 ⇒ 复用原实施者）。
- **状态**：fixed（修复轮 3，`7cbc7b0` —— 两处「用兜底」措辞改成「**不动**调用方已设的窗口（调用方没设过时由 `NewScheduler` 兜底为 `DefaultSuspectWindow`）」；实施者当场 diff 验证**非注释行逐字未变**，`grep 用兜底` 在两个文件里**已无残留**）
  ⚠️ 实施者当场 diff 验证**非注释行逐字未变**，`grep 用兜底` 在两个文件里**已无残留**）

---

## M309 · **§六 M5 的红因方向写反了**（规格订正）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 实施者顾虑 2
- **问题**：§六 M5 写「把 `count >= p.ForbiddenThreshold` 改成 `count > p.ForbiddenThreshold`」
  ⇒ 「恰好等于阈值时不该封却封了 ⇒ 提前一次」。
  ⚠️ 但 `state.go:218` 是 `if p.ForbiddenThreshold > 0 && count >= p.ForbiddenThreshold`
  ⇒ 改成 `>` 之后，**恰好等于阈值时不会封** ⇒ 是「**晚一次**触发」，**方向相反**。
- **裁定**：**实施者是对的**，方案 §六 M5 的「为什么会红」一栏已订正为
  「恰好等于阈值时**没封** ⇒ **晚一次**触发」；
  ⚠️ **「会让哪条红」（T2.2、T2.5）不变**，红因同族 ⇒ 变异本身照跑。
- **状态**：fixed（P3-9 方案 §六 的 M5「为什么会红」一栏已订正为「恰好等于阈值时**没封** ⇒ **晚一次**触发」；「会让哪条红」（T2.2、T2.5）不变）

---

## M310 · **§六 M6 的落点在当前数据结构下不可执行**（规格订正）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 实施者顾虑 1
- **问题**：§六 M6 写「`state.go` 的 `stepTimeElapsed` 里 `suspect` → `fresh` 时清零 `forbidden_count`」。
  ⚠️ 协调方已亲自核实：`Transition` 只有 `Next/Until/CountForbidden/ReleaseLease/Reason`
  （`state.go:117` 的 `CountForbidden` 只表示「**+1**」）⇒ **没有字段能表达「清零」**；
  状态机只产出迁移、**不写库**；`sqlite.SetStatus` / `sqlite.UpdateAccount` 都**明确不碰** `forbidden_count`
  （`sqlite.go:342` 注释：「计数只归 `IncrementForbidden` / `IncrementUsed` 管」）
  ⇒ 按原文改**改不动**，或改了也不产生该失败模式。
- **裁定**：**实施者是对的**；落点改到 **`sqlite.SetStatus`**（在 suspect → fresh 时顺带清零 `forbidden_count`）
  ⇒ **失败模式与原落点相同**（到期清零计数），红因仍是 T2.3（跨窗口累计失效）。
  ⚠️ **不给 `Transition` 加字段** —— 那是实现变更，超出本卡「纯测试」范围。
- **状态**：fixed（P3-9 方案 §六 的 M6 落点改到 `sqlite.SetStatus`（suspect → fresh 时顺带清零 `forbidden_count`）⇒ 失败模式与原落点相同，且**不给** `Transition` 加字段）

---

## M311 · Task 2 的 Step 2「跑测试确认失败」本轮**不适用**

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 实施者顾虑 3
- **问题**：brief 的 Step 2 要求「先写测试 ⇒ 跑 ⇒ 期望 FAIL」。
  ⚠️ 但隔离行为**早已存在**：P3-3 的状态机迁移规则、P3-4 的阈值回落、P3-1 的原子计数与候选 SQL
  ⇒ 本卡只补**阈值来源**与**端到端证明** ⇒ **新测试第一次跑就是绿的**。
- **裁定**：**接受**。本卡的「红」的证据由**变异 M5~M8** 提供（每条都真的红、且红因与 §六 一致）。
  ⇒ 实施者**没有偷改方案**，已在报告 §四 如实记录 ⇒ 判定**无缺陷**。
- **状态**：accepted（本卡的「红」的证据由变异 **M5~M8** 提供（每条都真红、且红因与 §六 一致）；新测试第一次跑就是绿，是因为隔离行为早已存在 ⇒ 实施者没有偷改方案、如实记录 ⇒ 判定接受不改）

---

## M312 · ⚠️ **P3-10 要补一条「走扫描器路径」的测试**（下游义务）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 实施者顾虑 4
- **问题**：「窗口到期」目前**没有扫描器**（P3-10 才做）
  ⇒ P3-9 的 8 条端到端测试是**测试里手工调状态机**模拟到期（`Step(TriggerTimeElapsed)` + `SetStatus` 写回库）
  ⇒ **没有覆盖扫描器自己的落库路径**。
  ⚠️ 而「到期回池时**不许**清 `forbidden_count`」正是 P3-9 的核心保证（L9）——
  扫描器那条路一旦顺手清了计数，**P3-9 的测试一条都不会红**（它们绕开了扫描器）。
- **裁定**：**已写进 P3-10 卡片**的「必须保证」表（新增一行义务）
  ⇒ P3-10 必须补一条**走扫描器**的测试，断言到期回池后 `forbidden_count` **仍被保留**。
- **状态**：fixed（P3-10 卡片 §七 的「必须保证」表已新增一行义务：P3-10 必须补一条**走扫描器**的测试，断言到期回池后 `forbidden_count` **仍被保留**）

---

## M313 · **M7 只覆盖「候选源(loader)路径」**，默认路径另有 Go 侧过滤

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 实施者顾虑 5
- **问题**：`Scheduler.pickCandidates`（`lease.go:167`）**有候选源** ⇒ 走 `Candidates`（→ `ListCandidates` 的 SQL）；
  **无候选源** ⇒ 默认路径走 `ListAccounts` + Go 侧 `Status != StatusFresh` 过滤
  ⇒ **M7（去掉 SQL 的 `WHERE status='fresh'`）抓不到默认路径**。
- **裁定**：**这是实现事实，不是缺陷** —— L11「`banned` 不再被取号」由**两处**各自保证
  ⇒ 方案 §六 M7 已补注。
  ⚠️ **措辞已订正**（任务评审后）：本条原先写「T2.6 **两路都断言**」，
  指的是「候选源路径上的**两条断言**」⇒ **歧义**。
  正确读法是「**两条取号路径**都要覆盖」：候选源路径（SQL 过滤）+ 默认路径（Go 侧过滤）
  —— 这与前半句「L11 由**两处**各自保证」才自洽。
  ⇒ 缺口由 **M315** 记录并修复。
- **状态**：**fixed**（规格已补注；措辞已订正，缺口转 M315）

---

## M314 · T2.8 把 `forbidden_count` **预置成 5**（> 阈值 3）—— 强于方案字面要求

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 实施者顾虑 6
- **问题**：实施者把 T2.8 的 `forbidden_count` 预置成 **5**（阈值是 3），
  而不是方案字面可以理解的 0/1。
- **裁定**：**接受**（**更强**，不是更弱）—— 预置 0/1 时「额度路径」与「suspect 路径」的差别看不出来；
  预置成 5 才真的证明「**403 计数已经超阈值也不影响额度这条线**」。
  ⇒ 方案 §五 T2.8 行已补注预置值 ⇒ 规格与实现**仍然自洽**。
- **状态**：accepted（T2.8 把 `forbidden_count` 预置成 5（> 阈值 3）—— **强于**方案字面要求：预置 0/1 时「额度路径」与「suspect 路径」的差别看不出来 ⇒ 接受实施者的加强）

---

## M315 · ⚠️ **Task 2 评审 Important：T2.6 只覆盖「候选源路径」，默认路径零断言**（Important）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 任务评审 **Important-1**
- **位置**：`internal/pool/threshold_test.go` 的 `TestBannedAccountIsNotPicked`
- **问题**：T2.6 接上 `opts.Candidates = pool.NewLoader(...)` ⇒ `pickCandidates` **永远走候选源分支**
  ⇒ 断言①（直接查 `ListCandidates`）与断言②（`Acquire`）**落在同一条 SQL 路径上**；
  「**无候选源 ⇒ 默认路径**」（`lease.go:176` → `ListAccounts` + Go 侧 `Status != StatusFresh` 过滤，
  `lease.go:186`）这条分支**在全部 12 条测试里从未被触发**。
  ⚠️ **证据**（评审者在**仓库外临时副本**里实测，仓库未动）：
  删掉 `lease.go:186` 的 `if a.Status != StatusFresh { continue }`
  ⇒ `go test ./internal/pool/... -count=1` **全绿**（pool / errmap / imgquota / sqlite 四包全过）
  ⇒ Go 侧那道过滤**没有任何断言咬它**。
  ⚠️ **不是行为缺陷**：`sqlite.go:528` 的 `claimAccount` UPDATE 还带 `WHERE id = ? AND status = 'fresh'`
  ⇒ 即使两道过滤都失效，`banned` 号也领不出去 ⇒ 这是**覆盖缺口**。
- **裁定**：**授权进修复轮 1** ——
  ① T2.6 补一个**不接候选源**的子场景（**默认路径**）：封禁 A 后 `Acquire` 必须拿到 B、且默认路径取不到 A；
  ② 在方案 §六 **新增变异 M9**（拆 Go 侧那道过滤）⇒ 让这条覆盖缺口**自己会红**。
  理由：Go 侧过滤是 L11 的**承重**实现，今天**没有任何测试钉住它**
  ⇒ 将来一次重构删掉它，全套测试照样绿 ⇒ 这正是本卡要防的「悄悄恢复」。
- **状态**：**fixed**（修复轮 1，`5bbddc4`：T2.6 拆成**两个子测试**（候选源路径 / 默认路径），各自自建 fixture；新增变异 **M9** 并实测红在「默认路径」子场景）

---

## M316 · **Task 2 报告的 M6 证据块被裁剪、汇总表漏了一条实际变红的测试**（Minor）

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 任务评审 Minor-1
- **位置**：`docs/orchestration/reports/P3-9-task2-report.md`（§三 M6 输出块 + 「变异结果汇总」表的 M6 行）
- **问题**：M6 输出块只列了 4 条 `=== RUN`，汇总表写「实际红的测试：T2.3(+T2.4、T2.5、T2.8)」；
  评审者复跑确认 **T2.2 在 M6 下也红**（`forbidden_count = 1; 想要 3`），报告未提。
- **裁定**：**授权在修复轮 1 一并补**（**只改报告，不动代码**）。
  理由：证据不完整会让整枝评审误判覆盖面；补一句「输出块为节选，实际 T2.2 也红」并把汇总表补齐即可。
  ⚠️ **不改变 M6 的有效性**（指定红 T2.3 红了、红因与订正后 §六 一致）。
- **状态**：**fixed**（修复轮 1，`1b77e0e`：报告已补「M6 输出块为节选，实际 T2.2 也红」，汇总表 M6 行补齐为 T2.2/T2.3/T2.4/T2.5/T2.8，五条变异输出块换成整包 `-v` 输出）

---

## M317 · T2.6「默认路径」子场景**依赖 `MaxCandidates = 1` 的截断语义**才能咬住 Go 侧过滤

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 **修复轮 1** 实施者顾虑 1
- **问题**：默认路径是「先按最少使用排序、**再**截到 `MaxCandidates`」
  ⇒ Go 侧那道过滤被删掉时，被封的 A（`used_count` 相同、id 更小）会排在 B **前面**，
  把 `MaxCandidates = 1` 的预算整个吃掉 ⇒ `Acquire` 报「没有可用的账号」⇒ 测试红。
  ⚠️ 实施者自报：**若将来有人把 `pickCandidates` 改成「先截断再排序」，这条会误红**。
- **裁定**：**接受现状，不改**。理由：
  ① 这个 red 因是**真信号**（不可用的号吃掉了取号预算 ⇒ 池子 starve），
     不是「为了红而红」的假信号；
  ② 「先截断再排序」与「排序规则（最少使用优先、id 小的优先）」的语义冲突
     —— 现有实现里排序在截断**之前**是有意为之（`lease.go` 注释写明），
     真要改成「先截断再排序」是**另一个改动**，到时候这条测试提醒它是合理的；
  ③ 改动成本（现在去改成「先过滤再排序」）会动到 `lease.go` 的排序语义 ⇒ 超出本卡「纯测试」范围。
  ⇒ 登记为**维护性提醒**：整枝评审时若看到 `pickCandidates` 的排序/截断顺序被调整，**要连带看这条测试**。
- **状态**：accepted（T2.6「默认路径」子场景依赖「先排序再截断」的语义才能咬住 Go 侧过滤；该红因是**真信号**（不可用的号吃掉了取号预算 ⇒ 池子 starve），不是「为了红而红」⇒ 判定接受不改，留作提醒）

---

## M318 · 两条取号路径**各自只被自己的变异抓住** ⇒ 覆盖面「刚好够」

- **来源卡**：[P3-9](tasks/P3-9.md) Task 2 **修复轮 1** 实施者顾虑 2
- **问题**：实测确认 **M7 只有「候选源路径」子测试红、M9 只有「默认路径」子测试红**，两条路径互不替代。
  ⚠️ 实施者自报：**若将来 `pickCandidates` 被重构成只有一条路径，其中一个子场景会变永绿**，
  需要有人记得收敛（那时应该把两个子场景合并，或补一条「该路径已不存在」的断言）。
- **裁定**：**接受，不改**。理由：
  ① 现在的状态正是本卡要的：**每条路径都有专属变异钉住**，覆盖面不缺；
  ② 「将来重构成一条路径」是**假设性重构**，为它今天的测试加防御属于 YAGNI；
  ③ 一旦真发生，两个子场景里**必有一个会红**（因为它的变异会让它红）⇒ 不会静默。
- **状态**：accepted（实测确认 **M7 只有「候选源路径」子测试红、M9 只有「默认路径」子测试红** ⇒ 每条取号路径都有专属变异钉住，覆盖面不缺；将来真重构成一条路径时两个子场景里**必有一个会红** ⇒ 判定接受不改，留作提醒）

---

## M319 · M3 的红因措辞在实现路径下**字面不可能出现**

- **来源卡**：[P3-10](tasks/P3-10.md) Task 1 **实施者顾虑 1**（实施者自报 DONE_WITH_CONCERNS）
- **问题**：方案 §六 M3 写的红因是「`cooldown` 里的号**被改成**、`quota_exhausted`」，
  但实现的下架是**走状态机**的（P3-3 的 R2：只有 `fresh`/`in_use` 能吃请求结果类信号）
  ⇒ 那次迁移在状态机里就被**拒掉**了 ⇒ 字面不可能出现「被改成」。
  实测红因：非 fresh 的号被拉进下架路径 ⇒ `Step` 报「不合法的状态迁移」
  ⇒ **整个事务回滚** ⇒ 额度事实也没写进去、整轮多记一次失败。
- **裁定**：**措辞订正（方案 §六 M3 行 + 卡片内嵌版同步订正），**不改实现**。**
  理由：① 根因一致（「非 fresh 的号被拉进下架路径」正是那道守卫要防的事），
  T1.3 确实变红；② 硬约束 #13：变异若在实现路径下不可能红（或红因对不上）
  就得**u6539措辞**，不得**u5f3a凑**；③ 实施者**没有**为了迎合措辞绕开状态机
  （那会违反「`state.go` 一个字不许改」的硬约束）。
- **状态**：fixed（P3-10 方案 §六 的 M3 行与卡片内嵌版已订正为实测红因（非 fresh 的号被拉进下架路径 ⇒ `Step` 报「不合法的状态迁移」⇒ 整事务回滚）；实现保持不变）

---

## M320 · 「额度还有（`remaining > 0`）⇒ 不下架」这条**反向护栏零断言**

- **来源卡**：[P3-10](tasks/P3-10.md) Task 1 任务评审 **Minor-1**
- **问题**：`internal/pool/quota.go` 里的 `*q.Remaining == 0` 是本次新增行为的**唯一触发点**，
  但全仓**没有任何一条用例断言「`remaining > 0` ⇒ 状态仍是 fresh」**。
  把它改成 `>= 0`（过度下架）⇒ **全仓全绿**。
- **裁定**：**accepted（当小正的补强项，留给整枝评审）**。理由：① 实现本身正确（评审已确认代码逻辑对），缺的是**测试断言**；
  ② 卡片 §五 未要求这条（T1.5 覆盖的是 `nil`，不是 `> 0`）；③ 项目体例不把 Minor 推进修复循环（评审结论是 Approved，无 Critical/Important）。
  ⇒ 已写进卡片 §七 第 6 条，**整枝评审时统一补**。
- **状态**：accepted（缺的是**测试断言**、实现本身正确（评审已确认代码逻辑对）：「`remaining > 0` ⇒ 状态仍是 fresh」这条反向护栏零断言 ⇒ 合入后补一条即可，不影响正确性）

---

## M321 · `in_use` 的号 + `remaining = 0` 零断言 ⇒ 守卫在 `in_use` 上才真正承重

- **来源卡**：[P3-10](tasks/P3-10.md) Task 1 任务评审 **Minor-2**
- **问题**：`applyQuota` 里的 `cur.Status != StatusFresh` 守卫，在 `cooldown` / `suspect` 上是**冗余**的
  （状态机的 R2 本来就会拒它们），**只有在 `in_use` 上守卫才真正承重**：R2 是允许 `in_use → quota_exhausted` 的。
  一旦有人误以为「R2 放行 ⇒ in_use 也该下架」而放宽守卫，
  `SetStatus` 会把在飞号的 `lease_token` 置空（`sqlite.go` 的 SetStatus 离开 `in_use` 时清租约字段）
  ⇒ **没有任何用例会红**。`quota_test.go` 全文没有出现过 `StatusInUse`。
- **裁定**：**accepted**（待整枝评审 triage）。实现本身正确，缺的是测试断言。
  ⇒ 已写进卡片 §七 第 6 条。
- **状态**：accepted（缺的是**测试断言**、实现本身正确：`applyQuota` 的 `cur.Status != StatusFresh` 守卫只有在 `in_use` 上才真正承重 ⇒ 合入后补一条 `StatusInUse` 用例即可）

---

## M322 · T2.14 的用例名与失败文案还是旧口径

- **来源卡**：[P3-10](tasks/P3-10.md) Task 1 任务评审 **Minor-3**
- **问题**：`TestQuotaChecker_RefreshDoesNotChangeStatus` 现在只对**非 fresh** 成立（同批的 T2.23 已改名为
  `..._SweepDoesNotChangeNonFreshStatus`），但用例名与失败文案仍写「巡检不改状态」。
  注释已改对、名字与文案没跟上 ⇒ 后来人读测试名会得到错误结论。
- **裁定**：**accepted**（一个名字 + 一句文案，便宜，留给整枝评审）。
- **状态**：accepted（用例名与失败文案还是旧口径（`TestQuotaChecker_RefreshDoesNotChangeStatus` 现在只对非 fresh 成立）⇒ 一个名字 + 一句文案，纯表述问题）

---

## M323 · T2.14（`Refresh` 路径）没断言「额度事实仍落库」

- **来源卡**：[P3-10](tasks/P3-10.md) Task 1 任务评审 **Minor-4**
- **问题**：T2.14 只查 status 与 status_until，没查 `image_remaining == 0`。
  T1.3 在 **Sweep** 路径上钉住了「非 fresh 的号，额度事实仍照旧落库」，
  但 **Refresh** 路径上的同一事实没有用例钉住。
- **裁定**：**accepted**（补一行断言，留给整枝评审）。
- **状态**：accepted（`Refresh` 路径没断言「额度事实仍落库」（`image_remaining == 0`）⇒ 补一行断言即可，实现已由 T1.3 在 `Sweep` 路径上间接证明）

---

## M324 · `remaining < 0` 的行为与 §3.3 参考实现不一致，且零用例钉住

- **来源卡**：[P3-10](tasks/P3-10.md) Task 1 任务评审 **Minor-5**
- **问题**：方案 §3.3 的参考实现写的是 `*q.Remaining > 0` 的否定形式
  ⇒ **负数也会被当下架处理**；实际实现用的是 `*q.Remaining == 0` ⇒ 负数不下架。
  实现的选择更稳（负数不是有意义的上游取值），但这是一处**对参考实现的行为偏离**，并未被任何测试钉住。
- **裁定**：**accepted**（用一行断言或一行注释固定它，留给整枝评审）。
- **状态**：accepted（`remaining < 0` 的行为与 §3.3 参考实现不一致，实现的选择更稳（负数不是有意义的上游取值）⇒ 用一行断言或一行注释固定它即可）

---

## M325 · `image_reset_at` 与 `status_until` 会随轮次分叉（设计使然，但要知道）

- **来源卡**：[P3-10](tasks/P3-10.md) Task 1 任务评审 **Minor-6**
- **问题**：号被标成 `quota_exhausted` 之后，后续每一轮 `applyQuota` 仍会 `SetQuota` 覆写 `image_reset_at`，
  而守卫（只对 fresh 下架）使 `status_until` 保持**首次标记**时的取值
  ⇒ 上游若之后改了 `reset_at`，库里**两处恢复时刻不再同源**。
  而 Task 3 的扫描器按 `status_until` 放号（方案 L3）⇒ 可能早于上游实际恢复。
- **裁定**：**accepted（设计使然，不改）**。理由：① 它是 **L3（到期只看 `status_until`）+ L11（只对 fresh 下架）** 的直接推论，
  修它就要让下架时刷新 `status_until` ⇒ 需要新增一条「重新标记」的路径，超出本卡范围；
  ② 本卡的方案已把它写进 §七 第 7 条，不会丢。
- **状态**：accepted（`image_reset_at` 与 `status_until` 分叉是 **L3（到期只看 `status_until`）+ L11（只对 fresh 下架）** 的直接推论 —— 修它就要让下架时刷新 `status_until`，需要新增一条「重新标记」路径，超出本卡范围 ⇒ 设计使然，记录提醒不改）

---

## M326 · ⚠️ **协调方上一轮的 gofmt 验证不完整** —— §3.2 的参考实现其实**不是** gofmt 干净的

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 **实施者顾虑 1**
- **问题**：卡片 §三 声称参考实现「`gofmt` 干净（照抄就能过 `git show :<file> | gofmt -d`）」，
  **但 §3.2 那段其实不是** —— 它的文档注释用了**缩进续行**（`//` 后面跟三个空格再接正文），
  Go 1.19+ 的 gofmt 会把缩进续行**重排成代码块**（`//` + `//\t…`）⇒ `gofmt -d` 非空。
  ⚠️ **责任在协调方**：上一轮我做编译验证时，把几段代码**拼成一个临时文件**再跑 gofmt，
  差异里混进了拼接产生的空行/末尾换行，我**只看了那一个文件的 diff**，
  **没有逐块单独验**（sqlite 那块被列进了 `gofmt -l` 的输出，我没细究）。⇒ 验证方法有洞。
- **裁定**：**措辞与代码都订正** —— §3.2 的两行缩进续行已改成与首行齐平（逻辑一字未改），
  §三 前言补了一句「**逐块验过 gofmt**」+「注释里不要写缩进续行」。
  ⇒ **实现侧无影响**（实施者早就改成了齐平的写法，且逻辑一字未改）。
- **状态**：**fixed**（方案与卡片已订正；验证脚本 `gofmt_check.py` 改成**逐块**检查）

---

## M327 · M9 的红因**不是**字面的「全表扫」

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 **实施者顾虑 2**
- **问题**：卡片 §六 M9 写「候选查询退化成全表扫」，实测退化成
  `SEARCH accounts USING INDEX idx_accounts_status (status=?)` —— 因为 `schema_index.sql` 里
  **还有** `idx_accounts_status(status)` 可用 ⇒ SQLite 不会退化成全表 `SCAN`，
  只是**用不上 `status_until` 那一列** ⇒ DB 侧仍要把符合 status 的全部行取出来再过滤 `status_until`。
  ⇒ 方向一致（O(账号数)），字面形态不同。
- **裁定**：**措辞订正**（按硬约束 #13：变异红因与方案写的对不上时改方案，不许硬凑），
  方案与卡片 §六 M9 行已改成实测形态。
- **状态**：fixed（P3-10 方案与卡片 §六 的 M9 行已改成实测形态：`SEARCH accounts USING INDEX idx_accounts_status (status=?)`（因为 `schema_index.sql` 里还有 `idx_accounts_status`），而不是全表 `SCAN accounts`）

---

## M328 · 到期查询的排序要 `USE TEMP B-TREE FOR ORDER BY`（固有形态，不是缺陷）

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 **实施者顾虑 3**
- **问题**：索引是 `(status, status_until)`，而排序要**跨 `status IN (三个值)`** 全局按 `status_until` 排
  ⇒ 走不了索引顺序 ⇒ SQLite 用临时 B 树排序。
  ⇒ 这**不是** O(账号数)：临时 B 树里装的**只是过滤后的候选行**（三个 status 各做一次
  `status_until <= cutoff` 的范围扫描）⇒ 规模 = 到期账号数，与账号总数无关 ✓。
- **裁定**：**accepted（不改）**。理由：① 另一个索引形状（`(status_until, status)`）能免掉临时 B 树，
  但那样 `status` 过滤就退化成逐行判断、扫描的行更多；② 两种形状的规模都**不随账号总数增长**
  ⇒ 没有可优化的地方；③ **T2.5 特意不断言「不含 TEMP B-TREE」** —— 那是 SQLite 的固有形态，
  断言它只会变脆（换个 SQLite 版本就红）。
- **状态**：accepted（到期查询走 `USE TEMP B-TREE FOR ORDER BY` 是**固有形态** —— 临时 B 树里装的**只是过滤后的候选行**，规模与账号总数无关 ⇒ 没有可优化的地方；T2.5 特意不断言「不含 TEMP B-TREE」，免得换个 SQLite 版本就红）

---

## M329 · `pool.ExpiringStatuses` 是**导出的可变切片**（全局可变状态）

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 任务评审 **Minor-1**
- **问题**：`internal/pool/store.go:72` 是 `var ExpiringStatuses = []Status{...}` ⇒ 任何包都能 `append` 或改元素，
  **静默改变** `ListExpired` 的候选集（`sqlite.go:462` 每次调用现读这个全局 var）。
  ⚠️ 而 `in_use` 一旦被误加进去，就是 T2.1 专门要挡的那类事故（正在干活的号被当成到期号）。
  注释里那句「不要改这个切片的内容」只是**约定**，挡不住误用。
- **裁定**：**accepted（待整枝评审 triage）**，本卡**不改**。理由：
  ① **实施者没做错** —— 方案 §3.1 的参考实现就是这个形状，brief 又要求「照抄 §3.1」
  ⇒ 这是**方案拍板的形状**，改它等于改方案；
  ② Task 3 马上要消费它 ⇒ 现在改形状会让 Task 3 的 brief 与 §3.4 对不上；
  ③ 风险是**假设性的** —— 全仓没有任何写者。
  ⇒ 整枝评审时统一处理：改成「未导出数组 + 导出函数返回副本」，或 `ListExpired` 内部只读拷贝。
- **状态**：accepted（`internal/pool/store.go` 的 `ExpiringStatuses` 是**导出的可变切片**（全局可变状态）⇒ 风险是假设性的（全仓没有任何写者），且改它等于改 P3-10 拍板的形状 ⇒ 整枝评审时统一改成「未导出数组 + 导出函数返回副本」即可）

---

## M330 · 亚秒截断边界 —— Task 3 的 `ExpiryGrace` 必须真的加在 cutoff 上

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 任务评审 **Minor-2**
- **问题**：`sqlite.go:470` 用 `cutoff.Unix()`（整数秒），而 `toDBTime` 也截断到秒
  ⇒ cutoff = `12:00:00.9` 时被截成 `12:00:00` ⇒ 恰好在 `12:00:00` 解封的号会被判成「已到期」。
  ⇒ 方案 L5 的 **1 秒保守余量（`ExpiryGrace`）必须加在 cutoff 上**才闭合。
- **裁定**：**accepted（已核对，无需改）**。协调方已核对方案 §3.4 的参考实现：
  `cutoff := now.Add(-ExpiryGrace)`（且注释写明「余量加在**候选筛选**上，状态机拿真实 now」）
  ⇒ **余量确实加在筛选上**，符合 L5。
  ⇒ 留给 Task 3 实施者的一条提醒：**照抄这一行，别把余量挪到状态机上**。
- **状态**：accepted（协调方已核对方案 §3.4 的参考实现：`cutoff := now.Add(-ExpiryGrace)` ⇒ 1 秒保守余量确实加在**候选筛选**上、符合 L5 ⇒ 实现已符合，只需留给 Task 3 实施者一条提醒）

---

## M331 · T2.5 的「不含全表 `SCAN accounts`」判据偏脆

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 任务评审 **Minor-3**
- **问题**：若 SQLite 将来给出 `SCAN accounts USING COVERING INDEX idx_accounts_status_until`
  （**实际有索引**，但被这条断言判成「全表扫描」误报），或文案再变，测试会因**性能之外**的原因红。
- **裁定**：**accepted（待整枝评审 triage）**。当前形态可接受（判据方向对，只是文案敏感）。
  ⇒ 整枝评审时可把判据收窄成「含 `idx_accounts_status_until` 且不含**不带** `USING` 的 `SCAN accounts`」。
- **状态**：accepted（T2.5 的「不含全表 `SCAN accounts`」判据偏脆（文案敏感）；**方向对**，只是可能被 SQLite 的措辞变化误报 ⇒ 整枝评审时把判据收窄即可）

---

## M332 · M9 的红因措辞 —— **已在卡片订正**，评审者看到的是订正前的来源

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 任务评审 **Minor-4**
- **问题**：评审者读到的是「候选查询退化成全表 `SCAN accounts`」，
  实测退化成 `SEARCH accounts USING INDEX idx_accounts_status (status=?)`。
- **裁定**：**fixed**。协调方在派发 Task 2 评审**之前**就已订正（提交 `78b882b`，账本 **M327**）：
  方案与卡片 §六 M9 行改成实测形态。
  ⇒ 评审者之所以仍读到旧措辞，是因为**Task 2 的 brief 不含 §六**（见 **M337**），
  它交叉核对的是**实施者报告 §7.2**（报告写于订正之前）。
  ⇒ 不是实现缺陷，也不是遗漏。
- **状态**：fixed（P3-10 协调方在派发 Task 2 评审**之前**就已订正（提交 `78b882b`、账本 M327）⇒ 评审者读到旧措辞是因为 Task 2 的 brief 不含 §六（M337），不是实现缺陷也不是遗漏）

---

## M333 · 两个几乎逐行重复的测试插入 helper

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 任务评审 **Minor-5**
- **问题**：`internal/pool/sqlite/sqlite_test.go:60`（`insertWithStatus`）与 `:2075`（`insertExpiring`）
  字段、token 占位、`FingerprintID: 1`、`DeviceID` 拼法完全一样，只差 `StatusUntil`。
- **裁定**：**accepted（待整枝评审 triage）**。纯测试代码的 DRY，不阻塞本卡。
- **状态**：accepted（两个几乎逐行重复的测试插入 helper（`insertWithStatus` / `insertExpiring`）⇒ 纯测试代码的 DRY，不阻塞任何卡）

---

## M334 · 包级测试变量 `expiredAt` 命名过泛

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 任务评审 **Minor-6**
- **问题**：`internal/pool/sqlite/sqlite_test.go:2093` 的 `var expiredAt = baseTime.Add(-time.Hour)`
  落在 `package sqlite` 的**包级**命名空间，后续卡片很容易撞名。
- **裁定**：**accepted（待整枝评审 triage）**。改成局部变量或函数更稳。
- **状态**：accepted（包级测试变量 `expiredAt` 命名过泛、落在 `package sqlite` 的包级命名空间 ⇒ 改成局部变量或函数更稳，属打磨项）

---

## M335 · 永久注释里的临时口径词「本卡」

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 任务评审 **Minor-7**
- **问题**：`internal/pool/store.go:201` 的「额度口径由**本卡**拍板」—— 卡片归档后「本卡」失去指代对象。
- **裁定**：**accepted（待整枝评审 triage）**。仓库既有风格有 `P3-8` / `M82` 这类**跨卡引用**（可接受），
  「本卡」宜改成稳定表述。
- **状态**：accepted（`internal/pool/store.go` 的永久注释里留着临时口径词「本卡」⇒ 卡片归档后失去指代对象；仓库既有风格有 `P3-8` / `M82` 这类跨卡引用（可接受）⇒ 宜改成稳定表述）

---

## M336 · 覆盖度两处小缺口

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 任务评审 **Minor-8**
- **问题**：① 没有「零候选」与错误路径用例；
  ② `status_until IS NOT NULL` 这条过滤（`sqlite.go:470`）**没有独立被钉** ——
  T2.1 的「不返回」是靠**状态过滤**达成的，
  「一个 `cooldown` 且 `status_until` 为 NULL 的号不返回」这条语义没有单独断言。
  ⚠️ 将来有人删掉 `IS NOT NULL` 时，SQLite 里 NULL 比较结果为 NULL（不匹配）**恰好仍安全** ——
  但那是**巧合**，不是钉住。
- **裁定**：**accepted（待整枝评审 triage）**。两条都不阻塞本卡。
- **状态**：accepted（覆盖度两处小缺口（零候选与错误路径用例、`status_until IS NOT NULL` 这条过滤没有独立被钉）⇒ 两条都不阻塞本卡）

---

## M337 · ⚠️ **Task 2 的 brief 不含 §六（变异自证表）** —— 工具切段行为

- **来源卡**：[P3-10](tasks/P3-10.md) Task 2 任务评审过程中的观察
- **问题**：`scripts/task-brief` 按 `### Task N` 标题切段，而 §六（变异自证）位于 §八 的 Task 划分**之前**
  ⇒ 只有**最后一个** Task（Task 3）的 brief 含 §六~§八，**Task 2 的 brief 不含 §六**
  ⇒ 评审者拿不到「M5~M9 的**预期红因**原文」，只能拿实施者报告里的红因做交叉核对。
- **裁定**：**accepted（工具行为，不改）**。影响有限：M5~M9 的**红**与**还原**仍被独立验证 ——
  评审者逐条核对了红因，并**独立复算**了工作区三份文件的 md5 与报告的 pristine 基线**逐字节一致**。
  ⇒ 且 M9 的措辞问题早已订正（**M332**）。
  ⚠️ **Task 3 的 brief 天然含 §六（M10~M14）+ §七 + §八** ⇒ 不受影响。
- **状态**：accepted（`scripts/task-brief` 按 `### Task N` 标题切段 ⇒ 只有**最后一个** Task 的 brief 含 §六~§八；M5~M9 的「红」与「还原」仍被评审者独立验证（逐条核对红因 + 复算三份文件的 md5 与 pristine 基线逐字节一致）⇒ 工具行为，不改）

---

## M338 · T3.5 只钉了 `100.7` 这一个点 —— 「`true` 恰好是整秒」的边界没测

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 实施者**顾虑 1**
- **问题**：实施者的推导是对的且更强 —— 落库 `S = floor(true)`，候选条件 `S <= floor(now)-1`
  ⇒ `true <= S+1 <= floor(now) <= now` ⇒ **放行时刻一定不早于真实重置时刻**（对**任意**小数成立）。
  ⚠️ 但**推导不是测试**：没测「`true` 恰好落在整秒上（如 100.0）」这条边界
  （那时放行条件是 `now >= 101` ⇒ 晚整整 1 秒，安全但更保守）。
- **裁定**：**accepted（待整枝评审 triage）**。实现正确，缺的是**一条边界用例**。
  ⇒ 整枝评审补一条：`true` 是整秒时也**不早放**。
  ✅ **Task 3 评审者独立复核并确认**：它把余量数学重推了一遍
  （`floor(true) ≤ floor(now)−1` ⇔ `floor(true) < floor(now)` ⇒ `true < now` ⇒ **恒不早放**），
  结论与实施者一致 ⇒ **缺口只在测试覆盖，不在实现**。
- **状态**：accepted（`T3.5` 只钉了 `100.7` 这一个点 ⇒ 「`true` 恰好是整秒」的边界没测；**实现正确**（评审者独立重推了余量数学，确认恒不早放）⇒ 缺口只在测试覆盖，合入后补一条边界用例即可）

---

## M339 · `ExpiryGrace` 是**常量**，不是可配项

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 实施者**顾虑 2**
- **问题**：1 秒余量是常量（brief §3.4 就是这么定的）。若将来落库精度变了
  （比如换 Postgres 存微秒），这个余量就**不再需要**（甚至多等 1 秒）⇒ 改它要改常量。
- **裁定**：**accepted（设计使然，本卡不改）**。理由：① brief 明确要求照抄 §3.4；
  ② 落库精度是**存储层实现**的事（`sqlite.toDBTime` 截断到秒）⇒ 余量跟着存储层走，
  存储层精度一变就该重估 —— 但那时**整个 `internal/pool/sqlite` 都要重估**，不是扫描器一个旋钮的问题。
  ⇒ 已写进卡片 §七：**P4-1 起扫描器时要知道「余量是常量」，且精度变更时要重估它**。
- **状态**：accepted（`ExpiryGrace` 是常量不是可配项，是 brief §3.4 拍板的；落库精度是**存储层实现**的事 ⇒ 精度一变就该重估整个 `internal/pool/sqlite`，不是扫描器一个旋钮的问题 ⇒ 设计使然，记录提醒不改）

---

## M340 · `Run` 在 ctx 已取消时仍会**先扫完一轮**才返回

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 实施者**顾虑 3**
- **问题**：`Run` 的语义是「**至少扫一轮**」（`Sweep` 在 `ctx.Err()` 检查之前）
  ⇒ ctx 取消后最多有一轮的滞后；实施者**没写测试钉这个行为**（brief 没要求）。
- **裁定**：**accepted（本卡不改）**。理由：① 「至少一轮」是 `Run` 的合理语义（首轮就要有产出）；
  ② brief 没要求钉它；③ 这不是 bug，是**调用方须知**。
  ⇒ 已写进卡片 §七 的 P4-1 义务：**起循环的人要知道「ctx 取消后最多滞后一轮」**。
- **状态**：accepted（`Run` 的语义是「**至少扫一轮**」（`Sweep` 在 `ctx.Err()` 检查之前）⇒ ctx 取消后最多滞后一轮是合理语义、不是 bug ⇒ 判定接受不改；已写进 P3-10 卡片 §七 的 P4-1 义务）

---

## M341 · `pool.ExpiringStatuses` 是导出的可变切片 —— **本卡是第二个消费者，风险面变大**

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 实施者**顾虑 4**（延续 **M329**）
- **问题**：`M329` 已记（Task 2 评审 Minor-1）。Task 3 的扫描器**也依赖它**（经由 `ListExpired`）
  ⇒ 别人往那个切片里塞 `in_use`，扫描器就会开始**误恢复正在干活的号**。
- **裁定**：**accepted（待整枝评审 triage，⚠️ **优先级提高**）**。理由同上：**方案拍板的形状**，本卡不改；
  但消费者从 1 个变 2 个 ⇒ 整枝评审**应当**处理（未导出数组 + 导出函数返回副本）。
- **状态**：accepted（`pool.ExpiringStatuses` 是导出的可变切片，消费者从 1 个变 2 个（`ListExpired` 也依赖它）⇒ 别人往里塞 `in_use`，扫描器就会误恢复正在干活的号；**为什么现在不用改**：这是**方案拍板的形状**，改它要动 `internal/pool` 的导出面 ⇒ 留给整枝评审处理，优先级已提高）

---

## M342 · `status_until` 与 `image_reset_at` 分叉 —— **本卡让它第一次真的生效**

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 实施者**顾虑 5**（延续 **M325**）
- **问题**：号被标成 `quota_exhausted` 后，后续每轮巡检仍会覆写 `image_reset_at`，
  而 `status_until` 保持**首次标记**时的取值。扫描器**只按 `status_until` 放号**（L3）
  ⇒ 可能**早于**上游实际恢复。
  ⚠️ **本卡让这个风险第一次真的生效**（以前根本没人放号）。
- **裁定**：**accepted（待整枝评审 triage，⚠️ **优先级提高**）**。理由：① 它是 **L3 + L11 的直接推论**，
  本卡**不改**（要改就得让下架时刷新 `status_until` ⇒ 需要一条「重新标记」的路径，超出本卡范围）；
  ② **失败模式是有界的**：放早 ⇒ 该号此时是 `fresh` ⇒ 下一轮额度巡检（`applyQuota` 只对 `fresh` 下架）
  会**重新**把它标成 `quota_exhausted` ⇒ **最坏浪费一次请求**，不是风暴。
  ⇒ 整枝评审要么接受这个有界失败，要么加「重新标记时刷新 `status_until`」的路径。
- **状态**：accepted（`status_until` 与 `image_reset_at` 分叉 ⇒ 放号只按 `status_until`，可能早于上游实际恢复；**为什么现在不用改**：它是 **L3 + L11 的直接推论**，本卡不改（要改得加一条「重新标记」路径，超出本卡范围），且**失败模式有界** —— 放早最多浪费一次请求，下一轮额度巡检会重新下架）

---

## M343 · T3.7 钉的是「读失败」，「`SetStatus` 写失败」路径**无测试证据**

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 实施者**顾虑 6**
- **问题**：brief 的措辞是「一个账号写库失败（用内嵌 `pool.Store` 的 fake 让某个 id 的**读失败**）」
  —— 括号里给的就是**读失败**的做法，实施者照做 ⇒ 「写失败」这条路径没有单独钉住。
  实施者推断它会走同一错误分支被隔离，但**推断不是证据**。
- **裁定**：**accepted（待整枝评审 triage）**。实施者**没做错**（照 brief 的括号做）；
  缺的是一条「`SetStatus` 写失败也被隔离」的用例 ⇒ 整枝评审补。
- **状态**：accepted（T3.7 只钉了「读失败」，「`SetStatus` 写失败」这条路径无测试证据；**为什么现在不用改**：实施者**照 brief 的括号做、没做错**，缺的只是一条用例 ⇒ 推断不是证据，补一条断言即可）

---

## M344 · `expiry_test.go` 复用 `quota_test.go` 的 helper ⇒ 两文件耦合

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 实施者**顾虑 7**
- **问题**：`expiry_test.go` 复用 `quota_test.go` 的 `insertAccount` / `fakeProber` / `newChecker` / `ptrInt`
  （同一个 `package pool_test`）⇒ 将来改 `insertAccount` 的签名，两个文件会**一起编译失败**。
- **裁定**：**accepted（记录提醒）**。耦合是**编译期**的（一起红，不会静默出错）
  ⇒ 优于「复制一份 helper」（那会漂移）。这是**可接受**的取舍。
- **状态**：accepted（`expiry_test.go` 复用 `quota_test.go` 的 `insertAccount` / `fakeProber` / `newChecker` / `ptrInt` ⇒ 两文件耦合；**为什么现在不用改**：耦合是**编译期**的（一起红，不会静默出错），优于「复制一份 helper」让两份夹具漂移）

---

## M345 · 「实现提交里带报告文件」是**仓库既有惯例**，不是越界

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 实施者**顾虑 9**
- **说明**：Task 3 的提交 `d829094` 里有 `docs/orchestration/reports/P3-10-task3-report.md`。
  Task 2 的实现提交 `2b65559` 同例（实现 + 报告同一提交）⇒ **仓库惯例**。
  ⇒ 记一笔，避免以后被误判为「实施者越界提交了文档」。
- **状态**：accepted（「实现提交里带报告文件」是**仓库既有惯例**（`d829094` 与 `2b65559` 同例）⇒ 不是越界；**为什么现在不用改**：纯记账一条，无代码问题）

---

## M346 · `ExpiryScanner` **零值构造会 panic**（`time.NewTicker(0)`）+ 零值 `limit` 变成「不限」

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 任务评审 **Minor-1**
- **问题**：`internal/pool/expiry.go:181` —— `ExpiryScanner` 是**导出**结构体但字段全未导出
  ⇒ 外部可以写 `&pool.ExpiryScanner{}`：
  ① `interval == 0` ⇒ `time.NewTicker(0)` **panic**；
  ② `limit == 0` ⇒ 传给 `ListExpired` 被解释成「**不限**」⇒ 一轮**无界**地捞候选。
  参考实现同形 ⇒ **brief §3.4 拍板的形状**。
- **裁定**：**accepted（待整枝评审 triage）**。理由：
  ① **方案拍板的形状** —— 不是实施者的自由发挥；
  ② 现状**全仓没有任何地方**用零值构造（唯一构造点是 `NewExpiryScanner`，它把 `limit`/`interval` 都兜底了）
  ⇒ 风险是「将来误用」，不是「现在就会炸」。
  ⇒ 整枝评审若要修，**改 `Run` 一行**即可：入口补 `if s.interval <= 0 { s.interval = DefaultExpiryInterval }`
  （`limit` 同理兜底），或把结构体改成不可外部构造。
- **状态**：accepted（`ExpiryScanner` 零值构造会 panic（`time.NewTicker(0)`）+ 零值 `limit` 变成「不限」；**为什么现在不用改**：是 **brief §3.4 拍板的形状**，且全仓唯一的构造点 `NewExpiryScanner` 已把 `limit`/`interval` 兜底 ⇒ 风险是「将来误用」，不是「现在就会炸」）

---

## M347 · `ExpiryFailure.Reason` **原样存 `err.Error()`**（不做脱敏）⇒ 潜在凭据泄漏路径

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 任务评审 **Minor-2**
- **问题**：`internal/pool/expiry.go:119` 把 `err.Error()` **原样**存进报告的 `Reason`。
  brief §3.4 明文拍板「本扫描器**不做脱敏** —— 脱敏是**存储层实现方**的责任」。
  现状**安全**（评审核过 sqlite 侧的错误文本 `sqlite.go:315` / `:479` / `:764` **只含 id**，不含邮箱/代理口令）。
  ⚠️ 但扫描报告会进 **P4-x 的可观测链路** ⇒ 一旦将来某个存储层实现把凭据写进错误文本，
  报告会**泄凭据** ⇒ 违反全局硬约束「错误信息里不回显凭据」。
- **裁定**：**accepted（待整枝评审 triage）**。理由：
  ① **brief 拍板**（责任划分：存储层负责脱敏）⇒ 不是实施者的自由发挥；
  ② 但全局硬约束与它**有张力** ⇒ 整枝评审要么在扫描器侧加一道**最小脱敏**，
  要么在 `pool.Store` 的接口注释里**写死**「错误文本不得含凭据（邮箱/token/代理口令）」。
- **状态**：fixed（commit `57e3a8e` + `d15a844` —— 失败明细的 `Reason` 写入前一律过 `util.RedactText`；同时在 `pool.Store` 接口注释里写死「返回的错误文本不得含凭据」⇒ **两道防线**；额度巡检那条同类口子（M731 之外的 quota）也在修复轮 1 补上）

---

## M348 · 四条路径零断言 ⇒ **`Skipped` 字段从未被任何测试触及**

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 任务评审 **Minor-3**
- **问题**：`internal/pool/expiry.go:99-128` 的四条路径无任何断言：
  ① `ErrIllegalTransition` ⇒ 跳过（不算失败）；
  ② `tr.Next == acc.Status` ⇒ 跳过（`Skipped` 计数 +1）；
  ③ `store == nil`；
  ④ `ListExpired` 失败。
  ⇒ **`ExpirySweepReport.Skipped` 字段从未被任何测试触及** ⇒ 字段语义实际未被钉住。
  ⚠️ 而 `Skipped` 是**报告契约**里的字段（P4-x 的可观测链路要读它）。
- **裁定**：**accepted（待整枝评审 triage）**。实现分支判**对了**（评审核过 `state.go:249-269`：
  未到期返回 `Next==Status`、非候选状态返回 `ErrIllegalTransition`）⇒ 缺的是**断言**，不是逻辑。
  ⇒ 整枝评审补这几条断言。
- **状态**：accepted（`internal/pool/expiry.go:99-128` 的四条路径零断言 ⇒ `ExpirySweepReport.Skipped` 字段从未被任何测试触及；**为什么现在不用改**：实现分支判**对了**（评审核过 `state.go:249-269`）⇒ 缺的是断言、不是逻辑，补断言即可）

---

## M349 · `newExpiryStore` 与 `newQuotaStore` 近乎逐字重复

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 任务评审 **Minor-5**
- **问题**：`internal/pool/expiry_test.go:26` 与 `internal/pool/quota_test.go:42` 只差基准时刻。
  ⇒ 两份夹具会**漂移**。
- **裁定**：**accepted（待整枝评审 triage）**。纯测试夹具的 DRY，不阻塞本卡。
  ⇒ 整枝评审可把 quota 版参数化成 `newQuotaStore(t, base)`。
- **状态**：accepted（`newExpiryStore`（`expiry_test.go:26`）与 `newQuotaStore`（`quota_test.go:42`）近乎逐字重复 ⇒ 两份夹具会漂移；**为什么现在不用改**：纯测试夹具的 DRY，不阻塞合入）

---

## M350 · ⚠️ **Task 3 报告里的两处数据不准**（协调方已订正）

- **来源卡**：[P3-10](tasks/P3-10.md) Task 3 任务评审 **Minor-6**
- **问题**：① 报告 §一 的行数表写「`expiry.go` 236 行 / `expiry_test.go` 约 470 行」，
  实际是 **197 / 542** 行；
  ② 报告 §五.3 说「`Run` 在 ctx 已取消时仍会**先扫完一轮**」——
  **不准确**：`Sweep` 的 `ListExpired` 会**立刻**返回 ctx 错误 ⇒ **并没有真的扫完一轮**，
  真实差异只是 `report` 回调被**多调一次**（拿到一个 ctx 错误）。
  ⇒ 结论方向不变，但**描述**要改。
- **裁定**：**fixed**（协调方直接订正了报告文件的两处）。
  ⚠️ 记一笔的教训：**实施者自报的行数/行为描述**也可能不准 ⇒ 协调方在归档前要**逐条核对数字**。
- **状态**：fixed（协调方已直接订正 `docs/orchestration/reports/P3-10-task3-report.md` 的两处数据不准：行数表改成 197 / 542，描述改成「`report` 回调被多调一次」；**为什么算 fixed**：报告已改，事实已更正）

---

## M351 · ⚠️ **在飞（`in_use`）的号额度用完也不会被标** ⇒ 释放回 `fresh` 后仍会被取一次

- **来源卡**：[P3-10](tasks/P3-10.md) **协调方独立抽验**（临时探针，跑完即删）时发现
- **问题**：额度巡检的 `skip` 规则（P3-6 定，**本卡未改**）只排除 `banned` / `dead` / `disabled`
  与「刚查过」的号 ⇒ **`in_use` / `suspect` 的号也会被探测**。
  探针实测：三个号（`fresh` / `suspect` / `in_use`）**都被探测**，`Checked = 3`，
  额度事实（`image_remaining = 0`）**都落库**；
  但**只有 `fresh` 的那个被标成 `quota_exhausted`**（L11 的守卫：`cur.Status != StatusFresh` 就返回）
  ⇒ **`in_use` 的号额度用完了也还是 `in_use`**。
  ⇒ 等它释放回 `fresh`（`quota_checked_at` 刚被写过 ⇒ **30 分钟内**巡检会跳过它）
  ⇒ 这段时间里它会被照旧取号 ⇒ **撞 429** ⇒ 靠请求路径打冷却。
- **裁定**：**accepted（有界失败，与 L11 的取舍同源）**，**本卡不改**。理由：
  ① 这**不是本卡引入的** —— P3-6 早就在写额度事实；本卡只是新增了「事实 ⇒ 状态」这条**只对 `fresh` 生效**的路径；
  ② 失败模式**有界**：**最坏浪费一次请求**（与方案 §七 第 4 条对 `cooldown` / `suspect` 的说法完全同源），
  **不是风暴**；
  ③ 要修就得让下架**不只认 `fresh`** ⇒ 会破坏 L11 的时间线分离（`cooldown` 是 429 的时间线、额度是另一条）
  ⇒ 超出本卡范围。
  ⚠️ **但方案 §七 第 4 条只点了 `cooldown` / `suspect`，没点 `in_use`** ⇒ **补上这一条**，别让它悄悄溜过去。
- **状态**：accepted（`in_use` 的号额度用完也不会被标 ⇒ 释放回 `fresh` 后仍会被取一次（撞 429）；**为什么现在不用改**：**不是本卡引入**（P3-6 早就在写额度事实），且**失败模式有界** —— 最坏浪费一次请求 ⇒ 已在 P3-10 卡片 §七 第 4 条补上 `in_use`）

---

## M352 · ⚠️ P3-11 卡片「坑」里的说法**过时**：注册链路用的是 `auth.Chrome146UserAgent`，不是 `browserfp.UserAgents`

- **来源卡**：[P3-11](tasks/P3-11.md)（编排方补技术方案时**读代码核对**发现的）
- **原卡文字**：「注册链路目前没有绑 `internal/browserfp` 的模板（它用的是 `browserfp.UserAgents` 那个池）」
- **代码事实**：`cmd/regtest` 建 `register.Config` 时（`main.go:562-570`）**没有传 UserAgent**
  ⇒ `internal/register` 的 `newClient` 传的也是空串 ⇒ `internal/auth` 用的是
  **默认的 `auth.Chrome146UserAgent`**（`internal/auth/auth.go`），
  **不是** `internal/browserfp` 的 `UserAgents` 池（那是 `internal/fingerprint` 随机取 UA 时才用的）。
- **为什么重要**：卡片「坑」是**硬约束**（loop-prompt 硬性约束 #8）——
  执行者若照字面理解「注册链路用 `browserfp.UserAgents` 那个池」，
  可能会去改 UA 相关的东西（**本卡完全不碰 UA**）⇒ 越界。
- **裁定**：**fixed**（卡片文字已订正，并注明「本卡不碰 UA，只碰设备 id」）。
  ⚠️ 顺带记一笔：**UA 这条线要不要固定下来，至今没人管** —— 那属于 P2-9 的邻接问题，
  **不在本卡范围**，留到整枝评审 triage。
- **状态**：fixed（P3-11 卡片「坑」里「注册链路用的是 `browserfp.UserAgents`」这句**已过时**（实际是 `auth.Chrome146UserAgent`）⇒ 卡片文字已订正，并注明「本卡不碰 UA，只碰设备 id」）

---

## M353 · ⚠️ **两段式注册全程用了两个设备 id**（注册一段一个、设密码那段又自己生成一个）

- **来源卡**：[P3-11](tasks/P3-11.md)（编排方补技术方案时**读代码核对**发现的）
- **代码事实**：`internal/register/register.go` 的 `startPasswordSetPhase`：
  ```go
  cfg := s.cfg
  cfg.Password = s.password
  next, err := StartPasswordSet(cfg)   // ← 另起一个客户端 ⇒ 另一个设备 id
  ```
  而 `internal/auth.NewClient` 在 `cfg.DeviceID == ""` 时 `util.NewUUID()` 自动生成一个
  ⇒ **第二段会话用的是另一个设备 id**。
  （对照：`ContinuePasswordless` **复用** `st.client` ⇒ 那一段没问题。）
- **影响**：同一个账号在注册流程里出现了**两个**设备 id —— 运营手上拿到哪个都不对；
  而「注册那一次真正用的设备 id」这件事本来就不唯一 ⇒ P3-5 的 L6 更落不了地。
- **裁定**：**本卡修**（P3-11 的 Task 1：`startPasswordSetPhase` 把
  `cfg.DeviceID = s.DeviceID()` 带走 ⇒ 全程同一个）。测试 T1.3 钉住。
- **状态**：fixed（两段式注册全程用了两个设备 id ⇒ **P3-11 Task 1** 已让 `startPasswordSetPhase` 沿用第一段的设备 id，跨阶段只生成一次）

---

## M354 · ⚠️ `-device-id` 在注册/登录链路里是**死的**，而它的默认值来自环境变量

- **来源卡**：[P3-11](tasks/P3-11.md)（编排方补技术方案时**读代码核对**发现的）
- **代码事实**：`cmd/regtest/main.go` 的 `-device-id` 旗标
  **只被 `-image` 动作使用**（`main.go:250` → `image.go:31-41`）⇒ 注册/登录**完全忽略它**；
  而它的默认值是 `os.Getenv("OPENAI_DEVICE_ID")` ⇒ **批量注册时若直接读它，
  所有账号会共用同一个设备 id**，正好违反「每号一个」。
- **裁定**：**本卡修**（P3-11 的 Task 2：用 `fs.Visit` 判断「命令行**显式**给了」，
  只有显式给了才进注册链路；`OPENAI_DEVICE_ID` 仍然只服务 `-image`）。
  测试 T2.6 / T2.9 钉住。
- **状态**：fixed（`-device-id` 在注册/登录链路里是**死的**、默认值来自环境变量 ⇒ **P3-11 Task 2** 已用 `fs.Visit` 判断「命令行**显式**给了」，默认值不再静默生效）

---

## M355 · ⚠️ 落盘清单的**文件路径**可能含邮箱 ⇒ 错误文本不许带路径

- **来源卡**：[P3-11](tasks/P3-11.md)（编排方补技术方案时**推导出来的**）
- **问题**：运营爱用账号名命名清单文件（`alice@example.com.jsonl`）⇒
  路径**本身就是凭据**。Go 的 `os` 包错误是 `*fs.PathError`，**自带路径**
  ⇒ 直接 `%w` 包装就会把邮箱带进错误文本 ⇒ 违反「错误信息里不回显凭据」。
- **裁定**：**本卡修**（`manifestError` 把 `*fs.PathError` 拆开，只取里头的裸 errno）。
  测试 T2.5 钉住（清单路径里放一个邮箱，断言错误文本里没有它）。
- **状态**：fixed（落盘清单的**文件路径**可能含邮箱 ⇒ **P3-11** 已让 `manifestError` 把 `*fs.PathError` 拆开、只取里头的裸 errno，错误文本不再带路径）

---

## M356 · ⚠️ **P3-11 方案 §3.1(d) 的参考实现有实质错误**（会让两段式注册直接跑不通）

- **来源卡**：[P3-11](tasks/P3-11.md)（协调方在**派发前核对真实代码**时发现）
- **方案原文**写的是：
  ```go
  next, err := StartPasswordSet(cfg)
  ...
  s.stage = StageDone
  s.tokens = next.tokens
  return s, nil
  ```
- **仓库里的真实实现**是：
  ```go
  next, err := StartPasswordSet(cfg)
  ...
  next.tokens = s.tokens
  return next, nil
  ```
- **为什么是实质错误**：第二段（设密码）是**另起的一条会话**，
  它带着**新的 auth_page**（建号那一刻第一条会话的 auth_page 就作废了，
  复用它调 `password/add` 服务端回 409 invalid_state —— 抓包报告 §12.2）。
  ⇒ **`return next` 才是对的**；返回 `s` 会把第二段那条会话**丢掉** ⇒
  第二个验证码**必然失败**（409 invalid_state）。
  ⇒ 照抄方案会把一条**今天能跑通**的流程改**坏**。
- **裁定**：**fixed** —— 方案 §3.1(d) 已订正为真实实现，并加了一句
  「**只加 `cfg.DeviceID = s.DeviceID()` 这一行**，其余一个字都不许改」。
  ⚠️ Task 1 的实施者**已经派出去**了 ⇒ 协调方用 `SendMessage` 把订正**直接发给它**
  （在它读方案之前送达），并补了一条「`Config` 结构体只加 `DeviceID` 一个字段、
  其它字段的注释一律保留」的最小改动要求。
- **状态**：fixed（P3-11 方案 §3.1(d) 的参考实现有实质错误（会让两段式注册直接跑不通）⇒ 方案 §3.1(d) 已订正为真实实现，并加了一句说明）
- ⚠️ **教训（跟 M326 同源，但更严重）**：M326 是「gofmt 验证方法有洞」，
  这次是「**参考实现本身写错了**」⇒ **参考实现不能凭印象写**，
  必须**逐行对照仓库里的真实代码**。下次的 checklist 要加一条：
  **方案里每一段「照抄」级别的代码，抄之前先 `grep` 一次真实实现。**

---

## M357 · ⚠️ 协调方在 Bash heredoc 里写 Go 代码块时，`
` 被吃成了真换行

- **来源卡**：[P3-11](tasks/P3-11.md)（协调方用 Bash + `<<'PY'` heredoc 跑 Python 改方案文件时踩到）
- **现象**：往方案里塞的 Go 代码块中，`fmt.Fprintf(w, "... : %s
", x)`
  里的 `
` 变成了**真换行** ⇒ Go 源码里字符串字面量跨行 ⇒ **编译不过**。
- **原因链**：工具调用的命令参数是 JSON 编码的 ⇒ 我写的 `\n` 在到达 shell 前
  已经被 JSON 解码掉一层 ⇒ Python 源码里剩下 `
` ⇒ 在**普通**（非 raw）三引号字符串里
  `
` = 反斜杠 + n … 再叠一层就变成真换行。
- **怎么发现的**：协调方跑「**逐块** `gofmt -d`」时那个块报
  `string literal not terminated` ⇒ 定位到是**真换行**，不是格式问题。
- **裁定**：**fixed** —— 改用 `chr(92) + 'n'` 拼字符串（不依赖源码里的反斜杠字面量）修复，
  重跑逐块 `gofmt -d` ⇒ **全部干净**。
- **状态**：fixed（协调方在 Bash heredoc 里写 Go 代码块时的反斜杠字面量问题 ⇒ 已改用 `chr(92) + 'n'` 拼字符串（不依赖源码里的反斜杠字面量）修复）
- ⚠️ **教训**：** heredoc 里塞 Go/Java/JS 源码时，别用普通三引号字符串** ——
  要么用 raw 字符串（`r"""..."""`），要么用 `chr(92)` 拼，
  **要么改用 `Write` 工具直接写文件**。⚠️ 而且**逐块验格式**这道工序救了它 ——
  否则这个坏块会被带进卡片、brief，最后被实施者照抄。

---

## M358 · ⚠️ 方案 §六 的 M1 / M2 **低估了**自己会打红哪些测试（实测各多红一条 T1.3）

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 1 实施者的变异自证证据）
- **表里写的**：M1 → T1.1、T1.4；M2 → T1.2。
- **实测**：M1 **额外**打红 T1.3，M2 **额外**打红 T1.3。
- **为什么**：
  - M1（`newClient` 不传 `DeviceID`）⇒ 第二段本来是**靠** `cfg.DeviceID = s.DeviceID()`
    把设备 id 带过去的；M1 让 `newClient` 根本收不到它 ⇒ 第二段又自己生成一个
    ⇒ **两段两个设备 id** ⇒ T1.3 自然红。
    ⇒ 这**恰恰就是**本卡要修的那个缺陷本身（M353）⇒ **红得更强，不是红得不对**。
  - M2（`DeviceID()` 改读 `s.cfg.DeviceID`）⇒ T1.3 里带一条「第一段的设备 id 必须非空」
    的守卫 ⇒ 读空的 cfg 时它也是空 ⇒ 顺带红。
    ⇒ 这条守卫是**为了**防止「两个都是空串也算同一个」的假通过 ⇒ **更严，不是更松**。
- **裁定**：**fixed**（方案 §六 的 M1 / M2 两行已按实测补上 T1.3 与原因说明）。
  ⚠️ **实现不动**（硬约束 #13：措辞要自洽，不是逼执行者改实现）。
  ⇒ 这与账本 **M319 / M327** 同源：**「变异会红几条」是预测，**
  **实测比预测更红不构成缺陷** —— 只要**红因正确**。
- **状态**：fixed（方案 §六 的 M1 / M2 低估了自己会打红哪些测试（实测各多红一条 T1.3）⇒ §六 的两行已按实测补上 T1.3 与原因说明）

---

## M359 · T1.3 缺「第二段**确实是另起的一条会话**」的守卫（防「拿自己比自己」的假通过）

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 1 任务评审的 Minor 1）
- **位置**：`internal/register/register_test.go` 的 `TestDeviceIDSameAcrossPasswordPhase`
- **问题**：T1.3 只断言「两段的 `DeviceID()` 相同」，**没有**断言「第二段确实是另一个会话」。
  ⇒ 万一将来 `s.password` 被丢掉、`SubmitOTP` 原样返回同一个 state，
  T1.3 就退化成「拿自己比自己」⇒ **仍然绿**，但它已经不再验证任何东西。
- **为什么现在不是 bug**：评审者**用探针实测**过 —— 第一段 client 指针 `0xc0002382d0`、
  第二段 `0xc0001c24b0` ⇒ 第二段确实是另一个客户端；且 M3（去掉那行携带）
  实测会打红 T1.3 ⇒ 说明 `SubmitOTP` 确实走到了第二段。
- **裁定**：**accepted**（测试加固，不是缺陷）。建议加一条阶段守卫
  （如 `st.kind == flowPasswordSet` / `st.Stage() == StageNeedOTP`）。
  ⇒ **进整枝评审 triage**，本轮不改（Minor 不进修复循环）。
- **状态**：accepted（T1.3 只断言「两段的 `DeviceID()` 相同」，没断言「第二段确实是另一个会话」（防「拿自己比自己」的假通过）；**为什么现在不用改**：是**测试加固**不是缺陷 —— 补一条阶段守卫即可，不影响实现正确性）

---

## M360 · `requestLog.queryValue` 把 `url.ParseQuery` 的错误吞掉返回空串

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 1 任务评审的 Minor 2）
- **位置**：`internal/register/register_test.go` 的 `queryValue`
- **问题**：query 真坏了的时候，测试失败信息会是 `device_id = ""`，
  而不是「query 解析失败」⇒ **排查要绕路**。
- **建议**：改成返回 `(string, bool)`，调用方在 `!ok` 时报「query 解析失败」。
- **裁定**：**accepted**（测试可诊断性）。⇒ 进整枝评审 triage。
- **状态**：accepted（`requestLog.queryValue` 把 `url.ParseQuery` 的错误吞掉返回空串 ⇒ 失败信息会指向 `device_id = ""`；**为什么现在不用改**：属**测试可诊断性**（建议改成返回 `(string, bool)`），不触及生产行为）

---

## M361 · `requestLog.queryValue` 取的是「该 path **最后一次**」的 query

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 1 任务评审的 Minor 3）
- **位置**：`internal/register/register_test.go` 的 `queryValue`
- **问题**：两段式流程里 `/api/accounts/authorize` 会被请求**两次**（第一段 + 第二段）⇒
  「取最后一次」对 T1.4 无害（它只请求一次），但将来有人断言**第一段**的 query
  会拿到第二段的值 ⇒ 排查绕路。
- **建议**：加注释说明该语义，或另给一个「按序号取值」的接口。
- **裁定**：**accepted**。⇒ 进整枝评审 triage。
- **状态**：accepted（`requestLog.queryValue` 取的是「该 path **最后一次**」的 query ⇒ 两段式流程里 `/api/accounts/authorize` 被请求两次时会取到第二段的值；**为什么现在不用改**：属**测试夹具的语义选择**（加注释说明，或另给一个「按序号取值」的接口），不影响生产）

---

## M362 · ⚠️ **第二段的 State 里 `cfg` 是零值**（`StartPasswordSet` 建 State 时不存 cfg）

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 1 任务评审的 Minor 4）
- **代码事实**：评审者探针实测 —— 第二段 State 的 `cfg.Email == ""`、`cfg.DeviceID == ""`。
- **为什么重要**：**本卡不依赖它**（设备 id 走的是 `client.Cfg`，不是 `cfg`）⇒ 现在没有 bug。
  但它与「设备 id 靠 `cfg` 往下带」的机制**相邻** ⇒
  将来第二段若还要再起会话（比如三段式），`cfg` 会是**空的** ⇒ 静默拿不到配置。
- **裁定**：**accepted**（观察项，非本卡引入）。
  ⇒ 建议在 `State.cfg` 的注释里点一句，或另开一卡。
  ⇒ 进整枝评审 triage。
- **状态**：accepted（`StartPasswordSet` 建 State 时不存 `cfg` ⇒ 第二段 State 的 `cfg` 是零值；**为什么现在不用改**：**非本卡引入**，且本卡不依赖它（设备 id 走的是 `client.Cfg`）⇒ 现在没有 bug，属观察项）

---

## M367 · ⚠️⚠️ **Critical**：T2.8/T2.9 让 `parseFlags` 继承环境变量 ⇒ 测试会**真的**打到 `auth.openai.com` 并**轮换掉运营的 refresh_token**

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审发现；协调方逐行核对确认）
- **成因链**：
  1. `cmd/regtest/main.go:439` `fs.StringVar(&o.refreshToken, "refresh-token", os.Getenv("OPENAI_REFRESH_TOKEN"), ...)`
     ⇒ `parseFlags` 把环境变量当旗标**默认值**；
  2. `main.go:367-368` `if o.refreshToken != "" { return actionRefresh }`
     ⇒ `resolveAction()` 变成 refresh；
  3. `main.go:553-554` `if o.resolveAction() == actionRefresh { return refreshTokens(o) }`
     ⇒ `run()` 走 refresh 分支，**根本没进注册链路**，而是拿 refresh_token 去**真的**换 token。
- **后果**：仓库文档里运营的正常工作流就是 `export OPENAI_REFRESH_TOKEN=...`
  （`docs/orchestration/tasks/P2-6.md`、`docs/proxy-pool.md`）
  ⇒ 在运营机器上跑一次 `go test ./...` 就可能把真号搞掉
  （服务端换 token 会**轮换并作废**旧的 refresh_token），
  同时**违反「测试全部离线」这条硬约束**。
- **同类风险**：`OPENAI_PROXY_FILE` / `OPENAI_PROXY_API` 有值时 `resolveProxy` 会去**探活**出口 IP。
- **为什么以前没暴露**：既有测试都是**手搓 `options{...}` 字面量**，不经过 `parseFlags`
  ⇒ 第一次把 env 默认值带进 `run()` 的就是本卡这两条新测试。
- **裁定**：**accepted（本卡修 —— 修复轮 1）**：测试要么不经过 `parseFlags`，
  要么先把相关环境变量 `t.Setenv(..., "")` 清掉；**必须留一道自证断言**
  （`opts.refreshToken == ""` 且 `resolveAction() == actionRegister`），
  以后有人新加 env 默认值忘了清，测试会**当场红**。
  ⚠️ 顺带要求审计整个 `cmd/regtest` 测试包。
- **状态**：fixed（⚠️ **Critical**：T2.8/T2.9 让 `parseFlags` 继承环境变量 ⇒ 测试会**真的**打到 `auth.openai.com` 并**轮换掉运营的 refresh_token** ⇒ 修复轮 1 已让测试不经过 `parseFlags`（离线夹具直造 options））
- ⚠️ **教训（写进整枝评审的 checklist）**：**「测试用 `parseFlags` 造 options」这条路径
  本身就是一条雷** —— 它把**开发机/运营机的环境**带进了测试。
  凡是「`parseFlags` → `run()`」的测试，都必须显式中和 env，
  或者干脆手搓 `options{...}` 字面量。

---

## M365 · ⚠️ `-manifest` 配 `-list-proxies` **静默无效**（L13 未满足）

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审发现；实施者的顾虑 #1 描述准确）
- **成因**：`validate()` 判的是 `o.resolveAction() != actionRegister`，
  而 `-list-proxies` 时 `resolveAction()` 落到**默认分支**（`actionRegister`）⇒ 校验放行；
  但 `run()` 里 `-list-proxies` 是**最先返回**的分支 ⇒ 清单永远不会被写
  ⇒ 「给了 `-manifest` 却什么都没发生」，**正是 L13 要避免的静默忽略**。
- **裁定**：**accepted（本卡修 —— 修复轮 1）**：`validate()` 加一条
  `if o.manifestPath != "" && o.listProxies { return errors.New(...) }`；
  补 T2.10。**方案 §3.2(c) 的参考实现已同步订正**（参考代码本身就有洞，
  而 L13 的**决策**是对的 ⇒ 改代码去满足决策，不是改决策迁就代码）。
- **状态**：fixed（`-manifest` 配 `-list-proxies` **静默无效**（L13 未满足）⇒ 修复轮 1 已在 `validate()` 里加一条互斥校验）

---

## M366 · `cmd/regtest` 的包注释「本工具不写任何凭据到磁盘」**已经不准确**

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的 Minor 4；协调方**升级为 Important**）
- **现状**：`cmd/regtest/main.go:33` 的包注释写着
  「凭据只从命令行、邮箱清单或环境变量来;**本工具不写任何凭据到磁盘**。」
  但本卡新增的 `-manifest` **就是把账号邮箱写到磁盘**（本项目把邮箱当凭据看 ——
  `outlook.txt` 不入库就是这个原因）。
- **为什么升级**：这条注释是**安全相关**的 —— 操作者读 `-h` 会拿它判断「什么能落盘」。
  注释骗人比没有注释更糟。
- **裁定**：**accepted（本卡修 —— 修复轮 1）**：改成准确表述 ——
  **token / 口令仍然不落盘**，但**账号邮箱会落进清单**；
  写明清单权限 0600、文件名建议 `accounts*.jsonl`、**别提交**。
- **状态**：fixed（`cmd/regtest` 的包注释「本工具不写任何凭据到磁盘」**已不准确**（它会写清单）⇒ 修复轮 1 已改成准确表述）

---

## M368 · `writeManifest` **一条测试都没有**（删掉两处调用，9 条测试仍然全绿）

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的 Minor 1；协调方**升级为 Important**）
- **问题**：T2.4/T2.5 测的是 `appendManifest`；**`writeManifest` 自己没有任何测试**。
  ⇒ 把 `run()` 里两处 `writeManifest(...)` 调用删掉，9 条测试仍然全绿
  ⇒ 本卡的核心交付没有端到端断言。
- **裁定**：**accepted（本卡修 —— 修复轮 1）**：补 T2.11
  （`writeManifest` 路径为空 ⇒ 不建文件；非空 ⇒ 追加一行 `{email, device_id}` 且不含 token）。
  ⚠️ **「`run()` → `writeManifest` 的接线」本轮不测** —— 见 **M364**。
- **状态**：fixed（`writeManifest` **一条测试都没有**（删掉两处调用，9 条测试仍全绿）⇒ 修复轮 1 已补 T2.11 把它钉住）

---

## M364 · ⚠️ `run()` → `writeManifest` 的**接线**无测试（要另搭假账号创建服务器）

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的 Minor 1；协调方裁定）
- **问题**：注册成功那条路径上「打印设备 id + 写清单」这**两行接线**没有端到端断言。
- **为什么不测**：`cmd/regtest` 现有的 `fakeAuthServer` 只覆盖 passwordless **登录**链路；
  要端到端跑完**注册**链路（含建号、换 token、两段式）得**另搭一个假账号创建端点**
  ⇒ 成本与本卡不成比例。
- **部分缓解**：链条的每一段都有断言 ——
  `State.DeviceID()` 读的是**发到上游的那一个**（Task 1 的 T1.1~T1.4）；
  `printTokens`/`printTokensTo` 打设备 id（T2.1~T2.3）；
  `writeManifest` 写一行不含 token（T2.11，本次补）。
  ⇒ 缺的是**那两行接线**。
- **裁定**：**accepted**，**本轮不做**，留给整枝评审 triage（账本里记着，别让它悄悄溜过去）。
- **状态**：accepted（`run()` → `writeManifest` 的**接线**无端到端断言（要另搭假账号创建服务器）；**为什么现在不用改**：本轮 brief 不要求、且要另搭假服务器 ⇒ 账本记着，合入后由整枝评审 triage）

---

## M363 · 方案 L5 的措辞与 §3.2(b) 的注释**互相矛盾**（配置文件里的 `device-id` 算不算「显式给了」）

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的「无法判定」条目）
- **矛盾**：L5 写「只在**命令行**显式给了时」；§3.2(b) 的注释写「只有**命令行/配置文件里**显式给了才算数」。
- **意图（从代码事实推出）**：L5 要防的是**环境变量默认值**（`OPENAI_DEVICE_ID`）被注册链路继承。
  配置文件里的 `device-id` 是**运营明确写的**，不是环境变量默认值
  ⇒ 应当算数。配置文件里的开关与命令行开关走**同一个 flag 包**解析
  ⇒ `fs.Visit` 天然看得到 ⇒ 实现是对的。
- **裁定**：**fixed**（方案的 L5 措辞改成「命令行**或配置文件**里给了都算」，
  并把理由写进决策表）。**实现不动**。
- **状态**：fixed（方案 L5 的措辞与 §3.2(b) 的注释互相矛盾（配置文件里的 `device-id` 算不算「显式给了」）⇒ 方案的 L5 措辞已改成「命令行**或配置文件**里给了都算」）

---

## M369 · T2.5 只覆盖了「打开失败」，没覆盖「写失败」

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的 Minor 2）
- **问题**：「写不进清单文件」那条错误路径与「打不开」共用 `manifestError`，但没有独立断言。
- **裁定**：**accepted**（覆盖度小缺口）⇒ 进整枝评审 triage。
- **状态**：accepted（T2.5 只覆盖了「打开失败」，没覆盖「写失败」（两者共用 `manifestError`）；**为什么现在不用改**：覆盖度小缺口，补一条独立断言即可）

---

## M370 · T2.7 只测了 `-login` 一个非注册动作

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的 Minor 3）
- **问题**：`-image` / `-refresh` / `-set-password` / `-watch` 没测
  （评审者用矩阵探针核实过：实现上确实都会报错）。
- **裁定**：**accepted**（覆盖度小缺口）⇒ 进整枝评审 triage。
- **状态**：accepted（T2.7 只测了 `-login` 一个非注册动作（`-image` / `-refresh` / `-set-password` / `-watch` 未测）；**为什么现在不用改**：覆盖度小缺口，合入后补）

---

## M371 · `writeManifest` 写的是 `o.email`，**没做大小写归一**

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的 Minor 5）
- **问题**：`run()` 里的邮箱比对用 `strings.EqualFold`（大小写不敏感），
  但清单里写的是命令行给的那个大小写 ⇒ 若导入文件里邮箱大小写与命令行不同，
  L11 的「靠邮箱对上号」会失效。
- **裁定**：**accepted**（影响很小）⇒ 进整枝评审 triage。
- **状态**：accepted（`writeManifest` 写的是 `o.email`，**没做大小写归一**（而 `run()` 的邮箱比对用 `strings.EqualFold`）；**为什么现在不用改**：影响很小 —— 只是清单里的大小写可能与库里不一致）

---

## M372 · 清单文件名约定只靠 `.gitignore` + 注释，**代码不强制**

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的 Minor 6）
- **问题**：运营用 `alice@example.com.jsonl` 这种名字会**绕过** `.gitignore` 的 `/accounts*.jsonl`
  ⇒ 清单（有账号邮箱）可能被误提交。
- **裁定**：**accepted**（L11 本身只要求「约定 + 文档写明别提交」）⇒ 进整枝评审 triage。
  ⚠️ 与 **M355**（路径可能含邮箱 ⇒ 错误文本不许带路径）同源。
- **状态**：accepted（清单文件名约定只靠 `.gitignore` + 注释，**代码不强制** ⇒ 运营用 `alice@example.com.jsonl` 这种名字会绕过 `.gitignore` 的 `/accounts*.jsonl`；**为什么现在不用改**：**L11 本身只要求「约定 + 文档写明别提交」** ⇒ 接受，合入后由运维手册补一句）

---

## M373 · 注册成功但**清单写失败** ⇒ 退出码 1，而 token **已经**打到 stdout 了

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的 Minor 7；实施者的顾虑 #4）
- **问题**：脚本化调用方得分清「注册失败」与「清单写失败」两种失败。
- **裁定**：**accepted（有意设计）** —— brief §3.3 明文要求「失败就让动作失败」
  （运营拿到「注册成功」的信号却没拿到设备 id ⇒ 下游导入会用另一个设备 id
  ⇒ 与本卡要解决的问题一模一样）。⇒ **提醒**，建议在操作手册里提一句。
- **状态**：accepted（注册成功但**清单写失败** ⇒ 退出码 1，而 token **已经**打到 stdout 了；**为什么现在不用改**：brief §3.3 明文要求「失败就让动作失败」⇒ **有意设计**，调用方按退出码分辨即可）

---

## M374 · 清单权限 0600 在 **Windows 上不生效**（Linux/WSL 才有效）

- **来源卡**：[P3-11](tasks/P3-11.md)（Task 2 任务评审的「无法判定」条目；实施者的顾虑 #2）
- **事实**：Windows 只把 mode 映射成只读属性，**ACL 不受 mode 控制**；
  且 mode **只在文件首次创建时**生效（实施者的顾虑 #3）。
- **裁定**：**accepted（观察项）** —— Go 语义正确，不是缺陷。
  ⇒ 若在意 Windows 上的实际权限，需要一次目标机器上的 `icacls` 实测 ⇒ 进整枝评审 triage。
- **状态**：accepted（清单权限 0600 在 **Windows 上不生效**（Windows 只把 mode 映射成只读属性，ACL 不受 mode 控制）；**为什么现在不用改**：Go 语义正确，不是缺陷）


---

## M375 · `networkEnvVars` 漏了 `OPENAI_PROXY_USER` / `OPENAI_PROXY_PASS`

- **来源卡**：[P3-11](tasks/P3-11.md)（修复轮 1 scoped re-review 的 Minor M1）
- **问题**：那张表自称「会让 `run()` 发真实网络请求的环境变量」，
  但这两项**不在表里**。评审者已核实：它们**单独不会**触发网络
  （`resolveProxy` / `listProxyPool` 在无池无 `-proxy` 时提前返回），
  ⇒ 对「会不会发网络请求」这个判据**表的覆盖是完整的**；
  但它们是**凭据**，从「环境中性」的角度看是个缺口
  —— 将来有人给旗标加 `os.LookupEnv` 默认值、或改了 `resolveProxy` 的提前返回，
  这两项就会漏。
- **裁定**：**accepted**（成本一行，但 Minor 不进修复轮）⇒ 进整枝评审 triage。
- **状态**：accepted（`networkEnvVars` 漏了 `OPENAI_PROXY_USER` / `OPENAI_PROXY_PASS` ⇒ 离线夹具可能继承真实代理口令；**为什么现在不用改**：成本一行，但 Minor 不进修复轮 ⇒ 合入后补）

---

## M376 · `parseFlagsOffline` 硬断言动作是「注册」

- **来源卡**：[P3-11](tasks/P3-11.md)（修复轮 1 scoped re-review 的 Minor M2）
- **问题**：`parseFlagsOffline` 里写死了 `resolveAction() == actionRegister`。
  这是**刻意**的（实施者自己承认），但它给未来埋雷：
  将来写登录 / 生图链路测试的人会先撞上它、再去绕过它。
- **裁定**：**accepted**（有意设计，不是缺陷）⇒ 建议整枝评审时
  改成带 `want action` 参数的版本，或把函数改名为 `parseFlagsOfflineForRegister`。
- **状态**：accepted（`parseFlagsOffline` 硬断言动作是「注册」；**为什么现在不用改**：**有意设计**，不是缺陷（离线夹具只服务注册路径））

---

## M377 · `clearNetworkEnv` 用「置空」而不是「unset」环境变量

- **来源卡**：[P3-11](tasks/P3-11.md)（修复轮 1 scoped re-review 的 Minor M3）
- **问题**：`t.Setenv(key, "")` 把变量置成空串。`parseFlags` 用的是 `os.Getenv`
  ⇒ 现在**等价**；但将来某个默认值改成 `os.LookupEnv` 判「存在」就会漏。
- **裁定**：**accepted**（前提成立才等价 ⇒ 注释里已点明这个前提）⇒ 进整枝评审 triage。
- **状态**：accepted（`clearNetworkEnv` 用「置空」而不是「unset」环境变量；**为什么现在不用改**：前提（用 `os.Getenv` 而非 `os.LookupEnv`）成立时二者等价，注释里已点明这个前提）

---

## M378 · 包注释写「清单文件权限 0600」，没提 **Windows 上不生效**

- **来源卡**：[P3-11](tasks/P3-11.md)（修复轮 1 scoped re-review 的 Minor M4）
- **问题**：`cmd/regtest/main.go` 的包注释让运营以为清单文件一定是 0600，
  但 Windows 的 NTFS ACL **不受 mode 控制**（mode 只映射成只读属性），
  且 mode **只在文件首次创建时**生效（已存在的 0644 文件不会被纠正）。
- **裁定**：**accepted（文案问题）** ⇒ 与 **M374** 同源，M374 记的是事实、M378 记的是注释措辞；
  整枝评审时一起把注释改成「尽量用 0600 创建（Windows 上不生效）」。
- **状态**：accepted（`cmd/regtest` 的包注释写「清单文件权限 0600」，没提 **Windows 上不生效**；**为什么现在不用改**：纯文案问题（与 **M374** 同源：M374 记事实、M378 记措辞）⇒ 合入后一并订正）

---

## M379 · T2.12 的**实现强于** brief 的字面写法（brief/方案措辞已由协调方订正）

- **来源卡**：[P3-11](tasks/P3-11.md)（修复轮 1 scoped re-review 的 Minor M5）
- **问题**：brief 与方案里 T2.12 那行写的是「用 `parseFlags` 造 options 后 ⇒
  `opts.refreshToken == \"\"`」；实施者实现的是**两半**：先断言**裸 `parseFlags`
  确实会继承**（钉住根因），再断言 **`parseFlagsOffline` 之后**才为空。
  ⇒ 实现**更强**（把根因钉成了断言），但 brief 的**字面**写法不可满足
  —— 将来拿 brief 对账的人会判「不符」。
- **裁定**：**已订正**（协调方把方案与卡片里的 T2.12 那行改成两半的写法，
  与实现对齐；**代码不动**）。
- **状态**：fixed（T2.12 的**实现强于** brief 的字面写法 ⇒ 协调方已把方案与卡片里的 T2.12 那行改成两半的写法（措辞订正））

---

## M380 · T2.11 没覆盖 `deviceID == ""` 的情形

- **来源卡**：[P3-11](tasks/P3-11.md)（修复轮 1 scoped re-review 的 Minor M6）
- **问题**：`writeManifest(o, "")` 会往清单里写一行 `device_id` 为空的记录，
  而 T2.11 没有这个子用例。当前 `run()` 只会传真设备 id ⇒ 属**覆盖度小缺口**。
- **裁定**：**accepted** ⇒ 进整枝评审 triage。
- **状态**：accepted（T2.11 没覆盖 `deviceID == ""` 的情形（`writeManifest(o, "")` 会写一行空 `device_id`）；**为什么现在不用改**：纯覆盖度小缺口，合入后补）

---

## M381 · ⚠️【提级为 Important】「注册成功 ⇒ 清单里有一行」这条**接线没有测试守护**

- **来源卡**：[P3-11](tasks/P3-11.md)（修复轮 1 scoped re-review 的 §四·6
  「无法从 diff 判定」条目；与 **M364** 同源）
- **问题**：`run()` 里那两处 `writeManifest(o, st.DeviceID())`（注册成功 / 第二段失败）
  **没有任何测试覆盖**。scoped re-review **实测**：把两处调用换成 no-op stub，
  **整个 `cmd/regtest` 包仍然全绿** ⇒ ⇒ **本卡的核心交付目前是「裸奔」的**：
  有人把接线删掉，测试不会红。
- **裁定**：**accepted（但提级为 Important）** —— 协调方上一轮按「与实现不成比例」驳回过
  （M364：端到端跑一次真注册代价太大）；复评给出了**更便宜的反证**
  （用 stub 替换接线即可观察）⇒ 结论从「成本太高」变成「**可以低成本补上**」。
  ⇒ 留到整枝评审时决定补法（最小可行：给 `run()` 的注册分支注入一个假注册结果，
  断言清单里确实多了一行）。
- **状态**：accepted（Important 级：「注册成功 ⇒ 清单里有一行」这条**接线没有测试守护**；**为什么现在不用改**：提级为 Important，但**实现本身是对的** ⇒ 缺的是端到端断言（要另搭假账号创建服务器），合入后由整枝评审补）

---

## M382 · 卡片「坑」说 `UpdateAccount` 会连带写额度字段 —— **已过时**

- **来源卡**：[P3-13](tasks/P3-13.md)（补方案时读代码核对现状）
- **事实**：`pool.Store.UpdateAccount` 的接口注释明写「**不改额度字段**
  (image_remaining / image_reset_at / quota_checked_at):额度**只归 SetQuota 管**」，
  sqlite 的实现也确实不写这三列 ⇒ 卡片那条理由**已经不成立**（额度口径在 P3-6/P3-10 那一轮改掉了）。
- **裁定**：**fixed（卡片文字已订正）** ⇒ 本卡顺带把那条坑改写成「`UpdateAccount` 是宽写」的真实现状。
- **状态**：fixed（卡片「坑」说 `UpdateAccount` 会连带写额度字段 —— **已过时** ⇒ 卡片文字已订正成「`UpdateAccount` 是宽写」的真实现状）

---

## M383 · 落 token **不用** `UpdateAccount`，改用新增的窄写 `Store.SetTokens`

- **来源卡**：[P3-13](tasks/P3-13.md)（方案 L4）
- **问题**：`UpdateAccount` 是**宽写**（连带写 fingerprint_id / device_id / session_id /
  last_error / proxy_url / proxy_identity，还带 device_id 非空守卫）
  ⇒「只换两个 token」用它属于**顺带改别的字段**，与本仓「一个事实只归一个方法管」的口径相反
  （`SetQuota` 就是这个口径的先例）。
- **裁定**：**accepted（本卡改）** ⇒ 本卡给 `pool.Store` 新增 `SetTokens(ctx, id, access, refresh)`。
- **状态**：fixed（落 token **不用** `UpdateAccount`（宽写），改用新增的窄写 `pool.Store.SetTokens(ctx, id, access, refresh)` ⇒ 本卡已落地）

---

## M384 · `accounts` 表**没有 token 到期时刻** ⇒ 做不了「提前续期」

- **来源卡**：[P3-13](tasks/P3-13.md)（方案 §七·3）
- **问题**：`Account` 里只有 `AccessToken` / `RefreshToken`，**没有到期时刻**；
  `accounts` 表也没有对应列 ⇒ 续期只能等 401 之后**被动**发生，
  没法在 access_token 过期前主动刷。
- **裁定**：**accepted（另开卡）** ⇒ 想做「提前续期」得先给表加 `expires_at` 列
  （连带 `Account` 字段、`SetTokens` 签名、迁移）⇒ 范围超出本卡。
- **状态**：accepted（`accounts` 表**没有 token 到期时刻** ⇒ 做不了「提前续期」；**为什么现在不用改**：要做「提前续期」得先给表加 `expires_at` 列 ⇒ 另开卡，属下游义务）

---

## M385 · 每个号每次续期都**新建一个 auth 客户端**（TLS 客户端 + PKCE + sentinel）

- **来源卡**：[P3-13](tasks/P3-13.md)（方案 §七·5）
- **问题**：`auth.NewClient` 每次都会造一个新的 bogdanfinn TLS 客户端、PKCE 对与 sentinel 客户端
  ⇒ 批量续期时（每轮最多 20 个号）这些都会被扔掉重来。
- **裁定**：**accepted（观察项）** ⇒ 可以按账号缓存客户端（账号的代理与设备 id 是固定的），
  但那是性能优化，不影响正确性 ⇒ 留给整枝评审 triage。
- **状态**：accepted（每个号每次续期都**新建一个 auth 客户端**（TLS 客户端 + PKCE + sentinel）；**为什么现在不用改**：观察项 —— 可按账号缓存客户端（账号的代理与设备 id 是固定的），不影响正确性）

---

## M386 · ⚠️ **多节点 / 多进程并发续期同一个号** ⇒ refresh_token 互相作废

- **来源卡**：[P3-13](tasks/P3-13.md)（方案 L8 与 §七·2）
- **问题**：refresh_token **会被轮换** ⇒ 两个 worker 同时续期同一个号时，
  后到的那个必然拿到 400 `invalid_grant`（前一个已经把 token 轮换走了）。
  本卡的守卫（判死前在事务里重读状态）**能挡住**「另一个 worker 已经改完状态」这一种
  —— 但**挡不住**「两个节点同时发起」：**前一个续期成功、写库却失败**时，
  号会带着一份**已被作废的** refresh_token 留在 `need_refresh`。
- **裁定**：**accepted（下游义务）** ⇒ 分布式阶段（P5）必须用**租约 / CAS 认领**来保证
  「同一个号同一时刻只有一个节点在续期」⇒ 本卡是单机语义。
- **状态**：accepted（⚠️ **多节点 / 多进程并发续期同一个号** ⇒ refresh_token 互相作废；**为什么现在不用改**：**分布式阶段（P5）**必须用**租约 / CAS 认领**来保证 ⇒ 本阶段是单节点，属下游义务）

---

## M387 · `pool.Store` 新增两个方法 ⇒ 分布式阶段的契约面变大

- **来源卡**：[P3-13](tasks/P3-13.md)（方案 L3 与 L4）
- **问题**：本卡给 `pool.Store` 加了 `ListByStatus` 与 `SetTokens`
  ⇒ 将来换 Postgres 实现时**必须**也实现这两个（规格 §4.6 说 SQLite 与分布式互斥，必须早定契约）。
- **裁定**：**accepted（下游义务）** ⇒ 提醒 P5-1（分布式存储选型）时把这两个方法算进契约面。
- **状态**：accepted（`pool.Store` 新增 `ListByStatus` 与 `SetTokens` ⇒ 分布式阶段的契约面变大；**为什么现在不用改**：提醒 P5-1（分布式存储选型）把这两个方法算进契约面即可，不影响当前正确性）

---

## M388 · P313-M3 的红因措辞与实现不自洽（brief 侧）⇒ **已订正**

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 1 任务评审 · M-1）
- **问题**：brief 写「去掉 `markDead` 的守卫 ⇒ 刚被另一个 worker 续期成功的号被打成 dead」，
  但实测红因是「判死动作变成一次**系统级失败**（`Failed=1` / `Skipped=0`）」——
  **号并没有被打死**（状态机挡住了非法迁移）。
  ⇒ 硬约束 #13 要求「变异自证必须与实现路径自洽」，这条措辞**必须订正**，不能替它圆场。
- **裁定**：**fixed** ⇒ 已订正方案与卡片里的 P313-M3 行，并把 §二 L8 的表述改成
  「守卫负责『跳过』语义；**状态机**才是防止非法迁移的第二道防线」。
  ⚠️ 连带发现：**L8 原文「若不重读，后到的那个会把刚被另一个 worker 续期成功的号打死」在当前实现下也不成立** —— 同一处订正。
- **状态**：fixed（P313-M3 的红因措辞与实现不自洽（brief 侧）⇒ 已订正方案与卡片里的 P313-M3 行，并把 §二 L8 的表述改成与实现一致）

---

## M389 · `ListByStatus` 的 `ORDER BY id ASC` 没有对应索引 ⇒ 临时 B-tree

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 1 任务评审 · M-3）
- **问题**：`internal/pool/sqlite/schema_index.sql` 里现有三个索引
  （`(status)` / `(status, used_count, id)` / `(status, status_until)`），
  **没有 `(status, id)`** ⇒ `ORDER BY id` 用不上索引顺序 ⇒ SQLite 要把符合状态的行
  排一遍临时 B-tree 再截 `LIMIT`（与 `ListCandidates` 当初的 `(status, used_count, id)` 问题同构）。
- **影响**：`need_refresh` 的行数通常远小于 `fresh` ⇒ 实际影响很小。
- **裁定**：**deferred** ⇒ 彻底解决要改 `schema_index.sql`（**本卡范围外**），
  且要确认迁移路径（现有库怎么补索引）⇒ **另开卡片**。
- **状态**：todo（补 `(status, id)` 索引 —— `internal/pool/sqlite/schema_index.sql` 现有 `(status)` / `(status, used_count, id)` / `(status, status_until)` 三个索引，**没有** `(status, id)` ⇒ `ListByStatus` 的 `ORDER BY id ASC` 用不上索引顺序，要走临时 B-tree；**为什么可以留**：`need_refresh` 的行数通常远小于 `fresh`，实际影响很小，且改索引要确认存量库的迁移路径 ⇒ 属性能打磨项，合入后另开卡）

---

## M390 · 具体错误码只进内存报告，不落库

- **来源卡**：[P3-13](tasks/P3-13.md)（方案 L14 / L18）
- **问题**：库里 `last_error` 只存状态机的短标签（`refresh_failed` / `refresh_ok`），
  具体错误码（`refresh_token_invalidated` 之类）只在 `RefreshSweepReport.Deaths` 里
  ⇒ **进程重启后查不到「哪个号为什么死了」**。
- **裁定**：**accepted（既定口径）** ⇒ 要长期留痕得加列/加表 ⇒ 另开卡。
- **状态**：accepted（具体错误码（401 / 429 / …）只进内存报告、**不落库**（库里 `last_error` 只存状态机的短标签 `refresh_failed` / `refresh_ok`）——**为什么现在不用改**：**既定口径** —— 要长期留痕得给表加列/加表 ⇒ 另开卡）

---

## M391 · T1.9 的「毒行」手法偏白盒（SQLite 类型亲和）

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 1 任务评审 · M-5）
- **问题**：T1.9 用「往排在上限之外的那行 `forbidden_count` 塞 `'not-a-number'`，
  靠 SQLite 的 INTEGER 亲和把它存成 TEXT」把「上限在 SQL 里」变成可观测的
  ⇒ 换存储实现（Postgres）这段断言要重写。
- **裁定**：**accepted** —— 换来的是 P313-M7 **真的能变红**，且实施者加了「先验毒」防空断言。
  ⇒ 换库时记得重写这条断言。
- **状态**：accepted（T1.9 的「毒行」手法偏白盒（靠 SQLite 类型亲和往 `forbidden_count` 塞 `'not-a-number'`）——**为什么现在不用改**：换来的是 P313-M7 **真的能变红**，且实施者已加「先验毒」防空断言 ⇒ 接受这个取舍）

---

## M392 · T1.13 的 200ms 超时偏紧

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 1 任务评审 · M-7）
- **问题**：假续期器里用 200ms 超时探测「库没被锁住」；实现正确时这是一次本地 sqlite 读
  （毫秒级），但极慢的 CI 上存在**假红**的可能。
- **裁定**：**deferred（可选优化）** ⇒ 放宽到 1s 不会削弱护栏（锁住时是无界等待，不是慢）。
- **状态**：todo（把 T1.13 假续期器里探测「库没被锁住」的 200ms 超时放宽到 1s ——**为什么可以留**：放宽**不会削弱护栏**（锁住时是无界等待、不是慢），只是消除极慢 CI 上的假红 ⇒ 纯测试调参，合入后顺手改）

---

## M393 · `refresh_test.go` 新增了包级符号 `mustID`

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 1 任务评审 · M-8）
- **问题**：`mustID` 落在 `package pool_test` 的公共命名空间里 ⇒ 后续别的测试文件
  若也定义同名 helper 会撞名。
- **裁定**：**deferred** ⇒ 建议改名（如 `mustAccountID`）或挪进文件内作用域。
- **状态**：todo（把 `internal/pool/refresh_test.go` 的包级符号 `mustID` 改名（如 `mustAccountID`）或挪进文件内作用域 ——**为什么可以留**：只是 `package pool_test` 公共命名空间的撞名风险，无功能影响 ⇒ 纯测试卫生，合入后改）

---

## M394 · `internal/auth` 只校验 `access_token` 非空，不校验 `refresh_token`

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 1 任务评审 §五补充）
- **问题**：`internal/auth/refresh.go:88-90` 只校验 `out.AccessToken != ""` ⇒
  **上游 200 但 body 里没有 `refresh_token` 时，`auth` 层不报错** ⇒
  「续期成功但没有新 rt」这条链**真能发生**（池侧守卫见方案 L19）。
- **裁定**：**accepted（下游义务）** ⇒ Task 2 的桥包要加一道同样的校验（双保险），
  但**池侧那道不能省** —— 池侧才拥有「空 rt ⇒ 判死」这条规则。
  ⚠️ `internal/auth` 不在本卡范围，**不在本卡改**。
- **状态**：accepted（`internal/auth/refresh.go:88-90` 只校验 `access_token` 非空、**不校验 `refresh_token`** ——**为什么现在不用改**：**下游义务已挂上**（Task 2 的桥包要加一道同样的校验做双保险），当前单点校验够用 ⇒ 不改本卡）

---

## M395 · 存量库里 `refresh_token` 为 NULL 的账号 ⇒ 一落 `need_refresh` 就会被判死

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 1 任务评审 ⚠️·4）
- **问题**：按 L11，空 `refresh_token` 的号判死 `no_refresh_token`（设计如此）。
  但若现网库里已有 `refresh_token` 为 NULL 的存量账号，它们**上线即死**
  （一批号同时落 `dead`）。
- **裁定**：**deferred** ⇒ 本卡改不了数据 ⇒ **上线前先查一遍存量**
  （`SELECT count(*) FROM accounts WHERE refresh_token IS NULL`），
  属于 P4-1 接线前的检查项。
- **状态**：todo（**上线前检查项**：查一遍存量库里 `refresh_token` 为 NULL 的账号（`SELECT count(*) FROM accounts WHERE refresh_token IS NULL`）—— 存量库里空 `refresh_token` 的号一落 `need_refresh` 就会被判死（L11 设计如此）⇒ 会出现「一批号同时落 `dead`」；**为什么可以留**：本卡改不了数据、这是**数据侧**的检查而非代码缺陷 ⇒ 必须在合入/上线前跑一次）

---

## M396 · 空 token 持续失败 ⇒ 库里查不到「这个号一直在失败」

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 1 scoped re-review · m-4）
- **问题**：空 token ⇒ 系统级失败 ⇒ **状态与 `last_error` 都不动** ⇒
  这个号每分钟重试一次，**库里无痕**，只有内存报告里能看到。
- **裁定**：**accepted（与 M390 同源）** ⇒ 要留痕得给状态机加「连续系统级失败计数」或写 `last_error`
  ⇒ **另开卡**，别在本卡加。
- **状态**：accepted（空 token 持续失败 ⇒ 库里查不到「这个号一直在失败」（状态与 `last_error` 都不动）——**为什么现在不用改**：与 **M390** 同源 —— 要留痕得给状态机加「连续系统级失败计数」或写 `last_error` ⇒ 另开卡）

---

## M397 · T1.17 少断言 `Failures[0].ID`（与 T1.16 不对称）

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 1 scoped re-review · m-6）
- **问题**：T1.16 断言了 `Failures[0].ID` 是那个 id，T1.17（空 access token 那条）**没断言**。
- **裁定**：**deferred（Minor）** ⇒ 不影响护栏有效性（其余六项断言已足够定位）⇒ 补两行即可。
- **状态**：todo（给 T1.17（空 access token 那条）补上 `Failures[0].ID` 断言，与 T1.16 对称 ——**为什么可以留**：其余六项断言已足够定位失败对象，不影响护栏有效性 ⇒ 纯测试补强，补两行即可）

---

## M398 · `redactCredentials` 是「按值抹」，上游把凭据拆开回显就挡不住

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 2 任务评审 · M-2）
- **问题**：桥包按**值**抹掉账号自己的邮箱 / token / 代理 URL ⇒ 上游把凭据**拆开**
  （中间插空格/换行/转义）就抹不掉；`APIError.Raw` 仍能通过 `errors.As` 拿到未脱敏原文
  （这符合 `internal/auth` 自己的契约 —— `Raw` 是给排查用的，不是给日志用的）。
- **裁定**：**accepted（已知限制）** ⇒ 权威修法在 **`internal/auth` 那一层**
  （给 `sanitizeBody` 加自由文本的兜底脱敏）⇒ **另开一张卡**，本卡不改 `internal/auth`。
- **状态**：fixed（commit `3bc8dd1` + `c14c575` —— `internal/auth` / `internal/imgapi` 的**代理**错误分支已统一脱敏（`Error()` 文本 + **错误链**）；「口令拆片 / 换编码」这一层的残余边界见 **M728**）
- **历史（登记当时的判断，本卡已处置）**：**必须修**：`redactCredentials` 是「**按值抹**」，上游把凭据**拆开**回显（片段化 / 换种编码）就挡不住 ——**为什么可以留**：权威修法在 **`internal/auth` 那一层**统一脱敏，不是本卡能改的 ⇒ 但它直接关系到凭据纪律，必须随那张卡在合入前处置；⚠️ **协调方 2026-12-04 分配**：归新卡 [X-10](tasks/X-10.md)

---
## M399 · 空 token 的错误文案不区分缺哪一个（access 还是 refresh）

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 2 任务评审 · M-5）
- **问题**：桥包那道守卫只说「续期响应里没有新 token」，不说是缺 access 还是缺 refresh ⇒
  排查时要多读一层。⚠️ 但**两道守卫的文案必须不同**（池侧「续期结果里没有新 token」/
  桥包「续期响应里没有新 token」）⇒ 巡检报告里看到哪句就知道是哪一道拦的。
- **裁定**：**deferred（可选优化）** ⇒ 可改成 `fmt.Errorf("续期响应里没有新 token(access=%t refresh=%t)", ...)`
  （只带布尔、不带值）。
- **状态**：todo（把空 token 的错误文案改成区分缺 access 还是缺 refresh（只带布尔、不带值）——**为什么可以留**：两道守卫的文案**本来就必须不同**（池侧「续期结果里没有新 token」/ 桥包「续期响应里没有新 token」）⇒ 排查时多读一层即可，属纯可诊断性打磨，合入后改）

---

## M400 · 空 device_id / 空 proxy 的账号，桥包不校验（实际不可达）

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 2 任务评审 · M-6）
- **问题**：`acc.DeviceID` 为空 ⇒ `internal/auth` **每次生成一个新 UUID**（等于「换设备 id」）；
  `acc.ProxyURL` 为空 ⇒ 直连 ⇒ 出口 IP 变了。L12 说「换设备 id 等于换了一台设备登这个号」。
- **为什么只是 Minor**：存储层已经挡住了空 device_id（`internal/pool/sqlite/sqlite.go` 的插入与更新都直接报错）
  ⇒ 库里的账号不可能为空。
- **裁定**：**deferred** ⇒ 将来若允许手工导入空 device id 的账号，这里要补守卫。
- **状态**：todo（给桥包补「空 `device_id` / 空 `proxy`」的守卫 ——**为什么可以留**：存储层已挡住空 device_id（`internal/pool/sqlite` 的插入与更新都直接报错）⇒ 库里的账号不可能为空、当前**实际不可达** ⇒ 只在将来允许手工导入空 device id 的账号时才需要补）

---

## M401 · 「请求真的带上 oai-did」与「真的走了账号自己的代理」离线不可验

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 2 任务评审 · 顾虑 3）
- **问题**：`oai-did` cookie 的 Domain 是 `.openai.com`，而 httptest 假服务器是 `127.0.0.1`
  ⇒ 假服务器**收不到**这个 cookie ⇒ 端到端「请求真的带上 oai-did」离线不可验；
  同理「假服务器真的走了账号自己的代理」也不可验（只能验到 `c.Cfg.Proxy`）。
- **裁定**：**accepted（测试边界）** ⇒ 两条断言改成「cookie jar 里 `oai-did` 的值 == 账号的 device id」
  与「`c.Cfg.Proxy` == 账号的代理 URL」；真端到端验证要等有真环境的验收卡（P2-7）。
- **状态**：accepted（「请求真的带上 `oai-did`」与「真的走了账号自己的代理」**离线不可验**（`oai-did` 的 Domain 是 `.openai.com`，而 httptest 假服务器是 `127.0.0.1`）——**为什么现在不用改**：这是**测试边界** ⇒ 两条断言已改成离线可验的形式（「cookie jar 里 `oai-did` 的值 == 账号的 device id」）

---

## M402 · 脱敏清单里的代理 URL 是**原始形态**，规范形态抹不掉

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 2 scoped re-review · 顾虑 5 / Minor①）
- **问题**：`redactCredentials` 抹的是 `acc.ProxyURL` 的**原始字符串**，
  而 `internal/auth` 走的是 `proxy.Normalize` 的**规范形态** ⇒
  两边形态不一致时（四段式 / 含 `@` / 含 `:` 的口令），规范形态里的口令抹不掉。
- **裁定**：**deferred（加固建议）** ⇒ 修法：清单里同时加 `proxy.Normalize(acc.ProxyURL)` 的结果。
- **状态**：fixed（commit `3bc8dd1` + `c14c575` —— `internal/pool/authrefresh` 的脱敏清单已同时覆盖代理地址的**原始形态与规范形态**（`proxy.Normalize`））
- **历史（登记当时的判断，本卡已处置）**：**必须修**：脱敏清单里的代理 URL 是**原始形态**，而 `internal/auth` 走的是 `proxy.Normalize` 的**规范形态** ⇒ 两边形态不一致时（四段式 / 含 `@` / 含 `:` 的口令）规范形态里的**代理口令抹不掉**、会留在巡检报告里；**为什么可以留**：修法是「清单里同时加 `proxy.Normalize(acc.ProxyURL)` 的结果」，属 `internal/pool/authrefresh` 的一处改动 ⇒ 归入 **M404 / M405 那张脱敏卡**一起处置；⚠️ **协调方 2026-12-04 分配**：归新卡 [X-10](tasks/X-10.md)

---
## M403 · T2.10 只断言「文本含 refresh token」，分不出错误来自哪一层

- **来源卡**：[P3-13](tasks/P3-13.md)（Task 2 scoped re-review · Minor②）
- **问题**：T2.10 断言错误文本里含 `refresh token` 这个短语 ⇒
  分不出「错误来自 `internal/auth`」与「桥包自己短路返回了同短语的错误」。
- **裁定**：**deferred** ⇒ 生产不可达（池侧 `internal/pool/refresh.go` 已先判空 rt 并判死，桥包拿不到空 rt）。
- **状态**：todo（给 T2.10 补一条能分出「错误来自 `internal/auth`」与「桥包自己短路」的断言 ——**为什么可以留**：**生产不可达**（池侧 `internal/pool/refresh.go` 已先判空 rt 并判死，桥包拿不到空 rt）⇒ 纯测试精度打磨，合入后补）

---

## M404 · `internal/imgapi` 的代理错误分支没有脱敏 ⇒ 代理口令可能进错误文本

- **来源卡**：[P4-1](tasks/P4-1.md)（协调方写方案时查代码发现）
- **位置**：`internal/imgapi/imgapi.go:122-124` —— `imgapi.New` 的 `"imgapi: set proxy: %w"`
- **问题**：这个分支把**原始代理地址**（可能带 `user:pass@` 的**代理口令**）原样包进错误文本。
  `internal/imgapi` 自己在别处会调 `redactProxy`，但**这一条路径没调**。
- **为什么重要**：生产可达 —— 网关/池/巡检任何一处把 `imgapi.New` 的错误往上带，
  代理口令就进了日志或对外响应。
- **P4-1 里的处置**：网关**自己不回显原始错误**（只给固定文案 / 已脱敏的 `imgapi.Error.Message`）
  ⇒ 这只是**兜底**，**根因还在上游那个包里**。
- **裁定**：**deferred** ⇒ 根因另开一张卡修（`internal/imgapi` + `internal/auth` 的代理错误分支统一脱敏）。
- **状态**：fixed（commit `3bc8dd1` + `c14c575` —— `internal/imgapi` 的代理错误分支已统一脱敏 —— `Error()` 文本与**错误链**里都不许出现原始代理地址）
- **历史（登记当时的判断，本卡已处置）**：**必须修**：`internal/imgapi/imgapi.go:122` 的 `"imgapi: set proxy: %w"` 把**原始代理地址**（可能带 `user:pass@` 的代理口令）原样包进错误文本 ⇒ 网关/池/巡检任何一处把 `imgapi.New` 的错误往上带，口令就进了日志或对外响应；**为什么可以留**：网关侧**自己**不回显原始错误（只给固定文案 / 已脱敏的 `imgapi.Error.Message`）⇒ 这只是**兜底**，**根因还在上游那个包里** ⇒ 必须有一张卡把 `internal/imgapi` 的代理错误分支统一脱敏；⚠️ **协调方 2026-12-04 分配**：归新卡 [X-10](tasks/X-10.md)

---
## M405 · `internal/auth` 的代理错误分支同样没有脱敏

- **来源卡**：[P4-1](tasks/P4-1.md)（协调方写方案时查代码发现）
- **位置**：`internal/auth/auth.go:153-156` —— `auth.NewClient` 的 `"auth: invalid proxy: %w"`
- **问题**：同 M404 —— 原始代理地址（含可能的口令）原样进错误文本。
- **为什么重要**：生产可达 —— 续期链（`internal/pool/authrefresh`）会把这个错误带进巡检报告。
  ⚠️ 桥包 `internal/pool/authrefresh` 的 `redactCredentials` **已经按值把 `acc.ProxyURL` 抹掉**了
  ⇒ **续期链这一段是安全的**，但 `internal/auth` 自己被别处直接调用时**没有**这层保护。
- **裁定**：**deferred** ⇒ 与 M404 合并成一张卡修。
- **状态**：fixed（commit `3bc8dd1` + `c14c575` —— `internal/auth` 的 `set proxy` 与 `proxy not applied` 的 `got` 已统一脱敏（`Error()` 文本 + **错误链**））
- **历史（登记当时的判断，本卡已处置）**：**必须修**：`internal/auth/auth.go` 的代理错误分支同样没有脱敏 —— `"auth: set proxy: %w"` 与 `"auth: proxy not applied (want %s, got %q)"` 的 `got` 都可能带出口令 ⇒ 续期链（`internal/pool/authrefresh`）会把它带进巡检报告；**为什么可以留**：`"auth: invalid proxy: %w"` 那条**已被兜住**（`proxy.Normalize` 刻意不把原始行拼进错误、`parseReason` 只取内层理由）⇒ 但 `set proxy` / `got` 两条还没脱敏 ⇒ 与 **M404** 合并成一张卡修；⚠️ **协调方 2026-12-04 分配**：归新卡 [X-10](tasks/X-10.md)

---
## M406 · `errmap.Map` 在 `err != nil` 时永远返回 `ok=true` ⇒ 网关里的一个分支不可达

- **来源卡**：[P4-1](tasks/P4-1.md)（协调方写方案时查代码发现）
- **位置**：`internal/pool/errmap/errmap.go:60-73` —— `From` 对**分不出来的错**（5xx / 网络错 / 别的包的错）
  一律映射成 `FailureTransient`，**不是**返回 `false`。
- **问题**：`Map` 的 `ok` 只在 `err == nil` 时是 `false` ⇒ 网关里
  `if tr, p, ok := errmap.Map(err); ok { … } else { trigger = pool.TriggerTransient }`
  的 `else` 分支**实际不可达**。
- **为什么重要**：不是缺陷，是**可读性**问题 —— 那段代码读起来像「分不出来就换号」，
  而真实语义是「**什么都分不出来 ⇒ 换号**」（`errmap` 自己兜底了）。
  实现者若照抄，会以为 `else` 有意义。
- **P4-1 里的处置**：方案里已**明写**这个分支不可达、留着只是防御性的。
- **裁定**：**deferred** ⇒ `errmap.Map` 的三返回值语义有点反直觉（`ok` 只表示「err==nil」），
  将来若要改 API 契约，要连带看所有调用方。
- **状态**：todo（`errmap.Map` 的三返回值语义反直觉（`ok` 只在 `err == nil` 时为 `false` ⇒ 网关里 `if tr, p, ok := errmap.Map(err); ok {…} else {…}` 的 `else` 分支实际不可达）；**为什么可以留**：方案已明写这个分支不可达、留着只是防御性的 ⇒ 改 API 契约要连带看所有调用方，属可读性打磨，合入后处理）

---

## M407 · `internal/gateway` 没有 `cmd/` 入口 —— 谁起进程、配置从哪读还没定

- **来源卡**：[P4-1](tasks/P4-1.md)（协调方写方案时发现的范围缺口）
- **问题**：P4-1 交付的是 `internal/gateway` 这个**包**（`Server` + `ServeHTTP`），
  **没有人起进程**：监听哪个地址、账号池的 DB 文件在哪、并发数与限流参数怎么配，都还没有落点。
- **为什么重要**：P4-1 的端点**没有 `cmd/` 入口就对外不可用** —— P4-4（IP 白名单）与 P4-5（访问 token）
  落地之前它也不该上公网 ⇒ 这两条合起来意味着「网关能跑起来」这件事**还没人负责**。
- **裁定**：**deferred** ⇒ 另开一张卡（P4-8 或类似）做 `cmd/gateway` 入口 + 配置装配。
- **状态**：fixed（`cmd/gateway/main.go` 已随 **P5-2 Task 3** 落地 ⇒ `internal/gateway` 不再缺 `cmd/` 入口，谁起进程、配置从哪读已有着落；**为什么算 fixed**：进程入口与配置装配已存在，不再是范围缺口）

---

## M408 · `internal/imgapi` 的 `model()` 与它自己的文档注释不一致 —— 别的 model 名会**原样**发给上游

- **来源卡**：[P4-1](tasks/P4-1.md)（协调方写方案时**核代码**发现 —— 注释与实现对不上）
- **位置**：`internal/imgapi/conversation.go:222-227`（实现）与 `:22-24`（注释）
- **问题**：
  - 注释写「⚠️ 上游只认 `"auto"`（`gpt-image-2` 这类名字会被换算成 auto）」；
  - 但 `model()` 的实现是：**只把空串换成 `"auto"`**，别的字符串（**包括 `"gpt-image-2"`**）**原样返回** ⇒
    下发给上游的 `model` 就是 `"gpt-image-2"`。
  ⇒ **注释承诺的换算并不存在**。谁照注释的承诺直接调 `imgapi.Generate(..., Model: "gpt-image-2")`，
  上游就会收到一个它不认的 model 名。
- **为什么重要**：这是**生产可达**的静默失败 —— 上游大概率报错或行为异常，
  而错误信息未必指向「model 名不对」。⚠️ 目前 `internal/imgapi` 的**唯一**调用方是
  `internal/pool/imgquota`（它不设 Model ⇒ 走空串 ⇒ 恒为 `"auto"`）⇒ **今天还没踩到**。
- **P4-1 里的处置**：网关**自己**做换算（`ImageRequest.UpstreamModel()` 恒返回 `"auto"`）⇒
  网关这条路**不受影响**；方案 §一 的现状表也**已订正**成代码事实。
- **裁定**：**deferred** ⇒ 两件事各归各处：
  ① 改 `internal/imgapi` 的注释，别让它继续承诺一个不存在的换算（**纯注释**，低风险）；
  ② 或者**真把换算实现掉**（`model()` 里把非 `"auto"` 的名字都换算成 `"auto"`）——
     但那是**行为变更**，要另开卡评估。
- **状态**：todo（把 `internal/imgapi/conversation.go` 的 `model()` **注释**改成实话（实现只把空串换成 `"auto"`，别的字符串**包括 `"gpt-image-2"` 原样下发**，而注释却承诺「会被换算成 auto」）；**为什么可以留**：当前**唯一**生产路径由网关自己做换算（`ImageRequest.UpstreamModel()` 恒返回 `"auto"`），`internal/imgapi` 的其他调用方都不设 `Model` ⇒ 合入不影响正确性；真把换算实现掉是**行为变更**，要另开卡评估）

---

## M409 · 协议层自写了一个 `http.ResponseWriter` 替身，而 `httptest.NewRecorder()` 本来就够用

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 实施者的顾虑与协调方验收）
- **位置**：`internal/gateway/openai_test.go:14-41`（`p41Recorder` + `newP41Recorder`）
- **问题**：Task 1 的 brief 里协调方写了「**不许引入 `net/http/httptest`**」⇒ 实施者照办，
  自写了 28 行 `p41Recorder`（`Header`/`Write`/`WriteHeader` 三个方法 + 一个 `strings.Builder`）。
  ⚠️ **而 `httptest.NewRecorder()` 就是标准库给的同一个东西** —— 它**不碰网络**（只是
  一个 `ResponseWriter` 实现），而且**不启服务器**。
- **为什么重要**：不是缺陷，是**多出来的代码**。它多出三份要维护的实现（状态码的默认值规则、
  `WriteHeader` 只写第一次、`Content-Type` 的设置时机），而这些在 `httptest` 里都是标准行为。
  ⚠️ **根子在协调方的措辞** —— 方案的 Global Constraints 写的是「**一律用 `net/http/httptest`
  起假服务器**」，而协调方手写 Task 1 brief 时把它写成了「不许引入 httptest」
  ⇒ **brief 与方案自相矛盾**（硬约束 #10 同款缺陷：禁令没写清方向/范围）。
- **已做**：Task 1 的 brief 已**重新生成**，协调方补充说明第 10 条**作废**那句禁令
  （`httptest.NewRecorder()` / `httptest.NewRequest()` 允许用，真正的硬约束是「不许访问真实域名」）。
- **补充（Task 1 评审 M-1 确认）**：评审者独立指出「`httptest` 是**标准库**、零额外依赖，『不必把测试依赖拖到 httptest 上』这个理由**站不住**」⇒ 与本条判断一致；
  「**不许引入 httptest**」那句禁令在协调方重新生成 brief 时**已作废**，现在的 brief（补充说明 10 / 执行契约 3）写的是**允许**。
- **裁定**：**deferred** ⇒ `p41Recorder` **本身留着**（能跑、gofmt 干净、不是缺陷），
  但 **Task 2 必须直接用 `httptest`**（它要测 HTTP 处理器，`httptest.NewRequest` +
  `httptest.NewRecorder` 正好对口）。
- **状态**：todo（把 `internal/gateway/openai_test.go` 里自写的 `p41Recorder` 换成标准库的 `httptest.NewRecorder()` ——**为什么可以留**：它本身**能跑、gofmt 干净、不是缺陷**，只是多出三份要维护的实现（状态码默认值 / `WriteHeader` 只写第一次 / `Content-Type` 设置时机）⇒ 纯测试精简，合入后处理）

---

## M410 · 方案的「参考实现」与「测试用例表」自相矛盾 —— 参考实现过不了自己要求的断言

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 实施者的顾虑 1，协调方裁决）
- **位置**：方案的 §三·3.1（`ParseImageRequest` 的参考实现）与 §五·Task 1 的测试表
- **问题**：§五 的 T1.4 / T1.5 / T1.6 要求「**缺省 ⇒ 某个确定值**」（空 model ⇒ `auto`、
  `n` 缺省 ⇒ 1、`response_format` 缺省 ⇒ `b64_json`）**可观测**；
  而 §三·3.1 的参考实现**把空串/0 原样留在结构体里** ⇒ **照抄参考实现就过不了那三条断言**。
- **为什么重要**：这是**方案层面的自相矛盾** —— 实施者若严格逐字照抄，会被自己的用例判负；
  它只能自己判断「哪边说了算」。实施者选了对的方向（把缺省值在 `ParseImageRequest` 里落定），
  并**主动上报**要求协调方拍板 ⇒ **行为正确**，但它**本不该需要拍板**。
- **已做**：方案的 §三·3.1 已补上那三段「缺省值落定」；卡片内联的方案已同步（逐字一致已复核）；
  Task 1 的 brief 协调方补充说明第 8 条**明确写了「别删这三段」**并给出理由。
- **裁定**：**fixed**（方案与卡片已订正）⇒ **留在清单里**是为了让最终整枝评审知道
  **这类「参考实现 vs 用例表」的自相矛盾在方案层出现过一次** —— 下次写方案时，
  参考实现必须**先自己跑一遍**它要求的断言。
- **状态**：fixed（方案的「参考实现」与「测试用例表」自相矛盾（§五 T1.4 / T1.5 / T1.6 要求「缺省 ⇒ 某个确定值」，参考实现里没有）⇒ 方案 §三·3.1 已补上那三段「缺省值落定」，卡片内联同步（逐字一致已复核））

---

## M411 · 实施者报告里有两处失准（httptest 禁令已作废 / `writeError` 已被补进参考实现）

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 任务评审的 Minor M-2 / M-3）
- **问题**：
  - 报告 §3 末段与 §7 约束表把「**不许用 `net/http/httptest`**」当成硬约束来自查 ⇒
    但那句禁令是**协调方自己写错**的（见 **M409**），在协调方重新生成 brief 时就**已作废**。
  - 报告 §2.3「偏离 ② —— 参考实现的代码块里**没有** `writeError`」——
    这条在**实施时是真的**（当时 §3·3.1 确实没有 `writeError`），
    协调方随后在 `f99cb1b` 里把它补进了 §3·3.1 ⇒ **报告写于补齐之前，当时准确**。
- **裁定**：**deferred（不追改历史文档）** ⇒ 报告是**当时的记录**，改写它会丢掉「当时到底怎么回事」；
  fix 轮 1 只在报告**末尾追加一条勘误**，不改正文。
- **为什么仍然要记**：账本里若留一条「自查通过」的**相反**口径，后续 Task 2 的实施者读到会以为规则还在。
- **状态**：todo（**不追改** P4-1 Task 1 实施者报告里的两处失准（httptest 禁令已作废 / `writeError` 已被补进参考实现）——**为什么可以留**：报告是**当时的记录**，改写它会丢掉「当时到底怎么回事」（第二条在报告写时**确实准确**，后来才补的 `f99cb1b`）⇒ fix 轮 1 已在报告末尾追加勘误，不改正文）

---

## M412 · `writeJSON` 的序列化失败分支没设 `Content-Type`，且错误体字面量与 `ErrorResponse` 重复维护

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 任务评审的 Minor M-4）
- **位置**：`internal/gateway/openai.go:211-222`（`writeJSON` 的 500 分支）
- **问题**：序列化失败时直接写一段**裸 JSON 字符串**：
  ① **没设 `Content-Type`** ⇒ 客户端拿到的是 `text/plain` 的 500（按 JSON 解析会炸）；
  ② 这段字面量与 `ErrorResponse` 的形状**重复维护** ⇒ 将来给 `ErrorDetail` 加/改字段，这里不会跟着变。
- **为什么重要**：这条分支**只在 `json.Marshal` 失败时**触发（对当前这几个固定结构体几乎不可能）⇒
  **实际风险低**，但「错误体有两种写法」这件事本身就是维护坑。
- **裁定**：**deferred** ⇒ 等 P4-7（对外错误码映射）动错误体时一起收口 —— 那时它本来就要改这块。
- **状态**：todo（`internal/gateway/openai.go:211-222` 的 `writeJSON` 序列化失败分支补 `Content-Type`、并复用 `ErrorResponse` 的形状（现在是一段裸 JSON 字面量、与 `ErrorResponse` 重复维护）——**为什么可以留**：该分支**只在 `json.Marshal` 失败时**触发（对当前这几个固定结构体几乎不可能）⇒ 等 P4-7 动错误体时一起收口）

---

## M413 · 坏请求的文案把「JSON 语法错」与「JSON 类型错」混为一谈

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 任务评审的 Minor M-5）
- **位置**：`internal/gateway/openai.go:128` —— `"请求体不是合法的 JSON"`
- **问题**：`{"n": "2"}`、`[1,2]`、`"x"` 都是**合法 JSON**，却也被说成「不是合法的 JSON」。
- **为什么重要**：客户端/运维看到「不是合法 JSON」会去查网络层（截断 / 编码 / 代理），
  而真实原因是**字段类型不对** ⇒ **查错方向**，白花时间。
- **裁定**：**deferred** ⇒ 文案改动不破坏任何断言（T1.2 只断言「是不是 `*BadRequest`」）⇒
  可以改，但**不是必须**；等 P4-7 统一错误文案时一起改。
- **状态**：todo（把 `internal/gateway/openai.go:128` 的「请求体不是合法的 JSON」拆成「JSON 语法错」与「JSON 类型错」两种文案 ——**为什么可以留**：文案改动不破坏任何断言（T1.2 只断言「是不是 `*BadRequest`」）⇒ 可以改但不是必须，等 P4-7 统一错误文案时一起改）

---

## M414 · 测试里用 `string(got) != string(raw)` 比字节切片

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 任务评审的 Minor M-6）
- **位置**：`internal/gateway/openai_test.go:254`
- **问题**：惯用法应是 `bytes.Equal(got, raw)`；`string()` 转换每次都分配一份。
- **为什么重要**：不是缺陷，是**示范作用** —— 这是全仓第一个 `internal/gateway` 的测试，
  后面的人会照着这个写法写。
- **裁定**：**deferred** ⇒ 一行改动，顺手改掉即可；但它不阻塞任何东西。
- **状态**：todo（把 `internal/gateway/openai_test.go:254` 的 `string(got) != string(raw)` 换成 `bytes.Equal(got, raw)` ——**为什么可以留**：不是缺陷、是**示范作用**问题（后面的人会照着这个写法写），一行改动 ⇒ 合入后顺手改）

---

## M415 · `"invalid_request_error"` 这个字面量散在三处

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 任务评审的 Minor M-7）
- **位置**：`internal/gateway/openai.go:114-119`（`badRequest` 助手）、`:161-165`、`:170-174`
- **问题**：两条走助手、两条手写 `&BadRequest{… Type: "invalid_request_error" …}` ⇒ **字面量三处**。
- **为什么重要**：错误类型改口径时要改三处，漏一处就会出现「有的 400 是 `invalid_request_error`、有的是别的」。
- **裁定**：**deferred** ⇒ 给 `badRequest` 加一个带 code 的变体即可（顺手就改）；
  **但不要动 `BadRequest` 的字段与构造方式** —— `Code` 字段已被 T1.5 / T1.6 断言着。
- **状态**：todo（把散在三处的 `"invalid_request_error"` 字面量收拢（给 `badRequest` 加一个带 code 的变体）——**为什么可以留**：纯 DRY，且**不要动** `BadRequest` 的字段与构造方式（`Code` 已被 T1.5 / T1.6 断言）⇒ 合入后处理）

---

## M416 · `ImageData.B64JSON` 带 `omitempty` ⇒ 空图会让整个字段消失

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 任务评审的 Minor M-8）
- **位置**：`internal/gateway/openai.go:71-73`
- **问题**：若某张图的 `Data` 为空（上游给了空字节），`b64_json` 会被**整个省略** ⇒
  客户端收到 `{}` 而不是 `{"b64_json":""}`。
- **为什么重要**：客户端按 `data[0].b64_json` 取值会拿到 `undefined` 而不是空串 ⇒
  **解码报错的位置离原因很远**。
- **裁定**：**deferred** ⇒ 参考实现就是这样（故只记账）；去掉 `omitempty` 是一行改动。
- **状态**：todo（去掉 `internal/gateway/openai.go:71-73` 的 `ImageData.B64JSON` 上的 `omitempty`（空图时整个字段会消失 ⇒ 客户端拿到 `undefined` 而不是空串，解码报错的位置离原因很远）——**为什么可以留**：参考实现就是这样（故只记账），上游给空字节是异常路径 ⇒ 一行改动，合入后处理）

---

## M417 · 包文档注释提到尚不存在的 `server.go` 与 pool 包

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 任务评审的 Minor M-9）
- **位置**：`internal/gateway/openai.go:1-10`（包文档）
- **问题**：文档提到「编排层(server.go)」「`internal/pool/imgquota.NewClient`」「`errmap.Map`」，
  但**本包此刻**既没有 `server.go`、也不依赖那两个包。
- **裁定**：**accepted** ⇒ **Task 2 会建 `server.go`** ⇒ 这段注释**马上就会成立**；
  Task 2 完成时顺带核对一次即可，**现在不必改**（改了反而与 Task 2 的参考实现不一致）。
- **状态**：accepted（包文档注释提到尚不存在的 `server.go` 与 pool 包 ——**为什么现在不用改**：**Task 2 已经建了 `server.go`** ⇒ 这段注释**已经成立**，无需再改）

---

## M418 · `BadRequest.Code`（`unsupported_n` 等）没有下发到 HTTP 响应体的入口

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 任务评审的「⚠️ 需要协调方裁决」项 1）
- **问题**：协议层辛苦区分了 `unsupported_n` / `unsupported_response_format`，
  但 `ErrorDetail.Code` 恒为 `nil` ⇒ 这些机器码**到不了客户端**。
- **协调方裁决（已在派 Task 2 之前拍板）**：**不下发**。
  - 方案的 **L11** 明确 OpenAI 的错误体里 `code` 就是 `null` ⇒ 现状**合规**；
  - 「把机器码下发」是 **P4-7**（对外错误码映射）的活 ⇒ 已写进方案的 **L23** 与 **§七·5**；
  - ⚠️ **`writeError` 的四参签名（`w, status, errType, message`）不许改** ——
    Task 2 已按四参写好调用点 ⇒ P4-7 若要下发**自己加变体**。
- **裁定**：**deferred** ⇒ 归 P4-7。
- **状态**：todo（把 `BadRequest.Code`（`unsupported_n` / `unsupported_response_format`）下发到 HTTP 响应体 ——**为什么可以留**：协调方已拍板**不下发**，方案的 **L11** 明确 OpenAI 错误体里 `code` 就是 `null` ⇒ 现状**合规**；「下发机器码」是 **P4-7** 的活（已写进 L23 与 §七·5），且 `writeError` 的四参签名**不许改** ⇒ 归 P4-7）
---

## M419 · `UpstreamModel()` 的**直接**调用覆盖被删掉后，双变异下十条用例仍全绿

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 scoped 复审的 R-1）
- **问题**：fix 轮 1 删掉那条冗余断言后，测试里**不再直接调用** `UpstreamModel()`，
  覆盖变成纯传递。复审实测：`UpstreamModel()` 改成透传 **＋** `GenerateOptions()` 里硬写 `"auto"`
  的**双变异**下，T1.1~T1.10 **仍然全绿**。
- **裁定**：**deferred** —— 生产路径仍然正确（`openai.go:191` 是 `Model` 的唯一赋值点），
  **不是缺陷**，只是覆盖口径变窄。
  ⚠️ brief 把 `UpstreamModel()` 列为 **Task 2 可能直接使用的符号**
  ⇒ **Task 2 若直接调它，须补一条直接断言**（不能只靠 `opts.Model` 间接咬住）。
- **状态**：todo（给 `UpstreamModel()` 补一条**直接**断言 ——**为什么可以留**：生产路径仍然正确（`internal/gateway/openai.go:198` 是 `Model` 的唯一赋值点），当前用例是「下发值 == 字面量 `auto`」的间接咬法 ⇒ 不是缺陷，只是**覆盖口径变窄**，合入后补）

---

## M420 · Task 1 的 brief 工作副本 §六 缺 P41-M11 / P41-M12 两行

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 scoped 复审的 R-3）
- **问题**：brief 生成脚本的变异过滤条件是「编号 ≤ 5」⇒ fix 轮 1 新增的
  **P41-M11 / P41-M12** 没进 brief 的变异表（**卡片与已跟踪方案的 §六 里都有**），
  复审者读到的工作副本与卡片对不上。
- **处置**：**已修复** —— 生成脚本的过滤条件改成「编号 ≤ 5 或 ≥ 11」，
  两个 brief 都已重新生成（brief1 = M1~M5+M11+M12 七行；brief2 = M6~M10 五行）。
- **状态**：fixed（Task 1 的 brief 工作副本 §六 缺 P41-M11 / P41-M12 两行 ⇒ brief 生成脚本的变异过滤条件已改成「编号 ≤ 5 或 ≥ 11」）

---

## M421 · 实施者报告 §F-1 表头「改动文件只改了一个」措辞略松

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 1 scoped 复审的 R-2）
- **问题**：fix 轮 1 的报告 §F-1 表头写「改动文件只改了一个」，但该提交实际改了
  **2 个文件**（含报告自身）。同报告的 §F-6 numstat 已如实列出两个文件。
- **处置**：**不追改正文**（纯措辞，事实已在同一报告里列全）⇒ 在账本记一笔，
  最终整枝评审时统一分诊。
- **状态**：todo（**不追改** P4-1 Task 1 实施者报告 §F-1 的表头措辞（「改动文件只改了一个」实际是 2 个文件）——**为什么可以留**：纯措辞，且同一报告的 §F-6 numstat 已如实列出两个文件 ⇒ 事实已列全，合入后不追改历史文档）
---

## M422 · T2.14 没覆盖 `upstreamMessage` 的 `*imgapi.Error` 分支（**双向零覆盖**）

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 2 任务评审的 **I-1**）
- **问题**：那条分支（`return e.Message`）是**唯一**把上游文本发给客户端的路径，
  但把它改成 `err.Error()` **整包全绿**；**反过来把整条分支删掉**（永远返回固定文案）**也全绿**。
  T2.14 用的是**普通 error**（`errors.As` 失败 ⇒ 走固定文案那条路）⇒ 压根没碰到这个分支。
- **后果**：`internal/imgapi` 对上游的**所有**失败（401/403/429/5xx、正文拒绝文案）产出的都是
  `*imgapi.Error` ⇒ **生产里这是主路径** ⇒ L21 的「或已脱敏的 `imgapi.Error.Message`」那半句
  **没有测试保护**（imgapi 侧脱敏一旦回退，网关会把上游原文发给客户端，且**没有任何测试会报警**）。
- **处置**：**fix 轮 1 修** —— T2.14 加第三个子用例 + 新变异 **P41-M13**。
- **协调方独立确认**：真实代码探针（真 `gateway` + 真 `imgapi` + 真 `browserfp`，
  假上游返回 401 且正文带 `authorization: Bearer <真秘密>`）⇒ 网关 502 响应体
  **只含**已脱敏的 `Message`，**不含**真秘密 / `HTTP 401` / `imgapi: ` ⇒ **缺口确实补上了**。
- **状态**：fixed（T2.14 没覆盖 `upstreamMessage` 的 `*imgapi.Error` 分支（**双向零覆盖**）⇒ fix 轮 1 已给 T2.14 加第三个子用例，并新增变异 **P41-M13**）

---

## M423 · `NewImgapiClient` 把账号的 `ProxyURL` 丢掉 ⇒ 整包全绿

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 2 任务评审的 **I-2**）
- **问题**：`NewImgapiClient` 只做类型适配，但**没有任何断言**证明账号的**代理**真的到了客户端
  （丢 `AccessToken` / `DeviceID` 会被 `imgapi` 的空值检查抓住 ⇒ 红；**丢代理不会**）。
- **后果**：将来谁把这段「适配」改成「自己拼一份映射」，代理会**静默丢掉**、
  **每个号从同一个 IP 出去** ⇒ 本项目「一个账号一个固定代理/IP」的前提被打破，**没有一条用例会红**。
- **处置**：**fix 轮 1 修** —— 新增 **T2.17** `TestNewImgapiClientCarriesAccountProxy`。
- **协调方独立确认**：真实代码探针 ⇒ `NewImgapiClient` 建出的客户端里**生效的代理**
  逐字等于账号的 `ProxyURL`（用 `bogdanfinn.TlsClient.GetProxy()` 直接读），
  且非法代理的错误文本是 `imgapi: proxy not applied (want ***, got "")` ⇒ **代理口令没漏**。
- **状态**：fixed（`NewImgapiClient` 把账号的 `ProxyURL` 丢掉 ⇒ 整包全绿（没有任何断言证明代理真的到了客户端）⇒ fix 轮 1 已新增 **T2.17** `TestNewImgapiClientCarriesAccountProxy`）

---

## M424 · 方案 **L12** 与 §三·3.2 参考实现**自相矛盾**（客户端构造失败 ⇒ 500 还是 502）

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 2 任务评审的 **Minor 10** ⇒ 协调方**升格**为必改）
- **问题**：L12 的状态码表明写「**网关内部错误（建客户端失败等）⇒ 500**」，
  而 §三·3.2 的参考实现写成了 **502 / `upstream_error`** ⇒ **brief 内部冲突**。
- **协调方裁决**：**L12 优先**（**决策优先于参考实现**）——
  **客户端构造失败时上游根本没被访问**，502（「上游坏了」）是误导 ⇒ **改成 500 / `internal_error`**。
- **处置**：方案 §三·3.2 的参考实现**已同步改成 500**，卡片内联随之更新；加变异 **P41-M14** 钉住。
- **状态**：fixed（方案 **L12** 与 §三·3.2 参考实现自相矛盾（建客户端失败 ⇒ 500 还是 502）⇒ 协调方裁决 **L12 优先**（决策优先于参考实现），方案 §三·3.2 的参考实现**已同步改成 500**、卡片内联随之更新，并加变异 **P41-M14** 钉住）

---

## M425 · 「取号失败」「归还账号失败」两条日志**回显原始错误文本**

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 2 任务评审的 **Minor 1** ⇒ 协调方**升格**为必改）
- **问题**：**L21** 明写「网关**不回显原始错误**，**日志里也不回显**」——
  这两条日志把池的原始错误（`%v`）打了出来。
- **协调方裁决**：**改** —— 只记**错误类型**（`%T`）+ 账号 id。
  ⚠️ **理由**：池/sqlite 的错误文本是否带凭据**本卡判不了**（评审的「⚠️ 无法判定」项 1）
  ⇒ **无法证伪就不放行**。可观测性的损失记进方案 **§七·9**（交给 P4-7 补一条可脱敏的日志通道）。
- **状态**：fixed（「取号失败」「归还账号失败」两条日志**回显原始错误文本**，违反 L21 ⇒ 已改成只记**错误类型**（`%T`）+ 账号 id：`internal/gateway/images.go:160` 与 `:180`）

---

## M426 · `failureSummary` 只带**分类**，不带 L21 要求的**状态码**

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 2 任务评审的 **Minor 5** ⇒ 协调方**升格**为必改）
- **问题**：L21 要求日志记「**分类 + 状态码 + 账号 id**」，实现只有「分类 + 账号 id」；
  且 5xx（`imgapi.Error.Kind == nil`）返回 `"unknown"`，与「不是 imgapi.Error」**不可区分**。
- **处置**：**fix 轮 1 改** —— 摘要改成 `分类/状态码`（如 `unauthorized/401`）。
- **状态**：fixed（`failureSummary` 只带**分类**、不带 L21 要求的**状态码** ⇒ 已改成「分类/状态码」（如 `unauthorized/401`，见 `internal/gateway/server.go` 的 `failureSummary`））

---

## M427 · `res == nil` 没有守卫（`ImageClient` 返回 `(nil, nil)` ⇒ panic）

- **来源卡**：[P4-1](tasks/P4-1.md)（**协调方补**，评审没提）
- **问题**：`handleImages` 直接 `res.Images` ⇒ `ImageClient` 若返回 `(nil, nil)` 就 panic。
  （真实 `imgapi.Generate` 不会，但**接口契约没写死**。）
- **处置**：**fix 轮 1 改** —— `if res == nil || len(res.Images) == 0`。
- **状态**：fixed（`res == nil` 没有守卫 ⇒ 已在 `internal/gateway/images.go` 加 `if res == nil || len(res.Images) == 0`）

---

## M428 · 「客户端构造失败」这条路径**一条日志都不记**

- **来源卡**：[P4-1](tasks/P4-1.md)（**协调方补**，评审没提）
- **问题**：不回显原始错误是对的，但连一条**安全**摘要也没有 ⇒ 运营侧完全失聪。
- **处置**：**fix 轮 1 补** —— 记「账号 id + 错误类型」。
- **状态**：fixed（「客户端构造失败」这条路径**一条日志都不记** ⇒ 已补「账号 id + 错误类型」（`internal/gateway/images.go:190` 的「生图客户端构造失败: id=%d 类型=%T」））

---

## M429 · `io.LimitReader` 对超长请求体是**静默截断** ⇒ 报 400 而不是 413

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 2 任务评审的 **Minor 4**）
- **问题**：超过 1 MiB 的请求体被截断 ⇒ 落到「请求体不是合法的 JSON」⇒ 400。
  语义上应是 413 / 明确的「请求体过大」。
- **裁定**：**deferred** —— 加 413 要动 L12 的状态码表，收益一般 ⇒ 留给最终整枝评审分诊。
- **状态**：todo（`io.LimitReader` 对超长请求体是**静默截断** ⇒ 报 400 而不是 413 ——**为什么可以留**：加 413 要动 **L12 的状态码表**、收益一般 ⇒ 状态码口径留给最终整枝评审一起定）

---

## M430 · 错误路径 `params = p` 把网关注入的 `Now: s.now()` **整个丢掉**

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 2 任务评审的 **Minor 6**）
- **问题**：`errmap.Map` 返回的 `Params.Now` 故意留零 ⇒ 失败路径上注入的时钟不生效
  （`Scheduler.Release` 会用它自己的时钟补 ⇒ **语义正确**）。
- **裁定**：**deferred** —— 语义无碍，只是 `ServerOptions.Now` 在失败路径上不起作用。
- **状态**：todo（错误路径 `params = p` 把网关注入的 `Now: s.now()` **整个丢掉**（`errmap.Map` 的 `Params.Now` 故意留零）——**为什么可以留**：**语义无碍**（`Scheduler.Release` 会用它自己的时钟补）⇒ 只是 `ServerOptions.Now` 在失败路径上不起作用，合入后处理）

---

## M431 · Task 2 实施者的 6 条顾虑 —— 协调方逐条裁定

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 2 实施报告 §7）
- **1. 多导出 `NewImgapiClient`** ⇒ **accepted**：L18（「账号 → 客户端」的映射只留一份）要能自证，
  而本卡没有 `cmd/` 入口 ⇒ 不导出这个适配闭包，那条唯一映射在本卡里**没有任何一处被引用**。
  ⚠️ 它的「唯一映射」性质由 **T2.17** 钉住。
- **2. T2.16 用了真 sqlite（临时库）+ 假候选源** ⇒ **accepted**：
  `pool.Scheduler` 的字段（`maxCandidates` / `forbiddenThreshold` / `suspectWindow`）**全是未导出**，
  唯一能观测候选预算的口子是**它传给 `CandidateSource` 的 `max`**（`internal/pool/lease.go:174`）；
  而 `pool.Store` 是**二十来个方法的接口** ⇒ 造假件不现实 ⇒ 用真 sqlite 临时库当 `Store`。
  ⚠️ **方案的 §五 说明已同步订正**（不再写「只有 T2.15 用真库」）。
- **3. P41-M6 / M41-M7 没「整段删光」** ⇒ **accepted 且已写进方案 §六**：
  整段删光会让红变成**编译失败**（假红，违反硬约束 #13）⇒ 方案的变异写法**已改成自洽的等价写法**。
- **4. T2.11 的「状态回 fresh」断言挪到 T2.15** ⇒ **accepted**：假池看不到账号状态；
  真库那条（策略拒绝 ⇒ 回 `fresh` 且 `used_count=1`）**覆盖没丢**，反而比方案多了一条断言。
- **5. 「取号失败」日志回显池的原始错误** ⇒ **已升格为 M425**，fix 轮 1 改。
- **6. `errmap.Map` 的 `else` 分支不可达** ⇒ **accepted**：保留为防御性分支，
  **没给它写用例**（写了也是恒真断言）。方案里已注明这个分支实际不可达。
- **状态**：accepted（P4-1 Task 2 实施者的 6 条顾虑已逐条裁定 —— **为什么现在不用改**：6 条里 5 条明确「**接受**」（T2.18 的 `recover()` 里用 `t.Fatalf` 是**故意**的、T2.20 用 `strings.Contains` 断言措辞、T2.17 多绑一层 `bogdanfinn`、T2.20 的「归还失败仍返回 200」语义正确），第 5 条已转 **M425** 处理，第 6 条已办 ⇒ 无遗留）

---

## M432 · 池/sqlite 的错误文本是否带凭据 —— **判不了** ⇒ 网关日志只记类型

- **来源卡**：[P4-1](tasks/P4-1.md)（Task 2 任务评审的「⚠️ 无法从 diff 判定」项 1）
- **问题**：`internal/pool/sqlite` 在**未改动的代码**里，本卡 diff 判不了它的错误文本带不带凭据。
  （评审已确认 `pool.Account.Identity()` 的错误文本只带账号 id 与模板 id，**无邮箱**。）
- **协调方裁决**：**无法证伪就不放行** ⇒ 网关日志只记**错误类型**（见 **M425**）。
- **下游义务**：方案 **§七·9** —— P4-7 落地统一日志时，要给一条**可脱敏的错误日志通道**
  （脱敏函数放 `internal/util` 或 `internal/imgapi` 那边，**不要复制第二份**）。
- **状态**：todo（给池/sqlite 的错误文本一条**可脱敏**的错误日志通道（脱敏函数放 `internal/util` 或 `internal/imgapi`，**不要复制第二份**）——**为什么可以留**：这是 **P4-7** 统一日志时的义务（方案 §七·9）；网关侧已按「无法证伪就不放行」只记**错误类型**（见 **M425**）⇒ 归 P4-7）

---

## M433 · 「取号失败」这条日志的 L21 修复**没有用例覆盖**

- **来源卡**：[P4-1](tasks/P4-1.md)（fix 轮 1 实施者的顾虑 3 ⇒ 协调方复核确认）
- **问题**：fix 轮 1 把 `s.logf("取号失败: %v", err)` 改成 `s.logf("取号失败: 类型=%T", err)`
  （L21：日志里也不许回显原始错误）—— 但**没有任何用例**走到这条路径
  （`Acquire` 返回**非** `pool.ErrNoAvailableAccount` 的错误）⇒
  这处修复**没有测试保护**：将来有人把 `%T` 改回 `%v`，**整包仍然全绿**。
- **后果**：池 / sqlite 的错误文本是否带凭据**本卡判不了**（见 **M432**）⇒
  L21 在这条路径上失守时**没有报警**。
- **对比**：「归还账号失败」「客户端构造失败」两条日志**有**覆盖
  （T2.14 / T2.13 都断言了「日志里没有秘密占位值」）⇒ **只有这一条是裸的**。
- **处置**：**不单独开卡** ⇒ 归 **P4-7**（方案 §七·9 的义务 9：统一日志时给一条
  「可脱敏的错误日志」通道），补的时候顺手把这条路径也纳入。
- **复审追加**：fix 轮 1 的 scoped 复审**独立复现**了这条（把它改回 `%v` ⇒ 整包仍全绿），
  并按它的尺子判「够得上 **Important**」（改回 `%v` ⇒ 池/sqlite 的原始错误文本回到日志里 ⇒
  正是本卡「无法证伪就不放行」要防的事）⇒ **协调方裁决：本轮（fix 轮 2）一并补掉**
  （与复审 R-2 合并成一条用例 **T2.20**）。
- **协调方/复审确认**：scoped re-review（轮 2）**独立复现并关闭**这条 —— 把「取号失败」日志改回 `%v` ⇒ **真红**、红因正是「日志里不该有池的原始错误文本」。
- **状态**：fixed（fix 轮 2 已修：补一条用例覆盖「取号失败」这条日志 ⇒ 不进修复循环的部分仍是方案 §七·9「统一日志时给一条可脱敏通道」的义务，归 P4-7）

---

## M434 · T2.17 是**间接**证明「账号的代理被带上」⇒ 抓不住「代理被换成别的地址」

- **来源卡**：[P4-1](tasks/P4-1.md)（协调方独立探针发现）
- **问题**：T2.17 的手法是「给账号一个**非法**代理 ⇒ 建客户端报错且错误提到 `proxy`
  ⇒ 再把 `ProxyURL` 清空 ⇒ 同一账号不再报错」。
  它能抓住「代理被**丢掉**」（那正是 **I-2** 要修的），
  但**抓不住**「代理被**换成了另一个地址**」——
  例如有人把映射改成「统一用一个出口代理」⇒ 报错照样提到 `proxy` ⇒ 用例照样绿。
  ⇒ 本项目「一个账号一个固定代理 / IP」的前提**仍有一类退化不被覆盖**。
- **协调方已用更强的手法独立验过**：`NewImgapiClient` 建出的客户端里**生效的代理**
  逐字等于账号的 `ProxyURL`（用 `bogdanfinn.TlsClient.GetProxy()` 直接读），
  且非法代理的错误文本是 `imgapi: proxy not applied (want ***, got "")` ⇒ **代理口令没漏**。
- **处置**：建议补一条**直接**断言（形态同上）：
  ⚠️ `internal/gateway` 的 `ImageClient` 是**接口** ⇒ 测试里要**类型断言**成 `*imgapi.Client`，
  再从导出的 `Client.HTTP` 字段断言成 `*bogdanfinn.TlsClient` 读 `GetProxy()`。
- **实施者已做**：T2.17 加了直读断言（`GetProxy()` 逐字等于账号的 `ProxyURL`）。
- **复审确认**：scoped re-review（轮 2）跑了**两种**代理篡改写法
  （`imgquota.NewClient` 剥 userinfo / `gateway.NewImgapiClient` 剥 userinfo）⇒ **都红**，
  红因正是**新的直读断言**（`生效的代理 = "http://127.0.0.1:18080",想要逐字等于 "http://user:<…>@127.0.0.1:18080"`）
  ⇒ **缺口确实补上了**。
- **状态**：fixed（fix 轮 2 已修：补一条**直接**断言「客户端真正生效的代理 == 账号的代理地址」，不再只靠「建客户端报错且错误提到 proxy」的间接手法）

---

## M435 · `res == nil` 守卫**零测试保护**（fix 轮 1 新增的守卫没被用例咬住）

- **来源卡**：[P4-1](tasks/P4-1.md)（fix 轮 1 scoped 复审的 **Important** —— 本轮唯一一条）
- **问题**：fix 轮 1 在 `server.go:178` 加了 `if res == nil || len(res.Images) == 0 {`，
  但**没有任何用例咬住它** ⇒ 把 `res == nil ||` 删掉 ⇒ **整包仍然全绿**。
- **后果**：将来重构时把守卫简化成 `len(res.Images) == 0`（这在重构时非常自然）⇒ 合入 ⇒
  一旦有 `ImageClient` 实现返回 `(nil, nil)`，`handleImages` 会 **panic** ⇒
  `net/http` 吞掉 panic 并**掐断连接**（客户端拿不到任何 HTTP 响应，而不是干净的 502）
  ⇒ 极难排查的故障形态。账号倒还是会归还（panic 会展开 `defer`）⇒ **不漏号**，但客户端侧是「连接被重置」。
- **协调方独立复验**（仓库外副本，跑完即删）：删掉 `res == nil ||` ⇒ **整包仍全绿**；
  配一个 `(nil, nil)` 的客户端 ⇒ `panic: runtime error: invalid memory address or nil pointer dereference`
  （栈顶 `gateway.(*Server).handleImages` `server.go:178`）⇒ 还原守卫 ⇒ **502** + 「上游没有返回图片」。
- **处置**：**fix 轮 2 修** —— 新增 **T2.18** `TestServerHandlesNilResultWithoutPanic`
  （⚠️ 用例里要用 `defer`/`recover()` **把 panic 变成一条干净的断言失败** ——
  否则 P41-M15 变异时**整个测试二进制崩掉**）+ 变异 **P41-M15**。
- **协调方独立确认**：仓库外副本，去掉 `res == nil` 守卫 ⇒ **T2.18 真红**、
  红因 `handler panic: runtime error: invalid memory address or nil pointer dereference`、
  **二进制没崩**（其余用例照常出结果）⇒ **缺口确实补上了**。
- **状态**：fixed（fix 轮 2 已修：新增 **T2.18** `TestServerHandlesNilResultWithoutPanic`，咬住 fix 轮 1 在 `internal/gateway/server.go` 加的那个 `res == nil` 守卫）

---

## M436 · `failureSummary` 的输出**没有任何用例断言**

- **来源卡**：[P4-1](tasks/P4-1.md)（fix 轮 1 scoped 复审的 **R-1**）
- **问题**：fix 轮 1 按裁决把它改成「`分类/状态码`」（L21 要求日志带状态码），
  但测试里**一次都没调用过它** ⇒ 把状态码去掉 ⇒ **整包仍全绿**。
- **后果**：将来有人「顺手清理」那段 `if e.Status <= 0 {…} / fmt.Sprintf` ⇒
  日志从 `unauthorized/401` 退化成 `unauthorized` ⇒ 运营侧再也分不出「401」与「5xx(Kind==nil)」
  ⇒ **没有任何测试会报警**。
- **处置**：**fix 轮 2 修** —— 新增 **T2.19** `TestFailureSummaryCarriesCategoryAndStatus`
  （8 种输入：`unauthorized/401`、`rate_limited/429`、`forbidden/403`、`quota_exhausted/429`、
  `content_policy/400`、`unknown/500`（`Kind==nil`）、`Status<=0` ⇒ 只给分类、不是 `imgapi.Error` ⇒ `unknown`）
  + 变异 **P41-M16**。
- **协调方独立确认**：仓库外副本，`failureSummary` 去掉状态码 ⇒ **T2.19 真红**（含 6 个子用例）、
  红因「failureSummary = unauthorized，想要 unauthorized/401」⇒ **缺口确实补上了**。
- **状态**：fixed（fix 轮 2 已修：新增 **T2.19** `TestFailureSummaryCarriesCategoryAndStatus`，钉住 `failureSummary` 的「分类/状态码」形状）

---

## M437 · 三条日志的「存在性」无保护，且其中两条的「内容安全」无保护

- **来源卡**：[P4-1](tasks/P4-1.md)（fix 轮 1 scoped 复审的 **R-2**）
- **问题**：「取号失败」「归还账号失败」两条**改回 `%v` 也全绿**；
  「生图客户端构造失败」那条的**内容安全**有保护（改回 `%v` 会红），但**整条删掉也全绿**
  ⇒ 三条日志的**存在性**都没保护。
- **后果**：将来一次重构就能把某条日志删掉，**没人知道** ⇒ 运营侧出问题时完全失聪。
- **处置**：**fix 轮 2 修** —— 新增 **T2.20** `TestServerLogsEveryFailurePathWithoutSecrets`
  （**一条**用例覆盖三条：日志**存在** + **不回显**占位秘密 + 响应体同样不含）。
- **协调方独立确认**：仓库外副本，四条变异全部按**正确的用例 + 正确的红因**变红 ——
  ①「取号失败」日志改回 `%v` ⇒ 红（秘密进日志）；②「取号失败」日志整条删掉 ⇒ 红（存在性）；
  ③「生图客户端构造失败」日志整条删掉 ⇒ 红（存在性）；
  ④（实施者另跑了「归还账号失败」那条）⇒ 红。
  ⇒ **缺口确实补上了**。
- **状态**：fixed（fix 轮 2 已修：新增 **T2.20** `TestServerLogsEveryFailurePathWithoutSecrets`，钉住三条日志的「**存在**」与「**内容不带原始错误**」）

---

## M438 · T2.14 第三子用例的判据**依赖 `internal/imgapi` 的 `Error()` 拼装形状** ⇒ 假绿风险

- **来源卡**：[P4-1](tasks/P4-1.md)（fix 轮 1 scoped 复审的 **R-3**；实施者 §F8 顾虑 1 也自陈过）
- **问题**：两条否定断言（「不含 `imgapi: `」「不含 `HTTP 401`」）依赖 imgapi 当前的
  `Error()` 拼装形状（`Kind.Error()` 带 `imgapi: ` 前缀 + ` (HTTP %d)`）。
  ⚠️ **复审实测**：imgapi 改了形状（去前缀 + `(401)`）⇒ **P41-M13 变成假绿**
  （响应体已被上游原文污染，用例却全绿）。
- **后果**：**保护失效的那天没人知道** ⇒ L21 的「或已脱敏的 `imgapi.Error.Message`」那半句就敞开了。
- **处置**：**fix 轮 2 修** —— 判据改成**逐字相等**
  （解 JSON 出 `ErrorResponse` ⇒ `resp.Error.Message == safeMessage`）⇒
  只依赖「网关下发的是 `e.Message` 本身」这一条**语义**，不再依赖 imgapi 的文案；
  ⚠️ 改完之后 **P41-M13 必须仍然变红**。
- **协调方独立确认**：仓库外副本，`upstreamMessage` 回退成 `err.Error()` ⇒
  **T2.14 第三子用例仍真红**、红因是正文里出现了上游原文
  （`imgapi: token 无效 (HTTP 401): …`）而不是那条已脱敏的 Message
  ⇒ **换判据后 P41-M13 的效力没丢**。
- **状态**：fixed（fix 轮 2 已修：T2.14 第三子用例的判据改成**逐字相等**，不再依赖 `internal/imgapi` 的 `Error()` 拼装形状 ⇒ 去掉假绿风险）

---

## M439 · `gateway.NewImgapiClient` 是实施者加的导出符号，方案的 Produces 清单**漏了它**

- **来源卡**：[P4-1](tasks/P4-1.md)（fix 轮 1 scoped 复审 §4·2）
- **问题**：它不在 brief §八 的 Task 2 Produces 清单里 ⇒ **方案与实现对不上**
  （将来照清单核对会以为多了个符号，或反过来把它当冗余删掉）。
- **复审的判断**：**它不是多余的** —— L18 要求「账号 → 生图客户端」的映射全仓只有一份，
  而本卡**没有 `cmd/` 入口** ⇒ 没有这个适配闭包，那份唯一映射在本卡里**一处都不会被引用**
  ⇒ L18 无法自证；而且 **I-2 正冲着它**、T2.17 也挂在它身上。
- **处置**：**已修** —— 方案 §八 的 Task 2 Produces 清单补上 `gateway.NewImgapiClient`
  （并写明「不许删」的理由）⇒ 卡片内联随之更新（逐字一致）。
- **状态**：fixed（fix 轮 2 的方案订正里已把 `gateway.NewImgapiClient` 补进方案 §八 的 Task 2 Produces 清单，并写明「不许删」的理由）

---

## M440 · fix 轮 2 实施者的 6 条顾虑 —— 协调方逐条裁定

- **来源卡**：[P4-1](tasks/P4-1.md)（fix 轮 2 的实施者报告 §G8）
- **1（P41-M16 第一版是假红）**：变异写成裸 `return category` ⇒ `fmt` 导入没人用 ⇒ 红的是**编译失败**
  ⇒ 改成 `fmt.Sprintf(%s, category)` 才是真红。
  ⇒ **裁决**：做法正确（记在案）。**教训并入硬约束 #13 的同类**：变异必须保证「红的是**断言失败**」
  而不是编译失败 —— 凡是「删掉某个值就可能让某个导入没人用」的写法，**要么保持那个导入仍被使用**，
  **要么换一种写法**。
- **2（T2.18 的 `recover()` 里用 `t.Fatalf` ⇒ panic 后该用例后续断言不再执行）**：**裁决：接受**。
  这是**故意**的（panic 之后本来就没有可断言的东西），而且正是靠它把 panic 变成**一条**干净的断言失败。
- **3（T2.20 用 `strings.Contains` 断言日志措辞 ⇒ 措辞将来若改会误报）**：**裁决：接受**。
  换来的是「日志里多出**任何**原始错误文本都能被抓到」；措辞是本卡自己的实现细节，改措辞时顺手改断言即可。
- **4（T2.17 多绑一层 `internal/httpclient/bogdanfinn`）**：**裁决：接受**（复审也点名了这是已知代价）。
  ⚠️ 换 HTTP 客户端实现时**这条用例要跟着改** —— 记在账本里，别到时候以为用例坏了。
- **5（T2.20 的「归还账号失败」子用例断言响应是 200）**：**裁决：接受**。
  语义正确：生图**本身成功**、只是**归还**失败 ⇒ 不影响响应（归还失败只进日志，号由回收器兜底）。
- **6（`NewImgapiClient` 导出符号 ⇒ 协调方补进卡片 §八 的 Produces）**：**已办** —— 
  方案 §八 的 Task 2 Produces 清单**已补**上它并写明「不许删」的理由（复审 §4·2 的判断：它不是多余的）
  ⇒ 卡片内联随之更新（逐字一致）。
- **状态**：accepted（P4-1 fix 轮 2 实施者的 6 条顾虑已逐条裁定 —— **为什么现在不用改**：第 1 条（变异写法）已按「红必须是断言失败」的硬约束 #13 改对，第 2/3/4/5 条明确「**接受**」（`recover()` 里用 `t.Fatalf` 是故意的、`strings.Contains` 断言措辞、多绑一层 `bogdanfinn`、归还失败仍返回 200），第 6 条已办 ⇒ 无遗留）

---

## M441 · T2.17 的失败信息把**带 `user:password` 的代理地址**原样打进 CI 日志

- **来源卡**：[P4-1](tasks/P4-1.md)（fix 轮 2 scoped 复审的 **M-1** —— 复审后**仅剩**的一条 Minor）
- **问题**：T2.17 的直读断言在失败时用 `%q` 打出 `tc.GetProxy()` 的实际值与期望值，
  而那个值就是账号的代理地址 —— 形状是 `http://user:<password>@host:port`
  ⇒ **代理口令会进 CI 日志**。
- **复审的判断**：**Minor** —— 今天这条用例用的全是**占位值** ⇒ 不漏真凭据，
  所以不构成 L21 失守（真要漏凭据就是 Important 了）。
- **处置**：**Minor 不进修复循环**（SDD 的规矩：Minor 全部留给最终评审）⇒ **记在这里**。
  ⚠️ **将来若这条用例改指向真代理**，**先脱敏再断言**（例如只断言 `host:port` 与 user 部分逐字相等，
  或把口令替换成 `***` 之后再比）—— 别到时候把口令打进 CI 日志。
- **状态**：todo（T2.17 的失败信息用 `%q` 打出**带 `user:password` 的代理地址** ⇒ 将来这条用例若改指向真代理，代理口令会进 CI 日志 ——**为什么可以留**：今天这条用例用的**全是占位值**、不漏真凭据 ⇒ 只在用例改指向真代理之前才需要脱敏（只断言 `host:port` / 把口令换成 `***` 再比）⇒ 合入后处理）
---

## M442 · P4-2 §五 T42.12 的「3 个号」与「Release 次数 == 全部尝试次数」**自相矛盾** —— 协调方裁定

- **来源卡**：[P4-2](tasks/P4-2.md)（实施者的顾虑 #1）
- **问题**：方案 §五 T42.12 那一句**同时**写了「**3 个号都被归还**」和「（Release 次数 == 全部尝试次数）」——
  而在 `n=3`、子请求 2 失败且**重试也失败**（耗尽 3 次尝试）的情形下，
  总尝试数是 `1（子请求 1 成功）+ 3（子请求 2 的三次尝试）= 4`
  ⇒ **3 与 4 不可能同时成立**（「3」是按「子请求不重试」心算出来的**算术笔误**）。
- **裁决**：**以括号里的口径为准**（Release 次数 == 全部尝试次数 == **4**）。理由四条：
  ① 括号那句是**可断言**的，正文那句不是；
  ② 方案 §二 **L8** 的不变量是「**所有领过的号都要归还**（不许漏号）」——
     按「全部尝试次数」断言才是这条不变量的准确形式；
  ③ 实施者还**加严**了：逐个断言「**每个领过的号 id 都在归还列表里、顺序一一对应**」，
     比「数个数」更强 ⇒ **不可能掩盖漏号**；
  ④ 本卡**不**改实现（改实现的收益为零，风险是引入回归）。
- **处置**：**实现不动**；把方案 §五 T42.12 那句的「3 个号」改写成「全部尝试过的号 == 4」并写清算式；
  卡片内联随之更新（**逐字一致**，已程序校验）。
  ⇒ 与 [M319](deferred-minors.md) 同型：**改方案措辞，不动实现**。
- **状态**：accepted（P4-2 §五 T42.12 的「3 个号」与「Release 次数 == 全部尝试次数」自相矛盾 ⇒ 协调方裁定**以括号里的口径为准**（== 4），方案 §五 那句已改写成「全部尝试过的号 == 4」并写清算式、卡片内联同步 ——**为什么现在不用改**：**实现不动**（改实现的收益为零、风险是引入回归），方案措辞已订正 ⇒ 本条无遗留）

---

## M443 · P4-2 实施者的 6 条顾虑 —— 协调方逐条裁定

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 实施报告 §七「顾虑清单」）
- **1（T42.12 的口径冲突）**：**已单列**为 [M442](deferred-minors.md)，不重复。
- **2（`n=10` 一次最多烧 10 个号的额度；重试把上游失败放大到 `n × 3` 次取号）**：**接受**。
  方案 §二 **L13** 与 §七「交给下游的义务」已经写了「限流按**张数**计」——
  ⚠️ **本条把它升级为硬前置**：**P4-3（限流）与 P4-6（记账）落地前，`n>1` 是没有速率限制的**
  ⇒ **P4-3 / P4-6 不许在这两条之前被算作「已完成」**；下游卡片照办。
- **3（同一个账号可以承担同一请求的多张图）**：**接受**（方案 §二 **L10** 已拍板）。
  本卡**不**实现「请求内排除已用过的号」⇒ ⚠️ 后果：一次 `n=10` 的请求可能反复命中池里的同一批号
  （由「最少使用」排序 + 号级冷却兜底）。若日后要「一请求一账号」，**另开卡片**，不要在本卡上打补丁。
- **4（策略拒绝仍返回 502；「重试期间池空 ⇒ 保留上一次上游失败（502）而不是 503」的口径需 P4-7 定稿）**：
  **接受** ⇒ 把这两条列为 **P4-7 的前置议题**（P4-7 = 错误映射 / 状态码定稿）。
  ⚠️ **在 P4-7 定稿前，这两条口径以本卡为准**，别的卡不许擅自改。
- **5（变异副本目录踩到 Go 的 `ignoring go.mod in system temp root`）**：**接受**
  （Go 工具链的环境限制，`cmd/go/internal/modload/init.go` 的 `search.InDir(modRoot, os.TempDir())` 判定，
  **与本卡实现无关**）。⚠️ 复现本卡变异自证时，副本要放在**非系统临时根**的目录
  （例如 `D:/tmp/<具名子目录>/`），别放在 `%TEMP%` 底下。
- **6（卡片状态 / `status.json` / `README.md` 未动；临时脚本与仓库外副本用完即删、未提交）**：
  **核对通过** —— `git show --stat dfad4e0` **只含 6 个交付文件**，`6574be3` **只含报告文件**；
  工作区干净；仓库里没有残留的临时脚本或副本。
- **状态**：accepted（P4-2 实施者的 6 条顾虑已逐条裁定 —— **为什么现在不用改**：第 1 条已单列为 **M442**；第 2/3/4 条明确「**接受**」并升级为 **P4-3 / P4-6 / P4-7** 的硬前置或议题，已随卡片 §七落盘；第 5 条是 Go 工具链的环境限制（`ignoring go.mod in system temp root`）；第 6 条已核对通过（`dfad4e0` / `6574be3` 只含交付文件）⇒ 无遗留）
---

## M444 · `gatewayError.cause` 是**只写字段**，注释却说「只进日志」—— 注释与事实相反

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 任务评审的 **M-1**）
- **事实**：`internal/gateway/images.go` 的 `cause` 字段**4 处赋值、0 处读取** ⇒ 它**从未进过任何日志**
  （日志用的是 `failureSummary(err)` 摘要与 `%T` 类型）。而字段注释写的是「**cause 只进日志**」。
- **为什么是问题**：会让后来的维护者以为「日志里能看到原始错误」，从而**不敢再往里加内容** ——
  而原始错误恰恰**可能带 token / cookie / 代理口令**（全局约束：错误信息里不回显凭据）。
- **协调方裁定（方向）**：**正确做法是改注释，不是把 `cause` 打进日志** ——
  把它打进日志**会直接违反全局约束**（上游原文带凭据）⇒ 现实现（不打日志）**是对的**，
  错的是那句注释。改成「cause 保留原始错误，**当前未进日志**（日志只留类型/摘要）」。
  ⚠️ 这条出自 brief §三·3.2 的**逐字参考实现** ⇒ 要改就**方案 + 实现一起改**，
  否则下一个实施者会把错注释照抄回去。
- **状态**：todo（把 `internal/gateway/images.go` 的 `gatewayError.cause` 注释改成实话（「保留原始错误，**当前未进日志**（日志只留类型/摘要）」）——**为什么可以留**：现实现（4 处赋值、0 处读取、从不进日志）**是对的**，错的是那句注释；把它打进日志会**直接违反**全局硬约束 ⇒ 纯注释改动，且出自 brief 的逐字参考实现 ⇒ 要改就方案 + 实现一起改）

---

## M445 · `images.go` 里两处**不可达分支**（噪音代码 + 注释自相矛盾）

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 任务评审的 **M-2**）
- **事实**：`images.go:98-101`（`if !errors.As(err, &ge)`）—— `generateOnce` 的每个错误出口都返回
  `*gatewayError` ⇒ 永远命中 ⇒ 不可达；`images.go:112-119`（`if last == nil` 兜底 500）——
  `limit >= 1` ⇒ 循环至少跑一轮 ⇒ `last` 必非 nil ⇒ 不可达。
  且第 112-119 行那段兜底与 `:108` 的注释（「能走到这里说明前面已经失败过 ⇒ last 一定非 nil」）**自相矛盾**。
- **协调方裁定（方向）**：可留可删。**留** ⇒ 把注释改成「**兜底：理论上不可达**，只为不让 `nil` 逃出去」；
  **删** ⇒ 注意别引入未使用变量（硬约束 #13：让导入/变量没人用 ⇒ 编译失败 = 假红）。
  ⚠️ 同样出自 brief 的逐字参考实现 ⇒ 动之前先改方案。
- **状态**：todo（`internal/gateway/images.go` 里两处**不可达分支**（`:98-101` 的 `if !errors.As(err, &ge)`、`:112-119` 的 `last == nil` 兜底，且与 `:108` 的注释自相矛盾）——**为什么可以留**：可留可删、**不影响行为**；同样出自 brief 的逐字参考实现 ⇒ 动之前先改方案，且删的时候注意别让导入/变量没人用（硬约束 #13）⇒ 合入后处理）

---

## M446 · 【测试断言缺口】「上游给了 N 张图，只取第一张」这行日志**无任何断言**

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 任务评审的 **M-3**）
- **事实**：T42.5 只断言 `data` 只有 1 条且等于第一张，**没断言这行日志存在，也没断言日志里不含图像字节**。
- **为什么是问题**：这行日志是唯一把「上游给了几张」写进日志的地方；将来有人改成
  `s.logf("上游给了 %d 张图: %v", len(res.Images), res.Images)`（把图塞进日志）**不会有任何测试变红**。
- **评审实测**：当前日志**恰好**是 `上游给了 2 张图,只取第一张`，不含图像字节 ⇒ **实现是对的，缺的是回归保护**。
- **补法**：在 T42.5 里加 2 行断言（日志含「上游给了 2 张图」+ 不含第二张图的字节）。
- **状态**：todo（给 T42.5 加两条断言（日志含「上游给了 2 张图」+ **不含**第二张图的字节）——**为什么可以留**：当前日志**恰好**是「上游给了 2 张图,只取第一张」、不含图像字节 ⇒ **实现是对的**，缺的是**回归保护**（将来有人把图塞进日志不会变红）⇒ 纯测试补强、成本低，合入后一并补）

---

## M447 · 【测试断言缺口】`n = 10`（上限本身）**没有端到端用例**

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 任务评审的 **M-4**）
- **事实**：T42.1 只覆盖**协议层**解析；编排层只打过 n=2 / n=3 / n=11 ⇒ **没有任何用例跑过 n=10**。
- **为什么是问题**：off-by-one（例如把上限写成 9、或把循环写成 `i < n-1`）在 n=3 上是看不见的；
  方案 §二 L1（上限 10）与 L9（`data` 长度恒等于 `n`）缺回归保护。
- **评审实测**：`n=10` ⇒ 生图 10 次 / 取号 10 次 / 归还 10 次 / `data` 恰好 10 条且字节逐个对应
  ⇒ **实现是对的**。
- **补法**：加一条 `TestServerHandlesMaxNEndToEnd`（复用现成的 `seqPool` / `seqClient`，成本很低）。
- **状态**：todo（加一条 `TestServerHandlesMaxNEndToEnd`（`n = 10` 的端到端用例）——**为什么可以留**：评审实测 n=10 ⇒ 生图 10 次 / 取号 10 次 / 归还 10 次 / `data` 恰好 10 条 ⇒ **实现是对的**，缺的是**上限本身**的回归保护（off-by-one 在 n=3 上看不见）⇒ 纯测试补强、成本低，合入后一并补）

---

## M448 · 【测试断言缺口】T42.11 只断言状态码，**没断言错误体的 `type`**

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 任务评审的 **M-5**）
- **事实**：T42.11 断言了 `502` / `Acquire 2` / `生图 1`，**没断言 `error.type`**。
- **为什么是问题**：「重试期间池空 ⇒ 保留上一次的上游失败」这句话的准确含义恰恰是
  **错误体仍然是上游错误（`upstream_error`）**，而不是「池空」（`no_account_available`）——
  后者同样是 502 但语义完全不同（**P4-7 要按 `type` 细分状态码**）。
  将来若有人把「重试期池空」写成 `kindNoAccount` + `status=502`，**T42.11 仍会绿** ⇒ 这条不对称口径失去保护。
- **评审实测**：当前实现给出 `type="upstream_error"`、`message="上游说凭据无效"` ⇒ **实现是对的**。
- **补法**：在 T42.11 里加 `error.type == "upstream_error"` 与「message 不含『账号』」两条断言。
- **状态**：todo（给 T42.11 加 `error.type == "upstream_error"` 与「message 不含『账号』」两条断言 ——**为什么可以留**：当前实现给出 `type="upstream_error"`、`message="上游说凭据无效"` ⇒ **实现是对的**，缺的是对「**重试期间池空 ⇒ 保留上一次上游失败**」这条**不对称口径**的回归保护 ⇒ 纯测试补强、成本低，合入后**优先**补）

---

## M449 · 【测试断言缺口】T42.10 只断言 503，**没断言 `error.type == "no_account_available"`**

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 任务评审的 **M-6**）
- **事实**：T42.10 只断言状态码 503 / Acquire 1 / Release 0 / 生图 0，`error.type` 没断言
  ⇒ 常量 `kindNoAccount` **没有任何一处测试钉住**。
- **评审实测**：当前为 `type="no_account_available"`、`message="当前没有可用的账号"` ⇒ **实现是对的**。
- **补法**：在 T42.10 里加 `error.type == "no_account_available"`。
- **状态**：todo（给 T42.10 加 `error.type == "no_account_available"` 断言 ——**为什么可以留**：当前实现给出 `type="no_account_available"`、`message="当前没有可用的账号"` ⇒ **实现是对的**，常量 `kindNoAccount` 只是没有别的断言在钉 ⇒ 纯测试补强、成本低，合入后一并补）

---

## M450 · 【观察】Transient 类失败**不换号** —— 方案 §二 L5 的「换号是天然的」论证不完整

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 任务评审的 **O-1**）
- **事实**：`internal/pool/state.go:240-242` ⇒ `TriggerTransient` 让账号**回到 `fresh`**（账号无罪）；
  而 `pool.Scheduler.pickCandidates` 只领 `fresh` 的号（`internal/pool/lease.go:186`）。
- **推论**：「重试换号」**只对 401 / 403 / 429 / 额度用尽成立**（它们把号踢出 `fresh`）。
  对 **5xx / 网络错 / 未知错误**（`errmap` 归为 `TriggerTransient`）：
  ① 池里只有 1 个号 ⇒ **3 次尝试全打在同一个号上**（烧它 3 次额度）；
  ② 池里 ≥ 2 个号 ⇒ 靠 `used_count` 升序（`lease.go:163`，领用时 +1）把刚用过的号排到后面，**才换得开**。
- **不判为缺陷**：本卡实现**完全符合 brief**（每次重试都重新取号 ✅；
  且 §二 **L10** 已明文「不实现『一个请求内排除已用过的号』」⇒ 复用是**允许的**）。
  这是**需求书 L5 的论证不完整**，不是实现走样。
- **转交**：**P4-6（按张数记账）与 P4-7（错误码定稿）** 要知道
  「**一次请求最多可能烧同一个号 3 次额度**」⇒ 记账口径要按**尝试**算，不只是按**张数**算。
- **状态**：todo（把「Transient 类失败**不换号**」写进方案 §二 **L5** 的论证（L5 说「换号是天然的」不完整：5xx / 网络错 / 未知错误只让账号回到 `fresh`，池里只有一个号时 3 次尝试全打在同一个号上）——**为什么可以留**：本卡实现**完全符合 brief**（L10 已明文允许复用号）⇒ 这是**需求书论证不完整**、不是实现走样 ⇒ 已转交 **P4-6**（记账口径按尝试算）与 **P4-7**，合入后处理）

---

## M451 · 【观察】ctx 取消后**子请求之间不查 ctx** ⇒ 断连的客户端最多白领 n-1 个号

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 任务评审的 **O-2**）
- **事实**：`generateAll`（`images.go:58-69`）在子请求之间**没有** ctx 检查；
  ctx 只在 `generateWithRetry` 里、且**只在 `attempt > 1` 时**查（`images.go:84-92`）。
- **推论**：客户端断连后，剩下的每个子请求仍会各取一次号、发起一次（会因 ctx 已取消而立刻失败的）生图，然后归还。
- **评审实测**：`n=2`、第 1 次调用后取消 ctx ⇒ **取号 2 次 / 生图 2 次 / 归还 2 次**，终态 502 `upstream_error`。
- **不判为缺陷**：这是 brief 补充说明第 7 条③「ctx 只在重试前检查」的**直接推论**，**符合规格**。
  代价只是「断连后多领几次号」（每次都快速失败并归还，**不烧上游额度**）。
- **转交**：**P4-3（限流）** —— 断连流量对号池的额外扰动，限流口径要把它算进去。
- **状态**：todo（把「ctx 取消后子请求之间不查 ctx ⇒ 断连的客户端最多白领 n-1 个号」写进方案口径 ——**为什么可以留**：这是 brief 补充说明第 7 条③「ctx 只在重试前检查」的**直接推论**、**符合规格**；代价只是断连后多领几次号（每次都快速失败并归还，**不烧上游额度**）⇒ 已转交 **P4-3**（限流口径），合入后处理）

---

## M452 · 【转交】「真 sqlite 池 × 多号」的组合路径**没有用例覆盖**

- **来源卡**：[P4-2](tasks/P4-2.md)（Task 1 任务评审的 **U-4**，协调方逐条解完 5 条「无法从 diff 判定」时的落点）
- **评审的原文**：本卡全部用例都是假件 / 假客户端（**符合 brief**）；
  「真池 × 真上游」的组合路径只有 P4-1 留下的 T2.15 一条，且它在上游 401 后就断了 ——
  **没有覆盖「真池里有多号 + 上游成功」的组合**。
- **协调方逐条解「无法从 diff 判定」的结论**（评审者要求的、由协调方负责解）：
  | 项 | 裁定 |
  |---|---|
  | U-1 全量 build/vet/test 全绿 | **已解** —— 协调方**自己跑过**：22 个包全绿（剥掉 `OPENAI_*`） |
  | U-2 P4-1 护栏用例仍原样绿 | **已解** —— 协调方**自己跑过**全量套件（绿）+ 三条护栏在 diff 里**零 hunk** |
  | U-3 `internal/pool` / `internal/imgapi` 行为一致 | **已解** —— 本卡**根本没碰这两个包**（`dfad4e0` 只含 6 个 `internal/gateway` 文件）⇒ 行为按构造不变 |
  | U-4 真池 × 真上游 | **不在本卡范围** —— 真上游验收归 **P2-7**；「真池多号 × 假上游」的缺口**转交 P4-6 / P4-7**（见本条） |
  | U-5 `n=10` 真实额度影响 | **已解** —— 已由 [M443](deferred-minors.md) 第 2 条升级为 **P4-3 / P4-6 的硬前置** |
- **转交**：**P4-6 / P4-7** —— 建议补一条「**真 sqlite 池（多号）× 假上游**」的用例，
  证明「一次请求的多张图**可以来自不同的号**」在**真池**上也成立（本卡只用假池证过）。
- **状态**：todo（补一条「**真 sqlite 池（多号）× 假上游**」的用例，证明「一次请求的多张图可以来自不同的号」在真池上也成立 ——**为什么可以留**：本卡全部用例都是假件 / 假客户端（**符合 brief**），真上游验收归 **P2-7** ⇒ 缺口已**转交 P4-6 / P4-7**，合入后处理）
---

## M453 · 【已裁定】P43-M3 的**红因**与方案 §六 的预测不同（实施者的顾虑 1）

- **来源卡**：[P4-3](tasks/P4-3.md)（Task 1 实施者的顾虑 1；协调方独立复跑后裁定）
- **实施者的顾虑**：§六 预测 P43-M3（把「先看后扣」改成「先扣后看」）红在白盒断言
  「`b` 的桶令牌 = 9 而不是 10」，实跑红在更早的「第一个调用应该放行」；
  实施者**没有改断言去迁就**，如实上报 `DONE_WITH_CONCERNS`。
- **协调方独立复跑（对真实提交 `3739e5b`，仓库外 pristine 副本 + md5）的结论**：
  **主钉用例 T43.5 确实在红**，红是**断言失败**（不是编译失败、不是 panic）
  ⇒ **硬约束 #13 满足**。
- **裁定**：**实现不动、断言不动**；方案 §六 的「红因」描述按实跑**订正**（协调方订正 4），
  方案 / 卡片内联 / brief 三处同步改写并程序校验逐字一致。
  ⇒ 「机器可核的那一半」（主钉用例在红 + 红是断言失败）**成立**；
  「红在哪一条断言」是**预测**而非**要求**，以实跑为准 —— 与 **M319 / M442** 同款裁定。
- **状态**：accepted（P43-M3 的**红因**与方案 §六 的预测不同（实跑红在更早的「第一个调用应该放行」）——**为什么现在不用改**：协调方独立复跑（真实提交 `3739e5b`、仓库外 pristine 副本）确认**主钉用例 T43.5 确实在红**且红是**断言失败**（不是编译失败、不是 panic）⇒ 硬约束 #13 满足；方案 §六 的「红因」描述已按实跑订正（方案 / 卡片内联 / brief 三处同步、逐字一致已校验）⇒ **实现不动、断言不动**）

---

## M454 · 【观察】实施者把 Step 6 的「红」挪到了 Step 7 ①② 之后（执行顺序微调）

- **来源卡**：[P4-3](tasks/P4-3.md)（实施者的顾虑 2）
- **事实**：方案 Step 6 要求「写完 T43.9~T43.15 后跑测试确认红」，期望红在**断言失败**；
  但 `ServerOptions.Limiter` 字段属 Step 7 的接线 ⇒ 自然顺序下这一步的红是**编译失败**
  （字段还不存在）。实施者**先落 Step 7 的 ①②**（字段 + `NewServer`）再跑 Step 6 ⇒
  红在 **5 条断言失败**（T43.11 仍绿，正确），再落 ③ 转绿；最终代码与 §三·3.2 **逐字一致**。
- **裁定**：**合规** —— 硬约束 #13 的本意就是「红必须是断言失败」；把红做成断言失败正合此意，
  且最终实现与方案一致 ⇒ 无需改动。
- **状态**：accepted（实施者把 Step 6 的「红」挪到了 Step 7 ①② 之后（执行顺序微调）——**为什么现在不用改**：硬约束 #13 的本意就是「红必须是断言失败」，把红做成断言失败正合此意，且最终代码与 §三·3.2 **逐字一致** ⇒ **合规**，无需改动）

---

## M455 · 【观察】per-key 桶在**被拒时也刷新 `lastUsed`** ⇒ 持续超限的调用方不会被闲置回收

- **来源卡**：[P4-3](tasks/P4-3.md)（实施者的顾虑 3）
- **事实**：`Allow` 里 `kb.lastUsed = now` 在**检查之前**执行 ⇒ 哪怕这次请求被拒，
  桶的 `lastUsed` 也会被刷新 ⇒ 一个**持续超限**的调用方（哪怕只是偶尔打一次）
  **永远等不到「闲置超时」那条回收路** ⇒ 只能靠「超过 `MaxBuckets` 时回收最老的一个」兜底。
- **影响**：**内存仍然有上界**（`MaxBuckets` 默认 4096 + 回收最老）⇒ **不构成内存风险**；
  只是「闲置回收」这条路对「被拒但仍活跃」的调用方无效。
- **裁定**：**不判为缺陷** —— L9「桶的个数要有上界」由 `MaxBuckets` 保证，成立 ⇒
  记账留待 **P5-2（多节点 / 配置下发）** 与**最终整体评审**时再决定要不要把 `lastUsed`
  的刷新挪到检查之后。
- **状态**：todo（把 per-key 桶的 `lastUsed` 刷新挪到检查之后（现在**被拒时也刷新** ⇒ 持续超限但仍活跃的调用方永远等不到「闲置超时」回收）——**为什么可以留**：**内存仍然有上界**（`MaxBuckets` 默认 4096 + 回收最老）⇒ **L9「桶的个数要有上界」成立**；只是「闲置回收」这条路对「被拒但仍活跃」的调用方无效 ⇒ 已记给 P5-2 与最终整体评审，合入后处理）

---

## M456 · 【观察】`Retry-After` 只按 per-key 层的等待时间算 ⇒ 两层速率不同时可能偏保守/偏乐观

- **来源卡**：[P4-3](tasks/P4-3.md)（实施者的顾虑 3）
- **事实**：`writeRateLimited` 的 `retryAfter` 来自 `waitFor(kb, cost, l.cfg.PerKeyRate)`（per-key 层）；
  若**全局层**才是更紧的那一道（global 速率更低），返回的 `Retry-After` 会**偏小**
  （客户端提前重试仍被拒），反之偏大。
- **裁定**：**不判为缺陷** —— `Retry-After` 本来就是**提示**，客户端重试仍以服务端判定为准 ⇒
  记账留待 **P4-7（对外错误码定稿）** 一并看要不要改成「取两层里更长的那个」。
- **状态**：todo（`writeRateLimited` 的 `Retry-After` 改成取两层里**更长的**那个（现在只按 per-key 层算）——**为什么可以留**：`Retry-After` 本来就是**提示**，客户端重试仍以服务端判定为准 ⇒ 已转交 **P4-7**（对外错误码定稿），合入后处理）

---

## M457 · 【已修复】**Critical C-1**：新桶被闲置扫描误删 ⇒ **per-key 限流被绕过**

- **来源卡**：[P4-3](tasks/P4-3.md)（Task 1 任务评审的 **C-1**；协调方独立复现确认属实）
- **事实**：`Allow` 里新建的桶 `&bucket{tokens: …, last: now}` 的 **`lastUsed` 是零值**，
  而它**紧接着**就被 `evictIfNeeded` 扫到 ⇒ 闲置扫描按「`now.Sub(零值)` ⇒ 闲置了几十年」把它**删掉**
  ⇒ 这个 key 的**下一次请求又建一个新桶（满桶）** ⇒ **per-key 限流对桶数达到上界后的新 key 完全失效**
  （global 层仍兜底 ⇒ 号池不被打空，但 per-key 公平性作废）。
  ⇒ 「回收最老的那一个」那个分支因此是**死代码**。
- **协调方的独立复现**（仓库外副本 + 探针打真实代码）：桶数=1 且新 key 的桶**不在 map 里**；
  同一个 key 第二次 `Allow(cost=10)` **竟然放行** ⇒ 复现成立。
- **根因**：**在本卡方案的参考实现里**（§三·3.1）⇒ 实施者是照抄的，**不是走样**。
- **处置**：**先订正方案**（§三·3.1 给 `evictIfNeeded` 加 **protect** 参数 = 正在服务的 key，
  闲置扫描与回收最老两处都跳过它；§5.4 补 **T43.16**；§六 补 **P43-M10 / P43-M12** 两条变异），
  卡片内联与 brief 同步改写并程序校验逐字一致 ⇒ **再派修复轮 1**（resume 原实施者）。
- **状态**：fixed（**P4-3 修复轮 1** 已修：方案 §三·3.1 给 `evictIfNeeded` 加 **protect** 参数（正在服务的 key 跳过闲置扫描与「回收最老」两处），并补用例 **T43.16** 与变异 **P43-M10 / P43-M12** ⇒ Critical 不进账本 deferred）

---

## M458 · 【已修复】**Important I-1**：两层同时不足时 `Retry-After` 只按 per-key 层算 ⇒ 偏乐观

- **来源卡**：[P4-3](tasks/P4-3.md)（Task 1 任务评审的 **I-1**；协调方独立复现确认属实）
- **事实**：`Allow` 的拒绝分支先判 per-key 层、**直接 return** ⇒ **global 层根本没被算**。
  当**两层同时不足**时，返回的 `Retry-After` 是 per-key 层的等待时长；
  若 global 速率更慢 ⇒ **客户端按提示等完回来还是被拒**。
- **协调方的独立复现**（仓库外副本 + 探针）：两层都耗尽时实测 `Retry-After = 1s`，
  而 global 速率 0.1 ⇒ 真要等 **10s** ⇒ 复现成立。
- **处置**：**先订正方案**（§三·3.1 的拒绝分支改成**两层都算等待时长、取长的那个**；
  §5.4 补 **T43.17**；§六 补 **P43-M11**）⇒ **再派修复轮 1**。
- **状态**：fixed（**P4-3 修复轮 1** 已修：方案 §三·3.1 的拒绝分支改成**两层都算等待时长、取长的那个**，并补用例 **T43.17** 与变异 **P43-M11** ⇒ Important 不进账本 deferred）

---

## M459 · 【观察】`lastUsed` 相同时，「回收最老的那一个」的**回收对象是任意的**

- **来源卡**：[P4-3](tasks/P4-3.md)（Task 1 任务评审的 **m-2**）
- **事实**：回收规则用 `b.lastUsed.Before(oldest)`（严格早）⇒ **时间相同**时保留**先遍历到的**那个 ⇒
  Go 的 map 遍历顺序随机 ⇒ 回收对象**不确定**。
- **裁定**：**不判为缺陷** —— 只影响「谁先被回收」，不影响上界与限流语义；
  修复轮 1 引入 `protect` 后，**正在服务的 key 不会再被回收** ⇒ 这条残余影响更小。
  留待**最终整体评审**时决定要不要加一个确定性的 tie-break。
- **状态**：todo（给「回收最老的那一个」加一个确定性的 tie-break（`lastUsed` 相同时回收对象任意，因 Go 的 map 遍历顺序随机）——**为什么可以留**：只影响「谁先被回收」，**不影响上界与限流语义**；且修复轮 1 的 `protect` 已让「正在服务的 key 不会再被回收」⇒ 残余影响更小，合入后处理）

---

## M460 · 【观察】`SetConfig` 是**整份覆盖**，没提到的字段被静默重置

- **来源卡**：[P4-3](tasks/P4-3.md)（Task 1 任务评审的 **m-4**）
- **事实**：`SetConfig(cfg)` 直接把整份配置换掉 ⇒ 调用方**只改一个字段**时，其余字段回到
  `withDefaults()` 的默认值（而不是保持原值）。
- **裁定**：**符合方案 L10 的既定取舍**（热改是给配置下发用的，调用方按整份传）⇒ 不判为缺陷；
  **转交 P5-2（配置下发）** —— 下发逻辑必须**传整份**，否则会把别的字段悄悄重置。
- **状态**：todo（在 **P5-2（配置下发）** 里写明「`SetConfig` 是**整份覆盖**，必须传整份，否则没提到的字段会被静默重置成 `withDefaults()` 的默认值」——**为什么现在不用改**：这是**方案 L10 的既定取舍**（热改是给配置下发用的）⇒ 不判为缺陷，只需把义务记在 P5-2）

---

## M461 · 【观察】`validate()` 不校验**速率**，靠 `withDefaults()` 静默替换

- **来源卡**：[P4-3](tasks/P4-3.md)（Task 1 任务评审的 **m-5**）
- **事实**：`validate()` 只校验两个 **burst**（必须 `>= MaxImages`）；**速率**为 0 或负数时
  由 `withDefaults()` 静默替换成默认值（`PerKeyRate=1.0` / `GlobalRate=5.0`）⇒
  配置方以为「不限流」，实际是「每秒 1 个令牌」。
- **裁定**：**不判为缺陷**（零值即可用是本包的约定：L6 的机制与措辞已不同 —— L6 讲的是
  **容量**必须 `>= MaxImages`，速率没有这条硬性要求）⇒ **转交 P5-2（配置下发）**：
  下发时要能区分「不限流」与「速率 0」，否则会静默变成 1.0/秒。
- **状态**：todo（在 **P5-2（配置下发）** 里能区分「不限流」与「速率 0」（`validate()` 只校验 burst，速率为 0/负数时被 `withDefaults()` 静默替换成 1.0/5.0）——**为什么现在不用改**：**不判为缺陷**（零值即可用是本包约定；L6 只对**容量**有硬性要求，速率没有）⇒ 已转交 P5-2）

---

## M462 · 【已补】实施报告里的 `REPORT_COMMIT_SHA_PLACEHOLDER` 占位未替换

- **来源卡**：[P4-3](tasks/P4-3.md)（Task 1 任务评审的 **m-6**）
- **事实**：`docs/orchestration/reports/P4-3-task1-report.md` 里留着占位串，没有填真实 SHA。
- **协调方的复核**：报告里那一处是**故意**留的**自指占位**（提交信息里写不进自己的 SHA），
  实施者**写明了查法**（`git log --oneline -1 -- docs/orchestration/reports/P4-3-task1-report.md`）⇒
  **不是缺陷**，评审者的 m-6 属误报。⇒ **协调方把真实 SHA 补进本条**：
  首轮报告提交 `7a22fdc`、修复轮 1 报告提交 `e25c04c`。
- **状态**：accepted（实施报告里的 `REPORT_COMMIT_SHA_PLACEHOLDER` 占位未替换 ——**为什么现在不用改**：协调方复核确认那是**故意**留的**自指占位**（提交信息里写不进自己的 SHA），实施者已写明查法 ⇒ 评审者的 m-6 属**误报**；真实 SHA（首轮报告 `7a22fdc`、修复轮 1 报告 `e25c04c`）已补在本条）

---

## M463 · 【观察】C-1 修好后，被回收的永远是「除 protect 外最老」的桶 ⇒ 持续在用的旧 key 也会被回收

- **来源卡**：[P4-3](tasks/P4-3.md)（修复轮 1 实施者的顾虑 3）
- **事实**：回收规则是「先回收闲置超时的，再回收**最老**的那个」；`protect` 只保护**正在服务**的那个 key ⇒
  一个**持续在用**（但 lastUsed 较早）的旧 key，在新 key 到来、桶数超上界时**可能被回收** ⇒
  它下次请求会**重建一个满桶** ⇒ 对该 key 而言等于**额度重置了一次**。
- **影响**：**内存上界仍然成立**（`MaxBuckets` + 回收）⇒ 不构成资源风险；
  只是「额度重置」这个副作用对**被回收的持续使用者**同样存在（不只对被拒的调用方）。
- **裁定**：**不判为缺陷** —— L9「桶的个数要有上界」的既定取舍就是「超上界就回收最老的」；
  回收一个 key 与回收一个闲置 key 的区别只在**公平性**，不在正确性 ⇒
  记账留待**最终整体评审**时裁定要不要改成「优先回收闲置桶、再回收最老」。
- **状态**：todo（回收规则改成「优先回收闲置桶、再回收最老」（持续在用但 `lastUsed` 较早的旧 key 会被回收 ⇒ 下次请求重建满桶、等于额度重置一次）——**为什么可以留**：**内存上界仍然成立**（`MaxBuckets` + 回收）⇒ **L9 的既定取舍**就是「超上界就回收最老的」；回收谁只在**公平性**、不在正确性 ⇒ 合入后处理）

---

## M464 · 【订正】实施报告里 M2 / M8 的「连带红」条数写错了（13 条 ⇒ 实测 3 条 / 10 条）

- **来源卡**：[P4-3](tasks/P4-3.md)（范围化复评的 **Minor 2**）
- **事实**：实施报告的 R-3 表里，P43-M2 / P43-M8 的「连带红」各写 **13 条**；
  复评者按 §六 原文复跑，实测是 **3 条 / 10 条** ⇒ **报告那一列数字复现不出来**。
- **裁定**：**不影响判定** —— 两种写法下**主钉用例**（T43.4 / T43.1）**都在红**，
  而 §六 表尾早已写明要核对的是「**主钉用例在红**」而不是「只有主钉在红」。
  ⇒ **不进修复循环**；账本留痕，供最终整体评审时知道实施报告这一列不可直接引用。
- **状态**：accepted（实施报告 R-3 表里 P43-M2 / P43-M8 的「连带红」条数写错（13 条 ⇒ 实测 3 条 / 10 条）——**为什么现在不用改**：**不影响判定**（两种写法下**主钉用例** T43.4 / T43.1 都在红，§六 表尾早已写明要核对的是「主钉用例在红」而不是「只有主钉在红」）⇒ 不进修复循环，账本留痕）

---

## M465 · 【观察】T43.16 的**白盒断言先于语义断言触发** ⇒ 语义断言单独看未被证明有鉴别力

- **来源卡**：[P4-3](tasks/P4-3.md)（范围化复评的 **Minor 3**）
- **事实**：`TestLimiterNewBucketSurvivesEviction` 里先断言「`b` 的桶还在 map 里」（白盒），
  再断言「同一个 key 的第二次同尺寸请求被拒」（语义）⇒ 变异 P43-M10 / M43-M12 都死在**白盒**那条上
  ⇒ **语义断言单独看有没有鉴别力，没被证明**。
- **裁定**：**不判为缺陷** —— 白盒断言**本身就是在钉「桶不许被回收」这件事**（正是 C-1 的症状），
  它先触发是合理的 ⇒ **不进修复循环**；若以后要更强的鉴别力，可把语义断言**拆成独立的一条用例**。
- **状态**：accepted（T43.16 的**白盒断言先于语义断言触发** ⇒ 语义断言单独看未被证明有鉴别力 ——**为什么现在不用改**：白盒断言**本身就是在钉「桶不许被回收」这件事**（正是 C-1 的症状），先触发是合理的 ⇒ **不判为缺陷**；若以后要更强的鉴别力，可把语义断言拆成独立的一条用例）

---

## M466 · 【观察】`RemoteAddr` 为空串或 `":1234"` 时,限流的桶键是**空串** ⇒ 这类请求共用一个桶

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 1 · **修复轮 1 的范围化复评**（Minor 1）
- **事实**：复评者探针实测:`RemoteAddr=""` 或 `":1234"` ⇒ `defaultRateLimitKey` 返回**空串**。
- **裁定**：**不判为缺陷** —— 这与 **P4-3 落地前逐字同口径**（不是本轮引入），
  且「宁可过严，不可放过」的自洽取舍成立（空串 ⇒ **一个共享桶** ⇒ 只会更严，不会更松）。
- **但要记住**：**空串键不要拿去做白名单判定依据** ⇒ 已写进 **Task 2 的 brief**：
  白名单走 `clientAddr`（认不出 ⇒ fail-closed 403），**不走** `clientHost`。
- **状态**：accepted（`RemoteAddr` 为空串或 `":1234"` 时限流的桶键是**空串** ⇒ 这类请求共用一个桶 ——**为什么现在不用改**：这与 **P4-3 落地前逐字同口径**（不是本轮引入），且「宁可过严、不可放过」的自洽取舍成立（空串 ⇒ 一个共享桶 ⇒ 只会更严、不会更松）⇒ 白名单走 `clientAddr`（认不出 ⇒ fail-closed 403）的义务已写进 Task 2 的 brief）

---

## M467 · 【观察】T44.5 的函数头注释写「解析失败时退回原始串」,但退化分支对「切得开但 host 不是 IP」返回的是**不带端口的 host**

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 1 · **修复轮 1 的范围化复评**（Minor 2）
- **事实**：只有 `net.SplitHostPort` **切不开端口**时（如 `garbage`）才真返回原始串；
  「切得开但 host 不是 IP」（如 `example.com:1234`）返回的是**不带端口的 host**。
- **裁定**：**已当场订正**（`643612b`）—— 方案 §5.4 与 `internal/gateway/clientaddr_test.go`
  **同步**改成准确措辞，卡片重新逐字内联；**纯注释改动**，不改行为、不改断言。
  ⇒ 本条**已关闭**，留档以说明「注释与行为不符」这类问题在本卡的处理口径。
- **状态**：fixed（T44.5 的函数头注释与退化分支的实际返回不符 ⇒ 协调方已当场订正（`643612b`）：方案 §5.4 与 `internal/gateway/clientaddr_test.go` **同步**改成准确措辞（纯注释、不改行为、不改断言））

---

## M468 · 【观察】非 IP 条目静默变成「精确身份」条目 ⇒ 一份格式错的名单会把全站锁死且毫无提示

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 2 · 任务评审（Minor 1）
- **事实**：名单 `["ip,cidr,note"]`（CSV 表头 / 注释行）⇒ 解析成 1 条**身份**条目 ⇒ 名单**非空**
  ⇒ 「白名单为空」的告警**不触发** ⇒ 所有 IP 客户端一律 403，且**没有任何日志**说明「这份名单里一个 IP 都没有」。
- **裁定**：**不判为缺陷** —— 这是 **L7 的规格继承**（P4-5 需要「精确身份」这个口子）⇒ 当前实现**按规格正确**。
- **但要记住**：**名单文件格式必须明确「无表头 / 无注释行」**
  ⇒ 挂到 **P5-2（配置下发）** 的义务上；也可以给白名单加一条
  「解析出 N 条 IP 条目 / M 条身份条目」的日志。
- **状态**：todo（给白名单加一条「解析出 N 条 IP 条目 / M 条身份条目」的日志（并在手册里明确「名单文件**无表头 / 无注释行**」）—— 名单 `["ip,cidr,note"]` 会被解析成 1 条**身份**条目 ⇒ 名单非空 ⇒「白名单为空」的告警不触发 ⇒ 所有 IP 客户端一律 403 且**毫无提示**；**为什么可以留**：这是 **L7 的规格继承**（P4-5 需要「精确身份」这个口子）⇒ 当前实现**按规格正确**；义务已挂到 **P5-2（配置下发）**）

---

## M469 · 【观察】白名单的告警日志与 `Server.Logger` 是**两条独立通道**

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 2 · 任务评审（Minor 2）
- **事实**：`WhitelistOptions.Logger` 与 `ServerOptions.Logger` 是两个字段；`NewServer` **不会**把
  `opts.Logger` 传给白名单 ⇒ 将来接线的人若忘了给 `NewWhitelist` 传 logger
  ⇒ **fail-open 的那条告警被整个吞掉**。
- **裁定**：**不判为缺陷**（本卡只交付「白名单本体 + 网关接线」，**生产接线不在本卡**）。
- **但要记住**：**接线卡必须强制「同一个 logger」** ⇒ 挂到 **P5-2（配置下发）** 的义务上。
- **状态**：todo（接线时强制「白名单与网关用**同一个 logger**」（`WhitelistOptions.Logger` 与 `ServerOptions.Logger` 是两条独立通道，`NewServer` 不会把 `opts.Logger` 传给白名单 ⇒ 漏配就会把 fail-open 告警整个吞掉）——**为什么可以留**：本卡只交付「白名单本体 + 网关接线」，**生产接线不在本卡** ⇒ 义务已挂到 **P5-2（配置下发）**）

---

## M470 · 【观察】含 `/` 的名单条目一律当网段 ⇒ P4-5 的 token id 若含 `/` 会被判非法（整份名单不生效）

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 2 · 任务评审（实施者顾虑 T2-C4）
- **事实**：`parseWhitelistEntries` 先判 `strings.Contains(item, "/")` ⇒ `tok/abc` 走 `ParsePrefix` 失败
  ⇒ 报「第 N 条不是合法网段」⇒ **整份名单不生效**（不是「这一条被忽略」）。
- **裁定**：**不判为缺陷** —— 这是 **L7 的规格**（含 `/` ⇒ 必须是合法 CIDR），当前实现**按规格正确**。
- **但要记住**：**P4-5 的 token id 禁止含 `/`**（或 P4-5 改成「先判合法 IP、再判合法网段、否则当身份」）
  ⇒ 挂到 **P4-5** 的义务上。
- **状态**：todo（明确「**P4-5 的 token id 禁止含 `/`**」（`parseWhitelistEntries` 先判 `strings.Contains(item, "/")` ⇒ `tok/abc` 走 `ParsePrefix` 失败 ⇒ **整份名单**不生效，不只是这一条被忽略）——**为什么可以留**：这是 **L7 的规格**（含 `/` ⇒ 必须是合法 CIDR）⇒ 当前实现**按规格正确**；义务已挂到 **P4-5**）

---

## M471 · 【观察】白名单的「空名单」判定用**过期快照** ⇒ **1 个请求**的 fail-open 窗口

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 2 · **修复轮 1 的范围化复评**（复评 N-2 · Minor）
- **事实**：`Allowed` 在 `RLock` 下快照 `entries` 后**放锁**，再据此判定「名单为空 ⇒ 放行一切」。
  若快照之后名单才被推成非空 ⇒ 那一个请求仍按「空名单」放行 ⇒ **1 个请求**的 fail-open 窗口。
- **裁定**：**不进修复循环** —— 这是 **L10「一次判定一次快照」**的实现口径本身带来的，
  **非本轮引入**（Task 2 原实现就有）⇒ 要消掉它得改 L10 的口径（判定与告警用**同一把锁**）
  ⇒ 属于**方案层面**的取舍，不在 P4-4 的范围内。
- **但要记住**：**M472（误报）已在本轮修掉**，剩下的只是**这 1 个请求**的窗口；
  真要闭合，需要把「判定」和「取快照」放进**同一把写锁**（代价：空名单热路径串行化，见 M472）。
- **状态**：todo（把「判定」与「取快照」放进同一把写锁，消掉那**一个请求**的 fail-open 窗口（`Allowed` 在 `RLock` 下快照后放锁，再据此判「名单为空 ⇒ 放行一切」）——**为什么可以留**：这是 **L10「一次判定一次快照」**的实现口径本身带来的、**非本轮引入**（Task 2 原实现就有）⇒ 要消掉它得改 L10 的口径（判定与告警用同一把锁），属**方案层面**的取舍，合入后处理）

---

## M472 · 【观察】空名单热路径取**写锁** ⇒ 空名单期间请求串行化

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 2 · **修复轮 1 的范围化复评**（复评 N-3 · Minor）
  / 实施者顾虑 **R1-C3**
- **事实**：名单为空时，每个请求都会走 `warnEmpty()` ⇒ 取**写锁**（`w.mu.Lock()`）
  ⇒ 空名单期间所有请求在**写锁**上串行。
- **裁定**：**不进修复循环** —— 量级可忽略（空名单期间本不该有生产流量），
  且**写锁正是本轮修复的前提**（锁内复查名单 ⇒ 不误报、不置位）。
- **但要记住**：若将来把「判定」也搬进写锁（见 M471），并发代价会**再涨一档** ⇒ 那时要重新评估。
- **状态**：todo（若将来把「判定」也搬进写锁（见 M471），重新评估空名单热路径的并发代价 —— 现在 `warnEmpty()` 每个请求都取**写锁** ⇒ 空名单期间所有请求在写锁上串行；**为什么可以留**：量级可忽略（空名单期间本不该有生产流量），且**写锁正是本轮修复的前提**（锁内复查名单 ⇒ 不误报、不置位）⇒ 合入后处理）

---

## M473 · 【观察】`netip.ParsePrefix` 拒绝带 zone 的前缀 ⇒ **整份名单**不生效

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 2 · **修复轮 1** 实施者顾虑 **R1-C-1**
- **事实**：`netip.ParsePrefix` 对 `fe80::/64%eth0` **直接报错**（"IPv6 zones cannot be present in a prefix"）
  ⇒ `parseWhitelistEntries` 报「第 N 条不是合法网段」⇒ **整份名单不生效**（不是「这一条被忽略」）。
- **裁定**：**不判为缺陷** —— 这是 **L7 的规格**（含 `/` ⇒ 必须是合法 CIDR）⇒ 当前实现**按规格正确**。
  精确 IP 条目那条路径**已经**剥了 zone（`addr.WithZone("")`）⇒ 两条路径口径不同是**Go 标准库**的行为。
- **但要记住**：**网段条目一律不许带 zone**（zone 是本地网卡名，不是身份的一部分）⇒ 挂到 **P5-2** 的义务上。
- **状态**：todo（明确「**网段条目一律不许带 zone**」（`netip.ParsePrefix` 对 `fe80::/64%eth0` 直接报错 ⇒ **整份名单**不生效）——**为什么可以留**：这是 **L7 的规格**（含 `/` ⇒ 必须是合法 CIDR）⇒ 当前实现**按规格正确**（精确 IP 条目那条路径已经剥了 zone，两条路径口径不同是 Go 标准库的行为）；义务已挂到 **P5-2**）

---

## M474 · 【观察】T44.23 + P44-M17 **钉不住**「复查必须在**写锁内**」

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 2 · **修复轮 2 的范围化复评**（Minor 1）
- **事实**：复评者实测：把 `len(w.entries) != 0` 的复查**挪到 `w.mu.Lock()` 之前**（锁外读）
  ⇒ **数据竞争 + TOCTOU 窗口复活** ⇒ 但**全部测试仍然全绿**。
  ⇒ 现有用例钉住了「**复查这个动作**」（M17 会红），**没钉住「复查在锁内」**。
- **裁定**：**不判为缺陷**（当前实现是对的：复查**确实**在写锁内）⇒ **不进修复循环**。
- **但要记住**：**变异 P44-M18「复查挪到锁外」+ 一条能钉住它的用例**（需要 `-race` 或白盒探针）
  ⇒ 本机**无 gcc** ⇒ `-race` 跑不了 ⇒ 这条用例在本机**钉不住** ⇒ 挂到**最终整支分支评审**时统一看。
- **状态**：todo（补一条能钉住「复查必须在**写锁内**」的用例（变异 **P44-M18**「复查挪到锁外」需要 `-race` 或白盒探针）——**为什么可以留**：当前实现**是对的**（复查确实在写锁内）⇒ **不判为缺陷**；本机无 gcc ⇒ `-race` 跑不了 ⇒ 挂到最终整支分支评审时统一看）

---

## M475 · 【观察】T44.23 靠**计数**间接钉住「不置位」，没有**直接**断言内部状态

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 2 · **修复轮 2 的范围化复评**（Minor 2）
- **事实**：T44.23 断言的是「日志里没有误报」+「真变空后告警计数 == 1」
  ⇒ 「**置位但没告警**」这种情形会被计数 == 1 抓出来，但**不是直接**读 `wl.emptyWarned`。
- **裁定**：**不判为缺陷** ⇒ **不进修复循环**。复评者已用**更狠的白盒探针**（直接读 `wl.emptyWarned`，2 万轮）
  单独验证过「置位」这个后果 ⇒ **行为已被外部证据钉住**。
- **但要记住**：将来若有人重写这条用例，**记得补一句直接读 `wl.emptyWarned` 的断言**。
- **状态**：todo（将来重写 T44.23 时补一句**直接**读 `wl.emptyWarned` 的断言 ——**为什么可以留**：**不判为缺陷** ⇒ 复评者已用更狠的白盒探针（直接读 `wl.emptyWarned`、2 万轮）单独验证过「置位」这个后果 ⇒ 行为已被外部证据钉住）

---

## M476 · 【风格】`warnEmpty` 有**两条 `Unlock` 路径**（分支内 + 尾部），未用 `defer`

- **来源卡**：[P4-4](tasks/P4-4.md) · Task 2 · **修复轮 2 的范围化复评**（Minor 3）
- **事实**：`warnEmpty` 里 `w.mu.Unlock()` 出现在**两处**（复查分支内提前 return 前 + 函数尾部）。
  这正是变异 **P44-M17** 会踩的坑（少配一个 `Unlock` ⇒ 编译失败 = 假红）。
- **裁定**：**不判为缺陷** —— **参考实现即如此**（方案的 §3.2 原文如此）⇒ 改它要**先改方案**。
- **但要记住**：**任何变异若整块替换这段代码**，必须**保证 `Unlock` 配对**（否则 = 假红，硬约束 #13）。
- **状态**：todo（把 `warnEmpty` 的两条 `Unlock` 路径（分支内 + 尾部）改成 `defer` ——**为什么可以留**：**参考实现即如此**（方案 §3.2 原文如此）⇒ 改它要**先改方案**；且任何整块替换这段代码的变异必须保证 `Unlock` 配对（否则 = 假红，硬约束 #13））

---

## M477 · `SQLiteStore.now` / `Option` / `WithClock` 是**死代码**（空操作却写着能用）

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-4）
- **事实**：`SQLiteStore.now` 字段**被赋值但从来没被读过** ⇒ 导出的 `WithClock` 是**空操作**，
  注释却写着「供测试确定性地控制吊销时刻」⇒ 容易被误读成「它能控制吊销时刻」。
- **裁定**：**已修** —— 吊销时刻是**调用方传进来的**（`Store.Revoke(ctx, id, at)`），
  存储层**不拥有时钟** ⇒ 这套 API 本来就是死的 ⇒ **删掉**（`now` 字段 / `Option` / `WithClock`），
  `OpenSQLite(dsn, opts...)` 改成 `OpenSQLite(dsn)`。
- **先改方案再改代码**（P4-3 / P4-4 的先例）：已写入方案 L23 / §八「修复轮 1」。
- **状态**：fixed（`SQLiteStore.now` / `Option` / `WithClock` 是**死代码**（`WithClock` 是空操作却写着能控制吊销时刻）⇒ **P4-5 修复轮 1** 已删掉（`now` 字段 / `Option` / `WithClock`），`OpenSQLite(dsn, opts...)` 改成 `OpenSQLite(dsn)`）

---

## M478 · 内存实现保留纳秒、SQLite 截断到秒 ⇒ **两个实现不等价**

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-5）
- **事实**：`memory.go` 的 `t.RevokedAt = at` 保留纳秒；`sqlite.go` 的 `at.Unix()` 截断到秒。
  共享用例测不出来，是因为测试时钟 `fixedNow` **恰好是整秒** ⇒ 纳秒差异被掩盖。
- **为什么重要**：测试替身比真实实现**宽** ⇒ 「内存里过、SQLite 里不过」的那类 bug 会被放过。
- **裁定**：**已修** —— 时间口径统一为 **UTC 整秒**（方案 L24）：服务层与两个存储实现都在**写入前**归一。
- **状态**：fixed（内存实现保留纳秒、SQLite 截断到秒 ⇒ 两个实现不等价 ⇒ **P4-5 修复轮 1** 已把时间口径统一为 **UTC 整秒**（方案 L24：服务层与两个存储实现都在**写入前**归一））

---

## M479 · `Service.Create` 返回的 `Token` 与**持久化后读回的**不相等

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-6）
- **事实**：探针实测（时钟 = 带纳秒的非 UTC 时刻）：`Create` 返回 `2026-12-03 10:30:45.123456789 +0800`，
  `List` 读回 `2026-12-03 02:30:45 +0000 UTC` ⇒ `Equal()` 为 **false**。
- **裁定**：**已修** —— 与 M478 同一个根因（时间口径）⇒ 归一到 UTC 整秒后两者**完全相等**。
- **状态**：fixed（`Service.Create` 返回的 `Token` 与持久化后读回的不相等 ⇒ 与 **M478** 同一个根因（时间口径）⇒ 归一到 UTC 整秒后两者**完全相等**）

---

## M480 · T45.5 的「字段含明文」检查对 `SecretHash` **近乎恒真**

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-7）
- **事实**：`SecretHash` 是 64 位十六进制、`secret` 是 43 位 base64url
  ⇒ 43 位 base64url 出现在 64 位 hex 里的概率约为 0 ⇒ 这一项几乎不可能失败。
- **裁定**：**已修** —— 用例改成：`SecretHash` 一栏**单独**查「必须是合法哈希（`isSecretHash`）且 != 明文」，
  「含明文」这一列只留 `ID` / `Name`（M12 变异正是靠 `Name` 红的）。
- **状态**：fixed（T45.5 的「字段含明文」检查对 `SecretHash` **近乎恒真** ⇒ **P4-5 修复轮 1** 已把 `SecretHash` 一栏**单独**查「必须是合法哈希（`isSecretHash`）且 != 明文」，「含明文」那一列只留 `ID` / `Name`）

---

## M481 · `MemoryStore` 缺**编译期接口断言**

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-8）
- **事实**：`sqlite.go` 有 `var _ Store = (*SQLiteStore)(nil)`，`memory.go` 没有 ⇒ 两个实现的保障不对称。
- **裁定**：**已修** —— 补一行 `var _ Store = (*MemoryStore)(nil)`。
- **状态**：fixed（`MemoryStore` 缺**编译期接口断言** ⇒ **P4-5 修复轮 1** 已补 `var _ Store = (*MemoryStore)(nil)`，与 `sqlite.go` 对称）

---

## M482 · 内存实现**完全忽略 `ctx`**（取消不生效），与 SQLite 不一致

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-9）
- **事实**：`memory.go` 的四个方法都把 `ctx` 晾着；`sqlite.go` 用 `ExecContext` / `QueryContext`
  ⇒ ctx 取消后 SQLite 返回 `context.Canceled`，内存侧照常成功。
- **为什么重要**：「同一套用例跑两个实现」在**取消语义**上不等价（当前无用例涉及）。
- **建议**：要么内存实现也检查 `ctx.Err()`，要么在 `Store` 契约里写明「实现可以忽略 ctx」。
- **状态**：todo（要么让内存实现也检查 `ctx.Err()`，要么在 `Store` 契约里写明「实现可以忽略 ctx」——**为什么可以留**：两个实现在**取消语义**上不一致，但当前**无用例涉及**、内存实现只作测试替身 ⇒ 属契约留白，合入后处理）

---

## M483 · `OpenSQLite(":memory:")` 的正确性**依赖 `SetMaxOpenConns(1)`**，注释没点明

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-10）
- **事实**：SQLite 的 `:memory:` 是**每连接一个独立库**；连接数不压到 1，
  同一进程会连到好几个互不相干的空库 ⇒ 测试会**诡异地**看见空库。
- **裁定**：**已修** —— 在 `SetMaxOpenConns(1)` 旁补了注释点明这条。
- **状态**：fixed（`OpenSQLite(":memory:")` 的正确性**依赖 `SetMaxOpenConns(1)`**，注释没点明 ⇒ **P4-5 修复轮 1** 已在 `SetMaxOpenConns(1)` 旁补了注释）

---

## M484 · `DefaultDSN` 用**相对路径**，会在当前工作目录落库文件

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-11）
- **事实**：`OpenSQLite("")` 会在**进程当前工作目录**创建 `tokens.db`（含哈希）。
  运维若随手调用，容易在意外目录留下凭据库文件。
- **建议**：注释里点明「相对路径 ⇒ 落在当前工作目录」，或让默认路径挂在配置项上。
- **状态**：todo（在 `DefaultDSN` 旁点明「相对路径 ⇒ 落在**进程当前工作目录**」（`OpenSQLite("")` 会在当前目录创建含哈希的 `tokens.db`），或让默认路径挂在配置项上 ——**为什么可以留**：默认路径本身是既有契约，改它要动 `internal/token` 的导出面 ⇒ 属文案/配置面打磨，合入后处理）

---

## M485 · `Token` 结构带 `SecretHash` ⇒ `%+v` 打印整个 `Token` 会带出哈希

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-12）
- **事实**：约束明写「日志里也不记 secret 与哈希」，但 `log.Printf("%+v", tok)` 会把哈希写进日志。
- **裁定**：**部分已修** —— `Token.SecretHash` 的字段注释已补「⚠️ 不要整体打印 `Token`」，
  并已写进方案 §七 的义务（P4-6 / P5-2 落地时执行）。
- **仍然要记住**：**下游代码不要整体打印 `token.Token`**。
- **状态**：todo（下游代码**不要整体打印** `token.Token`（`Token.SecretHash` 会被 `%+v` 带出哈希）——**为什么可以留**：`Token.SecretHash` 的字段注释已补「⚠️ 不要整体打印 `Token`」，义务也已写进方案 §七（P4-6 / P5-2 落地时执行）⇒ 这是**义务提醒**、不是待修缺陷）

---

## M486 · 实施报告的**顾虑条数自述不准**（3 条 vs 实际 5 条）

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审（Minor B-13）
- **事实**：`docs/orchestration/reports/P4-5-task1-report.md` 自述「有 3 条顾虑」，
  实际列了 C1~C5 共 5 条 ⇒ **内容如实登记，只是计数写错**。
- **裁定**：**不判为缺陷**（报告类文字，不影响代码）—— 但提醒：**实施者写报告时要把条数点清**。
- **状态**：accepted（实施报告的**顾虑条数自述不准**（写 3 条、实际列了 C1~C5 共 5 条）——**为什么现在不用改**：属**报告类文字**，内容已如实登记、只是计数写错 ⇒ 不影响代码）

---

## M487 · `go test -race` **在这台机器上跑不了**（没有 gcc ⇒ race 需要 cgo）

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · 任务评审的 ⚠️ 项（C-4）
- **事实**：本机**没有 C 工具链**（与 P4-4 的 M474 同一个原因）⇒ `go test -race` 不可用。
  `MemoryStore` 是并发数据结构（写锁/读锁），**没有** race detector 复验过。
- **为什么重要**：并发结论目前只到「锁用对了 + 并发跑无异常」这一层。
- **建议**：在有 gcc 的机器（或 CI）上补跑一次 `go test -race ./internal/token/ -count=1`。
- **状态**：todo（本机没有 C 工具链（与 P4-4 的 M474 同一个原因）⇒ `go test -race` 不可用；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M488 · `isSecretHash` 是**包内私有** ⇒ P5-1 的 Postgres 实现可能没法复用

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 1 的实施顾虑 C4**
- **事实**：存储层的哈希格式校验靠包内私有函数 `isSecretHash`（L22）。
  它只服务于 `internal/token` 包内的两个存储实现。
- **为什么记一笔**：**P5-1（共享存储）** 要在**别的包**里写 Postgres 实现 ——
  如果那边也要守「存储层拒收非哈希」这条，就得**复制**这个校验，或者把它**导出**。
- **建议**：P5-1 拍板时二选一 —— ① 导出 `token.IsSecretHash(s string) bool`；
  ② 或在 `Store` 接口的文档里写明「实现必须自己校验哈希格式」，由各实现自理。
- **状态**：todo（存储层的哈希格式校验靠包内私有函数 `isSecretHash`（L22）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M489 · T45.27 里的 `if live.Revoked()` 是**恒真断言**

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 1 的范围化复评 B-3**
- **文件:行号**：`internal/token/token_test.go:250-252`
- **事实**：`live` 是 `svc.Create` 返回的**本地副本**（值传递），存储层**不会**改它 ⇒
  无论存储层把零值时刻写成了什么，`live.Revoked()` **恒为 false** ⇒ 这条断言永远通过。
- **注意**：「不许假成功」那条**有**钉住力（实测删掉零值守卫后红在 `errors.Is(err, ErrInvalidTime)`）；
  「令牌没被失效」那半句（`svc.Resolve` 返回 `ErrRevoked`）**也是真断言** ⇒ 恒真的只是**多出来的那一句**。
- **建议**：把 `live.Revoked()` 换成「**从存储里读回来**再判」——
  `back, _ := store.GetByHash(ctx, live.SecretHash); if back.Revoked() { ... }`。
- **状态**：todo（`live` 是 `svc.Create` 返回的本地副本（值传递）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M490 · `isSecretHash` 的**字符集 / 小写**判定没有任何用例钉住

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 1 的范围化复评 B-4**
- **文件:行号**：`internal/token/token.go:146-158`（`isSecretHash`）、`internal/token/token_test.go:222-235`（T45.26）
- **事实（反向变异，实测）**：把字符集循环改成空转（**只剩长度判定**）⇒ **绿**；
  把字符集从 `"0123456789abcdef"` 放宽成 `"0123456789abcdefABCDEF"`（**允许大写**）⇒ **绿**。
- **原因**：T45.26 的样本 `"THIS-IS-PLAINTEXT-NOT-A-HASH"` 只有 28 个字符 ⇒ 被**长度**挡住，
  **字符集那一半从未被触发过**。而契约（L22）写的是「64 位**小写** hex」⇒ 两个限定词都没有用例。
- **当前行为是对的**（确实拒收大写与非 hex 字符）⇒ 属**测试缺口**。
- **建议**：T45.26 里补两条样本 —— ① 64 位**大写** hex；② 64 位**含非 hex 字符**（如 64 个 `g`）
  ⇒ 两者都必须是 `ErrInvalidSecretHash` 且**没落库**。
- **状态**：todo（`isSecretHash` 的**字符集 / 小写**判定没有任何用例钉住（反向变异实测：字符集循环改成空转、把大写也放行 ⇒ 都绿）——**为什么可以留**：**当前行为是对的**（确实拒收大写与非 hex 字符）⇒ 属**测试缺口**，补两条样本（64 位大写 hex / 64 位非 hex 字符）即可 ⇒ 合入后补）

---

## M491 · `normalizeTime` 的**零值守卫不可观测**，注释把因果说得比实际重

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 1 的范围化复评 B-5**
- **文件:行号**：`internal/token/token.go:160-175`（`normalizeTime`）
- **事实**：零值 `time.Time{}` 截断到秒后**仍然是**零值 ⇒ `if t.IsZero() { return t }` 对结果**无影响**
  ⇒ 反向变异（删掉它）⇒ **测试全绿**。
- **问题在注释**：注释写「归一后若变成别的值，吊销的零值守卫就失效了」—— 这个因果**不成立**：
  真正保证零值被拒的是 `Revoke` 里的 `at.IsZero()` 守卫，与 `normalizeTime` 无关。
- **影响**：无行为影响；但会误导后来者以为「零值守卫依赖这个分支」，进而在重构时不敢动它 / 误以为可以简化它。
- **建议**：把注释改成实话（「保留原样，免得零值被写成别的时刻；这是防御性写法」）。
- **状态**：todo（零值 `time.Time{}` 截断到秒后仍然是零值 ⇒ `if t.IsZero() { return t }` 对结果无影响；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M492 · `ErrDuplicate` 的**错误身份**在两个实现之间不一致（`==` 与文本）

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 1 的范围化复评 B-6**
- **文件:行号**：`internal/token/memory.go:45`、`:48`（**裸** sentinel）vs `internal/token/sqlite.go:95`
  （`fmt.Errorf("%w: %w", ErrDuplicate, err)`）
- **事实**：`errors.Is` 两边**都**成立 ✓（契约也明写「调用方只用 `errors.Is` 判」），
  但 **`==` 比较**和**按文本匹配**在换实现时**静默失效**。
- **协调方裁定（本轮）**：**保留现状**（SQLite 侧带驱动原文有价值：能看出撞的是 id 还是 secret_hash），
  但要在 `Store.Create` 的**契约注释**里补一句「**必须用 `errors.Is` 判，别用 `==`、也别比错误文本**」。
  ⚠️ 该注释要动 `internal/token/token.go` ⇒ 与「修复轮 2 只动测试」冲突 ⇒ **不在本轮做**，
  留给 **P5-1 拍板 `Store` 契约**时一起改。
- **状态**：todo（`errors.Is` 两边都成立 ✓（契约也明写「调用方只用 `errors.Is` 判」）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M493 · SQLite 的 `created_at` 列在 `CreatedAt` 为零值时会写入 `-62135596800`

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 1 的范围化复评 B-7**
- **文件:行号**：`internal/token/sqlite.go:90`（`t.CreatedAt.Unix()`）
- **事实**：`time.Time{}.Unix()` = `-62135596800`（公元 1 年）⇒ 该列里躺着一个「负的 UNIX 时间戳」；
  内存实现直接存零值 `time.Time`。
- **实测不构成实现差异**：两边**读回完全一致**，`IsZero()` 都为 true，`Revoked()` 不受影响 ⇒ **无功能影响**。
- **根因**：`Store` 的契约**只**对 `Revoke` 的 `at` 提了零值要求，`Create` 的 `CreatedAt` **没提** ⇒ 属**契约留白**。
- **建议**：二选一 —— ① `Store.Create` 也拒收零值 `CreatedAt`（`ErrInvalidTime`，与 `Revoke` 同口径）；
  ② 或在 `nullableTime` 旁加一句注释点明「零值 `CreatedAt` 会写成 -62135596800」。
- **状态**：todo（`time.Time{}.Unix()` = `-62135596800`（公元 1 年）⇒ 该列里躺着一个「负的 UNIX 时间戳」；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M494 · SQLite 侧 `Create` / `Revoke` 里的归一调用是**冗余**的 ⇒ **钉不住**

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 2 的实施顾虑 C1（N-D）**
- **文件:行号**：`internal/token/sqlite.go`（`Create` 的 `t = normalizeToken(t)`、`Revoke` 的 `at = normalizeTime(at)`）
- **事实**：SQLite 写进去的是**整数秒** —— `t.CreatedAt.Unix()` / `at.Unix()` ⇒ **天然**就是整秒、
  且 `Unix()` 与时区无关 ⇒ 那一行归一调用**删掉行为不变** ⇒ **没有任何测试能把它钉住**
  （反向变异 ⇒ 整套用例照样全绿）。
- **与内存实现对比**：内存实现存的是**原始时刻**（`t.CreatedAt = t`、`t.RevokedAt = at`）⇒
  那边**必须**有归一，否则两个实现会分叉 ⇒ 已由 **T45.30 / T45.31** 钉住。
- ⚠️ **`Revoke` 那侧也是同类**（修复轮 3 的实施者补的实测证据，探针 N-D2）：
  删掉 SQLite 侧 `Revoke` 里的 `at = normalizeTime(at)` ⇒ 测试**照样全绿**
  ⇒ 与 `Create` 侧**完全同类**（写的是 `at.Unix()`，整数秒列兜住了）⇒ **不是缺陷**。
- **性质**：**不是缺陷，是冗余**。留着无害（防御性写法），但会给「这行有用」的错觉。
- **建议**：**P5-1 拍板 `Store` 契约时**二选一 ——
  ① 删掉 SQLite 侧这两行归一调用，并在注释里点明「整数秒列已经兜住了」；
  ② 保留，并在注释里点明「这行是防御性的，与内存实现对齐语义，**不产生可观测差异**」。
- **状态**：todo（SQLite 写进去的是整数秒 —— `t.CreatedAt.Unix()` / `at.Unix()` ⇒ 天然就是整秒；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M495 · `Store` 接口的契约注释**缺两条**说明（归一 / `errors.Is`）

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 1 复评 B-6（M492）** + **修复轮 3 的 N-H**
- **文件:行号**：`internal/token/token.go`（`Store` 接口的 `Create` / `Revoke` 契约注释）
- **缺的两条**：
  1. **`Revoke` 的契约注释没写「写入前归一到 UTC 整秒」** ——
     L24 说「服务层与两个存储实现在**写入前**都归一」，但 `Store.Revoke` 的注释只列了三条
     （零值 ⇒ `ErrInvalidTime` / 不存在 ⇒ `ErrNotFound` / 已吊销 ⇒ 返回 nil 不改时刻），
     **没提归一** ⇒ 照抄契约的人（P5-1）会漏掉这一条；
  2. **`Create` 的契约注释没写「必须用 `errors.Is` 判，别用 `==`、也别比错误文本」** ——
     现状是内存实现返回**裸 sentinel**、SQLite 实现返回 `fmt.Errorf("%w: %w", ErrDuplicate, err)`
     ⇒ `errors.Is` 两边都成立，但 `==` **只有内存实现成立**、错误**文本**两边也不同。
- **为什么现在不动**：`internal/token/token.go` 是**实现文件**，而修复轮 2 / 3 的硬约束是
  **「只补测试，不改实现」** ⇒ 动它要另起一轮并同步订正方案 §三·3.1 ⇒ 与 P5-1 一次做完更省。
- **第三条（修复轮 3 的实施者补的实测证据，探针 N-I）**：**服务层** `Service.Revoke` 里的
  `normalizeTime(s.now())` 对**当前两个实现**同样**观测不到**（换成 `s.now()` 测试照样全绿）⇒ **不是缺陷**；
  但它是**第三方 `Store` 实现的护栏** ⇒ **P5-1 的 Postgres 实现必须自己在写入前归一**，
  **不能依赖服务层** ⇒ 这一句正好也该写进 `Store.Revoke` 的契约注释里。
- **建议**：**P5-1 拍板 `Store` 契约时**一并补上这两句（**P5-1 要照抄这个契约** ⇒
  照抄的基线必须把话说全）。
- **状态**：todo（P5-1 拍板 `Store` 契约时一并补上这两句（P5-1 要照抄这个契约；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M496 · `Store.Create` 的**调用点**契约（只有唯一性冲突才报 `ErrDuplicate`）没有用例钉住

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 2+3 的范围化复评 N-1**
- **文件:行号**：`internal/token/sqlite.go:94`（`if isUniqueViolation(err) {`）、`internal/token/token_test.go:348-396`
- **事实（反向变异，实测）**：把 `sqlite.go:94` 的 `if isUniqueViolation(err) {` 换成 `if err != nil {`
  （=「任何写入错误都当成重复」）⇒ **整套 `internal/token` 用例全绿**。
- **为什么**：T45.29 直接测 `isUniqueViolation(err)` 这个**函数**；
  T45.24 / T45.25 测的是「`Create` 把 UNIQUE / PRIMARYKEY 冲突映射成 `ErrDuplicate`」
  ⇒ **中间那一环「`Create` 必须用这个精确判定」没人钉**
  ⇒ 将来若有人把 `Create` 改成「拿主码 19 判」或「任何错误都算重复」，**T45.29 照样绿**。
- **当前可达性**：**低**（`NOT NULL` 冲突当前不可达），但「`Create` 把**任意** DB 错误
  （库被关、busy 超时）报成『令牌已存在』」是**当前可达**的 ⇒ 调用方会以为撞号而重试/换号，
  **实际是数据或环境问题**。
- **建议（很便宜，不用改 schema）**：在 T45.29 里补一条 ——
  「把 `s.db` 关掉后再 `s.Create(...)` ⇒ 错误**不得**是 `ErrDuplicate`」
  ⇒ 这一条就能钉住「`Create` 只在唯一性冲突时才报 `ErrDuplicate`」这个**调用点契约**。
- **状态**：todo（把 `sqlite.go:94` 的 `if isUniqueViolation(err) {` 换成 `if err != nil {`；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M497 · T45.30 / T45.31 对 **SQLite 实现没有区分力**（列格式一改就悄悄对不齐）

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 2+3 的范围化复评 N-2**
- **文件:行号**：`internal/token/token_test.go`（T45.30 / T45.31）；实现侧 `internal/token/sqlite.go:87` / `:147`
- **事实（反向变异，实测）**：删掉 `sqlite.go:87` 的 `t = normalizeToken(t)`（探针 N-D）
  或 `sqlite.go:147` 的 `at = normalizeTime(at)`（探针 N-D2）⇒ **全绿**。
- **原因**：SQLite 写进去的是**整数秒**（`t.CreatedAt.Unix()` / `at.Unix()`），读出来是
  `time.Unix(x, 0).UTC()` ⇒ **ns 必为 0、loc 必为 UTC**，与存储层有没有归一**无关**
  ⇒ 这两条用例**保护的是内存实现**，对 SQLite 侧**区分力 = 0**。
- **性质**：**不是缺陷**（协调方已裁定「SQLite 侧是冗余不是缺陷」）⇒ 已记 **M494**；
  本条只补**测试侧**的后果。
- ⚠️ **风险窗口**：如果将来把 `created_at` / `revoked_at` 改成存 RFC3339 字符串或毫秒整数
  （为了保留亚秒精度），SQLite 侧那两行归一就**从冗余变成承重**，而**那时没有任何用例会红**
  ⇒ 两个实现会悄悄对不齐。
- **建议**：**P5-1 拍板时连列格式一起拍** ——
  ① 删掉 SQLite 侧那两行冗余调用并注明「整数秒列已经兜住」；或
  ② 保留（防御性）**并把「列格式 = 整数秒」写进 `Store` 契约注释**（**M495** 正好要补这条注释）。
- **状态**：todo（删掉 `sqlite.go:87` 的 `t = normalizeToken(t)`（探针 N-D）；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M498 · T45.29 的第 ① 条断言只判「有错且不是唯一性冲突」，**没判「错误码确实是 1299」**

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 1 · **修复轮 2+3 的范围化复评 N-3**
- **文件:行号**：`internal/token/token_test.go:355-364`
- **事实（构造的「空转」变异，实测）**：把 ① 的 INSERT 列名写错（`name` ⇒ `nameX`）
  ⇒ 该 INSERT 因 `no such column` 失败 ⇒ `err != nil` 且 `isUniqueViolation(err) == false`
  ⇒ **① 的两条断言照样通过** ⇒ 整套 `TestSQLiteUniqueViolationIsPrecise` **仍然全绿**。
- **为什么**：① 只断言「出了错」+「不是唯一性冲突」，**没断言「出的是 `NOT NULL` 冲突」**
  ⇒ 它分不清「`NOT NULL` 冲突」与「任何别的错误」。
- **对 I-1 判定的影响**：**没有** —— M19 变异确实把 ① 打成红 ⇒ **I-1 的目的达到了**；这只是「① 可以再强一点」。
- **建议**：① 里补一条「错误码必须**恰好**是 1299」的断言（测试里能直接取驱动码）
  ⇒ ① 就同时钉住「**是 `NOT NULL` 冲突**」+「**不是唯一性冲突**」两件事。
- **状态**：todo（把 ① 的 INSERT 列名写错（`name` ⇒ `nameX`）；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M499 · 装了鉴权器**不会自动**把白名单/限流切到令牌维度 —— 漏配就静默退回按 IP

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 2 · 任务评审 M-1
- **位置**：`internal/gateway/server.go` 的 `NewServer`（`ServerOptions.RateLimitKey` / `WhitelistOptions.Key`）
- **事实**：`ServerOptions.RateLimitKey` 不给 ⇒ 仍是 `defaultRateLimitKey`（按 IP）；
  `WhitelistOptions.Key` 不给 ⇒ 仍是按 IP。**「装了鉴权器 ⇒ 默认按令牌分桶」这条联动不存在**。
  ⇒ 装了鉴权器但漏配限流 key 时，限流**仍按 IP 算** —— **静默、无告警**。
- **为什么不是缺陷**：方案 L11/L12 只规定这两个 key func 的**语义**，没有规定「装鉴权器就自动切过去」；
  评审员判定属**配置面观察**。
- **风险**：限流按 IP 归集 ⇒ **一个 IP 下所有令牌共用一个桶** ⇒ 令牌维度的配额形同虚设，而**没有任何提示**。
- **建议**：**P5-2（配置下发）** 把「令牌维度必须一起下发」写进义务；
  或在 `NewServer` 里加一条**「装了鉴权器但没给令牌维度 key ⇒ 启动时报错/告警」**。
- **状态**：todo（`ServerOptions.RateLimitKey` 不给 ⇒ 仍是 `defaultRateLimitKey`（按 IP）；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M500 · 按令牌判白名单时，名单里的 **IP 条目永远不命中且无提示**

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 2 · 任务评审 M-2
- **位置**：`internal/gateway/token.go` 的 `TokenWhitelistKey`（返回**零地址**）/ `internal/gateway/whitelist.go` 的 `whitelistEntry.matches`
- **事实**：`TokenWhitelistKey` 返回零地址 ⇒ `matches` 的 IP 分支要求地址**有效** ⇒ **IP 条目永远不命中**。
  一份「IP + token id 混装」的名单在按令牌判定下 ⇒ IP 条目**静默失效**，
  表现为「**明明在名单里却是 403**」。
- **为什么不是缺陷**：方向是 **fail-closed**（安全上没问题）；方案 §一 已说明这是 **P4-4 白名单结构**决定的、
  本卡**不改白名单实现** ⇒ 只记为观察。
- **建议**：P5-2 或 P4-4 后续：混装名单在**装载时**就告警（或拒绝），
  而不是等到请求 403 才发现（**fail-closed 不等于无声**）。
- **状态**：todo（`TokenWhitelistKey` 返回零地址 ⇒ `matches` 的 IP 分支要求地址有效 ⇒ IP 条目永远不命中；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M501 · 实施报告的变异条数口径**已过时**（报告写十四条，方案已变成二十二条）

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 2 · 任务评审 M-3
- **位置**：`docs/orchestration/reports/P4-5-task2-report.md` 第三章
- **事实**：报告写「十四条：Task 2 的八条 + Task 1 的六条」；方案 §六 在**修复轮 3 之后**
  Task 1 的变异已变成**十三条**（修复轮新增的 M15~M21 未被复跑），
  **修复轮 1（Task 2）之后**又多了 **P45-M22** ⇒ 全卡变异共 **二十二条**。
- **为什么不是缺陷**：本 Task **没有改 `internal/token/**`**（diff 为空、md5 未变）⇒ **无代码风险**；
  只是**报告的条数与方案 §六 对不上**。
- **建议**：卡片与方案里统一口径（方案 §六 是唯一事实源）；报告正文可保留历史口径，但**加一句订正**。
- **状态**：todo（报告写「十四条：Task 2 的八条 + Task 1 的六条」；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M502 · 401 响应**没带 `WWW-Authenticate` 头**（RFC 7235 建议带上）

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 2 · 任务评审的「另外两条观察」之一
- **位置**：`internal/gateway/token.go` 的 `writeInvalidAPIKey`
- **事实**：返回 401 + `ErrorResponse`，但**没有** `WWW-Authenticate: Bearer …` 头。
- **为什么不是缺陷**：RFC 7235 是**建议**；OpenAI 兼容接口**不强制** ⇒ 仅记录。
- **建议**：**P4-7（对外错误码定稿）** 一并拍板 —— 401 的响应头规范属于「对外契约」的一部分。
- **状态**：todo（返回 401 + `ErrorResponse`，但没有 `WWW-Authenticate: Bearer …` 头；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M503 · `TokenResolver` 接口**没有用例覆盖**（测试全用真的 `*token.Service`）

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 2 · 任务评审的「另外两条观察」之二
- **位置**：`internal/gateway/token.go` 的 `TokenResolver`（注释写着「测试要能塞假解析器」）
- **事实**：方案 §5.4 的测试**全部用真的 `*token.Service`** ⇒ 注释里承诺的「塞假解析器」**没被用过**
  ⇒ 该接口的**解耦价值没有被用例覆盖**（YAGNI 角度的小冗余）。
- **为什么不是缺陷**：方案 §3.4 **逐字如此** ⇒ 只记录。
- **建议**：要么补一条「用假 `TokenResolver` 的用例」（证明接口确实可解耦），
  要么在 P5-1 定稿接口时**把它并进 `token.Service`**（少一层间接）。
- **状态**：todo（方案 §5.4 的测试全部用真的 `*token.Service` ⇒ 注释里承诺的「塞假解析器」没被用过；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M504 · `TestTokenReachesDownstreamContext` **自己造网关**，没复用 `newAuthServer`

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 2 · 修复轮 1 的范围化复评 M-1
- **位置**：`internal/gateway/token_test.go` 的 `TestTokenReachesDownstreamContext`
- **事实**：该用例**没有**复用文件里已有的 `newAuthServer` 辅助函数，而是**自己** `NewServer(...)`，
  原因：本轮 brief **明令不许改** `newAuthServer`（它没有 client 注入参数）⇒ 二者互斥。
- **为什么不是缺陷**：功能与断言都正确（复评实测：变异后**红在断言**、只红这一条）。
  只是**两条用例的建网关方式不一致** ⇒ 将来改网关构造时**要记得改两处**。
- **建议**：将来给 `newAuthServer` **加一个 client 注入参数**时，把这条用例收敛过去。
- **状态**：todo（该用例没有复用文件里已有的 `newAuthServer` 辅助函数；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M505 · `ctxClient.gotCtx` 是**无锁的共享可变状态**

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 2 · 修复轮 1 的范围化复评 M-2
- **位置**：`internal/gateway/token_test.go` 的 `ctxClient`
- **事实**：`Generate` 把 `ctx` 写进 `c.gotCtx`，**没有任何同步**。
  当前 `generateAll` 是**串行**的 ⇒ 没有竞争 ⇒ 用例是对的。
- **为什么现在不是缺陷**：单请求串行执行，**不存在并发写**。
  ⚠️ 但 `go test -race` **跑不了**（本仓库用纯 Go 的 `modernc.org/sqlite` ⇒ 无 cgo ⇒ 无 gcc ⇒ `-race` 不可用）
  ⇒ 竞争**不会**被工具自动发现 ⇒ 靠人盯。
- **风险窗口**：将来 `generateAll` **并发化**（多图并行）⇒ `gotCtx` 变成竞争源，
  且因为没有 `-race`，**回归会静默通过**。
- **建议**：并发化那一轮**必须**给它加锁（或改成「只写首次」），并在卡片里点名。
- **状态**：todo（`Generate` 把 `ctx` 写进 `c.gotCtx`，没有任何同步；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M506 · 白名单块的注释仍写「**白名单在最前面**」，但鉴权块**已经在它之前**

- **来源卡**：[P4-5](tasks/P4-5.md) · Task 2 · 修复轮 1 的范围化复评 M-3（**上一轮遗留，非本轮引入**）
- **位置**：`internal/gateway/server.go` 的 `handleImages` 里白名单块前的注释
  （`// ⚠️ **白名单在最前面** —— 不在名单里的请求连请求体都不读(L4):`）
- **事实**：鉴权块在**白名单块之前**（这是 Task 2 的设计：先认「你是谁」，再判「你能不能来」）
  ⇒ 注释里的「**最前面**」**已经不成立**。
- **为什么不是缺陷**：**行为是对的**（顺序是有意设计的，方案的 L12 明写「两道门独立，但先后有讲究」）；
  错的只是**注释的相对表述**。
- **为什么本轮不改**：本轮 brief **只许改三处**（§三 ④-a/④-b/④-c）⇒ 改它会**越权**。
- **建议**：**P4-6 或下一轮**把它改成**相对顺序**的表述（例如「白名单在鉴权之后」）。
- **状态**：**fixed**（P4-6 Task 2 闭合 —— `internal/gateway/server.go` 的白名单注释已改成「**白名单在鉴权之后**」，commit `b3eb8a2`）

---

## M507 · 失败请求在**上游已经烧掉**的额度不在 P4-6 的口径内

- **来源卡**：[P4-6](tasks/P4-6.md) · 方案 §二 决策 L5 的补充说明
- **事实**：P4-6 记的是「**本次请求**产生了多少张图」，失败请求记 0 张（L5）。
  但一次失败的生图请求**可能已经在上游（ChatGPT 账号侧）烧掉了额度**，
  这部分消耗**不在** P4-6 的 `usage_event` 口径里。
- **为什么现在不是缺陷**：P4-6 的口径是**网关侧**的用量（张数），
  与「上游账号额度」是**两回事**；后者由**账号池的额度探针**负责
  （见 [P2 配额/额度相关卡片](tasks/)）。
- **风险窗口**：如果将来有人拿 P4-6 的失败数去推算「实际消耗」，
  会**低估**真实成本。
- **建议**：P4-6 的查询接口**在文档里写明**「消耗额 = 成功产出的张数，
  不含失败请求在上游已烧掉的额度」；账号级额度一律看池的额度探针。
- **状态**：todo（P4-6 记的是「本次请求产生了多少张图」，失败请求记 0 张（L5）；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M508 · `Events` 的**排序契约**没有守门人（两个实现都没断言顺序）

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 1 的任务评审（Minor 1）
- **位置**：`internal/usage/usage.go` 的 `Store.Events` 契约注释（「按时刻升序,同刻按写入顺序」）
  vs `internal/usage/memory.go` 的 `sort.SliceStable` 与 `internal/usage/sqlite.go` 的 `ORDER BY at, id`
- **事实**：共享用例套里**只断言条数，从不断言顺序** ⇒ 把排序方向写反**不会让任何测试变红**。
- **为什么不是缺陷**：两个实现**现在的行为是对的**（升序 + 同刻按写入顺序）。
  这是**覆盖缺口**。
- **建议**：共享套里记 3 条**乱序**时刻 + 两条同刻记录，断言返回顺序为升序且同刻按写入顺序。
- **状态**：todo（共享用例套里只断言条数，从不断言顺序 ⇒ 把排序方向写反不会让任何测试变红；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M509 · `error_kind` 的「写入 + 读回」全链路没有验证

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 1 的任务评审（Minor 2）
- **位置**：`internal/usage/sqlite.go` 的 INSERT（带 `error_kind`）与 Scan（读进 `&e.ErrorKind`）
- **事实**：失败用例写了 `ErrorKind: "upstream_error"`，但只查 `Summary` 的计数，
  **从不调 `Events`** ⇒ INSERT / Scan 两处写错也不会红；`Event.OK == false` 的读回同样没被验证。
- **为什么不是缺陷**：实现**是对的**；是**覆盖缺口**。
- **建议**：失败子测试里追加一次 `Events` 调用，断言 `got[0].ErrorKind == "upstream_error"`
  且 `got[0].OK == false`。
- **状态**：todo（失败用例写了 `ErrorKind: "upstream_error"`；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M510 · L5「失败请求消耗额 = 0」在**存储层不强制**，只靠调用方自觉

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 1 的任务评审（Minor 3；实施者报告 §6.2 已自报）
- **位置**：`internal/usage/usage.go` 的 `validate`（只查 `Subject` 非空与 `Images >= 0`）
- **事实**：`!OK && Images > 0` 的记录**会被落库**，而且那 2 张会进 `Summary.Images`
  ⇒ 与 L2/L5 的口径相悖。
- **为什么现在不是缺陷**：**当前唯一的写入方是 Task 2 的网关埋点**，它失败时恒传 0 张
  ⇒ 实际影响为 0。而且方案 §三·3.1 的参考实现**就是如此**（plan-mandated）。
- **风险窗口**：将来多一个写入方（管理面补录、批量导入）⇒ 一条填错的失败记录就会**虚增消耗额**。
- **建议**：二选一 —— ① `validate` 里对 `!e.OK && e.Images > 0` 返回 `ErrInvalidEvent`
  （会**偏离方案的逐字实现**，需协调方拍板）；② 或在 `Event.Images` 的注释里写明
  「**本包不校验这条，由调用方保证**」。
- **状态**：todo（`!OK && Images > 0` 的记录会被落库；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M511 · 两个实现对 **`ctx` 的取消语义**不一致

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 1 的任务评审（Minor 4）
- **位置**：`internal/usage/memory.go`（**完全忽略** `ctx`）vs `internal/usage/sqlite.go`
  （用 `*Context` ⇒ 取消会返回 `context.Canceled`）
- **事实**：同一个被取消的 ctx 下，内存实现记成功、SQLite 报 `context.Canceled`。
- **为什么现在不是缺陷**：L9 强制落库走 `context.WithoutCancel(ctx)` ⇒ 实际影响为 0。
- **建议**：在 `usage.go` 的 `Store` 接口注释里写明「**ctx 的取消语义由实现自定，两实现可能不同**」。
- **状态**：todo（同一个被取消的 ctx 下，内存实现记成功、SQLite 报 `context.Canceled`；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M512 · `At` 为**零值**时两个实现的读回不完全同形

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 1 的任务评审（Minor 5）
- **位置**：`internal/usage/usage.go` 的 `normalizeTime`（零值**原样返回**）
- **事实**：内存侧存的是 `time.Time{}`（loc 为 nil），SQLite 侧存 `Unix()` = -62135596800，
  读回 `time.Unix(-62135596800, 0).UTC()` ⇒ `Equal` / `IsZero` 一致，但 `==` / `reflect.DeepEqual` **不一致**。
- **为什么现在不是缺陷**：现有断言用 `Equal` + `Location()` ⇒ 抓不到；且 Task 2 恒传非零时刻。
- **建议**：在 `Event.At` 的注释里写明「**不允许零值**」，或在 `validate` 里拒绝零值 `At`。
- **状态**：todo（内存侧存的是 `time.Time{}`（loc 为 nil）；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M513 · 实施报告里有**两处事实性偏差**（不修代码，但别留着误导）

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 1 的任务评审（Minor 6）
- **位置**：`docs/orchestration/reports/P4-6-task1-report.md`
- **事实 1**：报告「修复轮 1」§五·2 说「`until` 归一 ⇒ 闭区间 + 向下取整 ⇒ **上界最多多含 1 秒**」——
  **方向说反了**：存储列是整秒，`floor(until)` 对整秒记录是**恒等变换**（`at <= until` ⟺ `at <= floor(until)`）
  ⇒ `until` 侧既不会多含也不会少含；真正会**放宽**的只有 `since` 一侧（同报告 §五·1 说得对）。
- **事实 2**：报告 §二「交付物」表的行数仍是**修复轮 1 之前**的数（`usage_test.go` 176、`memory.go` 76），
  实际是 193 / 85 ⇒ 两处并存易被误读成「表没更新」。
- **建议**：改这两处措辞（纯文档，不动代码）。
- **状态**：todo（报告「修复轮 1」§五·2 说「`until` 归一 ⇒ 闭区间 + 向下取整 ⇒ 上界最多多含 1 秒」——；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M514 · `DefaultDSN` 与 `OpenSQLite("")` 这条路径**没有测试**

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 1 的任务评审（Minor 7）
- **位置**：`internal/usage/sqlite.go` 的 `DefaultDSN`（落 `file:usage.db`）与 `OpenSQLite` 的空串兜底
- **事实**：测试只用 `:memory:` ⇒ 该常量写错（例如 `_txlock` 拼错）**不会被发现**。
- **为什么现在不是缺陷**：常量本身是对的（与 `internal/token` 同款）。
- **建议**：加一条用 `t.TempDir()` + 绝对路径 DSN 的用例（**避免在仓库里留 `usage.db`**）。
- **状态**：todo（测试只用 `:memory:` ⇒ 该常量写错（例如 `_txlock` 拼错）不会被发现；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M515 · 用量主体的 IP 口径**写死** `defaultRateLimitKey(r)`，没用网关实际生效的限流桶键

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 2 的任务评审（Minor 1，**plan-mandated**）
- **位置**：`internal/gateway/usage.go` 的 `usageSubject`（`usage.SubjectPrefixIP + defaultRateLimitKey(r)`）
  vs `internal/gateway/server.go` 的限流取键（`s.rateLimitKey(r)`）
- **事实**：`NewServer` 允许覆盖 `RateLimitKey` ⇒ 限流用的是**自定义键**，而用量主体**写死**了默认键。
- **为什么现在不是缺陷**：仓库里现役的自定义键只有 `TokenRateLimitKey`，
  它**无令牌时也回落**到 `defaultRateLimitKey` ⇒ **今天不会漂**。
  而且方案 L15 就是**明确要求**复用 `defaultRateLimitKey`（不是 `s.rateLimitKey`）⇒ **plan-mandated**。
- **风险窗口**：将来有人装一个**既非 IP 也非令牌 id** 的自定义限流键
  ⇒ 用量主体与限流桶就对不上，正是 L15 想避免的「规则复制两份迟早漂」。
- **建议**：要么在 `usageSubject` 的注释里写明「本卡按**默认** IP 口径归集，
  与限流键**可能**不同（自定义键时）」；要么改用 `s.rateLimitKey(r)`（**要保住 `ip:` 前缀语义** ——
  自定义键可能返回令牌 id，那就不是 IP 主体了）。
- **状态**：todo（`NewServer` 允许覆盖 `RateLimitKey` ⇒ 限流用的是自定义键，而用量主体写死了默认键；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

---

## M516 · `UsageSink` / `usage.Store` 的 **typed nil** 挡不住（会 panic）

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 2 的任务评审（Minor 2）
- **位置**：`internal/gateway/usage.go` 的 `if s.usageSink == nil` 与 `NewUsageQuerier` 的两个 nil 检查
- **事实**：接口的 nil 检查只挡**未 typed 的 nil** ⇒ `(*usage.SQLiteStore)(nil)` 塞进 `UsageSink`
  ⇒ 调 `Record` 会**解引用空指针而 panic**。
- **为什么现在不是缺陷**：当前没有这样的调用方（网关的 `UsageSink` 为 nil 时压根不记）。
- **风险窗口**：P4-8 接线时若把一个**可能为 nil 的指针**塞进 `UsageSink` ⇒ **panic 会打穿整个请求**。
- **建议**：下游接线时**不要**把 nil 指针塞进这两个参数；或在构造期做一次**类型化的 nil 检查**。
- **状态**：todo（接口的 nil 检查只挡未 typed 的 nil ⇒ `(*usage.SQLiteStore)(nil)` 塞进 `UsageSink`；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M517 · `UsageQuerier.SummaryBySubject` **没有直接用例**，`NewUsageQuerier` 的 nil 参数错误也没覆盖

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 2 的任务评审（Minor 3）
- **位置**：`internal/gateway/usage.go` 的 `SummaryBySubject` / `NewUsageQuerier`
- **事实**：新测试文件里**没有任何用例直接调用** `SummaryBySubject`；`NewUsageQuerier` 的两个 nil 参数错误**无用例**。
- **为什么不是缺陷**：brief 的用例表没要求；`SummaryBySecret` 那条链路已覆盖。
- **建议**：补两条用例（按主体查 + nil 参数报错）。
- **状态**：todo（新测试文件里没有任何用例直接调用 `SummaryBySubject`；`NewUsageQuerier` 的两个 nil 参数错误无用例；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M518 · **403（白名单拒绝）** 与「读请求体失败」的 400 **没有「不记」的用例**

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 2 的任务评审（Minor 4）
- **位置**：`internal/gateway/usage_test.go` 的 T46.14（只覆盖 401 / 400 / 429）
  vs `internal/gateway/server.go` 的白名单分支与读请求体分支
- **事实**：L10 明写「401 / 403 / 429 / 400 一行都不记」，但 **403 这条路径**只是**读代码确认**不记，
  **没有测试**；同理「读请求体失败」的 400 也没测。
- **为什么不是缺陷**：实现**是对的**；是**覆盖缺口**。
- **建议**：补两条用例（白名单拒绝 ⇒ 一次都不记；请求体读失败 ⇒ 一次都不记）。
- **状态**：todo（L10 明写「401 / 403 / 429 / 400 一行都不记」；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M519 · `writeJSON` 序列化失败时**自己写 500**，但记账仍记 `OK=true`

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 2 的任务评审（Minor 5）
- **位置**：`internal/gateway/server.go` 的成功路径 vs `internal/gateway/openai.go` 的 `writeJSON`
- **事实**：`writeJSON` 序列化失败时会**自己写 500**，但错误**不回传给调用方**
  ⇒ `handleImages` 仍会记 `OK=true, Images=len(images)` ⇒ 客户端拿到 500 却被记成「成功交付 N 张」。
- **为什么现在不是缺陷**：**实际不可达** —— `buildImageResponse` 只有字符串和整数，Marshal 不会失败。
  这是**隐患**，不是现行缺陷。
- **建议**：若要严，可让 `writeJSON` 返回错误，失败时记 `OK=false`（会改动 P4-1 的既有函数签名 ⇒ 需协调方拍板）。
- **状态**：todo（`writeJSON` 序列化失败时会自己写 500；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M520 · `newTokenStoreService` 与 `newTokenService` 是**同一段构造逻辑的两份**

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 2 的任务评审（Minor 6）
- **位置**：`internal/gateway/usage_test.go` 的 `newTokenStoreService`
  vs `internal/gateway/token_test.go` 的 `newTokenService`
- **事实**：后者把 store 丢掉了，前者要 store 句柄 ⇒ 两份近似构造代码。
- **为什么不是缺陷**：**测试辅助函数**，不算「逐字重复的逻辑块」；量也不大。
- **建议**：让 `newTokenService` 一并返回 store，消掉这一份近似复制。
- **状态**：todo（后者把 store 丢掉了，前者要 store 句柄 ⇒ 两份近似构造代码；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M521 · Task 2 报告 §二 的行数统计写错（`+19 / -1` 实为 `+18 / -1`）

- **来源卡**：[P4-6](tasks/P4-6.md) · Task 2 的任务评审（Minor 7）
- **位置**：`docs/orchestration/reports/P4-6-task2-report.md` §二
- **事实**：19 是 `git diff --stat` 的**变更行总数**（含那 1 行删除），净增是 18。
- **为什么不是缺陷**：不影响任何结论。
- **建议**：改成「+18 / -1」或注明「变更行总数 19」。
- **状态**：todo（19 是 `git diff --stat` 的变更行总数（含那 1 行删除），净增是 18；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M522 · `kindInvalidRequest` 与 `kindInvalidAPIKey` 是**两个同值、互不引用的常量**

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 1 的任务评审（Minor 1）
- **位置**：`internal/gateway/errors.go` 的 `kindInvalidRequest` vs `internal/gateway/token.go` 的
  `kindInvalidAPIKey`（值都是 `"invalid_request_error"`）
- **事实**：Task 1 的 brief 明确「改引用是 Task 3 的事」，Task 1 期间二者并存。
- **为什么不是缺陷**：**方案钦定的分工**，不是实现走样；只读 `token.go` 的人可能误以为
  401 的 type 是独立定义的。
- **建议**：**Task 3** 把 `token.go` 改成 `kindInvalidAPIKey = kindInvalidRequest`。
- **状态**：todo（Task 1 的 brief 明确「改引用是 Task 3 的事」，Task 1 期间二者并存；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M523 · `outwardTable` 是**包级可变 `map`**

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 1 的任务评审（Minor 2）
- **位置**：`internal/gateway/errors.go` 的 `outwardTable`
- **事实**：包级 `map` 任何同包代码都能写；当前**无写入点**，`outwardFor` 只读 ⇒ 实际安全。
- **为什么不是缺陷**：**方案钦定的形态**（逐字照抄参考实现）；但「唯一真源」用可变容器承载略弱。
- **建议**：若要收紧，可改成函数内联 `switch`，或用只读封装。
- **状态**：todo（包级 `map` 任何同包代码都能写；当前无写入点，`outwardFor` 只读 ⇒ 实际安全；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M524 · 测试里的 `errNow` 与 `fixedNow` 是**同一个时刻的两份副本**

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 1 的任务评审（Minor 3）
- **位置**：`internal/gateway/errors_test.go` 的 `errNow` vs `internal/gateway/server_test.go` 的 `fixedNow`
- **事实**：两处都是 `2026-12-03 10:00:00Z`，各写一份。
- **为什么不是缺陷**：实现者刻意不跨测试文件引用常量（避免 Task 2 改 `server_test.go` 时
  连带崩本文件）—— 理由成立，风险很低。
- **建议**：不动。
- **状态**：accepted（两处都是 `2026-12-03 10:00:00Z`，各写一份；**为什么现在不用改**：属测试替身 / 契约口径的既定取舍，不涉及安全与正确性 ⇒ 接受现状，将来要改再单开卡）

---

## M525 · `upstreamRetryAfter` 只看 `ResetAt`，不看上游给的 `RetryAfter`

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 1 的任务评审（Minor 4）
- **位置**：`internal/gateway/errors.go` 的 `upstreamRetryAfter`
- **事实**：上游只给 `retry_after`、没给 `reset_at` 时 ⇒ 网关**不写** `Retry-After` 头。
- **为什么不是缺陷**：**方案钦定**（「重置时刻不知道 ⇒ 0」—— 给猜出来的数字比不给更坏）；
  属于**语义边界**而不是 bug。
- **建议**：若将来上游稳定给 `retry_after`，再讨论要不要加来源。
- **状态**：accepted（上游只给 `retry_after`、没给 `reset_at` 时 ⇒ 网关不写 `Retry-After` 头；**为什么现在不用改**：属纯文档 / 措辞问题，不改变任何运行时行为 ⇒ 接受现状）

---

## M526 · `catUpstreamFailure` 的默认 `message` 是**空串**

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 1 的任务评审（Minor 5）
- **位置**：`internal/gateway/errors.go` 的 `outwardTable[catUpstreamFailure]`
- **事实**：文案由调用点逐次给（方案钦定）；**若调用点忘了填**，对外就是 `"message": ""`。
- **为什么不是缺陷**：方案钦定的「默认文案 + 调用点可覆盖」（L17）。
- **建议**：**Task 2 接线时必须显式覆盖这一行的 message**（上游故障 ⇒ 上游脱敏正文；
  「上游没给图」⇒ 固定文案）—— 已在 Task 2 的 brief 里写死。
- **状态**：todo（文案由调用点逐次给（方案钦定）；若调用点忘了填，对外就是 `"message": ""`；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M527 · 变异证据的呈现有两处小瑕疵

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 1 的任务评审（Minor 6）
- **位置**：`docs/orchestration/reports/P4-7-task1-report.md` §二
- **事实**：① 表格称 M3/M4 是「3 个子用例同时红」，但贴出的失败原文里每条只贴了 2 条
  `--- FAIL`（像是截断）；② M1 的锚点描述若只写 `status:  http.StatusBadRequest,`
  会**命中两处**（`catBadRequest` 与 `catPolicyRejected` 各一处）⇒ 必须带上下文行才算命中数 = 1。
- **为什么不是缺陷**：报告呈现问题，不影响实现；实现者实际锚点带上下文（命中数 = 1 属实）。
- **建议**：后续 brief 的变异锚点**一律写成多行带上下文**；变异证据要贴**全部**失败用例。
- **状态**：todo（① 表格称 M3/M4 是「3 个子用例同时红」；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M528 · T47.29 的「空 code」输入**绑死在 `catBadRequest` 当前 code 为空**这一事实上

- **来源卡**：[P4-7](tasks/P4-7.md) · 修复轮 1 的 scoped re-review（Minor 4）
- **位置**：`internal/gateway/errors_test.go` 的 `TestWriteOutwardBodyShape`
- **事实**：该子用例用 `outwardFor(catBadRequest)` 取输入；将来若给这行补 `code`
  （例如 `"invalid_prompt"`），用例会红，而修的人很可能**顺手把 `null` 断言改松** ⇒ 反而绕过了要钉的东西。
- **为什么不是缺陷**：复审认可这是**有意的钉死**（钉住「参数不合法 ⇒ 对外 null」是 L16 的本意）；
  也可改成直接构造 `outwardCode{…}` 字面量（钉「写出口径」而不是「表当前长什么样」），
  但那样会丢掉「表 → 响应」的联动校验 —— 两种写法各有利弊。
- **建议**：改这条断言时**必须回到方案确认**，不许为了让它变绿而放松。
- **状态**：accepted（该子用例用 `outwardFor(catBadRequest)` 取输入；**为什么现在不用改**：属测试替身 / 契约口径的既定取舍，不涉及安全与正确性 ⇒ 接受现状，将来要改再单开卡）

---

## M529 · 表里其余几行的 `status` **只经表断言覆盖**，没过 `writeOutward` 这一层

- **来源卡**：[P4-7](tasks/P4-7.md) · 修复轮 2 实现者自报（复审一并复核）
- **位置**：`internal/gateway/errors_test.go` 的 `TestWriteOutwardBodyShape`
- **事实**：只有 `catQuotaExhausted` 那行（429 / `rate_limit_error`）被**专门**钉在
  `writeOutward` 这一层；其余六行（401 / 403 / 502 / 503 / 500 / 400-参数不合法）
  只被 T47.2~T47.10 的**表断言**覆盖 ⇒ 「`writeOutward` 把 `oc.status` 写死成常量」
  这类坏法，只有 429 那行会被抓到。
- **为什么不是缺陷**：**覆盖广度问题**，不是缺陷 —— 变异 P47-M14（状态码写死）
  已被第三个子用例钉红；其余行要全覆盖需再加子用例。
- **建议**：若要全覆盖，可给 `writeOutward` 加一条**表驱动**的子用例（遍历 9 行，
  逐行断言 status/type/code）—— 一条用例覆盖全部行。
- **状态**：todo（只有 `catQuotaExhausted` 那行（429 / `rate_limit_error`）被专门钉在；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M530 · 测试里的包级 helper `errorBody` / `decodeErrorBody` **名字较通用**，将来可能撞名

- **来源卡**：[P4-7](tasks/P4-7.md) · 修复轮 2 的 scoped re-review（Minor 1）
- **位置**：`internal/gateway/errors_test.go` 的 `errorBody` / `decodeErrorBody`
- **事实**：`gateway` 包的测试文件已有 8 个，将来任一文件再起同名标识符 ⇒ **整包编译失败**
  （会波及 Task 2/3 的所有测试）。
- **为什么不是缺陷**：当前包内唯一（已核），**没有撞名**；是**预防性**建议。
- **建议**：改成 `errorsBody` / `decodeErrorsBody`（或加本文件专属前缀）。
- **状态**：todo（`gateway` 包的测试文件已有 8 个；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M531 · `retryAfterSeconds` **自身不封顶** —— 口径只写在代码注释里，测试侧没有留痕

- **来源卡**：[P4-7](tasks/P4-7.md) · 修复轮 2 的 scoped re-review（Minor 2）
- **位置**：`internal/gateway/errors.go` 的 `retryAfterSeconds`；上限在 `errors.go` 的
  `upstreamRetryAfter` 与 `internal/gateway/limiter.go` 的 `waitFor`
- **事实**：函数本身**没有**上限；1 小时上限在另外两处。读者容易误以为它会封顶。
- **为什么不是缺陷**：**刻意如此** —— 加一条「超大值不封顶」的断言会把一个在所有调用点
  都**不可观测**的实现细节钉死，将来谁在函数内部补一个 3600 上限（对两个调用点行为等价）
  反而会被那条用例挡下。
- **建议**：在 `errors_test.go` 的注释里补一句「⚠️ **本函数不封顶** —— 上限在
  `upstreamRetryAfter` / `waitFor` 里」，把口径留在读者眼前。
- **状态**：todo（函数本身没有上限；1 小时上限在另外两处；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M532 · `limiter.go` 的 `waitFor` 里那处 **1 小时上限至今零测试覆盖**

- **来源卡**：[P4-7](tasks/P4-7.md) · 修复轮 2 的 scoped re-review（Minor 4，Task 3 前瞻）
- **位置**：`internal/gateway/limiter.go` 的 `waitFor`（约 221 行）
- **事实**：`limiter_test.go` 里搜不到 `3600` / `1 小时` / `waitFor` ⇒ 那处上限**没有断言咬住**。
- **为什么不是缺陷**：**当前行为是对的**；这是**覆盖缺口**。Task 3 要把 `limiter.go` 的
  就地算秒数换成 `retryAfterSeconds` ⇒ 搬动过程中若把上限弄丢了，**现有测试不会红**。
- **建议**：Task 3 的 brief 已写明「**不许动** `waitFor` 里那处上限」；若要更稳，
  可给 `limiter_test.go` 补一条「上限搬家前后行为一致」的断言。
- **状态**：todo（`limiter_test.go` 里搜不到 `3600` / `1 小时` / `waitFor` ⇒ 那处上限没有断言咬住；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M533 · `retryable` 的判据从「池的 trigger」换成了「对外类别」—— **裸 sentinel** 形态下行为不同

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 2 的实现者自报（协调方已裁决：**不改**）
- **位置**：`internal/gateway/images.go` 的 `retryable: cat != catPolicyRejected`
  （原先是 `retryable: trigger != pool.TriggerContentPolicy`）
- **事实**：对 `*imgapi.Error` 形态两者完全一致；对**裸 sentinel**（`imgapi.ErrContentPolicy`
  不包在 `*imgapi.Error` 里）策略拒绝由「重试」变成「不重试」。
- **为什么不是缺陷**：**生产里 `internal/imgapi` 永远给 `*imgapi.Error`**
  （`classifyText` 返回的就是 `&Error{Kind: …}`）⇒ `errmap.From` 认得 ⇒ **线上行为不变**；
  而且新口径**更安全**（策略拒绝任何形态都不该换号重试）。
- **建议**：不改。若将来 `internal/imgapi` 改成返回裸 sentinel，要重新审视这条。
- **状态**：accepted（对 `*imgapi.Error` 形态两者完全一致；**为什么现在不用改**：不涉及安全 / 正确性，收益低于成本 ⇒ 接受现状）

---

## M534 · `TestUsageRecordsFailure` 用的是**裸 sentinel** ⇒ 池的 trigger 是 `Transient`，而对外说「额度已用尽」

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 2 的实现者自报
- **位置**：`internal/gateway/usage_test.go` 的 `TestUsageRecordsFailure`
- **事实**：fixture 直接用 `imgapi.ErrQuotaExhausted`（裸 sentinel）⇒ `errmap.From`
  认不出（它要 `*imgapi.Error`）⇒ trigger 落成 `Transient`；而对外类别是「额度耗尽」。
- **为什么不是缺陷**：**fixture 不真实**，生产路径永远是 `*imgapi.Error`；
  该用例断言的是**用量行**（状态码 429 / `ErrorKind=rate_limit_error`），不受影响。
- **建议**：若要更真实，可把 fixture 换成 `&imgapi.Error{Kind: imgapi.ErrQuotaExhausted}`。
- **状态**：todo（fixture 直接用 `imgapi.ErrQuotaExhausted`（裸 sentinel）⇒ `errmap.From`；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M535 · Task 2 改过的五个文件**工作区行尾是 LF**（索引也是 LF）

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 2 的实现者自报
- **事实**：仓库 `core.autocrlf=true` ⇒ 正常 checkout 是 CRLF；这五个文件被写成 LF。
- **为什么不是缺陷**：**行尾噪音**，不是逻辑问题；diff 与 `gofmt` 都干净。
- **建议**：不必处理；下次谁动这些文件时 Git 会按 `autocrlf` 还原成 CRLF。
- **状态**：accepted（仓库 `core.autocrlf=true` ⇒ 正常 checkout 是 CRLF；这五个文件被写成 LF；**为什么现在不用改**：属纯文档 / 措辞问题，不改变任何运行时行为 ⇒ 接受现状）

---

## M536 · 用「表里 `message` 为空」当「这一行允许回显上游正文」的**信号**

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 2 的评审（Minor 3）
- **位置**：`internal/gateway/images.go` 的 `if oc.message == "" { oc.message = upstreamMessage(err) }`
- **事实**：今天 `classifyUpstream` 只产出三类 ⇒ 该条件等价于 `cat == catUpstreamFailure`；
  但将来若新增一行**空文案**的类别，**上游正文（可能含提示词片段）会被回显给调用方**。
- **为什么不是缺陷**：**方案钦定的通用规则**（表给默认文案、调用点可覆盖；L8/L9/L17）——
  「表里没给文案 ⇒ 用上游的脱敏正文」本身是自洽的规则，不是漏洞。
- **建议**：**不改**。若将来新增类别，**给那一行填上固定文案**即可（不必改判定逻辑）。
- **状态**：accepted（今天 `classifyUpstream` 只产出三类 ⇒ 该条件等价于 `cat == catUpstreamFailure`；**为什么现在不用改**：不涉及安全 / 正确性，收益低于成本 ⇒ 接受现状）

---

## M537 · 对外的 `error.type` 直接复用成 `usage.Event.ErrorKind` ⇒ 占用了 `invalid_request_error` / `rate_limit_error` 两个语义

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 2 的评审（Minor 4）+ 实现者顾虑 2
- **位置**：`internal/gateway/server.go` 的 `s.recordUsage(ctx, r, 0, false, ge.kind)`
- **事实**：「策略拒绝」记成 `invalid_request_error`（在 OpenAI 语义里是「参数不合法」）、
  「额度耗尽」记成 `rate_limit_error`（在 OpenAI 语义里是「网关限流」）。
  库内**不会歧义**（网关自己限流那条路**根本不记用量**）⇒ 这两个值不会同时出现在库里。
- **为什么不是缺陷**：**方案钦定**（L6/L7：`ErrorKind` = 对外的 `error.type`；
  P4-6 已对齐过口径），且库内不歧义。
- **建议**：**P4-8 的管理面**若按 `ErrorKind` 分组统计，确认一次这两个值的含义即可。
- **状态**：todo（「策略拒绝」记成 `invalid_request_error`（在 OpenAI 语义里是「参数不合法」）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M538 · `gatewayError.cat` 的注释没写「目前只有『池里没号』那一处被标」

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 2 修复轮 1 的 scoped re-review（Minor N-2）
- **位置**：`internal/gateway/images.go` 的 `gatewayError.cat` 字段注释
- **事实**：注释解释了「为什么不用对外的 `kind`」，但没说清**现状** —— 只有池空那一处被标，
  其余构造点留零值 `catUnknown`。将来若加 `ge.cat == catPolicyRejected` 之类的内部判据，
  **未同步补标的构造点会静默走不到**（不报错、不红）。
- **为什么不是缺陷**：**注释缺一句现状说明**，代码本身正确。
- **建议**：在注释里补一句「⚠️ 目前只有『池里没号』那一处被标；新增内部控制判据时，
  **必须给对应构造点补上**」。
- **状态**：todo（注释解释了「为什么不用对外的 `kind`」；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M539 · `token.go` 里「P4-7 要把这一组收进它的表」这句注释**已过时**

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 3 的实现者自报
- **位置**：`internal/gateway/token.go` 的常量组注释（第 18 行附近）
- **事实**：那句注释写的是**将来时**（「P4-7 要把这一组收进它的表」），
  但 P4-7 的表（`errors.go`）**早已引用**这两个常量 ⇒ 注释描述的是已经完成的事。
- **为什么不是缺陷**：**文档性过时**，不影响任何行为；参考实现是逐字给定的，
  实现者按 brief 不擅自加改是**守规矩**。
- **建议**：整分支评审时把它改成**现在时**（或删掉）。
- **状态**：todo（那句注释写的是将来时（「P4-7 要把这一组收进它的表」）；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M540 · `kindRateLimited` / `codeRateLimited` 的**归属**留在 `limiter.go`，但表在 `errors.go` 里引用它们

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 3 的实现者自报
- **位置**：`internal/gateway/limiter.go` 的常量定义 vs `internal/gateway/errors.go` 的表
- **事实**：表的 `catRateLimited` 行引用了定义在 `limiter.go` 的常量
  （与 `kindInvalidAPIKey`/`kindIPNotAllowed` 的归属方式**不一致**：那两个也在各自的写出点文件里）。
- **为什么不是缺陷**：**方案钦定**（L2：表引用既有的类别常量，**不另写字面量**）；
  同包内引用没有跨包依赖问题。
- **建议**：若要统一，可把所有 kind/code 常量都搬到一个文件（那是**独立的重构**，
  本卡不许做）—— 留给整分支评审判断值不值。
- **状态**：todo（表的 `catRateLimited` 行引用了定义在 `limiter.go` 的常量；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M541 · 同一条「为什么」被**逐字复制两份**（`token.go` 与 `errors.go`）

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 3 的评审（Minor 3）
- **位置**：`internal/gateway/token.go` 的 `kindInvalidAPIKey` 注释
  vs `internal/gateway/errors.go` 的 `kindInvalidRequest` 注释
- **事实**：两处都在解释「与 `kindInvalidRequest` 同值、但状态码不同 ⇒ 不许合并成一个常量」；
  两份副本会各自漂移。
- **为什么不是缺陷**：**brief 参考实现强制逐字照抄**（plan-mandated），不是实现走样。
- **建议**：把**权威解释**留在 `errors.go`（值的定义处），`token.go` 留一行「见 errors.go 的
  `kindInvalidRequest`」即可 —— 留给整分支评审。
- **状态**：todo（两处都在解释「与 `kindInvalidRequest` 同值、但状态码不同 ⇒ 不许合并成一个常量」；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M542 · `server.go` 里还有**三处 `"invalid_request_error"` 字面量** ⇒「唯一真源」在服务端错误路径上**尚未闭环**

- **来源卡**：[P4-7](tasks/P4-7.md) · Task 3 的评审（Minor 5）
- **位置**：`internal/gateway/server.go`（约 153 / 191 / 201 行，`writeError` 直传字符串）
- **事实**：P4-7 收口了 `limiter.go` / `openai.go` / `token.go` 的字面量，但 `server.go` 的
  三处（405 / 405 / 400）**仍是硬编码** ⇒ 将来改 `kindInvalidRequest` 的值时，`server.go` 会**静默分叉**。
- **为什么不是缺陷**：**方案 §3.7 明令本卡不许动 `server.go` 的鉴权 / 白名单 / 限流 / 参数校验
  四道门** ⇒ 不是本卡的缺陷，是本卡的**范围边界**。
- ⚠️ **评审者的部分反驳（Task 3 修复轮 1 的 scoped re-review 提出，协调方采信）**：
  上面「三处都算范围边界」的说法**只对 405 那处成立** ——
  ① `server.go:153`（405，方法不允许）**确实**被 §3.7 排除；
  ② `server.go:191` / `:201` 在 **`handleImages` 内部**，**不在** §3.7 那四道门里
     ⇒ 用「§3.7 不许动」把它们排除掉是**过度豁免**；
  ③ `catBadRequest` 的默认文案「请求不合法」与 `server.go:201` 的字面量**逐字相同**，
     而 `catBadRequest` **当前零生产调用点**（表里有行、代码里没人用）
     ⇒ 这两处是**真的**「唯一真源未闭环」，不是纯粹的边界问题。
- **建议（订正后）**：整分支评审时**先补一条方案决策**（`catBadRequest` 到底要不要留、
  `handleImages` 里的两处 400 归不归表管），**再**动手收口 ——
  **不要**直接往 `outwardTable` 里加行（那会绕过决策、把一个尚未定性的类别固化进表）。
- **状态**：todo（P4-7 收口了 `limiter.go` / `openai.go` / `token.go` 的字面量；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M543 · 配置文件「不是开关」的错误用 `%q` 回显**整行** ⇒ 行内若含明文口令，口令会进错误文本

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 1 的评审（Minor 3 的后半段）
- **位置**：`internal/cliconf/cliconf.go` 的 `ConfigFileArgs` ——
  `fmt.Errorf("配置文件 %s 第 %d 行不是开关(要以 - 开头): %q", path, lineNo, line)`
- **事实**：用户若把 `-` 漏写成 `proxy-token=明文口令`，这一行**整行**被 `%q` 回显 ⇒
  **明文口令进了错误文本**，与全局约束「错误信息里不回显凭据」**擦边**。
- **为什么不是缺陷**：**评审者明确指出「修它会改变行为」**（错误文本变了 ⇒ 可能打断既有调用点）
  ⇒ 不在本轮 Task 1 的修复范围里。
- **建议**：整分支评审时决定「错误文本里要不要回显行内容」——
  稳妥做法是**只回显开关名**（`proxy-token=…` 的 `…` 部分打码）或干脆不回显行内容。
- **状态**：todo（**必须修**：`internal/cliconf/cliconf.go` 的 `ConfigFileArgs` 用 `%q` 回显**整行**，用户若把 `-` 漏写成 `proxy-token=明文口令` ⇒ **明文口令进了错误文本**，与全局约束「错误信息里不回显凭据」擦边；**为什么可以留**：评审者已指出「修它会改变行为」（错误文本变了 ⇒ 可能打断既有调用点）⇒ 不在 P4-8 Task 1 的范围内，但**必须**由整分支评审拍板（稳妥做法：只回显开关名、把值打码，或干脆不回显行内容）；⚠️ **协调方 2026-12-04 分配**：归新卡 [X-4](tasks/X-4.md)（整枝评审拍板））

---

## M544 · `cmd/regtest` 同包里 `writeSharedConfig` 与 `writeConfig` 两个近似重复的写文件 helper

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 1 的评审（Minor 5）
- **位置**：`cmd/regtest/config_cliconf_test.go` 的 `writeSharedConfig`
  vs `cmd/regtest/config_test.go` 的 `writeConfig`（**只差文件名**）
- **事实**：同一个包、同一个测试二进制里的两个 helper，只差文件名；
  原注释的理由「避免耦合」在**同包**里站不住（同包 helper 本来就共享）。
- **为什么不是缺陷**：纯冗余，**不影响任何断言**；且 `config_test.go` **一个字都不许改**（L6）
  ⇒ 复用它不违规，但本轮选择了**不加**（评审把它定为 Minor，Minor 不进修复循环）。
- **建议**：整分支评审时二选一 —— 复用 `writeConfig`，或把它改名成更明确的
  `writeConfigFile(t, name, content)` 供两处共用。
- **状态**：todo（同一个包、同一个测试二进制里的两个 helper，只差文件名；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M545 · T48.6 的「开关个数相等」断言用 map 长度 ⇒ **看不见重名开关**

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 1 的评审（Minor 6）
- **位置**：`cmd/regtest/config_cliconf_test.go` —— `if len(got) != len(want)`
- **事实**：`got` 是 `map[string]string` ⇒ **重名开关会被 map 吃掉**。
  配置文件里同一个开关写两遍时，`len(got)` 仍然等于 `len(want)` ⇒ 这条断言**看不见**。
  当前测试用的配置文件没有重名开关 ⇒ 今天**不构成缺陷**。
- **建议**：要真的守住「不许多也不许少」，直接比 `len(fileArgs)` 与**期望切片的元素个数**，
  再逐个比对（而不是比 map 的长度）。
- **状态**：todo（`got` 是 `map[string]string` ⇒ 重名开关会被 map 吃掉；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M546 · T48.1 用 `strings.Contains(r, "config")` 判「剩下的参数里不该还有 config」⇒ 将来加 `-config-dir` 会平白红一次

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 1 的评审（Minor 7）
- **位置**：`internal/cliconf/cliconf_test.go` 的 `TestSplitConfigArg`
- **事实**：子串判据对**无关参数**（`-config-dir`、`-list-configs`）会误报
  ⇒ 将来有人加这类开关，这条测试会**平白红**一次，然后被人「顺手改宽」⇒ 判据就彻底废了。
- **建议**：改成精确判据 ——
  `r == "-config" || r == "--config" || strings.HasPrefix(r, "-config=") || strings.HasPrefix(r, "--config=")`。
- **状态**：todo（子串判据对无关参数（`-config-dir`、`-list-configs`）会误报；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M547 · `config/regtest.example.conf` 的格式说明仍写着「和命令行完全一样」

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 1 修复轮 1 的 scoped re-review（out-of-scope 观察）
- **位置**：`config/regtest.example.conf:5` —— 「格式:一行一个开关,**和命令行完全一样**(写成 -开关=值)」
- **事实**：本解析器**只认 `-开关=值`**；flag 包还支持 `-开关 值`（空格分隔），
  而配置文件里不支持 ⇒ 写错时的报错（「flag provided but not defined」）**完全不指向真正原因**。
  ⇒ 「完全一样」是**误导性文案**。
- **为什么本卡不改**：该文件在 P4-8 方案 §3.7 的 **不许改清单**里 ⇒ 本卡无权动它。
  （同一措辞在 `internal/cliconf` 的包文档与 `config/gateway.example.conf` 里**已在本卡订正**。）
- **建议**：整分支评审时把 `config/regtest.example.conf` 的措辞与
  `internal/cliconf` 的包文档**对齐**（写成「与命令行用同一个开关名」+ 补「只认 `-开关=值`」）。
- **状态**：todo（本解析器只认 `-开关=值`；flag 包还支持 `-开关 值`（空格分隔）；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M548 · `TestUsageRecordedForTokenID` 没有 `defer closeAll()` ⇒ `t.Fatalf` 提前退出时三个库还开着

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 2 的评审（Minor 3）
- **位置**：`cmd/gateway/main_test.go` 的 `TestUsageRecordedForTokenID`
- **事实**：只在读完用量后显式调了一次 `closeAll` ⇒ 若前面的 `t.Fatalf` 提前退出，
  三个 SQLite 连接仍开着 ⇒ Windows 上 `t.TempDir()` 的清理会失败 ⇒
  在真实失败之上再叠一层「临时目录删不掉」的噪声，**掩盖真正的原因**。
- **建议**：`buildTestServer` 之后立刻 `defer closeAll()`，保留后面那次显式调用
  （`closeAll` 忽略错误，重复关闭无害）。
- **状态**：todo（只在读完用量后显式调了一次 `closeAll` ⇒ 若前面的 `t.Fatalf` 提前退出；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M549 · `runServe` 的 `stdout` 参数完全没用 ⇒ 签名有误导性

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 2 的评审（Minor 5）
- **位置**：`cmd/gateway/main.go` 的 `runServe`
- **事实**：`run` 的统一签名是 `(ctx, cmd, stdout, stderr)`，但 `serve` 只有 `stderr` 生效
  ⇒ 读代码的人会以为 `serve` 会往 stdout 写东西。
- **建议**：在注释里点一句「`serve` 不写 stdout」；或让 `runServe` 真的用 stdout（例如起服务时打一行地址）。
- **状态**：todo（`run` 的统一签名是 `(ctx, cmd, stdout, stderr)`；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M550 · 子命令名校验在 `fs.Parse` 之后 ⇒ `gateway fly -bogus` 先报 flag 错误

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 2 的评审（Minor 6）
- **位置**：`cmd/gateway/main.go` 的 `parseCommand`
- **事实**：未知子命令 + 未知开关同时出现时，先报 flag 错误而不是「未知子命令」。
  ⚠️ 这是**方案参考实现的原样行为**，不算实现缺陷。
  （`gateway token bogus` 那半边由 Task 3 的 `runToken` 兜住。）
- **建议**：若要改，先摘子命令再 parse（顺序调整）—— 但那会动 `parseCommand` 的行为，**须先改方案**。
- **状态**：todo（未知子命令 + 未知开关同时出现时，先报 flag 错误而不是「未知子命令」；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M551 · `exitCode` 的 `flag.ErrHelp` 分支没有用例（`-h` 的退出码 2 未被钉住）

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 2 的评审（Minor 8）
- **位置**：`cmd/gateway/main.go` 的 `exitCode`
- **事实**：L16 定的是「没给子命令 ⇒ 退出码 2」，那条有用例；
  但 `-h` 走 `flag.ErrHelp` 分支也返回 2 ⇒ **这一条没有用例钉住**。
- **建议**：补一条 `exitCode([]string{"-h"}, &buf) == 2` 即可。
- **状态**：todo（L16 定的是「没给子命令 ⇒ 退出码 2」，那条有用例；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M552 · Task 2 报告里的用例计数不准（写 18 个，实际 16 个顶层 + 7 个子用例）

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 2 的评审（Minor 9）
- **位置**：`docs/orchestration/reports/P4-8-task2-report.md` §一 与 §4.3
- **事实**：报告写「18 个用例」，`-v` 输出实际是 **16 个顶层用例 + 7 个子用例**
  （报告 §二 的表格里列的也正好是 16 个函数名）。
  ⚠️ **不影响结论** —— 但「不信报告」原则下值得记一笔（报告数字与实际对不上时，
  其它数字也要重新核）。
- **建议**：整分支评审时把报告里的计数改成实际值。
- **状态**：todo（报告写「18 个用例」，`-v` 输出实际是 16 个顶层用例 + 7 个子用例；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M553 · `browserfp.Templates()[0].ID` 在模板库被清空时会 panic，而不是给出清晰失败

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 2 修复轮 1 的 scoped re-review（Minor 1）
- **位置**：`cmd/gateway/main_test.go` 的 `insertAccount`
- **事实**：`Templates()` 返回空切片时，`Templates()[0]` 是 **index out of range panic** ⇒
  测试**当场崩**，而不是给出一句「模板库是空的」这类能指认原因的失败。
  ⚠️ 今天模板库有 12 条 ⇒ 触发不了。
- **建议**：取之前先 `tpl := browserfp.Templates(); if len(tpl) == 0 { t.Fatalf("指纹模板库是空的") }`。
- **状态**：todo（`Templates()` 返回空切片时；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M554 · Task 2 修复轮 1 报告里的用例计数也不准（写 16，实际 17 个顶层用例）

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 2 修复轮 1 的 scoped re-review（Minor 2）
- **位置**：`docs/orchestration/reports/P4-8-task2-fix1-report.md` §1 与 §4.3
- **事实**：报告自称「**16 个**顶层用例 + 7 个子用例」，但它自己贴的 `-v` 输出与实际文件
  （`grep -c "^func Test"` = **17**）都是 **17** 个顶层用例。
  ⚠️ 与 **M552**（Task 2 报告写 18）**同族** —— 两份报告的计数都与实际对不上。
- **建议**：整分支评审时把两份报告的计数改成实际值（`cmd/gateway/main_test.go` = 17 个顶层用例 + 7 个子用例）。
- **状态**：todo（报告自称「16 个顶层用例 + 7 个子用例」；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M555 · T48.29 只钉了 `-addr` 一个开关的覆盖方向，布尔开关未单独钉

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 2 修复轮 1 的 scoped re-review（Minor 3）
- **位置**：`cmd/gateway/main_test.go` 的 `TestCommandLineOverridesConfigFile`
- **事实**：覆盖方向的机制对**所有**开关通用（flag 包同名的开关，后者覆盖前者），
  但用例只钉了 `-addr`（字符串）。**布尔开关**（文件里 `-require-token=false` + 命令行 `-require-token=true`）没单独钉。
  ⚠️ 实现者已在报告里自陈这条。
- **建议**：补一条布尔开关的用例（`parseCommand` 走 `flag.BoolVar` ⇒ 文件里的 `false` 被命令行的 `true` 覆盖）。
- **状态**：todo（覆盖方向的机制对所有开关通用（flag 包同名的开关；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M556 · Task 3 的测试失败消息把**明文 secret** 原样打进测试输出

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 3 的评审（Minor 1）
- **位置**：`cmd/gateway/token_test.go`（T48.18 / T48.19 / T48.20 那几条的 `t.Fatalf`）
- **事实**：失败消息形如 `t.Fatalf("stderr 不该有内容: %q", stderr)` ⇒ 会把 `secret: <明文>` 打进 CI 日志。
  ⚠️ 那是个**每次运行随机生成**的测试令牌、落在临时库里 ⇒ **不是真实凭据、没有现实暴露面**；
  但与仓库全局约束「**错误信息里不回显凭据**」的**字面**读法相悖 ⇒ 记一笔。
- **建议**：失败消息里把 secret 换成长度/前缀占位（如 `secret[:4]…(len=43)`）。
- **状态**：todo（失败消息形如 `t.Fatalf("stderr 不该有内容: %q", stderr)` ⇒ 会把 `secret: <明文>` 打进 C…；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M557 · Task 3 的测试把开库逻辑抄了一遍，没走生产的 `openTokenStore`

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 3 的评审（Minor 2）
- **位置**：`cmd/gateway/token_test.go` 的 `openTokenSvc`（把 `dsnWithPath` + `token.OpenSQLite` 又抄了一遍）
- **事实**：同一个 package `main` 里已经有 `main.go` 的 `openTokenStore` ⇒ 测试**绕开了生产真正用的开库路径**
  ⇒ 将来生产那处改了，测试**测不到**。
- **建议**：直接调 `openTokenStore(path)`。
- **状态**：todo（同一个 package `main` 里已经有 `main.go` 的 `openTokenStore` ⇒ 测试绕开了生产真正用的开库路径；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M558 · Task 3 的测试用 `io.Discard` 接 flag 的输出 ⇒ 解析失败时看不到 flag 的报错细节

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 3 的评审（Minor 3）
- **位置**：`cmd/gateway/token_test.go` 里的 `parseCommand(full, io.Discard)`
- **事实**：`parseCommand` 的第二个参数就是 flag 包的输出目标 ⇒ 传 `io.Discard` ⇒
  解析失败时 `t.Fatalf` 只剩一个 `err`，**看不到 flag 打印的用法/报错细节**。
- **建议**：接一个 `bytes.Buffer`，失败时一并打印。
- **状态**：todo（`parseCommand` 的第二个参数就是 flag 包的输出目标 ⇒ 传 `io.Discard`；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M559 · 黑盒用例抓不到「令牌创建绕过了 `token.Service`」这件事本身

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 3 的评审（Minor 4；**评审者已实测确认**）
- **事实**：把 P48-M7 换成**「绕得对」**的版本（自己算 `token.HashSecret(secret)` 再落库）⇒
  `go test ./cmd/gateway/` **全绿** ⇒ **黑盒用例抓不到「绕过了 Service」本身**。
  ⇒ 唯一的防线是存储层的 `isSecretHash` 守卫（能挡住「明文直接进 `SecretHash`」那种）
  **加上代码评审**（`cmd/gateway/token.go` 顶部的注释写明了这条规则）。
  ⚠️ 将来有人「顺手优化」绕开 Service ⇒ **测试不会红**。
- **建议**：将来给 `token.Service` 加一个**注入缝**（把「怎么造 secret / 怎么算哈希」抽出来可替换），
  或加一条**结构性检查**（例如断言 `token.go` 里没有直接调 `store.Create`）。
- **状态**：todo（把 P48-M7 换成「绕得对」的版本（自己算 `token.HashSecret(secret)` 再落库）；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M560 · `token.go` / `import.go` 的顶部注释紧挨 `package main` ⇒ 变成第二段**包注释**

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 4 的实现者顾虑 #1
- **位置**：`cmd/gateway/token.go` 第 1~4 行、`cmd/gateway/import.go` 第 1~4 行
  （那几行注释**直接贴在** `package main` **上面** ⇒ go/doc 把它当成**包注释**）
- **事实**：`cmd/gateway` 现在有**三个**文件各带一段「贴在 `package main` 上面的注释」
  （`main.go` / `token.go` / `import.go`）⇒ `go doc` 只会显示其中一段（取 `main.go` 的），
  另外两段的意图在包文档里**看不见**。
  `go build` / `go vet` / `gofmt` **全绿**（不是编译问题）⇒ 只是**文档可读性**问题。
- **建议**：在**两个**文件里把那几行注释与 `package main` 之间**加一个空行**
  ⇒ 变回普通文件注释 ⇒ 各自的文件意图在源码里仍然可见。
  ⚠️ `cmd/gateway/import.go` 与 `cmd/gateway/token.go` 都是**逐字照抄方案 §3.5 / §3.4** 的 ⇒
  要改就得**先改方案**（同 P4-8 的「先订正方案，再修代码」规矩）。
- **状态**：todo（`cmd/gateway` 现在有三个文件各带一段「贴在 `package main` 上面的注释」；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

---

## M561 · `-proxy-token` 走命令行 ⇒ 会被 `ps` 看到

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 4 的实现者顾虑 #3
- **位置**：`cmd/gateway/main.go` 的 `registerFlags` 里 `-proxy-token`
- **事实**：命令行参数在同机的 `ps` 里**对所有用户可见** ⇒ 代理口令不该走命令行。
  `config/gateway.example.conf` **已经演示了正确写法**（配置文件里写 `${NAME}` 展开），
  但**没有任何地方强制**这件事。
- **建议**：① 手册里明确推荐配置文件写法（**已落进 [P4-11](tasks/P4-11.md) 的「坑」**）；
  ② 将来可考虑「命令行给了 `-proxy-token` 就打一条警告」。
- **状态**：todo（`-proxy-token` 走命令行 ⇒ 会被 `ps` 看到 ——**为什么可以留**：P4-11 的手册**已明确推荐配置文件写法**（这条义务已落进 P4-11 的「坑」）⇒ 这是「命令行传参 = 进程列表可见」这一 OS 级固有面、不是代码缺陷；改成「只支持文件 / 环境变量」是**接口设计变更** ⇒ 需人拍板，合入后处理）

---

## M562 · **账号导入文件的字段格式没有任何文档**

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 4 的实现者顾虑 #2
- **位置**：`internal/pool/import.go` 的 `ImportRecord`（JSON 标签是唯一事实源）
- **事实**：P4-8 的卡片「不许改清单」里**没有 `docs/`** ⇒ 运维**没有任何地方**能查到
  一行 JSONL 该写哪些字段 ⇒ 只能去读 Go 源码。
- **处置**：**已落成独立卡片 [P4-11](tasks/P4-11.md)**（网关的运维手册）⇒ 本条**不在整分支评审里改**。
- **状态**：accepted（P4-8 的卡片「不许改清单」里没有 `docs/` ⇒ 运维没有任何地方能查到；**为什么现在不用改**：不涉及安全 / 正确性，收益低于成本 ⇒ 接受现状）

---

## M563 · `runImport` 的 `stderr` 形参**完全没用**

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 4 的实现者顾虑 #5
- **位置**：`cmd/gateway/import.go` 的 `func runImport(ctx context.Context, cmd *command, stdout, stderr io.Writer) error`
- **事实**：`stderr` **在整个函数体里没被引用** ⇒ 签名有误导性
  （看签名会以为导入过程会往 stderr 写东西，其实所有错误都走返回值）。
  与 **M549**（`runServe` 的 `stdout` 没被用）**同款**。
- **建议**：要么真的用它（比如把「导入文件里没有记录」这类**警告**写到 stderr），
  要么把形参去掉。
- **状态**：todo（`stderr` 在整个函数体里没被引用 ⇒ 签名有误导性；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M564 · `打开导入文件: %w` 的错误文本里**带着文件路径**

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 4 的实现者顾虑 #6
- **位置**：`cmd/gateway/import.go` 的 `fmt.Errorf("打开导入文件: %w", err)`
- **事实**：`%w` 里是 `os.Open` 的错误 ⇒ **含完整路径**。
  若运维把导入文件命名为 `alice@example.invalid.jsonl`（**用邮箱命名是很自然的事**）
  ⇒ 文件不存在时**邮箱就进了错误文本** ⇒ 与全局约束「错误信息里不回显凭据」**擦边**。
  （导入器**自己**的报错是干净的：只有行号、没有邮箱。）
- **建议**：路径不进错误文本，或只保留**文件名**、或对路径做脱敏。
  ⚠️ 本条**要改 `cmd/gateway/import.go`**（逐字照抄方案 §3.5 的文件）⇒ 要改得**先改方案**。
- **状态**：fixed（commit `57e3a8e` —— `cmd/gateway/import.go` 的错误文本**不再带路径**（取 `*fs.PathError` 的底层原因重包），且 `errors.Is(err, fs.ErrNotExist)` **仍成立**）

---

## M565 · `import.go` 的「import 需要 -file」守卫分支**零覆盖** + 测试注释引用了一条不存在的用例

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 4 的评审（Minor 2）
- **位置**：`cmd/gateway/import.go:21-23` 的
  `if strings.TrimSpace(cmd.opts.importFile) == "" { return errors.New("import 需要 -file") }`
  ；`cmd/gateway/import_test.go:74-82` 的注释
- **事实**：方案 §5.5 **没有要求**这条用例 ⇒ 实现者照做的 ⇒ **那条守卫分支一次都没被执行过**。
  连带：`import_test.go` 的注释写着「「-file 没给」那条用例就绕过了 `registerFlags`」——
  而**文件里根本没有**那条用例 ⇒ **注释指向一个不存在的东西**。
- **建议**：补一条用例（`-file` 为空 ⇒ 断言错误含「import 需要 -file」），
  并把那条注释改成指向真实存在的用例。
  ⚠️ 补用例 = 改 `cmd/gateway/import_test.go` ⇒ **进整枝评审的修复窗口**（不是本卡的 Minor 修复循环）。
- **状态**：todo（方案 §5.5 没有要求这条用例 ⇒ 实现者照做的 ⇒ 那条守卫分支一次都没被执行过；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M566 · 没覆盖「给了 `-proxy-sticky` 但记录**自带** `proxy_url`」时的优先级

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 4 的评审（Minor 3）
- **位置**：`cmd/gateway/import_test.go` 的 T48.25 / T48.26
- **事实**：`internal/pool/import.go` 的 `prepare` 里是
  「记录自带 `proxy_url` ⇒ **直接用它**；没有才向分配器要」⇒
  **记录自带优先于分配器**这条规则**没有任何用例钉它** ⇒
  将来有人把顺序改反（改成「有分配器就用分配器」）⇒ 不会红。
- **建议**：补一条用例：给了 `-proxy-sticky` **且**记录自带 `proxy_url` ⇒ 断言库里落的是**记录自带的那条**。
- **状态**：todo（`internal/pool/import.go` 的 `prepare` 里是；**为什么可以留**：属测试 / 契约层面的补强，不影响生产正确性 ⇒ 合入后由整分支评审一并补）

---

## M567 · T48.28 的错误文本**没有查邮箱泄漏**

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 4 的评审（Minor 4；**评审者已核实实际不泄漏**）
- **位置**：`cmd/gateway/import_test.go:372-393`（T48.28）
- **事实**：T48.28 只断言了错误文本含「第 2 条」，**没做逐字节的邮箱排查**。
  评审者已核实 `pool.ErrEmailExists` 的文案是「邮箱已存在」、
  `internal/pool/import.go:138` 是「第 %d 条记录写入失败: %w」⇒ **实际不会泄漏**；
  但**约束本身没有钉子** ⇒ 将来存储层的错误文案一改就可能漏。
- **建议**：在 T48.28 里补一条逐字节断言：错误文本**不含**那条记录的邮箱。
- **状态**：todo（T48.28 只断言了错误文本含「第 2 条」，没做逐字节的邮箱排查；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

---

## M568 · `main.go` 的注释说「各分支的实现在**各自的文件**里」，但 `runServe` 就在 `main.go`

- **来源卡**：[P4-8](tasks/P4-8.md) · Task 4 的评审（Minor 5）
- **位置**：`cmd/gateway/main.go:261-263`（Task 4 获准改写的那段注释）
- **事实**：注释写着「各分支的实现在各自的文件里 —— runServe / runToken / runImport」，
  而 **`runServe` 就在 `main.go:374`** ⇒ 注释**与事实不符**。
- **建议**：改成「runServe 在本文件，runToken 在 `token.go`，runImport 在 `import.go`」。
- **状态**：todo（注释写着「各分支的实现在各自的文件里 —— runServe / runToken / runImport」；**为什么可以留**：属纯文档 / 措辞 / 测试卫生问题，不改变任何运行时行为 ⇒ 合入后由整分支评审一并订正）

## M569 · `runWorker` 进循环前不检查 ctx ⇒ 停机会多跑一整轮

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 569）
- **位置**：`cmd/gateway/worker.go:194-209`
- **事实**：循环体第一件事就是 `sweep(opCtx)`，**没有先看 `ctx.Err()`** ⇒ 停机若落在「worker 刚起来、第一轮还没跑完」的窗口里，三个 worker 仍会**跑完第一整轮**（额度那一路 = 全量账号 × `quota-delay`，**还可能真的打出上游请求**）；且 `select` 在 `ctx.Done()` 与 ticker 同时就绪时**可能选中 ticker**。
- **建议**：循环体开头加一句 `if ctx.Err() != nil { return }`。⚠️ **改这里会让 §6.1 的 P49-M4 锚点命中数从 1 变成 2** ⇒ 若采纳**必须同步改卡片 §6.1 的 M4 锚点**（评审者建议留到下一张卡，别在 Task 2 里顺手改 `worker.go`）。
- **状态**：todo（循环体第一件事就是 `sweep(opCtx)`，没有先看 `ctx.Err()` ⇒ 停机若落在「worker 刚起来、第一轮还没跑完」的…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M570 · `Stop()` 在 drain 到点后留下一个等 `wg` 的 goroutine

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 570）
- **位置**：`cmd/gateway/worker.go:164-174`
- **事实**：drain 到点后 `Stop()` 直接返回，但 `go func(){ g.wg.Wait(); close(done) }()` 还在等 ⇒ 长跑进程里会攒 goroutine；`Stop()` 也没有幂等保护（重复 `cancel()` 无害但没标注）。
- **建议**：注释里点明「这个 goroutine 会等到 worker 真结束为止」；或换个不靠额外 goroutine 的写法。
- **状态**：todo（drain 到点后 `Stop()` 直接返回，但 `go func(){ g.wg.Wait(); close(done) }()` 还在…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M571 · `Stop()` 与三个 report 回调都没有 nil `logger` 保护

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 571）
- **位置**：`cmd/gateway/worker.go:173`、`:276`、`:291`、`:307`
- **事实**：`startWorkers` 收了 `*log.Logger` 但不校验 ⇒ 传 nil 时**第一次 sweep 就 panic**。
- **建议**：`startWorkers` 里 `if logger == nil { logger = log.New(io.Discard, "", 0) }`（或在参数注释里写死「不许 nil」）。**Task 2 一定传非 nil 的 logger ⇒ 现实风险低。**
- **状态**：todo（`startWorkers` 收了 `*log.Logger` 但不校验 ⇒ 传 nil 时第一次 sweep 就 panic；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M572 · `deps.store == nil` 挡不住 typed-nil

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 572）
- **位置**：`cmd/gateway/worker.go:217`
- **事实**：接口的 nil 检查对 `(*poolsqlite.Store)(nil)` 这类「有类型但值为 nil」无效 ⇒ fail-fast 失效（后续在别处 panic）。
- **建议**：用反射判，或让调用方保证。**Task 1 不必处理。**
- **状态**：todo（接口的 nil 检查对 `(*poolsqlite.Store)(nil)` 这类「有类型但值为 nil」无效 ⇒ fail-fast 失效…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M573 · sweep panic 时 `cancelOp()` 不会执行

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 573）
- **位置**：`cmd/gateway/worker.go:195-197`
- **事实**：`cancelOp()` 在 `sweep` 返回之后才调；sweep panic ⇒ 这个 timer 要等到超时才释放 ⇒ 泄漏一个 timer。
- **建议**：把 `cancelOp()` 放进迭代内的 `defer`（每次迭代一个闭包）。
- **状态**：todo（`cancelOp()` 在 `sweep` 返回之后才调；sweep panic ⇒ 这个 timer 要等到超时才释放 ⇒ 泄漏一个 t…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M574 · 测试里有三处「只写不读」的字段

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 574）
- **位置**：`cmd/gateway/worker_test.go:42-43`、`:78-84`
- **事实**：`fakeProber.resetAt` / `fakeProber.calls` / `fakeRefresher.err` 没有读者 ⇒ 后人以为「探针调用次数」可断言，其实没有 `Calls()` 方法。
- **建议**：删掉这些字段，或补上 `fakeProber.Calls()` 并在 T49.2 里断言「探针只被调 1 次」（与 T49.1 对称）。
- **状态**：todo（`fakeProber.resetAt` / `fakeProber.calls` / `fakeRefresher.err` 没有读者 ⇒…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M575 · 邮箱拼法太巧

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 575）
- **位置**：`cmd/gateway/worker_test.go:603`
- **事实**：`"ops" + string(rune('1'+i)) + "@example.invalid"` ⇒ `i>8` 时会拼出奇怪字符。
- **建议**：改成 `fmt.Sprintf("ops%d@example.invalid", i+1)`。
- **状态**：todo（`"ops" + string(rune('1'+i)) + "@example.invalid"` ⇒ `i>8` 时会拼出奇怪字符；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M576 · T49.11 的断言靠解析中文日志文案（测试与日志措辞耦合）

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 576）
- **位置**：`cmd/gateway/worker_test.go:647-663`（`firstRefreshCandidates`）
- **事实**：这是 Task 1 **唯一**能观测「一轮候选数」的地方（`startWorkers` 不把报告交出来）⇒ 只能解析 `"续期巡检: 候选 "` 这个字面量 ⇒ 一旦有人改了日志措辞（行为没变），T49.11 会莫名其妙地红。
- **建议**：在注释里点明这层耦合；更稳的做法是让 `startWorkers` 多返回一个可测缝（例如交出最后一次报告），**但那会改 §3.1 的逐字实现 ⇒ 要改就得先改卡片**。
- **状态**：todo（这是 Task 1 唯一能观测「一轮候选数」的地方（`startWorkers` 不把报告交出来）⇒ 只能解析 `"续期巡检: 候选 "`…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M577 · brief 说「不许裸 `time.Sleep`」，测试里有两处 `time.Sleep(10ms)`

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 577）
- **位置**：`cmd/gateway/worker_test.go:192`（`waitFor` 助手内部）、`:399`（T49.5 的「计数不再涨」检查）
- **事实**：字面上与 brief Step 1 的「⚠️ 一律用带超时的等待（L12）—— 不许裸 `time.Sleep`」有出入。**实质上不违反 L12**：两处都在**有上界**的循环里（`waitFor` 有 deadline；T49.5 用 `deadline := time.Now().Add(300ms)` 兜着）⇒ 变异卡死时红成断言失败而不是挂死。
- **建议**：把「这两处 sleep 在有界循环里，不违反 L12」写进注释（T49.5 那处没有）。
- **状态**：todo（字面上与 brief Step 1 的「⚠️ 一律用带超时的等待（L12）—— 不许裸 `time.Sleep`」有出入；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M578 · T49.8 的失败形态是「整个测试进程 panic」而不是「这一条用例红」

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 578）
- **位置**：`cmd/gateway/worker_test.go:470-484`
- **事实**：`time.NewTicker(0)` 的 panic 发生在 **worker goroutine 里** ⇒ Go 的 goroutine panic 会**打死整个测试二进制** ⇒ 将来若有一条针对 L8（零值兜底）的变异，红的会是整个测试进程 ⇒ 与 §6.2「变异不许是 panic」的取向相冲。
- **建议**：测试里显式 `recover()` 后断言，或改成直接断言 `workerParams{}.normalize()` 的返回值（纯函数，好断言）。**当前没有针对 L8 的变异 ⇒ 不影响本轮结论。**
- **状态**：todo（`time.NewTicker(0)` 的 panic 发生在 worker goroutine 里 ⇒ Go 的 goroutine pa…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M579 · `Stop()` 的两条分支没有用例覆盖

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 579）
- **位置**：`cmd/gateway/worker.go:161-163`（`g == nil` 早退）、`:172-173`（drain 到点打日志）
- **事实**：T49.8 调了 `g.Stop()`，但 worker 很快就收尾 ⇒ drain 超时那条**永远走不到** ⇒ 「后台 worker 没在 X 内收尾,继续关库」这条日志路径无覆盖；`Stop(nil)` 也没覆盖。
- **建议**：不阻塞（卡片没要求）；若要覆盖，加一条「用一个卡死的 sweep + 极小 drain」的用例（记得用带超时的等待）。
- **状态**：todo（T49.8 调了 `g.Stop()`，但 worker 很快就收尾 ⇒ drain 超时那条永远走不到 ⇒ 「后台 worker 没在 X…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M580 · 卡片 §6.1 的 M4 措辞没点明「两处必须一起改」

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 580）
- **位置**：卡片 `docs/orchestration/tasks/P4-9.md` §6.1 的 P49-M4 行
- **事实**：评审者实测**只改一半 ⇒ 全绿** ⇒ 后来人只改一半会得到「变异不红」的假象，误判成实现有问题。
- **建议**：在该行补一句「⚠️ 只改其中一处 ⇒ 循环仍然会退出 ⇒ 任何用例都不会红」。
- **状态**：fixed（2026-12-03 协调方在方案的 §6.1 就地补上「⚠️ 只改其中一处 ⇒ 循环仍然会退出 ⇒ 任何用例都不会红」这一句，并重新逐字内联回卡片）

## M581 · 实现者报告的 §五·1 顾虑已被卡片订正消解，但报告没回填

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 1 的评审（Minor 581）
- **位置**：`docs/orchestration/reports/P4-9-task1-report.md:194-206`
- **事实**：报告里那条「⚠️【要 Task 2 配合】两个常量放哪儿」读起来像**待办**；而卡片 §3.2.1 已订正成「**不许在 `main.go` 里再声明一遍**」⇒ 照报告的旧文字去 Task 2 会**重复声明** ⇒ 编译不过。
- **建议**：协调方在报告里补一句「已由卡片 §十 第二轮订正 ⇒ 保留 `worker.go` 这一份，`main.go` 不许再声明」。
- **状态**：fixed（2026-12-03 协调方已在 `docs/orchestration/reports/P4-9-task1-report.md` 回填「已由卡片 §十 第二轮订正 ⇒ 保留 `worker.go` 这一份，`main.go` 不许再声明」）

## M582 · 假续期器**完全忽略 ctx**，而注释的措辞超出了它实际证明的范围

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 的评审（Minor 1）
- **位置**：`cmd/gateway/worker_test.go:667-669`（注释）、`:690-703`（`wireRefresher.RefreshTokens`）
- **事实**：假续期器的 `<-r.release` **不看 `ctx.Done()`**，注释却写「停机的 cancel 不该打断它 ⇒ 这就是要观察的现象」。**实证**：把 `worker.go` 的 `context.WithTimeout(context.WithoutCancel(ctx), timeout)` 换成 `context.WithTimeout(ctx, timeout)`（P49-M5）后，**T49.12 仍然全绿**（红的是 T49.6）⇒ 这条用例**证不了 L2/L3**。
- **建议**：要么把注释改成「假续期器故意忽略 ctx ⇒ 这里只用来造时序；『在飞的那一轮不被取消』由 T49.6 钉」；要么让假续期器**尊重 ctx**（`<-r.release` 与 `<-ctx.Done()` 竞速）—— 后者能在接线层多钉一层。
- **状态**：todo（假续期器的 `<-r.release` 不看 `ctx.Done()`，注释却写「停机的 cancel 不该打断它 ⇒ 这就是要观察的现象」；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M583 · T49.12 只证「交出来的库是同一个库文件」，没证「是同一个连接对象」

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 的评审（Minor 2）
- **位置**：`cmd/gateway/worker_test.go:811-849`
- **事实**：① 若 `buildServer` 另开一个连到**同一文件**的连接（L9 说的「两个写者」），这条断言**照样绿**；② `store == nil` 只挡 untyped nil，挡不住 typed-nil（`(*poolsqlite.Store)(nil)`）。
- **建议**：补一条 `store == capture.get()`（**指针相等**）——那才真的钉住「worker 用的就是网关自己开的那一个」；typed-nil 本仓当前不会产生，风险低。
- **状态**：todo（① 若 `buildServer` 另开一个连到同一文件的连接（L9 说的「两个写者」），这条断言照样绿；② `store == nil`…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M584 · SIGINT/SIGTERM **不取消** worker 的 ctx ⇒ 停机窗口里 worker 还会开新一轮

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 的评审（Minor 3）
- **位置**：`cmd/gateway/main.go:414` + `:442`（`signal.NotifyContext` 在**起完 worker 之后**才建）
- **事实**：worker 用的是**外层** ctx（`main.go:172` 传的是 `context.Background()`）⇒ 停机信号**不取消** worker 的 ctx ⇒ worker 要等 `defer workers.Stop()`（排在 `srv.Shutdown` 之后，最长 10s）才停 ⇒ 停机窗口里 worker **还会开新一轮** ⇒ 那一轮正好可能被 drain 截断 ⇒ 把「截断在飞的那一轮」的风险窗口**放宽了约 10 秒**。这是方案 §3.2.4 **逐字规定**的写法（不是实现者的自由发挥）。
- **建议**：真修法是把 `signal.NotifyContext` 提到起 worker 之前，或让 worker 用那个派生 ctx。**本卡不改**（要与 §3.2.4 逐字一致）⇒ 记给 P4-11 的手册或后续卡。
- **状态**：todo（worker 用的是外层 ctx（`main.go:172` 传的是 `context.Background()`）⇒ 停机信号不取消 wo…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M585 · `net.Listen` 失败 ⇒ 退出会等 `-worker-drain`（默认 30s）

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 的评审（Minor 4）
- **位置**：`cmd/gateway/main.go:435-437`
- **事实**：「端口被占 ⇒ 进程起不来」是**最常见的运维场景**，却会被拖成 30s 才退出 ⇒ 编排器可能误判成「卡住」而强杀（强杀 = 截断在飞的那一轮）。行为**没错**（规格要求 fail-fast）。
- **建议**：在 P4-11 的手册里写一句「监听失败时退出会等 `-worker-drain`」；或让 `Listen` 失败这条路径用更短的 drain。
- **状态**：todo（「端口被占 ⇒ 进程起不来」是最常见的运维场景，却会被拖成 30s 才退出 ⇒ 编排器可能误判成「卡住」而强杀（强杀 = 截断在飞的那一轮）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M586 · 「库关了」的判据依赖 sqlite 驱动的文案 ⇒ 文案一变就**静默假绿**

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 的评审（Minor 5）
- **位置**：`cmd/gateway/worker_test.go:759-770`（`storeClosed`）
- **事实**：判据是**错误文本里含 `closed`**（依赖 `sql: database is closed`）⇒ 文案一变 ⇒ 永远判成「没关」⇒ 这条断言**静默失效（假绿）**。方向是保守的（宁可漏判），但漏判 = 漏红。
- **建议**：换成更稳的判据（如 `errors.Is(err, sql.ErrConnDone)` / `driver.ErrBadConn`），或在注释里显式标注这条依赖 sqlite 驱动文案。
- **状态**：todo（判据是错误文本里含 `closed`（依赖 `sql: database is closed`）⇒ 文案一变 ⇒ 永远判成「没关」⇒ 这条断…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M587 · 「库还没关」那段是裸 `time.Sleep(50ms)` 的轮询

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 的评审（Minor 6）
- **位置**：`cmd/gateway/worker_test.go:911-916`
- **事实**：与 L12「一律用带超时的等待」的**字面**要求有出入。有总上界（20 次 ⇒ 1s）⇒ 不会挂死，但形式上不是 `waitFor`。仓库里已有的 `waitFor`（`worker_test.go:182`）也是 `Sleep(10ms)` 轮询 ⇒ **风格一致**。
- **建议**：记一笔即可，**不建议改**。
- **状态**：todo（与 L12「一律用带超时的等待」的字面要求有出入；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M588 · `waitForAddr` 超时 30s ⇒ 复现一条变异 ≈ 60s+

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 的评审（Minor 7）
- **位置**：`cmd/gateway/worker_test.go:891`（`waitForAddr`）
- **事实**：P49-M10 变红时，T49.12 与 T48.17 都要**各等 30s** 才红 ⇒ 复现一条变异 ≈ 60s+。有界、不算挂死（L12 合规），但复现体验偏慢。
- **建议**：可给 `waitForAddr` 一个更短的超时（网关起不来是 fail-fast，5s 足够）—— 但那是 `main_test.go` 的既有代码，本卡不许改 ⇒ 记给后续。
- **状态**：todo（P49-M10 变红时，T49.12 与 T48.17 都要各等 30s 才红 ⇒ 复现一条变异 ≈ 60s+；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M589 · 「轮次计数」其实是**每账号的调用次数**，字段名会漂

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 的评审（Minor 8）
- **位置**：`cmd/gateway/worker_test.go:692`（`r.calls++`）
- **事实**：当前库里有且只有 1 个候选号 ⇒ 「次数 == 轮次」；将来这个用例里多插一个号，计数就不再等于轮次 ⇒ 断言的**语义会漂**。
- **建议**：字段名改成 `attempts`，或在注释里点明「一个候选 ⇒ 次数 == 轮次」。
- **状态**：todo（当前库里有且只有 1 个候选号 ⇒ 「次数 == 轮次」；将来这个用例里多插一个号，计数就不再等于轮次 ⇒ 断言的语义会漂；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M590 · 额度/到期两路的周期也给了 20ms ⇒ 三个 worker 一起 20ms 打同一个 SQLite 库

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 的评审（Minor 9）
- **位置**：`cmd/gateway/worker_test.go:862-864`（`quotaInterval`/`expiryInterval`）
- **事实**：约 150 次 sweep/秒 ⇒ 纯浪费 CPU；而且额度那一路会**真的去探测**（探针恒失败）⇒ 把「轮次计数在涨」这个观测对象（续期那一路）与另外两路搅在一起。
- **建议**：这两路在用例里**根本不被断言** ⇒ 周期调大到 1s 即可（T49.12 只盯续期那一路）。
- **状态**：todo（约 150 次 sweep/秒 ⇒ 纯浪费 CPU；而且额度那一路会真的去探测（探针恒失败）⇒ 把「轮次计数在涨」这个观测对象（续期那一路）…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M591 · `useFakeWorkerDeps` **跨文件依赖** `worker_test.go` 的两个假实现

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 修复轮 1 的复评（Minor 1）
- **位置**：`cmd/gateway/main_test.go:68-87`
- **事实**：辅助函数用的 `fakeRefresher` / `fakeProber` 定义在 `cmd/gateway/worker_test.go`（同一个 package `main`）⇒ **跨文件耦合**。这是方案 Step 4 **明确要求**的（「复用 `worker_test.go` 里已有的那两个 ⇒ **不许**在 `main_test.go` 里再抄一份」），**实现是对的**，只是留痕。
- **风险**：若将来把那两个假实现挪走或改名，`main_test.go` 会编译不过（**响亮的失败**，不是静默失效）⇒ 风险可接受。
- **状态**：todo（辅助函数用的 `fakeRefresher` / `fakeProber` 定义在 `cmd/gateway/worker_test.go`…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M592 · 这个缝**没有自检** —— 将来 `runServe` 改成直接调 `defaultWorkerDeps`，`useFakeWorkerDeps` 会**静默失效**

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 修复轮 1 的复评（Minor 2）
- **位置**：`cmd/gateway/main_test.go:68-87`（与 `cmd/gateway/main.go:423` 的接线点）
- **事实**：现在的保证是「`runServe` 通过全局 `workerDepsFactory` 取依赖」⇒ 假依赖才装得上。**若将来有人把 `main.go:423` 改成直接调 `defaultWorkerDeps(...)`**，`useFakeWorkerDeps` 就**不再生效** ⇒ 而 T48.17 **仍会全绿**（账号库是空的）⇒ **静默失效**，正是本轮 Important-1 的老毛病换个姿势回来。
- **建议**：后续卡加一条断言（例：`runServe` 用的依赖的 `refresher` 类型是 `*fakeRefresher`），或让 `useFakeWorkerDeps` 装的假依赖在**被绕过时**留下可观测痕迹。
- **状态**：todo（现在的保证是「`runServe` 通过全局 `workerDepsFactory` 取依赖」⇒ 假依赖才装得上；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M593 · 两个全局替换不冲突的前提是**全包 `t.Parallel()` 为零处**

- **来源卡**：[P4-9](tasks/P4-9.md) · Task 2 修复轮 1 的复评（Minor 3）
- **位置**：`cmd/gateway/main_test.go:78-79`（`workerDepsFactory` 全局）+ `cmd/gateway/worker_test.go:874-885`（T49.12 那套替换）
- **事实**：两处都在换**同一个包级变量** `workerDepsFactory` ⇒ 「不冲突」的唯一前提是**全包没有并行测试**（本轮复评已核：`t.Parallel()` **零处**）。将来一旦引入 `t.Parallel()`，两个用例可能同时换/还原这个全局 ⇒ **互相踩** ⇒ 表现为**偶发的假红/假绿**。
- **建议**：引入并行测试**之前**先把包级 var 接线改成 per-test 注入（`runServe` 收一个 deps 参数），或给每个用例各自独立的 seam。
- **状态**：todo（两处都在换同一个包级变量 `workerDepsFactory` ⇒ 「不冲突」的唯一前提是全包没有并行测试（本轮复评已核：`t.Paral…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M594 · 缺 `-apikey` 的退出码是 **1**（不是「用法错 = 2」）—— 方案的 L11 与 §3.1 自相矛盾

- **来源卡**：[P4-10](P4-10.md) · Task 1 的评审（Minor 1）
- **位置**：`cmd/gateway/usage.go:24-27`（`return errors.New("usage 需要 -apikey")`）
- **事实（实测）**：`gw usage` ⇒ `error: usage 需要 -apikey`，**rc=1**。`exitCode` 的语义是「`errUsage` ⇒ 2，其它错 ⇒ 1」。
- **根因不在实现**：方案 §3.1 逐字写的就是 `errors.New(...)`（**不包 `errUsage`**）⇒ 实现者逐字照抄是**忠实的**；错的是方案 L11 那句「用法错 = 2」。
- **影响**：运维脚本按退出码分流（2=用法错、1=真失败）时会走错分支；不影响正确性。
- **状态**：**fixed**（2026-12-03 协调方在方案**第八轮订正**里把 L11 改成「**解析期**的用法错 = 2，**运行期**的其它错 = 1」，并写明「没给 `-apikey` 属于运行期错误 ⇒ 退出码 1，与 `token create` 缺 `-name` 同款」⇒ **代码一个字未改**）

## M595 · 「只读」命令会在**当前目录创建** `tokens.db` / `usage.db`

- **来源卡**：[P4-10](P4-10.md) · Task 1 的评审（Minor 2）
- **位置**：`cmd/gateway/usage.go:30`（`openUsageStore`）、`:36`（`openTokenStore`）—— 默认文件名是**相对路径**（`main.go:73-75`），`OpenSQLite` 是「没有就建」
- **事实（实测，空目录）**：`gw usage -apikey=…` 之后目录里多出 `tokens.db` 与 `usage.db`（WAL 副文件关库时被清掉）。**没有**写入任何业务数据（只建了空表）。
- **影响**：① 「只读」的语义在文件系统层面不成立；② 在**错的目录**里跑，得到的是「查不到这个令牌」而不是「库路径不对」，有点误导。
- **建议**：要改就动 `openUsageStore` / `openTokenStore`（**属 P4-8 地盘**）；或手册里提醒「先 `-tokens-db`/`-usage-db` 指到正确的库」。
- **状态**：todo（`gw usage -apikey=…` 之后目录里多出 `tokens.db` 与 `usage.db`（WAL 副文件关库时被清掉）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M596 · `-apikey` 落在**共享开关表**上 ⇒ 别的子命令也认它（静默忽略）

- **来源卡**：[P4-10](P4-10.md) · Task 1 的评审（Minor 3）
- **位置**：`cmd/gateway/main.go:289-290`（`registerFlags` 是一张表，注释里已写明「所有子命令共用这一张开关表」）
- **事实（实测）**：`gw token list -apikey=whatever` ⇒ **rc=0**，静默接受、静默忽略。
- **判断**：这是**既有开关表的性质**，不是本卡引入的（`-name`/`-id`/`-file` 早就如此）。但本卡新增的是一个**承载明文凭据**的开关 ⇒ 别的子命令会把它收进 `options.apiKey` 并**留在内存里**，明文还会出现在 `ps` 里。
- **建议**：治本要拦 `parseCommand` 的分命令校验（超出本卡范围）或走方案 L10 的 `${NAME}` 路线。
- **状态**：todo（`gw token list -apikey=whatever` ⇒ rc=0，静默接受、静默忽略；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M597 · 实现者报告把 T50.1 写成「**三个令牌**」—— 实现与方案都是**一个**

- **来源卡**：[P4-10](P4-10.md) · Task 1 的评审（Minor 4）
- **位置**：`docs/orchestration/reports/P4-10-task1-report.md:62`（表格的 T50.1 行）
- **事实**：`cmd/gateway/usage_test.go:92-105` 只造了**一个**令牌；方案 §五 T50.1 写的也是「造**一个**令牌 + 落 3 条用量」⇒ **报告的转述与实现/方案都不符**（实现本身没问题）。
- **建议**：报告改一行；否则下次有人照报告复现会先愣一下。
- **状态**：todo（`cmd/gateway/usage_test.go:92-105` 只造了一个令牌；方案 §五 T50.1 写的也是「造一个令牌 + 落…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M598 · 三处**测试覆盖的小缺口**（不影响当前实现的正确性）

- **来源卡**：[P4-10](P4-10.md) · Task 1 的评审（Minor 5）
- **位置**：① `cmd/gateway/usage_test.go:208` —— `exitCode(...)` 内部的 stdout 是 `os.Stdout`（`main.go:179`），**不被测试捕获**（当前这条路径必然先报错、不打 stdout ⇒ 无碍；但将来若有人在报错前多打一行统计，会**漏到终端**而测试看不见）；② `cmd/gateway/usage_test.go:262` —— T50.7 只断言「err != nil 且错误不含 secret」，**没有**断言错误确实指向用量库；③ 全卡**没有**用例断言「输出里不含令牌 id / 名字」（L4 写死「连令牌 id / 名字都不打」）⇒ 属于**将来**的回归缺口。
- **状态**：todo（三处测试覆盖的小缺口（不影响当前实现的正确性）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M599 · 手册把「worker 三行巡检日志在『网关已启动』之前」写成了**确定顺序**（实际是竞态）

- **来源卡**：[P4-11](P4-11.md) · Task 1 的评审（Minor 1）
- **位置**：`docs/gateway-ops.md:350-352`
- **事实**：三个 worker 是 **goroutine**，与 `net.Listen` / 打印并发。实测顺序是
  `续期巡检` → `网关已启动: 127.0.0.1:18099` → `到期扫描` → `额度巡检` —— **顺序不保证**。
- **影响**：运维若以为「看到『网关已启动』就说明三行巡检都打过了」，会误判。
  （同段的下一句「端口被占时那三行巡检日志照样会出现」**实测成立**，因为 goroutine 已在跑。）
- **状态**：todo（三个 worker 是 goroutine，与 `net.Listen` / 打印并发；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M600 · 两条 `-whitelist-by` 校验其实**只在 `-whitelist` 非空时**才跑

- **来源卡**：[P4-11](P4-11.md) · Task 1 的评审（Minor 2）
- **位置**：`docs/gateway-ops.md:422-428`、`:693-694`
- **事实**：`cmd/gateway/main.go:547-551` —— `resolveWhitelistBy` 与 `-require-token` 的检查
  **都在 `if items := splitList(o.whitelist); len(items) > 0` 之内**
  ⇒ **`-whitelist` 留空时这两条校验根本不执行** ⇒ `-whitelist-by=xx` 拼错但没给 `-whitelist`
  时，网关**照常启动**、不报任何错。
- **影响**：运维以为「拼错会被拦下」，实际是把白名单门整个漏掉。
- **状态**：todo（`cmd/gateway/main.go:547-551` —— `resolveWhitelistBy` 与 `-require-toke…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M601 · §10.2「对外错误体」表**漏了 4 条**

- **来源卡**：[P4-11](P4-11.md) · Task 1 的评审（Minor 3）
- **位置**：`docs/gateway-ops.md:712-727`
- **事实**：还有 404 `not_found` / `找不到该路径`（`internal/gateway/server.go:149`）、
  405 `invalid_request_error` / `该端点只支持 POST`（`server.go:153`）、
  400 `读请求体失败`（`server.go:191`）、
  400 `不支持的 response_format: "url"(只支持 b64_json)`（`internal/gateway/openai.go:178`，`code` 同样是 `null`）
  **四条没进表**。
- **影响**：调用方按表做错误分类时，这四条落到「未知」分支。
- **状态**：todo（还有 404 `not_found` / `找不到该路径`（`internal/gateway/server.go:149`）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M602 · §10.1「命令行自己的报错」表**漏了 `未知动作`**

- **来源卡**：[P4-11](P4-11.md) · Task 1 的评审（Minor 4）
- **位置**：`docs/gateway-ops.md:681-710`
- **事实**：漏了 `error: 未知动作 "xxx"(可用:create / list / revoke)`（`cmd/gateway/token.go:38-39`）。
- **影响**：`token` 动作名拼错时的文案与「未知子命令」不是同一族，表里没有 ⇒ 排查要多绕一圈。
- **状态**：todo（漏了 `error: 未知动作 "xxx"(可用:create / list / revoke)`（`cmd/gateway/token.g…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M603 · 导入错误表漏了 `第 N 条记录分配代理失败`

- **来源卡**：[P4-11](P4-11.md) · Task 1 的评审（Minor 5）
- **位置**：`docs/gateway-ops.md:301-311`、`:681-710`
- **事实**：`internal/pool/import.go:266` 的 `第 N 条记录分配代理失败: ...` 没进表。
  `-proxy-sticky` 指向的粘性网关不可达 / 探活失败时，导入会以这条报错结束（**整批回滚**）。
- **影响**：这是配了 `-proxy-sticky` 的运维最可能撞上的一条导入失败；
  表里没有 ⇒ 会误以为是「代理绑定写错了」，而不是「粘性网关探活失败」。
- **状态**：todo（`internal/pool/import.go:266` 的 `第 N 条记录分配代理失败: ...` 没进表；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M604 · 手册新加的「`code` 列有两种来源」那段，**分路径枚举漏了 `400(内容策略拒绝)`**

- **来源卡**：[P4-11](P4-11.md) · 修复轮 1 的范围复评（新引入 Minor 1）
- **位置**：`docs/gateway-ops.md` §10.2 表下那段说明
- **事实**：那段按**写出路径**分组枚举（`writeError` / `writeJSON` / `writeOutward`），
  **漏了 `400` 内容策略拒绝**那一行 —— 它也走 `writeOutward`、**也带真 code**
  （`content_policy_rejected`）。
  ⚠️ **结论句本身是对的**（真实存在的 code 仍是那五个：`invalid_api_key` / `ip_not_allowed` /
  `rate_limit_exceeded` / `content_policy_rejected` / `upstream_quota_exhausted`）
  ⇒ **属枚举不全**，不是结论错。
- **状态**：todo（那段按写出路径分组枚举（`writeError` / `writeJSON` / `writeOutward`）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M605 · 手册新写的「除 `-config` 外的开关必须写在子命令之后」对 `token` **不完整**

- **来源卡**：[P4-11](P4-11.md) · 修复轮 1 的范围复评（新引入 Minor 2）
- **位置**：`docs/gateway-ops.md` §1.1
- **事实**：`token` 还有**二级动作**，它必须**紧跟 `token` 且排在任何开关之前** ——
  实测 `gateway token -name ops create` ⇒
  `error: 未知动作 "-name"(可用:create / list / revoke)`，**退出码 1**。
  ⇒ 手册那句应改成「写在**子命令（及二级动作）之后**」。
- **影响**：运维以为「开关写在子命令后就够了」，在 `token` 上踩一次。
  （与 **M602**「§10.1 漏了『未知动作』这条文案」是同一处痛点的两面。）
- **状态**：todo（手册新写的「除 `-config` 外的开关必须写在子命令之后」对 `token` **不完整**（`token` 还有二级动作，必须**紧跟** `token` 且排在任何开关之前）——**为什么可以留**：是**手册措辞**问题、不影响程序行为 ⇒ 合入后由整分支评审把那句改成「写在**子命令（及二级动作）之后**」）

## M606 · 节点列表把 `session_id` 泄露给任意已鉴权的节点

- **来源卡**：[P5-1](P5-1.md) · Task 1 评审（Minor 1）
- **位置**：`internal/control/protocol.go:59`（`NodeInfo.SessionID`）+ `internal/control/master/server.go:133`（`handleList` 直接回 `s.reg.List()`）
- **事实**：`/control/v1/nodes` 的响应里带每个节点的 `session_id`，而该接口只要**任意一把合法密钥**就能调
  ⇒ 集群内任一节点都能看到其它节点的 `session_id`。
  ⚠️ **目前不构成冒充**（心跳还要求 `node_id` 与密钥对应，`session_id` 当不了第二因子），
  但它把「`node_id` 与密钥一致」那条校验变成了**唯一**防线。
- **影响**：一旦那条校验被改坏或漏测（**评审的 I-1 就是它零覆盖**），冒充即可成立。
- **状态**：todo（`/control/v1/nodes` 的响应里带每个节点的 `session_id`；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M607 · `draining` 不是严格终态：节点继续发心跳会被改回 `healthy`

- **来源卡**：[P5-1](P5-1.md) · Task 1 评审（Minor 2）
- **位置**：`internal/control/master/registry.go:135-140`（`Heartbeat` 里 `if req.Draining {…} else { info.State = healthy }`）
- **事实**：`Sweep` 会跳过 `draining` 的节点（终态），但 `Heartbeat` 的 else 分支**无条件**写回 `healthy`
  ⇒ 节点说过「我要下线」之后**只要还在发心跳**，状态就被翻回 `healthy`。
  按方案 D6 的字面口径这是符合的（agent 不带 `draining` 就是「我不下线了」）。
- **影响**：运维看到 `healthy` 可能误以为节点没在下线；`draining` 的语义偏弱。
- **状态**：todo（`Sweep` 会跳过 `draining` 的节点（终态）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M608 · `handleHealth` 为取一个数量走了完整的 `List()`（含排序）

- **来源卡**：[P5-1](P5-1.md) · Task 1 评审（Minor 3）
- **位置**：`internal/control/master/server.go:140`（`"nodes": len(s.reg.List())`）
- **事实**：`List()` 会先 `Sweep()` 再加锁遍历 + **排序**；而 `/control/v1/health` 只要一个计数。
- **影响**：高频探针（k8s liveness/readiness）下是纯浪费；节点多时更明显。可加一个 `Count()`。
- **状态**：todo（`List()` 会先 `Sweep()` 再加锁遍历 + 排序；而 `/control/v1/health` 只要一个计数；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M609 · `List()` / `Get()` 是「先 `Sweep()` 一次、再加锁读」两步

- **来源卡**：[P5-1](P5-1.md) · Task 1 评审（Minor 4，**评审者独立判定：无功能后果**）
- **位置**：`internal/control/master/registry.go:178-189`（`List`）、`:191-201`（`Get`）
- **事实**：`Sweep()` 自己加锁改一遍状态，`List()`/`Get()` 随后**再**加锁读一遍 ⇒ 两步之间有窗口。
  评审者的判定：状态是 `LastHeartbeat` 的**纯函数**、每次读前重算 ⇒ 读到的值**永远正确**，
  代价只是多一次加解锁与一次多余排序 ⇒ **不需要改**。
- **状态**：todo（`Sweep()` 自己加锁改一遍状态，`List()`/`Get()` 随后再加锁读一遍 ⇒ 两步之间有窗口；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M610 · `authenticate` 整体并非常量时间，注释的措辞强于实现

- **来源卡**：[P5-1](P5-1.md) · Task 1 评审（Minor 5）
- **位置**：`internal/control/master/server.go:33-35`（注释）vs `:46-50`（实现）
- **事实**：注释说「逐个用 `subtle.ConstantTimeCompare` 比对 —— 普通的字符串比较会因短路而泄露前缀长度；
  按 map 查表则比对的耗时随命中位置变化」。但实现是**线性扫描 + 命中即返回** ⇒
  ① 命中位置不同 ⇒ 耗时不同；② `ConstantTimeCompare` 在**长度不等时直接返回 0** ⇒ 泄露长度。
- **影响**：远程时序攻击不现实；问题是**注释读起来像「完全消除侧信道」**，容易误导后来人。
- **状态**：todo（注释说「逐个用 `subtle.ConstantTimeCompare` 比对 —— 普通的字符串比较会因短路而泄露前缀长度；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M611 · 协议契约测试没钉住 `metrics` 字段名

- **来源卡**：[P5-1](P5-1.md) · Task 1 评审（Minor 6）
- **位置**：`internal/control/master/server_test.go:365-431`（`TestProtocolJSONContract`）、`:423`
- **事实**：`metrics` 字段带 `omitempty` ⇒ **零值结构体序列化后根本没有这个字段**
  ⇒ 契约测试改不掉字段名照样绿 ⇒ 它想防的那种漂移恰恰防不住。
- **影响**：协议字段名漂移不会被这条测试拦住（其它字段不受 `omitempty` 影响，是好的）。
- **状态**：todo（`metrics` 字段带 `omitempty` ⇒ 零值结构体序列化后根本没有这个字段；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M612 · `registry_test.go` 里忽略 `Get` 的错误；`regOpts` 是空壳包装

- **来源卡**：[P5-1](P5-1.md) · Task 1 评审（Minor 7）
- **位置**：`internal/control/master/registry_test.go:203`（忽略 `Get` 的返回错误）、`:43-47`（`regOpts` 包装）
- **事实**：`:203` 拿 `Get` 的结果却不判错误；`regOpts` 是个不改变任何行为的空壳函数。
- **影响**：测试可读性；忽略错误会让「取不到节点」这类失败静默通过。
- **状态**：todo（`:203` 拿 `Get` 的结果却不判错误；`regOpts` 是个不改变任何行为的空壳函数；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M613 · Task 1 报告把 Task 2 / Task 3 的归属写反了（**根因在 brief，不在代码**）

- **来源卡**：[P5-1](P5-1.md) · Task 1 评审（Minor 8）
- **位置**：`docs/orchestration/reports/P5-1-task1-report.md:46-47`、`:218`、`:222`
- **事实**：brief 附六写「`cmd/control` 与 `internal/control/agent` 是 **Task 2 / Task 3** 的活」，
  而方案 §八 是 **Task 2 = agent、Task 3 = cmd/control** ⇒ **brief 写反了**，实现者照抄 ⇒ 报告也写反。
  ⇒ **不是代码缺陷、也不是实现者的错**。
- **影响**：对 Task 1 无实质影响（Task 1 两个都不做）；
  **但 Task 2 的 brief 必须用正确口径**，否则 agent 实现者会以为不归自己。
- **状态**：fixed（Task 1 报告把 Task 2 / Task 3 的归属写反了（**根因在 brief，不在代码**）⇒ 协调方在**派发 Task 2 的 brief** 里已纠正口径（「**Task 2 = agent、Task 3 = cmd/control**」），实现者已按正确口径执行 ⇒ 代码侧无需改动，报告保留历史记录）

## M614 · 请求体上限的语义是「读到的字节数」而非「请求体总长」，且「过大」与「格式错」合并成一句错误文本

- **来源卡**：[P5-1](P5-1.md) · 修复轮 1 的范围复评（新引入 Minor 1）
- **位置**：`internal/control/master/server.go:13-18`（`maxBodyBytes`）、`:82`、`:112`（两处 `MaxBytesReader`）、`:85`/`:115`（错误文案）
- **事实**：`http.MaxBytesReader` 限制的是**解码器读到的字节数**，不是请求体的总长度 ⇒
  实测「小 JSON + 10 MiB 尾巴」与「1 MiB + 1 字节合法 JSON」都返回 **200**（尾部从不进内存）。
  ⇒ **「进主控内存的字节 ≤ 1 MiB」成立（OOM 威胁确实消除）**，但客户端分不清「太大」与「格式错」。
  ⚠️ 将来可按 `*http.MaxBytesError` 判类型并回 **413**。
- **影响**：对运维无影响；对客户端脚本有影响（分不清错误原因）。残留的连接占用时长归 **Task 3** 用 `ReadTimeout`/`IdleTimeout` 兜。
- **状态**：todo（`http.MaxBytesReader` 限制的是解码器读到的字节数；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M615 · 1 MiB 是写死常量；且这 1 MiB 的 JSON 解码成 `metrics` map 后有内存放大幅度、并被**长期保留**在目录里

- **来源卡**：[P5-1](P5-1.md) · 修复轮 1 的范围复评（新引入 Minor 2；实现者顾虑 2 主动提出，与评审判断一致）
- **位置**：`internal/control/master/server.go:13-18`（常量）、`internal/control/master/registry.go:110`（`Metrics: req.Metrics` 存的是**引用**）
- **事实**：① 上限**不可注入、不可配**；② 1 MiB 的 JSON 解码成 `map[string]int64` 后内存占用可放大数十倍；
  ③ 目录里存的是 map 的**引用** ⇒ 节点换一次指标就换一份，旧的可能仍被引用。
  ⇒ **要封死得在协议层限 `metrics` 的条目数**（而不只是字节数）。
- **影响**：**超出本卡边界**（协议层改动）⇒ 评审者建议留给 **P5-2 / P5-4**。
- **状态**：todo（`internal/control/master` 的 1 MiB 上限写死不可配、且这 1 MiB 的 JSON 解成 `metrics` map 后内存可放大数十倍并被**长期保留**在节点目录里 ⇒ 要封死得在协议层限 `metrics` 的**条目数**（而不只是字节数）——**为什么可以留**：**超出本卡边界**（协议层改动）⇒ 评审者已建议留给 **P5-2 / P5-4**，合入后处理）

## M616 · 心跳响应里的心跳间隔被解析后丢弃

- **来源卡**：[P5-1](P5-1.md) · Task 2 评审（Minor 1）
- **位置**：`internal/control/agent/agent.go:158-159`（`Heartbeat` 解析了 `HeartbeatIntervalSeconds` 却不用）
- **事实**：生效间隔只来自**注册**响应（`agent.go:143-146`）；心跳响应里的间隔被丢掉。
  今天无害（主控的间隔在构造期固定，`registry.go:147`），但协议对称性上应认。
- **影响**：将来主控若按节点下发不同间隔，心跳响应里的那个会被忽略。
- **状态**：todo（生效间隔只来自注册响应（`agent.go:143-146`）；心跳响应里的间隔被丢掉；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M617 · 注册响应回显的 `NodeID` 从没被自检

- **来源卡**：[P5-1](P5-1.md) · Task 2 评审（Minor 2）
- **位置**：`internal/control/protocol.go:96-97`（注释明写「便于 agent 自检」）vs `internal/control/agent/agent.go:143-146`（只用了 `HeartbeatIntervalSeconds`）
- **事实**：agent 从不核对注册响应里回显的 `NodeID` 是不是自己。
- **影响**：多主控 / 代理误路由 ⇒ 注册与心跳落到不同主控 ⇒ 无限 404 重注册循环且**没有自检信号**。
- **状态**：todo（agent 从不核对注册响应里回显的 `NodeID` 是不是自己；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M618 · `post` 既不排空响应体、也不给解码设上限

- **来源卡**：[P5-1](P5-1.md) · Task 2 评审（Minor 4）
- **位置**：`internal/control/agent/agent.go:241-258`
- **事实**：错误分支没有 drain 响应体 ⇒ 连接不能复用；成功分支 `json.NewDecoder(...).Decode(out)` **无上限**。
  ⚠️ 主控侧已加 1 MiB 上限（见 M614），但 agent 侧读的是主控的响应。
- **影响**：高频心跳下连接复用率低；恶意/异常主控可让 agent 读大响应。
- **状态**：todo（错误分支没有 drain 响应体 ⇒ 连接不能复用；成功分支 `json.NewDecoder(...).Decode(out)` 无上限；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M619 · `Config.Metrics` 与 `Config.HTTPClient` 零覆盖

- **来源卡**：[P5-1](P5-1.md) · Task 2 评审（Minor 5）
- **位置**：`internal/control/agent/agent.go`（`Config.Metrics` / `Config.HTTPClient` 两个字段）
- **事实**：全文没有用到这两个字段的测试。
  ⚠️ `Metrics` 会被原样上报并**存进节点目录**（`protocol.go:74-75` 提醒「不许放凭据」）⇒ 这条路径值得有用例。
- **状态**：todo（`Config.Metrics` / `Config.HTTPClient` 两个字段**零测试覆盖**（`Metrics` 会被原样上报并**存进节点目录**，而 `protocol.go:74-75` 提醒「不许放凭据」）——**为什么可以留**：属覆盖缺口、不影响现有行为 ⇒ 合入后补一条用例）

## M620 · Task 2 报告里的两条「顾虑」站不住（**不是代码缺陷，是报告表述问题**）

- **来源卡**：[P5-1](P5-1.md) · Task 2 评审（Minor 6）
- **位置**：`docs/orchestration/reports/P5-1-task2-report.md` §11
- **事实**：① 「主控重启 ⇒ 重新注册风暴」被夸大 —— 每节点每次重启只多注册一次，
  注册还是按 `node_id` upsert（`registry.go:90-93`），`registry.go:4` 描述的正是**预期行为**；
  ② 「`Register` 回 404 ⇒ 退避而非重注册」不是缺陷（注册分支本来就在重试注册），
  且 `handleRegister` 只会回 200/400/401/403/405，**永远回不了 404**（`master/server.go:71-99`）。
  ⇒ **把不存在的问题写成了顾虑**，而真正会咬人的（I-2 零诊断）反倒没在报告里提。
- **影响**：报告读者会被误导去查两个不存在的问题。
- **状态**：todo（① 「主控重启 ⇒ 重新注册风暴」被夸大 —— 每节点每次重启只多注册一次；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M621 · `agent_test.go` 里两处断言偏弱：主机名没断言、构造期用例的「不含密钥」恒真

- **来源卡**：[P5-1](P5-1.md) · Task 2 评审（Minor 7）
- **位置**：`internal/control/agent/agent_test.go:492`（只断言 `NodeID != ""`，没断言等于主机名）、
  `:477-486`（构造期校验传**空** `Secret` ⇒「不含密钥」这条**恒真**、vacuous）
- **影响**：这两条断言目前证明力不足；空 `Secret` 时错误信息里本来就不可能有密钥。
- **状态**：todo（`agent_test.go` 里两处断言偏弱：主机名没断言、构造期用例的「不含密钥」恒真；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M622 · `Draining` 从没上报 ⇒ 优雅下线不会标 draining

- **来源卡**：[P5-1](P5-1.md) · Task 2 评审（Minor 9）
- **位置**：`internal/control/protocol.go:112`（`HeartbeatRequest` 支持 `Draining`）、
  `internal/control/master/registry.go:135`（主控认这个字段）、
  `internal/control/agent/agent.go:153-157`（agent **不带**它）
- **事实**：节点说「我要下线」这条语义**没有任何一方会发** ⇒ 主控只能等 TTL+Grace 才判死。
- **影响**：**Task 3 接 SIGTERM 时要知道** —— 优雅下线在目录里看不出来。
- **状态**：todo（节点说「我要下线」这条语义没有任何一方会发 ⇒ 主控只能等 TTL+Grace 才判死；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M623 · `agent_test.go` 依赖「已关闭的本地端口必然连接被拒」

- **来源卡**：[P5-1](P5-1.md) · Task 2 评审（Minor 10）
- **位置**：`internal/control/agent/agent_test.go:260-262`
- **事实**：用「关掉一个监听端口」来制造连接失败 ⇒ **极小概率**该端口被别的进程抢占 ⇒ 失败形态会变。
- **影响**：极低概率的 flaky。
- **状态**：todo（用「关掉一个监听端口」来制造连接失败 ⇒ 极小概率该端口被别的进程抢占 ⇒ 失败形态会变；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M624 · 403 子用例没把 `403` 钉进断言

- **来源卡**：[P5-1](P5-1.md) · Task 2 修复轮复评（新 Minor 1）
- **位置**：`internal/control/agent/agent_test.go:408-415`
- **事实**：断言的是「主控拒绝了请求（状态码 403）」整句，但**没有单独断言 `403` 三个数字**；
  若哪天 403 被映射到别的分支而文案几乎不变，用例抓不到。
- **影响**：证明力偏弱，不影响功能。
- **状态**：todo（断言的是「主控拒绝了请求（状态码 403）」整句，但没有单独断言 `403` 三个数字；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M625 · `Config.OnError` 的注释「404 不走这个钩子」不成立

- **来源卡**：[P5-1](P5-1.md) · Task 2 修复轮复评（新 Minor 2）
- **事实**：真正不走钩子的只有**心跳**的 404（注册路径的 404 会走 `reportError`）。
- **状态**：fixed（`Config.OnError` 的注释「404 不走这个钩子」不成立 ⇒ 方案**第五轮订正**里 §3.4 与 `internal/control/agent/agent.go` **同步**改成「**心跳的** 404 不走这个钩子」并补一句「注册路径的 404 仍会通知」（纯注释、零行为变化））

## M626 · `TrimRight` 排在判空之后 ⇒ 只由斜杠组成的地址绕过校验

- **来源卡**：[P5-1](P5-1.md) · Task 2 修复轮复评（新 Minor 3）
- **事实**：`MasterURL` 判空在前、裁斜杠在后 ⇒ 只由斜杠组成的地址能通过「非空」校验，
  裁完却变成**空地址** ⇒ 造出一个**没有主控**的 agent，之后只会拿到
  「unsupported protocol scheme」这种天书错误。
- **影响**：低 —— 运维一眼能看出地址写错了，但报错信息误导。
- **状态**：fixed（`TrimRight` 排在判空之后 ⇒ 只由斜杠组成的地址绕过校验、裁完变成**空地址** ⇒ 方案**第五轮订正**里 §3.4 与 `agent.go` **同步**改成**先裁斜杠、再判空**；新增用例 `TestAgentNewRejectsSlashOnlyMasterURL` 与变异 **P51-M15**（真红，已自证））

## M627 · ctx 取消时 `OnError` 收到一条包着 `context canceled` 的噪声通知

- **来源卡**：[P5-1](P5-1.md) · Task 2 修复轮复评（新 Minor 4）
- **事实**：优雅停机（SIGTERM ⇒ ctx 取消）时，退避等待被打断会走 `reportError`，
  于是日志里多一条「context canceled」级别的**假错误**。
- **影响**：低 —— 停机时多一行噪音。
- **状态**：todo（优雅停机（SIGTERM ⇒ ctx 取消）时；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M628 · `OnError` 回调里的 panic 未 recover

- **来源卡**：[P5-1](P5-1.md) · Task 2 修复轮复评（新 Minor 5）
- **事实**：`OnError` 是**同步**回调且在 agent 主循环里被调用 ⇒ 回调 panic 会掀翻 agent 主循环。
- **影响**：低 —— 取决于调用方写什么回调；契约里已写「必须快速返回」，但**没写「不许 panic」**。
- **状态**：todo（`OnError` 是同步回调且在 agent 主循环里被调用 ⇒ 回调 panic 会掀翻 agent 主循环；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M629 · 修复轮报告把 `agent_test.go:415` 标注成「断言错误文本里没有密钥」

- **来源卡**：[P5-1](P5-1.md) · Task 2 修复轮复评（新 Minor 6）
- **事实**：415 是 `t.Logf` 那一行，真正的断言在 408-414 ⇒ **纯标注错**，不影响代码与结论。
- **状态**：todo（415 是 `t.Logf` 那一行，真正的断言在 408-414 ⇒ 纯标注错，不影响代码与结论；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M630 · `agent.New` 只挡了「纯斜杠」这一类畸形主控地址

- **来源卡**：[P5-1](P5-1.md) · Task 2 修复轮 2/5 复评（新 Minor 1）
- **事实**：`New` 只挡了只由斜杠组成的地址；`10.0.0.1:9000`（**缺 scheme**）、
  `//host:9000`、`http://` 仍会造出一个**用不了**的 agent ⇒ 报错是
  「unsupported protocol scheme」这种天书，而不是「主控地址不合法」。
- **影响**：低 —— 属**构造期校验没做完整**，不是回退。
- **建议做法**：用 `url.Parse` 解析并校验 scheme/host（`http`/`https`），
  非法就在构造期报错。
- **状态**：todo（`agent.New` 只挡了「纯斜杠」这一类畸形主控地址（`10.0.0.1:9000` 缺 scheme、`//host:9000`、`http://` 仍会造出用不了的 agent，报错是「unsupported protocol scheme」这种天书）——**为什么可以留**：属**构造期校验没做完整**、不是回退 ⇒ 合入后按「用 `url.Parse` 校验 scheme/host」补）

## M631 · 「退出码 0」这条契约没被任何断言钉住

- **来源卡**：[P5-1](P5-1.md) · Task 3 评审（Minor 1）
- **位置**：`cmd/control/main.go:91`、`cmd/control/main_test.go:455`
- **事实**：把 `return 0` 改成 `return 1`，**整包仍然全绿** —— 测试只验证了前提（`run` 返回 nil），
  没验证结论（`exitCode` 真的返回 0）。
- **成因**：`exitCode` 自己的 ctx 来自信号、**无法注入**，所以测试绕过了它直接调 `run(ctx, …)`。
- **影响**：回归防护缺口，**不是功能缺陷**。
- **状态**：todo（把 `return 0` 改成 `return 1`；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M632 · `OnError` 同步写 stderr ⇒ stderr 卡住会把心跳循环整个卡死

- **来源卡**：[P5-1](P5-1.md) · Task 3 评审（Minor 2）
- **位置**：`cmd/control/main.go:226-228`
- **事实**：`agent.Config.OnError` 是**同步**回调、在 agent 主循环里被调用；
  `agent` 的文档明写「回调必须快速返回、不要阻塞」⇒ **stderr 写阻塞 = 心跳循环卡死**。
- **判定**：当前实现与 §3.5 的逐字参考实现**一致** ⇒ **可接受**。
- **建议**：P5-2 / P5-4 改成走带缓冲的 channel，别在 agent 的回调里直接做阻塞写。
- **状态**：todo（`agent.Config.OnError` 是同步回调、在 agent 主循环里被调用；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M633 · `-node-id` 留空时，出错行里的节点名是空的

- **来源卡**：[P5-1](P5-1.md) · Task 3 评审（Minor 3）
- **位置**：`cmd/control/main.go:227`、`cmd/control/main.go:233`
- **事实**：`agent.New` 在 `-node-id` 留空时**自己取主机名**，而 `agent.Agent` **没暴露 `NodeID()`**
  ⇒ 那行出错日志里的节点名是**空的** —— 恰恰是排障最需要节点身份的那一行没有身份。
- **修它要动 `internal/control/agent`**（本卡禁改）⇒ **上游遗留**。
- **状态**：todo（`agent.New` 在 `-node-id` 留空时自己取主机名；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M634 · `http.Server` 只有 `ReadHeaderTimeout`，没有 `IdleTimeout` / `WriteTimeout`

- **来源卡**：[P5-1](P5-1.md) · Task 3 评审（Minor 4）
- **位置**：`cmd/control/main.go:186-189`
- **事实**：慢速 body 的连接可以长期占着。
- **影响**：低 —— 默认只监听回环，风险可控；多节点部署要写 `0.0.0.0` 时才需要看这条。
- **状态**：todo（`cmd/control/main.go` 的 `http.Server` 只有 `ReadHeaderTimeout`，没有 `IdleTimeout` / `WriteTimeout` ⇒ 慢速 body 的连接可以长期占着）——**为什么可以留**：默认只监听回环、**风险可控**；多节点部署要写 `0.0.0.0` 时才需要看这条 ⇒ 合入后处理）

## M635 · 上游错误的「透传 ⇒ 退出码 1」没断言

- **来源卡**：[P5-1](P5-1.md) · Task 3 评审（Minor 5 之一）
- **位置**：`cmd/control/main.go:88`
- **事实**：`run` 返回的**非 usage 类**错误 ⇒ `exitCode` 回 **1**（这条路径**没有断言**）。
- **影响**：低。
- **状态**：todo（`run` 返回的非 usage 类错误 ⇒ `exitCode` 回 1（这条路径没有断言）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M636 · `control` 的运维手册还没写（模板不在 `config/README.md` 索引里）

- **来源卡**：[P5-1](P5-1.md) · Task 3 评审（Minor 5 之三）
- **事实**：`config/control.example.conf` 已落盘，但**没有手册**说明怎么起 master/agent。
  ⚠️ `config/README.md` 是**代理**配置模板的索引（标题「代理配置模板」）⇒ **不该**把 control 塞进去；
  且本卡 brief 明令**不许**改那个文件 ⇒ **不是本卡的缺陷**。
- **归属**：方案 §七 已把它列为**下游义务** ⇒ **P5-2 或另开卡**写 `docs/control-ops.md`
  （⚠️ **不许**写进 `docs/gateway-ops.md` —— 那份手册的验收写死「每条命令都能在 `cmd/gateway` 的子命令表里找到」）。
- **状态**：todo（`config/control.example.conf` 已落盘，但没有手册说明怎么起 master/agent；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M637 · 规则文件漏写一个字段 = 该项限流被静默关掉（零值语义）

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 实现者顾虑 2
- **位置**：`internal/control/config.go` 的 `NodeConfig`（各字段的零值含义）
- **事实**：方案 **D4** 明写「**全量替换，不做增量合并**」（卡片「坑」也明写）⇒
  规则文件里**漏写一个字段** = 那个字段取零值 = **该项功能被关掉**
  （`rate=0` ⇒ 不限流；`concurrency=0` ⇒ 视为 1）⇒ **不报错、不留痕迹**。
- **为什么重要**：运维改规则文件时少写一个 `global_rate` ⇒ 全局限流**静默消失**，
  而节点看起来一切正常 ⇒ 这是**配置事故的静默面**。
- **这不是缺陷** —— 是「不做增量合并」这个拍板决定的**必然推论**，方案里已写明。
- **可能的缓解**：规则文件解析时要求**全部字段显式出现**（用指针字段区分「没写」与「写了 0」）
  ⇒ 但那会改变 D4 的零值语义，**要改方案才能做** ⇒ 留待整分支评审 triage。
- **状态**：todo（规则文件漏写一个字段 = 该项限流被**静默关掉**（`rate=0` ⇒ 不限流、`concurrency=0` ⇒ 视为 1），不报错、不留痕迹）——**为什么可以留**：这是方案 **D4「全量替换、不做增量合并」**这个拍板决定的**必然推论**（方案里已写明）⇒ 不是缺陷；要缓解得用指针字段区分「没写」与「写了 0」，那会改变 D4 的零值语义、**要改方案才能做** ⇒ 合入后处理）

## M638 · 老节点会**静默忽略**新协议字段 `config`（向后兼容陷阱）

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 实现者顾虑 6
- **位置**：`internal/control/protocol.go` 的 `RegisterResponse.Config` / `HeartbeatResponse.Config`
- **事实**：协议是**加字段** ⇒ 老版本节点的 JSON 解码**直接忽略** `config` ⇒ **不报错**。
- **为什么重要**：滚动升级期间，一半节点收不到配置 ⇒ 排查时容易**误判成「主控没下发」**，
  而真实原因是「那台节点还是老版本」。
- **状态**：todo（协议是加字段 ⇒ 老版本节点的 JSON 解码直接忽略 `config` ⇒ 不报错；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M639 · 实现者报告把「启动时先读一次」误写成「与参考实现的偏离」

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 评审（Minor m1）
- **位置**：`docs/orchestration/reports/P5-2-task1-report.md` §3.2 / §3.3
- **事实**：brief §3.7 的参考实现里**本来就有** `if configs.Path() != "" { reportReload(configs, stdout) }`
  ⇒ 实现是**逐字照抄**，**不是偏离**；报告写错了。
- **影响**：报告的「偏离清单」失真 ⇒ 评审要多花一遍核对工夫，也会误导后续任务。
- **状态**：todo（brief §3.7 的参考实现里本来就有 `if configs.Path() != "" { reportReload(configs,…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M640 · `reloadRules` 的 `interval <= 0` 分支与 `reportReload(nil, …)` 零覆盖

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 评审（Minor m2）
- **位置**：`cmd/control/main.go` 的 `reloadRules`（`interval <= 0 ⇒ defaultRulesInterval`）与 `reportReload` 的 nil 路径
- **事实**：这两条分支没有测试。人工核对是安全的（`nil.Reload()` 返回 `(false, nil)` ⇒ 不解引用 nil 快照）。
- **状态**：todo（这两条分支没有测试。人工核对是安全的（`nil.Reload()` 返回 `(false, nil)` ⇒ 不解引用 nil 快照）。；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M641 · 「控制面已启动」提示与「启动预读」之间存在窗口（**已在方案第四次订正中修掉**）

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 评审（Minor m3）
- **位置**：`cmd/control/main.go` 的 `runMaster`（提示行 vs 预读的顺序）
- **事实**：`控制面已启动` 原先打在预读**之前** ⇒ 它同时是**测试的同步点** ⇒
  「看到已启动」与「主控已有配置」之间有一段**不确定的窗口** ⇒ 测试可能拿到「无配置」的注册响应
  ⇒ **偶发失败**（flaky），而且测的是假场景。
- **处置**：**已在方案 §3.7 第四次订正中把提示行挪到预读之后** ⇒ 走修复轮 1/5。
  ⇒ **留档是为了说明「为什么改」**，不是待办。
- **状态**：fixed（方案 §3.7 第四次订正已把 `控制面已启动` 提示行挪到启动预读**之后** ⇒ 随修复轮 1/5 落地；**为什么算 fixed**：「看到已启动」与「主控已有配置」之间的不确定窗口已消除）

## M642 · `ConfigStore.Snapshot()` 每次心跳都 new 一个结构体

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 评审（Minor m4）
- **位置**：`internal/control/master/config.go` 的 `Snapshot()`
- **事实**：每次心跳都 new 一个 `ConfigSnapshot`。量级「节点数 × 每 10 秒」确实可忽略。
- **状态**：todo（每次心跳都 new 一个 `ConfigSnapshot`；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M643 · `runMaster` 因 `Serve` 出错返回时 `reloadRules` 的 goroutine 不会被取消

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 评审（Minor m5）
- **位置**：`cmd/control/main.go` 的 `runMaster`
- **事实**：`ctx` 不是 `runMaster` 取消的（`signal.NotifyContext` 的 `stop()` 在 `run()` 返回后才执行）
  ⇒ 短暂 goroutine 泄漏 + 可能再写一行 stdout。CLI 进程随即 `os.Exit`，影响极小。
- **状态**：todo（`ctx` 不是 `runMaster` 取消的（`signal.NotifyContext` 的 `stop()` 在 `run()` 返…；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M644 · `DisallowUnknownFields` 抓不住「大小写写错」的字段名（`encoding/json` 的既定语义）

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 修复轮 1/5（实现者顾虑 1）
- **位置**：`internal/control/master/config.go` 的 `ConfigStore.Reload`
- **事实**：Go 的 JSON 字段匹配**大小写不敏感**（精确匹配优先，否则不区分大小写地匹配）
  ⇒ `{"globalRate":5}` 会被**抓住**（I-3 的目标，已达成），
  但 `{"Global_Rate":5}` / `{"GLOBAL_RATE":5}` 仍然**被静默接受**。
  ⇒ `DisallowUnknownFields` 管不了这一类。
- **为什么重要**：写错大小写 ⇒ 字段被收下 ⇒ **不会报错、不会沿用旧配置**，
  运维以为配好了，其实可能配成了另一个语义。
- **建议处置**：**运维手册里写死「字段名必须全小写 + 下划线」**；
  若要根治，给规则文件加一层「严格字段名白名单」校验（超出 P5-2 范围）。
- **附带提醒**：规则文件的字段名现在是一份「**写错就报错**」的契约
  ⇒ 将来若从 `NodeConfig` 里删掉某个字段，老规则文件里的那个字段会**开始报错**
  （沿用旧配置 + 日志报错）⇒ **发版说明里要写清楚**。
- **状态**：todo（Go 的 JSON 字段匹配大小写不敏感（精确匹配优先；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M645 · D-4 改了 `control master` 的 stdout 行序，运维脚本不能假设行序

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 修复轮 1/5（实现者顾虑 2）
- **位置**：`cmd/control/main.go` 的 `runMaster`
- **事实**：「控制面已启动」那行提示挪到了**启动预读之后**（D-4）
  ⇒ 给了 `-rules-file` 时，stdout 的**第一行**变成「控制面: 规则文件已更新(版本 N)」
  ⇒ 任何「把第一行当成『控制面已启动』来解析」的脚本会受影响。
- **为什么重要**：`cmd/control` 的 stdout **不是稳定契约**，但 P5-2 的下游要写 `control` 的运维手册
  ⇒ **手册里不许假设行序**。
- **连带**：基线那条 `TestRunMaster_起真服务器` 的地址解析写法（整段输出 `TrimPrefix`）
  **只在「没有 `-rules-file`」时成立** ⇒ 将来若给那条测试加上 `-rules-file`，它会解析失败
  ⇒ 那时应改用本轮备好的 `masterAddrFrom`。
- **状态**：todo（「控制面已启动」那行提示挪到了启动预读之后（D-4）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M646 · `dec.More()` 的错误文案不点名是「哪一段」多余

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 修复轮 1/5（实现者顾虑 5）
- **位置**：`internal/control/master/config.go` 的 `ConfigStore.Reload`
- **事实**：尾部内容检查的报错是「规则文件 %s 里有多余的内容」——
  **不点名是哪个字段/哪一段**；真要定位得自己去看文件。够用，但不够友好。
- **状态**：todo（尾部内容检查的报错是「规则文件 %s 里有多余的内容」——；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M647 · I-2 的护栏只覆盖 `master` 子命令的两个新开关

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 修复轮 1/5（实现者顾虑 6）
- **位置**：`cmd/control/main_test.go` 的 `TestT52_9_命令行开关名与值被认出来`
- **事实**：新加的护栏钉死了 `-rules-file` / `-rules-interval` 两个开关名与值；
  `agent` 子命令**没有**这两个开关（设计如此，也没必要有）。
  `master` 的其余开关（`-addr` / `-secrets-file` / `-heartbeat-interval` / `-ttl` / `-grace`）
  在 P5-2 之前就有既有用例守着 ⇒ 本轮没重复补。
- **状态**：todo（新加的护栏钉死了 `-rules-file` / `-rules-interval` 两个开关名与值；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M648 · `dec.More()` 对尾部多一个 `}` / `]` **不生效**（Go 的既定语义）

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 修复轮 1/5 复评（Minor 1）
- **位置**：`internal/control/master/config.go` 的 `ConfigStore.Reload`
- **事实**：**协调方已独立实测确认**（仓库外小程序）：

  | 规则文件尾部 | `Decode` 错误 | `dec.More()` | 结果 |
  |---|---|---|---|
  | `{"concurrency":4}}` | nil | **false** | **被静默接受** |
  | `{"concurrency":4}]` | nil | **false** | **被静默接受** |
  | `{"concurrency":4}{"rate":5}` | nil | true | 抓住了 ✓ |
  | `{"concurrency":4}x` | nil | true | 抓住了 ✓ |

  ⇒ `dec.More()` 只在尾部是「**另一个 JSON 值**」时有效；尾部是**闭合符** `}` / `]` 时会漏。
- **危害有限**：**值仍被正确解析**（`Concurrency:4` 拿到了）⇒ **不会静默关掉限流**；
  漏掉的只是「文件末尾多了一个闭合符」这种脏尾巴。
- **处置建议**：若要堵住，可在 `Decode` 之后再读一遍剩余字节，**非空白就报错**。
  ⚠️ **超出 P5-2 范围** ⇒ 留给整分支评审 triage。
- **状态**：todo（`dec.More()` 对尾部多一个 `}` / `]` **不生效**（Go 的既定语义，协调方已独立实测确认）⇒ 脏尾巴被静默接受 ——**为什么可以留**：**危害有限** —— 值仍被正确解析（`Concurrency:4` 拿到了）、**不会静默关掉限流**，漏掉的只是「文件末尾多了一个闭合符」⇒ 超出 P5-2 范围，合入后处理）

## M649 · D-4 的「已启动」行序**没有回归护栏**

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 修复轮 1/5 复评（Minor 2）
- **位置**：`cmd/control/main.go` 的 `runMaster`（「控制面已启动」那行 vs 启动预读的顺序）
- **事实**：**协调方已独立实测确认** —— 把「控制面已启动」那行**挪回预读之前**，
  `cmd/control` **连跑 8 次全绿** ⇒ **D-4 那个订正没有任何测试钉住**。
  ⇒ 将来有人挪回去，**CI 一声不响**。
- **为什么重要**：D-4 的理由是「那行是**测试的同步点**」⇒ 挪回去之后
  「看到已启动」与「主控手上已有配置」之间又有一段**不确定的窗口**
  ⇒ 测试**偶发失败**（flaky），而且**测的是假场景**。
- **状态**：todo（协调方已独立实测确认 —— 把「控制面已启动」那行挪回预读之前；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M650 · 新增的 `masterAddrFrom` 丢掉了「地址必须含 `:`」的断言

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 1 修复轮 1/5 复评（Minor 3）
- **位置**：`cmd/control/main_test.go` 的 `masterAddrFrom`
- **事实**：基线那条 `TestRunMaster_起真服务器` 的写法是
  `if addr == "" || !strings.Contains(addr, ":")` ⇒ **要求地址含 `:`**；
  新 helper `masterAddrFrom` **只判 `addr == ""`** ⇒ **丢了「含 `:`」这一半**。
- **为什么重要**：**基线那条测试没被改**（仍用旧写法、仍带「含 `:`」断言）⇒
  **原有护栏完好**；丢断言的只是**实现者自己新增的** `startMaster` 辅助函数
  （被三条新用例使用）⇒ **影响面极小**，且不违反 brief（不许改既有断言）。
- **状态**：todo（基线那条 `TestRunMaster_起真服务器` 的写法是；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M651 · 本机无 gcc ⇒ `go test -race` 跑不了（并发改动只过了代码审查）

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 2（实现者顾虑 1）
- **位置**：`internal/control/agent/agent.go` 的 `configVersion`（由 `mu` 保护）
- **事实**：本机没有 gcc ⇒ `go test -race` **跑不了**（race 检测器需要 cgo）
  ⇒ 「`configVersion` 由 `mu` 保护」这条**只过了代码审查，没过 race 检测器**。
- **为什么重要**：**本卡改了并发结构**（新增了受 `mu` 保护的共享字段）⇒
  这是**整个项目**的环境缺口，不只 P5-2。
- **处置建议**：**在有 gcc 的机器上补跑**
  `go test -race ./internal/control/... ./cmd/gateway/... -count=1`。
  ⚠️ **不许因为「跑不了」就当它不存在** —— `Register` / `Heartbeat` 是**并发安全**的导出方法。
- ⚠️ **2026-12-04 补充**（Task 3 修复轮复评提的）：**`./cmd/gateway/...` 这一段是后来加的**
  —— Task 3 的 **I-1**（`runServe` 里内嵌 agent 捕获 `ctx` 变量 ⇒ data race）
  **也只过了代码审查**（方案 §6.4 的 **P52-M17** 明确写了「本条自证不了」）
  ⇒ **这条 `-race` 补跑就是 I-1 的工具背书** ⇒ **必须把 `cmd/gateway` 一起跑上**。
- **状态**：todo（本机没有 gcc ⇒ `go test -race` 跑不了（race 检测器需要 cgo）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M652 · `metrics()` 永远非 nil ⇒ 请求里的 `metrics` 不再被 `omitempty` 省略

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 2（实现者顾虑 3）
- **位置**：`internal/control/agent/agent.go` 的 `metrics()`；
  协议侧 `control.{Register,Heartbeat}Request.Metrics` 的 tag 是 `json:"metrics,omitempty"`
- **事实**：`metrics()` 现在**永远**返回一张至少含 `config_version` 的 map
  ⇒ `omitempty` 对它**不再生效** ⇒ 每次注册/心跳的请求体里**都有** `metrics` 字段。
- **影响**：主控侧 `registry.go` 的 `if req.Metrics != nil { info.Metrics = req.Metrics }`
  ⇒ 节点目录里的 `Metrics` 从此**不再为 nil**。
  ⚠️ **这是好事**（`config_version` 本来就要被主控看见）⇒ **行为变化备案，不是缺陷**。
  全仓 30 包测试仍全绿（没有用例断言 `Metrics == nil`）。
- **状态**：todo（`metrics()` 现在永远返回一张至少含 `config_version` 的 map；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M653 · T52.15 用「端到端事件序列」断言「归零发生在重新注册之前」，不直接观测归零瞬间

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 2（实现者顾虑 5）
- **位置**：`internal/control/agent/agent_test.go` 的 `TestAgentResetsConfigVersionOn404`
- **事实**：用例断言的是「**收到 404 之后**能被主控接受一个**更小的版本**」
  —— 也就是**从结果反推**归零发生过、且发生在重新注册之前；
  **没有直接观测**「版本号归零」这个瞬间。
- **为什么这样写**：直接观测归零瞬间需要往 `Agent` 里加内部探针
  （导出测试钩子）⇒ 为一条断言给生产代码开口子，**不划算**。
- **有效性**：**已独立复核** —— 变异 **P52-M7**（404 分支不 `resetConfigVersion()`）
  ⇒ 该用例**真红** ⇒ 说明它**确实咬住了**这个行为，不是恒真断言。
- **状态**：todo（用例断言的是「收到 404 之后能被主控接受一个更小的版本」；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M654 · `Agent` 的文档注释已过时（仍写「只写 session 与 interval」）

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 2 评审（Minor 1）
- **位置**：`internal/control/agent/agent.go` 的 `Agent` 结构体文档注释
- **事实**：注释原文「⚠️ **但导出的 Register / Heartbeat 是并发安全的** —— 它们只读配置,
  只写 session 与 interval(后者有锁保护)」
  ⇒ **本任务新增了第三个被写的字段 `configVersion`**（Task 2），
  **修复轮 1/5 还要加第四个 `applyMu`** ⇒ 那句「只写 session 与 interval」**已经不对**。
- **为什么重要**：这句「并发安全」的承诺**正是 I-1 的根** ——
  承诺了并发安全，但「比版本 → 应用 → 记版本」**不是原子的**。
- **处置**：修复轮 1/5 会让那句注释**更不准确** ⇒ **建议随那一轮一起改**
  （否则就是在明知它错的地方旁边加代码）。
- **状态**：fixed（`Agent` 的文档注释仍写「只写 session 与 interval」（实际已加 `configVersion` 与 `applyMu`）⇒ **P5-2 修复轮 1/5**（commit `c5b5150`）已改，复评确认「改动只限于那一句、内容与事实相符、措辞风格没走样」⇒ 本条结清）

## M655 · **注册路径**的 404 不清版本（`resetConfigVersion` 只挂在心跳 404 分支）

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 2 评审（Minor 2）
- **位置**：`internal/control/agent/agent.go` 的 `Run`（只处理**心跳**的 404）
- **事实**：`resetConfigVersion()` 只在 `Heartbeat` 返回 `ErrUnknownNode`（404）时调用；
  **`Register` 路径的 404 不清版本**。
- **为什么重要**：**潜伏** —— 当前主控的注册端点**只回 200/400/401/403**（不回 404），
  所以这条路径**今天走不到**；但**协议一变**（比如主控改成对未知节点名的注册回 404）
  ⇒ 节点会带着**旧版本号**重新注册 ⇒ 主控重启后版本从 1 重来 ⇒
  `Newer(1, 旧的大版本)` 为假 ⇒ **配置静默失效**。
- **处置建议**：**要么**在 `Register` 的 404 分支也清版本，**要么**在协议注释里写死
  「注册端点永远不返回 404」⇒ 两者取其一，别留隐患。
- **状态**：todo（`resetConfigVersion()` 只在 `Heartbeat` 返回 `ErrUnknownNode`（404）时调用；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M656 · `OnError` 现在在 `applyMu` 内被调用 ⇒ 回调里回调进 agent 会**自死锁**

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 2 修复轮 1/5 的**复评**（Minor A）
- **位置**：`internal/control/agent/agent.go` 的 `applySnapshot` ——
  `a.reportError(...)`（`ApplyConfig` 失败时）落在 `applyMu` 的 defer 区间内。
- **事实**：`Config.OnError` 是**用户回调** ⇒ 现在它**可能在持 `applyMu` 时运行**；
  若它在回调里调 `a.Register` / `a.Heartbeat`（→ `applySnapshot` → `a.applyMu.Lock()`）
  ⇒ **同一个 goroutine 自死锁**（`sync.Mutex` 不可重入）。
  ⚠️ **修复前 `OnError` 从不在任何 agent 锁内被调用** ⇒ 这是修复轮**引入的新面**。
- **为什么重要**：属**实现层面无责**（与 brief §2.2 的参考实现**逐字一致**）
  ⇒ 是**方案层缺口**，不是实现者偏离。
- **处置建议**：① 文档侧写死「`OnError` / `ApplyConfig` 回调**不得**回调进
  `Register` / `Heartbeat`」；② 或把 `reportError` 挪到 `applyMu` 之外
  （⚠️ **本卡不做** —— 要改就是方案层变更，得先订正方案）。
- **状态**：todo（`Config.OnError` 是用户回调 ⇒ 现在它可能在持 `applyMu` 时运行；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M657 · `Config.ApplyConfig` 的注释缺「回调必须快速返回、不要阻塞」这句

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 2 修复轮 1/5 的**复评**（Minor B）
- **位置**：`internal/control/agent/agent.go` 的 `Config.ApplyConfig` 字段注释
- **事实**：`Config.OnError` 的注释里**有**「回调必须快速返回、不要阻塞」这句，
  **`Config.ApplyConfig` 的注释里没有** ⇒ 口径不一致。
- **为什么重要**：修复轮之后 `ApplyConfig` 是在**持 `applyMu`** 的情况下被调用的
  ⇒ 慢回调会**同时**堵住「并发心跳」与「404 归零」两条路
  （复评确认：`resetConfigVersion` 阻塞在 `applyMu` 上，
  **阻塞时长上界 = 回调耗时**，责任边界在调用方）。
- **处置建议**：把 `OnError` 那句补到 `ApplyConfig` 的注释里；
  ⚠️ **Task 3 接线时**回调里只许做「改并发 + 改限流规则」这种**内存内、毫秒级**的事。
- **状态**：todo（`Config.OnError` 的注释里有「回调必须快速返回、不要阻塞」这句；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M658 · T52.19 的全局桶令牌预算只剩 5 个的余量（45/50）

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 3 的**评审**（Minor 1）
- **位置**：`cmd/gateway/main_test.go` 的 `TestControlPlaneAppliesConfigHot`
- **事实**：全局桶初始 `DefaultGlobalBurst` = 50；本用例依次消耗
  10（`k1`）+ 15（探针）+ 20（`k2`）= **45 / 50**。
- **为什么重要**：余量只有 5 ⇒ `DefaultGlobalBurst` 一改、或者将来多加一次探针，
  这条用例会以「**限流莫名其妙生效**」的形式误红，而报错点离真正原因很远。
- **处置建议**：把规则里的 `global_burst` 调大（如 1000），或把探针成本降到 1。
- **状态**：todo（全局桶初始 `DefaultGlobalBurst` = 50；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M659 · T52.19 里「全局速率」这个下发维度**实际不可观测**

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 3 的**评审**（Minor 2）
- **位置**：`cmd/gateway/main_test.go` 的 `TestControlPlaneAppliesConfigHot`
- **事实**：规则里 `global_rate=0.001`，而整条用例只跑 ~0.2s ⇒ 全局补令牌 ≈ 0
  ⇒ 该维度实际不可观测；被验证到的只有**桶容量**（10 / 20）。
- **为什么重要**：`NodeConfig.GlobalRate` 这条字段**在端到端链路上没被验证过**
  ⇒ 下发错它不会有人红。
- **处置建议**：另加一条专门盯全局速率的用例（时间跨度要够长），
  或把全局速率的验证下沉到 `limiterConfigFrom` 的单元层面。
- **状态**：todo（规则里 `global_rate=0.001`；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M660 · T52.19 末尾的 agent 错误检查是「瞬时快照」

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 3 的**评审**（Minor 3）
- **位置**：`cmd/gateway/main_test.go` 的 `TestControlPlaneAppliesConfigHot` 末尾
- **事实**：`select { case e := <-agentErrs: …; default: }` 只看断言那一瞬间的通道；
  此后 agent 报的错不会被这条用例看到。
- **为什么重要**：与「agent 不该报过错」的意图不完全对齐 —— 但**危害有限**
  （错误会走 `logger`，线上看得见）。
- **处置建议**：可接受；整分支评审时决定要不要改成「断言后再等一小段时间再查」。
- **状态**：todo（`select { case e := <-agentErrs: …; default: }` 只看断言那一瞬间的通道；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M661 · Task 3 报告里 `cmd/gateway/main.go` 的 sha1 **写错了**

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 3 的**评审**（Minor 4）
- **位置**：`docs/orchestration/reports/P5-2-task3-report.md` 的 §4.2 / §4.3 / §4.4 / §4.5
- **事实**：报告三处写「还原后 sha1 = `a35b76335466e85fbf84f491f86f879230ba6328`」；
  而交付的 `cmd/gateway/main.go`（**索引版与工作区版同值**）的 sha1 是
  `1532711c62e0af53768c5640ea2d3c1afafcb7ac` ⇒ **对不上**。
  （`internal/gateway/limiter.go` 的 `9cdf023327621ff9cb7496f28b14285c87436d51` **对得上**。）
- **为什么重要**：**代码本身没问题**（协调方与评审各自独立核对过，无变异残留）
  ⇒ 但报告的「还原后 sha1 = 变异前同值 ✓」这条**证据链对 `main.go` 不可复现**。
- **处置建议**：⚠️ **已在 Task 3 修复轮 1/5 里勘误**（把那几行 sha1 改成正确值 + 加一行说明）⇒ **本条结清**。
- **状态**：fixed（P5-2 Task 3 报告里 `cmd/gateway/main.go` 的 sha1 写错了（报告写 `a35b763…`、实际是 `1532711c…`）⇒ 已在 **Task 3 修复轮 1/5** 里勘误（把那几行 sha1 改成正确值 + 加一行说明）⇒ 代码本身没问题、证据链已可复现）

## M662 · 节点上报给主控的地址是「配置值」而不是「实际监听地址」

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 3 的**评审**（Minor 5）
- **位置**：`cmd/gateway/main.go` 的 `agent.Config{Addr: o.addr}`
- **事实**：`-addr=:8080` / `127.0.0.1:0` 时，主控记下的地址**不可拨号**
  （实际端口是 `net.Listen` 之后才确定的）。
- **为什么重要**：主控侧若要「按地址回连节点」，这个值**不可用**。
  ⚠️ 当前主控**不回连**（只下发配置）⇒ 危害有限。
- **处置建议**：等主控引入「回连节点」的需求时一起改（那时要处理
  「监听端口在 `net.Listen` 之后才知道 ⇒ agent 注册得晚于监听」这个顺序问题）。
- **状态**：todo（`-addr=:8080` / `127.0.0.1:0` 时；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M663 · T52.20 对「不限流规则变化」的覆盖偏弱

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 3 的**评审**（Minor 6）
- **位置**：`cmd/gateway/main_test.go` 的 `TestGatewayWithoutControlMasterBehavesAsBefore`
- **事实**：该用例只断言「开关为空 + 主控零访问 + **一个**请求 200」。
  单个请求 200 **不足以证明**限流器是不限流（桶 10 时第 1 个请求照样 200）。
- **为什么重要**：与 **I-3**（启动时的 `Unlimited` 判定无护栏）**同源**。
- **处置建议**：⚠️ **已在 Task 3 修复轮 1/5 里由 T52.27 补上**
  （不给任何速率 ⇒ 连发 11 次都放行）⇒ **本条结清**。
- **状态**：fixed（T52.20 对「不限流规则变化」的覆盖偏弱（只发一个请求 200）⇒ 已在 **P5-2 Task 3 修复轮 1/5** 里由 **T52.27** 补上（不给任何速率 ⇒ 连发 11 次都放行）⇒ 本条结清）

## M664 · T52.27 的「11 次」写死了 ⇒ 默认桶容量一改，这条用例会**静默失去牙**

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 3 修复轮 1/5 的**范围复评**（F-1）
- **位置**：`cmd/gateway/main_test.go` 的 `TestGatewayStartsUnlimited`
- **事实**：用例断言「连发 11 次都放行」，**11** 是按
  `gateway.DefaultPerKeyBurst == gateway.MaxImages == 10` 算的。
  ⚠️ 而 `gateway.DefaultPerKeyBurst` 是**导出常量**（`internal/gateway/limiter.go:21`）
  ⇒ 将来默认值一改，这条用例**不会红**，只会**悄悄不再验证任何东西**。
- **为什么重要**：这正是「断言恒真 / 恒绿」那一类退化 ⇒ 与 M658 同一个病根。
- **处置建议**：把 `for i := 0; i < 11; i++` 改成 `i < gateway.DefaultPerKeyBurst+1`
  （`main_test.go` **已经 import** 了 `internal/gateway`）⇒ **今天 11 仍然是对的**，但以后不会静默失去牙。
- **状态**：todo（T52.27 的「11 次」写死了 ⇒ `gateway.DefaultPerKeyBurst` 一改这条用例会**静默失去牙**）——**为什么可以留**：**今天 11 仍然是对的**（`gateway.DefaultPerKeyBurst == gateway.MaxImages == 10`），只需把循环上界改成 `gateway.DefaultPerKeyBurst+1` ⇒ 纯测试加固，合入后改）

## M665 · T52.26 的 `Rate: 2` 留了一个理论上的 flaky 窗口

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 3 修复轮 1/5 的**范围复评**（F-2）
- **位置**：`cmd/gateway/main_test.go` 的 `TestControlAgentConfigAppliesConcurrencyAndLimits`
- **事实**：下发的是 `Rate: 2`（每调用方每秒 2 个令牌）⇒ 桶抽干后**补一个令牌只要 0.5 秒**
  ⇒ 极端停顿（GC / CI 抖动）会让「第 11 次被拒」变成「第 11 次被放行」⇒ 用例**误绿**。
- **为什么重要**：窗口很小，但 `assertBurst` 的最后一步是**「必须被拒」**的断言 ⇒ 误绿就等于没断言。
- **处置建议**：把 `Rate: 2` 改成 `Rate: 0.001`（与 T52.19 的写法一致）⇒ 补一个令牌要 1000 秒 ⇒ 窗口消失。
- **状态**：todo（下发的是 `Rate: 2`（每调用方每秒 2 个令牌）⇒ 桶抽干后补一个令牌只要 0.5 秒；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M666 · `runServe` 里 `agent.New(controlAgentConfig(...))` 那一行仍只有「编译过」的保障

- **来源卡**：[P5-2](tasks/P5-2.md) · Task 3 修复轮 1/5 的**范围复评**（实现者顾虑 #2 / 复评 F-3）
- **位置**：`cmd/gateway/main.go` 的 `runServe` —— `a, err := agent.New(controlAgentConfig(parts, logger, o))`
- **事实**：**T52.26 覆盖的是「生产接线的回调体」**（`controlAgentConfig` 返回的那个 `ApplyConfig`），
  而**这一行调用点本身**仍只有「能编译」的保障
  ⇒ 把这一行改成 `agent.New(agent.Config{})`（不带回调）⇒ **没有任何用例会红**。
- **为什么重要**：**爆炸半径小且吵闹** —— 网关不再应用下发的配置 ⇒
  `config_version` 不动 ⇒ 运维立刻能从指标看出来 ⇒ **不是静默故障**。
  ⚠️ `controlAgentConfig` 的注释里已经写了红线「**回调体不许在 `runServe` 里另写一份**」。
- **处置建议**：抽一个具名入口（如 `startControlAgent(parts, logger, o, ctx)`）让**生产与被测入口合一**
  ⇒ 调用点也就被覆盖了。
  ⚠️ **复评者的意见：不必为此再开一轮修复轮**（一行调用点 + 已有红线注释 + 故障吵闹）。
- **状态**：todo（T52.26 覆盖的是「生产接线的回调体」（`controlAgentConfig` 返回的那个 `ApplyConfig`）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M667 · T53.3 / T53.7 在 SQLite 上只验「守卫互斥」，**不验真并发**

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 1 范围评审的 Minor M-1
- **位置**：`internal/pool/sqlite/sqlite.go` 的 `db.SetMaxOpenConns(1)`；`internal/pool/pooltest/suite.go` 的 T53.3 / T53.7
- **事实**：连接池被压到 1 ⇒ **两个事务在库层面严格串行** ⇒ 那两条并发用例的两个 goroutine **从不重叠**。
  ⇒ SQLite 上证明的是「**对方已经盖上租约时，WHERE 守卫能挡住**」（去掉守卫立刻变红 ⇒ 是有价值的回归护栏）；
  ⇒ **没证明**「两个**真正同时**的事务不会都领到同一个号」⇒ 那依赖行锁 / EvalPlanQual 语义，**只能靠 Postgres**。
- **为什么重要**：这套套件将来是**验 Postgres 实现**的 ⇒ 跨节点互斥这个**本卡的核心目标**在 SQLite 上**验不到**。
- **处置建议**：① 已写进方案的 **D8**（第六轮订正）；② **Task 3 的验收标准里必须再写一遍**：
  「T53.3 / T53.7 在 SQLite 上只验守卫、不验真并发；**跨节点互斥必须在 Postgres 上验**」⇒ 需要一台有 Postgres 的机器。
- **状态**：todo（连接池被压到 1 ⇒ 两个事务在库层面严格串行 ⇒ 那两条并发用例的两个 goroutine 从不重叠；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M668 · `ClaimForMaintenance` 的 `limit` 限的是**候选数**，不是**认领成功数**

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 1 范围评审的 Minor M-4
- **位置**：`internal/pool/sqlite/sqlite.go` 的候选查询（`LIMIT ?`）+ 认领循环里的 `continue`（跳过已被抢走的候选）
- **事实**：并发下若前 N 个候选正好被别人抢走，本轮可能**一个都领不到**（**不补位**）。
  ⇒ 这是**少认领**（liveness）问题，**不是双认领**（safety）问题 ⇒ 不影响本卡的核心前提。
- **为什么重要**：Task 2 的 worker 若假设「拿到 N 个就是 N 个」，并发下会少干活（**不致命**）；
  但如果 worker 把「领到 0 条」当成「没有需要续期的号」，就会**漏掉一部分号**。
- **处置建议**：① **修复轮 1/5 已在接口注释里写明这条**（`limit` 限的是候选数）；
  ② **Task 2 的 worker 要能容忍「少于 limit 的结果」** ⇒ 这是 Task 2 的验收项。
- **状态**：todo（并发下若前 N 个候选正好被别人抢走，本轮可能一个都领不到（不补位）；**为什么可以留**：属打磨项，不影响正确性 ⇒ 合入后由整分支评审一并处置）

## M669 · Task 1 的报告落盘了两份（`.superpowers/` 那份不进库）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 1 范围评审的 Minor M-5
- **事实**：实现者把报告写在了 `.superpowers/sdd/…/task-1-report.md`（**被 gitignore ⇒ 不入库**）
  **和** `docs/orchestration/reports/P5-3-task1-report.md`（入库）⇒ **两份内容可能不同步**。
- **为什么重要**：**只有 `docs/` 那份有 git 历史可查** ⇒ 复盘、评审、审计都只能看它。
- **处置建议**：以 **`docs/orchestration/reports/`** 那份为准；后续轮次的报告**只写 `docs/` 那份**。
- **状态**：todo（实现者把报告写在了 `.superpowers/sdd/…/task-1-report.md`（被 gitignore ⇒ 不入库）；**为什么可以留**：属观察项，不改变现状语义 ⇒ 已转交下游卡 / 整分支评审，合入后一并处置）

## M670 · `cmd/regtest` 打印额度时，「上游没报数」显示成 `0`

- **来源卡**：[X-5](tasks/X-5.md) · 执行者的顾虑 1
- **位置**：`cmd/regtest/image.go` 的额度打印（`remaining=%d`）
- **事实**：`imgapi.Quota.Remaining` 是 `int` ⇒ 「上游没报数」与「0 次可用」在这一个数上分不开 ⇒ 打印出来都是 `0`
  （X-5 已把**数据层**分开了：新增 `RemainingKnown bool`，但**打印口径**没跟着改）
- **为什么重要**：这是**给人看的工具输出** ⇒ 人会读成「额度是 0」⇒ 排查时走错方向（实际是「未知」）。
  ⇒ 属**显示口径**问题，**不影响生产路径**（池侧落的是 NULL）。
- **处置建议**：打印时带上 `RemainingKnown`（或在 `RemainingKnown == false` 时打 `unknown`）；
  ⚠️ 卡片明令**不许**把 `Remaining` 改成 `*int`（会牵连 `cmd/regtest/image.go` 的打印与既有测试）⇒ 这里只能改打印。
- **状态**：todo（`cmd/regtest` 是**人工排查工具**，生产路径不受影响；**为什么可以留**：属显示口径的打磨项 ⇒ 合入后由整枝评审一并处置）

## M671 · 「上游没报数 ⇒ 池侧额度落 NULL ⇒ 健康号不被下架」没有端到端用例

- **来源卡**：[X-5](tasks/X-5.md) · 执行者的顾虑 3
- **事实**：X-5 的用例分别钉住**两层** —— `internal/imgapi` 层（`RemainingKnown` 的取值）
  与 `internal/pool/imgquota` 层（池侧 `QuotaInfo.Remaining == nil`）；
  但**没有一条**从 `Prober` 一路走到「账号被下架 / 不下架」。
- **为什么重要**：「`nil ⇒ 不下架`、`0 ⇒ 下架成 quota_exhausted」是**池侧**（`internal/pool/quota.go` 的 `applyQuota`）的守卫，
  它与桥包**隔着一个包** ⇒ 两层各自的断言都绿，但**接缝**没人钉。
- **处置建议**：端到端用例只能落在 `internal/pool` 包内（`applyQuota` 未导出）
  ⇒ 而 `internal/pool` 反向 import `internal/pool/imgquota` 会成环（`imgquota` 已经 import `pool`）
  ⇒ **结构上做不到**；可行的改法：把 `applyQuota` 的额度判定提成一个**可导出的小函数**（如 `QuotaVerdict(remaining *int) Status`），
  再在 `internal/pool` 自己那边补一条「nil ⇒ 不下架 / 0 ⇒ 下架」的断言。
- **状态**：todo（两层的断言都已各自钉住 —— X-5 的两条变异（去掉桥包判定 / 不再置 `RemainingKnown`）都**红在指定用例上**；
  **为什么可以留**：接缝的缺口属测试覆盖打磨项，不影响正确性 ⇒ 合入后由整枝评审一并处置）

## M672 · `context.WithoutCancel` 连 deadline 一起去掉 ⇒ 归还这条写库没有超时上限

- **来源卡**：[P5-3](tasks/P5-3.md) · 修复轮 2/5 的 scoped 复评 Minor 1
- **位置**：`internal/pool/refresh.go` 的 `RefreshWorker.releaseClaim` · `internal/pool/expiry.go` 的 `ExpiryScanner.releaseClaim`
- **事实**：两处都改成 `s.store.ReleaseMaintenance(context.WithoutCancel(ctx), claim.Token)`
  ⇒ `WithoutCancel` **只去掉取消、不保留 deadline** ⇒ 这一条写库没有超时上限；
  而 SQLite 侧 `db.SetMaxOpenConns(1)` ⇒ 若连接被别的事务占住，`ExecContext` 会一直等。
- **为什么重要**：这一条**必须**在停机/取消时完成（否则租约挂到 TTL ⇒ 号 20 分钟续不了期、回不了池）
  ⇒ **没有超时是故意的取舍**；但「一直等」会把停机拖住。
- **处置建议**：改成 `context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)`
  ⇒ 既不被取消、又有上限；⚠️ 本仓已有现成写法：`cmd/control/main.go:230`。
- **状态**：todo（**不是正确性缺陷** —— 归还失败**已经可见**（计入 `Failed` + 明细带 id），且 TTL 兜底；
  **为什么可以留**：属健壮性打磨项 ⇒ 与 Task 5 的接线改动一起处置，避免同一处二次改动）

## M673 · 到期扫描器的同款取消用例没断言 `rep.Failed` / `len(rep.Failures)`

- **来源卡**：[P5-3](tasks/P5-3.md) · 修复轮 2/5 的 scoped 复评 Minor 2
- **位置**：`internal/pool/maintenance_test.go` 的 `TestExpiryScannerReleasesClaimWhenContextCancelledMidFlight`
- **事实**：该用例断言了「立刻能再认领」「status 未变」「失败明细里没有凭据」，
  但**没有**断言 `rep.Failed` 递增或 `len(rep.Failures)`（续期那条 T53.30 断言了）。
- **为什么重要**：「失败可见」（I-3 的收口）在到期侧是**间接**钉住的 ⇒ 将来有人把到期侧的失败汇总改坏，用例抓不住。
- **处置建议**：补两条断言（`rep.Failed >= 1` 与明细里带账号 id）。
- **状态**：todo（覆盖打磨项，不影响正确性；**为什么可以留**：到期侧与续期侧走**同一个** `releaseClaim`
  ⇒ 等价路径已被 T53.30 钉住 ⇒ 合入后由整枝评审一并处置）

## M674 · T53.30 用「失败明细里不许出现『归还维护租约失败』」做反向断言 ⇒ 绑死了文案

- **来源卡**：[P5-3](tasks/P5-3.md) · 修复轮 2/5 的 scoped 复评 Minor 3
- **位置**：`internal/pool/maintenance_test.go` 的 `TestRefreshWorkerReleasesClaimWhenContextCancelledMidFlight`
- **事实**：该断言靠**匹配固定文案**「归还维护租约失败」来判定「归还确实被 ctx 取消打掉了」。
- **为什么重要**：将来改这句文案（哪怕只是措辞调整）⇒ 用例会**假红**（但行为是对的）⇒ 容易让人去改实现而不是改断言。
- **处置建议**：改成断言**行为**（例如「该号的租约没被归还」＝ 立刻认领不到）而不是文案；文案断言可留作辅助。
- **状态**：todo（测试可维护性打磨项；**为什么可以留**：文案短期内不会改 ⇒ 合入后由整枝评审一并处置）

## M675 · 维护租约的 TTL 只覆盖「一次调用」⇒ 批量巡检里靠后的号可能漏保护

- **来源卡**：[P5-3](tasks/P5-3.md) · 方案 §十 第八轮的 Minor 1（修复轮 1/5 只补了注释、没改行为）
- **位置**：`internal/pool/refresh.go` / `internal/pool/expiry.go` 的认领 TTL（续期 1200 秒 · 到期扫描 120 秒）
- **事实**：注释已补（「这个 TTL 只覆盖一次调用」），**行为未改** ⇒ 一批 20 个号 × 每个最长 600 秒 ≫ TTL
  ⇒ 靠后的号在处理时，租约可能**已经过期**。
- **为什么重要**：过期不等于被接管（`ReclaimExpiredLeases` 只动 `in_use`）⇒ 实际风险有限；
  但「租约已过期仍可归还」这条（T53.13）本来就允许归还 ⇒ 不构成数据损坏。
- **处置建议**：把 TTL 调大到「批大小 × 单号耗时」，或在批内**续租**。
- ⚠️ **协调方裁决（2026-12-04，Task 5 派发前）**：**本条从 P5-3 拆出 ⇒ 另开卡 [X-9](tasks/X-9.md)**。
  ⇒ 理由：**三条路径各自都超出 P5-3 的范围** ——
  ① 调 TTL 取值 ⇒ 要连带重写「轮换 ⇒ 判死」那条推理（TTL 的取值依据就是它），而卡片自己写明
  「改取值……**不是本卡能拍的**」；
  ② 批内续租 ⇒ 要动 `pool.Store` 接口 + SQLite 实现 + Postgres 实现 + `pooltest` 契约套件（**四份**）；
  ③ 分块认领 ⇒ 要重写 T53.27 / T53.30 一族用例（它们断言的正是「一批里没处理完的那些也要被归还」）。
  ⇒ **P5-3 的 Task 5 一行都不许碰** TTL 取值 / 认领方式 / `ClaimForMaintenance*` 的签名。
- **状态**：todo（**行为变更、影响认领/归还的时序** ⇒ 不适合夹在修复轮里做；
  **为什么可以留**：不影响正确性（过期租约仍可归还、号不会丢）⇒ **归新卡 [X-9](tasks/X-9.md)**）

## M676 · `cmd/gateway` 打印的「候选 %d」与实际口径不符

- **来源卡**：[P5-3](tasks/P5-3.md) · 方案 §十 第八轮的 Minor 2（修复轮 2/5 的复评再次点名）
- **位置**：`cmd/gateway/worker.go:279` 与 `:308` 的日志文案
- **事实**：报告字段 `Candidates` 的语义在 Task 2 里**从「候选数」变成了「真正认领到的条数」**
  ⇒ 日志仍写「候选 %d」⇒ 运维会读成「候选数」，实际是「认领数」。
- **为什么重要**：**看板/告警口径**会被误读（执行者在 Task 2 报告的顾虑 3 里也提过这条）。
- **处置建议**：改文案为「认领 %d」（或把字段名与文案一起对齐）。
- **状态**：todo（显示口径问题，不影响生产路径；**为什么可以留**：P5-3 各轮的卡片都**明令不许改 `cmd/**`**
  ⇒ 归 **Task 5** 处置）

## M677 · Postgres 的文本比较语义与 SQLite 的 BINARY 比较不同（collation）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 任务评审的 Important 4
- **位置**：`internal/pool/postgres/schema.sql` 的 `accounts` 表（`status` / `email` / `device_id` / `session_id` / `lease_token` 列）
- **事实**：SQLite 的 TEXT 比较默认逐字节（BINARY）；Postgres 用**库默认 collation**（非 C locale 时对大小写/变音符号的敏感度不同）。
- **为什么重要**：**已核过**：租约令牌是 `util.NewUUID()` 产出的**小写 hex**、邮箱已小写 ⇒ ABA 守卫与邮箱唯一性**不受影响**；
  但 `device_id` / `session_id` 的 UNIQUE 在非 C collation 下可能比 SQLite **更严**（多拒一部分本该允许的取值）。
- **处置建议**：将来在 DSN 里固定 `client_encoding` / 建库时选 `C` collation，或给相关列加 `COLLATE "C"`。
- **状态**：todo（schema 逐字照抄方案 ⇒ 本轮不可改；**为什么可以留**：已核过两个最敏感的列（令牌/邮箱）不受影响 ⇒ 属口径差，不影响正确性）

## M678 · `scrubDSN` 会把「常见词口令」误抹成一堆碎片

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 评审的 Minor 1 与修复轮复评的 Minor 3
- **位置**：`internal/pool/postgres/postgres.go` 的 `scrubDSN` / `dsnSecrets`（⇒ Task 4 会抽到 `internal/pgdsn`）
- **事实**：`minScrubPasswordLen = 4` 只挡 1~3 字符的口令 ⇒ 口令是 `error` / `test` / `true` 这类常见词时，
  错误文本里**每一个出现该词的地方**都会被替换成 `[口令已隐藏]` ⇒ 实测输出如 `[口令已隐藏]: something bad happened`。
- **为什么重要**：只影响**错误文本的可读性**，不影响安全性（口令反而被抹得更彻底）⇒ **不是泄漏**。
- **处置建议**：抬门槛（≥6~8）或改成**整词/边界匹配**（只在「像凭据的位置」替换）。
- **状态**：todo（**不是安全缺陷** —— 宁可多抹不可少抹；**为什么可以留**：影响面只是排障时的可读性 ⇒ 记账本，与 Task 4 的 `pgdsn` 一起处置）

## M679 · `scrubDSN` 故意丢掉 `%w` 链 ⇒ `Open` 的错误不能再被 `errors.Is` 匹配

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 评审的 Minor 2
- **位置**：`internal/pool/postgres/postgres.go` 的 `scrubDSN`
- **事实**：为避免 `%w` 把可能含 DSN 的原始文本又拼回去，实现**故意不保留错误链** ⇒ `errors.Is(err, 某个哨兵)` 不再成立。
- **为什么重要**：当前**没有人**匹配这些错误 ⇒ 无实际影响；但将来想按错误类型分支就会踩坑。
- **处置建议**：若要保留链，得改成「先脱敏再 `%w` 包裹脱敏后的文本」；或显式定义一个 `ErrConnect` 哨兵。
- **状态**：todo（当前无人匹配；**为什么可以留**：不影响正确性 ⇒ 合入前统一处置）

## M680 · `schemaStatements()` 在运行时解析 SQL 文本（去 `--` 注释 + 按 `;` 拆）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 评审的 Minor 3
- **位置**：`internal/pool/postgres/postgres.go` 的 `schemaStatements`
- **事实**：PG 的准备语句不接受多条命令 ⇒ 实现把 `schema.sql` 按分号拆开逐条 Exec（⚠️ 拆句**保留** —— 更稳，且错误能定位到是哪一条 DDL）。
  但拆分是**运行时解析文本** ⇒ 若 `schema.sql` 里出现「字符串字面量含 `;` 或 `--`」就会拆错。
- **为什么重要**：当前 schema 无此风险（已有离线用例钉住「恰好 5 条、每条不含分号」）⇒ 只在**将来改 schema** 时才会咬人。
- **处置建议**：改 schema 时避免在字面量里出现分号/连字符；或改用迁移工具。
- **状态**：todo（当前 schema 安全且有离线用例钉住；**为什么可以留**：只在将来改 schema 时才可能出问题 ⇒ 记账本）

## M681 · PG 的「事务一旦出错即中止」与 SQLite 的「只中止那一条语句」不同

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 评审的 Minor 4
- **位置**：`internal/pool/postgres/postgres.go` 的 `WithTx` / 事务内的各原语
- **事实**：SQLite 里 UNIQUE 冲突后**事务仍可用**；PG 里整笔事务进入 **aborted** 状态，后续语句全部失败，直到回滚。
- **为什么重要**：当前所有写路径**遇错即返回**（⇒ 事务回滚）⇒ **观测不到差异**；
  但**将来任何「吞掉错误继续用 tx」的写法会在 PG 上炸、在 SQLite 上不炸** ⇒ 两套实现会出现「只在生产炸」的差异。
- **处置建议**：在两个包里都遵守「事务内遇错即返回」；写新代码时不要在事务里吞错。
- **状态**：todo（当前代码没有触发路径；**为什么可以留**：不影响正确性 ⇒ 但**新写事务代码时必须记得这条** ⇒ 记账本提醒）

## M682 · `fingerprint_id` 在 Postgres 是 `INTEGER`（32 位），SQLite 侧是 64 位

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 评审的 Minor 5
- **位置**：`internal/pool/postgres/schema.sql`
- **事实**：schema 逐字照抄方案 ⇒ `fingerprint_id INTEGER`（int4）；SQLite 的 INTEGER 是 64 位。
- **为什么重要**：指纹模板 id 是小整数 ⇒ 32 位绰绰有余 ⇒ **实际无风险**；只是两套实现的**口径不同**。
- **处置建议**：不必改（模板库 id 不会到 2^31）。
- **状态**：todo（口径差；**为什么可以留**：无实际风险 ⇒ 记账本，免得后人以为两套实现等价）

## M683 · `mapWriteError` 的约束名判据从「子串匹配」改成「全等/前缀匹配」

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 评审的 Minor 6（唯一性冲突的列判定）
- **事实**：旧实现用 `strings.Contains(name, "email")` ⇒ 将来出现 `accounts_email_norm_key` 这类约束名会被**误判**成邮箱冲突。
- **为什么重要**：误判会把「设备 id 冲突」报成 `ErrEmailExists` ⇒ 调用方的重试/提示口径错。
- **处置建议**：已改（`constraintMatches` 用全等 / `.` 前缀 + `columnFromDetail` 兜底）。
- **状态**：fixed（`internal/pool/postgres/postgres.go` · Task 3 修复轮 1/5 · commit `aad6c37`；配套离线用例 `TestMapWriteError_UniqueViolationColumnDetection`）

## M684 · 运行期连接池扩容时的连接错误不经过 `scrubDSN`

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 评审的 Minor 7
- **位置**：`internal/pool/postgres/postgres.go` 的 `Open` / 各原语的错误路径
- **事实**：`Open` 阶段的错误都过了 `scrubDSN`；但**运行期**（连接池要新建连接时）的连接错误是 pgx 自己产生的，没过我们的脱敏。
- **为什么重要**：pgx 的 `ConnectError.Error()` 只打 `user=` / `database=` ⇒ **不含口令** ⇒ 不构成泄漏。
- **处置建议**：若将来发现 pgx 的错误文本会带口令，再在运行期路径上补脱敏。
- **状态**：accepted（驱动侧已自带 redaction ⇒ **无泄漏路径**；**为什么现在不用改**：没有可复现的泄漏 ⇒ 加一层只会掩盖未来驱动行为的变化）

## M685 · 注释「编号必须从 1 开始、严格递增 —— Postgres 不允许复用同一个编号」是事实错误

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 修复轮 1/5 的 scoped 复评的 Minor 1
- **位置**：`internal/pool/postgres/postgres.go` 的 `placeholders` 附近注释
- **事实**：**PostgreSQL 允许同一个 `$1` 被引用多次**；「不复用」是**本项目的约定**（为了让编号审计用例能一眼看出错位），不是 PG 的限制。
- **为什么重要**：写错的注释会误导后人（例如让人以为 `WHERE a=$1 OR b=$1` 是非法 SQL）⇒ 而**离线审计用例**正把「不复用」当硬规则 ⇒ 将来真要写复用时会被误报红。
- **处置建议**：把注释改成「PG 允许复用，但**本项目约定不复用**（编号审计用例按这个约定写）」。
- **状态**：todo（**已在 Task 4 派发中一并处理** —— 同一处文件的注释修正；**为什么可以留**：只影响注释的可信度，不影响行为）

## M686 · `mapWriteError` 附近那条注释的后半句说反了

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 修复轮 1/5 的 scoped 复评的 Minor 2
- **位置**：`internal/pool/postgres/postgres.go` 的 `mapWriteError` 注释
- **事实**：注释说「`accounts_email_norm_key` 误判成邮箱冲突 ⇒ 邮箱冲突被报成『设备 id 已被占用』」——
  实际**旧代码先命中 `Contains(name,"email")`** ⇒ 报的是 `ErrEmailExists`，**根本走不到 device_id 分支** ⇒ 后半句说反了。
- **为什么重要**：注释说反 ⇒ 后人会照着它判断「哪些冲突会被误报」⇒ 判断错。
- **处置建议**：把前后半句改对（旧实现报的是 `ErrEmailExists`）。
- **状态**：todo（**已在 Task 4 派发中一并处理** —— 只改注释，不改行为）

## M687 · `url.QueryUnescape` 把 `+` 当空格 ⇒ 会把不相关文本里的 `a b` 也抹掉

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 修复轮 1/5 的 scoped 复评的 Minor 4
- **位置**：`internal/pool/postgres/postgres.go` 的 `dsnSecrets`（⇒ Task 4 会抽到 `internal/pgdsn`）
- **事实**：口令 `a+b` 用 `QueryUnescape` 解码成 `a b` ⇒ `a b` 也被登记成待脱敏口令 ⇒ 错误文本里的 `a b` 会被误抹。
- **为什么重要**：只影响错误文本可读性（误抹），**不构成泄漏**。
- **处置建议**：改用 `url.PathUnescape`（`+` 不特殊）。
- **状态**：todo（**已在 Task 4 派发中一并处理** —— Task 4 的 `internal/pgdsn` 明文要求用 `PathUnescape`）

## M688 · URI query 形态的口令（`postgres://u@h/db?password=zzz`）没有被脱敏

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 修复轮 1/5 的 scoped 复评的 Minor 5
- **位置**：`internal/pool/postgres/postgres.go` 的 `dsnPassword`（⇒ Task 4 会抽到 `internal/pgdsn`）
- **事实**：libpq 的 URI **query 部分是合法的连接参数位置** ⇒ `?password=zzz` 里的口令抠不出来 ⇒ 不脱敏。
- **为什么重要**：**这是真的脱敏缺口**（虽然 pgx 自己的 `ParseConfigError` 会 redacts，但那是驱动侧的最后一道防线）。
- **处置建议**：Task 4 的 `internal/pgdsn` 明文要求覆盖**四种形态**（含 URI query）。
- **状态**：todo（**已在 Task 4 派发中一并处理** —— `internal/pgdsn` 的四种形态要求里就包含它）

## M689 · 短口令（长度 < 门槛）本身仍可能留在错误文本里

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 修复轮 1/5 执行者的顾虑 6
- **位置**：`internal/pgdsn`（Task 4 抽出来后）
- **事实**：短口令**不参与逐字替换**（避免大面积误伤）⇒ 只保证「DSN 原文不出现」，**不保证「短口令这个串不出现」**。
- **为什么重要**：短口令（如 3 位）本来就弱 ⇒ 风险有限；且真实口令通常更长。
- **处置建议**：若要更严，可对短口令改用「整词边界匹配」而不是「全局替换」。
- **状态**：accepted（**简报明确认可的折中** —— 短口令既是弱口令、又是误伤高发区 ⇒ 宁可不抹，也不把错误文本打碎）

## M690 · Postgres 实现的所有 SQL 从未在真实 Postgres 上执行过（**验证缺口**）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 3 的执行者顾虑 1 与评审结论、Task 4 的同一缺口
- **位置**：`internal/pool/postgres/postgres.go`（全部 SQL）· `internal/token/postgres.go` · `internal/usage/postgres.go`
- **事实**：开发机**没有 Postgres**（无 `psql` / `docker` / 5432 端口）⇒ **契约套件在 PG 上全部 SKIP**
  ⇒ 三个实现的 SQL **一次都没在真实 PG 上跑过**。
- **为什么重要**：**这是本卡最大的验证缺口** —— 「跨节点共享账号」这个核心目标**还没被实证**。
  ⇒ 已用**离线手段**补了一部分（假 querier 抓 SQL + 占位符编号审计 ⇒ 抓出了 Critical C-1），
  但**离线手段证明不了 PG 接受这条 SQL**。
- **处置建议**：**需要一台有 PostgreSQL 的机器** ⇒ 设 `GOPTRGTRY_TEST_PG_DSN` ⇒
  跑 `go test ./internal/pool/... ./internal/token/... ./internal/usage/... -count=1 -v` ⇒ **契约套件必须全绿**；
  再跑 Task 5 的端到端（T53.25：两个调度器共用一个 Postgres ⇒ 同一个号不会被两个节点同时领走）。
- **状态**：todo（**必须修**：这是**唯一的未验证路径**；**为什么可以留**：不是代码问题而是**环境问题**
  ⇒ 需要人工提供一台有 Postgres 的机器 ⇒ 已列入「需要人工介入」清单）

## M691 · `internal/pgdsn` 的三条分支**零用例覆盖**（单引号包裹 / `Password` 大小写 / 引号内空格）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 4 的任务评审 Minor 3
- **位置**：`internal/pgdsn/pgdsn.go` 的 `keywordValuePassword`（去引号）、`queryPassword`（`EqualFold` 匹配 `Password`）、`splitDSNFields`（引号内空格）
- **事实**：三条分支**逻辑正确**（评审逐行读过），但 T53.34 的 keyword/value 用例**不含引号、不含大写 `Password`** ⇒ **有代码无牙**；
  变异 P53-M28 / P53-M29 也**覆盖不到**它们。
- **为什么重要**：PG 的 keyword/value 形态**允许** `password='a b'`（带引号、值里有空格）⇒ 这是**真实可用的写法**，
  而它恰好落在**零覆盖**的三条分支上。
- **处置建议**：补一条 `password='a b'` 的用例（断言引号被去掉、值里的空格不被当成分隔符）。
- **状态**：accepted（**逻辑是对的**，缺的只是断言 ⇒ 属测试精度打磨 ⇒ 整枝评审时一并补）

## M692 · 令牌库/用量库的 Postgres 套件用 `TRUNCATE` 清表 ⇒ **需要表属主或 TRUNCATE 权限**

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 4 的执行者顾虑 2 与评审 ⚠️ 条目 2
- **位置**：`internal/token/token_test.go`（`TRUNCATE TABLE access_token`）· `internal/usage/usage_test.go`（`TRUNCATE TABLE usage_event RESTART IDENTITY`）
- **事实**：`TRUNCATE` 需要对表的 **TRUNCATE 权限**（且 `RESTART IDENTITY` 需 PG ≥ 10 的 identity 列）
  ⇒ 若目标测试库的用户**不是表属主** ⇒ **Postgres 分支会在 `open` 时直接 FAIL**（**不是 SKIP**）⇒ 套件从「跳过」变成「红」。
- **为什么重要**：这是**验收环境**的依赖，不是代码缺陷 ⇒ 但会让 P5-3-V 的人工验证**卡在权限上**而不是卡在代码上。
- **处置建议**：备选 `DELETE FROM …`（不重置 id 序列，但 id 单调递增 ⇒ `ORDER BY at, id` 的顺序语义**仍然成立**）⇒ 人工卡 P5-3-V 里已写明这条。
- **状态**：accepted（**环境依赖** ⇒ 与 **M690** / 人工卡 **P5-3-V** 一起处置 ⇒ 不另开卡）

## M693 · 报告里「`git archive` 解出来的是 LF」与实测（CRLF）不符

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 4 的执行者报告 §7 纪律 6 · 任务评审 Minor 6
- **事实**：执行者报告写「`git archive` 在这台机器上解出来的是 **LF**（用 `od -c` 核对过）」，
  而**协调方在同一台机器上实测是 CRLF**（多行锚点用 LF 写 ⇒ **命中数 0**；用 CRLF 写 ⇒ 命中数 1）。
  ⚠️ **本轮无害** —— 执行者的两个锚点都是**单行字面量**，不受行尾影响；协调方独立复做两条变异时也确认了 sha1 一致。
- **为什么重要**：**这条结论会被后续执行者沿用** ⇒ 若照着它写多行锚点 ⇒ **命中数 0** ⇒ 变异「做不出来」⇒ 证据链断在这里。
- **处置建议**：协调方已把「**多行锚点必须按 CRLF 写**」写进本轮给执行者与评审者的说明；
  整枝评审时**统一核对一次**这个事实（不同 git 版本 / 不同 core.autocrlf 下可能真的不同 ⇒ **以实测为准，不许沿用历史结论**）。
- **状态**：fixed（本轮协调方已实测并纠正 ⇒ **不作为结论沿用**；执行者报告的那句保留原样但**不采信**）

## M694 · Task 4 报告里贴的「改动边界自检」输出是**过期**的

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 4 的执行者报告 §11 · 任务评审 Minor 7
- **事实**：报告贴的 `git diff --name-only HEAD~1 HEAD` **不可能是 HEAD 处的输出** ——
  HEAD 是第三个「补填提交号」的提交，`HEAD~1..HEAD` 只会出现**报告文件一行** ⇒ 证据是在**实现提交处**跑的，贴的时候过期了。
- **为什么重要**：**不影响结论**（diff 本身已证明改动边界正确）⇒ 但「证据过期」是**证据纪律**问题。
- **处置建议**：贴这类输出时**要么在提交前跑、要么明确标注跑在哪一处的 HEAD** ⇒ 整枝评审时统一提醒。
- **状态**：accepted（结论已由协调方独立核实 ⇒ 只是**贴证据的纪律**，不改代码）

## M695 · Task 4 报告里 `internal/usage/postgres.go` 的行号引用**整体差 1**

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 4 的执行者报告 §2 · 任务评审 Minor 8
- **事实**：`internal/token/postgres.go` 的行号引用**逐个准确**（评审逐条核对无误），
  但 `internal/usage/postgres.go` 的引用**整体差 1**（写 `:30`/`:41`，实际 `:31`/`:42`）。
- **为什么重要**：纯**引用质量**问题，不影响任何结论 ⇒ 但会让后来人按行号找代码时错一行。
- **处置建议**：整枝评审或后续改动该文件时顺手校正。
- **状态**：accepted（纯引用精度 ⇒ 不改代码）

## M696 · Task 4 报告里「PG 9.5+ 才有 `TRUNCATE`」**不准确**（`TRUNCATE` 自 PG 8.4 就有）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 4 的执行者报告 §5.3 · 任务评审 Minor 5
- **事实**：`TRUNCATE` 自 **PG 8.4** 就存在；报告写的「9.5+」不准确（同句的「`RESTART IDENTITY` 需 PG 10+」是**对的**）。
- **为什么重要**：**实际无影响** —— 人工卡 P5-3-V 要求 PG ≥ 13 ⇒ 两条约束都满足 ⇒ 只是报告里的一句事实错误。
- **处置建议**：**不必改**（报告是历史记录，不是活文档）⇒ 但**不许把它当版本依据**。
- **状态**：accepted（**版本依据以人工卡 P5-3-V 的「PG ≥ 13」为准** ⇒ 报告这句不采信）

## M697 · 三个 DSN 开关只在**判空**时 `TrimSpace`，传给驱动的是**未裁剪**的原串

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 的任务评审 Minor 5
- **位置**：`cmd/gateway/main.go:381` / `:404` / `:427`（`openPoolStore` / `openTokenStore` / `openUsageStore`）
- **事实**：判空用 `strings.TrimSpace(dsn) != ""`，但 `poolpostgres.Open(dsn)` 等拿到的是**原串**
  ⇒ 前后带空格的 DSN 会被驱动拒掉（错误文本里那串 DSN 已被 `pgdsn.Scrub` 抹过 ⇒ 不泄漏）。
- **为什么重要**：**无安全影响**，只是「用户写了空格 ⇒ 连接莫名失败」的可用性小坑。
- **处置建议**：要么把裁剪后的串传下去，要么在 `-accounts-dsn` 的帮助文本里写明「不要带前后空格」。
- **状态**：accepted（**简报 §4.3 明确规定的口径** ⇒ 合规；只是可用性打磨 ⇒ 不改代码）

## M698 · 局部变量名**遮蔽**了同名的包级接口类型（`tokenStore` / `usageStore`）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 的任务评审 Minor 6
- **位置**：`cmd/gateway/main.go:632` / `:705`、`cmd/gateway/usage.go:30` / `:36`
  （变量名）vs `cmd/gateway/main.go:360` / `:368`（接口类型名）
- **事实**：`tokenStore, err := openTokenStore(...)` 这类写法让**变量名与接口类型名同名**
  ⇒ 同一函数后半段再引用该类型就编译不过 ⇒ 合法但易迷路。
- **为什么重要**：**无行为影响**（Go 允许同名不同作用域）⇒ 纯可读性。
- **处置建议**：变量改名 `tokenSt` / `usageSt`（与新测试里的写法一致）⇒ 后续改动该文件时顺手做。
- **状态**：accepted（纯可读性 ⇒ 不改代码）

## M699 · 批量归还的循环体里 `ctx` 被 `:=` **遮蔽**（语义正确，但看不出右值取的是外层）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 的任务评审 Minor 7
- **位置**：`internal/pool/refresh.go:449`、`internal/pool/expiry.go:307`
- **事实**：`ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)` 在循环体里
  **新声明**了一个 `ctx` ⇒ 右值的 `ctx` 取的是**外层**参数 ⇒ 每条都从同一父 ctx 派生 10 秒窗口
  （**不是**从上一条派生）⇒ **语义是对的**，评审专门核过。
- **为什么重要**：**无行为影响**；但同名遮蔽让人一眼看不出「右值拿的是外层 ctx」⇒ 将来有人改成
  `ctx = ...`（去掉 `:=`）就会变成「从上一条派生」⇒ **隐患在将来，不在现在**。
- **处置建议**：改成 `rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), releaseWriteTimeout)`。
- **状态**：accepted（**语义正确** ⇒ 只做命名打磨，不改行为）

## M700 · 新增的假 Store 与既有假 Store **高度重复**（`WithTx` 与 `SetStatusGuarded` 几乎逐字相同）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 的任务评审 Minor 8
- **位置**：`internal/pool/maintenance_test.go:1111`（`cancelOnGuardStore`）vs `:952`（`cancelOnGuardedStatusStore`）
- **事实**：`WithTx` 几乎逐字相同（`:1117` vs `:968`），`SetStatusGuarded` 函数体**完全相同**（`:1127` vs `:975`）；
  差异只有「额外把 `ReleaseMaintenance` 的 ctx 记下来」。
- **为什么重要**：**轻微重复**（不是「逐字复制的逻辑块」级损害）—— 因为简报要求 `maintenance_test.go`
  「只许加不许改既有用例」，新增类型是**合理妥协**。
- **处置建议**：更省的做法是把「在 `SetStatusGuarded` 里取消」并进 `releaseSpyStore`（`:1097`）⇒ 只留一个假 Store 类型。
- **状态**：accepted（**简报约束下的合理妥协** ⇒ 测试代码打磨，不进修复轮）

## M701 · T53.24 的 `open` 闭包**丢弃了句柄**（回归成「开库成功」时不会 Close）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 的任务评审 Minor 9
- **位置**：`cmd/gateway/main_test.go:1561` / `:1566` / `:1571`
  （`open: func() error { _, err := openPoolStore(ts.accounts, badDSN); return err }`）
- **事实**：若回归成「开库成功」，句柄不会 `Close`；不过同处 `err == nil` 会先 `t.Fatalf` ⇒ **无实际泄漏**。
- **为什么重要**：**无实际影响** ⇒ 只是不严谨。
- **处置建议**：后续改这条用例时把句柄接住并 `t.Cleanup` 掉。
- **状态**：accepted（**无实际泄漏** ⇒ 不改代码）

## M702 · `secretKVRe` 的值字符集不含 `&` / `;` ⇒ 含这两个字符的凭据**只抹掉前半截**

- **来源卡**：[X-6](tasks/X-6.md) · 任务评审 Minor 3
- **位置**：`internal/imgapi/assets.go` 的 `secretKVRe`（值字符集 `[^\s"'&;]+`）；
  同族形状：`internal/imgapi/errors.go` 的 `labelledSecretRe`（值字符集同样不含 `&` / `;`）
- **事实**：`sig=ab&cd` ⇒ 抹成 `sig=***&cd` ⇒ **后半截留在错误文本里**。
- **为什么重要**：概率低（sig 是十六进制 / base64url）⇒ 但方向上是**漏抹**。
- **处置建议**：要么放宽值字符集（当心别吞掉 `;` 分隔的诊断信息），要么像 `assets.go` 的 `safeErr` 那样
  把这条**已知边界写进注释**。
- **状态**：todo（**漏抹面** ⇒ 属必须修 ⇒ 整枝评审时一并处置）

## M703 · `internal/proxy/sticky.go` 里占位符名写了两份（`known` 映射与 `Replacer` 键集）

- **来源卡**：[X-6](tasks/X-6.md) · 任务评审 Minor 6
- **位置**：`internal/proxy/sticky.go` 的 `known` 映射 与 `sticky.go:117-121` 的 `Replacer`
- **事实**：两处各写一份占位符名 ⇒ 将来给 `Replacer` 加 `{foo}` 而忘改 `known`
  ⇒ `{foo}` 被**误报**成「未识别的占位符」（**误报，不是泄漏**）。
- **为什么重要**：只影响诊断信息的准确性 ⇒ 不影响安全。
- **处置建议**：从**同一份切片**生成 `Replacer` 与 `known`。
- **状态**：todo（**可维护性** ⇒ 与 M702 一起在整枝评审时处置）

## M704 · 账本 M23 被标成 `fixed`，但它剩的**一半**（「按错误码归一化 + 只留可判定的信号」）还开着

- **来源卡**：[X-6](tasks/X-6.md) · 任务评审 Minor 8
- **位置**：`docs/orchestration/deferred-minors.md` 的 **M23** 节的状态行
- **事实**：状态字段写的是 `fixed（commit ffd9e7d）`，而该节正文里还留着「剩下的一半归 P2-7」
  ⇒ 将来 grep `fixed` 会以为 M23 整条收完。
- **为什么重要**：**账本诚实性**问题（不影响代码）。
- **处置建议**：状态行补一句「（剩余部分归 P2-7）」⇒ 或等 P2-7 真做完后一起收。
- **状态**：todo（**账本诚实性** ⇒ 下一轮改账本时顺手补上）

## M705 · X-6 报告 §六 的**误抹清单不准确** ⇒ 会误导 triage

- **来源卡**：[X-6](tasks/X-6.md) · 任务评审 Minor 5
- **事实**：按新形状逐条推过（Go regexp 是 leftmost-first 语义）：
  **会**被抹的是 `valid=1` / `void=1` / `sid=abc` / `monkey=1`（关键词在**整段末尾**）
  以及任何 `…_id` / `…_key` 形态（`client_id=` / `xapi_key=`）；
  **不会**被抹的是 `provided=x`（末尾是 `ed`）、`tokenizer=1`（`token` 后面不是分隔符）、`secretary=x`、`keyboard=y`。
  报告 §六.1 把 `provided=x`、§六.2 把 `tokenizer` / `secretary` / `keyboard` 列进了误抹清单 ⇒ **这四条其实没被抹**。
- **为什么重要**：**取舍方向本身没问题**（卡片明说「不许为了少误抹而收窄」），
  但清单不准会让协调方**误判影响面**。
- **处置建议**：**以本条为准**；报告是历史记录不改 ⇒ 引用误抹面时用本条清单。
- **状态**：fixed（本条就是订正 ⇒ **以本条清单为准**）

## M706 · `internal/cliconf` 的 `redactLine` 只认 **DSN** 形态 ⇒ 配置文件里的**代理口令 / 节点注册密钥**会原样进错误文本

- **来源卡**：[P5-3](tasks/P5-3.md) —— 修复轮 1/5 的**协调方独立验收**（探针打到真实 `internal/cliconf` 代码上测出来的）
- **位置**：`internal/cliconf/cliconf.go` 的 `redactLine` 与 `redactUserinfo`
- **事实**：`redactLine` 只做两件事 ——
  ① `redactUserinfo`：把 `://…@…` 的整段 userinfo 换成 `[口令已隐藏]`；
  ② 用 `internal/pgdsn.Passwords` 把 **DSN 形态**（URL / 关键字-值 / query）的口令换成 `[口令已隐藏]`。
  ⇒ **它只认识 DSN** ⇒ 配置文件里写成 **`proxy=1.2.3.4:8080:bob:<代理口令>`** 的行，
  **口令原样留在错误文本里** ⇒ 一路进 `cmd/gateway/main.go` 的 `fmt.Fprintln(stderr, "error:", err)`。
  ⚠️ **触发条件恰好是最容易出事的那种**：这一行之所以被回显，是因为它**漏了 `-` 前缀**
  （配置文件要求每行以 `-` 开头）⇒ 运维漏写一个横杠 ⇒ 整行（含真实口令）被打印出来。
  同族形态还有 `-proxy-token`（粘性网关口令）与 **`-control-secret`（节点注册密钥）** ——
  `control-secret=<密钥>` 这一行漏了 `-` ⇒ **节点注册密钥**进 stderr ⇒ 进了日志 / 告警 / 工单。
- **探针实测**（真实 `internal/cliconf` 代码，仓库外临时探针，跑完即删）：
  `proxy=1.2.3.4:8080:bob:placeholder-proxy-pw` ⇒ 输出里 `placeholder-proxy-pw` **原样在**；
  而 DSN 的五种形态（URL / 关键字-值 / 带引号 / query / percent 编码）**都已被抹掉** ✔。
- **为什么重要**：与 P5-3 那个修复轮要解决的是**同一类**泄漏（凭据进错误文本），
  只是**凭据种类**不同；而节点注册密钥的泄露后果**比 DSN 口令更重**
  （拿到就能冒充节点注册进控制面）。
- **处置建议**：`redactLine` 再过一遍 **`internal/util.RedactProxy`** ——
  它**已经认四段式**（`host:port:user:pass`）与 URL 形态，是 X-6 刚落地的 canonical helper；
  `internal/util` 是 **stdlib-only 叶子包** ⇒ `internal/cliconf` 引它**不成环**（引之前照例确认一下）。
  另外**敏感键名**（`control-secret` / `proxy-token` / `*-password` / `*-secret` / `*-token`）的
  `key=value` 形态也该抹 —— 光靠「认出地址形态」盖不住 `control-secret=xxx`。
- **状态**：todo（**凭据泄漏** ⇒ 必须修 ⇒ 归 **P5-3 的下一个修复轮**处理；
  ⚠️ **不许**并进 X-6 —— X-6 的范围是 `internal/imgapi` + `internal/proxy` + `internal/util`，不含 `internal/cliconf`）

## M707 · `internal/util.RedactProxy` 的函数头注释**没写 IPv6 方括号这一支** ⇒ 复用方（X-10）会按错的理解接线

- **来源卡**：[X-6](tasks/X-6.md) · 修复轮 1/5 **范围复评** Minor 2
- **位置**：`internal/util/redact.go` 的函数头注释「# 认的写法(与 internal/proxy.Normalize 支持的写法一致)」那一段
- **事实**：那一段只列了四种写法（`scheme://…` / `user:pass@host:port` / `host:port:user:pass` / `host:port`），
  **没写**修复轮 1/5 刚落地的方括号支：`[ipv6]:port` **原样放行**、`[ipv6]:port:user:pass` 变 `***`。
- **为什么重要**：**注释是复用的依据** —— [X-10](tasks/X-10.md) 要复用这个 helper
  （卡片里明写「本卡要把那个函数的签名与用法写清楚（写进注释）」）⇒ 注释缺这一支 ⇒
  复用方可能以为「方括号写法一律 `***`」或「一律原样」，两种理解都会写出错的接线。
- **处置建议**：在函数头注释里补一行，写清方括号支的两种行为；**或**在 X-10 的简报里
  显式写这一支的行为（本轮简报要求「`internal/util/redact.go` 的其余部分(注释)不许动」
  ⇒ **不是执行者的过失**，是卡片约束与文档完整度之间的取舍 ⇒ 协调方自己补）。
- **状态**：todo（**文档完整性**，不漏凭据 ⇒ 不阻塞 ⇒ 整枝评审时或 X-10 派发时顺手补）

## M708 · `internal/util.RedactProxy` 的 `@` 写法分支遇到 IPv6 会**把方括号吃掉** ⇒ 输出不是合法地址

- **来源卡**：[X-6](tasks/X-6.md) · 修复轮 1/5 **范围复评** 的「范围外的观察」第 1 条
- **位置**：`internal/util/redact.go` 的 `user:pass@host:port` 分支（按**最后一个** `@` 切之后原样拼回）
- **事实**：`bob:pass@[::1]:8080` ⇒ 输出 `bob:xxxxx@::1]:8080` —— **方括号没了** ⇒
  输出**不是一个合法地址**（IPv6 必须带方括号）。⚠️ **口令没漏**（换成了 `xxxxx`），
  且这是**修复轮之前就有的行为**（改动前后一致）⇒ 只是**输出形态失真**。
- **为什么重要**：这个 helper 是**错误文本与日志**里打印代理地址的唯一出口 ⇒
  打印出来的地址不可用 ⇒ 排查时照着它去连会失败（不是安全问题，是可用性问题）。
- **处置建议**：该分支在 `@` 之后若 host 以 `[` 开头，就把方括号补回
  （`bob:xxxxx@[::1]:8080`）；**或者**明确把这一形态归入「认不出来 ⇒ `***`」。
- **状态**：todo（**输出形态失真**，不漏凭据 ⇒ 不阻塞 ⇒ 与 M707 一起在 X-10 派发时顺手处置）

## M709 · `internal/cliconf` 的 `maskTail` 会把**凭据片段之后的散文也一起抹掉** ⇒ 过度脱敏（方向安全）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 1/5 **范围复评** Minor 3
- **位置**：`internal/cliconf/cliconf.go` 的 `redactFragments`（`maskTail` 那一支）
- **事实**：`control-secret=abc 备注说明` ⇒ `备注说明` 也被抹成 `***`。
  这是**卡片方向**（「宁可多抹一点散文，也不能漏凭据」）的直接后果，
  执行者已在修复报告 §10.7 登记，**复评者明确认可、不要求改**。
- **为什么重要**：只是**诊断价值**损失（多抹了一句说明），**不漏凭据** ⇒ 不阻塞。
- **处置建议**：⚠️ **不要**在后续修复轮里顺手收窄 `maskTail` —— 收窄会重新打开泄漏口
  （`control-secret=my secret value` 这类「值里带空格」的写法就靠它兜住）。
- **状态**：todo（**过度脱敏**，方向安全 ⇒ 不阻塞 ⇒ 整枝评审时若觉得诊断价值不够再议）

## M710 · `internal/control/master/config.go` 的 JSON 规则文件解码错误**理论上可能带上出错字段的值**

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 1/5 **范围复评** 的「范围外的观察」第 3 条
- **位置**：`internal/control/master/config.go`（JSON 规则文件解码，错误用 `%w` 包着 `json` 的错误）
- **事实**：`json.UnmarshalTypeError` 可能把出错字段的值带进错误文本 ⇒ 理论上有回显风险。
  但该文件是**规则**文件，**不是凭据文件**（节点注册密钥在 `cmd/control/main.go` 的
  `节点名=密钥` 那个文件里，那条路径**不回显内容** ✔）⇒ 风险低。
- **为什么重要**：目前**没有**已知的凭据会经过这条路径 ⇒ 不阻塞；属于「将来有人往规则文件里
  塞凭据」时才会变成真问题。
- **处置建议**：将来若有卡片动 `internal/control` 的配置解析 ⇒ 那时把解码错误也过一遍脱敏；
  **本轮（修复轮 2/5）不许顺手改**（范围外）。
- **状态**：todo（**范围外的观察**，风险低 ⇒ 不阻塞 ⇒ 整枝评审时裁决）

## M712 · `internal/cliconf` 的 URL userinfo 兜底层**没有测试牙** —— ⚠️ **原登记的前提已被推翻**

（📌 **编号说明**：本账本的 `M711` 编号**被跳过、未使用** —— 是登记顺序造成的，不是漏登记。）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 2/5 **范围复评** 的「测试牙矩阵」N5
- **原登记**：`redactUserinfo` 这一层摘掉 ⇒ 测试仍全绿 ⇒ 没有牙；**但摘掉它不漏凭据**
  （规则 B 仍抹代理口令）⇒ 只作观察。
- ⚠️ **该前提在修复轮 4/5 之后已不成立** —— 复评（`P5-3-task5-fix4-rereview.md` §3.2）实测：
  规则 B 改成「值区域吃到行尾」之后，**裸形态**分支里这一层成了**唯一**挡住
  「口令后半截泄漏」的东西，摘掉它 ⇒ 测试仍全绿，但裸形态 URL 的口令后半截会漏
  （`http://bob:zorblax wickerbasket@midpart@1.2.3.4:8080` ⇒ `midpart` 漏出）。
- **处置** ⇒ 这条已升级为 **P5-3 修复轮 5/5 的 F10**（要补安全网 ＋ 补用例），**不再只是观察**。
  本条保留在账本里，作为**历史线索**：说明「冗余层」这个判断在**规则 B 改成吃行尾**之后失效了
  ⇒ **凡是声称「冗余层 ⇒ 不需要测试牙」的判断，都必须重新验证「摘掉它会不会漏」。**
- ⚠️ **前提在修复轮 5/5 之后又变了一次**（复评 `P5-3-task5-fix5-rereview.md` §2.7 第 2 条）：
  F10 补的安全网落地之后，**`userinfoURLMasked` 这一层的脱敏侧也变成无牙**
  （摘掉它 ⇒ 测试全绿、语料 423 行不变 ⇒ 现在是**靠安全网兜底**才不出事）
  ⇒ 单独登记为 **M722**；**拆安全网时必须同时给这一层补牙**。
- **状态**：todo（**测试牙观察**，方向安全 ⇒ 不阻塞；历史线索保留）

## M713 · 值**单独成一行**且不含任何凭据词 / 代理结构 ⇒ 原样回显（**脱敏器的固有局限**）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 3/5 **范围复评** 的「范围外的观察」第 2 条
- **位置**：`internal/cliconf/cliconf.go` 的 `maskAll` 那一支（`cliconf.go:366-367`）
- **事实**：一行只有 `hunter2` 或 `sk-live-0123456789abcdef` 这种**没有任何结构线索**的值
  ⇒ **原样回显**。原因是 `maskAll` 只在**片段名含凭据词**时才触发
  ⇒ **无结构的裸秘密在结构上就检测不出来**。
- **为什么重要**：⚠️ 这是**关键词 / 结构匹配型脱敏器的固有限制**（任何这类实现都做不到），
  **不是本卡能修的** ⇒ 真正的解法是**不让那一行被回显**（例如配置文件解析失败时**只报行号、
  不报内容**），属于**另一张卡**的议题。
- **处置建议**：将来若有卡片动「配置文件错误回显」的整体策略 ⇒ 把「是否要彻底不回显内容」
  当成一个**策略级**决定来讨论（代价是诊断价值下降）。**本卡不做。**
- **状态**：todo（**固有局限**，需要策略级决定 ⇒ 不阻塞本卡）

## M714 · 凭据**写在 `=` 左边**时，键名会被原样回显（`my-secret-value=1` ⇒ `my-secret-value=***`）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 3/5 **范围外的观察**第 3 条
  （执行者修复报告 §10.2 已记录）
- **事实**：`my-secret-value=1` 这一行 ⇒ 输出 `my-secret-value=***`
  ⇒ **键名**（它恰好长得像凭据）被原样回显，**值**被抹掉。
- **为什么重要**：⚠️ **方向安全**（真正是凭据的**值**被抹了）；这是**刻意的诊断价值取舍**
  —— 回显**键名**是为了让人看出「是哪个开关出的问题」。
  但它同时意味着：**当键名本身长得像凭据时，键名会外泄**。
- **处置建议**：若将来判定「键名也可能是凭据」（例如某个开关名就是密钥名）⇒ 再考虑收窄。
  **本卡不收窄**（收窄 = 诊断价值下降，且**值**仍被抹掉，方向安全）。
- **状态**：todo（**方向安全**的取舍 ⇒ 不阻塞 ⇒ 整枝评审时裁决）

## M715 · 规则 B 的判定改成看「值 → 行尾」整截 ⇒ `util` 的四段式分析可能把尾巴里的普通文本认成代理（**多抹**）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 4/5 执行者报告 §10 的 **N-1**（复评 §3.4 补登记）
- **位置**：`internal/cliconf/cliconf.go` 的 `hasProxyCredentialsIn` / `maskProxyRegion`（值区域 = 值 → 行尾）
- **事实**：`foo=bar a=1:2:3:4` ⇒ `foo=bar a=1:2:3:xxxxx`
  ⇒ 尾巴里恰好长得像四段式的普通文本被**当成代理口令**抹掉了。
- **为什么重要**：**方向安全**（多抹、不漏凭据）⇒ 只是**诊断价值**损失。
  但「值区域吃到行尾」这个做法让代理判定的**输入面变大** ⇒ 误判面随之变大。
- **处置建议**：将来若有卡片调「值区域」的边界 ⇒ 可以考虑「**值区域只到下一个敏感键值片段之前**」
  （P5-3 修复轮 5/5 的 F9 修复正是这么切的）⇒ 误判面自然收窄。**本轮不做。**
- **状态**：todo（**过度脱敏**，方向安全 ⇒ 不阻塞）

## M716 · 规则 B 命中时**值区域吃到行尾** ⇒ 同一行后面的片段被一起吞掉（**多抹**）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 4/5 执行者报告 §10 的 **N-2**（复评 §3.4 补登记）
- **位置**：`internal/cliconf/cliconf.go` 的规则 B 分支（`maskProxyRegion(line, …, len(line))`）
- **事实**：`proxy=1.2.3.4:8080:bob:zorblax -x=1` ⇒ `proxy=1.2.3.4:8080:bob:xxxxx`（`-x=1` 没了）；
  旧版是 `…xxxxx -x=1`。
- **为什么重要**：**方向安全**（多抹、不漏）⇒ 只是**诊断价值**损失。
  ⚠️ 但这一条与 P5-3 修复轮 5/5 的 **F9**（Critical：代理片段**之后**的敏感键值不再过规则 A
  ⇒ 凭据原样泄漏）是**同一处代码的两个方向** ⇒ F9 的修法必须**同时**把这条的方向收窄。
- **处置建议**：F9 修完之后重新评估本条是否还成立（可能已被顺带修掉）⇒ 整枝评审时复核。
- **状态**：todo（**过度脱敏**，方向安全 ⇒ 不阻塞 ⇒ 与 F9 一起复核）

## M717 · `maskAll` 的**消费点写了两份** ⇒ 单点摘掉不红（**测试牙被稀释** + 维护隐患）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 5/5 执行者报告 §12 第 1 条（执行者建议登记）
- **位置**：`internal/cliconf/cliconf.go` —— `redactFragments` 的 `case f.maskAll:` 与
  `maskFragmentsIndividually` 的 `case f.maskAll:`（两处各写一遍）
- **事实**：变异 N4a（只摘 `redactFragments` 那处）⇒ **没有用例红**；
  N4b（只摘 `maskFragmentsIndividually` 那处）⇒ **也没有用例红**；
  只有 N4c（**两处一起摘**）⇒ `BadLineMasksLoneSensitiveFragment`（父 + 2 子）才红。
- **为什么重要**：① **维护隐患** —— 「同一个消费点写两份」⇒ 将来改一处忘另一处 ⇒
  两处行为悄悄分叉；② **测试牙被稀释** —— 「摘掉这一层会不会漏凭据」这个问题的答案
  现在是「**要看摘几处**」⇒ 变异矩阵里 N4a / N4b 两条都「没红」很容易被误读成「这层没牙」
  （它其实有牙，只是牙长在**两处一起**）。
- **处置建议**：把 `maskAll` 的消费收敛到**一个**函数（例如
  `maskFragmentText(text, f) string`）⇒ 两处调用它 ⇒ 单点变异即可观测。
  ⚠️ 那是**重构**，会动到 F4 / F5 / F6 的既有语义 ⇒ **本卡不做** ⇒ 将来整枝评审时裁决。
- **状态**：todo（**维护隐患 + 测试牙稀释**，方向安全 ⇒ 不阻塞）

## M718 · 「有 `=`」那一支的**安全网**（判定说有凭据却抹不动 ⇒ 整段抹）在现有用例下**观测不到**

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 5/5 执行者报告 §12 第 2 条（执行者建议登记）
- **位置**：`internal/cliconf/cliconf.go` 的规则 B「有 `=`」分支里的 `if !ok { masked = fullyRedacted }`
- **事实**：变异 NEW-H（摘掉这一处安全网）⇒ **现有用例全绿**；
  执行者的分析是「它触发时区域里其实没有凭据（凭据在区域之外）⇒ 摘掉它不产生泄漏」
  ⇒ 它目前是**纯纵深防御**，**没有**用例钉住。
- **为什么重要**：**方向安全**（有这一层 ⇒ 判定与脱敏不一致时不会漏），
  但**没有测试牙** ⇒ 将来一次重构就能把它悄悄摘掉而**没有任何用例变红**。
  ⚠️ 这与 P5-3 修复轮 4/5 复评的 **F10**（裸片段分支缺同一层安全网）是**同一类**缺口
  —— 那一轮是「**缺一层**」，这一轮是「**两层里有一层没牙**」。
- **处置建议**：将来要么补一条能观测它的用例（构造「判定说有凭据、但 util 与 userinfo 兜底都抹不动」
  的输入），要么把它与裸片段分支的那一层**合并成一处**（⇒ 与 M717 一起做）。
- **状态**：todo（**无测试牙的纵深防御**，方向安全 ⇒ 不阻塞）

## M719 · X-7 的**危害描述被夸大**：溢出成负数**不等于**「立刻重试」（账号池有 `d <= 0` 兜底）

- **来源卡**：[X-7](tasks/X-7.md) 协调方独立验收时「顺手审一遍修复的前提」（2026-12-04）
- **位置**：`internal/pool/state.go:206`（`d := p.RetryAfter; if d <= 0 { d = DefaultCooldown }`）
  —— 受影响的**表述**在 X-7 卡片正文、`docs/orchestration/reports/X-7-report.md` 与提交 `b3f0ea0` 的信息里
- **事实**：卡片与报告都写「负数在账号池里意味着**立刻重试** ⇒ 一个正在被限流的号被马上又打一次」。
  ⇒ **与已提交代码不符**：账号池收到负的 `RetryAfter` 时走 `d <= 0` 分支 ⇒ 被兜成
  `DefaultCooldown`（**60 秒**）⇒ 是「**太早**重试」，**不是**「立刻」重试。
- **为什么重要**：**文档准确性**（不阻塞）。真实的危害其实有**两个方向**：
  ① 溢出路径 ⇒ 冷却只有 60 秒 ⇒ **限流中的号被过早再打一次**；
  ② 非溢出的荒谬值（如 body 里 `{"retry_after": 5e9}` ≈ 158 年）⇒ `now.Add(158 年)`
  ⇒ **号被钉死几百年** ⇒ 这条才是「荒谬值」真正危险的地方。
  ⇒ X-7 的**交付行为是对的**（有上限的正数），只是**理由说反了分量**。
- **处置建议**：将来有人再读 X-7 的卡片/报告/提交信息时，**别被「立刻重试」带偏**；
  若要改文案，把「立刻重试」改成「**太早重试（60 秒兜底）**」并补上第 ② 条危害。
- **状态**：todo（**文档准确性**，不阻塞）

## M720 · 代理片段里的空格被 percent 编码成 `%20` ⇒ **诊断价值回退**（与 F13 同根因）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 5/5 **范围复评** §2.6
- **位置**：`internal/util/redact.go` 的 `analyzeProxy` 的 `://` 分支（`info.masked = u.String()`）
  —— 由 `internal/cliconf` 的规则 B 触发
- **事实**：`accounts-dsn=postgres://u:zzM1@127.0.0.1:1/db foo=bar`
  ⇒ 基线（`e562fb6`）`…/db foo=bar`（空格保住、行结构看得出来）
  ⇒ HEAD（`5a91d3b`）`…/db%20foo=bar`（**空格被编码**）。
- **为什么重要**：**诊断价值**回退（行结构看不出来）—— **不涉及任何凭据 ⇒ 不是泄漏**
  ⇒ 只算 Minor。⚠️ **别把 `%20` 当成「安全」**：它只是不可读，
  同一段代码里 `%20` 后面**可能**跟着**原样的口令**（这正是 F13）。
  ⇒ 与 F13 **同根因、同引入点**（`aa2fe78`）。
- **处置建议**：与 **F13** 一起修 —— 复评给的「方向 2」能顺带修掉它，
  「方向 1」修不了；或将来把 `analyzeProxy` 的 `://` 分支从 `u.String()`
  改成**字符串拼接**（保留原始空格，形状知识仍只在 `internal/util`）。
- **状态**：todo（**多抹 / 可读性**方向，方向安全 ⇒ 不阻塞）

## M721 · T53.50 的用例**硬编码了 `internal/util` 的掩码标记** `xxxxx` ⇒ 跨包耦合、可能假红

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 5/5 **范围复评** §2.7 第 1 条
- **位置**：`internal/cliconf/cliconf_test.go:647`（`keep: "bob:xxxxx@1.2.3.4:8080"`）
- **事实**：用例把 `internal/util` 用的掩码字面量 `xxxxx` 写进了 `internal/cliconf` 的用例
  ⇒ `internal/util` 哪天改标记 ⇒ **假红**（测试红，但代码没问题）。
- **为什么重要**：**跨包耦合** —— `internal/cliconf` 不该知道被依赖包 `internal/util` 的实现细节
  （形状知识归 `internal/util` 独有，见 P5-3 的全局约束）。
  ⚠️ 注意：断言「`xxx` 出现没出现」**不是**恒真（整段被抹时它就不出现 ⇒ 断言本身有牙），
  问题**只在**它绑死了别的包的字面量。
- **处置建议**：改成断言「**host:port 与用户名还在**」（例如断言 `1.2.3.4:8080` 与 `bob@`）
  ⇒ 既保住牙，又不耦合掩码字面量。
- **状态**：todo（**测试耦合**，不阻塞）

## M722 · `userinfoURLMasked` 的**脱敏侧自修复轮 5/5 起也没有牙了**（靠安全网兜底）

- **来源卡**：[P5-3](tasks/P5-3.md) · Task 5 修复轮 5/5 **范围复评** §2.7 第 2 条（变异 MUT-C）
- **位置**：`internal/cliconf/cliconf.go:562-564`（`userinfoURLMasked` 的掩码侧）
- **事实**：摘掉这一层 ⇒ **测试全绿**、**语料 423 行不变**（无新增泄漏）
  ⇒ 这一层现在**靠 F10 补出来的安全网兜底**才不出事。
- **为什么重要**：**观测点变了** —— M712 登记的前提（「摘掉它会漏口令后半截」）**已第三次过期**
  （第一次：规则 B 改成吃行尾；第二次：F10 补了安全网）。
  ⇒ 说明**每层安全网的牙都要单独验**，不能靠「上面还有一层会兜」推断。
- **处置建议**：随 **M712** 一起更新；将来若**拆掉或重构**那条安全网，
  **必须同时给这一层补一条能观测它的用例**，否则会静默退化成「谁在兜底说不清」。
- **状态**：todo（**测试牙观察**，方向安全 ⇒ 不阻塞）

## M723 · 四段式代理**形态不同**的回显挡不住 —— 脱敏只对「逐字相同」的地址与「像 URL 的片段」生效

- **来源卡**：[X-10](tasks/X-10.md) 修复轮 1/5 的独立评审（2026-12-04）· 评审报告 §Q3
- **位置**：`internal/imgapi/imgapi.go` 与 `internal/auth/auth.go` 的 `proxyErrText`
  （`strings.ReplaceAll(text, addr, "<proxy>")` + URL 形态的那条正则）
- **事实**：脱敏只对「**逐字相同**」的地址与「**像 URL 的片段**」生效；
  上游若回显**四段式**（`host:port:user:pass`，没有 `://`）但**形态与我们传进去的不同**，
  `Error()` 文本里就会带口令（评审探针第 ② 行实测）。
- **为什么重要**：**今天不可达** —— 已复核 `tls-client@v1.15.1 connect.go:99-105`
  是**逐字回显**我们传进去的那一串（`url.Error.URL` 字段与 `invalid url \`…\`` 都是原样）
  ⇒ 我们逐字替换**必然命中** ⇒ 属**形态边界**，不是活漏洞。
- **处置建议**：**触发条件**写清 —— 上游一旦改写回显形态（例如把 userinfo 拆开、
  或先 `url.Parse` 再 `u.String()`），第 ② 行那种漏就会变成活的；
  那时再开一轮收口（把「四段式」也纳入逐字替换的候选形态即可），今天不必猜。
- **状态**：todo（**形态边界**，今天不可达 ⇒ 不阻塞）

## M724 · 卡片要求的变异①（只改 `set proxy` 分支的**调用点**）**不会**让任何用例变红

- **来源卡**：[X-10](tasks/X-10.md) 修复轮 1/5 的独立评审（2026-12-04）· 评审报告 §Q4
- **位置**：卡片《验收》的「变异自证」第一条；`internal/imgapi/proxy_test.go`（钉的是 `proxyError` 纯函数）
- **事实**：只改 `internal/imgapi/imgapi.go` 的**调用点**
  （`proxyError(...)` → `fmt.Errorf("imgapi: set proxy: %w", err)`）⇒ **全仓仍绿**；
  真正变红的是**连 `proxyError` 的 helper 体一起改**（那才是「恢复原样」）。
- **为什么重要**：**不是执行者造假** —— 那条分支**今天不可达**
  （上游 `tls-client` 把「地址解析失败」这个错误**吞掉**并返回 nil ⇒ `SetProxy` 不报错），
  且 `imgapi.New` 用的 HTTP 客户端**不可注入** ⇒ 按协调方「不许伪造上游行为」的口径，
  **调用点钉不住** ⇒ 这是**验收条款的措辞问题**，不是实现缺陷。
- **处置建议**：写清「**形状由纯函数用例钉住**；调用点不可达 ⇒ 无调用点用例」；
  将来若要让调用点有牙，得先让 HTTP 客户端**可注入**（那是另一次重构）。
- **状态**：todo（**验收条款措辞问题**，不阻塞）

## M725 · `internal/imgapi` 与 `internal/auth` 的**脱敏形状不一致**；`urlInTextRe` 会把上游自带示例 URL 的 userinfo 一起抹掉

- **来源卡**：[X-10](tasks/X-10.md) 修复轮 1/5 的独立评审（2026-12-04）· 评审报告 §Q2 / §Q6
- **位置**：`internal/imgapi/imgapi.go` 的 `proxyErrText`（用包内 `redactURL` —— **抹掉整个 userinfo**）
  vs `internal/auth/auth.go` 的 `proxyErrText`（用 `util.RedactProxy` —— **保留用户名**）；
  两边的 `urlInTextRe` 都会把上游**自带示例 URL** 的 userinfo 一起抹掉
  （`make sure to specify full url like https://username:password@hostname.com:443/`）
- **事实**：同义错误文本的脱敏形状**不一致**
  （`http://user:pass@host` ⇒ imgapi 给 `http://host`，auth 给 `http://user:xxxxx@host`）；
  上游示例 URL 里的 `username:password` 形状被抹掉 ⇒ 读者看不到上游期望的写法。
- **为什么重要**：**不漏凭据** ⇒ 只是**一致性 / 诊断价值**问题 ⇒ Minor。
- **处置建议**：统一成一种形状（建议都用 `util.RedactProxy` —— 保留用户名、只抹口令，
  诊断价值更高，且**形状知识仍只有 `internal/util` 一份**）；
  上游示例 URL 的 userinfo 属**误伤** ⇒ 可以把 `urlInTextRe` 的匹配范围收窄
  （只抹**我们自己传进去**的那个地址，不动别的 URL）。
- **状态**：fixed（commit `6ad6a6f` —— 三处脱敏形状统一成 `util.RedactProxy`（保留用户名、只抹口令）：代理错误那条路全部走 `internal/util` 一份，`internal/imgapi` 不再抹掉整个 userinfo）

## M726 · `docs/orchestration/check_minor_status.py` 在 **GBK 控制台**上打印 `⇒` 会 `UnicodeEncodeError` 崩掉 ⇒ **退出码恒为 1**

- **来源卡**：[X-10](tasks/X-10.md) 修复轮 1/5 的独立评审（2026-12-04）· 评审报告 §I-2 复现
- **位置**：`docs/orchestration/check_minor_status.py` 的两处 `print("\n\u21d2 …")`
- **事实**：Windows 默认控制台编码是 **GBK** ⇒ 打印 `⇒`（U+21D2）抛
  `UnicodeEncodeError: 'gbk' codec can't encode character '\u21d2'`
  ⇒ 脚本**在最后一行崩掉** ⇒ **退出码恒为 1**（哪怕账本一条未分诊都没有）。
  实测：`PYTHONIOENCODING=utf-8 python docs/orchestration/check_minor_status.py` ⇒ 退出码 **0**；
  不设时 ⇒ 退出码 **1**。
- **为什么重要**：这个脚本是账本的**一致性闸门** ⇒ 在 Windows 上它**永远红**
  ⇒ 闸门等于没有（后来人会以为账本有问题，其实是控制台编码）。
- **处置建议**：两处 `⇒` 换成 ASCII（`->`），或给脚本开头加
  `sys.stdout.reconfigure(encoding="utf-8")`；**别**用 `errors="replace"` 糊过去。
- **状态**：todo（**工具可用性**，不阻塞；账本本身没问题）

## M727 · 「代理错误拼装 + 链上脱敏」现在**抄了三份**（imgapi / auth / proxy 各一份）⇒ 维护隐患

- **来源卡**：[X-10](tasks/X-10.md) 修复轮 1/5 协调方验收时的观察
- **位置**：`internal/imgapi/imgapi.go`（`proxyErr` / `proxyInnerErr` / `proxyErrText` / `urlInTextRe`）、
  `internal/auth/auth.go`（**同名四件**）、`internal/proxy/probe.go`（**同名四件**）
- **事实**：为了让三个包各自不 import 别的包，修复轮 1/5 把同一套「代理错误拼装 + **链上**脱敏」逻辑
  **抄了三份**（只有**代理形状知识**仍只有 `internal/util` 一份）。
- **为什么重要**：**这正是 `internal/util` 当初被拆出来的原因** ——
  `internal/util/redact.go` 的包注释原话：「以前有两份**手工对齐**的实现 ⇒ 两份迟早漂 ⇒
  漏掉的新写法会被退化成『原样返回』⇒ **口令泄漏**」
  ⇒ 现在同一类复制又出现了一次，而且是**凭据面**上的（三份里只要有一份漏改，就是一个洞）。
- **处置建议**：开新卡 [X-11](tasks/X-11.md)：把这套逻辑（连同**凭据词脱敏**）收敛到 `internal/util` 一份，
  三个包共用 ⇒ 顺带解决 **M725**（三处脱敏形状不一致）。
- **状态**：fixed（commit `6ad6a6f` —— 「代理错误拼装 + 链上脱敏 + 凭据词脱敏」收敛到 `internal/util/proxyerr.go` + `internal/util/secrets.go` 一份，`internal/imgapi` / `internal/auth` / `internal/proxy` 三处本地副本已删）

## M728 · 「口令被拆成碎片 / 换种编码回显」这一层仍挡不住（`internal/auth` 没有凭据词脱敏）

- **来源卡**：[X-10](tasks/X-10.md) 修复轮 1/5 执行者顾虑 3（**M398 的残余面**）
- **事实**：X-10 把 `internal/auth` / `internal/imgapi` 的**代理**错误分支收口了（原文 + 错误链），
  但**自由文本**里若出现被**拆片**或**换编码**的凭据（上游把口令拆开回显），
  `internal/auth` **没有** `internal/imgapi` 那套凭据词脱敏（`token=` / `password=` / 邮箱 / JWT / cookie）⇒ 挡不住。
- **为什么重要**：巡检报告与网关响应最终吃的就是错误文本 ⇒ 这一层是**残余面**；
  但识别「拆片」是**无限战线** —— 卡片 M398 的原话：「**不要求**在 `authrefresh` 里实现
  『拆开回显』的识别（那是无限战线）」⇒ **不要求**现在做拆片识别。
- **处置建议**：随 [X-11](tasks/X-11.md) 一起做（把**凭据词脱敏**也收敛到 `internal/util` 一份，auth 与 imgapi 共用）⇒
  「拆片识别」本身**不做**，只把边界写清楚。
- **状态**：fixed（commit `6ad6a6f` —— 凭据词脱敏收敛到 `internal/util.RedactSecrets`，`internal/auth` / `internal/proxy` 的代理错误文本**新增**了这一层兜底；「口令被拆片 / 换编码」的识别这一层**仍不做**（无限战线，见本条「处置建议」））

## M729 · `internal/imgapi` 的包级注释与 `redactSecrets` **薄转发**仍指向本包实现（实际已下沉到 `internal/util`）

- **来源卡**：[X-11](tasks/X-11.md) 执行者顾虑 4（协调方验收时确认）
- **位置**：`internal/imgapi/imgapi.go` 的包级注释（「凡是把上游响应体拼进文本的地方,一律走 redactSecrets」）
  与 `internal/imgapi/errors.go:311` 的一行薄转发 `func redactSecrets(text string) string { return util.RedactSecrets(text) }`
- **事实**：实现**已经下沉到 `internal/util.RedactSecrets`**（全仓唯一的一份），
  但 `internal/imgapi` 里**留了一个薄转发**（让本包既有用例与调用点不必改）⇒ 读代码的人可能以为实现还在本包。
- **为什么重要**：**可读性 / 文档准确性**（不阻塞、不涉及凭据）。
  ⚠️ 薄转发本身是**卡片明确允许**的（「不许留副本、不许留『薄封装转发』以外的重复逻辑」）⇒ **不是缺陷**。
- **处置建议**：将来若要连转发一起删（连同本包调用点改成 `util.RedactSecrets`），
  一并把包级注释改成指向 `internal/util`；**不要**只删转发不改注释。
- **状态**：fixed（commit `57e3a8e` —— `internal/imgapi` 的包级注释与 `redactSecrets` 薄转发的注释都改成明确指向 `internal/util`；转发按卡片要求保留）

## M730 · 上游示例 URL 的**可读性回退**：统一成 `util.RedactProxy` 后，`xxxxx@host` 被**邮箱规则**认走

- **来源卡**：[X-11](tasks/X-11.md) 执行者行为变化清单第 4 条（协调方验收时复核确认）
- **位置**：`internal/util/secrets.go` 的 `emailRe` 与 `internal/util/proxyerr.go` 的 URL 脱敏**先后顺序**
- **事实**：上游的错误文案里常带一个**示例 URL**（如
  `make sure to specify full url like https://username:password@hostname.com:443/`）：
  - **X-11 之前**（`internal/imgapi` 的旧实现，用 `redactURL` 抹整个 userinfo）⇒ 输出 `https://hostname.com:443/`；
  - **X-11 之后**（统一用 `util.RedactProxy`，保留用户名）⇒ 口令先被抹成 `xxxxx`，
    剩下的 `xxxxx@hostname.com` 又被**邮箱规则**认走 ⇒ 输出 `https://username:***:443/`（**读起来是坏的**）。
- **为什么重要**：**诊断价值**回退（不涉及任何真实凭据 ⇒ **不是泄漏**）⇒ 只算 Minor。
  ⚠️ 收窄 `urlInTextRe` 的匹配范围会引入「哪些 URL 是我们自己的」这种**新形状知识** ⇒ 执行者**故意没做**。
- **处置建议**：若要修，方向是「**代理脱敏之后再跑一遍邮箱规则**」或「让代理脱敏产出的 `xxxxx` 不再进邮箱规则」——
  **不要**靠收窄 URL 正则来解（那会把形状知识散到第二个地方）。
- **状态**：todo（**诊断价值**方向，方向安全 ⇒ 不阻塞）

## M731 · 裸形态代理地址（`user:pass@host:port` / `host:port:user:pass`）的口令过 `util.RedactText` **仍在**

- **来源卡**：[X-12](tasks/X-12.md) 任务评审 **I-1**（协调方复核确认）
- **位置**：`internal/util/text.go` 的 `RedactText`（URL 形状走 `urlInTextRe`，其余走 `RedactSecrets`）
- **事实**：`urlInTextRe` 只认 `scheme://` 开头；`emailRe` 要「字母顶级域」⇒
  `user:pass@host:port` 这种**裸形态**两道都不认 ⇒ 口令**原样**留在文本里。
- **为什么重要**：**凭据面**（代理口令是凭据）⇒ 方向上该修。
  ⚠️ 但**这是卡片自身定的口径留下的洞**（`RedactText` 的定义就是「URL 形状 + 凭据词」），不是实现跑偏。
- **处置建议**：修它要动 `RedactProxy` 的**形状判据**（它现在只认三种形态）⇒ 会碰 X-6 已归档的语义
  ⇒ **归整枝评审（X-4）**，且要与 M721（掩码标记硬编码）一起做。
- **状态**：todo（**必须修**方向；本轮 X-12 明确不碰）

## M732 · 判死理由那处 `util.RedactText` **无用例有牙**

- **来源卡**：[X-12](tasks/X-12.md) 修复轮 1 · 协调方独立验收的变异④
- **位置**：`internal/pool/refresh.go` 里 `RefreshFailure.Reason` 的**判死（Deaths）**写入点
- **事实**：把那处 `util.RedactText(outcome.reason)` 去掉 ⇒ **全量测试依然全绿** ⇒ 没有用例钉住它。
- **为什么重要**：**防御纵深缺护栏**（不是「唯一的防线」—— 判死理由通常是我们自己写的短标签，
  如 `refresh_token_invalidated` ⇒ 本身不含凭据）⇒ 属 Minor，不进修复循环。
- **处置建议**：补一条用例（判死理由里带邮箱/DSN 口令 ⇒ 报告里看不到真实值）。
- **状态**：fixed（commit `42dae8e` —— 新增 `TestRefreshDeathReasonHasNoCredentials`：上游判死理由带邮箱 + DSN 口令 ⇒ 报告的 `Deaths` 里两个真实值都不出现；协调方独立复现：摘掉 `util.RedactText(outcome.reason)` ⇒ **真红**）

## M733 · `internal/pool` 的**包级注释里没写死「报告的每一段文本都要过 `util.RedactText`」**

- **来源卡**：[X-12](tasks/X-12.md) 修复轮 1 · 实现者顾虑 1
- **位置**：`internal/pool` 的包级注释
- **事实**：修复轮 1 选了方案 (b) ⇒ `releaseFailureReason` **只拼字符串、不脱敏**，
  脱敏统一在**写进报告的写入点**做（当前 6 处写入点已全部补齐）。
  ⇒ **将来新增报告写入点而忘了过 `util.RedactText`，就会漏**（而没有编译期或测试期的提醒）。
- **为什么重要**：这是**约定没有落到纸面** ⇒ 下一个人加写入点时看不到规则。
- **处置建议**：在 `internal/pool` 的包级注释里写死这条规则（哪个字段是「产品产物」、写入前必须过哪一道）。
- **状态**：fixed（commit `42dae8e` —— `internal/pool` 的**包级注释**（`store.go`）写死「本包产出的报告 / 失败明细里的每一段文本，写入前必须过 `util.RedactText`」+ 四条「为什么」；只加注释，未重构本包）

## M734 · 扫描器/刷新器的**顶层错误**仍原样返回存储层文本

- **来源卡**：[X-12](tasks/X-12.md) 实现者顾虑 1
- **位置**：`internal/pool/expiry.go` 与 `internal/pool/refresh.go` 里 `Sweep` 返回的那个顶层 error
- **事实**：扫描器的**失败明细**已经过了 `util.RedactText`；但 `Sweep` 本身返回的那个 error
  （来自 `ListExpired` / `ClaimForMaintenanceIDs` 等）**原样**来自存储层。
- **为什么重要**：这条路径的文本**只受 `pool.Store` 契约**（本卡新写死的那条）保护
  ⇒ 不是洞，但**少一道**。⇒ **刻意取舍**：给顶层错误脱敏会**破坏 `errors.Is` 分类**
  （调用方要靠 `ErrLeaseLost` / `ErrNotFound` 判定）⇒ 方向上宁可保留分类。
- **处置建议**：不单独修；靠 `pool.Store` 契约兜住即可（契约已写死）。
- **状态**：accepted（**刻意取舍**：错误分类不许丢；契约兜底）

## M735 · `openFileReason` 的**兜底/nil 分支无用例**

- **来源卡**：[X-12](tasks/X-12.md) 任务评审 **m-2**
- **位置**：`cmd/gateway/import.go` 的 `openFileReason`
- **事实**：主路径（`*fs.PathError` ⇒ 取底层原因）有用例；**兜底分支**（错误不是 `*fs.PathError`，
  于是把路径从文本里抹掉再重包）与 **nil 分支**没有用例。
- **为什么重要**：覆盖率缺口（兜底路径难触发 ⇒ 难测）⇒ Minor。
- **处置建议**：补一条「错误不是 `*fs.PathError`」的用例（可用一个自定义 error 触发）。
- **状态**：fixed（commit `42dae8e` —— 新增 `TestOpenFileReasonFallbackAndNilBranches`：兜底分支（路径与路径里的邮箱都不出现 + `errors.Is` 仍成立）、路径不在文本里（原样返回）、nil 分支；协调方独立复现：兜底改原样返回 ⇒ **真红**、`Unwrap` 返 nil ⇒ **真红**）

## M736 · `TestRedactText_SameAsProxyErrText` **近乎恒真**，且两边 `TrimSpace` 口径不一致

- **来源卡**：[X-12](tasks/X-12.md) 任务评审 **m-3**
- **位置**：`internal/util/text_test.go`
- **事实**：该用例断言 `RedactText` 与 `proxyErrText` 的结果一致，而两者现在**共用**同一个实现
  ⇒ 断言近乎恒真；且 `proxyErrText` 末尾有 `TrimSpace`、而 `RedactText` 没有 ⇒ 两边口径本就不完全一致。
- **为什么重要**：**恒真断言没有牙**（项目硬约束：不要恒真断言）⇒ Minor。
- **处置建议**：要么改成断言**具体行为**（例如「`RedactText` 不做 TrimSpace、`proxyErrText` 做」，
  把口径差显式写下来），要么删掉这条恒真用例。
- **状态**：fixed（commit `42dae8e` —— 恒真断言换成 `TestRedactText_SameRedactionAsProxyErrText`：断言**具体行为差**（`RedactText` 保留首尾空白 / `proxyErrText` 去掉）+ 两边真实值都不出现 + 诊断片段都在；协调方独立复现：去掉 `proxyErrText` 末尾的 `TrimSpace` ⇒ **真红**）

## M737 · 实现报告的**措辞**：BASE 写错 + 「`errors.As` 仍成立」说过了

- **来源卡**：[X-12](tasks/X-12.md) 任务评审 **m-1 / m-5**
- **事实**：
  ① 报告里 BASE 写成 `fade309`（应是派发那一提交 `a371661`）；
  ② 报告 §六.3 写「`errors.As` 仍成立」—— 实测 `As(*fs.PathError)` = **false**，
     卡片只要求 `errors.Is(err, fs.ErrNotExist)` 成立（那条**成立** ✔）。
- **为什么重要**：**归档记录与事实不符** ⇒ 读者会被误导（以为 `errors.As` 也保住了）。
- **处置建议**：订正报告措辞（归档前改一句即可）。
- **状态**：fixed（commit `4f52d9f` —— X-12 报告的 BASE 订正为 `a371661`；「`errors.As` 仍成立」订正为「**只有** `errors.Is(err, fs.ErrNotExist)` 成立」（协调方实测：`errors.As(err, &*fs.PathError)` = **false**））

## M738 · `util.RedactText` 会把 URL 的 **query / fragment 抹掉**

- **来源卡**：[X-12](tasks/X-12.md) 实现者顾虑 4
- **位置**：`internal/util/text.go` 的 `RedactText`（复用 `RedactProxy` 的既有语义）
- **事实**：`RedactProxy` 处理整条地址时会连 **query / fragment** 一起重写 ⇒
  `RedactText` 用在**需要保留 query 的诊断文本**上会丢信息。
- **为什么重要**：方向对（宁可丢信息），但**将来会踩坑** ⇒ Minor。
- **处置建议**：用之前先想清楚「这段文本里的 query 还要不要」；
  若要保留 ⇒ 给 `RedactText` 加一个保留 query 的变体（**不要**改 `RedactProxy` 的既有语义）。
- **状态**：todo（诊断价值方向）

## M739 · 真实 SDK 会话 id 与三个真实出口 IP 曾硬编码在**受版本控制的文件**里

- **来源卡**：[X-12](tasks/X-12.md) 轮次中另一个会话的脱敏提交（`960de0d`）
- **位置**：`docs/capture/2026-11-30-auth-openai-registration-flow.md`、
  `docs/superpowers/plans/2026-11-30-p1-pure-protocol-registration-login.md`、
  `internal/fingerprint/fingerprint_test.go`、`internal/turnstile/turnstile_test.go`
- **事实**：那几处硬编码的是**一次真实浏览器会话**的 SDK 会话 id 与作者本机的**真实出口 IP**
  ⇒ 属「真实标识进仓库」。已由 `960de0d` 脱敏（会话 id → 全零 UUID、IP → RFC 5737 文档网段），
  且其中一个 fixture 的 requirements 是 **base64(JSON)** ⇒ 明文 grep 搜不到 ⇒ 那一段用**重新加密**处理。
- **为什么重要**：⚠️ **旧历史已经被推到 GitHub**（私有仓 `lingoox/gptrgtry`）⇒ 真值**仍在远端历史里**
  ⇒ 残留风险记在 [P0-8](tasks/P0-8.md) / [X-1](tasks/X-1.md)（用户已知情接受）。
  ⇒ 工作树这一层已干净（`960de0d`）。
- **处置建议**：若日后要把仓库转**公开** ⇒ 必须先做历史改写（另一个会话已在做）+ force push；
  且改写后要用「明文 + base64 + base64 内嵌」三路扫描复核（脚本在协调方的临时目录里）。
- **状态**：todo（**必须修**：真值在远端历史里 ⇒ 公开前必须改写历史并 force push；否则维持知情接受）

## M740 · 「两边输出必然不同」那条断言**被前两条逻辑蕴含** ⇒ 死分支

- **来源卡**：[X-13](tasks/X-13.md) 任务评审 **Minor-1**
- **位置**：`internal/util/text_test.go` 的 `TestRedactText_SameRedactionAsProxyErrText`
- **事实**：该用例先断言「`RedactText` 的输出**保留**首尾空白」，再断言「`proxyErrText` 的输出**没有**首尾空白」，
  随后的 `if got == want { t.Fatalf(...) }` ⇒ 在前两条都成立的前提下**永远不可能触发** ⇒ 死分支。
- **为什么重要**：项目硬约束是「不要恒真断言」⇒ 一条**永远不会红**的断言等于没有断言
  （还会让人误以为「两边口径差」被钉住了）。⇒ 方向安全（前面两条已把牙装上）⇒ **Minor**。
- **处置建议**：删掉那一条（牙在前两条），或改成**能真正触发**的断言（例如给一个两边输出**必然相同**的输入，
  断言它们逐字相同 —— 那才是「口径一致」的可观察点）。
- **状态**：fixed（commit `6cc07df` —— 死分支断言换成**能真正触发**的断言（选 (b)）：「无首尾空白 ⇒ 两边输出**逐字相同**」⇒ 变异（`RedactText`→`RedactSecrets`）⇒ **真红**（红在新断言上））

## M741 · M736 的 (a) 方案把「`TrimSpace` 空白口径差」**这个实现事实**钉进了用例

- **来源卡**：[X-13](tasks/X-13.md) 任务评审 **Minor-2**
- **位置**：`internal/util/text_test.go` 的 `TestRedactText_SameRedactionAsProxyErrText`
- **事实**：`proxyErrText` 末尾多一步 `TrimSpace`、`RedactText` 没有 ⇒ 用例把这条**当前实现事实**钉住了。
  ⇒ 将来若**有意**统一两边的空白口径（例如给 `RedactText` 也加 trim），这条用例会红，
  而「红了就改弱断言」正是我们要防的反应。
- **为什么重要**：不是缺陷（卡片明文允许这个方向，评审也判 (a) 站得住），
  但它把「口径差」从**实现细节**升格成**契约** ⇒ 将来动它要有意识地决定。
- **处置建议**：与 **M738**（`RedactText` 会抹掉 URL 的 query/fragment，同属「诊断价值方向」）一起处理 ——
  要么接受并把「两边口径差」写进 `internal/util` 的包级注释，要么改用 (b) 方案（只钉 `proxyErrText` 自己的脱敏保证）。
- **状态**：todo（诊断价值方向，与 M738 同级）

## M742 · `cmd/gateway/worker_test.go` 的 `TestWorkerLoopRunsOnInterval` **偶发假红**

- **来源卡**：[X-13](tasks/X-13.md) 任务评审 **Minor-3**（协调方本轮未撞到）
- **位置**：`cmd/gateway/worker_test.go` 的 `TestWorkerLoopRunsOnInterval`
- **事实**：该用例是**计时敏感**的（靠 ticker 的真实间隔断言）⇒ 在负载高时会偶发红。
  评审在一次「还原后全量」时撞到；单跑 `-count=10` 全绿；当时文件字节已按 sha1 还原为 HEAD ⇒ **不是**变异残留。
- **为什么重要**：**影响任何「还原后全量绿」的验收** ⇒ 变异自证若撞到它，
  就要多花一轮区分「真红」与「假红」⇒ 验收的可信度受损。
- **处置建议**：把它改成**不依赖真实时钟**的形态（例如注入可控的 ticker / 用足够宽的容差并显式注释为什么），
  或至少在卡片里写明「撞到这条 ⇒ 先单跑 `-count=10` 再判」。
- **状态**：fixed（commit `6cc07df` —— `TestWorkerLoopRunsOnInterval` 的下界改成**从 worker 启动时刻起算**（`stamps[2].Sub(start)`）⇒ 协调方实测：**30ms 调度扰动下旧写法红、新写法绿**；`-count=30` 与「2 个 CPU 空转进程」负载下 `-count=30` 均 **0 FAIL**；变异（ticker 改 `interval/10`）⇒ **真红**）

## M743 · `internal/pool` 的**新包级注释**与三处既有注释**内容重叠**

- **来源卡**：[X-13](tasks/X-13.md) 任务评审 **Minor-4**
- **位置**：`internal/pool/store.go` 的新包级注释 ↔ `expiry.go` / `quota.go` / `refresh.go` 三处既有注释
- **事实**：四处都在讲「报告文本写入前要过 `util.RedactText`」⇒ 同一句规则说四遍。
- **为什么重要**：**不是缺陷**（包级那处是「规则的总纲」，函数级那几处是「这一处的提醒」），
  但四份措辞将来会漂 ⇒ 漂的是**凭据面**上的东西。
- **处置建议**：包级那处写「规则 + 为什么」，函数级那几处**只留一句指回包级**（`// 见包注释：报告文本写入前必过 util.RedactText`），
  避免同一句话四处各写各的。
- **状态**：fixed（commit `6cc07df` —— `internal/pool` 的包级注释写死规则并加小标题「报告文本的硬规则」；三处 `Reason` 字段注释改成**一句指回包注释**；字段特有的信息（判死错误码 / 两道防线 / 抹的是凭据 / ID 不是邮箱）**全部保留**）

## M744 · X-13 报告的「32 个包 ok」与评审的「29 ok + 3 无测试」**说法不一致**

- **来源卡**：[X-13](tasks/X-13.md) 任务评审 **Minor-5**
- **事实**：协调方实测（`go test ./... -count=1`）：**32 个有测试的包全 ok、0 FAIL**，
  另有 **3 个包本身没有测试文件**（`internal/httpclient/bogdanfinn`、`internal/mailbox/mailclient`、`internal/pool/pooltest`）
  ⇒ 报告写的「32 个包 ok」**是对的**，评审的「29 个 ok + 3 个 [no test files]」**数错了**（把 32 写成 29）。
  ⇒ 报告措辞**不必改**。
- **为什么重要**：记录一下，免得下一轮有人照着评审的数字改报告、把对的改成错的。
- **处置建议**：不改报告；「包数」的口径统一按「有测试的包 = 32，另有 3 个包无测试文件」记。
- **状态**：accepted（**报告措辞正确**，评审数字有误）

## M745 · `firstDelay` 断言自带一个「一个 interval」的阈值（残留的假红窗口）

- **来源卡**：[X-14](tasks/X-14.md) 协调方独立验收 + 任务评审
- **位置**：`cmd/gateway/worker_test.go` 的 `TestWorkerLoopRunsOnInterval`
  （`if firstDelay >= interval { t.Fatalf(...) }`）
- **事实**：新写法把下界改成「从 worker 启动时刻起算」（真下界，30ms 的调度扰动下旧写法红、新写法绿），
  但**新增**的这条 `firstDelay` 断言**自己带一个 50ms 阈值** ⇒
  「goroutine 起步本身被延迟 ≥ 一个 interval」时会红 ⇒ 与旧写法**不同的**一种假红。
- **为什么重要**：⚠️ 协调方原先写的「新写法的红集合 ⊆ 旧写法的红集合 ⇒ 不构成回归」
  **只在「延迟注入进第 1 次 sweep 回调」这一个模型下成立**（评审指出，已订正进 [X-14 报告](reports/X-14-report.md)）
  ⇒ 在「goroutine 起步被延迟」模型下**新写法红、旧写法绿**。
  ⇒ 但**实测余量**很大：`GOMAXPROCS=1` ⇒ 第 1 次 sweep 延迟 max **549µs**；
  **24 个外部忙进程满负载** ⇒ max **72.3µs**（p99 72µs）⇒ 距 50ms 阈值还有 **700~1000 倍**余量。
- **处置建议**：若将来这条真的在 CI 上假红 ⇒ 把 `firstDelay` 的起点从「起 goroutine 之前」
  改成「goroutine 内部起点」（那样它量的是「循环体有没有先等 tick」，与调度延迟无关）。
- **状态**：todo（Minor，方向安全；实测余量 700~1000 倍）

## M746 · `firstDelay` 的失败信息没区分两种成因 + 措辞不准

- **来源卡**：[X-14](tasks/X-14.md) 任务评审 **Minor-1**
- **事实**：失败信息原写作「第 1 次 sweep 来得太晚:启动后过了 %v(不该接近 %v)」
  ⇒ 「不该接近」不是可判定的说法（应为「不该 ≥」）；且**没区分**两种成因
  （① 代码把 sweep 挪到 tick 之后 = 真 bug；② 代码没改，是进程被调度冻结 / 机器负载过重）。
- **为什么重要**：读的人会把「机器负载」误判成「代码坏了」⇒ 白白排查一轮。
- **处置建议**：失败信息里写清两种成因。
- **状态**：fixed（**归档时已订正**：`cmd/gateway/worker_test.go` 的失败信息改成「不该 ≥ …;若代码没改,多半是进程被调度冻结或机器负载过重」，
  并补了对应的注释；⚠️ 只动**注释与失败信息**，没动断言的判定逻辑 ⇒ 改完复跑 `-count=10` 全绿）

## M747 · 1 毫秒容差的**理由写错了**（「定时器可能提前触发」）

- **来源卡**：[X-14](tasks/X-14.md) 任务评审 **Minor-2**
- **事实**：注释原写「⚠️ 留 1 毫秒的容差:定时器的触发时刻可能比名义值早一丁点。」
  ⇒ **ticker 不会提前**（那正是「下界」成立的前提）⇒ 理由不成立。
- **为什么重要**：**错误的理由比没有理由更糟** —— 将来有人照着它去「修」timer 行为，或
  误以为这条断言防的是「提前触发」。
- **处置建议**：改成「ticker 不会提前 ⇒ 这 1 毫秒只是给**测量与取整误差**留的余量」，并写明**不许放大它**。
- **状态**：fixed（**归档时已订正**，见 `cmd/gateway/worker_test.go` 同一处注释）

## M748 · `internal/pool` 的 **7 处写点注释**仍以第三种措辞重复同一条规则

- **来源卡**：[X-14](tasks/X-14.md) 任务评审 **Minor-4**
- **位置**：`internal/pool/expiry.go:174`、`:316`、`internal/pool/quota.go:257`、`:263`、
  `internal/pool/refresh.go:228`、`:237`、`:461`（各写入点旁的注释）
- **事实**：X-14 把**字段注释**（`Reason` 字段）里的重复规则正文换成了「见包注释」，
  但**写入点旁**的 7 处注释仍各自写着「⚠️ **写入前过 util.RedactText** —— 报告是产品产物,不许带凭据。」
  ⇒ 同一句规则现在有**三种措辞**（包级 / 字段级 / 写点级）⇒ 将来照样会漂。
- **为什么重要**：漂的是**凭据面**上的东西 ⇒ 三种措辞迟早各说各的。
- **处置建议**：写点那 7 处只留**该处特有**的信息（例如「这条路径**没有**外层脱敏」）
  ⇒ 规则本身指回包注释。与 **M743** 一并收口更干净，但 M743 已归档 ⇒ 留待整枝评审（X-4）。
- **状态**：todo（Minor；X-4 依赖 blocked 的 P5-3）

## M749 · X-14 报告的两处措辞与事实不符

- **来源卡**：[X-14](tasks/X-14.md) 任务评审 **Minor-3** + 评审对协调方结论的修正
- **事实**：
  ① 报告写「三处各自的『抹的是凭据,不是诊断信息』」—— **`refresh.go` 本来就没有这一句**
     （它那处讲的是判死错误码）；
  ② 报告写「新写法的红集合 ⊆ 旧写法的红集合 ⇒ 不构成回归」——
     **只在「延迟注入进第 1 次 sweep 回调」这一个模型下成立**；
     在「goroutine 起步被延迟」模型下**新写法红、旧写法绿**。
- **为什么重要**：归档记录与事实不符 ⇒ 读者会被误导（尤其是 ②，它被当成「已经排除回归」的结论）。
- **处置建议**：订正报告措辞（归档前改即可）。
- **状态**：fixed（**归档时已订正**，见 `docs/orchestration/reports/X-14-report.md` 第三节与 §四）

## M750 · 网关**不消费** `Result.SkippedFrames` ⇒ 生产日志里看不到「跳过了几帧」

- **来源卡**：[X-15](tasks/X-15.md) 任务评审的 **Important-2**
- **位置**：`internal/imgapi/conversation.go`（`Result.SkippedFrames` 字段）与
  `internal/gateway/images.go`（唯一的生产调用方）
- **事实**：`Result.SkippedFrames` 加上了，但**网关不看它** ⇒
  ① **成功路径**（拿到图，但有 N 帧被跳过）⇒ 网关日志里一个字都没有 ⇒
  「跳过了几帧不许丢（要能观测到）」在**生产链路上没有兑现**；
  ② **失败路径**（0 图 + 跳过）⇒ 新错误是普通 `fmt.Errorf`、**不是** `*imgapi.Error`
  ⇒ `internal/gateway/server.go` 的 `failureSummary` 判不出来 ⇒ 日志只写「生图失败: id=N unknown」。
- **为什么不进 X-15 的修复循环**：卡片对这一条给出的**指定做法**（`parseSSE` → `runConversation` →
  `Result` 字段）实现者一字不差地做了，且「不许改动已有字段的语义」也守住了；
  缺的是**消费方**（网关）那一行日志 ⇒ 改它会牵动 `internal/gateway` 的既有语义 ⇒ 另开一卡。
- **建议**：① 网关成功路径加一行
  `if res.SkippedFrames > 0 { s.logf("生图成功但有 %d 帧超长被跳过: id=%d", res.SkippedFrames, lease.Account.ID) }`；
  ② 把闸门那个错误改成 `*imgapi.Error`（`Kind: nil` ⇒ `errmap` 仍判 `FailureTransient`，行为不变），
  `Message` 里带帧数 ⇒ 对外文案与日志都能看到「上游没给图 + 跳过了几帧」。
- **状态**：todo（`internal/gateway/images.go` 不消费 `Result.SkippedFrames` ⇒ 生产日志里看不到帧数、失败路径也不带帧数；**为什么可以留**：X-15 的指定做法已一字不差地做完，缺的是消费方那一行日志，改它牵动网关既有语义 ⇒ 另开一卡）

---

## M751 · `sseLineReader` **每行新建一个 `bytes.Buffer`** ⇒ 累计分配随帧数线性涨

- **来源卡**：[X-15](tasks/X-15.md) 任务评审的 Minor-1
- **位置**：`internal/imgapi/sse.go` 的 `sseLineReader.next()`（`var buf bytes.Buffer` 在函数内）
- **事实**：实测 20 帧 × 8MB ⇒ **累计分配 334MB**（峰值存活堆有界 28.6MB，GC 压力明显）。
- **建议**：把 `buf` 提到 `sseLineReader` 结构体里复用（`bytes.Buffer.Reset()` 保留容量，
  且 `buf.String()` 返回的是拷贝 ⇒ 复用安全）。
- **状态**：todo（`sseLineReader` 每行新建 `bytes.Buffer` ⇒ 超长帧的累计分配随帧数线性涨；**为什么可以留**：峰值内存仍有界（8MB 硬上限），只是 GC 压力 ⇒ 不影响正确性）

---

## M752 · estuary 的**图片字节**仍是无上限 `io.ReadAll`

- **来源卡**：[X-15](tasks/X-15.md) 任务评审的 Minor-2 / 实现者的顾虑 4
- **位置**：`internal/imgapi/assets.go` 的 `downloadAsset`（取 estuary 字节那一跳）
- **事实**：X-15 只把**三处 JSON 响应体**改成有上限（8MB）；estuary 回来的**图片字节**仍是
  `io.ReadAll` 无上限 ⇒ 一个异常上游能把这进程的内存吃光。
- **为什么不在 X-15 里顺手修**：卡片明确只列了三处 ⇒ 不算越界、不算未完成；
  且图片字节的上限应当**与 8MB 的 JSON 上限不是一个量级**（图片本来就可能好几 MB）⇒ 要单独定。
- **建议**：另开一卡，给 estuary 字节定一个独立上限（例如 32MB），同样用
  `LimitReader(上限+1)` + 长度判定 ⇒ 超限给明确错误。
- **状态**：todo（estuary 图片字节仍是无上限 `io.ReadAll`；**为什么可以留**：X-15 的范围只含三处 JSON 响应体，且图片字节的上限要另定量级 ⇒ 另开一卡）

---

## M753 · `errResponseTooLarge` **未导出** ⇒ 包外无法用 `errors.Is` 区分「响应体超限」

- **来源卡**：[X-15](tasks/X-15.md) 任务评审的 Minor-3
- **位置**：`internal/imgapi/imgapi.go` 的 `errResponseTooLarge`
- **事实**：它是包内变量 ⇒ `internal/gateway` / `internal/pool` 这些包外调用方
  **分不清**「响应体超限」与其它失败 ⇒ 只能靠错误文本。
- **建议**：若确实需要包外区分 ⇒ 导出成 `ErrResponseTooLarge`；否则维持现状（包内自用即可）。
- **状态**：todo（`errResponseTooLarge` 未导出 ⇒ 包外无法用 `errors.Is` 区分「响应体超限」；**为什么可以留**：卡片未要求导出，包内自用足够 ⇒ 整枝评审 triage）

---

## M754 · 跳帧计数**只数 `data:` 行**

- **来源卡**：[X-15](tasks/X-15.md) 任务评审的 Minor-4 / 实现者的顾虑 6
- **位置**：`internal/imgapi/sse.go` 的 `countSkipped`
- **事实**：SSE 的「帧」被定义为 `data:` 行 ⇒ 一个超长的 `event:` / `id:` / 注释行**不计数**。
- **为什么现在是对的**：上游的帧就是 data 行；超长的非 data 行不代表「少了一个事件」。
- **建议**：若上游将来用超长的 `event:` / `id:` 行承载信息 ⇒ 这个口径要跟着调。
- **状态**：todo（跳帧计数只数 `data:` 行；**为什么可以留**：语义上站得住 ⇒ 等真实样本显示上游换了承载方式再回来调）

---

## M755 · 三条路的**错误链形状不完全一致**（`runConversation` 不保留 `errResponseTooLarge`）

- **来源卡**：[X-15](tasks/X-15.md) 修复轮 1 的实现者顾虑 3 / 复评的 Minor-R3
- **位置**：`internal/imgapi/imgapi.go`（`postJSON`）、`internal/imgapi/assets.go`（`getJSON`）、
  `internal/imgapi/conversation.go`（`runConversation` 的错误分支）
- **事实**：前两条路返回 `fmt.Errorf("...: %w: %w", errResponseTooLarge, httpErrorNoBody(...))`
  ⇒ `errors.Is(err, errResponseTooLarge)` **成立**；`runConversation` 那条返回**纯** `httpErrorNoBody`
  ⇒ 那一路上 `errors.Is(err, errResponseTooLarge)` **不成立**。
  ⇒ **分类三条路都有**（这点是对的），但「超限」这个事实只有两条路有。
- **为什么可以留**：今天没有调用方依赖 `runConversation` 那条路的 sentinel；
  复评判「不是缺陷」。
- **建议**：将来统一（要么三条路都带 sentinel，要么都不带）——「将来写通用代码会得到三种答案」是个坑。
- **状态**：todo（三条路的错误链形状不完全一致；**为什么可以留**：分类都在、今天没有调用方依赖 sentinel ⇒ 将来统一即可）

---

## M756 · **X-15 卡片的一处前提与代码不符**（已订正）

- **来源卡**：[X-15](tasks/X-15.md) —— 实现者的顾虑 1 + 任务评审的独立核实
- **位置**：`docs/orchestration/tasks/X-15.md` 的「项 1 · 第 4 条」
- **事实**：卡片写「上层网关会把『一个图都没拿到』当成**一次成功**记账」；
  实测 `internal/gateway/images.go` 早已把 `len(res.Images) == 0` 记成**系统级失败**
  （`TriggerTransient` + 对外 502「上游没有返回图片」）⇒ **卡片的前提是错的**。
- **为什么重要**：**归档记录不许与事实不符** —— 留着会让人以为「静默成功」是个真实存在的坑，
  而它已经被网关挡住了。
- **处置**：卡片正文已就地订正（标注「协调方 2026-12-05 实测订正」）；
  实现按卡片的**可执行部分**（「0 图 + 有帧被跳过 ⇒ 必须报错」）照做了 ⇒ **不判实现不合格**。
- **状态**：fixed（X-15 归档时订正 —— 卡片正文已改；顺带把「网关会把 0 张图当成功记账」这句从卡片里去掉）
