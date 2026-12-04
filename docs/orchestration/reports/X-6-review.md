# X-6 任务评审 · 错误文本与代理脱敏的凭据面收口

- **卡片**：[X-6](../tasks/X-6.md)
- **被评审的 diff**：`a95a18e..b1e6e97`（评审包 `.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/review-x6.diff`，13 个文件）
- **评审者**：任务评审者（只读评审；除本文件外未动工作区）
- **结论**：**Needs fixes**（1 条 Important，修法很小；其余全部通过）

---

## Spec Compliance

- ✅ **基本符合**，但有 1 处**实现引入的回显路径**需要修（Important 1）：`internal/util/redact.go:76-78`。

九条逐条核对（行号取自已提交的 `b1e6e97`）：

| # | M | 卡片要求 | 实现 | 判定 |
|---|---|---|---|---|
| ① | M8 | `internal/proxy.Redact` 认四种写法 | `internal/proxy/normalize.go:197-199` 改调 `util.RedactProxy`；四种写法在 `internal/util/redact.go:50-107` | ✅（但共享实现有一处回显 ⇒ Important 1） |
| ② | M11 | 脱敏实现下沉到 `internal/util`，两边都调 | `internal/util/redact.go:50`；`internal/proxy/normalize.go:198`、`internal/imgapi/imgapi.go:237` 都调它 | ✅ 叶子包约束守住：`grep -rn "gptrgtry/internal" internal/util/*.go` **零命中**（`internal/util` 不 import 任何 `internal/*`）⇒ 不成环；`internal/imgapi` 仍未 import `internal/proxy` |
| ③ | M23 | HTTP 错误链路必须过 `redactSecrets` + 包级规则 + 一条测试 | `internal/imgapi/errors.go:121` 顺序**未动**（`raw` 仍是原始 body，`retryAfter(header, raw)` 仍拿原始 body）；包级规则写进 `internal/imgapi/imgapi.go:13-22`；测试 `internal/imgapi/credentials_test.go` 的 `TestHTTPError_MessageGoesThroughRedactSecrets` | ✅ |
| ④ | M35 | `Unwrap` 交回**脱敏副本**，`errors.Is(context.Canceled)` 仍成立 | `internal/imgapi/assets.go:177-193`：`ue2 := *ue; ue2.URL = redactURL(ue.URL); ue2.Err = &safeErr{...}` | ✅ 且 `safeErr` 补 `Timeout()/Temporary()`（`assets.go:154-161`）**是必需的**：`url.Error.Timeout()` 看的是 `e.Err`，副本里的 `Err` 换成 `*safeErr` 后不补这两个方法就会恒为 false —— 实现者的推理正确 |
| ⑤ | M36 | `transportErrText` 末尾加按键名兜底，两条漏网路径都要挡住 | `internal/imgapi/assets.go:230` 的 `secretKVRe` + `:202` 的兜底替换；两条路径都有用例 | ✅ |
| ⑥ | M37 | `postJSON` 两处套 `safeTransportError` + 包级注释 | `internal/imgapi/imgapi.go:256,261` | ✅ |
| ⑦ | M43 | estuary 的 `io.ReadAll` 套 `safeTransportError` | `internal/imgapi/assets.go:71`（顺带统一了 `getJSON` 的 `:115`）—— 超出卡片字面但与包级规则一致，**不算「多了」** | ✅ |
| ⑧ | M62 | 标签形状扩充（`password_hash` / `token_value` / `sig_value` / `mysig`） | `internal/imgapi/errors.go:353` | ✅ 四种形态全部认得出（见下「判断 2」） |
| ⑨ | M154 | `renderIdentity` 错误文本去掉渲染结果、只列未识别占位符 | `internal/proxy/sticky.go:115-190` | ✅ 占位符名从**模板**取（`sticky.go:152-170`），不是从渲染结果取 —— 方向正确 |

- **交付物**：新包 `internal/util/redact.go` ✅、`internal/util/redact_test.go` ✅、`internal/proxy/{normalize,redact_test}.go` ✅、`internal/imgapi/{assets,errors,imgapi,credentials_test,redact_test}.go` ✅、`internal/proxy/{sticky,sticky_test}.go` ✅、账本九节状态行 ✅（diff 里 18 行 = 9 节 × 2，引用的 sha 是实现提交 `ffd9e7d` ✅）。
- **「多了」检查**：只有三处超出卡片字面，全部是「更严」或「必要的配套」，我判定**可接受**：① `getJSON` 的 `io.ReadAll` 一并套 `safeTransportError`（`assets.go:115`）；② `safeErr` 补 `Timeout()/Temporary()`（不补就破坏语义）；③ `RedactProxy` 对协议形式额外抹掉 query/fragment（`internal/util/redact.go:69-71`）—— 顺带修掉了旧 `internal/proxy.Redact` **会保留 query**（即旧实现会漏 query 里的值）。
- **「理解错了」检查**：无。卡片钉死的两条边界都没被破坏 —— ① `httpError` 里脱敏的时机没动（`errors.go:121` 仍是「先脱敏后截断」，`raw` 不动）；② `redactSecrets` 的「scheme 先于带标签」没被打破（`errors.go:395` bearer → `:398` labelled，顺序正确）。

### ⚠️ Cannot verify from diff

- **四条变异自证**：我核了锚点唯一性（四个锚点各命中 1 处）与「失败输出是否与代码逻辑自洽」（见 Strengths），但按评审纪律**没有重跑**它们（它们在仓库外的干净拷贝上做，我无法在不写临时目录的前提下复核）。建议协调方按卡片「验收」节自己再跑一遍四条变异。
- **`go build ./... && go vet ./... && go test ./... -count=1` 全绿**与「索引里 12 个文件 `gofmt -d` 无输出」：报告给了输出，**未重跑**（纪律：不为确认报告而重跑整套）。
- **M23 的上游 4xx body 真实形状**：仍未实测（卡片自己就把它挂在 P2-7）；本卡只做到「链路必须过 `redactSecrets`」这一层，**符合卡片**。
- **`internal/imgapi/imgapi.go:135` 的 `fmt.Errorf("imgapi: set proxy: %w", err)`**：这一条不套 `safeTransportError`。我查了上游 `tls-client@v1.16.0/client.go:178-192`，`SetProxy` 的错误只带 scheme（`invalid config: ... (scheme %q)`），**不带整条地址** ⇒ 不是凭据面。但这是「我查了一处」得出的结论，协调方若关心可复核该处。

---

## Strengths

- **共享实现下沉得干净**：`internal/util/redact.go:1-48` 的注释把「为什么放在 internal/util」「认哪四种写法」「语义约定」「典型用法」全写清了 —— 卡片协调方备注里点名要求「把那个函数的签名与用法写清楚（免得 X-10 重新实现一份）」，这一条被完整兑现（`redact.go:40-48` 的用法示例直接可抄）。
- **叶子包边界真的守住了**：`grep -rn "gptrgtry/internal" internal/util/*.go` 零命中；`internal/imgapi` 也确实没有 import `internal/proxy`（`internal/imgapi/imgapi.go:234-237` 的注释还专门解释了「为什么不下沉到 internal/proxy」）。这是本卡最容易踩的坑，实现者踩对了。
- **脱敏副本 + `Timeout()/Temporary()` 的推理是对的**，不是照抄卡片：`internal/imgapi/assets.go:148-161` 的注释指出 `url.Error.Timeout()` 的实现是「看 e.Err 是不是 net.Error」，所以内层换成 `*safeErr` 后必须补这两个方法，否则副本的 `Timeout()` 恒为 false。我核了 stdlib 的实现，结论一致。
- **测试断言的是真凭据值，不是「`***` 出现没出现」**：`internal/imgapi/credentials_test.go` 的 M23/M36/M35/M37/M43 用例全部 `strings.Contains(out, "SUPERSECRET")` 式断言（卡片「验收」节明确要求「不要断言 `***` 出现没出现」）；`internal/util/redact_test.go` 的「畸形」用例（`://bob:…`、`http://[::1`）证明作者想过解析失败路径。
- **测试全程离线**：`internal/imgapi/credentials_test.go` 自带 `fakeHTTPClient`（实现了 `httpclient.AuroraHttpClient`）与 `errBody`，一个网络包都不发，也不继承任何环境变量 —— 符合「测试全部离线 + 不许继承 `OPENAI_*`」两条硬约束。
- **变异锚点选得准、失败输出与代码逻辑自洽**（我逐条独立推导过）：① 删掉 `secretKVRe` 那行 ⇒ `upstream said: sig=SUPERSECRET is invalid` 必然留原样（`secretKVRe` 是唯一能认裸 `sig=` 的规则）；② `secretLabelPattern` 换回旧形状 ⇒ `password_hash=` 必然不匹配（旧形状要求关键词在最后一段）；③ `Unwrap` 换回原样 ⇒ `ue.URL` 必然还带 `sig=`；④ `Redact` 换回旧实现 ⇒ `url.Parse("bob:pass@1.2.3.4:8080")` 的 `u.User==nil` ⇒ 口令原样出去。四条都编译得过、锚点唯一、还原用逐字节拷贝 + sha1 比对 —— **符合卡片「变异自证」的要求**。
- **`renderIdentity` 的修法方向精确**：`internal/proxy/sticky.go:152-170` 从**模板**（配置文本）取占位符名，而不是从渲染结果取；并且 `sticky.go:165-168` 还处理了「花括号来自替换值而不是模板」的情况（返回「(占位符名未知)」而不是把渲染结果带出去）。
- **包级规则写在了对的地方**：`internal/imgapi/imgapi.go:13-22` 的三条规则里，「先脱敏、再截断」那条把「劈成半截的凭据认不出来」的理由写清楚了；我核过全包的 transport 错误出口 —— `assets.go:63,71,109,115`、`imgapi.go:256,261`、`conversation.go:213` **全部**套了 `safeTransportError`，剩下的 `%w` 全是 JSON 解析/marshal/TLS 构造（不是 transport 错误）⇒ 规则真的落地了，不是只写在注释里。

---

## Issues

### Critical (Must Fix)

（无）

### Important (Should Fix)

**1. `internal/util/redact.go:76-78` —— IPv6 方括号写法整串回显 ⇒ 带口令的原始行会原样出去**

```go
// 裸写法。IPv6([::1]:8080)里面全是冒号,不能按四段式切。
if strings.HasPrefix(s, "[") {
    return s
}
```

- **哪里错了**：这一支**原样返回**输入。厂商导出的 IPv6 代理行常写成 `[2001:db8::1]:8080:user:pass`（四段式 + 方括号），这一支直接把它整个吐出去 ⇒ **口令没被抹**。这与本卡的硬约束（`internal/proxy/normalize.go:187-189` 的注释：「拿**原始行**来打印也不会漏口令」）直接矛盾。
- **为什么要紧**：① 这是**本卡新引入的**回显路径 —— 旧 `internal/proxy.Redact`（`url.Parse` + `u.Redacted()`）对 `[::1]:8080:bob:secret` 会解析失败并返回 `<invalid proxy url>`，**不漏**；旧 `internal/imgapi.redactProxy` 也有同一支提前返回，但它只服务 imgapi 内部。现在这一支成了全仓唯一的 canonical helper，语义反而从「不漏」变成「漏」。② 卡片的方向是「宁可丢诊断信息，也不能漏凭据」，而这里的等价写法只是把「看不懂的写法」判成 `***`（实现者自己在 `redact.go:106` 就是这么做的），收窄代价为零。
- **当前可达性（据我查到的事实，供协调方分档）**：**今天不可达** —— 池子里的条目都是 `Normalize` 规范化过的（`internal/proxy/file.go:58`、`internal/proxy/api.go:225/257/288/325`），而 `Normalize` 会把这一形态拒掉（`internal/proxy/normalize.go:81-87` 端口解析失败）；`Redact` 的现有调用方（`cmd/regtest/*.go`、`internal/proxy/probe.go:90,109`、`internal/proxy/proxy.go:57`、`internal/auth/auth.go:162`）传的都是规范化 URL 或池条目。
- **怎么改**（3 行）：把这一支改成「只有 `[ipv6]:port` 这种**没有凭据**的写法才原样放行」，其余一律 `***`：

```go
if strings.HasPrefix(s, "[") {
    // 只放行「[ipv6]:port」—— 后半截没有凭据。
    // 厂商也导出「[ipv6]:port:user:pass」这种四段式 ⇒ 原样返回会**漏口令**。
    if i := strings.Index(s, "]:"); i > 0 {
        rest := s[i+2:]
        if isPortDigits(rest) {
            return s
        }
    }
    return "***"
}
```

并补一条用例进 `internal/util/redact_test.go` 的 `TestRedactProxy_NeverEchoesPassword`（`raw: "[::1]:8080:bob:" + secret`，断言输出不含 `secret`）。**这是卡片「每一条都有测试钉住」的精神所要求的**，也是我唯一要求补的用例。

### Minor (Nice to Have)

**2. `internal/imgapi/assets.go:196-203`（`transportErrText`）—— transport 文本这条链路只过了「URL 规则 + `=` 键值对兜底」，包里的 cookie / Bearer / JWT / 邮箱规则一条都没跑**

- `redactSecrets` 的调用点只有三处（`internal/imgapi/errors.go:121,229,238`），**没有一处是 transport 文本**。所以：裸 `sig=`/`token=` 会被新规则挡住（卡片要求 ✅），但 `token: SECRET`（冒号形态）、JSON 形态 `{"token":"SECRET"}`、`Authorization: Bearer SECRET`、以及**邮箱**在 transport 错误文本里都原样留着 —— 全局硬约束写的是「邮箱一律不进错误文本」。
- 这**不算违反卡片**（M36 只钉了「按键名的 `=` 键值对」，且明确说「只抹键值对，不动其余文本」），所以我只报成 Minor；但既然本卡的主题就是「凭据面收口」，把这一层留白更可惜。
- 便宜的补法：在 `transportErrText` 末尾再过一遍 `redactSecrets(text)`（幂等：`sig=***` 这类已经是 `***` 的不会被二次破坏），代价是再多丢一点诊断信息 —— 与卡片方向一致。

**3. `internal/imgapi/assets.go:230` —— `secretKVRe` 的值字符集 `[^\s"'&;]+` 会在 `&` / `;` 处截断 ⇒ 含这两个字符的凭据只被抹掉前半截**

- 例：`sig=ab&cd` ⇒ 输出 `sig=***&cd`，后半截留在错误文本里。（同一族的既有形状：`internal/imgapi/errors.go:363` 的 `labelledSecretRe` 值字符集同样不含 `&`/`;`。）
- 概率低（sig 是十六进制/base64url），但方向上是「漏抹」。要么把值字符集放宽（要小心别把 `;` 分隔的诊断一起吞掉），要么在 `secretKVRe` 的注释里写明这条已知边界（像 `internal/imgapi/assets.go:151-161` 那样把取舍写下来）。

**4. `internal/imgapi/errors.go:340-353` —— 注释说「任一段以关键词结尾就算命中」，但形状其实是「关键词必须结束一个段」**

- 新形状 `(?:[a-z0-9_\-]*)(关键词)(?:[_\-][a-z0-9_\-]*)?` 要求关键词后面（如果还有东西）必须以 `_`/`-` 开头 ⇒ 粘连后缀形态 `signaturevalue=abc` **认不出**（旧形状也认不出，卡片的「切词」口径同样认不出，所以**不是偏离卡片**），但注释的措辞会让人以为「关键词在段中间也算」。
- 建议：要么把注释改成「关键词必须结束一段（段内可以粘连前缀，如 `mysig`）」，要么把粘连后缀也纳入（会进一步放大误抹面 —— 那是卡片级的取舍，得协调方拍）。

**5. `docs/orchestration/reports/X-6-report.md` §六.1 / §六.2 —— 误抹清单不准确，会误导 triage**

- 我按新形状逐条推过（Go regexp 是 leftmost-first 语义）：**会**被抹的有 `valid=1` / `void=1` / `sid=abc` / `monkey=1`（关键词在**整段末尾**）以及任何 `…_id` / `…_key` 形态（`client_id=` / `xapi_key=`）；**不会**被抹的有 `provided=x`（末尾是 `ed`）、`tokenizer=1`（`token` 后面不是分隔符）、`secretary=x`、`keyboard=y`。
- 报告 §六.1 把 `provided=x` 列进误抹清单、§六.2 把 `tokenizer/secretary/keyboard` 列进去 —— 这四条其实没被抹。取舍方向本身没问题（卡片明说「不许为了少误抹而收窄」），但清单不准确会让协调方误判影响面，建议按上面的清单订正。

**6. `internal/proxy/sticky.go:153` —— `known` 映射与 `sticky.go:117-121` 的 `Replacer` 键集重复**

- 两处各写一份占位符名（`{account}` / `{platform}` / `{email}`）。将来给 `Replacer` 加一个 `{foo}` 而忘了改 `known` ⇒ `{foo}` 会被误报成「未识别的占位符」（不是泄漏，是误报）。建议从同一份切片生成 `Replacer` 与 `known`。

**7. 对外可见的两处行为变化（实现者自陈的两条）—— 我的影响面判断**

- **`internal/proxy.Redact` 认不出来时返回 `***`（原 `<invalid proxy url>`）**：影响面 = 调用方只有 CLI 打印与错误文本（`cmd/regtest/image.go:238`、`cmd/regtest/main.go:600,892`、`cmd/regtest/proxy.go:300`、`internal/proxy/probe.go:90,109`、`internal/proxy/proxy.go:57`、`internal/auth/auth.go:162`）。我全仓 grep 过 `<invalid proxy url>`：**只有 `internal/proxy/normalize.go:195` 的注释提到它**，没有任何代码断言它 ⇒ **影响可接受**（少一条「地址不合法」的线索，但按卡片方向「宁可少说」是对的）。
  顺带记一笔：`internal/auth/auth.go:162` 的 `got` 仍是**未脱敏**的原文（`want` 走了 `proxy.Redact`）—— 那是 M404/M405，归 X-10，本卡不该碰。
- **`safeErr` 现在满足 `net.Error`（`internal/imgapi/assets.go:154-161`）**：影响面 = `errors.As(err, &netErr)` 现在**先命中外层 `safeErr`**（原来命中内层 `*url.Error`）。我核了两点：① 全仓 grep `net.Error` **只有 `internal/imgapi/assets.go:151` 的一句注释**，没有任何代码依赖它 ⇒ 今天影响为零；② `Timeout()/Temporary()` 的**答案完全一致**（`safeErr` 委托给同一个内层错误，`url.Error.Timeout()` 也是看 `Err`）⇒ 语义没变，变的只是类型名。**判定：可接受**，但值得在 X-10 的交接说明里提一句（`errors.As` 拿到的类型会变）。

**8. 账本 M23 被标成 `fixed`，但它的一半（「按错误码归一化 + 只留可判定的信号」）还开着**（`docs/orchestration/deferred-minors.md` 的 M23 节）

- 状态行里确实写了「仍等 P2-7 的真实抓包样本」，但状态字段是 `fixed` ⇒ 将来 grep `fixed` 会以为 M23 整条收完了。**这是卡片要求的写法**（卡片「交付物」节逐字要求九节改成 `fixed（commit …）`），按评分口径我把它记成一条发现（卡片要求的），供协调方决定要不要加一句「（剩余部分归 P2-7）」。

---

## Assessment

**Task quality:** Needs fixes

**Reasoning:** 九条要求全部落地、两条被钉死的边界（`httpError` 的脱敏时机、`redactSecrets` 的 scheme 先于带标签）都没被破坏，我独立复核的两处争议改动（cookie 规则前移、`secretLabelPattern` 改段尾匹配）**方向和实现都正确** —— cookie 前移是 M62 换形状后的必然配套（旧形状下 `sid` 匹配不到，新形状下会截断 cookie 的整串值，我按正则逐字推导确认了截断与残留），而且它保住了卡片钉死的「scheme 先于带标签」；段尾匹配的误抹面是卡片自己要付的代价（要求同时解决粘连型 `mysig`），实现者的取舍方向与卡片一致。唯一挡住「可以信任」的是 `internal/util/redact.go:76-78` 那一支把带凭据的 IPv6 方括号行**整串回显**（今天不可达，但这是本卡新引入的、且与该 helper 自己的承诺相反的路径），改法 3 行 + 一条用例；其余 7 条 Minor 都不影响可信度，其中报告 §六 的误抹清单不准确建议顺手订正（协调方要拿它 triage）。
