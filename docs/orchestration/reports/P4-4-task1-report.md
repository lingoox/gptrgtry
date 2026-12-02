# P4-4 Task 1 —— 抽出「客户端地址」的解析（`clientaddr.go`）

- **执行者**：实施者 subagent（Task 1）
- **commit**：`0eb1bce` — `feat(gateway): 抽出客户端地址的解析(clientaddr.go),限流改用它`
- **分支**：`worktree-feature+p2-imgapi-fingerprint-templates`
- **需求书**：`.superpowers/sdd/2026-12-03-p4-4-ip-whitelist/task-1-brief.md`
  （卡片全文 `docs/orchestration/tasks/P4-4.md`）
- **状态**：**DONE**

---

## 〇、一句话结论

| 项 | 判定 | 关键证据 |
|---|---|---|
| 交付物是否齐 | **齐** | 新建 `internal/gateway/clientaddr.go` + `internal/gateway/clientaddr_test.go`，改 `internal/gateway/limiter.go`（**只动这三个文件**） |
| 代码是否照抄 | **逐字一致** | 程序化比对（从 brief 里抽 ```go 代码块对比仓库文件）：§6.1 `clientaddr.go` **IDENTICAL**、§7.2 `clientaddr_test.go` **IDENTICAL**、§6.2 `defaultRateLimitKey` **IDENTICAL**（已在 `limiter.go` 中） |
| T44.1~T44.5 | **5/5 PASS** | `-v` 逐条输出见 §三 |
| 红→绿 | **红→绿** | 红是「编译失败（`undefined: clientAddr`）」＝**预期**的「还没实现」；实现后全绿（§二） |
| 变异自证 | **P44-M6 / P44-M10 两条都真红** | 锚点命中次数**全 = 1**；红因**全是断言失败**（**无编译失败、无 panic**）；pristine 副本 `cp` 回去后 **md5 逐字节一致**、测试全绿（§四） |
| 全量 | **全绿** | `go build ./...` / `go vet ./...` 无输出；`go test ./... -count=1` **22 个包全绿**（§五） |
| 格式 | **干净** | 索引版 `git show :<file> \| gofmt -d` 三处**均无输出**（§六） |
| 范围纪律 | **合规** | `server.go` / `openai.go` / `server_test.go` / `limiter_test.go` / `images_test.go` / `whitelist*` **一行未动**；`go.mod` / `go.sum` 未动（§七） |

---

## 一、改了什么

### 1.1 新建 `internal/gateway/clientaddr.go`（33 行）

全仓**唯一一处**解析客户端地址的地方：

- `var errNoClientAddr = errors.New("认不出客户端地址")` —— 只在本包内流转，不进任何对外响应文本；
- `func clientAddr(r *http.Request) (netip.Addr, error)`：
  - **只认 `r.RemoteAddr`** —— `X-Forwarded-For` / `X-Real-IP` 是可伪造的头，认了它们白名单与限流就都成了摆设（决策 L3）；
  - `net.SplitHostPort` 失败或 `netip.ParseAddr` 失败 ⇒ 返回 `errNoClientAddr`（**不回显原始串**）；
  - 返回前 `addr.Unmap()` 归一化 v4-mapped 地址（`::ffff:192.0.2.7` ⇒ `192.0.2.7`），
    否则同一个客户端会被当成两个不同的 key。

⇒ 这一处就是 P4-3 §七「XFF 两边必须一起改」那条义务被**结构化**掉的地方（L2）：
将来要支持「部署在已知代理后面」，**只改这一个函数**，白名单与限流同时生效。

### 1.2 改 `internal/gateway/limiter.go`（一处函数 + 删一个导入）

- `defaultRateLimitKey` 改成调用 `clientAddr(r)`：
  - 解析成功 ⇒ 返回 `addr.String()`（**新增**：v4-mapped 被归一化）；
  - 解析失败 ⇒ **仍**返回 `r.RemoteAddr`（**限流 fail-open 的既有行为不变**，与 P4-3 一致）；
- **删掉** `"net"` 导入（改完后 `net` 在 `limiter.go` 里没人用了，留着会 `imported and not used`）。

`git diff --cached -- internal/gateway/limiter.go`（提交前）：

```diff
 import (
 	"fmt"
-	"net"
 	"net/http"
 	"strconv"
 	"sync"
@@
 // defaultRateLimitKey 用远端 IP 当桶的键。
 //
 // ⚠️ **不认 X-Forwarded-For** —— 那是个可伪造的头,认它等于把限流白送出去。
+// ⚠️ **和白名单共用 clientAddr** —— 两边看的是同一个地址(L2)。
 // ⚠️ **同一个 NAT 后面的多个客户端会共用一个桶** —— P4-5 的 token 落地后应尽快切到按 token 分桶。
 func defaultRateLimitKey(r *http.Request) string {
-	host, _, err := net.SplitHostPort(r.RemoteAddr)
+	addr, err := clientAddr(r)
 	if err != nil {
+		// ⚠️ **认不出地址就用原始串当 key** —— 限流是 fail-open 的,
+		// 行为与 P4-3 落地前一致(退化成「一坨共享一个桶」)。
 		return r.RemoteAddr
 	}
-	return host
+	return addr.String()
 }
```

### 1.3 新建 `internal/gateway/clientaddr_test.go`（75 行）

T44.1~T44.5 五个用例 + 一个新造假件 `newAddrReq(remoteAddr string) *http.Request`
（**没有重复定义**同包已有的 `postJSON` / `okFactory` / `fakePool` / `fixedNow` 等假件）。

### 1.4 语义变化（对下游的交代）

`defaultRateLimitKey` 的返回值语义**变了一处**：v4-mapped 地址**归一化**了
（`::ffff:1.2.3.4` ⇒ `1.2.3.4`）；解析失败时**仍是** `r.RemoteAddr`。
⇒ P4-3 的既有用例（T43.x）一条没改、全部原样绿。

---

## 二、红 → 绿（真实输出）

### 2.1 Step 0 基线（改代码之前）

```console
$ unset $(env | grep -i '^OPENAI' | cut -d= -f1)
$ go build ./... && echo "BUILD OK" && go vet ./... && echo "VET OK" && go test ./... -count=1
BUILD OK
VET OK
ok  	gptrgtry/cmd/regtest	0.586s
ok  	gptrgtry/internal/auth	0.284s
ok  	gptrgtry/internal/browserfp	0.651s
ok  	gptrgtry/internal/fingerprint	0.648s
ok  	gptrgtry/internal/gateway	0.397s
ok  	gptrgtry/internal/httpclient	0.834s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.464s
ok  	gptrgtry/internal/mailbox	1.909s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.617s
ok  	gptrgtry/internal/pool	4.912s
ok  	gptrgtry/internal/pool/authrefresh	0.210s
ok  	gptrgtry/internal/pool/errmap	0.673s
ok  	gptrgtry/internal/pool/imgquota	0.224s
ok  	gptrgtry/internal/pool/sqlite	3.013s
ok  	gptrgtry/internal/prooftoken	0.846s
ok  	gptrgtry/internal/proxy	0.260s
ok  	gptrgtry/internal/register	0.379s
ok  	gptrgtry/internal/sentinel	0.393s
ok  	gptrgtry/internal/so	0.627s
ok  	gptrgtry/internal/totp	0.553s
ok  	gptrgtry/internal/turnstile	0.801s
ok  	gptrgtry/internal/util	0.690s
```

### 2.2 Step 2 红（**预期**：实现还不存在 ⇒ 编译失败）

```console
$ go test ./internal/gateway/ -run 'TestClientAddr|TestDefaultRateLimitKey' -count=1
# gptrgtry/internal/gateway [gptrgtry/internal/gateway.test]
internal\gateway\clientaddr_test.go:21:15: undefined: clientAddr
internal\gateway\clientaddr_test.go:33:16: undefined: clientAddr
internal\gateway\clientaddr_test.go:41:15: undefined: clientAddr
internal\gateway\clientaddr_test.go:55:15: undefined: clientAddr
FAIL	gptrgtry/internal/gateway [build failed]
```

⚠️ **这一步的「红」是「还没有实现」，不是变异自证里说的那种假红**（brief §九 Step 2 明写）。

### 2.3 Step 5 绿（实现后）

```console
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.213s
```

⇒ **P4-1 / P4-2 / P4-3 的既有用例原样绿**（`server_test.go` / `limiter_test.go` / `images_test.go` 一条未改）。

---

## 三、T44.1~T44.5 逐条

```console
$ go test ./internal/gateway/ -count=1 -v -run 'TestClientAddr|TestDefaultRateLimitKey'
=== RUN   TestClientAddrParsesRemoteAddr
--- PASS: TestClientAddrParsesRemoteAddr (0.00s)
=== RUN   TestClientAddrRejectsUnparseableAddr
--- PASS: TestClientAddrRejectsUnparseableAddr (0.00s)
=== RUN   TestClientAddrUnmapsV4Mapped
--- PASS: TestClientAddrUnmapsV4Mapped (0.00s)
=== RUN   TestClientAddrIgnoresForwardedFor
--- PASS: TestClientAddrIgnoresForwardedFor (0.00s)
=== RUN   TestDefaultRateLimitKeyUsesClientAddr
--- PASS: TestDefaultRateLimitKeyUsesClientAddr (0.00s)
PASS
ok  	gptrgtry/internal/gateway	0.230s
```

| 编号 | 用例 | 钉住的行为 | 实跑 |
|---|---|---|---|
| **T44.1** | `TestClientAddrParsesRemoteAddr` | `RemoteAddr="192.0.2.7:5555"` ⇒ `192.0.2.7`，无错 | PASS |
| **T44.2** | `TestClientAddrRejectsUnparseableAddr` | `"not-an-address"` / `"example.com:80"` / `""` / `"192.0.2.1"` **四种每次都报错** | PASS |
| **T44.3** | `TestClientAddrUnmapsV4Mapped` | `"[::ffff:192.0.2.7]:5555"` ⇒ `192.0.2.7`（归一化） | PASS |
| **T44.4** | `TestClientAddrIgnoresForwardedFor` | 带 `X-Forwarded-For` / `X-Real-IP` 仍得 `192.0.2.7`（**不认可伪造的头**） | PASS |
| **T44.5** | `TestDefaultRateLimitKeyUsesClientAddr` | 限流的键：`192.0.2.7` / v4-mapped 也 `192.0.2.7` / `"garbage"` 退回原始串 | PASS |

---

## 四、变异自证（P44-M6 / P44-M10）

### 4.0 协议核对

- 副本在**仓库外**、**不在 `%TEMP%` 底下**：`D:\tmp\p44t1`（`go.mod` + `internal/` 的拷贝，1.7 MB）
  ⇒ Go 工具链在系统临时根下拒绝 `go.mod` 这条坑没踩到；
- **全程没用 `git checkout --`**：还原用的是 `cp` 副本 + `md5sum` 比对；
- 副本与 pristine 副本**用完即删**（末尾 §八有删除记录），**未向仓库提交任何临时文件**。

### 4.1 P44-M6 —— `clientAddr` 认 `X-Forwarded-For`

**锚点命中次数（打变异前）**：

```console
$ grep -c 'host, _, err := net\.SplitHostPort(r\.RemoteAddr)' internal/gateway/clientaddr.go
1        # 仓库里的文件
1        # 副本里的文件
```

⇒ **= 1**（≠ 1 就该中止），继续。

**打上的变异**（副本上，锚点行保留，在其后插入「先读 XFF」）：

```go
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, errNoClientAddr
	}
	// ⚠️ 变异 P44-M6:clientAddr 认 X-Forwarded-For。
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		host = xff
	}
	addr, err := netip.ParseAddr(host)
```

**变异后的真实输出**：

```console
$ cd /d/tmp/p44t1 && go test ./internal/gateway/ -count=1
--- FAIL: TestClientAddrIgnoresForwardedFor (0.00s)
    clientaddr_test.go:60: 带 XFF 的请求地址 = "10.0.0.1",想要 "192.0.2.7"(不该认可伪造的头)
FAIL
FAIL	gptrgtry/internal/gateway	0.405s

$ md5sum internal/gateway/clientaddr.go
249384410f360a1e2591260088475dbc *internal/gateway/clientaddr.go
```

⇒ **红因是断言失败**（`t.Fatalf`），**不是编译失败、不是 panic**；打红的是 **T44.4**。

**还原（pristine 副本 `cp` 回去 + md5 比对）**：

```console
$ cp /d/tmp/p44t1_pristine/clientaddr.go internal/gateway/clientaddr.go
$ md5sum internal/gateway/clientaddr.go
acd6063e15ea8c5e464e64df58f323a3 *internal/gateway/clientaddr.go
$ md5sum /d/tmp/p44t1_pristine/clientaddr.go
acd6063e15ea8c5e464e64df58f323a3 */d/tmp/p44t1_pristine/clientaddr.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.426s
```

⇒ **md5 逐字节一致**，还原后**全绿**。

### 4.2 P44-M10 —— 去掉 v4-mapped 归一化

**锚点命中次数（打变异前）**：

```console
$ grep -c 'return addr\.Unmap(), nil' internal/gateway/clientaddr.go
1        # 仓库里的文件
1        # 副本里的文件
```

⇒ **= 1**，继续。

**打上的变异**（副本上）：

```go
	// ⚠️ 变异 P44-M10:去掉 v4-mapped 归一化。
	return addr, nil
```

**变异后的真实输出**：

```console
$ cd /d/tmp/p44t1 && go test ./internal/gateway/ -count=1
--- FAIL: TestClientAddrUnmapsV4Mapped (0.00s)
    clientaddr_test.go:46: v4-mapped 地址 = "::ffff:192.0.2.7",想要 "192.0.2.7"
--- FAIL: TestDefaultRateLimitKeyUsesClientAddr (0.00s)
    clientaddr_test.go:70: v4-mapped 的限流键 = "::ffff:192.0.2.7",想要 "192.0.2.7"
FAIL
FAIL	gptrgtry/internal/gateway	0.311s

$ md5sum internal/gateway/clientaddr.go
cd3a45cf24f67b9a03979582a6c1018e *internal/gateway/clientaddr.go
```

⇒ **红因是断言失败**（两条 `t.Fatalf`），**不是编译失败、不是 panic**；
打红的是 **T44.3** 与 **T44.5**（**连带**：限流的键也不归一化了 —— 与卡片 §六 预期一致）。

**还原（pristine 副本 `cp` 回去 + md5 比对）**：

```console
$ cp /d/tmp/p44t1_pristine/clientaddr.go internal/gateway/clientaddr.go
$ md5sum internal/gateway/clientaddr.go
acd6063e15ea8c5e464e64df58f323a3 *internal/gateway/clientaddr.go
$ md5sum /d/tmp/p44t1_pristine/clientaddr.go
acd6063e15ea8c5e464e64df58f323a3 */d/tmp/p44t1_pristine/clientaddr.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.461s
```

⇒ **md5 逐字节一致**，还原后**全绿**；副本里随后又跑了 `go vet ./...` 与 `go test ./... -count=1`，也全绿。

### 4.3 汇总

| 变异 | 锚点命中 | 红的方式 | 实测打红的用例 | 还原后 |
|---|---|---|---|---|
| **P44-M6** | **1** | **断言失败** | T44.4 | md5 一致（`acd6063e…`），全绿 |
| **P44-M10** | **1** | **断言失败** | T44.3 / T44.5（连带） | md5 一致（`acd6063e…`），全绿 |

⇒ **2/2 真红**，硬约束「红因必须是断言失败」满足。

---

## 五、build · vet · test 的真实输出（提交后在仓库工作区实跑）

```console
$ unset $(env | grep -i '^OPENAI' | cut -d= -f1)
$ go build ./...
(无输出 = 通过)
$ go vet ./...
(无输出 = 通过)
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.553s
ok  	gptrgtry/internal/auth	0.330s
ok  	gptrgtry/internal/browserfp	0.646s
ok  	gptrgtry/internal/fingerprint	0.653s
ok  	gptrgtry/internal/gateway	0.384s
ok  	gptrgtry/internal/httpclient	0.865s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.443s
ok  	gptrgtry/internal/mailbox	1.817s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.601s
ok  	gptrgtry/internal/pool	4.763s
ok  	gptrgtry/internal/pool/authrefresh	0.226s
ok  	gptrgtry/internal/pool/errmap	0.594s
ok  	gptrgtry/internal/pool/imgquota	0.215s
ok  	gptrgtry/internal/pool/sqlite	2.976s
ok  	gptrgtry/internal/prooftoken	0.696s
ok  	gptrgtry/internal/proxy	0.230s
ok  	gptrgtry/internal/register	0.320s
ok  	gptrgtry/internal/sentinel	0.298s
ok  	gptrgtry/internal/so	0.526s
ok  	gptrgtry/internal/totp	0.502s
ok  	gptrgtry/internal/turnstile	0.768s
ok  	gptrgtry/internal/util	0.626s
```

⚠️ **跑测试前已 `unset` 掉所有 `OPENAI_*` 环境变量**（本会话里本来就没有 `OPENAI_*`，
但仍然显式剥了）⇒ **不会**真的去 `auth.openai.com` 换 token、把运营的号轮换掉。

---

## 六、索引版 gofmt 的真实输出

```console
$ git show :internal/gateway/clientaddr.go      | gofmt -d
$ git show :internal/gateway/clientaddr_test.go | gofmt -d
$ git show :internal/gateway/limiter.go          | gofmt -d
(以上三处均无输出 = 干净)
```

⚠️ **没有对全仓库跑 `gofmt -w`**。

---

## 七、约束自查

| 约束 | 自查结果 |
|---|---|
| 只许动三个文件 | ✅ commit `0eb1bce` = `3 files changed, 113 insertions(+), 3 deletions(-)`，只有 `clientaddr.go`(A) / `clientaddr_test.go`(A) / `limiter.go`(M) |
| `server.go` 一行未改 | ✅ `git show --stat HEAD` 里没有它 |
| `whitelist.go` / `whitelist_test.go` 不许创建 | ✅ **没创建**（那是 Task 2 的） |
| `openai.go` 不许动 | ✅ 未出现在 commit 里 |
| 既有用例一条不许改 | ✅ `server_test.go` / `limiter_test.go` / `images_test.go` 均未出现在 commit 里；T43.x 原样绿 |
| `go.mod` / `go.sum` 不许改 | ✅ 未出现在 commit 里；`net/netip` 是标准库，**没引入新依赖** |
| 真实凭据只走 env / CLI | ✅ 代码/测试/提交里只有 `192.0.2.7` / `10.0.0.1` / `example.com` 这类**占位地址**与 `tok_*` 风格的**占位标识**；**无邮箱、密码、token、TOTP 密钥、代理口令** |
| 测试全部离线 | ✅ 全部用 `httptest.NewRequest` / `httptest.NewRecorder`；**不访问** `chatgpt.com` / `auth.openai.com` 或任何真实域名 |
| 不实现短信验证码 / 不批量注册 / 不反复登录 | ✅ 本 Task 与这些无关，一行没碰 |
| 不改写 git 历史 / 不 push | ✅ 只做了一次普通 commit，**没 push**、没 rebase/reset/amend |
| 临时探针用完即删、不提交 | ✅ 副本 `D:\tmp\p44t1`、pristine 副本 `D:\tmp\p44t1_pristine`、比对脚本 `D:\tmp\p44t1_cmp.py`、提交信息文件 `D:\tmp\p44t1_msg.txt` **全部已删**；**未提交任何临时文件** |
| 变异自证协议 | ✅ 仓库外副本 + 不在 `%TEMP%` 底下 + 先打印锚点命中次数（=1）+ 断言失败才算真红 + `cp` 回 pristine + md5 比对 + **全程没用 `git checkout --`** |
| 提交信息末尾带 `Co-Authored-By` | ✅ 已带 `Co-Authored-By: Claude Code <noreply@anthropic.com>` |
| 提交用显式 pathspec | ✅ `git commit -F <msgfile> -- internal/gateway/clientaddr.go internal/gateway/clientaddr_test.go internal/gateway/limiter.go`；**从未 `git add -A` / `git add .`** |
| 不改卡片状态字段 / `status.json` / `README.md` | ✅ **一律没动**（`git show --stat HEAD` 可证） |
| `core.autocrlf=true` ⇒ 验格式看索引 | ✅ §六 用 `git show :<file> \| gofmt -d` |
| 注释中文、句号全角、逗号等半角 | ✅ 照抄 brief §6.1/§6.2/§7.2 的原文（该原文即符合仓库既有风格） |
| 错误信息不回显凭据 | ✅ `errNoClientAddr` 的文本只有「认不出客户端地址」，**不回显 IP、不回显任何凭据**；`clientAddr` 解析失败时**丢弃**原始串（只返回哨兵错误） |
| 完工前 build·vet·test 全绿才提交 | ✅ §五（在提交后、提交前各跑过一次，均全绿） |

---

## 八、顾虑清单

1. **`defaultRateLimitKey` 的返回值语义变了一处（有意）** —— v4-mapped 地址现在**归一化**了
   （`::ffff:1.2.3.4` ⇒ `1.2.3.4`）。⇒ **P4-3 的限流桶键在 v4-mapped 场景下会与改前不同**
   （改前是 `::ffff:1.2.3.4`，改后是 `1.2.3.4`）。这是 brief §九「Produces」明写的变化，
   且是**正确**的（同一个客户端不该占两个桶）；T43.x 无一条涉及 v4-mapped ⇒ 既有语义未受影响。
   **但**如果线上已有按 `::ffff:…` 建的桶，进程重启后桶键会变（桶是内存态，重启即清空）⇒ **无残留风险**。
2. **限流对「认不出客户端地址」仍是 fail-open**（退回 `r.RemoteAddr`）—— 这是 brief §二 L11 明写的
   「限流的既有行为不许变」；Task 2 的白名单对同一情形是 **fail-closed（403）**。
   ⇒ 两边**故意不同**，Task 2 接线时别把限流那侧也改成 fail-closed。
3. **`errNoClientAddr` 目前在本包内还没有第二个使用者**（Task 2 的 `defaultWhitelistKey` 才会用）⇒
   `go vet` 不报「未使用的变量」（包级 `var` 允许未使用），但 **Task 2 若最终不采用它**，
   就该把它删掉，别留一个死变量。
4. **本 Task 没有白名单本体**（`whitelist.go` / `whitelist_test.go` 是 Task 2 的）⇒
   `clientAddr` 目前只有限流一个调用方；Task 2 落地前它就是「为白名单预留的唯一解析点」。
5. **`go test ./...` 里 `internal/mailbox` 等包耗时较长**（~1.8s），但**全绿**；
   本次改动**没有触碰**那些包。
6. **卡片 §六 的表里 P44-M6 还列了「T44.16」** —— T44.16 是 Task 2 的用例
   （`TestWhitelistIgnoresForwardedFor`），**本 Task 不存在**；Task 1 侧只打红了 T44.4（预期）。
7. **`git status` 干净** —— 提交前工作区里 `docs/orchestration/logs/2026-12-03.md` 与
   `docs/orchestration/status.json` 曾是「已修改」状态（协调方在写），提交后已由协调方提交；
   **本 Task 一个字都没碰这两个文件**。

---

## 九、临时物清理记录

```console
$ rm -rf /d/tmp/p44t1 /d/tmp/p44t1_pristine     # 变异副本 + pristine 副本
$ rm -f  /d/tmp/p44t1_cmp.py                   # 逐字比对脚本
$ rm -f  /d/tmp/p44t1_msg.txt                  # 提交信息文件
```

⇒ 四个临时物**全部删除**，仓库里**一个字节都没留下**。

---

## 十、交接给 Task 2 的东西

- `clientAddr(r *http.Request) (netip.Addr, error)` —— **Task 2 直接调用**（`defaultWhitelistKey` 的实现）；
- `errNoClientAddr` —— 判定失败时的哨兵错误（**fail-closed ⇒ 403**）；
- `clientAddr` **只认 `RemoteAddr`、不认可伪造的头** ⇒ Task 2 的白名单**不会**被 XFF 绕过（T44.16 会钉住）；
- v4-mapped 已归一化 ⇒ 白名单条目用 v4 写法（`192.0.2.0/24`）就能同时覆盖 `192.0.2.7` 与 `[::ffff:192.0.2.7]`（T44.18 会钉住）。

---

# 修复轮 1（Task 1）—— 退化分支的桶键、IPv6 zone、两条新变异

- **执行者**：实施者 subagent（Task 1 的原实施者，修复轮 1 / 5）
- **commit**：`bcf0355` —— `fix(gateway): 退化分支的桶键去掉源端口 + 去掉 IPv6 zone(修复轮 1)`
- **需求书**：`.superpowers/sdd/2026-12-03-p4-4-ip-whitelist/task-1-fix1-brief.md`
- **依据**：**订正后的方案** `3e652f6`（`docs/superpowers/plans/2026-12-03-p4-4-ip-whitelist.md` 已订正）
- **状态**：**DONE**

> ⚠️ **根因不在第一轮的实现里** —— 当时是**照抄方案**的，是**方案自己的参考实现**有问题。
> 本轮**照订正后的方案**改。

## 十一、一句话结论

| 项 | 判定 | 关键证据 |
|---|---|---|
| 必修 1（Important）退化分支带端口 | **已修** | 新增 `clientHost(r)`；退化分支改用它 ⇒ `example.com:1234` 与 `example.com:5678` 的桶键**都是** `example.com`（T44.5 钉住） |
| 必修 2（Important）IPv6 zone | **已修** | `clientAddr` 里加 `addr = addr.WithZone("")` ⇒ `fe80::1%eth0` ⇒ `fe80::1`（T44.1 钉住） |
| 次要 3 `errNoClientAddr` 身份 | **已钉住** | T44.2 加 `errors.Is(err, errNoClientAddr)` 断言（四种坏地址逐个验） |
| 次要 4 缺纯 IPv6 用例 | **已补** | T44.1 加 `[2001:db8::1]:443`（纯 v6）与 `[fe80::1%eth0]:443`（带 zone）两条 |
| 次要 5 P44-M6 锚点不完整 | **已按订正锚点跑** | 用**整块四行**锚点 ⇒ **没有编译失败**，红因是断言失败 |
| 代码是否照抄订正后的方案 | **逐字一致** | 程序化比对：§2.1 `clientaddr.go` **IDENTICAL**、§2.2 `defaultRateLimitKey` **IDENTICAL**、§2.3 `clientaddr_test.go` **IDENTICAL** |
| 变异自证 | **3/3 真红** | P44-M6 / P44-M13 / P44-M14：锚点命中数**全 = 1**、红因**全是断言失败**（**无编译失败、无 panic**）、pristine 副本 `cp` 回去后 **md5 逐字节一致**、还原后全绿 |
| 全量 | **全绿** | `go build ./...` / `go vet ./...` 无输出；`go test ./... -count=1` **22 个包全绿** |
| 格式 | **干净** | 索引版 `git show :<file> \| gofmt -d` 三处**均无输出** |
| 范围纪律 | **合规** | commit `bcf0355` **只含三个文件**（+53 / -4）；`server.go` / `openai.go` / 既有测试 / `go.mod` 一律未动；**没建 `whitelist.go`** |

## 十二、改了什么

### 12.1 `internal/gateway/clientaddr.go`（+18 行）

**必修 2**：返回前加 `addr = addr.WithZone("")`：

```go
	// ⚠️ **去掉 zone** —— zone 是本地网卡的名字,不是客户端身份的一部分;
	// 留着它 ⇒ netip.Prefix.Contains 对带 zone 的地址**恒为 false**
	// ⇒ 白名单会把走 link-local 的 v6 客户端**误判成 403**。
	addr = addr.WithZone("")
```

**新增 `clientHost(r)`**（必修 1 的配套）：

```go
func clientHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
```

⚠️ **口径与 P4-3 落地前的 `defaultRateLimitKey` 逐字一致** —— 那时也是
`net.SplitHostPort` 取 host ⇒ **端口被丢掉**。

### 12.2 `internal/gateway/limiter.go`（一处）

```diff
 func defaultRateLimitKey(r *http.Request) string {
 	addr, err := clientAddr(r)
 	if err != nil {
-		// ⚠️ **认不出地址就用原始串当 key** —— 限流是 fail-open 的,
-		// 行为与 P4-3 落地前一致(退化成「一坨共享一个桶」)。
-		return r.RemoteAddr
+		// ⚠️ **认不出地址就用「不带端口的 host」当 key** —— 与 P4-3 落地前逐字同口径:
+		// 退化成一个**共享**的桶(而不是「每个源端口一个桶」—— 那会被绕开)。
+		return clientHost(r)
 	}
 	return addr.String()
 }
```

⚠️ `limiter.go` 的其余部分**一个字都没动**；**`"net"` 导入没有加回来**
（`net.SplitHostPort` 现在在 `clientaddr.go` 里）。

### 12.3 `internal/gateway/clientaddr_test.go`（三处加严）

| 用例 | 加了什么 |
|---|---|
| **T44.1** | ① **纯 IPv6**：`[2001:db8::1]:443` ⇒ `2001:db8::1`；② **带 zone**：`[fe80::1%eth0]:443` ⇒ `fe80::1`（**zone 必须被去掉**） |
| **T44.2** | 每个坏地址加 `errors.Is(err, errNoClientAddr)` 断言（**钉住哨兵错误的身份** —— Task 2 的 fail-closed 分支靠它区分「认不出地址」） |
| **T44.5** | ① `example.com:1234` ⇒ 键 `example.com`（**不带端口**）；② `example.com:5678` ⇒ 键 `example.com` ⇒ **同主机不同端口 ⇒ 同一个桶** |

## 十三、红 → 绿（真实输出）

本轮是**修复轮**：实现前既有代码已存在 ⇒ 没有「先红后绿」的 TDD 循环，
而是**三条新断言在实现前会红**。下面是**实现后**的实跑：

```console
$ unset $(env | grep -i '^OPENAI' | cut -d= -f1)
$ go test ./internal/gateway/ -count=1 -v -run 'TestClientAddr|TestDefaultRateLimitKey'
=== RUN   TestClientAddrParsesRemoteAddr
--- PASS: TestClientAddrParsesRemoteAddr (0.00s)
=== RUN   TestClientAddrRejectsUnparseableAddr
--- PASS: TestClientAddrRejectsUnparseableAddr (0.00s)
=== RUN   TestClientAddrUnmapsV4Mapped
--- PASS: TestClientAddrUnmapsV4Mapped (0.00s)
=== RUN   TestClientAddrIgnoresForwardedFor
--- PASS: TestClientAddrIgnoresForwardedFor (0.00s)
=== RUN   TestDefaultRateLimitKeyUsesClientAddr
--- PASS: TestDefaultRateLimitKeyUsesClientAddr (0.00s)
PASS
ok  	gptrgtry/internal/gateway	0.208s
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.383s
```

⇒ **P4-1 / P4-2 / P4-3 的既有用例原样绿**（既有测试一条未改）。

**「三条新断言在实现前会红」的证据** = 下面的变异自证：
P44-M13（去掉端口 ⇒ T44.5 红）、P44-M14（保留 zone ⇒ T44.1 红）、
P44-M6（认 XFF ⇒ T44.4 红）。

## 十四、变异自证（本轮三条：P44-M6 / P44-M13 / P44-M14）

### 14.0 协议核对

- 副本在**仓库外**、**不在 `%TEMP%` 底下**：`D:\tmp\p44f1`（`go.mod` + `internal/` 的拷贝）
  ⇒ Go 工具链在系统临时根下拒绝 `go.mod` 这条坑没踩到；
- **全程没用 `git checkout --`**：还原用的是 `cp` pristine 副本 + `md5sum` 比对；
- 锚点命中次数用**精确子串计数**（多行锚点按整块计）⇒ 命中数 ≠ 1 时脚本 `exit 3` 中止；
- 副本 / pristine 副本 / 锚点文件 / 脚本**用完即删**（§十七），**未向仓库提交任何临时文件**。

### 14.1 P44-M6 —— `clientAddr` 认 `X-Forwarded-For`（**用订正后的「整块四行」锚点**）

**锚点命中次数（打变异前）**：

```console
$ python p44f1_mut.py count <repo>/internal/gateway/clientaddr.go p44f1_anchor/m6_anchor.txt
anchor hits = 1
$ python p44f1_mut.py count /d/tmp/p44f1/internal/gateway/clientaddr.go p44f1_anchor/m6_anchor.txt
anchor hits = 1
```

⇒ **= 1**（≠ 1 就该中止），继续。

**打上的变异（整块四行 ⇒ 整块七行）**：

```go
	host := r.Header.Get("X-Forwarded-For")
	if host == "" {
		h, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return netip.Addr{}, errNoClientAddr
		}
		host = h
	}
```

**变异后的真实输出**：

```console
$ cd /d/tmp/p44f1 && go test ./internal/gateway/ -count=1
--- FAIL: TestClientAddrIgnoresForwardedFor (0.00s)
    clientaddr_test.go:83: 带 XFF 的请求地址 = "10.0.0.1",想要 "192.0.2.7"(不该认可伪造的头)
FAIL
FAIL	gptrgtry/internal/gateway	0.274s

$ md5sum internal/gateway/clientaddr.go
ac6fa275722802fdbbc0ccceb89b2324 *internal/gateway/clientaddr.go
```

⇒ **红因是断言失败**（`t.Fatalf`），**不是编译失败、不是 panic**；打红的是 **T44.4**。
⇒ **订正后的整块锚点是必需的**：只换第一行会留下 `err` 未定义 ⇒ 编译失败 = 假红。

**还原（pristine 副本 `cp` 回去 + md5 比对）**：

```console
$ cp /d/tmp/p44f1_pristine/clientaddr.go internal/gateway/clientaddr.go
$ md5sum internal/gateway/clientaddr.go
4ee0802233e152df5c176bdd7c4d283b *internal/gateway/clientaddr.go
$ md5sum /d/tmp/p44f1_pristine/clientaddr.go
4ee0802233e152df5c176bdd7c4d283b */d/tmp/p44f1_pristine/clientaddr.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.429s
```

⇒ **md5 逐字节一致**，还原后**全绿**。

### 14.2 P44-M13 —— 退化分支把源端口带上

**锚点命中次数（打变异前）**：

```console
$ python p44f1_mut.py count <repo>/internal/gateway/limiter.go p44f1_anchor/m13_anchor.txt
anchor hits = 1
$ python p44f1_mut.py count /d/tmp/p44f1/internal/gateway/limiter.go p44f1_anchor/m13_anchor.txt
anchor hits = 1
```

**打上的变异**：

```go
		return r.RemoteAddr      // 原来是: return clientHost(r)
```

**变异后的真实输出**：

```console
$ cd /d/tmp/p44f1 && go test ./internal/gateway/ -count=1
--- FAIL: TestDefaultRateLimitKeyUsesClientAddr (0.00s)
    clientaddr_test.go:101: 主机名地址的限流键 = "example.com:1234",想要不带端口的 "example.com"
FAIL
FAIL	gptrgtry/internal/gateway	0.312s

$ md5sum internal/gateway/limiter.go
95077f7c38608e339919f5fba5d77acf *internal/gateway/limiter.go
```

⇒ **红因是断言失败**，**不是编译失败、不是 panic**；打红的是 **T44.5**
（正是协调方探针实测的那条：同主机不同端口 ⇒ 键不同 ⇒ per-key 限流被绕开）。

**还原（pristine 副本 `cp` 回去 + md5 比对）**：

```console
$ cp /d/tmp/p44f1_pristine/limiter.go internal/gateway/limiter.go
$ md5sum internal/gateway/limiter.go
c426ccf4f0466edd33113ea170b7c8cc *internal/gateway/limiter.go
$ md5sum /d/tmp/p44f1_pristine/limiter.go
c426ccf4f0466edd33113ea170b7c8cc */d/tmp/p44f1_pristine/limiter.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.437s
```

⇒ **md5 逐字节一致**，还原后**全绿**。

### 14.3 P44-M14 —— 不退掉 IPv6 zone

**锚点命中次数（打变异前）**：

```console
$ python p44f1_mut.py count <repo>/internal/gateway/clientaddr.go p44f1_anchor/m14_anchor.txt
anchor hits = 1
$ python p44f1_mut.py count /d/tmp/p44f1/internal/gateway/clientaddr.go p44f1_anchor/m14_anchor.txt
anchor hits = 1
```

**打上的变异**：

```go
	addr = addr.WithZone(addr.Zone())   // 原来是: addr = addr.WithZone("")
```

**变异后的真实输出**：

```console
$ cd /d/tmp/p44f1 && go test ./internal/gateway/ -count=1
--- FAIL: TestClientAddrParsesRemoteAddr (0.00s)
    clientaddr_test.go:44: 带 zone 的地址 = "fe80::1%eth0",想要 "fe80::1"(zone 必须被去掉)
FAIL
FAIL	gptrgtry/internal/gateway	0.280s

$ md5sum internal/gateway/clientaddr.go
86832308e44d9f7ba9739834844c67d6 *internal/gateway/clientaddr.go
```

⇒ **红因是断言失败**，**不是编译失败、不是 panic**；打红的是 **T44.1**。

**还原（pristine 副本 `cp` 回去 + md5 比对）**：

```console
$ cp /d/tmp/p44f1_pristine/clientaddr.go internal/gateway/clientaddr.go
$ md5sum internal/gateway/clientaddr.go
4ee0802233e152df5c176bdd7c4d283b *internal/gateway/clientaddr.go
$ md5sum /d/tmp/p44f1_pristine/clientaddr.go
4ee0802233e152df5c176bdd7c4d283b */d/tmp/p44f1_pristine/clientaddr.go
$ go test ./internal/gateway/ -count=1
ok  	gptrgtry/internal/gateway	0.417s
```

⇒ **md5 逐字节一致**，还原后**全绿**；副本里随后又跑了 `go vet ./...` 与 `go test ./... -count=1`，也全绿。

### 14.4 汇总

| 变异 | 锚点命中 | 红的方式 | 实测打红的用例 | 变异后 md5 | 还原后 md5 | 还原后 |
|---|---|---|---|---|---|---|
| **P44-M6**（订正后的整块锚点） | **1** | **断言失败** | T44.4 | `ac6fa275…` | `4ee08022…` **一致** | 全绿 |
| **P44-M13** | **1** | **断言失败** | T44.5 | `95077f7c…` | `c426ccf4…` **一致** | 全绿 |
| **P44-M14** | **1** | **断言失败** | T44.1 | `86832308…` | `4ee08022…` **一致** | 全绿 |

⇒ **3/3 真红**，硬约束「红因必须是断言失败」满足；**全程没有 `git checkout --`**。

## 十五、build · vet · test 的真实输出

```console
$ unset $(env | grep -i '^OPENAI' | cut -d= -f1)
$ go build ./...
(无输出 = 通过)
$ go vet ./...
(无输出 = 通过)
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.615s
ok  	gptrgtry/internal/auth	0.310s
ok  	gptrgtry/internal/browserfp	0.658s
ok  	gptrgtry/internal/fingerprint	0.639s
ok  	gptrgtry/internal/gateway	0.383s
ok  	gptrgtry/internal/httpclient	0.812s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.466s
ok  	gptrgtry/internal/mailbox	1.390s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.600s
ok  	gptrgtry/internal/pool	4.921s
ok  	gptrgtry/internal/pool/authrefresh	0.212s
ok  	gptrgtry/internal/pool/errmap	0.642s
ok  	gptrgtry/internal/pool/imgquota	0.209s
ok  	gptrgtry/internal/pool/sqlite	2.939s
ok  	gptrgtry/internal/prooftoken	0.728s
ok  	gptrgtry/internal/proxy	0.216s
ok  	gptrgtry/internal/register	0.300s
ok  	gptrgtry/internal/sentinel	0.328s
ok  	gptrgtry/internal/so	0.488s
ok  	gptrgtry/internal/totp	0.473s
ok  	gptrgtry/internal/turnstile	0.806s
ok  	gptrgtry/internal/util	0.605s
```

⚠️ **跑测试前已 `unset` 掉所有 `OPENAI_*` 环境变量** ⇒ **不会**真的去 `auth.openai.com` 换 token。

## 十六、索引版 gofmt 的真实输出

```console
$ git show :internal/gateway/clientaddr.go      | gofmt -d
$ git show :internal/gateway/clientaddr_test.go | gofmt -d
$ git show :internal/gateway/limiter.go          | gofmt -d
(以上三处均无输出 = 干净)
```

⚠️ **没有对全仓库跑 `gofmt -w`**。

## 十七、约束自查（修复轮 1）

| 约束 | 自查结果 |
|---|---|
| 只许动三个文件 | ✅ commit `bcf0355` = `3 files changed, 53 insertions(+), 4 deletions(-)`，只有 `clientaddr.go` / `clientaddr_test.go` / `limiter.go` |
| 不许建 `whitelist.go`（Task 2 的） | ✅ **没建** |
| `server.go` / `openai.go` / 既有测试 / `go.mod` 不许改 | ✅ 一律**未出现在 commit 里**；既有用例原样绿 |
| 真实凭据只走 env / CLI | ✅ 新增代码里只有 `example.com` / `fe80::1%eth0` / `2001:db8::1` 这类**占位地址**；**无邮箱、密码、token、TOTP 密钥、代理口令** |
| 测试全部离线 | ✅ 仍全部是 `httptest` 造请求；**不访问**任何真实域名 |
| 不改写 git 历史 / 不 push | ✅ 普通 commit；**没 push**、没 rebase/reset/amend |
| 临时探针用完即删、不提交 | ✅ 副本 `D:\tmp\p44f1`、pristine `D:\tmp\p44f1_pristine`、锚点目录 `D:\tmp\p44f1_anchor`、脚本 `p44f1_mut.py` / `p44f1_make_anchor.py` / `p44f1_fix1_cmp.py`、msg 文件 —— **全部已删**；**未提交任何临时文件**（`D:\tmp` 下其余 `p44*` 是协调方的，**未动**） |
| 变异自证协议 | ✅ 仓库外副本 + 不在 `%TEMP%` 底下 + 先打印锚点命中次数（=1）+ 断言失败才算真红 + `cp` 回 pristine + md5 比对 + **全程没用 `git checkout --`** |
| 提交信息末尾带 `Co-Authored-By` | ✅ 已带 `Co-Authored-By: Claude Code <noreply@anthropic.com>` |
| 提交用显式 pathspec | ✅ `git commit -F <msgfile> -- internal/gateway/clientaddr.go internal/gateway/clientaddr_test.go internal/gateway/limiter.go`；**从未 `git add -A` / `git add .`** |
| 不改卡片状态字段 / `status.json` / `README.md` | ✅ **一律没动**（`git show --stat bcf0355` 可证） |
| `core.autocrlf=true` ⇒ 验格式看索引 | ✅ §十六 用 `git show :<file> \| gofmt -d` |
| 注释中文、句号全角、逗号等半角 | ✅ 照抄订正后的 brief §2.1 / §2.2 / §2.3 原文 |
| 错误信息不回显凭据 / IP | ✅ `errNoClientAddr` 文本只有「认不出客户端地址」；`clientAddr` 解析失败**丢弃**原始串；`clientHost` 失败时才回退整串 `RemoteAddr`（那是**桶键**，不是对外响应文本） |

## 十八、顾虑清单（修复轮 1）

1. **`clientHost` 的退化语义是「共享一个桶」** —— 认不出 IP 时**所有**这类客户端共用一个桶
   ⇒ **过严**（一个坏客户端能拖慢所有人）但**不可绕开**。
   ⚠️ 这是 brief 明确要的取舍（「宁可过严,不可放过」）；若将来发现这类请求量大，
   要改的是**判定口径**（比如直接拒绝），不是把端口加回去。
2. **`clientHost` 对「连 host:port 都切不开」的地址**（如 `"garbage"`）**原样返回整串**
   ⇒ 那种地址**仍然带不了端口**（本来就没有），但**理论上**一个形如 `x:y` 却切不开的串
   会保留原样。Go 的 `net.SplitHostPort` 对 `"garbage"` 报错 ⇒ 返回整串 `"garbage"`（与 P4-3 落地前一致）。
3. **`clientHost` 在本包内目前只有 `defaultRateLimitKey` 一个使用者** —— Task 2 若要用它
   （例如白名单对「认不出 IP」也做退化判定），那是**加引用**，不是**改语义**。
4. **IPv6 zone 被去掉的副作用**：link-local 地址（`fe80::1%eth0`）在不同网卡上会**折叠成同一个键**
   （zone 抹掉后都是 `fe80::1`）。⇒ 白名单按 v6 精确地址匹配时，**不同网卡上的同地址 link-local 客户端会被当成同一个**。
   这与「zone 不是客户端身份」的判断一致（zone 是**本地**网卡名，不是远端身份），但**值得 Task 2 知悉**。
5. **P44-M6 的锚点订正只在 brief/方案里** —— 本轮按**订正后的整块四行**跑（真红、非假红）。
   ⚠️ **Task 2 若还要跑 P44-M6**，必须用**同一个整块锚点**（卡片 §六 已订正）。
6. **`errNoClientAddr` 现在被 T44.2 用 `errors.Is` 钉住了** ⇒ 它不再是无主的包级变量；
   Task 2 直接用 `errors.Is(err, errNoClientAddr)` 判定「认不出地址」即可。

## 十九、临时物清理记录（修复轮 1）

```console
$ rm -rf /d/tmp/p44f1 /d/tmp/p44f1_pristine /d/tmp/p44f1_anchor
$ rm -f  /d/tmp/p44f1_mut.py /d/tmp/p44f1_make_anchor.py /d/tmp/p44f1_fix1_cmp.py /d/tmp/p44f1_msg.txt
```

⇒ 临时物**全部删除**，仓库里**一个字节都没留下**。

