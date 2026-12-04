# X-12 报告 · 凭据面收尾（M347 失败明细 Reason + M564 导入路径 + M729 imgapi 注释）

- **卡片**：[X-12](../tasks/X-12.md)
- **BASE commit**：`a371661`
- **实现提交**：`57e3a8e` —— `feat(cred): 凭据面收尾 —— 失败明细脱敏 + 导入路径不进错误文本 + imgapi 注释指向 util`
- **报告提交**：本文件（单独一个提交）
- **状态**：DONE_WITH_CONCERNS（三处口子都收掉了；有 **4 条顾虑**是卡片没写到的，见 §七）

---

## 一、一句话

三处「本该只是给人看的诊断文本里混进了凭据或路径」的口子都收掉了：
失败明细的 `Reason` 写入前一律过 `util.RedactText`（**新增**的、懂 URL 形状的那一档），
`pool.Store` 的接口注释把「错误文本不得含凭据」写死，
导入文件打不开时错误文本里只剩**底层原因**（路径不进来，但 `errors.Is(err, fs.ErrNotExist)` 仍成立），
`internal/imgapi` 的注释明确指向 `internal/util`（转发与调用点**一个没动**）。

---

## 二、逐项：改了什么文件哪些行

### 2.1 项 1 · M347 · 失败明细的 `Reason`

| 文件 | 行 | 改了什么 |
|---|---|---|
| `internal/util/text.go` | **新建**，1–57 | 新增导出函数 `RedactText(text string) string`：**URL 形状**的片段走 `RedactProxy`（DSN / 代理 URL 的口令被抹），剩下的走 `RedactSecrets`（凭据词）。空串返回空串。 |
| `internal/util/proxyerr.go` | 160–163（注释）、179–180（代码） | `proxyErrText` 的**第 2、3 步改为复用 `RedactText`** ⇒ 自由文本脱敏全仓**只有一份**（不再另抄正则）。第 1 步（原始地址逐字替换）**不动** —— 那是代理错误独有的。 |
| `internal/pool/expiry.go` | 5–11（import）、55–61（`ExpiryFailure.Reason` 注释）、176–177（写入点） | `Reason` 写入前一律过 `util.RedactText(err.Error())`；`Reason` 的注释从「本扫描器**不做脱敏**」改成与新行为一致（写入前抹一道）。 |
| `internal/pool/refresh.go` | 5–11（import）、93–99（`RefreshFailure.Reason` 注释）、230–231（写入点）、469–484（`releaseFailureReason`） | 同上：续期工作者的失败明细写入前过 `util.RedactText`；`releaseFailureReason` 的**底层错误文本**也过一遍（它被 expiry 与 refresh 共用）。`err == nil` 时保留旧的 `<nil>` 文本。 |
| `internal/pool/store.go` | 182–195（`Store` 接口注释） | **写死**约束：「返回的错误文本不得含凭据（邮箱 / access_token / refresh_token / cookie / 代理口令 / **DSN 里的口令**）」；并写明账号 **id 允许**出现、扫描器的脱敏是**第二道防线**。 |

> ⚠️ **脱敏逻辑只有一份**：`internal/pool` 里**没有**第二份实现，只是调用 `util.RedactText`。
> `internal/util` 仍是 **stdlib-only 叶子包**（`text.go` 不 import 任何 `internal/*`）；`internal/pool` 本来就 import `internal/util`（`internal/pool/import.go`）⇒ **不成环**。

### 2.2 项 2 · M564 · 导入文件路径不进错误文本

| 文件 | 行 | 改了什么 |
|---|---|---|
| `cmd/gateway/import.go` | 12（import `io/fs`）、43–48（调用点）、61–94（`openFileReason`）、97–110（`pathFreeError`） | `fmt.Errorf("打开导入文件: %w", err)` ⇒ `fmt.Errorf("打开导入文件: %w", openFileReason(err, cmd.opts.importFile))`。`openFileReason` 取 `*fs.PathError` 的**底层原因**（`syscall.ENOENT` 之类）重包 ⇒ 文本变成「打开导入文件: The system cannot find the file specified.」（Windows）/「打开导入文件: no such file or directory」（Linux）——**路径一个字都不在里面**。 |

- **底层原因要留住**：`errors.Is(err, fs.ErrNotExist)` **仍成立**（`syscall.Errno.Is` 把 `ENOENT` 映射到 `fs.ErrNotExist`）⇒ 错误分类没丢。
- **兜住 `Unwrap` 可能返回 nil**：错误不是 `*fs.PathError` 时走兜底分支 —— 把路径从文本里抹掉（`strings.ReplaceAll`）并用 `pathFreeError` 重包，**`Unwrap` 仍交回原错误** ⇒ 错误分类也不丢，且**不会**拼出 `%!w(<nil>)`。
- **只保留文件名不算合格**：文件名本身可能就是邮箱 ⇒ 连文件名也没留。

### 2.3 项 3 · M729 · `internal/imgapi` 注释指向 `internal/util`

| 文件 | 行 | 改了什么 |
|---|---|---|
| `internal/imgapi/imgapi.go` | 25–34（包级注释） | 包级注释补一段：**脱敏的实现在 `internal/util`，不在本包** —— 凭据词脱敏 = `util.RedactSecrets`、代理/DSN 形状脱敏 = `util.RedactProxy`、自由文本那一档 = `util.RedactText`；并写明本包的 `redactSecrets` **只是薄转发**。 |
| `internal/imgapi/errors.go` | 303–317（转发处注释） | 转发处的注释写清「实现**在 `internal/util.RedactSecrets`**，这里只是转发」，并补一句「自由文本那一档是 `util.RedactText`（多一步 URL 形状）」。 |

> ⚠️ **转发没删、调用点没改** —— `redactSecrets` 函数体一字未动（`return util.RedactSecrets(text)`），
> 本包的调用点（`httpError` / `classifyText` 那两条链路）**一个都没动**。

---

## 三、新增用例：每条断言的是什么

### 3.1 `internal/util/text_test.go`（新建，5 个用例 / 12 个子用例）

| 用例 | 断言方向 | 具体断言 |
|---|---|---|
| `TestRedactText_NeverEchoesCredential`（8 个子用例） | **真实值不出现** | 每个 case 给一个**确实在输入里**的真值（邮箱 / DSN 口令 / 代理口令 / token / Bearer / cookie / JWT），断言输出里 `strings.Contains(got, tc.leak)` 为**假**。⚠️ 不断言「`***` 出现没出现」。 |
| `TestRedactText_KeepsDiagnosis`（4 个子用例） | **该保留的还在** | DSN 的 host（`127.0.0.1`）、代理的端口（`18081`）、非凭据散文（「读账号失败(注入)」）、步骤名（「打开导入文件」）都**必须还在**。 |
| `TestRedactText_EmptyString` | 该保留的还在 | 空串 → 空串（不是掩码）。 |
| `TestRedactText_NonCredentialTextUnchanged` | 该保留的还在 | 没有凭据的文本**一字不改**（脱敏不许越权，免得既有文案漂）。 |
| `TestRedactText_SameAsProxyErrText` | 口径一致 | `RedactText(text)` 与 `proxyErrText(nil, err)`（第 2、3 步）**逐字相同** ⇒ 「同一份实现」不是空话。 |

### 3.2 `internal/pool/failure_text_test.go`（新建，2 个用例）

| 用例 | 断言方向 | 具体断言 |
|---|---|---|
| `TestExpiryFailureReasonHasNoCredentials`（2 个子用例） | **真实值不出现** + **该保留的还在** | 假存储层 `credFailingStore` 让 `GetAccount` 返回带凭据的错误 ⇒ ① 子用例：邮箱 `leaky@example.invalid` **不在** `Reason` 里；② 子用例：DSN 口令 `placeholder-pass` **不在** `Reason` 里。同时断言「读账号失败」/「127.0.0.1」**还在**、`Failures[0].ID` **等于**那个账号 id。 |
| `TestRefreshFailureReasonHasNoCredentials` | **真实值不出现** + **该保留的还在** | 续期器返回带邮箱的错误 **且** 归还租约失败（错误里带 DSN 口令）⇒ 断言 `Reason` 里**既没有** `leaky@example.invalid` **也没有** `placeholder-pass`；而「续期失败」「归还维护租约失败」**还在**、`Failures[0].ID` **等于**那个账号 id。 |

### 3.3 `cmd/gateway/import_test.go`（在既有文件里加 1 个用例）

| 用例 | 断言方向 | 具体断言 |
|---|---|---|
| `TestImportMissingFileErrorHasNoPath` | **真实值不出现** + **该保留的还在** | 导入一个**不存在**、且**用邮箱命名**的路径（`.../leaky@example.invalid.jsonl`）⇒ ① 完整路径**不在**错误文本里；② 路径里的 `leaky@example.invalid` **不在**错误文本里；③ 前缀「打开导入文件」**还在**；④ `errors.Is(err, fs.ErrNotExist)` **成立**（错误分类不许丢）。 |

> ⚠️ 三条**新增用例**与卡片「验收」一节一一对应：
> ① 邮箱 case = `TestExpiryFailureReasonHasNoCredentials/存储层的错误里有邮箱`；
> ② DSN 口令 case = `TestExpiryFailureReasonHasNoCredentials/存储层的错误里有_DSN_口令`；
> ③ 导入路径 case = `TestImportMissingFileErrorHasNoPath`。

---

## 四、变异自证（3 条 ≥ 要求的 2 条）

**做法**：仓库**外**的干净拷贝（`git archive HEAD | tar -x -C D:/lingoox_workspace/_x12mut/repo`）。
本机 `core.autocrlf=true` ⇒ 归档里是 **CRLF** ⇒ 多行锚点按 CRLF 写（脚本按文件实际换行自动换算）。
**还原不用 `git checkout --` / `git restore`** —— 用**备份副本逐字节拷回**，再 **sha1 校验**。

### 变异 1 · 去掉 `RedactText` 的「URL 形状」那一步

- **文件**：`internal/util/text.go`
- **锚点**：`\ttext = urlInTextRe.ReplaceAllStringFunc(text, RedactProxy)\n` → **命中数 = 1**
- **编译**：过（`urlInTextRe` 变成未使用的包级变量，Go 允许）
- **红**：`TEST_EXIT=1`
  - `TestRedactText_NeverEchoesCredential/DSN_里的口令` **FAIL**
    （真实值 `placeholder-pass` 留在输出里）
  - `TestRedactText_NeverEchoesCredential/代理_URL_里的口令` **FAIL**
  - `TestExpiryFailureReasonHasNoCredentials/存储层的错误里有_DSN_口令` **FAIL**
    （`失败明细里出现了真实值 "placeholder-pass"`）
- **还原**：`sha_before=f798b819560692f9eac70011e31a8dcb4b88d154` ⇒
  `sha_after=f798b819560692f9eac70011e31a8dcb4b88d154`，**RESTORE_OK=True**
- **还原后全量**：`go build ./... && go vet ./... && go test ./... -count=1` **全绿**

### 变异 2 · 去掉 `RedactText` 的「凭据词」那一步

- **文件**：`internal/util/text.go`
- **锚点**：`\treturn RedactSecrets(text)\n` → **命中数 = 1**
- **编译**：过
- **红**：`TEST_EXIT=1`
  - `TestRedactText_NeverEchoesCredential/邮箱` `/带标签的凭据` `/认证_scheme` `/cookie` `/JWT` **FAIL**
  - `TestExpiryFailureReasonHasNoCredentials/存储层的错误里有邮箱` **FAIL**
    （`失败明细里出现了真实值 "leaky@example.invalid"`）
  - `TestRefreshFailureReasonHasNoCredentials` **FAIL**
- **还原**：`sha_before=f798b819560692f9eac70011e31a8dcb4b88d154` ⇒
  `sha_after=f798b819560692f9eac70011e31a8dcb4b88d154`，**RESTORE_OK=True**
- **还原后全量**：**全绿**

### 变异 3 · 让导入路径回到错误文本里

- **文件**：`cmd/gateway/import.go`
- **锚点**：`\t\treturn pe.Err\n` → **命中数 = 1**
- **编译**：过（`io/fs` 仍被 `errors.As(err, &pe)` 用着）
- **红**：`TEST_EXIT=1`
  - `TestImportMissingFileErrorHasNoPath` **FAIL**
    （错误文本 = `打开导入文件: open C:\...\leaky@example.invalid.jsonl: The system cannot find the file specified.`）
- **还原**：`sha_before=18f432817e357cbbf03686375c81484916ea6225` ⇒
  `sha_after=18f432817e357cbbf03686375c81484916ea6225`，**RESTORE_OK=True**
- **还原后全量**：**全绿**

> ⚠️ 三条变异**都在仓库外**做；临时脚本 `mutate.py` 与拷贝目录 `D:/lingoox_workspace/_x12mut/`
> **用完即删、不提交**。

---

## 五、验收

```
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
go build ./... && go vet ./...     # 通过
go test ./... -count=1             # 全绿（32 个包通过，无 FAIL）
```

- **仓库外干净拷贝**（`git archive HEAD`）上同样 `go build ./... && go vet ./... && go test ./... -count=1` **全绿**。
- **测试全部离线**：新增用例不发起任何网络请求（假存储层 / 假续期器 / 临时目录里的本地文件）。
- **测试不继承 `OPENAI_*`**：每次跑测试前显式 unset（脚本里也显式剔除了这 4 个变量）。
- **测试值全是占位值**：`leaky@example.invalid` / `placeholder-pass` / `postgres://user:placeholder-pass@127.0.0.1:1/db` / `old-access-token` / `old-refresh-token`。
- **边界**：`internal/cliconf` **未碰**；`internal/util/redact.go` 的 `RedactProxy` / `HasProxyCredentials` /
  `RedactProxyCredentials` 与掩码标记 `xxxxx` **一字未改**；M730 **未顺手改**；P5-3 的 F13 那条线 **未碰**；
  卡片文件 `docs/orchestration/tasks/X-12.md` **未改**。

---

## 六、行为变化清单（**只有这几处**，其余不变）

1. **失败明细的 `Reason` 文本** 现在是脱敏后的（邮箱 / token / 代理口令 / DSN 口令被抹）。
   非凭据的部分原样留着；**账号 id 另在 `ID` 字段里** ⇒ 诊断信息不丢。
2. **`releaseFailureReason` 的措辞**：`%v` → `%s`（脱敏后的文本）。文案前缀「归还维护租约失败 id=%d: 」**逐字未改**。
3. **导入文件打不开时的错误文本**：从「打开导入文件: open <完整路径>: …」变成「打开导入文件: <底层原因>」。
   **只有** `errors.Is(err, fs.ErrNotExist)` 成立
   （`errors.As(err, &*fs.PathError)` 实测为 false —— 底层换成了 `syscall.ENOENT`）。
4. **`internal/imgapi` 的错误文本**：**一个字节都没变**（转发与调用点未动）。

---

## 七、顾虑清单（卡片没写到的）

1. **⚠️ 扫描器 `Sweep` 返回的**顶层**错误仍是存储层的原文** ——
   `internal/pool/expiry.go` 的 `ListExpired` / `ClaimForMaintenanceIDs` 出错时，`Sweep` **原样**把 `err` 返回给调用方
   （网关会把它打出来）。本卡**没有**脱敏它 —— 因为脱敏它就得重包错误 ⇒ 会破坏调用方对
   `errors.Is(err, pool.ErrLeaseLost)` 之类的判定 ⇒ 属于**行为变化**，超出本卡「收口不是重构」的边界。
   ⇒ 这一条现在**只靠 `pool.Store` 的新契约**兜着（§2.1 已把它写死）。
   **建议**：整枝评审时决定要不要给「扫描器顶层错误」也加一道（要么在网关侧脱敏，要么让 `Sweep` 返回一个
   `errors.Is` 仍成立的脱敏副本）。

2. **⚠️ 同一个失败在两条路径上的 `Reason` 形态不一致** ——
   `releaseClaims` 那条路径（`Reason` = `releaseFailureReason(...)` 本身）里 id 仍写作 `id=1`；
   `refreshOne` 那条路径（`Reason` = `util.RedactText(err.Error())`，整串过一遍）里
   `RedactSecrets` 的标签规则含 `id` ⇒ 变成 `id=***`。
   卡片 §一.7 已判定「id 被抹成 `id=***` 是可接受的」（`ExpiryFailure.ID` / `RefreshFailure.ID` 字段仍带 id），
   但**两条路径形态不同**这件事卡片没写。**没改**（改它要么动既有措辞、要么让 id 全丢）。

3. **⚠️ DSN 里的口令其实有「两层网」** ——
   变异 1 暴露出：`postgres://user:placeholder-pass@db.example.invalid/app` 这种**带域名**的 DSN，
   光靠**邮箱规则**也能蒙对（`placeholder-pass@db.example.invalid` 整体被当成邮箱抹掉）；
   **真正只有 URL 形状那一步能挡住的**是 `127.0.0.1:1` 这种**没有字母顶级域**的形态
   （邮箱规则的域部分要求 `[A-Za-z]{2,}` 结尾 ⇒ 匹配不上）。
   ⇒ 用例 ② 特意用了 `postgres://user:placeholder-pass@127.0.0.1:1/db`（卡片指定的形态），
   它才是这条防线**唯一**的牙。

4. **⚠️ `RedactText` 会把 URL 的 query / fragment 抹掉** ——
   这是 `RedactProxy` 的既有语义（代理地址不该有 query），复用它 ⇒ 自由文本里的普通 URL
   （如 `https://example.com/x?a=1`）的 query 也会被丢。**方向是对的**（宁可多抹），
   但如果将来有人把 `RedactText` 用在「需要保留 query 的诊断文本」上，会踩坑。
   **本卡不改**（改 `RedactProxy` 的语义会动 X-6 已归档的用例 + M721 的 cliconf 硬编码）。

5. **（次要）`runImport` 是**先开账号库、后开导入文件** ⇒ 导入文件不存在时，账号库已经被打开
   （SQLite 会建出库文件 / Postgres 会建一次连接）才报错。这是**既有行为**，本卡没动。
6. **（次要）`internal/pool/postgres` / `internal/pool/sqlite` 现有实现的错误文本**是否真的不含凭据，
   本卡**没有逐个核**（卡片的裁定是「写死契约 + 扫描器侧加一道最小脱敏」）。
   卡片把「DSN 片段之后的凭据泄漏」明确划给 P5-3 的 F13 ⇒ 本卡不碰。

---
---

# 修复轮 1/5（协调方简报：`.superpowers/sdd/x12-cred-surface/fix1-brief.md`）

- **本轮基线**：`8eaa817`（开工时的 HEAD）—— ⚠️ 干活期间 HEAD 被协调方推进到 `ffcc69d`
  （一个只改 `docs/orchestration/status.json` 与 `docs/orchestration/tasks/X-12.md` 的记账提交）
  ⇒ **我改的源文件一个都没被历史改写碰过**（`git diff 8eaa817..ffcc69d -- internal/ cmd/` 零命中）。
- **本轮实现提交**：`d15a844` —— `fix(cred): 补上额度巡检的失败明细脱敏,并把归还失败那条路的脱敏钉住(修复轮 1)`
- **状态**：DONE_WITH_CONCERNS（F1 / F2 都已修；顾虑见 §五）

## 一、F1（评审 I-2）· `internal/pool/quota.go` 的 `QuotaFailure.Reason` 仍原样存 `err.Error()`

### 1.1 改了什么

| 文件 | 行 | 改了什么 |
|---|---|---|
| `internal/pool/quota.go` | 4–10（import） | 加 `gptrgtry/internal/util`（`internal/pool` 本来就 import 它 ⇒ 不成环）。 |
| `internal/pool/quota.go` | 26–28（`QuotaProber` 注释） | 保留「实现方必须保证返回的 error 里不含 token / cookie / 邮箱」这条**第一道**契约，并补一句「调用方还会自己抹一道（`util.RedactText`）—— 但那是**第二道防线**」。 |
| `internal/pool/quota.go` | 41–50（`QuotaFailure.Reason` 注释） | **原文「⚠️ 本巡检器不做任何脱敏 —— 这里原样存 `err.Error()`」整段删掉**，改成与新行为一致：写入前一律过 `util.RedactText`；两道防线；抹的是凭据不是诊断信息。 |
| `internal/pool/quota.go` | 258–269（`failed`） | `Reason: err.Error()` ⇒ `Reason: util.RedactText(err.Error())`。 |

### 1.2 用例（断言的是什么）

`internal/pool/failure_text_test.go` 新增 `TestQuotaFailureReasonHasNoCredentials`（2 个子用例）：

| 子用例 | 失败来源 | 断言 |
|---|---|---|
| **上游探测失败** | 假 prober 返回带凭据的错误 | **真实值不出现**：`placeholder-pass` 与 `leaky@example.invalid` 都**不在** `Reason` 里；**该保留的还在**：「连库失败」在、`Failures[0].ID` 等于那个账号 id。 |
| **写库失败** | 假存储层（`credFailQuotaStore`，覆写 `SetQuota` + `WithTx`）在**落额度**时返回带凭据的错误 | 同上（两个真实值都不在；「连库失败」在；ID 相等）。 |

> ⚠️ **两个来源都测** —— 额度巡检的失败有两个来源（上游探测 / 写库），
> 两者都进同一份 `QuotaSweepReport.Failures` ⇒ 两者都要挡住。
> ⚠️ 假存储层必须**覆写 `WithTx`** —— 巡检器在事务里调的是**事务绑定的那份 Store**，
> 不覆写的话事务里拿到的还是真库 ⇒ 写库不会失败 ⇒ 凭据根本进不了报告。

## 二、F2（评审 I-3）· `releaseFailureReason` 那道脱敏没有用例有牙

### 2.1 选了 (b)，理由如下

**简报原文**：(a) 补一条直达用例 + 把外层那层冗余去掉；(b) 删掉内层那道脱敏，
改为**只在外层套一次**，并把用例钉在外层那条路上。

**我选 (b)**，并把「外层」明确为**「写进报告的那个写入点」**：

1. **「一道防线一处」** —— 同一段文本被抹两遍 ⇒ 两遍的口径迟早漂（简报担心的「抄写/冗余」）。
   报告里的每一段文本**必定**经过某一个写入点 ⇒ 只在写入点抹就够。
2. **不删 `refreshOne` 那条路已有的外层脱敏** —— 那道**不是冗余**：
   它护的是 `refreshOne` 返回的错误里**未经任何脱敏的上游错误原文**（`%w` 部分），
   删掉它就是简报 §1 明令禁止的「净脱敏」。
   ⇒ (a) 的后半句「把外层那层冗余去掉」我**没有执行**：按上面的分析它不是冗余；
   而 (a) 的前半句（补直达用例）我**照做了** —— 用例照样补在「只经过一道」的那条路上。
3. **不丢任何防线** —— 改完之后，`internal/pool` 里**每一段进报告的文本恰好被抹一次**：
   `releaseClaims` 那两处写入点补上 `util.RedactText`（它们**本来就没有**外层脱敏 ⇒ 是唯一的一道），
   `refreshOne` 那条路保留已有的写入点脱敏。

### 2.2 改了什么

| 文件 | 行 | 改了什么 |
|---|---|---|
| `internal/pool/refresh.go` | 471–490（`releaseFailureReason`） | **删掉内层那道 `util.RedactText`** ⇒ 退回「只拼字符串，不脱敏」（`%v` 形态回到本卡之前）。注释改成写死契约：「本函数只拼字符串，不脱敏；**调用点必须自己过 `util.RedactText`**」。 |
| `internal/pool/expiry.go` | 317–322（`releaseClaims` 写入点） | `Reason: releaseFailureReason(...)` ⇒ `Reason: util.RedactText(releaseFailureReason(...))` —— **这条路径没有外层脱敏 ⇒ 这里就是唯一的一道**。 |
| `internal/pool/refresh.go` | 462–467（`releaseClaims` 写入点） | 同上（续期侧的另一处写入点）。 |
| `internal/pool/refresh.go` | 239–243（`Deaths` 写入点） | `Reason: outcome.reason` ⇒ `Reason: util.RedactText(outcome.reason)` —— 判死理由**通常**是我们自己写的短标签，但口径统一：**报告里的每一段文本都过这一道**。既有用例（断言 `refresh_token_invalidated` 逐字不变）仍全绿 ⇒ 这道脱敏对短标签是**无损**的。 |

### 2.3 用例（断言的是什么）

`internal/pool/failure_text_test.go` 新增两条**直达**用例 ——
它们走的是 `releaseClaims`（ctx 在认领后被取消 ⇒ 扫描器/工作者走「归还没处理的那批 claim」那条路）：

| 用例 | 断言 |
|---|---|
| `TestExpiryReleaseFailureReasonHasNoCredentials` | **真实值不出现**：`placeholder-pass` 与 `leaky@example.invalid` 都**不在** `Reason` 里；**该保留的还在**：「归还维护租约失败」在、`Failures[0].ID` 等于那个账号 id。 |
| `TestRefreshReleaseFailureReasonHasNoCredentials` | 同上（**另一个写入点** —— `internal/pool/refresh.go` 的 `releaseClaims`）。 |

> ⚠️ **为什么要两条** —— 到期与续期的 `releaseClaims` 是**两处不同的写入点**
> ⇒ 只测一处，另一处就是**没人验证过的代码**。
> ⚠️ 假存储层 `cancelAndFailStore`：**认领之后立刻取消 ctx**（这是进入 `releaseClaims` 的**唯一**入口 ——
> 扫描器/工作者在**循环开头**检查 `ctx.Err()`）+ **归还一律失败**。

## 三、`internal/pool` 里全部 `Reason:` 写入处（简报 §1 要求的扫描结果）

`grep -rn "Reason:" internal/pool/*.go`（去掉 `_test.go`）**逐处**结果：

| # | 位置 | 是什么 | 本轮之后**有没有**脱敏 |
|---|---|---|---|
| 1 | `internal/pool/expiry.go:177` | 到期扫描器 —— 恢复失败的原因（**存储层错误文本**） | ✅ `util.RedactText(err.Error())`（本卡第一轮已有） |
| 2 | `internal/pool/expiry.go:320` | 到期扫描器 —— **归还失败**（`releaseClaims`） | ✅ **本轮补上** `util.RedactText(releaseFailureReason(...))`（**这一条原先没有**，是 F2 的根因所在） |
| 3 | `internal/pool/quota.go:266` | 额度巡检 —— 探测失败 / 写库失败（**上游或存储层错误文本**） | ✅ **本轮补上** `util.RedactText(err.Error())`（F1） |
| 4 | `internal/pool/refresh.go:231` | 续期工作者 —— 系统级失败（**上游错误原文 + 归还失败文本**） | ✅ `util.RedactText(err.Error())`（本卡第一轮已有） |
| 5 | `internal/pool/refresh.go:242` | 续期工作者 —— **判死理由**（`outcome.reason`） | ✅ **本轮补上** `util.RedactText(outcome.reason)`（短标签 ⇒ 无损） |
| 6 | `internal/pool/refresh.go:465` | 续期工作者 —— **归还失败**（`releaseClaims`） | ✅ **本轮补上** `util.RedactText(releaseFailureReason(...))`（**这一条原先没有**） |
| 7 | `internal/pool/state.go:146/154/159/167/169/171/180/190/253/255/258/260/263/266` | 状态机的 `Transition.Reason` —— **我们自己写死的短标签**（`"leased"` / `"cooldown_done"` / `"manual_enable"` …） | ➖ **不需要**：那不是错误文本，是**我们自己写的常量** ⇒ 不含凭据。⚠️ 它落的是**数据库列**（`status_reason`），不是报告。**未动**。 |

> ⚠️ **扫描结论**：`internal/pool` 里**进报告的文本共 6 处**，本轮之后**全部**过 `util.RedactText`，
> 且**每处恰好一道**（无重复、无遗漏）。
> ⚠️ `state.go` 的 14 处是**常量短标签**，不是错误文本 ⇒ 未动（也不该动）。
> ⚠️ 别的包：`grep -rn "Reason:" internal/ cmd/ --include=*.go`（去掉测试）只在
> `internal/imgapi/assets.go:195` 命中一次，且是**注释里的字样**（不是写入处）⇒ 无其它漏网。

## 四、变异自证（5 条 ≥ 要求的 2 条）

**做法**：仓库**外**的**独占**副本（`git archive HEAD | tar -x -C D:/lingoox_workspace/_x12implfix1/repo`）
—— 目录名带 `implfix1` 标识（**不与** `x12-coord` / `x12-review` 撞名）。
本机 `core.autocrlf=true` ⇒ 归档里是 **CRLF** ⇒ 多行锚点按 CRLF 写（脚本按文件实际换行自动换算）。
**还原不用 `git checkout --` / `git restore`** —— 用**备份副本逐字节拷回** + **sha1 校验**。
⚠️ 跑测试的子进程**不带 shell**（Windows 下 `cmd.exe` 不认单引号，`|` 会被当管道 ⇒ **假红**）。

### M1 · 去掉 `RedactText` 的「URL 形状」那一步

- **文件**：`internal/util/text.go` · **锚点**：URL 形状那一步 → **命中数 = 1**
- **编译**：过 · **红**：`TEST_EXIT=1`
  - `TestRedactText_NeverEchoesCredential`（`DSN 里的口令` / `代理_URL_里的口令`）**FAIL**
  - `TestExpiryFailureReasonHasNoCredentials`（DSN 档）**FAIL**
  - **`TestQuotaFailureReasonHasNoCredentials`（两个子用例都）FAIL** ⇒ 证明 F1 新用例的 **DSN 断言有牙**
- **还原**：`sha_before=f798b819560692f9eac70011e31a8dcb4b88d154` ⇒ `sha_after` **逐字相同**，**RESTORE_OK=True**
- **还原后全量**：**全绿**

### M2 · 去掉 `RedactText` 的「凭据词」那一步

- **文件**：`internal/util/text.go` · **锚点**：`return RedactSecrets(text)` → **命中数 = 1**
- **编译**：过 · **红**：`TEST_EXIT=1`
  - `TestRedactText_NeverEchoesCredential`（邮箱 / 带标签的凭据 / 认证 scheme / cookie / JWT）**FAIL**
  - `TestExpiryFailureReasonHasNoCredentials`（邮箱档）**FAIL**
  - `TestRefreshFailureReasonHasNoCredentials` **FAIL**
  - **`TestQuotaFailureReasonHasNoCredentials`（两个子用例都）FAIL** ⇒ 证明 F1 新用例的 **邮箱断言有牙**
- **还原**：sha1 **逐字相同**，**RESTORE_OK=True** · **还原后全量**：**全绿**

### M3 · 去掉**到期扫描器**归还失败写入点的那道脱敏（F2 的到期侧）

- **文件**：`internal/pool/expiry.go` · **锚点**：`Reason: util.RedactText(releaseFailureReason(claim.Account.ID, err))` → **命中数 = 1**
- **编译**：过（`util` 在 `expiry.go:177` 仍被用 ⇒ 不会变成未使用 import ⇒ **不是「假红」**）
- **红**：`TEST_EXIT=1` —— `TestExpiryReleaseFailureReasonHasNoCredentials` **FAIL**
  （`Reason` 里留下 `placeholder-pass` 与 `leaky@example.invalid`）
- **还原**：`sha_before=b764f911b2ad1fe20807b35a4c4d19a77e814c93` ⇒ `sha_after` **逐字相同**，**RESTORE_OK=True**
- **还原后全量**：**全绿**

### M4 · 去掉**续期工作者**归还失败写入点的那道脱敏（F2 的续期侧）

- **文件**：`internal/pool/refresh.go` · **锚点**：同上那串 → **命中数 = 1**
- **编译**：过（`util` 在 `refresh.go:231` / `:242` 仍被用）
- **红**：`TEST_EXIT=1` —— `TestRefreshReleaseFailureReasonHasNoCredentials` **FAIL**
- **还原**：`sha_before=2bb4845c6441bbf1df74f9d49e0d030edbe1b16d` ⇒ `sha_after` **逐字相同**，**RESTORE_OK=True**
- **还原后全量**：**全绿**

### M5 · 把额度巡检写入点的脱敏**降级**成只认凭据词的那档

- **文件**：`internal/pool/quota.go` · **锚点**：`Reason: util.RedactText(err.Error())` → **命中数 = 1**
- **编译**：过（`util` 仍被用）· **红**：`TEST_EXIT=1`
  - `TestQuotaFailureReasonHasNoCredentials` 的**两个子用例都 FAIL**（`Reason` 里留下 `placeholder-pass`）
  - ⇒ 证明 F1 写入点上的那道**URL 形状**防线**确实在承重**（不是「反正还有别的层挡着」）
- **还原**：`sha_before=784dd4c5ee33635ca2a00435f5bbc62b5629b2b5` ⇒ `sha_after` **逐字相同**，**RESTORE_OK=True**
- **还原后全量**：**全绿**

> ⚠️ 五条变异**都在仓库外**做；临时脚本 `mutate_fix1.py` 与独占副本目录
> `D:/lingoox_workspace/_x12implfix1/` **用完即删、不提交**。
> ⚠️ **无假红**：五条的红都是 `--- FAIL: TestXxx` + 断言消息，**没有一条**是 build error。

## 五、验收与顾虑

### 5.1 验收

```
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
go build ./... && go vet ./...     # 通过
go test ./... -count=1             # 全绿（32 个包，无 FAIL）
```

- **仓库外干净拷贝**（`git archive HEAD`）上同样**全绿**（变异全部还原后复测）。
- **测试全部离线**（假 prober / 假存储层 / 本地临时目录）；**不继承 `OPENAI_*`**。
- **测试值全是占位值**：`leaky@example.invalid` / `placeholder-pass` /
  `postgres://user:placeholder-pass@127.0.0.1:1/db` / `old-access-token` / `old-refresh-token`。
- **边界**：`internal/cliconf` 未碰；`internal/util/redact.go` / `secrets.go`（`RedactProxy` 等的既有语义与
  掩码 `xxxxx`）**一字未改**（本轮只动了 `internal/pool` 的四个文件）；
  I-1（裸形态代理口令）、m-1~m-6 **一律未动**（按简报 §2 登记账本）；
  卡片 frontmatter **未改**；`.git-rewrite/` **未碰**（连读都没读）。

### 5.2 顾虑清单（本轮）

1. **⚠️ `releaseFailureReason` 的输出**不再**自带**脱敏** —— 它现在只拼字符串。
   ⇒ 它的输出**必须**经过某个写入点才会进报告；本轮已把 `internal/pool` 里**全部 6 处**写入点都补齐，
   但**将来若新增一处写入点而忘了过 `util.RedactText`，就会泄**（且没有用例挡着）。
   ⇒ 这是 (b) 的**代价**：(a) 的「函数自带脱敏」能挡住这一类失误，但会带来简报担心的重复脱敏。
   **建议**：把「写进报告的文本一律过 `util.RedactText`」这条写进 `internal/pool` 的包级注释，
   并在账本里留一条「新增报告写入点时必须带脱敏」的检查项。
2. **⚠️ 导出的 `RefreshWorker.RefreshOne`** 返回的错误里，那**归还失败**的存储层文本现在**不再**被内层脱敏
   ⇒ 它只受 `pool.Store` 契约保护。
   ⚠️ 该方法**当前没有任何非测试调用点**（已 grep 全仓）⇒ 实际影响为 0；
   且它返回的错误里**本来**就带着**未脱敏的上游错误原文**（`%w` 部分，`%w` 不能被重包而不破坏 `errors.Is`）
   ⇒ 本轮**没有**让这一类出口变差。
3. **⚠️ 两条路径的 `Reason` 里 id 的形态**：本轮统一成 **`id=***`**（两条路都过整串脱敏）
   ⇒ 原报告 §七.2 记的「形态不一致」（m-4）**顺带消掉了**；卡片 §一.7 已判定 `id=***` 可接受
   （`ExpiryFailure.ID` / `RefreshFailure.ID` 字段仍带 id ⇒ 诊断信息不丢）。
4. **⚠️ `QuotaFailure.Reason` 的文本形态变了** —— 原先是上游错误的**原文**，
   现在是**脱敏后**的文本。既有用例 `TestQuotaChecker_ProberContractErrorTextIsUsedAsIs`
   （断言 `Reason` 含「上游返回 502」）**仍然全绿** ⇒ 非凭据部分原样保留，**行为变化只限凭据**。
5. **（次要）`internal/pool/postgres` / `internal/pool/sqlite` 现有实现的错误文本**是否真的不含凭据，
   本轮仍**没有逐个核**（卡片的裁定是「写死契约 + 扫描器侧加一道最小脱敏」）。
6. **（次要）HEAD 在本轮干活期间被协调方推进**（`8eaa817` → `ffcc69d`，记账提交）——
   **我改的源文件未被历史改写碰过**（已用 `git diff` 核对），但**基线 sha 已变** ⇒
   协调方贴回成果时请以**本报告与提交 `d15a844`** 为准，不要按 `8eaa817` 的文件内容去贴。
