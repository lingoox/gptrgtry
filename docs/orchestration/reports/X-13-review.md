# X-13 评审报告 · 给上轮的凭据面收尾补上「用例的牙」并把约定写进注释（M732 + M735 + M736 + M733 + M737）

- **卡片**：[X-13](../tasks/X-13.md)
- **被评审的区间**：`def96b0`(BASE) → `253e2b0`(HEAD)
- **实现者报告**：[X-13-report.md](./X-13-report.md)
- **评审者**：任务评审 subagent（独立复核，不改代码、不改卡片、不提交）
- **评审日期**：2026-12-04

---

## 〇、结论摘要

| 维度 | 结论 |
|---|---|
| ① 规格符合性（逐条对卡片） | **通过** —— 5 个条目全部 ADDRESSED，且卡片「明令不许做的」一条没碰 |
| ② 代码质量 | **通过（有 Minor）** —— 新用例有牙、有观察点、无恒真；未出现「改实现迁就断言」；注释讲「为什么」且是中文 |
| Critical | **0 条** |
| Important | **0 条** |
| Minor | **5 条**（详见 §三） |

⚠️ 卡片 frontmatter / `status.json` / `README.md` 的状态变更来自**协调方的派发提交 `02741aa`**，不是实现者提交的（实现者的三个提交是 `42dae8e` / `4f52d9f` / `253e2b0`，见 §四·1 的逐提交 stat）。本卡没有「实现者偷偷改卡片状态」。

---

## 一、① 规格符合性（逐条对卡片）

### 项 1 · M732 · 判死理由那处脱敏有用例钉住 —— **ADDRESSED**

- **落点**：`internal/pool/failure_text_test.go:185` `TestRefreshDeathReasonHasNoCredentials`（同包 `pool_test`）。
- **夹具复用**：用现成的 `newQuotaStore`（`internal/pool/quota_test.go:42`）、`insertAccount`（`quota_test.go:58`）、`newRefreshWorker`（`internal/pool/refresh_test.go:64`）、`fakeRefresher`（`refresh_test.go:34`）—— **没有新造夹具**，与卡片要求一致。
- **上游理由**：`"续期凭据已失效: leaky@example.invalid postgres://user:placeholder-pass@127.0.0.1:1/db"` —— **邮箱那一档 + DSN 口令那一档都在**（卡片特别点명「两个真实值都要在」）。
- **断言查的是「真实值不出现」**（不是「`***` 出现没出现」）：
  - `strings.Contains(reason, "leaky@example.invalid")` ⇒ 失败；
  - `strings.Contains(reason, "placeholder-pass")` ⇒ 失败；
  - 诊断片段「续期凭据已失效」**还在**；
  - `rep.Deaths[0].ID == id`；`rep.Dead == 1`；`len(rep.Deaths) == 1`。
- **实测口径**（我在仓库外用 `util.RedactText` 直接跑了一遍）：输出 = `"续期凭据已失效: *** postgres://user:xxxxx@127.0.0.1:1/db"` ⇒ 邮箱被 `RedactSecrets` 抹成 `***`、DSN 口令被 `RedactProxy` 抹成 `xxxxx`、host 留着 ⇒ **该保留的还在、该抹的都抹了**。
- **变异自证**：卡片指定的那一处（`internal/pool/refresh.go:242` 的 `util.RedactText(outcome.reason)` → `outcome.reason`）**实测真红**（见 §四·3 变异 M1）。

### 项 2 · M735 · `openFileReason` 的兜底 / 路径不在文本里 / nil 三条分支 —— **ADDRESSED**

- **落点**：`cmd/gateway/import_test.go:413` `TestOpenFileReasonFallbackAndNilBranches`（同包 `main`，直接调 `openFileReason`）。
- **三条子用例都在**：
  1. **兜底分支**（`:414`）：造 `errors.New("打不开 " + path)`（**不是** `*fs.PathError`，文本里带路径；路径用 `leaky@example.invalid.jsonl` 命名 ⇒ 是真凭据形状）。
     断言：`got.Error()` 里**路径不出现**、**路径里的邮箱不出现**；**`errors.Is(got, orig)` 仍成立**（`Unwrap` 没断 ⇒ 错误分类还在）—— 卡片要求的「`errors.Is` 仍成立」**有断言**。
  2. **路径本来就不在文本里**（`:438`）：`got != orig` ⇒ 必须**原样返回**（`==` 同一错误值）。
  3. **nil 分支**（`:448`）：`openFileReason(nil, path)` ⇒ 返回 `nil`。
- **断言全是「事实」**：路径不出现 / 错误分类还在 / 原样返回 —— **没有**断言「`***` 出现没出现」。
- **变异自证**：兜底改成原样返回 ⇒ 兜底子用例红（M2）；摘掉 `pathFreeError.Unwrap` ⇒ `errors.Is` 断言红（M3）—— 两条**都实测真红**（§四·3）。

### 项 3 · M736 · util 里那条近乎恒真的断言 —— **ADDRESSED**（实现者选 (a)）

- **旧用例**（拿 `RedactText(text)` 与 `proxyErrText(nil, errString(text))` 比「逐字相同」）已删除；因为 `proxyErrText` 第 2、3 步**就是**复用 `RedactText`（`internal/util/proxyerr.go:180`）⇒ 同一个实现比同一个实现 ⇒ 近乎恒真。
- **新用例**：`internal/util/text_test.go:160` `TestRedactText_SameRedactionAsProxyErrText`，断言三组**具体行为**：
  1. **脱敏口径**：输入 `"  连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db, 账号 leaky@example.invalid  "` ⇒ `RedactText` 与 `proxyErrText` 两边的输出里 **`placeholder-pass` 与 `leaky@example.invalid` 都不出现**，而诊断片段「连库失败」「127.0.0.1」**都还在**；
  2. **空白口径差**：`RedactText` **保留**首尾空白、`proxyErrText` **去掉**首尾空白；
  3. 两边因此必然不同。
- **是不是「换个写法还是恒真」**：**不是**。每条断言都有**实际观察点**：
  - 去掉 `proxyErrText` 末尾的 `TrimSpace` ⇒ 断言 2 红（实测 M4）；
  - 把 `proxyErrText` 里的 `RedactText` 换成 `RedactSecrets` ⇒ DSN 口令那档红（`RedactSecrets` 不认 DSN 形状）—— **实现者自证的变异 ⑤，我未复现（见 §四·3 说明），但同一断言在 M4 中已证明有牙**；
  - 断言 1 对 `RedactText` 一侧同样有牙（它是**输出属性**断言，不是「同一个实现比同一个实现」）。
- **(a) 这个取舍站得住吗 —— 我的判断：站得住**。理由：
  1. (a) 是**卡片明文给出的两个选项之一**，且卡片把 (a) 的内容写死成「输入带首尾空白 ⇒ 两边空白口径不同 + 两边真实值都不出现」⇒ 实现者照做不算自由发挥；
  2. 旧用例的**意图**（「两条路的脱敏口径是同一份」）被保留成了**可观测**的断言（两边输出都不许出现真实值 + 都保留诊断片段），而不是被丢掉 ⇒ 比 (b) 覆盖更全；
  3. 断言全部落在**输出**上，没有一处是「函数是纯的」这种空断言 ⇒ 不是恒真。
  - **代价**：它把「`proxyErrText` 比 `RedactText` 多一步 `TrimSpace`」这个**当前实现事实**也钉住了 ⇒ 将来若有人有意统一空白口径，这条用例会红。实现者已在报告 §五/§七.1 **主动记录了这个代价**，没有隐瞒。**我的建议**：保留 (a)，但把第 3 条断言（`got == want ⇒ 失败`）删掉或改成注释 —— 因为它被前两条**逻辑蕴含**（断言 1 要求 `got` 以空格开头、断言 2 要求 `want` 不以空格开头 ⇒ 两者必不相等 ⇒ 第 3 条**永远不可能触发**）。删掉不影响任何牙（见 §三 Minor-1）。

### 项 4 · M733 · 「报告文本必过 `util.RedactText`」写进包级注释 —— **ADDRESSED**

- **落点**：`internal/pool/store.go:16-30`（**只加注释**，零代码改动 —— `git show --stat 42dae8e` 显示 `internal/pool/store.go | 14 ++++++++++`，全是 `+` 注释行）。
- **规则写死了吗**：写了 ——「**本包产出的报告 / 失败明细里的每一段文本，在写入前必须过 `util.RedactText`**」，并给了**范围**（每一份报告、每一段失败明细文本：续期报告的 `Failures`/`Deaths`、到期扫描报告、额度巡检报告 …）。
- **说的是「为什么」吗**：是 —— 四条「为什么」都写了：
  1. 为什么（写入点那道脱敏是**唯一**的防线：报告是产品产物 ⇒ 会进可观测链路 ⇒ 存储层哪天把凭据写进错误文本，报告就跟着泄出去）；
  2. 为什么**在写入点做**而不是在拼字符串的辅助函数里做（一道防线一处；两遍的口径迟早漂；每段文本都必定经过某一个写入点）；
  3. 为什么**必须写进注释**（约定不落纸面就没有护栏 ⇒ 下一个人加新写入点时看不到 ⇒ 就会漏）。
  4. 为什么落在**包级**（规则要对「下一个新增写入点的人」可见）。
- **规则今天是不是真的成立**：我逐个核对了 `internal/pool` 里所有报告写入点 —— `expiry.go:177`、`:320`、`quota.go:266`、`refresh.go:231`、`:242`、`:465` **全部**是 `util.RedactText(...)`；三个失败结构（`ExpiryFailure` / `QuotaFailure` / `RefreshFailure`）的**唯一文本字段就是 `Reason`** ⇒ **规则与现状一致，不是空话**。

### 项 5 · M737 · X-12 报告两处措辞订正 —— **ADDRESSED**（且与事实一致）

- **BASE**：`docs/orchestration/reports/X-12-report.md:4` —— `fade309` ⇒ **`a371661`**。
  - 我核实：`git rev-parse 57e3a8e^` = `a371661ee94a372c7ecc16c5d908370aa27d8c63`；`git log -1 --oneline a371661` = 「docs(orchestration): 派发 X-12(状态 doing / stage impl + status.json 同步)」⇒ **与实现者报告一致，订正正确**。
- **`errors.As`**：`:166-167` —— 改成「**只有** `errors.Is(err, fs.ErrNotExist)` 成立（`errors.As(err, &*fs.PathError)` 实测为 false —— 底层换成了 `syscall.ENOENT`）」。
  - 我**实测**过（仓库外临时用例，调 `openFileReason` 处理真实缺失文件）：
    `text = "The system cannot find the file specified."`、`errors.Is(got, fs.ErrNotExist) = true`、`errors.As(got, &pe) = false` ⇒ **订正与事实完全一致**。
  - **只订正措辞，报告的结论一字未改**（`4f52d9f` 的 diff 只有这 3 行）。

### 卡片「明令不许做的」逐条核对 —— **全部没碰**

| 卡片禁令 | 核实结果 | 证据 |
|---|---|---|
| `util.RedactSecrets` / `RedactProxy` / `RedactProxyCredentials` / `HasProxyCredentials` 的**既有语义一字不许改** | **未改** | `git diff def96b0 253e2b0 -- internal/util/redact.go internal/util/secrets.go internal/util/proxyerr.go internal/util/text.go` = **空**；本卡在 `internal/util` 只动了 `text_test.go` |
| 掩码标记字面量 `xxxxx` **不许改** | **未改** | 同上（`xxxxx` 出自 `internal/util/redact.go`，未被触碰） |
| `internal/cliconf` **不许碰**（归 blocked 的 P5-3） | **未碰** | diffstat 里无 `internal/cliconf` |
| M731 / M734 / M738 / M739 **不许顺手改** | **未改** | 三个实现提交只涉及 `internal/pool/{failure_text_test.go,store.go}`、`cmd/gateway/import_test.go`、`internal/util/text_test.go` + 两份报告 |
| 不许改实现来迁就断言 | **未改** | `internal/pool/refresh.go`、`cmd/gateway/import.go`、`internal/util/*.go`（实现）**全部零改动** |
| 实现里不许出现真实邮箱 / 口令 / token | **未出现** | 新增 Go 行里出现的邮箱形串只有 `leaky@example.invalid`、`leaky@example.invalid.jsonl`、`x13-death@example.invalid`、`placeholder-pass@127.0.0.1` ⇒ 全是占位值 |
| `.git-rewrite/` 不许碰 / 不许提交 | **未提交** | `git ls-files \| grep git-rewrite` = **0 命中**；`git status` 里仍是未跟踪 |
| 不许改卡片 frontmatter（状态由协调方统一改） | **实现者没改** | 卡片状态变更在协调方提交 `02741aa` 里（提交信息与作者链路可查） |

---

## 二、② 代码质量结论

**通过（有 Minor）。**

1. **新用例会不会是恒真**：**不会**。四条新增断言族都有**实际观察点**，且我用四条变异逐条验证过「改坏 ⇒ 真红」（§四·3）。特别地：
   - M732 的用例在 `refresh.go:242` 的脱敏被摘掉时**真的红**（这正是上一轮协调方实测「没红」的那一处 ⇒ **本卡把它钉住了**）；
   - M735 的用例对「路径不出现」「`errors.Is` 还在」「原样返回」三条**各自**有牙；
   - M736 的用例对「空白口径」「DSN 口令那档」有牙。
2. **有没有只改测试来迁就实现**：**没有**。反向核对：四条变异**全部打在真实实现代码上**（`internal/pool/refresh.go`、`cmd/gateway/import.go` ×2、`internal/util/proxyerr.go`），**实现代码一行未动** ⇒ 断言没有在迎合实现。
3. **注释是不是在讲「为什么」、中文、与周围一致**：**是**。新增注释全是中文，全部用 `⚠️` + 「为什么」句式，与仓库既有风格一致；用例名、子用例名也是中文/中英混排，与仓库既有命名一致（如 `cmd/gateway/import_test.go:212` `t.Run("缺邮箱", ...)`）。
4. **有没有冗余 / 重复 / 不必要的新抽象**：**基本没有**。没有新增任何非测试代码；新用例**复用现成夹具**，没有另造一份 `newQuotaStore`/`insertAccount`（避免了「两份夹具迟早漂」）。唯一的冗余是 M736 用例里的第 3 条断言（逻辑上永远不可触发，见 Minor-1）。
5. **测试是否离线 / 会不会继承 `OPENAI_*`**：**离线，且不读环境变量**。
   - M732：假 `fakeRefresher` + sqlite 临时库 ⇒ 零网络；
   - M735：只调 `openFileReason`（纯字符串处理）+ `t.TempDir()` ⇒ 零网络；
   - M736：纯函数 ⇒ 零网络；
   - 三条新用例**都没有**读任何 `OPENAI_*` 变量 ⇒ 不存在「继承 `OPENAI_*` 去 auth.openai.com 换 token」的风险（我跑全量时也显式 `unset` 了四个 `OPENAI_*`）。
6. **断言方向**：全部是「**真实值不出现**」/「**该保留的还在**」/「**错误分类还在**」⇒ **没有**一条是「`***` 出现没出现」那种恒真断言。

---

## 三、③ 分级问题清单

### Critical（0 条）

无。

### Important（0 条）

无。（唯一接近 Important 的是 M736 (a) 的「钉住差异」代价，但它是**卡片明文允许的选项**，实现者已主动记录代价，且不构成凭据面风险 ⇒ 降级为 Minor-2。）

### Minor（5 条）

- **Minor-1**（`internal/util/text_test.go:188-191`）—— 「两边因此必然不同」这条断言**逻辑上永远不可能触发**：前两条已要求 `got` 以空格开头、`want` 不以空格开头 ⇒ `got != want` 恒成立。属**死分支**（无害但冗余）。
  **建议**：删掉这一段（或改成注释），牙一点不丢（前两条 + 变异 M4 已证）。

- **Minor-2**（`internal/util/text_test.go:180-187` + 报告 §五/§七.1）—— (a) 把「`proxyErrText` 比 `RedactText` 多一步 `TrimSpace`」这个**当前实现事实**钉进了用例 ⇒ 将来若有人**有意**统一空白口径，这条用例会红，且可能诱发「把断言改弱」的坏习惯。
  **建议**：保留 (a)（卡片指定），但把「钉住差异」的意图写进注释（现在是隐含的）；协调方可把它记进账本（与 M738 同级：实现事实，不是铁律）。

- **Minor-3**（`cmd/gateway/worker_test.go:550-582`，**与本卡无关**）—— `TestWorkerLoopRunsOnInterval` 是**计时敏感**用例（`elapsed+1ms < 2*interval` 即失败）。我在一次「还原后跑全量」时撞到它**假红**（同一份字节已按 sha1 还原为 HEAD 原样），单跑 `-count=10` 全绿、随后全量又绿 ⇒ 是**负载下的既有 flake**。
  **影响**：实现者报告里每条变异后面的「还原后全量绿」有可能被这个 flake 顶成假红（反过来也可能掩盖真问题）。
  **建议**：协调方知悉即可；可另开一条把该断言的容差放宽或改成基于「触发次数」而非「间隔」的判据。

- **Minor-4**（`internal/pool/store.go:16-30`）—— 新增的包级注释与 `expiry.go:55` / `quota.go:42` / `refresh.go:93` 三处**已有的**「写入前一律过 `util.RedactText`」注释**内容重叠**（不是错，但同一句话说四遍 ⇒ 未来漂移时要多改几处）。
  **建议**：可接受（卡片点名要包级写死）；若想收敛，让三处结构体注释改成「见包级约定」的指引。

- **Minor-5**（`docs/orchestration/reports/X-13-report.md:193`）—— 报告写「32 个包 ok」，实测 `go test ./...` 输出 **32 行**包结果，其中 **29 个 ok + 3 个 `?  [no test files]`** ⇒ 「32 个包 ok」的措辞不精确（不影响结论）。

---

## 四、④ 我自己跑过的命令与真实输出

### 1. 提交与工作树核对

```
$ git log --oneline -8
253e2b0 docs(orchestration): X-13 报告 —— 补上用例的牙 + 约定写进注释 + 5 条变异自证
4f52d9f docs(orchestration): 订正 X-12 报告的两处措辞 —— BASE 与 errors.As(X-13 · M737)
42dae8e test(pool,gateway,util): 给凭据面收尾补上用例的牙 + 把「报告文本必过 RedactText」写进包注释(X-13)
02741aa docs(orchestration): 派发 X-12 → X-13(状态 doing / stage impl + status.json 同步)
def96b0 docs(orchestration): 开卡 X-13(给上轮凭据面收尾补用例的牙 + 约定写进注释)

$ git status --short
?? .git-rewrite/                      # 未跟踪、未提交 ✔

$ git diff --stat def96b0 253e2b0 -- internal/pool/refresh.go cmd/gateway/import.go \
      internal/util/redact.go internal/util/secrets.go internal/util/proxyerr.go \
      internal/util/text.go internal/cliconf
(空)                                   # 实现代码与 cliconf 全部零改动 ✔

$ git ls-files | grep -c git-rewrite
0                                     # .git-rewrite 未被提交 ✔

$ git show --stat --oneline 42dae8e
 cmd/gateway/import_test.go         | 51 +++++++++++++
 internal/pool/failure_text_test.go | 53 +++++++++++++
 internal/pool/store.go             | 14 ++++++++++     # 只加注释
 internal/util/text_test.go         | 56 ++++++++++++++++------
```

### 2. 验收命令（worktree 根目录，显式清掉 `OPENAI_*`）

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
$ go build ./... && echo "BUILD OK" && go vet ./... && echo "VET OK"
BUILD OK
VET OK

$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.926s
ok  	gptrgtry/cmd/gateway	6.596s
ok  	gptrgtry/cmd/regtest	0.856s
ok  	gptrgtry/internal/auth	0.313s
ok  	gptrgtry/internal/browserfp	0.797s
ok  	gptrgtry/internal/cliconf	1.633s
ok  	gptrgtry/internal/control	0.822s
ok  	gptrgtry/internal/control/agent	2.962s
ok  	gptrgtry/internal/control/master	3.197s
ok  	gptrgtry/internal/fingerprint	0.681s
ok  	gptrgtry/internal/gateway	0.508s
ok  	gptrgtry/internal/httpclient	0.951s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	1.496s
ok  	gptrgtry/internal/mailbox	2.474s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pgdsn	0.675s
ok  	gptrgtry/internal/pkce	0.724s
ok  	gptrgtry/internal/pool	6.451s
ok  	gptrgtry/internal/pool/authrefresh	0.264s
ok  	gptrgtry/internal/pool/errmap	0.886s
ok  	gptrgtry/internal/pool/imgquota	0.313s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	0.356s
ok  	gptrgtry/internal/pool/sqlite	3.907s
ok  	gptrgtry/internal/prooftoken	1.033s
ok  	gptrgtry/internal/proxy	0.287s
ok  	gptrgtry/internal/register	0.397s
ok  	gptrgtry/internal/sentinel	0.437s
ok  	gptrgtry/internal/so	0.673s
ok  	gptrgtry/internal/token	0.308s
ok  	gptrgtry/internal/totp	0.611s
ok  	gptrgtry/internal/turnstile	1.160s
ok  	gptrgtry/internal/usage	0.232s
ok  	gptrgtry/internal/util	0.904s
TEST EXIT=0
```

⇒ **29 个包有测试且全绿，3 个包无测试文件；无 FAIL。**

### 3. 变异测试（**我自己在仓库外做的**，4 条）

**做法**（遵循卡片的要求）：
```
$ git archive HEAD | tar -x -C C:/Users/admin/AppData/Local/Temp/x13-rev-review1/repo
```
- 临时目录名带唯一标识 `x13-rev-review1`，拷贝放在 `<tmp>/repo`（不是系统临时根目录 ⇒ `go` 认得 `go.mod`）；
- 归档内容是 **CRLF**（本仓 blob 本身存的就是 CRLF）⇒ 锚点按 CRLF 字节写；
- 还原**不用** `git checkout --` / `git restore`：**改动前存下的原始字节直接写回**，再比 sha1；
- 临时脚本 `mutate.py` 用完即删。

**原始文件 sha1（= HEAD 的 blob）**：
```
internal/pool/refresh.go  CRLF  2bb4845c6441bbf1df74f9d49e0d030edbe1b16d
cmd/gateway/import.go     CRLF  18f432817e357cbbf03686375c81484916ea6225
internal/util/proxyerr.go CRLF  dcc15d2056eb990ee91c2b29713ad5950044f28b
```

**逐条结果**：

| # | 变异（打在**真实实现代码**上） | 锚点命中数 | 编译 | 对应用例 | 真红？ | 还原后 sha1 | 还原后全量 |
|---|---|---|---|---|---|---|---|
| **M1** | `internal/pool/refresh.go`：`util.RedactText(outcome.reason)` ⇒ `outcome.reason` | **1** | `go build ./...` exit 0 | `TestRefreshDeathReasonHasNoCredentials` | **红**（`failure_text_test.go:215: 判死理由里出现了真实值 "leaky@example.invalid"`） | `2bb4845c…` ⇒ `2bb4845c…` **BYTE-IDENTICAL** | **绿**（exit 0，无 FAIL 行） |
| **M2** | `cmd/gateway/import.go`：`text := strings.ReplaceAll(err.Error(), path, "<导入文件>")` ⇒ `text := err.Error()` | **1** | exit 0 | `TestOpenFileReasonFallbackAndNilBranches/兜底分支…` | **红**（`import_test.go:428: 错误文本里出现了路径 …leaky@example.invalid.jsonl`） | `18f43281…` ⇒ `18f43281…` **True** | **绿**（exit 0） |
| **M3** | `cmd/gateway/import.go`：`func (e *pathFreeError) Unwrap() error { return e.err }` ⇒ `{ return nil }` | **1** | exit 0 | 同上的 `errors.Is` 断言 | **红**（`import_test.go:434: errors.Is 不成立(错误链被脱敏弄断了)`） | `18f43281…` ⇒ `18f43281…` **True** | ⚠️ exit 1，但失败的是 **`TestWorkerLoopRunsOnInterval`（计时敏感的既有用例，与本变异无关）**；文件字节与 HEAD 完全一致（sha1 `18f43281…`）。单独 `-count=10` 全绿、随后再跑全量 exit 0 ⇒ **既有 flake**，见 Minor-3 |
| **M4** | `internal/util/proxyerr.go`：`return strings.TrimSpace(text)` ⇒ `return text` | **1** | exit 0 | `TestRedactText_SameRedactionAsProxyErrText` | **红**（`text_test.go:186: proxyErrText(…) = "  连库失败: …  ",想要去掉首尾空白`） | `dcc15d20…` ⇒ `dcc15d20…` **True** | **绿**（exit 0） |

⇒ **4/4 条：锚点唯一 + 编译过 + 对应用例真红 + 逐字节还原（sha1 与 HEAD blob 相同）+ 还原后全量绿（M3 那次是既有 flake，见上）**。
⇒ **M1 正是卡片指定的那条变异**（上一轮协调方实测「没红」的那一处）—— **现在真红了**。

⚠️ **我没有复现实现者报告里的变异 ⑤**（`proxyErrText` 里 `RedactText` ⇒ `RedactSecrets`）：实现者的报告声称它真红；我判断该用例**在逻辑上确实能红**（`RedactSecrets` 不认 DSN 形状 ⇒ `placeholder-pass` 会留在输出里 ⇒ 触发「输出里出现了真实值」），但我未实测，故此条**按报告记载**采信，不计入我的实测结论。

### 4. 事实核对（仓库外临时用例，用完即删）

**M737 的 `errors.Is` / `errors.As` 实测**（调 `openFileReason` 处理真实缺失文件）：
```
text = "The system cannot find the file specified."
errors.Is(got, fs.ErrNotExist) = true
errors.As(got, &pe)            = false      # pe 是 *fs.PathError
```
⇒ **X-12 报告的订正与事实一致。**

**M732 的脱敏口径实测**（`util.RedactText` 直接跑判死理由）：
```
out = "续期凭据已失效: *** postgres://user:xxxxx@127.0.0.1:1/db"
email present: false
pass present:  false
diag present:  true
```
⇒ **邮箱与 DSN 口令都被抹掉，诊断片段还在。**

**BASE 核对**：
```
$ git rev-parse 57e3a8e^
a371661ee94a372c7ecc16c5d908370aa27d8c63
$ git log --oneline -1 a371661
a371661 docs(orchestration): 派发 X-12(状态 doing / stage impl + status.json 同步)
```

**新增 Go 行里的邮箱形串**（占位值检查）：
```
leaky@example.invalid
leaky@example.invalid.jsonl
placeholder-pass@127.0.0.1
x13-death@example.invalid
```
⇒ **无真实邮箱 / 口令 / token。**

---

## 五、⑤ 「无法从 diff 判定」的项（⚠️ Cannot verify from diff）

1. **实现者报告 §四里那 5 条变异的原始输出**（锚点数 / 编译 / 真红 / sha1 / 全量绿）—— 我**独立复现了 4 条**（M1/M2/M3/M4，结果见上），**变异 ⑤ 未复现**（按报告采信）。
2. **`.git-rewrite/` 那个会话的进度与它的内容** —— 本卡**没有**碰它（`git status` 未跟踪、`git ls-files` 0 命中），但**它本身的状态不在本卡范围内**，本评审无法判断。
3. **提交作者身份里的真实邮箱** —— `git log -8 --format='%an <%ae>'` 显示**全仓最近 8 个提交**（含协调方的 `02741aa`）都是 `lingoox <作者邮箱见提交元数据>` ⇒ 这是**仓库既有的 git config 身份**，不是本卡引入的；但卡片写明「不要把作者邮箱写进代码、注释、卡片或报告里（**受版本控制的文件**里不许出现真实邮箱）」—— 提交**元数据**不在「受版本控制的文件」范畴，本卡合规；⚠️ 若日后做 P0-8 / X-1 的历史改写，这条元数据**也要一并覆盖**（与记忆里的「git 历史里的凭据残留」同批）。
4. **`internal/pool` 里是否还有**没**过 `util.RedactText` 的报告写入点** —— 实现者自己在报告 §七.4 列为顾虑；我**核对了一遍**：`expiry.go:177/:320`、`quota.go:266`、`refresh.go:231/:242/:465` 全部已过，三个失败结构的唯一文本字段是 `Reason` ⇒ **当前没有漏网的写入点**（这不等于「将来不会漏」，那正是 M733 注释要防的）。
5. **实现者报告里关于「临时目录已删」的陈述** —— `C:/Users/admin/AppData/Local/Temp/x13-impl-agent1` **确实不存在**（已核实）✔；但同目录下别的 `x13-*` 临时物（`coacc-x13-a7f3`、`x13-final.log` 等）属于**其它会话**，本卡无权判断，也未触碰。

---

## 六、评审结论（给协调方）

- **规格符合性**：**通过**（M732/M735/M736/M733/M737 五条全部 ADDRESSED；卡片「明令不许做的」一条没碰；实现代码零改动）。
- **代码质量**：**通过（有 5 条 Minor）**。新增用例全部有牙、有观察点、离线、不继承 `OPENAI_*`；注释中文且讲「为什么」；没有冗余抽象；没有「改实现迁就断言」。
- **建议**：本卡**可以归档**（状态由协调方改）。协调方可顺手处理两条 Minor：
  1. `internal/util/text_test.go:188-191` 那条**永不触发**的「两边必然不同」断言（删掉即可，牙不丢）；
  2. 把「M736 钉住了 `TrimSpace` 口径差」记进账本（与 M738 同级：**实现事实，不是铁律**），避免将来有人为「让两边一样」而误改断言。
- 另请知悉 **Minor-3**（`TestWorkerLoopRunsOnInterval` 计时 flake）—— 它会让任何「还原后全量绿」的验收在负载高时出现假红/假绿。

⚠️ 本评审**未修改**任何实现代码、**未修改**卡片状态、**未提交**任何东西（临时目录 `x13-rev-review1` 已在评审结束后删除）。
