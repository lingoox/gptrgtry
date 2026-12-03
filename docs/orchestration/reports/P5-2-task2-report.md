# P5-2 Task 2 报告 · 节点侧接收与版本比较 —— `internal/control/agent/agent.go`

- **状态**：`DONE_WITH_CONCERNS`
- **卡片**：P5-2 Task 2(需求书：`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-2-brief.md`)
- **工作目录**：`D:\lingoox_workspace\gptrgtry\.claude\worktrees\feature+p2-imgapi-fingerprint-templates`
- **分支**：`worktree-feature+p2-imgapi-fingerprint-templates`

---

## 1. 状态

`DONE_WITH_CONCERNS` —— 功能与用例全部达成，四条变异自证全部按预期变红并已还原；
两条顾虑见第 7 节(都是**环境/文案**层面，不是功能缺陷)。

---

## 2. 改了哪些文件

| 文件 | 改了什么 |
|---|---|
| `internal/control/agent/agent.go` | 实现(见下表) |
| `internal/control/agent/agent_test.go` | 新增 T52.10~T52.16 共 **9 个测试函数**(含 2 个子测试壳);并给 `fakeMaster` 加了「按脚本下发配置快照」的能力 |
| `docs/orchestration/reports/P5-2-task2-report.md` | **新建** —— 本报告 |

⚠️ **`internal/control/config.go` 只是 P52-M4 变异期间被临时改过，跑完已按字节还原**
(还原后 sha1 与变异前一致，见第 5 节)⇒ **最终提交里没有它**。

### 2.1 `internal/control/agent/agent.go` 的逐处改动

| 位置 | 改了什么 |
|---|---|
| `Config` 结构体(第 56~61 行) | 新增 `ApplyConfig func(control.NodeConfig) error` 字段 |
| `Agent` 结构体(第 96~99 行) | 在 `mu` 那一段新增 `configVersion uint64`(**由 `mu` 保护**) |
| `Register`(第 179 行) | 解码响应后、心跳间隔处理之后、`return nil` 之前加 `a.applySnapshot(resp.Config)` |
| `Heartbeat`(第 183~197 行) | 整个函数改写：先 `post` 到 `control.PathHeartbeat` 解出 `resp`，再 `a.applySnapshot(resp.Config)` |
| `Run` 的 404 分支(第 233 行) | 加 `a.resetConfigVersion()`，**在 `registered = false` 之前** |
| `metrics`(第 272~291 行) | 改成 **new 一张 map** 再拷贝业务指标，最后加 `out["config_version"]` |
| 新增 `applySnapshot`(第 293~315 行) | 版本比较 + 应用 + 记版本 |
| 新增 `currentConfigVersion` / `setConfigVersion` / `resetConfigVersion`(第 317~339 行) | 三个 `mu` 保护的读写方法 |

### 2.2 行为变化(必须知道)

- ⚠️ **`metrics()` 现在**永远**返回一张非 nil 的 map** —— 业务指标没有来源时，
  返回的是一张**只含 `config_version`** 的 map(原来返回 nil)。
  这是**有意的**：主控要靠这个键看见节点到底用上没。
- ⚠️ 随之而来：`RegisterRequest.Metrics` / `HeartbeatRequest.Metrics` 现在**总是非空**
  ⇒ 主控侧的 `NodeInfo.Metrics`(`json:"metrics,omitempty"`)不再被整个省略。
  这**不影响** Task 1 的主控逻辑(它原样存、也原样返回)。

---

## 3. 用例表(T52.10~T52.16)

全部在 `internal/control/agent/agent_test.go`。
**辅助件**：`configRecorder`(记 `ApplyConfig` 的调用次数与每次拿到的配置)、
`eventLog`(按发生顺序记事件，用来断言「归零发生在重新注册**之前**」)、
`fakeMaster` 新增的 `registerConfig` / `heartbeatConfig` / `onEvent` 三个脚本钩子。

| 用例 | 测试函数(行号) | 断言的是什么 | 怎么让它变红 |
|---|---|---|---|
| **T52.10** 版本更大 | `TestAgentAppliesNewerConfigSnapshot`(975) | ① `ApplyConfig` 被调 **1** 次；② 拿到的是**整份**快照(`NodeConfig` 全等比较)；③ 本地版本 = 3 | 去掉版本比较 ⇒ 回调次数变 0；`setConfigVersion` 不执行 ⇒ 版本仍是 0 |
| **T52.11** 版本更小(乱序) | `TestAgentIgnoresOlderConfigSnapshot`(1014) | 先下发 v5 再下发 v3 ⇒ 回调只调 **1** 次、拿到的是 v5 那份、本地版本仍 = 5 | 去掉版本比较 ⇒ 回调变 2 次(P52-M5 实测) |
| **T52.12** 版本相同(重复) | `TestAgentIgnoresDuplicateConfigSnapshot`(1055) | 同一版本下发 **3** 次 ⇒ 回调只调 **1** 次(幂等)、版本 = 5 | `control.Newer` 的 `>` 改成 `>=` ⇒ 回调变 3 次(P52-M4 实测) |
| **T52.13** version=0 | `TestAgentIgnoresZeroVersionSnapshot`(1089)，2 个子测试 | ① 本地版本为 0 时收到 v0 ⇒ 回调 **0** 次、版本仍 0；② 已有 v5 后收到 v0 ⇒ 回调仍 **1** 次、版本仍 5(v0 **不许**清掉已生效的配置) | 去掉 `s.Version == 0` 守卫 ⇒ 回调变 1 次 / 2 次(P52-M5 实测) |
| **T52.14** 应用失败 | `TestAgentConfigApplyFailureKeepsVersion`(1159) | ① `OnError` 被调 **1** 次(失败必须通知)；② 本地版本仍 = **0**(不许记版本)；③ 错误文本里没有密钥；④ **第 2 次心跳会重试**(回调累计 2 次) | 「应用失败也更新版本号」⇒ 本地版本变 5、也不会重试(P52-M6 实测) |
| **T52.14b** 没有回调 | `TestAgentWithoutApplyConfigKeepsVersionZero`(1213) | `ApplyConfig == nil` ⇒ 版本仍 0，且 `metrics()["config_version"] == 0` | 把「没有回调就不记版本」那段删掉 ⇒ 版本变 5 |
| **T52.15** 404 ⇒ 版本重置 | `TestAgentResetsConfigVersionOn404`(1242) | **全程走 `Run`**:注册 v5 ⇒ 心跳回 **404** ⇒ 重新注册 ⇒ 主控给**更小**的 v1。断言:① 注册次数 = 2(确实走到了「404 ⇒ 重新注册」)；② 事件序列里**第二次 `apply` 在 `register#2` 之后**；③ 回调共 **2** 次且最后拿到的是 v1 那份配置；④ 本地版本 = **1**(不再是旧的 5) | 404 分支不 `resetConfigVersion()` ⇒ 事件序列变成 `[register#1 apply heartbeat#1 register#2 heartbeat#2]`(没有第二次 apply)、版本卡在 5 ⇒ 正是「静默故障」(P52-M7 实测) |
| **T52.16** 指标 | `TestAgentMetricsCarryConfigVersion`(1322) | ① `metrics()["config_version"] == 7`；② 业务指标 `busy` 原样带上；③ **调用方的 map 里不许多出 `config_version`**；④ **返回的是新 map**(改它不影响调用方那张)；⑤ **第 2 次心跳的请求体里真的带着 `config_version=7`**(主控看得见) | `metrics()` 直接往调用方的 map 上写 ⇒ ③ 红；不 new map ⇒ ④ 红；不加 `config_version` ⇒ ①⑤ 红 |
| **T52.16b** 没有业务指标源 | `TestAgentMetricsWithoutSourceStillCarryConfigVersion`(1382) | `Metrics == nil` ⇒ `metrics()` **不是 nil**，且**只有** `config_version` 一个键、值 = 0 | 沿用旧的「返回 nil」实现 ⇒ `metrics 为 nil` 红 |

---

## 4. 变异自证(P52-M4 ~ P52-M7)

### 通用做法(按 brief §5.1)

- ⚠️ **还原不用 `git checkout --` / `git restore`** —— 用**仓库外**的 pristine 副本 `cp` 拷回去
  （目录：`C:\Users\admin\AppData\Local\Temp\p5-2-task2-pristine\`，**不在任何 git 仓库里**）。
- 每条变异跑完后都 `sha1sum` 核对还原后的 sha1 与变异前**完全一致**。
- 变异期间只跑 `go test ./internal/control/agent/ -count=1`；P52-M4 额外跑了 `./internal/control/`。
- ⚠️ **变异期间的临时改动没进提交** —— 提交前 `git status` 只剩 3 个目标文件。

---

### P52-M4 · `control.Newer` 里 `>` 改成 `>=`

- **文件**：`internal/control/config.go`（**不是我的文件** —— 只在变异期间碰，跑完已还原）
- **锚点**：`"\treturn incoming > local\n"` ⇒ **命中数 = 1**
- **改前**：

  ```go
  func Newer(incoming, local uint64) bool {
  	return incoming > local
  }
  ```

- **改后**：

  ```go
  func Newer(incoming, local uint64) bool {
  	return incoming >= local
  }
  ```

- **失败输出**（`go test ./internal/control/agent/ -count=1 -v`）：

  ```
  === RUN   TestAgentIgnoresDuplicateConfigSnapshot
      agent_test.go:1078: ApplyConfig 被调用 3 次, 期望 1 次(相同版本必须幂等)
  --- FAIL: TestAgentIgnoresDuplicateConfigSnapshot (0.00s)
  FAIL	gptrgtry/internal/control/agent	1.761s
  ```

  ⇒ **红在指定用例 T52.12**，`internal/control/agent` 包里**只有这一条**红。

- **附带说明**：变异点就在 `internal/control` 这个包里 ⇒ 它自己的 `TestNewer` 也红了，
  这是**预期内**的（不是新缺陷）：

  ```
      --- FAIL: TestNewer/相等_⇒_不新的(幂等) (0.00s)
          config_test.go:68: Newer(1, 1) = true, 期望 false
      --- FAIL: TestNewer/0_对_0_⇒_不新的 (0.00s)
          config_test.go:68: Newer(0, 0) = true, 期望 false
  ```

- **还原后 sha1**：`dd2e050db694549e0f921502f87f0956af90a6ba`（与变异前一致 ✅）

---

### P52-M5 · `applySnapshot` 里去掉版本比较（收到就应用）

- **文件**：`internal/control/agent/agent.go`
- **锚点**（两行守卫 + 两行比较，整块）⇒ **命中数 = 1**
- **改前**：

  ```go
  	if s == nil || s.Version == 0 {
  		return
  	}
  	if !control.Newer(s.Version, a.currentConfigVersion()) {
  		return
  	}
  ```

- **改后**（只留 nil 守卫 —— **nil 守卫必须留**，否则 `s.Version` 会 panic，按 brief §5.1 那是「假红」）：

  ```go
  	if s == nil {
  		return
  	}
  ```

- **失败输出**：

  ```
  === RUN   TestAgentIgnoresOlderConfigSnapshot
      agent_test.go:1041: ApplyConfig 被调用 2 次, 期望 1 次(版本更小的必须丢掉)
  --- FAIL: TestAgentIgnoresOlderConfigSnapshot (0.00s)
  === RUN   TestAgentIgnoresDuplicateConfigSnapshot
      agent_test.go:1078: ApplyConfig 被调用 3 次, 期望 1 次(相同版本必须幂等)
  --- FAIL: TestAgentIgnoresDuplicateConfigSnapshot (0.00s)
  === RUN   TestAgentIgnoresZeroVersionSnapshot
      agent_test.go:1111: ApplyConfig 被调用 1 次, 期望 0 次(version=0 表示主控没有配置)
      agent_test.go:1144: ApplyConfig 被调用 2 次, 期望 1 次(version=0 不许覆盖已生效的配置)
  --- FAIL: TestAgentIgnoresZeroVersionSnapshot (0.01s)
      --- FAIL: TestAgentIgnoresZeroVersionSnapshot/本地还没有版本时收到_version=0 (0.00s)
      --- FAIL: TestAgentIgnoresZeroVersionSnapshot/已经有版本后收到_version=0 (0.00s)
  ```

- **红的用例**：**T52.11（指定）** + T52.12 + T52.13。
  **原因说明**：「收到就应用」这个变异**必然**同时打破另外两条不变量 ——
  ① 相同版本重复到达会被重复应用（幂等被打破 ⇒ T52.12 红）；
  ② `version=0`（= 主控手上没有配置）也会被应用（⇒ T52.13 红）。
  这两条**正是**该变异应当被抓住的行为，所以一并红是**正确**的，不是用例写歪了。
  ⚠️ 顺带说明：如果只删 `control.Newer` 那两行、留下 `s.Version == 0` 守卫，
  T52.13 就**不会**红 —— 因为 `Newer(0, local)` 在 `local >= 0` 时恒为 false，
  `version=0` 有**两道**独立的保险。这正是本条变异按 brief 的字面意思
  「**去掉版本比较（收到就应用）**」把**两道**保险一起去掉的原因。

- **还原后 sha1**：`d224d45b16534a2905400a9e5b8efa3114924938`（与变异前一致 ✅）

---

### P52-M6 · `applySnapshot` 里应用失败也更新版本号

- **文件**：`internal/control/agent/agent.go`
- **锚点** ⇒ **命中数 = 1**
- **改前**：

  ```go
  	if err := a.cfg.ApplyConfig(s.Config); err != nil {
  		a.reportError(fmt.Errorf("agent: 应用主控下发的配置失败: %w", err))
  		return
  	}
  	a.setConfigVersion(s.Version)
  ```

- **改后**：

  ```go
  	err := a.cfg.ApplyConfig(s.Config)
  	a.setConfigVersion(s.Version)
  	if err != nil {
  		a.reportError(fmt.Errorf("agent: 应用主控下发的配置失败: %w", err))
  		return
  	}
  ```

- **失败输出**：

  ```
  === RUN   TestAgentConfigApplyFailureKeepsVersion
      agent_test.go:1189: 本地配置版本 = 5, 期望 0(应用失败不许记版本)
  --- FAIL: TestAgentConfigApplyFailureKeepsVersion (0.00s)
  ```

- **红的用例**：**只有 T52.14（指定）**，包内其它用例全绿 ✅（实测 `grep -cE "^--- FAIL"` = 1）

- **还原后 sha1**：`d224d45b16534a2905400a9e5b8efa3114924938`（与变异前一致 ✅）

---

### P52-M7 · `Run` 的 404 分支里不 `resetConfigVersion()`

- **文件**：`internal/control/agent/agent.go`
- **锚点**：`"\t\t\t\ta.resetConfigVersion()\n"` ⇒ **命中数 = 1**
- **改前**：

  ```go
  			if errors.Is(err, ErrUnknownNode) {
  				// ⚠️ **主控重启了(或我们换了节点名)** —— 下一轮重新注册。
  				// ⚠️ **版本号一并清零** —— 主控重启后它的版本从 1 重新开始,
  				// 不清零的话节点会永远拒绝新版本(见方案的 D3)。
  				a.resetConfigVersion()
  				registered = false
  				continue
  			}
  ```

- **改后**（只删那一行调用）：

  ```go
  			if errors.Is(err, ErrUnknownNode) {
  				// ⚠️ **主控重启了(或我们换了节点名)** —— 下一轮重新注册。
  				// ⚠️ **版本号一并清零** —— 主控重启后它的版本从 1 重新开始,
  				// 不清零的话节点会永远拒绝新版本(见方案的 D3)。
  				registered = false
  				continue
  			}
  ```

- **失败输出**：

  ```
  === RUN   TestAgentResetsConfigVersionOn404
      agent_test.go:1287: 事件序列 = [register#1 apply heartbeat#1 register#2 heartbeat#2]
      agent_test.go:1302: 事件序列 = [register#1 apply heartbeat#1 register#2 heartbeat#2], 期望第二次 apply 发生在 register#2 之后
  --- FAIL: TestAgentResetsConfigVersionOn404 (0.01s)
  ```

- **红的用例**：**只有 T52.15（指定）**，包内其它用例全绿 ✅（实测 `grep -cE "^--- FAIL"` = 1）
- ⚠️ **这条失败输出就是那张卡片的「静默故障」现场**：
  事件序列里 **`register#2` 之后没有第二次 `apply`** ⇒ 主控重启后给的那个
  **更小**的新版本被节点当场拒掉 ⇒ 配置再也不生效，而节点看起来一切正常。

- **还原后 sha1**：`d224d45b16534a2905400a9e5b8efa3114924938`（与变异前一致 ✅）

---

### 4.1 变异自证汇总

| # | 变异点 | 指定用例 | 实测红的用例 | 还原后 sha1 |
|---|---|---|---|---|
| P52-M4 | `control.Newer`：`>` → `>=` | T52.12 | T52.12（agent 包内**只有**这一条）+ `internal/control` 包的 `TestNewer`（变异点就在那个包里，预期内） | `dd2e050d…` ✅ |
| P52-M5 | `applySnapshot`：去掉版本比较（收到就应用） | T52.11 | T52.11 + T52.12 + T52.13（原因已说明） | `d224d45b…` ✅ |
| P52-M6 | `applySnapshot`：应用失败也更新版本号 | T52.14 | **只有** T52.14 | `d224d45b…` ✅ |
| P52-M7 | `Run` 404 分支：不 `resetConfigVersion()` | T52.15 | **只有** T52.15 | `d224d45b…` ✅ |

⚠️ **四条变异全部编译通过、没有 panic** ⇒ 没有「假红」。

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

### 5.3 `go test ./internal/control/agent/ -count=1`

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go test ./internal/control/agent/ -count=1
ok  	gptrgtry/internal/control/agent	1.720s
```

### 5.4 `go test ./... -count=1`（全仓库）

```bash
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_BASE_URL go test ./... -count=1
ok  	gptrgtry/cmd/control	3.620s
ok  	gptrgtry/cmd/gateway	4.601s
ok  	gptrgtry/cmd/regtest	0.631s
ok  	gptrgtry/internal/auth	0.242s
ok  	gptrgtry/internal/browserfp	0.669s
ok  	gptrgtry/internal/cliconf	0.698s
ok  	gptrgtry/internal/control	0.711s
ok  	gptrgtry/internal/control/agent	2.406s
ok  	gptrgtry/internal/control/master	2.839s
ok  	gptrgtry/internal/fingerprint	0.678s
ok  	gptrgtry/internal/gateway	0.312s
ok  	gptrgtry/internal/httpclient	0.943s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.575s
ok  	gptrgtry/internal/mailbox	1.833s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.672s
ok  	gptrgtry/internal/pool	5.197s
ok  	gptrgtry/internal/pool/authrefresh	0.291s
ok  	gptrgtry/internal/pool/errmap	0.810s
ok  	gptrgtry/internal/pool/imgquota	0.289s
ok  	gptrgtry/internal/pool/sqlite	2.987s
ok  	gptrgtry/internal/prooftoken	0.881s
ok  	gptrgtry/internal/proxy	0.220s
ok  	gptrgtry/internal/register	0.318s
ok  	gptrgtry/internal/sentinel	0.375s
ok  	gptrgtry/internal/so	0.578s
ok  	gptrgtry/internal/token	1.632s
ok  	gptrgtry/internal/totp	0.525s
ok  	gptrgtry/internal/turnstile	0.862s
ok  	gptrgtry/internal/usage	1.595s
ok  	gptrgtry/internal/util	0.647s
```

- **有测试的包（`ok` 行）：30 个** —— **FAIL 数 = 0**。
- **没有测试文件的包：2 个**（`internal/httpclient/bogdanfinn`、`internal/mailbox/mailclient`）。
- **包总数：32**（30 个有测试 + 2 个无测试）。

### 5.5 格式检查（看**索引**，`core.autocrlf=true`）

```bash
$ git show :internal/control/agent/agent.go | gofmt -d
$ git show :internal/control/agent/agent_test.go | gofmt -d
$ git show :internal/control/config.go | gofmt -d
（三个都**没有任何输出** ⇒ 干净）
```

（提交前再核一次，见 §6。）

---

## 6. 提交前的边界自检

| 检查项 | 结果 |
|---|---|
| 改动文件是否**只**在允许清单里 | ✅ 只有 `internal/control/agent/agent.go`、`internal/control/agent/agent_test.go`、`docs/orchestration/reports/P5-2-task2-report.md` |
| `internal/control/{config.go,config_test.go,protocol.go}` 有没有被动过 | ✅ **没动**（P52-M4 的临时改动已按字节还原，sha1 已核对） |
| `internal/control/master/**`、`internal/gateway/**`、`cmd/**`、`internal/pool/**`、`config/**`、`docs/orchestration/tasks/**`、`docs/orchestration/deferred-minors.md`、`docs/superpowers/plans/**` | ✅ **一个都没碰** |
| 节点侧有没有 import `internal/gateway` | ✅ **没有**（`agent.go` 只 import `gptrgtry/internal/control`） |
| 有没有加语义校验（桶容量 < MaxImages 之类） | ✅ **没有** —— `applySnapshot` 不做任何语义判断，只做版本比较 + 交出整份配置 |
| 「没有回调就不许记版本」 | ✅ `applySnapshot` 里 `ApplyConfig == nil` 直接 return，**不记版本**（T52.14b 覆盖） |
| `metrics()` 会不会污染调用方的 map | ✅ **new 一张新 map** 再拷贝（T52.16 覆盖） |
| `configVersion` 有没有锁保护 | ✅ `mu sync.Mutex` 保护，读写都走 `currentConfigVersion` / `setConfigVersion` / `resetConfigVersion` |
| 归零有没有在「重新注册」之前 | ✅ `Run` 的 404 分支里 `a.resetConfigVersion()` 在 `registered = false` 之前（T52.15 端到端覆盖） |
| 测试里有没有裸 `time.Sleep` | ✅ **没有** —— 用 `Config.Wait` 注入点 + 哨兵错误 `errStop` |
| 测试是不是全离线 | ✅ 全部 `net/http/httptest` 假服务器，**没有一个真实域名** |
| 有没有引第三方依赖 | ✅ 只用标准库 |
| 凭据卫生 | ✅ 测试里只用占位值 `test-control-secret`；`applySnapshot` 的错误文本只包 `err`（不含任何凭据） |
| 变异自证的临时改动有没有进提交 | ✅ 提交前 `git status` 只有 3 个目标文件 |

---

## 7. 顾虑

1. ⚠️ **跑不了 `-race`**：本机没有 gcc，`CGO_ENABLED=1 go test -race` 直接
   `cgo: C compiler "gcc" not found`，`CGO_ENABLED=0` 又报 `-race requires cgo`。
   ⇒ **「`configVersion` 由 `mu` 保护」这条只经过了代码审查，没有经过 race 检测器验证**。
   代码上三个方法（`currentConfigVersion` / `setConfigVersion` / `resetConfigVersion`）
   都是「加锁 → 读/写 → 解锁」，没有裸访问 `a.configVersion` 的地方；
   但**建议在有 gcc 的机器上补跑一次** `go test -race ./internal/control/...`。

2. ⚠️ **`metrics()` 的文档注释与 brief 逐字稿不一致（我做了最小改动，请复核）**：
   brief §3.7 给的参考实现里，`metrics` 的首行注释是
   `// metrics 取业务指标;没有来源就返回 nil。`，
   但同一节又明确写着「`Metrics` 为 nil 时，**现在也返回一张只含 `config_version` 的 map**
   （原来返回 nil）**」—— **首行注释在改完之后就是错的**。
   我**保留了那行原文**，并在下面加了一段「例外」说明把它讲圆：

   ```go
   // metrics 取业务指标;没有来源就返回 nil。
   //
   // ⚠️ **例外:config_version 一定会带上** —— 即使没有业务指标来源,
   // 返回的也是一张**只含 config_version** 的 map(不是 nil)——
   // 主控要靠这个键看见节点到底用上没。
   ```

   ⇒ **代码逻辑与 brief 逐字一致**，只有注释多了一段。
   如果评审要求注释也逐字照抄，请告诉我，我把那段删掉（但那样注释会与行为矛盾）。

3. ⚠️ **行为变化会影响上游一点**：因为 `metrics()` 永远非 nil，
   `RegisterRequest.Metrics` / `HeartbeatRequest.Metrics` 现在**总是**至少带一个
   `config_version` 键 ⇒ 主控侧 `NodeInfo.Metrics` 不再被 `omitempty` 整个省略。
   这**不影响** Task 1 的主控逻辑（它原样存、原样返回），
   但如果 Task 3/Task 4 有人拿「Metrics 为空」当判据，需要知道。

4. ⚠️ **P52-M5 的变异范围比「删掉版本比较」更宽**（把 `s.Version == 0` 那道守卫也一起去掉了），
   理由与实测红到的额外用例已在 §4 的 P52-M5 小节里写清楚。
   如果评审认为应当只删 `control.Newer` 那两行，请告诉我，我把变异改成窄版
   （窄版下 T52.13 不会红 —— 因为 `version=0` 本来就有**两道**保险：
   `s.Version == 0` 守卫 + `Newer(0, local) ≡ false`）。

5. ⚠️ **T52.15 的断言依赖事件序列的相对顺序**，而不是直接断言「本地版本归零」这一瞬间
   （那个瞬间在 `Run` 内部，节点侧没有可注入的观测点）。
   当前做法是**端到端**的：从「注册 v5」一路走到「404 ⇒ 重新注册 ⇒ 主控给更小的 v1 ⇒ v1 被应用」，
   并额外断言了**第二次 `apply` 发生在 `register#2` 之后**。
   P52-M7 实测证明这条用例真的有牙。

---

## 8. 交回摘要

- **状态**：`DONE_WITH_CONCERNS`
- **commit id**：本报告与实现**在同一个 commit 里**（提交信息首行
  `feat(agent): 节点侧接收主控配置快照,只应用版本更大的那一份`；
  哈希见交回摘要 —— **报告写在 commit 之前，哈希会随 amend 变**）
- **测试摘要**：**30 个包全绿 / FAIL 数 = 0**（另有 2 个包无测试文件；包总数 32）
- **顾虑**：见 §7（5 条，全部是环境 / 变异口径 / 注释层面，**没有功能缺陷**）
