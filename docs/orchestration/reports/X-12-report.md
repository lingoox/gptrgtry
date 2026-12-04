# X-12 报告 · 凭据面收尾（M347 失败明细 Reason + M564 导入路径 + M729 imgapi 注释）

- **卡片**：[X-12](../tasks/X-12.md)
- **BASE commit**：`fade309`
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
   `errors.Is(err, fs.ErrNotExist)` / `errors.As` 仍成立。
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
