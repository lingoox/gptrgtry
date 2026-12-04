# X-6 报告 · 错误文本与代理脱敏的凭据面收口

- **卡片**：[X-6](../tasks/X-6.md)
- **执行者**：X-6 卡实现者
- **实现提交**：`ffd9e7d` —— `fix(imgapi,proxy): X-6 凭据面收口(代理脱敏下沉到 internal/util + 错误文本兜底)`
- **账本提交**：`b1e6e97` —— `docs(ledger): X-6 的九条(M8/M11/M23/M35/M36/M37/M43/M62/M154)标记为 fixed`
- **报告提交**：`docs/orchestration/reports/X-6-report.md`(本文件,单独一个提交)
- **状态**：DONE

---

## 一、交付物清单

| 文件 | 动作 | 做了什么 |
|---|---|---|
| `internal/util/redact.go` | **新建** | `RedactProxy(raw string) string` —— 全仓**唯一**的代理脱敏实现。抄的是 `internal/imgapi` 那份 `redactProxy` 的判据(`internal/imgapi/imgapi.go:222` @ `a95a18e`),并把「协议形式里带 query/fragment」的形态一并抹掉。stdlib-only(`net/url` + `strings`),**不 import 任何 `internal/*` 包** ⇒ 不成环。 |
| `internal/util/redact_test.go` | **新建** | 5 条用例:四种写法一个都不漏口令 / 口令含冒号含 @ / 认不出来的写法一律 `***` / 空串 / 保留 host:port / 抹掉 query。 |
| `internal/proxy/normalize.go` | 改 | `Redact` 改成调 `util.RedactProxy`(`normalize.go:184`)。**没有**新建第二份判据 —— 这正是 M11 要消掉的东西。 |
| `internal/proxy/redact_test.go` | **新建** | M8 的三条用例:无协议写法不漏口令 / 保留 host:port 与用户名 / `Redact` 就是共享实现(与 `util.RedactProxy` 逐字相同)。 |
| `internal/proxy/sticky.go` | 改 | `renderIdentity` 的错误文本去掉渲染结果,只说**模板**与**未识别的占位符名**;新增 `unknownPlaceholders` / `placeholderSegments` 两个小函数。 |
| `internal/proxy/sticky_test.go` | 改 | 追加 M154 的用例:占位符拼错时错误文本里不许有邮箱。 |
| `internal/imgapi/imgapi.go` | 改 | ① `redactProxy` 改成调 `util.RedactProxy`(本地那份实现与 `isDigits` 一起删掉);② `postJSON` 的两处 transport 错误套上 `safeTransportError`;③ **包级规则**写进包注释(三条)。 |
| `internal/imgapi/assets.go` | 改 | ① `safeErr.Unwrap()` 交回 `*url.Error` 的**脱敏副本**;② `safeErr` 补 `Timeout()` / `Temporary()` 透传;③ `transportErrText` 末尾加**按键名**的兜底替换 `secretKVRe`;④ estuary 与 `getJSON` 的 `io.ReadAll` 错误套上 `safeTransportError`。 |
| `internal/imgapi/errors.go` | 改 | `secretLabelPattern` 改成「**任一段以关键词结尾**」;`redactSecrets` 里把 cookie 规则排到带标签规则**前面**(理由见 §六)。 |
| `internal/imgapi/errors_test.go` | 改 | 追加 M62 的两条用例:`AnySegmentHits`(八个形态)/ `DoesNotOverreach`(不许把普通词当标签)。 |
| `internal/imgapi/redact_test.go` | 改 | 追加 `TestRedactProxy_IsTheSharedImplementation`。 |
| `internal/imgapi/credentials_test.go` | **新建** | M23 / M35 / M36 / M37 / M43 的用例 + 一个假 HTTP 客户端(`fakeHTTPClient`)与一个「一读就失败」的响应体(`errBody`)。**一个网络包都不发**。 |
| `docs/orchestration/deferred-minors.md` | 改 | **只**改 M8 / M11 / M23 / M35 / M36 / M37 / M43 / M62 / M154 九节的状态行(`todo（…）` → `fixed（commit ffd9e7d）—— …`)。账本里其它 696 条一个字没动。 |

**没有碰的文件**(别的执行者在途 / 本卡边界外):`cmd/gateway/**`、`internal/pool/**`、`internal/imgapi/retry.go`、`internal/imgapi/retry_test.go`、`internal/auth/**`、`internal/pool/authrefresh/**`。

---

## 二、九条各一条:改前的事实 → 改后的做法 → 对应用例

> 「改前的事实」全部引自 **改前**的提交 `a95a18e`(本卡开工时的 HEAD),用 `git show a95a18e:<path>` 可复核。

### ① M8 · `internal/proxy.Redact` 对「无协议」写法失效

- **改前**(`git show a95a18e:internal/proxy/normalize.go`,第 180-190 行):
  ```go
  func Redact(proxyURL string) string {
  	u, err := url.Parse(proxyURL)
  	if err != nil {
  		return "<invalid proxy url>"
  	}
  	return u.Redacted()
  }
  ```
  `url.Parse("bob:placeholder-pass@1.2.3.4:8080")` ⇒ `Scheme="bob"` / `Opaque="placeholder-pass@1.2.3.4:8080"` ⇒ `u.User == nil` ⇒ `u.Redacted()` **原样返回** ⇒ 口令出去。
- **改后**:`Redact` 改成 `return util.RedactProxy(proxyURL)` —— 四种写法都认;协议形式解析失败时返回 `***`(旧实现返回 `<invalid proxy url>`,也认不出来就干脆不说)。
- **用例**:`internal/proxy/redact_test.go` 的 `TestRedact_NoProtocolNeverEchoesPassword`(五个写法)、`TestRedact_NoProtocolKeepsHostAndPort`、`TestRedact_IsTheSharedImplementation`。

### ② M11 · `imgapi.redactProxy` 与 `internal/proxy.Normalize` 是两份手工对齐的代码

- **改前**(`git show a95a18e:internal/imgapi/imgapi.go`,第 209-273 行):`redactProxy` 自己按 `Normalize` 文档里列的写法**手工切了一遍**(四段式自己切、自己判 `isDigits`)。
- **改后**:实现下沉到叶子包 `internal/util.RedactProxy`;`internal/proxy.Redact` 与 `internal/imgapi.redactProxy` **都调它**。`internal/imgapi` 仍然**不 import** `internal/proxy`(纯协议库的边界没破),`internal/util` 不 import 任何 `internal/*` 包(不成环)。
- **用例**:`internal/proxy/redact_test.go` 与 `internal/imgapi/redact_test.go` 各自的 `TestRedact_IsTheSharedImplementation` / `TestRedactProxy_IsTheSharedImplementation`(逐字比对共享实现)。

### ③ M23 · HTTP 错误链路回显上游 body

- **改前**(`git show a95a18e:internal/imgapi/errors.go`,第 121 行):
  ```go
  Message: fmt.Sprintf("%s: %s", path, snippet([]byte(redactSecrets(string(raw))), 300)),
  ```
  —— 它**已经**过了 `redactSecrets`(P2-5 修复轮 1 之后),剩下的是「上游 4xx body 的形状未实测」。
- **改后**:**没有**动 `httpError` 里 `raw` 的处理顺序(脱敏仍然只发生在「要塞进 `Message` 的那一刻」,`retryAfter(header, raw)` 照旧用原始 body)。做的是两件事:① 把「HTTP 错误链路也必须过 `redactSecrets`」这条**包级规则**写进 `internal/imgapi` 的包注释;② 补一条用例把这条链路钉住。
- **用例**:`internal/imgapi/credentials_test.go` 的 `TestHTTPError_MessageGoesThroughRedactSecrets`(body 里带 `token=SUPERSECRET` 与 `user@example.com` ⇒ 两者都不许出现在 `err.Error()` 里;同时断言路径与 `detail` 还在 —— 别把整条 body 抹空了)。

### ④ M35 · `safeErr.Unwrap()` 交回原始 `*url.Error`

- **改前**(`git show a95a18e:internal/imgapi/assets.go`,第 144-145 行):
  ```go
  // Unwrap 交回原始错误,保住 errors.Is / errors.As 的语义。
  func (e *safeErr) Unwrap() error { return e.err }
  ```
  ⇒ 交回的 `*url.Error` 的 `URL` 字段里 `sig=` 还在。
- **改后**:`Unwrap` 在 `errors.As` 命中 `*url.Error` 时,复制一份**脱敏副本**再交回:
  ```go
  ue2 := *ue
  ue2.URL = redactURL(ue.URL)          // 抹掉 query(estuary 的 sig= 就在那儿)与 userinfo
  ue2.Err = &safeErr{err: ue.Err, text: transportErrText("", ue.Err)} // 内层文本也脱敏
  return &ue2
  ```
  `errors.As` 照样认得出 `*url.Error`;`errors.Is(context.Canceled)` 仍成立(副本的 `Err` 指向**同一个**内层错误);`Timeout()` / `Temporary()` 也照样透传 —— 为此给 `safeErr` 补了这两个方法(否则 `url.Error.Timeout()` 恒为 false,语义被改掉)。
- **用例**:`internal/imgapi/credentials_test.go` 的 `TestSafeErrUnwrap_URLHasNoSignature`(URL 字段与 `ue.Error()` 都查 `sig=`)、`TestSafeErrUnwrap_KeepsErrorsIs`(`errors.Is(context.Canceled)` 两种形态都成立)。

### ⑤ M36 · `transportErrText` 的兜底正则挡不住「裸 `sig=xxx`」

- **改前**(`git show a95a18e:internal/imgapi/assets.go`,第 167 行):
  ```go
  var urlInTextRe = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.\-]*://[^\s"'<>]+`)
  ```
  只认**完整 URL** ⇒ 上游错误文本里单独出现的 `sig=xxx` 匹配不到(P2-4 复审实测出的两条漏网路径)。
- **改后**:`transportErrText` 末尾加一条**按键名**的兜底替换:
  ```go
  var secretKVRe = regexp.MustCompile(`(?i)\b([a-z0-9_\-]*(?:sig|signature|token|key|secret|password|passwd|authorization|auth|bearer)[a-z0-9_\-]*)\s*=\s*([^\s"'&;]+)`)
  ```
  只抹**键值对**,其余诊断文本一个字不动;键名前面允许有别的词(`mysig=` 也要挡)。
- **用例**:`internal/imgapi/credentials_test.go` 的 `TestTransportErrText_BareKeyValueIsRedacted`(三个子用例:不走 `*url.Error` 的路径 / `*url.Error` **内层**错误里的裸键值对 / 裸 `token=`;同时断言诊断信息 `upstream said` / `expired` 必须留着)。

### ⑥ M37 · `postJSON` 没套 `safeTransportError`

- **改前**(`git show a95a18e:internal/imgapi/imgapi.go`,第 302-310 行):
  ```go
  resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+path, h, nil, bytes.NewReader(buf))
  if err != nil {
  	return 0, nil, nil, fmt.Errorf("imgapi: post %s: %w", path, err)
  }
  ...
  raw, err := io.ReadAll(resp.Body)
  if err != nil {
  	return 0, nil, nil, fmt.Errorf("imgapi: read %s: %w", path, err)
  }
  ```
- **改后**:两处都套上 `safeTransportError(c.BaseURL+path, err)`;并在 `internal/imgapi` 的**包注释**里写下包级规则:「凡是把 transport 错误拼进文本的地方,一律走 `safeTransportError`」。
- **用例**:`internal/imgapi/credentials_test.go` 的 `TestPostJSON_TransportErrorGoesThroughSafeTransportError`(既查 token 不在文本里,也断言错误链里经过 `*safeErr`)、`TestPostJSON_PlainTransportErrorHasNoURL`(不是 `*url.Error` 的形态)。

### ⑦ M43 · estuary 的 `io.ReadAll` 错误未经 `safeTransportError`

- **改前**(`git show a95a18e:internal/imgapi/assets.go`,第 66-69 行):
  ```go
  data, err := io.ReadAll(resp.Body)
  if err != nil {
  	return Image{}, fmt.Errorf("imgapi: read estuary: %w", err)
  }
  ```
- **改后**:套上 `safeTransportError(u, err)`(`u` 是 estuary 的 `download_url`,里面带 `sig=`)。**顺带**把 `getJSON` 里那一处 `io.ReadAll` 也统一了 —— 它与这两处同源,包级规则要一致。
- **用例**:`internal/imgapi/credentials_test.go` 的 `TestDownloadAsset_EstuaryReadErrorGoesThroughSafeTransportError`(假客户端:第一个响应给资产 JSON,第二个响应的 body 一读就失败,错误文本里提着带 `sig=` 的地址 ⇒ 签名不许出现在错误文本里,且错误链里必须经过 `*safeErr`)。

### ⑧ M62 · `secretLabelPattern` 只认标签的**最后一段**

- **改前**(`git show a95a18e:internal/imgapi/errors.go`,第 341 行):
  ```go
  const secretLabelPattern = `(?:[a-z0-9]+[_\-])*(?:authorization|token|secret|password|passwd|key|id|bearer|signature|sig)`
  ```
  ⇒ `password_hash=` / `token_value=` / `sig_value=` / `mysig=` / `xsignature=` 全都不脱敏。
- **改后**(按卡片定的「切词 + 任一段命中」):
  ```go
  const secretLabelPattern = `(?:[a-z0-9_\-]*)(?:authorization|token|secret|password|passwd|key|id|bearer|signature|sig)(?:[_\-][a-z0-9_\-]*)?`
  ```
  读法:标签 = 「任意前缀 + 关键词 + (分隔符开头的后缀)」,且关键词后面必须是**词尾**(否则 `signal` 里的 `sig` 不算标签、`design` 里的 `id` 不算标签)。这一条同时解决**后缀型**(`password_hash`)与**粘连型**(`mysig`)。
  ⚠️ 同时把 `cookieSecretRe` 排到带标签规则**前面**(见 §六)。
- **用例**:`internal/imgapi/errors_test.go` 的 `TestSecretLabelPattern_AnySegmentHits`(八个形态)+ `TestSecretLabelPattern_DoesNotOverreach`(`design=` / `signal=` / `assigned=` 这类普通词不许被当成标签)。

### ⑨ M154 · `renderIdentity` 的错误文本把**渲染结果**带出来

- **改前**(`git show a95a18e:internal/proxy/sticky.go`,第 132-135 行):
  ```go
  if strings.Contains(out, "{") || strings.Contains(out, "}") {
  	return "", fmt.Errorf("proxy: 身份模板 %q 里有没被替换的占位符(渲染结果 %q)", tmpl, out)
  }
  ```
  ⇒ 模板写成 `{email}{acc` 时,`out` 里有**原始邮箱**。
- **改后**:
  ```go
  return "", fmt.Errorf("proxy: 身份模板 %q 里有没被替换的占位符:%s", tmpl, unknownPlaceholders(tmpl))
  ```
  `unknownPlaceholders` **从模板里**取占位符名(不从渲染结果里取!)—— 模板是配置文本、不含真实邮箱;渲染结果里混着邮箱。`tmpl` 本身保留(卡片明确允许)。
- **用例**:`internal/proxy/sticky_test.go` 的 `TestNewStickyProvider_BadTemplateErrorHasNoEmail`(三个子用例;断言邮箱不在错误文本里、占位符名在、模板在)。

---

## 三、`internal/util` 共享函数:签名 / 语义 / 用法(**X-10 直接照着用**)

**文件**:`internal/util/redact.go` · **包**:`internal/util`(stdlib-only 的叶子包,不 import 任何 `internal/*` 包)

### 签名

```go
func RedactProxy(raw string) string
```

### 语义(逐条)

1. **输入**:一条代理地址文本。**先 `strings.TrimSpace`**。
2. **空串 / 全空白** ⇒ 返回 `""`(不是 `"***"` —— 那是「有东西但看不懂」的意思)。
3. **认得四种写法**(与 `internal/proxy.Normalize` 支持的写法一致):

   | 输入 | 输出 |
   |---|---|
   | `scheme://user:pass@host:port` | `scheme://user:xxxxx@host:port` |
   | `user:pass@host:port` | `user:xxxxx@host:port` |
   | `host:port:user:pass` | `host:port:user:xxxxx` |
   | `host:port` | 原样 |

4. **口令**一律换成 `xxxxx`;**用户名保留**(用户名不是秘密,与 `url.URL.Redacted()` 同一取舍)。
5. **只有用户名、没有口令**(`bob@host:port`)⇒ 原样保留。
6. **协议形式**里额外把 **query 与 fragment 抹掉**(代理地址不该有 query;留着就是给凭据留位置)。
7. **IPv6**(`[::1]:8080`)原样保留(方括号写法不能按冒号切)。
8. **认不出来的写法 ⇒ 一律返回 `"***"`**(宁可少说,也不能把口令说出去)。
9. **不 panic、不返回 error**:它是个纯文本函数,给错误文本/日志用。

### 典型用法

```go
import "gptrgtry/internal/util"

// 错误文本里:
return nil, fmt.Errorf("proxy not applied (want %s, got %q)",
	util.RedactProxy(want), util.RedactProxy(got))

// 日志里:
slog.Info("using proxy", "url", util.RedactProxy(proxyURL))
```

### X-10 用它做什么

`internal/auth` 与 `internal/pool/authrefresh` 的**代理错误分支**(M404 / M405 / M402 / M398)只要是「把代理地址拼进错误文本」,就调 `util.RedactProxy` —— **不要**再写一份 `url.Parse` + `u.Redacted()`(那份对无协议写法无效,就是 M8)。`internal/auth` 已经 import `internal/util`(`auth.go:22`),所以**不引入新的依赖边**。

⚠️ 边界:**`internal/util` 不 import `internal/proxy`**(会成环)⇒ `util.RedactProxy` 是**自己实现判定**的,不是调 `proxy.Normalize`。将来 `proxy.Normalize` 加新写法时,记得同步 `util.RedactProxy` 的写法表(或把 `util.RedactProxy` 的注释当作唯一清单)。

---

## 四、用例清单 + 真实输出行

### 新增 / 改动的用例(共 15 个顶层用例)

| 用例 | 位置 | 守的是 |
|---|---|---|
| `TestRedactProxy_NeverEchoesPassword` | `internal/util/redact_test.go` | 四种写法 + 六个畸形形态都不漏口令 |
| `TestRedactProxy_ObfuscatedPassword` | `internal/util/redact_test.go` | 口令含冒号 / 含 `@` |
| `TestRedactProxy_UnknownFormIsMasked` | `internal/util/redact_test.go` | 认不出来 ⇒ `***` |
| `TestRedactProxy_Empty` | `internal/util/redact_test.go` | 空串 ⇒ `""` |
| `TestRedactProxy_KeepsHostAndPort` | `internal/util/redact_test.go` | 保留 host:port |
| `TestRedactProxy_DropsQuery` | `internal/util/redact_test.go` | query 里的值不许出去 |
| `TestRedact_NoProtocolNeverEchoesPassword` | `internal/proxy/redact_test.go` | **M8** |
| `TestRedact_NoProtocolKeepsHostAndPort` | `internal/proxy/redact_test.go` | **M8** |
| `TestRedact_IsTheSharedImplementation` | `internal/proxy/redact_test.go` | **M11** |
| `TestRedactProxy_IsTheSharedImplementation` | `internal/imgapi/redact_test.go` | **M11** |
| `TestHTTPError_MessageGoesThroughRedactSecrets` | `internal/imgapi/credentials_test.go` | **M23** |
| `TestTransportErrText_BareKeyValueIsRedacted` | `internal/imgapi/credentials_test.go` | **M36** |
| `TestSafeErrUnwrap_URLHasNoSignature` | `internal/imgapi/credentials_test.go` | **M35** |
| `TestSafeErrUnwrap_KeepsErrorsIs` | `internal/imgapi/credentials_test.go` | **M35** |
| `TestPostJSON_TransportErrorGoesThroughSafeTransportError` | `internal/imgapi/credentials_test.go` | **M37** |
| `TestPostJSON_PlainTransportErrorHasNoURL` | `internal/imgapi/credentials_test.go` | **M37** |
| `TestDownloadAsset_EstuaryReadErrorGoesThroughSafeTransportError` | `internal/imgapi/credentials_test.go` | **M43** |
| `TestSecretLabelPattern_AnySegmentHits` | `internal/imgapi/errors_test.go` | **M62** |
| `TestSecretLabelPattern_DoesNotOverreach` | `internal/imgapi/errors_test.go` | **M62**(反向) |
| `TestNewStickyProvider_BadTemplateErrorHasNoEmail` | `internal/proxy/sticky_test.go` | **M154** |

### 真实输出(`go test ... -count=1 -v`,只摘本卡相关的行)

```
--- PASS: TestHTTPError_MessageGoesThroughRedactSecrets (0.00s)
--- PASS: TestTransportErrText_BareKeyValueIsRedacted (0.00s)
--- PASS: TestSafeErrUnwrap_URLHasNoSignature (0.00s)
--- PASS: TestSafeErrUnwrap_KeepsErrorsIs (0.00s)
--- PASS: TestPostJSON_TransportErrorGoesThroughSafeTransportError (0.00s)
--- PASS: TestPostJSON_PlainTransportErrorHasNoURL (0.00s)
--- PASS: TestDownloadAsset_EstuaryReadErrorGoesThroughSafeTransportError (0.00s)
--- PASS: TestSecretLabelPattern_AnySegmentHits (0.00s)
--- PASS: TestSecretLabelPattern_DoesNotOverreach (0.00s)
--- PASS: TestRedactProxy_NeverEchoesPassword (0.00s)          ← internal/imgapi
--- PASS: TestRedactProxy_ObfuscatedPassword (0.00s)
--- PASS: TestRedactProxy_Empty (0.00s)
--- PASS: TestRedactProxy_IsTheSharedImplementation (0.00s)
--- PASS: TestRedact_HidesPassword (0.00s)                       ← 既有
--- PASS: TestRedact_NoProtocolNeverEchoesPassword (0.00s)
--- PASS: TestRedact_NoProtocolKeepsHostAndPort (0.00s)
--- PASS: TestRedact_IsTheSharedImplementation (0.00s)
--- PASS: TestNewStickyProvider_BadTemplate (0.00s)              ← 既有
--- PASS: TestNewStickyProvider_BadTemplateErrorHasNoEmail (0.00s)
--- PASS: TestRedactProxy_NeverEchoesPassword (0.00s)           ← internal/util
--- PASS: TestRedactProxy_ObfuscatedPassword (0.00s)
--- PASS: TestRedactProxy_UnknownFormIsMasked (0.00s)
--- PASS: TestRedactProxy_Empty (0.00s)
--- PASS: TestRedactProxy_KeepsHostAndPort (0.00s)
--- PASS: TestRedactProxy_DropsQuery (0.00s)
```

计数(三个包,`-count=1 -v`):**顶层用例 142 条 PASS,连同子用例合计 246 条 PASS,SKIP 0 条**。

---

## 五、四条变异的证据

⚠️ **变异自证在「仓库外的干净拷贝」上做**(协调方 2026-12-04 的要求:工作区里另一个执行者正在同一个包里跑测试,把实现改坏会让它的验收假红):

```bash
TMP=/tmp/x6mut && rm -rf "$TMP" && mkdir -p "$TMP"
git archive HEAD | tar -x -C "$TMP"        # 干净拷贝(HEAD = ffd9e7d,含本卡实现)
cp internal/imgapi/assets.go internal/imgapi/errors.go internal/proxy/normalize.go "$TMP"/pristine/
# 每条变异:改 → go build → 跑指定用例 → 从 pristine 逐字节还原 → 比对 sha1
```

**还原方式**:从 `pristine/` 逐字节 `cp` 回来(**没有**用 `git checkout --` / `git restore`),并用 sha1 比对确认。

| # | 锚点(原文) | 命中数 | 改成了什么 | 红在哪个用例 | 失败输出行 | 还原后 sha1 |
|---|---|---|---|---|---|---|
| 1 | `text = secretKVRe.ReplaceAllString(text, "${1}=***")`(`internal/imgapi/assets.go`,`transportErrText` 末尾) | **1** | 删掉这一行(按键名兜底没了) | `TestTransportErrText_BareKeyValueIsRedacted`(三个子用例全红) | `credentials_test.go:91: 错误文本里还留着凭据 "SUPERSECRET":upstream said: sig=SUPERSECRET is invalid` / `…:Get Get sig=SUPERSECRET expired` / `…:upstream said: token=SUPERSECRET` | `73a7538e7526d5f60de49ba7aac01b93d49a024d`(**与变异前逐字节一致**) |
| 2 | `const secretLabelPattern = `(?:[a-z0-9_\-]*)(?:authorization\|token\|secret\|password\|passwd\|key\|id\|bearer\|signature\|sig)(?:[_\-][a-z0-9_\-]*)?``(`internal/imgapi/errors.go`) | **1** | 换回旧形状 `(?:[a-z0-9]+[_\-])*(…关键词)`(只认最后一段) | `TestSecretLabelPattern_AnySegmentHits`(八个子用例全红) | `errors_test.go:760: 输出里还留着凭据 "SUPERSECRET":password_hash=SUPERSECRET`(其余:`token_value=` / `sig_value=` / `mysig=` / `xsignature=` / `my_password_hash=` / 两条 JSON 形态) | `f98669ab53d38e2be2b7691869046592d292feba`(**一致**) |
| 3 | `func (e *safeErr) Unwrap() error { … ue2 := *ue; ue2.URL = redactURL(ue.URL); … return &ue2 }`(`internal/imgapi/assets.go`) | **1** | 换回 `func (e *safeErr) Unwrap() error { return e.err }`(交回原始 `*url.Error`) | `TestSafeErrUnwrap_URLHasNoSignature` | `credentials_test.go:120: Unwrap 交回的 *url.Error 的 URL 里还有签名:"http://127.0.0.1:1/backend-api/estuary/content?id=file_x&sig=SUPERSECRET"` / `credentials_test.go:124: … 的 Error() 里还有签名:"Get \"…&sig=SUPERSECRET\": dial tcp …"` | `73a7538e7526d5f60de49ba7aac01b93d49a024d`(**一致**) |
| 4 | `func Redact(proxyURL string) string { return util.RedactProxy(proxyURL) }`(`internal/proxy/normalize.go`) | **1** | 换回旧实现(`url.Parse` + `u.Redacted()`,并去掉随之未用的 `util` import,保证**编译得过**) | `TestRedact_NoProtocolNeverEchoesPassword`(子用例「无协议 user:pass@host:port」红) | `redact_test.go:36: 输出泄漏了口令:"bob:placeholder-pass@1.2.3.4:8080"` | `a7a3eb8b4e62c1dd5f802c7b91e37d124ee8876b`(**一致**) |

**每条变异的 `go build ./internal/...` 都是 OK(编译得过)**,退出码非 0(用例变红),还原后 sha1 与变异前**逐字节一致**。
还原后重跑:`ok gptrgtry/internal/imgapi 0.360s / ok gptrgtry/internal/proxy 0.189s / ok gptrgtry/internal/util 0.637s`。
临时目录 `/tmp/x6mut` 与临时脚本**已删除**(不入库)。

---

## 六、⚠️ 误抹面(哪些非凭据文本被多抹了)

取舍方向是「**宁可丢诊断信息,也不能漏凭据**」,所以下面是**已知且可接受**的代价,不是待办:

1. **`id` 这个关键词的段尾匹配面很宽**:任何**以 `id` 结尾**的标签段都会被当成凭据标签 ⇒ `valid=1` / `void=1` / `sid=abc` / `provided=x` 都会被抹成 `xxx=***`。
   —— 但 `sid` 本来就是 session id(是凭据),`valid` / `void` 是误抹。
2. **`key` / `secret` / `token` 的段尾匹配**:`monkey=1` / `secretary=x` / `tokenizer=1` / `keyboard=y` 这类会被抹。
3. **「段尾」而不是「整段相等」**是本卡为「粘连型」(`mysig=`)付的代价 —— 卡片明确要求同时解决粘连型,且**不许**为了少误抹而收窄。
4. **`signal=` / `design=` / `assigned=` 这类**普通词**仍然**不会**被抹(用例 `TestSecretLabelPattern_DoesNotOverreach` 钉住)—— 因为关键词必须落在**段尾**(`sig` 是 `signal` 的**段首**,不是段尾)。
5. **cookie 整串被抹**:cookie 规则按「整串值」抹 ⇒ `Cookie: a=1; b=2` 整条没了(诊断信息少一半)。这是卡片定的「两条独立的规则,别合并」。
6. **`transportErrText` 的按键名兜底**会抹掉 transport 错误文本里任何 `xxx=yyy` 形态(键名表给得宽:`sig/signature/token/key/secret/password/passwd/authorization/auth/bearer`,且键名前面允许有别的词)⇒ 比如 `monkey=1` 这种诊断信息也会被抹。
7. **`util.RedactProxy` 把协议形式里的 query / fragment 一起抹了** ⇒ 打印代理地址时看不到 query(代理地址本来也不该有 query)。
8. **`internal/proxy.Redact` 对认不出来的写法**从 `<invalid proxy url>` 变成了 `"***"` —— 排查线索少了一点,但**不漏口令**是更重要的方向。

---

## 七、⚠️「拆开回显 / 换编码」这一层的边界(**这一层属于 X-10 / P2-7**)

本卡这一层是**形态匹配**:规则认的是「明文的、连续的、贴着标签的凭据形态」。

### ✅ 挡得住的

| 形态 | 例子 | 挡它的规则 |
|---|---|---|
| 完整 URL 里的 query | `http://h/p?id=x&sig=SECRET` | `redactURL` / `urlInTextRe` |
| 完整 URL 里的 userinfo | `http://u:p@h:8080` | `redactURL` / `util.RedactProxy` |
| 裸键值对 | `sig=SECRET` / `token=SECRET` | `secretKVRe`(transport 文本) / `labelledSecretRe`(正文) |
| 标签的后缀型 | `password_hash=` / `token_value=` / `sig_value=` | `secretLabelPattern`(新形状) |
| 标签的粘连型 | `mysig=` / `xsignature=` | `secretLabelPattern`(新形状) |
| 认证 scheme | `Authorization: Bearer xxx` | `bearerSecretRe` |
| cookie 整串 | `Cookie: k=v; k2=v2` | `cookieSecretRe` |
| JWT | `eyJ….….…` | `jwtRe` |
| 邮箱 | `user@example.com` | `emailRe` |
| 代理地址的四种写法 | `u:p@h:port` / `h:port:u:p` / `h:port` | `util.RedactProxy` |
| 错误链里的 `*url.Error` | `ue.URL` / `ue.Error()` | `safeErr.Unwrap` 的脱敏副本 |

### ❌ 挡不住的(**这一层挡不住 ⇒ 不是本卡的锅**)

1. **拆开回显**:上游把凭据**拆成两段**再回显 —— 比如 `{"sig_name":"sig","sig_value":"SECRET"}` 里值没有贴着键(本卡能挡:值贴着 `sig_value` 这个标签 ⇒ 挡得住);真正的拆开是
   - 值与键**分离在不同字段**且字段名不含关键词(如 `{"a":"SECRET"}`);
   - 值里**插了分隔符**(如 `s i g = S E C R E T`、`sig=SE\nCRET`);
   - 值被**拆成多段拼接**(`"SEC" + "RET"` 出现在两个 JSON 字段里)。
   ⇒ 任何「按形态匹配」的规则都认不出来。这属于 **X-10 的代理错误分支**与 **P2-7 的真实抓包样本**要定的范围(「上游到底会回显什么形状」目前**未实测**)。
2. **换编码**:凭据被编码后再回显 —— base64 / hex / URL-encode / JSON 的 `sig=` 转义 / 零宽字符插入 ⇒ 规则认的是**明文形态**,认不出编码形态。
   ⇒ 要挡这一层得**先解码再脱敏**,而解码本身会有歧义(base64 串与普通散文无法区分)⇒ 属于设计级决定,不在本卡。
3. **没有标签的散文型回显**:上游直接写「你的密钥是 ABCD123」⇒ 既没有标签也没有 scheme,规则无从下手(只能靠「英文散文一律不可信」这种过宽的规则,代价太大)。
4. **本次收口的范围之外**:本卡**没有**动 `internal/auth` 与 `internal/pool/authrefresh`(M404 / M405 / M402 / M398 归 **X-10**),`internal/imgapi` 的 `httpError` 的 body 形状归 **P2-7 的实测样本**。

---

## 八、验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
$ go build ./...
(无输出 = 通过)
$ go vet ./...
(无输出 = 通过)
$ go test ./internal/imgapi/... ./internal/proxy/... ./internal/util/... -count=1
ok  	gptrgtry/internal/imgapi	0.457s
ok  	gptrgtry/internal/proxy	0.233s
ok  	gptrgtry/internal/util	0.737s
```

**全仓(`go test ./... -count=1`)也全绿**(顺带跑了,确认没踩别人的在途代码):

```
ok  	gptrgtry/internal/control/agent	2.788s      ok  	gptrgtry/internal/pool/authrefresh	0.309s
ok  	gptrgtry/internal/control/master	2.961s    ok  	gptrgtry/internal/pool/errmap	0.921s
ok  	gptrgtry/internal/fingerprint	0.679s     ok  	gptrgtry/internal/pool/imgquota	0.349s
ok  	gptrgtry/internal/gateway	0.469s             ok  	gptrgtry/internal/pool/postgres	0.720s
ok  	gptrgtry/internal/httpclient	0.927s          ok  	gptrgtry/internal/pool/sqlite	4.160s
ok  	gptrgtry/internal/imgapi	0.910s              ok  	gptrgtry/internal/prooftoken	0.702s
ok  	gptrgtry/internal/mailbox	2.037s             ok  	gptrgtry/internal/proxy	0.202s
ok  	gptrgtry/internal/pgdsn	0.688s               ok  	gptrgtry/internal/register	0.252s
ok  	gptrgtry/internal/pkce	0.685s                ok  	gptrgtry/internal/sentinel	0.314s
ok  	gptrgtry/internal/pool	7.154s                ok  	gptrgtry/internal/so	0.539s
ok  	gptrgtry/internal/token	1.256s                ok  	gptrgtry/internal/totp	0.408s
ok  	gptrgtry/internal/turnstile	0.705s             ok  	gptrgtry/internal/usage	4.333s
                                                    ok  	gptrgtry/internal/util	0.724s
```

**索引里的格式检查**(`core.autocrlf=true` ⇒ 看索引不看工作区):

```bash
for f in <本卡的 12 个文件>; do git show ":$f" | gofmt -d; done
```
⇒ **无任何输出**(12 个文件全部干净)。

---

## 九、提交号

| # | 提交 | 内容 |
|---|---|---|
| 1 | `ffd9e7d` | `fix(imgapi,proxy): X-6 凭据面收口(代理脱敏下沉到 internal/util + 错误文本兜底)` —— 实现 + 测试(12 个文件) |
| 2 | `b1e6e97` | `docs(ledger): X-6 的九条(M8/M11/M23/M35/M36/M37/M43/M62/M154)标记为 fixed` —— 账本九节的状态行(填的是第 ① 个提交的 sha) |
| 3 | 本文件所在提交 | `docs(orchestration): X-6 报告` —— 本报告 |

⇒ 账本里引用的 sha 是第 ① 个提交 `ffd9e7d` ✓(卡片要求:实现提交里拿不到自己的 sha ⇒ 分两个提交)。

---

## 十、顾虑

1. **⚠️ 我改了 `redactSecrets` 内部的执行顺序(cookie 规则排到了带标签规则前面)** —— 卡片只钉死了「scheme 先于带标签」,这一条没动。但我发现:带标签规则的替换值是 `***`,而 `*` **不在** cookie 规则的值字符集里 ⇒ 带标签先跑会把 cookie 的**整串**值从中间截断,后半截(`; other=zzz987654`)留在错误文本里 —— **那是凭据泄漏**(实测:改动前 `TestRedactSecrets_SecretValuesAreGone` 的「cookie 多段值」那条用例真的红了)。所以必须让 cookie 先跑。
   ⇒ 这是本卡**唯一**一处没照卡片字面做的取舍,方向是「宁可多抹、不能漏凭据」,与卡片一致。若协调方认为顺序必须原封不动,请驳回这一条,我改成别的方案(例如给带标签规则的替换值换一个不含 `*` 的占位符)。
2. **`secretLabelPattern` 的「段尾」判定比「整段相等」宽** —— 这是卡片要求同时解决「粘连型」(`mysig`)的必然代价(§六第 1~3 条列了误抹面)。若协调方觉得 `valid=` / `monkey=` 这类误抹不可接受,唯一的收窄办法是**放弃粘连型**(只保留「整段相等」),那 `mysig=` 就会重新漏 —— 与卡片的方向相反。
3. **`util.RedactProxy` 把协议形式的 query / fragment 也抹了** —— 代理地址本来不该有 query,但如果将来有人用 `Redact` 打印带 query 的东西,那条 query 就看不到了。
4. **`internal/proxy.Redact` 对认不出来的写法,返回值从 `<invalid proxy url>` 变成了 `***`** —— 有没有别的调用方依赖那个字面量,我查过全仓:只有 `cmd/regtest`、`internal/auth`、`internal/proxy` 的打印路径,**没有人断言那个字面量** ✓(但这是个**对外可见**的行为变化,记一笔)。
5. **`safeErr` 现在实现了 `Timeout()` / `Temporary()`** ⇒ 它现在**满足 `net.Error` 接口** ⇒ `errors.As(err, &netErr)` 会先命中外层的 `safeErr` 而不是里层的 `*url.Error`。两者的 `Timeout()` 答案一致(透传),但**类型断言的对象变了** —— 万一将来有人写 `err.(net.Error)` 拿到的类型不同,行为不变(值一样),只是类型名不同。
6. **X-10 的边界**:`internal/auth` 与 `internal/pool/authrefresh` 的代理错误分支(M404 / M405 / M402 / M398)我**没碰**;共享函数的签名/语义/用法写在 §三 与 `internal/util/redact.go` 的注释里,X-10 直接调 `util.RedactProxy` 即可。
7. **本卡没有实测上游 4xx body 的真实形状**(那是 P2-7 的活)⇒ M23 只做到「链路必须过 `redactSecrets`」这一层,「按错误码归一化 + 只留可判定的信号」仍未做。
8. **工作区里有别的执行者的在途代码**(`cmd/gateway/**`、`internal/pool/**`、`internal/imgapi/retry.go`):我**没有**碰、**没有**提交它们(提交一律带显式 pathspec);全仓 `go build` / `go vet` / `go test` 在我收尾时是**全绿**的。
