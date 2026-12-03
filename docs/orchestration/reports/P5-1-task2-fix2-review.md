# P5-1 Task 2 · 修复轮 2/5 复评(scoped re-review,只看这一小段 delta)

> 评审对象:提交 `51409e0`(BASE `69ed325`),只看
> `.superpowers/sdd/2026-12-03-p5-1-node-registration-health/review-fix2-code-only.diff`
> (`git diff 69ed325..51409e0 -- internal/control/agent/`)。
> 上一轮复评:`docs/orchestration/reports/P5-1-task2-fix1-review.md`(commit `69ed325`,结论 **Approved**,
> 提了 6 条新 Minor M624~M629)。本轮只复评 **M625** 与 **M626** 两条 + 一条新测试。
> **没有修改任何代码。**

---

## 0. 结论(先落盘)

| 项 | 结论 |
|---|---|
| **复评结论** | **Approved** |
| **问 1 · M625 的注释改法对不对** | **对** —— 「心跳的 404 不走钩子、注册路径的 404 仍通知」在**代码事实上成立**(我逐条核了 `Run` 的两条分支) |
| **问 2 · M626 的改法对不对 / 有没有改坏别的** | **对,零回退** —— `""` 仍报「必须给主控地址」;正常地址不被误伤;**没有任何原来能用的地址现在不能用**(唯一变化的是「纯斜杠地址」从「造出坏 agent」变成「构造期报错」) |
| **问 3 · 新测试有没有牙 / P51-M15 真红** | **有牙,非恒真** —— 变异形态是**纯语句换序** ⇒ 编译通过;变异后 `New("/")` 返回 `err == nil` ⇒ 红在**断言**「`MasterURL=/ 应当构造失败,却成功了`」,**不是编译失败/panic** |
| 新引入 Critical | **0** |
| 新引入 Important | **0** |
| 新引入 Minor | **1** 条值得记(M630,见 §5) |

**我做的核验**(没有重跑整包、没有重跑变异):
- 聚焦跑了三条相关用例:
  `env -u OPENAI_* go test ./internal/control/agent/... -count=1 -run 'TestAgentNewRejectsSlashOnlyMasterURL|TestAgentNewTrimsTrailingSlash|TestAgentNewDefaults' -v` ⇒ **全绿**;
- **独立核了「方案 §3.4 与 `agent.go` 逐字一致」**:把方案里第 4 个 ```go 代码块抽出来 sha1 = `429144a7826f968b681acac03cf6486b54cc299b`,
  与 `agent.go`(HEAD blob / 索引 / 工作区)**三者完全相同** ⇒ 「先订正方案、再修代码」这条规矩**落实到位**;
- 逐行核了 `New` 与 `Run` 的现状(见下面的行号)。

---

## 1. 问 1 · M625 的注释改法 —— ✅ **对**(代码事实上成立)

新注释(`agent.go:69-72`,字段在 `agent.go:73`):

> ⚠️ **心跳的 404 不走这个钩子** —— 「主控不认识我 ⇒ 重新注册」是正常流程,不是错误。
> ⚠️ **注册路径的 404 仍会通知** —— 主控的注册端点正常只回 200/400/401/403;
> 真回 404 说明「主控不认识这个节点名」,那是**要人介入**的部署事故,不该被静默。

**我核了 `Run` 的两条分支(现状行号)**:

| 分支 | 代码 | 404 会不会通知 |
|---|---|---|
| 注册分支 | `agent.go:197` `err := a.Register(ctx)` ⇒ `agent.go:198` `if err != nil {` ⇒ `agent.go:201` `a.reportError(err)` —— **中间没有 `ErrUnknownNode` 判断** | **会通知** ✅ 与注释一致 |
| 心跳分支 | `agent.go:211` `err := a.Heartbeat(ctx)` ⇒ `agent.go:212` `if errors.Is(err, ErrUnknownNode) {` ⇒ `agent.go:215` `continue`(跳过 `reportError`) | **不通知** ✅ 与注释一致 |

⇒ **两句都在代码事实上成立**,措辞也准确(把上一轮 M625 指出的「无条件表述」收窄成了「心跳的」,并补上了注册路径的例外)。

**旁证**:`master/server.go` 的 `handleRegister` 只回 200/400/401/403/405(agent 永远发 POST ⇒ 405 不可达),
所以「真回 404」确实是异常 ⇒ 通知它是对的;而且**正因为注册路径的 404 会通知**,
「主控挂在子路径上 / 地址配错」这类事故才是**可诊断的**(否则又是静默失败)。

**判定:改法正确,零行为变化,注释与代码一致。**

---

## 2. 问 2 · M626 的改法 —— ✅ **对,零回退**

现状(`agent.go:93-106`):

```go
func New(cfg Config) (*Agent, error) {
	// ⚠️ **先裁尾斜杠,再判空** —— 反过来会留一道缝:...
	// ⚠️ **裁掉尾斜杠** —— 否则拼出来的是 `//control/v1/nodes/register`,...
	cfg.MasterURL = strings.TrimRight(cfg.MasterURL, "/")   // agent.go:100
	if cfg.MasterURL == "" {                                // agent.go:101
		return nil, errors.New("agent: 必须给主控地址")       // agent.go:102
	}
	if cfg.Secret == "" {                                   // agent.go:104
		return nil, errors.New("agent: 必须给注册密钥")
	}
```

**逐个输入核对(行为表)**:

| 输入 `MasterURL` | 上一轮(判空→裁剪) | 本轮(裁剪→判空) | 是否有回退 |
|---|---|---|---|
| `""` | 构造失败「必须给主控地址」 | **同样**构造失败「必须给主控地址」 | ✅ 无变化 |
| `"http://host:9000"` | 原样 | **原样**(裁剪不动它) | ✅ 无变化 |
| `"http://host:9000/"` | → `http://host:9000` | **同样** | ✅ 无变化 |
| `"http://host:9000//"` | → `http://host:9000` | **同样** | ✅ 无变化 |
| `"/"` | 过了判空 ⇒ 裁成 `""` ⇒ **造出空地址的坏 agent** | **构造期报错**「必须给主控地址」 | ✅ **变好**(坏 agent → 早失败) |
| `"//"` / `"///"` | 同上(空地址坏 agent) | **构造期报错** | ✅ **变好** |

⇒ **没有任何「原来能用、现在不能用」的地址**:
唯一行为变化的输入类是「只由斜杠组成的字符串」,而这类地址**本来就不能用**
(裁完必然是空 ⇒ 请求必然失败),所以这是把「造出一个没有主控的 agent」改成「构造期就报错」——
**早失败,零回退**。

**副作用核查**:
- `Secret` 校验挪到了主控地址校验**之后**(顺序未变,仍是先地址后密钥)⇒ `MasterURL=""` 时仍优先报「必须给主控地址」;
- `cfg` 是**值拷贝**(`New(cfg Config)`)⇒ 裁剪只改副本,调用方的 `Config` 不被改写(既有行为,未变);
- 没碰 `strings` 之外的依赖、没碰 `post`/`Run`/协议字段 ⇒ **无越界**。

**判定:改法正确。**

---

## 3. 问 3 · 新测试有没有牙 —— ✅ **有牙,非恒真**

新测试 `agent_test.go:844-858` `TestAgentNewRejectsSlashOnlyMasterURL`:
对 `"/"`、`"//"`、`"///"` 三种输入断言三件事:
① `New` **必须失败**;② 错误文本要提到「主控地址」;③ 错误文本不含 `test-control-secret`。

**是不是恒真?** —— 不是,三条断言都**可能失败**:
- ①在旧实现(判空→裁剪)下:`"/"` 非空 ⇒ 过了校验 ⇒ 裁成 `""` ⇒ **`New` 返回 `err == nil`** ⇒
  `t.Fatalf("MasterURL=%q 应当构造失败,却成功了")` **立刻红**;
- ②在「报错但报的是别的错」时红(比如把错误文案改成「必须给主控 URL」这种不含「主控地址」的措辞);
- ③在错误文本里回显了密钥时红。

**变异 P51-M15 的形态独立复核**:
「把判空挪回 `TrimRight` **之前**」是**纯语句换序** ⇒
①不引入新标识符、不改导入 ⇒ **编译通过**(`strings` 仍被使用)⇒ 不是编译失败;
②不会 panic(只是判空顺序变了);
③变异后 `New("/")` 成功 ⇒ 测试在**第 ① 条断言**上红,消息正是「`MasterURL=/ 应当构造失败,却成功了`」
⇒ **真红、且红在指定用例上**,与协调方的描述一致。**锚点唯一性**:换序后的目标代码块唯一,注释里虽然也提到
「先裁斜杠,再判空」,但那是注释不是代码 ⇒ 锚在代码上不会命中两处(与卡片 §6.2「短片段会命中注释里的同一段话」
的告诫一致,本轮锚点选在代码上是对的)。

⚠️ 我**没有重跑这条变异**(评审不改代码);以上是**代码构造性推理 + 聚焦实跑**得出的判定。

**聚焦实跑结果**:
```
--- PASS: TestAgentNewDefaults (0.00s)
--- PASS: TestAgentNewTrimsTrailingSlash (0.00s)      ← 尾斜杠仍然注册成功(没被本轮改坏)
--- PASS: TestAgentNewRejectsSlashOnlyMasterURL (0.00s)
```

**判定:测试有牙,变异形态正确。**

---

## 4. 有没有引入新的 Critical / Important —— **没有(0 / 0)**

逐条自查:
- **凭据卫生**:新错误文本是固定串「agent: 必须给主控地址」,**不含密钥**;`OnError` 通道不受本轮影响;
  测试里的 `test-control-secret` 仍是占位值。✅
- **离线**:`TestAgentNewRejectsSlashOnlyMasterURL` **不发任何请求**(纯构造期校验)⇒ 不触网、不需要 `httptest` ✅;
  `TestAgentNewTrimsTrailingSlash` 仍对着本地 `httptest` 真主控 ✅。
- **无 `time.Sleep`、无三方依赖** ✅(本轮没动这两处)。
- **改动范围**:代码只动 `internal/control/agent/agent.go` 与 `agent_test.go` ✅
  (diff 包里的 `deferred-minors.md` / 卡片 / 方案是协调方的记账改动,不在我的评审范围)。
- **节点目录 / 租约 TTL** 的约束:本轮完全没碰 registry/master 侧 ✅。
- **注释与文档中文、说「为什么」**:两处新注释都解释了「为什么」(为什么先裁后判、为什么注册路径的 404 该通知)✅。

⇒ **新 Critical 0 / 新 Important 0**。

---

## 5. 新引入的 Minor(建议编号起点:**M630**)

> 协调方已把 M616~M629 记入 `docs/orchestration/deferred-minors.md` ⇒ 本轮新编号从 **M630** 起。

| 编号 | 一句话 | 位置 |
|---|---|---|
| **M630** | `New` 只挡了「**纯斜杠**」这一类畸形主控地址;**其它畸形地址照样放行**并造出坏 agent:`"10.0.0.1:9000"`(缺 scheme)、`"//host:9000"`(scheme 相对)、`"http://"`(裁完成 `http:`)⇒ 之后每 30s 报一次「unsupported protocol scheme / no Host in request URL」。⚠️ 这**不是本轮引入的回退**(上一轮也这样),但既然本轮已经把「构造期校验」这件事做了,**顺手把校验做完整**更划算:`url.Parse` + 要求 `scheme ∈ {http,https}` 且 `host != ""`。**不影响本轮结论** ⇒ 列为 Minor,建议后续一轮处理 | `agent.go:93-103` |

**顺手一提(不占编号,不值得记进 deferred)**:新测试里那句注释「这里压根没给密钥,断言一下更稳」
与代码不符 —— 代码里其实**给了** `Secret: testSecret`(断言本身没错,只是注释措辞不准)。

---

## 6. Assessment

**复评结论:Approved。**

M625 的注释改法**在代码事实上成立**(`Run` 的注册分支 `agent.go:197-201` 无 `ErrUnknownNode` 判断 ⇒ 404 会通知;
心跳分支 `agent.go:212-215` 先命中 `errors.Is` 并 `continue` ⇒ 404 不通知);
M626 的改法**零回退**(`""` 仍报「必须给主控地址」、正常地址不被误伤、唯一行为变化的「纯斜杠地址」
从「造出坏 agent」变成「构造期报错」);新测试**有牙**,P51-M15 的变异形态是纯语句换序 ⇒ 编译通过、
红在**断言**而非编译失败/panic。**新引入 Critical 0 / Important 0**,仅 1 条建议记入 deferred 的 Minor(M630)。
「先订正方案、再修代码」的规矩本轮**落实到位** —— 我独立核过:方案 §3.4 的代码块 sha1 与 `agent.go`
(HEAD/索引/工作区)**三者逐字一致**。
