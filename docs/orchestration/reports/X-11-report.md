# X-11 报告 · 「代理错误拼装 + 链上脱敏 + 凭据词脱敏」收敛到 `internal/util` 一份

- **卡片**：[X-11](../tasks/X-11.md)
- **BASE commit**：`78943e2`
- **实现提交**：`6ad6a6f` —— `refactor(util): 把「代理错误拼装 + 链上脱敏 + 凭据词脱敏」收敛到 internal/util 一份`
- **账本 + 报告提交**：本文件 + `docs/orchestration/deferred-minors.md` 三行状态（单独一个提交）
- **状态**：DONE（有一处**行为变化**与一处**已知边界**，见 §五 / §七）

---

## 一、一句话

`internal/imgapi` / `internal/auth` / `internal/proxy` 原来**各抄了一份**同样的
「代理错误怎么拼、错误链怎么脱敏」⇒ 迟早漂（账本 **M727**）；
现在收敛到 `internal/util` **一份**，并顺带给 `internal/auth` / `internal/proxy`
补上了**凭据词脱敏**（账本 **M728** 的可做部分），
三处脱敏**形状**统一（账本 **M725**）。

---

## 二、收敛前后对照表（三份副本各自去了哪一行 ⇒ 新 util 文件的哪个函数）

### 2.1 「代理错误拼装 + 链上脱敏」

| 收敛前的副本（`78943e2`） | 收敛后 | 去处 |
|---|---|---|
| `internal/imgapi/imgapi.go` `proxyError`(:256) | `internal/imgapi/imgapi.go` `proxyError`（**薄转发**） | → `util.NewProxyError`（`internal/util/proxyerr.go`） |
| `internal/imgapi/imgapi.go` `proxyErr`（类型 + `Error()` + `Unwrap()`，:272-317） | —（删） | → `util.ProxyError`（`internal/util/proxyerr.go`） |
| `internal/imgapi/imgapi.go` `proxyInnerErr`（:324-333） | —（删） | → `util.proxyInnerErr`（`internal/util/proxyerr.go`） |
| `internal/imgapi/imgapi.go` `proxyErrText`（:347-358） | —（删） | → `util.proxyErrText`（`internal/util/proxyerr.go`） |
| `internal/imgapi/imgapi.go` `urlInTextRe` | `internal/imgapi/assets.go` `urlInTextRe`（**留在这里**，transport 那条路在用） | 代理那条路的正则 → `util.urlInTextRe`（`internal/util/proxyerr.go`） |
| `internal/imgapi/imgapi.go` `redactProxy`（薄封装 `util.RedactProxy`） | —（删） | 地址形状知识仍在 `util.RedactProxy`（**一个字没改**） |
| `internal/auth/auth.go` `proxySetError`(:219) | `internal/auth/auth.go` `proxySetError`（**薄转发**） | → `util.NewProxyError` |
| `internal/auth/auth.go` `proxyErr`（:235-279） | —（删） | → `util.ProxyError` |
| `internal/auth/auth.go` `proxyInnerErr`（:285-294） | —（删） | → `util.proxyInnerErr` |
| `internal/auth/auth.go` `proxyErrText`（:307-321） | —（删） | → `util.proxyErrText` |
| `internal/auth/auth.go` `urlInTextRe`(:328) | —（删） | → `util.urlInTextRe` |
| `internal/auth/auth.go` `proxyNotAppliedError`(:208) | `internal/auth/auth.go` `proxyNotAppliedError`（**薄转发**） | → `util.ProxyNotAppliedError` |
| `internal/proxy/probe.go` `proxySetError`(:219) | `internal/proxy/probe.go` `proxySetError`（**薄转发**） | → `util.NewProxyError` |
| `internal/proxy/probe.go` `proxyErr`（:234-275） | —（删） | → `util.ProxyError` |
| `internal/proxy/probe.go` `proxyInnerErr`（:281-290） | —（删） | → `util.proxyInnerErr` |
| `internal/proxy/probe.go` `proxyErrText`（:298-308） | —（删） | → `util.proxyErrText` |
| `internal/proxy/probe.go` `proxyURLInTextRe`(:311) | —（删） | → `util.urlInTextRe` |
| `internal/proxy/probe.go` 的 `proxy not applied`（`fmt.Errorf` 内联） | —（内联删掉） | → `util.ProxyNotAppliedError` |
| `internal/imgapi/imgapi.go` 的 `proxy not applied`（`fmt.Errorf` 内联） | —（内联删掉） | → `util.ProxyNotAppliedError` |

**薄转发的定义**：本地函数只剩一行调用（`return util.NewProxyError(...)`），
**没有任何一份逻辑留在本地** ⇒ 三个包里**没有副本**（硬判据 5 满足）。

### 2.2 「凭据词脱敏」

| 收敛前的副本（`78943e2`） | 收敛后 | 去处 |
|---|---|---|
| `internal/imgapi/errors.go` `redactSecrets`(:398-406) | `internal/imgapi/errors.go` `redactSecrets`（**薄转发**） | → `util.RedactSecrets`（`internal/util/secrets.go`） |
| `internal/imgapi/errors.go` `bearerSecretRe` / `secretLabelPattern` / `labelledSecretRe` / `cookieSecretRe` / `jwtRe` / `emailRe`（:318-381） | —（删） | → `internal/util/secrets.go`（**正则与门槛逐字照抄**） |
| `internal/imgapi/errors.go` 的三处调用点（:121 / :229 / :238） | —（**没动**，仍走本地薄转发） | — |
| `internal/imgapi/assets.go` 的调用点（:217） | 改成 `util.RedactSecrets(text)` | — |
| `internal/auth` | —（**原来没有**） | **新增**：`util.ProxyError` 那条路现在也过 `util.RedactSecrets` |
| `internal/proxy` | —（**原来没有**） | **新增**：同上 |

### 2.3 `internal/util` 的新文件（**stdlib-only 叶子包**，不 import 任何 `internal/*`）

| 文件 | 内容 |
|---|---|
| `internal/util/proxyerr.go` | `ProxyError`（类型 + `Error()` + `Unwrap()`）、`NewProxyError`、`ProxyNotAppliedError`、`proxyInnerErr`、`proxyErrText`、`urlInTextRe` |
| `internal/util/secrets.go` | `RedactSecrets` + 六条正则（从 `internal/imgapi/errors.go` **逐字**搬过来） |

---

## 三、交付物清单

| 文件 | 动作 | 做了什么 |
|---|---|---|
| `internal/util/proxyerr.go` | **新建** | 那**一份**实现:代理错误拼装 + 链上脱敏（`Unwrap` 交回**脱敏副本**）+ 凭据词脱敏调用点。 |
| `internal/util/secrets.go` | **新建** | `RedactSecrets`（凭据词脱敏）—— 从 `internal/imgapi/errors.go` **逐字**搬过来（正则、门槛、执行顺序一个字没改）。 |
| `internal/util/proxyerr_test.go` | **新建** | 7 条用例:口令不出现（三种地址写法）/ **裸形态地址逐字替换**（钉住第一步）/ 链上无口令（顶层 + `Unwrap` + `errors.As`）/ 链内层无口令 / 凭据词被兜住 / `proxy not applied` 两边都脱敏 / 前缀由调用方给。 |
| `internal/util/secrets_test.go` | **新建** | 4 条用例:七种凭据形态的真实值都不出现 / 中文散文不被误抹（M46 取舍）/ 幂等。 |
| `internal/imgapi/imgapi.go` | 改 | 删掉 `redactProxy` / `proxyErr` / `proxyInnerErr` / `proxyErrText`；`proxyError` 变成薄转发；`proxy not applied` 改走 `util.ProxyNotAppliedError`。 |
| `internal/imgapi/errors.go` | 改 | `redactSecrets` 与六条正则**搬走**，原地留一个薄转发 + 指向 `internal/util/secrets.go` 的注释。 |
| `internal/imgapi/assets.go` | 改 | **只**改了 `redactSecrets` 的调用点（→ `util.RedactSecrets`）与相关注释。**`redactURL` 与它的语义一个字没动**（transport / estuary 错误那条路）。 |
| `internal/imgapi/proxy_test.go` | 改 | **只新增**一条用例（裸形态地址）；X-10 的链上断言一条没动。 |
| `internal/imgapi/redact_test.go` | 改 | 本地 `redactProxy` 删掉 ⇒ 用例改调 `util.RedactProxy`；`TestRedactProxy_IsTheSharedImplementation` 改成钉「**本包的代理错误路径用的确实是那份共享实现**」。断言强度不变。 |
| `internal/auth/auth.go` | 改 | 删掉 `proxyErr` / `proxyInnerErr` / `proxyErrText` / `urlInTextRe`；`proxySetError` / `proxyNotAppliedError` 变成薄转发。 |
| `internal/auth/proxy_test.go` | 改 | **只新增**一条用例（**凭据词被兜住** —— X-11 的新行为）；X-10 的链上断言一条没动。 |
| `internal/proxy/probe.go` | 改 | 删掉 `proxyErr` / `proxyInnerErr` / `proxyErrText` / `proxyURLInTextRe`；`proxySetError` 变成薄转发；`proxy not applied` 改走 `util.ProxyNotAppliedError`。 |
| `internal/proxy/probe_test.go` | 改 | ① 新增一条用例（裸形态地址）；② **M721 顺手修**:`strings.Contains(msg, "xxxxx")`（断言 util 的**掩码字面量**）改成断言「**host:port 还在**」——「口令不许出现」那条**一个字没动、没削弱**。X-10 的链上断言一条没动。 |
| `docs/orchestration/deferred-minors.md` | 改 | **只**改 M725 / M727 / M728 三节的状态行（其余文字一个字没动，见 `git diff`：3 insertions / 3 deletions）。 |

---

## 四、等价性证据

### 4.1 X-10 的四组链上断言：**一条没删、没改、没放宽**

`git diff 6ad6a6f^ 6ad6a6f -- internal/imgapi/proxy_test.go internal/auth/proxy_test.go internal/pool/authrefresh/proxy_test.go internal/proxy/probe_test.go`
里**没有任何一行**命中 `Chain` 关键字 ⇒ 四组链上断言**逐字未动**。

它们现在的样子（贴自 `6ad6a6f`）：

```go
// internal/imgapi/proxy_test.go
func TestProxyErrorChainCarriesNoProxyPassword(t *testing.T) {
	clearOpenAIEnv(t)

	inner := &url.Error{
		Op:  "parse",
		URL: testProxyAddr,
		Err: errors.New(`invalid port ":x" after host`),
	}
	err := proxyError("set proxy", testProxyAddr, inner)

	// 顶层文本。
	if strings.Contains(err.Error(), testProxyPass) {
		t.Fatalf("顶层文本里出现了代理口令:%q", err.Error())
	}
	// 链:errors.Unwrap(err)。
	unwrapped := errors.Unwrap(err)
	if unwrapped == nil {
		t.Fatal("错误链被断了 —— 链上必须还有一层可查")
	}
	if strings.Contains(unwrapped.Error(), testProxyPass) {
		t.Fatalf("错误链里出现了代理口令:%q", unwrapped.Error())
	}
	// 链:errors.As(err, &ue) ⇒ ue.URL。
	var ue *url.Error
	if !errors.As(err, &ue) || ue == nil {
		t.Fatal("errors.As 拿不到 *url.Error")
	}
	if strings.Contains(ue.URL, testProxyPass) {
		t.Fatalf("错误链的 url.Error.URL 里出现了代理口令:%q", ue.URL)
	}
	// ⚠️ 诊断价值必须留住:host:port 还在。
	if !strings.Contains(ue.URL, "127.0.0.1:18080") {
		t.Fatalf("错误链里没有代理地址的 host:port:%q", ue.URL)
	}
}
```

```go
// internal/auth/proxy_test.go
func TestProxyErrorChainCarriesNoProxyPassword(t *testing.T) {
	clearOpenAIEnv(t)

	inner := &url.Error{
		Op:  "parse",
		URL: testProxyNorm,
		Err: errors.New(`invalid port ":x" after host`),
	}
	err := proxySetError(testProxyRaw, testProxyNorm, inner)

	// 顶层文本。
	if strings.Contains(err.Error(), testProxyPass) {
		t.Fatalf("顶层文本里出现了代理口令:%q", err.Error())
	}
	// 链:errors.Unwrap(err)。
	unwrapped := errors.Unwrap(err)
	if unwrapped == nil {
		t.Fatal("错误链被断了 —— 链上必须还有一层可查")
	}
	if strings.Contains(unwrapped.Error(), testProxyPass) {
		t.Fatalf("错误链里出现了代理口令:%q", unwrapped.Error())
	}
	// 链:errors.As(err, &ue) ⇒ ue.URL。
	var ue *url.Error
	if !errors.As(err, &ue) || ue == nil {
		t.Fatal("errors.As 拿不到 *url.Error")
	}
	if strings.Contains(ue.URL, testProxyPass) {
		t.Fatalf("错误链的 url.Error.URL 里出现了代理口令:%q", ue.URL)
	}
	// ⚠️ 诊断价值必须留住:host:port 还在。
	if !strings.Contains(ue.URL, "127.0.0.1:18080") {
		t.Fatalf("错误链里没有代理地址的 host:port:%q", ue.URL)
	}
}
```

```go
// internal/pool/authrefresh/proxy_test.go（本卡**一个字没碰**这个文件）
func TestRedactedErrorChainCarriesNoCredentials(t *testing.T) { … 同上四段断言 … }
func TestRedactedErrorChainKeepsAPIError(t *testing.T) { … 同上四段断言 + errors.As 结构化字段 … }
```

```go
// internal/proxy/probe_test.go
func TestProxySetErrorChainCarriesNoPassword(t *testing.T) {
	// ⚠️ 占位口令不带任何凭据词(否则别的规则会顺手抹掉 ⇒ 断言恒真);
	// 主机用 127.0.0.1(域名会被邮箱规则认走 ⇒ 同样恒真)。
	const password = "not-a-real-pw-4821"
	const proxyURL = "http://testuser:" + password + "@127.0.0.1:18081"

	inner := &url.Error{
		Op:  "parse",
		URL: proxyURL,
		Err: errors.New(`invalid port ":x" after host`),
	}
	err := proxySetError(proxyURL, inner)

	// 顶层文本。
	if strings.Contains(err.Error(), password) {
		t.Fatalf("顶层文本里出现了代理口令:%q", err.Error())
	}
	// 链:errors.Unwrap(err)。
	unwrapped := errors.Unwrap(err)
	if unwrapped == nil {
		t.Fatal("错误链被断了 —— 链上必须还有一层可查")
	}
	if strings.Contains(unwrapped.Error(), password) {
		t.Fatalf("错误链里出现了代理口令:%q", unwrapped.Error())
	}
	// 链:errors.As(err, &ue) ⇒ ue.URL。
	var ue *url.Error
	if !errors.As(err, &ue) || ue == nil {
		t.Fatal("errors.As 拿不到 *url.Error")
	}
	if strings.Contains(ue.URL, password) {
		t.Fatalf("错误链的 url.Error.URL 里出现了代理口令:%q", ue.URL)
	}
	// ⚠️ 诊断价值必须留住:host:port 还在。
	if !strings.Contains(ue.URL, "127.0.0.1:18081") {
		t.Fatalf("错误链里没有代理地址的 host:port:%q", ue.URL)
	}
}
```

### 4.2 全量测试绿

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
$ go build ./... && go vet ./...        # 无输出 = 通过
$ go test ./internal/util/... ./internal/imgapi/... ./internal/auth/... \
        ./internal/proxy/... ./internal/pool/... -count=1
ok  gptrgtry/internal/util
ok  gptrgtry/internal/imgapi
ok  gptrgtry/internal/auth
ok  gptrgtry/internal/proxy
ok  gptrgtry/internal/pool
ok  gptrgtry/internal/pool/authrefresh
ok  gptrgtry/internal/pool/errmap
ok  gptrgtry/internal/pool/imgquota
ok  gptrgtry/internal/pool/postgres
ok  gptrgtry/internal/pool/sqlite

$ go test ./... -count=1     # 全量:32 个包 ok,退出码 0
```

---

## 五、变异自证（四条）

**做法**：在**仓库外**的干净拷贝上做
（`git archive HEAD | tar -x -C C:/Users/admin/AppData/Local/Temp/x11mut/repo`，
拷贝里带 `go.mod` ⇒ 不落进「系统临时根目录忽略 go.mod」那个坑；
`git archive` 导出的是 **CRLF** ⇒ 多行锚点按 **CRLF** 写）。
每条：① 锚点**命中数 = 1**（先 `grep -c` 数过）② 变异后 `go build ./...` **编译得过**
③ 对应用例**真红**（不是编译错、不是 panic）④ **逐字节还原**（从 pristine 拷贝 `copyfile` 回来）
并 **sha1 校验** ⑤ 还原后**全量** `go test ./... -count=1` **全绿**。

**pristine 基线 sha1**（还原后必须回到这两个值）：

```
internal/util/proxyerr.go  aace6a2f9c2f94ce14f0d5964602be7690d5210e
internal/util/secrets.go   5a0605366358f3a3d7b10bdda08ad5479425a43f
```

### ① 关键那条：把 `internal/util` 那份的「链上脱敏」改回「交回原错误」

- **改了什么**（`internal/util/proxyerr.go` 的 `ProxyError.Unwrap`）：
  `*url.Error` 那个分支里，`return &ue2`（脱敏副本）改成 `return e.err`（**原错误**）。
- **锚点唯一**：`grep -c "if errors.As(e.err, &ue) && ue != nil {"` = **1**。
- **编译**：`go build ./...` ⇒ `BUILD_OK`。
- **真红**（`go test ./internal/imgapi/ ./internal/auth/ ./internal/proxy/ -count=1`）：

```
--- FAIL: TestProxyErrorChainCarriesNoProxyPassword (0.00s)
    proxy_test.go:152: 错误链里出现了代理口令:"parse \"http://testuser:not-a-real-pw-4821@127.0.0.1:18080\": invalid port \":x\" after host"
FAIL	gptrgtry/internal/imgapi
--- FAIL: TestProxyErrorChainCarriesNoProxyPassword (0.00s)
    proxy_test.go:172: 错误链里出现了代理口令:"parse \"http://testuser:not-a-real-pw-4821@127.0.0.1:18080\": invalid port \":x\" after host"
FAIL	gptrgtry/internal/auth
--- FAIL: TestProxySetErrorChainCarriesNoPassword (0.00s)
    probe_test.go:110: 错误链里出现了代理口令:"parse \"http://testuser:not-a-real-pw-4821@127.0.0.1:18081\": invalid port \":x\" after host"
FAIL	gptrgtry/internal/proxy
```

⇒ **三个包**的链上用例**全红** ⇒ 证明「三个包真的在用 `internal/util` 那一份」
（不是各留一份本地副本）。

- **还原**：`copyfile` 回 pristine ⇒ sha1 `aace6a2f…` **MATCH**；
  还原后 `go test ./... -count=1` ⇒ 退出码 **0**，32 个包 ok。

### ② 把 `internal/util` 那份的「原始地址逐字替换」去掉

- **改了什么**（`internal/util/proxyerr.go` 的 `proxyErrText`）：删掉
  `for _, addr := range rawAddrs { … text = strings.ReplaceAll(text, addr, "<proxy>") }` 整段。
- **锚点唯一**：`grep -c "text = strings.ReplaceAll(text, addr"` = **1**。
- **编译**：`go build ./...` ⇒ `BUILD_OK`。
- **真红**：

```
--- FAIL: TestNewProxyError_NeverEchoesPassword (0.00s)
    proxyerr_test.go:45: 错误文本里出现了代理口令("testuser:not-a-real-pw-4821@127.0.0.1:18080"):"set proxy: testuser:xxxxx@127.0.0.1:18080: invalid url `testuser:not-a-real-pw-4821@127.0.0.1:18080`, …"
--- FAIL: TestNewProxyError_BareAddressIsReplacedVerbatim (0.00s)
    proxyerr_test.go:72: 错误文本里出现了代理口令:"set proxy: testuser:xxxxx@127.0.0.1:18080: invalid url `testuser:not-a-real-pw-4821@127.0.0.1:18080`"
--- FAIL: TestNewProxyError_ChainInnerErrorCarriesNoPassword (0.00s)
    proxyerr_test.go:137: 错误链里出现了代理口令:"parse \"http://testuser:xxxxx@127.0.0.1:18080\": dial `testuser:not-a-real-pw-4821@127.0.0.1:18080`: refused"
FAIL	gptrgtry/internal/util
--- FAIL: TestProxyErrorBareAddressCarriesNoProxyPassword (0.00s)
    proxy_test.go:117: 错误文本里出现了代理口令:"imgapi: set proxy: testuser:xxxxx@127.0.0.1:18080: invalid url `testuser:not-a-real-pw-4821@127.0.0.1:18080`"
FAIL	gptrgtry/internal/imgapi
ok  	gptrgtry/internal/auth
--- FAIL: TestProxySetErrorBareAddressCarriesNoPassword (0.00s)
    probe_test.go:72: 错误文本里出现了代理口令:"set proxy: testuser:xxxxx@127.0.0.1:18081: invalid url `testuser:not-a-real-pw-4821@127.0.0.1:18081`"
FAIL	gptrgtry/internal/proxy
```

⇒ **这一步是「只有逐字替换能挡住」的那一层**：
裸形态（`user:pass@host:port`）**不是 URL** ⇒ 「文本里像 URL 的片段」那条规则认不出来
⇒ 少了逐字替换，口令就出去了。
（`internal/auth` 绿是**预期**的：它交给上游的永远是 `proxy.Normalize` 的**规范形态**
⇒ 上游回显的也带协议 ⇒ URL 那条规则能兜住。）

- **还原**：sha1 `aace6a2f…` **MATCH**；还原后全量 `go test ./... -count=1` 退出码 **0**。

### ③ 把 `internal/util` 那份的「凭据词脱敏」（代理错误那条路）去掉

- **改了什么**（`internal/util/proxyerr.go` 的 `proxyErrText`）：删掉 `text = RedactSecrets(text)`。
- **锚点唯一**：`grep -c "text = RedactSecrets(text)"` = **1**。
- **编译**：`go build ./...` ⇒ `BUILD_OK`。
- **真红**：

```
--- FAIL: TestNewProxyError_RedactsCredentialWords (0.00s)
    proxyerr_test.go:152: 错误文本里出现了 token 的值:"set proxy: http://testuser:xxxxx@127.0.0.1:18080: invalid url `<proxy>`, upstream said token=abc123XYZ and mail leaky@example.invalid"
FAIL	gptrgtry/internal/util
ok  	gptrgtry/internal/imgapi
--- FAIL: TestProxySetErrorRedactsCredentialWords (0.00s)
    proxy_test.go:133: 错误文本里出现了 token 的值:"auth: set proxy: http://testuser:xxxxx@127.0.0.1:18080: invalid url `http://<proxy>`, upstream said token=abc123XYZ and mail leaky@example.invalid"
FAIL	gptrgtry/internal/auth
ok  	gptrgtry/internal/proxy
```

⇒ `internal/auth` 侧**新增**的「凭据词被兜住」用例**真红** ⇒ 这一层是**新行为**的牙。

- **还原**：sha1 `aace6a2f…` **MATCH**；还原后全量 `go test ./... -count=1` 退出码 **0**。

### ③' 把 `internal/util` 那份的「凭据词脱敏」整体去掉（连实现一起）

- **改了什么**（`internal/util/secrets.go` 的 `RedactSecrets`）：整个函数体换成 `return text`。
- **锚点唯一**：命中数 = **1**（`bearerSecretRe`…`emailRe` 五行 + 函数头尾，逐字匹配）。
- **编译**：`go build ./...` ⇒ `BUILD_OK`（包级变量未使用不报错）。
- **真红**（节选，**13 条** imgapi 响应体路径的既有用例一起红）：

```
--- FAIL: TestRedactSecrets_NeverEchoesCredential (0.00s)
--- FAIL: TestNewProxyError_RedactsCredentialWords (0.00s)
FAIL	gptrgtry/internal/util
--- FAIL: TestHTTPError_MessageGoesThroughRedactSecrets (0.00s)
--- FAIL: TestTransportErrText_GoesThroughRedactSecrets (0.00s)
--- FAIL: TestClassifyText_MessageRedactsCredentials (0.00s)
--- FAIL: TestRedactSecrets_SecretValuesAreGone (0.00s)
--- FAIL: TestRedactSecrets_SecretNotInErrorText (0.00s)
--- FAIL: TestHTTPError_RedactsSecretsFromBody (0.00s)
--- FAIL: TestHTTPError_RetryAfterNotAffectedByRedaction (0.00s)
--- FAIL: TestHTTPError_RedactsJSONBodies (0.00s)
--- FAIL: TestHTTPError_NoHalfCredentialAtBoundary (0.00s)
--- FAIL: TestSecretLabelPattern_AnySegmentHits (0.00s)
--- FAIL: TestHTTPError_RedactsBase64ValueCharset (0.00s)
--- FAIL: TestHTTPError_RedactsSignatureLabels (0.00s)
FAIL	gptrgtry/internal/imgapi
--- FAIL: TestProxySetErrorRedactsCredentialWords (0.00s)
FAIL	gptrgtry/internal/auth
ok  	gptrgtry/internal/proxy
```

⇒ **imgapi 响应体路径的既有用例也红** ⇒ 证明「凭据词脱敏搬进 util 后，行为完全等价」
（搬走的那份与新的一份是同一份）。

- **还原**：sha1 `5a060536…`（`secrets.go`）+ `aace6a2f…`（`proxyerr.go`）**MATCH**；
  还原后全量 `go test ./... -count=1` 退出码 **0**，32 个包 ok。

---

## 六、行为变化清单（**确实**变了的地方，逐条）

1. **`internal/imgapi` 的代理错误路径：userinfo 的脱敏形状变了**（**M725** 的正解）。
   改前走包内 `redactURL` ⇒ **整个 userinfo 被抹掉**（`http://user:pass@host` ⇒ `http://host`）；
   改后走 `util.RedactProxy` ⇒ **保留用户名、只抹口令**（⇒ `http://user:xxxxx@host`）。
   影响面：① 代理错误的**顶层文本**里的地址；② 错误链上 `*url.Error.URL` 的形状；
   ③ 理由文本里像 URL 的片段。**口令一样不漏**（多出来的只是用户名 —— 用户名不是秘密）。
2. **`internal/auth` 的代理错误文本：新增了凭据词脱敏**（**M728** 的可做部分）。
   `token=` / `password=` / `Bearer …` / `cookie` / JWT / 邮箱 现在会被抹掉
   （改前只抹地址形态）。⇒ **新行为**，已加用例钉住。
3. **`internal/proxy` 的代理错误文本：同样新增了凭据词脱敏**（同上）。
4. **上游示例 URL 的可读性变了一点**（三个包统一后的副作用）：
   上游那句 `make sure to specify full url like https://username:password@hostname.com:443/`
   改前（imgapi）⇒ `https://hostname.com:443/`；
   改后 ⇒ 先 `RedactProxy` 抹口令（`https://username:xxxxx@hostname.com:443/`），
   再被**邮箱规则**认走（`xxxxx@hostname.com` 长得像邮箱）⇒ `https://username:***:443/`。
   **口令没漏**，但示例里「用户名:口令」的形状看不完整了。
   （M725 抱怨的「用户看不到上游期望的写法」这一半**没有完全解决** —— 见 §七。）
5. **`internal/proxy/probe_test.go` 的一条断言换了口径**（**M721**）：
   `strings.Contains(msg, "xxxxx")`（断言 util 的**掩码字面量**）⇒
   改成 `strings.Contains(msg, "127.0.0.1:9")`（断言 **host:port 还在**）。
   「口令不许出现」那条**一个字没动、没削弱**。
6. **`internal/imgapi/redact_test.go` 的调用点改了**（本地 `redactProxy` 已删）：
   断言的**内容与强度一个字没变**，只是被测对象从本地转发变成 `util.RedactProxy`；
   `TestRedactProxy_IsTheSharedImplementation` 改成钉「本包的代理错误路径用的确实是那份共享实现」。
7. **错误文本的**前缀**一个字没变**（`imgapi: set proxy: …` / `auth: set proxy: …` / `set proxy: …` /
   `… proxy not applied (want …, got …)`）⇒ 下游文案与既有用例不受影响。

---

## 七、范围边界确认

| 边界 | 状态 |
|---|---|
| `internal/util` **不许** import 任何 `internal/*` 包 | ✅ `internal/util/proxyerr.go` 只 import `errors`/`fmt`/`net/url`/`regexp`/`strings`；`internal/util/secrets.go` 只 import `regexp` |
| `util.RedactProxy` / `HasProxyCredentials` / `RedactProxyCredentials` 的**语义与既有用例** | ✅ **一个字没动**（`internal/util/redact.go` 与 `internal/util/redact_test.go` **不在本次 diff 里**） |
| `internal/imgapi` **不许** import `internal/proxy` | ✅ 没有（`internal/imgapi` 只 import `internal/util` 等） |
| `internal/cliconf`（P5-3 的地盘） | ✅ **一个字没碰**（不在 diff 里） |
| `internal/imgapi` 的 `redactURL`（transport / estuary 那条路）及其语义 | ✅ **一个字没动**（`internal/imgapi/assets.go` 的 diff 只有 `redactSecrets` 的调用点 + 注释 + import） |
| `internal/pool/authrefresh` 的 `redactedError`（**按值抹**那一类） | ✅ **一个字没碰**（卡片允许不动；util 那份覆盖不了「按账号的值去抹」这个语义） |
| `cmd/**`、`internal/pool/{refresh,expiry}.go` | ✅ **一个字没碰** |
| `internal/pool/authrefresh/proxy_test.go` | ✅ **一个字没碰** |
| 卡片 `docs/orchestration/tasks/X-11.md` 的 frontmatter | ✅ **一个字没碰** |
| 真实凭据 | ✅ 全部是占位值（`not-a-real-pw-4821` / `abc123XYZ` / `leaky@example.invalid`）；测试无网络访问；用例里显式清 `OPENAI_*`（`internal/auth` / `internal/imgapi` 的用例沿用既有的 `clearOpenAIEnv`） |

---

## 八、遗留的疑虑

1. **M725 只解决了一半**：三处的**形状**统一了（都走 `util.RedactProxy`），
   但**上游自带示例 URL**（`https://username:password@hostname.com:443/`）里的
   `username:password` 仍会被脱敏规则吃掉（口令被 `RedactProxy` 抹掉，
   剩下的 `xxxxx@hostname.com` 又被**邮箱规则**认走）⇒ 读者**看不到**上游期望的写法。
   M725 的「处置建议」里还有一条「可以把 `urlInTextRe` 的匹配范围收窄（只抹**我们自己**传进去的那个地址，不动别的 URL）」
   —— **本卡没做**：那会引入「哪些 URL 是我们自己的」这种判断（= 新的形状知识），
   与「形状知识只有一份」冲突。**留给下一张卡**（或明确不做）。
2. **「口令被拆成碎片 / 换种编码回显」这一层仍然挡不住**（账本 **M728** 的残余面）：
   凭据词脱敏只认「**键=值**」「**认证 scheme**」「JWT」「邮箱」「cookie」这几种**完整形态**。
   上游把口令拆成 `no-a-real-pw-4821` 那样回显 ⇒ 认不出来。
   这是**无限战线**（卡片明确「不做」）⇒ 只把边界写在这里。
3. **`internal/util` 的 `ProxyError` 是**导出的**类型，字段也导出了**（`Prefix`/`Addr`/`Text`）：
   将来若要改文本形状，改这一个类型即可；但导出字段意味着**调用方可以改它**。
   现在没有调用方改它（三个包都只是 `return util.NewProxyError(...)`）。
4. **`internal/imgapi` 的包级注释**（`imgapi.go` 头部第 18 行）仍写着
   「凡是把上游响应体拼进文本的地方,一律走 redactSecrets」—— 指的是**本包那个薄转发**，
   措辞没错，但读者可能以为实现还在本包。**没改**（怕动到包级纪律注释）。
5. **`internal/imgapi/errors.go` 留了一个薄转发 `redactSecrets`**（本包三处调用点 + 既有用例在用）：
   严格说「三个包里不许留副本」指的是「不许留**实现**的副本」——
   这里**没有任何一行实现**，只有一行转发。若协调方要求**连转发都删**，
   改法是：把 `errors.go` 的三处调用点改成 `util.RedactSecrets`，
   把 `errors_test.go` 的四处 `redactSecrets(` 改成 `util.RedactSecrets(`，然后删掉那个转发。
   **本卡没做**，是为了让 imgapi 的既有用例**一个字不动**（= 等价性证据更强）。
