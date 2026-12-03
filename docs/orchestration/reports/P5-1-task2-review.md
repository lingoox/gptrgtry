# P5-1 Task 2 评审 —— `internal/control/agent`(节点侧注册客户端)

> 评审对象:`d40f10e`(实现)+ `c3b96da`(报告),diff 包
> `.superpowers/sdd/2026-12-03-p5-1-node-registration-health/review-d06f7f7..c3b96da.diff`。
> 需求书:`.../task-2-brief.md`。
> **本评审没有重跑整套测试**(协调方已实跑 `go build/vet/test ./...` 全绿);
> 我做的是**静态核对 + 变异无关的接口语义核对**,
> 另外只读了三处**未改动**的文件来判断接口语义:
> `internal/control/protocol.go`、`internal/control/master/server.go`、`internal/control/master/registry.go`。

---

## 0. 结论摘要(先落盘)

| 项 | 结论 |
|---|---|
| 规格符合性 | **✅**(唯一缺口:brief 点名的 **403 用例**没写,见 I-1) |
| 改动范围 | **零越界** —— 只有 `agent.go` + `agent_test.go` 两个新文件 + 报告 |
| 关键实现 | `agent.go` 与 brief §3.4 参考实现**逐字一致**(逐条核对过结构体/常量/switch/注释锚点) |
| 凭据卫生 | **合格** —— 逐条断言真实值不出现,且 5xx 用例故意把密钥塞进响应体验证「不回显响应体」 |
| 变异自证 | **合格** —— 锚点唯一(命中 1)、变异体自身编译通过、红在**断言**而非编译失败/panic |
| Task quality | **Needs fixes**(两处都很小,且都不需要动被「逐字抄」锁住的 `agent.go` 主体) |

**I-1**(要改的):补一条 **403 ⇒ 退避**的用例(brief 用例要求里明写了 `401/403`)—— 只加测试,不动实现。
**I-2**(要拍板的):`Run` 把所有注册/心跳错误**全部吞掉**且包里**零日志** ⇒ 节点连不上主控时**完全没有诊断**。
这属于参考实现自带的问题(brief 要求逐字抄),**不该由实现者擅自改**,但**必须在 Task 3 之前由协调方拍板**
(要么给 `Config` 加错误回调,要么在 `cmd/control` 层解决 —— 后者做不到,因为 `Run` 连错误都不往外抛)。

---

### Spec Compliance: ✅

逐条对照 brief:

| brief 要求 | 结论 | 证据 |
|---|---|---|
| 只交付 `agent.go` + `agent_test.go` 两个文件 | ✅ | diff 文件清单只有这两个 + 报告;无 `cmd/control`、无 `config/control.example.conf` |
| `agent.go` 照抄 §3.4 参考实现 | ✅ | 逐行核对:常量(`initialBackoff`/`maxBackoff`)、`Config` 十个字段、`Agent` 结构体、`New` 的四段兜底、`post` 的 switch 顺序、全部中文注释,均与参考实现一致 |
| 只从 `internal/control` 读 7 个符号 | ✅ | `agent.go:130-138`(`RegisterRequest`/`RegisterResponse`)、`agent.go:153-158`(`HeartbeatRequest`/`HeartbeatResponse`)、`agent.go:143`(`HeartbeatIntervalSeconds`)、`agent.go:139`/`159`(`PathRegister`/`PathHeartbeat`)、`agent.go:95`(`DefaultHeartbeatInterval`) |
| D8 · 指数退避且有上限(1s→2s→4s…封顶 30s) | ✅ | `agent.go:271-277`(`nextBackoff`)、`agent.go:179`/`195`(两处退避) |
| D8 · 404 与其它错误分开处理 | ✅ | `agent.go:243`(404 ⇒ `ErrUnknownNode`)、`agent.go:245`(401/403)、`agent.go:248`(其它非 2xx);`agent.go:189-192`(404 ⇒ 重新注册) |
| D8 · 错误文本不回显密钥 | ✅ | `agent.go:246`/`250` 只带状态码;`agent.go:243` 只带哨兵;`agent.go:239` 包的 `url.Error` 只含 URL(Go 会把 userinfo 里的口令替换成 `***`),不含 `Secret` |
| D8 · 等待可注入(`Config.Wait`) | ✅ | `agent.go:56-60`、默认实现 `agent.go:280-292`(`waitCtx`) |
| D12 · 全离线、时钟可注入 | ✅ | 测试只有 `httptest`(`agent_test.go:131`、`agent_test.go:260`、`agent_test.go:434`、`agent_test.go:522`);`Config.Now` 在 `agent.go:61-62`,测试里用 `stepClock`(`agent_test.go:149`) |
| T51.10 ① 注册一次 ⇒ 之后周期心跳 | ✅ | `agent_test.go:166`:注册=1、心跳=2、等待序列=[5s 5s 5s] |
| T51.10 ① 404 ⇒ **重新注册**(数注册次数) | ✅ | `agent_test.go:208`:注册=2、心跳=3 |
| T51.10 ① 401/403 ⇒ 退避 | ⚠️ **部分** | 401 有(`agent_test.go:345`、`agent_test.go:383` 六个子测试里也只有 401);**403 没有任何用例** ⇒ 见 I-1 |
| T51.10 ① 错误文本不含密钥 | ✅ | `agent_test.go:383-487` 六条子测试逐条断言**真实值不出现** |
| T51.10 ① 主控挂掉 ⇒ 退避,**等待时长递增且有上限** | ✅ | `agent_test.go:258`:断言完整序列 `[1s 2s 4s 8s 16s 30s 30s 30s]`,不是「不小于 0」 |
| T51.10 ② **真主控**端到端(列表里有它 + 心跳推进 `last_heartbeat`) | ✅ | `agent_test.go:511`:用 `master.New` + `master.NewServer`,断言节点数=1、`SessionID` 一致、`Addr`/`Version` 原样、`State=healthy`、`LastHeartbeat.After(RegisteredAt)` |
| T51.12 逐条断言(鉴权失败 / 4xx / 连接失败) | ✅ | 401(`agent_test.go:384`)、5xx(`agent_test.go:402`)、404(`agent_test.go:418`)、连接失败(`agent_test.go:433`)、URL/body(`agent_test.go:449`)、构造期(`agent_test.go:477`) |
| 变异自证 P51-M6 | ✅ | 锚点 `registered = false` 逐字唯一(命中 1,`agent.go:191`);变异体**编译通过**;红在**断言**「注册次数 = 1, 期望 2」;无 panic;还原走仓库外副本 |
| 无 `time.Sleep`、无第三方依赖、无真实域名 | ✅ | 全文无 `time.Sleep` 调用(仅 `agent_test.go:24` 注释里出现);只用标准库;只连 `127.0.0.1` |
| 注释中文、说「为什么」 | ✅ | 退避上限、密钥只在头上、404 单独处理都写了「为什么」 |

**Extra(不该做却做了)**:无。没有顺手加 `cmd/control`、没有 `${NAME}` 展开、没有后台扫描 goroutine、没有多余导出。

**Misunderstood**:无。404 ⇒ 重新注册、其它错 ⇒ 退避的语义与 D8 完全一致。

---

### Strengths

- **`agent.go` 与 brief 的参考实现逐字一致** —— 我逐段核对了常量、`Config` 十个字段的顺序与注释、`Agent` 结构体、`New` 的四段兜底逻辑、`post` 的 switch 顺序、`nextBackoff`/`waitCtx` 的边界,没有擅自改动、没有「顺手优化」。「逐字抄」这个硬要求被认真执行了。
- **报告的 `file:line` 表是准的** —— 我用 diff 行偏移(`file_line = diff_line - 365`)把报告 §2 的每个符号位置都反算了一遍(`ErrUnknownNode` 23、`New` 80、`Register` 129、`Run` 169、`post` 225、`waitCtx` 280),**全部命中**;锚点行 `registered = false` 确实在 `agent.go:191`。
- **测试验的是真行为,不是 mock 出来的假象** —— 假主控(`agent_test.go:30`)在 HTTP handler 里**真的解析请求头/URL/体**再断言;端到端那条(`agent_test.go:511`)直接对着 Task 1 的**真主控**跑,断言落到主控目录里的 `SessionID`/`Addr`/`Version`/`State`/`last_heartbeat`。
- **退避断言是完整序列**(`agent_test.go:284-287`:`1s 2s 4s 8s 16s 30s 30s 30s`),而且 `Wait` 注入成「立刻返回」,**一次 sleep 都没有** ⇒ 结构上不可能 flaky。
- **凭据卫生的断言方式是对的** —— 断言 `strings.Contains(err.Error(), testSecret)` **真实值不出现**,而不是断言「`***` 出现没出现」;而且 5xx 那条**故意把密钥塞进主控响应体**(`agent_test.go:405`)来证明 `agent.go:248-251` 真的不回显响应体 —— 这比一般人会写的断言强一档。
- **测试里有兜底上限**(`agent_test.go:223` 的 `maxWaits = 20`、`agent_test.go:265` 的 `wantWaits`),agent 逻辑坏掉时是**报红**而不是把测试挂死 —— 这个习惯很好,变异自证能拿到「断言红」也正是靠它。
- **变异自证的纪律到位** —— 锚点逐字且唯一、确认变异体自身 `go vet` 通过(排除假红)、用**仓库外**的干净副本 `cp` 回去而不是 `git checkout --`,还原后 md5 校验。
- **边界自律** —— 没有碰 `protocol.go` / `master/**` / `cmd/**` / `config/**`,没有建 Task 3 的文件,报告文件也用显式 pathspec 提交。

---

### Issues

#### Critical (Must Fix)

无。

#### Important (Should Fix)

**I-1 · brief 点名的 `403 ⇒ 退避` 用例缺失**
`agent_test.go` 全文只有 401(`agent_test.go:345` 的 `TestAgentRunAuthFailureBacksOff`、`agent_test.go:384` 的子测试),**没有一条用例让主控回 403**。
而 brief 的用例要求 T51.10 ① 明写:「**401/403** ⇒ 退避」。
- 为什么值得补:403 恰恰是**主控在真实故障里最可能回的鉴权类状态码** —— `master/server.go:118-121`:`node_id 与密钥不匹配` ⇒ 403(401 是密钥根本不对)。也就是说,「节点名配错 / 密钥配错节点」这个最常见的部署事故,当前**一条用例都没有**。
- 老实说风险不高:403 与 401 共用同一个 switch 分支(`agent.go:245`),对「退避」语义没有差别;把 403 从那个 case 里删掉,行为也几乎不变(会落到通用非 2xx 分支,同样退避)。所以这条的价值在于**把 403 的错误文本钉住**,而不是覆盖一条新逻辑。
- 怎么改:在 `agent_test.go:345` 那条里加一个 403 的子用例(或加一个 `registerStatus: http.StatusForbidden` 的用例),断言退避序列与「不重新注册」。**只加测试,不动 `agent.go`。**

**I-2 · `Run` 把所有错误吞掉,且包内零日志 ⇒ 节点失联时完全没有诊断**
`agent.go:177-184` 与 `agent.go:194-200`:注册失败、心跳失败,`err` 只在 `errors.Is(err, ErrUnknownNode)` 那一次被看一眼,其余**直接丢掉**;`Run` 只在 `ctx` 取消或 `Wait` 返回错误时返回(`agent.go:169-207`)。整个包没有 `log`、没有 `OnError` 回调、没有 `LastError()`。
- 真实后果:一个连不上主控的节点会**每 30s 静默重试一次**,日志里一行字都没有;而 Task 3 的 `cmd/control` **也拿不到**任何信号 —— 因为 `Run` 根本不往外抛这个错误。叠加 401/403(密钥/节点名不匹配)就是:**配错的节点会永远安静地失败下去**,运维没有任何抓手。这正是「会咬人」的那一类问题。
- ⚠️ **责任划分**:这来自 brief 钦定的参考实现(逐字抄是硬要求),**实现者擅自改才是错的**;但实现者的报告 §11 只提了两条**站不住**的顾虑(见 M-6),**没有提这条真正会咬人的**。
- 怎么改(**要协调方拍板,别让实现者自己动**):① 给 `Config` 加 `OnError func(error)`(或 `Logger`),`Run` 在两处错误分支回调 —— 这会改参考实现,需要先更新 brief;② 或者退一步,`Run` 记录 `lastErr` 并暴露 `LastError() error`,由 Task 3 在 `cmd/control` 里打印 —— 但注意**必须由 Task 3 打,不能指望 `Run` 返回**。

#### Minor (Nice to Have)

**M-1 · 心跳响应里的心跳间隔被解析后丢弃**
`agent.go:158` 解出 `control.HeartbeatResponse`,但 `agent.go:159` 直接 `return a.post(...)`,`HeartbeatIntervalSeconds` 从没被采纳;生效的间隔只来自**注册**响应(`agent.go:143-146`)。
今天无害:主控的间隔在构造期就固定了(`registry.go:147` 恒返回 `r.opts.HeartbeatInterval`),不存在「主控中途改间隔」。但协议里 `protocol.go:120` 明写心跳响应带的就是「主控要求的心跳间隔」,agent 只认一半 ⇒ 将来主控若支持动态调整间隔,agent 会悄悄用旧值。

**M-2 · 注册响应回显的 `NodeID` 没被自检**
`protocol.go:96-97` 明写:「NodeID 回显节点名(**便于 agent 自检**)」,但 agent 只用了 `HeartbeatIntervalSeconds`(`agent.go:143`),`resp.NodeID` **一次都没读**。
真实后果:多主控/反向代理误路由时,注册落到主控 A、心跳落到主控 B ⇒ 无限 404 重注册循环,而 agent **没有任何自检信号**。一行 `if resp.NodeID != "" && resp.NodeID != a.cfg.NodeID { ... }` 就能把这种事故钉死在当场。

**M-3 · `MasterURL` 带尾斜杠会让节点永远注册不上**
`agent.go:230`:`a.cfg.MasterURL+path`。若配置写成 `http://10.0.0.1:9000/`,拼出来是 `//control/v1/nodes/register` ⇒ Go 的 `http.ServeMux` 会因路径未规范化回 **301** ⇒ `http.Client` 对 301/302/303 会把 **POST 降级成 GET** ⇒ 主控回 **405 只支持 POST**(`master/server.go:72-75`)⇒ agent 得到「主控返回状态码 405」,**永远注册不上**,且错误文本完全指不出真正原因。
建议:`New` 里 `cfg.MasterURL = strings.TrimRight(cfg.MasterURL, "/")`,或 **Task 3 解析配置时裁掉尾斜杠**。⚠️ 本卡要求逐字抄参考实现 ⇒ 建议由协调方在 Task 3 之前统一处理,不要在本卡擅自改。

**M-4 · `post` 既不限制也不排空响应体**
`agent.go:241-258`:错误分支直接 `return`,`resp.Body` 没被 drain ⇒ 连接不能复用;成功分支 `json.NewDecoder(resp.Body).Decode(out)`(`agent.go:255`)无大小上限。对可信主控影响很小,但顺手加个 `io.Copy(io.Discard, resp.Body)` 或 `io.LimitReader` 更稳。

**M-5 · `Config.Metrics` 与 `Config.HTTPClient` 两个注入点零覆盖**
`agent_test.go` 全文没有 `Metrics` / `HTTPClient` 字样(已 grep 确认)。`Metrics` 会被**原样上报**给主控并**存进节点目录**(`protocol.go:74-75` 明确提醒「不许放凭据」)—— 至少该有一条用例证明:nil 与非 nil 两种形态都不炸、且非 nil 时字段真的上去了。

**M-6 · 报告 §11 的两条「顾虑」站不住**
- 「主控重启 ⇒ 一波**重新注册风暴**」被夸大了:每个节点在一次主控重启里只**多注册一次**;`agent.go:189-192` 的 404 分支虽然 `continue` 跳过等待,但下一轮仍要等一个心跳间隔,而且注册是按 `node_id` upsert(`registry.go:90-93`)。`registry.go:4` 注释描述的正是「目录自己长回来」这个**预期行为**,不是风暴。
- 「`Register` 回 404 ⇒ 退避而不是立刻重注册」不是缺陷:注册分支本来就在**重试注册**(`agent.go:177-184`),「退避后重试注册」正是想要的行为;而且 Task 1 的 `handleRegister` 只回 200/400/401/403/405,**永远回不了 404**(`master/server.go:71-99`)。
⇒ 报告里把两条不存在的问题写成了顾虑,而**真正会咬人的那条(I-2)反倒没提**。

**M-7 · 两处测试断言偏弱**
- `agent_test.go:492` 只断言 `NodeID != ""`,没断言它等于主机名 —— 回落逻辑(`agent.go:87-93`)没被真正钉住。
- `agent_test.go:477-486`(构造期校验)传的是**空** `Secret` ⇒ 「错误文本不含密钥」这条**恒真**(vacuous),证明不了任何东西。要么删掉,要么改成「给了错的 `MasterURL` 时错误文本不含 `Secret`」这类真能失败的断言。

**M-8 · `Agent` 的并发契约注释与实现不一致**
`agent.go:67` 写「**不是并发安全的** —— 一个 Agent 只由一个 goroutine 驱动」,但 `agent.go:75-76` 又给 `interval` 加了 mutex;实际上**唯一可变的字段就是 `interval`,它是被锁保护的** ⇒ 导出的 `Register`/`Heartbeat` 并发调用并不会坏。
要么按契约去掉这把锁,要么把注释改成「`Run` 只能由一个 goroutine 驱动;`Register`/`Heartbeat` 可并发」,免得下一个人按注释写出「不能并发调用 `Register`」的错误约束。

**M-9 · `Draining` 从没被上报(范围外,但 Task 3 要注意)**
`protocol.go:112` 有 `Draining` 字段,`registry.go:135-140` 主控也认(会置 `StateDraining`),但 agent 的心跳体(`agent.go:153-157`)永远不带它 ⇒ 节点优雅下线时主控**不会**把它标成 draining,而是等 TTL+Grace 才判 lost。本卡 brief 没要求,属范围外;但 Task 3 接 SIGTERM 时得知道这条缺口。

**M-10 · `TestAgentRunBackoffSequence` 依赖「已关闭的本地端口必然连接被拒」**
`agent_test.go:260-262`:起一个 `httptest` 再立刻 `Close`,靠 `127.0.0.1` 连接被拒来模拟「主控挂掉」。极小概率下该端口被别的进程抢占 ⇒ 测试会变成另一种失败(而不是想要的退避序列)。风险低,可接受;若想更稳可以换成「起一个只接受连接但从不响应的 server」。

---

### ⚠️ 无法从 diff 验证的项

- 「实现者跑的 `go test ./...` 全绿」我**没有重跑**(协调方已独立确认);本评审的结论全部来自静态核对。
- `agent.go` 与 brief §3.4 的「逐字一致」:协调方已用 sha1 核对(`f883e6f7b99d`);我另外做了结构级复核,结论一致。
- 真实凭据是否为零:协调方已扫过(`internal/control/` 与报告零命中);我复核了 `agent_test.go` 里唯一的凭据字面量 `test-control-secret`(`agent_test.go:20`),是占位值。

---

### Assessment

**Task quality:** Needs fixes

**Reasoning:** 实现本身**干净、忠实、零越界**:`agent.go` 与 brief 钦定的参考实现逐字一致,测试验的是真行为(真主控 + 真 HTTP 记录),凭据卫生是逐条断言真实值不出现,变异自证是真红且纪律正确。唯一**规格缺口**是 brief 点名的 `403 ⇒ 退避` 用例没写(I-1,只加一条测试即可);另有一处**参考实现自带、但实现者没在报告里标出**的运维硬伤(I-2:`Run` 吞掉全部错误 + 零日志 ⇒ 节点失联零诊断),需要协调方在 Task 3 之前拍板。两处都不需要动被「逐字抄」锁住的 `agent.go` 主体。
