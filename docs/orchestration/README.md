# 编排总览 —— gptrgtry / gpt-img2 网关平台

> 这份文档是整个项目的**唯一进度账本**。项目的每一件事都在 `tasks/` 下有一张卡片，
> 卡片 frontmatter 的 `status` 是状态的**唯一真源**；本文件的汇总表由
> `python docs/orchestration/sync.py` 自动投影生成，不要手改。

## 这个目录解决什么问题

要跑一个长时间自主任务（`/loop`），需要三样东西：

1. **任务清单** —— 有据可循，每件事都能查；
2. **状态** —— 一眼看出做到哪、还差哪；
3. **可执行的契约** —— 一个没有上下文的 agent 拿到卡片就能干活。

三者都在这里。`/loop` 读 `status.json` 拿下一个任务，读卡片正文当需求书，
做完回来改状态、写执行记录、刷新汇总。

## 目录结构

```
docs/orchestration/
├── README.md          ← 本文件。汇总表在 SUMMARY 标记区，由 sync.py 生成
├── status.json        ← 机器可读状态（含 next 字段：下一个该干的卡片）
├── sync.py            ← 状态投影器。改完任何卡片状态就跑它
├── loop-prompt.md     ← loop 的提示词本体（也是给 /loop 用的）
├── deferred-minors.md ← 遗留 Minor 清单（不阻塞归档的，由最终整枝评审 triage）
├── tasks/             ← 任务卡片，每张一个文件（编号规则：P<阶段>-<序号>）
│   ├── P0-*.md   注册/代理底座
│   ├── P1-*.md   v6-proxy（独立仓库）
│   ├── P2-*.md   imgapi 纯协议生图核心
│   ├── P3-*.md   账号池
│   ├── P4-*.md   网关
│   ├── P5-*.md   分布式控制面
│   └── X-*.md    横切
└── logs/              ← 每次 loop 运行的落盘记录（append-only）
```

## 阶段与依赖

```
P0 gptrgtry 注册/代理底座 ──┐
                             ├──▶ P2 imgapi 纯协议生图核心 ──▶ P3 账号池 ──▶ P4 网关 ──▶ P5 控制面
P1 v6-proxy（独立仓库）  ──┘
```

- **P2 是全项目瓶颈**：P3/P4/P5 全部压在它上面。
- **P1 是唯一可并行推进的**（在另一个仓库，gptrgtry 这边只做对接）。
- P3 及之后的任务目前是**设计级卡片** —— 开工前要先写技术方案展开成 brief，见下节。

## 状态词表

| 状态 | 含义 | loop 行为 |
|---|---|---|
| `todo` | 未开始，依赖已满足 | **领走它开工** |
| `doing` | 正在做 | 若执行者已失联且心跳过期 → 接管重派 |
| `done` | 完成，验收命令通过，已提交 | 跳过 |
| `blocked` | 被外部条件卡住 | 跳过并上报 |
| `human` | 必须人工（真实凭据 / 消耗额度 / 改 git 历史） | **绝不碰**，只上报 |

图标：`✅ done` · `🔄 doing` · `⬜ todo` · `⚠️ blocked` · `👤 human`

`status: doing` 的卡片另有一个 `stage` 字段，说明它现在卡在哪一步：

| stage | 含义 | 执行者失联时 |
|---|---|---|
| `impl` | 实现者正在写代码 | 接管实现 / 重派实现者 |
| `review` | 代码已提交，正在评审 | **重派评审者**，不要重新实现 |
| `archive` | 评审通过，正在归档 | 直接归档 |

**没有 `stage` 就没有竞态保护**：定时任务若在评审期间触发，看到「代码提交在」就归档，
评审结论会被跳过。`stage: review` 的卡在评审者还活着时必须跳过。

`fix_round` 记录这是第几轮修复（`1/5` … `5/5`）。**第 4 轮起要换更强的模型并派全新实现者**，
第 5 轮仍不通过就停下来上报。

## 执行层级（tier）

`status` 说「做到哪」，`tier` 说「什么时候做」。两者正交。

| tier | 含义 | loop 行为 |
|---|---|---|
| `now` | 当前主线 | 依赖一满足就领走 |
| `next` | 下一阶段（P3/P4/P5） | 依赖一满足就领走，排在 `now` 之后 |
| `later` | 延后（打磨项、增量功能） | **不自动进队列**，要人工改 tier 才放出来 |
| `other` | 在别的仓库/系统里做 | 本仓库 loop 不碰 |
| `human` | 必须人工拍板 | 只上报 |

图标：`🔴 now` · `🟡 next` · `⚪ later` · `🔵 other` · `👤 human`

排序规则：**tier → 阶段 → ID**。`next` 由 `status.json` 的 `next` 字段给出；
如果还有卡处于 `doing`，`next` 优先指向它（先收尾，再开新卡）。

## 卡片格式

每张卡片 = **给零上下文 agent 的完整需求书**。frontmatter 是机器读的，正文是人读的。

```yaml
---
id: P2-3
title: internal/imgapi 骨架 —— Config / Client / 头 / sentinel / 额度
phase: P2
tier: now
status: todo
stage: ""
deps: [P2-2]
goal: "搭起 internal/imgapi 的骨架：配置、客户端、公共请求头、sentinel 求解、额度查询。"
result: "能拿到账号的 image_gen 剩余额度（remaining / reset_after），不消耗额度。"
human_only: false
estimate: 3h
agent: ""
started: ""
updated: "2026-12-01"
commit: ""
plan: docs/superpowers/plans/2026-12-01-p2-imgapi-and-fingerprint-templates.md
acceptance:
  - go test ./internal/imgapi/ -count=1
  - go vet ./...
---
```

正文固定七段：**目标 / 结果（完成的定义）/ 交付物 / 验收 / 依赖 / 坑 / 执行细则 / 执行记录**。

- `goal` —— 要做成什么；
- `result` —— 达到什么算做完（可判定的完成定义，不是"完成得不错"）；
- `执行细则` —— 实现级步骤。P2 的卡片已内联完整 brief，可直接派发；其余卡片是设计级，
  开工前需先写技术方案再把 brief 内联回来（见卡片正文里的四步）。
- `执行记录` —— append-only 的表格：时间 / 动作 / 执行者 / commit / 结果。

## 同步规则（硬约束）

1. **状态只有一处**：`tasks/<ID>.md` 的 frontmatter。README 汇总与 `status.json` 都是投影。
2. **状态推进必须伴随一个 commit**。`todo→doing` 记开工；`doing→done` 必须带上
   **验收命令的输出**和 **commit SHA**，写回卡片的 `commit` 字段并追加一行执行记录。
3. **一次一个任务**。派发 → 实现 → 验收 → 更新状态 → 提交 → 刷新汇总，六步齐了才算完。
4. **`human_only: true` 或 `status: human` 的卡片，禁止自动执行**，只允许上报。
5. 改完状态立刻跑 `python docs/orchestration/sync.py` 刷新汇总。

## Loop 契约

提示词本体在 [`loop-prompt.md`](loop-prompt.md)。要点：

- 入口：`status.json` 的 `next` 字段（正在做的卡优先；否则取 `next_todo`）。
- 每次迭代**只做一张卡**。
- 每轮开始和结束都要往 `logs/YYYY-MM-DD.md` 追加记录（落盘入档）。
- 检测执行者失联：**先看 `stage`**（`impl` / `review` / `archive` 决定了该接管哪一步），
  再看 `git log` 里该卡的提交在不在，最后用 `ListAgents` 看执行者是否还活着。
  - `stage: review` 且评审者还活着 → **跳过这张卡**，不重新派发、不抢先归档。
  - `stage: review` 且评审者已不在 → **重派评审者**，不要重新实现。
- **`agent` 字段记的是「当前阶段的执行者」，派发新执行者时必须覆盖它。**
  留着旧 id 会让下一轮拿一个已结束的 id 去查存活，查不到就误判成「评审者失联」，
  在真评审者还活着时重复派一个。历史执行者记在卡片的「执行记录」表里。

## 遗留 Minor

各张卡里**已归档但不阻塞**的 Minor 汇总在 [`deferred-minors.md`](deferred-minors.md)。

按 SDD 规则 Minor 不进修复循环（进修复循环的只有 Critical / Important），
但也不能就这么丢掉 —— 它们由**最终整枝评审** triage，决定哪些必须在合入前修。
新发现一条 Minor 就往那个文件里加一条，**别只留在某张卡片里**。

## 硬护栏（所有自动执行都必须遵守）

- **真实凭据只走 env / CLI 参数**。`outlook.txt`、`gptfree.txt`、`proxies*.txt`、`config/local.conf`
  一律不得入库，不得出现在日志、文档、测试、提交信息里。
- **不处理手机短信验证码**。
- **不批量注册**，不反复登录同一账号（二次登录会吊销前一次 session 的 token）；
  存活巡检走 refresh 探针。授权只用邮箱池 index ≥ 7。
- **临时探针用完即删**（`cmd/imgprobe` 已于 2026-12-01 由协调方在主仓库删除；`.gitignore` 里那条规则由 P2-6 清掉）。
- **git 历史里的凭据残留未获用户拍板前，不得擅自改写历史**（P0-8 / X-1），
  也不得 push。

<!-- BEGIN:SUMMARY -->
## 进度总览

| 阶段 | 说明 | done | doing | todo | blocked | human | 小计 |
|---|---|---|---|---|---|---|---|
| P0 | gptrgtry 注册/代理底座 | 6 | 0 | 1 | 0 | 1 | 8 |
| P1 | v6-proxy（独立仓库） | 0 | 0 | 3 | 0 | 0 | 3 |
| P2 | imgapi 纯协议生图核心 | 6 | 0 | 3 | 0 | 2 | 11 |
| P3 | 账号池 | 12 | 0 | 1 | 0 | 0 | 13 |
| P4 | 网关 | 11 | 0 | 0 | 0 | 0 | 11 |
| P5 | 分布式控制面 | 2 | 0 | 1 | 1 | 1 | 5 |
| X | 横切 | 11 | 0 | 5 | 0 | 1 | 17 |

**合计 68 张卡片**：✅ done 48 · 🔄 doing 0 · ⬜ todo 14 · ⚠️ blocked 1 · 👤 human 5

**正在做（loop 优先处理）**：无

**下一个该干的任务**：`（无 —— 全部卡住或已完成，需要人工介入）`

## 全量任务表

| ID | 层级 | 事项 | 状态 | 依赖 | 目标 |
|---|---|---|---|---|---|
| [`P0-1`](tasks/P0-1.md) | 🔴 now | 纯协议注册闭环（邮箱验证码 + 设密码两段式） | ✅ done | — | 用纯 HTTP 协议完成 ChatGPT 账号注册：走完邮箱验证码校验并设置可用密码。 |
| [`P0-2`](tasks/P0-2.md) | 🔴 now | 密码登录 + TOTP MFA | ✅ done | P0-1 | 用账号密码登录 auth.openai.com，二次验证走 TOTP。 |
| [`P0-3`](tasks/P0-3.md) | 🔴 now | refresh 探针（账号存活巡检） | ✅ done | P0-2 | 用 refresh token 换新 access token，作为账号存活探针。 |
| [`P0-4`](tasks/P0-4.md) | 🔴 now | 代理池（文件源 / API 源 / 粘性身份网关 / 出口探活 / 去重） | ✅ done | — | 统一的代理来源抽象：本地文件、远端 API、粘性会话网关三类源，按身份决定出口 IP。 |
| [`P0-5`](tasks/P0-5.md) | 🔴 now | 配置文件入口（-config） | ✅ done | P0-4 | 让注册/登录/代理的运行参数走配置文件而不是散落的命令行参数。 |
| [`P0-6`](tasks/P0-6.md) | 🔴 now | 浏览器画像与令牌底座（browserfp / fingerprint / prooftoken / turnstile / sentinel / so / pkce / totp） | ✅ done | — | 把注册登录所需的全部底层件造齐：指纹画像、proof token、turnstile 求解… |
| [`P2-1`](tasks/P2-1.md) | 🔴 now | 指纹模板库（append-only，账号绑模板 id） | ✅ done | P0-6 | 建立指纹模板库：账号只存模板下标，不存画像大串；模板库 append-only，id 不复… |
| [`P2-2`](tasks/P2-2.md) | 🔴 now | 指纹「同一份」喂两处（prooftoken + turnstile） | ✅ done | P2-1 | 让 prooftoken 与 turnstile 使用模板库给出的同一份画像，而不是各自读… |
| [`P2-3`](tasks/P2-3.md) | 🔴 now | internal/imgapi 骨架 —— Config / Client / 头 / sentinel / 额度 | ✅ done | P2-2 | 搭起 internal/imgapi 的骨架：配置、客户端、公共请求头、sentinel … |
| [`P2-4`](tasks/P2-4.md) | 🔴 now | internal/imgapi 的会话 + SSE + 资产两跳下载 | ✅ done | P2-3 | 打通生图主链：prepare → finalize → conversation(prep… |
| [`P2-5`](tasks/P2-5.md) | 🔴 now | 错误分类 —— 正文文案与重试时间 | ✅ done | P2-4 | 把上游响应分类成：额度用尽 / 内容策略拒绝 / 429 限流 / 401 token 失… |
| [`P2-6`](tasks/P2-6.md) | 🔴 now | -image 动作 + 端到端 + 删临时探针 | ✅ done | P2-5 | 给 cmd/regtest 加 -image 动作串起全链路，并清掉临时探针 cmd/im… |
| [`X-5`](tasks/X-5.md) | 🔴 now | 额度 remaining 的 null 与 0 必须分开（别把「上游没报数」当成额度用完） | ✅ done | P3-6 | 让 internal/imgapi 保住上游 remaining 的「null（没报数）」… |
| [`X-6`](tasks/X-6.md) | 🔴 now | 错误文本与代理脱敏的凭据面收口（sig= 兜底 / transport 错误一律脱敏 / 标签形状扩充 / 无协议代理） | ✅ done | P2-3, P2-4, P2-5, P3-5 | 把 internal/imgapi 与 internal/proxy 里剩下的凭据泄漏面（… |
| [`P1-3`](tasks/P1-3.md) | 🟡 next | 与 gptrgtry proxy 源对接（粘性身份） | ⬜ todo | P1-1, P1-2 | 把 v6-proxy 接进 internal/proxy 的代理源抽象，身份与账号绑定。 |
| [`P3-1`](tasks/P3-1.md) | 🟡 next | 存储接口与 SQLite 实现 | ✅ done | P2-3 | 定义账号池存储接口（预留分布式租约的位置），并给出 SQLite 实现。 |
| [`P3-2`](tasks/P3-2.md) | 🟡 next | 账号表结构（fingerprint_id + device_id + 出口 IP） | ✅ done | P3-1, P2-1 | 窄账号表补齐身份字段（session_id），并提供「账号 → 身份」的装配入口。 |
| [`P3-3`](tasks/P3-3.md) | 🟡 next | 账号状态机（9 态） | ✅ done | P3-2 | 定义账号的 9 个状态与合法迁移，含额度用尽、429 冷却、401 待续期、403 隔离等。 |
| [`P3-4`](tasks/P3-4.md) | 🟡 next | 租约 / 取号 / 归还（单节点） | ✅ done | P3-3 | 实现一请求一账号的取号与用完归还。 |
| [`P3-5`](tasks/P3-5.md) | 🟡 next | 指纹 + IP 绑定与批量导入 | ✅ done | P3-2, P0-4 | 导入账号时把模板 id、device id、出口 IP 一次性固定下来。 |
| [`P3-6`](tasks/P3-6.md) | 🟡 next | 额度巡检（conversation/init） | ✅ done | P3-3, P2-3 | 定时调 conversation/init 读取各账号 image_gen 的 remai… |
| [`P3-7`](tasks/P3-7.md) | 🟡 next | 动态加载账号 + 动态并发（n*2~n*3） | ✅ done | P3-4 | 按设置的并发数动态加载足量账号（并发 × 2~3）而不是全量载入。 |
| [`P3-8`](tasks/P3-8.md) | 🟡 next | 429 / 401 / 403 分级动作 | ✅ done | P3-3 | 按状态码分流处理：429 切号并打冷却标记；401 切号并走 refresh 或后台重登；… |
| [`P3-9`](tasks/P3-9.md) | 🟡 next | 403 次数累计与阈值隔离 | ✅ done | P3-8 | 累计账号的 403 次数，超过阈值打标隔离。 |
| [`P3-10`](tasks/P3-10.md) | 🟡 next | 额度用尽标记与恢复时间 | ✅ done | P3-6, P3-8 | 额度耗尽的账号标记并记录恢复时间，到期自动回池。 |
| [`P3-11`](tasks/P3-11.md) | 🟡 next | 注册结果落盘清单（device_id + 指纹模板 id） | ✅ done | P2-6, P2-1 | 注册成功后把这个账号的 device_id（以及将来绑定的指纹模板 id）一起输出/落盘，… |
| [`P3-13`](tasks/P3-13.md) | 🟡 next | 后台续期工作者（need_refresh → fresh / dead） | ✅ done | P3-8, P0-2 | 把 need_refresh 的账号用 refresh_token 续期：成功回池，失败打… |
| [`P4-1`](tasks/P4-1.md) | 🟡 next | POST /v1/images/generations（OpenAI 兼容接口） | ✅ done | P3-4, P2-4 | 对外暴露 OpenAI 兼容的生图接口。 |
| [`P4-2`](tasks/P4-2.md) | 🟡 next | 多图拆分（n 次单请求） | ✅ done | P4-1 | 用户一次要 n 张图时，拆成 n 次单请求打到下游再聚合。 |
| [`P4-3`](tasks/P4-3.md) | 🟡 next | 令牌桶限流 | ✅ done | P4-1 | 对 gpt-img2 网关接口做基础限流。 |
| [`P4-4`](tasks/P4-4.md) | 🟡 next | IP 白名单 | ✅ done | P4-1 | 对接口做 IP 白名单防护，防刷接口与爆破。 |
| [`P4-5`](tasks/P4-5.md) | 🟡 next | 访问 token 创建与绑定 | ✅ done | P4-3 | 创建对外访问 token，并把它绑定到白名单与限流策略。 |
| [`P4-6`](tasks/P4-6.md) | 🟡 next | usage 落库（按 apikey 查生图用量） | ✅ done | P4-2, P4-5 | 记录每次生图的使用情况，支持按 apikey 查询。 |
| [`P4-7`](tasks/P4-7.md) | 🟡 next | 对外错误码映射 | ✅ done | P4-1, P2-5 | 把内部错误分类映射成对外 HTTP 状态码。 |
| [`P4-8`](tasks/P4-8.md) | 🟡 next | 网关 cmd 入口 + 令牌管理面 | ✅ done | P4-5 | 给网关一个可运行的 cmd/ 入口，并提供运维用的对外访问令牌创建/吊销入口。 |
| [`P4-9`](tasks/P4-9.md) | 🟡 next | 网关后台 worker（续期 / 额度巡检 / 租约回收） | ✅ done | P4-8 | 网关进程把账号池的三个后台 worker 跑起来：401 自动续期、额度状态自动更新、过期… |
| [`P4-10`](tasks/P4-10.md) | 🟡 next | 网关的用量查询命令 | ✅ done | P4-8 | 运维能用一条命令查某个对外访问令牌的历史用量（请求数、成功数、失败数、出的图张数）。 |
| [`P4-11`](tasks/P4-11.md) | 🟡 next | 网关的运维手册 | ✅ done | P4-8 | 运维照着一份手册就能把网关跑起来：写配置、建令牌、导账号、调限流与白名单、读懂报错。 |
| [`P5-1`](tasks/P5-1.md) | 🟡 next | 节点注册与健康检查 | ✅ done | P4-1 | 多节点部署时，节点向主控注册并上报健康。 |
| [`P5-2`](tasks/P5-2.md) | 🟡 next | 配置下发（并发数、限流规则） | ✅ done | P5-1 | 主控能统一下发并发数与限流规则，各节点热生效。 |
| [`P5-3`](tasks/P5-3.md) | 🟡 next | 跨节点账号分配 | ⚠️ blocked | P3-4, P5-1 | 账号池跨节点共享，保证同一账号不被两个节点同时使用。 |
| [`X-4a`](tasks/X-4a.md) | 🟡 next | 遗留 Minor 的合并前分诊（前半 M1~M340） | ✅ done | P4-8 | 把 deferred-minors.md 里前一半（M1~M340）的每一条 Minor … |
| [`X-4b`](tasks/X-4b.md) | 🟡 next | 遗留 Minor 的合并前分诊（后半 M341~M669） | ✅ done | P4-8, X-4a | 把 deferred-minors.md 里后一半（M341~M669）的每一条 Mino… |
| [`X-4`](tasks/X-4.md) | 🟡 next | 分支整枝评审 + 遗留 Minor 的合并前 triage | ⬜ todo | P4-8, P5-3, X-4a, X-4b | 在把这条分支合回主干之前，对全分支的改动做一次整体评审，并把 deferred-minor… |
| [`X-7`](tasks/X-7.md) | 🟡 next | 重试时长加上限钳制（time.Duration 溢出成负数 ⇒ 正在被限流的号被立刻重试） | ✅ done | P2-3 | 让 internal/imgapi 解析出来的重试时长有一个上限，极大值不再溢出成负数。 |
| [`X-8`](tasks/X-8.md) | 🟡 next | pool.Store.SetStatus 不许把状态置成 in_use（否则能造出永久回收不掉的号） | ⬜ todo | P3-4, P5-3 | 在存储层挡住 SetStatus(id, in_use)，杜绝造出「status=in_u… |
| [`X-10`](tasks/X-10.md) | 🟡 next | 代理错误分支的凭据面收口（imgapi/auth 的 set proxy 与 got / authrefresh 按值抹 / 拆开回显） | ✅ done | X-6 | 把 internal/imgapi、internal/auth、internal/pool… |
| [`X-11`](tasks/X-11.md) | 🟡 next | 把「代理错误拼装 + 链上脱敏 + 凭据词脱敏」收敛到 internal/util 一份（三处抄写 ⇒ 迟早漂） | ✅ done | X-10 | 把 internal/imgapi、internal/auth、internal/prox… |
| [`X-12`](tasks/X-12.md) | 🟡 next | 凭据面收尾：失败明细的 Reason、导入文件路径、imgapi 注释指向 util（M347 + M564 + M729） | ✅ done | — | 把三处「凭据可能进错误文本 / 报告」的小口子收掉：① 账号池失败明细的 Reason 原… |
| [`X-13`](tasks/X-13.md) | 🟡 next | 给上轮的凭据面收尾补上「用例的牙」，并把约定写进注释（M732 + M735 + M736 + M733 + M737） | ✅ done | — | 把 X-12 留下的四条「没有牙 / 没写下来」的小口子收掉：① 判死理由那处脱敏没有用例… |
| [`X-14`](tasks/X-14.md) | 🟡 next | 让验收可信：计时 flake、死分支断言、注释重复（M742 + M740 + M743） | ✅ done | — | 把上上轮（X-13）收尾时留下、且会影响「验收结论可信度」的三条小口子收掉：① cmd/g… |
| [`X-15`](tasks/X-15.md) | 🟡 next | 生图链路的读取要有界、超限不丢整次调用（M28 + M21 + M29） | ✅ done | — | 把 internal/imgapi 里三处「读取没有边界 / 边界没有牙」的口子收掉：① … |
| [`P0-7`](tasks/P0-7.md) | ⚪ later | 浏览器画像池修正（DeviceMemory 与 Platform/UA 矛盾） | ⬜ todo | P0-6 | 修掉既有画像池里真实 Chrome 不存在的字段，以及 UA 池与 navigator.p… |
| [`P2-8`](tasks/P2-8.md) | ⚪ later | 改图 / 图生图（参考图上传） | ⬜ todo | P2-4 | 支持上传参考图并做改图/图生图。 |
| [`P2-9`](tasks/P2-9.md) | ⚪ later | 注册/登录链路也走模板画像（sentinel/client.go） | ⬜ todo | P2-2 | 让 internal/sentinel/client.go 与 internal/so/s… |
| [`P2-10`](tasks/P2-10.md) | ⚪ later | turnstile 的 window/document mock 补齐真实浏览器成员值 | ⬜ todo | P2-2 | 让 internal/turnstile 的 window/document mock 对… |
| [`P3-12`](tasks/P3-12.md) | ⚪ later | 身份模板渲染失败时，错误文本不带邮箱 | ⬜ todo | — | renderIdentity 报错时不把渲染结果（可能含原始邮箱）拼进错误文本。 |
| [`P5-4`](tasks/P5-4.md) | ⚪ later | 远程管理面（多节点下谁能建令牌 / 管理密钥的下发与轮换） | ⬜ todo | P5-1 | 拍板并实现远程的令牌管理面：多节点下谁能建/吊销令牌，管理密钥怎么下发与轮换。 |
| [`X-2`](tasks/X-2.md) | ⚪ later | 可观测性（日志 / 指标） | ⬜ todo | P4-1 | 网关与账号池的运行状态可观测：错误率、取号等待时长、账号可用率。 |
| [`X-3`](tasks/X-3.md) | ⚪ later | 多 VPS 部署编排 | ⬜ todo | P4-4, P5-1 | 支持多 VPS 部署，配置与白名单统一下发。 |
| [`X-9`](tasks/X-9.md) | ⚪ later | 维护租约的批内保护（TTL 只覆盖「一次调用」⇒ 批量巡检靠后的号可能漏保护） | ⬜ todo | P5-3 | 让维护租约覆盖「整批跑完」的时间，不再出现「排在后面的号，它的租约在还没轮到时就已经过期」。 |
| [`P1-2`](tasks/P1-2.md) | 🔵 other | IPv6 段代理服务实现 | ⬜ todo | P1-1 | 实现从 IPv6 段里为每个身份分配并绑定一个 IPv6 的代理服务。 |
| [`P0-8`](tasks/P0-8.md) | 👤 human | git 历史凭据残留处置 | 👤 human | — | 处置 6 个历史提交 blob 中的真实邮箱/密码/auth code/OTP。 |
| [`P1-1`](tasks/P1-1.md) | 👤 human | v6-proxy 立项与接口契约 | ⬜ todo | — | 把 IPv6 段代理服务单独立项，约定统一 token 与账号凭证模型：账号+密码作为凭证… |
| [`P2-7`](tasks/P2-7.md) | 👤 human | 真实账号端到端验收 | 👤 human | P2-6 | 用一个真实账号跑通登录 → 生图 → 下载 PNG，确认线上协议仍然有效。 |
| [`P2-11`](tasks/P2-11.md) | 👤 human | 25 字段要不要加 platform 槽位（产品决策） | 👤 human | — | 决定 sentinel 的 25 字段里要不要加一个 platform 槽位，并给出结论与… |
| [`P5-3-V`](tasks/P5-3-V.md) | 👤 human | 在一台有 PostgreSQL 的机器上验证跨节点账号池（契约套件 + 端到端） | 👤 human | P5-3 | 在一台装了 PostgreSQL 的机器上，把 P5-3 的三个 Postgres 实现跑… |
| [`X-1`](tasks/X-1.md) | 👤 human | git 历史凭据处置 | 👤 human | — | 同 P0-8：处置历史提交里的真实凭据。 |
<!-- END:SUMMARY -->
