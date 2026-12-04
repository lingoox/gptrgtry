# X-6 · 修复轮 1/5 范围复评（scoped re-review）

- **卡片**：`docs/orchestration/tasks/X-6.md`「## 修复轮 1/5 简报正文（逐字 —— 2026-12-04)」
- **上一轮评审**：`docs/orchestration/reports/X-6-review.md`（Needs fixes：0 Critical / 1 Important / 7 Minor）
- **本轮修复报告**：`docs/orchestration/reports/X-6-fix1-report.md`
- **复评对象**：`6ce11e2`（代码）/ `199aa00`（报告），基线 `d4035f7`，当前头 `199aa00`
- **diff 包**：`.superpowers/sdd/2026-12-04-p5-3-cross-node-account-pool/review-x6-fix1.diff`（只含 X-6 本轮动的 5 个文件）
- **复评者**：范围复评（只读；除本文件外未动工作区、索引、HEAD、分支）
- **结论**：**修复轮 1/5 通过**（F1 / F2 / F3 全部 ADDRESSED；本轮 diff 未引入 Critical / Important）

---

### 发现裁决

#### F1（Important）· `internal/util/redact.go` 的 IPv6 方括号分支整串回显 ⇒ **ADDRESSED**

- **改后形状**：`internal/util/redact.go:81-89`

      if strings.HasPrefix(s, "[") {
          if i := strings.Index(s, "]:"); i > 0 {
              if isPortDigits(s[i+2:]) {
                  return s
              }
          }
          // 后半截还有东西(多半是凭据)⇒ 可能藏着口令,不说。
          return "***"
      }

  判据就是「`]:` 后面是不是只剩端口」，用的是同文件里现成的 `isPortDigits`（`redact.go:121-131`），**没有**改成「切四段式」——符合简报「照抄这个形状」的要求。

- **硬判据 1 逐条核**：
  - 带凭据的方括号写法：输入 `[2001:db8::1]:8080:bob:<口令>` ⇒ `strings.Index(s, "]:")` 命中后，`s[i+2:]` = `8080:bob:<口令>` **不是**纯数字 ⇒ 落到 `redact.go:88` 的 `return "***"` ⇒ **输出里不可能出现口令的真实值**。
  - 没有凭据的 `[ipv6]:port`：`[::1]:8080` ⇒ `s[i+2:]` = `8080` 是纯数字 ⇒ `redact.go:84` **原样放行** ⇒ 诊断信息（host:port）不丢。
  - 旧的那一支（`redact.go:76-78` 的 `return s`）**已不存在** ⇒ 「整串回显」这个缺陷**不再存在**（不是「试过了」，是代码路径没了）。
- **用例**：`internal/util/redact_test.go:91-106`（`TestRedactProxy_IPv6FourPartNeverEchoesPassword`，三条输入，含只有用户名没有口令的 `[::1]:8080:bob`）；`redact_test.go:109-115`（`TestRedactProxy_IPv6WithoutCredentialsIsKept`，断言**原样放行**）。
  - ⚠️ 断言查的是**口令的真实值不出现**（`redact_test.go:102-104`），**没有**断言「`***` 出现没出现」—— 符合全局硬约束。
  - 上一轮已有的用例 `{name: "IPv6 无凭据", raw: "[::1]:8080", sameAsInput: true}`（`redact_test.go:33`）仍然通过 ⇒ 放行行为没被回退。
- **可达性复核（只读）**：`internal/proxy/normalize.go:111-122` + `:81-87` —— 四段式方括号写法在 `expandBare` 里既不匹配四段式（`parts[1]` 为空、非数字）也不含 `@` ⇒ 落到 `normalize.go:141-142` 的 `Host = 原串` ⇒ `u.Port()` 解析不出端口 ⇒ `normalize.go:82-84` 报错「地址里没有端口」⇒ **今天确实不可达**（与协调方的独立复核一致）。而 `[::1]:8080` 被 `Normalize` **接受** ⇒ `RedactProxy` 的放行形态与 `Normalize` 支持的形态一致 ⇒ 没有把「不可达」误当成「合法」。
- **本轮 diff 未碰 `redact.go` 的其余部分**（只动了这一支 + 其上方注释）⇒ 符合「本轮不许改」的清单。

#### F2（协调方追加）· transport 错误文本一条都没过 `redactSecrets` ⇒ **ADDRESSED**

- **改后形状**：`internal/imgapi/assets.go:210-217`

      // 最后再过一遍 redactSecrets:cookie / Bearer / JWT / 邮箱 / `token: xxx`
      // …
      text = redactSecrets(text)
      return strings.TrimSpace(text)

  位置正确：**末尾**、`TrimSpace` 之前 ⇒ 所有 transport 文本出口（`assets.go:63,71,109,115`、`imgapi.go:256,261`、`conversation.go:213`）都吃到。

- **`redactSecrets` 本体一个字没动**：`internal/imgapi/errors.go:398-406`（`bearer → cookie → labelled → jwt → email` 的顺序与形状保持原样）。证据：`git diff d4035f7..6ce11e2 -- internal/imgapi/errors.go` 里**没有任何非注释的增删行**（见「本轮 diff 里新引入的问题」一节下面的复核记录）⇒ 满足「不许改 `redactSecrets` 本体」。

- **硬判据 2 逐条核**（对 `internal/imgapi/errors.go` 的各条规则逐条推演）：

  | 形态 | 被哪条规则挡 | 结果 |
  |---|---|---|
  | `token: SECRET`（冒号形态） | `labelledSecretRe`（`errors.go:367`，标签后允许 `:` 分隔，`errors.go:402` 调用） | `token=***` ✔ |
  | JSON 形态 `{"token":"SECRET"}` | 同上（标签与分隔符之间容忍一个可选引号，`errors.go:361-363`） | `"token=***` ✔ |
  | `Authorization: Bearer SECRET` | `bearerSecretRe` **先**跑（`errors.go:399`） | `Authorization: Bearer ***` → 再被 `labelledSecretRe` 收成 `Authorization=*** ***`，**真 token 不剩一个字符** ✔ |
  | `Cookie: sid=abc; other=def` | `cookieSecretRe`（`errors.go:401`，抹整串） | `Cookie=***` ✔ |
  | JWT | `jwtRe`（`errors.go:403`） | `***` ✔ |
  | 邮箱 | `emailRe`（`errors.go:404`） | `***` ✔ |

- **诊断信息必须留着**：`upstream said` / `dial tcp` / `expired` 这些都不匹配任何一条规则（标签表里没有它们，且要 `:`/`=` 紧跟才命中）⇒ 现有 M36 用例的 `keep` 断言（`credentials_test.go:108,113,122-124`）与 M35 的 `dial tcp` 断言（`credentials_test.go:156`）仍然成立 ⇒ **不是**把整条抹成 `***`。

- **幂等**：值字符集是 `[A-Za-z0-9._\-+/=~]+`（**不含 `*`**）⇒ 已经是 `sig=***` / `authorization=***` 的文本第二次跑**匹配不上** ⇒ 不会被二次破坏；JWT / 邮箱被抹成 `***` 后同理不再命中 ⇒ 幂等成立（协调方已用真实代码探针复核过 8 组输入）。

- **用例**：`internal/imgapi/credentials_test.go:62-80`（`TestTransportErrText_GoesThroughRedactSecrets`）—— 一条 transport 文本里**同时**含 JSON 形态的 token 与邮箱 ⇒ 断言**两者都不出现**（`credentials_test.go:70-75`）⇒ 又断言 `upstream said` 必须留着（`:77-79`）。⚠️ 断言的是**真实值不出现**，不是「`***` 出现没出现」。

- **我自己的核验**：`go test ./internal/util/... ./internal/imgapi/... -count=1` ⇒ `ok gptrgtry/internal/util 0.803s` / `ok gptrgtry/internal/imgapi 0.518s`（只跑这两个被改动的包，不重跑全仓）。

#### F3（协调方追加）· `secretLabelPattern` 上方注释与实际形状不符 ⇒ **ADDRESSED**

- **改后注释**：`internal/imgapi/errors.go:332`（「⚠️ 形状为什么是「**关键词必须结束一段**」…」）、`errors.go:340-342`（「**关键词必须结束一段**(段内可以粘连前缀,如 `mysig`)才算命中」）、`errors.go:344-345`（新增：明确写出「结束一段」是**硬要求**，`signaturevalue=abc` 认不出来，是本形状的**已知边界**）。
  - 措辞与实际形状一致：`(?:[a-z0-9_\-]*)(关键词)(?:[_\-][a-z0-9_\-]*)?` ⇒ 关键词后面若还有字，必须以 `_`/`-` 开头 ⇒ **段内粘连后缀确实认不出来** ⇒ 新注释没有夸大覆盖面（还多写了一句把边界钉死，比简报要求的还准一点）。
- **正则一个字没动**：`internal/imgapi/errors.go:357` 的 `const secretLabelPattern = …` 与基线逐字相同。
  - 复核方式：`git diff d4035f7..6ce11e2 -- internal/imgapi/errors.go` 过滤掉注释行后**输出为空** ⇒ 本轮对 `errors.go` 的改动**只有注释**；diff 包里该文件的两处 hunk 也只显示注释行增删，`const` 行是上下文行。

---

### 本轮 diff 里新引入的问题

**Critical：无。Important：无。**

- **Minor 1** · `internal/imgapi/assets.go:217` —— F2 把 M46 那条「**宁可多抹一点散文**」的取舍**扩到了 transport 路径**：`secretLabelPattern` 的关键词表含 `id` / `key` / `sig` 等（`errors.go:357`），而这类关键词是**段尾**匹配 ⇒ transport 文本里的 `invalid: …`（`invalid` 段尾是 `id`）、`id=…`、`key=…` 会被改写成 `invalid=***` / `id=***`。方向与卡片一致（「宁可丢诊断信息，也不能漏凭据」），且这些形态本来就是 M46 已经接受的误抹面（`errors.go:354-356` 有写），**不是新缺陷**；但 transport 文本是排查第一现场 ⇒ 建议在账本 M46 条目里补一句「transport 路径也在射程内」，将来调 `secretLabelPattern` 时一并考虑。
- **Minor 2** · `internal/util/redact.go:23-28` —— 函数头注释「# 认的写法」仍然只列四种写法，**没有写 IPv6 方括号这一支**（`[ipv6]:port` 会原样放行、`[ipv6]:port:user:pass` 会变 `***`）。本轮简报明确「`internal/util/redact.go` 的**其余**部分（……注释……）不许动」⇒ **不是实现者的过失**，属于卡片约束与文档完整度之间的取舍；但 X-10 会复用这个 helper，建议在 X-10 的交接说明里写清这一支的行为。
- **非问题（记一笔，免得下一轮重复查）**：工作区里 `internal/imgapi/errors.go` 是 **CRLF**（`core.autocrlf=true` 的检出产物）⇒ `gofmt -l` 会报它；但 **HEAD 的 blob 是 LF 且 `gofmt -l` 干净**（5 个文件逐一验过），`git status` 也干净 ⇒ **提交内容没有格式问题**，不必修。

#### 改动边界复核（只读）

- `git show --name-only 6ce11e2` ⇒ **恰好 5 个文件**：`internal/imgapi/assets.go`、`internal/imgapi/credentials_test.go`、`internal/imgapi/errors.go`、`internal/util/redact.go`、`internal/util/redact_test.go` ⇒ 全在允许清单内。
- `git show --name-only 199aa00` ⇒ 只有 `docs/orchestration/reports/X-6-fix1-report.md`。
- 账本（`docs/orchestration/deferred-minors.md`）与卡片（`docs/orchestration/tasks/X-6.md`）在 `d4035f7..199aa00` 区间内**都没有被改**（`git diff --name-only d4035f7..199aa00 -- docs/` 只列出两个报告文件）⇒ 符合「账本状态行 / 卡片状态不许动」。
- `internal/proxy/**`、`internal/imgapi/retry.go`、`internal/imgapi/retry_test.go`、`internal/imgapi/imgapi.go` 本轮**零改动**。
- `cmd/gateway/**` 与 `internal/cliconf/**` 的改动属于 P5-3 在途的另一张卡 ⇒ **不在本轮复评范围**，未计入本卡结论。

#### 变异自证的可核对性（按硬判据 5 核，不重跑）

| 变异 | 报告里的锚点 | 与实现形状对不对得上 | 失败输出行的形态能否在本轮形状下复现 | 行号是否对得上当前文件 |
|---|---|---|---|---|
| 1（退回 F1） | `internal/util/redact.go` 的方括号分支 | ✔ 退回成 `return s` ⇒ `[::1]:8080:bob:placeholder-pass` 原样出去 ⇒ 含口令 | ✔ `redact_test.go:103` 的 `%q 的输出泄漏了口令:%q` 打出来正是 `输出泄漏了口令:"[::1]:8080:bob:placeholder-pass"` | ✔ 当前 `internal/util/redact_test.go:103` 就是那行 `t.Errorf` |
| 2（去掉 F2 的 `redactSecrets`） | `internal/imgapi/assets.go` 的 `text = redactSecrets(text)` | ✔ 去掉后 `secretKVRe` 因文本里没有 `=` 一条都匹配不上（`{"token":"…"}` 与邮箱原样留着）⇒ 输出正是报告贴的那一整行 | ✔ `credentials_test.go:71 / :74` 的 `%q:%s` 打出来正是报告贴的那一行 | ✔ 当前 `internal/imgapi/credentials_test.go:71` 与 `:74` 就是那两行 `t.Errorf` |

⇒ 报告 §四 的两条变异**锚点唯一、失败输出与本轮 diff 推出的实现形状自洽、行号与当前文件逐字对齐**；我**没有重跑**变异（协调方已独立复做）。

---

### 范围外的观察

（完全在本轮 diff 之外的问题，**不阻塞本卡**）

1. `internal/util/redact.go:102-111`（**未改动的 `@` 写法分支**）：`bob:pass@[::1]:8080` ⇒ 输出 `bob:xxxxx@::1]:8080` —— 方括号丢了，输出不是合法地址。**口令没漏**（换成了 `xxxxx`），且这是本轮之前就有的行为（改动前后一致）⇒ 只是输出形态失真，留给 X-10/后续卡。
2. `internal/imgapi/assets.go:238`（`secretKVRe`）的值字符集 `[^\s"'&;]+` 在 `&` / `;` 处截断 ⇒ 含这两个字符的凭据只被抹掉前半截 —— 上一轮 Minor 3（账本 M702），本轮按简报**不在范围**。
3. `internal/proxy/sticky.go:153` 的 `known` 与 `Replacer` 键集重复 —— 上一轮 Minor 6（账本 M703），本轮未修。
4. 上一轮 Minor 8：账本 M23 被标成 `fixed`，但「按错误码归一化 + 只留可判定的信号」那半截还挂在 P2-7 ⇒ 归协调方记账。
5. `internal/auth/auth.go:162` 的 `got` 仍是未脱敏原文 —— 按卡片分工归 **X-10**，本卡不许碰。
6. `internal/imgapi/errors.go` 的注释块已经指出 `signaturevalue=abc` 这类段内粘连后缀**认不出来**（本轮 F3 把它写成了显式的「已知边界」）—— 若将来要覆盖它，属于形状级改动，得协调方拍板（会进一步放大误抹面）。

---

### 结论

**修复轮 1/5 通过。**

- **F1 ADDRESSED**（`internal/util/redact.go:81-89` + `internal/util/redact_test.go:91-115`）：带凭据的方括号写法一律 `***`（口令真实值不可能出现在输出里），没有凭据的 `[ipv6]:port` 仍然原样放行；「整串回显」那一支已被删除。
- **F2 ADDRESSED**（`internal/imgapi/assets.go:210-217` + `internal/imgapi/credentials_test.go:62-80`）：transport 错误文本在末尾再过一遍 `redactSecrets` ⇒ cookie / Bearer / JWT / 邮箱 / `token: xxx` 全被抹；`redactSecrets` 本体（`errors.go:398-406`）与诊断信息都没被牺牲；幂等成立。
- **F3 ADDRESSED**（`internal/imgapi/errors.go:332,340-345`）：**只改了注释**，`secretLabelPattern`（`errors.go:357`）一字未动。
- 本轮 diff **未引入 Critical / Important**；只有 2 条 Minor（都是取舍/文档层面，非缺陷）与 1 条非问题记录（工作区 CRLF 检出产物，提交内容干净）。
- 改动边界守住：本轮提交恰好 5 个文件，账本与卡片状态未被改动，P5-3 在途文件未被触碰。
- **未修发现清单：无。**
