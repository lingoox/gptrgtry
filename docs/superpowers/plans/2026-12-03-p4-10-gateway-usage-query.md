# P4-10 网关的用量查询命令 · 技术方案

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 运维能用一条命令查某个对外访问令牌的历史用量（请求数、成功数、失败数、出的图张数）—— **吊销掉的令牌也查得到它的历史**。

**Architecture:** 新增 `cmd/gateway/usage.go` —— 一个**只读**子命令 `gateway usage -apikey <明文 apikey>`：开**用量库 + 令牌库**两个库 → 造 `gateway.UsageQuerier` → `SummaryBySecret` 查汇总 → stdout 上打**四个统计数字**。**内部包一个字节都不改**（`UsageQuerier` 已把「先哈希再解析」「吊销的令牌也查得到」做对了）。

**Tech Stack:** Go 1.25；`internal/gateway`（`UsageQuerier`，P4-6 已交付）；`internal/usage`（`Store` / `Summary`，P4-6 已交付）；`internal/token`（`HashSecret` / `ErrNotFound`）；`internal/cliconf`（`${NAME}` 展开，P0-5 已交付）；`cmd/gateway`（P4-8 / P4-9 已交付）；驱动 `modernc.org/sqlite`（纯 Go，无 cgo）。

---

## Global Constraints

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里不出现真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值（如 `placeholder-access-token`）。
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
- ⚠️ **不许 `git checkout --` / `git restore` 还原文件** —— 要还原就**重新拷一份干净的**。

---

## 一、背景与范围

### 1.1 现在的问题

P4-6（用量）交付了 `internal/gateway.UsageQuerier`（按 apikey 查用量），但**至今零调用点** —— 它是一个只有定义、没有出口的库：

```go
// internal/gateway/usage.go
type UsageQuerier struct {
	store  usage.Store
	tokens token.Store
}

func NewUsageQuerier(store usage.Store, tokens token.Store) (*UsageQuerier, error)
func (q *UsageQuerier) SummaryBySubject(ctx context.Context, subject string) (usage.Summary, error)
func (q *UsageQuerier) SummaryBySecret(ctx context.Context, secret string) (usage.Summary, error)
```

⇒ 运维**查不到**任何一条令牌的用量：库里明明记着（`serve` 的每一次生图都落一条 `usage.Event`），但没有命令能把它读出来。

### 1.2 本卡要做什么

一个**只读**的子命令：

```
gateway [-config path] usage -apikey <明文 apikey>
```

- stdout 上打**四个统计数字**：`requests` / `successes` / `failures` / `images`。
- **吊销掉的令牌也查得到**它的历史（这是本卡结果定义里明写的那一条）。
- 查不到令牌 ⇒ 报错，**固定文案**，**不回显** secret / 哈希 / 邮箱。
- 令牌存在但**一条用量都没有** ⇒ 四个数字全 **0**，**不是错误**。

### 1.3 本卡**不**做什么（明确排除）

- ❌ **不开远程 HTTP 端点** —— 远程管理面归 **P5-4** 拍板（本卡只做**本地命令**）。
- ❌ **不改任何内部包** —— `internal/gateway` / `internal/usage` / `internal/token` 一个字节都不许动。
- ❌ **不编金额** —— 本仓拿不到单价，消耗额就是**张数**。
- ❌ **不按 IP 主体查** —— 网关默认要求令牌，IP 口径（`ip:<地址>`）只在 `-require-token=false` 时才有。
- ❌ **不按令牌 id 查** —— 见 **L2** 的理由。
- ❌ **不做时间区间** —— `usage.Store.Summary` 没有区间口径（`Events` 是明细，量纲不同）。
- ❌ **不列「所有有用量的主体」** —— `usage.Store` 接口里**没有** `ListSubjects`。
- ❌ **不在 `config/gateway.example.conf` 里登记新开关** —— 那是 **P4-11** 的活（先跟协调方说）。

---

## 二、决策

### L1 · **必须走 `gateway.UsageQuerier`** —— 不许自己查 `usage.Store` / `token.Store`

`UsageQuerier` 已经把两件容易做错的事做对了：**先哈希再解析**、**吊销的令牌也查得到**（它内部用 `token.Store.GetByHash`，**不判吊销**；而 `token.Service.Resolve` 对吊销的令牌返回 `ErrRevoked` ⇒ 吊销后就查不到历史了 —— 而运维恰恰要查一个**已吊销**令牌的历史用量）。

自己重写一遍 ⇒ 这两条随时会漂。

### L2 · **查询键只有「明文 apikey」一个**

- 库里只有**哈希**（`token.Token.SecretHash`），明文只在 `token create` 的 stdout 上出现一次 ⇒ **先哈希再解析**（`UsageQuerier.SummaryBySecret` 已经这么做了）。
- ❌ **不做「按令牌 id 查」**（`-id`）：`token.Store` 的接口是 `Create` / `GetByHash` / `List` / `Revoke` —— **没有按 id 取令牌的接口** ⇒ 要校验 id 存在就只能 `List()` 全表扫 ⇒ 那是**自己查 token.Store**，违反 **L1**；而不校验的话，写错 id 会**静默返回全零** ⇒ 误导运维。**两条路都不划算 ⇒ 不做**（真需要就另开一卡）。

### L3 · **吊销的令牌也查得到**（本卡结果定义的核心）

由 `SummaryBySecret` 保证（`GetByHash` 不判吊销）。**不许**改用 `token.Service.Resolve`。

### L4 · **输出里只有四个统计数字** —— 哈希与 secret **一个字节都不许出现**

```
requests: 12
successes: 10
failures: 2
images: 30
```

- 连**令牌 id / 名字都不打** —— `SummaryBySecret` 不返回令牌对象（要拿到 id 就得自己再查一次 `token.Store` ⇒ 又违反 **L1**）。
- 卡片「坑」写死的是「**只打统计数字**」⇒ 就打数字。

### L5 · **错误文本固定** —— 不回显 secret / 哈希 / 邮箱

- 查不到令牌 ⇒ `查不到这个令牌`（固定文案）。
- ⚠️ **不许**写成 `查不到这个令牌 %s`（把 secret 拼进错误文本）。

### L6 · **只开两个库** —— 用量库 + 令牌库

账号库（`accounts.db`）跟这个命令没关系 ⇒ **不许开**（开了就多一个写锁竞争面）。

### L7 · 「**一条用量都没有**」是**零值**，不是错误

`usage.Store.Summary` 的契约：**没有任何记录时返回零值，不返回 `ErrNotFound`** —— 「还没用过」是合法答案。

### L8 · **消耗额是张数，不是钱**

`usage.Summary.Images` 是**成功交付的图片张数**（一个 `n=3` 的请求消耗 3）。本仓拿不到单价 ⇒ **不许编金额**。

### L9 · `usage` 子命令**没有二级动作**（不像 `token`）

`token` 有 `create` / `list` / `revoke`，因为它管三件事；`usage` 只做一件事 ⇒ **不摘二级动作**，`parseCommand` 里**不加**那一段。

### L10 · **secret 别直接敲在命令行上** —— 推荐配置文件里的 `${NAME}`

`-apikey=<secret>` 会出现在 `ps` 里。`internal/cliconf` 已经支持配置文件里的 `${NAME}` 展开 ⇒

```
# gateway.conf
-apikey=${GATEWAY_TOKEN}
```

⇒ `gateway -config gateway.conf usage` 就能用，**磁盘上不留明文**。⇒ `-apikey` 的开关说明里**必须**写清这一点（同 P4-11 对 `-proxy-token` 的处置口径）。

### L11 · 退出码：**成功 0 · 运行期错误 1**；本命令**不新增**退出码

`exitCode` 的既有语义（**逐条对着 `cmd/gateway/main.go` 的 `exitCode` 函数核过**）：

- **`2`** = **用法错**：没给子命令、`token` 没给二级动作、`-h`（`flag.ErrHelp`）——
  这三条分别走 `errUsage` 与 `flag.ErrHelp` 分支；
- **`1`** = **其它一切错误** —— 包括**未知子命令**、**未知开关**（flag 包的兜底分支）、
  **没给 `-apikey`**、令牌不存在、查不到用量；
- **`0`** = 成功。

⚠️ **「没给 `-apikey`」属于运行期错误 ⇒ 退出码 1** —— §3.1 逐字写的是
`errors.New("usage 需要 -apikey")`（**不包 `errUsage`**）⇒ 与同门的 `token create` 缺 `-name`（也是 1）**同款**。

⚠️ **「未知子命令」是 1，不是 2** —— `cmd/gateway/main.go` 的 `parseCommand` 里那句
`fmt.Errorf("未知子命令 %q(可用:%s / %s / %s / %s)", ...)` **不包 `errUsage`**
⇒ 走 `exitCode` 的兜底分支 ⇒ **1**。
（同理，**未知开关**由 flag 包自己报错，也不是 `errUsage` ⇒ 也是 **1**。）
⚠️ 本条是**第九轮订正**加的 —— 第八轮那版把「未知子命令」写进了「= 2」那一档，与代码不符。

---

## 三、参考实现

### 3.1 `cmd/gateway/usage.go`（新建）

```go
// cmd/gateway/usage.go —— 用量查询命令。
//
// ⚠️ **只读** —— 这个命令不碰账号池、不碰上游,只查「用量库」与「令牌库」两个库。
//
// ⚠️ **必须走 gateway.UsageQuerier**(L1)—— 不许自己查 usage.Store / token.Store:
// UsageQuerier 已经把「先哈希再解析」「吊销的令牌也查得到」这两件事做对了。
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"gptrgtry/internal/gateway"
	"gptrgtry/internal/token"
)

// runUsage 跑用量查询。
//
// ⚠️ **查询键只有明文 apikey 一个**(L2)—— 库里只有哈希,先哈希再解析。
func runUsage(ctx context.Context, cmd *command, stdout io.Writer) error {
	secret := strings.TrimSpace(cmd.opts.apiKey)
	if secret == "" {
		return errors.New("usage 需要 -apikey")
	}

	// ⚠️ **只开两个库** —— 用量库 + 令牌库;账号库跟这个命令没关系(L6)。
	usageStore, err := openUsageStore(cmd.opts.usageDB)
	if err != nil {
		return err
	}
	defer usageStore.Close()

	tokenStore, err := openTokenStore(cmd.opts.tokensDB)
	if err != nil {
		return err
	}
	defer tokenStore.Close()

	q, err := gateway.NewUsageQuerier(usageStore, tokenStore)
	if err != nil {
		return err
	}

	sum, err := q.SummaryBySecret(ctx, secret)
	if err != nil {
		// ⚠️ **固定文案** —— 不回显 secret、不回显哈希、不回显邮箱(L5)。
		if errors.Is(err, token.ErrNotFound) {
			return errors.New("查不到这个令牌")
		}
		return err
	}

	// ⚠️ **只打统计数字** —— 哈希与 secret 一个字节都不许出现(L4)。
	// ⚠️ **消耗额是张数不是钱** —— 本仓拿不到单价,不许编金额(L8)。
	fmt.Fprintf(stdout, "requests: %d\n", sum.Requests)
	fmt.Fprintf(stdout, "successes: %d\n", sum.Successes)
	fmt.Fprintf(stdout, "failures: %d\n", sum.Failures)
	fmt.Fprintf(stdout, "images: %d\n", sum.Images)
	return nil
}
```

⚠️ **不许 import `internal/usage`** —— `sum` 的类型是推断出来的，用不到那个包（import 了就是「导入未使用」的编译错误）。

### 3.2 `cmd/gateway/main.go` 的改动（**五处**，逐字照抄）

**① 子命令名常量**（`const` 块）：

```go
// 子命令名。
const (
	cmdServe  = "serve"
	cmdToken  = "token"
	cmdImport = "import"
	cmdUsage  = "usage"
)
```

**② `options` 结构体**（`// ---- token ----` 那一组后面加一个字段）：

```go
	// ---- token ----
	tokenName string
	tokenID   string

	// apiKey 是对外访问令牌的**明文** apikey(usage 子命令用)。
	//
	// ⚠️ **只在这里出现一次** —— 用完就丢,不许落日志、不许落配置文件。
	apiKey string
```

**③ `registerFlags`**（紧挨 `-name` / `-id` 那两行）：

```go
	fs.StringVar(&o.apiKey, "apikey", "",
		"对外访问令牌的明文 apikey(usage 子命令用);建议写 -apikey=${NAME} 走配置文件,别直接敲在命令行上(ps 看得见)")
```

**④ `parseCommand`**（两处「子命令名单」）：

```go
	if len(rest) == 0 {
		return nil, fmt.Errorf("%w:要给子命令 %s / %s / %s / %s",
			errUsage, cmdServe, cmdToken, cmdImport, cmdUsage)
	}
```

```go
	if cmd.name != cmdServe && cmd.name != cmdToken && cmd.name != cmdImport && cmd.name != cmdUsage {
		return nil, fmt.Errorf("未知子命令 %q(可用:%s / %s / %s / %s)",
			cmd.name, cmdServe, cmdToken, cmdImport, cmdUsage)
	}
```

⚠️ **不许**给 `usage` 加二级动作（**L9**）。

**⑤ `run` 的分发 + `printUsage` + 文件头用法清单**：

```go
	case cmdImport:
		return runImport(ctx, cmd, stdout, stderr)
	case cmdUsage:
		return runUsage(ctx, cmd, stdout)
```

```go
	fmt.Fprintln(w, "  gateway [-config path] usage -apikey <明文 apikey>")
```

```go
//	gateway [-config path] import -file accounts.jsonl
//	gateway [-config path] usage -apikey <明文 apikey>
```

### 3.3 不许改清单

- ❌ **不许**改 `internal/**`（一个字节都不许动）—— 尤其 `internal/gateway/usage.go`（`UsageQuerier`）、`internal/usage/**`、`internal/token/**`。
- ❌ **不许**改 `cmd/gateway/worker.go` / `worker_test.go`（P4-9 的交付，与本卡无关）。
- ❌ **不许**改 `cmd/gateway/token.go` / `token_test.go` / `import.go` / `import_test.go`。
- ❌ **不许**改 `cmd/gateway/main_test.go` —— **本卡的新测试全部放 `cmd/gateway/usage_test.go`**（同一个 package `main` ⇒ 复用 `token_test.go` 里已有的 `fieldOf` 辅助 ⇒ **不许**重抄一份）。
- ❌ **不许**改 `config/gateway.example.conf`（登记新开关是 **P4-11** 的活；⚠️ 若要登记，**先跟协调方说**）。
- ❌ **不许**改 `go.mod` / `go.sum`。

---

## 四、端到端链路

### 4.1 查一个**有效**令牌的用量

1. 运维：`gateway -config gateway.conf usage`（配置里 `-apikey=${GATEWAY_TOKEN}`）⇒ `cliconf` 展开成明文。
2. `parseCommand` 认下 `usage` 子命令 ⇒ `run` ⇒ `runUsage`。
3. `runUsage` 开**用量库**（`usage.db`）与**令牌库**（`tokens.db`）⇒ `gateway.NewUsageQuerier(usageStore, tokenStore)`。
4. `q.SummaryBySecret(ctx, secret)`：
   - `token.HashSecret(secret)` ⇒ 哈希 ⇒ `token.Store.GetByHash` ⇒ 拿到 `tok`（**不判吊销**）⇒ `tok.ID`；
   - `usage.Store.Summary(ctx, tok.ID)` ⇒ 汇总（网关记账时的主体就是**令牌 id** ⇒ 对得上）。
5. stdout 打四个数字。

### 4.2 查一个**已吊销**令牌的用量

第 4 步**一模一样** —— `GetByHash` **不判吊销** ⇒ 照样查得到历史 ⇒ 这正是 `token.Service.Resolve` 做不到的那一条（它对吊销令牌返回 `ErrRevoked`）。

### 4.3 查一个**不存在**的令牌

第 4 步的 `GetByHash` 返回 `token.ErrNotFound` ⇒ `runUsage` 把它换成**固定文案** `查不到这个令牌` ⇒ 退出码 1 ⇒ **secret 不出现在错误文本里**。

### 4.4 令牌存在但**没用过**

`usage.Store.Summary` 返回**零值**（不是错误）⇒ stdout 打四个 0 ⇒ 退出码 0。

---

## 五、用例表

| # | 用例 | 钉住的性质 | 怎么做 | 什么时候红 |
|---|---|---|---|---|
| **T50.1** | 查得到用量 | 四个数字对得上 | 造一个令牌 + 落 3 条用量（2 条成功 `Images=2`/`Images=3`，1 条失败 `Images=0, OK=false`）⇒ 断言 `requests=3` / `successes=2` / `failures=1` / `images=5` | 汇总口径错、主体对不上、库开错 |
| **T50.2** | 吊销的令牌也查得到 | **L3** | 造令牌 + 落用量 ⇒ `svc.Revoke` ⇒ 再查 ⇒ **照样**返回那四个数字（**不是错误**） | 改用 `Resolve` / 自己判了吊销 |
| **T50.3** | 输出里没有 secret、也没有哈希 | **L4** | 造令牌（拿到明文 secret）⇒ 查 ⇒ 断言 stdout **不含** secret、**不含** `token.HashSecret(secret)` | 顺手把 secret / 哈希打出去 |
| **T50.4** | 查不到令牌 | **L5** | 给一个库里没有的 secret ⇒ 断言**报错**、错误文本**不含**那个 secret、且文案是「查不到这个令牌」 | 错误里回显了 secret / 文案不固定 |
| **T50.5** | 没给 `-apikey` | **L2** | 不给 `-apikey` ⇒ 断言**报错**（文案含「需要 -apikey」） | 空 secret 也往下走 |
| **T50.6** | 一条用量都没有 | **L7** | 造令牌、**不落任何用量** ⇒ 断言**不报错**且四个数字全 0 | 把「没记录」当成错误 |
| **T50.7** | 用量库打不开 | 错误路径 | `-usage-db` 指到一个**不存在的目录**下的文件 ⇒ 断言报错（**不是** panic、**不是** 静默 0） | 吞掉了开库错误 |
| **T50.8** | 走**真的**命令行解析 | 开关改名会红 | **过 `parseCommand` + `run`**（照 `token_test.go` 里 `runTokenCmd` 的套路）⇒ 手搓 `options{}` 就绕过了 `registerFlags` ⇒ 开关改名没人红 | 子命令没接进 `run` |
| **T50.9** | 输出恰好四行 | **L4** | 断言 stdout **正好四行**，行首分别是 `requests: ` / `successes: ` / `failures: ` / `images: ` | 多打 / 少打 / 换了别的字段 |
| **T50.10** | 消耗额按**张数**记 | **L8** | 落**一条** `Images=3` 的成功记录 ⇒ 断言 `images=3`（**不是** 1、**不是** 3 个请求） | 把张数打成请求数 |

---

## 六、变异表

### 6.1 变异（每条都要能**红在指定用例上**）

| # | 变异 | 锚点（字面、唯一） | 改法 | 必须红在 |
|---|---|---|---|---|
| **P50-M1** | 拿**明文 secret** 当主体查（跳过哈希解析） | `q.SummaryBySecret(ctx, secret)` | 换成 `q.SummaryBySubject(ctx, secret)` | **T50.1**（查到全零） |
| **P50-M2** | 吊销的令牌也拒（自己判了吊销） | `q, err := gateway.NewUsageQuerier(usageStore, tokenStore)` | 在它**后面**插入：`if tok, e := tokenStore.GetByHash(ctx, token.HashSecret(secret)); e == nil && tok.Revoked() { return errors.New("令牌已被吊销") }` | **T50.2** |
| **P50-M3** | 张数打成了请求数 | `fmt.Fprintf(stdout, "images: %d\n", sum.Images)` | 换成 `sum.Requests` | **T50.10** |
| **P50-M4** | 不校验空 apikey | `if secret == "" {`（连同那三行整块） | 整块删掉 | **T50.5** |
| **P50-M5** | 输出里多打一行 secret | `fmt.Fprintf(stdout, "requests: %d\n", sum.Requests)` | 后面加一行 `fmt.Fprintf(stdout, "secret: %s\n", secret)` | **T50.3**（顺带 T50.9） |
| **P50-M6** | 子命令没接进 `run` | `case cmdUsage:`（连同那两行） | 整块删掉 ⇒ `run` 落到「未知子命令」 | **T50.8** |

### 6.2 硬约束（**与前几卡同款**）

- **锚点必须字面且唯一** —— 锚点命中数 **必须 == 1**，否则**当场中止**。
  ⚠️ **短片段在注释里也会命中** ⇒ 锚点要够长（例如 `q.SummaryBySecret(ctx, secret)` 而不是 `SummaryBySecret`）。
- **变异不许留下未使用变量** —— 否则**编译失败** ⇒ 那是**假红**，不算数（**P48-M10 / P49-M1~M3 的坑**）。
- **变异不许 panic** —— panic 会打死整个测试二进制 ⇒ 那是**假红**。
- 每条变异必须**红在指定的那条用例上**（连带红别的用例**可以**，但主钉用例必须红）。
- **还原要重新拷一份干净的** —— ⚠️ **不许 `git checkout --` / `git restore`**。

### 6.3 故意**不**设的变异

- **去掉 `strings.TrimSpace`** —— 影响极小（只影响带空格的输入），不值得一条变异。
- **把输出改成 JSON** —— 那是**特性**不是缺陷（卡片没要求）。
- **改 `openUsageStore` 的 DSN** —— 那是 P4-8 的地盘，本卡不许碰。

---

## 七、下游义务

- **P4-11（运维手册）** —— 本卡新增了 `gateway usage -apikey` 这条命令 ⇒ **手册要写它**（怎么用、`${NAME}` 怎么配、四个数字各是什么口径）。
  ⚠️ P4-11 的「坑」里有一条「**不许在手册里编造没实现的开关/命令**」⇒ 现在它**实现了** ⇒ 那条约束对**别的**命令仍然有效。
- **P5-4（远程管理面）** —— 远程查询端点归它；本卡只做本地命令。
- **X-4（整枝评审）** —— 本卡产生的 Minor 交给它做合并前 triage。
- ✅ **P4-6 的下游义务已销** —— `UsageQuerier` 终于有调用点了。

---

## 八、Task

### Task 1: `cmd/gateway/usage.go` —— 用量查询命令

**Files:**
- Create: `cmd/gateway/usage.go`（**逐字照抄 §3.1**）
- Create: `cmd/gateway/usage_test.go`（T50.1~T50.10）
- Modify: `cmd/gateway/main.go`（**五处**，逐字照抄 §3.2）

**Interfaces:**
- Consumes: `gateway.NewUsageQuerier` / `UsageQuerier.SummaryBySecret`（`internal/gateway`，P4-6 已交付）；`usage.Summary` 的四个字段；`token.ErrNotFound` / `token.HashSecret`；`cmd/gateway` 里已有的 `openUsageStore` / `openTokenStore` / `dsnWithPath` / `parseCommand` / `run` / `options` / `command` / `errUsage`。
- Produces: `runUsage(ctx, cmd, stdout) error`；子命令 `usage`；开关 `-apikey`。

⚠️ **本 Task 是唯一的一张卡** —— 改动量小（一个新文件 + `main.go` 五处小改），拆成两张反而让 Task 1 **编译不过**（`usage.go` 依赖 `main.go` 里的 `options.apiKey` 与 `cmdUsage`）。

- [ ] **Step 1**: 写 `cmd/gateway/usage_test.go` —— T50.1~T50.10。
  - ⚠️ **测试要用的夹具**（写在 `usage_test.go` 里）：
    - 用**真的 SQLite 库**（`t.TempDir()` 里的库文件）—— 令牌库 + 用量库都要真库；
    - 令牌用 `token.NewService` 造（拿到明文 secret），用量用 `usage.SQLiteStore.Record` 落；
    - **复用 `token_test.go` 里已有的 `fieldOf` 辅助**（同一个 package `main`）⇒ **不许**重抄一份；
    - **复用 `token_test.go` 里 `runTokenCmd` 的套路**造一个 `runUsageCmd`（**必须过 `parseCommand` + `run`** ⇒ 照 **T50.8** 的要求）。
  - ⚠️ **一律用带超时的等待** —— 本卡全是同步查询，没有等待 ⇒ 不要引入 `time.Sleep`。
  - ⚠️ **凭据一律占位**（`placeholder-access-token` / 占位 secret）。
- [ ] **Step 2**: 写 `cmd/gateway/usage.go` —— **逐字照抄 §3.1**。
- [ ] **Step 3**: 改 `cmd/gateway/main.go` 的**五处** —— 逐字照抄 §3.2。
- [ ] **Step 4**: 跑测试确认绿 ——
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./cmd/gateway/ -count=1
  ```
- [ ] **Step 5**: 索引版 gofmt ——
  ```bash
  git show :cmd/gateway/usage.go | gofmt -d
  git show :cmd/gateway/usage_test.go | gofmt -d
  git show :cmd/gateway/main.go | gofmt -d
  ```
  （**空 = 干净**。）
- [ ] **Step 6**: 变异自证 —— **P50-M1 ~ P50-M6**（六条）。
  - 每条：仓库外副本 ⇒ 改坏 ⇒ `go build` + `go vet` **必须 rc=0** ⇒ `go test ./cmd/gateway/ -count=1` **rc=1**
    ⇒ **红在指定的那条用例上** ⇒ **无编译失败、无 panic** ⇒ **重新拷一份干净的**还原 ⇒ 全绿。
  - **锚点命中数必须 == 1**，否则**当场中止**（§6.2）。
- [ ] **Step 7**: 全仓验收 ——
  ```bash
  env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
  ```
- [ ] **Step 8**: 提交（**显式 pathspec**）：
  ```bash
  git add -- cmd/gateway/usage.go cmd/gateway/usage_test.go cmd/gateway/main.go
  git commit -m "feat(gateway): usage 子命令(按对外访问令牌查历史用量)

Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
    cmd/gateway/usage.go cmd/gateway/usage_test.go cmd/gateway/main.go
  ```

---

## 九、明确不做

- **不改任何内部包** —— `UsageQuerier` / `usage.Store` / `token.Store` 一个字节都不许动。
- **不开远程端点** —— P5-4。
- **不编金额** —— 拿不到单价。
- **不按 IP 主体查 / 不按令牌 id 查 / 不做时间区间 / 不列所有主体** —— 见 §1.3 与 **L2**。
- **不登记 `config/gateway.example.conf`** —— P4-11。
- **不做 JSON 输出** —— 卡片没要求（**L4** 的口径是四个统计数字）。

---

## 十、协调方订正与验证记录

### 第一轮（落盘前的自查 + 仓库外副本实测）

- **方案的形状**：一张卡、一个 Task（`cmd/gateway/usage.go` + `usage_test.go` + `main.go` 五处）。
  ⚠️ **为什么不拆两个 Task** —— `usage.go` 依赖 `main.go` 里的 `options.apiKey` 与 `cmdUsage`
  ⇒ 拆开的话 Task 1 **单独交付时编译不过**（**P4-9 §3.1 不自足**那个坑的翻版 ⇒ 本轮**先避开**）。
- **自查出的三处要点**（已写进方案正文）：
  ① **不许 import `internal/usage`** —— `sum` 的类型是推断出来的 ⇒ import 了就是编译错误；
  ② **`runUsage` 不收 `stderr`** —— 它没有要往 stderr 写的东西（`runToken` / `runImport` 收了却没用，是历史遗留）⇒ 不学它们；
  ③ **`usage` 子命令没有二级动作** ⇒ `parseCommand` 里**不许**加摘二级动作那一段（**L9**）。
- **实测**（仓库外副本 `D:/tmp/p50` = `git archive HEAD` 的干净副本，**用完即删**、**没用 `git checkout --`**）：
  1. 把 §3.1 逐字写成 `cmd/gateway/usage.go`、把 §3.2 的五处逐字打进 `cmd/gateway/main.go`、
     再按 §五 写 T50.1~T50.10 ⇒ `go build ./...` **rc=0**、`go vet ./...` **rc=0**、
     `go test ./... -count=1` **全绿（26 个包）**；
  2. **§3.1 与副本里的 `usage.go` 逐字一致**（sha1 `dff0dff61537`，协调方程序化比对）；
     `main.go` 的 diff = **恰好五处**，与 §3.2 逐条对上；
  3. **六条变异逐条验**（每条都在**新拷一份**的副本上做 ⇒ 还原不靠 `git checkout --`）：
     **锚点命中数全部 == 1**、变异后 **build rc=0 + vet rc=0**（**无编译失败、无 panic** ⇒ 不是假红）、
     **test rc=1**、**目标用例都红**（M1→T50.1 / M2→T50.2 / M3→T50.10 / M4→T50.5 / M5→T50.3 / M6→T50.8）。
- ⚠️ **本卡方案的三个「先避开」的坑**（照 P4-9 的教训）：
  ① **不拆成两个 Task** —— `usage.go` 依赖 `main.go` 的 `options.apiKey` 与 `cmdUsage` ⇒ 拆开则 Task 1 **编译不过**；
  ② **不许 import `internal/usage`** —— `sum` 的类型是推断出来的；
  ③ **`usage` 没有二级动作** ⇒ `parseCommand` 里**不许**加摘二级动作那一段。

### 第八轮（Task 1 评审交回后 —— **方案 L11 与 §3.1 自相矛盾，已订正**）

Task 1 评审者 `a7b3234b0f9a2f912`：**规格 ✅ / 质量 Approved**（**零 Critical**、**零 Important**、**5 条 Minor**）。

- ⚠️ **L11 与 §3.1 自相矛盾** —— L11 原话是「`exitCode` 的既有语义：**用法错 = 2**，其它错 = 1」，
  而 §3.1 逐字写的是 `errors.New("usage 需要 -apikey")`（**不包 `errUsage`**）⇒
  「忘了给 `-apikey`」走的是**运行期**错误 ⇒ **退出码 1**，不是 2。
  评审者据此记了 M1，并明确指出「**根因不在实现** —— 实现者逐字照抄 §3.1 是忠实的」。
  ⇒ **订正**：L11 改成「**解析期**的用法错 = 2，**运行期**的其它错 = 1」，
  并写明「没给 `-apikey` 属于运行期错误 ⇒ 退出码 1，与同门的 `token create` 缺 `-name` 同款」。
  ⇒ **代码一个字都不改**（§3.1 与交付逐字一致，改它就等于推翻「逐字照抄」这条验收）。

- **5 条 Minor 按 SDD 规则不进修复循环** ⇒ 记入 `docs/orchestration/deferred-minors.md`（**M594~M598**）：
  M1 退出码口径（L11 已订正）、M2 「只读」命令会在当前目录**建库文件**、
  M3 `-apikey` 落在**共享开关表**上（别的子命令也认、静默忽略）、
  M4 实现者报告把 T50.1 写成「三个令牌」（实现与方案都是**一个** ⇒ 报告转述错误）、
  M5 三处测试覆盖小缺口。

- ⚠️ **评审者独立写了 8 条变异**（**不复用**实现者的六条）⇒ 全部 build/vet rc=0、test rc=1、
  **红在指定用例上**、**无 panic / 无编译失败** ⇒ 断言非恒真。

### 第九轮（P4-11 写手册时**实测**出来的 —— L11 的一处措辞仍与代码不符，已订正）

P4-11（网关的运维手册）派发实现者后，它**起真二进制实测**了各种退出码，并把结论写进手册 §1.3；
**协调方随后独立复核**，发现**第八轮那版 L11 仍然有一处不准**：

- **第八轮改成了**「**解析期**的用法错（没给子命令 / **未知子命令**）= **2**」——
  ⚠️ **「未知子命令」其实也是 `1`**！`cmd/gateway/main.go` 的 `parseCommand` 里那句
  `fmt.Errorf("未知子命令 %q(可用:%s / %s / %s / %s)", ...)` **不包 `errUsage`**
  ⇒ 走 `exitCode` 的**兜底分支** ⇒ **退出码 1**。
  真正走 `2` 的只有三条：**没给子命令**、**`token` 没给二级动作**（都包 `errUsage`）、
  **`-h`**（`flag.ErrHelp`）。**未知开关**也是 flag 包自己报的错 ⇒ 同样是 **1**。
- ⇒ **订正**：L11 改成**逐条列出** 2 / 1 / 0 各自覆盖哪些情形，并显式写明
  「**「未知子命令」是 1，不是 2**」「**未知开关**也是 1」。
- ⇒ **代码一个字都不改** —— 交付的 `cmd/gateway/usage.go` 与 §3.1 逐字一致，
  而 §3.1 本身**没有任何错**（错的只是 L11 那句**概括性措辞**）。
  ⚠️ 连续两轮（第八轮、第九轮）都只动**方案的措辞**、不动**实现** ——
  因为本卡实现的**验收标准就是「逐字照抄 §3.1」**，§3.1 一动，这条验收就作废了。
- **这条订正的来源值得记一笔**：**写手册的人实测出来的**。
  ⇒ P4-11 手册 §1.3 的退出码表**按代码实测写**，与本轮订正后的 L11 **一致**；
  ⇒ **手册比方案先对** —— 这也说明「文档卡」不是「低价值的卡」：**它会反过来抓出方案里的措辞错**。
