# P5-1 Task 3 报告 —— `cmd/control` 二进制 + `config/control.example.conf`

> 本报告对应 `docs/orchestration/tasks/P5-1.md` 的 **Task 3**
> (任务书:`.superpowers/sdd/2026-12-03-p5-1-node-registration-health/task-3-brief.md`,
> BASE 提交 `1942863`)。
> **卡片本身未改动**(状态由协调方统一改写)。
> Task 1(`internal/control/protocol.go` + `internal/control/master/**`)与
> Task 2(`internal/control/agent/agent.go`)**一个字节未动** —— 本卡只是把它们**拼起来**。

---

## 1. 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE** |
| 新增文件 | `cmd/control/main.go`、`cmd/control/main_test.go`、`config/control.example.conf`(**只有这三个**) |
| 改动文件 | 无。`internal/control/**`、`internal/pool`、`internal/token`、`internal/usage`、`internal/gateway`、`internal/cliconf`、`cmd/gateway`、`config/gateway.example.conf`、`config/README.md`、`docs/gateway-ops.md`、`docs/orchestration/tasks/P5-1.md` **全部零改动** |
| 提交 | 两个:`8000a52`(三个交付物)、本报告的提交(见 §11) |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**(31 个包 ok,0 fail) |
| 格式 | `git show :cmd/control/main.go \| gofmt -d` ⇒ **空**;`git show :cmd/control/main_test.go \| gofmt -d` ⇒ **空** |
| 变异自证 | **P51-M14** 一条按预期变红(红在 T51.15 的**断言**上 —— 不是编译失败、不是 panic),用**仓库外**的干净副本 `cp` 回去 + `md5sum` 校验还原(见 §8) |
| 第三方依赖 | **零** —— 只用标准库(`go.mod` / `go.sum` 一个字未动) |
| 真实凭据 | **零** —— 测试里只有占位值 `test-control-secret` |

---

## 2. 三个交付物与 `file:line`

### 2.1 `cmd/control/main.go`(267 行,按 brief §3.5 的参考实现**逐字**抄)

| 符号 | 位置 | 说明 |
|---|---|---|
| `package main` | `main.go:1` | 包注释:「控制面」入口 + ⚠️ 凭据只从命令行 / 环境变量 / `${NAME}` 来 |
| `cmdMaster` / `cmdAgent` | `main.go:34` | 两个子命令名 |
| `defaultAddr` | `main.go:42` | `127.0.0.1:9000` —— ⚠️ **默认只听回环** |
| `options` | `main.go:45` | master 侧(`addr`/`secretsFile`/`interval`/`ttl`/`grace`)+ agent 侧(`masterURL`/`nodeID`/`secret`/`nodeAddr`) |
| `command` | `main.go:61` | 解析结果:`name` + `opts` |
| `main` | `main.go:66` | `os.Exit(exitCode(os.Args[1:], os.Stdout, os.Stderr))` |
| `exitCode` | `main.go:71` | **可测版本**的 main:`flag.ErrHelp` ⇒ 2、`errUsage` ⇒ 2(打印用法)、其它错 ⇒ 1、`run` 返回 nil ⇒ 0 |
| `errUsage` | `main.go:95` | 只包「**没给子命令**」那一条 ⇒ **未知子命令不是 2** |
| `printUsage` | `main.go:98` | 两行用法 |
| `parseCommand` | `main.go:107` | ① `cliconf.SplitConfigArg` 摘 `-config`;② `rest[0]` 当**子命令**;③ 两个子命令**各用各的开关表**;④ 配置文件参数排在命令行**前面**(命令行覆盖文件) |
| `registerMasterFlags` | `main.go:144` | `-addr` / `-secrets-file` / `-heartbeat-interval` / `-ttl` / `-grace` |
| `registerAgentFlags` | `main.go:153` | `-master` / `-node-id` / `-secret` / `-node-addr` |
| `run` | `main.go:162` | 按子命令分发;⚠️ **把 `stderr` 传给 `runAgent`**(第五轮订正的关键) |
| `runMaster` | `main.go:173` | 读密钥表 → `master.New` → `master.NewServer(...).Handler()` → `net.Listen` → 打印「控制面已启动」→ ctx 取消 ⇒ 优雅 `Shutdown` |
| `runAgent` | `main.go:213` | `agent.New(agent.Config{...})` + **`OnError` 接线**(`main.go:220-226`)→ `a.Run(ctx)` |
| `loadSecrets` | `main.go:241` | 「节点名 → 密钥」表:`#` 注释跳过、空行跳过、格式不对**报错并指出行号**、空文件报错 |

⚠️ **从上游只读、不改**:
`internal/control` 读了 `DefaultHeartbeatInterval` / `DefaultTTL` / `DefaultGrace` / `PathRegister` / `PathHeartbeat` / `PathNodes` / `PathHealth` / `NodeListResponse` / `NodeInfo` / `RegisterResponse` / `StateHealthy`;
`internal/control/master` 读了 `New` / `Options` / `NewServer`;
`internal/control/agent` 读了 `New` / `Config` / `Run`;
`internal/cliconf` 读了 `SplitConfigArg` / `ConfigFileArgs`。

### 2.2 `cmd/control/main_test.go`(669 行)

| 测试 | 位置 | 覆盖 |
|---|---|---|
| `TestT51_14_Agent注册进主控_主控列表里有它且状态健康` | `main_test.go:95` | **T51.14**:真主控(`master.New` + `master.NewServer`)+ `httptest` ⇒ agent 注册进去 ⇒ **列表里有该节点、状态 `healthy`**、`version`/`addr` 原样上报 |
| `TestT51_14_节点名与密钥不匹配时主控回403` | `main_test.go:187` | Task 1 的护栏:拿 A 的密钥自称 B ⇒ 主控 **403** ⇒ stderr 上有出错行且**不含密钥** |
| `TestRunMaster_起真服务器` | `main_test.go:215` | `runMaster` 装配路径:端口写 `0` ⇒ 临时端口;`/control/v1/health` 回 `{"status":"ok"}` |
| `TestT51_15_注册路径回500时stderr有出错行` | `main_test.go:279` | **T51.15 主用例**:注册路径回 500 ⇒ **stderr 上出现出错行**、含状态码 500、**不含密钥** |
| `TestT51_15_心跳404不算错` | `main_test.go:321` | **T51.15 对照用例**:心跳 404(「请重新注册」)⇒ **stderr 上没有出错行** |
| `TestExitCode_命令行口径` | `main_test.go:378` | 8 个子用例:没给子命令 ⇒ 2、未知子命令 ⇒ **1**、**开关写在子命令前面 ⇒ 1**、未知开关 ⇒ 1、`master` 不认 `-secret` ⇒ 1、`agent` 不认 `-secrets-file` ⇒ 1、`-h` ⇒ 2、`agent` 缺主控地址 ⇒ 1 |
| `TestExitCode_成功时是0` | `main_test.go:455` | `run()` 返回 nil ⇒ 退出码 0 的那条路径 |
| `TestLoadSecrets_跳过注释与空行` | `main_test.go:479` | **loadSecrets 第 1 条** |
| `TestLoadSecrets_格式不对要报错` | `main_test.go:510` | **loadSecrets 第 2 条**(4 个子用例:没有等号 / 节点名为空 / 密钥为空 / **行号要指出来**) |
| `TestLoadSecrets_空文件报错` | `main_test.go:544` | **loadSecrets 第 3 条**(只有注释也算空) |
| `TestLoadSecrets_没给路径` | `main_test.go:560` | `master 需要 -secrets-file` |
| `TestLoadSecrets_文件不存在` | `main_test.go:571` | 读文件失败的分支 |
| `TestParseCommand_读配置文件` | `main_test.go:586` | `-config path master` ⇒ 开关从文件里读出来 |
| `TestParseCommand_配置文件的密钥走环境变量` | `main_test.go:613` | `-secret=${CONTROL_TEST_SECRET}` ⇒ 展开成环境变量的值 |
| `TestParseCommand_命令行覆盖配置文件` | `main_test.go:636` | 文件参数在前、命令行在后 ⇒ 命令行赢 |
| `TestParseCommand_两个子命令各用各的开关表` | `main_test.go:652` | **D11**:master 不认 `-secret`、agent 不认 `-secrets-file` |

测试 helper:`notifyWriter`(`main_test.go:28`)——
**「写完就通知」的并发安全 writer**,被测代码一写测试就醒
⇒ **测试里一个裸 `time.Sleep` 都没有**(只用 `time.NewTimer` 做超时兜底,不是等待手段);
`agentCommand`(`main_test.go:76`)、占位常量 `testSecret` / `testNodeID`(`main_test.go:17`)。

### 2.3 `config/control.example.conf`(49 行,按 brief §3.6 的模板抄)

| 段 | 位置 | 说明 |
|---|---|---|
| 头部说明 | `control.example.conf:1` | 用法 / 格式规则(**只认 `-开关=值`**) / `${NAME}` 展开 / ⚠️ 填好的文件不要提交 |
| master 段 | `control.example.conf:15` | `-addr` / `-secrets-file` / `-heartbeat-interval` / `-ttl` / `-grace`(全部注释掉) |
| agent 段 | `control.example.conf:34` | `-master` / `-node-id` / `-secret=${CONTROL_SECRET}`(全部注释掉) |

⚠️ **模板里只有路径、没有密钥**;按 brief 的 D7 要求,注释里额外提醒了
**「密钥表里的节点名必须与节点自己的 `-node-id` 一致,否则主控回 403」**。

---

## 3. T51.14 端到端 —— 实测输出

### 3.1 测试内(真主控 + 真 agent,`httptest` 临时端口)

```
$ go test ./cmd/control/ -count=1 -run TestT51_14 -v
=== RUN   TestT51_14_Agent注册进主控_主控列表里有它且状态健康
--- PASS: TestT51_14_Agent注册进主控_主控列表里有它且状态健康 (0.01s)
=== RUN   TestT51_14_节点名与密钥不匹配时主控回403
--- PASS: TestT51_14_节点名与密钥不匹配时主控回403 (0.00s)
=== RUN   TestRunMaster_起真服务器
--- PASS: TestRunMaster_起真服务器 (0.02s)
```

断言要点:主控列表里**恰好 1 个节点**、`node_id == "node-a"`、
**`state == "healthy"`**、`version == "control/1"`、`addr == "127.0.0.1:9100"`;
正常流程下 **stderr 上没有出错行**。

### 3.2 仓库外实测(真二进制、真主控、真 agent)

```
$ control.exe master -addr=127.0.0.1:19002 -secrets-file=ok.secrets
控制面已启动: 127.0.0.1:19002

$ control.exe agent -master=http://127.0.0.1:19002 -node-id=node-a \
      -secret=test-control-secret -node-addr=127.0.0.1:9100
节点 node-a 开始向 http://127.0.0.1:19002 注册

$ curl -s -H "Authorization: Bearer test-control-secret" \
      http://127.0.0.1:19002/control/v1/nodes
{"nodes":[{"node_id":"node-a","session_id":"a47819280f29484e13e5b17e9ef025d0",
"addr":"127.0.0.1:9100","version":"control/1",
"started_at":"2026-12-03T16:01:56.8122802Z","state":"healthy",
"last_heartbeat":"2026-12-03T16:01:56.8144629Z",
"registered_at":"2026-12-03T16:01:56.8144629Z"}]}

$ curl -s http://127.0.0.1:19002/control/v1/health
{"nodes":1,"status":"ok"}
```

⇒ **节点出现在主控列表里、状态是 `healthy`**(T51.14 达成)。
⚠️ 上面用的是**占位密钥** `test-control-secret`,不是真实凭据。

---

## 4. T51.15 agent 出错的可见性 —— 实测输出

### 4.1 注册路径回 500(主用例)

仓库外实测(假主控的注册路径回 500,心跳路径回 404):

```
$ control.exe agent -master=http://127.0.0.1:19004 -node-id=node-a \
      -secret=test-control-secret
--- stdout ---
节点 node-a 开始向 http://127.0.0.1:19004 注册
--- stderr ---
控制面: 节点 node-a 出错: agent: 主控返回状态码 500
控制面: 节点 node-a 出错: agent: 主控返回状态码 500
控制面: 节点 node-a 出错: agent: 主控返回状态码 500

$ grep -c "test-control-secret" agent500b.err
0
```

⇒ **stderr 上确实有出错行**(不是静默重试);出错行里**密钥出现次数 = 0**。
⚠️ 错误文本只有状态码,**不回显响应体**、不回显密钥。

测试内实测:

```
$ go test ./cmd/control/ -count=1 -run TestT51_15 -v
=== RUN   TestT51_15_注册路径回500时stderr有出错行
--- PASS: TestT51_15_注册路径回500时stderr有出错行 (0.00s)
=== RUN   TestT51_15_心跳404不算错
--- PASS: TestT51_15_心跳404不算错 (1.00s)
```

### 4.2 404 不算错(对照用例)

- 假主控:注册回 200(心跳间隔给 1 秒)、**心跳回 404**。
- 用例等**真的收到心跳请求**之后才断言 ⇒ **不是靠 sleep 猜的**。
- 断言:`stderr` 上**没有**「出错」字样 ⇒ **通过**。

⚠️ **口径说明(上游 agent 的既定语义,本卡照抄未改)**:
`agent` 的 `OnError` 钩子**心跳 404 不通知**(「主控不认识我 ⇒ 重新注册」是正常流程),
但**注册路径的 404 仍通知**(主控的注册端点正常只回 200/400/401/403,
真回 404 说明部署事故,不该被静默)。
⇒ 「404 不算错」这条本卡验的是**心跳路径**;注册路径的 404 报错是**故意**的。

---

## 5. 命令行退出码口径 —— 实测输出

全部用真二进制跑出来(`cmd/gateway` 同一套口径:**2 = 用法错误 / 1 = 其它错误 / 0 = 成功**):

| # | 情形 | 命令 | stderr | 退出码 |
|---|---|---|---|---|
| 1 | **没给子命令** | `control` | `error: 用法不对: 要给子命令 master / agent` + `用法:` 两行 | **2** |
| 2 | **未知子命令** | `control bogus` | `error: 未知子命令 "bogus"(可用:master / agent)` | **1** |
| 3 | **开关写在子命令前面** | `control -addr=127.0.0.1:9000 master` | `error: 未知子命令 "-addr=127.0.0.1:9000"(可用:master / agent)` | **1** |
| 4 | **未知开关** | `control master -nope=1` | `flag provided but not defined: -nope` + flag 用法 | **1** |
| 5 | **master 不认 agent 的 `-secret`** | `control master -secret=x` | `flag provided but not defined: -secret` + flag 用法 | **1** |
| 6 | **agent 不认 master 的 `-secrets-file`** | `control agent -secrets-file=x` | `flag provided but not defined: -secrets-file` + flag 用法 | **1** |
| 7 | **`-h`** | `control master -h` | flag 自己打的 `Usage of control:` | **2** |
| 8 | **agent 缺主控地址** | `control agent -secret=test-control-secret` | `error: agent: 必须给主控地址` | **1** |
| 9 | **成功** | `run()` 返回 nil(主控优雅退出) | — | **0** |

⚠️ **第 3 条是本轮特别要求覆盖的**:`parseCommand` 取 `rest[0]` 当子命令
⇒ **开关必须写在子命令后面**(`control master -addr=...` 才对;
`control -config path master` 也对,因为 `-config` 由 `cliconf.SplitConfigArg` 单独摘走)。

⚠️ **第 9 条的说明**:`exitCode` 自己的 ctx 来自 `signal.NotifyContext`(只有真信号能取消),
测试里没法注入 ⇒ 「退出码 0」这条路径改用 `run(ctx, ...)` + 我们自己的已取消 ctx 验证
(`TestExitCode_成功时是0`):`runMaster` 走「优雅退出」分支 ⇒ 返回 `nil` ⇒ `exitCode` 会返回 0。

---

## 6. `loadSecrets` 三条 —— 实测输出

| # | 口径 | 输入 | 实测输出 | 退出码 |
|---|---|---|---|---|
| 1 | **跳过注释与空行** | `# 注释` + 空行 + `node-a=test-control-secret` + `#node-b=...` + `node-c=second-secret` | 解析出 **2** 个节点(`node-a`、`node-c`);**注释掉的 `node-b` 不进表**;无报错 | 0 |
| 2 | **格式不对要报错(行号指出来)** | `# 注释` / `node-a=...` / `坏行` | `error: 密钥文件第 3 行不是 `节点名=密钥`` | **1** |
| 3 | **空文件报错** | 只有 `# 只有注释` + 空行 | `error: 密钥文件里没有节点` | **1** |

补充两条(同一函数):

- 没给路径:`error: master 需要 -secrets-file` ⇒ 退出码 1。
- 文件不存在:`error: 读密钥文件 <路径> 失败: open <路径>: The system cannot find the file specified.` ⇒ 退出码 1。

⚠️ **错误文本里没有密钥**:测试里对每一条格式错误都断言了
`!strings.Contains(err.Error(), testSecret)`。

---

## 7. 索引版 `gofmt -d`

```
$ git show :cmd/control/main.go | gofmt -d
(空)
$ git show :cmd/control/main_test.go | gofmt -d
(空)
```

⚠️ `core.autocrlf=true` ⇒ 工作区 CRLF、索引 LF ⇒ **只看索引版**
(`gofmt -l` 会把全仓 CRLF 文件都列出来,那是假的)。
⚠️ **没有对全仓跑 `gofmt -w`**。

---

## 8. 变异自证(P51-M14)

### 8.1 变异点与锚点

- **变异**:`runAgent` 里给 `agent.Config` 接的 `OnError` 那**整块**去掉
  (`cmd/control/main.go:220-226`)。
- **锚点**(逐字):`OnError: func(err error) {`
- **锚点命中数**:**1**
  (实测 `grep -c "OnError: func(err error) {" cmd/control/main.go` ⇒ `1`;
  整块锚点 `OnError: func(err error) {\n\t\t\tfmt.Fprintf(stderr, "控制面: 节点 %s 出错: %v\\n", cmd.opts.nodeID, err)\n\t\t},`
  的命中数同样是 **1**)。

### 8.2 红在哪(实测)

```
$ go build ./cmd/control/
BUILD OK(编译没坏 ⇒ 不是假红)

$ go test ./cmd/control/ -count=1 -v
--- PASS: TestT51_14_Agent注册进主控_主控列表里有它且状态健康 (0.01s)
--- FAIL: TestT51_14_节点名与密钥不匹配时主控回403 (10.00s)
--- PASS: TestRunMaster_起真服务器 (0.01s)
--- FAIL: TestT51_15_注册路径回500时stderr有出错行 (10.00s)
--- PASS: TestT51_15_心跳404不算错 (1.00s)
--- PASS: TestExitCode_命令行口径 (0.00s)
--- PASS: TestExitCode_成功时是0 (0.01s)
--- PASS: TestLoadSecrets_跳过注释与空行 (0.01s)
--- PASS: TestLoadSecrets_格式不对要报错 (0.02s)
--- PASS: TestLoadSecrets_空文件报错 (0.01s)
--- PASS: TestLoadSecrets_没给路径 (0.00s)
--- PASS: TestLoadSecrets_文件不存在 (0.00s)
--- PASS: TestParseCommand_读配置文件 (0.02s)
--- PASS: TestParseCommand_配置文件的密钥走环境变量 (0.02s)
--- PASS: TestParseCommand_命令行覆盖配置文件 (0.00s)
--- PASS: TestParseCommand_两个子命令各用各的开关表 (0.00s)
FAIL
FAIL    gptrgtry/cmd/control    22.799s
```

失败明细:

```
=== RUN   TestT51_15_注册路径回500时stderr有出错行
    main_test.go:298: 超时(stderr 上出现出错行):等不到条件成立,当前内容=""
--- FAIL: TestT51_15_注册路径回500时stderr有出错行 (10.00s)
```

- **红在 T51.15**(brief §变异自证表写的目标用例)—— 与预期一致。
  (附带把「403 ⇒ 也要有出错行」那条也打红了 —— 它同样依赖 `OnError`。)
- ⚠️ **不是假红**:变异体**本身编译通过**(`go build ./cmd/control/` ⇒ BUILD OK;
  删掉整块后 `runAgent` 的 `stderr` 形参变成未使用 —— **Go 允许未使用的形参**,
  所以不会编译失败),红的是**断言**(`等不到条件成立`),**没有 panic**。
- 红因说得通:去掉 `OnError` 接线 ⇒ agent 的 `reportError` 因为 `cfg.OnError == nil` 直接返回
  ⇒ **一条错误都不往 stderr 写** ⇒ 断言「stderr 上有出错行」超时失败。
  这正是 brief 要防的那条回归:**节点失联时静默重试、运维零抓手**。

### 8.3 还原纪律

- 变异前先把干净文件拷到**仓库外**:`cp cmd/control/main.go /tmp/ctl_mut/main.go.clean`。
- 还原用 `cp /tmp/ctl_mut/main.go.clean cmd/control/main.go` + `md5sum` 校验
  (还原后两者 md5 均为 `20a1f1163860941ea46d1f4ee39ab473`;
  变异前工作区与干净副本的 md5 也相同 ⇒ 变异确实只动过这一块)。
- ⚠️ **没有用 `git checkout --` / `git restore`**。
- 还原后 `git diff -- cmd/control/main.go cmd/control/main_test.go config/control.example.conf`
  **零输出**(工作区与索引完全一致),并复跑全包确认绿(见 §9)。
- ⚠️ 变异脚本是**临时探针**(`tmp_mutate.py`),**用完即删**,没有混进提交;
  仓库外的干净副本在 `/tmp`,也没进仓库。

---

## 9. 全仓验收

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && ... go vet ./... && ... go test ./... -count=1
BUILD OK
VET OK
ok      gptrgtry/cmd/control                  3.466s
ok      gptrgtry/cmd/gateway                  4.442s
ok      gptrgtry/cmd/regtest                  0.504s
ok      gptrgtry/internal/auth                0.215s
ok      gptrgtry/internal/browserfp           0.669s
ok      gptrgtry/internal/cliconf             0.690s
?       gptrgtry/internal/control             [no test files]
ok      gptrgtry/internal/control/agent       2.299s
ok      gptrgtry/internal/control/master      2.806s
ok      gptrgtry/internal/fingerprint         0.672s
ok      gptrgtry/internal/gateway             0.317s
ok      gptrgtry/internal/httpclient          0.905s
?       gptrgtry/internal/httpclient/bogdanfinn [no test files]
ok      gptrgtry/internal/imgapi              0.589s
ok      gptrgtry/internal/mailbox             1.794s
?       gptrgtry/internal/mailbox/mailclient  [no test files]
ok      gptrgtry/internal/pkce                0.664s
ok      gptrgtry/internal/pool                5.163s
ok      gptrgtry/internal/pool/authrefresh    0.200s
ok      gptrgtry/internal/pool/errmap         0.814s
ok      gptrgtry/internal/pool/imgquota       0.313s
ok      gptrgtry/internal/pool/sqlite         3.005s
ok      gptrgtry/internal/prooftoken          0.930s
ok      gptrgtry/internal/proxy               0.276s
ok      gptrgtry/internal/register            0.354s
ok      gptrgtry/internal/sentinel            0.400s
ok      gptrgtry/internal/so                  0.580s
ok      gptrgtry/internal/token               1.588s
ok      gptrgtry/internal/totp                0.455s
ok      gptrgtry/internal/turnstile            0.926s
ok      gptrgtry/internal/usage               1.628s
ok      gptrgtry/internal/util                0.670s
```

⇒ **全绿,0 fail**;`internal/control/agent` 与 `internal/control/master` 都绿
⇒ **没有破坏 Task 1 / Task 2**。

⚠️ **所有 go 命令都剥掉了 `OPENAI_*`**
(`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID`)
⇒ 不会去 `auth.openai.com` 换 token,把运营的号轮换掉。

---

## 10. 边界自查

| 检查项 | 结果 |
|---|---|
| 只新建三个文件 | ✅ `cmd/control/main.go` + `cmd/control/main_test.go` + `config/control.example.conf` |
| `internal/control/**` 动了吗 | ✅ **零改动** —— 只**只读调用** `master.New` / `master.NewServer` / `agent.New` / `agent.Config` |
| `internal/cliconf` 动了吗 | ✅ **零改动** —— 只调 `SplitConfigArg` / `ConfigFileArgs` |
| `internal/pool` / `internal/token` / `internal/usage` / `internal/gateway` / `cmd/gateway` / `config/gateway.example.conf` / `config/README.md` / `docs/gateway-ops.md` 动了吗 | ✅ **零改动** |
| 动 `docs/orchestration/tasks/P5-1.md` 了吗 | ✅ **没有** |
| 第三方依赖 | ✅ **零** —— 只用标准库;`go.mod` / `go.sum` 未动 |
| 真实凭据(邮箱/密码/token/代理口令) | ✅ **零** —— 测试里只有 `test-control-secret` / `second-secret` 这类占位值 |
| 测试访问真实域名 | ✅ **没有** —— 全部 `httptest` 本地服务器;仓库外实测也只连 `127.0.0.1` |
| 错误信息里回显凭据 | ✅ **没有** —— 出错行、错误文本、URL 里都没有密钥(测试逐条断言) |
| 测试里有裸 `time.Sleep` | ✅ **没有** —— 等待靠 `notifyWriter` 的 channel 唤醒 + 假主控的请求信号;`time.NewTimer` 只做超时兜底 |
| 注释语言 | ✅ 中文;标识符英文;注释说「为什么」(默认只听回环、为什么分两张开关表、为什么要接 `OnError`、为什么密钥不进 URL) |
| 提交方式 | ✅ **显式 pathspec**,没有 `git add -A` / `git add .` |
| 临时探针 | ✅ 变异脚本 `tmp_mutate.py` **用完即删**;干净副本与假主控在**仓库外**的 `/tmp`;工作区无残留 |

⚠️ **工作区里 `docs/orchestration/README.md` 有别人的未提交改动**(协调方把 P5-1 标成「正在做」)
—— **我没有碰它,也没有把它加进提交**。

---

## 11. 提交

```
git add -- cmd/control/main.go cmd/control/main_test.go config/control.example.conf
git commit -m "feat(control): 控制面二进制(master + agent)+ 配置文件模板

Co-Authored-By: Claude Code <noreply@anthropic.com>"

git add -- docs/orchestration/reports/P5-1-task3-report.md
git commit -m "docs(orchestration): P5-1 Task 3 报告 —— cmd/control 二进制

Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

⚠️ **没有 push**(本仓库没有远端;且账本上的 git 历史凭据残留(P0-8 / X-1)尚未获用户拍板)。

实际提交:

- `8000a52` —— `feat(control): 控制面二进制(master + agent)+ 配置文件模板`(3 files changed, 985 insertions)
- 本报告(`docs(orchestration): P5-1 Task 3 报告 —— cmd/control 二进制`)是紧随其后的第二个提交
  —— ⚠️ **报告文件里没法写它自己的 SHA**(改了内容 SHA 就变),以 `git log` 为准。

---

## 12. 顾虑

**没有实质性顾虑。** 三条留给协调方的小提示:

1. **brief 已知的小瑕疵(照抄未改)**:`runAgent` 打印的是 `cmd.opts.nodeID`,
   而 `agent.New` 在 `-node-id` 留空时会**自己取主机名**
   ⇒ 那行 stdout 日志里的节点名会是**空的**。
   `agent.Agent` 只暴露了 `SessionID()`、没有暴露实际的 `NodeID()` ⇒ 本轮**按参考实现逐字抄,未擅自改**。
   影响面:只影响一行日志的可读性,**不影响功能**(注册用的 `node_id` 是对的)。
2. **`exitCode` 的「0」这条路径在测试里没法直接跑**:`exitCode` 的 ctx 来自
   `signal.NotifyContext`,只有真信号能取消 ⇒ 测试改用 `run(ctx, ...)` + 已取消的 ctx 验证
   「`run` 返回 nil ⇒ 退出码 0」。**生产路径没有差异**(同一个 `run`)。
3. **`master` 的目录在内存里**(Task 1 的既定设计):主控重启 ⇒ 目录清空 ⇒
   节点下一次心跳拿到 404 ⇒ 重新注册 ⇒ 目录自己长回来。
   `cmd/control` 这一层**没有加任何持久化**,也**不需要加** ——
   但运维要知道「主控重启后节点列表会短暂为空」。
