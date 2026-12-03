# P4-9 · Task 2 · 修复轮次 1/5 —— 复评（scoped re-review）

- **评审包**：`.superpowers/sdd/2026-12-03-p4-9-gateway-workers/review-a8ccc22..61345a5.diff`
- **基线**：`a8ccc22`（协调方的方案第七轮订正）→ **头**：`61345a5`（修复提交 `test(gateway): T48.17 换掉 workerDepsFactory,别让后台 worker 真去扫上游`）
- **评审范围**：**只评这一轮**（`cmd/gateway/main_test.go` + 实现者报告），**不重开**上一轮已结的 9 条 Minor（已入册 M582~M590），**不重提**协调方已拍板不做的两条建议（TestMain 全局兜底 / 守卫用例）
- **判合规的基准**：方案**第七轮订正后**的 §八 Task 2 **Files 行**与 **Step 4**（`docs/superpowers/plans/2026-12-03-p4-9-gateway-workers.md`，逐字内联在卡片 `docs/orchestration/tasks/P4-9.md`）

---

## 〇、两个结论

| 维度 | 结论 |
|---|---|
| **规格符合性** | **✅ 合规**（就是那条 Important-1 的**最小修法**；不多做、不少做） |
| **质量结论** | **Approved**（**零 Critical**、**零 Important**、**3 条 Minor**） |

**Critical：0 条。Important：0 条。Minor：3 条。**

> 本轮只修了一条 Important-1 ⇒ **上一轮那条 Important 已消解**。修法与方案第七轮订正后的 Step 4 **逐字一致**。

---

## 一、规格符合性：这一轮是不是那条 Important-1 的最小修法？

### 1.1 方案（第七轮订正后）要的 vs 交付的 —— **逐条对齐**

| 方案 Step 4 的要求 | 交付 | 结论 |
|---|---|---|
| **只许动 `cmd/gateway/main_test.go`**（不许动 `worker.go` / `main.go` / `worker_test.go` / `internal/**`） | `git show --name-only 61345a5` = **恰好 2 个文件**：`cmd/gateway/main_test.go`（+25 行）+ `docs/orchestration/reports/P4-9-task2-fix1-report.md`（+203 行）⇒ **生产代码一个字节没动** | ✅ |
| **允许加一行 import**（`errors`） | `main_test.go:5` 加了 `"errors"`（**一行**） | ✅ |
| **新增那个辅助函数** `useFakeWorkerDeps`（方案给了**完整代码**） | `main_test.go:68-87` | ✅ **函数体与方案给的代码逐行一致**（见 1.2） |
| **复用 `worker_test.go` 里已有的 `fakeRefresher` / `fakeProber`**（**不许**在 `main_test.go` 里再抄一份） | 直接用 `&fakeRefresher{…}` / `&fakeProber{…}`，**没有另抄** | ✅ |
| **两个假实现都恒失败** ⇒ 不改任何账号的状态，也不发任何网络请求 | `err: errors.New("占位续期失败:测试不许联网")` / `errors.New("占位额度失败:测试不许联网")` ⇒ 系统级失败 ⇒ **状态不动** | ✅ |
| **T48.17 里加一行 `useFakeWorkerDeps(t)`**（紧挨 `useFakeClient(t)`） | `main_test.go:731`（紧挨 `main_test.go:730` 的 `useFakeClient(t)`） | ✅ |
| **凭据一律占位；错误文本里不许出现真实邮箱/token** | 错误文本只有 `占位续期失败:测试不许联网` / `占位额度失败:测试不许联网` | ✅ |

### 1.2 「逐字照抄」的程序化核对

把方案 Step 4「怎么装」代码块**去缩进**后与交付文件比对：**函数体 12 行逐行完全一致**（只有缩进用 tab 而非 4 空格 ⇒ gofmt 标准）。

唯一的**文本差异**是方案代码块**上面**多了一行注释：

```
// ⚠️ **假实现复用 worker_test.go 里已有的那两个** —— 同一个 package main。
```

⇒ **纯注释、零行为影响**，且它正是把方案自己的要求（「复用、不许重抄」）写进代码 ⇒ **不算多做**。

（另有两行注释加在 T48.17 里 `useFakeWorkerDeps(t)` 之上，说明「为什么」⇒ 与方案「注释说为什么」一致。）

### 1.3 有没有多做 / 少做？

| | 判定 |
|---|---|
| **多做** | **无**。改动 = 1 行 import + 1 个辅助函数（方案指定）+ 1 行调用（方案指定）+ 3 行「为什么」注释。**没有**碰生产代码、没有**另抄**假实现、没有**加 TestMain**、没有**加守卫用例**、没有**动 `worker_test.go`**、没有**改 `deferred-minors.md`** |
| **少做** | **无**。方案 Step 4 要求的两件事（3 处 `buildServer` 调用点各加一个 `_` —— 那是上一轮做的；本轮要求的「装假 worker 依赖」）**都做了** |

---

## 二、缝是不是真的关上了？

### 2.1 依赖是怎么取到的（路径复核）

```
cmd/gateway/main.go:423    }, workerDepsFactory(poolStore), logger)
                              ↑ 唯一取依赖的地方 —— 走**全局 var**，不直接调 defaultWorkerDeps
cmd/gateway/worker.go:137  var workerDepsFactory = defaultWorkerDeps   ← 默认值 = 真上游
```

⇒ `useFakeWorkerDeps` 换的**正是** `runServe` 取依赖的那个变量 ⇒ **缝的位置正确** ✔

### 2.2 假依赖装得对不对 —— **我的独立探针**（仓库外副本，用完即删）

**探针 A ——「风险是真的」**（把**真桥包**的 `BaseURL` 指到本地 `httptest` 假服务器，其它一字不改）：

```
探针 A:上游请求数 = 1 ⇒ 有 need_refresh 的号时,worker 真的会打上游     ← PASS
```

⇒ **上一轮 I-1 说的风险是真的**：账号库里一旦有 `need_refresh` 的号，续期 worker **真的会**发上游请求（真依赖默认指着 `https://auth.openai.com`，`internal/auth/auth.go:28`）。

**探针 B ——「缝关上了」**（装上交付的 `useFakeWorkerDeps`，再包一层只为抓出 `runServe` 真正拿到的那份 deps）：

```
探针 B:假续期器被调用 1 次;账号 token/状态一个字节没动                 ← PASS
探针 B:workerDepsFactory 已还原成 defaultWorkerDeps                    ← PASS
```

⇒ 逐条证实：
1. `runServe` 拿到的 `refresher` **是 `*fakeRefresher`**、`prober` **是 `*fakeProber`**；
2. 假续期器**真的被调用了**（1 次）⇒ worker 真在跑、走的是假实现；
3. 账号的 `access_token` / `refresh_token` / `status` **一个字节没动** ⇒ **没有任何上游调用、没有 token 轮换**。

**探针 C / C2 —— 还原**：

```
探针 C:before=… mid=…(不同 ⇒ 换掉了)                                  ← PASS
探针 C2:workerDepsFactory 已还原成 defaultWorkerDeps                   ← PASS
```

⇒ 换得掉、也还原得回来 ✔

### 2.3 `useFakeWorkerDeps` 与 T49.12 自己那套替换会不会互相干扰？

**两处都是全局变量替换**，但**不冲突**，理由（逐条核过）：

| 担心 | 事实 | 结论 |
|---|---|---|
| 同时替换会互相覆盖吗 | `cmd/gateway` 里 `t.Parallel()` **零处**（`grep -rc "t.Parallel()" cmd/gateway/*.go` 全是 0）⇒ 顶层用例**顺序执行** ⇒ 两处替换**永不同时存在** | ✅ |
| 顺序会变吗 | Go 按**文件名字母序**跑：`import_test.go` → `main_test.go` → `token_test.go` → `worker_test.go` ⇒ **T48.17（main_test.go）先跑、T49.12（worker_test.go）后跑** ⇒ T48.17 的 `t.Cleanup` 先还原，T49.12 再装自己的 | ✅ |
| 还原时机对吗 | T48.17 的 `t.Cleanup` 在**该用例结束时**跑；用例结束前已经等 `runServe` 返回（`main_test.go:733-740`）⇒ worker 早已停 ⇒ **不存在「还原之后还有 goroutine 去读这个全局」的窗口** | ✅ |
| `workerDepsFactory` 会被读几次 | 只在 `runServe` 里**同步**读一次（`main.go:423`）⇒ **还原之后不可能再被读** | ✅ |
| T49.12 的子测试会不会踩到 T48.17 留下的假工厂 | T49.12 自己换（`worker_test.go:875`）+ 自己还原（`worker_test.go:885`）；即便顺序反过来也各还原各的 | ✅ |
| 实测 | `go test ./cmd/gateway/ -count=5` **全绿**（T48.17 与 T49.12 在同一进程里先后跑） | ✅ |

### 2.4 「任何测试都不许访问真上游」这条硬约束现在还成立吗？

**成立**（且不再依赖「库恰好是空的」这个隐式前提）：

- `cmd/gateway` 里**只有两处**会起 `runServe`：`main_test.go:730`（T48.17）与 `worker_test.go:891`（T49.12）⇒ **两处都装了假依赖**（T48.17 用 `useFakeWorkerDeps`，T49.12 用自己那套）⇒ **当下没有漏网的**；
- 生产代码路径上的另一个上游出口 `clientFactory` 在 T48.17 里由 `useFakeClient(t)` 覆盖（T49.12 不发请求）✔；
- 全仓 `go test ./... -count=1` **26 个包全绿**（跑前已剥掉 `OPENAI_*`）✔。

---

## 三、有没有引入新问题？

| 维度 | 结论 |
|---|---|
| **新的 import** | 只加了 `"errors"`（`main_test.go:5`）⇒ 标准库、**已被使用**（两处 `errors.New`）⇒ 无未使用 import、无遮蔽（该文件里没有叫 `errors` 的局部变量） |
| **新的全局替换对同包其它用例的影响** | `workerDepsFactory` 的替换**只**发生在 T48.17 用例内，且 `t.Cleanup` 还原 ⇒ 其它用例看到的一直是 `defaultWorkerDeps`（探针 C2 在同包的后续用例里直接断言了这一点）✔ |
| **并发 / 竞态** | 替换只发生在**主测试 goroutine**里（`runServe` 在**另一个** goroutine 里跑，但 `workerDepsFactory` 的**读**发生在 `runServe` 启动之前 ⇒ **happens-before 由 goroutine 创建保证**）⇒ 无数据竞争；本机 **CGO 不可用 ⇒ `-race` 跑不了**（见 §五） |
| **`t.Cleanup` 的还原时机** | 用例结束 ⇒ 还原；且 `workerDepsFactory` 在那之后不可能再被读（§二·2.3）✔ |
| **T48.17 自己的断言有没有被假依赖影响** | 假依赖只影响 worker 那一路；T48.17 断言的是「优雅退出 / 端口释放 / 三个库文件删得掉」⇒ **不受影响**（用例仍绿） |
| **凭据纪律** | 新代码里没有任何真实邮箱 / token / 口令；错误文本只有占位串 ✔ |
| **注释与文档** | 中文、说「为什么」、标识符英文 ✔ |
| **索引版 gofmt** | `git show :cmd/gateway/main_test.go | gofmt -d` ⇒ **空** ✔ |
| **还原手法** | 实现者报告 §2.4 自报没用 `git checkout --` / `git restore`；diff 显示**无删除行**（`+25 / -0`）⇒ **不可能用过 checkout**（那会带出删除/还原行）✔ |

---

## 四、越界改动

| 项 | 结果 |
|---|---|
| `cmd/gateway/worker.go`（Task 1 交付物） | **未出现在 diff 里** ⇒ 一个字节没动 ✔ |
| `cmd/gateway/main.go`（生产代码） | **未出现在 diff 里** ⇒ 一个字节没动 ✔ |
| `cmd/gateway/worker_test.go`（T49.12 所在文件） | **未出现在 diff 里** ⇒ 一个字节没动（只**复用**它的 `fakeRefresher`/`fakeProber`）✔ |
| `internal/**`、`go.mod`/`go.sum`、`config/**` | 未出现 ✔ |
| `docs/orchestration/deferred-minors.md` | 未出现在本轮 diff 里 ✔（9 条 Minor 已由协调方在 `a8ccc22` 里入册 M582~M590） |
| 卡片 `docs/orchestration/tasks/P4-9.md` | 本轮 diff 里**没有**（工作区里有一处**未提交**的改动，是协调方自己改的，不在本轮评审范围内）✔ |
| 提交方式 | 显式 pathspec（`git show --name-only` 显示两个文件；无 `git add -A` 的痕迹）✔ |

---

## 五、逐条发现（Minor 3 条）

### Minor-1 —— `cmd/gateway/main_test.go:68-87` 与 `cmd/gateway/worker_test.go:37/70`：**跨文件依赖**

`useFakeWorkerDeps` 用的是 `worker_test.go` 里的 `fakeRefresher` / `fakeProber` ⇒ **`main_test.go` 现在依赖 `worker_test.go`** ⇒
将来若删掉/重命名 `worker_test.go`，`main_test.go` 会**编译不过**（会立刻发现，不是静默问题）。
**但这正是方案 Step 4 明确要求的**（「复用 … ⇒ **不许**在 `main_test.go` 里再抄一份」）⇒ **本轮不算缺陷**，只做留痕。

### Minor-2 —— `cmd/gateway/main_test.go:68-87`：**这个缝没有自检（将来可能静默失效）**

`useFakeWorkerDeps` 换的是一个**全局变量的名字**。若将来有人把 `runServe`（`main.go:423`）改成**直接调** `defaultWorkerDeps`、不再经过 `workerDepsFactory` 这个 var ⇒
`useFakeWorkerDeps` 就会**静默失效**（换了一个没人读的变量）⇒ 缝重新打开，而 **T48.17 仍然全绿**（没有任何断言会发现）。
⇒ 建议（**不阻塞本轮**，且**不是**已拍板不做的那两条建议）：在 T48.17 里加一行断言，例如「`runServe` 拿到的 `deps.refresher` 必须是 `*fakeRefresher`」—— 一行即可把「缝开着」变成「红」。
（记录性：本轮范围内做不了 —— 方案 Step 4 明确限定了改动范围。）

### Minor-3 —— `cmd/gateway/main_test.go:78/79`：**两处全局替换并存的结构性前提是「没有 `t.Parallel()`」**

`useFakeWorkerDeps`（main_test.go）与 T49.12 的替换（worker_test.go:875）**都是全局变量替换** ⇒ 它们今天不冲突，**唯一的理由**是全包 `t.Parallel()` 零处。
若将来有人给 `cmd/gateway` 加了 `t.Parallel()`，两处替换就可能**互相踩**（一条用例把全局换成假的，另一条正要用真的）⇒ 偶发、难查。
⇒ 建议（不阻塞）：将来若要引入并行测试，先把这两个接线点改成**按用例传入**（而不是包级 var）。

---

## 六、我自己做的验证（证据）

| # | 验证 | 手法 | 结果 |
|---|---|---|---|
| 1 | diff 包 vs 实际改动 | 程序化比对增删行 | **25 vs 25，逐行一致** ⇒ diff 包可信 ✔ |
| 2 | 改动范围 | `git show --name-only 61345a5` | **恰好 2 个文件**（`main_test.go` + 报告）✔ |
| 3 | 方案 Step 4 代码块 vs 交付 | 去缩进后逐行比对 | **函数体 12 行完全一致**；仅多 1 行说明性注释 ✔ |
| 4 | 生产代码没被碰 | diff 里**无删除行**、`worker.go`/`main.go`/`worker_test.go` 不在文件列表 | ✔ |
| 5 | 索引版 gofmt | `git show :cmd/gateway/main_test.go \| gofmt -d` | **空** ✔ |
| 6 | 全仓 build/vet/test | `env -u OPENAI_* …` | **rc=0 / rc=0 / 26 包全绿** ✔ |
| 7 | 稳定性 | `go test ./cmd/gateway/ -count=5` | **ok**（25.9s）✔ |
| 8 | **探针 A**（风险是真的） | 仓库外副本：`authrefresh.Refresher{BaseURL: 本地 httptest}` + 一个 `need_refresh` 号 | **上游请求数 = 1** ⇒ 风险真实存在 ✔ |
| 9 | **探针 B**（缝关上了） | 副本：装交付的 `useFakeWorkerDeps`，抓出 `runServe` 真正拿到的 deps | 假续期器**被调用 1 次**、**账号 token/状态一个字节没动**、`workerDepsFactory` **已还原** ✔ |
| 10 | **探针 C / C2**（还原） | 副本：比对 `reflect.ValueOf(workerDepsFactory).Pointer()` | 换得掉、还原得回 ✔ |
| 11 | 全包 `t.Parallel()` 扫描 | `grep -rc` | **零处** ⇒ 两处全局替换不并发 ✔ |
| 12 | `runServe` 调用点扫描 | `grep -rn "runServe(" cmd/` | 测试里**只有两处**（T48.17 / T49.12）⇒ **两处都装了假依赖** ✔ |
| 13 | 真实上游默认根 | `internal/auth/auth.go:28` | `Base = "https://auth.openai.com"` ⇒ 探针 A 的结论成立 ✔ |
| 14 | 临时副本清理 | `rm -rf /d/tmp/p49-fix1-review` | **已删**；工作区只有协调方那处未提交的卡片改动 + 本报告 ✔ |

> ⚠️ **所有 go 命令都在剥掉 `OPENAI_*` 环境变量后跑的**。

---

## 七、规格里哪些要求我**没能在 diff 里**验证 / 为什么

| 要求 | 状态 | 原因 |
|---|---|---|
| **「`-race` 下无数据竞争」** | ❌ **未验证** | 本机 **CGO 不可用** ⇒ `go test -race` 报 `-race requires cgo` ⇒ **race detector 跑不了**。我只能人工审：`workerDepsFactory` 的**写**只发生在主测试 goroutine（用例开始处），**读**发生在 `runServe` 启动前的同一 goroutine（`main.go:423` 在 `go func(){…}()` **之前**）⇒ **同一 goroutine 内的顺序** ⇒ 无竞争；唯一跨 goroutine 的是 `runServe` 内部对 `workerDepsFactory` 的读，而它发生在 `go` 语句**之前** ⇒ happens-before 成立。**但这不是工具证明** ⇒ 建议在有 cgo 的机器上补跑一次 `go test ./cmd/gateway/ -race -count=1` |
| 「**方案给的 `useFakeWorkerDeps` 代码块被逐字照抄**」 | ✅ 已验证 | 程序化比对（§1.2）；差异只有 1 行多出的说明性注释 |
| 「**实现者自报的四条自查项**」 | ✅ 独立复核 | ① 改动范围 ✔；② 没有重抄假实现 ✔；③ 没有碰真上游 ✔（探针 B）；④ `t.Cleanup` 还原 ✔（探针 B/C2） |
| 「**上一轮那条 Important 的完整论证**（『库恰好是空的』是隐式前提）」 | ✅ 已复核 | 探针 A 独立复现了「有号 ⇒ 真的打上游」⇒ **前提确实存在过** |
| 「**将来新加一条起 `runServe` 的用例会不会漏装**」 | ⚠️ **无法从 diff 判定** | 这是**将来**的事；本轮只能确认**当下**两条用例都装了。⇒ 已在 Minor-2 记录（建议加一行自检断言） |

---

## 八、结论

- **规格符合性：✅** —— 这一轮就是那条 Important-1 的**最小修法**：只改 `cmd/gateway/main_test.go`，
  只加「一行 import + 一个方案指定的辅助函数 + 一行调用」，**不多做**（没碰生产代码、没重抄假实现、没加 TestMain / 守卫用例）、
  **不少做**（方案 Step 4 要求的两件都做了）；辅助函数体与方案给的代码**逐字一致**。
- **质量结论：Approved** —— 零 Critical、零 Important、3 条 Minor（全是「记录性 / 后续卡再收」级别）。
  缝**真的关上了**（探针 A 证明风险真实、探针 B 证明假依赖生效且账号的 token 一个字节没动）；
  与 T49.12 的全局替换**不互相干扰**（无 `t.Parallel()` ⇒ 顺序执行；各自 `t.Cleanup` 还原；`workerDepsFactory` 在还原后不可能再被读）；
  越界改动为零。

**建议**：本轮**可以合入**；上一轮那条 **Important-1 已消解**，Task 2 的修复循环可以收尾。
3 条 Minor 按 SDD 规则**不进修复循环** ⇒ 建议记入 `docs/orchestration/deferred-minors.md`（接 M582~M590 之后编号），
留给 [X-4] 的整枝评审 triage（Minor-2 可以在 P4-11 或下一张碰 `cmd/gateway` 的卡里顺手做掉 —— 一行断言）。
