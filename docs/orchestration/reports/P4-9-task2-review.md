# P4-9 · Task 2 评审 —— `cmd/gateway/main.go`（把 worker 挂进 `serve`）

- **评审对象**：diff 包 `review-66c78b1..4eb6a03`（`f542229` 代码 + `4eb6a03` 报告）
- **评审范围**：`cmd/gateway/main.go`（四处改动）、`cmd/gateway/main_test.go`（3 处调用点）、`cmd/gateway/worker_test.go`（加 T49.12）
- **评审者**：本轮独立评审（未采信实现者报告的结论，全部重跑）
- **判合规的基准**：**订正后**的方案（第五轮 + 第六轮）—— 尤其 §3.2.3 用的是**实际交付的那一段**（含 drain 的说明文字）

---

## 〇、两个结论

| 维度 | 结论 |
|---|---|
| **规格合规** | **✅ 合规**（逐条核对 §3.2 四处 + §3.2.1 常量归属 + T49.12 三条断言 + P49-M10 + 不许改清单，零违规） |
| **代码质量** | **Approved**（零 Critical；**一条 Important**（新引入的「测试可能打到真上游」耦合，**非规格违规**）+ **9 条 Minor**） |

**Critical：0 条。Important：1 条（I-1）。Minor：9 条。**

> ⚠️ **I-1 不是「实现写错了」** —— 它是 Task 2 把 `runServe` 接上 worker 之后**新引入**的一处耦合：
> `main_test.go` 的 T48.17 调 `runServe` 时**没有**替换 `workerDepsFactory` ⇒ 网关一起来，续期/额度两个 worker
> 就自动开跑、扫的是真账号库。**当前之所以仍然离线，纯粹是因为那条用例的账号库是空的** ⇒ 一次「顺手往里插个号」
> 的改动就会让测试真的去 `auth.openai.com` / `chatgpt.com` 发请求（正是记忆里「测试不许继承 `OPENAI_*` 环境变量」
> 那条事故的同款：真去轮换运营号的 token）。修法 3 行 ⇒ 建议在本卡或紧随其后的一卡里补上。

---

## 一、规格合规逐条核对

### 1.1 §3.2.1 —— 两个默认值常量：**`main.go` 里一个都没再声明** ✔

```
main.go:266   fs.DurationVar(&o.workerTimeout, "worker-timeout", defaultWorkerTimeout, …)   ← 只读
main.go:274   fs.DurationVar(&o.workerDrain,   "worker-drain",   defaultWorkerDrain,   …)   ← 只读
worker.go:41  defaultWorkerTimeout = 10 * time.Minute     ← 唯一声明
worker.go:47  defaultWorkerDrain   = 30 * time.Second    ← 唯一声明
```

`main.go` 里**没有** `const`/`var` 形式的重复声明 ⇒ 不会撞「重复声明」⇒ 编译通过（`go build ./...` rc=0 已复跑）。

### 1.2 §3.2.2 —— `options` 的八个字段：**逐字一致** ✔

程序化核过：§3.2.2 代码块的 9 行（含注释行）在 `main.go` 里**逐行命中**，位置也在「`---- import ----`」那一组之后。

### 1.3 §3.2.3 —— `registerFlags` 的八个开关：**逐字一致**（含第六轮订正后的 drain 说明）✔

程序化核过：§3.2.3 代码块的 **17 行全部逐行命中** `main.go`（含那 8 行 ⚠️ 注释）。

> ✅ **Task 1 评审 Important-1 的处置已落地** —— `main.go:274-275` 的 usage 文字里白纸黑字写着：
> 「停机时最多等后台 worker 收尾多久;**必须 >= 一轮续期的最长时间**(否则在飞的那一轮被截断,已轮换的 token 落不了库,号会被判死)」
> ⇒ **「必须 ≥ 一轮续期的最长时间」这句话确实写清楚了**（不只在注释里，**flag 的 usage 里也有** ⇒ `-help` 打得出来 ⇒ 运维看得见）。

### 1.4 §3.2.4 —— `buildServer` 的签名与 12 处 return ✔

| 项 | 期望 | 实测 |
|---|---|---|
| 签名 | `(http.Handler, pool.Store, func(), error)` | `main.go:466` **一致** ✔ |
| 错误 return（四返回值） | **11** | `grep -c "return nil, nil, nil, "` = **11** ✔ |
| 旧写法残留 | **0** | `grep -c "return nil, nil, err"` = **0** ✔ |
| 成功 return | `return gw, poolStore, closeAll, nil` | **命中 1 次** ✔ |
| 账号库那一段 | §3.2.3 给的那 7 行 | **逐行命中** ✔ |

> ⚠️ **第六轮订正的那条检查是对的**（方案原来的 `grep -c "return nil, nil, "` 改后仍是 11 ⇒ 是子串误判）。
> 本评审用的是订正后的判据（11 + 0），**不是**旧判据。

### 1.5 §3.2.4 —— `runServe` 的接线与 defer 顺序：**逐字一致** ✔

程序化核过：§3.2.4 `runServe` 代码块的 **51 行全部逐行命中** `main.go`。

- `defer closeAll()` 注册在 `main.go:409`；`defer workers.Stop()` 注册在 `main.go:428` ⇒ **后注册 ⇒ 先执行 ⇒ worker 先停、库后关（L11）** ✔
- worker 起在 `buildServer` 之后、`net.Listen`/`srv.Serve` 之前（L10）✔
- 起 worker 失败 ⇒ `return err` ⇒ 进程起不来（L4 fail-fast）✔

### 1.6 T49.12 —— 三条断言**都在**，且**断言非恒真**（逐条用变异实证）✔

用例：`cmd/gateway/worker_test.go:805 TestGatewayWiresBackgroundWorkers`（两个子测试）。

| 断言 | 实现位置 | **非恒真实证**（我在仓库外副本上做的） |
|---|---|---|
| ① `buildServer` 交出的库**非 nil** + 另一个连接读得到 | `worker_test.go:811-849` | **P49-M10**（`return gw, poolStore, …` ⇒ `return gw, nil, …`）⇒ 红：`worker_test.go:817 buildServer 没有交出账号库` ✔ |
| ② 假的 `workerDepsFactory` 拿到**非 nil 的库** + **轮次计数在涨** | `worker_test.go:887-901` | **探针 M-a**：把 `worker.go` 的 `refresh.Sweep` 换成空函数（`_ = refresh.Sweep`）⇒ 红：`worker_test.go:900 超时(5s):轮次计数涨到 2` ✔ |
| ③ 停机后**计数不再涨** + **库才关**（在飞的那一轮还在时库必须还开着） | `worker_test.go:903-940` | **探针 M-b**：把 `defer workers.Stop()` 挪到 `defer closeAll()` **之前**（⇒ LIFO 反了 ⇒ 库先关）⇒ 红：`worker_test.go:913 库在 worker 停之前就关了(停机必须先停 worker、再关库)` ✔<br>**探针 M-c**：删掉 `defer workers.Stop()`（加 `_ = workers` 以免编译失败）⇒ 同一条红 ✔ |

> ✅ **探针 M-b 特别值得记一笔**：卡片 §6.3 说「停机时先关库再停 worker」这条变异「故意不设」，理由是
> 「本仓的存储层不暴露这种观测点」⇒ **但 T49.12 用 `ListAccounts` 的错误文本把观测点做出来了** ⇒
> **这条变异现在是被覆盖的**（虽然变异表里没有它）。

### 1.7 P49-M10 —— 实现与 §6.1 的改法**自洽** ✔（独立复现）

我在**仓库外副本**（`D:/tmp/p49-review`，tar 拷贝、不含 `.git`、**用完即删**、**没用 `git checkout --`**）上做的：

| 项 | §6.1 的要求 | 实测 |
|---|---|---|
| 锚点 | `return gw, poolStore, closeAll, nil` | 在 `main.go` 里**命中数 = 1** ✔ |
| 改法 | ⇒ `return gw, nil, closeAll, nil` | **不会留下未使用变量**（`poolStore` 在 `closers = append(closers, poolStore.Close)` 处仍被用）⇒ **不是编译失败** ✔ |
| 变异后 `go build ./...` | rc=0 | **rc=0** ✔ |
| 变异后 `go vet ./...` | rc=0 | **rc=0** ✔ |
| 变异后 `go test ./cmd/gateway/ -count=1` | rc=1、红在 T49.12、无 panic | **rc=1**；红在 `TestGatewayWiresBackgroundWorkers`（两个子测试）+ **连带** `TestRunServeShutsDownGracefully`；**无 panic、无编译失败** ✔ |

⇒ **P49-M10 是真红**；连带红 T48.17 是「网关彻底起不来」的必然结果 ⇒ **连带红、不是假红**（卡片 §十 第六轮已记录 ✔）。

### 1.8 不许改清单 —— **零越界** ✔

| 项 | 结果 |
|---|---|
| `cmd/gateway/worker.go`（Task 1 交付物） | **一个字节都没动**；且我程序化抽取 §3.1 代码块与交付文件做**行级全文 diff ⇒ IDENTICAL**（含注释）✔ |
| `internal/**` | 未出现在 diff 里 ✔ |
| `go.mod` / `go.sum` | 未出现 ✔ |
| `config/gateway.example.conf` | 未出现 ✔ |
| `cmd/regtest/**` | 未出现 ✔ |
| `docs/**` | 只新增了 `docs/orchestration/reports/P4-9-task2-report.md`（实现者报告，本仓惯例）✔；**卡片 `docs/orchestration/tasks/P4-9.md` 未被改**（状态仍由协调方管）✔ |
| `cmd/gateway/main_test.go` | **只改了 3 处 `buildServer` 调用点**，各加一个 `_`；diff 里**只有这 3 行** ✔ |
| `cmd/gateway/worker_test.go` | **只加了 T49.12**（+ 它要的三个测试替身：`wireRefresher` / `wireCapture` / `storeClosed` / `seedNeedRefreshAccount`）；T49.1~T49.11 所在的 661 行**一字未动**（diff 的 hunk 头是 `@@ -654,10 +654,292 @@`，前 10 行是上下文）✔ |
| 交付范围 | `git show --name-only f542229` = **恰好那三个文件** ✔ |

> ✅ **diff 包本身可信**：我把 diff 包里 `cmd/gateway/**` 的**增删行**与 `git diff 66c78b1 4eb6a03 -- cmd/gateway/` 的增删行做程序化比对 ⇒ **366 行 vs 366 行，逐行完全一致**（差异只在 hunk 的上下文行数：diff 包用了更大的 context）。

### 1.9 凭据纪律 / 测试离线 / 错误文本 ✔

- 新增代码里的凭据**全是占位符**：`ops@example.invalid` / `placeholder-access-token` / `placeholder-refresh-token` / `placeholder-device-seed` / `placeholder-device-1`；错误文案 `占位续期失败` / `占位额度探测失败` ⇒ **无真实邮箱/token/代理口令** ✔
- T49.12 的续期器与额度探针**都是注入的假实现** ⇒ 不碰 `auth.openai.com` / `chatgpt.com` ✔
- 错误文本不回显凭据：worker 日志只打计数与失败分类（`failureKind`）—— 那是 Task 1 的事，本轮**没动**；T49.12 自己 `t.Fatalf("退出出错: %v;stderr: %s", …)` 打的是网关 stderr，里面只有计数与短分类 ✔
- 注释与文档中文、标识符英文 ✔

### 1.10 全局硬约束 ✔

- 索引版 gofmt：**三个文件全部为空**（`git show :cmd/gateway/main.go | gofmt -d` 等）✔
- `go build ./...` rc=0 / `go vet ./...` rc=0 / `go test ./... -count=1` **26 个包全绿**（我复跑过；另有 2 个包无测试文件）✔
- 跑测试前**剥掉了 `OPENAI_*`**（`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID`）✔

---

## 二、代码质量（独立于规格）

### 2.1 停机顺序：**真的**是「先停 worker、再关库」 ✔

`runServe` 的 defer 注册顺序（LIFO 执行）：

```
注册顺序：  defer closeAll()      (main.go:409)
            defer workers.Stop()  (main.go:428)   ← 后注册
            defer stop()          (main.go:443)
            defer cancel()        (main.go:455)
执行顺序：  cancel() → stop() → workers.Stop() → closeAll()
```

⇒ **`workers.Stop()` 确实先于 `closeAll()` 执行** ✔（探针 M-b 已实证：把两者对调 ⇒ T49.12 立刻红）。

### 2.2 `runServe` 的错误路径**不会漏停 worker** ✔

| 返回点 | worker 会被停吗 |
|---|---|
| `buildServer` 失败（`main.go:406`） | worker 还没起（`startWorkers` 在其后）⇒ 无需停 ✔ |
| `startWorkers` 失败（`main.go:424`） | `startWorkers` 在**建 goroutine 之前**就校验依赖并返回 ⇒ **没有半起起来的 worker**；且 `defer workers.Stop()` **还没注册**（在 `if err != nil { return err }` 之后）⇒ 不会 `nil.Stop()`（就算调了，`workerGroup.Stop` 里有 `if g == nil { return }` 兜底）✔ |
| `net.Listen` 失败（`main.go:437`） | `defer workers.Stop()` 已注册 ⇒ 会停 ✔ |
| `srv.Serve` 返回错误（`main.go:449`） | 同上 ✔ |
| 收到退出信号（`main.go:453`） | 同上 ✔ |

### 2.3 L2/L3（本卡最重要的决策）**没有被 Task 2 破坏** ✔

- Task 2 **没有**另起任何取消逻辑：`runServe` 里唯一的 `context.WithCancel`/`WithTimeout` 是 `shutCtx`（`main.go:454`，`context.Background()` 派生 ⇒ 与 worker 的 ctx 无关）✔
- `signal.NotifyContext(ctx, …)`（`main.go:442`）是**派生** ctx ⇒ 取消它**不会**取消外层 ctx ⇒ 更不会取消 worker 的 op ctx ✔
- worker 的 op ctx 仍是 `context.WithoutCancel(ctx)`（`worker.go:195`）⇒ **停机 cancel 不打断在飞的那一轮**这条性质**原封不动** ✔
- `closeAll()` 在 `workers.Stop()` **之后**执行 ⇒ 在飞的那一轮不会写到已关的库上 ✔

### 2.4 `workerDepsFactory` 这个测试缝隙：**当前安全** ✔

- 全仓 `t.Parallel()` **零处**（`grep -rc "t.Parallel()" cmd/gateway/*.go` 全是 0）⇒ 顶层用例**顺序执行** ⇒ 全局变量替换不会与别的用例交叉 ✔
- T49.12 用 `t.Cleanup` 还原（`worker_test.go:885`）⇒ **用例失败也会还原** ✔
- 用例结束前已等 `runServe` 返回 ⇒ worker goroutine 全部收尾 ⇒ 不会留下拿着假依赖的野 goroutine ✔

（但见 **I-1**：这个缝隙的**默认值是「真上游」**，而 T48.17 没有关掉它。）

### 2.5 T49.12 的**稳定性**：实测不抖 ✔

| 跑法 | 结果 |
|---|---|
| `go test ./cmd/gateway/ -count=1` | **ok**（3.9s） |
| `go test ./cmd/gateway/ -count=10`（**整个包**） | **ok**（55.9s）⇒ **10 轮全绿** |
| `go test ./cmd/gateway/ -count=10 -run TestGatewayWiresBackgroundWorkers` | **ok**（17.5s） |
| `go test ./... -count=1`（26 个包） | **全绿** |

时序上没有竞态窗口：卡住那一轮由 `ref.SetBlock(true)` + `waitFor(ref.Blocked() >= 1)` **确定性**造出（不是靠 sleep 撞）；「库还没关」的 1 秒窗口落在 drain(30s) 之内 ⇒ **必然**能观测到；所有等待都有上界（L12 合规）。

---

## 三、逐条发现

### I-1（Important）—— `runServe` 无条件用**真**的 `workerDepsFactory`；T48.17 没关它 ⇒ **将来一次「插个号」的改动就会让测试打到真上游**

- **文件:行**：`cmd/gateway/main.go:423`（`}, workerDepsFactory(poolStore), logger)`）+ `cmd/gateway/main_test.go:705`（T48.17 的 `runServe` 调用）
- **问题**：`workerDepsFactory` 的默认值是 `defaultWorkerDeps`（`worker.go:137`）⇒ **真的** `authrefresh.NewRefresher()` / `imgquota.NewProber()`。
  Task 2 把 `runServe` 接上 worker 之后，**网关一起来，续期/额度两个 worker 就自动开跑**（`runWorker` 的第一轮是**立刻**跑的，不等 interval）⇒ 扫的是**真账号库**。
  `main_test.go` 的 `TestRunServeShutsDownGracefully`（T48.17）调了 `runServe`，但**只**装了 `useFakeClient(t)`（换的是 `clientFactory`，**不是** `workerDepsFactory`）⇒ worker 那两路用的是**真依赖**。
  **当前之所以仍然离线，纯粹是因为那条用例的账号库是空的**（`newTestStores(t)` 之后一个号都没插）⇒ 一旦有人往那条用例的库里插一个 `need_refresh` 或 `fresh` 的号，测试就会**真的**去 `auth.openai.com` / `chatgpt.com` 发请求 —— 而续期是**轮换操作** ⇒ 那是记忆里「`go test` 真去 auth.openai.com 换 token、把运营的号轮换掉」那条事故的**同款**。
- **为什么是问题**：全局硬约束写死了「**测试全部离线**，任何测试都不允许访问 `chatgpt.com` 或其它真实域名」。这条约束现在靠「**用例里的库恰好是空的**」这种**隐式前提**维持着 —— 隐式前提最容易被下一个人无意破坏，而破坏的后果是**不可逆的号损失**。
  对照：`clientFactory` 这个同类缝隙，本仓的惯例是**每个会起网关的用例显式装假**（T48.17 就装了 `useFakeClient(t)`）—— 新增的 `workerDepsFactory` 缝隙**没有**对应的「默认兜底」。
- **建议怎么改**（任选其一，都在测试侧，**不碰生产代码**）：
  1. 在 `cmd/gateway` 加一个 `TestMain`，把 `workerDepsFactory` **默认**换成一个「永不请求上游」的假工厂（`store` 照传、refresher/prober 换成恒失败），需要真上游行为的用例再自己换回去；**或**
  2. 至少给 `main_test.go:705` 那条用例补上与 `useFakeClient(t)` 同款的 `t.Cleanup` 假工厂；**或**
  3. 在 `cmd/gateway` 的测试文件里加一条**守卫用例**：断言「测试期间 `workerDepsFactory` 的默认实现不会发网络请求」—— 例如给 `authrefresh.Refresher` / `imgquota.Prober` 的 `BaseURL` 一个不可路由的地址，任何一次真请求都会立刻炸出来。
- **是否阻塞**：**不阻塞**（不是规格违规，当前也没有任何测试会打到真上游）⇒ 建议作为**紧随其后的一卡**（或本卡的下一个补丁）处理。

### Minor（9 条）

| # | 文件:行 | 问题 | 为什么是问题 | 建议 |
|---|---|---|---|---|
| **M-1** | `worker_test.go:690-703`（`wireRefresher.RefreshTokens`） | 假续期器**完全忽略 ctx**（`<-r.release` 不看 `ctx.Done()`），但注释（`worker_test.go:667-669`）写「卡住这一轮 ⇒ 停机的 cancel 不该打断它 ⇒ **这就是要观察的现象**」 | **实证**：把 `worker.go` 的 `context.WithTimeout(context.WithoutCancel(ctx), timeout)` 换成 `context.WithTimeout(ctx, timeout)`（P49-M5）后，**T49.12 仍然全绿**（红的是 T49.6）⇒ **这条用例证不了 L2/L3**，注释的措辞超出了它实际证明的范围 | 要么把注释改成「假续期器故意忽略 ctx ⇒ 这里只用来造时序；『在飞的那一轮不被取消』由 T49.6 钉」；要么让假续期器**尊重 ctx**（`<-r.release` 与 `<-ctx.Done()` 竞速）—— 后者能在接线层多钉一层 |
| **M-2** | `worker_test.go:811-849` | ① 只能证「交出来的库是**同一个库文件**」，证不了「是**同一个连接对象**」：若 `buildServer` 另开一个连到同一文件的连接（L9 说的「两个写者」），这条照样绿<br>② `store == nil` 只挡 untyped nil，挡不住 typed-nil（`(*poolsqlite.Store)(nil)`） | L9 的原意是「**必须是网关自己开的那一个**」；当前断言只钉住了「同一个文件」 | 补一条 `store == capture.get()`（指针相等）——那才真的钉住「worker 用的就是网关自己开的那一个」；typed-nil 本仓当前不会产生，风险低 |
| **M-3** | `main.go:414` + `main.go:442` | worker 的 ctx 是**外层** ctx（`main.go:172` 传的是 `context.Background()`），而 `signal.NotifyContext` 是**起完 worker 之后**才建的 ⇒ SIGINT/SIGTERM **不取消** worker 的 ctx，worker 要等 `defer workers.Stop()`（排在 `srv.Shutdown` 之后，最长 10s）才停 | 停机窗口里 worker **还会开新一轮**，而那一轮正好可能被 drain 截断 ⇒ 把「截断在飞的那一轮」的风险窗口**放宽了约 10 秒**。这是 §3.2.4 **逐字规定**的写法（不是实现者的自由发挥），但值得记一笔 | 真修法：把 `signal.NotifyContext` 提到起 worker 之前，或让 worker 用那个派生 ctx。**本卡不改**（要与 §3.2.4 逐字一致）⇒ 建议记进 P4-11 的手册或后续卡 |
| **M-4** | `main.go:435-437` | `net.Listen` 失败 ⇒ `return err` ⇒ 走 defer ⇒ `workers.Stop()` 会**等在飞的那一轮**（最多 `-worker-drain`，默认 30s） | 「端口被占 ⇒ 进程起不来」是**最常见的运维场景**，却会被拖成 30s 才退出 ⇒ 编排器可能误判成「卡住」而强杀（强杀 = 截断在飞的那一轮） | 行为没错（规格要求 fail-fast），建议在 P4-11 手册里写一句「监听失败时退出会等 `-worker-drain`」；或让 `Listen` 失败这条路径用更短的 drain |
| **M-5** | `worker_test.go:759-770`（`storeClosed`） | 「库关了」的判据是**错误文本里含 `closed`**（依赖 sqlite 驱动文案 `sql: database is closed`） | 文案一变 ⇒ 永远判成「没关」⇒ 这条断言**静默失效（假绿）**。方向是保守的（宁可漏判），但漏判 = 漏红 | 换成更稳的判据（如 `errors.Is(err, sql.ErrConnDone)` / `driver.ErrBadConn`，或在注释里显式标注这条依赖 sqlite 驱动文案） |
| **M-6** | `worker_test.go:911-916` | 「库还没关」那段是**裸 `time.Sleep(50ms)` 的轮询**，与 L12「一律用带超时的等待」的字面要求有出入 | 有总上界（20 次 ⇒ 1s）⇒ 不会挂死，但形式上不是 `waitFor` | 仓库里已有的 `waitFor`（`worker_test.go:182`）也是 `Sleep(10ms)` 轮询 ⇒ **风格一致**，记一笔即可，不建议改 |
| **M-7** | `worker_test.go:891`（`waitForAddr`） | P49-M10 变红时，T49.12 与 T48.17 都要**各等 30s**（`waitForAddr` 的超时）才红 ⇒ 复现一条变异 ≈ 60s+ | 有界、不算挂死（L12 合规），但复现体验偏慢 | 可给 `waitForAddr` 一个更短的超时（网关起不来是 fail-fast，5s 足够）⇒ 但那是 `main_test.go` 的既有代码，本卡不许改 ⇒ 记给后续 |
| **M-8** | `worker_test.go:692`（`r.calls++`） | 「轮次计数」其实是**每账号的调用次数**（`RefreshTokens` 调一次 +1），不是「轮次」 | 当前库里有且只有 1 个候选号 ⇒ 两者等价；将来这个用例里多插一个号，计数就不再等于轮次 ⇒ 断言的语义会漂 | 字段名改成 `attempts`，或在注释里点明「一个候选 ⇒ 次数 == 轮次」 |
| **M-9** | `worker_test.go:862-864` | 额度/到期两路的周期也给了 20ms（`quotaInterval`/`expiryInterval`）⇒ 三个 worker 一起以 20ms 打同一个 SQLite 库（约 150 次 sweep/秒） | 纯浪费 CPU；而且额度那一路会**真的去探测**（探针恒失败）⇒ 把「轮次计数在涨」这个观测对象（续期那一路）与另外两路搅在一起 | 这两路在用例里**根本不被断言** ⇒ 周期调大到 1s 即可（T49.12 只盯续期那一路） |

---

## 四、已记录在案、**不算本轮缺陷**的（评价，不报）

1. **默认 `drain`(30s) < 默认 `timeout`(10min) 的错配** —— 卡片 §十 第四/六轮已记录；本卡**有意不改**（`worker.go` 要与 §3.1 逐字一致）。
   **Task 2 该做的处置（「写进 `-worker-drain` 的开关说明」）已经落地**（`main.go:274-275`，usage 里就有）⇒ **L5 的 ① 已销**。
   **L5 的 ②（P4-11 的运维手册）尚未销** ⇒ 义务留给 P4-11（本卡不做）。
2. **P49-M10 连带点红 T48.17** —— 我独立复现确认（连带红、**不是假红**：变异让网关彻底起不来）⇒ 与卡片记录一致。
3. **T49.12 的「在飞的那一轮」靠假续期器模拟** —— 见 **M-1**（是注释措辞问题，不是用例失效）。

---

## 五、我自己做的验证（证据）

| # | 验证 | 手法 | 结果 |
|---|---|---|---|
| 1 | §3.1 ↔ 交付的 `worker.go` **逐字一致** | 程序化抽取卡片 §3.1 代码块 vs 文件全文，行级 diff | **IDENTICAL**（trim 后完全相同，含注释） |
| 2 | §3.2.2 / §3.2.3 / §3.2.4 ↔ `main.go` | 程序化逐行命中检查 | **全部逐行命中**（9 / 17 / 51 行） |
| 3 | 12 处 return | `grep -c` 三种 pattern | `nil,nil,nil,`=**11**；`nil,nil,err`=**0**；`return gw,`=**1** ✔ |
| 4 | 常量归属 | `grep -n defaultWorker` | `main.go` 只有**两处引用**、无声明；`worker.go` 有唯一声明 ✔ |
| 5 | 索引版 gofmt ×3 | `git show :<file> \| gofmt -d` | **全空** ✔ |
| 6 | 全仓 build/vet/test | `env -u OPENAI_* …` | **rc=0 / rc=0 / 26 包全绿** ✔ |
| 7 | 稳定性 | `go test ./cmd/gateway/ -count=10` | **ok（10 轮全绿）** ✔ |
| 8 | T49.12 单独 10 轮 | `-count=10 -run TestGatewayWiresBackgroundWorkers` | **ok** ✔ |
| 9 | **P49-M10 复现** | 仓库外副本（`D:/tmp/p49-review`，用完即删、**没用 `git checkout --`**） | 锚点命中 **1**；build **rc=0**；vet **rc=0**；test **rc=1**；红在 **T49.12**（+ 连带 T48.17）；**无编译失败、无 panic** ✔ |
| 10 | **探针 M-a**：续期那一路不干活 | 副本里 `refresh.Sweep` ⇒ 空函数（带 `_ = refresh.Sweep`） | build rc=0；**T49.12 红**：`超时(5s):轮次计数涨到 2` ⇒ **断言 ② 非恒真** ✔ |
| 11 | **探针 M-b**：defer 顺序对调（库先关） | 副本里把 `defer closeAll()` 挪到 `defer workers.Stop()` 之后 | build rc=0；**T49.12 红**：`库在 worker 停之前就关了` ⇒ **断言 ③ 非恒真** ✔ |
| 12 | **探针 M-c**：删掉 `defer workers.Stop()`（加 `_ = workers` 免编译失败） | 同上 | build rc=0；**T49.12 红**（同一条）⇒ **停机顺序这条性质被真的钉住了** ✔ |
| 13 | **P49-M5 对 T49.12 的影响** | 副本里 `context.WithTimeout(ctx, timeout)` | build rc=0；**T49.12 全绿**，红的是 T49.6 ⇒ **M-1 的实证依据** ✔ |
| 14 | diff 包与实际改动一致 | 程序化比对增删行 | **366 vs 366，逐行一致** ✔ |
| 15 | 越界改动 | `git show --name-only f542229` + diff stat | **恰好 3 个代码文件 + 1 个报告** ✔ |
| 16 | `t.Parallel()` 扫描 | `grep -rc` | **零处** ⇒ 全局缝隙安全 ✔ |
| 17 | 工作区未被污染 | `git status --porcelain`（评审结束后） | **干净**；临时副本已 `rm -rf` |

> ⚠️ **所有 go 命令都在剥掉 `OPENAI_*` 环境变量后跑的**（`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID`）——
> 否则 `go test` 会真的去 `auth.openai.com` 换 token，把运营的号轮换掉。

---

## 六、规格里哪些要求我**没能在 diff 里**验证 / 为什么

| 要求 | 状态 | 原因 |
|---|---|---|
| **「`-race` 下无数据竞争」** | ❌ **未验证** | 本机 **CGO 不可用** ⇒ `go test -race` 直接报 `-race requires cgo; enable cgo by setting CGO_ENABLED=1` ⇒ **race detector 跑不了**。我只能**人工**审：`wireCapture`（`worker_test.go:746-757`）与 `wireRefresher`（`worker_test.go:668-679`）的字段都有 `sync.Mutex` 保护，`syncBuffer`（`main_test.go:70-88`）也有 ⇒ 人工审**未见**竞态；但**这不是工具证明**。⇒ **建议在有 cgo 的机器上补跑一次** `go test ./cmd/gateway/ -race -count=1` |
| 「`go test ./... -count=1` 全仓 26 个包全绿」 | ✅ 已复跑 | 无阻碍（协调方已确认，我独立复跑同一条命令，结果一致） |
| 「`worker.go` 与 §3.1 逐字一致」 | ✅ 已验证 | 程序化全文 diff = IDENTICAL |
| 「P49-M10 会连带点红 T48.17」 | ✅ 已复现 | 副本实测，rc=1 且两条都红 |
| 「默认 drain/timeout 错配已被写进开关说明」 | ✅ 已验证 | `main.go:274-275` 的 usage 文本 |
| **「`config/gateway.example.conf` 里不登记新开关」** | ✅ 已验证 | 该文件未出现在 diff 里 |
| **「P4-11 的运维手册要写同一条」** | ⏸ **不适用本轮** | 那是 P4-11 的活；本卡不做（卡片 §十 第六轮明确记为未销的义务） |
| 「实现者自报的三条顾虑是否成立」 | ✅ 已独立核 | ① 默认值错配 = 卡片级、已记录 ✔；② P49-M10 连带红 = 复现确认 ✔；③ T49.12 靠假续期器造时序 = **成立**，且已转成 **M-1** |
| 「**T49.12 的三段断言在 P49-M10 之外是否还能被别的变异打红**」 | ⚠️ **部分未穷尽** | 卡片只要求验 P49-M10 一条；我额外做了 M-a/M-b/M-c 三个探针（见 §五·10~12）⇒ 断言 ①②③ **都**有独立打红路径。但**没有穷举**全部可能变异（例如「worker 起了但只起了一个」「worker 起了但周期写死」这类）⇒ 不宣称「断言对所有变异都敏感」 |

---

## 七、结论

- **规格合规：✅** —— §3.2 的四处改动**逐字**落地；§3.2.1 的常量归属正确；§3.2.3 的 drain 说明（含第六轮订正后的那一段）逐字一致且**确实写明了「必须 ≥ 一轮续期的最长时间」**；
  T49.12 的三条断言**都钉住了它们该钉的东西**（M-a/M-b/M-c 三条探针**逐条实证会红** ⇒ 非恒真）；
  P49-M10 **自洽且是真红**；**越界改动为零**；`worker.go` 与 §3.1 逐字一致。
- **代码质量：Approved** —— 零 Critical。停机顺序**真的**对（LIFO + 探针实证）；错误路径**不漏停** worker；
  L2/L3（「停机不得打断在飞的那一轮」）**没有被 Task 2 破坏**；测试缝隙当前安全；T49.12 实测 **10 轮全绿不抖**。
  唯一 Important 是 **I-1**（新引入的「测试可能打到真上游」耦合，**非规格违规**，建议紧随其后处理），另 9 条 Minor。

**建议的处置**：本卡**可以合入**；**I-1 建议开一条紧随其后的小修**（测试侧 3 行，不碰生产代码）；
9 条 Minor 按 SDD 规则**不进修复循环** ⇒ 建议记入 `docs/orchestration/deferred-minors.md`（接 Task 1 的 M569~M581 之后编号），
留给 [X-4] 的整枝评审 triage。
