# P5-1 Task 2 · 修复轮 1/5 复评(scoped re-review)

> 评审对象:`660a548`(BASE `bf33109`),diff 包
> `.superpowers/sdd/2026-12-03-p5-1-node-registration-health/review-bf33109..660a548.diff`。
> 需求基准:`task-2-brief.md`(原卡)+ `task-2-fix1-brief.md`(本轮)。
> 实现者自述:`docs/orchestration/reports/P5-1-task2-fix1-report.md`。
> **本轮只看这三个文件 + 一处必要的接口语义核对**(`internal/control/master/server.go` 的注册路径状态码)。

---

## 0. 结论(先落盘)

| 项 | 结论 |
|---|---|
| **复评结论** | **Approved** |
| **I-1**（403 ⇒ 退避零覆盖） | **已修好** —— 403 子用例**真的走到 403 分支**(实测错误文本含 `状态码 403`),非恒真用例;遗留 1 条 Minor(没把 `403` 钉进断言) |
| **I-2**（`Run` 吞错 + 零日志) | **已修好** —— `Config.OnError` + `reportError`,注册/心跳两处各调一次,**心跳的 404 不调**;遗留 3 条 Minor(注释措辞、停机噪声通知、panic 未 recover) |
| **M-3**（主控地址尾斜杠 ⇒ 永远注册不上) | **已修好** —— `TrimRight` 覆盖真实故障,实测主控只收到规范路径、无 301、注册成功;但**新引入 1 条 Minor**(裁剪在校验之后 ⇒ `"/"` 绕过空校验) |
| 新引入 Critical | **0** |
| 新引入 Important | **0** |
| 新引入 Minor | **6**(M624~M629,见 §4) |

**复评方法**:逐条对着 diff 判定,并**聚焦跑**了三条相关用例
(`env -u OPENAI_* go test ./internal/control/agent/... -count=1 -run 'TestAgentRunAuthFailureBacksOff|TestAgentRunReportsErrorsToOnError|TestAgentNewTrimsTrailingSlash' -v` ⇒ 全绿);
变异 P51-M12/P51-M13 **没有重跑**,改用**代码构造性推理**判定(见 §3.3);
**没有修改任何代码**;仓库外的一次性探针已删除。

---

## 1. I-1 · 「403 ⇒ 退避」零覆盖 —— ✅ **已修好**

**改法**:`agent_test.go:349-357` 把 `TestAgentRunAuthFailureBacksOff` 改成表驱动,
`agent_test.go:355` 新增 `{"403(节点名与密钥不匹配)", http.StatusForbidden}`;
`agent.go` 的分支逻辑**一行没动**(403 与 401 共用 `agent.go:275` 同一个 switch 分支)—— 与 brief 要求一致。

**独立判定「是不是恒真用例」** —— **不是**,证据有三层:

1. **假主控真的回 403**:`fakeMaster.registerStatus = 403` ⇒ `agent.go:275` 的 401/403 分支命中 ⇒
   错误文本 `agent: 主控拒绝了请求(状态码 %d)` **把状态码写进了消息里** ⇒ 403 是否真的到达 agent,
   **错误文本自己就是证据**。实测输出:
   ```
   agent_test.go:393: 403 ⇒ 退避序列=[1s 2s 4s 8s] 注册次数=4 心跳次数=0
   agent_test.go:415: 403 的错误文本 = "agent: 主控拒绝了请求(状态码 403)"
   ```
2. **断言是真的会失败的**:退避序列逐项比对 `[1s 2s 4s 8s]`、`注册次数=4`、`心跳次数=0`、
   `len(reported)==0` 才算失败、`错误文本不含 testSecret`。
   若把 `agent.go:275` 的 403 从那个 case 里拿掉,403 会落到通用非 2xx 分支(`agent.go:280`),
   **行为几乎不变(仍然退避)** ⇒ 这条用例**抓不到**那种回归(见 M624),
   但它**确实覆盖了「403 走通 ⇒ 退避」这条路径**,比修复前的「零覆盖」是实质改进。
3. **注册次数=4 ≠ 重新注册**:断言的是「每次退避后重试一次注册」(`agent_test.go:394-397`),
   与 5xx 用例同款语义,不与 404 的「重新注册」混淆 —— 这一点是对的。

**顺带**:测试文件里那条「401/403 ⇒ 退避」的注释现在**与代码相符了**(修复前注释与代码不符,正是本条 finding 的由来)。

**判定:已修好。**

---

## 2. I-2 · `Run` 吞掉全部错误 + 零日志 —— ✅ **已修好**(带 3 条 Minor)

**改法**:`agent.go:64-70` 加 `Config.OnError func(error)`;`agent.go:195`(注册失败)与
`agent.go:213`(心跳失败)各调一次 `a.reportError(err)`;`agent.go:232-238` 是 `reportError` 主体。
`agent.go` 与「订正后的方案 §3.4」逐字一致。

### 2.1 「会不会漏调 / 多调」—— 逐路径核过

| 路径 | 是否通知 | 依据 |
|---|---|---|
| 注册失败(5xx/401/403/连接失败) | **调 1 次** | `agent.go:193-195`,每次失败一次 |
| 心跳失败(非 404) | **调 1 次** | `agent.go:212-213` |
| 心跳 404 | **不调** | `agent.go:206-209` 的 `errors.Is(err, ErrUnknownNode)` 先命中并 `continue` |
| ctx 取消 / `Wait` 报错 | 不调 | 不是「主控出错」,是停机 |

**没有漏调、没有重复调。** 聚焦实测:
```
注册失败 ⇒ OnError 被调用 3 次(3 次失败 3 次通知)
心跳失败 ⇒ OnError 被调用 2 次(2 次心跳失败 2 次通知)
404 ⇒ OnError 调用 0 次,注册次数 = 2
```
⇒ 「每一次失败都要通知」被**逐次**钉住(不是只断言 ≥1),而 404 那条**同时断言注册次数=2**,
证明这条用例**真的走过了 404 分支** ⇒ 不是恒真。

### 2.2 但有 3 处不干净(⇒ M625 / M627 / M628)

- **M625 · 注释「404 不走这个钩子」不成立**:`agent.go:68` 的注释是无条件的,
  而**注册路径的 404 会走 OnError**(`agent.go:193-195` 没有 `ErrUnknownNode` 判断)。
  实际不可达(Task 1 的 `handleRegister` 只回 200/400/401/403/405,永远不回 404),
  但注释应改成「**心跳的** 404 不走这个钩子」。
  ⚠️ 顺带一提:正因为注册路径的 404 **会**被通知,「主控挂在子路径上 / 地址配错」这类事故才是**可诊断的**(否则又是静默失败)——
  所以**行为是对的,是注释写宽了**。
- **M627 · 停机时会多一条噪声通知**:ctx 取消时,`Register`/`Heartbeat` 会返回一个包着
  `context canceled` 的错误(`agent.go:262` 的 `agent: 请求主控失败: %w`)⇒ **OnError 收到一条 "context canceled"**。
  运维会在每次优雅停机时看到一条「错误」日志。
- **M628 · `OnError` 里的 panic 没有 recover**:`reportError` 直接 `a.cfg.OnError(err)`(`agent.go:236`),
  回调里一次 panic 就会掀翻 agent 主循环(文档没写这一点)。

### 2.3 「同步回调」算不算缺陷 —— 我的判定:**Minor,不是 Important**

理由:
- 契约**已经写进注释**(`agent.go:66-67`「回调必须快速返回、不要阻塞」),默认 `nil` 时零风险;
- 阻塞的后果是**推迟下一次心跳**(可能让主控判 suspect/lost),属于**调用方的实现责任**,
  而不是一个隐蔽的正确性缺陷 —— 与「静默吞错」那种「没人知道出事了」的性质完全不同;
- 换成异步回调会引入新问题(丢错误、goroutine 生命周期),代价大于收益。

⇒ **建议 Task 3 的回调保持轻量**(同步写一行日志 / 丢进带缓冲的 channel),**不要**在里面做阻塞 IO;
并把这一点写进 `cmd/control` 的注释里。**不构成本轮的 Important。**

### 2.4 凭据卫生未被破坏

`OnError` 收到的是 `post` 包装过的错误,只含状态码/URL,**不含 `Secret`**;
新用例逐条断言 `!strings.Contains(e.Error(), testSecret)`(`agent_test.go:411-414`、`:675-678`)。
节点 id 允许出现在错误文本里这一约束也满足(错误文本里没有 node_id,但那不违反)。

**判定:已修好。**

---

## 3. M-3 · 主控地址带尾斜杠 ⇒ 节点永远注册不上 —— ✅ **已修好**

### 3.1 改法与覆盖度

`agent.go:97`:`cfg.MasterURL = strings.TrimRight(cfg.MasterURL, "/")`。
我实测了 `TrimRight` 的边界语义(仓库外一次性探针,已删):

```
"http://h:9000/"   -> "http://h:9000"     ← 真实故障场景,覆盖 ✓
"http://h:9000//"  -> "http://h:9000"     ← 多斜杠也覆盖 ✓
"http://h:9000"    -> "http://h:9000"     ← 不变 ✓
"http://h:9000/path/" -> "http://h:9000/path"  ← 带前缀的主控本卡不支持(实现者已在顾虑 3 写明)
```

⇒ **真实故障场景(`http://host:9000/`)确实被覆盖**。

### 3.2 新用例是不是真测到了那条 301 路径

`agent_test.go:792-838` `TestAgentNewTrimsTrailingSlash` **对着真主控**(`master.NewServer`)测,
并在 wrapper 里记录主控收到的路径。实测:
```
agent_test.go:836: 带尾斜杠注册成功:路径=[/control/v1/nodes/register] 节点数=1
```
⇒ 主控**只收到 1 个请求**,路径就是规范路径 `/control/v1/nodes/register`(没有 `//`)⇒
**没有 301、没有 POST→GET 降级、没有 405**,节点真的注册进去了(节点数=1)。
断言 `got[0] == control.PathRegister`(`agent_test.go:828`)是**有效**的:
若没有裁剪,第一个记录的路径会是 `//control/v1/nodes/register` ⇒ 断言失败。

### 3.3 变异 P51-M12 能不能抓到这个改动 —— **能(代码构造性判定,未重跑)**

把 `agent.go:97` 换成 `strings.TrimRight(cfg.MasterURL, "")`(= 不裁剪,且 `strings` 仍被使用 ⇒ 编译通过):
`agent_test.go:816` 的 `a.cfg.MasterURL != srv.URL` 断言**先失败** ⇒ 真红、不是假红。
⇒ **P51-M12 的靶子打对了。**

### 3.4 但新引入 1 条 Minor(⇒ M626)

`agent.go:91-92` 的空校验在 `agent.go:97` 的裁剪**之前** ⇒
`New(Config{MasterURL: "/"})`:`"/"` 非空(过了校验)⇒ 被裁成 **`""`** ⇒ **New 成功返回一个空地址的 agent**,
「必须给主控地址」的校验被绕过了;之后请求必然失败,而且错误文本比之前更难懂
(`"http://"` 会被裁成 `"http:"` ⇒ `Post "http:/control/v1/...": http: no Host in request URL`)。
影响:纯垃圾输入,不影响正常配置 ⇒ **Minor**。
⚠️ 根因在**订正后的 §3.4 本身**(校验与裁剪的先后写反了),实现者是逐字抄的 ⇒
**修法属于方案订正**,建议下一轮把裁剪挪到空校验之前(或裁剪后再判空)。

**判定:已修好。**

---

## 4. 新引入的 Minor 列表(**建议编号起点:M624**)

> 协调方已把上一轮的 8 条记入 `docs/orchestration/deferred-minors.md` 的 **M616~M623** ⇒ 本轮新编号从 **M624** 起。

| 编号 | 一句话 | 位置 |
|---|---|---|
| **M624** | 403 子用例**没有把 `403` 钉进断言**(只断言了退避序列/次数/无密钥)⇒ 若哪天 403 被映射到别的分支,行为不变 ⇒ 用例**抓不到**。建议补一句 `strings.Contains(reported[0].Error(), "403")` | `agent_test.go:408-415` |
| **M625** | `Config.OnError` 注释「404 不走这个钩子」**不成立** —— 注册路径的 404 会走(`agent.go:193-195` 无 `ErrUnknownNode` 判断);应改成「**心跳的** 404 不走」 | `agent.go:68` |
| **M626** | `TrimRight` 在空校验**之后** ⇒ `MasterURL="/"` 绕过「必须给主控地址」,拿到一个空地址的 agent(根因在订正后的 §3.4,属方案瑕疵) | `agent.go:91-97` |
| **M627** | ctx 取消时 `OnError` 会收到一条包着 `context canceled` 的**噪声通知** ⇒ 每次优雅停机多一条「错误」日志 | `agent.go:193-195` / `:212-213` |
| **M628** | `OnError` 回调里的 **panic 没有 recover** ⇒ 一次 panic 掀翻 agent 主循环(文档未说明) | `agent.go:232-238` |
| **M629** | 报告 §1 把 `agent_test.go:415` 标注为「断言错误文本里**没有密钥**」,实际 415 是 `t.Logf` 行,断言在 408-414(纯标注错) | `docs/orchestration/reports/P5-1-task2-fix1-report.md` |

### 本轮**没有**新冒出来的 Critical / Important

- **Critical:0**。密钥仍只在 `Authorization` 头(`agent.go:276`),`OnError` 通道不含密钥;
  `TrimRight` 不影响密钥;测试仍全离线、无 `time.Sleep`、无三方依赖。
- **Important:0**。三条原 Important 都已实质修好;新引入的 6 条全是「文档措辞 / 断言强度 / 垃圾输入 / 停机噪声」级别,
  **没有一条会数据丢失、破坏功能或在真实场景下咬人**。

### 顺带修掉的(不算新问题)

- **M-8**(`Agent`「不是并发安全」的注释与实现矛盾)随订正后的 §3.4 **一并改掉了**:
  `agent.go:75-77` 现在写「`Run` 不是并发安全的 …… 但导出的 `Register`/`Heartbeat` 是并发安全的」。
  我核过这个说法**成立**:两者只读 `cfg`/`session`,只写 `interval`(有锁)⇒ 说法准确。
  ⚠️ 实现者的报告 §8 已声明这一条是随方案订正改的,不是自由发挥 —— 属**方案订正**范围,不算越界。

---

## 5. 实现者报告的行号核对(抽查)

| 报告引用 | 实际 | 结论 |
|---|---|---|
| `agent.go:16` `import "strings"` | 16 | ✅ |
| `agent.go:64-72` `Config.OnError` | 注释 64-69、字段 70 | ✅ |
| `agent.go:74-77` 并发注释 | 74-77 | ✅ |
| `agent.go:94-98` `TrimRight` | 裁剪在 97 | ✅ |
| `agent.go:190-196` 注册分支 `reportError` | 调用在 195 | ✅ |
| `agent.go:209-215` 心跳分支 `reportError` | 调用在 213 | ✅ |
| `agent.go:228-237` `reportError` 方法 | 228-238 | ✅ |
| `agent_test.go:349-357` 表驱动 | 349 起 | ✅ |
| `agent_test.go:354/355` 401/403 两行 | 354 / 355 | ✅ |
| `agent_test.go:393/415` 日志行 | 393 / 415 | ✅(但 415 被**标注错** ⇒ M629) |
| `agent_test.go:792-838` 尾斜杠用例 | 792 起 | ✅ |
| `agent_test.go:680/717/758/836` 日志行 | 一致 | ✅ |

⇒ **行号基本全对**,只有一处标注错(M629)。

---

## 6. Assessment

**复评结论:Approved。**

三条 finding(I-1 403 覆盖、I-2 错误通知、M-3 尾斜杠)**都真的修好了**,不是表面修补:
403 子用例实测走到了 403 分支(错误文本里带 `状态码 403`,非恒真);`OnError` 在注册/心跳失败时**逐次**通知、
心跳 404 **不**通知、且 404 用例同时断言「注册次数=2」证明分支真被走过;`TrimRight` 覆盖真实故障场景,
新用例对着**真主控**验证「主控只收到规范路径、无 301、注册成功」。
**新引入 Critical 0 / Important 0**,6 条新 Minor(M624~M629)全部是文档措辞、断言强度、垃圾输入与停机噪声级别,
**没有一条需要在下一轮动代码逻辑**(M626 的根因在方案 §3.4,建议随下一轮方案订正一并处理)。
**本轮不新增任何必须改代码的项。**
