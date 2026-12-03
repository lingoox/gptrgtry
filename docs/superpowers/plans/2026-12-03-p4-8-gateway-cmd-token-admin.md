# P4-8 网关 cmd 入口 + 令牌管理面 · 技术方案

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 给网关一个**可运行的进程入口**（`cmd/gateway`），并提供运维用的对外访问令牌创建 / 吊销入口（`token create|list|revoke`）与账号导入入口（`import`）。

**Architecture:** 新增 `cmd/gateway`（package main）—— 一个进程、三件事：`serve` 装配出 `internal/gateway.Server` 并起 HTTP 服务；`token` 走 `internal/token.Service` 做令牌管理；`import` 走 `internal/pool.Importer` 做账号导入。**装配逻辑全部落在 `cmd/gateway` 一处**，`internal/gateway` 保持是库（不塞进程生命周期）。配置文件的「一行一个开关 + `${NAME}` 展开」这套格式**已有实现**（P0-5 写在 `cmd/regtest/config.go` 里，是 package main，别的命令用不了）⇒ 本卡把它**原样搬进新包 `internal/cliconf`**，两个命令共用一份，`cmd/regtest` 改成薄封装（**它的现有测试一个字都不改**）。

**Tech Stack:** Go 1.25；`internal/gateway`（网关库，P4-1~P4-7 已就绪）；`internal/token`（令牌本体 + SQLite/内存两个存储，P4-5）；`internal/pool` + `internal/pool/sqlite`（账号池 + 租约调度器 + 动态加载器，P3-*）；`internal/usage`（用量落库，P4-6）；`internal/proxy`（粘性身份分配器，P0-4/P3-5）；`internal/cliconf`（本卡新建的共享配置文件入口）；驱动 `modernc.org/sqlite`（纯 Go，无 cgo）。

---

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `test-access-token`）。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器，任何测试都不允许访问 `chatgpt.com` 或其它真实域名。
- **不实现手机短信验证码。**
- **临时辅助工具用完即删、不提交。**
- **`core.autocrlf=true`**：工作区是 CRLF、索引是 LF，`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**，不要对全仓库跑 `gofmt -w`（会把几十个无关文件的行尾改掉，污染 diff）。
- **注释与文档用中文**，代码标识符用英文；注释说「为什么」，不只说「是什么」。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。
- **完工前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。**
- ⚠️ **跑测试前先剥掉 `OPENAI_*` 环境变量**（否则 `go test` 会真的去 `auth.openai.com` 换 token，把运营的号轮换掉）：
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./... -count=1
  ```
- ⚠️ **索引版 gofmt**：工作区是 CRLF、索引是 LF ⇒ 验格式要看**索引**：`git show :<file> | gofmt -d`（空 = 干净）。
- ⚠️ **提交一律用显式 pathspec，绝不 `git add -A` / `git add .`。**

---

## 一、背景与范围

### 1.1 现在的问题

`internal/gateway` 与 `internal/token` 都是**库**，全仓**没有任何一个进程**把它们装配起来：

- `internal/gateway` 有 `NewServer(pool, clientFactory, opts)`，但**没有调用点**（`grep` 全仓，`NewServer` 只在 `internal/gateway` 的测试里出现）。
- `internal/token` 有 `Service.Create/Revoke/List/Resolve`，但**没有调用点**（只有 `internal/gateway/token_test.go` 里的假解析器）。
- `internal/pool/sqlite` 有 `Open(dsn)`、`internal/usage` 有 `OpenSQLite(dsn)`、`internal/token` 有 `OpenSQLite(dsn)` —— **三个存储没有一处被同一个进程打开过**。
- 现有的唯一可执行程序 `cmd/regtest` 是**注册/登录/生图**用的测试 CLI（P2-6 交付），**不是网关**。

⇒ 运维现在**没有一条命令**能起网关，也**没有一条命令**能建一个对外访问令牌。P4-5 的方案 §七 把这条义务明确留给了本卡：

> 「网关 `cmd/` 入口」那张卡 —— 本卡的 `token.Service` 只有**库级 API**，没有 `cmd/` 就没有「运维怎么建一个令牌」这条命令 ⇒ 建卡时要带上这条义务。
>
> 「网关 `cmd/` 入口」那张卡 —— 运维入口必须走 `token.Service.Create`，不许直接调 `token.Store.Create`（理由见 L22）。

### 1.2 本卡要做什么

1. **`cmd/gateway`** —— 一个进程入口，三个子命令：
   - `serve`：装配账号池 / 令牌存储 / 鉴权器 / 限流器 / 白名单 / 用量存储，起 HTTP 服务，收到 `SIGINT`/`SIGTERM` 优雅退出。
   - `token create|list|revoke`：运维的令牌管理面。**明文只在 create 的 stdout 上出现一次。**
   - `import`：把账号批量导入账号池（P3-5 的 `pool.Importer` 至今**零调用点**）。
2. **`internal/cliconf`** —— 把 P0-5 的「配置文件读取」实现从 `cmd/regtest`（package main）**原样搬进一个可导入的包**，两个命令共用一份。
3. **`config/gateway.example.conf`** —— 网关的配置模板（与 `config/regtest.example.conf` 同格式）。

### 1.3 本卡**不**做什么（明确排除）

| 不做 | 为什么 |
|---|---|
| **远程管理端点**（HTTP 建令牌） | P4-5 §七：管理密钥的下发与轮换、多节点下「谁能创建」**要 P5-2 拍板** ⇒ 本卡只做**单机版 CLI**，不自己发明鉴权方案 |
| **后台续期 / 额度巡检** | `pool.RefreshWorker` / `pool.QuotaChecker` / `pool.ExpiryScanner` 都是**库**，没有进程拥有它们的生命周期 ⇒ 归 P5-2（或新卡），见 §七 |
| **多节点 / 分布式** | P5-1 才换掉单机 SQLite ⇒ 本卡只管单机 |
| **用量查询的命令行** | P4-6 的 `UsageQuerier` 至今零调用点 ⇒ 记为下游义务（§七），本卡不扩范围 |
| **改 `internal/gateway` / `internal/token` / `internal/pool` / `internal/usage` 的行为** | 这些都是已完成卡片的交付物 ⇒ 本卡只**装配**，不重写 |
| **改 `cmd/regtest` 的行为** | 见 §二·L6 —— 只允许「把实现搬走 + 留薄封装」，**flag / 动作 / 输出格式一个字都不许变** |

---

## 二、决策

### L1 · 本卡是**单机版**进程入口

不发明远程管理端点、不做多节点选举。P4-5 §七把「管理密钥下发与轮换、多节点下谁能创建」明确留给 P5-2。

### L2 · 令牌创建 / 吊销**必须走 `token.Service`**

**不许**直接调 `token.Store.Create` —— `Store` 是**导出接口**（P5-1 的 Postgres 实现要照抄它），绕过 `Service` 就绕过了「明文只在创建那一刻返回一次」这条保证（P4-5 的 L22）。

⇒ 变异 **P48-M7** 会把这条钉死：把 `svc.Create` 换成手搓的 `store.Create` ⇒ 命令必然失败（存储层只接受 64 位小写 hex 的哈希，明文过不了 `ErrInvalidSecretHash`）。

### L3 · 明文**只在 `token create` 的 stdout 上出现一次**

- 不进日志、不进错误文本、不进配置文件、不进 `token list` 的输出、不进数据库（库里只有哈希）。
- 运维要留档就自己重定向 stdout（`gateway token create -name ops > ops.token`）—— 这是**运维自己的选择**，不是本卡的义务。

### L4 · 打印令牌**只挑 ID / Name / 时刻**

`fmt.Sprintf("%+v", tok)` 会把 `SecretHash` 带出来 ⇒ **禁止整体打印 `token.Token`**（P4-5 §七对 P4-6 的同款要求）。

### L5 · 配置文件格式**沿用 P0-5**，不另起一套

「一行一个开关、`#` 注释、`${NAME}` 展开、命令行覆盖」—— `config/regtest.example.conf` 的那套。**不许**发明 TOML / YAML / JSON 配置。

### L6 · 配置文件的**格式规则只有一份实现** —— 抽到 `internal/cliconf`

`cmd/regtest/config.go` 是 **package main** ⇒ `cmd/gateway` **import 不了**。要满足 L5「走已有的入口」，只有一条路：**把实现原样搬进可导入的包**。

**允许的方向（这条把「不要动 cmd/regtest」写清楚了）：**

- ✅ **允许**：把 `cmd/regtest/config.go` 里的 `splitConfigArg` / `configFileArgs` / `expandEnv` **原样搬进 `internal/cliconf`**（导出为 `SplitConfigArg` / `ConfigFileArgs` / `ExpandEnv`）。
- ✅ **允许**：`cmd/regtest/config.go` 改成**薄封装**（同名小函数转发到 `cliconf`），**`cmd/regtest/config_test.go` 一个字都不许改** —— 它现在只调 `parseFlags` 与 `splitConfigArg`，两者都还在 ⇒ 现有用例继续逐字有效。
- ✅ **允许**：**新增**一个测试文件 `cmd/regtest/config_cliconf_test.go`，断言「`cmd/regtest` 的 `parseFlags` 与 `internal/cliconf` 对**同一份**配置文件的解析结果**一致**」—— 防止两份实现漂。
- ❌ **不许**改 `cmd/regtest/main.go`、**不许**改 `cmd/regtest/config_test.go`、**不许**改 `cmd/regtest` 的任何 flag / 动作 / 输出格式。
- ❌ **不许**在 `internal/cliconf` 与 `cmd/regtest` 里**各留一份实现**（那正是本条要消灭的东西）。

### L7 · 装配逻辑**全部落在 `cmd/gateway` 一处**

`internal/gateway` 是**库**，不许塞进程生命周期（监听端口、信号处理、关库）。「谁拥有进程生命周期，谁起定时器」这条本仓规矩在 `internal/pool/lease.go` 的 `Reclaim` 注释里已经写过。

### L8 · **强制令牌鉴权默认开启**（fail-closed）

`-require-token` 默认 **true** ⇒ 网关起起来就**必须**带有效令牌，否则 401。

- 为什么默认开：这是一个**对外监听的网络服务**，默认放行一切 ⇒ 任何一次部署失误都是裸奔。
- 与库层一致：`gateway.ServerOptions.Authenticator == nil` 时不鉴权，但那是**库**的默认；**进程**的默认要更严。
- 要关就显式 `-require-token=false`。

### L9 · 白名单的**判定主体由开关决定**，且必须与鉴权方式自洽

`gateway.WhitelistKeyFunc` 只返回**一个**主体（IP 或令牌 id）⇒ 白名单条目按主体解读。

| `-whitelist-by` | 判定主体 | 名单里能写什么 | 前置条件 |
|---|---|---|---|
| `token`（默认） | 令牌 id | `tok_xxx` | `-require-token=true`（否则没有 token id ⇒ 白名单 fail-closed ⇒ 全员 403） |
| `ip` | 来源 IP | IP / CIDR | 无 |

- ⚠️ **默认值跟着 `-require-token` 走**（`auto`）：开了令牌鉴权 ⇒ 按令牌 id；没开 ⇒ 按 IP。
- ⚠️ **`-whitelist-by=token` 且 `-require-token=false` ⇒ 启动即报错**（不是运行期才发现全员 403）。
- ⚠️ **白名单与令牌鉴权是两道独立的门**：`-require-token=true` + `-whitelist-by=ip` ⇒ 要「令牌对 **且** IP 在名单里」才放行（P4-5 的 L12：两道门独立，先认「你是谁」再判「你能不能来」）。

### L10 · 白名单**没给条目就不启用**

`-whitelist` 为空 ⇒ 不装白名单（放行一切），与 P4-4 的「nil ⇒ 不启用白名单」一致。给了 ⇒ 只放行名单里的。

### L11 · 限流**没给速率就不装**

`-rate` 与 `-global-rate` 都是 0 ⇒ 不限流（与 P4-1/P4-2 的既有行为一致，L11）。给了 ⇒ 按 `gateway.LimiterConfig` 装。

### L12 · 账号池用 `internal/pool/sqlite`，**动态加载**用 `pool.Loader`

规格 §7：「常驻内存账号数 = 并发数 × 2~3」⇒ `pool.NewLoader(LoaderOptions{Concurrency: 并发数})` 当调度器的候选源 ⇒ **每次取号只加载有界的一小撮**，账号池再大也不把整表读进内存。

### L13 · 403 阈值**只从 `pool.ForbiddenPolicy` 来**

`gateway.NewScheduler` 会调 `policy.Apply(&opts)`（**原样覆盖** `ForbiddenThreshold`）⇒ 阈值必须进 **policy**，不能进 `SchedulerOptions`（那样会被覆盖掉）。

- `-forbidden-threshold=0` 是**「明确不封号、只累计」**，不是「用默认值」⇒ 它的默认值取 `pool.DefaultForbiddenThreshold`，用户给 0 就真是 0。
- 网关别处**不许**再出现字面量 `3`（P4-1 卡片「坑」第 1 条）。

### L14 · 用量落库用 `internal/usage` 的 SQLite

`usage.SQLiteStore` 直接满足 `gateway.UsageSink`（`Record(ctx, usage.Event) error`）⇒ 不写适配层。

### L15 · `serve` 收到 `SIGINT` / `SIGTERM` ⇒ **优雅退出**

先 `srv.Shutdown`（等在途请求，最多 10 秒），再关三个库。**不许**直接 `os.Exit`（那会掐断在途请求、也不关 SQLite ⇒ WAL 里留下未 checkpoint 的事务）。

### L16 · 子命令是 `serve` / `token` / `import`；**没给子命令 ⇒ 打印用法，退出码 2**

与 `flag.ErrHelp` 的退出码一致（`cmd/regtest` 的 `exitCode` 也是这么处理的）。

### L17 · 账号导入走 `pool.Importer`（**一个事务**）

- 代理绑定二选一：记录里自带 `proxy_url` ⇒ 不用分配器；没给 `-proxy-sticky` ⇒ **没有分配器** ⇒ 缺 `proxy_url` 的那条记录会得到一句清楚的报错（「第 N 条记录没有代理绑定」）。
- 给了 `-proxy-sticky` ⇒ 用 `proxy.NewEmailAllocator`（身份按邮箱派生 ⇒ 同一邮箱永远同一身份 ⇒ 同一出口）。
- ⚠️ **导入文件是凭据文件**（里面有 access_token / refresh_token）⇒ 只从**路径**读，文件本身不入库；**错误文本里不回显文件内容**（`pool.Importer` 已经这么做了：只带行号）。

### L18 · `cmd/gateway` 的可测性靠 `exitCode(args, stderr) int` + 包级间接层

与 `cmd/regtest` 同款：`main()` 只调 `os.Exit(exitCode(...))`；「账号 → 生图客户端」做成**包级变量** `clientFactory`，测试替换成假实现（否则测试会真去 `chatgpt.com`）。

### L19 · DSN 的**查询参数不许抄第二份**

三个存储的默认 DSN 里都带着 `journal_mode(WAL)` / `busy_timeout(5000)` / `_txlock=immediate` —— 那是**各包的 `DefaultDSN` 常量**。本卡的开关给**库文件路径**，由 `dsnWithPath` 把默认 DSN 里的文件名换掉、**查询参数原样保留** ⇒ 参数只有一份真源。

### L20 · 本卡**不跑**后台续期 / 额度巡检

`pool.RefreshWorker`（P3-13）、`pool.QuotaChecker`（P3-6）、`pool.ExpiryScanner`（P3-10）都是库，**没有进程拥有它们** ⇒ 记为 §七 的下游义务。

⚠️ 后果要写清楚：网关进程里 **401 不会自动续期**（只切号）、**额度状态不会自动更新**。这是**已知取舍**，不是本卡漏做。

### L21 · 本卡**不做**用量查询的命令行

`gateway.UsageQuerier`（P4-6）至今零调用点 ⇒ 记为 §七 的下游义务。

### L22 · 配置文件对**所有子命令共用一张开关表**

配置文件是**一份**，跑哪个子命令就用哪几个；与该子命令无关的开关**不生效**（不是错误）。

- 为什么不用「每个子命令一张表」：那样一份配置文件里写了 `-addr` 就会让 `token create` 报「flag provided but not defined」。
- 为什么不用「每个子命令一张表 + 配置文件按命令分文件」：运维要维护两份文件。
- ⚠️ **命令行覆盖配置文件的规则不变**（配置文件的参数排在前面，flag 包后者覆盖前者）。

### L23 · 令牌 id **不许**长得像 IP、不许含斜杠

`token.IDPrefix = "tok_"` 已经是固定前缀（P4-4 的白名单把「不像 IP 的条目」当精确身份，而含 `/` 的条目会被当网段）⇒ 本卡**不许**自己造 id，**必须**用 `token.Service`（它调 `token.NewID`）。

---

## 三、参考实现

> ⚠️ **下面 §三 的代码是「参考实现」** —— 协调方已把它**原样抽出编译过**（`go build` + `go vet` + `gofmt` 全过），但**测试要实现者自己写**（方案里的代码是参考实现，不是抄写答案之外的唯一来源）。

### 3.1 新建 `internal/cliconf/cliconf.go`（全文）

> ⚠️ **本块是「全文」** —— 包文档里那几段「配置文件支持 / 为什么要有 / 格式 / 规则 / 注意」
> 是**从原 `cmd/regtest/config.go` 顶部整段搬过来的**（见 §3.2 末尾）。
> **格式规则只写这一处**（包文档），各函数的注释**不重复**。

```go
// Package cliconf 是「一行一个开关」的配置文件读取器。
//
// ⚠️ **为什么单独一个包**:cmd/regtest 与 cmd/gateway 都要读配置文件,
// 而配置文件的**格式规则**只有一份 ——
// 抄成两份,规则一改就只改一处 ⇒ 迟早漂。
// (这份实现原本住在 cmd/regtest/config.go 里,是 package main,别的命令 import 不了。)
//
// ⚠️ **本包只做解析,不懂任何具体的开关名** ——
// 开关有哪些、默认值是什么,归各自的命令管。
//
// ⚠️ **配置文件的格式规则只写在这一处**(下面各函数的注释里**不重复**):
// 写两遍,改规则时就只改了一处 ⇒ 文档自己先漂起来。
//
// 配置文件支持。
//
// 为什么要有:代理那几套配置(池文件、池 API、粘性网关、探活地址、状态文件)
// 每次敲一遍又长又容易错;而它们又都是**不常变**的东西
// (货源换得少,换来换去就那几个值)。
// 所以让它们能写进一个文件,命令行只管当次的动作(邮箱、验证码、跑第几个号)。
//
// 格式:**一行一个开关**,与命令行**用同一个开关名**:
//
//	-proxy-file=proxies.txt
//	-proxy-token=${RESIN_PROXY_TOKEN}
//
// ⚠️ **只认 `-开关=值` 这一种写法** ——
// flag 包还支持 `-开关 值`(空格分隔),**配置文件里不支持**:
// 写成 `-proxy-file proxies.txt` 会被当成一个整体的开关名,
// flag 那边报「flag provided but not defined」,报错完全不指向真正原因。
//
// 规则:
//   - `#` 开头是注释,空行忽略;
//   - 开关名以 `-` 开头(也接受 `--`);
//   - 值里可以写 `${NAME}`,解析时换成环境变量的值 ——
//     口令/token 用这个写法,文件里就不留明文凭据了;
//   - 命令行里给的开关**覆盖**配置文件里的同名开关 ——
//     **这条由调用方保证**:文件读出来的参数必须排在命令行参数**前面**
//     (flag 包是后者覆盖前者)。
//     `cmd/regtest` 的做法:`parseArgs = append(fileArgs, rest...)`。
//
// 注意:配置文件**不能**引用环境变量的默认值以外的 shell 展开
// (没有 `$(...)`、没有 `~`),要复杂的东西自己在外面处理好再写进来。
package cliconf

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// envVarRe 匹配 ${NAME} 形式的环境变量引用。
var envVarRe = regexp.MustCompile(`\$\{[A-Za-z_][A-Za-z0-9_]*\}`)

// SplitConfigArg 从参数里摘出 -config,返回配置文件路径与剩下的参数。
//
// 单独摘出来而不是交给 flag 包:配置文件的内容必须在解析**之前**读出来,
// 才能排在命令行参数前面(让命令行覆盖它)。
func SplitConfigArg(args []string) (path string, rest []string, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-config" || a == "--config":
			if i+1 >= len(args) {
				return "", nil, errors.New("-config 后面要跟配置文件路径")
			}
			path = args[i+1]
			i++
		case strings.HasPrefix(a, "-config="), strings.HasPrefix(a, "--config="):
			path = strings.SplitN(a, "=", 2)[1]
		default:
			rest = append(rest, a)
		}
	}
	return path, rest, nil
}

// ConfigFileArgs 读配置文件,返回可以喂给 flag 包的参数列表。
//
// ⚠️ **配置文件的格式规则只写一遍** —— 在**包文档**里(见本文件顶部)。
// 这里**不重复**那几条规则:写两遍,改规则时就只改了一处 ⇒ 文档自己先漂起来。
//
// ⚠️ 本函数**只返回文件里的参数**,不负责合并 ——
// 「命令行覆盖文件」的顺序由**调用方**保证(文件参数要排在前面)。
func ConfigFileArgs(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读配置文件 %s 失败: %w", path, err)
	}
	var out []string
	for i, line := range strings.Split(string(raw), "\n") {
		lineNo := i + 1
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !strings.HasPrefix(line, "-") {
			return nil, fmt.Errorf("配置文件 %s 第 %d 行不是开关(要以 - 开头): %q", path, lineNo, line)
		}
		// `--flag` 和 `-flag` 都认。
		line = strings.TrimPrefix(strings.TrimPrefix(line, "-"), "-")
		if line == "" {
			return nil, fmt.Errorf("配置文件 %s 第 %d 行是个空的开关", path, lineNo)
		}
		expanded, err := ExpandEnv(line)
		if err != nil {
			return nil, fmt.Errorf("配置文件 %s 第 %d 行: %w", path, lineNo, err)
		}
		out = append(out, "-"+expanded)
	}
	return out, nil
}

// ExpandEnv 把 ${NAME} 换成环境变量的值。
//
// 为什么支持:配置文件里经常有网关口令、代理密码、API token。
// 写成明文就等于把凭据存盘(还得担心误提交),引用环境变量就只剩名字。
func ExpandEnv(s string) (string, error) {
	var missing []string
	out := envVarRe.ReplaceAllStringFunc(s, func(m string) string {
		name := strings.TrimSuffix(strings.TrimPrefix(m, "${"), "}")
		v, ok := os.LookupEnv(name)
		if !ok {
			missing = append(missing, name)
			return ""
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("引用了没设置的环境变量: %s", strings.Join(missing, ", "))
	}
	return out, nil
}
```

### 3.2 改 `cmd/regtest/config.go`（**只有这一个文件**，其余 `cmd/regtest/*` 一律不动）

⚠️ **允许的方向见 L6**：实现搬走，留同名薄封装，`cmd/regtest/config_test.go` **一个字都不改**。

```go
package main

import (
	"gptrgtry/internal/cliconf"
)

// splitConfigArg 从参数里摘出 -config,返回配置文件路径与剩下的参数。
//
// ⚠️ **实现搬到 internal/cliconf 了** —— cmd/gateway 要读同一种格式的配置文件,
// 而格式规则只有一份(抄成两份,规则一改就只改一处 ⇒ 迟早漂)。
//
// 这里保留同名薄封装,是为了 **cmd/regtest 现有的测试一个字都不用改**。
func splitConfigArg(args []string) (string, []string, error) {
	return cliconf.SplitConfigArg(args)
}

// configFileArgs 读配置文件,返回可以喂给 flag 包的参数列表。
//
// ⚠️ 同样只是薄封装 —— 真正的实现在 internal/cliconf。
func configFileArgs(path string) ([]string, error) {
	return cliconf.ConfigFileArgs(path)
}
```

> ⚠️ **原文件里的 `expandEnv` 与 `envVarRe` 整个删掉**（它们搬进 `cliconf` 了）。
> ⚠️ 原文件顶部那段「配置文件支持」的说明注释**搬到 `internal/cliconf/cliconf.go`**（那是它的家）。
> ⚠️ `cmd/regtest/main.go` **一个字都不改**（它调的 `configFileArgs` 还在，只是变成了薄封装）。

### 3.3 新建 `cmd/gateway/main.go`（全文）

> ⚠️ **本块分三次落地** —— Task 2 先落「**除 `run()` 的 `token` / `import` 两个分支之外**」的全部；
> Task 3 与 Task 4 各往 `run()` 的 switch 里**加一行**（见 §八 的 Task 3 / Task 4）。
> **每个 Task 单独交付时都必须编译得过** —— 否则 Task 2 会引用还不存在的
> `runToken` / `runImport` ⇒ `go build` 直接失败。

```go
// Command gateway 是 gptrgtry 的网关进程入口。
//
// 用法:
//
//	gateway [-config path] serve [开关]
//	gateway [-config path] token create -name "ops"
//	gateway [-config path] token list
//	gateway [-config path] token revoke -id tok_xxx
//	gateway [-config path] import -file accounts.jsonl
//
// 配置文件用 P0-5 那套「一行一个开关」的格式(见 config/gateway.example.conf):
// 值里可以写 ${NAME},解析时换成环境变量的值 ⇒ 口令/token 不落盘。
//
// ⚠️ **凭据只从命令行、环境变量或配置文件的 ${NAME} 引用来。**
// ⚠️ **令牌明文只在 `token create` 的 stdout 上出现一次** ——
// 不进日志、不进错误文本、不进配置文件、不进 `token list` 的输出。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gptrgtry/internal/cliconf"
	"gptrgtry/internal/gateway"
	"gptrgtry/internal/pool"
	poolsqlite "gptrgtry/internal/pool/sqlite"
	"gptrgtry/internal/token"
	"gptrgtry/internal/usage"
)

// 子命令名。
const (
	cmdServe  = "serve"
	cmdToken  = "token"
	cmdImport = "import"
)

// token 子命令的二级动作。
const (
	tokenActionCreate = "create"
	tokenActionList   = "list"
	tokenActionRevoke = "revoke"
)

// 白名单的判定主体。
const (
	whitelistByAuto  = "auto"
	whitelistByIP    = "ip"
	whitelistByToken = "token"
)

// 默认值。
const (
	// defaultAddr 是默认监听地址。
	//
	// ⚠️ **默认只听回环** —— 对外监听要显式写 -addr=0.0.0.0:8080。
	// 「忘了配地址 ⇒ 网关裸奔在外网」是最容易出的事故。
	defaultAddr = "127.0.0.1:8080"
	// defaultAccountsDB / defaultTokensDB / defaultUsageDB 是三个库的默认文件名。
	defaultAccountsDB = "accounts.db"
	defaultTokensDB   = "tokens.db"
	defaultUsageDB    = "usage.db"
	// defaultConcurrency 是默认并发上界。
	//
	// ⚠️ 它决定**每次取号加载多少账号**(并发数 × 倍数,规格 §7)。
	defaultConcurrency = 8
)

// shutdownTimeout 是收到退出信号后**等多久**就强制关。
const shutdownTimeout = 10 * time.Second

// readHeaderTimeout 是读请求头的超时。
//
// ⚠️ **必须有** —— 不设的话一个连上不发数据的连接能把服务占住。
const readHeaderTimeout = 10 * time.Second

// clientFactory 是「账号 → 生图客户端」的接线点。
//
// ⚠️ **测试要替换它** —— 生产走 gateway.NewImgapiClient(真上游),
// 测试塞假实现,免得真去 chatgpt.com。
var clientFactory = gateway.NewImgapiClient

// options 是全部输入。
type options struct {
	// ---- 存储位置(三个子命令都要用) ----
	accountsDB string
	tokensDB   string
	usageDB    string

	// ---- serve ----
	addr         string
	requireToken bool
	whitelist    string
	whitelistBy  string
	rate         float64
	burst        int
	globalRate   float64
	globalBurst  int
	concurrency  int
	maxAttempts  int
	// forbiddenThreshold 是 403 次数阈值;0 = 只累计不封号。
	forbiddenThreshold int
	// suspectWindow 是 403 嫌疑窗口。
	suspectWindow time.Duration

	// ---- token ----
	tokenName string
	tokenID   string

	// ---- import ----
	importFile    string
	proxySticky   string
	proxyIdentity string
	proxyPlatform string
	proxyToken    string
}

// command 是一次调用的解析结果。
type command struct {
	// name 是子命令:serve / token / import。
	name string
	// action 只有 token 子命令用:create / list / revoke。
	action string
	// opts 是全部开关。
	opts options
}

// errUsage 表示「用法不对」—— 打印用法,退出码 2。
var errUsage = errors.New("用法不对")

func main() {
	os.Exit(exitCode(os.Args[1:], os.Stderr))
}

// exitCode 是 main 的可测版本:返回进程退出码,而不是直接 os.Exit。
func exitCode(args []string, stderr io.Writer) int {
	cmd, err := parseCommand(args, stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			// 用法已经由 flag 打印过了,按 flag 的惯例以 2 退出。
			return 2
		}
		if errors.Is(err, errUsage) {
			fmt.Fprintln(stderr, "error:", err)
			printUsage(stderr)
			return 2
		}
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	if err := run(context.Background(), cmd, os.Stdout, stderr); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

// printUsage 打印用法。
func printUsage(w io.Writer) {
	fmt.Fprintln(w, "用法:")
	fmt.Fprintln(w, "  gateway [-config path] serve [开关]")
	fmt.Fprintln(w, "  gateway [-config path] token create -name <名字>")
	fmt.Fprintln(w, "  gateway [-config path] token list")
	fmt.Fprintln(w, "  gateway [-config path] token revoke -id <令牌 id>")
	fmt.Fprintln(w, "  gateway [-config path] import -file <JSONL 文件>")
}

// parseCommand 解析命令行。
//
// ⚠️ **顺序**:先摘 -config(它的内容要排在命令行参数**前面**才能让命令行覆盖它),
// 再摘子命令,再摘 token 的二级动作,最后才 parse ——
// 因为 flag 包**遇到第一个非开关参数就停**,子命令与动作必须先摘掉。
func parseCommand(args []string, out io.Writer) (*command, error) {
	configPath, rest, err := cliconf.SplitConfigArg(args)
	if err != nil {
		return nil, err
	}
	if len(rest) == 0 {
		return nil, fmt.Errorf("%w:要给子命令 %s / %s / %s", errUsage, cmdServe, cmdToken, cmdImport)
	}
	cmd := &command{name: rest[0]}
	rest = rest[1:]

	// token 的二级动作也在命令行上,同样要先摘掉。
	if cmd.name == cmdToken {
		if len(rest) == 0 {
			return nil, fmt.Errorf("%w:token 子命令要给动作 %s / %s / %s",
				errUsage, tokenActionCreate, tokenActionList, tokenActionRevoke)
		}
		cmd.action = rest[0]
		rest = rest[1:]
	}

	fs := flag.NewFlagSet("gateway", flag.ContinueOnError)
	fs.SetOutput(out)
	registerFlags(fs, &cmd.opts)

	parseArgs := rest
	if configPath != "" {
		fileArgs, err := cliconf.ConfigFileArgs(configPath)
		if err != nil {
			return nil, err
		}
		parseArgs = append(fileArgs, rest...)
	}
	if err := fs.Parse(parseArgs); err != nil {
		return nil, err
	}
	if cmd.name != cmdServe && cmd.name != cmdToken && cmd.name != cmdImport {
		return nil, fmt.Errorf("未知子命令 %q(可用:%s / %s / %s)", cmd.name, cmdServe, cmdToken, cmdImport)
	}
	return cmd, nil
}

// registerFlags 定义全部开关。
//
// ⚠️ **所有子命令共用这一张开关表**(L22)—— 配置文件是**一份**,
// 跑哪个子命令就用哪几个;与该子命令无关的开关不生效(不是错误)。
func registerFlags(fs *flag.FlagSet, o *options) {
	fs.StringVar(&o.accountsDB, "accounts-db", defaultAccountsDB, "账号库文件路径")
	fs.StringVar(&o.tokensDB, "tokens-db", defaultTokensDB, "令牌库文件路径")
	fs.StringVar(&o.usageDB, "usage-db", defaultUsageDB, "用量库文件路径")

	fs.StringVar(&o.addr, "addr", defaultAddr, "网关监听地址")
	fs.BoolVar(&o.requireToken, "require-token", true, "要求请求带有效的对外访问令牌;-require-token=false 关闭")
	fs.StringVar(&o.whitelist, "whitelist", "", "白名单条目(逗号分隔);留空 = 不启用白名单")
	fs.StringVar(&o.whitelistBy, "whitelist-by", whitelistByAuto, "白名单按什么判定:auto | ip | token")
	fs.Float64Var(&o.rate, "rate", 0, "每个调用方每秒的令牌数;0 = 不限流")
	fs.IntVar(&o.burst, "burst", 0, "每个调用方的桶容量;0 = 用默认值")
	fs.Float64Var(&o.globalRate, "global-rate", 0, "全网关每秒的令牌数;0 = 不限流")
	fs.IntVar(&o.globalBurst, "global-burst", 0, "全网关的桶容量;0 = 用默认值")
	fs.IntVar(&o.concurrency, "concurrency", defaultConcurrency, "并发上界(决定每次取号加载多少账号)")
	fs.IntVar(&o.maxAttempts, "max-attempts", 0, "每个子请求最多试几次(含第一次);0 = 用默认值")
	fs.IntVar(&o.forbiddenThreshold, "forbidden-threshold", pool.DefaultForbiddenThreshold,
		"403 次数阈值;0 = 只累计不封号")
	fs.DurationVar(&o.suspectWindow, "suspect-window", pool.DefaultSuspectWindow, "403 嫌疑窗口")

	fs.StringVar(&o.tokenName, "name", "", "令牌的名字(token create 用)")
	fs.StringVar(&o.tokenID, "id", "", "令牌 id(token revoke 用)")

	fs.StringVar(&o.importFile, "file", "", "账号导入文件(JSONL)")
	fs.StringVar(&o.proxySticky, "proxy-sticky", "", "粘性会话网关地址(import 用):http://host:port 或 socks5://host:port")
	fs.StringVar(&o.proxyIdentity, "proxy-identity", "", "粘性身份模板(占位符 {account} {platform} {email};默认 {account})")
	fs.StringVar(&o.proxyPlatform, "proxy-platform", "", "粘性网关的 Platform(resin 用)")
	fs.StringVar(&o.proxyToken, "proxy-token", "", "粘性网关的口令(代理密码)")
}

// run 按子命令分发。
//
// ⚠️ **Task 2 只装 `serve` 分支** —— `token` / `import` 的分支分别由
// **Task 3** / **Task 4** 往这个 switch 里**各加一行**:
// Task 3 加 `case cmdToken: return runToken(ctx, cmd, stdout, stderr)`;
// Task 4 加 `case cmdImport: return runImport(ctx, cmd, stdout, stderr)`。
// ⚠️ **这样每个 Task 单独交付时都编译得过** ——
// 三个分支一次写齐的话,Task 2 会引用还不存在的 `runToken` / `runImport` ⇒ 编译不过。
func run(ctx context.Context, cmd *command, stdout, stderr io.Writer) error {
	switch cmd.name {
	case cmdServe:
		return runServe(ctx, cmd.opts, stdout, stderr)
	default:
		return fmt.Errorf("未知子命令 %q", cmd.name)
	}
}

// openPoolStore 开账号库。
func openPoolStore(path string) (*poolsqlite.Store, error) {
	dsn, err := dsnWithPath(poolsqlite.DefaultDSN, path)
	if err != nil {
		return nil, err
	}
	st, err := poolsqlite.Open(dsn)
	if err != nil {
		return nil, fmt.Errorf("打开账号库: %w", err)
	}
	return st, nil
}

// openTokenStore 开令牌库。
func openTokenStore(path string) (*token.SQLiteStore, error) {
	dsn, err := dsnWithPath(token.DefaultDSN, path)
	if err != nil {
		return nil, err
	}
	st, err := token.OpenSQLite(dsn)
	if err != nil {
		return nil, fmt.Errorf("打开令牌库: %w", err)
	}
	return st, nil
}

// openUsageStore 开用量库。
func openUsageStore(path string) (*usage.SQLiteStore, error) {
	dsn, err := dsnWithPath(usage.DefaultDSN, path)
	if err != nil {
		return nil, err
	}
	st, err := usage.OpenSQLite(dsn)
	if err != nil {
		return nil, fmt.Errorf("打开用量库: %w", err)
	}
	return st, nil
}

// dsnWithPath 把默认 DSN 里的库文件换成路径,查询参数原样保留。
//
// ⚠️ **查询参数不许在这里重写一遍** —— journal_mode / busy_timeout /
// _txlock=immediate 都写在各包的 DefaultDSN 里,抄一份迟早漂(L19)。
func dsnWithPath(def, path string) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return def, nil
	}
	// ⚠️ DSN 里 "?" 与 "#" 是分隔符 —— 路径里带这两个字符会把 DSN 拆坏。
	if strings.ContainsAny(path, "?#") {
		return "", errors.New("库文件路径里不许有 ? 或 #")
	}
	i := strings.Index(def, "?")
	if i < 0 {
		return "", fmt.Errorf("默认 DSN 里没有查询参数: %s", def)
	}
	base, query := def[:i], def[i:]
	// base 形如 "file:accounts.db" —— 只换文件名,协议前缀原样。
	if !strings.HasPrefix(base, "file:") {
		return "", fmt.Errorf("默认 DSN 不是 file: 形式: %s", def)
	}
	return "file:" + path + query, nil
}

// splitList 把逗号分隔的清单拆成条目(去掉空白,丢掉空项)。
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// resolveWhitelistBy 定白名单的判定主体。
//
// ⚠️ **auto 跟着鉴权方式走** —— 开了令牌鉴权就按令牌 id,没开就按 IP。
func resolveWhitelistBy(by string, requireToken bool) (string, error) {
	switch by {
	case whitelistByAuto:
		if requireToken {
			return whitelistByToken, nil
		}
		return whitelistByIP, nil
	case whitelistByIP, whitelistByToken:
		return by, nil
	default:
		return "", fmt.Errorf("-whitelist-by 只能是 %s / %s / %s", whitelistByAuto, whitelistByIP, whitelistByToken)
	}
}
```

**`cmd/gateway/main.go` 的第二段（`serve`）** —— 追加到同一文件：

```go

// runServe 装配并起网关。
//
// ⚠️ **装配与「监听」分开** —— buildServer 只装配出 handler(可测),
// runServe 才负责监听端口与退出信号。
func runServe(ctx context.Context, o options, stdout, stderr io.Writer) error {
	logger := log.New(stderr, "gateway ", log.LstdFlags|log.LUTC)

	handler, closeAll, err := buildServer(o, logger)
	if err != nil {
		return err
	}
	defer closeAll()

	srv := &http.Server{
		Addr:              o.addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
	}
	ln, err := net.Listen("tcp", o.addr)
	if err != nil {
		return fmt.Errorf("监听 %s: %w", o.addr, err)
	}
	fmt.Fprintf(stderr, "网关已启动: %s\n", ln.Addr())

	// 退出信号 ⇒ 优雅关(L15)。
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutCtx)
}

// buildServer 装配出网关的 handler。
//
// ⚠️ **单独拆出来是为了能测** —— 测试用 httptest.NewServer(handler),
// 而 runServe 只负责「监听 + 退出信号」。
func buildServer(o options, logger *log.Logger) (http.Handler, func(), error) {
	var closers []func() error
	closeAll := func() {
		for i := len(closers) - 1; i >= 0; i-- {
			_ = closers[i]()
		}
	}

	// ① 账号池
	poolStore, err := openPoolStore(o.accountsDB)
	if err != nil {
		closeAll()
		return nil, nil, err
	}
	closers = append(closers, poolStore.Close)

	// ② 调度器:候选源用 pool.Loader ⇒ **按并发数有界加载**(规格 §7,L12)。
	loader := pool.NewLoader(pool.LoaderOptions{Concurrency: o.concurrency})
	policy := pool.ForbiddenPolicy{Threshold: o.forbiddenThreshold, Window: o.suspectWindow}
	sched, err := gateway.NewScheduler(poolStore, pool.SchedulerOptions{
		Candidates: loader,
	}, policy)
	if err != nil {
		closeAll()
		return nil, nil, err
	}

	// ③ 令牌存储与服务
	tokenStore, err := openTokenStore(o.tokensDB)
	if err != nil {
		closeAll()
		return nil, nil, err
	}
	closers = append(closers, tokenStore.Close)
	tokenSvc, err := token.NewService(tokenStore, time.Now)
	if err != nil {
		closeAll()
		return nil, nil, err
	}

	// ④ 鉴权器:要令牌才装(L8 默认开)。
	var auth *gateway.TokenAuthenticator
	if o.requireToken {
		auth, err = gateway.NewTokenAuthenticator(tokenSvc)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
	}

	// ⑤ 限流器:没给速率就不装(L11)。
	var lim *gateway.Limiter
	if o.rate > 0 || o.globalRate > 0 {
		lim, err = gateway.NewLimiter(gateway.LimiterConfig{
			PerKeyRate:  o.rate,
			PerKeyBurst: o.burst,
			GlobalRate:  o.globalRate,
			GlobalBurst: o.globalBurst,
		}, time.Now)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
	}

	// ⑥ 白名单:没给条目就不装(L10);判定主体按 -whitelist-by 定(L9)。
	var wl *gateway.Whitelist
	if items := splitList(o.whitelist); len(items) > 0 {
		by, err := resolveWhitelistBy(o.whitelistBy, o.requireToken)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
		wopts := gateway.WhitelistOptions{Logger: logger}
		switch by {
		case whitelistByToken:
			// ⚠️ **按令牌 id 判定 ⇒ 必须开了令牌鉴权** ——
			//   否则 context 里没有令牌,白名单 fail-closed ⇒ 全员 403。
			if !o.requireToken {
				closeAll()
				return nil, nil, errors.New("-whitelist-by=token 需要 -require-token=true")
			}
			wopts.Key = gateway.TokenWhitelistKey
		case whitelistByIP:
			// ⚠️ Key 留空 ⇒ 用网关自带的「按来源 IP」判定(L9)。
		}
		wl, err = gateway.NewWhitelist(items, wopts)
		if err != nil {
			closeAll()
			return nil, nil, err
		}
	}

	// ⑦ 用量(L14):usage.SQLiteStore 直接满足 gateway.UsageSink。
	usageStore, err := openUsageStore(o.usageDB)
	if err != nil {
		closeAll()
		return nil, nil, err
	}
	closers = append(closers, usageStore.Close)

	// ⑧ 网关
	gw, err := gateway.NewServer(sched, clientFactory, gateway.ServerOptions{
		Logger:        logger,
		MaxAttempts:   o.maxAttempts,
		Limiter:       lim,
		RateLimitKey:  gateway.TokenRateLimitKey,
		Whitelist:     wl,
		Authenticator: auth,
		UsageSink:     usageStore,
	})
	if err != nil {
		closeAll()
		return nil, nil, err
	}
	return gw, closeAll, nil
}
```

### 3.4 新建 `cmd/gateway/token.go`（全文）

```go
// cmd/gateway/token.go —— 令牌管理面。
//
// ⚠️ **三个动作都走 token.Service** —— 不许直接调 token.Store(L2):
// Store 是导出接口,绕过 Service 就绕过了「明文只返回一次」。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"gptrgtry/internal/token"
)

// runToken 跑令牌管理面。
func runToken(ctx context.Context, cmd *command, stdout, stderr io.Writer) error {
	store, err := openTokenStore(cmd.opts.tokensDB)
	if err != nil {
		return err
	}
	defer store.Close()
	svc, err := token.NewService(store, time.Now)
	if err != nil {
		return err
	}

	switch cmd.action {
	case tokenActionCreate:
		return tokenCreate(ctx, svc, cmd.opts, stdout)
	case tokenActionList:
		return tokenList(ctx, svc, stdout)
	case tokenActionRevoke:
		return tokenRevoke(ctx, svc, cmd.opts, stdout)
	default:
		return fmt.Errorf("未知动作 %q(可用:%s / %s / %s)",
			cmd.action, tokenActionCreate, tokenActionList, tokenActionRevoke)
	}
}

// tokenCreate 造一个令牌并把明文打到 stdout。
//
// ⚠️ **明文只在这里出现一次**(L3)—— 之后库里只剩哈希。
// ⚠️ **输出里不含哈希**(L4)—— 只打 id / secret / 时刻。
func tokenCreate(ctx context.Context, svc *token.Service, o options, stdout io.Writer) error {
	if strings.TrimSpace(o.tokenName) == "" {
		return errors.New("token create 需要 -name")
	}
	tok, secret, err := svc.Create(ctx, o.tokenName)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "id: %s\n", tok.ID)
	fmt.Fprintf(stdout, "secret: %s\n", secret)
	fmt.Fprintf(stdout, "created_at: %s\n", tok.CreatedAt.UTC().Format(time.RFC3339))
	return nil
}

// tokenList 列出令牌。
//
// ⚠️ **只打非凭据字段** —— 绝不整体打印 token.Token
// (`%+v` 会把 SecretHash 带出来,L4)。
// ⚠️ **每行四列**:ID / 名字 / 创建时刻 / 状态。
func tokenList(ctx context.Context, svc *token.Service, stdout io.Writer) error {
	toks, err := svc.List(ctx)
	if err != nil {
		return err
	}
	for _, t := range toks {
		state := "有效"
		if t.Revoked() {
			state = "已吊销 " + t.RevokedAt.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n",
			t.ID, t.Name, t.CreatedAt.UTC().Format(time.RFC3339), state)
	}
	return nil
}

// tokenRevoke 吊销一个令牌。
//
// ⚠️ **吊销是即时的** —— 之后 Resolve 返回 token.ErrRevoked。
func tokenRevoke(ctx context.Context, svc *token.Service, o options, stdout io.Writer) error {
	if strings.TrimSpace(o.tokenID) == "" {
		return errors.New("token revoke 需要 -id")
	}
	if err := svc.Revoke(ctx, o.tokenID); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "已吊销: %s\n", o.tokenID)
	return nil
}
```

### 3.5 新建 `cmd/gateway/import.go`（全文）

```go
// cmd/gateway/import.go —— 账号导入。
//
// ⚠️ **导入文件是凭据文件**(里面有 access_token / refresh_token)——
// 只从**路径**读,文件本身不入库;错误文本里不回显文件内容。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"gptrgtry/internal/pool"
	"gptrgtry/internal/proxy"
)

// runImport 跑账号导入。
func runImport(ctx context.Context, cmd *command, stdout, stderr io.Writer) error {
	if strings.TrimSpace(cmd.opts.importFile) == "" {
		return errors.New("import 需要 -file")
	}
	store, err := openPoolStore(cmd.opts.accountsDB)
	if err != nil {
		return err
	}
	defer store.Close()

	// 代理分配器:给了 -proxy-sticky 就按邮箱派生身份(L17);
	// 没给 ⇒ 记录里必须自带 proxy_url(否则 importer 会给出一句清楚的报错)。
	var alloc pool.ProxyAllocator
	if cmd.opts.proxySticky != "" {
		alloc = proxy.NewEmailAllocator(proxy.StickyConfig{
			Endpoint: cmd.opts.proxySticky,
			Identity: cmd.opts.proxyIdentity,
			Platform: cmd.opts.proxyPlatform,
			Token:    cmd.opts.proxyToken,
		})
	}

	f, err := os.Open(cmd.opts.importFile)
	if err != nil {
		return fmt.Errorf("打开导入文件: %w", err)
	}
	defer f.Close()

	imp := pool.NewImporter(store, alloc, pool.ImportOptions{})
	res, err := imp.Import(ctx, f)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "已导入账号数: %d\n", res.Imported)
	return nil
}
```

### 3.6 新建 `config/gateway.example.conf`（全文）

```
# gateway 的配置文件模板。
#
# 用法:gateway -config config/local.conf serve
#       gateway -config config/local.conf token create -name ops
#
# 格式:一行一个开关,写成 -开关=值(与命令行用同一个开关名)。
#   - `#` 开头是注释,空行忽略。
#   - `--开关=值` 也认。
#   - ⚠️ **只认 `-开关=值`** —— 写成 `-开关 值`(空格分隔)会被当成一个整体的开关名,
#     报错完全不指向真正原因。
#   - 值里可以写 ${NAME},解析时换成环境变量的值。
#     口令/token 用这个写法,文件里就不留明文凭据了。
#   - 命令行里给的开关**覆盖**这里的同名开关
#     (文件参数排在前面,命令行参数排在后面)。
#
# ⚠️ 这份是模板:大部分行是注释掉的,按你实际用的那一套取消注释。
# ⚠️ 填好的文件(config/local.conf)不要提交 —— 里面有口令。
# ⚠️ **所有子命令共用这一张开关表** —— 跑哪个子命令就用哪几组;
#    与该子命令无关的开关不生效(不是错误)。

# ─────────────────────────────────────────────────────────────
# 存储位置(三个子命令都要用)
# ─────────────────────────────────────────────────────────────

# 账号库(账号池)。默认 accounts.db。
#-accounts-db=accounts.db

# 令牌库(对外访问令牌)。默认 tokens.db。
# ⚠️ **这里只能放路径,不能放令牌** —— 令牌明文只在 token create 的 stdout 上出现一次。
#-tokens-db=tokens.db

# 用量库。默认 usage.db。
#-usage-db=usage.db

# ─────────────────────────────────────────────────────────────
# serve:监听与鉴权
# ─────────────────────────────────────────────────────────────

# 监听地址。默认只听回环;对外监听要显式写。
# ⚠️ **别忘了改** —— 默认 127.0.0.1 只对本机开放。
#-addr=0.0.0.0:8080

# 要不要令牌。默认 true(fail-closed)。
# ⚠️ 关掉它 = 网关对所有能连上的人开放。
#-require-token=true

# 白名单条目(逗号分隔)。留空 = 不启用白名单。
# ⚠️ 按令牌判时,名单里写 **令牌 id**(tok_xxx),**不是 secret**。
#-whitelist=tok_0123456789abcdef
#-whitelist=203.0.113.0/24

# 白名单按什么判定:auto | ip | token。
#   auto(默认) = 开了令牌鉴权就按令牌 id,没开就按来源 IP。
#   ip         = 名单里写 IP / 网段。
#   token      = 名单里写令牌 id(需要 -require-token=true)。
#-whitelist-by=auto

# ─────────────────────────────────────────────────────────────
# serve:限流(全 0 = 不限流)
# ─────────────────────────────────────────────────────────────

# 每个调用方每秒几个令牌 + 桶容量。
#-rate=2
#-burst=4

# 全网关每秒几个令牌 + 桶容量。
#-global-rate=20
#-global-burst=40

# ─────────────────────────────────────────────────────────────
# serve:账号池
# ─────────────────────────────────────────────────────────────

# 并发上界。它决定**每次取号加载多少账号**(并发数 × 倍数)。
#-concurrency=8

# 每个子请求最多试几次(含第一次);0 = 用默认值。
#-max-attempts=3

# 403 次数阈值;0 = 只累计不封号。
#-forbidden-threshold=3

# 403 嫌疑窗口。
#-suspect-window=30m

# ─────────────────────────────────────────────────────────────
# token:令牌管理面
# ─────────────────────────────────────────────────────────────

# token create 的名字(人类可读的标签,不参与鉴权)。
#-name=ops

# token revoke 的令牌 id。
#-id=tok_0123456789abcdef

# ─────────────────────────────────────────────────────────────
# import:账号导入
# ─────────────────────────────────────────────────────────────

# 导入文件(JSONL,每行一个账号)。
# ⚠️ **里面有 access_token / refresh_token** —— 这个文件**绝对不要提交**。
#-file=accounts.jsonl

# 粘性会话网关地址(resin 这类):http://host:port 或 socks5://host:port。
# 给了它,导入时没写 proxy_url 的记录会按邮箱派生一个身份(同号 ⇒ 同出口)。
#-proxy-sticky=http://127.0.0.1:2260
#-proxy-identity={platform}.{account}
#-proxy-platform=Default
#-proxy-token=${RESIN_PROXY_TOKEN}
```

### 3.7 **不许改**清单

| 文件 | 为什么不许动 |
|---|---|
| `internal/gateway/**` | P4-1~P4-7 的交付物；本卡只**装配**不重写 |
| `internal/token/**` | P4-5 的交付物；本卡只**调用** |
| `internal/pool/**`、`internal/usage/**`、`internal/proxy/**` | P0-4 / P3-* / P4-6 的交付物 |
| `internal/imgapi/**`、`internal/auth/**` 等 | 与本卡无关 |
| `cmd/regtest/main.go` | L6：只允许改 `cmd/regtest/config.go` |
| `cmd/regtest/config_test.go` | L6：**一个字都不许改** |
| `config/regtest.example.conf`、`config/proxies.example.txt` | 与本卡无关 |
| `config/README.md` | ⚠️ **只许在模板文件表里加一行**（登记本卡新建的 `gateway.example.conf`）；**其余一个字都不许改** |
| `go.mod` / `go.sum` | 本卡**不引入新依赖**（`modernc.org/sqlite` 已在 go.mod 里） |
| `outlook.txt` / `gptfree.txt` / `config/local.conf` | 真实凭据，永不入库 |

---

## 四、端到端链路

### 4.1 `gateway serve`

```
配置文件(config/local.conf,一行一个开关)
   │  cliconf.ConfigFileArgs  ⇒  ["-addr=…", "-tokens-db=…", …]
   │  命令行参数排在后面 ⇒ 覆盖配置文件
   ▼
parseCommand ⇒ command{name:"serve", opts}
   ▼
buildServer
   ├─ openPoolStore     → internal/pool/sqlite.Open(DSN)
   ├─ pool.NewLoader    → 候选源(并发数 × 倍数)
   ├─ gateway.NewScheduler(poolStore, {Candidates: loader}, policy)
   ├─ openTokenStore    → internal/token.OpenSQLite(DSN)
   ├─ token.NewService  → 令牌管理面
   ├─ gateway.NewTokenAuthenticator(tokenSvc)   (require-token 时)
   ├─ gateway.NewLimiter(cfg)                   (给了速率时)
   ├─ gateway.NewWhitelist(items, {Key})        (给了名单时)
   ├─ openUsageStore    → internal/usage.OpenSQLite(DSN)
   └─ gateway.NewServer(sched, clientFactory, {…})
   ▼
http.Server{Handler: gw}  ⇒  net.Listen  ⇒  Serve
   ▼
SIGINT / SIGTERM  ⇒  srv.Shutdown(10s)  ⇒  关三个库
```

### 4.2 `gateway token create`

```
token.Service.Create(ctx, name)
   ├─ token.NewID()      ⇒ "tok_" + 16 位 hex
   ├─ token.NewSecret()  ⇒ base64url(32 字节随机)
   ├─ token.HashSecret() ⇒ SHA-256 hex
   └─ store.Create(只有哈希的 Token)
   ▼
stdout: id / secret / created_at          ← **明文只在这里出现一次**
stderr: 空
```

### 4.3 `gateway import`

```
读 JSONL → pool.Importer.Import(ctx, r)
   ├─ 解析每条(错误里只有行号,**没有邮箱/token**)
   ├─ 身份固定:指纹模板 id / device_id / 会话 id(会话 id ≠ 设备 id)
   ├─ 代理绑定:记录自带 proxy_url ⇒ 用它;否则问分配器(粘性身份按邮箱派生)
   └─ **一个事务**写完 ⇒ 任一条失败 ⇒ 全批回滚
```

---

## 五、用例表

### 5.1 `internal/cliconf/cliconf_test.go`（Task 1 新建）

| 编号 | 用例 | 断言 |
|---|---|---|
| T48.1 | `SplitConfigArg` | 四种写法都认：`-config x` / `-config=x` / `--config x` / `--config=x`；**没有** `-config` ⇒ 路径空串、参数原样返回；`-config` 后面没路径 ⇒ 报错 |
| T48.2 | `ConfigFileArgs` | `#` 注释与空行忽略；`--开关=值` 也认（产出 `-开关=值`）；**行号从 1 开始**（第 2 行不是开关 ⇒ 错误里说「第 2 行」） |
| T48.3 | `ConfigFileArgs` | 空的开关（`-` 单独一行）⇒ 报错；文件读不到 ⇒ 报错（错误里带路径） |
| T48.4 | `ExpandEnv` | `${NAME}` 被换成环境变量的值；**没设置的环境变量 ⇒ 报错且错误里提到变量名**（不许静默换成空串） |
| T48.5 | `ConfigFileArgs` + `ExpandEnv` 串起来 | 配置文件里写 `-proxy-token=${NAME}` ⇒ 产出的参数里是**展开后的值** |

### 5.2 `cmd/regtest/config_cliconf_test.go`（Task 1 **新建**；`config_test.go` 一个字不改）

| 编号 | 用例 | 断言 |
|---|---|---|
| T48.6 | **两份实现不许漂** | 同一份配置文件：`cliconf.ConfigFileArgs(path)` 产出的参数，与 `cmd/regtest` 的 `parseFlags` **实际吃进去的开关**逐个相同（同一个开关名、同一个值） |

### 5.3 `cmd/gateway/main_test.go`（Task 2 新建）

> ⚠️ **T48.29 是后补的**（编号沿用全局连续号，所以落在本表最后）—— 它补的是**硬约束**「文件参数在前 ⇒ 命令行覆盖文件」的用例。

| 编号 | 用例 | 断言 |
|---|---|---|
| T48.7 | 子命令分发 | `serve` / `token` / `import` 三个名字**用 `parseCommand` 认**（`run()` 的分发分支是 Task 3 / Task 4 的事）；**没给子命令 ⇒ 打印用法、退出码 2**；未知子命令 ⇒ 退出码 1 |
| T48.8 | `dsnWithPath` | 默认 DSN 里的**查询参数原样保留**、只换库文件名；路径为空 ⇒ 原样返回；路径含 `?` 或 `#` ⇒ 报错 |
| T48.9 | `-require-token` 默认值 | **默认 true**（fail-closed）；`-require-token=false` 才关掉 |
| T48.10 | `-whitelist-by` | `auto` + `require-token=true` ⇒ 按令牌 id；`auto` + `require-token=false` ⇒ 按 IP；`-whitelist-by=token` + `-require-token=false` ⇒ **启动即报错**；给了别的值 ⇒ 报错 |
| T48.11 | 网关**要求令牌** | `-require-token=true` 时，不带 `Authorization` ⇒ **401**；带一个**已吊销**的令牌 ⇒ **401**；带一个有效的令牌 ⇒ 进到生图链路（**200**） |
| T48.12 | 白名单按**令牌 id** | `-require-token=true` + `-whitelist=<令牌 id>` ⇒ 带该令牌的请求 **200**；带**别的**令牌 ⇒ **403** |
| T48.13 | 白名单按 **IP** | `-require-token=false` + `-whitelist=127.0.0.1` ⇒ 请求 **200**；`-whitelist=203.0.113.7` ⇒ **403** |
| T48.14 | 限流 | `-rate` 很小 ⇒ 第二个请求 **429** 且带 **`Retry-After`** 头 |
| T48.15 | 用量落库 | 一次 200 之后，用量库里有一条该主体的记录（主体 = **令牌 id**） |
| T48.16 | 池里没号 | 账号库是空的 ⇒ 请求 ⇒ **503**，且响应体里**没有邮箱、没有 token** |
| T48.17 | 优雅退出 | `ctx` 取消 ⇒ `srv.Shutdown` 走完、监听端口释放、三个库都关掉 |
| T48.29 | **配置文件 vs 命令行的覆盖方向** | 同一份配置文件给 `-addr`，命令行**再给一次** `-addr` ⇒ **命令行的那个生效**（文件参数在前、命令行在后 ⇒ 命令行覆盖文件）；只给文件不给命令行 ⇒ 用文件里的值 |

### 5.4 `cmd/gateway/token_test.go`（Task 3 新建）

| 编号 | 用例 | 断言 |
|---|---|---|
| T48.18 | `token create` | stdout 上**恰好出现一次**明文 secret；**stderr 是空的**；**stdout 里不含哈希**；库里那条记录的 `SecretHash` == `token.HashSecret(明文)` |
| T48.19 | `token create` 的**一次性** | 同一个库里建两次 ⇒ 两次的明文**不同**、id **不同**；第一次的明文在第二次的输出里**不出现** |
| T48.20 | `token list` | 输出里**不含** secret、**不含**哈希（逐字节查）；每行四列：`ID / 名字 / 创建时刻 / 状态`；吊销后状态变成「已吊销 <时刻>」 ⚠️ **不要断言行的顺序** —— 存储层是 `ORDER BY created_at, id` ⇒ 同一秒内建的两个令牌**顺序不保证** ⇒ 按 **ID 回查**库里那条记录，再逐列比对 |
| T48.21 | `token revoke` | 吊销后 `svc.Resolve` 返回 `token.ErrRevoked`；**再吊销一次不报错**（幂等，`Store.Revoke` 的契约）；吊销不存在的 id ⇒ 报错、退出码 1 |
| T48.22 | 缺参数 | `token create` 没给 `-name` ⇒ 报错；`token revoke` 没给 `-id` ⇒ 报错 |

### 5.5 `cmd/gateway/import_test.go`（Task 4 新建）

| 编号 | 用例 | 断言 |
|---|---|---|
| T48.23 | 导入成功 | 导入 3 条 ⇒ 库里 3 个账号、状态 `fresh`；每个号的 `device_id` 非空、**`session_id` 与 `device_id` 不同** |
| T48.24 | 导入的**错误文本里没有凭据** | 某条缺 `email` ⇒ 报错里**有行号、没有邮箱**；某条的 `fingerprint_id` 不存在 ⇒ 报错里**有行号、没有邮箱** |
| T48.25 | 代理绑定 | 记录自带 `proxy_url` ⇒ 不需要分配器也能导入成功，库里 `proxy_url` 与文件里逐字相同 |
| T48.26 | 粘性身份分配 | 给了 `-proxy-sticky` 且记录没写 `proxy_url` ⇒ 导入成功；库里的 `proxy_identity` == `proxy.AccountForEmail(该邮箱)` |
| T48.27 | 缺代理绑定 | 记录没写 `proxy_url` 且**没给** `-proxy-sticky` ⇒ 报错并指出**行号** |
| T48.28 | 导入是**一个事务** | 第 2 条非法（邮箱重复）⇒ 报错，且**第 1 条也不在库里**（全批回滚） |

---

## 六、变异自证

### 6.1 变异表

| 编号 | 变异名 | 锚点（改什么） | 期望红在 |
|---|---|---|---|
| P48-M1 | **环境变量没设置时静默换成空串** | `internal/cliconf/cliconf.go`：`ExpandEnv` 里 `missing` 的收集**整块删掉** | T48.4 |
| P48-M2 | **行号从 0 开始** | `internal/cliconf/cliconf.go`：`ConfigFileArgs` 里 `lineNo := i + 1` ⇒ `lineNo := i` | T48.2 |
| P48-M3 | **DSN 的查询参数被丢掉** | `cmd/gateway/main.go`：`dsnWithPath` 里 `return "file:" + path + query, nil` ⇒ 改成 `_ = query` + `return "file:" + path, nil` ⚠️ **只把 `+ query` 删掉会编译失败**（`query` 变成「declared and not used」）⇒ 那是**假红**，必须带上 `_ = query` | T48.8 |
| P48-M4 | **默认不要求令牌** | `cmd/gateway/main.go`：`registerFlags` 里 `fs.BoolVar(&o.requireToken, "require-token", true,` ⇒ 改成 `fs.BoolVar(&o.requireToken, "require-token", false,`（**只改 `true` 这一个字**，后面的说明串一个字都不许动） | T48.9 / T48.11 |
| P48-M5 | **白名单永远按 IP 判** | `cmd/gateway/main.go`：`buildServer` 里 `wopts.Key = gateway.TokenWhitelistKey` ⇒ 删掉（改成按 IP 判） | T48.12 |
| P48-M6 | **限流器没装** | `cmd/gateway/main.go`：`buildServer` 里 `if o.rate > 0 \|\| o.globalRate > 0 {` ⇒ 改成 `if false {`（**两个条件一起去掉**） | T48.14 |
| P48-M7 | **令牌创建绕过 `token.Service`** | `cmd/gateway/token.go`：`tokenCreate` 里 `svc.Create(ctx, o.tokenName)` ⇒ 改成手搓 `store.Create(...)` + 自己造 secret ⚠️ 改完**不要把 `svc` 留成未使用**（`declared and not used` ⇒ 编译失败 ⇒ 假红）—— 要么继续用 `svc` 取别的信息，要么把那个形参删掉 ⚠️ **「绕过得对」是黑盒不可区分的**（自己算同样的哈希、用同样的库 ⇒ 行为与 `Service.Create` **完全一样** ⇒ 用例不会红 ⇒ 假红）⇒ **要取「绕过得有缺陷」那一种**：让**明文直接进 `SecretHash`** ⇒ 存储层的 `isSecretHash` 守卫会挡下来 ⇒ T48.18 真红 | T48.18 |
| P48-M8 | **整体打印 `token.Token`** | `cmd/gateway/token.go`：`tokenList` 循环体里**那三行** —— `state := "有效"` / `if t.Revoked() {` / `state = "已吊销 " + t.RevokedAt.UTC().Format(time.RFC3339)` / `}` / `fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n",` / `t.ID, t.Name, t.CreatedAt.UTC().Format(time.RFC3339), state)` —— **整块**换成 `fmt.Fprintf(stdout, "%+v\n", t)` ⚠️ **只换 `Fprintf` 那两行会编译失败**（下一行的参数留在那儿 ⇒ `too many arguments`）；**只换成两行、不删 `state := "有效"` 那几行也会编译失败**（`state` 变成 `declared and not used`）⇒ **两个坑都会踩到** ⇒ 必须是**整块替换** | T48.20 |
| P48-M9 | **明文也打到 stderr** | `cmd/gateway/token.go`：`tokenCreate` 里 `fmt.Fprintf(stdout, "secret: %s\n", secret)` ⇒ 改成 `fmt.Fprintf(stderr, "secret: %s\n", secret)`（**只把 `stdout` 换成 `stderr`**，格式串与参数一个字都不许动） ⚠️ **参考实现里 `tokenCreate` 没有 `stderr` 形参** ⇒ 光换 `stdout` **编译不过** ⇒ 变异时要**额外**给 `tokenCreate` 加上 `stderr io.Writer` 形参，并从 `runToken` 里把 `stderr` 传下来（**锚点那一行本身**格式串与参数一个字都不许动） | T48.18 |
| P48-M10 | **导入不是一个事务** | `cmd/gateway/import.go`：`runImport` 里 `imp := pool.NewImporter(store, alloc, pool.ImportOptions{})` ⇒ **推荐做法（协调方第十一轮实测通过）**：把 store 包一层**空壳 `WithTx`** —— 新增 `type noTxStore struct{ pool.Store }` 与 `func (s noTxStore) WithTx(ctx context.Context, fn func(pool.Store) error) error { return fn(s.Store) }`，再把 `openPoolStore` 再把 `openPoolStore` 的返回值**改名成 `st`**（`st, err := openPoolStore(cmd.opts.accountsDB)` ⇒ `defer st.Close()`，⚠️ **原变量名就叫 `store`**，不改名直接写 `noTxStore{st}` 会**编译不过**），然后 `var store pool.Store = noTxStore{st}`⇒ 导入器照旧跑，但**整批不再是事务**（每条各自自动提交 ⇒ 第 2 条失败时第 1 条留在库里） ⚠️ **这条路线真正的锚点是 `store, err := openPoolStore(cmd.opts.accountsDB)`（命中 1）**，而 **`imp := …` 那行一个字都不许动** ⇒ 变异前后**两个锚点都命中 1**；若照字面去改 `imp` 那行 ⇒ 命中 0 ⇒ 那是**另一条路**（见下） ⚠️ **另一条路（逐条自己写）有两个坑**：① 删掉 `imp := …` 之后 **`alloc` 也变成 `declared and not used`**（它只被那一行用到）⇒ 编译失败 ⇒ **假红** ⇒ `alloc` 要么在逐条路径里**用上**（`alloc.Allocate(ctx, email)`），要么把分配器块一起删掉 —— 但删掉会让 `-proxy-sticky` 的行为消失 ⇒ **T48.26 连带红** ⇒ **不许选那条**；② 逐条路径**必须自己复刻**导入器的报错文案（行号 + 「没有代理绑定」）⇒ 否则 **T48.24 / T48.27 连带红** | T48.28 |
| P48-M11 | **用量 sink 没装** | `cmd/gateway/main.go`：`buildServer` 里 `UsageSink: usageStore` ⇒ `UsageSink: nil` | T48.15 |
| P48-M12 | **`-whitelist-by=token` 不检查前提** | `cmd/gateway/main.go`：`buildServer` 里 `if !o.requireToken {`（**紧跟的三行**是 `closeAll()` / `return nil, nil, errors.New("-whitelist-by=token 需要 -require-token=true")` / `}`）⇒ **整块删掉** | T48.10 |
| P48-M13 | **参数顺序反了（命令行不再覆盖文件）** | `cmd/gateway/main.go` 的 `parseCommand` 里 `parseArgs = append(fileArgs, rest...)` ⇒ 改成 `parseArgs = append(rest, fileArgs...)` ⚠️ **这是第六轮补的 T48.29 的配套变异** —— 在 T48.29 落地之前，本卡**没有任何用例钉住**这条硬约束（§6.1 原先的十二条里**没有一条**动的是这个顺序）⇒ 顺序写反了也没人红 | T48.29 |

### 6.2 硬约束（**与前几卡同款**）

- 做法：**仓库外副本**上改坏 ⇒ 跑测试 ⇒ 打印证据 ⇒ **还原**（重新拷一份，**不许用 `git checkout --`**）⇒ 还原后必须全绿。**工作区全程不要放改坏的代码。**
- 脚本必须**打印锚点命中次数**，≠ 1 立即中止。
- ⚠️ **锚点必须逐字取自参考实现、且在那个文件里唯一** —— 本表「锚点」列给的就是**可以直接拿去 grep 的那段**。表里**不许**出现 `…` 这种缩写（照抄去 grep 会命中 0 ⇒ 脚本当场中止 ⇒ 等于这条变异没做）。
- ⚠️ **表格里的 `|` 要转义** —— 例如 `if a || b` 写成 `if a \|\| b`，否则这行会多出一列 ⇒ **锚点列与「期望红在」列串位**（读到的锚点是错的、读不到用例编号）。
- **不能是编译失败、不能是 panic** —— 那叫**假红**，必须改写这条变异（见 §6.3）。
- 必须红在**指定用例**上（连带红要**一并贴出来**）。

### 6.3 **故意不设**的变异（写清楚理由，别硬凑）

| 想设的 | 为什么**不**设 |
|---|---|
| 「`cmd/regtest` 里也留一份实现」 | 改完之后**行为完全一样** ⇒ 用例不会红 ⇒ **假红**。这条靠 **T48.6（两份实现不许漂）** + 代码评审保证 |
| 「`token create` 的输出少打 id」 | 用例只关心 secret 出现一次 ⇒ 不会红 ⇒ **假红**。改成在 **T48.18** 里**明确断言 stdout 里含 id** |
| 「`dsnWithPath` 把 `file:` 前缀去掉」 | 拼出来的 DSN 仍然能开库 ⇒ 用例不会红 ⇒ **假红**。这条靠 **T48.8** 里断言**前缀与查询参数都原样**来覆盖 |
| 「关掉 `signal.NotifyContext`」 | 优雅退出测的是「ctx 取消 ⇒ 端口释放」⇒ 换一种实现照样红 ⇒ **假红**。这条靠 **T48.17** 的行为断言覆盖 |

---

## 七、交给下游的义务（本卡只拍板，落地在别的卡）

- **P5-2（配置下发 / 进程生命周期）** —— ⚠️ **本卡的网关进程不跑任何后台任务**：
  - `pool.RefreshWorker`（P3-13）—— 401 的自动续期**没有进程拥有** ⇒ 网关里 **401 只会切号，不会续期**；
  - `pool.QuotaChecker`（P3-6）—— **额度状态不会自动更新**；
  - `pool.ExpiryScanner`（P3-10）—— **过期租约不会定时回收**（只在取号撞到空池时回收一次）。
  ⇒ 拥有进程生命周期的那张卡（P5-2 或新卡）必须把这三个 worker 挂起来。
- **P5-2 —— 远程管理面** —— 本卡只有**单机 CLI**；「多节点下谁能建令牌」「管理密钥怎么下发与轮换」**没有答案** ⇒ 归 P5-2。
- **P5-1（共享存储）** —— `internal/token` / `internal/pool` / `internal/usage` 的 SQLite 实现都是**单机版** ⇒ 多节点各建各的 ⇒ P5-1 必须换掉它们（`cmd/gateway` 只依赖 `Store` 接口，**换实现不用改本卡**）。
- **P4-6（用量）** —— `gateway.UsageQuerier`（按 apikey 查用量）**至今零调用点** ⇒ 要么给网关加一个只读查询端点/命令，要么明确它只是库。
- **P2-5 / P3-8** —— 上游错误 → `pool.Trigger` 的映射已经在 `internal/pool/errmap` 里，**本卡不碰**。

---

## 八、Task 划分

⚠️ **本卡有 4 个 Task。** 理由：Task 1（共享配置文件入口）是**独立可验收**的基础件；Task 2（serve 装配）是**网关本体**；Task 3（令牌管理面）与 Task 4（账号导入）各有自己的领域契约（明文一次性 / 一个事务）⇒ 各自能单独过一遍评审。

### Task 1：`internal/cliconf` —— 共享的配置文件入口

**Files:**
- Create: `internal/cliconf/cliconf.go`
- Create: `internal/cliconf/cliconf_test.go`
- Modify: `cmd/regtest/config.go`（**只改这一个文件**：实现搬走 + 薄封装）
- Create: `cmd/regtest/config_cliconf_test.go`（**新增**；`config_test.go` 不许改）

**Interfaces:**
- Consumes: 标准库 `errors` / `fmt` / `os` / `regexp` / `strings`。
- Produces:
  - `cliconf.SplitConfigArg(args []string) (path string, rest []string, err error)`
  - `cliconf.ConfigFileArgs(path string) ([]string, error)`
  - `cliconf.ExpandEnv(s string) (string, error)`

**Steps:**
- [ ] **Step 0: 基线** —— `go build ./... && go vet ./... && go test ./... -count=1`（**剥掉 `OPENAI_*`**），必须全绿才开始改。
- [ ] **Step 1**: 写 `internal/cliconf/cliconf.go` —— 照抄 §三·3.1 全文。
- [ ] **Step 2**: 写 `internal/cliconf/cliconf_test.go` —— T48.1~T48.5。
- [ ] **Step 3**: 改 `cmd/regtest/config.go` —— 照抄 §三·3.2 全文（**只有这一个文件**）。
- [ ] **Step 4**: 写 `cmd/regtest/config_cliconf_test.go` —— T48.6。
- [ ] **Step 5**: 跑测试确认绿 —— `go test ./internal/cliconf/ ./cmd/regtest/ -count=1`（剥掉 `OPENAI_*`）。
- [ ] **Step 6**: 索引版 gofmt —— `git show :internal/cliconf/cliconf.go | gofmt -d`（空 = 干净），其余三个文件同样。
- [ ] **Step 7**: 变异自证 —— P48-M1、P48-M2（**仓库外副本**，锚点命中数 = 1、非编译失败、非 panic、红在指定用例）。
- [ ] **Step 8**: 提交（**显式 pathspec，绝不 `git add -A`**）：
  ```bash
  git add -- internal/cliconf/cliconf.go internal/cliconf/cliconf_test.go \
            cmd/regtest/config.go cmd/regtest/config_cliconf_test.go
  git commit -m "refactor(cli): 配置文件的读取实现搬到 internal/cliconf,两个命令共用一份
  (…)
  Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
    internal/cliconf/cliconf.go internal/cliconf/cliconf_test.go \
    cmd/regtest/config.go cmd/regtest/config_cliconf_test.go
  ```

### Task 2：`cmd/gateway` 的 `serve` —— 装配 + 起服务

**Files:**
- Create: `cmd/gateway/main.go`
- Create: `cmd/gateway/main_test.go`
- Create: `config/gateway.example.conf`
- Modify: `config/README.md`（**只许在模板文件表里加一行**登记 `gateway.example.conf`；其余一个字都不许改）

**Interfaces:**
- Consumes: `internal/cliconf`（Task 1）、`internal/gateway`（`NewServer` / `NewScheduler` / `NewLimiter` / `NewWhitelist` / `NewTokenAuthenticator` / `TokenWhitelistKey` / `TokenRateLimitKey`）、`internal/pool`（`NewLoader` / `ForbiddenPolicy` / `DefaultForbiddenThreshold` / `DefaultSuspectWindow`）、`internal/pool/sqlite`（`Open` / `DefaultDSN`）、`internal/token`（`OpenSQLite` / `DefaultDSN` / `NewService`）、`internal/usage`（`OpenSQLite` / `DefaultDSN`）。
- Produces: `cmd/gateway` 的 `main` / `exitCode` / `parseCommand` / `buildServer` / `runServe`；包级变量 `clientFactory`（测试替换点）。

**Steps:**
- [ ] **Step 0: 基线** —— 同上。
- [ ] **Step 1**: 写 `cmd/gateway/main.go` —— 照抄 §三·3.3 全文（两段），
  ⚠️ **但 `run()` 只留 `serve` 分支**（`token` / `import` 两个分支是 Task 3 / Task 4 加的 —— 见 §3.3 开头的说明）。
- [ ] **Step 2**: 写 `cmd/gateway/main_test.go` —— T48.7~T48.17 **、T48.29**（覆盖方向那条，见 §5.3 表尾）。
  - ⚠️ **测试必须替换 `clientFactory`** 成假实现（返回一张固定图片）—— 否则会真去 `chatgpt.com`。
  - ⚠️ 账号库用**临时文件**的 SQLite（`internal/pool/sqlite` 的测试里 `file:<t.TempDir()>/t.db?…` 那种 DSN）—— `internal/pool` **没有内存实现**。
  - ⚠️ 插号要带**存在的指纹模板 id**（`browserfp.Templates()[0].ID`）—— 否则 `Account.Identity()` 报错 ⇒ 取号那一步就失败。
- [ ] **Step 3**: 写 `config/gateway.example.conf` —— 照抄 §三·3.6 全文。
- [ ] **Step 4**: 跑测试确认绿 —— `go test ./cmd/gateway/ -count=1`（剥掉 `OPENAI_*`）。
- [ ] **Step 5**: 索引版 gofmt —— `git show :cmd/gateway/main.go | gofmt -d`（空 = 干净），
  `cmd/gateway/main_test.go` 同样。
  ⚠️ **`config/gateway.example.conf` 不是 Go 文件 —— `gofmt` 报 `illegal character '#'`** ⇒ 改查「UTF-8 + 无行尾空格」。
  ⚠️ **`config/README.md` 是 markdown —— 同样不是 Go 文件** ⇒ 也只查「UTF-8 + 无行尾空格」。
- [ ] **Step 6**: 变异自证 —— P48-M3、P48-M4、P48-M5、P48-M6、P48-M11、P48-M12。
- [ ] **Step 7**: 提交（显式 pathspec）：
  ```bash
  git add -- cmd/gateway/main.go cmd/gateway/main_test.go config/gateway.example.conf config/README.md
  git commit -m "feat(gateway): cmd/gateway 的 serve —— 装配账号池/令牌/鉴权/限流/白名单并起服务
  (…)
  Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
    cmd/gateway/main.go cmd/gateway/main_test.go config/gateway.example.conf config/README.md
  ```

### Task 3：`cmd/gateway` 的 `token` —— 令牌管理面

**Files:**
- Create: `cmd/gateway/token.go`
- Create: `cmd/gateway/token_test.go`
- Modify: `cmd/gateway/main.go`（**只许往 `run()` 的 switch 里加一行**：
  `case cmdToken:` → `return runToken(ctx, cmd, stdout, stderr)`；**其余一个字都不许改**）

**Interfaces:**
- Consumes: `internal/token`（`NewService` / `Service.Create` / `Service.List` / `Service.Revoke` / `Service.Resolve` / `ErrRevoked`）。
- Produces: `cmd/gateway` 的 `runToken` / `tokenCreate` / `tokenList` / `tokenRevoke`。

**Steps:**
- [ ] **Step 0: 基线** —— 同上。
- [ ] **Step 1**: 写 `cmd/gateway/token.go` —— 照抄 §三·3.4 全文。
- [ ] **Step 1b**: 改 `cmd/gateway/main.go` 的 `run()` —— **只加两行**：
  ```go
	case cmdToken:
		return runToken(ctx, cmd, stdout, stderr)
  ```
  （加在 `case cmdServe:` 之后、`default:` 之前；**其余一个字都不许改**。）
- [ ] **Step 2**: 写 `cmd/gateway/token_test.go` —— T48.18~T48.22。
  - ⚠️ 断言「stdout 里**不含哈希**」要用**逐字节查**（`strings.Contains(stdout, tok.SecretHash)`），别用「出现了 `***` 就算过」那种恒真断言。
- [ ] **Step 3**: 跑测试确认绿 —— `go test ./cmd/gateway/ -count=1`（剥掉 `OPENAI_*`）。
- [ ] **Step 4**: 索引版 gofmt —— `git show :cmd/gateway/token.go | gofmt -d`（空 = 干净）。
- [ ] **Step 5**: 变异自证 —— P48-M7、P48-M8、P48-M9。
- [ ] **Step 6**: 提交（显式 pathspec）：
  ```bash
  git add -- cmd/gateway/token.go cmd/gateway/token_test.go
  git commit -m "feat(gateway): cmd/gateway 的 token 管理面 —— 建/列/吊销,明文只输出一次
  (…)
  Co-Authored-By: Claude Code <noreply@anthropic.com>" -- cmd/gateway/token.go cmd/gateway/token_test.go
  ```

### Task 4：`cmd/gateway` 的 `import` —— 账号导入

**Files:**
- Create: `cmd/gateway/import.go`
- Create: `cmd/gateway/import_test.go`
- Modify: `cmd/gateway/main.go`（**只许往 `run()` 的 switch 里加一行**：
  `case cmdImport:` → `return runImport(ctx, cmd, stdout, stderr)`；**其余一个字都不许改**）

**Interfaces:**
- Consumes: `internal/pool`（`NewImporter` / `ImportOptions` / `ProxyAllocator`）、`internal/proxy`（`NewEmailAllocator` / `StickyConfig` / `AccountForEmail`）。
- Produces: `cmd/gateway` 的 `runImport`。

**Steps:**
- [ ] **Step 0: 基线** —— 同上。
  - ⚠️ **允许**：把 `cmd/gateway/main.go` 里 `run()` **上方那段注释**（写着「Task 2 只装 `serve` 分支」）改成描述**最终形态**（三条分支都在）—— Task 3 之后那段注释**字面上已过时**。
    ⚠️ **只许动那段注释**，`run()` 的代码**只许加 `case cmdImport:` 那两行**。
- [ ] **Step 1**: 写 `cmd/gateway/import.go` —— 照抄 §三·3.5 全文。
- [ ] **Step 1b**: 改 `cmd/gateway/main.go` 的 `run()` —— **只加两行**：
  ```go
	case cmdImport:
		return runImport(ctx, cmd, stdout, stderr)
  ```
  （加在 `case cmdToken:` 之后、`default:` 之前；**其余一个字都不许改**。）
- [ ] **Step 2**: 写 `cmd/gateway/import_test.go` —— T48.23~T48.28。
  - ⚠️ 导入文件写在 `t.TempDir()` 里，**用完删**（`t.TempDir()` 自己会删）—— **绝不入库**。
  - ⚠️ 断言「错误文本里没有邮箱」要**逐字节查**：错误文本里**不许**出现那条记录的邮箱。
- [ ] **Step 3**: 跑测试确认绿 —— `go test ./cmd/gateway/ -count=1`（剥掉 `OPENAI_*`）。
- [ ] **Step 4**: 索引版 gofmt —— `git show :cmd/gateway/import.go | gofmt -d`（空 = 干净）。
- [ ] **Step 5**: 变异自证 —— P48-M10。
- [ ] **Step 6**: 提交（显式 pathspec）：
  ```bash
  git add -- cmd/gateway/import.go cmd/gateway/import_test.go
  git commit -m "feat(gateway): cmd/gateway 的 import —— 账号批量导入(一个事务)
  (…)
  Co-Authored-By: Claude Code <noreply@anthropic.com>" -- cmd/gateway/import.go cmd/gateway/import_test.go
  ```

---

## 九、明确不做的事

- **不做**远程管理端点 / 多节点 / 分布式（P5-1、P5-2）。
- **不做**后台续期 / 额度巡检 / 过期租约定时回收（P5-2，见 §七）。
- **不做**用量查询的命令行或端点（P4-6 的下游义务）。
- **不做**改 `internal/gateway` / `internal/token` / `internal/pool` / `internal/usage` / `internal/proxy` 的任何行为。
- **不做**改 `cmd/regtest` 的行为（只允许 Task 1 里那一个文件的机械搬迁）。
- **不做**引入新依赖。
- **不做**真实账号 / 真实上游的联调（那要真发请求、烧额度 ⇒ 归 `human_only` 的卡）。

---

## 协调方订正与验证记录

### 第一轮（2026-12-03 15:1x）：P4-8 补技术方案 ⇒ **本轮不派发**

- 按 loop-prompt 第 3 步：P4-8 是**设计级卡**（`plan` 字段写着「待产出」、「执行细则」写着**未展开成 brief 之前不得直接派发实现**）⇒ **本轮不派发实现**，改为**补方案**。
- 协调方在**仓库外副本**（`D:/tmp/p48`，仓库源文件的拷贝，**不入库**）复验过本方案 §三 的参考实现：把 §三 的六个代码块**原样抽出来**落成
  `internal/cliconf/cliconf.go` / `cmd/regtest/config.go` / `cmd/gateway/main.go` / `cmd/gateway/token.go` / `cmd/gateway/import.go`
  ⇒ `go build ./...` **通过**、`go vet ./...` **通过**、`gofmt -l` **无输出**、`go test ./... -count=1` **全绿**
  （含 `cmd/regtest` 的**既有**测试 —— 它们一个字都没改，替换 `config.go` 之后照样绿）。
  ⚠️ **复验时发现并已修掉一处缺陷**：§三·3.3 的两段代码块之间**少了一个空行** ⇒ 拼起来之后 `gofmt -l` 会列出 `cmd/gateway/main.go`
  ⇒ **已在方案里补上那个空行**（实施者把两段拼进同一个文件时不会踩到）。
  ⚠️ 复验副本 `D:/tmp/p48` **用完即删**，绝不提交。
- **卡片同步**：`docs/orchestration/tasks/P4-8.md` 的「执行细则」内联本方案全文；`plan:` 字段回填 `docs/superpowers/plans/2026-12-03-p4-8-gateway-cmd-token-admin.md`。
- **卡片「坑」的订正（L6）**：原「坑」写「现有 `cmd/regtest/` 是**注册**用的测试 CLI，**不要动它**」——这句话**没有写清允许的方向**，执行者会照字面理解成「一个文件都不许碰」⇒ 而「走已有的配置文件入口」又要求那份实现能被 `cmd/gateway` 用到 ⇒ **两条互相打架**。**本轮把允许的方向写进卡片**：允许把实现**搬进 `internal/cliconf`** + `cmd/regtest/config.go` 留薄封装（`config_test.go` 一个字不改）；**不许**改它的 flag / 动作 / 输出。

### 第二轮（2026-12-03 16:1x）：Task 1 评审交回 ⇒ **订正方案 §3.1 自身的矛盾**

- Task 1 的评审结论：**Approved**（零 Critical、零 Important，7 条全是 Minor）。
- ⚠️ **本轮抓到的是方案自身的缺陷，不是实现的缺陷**：
  §3.1 的**参考代码**里，`ConfigFileArgs` 的注释带了一份「格式规则」；
  而 §3.2 的**说明文字**要求把原 `cmd/regtest/config.go` 顶部那段说明注释**搬进 `internal/cliconf/cliconf.go`**。
  两者**打架** ⇒ 实现者照 §3.2 做了（把那段搬成包文档），于是**格式规则在同一个文件里写了两遍**
  （包文档一处、`ConfigFileArgs` 注释一处）—— 正是本 Task 要消灭的「规则漂移」在**注释层面**的翻版。
- **订正方式（先订正方案，再修代码）**：把 §3.1 的参考代码改成
  ① **包文档 = 格式规则的唯一真源**（原 `cmd/regtest` 那段说明整段搬过来，放在这里）；
  ② `ConfigFileArgs` 的注释**不再重复规则**，只留一句「规则见包文档」+「本函数只返回文件里的参数、不负责合并」。
- 顺带订正了评审者指出的**两处误导性文案**（同在 §3.1 的参考代码里）：
  - 「命令行覆盖配置文件」这条**不由 `ConfigFileArgs` 实现**（合并顺序由调用方保证）⇒ 文案改成
    「**这条由调用方保证**：文件读出来的参数必须排在命令行参数**前面**」，并点名 `cmd/regtest` 的做法
    `parseArgs = append(fileArgs, rest...)`。⚠️ **Task 2 照抄 §3.3 时必须保持这个顺序**
    （§3.3 的参考代码已经是 `parseArgs = append(fileArgs, rest...)` ⇒ 顺序正确，已核）。
  - 「格式：**一行一个开关**，**和命令行一模一样**」不准确：flag 包还支持 `-开关 值`（空格分隔），
    而本解析器**只认 `-开关=值`** ⇒ 文案改成「与命令行**用同一个开关名**」并加一条
    「**只认 `-开关=值` 这一种写法**」的说明（写错时的报错完全不指向真正原因，值得点破）。
- ⚠️ **本轮订正只动注释，代码语义一个字没改** ⇒ **不要求变异自证**（注释改动上做变异是**假红**，
  违反 loop-prompt 硬约束 #13）。
- **复验**：改后的 §3.1 参考代码在**仓库外副本**上重新落盘 ⇒ `gofmt -l` **无输出**、
  `go build ./...` **通过**、`go vet` **通过**、`go test ./internal/cliconf/ ./cmd/regtest/ -count=1` **全绿**。

### 第三轮（2026-12-03 16:3x）：**派发 Task 2 之前**抓到方案 §3.3 与 §八 的矛盾 ⇒ 订正

- ⚠️ **Task 2 照抄 §3.3 会编译不过** —— §3.3 的 `run()` 里**已经**派发
  `runToken` / `runImport`，而那两个函数是 **Task 3 / Task 4** 才新建的文件
  ⇒ Task 2 单独交付时 `go build` 直接失败（`undefined: runToken`）。
- 而 §八 的 **Task 3** 明明写着「Modify: `cmd/gateway/main.go`（**只许加 `runToken` 的分发**）」、
  **Task 4** 写着新建 `import.go` ⇒ **§八 的任务划分本来就是「分三次落地」的设计，
  只是 §3.3 的参考代码没跟上**（它写成了最终形态）。
- **订正**：把 §3.3 的 `run()` 改成**只留 `serve` 分支**，并写清 Task 3 / Task 4 各自加哪一行；
  §3.3 开头加一条「本块分三次落地」的说明；§八 的 Task 2 / 3 / 4 的 Steps 与 Files 同步写明增量补丁；
  §五 的 **T48.7** 澄清「三个子命令名字用 `parseCommand` 认」（`run()` 的分发是 Task 3 / Task 4 的事）。
- ⚠️ **这条不改语义**（`parseCommand` 本来就认三个名字），只是把「落地顺序」写对。
- **复验**：改后的 §3.3 两段 + §3.4 + §3.5 在**仓库外副本**上拼成三个文件落盘
  ⇒ `gofmt -l` **无输出**、`go build ./...` **通过**、`go vet` **通过**。

### 第四轮（2026-12-03 17:0x）：Task 1 的 scoped re-review 指出 §3.6 的模板文案同类问题 ⇒ 订正

- Task 1 修复轮 1 的 **scoped re-review 结论：Approved**（四条 finding 全部 ADDRESSED、无新破坏）。
  其中确认：`internal/cliconf/cliconf.go` 与订正后的 §3.1 **逐字一致**、**去注释后与旧版逐字相同**
  ⇒ 确认**代码语义一个字没变**。
- ⚠️ **re-review 的 out-of-scope 观察指出**：**§3.6 的 `config/gateway.example.conf` 模板里也写着
  「格式:一行一个开关,**和命令行完全一样**」** —— 与 §3.1 已订正的措辞**同类**
  ⇒ Task 2 照抄会把误导措辞带进新文件。
- **订正**：§3.6 的模板改成「写成 `-开关=值`（与命令行用同一个开关名）」，
  并补一条「⚠️ **只认 `-开关=值`**」（空格分隔会被当成一个整体的开关名，报错不指向真正原因），
  外加把「命令行覆盖」写成「文件参数排在前面,命令行参数排在后面」。
- ⚠️ **同一措辞在 `config/regtest.example.conf:5` 也有**，但该文件在本卡的 §3.7 **不许改清单**里
  ⇒ **本卡不动**，记为 `docs/orchestration/deferred-minors.md` 的 **M547**，留给整分支评审。

### 第五轮（2026-12-03 17:4x）：Task 2 交回 ⇒ 订正方案的四处

Task 2 的实现者交回了 `cmd/gateway` 的 `serve` 装配。协调方独立验收（不信报告，信命令）：
改动范围 = **恰好 3 个交付文件 + 1 个报告**；`internal/`、`cmd/regtest/`、`go.mod`、`config/README.md` **一个都没动**；
`main.go` 与 `config/gateway.example.conf` 与 §3.3 / §3.6 **逐字一致**；索引版 gofmt 两个 Go 文件**全空**；
`go build ./... && go vet ./... && go test ./... -count=1` **全绿**（27 个包，`cmd/gateway` 18 个用例全过）。

⚠️ **本轮抓到的是方案/任务书的四处缺陷**：

1. **§6.1 的 P48-M3 是**假红**（编译失败）** —— 实现者实测发现：把 `return "file:" + path + query, nil`
   直接改成 `return "file:" + path, nil` ⇒ `query` 变成 **「declared and not used」** ⇒ **编译失败**，
   与 §6.2 的硬约束「不能是编译失败」**直接冲突**。
   ⚠️ **协调方独立复现确认**（仓库外副本，锚点命中 1）：`cmd\gateway\main.go:332:8: declared and not used: query`
   ⇒ **确属方案的错**。
   **订正**：P48-M3 的锚点改成**可编译的等价写法**（`_ = query` + 丢掉 `+ query`），
   并在表里写明「只删 `+ query` 会编译失败 ⇒ 那是假红」。
   ⚠️ 实现者用的正是这个可编译写法，**实测红在 `TestDsnWithPathKeepsQuery`、无编译失败、无 panic**；
   **协调方已独立复现**（rc=1、锚点命中 1、纯断言失败）⇒ **变异证据成立**。
2. **Task 2 的 Step 5 让 `gofmt` 查 `config/gateway.example.conf`** —— 那**不是 Go 文件**，
   `gofmt` 报 `illegal character '#'` ⇒ 这一格**不成立**。**订正**：改成查「UTF-8 + 无行尾空格」。
3. **`config/README.md` 的模板文件表没登记 `gateway.example.conf`** —— 该文件在 §3.7 的**不许改清单**里
   ⇒ 实现者**照清单没动它**（不是它越界）。**订正**：§3.7 改成「**只许在模板文件表里加一行**」，
   §八 的 Task 2 Files 也加上这个文件。
4. **「文件参数在前 ⇒ 命令行覆盖文件」这条硬约束没有用例钉它** —— brief §六 把它列成了硬约束，
   但 §五 的用例表里**没有对应的一格**（实现者也提了这条顾虑）。
   ⚠️ 顺序写反 ⇒ **覆盖方向反过来**（文件里写的会盖掉命令行）⇒ 是个**运维级的静默错误**。
   **订正**：§5.3 补 **T48.29**（编号沿用全局连续号，所以落在本表最后）。

### 第六轮（2026-12-03 16:1x）：Task 2 评审交回（Needs fixes）⇒ **方案的两处自相矛盾才是根因**

- Task 2 的评审结论：**Needs fixes** —— 零 Critical、**两条 Important**：
  ① `cmd/gateway/main_test.go` **缺 T48.29**（覆盖方向那条用例）；
  ② `config/README.md` 的模板文件表**没登记 `gateway.example.conf`**。
- ⚠️ **本轮抓到的是方案自身的矛盾，不是实现的错**（与第二/三轮同类）——
  **第五轮**把 T48.29 补进了 §5.3 的用例表、把 `config/README.md` 放进了 §八 的 Task 2 **Files**，
  **但没同步 §八 的 Steps**：
  - §八 Task 2 的 **Step 2 写的是「T48.7~T48.17」** ⇒ **没提 T48.29**
    ⇒ 实现者照字面交付 ⇒ 评审者判「缺 T48.29」⇒ **正是这条漏写的直接后果**。
  - §八 Task 2 的 **Step 7 的 pathspec 没列 `config/README.md`**
    ⇒ 即便实现了者改了那个文件，**提交也会漏掉它** ⇒ **同样漏登记的直接后果**。
- **订正**：
  - Step 2 改成「T48.7~T48.17 **、T48.29**（覆盖方向那条，见 §5.3 表尾）」；
  - Step 5 补一条「`config/README.md` 是 markdown ⇒ 也只查 UTF-8 + 无行尾空格」；
  - Step 7 的 `git add --` 与 `git commit --` **两处** pathspec **都补上 `config/README.md`**。
- ⚠️ **本轮只改方案文字，不改任何实现** ⇒ 修复轮 1 **只补测试与一行文档登记** ⇒
  **不要求变异自证**（在测试/文档上做变异是**假红**，违反 loop-prompt 硬约束 #13）。

### 第七轮（2026-12-03 16:2x）：Task 2 修复轮 1 交回 ⇒ **§6.1 补 P48-M13**

- Task 2 修复轮 1 交回：代码 `d027250`（`cmd/gateway/main_test.go` + `config/README.md`，**恰好 2 个文件**）
  + 报告 `592eff3`。
- **协调方独立验收（不信报告，信命令）**：
  ① 代码提交的范围 = **恰好 2 个文件**（`git show --stat d027250`），无越界文件；
  ② `config/README.md` 的 diff = **1 行新增、0 行删除**（表格里紧跟 `regtest.example.conf` 之后）；
  ③ 索引版 gofmt `git show :cmd/gateway/main_test.go | gofmt -d` **无输出**；
  ④ `go build ./... && go vet ./... && go test ./... -count=1` **全绿**；
  ⑤ 新用例 `TestCommandLineOverridesConfigFile` 存在且通过。
- ⚠️ **本轮补了一条变异** —— **§6.1 原先的十二条里没有一条动的是「参数顺序」** ⇒
  「文件参数在前 ⇒ 命令行覆盖文件」这条硬约束**从头到尾没有用例、也没有变异钉它**
  ⇒ 这正是 T48.29 漏掉、评审判 Important 的**同一个根**（只是这回露在用例层）。
  ⇒ **补 P48-M13**（锚点：`parseArgs = append(fileArgs, rest...)` ⇒ `append(rest, fileArgs...)`）。
- ⚠️ **协调方已独立复现 P48-M13**（仓库外副本 `D:/tmp/p48m13`，用完即删）：
  **锚点命中 1**、**rc=1**、**纯断言失败**（红在 `TestCommandLineOverridesConfigFile`，
  报「文件与命令行都给 -addr 时生效的 = "127.0.0.1:1111",想要命令行的 "127.0.0.1:2222"」）、
  **无编译失败、无 panic**；**还原后** `go test ./cmd/gateway/ -count=1` **全绿** ⇒ **真红**。

### 第八轮（2026-12-03 16:3x）：**派发 Task 3 之前**核 §6.1 的锚点 ⇒ 抓出两类硬伤

⚠️ **本轮是自己核出来的，不是评审提的** —— 派发 Task 3 之前，协调方把 §6.1 的**每一条锚点**
拿到参考实现（§3.3 / §3.4 / §3.5 的代码块）里去 **grep 命中次数**，结果抓出两类硬伤：

1. **表格行被 `||` 破坏** —— P48-M6 那行的锚点含 `if o.rate > 0 || o.globalRate > 0 {`，
   里面的 `|` **没转义** ⇒ 这一行在 markdown 里**变成 6 列**（其余行都是 4 列）⇒
   **「锚点」列被截成 `if o.rate > 0`、多出来的那一列变成了「期望红在」**（读到的用例编号是错的）。
2. **四条锚点是描述性缩写（含 `…`），照抄去 grep 命中 0** ——
   P48-M4（`fs.BoolVar(&o.requireToken, "require-token", true, …)`）、
   P48-M8（`fmt.Fprintf(stdout, "%s\t%s\t…", t.ID, t.Name, …)`）、
   P48-M9（替换目标写成 `fmt.Fprintf(stderr, …)`）、
   P48-M12（`if !o.requireToken { … 报错 }`）。
   ⚠️ §6.2 的硬约束是「脚本必须**打印锚点命中次数**，≠ 1 立即中止」——
   而照这些缩写去 grep，**命中数是 0 ⇒ 脚本当场中止** ⇒ 等于这条变异**没做**。
   （实现者若把搜索放宽，锚点命中数又会 > 1 ⇒ 又一次误判。）

**订正**（逐条改成**字面且唯一**的字符串，替换写法也写全）：

- P48-M4 ⇒ 锚点 `fs.BoolVar(&o.requireToken, "require-token", true,`（只改 `true` 一个字）；
- P48-M6 ⇒ 表格里把 `||` 转义成 `\|\|`；
- P48-M8 ⇒ 锚点改成**那两行**（`fmt.Fprintf(stdout, "%s\t%s\t%s\t%s\n",` + 参数行），
  并写明「**只换第一行会编译失败**（`too many arguments`）⇒ **假红**，必须两行一起换」；
- P48-M9 ⇒ 替换目标写成 `fmt.Fprintf(stderr, "secret: %s\n", secret)`；
- P48-M10 ⇒ 给出可 grep 的字面起点 `imp := pool.NewImporter(store, alloc, pool.ImportOptions{})`；
- P48-M12 ⇒ 锚点改成 `if !o.requireToken {`（并写明要连着删掉的三行）。

**§6.2 另补两条硬约束**：① 锚点必须**逐字取自参考实现且在那个文件里唯一**，表里**不许**出现 `…` 缩写；
② 表格里的 `|` **必须转义**（否则锚点列与「期望红在」列串位）。

⚠️ **本轮只改方案文字，不改任何实现** ⇒ **不要求变异自证**（在表格上做变异是**假红**，违反硬约束 #13）。

### 第九轮（2026-12-03 16:4x）：**第八轮自己抓出来的 M8 修法仍然编译不过** ⇒ 再修

⚠️ **第八轮把 P48-M8 的锚点从「缩写」改成「字面」时，改法本身是错的** ——
第八轮写的是「**两行一起换**」（`Fprintf` 那两行 ⇒ `fmt.Fprintf(stdout, "%+v\n", t)`）。
协调方在**仓库外副本**（`D:/tmp/p48t3m2`，用完即删）上实测：

- **两行一起换 ⇒ `go build` 失败**：`cmd\gateway\token.go:72:3: declared and not used: state`
  —— 因为 `state := "有效"` 那几行**还在**，而 `state` **只有那个 `Fprintf` 在用** ⇒ 替换掉就没人用了。
- **只换第一行 ⇒ 也失败**：`cmd\gateway\token.go:77:63: syntax error: unexpected ), expected := or = or comma`
  ⇒ 证实第八轮写的那句警告是真的。

⇒ **两个坑都会踩到**，而 §6.2 的硬约束明写「**不能是编译失败** ⇒ 那是**假红**」。
⇒ **第九轮把 M8 改成「整块替换」**：把 `state := "有效"` / `if t.Revoked() {` / `state = …` / `}` /
`Fprintf` 那两行**整块**换成 `fmt.Fprintf(stdout, "%+v\n", t)`。

**顺带**给 M7 与 M10 各补一句「**别把变量留成未使用**」——
它们都是「重写式」变异，改完极易留下 `svc` / `imp` 没人用 ⇒ **编译失败** ⇒ 又一次假红。

⚠️ **本轮只改方案文字，不改任何实现** ⇒ **不要求变异自证**。

### 第十轮（2026-12-03 16:5x）：Task 3 交回 ⇒ 三处订正（**实现者提的顾虑 ⇒ 是方案的错**）

- Task 3 交回：代码 `a36eb2d`（**恰好 3 个文件**：`cmd/gateway/token.go` 新建 / `token_test.go` 新建 /
  `main.go` **只加两行** `case cmdToken:`）+ 报告 `abfa786`。
  **协调方独立验收**：`token.go` 与 §3.4 **逐字一致**；索引版 gofmt 三个文件**全空**；
  `go build + go vet + go test ./... -count=1` **全绿**；`cmd/gateway` **22 个 PASS、0 FAIL**；
  **P48-M8 / M48-M9 由协调方在另起的仓库外副本上独立复现**：锚点命中 1、rc=1、**纯断言失败**
  （M8 红在 `TestTokenListShowsColumnsWithoutCredentials`；M9 红在 4 条，含 T48.18）、
  **无编译失败、无 panic**；**还原后全绿** ⇒ **真红**。
- ⚠️ **实现者提的三条顾虑里有两条是方案的错** ⇒ **第十轮订正**：
  1. **P48-M9 在编译层面做不到** —— 参考实现里 `tokenCreate` **没有 `stderr` 形参** ⇒
     「只把 `stdout` 换成 `stderr`」**编译不过**（⇒ 假红）。实现者的做法是：变异时**额外**给 `tokenCreate`
     加 `stderr io.Writer` 形参、并从 `runToken` 把 `stderr` 传下来，**锚点那一行**格式串与参数一个字没动。
     ⇒ **订正**：M9 的行里写明这一点。
  2. **P48-M7「绕过得对」是黑盒不可区分的** —— 自己算同样的哈希、用同样的库 ⇒ 行为与 `Service.Create`
     **完全一样** ⇒ 用例不会红 ⇒ 假红。实现者取的是**「绕过得有缺陷」**那一种（明文直接进 `SecretHash`）
     ⇒ 被存储层的 `isSecretHash` 守卫挡下 ⇒ T48.18 真红。
     ⇒ **订正**：M7 的行里写明「**要取有缺陷的那一种**」，并写清为什么。
  3. **`token list` 的顺序** —— 存储层是 `ORDER BY created_at, id` ⇒ 同一秒内建的两个令牌**顺序不保证**
     ⇒ 实现者的 T48.20 **按 ID 回查**库里那条记录再逐列比对（**不按顺序断言**）—— 这是对的写法。
     ⇒ **订正**：T48.20 补一句「**不要断言行的顺序**」。
- **另订正 §八 Task 4**：Task 3 之后，`main.go` 里 `run()` **上方那段注释**（写着「Task 2 只装 `serve` 分支」）
  **字面上已过时** ⇒ **允许 Task 4 把它改成描述最终形态**（只许动那段注释，代码只许加 `case cmdImport:` 两行）。

⚠️ **本轮只改方案文字，不改任何实现** ⇒ **不要求变异自证**。

### 第十一轮（2026-12-03 17:1x）：Task 4 交回 ⇒ **P48-M10 那行的写法会编译失败** ⇒ 订正

- Task 4 交回：代码 `8c9abc5c`（**恰好 3 个文件**：`cmd/gateway/import.go` 新建 / `import_test.go` 新建 /
  `main.go` **只加两行** `case cmdImport:` **加上**把 `run()` 上方那段过时注释改成最终形态）+ 报告 `b48d427`。
  **协调方独立验收**：`import.go` 与 §3.5 **逐字一致**；索引版 gofmt 三个文件**全空**；
  `go build + go vet + go test ./... -count=1` **全绿**（26 个包）；`cmd/gateway` **28 个 PASS、0 FAIL**。
- ⚠️ **协调方独立复现 P48-M10 时先踩了坑** —— 按 §6.1 那一行的字面写法
  （「把 `imp := …` 那行**一起删掉**」）**改出来的代码编译不过**：
  `cmd/gateway/import.go:33:6: declared and not used: alloc`
  ⇒ **`alloc` 只被 `imp := pool.NewImporter(store, alloc, …)` 那一行用到** ⇒ 删了它就变成未使用
  ⇒ **编译失败 ⇒ 假红**（违反硬约束 #13）。
  ⇒ **这一行只说了「删 `imp`」，漏说了「`alloc` 也要处理」** ⇒ **是方案的错，不是实现的错**
  （实现者自己把整段导入路径重写了 ⇒ 顺带把 `alloc` 用上了 ⇒ 才没踩到）。
- ⇒ **第十一轮订正 §6.1 的 P48-M10 行**：把**协调方实测通过**的做法写进去 ——
  **包一层空壳 `WithTx`**（`noTxStore` ⇒ `WithTx` 直接 `fn(s.Store)` ⇒ 导入器照旧跑，但整批不再是事务），
  并把「逐条自己写」那条路上的两个坑（`alloc` 未使用 / 报错文案必须复刻）**写全**。
- **协调方实测结果**（仓库外副本 `D:/tmp/p48t4v`，用完即删，**没用 `git checkout --`**）：
  锚点命中 **1 / 1**；变异后 `go build ./... && go vet ./...` **rc=0**；`go test ./cmd/gateway/ -count=1` **rc=1**；
  **只红 `TestImportRollsBackWholeBatchOnDuplicateEmail`（T48.28）一条**；**全仓只红 `cmd/gateway`**；
  **无编译失败、无 panic** ⇒ **真红**。

⚠️ **本轮只改方案文字，不改任何实现** ⇒ **不要求变异自证**。

### 第十二轮（2026-12-03 17:3x）：Task 4 评审 Approved ⇒ **第十一轮那段话本身还有两个缺陷** ⇒ 再订正

- Task 4 评审交回：评审者 `ae24b4cd7ee141e00` ⇒ **spec ✅ / quality Approved**
  （**零 Critical、零 Important**、7 条 Minor）。评审者**自己核了订正后的 P48-M10**：
  查 `internal/pool/store.go` 确认 `Store` 接口确有 `WithTx(ctx, fn func(Store) error) error` 与 `Close() error`
  ⇒ 方案里写的 `noTxStore` **与接口逐字同形**、`defer store.Close()` 仍成立 ⇒ **无编译失败**；
  又核了「另一条路」的两个坑**属实**（`alloc` 只在 `import.go:48` 被读一次；删掉分配器块确实会让 T48.26 连带红）。
- ⚠️ **评审者的 Minor 7 指出：第十一轮我写的那段话本身有两个缺陷** ⇒ **第十二轮再订正**：
  1. **变量名写错了** —— 第十一轮写的是「把 `openPoolStore` 的返回值套上去（`var store pool.Store = noTxStore{st}`）」，
     但 **`import.go` 里的变量名本来就叫 `store`**（`store, err := openPoolStore(...)`）⇒ 照抄 `noTxStore{st}`
     **编译不过**（`st` 未定义）⇒ **已订正**：明确要求**先把返回值改名成 `st`**，再写 `var store pool.Store = noTxStore{st}`。
  2. **锚点没说清** —— 推荐路线**根本不动** `imp := …` 那行 ⇒ 照第十一轮的字面「改 `imp` 那行」会**命中 0**
     （看着像锚点失效）⇒ **已订正**：写明这条路线真正的锚点是 `store, err := openPoolStore(cmd.opts.accountsDB)`，
     且 **`imp := …` 那行一个字都不许动** ⇒ 变异前后两个锚点都命中 1。
- ⚠️ **协调方第十一轮的实测脚本正是先改名成 `st` 才做的**（所以实测通过、评审者照字面抄却编译不过）
  ⇒ 这条缺陷**只存在于方案文字** ⇒ **改方案即可，不动实现**。

⚠️ **本轮只改方案文字，不改任何实现** ⇒ **不要求变异自证**。
