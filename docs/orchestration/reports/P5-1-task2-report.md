# P5-1 Task 2 报告 —— `internal/control/agent`:节点侧的注册客户端

> 本报告对应 `docs/orchestration/tasks/P5-1.md` 的 **Task 2**
> (任务书:`.superpowers/sdd/2026-12-03-p5-1-node-registration-health/task-2-brief.md`)。
> **卡片本身未改动**(状态由协调方统一改写)。
> Task 1(`internal/control/protocol.go` + `internal/control/master/**`)**一个字节未动**;
> Task 3(`cmd/control` + `config/control.example.conf`)**不在本任务范围,也没有建**。

---

## 1. 状态摘要

| 项 | 值 |
|---|---|
| 状态 | **DONE** |
| 新增文件 | `internal/control/agent/agent.go`、`internal/control/agent/agent_test.go`(**只有这两个**) |
| 改动文件 | 无。`internal/control/protocol.go`、`internal/control/master/**`、`internal/pool`、`internal/token`、`internal/usage`、`internal/gateway`、`cmd/**`、`config/**`、`docs/orchestration/tasks/**` **全部零改动** |
| 提交 | 见 §8 |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**(29 个包 ok,0 fail) |
| 格式 | `git show :internal/control/agent/agent.go \| gofmt -d` ⇒ **空**;`git show :internal/control/agent/agent_test.go \| gofmt -d` ⇒ **空** |
| 变异自证 | **P51-M6** 一条按预期变红(红在 T51.10 的**断言**上,不是编译失败、不是 panic),用仓库外的 pristine 副本 `cp` 回去 + `md5sum` 校验还原(见 §6) |
| 第三方依赖 | **零** —— 只用标准库(`go.mod` 一个字未动) |
| 真实凭据 | **零** —— 测试里只有占位值 `test-control-secret` |

---

## 2. 交付的接口与 `file:line`

### 2.1 `internal/control/agent/agent.go`(292 行,按 brief 的参考实现**逐字**抄)

| 符号 | 位置 | 说明 |
|---|---|---|
| `package agent` | `agent.go:1` | 包注释:「它不关心主控是怎么实现的 —— 只按 internal/control 的协议发 HTTP」 |
| `ErrUnknownNode` | `agent.go:23` | 「主控不认识这个节点」—— 收到它就要重新注册 |
| `initialBackoff` | `agent.go:28` | 第一次出错后的等待 = `1s` |
| `maxBackoff` | `agent.go:32` | 退避上限 = `30s`(**必须有上限**,否则主控长时间不可用时等待越拉越长) |
| `Config` | `agent.go:36` | `MasterURL` / `NodeID` / `Secret` / `Addr` / `Version` / `HeartbeatInterval` / `Metrics` / `HTTPClient` / `Wait` / `Now` |
| `Agent` | `agent.go:68` | 节点侧的注册客户端;⚠️ **不是并发安全的**(注释在 `agent.go:67`),一个 Agent 只由一个 goroutine 驱动 |
| `New` | `agent.go:80` | 校验 `MasterURL`/`Secret` 非空;`NodeID` 空 ⇒ 取主机名;间隔 ≤ 0 ⇒ `control.DefaultHeartbeatInterval`;`Wait`/`Now`/`HTTPClient` 三个注入点补默认值 |
| `SessionID` | `agent.go:124` | 本次进程的 session id(16 字节随机,hex) |
| `Register` | `agent.go:129` | 发注册请求;⚠️ **主控给的心跳间隔优先于本地的**(`agent.go:143`) |
| `Heartbeat` | `agent.go:152` | 发一次心跳 |
| `Run` | `agent.go:169` | **节点侧唯一的长期循环**:注册 → 周期心跳 → 404 ⇒ 重新注册(`agent.go:191`)→ 其它错 ⇒ 指数退避重试 |
| `currentInterval` | `agent.go:210` | 读当前生效的心跳间隔(带锁) |
| `metrics` | `agent.go:217` | 业务指标来源;`nil` ⇒ 不上报 |
| `post` | `agent.go:225` | 唯一的 HTTP 出口:密钥**只在 `Authorization` 头**(`agent.go:236`);404 ⇒ `ErrUnknownNode`;401/403 ⇒ 「主控拒绝了请求(状态码 N)」;其它非 2xx ⇒ **不回显响应体**(`agent.go:250`) |
| `newSessionID` | `agent.go:262` | 16 字节 CSPRNG → hex |
| `nextBackoff` | `agent.go:271` | 退避翻倍,**封顶 30s** |
| `waitCtx` | `agent.go:280` | 按 ctx 定时等待(默认实现) |

⚠️ **从 `internal/control` 只读了这 7 个符号**:
`RegisterRequest` / `RegisterResponse` / `HeartbeatRequest` / `HeartbeatResponse` /
`PathRegister` / `PathHeartbeat` / `DefaultHeartbeatInterval` —— 与 brief 完全一致,没有多读。

### 2.2 `internal/control/agent/agent_test.go`(600 行)

| 测试 | 位置 | 覆盖 |
|---|---|---|
| `TestAgentRunRegistersThenHeartbeats` | `agent_test.go:166` | T51.10:注册一次 ⇒ 之后周期心跳;**等待时长 = 主控给的 5s**(本地兜底 10s 不算数) |
| `TestAgentRunReRegistersOn404` | `agent_test.go:208` | T51.10:**404 ⇒ 重新注册**(数注册次数) |
| `TestAgentRunBackoffSequence` | `agent_test.go:258` | T51.10:主控彻底挂掉(连接被拒)⇒ **退避序列 1s→2s→4s→8s→16s→30s→30s→30s** |
| `TestAgentRunBackoffOnServerError` | `agent_test.go:300` | T51.10:主控回 5xx ⇒ 一样退避;且 5xx **不是** 404 ⇒ 不许刷「重新注册」 |
| `TestAgentRunAuthFailureBacksOff` | `agent_test.go:345` | T51.10:401 ⇒ 退避(不是重新注册) |
| `TestAgentCredentialHygiene` | `agent_test.go:383` | **T51.12**:六条逐条断言(401 / 5xx / 404 / 连接失败 / URL+body 不含密钥 / 构造期校验) |
| `TestAgentNewDefaults` | `agent_test.go:490` | `NodeID` 回落主机名、间隔回落 `control.DefaultHeartbeatInterval`、session id 每次不同 |
| `TestAgentRunEndToEndWithRealMaster` | `agent_test.go:511` | 端到端:对着**真主控**(`master.New` + `master.NewServer`)跑 `Run` |
| `TestAgentRunContextCancel` | `agent_test.go:581` | ctx 取消 ⇒ `Run` 立刻返回 `context.Canceled` |

测试 helper:`fakeMaster`(`agent_test.go:30`,httptest 假主控,记录请求头/URL/体)、
`stepClock`(`agent_test.go:149`,**每调一次前进一步**的时钟 —— 时间的推进靠调用次数,完全确定)、
`errStop`(`agent_test.go:25`,让 `Run` 立刻返回的哨兵错误 ⇒ **不用 `time.Sleep` 就能收尾**)。

---

## 3. T51.10 的实测输出

### 3.1 退避序列断言(主控彻底挂掉 ⇒ 连接被拒)

断言的是**完整序列本身**,不是「不小于 0」:

```go
want := []time.Duration{
    1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second,
    16 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second,
}
```

实测(`go test ./internal/control/agent/... -count=1 -v`):

```
=== RUN   TestAgentRunBackoffSequence
    agent_test.go:283: 主控挂掉 ⇒ 退避序列=[1s 2s 4s 8s 16s 30s 30s 30s]
--- PASS: TestAgentRunBackoffSequence (0.00s)
```

⇒ **1s → 2s → 4s → 8s → 16s → 30s(封顶)→ 30s → 30s**,与 brief 的规定逐项吻合。
⚠️ `Wait` 注入成「立刻返回」,**一次 `time.Sleep` 都没有** ⇒ 不 flaky。

另有一条**主控在但一直回 5xx** 的等价场景(`TestAgentRunBackoffOnServerError`),
断言 `[1s 2s 4s 8s 16s 30s]`,并且额外断言 **注册次数 = 6**(每次退避后重试一次注册)、
**心跳次数 = 0**(注册没过 ⇒ 不许发心跳)。

### 3.2 404 ⇒ 重新注册(数注册次数)

假主控的脚本:**只有第 2 次心跳回 404**,其余回 200。

```
=== RUN   TestAgentRunReRegistersOn404
    agent_test.go:246: 404 ⇒ 重新注册:注册次数=2 心跳次数=3 等待序列=[5s 5s 5s 5s]
--- PASS: TestAgentRunReRegistersOn404 (0.00s)
```

⇒ **注册次数 = 2**(启动注册 1 次 + 404 之后重新注册 1 次)、**心跳次数 = 3**
(第 1 次 200、第 2 次 404、第 3 次 200 —— 第 3 次在重新注册之后),
**等待序列全是 5s**(主控给的间隔)⇒ 404 分支**不触发退避**(它是「重新注册」,不是「出错重试」)。

⚠️ 测试里另有**兜底上限**(`maxWaits = 20`):万一 agent 不重新注册而是陷入心跳循环,
测试会停下来报红,而不是把测试挂死。

### 3.3 端到端(真主控)

```
=== RUN   TestAgentRunEndToEndWithRealMaster
--- PASS: TestAgentRunEndToEndWithRealMaster (0.00s)
```

断言要点(全部对着 **Task 1 的真主控**,主控侧只读、零改动):
主控目录里**恰好 1 个节点**、`NodeID = "node-a"`、主控记的 `SessionID` == agent 的 `SessionID()`、
`Addr`/`Version` 原样上报、`State = control.StateHealthy`、
**`LastHeartbeat` 晚于 `RegisteredAt`**(心跳真的推进了 `last_heartbeat`),
且每次等待都是 **10s**(主控给的间隔优先于本地的)。

---

## 4. T51.12 的逐条凭据卫生断言

断言的是**真实值不出现**(`strings.Contains(err.Error(), testSecret)`),
**不是**断言「`***` 出现没出现」。实测输出:

```
=== RUN   TestAgentCredentialHygiene
=== RUN   TestAgentCredentialHygiene/鉴权失败(401)的错误文本里没有密钥
    agent_test.go:396: 401 的错误文本 = "agent: 主控拒绝了请求(状态码 401)"
=== RUN   TestAgentCredentialHygiene/主控_5xx_的错误文本里没有密钥
    agent_test.go:412: 5xx(响应体里塞了密钥)的错误文本 = "agent: 主控返回状态码 500"
=== RUN   TestAgentCredentialHygiene/主控_404_的错误文本里没有密钥
    agent_test.go:427: 404 的错误文本 = "主控不认识这个节点"
=== RUN   TestAgentCredentialHygiene/连接失败的错误文本里没有密钥
    agent_test.go:443: 连接失败的错误文本 = "agent: 请求主控失败: Post \"http://127.0.0.1:60531/control/v1/nodes/register\": dial tcp 127.0.0.1:60531: connectex: No connection could be made because the target machine actively refused it."
=== RUN   TestAgentCredentialHygiene/密钥只进请求头,不进_URL_也不进请求体
=== RUN   TestAgentCredentialHygiene/构造期的参数校验错误里没有密钥
--- PASS: TestAgentCredentialHygiene (0.01s)
```

逐条对应:

| # | 场景 | 断言 | 结果 |
|---|---|---|---|
| ① | 鉴权失败(401) | 错误文本不含 `test-control-secret`;且**不得**被当成 `ErrUnknownNode` | ✅ |
| ② | 主控 5xx | 错误文本不含 `test-control-secret`;⚠️ **假主控的响应体里故意塞了密钥**(`{"error":"密钥是 test-control-secret"}`)⇒ 证明 agent **不回显响应体** | ✅ |
| ③ | 主控 404 | 错误文本不含 `test-control-secret` | ✅ |
| ④ | 连接失败(服务器已关) | 错误文本不含 `test-control-secret` | ✅ |
| ⑤ | 密钥的去向 | **每一个**请求的 URL 与请求体都不含密钥;`Authorization` 头**恰好**是 `Bearer test-control-secret`(证明密钥确实送到了、且只在头上) | ✅ |
| ⑥ | 构造期校验 | `New` 缺 `Secret` 时的错误文本不含密钥 | ✅ |

⇒ **注册密钥一个字节都没进错误文本、日志、URL、请求体**。

---

## 5. 索引版 `gofmt -d`

```
$ git show :internal/control/agent/agent.go | gofmt -d
(空)
$ git show :internal/control/agent/agent_test.go | gofmt -d
(空)
```

⚠️ `core.autocrlf=true` ⇒ 工作区 CRLF、索引 LF ⇒ **只看索引版**(`gofmt -l` 会把全仓 CRLF 文件都列出来,那是假的)。
⚠️ **没有对全仓跑 `gofmt -w`**。

---

## 6. 变异自证(P51-M6)

### 6.1 变异点与锚点

- **变异**:`Agent.Run` 里 404 分支的 `registered = false` 那一行**删掉**。
- **锚点**:`registered = false`(逐字)。
- **锚点命中数**:**1**(实测 `grep -c "registered = false" internal/control/agent/agent.go` ⇒ `1`;
  命中行 `agent.go:191`;全仓 `grep -rn` 也只有这一处 —— `registered := false` 是**声明**,
  带冒号,不含 `registered = false` 这个子串)。

### 6.2 红在哪(实测)

```
$ go test ./internal/control/agent/... -count=1 -run TestAgentRunReRegistersOn404 -v
=== RUN   TestAgentRunReRegistersOn404
    agent_test.go:246: 404 ⇒ 重新注册:注册次数=1 心跳次数=20 等待序列=[5s 5s 5s 5s ... 5s]
    agent_test.go:249: 注册次数 = 1, 期望 2(404 之后必须重新注册)(心跳次数=20,等待=[5s ... 5s])
--- FAIL: TestAgentRunReRegistersOn404 (0.01s)
FAIL
FAIL    gptrgtry/internal/control/agent    1.616s
退出码: 1
```

- **红在 T51.10**(`TestAgentRunReRegistersOn404`)—— 与 brief §变异自证表写的目标用例**一致**。
- ⚠️ **不是假红**:变异体**本身编译通过**(`go vet ./internal/control/agent/...` ⇒ `VET OK`),
  红的是**断言**(`注册次数 = 1, 期望 2`),**没有 panic**。
- 红因也说得通:删掉 `registered = false` 后,404 之后 agent 继续发心跳(第 3、4…次),
  **再也不重新注册** ⇒ 注册次数停在 1 ⇒ 断言命中。
  ⚠️ 测试里的 `maxWaits = 20` 兜底让它**停下来报红**,而不是无限跑下去。

### 6.3 还原纪律

- 变异前先把干净文件拷到**仓库外**:`cp internal/control/agent/agent.go /tmp/p51-m6-agent.clean.go`。
- 还原用 `cp /tmp/p51-m6-agent.clean.go internal/control/agent/agent.go` + `md5sum` 校验
  (还原后两者 md5 均为 `94675f1731613c0fcbfbecb5616754a0`)。
- ⚠️ **没有用 `git checkout --` / `git restore`**。
- 还原后 `git diff` 里 `agent.go` **零改动**,并复跑全包确认绿(见 §7)。
- ⚠️ 临时的 `/tmp` 副本在仓库外,**没有混进提交**。

---

## 7. 全仓验收

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && ... go vet ./... && ... go test ./... -count=1
BUILD OK
VET OK
ok      gptrgtry/cmd/regtest                 1.054s
ok      gptrgtry/internal/auth               0.352s
ok      gptrgtry/internal/browserfp          0.713s
ok      gptrgtry/internal/cliconf            0.767s
?       gptrgtry/internal/control            [no test files]
ok      gptrgtry/internal/control/agent      2.511s
ok      gptrgtry/internal/control/master     2.990s
ok      gptrgtry/internal/fingerprint        0.702s
ok      gptrgtry/internal/gateway            0.453s
ok      gptrgtry/internal/httpclient         0.948s
?       gptrgtry/internal/httpclient/bogdanfinn [no test files]
ok      gptrgtry/internal/imgapi             0.884s
ok      gptrgtry/internal/mailbox            2.023s
?       gptrgtry/internal/mailbox/mailclient [no test files]
ok      gptrgtry/internal/pkce               0.715s
ok      gptrgtry/internal/pool               5.093s
ok      gptrgtry/internal/pool/authrefresh   0.297s
ok      gptrgtry/internal/pool/errmap        0.755s
ok      gptrgtry/internal/pool/imgquota      0.295s
ok      gptrgtry/internal/pool/sqlite        3.212s
ok      gptrgtry/internal/prooftoken         1.228s
ok      gptrgtry/internal/proxy              0.251s
ok      gptrgtry/internal/register           0.375s
ok      gptrgtry/internal/sentinel           0.428s
ok      gptrgtry/internal/so                 0.651s
ok      gptrgtry/internal/token              1.293s
ok      gptrgtry/internal/totp               0.613s
ok      gptrgtry/internal/turnstile          1.170s
ok      gptrgtry/internal/usage              1.253s
ok      gptrgtry/internal/util               0.935s
```

⇒ **全绿,0 fail**;`internal/control/agent` 与 `internal/control/master` 都绿
⇒ **没有破坏 Task 1**。

⚠️ **所有 go 命令都剥掉了 `OPENAI_*`**(`env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN
-u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID`)⇒ 不会去 `auth.openai.com` 换 token。

---

## 8. 边界自查

| 检查项 | 结果 |
|---|---|
| 只新建两个文件 | ✅ `internal/control/agent/agent.go` + `internal/control/agent/agent_test.go` |
| `internal/control/protocol.go` 动了吗 | ✅ **零改动**(`git diff` 里没有它) |
| `internal/control/master/**` 动了吗 | ✅ **零改动** —— 只在测试里**只读调用** `master.New` / `master.NewServer` / `reg.List()` |
| `internal/pool` / `internal/token` / `internal/usage` / `internal/gateway` / `cmd/**` / `config/**` 动了吗 | ✅ **零改动** |
| 建 `cmd/control` 或 `config/control.example.conf` 了吗 | ✅ **没有**(Task 3 的活) |
| 动 `docs/orchestration/tasks/P5-1.md` 了吗 | ✅ **没有** |
| 第三方依赖 | ✅ **零** —— 只用标准库;`go.mod` / `go.sum` 未动 |
| 真实凭据(邮箱/密码/token/代理口令) | ✅ **零** —— 测试里只有 `test-control-secret` 这个占位值 |
| 测试访问真实域名 | ✅ **没有** —— 全部是 `httptest` 起的本地服务器 |
| 测试里有裸 `time.Sleep` | ✅ **没有** —— 等待走 `Config.Wait` 注入,时间走 `Config.Now` 注入 |
| 注释语言 | ✅ 中文,注释说「为什么」(退避为什么要有上限、密钥为什么只在头上、404 为什么单独处理) |
| 提交方式 | ✅ **显式 pathspec**,没有 `git add -A` / `git add .` |
| 临时辅助工具 | ✅ 干净副本放在**仓库外**的 `/tmp`,没有混进提交;工作区没有残留 |

⚠️ **工作区里 `docs/orchestration/logs/2026-12-03.md` 有别人的未提交改动**(协调方/其它会话写的)
—— **我没有碰它,也没有把它加进提交**。

---

## 9. 提交

```
git add -- internal/control/agent/agent.go internal/control/agent/agent_test.go
git commit -m "feat(control): 节点侧注册客户端(注册 + 心跳 + 退避重试)

Co-Authored-By: Claude Code <noreply@anthropic.com>"

git add -- docs/orchestration/reports/P5-1-task2-report.md
git commit -m "docs(orchestration): P5-1 Task 2 报告 —— agent 注册客户端

Co-Authored-By: Claude Code <noreply@anthropic.com>"
```

⚠️ **没有 push**(本仓库没有远端;且账本上的 git 历史凭据残留(P0-8 / X-1)尚未获用户拍板)。

---

## 10. 交给下游的义务(本卡只落地,不新增)

- **Task 3(`cmd/control` + `config/control.example.conf`)**:直接用
  `agent.New(agent.Config{...})` + `a.Run(ctx)`。
  ⚠️ `Secret` **只从环境变量 / 配置文件的 `${NAME}` 注入**(`agent.go:43` 的注释已经写死),
  **不许**进命令行、**不许**落盘明文。
  ⚠️ `cmd/control` 需要把 `ctx` 一路传给 `Run` —— `Run` 只在 `ctx` 取消时返回。
- **`Config.Wait` / `Config.Now`**:生产环境留空即可(默认实现是 `waitCtx` / `time.Now`);
  ⚠️ **测试里必须注入**,否则就是 flaky(卡片 §D12)。
- ⚠️ `Agent` **不是并发安全的**(`agent.go:68`)—— 一个 Agent 只由一个 goroutine 驱动。

---

## 11. 顾虑

**没有实质性顾虑。** 两条留给协调方的小提示:

1. **`Agent.Run` 在 404 分支里 `continue` ⇒ 那一轮**不做任何等待** ⇒ 立刻重新注册。
   这是**故意的**(主控重启后目录为空,节点要尽快把目录长回来),但意味着
   **主控重启的瞬间会有一波「重新注册」**—— 主控侧 Task 1 已经用
   `maxBodyBytes` 卡住了请求体大小,方向是对的;若将来观察到注册风暴,
   可以在这一轮加一个**短等待**(例如 1s)—— 但那是**改动既定参考实现**,
   本卡**没有擅自改**。
2. **`Register` 失败时不会重试「注册」以外的路径**,而 `Register` 返回的是
   `ErrUnknownNode`(404)时,`Run` 会把它当**普通错误**退避(而不是立刻重注册)。
   ⚠️ 主控的注册路径**正常不会回 404**(Task 1 的 `handleRegister` 只回 200/400/401/403),
   所以现实中碰不到;若将来主控给注册路径加了 404,这一条要重新对齐。
   本卡**按参考实现逐字实现**,没有擅自加分支。
