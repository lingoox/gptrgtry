# X-13 报告 · 给上轮的凭据面收尾补上「用例的牙」，并把约定写进注释（M732 + M735 + M736 + M733 + M737）

- **卡片**：[X-13](../tasks/X-13.md)
- **BASE commit**：`def96b0`（协调方开卡 X-13 那一提交）
- **实现提交**：`42dae8e` —— `test(pool,gateway,util): 给凭据面收尾补上用例的牙 + 把「报告文本必过 RedactText」写进包注释(X-13)`
- **订正提交**：`4f52d9f` —— `docs(orchestration): 订正 X-12 报告的两处措辞 —— BASE 与 errors.As(X-13 · M737)`
- **报告提交**：本文件（单独一个提交）
- **状态**：DONE

---

## 一、一句话

5 个条目全部落地：判死理由那处脱敏**有用例钉住了**、`openFileReason` 的**兜底与 nil 分支有用例了**、
util 里那条**近乎恒真**的断言换成了**具体行为差**的断言、「报告文本必过 `util.RedactText`」
**写进了 `internal/pool` 的包级注释**、X-12 报告的两处措辞**订正**了；
**5 条变异自证**逐条走完（锚点唯一 → 编译过 → 真红 → 逐字节还原 + sha1 → 还原后全量绿）。

---

## 二、改了哪些文件

| 文件 | 改动 | 条目 |
|---|---|---|
| `internal/pool/failure_text_test.go` | 新增用例 `TestRefreshDeathReasonHasNoCredentials`（+53 行） | M732 |
| `cmd/gateway/import_test.go` | 新增用例 `TestOpenFileReasonFallbackAndNilBranches`（+51 行） | M735 |
| `internal/util/text_test.go` | `TestRedactText_SameAsProxyErrText` → `TestRedactText_SameRedactionAsProxyErrText`（改成具体行为差断言） | M736 |
| `internal/pool/store.go` | **只加包级注释**（+14 行，零代码改动） | M733 |
| `docs/orchestration/reports/X-12-report.md` | 订正 BASE 与 `errors.As` 两处措辞（3 行） | M737 |
| `docs/orchestration/reports/X-13-report.md` | 本报告 | — |

⚠️ **实现代码一行未改**（`internal/pool/refresh.go` / `cmd/gateway/import.go` / `internal/util/proxyerr.go` /
`internal/util/redact.go` / `internal/util/secrets.go` 全部只读）。
⚠️ **未碰** `internal/cliconf`、未碰 `util.RedactSecrets` / `RedactProxy` / `RedactProxyCredentials` /
`HasProxyCredentials` 的既有语义与既有用例、掩码标记的字面量 `xxxxx` 一字未改；
未顺手改 M731 / M734 / M738 / M739；未碰 `.git-rewrite/`（工作区里仍是未跟踪状态，未提交）。

---

## 三、逐条目：做法与为什么

### 项 1 · **M732** · 判死理由那处脱敏**补上用例的牙**

**落点**：`internal/pool/failure_text_test.go`（同包 `pool_test`，复用现成夹具）。

**做法**（新增 `TestRefreshDeathReasonHasNoCredentials`）：

- 用现成的 `fakeRefresher` 让上游返回
  `pool.RefreshOutcome{Dead: true, Reason: "续期凭据已失效: leaky@example.invalid postgres://user:placeholder-pass@127.0.0.1:1/db"}`
  —— **两个真实值都在**（邮箱那一档 + **DSN 口令**那一档），只用占位值；
- 用 `newQuotaStore` + `insertAccount`（`Status: need_refresh`）+ `newRefreshWorker` 跑
  `pool.NewRefreshWorker(...).Sweep(ctx)`；
- 断言（全部查**真实值不出现** / **该保留的还在**，**没有**断言「`***` 出现没出现」）：
  1. `rep.Dead == 1` 且 `len(rep.Deaths) == 1`；
  2. `rep.Deaths[0].Reason` 里 **`leaky@example.invalid` 不出现**、**`placeholder-pass` 不出现**；
  3. `rep.Deaths[0].Reason` 里 **诊断片段「续期凭据已失效」还在**；
  4. `rep.Deaths[0].ID == 那个账号的 id`。

**为什么这么写**：`outcome.reason` 来自上游（`pool.RefreshOutcome.Reason`），
契约上只要求「短标签」，实现方可能给别的 ⇒ `internal/pool/refresh.go:242` 那个
`util.RedactText(outcome.reason)` 是**唯一**的防线 ⇒ 那道防线必须有钉住它的用例。
**两个真实值都要在**：只放邮箱的话，DSN 形状（`RedactSecrets` 不认 DSN 形状）就没有牙。

### 项 2 · **M735** · `openFileReason` 的**兜底分支与 nil 分支**补上用例

**落点**：`cmd/gateway/import_test.go`（同包 `main`，直接调 `openFileReason`）。

**做法**（新增 `TestOpenFileReasonFallbackAndNilBranches`，三个子用例）：

| 子用例 | 造的东西 | 断言 |
|---|---|---|
| 兜底分支 | `errors.New("打不开 " + path)`（**不是** `*fs.PathError`，文本里**带那个路径**；路径用邮箱命名 ⇒ 是真凭据形状） | 返回文本里**不许出现**那个路径、**也不许出现**路径里的邮箱；**`errors.Is(got, orig)` 仍成立**（`Unwrap` 没断 ⇒ 错误分类还在） |
| 路径本来就不在文本里 | `errors.New("打不开文件: 权限不足")` + 一个**不在文本里**的路径 | 返回值**原样**（`got == orig`，同一个错误值） |
| nil 分支 | `openFileReason(nil, path)` | 返回 `nil` |

**为什么这么写**：兜底分支恰恰是**唯一**会把「路径」从文本里抹掉的地方 ⇒ 它漏了就是漏凭据；
而「脱敏顺手把错误重包成新的 `errors.New`」是这类改动的**常见副作用**（错误链一断，
调用方就分不出「文件不存在」与「权限不足」）⇒ `errors.Is` 那条断言必须钉住。
「路径不在文本里」那一小步（`text == err.Error()` ⇒ 原样返回）也顺手钉住
（否则将来有人改成**无条件**重包，就会多出一个不必要的包装）。

### 项 3 · **M736** · util 里那条**近乎恒真**的断言

**选了 (a)**（改成断言**具体的行为差**），**没有**选 (b)。理由见 §五。

**做法**：`TestRedactText_SameAsProxyErrText` → 改名 **`TestRedactText_SameRedactionAsProxyErrText`**，
断言从「两边逐字相同」改成三组**具体行为**：

1. **脱敏口径相同** —— 输入
   `"  连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db, 账号 leaky@example.invalid  "`
   （带首尾空白），`RedactText(text)` 与 `proxyErrText(nil, errString(text))` 的输出里
   **`placeholder-pass` 与 `leaky@example.invalid` 都不出现**，且**诊断片段**「连库失败」「127.0.0.1」**都还在**；
2. **空白口径不同** —— `RedactText` 的输出**保留**首尾空白（`HasPrefix/HasSuffix " "`），
   `proxyErrText` 的输出**去掉**首尾空白；
3. 两边的输出因此**必然不同**（`got == want` ⇒ 失败）。

**为什么不是「换个写法」**：旧断言拿 `RedactText` 跟 `proxyErrText` 比，而 `proxyErrText` 的第 2、3 步
**就是**复用 `RedactText` ⇒ 同一个实现比同一个实现 ⇒ 近乎恒真（只能证明「函数是纯的」）。
新断言的每一条都是**可观测的行为差**，摘掉实现里的任何一处都会红（见 §四的变异 ④ 与 ⑤）。

### 项 4 · **M733** · 「报告文本必过 `util.RedactText`」写进包级注释

**落点**：`internal/pool/store.go` 的包级注释（**只加注释，零代码改动**）。

写死了四条：**范围**（本包产出的每一份报告 / 每一段失败明细文本）、**为什么**
（报告是产品产物 ⇒ 会进可观测链路 ⇒ 存储层哪天把凭据写进错误文本，报告就跟着泄出去 ⇒
写入点那道脱敏是**唯一**的防线）、**为什么在写入点做而不是在拼字符串的辅助函数里做**
（一道防线一处；同一段文本被抹两遍，两遍的口径迟早漂；报告里的每一段文本都必定经过某一个写入点）、
**为什么必须写进注释**（约定不落纸面就没有护栏：下一个人加一个新的报告写入点时看不到这条规则 ⇒ 就会漏）。

**为什么落在包级而不是某个函数里**：卡片要的就是「**包级**注释」——
规则必须对**下一个新增写入点的人**可见 ⇒ 写在 `store.go` 的包注释里（任何打开本包的人第一眼就看到）。

⚠️ 本包**没有**被重构：一个函数签名、一个行为都没动。

### 项 5 · **M737** · X-12 报告的两处措辞订正

- 第 4 行：`**BASE commit**：\`fade309\`` ⇒ **`` `a371661` ``**
  （已核对：`a371661` = 「派发 X-12(状态 doing / stage impl + status.json 同步)」，
  正是实现提交 `57e3a8e` 的**父提交**：`git rev-parse 57e3a8e^` = `a371661ee94a372c…`）；
- 第 166 行：「`errors.Is(err, fs.ErrNotExist)` / `errors.As` 仍成立。」⇒
  「**只有** `errors.Is(err, fs.ErrNotExist)` 成立（`errors.As(err, &*fs.PathError)` 实测为 false —— 底层换成了 `syscall.ENOENT`）」。

**只订正措辞，报告的结论一字未改**。

---

## 四、变异自证（**5 条**，全部在**仓库外**做）

**做法**：`git archive HEAD | tar -x -C C:/Users/admin/AppData/Local/Temp/x13-impl-agent1/repo`
（HEAD 含本次新增的用例 ⇒ 变异打在**真实代码**上，不是正则副本）⇒ 在那份拷贝里改一处 ⇒ 跑 ⇒
**逐字节还原 + sha1 校验** ⇒ 再跑全量。
⚠️ 临时目录名带唯一标识（`x13-impl-agent1`），用完已删；辅助脚本 `mutate.py` 也在临时目录里，**未提交**。
⚠️ 拷贝放在 `<tmp>/repo`（不是系统临时根目录）⇒ `go` 认得 `go.mod`（golang.org/issue/26708）。
⚠️ 还原**没有**用 `git checkout --` / `git restore`：用「改动前存下的原始字节」写回 ⇒ **逐字节还原**，
再比 sha1。

| # | 打在哪个文件 | 变异 | 锚点命中数 | 编译 | 真红（对应用例） | 还原 | 还原后全量 |
|---|---|---|---|---|---|---|---|
| ① | `internal/pool/refresh.go` | `util.RedactText(outcome.reason)` ⇒ `outcome.reason` | **1** | `go build ./...` OK | **红**：`TestRefreshDeathReasonHasNoCredentials` —— 「判死理由里出现了真实值 "leaky@example.invalid"」 | sha1 `2bb4845c…` ⇒ `2bb4845c…`，**BYTE-IDENTICAL: True** | **绿**（exit 0，32 个包 ok） |
| ② | `cmd/gateway/import.go` | 兜底分支的 `text := strings.ReplaceAll(err.Error(), path, "<导入文件>")` ⇒ `text := err.Error()`（**原样返回**） | **1** | OK | **红**：`TestOpenFileReasonFallbackAndNilBranches/兜底分支` —— 「错误文本里出现了路径 …leaky@example.invalid.jsonl」 | sha1 `18f43281…` ⇒ `18f43281…`，**True** | **绿**（exit 0，32 ok） |
| ③ | `cmd/gateway/import.go` | `pathFreeError.Unwrap` ⇒ `return nil`（**摘掉 Unwrap**） | **1** | OK | **红**：同一子用例 —— 「errors.Is 不成立(错误链被脱敏弄断了)」 | sha1 `18f43281…` ⇒ `18f43281…`，**True** | **绿**（exit 0，32 ok） |
| ④ | `internal/util/proxyerr.go` | `proxyErrText` 末尾的 `return strings.TrimSpace(text)` ⇒ `return text` | **1** | OK | **红**：`TestRedactText_SameRedactionAsProxyErrText` —— 「proxyErrText(…) = "  连库失败: …  ",想要去掉首尾空白」 | sha1 `dcc15d20…` ⇒ `dcc15d20…`，**True** | **绿**（exit 0，32 ok） |
| ⑤ | `internal/util/proxyerr.go` | `proxyErrText` 里的 `text = RedactText(text)` ⇒ `text = RedactSecrets(text)` | **1** | OK | **红**：同一条 —— 「proxyErrText 的输出里出现了真实值 "placeholder-pass"」（`RedactSecrets` 不认 DSN 形状 ⇒ 口令会留下） | sha1 `dcc15d20…` ⇒ `dcc15d20…`，**True** | **绿**（exit 0，32 ok） |

⚠️ 变异 ① 与卡片要求的变异一致（上轮协调方实测「没红」的那一处，现在**真红**了）。
⚠️ 变异 ⑤ 是 (a) 之外的**加强**：它证明新用例不只钉住空白口径差，**也钉住了 DSN 口令那一档**
⇒ 卡片验收里「(b) 路线要证明的东西」在 (a) 路线上也一样被钉住。

---

## 五、M736 选了 (a) 还是 (b)，为什么

**选 (a)**（断言具体的行为差）。

**理由**：

1. **保住原用例的意图** —— 原用例想说的是「自由文本那一档与代理错误那一档**脱敏口径是同一份**」。
   (b) 把这条用例**删掉**、另写一条只针对 `proxyErrText` 的 ⇒ 「两条路口径相同」这个事实
   就**没有人钉了**；而 (a) 把它变成了「**两边的输出里真实值都不出现**」这一条**可观测**的断言
   ⇒ 意图保住了，且不再恒真。
2. **(a) 覆盖面更大** —— (a) 同时钉住两件事：**脱敏口径**（两边都不许出现真实值）与**空白口径差**
   （`TrimSpace`）；(b) 只钉住 `proxyErrText` 一边的脱敏。
   而卡片验收清单里第 4 条要的「**具体行为**」，(a) 正是。
3. **变异可验证性更好** —— (a) 的两条变异都是**单点改动**
   （去掉 `TrimSpace` / 把 `RedactText` 换成 `RedactSecrets`），
   且**两条都实测真红**（§四 ④⑤）；(b) 的变异（换成 `RedactSecrets`）在 (a) 的用例里同样真红
   ⇒ 选 (a) **不会**少钉住 (b) 想钉的东西。
4. **(a) 不必动实现** —— 两个选项都不许改实现；(a) 只需要断言现有的空白口径差
   ⇒ 不给实现施加任何新约束（(b) 也不施加）。

**代价 / 顾虑**：(a) 断言「两边输出**必然不同**」⇒ 它把「`proxyErrText` 比 `RedactText` 多一步
`TrimSpace`」这个**当前的实现事实**也钉住了。将来若有人为了让两边逐字相同而删掉那步 `TrimSpace`，
这条用例会红 —— 那时**要么**改用例（说明口径差已被有意统一），**要么**把 `TrimSpace` 挪进
`RedactText`。这在卡片给的语境下是可接受的（口径差是**当前**的事实，钉住它能防止漂移），
但它确实是一条「钉住差异」而不是「钉住共同点」的断言 —— 已在此明确记录，供协调方裁决。

---

## 六、验收

```bash
unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
go build ./... && go vet ./...
go test ./... -count=1
```

**真实输出**（worktree 根目录执行）：

```
=== build+vet OK ===
TEST EXIT=0
32            # 32 个包 ok(go test ./... 全部通过,无 FAIL)
```

新增用例单独跑：

```
--- PASS: TestRefreshDeathReasonHasNoCredentials (0.02s)
--- PASS: TestOpenFileReasonFallbackAndNilBranches (0.00s)
    --- PASS: .../兜底分支:_路径从文本里抹掉,错误分类留住 (0.00s)
    --- PASS: .../路径本来就不在文本里:_原样返回 (0.00s)
    --- PASS: .../nil_分支 (0.00s)
--- PASS: TestRedactText_SameRedactionAsProxyErrText (0.00s)
```

---

## 七、顾虑清单

1. **（a) 把「两边输出必然不同」也钉住了** —— 见 §五的末尾。若协调方认为
   「`TrimSpace` 的差异是实现细节、不该被用例钉住」，则 (a) 需要调整
   （把第 3 条断言去掉，只保留前两条；届时变异 ④ 要换成别的口径差来验）。
   本卡按卡片原文实现，未擅自弱化。
2. **M732 的用例只覆盖「上游给了带凭据的理由」这一种形状** —— 上游**不给**理由
   （`Reason` 为空串）时 `Deaths[].Reason` 是空串，那条路径没有凭据可漏 ⇒ 没有另立用例。
3. **`internal/pool` 包级注释里点名了 `util.RedactText`** —— `store.go` 本身**不** import `util`
   （只有 `refresh.go` / `expiry.go` / `quota.go` 用它）⇒ 注释里出现这个名字**不会**造成
   依赖问题；但**将来**若有人把 `store.go` 的注释改成「util.RedactText」而同时删掉别处那层脱敏，
   本卡**拦不住**（注释不是可执行的约束）—— 真正的护栏是那 5 条变异自证里的用例。
4. **`internal/pool` 的其它报告写入点没有逐个核对** —— 本卡只按卡片要求把规则**写进注释**，
   没有审计「本包是否还有**没**过 `util.RedactText` 的报告写入点」。
   若协调方要这个审计，建议另开一条（不依赖 blocked 卡）。
5. **X-12 卡片正文里没有 BASE commit** —— 已核对 `docs/orchestration/tasks/X-12.md`：
   正文**没有**出现 `fade309` / `a371661` ⇒ 卡片侧**没有**要一起订正的地方；
   本卡也**没有**改任何卡片文件（卡片归协调方）。
6. **变异自证的临时目录已删** —— `C:/Users/admin/AppData/Local/Temp/x13-impl-agent1` 连同
   辅助脚本 `mutate.py` 已删除，**未**留在仓库里、**未**提交。
