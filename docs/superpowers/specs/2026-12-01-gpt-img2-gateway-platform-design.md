# gpt-img2 网关平台 —— 总体设计(草稿 v2)

> 状态:**草稿 / 讨论中**。本文记录愿景、调研结论与分解方案,细节待逐项敲定。
> v2 更新:发现 `new_aurora` 已有完整实现,**P2 大幅降级**,规划重心改变。
> 日期:2026-12-01

---

## 1. 愿景

从「纯协议注册工具」扩展成一套**可运营的 ChatGPT 生图服务**:

| # | 能力 | 归属 |
|---|---|---|
| 1 | 支持登录、注册 | gptrgtry ✅ |
| 2 | 代理来源:代理池文件 / Resin / IPv6 段代理 | gptrgtry ✅ + 独立项目 |
| 3 | `gpt-img2` 接口的**逆向模拟**(纯协议) | **aurora fork 已实现** ✅ |
| 4 | ChatGPT 账号池:SQLite;从注册到导入;每账号固定指纹 + 固定 IP;按池大小动态定并发 | aurora 有雏形,需补 SQLite / 租约 / 额度 / 分级 |
| 5 | 网关接口**基础限流**(令牌桶等) | ❌ 全新 |
| 6 | IP 白名单 + 多 VPS 部署防刷防爆破;访问 token 创建与绑定;分布式接口;主架构下发配置 | ❌ 全新 |
| 7 | **动态加载账号池**:设 100 并发时只加载 n×2~n×3 个账号 | ❌ 全新 |
| 8 | **账号轮换**与分级错误处理 | aurora 有 6 态状态机,需补 429/403 分级与额度语义 |

---

## 2. 手上的资产盘点

| 项目 | 位置 | 状态 |
|---|---|---|
| **gptrgtry** | `D:/lingoox_workspace/gptrgtry` | 纯协议注册/登录 + 代理池(池文件/池API/粘性网关)+ 出口探活去重。~14 个内部包 |
| **new_aurora** | `D:/lingoox_workspace/new_aurora` | **用户自己的 fork**(`lingoox/new_aurora`,基于 `aurora-develop/aurora`)。ChatGPT→OpenAI 兼容网关,16000 行 Go |
| **cpt2api** | `D:/lingoox_workspace/cpt2api` | 非 git。chatgpt.com 侧 sentinel prepare/finalize 的 Go 实现 + 逆向文档 + 指纹 profile 库 |
| 出口代理 | 本机 clash `127.0.0.1:7890`(控制口 9090) | 出口 `156.229.165.170` 美国 LA(AS213169 Catixs Ltd)—— **已跑过多个号** |

### 2.1 gptrgtry 已有

| 模块 | 位置 |
|---|---|
| 纯协议注册/登录 | `internal/auth` `internal/register` |
| 浏览器指纹 | `internal/browserfp` `internal/fingerprint`(**全局单例**,多账号需改) |
| 代理池 | `internal/proxy`(池文件/池API/粘性网关/探活/跨进程去重) |
| TLS 客户端 | `internal/httpclient/bogdanfinn` |
| Token 续期 | `internal/auth/refresh.go` |

### 2.2 new_aurora 已有(= 原规划的 P2/P3/P4 的大部分)

| 能力 | 位置 | 备注 |
|---|---|---|
| **图片生成(完整)** | `internal/chatgpt/sse.go` `GeneratePictureConversationImages` | `picture_v2` system_hints → `/f/conversation/prepare` → conduit_token → `/f/conversation` SSE → 资产指针交付 |
| **chatgpt.com 侧 sentinel** | `internal/chatgpt/sentinel.go` | `chat-requirements/prepare` + `/finalize` + proof token |
| 图片资产交付 | `internal/chatgpt/artifact_delivery.go` | `file_id` → 可下载 URL |
| **账号池** | `internal/accounts/pool.go` `store.go` | 存储是 **JSON 文件**,不是 SQLite |
| **每账号固定指纹** | `internal/accounts/account.go` `fingerprint_profiles.go` | `BrowserFingerprint` 挂在 Account 上 —— 正是 gptrgtry 缺的 |
| 账号状态机 | `internal/accounts/account.go` | Pending/Active/Expired/RateLimited/Disabled/Banned(6 态) |
| OpenAI 兼容协议层 | `typings/official` `typings/chatgpt` `api/router.go` `internal/handler` `middlewares` | `/v1/images/generations` `/v1/images/edits` `/v1/images/variations` |

### 2.3 new_aurora 缺的(= 真正要新建的)

| 缺口 | 说明 |
|---|---|
| **令牌桶限流** | 全无 |
| **IP 白名单** | 全无 |
| **访问 token 创建/绑定 IP** | 全无 |
| **usage 落库** | 只有 SSE chunk 里的 usage,没有持久化记录,查不了「某 apikey 的生图用量」 |
| **多图拆分** | 1 请求 1 图;要拆成 n 个单请求 |
| **SQLite 账号池** | 现在是 `JSONStore` |
| **额度查询** | `conversation/init` → `limits_progress[image_gen].remaining/reset_after` 没有 |
| **额度用完识别** | 靠 assistant 消息文案(见 §3.4),没有 |
| **429 / 403 分级** | 有 `StatusRateLimited` / `StatusBanned`,但没有 magpie 那套文案识别与 403 累计阈值 |
| **动态并发 / 动态加载** | 无 |
| **分布式控制面** | 无 |
| **v6-proxy 粘性** | `internal/proxy` 只 52 行,远不如 gptrgtry 的 `internal/proxy` |

---

## 3. 协议事实(来自 magpie-gptfree / chatgpt2api-dsh 实测)

### 3.1 生图协议链

```
POST chatgpt.com/backend-api/sentinel/chat-requirements   → requirements token
POST chatgpt.com/backend-api/f/conversation/prepare          → conduit_token
POST chatgpt.com/backend-api/f/conversation   (SSE)           → 会话流
GET  chatgpt.com/backend-api/files/{file_id}/download        → 图片字节
POST chatgpt.com/backend-api/conversation/init               → 额度查询
```

关键请求头:`OpenAI-Sentinel-Chat-Requirements-Token`、`OpenAI-Sentinel-Proof-Token`、
`X-Conduit-Token`、`X-Oai-Turn-Trace-Id`、`Accept: text/event-stream`。

### 3.2 图片是「资产指针」,不是内联字节

SSE 给的是 `{"content_type":"image_asset_pointer","asset_pointer":"file-service://{file_id}"}`,
必须再 `GET /backend-api/files/{file_id}/download`。⇒ **网关要在请求周期内下载完**。

### 3.3 额度查询是独立接口(不消耗生图次数)

`POST /backend-api/conversation/init` → `limits_progress[]` 里
`feature_name == "image_gen"` 的 `remaining` 与 `reset_after`。
magpie 拿它做 120 分钟一次的定时巡检。

### 3.4 错误语义(和直觉差别最大的地方)

| 情况 | 实际表现 | magpie 的处理 |
|---|---|---|
| **额度用完** | **不是 HTTP 429**,是普通 assistant 消息,文案含「图像生成请求上限」「用量上限」等,带「X 天/小时后重置」 | 正则识别文案 + 解析重置时间 → 账号等恢复 |
| **内容策略拒绝** | 也是**普通消息**(不是 403),文案含「内容政策」「防护限制」「违反」 | 识别文案 → 报 400 语义,**不动账号** |
| **真正的速率限制** | HTTP 429,带 `Retry-After`,或 body 有 `retry_after`/`resets_in_seconds`/`clears_in` | 短冷却 + 换号 |
| **token 失效** | HTTP 401 | 走 refresh 续期 |
| **账号被封/风控** | HTTP 403 | 换号 + 累计次数 |

magpie 代码里留了一条警告:笼统的「不能生成」文案曾把「额度用完」误判成「内容策略拒绝」,
所以**额度识别必须排在策略识别之前**,策略关键词表不能留泛化短语。

---

## 4. 对原规划的修正

### 4.1 「429 = 冷却」与「额度用完」要靠**信号来源**区分

额度用完根本不走 429,走普通消息里的文案 + 重置时间。
状态机必须分 `cooldown`(429,秒~分)与 `quota_exhausted`(额度,小时~天,带 `reset_after`)。
一刀切 429 会把额度耗尽的号反复拉起来再失败。

### 4.2 403 累计阈值:方向对,但要和「我们映射的 403」解耦

策略拒绝是普通消息不是 403,所以真 403 基本是账号侧问题,累计打标合理。
但网关对外 HTTP 码要跟内部 `error_code` 解耦:策略拒绝对外 400,**不进 403 计数**。
否则一句违禁 prompt 会把好账号烧掉。

### 4.3 额度应主动查,不是「请求末尾顺手看 SSE」

`conversation/init` 是独立、不消耗次数的额度接口,主动查更可靠。
SSE 尾部是否带额度信息 —— magpie 没实现,**待实测**。

### 4.4 生图的 sentinel 是另一条流程

注册流用 `auth.openai.com/sentinel/req`(gptrgtry 的 `internal/sentinel`);
生图用 `chatgpt.com/backend-api/sentinel/chat-requirements` + proof token + `X-Conduit-Token`。
gptrgtry 的 `internal/sentinel` **不能直接复用**。

### 4.5 指纹固定:aurora 已经给了正确形态

aurora 把 `BrowserFingerprint` 挂在 `Account` 上,按 profile 池分配 —— 这正是我们要的。
gptrgtry 的 `internal/browserfp` 是**全局单例**(`Init()`/`EnsureInit()`/`Get()`),
`Build25()` 每次随机 ⇒ 多账号并发必须改成 per-account 实例并持久化。
**照 aurora 的形态改,不要另发明。**

同理 HTTP client 是**账号态**(cookie jar + uTLS profile 绑账号)
⇒ **连接数上界 = 账号数**,并发上限天然被「可用账号数」卡死。

### 4.6 SQLite 与「多 VPS 分布式」互斥,必须早定

- (a) 中心库(Postgres):强一致,取号走网络。
- (b) 各节点本地库 + 主控下发 + **租约**:低延迟,要解决「两节点同时拿到同一账号」。

⇒ 建议:存储层做成接口,单机 SQLite 实现,分布式阶段换 Postgres;
**租约接口在单机版就要留位置**,否则分布式阶段要重写调度器。

### 4.7 401 只走 refresh,不重新登录

重新登录会吊销该账号其它会话的 token(已实测)。

---

## 5. 账号状态机(修订版)

| 状态 | 含义 | 离开条件 |
|---|---|---|
| `fresh` | 可用 | 被领用 |
| `in_use` | 持有租约,处理请求中 | 请求结束 / 租约超时 |
| `cooldown` | 收到 429,短冷却 | `retry_after` 到期 |
| `quota_exhausted` | 额度用完 | `reset_after` 到期 |
| `need_refresh` | 401,待续期 | refresh 成功 → `fresh`;失败 → `dead` |
| `suspect` | 403 累计中 | 未超阈值 → `fresh`;超阈值 → `banned` |
| `banned` | 封禁 | 人工解禁 |
| `dead` | refresh 失败 / 明确不可用 | 人工处理 |
| `disabled` | 人工禁用 | 人工启用 |

aurora 现有 6 态(Pending/Active/Expired/RateLimited/Disabled/Banned)可作为起点,
但 `quota_exhausted` / `suspect` / `dead` / `in_use`(租约)是新增的。

### 5.1 错误分级

| 上游信号 | 动作 | 账号状态 | 对调用方 |
|---|---|---|---|
| HTTP 401 | 换号;后台 refresh 续期 | `need_refresh` → 成功 `fresh` / 失败 `dead` | 内部重试,终态 502 |
| HTTP 429 | 换号 | `cooldown` | 内部重试,终态 429 |
| HTTP 403 | 换号 | `suspect` +1;超阈值 `banned` | 内部重试,终态 502 |
| 普通消息 = 额度用完 | 换号 | `quota_exhausted`(带 `reset_after`) | 内部重试,终态 429 |
| 普通消息 = 策略拒绝 | **不换号** | 不变 | 终态 400 |
| 5xx / 网络错 | 换号 | 不变 | 内部重试,终态 502 |

### 5.2 额度恢复时间从哪来

1. `conversation/init` → `limits_progress[image_gen].reset_after`(准)
2. 额度用完消息里的「X 天/小时/分钟/秒后重置」(兜底,正则)
3. 都没有 → 保守冷却(比如 6 小时)

---

## 6. 分解:六个项目(重估后)

```
   P0 gptrgtry ──┐
   (注册/代理)   │
                 ├──▶ P2 imgapi 纯协议生图核心
   P1 v6-proxy ──┘         ▲
   (独立仓库)              │
                   *** 已存在于 new_aurora ***
                          │
                          ▼
                   P3 pool 账号池
                   SQLite · 租约 · 指纹+IP绑定 · 额度 · 分级 · 动态并发
                          │
                          ▼
                   P4 gateway 生图网关
                   限流 · IP白名单 · 访问token · 多图拆分 · usage落库
                          │
                          ▼
                   P5 control 分布式控制面
                   主控下发配置/账号池/白名单 · 多 VPS 节点
```

| 项目 | 内容 | 工作量重估 |
|---|---|---|
| P0 | 注册/代理池 | ✅ 完成 |
| P1 | v6-proxy(独立仓库) | 用户另起 |
| P2 | 生图核心 | **已存在**,只需在真实账号上验证 + 补额度查询/文案识别 |
| P3 | 账号池 | **改造**:JSON→SQLite、加租约、加额度与分级、指纹持久化 |
| P4 | 网关 | **新建**:限流/白名单/token/拆分/usage |
| P5 | 分布式 | **新建** |

### 6.1 代码归属:待定(用户已选「先验证再定」)

| 方案 | 说明 |
|---|---|
| A | 直接在 `new_aurora` fork 上补缺口。最省事,但 fork 与 upstream 越来越难同步 |
| B | 把 aurora 的 `chatgpt`/`accounts`/`handler`/`typings` 移植进 gptrgtry,注册+网关一体。一套指纹/httpclient/代理实现 |
| C | 新起干净仓库只抄必要部分 = 重写 P2,不推荐 |

---

## 7. 动态并发与动态加载

- **并发上界** = `min(用户设置的并发上限, 当前可用账号数)`
  (一个账号同一时刻只处理一个请求 —— 会话态 + 配额)
- **常驻内存账号数** = 并发数 × 2~3
- 冷加载代价 = 一次 refresh + 一次额度查询,不能太频繁
- 需要 `Acquire(ctx) (*Account, error)` / `Release(account, outcome)` 接口

---

## 8. 网关层

### 8.1 限流

- 令牌桶:`rate`(每秒补充) + `burst`(桶容量)
- 粒度待定:全局桶 / 每 API key 桶 / 每账号桶
- 多 VPS 下单机令牌桶 ≠ 全局限流 ⇒ 分布式阶段需集中计数或按节点均分

### 8.2 多图拆分

客户端要 n 张 ⇒ 网关拆成 n 个单图请求,分发到 n 个账号。
代价:n 倍额度,n 倍延迟(max 而非 avg)。

### 8.3 访问控制

- **IP 白名单**:只放行指定来源 IP
- **访问 token**:创建时绑定 IP,请求时校验 token + 来源 IP

### 8.4 usage 记录

```
request_id, api_key_id, account_id, conversation_id, prompt_hash,
status, latency_ms, bytes, upstream_error_code, created_at
```

图片本体存对象存储/本地,表里存路径。

---

## 9. P2 验证结果(2026-12-01 实测)

**结论:纯协议生图链路 100% 跑通。** 用 `gptfree.txt` 第一个账号(邮箱+密码+TOTP MFA),
出口 `156.229.165.170`(clash `Misaka-Hysteria2-US`),**gptrgtry 现有组件全部复用**,
生成出一张 2.3 MB 的 PNG(提示词 "a red apple on a wooden table",图完全对得上)。

### 9.1 验证链路(全部 HTTP 200)

| 步骤 | 端点 | 结果 |
|---|---|---|
| 登录 | `auth.openai.com` OAuth 密码 + TOTP MFA | ✅ 拿到 access_token + refresh_token,**不需要邮箱验证码** |
| 额度 | `POST /backend-api/conversation/init` | ✅ `limits_progress[image_gen].remaining=5` |
| sentinel | `POST /backend-api/sentinel/chat-requirements/prepare` | ✅ prepare_token 3852 字符 |
| PoW | 同上响应的 `proofofwork` | ✅ `prooftoken.SolveProofToken` 解出 605 字符 |
| turnstile | 同上响应的 `turnstile.dx` | ✅ `turnstile.SolveDX` 解出 1112 字符 |
| finalize | `POST /backend-api/sentinel/chat-requirements/finalize` | ✅ token 3236 字符,`expire_after=540` |
| 会话准备 | `POST /backend-api/f/conversation/prepare` | ✅ conduit_token 351 字符 |
| 生图 | `POST /backend-api/f/conversation`(SSE) | ✅ 拿到图片资产指针 |
| 资产定位 | `GET /backend-api/files/{id}/download` | ✅ JSON 里的 `download_url` |
| 取字节 | `GET /backend-api/estuary/content?id=…&sig=…` | ✅ PNG 2 376 116 字节 |

### 9.2 关键实测事实

- **账号是 free 套餐**:persona=`chatgpt-freeaccount`,`plan_type=free`,
  `image_gen` 额度 **5 次/天**,`reset_after` 是 **UTC**(换算北京时间要 +8)。
- **资产指针前缀是 `sediment://`**(不是 magpie 常见的 `file-service://`),
  但 `/backend-api/files/{id}/download` 照样能定位到 —— 三条路径返回同一个 download_url:
  `files/{id}/download`、`files/download/{id}`、`conversation/{cid}/attachment/{sid}/download`。
- **下载是两跳**:第一个端点返回 JSON 里的 `download_url`,再去 estuary 取字节。
- **estuary 不能带 `Origin` / `Sec-Fetch-*` 头**(magpie 踩过:带了就 404)。
- **SSE 事件类型**(`f/conversation` 返回):
  `(no type)×26`、`message_marker×4`、`title_generation×2`、`ads×1`、
  `beacon_ui_response×1`、`message_stream_complete×1`、`resume_conversation_token×1`、
  `server_ste_metadata×1`。
  ⇒ **事件大多没有 `type` 字段**,消息类型在 `message_type` 里;
  图片资产指针是 `content_type=image_asset_pointer` + `asset_pointer=sediment://…`。
- **整条链路约 24 秒**(sentinel 求解占大头)。
- 生图后 `image_gen.remaining` 从 5 变 4 —— **额度扣减确认**。

### 9.3 复用情况:gptrgtry 现有组件够用

| 需要的能力 | gptrgtry 现状 |
|---|---|
| requirements token(p) | ✅ `internal/prooftoken` |
| PoW 求解 | ✅ `internal/prooftoken.SolveProofToken` |
| turnstile dx 求解 | ✅ `internal/turnstile.SolveDX`(**实测可用,一行没改**) |
| 浏览器 TLS 指纹 | ✅ `internal/httpclient/bogdanfinn`(uTLS Chrome 指纹) |
| 账号登录拿 token | ✅ `internal/auth`(+ MFA) |
| 代理 | ✅ `internal/proxy` |

⇒ **P2 不需要从零写**,只需把这条链组装成一个包(`internal/imgapi`):
sentinel → conversation prepare → SSE → 资产下载 → 额度查询 → 错误分类。

### 9.4 尚未验证项

- 额度用完的**真实文案**(得等这 5 次用完)
- 内容策略拒绝的文案(需要一个会触发策略的 prompt)
- 真 429 的 `Retry-After` 表现
  （**解析器已就位**：`internal/imgapi/retry.go`，容错写法；
  响应头认 delta-seconds 与 HTTP-date，body 认顶层 `retry_after`/`resets_in_seconds`/`clears_in`。
  单位是**按字段名推断**、嵌套位置**未覆盖** —— 实测后要回来校正。校正落点与
  验收动作见 [P2-7](../orchestration/tasks/P2-7.md)）
- 403 的响应体形状
- SSE 尾部到底有没有额度信息(**这次没看到** —— 额度是从 `/conversation/init` 查的)
- `download_url` 的有效期

---

## 10. 待定问题

1. **代码归属**:A / B / C(验证已完成,可以定了)
2. **仓库**:v6-proxy 另起仓库 —— 协议要不要在本仓库先定义好?
3. **存储**:SQLite 单机先跑,分布式换 Postgres,还是一开始就 Postgres?
4. **网关对外协议**:完全兼容 OpenAI `POST /v1/images/generations`,还是自定义?
   (aurora 已经是 OpenAI 兼容,沿用最省事)
5. **多图拆分**:n 张并行还是串行?允许同一账号承担多张吗?
6. **限流粒度**:全局 / 每 API key / 每账号?
7. **配额探测频率**:每账号多久探一次?(magpie 用 120 分钟)
8. **指纹固定粒度**:UA + 视口 + 时区 + 语言 + `sec-ch-ua` + device_id + session_id?
   (aurora 的 `BrowserFingerprint` 已含 `OaiDeviceID`/`OaiSessionID`,照它)
9. **「一号一出口」在生图期**:一个出口承载多个号生图,会不会被关联?**必须实测**
10. **部署形态**:数据节点几个?账号池一份还是每节点一份?
11. **控制面**:要不要管理界面,还是配置文件 + CLI?

---

## 11. 待实测清单

- [x] **用账号跑通一次生图**(2026-12-01,free 账号,PNG 2.3 MB)
- [x] `chat-requirements` 在纯协议下的完整请求/响应形状
- [x] `f/conversation` 的 SSE 事件序列
- [x] 生图后的额度扣减确认(5 → 4)
- [ ] 额度用完的真实文案 + 「X 后重置」解析样本
- [ ] 内容策略拒绝的真实文案样本
- [ ] 429 的 `Retry-After` / body 字段实际取值
      （解析器已就位：`internal/imgapi/retry.go`。待确认：头给不给、给哪种形态、
      body 有哪些字段、**嵌不嵌套**、**单位是什么** —— 见 [P2-7](../orchestration/tasks/P2-7.md)）
- [ ] 403 的响应体形状(有没有可判定的封禁信号)
- [ ] `download_url` 的有效期
- [ ] SSE 尾部到底有没有额度信息(这次没看到)
- [ ] 一个出口 IP 承载多个账号生图,会不会被关联
- [ ] 多 VPS 部署时的**每节点出口 IP 隔离**方案

---

## 12. P2 实现设计

### 12.1 指纹模板库

**不用逐字段随机,用模板。** 现在的 `browserfp.Generate` 是逐字段独立随机的,会造出自相矛盾的画像
(platform 说 Mac 而 UA 说 Windows;语言是 `ja` 而时区是 `+08:00`;`Profile.TimezoneOffset`
随机而 25 字段 `[1]` 用的是 `prooftoken` 里硬编码的 `America/Los_Angeles`)。
模板库把「设备型号」变成一条**构造好、验证过自洽**的完整画像。

```go
// internal/browserfp/templates.go
type Template struct {
    ID       int     // 稳定 id,append-only
    Name     string  // 人可读,便于运营挑
    UA       string
    Timezone string  // IANA 名(如 "Asia/Shanghai")—— 25 字段 [1] 的 Date.toString 要用
    Profile  Profile // 完整画像(16 个维度)
}
```

**模板自洽的硬要求**(构造时逐条断言,单测覆盖):

| 关系 | 规则 |
|---|---|
| UA 平台 ↔ `Platform` | `Windows NT` → `Win32`;`Macintosh` → `MacIntel` |
| `Language` ↔ `Timezone` ↔ `TimezoneOffset` | 同一时区区的语言(`en-US`→美区时区,`zh-CN`→`Asia/Shanghai`) |
| `WebGLVendor` ↔ `WebGLRenderer` | 成对取值(现状已配对,继续保持) |
| 硬件档位 ↔ UA 声称的设备 | `DeviceMemory`/`HardwareConcurrency`/`JSHeapSizeLimit` 要合理 |

**append-only 规则:模板 id 不复用、内容不修改。** 改一条 = 新增一条新 id。
否则改了模板 → 已绑定的老账号指纹跟着变 → 同一账号前后指纹不一致
(注册一套、生图另一套)—— 比指纹随机更可疑,直接破坏「每账号固定指纹」这个前提。

**存哪:代码内置静态表**(不是数据库表)。理由:
- 指纹是**代码级资产**,集中可审计(git diff 看得出指纹库改了什么);
- `imgapi` 保持纯库,不依赖 DB;
- 换指纹 = 改 id 映射,或运行时 `UPDATE accounts SET fingerprint_id=…`。

规模:8~12 条,覆盖 Win/Mac/Linux × Chrome 146/147/148 × 2~3 种分辨率 × `en-US`/`zh-CN`。

**每模板可绑多个号** —— 现实里同型号机器成千上万,共用模板不构成异常信号。
真正必须唯一的是 `device_id`。

### 12.2 窄账号表

```sql
CREATE TABLE accounts (
  id                INTEGER PRIMARY KEY,
  email             TEXT NOT NULL UNIQUE,
  access_token      TEXT,
  refresh_token     TEXT,
  status            TEXT NOT NULL,   -- fresh/in_use/cooldown/quota_exhausted/
                                  -- need_refresh/suspect/banned/dead/disabled
  status_until      INTEGER,        -- 状态解除时间戳
  -- 指纹:两个整数就够,16 个维度全在 browserfp.Templates 里
  fingerprint_id    INTEGER NOT NULL,    -- → browserfp.Templates[id]
  device_id         TEXT NOT NULL UNIQUE, -- 每号唯一(见下)
  -- 额度
  image_remaining   INTEGER,
  image_reset_at    INTEGER,
  quota_checked_at  INTEGER,
  -- 计数
  forbidden_count   INTEGER NOT NULL DEFAULT 0,
  used_count        INTEGER NOT NULL DEFAULT 0,
  last_error        TEXT,
  -- 代理绑定
  proxy_url         TEXT,
  proxy_identity    TEXT,
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL
);
```

**`device_id` 不能省,也不能共用模板的值。** 它是每号唯一的设备标识:
进 25 字段 `[14]`、`oai-device-id` 请求头、`oai-did` cookie、sentinel 请求体的 `id`。
两个号共用一个 device_id = 「同一台机器登了两个号」,比共用指纹严重得多。

### 12.3 `imgapi` 包

职责边界:**只做纯协议调用 chatgpt.com 的生图能力**。
不碰账号池、限流、网关、OpenAI 兼容层 —— 那些是 P3/P4 的事。

```
internal/imgapi/
  imgapi.go       Client / Config / 公开接口
  sentinel.go     chat-requirements prepare → finalize
  conversation.go /f/conversation/prepare + /f/conversation 请求体
  sse.go          SSE 解析(资产指针、文本、错误文案)
  assets.go       资产定位 + estuary 取字节
  quota.go        /conversation/init 额度
  errors.go       上游错误 → 语义化分类
```

```go
type Config struct {
    AccessToken string
    Proxy       string
    // Fingerprint 是这个账号的固定画像,**整体传** ——
    // 拆成零散字段就一定会配错(UA 说 Chrome 148 而 sec-ch-ua 说 146、
    // 屏幕尺寸和 turnstile 的 window mock 对不上)。
    Fingerprint browserfp.Template
    // DeviceID 每号唯一;进 25 字段 [14] 和 oai-device-id 头。
    DeviceID string
}

type Client struct{ /* ... */ }
func New(cfg Config) (*Client, error)

type GenerateOptions struct {
    Prompt string
    Model  string // 空 => "auto"
}

type Result struct {
    ConversationID string
    Images         []Image // 已下载到内存的字节
    Text           string  // 上游文本(可能是拒绝说明)
}

type Image struct {
    FileID   string
    Filename string
    MIME     string
    Data     []byte
}

func (c *Client) Generate(ctx context.Context, opts GenerateOptions) (*Result, error)
func (c *Client) Quota(ctx context.Context) (Quota, error) // 不消耗额度

type Quota struct {
    Remaining int
    ResetAt   time.Time
    HasLimit  bool
}
```

### 12.4 配套改造:指纹必须「同一份」喂两处

现在 p token 和 turnstile 的 window mock **各读各的全局画像**
(`prooftoken` → `fingerprint.Build25` vs `turnstile.SolveDX` 内部 `browserfp.Get()`)。
单账号没事,**多账号并发必崩** —— 两号共用画像,或请求中途画像被换掉。

改造:

```go
// 现状:读全局单例
func SolveDX(requirementsToken, dx string) (string, error)
// 新增:显式传画像
func SolveDXWith(requirementsToken, dx string, p *browserfp.Profile) (string, error)
```

`imgapi` 内部两处**必须吃同一份** `Fingerprint.Profile`:
25 字段用到的维度(`ScreenWidth/Height`、`Language`、`HardwareConcurrency`、`BuildID`、`Timezone`)
和 window mock 用到的维度(`WebGL*`、`DeviceMemory`、`Network*`、`DevicePixelRatio`、
`ScreenAvailHeight`、`ScreenColorDepth`)。少一个维度就是一处指纹不一致。

`prooftoken.Config` 也要跟着改:把 `Timezone` 从硬编码 `America/Los_Angeles`
改成来自模板;`DeviceID` **必须覆盖**(现在的 `NewConfig` 内部是 `randomUUID()`)。

### 12.5 错误分类(顺序不能反)

```go
var (
    ErrUnauthorized   = errors.New("imgapi: token 无效")
    ErrRateLimited    = errors.New("imgapi: 被限流")
    ErrForbidden      = errors.New("imgapi: 账号被封")
    ErrQuotaExhausted = errors.New("imgapi: 生图额度用完")
    ErrContentPolicy  = errors.New("imgapi: 内容策略拒绝")
)

type Error struct {
    Kind       error          // 上面五个之一
    Status     int
    RetryAfter time.Duration  // 429 / cooldown 用
    ResetAt    time.Time      // 额度用完用
    Message    string         // 上游原文
}
```

| 顺序 | 信号 | Kind | 备注 |
|---|---|---|---|
| 1 | HTTP 401 | `ErrUnauthorized` | 走 refresh 续期 |
| 2 | HTTP 429 | `ErrRateLimited` | `Retry-After` 头 / body 的 `retry_after`·`resets_in_seconds`·`clears_in` |
| 3 | HTTP 403 | `ErrForbidden` | 账号侧问题,累计计数 |
| 4 | **正文文案**「图像生成请求上限」「用量上限」… | `ErrQuotaExhausted` | **必须排在策略之前** |
| 5 | **正文文案**「内容政策」「防护限制」「违反」… | `ErrContentPolicy` | 调用方的锅,不该换号 |

第 4/5 条都是「HTTP 200 但正文是拒绝文案」—— ChatGPT 的常态。
magpie 踩过:泛化文案(如「不能生成」)会把额度耗尽误判成策略拒绝,
所以**额度识别排在策略识别之前**,策略关键词表里不能留泛化短语。

### 12.6 三个必须写进注释的坑

1. **estuary 取字节不能带 `Origin` / `Sec-Fetch-*` 头** —— 带了返回 404。
   谁「顺手补全 header」谁就把它弄坏。
2. **SSE 事件大多没有 `type` 字段**,消息类型在 `message_type` 里 ——
   解析要按 `message_type` 走,不能只认 `type`。
3. **sentinel token 只有 540 秒有效期** —— 长任务要能重跑 prepare,不能复用过期 token。

### 12.7 测试策略

全离线(`httptest` 假服务器),不碰真实网络:
SSE 解析、错误文案分类顺序、额度解析、两跳下载、资产两种前缀(`file-service://` 与 `sediment://`)、
模板自洽性断言、`prooftoken`/`turnstile` 用的是同一份画像。

---

## 13. 实现计划

P2 的逐任务实现计划(7 个任务:模板库 → 指纹同一份 → imgapi 骨架 → 会话/SSE → 资产下载 → 错误分类 → CLI 接入):

`docs/superpowers/plans/2026-12-01-p2-imgapi-and-fingerprint-templates.md`
