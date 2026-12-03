# P5-2 Task 2 修复轮 1/5 报告 · 并发 TOCTOU（I-1）

- **状态**：`DONE`
- **卡片**：P5-2 Task 2 · 修复轮 1/5（需求书：`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-2-fix1-brief.md`）
- **上一轮交付**：`b476976`（Task 2 首版）
- **本轮 HEAD（修复后）**：见 §8 交回摘要
- **工作目录**：`D:\lingoox_workspace\gptrgtry\.claude\worktrees\feature+p2-imgapi-fingerprint-templates`

---

## 1. 状态

`DONE` —— I-1 按方案 §3.5（第七轮订正）改完，T52.25 补上，P52-M14 自证真红，
旧变异重跑仍真红，全仓 30 包全绿。**一条顾虑**（`-race` 跑不了）见 §7。

---

## 2. 改了哪些文件

| 文件 | 改了什么 |
|---|---|
| `internal/control/agent/agent.go` | ① `Agent` 结构体新增**独立的** `applyMu sync.Mutex`（第 101~109 行）；② `applySnapshot` 整串持 `applyMu`（第 303~331 行，`Lock`/`Unlock` 在 316~317 行）；③ `resetConfigVersion` 改持**同一把** `applyMu` 再持 `mu`（第 347~360 行）；④ **M654 例外**：改 `Agent` 结构体的文档注释那一句（第 83~87 行） |
| `internal/control/agent/agent_test.go` | 新增 **T52.25**（第 1397~1528 行，`TestAgentApplySnapshotIsSerialized`）+ **T52.25b**（第 1530~1572 行，`TestAgentApplyConfigMayReenterAgent`，见 §3.2 的说明） |
| `docs/orchestration/reports/P5-2-task2-fix1-report.md` | **新建** —— 本报告 |

⚠️ **越界自检**：`internal/control/{config.go,config_test.go,protocol.go}`、
`internal/control/master/**`、`internal/gateway/**`、`cmd/**`、`internal/pool/**`、`config/**`、
`docs/orchestration/tasks/**`、`docs/orchestration/deferred-minors.md`、
`docs/superpowers/plans/**` —— **一个都没碰**。
- **M655（注册路径的 404 不清版本）** ⇒ 按 brief **没改**（由协调方处置）。
- **M654** ⇒ 只改了 `Agent` 结构体文档注释的**那一句**，措辞风格没动。

### 2.1 `agent.go` 的完整 diff（只有这 4 处）

```diff
@@ -83,7 +83,8 @@ type Config struct {
 //
 // ⚠️ **Run 不是并发安全的** —— 一个 Agent 只由一个 goroutine 驱动(通常是 Run)。
 // ⚠️ **但导出的 Register / Heartbeat 是并发安全的** —— 它们只读配置,
-// 只写 session 与 interval(后者有锁保护)。
+// 只写 session、interval 与 configVersion(都有锁保护);applyMu 负责把
+// 「比版本 → 应用 → 记版本」这一串串行化。
 type Agent struct {
@@ -97,6 +98,15 @@ type Agent struct {
 	//
 	// ⚠️ **由 mu 保护** —— 心跳与注册可能来自不同的 goroutine。
 	configVersion uint64
+	// applyMu 把「比版本 → 应用 → 记版本」这一串**串行化**。
+	//
+	// ⚠️ **必须是独立的锁,不许复用 mu** —— `ApplyConfig` 是**调用方回调**,
+	// 回调里可能反过来调 agent(比如取 metrics)⇒ 持 `mu` 去调它会**死锁**。
+	//
+	// ⚠️ **为什么需要它** —— 「比版本」与「记版本」之间隔着一次**任意的回调**,
+	// 两步**不在同一把锁里** ⇒ 两个并发的 applySnapshot 可以**都**通过版本比较、
+	// **都**去应用 ⇒ 旧的那份可能在新的之后生效(节点退回旧配置)。
+	applyMu sync.Mutex
 }
@@ -295,10 +305,16 @@ func (a *Agent) metrics() map[string]int64 {
 // ⚠️ **只接受版本号更大的** —— 乱序到达的旧配置必须丢掉(见 control.Newer)。
 // ⚠️ **version=0 不应用** —— 那表示「主控没有配置」。
 // ⚠️ **应用失败 ⇒ 版本号不更新** ⇒ 下次心跳会再试;失败要走 OnError。
+//
+// ⚠️ **整串必须串行化(applyMu)** —— 「比版本 → 应用 → 记版本」是一个**整体**:
+// 不然两个并发调用可以**都**通过版本比较、都去应用 ⇒ **旧配置后到先赢**。
+// ⇒ **不许复用 mu** —— ApplyConfig 是调用方回调,回调里可能反过来调 agent。
 func (a *Agent) applySnapshot(s *control.ConfigSnapshot) {
 	if s == nil || s.Version == 0 {
 		return
 	}
+	a.applyMu.Lock()
+	defer a.applyMu.Unlock()
 	if !control.Newer(s.Version, a.currentConfigVersion()) {
 		return
 	}
@@ -332,7 +348,12 @@ func (a *Agent) setConfigVersion(v uint64) {
 //
 // ⚠️ **只在「主控不认识我们」时调用** —— 那意味着主控重启过,
 // 它的版本号从 1 重新开始 ⇒ 不清零的话节点会永远拒绝新版本(见方案的 D3)。
+//
+// ⚠️ **必须与 applySnapshot 同一把锁(applyMu)** —— 否则「归零」可能插在
+// 「比版本 → 应用 → 记版本」的中间 ⇒ 刚应用完的版本号被抹掉。
 func (a *Agent) resetConfigVersion() {
+	a.applyMu.Lock()
+	defer a.applyMu.Unlock()
 	a.mu.Lock()
 	defer a.mu.Unlock()
 	a.configVersion = 0
```

### 2.2 锁序（固定 `applyMu` → `mu`）

| 位置 | 持锁情况 |
|---|---|
| `applySnapshot` | 持 `applyMu` ⇒ 内部调 `currentConfigVersion()` / `setConfigVersion()`（各自短暂持 `mu`）⇒ **调 `ApplyConfig` 时绝不持 `mu`** ✓ |
| `resetConfigVersion` | 持 `applyMu` ⇒ 再持 `mu` ⇒ 顺序一致 ✓ |
| `ApplyConfig` 回调 | 此刻**没持 `mu`** ⇒ 回调里反过来调 `metrics()`（→ `currentConfigVersion()` → 持 `mu`）**不会死锁** ✓（T52.25b 钉住） |

---

## 3. T52.25

### 3.1 T52.25 · `TestAgentApplySnapshotIsSerialized`（`agent_test.go` 第 1397~1528 行）

**怎么写的**（骨架）：

1. 造一个 `Agent`，`ApplyConfig` 回调里做三件事：
   - `inside++` / 记 `maxInside`（**「当前在回调里的个数」及其最大值**）；
   - 把拿到的配置记进 `applied`（按调用顺序）；
   - **旧的那份（`Concurrency==5`）会卡在回调里**（`<-releaseOld`），
     **新的那份（`Concurrency==6`）立刻返回** ⇒ 制造「**旧的后到**」的现场。
2. goroutine A：`applySnapshot(v=5)` ⇒ 进回调后**卡住不放**。
3. **有界等待** A 确实进了回调（`select { case <-enteredOld: … case <-time.After(5s): t.Fatal }`）。
4. goroutine B：`applySnapshot(v=6)` **并发**动手。
5. ⚠️ **证明缺席**（brief §3 给的写法，逐字）：

   ```go
   select {
   case <-enteredNew:
       t.Fatal("两个 applySnapshot 同时进入了 ApplyConfig 回调 ⇒ 版本比较与应用不是原子的")
   case <-time.After(300 * time.Millisecond):
       // 第二个确实没进来 ⇒ 串行化生效
   }
   ```

6. 放行旧的那份 ⇒ 两个 goroutine 收尾（有界等待，防死锁挂死测试）。
7. **三条断言**：
   - **同一时刻在回调里的最大个数 == 1**（`maxInside != 1` ⇒ 红）；
   - `ApplyConfig` 被调 **2** 次；
   - **最后一次应用的配置是新的那份**（`applied[1] == newCfg`）**且本地版本 == 6**
     ⇒ 「旧配置不许后到先赢」。

**为什么这样写不会 flaky**：

- ⚠️ 这是「**证明缺席**」的断言 ⇒ **机器越慢越不容易误红** ——
  慢只可能让「第二个进不去」更容易成立（因为有 `applyMu` 时，第二个**根本不可能**进去，
  它在等第一把锁，而第一把锁要等旧的那份被放行才会松开）。
- ⚠️ **去掉串行化之后，第二个会立刻进去** ⇒ **必定变红**（实测见 §4）。
- ⚠️ **没用裸 `time.Sleep` 做同步** —— 全部用 `select` + `time.After` 的**有界等待**。
- ⚠️ 「证明发生」的那几个等待（旧的那份进回调、两个 goroutine 收尾）用的是**宽松**的 5s 上限
  ⇒ 机器慢只可能让它们**超时 ⇒ 报红**（宁可误红也不误绿），不会造成 flaky 的误绿。
- ⚠️ **闸门 `releaseOld` 用 `sync.Once` 放行** ⇒ `t.Fatal` 提前退出时也不会留下
  卡死的 goroutine（`defer release()`）。
- ⚠️ **实测连跑 30 次全绿**：

  ```bash
  $ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL \
      go test ./internal/control/agent/ -count=30 \
      -run "TestAgentApplySnapshotIsSerialized|TestAgentApplyConfigMayReenterAgent"
  ok  	gptrgtry/internal/control/agent	10.786s
  ```

**怎么让它变红**：见 §4 的 **P52-M14**（去掉 `applyMu` 的两行 ⇒ 立刻红）。

### 3.2 T52.25b · `TestAgentApplyConfigMayReenterAgent`（第 1530~1572 行）—— **brief 之外的补充护栏**

⚠️ **说明**：brief 只点名了 T52.25。这一条是**我加的补充**，理由是
「**不许复用 `mu`**」是这一轮修复的**根因约束**，但**只靠代码审查**没人能证明；
钉一条用例才有人能证明。

- **断言**：`ApplyConfig` 回调里**反过来调 `a.metrics()`**（⇒ 走 `currentConfigVersion()` ⇒ 持 `mu`）
  之后，**必须能返回**（有界等待 5s，超时 ⇒ `t.Fatal("… ⇒ 死锁了(applyMu 必须独立于 mu)")`）。
- **顺带断言**：回调执行时 `config_version` 还是 **0**（记版本发生在回调**之后**）。
- **怎么让它变红**：把 `applySnapshot` 的 `applyMu` **换成 `mu`**（=「复用 mu」的错误修法）
  ⇒ `currentConfigVersion()` 在非可重入的 `mu` 上**死锁** ⇒ 用例超时变红。
  **实测见 §4.2**（这条自检**不在 brief 的变异清单里**，是我额外做的）。

---

## 4. 变异自证

### 通用做法

- ⚠️ **还原不用 `git checkout --` / `git restore`** —— 用**仓库外**的 pristine 副本 `cp` 拷回去
  （目录 `C:\Users\admin\AppData\Local\Temp\p5-2-fix1-pristine\`，**不在任何 git 仓库里**）。
- 每条变异跑完都 `sha1sum` 核对还原后的 sha1 与变异前**完全一致**。
- 变异期间的临时改动**没进提交**（提交前 `git status` 只有 3 个目标文件）。

---

### 4.1 P52-M14（**brief 指定**）· `applySnapshot` 里去掉 `applyMu` 的串行化

- **文件**：`internal/control/agent/agent.go`
- **锚点**（含上下文，保证唯一）：

  ```
  \tif s == nil || s.Version == 0 {\n
  \t\treturn\n
  \t}\n
  \ta.applyMu.Lock()\n
  \tdefer a.applyMu.Unlock()\n
  ```

  ⇒ **锚点命中数 = 1**
  （⚠️ 注意：光用 `a.applyMu.Lock()\n\tdefer a.applyMu.Unlock()\n` 这两行会**命中 2 次**
  —— `resetConfigVersion` 里也有 ⇒ 必须带上上下文。）

- **改前**：

  ```go
  	if s == nil || s.Version == 0 {
  		return
  	}
  	a.applyMu.Lock()
  	defer a.applyMu.Unlock()
  	if !control.Newer(s.Version, a.currentConfigVersion()) {
  		return
  	}
  ```

- **改后**：

  ```go
  	if s == nil || s.Version == 0 {
  		return
  	}
  	if !control.Newer(s.Version, a.currentConfigVersion()) {
  		return
  	}
  ```

- ⚠️ **编译/panic 自检（brief §4 特别要求「自己确认编译通过」）**：

  ```bash
  $ go build ./...
  BUILD_OK
  $ go vet ./internal/control/agent/
  VET_OK
  ```

  （`applyMu` 字段仍被 `resetConfigVersion` 用着 ⇒ **不会**变成「未使用」的编译错误；实测确认。）

- **失败输出**：

  ```
  === RUN   TestAgentApplySnapshotIsSerialized
      agent_test.go:1493: 两个 applySnapshot 同时进入了 ApplyConfig 回调 ⇒ 版本比较与应用不是原子的
  --- FAIL: TestAgentApplySnapshotIsSerialized (0.00s)
  FAIL	gptrgtry/internal/control/agent	1.672s
  FAIL
  ```

- **红的用例**：**只有 T52.25** ⇒ 实测 `grep -cE "^--- FAIL"` = **1**（包内其它用例全绿）✅

- **还原后 sha1**：`25c07702a2d8edd63f701d826288448e4f93cec7`（与变异前一致 ✅）

---

### 4.2 补充自检（**不在 brief 清单里**）· 把 `applyMu` 换成 `mu`（=「复用 mu」的错误修法）

> 目的：证明 **T52.25b 真的有牙**（不然那条补充用例就是「恒真」）。

- **锚点**：同 P52-M14 的锚点（命中数 = 1）
- **改后**：

  ```go
  	if s == nil || s.Version == 0 {
  		return
  	}
  	a.mu.Lock()
  	defer a.mu.Unlock()
  	if !control.Newer(s.Version, a.currentConfigVersion()) {
  		return
  	}
  ```

- **失败输出**：

  ```
      agent_test.go:1481: 旧的 applySnapshot 没有进入 ApplyConfig 回调(测试本身有问题)
  --- FAIL: TestAgentApplySnapshotIsSerialized (5.00s)
      agent_test.go:1562: 回调里反过来调 agent 之后一直没返回 ⇒ 死锁了(applyMu 必须独立于 mu)
  --- FAIL: TestAgentApplyConfigMayReenterAgent (5.00s)
  ```

- **两条都红** ⇒ T52.25b 确实能抓住「复用 `mu`」的错误修法。
- **还原后 sha1**：`25c07702a2d8edd63f701d826288448e4f93cec7`（与变异前一致 ✅）

---

### 4.3 回归自检 · 上一轮的 P52-M5 / M6 / M7 在**本轮改动之后**仍然真红

> 目的：确认「加锁」没有把上一轮的变异自证搞失效（锚点会因为代码变动而漂移）。

| 变异 | 锚点命中数 | 实测红的用例 |
|---|---|---|
| **P52-M5**（去掉版本比较：把 `s == nil \|\| s.Version == 0` 守卫与 `control.Newer` 比较一起去掉，**保留 nil 守卫**） | 1 | `TestAgentIgnoresOlderConfigSnapshot`、`TestAgentIgnoresDuplicateConfigSnapshot`、`TestAgentIgnoresZeroVersionSnapshot`（与上一轮**完全一致**） |
| **P52-M6**（应用失败也更新版本号） | 1 | **只有** `TestAgentConfigApplyFailureKeepsVersion` |
| **P52-M7**（404 分支不 `resetConfigVersion()`） | 1 | **只有** `TestAgentResetsConfigVersionOn404` |

⚠️ **一个教训（写下来免得下次再踩）**：第一次跑 P52-M5 回归时，我把 **nil 守卫也一起去掉了**
（只留 `applyMu.Lock()`）⇒ `a.applySnapshot(nil)` 会**空指针 panic** ⇒
按 brief §5.1 那是「**假红**」⇒ 多红了一条 `TestAgentResetsConfigVersionOn404`，
而且真实原因根本不是那条用例的缺陷。
**改成保留 nil 守卫（只去掉 `s.Version == 0` 与 `control.Newer` 比较）之后，
红的用例集与上一轮完全一致** ⇒ 这才是**真红**。

---

## 5. 验收命令的真实输出

> ⚠️ **跑测试前一律剥掉 `OPENAI_*`** —— 否则 `go test` 会真的去 `auth.openai.com` 换 token，
> 把运营的号轮换掉。

### 5.1 `go build ./...`

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go build ./...
BUILD OK
```

### 5.2 `go vet ./...`

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go vet ./...
VET OK
```

（`go vet` 无输出 = 没有告警。）

### 5.3 `go test ./... -count=1`（全仓库）

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go test ./... -count=1
ok  	gptrgtry/cmd/control	3.579s
ok  	gptrgtry/cmd/gateway	4.634s
ok  	gptrgtry/cmd/regtest	0.643s
ok  	gptrgtry/internal/auth	0.246s
ok  	gptrgtry/internal/browserfp	0.697s
ok  	gptrgtry/internal/cliconf	0.746s
ok  	gptrgtry/internal/control	0.754s
ok  	gptrgtry/internal/control/agent	2.646s
ok  	gptrgtry/internal/control/master	2.985s
ok  	gptrgtry/internal/fingerprint	0.704s
ok  	gptrgtry/internal/gateway	0.389s
ok  	gptrgtry/internal/httpclient	0.904s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.891s
ok  	gptrgtry/internal/mailbox	2.230s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.663s
ok  	gptrgtry/internal/pool	5.394s
ok  	gptrgtry/internal/pool/authrefresh	0.307s
ok  	gptrgtry/internal/pool/errmap	0.757s
ok  	gptrgtry/internal/pool/imgquota	0.289s
ok  	gptrgtry/internal/pool/sqlite	3.435s
ok  	gptrgtry/internal/prooftoken	0.888s
ok  	gptrgtry/internal/proxy	0.218s
ok  	gptrgtry/internal/register	0.352s
ok  	gptrgtry/internal/sentinel	0.317s
ok  	gptrgtry/internal/so	0.590s
ok  	gptrgtry/internal/token	1.610s
ok  	gptrgtry/internal/totp	0.471s
ok  	gptrgtry/internal/turnstile	0.853s
ok  	gptrgtry/internal/usage	1.557s
ok  	gptrgtry/internal/util	0.649s
```

- **有测试的包（`ok` 行）：30 个** —— **FAIL 数 = 0**。
- **没有测试文件的包：2 个**（`internal/httpclient/bogdanfinn`、`internal/mailbox/mailclient`）。
- **包总数：32**（30 个有测试 + 2 个无测试）。

### 5.4 格式检查（看**索引**，`core.autocrlf=true`）

```bash
$ git show :internal/control/agent/agent.go | gofmt -d
$ git show :internal/control/agent/agent_test.go | gofmt -d
（两个都**没有任何输出** ⇒ 干净）
```

---

## 6. 提交前的边界自检

| 检查项 | 结果 |
|---|---|
| 改动文件是否**只**在允许清单里 | ✅ 只有 `internal/control/agent/agent.go`、`internal/control/agent/agent_test.go`、`docs/orchestration/reports/P5-2-task2-fix1-report.md` |
| `internal/control/{config.go,config_test.go,protocol.go}` 有没有被动过 | ✅ **没动** |
| `internal/control/master/**`、`internal/gateway/**`、`cmd/**`、`internal/pool/**`、`config/**`、`docs/orchestration/tasks/**`、`docs/orchestration/deferred-minors.md`、`docs/superpowers/plans/**` | ✅ **一个都没碰** |
| **M655**（注册路径的 404 不清版本） | ✅ **没改**（按 brief 留给协调方） |
| **M654**（`Agent` 文档注释过时） | ✅ **只改了那一句**（第 83~87 行），措辞风格没动 |
| 有没有顺手重构 | ✅ **没有** —— 实现严格照抄方案 §3.5（第七轮订正） |
| `applyMu` 是不是**独立**的锁（没复用 `mu`） | ✅ 独立的 `sync.Mutex`；T52.25b 钉住 |
| 锁序是不是 `applyMu` → `mu` | ✅ `applySnapshot` / `resetConfigVersion` 都是这个顺序 |
| `ApplyConfig` 被调用时有没有持 `mu` | ✅ **没有**（只持 `applyMu`） |
| 测试里有没有裸 `time.Sleep` | ✅ **没有** —— 全部 `select` + `time.After` 的有界等待 |
| 测试是不是全离线 | ✅ T52.25 / T52.25b **不发任何 HTTP 请求**（直接调 `applySnapshot`） |
| 有没有引第三方依赖 | ✅ 只用标准库 |
| 凭据卫生 | ✅ 测试里只用占位值 `test-control-secret`；新代码不产生任何错误文本 |
| 变异自证的临时改动有没有进提交 | ✅ 提交前 `git status` 只有 3 个目标文件 |

---

## 7. 顾虑

1. ⚠️ **仍然跑不了 `-race`**：本机没有 gcc（`cgo: C compiler "gcc" not found`），
   `CGO_ENABLED=0` 又报 `-race requires cgo`。
   ⇒ **并发正确性只由「代码审查 + T52.25 + T52.25b」保证，没有 race 检测器背书**。
   T52.25 覆盖的是「同一时刻只有一个在回调里」与「新版本必须赢」；
   ⚠️ **但它不覆盖「`configVersion` 这个变量本身的并发读写」**（那个由 `mu` 保护，
   与本轮的 `applyMu` 无关）⇒ **建议在有 gcc 的机器上补跑一次**
   `go test -race ./internal/control/...`。

2. ⚠️ **T52.25b 是 brief 之外的补充用例**（brief 只点名 T52.25）。
   我加它的理由是「不许复用 `mu`」这条根因约束**只有代码审查、没有护栏**。
   ⚠️ 如果评审认为超范围，**删掉它不影响实现**（实现本身完全按 brief）。

3. ⚠️ **`resetConfigVersion` 现在会阻塞在 `applyMu` 上** ⇒
   如果 `ApplyConfig` 回调**长时间阻塞**（比如回调里做了同步的磁盘写），
   404 分支的「归零」会等它。
   ⚠️ 这是**刻意的**：不归零就会让「刚应用完的版本号被抹掉」。
   回调阻塞时间由**调用方**负责（`Config.OnError` 的注释里已经写了「回调必须快速返回」，
   `ApplyConfig` 的注释里也写了「返回错误 ⇒ 这次没生效」）。

4. ⚠️ **P52-M5 回归自证的一个坑已记录在 §4.3**：去掉 nil 守卫会造成**空指针 panic（假红）**
   ⇒ 写这类变异时**必须自己确认编译通过、且没有 panic**。

5. ⚠️ **卡片状态我没有改**（按协调方要求）—— `docs/orchestration/tasks/P5-2.md` 未被我碰。

---

## 8. 交回摘要

- **状态**：`DONE`
- **commit id**：本报告与实现**在同一个 commit 里**（提交信息首行
  `fix(agent): 把「比版本 → 应用 → 记版本」串行化(独立 applyMu),补并发用例`；
  **哈希见交回摘要** —— 报告写在 commit 之前，哈希会随 amend 变）
- **测试摘要**：**30 个包全绿 / FAIL 数 = 0**（另有 2 个包无测试文件；包总数 32）；
  T52.25 连跑 30 次全绿
- **顾虑**：见 §7（5 条，全部是「环境 / 范围 / 语义」层面，**没有功能缺陷**）
