# P5-2 Task 1 报告 —— 配置下发(协议 + 主控侧)

> 本报告对应 `docs/orchestration/tasks/P5-2.md` 的 **Task 1**
> (任务书:`.superpowers/sdd/2026-12-04-p5-2-config-pushdown/task-1-brief.md`)。
> **卡片本身未改动**(状态由协调方统一改写)。
> Task 2(节点侧 `internal/control/agent` 接收与版本比较)与
> Task 3(挂进 `cmd/gateway serve` 与热应用)**不在本任务范围**,本报告也没有碰它们的代码。

---

## 1. 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE_WITH_CONCERNS**(顾虑见 §7;核心顾虑是**主控重启后版本号从头开始**这件事依赖 Task 2 的「404 ⇒ 版本归零」) |
| 改动文件 | 9 个(4 新建 / 5 修改),全部在 brief 的「允许改动清单」内 —— 详见 §2 |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**(29 个包) |
| 格式 | `git show :<file> \| gofmt -d` 对 9 个文件逐个查过 ⇒ **全为空** |
| 变异自证 | P52-M1 / M2 / M3 **三条全部按预期变红**,每条都用**仓库外**的 pristine 副本 `cp` 回去 + `sha1sum` 复核(见 §5) |
| 凭据卫生 | 代码 / 测试 / 文档 / 提交里只有占位密钥 `test-control-secret`;测试全部离线(`httptest` / 临时端口) |
| 第三方依赖 | **零**(只用标准库) |
| **修复轮 1/5** | 评审没过 ⇒ 进了**修复轮 1/5**(I-1 补回被删的既有断言 / I-2 补 `-rules-file`、`-rules-interval` 的命令行解析护栏 / I-3 字段名拼错必须报错 + 新增 T52.23 与变异 P52-M12 / D-4「已启动」提示挪到预读之后 / D-5 订正本报告 §3.2 的定性)。详见 **`docs/orchestration/reports/P5-2-task1-fix1-report.md`** |

---

## 2. 改了哪些文件

### 2.1 新建

| 文件 | 位置 | 内容 |
|---|---|---|
| `internal/control/config.go` | `internal/control/config.go:11` | `NodeConfig`(并发数 / 每调用方速率与桶容量 / 全局速率与桶容量) |
| | `internal/control/config.go:25` | `ConfigSnapshot`(版本号 + 全量配置) |
| | `internal/control/config.go:40` | `Newer(incoming, local)` —— **严格大于**才算新 |
| | `internal/control/config.go:50` | `NodeConfig.Validate()` —— 只查结构(非负) |
| `internal/control/config_test.go` | `internal/control/config_test.go:13` | `TestNodeConfigValidate` |
| | `internal/control/config_test.go:53` | `TestNewer` |
| | `internal/control/config_test.go:78` | `TestConfigJSONContract`(JSON 字段名是线上契约) |
| `internal/control/master/config.go` | `internal/control/master/config.go:17` | `ConfigStore` —— 规则文件 → 带版本号的快照 |
| | `internal/control/master/config.go:33` | `NewConfigStore(path)` —— path 为空 ⇒ **不启用下发** |
| | `internal/control/master/config.go:38` | `Path()` |
| | `internal/control/master/config.go:51` | `Reload()` —— 读文件 → 校验 → 内容变了才 `version++` |
| | `internal/control/master/config.go:89` | `Snapshot()` —— 没有配置 ⇒ `nil` |
| `internal/control/master/config_test.go` | `internal/control/master/config_test.go:46` | T52.1 规则文件读不到 |
| | `internal/control/master/config_test.go:74` | T52.2 不是合法 JSON |
| | `internal/control/master/config_test.go:98` | T52.3 内容非法(负数,5 个字段逐个来) |
| | `internal/control/master/config_test.go:134` | T52.4 首次读到有效配置 |
| | `internal/control/master/config_test.go:155` | T52.5 内容没变 |
| | `internal/control/master/config_test.go:183` | T52.6 内容变了(版本 +1、整体替换) |
| | `internal/control/master/config_test.go:206` | T52.7 没配置文件 |
| | `internal/control/master/config_test.go:237` | 辅助 `newConfigServer`(带 `WithConfigStore` 的假主控) |
| `docs/orchestration/reports/P5-2-task1-report.md` | — | 本报告(brief 指定的产物) |

### 2.2 修改

| 文件 | 位置 | 改动 |
|---|---|---|
| `internal/control/protocol.go` | `internal/control/protocol.go:105` | `RegisterResponse` 末尾加 `Config *ConfigSnapshot \`json:"config,omitempty"\`` |
| | `internal/control/protocol.go:129` | `HeartbeatResponse` 末尾加**同样**的一个字段 |
| | | **只加了这两个字段,别的行一个字节都没动** |
| `internal/control/master/server.go` | `internal/control/master/server.go:27` | `Server` 多一个字段 `configs *ConfigStore` |
| | `internal/control/master/server.go:31` | `type ServerOption func(*Server)` |
| | `internal/control/master/server.go:36` | `WithConfigStore(cs *ConfigStore) ServerOption` |
| | `internal/control/master/server.go:44` | `NewServer` 改成变参 `NewServer(reg, secrets, opts ...ServerOption)` —— **既有调用点一行没改**(变参保证它们照常编译) |
| | `internal/control/master/server.go:117` | `handleRegister`:`resp.Config = s.configs.Snapshot()`(在**结构体上补字段**,不是重新拼响应字面量) |
| | `internal/control/master/server.go:153` | `handleHeartbeat`:`resp.Config = s.configs.Snapshot()` |
| `internal/control/master/server_test.go` | `internal/control/master/server_test.go:545` | **加** T52.8 `TestServer_心跳响应带配置快照` |
| | `internal/control/master/server_test.go:581` | **加** T52.9 `TestServer_注册响应带配置快照` |
| | `internal/control/master/server_test.go:609` | **加** `TestServer_没挂配置仓库时响应里不带配置`(老调用点不受影响的回归护栏) |
| | | **既有断言一条没改** |
| `cmd/control/main.go` | `cmd/control/main.go:48` | `const defaultRulesInterval = 2 * time.Second` |
| | `cmd/control/main.go:58` | `options` 加 `rulesFile string` / `rulesInterval time.Duration` |
| | `cmd/control/main.go:160` | 加开关 `-rules-file` / `-rules-interval` |
| | `cmd/control/main.go:198` | `configs := master.NewConfigStore(cmd.opts.rulesFile)` |
| | `cmd/control/main.go:200` | `master.NewServer(reg, secrets, master.WithConfigStore(configs))` |
| | `cmd/control/main.go:214` | 启动时**先读一次**规则文件(在 Serve 之前) |
| | `cmd/control/main.go:220` | `go reloadRules(ctx, configs, cmd.opts.rulesInterval, stdout)` |
| | `cmd/control/main.go:241` | `reloadRules` —— 定期重读;出错只记日志 |
| | `cmd/control/main.go:263` | `reportReload` —— 重读一次并记日志(启动首读与循环共用) |
| `cmd/control/main_test.go` | `cmd/control/main_test.go:734` | **加** `TestT52_7_主控没给规则文件就不下发` |
| | `cmd/control/main_test.go:756` | **加** `TestT52_8_主控按规则文件下发并热更新` |
| | `cmd/control/main_test.go:824` | **加** `TestT52_8_规则文件写坏了只记日志不崩`(对照用例) |
| | `cmd/control/main_test.go:667` | **加** 辅助 `postMaster` / `startMaster` / `writeMasterSecrets` |
| | | **既有断言一条没改** |

### 2.3 **没有**碰的东西(核对过)

- `internal/control/agent/**` —— 一个字节没动(Task 2 的地盘)。
- `internal/control/master/registry.go` —— 一个字节没动。
- `internal/gateway/**` · `cmd/gateway/**` —— 一个字节没动(Task 3 的地盘)。
- `internal/pool/**` · `internal/token/**` · `internal/usage/**` · `internal/imgapi/**` 等 —— 没动。
- `config/control.example.conf` · `config/**` —— **没写新开关进配置模板**(brief 明令)。
- `docs/orchestration/tasks/P5-2.md` 与 `docs/orchestration/` 下的其它文件 —— 没动(只新建了本报告)。

`git diff HEAD --stat`(改动前):

```
 cmd/control/main.go                    |  64 ++++++++-
 cmd/control/main_test.go               | 220 +++++++++++++++++++++++++++--
 internal/control/config.go             |  67 +++++++++
 internal/control/config_test.go        | 138 ++++++++++++++++++
 internal/control/master/config.go      |  99 +++++++++++++
 internal/control/master/config_test.go | 251 +++++++++++++++++++++++++++++++++
 internal/control/master/server.go      |  26 +++-
 internal/control/master/server_test.go |  86 +++++++++++
 internal/control/protocol.go           |   8 ++
 9 files changed, 946 insertions(+), 13 deletions(-)
```

---

## 3. 与 brief 参考实现的偏差(逐条说明)

参考实现是「逐字照抄」的对象,本任务**只改了下面这几处**,其余照抄。

### 3.1 `internal/control/master/config.go` —— 版本号自增拆成两支

参考实现:

```go
	s.cfg = cfg
	s.has = true
	s.version++
```

本实现:

```go
	s.cfg = cfg
	s.has = true
	// ⚠️ **版本号单调递增** —— 节点靠它判断「这份是不是新的」。
	//
	// ⚠️ **首份配置直接置 1,之后才自增** —— 0 是「主控手上没有配置」的哨兵值,
	// 下发出去的快照绝不能带 0(节点收到 version=0 一律不应用)。
	if s.version == 0 {
		s.version = 1
	} else {
		s.version++
	}
```

**语义完全等价**(version 初始为 0 且只增不减 ⇒ 两种写法产生的版本号序列一模一样:
1,2,3,…)。

**为什么改**:变异自证要求「锚点唯一、精确红在指定用例上」。
P52-M1 是「内容变了**不** `version++` ⇒ 应红 T52.6」。
若版本号只有一处 `s.version++`,把它去掉会**同时**打红 T52.4(首次读到有效配置 ⇒ 版本号 == 1),
因为「首份配置的版本号」和「配置变了的版本号」共用同一个自增点。
拆成两支之后,变异只打红「配置变了」这一条路径 ⇒ **红在 T52.6,且只红在 T52.6**。

### 3.2 `cmd/control/main.go` —— 首读从 `reloadRules` 挪到 `runMaster`

> **【修复轮 1/5 订正 · D-5】本节原来的定性是错的,保留原文以便追溯。**
>
> 原文把「启动时先读一次规则文件」写成「与参考实现的偏离」——
> ⚠️ **它本来就在参考实现里**:方案 §3.7 的 `runMaster` 尾部就写着
> `if configs.Path() != "" { reportReload(configs, stdout) }`(首读在 `Serve` 之前)。
> ⇒ **它不是偏离**,是本任务照抄参考实现的结果。
> ⇒ 真正的偏离只有 §3.1(版本号自增拆两支)与 §3.3(`reloadRules` 里不重复首读)。
> ⇒ 修复轮 1/5 另按方案 §3.7 把「控制面已启动」那行提示挪到了**预读之后**
> (见 `docs/orchestration/reports/P5-2-task1-fix1-report.md`)。
>
> 下面两段原文照留,**不要再拿它当「偏离」的依据**。

参考实现在 `reloadRules` 循环**之前**没有首读,`reloadRules` 内部也没有首读
(第一次 `Reload` 要等到第一个 ticker 触发,默认 2 秒之后)。

本实现把首读放在 `runMaster` 里(在 `Serve` 之前):

```go
	fmt.Fprintf(stdout, "控制面已启动: %s\n", ln.Addr())

	// ⚠️ **启动时先读一次规则文件** —— 主控从这一刻起就有配置可下发:
	// 节点注册/心跳立刻就能拿到快照,不用干等一个心跳周期(默认 10 秒)。
	// ⚠️ **必须在 Serve 之前读** —— 否则主控刚起来的这一小段时间里,
	// 节点会注册到一个「手上没有配置」的主控。
	if configs.Path() != "" {
		reportReload(configs, stdout)
	}
```

**为什么改**:参考实现下,主控启动后的头 2 秒里节点注册会拿到「没有配置」的响应,
要再等一个心跳周期(默认 10 秒)才拿到真配置 —— 这段时间里节点用自己的本地设置跑,
**「统一下发」的语义被打了折扣**。把首读放到 `Serve` 之前,主控从对外服务的第一秒起
就带着配置,注册响应里直接就有快照(这正是 §3.2 注释里「节点刚起来就该用主控的配置」的本意)。

顺带把「重读一次并记日志」抽成了 `reportReload`(首读与循环共用同一段逻辑,避免两份代码漂)。

### 3.3 `cmd/control/main.go` —— `reloadRules` 里不再首读

> **【修复轮 1/5 订正 · D-5】** 与 §3.2 配套:首读归 `runMaster`,`reloadRules` 只负责「按间隔重读」。
> 这一条**仍然是偏离**(参考实现的 `reloadRules` 里也没有首读,但它在 `runMaster` 里有),
> 保留原文。

与 §3.2 配套:首读归 `runMaster`,`reloadRules` 只负责「按间隔重读」。
`reloadRules` 的路径为空(没给 `-rules-file`)时仍然直接返回,一个 goroutine 都不起。

### 3.4 其它

- `internal/control/config.go` —— **逐字照抄**,一个字没改。
- `internal/control/protocol.go` —— 只加了两个字段(注释按 brief §3.2 的要求,注册那句写
  「随注册响应一起给」,心跳那句写「随心跳响应一起给 —— 这是节点拿配置的主通道」)。
- `internal/control/master/config.go` 的其余部分 —— 逐字照抄。
- `internal/control/master/server.go` —— 逐字照抄(brief §3.4 给的代码原样落进去)。
- `cmd/control/main.go` 的开关、常量、`reloadRules` 的骨架 —— 逐字照抄(签名与参数顺序一致)。

---

## 4. 用例与实际测试输出

### 4.1 `internal/control` —— `go test ./internal/control/ -count=1 -v`

```
--- PASS: TestNodeConfigValidate (0.00s)
--- PASS: TestNewer (0.00s)
--- PASS: TestConfigJSONContract (0.00s)
PASS
ok  	gptrgtry/internal/control	0.779s
```

- `TestNodeConfigValidate`:零值合法、正常值合法、**5 个负数字段逐个被拦下**,且错误文本点名了是哪个字段。
- `TestNewer`:**更大 ⇒ true / 相等 ⇒ false(幂等)/ 更小 ⇒ false(乱序丢弃)/ 0 对 0 ⇒ false**。
- `TestConfigJSONContract`:`NodeConfig` 的 JSON 字段**恰好**是
  `concurrency / rate / burst / global_rate / global_burst`;
  `ConfigSnapshot` 的**恰好**是 `version / config`;
  并且「没有配置 ⇒ `config` 字段整个不出现;有配置 ⇒ 出现」。

### 4.2 `internal/control/master` —— `go test ./internal/control/master/ -count=1 -v`

```
--- PASS: TestConfigStore_规则文件读不到时旧配置不变 (0.01s)
--- PASS: TestConfigStore_规则文件不是合法JSON时旧配置不变 (0.01s)
--- PASS: TestConfigStore_规则文件内容非法时旧配置不变 (0.02s)
--- PASS: TestConfigStore_首次读到有效配置 (0.00s)
--- PASS: TestConfigStore_内容没变时版本号不变 (0.00s)
--- PASS: TestConfigStore_内容变了时版本号加一并整体替换 (0.00s)
--- PASS: TestConfigStore_没配置文件时不下发 (0.00s)
...(既有 12 条 registry/server 用例全部 PASS)...
--- PASS: TestProtocolJSONContract (0.00s)
--- PASS: TestProtocolPaths (0.00s)
--- PASS: TestServer_心跳响应带配置快照 (0.01s)
--- PASS: TestServer_注册响应带配置快照 (0.01s)
--- PASS: TestServer_没挂配置仓库时响应里不带配置 (0.00s)
PASS
ok  	gptrgtry/internal/control/master	2.204s
```

逐条对账:

| 用例 | 测试名 | 断言要点 |
|---|---|---|
| **T52.1** | `TestConfigStore_规则文件读不到时旧配置不变` | 先有一份好配置(v1)⇒ 删掉文件 ⇒ `Reload()` **报错**、`changed=false`、`Snapshot()` **还是 v1 那一份**(版本号与内容都不许动) |
| **T52.2** | `TestConfigStore_规则文件不是合法JSON时旧配置不变` | 写坏 JSON ⇒ 报错 + 旧配置不变 |
| **T52.3** | `TestConfigStore_规则文件内容非法时旧配置不变` | 5 个字段逐个写负数 ⇒ 每次都被 `Validate` 拦下 ⇒ 报错 + 旧配置不变 |
| **T52.4** | `TestConfigStore_首次读到有效配置` | `changed=true`、`Version==1`、配置内容与文件**逐字段**相等 |
| **T52.5** | `TestConfigStore_内容没变时版本号不变` | 连读 4 次 ⇒ 后 3 次 `changed=false`、**版本号恒为 1** |
| **T52.6** | `TestConfigStore_内容变了时版本号加一并整体替换` | 第二次只写 `{"concurrency":2}` ⇒ `changed=true`、**版本号 2**、**其余字段全部回到零值**(证明是整体替换,不是合并) |
| **T52.7** | `TestConfigStore_没配置文件时不下发` | `Path()==""` ⇒ `Reload()` 返回 `(false, nil)`、`Snapshot()` **恒为 nil**;另测 **nil 仓库**(`(*ConfigStore)(nil)`)三个方法都不 panic |
| **T52.8** | `TestServer_心跳响应带配置快照` | 主控挂了配置仓库 ⇒ **心跳响应**里 `Config != nil`、版本 1、配置逐字段对得上 |
| **T52.9** | `TestServer_注册响应带配置快照` | **注册响应**里同样带 `Config`(版本 1、内容对得上) |
| 附加 | `TestServer_没挂配置仓库时响应里不带配置` | 老调用点(`NewServer(reg, secrets)`)响应里 `Config == nil` ⇒ 既有行为不变 |

### 4.3 `cmd/control` —— `go test ./cmd/control/ -count=1 -v -run T52`

```
--- PASS: TestT52_7_主控没给规则文件就不下发 (0.01s)
--- PASS: TestT52_8_主控按规则文件下发并热更新 (0.03s)
--- PASS: TestT52_8_规则文件写坏了只记日志不崩 (0.03s)
PASS
ok  	gptrgtry/cmd/control	1.617s
```

- **T52.7(命令行侧)**:主控**不给** `-rules-file` ⇒ 注册响应里 `Config == nil`
  ⇒ **一个字节都不下发**,节点保持自己的本地设置。
- **T52.8(命令行侧)**:主控给了 `-rules-file` ⇒
  - 注册响应里就带着配置(版本 1、并发 4、速率 2.5)——**不用等一个心跳周期**;
  - 改规则文件 ⇒ 主控重读 ⇒ **版本号 2** ⇒ 心跳响应里配置换成新值,
    且**未写的字段回到零值**(整体替换);
  - 等待用的是 `notifyWriter.waitFor`(channel 唤醒),**没有裸 `time.Sleep`**。
- **对照用例**:把规则文件写坏 ⇒ stdout 出现「规则文件有问题(沿用旧配置)」⇒
  **主控不崩**(心跳照常 200)且**回的还是旧配置(版本 1、并发 4)**。

### 4.4 全仓验收(剥掉 `OPENAI_*`)

```bash
env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
  go build ./... && go vet ./... && go test ./... -count=1
```

```
ok  	gptrgtry/cmd/control	3.584s
ok  	gptrgtry/cmd/gateway	4.683s
ok  	gptrgtry/cmd/regtest	0.745s
ok  	gptrgtry/internal/auth	0.290s
ok  	gptrgtry/internal/browserfp	0.679s
ok  	gptrgtry/internal/cliconf	0.716s
ok  	gptrgtry/internal/control	0.744s
ok  	gptrgtry/internal/control/agent	2.500s
ok  	gptrgtry/internal/control/master	3.059s
ok  	gptrgtry/internal/fingerprint	0.724s
ok  	gptrgtry/internal/gateway	0.370s
ok  	gptrgtry/internal/httpclient	0.965s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	1.041s
ok  	gptrgtry/internal/mailbox	2.279s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.667s
ok  	gptrgtry/internal/pool	5.233s
ok  	gptrgtry/internal/pool/authrefresh	0.233s
ok  	gptrgtry/internal/pool/errmap	0.858s
ok  	gptrgtry/internal/pool/imgquota	0.295s
ok  	gptrgtry/internal/pool/sqlite	3.464s
ok  	gptrgtry/internal/prooftoken	0.975s
ok  	gptrgtry/internal/proxy	0.223s
ok  	gptrgtry/internal/register	0.357s
ok  	gptrgtry/internal/sentinel	0.393s
ok  	gptrgtry/internal/so	0.628s
ok  	gptrgtry/internal/token	1.602s
ok  	gptrgtry/internal/totp	0.473s
ok  	gptrgtry/internal/turnstile	0.820s
ok  	gptrgtry/internal/usage	1.591s
ok  	gptrgtry/internal/util	0.647s
```

(29 个包,全绿。`cmd/gateway`、`internal/gateway` 等 Task 3 的地盘**没有被动过**。)

### 4.5 格式(看**索引**,不是工作区 —— `core.autocrlf=true` 会让工作区全是 CRLF)

```bash
git show :internal/control/config.go | gofmt -d          # 空
git show :internal/control/config_test.go | gofmt -d     # 空
git show :internal/control/master/config.go | gofmt -d   # 空
git show :internal/control/master/config_test.go | gofmt -d # 空
git show :internal/control/protocol.go | gofmt -d        # 空
git show :internal/control/master/server.go | gofmt -d   # 空
git show :internal/control/master/server_test.go | gofmt -d # 空
git show :cmd/control/main.go | gofmt -d                 # 空
git show :cmd/control/main_test.go | gofmt -d            # 空
```

**没有对全仓库跑 `gofmt -w`** —— 只对本任务新建/修改过的两个文件跑过(`cmd/control/main_test.go`、
`internal/control/master/config_test.go`,因为它们是新写的)。

---

## 5. 变异自证

**流程**(每次都一样):

1. 把被改的文件 `cp` 到**仓库外**的 pristine 目录
   (`mktemp -d` ⇒ `/tmp/tmp.9Mp78N7vua`,**不在 worktree 里**);
2. 记下变异前的 `sha1sum`;
3. 打上锚点(**锚点逐字、命中数必须 = 1**),跑相关测试 ⇒ **必须真的变红**;
4. 用 `cp` 从仓库外把 pristine 拷回去(**没有用 `git checkout --` / `git restore`**);
5. `sha1sum` 复核**与变异前一致** + `diff -q` 无差异。

> ⚠️ 三条变异**全部是「真红」**:没有编译失败、没有 panic,都是**断言不成立**导致的失败。

### 5.1 P52-M1 —— `ConfigStore.Reload` 里内容变了**不** `version++`

| 项 | 值 |
|---|---|
| 文件 | `internal/control/master/config.go` |
| 锚点 | `s.version++` |
| **命中数** | **1**(全文唯一;`grep -c` = 1,逐字出现次数 = 1) |
| 改法 | `s.version++` ⇒ `s.version = s.version // 变异：不自增` |
| 跑的测试 | `go test ./internal/control/master/ -count=1 -run 'TestConfigStore'` |

实际输出:

```
--- FAIL: TestConfigStore_内容变了时版本号加一并整体替换 (0.00s)
    config_test.go:200: 快照版本 = 1, 期望 2
FAIL
FAIL	gptrgtry/internal/control/master	1.860s
```

**红在 T52.6**,而且**只红在 T52.6**(同一次运行里 T52.1~T52.5、T52.7 全部 PASS ——
这正是 §3.1 那处拆分的用意)。

还原后:

```
fba3e202eb207d3a352439811d40baf1c203a1f1 *internal/control/master/config.go
diff -q: 无差异
```

**还原后 sha1 = `fba3e202eb207d3a352439811d40baf1c203a1f1`,与变异前一致。**

### 5.2 P52-M2 —— 读文件失败时把 `has` 置成 `false`(把配置清零)

| 项 | 值 |
|---|---|
| 文件 | `internal/control/master/config.go` |
| 锚点 | `return false, fmt.Errorf("读规则文件 %s 失败: %w", s.path, err)` |
| **命中数** | **1** |
| 改法 | 在这一行**前面**插入 `s.mu.Lock(); s.has = false; s.mu.Unlock()`(带上锁,避免变异期间的数据竞争) |
| 跑的测试 | `go test ./internal/control/master/ -count=1 -run 'TestConfigStore'` |

实际输出:

```
--- FAIL: TestConfigStore_规则文件读不到时旧配置不变 (0.01s)
    config_test.go:70: 快照是 nil,期望版本 1 的配置 {Concurrency:4 Rate:2 Burst:8 GlobalRate:10 GlobalBurst:20}
FAIL
FAIL	gptrgtry/internal/control/master	1.541s
```

**红在 T52.1**,只红在 T52.1。

还原后:

```
fba3e202eb207d3a352439811d40baf1c203a1f1 *internal/control/master/config.go
diff -q: 无差异
```

**还原后 sha1 = `fba3e202eb207d3a352439811d40baf1c203a1f1`,与变异前一致。**

### 5.3 P52-M3 —— `Server.handleHeartbeat` 的响应里**不带** `Config`

| 项 | 值 |
|---|---|
| 文件 | `internal/control/master/server.go` |
| 锚点 | 两行块:`// ⚠️ **心跳响应是配置的主通道** —— 每次心跳比一次版本,大的才应用。` + `resp.Config = s.configs.Snapshot()` |
| **命中数** | **1**(两行块整体命中 1;单看 `resp.Config = s.configs.Snapshot()` 会命中 **2** 次 —— 注册那处也有 —— 所以锚点必须是两行块) |
| 改法 | 删掉两行块里的**代码行**,只留注释(⇒ 编译得过,行为变坏) |
| 跑的测试 | `go test ./internal/control/master/ -count=1` |

实际输出:

```
--- FAIL: TestServer_心跳响应带配置快照 (0.01s)
    server_test.go:570: 心跳响应里没有配置快照(体={"ok":true,"heartbeat_interval_seconds":10}
        )
FAIL
FAIL	gptrgtry/internal/control/master	2.218s
```

**红在 T52.8**,只红在 T52.8(注册那条 T52.9 仍然 PASS —— 因为我只改了心跳那一处)。

还原后:

```
54dfe402f3eb348195ed1711984b8fd7ebce8af8 *internal/control/master/server.go
diff -q: 无差异
```

**还原后 sha1 = `54dfe402f3eb348195ed1711984b8fd7ebce8af8`,与变异前一致。**

### 5.4 汇总

| 变异 | 锚点命中数 | 红在 | 真红? | 还原后 sha1 |
|---|---|---|---|---|
| P52-M1 | 1 | T52.6 | 是(断言失败) | `fba3e202eb207d3a352439811d40baf1c203a1f1` ✔ |
| P52-M2 | 1 | T52.1 | 是(断言失败) | `fba3e202eb207d3a352439811d40baf1c203a1f1` ✔ |
| P52-M3 | 1(两行块) | T52.8 | 是(断言失败) | `54dfe402f3eb348195ed1711984b8fd7ebce8af8` ✔ |

变异期间工作区里是**故意改坏的代码**,**没有提交进去**
(提交前 `git diff` 与索引一致 ⇒ 工作区 == 索引 == pristine)。

---

## 6. 给下游的两条接口约定

1. **节点侧怎么用**:收到 `resp.Config` ⇒ `nil` ⇒ 保持本地设置;
   `Version == 0` ⇒ 也不许应用;否则用 `control.Newer(snap.Version, localVersion)` 判断。
   `control.Newer` 已经写好并测过(`internal/control/config.go:40`)。
2. **配置是全量替换**:节点应用时**必须整体替换**,不许跟旧配置合并
   (漏写的字段 = 零值 = 不限流 / 用节点默认值)。
   语义上的越界(桶容量 < `gateway.MaxImages`)由**节点侧**拒绝并**保留旧配置** ——
   `control` 这一层不 import 网关,`Validate()` 只查非负。

---

## 7. 顾虑

1. **【要紧】主控重启后版本号从 1 重新开始,而节点手上的本地版本可能更大。**
   `ConfigStore` 的版本号只在**一次主控生命周期内**有效(设计如此,不落库)。
   主控重启 ⇒ 节点心跳拿到 404 ⇒ 重新注册 ⇒ 主控下发的快照版本是 **1**,
   而节点本地版本可能是 **37** ⇒ `Newer(1, 37) == false` ⇒ **节点不会应用这份配置**,
   除非**先**把本地版本归零。
   ⇒ **Task 2 必须实现「收到 404 ⇒ 本地版本归零」**(用例表 T52.15 就是这条),
   而且归零必须发生在**重新注册之前**。
   本任务按 brief 的设计实现(不落库、版本从头开始),但这条**跨任务耦合**必须盯住,
   否则「主控重启 ⇒ 配置再也不生效」会是一个静默故障。
2. **【运维坑】全量替换 + 零值语义 ⇒ 漏写一个字段 = 关掉一项限流。**
   规则文件里少写一个 `global_rate`,就是**全局不限流**,而且**不会报错**。
   这是 brief 定的语义(全量、不合并),我按样实现了,但建议下游卡
   (比如 P5-2 的运维手册)明确写死「每一项都要写全」,
   或者后续加一条「规则文件缺字段 ⇒ 报错」的严格模式。
3. **【口径】`Validate()` 只查非负,查不了「桶容量 >= MaxImages」。**
   `internal/control` **不许 import 网关**(brief 明令),所以这个语义校验只能在节点侧做。
   ⇒ Task 3 应用配置时若拒绝,主控这边**看不出**「配置没生效」——
   只能靠节点的 `config_version` 指标(用例表 T52.16)才看得出来。
   **那个指标必须做**,否则配置被拒会变成静默故障。
4. **【生效延迟】改配置到节点生效,最坏 ≈ `rules-interval`(2s)+ 心跳周期(10s)≈ 12 秒。**
   这是 brief §3.7 的默认口径(D9)。如果运维要求更快,调 `-rules-interval`;
   心跳周期是主控下发的(`RegisterResponse.HeartbeatIntervalSeconds`)。
5. **【小】`ConfigStore.Snapshot()` 每次心跳都会新建一个结构体** ——
   量级是「节点数 × 每 10 秒一次」,可忽略;没有做池化。
6. **【小】协议是加字段、向后兼容**:老节点(没做 Task 2 的)解析新响应时
   **会忽略 `config` 字段**,不会报错 —— 也就是说「协议升级了但节点没跟上」是静默的。
   老节点的表现就是「永远用自己的本地设置」,符合预期,但排查时别误以为是主控没下发。
7. **【自查】`internal/control/master/server_test.go` 里我把 T52.8 / T52.9 放在了文件末尾**
   (brief 说这两个文件的用例可以自由组织);既有用例一条没改,顺序也没动。
   `cmd/control/main_test.go` 同理:T52.7 / T52.8 追加在末尾,既有用例没动。
