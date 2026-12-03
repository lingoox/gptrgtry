# P5-2 Task 3 报告 —— 配置下发热生效 + 挂进 `cmd/gateway serve`

> 卡片:P5-2「主控统一下发并发数与限流规则,各节点热生效」· 第 3 块(Task 3)
> 需求书:`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-3-brief.md`
> 分支:`worktree-feature+p2-imgapi-fingerprint-templates`(git worktree)

---

## 1. 状态

**DONE**

- 六条用例 T52.17~T52.22 全绿;
- 四条变异自证 P52-M8 / M9 / M10 / M11 全部**红在指定的那一条用例上**,且**只红那一条**;
- `go build ./...` / `go vet ./...` / `go test ./... -count=1` 全绿(30 个有测试的包,FAIL 数 = 0);
- 只改了 brief §7 允许的 5 个源文件 + 新建本报告;`internal/control/**`、`internal/pool/**`
  一个字节都没碰。

---

## 2. 改了哪些文件

### 2.1 `internal/gateway/limiter.go`(+22 行)

| 位置 | 改了什么 |
|---|---|
| L63-72 | `LimiterConfig` 新增字段 `Unlimited bool`(带中文注释:为什么需要「已装、但不限流」这个状态、它与 nil 限流器的区别)。 |
| L153-160 | `validate()` **第一行**加 `if c.Unlimited { return nil }` —— 提前放行。**为什么**:不限流时桶容量填的是默认值(不会 < `MaxImages`),但调用方可能传了别的 burst(例如 `-burst=2` 不带 `-rate`)⇒ 从前**不装**限流器、根本不校验 ⇒ 现在装了 ⇒ 若还校验就把「以前能起」变成「起不来」⇒ 回归。 |
| L187-190 | `Allow()` 里 `l.mu.Lock()` 之后加 `if l.cfg.Unlimited { return true, 0 }` —— 不限流直接放行(与 `l == nil` 的行为一致)。 |

### 2.2 `internal/gateway/limiter_test.go`(+50 行)

- 新增 **T52.17** `TestLimiterUnlimitedAllowsThenSetConfigLimits`(L519)。

### 2.3 `cmd/gateway/main.go`(+180/-36 行)

| 位置 | 改了什么 |
|---|---|
| import | 新增 `gptrgtry/internal/control`(用 `control.NodeConfig`)与 `gptrgtry/internal/control/agent`(用 `agent.New` / `agent.Config`)。 |
| L147-158 | `options` 新增四个字段:`controlMaster` / `controlNodeID` / `controlSecret` / `controlInterval`(各带中文注释)。 |
| L311-318 | `registerFlags` 新增四个开关:`-control-master` / `-control-node-id` / `-control-secret` / `-control-interval`。 |
| L440-458 | `runServe`:`buildServer` 的返回值改成 `parts`;`defer parts.Close()`;`workerDepsFactory(poolStore)` → **`workerDepsFactory(parts.Pool)`**;`Handler: handler` → **`Handler: parts.Handler`**。**只改了这两处**,worker 起的顺序、defer 顺序、优雅关逻辑一个字未动。 |
| L465-505 | `runServe` 里 `srv := &http.Server{…}` **之前**内嵌 agent:`if o.controlMaster != "" { a, err := agent.New(agent.Config{…}); go a.Run(ctx) }`。`ApplyConfig` 回调调**真的** `applyControlConfig(parts, c)`,回调注释里写明了两条硬约束(**不许回调进 agent 的 `Register`/`Heartbeat`** —— 那是持 `applyMu` 时回调进去 ⇒ 同 goroutine 自死锁;**必须快速返回、不要阻塞**)。 |
| L536-548 | 新增 `serverParts` 结构体(`Handler` / `Pool` / `Loader` / `Limiter` / `Close`)。 |
| L549-682 | `buildServer` 的签名改成 `func buildServer(o options, logger *log.Logger) (*serverParts, error)`;内部 11 处 `return nil, nil, nil, err` 改成 `return nil, err`;末尾改成 `return &serverParts{Handler: gw, Pool: poolStore, Loader: loader, Limiter: lim, Close: closeAll}, nil`。 |
| L604-627 | 限流器改成**总是装**(删掉了原来的 `var lim *gateway.Limiter` + `if o.rate > 0 \|\| o.globalRate > 0`):`Unlimited: o.rate <= 0 && o.globalRate <= 0`。**为什么**:限流器是构造时注入的 ⇒ 不装就永远装不上 ⇒ 主控后来下发一条规则只能重启 ⇒ 违背本卡的结果。 |
| L682-700 | 新增 `applyControlConfig(p *serverParts, c control.NodeConfig) error`:**先 `SetConfig`(会失败)后 `SetConcurrency`** ⇒ 限流规则被拒 ⇒ 整份配置不生效(不许半改半留)。注释里写明 `SetConcurrency(n<=0)` 视为 1。 |
| L702-717 | 新增 `limiterConfigFrom(c control.NodeConfig) gateway.LimiterConfig`:**速率 0 ⇒ 翻译成 `Unlimited`**(否则零值会被填成默认 1.0 张/秒)。 |

### 2.4 `cmd/gateway/main_test.go`(+434/-6 行)

- **只改调用点**(3 处,未动其它任何断言):
  - L247-252 `buildTestServer`:`h, _, closeAll, err := buildServer(...)` → `parts, err := buildServer(...)`,`return parts.Handler, parts.Close`;
  - L457 `if _, _, _, err := buildServer(...)` → `if _, err := buildServer(...)`;
  - L467 同上。
- **新增用例与辅助**(L829-1248):
  - T52.18 `TestControlZeroRateBecomesUnlimited`(L942);
  - T52.19 `TestControlPlaneAppliesConfigHot`(L966,端到端);
  - T52.20 `TestGatewayWithoutControlMasterBehavesAsBefore`(L1077);
  - T52.21 `TestControlSecretNeverLeaks`(L1137);
  - T52.22 `TestRejectedLimitRuleLeavesWholeConfigUnapplied`(L1214);
  - 辅助:`writeControlRules` / `waitUntil` / `observeQuiet` / `assertBurst` / `limiterAllowsCost` / `postImageAt`。

### 2.5 `cmd/gateway/worker_test.go`(+4/-3 行)

- **只改 `buildServer` 的调用点**(L811-819):`_, store, closeAll, err := buildServer(...)` → `parts, err := buildServer(...)`;`defer closeAll()` → `defer parts.Close()`;`store := parts.Pool`。**该文件的其它任何断言一个字都没改。**

### 2.6 新建

- `docs/orchestration/reports/P5-2-task3-report.md`(本文件)。

### 2.7 没碰的文件(逐个确认)

`internal/control/**`(含 `internal/control/agent/**`)、`internal/pool/**`(含 `internal/pool/loader.go`)、
`internal/gateway/` 里 `limiter.go` / `limiter_test.go` 以外的文件、`cmd/control/**`、
`cmd/gateway/` 里 `main.go` / `main_test.go` / `worker_test.go` 以外的文件、
`internal/token/**`、`internal/usage/**`、`internal/imgapi/**`、`internal/register/**`、`internal/auth/**`、
`config/**`、`docs/gateway-ops.md`、`docs/orchestration/tasks/**`、`docs/orchestration/deferred-minors.md`、
`docs/superpowers/plans/**` —— **全部零改动**(`git status` 只有 5 个 M + 1 个新增报告)。

---

## 3. 用例表(T52.17~T52.22)

| 用例 | 位置 | 断言的是什么 | 怎么让它变红(实测过的变异) |
|---|---|---|---|
| **T52.17**<br>`TestLimiterUnlimitedAllowsThenSetConfigLimits` | `internal/gateway/limiter_test.go:519` | ① `NewLimiter(LimiterConfig{Unlimited:true, PerKeyBurst:2})` **不报错**(validate 提前放行);② Unlimited 的限流器连放行 **100 次**(假时钟不推进 ⇒ 桶一点都补不上 ⇒ 只要短路没了,第 11 次就会被拒);③ `SetConfig` 改成有限流之后**开始限流**(放行 10 次,第 11 次被拒)。 | **P52-M8**:删掉 `Allow` 里的 `if l.cfg.Unlimited { return true, 0 }` ⇒ 实测第 11 次被拒 ⇒ 红。 |
| **T52.18**<br>`TestControlZeroRateBecomesUnlimited` | `cmd/gateway/main_test.go:942` | ① `limiterConfigFrom(NodeConfig{Rate:0, GlobalRate:0}).Unlimited == true`(**翻译**本身);② 用它造的限流器连放行 `gateway.MaxImages` 次(**只到 MaxImages** —— 再多就变成在测 T52.17 的短路,两条用例各钉各的)。 | **P52-M9**:把 `cfg.Unlimited = true` 改成 `false` ⇒ 实测 `Unlimited:false` ⇒ 红。 |
| **T52.19**<br>`TestControlPlaneAppliesConfigHot` | `cmd/gateway/main_test.go:966` | **端到端**:真主控(`master.NewServer` + `master.WithConfigStore`,规则文件在 `t.TempDir()`)+ 真 `agent.New` + 真 `buildServer` 造出的 `parts`,`ApplyConfig` 回调调**真的** `applyControlConfig(parts, c)`。断言:改规则文件前后,**并发数真的变了**(`parts.Loader.Target()` 按**比例**:8→4 减半、4→16 翻倍;倍数不是导出常量,不写死),**限流规则真的变了**(桶容量 10 ⇒ 抽干后第 11 次被拒;桶容量 20 ⇒ 换 key 能连放行 20 次)。 | **P52-M10**:`applyControlConfig` 里不调 `SetConcurrency` ⇒ 实测并发数永远不变 ⇒ 红。 |
| **T52.20**<br>`TestGatewayWithoutControlMasterBehavesAsBefore` | `cmd/gateway/main_test.go:1077` | 不给 `-control-master` ⇒ ① `o.controlMaster == ""`(给了就有、不给就没有,走**真的** `parseCommand`);② 网关照常起来、**真请求返回 200**(行为与从前一致);③ **主控一次都不该被访问**(主控侧计访问次数,`observeQuiet` 有界观察窗口内始终为 0)。 | 把 `runServe` 里的 `if o.controlMaster != ""` 去掉(总是建 agent)⇒ 主控被访问 ⇒ 红(实测:agent 注册请求会打进来)。 |
| **T52.21**<br>`TestControlSecretNeverLeaks` | `cmd/gateway/main_test.go:1137` | 节点注册密钥(`test-control-secret`)**一个字都不许**进:① agent 的**错误文本**(主控一律回 401,逼它走错误路径);② **请求体**(metrics 在里头 —— 密钥只该在请求头里);③ 网关的**日志**(`runServe` 的 stderr,等 agent 报出第一次错之后再查一遍、退出后再查一遍)。 | 把密钥拼进任何一条错误文本 / 日志 / 请求体 ⇒ 实测红(用 `strings.Contains` 卡)。 |
| **T52.22**<br>`TestRejectedLimitRuleLeavesWholeConfigUnapplied` | `cmd/gateway/main_test.go:1214` | 下发的限流规则被拒(桶容量 1 < `MaxImages`)⇒ ① `applyControlConfig` **返回错误**;② **并发数一个字节都不许改**(`parts.Loader.Target()` 与拒绝前相同);③ 限流规则还是上一份(桶容量 10 ⇒ 第 11 次被拒)。 | **P52-M11**:把 `SetConfig` 与 `SetConcurrency` 两句**换位置**(不是删掉其中一句)⇒ 实测「限流规则被拒时并发数也变了(48 -> 96)⇒ 半改半留」⇒ 红。 |

### 3.1 T52.19「怎么等配置生效」(不许裸 `time.Sleep`)

- **等待手段**:自写的 `waitUntil(t, timeout, what, cond)` —— `time.NewTicker(10ms)` + `time.After(timeout)` 两个通道 `select`,**带 deadline 的轮询**;另有 `observeQuiet(t, window, what, cond)` 给「不该发生的事」用。**全仓新增代码里没有裸 `time.Sleep`**(复用到的 `waitForAddr` 是既有代码,里面是 `time.Sleep(10ms)` 的轮询,不是本次新增)。
- **等的是什么**:
  1. 规则文件写好后**直接调 `master.ConfigStore.Reload()`**(不等主控的定时器)⇒ 版本号 +1;
  2. agent 的心跳把新版本带回来 ⇒ `ApplyConfig` ⇒ `applyControlConfig`;
  3. 用带 deadline 的轮询等**限流规则先生效**、**并发数后生效**(见下),再断言。
- **为什么「先等限流、再等并发」**:`applyControlConfig` 里两句话的先后(限流在前)是有意为之,但用例**不依赖这个顺序** ——
  先等限流、后等并发,两种顺序下都成立 ⇒ 不会因顺序不同而误红(否则 P52-M11 会把 T52.19 也带红)。
- **限流侧的探针**:用**每次都换新 key** 的探测(被拒不扣令牌 ⇒ 无副作用、可反复轮询):
  第一份配置桶容量 10 ⇒ 代价 15 的请求被拒;第二份配置桶容量 20 ⇒ 代价 15 的请求放行。
  断言用的桶则是**新 key**(`k1` / `k2`)—— 同一个 key 的桶是接着上次算的。
- **心跳间隔**:主控的 `Options.HeartbeatInterval` 给 **10ms** ⇒ 主控回的 `heartbeat_interval_seconds` 是 0 ⇒ agent 沿用它自己的本地 10ms ⇒ 用例不用干等一个心跳周期(实测整条用例 ~0.2s)。
- **抗 flaky**:所有等待的 deadline 都是 30s(机器越慢越不容易误红);断言一律放在「等到生效之后」。

---

## 4. 变异自证(P52-M8 / M9 / M10 / M11)

> **还原方式**:变异前把 `internal/gateway/limiter.go` 与 `cmd/gateway/main.go` **拷一份到仓库外**
> (`D:\lingoox_workspace\.p5-2-task3-mut\clean\`),还原时**从那份干净副本拷回**,
> **没有用 `git checkout --` / `git restore`**;还原后核对 sha1。
> 变异脚本放在**仓库外**(不进提交),临时探针未进任何包。

### 4.1 P52-M8 —— `Limiter.Allow` 里去掉 `Unlimited` 的短路

- **文件**:`internal/gateway/limiter.go`
- **锚点**(代码,逐字):
  ```go
  	if l.cfg.Unlimited {
  		return true, 0
  	}
  ```
- **锚点命中数**:**1**
- **改前 → 改后**:
  ```go
  	// ⚠️ **不限流直接放行** —— 与 l == nil 的行为一致(见上面的 nil 检查)。
  	if l.cfg.Unlimited {
  		return true, 0
  	}
  ```
  ⇒(整块删除)
  ```go
  	// ⚠️ **不限流直接放行** —— 与 l == nil 的行为一致(见上面的 nil 检查)。
  ```
- **跑出来的失败输出**:
  ```
  === RUN   TestLimiterUnlimitedAllowsThenSetConfigLimits
      limiter_test.go:539: Unlimited 的限流器第 11 次就拒了(桶不该被抽干)
  --- FAIL: TestLimiterUnlimitedAllowsThenSetConfigLimits (0.00s)
  FAIL
  FAIL	gptrgtry/internal/gateway	0.227s
  ```
- **全仓跑的结果**:`--- FAIL: TestLimiterUnlimitedAllowsThenSetConfigLimits` **仅此一条**,
  其余 29 个有测试的包全绿 ⇒ **只红在 T52.17**。
- **还原后 sha1**:`9cdf023327621ff9cb7496f28b14285c87436d51`(变异前同值 ✓)

### 4.2 P52-M9 —— `limiterConfigFrom` 里不把「速率 0」翻译成 `Unlimited`

- **文件**:`cmd/gateway/main.go`
- **锚点**(代码,逐字):`cfg.Unlimited = true`
- **锚点命中数**:**1**
- **改前 → 改后**:
  ```go
  	if c.Rate <= 0 && c.GlobalRate <= 0 {
  		cfg.Unlimited = true
  	}
  ```
  ⇒
  ```go
  	if c.Rate <= 0 && c.GlobalRate <= 0 {
  		cfg.Unlimited = false
  	}
  ```
- **跑出来的失败输出**:
  ```
  === RUN   TestControlZeroRateBecomesUnlimited
      main_test.go:945: 速率 0 应当翻译成 Unlimited,得到 gateway.LimiterConfig{PerKeyRate:0, PerKeyBurst:0, GlobalRate:0, GlobalBurst:0, MaxBuckets:0, IdleTTL:0, Unlimited:false}
  --- FAIL: TestControlZeroRateBecomesUnlimited (0.00s)
  FAIL
  ```
- **全仓跑的结果**:`--- FAIL: TestControlZeroRateBecomesUnlimited` **仅此一条** ⇒ **只红在 T52.18**。
- **还原后 sha1**:`1532711c62e0af53768c5640ea2d3c1afafcb7ac`(变异前同值 ✓)

### 4.3 P52-M10 —— `cmd/gateway` 的 ApplyConfig 链路里**不调** `SetConcurrency`

- **文件**:`cmd/gateway/main.go`
- **锚点**(代码,逐字):`p.Loader.SetConcurrency(c.Concurrency)`
- **锚点命中数**:**1**
- **改前 → 改后**:
  ```go
  	if err := p.Limiter.SetConfig(limiterConfigFrom(c)); err != nil {
  		return err
  	}
  	p.Loader.SetConcurrency(c.Concurrency)
  	return nil
  ```
  ⇒
  ```go
  	if err := p.Limiter.SetConfig(limiterConfigFrom(c)); err != nil {
  		return err
  	}
  	return nil
  ```
  ⚠️ 变异点是 **ApplyConfig 的实现体**(`applyControlConfig` —— 它就是 `ApplyConfig` 回调调的那个函数),
  不是把回调整个删掉。
- **跑出来的失败输出**:
  ```
  === RUN   TestControlPlaneAppliesConfigHot
      main_test.go:1038: 等「第一份配置的并发数生效(减半)」超时(30s)
  --- FAIL: TestControlPlaneAppliesConfigHot (30.08s)
  FAIL
  ```
- **全仓跑的结果**:`--- FAIL: TestControlPlaneAppliesConfigHot` **仅此一条** ⇒ **只红在 T52.19**。
  (T52.22 仍绿:并发数**从来没变过**,「不许变」自然满足。)
- **还原后 sha1**:`1532711c62e0af53768c5640ea2d3c1afafcb7ac`(变异前同值 ✓)

### 4.4 P52-M11 —— `applyControlConfig` 里**先改并发、后设限流**(顺序反了)

- **文件**:`cmd/gateway/main.go`
- **锚点**(代码,逐字,两行一起):
  ```go
  	if err := p.Limiter.SetConfig(limiterConfigFrom(c)); err != nil {
  		return err
  	}
  	p.Loader.SetConcurrency(c.Concurrency)
  ```
- **锚点命中数**:**1**
- **改前 → 改后**(⚠️ **换位置**,不是删掉其中一句):
  ```go
  	if err := p.Limiter.SetConfig(limiterConfigFrom(c)); err != nil {
  		return err
  	}
  	p.Loader.SetConcurrency(c.Concurrency)
  ```
  ⇒
  ```go
  	p.Loader.SetConcurrency(c.Concurrency)
  	if err := p.Limiter.SetConfig(limiterConfigFrom(c)); err != nil {
  		return err
  	}
  ```
- **跑出来的失败输出**:
  ```
  === RUN   TestRejectedLimitRuleLeavesWholeConfigUnapplied
      main_test.go:1244: 限流规则被拒时并发数也变了(48 -> 96)⇒ 半改半留
  --- FAIL: TestRejectedLimitRuleLeavesWholeConfigUnapplied (0.17s)
  FAIL
  ```
- **全仓跑的结果**:`--- FAIL: TestRejectedLimitRuleLeavesWholeConfigUnapplied` **仅此一条** ⇒ **只红在 T52.22**。
  (T52.19 仍绿:两份配置都合法 ⇒ 两句都执行 ⇒ 结果一样。)
- **还原后 sha1**:`1532711c62e0af53768c5640ea2d3c1afafcb7ac`(变异前同值 ✓)

### 4.5 四条变异汇总

| # | 变异点 | 锚点命中数 | 红在 | 别的用例红了吗 | 还原后 sha1 |
|---|---|---|---|---|---|
| P52-M8 | `Allow` 去掉 `Unlimited` 短路 | 1 | T52.17 | 没有 | `9cdf0233…36d51` ✓ |
| P52-M9 | `limiterConfigFrom` 不翻译 `Unlimited` | 1 | T52.18 | 没有 | `1532711c…cb7ac` ✓ |
| P52-M10 | ApplyConfig 链路不调 `SetConcurrency` | 1 | T52.19 | 没有 | `1532711c…cb7ac` ✓ |
| P52-M11 | `applyControlConfig` 顺序反了 | 1 | T52.22 | 没有 | `1532711c…cb7ac` ✓ |

> ⚠️ **勘误(修复轮 1/5 补记,M-4)**:上面 M9 / M10 / M11 那三处 `cmd/gateway/main.go` 的 sha1 **写错了**(原写 `a35b7633…6328`);**交付文件的正确值是 `1532711c62e0af53768c5640ea2d3c1afafcb7ac`**(2026-12-04 由修复轮 1/5 核对工作区与索引的 sha1 后更正)。
⚠️ 四条变异**没有一次编译失败、也没有一次 panic** —— 全是「用例断言失败」的**真红**。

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
exit=0
```

(无任何输出 ⇒ 编译通过。)

### 5.2 `go vet ./...`

```
exit=0
```

(无任何输出 ⇒ vet 通过。)

### 5.3 `go test ./... -count=1`

```
ok  	gptrgtry/cmd/control	3.449s
ok  	gptrgtry/cmd/gateway	5.503s
ok  	gptrgtry/cmd/regtest	0.594s
ok  	gptrgtry/internal/auth	0.263s
ok  	gptrgtry/internal/browserfp	0.701s
ok  	gptrgtry/internal/cliconf	0.741s
ok  	gptrgtry/internal/control	0.760s
ok  	gptrgtry/internal/control/agent	2.159s
ok  	gptrgtry/internal/control/master	2.546s
ok  	gptrgtry/internal/fingerprint	0.696s
ok  	gptrgtry/internal/gateway	0.344s
ok  	gptrgtry/internal/httpclient	0.929s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.637s
ok  	gptrgtry/internal/mailbox	1.686s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.682s
ok  	gptrgtry/internal/pool	5.472s
ok  	gptrgtry/internal/pool/authrefresh	0.287s
ok  	gptrgtry/internal/pool/errmap	0.811s
ok  	gptrgtry/internal/pool/imgquota	0.282s
ok  	gptrgtry/internal/pool/sqlite	3.015s
ok  	gptrgtry/internal/prooftoken	1.059s
ok  	gptrgtry/internal/proxy	0.258s
ok  	gptrgtry/internal/register	0.312s
ok  	gptrgtry/internal/sentinel	0.354s
ok  	gptrgtry/internal/so	0.560s
ok  	gptrgtry/internal/token	1.634s
ok  	gptrgtry/internal/totp	0.474s
ok  	gptrgtry/internal/turnstile	0.778s
ok  	gptrgtry/internal/usage	1.520s
ok  	gptrgtry/internal/util	0.649s
exit=0
```

- **有测试的包:30 个**(`ok` 行数 = 30);另有 **2 个包** `[no test files]`;
  **FAIL 数 = 0**。
- 新增用例单独跑(抗 flaky 复查,连跑 5 轮):
  ```
  ok  	gptrgtry/cmd/gateway	1.517s / 1.543s / 1.295s / 1.401s / 1.039s
  ok  	gptrgtry/internal/gateway	0.230s / 0.169s / 0.216s / 0.164s / 0.172s
  ```

### 5.4 格式检查(看**索引**,`core.autocrlf=true`)

```bash
git show :internal/gateway/limiter.go | gofmt -d        # 空
git show :internal/gateway/limiter_test.go | gofmt -d    # 空
git show :cmd/gateway/main.go | gofmt -d                 # 空
git show :cmd/gateway/main_test.go | gofmt -d             # 空
git show :cmd/gateway/worker_test.go | gofmt -d           # 空
```

五个文件**全部为空** ⇒ 干净。**没有对全仓库跑 `gofmt -w`**。

---

## 6. 顾虑

1. **`-control-secret` 只能从环境变量 / 配置文件的 `${NAME}` 注入** —— 本卡只把开关与注释写对了,
   **配置文件模板**(`config/gateway.example.conf`)与**操作手册**(`docs/gateway-ops.md`)在 brief §7 的
   「不许碰」清单里 ⇒ **留给别的卡**。⇒ 运维要接控制面,目前只能手敲 `-control-secret=${NAME}`
   (配置文件里写 `-control-secret=${NAME}` 是可行的:配置文件解析支持 `${NAME}` 展开)。
2. **内嵌 agent 的 ctx 是 `runServe` 的原始 ctx**(不是 `signal.NotifyContext` 派生出来的那个)
   —— 这是 brief §4④ 明确要求「不要为此重构 `runServe`」的结果。后果:SIGTERM 到达时 agent 协程
   **不会**被取消,只是**进程退出、协程随之消失**。⇒ 优雅关期间 agent 可能还在发一次心跳(无害:
   它只改内存里的两个参数)。**没有为此改 `runServe` 的结构**。
3. **`limiterConfigFrom` 的语义是 brief §3.2 逐字给定的**:`Rate<=0 && GlobalRate<=0` ⇒ `Unlimited`;
   但**只给全局速率、不给每调用方速率**(`Rate=0, GlobalRate>0`)⇒ `Rate` 落到 `LimiterConfig` 的零值
   ⇒ 被 `withDefaults` 填成 **1.0 张/秒**。也就是说「只限全局、不限每调用方」在协议里表达不出来
   (每调用方会被限到 1 张/秒)。这是**方案给定的语义**,本卡照抄未改;若这不是拍板意图,
   要改 `control.NodeConfig` 的语义(那是 Task 1 的产物,本卡不许碰)。
4. **本机没有 gcc ⇒ `go test -race` 跑不了** ⇒ 并发正确性只靠代码审查 + 用例。
   本次改动**没有引入新的并发原语**(`Limiter` 已有 `mu`、`Loader` 已有 `mu`);T52.19 是端到端并发跑的,
   连跑 5 轮全绿(见 §5.3),但**没有 race detector 的背书**。
5. **限流器「总是装」是个行为面的微小变化**:`gateway.Server` 里 `if s.limiter != nil` 这个分支现在**恒真**
   ⇒ 每次请求多一次 `mu.Lock` + 一次 map 查找(命中缓存路径,微秒级)。限流判定本来就是微秒级的,
   **可忽略**;换来的是「主控能热装限流规则」这个本卡的核心结果。
6. **`-control-master` 给了但 `-control-secret` 没给** ⇒ `agent.New` 报「必须给注册密钥」⇒
   `runServe` **启动即失败**(fail-fast)。这是有意的(静默连不上主控更难查),但运维第一次配的时候
   会撞上,已在开关的 usage 文本里说明密钥该怎么注入。
