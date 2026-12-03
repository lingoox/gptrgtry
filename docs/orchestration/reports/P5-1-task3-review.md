# P5-1 Task 3 评审 —— `cmd/control` 二进制 + `config/control.example.conf`

> 评审对象：BASE `1942863` → HEAD `1e507ea`（3 个提交：`ba3559b` 派发 / `8000a52` 实现 / `1e507ea` 报告）
> 评审者：评审子代理（独立复核，未修改仓库任何文件）
> 任务书：`.superpowers/sdd/2026-12-03-p5-1-node-registration-health/task-3-brief.md`
> 实现者报告：`docs/orchestration/reports/P5-1-task3-report.md`

---

## 一、结论

| 项 | 判定 |
|---|---|
| **规格符合性** | ✅ **符合** |
| **代码质量** | **Approved** |
| Critical | **0** |
| Important | **0** |
| Minor | **5**（M-1 ~ M-5，均不阻塞） |

一句话：**三个交付物齐备、边界零越界、`main.go` 与 brief §3.5 逐字一致、用例覆盖到位、测试有牙（12 条变异探针里 11 条按预期变红，剩 1 条暴露了 M-1）**；
唯一值得记一笔的是「退出码 0」这条契约**在断言层面是空的**（M-1），以及 `OnError` 同步写 stderr 的阻塞面（M-2）。
---

## 二、规格符合性核对（逐条）

### 2.1 交付物与改动范围 ✅

```
$ git diff --name-status 1942863..1e507ea
A	cmd/control/main.go
A	cmd/control/main_test.go
A	config/control.example.conf
A	docs/orchestration/reports/P5-1-task3-report.md
M	docs/orchestration/tasks/P5-1.md
```

- 三个交付物**齐备**，都是新增（`A`）。
- `docs/orchestration/tasks/P5-1.md` 的那 1 处改动来自**协调方的派发提交 `ba3559b`**（填 agent id + 记流水），
  **不是实现者改的** —— 实现者的提交 `8000a52` 只含那三个文件，`1e507ea` 只含报告。⇒ **不构成越界**。
- **硬边界逐条核对（全部零改动）**：
  `internal/control/**`（`git diff 1942863..1e507ea -- internal/control/` 输出为空）、
  `cmd/gateway`、`config/gateway.example.conf`、`config/README.md`、`docs/gateway-ops.md`、
  `go.mod` / `go.sum`（无新依赖，**只用标准库 + 4 个内部包** `cliconf` / `control` / `control/agent` / `control/master`）。

### 2.2 `cmd/control/main.go` 与 brief §3.5 参考实现逐字一致 ✅（独立复核）

```
brief §3.5 内联代码块 sha1 = 2c91957acf093d225702eb57218f0b788fb02f57
git show :cmd/control/main.go  sha1 = 2c91957acf093d225702eb57218f0b788fb02f57
```

⇒ **字节级一致**（协调方给的 `100a9d6d13b4` 应是另一处口径；我以实际内容比对为准，两边同为 `2c91957a…`）。
实现者没有在参考实现上做任何"改良"，符合 brief 的"照抄"要求。

### 2.3 `config/control.example.conf` 与 brief §3.6 ✅

与 §3.6 原文的差异**只有 3 行注释**（brief 的 D7 明文要求"模板的注释里要提醒『节点名必须与 `-node-id` 一致』"）：

- `config/control.example.conf:26-27` —— `-secrets-file` 段：
  「⚠️ **密钥表里的「节点名」必须与节点自己的 -node-id 一致** —— 不一致的话主控会回 403(node_id 与密钥不匹配),节点永远注册不上。」
- `config/control.example.conf:44` —— `-node-id` 段：「⚠️ **必须与主控密钥表里的同名条目一致** —— 不一致主控回 403。」

**内容正确性已核对**（`internal/control/master/server.go` `handleRegister`）：
`caller` = 密钥对应的节点名，`req.NodeID != caller` ⇒ `writeJSON(w, http.StatusForbidden, {"error": "node_id 与密钥不匹配"})`
⇒ 403 与文案**完全对得上**。⇒ **不是越界，也不是事实错误**。

### 2.4 用例覆盖 ✅（brief 要求的每一条都真被覆盖）

| brief 要求 | 交付位置 | 判定 |
|---|---|---|
| **T51.14 端到端**（master 起真服务器 + agent 注册进去 ⇒ 列表里有该节点、状态 `healthy`） | `cmd/control/main_test.go:95` | ✅ 真 `master.New` + `master.NewServer` + `httptest`（临时端口）+ 真 agent；断言 **恰好 1 个节点**、`node_id` / `state == healthy` / `version` / `addr` 四项全断言 |
| **T51.15 出错的可见性**（注册路径 500 ⇒ stderr 有出错行、出错行里没有密钥） | `main_test.go:279` | ✅ 断言 stderr 含「出错」+ 含 `500` + **不含密钥** |
| **404 不算错**（心跳 404 ⇒ 不该有出错行） | `main_test.go:321` | ✅ **对照用例**：先等到假主控真的收到心跳（channel 信号），再断言 stderr 无「出错」⇒ 排除了"agent 根本没跑"的恒真 |
| **退出码 0 / 1 / 2** | `main_test.go:378`（8 个子用例）+ `:455` | ✅ 2 = 没给子命令 / `-h`；1 = 未知子命令、开关写在子命令前、未知开关、`master` 不认 `-secret`、`agent` 不认 `-secrets-file`、agent 缺主控地址。**0 的断言是空的 ⇒ 见 M-1** |
| **`loadSecrets` 三条** | `main_test.go:479` / `:510` / `:544` | ✅ 跳过注释与空行（含"注释掉的行不进表"）/ 格式不对报错且**行号指出来**（4 个子用例）/ 空文件报错 |
| **`parseCommand`**：`-config` 生效 / `${NAME}` 展开 / 命令行覆盖配置文件 / 两个子命令各用各的开关表 | `main_test.go:586` / `:613` / `:636` / `:652` | ✅ 四条都有；`:613` 用 `t.Setenv` 注入占位环境变量 |
| **端到端用临时文件 + 占位密钥** | 全文件 | ✅ 一律 `t.TempDir()` + `test-control-secret` / `second-secret` / `another-secret` |

**T51.14 的两点说明（不算缺陷）**：
- 「master 起真服务器」这一半用的是 `master.NewServer(...)` + `httptest`（而不是 `runMaster`）；
  `runMaster` 的装配路径由 `TestRunMaster_起真服务器`（`main_test.go:215`）单独覆盖（端口写 `0` ⇒ 内核给临时端口，
  打到 `/control/v1/health` 断言 `status == "ok"`）。当前 `runMaster` 的 API（地址在解析期固定）
  **没有**让「runMaster + runAgent 同进程对接」的测试缝，所以拆成两条是合理的（⇒ 见 M-5 的同类观察）。
- 「T51.15 的 500 用例」是**注册路径**回 500；**注册路径**回 404 也会报错（agent 的既定语义：
  注册端点正常只回 200/400/401/403，真回 404 是部署事故）⇒ 实现者报告 §4.2 已明写这条口径，**与上游语义一致，不是本卡的偏离**。

### 2.5 变异自证 P51-M14 ✅（独立复核）

我在**仓库外的干净副本**（`git archive 8000a52` → `D:/tmp/ctl-review`）上重做了这条变异：

- 锚点 `OnError: func(err error) {` 在 `cmd/control/main.go` 里**命中数 = 1**（已复核）。
- 变异 = 删掉整个 `OnError` 字段（3 行）。**编译通过**（`stderr` 变成未使用的形参，Go 允许）⇒ **不是假红**。
- 结果：`--- FAIL: TestT51_15_注册路径回500时stderr有出错行 (10.00s)`，
  失败明细 `main_test.go:298: 超时(stderr 上出现出错行):等不到条件成立,当前内容=""`
  ⇒ **红在断言上，没有 panic**。附带把 `TestT51_14_节点名与密钥不匹配时主控回403` 也打红（它同样依赖 `OnError`），
  与实现者报告 §8 的输出**逐条吻合**。
- 实现者报告 §8.3 的还原纪律可核：当前 `cmd/control/main.go` 的 md5 = `20a1f1163860941ea46d1f4ee39ab473`，
  与报告里写的、与 `git show :cmd/control/main.go` 的 md5 **三者相同**；`git status --porcelain` **空** ⇒ 工作区确实还原干净了，
  且**没有用过 `git checkout --` / `git restore`**（报告也明说了）。

### 2.6 决策符合性 ✅

- **D2 / D3**：`cmd/control` **没有引入任何持久化**，也没有把"节点活不活"掺进租约逻辑 ⇒ 符合。
- **D4**：端点全部走 `internal/control` 的常量（`PathRegister` / `PathHeartbeat` / `PathNodes` / `PathHealth`）⇒ 符合。
- **D7**：密钥只经 `-secret` / `${NAME}` 注入；主控侧只经 `-secrets-file` 读表；`cmd/control` **自己不做任何密钥比对**
  （比对在 Task 1 的 `master.Server.authenticate`，`subtle.ConstantTimeCompare`）⇒ 符合。
- **D11**：两个子命令**各用各的开关表**（`registerMasterFlags` / `registerAgentFlags`），`cmd/gateway` 一个字节未动 ⇒ 符合。
- **退出码口径**：与 `cmd/gateway`（`cmd/gateway/main.go:164-183`）**同一套**：`flag.ErrHelp` → 2、`errUsage` → 2、其它 → 1、成功 → 0。
  `cmd/control` 没有 `token` 子命令 ⇒ 2 只有"没给子命令"与 `-h` 两种，与本卡口径**一致**。
  另核：`control -h`（裸 `-h`）在 `cmd/gateway` 与 `cmd/control` 里**行为一致**（都被当成"未知子命令" ⇒ 1）⇒ **没有偏离**。

---

## 三、代码质量

### 3.1 测试有没有牙 —— 有（12 条变异探针：11 条按预期变红，1 条暴露缺口 M-1）

在仓库外干净副本上逐条注入（每条都先确认**编译通过**，避免"假红"）：

| # | 变异 | 期望 | 实测 |
|---|---|---|---|
| P51-M14 | 删掉整个 `OnError` 接线 | T51.15 红 | ✅ 红（断言超时失败，非编译失败、非 panic） |
| M-A | `loadSecrets` 把格式不对的行**静默跳过** | `TestLoadSecrets_格式不对要报错` 红 | ✅ 红 |
| M-E | `loadSecrets` 的错误**丢掉行号** | 同上红 | ✅ 红（`实际: 密钥文件格式不对 1`） |
| M-B | 两个子命令**共用一张开关表** | 开关表用例红 | ✅ 红（`TestExitCode` 的 2 个子用例 + `TestParseCommand_两个子命令各用各的开关表`） |
| M-C | **配置文件覆盖命令行**（顺序反了） | `TestParseCommand_命令行覆盖配置文件` 红 | ✅ 红 |
| M-D | `runAgent` 不打 stdout 提示 | T51.14 红 | ✅ 红（`main_test.go:167`） |
| M-F | `OnError` 里**把密钥打出去** | "出错行里不许出现密钥" 断言红 | ✅ 红（两条都红，且 `main_test.go` 的失败信息里能看到密钥确实进了 stderr） |
| M-G | 未知子命令改成退出码 **2** | `TestExitCode` 红 | ✅ 红 |
| M-H | 没给子命令改成退出码 **1** | `TestExitCode` 红 | ✅ 红 |
| M-I | 空密钥文件**不再报错** | `TestLoadSecrets_空文件报错` 红 | ✅ 红 |
| M-J | `OnError` **不打印错误正文** | 状态码断言红 | ✅ 红（`实际: 控制面: 节点 node-b 出错`） |
| **M-K** | **`exitCode` 的成功路径 `return 0` → `return 1`** | **应该红** | ❌ **绿** ⇒ **M-1** |

⇒ 除 M-K 外，**全部断言都有牙**；**没有恒真断言，没有"只断言不报错"的弱断言**。
M-F/M-J 特别说明：`T51.15` 不只断言"有出错行"，还断言**行里有状态码**、**行里没有密钥** ⇒ 强断言。

### 3.2 并发 / 竞态 ✅

- `notifyWriter`（`main_test.go:30-76`）：`buf` 由 `sync.Mutex` 保护，`ch` 容量 1 + **非阻塞**发送。
  **不会丢唤醒**：发送被丢弃只可能发生在"通道里已有一个令牌"时，而此时 `waitFor` 的下一次 `select` 一定会消费那个令牌并**重新检查条件**，
  而缓冲区累积了所有写入 ⇒ 条件成立时必然被看到。
- `waitFor` 的顺序是"**先查条件、再阻塞**" ⇒ 事件在检查与阻塞之间到达也不会丢。
- **超时是失败不是通过**：`waitFor` 超时走 `t.Fatalf` ⇒ 用例**变红**（M14 变异正是靠它变红的）⇒
  **没有把"超时"当成"成功"而掩盖问题**。
- `t.Fatalf` 全部在**测试 goroutine** 里调用（`waitFor` 是测试 goroutine 直接调用的）⇒ 没有 `t.Fatal` 在非测试 goroutine 的老问题。
- 没有裸 `time.Sleep`：等待靠 channel 唤醒 + 假主控的请求信号，`time.NewTimer` / `time.After` 只做**超时兜底**。
- `-race` **本机跑不了**（无 gcc，`-race requires cgo`）⇒ 人工核 + `go test ./cmd/control/ -count=5` 连续 5 轮全绿、无抖动。

### 3.3 错误信息里不回显凭据 ✅

逐条核过 `cmd/control/main.go` 的全部错误出口：

| 出口 | 文本 | 会不会带凭据 |
|---|---|---|
| `main.go:243` | `master 需要 -secrets-file` | 否 |
| `main.go:247` | `读密钥文件 %s 失败: %w` | 否（只有路径；路径不是凭据） |
| `main.go:259` | `密钥文件第 %d 行不是 \`节点名=密钥\`` | 否（**刻意不回显该行内容**——那行里就有密钥） |
| `main.go:264` | `密钥文件里没有节点` | 否 |
| `main.go:113/126` | 用法 / 未知子命令 | 否 |
| `main.go:227` | `控制面: 节点 %s 出错: %v` | 否（上游 `agent` 的 err 已保证不含密钥；`err` 里唯一的动态部分是 HTTP 状态码与 URL，URL = `MasterURL+path`，不含密钥） |
| `main.go:88` | `error: %v` | 同上 |

- 密钥**只进请求头**（`agent` 侧 `Authorization: Bearer`），**不进 URL、不进 body、不进日志**。
- **上游响应体不回显**（`agent.post` 里 `不回显响应体` 的注释属实）。
- `git grep` 全量扫过三个新文件：无邮箱、无 `sk-`、无 `Bearer <长串>`、无 `password`/`apikey`。
- 测试逐条断言 `!strings.Contains(err.Error(), testSecret)`。
- 唯一理论上的"URL 带凭据"场景是运维自己把 `http://user:pass@host` 写进 `-master` ——
  Go 的 `net/http` 会用 `stripPassword` 把 URL 里的**密码**抹成 `***`（用户名不抹），且这是上游 `agent` 包的既有行为 ⇒ **不构成本卡缺陷**。

### 3.4 其余判定项

- **`runAgent` 的 stderr 接线**：见 **M-2**（结论：**当前形态可接受**）。
- **`-node-id` 留空 ⇒ 节点名为空**：见 **M-3**（结论：**Minor**，且修它要动 `internal/control/agent` ⇒ 本卡禁改 ⇒ 属上游遗留）。
- **`exitCode` 的"0 路径"测试取舍**：见 **M-1**（结论：**取舍本身合理**，但断言缺一层 ⇒ Minor）。
- **漏掉的错误路径**：`loadSecrets` 读不到文件（**已覆盖**：`main_test.go:571`）、配置文件语法错、`${NAME}` 未定义、
  `-config` 缺路径、`master` 的 `ttl <= heartbeat-interval`、`agent` 缺 `-secret` ——
  **后四类全部已在上游包覆盖并有测试**（`internal/cliconf` 的 `TestConfigFileArgs_BadLineReportsLineNumber` /
  `TestExpandEnv_MissingVariable` / `TestConfigFileArgs_MissingFile`；`internal/control/master` 的 `New` 校验；
  `internal/control/agent` 的 `New` 校验），`cmd/control` 这一层只做**透传**（错误 ⇒ `exit 1`）。
  ⇒ **不是遗漏，是分层合理**；只是"透传 ⇒ 退出码 1"这一层没有断言 ⇒ 归入 M-5。
- **越权 / 第三方依赖**：无。`go.mod` / `go.sum` 未动；`cmd/control` 只 import 标准库 + 4 个内部包。

---

## 四、缺陷清单

### Critical（0）

无。

### Important（0）

无。

### Minor（5）

**M-1 · 「退出码 0」这条契约在断言层面是空的** —— `cmd/control/main.go:91`
> `exitCode` 的成功路径 `return 0` 被改成 `return 1`，**全包仍然绿**（变异探针 M-K 实测）。
> `main_test.go:455` 的 `TestExitCode_成功时是0` 只验证了**前提**（`run` 返回 nil），**没有验证结论**（退出码 0）——
> 用例名与它实际断言的东西对不上。
> *成因是合理的*：`exitCode` 自己的 ctx 来自 `signal.NotifyContext`，测试无法注入；Windows 上也无法给自己发 SIGINT/SIGTERM。
> *建议（下一轮，不阻塞）*：把"结果 ⇒ 退出码"的判定抽成一个纯函数（例如 `codeFor(parseErr, runErr error) int`）再测；
> 或把 `exitCode` 改成可注入 ctx（会偏离 §3.5 的逐字要求，需协调方拍板）。
> **注**：今天这段代码是**对的**（`run` 返回 nil ⇒ `return 0`），这是**回归防护的缺口**，不是功能缺陷。

**M-2 · `OnError` 同步写 stderr ⇒ stderr 卡住会把 agent 的心跳循环整个卡住** —— `cmd/control/main.go:226-228`
> `agent.Config.OnError` 在 agent 主循环里被**同步**调用，而它的文档明写"回调必须快速返回、不要阻塞"。
> 现在是直接 `fmt.Fprintf(stderr, …)`：若 stderr 是管道且读端卡住（缓冲满 / 日志采集器停摆），
> 这一写会**阻塞在 agent 的注册/心跳循环里** ⇒ 节点事实上失联（主控那边会被扫成 suspect/lost；
> 按 **D3** 不会回收租约，所以不致命，但节点确实掉线了）。另外 `Fprintf` 的返回值被丢弃 ⇒ 写失败静默。
> *判定*：**当前形态可接受**——与 §3.5 参考实现逐字一致（brief 明文照抄），且绝大多数部署下 stderr 是终端/文件，写入不会长时间阻塞。
> *建议（P5-2 / P5-4 处置）*：走"有缓冲的 channel + 独立日志 goroutine"，或至少记下写失败。

**M-3 · `-node-id` 留空时，出错行里的节点名是空的** —— `cmd/control/main.go:227`、`:233`
> `agent.New` 在 `-node-id` 留空时**自己取主机名**，而 `agent.Agent` 没暴露 `NodeID()`（Task 2 的包），
> ⇒ 打印的节点名是 `""`。**影响比"日志可读性"略大一点**：恰恰是排障最需要的那一行
> （`控制面: 节点  出错: agent: 主控返回状态码 500`）**没有节点身份**。
> *判定*：**Minor**。注册用的 `node_id` 本身是对的 ⇒ **不影响功能**；
> 修它要改 `internal/control/agent` ⇒ **本卡硬约束禁改** ⇒ 属上游遗留，brief 也已把它标为"已知小瑕疵"。
> 建议留给 Task 2 的后续或 P5-2/P5-4（`agent` 暴露一个 `NodeID()` 读方法）。

**M-4 · `http.Server` 只设了 `ReadHeaderTimeout`，没有 `IdleTimeout` / `WriteTimeout`** —— `cmd/control/main.go:186-189`
> 慢速 body 的 POST 可以把连接一直占着（`master` 侧有 1 MiB 的 `maxBodyBytes` 上限，但**不限速**）。
> *判定*：**Minor**。默认只听回环；多节点部署模板里也明写了"前面有防火墙/白名单兜着" ⇒ 风险可控。

**M-5 · 两处"透传型"缺口 + 一处文档索引（均不阻塞）**
> ① `cmd/control/main.go:88`：上游的错误（配置文件语法错 / `${NAME}` 未定义 / `-config` 缺路径 / `ttl<=interval` / 缺 `-secret`）
>    在 `cmd/control` 这一层只是**透传 ⇒ 退出码 1**，**没有为"透传 ⇒ 1"补断言**（上游包已各自覆盖）。
>    *建议*：加一条"配置文件语法错 ⇒ 退出码 1 且文案带行号"的用例即可闭合。
> ② `cmd/control/main_test.go:95`：`runMaster` 与 `runAgent` **没有在同一条用例里对接过**
>    （当前 `runMaster` 的地址在解析期固定，没有可注入的 listener ⇒ 无缝可钻）。
>    *判定*：**Minor**（两条路径各自被覆盖，不影响判定）。
> ③ `config/README.md` 的模板清单里**没有** `control.example.conf` —— brief 明令**不许**改 `config/README.md`
>    ⇒ **不是本卡缺陷**，留给协调方补一条索引。

---

## 五、验收命令与实测输出（评审者独立跑过）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID go build ./...
BUILD_OK
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID go vet ./...
VET_OK
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID go test ./... -count=1
ok  	gptrgtry/cmd/control	3.578s
ok  	gptrgtry/cmd/gateway	4.684s
ok  	gptrgtry/cmd/regtest	0.639s
... （共 31 行，0 fail，3 个包无测试文件）
```

```
$ git show :cmd/control/main.go      | gofmt -d      # 空
$ git show :cmd/control/main_test.go | gofmt -d      # 空
$ go test ./cmd/control/ -count=5                    # ok,7.020s（5 轮无抖动）
```

- `-race` **本机跑不了**（`cgo: C compiler "gcc" not found`）⇒ 竞态结论来自人工分析（见 §3.2），非工具产出。
- 全程 `env -u OPENAI_*` ⇒ **不会**去 `auth.openai.com` 换 token；`cmd/control` 的测试也**没有**设置任何 `OPENAI_*`。

---

## 六、复核方法说明（可复现）

- **未修改仓库任何文件**：`git status --porcelain` 全程为空；`cmd/control/main.go` 的 md5
  `20a1f1163860941ea46d1f4ee39ab473` 与索引 blob **一致**。
- 所有变异都在**仓库外**的干净副本上做：`git archive 8000a52 | tar -x -C D:/tmp/ctl-review`；
  探针脚本用完即删，未进入仓库。
- 逐字比对方法：把 brief 的 §3.5 / §3.6 代码块抽出来，与 `git show :<file>` 的 sha1 / unified diff 比对。

---

## 七、给协调方的收口建议

1. **Task 3 收口**：规格 ✅、质量 **Approved**、0 Critical、0 Important、5 Minor（M-1 ~ M-5）。
2. **M-1** 建议排进下一次 `cmd/control` 的小修（纯测试侧改动，不动 §3.5 的实现）。
3. **M-2 / M-3** 建议分别登记到 P5-2 / P5-4（都需要动 `internal/control/**`，本卡禁改）。
4. **M-5 ③**：`config/README.md` 的模板清单补一行 `control.example.conf`（协调方统一改）。
