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

---
---

# 修复轮 1（1/5）—— Task 2 的任务评审 Important 2

- **轮次**：P4-4 · Task 2 · **修复轮 1 / 5**
- **实施者**：原实施者（Task 2 的实施者）
- **需求书**：`.superpowers/sdd/2026-12-03-p4-4-ip-whitelist/task-2-fix1-brief.md`
- **依据**：方案已订正并提交（`cf1cb76` `docs(plan): P4-4 Task 2 的方案订正(修复轮 1)`）⇒ **这一轮照订正后的方案改**
- **commit SHA**：代码 `b573a42`（`fix(gateway): 白名单条目侧剥 IPv6 zone + 空名单告警按状态翻转(修复轮 1)`）；
  本节（修复轮 1 报告）另有一次 docs 提交
- **状态**：**DONE**

> 上一轮我交回 **DONE_WITH_CONCERNS**，两条 Important 的**根因在方案的参考实现里**（不是我写错）；
> 我当时在顾虑清单里如实写出来，做得对。这一轮按订正后的方案逐字对齐。

## R1-〇、这一轮改了什么

| 文件 | 动作 | 说明 |
|---|---|---|
| `internal/gateway/whitelist.go` | **改** | ① 精确 IP 条目剥 zone；② 空名单告警改成**按状态翻转**（`sync.Once` → `emptyWarned bool`） |
| `internal/gateway/whitelist_test.go` | **改** | 新增 **T44.21**（精确条目剥 zone）与 **T44.22**（空 → 有 → 空要再告警一次） |
| `internal/gateway/server.go` | **没改** | 本轮两处都在 `whitelist.go` 里（brief §2.1 末尾明确） |

`git show --stat b573a42`：

```
 internal/gateway/whitelist.go      | 40 +++++++++++++-----------
 internal/gateway/whitelist_test.go | 36 ++++++++++++++++++++++
 2 files changed, 76 insertions(+), 12 deletions(-)
```

**两条必修的实现落点**（逐字照抄订正后的方案 §2.1）：

- **必修 1（I-1）**：客户端侧 `clientAddr` 已在 Task 1 的修复轮 1 里 `WithZone("")`，**名单侧没有**
  ⇒ 两边口径不对称 ⇒ 运维写 `fe80::1%eth0` **永远匹配不上**客户端（客户端那边是 `fe80::1`）
  ⇒ 该合法客户端被**永久 403**，而 403 文案固定、名单里也没日志 ⇒ 运维无从定位。
  ⇒ 修法：`parseWhitelistEntries` 的精确 IP 分支加 `addr = addr.WithZone("")`
  （`WithZone` 对 v4 是 **no-op** ⇒ 安全）。
  （失败方向是 **fail-closed**，不是安全绕过；影响面仅 link-local v6 的**精确**条目 ——
  CIDR 条目根本不能带 zone，`netip.ParsePrefix` 直接报错。）
- **必修 2（I-2）**：`sync.Once` ⇒ 「**曾经为空过**（Once 已烧掉）**再变回空** ⇒ **不再告警**」
  ⇒ 白名单**静默 fail-open**（放行一切）而日志里一条新告警都没有。
  ⚠️ 触发条件要说准：「**从未为空**直接清空 ⇒ **告警照样会打**（1 次）」；真正的缺口是
  「曾经为空过 ⇒ 再变回空 ⇒ 不再告警」。
  ⇒ 修法：`sync.Once` 换成「**上次观测到的空/非空状态**」比较 —— 空状态**首次被观测到**时告警、
  之后**只在状态翻转**时告警；`SetWhitelist` 在**名单非空**时把「已经告警过空」清掉。

**次要项 M-1 ~ M-4 不进修复循环**（brief §一已记进 `docs/orchestration/deferred-minors.md`），
这一轮**没有**碰它们。

## R1-一、T44.21 / T44.22 逐条

| 用例 | 断言什么 | 真实结果 |
|---|---|---|
| **T44.21** `TestWhitelistStripsZoneFromExactEntry` | 名单 `["fe80::1%eth0"]`，客户端 `[fe80::1%eth0]:1234` ⇒ **200**（名单侧与客户端侧都剥 zone ⇒ 两边口径一致） | ✅ PASS |
| **T44.22** `TestWhitelistWarnsAgainWhenListBecomesEmpty` | 空名单 ⇒ 告警 1 次；推有效名单 ⇒ 名单生效（403）；**再清空 ⇒ 必须再告警一次**（一共 2 次） | ✅ PASS |

同时确认 **T44.10 不用改、且仍然绿**（「一直为空 + 两次请求 ⇒ 只打一次」）—— 按必修 2 的修法，
`emptyWarned` 记住「这份名单是空的，已经告警过」，所以同一个「空」状态只打一次。

白名单用例逐条（`go test ./internal/gateway/ -run 'TestWhitelist' -count=1 -v`）：

```
--- PASS: TestWhitelistRejectsUnknownIP (0.00s)
--- PASS: TestWhitelistAllowsListedIP (0.00s)
--- PASS: TestWhitelistMatchesIPv4CIDR (0.00s)
--- PASS: TestWhitelistMatchesIPv6CIDR (0.00s)
--- PASS: TestWhitelistEmptyListAllowsAll (0.00s)
--- PASS: TestWhitelistHotUpdateAddsEntry (0.00s)
--- PASS: TestWhitelistHotUpdateRemovesEntry (0.00s)
--- PASS: TestWhitelistRejectsInvalidEntryAndKeepsOld (0.00s)
--- PASS: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
--- PASS: TestWhitelistCheckHappensBeforeAcquire (0.00s)
--- PASS: TestWhitelistIgnoresForwardedFor (0.00s)
--- PASS: TestWhitelistDeniesUnparseableClientAddr (0.00s)
--- PASS: TestWhitelistNormalizesV4MappedAddr (0.00s)
--- PASS: TestWhitelistAndLimiterShareClientAddr (0.00s)
--- PASS: TestWhitelistStripsZoneFromExactEntry (0.00s)      ← T44.21(新)
--- PASS: TestWhitelistWarnsAgainWhenListBecomesEmpty (0.00s) ← T44.22(新)
--- PASS: TestWhitelistMatchesExactIdentity (0.00s)
ok  	gptrgtry/internal/gateway	0.213s
```

（17 条：T44.6~T44.19、T44.20、T44.21、T44.22。）

## R1-二、红 → 绿（真实输出）

### Step 1 —— 先把**订正后的测试全文**（含 T44.21 / T44.22）落到**旧实现**上 ⇒ **红（断言级）**

```
$ go test ./internal/gateway/ -run 'TestWhitelist' -count=1
--- FAIL: TestWhitelistStripsZoneFromExactEntry (0.00s)
    whitelist_test.go:278: 带 zone 的精确条目没匹配上,状态码 = 403
--- FAIL: TestWhitelistWarnsAgainWhenListBecomesEmpty (0.00s)
    whitelist_test.go:312: 第二次变空后告警一共打了 1 次,想要 2 次
FAIL
FAIL	gptrgtry/internal/gateway	0.222s
```

（**只有新加的两条红**，其余 15 条仍绿 ⇒ 红的正是这次要修的两件事。）

### Step 2 —— 落**订正后的 `whitelist.go` 全文** ⇒ **绿**

```
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.280s
```

### Step 3 —— 全量 build · vet · test

```
$ go build ./...
BUILD_OK
$ go vet ./...
VET_OK
$ go test ./... -count=1
$ go test ./... -count=1 | grep -Ev '^ok|no test files'
(上面空 = 全绿)
```

（全量逐包输出与上一轮一致、全部 `ok`；**跑测试前已 `unset` 掉全部 `OPENAI_*`**；全部离线。）

### Step 4 —— 索引版 gofmt（`core.autocrlf=true` ⇒ 看索引）

```
internal/gateway/whitelist.go => 干净(gofmt -d 空)
internal/gateway/whitelist_test.go => 干净(gofmt -d 空)
internal/gateway/server.go => 干净(gofmt -d 空)
```

（**没有**对全仓库跑 `gofmt -w`。）

## R1-三、十条变异自证（真实输出）

### 协议与现场

- **副本位置**：`D:\tmp\p44f1`（**仓库外**、**不在 `%TEMP%` 底下**）；pristine 副本 `D:\tmp\p44f1_base`。
- **全程没用 `git checkout --`**：还原一律 `cp <pristine>/<file> <work>/<file>` + `md5sum` 比对。
- 每条：**先打印锚点命中次数（≠ 1 立即中止）** ⇒ 打变异 ⇒ `go build ./...`（必须过）
  ⇒ `go test ./internal/gateway/ -count=1` ⇒ **红的原因必须是「断言失败」**（脚本自动检查
  `panic:` 与 `[build failed]` ⇒ 有就判失败）⇒ `cp` 还原 + md5 比对 ⇒ 还原后仍全绿。
- 驱动脚本逐条打印 `ANCHOR_HIT_COUNT` / `FAIL_COUNT` / `PANIC` / `BUILD_FAILED` /
  `RESTORE_MD5` / `PRISTINE_MD5` / 还原后的测试结果；**十条全部通过**（末尾 `ALL_10_MUTATIONS_OK`）。
- **副本与辅助脚本已删除**（`rm -rf D:/tmp/p44f1 D:/tmp/p44f1_base` + 驱动/工具脚本），**未提交**。

### pristine md5（worktree 与副本一致）

```
8e25e6fe59be6d5e076d292a374610e3 *internal/gateway/whitelist.go
96f17b018296ae4a5090d0c5abcd190e *internal/gateway/whitelist_test.go
fab25b3aa1d19b9ae49fc20ae89d98fd *internal/gateway/server.go
```

### 汇总表

| 变异 | 锚点命中次数 | 红的原因 | 失败的用例 | 还原后 md5 | 还原后 |
|---|---|---|---|---|---|
| **P44-M1** 白名单跑到限流之后 | **1** | 断言失败 | T44.14 | `fab25b3a…`（一致） | ✅ 全绿 |
| **P44-M2** 白名单跑到取号之后 | **1** | 断言失败 | T44.14 + T44.15 | `fab25b3a…`（一致） | ✅ 全绿 |
| **P44-M3** 空名单改成拒一切 | **1** | 断言失败 | T44.10 + T44.22 | `8e25e6fe…`（一致） | ✅ 全绿 |
| **P44-M4** 非法条目被跳过 | **1** | 断言失败 | T44.13 | `8e25e6fe…`（一致） | ✅ 全绿 |
| **P44-M5** 非 IP 条目被忽略 | **1** | 断言失败 | T44.20 | `8e25e6fe…`（一致） | ✅ 全绿 |
| **P44-M7** 网段条目恒真 | **1** | 断言失败 | T44.8 + T44.9 | `8e25e6fe…`（一致） | ✅ 全绿 |
| **P44-M8** 403 与限流的 429 混用 | **1** | 断言失败 | T44.6 + **连带 11 条**（共 12） | `8e25e6fe…`（一致） | ✅ 全绿 |
| **P44-M9** 认不出身份改成放行 | **1** | 断言失败 | T44.17 | `8e25e6fe…`（一致） | ✅ 全绿 |
| **P44-M15**（新）精确 IP 条目不剥 zone | **1** | 断言失败 | T44.21 | `8e25e6fe…`（一致） | ✅ 全绿 |
| **P44-M16**（新）空名单告警的状态翻转失效 | **1** | 断言失败 | T44.10 | `8e25e6fe…`（一致） | ✅ 全绿 |

### 逐条的真实输出

#### P44-M1 —— 白名单判定跑到限流之后

```
### P44-M1  (file: internal/gateway/server.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
    whitelist_test.go:193: 被白名单拒的请求还是走了限流(桶数 = 1)
FAIL
FAIL	gptrgtry/internal/gateway	0.448s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=fab25b3aa1d19b9ae49fc20ae89d98fd  PRISTINE_MD5=fab25b3aa1d19b9ae49fc20ae89d98fd  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.417s
```

#### P44-M2 —— 白名单判定跑到取号之后

```
### P44-M2  (file: internal/gateway/server.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
    whitelist_test.go:193: 被白名单拒的请求还是走了限流(桶数 = 1)
--- FAIL: TestWhitelistCheckHappensBeforeAcquire (0.00s)
    whitelist_test.go:214: 被白名单拒的请求还是领了号(Acquire 0 -> 1)
FAIL
FAIL	gptrgtry/internal/gateway	0.414s
FAIL
FAIL_COUNT=2  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=fab25b3aa1d19b9ae49fc20ae89d98fd  PRISTINE_MD5=fab25b3aa1d19b9ae49fc20ae89d98fd  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.274s
```

#### P44-M3 —— 空名单改成拒一切

```
### P44-M3  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistEmptyListAllowsAll (0.00s)
    whitelist_test.go:113: 空名单时请求被拒了,状态码 = 403
--- FAIL: TestWhitelistWarnsAgainWhenListBecomesEmpty (0.00s)
    whitelist_test.go:292: 空名单时请求被拒了,状态码 = 403
FAIL
FAIL	gptrgtry/internal/gateway	0.394s
FAIL
FAIL_COUNT=2  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=8e25e6fe59be6d5e076d292a374610e3  PRISTINE_MD5=8e25e6fe59be6d5e076d292a374610e3  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.414s
```

（连带 T44.22 也红 —— 两条新用例都在「空名单 ⇒ 放行」这条语义上。）

#### P44-M4 —— 非法条目被跳过（整份不生效的保证没了）

锚点：`entries, err := parseWhitelistEntries(items)\n\tif err != nil {\n\t\treturn err\n\t}`
⇒ **整块**换成 `entries, _ := parseWhitelistEntries(items)`（brief 已订正：只删 `return err` ⇒ `err` 声明了却没用
⇒ **编译失败 = 假红**）。

```
### P44-M4  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistRejectsInvalidEntryAndKeepsOld (0.00s)
    whitelist_test.go:160: 非法网段却收下了
FAIL
FAIL	gptrgtry/internal/gateway	0.288s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=8e25e6fe59be6d5e076d292a374610e3  PRISTINE_MD5=8e25e6fe59be6d5e076d292a374610e3  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.413s
```

#### P44-M5 —— 非 IP 条目被忽略（P4-5 的口子没了）

```
### P44-M5  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistMatchesExactIdentity (0.00s)
    whitelist_test.go:327: 身份不匹配却放行了,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.292s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=8e25e6fe59be6d5e076d292a374610e3  PRISTINE_MD5=8e25e6fe59be6d5e076d292a374610e3  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.440s
```

#### P44-M7 —— 网段条目恒真

```
### P44-M7  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistMatchesIPv4CIDR (0.00s)
    whitelist_test.go:90: 网段外的地址没被拒,状态码 = 200
--- FAIL: TestWhitelistMatchesIPv6CIDR (0.00s)
    whitelist_test.go:101: v6 网段外的地址没被拒,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.405s
FAIL
FAIL_COUNT=2  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=8e25e6fe59be6d5e076d292a374610e3  PRISTINE_MD5=8e25e6fe59be6d5e076d292a374610e3  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.426s
```

#### P44-M8 —— 403 与限流的 429 混用（状态码 **与** type/code 两处都改）

```
### P44-M8  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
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
--- FAIL: TestWhitelistWarnsAgainWhenListBecomesEmpty (0.00s)
    whitelist_test.go:302: 名单生效后不该放行,状态码 = 429
--- FAIL: TestWhitelistMatchesExactIdentity (0.00s)
    whitelist_test.go:327: 身份不匹配却放行了,状态码 = 429
FAIL
FAIL	gptrgtry/internal/gateway	0.425s
FAIL
FAIL_COUNT=12  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=8e25e6fe59be6d5e076d292a374610e3  PRISTINE_MD5=8e25e6fe59be6d5e076d292a374610e3  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.287s
```

（上一轮是连带 11 条，本轮多出 **T44.22** 那条 ⇒ 共 **12** 条。）

#### P44-M9 —— 认不出身份改成放行

```
### P44-M9  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistDeniesUnparseableClientAddr (0.00s)
    whitelist_test.go:236: 认不出客户端地址却放行了,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.281s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=8e25e6fe59be6d5e076d292a374610e3  PRISTINE_MD5=8e25e6fe59be6d5e076d292a374610e3  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.300s
```

#### P44-M15（新）—— 精确 IP 条目不剥 zone

锚点：`addr = addr.WithZone("")` ⇒ 删掉这一行。

```
### P44-M15  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistStripsZoneFromExactEntry (0.00s)
    whitelist_test.go:278: 带 zone 的精确条目没匹配上,状态码 = 403
FAIL
FAIL	gptrgtry/internal/gateway	0.420s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=8e25e6fe59be6d5e076d292a374610e3  PRISTINE_MD5=8e25e6fe59be6d5e076d292a374610e3  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.460s
```

#### P44-M16（新）—— 空名单告警的状态翻转失效（空名单时每次请求都告警）

锚点：**整块六行**
`already := w.emptyWarned` / `w.emptyWarned = true` / `w.mu.Unlock()` / `if already || w.logger == nil {` / `return` / `}`
⇒ **整块**换成 `w.mu.Unlock()` / `if w.logger == nil {` / `return` / `}`
（brief 已订正：只把 `if already || …` 改成 `if …` ⇒ `already` 声明了却没用 ⇒ **编译失败 = 假红**）。

```
### P44-M16  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistEmptyListAllowsAll (0.00s)
    whitelist_test.go:120: 告警打了 2 次,想要 1 次
FAIL
FAIL	gptrgtry/internal/gateway	0.415s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=8e25e6fe59be6d5e076d292a374610e3  PRISTINE_MD5=8e25e6fe59be6d5e076d292a374610e3  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.418s
```

### 脚本自检汇总（末尾）

```
======================================================================
ALL_10_MUTATIONS_OK
```

### 副本清理（跑完即删、不提交）

```
$ rm -rf D:/tmp/p44f1 D:/tmp/p44f1_base D:/tmp/p44f1_driver.py D:/tmp/p44f1_tool.py
$ md5sum internal/gateway/whitelist.go internal/gateway/whitelist_test.go internal/gateway/server.go
8e25e6fe59be6d5e076d292a374610e3 *internal/gateway/whitelist.go
96f17b018296ae4a5090d0c5abcd190e *internal/gateway/whitelist_test.go
fab25b3aa1d19b9ae49fc20ae89d98fd *internal/gateway/server.go
```

**worktree 里的三个文件自始至终没被变异碰过**（md5 与 pristine 一致）⇒ 变异全部发生在仓库外的副本上。

## R1-四、约束自查

| 约束 | 自查 | 证据 |
|---|---|---|
| 照订正后的方案改 | ✅ | `whitelist.go` / `whitelist_test.go` **逐字照抄** brief §2.1 / §2.2；`server.go` **没改** |
| 只改该改的文件 | ✅ | `git show --stat b573a42` 只有 `whitelist.go` / `whitelist_test.go` |
| Task 1 的文件一个字没动 | ✅ | `clientaddr.go` / `clientaddr_test.go` / `limiter.go` 未动（本轮连 `server.go` 都没动） |
| 不引入新依赖 / 不动 `go.mod`·`go.sum` | ✅ | 只用标准库 `net/netip` |
| 测试全部离线 | ✅ | 全部 `httptest` + 假池 + 假客户端；无真实域名 |
| 跑测试前剥掉 `OPENAI_*` | ✅ | 驱动脚本在 `subprocess` 的 env 里**显式删掉全部 `OPENAI_*`** |
| **错误信息不回显凭据** | ✅ | 403 文案固定；`SetWhitelist` 错误只说「第 N 条非法」 |
| **错误信息不回显客户端 IP** | ✅ | 403 响应体固定文案（无 IP）；告警日志只有一句固定文案（无 IP） |
| 中文注释；句号全角、逗号/冒号/分号/括号半角 | ✅ | 照抄订正后的方案 |
| 不实现短信验证码 / 不用 `time.Sleep` | ✅ | 用注入的假时钟 |
| 临时工具用完即删、不提交 | ✅ | 副本 + 驱动/工具脚本已删；`git status` 干净 |
| 验格式**看索引** | ✅ | `git show :<file> \| gofmt -d` 三条全空；**没有**对全仓库跑 `gofmt -w` |
| **不许 `git add -A`**；提交用显式路径 | ✅ | `git commit -F <msgfile> -- internal/gateway/whitelist.go internal/gateway/whitelist_test.go` |
| 提交信息末尾带 `Co-Authored-By` | ✅ | 见 `b573a42` |
| 不改卡片状态字段 / `status.json` / `README.md` | ✅ | 本 Task 的提交只含 2 个代码文件 + 本报告文件 |

> ⚠️ 说明：worktree 里 `docs/orchestration/tasks/P4-4.md` 与 `docs/orchestration/logs/2026-12-03.md`
> 有**协调方未提交的改动** ⇒ 本轮的提交**一律用显式路径**，**没有**碰这两个文件。

## R1-五、顾虑清单（修复轮 1）

| # | 顾虑 | 状态 |
|---|---|---|
| ~~C-1~~ | 名单里的带 zone 精确 IP 永远匹配不上（两边口径不对称） | ✅ **已修**（必修 1：条目侧 `WithZone("")`；新增 T44.21 / P44-M15） |
| ~~C-2~~ | 空名单告警只打一次，「后来被清空」不再告警 | ✅ **已修**（必修 2：按状态翻转告警；新增 T44.22 / P44-M16） |
| **R1-C-1** | **CIDR 条目仍然不能带 zone**（`netip.ParsePrefix` 对带 zone 的前缀直接报错）⇒ 名单写 `fe80::/64%eth0` 会被判非法并让**整份不生效** | 保持现状（**方案层面**的既有取舍，不在本次两条必修范围内）；已在 `parseWhitelistEntries` 的错误文案里让运维看到「第 N 条不是合法网段」 |
| **R1-C-2** | **`emptyWarned` 只在 `SetWhitelist` 名单非空时被清掉** ⇒ 若白名单是**直接构造**成非空（`NewWhitelist`）再被 `SetWhitelist` 成非空，`emptyWarned` 仍是 `false`（本来的语义就成立）⇒ 无缺口 | 已核对，无问题 |
| **R1-C-3** | **`warnEmpty` 在空名单的热路径上要拿写锁**（`mu.Lock`）⇒ 空名单期间所有请求串行化 | 影响面很小（空名单 ⇒ 本来就在放行一切、且此时**根本不该有生产流量**）；方案给定实现，**未擅改** |
| **R1-C-4** | 上一轮的 **C-4**（含 `/` 的 token id 会被当网段）与 **M-1 ~ M-4**（次要项）**仍未处理** | 按 brief §一，**不进修复循环**，已记进 `docs/orchestration/deferred-minors.md` |

## R1-六、回传

- **状态**：**DONE**
- **commit SHA**：代码 `b573a42`；本节（修复轮 1 报告）另有一次 docs 提交
- **测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿；白名单用例 **17 条**（新增 T44.21 / T44.22）全绿；**十条变异**（P44-M1/M2/M3/M4/M5/M7/M8/M9 + 新增 M15/M16）锚点命中数均为 **1**、全部红在**断言失败**（无编译失败、无 panic）、pristine 副本 `cp` 还原后 md5 一致且全绿。
- **顾虑要点**：两条 Important（C-1 名单条目侧剥 zone、C-2 空名单告警按状态翻转）**已修**；余下 R1-C-1（CIDR 条目不能带 zone，属方案层面取舍）、R1-C-3（空名单热路径取写锁，量级可忽略）、以及上一轮遗留的 C-4 与 M-1~M-4（按 brief 不进修复循环）。

---
---

# 修复轮 2（2/5）—— Task 2 的范围化复评 Important 1

- **轮次**：P4-4 · Task 2 · **修复轮 2 / 5**
- **实施者**：原实施者（Task 2 的实施者）
- **需求书**：`.superpowers/sdd/2026-12-03-p4-4-ip-whitelist/task-2-fix2-brief.md`
- **依据**：方案已订正并提交（`ca9bff3` `docs(plan): P4-4 方案订正 —— 修复轮 2(Task 2):空名单告警在写锁内复查名单`）
  ⇒ **这一轮照订正后的方案逐字改**
- **commit SHA**：代码 `a78c6c9`（`fix(gateway): 空名单告警在写锁内复查名单(修复轮 2)`）；
  本节（修复轮 2 报告）另有一次 docs 提交
- **状态**：**DONE**

> 上一轮交回 **DONE**；范围化复评**通过**（I-1 / I-2 / m-4 逐条「已修复」，复评者独立复跑十条变异 10/10 真红），
> 但复评**新发现一条残余 Important（N-1）** ⇒ 进修复轮 2。**根因仍然在方案的参考实现里**，
> 我这一轮同样是照抄 ⇒ 按订正后的方案对齐。

## R2-〇、这一轮改了什么

| 文件 | 动作 | 说明 |
|---|---|---|
| `internal/gateway/whitelist.go` | **改** | `warnEmpty` **在写锁内复查 `len(w.entries) == 0`** —— 名单已非空 ⇒ 直接返回（**不告警、也不置位**） |
| `internal/gateway/whitelist_test.go` | **改** | 新增 **T44.23**（白盒、确定性：直接驱动内部状态复现那个窄窗口） |
| `internal/gateway/server.go` / `clientaddr.go` / `clientaddr_test.go` / `limiter.go` / `openai.go` / 既有测试 / `go.mod` / `go.sum` | **一个都不许动** | ✅ **一个都没动** |

`git show --stat a78c6c9`：

```
 internal/gateway/whitelist.go      | 12 ++++++++++++
 internal/gateway/whitelist_test.go | 37 +++++++++++++++++++++++++++++++++++++
 2 files changed, 49 insertions(+)
```

**逐字一致性自证**（把 brief §2.1 / §2.2 的两个 `go` 代码块抽出来跟仓库里的文件**逐字节**比）：

```
go 代码块数: 2
internal/gateway/whitelist.go => 与 brief 逐字一致 [OK]
internal/gateway/whitelist_test.go => 与 brief 逐字一致 [OK]
```

### 必修 1（复评 N-1 · Important）—— `Allowed` 的空名单判定用**过期快照** + `warnEmpty` **无条件置位**

**机制**：`Allowed` 在 `RLock` 下快照 `entries` 后放锁，再调 `warnEmpty()`（取写锁）。
若这中间 `SetWhitelist(非空)` 插进来并把 `emptyWarned` 清成 false，
那次**迟到**的 `warnEmpty` 会**无条件**把 `emptyWarned` 置回 true 并打出一条「白名单为空」
——此时名单其实**非空**（**误报**）；而下一个**真变空**的轮次因为 `emptyWarned == true`
⇒ **不再告警** ⇒ 正是 L6 要消灭的「**静默 fail-open**」。

⇒ **修法**：`warnEmpty` **在写锁内复查 `len(w.entries) == 0`** ——
名单已非空 ⇒ 直接返回（**不告警、也不置位**）⇒ 误报与「吞掉下一次真告警」两个后果一起消掉。

**次要项 N-2 / N-3 不进修复循环**（brief §一：已记进 `docs/orchestration/deferred-minors.md`）：

- **N-2** 同一快照过期 ⇒ **1 个请求**的 fail-open 窗口（**非本轮引入** ⇒ 消除它要改 L10 的实现口径）。
- **N-3** 空名单热路径取**写锁** ⇒ 空名单期间请求串行化（量级可忽略；与 R1-C-3 同源）。

## R2-一、T44.23 逐条

| 用例 | 断言什么 | 真实结果 |
|---|---|---|
| **T44.23** `TestWhitelistDoesNotWarnOnStaleEmptySnapshot` | **白盒、确定性**：同包测试**直接驱动内部状态**（`wl.mu` / `wl.entries`）把那个窄窗口复现出来 —— ① 名单其实**非空**时调 `warnEmpty()` ⇒ **不告警**（不误报）；② 因为**没有置位**，下一次**真变空**必须**再**告警一次（一共 1 次） | ✅ PASS |

同时确认 **T44.10 / T44.22 必须仍然绿**（按 brief §四）：
「一直为空 ⇒ 只告警一次」与「空 → 有 → 空 ⇒ 第二次变空要再告警一次」**都不变** —— 实测均 PASS。

白名单用例逐条（`go test ./internal/gateway/ -run 'TestWhitelist' -count=1 -v`）：

```
--- PASS: TestWhitelistRejectsUnknownIP (0.00s)
--- PASS: TestWhitelistAllowsListedIP (0.00s)
--- PASS: TestWhitelistMatchesIPv4CIDR (0.00s)
--- PASS: TestWhitelistMatchesIPv6CIDR (0.00s)
--- PASS: TestWhitelistEmptyListAllowsAll (0.00s)          ← T44.10 仍绿
--- PASS: TestWhitelistHotUpdateAddsEntry (0.00s)
--- PASS: TestWhitelistHotUpdateRemovesEntry (0.00s)
--- PASS: TestWhitelistRejectsInvalidEntryAndKeepsOld (0.00s)
--- PASS: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
--- PASS: TestWhitelistCheckHappensBeforeAcquire (0.00s)
--- PASS: TestWhitelistIgnoresForwardedFor (0.00s)
--- PASS: TestWhitelistDeniesUnparseableClientAddr (0.00s)
--- PASS: TestWhitelistNormalizesV4MappedAddr (0.00s)
--- PASS: TestWhitelistAndLimiterShareClientAddr (0.00s)
--- PASS: TestWhitelistStripsZoneFromExactEntry (0.00s)      ← T44.21
--- PASS: TestWhitelistDoesNotWarnOnStaleEmptySnapshot (0.00s) ← T44.23(新)
--- PASS: TestWhitelistWarnsAgainWhenListBecomesEmpty (0.00s) ← T44.22 仍绿
--- PASS: TestWhitelistMatchesExactIdentity (0.00s)
ok  	gptrgtry/internal/gateway	0.199s
```

（**18 条**：T44.6~T44.19、T44.20、T44.21、T44.22、T44.23。）

## R2-二、红 → 绿（真实输出）

### Step 1 —— 先把**订正后的测试全文**（含 T44.23）落到**旧实现**（修复轮 1 的实现）上 ⇒ **红（断言级）**

```
$ go test ./internal/gateway/ -run 'TestWhitelist' -count=1
--- FAIL: TestWhitelistDoesNotWarnOnStaleEmptySnapshot (0.00s)
    whitelist_test.go:307: 名单其实非空却告警了,日志 = "⚠️ 白名单为空 ⇒ 白名单不生效(放行一切);请确认名单是否已下发\n"
FAIL
FAIL	gptrgtry/internal/gateway	0.207s
```

（**只有新加的 T44.23 红**，其余 17 条仍绿 ⇒ 红的正是这次要修的那件事：
旧实现**无条件置位** ⇒ 名单非空也照告警 = 误报。）

### Step 2 —— 落**订正后的 `warnEmpty`** ⇒ **绿**

```
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.287s
```

### Step 3 —— 全量 build · vet · test

```
$ go build ./...
BUILD_OK
$ go vet ./...
VET_OK
$ go test ./... -count=1 | grep -Ev '^ok|no test files'
(上面空 = 全绿)
```

（全部离线；**跑测试前已 `unset` 掉全部 `OPENAI_*`**。）

### Step 4 —— 索引版 gofmt（`core.autocrlf=true` ⇒ 看索引）

```
internal/gateway/whitelist.go => 干净(gofmt -d 空)
internal/gateway/whitelist_test.go => 干净(gofmt -d 空)
internal/gateway/server.go => 干净(gofmt -d 空)
```

（**没有**对全仓库跑 `gofmt -w`。）

## R2-三、十一条变异自证（真实输出）

### 协议与现场

- **副本位置**：`D:\tmp\p44f2`（**仓库外**、**不在 `%TEMP%` 底下**）；pristine 副本 `D:\tmp\p44f2_base`。
- **全程没用 `git checkout --`**：还原一律 `cp <pristine>/<file> <work>/<file>` + `md5sum` 比对。
- 每条：**先打印锚点命中次数（≠ 1 立即中止）** ⇒ 打变异 ⇒ `go build ./...`（必须过）
  ⇒ `go test ./internal/gateway/ -count=1` ⇒ **红的原因必须是「断言失败」**（脚本自动检查
  `panic:` 与 `[build failed]` ⇒ 有就判失败）⇒ `cp` 还原 + md5 比对 ⇒ 还原后仍全绿。
- 驱动脚本逐条打印 `ANCHOR_HIT_COUNT` / `FAIL_COUNT` / `PANIC` / `BUILD_FAILED` /
  `RESTORE_MD5` / `PRISTINE_MD5` / 还原后的测试结果；**十一条全部通过**（末尾 `ALL_11_MUTATIONS_OK`）。
- **副本与驱动脚本已删除**（`rm -rf D:/tmp/p44f2 D:/tmp/p44f2_base D:/tmp/p44f2_driver.py`），**未提交**。

### pristine md5（worktree 与副本一致）

```
db6ee8ebc22642fc60d2cbc85e210415 *internal/gateway/whitelist.go
1bfc96337fbffb8c1d6e9c88355ea65b *internal/gateway/whitelist_test.go
fab25b3aa1d19b9ae49fc20ae89d98fd *internal/gateway/server.go
```

### 汇总表

| 变异 | 锚点命中次数 | 红了吗 | 是不是断言失败 | 失败的用例 | 还原后 md5 | 还原后 |
|---|---|---|---|---|---|---|
| **P44-M1** 白名单跑到限流之后 | **1** | ✅ 红 | ✅ 是 | T44.14 | `fab25b3a…`（一致） | ✅ 全绿 |
| **P44-M2** 白名单跑到取号之后 | **1** | ✅ 红 | ✅ 是 | T44.14 + T44.15 | `fab25b3a…`（一致） | ✅ 全绿 |
| **P44-M3** 空名单改成拒一切 | **1** | ✅ 红 | ✅ 是 | T44.10 + T44.23 + T44.22 | `db6ee8eb…`（一致） | ✅ 全绿 |
| **P44-M4** 非法条目被跳过 | **1** | ✅ 红 | ✅ 是 | T44.13 | `db6ee8eb…`（一致） | ✅ 全绿 |
| **P44-M5** 非 IP 条目被忽略 | **1** | ✅ 红 | ✅ 是 | T44.20 | `db6ee8eb…`（一致） | ✅ 全绿 |
| **P44-M7** 网段条目恒真 | **1** | ✅ 红 | ✅ 是 | T44.8 + T44.9 | `db6ee8eb…`（一致） | ✅ 全绿 |
| **P44-M8** 403 与限流的 429 混用 | **1** | ✅ 红 | ✅ 是 | T44.6 + 连带 11 条（共 12） | `db6ee8eb…`（一致） | ✅ 全绿 |
| **P44-M9** 认不出身份改成放行 | **1** | ✅ 红 | ✅ 是 | T44.17 | `db6ee8eb…`（一致） | ✅ 全绿 |
| **P44-M15** 精确 IP 条目不剥 zone | **1** | ✅ 红 | ✅ 是 | T44.21 | `db6ee8eb…`（一致） | ✅ 全绿 |
| **P44-M16** 空名单告警的状态翻转失效 | **1** | ✅ 红 | ✅ 是 | T44.10 | `db6ee8eb…`（一致） | ✅ 全绿 |
| **P44-M17**（新）空名单告警不复查名单 | **1** | ✅ 红 | ✅ 是 | **T44.23** | `db6ee8eb…`（一致） | ✅ 全绿 |

**十一条全部：`PANIC=False` + `BUILD_FAILED=False`** ⇒ **没有一条是编译失败 / panic 的假红**。

### 逐条的真实输出

#### P44-M1 —— 白名单判定跑到限流之后

```
### P44-M1  (file: internal/gateway/server.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
    whitelist_test.go:193: 被白名单拒的请求还是走了限流(桶数 = 1)
FAIL
FAIL	gptrgtry/internal/gateway	0.301s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=fab25b3aa1d19b9ae49fc20ae89d98fd  PRISTINE_MD5=fab25b3aa1d19b9ae49fc20ae89d98fd  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.417s
```

#### P44-M2 —— 白名单判定跑到取号之后

```
### P44-M2  (file: internal/gateway/server.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistCheckHappensBeforeRateLimit (0.00s)
    whitelist_test.go:193: 被白名单拒的请求还是走了限流(桶数 = 1)
--- FAIL: TestWhitelistCheckHappensBeforeAcquire (0.00s)
    whitelist_test.go:214: 被白名单拒的请求还是领了号(Acquire 0 -> 1)
FAIL
FAIL	gptrgtry/internal/gateway	0.291s
FAIL
FAIL_COUNT=2  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=fab25b3aa1d19b9ae49fc20ae89d98fd  PRISTINE_MD5=fab25b3aa1d19b9ae49fc20ae89d98fd  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.410s
```

#### P44-M3 —— 空名单改成拒一切

```
### P44-M3  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistEmptyListAllowsAll (0.00s)
    whitelist_test.go:113: 空名单时请求被拒了,状态码 = 403
--- FAIL: TestWhitelistDoesNotWarnOnStaleEmptySnapshot (0.00s)
    whitelist_test.go:316: 空名单时不该拒绝
--- FAIL: TestWhitelistWarnsAgainWhenListBecomesEmpty (0.00s)
    whitelist_test.go:333: 空名单时请求被拒了,状态码 = 403
FAIL
FAIL	gptrgtry/internal/gateway	0.433s
FAIL
FAIL_COUNT=3  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=db6ee8ebc22642fc60d2cbc85e210415  PRISTINE_MD5=db6ee8ebc22642fc60d2cbc85e210415  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.439s
```

#### P44-M4 —— 非法条目被跳过（整份不生效的保证没了）

```
### P44-M4  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistRejectsInvalidEntryAndKeepsOld (0.00s)
    whitelist_test.go:160: 非法网段却收下了
FAIL
FAIL	gptrgtry/internal/gateway	0.292s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=db6ee8ebc22642fc60d2cbc85e210415  PRISTINE_MD5=db6ee8ebc22642fc60d2cbc85e210415  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.309s
```

#### P44-M5 —— 非 IP 条目被忽略（P4-5 的口子没了）

```
### P44-M5  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistMatchesExactIdentity (0.00s)
    whitelist_test.go:368: 身份不匹配却放行了,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.426s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=db6ee8ebc22642fc60d2cbc85e210415  PRISTINE_MD5=db6ee8ebc22642fc60d2cbc85e210415  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.265s
```

#### P44-M7 —— 网段条目恒真

```
### P44-M7  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistMatchesIPv4CIDR (0.00s)
    whitelist_test.go:90: 网段外的地址没被拒,状态码 = 200
--- FAIL: TestWhitelistMatchesIPv6CIDR (0.00s)
    whitelist_test.go:101: v6 网段外的地址没被拒,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.426s
FAIL
FAIL_COUNT=2  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=db6ee8ebc22642fc60d2cbc85e210415  PRISTINE_MD5=db6ee8ebc22642fc60d2cbc85e210415  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.422s
```

#### P44-M8 —— 403 与限流的 429 混用（状态码 **与** type/code 两处都改）

```
### P44-M8  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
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
--- FAIL: TestWhitelistWarnsAgainWhenListBecomesEmpty (0.00s)
    whitelist_test.go:343: 名单生效后不该放行,状态码 = 429
--- FAIL: TestWhitelistMatchesExactIdentity (0.00s)
    whitelist_test.go:368: 身份不匹配却放行了,状态码 = 429
FAIL
FAIL	gptrgtry/internal/gateway	0.425s
FAIL
FAIL_COUNT=12  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=db6ee8ebc22642fc60d2cbc85e210415  PRISTINE_MD5=db6ee8ebc22642fc60d2cbc85e210415  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.418s
```

#### P44-M9 —— 认不出身份改成放行

```
### P44-M9  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistDeniesUnparseableClientAddr (0.00s)
    whitelist_test.go:236: 认不出客户端地址却放行了,状态码 = 200
FAIL
FAIL	gptrgtry/internal/gateway	0.429s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=db6ee8ebc22642fc60d2cbc85e210415  PRISTINE_MD5=db6ee8ebc22642fc60d2cbc85e210415  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.311s
```

#### P44-M15 —— 精确 IP 条目不剥 zone

```
### P44-M15  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistStripsZoneFromExactEntry (0.00s)
    whitelist_test.go:278: 带 zone 的精确条目没匹配上,状态码 = 403
FAIL
FAIL	gptrgtry/internal/gateway	0.411s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=db6ee8ebc22642fc60d2cbc85e210415  PRISTINE_MD5=db6ee8ebc22642fc60d2cbc85e210415  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.451s
```

#### P44-M16 —— 空名单告警的状态翻转失效（空名单时每次请求都告警）

```
### P44-M16  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistEmptyListAllowsAll (0.00s)
    whitelist_test.go:120: 告警打了 2 次,想要 1 次
FAIL
FAIL	gptrgtry/internal/gateway	0.411s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=db6ee8ebc22642fc60d2cbc85e210415  PRISTINE_MD5=db6ee8ebc22642fc60d2cbc85e210415  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.295s
```

#### P44-M17（新）—— 空名单告警不复查名单（误报 + 吞掉下一次真告警）

锚点：`warnEmpty` 里**从 `w.mu.Lock()` 到 `already := w.emptyWarned` 的整段**（中间含 4 行 `//` 注释）
⇒ **整段**换成 `w.mu.Lock()` + `already := w.emptyWarned`
（brief 明确：**必须整段换** —— 只删 `if len(w.entries) != 0 {` 那几行会留下 `w.mu.Unlock()` 配对不上
⇒ **编译失败 = 假红**）。

```
### P44-M17  (file: internal/gateway/whitelist.go)
ANCHOR_HIT_COUNT=1
MUTATION_APPLIED
BUILD_OK
--- FAIL: TestWhitelistDoesNotWarnOnStaleEmptySnapshot (0.00s)
    whitelist_test.go:307: 名单其实非空却告警了,日志 = "⚠️ 白名单为空 ⇒ 白名单不生效(放行一切);请确认名单是否已下发\n"
FAIL
FAIL	gptrgtry/internal/gateway	0.416s
FAIL
FAIL_COUNT=1  PANIC=False  BUILD_FAILED=False
RESTORE_MD5=db6ee8ebc22642fc60d2cbc85e210415  PRISTINE_MD5=db6ee8ebc22642fc60d2cbc85e210415  一致=True
RESTORED: ok  	gptrgtry/internal/gateway	0.432s
```

### 脚本自检汇总（末尾）

```
======================================================================
ALL_11_MUTATIONS_OK
```

### 副本清理（跑完即删、不提交）

```
$ rm -rf D:/tmp/p44f2 D:/tmp/p44f2_base D:/tmp/p44f2_driver.py
$ md5sum internal/gateway/whitelist.go internal/gateway/whitelist_test.go internal/gateway/server.go
db6ee8ebc22642fc60d2cbc85e210415 *internal/gateway/whitelist.go
1bfc96337fbffb8c1d6e9c88355ea65b *internal/gateway/whitelist_test.go
fab25b3aa1d19b9ae49fc20ae89d98fd *internal/gateway/server.go
```

**worktree 里的三个文件自始至终没被变异碰过**（md5 与 pristine 一致）⇒ 变异全部发生在仓库外的副本上。

## R2-四、约束自查

| 约束 | 自查 | 证据 |
|---|---|---|
| 照订正后的方案改 | ✅ | 两个文件与 brief §2.1 / §2.2 **逐字节一致**（见上面的 diff 自证） |
| 只许改 `whitelist.go` / `whitelist_test.go` | ✅ | `git show --stat a78c6c9` 只有这两个文件；`server.go` / `clientaddr.go` / `clientaddr_test.go` / `limiter.go` / `openai.go` / 既有测试 / `go.mod` / `go.sum` **一个都没动** |
| **不许 `git checkout --`** 还原任何东西 | ✅ | 还原一律 `cp <pristine> <work>` + `md5sum` 比对 |
| 副本与脚本**跑完即删**、不许留在仓库里、不许提交 | ✅ | `rm -rf D:/tmp/p44f2 D:/tmp/p44f2_base D:/tmp/p44f2_driver.py`；`git status` 干净 |
| **编译失败 / panic = 假红** ⇒ 必须重写到能真红 | ✅ | 十一条全部 `BUILD_OK` + `PANIC=False` + `BUILD_FAILED=False`；锚点命中数全为 1 |
| 测试全部离线 | ✅ | 全部 `httptest` + 假池 + 假客户端；无真实域名 |
| 跑测试前剥掉 `OPENAI_*` | ✅ | 驱动脚本在 `subprocess` 的 env 里**显式删掉全部 `OPENAI_*`**；手动的 `go test` 也先 `unset` |
| **错误信息里不回显凭据**（上游 token / cookie / 邮箱一律不进；账号 id 可以，邮箱不行） | ✅ | 本轮**没有新增任何错误文本**；403 文案固定；`SetWhitelist` 错误只说「第 N 条非法」 |
| **错误信息里不回显客户端 IP** | ✅ | 403 响应体固定文案（无 IP）；告警日志只有一句固定文案（无 IP） |
| 不许提交 `outlook.txt` / `gptfree.txt` | ✅ | 提交用显式路径，只有 `whitelist.go` / `whitelist_test.go`（+ 本报告文件） |
| 验格式**看索引** | ✅ | `git show :<file> \| gofmt -d` 三条全空；**没有**对全仓库跑 `gofmt -w` |
| **不许 `git add -A`**；提交用显式路径 | ✅ | `git commit -F - -- internal/gateway/whitelist.go internal/gateway/whitelist_test.go` |
| 提交信息末尾带 `Co-Authored-By` | ✅ | 见 `a78c6c9` |
| 不改卡片状态字段 / `status.json` / `README.md` | ✅ | 本轮的提交只含 2 个代码文件 + 本报告文件 |

## R2-五、顾虑清单（修复轮 2）

| # | 顾虑 | 状态 |
|---|---|---|
| ~~N-1~~ | 空名单告警用**过期快照**判定 ⇒ 误报 + 吞掉下一次真告警 ⇒ 静默 fail-open 复现 | ✅ **已修**（`warnEmpty` 在写锁内复查 `len(w.entries) == 0`；新增 T44.23 / P44-M17） |
| **R2-C-1** | **N-2 未修**：同一快照过期 ⇒ **1 个请求**的 fail-open 窗口（快照时名单为空、判定时已非空）⇒ 该请求被放行一次 | 属 brief 指定的**次要项、不进修复循环**（消除它要改 L10 的实现口径）；已记进 `docs/orchestration/deferred-minors.md` |
| **R2-C-2** | **N-3 未修**：空名单热路径取**写锁** ⇒ 空名单期间请求串行化 | 属 brief 指定的**次要项、不进修复循环**；量级可忽略（空名单时本就不该有生产流量） |
| **R2-C-3** | 修复轮 1 遗留的 **R1-C-1**（CIDR 条目不能带 zone，`netip.ParsePrefix` 直接报错）、**C-4**（含 `/` 的 token id 被当网段）与 **M-1 ~ M-4** 仍未处理 | 按 brief，**不进修复循环**，已记进 `docs/orchestration/deferred-minors.md` |
| **R2-C-4** | 本轮把 `warnEmpty` 的**读-改-写**放进了写锁（`mu.Lock`）⇒ 名单非空时也要取写锁才能判定「不用告警」 | 与 N-3 同源、量级可忽略；**方案给定实现，未擅改** |

## R2-六、回传

- **状态**：**DONE**
- **commit SHA**：代码 `a78c6c9`；本节（修复轮 2 报告）另有一次 docs 提交
- **测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` 全绿；白名单用例 **18 条**（新增 T44.23）全绿；**十一条变异**（P44-M1/M2/M3/M4/M5/M7/M8/M9/M15/M16 + 新增 **M17**）锚点命中数均为 **1**、全部红在**断言失败**（`PANIC=False` + `BUILD_FAILED=False`）、pristine 副本 `cp` 还原后 md5 一致且全绿（`ALL_11_MUTATIONS_OK`）。
- **顾虑要点**：本轮的 Important（N-1 空名单告警用过期快照 ⇒ 误报 + 吞掉下一次真告警）**已修**；余下 N-2（同一快照过期 ⇒ 1 个请求的 fail-open 窗口）、N-3（空名单热路径取写锁）、以及修复轮 1 遗留的 R1-C-1 / C-4 / M-1~M-4，按 brief **均不进修复循环**（已记进 `deferred-minors.md`）。
