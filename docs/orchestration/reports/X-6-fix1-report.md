# X-6 修复轮 1/5 报告 · F1 / F2 / F3

- **卡片**：[X-6](../tasks/X-6.md)「## 修复轮 1/5 简报正文（**逐字** —— 2026-12-04)」
- **评审报告**：[X-6-review.md](X-6-review.md)（Needs fixes:0 Critical / 1 Important / 7 Minor）
- **执行者**：X-6 卡实现者（复用 `impl1`）
- **修复提交**：`6ce11e2` —— `fix(imgapi,util): X-6 修复轮 1/5(F1 IPv6 方括号分支 / F2 transport 文本过 redactSecrets / F3 注释订正)`
- **报告提交**：本文件（单独一个提交,带显式路径）
- **基线**：`d4035f7`（协调方定的改动边界基线）
- **状态**：DONE

---

## 一、F1（Important）· `internal/util.RedactProxy` 的 IPv6 方括号分支整串回显

### 改前的事实（`git show d4035f7:internal/util/redact.go`,第 75-78 行）

```go
// 裸写法。IPv6([::1]:8080)里面全是冒号,不能按四段式切。
if strings.HasPrefix(s, "[") {
    return s
}
```

这一支**原样返回输入** ⇒ 厂商导出的 `[2001:db8::1]:8080:user:pass`（方括号 + 四段式）**整条吐出去** ⇒ **口令没抹** ⇒ 与本卡自己在 `internal/proxy/normalize.go` 里写着的承诺（「拿**原始行**来打印也不会漏口令」）直接矛盾。

### 改后的做法（`internal/util/redact.go`）

```go
// 裸写法。IPv6([::1]:8080)里面全是冒号,不能按四段式切。
//
// ⚠️ **只放行「[ipv6]:port」**——后半截没有凭据的写法。
// 厂商也导出「[ipv6]:port:user:pass」这种四段式(方括号 + 四段),
// 那一支若原样返回 ⇒ **口令整条出去** ⇒ 与本函数自己的承诺矛盾。
// ⇒ 判据是「`]:` 后面是不是只剩端口」,**不是**切四段式。
if strings.HasPrefix(s, "[") {
    if i := strings.Index(s, "]:"); i > 0 {
        if isPortDigits(s[i+2:]) {
            return s
        }
    }
    // 后半截还有东西(多半是凭据)⇒ 可能藏着口令,不说。
    return "***"
}
```

- **判据**:`]:` 之后**只剩端口**（`isPortDigits`,同文件里现成的）才放行;其余一律 `***`。
- ⚠️ **没有**用「切四段式」的办法处理 IPv6（IPv6 本身全是冒号,四段式切法在这里没有意义）。
- 「没有凭据的 `[ipv6]:port`」**仍然原样放行** ⇒ 诊断信息(host:port)不丢。
- 「后半截有东西但认不出来」（如 `[::1]:8080:bob`）⇒ `***`（宁可少说,也不能把可能的凭据说出去）。

### 对应用例（`internal/util/redact_test.go`）

- `TestRedactProxy_IPv6FourPartNeverEchoesPassword` —— 三种输入（`[::1]:8080:bob:<口令>` / `[2001:db8::1]:8080:bob:<口令>` / `[::1]:8080:bob`）,断言**口令的真实值**不出现。
  ⚠️ 断言的是**真实值不出现**,**没有**断言「`***` 出现没出现」（后者恒真）。
- `TestRedactProxy_IPv6WithoutCredentialsIsKept` —— `[::1]:8080` / `[2001:db8::1]:8080` 必须**原样放行**（防止将来有人把这一支整个抹成 `***`,把诊断信息也丢了）。

---

## 二、F2（协调方追加）· transport 错误文本没过 `redactSecrets`

### 改前的事实（`git show d4035f7:internal/imgapi/assets.go`,`transportErrText` 的末尾）

```go
	text = urlInTextRe.ReplaceAllStringFunc(text, redactURL)
	// 兜底:按**键名**抹键值对(见 secretKVRe 的注释)。
	text = secretKVRe.ReplaceAllString(text, "${1}=***")
	return strings.TrimSpace(text)
}
```

`redactSecrets` 的调用点只有三处（`internal/imgapi/errors.go:121` / `:229` / `:238`）⇒ **没有一处是 transport 文本** ⇒ transport 文本只过了「URL 规则 + `=` 键值对兜底」⇒ `token: SECRET`（**冒号**形态）、JSON 形态 `{"token":"SECRET"}`、`Authorization: Bearer SECRET`、以及**邮箱**在 transport 错误文本里**原样留着** ⇒ 与全局硬约束「上游返回的 token / cookie / 邮箱一律不进错误文本」擦边。

### 改后的做法（`internal/imgapi/assets.go`）

```go
	text = urlInTextRe.ReplaceAllStringFunc(text, redactURL)
	// 兜底:按**键名**抹键值对(见 secretKVRe 的注释)。
	text = secretKVRe.ReplaceAllString(text, "${1}=***")
	// 最后再过一遍 redactSecrets:cookie / Bearer / JWT / 邮箱 / `token: xxx`
	// 这些形态**不是「键=值」**,上面的规则一条都认不出来。
	// (redactSecrets 原来只在「构造上游错误消息」时被调用 ⇒ transport 文本
	//  一条都没过 ⇒ 与「邮箱一律不进错误文本」这条硬约束擦边。)
	//
	// ⚠️ **幂等**:已经是 "***" 的值不会被二次破坏
	// (labelledSecretRe 的值字符集不含 "*" ⇒ "sig=***" 匹配不上)。
	text = redactSecrets(text)
	return strings.TrimSpace(text)
}
```

- **幂等性**已核对:`redactSecrets` 的值字符集是 `[A-Za-z0-9._\-+/=~]+`（**不含 `*`**）⇒ 已经是 `sig=***` / `authorization=***` 的文本第二次跑时**匹配不上** ⇒ 不会被二次破坏;JWT / 邮箱被抹成 `***` 之后同理。
- ⚠️ **没有**改 `redactSecrets` 本体（它的顺序与形状已被 M62 与本卡评审钉死）—— 只在**调用点**多过一次。
- 代价:transport 文本里更激进地丢诊断信息 ⇒ 与卡片方向（「宁可丢诊断信息,也不能漏凭据」）一致。

### 对应用例（`internal/imgapi/credentials_test.go`）

- `TestTransportErrText_GoesThroughRedactSecrets` —— 一条 transport 错误文本里**同时**含**邮箱**(`user@example.com`)与 **JSON 形态的 token**(`{"token":"SUPERSECRET"}`)⇒ 断言**两者都不出现**;另外断言诊断信息 `upstream said` 必须留着。

---

## 三、F3（协调方追加）· `secretLabelPattern` 的注释与实际形状不符

### 改前的事实（`git show d4035f7:internal/imgapi/errors.go`,第 332 行与第 340-341 行）

```
// ⚠️ 形状为什么是「**任一段以关键词结尾**」而不是「关键词落在标签的**最后一段**」
...
// 新形状:标签先按分隔符(`_` / `-` / 其它非字母数字)切词,
// **任一段以关键词结尾**就算命中 —— 上面两种形态一起解决。
```

实际形状是 `(?:[a-z0-9_\-]*)(关键词)(?:[_\-][a-z0-9_\-]*)?` ⇒ **关键词必须结束一段**（`signaturevalue=abc` 这种段内粘连后缀**认不出来**）⇒ 注释的措辞会让人以为「关键词在段中间也算」。

### 改后的做法（`internal/imgapi/errors.go`,**只改注释**）

```
// ⚠️ 形状为什么是「**关键词必须结束一段**」而不是「关键词落在标签的**最后一段**」
// (旧形状是 `(?:[a-z0-9]+[_\-])*(关键词)`):
//
//   - **后缀型**:`password_hash=abc` / `token_value=abc` / `sig_value=abc`
//     —— 旧形状认不出来(关键词不在最后一段);
//   - **粘连型**:`mysig=abc` / `xsignature=abc`
//     —— 旧形状也认不出来(关键词与前词之间**没有分隔符**,没有词边界)。
//
// 新形状:标签先按分隔符(`_` / `-` / 其它非字母数字)切词,
// **关键词必须结束一段**(段内可以粘连前缀,如 `mysig`)才算命中
// —— 上面两种形态一起解决。
//
// ⚠️ 「结束一段」是**硬要求**:关键词后面若还有别的词(段内的粘连后缀,
// 如 `signaturevalue=abc`),就**认不出来** —— 那是本形状的已知边界。
```

⇒ **形状（正则常量本身）一个字没动**。

---

## 四、两条变异的证据

⚠️ **变异在「仓库外的干净拷贝」上做**（协调方要求）:

```bash
TMP=/tmp/x6mut1 && rm -rf "$TMP" && mkdir -p "$TMP/repo"
git archive HEAD | tar -x -C "$TMP/repo"        # HEAD = 6ce11e2(含本轮三条修复)
cp "$TMP/repo/internal/util/redact.go" "$TMP/repo/internal/imgapi/assets.go" "$TMP/repo/pristine/"
```

⚠️ **踩到的一个坑（如实记下）**:`go` 在**系统临时根目录**下会忽略 `go.mod`（golang.org/issue/26708）——
`go build ./internal/...` 报 `go: warning: ignoring go.mod in system temp root C:\Users\admin\AppData\Local\Temp`。
⇒ 解法:把拷贝**多套一层**(`$TMP/repo`)⇒ 模块根的父目录不再是系统临时根 ⇒ 正常。
（另:本机 `git archive` 解出来的文件是 **CRLF** ⇒ 锚点按 CRLF 写/匹配,否则命中数是 0。）

**还原方式**:从 `pristine/` 逐字节 `cp` 回来（**没有**用 `git checkout --` / `git restore`),并用 sha1 比对确认。

| # | 锚点(原文) | 命中数 | 改成了什么 | 红在哪个用例 | 失败输出行 | 还原后 sha1 |
|---|---|---|---|---|---|---|
| 1 | `internal/util/redact.go` 的整支:`if strings.HasPrefix(s, "[") {` + 内层 `strings.Index(s, "]:")` / `isPortDigits(s[i+2:])` / `return "***"` | **1** | 退回成 `if strings.HasPrefix(s, "[") { return s }`（原样返回整条输入） | `TestRedactProxy_IPv6FourPartNeverEchoesPassword` | `redact_test.go:103: "[::1]:8080:bob:placeholder-pass" 的输出泄漏了口令:"[::1]:8080:bob:placeholder-pass"`<br>`redact_test.go:103: "[2001:db8::1]:8080:bob:placeholder-pass" 的输出泄漏了口令:"[2001:db8::1]:8080:bob:placeholder-pass"` | `4f5fdfb5a8e52f8f96698be7ebeb277dd300bd9a`(**与变异前逐字节一致**) |
| 2 | `internal/imgapi/assets.go`:`text = redactSecrets(text)` + `return strings.TrimSpace(text)` | **1** | 去掉 `text = redactSecrets(text)` 这一行（F2 的修复没了） | `TestTransportErrText_GoesThroughRedactSecrets` | `credentials_test.go:71: 错误文本里还留着凭据 "SUPERSECRET":Get "http://127.0.0.1:1/backend-api/estuary/content": upstream said {"token":"SUPERSECRET"} for user@example.com`<br>`credentials_test.go:74: 错误文本里还留着邮箱 "user@example.com":Get "http://127.0.0.1:1/backend-api/estuary/content": upstream said {"token":"SUPERSECRET"} for user@example.com` | `4ad1421678dbfaca0a11996fa22c0097ac4965bc`(**与变异前逐字节一致**) |

**两条变异的 `go build ./internal/...` 都是 OK（编译得过）**,退出码非 0（用例变红）。
还原后重跑:`ok gptrgtry/internal/util 0.796s / ok gptrgtry/internal/imgapi 0.479s / ok gptrgtry/internal/proxy 0.196s`。
临时目录 `/tmp/x6mut1` 与临时脚本**已删除**（不入库）。

---

## 五、验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
$ go build ./...
(无输出 = 通过)
$ go vet ./...
(无输出 = 通过)
$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.622s
ok  	gptrgtry/internal/auth	0.276s
ok  	gptrgtry/internal/browserfp	0.682s
ok  	gptrgtry/internal/cliconf	0.768s
ok  	gptrgtry/internal/control	0.757s
ok  	gptrgtry/internal/control/agent	3.169s
ok  	gptrgtry/internal/control/master	3.278s
ok  	gptrgtry/internal/fingerprint	0.685s
ok  	gptrgtry/internal/gateway	0.429s
ok  	gptrgtry/internal/httpclient	0.931s
ok  	gptrgtry/internal/imgapi	0.617s
ok  	gptrgtry/internal/mailbox	2.369s
ok  	gptrgtry/internal/pgdsn	0.674s
ok  	gptrgtry/internal/pkce	0.667s
ok  	gptrgtry/internal/pool	6.731s
ok  	gptrgtry/internal/pool/authrefresh	0.347s
ok  	gptrgtry/internal/pool/errmap	1.262s
ok  	gptrgtry/internal/pool/imgquota	0.357s
ok  	gptrgtry/internal/pool/postgres	0.252s
ok  	gptrgtry/internal/pool/sqlite	3.997s
ok  	gptrgtry/internal/prooftoken	0.920s
ok  	gptrgtry/internal/proxy	0.227s
ok  	gptrgtry/internal/register	0.354s
ok  	gptrgtry/internal/sentinel	0.371s
ok  	gptrgtry/internal/so	0.678s
ok  	gptrgtry/internal/token	0.216s
ok  	gptrgtry/internal/totp	0.588s
ok  	gptrgtry/internal/turnstile	1.145s
ok  	gptrgtry/internal/usage	0.274s
ok  	gptrgtry/internal/util	0.869s
```

⚠️ 全仓测试**没有**只在 `cmd/gateway` / `internal/cliconf` 上红 ⇒ 另一个执行者(P5-3 修复轮)的在途代码在我收尾时是**绿的**;我**没有碰**那些文件。

**用例计数**(`internal/util` + `internal/imgapi` + `internal/proxy`,`-count=1 -v`):顶层 **145** 条 PASS（上一轮 142 ⇒ 本轮 +3）,连同子用例合计 **249** 条 PASS,**SKIP 0**。

**索引里的格式检查**（`core.autocrlf=true` ⇒ 看索引不看工作区）:

```bash
for f in internal/util/redact.go internal/util/redact_test.go \
         internal/imgapi/assets.go internal/imgapi/credentials_test.go internal/imgapi/errors.go; do
  git show ":$f" | gofmt -d
done
```

⇒ **无任何输出**（5 个文件全部干净）。

---

## 六、改动边界自检

**我自己的代码提交**(`git show --name-only 6ce11e2`)—— **恰好 5 个文件,全在允许清单里**:

```
internal/imgapi/assets.go
internal/imgapi/credentials_test.go
internal/imgapi/errors.go
internal/util/redact.go
internal/util/redact_test.go
```

**基线范围**(`git diff --name-only d4035f7..6ce11e2`):

```
cmd/gateway/main_test.go                              ← 别人的(P5-3 修复轮 32dfd1c)
docs/orchestration/reports/P5-3-task5-fix1-report.md    ← 别人的(1d30cf9)
internal/cliconf/cliconf.go                            ← 别人的(32dfd1c)
internal/cliconf/cliconf_test.go                       ← 别人的(32dfd1c)
internal/imgapi/assets.go                              ← 我的
internal/imgapi/credentials_test.go                    ← 我的
internal/imgapi/errors.go                              ← 我的
internal/util/redact.go                                ← 我的
internal/util/redact_test.go                           ← 我的
```

⚠️ **如实说明**:这个范围里**混进了另一个执行者(P5-3 修复轮)的两个提交**(`32dfd1c` / `1d30cf9`)——
它们在我这一轮开工**之后**落到了同一个分支上(`d4035f7` 与 `6ce11e2` 之间),**不是我的改动**。
我这轮的提交 `6ce11e2` **只**含上面那 5 个文件(见上面的 `git show --name-only`),
本报告所在提交再加一个 `docs/orchestration/reports/X-6-fix1-report.md`。
⇒ **我碰过的文件**总共 6 个,全在允许清单内;`cmd/gateway/**` 与 `internal/cliconf/**` 我一个字没碰。

**没碰的东西(简报「本轮不许改」清单逐条自查)**:

| 不许改的 | 状态 |
|---|---|
| `internal/util/redact.go` 的其余部分(语义 / 注释 / 用法示例) | ✅ 只动了 F1 指的那一支 |
| `redactSecrets` 的顺序与形状 | ✅ 一个字没动(F2 只是**多调一次**) |
| `internal/proxy/normalize.go` / `internal/imgapi/imgapi.go` 的委托调用 | ✅ 没动 |
| `internal/proxy/sticky.go` | ✅ 没动 |
| `internal/imgapi/retry.go` / `internal/imgapi/retry_test.go` | ✅ 没动 |
| 账本那 9 节状态行(M8/M11/M23/M35/M36/M37/M43/M62/M154) | ✅ 没动 |
| 卡片状态 | ✅ 没动(由协调方统一改写) |
| 上一轮的报告 `X-6-report.md` | ✅ 没动(它是历史记录;§六 的误抹清单不准确一事已由账本 M705 订正) |

---

## 七、我**没有**验证到的部分(如实列出)

1. **「`[ipv6]:port:user:pass` 这种写法今天不可达」这个事实我没有独立复核** —— 评审说 `internal/proxy.Normalize` 会拒掉它(`normalize.go:81-87` 端口解析失败)。我**信了**评审的结论,没有自己去读 `Normalize` 那一段确认;我的修复不依赖这个事实(它只影响「可达性」的分档,不影响修法本身)。
2. **F2 的幂等性我只做了「推理 + 现有用例全绿」两层验证** —— 没有专门写一条「`redactSecrets` 跑两遍结果不变」的用例。理由:幂等性只影响**输出形态**(会不会出现 `***=***` 这种怪东西),而现有 249 条用例(含 M36/M35/M23/M43 那批)全绿 ⇒ 没有出现形态异常。但**没有**一条用例直接断言「跑两遍 == 跑一遍」。
3. **上游 4xx body 的真实形状仍未实测**(P2-7 的活)—— F2 只能保证「transport 文本过一遍 `redactSecrets`」,不能保证「上游回显的每一种形态都被认出来」。
4. **「拆开回显 / 换编码」这一层仍然挡不住**(上一轮报告 §七 的边界不变)—— F2 补的是**形态匹配**这一层,不是解码层。
5. **`secretKVRe` 的值字符集在 `&` / `;` 处截断**(评审 Minor 2 / 账本 M702)—— 本轮**没修**(不在本轮范围)⇒ 含 `&` / `;` 的凭据仍只被抹掉前半截。
6. **`sticky.go` 的 `known` 与 `Replacer` 键集重复**(评审 Minor 6 / 账本 M703)—— 本轮**没修**。
7. **我没有重跑上一轮的四条变异**(X6-M1~M4)—— 评审说它也没重跑(纪律:不为确认报告而重跑)。本轮只重做了本轮的两条。⚠️ 上一轮的实现代码**一行没动**(本轮 diff 里没有 `internal/imgapi/errors.go` 的形状改动、没有 `internal/proxy/**` 的改动)⇒ 上一轮那四条变异的结论不受本轮影响。
8. **`cmd/gateway/main_test.go` 与 `internal/cliconf/**` 的在途改动我完全没看、没碰、没提交** —— 全仓测试在我收尾时是绿的,但那是**那一瞬间**的状态;他们后续的改动可能再变。

---

## 八、提交号

| # | 提交 | 内容 |
|---|---|---|
| 1 | `6ce11e2` | `fix(imgapi,util): X-6 修复轮 1/5(F1 IPv6 方括号分支 / F2 transport 文本过 redactSecrets / F3 注释订正)` —— 5 个文件 |
| 2 | 本文件所在提交 | `docs(orchestration): X-6 修复轮 1/5 报告` —— 本报告 |

⇒ 卡片「不许改」清单里的九节账本状态行**没动** ⇒ 账本不需要更新。
