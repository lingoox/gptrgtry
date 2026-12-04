# X-10 修复轮 1/5 报告 · 错误链的凭据面收口（I-1 / I-2 / M-a / probe.go 第四处）

- **卡片**：[X-10](../tasks/X-10.md) · **基线**：`02a7176` · **HEAD（本轮起点）**：`02a7176`
- **评审报告**：[X-10-review.md](X-10-review.md)（结论：不能归档；2 条 Important + 4 条 Minor）
- **执行者**：X-10 卡实现者（修复轮 1/5）
- **实现提交**：`c14c575` —— `fix(security): 错误链里不许留原始代理地址(X-10 修复轮 1/5 · I-1 / M-a)`
- **账本提交**：`5b6d4ed` —— `docs(ledger): X-10 修复轮 1/5 —— 四条状态改回 fixed + 登记 M723~M726`
- **报告提交**：`（本文件，单独一个提交）`
- **状态**：DONE_WITH_CONCERNS（遗留疑虑见 §七 —— 主要是「上游改写回显形态」那一层的边界，与账本 M723 的登记一致）

---

## 一、一句话

评审发现的洞是**同一个洞**：**顶层文本干净不代表错误链干净** ——
调用方 `errors.As(err, &ue)` 拿到 `*url.Error` 之后打印 `ue.URL`，代理口令就又出来了。
本轮把**四处**（`internal/imgapi` / `internal/auth` / `internal/pool/authrefresh` / `internal/proxy`）
的 `Unwrap` 统一改成「**交回脱敏副本，绝不交回原错误**」，
并给每一处补上「**错误链里不许出现占位口令**」的用例（原来一条都没有）。

---

## 二、逐条发现的处理结果

| 发现 | 处理 | 一句话 |
|---|---|---|
| **I-1** 错误链里仍留着原始代理地址（`internal/imgapi/imgapi.go` + `internal/auth/auth.go`） | **修** | `proxyErr.Unwrap` 改成：内层是 `*url.Error` ⇒ 交回**副本**（URL 走脱敏、内层理由走 `proxyErrText`）；不是 `*url.Error` ⇒ 原文本本来就干净才交回原错误，否则交回「文本已脱敏、**不再往下 Unwrap**」的包装 ⇒ 顶层文本与**链**两头都不许有原始地址。 |
| **I-2** 账本四行状态用了词表外的 `done` | **修** | M398 / M402 / M404 / M405 四行 `done（commit `3bc8dd1` —— ` → `fixed（commit `3bc8dd1`）—— `；`python docs/orchestration/check_minor_status.py` ⇒「状态未落三类: **0**」。 |
| **M-a** `internal/pool/authrefresh` 的 `redactedError.Unwrap` 是同一个洞的第三处 | **修**（与 I-1 同批） | `Unwrap` 改成：内层是 `*auth.APIError` ⇒ 交回**副本**（`Status` / `Code` 留着 ⇒ `errors.As(err, &auth.APIError)` 的判定不受影响；**未脱敏的 `Raw` 清空**）；不是 APIError ⇒ 交回「文本已脱敏、不再往下 Unwrap」的包装。 |
| **协调方特批** `internal/proxy/probe.go:103` 的 `set proxy: %w` 直拼（同一个洞的第四处） | **修** | 改走本文件新增的 `proxySetError`（顶层文本 + **错误链**两头都脱敏）；形状知识走 `internal/proxy` 自己的 `Redact`（= `internal/util.RedactProxy`）⇒ **没有另写形状判定**。 |
| **M723** 四段式**形态不同**的回显挡不住 | **记账本** | 事实/触发条件/处置建议写进 `docs/orchestration/deferred-minors.md`（M723，状态 `todo`）：今天**不可达**（上游 `connect.go:99-105` 是逐字回显我们传进去的那一串）⇒ 属形态边界。 |
| **M724** 卡片要求的变异①（只改调用点）不会让任何用例变红 | **记账本** | M724（状态 `todo`）：根因是那条分支**今天不可达**且客户端不可注入 ⇒ **不是执行者造假**，是**验收条款的措辞问题**。 |
| **M725** 两个包的脱敏形状不一致 + `urlInTextRe` 抹掉上游示例 URL 的 userinfo | **记账本** | M725（状态 `todo`）：不漏凭据 ⇒ 一致性/诊断价值问题 ⇒ 不阻塞。 |
| **M726** `check_minor_status.py` 在 GBK 控制台上崩 ⇒ 退出码恒为 1 | **记账本** | M726（状态 `todo`）：实测 `PYTHONIOENCODING=utf-8` ⇒ 退出码 0；默认 GBK ⇒ `UnicodeEncodeError` ⇒ 退出码 1。 |

---

## 三、改了什么（file:line）

> 行号对应本轮的实现提交 `c14c575`。

### ① `internal/imgapi/imgapi.go`（I-1）

| 位置 | 改动 |
|---|---|
| `:34` | import 加 `net/url`（`Unwrap` 要认 `*url.Error`）。 |
| `:256-265` `proxyError` | `proxyErr` 多一个 `raw` 字段（**原始**地址，只用于逐字替换，**绝不**进文本）。 |
| `:272-280` `proxyErr` | 结构体多 `raw` 字段 + 注释写明「Unwrap 交回的是脱敏副本，不是原错误」。 |
| `:300-315` `Unwrap` | **新逻辑**（见下）。 |
| `:324-336` `proxyInnerErr` | **新类型**：「文本已脱敏、**不再往下 Unwrap**」的内层错误（`Unwrap` 返 `nil`）。 |

```go
func (e *proxyErr) Unwrap() error {
	if e.err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(e.err, &ue) && ue != nil {
		ue2 := *ue
		ue2.URL = redactURL(ue.URL)          // ← 脱敏副本:URL 走脱敏
		if ue2.Err != nil {
			ue2.Err = &proxyInnerErr{err: ue2.Err, text: proxyErrText(e.raw, ue2.Err)}
		}
		return &ue2
	}
	if e.text == strings.TrimSpace(e.err.Error()) {
		return e.err                          // ← 原文本本来就干净 ⇒ 才允许交回原错误
	}
	return &proxyInnerErr{err: e.err, text: e.text}  // ← 不干净 ⇒ 断链(交回脱敏文本)
}
```

### ② `internal/auth/auth.go`（I-1）

| 位置 | 改动 |
|---|---|
| `:11` | import 加 `errors`（`Unwrap` 要 `errors.As`）。 |
| `:219-226` `proxySetError` | `proxyErr` 多 `raw` / `norm` 两个字段（两种形态都用于逐字替换）。 |
| `:235-247` `proxyErr` | 同上（注释写明「Unwrap 交回脱敏副本」）。 |
| `:262-277` `Unwrap` | 同 imgapi，**URL 走 `util.RedactProxy`**（形状知识仍只有 `internal/util` 一份 ⇒ 与 `internal/imgapi` 的 `redactURL` 口径不同这一点登记为 **M725**）。 |
| `:285-297` `proxyInnerErr` | 新类型（同 imgapi）。 |

### ③ `internal/pool/authrefresh/authrefresh.go`（M-a）

| 位置 | 改动 |
|---|---|
| `:190-195` `redactedError` | 注释改写（不再是「保住原始错误链」）。 |
| `:209-221` `Unwrap` | **新逻辑**：内层是 `*auth.APIError` ⇒ 交回**副本**（`cp := *apiErr; cp.Raw = ""`）⇒ `errors.As(err, &auth.APIError)` 的结构化判定（`Status` / `Code`）不受影响；不是 APIError ⇒ 交回 `redactedInner`（脱敏文本，链到此为止）。 |
| `:226-236` `redactedInner` | 新类型（`Unwrap` 返 `nil`）。 |

### ④ `internal/proxy/probe.go`（第四处，协调方特批并入）

| 位置 | 改动 |
|---|---|
| `:104-109` | `fmt.Errorf("set proxy: %w", err)` → `proxySetError(proxyURL, err)`。 |
| `:219-225` `proxySetError` | 新函数：地址走 `Redact`（= `internal/util.RedactProxy`），理由走 `proxyErrText`。 |
| `:234-244` `proxyErr` | 新类型（与前两处同构，但脱敏走本包的 `Redact`）。 |
| `:258-273` `Unwrap` | 同上（URL 走 `Redact`）。 |
| `:281-292` `proxyInnerErr` | 新类型。 |
| `:298-308` `proxyErrText` | 新函数：逐字替换 + `proxyURLInTextRe` → `Redact`。 |
| `:311` `proxyURLInTextRe` | 新正则（文本里夹带的 URL）。 |
| `:6` / `:11` / `:12` | import 加 `errors` / `net/url` / `regexp`。 |

---

## 四、补上的测试（原来**一条都没有** ⇒ 评审的变异④「摘掉 Unwrap 全仓仍绿」）

| 包 | 用例 | 断言 |
|---|---|---|
| `internal/imgapi` | `proxy_test.go` `TestProxyErrorChainCarriesNoProxyPassword` | `errors.Unwrap(err).Error()` 与 `errors.As(err, &ue)` 的 `ue.URL` **各一条**「占位口令不出现」+「host:port 还在」 |
| `internal/auth` | `proxy_test.go` `TestProxyErrorChainCarriesNoProxyPassword` | 同上 |
| `internal/pool/authrefresh` | `proxy_test.go` `TestRedactedErrorChainCarriesNoCredentials` | 链里**邮箱与代理口令**都不出现 |
| `internal/pool/authrefresh` | `proxy_test.go` `TestRedactedErrorChainKeepsAPIError` | `errors.As(out, &got)` 仍拿到 `*auth.APIError` 且 `Code` / `Status` 不丢 + 链里不许有邮箱 |
| `internal/proxy` | `probe_test.go` `TestProxySetErrorChainCarriesNoPassword` | 同 imgapi/auth |

⚠️ 断言只查「**真实值不出现**」与「**该保留的还在**」（host:port），
**不**断言「`xxxxx` 出现没出现」（恒真）。
占位口令 `not-a-real-pw-4821` **不带任何凭据词**，主机用 **127.0.0.1**
⇒ 不会被 `redactSecrets` 的「标签=值」规则或邮箱规则顺手抹掉 ⇒ 断言**不是恒真**。

---

## 五、变异自证（证据）

**环境**：仓库外干净拷贝 `/tmp/x10-fix1/repo`（`git archive HEAD | tar -x -C`）。
⚠️ 本机 `core.autocrlf=true` ⇒ 导出文件**全是 CRLF**（实测四个文件 `crlf=393/546/235/311, lone_lf=0`）
⇒ 变异脚本按目标文件的行尾自动转换锚点，并**断言锚点命中次数 == 1**（不唯一就拒绝写入）。
⚠️ 拷贝放在 `<tmp>/repo` 这种**带 `go.mod`** 的目录里 ⇒ 不触发 golang.org/issue/26708。

原始 sha1：

```
c6fa9f94f50d8c73fc05e68a45cbda5bfd6cb574 *internal/imgapi/imgapi.go
676287c2d94e8112b4f44bae60e208d48a01b255 *internal/auth/auth.go
3e0f93c163038c5fac61ebe794775d0a9b1d6274 *internal/pool/authrefresh/authrefresh.go
4c32984114759209c8c54cb1502d73532fca5559 *internal/proxy/probe.go
```

| # | 变异 | 锚点命中 | 编译 | 红了哪条（真实输出） | 还原后 sha1 | 还原后全量 |
|---|---|---|---|---|---|---|
| ① | **`internal/imgapi` 的 `proxyErr.Unwrap` 交回原错误**（摘掉脱敏副本） | **1** | ✅ BUILD_OK | ✅ `TestProxyErrorChainCarriesNoProxyPassword`：`proxy_test.go:129: 错误链里出现了代理口令:"parse \"http://testuser:not-a-real-pw-4821@127.0.0.1:18080\": invalid port \":x\" after host"` | `c6fa9f94…574` ✔ | ✅ 全绿 |
| ② | **同上，`internal/auth`** | **1** | ✅ | ✅ `TestProxyErrorChainCarriesNoProxyPassword`：`proxy_test.go:143: 错误链里出现了代理口令:"parse \"http://testuser:not-a-real-pw-4821@127.0.0.1:18080\": invalid port \":x\" after host"` | `676287c2…255` ✔ | ✅ 全绿 |
| ③ | **同上，`internal/pool/authrefresh` 的 `redactedError.Unwrap`** | **1** | ✅ | ✅ **两条**同时红：`TestRedactedErrorChainCarriesNoCredentials`：`proxy_test.go:105: 错误链里出现了邮箱:auth: set proxy for leaky@example.com: parse "http://testuser:not-a-real-pw-4821@127.0.0.1:18080": invalid port ":x" after host"`；`TestRedactedErrorChainKeepsAPIError`：`proxy_test.go:148: 错误链里出现了邮箱:auth: /oauth/token status 400: invalid_grant: {"error":"invalid_grant","email":"leaky@example.com"}` | `3e0f93c1…274` ✔ | ✅ 全绿 |
| ④ | **同上，`internal/proxy/probe.go`** | **1** | ✅ | ✅ `TestProxySetErrorChainCarriesNoPassword`：`probe_test.go:84: 错误链里出现了代理口令:"parse \"http://testuser:not-a-real-pw-4821@127.0.0.1:18081\": invalid port \":x\" after host"` | `4c329841…559` ✔ | ✅ 全绿 |
| ⑤ | **`internal/imgapi` 的代理错误分支改回原样**（调用点 + helper 体，两处各命中 1） | **1 / 1** | ✅ | ✅ `TestProxyErrorTextCarriesNoProxyPassword`：`proxy_test.go:60: 错误文本里出现了代理口令:"imgapi: set proxy: http://testuser:not-a-real-pw-4821@127.0.0.1:18080: invalid url \`http://testuser:not-a-real-pw-4821@127.0.0.1:18080\`, …"`（**链那条用例也一起红**） | `c6fa9f94…574` ✔ | ✅ 全绿 |
| ⑥ | **`internal/auth` 的 `got` 改回未脱敏** | **1** | ✅ | ✅ `TestProxyNotAppliedErrorRedactsBothSides`：`proxy_test.go:52: 错误文本里出现了代理口令:"auth: proxy not applied (want http://testuser:xxxxx@127.0.0.1:18080, got \"http://testuser:not-a-real-pw-4821@127.0.0.1:18081\")"` | `676287c2…255` ✔ | ✅ 全绿 |
| ⑦ | **`internal/pool/authrefresh` 清单里规范形态那一项删掉** | **1** | ✅ | ✅ `TestRedactCredentialsRemovesNormalizedProxyForm`：`proxy_test.go:33: 错误文本里出现了代理口令:auth: proxy not applied (want http://testuser:not-a-real-pw-4821@127.0.0.1:18080, got "")` | `3e0f93c1…274` ✔ | ✅ 全绿 |

⇒ **七条全部：编译过、真红（断言失败，不是编译错、不是 panic）、逐字节还原（sha1 一致）、还原后全量绿。**
还原方式：`cp` 备份副本回原处（**不是** `git checkout` / `git restore`）。

---

## 六、账本

### 6.1 I-2：四条状态改回词表内

| 条目 | 改前 | 改后 |
|---|---|---|
| M398 / M402 / M404 / M405 | `done（commit `3bc8dd1` —— …）` | `fixed（commit `3bc8dd1`）—— …` |

`python docs/orchestration/check_minor_status.py`（**UTF-8 控制台**）⇒

```
条目数: 725
有状态行: 725
已分诊(fixed/accepted/todo): 725
缺状态行: 0
状态未落三类: 0
⇒ 全部 725 条都有明确状态。
```

⚠️ 默认 **GBK** 控制台上脚本仍会在最后一行崩（`UnicodeEncodeError`）⇒ 退出码 1
⇒ 那是 **M726**（已登记），与账本内容无关。

### 6.2 新增四条 Minor（状态一律 `todo`）

| 编号 | 一句话 |
|---|---|
| **M723** | 四段式代理**形态不同**的回显挡不住（今天不可达：上游 `connect.go:99-105` 逐字回显） |
| **M724** | 卡片要求的变异①（只改调用点）不会让任何用例变红 —— **验收条款措辞问题**，不是实现缺陷 |
| **M725** | `internal/imgapi`（抹整个 userinfo）与 `internal/auth`（保留用户名）**脱敏形状不一致** + `urlInTextRe` 抹掉上游示例 URL 的 userinfo |
| **M726** | `check_minor_status.py` 在 GBK 控制台上打印 `⇒` 崩掉 ⇒ 退出码恒为 1 |

---

## 七、边界与遗留疑虑

### 7.1 边界确认（没碰）

本轮**只**改了 4 个源文件 + 4 个测试文件：
`internal/imgapi/imgapi.go`、`internal/auth/auth.go`、`internal/pool/authrefresh/authrefresh.go`、
`internal/proxy/probe.go`（外加各自的 `_test.go`），外加账本与报告。
⇒ **没碰**：`internal/util`（一个字都没改 —— 形状知识的唯一 owner）、
`internal/cliconf`、`internal/httpclient/bogdanfinn`、`cmd/**`、
`internal/pool/{refresh,expiry}.go`、卡片 frontmatter（状态由协调方改）。

⚠️ `internal/proxy` 的**其它逻辑与形状判定一个字没动** —— 只在 `probe.go` 里加了
这一处代理错误要用的东西（`proxySetError` / `proxyErr` / `proxyInnerErr` / `proxyErrText`），
脱敏一律走本包已有的 `Redact`（= `internal/util.RedactProxy`）。

### 7.2 遗留疑虑

1. ⚠️ **断链的代价**：`proxyErr` 的内层**不是** `*url.Error` 时，若原文本不干净就**断链**
   ⇒ 对那个内层错误的 `errors.Is` / `errors.As` 失效。
   评审已 grep 全部调用点：**今天无人匹配它**，且该分支不可达 ⇒ 风险低。
   `*url.Error` 那条走**副本** ⇒ `errors.As` 仍能拿到（字段值相同），但**指针相等**判断会失效
   （仓内无此用法）。
2. ⚠️ **`internal/auth` 的 `errors.As(err, &auth.APIError)` 语义保住了** ——
   `redactedError.Unwrap` 交回 `*auth.APIError` 的**副本**（`Status` / `Code` 留着），
   池侧 `deadCode` 的判定不受影响（`internal/pool/authrefresh/authrefresh.go:110`）。
   ⚠️ 但副本里 **`Raw` 被清空**（那是未脱敏的原始响应体）⇒
   `errors.As` 之后**读不到 Raw** ⇒ 想看原始响应体的人拿不到了
   （仓内目前无人读 `.Raw`；`internal/auth` 自己的文档也写着「直接打印 Raw 会把凭据打出去」）。
3. ⚠️ **「上游改写回显形态」那一层仍然挡不住**（= **M723**）：
   脱敏只对「逐字相同」的地址与「像 URL 的片段」生效；
   上游若回显四段式且形态与我们传进去的不同 ⇒ 文本里会带口令。
   今天不可达（上游逐字回显），触发条件与处置建议已写进账本。
4. ⚠️ **「拆开回显 / 换编码」那一层仍然挡不住**：口令被拆成碎片或换别的编码时，
   本卡**不做**识别（那是无限战线）⇒ 权威兜底仍在 `internal/auth` 那一层的自由文本脱敏（另开卡）。
5. ⚠️ **评审建议的「把账本状态行里那句旧的『为什么可以留』改成本卡给出的一句理由」本轮没做** ——
   协调方本轮简报明确写的是「**把这四行的 `done` 改成 `fixed`,其余文字一个字不动**」⇒
   按简报执行（只改了状态字段）。若要一并改那四段正文，是**四处替换**，请协调方拍板。
6. ⚠️ **M725（两包脱敏形状不一致）本轮没改**：协调方本轮只要求修 I-1 / I-2 / M-a / probe.go，
   M725 的处置方向（统一成 `util.RedactProxy`、收窄 `urlInTextRe`）会动到 `internal/imgapi`
   的既有行为 ⇒ 留给下一轮。

---

## 八、验收命令与结论

```bash
cd "D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates"
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
go build ./... && go vet ./... \
  && go test ./internal/imgapi/... ./internal/auth/... ./internal/pool/... -count=1
```

⇒ **全绿**；全仓 `go build ./... && go vet ./... && go test ./... -count=1` 也**全绿**
（每一条变异还原后都重跑了一遍，同样全绿）。

- 测试**全部离线**（纯函数 + `httptest`），**不继承 `OPENAI_*`**（新用例显式 `t.Setenv(..., "")`）；
- 测试里**没有真实凭据**（占位口令 `not-a-real-pw-4821`、占位账号 `testuser`、主机 `127.0.0.1`）。

---

## 九、提交清单（本轮）

| 提交 | 内容 |
|---|---|
| `c14c575` | `fix(security): 错误链里不许留原始代理地址(X-10 修复轮 1/5 · I-1 / M-a)` —— 4 个源文件 + 4 个测试文件 |
| `5b6d4ed` | `docs(ledger): X-10 修复轮 1/5 —— 四条状态改回 fixed + 登记 M723~M726` —— 1 个文件 |
| `（本提交）` | `docs(report): X-10 修复轮 1/5 报告` —— 本文件 |
