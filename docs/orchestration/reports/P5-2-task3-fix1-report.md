# P5-2 Task 3 修复轮 1/5 报告 —— ctx 竞态 / 生产接线零覆盖 / 启动 Unlimited 无护栏

> 卡片:P5-2「主控统一下发并发数与限流规则,各节点热生效」· Task 3 · **修复轮 1/5**
> 需求书:`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-3-fix1-brief.md`
> BASE:`62fccef`(方案第八次订正)· 上一轮交付:`f82541e`(Task 3)
> 分支:`worktree-feature+p2-imgapi-fingerprint-templates`(git worktree)

---

## 1. 状态

**DONE**

- 评审提的三条 Important 全部处理:
  - **I-1**(`ctx` 数据竞态)⇒ 按订正后的方案 §3.8 加 `agentCtx := ctx`;
  - **I-2**(生产接线零覆盖)⇒ 把 agent 配置抽成具名函数 `controlAgentConfig`,并补 **T52.26**;
  - **I-3**(启动 Unlimited 无护栏)⇒ 补 **T52.27**。
- 变异自证 **P52-M15 / P52-M16** 两条:**真红**且**只红在指定的那一条用例上**。
- ⚠️ **P52-M17 自证不了**(它打的是数据竞争,只有 `-race`/TSan 能报,本机没有 gcc)
  ⇒ 如实记录,**没有编假红、没有假装跑过 `-race`**(证据见 §4.3)。
- 六条 Minor **一条都没改**(由协调方登记进 `deferred-minors.md`);唯一例外是 **M-4 的勘误**(§6)。
- `go build ./...` / `go vet ./...` / `go test ./... -count=1` 全绿(30 个有测试的包,FAIL 数 = 0)。

---

## 2. 改了哪些文件

### 2.1 `cmd/gateway/main.go`

| 位置 | 改了什么 |
|---|---|
| L465-485(`runServe` 的 agent 块) | **整块替换**(照抄 brief §2.1):`agent.New(agent.Config{…})` → **`agent.New(controlAgentConfig(parts, logger, o))`**;并新增 **`agentCtx := ctx`**(在**进协程之前**把 ctx 取成值),协程里改成 `a.Run(agentCtx)`。**只改这一块** —— worker 先起、`defer` 顺序、`signal.NotifyContext` 的位置(L499,没挪)、优雅关逻辑**一个字都没动**。 |
| L662-697(新增) | 新增具名函数 **`controlAgentConfig(parts *serverParts, logger *log.Logger, o options) agent.Config`**(照抄 brief §2.2,放在 `applyControlConfig` 上面)。里面是**生产接线真正会用的那个 `agent.Config`**,`ApplyConfig` 回调体照抄上一轮的实现(含两条硬约束的注释)。 |
| L699-733 | `applyControlConfig` 与 `limiterConfigFrom` **一个字都没改**(上一轮就交付对了)。 |
| L602 | `Unlimited: o.rate <= 0 && o.globalRate <= 0` —— **没改**(只是 P52-M16 变异的锚点)。 |

### 2.2 `cmd/gateway/main_test.go`

| 位置 | 改了什么 |
|---|---|
| L1250-1288(新增) | **T52.26** `TestControlAgentConfigAppliesConcurrencyAndLimits`:用 **`controlAgentConfig(parts, logger, o)`** 造出来的那个 `agent.Config`,直接调它的 `ApplyConfig`,断言**并发数**与**限流规则**两条都真的变了。 |
| L1290-1321(新增) | **T52.27** `TestGatewayStartsUnlimited`:启动时(不给任何速率)同一个 key **连发 11 次全部放行**。 |
| — | 其它既有用例与辅助**一个字都没改**。 |

### 2.3 `docs/orchestration/reports/P5-2-task3-report.md`(勘误)

- **只**改了 M9 / M10 / M11 三处的 `cmd/gateway/main.go` sha1(§4.2 / §4.3 / §4.4)+ §4.5 汇总表里那三格,
  从 `a35b7633…6328` 改成正确值 **`1532711c62e0af53768c5640ea2d3c1afafcb7ac`**;
- **只**加了一行勘误说明。**报告的其它内容一个字都没动**
  (`git diff` = 7 insertions / 6 deletions,全部是那 4 处 sha1 + 1 行说明)。

### 2.4 新建

- `docs/orchestration/reports/P5-2-task3-fix1-report.md`(本文件)。

### 2.5 没碰的文件(逐个确认)

`internal/gateway/**`(**一个字节都没改** —— `Unlimited` 上一轮就交付对了)、
`internal/control/**`(含 `internal/control/agent/**`)、`internal/control/master/{registry,protocol}.go`、
`cmd/control/**`、`cmd/gateway/` 里 `main.go` / `main_test.go` **以外**的文件
(⚠️ **`cmd/gateway/worker_test.go` 一个字都没改**)、`internal/pool/**`、`internal/token/**`、
`internal/usage/**`、`internal/imgapi/**`、`internal/register/**`、`internal/auth/**`、`config/**`、
`docs/gateway-ops.md`、`docs/orchestration/tasks/**`、`docs/orchestration/deferred-minors.md`、
`docs/superpowers/plans/**` —— **全部零改动**。

---

## 3. 补的两条用例

### 3.1 T52.26 —— 生产接线真的改了并发数**和**限流规则

**位置**:`cmd/gateway/main_test.go:1257` `TestControlAgentConfigAppliesConcurrencyAndLimits`

**怎么写的**:

```go
	parts, err := buildServer(o, logger)
	...
	baseTarget := parts.Loader.Target()

	cfg := controlAgentConfig(parts, logger, o)
	if cfg.ApplyConfig == nil {
		t.Fatal("生产接线必须带 ApplyConfig 回调")
	}
	if err := cfg.ApplyConfig(control.NodeConfig{
		Concurrency: 4, Rate: 2, Burst: 10, GlobalRate: 5, GlobalBurst: 50,
	}); err != nil {
		t.Fatalf("应用配置: %v", err)
	}
	// ① 并发数真的变了 —— 并发 8 → 4 ⇒ Target() 减半。
	if got := parts.Loader.Target(); got*2 != baseTarget {
		t.Fatalf("并发数没变: Target() = %d,想要 %d(基准 %d 的一半)", got, baseTarget/2, baseTarget)
	}
	// ② 限流规则真的变了 —— 现在会限流了:桶容量 10 ⇒ 抽干之后第 11 次被拒。
	assertBurst(t, parts.Limiter, "k", 10)
```

**断言的是什么**:

- 用的是 **`controlAgentConfig` 造出来的那个 `agent.Config`** —— 那才是生产接线里 agent 真正会调的回调
  (回调体不许在 `runServe` 里另写一份);⇒ **测它等于测生产接线**。
- **并发数**:`parts.Loader.Target()` 的**比值**(8 → 4 ⇒ 减半)。⚠️ **倍数不是导出常量** ⇒ 只用比例断言,
  不写死倍数(与 T52.19 同款写法)。
- **限流规则**:`parts.Limiter` 现在**会限流**了 ⇒ 桶容量 10 ⇒ 抽干之后第 11 次被拒
  (直接复用既有的 `assertBurst(t, parts.Limiter, "k", 10)`)。
- ⚠️ `GlobalBurst` 给了 50(≥ `gateway.MaxImages` = 10)—— 否则 `SetConfig` 会被 `validate()` 拒,
  用例会红在错误的地方。

**怎么让它变红**:**P52-M15**(把 `controlAgentConfig` 的 `ApplyConfig` 回调体改成 `return nil`)
⇒ 实测红(见 §4.1)。⚠️ 这正是上一轮的洞:上一轮 T52.19 用的是**自建 agent**,
把生产回调体改成 `return nil` 它照样全绿 ⇒ **本条把这个洞堵上**。

### 3.2 T52.27 —— 启动时(不给任何速率)不限流

**位置**:`cmd/gateway/main_test.go:1299` `TestGatewayStartsUnlimited`

**怎么写的**:

```go
	o := testOptions(ts)          // ⚠️ rate=0、global_rate=0
	parts, err := buildServer(o, log.New(io.Discard, "", 0))
	...
	if parts.Limiter == nil {
		t.Fatal("buildServer 必须装限流器")
	}
	for i := 0; i < 11; i++ {
		if ok, _ := parts.Limiter.Allow("k", 1); !ok {
			t.Fatalf("启动时不限流 ⇒ 第 %d 次应当放行", i+1)
		}
	}
```

**断言的是什么**:

- `buildServer` 里那一行 `Unlimited: o.rate <= 0 && o.globalRate <= 0` 是「**没给速率 ⇒ 行为与从前完全一致**」
  这条承诺的**唯一实现点** ⇒ 现在有用例钉住它了。
- 同一个 key **连发 11 次全部放行**。⚠️ **为什么是 11**:每调用方的桶容量是 `DefaultPerKeyBurst`
  = `gateway.MaxImages` = **10** ⇒ 有限流时第 11 次必被拒。
- ⚠️ **不用 `assertBurst`**(它是「断言第 N+1 次**被拒**」的)—— 这里要的是「全部放行」。
- ⚠️ **不需要等待**(没有「等配置生效」这一步)⇒ **没有裸 `time.Sleep`**。
- 额外断言 `parts.Limiter != nil` —— 「已装、但不限流」才谈得上「主控后来下发一条也能热装上」。

**怎么让它变红**:**P52-M16**(把 `Unlimited` 的判定写成恒 `false`)⇒ 实测红(见 §4.2)。

---

## 4. 变异自证

> **还原方式**:变异前把 `cmd/gateway/main.go` **拷一份到仓库外**
> (`D:\lingoox_workspace\.p5-2-fix1-mut\clean\cmd\gateway\main.go`),
> 还原时**从那份干净副本拷回**,**没有用 `git checkout --` / `git restore`**;还原后核对 sha1。
> 变异脚本放在**仓库外**(不进提交),没有临时探针文件落在包内。

### 4.1 P52-M15 —— `controlAgentConfig` 的 `ApplyConfig` 回调体改成 `return nil`

- **文件**:`cmd/gateway/main.go`
- **锚点**(代码,逐字,整块):
  ```go
  		ApplyConfig: func(c control.NodeConfig) error {
  			if err := applyControlConfig(parts, c); err != nil {
  				return err
  			}
  			logger.Printf("控制面: 已应用配置(并发=%d 每调用方速率=%g 全局速率=%g)", c.Concurrency, c.Rate, c.GlobalRate)
  			return nil
  		},
  ```
- **锚点命中数**:**1**
- **改前 → 改后**:
  ```go
  		ApplyConfig: func(c control.NodeConfig) error {
  			if err := applyControlConfig(parts, c); err != nil {
  				return err
  			}
  			logger.Printf("控制面: 已应用配置(并发=%d 每调用方速率=%g 全局速率=%g)", c.Concurrency, c.Rate, c.GlobalRate)
  			return nil
  		},
  ```
  ⇒
  ```go
  		ApplyConfig: func(c control.NodeConfig) error {
  			return nil
  		},
  ```
  ⚠️ **编译通过**(已实测 `go build ./...` exit=0)—— Go 允许函数参数未使用,
  所以 `c` 与 `parts` 不会变成「未使用变量」⇒ **不是假红**。
- **跑出来的失败输出**:
  ```
  === RUN   TestControlAgentConfigAppliesConcurrencyAndLimits
      main_test.go:1284: 并发数没变: Target() = 24,想要 12(基准 24 的一半)
  --- FAIL: TestControlAgentConfigAppliesConcurrencyAndLimits (0.18s)
  FAIL
  FAIL	gptrgtry/cmd/gateway	0.415s
  ```
- **全仓跑的结果**:`--- FAIL: TestControlAgentConfigAppliesConcurrencyAndLimits` **仅此一条**
  ⇒ **只红在 T52.26**。
  (T52.19 仍绿:它用的是**自建 agent** + **自建回调** ⇒ 碰不到生产回调 —— 这正是 I-2 说的洞。)
- **还原后 sha1**:`342193fdccfc2a2c22e779adc2ef4c103bffab42`(变异前同值 ✓)

### 4.2 P52-M16 —— `buildServer` 里 `Unlimited` 的判定恒 `false`

- **文件**:`cmd/gateway/main.go`
- **锚点**(代码,逐字):`Unlimited:   o.rate <= 0 && o.globalRate <= 0,`
- **锚点命中数**:**1**(锚在 `Unlimited:` 这个前缀上 ⇒ **不会**命中上面那行提到同样表达式的注释)
- **改前 → 改后**:
  ```go
  		Unlimited:   o.rate <= 0 && o.globalRate <= 0,
  ```
  ⇒
  ```go
  		Unlimited:   false,
  ```
  ⚠️ **编译通过**(已实测 `go build ./...` exit=0)—— `o.rate` / `o.globalRate` 还在
  `LimiterConfig` 字面量里(`PerKeyRate: o.rate` / `GlobalRate: o.globalRate`)⇒ **不会**变成未使用变量。
- **跑出来的失败输出**:
  ```
  === RUN   TestGatewayStartsUnlimited
      main_test.go:1318: 启动时不限流 ⇒ 第 11 次应当放行
  --- FAIL: TestGatewayStartsUnlimited (0.17s)
  FAIL
  FAIL	gptrgtry/cmd/gateway	0.394s
  ```
- **全仓跑的结果**:`--- FAIL: TestGatewayStartsUnlimited` **仅此一条** ⇒ **只红在 T52.27**。
- **还原后 sha1**:`342193fdccfc2a2c22e779adc2ef4c103bffab42`(变异前同值 ✓)

### 4.3 P52-M17 —— ⚠️ **本条无法自证,靠代码审查**

**如实说明**:这条变异打的是**数据竞争**(Go 内存模型意义上的 data race),
而**数据竞争没有「红」的用例** —— 只有 `-race`(TSan)能报出来,
**本机没有 gcc ⇒ `go test -race` 跑不了**。

**证据 1 —— `-race` 确实跑不了(真实输出,两条都试过)**:

```
$ go test -race ./cmd/gateway/ -run TestGatewayStartsUnlimited -count=1
go: -race requires cgo; enable cgo by setting CGO_ENABLED=1

$ CGO_ENABLED=1 go test -race ./cmd/gateway/ -run TestGatewayStartsUnlimited -count=1
# runtime/cgo
cgo: C compiler "gcc" not found: exec: "gcc": executable file not found in %PATH%
FAIL	gptrgtry/cmd/gateway [build failed]
```

**证据 2 —— 把这条变异真的打上去,全仓仍然全绿**(⇒ 证明「没有可用的『红』用例」,不是我不写):

- **文件**:`cmd/gateway/main.go`
- **锚点**(代码,逐字):
  ```go
  		agentCtx := ctx
  		go func() {
  			// ⚠️ **Run 在 ctx 取消时返回** —— 停机时它自己会退出。
  			if err := a.Run(agentCtx); err != nil && !errors.Is(err, context.Canceled) {
  ```
- **锚点命中数**:**1**
- **改前 → 改后**(删掉 `agentCtx := ctx`,改回 `a.Run(ctx)`):
  ```go
  		agentCtx := ctx
  		go func() {
  			// ⚠️ **Run 在 ctx 取消时返回** —— 停机时它自己会退出。
  			if err := a.Run(agentCtx); err != nil && !errors.Is(err, context.Canceled) {
  ```
  ⇒
  ```go
  		go func() {
  			// ⚠️ **Run 在 ctx 取消时返回** —— 停机时它自己会退出。
  			if err := a.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
  ```
- **实测结果**:`go build ./...` **编译通过**;`go test ./... -count=1` ⇒
  **ok 包数 = 30 / FAIL 数 = 0** ⇒ **一条用例都没红**。
  ⇒ **本条没有任何「红」的用例可用**;**没有编造一条假的红用例,也没有假装跑过 `-race`**。
- **还原后 sha1**:`342193fdccfc2a2c22e779adc2ef4c103bffab42`(变异前同值 ✓)

**代码审查 —— 我核对了哪几行**:

| 行号 | 内容 | 为什么是对的 |
|---|---|---|
| `cmd/gateway/main.go:478` | `agentCtx := ctx` | **在进协程之前**把 ctx **取成值** ⇒ 闭包捕获的是 `agentCtx` 这个**新变量**(不是 `ctx` 那个会被重新赋值的变量)。 |
| `cmd/gateway/main.go:481` | `if err := a.Run(agentCtx); …` | 协程里读的是 `agentCtx` ⇒ 与 L499 那次对 `ctx` 的重新赋值**无关** ⇒ **没有并发读写同一个变量** ⇒ 不构成 data race。 |
| `cmd/gateway/main.go:499` | `ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)` | `stop` 是**新变量** ⇒ `ctx` 是**重新赋值**(不是新声明)⇒ 这正是原来竞态的根源。现在**没有任何 goroutine 再读 `ctx`**(worker 那边在 `cmd/gateway/worker.go:227` 用 `workerCtx, cancel := context.WithCancel(ctx)` **派生了一份**,也是进协程之前取的值)⇒ 这条重新赋值**不再与任何 goroutine 并发**。 |
| `cmd/gateway/worker.go:227` | `workerCtx, cancel := context.WithCancel(ctx)` | **对照组**:worker 那边本来就是「进协程之前派生一份」⇒ 本轮把 agent 这边改成同一写法。 |

⇒ **结论**:本条**靠代码审查**判定为已修复;**没有**用 `-race` 声称过任何结论。
⚠️ 本机上**任何**并发正确性结论都受此限制(见 §7 顾虑)。

### 4.4 三条变异汇总

| # | 变异点 | 锚点命中数 | 红在 | 别的用例红了吗 | 还原后 sha1 |
|---|---|---|---|---|---|
| P52-M15 | `controlAgentConfig` 的 `ApplyConfig` 回调体 `return nil` | 1 | **T52.26** | 没有 | `342193fd…fab42` ✓ |
| P52-M16 | `Unlimited` 的判定恒 `false` | 1 | **T52.27** | 没有 | `342193fd…fab42` ✓ |
| P52-M17 | 删掉 `agentCtx := ctx` | 1 | ⚠️ **无法自证**(全仓 30 包仍全绿;`-race` 跑不了) | —— | `342193fd…fab42` ✓ |

⚠️ P52-M15 / M16 **没有一次编译失败、也没有一次 panic** —— 全是「用例断言失败」的**真红**。
⚠️ P52-M17 如实记为**无法自证**。

---

## 5. 验收命令的真实输出

命令(全部剥掉 `OPENAI_*` 环境变量,免得真去 `auth.openai.com` 换 token):

```bash
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go build ./...
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go vet ./...
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go test ./... -count=1
```

### 5.1 `go build ./...`

```
build exit=0
```

(无任何输出 ⇒ 编译通过。)

### 5.2 `go vet ./...`

```
vet exit=0
```

(无任何输出 ⇒ vet 通过。)

### 5.3 `go test ./... -count=1`

```
ok  	gptrgtry/cmd/control	3.572s
ok  	gptrgtry/cmd/gateway	5.363s
ok  	gptrgtry/cmd/regtest	0.655s
ok  	gptrgtry/internal/auth	0.270s
ok  	gptrgtry/internal/browserfp	0.670s
ok  	gptrgtry/internal/cliconf	0.731s
ok  	gptrgtry/internal/control	0.745s
ok  	gptrgtry/internal/control/agent	2.717s
ok  	gptrgtry/internal/control/master	2.961s
ok  	gptrgtry/internal/fingerprint	0.690s
ok  	gptrgtry/internal/gateway	0.365s
ok  	gptrgtry/internal/httpclient	0.949s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.949s
ok  	gptrgtry/internal/mailbox	2.098s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.681s
ok  	gptrgtry/internal/pool	5.484s
ok  	gptrgtry/internal/pool/authrefresh	0.216s
ok  	gptrgtry/internal/pool/errmap	0.766s
ok  	gptrgtry/internal/pool/imgquota	0.280s
ok  	gptrgtry/internal/pool/sqlite	3.391s
ok  	gptrgtry/internal/prooftoken	0.968s
ok  	gptrgtry/internal/proxy	0.187s
ok  	gptrgtry/internal/register	0.339s
ok  	gptrgtry/internal/sentinel	0.370s
ok  	gptrgtry/internal/so	0.559s
ok  	gptrgtry/internal/token	1.634s
ok  	gptrgtry/internal/totp	0.496s
ok  	gptrgtry/internal/turnstile	0.919s
ok  	gptrgtry/internal/usage	1.609s
ok  	gptrgtry/internal/util	0.620s
```

- **有测试的包:30 个**(`ok` 行数 = 30);另有 **2 个包** `[no test files]`;**FAIL 数 = 0**。

### 5.4 格式检查(看**索引**,`core.autocrlf=true`)

```bash
git show :cmd/gateway/main.go      | gofmt -d   # 空
git show :cmd/gateway/main_test.go | gofmt -d   # 空
```

两个文件**全部为空** ⇒ 干净。**没有对全仓库跑 `gofmt -w`**。

---

## 6. 上一轮报告的勘误(M-4)

`docs/orchestration/reports/P5-2-task3-report.md` 的 §4.2 / §4.3 / §4.4 / §4.5 里,
`cmd/gateway/main.go` 的「还原后 sha1」原来写的是 `a35b76335466e85fbf84f491f86f879230ba6328`
—— **那个值对不上交付的文件**。

- **正确值**:`1532711c62e0af53768c5640ea2d3c1afafcb7ac`
  (本轮开工时核对:工作区版与索引版 sha1 **同值**)。
- **为什么上一轮会写错**:上一轮做变异自证时,「变异前的干净副本」是在**最后一次改动之前**拷的;
  之后又补了一处(在 `defer parts.Close()` 后面加回一个空行)⇒ 副本比交付物旧 ⇒ 记录的 sha1 是旧值的。
- **本轮只改了**:那 3 处 sha1 + §4.5 汇总表里对应的 3 格,并**加了一行勘误说明**。
  报告的其它内容**一个字都没动**(`git diff` = 7 insertions / 6 deletions,全部是上述内容)。

---

## 7. 顾虑

1. ⚠️ **P52-M17 只能靠代码审查** —— 本机没有 gcc ⇒ `-race`(TSan)不可用(§4.3 贴了真实报错)。
   ⇒ **I-1 这条修复没有工具背书**,只有「代码读起来对」+「worker 那边本来就是同一写法」这一条旁证。
   如果上线环境能跑 `-race`,建议在那边补跑一次 `go test -race ./cmd/gateway/...`。
2. ⚠️ **本机没有 gcc ⇒ 任何并发正确性结论都受限**(不只是这一条)。本轮**没有引入新的并发原语**
   (`agentCtx := ctx` 只是取值,不加锁、不加 channel)。
3. **T52.26 断言的是「生产接线的回调体」,不是「整个 `runServe` 的装配过程」** ——
   `runServe` 里 `agent.New(controlAgentConfig(parts, logger, o))` 这一行本身仍然只有「编译过」的保障
   (它要真跑起来需要 `-control-master` + 真主控,属于 T52.19/T52.20 的覆盖范围)。
   ⇒ **「`runServe` 用的是 `controlAgentConfig` 而不是别的」这件事,目前靠代码审查保证**
   (就一行:`cmd/gateway/main.go:468`)。
4. **T52.27 断言「不限流」的方式是「连发 11 次都放行」** —— 它钉的是「桶容量 10 的默认值下第 11 次必被拒」
   这个事实;若将来 `DefaultPerKeyBurst` 改了(例如改成 20),这条用例会**失去牙**
   ⇒ 需要同步把 11 改成 `gateway.MaxImages + 1`。当前 `DefaultPerKeyBurst = MaxImages`(=10),
   所以 11 是对的;**这条依赖关系已写进用例注释**。
5. **上一轮的六条 Minor 一条都没动**(M-1~M-6,由协调方登记进 `deferred-minors.md`)。
   其中 **M-6**(T52.20 对「不限流规则变化」的覆盖偏弱)按 brief 的说法**已由本轮的 T52.27 补上**。
6. **本轮没有改动 `internal/gateway/**`** ⇒ 上一轮交付的 `Unlimited` 语义与测试**原样保留**。
