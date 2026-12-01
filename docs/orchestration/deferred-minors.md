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
- **状态**：todo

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
- **状态**：已拆卡 → 见 [P2-10](tasks/P2-10.md)（`tier: later`，不在自动队列里）

---

## M3 · turnstile 的 window mock 对「非成员探测键」一律登记成 nil

- **来源卡**：[P2-2](tasks/P2-2.md)（修复轮 2 的 scoped re-review，列为超出本轮范围）
- **问题**：探测键命中一个 mock 没有、但真浏览器有且真值不是 null 的名字时，
  mock 给 `nil`。这与 M2 是同一件事的两面，M2 已拆到 P2-10。
- **状态**：见 [P2-10](tasks/P2-10.md)

---

## M4 · `browserfp.VendorForPlatform` 全仓零调用且语义错误

- **来源卡**：[P2-10](tasks/P2-10.md)
- **问题**：对 `MacIntel` 返回 `"Apple Computer, Inc."` —— 那是 **Safari** 的
  `navigator.vendor`；Chrome 在 macOS 上是 `"Google Inc."`。留着是给后人的陷阱。
  （P2-2 的实现明确**没有**用它。）
- **状态**：见 [P2-10](tasks/P2-10.md)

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
- **状态**：accepted（待 P2-7 实测确认）

---

## M6 · `internal/imgapi` 的 `ErrQuotaExhausted` / `ErrContentPolicy` 暂无产生路径

- **来源卡**：[P2-3](tasks/P2-3.md)
- **问题**：这两个语义分类定义好了，但按规格 §3.4，额度用完与策略拒绝都走**普通消息文案**、
  不走 HTTP 状态码，所以要等生图调用链才能接上。
- **预期**：P2-4 / P2-5 会接上。若那之后仍未接上，说明分类设计与上游行为不符，需要重新设计。
- **状态**：todo（等 P2-5 完成后回看）

---

## M7 · `Quota.Remaining` 的 `null` 与 `0` 被混成同一个值

- **来源卡**：[P2-3](tasks/P2-3.md)（任务评审的重点判断项）
- **问题**：上游的 `remaining` 是 `*int`，`null` 时落成 `0` ——
  「0 次可用」与「上游没给这个数」变成同一个值。调度侧无法区分「额度真的用完了」
  与「上游没报数」。
- **待定**：是否需要在 `Quota` 上加一个显式的「未知」标志，取决于 P3 账号池的额度巡检怎么用。
- **状态**：todo（P3-6 用到时回看）
