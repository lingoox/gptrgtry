# P5-1 Task 1 · 修复轮 1/5 报告 —— 两条 Important（I-1 / I-2）

- 卡片：`docs/orchestration/tasks/P5-1.md`
- brief：`.superpowers/sdd/2026-12-03-p5-1-node-registration-health/task-1-fix1-brief.md`
- 评审报告：`docs/orchestration/reports/P5-1-task1-review.md`（提交 `3143b25`）
- 派发时 HEAD：`4d1afc9`
- 实现者：Task 1 实现者（Claude Code）
- 状态：**DONE**
- 提交：**`77e43be`** —— `fix(control): 主控加请求体上限 + 补心跳路径的 node_id!=caller 覆盖`（2 files changed, 100 insertions(+), 3 deletions(-)）

---

## 0 · 本轮改动的文件（**只有 brief 允许的两个**）

| 文件 | 改了什么 |
|---|---|
| `internal/control/master/server.go` | 照抄**订正后的方案 §3.3 全文**（含 `maxBodyBytes` + 两处 `http.MaxBytesReader`）；其余与上一版逐字一致 |
| `internal/control/master/server_test.go` | 新增 1 条心跳冒充子用例 + `TestServerBodyTooLarge` + 辅助函数 `postRaw` + 占位密钥 `testSecretB` |

**没有动**：`internal/control/protocol.go`、`internal/control/master/registry.go`、
`internal/control/master/registry_test.go`、`internal/pool`、`internal/token`、`internal/usage`、
`internal/gateway`、`cmd/**`、`config/**`、卡片 `docs/orchestration/tasks/P5-1.md`
（`git diff --stat` 只列出 `server.go` 与 `server_test.go` 两个文件）。
⚠️ `docs/orchestration/logs/2026-12-03.md` 的未提交改动是**协调方轮次日志**，不是我的改动，**未提交**。

---

## 1 · I-2（请求体大小上限）—— 改法与改完后的 `file:line`

**改法**：按协调方**订正后的方案 §3.3** 逐字抄（`server.go` 全文替换，diff 见下）。

| 位置 | 改完后的 `file:line` | 内容 |
|---|---|---|
| 常量 | `internal/control/master/server.go:13-18` | `const maxBodyBytes = 1 << 20`（1 MiB）+ 注释说明「单点故障放大成全网故障」 |
| 注册路径 | `internal/control/master/server.go:82` | `r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)`（**解码前**限流） |
| 心跳路径 | `internal/control/master/server.go:112` | 同上 |
| 错误文本 | `internal/control/master/server.go:85` / `:115` | 「请求体不是合法的 JSON **或超过大小上限**」⇒ 超限与非法 JSON 同走 400 |

```diff
+// maxBodyBytes 是请求体的上限(1 MiB)。
+const maxBodyBytes = 1 << 20
@@ func (s *Server) handleRegister(...)
+	// ⚠️ **先卡住请求体大小** —— 解码前限流,超大 body 直接 400,不许进内存。
+	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
 	var req control.RegisterRequest
 	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
-		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体不是合法的 JSON"})
+		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请求体不是合法的 JSON 或超过大小上限"})
@@ func (s *Server) handleHeartbeat(...)
+	// ⚠️ **先卡住请求体大小** —— 同注册路径。
+	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
```

**测试**：`internal/control/master/server_test.go:413` `TestServerBodyTooLarge`（3 个子用例）
- `注册:超大 body ⇒ 400`
- `心跳:超大 body ⇒ 400`
- `正常大小的 body 仍然 200(别把上限卡死)`

⚠️ **超大 body 用的是「合法 JSON」**（`{"node_id":"node-a","session_id":"sess-1","addr":"aaa…"}`，总长 > 1 MiB）。
理由：若用非法 JSON，去掉上限后它**照样 400** ⇒ 这条测试就测不出上限有没有生效（假绿）。
用合法 JSON 时，去掉上限 ⇒ 请求会**被接受（200）** ⇒ 测试立刻红（见 §4 的bonus变异实测）。

---

## 2 · I-1（心跳路径的 `node_id != caller ⇒ 403` 零覆盖）—— 改法与 `file:line`

**改法**：在 `TestServerAuth` 里补一条**心跳**子用例（`server_test.go:126`）：

```go
	t.Run("正确密钥 + 别的 node_id(心跳) ⇒ 403", func(t *testing.T) {
		if code, body := postJSON(t, srv.URL+control.PathRegister, testSecretB,
			control.RegisterRequest{NodeID: "node-b", SessionID: "sess-b"}); code != http.StatusOK {
			t.Fatalf("用 node-b 自己的密钥注册应当成功,却得到 %d(体=%s)", code, body)
		}
		code, body := postJSON(t, srv.URL+control.PathHeartbeat, testSecret,
			control.HeartbeatRequest{NodeID: "node-b", SessionID: "sess-b"})
		if code != http.StatusForbidden {
			t.Fatalf("状态码 = %d, 期望 403(响应体=%s)", code, body)
		}
	})
```

- 配套改动：`TestServerAuth` 的假主控**多给一个节点**（`server_test.go:92`）：
  `map[string]string{"node-a": testSecret, "node-b": testSecretB}`；`testSecretB` 是占位值
  `test-control-secret-2`（`server_test.go:21`）。
- 被测的生产代码**没有改**（`server.go:118` 的 `if req.NodeID != caller { … 403 … }` 本来就在）
  —— 本条是**补测试**，不是改实现。

⚠️ **测法要「有牙」**：先让 `node-b` 用**自己的**密钥注册好（它此刻是**活的**），
再用 **node-a 的密钥**冒充 `node-b` 发心跳。
⇒ 若护栏没了，这个心跳**真的成功（200，node-b 的状态被刷新）**，不是「碰巧因为节点不存在而失败」
（若 `node-b` 没注册，无护栏时只会得到 404，测试会「红」但**证明力弱**）。

### I-1 的实测输出（「去掉分支 ⇒ 红」）

把 `handleHeartbeat` 里那 4 行 403 分支短接掉（**保留 `caller` 的使用，避免「declared and not used」编译失败**）：

```go
	if req.NodeID != caller && false {     // ← 变异：短路掉判断，但 caller 仍被使用 ⇒ 编译通过
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "node_id 与密钥不匹配"})
		return
	}
```

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./internal/control/master/ -count=1 -run 'TestServerAuth' -v
=== RUN   TestServerAuth/正确密钥_+_别的_node_id(心跳)_⇒_403
    server_test.go:134: 状态码 = 200, 期望 403(响应体={"ok":true,"heartbeat_interval_seconds":10}
        )
--- FAIL: TestServerAuth (0.01s)
    --- PASS: TestServerAuth/错密钥_⇒_401 (0.00s)
    --- PASS: TestServerAuth/没带_Authorization_⇒_401 (0.00s)
    --- PASS: TestServerAuth/正确密钥_+_别的_node_id_⇒_403 (0.00s)
    --- FAIL: TestServerAuth/正确密钥_+_别的_node_id(心跳)_⇒_403 (0.00s)
    --- PASS: TestServerAuth/正确密钥_+_对的_node_id_⇒_200 (0.00s)
    --- PASS: TestServerAuth/列表也要鉴权 (0.00s)
FAIL
FAIL	gptrgtry/internal/control/master	1.651s
```

⚠️ **红在新增的那条心跳子用例上**，而且红的方式是 **200（冒充成功）** —— 正是评审担心的那个形态。
**无编译失败、无 panic** ⇒ 不是假红。
还原：把仓库外干净副本 `D:/tmp/p51-fix1-clean/server.go` **拷回**（**没用 `git checkout --` / `git restore`**），
`git diff --stat` 确认工作区只剩本轮的**预期**改动。

---

## 3 · I-2 的实测输出（「超大 body ⇒ 400 / 正常 ⇒ 200」）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go test ./internal/control/master/ -count=1 -run 'TestServerBodyTooLarge' -v
=== RUN   TestServerBodyTooLarge/注册:超大_body_⇒_400
    --- PASS: TestServerBodyTooLarge/注册:超大_body_⇒_400 (0.02s)
=== RUN   TestServerBodyTooLarge/心跳:超大_body_⇒_400
    --- PASS: TestServerBodyTooLarge/心跳:超大_body_⇒_400 (0.01s)
=== RUN   TestServerBodyTooLarge/正常大小的_body_仍然_200(别把上限卡死)
    --- PASS: TestServerBodyTooLarge/正常大小的_body_仍然_200(别把上限卡死) (0.00s)
--- PASS: TestServerBodyTooLarge (0.53s)
PASS
ok  	gptrgtry/internal/control/master	2.299s
```

### I-2 的**bonus 变异**（自加，证明这条测试有牙）

把**两处** `r.Body = http.MaxBytesReader(...)` 都删掉（= 回到评审指出的「没有上限」形态）：

```
=== RUN   TestServerBodyTooLarge/注册:超大_body_⇒_400
    server_test.go:427: 状态码 = 200, 期望 400(响应体={"node_id":"node-a","heartbeat_interval_seconds":10,"ttl_seconds":30}
        )
=== RUN   TestServerBodyTooLarge/心跳:超大_body_⇒_400
    server_test.go:434: 状态码 = 200, 期望 400(响应体={"ok":true,"heartbeat_interval_seconds":10}
        )
=== RUN   TestServerBodyTooLarge/正常大小的_body_仍然_200(别把上限卡死)
--- FAIL: TestServerBodyTooLarge (0.03s)
    --- FAIL: TestServerBodyTooLarge/注册:超大_body_⇒_400 (0.02s)
    --- FAIL: TestServerBodyTooLarge/心跳:超大_body_⇒_400 (0.01s)
    --- PASS: TestServerBodyTooLarge/正常大小的_body_仍然_200(别把上限卡死) (0.00s)
FAIL
```

⇒ 去掉上限 ⇒ 超大 body 被**接受（200）** ⇒ 测试立刻红。**无编译失败/panic**（`maxBodyBytes` 常量仍在，
测试文件引用它；删掉两处调用不产生 unused 报错）⇒ 不是假红。同样用仓库外干净副本拷回还原。

---

## 4 · 变异表（本轮）

| # | 变异点 | 锚点（逐字） | **锚点命中数** | 目标用例 | 红没红 | 关键红字 |
|---|---|---|---|---|---|---|
| **P51-M10**（新增，brief 要求） | `Server.handleHeartbeat` 里 `req.NodeID != caller ⇒ 403` 的判断去掉 | `if req.NodeID != caller {\n\t\twriteJSON(w, http.StatusForbidden, …)\n\t\treturn\n\t}\n\tresp, err := s.reg.Heartbeat(req)`（**带后面那行 `reg.Heartbeat` 才唯一** —— 该 4 行块在文件里出现 **2** 次：注册路径与心跳路径） | **1** | **T51.8 的新心跳子用例** | ✅ 红 | `server_test.go:134: 状态码 = 200, 期望 403` |
| **P51-M11**（自加，bonus） | 两处 `r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)` 删掉 | 注册路径 / 心跳路径各一处 | **1** 与 **1** | `TestServerBodyTooLarge` 的两个 400 子用例 | ✅ 红 | `状态码 = 200, 期望 400`（两处） |

**关于「编译失败或 panic 算假红」**：
- P51-M10 用的是 `if req.NodeID != caller && false {`（**短路掉判断但保留 `caller` 的使用**）⇒ **编译通过**。
  ⚠️ 协调方提醒过的坑（整块删掉 4 行 ⇒ `caller` 变成「declared and not used」⇒ 编译失败 ⇒ 假红）**已避开**。
- P51-M11 删掉的是**两处函数调用**，`maxBodyBytes` 常量仍被测试文件引用 ⇒ **无 unused 报错**，编译通过。

**还原方式**：变异前先把 `server.go` / `server_test.go` 的干净副本拷到**仓库外** `D:/tmp/p51-fix1-clean/`，
每次变异后用 `cp` **拷回**（**全程没用 `git checkout --` / `git restore`**），
`git diff --stat` 复核工作区状态。临时目录**用完已删**。

---

## 5 · 索引版 gofmt（两条都为空 = 干净）

```
$ git show :internal/control/master/server.go | gofmt -d
（空）
$ git show :internal/control/master/server_test.go | gofmt -d
（空）
$ gofmt -l internal/control/master/
（空）
```

---

## 6 · 全仓 `go test ./... -count=1`（剥掉 `OPENAI_*`）

```
$ env -u OPENAI_API_KEY -u OPENAI_ACCESS_TOKEN -u OPENAI_SESSION_TOKEN -u OPENAI_ACCOUNT_ID \
    go build ./... && go vet ./... && go test ./... -count=1
ok  	gptrgtry/cmd/gateway	4.538s
ok  	gptrgtry/cmd/regtest	0.717s
ok  	gptrgtry/internal/auth	0.242s
ok  	gptrgtry/internal/browserfp	0.712s
ok  	gptrgtry/internal/cliconf	0.739s
?   	gptrgtry/internal/control	[no test files]
ok  	gptrgtry/internal/control/master	2.748s
ok  	gptrgtry/internal/fingerprint	0.689s
ok  	gptrgtry/internal/gateway	0.398s
ok  	gptrgtry/internal/httpclient	0.935s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.668s
ok  	gptrgtry/internal/mailbox	2.053s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.700s
ok  	gptrgtry/internal/pool	5.157s
ok  	gptrgtry/internal/pool/authrefresh	0.313s
ok  	gptrgtry/internal/pool/errmap	0.720s
ok  	gptrgtry/internal/pool/imgquota	0.266s
ok  	gptrgtry/internal/pool/sqlite	3.068s
ok  	gptrgtry/internal/prooftoken	0.860s
ok  	gptrgtry/internal/proxy	0.277s
ok  	gptrgtry/internal/register	0.322s
ok  	gptrgtry/internal/sentinel	0.376s
ok  	gptrgtry/internal/so	0.528s
ok  	gptrgtry/internal/token	1.164s
ok  	gptrgtry/internal/totp	0.539s
ok  	gptrgtry/internal/turnstile	1.089s
ok  	gptrgtry/internal/usage	1.558s
ok  	gptrgtry/internal/util	0.587s
```

**统计**：27 个包 `ok` + 3 个 `[no test files]` = 30 个包，**FAIL 数 = 0**。
`go build ./...` rc=0、`go vet ./...` rc=0（无告警）。

---

## 7 · 8 条 Minor **一条都没改**（声明）

| Minor | 内容 | 本轮是否动 |
|---|---|---|
| M-1 | `session_id` 随列表泄露 | **没动** |
| M-2 | `draining` 非严格终态 | **没动** |
| M-3 | `handleHealth` 走完整 `List()` | **没动** |
| M-4 | `List`/`Get` 两步加锁 | **没动** |
| M-5 | `authenticate` 常量时间注释措辞 | **没动** |
| M-6 | 契约测试没钉 `metrics` 字段名 | **没动** |
| M-7 | `registry_test.go:203` 忽略 `Get` 的错误 | **没动**（在**不许改**的文件里） |
| M-8 | 报告的 Task 归属写反 | **没动**（brief 写反了，协调方自己修） |

⇒ 本轮 diff **只**含两条 Important 的改动 + 对应测试 + 一条新变异自证，**没有顺手改任何 Minor**。

---

## 8 · 顾虑

1. **`maxBodyBytes` 是写死的 1 MiB 常量**（照订正后的方案 §3.3）—— 没有做成可配置项。
   若将来节点要上报大指标（例如批量明细），需要协调方拍板：调大上限，还是改成「按节点配额」。
   本轮**未擅自加配置项**（方案里没有，且不加第三方依赖/不引配置文件）。
2. **1 MiB 上限对 `metrics` map 的约束是「整体」而非「条目数」** ——
   一个节点可以用 1 MiB 塞满几十万条 metrics 键值对（解码后的内存占用**远大于** 1 MiB，
   因为 map 与字符串有额外开销）⇒ 理论上仍有约几十倍的内存放大。
   ⚠️ 这是**订正后方案的固有性质**，不是本轮引入的；真要防「解码后膨胀」，得限制 `metrics` 的**条目数**
   （协议要加字段或加校验）⇒ **超出本卡边界**，建议协调方在 P5-4/P5-2 决定要不要加。
3. **超大 body 的测试用 1 MiB+ 真实 socket 传输**（本地 httptest，耗时 ~0.02s）——
   每次跑会传 1 MiB；在 CI 上无压力，但若将来有人把这个上限调到几百 MiB，测试会变慢 ⇒
   建议届时把 `maxBodyBytes` 做成变量以便测试用小值。（当前 `const` 不可注入。）
4. `docs/orchestration/logs/2026-12-03.md` 的未提交改动是**协调方的轮次日志**，我**没有**提交它。
5. 本轮**没有**重跑 Task 1 的旧变异（P51-M1~M5/M7/M8）—— 它们针对的代码
   （`registry.go`、`handleRegister` 的 403 分支、`authenticate`）本轮**一字未动**
   （`server.go` 的 diff 只涉及 `maxBodyBytes` / `MaxBytesReader` / 两处错误文本），
   故旧变异的结论仍然成立；全仓测试全绿也侧面证明旧护栏没被碰坏。
