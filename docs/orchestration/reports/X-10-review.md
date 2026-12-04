# X-10 复评报告 · 代理错误分支的凭据面收口

- **卡片**：[X-10](../tasks/X-10.md) · **基线**：`fb19f9b` · **HEAD**：`7886b57` · **实现提交**：`3bc8dd1`
- **评审对象**：`internal/imgapi/imgapi.go`、`internal/auth/auth.go`、`internal/pool/authrefresh/authrefresh.go` + 三个 `proxy_test.go` + 账本那四行
- **评审环境**：仓库外干净拷贝 `C:/Users/admin/AppData/Local/Temp/x10-review/repo`（`git archive 7886b57` 导出 ⇒ **CRLF**，多行锚点按 CRLF 写；`go.mod` 在目录内 ⇒ 不触发 golang.org/issue/26708）
- **基线**：拷出后 `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **32 个包全绿**

---

### 结论

① **规格符合性 ❌**（对照卡片「结果（完成的定义）」五条：**2 条达标、3 条部分达标**）——
第 2 条（`want`/`got` 口径一致）、第 3 条（脱敏清单覆盖两种形态）达标；
第 1 条（代理错误分支里原始地址**一个都不许出现**）**只在 `Error()` 文本层达标**，**错误链层不达标**（I-1）；
第 4 条（每一条都有测试钉住）**在调用点层面不成立**（M-c）、**错误链这一面完全没有测试**（变异 ④ 全绿）；
第 5 条（报告写清「拆开回显 / 换编码」的边界）达标。

② **代码质量：需修** —— 2 条 **Important**（I-1 错误链仍带原始代理口令、I-2 账本状态词用了词表外的 `done` 并把仓内检查器打出 4 条未分诊），
另有 3 条 **Minor**（M-a 同洞第三处、M-b 四段式异形回显、M-c 证据偏差）与 2 条范围外观察。

**能不能归档：不能直接归档** —— 必先修 **I-1** 与 **I-2**（M-a 建议并进 I-1 一起修）；M-b / M-c 可记账本 Minor。

---

## 逐条裁决

### Q1 · 错误**链**里仍留着原始代理地址 ⇒ **确认是缺陷**（Important，非 Critical）

**独立复现（仓库外拷贝 + 探针打在真实代码上，不是正则副本）**

`internal/imgapi`（探针放在包内的 `zz_probe_test.go`，跑完即删）：

```
A Error()          = "imgapi: set proxy: http://probeuser:xxxxx@127.0.0.1:18081: parse \"<proxy>\": invalid port"
A Unwrap().Error() = "parse \"http://probeuser:not-a-real-pw-4821@127.0.0.1:18081\": invalid port"   ❌ 带口令
A As(*url.Error).URL = "http://probeuser:not-a-real-pw-4821@127.0.0.1:18081"                            ❌ 带口令
```

`internal/auth`：

```
B Error()          = "auth: set proxy: http://probeuser:xxxxx@127.0.0.1:18081: parse \"<proxy>\": invalid port"
B Unwrap().Error() = "parse \"http://probeuser:not-a-real-pw-4821@127.0.0.1:18081\": invalid port"      ❌ 带口令
B As(*url.Error).URL = "http://probeuser:not-a-real-pw-4821@127.0.0.1:18081"                            ❌ 带口令
```

⇒ **协调方 Q1 的实测成立**，`internal/imgapi/imgapi.go:283` 与 `internal/auth/auth.go:242` 两处
`func (e *proxyErr) Unwrap() error { return e.err }` **原样交回上游那个带地址的错误**。

**同包先例就在眼前**：`internal/imgapi/assets.go:164-190` 的 `safeErr.Unwrap` 明确写了理由 ——
「调用方若写 `var ue *url.Error; errors.As(err, &ue)`，再打印 `ue.Error()` 或 `ue.URL`，**签名又出来了** ——
`safeErr.Error()` 给的文本是干净的，**可错误链里还留着脏的那一份**」⇒ 它在 `Unwrap` 时交回一份**脱敏副本**。
新的 `proxyErr` **没有**照做 ⇒ 这是**同一种缺陷的第二次发生**，不是「另一种风格」。

**严重级别：Important（不是 Critical），理由三条**
1. **今天不可达**：`tls-client v1.15.1` 的 `SetProxy` 把解析错误吞掉了（已复核 `client.go:311-326`：
   `err != nil ⇒ 回滚 ⇒ return c.applyProxy()` ⇒ 回滚成功 ⇒ 返回 `nil`）
   ⇒ 这两条分支今天拿不到带地址的错误 ⇒ **不是正在流血的洞**；
2. **仓内没有消费者**：全仓 `errors.As` / `errors.Unwrap` 的调用点（`internal/gateway/errors.go:196`、
   `internal/gateway/server.go:197/219/256/268`、`internal/pool/errmap/errmap.go:40`、
   `internal/pool/authrefresh/authrefresh.go:110` …）**没有一处**去 `errors.As(err, &url.Error)`；
   日志/巡检/对外响应全部只取 `err.Error()`（**顶层文本是干净的**）⇒ 今天不会真的被打出去；
3. 但**正是本卡为那一天存在的**（卡片「协调方备注」§②：上游一改这几条分支就活过来）
   ⇒ 一旦活过来，任何 `errors.As` + 打印 `ue.URL` 的调用方都会把**代理口令**抄进日志
   ⇒ 卡片第 1 条「原始地址一个都不许出现」在**错误链层**不成立。

**最小修法方向（方向 + 风险，不写代码）**

> **方向**：把 `proxyErr.Unwrap` 从「原样交回」改成「**交回一份脱敏副本**」，
> 形状照抄 `internal/imgapi/assets.go` 的 `safeErr.Unwrap`（同包已有先例，不是新发明）：
> - 内层是 `*url.Error` ⇒ 交回一份**副本**：`URL` 走脱敏（`internal/imgapi` 用包内 `redactURL`、
>   `internal/auth` 用 `util.RedactProxy`——**形状知识仍然只有 `internal/util` 一份**），
>   内层 `Err` 的文本走该包已有的 `proxyErrText`（而不是 `safeTransportError`，因为这里要抹的是**代理地址**）；
> - 内层**不是** `*url.Error`（上游 `newConnectDialer` 的 `invalid url \`…\`` 就是 `errors.New`，**不可复制**）
>   ⇒ 要么把链**断在这里**（`Unwrap` 返 `nil`），要么只交回一个「文本已脱敏、不再往下 `Unwrap`」的包装
>   —— 二选一，但**不能**再交回原错误。
> - 判据可以用「**脱敏后文本 == 原文本 ⇒ 原文本本来就干净 ⇒ 才允许交回原错误**」这条规则
>   （`internal/imgapi` 的 `proxyErr` 已有 `text` 字段，`internal/auth` 同理 ⇒ 不必加字段）。
>
> **风险**：
> - 断链 ⇒ `errors.Is` / `errors.As` 对**那个内层错误**失效。今天仓内无人匹配它（已 grep 全部调用点），
>   且该分支不可达 ⇒ **风险低**；真要保语义，可只对「脱敏后 == 原文本」的干净内层保留原错误。
> - `*url.Error` 的**副本**会与原错误**不是同一个指针** ⇒ `errors.As` 拿到的是副本（字段值相同），
>   `err == ue` 这类**指针相等**判断会失效（仓内无此用法）。
> - `internal/auth` 那份**没有** `safeErr` 这样的现成脱敏副本 ⇒ 需自己拼一份，**形状知识仍走 `internal/util`**（不许另写）。
>
> **顺带必须补的测试**（现在完全没有）：断言**错误链**里不出现占位口令 ——
> 对 `errors.Unwrap(err).Error()` 与 `errors.As(err, &ue)` 拿到的 `ue.URL` **分别**断言
> 「占位口令 `not-a-real-pw-4821` 不出现」（**不要**断言「`xxxxx` 出现」——恒真）。
> 见变异 ④：这条断言**目前一条都没有**，摘掉 `Unwrap` 全仓仍绿。

**`internal/pool/authrefresh` 的 `redactedError` 是不是同一个洞的第三处？⇒ 是（Minor，见 M-a）**

`internal/pool/authrefresh/authrefresh.go:199` `func (e *redactedError) Unwrap() error { return e.err }`
⇒ 探针实测（`redactCredentials` 真的抹掉了东西时才会建 `redactedError`）：

```
C Error()          = "auth: set proxy for ***: parse \"http://testuser:not-a-real-pw-4821@127.0.0.1:18081\": invalid port"
C Unwrap().Error() = "auth: set proxy for leaky@example.com: parse \"http://testuser:not-a-real-pw-4821@127.0.0.1:18081\": invalid port"  ❌ 邮箱 + 代理口令
C As(*url.Error).URL = "http://testuser:not-a-real-pw-4821@127.0.0.1:18081"                                                                                          ❌ 带口令
```

⇒ **同一个洞的第三处**（`errors.As(*auth.APIError)` 这条语义要保住，但**不等于**可以把脏的原错误整条交回链里）。
最小方向：`Unwrap` 只在**原文本本来就干净**时交回原错误；否则交回一份 `*auth.APIError` 的**副本**（`Message` 已脱敏）
—— `APIError` 是本仓自己的结构体（`internal/auth/errors.go:78`），复制它不破坏 `errors.As` 的结构化判定。

---

### Q2 · `set proxy` 分支的错误面**没有完整收口**

逐面枚举（以 `internal/imgapi/imgapi.go:138` / `internal/auth/auth.go:164` 两条分支为例）：

| 面 | 干净？ | 证据 |
|---|---|---|
| `Error()` 文本 | ✅ | 探针 A/B：`"imgapi: set proxy: http://probeuser:xxxxx@127.0.0.1:18081: parse \"<proxy>\": …"` |
| 外层 `%w` 包装后的文本 | ✅ | 外层只是 `err.Error()`（顶层文本干净） |
| `%v` / `%s` / `%+v` 打印顶层错误 | ✅ | 同上 |
| **`errors.Unwrap(err).Error()`** | ❌ | 探针 A/B：**带口令** |
| **`errors.As(err, &ue)` → `ue.URL` / `ue.Error()`** | ❌ | 探针 A/B：**带口令** |

⇒ **答案是「否」**：文本层收口了，**错误链层没有** ⇒ 卡片第 1 条「原始地址一个都不许出现」**未达成**。
另外还有一处**同分支内的不对称**（`internal/imgapi` 与 `internal/auth` 的 `proxyErrText` 抹法不同）：
`internal/imgapi` 用包内 `redactURL`（**整个 userinfo 抹掉**：`http://user:pass@host` → `http://host`），
`internal/auth` 用 `util.RedactProxy`（**保留用户名**：`http://user:xxxxx@host`）
⇒ 同一个仓库里两条同义错误文本的脱敏形状**不一致**（不漏凭据，只是可读性/一致性）⇒ 记 Minor（M-d 一并）。

---

### Q3 · 四段式代理被上游**换种写法**回显 ⇒ **会漏，但是理论形态**（Minor）

**协调方实测成立（我复现了，形状更全）**（探针打真实代码）：

```
① 上游原样回显(我们传 URL 形态) => "imgapi: set proxy: http://testuser:xxxxx@127.0.0.1:18080: invalid url `<proxy>`, …"      ✅ 干净
② 四段式**异形**回显            => "imgapi: set proxy: http://testuser:xxxxx@127.0.0.1:18080: invalid url `127.0.0.1:18081:probeuser:not-a-real-pw-4821`, …"  ❌ 带口令
③ 四段式**同形**(我们传四段式)   => "imgapi: set proxy: 127.0.0.1:18081:probeuser:xxxxx: invalid url `<proxy>`"                            ✅ 干净
```

**真实调用路径上会不会发生？⇒ 不会（当前上游版本）**

已复核上游源码（`tls-client@v1.15.1`）：
- `connect.go:105`：`errors.New("invalid url \`" + proxyUrlStr + "\`, make sure to specify full url like …")`
  —— **回显的就是传进去的那一串**（逐字）；
- `connect.go:99-101`：`url.Parse` 失败 ⇒ 返回 `*url.Error{Op:"parse", URL: proxyUrlStr}`
  —— `URL` 字段**也是传进去的那一串**（逐字，不做转义/改写）。

⇒ 我们传给 `SetProxy` 的：
- `internal/imgapi` ⇒ `cfg.Proxy` **原样**（`internal/imgapi/imgapi.go:134`）
- `internal/auth` ⇒ `proxy.Normalize(cfg.Proxy)` 的结果（`internal/auth/auth.go:160`），
  而 `proxyErrText` **两种形态都逐字替换**（`internal/auth/auth.go:260-266`：`for _, addr := range []string{rawProxy, norm}`）

⇒ **回显 == 我们传进去的那一串 ⇒ 逐字替换必然命中** ⇒ 形态不同的情况**在真实路径上不存在**。
（`util.RedactProxy` 认四段式这件事，只在**我们自己**拼地址时起作用（`addr` 字段），不负责判「上游回显的形态」。）

⇒ **裁决：Minor / 记账本**。理由：① 真实路径不可达；② 要它发生需要上游**改写**地址（换版本/换语义），
那时应当由**新的一次收口**处理，而不是现在猜；③ 卡片的既定方向「宁可丢诊断信息也不能漏凭据」针对的是
**已知可达**的形状，不是无限形态。
⚠️ 但**必须写进账本**：一旦上游改写回显形态（例如把 userinfo 拆开、或者先 `url.Parse` 再 `u.String()`），
第 ② 行那种漏就会变成活的。

---

### Q4 · **测试牙**：变异矩阵（**独立做，不采信执行者报告**）

环境：仓库外干净拷贝 `…/Temp/x10-review/repo`（`git archive 7886b57`）。
所有变异都：**锚点唯一（脚本断言 hit==1，否则拒绝写入）**、**`go build ./...` 通过**、
**用例真红（断言失败，不是编译错、不是 panic）**、**逐字节还原 + sha1 校验**、**还原后全量绿**。
还原方式：备份副本 `cp` 回原处（**不是** `git checkout`/`git restore`），还原后 sha1 与拷出时一致。

| # | 变异 | 锚点（命中数） | 编译 | 红了哪条 | 还原 sha1 |
|---|---|---|---|---|---|
| ①a | **`internal/imgapi` 的 `set proxy` 分支改回原样**（`proxyError(...)` → `fmt.Errorf("imgapi: set proxy: %w", err)`） | `return nil, proxyError("set proxy", cfg.Proxy, err)` → `return nil, fmt.Errorf("imgapi: set proxy: %w", err)`（**hit=1**） | ✅ BUILD_OK | ❌ **没有任何用例变红**（`go test ./internal/imgapi/... -count=1` ⇒ `ok`） | `7f267632dba50fc6385bf9141867d3d202a67553` ✔ |
| ①b | ①a **再**把 `proxyError` 的 helper 体改回原样（`addr: rawProxy` / `text: err.Error()`） | 两处各 hit=1 | ✅ | ✅ `TestProxyErrorTextCarriesNoProxyPassword`：`proxy_test.go:59: 错误文本里出现了代理口令:"imgapi: set proxy: http://testuser:not-a-real-pw-4821@127.0.0.1:18080: invalid url \`http://testuser:not-a-real-pw-4821@127.0.0.1:18080\`, …"` | 同上 ✔ |
| ② | **`internal/auth` 的 `got` 改回未脱敏**（`proxy.Redact(got)` → `got`） | `proxy.Redact(got))` → `got)`（**hit=1**） | ✅ | ✅ `TestProxyNotAppliedErrorRedactsBothSides`：`proxy_test.go:51: 错误文本里出现了代理口令:"auth: proxy not applied (want http://testuser:xxxxx@127.0.0.1:18080, got \"http://testuser:not-a-real-pw-4821@127.0.0.1:18081\")"` | `98117965b51912a1e948669f3a45c14fa7c49c61` ✔ |
| ③ | **`internal/pool/authrefresh` 清单里规范形态那一项删掉** | `acc.ProxyURL, normalizedProxy(acc.ProxyURL)}` → `acc.ProxyURL}`（**hit=1**） | ✅ | ✅ `TestRedactCredentialsRemovesNormalizedProxyForm`：`proxy_test.go:29: 错误文本里出现了代理口令:auth: proxy not applied (want http://testuser:not-a-real-pw-4821@127.0.0.1:18080, got "")` | `691915971cbf5103d7ef343a841c535e9f292432` ✔ |
| ④（**我加的**） | **摘掉 `internal/imgapi` 的 `proxyErr.Unwrap`** | `// Unwrap 交回原始错误,保住 errors.Is / errors.As 的语义。\nfunc (e *proxyErr) Unwrap() error { return e.err }` → 空（**hit=1**） | ✅ BUILD_OK | ❌ **没有任何用例变红**（`ok gptrgtry/internal/imgapi 0.484s`） | 还原后 sha1 ✔ |
| ⑤（我加的） | `internal/imgapi` 的 `proxy not applied` 的 `got` 改回未脱敏（**X-6 的代码**，范围外参考） | `redactProxy(cfg.Proxy), redactProxy(got))` → `redactProxy(cfg.Proxy), got)`（**hit=1**） | ✅ | ❌ 没有任何用例变红（真实路径 `got` 恒为空串 ⇒ 脱不脱敏结果一样） | ✔ |
| ⑥（我加的） | `internal/imgapi` 的 `proxy not applied` 的 `want` 改回未脱敏（**端到端用例的牙**） | `redactProxy(cfg.Proxy), redactProxy(got))` → `cfg.Proxy, redactProxy(got))`（**hit=1**） | ✅ | ✅ `TestNew_ProxyErrorCarriesNoProxyPassword`：`proxy_test.go:93: 错误文本里出现了代理口令:"imgapi: proxy not applied (want ftp://testuser:not-a-real-pw-4821@127.0.0.1:18080, got \"\")"` | ✔ |

**还原后全量**：`go build ./... && go vet ./... && go test ./... -count=1` ⇒ **32 个包全 `ok`**（无一条非 `ok`）。

**结论**

- **变异 ②③ 的牙是真的**（执行者报告属实）；**变异 ① 的证据与卡片字面要求有偏差**：
  卡片《验收》写的是「把 `internal/imgapi` 的代理错误分支改回原样 ⇒ 对应用例必须变红」，
  而**只改分支（调用点）不会让任何用例变红**（①a）—— 真正变红的是**连 `proxyErr` 的 helper 体一起改**（①b）。
  原因：纯函数用例钉的是 `proxyError(...)` 这个**拼装函数**，端到端用例走的是**另一条**分支
  （`proxy not applied`，因为上游把 `set proxy` 的错误吞了）⇒ **调用点本身没有测试牙**。
  ⚠️ 这不是执行者偷懒：按协调方「不许伪造上游行为」的口径，那条分支**今天不可达**，
  且 `imgapi.New` 用的是 `bogdanfinn.NewStdClient()`（**不可注入**）⇒ 在不重构的前提下**钉不住**。
  ⇒ 记 **Minor（M-c）**，建议在账本里写清「调用点不可达 ⇒ 形状由纯函数用例钉住」。
- **变异 ④ 是 Q1 那个洞「没有测试牙」的直接证据**：把 `Unwrap` 整个摘掉（`errors.Is`/`errors.As` 语义全断），
  **全仓测试仍全绿** ⇒ 既说明**错误链这一面没有任何断言**，也说明**当前用例对 `errors.Is/As` 语义零依赖**
  （⇒ 修 I-1 时断链的风险确实低）。

---

### Q5 · 全仓还有没有别的面会把**原始代理地址**打出去

**结论：文本面已收口；只剩「错误链」这一条通道（= I-1）。**

逐处核过：

| 位置 | 判定 |
|---|---|
| `internal/gateway/server.go:262-288` `failureSummary` | ✅ 只输出「分类 + 状态码」，**不带原始错误文本**（`errors.As` 拿不到 `*imgapi.Error` ⇒ 返回 `"unknown"`） |
| `internal/gateway/server.go:250-259` `upstreamMessage` | ✅ 只用已脱敏的 `imgapi.Error.Message`，其它一律固定文案 |
| `internal/pool/errmap/errmap.go:40` | ✅ 只做 `errors.As(&imgapi.Error)` + `errors.Is` 分类，**不打印文本**；代理错误不是 `*imgapi.Error` ⇒ 落 `transient` |
| `internal/pool/refresh.go:224` / `quota.go:258` / `expiry.go:170`（巡检报告 `Reason: err.Error()`） | ✅ 只取**顶层文本**（干净）。`refresh` 那条经 `authrefresh.redactCredentials` 再抹一遍（清单已含原始形态 + 规范形态） |
| `internal/pool/authrefresh/authrefresh.go:146-163` | ✅ 文本层已抹；⚠️ **错误链层漏**（= M-a） |
| `internal/httpclient/bogdanfinn/tls_client.go:29` `NewStdClient()` 用 `tls_client.NewNoopLogger()` | ✅ **核实通过**：`tls-client@v1.15.1/logger.go` 的 `noopLogger.Debug/Info/Warn/Error` **全是空实现**（`func (n noopLogger) Error(_ string, _ ...any) {}`）⇒ 上游 `client.go:319` 那条 `c.logger.Error("failed to apply new proxy …: %v", err)`（**会带原始地址**）**打不出去**。且**全仓只有这一个入口**建 tls-client（`grep NewNoopLogger` 唯一命中）⇒ **没有别的入口绕过它** |
| `internal/proxy/probe.go:90/109` | ✅ 走 `Redact(...)`（= `util.RedactProxy`） |
| `internal/proxy/api.go:228/259/266`、`file.go:60` 的 `problems` | ✅ 只装 `Normalize` 的 `parseReason`（**刻意不带原始行**）⇒ 不含地址 |
| `cmd/regtest/{main.go:600,892,image.go:238}` | ✅ `proxy.Redact(proxyURL)` |
| `internal/control/master/server.go:113/149`（`writeJSON(..., err.Error())`） | ✅ 与代理无关（节点注册/心跳） |
| `internal/control`、`cmd/control` | ✅ 不出现 `ProxyURL`（`grep` 无命中）⇒ 账号列表**不对外**暴露代理地址 |

⇒ **没有发现不经由这条错误链、却会把原始代理地址打出去的地方。**

---

### Q6 · 实现质量

**`urlInTextRe`（两个包各一份，规则相同：`[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+`）**

- **过度匹配？⇒ 有一处，方向无害**：上游**自带的示例 URL** 会被一起抹。
  探针实测：`"… make sure to specify full url like https://username:password@hostname.com:443/"`
  ⇒ `internal/imgapi` 抹成 `https://hostname.com:443/`（userinfo 整个没了），
  `internal/auth` 抹成 `https://username:xxxxx@hostname.com:443/`（保留用户名）
  ⇒ **诊断价值略损**（读者看不到上游期望的 `user:pass@` 形状），但**不漏凭据** ⇒ **Minor**。
  另：字符类**不含**反引号/逗号/右括号 ⇒ 匹配可能把尾随标点一起吞进去
  （例：`http://x`," ⇒ 匹配到 `http://x`,`）⇒ `redactURL` 解析失败时返回 `"***"`（**朝安全方向**）⇒ 无害。
- **匹配不到该匹配的？⇒ 有**：**四段式**（`host:port:user:pass`）**没有 `://`** ⇒ 不匹配任何 URL 规则
  ⇒ 只靠「逐字替换」兜 ⇒ 这就是 Q3 第 ② 行那个洞的机制。**已知、理论形态**（见 Q3 裁决）。
- **一致性**：`internal/imgapi` 用 `redactURL`（抹整个 userinfo）、`internal/auth` 用 `util.RedactProxy`（保留用户名）
  ⇒ 同义错误文本的脱敏形状**不一致** ⇒ Minor（不漏凭据）。

**`strings.ReplaceAll(text, addr, "<proxy>")` 的空串保护**

- `internal/imgapi/imgapi.go:302-304`：`if rawProxy != "" { … }` ⇒ ✅ 正确（空串会把每个字符之间插占位符）。
- `internal/auth/auth.go:260-266`：`for _, addr := range []string{rawProxy, norm} { if addr == "" { continue } … }` ⇒ ✅ 正确。
- `internal/pool/authrefresh/authrefresh.go:153-156`：`if secret == "" { continue }` ⇒ ✅ 正确。
⇒ **无问题**。

**拼装出的错误文本可读性**

```
imgapi: set proxy: http://testuser:xxxxx@127.0.0.1:18080: invalid url `<proxy>`, make sure to specify full url like https://hostname.com:443/
auth:   set proxy: http://testuser:xxxxx@127.0.0.1:18080: invalid url `<proxy>`, make sure to specify full url like https://username:xxxxx@hostname.com:443/
```

- 脱敏后的地址（host / port / 用户名形状）**在**；上游的理由（`invalid url` / `parse` / `dial tcp`）**在**；
  口令**不在** ⇒ 排查线索（是哪个代理、哪一类失败）**没丢** ⇒ **够用**。
- 小瑕疵：`<proxy>` 占位符出现**两次语义**（地址本身脱敏成 `user:xxxxx@host`、理由里又被换成 `<proxy>`）
  ⇒ 读者要反应过来「`<proxy>` 就是上面那个地址」；不阻塞。

**并发 / 可变状态 / 性能**

- `urlInTextRe` 是包级 `regexp.MustCompile`（**并发安全、只读**）✔；`proxyErrText` / `proxyErrText` / `proxyNotAppliedError`
  全是**纯函数**，无包级可变状态 ✔；`proxyErr` 是**每次 new 出来的值**（无共享）✔。
- 只在**错误路径**上调用（一次连接失败才走一次）⇒ 性能无关紧要 ✔。
- ⇒ **无并发 / 性能问题**。

**越界改动**

`git show --stat 3bc8dd1` ⇒ **6 个文件**（3 源码 + 3 测试）。
**核实未动**：`internal/util/**`（`git diff fb19f9b..3bc8dd1 -- internal/util` 为空）、
`internal/cliconf/**`、`internal/proxy/**`、`internal/httpclient/bogdanfinn/**`、`cmd/**`、
`internal/pool/{refresh,expiry}.go`、`internal/gateway/**` ⇒ **无越界** ✔。
账本提交 `482d211` ⇒ **1 个文件、4 行** ✔；报告提交 `9bae587` + `7886b57` ⇒ 只加报告文件 ✔。

---

## 测试牙矩阵

| 变异 | 锚点 | 命中数 | 编译 | 红了哪条（真实输出摘要） | 还原后 sha1 | 还原后全量 |
|---|---|---|---|---|---|---|
| ①a `internal/imgapi` `set proxy` 分支改回原样 | `return nil, proxyError("set proxy", cfg.Proxy, err)` | **1** | ✅ | ❌ **无**（`ok gptrgtry/internal/imgapi 0.532s`） | `7f267632…753` ✔ | ✅ 32 包全绿 |
| ①b ①a + `proxyError` helper 体改回原样 | 2 处 | **1 / 1** | ✅ | ✅ `TestProxyErrorTextCarriesNoProxyPassword`（`proxy_test.go:59`） | `7f267632…753` ✔ | ✅ |
| ② `internal/auth` 的 `got` 未脱敏 | `proxy.Redact(got))` | **1** | ✅ | ✅ `TestProxyNotAppliedErrorRedactsBothSides`（`proxy_test.go:51`） | `98117965…c61` ✔ | ✅ |
| ③ `authrefresh` 删规范形态 | `acc.ProxyURL, normalizedProxy(acc.ProxyURL)}` | **1** | ✅ | ✅ `TestRedactCredentialsRemovesNormalizedProxyForm`（`proxy_test.go:29`） | `69191597…432` ✔ | ✅ |
| ④（我加）摘掉 `proxyErr.Unwrap` | 注释 + `func (e *proxyErr) Unwrap() error { return e.err }` | **1** | ✅ | ❌ **无**（`ok gptrgtry/internal/imgapi 0.484s`）⇒ **Q1 那个洞没有测试牙的直接证据** | `7f267632…753` ✔ | ✅ |
| ⑤（我加）imgapi `got` 未脱敏（X-6 的码，范围外） | `redactProxy(cfg.Proxy), redactProxy(got))` | **1** | ✅ | ❌ 无（真实路径 `got` 恒为 `""`） | ✔ | ✅ |
| ⑥（我加）imgapi `want` 未脱敏 | 同上 | **1** | ✅ | ✅ `TestNew_ProxyErrorCarriesNoProxyPassword`（`proxy_test.go:93`） | ✔ | ✅ |

**I-1 修法的可行性验证（在仓库外拷贝上做，工作区未动）**

按「方向」实现了一版候选修法（`*url.Error` ⇒ 交回脱敏副本；非 `*url.Error` ⇒ 原文本干净才交回原错误，否则断链）：

```
A Unwrap().Error() = "parse \"http://127.0.0.1:18081\": invalid port"      ✅ 干净
A As(*url.Error).URL = "http://127.0.0.1:18081"                             ✅ 干净
B Unwrap().Error() = "parse \"http://probeuser:xxxxx@127.0.0.1:18081\": invalid port"  ✅ 干净（保留用户名，与 util.RedactProxy 口径一致）
```

⇒ 修法**可行**；且带上候选修法跑**全量 `go test ./... -count=1` ⇒ 32 包全绿**
⇒ **现有用例对错误链零依赖** ⇒ 修 I-1 **不会**破坏任何现有断言（与变异 ④ 互相印证）。

---

## 发现清单

### Critical
**无。**

### Important

**I-1 · 错误链里仍留着原始代理地址（含口令）** —— `internal/imgapi/imgapi.go:283`、`internal/auth/auth.go:242`
- **复现**：仓库外拷贝 + 包内探针（打真实代码）：
  `err := proxyError("set proxy", "http://probeuser:not-a-real-pw-4821@127.0.0.1:18081", &url.Error{Op:"parse", URL: raw, Err: …})`
  ⇒ `errors.Unwrap(err).Error()` = `parse "http://probeuser:not-a-real-pw-4821@127.0.0.1:18081": invalid port`；
  `errors.As(err, &ue)` ⇒ `ue.URL` = 同一串**带口令**。
  `internal/auth` 的 `proxySetError` 同。
- **为什么重要**：卡片第 1 条「原始代理地址一个都不许出现」在**错误链层**不成立；
  同包 `internal/imgapi/assets.go:164-190` 的 `safeErr` 已明确写下「错误链里还留着脏的那一份」是缺陷并已修
  ⇒ **本卡没照做**。该分支今天不可达（上游吞错误），但本卡的存在意义就是为上游改行为的那一天。
- **建议修法**：见 Q1「最小修法方向」——`Unwrap` 交回**脱敏副本**（`*url.Error` 走副本；非 `*url.Error` 断链或只交回干净副本）；
  形状知识仍然只用 `internal/util`；**并补一条断言错误链里不出现占位口令的用例**（变异 ④ 证明现在没有）。

**I-2 · 账本状态用了词表外的 `done`，把仓内检查器打出 4 条未分诊**
- **位置**：`docs/orchestration/deferred-minors.md:5960`（M398）、`:6007`（M402）、`:6032`（M404）、`:6045`（M405）
- **事实**：账本文件头（第 7 行）写明状态词表是 `todo` / `fixed` / `accepted`；卡片《交付物》也明确写
  「四节状态行（改成 **`fixed（commit …）`** + 一句理由）」。执行者写成了 `done（commit \`3bc8dd1\` —— …）`。
- **复现**：`python docs/orchestration/check_minor_status.py` ⇒ **「状态未落三类: 4」**（改前是 **0**）⇒ 退出码 1。
  逐条比对：`git show 482d211^:docs/orchestration/deferred-minors.md` ⇒ 未分诊 **0** 条；
  `git show 482d211:…` ⇒ **4** 条（M398/M402/M404/M405），其余 717 条不变。
- **为什么重要**：① 违反卡片交付物；② **仓内自带的检查脚本从绿变红**（`check_minor_status.py` 是账本的一致性闸门）。
- **建议修法**：四处 `done（commit \`3bc8dd1\` —— ` → `fixed（commit \`3bc8dd1\`）—— `（**四处替换**），
  并把状态行里那句旧的「**为什么可以留**：…」改成本卡真正给出的**一句理由**
  （例：「已在 `internal/auth` / `internal/imgapi` 的代理错误分支统一脱敏 ⇒ 原始地址与常见变体不进错误文本；
  碎片化回显仍需 `internal/auth` 的自由文本兜底（另开卡）」）—— 卡片要求「+ 一句理由」，现在只是**加了前缀**。

### Minor

**M-a · `internal/pool/authrefresh` 的 `redactedError.Unwrap` 是同一个洞的第三处**
- **位置**：`internal/pool/authrefresh/authrefresh.go:199`
- **复现**：探针 ⇒ `redactCredentials` 抹掉邮箱后，`errors.Unwrap(out).Error()` 里**邮箱与代理口令都还在**
  （`"auth: set proxy for leaky@example.com: parse \"http://testuser:not-a-real-pw-4821@127.0.0.1:18081\": …"`）。
- **建议修法**：与 I-1 同一条规则（**原文本本来就干净才交回原错误**）；`errors.As(*auth.APIError)` 的语义用
  **交回 `*auth.APIError` 的副本**（`Message` 已脱敏）保住 ⇒ 结构化判定（`Code`/`Status`）不受影响。
- **建议**：**并进 I-1 一起修**（同一个洞，一次改完）。

**M-b · 四段式「形态不同」的回显挡不住（理论形态）**
- **位置**：`internal/imgapi/imgapi.go:297-308`、`internal/auth/auth.go:255-269` 的 `proxyErrText`
- **复现**：见 Q3 第 ② 行探针输出。
- **判定**：真实路径**不可达**（上游逐字回显我们传进去的那一串，已复核 `connect.go:99-105`）⇒ **记账本 Minor**，
  触发条件写清：「上游改写回显形态时，第 ② 行那种漏会变活」。

**M-c · 卡片要求的「变异①（只改分支）」实际上不会让用例变红 ⇒ 证据偏差**
- **位置**：卡片《验收》的变异自证第一条；`internal/imgapi/proxy_test.go`（钉的是 `proxyError` 纯函数）
- **事实**：①a（只改 `internal/imgapi/imgapi.go:138` 的调用点）⇒ **全绿**；①b（连 helper 体一起改）⇒ 变红。
  执行者报告里的「变异①」实际是**两处合改**（报告 §五 变异 ① 明写「两处,合成『恢复原样』这一个变异」），
  ⇒ **结论仍成立，但与卡片字面要求不一致**。
- **原因（不是执行者的错）**：那条分支今天不可达（上游吞错误）且 `New` 的 HTTP 客户端**不可注入**
  ⇒ 按协调方「不许伪造上游行为」的口径，**调用点钉不住**。
- **建议**：账本里写清「**形状由纯函数用例钉住**；调用点不可达 ⇒ 无调用点用例」。

**M-d · 两个包的脱敏形状不一致 + `urlInTextRe` 会抹掉上游自带示例 URL 的 userinfo**
- **位置**：`internal/imgapi/imgapi.go:305`（`redactURL`）vs `internal/auth/auth.go:267`（`util.RedactProxy`）
- **事实**：`internal/imgapi` 抹掉整个 userinfo（`http://user:pass@host` → `http://host`），
  `internal/auth` 保留用户名（`http://user:xxxxx@host`）⇒ 同义错误文本形状不一致；
  两边都会把上游**示例** URL 的 userinfo 抹掉 ⇒ 诊断价值略损。
- **不漏凭据** ⇒ **记账本 Minor**。

---

## 范围外的观察（不阻塞）

1. **`internal/proxy/probe.go:103` `fmt.Errorf("set proxy: %w", err)`** —— **同一个形状的第四处**，
   在本卡范围外（`internal/proxy`）。今天同样不可达（上游吞错误），但**上游一改就会漏**
   ⇒ 建议**另开一张小卡**，或在 I-1 的修法里**顺手统一**（`internal/proxy` 已 import `internal/util` ⇒ 可直接用 `util.RedactProxy`）。
2. **`internal/imgapi` 的 `proxy not applied` 的 `got` 侧脱敏没有测试牙**（X-6 的代码）：
   变异 ⑤（`redactProxy(got)` → `got`）**全绿** —— 因为真实路径 `got` 恒为 `""`（上游回滚到空串）
   ⇒ 该分支的 `got` 侧脱敏**实际上是「不可能触发」的**；无害，但值得记一笔（别误以为它被测住了）。
3. **`internal/pool/quota.go:37` / `expiry.go:53` 明写「本巡检器不做任何脱敏 —— 原样存 `err.Error()`」**：
   今天安全（顶层文本干净），但这是一条**依赖上游保持干净**的隐式契约 ⇒ 可考虑下一轮给这两处也加一道 `redactCredentials`。
4. **`internal/pool/authrefresh/authrefresh.go:161` `if clean == text { return err }`** ——
   意思是「没东西可抹就**原样返回**」⇒ 在**代理错误**这条路上，这会让 `auth` 的 `proxyErr`（链层仍脏）
   **原封不动**进池子 ⇒ 与 I-1 是同一条链上的最后一环（修 I-1 时一并看）。

---

## 给协调方的裁决建议

1. **这张卡能不能归档？⇒ 不能直接归档。** 规格 5 条里 3 条部分达标；核心的 I-1 直接违反卡片第 1 条
   （「原始代理地址一个都不许出现」在错误链层不成立），且**同包已有反例**（`safeErr`）说明仓内标准就是这么判的。
2. **必须先修（阻塞归档）**：
   - **I-1**：`internal/imgapi/imgapi.go:283` + `internal/auth/auth.go:242` 的 `Unwrap` 改成交回**脱敏副本**
     （方向与风险见 Q1；候选实现已在本机仓库外拷贝验证：链变干净 + 全量 32 包仍绿）；
     **并补一条「错误链里不许出现占位口令」的用例**（变异 ④ 证明现在一条都没有）；
     **M-a 建议同批修**（`internal/pool/authrefresh/authrefresh.go:199`，同一个洞的第三处）。
   - **I-2**：账本那四行 `done` → `fixed`（四处替换）+ 把状态行里那句旧理由改成本卡给出的一句理由；
     改完跑 `python docs/orchestration/check_minor_status.py` 应当回到 **0 未分诊 / 退出码 0**。
3. **可以记账本 Minor（不阻塞）**：**M-b**（四段式异形回显，触发条件=上游改写回显形态）、
   **M-c**（卡片变异①的字面口径与可达性，写清「形状由纯函数用例钉住」）、**M-d**（两包脱敏形状不一致 + 示例 URL 被抹）。
4. **建议协调方顺手决定**：范围外观察 1（`internal/proxy/probe.go:103` 的第四处同形）**是否并进 I-1 一起改**
   —— 改法只有一行（`internal/proxy` 已能 import `internal/util`），并进来能一次堵住这个形状的**全部**落点。
5. **执行者报告的核实结论**：报告里的**实测数据与变异 ②③ 的证据属实**（我独立复现，输出一致）；
   变异 ① 的**证据口径**与卡片字面要求有偏差（M-c）；报告 §6.2 的遗留疑虑（账本词表、拆开回显边界、
   两份 `proxyErrText`、测试取舍）**如实且有价值** —— 其中账本词表那条就是 I-2。
   报告**没有**提到的是 **I-1（错误链）** 与 **M-a** ⇒ 这两条是本次复评的新增发现。
