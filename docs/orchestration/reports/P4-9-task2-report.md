# P4-9 · Task 2 报告 —— `cmd/gateway/main.go`（把三个后台 worker 挂进 `serve`）

- **状态**：完成（**DONE_WITH_CONCERNS** —— 顾虑见 §六；三条都是**记录性/卡片级**的，不阻塞）
- **分支 / worktree**：`feature+p2-imgapi-fingerprint-templates`（worktree `worktree-feature+p2-imgapi-fingerprint-templates`）
- **commit**：`f54222962fa0eca20f19ab738407476581cd14d5`
- **一句话测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` **全绿**（26 个包；`cmd/gateway` 新增 1 条用例 T49.12 全过）；变异 **P49-M10** **锚点命中数 = 1**、变异后 **build rc=0 + vet rc=0**（无编译失败、无 panic）、`go test ./cmd/gateway/ -count=1` **rc=1** 且**红在 T49.12 上**、还原后全绿。

---

## 一、交付了什么

| 文件 | 动作 | 说明 |
|---|---|---|
| `cmd/gateway/main.go` | **改** | 卡片 §3.2 的**四处**（options 八个字段 / registerFlags 八个开关 / `buildServer` 签名与 12 处 return / `runServe` 接线） |
| `cmd/gateway/main_test.go` | **改** | **只改 3 处 `buildServer` 调用点**（各加一个 `_`），其余一个字没动 |
| `cmd/gateway/worker_test.go` | **改** | **只加 T49.12**（+ 它要的三个测试替身），T49.1~T49.11 一个字没动 |

**没碰**：`cmd/gateway/worker.go`（Task 1 的交付物，**与 §3.1 逐字一致**不变）、`internal/**`、`go.mod` / `go.sum`、卡片 `docs/orchestration/tasks/P4-9.md`（状态由协调方改）、`config/gateway.example.conf`。

`git show --stat HEAD`：

```
 cmd/gateway/main.go        |  78 ++++++++++---
 cmd/gateway/main_test.go   |   6 +-
 cmd/gateway/worker_test.go | 282 +++++++++++++++++++++++++++++++++++++++++++++
 3 files changed, 349 insertions(+), 17 deletions(-)
```

`git diff HEAD~1 --name-only` = **恰好那三个文件** ⇒ 越界改动为零。

---

## 二、§3.2 的四处改动各自怎么落地的

### 2.1 §3.2.1 —— 两个默认值常量：**只读，不声明**

`main.go` 里**没有** `defaultWorkerTimeout` / `defaultWorkerDrain` 的声明 —— 它们在 `worker.go` 里（Task 1 放的），`main.go` 只在 `registerFlags` 里**读**：

```go
fs.DurationVar(&o.workerTimeout, "worker-timeout", defaultWorkerTimeout, "一轮巡检的最长时长")
fs.DurationVar(&o.workerDrain, "worker-drain", defaultWorkerDrain, ...)
```

⇒ **没有重复声明**，编译通过（已实测 `go build ./...` rc=0）。

### 2.2 §3.2.2 —— `options` 结构体（加在「---- import ----」那一组之后）

```go
	// ---- 后台 worker(P4-9)----
	refreshInterval time.Duration
	refreshBatch    int
	quotaInterval   time.Duration
	quotaDelay      time.Duration
	expiryInterval  time.Duration
	expiryBatch     int
	workerTimeout   time.Duration
	workerDrain     time.Duration
```

**逐字照抄** §3.2.2（八行一字不差）。

### 2.3 §3.2.3 —— `registerFlags`（加在 `suspect-window` 那行之后，与其它开关同一张表）

八行开关与卡片 §3.2.3 **逐字一致**，**只有 `-worker-drain` 的说明文字被加长**（见 §二·2.3.1）。

```go
fs.DurationVar(&o.refreshInterval, "refresh-interval", pool.DefaultRefreshInterval, "续期巡检周期")
fs.IntVar(&o.refreshBatch, "refresh-batch", pool.DefaultRefreshBatch, "一轮最多续期多少个账号")
fs.DurationVar(&o.quotaInterval, "quota-interval", pool.DefaultQuotaInterval, "额度巡检周期(也是同一个账号两次巡检的最小间隔)")
fs.DurationVar(&o.quotaDelay, "quota-delay", pool.DefaultQuotaDelay, "一轮里两个额度探测之间的间隔")
fs.DurationVar(&o.expiryInterval, "expiry-interval", pool.DefaultExpiryInterval, "到期扫描周期")
fs.IntVar(&o.expiryBatch, "expiry-batch", pool.DefaultExpiryBatch, "一轮最多恢复多少个账号")
fs.DurationVar(&o.workerTimeout, "worker-timeout", defaultWorkerTimeout, "一轮巡检的最长时长")
fs.DurationVar(&o.workerDrain, "worker-drain", defaultWorkerDrain, "停机时最多等后台 worker 收尾多久;必须 >= 一轮续期的最长时间(...)")
```

#### 2.3.1 `-worker-drain` 的说明：**L5 / Important-1 的不变量写进了开关说明**（交付内容之一）

卡片 L5 与 Task 1 评审的 Important-1 都要求：**`-worker-drain` 必须 ≥ 一轮续期的最长时间**（默认 `drain` 30 秒 **小于** 默认 `timeout` 10 分钟 ⇒ 默认配置下停机会截断在飞的那一轮 ⇒ 若是续期那一路 ⇒ **上游已轮换的 refresh_token 落不了库 ⇒ 号被判死 ⇒ 不可逆**）。

⇒ 开关说明文字（flag 的 usage 里会原样打出来）：

```
停机时最多等后台 worker 收尾多久;必须 >= 一轮续期的最长时间(否则在飞的那一轮被截断,已轮换的 token 落不了库,号会被判死)
```

代码里另有一段注释把「为什么」写全（默认 drain < 默认 timeout 的错配、一轮续期的最长时间怎么估）。

### 2.4 §3.2.4 —— `buildServer` 的签名 + 12 处 return + `runServe` 的接线

**签名**：

```go
func buildServer(o options, logger *log.Logger) (http.Handler, pool.Store, func(), error) {
```

**12 处 return（11 处错误 + 1 处成功）全部改完**：

| 位置 | 改前 | 改后 |
|---|---|---|
| ① 账号池 / ② 调度器 / ③ 令牌存储 / ③b 令牌服务 / ④ 鉴权器 / ⑤ 限流器 / ⑥ 白名单判定主体 / ⑥b 白名单 / ⑥c 白名单项 / ⑦ 用量 / ⑧ 网关（**共 11 处错误 return**） | `return nil, nil, err`（其中一处是 `return nil, nil, errors.New(...)`） | `return nil, nil, nil, err`（其中一处是 `return nil, nil, nil, errors.New(...)`） |
| 末尾（**1 处成功 return**） | `return gw, closeAll, nil` | `return gw, poolStore, closeAll, nil` |

⇒ **末尾那处带上 `poolStore`**（L9：worker 用的就是网关自己开的这一个库，不许另开连接 ⇒ 那是两个写者）。

**`runServe` 的接线**（逐字照抄 §3.2.4）：

```go
	handler, poolStore, closeAll, err := buildServer(o, logger)
	if err != nil {
		return err
	}
	defer closeAll()

	workers, err := startWorkers(ctx, workerParams{ /* 八个字段 */ }, workerDepsFactory(poolStore), logger)
	if err != nil {
		return err
	}
	// ⚠️ **defer 的顺序**:后注册的先执行 ⇒ worker 先停,再关库。
	defer workers.Stop()
```

- **worker 起在 `buildServer` 之后、`srv.Serve` 之前**（L10）✔
- **起 worker 失败 ⇒ `return err`** ⇒ 整个进程起不来（L4 fail-fast）✔
- **`defer workers.Stop()` 注册在 `defer closeAll()` 之后** ⇒ LIFO ⇒ **worker 先停、库后关**（L11）✔

### 2.5 §3.2.3 的三处 `buildServer` 调用点（`main_test.go`）

| 行 | 改前 | 改后 |
|---|---|---|
| 222（`buildTestServer` 辅助） | `h, closeAll, err := buildServer(...)` | `h, _, closeAll, err := buildServer(...)` |
| 433 | `if _, _, err := buildServer(...)` | `if _, _, _, err := buildServer(...)` |
| 443 | `if _, _, err := buildServer(...)` | `if _, _, _, err := buildServer(...)` |

⇒ **各加一个 `_`**；`main_test.go` 其余一个字没动（`git diff` 只有这三行）。

---

## 三、T49.12 的三个断言分别怎么实现

用例：`cmd/gateway/worker_test.go` 的 **`TestGatewayWiresBackgroundWorkers`**（两个子测试）。

### 3.1 ① `buildServer` 返回的 `pool.Store` **非 nil**，且往它写的账号**另一个连接读得到**

子测试「`buildServer 交出账号库`」：

1. `buildServer(o, logger)` ⇒ 断言 `store != nil`（**非 nil**）；
2. 往**它**写一个账号（`store.InsertAccount`，占位凭据 `ops@example.invalid` / `placeholder-access-token` / `placeholder-refresh-token`）；
3. **另开一个连接**（`poolsqlite.Open(dsnWithPath(poolsqlite.DefaultDSN, ts.accounts))`）⇒ `GetAccountByEmail` 读得到，且 **id 与写进去的一致**。

⇒ 证明它就是网关真在用的那个**库文件**（不是另开的第二个库）。

### 3.2 ② 假的 `workerDepsFactory` 拿到**非 nil 的库**、且**轮次计数在涨**（worker 真在跑）

子测试「`serve 起 worker 且停机先停 worker 再关库`」：

1. **把 `workerDepsFactory`（package 级 var）换成假的**（`t.Cleanup` 还原）—— 假的把拿到的 `pool.Store` 记进 `wireCapture`（带锁：它在网关那个 goroutine 里写、测试线程同时在读），并返回 `workerDeps{store: 记下来的库, refresher: 假续期器, prober: 假探针}`；
2. `runServe(ctx, o, …)` 起网关（`addr=127.0.0.1:0`）；
3. 断言 **假的拿到的库非 nil**（`waitFor`）；
4. 断言 **轮次计数在涨**：假续期器**每次都返回系统级失败**（账号状态不变 ⇒ 仍是 `need_refresh` ⇒ 下一轮还会再来）⇒ `ref.Calls() >= 2` ⇒ **worker 真在跑**。

**全程离线**：续期器与额度探针都是注入的假实现（不碰 `chatgpt.com` / `auth.openai.com`）；额度那一路的探针**一律失败** ⇒ 不写库、不改状态（断言只盯续期这一路）。

### 3.3 ③ 停机之后**轮次计数不再涨**、**库才关**

同一个子测试的后半段，**先造出「在飞的那一轮」再停机**：

1. `ref.SetBlock(true)` ⇒ 下一轮续期**卡在假续期器里**（这一轮就是「在飞的那一轮」：停机的 cancel **不该**打断它 —— worker.go 的核心不变量）；
2. `cancel()`（停机）；
3. **在飞的那一轮还在的时候，库必须还开着** ⇒ 连续 1 秒（20 次 × 50ms）探这个库，**任何一次探到「已关」就红**：
   > `库在 worker 停之前就关了(停机必须先停 worker、再关库)`
   ⇒ 这一条把卡片 §6.3「故意不设的变异：停机时先关库再停 worker」用接线断言**覆盖**了；
4. 放行那一轮 ⇒ 它跑完 ⇒ worker 收尾 ⇒ **库才关** ⇒ `runServe` 返回（**err 必须为 nil**）；
5. **轮次计数不再涨**（停机后 300ms 内计数不变）；
6. **库最终关了**（退出后再探一次：已关）。

**探库怎么判「关了」**：`store.ListAccounts(ctx)` —— 关了的库一查就报 `sql: database is closed`；**只认含 `closed` 的那种错**，别的错（锁超时之类）说明不了什么 ⇒ 宁可说「没关」（保守 ⇒ 不会假红）。

**等待一律带超时**（L12）：所有等待都有上界 ⇒ 变异把循环卡死时是**红成断言失败**，不是挂死。

---

## 四、P49-M10 的实测结果

**做法**：**仓库外副本** `D:/tmp/p49-task2`（`tar` 拷贝，**不含 `.git`**）⇒ 改坏 ⇒ 跑命令 ⇒ 打印证据 ⇒ **还原靠重新拷一份**（**没有用 `git checkout --`**）⇒ 还原后必须全绿 ⇒ **用完即删**（已 `rm -rf`）。

**锚点**：`cmd/gateway/main.go` 里的 `return gw, poolStore, closeAll, nil`
→ **命中数 == 1** ✔（不等就当场中止；实测就是 1）。

**改法**：`return gw, poolStore, closeAll, nil` ⇒ `return gw, nil, closeAll, nil`（照 §6.1 的写法，**没有留下未使用的变量** ⇒ 不会编译失败）。

| 项 | 结果 |
|---|---|
| 锚点命中数 | **1** ✔ |
| 变异后 `go build ./...` | **rc=0** ✔（**不是编译失败**） |
| 变异后 `go vet ./...` | **rc=0** ✔ |
| 变异后 `go test ./cmd/gateway/ -count=1` | **rc=1** ✔（**不是 panic**） |
| 红在哪个用例 | **T49.12**（`TestGatewayWiresBackgroundWorkers`）—— 两个子测试都红：<br>① `buildServer 没有交出账号库`（worker_test.go:817）<br>② `没等到网关启动`（worker_test.go:892） |
| **连带红** | ⚠️ **`TestRunServeShutsDownGracefully`（T48.17）也红**（`没等到网关启动`）—— 变异让 `buildServer` 交出 nil 库 ⇒ `startWorkers` fail-fast ⇒ **整个网关起不来** ⇒ 连累到「网关能起来再优雅退出」那条。**这是连带红、不是假红**（网关确实起不来），如实上报。 |
| 还原（重新拷一份）后 | `build rc=0`、`vet rc=0`、`go test ./cmd/gateway/ rc=0`（**全绿**）✔ |

**为什么变异会让 T49.12 红**：`return gw, nil, …` 里那个 `nil` 是**无类型 nil 常量** ⇒ 交出去的是**真 nil 接口** ⇒ `startWorkers` 的 `deps.store == nil` 命中 ⇒ **fail-fast** ⇒ `runServe` 返回错误 ⇒ 网关根本起不来 ⇒ 用例红成断言失败（「没等到网关启动」/「没有交出账号库」），**不是 panic、不是编译失败**。

---

## 五、`grep -c "return nil, nil, "` 改前 / 改后

| 检查 | 改前 | 改后 |
|---|---|---|
| `grep -c "return nil, nil, " cmd/gateway/main.go` | **11** | **11**（⚠️ 见下） |
| `grep -c "return nil, nil, nil, " cmd/gateway/main.go`（四返回值） | 0 | **11** ✔ |
| `grep -c "return nil, nil, err" cmd/gateway/main.go`（三返回值的旧写法） | 11 | **0** ✔ |

⚠️ **brief 里那句「改后应为 0」的前提不成立**：卡片 §3.2.4 规定的改法是 `return nil, nil, nil, err` ⇒ 这个串**仍然以 `return nil, nil, ` 开头** ⇒ 用 brief 给的那个 pattern 去 grep，**数目还是 11**（若照字面去数，会误判成「漏改了」）。
⇒ **真正能证明「12 处都改完了」的检查**是上面第二、三行：**四返回值的 return 恰好 11 处 + 三返回值的旧写法 0 处**（两行合起来 = 12 处 return 全部改完）。

---

## 六、顾虑（**三条**，都不阻塞）

1. **⚠️ 默认值的错配仍在**（卡片级，非本 Task 可解）：默认 `-worker-drain` = **30 秒** 小于默认 `-worker-timeout` = **10 分钟** ⇒ **默认配置下**只要在飞的那一轮超过 30 秒，停机就会截断它 ⇒ 若是续期那一路 ⇒ **上游已轮换的 refresh_token 落不了库 ⇒ 号被判死 ⇒ 不可逆**。
   本 Task 的处置 = **把这条不变量写进 `-worker-drain` 的开关说明**（卡片 L5 的 ① 与 Task 2 Step 1 的要求）。
   ⇒ **默认值本身没动**（动了就与 Task 1 的 `worker.go` 逐字一致性冲突；卡片也写明「本卡不改 `worker.go`」）。
   ⇒ **P4-11 的运维手册必须再写一遍这一条**（卡片 L5 的 ②）—— **这条义务还没销**。
2. **P49-M10 会连带点红 T48.17**（见 §四）—— 网关起不来 ⇒ 连累「优雅退出」那条用例。**是连带红、不是假红**，但复现这条变异的人要知道会红两条。
3. **T49.12 的「库才关」靠「在飞的那一轮」来造时序**：靠一个**会卡住的假续期器** + 探库观测实现。探库的判据是**错误文本里含 `closed`**（别的错一律当「没关」）⇒ **保守方向**（宁可漏判、不会假红）。另：`workerTimeout` 给到 60 秒、`workerDrain` 给到 30 秒，就是为了让「在飞的那一轮」不会自己超时结束、停机也不会把它截断 —— 用例跑得约 **1.5 秒**。

---

## 七、验收命令的真实输出摘要

```bash
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```

- `go build ./...` → **rc=0**
- `go vet ./...` → **rc=0**
- `go test ./... -count=1` → **rc=0**，**26 个包全绿**（`cmd/gateway` 3.8s、`internal/pool` 4.8s、`internal/pool/sqlite` 2.9s …）
- `go test ./cmd/gateway/ -count=1 -run TestGatewayWiresBackgroundWorkers -v` →
  `--- PASS: TestGatewayWiresBackgroundWorkers (1.52s)`（两个子测试各 PASS）
- `go test ./cmd/gateway/ -count=5 -run TestGatewayWiresBackgroundWorkers` → **ok**（连跑 5 次不抖）
- 索引版 gofmt（**空 = 干净**）：
  - `git show :cmd/gateway/main.go | gofmt -d` → **空**
  - `git show :cmd/gateway/main_test.go | gofmt -d` → **空**
  - `git show :cmd/gateway/worker_test.go | gofmt -d` → **空**

## 八、执行记录

| Step | 动作 | 结果 |
|---|---|---|
| 1 | 改 `options`（八字段）+ `registerFlags`（八开关，`-worker-drain` 说明含不变量） | ✔ |
| 2 | 改 `buildServer` 签名与 **12 处 return**（11 + 1） | ✔（数目复核见 §五） |
| 3 | 改 `runServe`：起 worker + `defer workers.Stop()`（注册在 `defer closeAll()` 之后） | ✔ |
| 4 | 改 `main_test.go` 的 **3 处** `buildServer` 调用点（各加一个 `_`） | ✔ |
| 5 | `worker_test.go` 加 **T49.12** | ✔ |
| 6 | `go test ./cmd/gateway/ -count=1` | **绿** |
| 7 | 索引版 gofmt ×3 | **全空** |
| 8 | 变异自证 **P49-M10**（仓库外副本 `D:/tmp/p49-task2`，用完即删） | ✔（§四） |
| 9 | 全仓验收 `build + vet + test` | **全绿** |
| 10 | 提交（显式 pathspec，恰好三个文件） | `f542229` |
