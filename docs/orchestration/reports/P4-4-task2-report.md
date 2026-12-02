# P4-4 · Task 2 实施报告 —— IP 白名单本体 + 网关接线

- **卡**：`P4-4 IP 白名单`（Task 2）
- **实施者**：Task 2 实施者
- **worktree**：`D:\lingoox_workspace\gptrgtry\.claude\worktrees\feature+p2-imgapi-fingerprint-templates`
- **需求书**：`.superpowers/sdd/2026-12-03-p4-4-ip-whitelist/task-2-brief.md`（§6.1 / §6.3 / §7.2 / §八 逐字照抄）
- **commit SHA**：`c06447f`（`feat(gateway): IP 白名单(可热更新)+ 生图端点接线`）
- **状态**：**DONE_WITH_CONCERNS**（代码全绿；顾虑集中在 brief §6.2 明确要求「不要自己改、只写顾虑清单」的一条边界 + 一条告警语义）

---

## 一、改了什么

| 文件 | 动作 | 说明 |
|---|---|---|
| `internal/gateway/whitelist.go` | **新建**（224 行） | 逐字照抄 brief §6.1：白名单本体 |
| `internal/gateway/whitelist_test.go` | **新建**（285 行） | 逐字照抄 brief §7.2：T44.6~T44.20 |
| `internal/gateway/server.go` | **改**（+15 行） | brief §6.3 的**四处**：`Server.whitelist` / `ServerOptions.Whitelist` / `NewServer` 接线 / `handleImages` 判定 |

`git show --stat c06447f`：

```
 internal/gateway/server.go         |  15 ++
 internal/gateway/whitelist.go      | 224 +++++++++++++++++++++
 internal/gateway/whitelist_test.go | 285 +++++++++++++++++++++++++++++++++
 3 files changed, 524 insertions(+)
```

**没有碰**：`clientaddr.go` / `clientaddr_test.go` / `limiter.go` / `openai.go` / 任何既有测试文件 /
`go.mod` / `go.sum` / `docs/orchestration/tasks/P4-4.md` 的状态字段 / `docs/orchestration/status.json` /
`docs/orchestration/README.md`（`git diff 643612b c06447f -- go.mod go.sum -- internal/gateway/clientaddr.go
internal/gateway/clientaddr_test.go internal/gateway/limiter.go` ⇒ **空**）。

> ⚠️ 说明：`git diff 643612b c06447f` 里能看到 `docs/` 的改动 —— 那是**协调方的收口提交 `5db76f2`**
> （在我干活期间落到同一分支上），**不是本 Task 的改动**；`git show --stat c06447f` 里只有上面那三个文件。

### 新增的对接口（brief §九 Produces 逐条对齐）

| 产出物 | 位置 | 状态 |
|---|---|---|
| `kindIPNotAllowed = "ip_not_allowed"` / `codeIPNotAllowed = "ip_not_allowed"` | `whitelist.go` | ✅ |
| `type WhitelistKeyFunc func(r *http.Request) (netip.Addr, string, error)` | `whitelist.go` | ✅ P4-5 的接入口 |
| `type WhitelistOptions struct { Key WhitelistKeyFunc; Logger *log.Logger }` | `whitelist.go` | ✅ |
| `func NewWhitelist(items []string, opts WhitelistOptions) (*Whitelist, error)` | `whitelist.go` | ✅ |
| `func (w *Whitelist) SetWhitelist(items []string) error` | `whitelist.go` | ✅ P5-2 热更新的接入口 |
| `func (w *Whitelist) Allowed(r *http.Request) bool` | `whitelist.go` | ✅ |
| `func writeIPNotAllowed(w http.ResponseWriter)` | `whitelist.go` | ✅ |
| `ServerOptions.Whitelist *Whitelist` | `server.go` | ✅ |

---

## 二、T44.6~T44.20 逐条

| 用例 | 断言什么 | 真实结果 |
|---|---|---|
| **T44.6** `TestWhitelistRejectsUnknownIP` | 名单 `["192.0.2.1"]`，从 `198.51.100.9` 发 ⇒ **403**；`type=ip_not_allowed`；`code=ip_not_allowed`；**响应体不含 `198.51.100.9`** | ✅ PASS |
| **T44.7** `TestWhitelistAllowsListedIP` | 名单 `["192.0.2.1"]`，从 `192.0.2.1` 发 ⇒ **200** | ✅ PASS |
| **T44.8** `TestWhitelistMatchesIPv4CIDR` | `["192.0.2.0/24"]` ⇒ `192.0.2.55` **200**、`198.51.100.9` **403** | ✅ PASS |
| **T44.9** `TestWhitelistMatchesIPv6CIDR` | `["2001:db8::/32"]` ⇒ `2001:db8::1` **200**、`2001:db9::1` **403** | ✅ PASS |
| **T44.10** `TestWhitelistEmptyListAllowsAll` | 空名单 + logger ⇒ 两次都 **200**；日志有「白名单为空」；**只打一次** | ✅ PASS |
| **T44.11** `TestWhitelistHotUpdateAddsEntry` | 先 403 ⇒ `SetWhitelist` 加一条 ⇒ 后 **200** | ✅ PASS |
| **T44.12** `TestWhitelistHotUpdateRemovesEntry` | 先 200 ⇒ `SetWhitelist` 删一条 ⇒ 后 **403** | ✅ PASS |
| **T44.13** `TestWhitelistRejectsInvalidEntryAndKeepsOld` | 非法条目 ⇒ **返回错误**、错误里**不含 `not-a-cidr`**、**旧名单原样还在** | ✅ PASS |
| **T44.14** `TestWhitelistCheckHappensBeforeRateLimit` | 被拒的请求 ⇒ **403**、`len(lim.buckets)==0`、全局令牌未被扣 | ✅ PASS |
| **T44.15** `TestWhitelistCheckHappensBeforeAcquire` | 被拒的请求 ⇒ **403**、`acquireCalls` 没变 | ✅ PASS |
| **T44.16** `TestWhitelistIgnoresForwardedFor` | 带 `X-Forwarded-For: 192.0.2.1` ⇒ 仍 **403** | ✅ PASS |
| **T44.17** `TestWhitelistDeniesUnparseableClientAddr` | `RemoteAddr="garbage"` ⇒ **403** | ✅ PASS |
| **T44.18** `TestWhitelistNormalizesV4MappedAddr` | `192.0.2.7` 与 `[::ffff:192.0.2.7]` ⇒ **两次都 200** | ✅ PASS |
| **T44.19** `TestWhitelistAndLimiterShareClientAddr` | 白名单 `["192.0.2.0/24"]` + 限流器 ⇒ **200**，限流器桶键 = `"192.0.2.7"` | ✅ PASS |
| **T44.20** `TestWhitelistMatchesExactIdentity` | 自定义 key 返回 `("", "tok_abc")` ⇒ `["tok_abc"]` **200**、`["tok_xyz"]` **403** | ✅ PASS |

逐条 `-v` 的真实输出（`go test ./internal/gateway/ -run 'TestWhitelist' -count=1 -v`）：

```
=== RUN   TestWhitelistRejectsUnknownIP
--- PASS: TestWhitelistRejectsUnknownIP (0.00s)
=== RUN   TestWhitelistAllowsListedIP
--- PASS: TestWhitelistAllowsListedIP (0.00s)
=== RUN   TestWhitelistMatchesIPv4CIDR
--- PASS: TestWhitelistMatchesIPv4CIDR (0.00s)
=== RUN   TestWhitelistMatchesIPv6CIDR
--- PASS: TestWhitelistMatchesIPv6CIDR (0.00s)
=== RUN   TestWhitelistEmptyListAllowsAll
--- PASS: TestWhitelistEmptyListAllowsAll (0.00s)
=== RUN   TestWhitelistHotUpdateAddsEntry
--- PASS: TestWhitelistHotUpdateAddsEntry (0.00s)
=== RUN   TestWhitelistHotUpdateRemovesEntry
--- PASS: TestWhitelistHotUpdateRemovesEntry (0.00s)
=== RUN   TestWhitelistRejectsInvalidEntryAndKeepsOld
--- PASS: TestWhitelistRejectsInvalidEntryAndKeepsOld (0.00s)
=== RUN   TestWhitelistCheckHappensBeforeRateLimit
--- PASS: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
=== RUN   TestWhitelistCheckHappensBeforeAcquire
--- PASS: TestWhitelistCheckHappensBeforeAcquire (0.00s)
=== RUN   TestWhitelistIgnoresForwardedFor
--- PASS: TestWhitelistIgnoresForwardedFor (0.00s)
=== RUN   TestWhitelistDeniesUnparseableClientAddr
--- PASS: TestWhitelistDeniesUnparseableClientAddr (0.00s)
=== RUN   TestWhitelistNormalizesV4MappedAddr
--- PASS: TestWhitelistNormalizesV4MappedAddr (0.00s)
=== RUN   TestWhitelistAndLimiterShareClientAddr
--- PASS: TestWhitelistAndLimiterShareClientAddr (0.00s)
=== RUN   TestWhitelistMatchesExactIdentity
--- PASS: TestWhitelistMatchesExactIdentity (0.00s)
ok  	gptrgtry/internal/gateway	0.219s
```

---

## 三、红 → 绿（真实输出）

### Step 0 —— 基线（改动前）

```
$ go build ./... && go vet ./... && go test ./... -count=1
BUILD_OK
VET_OK
ok  	gptrgtry/cmd/regtest	0.632s
ok  	gptrgtry/internal/auth	0.345s
...
ok  	gptrgtry/internal/gateway	0.295s
...（全绿）
```

### Step 2 —— 先写测试、还没实现 ⇒ **红（编译失败，预期）**

```
$ go test ./internal/gateway/ -run 'TestWhitelist' -count=1
# gptrgtry/internal/gateway [gptrgtry/internal/gateway.test]
internal\gateway\whitelist_test.go:28:68: undefined: Whitelist
internal\gateway\whitelist_test.go:32:3: unknown field Whitelist in struct literal of type ServerOptions
internal\gateway\whitelist_test.go:42:50: undefined: WhitelistOptions
internal\gateway\whitelist_test.go:44:13: undefined: NewWhitelist
internal\gateway\whitelist_test.go:53:42: undefined: WhitelistOptions
internal\gateway\whitelist_test.go:62:24: undefined: kindIPNotAllowed
internal\gateway\whitelist_test.go:63:52: undefined: kindIPNotAllowed
internal\gateway\whitelist_test.go:65:24: undefined: codeIPNotAllowed
internal\gateway\whitelist_test.go:66:52: undefined: codeIPNotAllowed
internal\gateway\whitelist_test.go:76:42: undefined: WhitelistOptions
internal\gateway\whitelist_test.go:76:42: too many errors
FAIL	gptrgtry/internal/gateway [build failed]
FAIL
```

### Step 4 —— 实现 `whitelist.go` + 接上**三个字段**，`handleImages` **故意不接** ⇒ **红（断言级）**

```
$ go test ./internal/gateway/ -run 'TestWhitelist' -count=1
--- FAIL: TestWhitelistRejectsUnknownIP (0.00s)
    whitelist_test.go:56: 状态码 = 200,想要 403
--- FAIL: TestWhitelistMatchesIPv4CIDR (0.00s)
    whitelist_test.go:90: 网段外的地址没被拒,状态码 = 200
--- FAIL: TestWhitelistMatchesIPv6CIDR (0.00s)
    whitelist_test.go:101: v6 网段外的地址没被拒,状态码 = 200
--- FAIL: TestWhitelistEmptyListAllowsAll (0.00s)
    whitelist_test.go:117: 空名单时没有告警,日志 = ""
--- FAIL: TestWhitelistHotUpdateAddsEntry (0.00s)
    whitelist_test.go:128: 更新前不该放行,状态码 = 200
--- FAIL: TestWhitelistHotUpdateRemovesEntry (0.00s)
    whitelist_test.go:150: 更新后不该放行,状态码 = 200
--- FAIL: TestWhitelistRejectsInvalidEntryAndKeepsOld (0.00s)
    whitelist_test.go:171: 旧名单没保留,状态码 = 200
--- FAIL: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
    whitelist_test.go:189: 状态码 = 200,想要 403
--- FAIL: TestWhitelistCheckHappensBeforeAcquire (0.00s)
    whitelist_test.go:211: 状态码 = 200,想要 403
--- FAIL: TestWhitelistIgnoresForwardedFor (0.00s)
    whitelist_test.go:227: 带 XFF 的请求不该被放行,状态码 = 200
--- FAIL: TestWhitelistDeniesUnparseableClientAddr (0.00s)
    whitelist_test.go:236: 认不出客户端地址却放行了,状态码 = 200
--- FAIL: TestWhitelistMatchesExactIdentity (0.00s)
    whitelist_test.go:283: 身份不匹配却放行了,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.203s
```

（12 红 / 3 绿：`T44.7`、`T44.18`、`T44.19` 本来就期望 200 ⇒ 网关不拦也过。）

### Step 5/6 —— 接上 `handleImages` ⇒ **绿**

```
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.436s
```

### Step 7 —— 全量（build · vet · test）

```
$ go build ./...      # 无输出
BUILD_OK
$ go vet ./...        # 无输出
VET_OK
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.509s
ok  	gptrgtry/internal/auth	0.248s
ok  	gptrgtry/internal/browserfp	0.638s
ok  	gptrgtry/internal/fingerprint	0.635s
ok  	gptrgtry/internal/gateway	0.377s
ok  	gptrgtry/internal/httpclient	0.855s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.420s
ok  	gptrgtry/internal/mailbox	1.837s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.607s
ok  	gptrgtry/internal/pool	4.787s
ok  	gptrgtry/internal/pool/authrefresh	0.206s
ok  	gptrgtry/internal/pool/errmap	0.576s
ok  	gptrgtry/internal/pool/imgquota	0.211s
ok  	gptrgtry/internal/pool/sqlite	2.811s
ok  	gptrgtry/internal/prooftoken	0.730s
ok  	gptrgtry/internal/proxy	0.257s
ok  	gptrgtry/internal/register	0.325s
ok  	gptrgtry/internal/sentinel	0.292s
ok  	gptrgtry/internal/so	0.510s
ok  	gptrgtry/internal/totp	0.521s
ok  	gptrgtry/internal/turnstile	0.762s
ok  	gptrgtry/internal/util	0.661s
```

（**全部离线**：仓库里没有任何测试访问 `chatgpt.com` / `auth.openai.com`；白名单相关用例全部用 `httptest` +
假号池 + 假客户端。**跑测试前已 `unset` 掉全部 `OPENAI_*` 环境变量**。）

### Step 8 —— 索引版 gofmt（`core.autocrlf=true` ⇒ 看索引，不看工作区）

```
$ git show :internal/gateway/whitelist.go      | gofmt -d
internal/gateway/whitelist.go => 干净(gofmt -d 空)
$ git show :internal/gateway/whitelist_test.go | gofmt -d
internal/gateway/whitelist_test.go => 干净(gofmt -d 空)
$ git show :internal/gateway/server.go         | gofmt -d
internal/gateway/server.go => 干净(gofmt -d 空)
```

（三条 `gofmt -d` 输出**全空** ⇒ 索引里的三个文件都符合 gofmt；**没有**对全仓库跑 `gofmt -w`。）

---

## 四、八条变异自证（真实输出）

### 协议与现场

- **副本位置**：`D:\tmp\p44mut`（**仓库外**、**不在 `%TEMP%` 底下**）；pristine 副本 `D:\tmp\p44mut_base`。
  副本 = 整棵树（排除 `.git`），所以能在副本里直接 `go test ./internal/gateway/`。
- **全程没用 `git checkout --`**：还原一律 `cp <pristine>/<file> <work>/<file>` + `md5sum` 比对。
- 每条：**先打印锚点命中次数（≠ 1 立即中止）** ⇒ 打变异 ⇒ `go test ./internal/gateway/ -count=1`
  ⇒ **红的原因都是「断言失败」（无编译失败、无 panic）** ⇒ `cp` 还原 + md5 比对 ⇒ 还原后仍全绿。
- **副本与辅助脚本已删除**（`rm -rf D:/tmp/p44mut D:/tmp/p44mut_base` + 锚点/替换片段文件），**未提交**。
- 三个文件的 pristine md5（worktree 与副本一致）：

```
a9dd9a354a89fd8faff44f8df1682f59 *internal/gateway/whitelist.go
6965aed709cc660fa158b3307b921612 *internal/gateway/whitelist_test.go
fab25b3aa1d19b9ae49fc20ae89d98fd *internal/gateway/server.go
```

### 汇总表

| 变异 | 锚点命中次数 | 红的原因 | 失败的用例 | 还原后 md5 | 还原后 |
|---|---|---|---|---|---|
| **P44-M1** 白名单跑到限流之后 | **1** | 断言失败 | T44.14 | `fab25b3a…`（一致） | ✅ 全绿 |
| **P44-M2** 白名单跑到取号之后 | **1** | 断言失败 | T44.14 + T44.15 | `fab25b3a…`（一致） | ✅ 全绿 |
| **P44-M3** 空名单改成拒一切 | **1** | 断言失败 | T44.10 | `a9dd9a35…`（一致） | ✅ 全绿 |
| **P44-M4** 非法条目被跳过 | **1** | 断言失败 | T44.13 | `a9dd9a35…`（一致） | ✅ 全绿 |
| **P44-M5** 非 IP 条目被忽略 | **1** | 断言失败 | T44.20 | `a9dd9a35…`（一致） | ✅ 全绿 |
| **P44-M7** 网段条目恒真 | **1** | 断言失败 | T44.8 + T44.9 | `a9dd9a35…`（一致） | ✅ 全绿 |
| **P44-M8** 403 与限流的 429 混用 | **1** | 断言失败 | T44.6 + **连带 11 条** | `a9dd9a35…`（一致） | ✅ 全绿 |
| **P44-M9** 认不出身份改成放行 | **1** | 断言失败 | T44.17 | `a9dd9a35…`（一致） | ✅ 全绿 |

### 逐条的真实输出

#### P44-M1 —— 白名单判定跑到限流之后

锚点：`if s.whitelist != nil && !s.whitelist.Allowed(r) {`

```
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
=== gofmt check ===
(list empty = formatted)
=== go build ===
BUILD_OK
$ go test ./internal/gateway/ -count=1
--- FAIL: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
    whitelist_test.go:193: 被白名单拒的请求还是走了限流(桶数 = 1)
FAIL
FAIL	gptrgtry/internal/gateway	0.444s
```

还原：

```
$ cp D:/tmp/p44mut_base/internal/gateway/server.go internal/gateway/server.go
fab25b3aa1d19b9ae49fc20ae89d98fd *internal/gateway/server.go
fab25b3aa1d19b9ae49fc20ae89d98fd *D:/tmp/p44mut_base/internal/gateway/server.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.435s
```

#### P44-M2 —— 白名单判定跑到取号之后

锚点：同上（同一个 `if` 块，被整块挪到 `s.generateAll(ctx, req)` 之后、200 响应之前）。

```
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
$ go test ./internal/gateway/ -count=1
--- FAIL: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
    whitelist_test.go:193: 被白名单拒的请求还是走了限流(桶数 = 1)
--- FAIL: TestWhitelistCheckHappensBeforeAcquire (0.00s)
    whitelist_test.go:214: 被白名单拒的请求还是领了号(Acquire 0 -> 1)
FAIL
FAIL	gptrgtry/internal/gateway	0.409s
```

还原：

```
$ cp D:/tmp/p44mut_base/internal/gateway/server.go internal/gateway/server.go
fab25b3aa1d19b9ae49fc20ae89d98fd *internal/gateway/server.go
fab25b3aa1d19b9ae49fc20ae89d98fd *D:/tmp/p44mut_base/internal/gateway/server.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.420s
```

#### P44-M3 —— 空名单改成拒一切

锚点：`w.warnEmptyOnce()\n\t\treturn true` ⇒ `return false`

```
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
$ go test ./internal/gateway/ -count=1
--- FAIL: TestWhitelistEmptyListAllowsAll (0.00s)
    whitelist_test.go:113: 空名单时请求被拒了,状态码 = 403
FAIL
FAIL	gptrgtry/internal/gateway	0.436s
```

还原：

```
$ cp D:/tmp/p44mut_base/internal/gateway/whitelist.go internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *D:/tmp/p44mut_base/internal/gateway/whitelist.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.302s
```

#### P44-M4 —— 非法条目被跳过（整份不生效的保证没了）

锚点：`entries, err := parseWhitelistEntries(items)\n\tif err != nil {\n\t\treturn err\n\t}`

⚠️ **字面删除该分支会编译失败（假红）**，所以先如实跑一遍并记录，再换成等价且能编译的写法：

```
### 变体 A:字面删除错误分支
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
# gptrgtry/internal/gateway
internal\gateway\whitelist.go:109:11: declared and not used: err      ← 编译失败 = 假红,不可用
### 变体 B:错误分支改为丢弃错误(_)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
$ go test ./internal/gateway/ -count=1
--- FAIL: TestWhitelistRejectsInvalidEntryAndKeepsOld (0.00s)
    whitelist_test.go:160: 非法网段却收下了
FAIL
FAIL	gptrgtry/internal/gateway	0.434s
```

**变体 B 的具体改法**：`entries, err := parseWhitelistEntries(items)` + `if err != nil { return err }`
⇒ `entries, _ := parseWhitelistEntries(items)`（错误分支去掉、错误被丢弃 ⇒ 非法条目不再让整份不生效）。
语义与「去掉错误分支」一致，且能编译 ⇒ 红的原因是**断言失败**而非编译失败。

还原：

```
$ cp D:/tmp/p44mut_base/internal/gateway/whitelist.go internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *D:/tmp/p44mut_base/internal/gateway/whitelist.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.440s
```

#### P44-M5 —— 非 IP 条目被忽略（P4-5 的口子没了）

锚点：`out = append(out, whitelistEntry{id: item})` ⇒ `continue`

```
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
$ go test ./internal/gateway/ -count=1
--- FAIL: TestWhitelistMatchesExactIdentity (0.00s)
    whitelist_test.go:283: 身份不匹配却放行了,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.433s
```

还原：

```
$ cp D:/tmp/p44mut_base/internal/gateway/whitelist.go internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *D:/tmp/p44mut_base/internal/gateway/whitelist.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.394s
```

#### P44-M7 —— 网段条目恒真

锚点：`return addr.IsValid() && e.prefix.Contains(addr)` ⇒ `return true`

```
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
$ go test ./internal/gateway/ -count=1
--- FAIL: TestWhitelistMatchesIPv4CIDR (0.00s)
    whitelist_test.go:90: 网段外的地址没被拒,状态码 = 200
--- FAIL: TestWhitelistMatchesIPv6CIDR (0.00s)
    whitelist_test.go:101: v6 网段外的地址没被拒,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.417s
```

还原：

```
$ cp D:/tmp/p44mut_base/internal/gateway/whitelist.go internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *D:/tmp/p44mut_base/internal/gateway/whitelist.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.432s
```

#### P44-M8 —— 403 与限流的 429 混用

锚点：`writeJSON(w, http.StatusForbidden, ErrorResponse{` ⇒ `http.StatusTooManyRequests`，
并把 `kindIPNotAllowed` / `codeIPNotAllowed` 换成 `kindRateLimited` / `codeRateLimited`。

```
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
$ go test ./internal/gateway/ -count=1
--- FAIL: TestWhitelistRejectsUnknownIP (0.00s)
    whitelist_test.go:56: 状态码 = 429,想要 403
--- FAIL: TestWhitelistMatchesIPv4CIDR (0.00s)
    whitelist_test.go:90: 网段外的地址没被拒,状态码 = 429
--- FAIL: TestWhitelistMatchesIPv6CIDR (0.00s)
    whitelist_test.go:101: v6 网段外的地址没被拒,状态码 = 429
--- FAIL: TestWhitelistHotUpdateAddsEntry (0.00s)
    whitelist_test.go:128: 更新前不该放行,状态码 = 429
--- FAIL: TestWhitelistHotUpdateRemovesEntry (0.00s)
    whitelist_test.go:150: 更新后不该放行,状态码 = 429
--- FAIL: TestWhitelistRejectsInvalidEntryAndKeepsOld (0.00s)
    whitelist_test.go:171: 旧名单没保留,状态码 = 429
--- FAIL: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
    whitelist_test.go:189: 状态码 = 429,想要 403
--- FAIL: TestWhitelistCheckHappensBeforeAcquire (0.00s)
    whitelist_test.go:211: 状态码 = 429,想要 403
--- FAIL: TestWhitelistIgnoresForwardedFor (0.00s)
    whitelist_test.go:227: 带 XFF 的请求不该被放行,状态码 = 429
--- FAIL: TestWhitelistDeniesUnparseableClientAddr (0.00s)
    whitelist_test.go:236: 认不出客户端地址却放行了,状态码 = 429
--- FAIL: TestWhitelistMatchesExactIdentity (0.00s)
    whitelist_test.go:283: 身份不匹配却放行了,状态码 = 429
FAIL
FAIL	gptrgtry/internal/gateway	0.415s
=== FAIL 条数 ===
11
```

（**连带 11 条一起红** —— 与 brief §八 的预期一致。）

还原：

```
$ cp D:/tmp/p44mut_base/internal/gateway/whitelist.go internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *D:/tmp/p44mut_base/internal/gateway/whitelist.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.411s
```

#### P44-M9 —— 认不出身份改成放行

锚点：`addr, id, err := w.identity(r)\n\tif err != nil {\n\t\treturn false\n\t}` ⇒ `return true`

```
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
$ go test ./internal/gateway/ -count=1
--- FAIL: TestWhitelistDeniesUnparseableClientAddr (0.00s)
    whitelist_test.go:236: 认不出客户端地址却放行了,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.433s
```

还原：

```
$ cp D:/tmp/p44mut_base/internal/gateway/whitelist.go internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *internal/gateway/whitelist.go
a9dd9a354a89fd8faff44f8df1682f59 *D:/tmp/p44mut_base/internal/gateway/whitelist.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.412s
```

### 副本清理（跑完即删、不提交）

```
$ rm -rf D:/tmp/p44mut D:/tmp/p44mut_base D:/tmp/p44mut_tool.py D:/tmp/anchor_m*.txt D:/tmp/repl_m*.txt
$ md5sum internal/gateway/whitelist.go internal/gateway/whitelist_test.go internal/gateway/server.go
a9dd9a354a89fd8faff44f8df1682f59 *internal/gateway/whitelist.go
6965aed709cc660fa158b3307b921612 *internal/gateway/whitelist_test.go
fab25b3aa1d19b9ae49fc20ae89d98fd *internal/gateway/server.go
```

**worktree 里的三个文件自始至终没被变异碰过**（md5 与 pristine 一致）⇒ 变异全部发生在仓库外的副本上。

---

## 五、约束自查

| 约束 | 自查 | 证据 |
|---|---|---|
| 只改三个文件 | ✅ | `git show --stat c06447f` 只有 3 个文件 |
| Task 1 的文件一个字没动 | ✅ | `git diff 643612b c06447f -- internal/gateway/clientaddr.go internal/gateway/clientaddr_test.go internal/gateway/limiter.go` ⇒ 空 |
| 只**调用** `clientAddr`，不自己再解析 `RemoteAddr` | ✅ | `defaultWhitelistKey` 只调 `clientAddr(r)`；`whitelist.go` 里没有第二处 `RemoteAddr` 解析 |
| 不引入新依赖 / 不动 `go.mod`·`go.sum` | ✅ | `git diff 643612b c06447f -- go.mod go.sum` ⇒ 空；只用了标准库 `net/netip` |
| 测试全部离线 | ✅ | 全部 `httptest` + 假池 + 假客户端；无真实域名 |
| 跑测试前剥掉 `OPENAI_*` | ✅ | 每条 `go test` 前 `unset $(env \| grep -oE '^OPENAI_[A-Za-z0-9_]*')` |
| **错误信息不回显凭据** | ✅ | `writeIPNotAllowed` 的 message 是固定文案「来源不在白名单内」；`SetWhitelist` 的错误只说「第 N 条非法」 |
| **错误信息不回显客户端 IP** | ✅ | 403 响应体固定文案；T44.6 断言响应体不含 `198.51.100.9`；日志里也只有「白名单为空」这一句，无 IP |
| 真实凭据不进代码/测试/文档/提交 | ✅ | 全篇只有占位值（`192.0.2.x` / `198.51.100.x` / `tok_abc` / `test-lease-token`） |
| 中文注释；句号全角，逗号/冒号/分号/括号半角 | ✅ | 照抄 brief §6.1（仓库既有风格 M299） |
| 不实现短信验证码 | ✅ | 无 |
| 临时工具用完即删、不提交 | ✅ | 副本 + 锚点片段 + `p44mut_tool.py` 已删；`git status` 干净 |
| 不用 `time.Sleep` | ✅ | 用注入的假时钟（`newFakeClock`）与 `fixedNow` |
| `core.autocrlf=true` ⇒ **验格式看索引** | ✅ | `git show :<file> \| gofmt -d` 三条全空；**没有**对全仓库跑 `gofmt -w` |
| **不许 `git add -A`**；提交用显式路径 | ✅ | `git commit -F <msgfile> -- internal/gateway/whitelist.go internal/gateway/whitelist_test.go internal/gateway/server.go` |
| 提交信息末尾带 `Co-Authored-By` | ✅ | 见 `c06447f` |
| 不改卡片状态字段 / `status.json` / `README.md` | ✅ | 本 Task 的提交只含 3 个文件（`docs/` 的变更是协调方的 `5db76f2`） |
| 不回显 IP 到错误信息 | ✅ | 同上 |

---

## 六、顾虑清单（请协调方拍板）

| # | 顾虑 | 影响 | 建议 |
|---|---|---|---|
| **C-1** | **名单里的精确 IP 条目没有剥 zone**（`netip.ParseAddr` 原样保留）⇒ 运维若写 `fe80::1%eth0`，它**永远匹配不上**客户端（客户端那边的 zone 已被 Task 1 剥掉）⇒ 走 link-local 的 v6 客户端会被**误判 403** | 运维踩坑 ⇒ 该客户端被拒 | 按 brief §6.2 的明确要求**照抄未改**；建议在**解析条目时也 `WithZone("")`**（一行改动），或至少在 `parseWhitelistEntries` 的注释里点名。请协调方拍板是否要补这一刀 + 是否要补一条用例 |
| **C-2** | **`emptyWarn` 是 `sync.Once`** ⇒ 「白名单为空」只告警一次：若运维**先推了名单、后又把名单清空**，**不会再告警** ⇒ 白名单静默失效且**无人知晓** | 运维可观测性缺口（fail-open 的代价被 L6 的告警覆盖，但只覆盖「第一次为空」） | 建议后续把 `emptyWarn` 换成「每次热更新后按名单是否为空重置」或改用 `sync/atomic` 的「上一次状态」比较。**本卡照抄未改**（brief §6.1 逐字） |
| **C-3** | **P44-M4 的字面删除错误分支会编译失败**（`err` 声明未使用）⇒ brief §八 的那条变异描述按字面执行会得到**假红** | 只是变异脚本层面 | 本卡用等价可编译写法 `entries, _ := parseWhitelistEntries(items)` 完成该变异（语义一致）⇒ 已如实记录上面的变体 A / 变体 B |
| **C-4** | **含 `/` 的名单条目一律当网段** ⇒ 若 P4-5 的 token id 里出现 `/`，会被当成 CIDR 而**报错**（整份不生效） | P4-5 落地时的坑 | 建议 P4-5 的 token id 不要含 `/`；或在 `parseWhitelistEntries` 里先判「是不是合法 IP」再判网段（**本卡照抄未改**） |
| **C-5** | **`SetWhitelist` 是单节点的**（L14）⇒ 多 VPS 部署时各节点名单**不一致**，配置下发有短暂窗口 | 跨节点不一致 | 属 P5-2 的范围；本卡只保证**单节点内整份原子替换** |
| **C-6** | **白名单只挂在 `handleImages`**（L13）⇒ 只作用于 `POST /v1/images/generations`；将来加公开端点时**必须显式豁免** | 将来加端点时的漏点 | 已在 §6.1 的注释里点明；接新端点时留意 |
| **C-7** | **白名单与限流共用 `clientAddr`**（L2）⇒ 将来若要认 XFF，**改 `clientaddr.go` 一个函数**即可，两边同步生效 | —— | 这是**设计意图**，不是问题；记录在此以便 P4-5 / P5-2 知道该改哪里 |

---

## 七、回传

- **状态**：**DONE_WITH_CONCERNS**
- **commit SHA**：`c06447f`（代码）；本报告另有一次 docs 提交（见下）
- **测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿；新增 T44.6~T44.20 共 15 条用例全绿；八条变异（P44-M1~M5、M7~M9）锚点命中数均为 1、全部红在**断言失败**、pristine 副本 `cp` 还原后 md5 一致且全绿。
- **顾虑要点**：C-1（名单里的带 zone 精确 IP 永远匹配不上，按 brief 要求未擅改）、C-2（空名单告警只打一次，「后来被清空」不再告警）、C-3（P44-M4 字面删除会编译失败，改用等价可编译写法）、C-4（含 `/` 的 token id 会被当网段）。
