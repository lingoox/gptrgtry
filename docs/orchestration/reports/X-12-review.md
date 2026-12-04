# X-12 评审报告 · 凭据面收尾（M347 + M564 + M729）

- **被评审对象**：X-12 的实现（BASE `a371661` = 派发提交 → HEAD `3523b25` = 实现报告提交；实现提交 `57e3a8e`）
- **评审者**：task reviewer（本卡专项评审，不是整枝评审）
- **评审副本**：`git archive 3523b25` → `D:\lingoox_workspace\_x12rev\repo`（**仓库外、独占目录**；
  不在系统临时根目录，避免 `go` 忽略 `go.mod`）
- **验收命令**：`unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN`
  → `go build ./... && go vet ./... && go test ./... -count=1`
  ⇒ **BUILD/VET 通过；32 个包全绿（FULL_EXIT=0），无 FAIL**

---

### spec 合规

#### M347 · 失败明细的 `Reason` —— **ADDRESSED**

| 卡的「结果（完成的定义）」 | 判定 | 证据 |
|---|---|---|
| 1. `Reason` 里看不到邮箱 / token / 代理口令 / DSN 口令 | **ADDRESSED（在卡片指定的口径内）** | `internal/util/text.go:50-57`（新导出函数 `RedactText`）、`internal/pool/expiry.go:177`、`internal/pool/refresh.go:231`、`internal/pool/refresh.go:480`（`releaseFailureReason`）。实测输出见下 |
| 2. `pool.Store` 接口注释写死「错误文本不得含凭据」 | **ADDRESSED** | `internal/pool/store.go:182-195` —— 明写邮箱 / access_token / refresh_token / cookie / 代理口令 / **DSN 里的口令**；并写明**账号 id 允许**、扫描器那道是**第二道防线** |
| 3. 脱敏逻辑**只有一份**（在 `internal/util`），`internal/pool` 里没有第二份实现 | **ADDRESSED** | `internal/pool` 只**调** `util.RedactText`，无自己的正则；`internal/util/text.go` 复用既有的 `urlInTextRe` / `RedactProxy` / `RedactSecrets`，**没有复制第二份形状知识**；`internal/util/proxyerr.go:180` 的 `proxyErrText` 第 2、3 步**改为复用** `RedactText` |

- `ExpiryFailure.Reason` 的注释**已改成与新行为一致**（`internal/pool/expiry.go:55-61`，原文「本扫描器**不做脱敏**」已删）✔
- `RefreshFailure.Reason` 的注释同步改了（`internal/pool/refresh.go:93-99`）✔
- `internal/util` 仍是 **stdlib-only 叶子包**：`grep -rn gptrgtry internal/util/*.go`（排除 `_test`）**零命中** ✔；`internal/pool` 本来就 import `internal/util`（`internal/pool/import.go:13`）⇒ **不成环** ✔

**实测（探针打真实代码，输出原样）**：

```
IN : 读账号失败: leaky@example.invalid
OUT: 读账号失败: ***
IN : 连库失败: postgres://user:placeholder-pass@127.0.0.1:1/db
OUT: 连库失败: postgres://user:xxxxx@127.0.0.1:1/db
IN : 代理 http://bob:placeholder-pass@127.0.0.1:18081 失败
OUT: 代理 http://bob:xxxxx@127.0.0.1:18081 失败
IN : 读账号失败: id=5 leaky@example.invalid token=abcdef123456
OUT: 读账号失败: id=*** *** token=***
IN : authorization: Bearer s3cr3tvalue123
OUT: authorization=*** ***
IN : Cookie: sid=abc123456; other=zzz987654
OUT: Cookie=***
```

> ⚠️ 但**裸形态**（无 `scheme://`）的代理地址口令**仍在** ⇒ 见 **I-1**。

#### M564 · 导入文件路径不进错误文本 —— **ADDRESSED**

| 卡的「结果（完成的定义）」 | 判定 | 证据 |
|---|---|---|
| 1. 错误文本里**不出现**那个路径 | **ADDRESSED** | `cmd/gateway/import.go:48`（调用点）、`:76-95`（`openFileReason`）、`:101-110`（`pathFreeError`）。实测：`ERRTEXT = "打开导入文件: The system cannot find the file specified."`，`contains path = false` |
| 2. `errors.Is(err, fs.ErrNotExist)` **仍成立** | **ADDRESSED** | 实测 `errors.Is(err, fs.ErrNotExist) = true`（新链是 `fmt.wrapError → syscall.ENOENT`，`syscall.Errno.Is` 把 `ENOENT` 映射到 `fs.ErrNotExist`）✔ |

- **文件名也没留**（卡片的硬要求）—— 实测里既没有完整路径，也没有 `leaky@example.invalid` ✔
- **没有 `%!w(<nil>)`** —— `openFileReason` 对 `pe.Err == nil` 有显式守卫（`import.go:81`），且 `err == nil` 时返回 `nil`；唯一调用点在 `err != nil` 分支里 ⇒ 该形态**不可达**（残留小尾巴见 **m-2**）
- **兜底分支**（错误不是 `*fs.PathError`）保留 `Unwrap` ⇒ 错误分类不丢（实测 `Unwrap != nil`）✔

#### M729 · `internal/imgapi` 注释指向 `internal/util` —— **ADDRESSED**

- 包级注释：`internal/imgapi/imgapi.go:25-33` —— 明写「脱敏的**实现在 internal/util,不在本包**」，
  并点名 `util.RedactSecrets` / `util.RedactProxy` / `util.RedactText` 三档，还写明本包的 `redactSecrets`
  **只是薄转发**、**别在本包另写一份** ✔
- 转发处注释：`internal/imgapi/errors.go:304-317` —— 明写「实现**不在本包**,在 internal/util.RedactSecrets**」✔
- **转发没删、调用点没改**：`git diff a371661..3523b25 -- internal/imgapi/` 过滤掉注释行后**零命中** ⇒
  **只有注释行变化**；`func redactSecrets(text string) string { return util.RedactSecrets(text) }` 一字未动 ✔

---

### 发现

#### Critical

**无。**

#### Important

**I-1 · 裸形态代理地址的口令过 `RedactText` **仍在**（卡片设计带来的残留，实现者未跑偏）**

- 位置：`internal/util/text.go:50-57`
- 实测（探针打真实代码）：

  ```
  IN : 代理 user:placeholder-pass@127.0.0.1:18081 失败
  OUT: 代理 user:placeholder-pass@127.0.0.1:18081 失败      ← 口令原样
  IN : 代理 127.0.0.1:18081:bob:placeholder-pass 失败
  OUT: 代理 127.0.0.1:18081:bob:placeholder-pass 失败      ← 口令原样
  ```

- **失败场景**：存储层的错误文本里回显了**裸形态**的代理地址
  （`user:pass@host:port` / `host:port:user:pass`，这是 `internal/proxy.Normalize` 明确支持的写法之一）
  ⇒ 该代理口令**原样进** `ExpiryFailure.Reason` / `RefreshFailure.Reason` ⇒ 违反卡片「结果 1」与项目铁律。
- **归因**：**不是实现者跑偏**，而是卡片自身指定的口径留下的洞 ——
  `urlInTextRe` 要求 `scheme://`；`RedactSecrets` 的邮箱规则要求**字母顶级域**（`127.0.0.1` 匹配不上）
  ⇒ 两步都认不出裸形态。`proxyErrText` 的**第 1 步**（原始地址逐字替换）能挡住它，但那只在**代理错误路径**上、
  且需要先知道原始地址。
- **建议**：**不要在 X-12 里顺手改**（会让本卡的 diff 失控）；另开条目，把 `analyzeProxy` 已认得的**裸形态**
  也纳入 util 的自由文本扫描（仍放在 `internal/util`，**不许**在 `internal/pool` 里另写一份），
  并把 `internal/util/text_test.go` 的「代理 URL 里的口令」那一档补一条裸形态用例。

**I-2 · 同类口子没关：`internal/pool/quota.go:258` 的 `QuotaFailure.Reason` 仍**原样存 `err.Error()`**

- `internal/pool/quota.go:37-46` 的注释**至今**写着「⚠️ **本巡检器不做任何脱敏** —— 这里**原样**存 `err.Error()`」，
  并指向 M215；`internal/pool/quota.go:258` 就是 `Reason: err.Error()`。
- **失败场景**：额度巡检报告（`QuotaSweepReport.Failures`）与本卡刚收口的 expiry / refresh 报告是**同一类产品产物**
  （都进可观测链路）、**同一类凭据面**；存储层哪天把邮箱/DSN 口令写进错误文本 ⇒ 额度报告照样泄。
  ⇒ **同一张卡收口后，仓里出现了两种口径**（过期/续期=脱敏，额度=原样）。
- **归因**：卡片**没有列** quota.go ⇒ 不判本卡不达标；但按「收口」的标准，这是漏网。
- **建议**：另开条目，把 quota 这条一并过 `util.RedactText`（顺手把 `quota.go:37-46` 那段「不做脱敏」的注释改成与新行为一致）。

**I-3 · `releaseFailureReason` 里新加的脱敏**没有任何用例有牙**（护栏缺失）**

- 位置：`internal/pool/refresh.go:477-484`（`text = util.RedactText(err.Error())`）
- **实测**：把这一行改回 `text = err.Error()`（锚点唯一=1、编译过、sha1 逐字节还原一致）
  ⇒ **`go build ./... && go vet ./... && go test ./... -count=1` 依然全绿（FULL_EXIT=0）**。
- **原因**：
  - 现有两条新用例走的是 `refreshOne` 那条路 —— `releaseFailureReason` 的文本被**外层** `util.RedactText`
    （`refresh.go:231`）又抹了一遍 ⇒ 那道脱敏在这条路上是**冗余**的；
  - 而 `releaseClaims` 那条路（`internal/pool/expiry.go:318`、`internal/pool/refresh.go` 的 `releaseClaims`）
    **直接把 `releaseFailureReason` 的返回值写进报告**、**没有外层脱敏** ⇒ 那才是这行脱敏**唯一的防线**
    ⇒ 却**一个用例都没有**。
- **失败场景**：将来有人把 `refresh.go:480` 那行删掉（看起来是「重复脱敏」）⇒ 归还失败路径上的存储层错误文本
  **原样进报告** ⇒ 凭据泄漏，**而全量测试不会红**。
- **建议**：补一条走 `releaseClaims` 的用例（存储层的归还错误里带邮箱 / DSN 口令 ⇒ 断言 `Reason` 里没有）。
  顺带把 `refresh.go:480` 那行注释补一句「这条路径**没有**外层脱敏，这道是唯一的」。

#### Minor

- **m-1** · 报告 §六.3 写「`errors.Is(err, fs.ErrNotExist)` / `errors.As` 仍成立」——
  实测 **`errors.As(err, &*fs.PathError)` = false**（新错误链是 `fmt.wrapError → syscall.ENOENT`，不再是 `*fs.PathError`）。
  卡片只要求 `errors.Is` ⇒ **达标**；且仓库内无人依赖这个 `As`（已 grep `fs.PathError`：`cmd/regtest/manifest.go` 用的是另一处，与本卡无关）
  ⇒ 只是**报告措辞过强**。
- **m-2** · `openFileReason` 的**兜底分支**（错误不是 `*fs.PathError`）与 `err == nil` 分支**无用例**；
  且 `openFileReason(nil, p)` 返回 `nil` ⇒ 若将来有人把 `%w` 套在它的返回值上，会拼出
  `打开导入文件: %!w(<nil>)`（卡片点名要避免的形态）。当前唯一调用点有 `if err != nil` 守卫 ⇒ **不可达**。
  建议要么补用例，要么把签名改成不返回 `nil`。
- **m-3** · `internal/util/text_test.go:147` 的 `TestRedactText_SameAsProxyErrText` **近乎恒真**：
  `proxyErrText` 现在直接调 `RedactText` ⇒ 两者同源，除非 `proxyErrText` 自己变否则**不可能红**；
  而且它选的文本没有首尾空白 —— `proxyErrText` 结尾有 `strings.TrimSpace`、`RedactText` 没有
  ⇒ 两者口径其实**不完全一致**（带首尾空白时输出不同）。作为漂移护栏可接受，但报告 §3.1 说它
  「证明『同一份实现』不是空话」**过强**。
- **m-4** · 两条路径的 `Reason` 形态不一致（报告 §七.2 自陈）：`releaseClaims` 路径 `id=1` 保留；
  `refreshOne` 路径整串过 `RedactText` ⇒ `id=***`。卡片 §一.7 已判定「id 被抹成 `id=***` 是可接受的」⇒ **可接受**。
- **m-5** · 报告头部写「**BASE commit：`fade309`**」—— 派发提交是 `a371661`；`fade309` 是**开卡**那一提交（差一个提交）。
  评审包用的 BASE（`a371661`）才对 ⇒ 文档笔误。
- **m-6** · 分支已被 push（reflog：`3523b25 refs/remotes/origin/worktree-…@{1}: update by push`），而卡片写着「不许 push」。
  但其后的 `91d2ed5` 记录了「用户裁决(接受凭据风险直接推 GitHub)」⇒ **推 GitHub 是用户后来的授权**，
  且 `91d2ed5` 不在 X-12 的 diff 内 ⇒ **不计入本卡不达标**，仅作记录（无法从 reflog 判定那次 push 是实现者还是协调方做的）。

---

### 测试牙矩阵

> 「摘掉哪行会不会红」= 把**被测的那一行**改坏（去掉脱敏调用 / 换回原行为），这条用例会不会变红。
> 「恒真」= 该断言在「实现没做任何事」的情况下也会通过。

| # | 用例（文件:行） | 断言方向 | 改坏哪一行会变红（**实测**） | 有没有牙 | 恒真? |
|---|---|---|---|---|---|
| 1 | `internal/util/text_test.go:20` `TestRedactText_NeverEchoesCredential`（8 子用例） | **真实值不出现**（逐条核对：每个 `leak` 都**确实在输入里**） | 摘 `internal/util/text.go:55`（URL 那步）⇒ 红的是 `DSN 里的口令`、`代理_URL_里的口令`（**实测**）；摘 `text.go:56`（凭据词那步）⇒ 红的是 `邮箱`/`带标签的凭据`/`认证_scheme`/`cookie`/`JWT`（**实测**） | **有** | 否 |
| 2 | `internal/util/text_test.go:84` `TestRedactText_KeepsDiagnosis`（4 子用例） | **该保留的还在** | 它守的是「别过度脱敏」；改坏任一步只会让它更红或不变 | 有（反向牙） | 否 |
| 3 | `internal/util/text_test.go:123` `TestRedactText_EmptyString` | 该保留的还在 | 把 `text.go:51-53` 的空串分支去掉 ⇒ 红 | 有（弱） | 否 |
| 4 | `internal/util/text_test.go:133` `TestRedactText_NonCredentialTextUnchanged` | 该保留的还在（逐字相同） | 改坏任一步**不会**让它红（该文本本来就无凭据）⇒ 它是**过度脱敏护栏**，不是漏凭据护栏 | 有（反向牙） | 否 |
| 5 | `internal/util/text_test.go:147` `TestRedactText_SameAsProxyErrText` | 口径一致 | `proxyErrText` 与 `RedactText` 同源 ⇒ **摘掉 `RedactText` 的任何一行都不会让它红**；只有 `proxyErrText` 自己变才会红 | **几乎无** | **近乎恒真**（见 m-3） |
| 6 | `internal/pool/failure_text_test.go:61` `TestExpiryFailureReasonHasNoCredentials`（2 子用例） | **真实值不出现** + 该保留的还在 + `Failures[0].ID` 相等 | 摘 `expiry.go:177` 的 `util.RedactText` ⇒ **编译不过**（`util` import 变未使用）⇒ 属「假红」形态；换成 `err.Error()`（保留 import）即可证伪，**实测红**（`存储层的错误里有_DSN_口令`）。另外 `rep.Failed != 1` / `len(Failures) != 1` 两条前置断言保证**失败路径真被走到**（不是空跑） | **有** | 否 |
| 7 | `internal/pool/failure_text_test.go:126` `TestRefreshFailureReasonHasNoCredentials` | 真实值不出现（两个 leak）+ 两段诊断都在 + ID 相等 | 摘 `refresh.go:231` 的 `util.RedactText` ⇒ **实测红**（`Reason` 里留下 `leaky@example.invalid`）；但摘 `refresh.go:480`（`releaseFailureReason` 里那道）⇒ **实测全量仍绿** ⇒ **这条用例对 480 行没有牙** | 231 行**有**；480 行**无**（见 I-3） | 否 |
| 8 | `cmd/gateway/import_test.go:378` `TestImportMissingFileErrorHasNoPath` | 完整路径不在 + 邮箱不在 + 「打开导入文件」在 + `errors.Is(fs.ErrNotExist)` 成立 | 把 `cmd/gateway/import.go:83` 的 `return pe.Err` 改成 `return err` ⇒ **实测红**（错误文本含完整路径）；把 `import.go:48` 换回 `fmt.Errorf("打开导入文件: %w", err)` ⇒ 同样红 | **有** | 否 |

**恒真检查**：8 条用例里**没有**「断言 `***` 出现没出现」那种恒真断言；
全部是「真实值不出现」/「该保留的还在」/「ID 相等」/「错误分类仍成立」方向 ✔。
唯一的弱牙是 #5（近乎恒真，见 m-3）与 #7 对 `refresh.go:480` 那一行**无牙**（见 I-3）。

---

### 变异自证复核

**复核方法**：在**仓库外独占目录** `D:\lingoox_workspace\_x12rev\repo`（`git archive 3523b25` 铺出来）上，
用**字节级替换**做变异，**不用** `git checkout --` / `git restore`；还原 = 逐字节写回 + **sha1 校验**。

#### 报告里的 3 条 —— **全部属实**

| 报告的变异 | 锚点命中 | 编译 | 真红？（复核结果） | 还原 sha1 | 还原后全量 |
|---|---|---|---|---|---|
| M1 去掉 `RedactText` 的「URL 形状」那一步（`internal/util/text.go:55`） | **1** ✔ | 过 ✔（未使用的包级变量，Go 允许） | **真红** ✔ —— 红的正是 `TestRedactText_NeverEchoesCredential/DSN_里的口令`、`/代理_URL_里的口令`、`TestExpiryFailureReasonHasNoCredentials/存储层的错误里有_DSN_口令`，**与报告列的完全一致** | `f798b819…` → `f798b819…` ✔ | 全绿 ✔ |
| M2 去掉 `RedactText` 的「凭据词」那一步（`internal/util/text.go:56`） | **1** ✔ | 过 ✔ | **真红** ✔ —— 红的正是 `邮箱`/`带标签的凭据`/`认证_scheme`/`cookie`/`JWT` + `TestExpiryFailureReasonHasNoCredentials/存储层的错误里有邮箱` + `TestRefreshFailureReasonHasNoCredentials`，**与报告列的完全一致** | `f798b819…` → `f798b819…` ✔ | 全绿 ✔ |
| M3 让导入路径回到错误文本（`cmd/gateway/import.go:83`） | **1** ✔ | 过 ✔ | **真红** ✔ —— `TestImportMissingFileErrorHasNoPath` FAIL，错误文本 = `打开导入文件: open <完整路径>: …` | `18f43281…` → `18f43281…` ✔ | 全绿 ✔ |

- **「假红」检查**：三条的红都是**测试断言失败**（输出里是 `--- FAIL: TestXxx` + 断言消息），
  **不是** build error ⇒ **无假红** ✔
- **sha1 可复现**：我独立算出的 `internal/util/text.go` = `f798b819560692f9eac70011e31a8dcb4b88d154`、
  `cmd/gateway/import.go` = `18f432817e357cbbf03686375c81484916ea6225` —— **与报告写的 `sha_before` 逐字一致** ✔

#### 我补做的 3 条（供协调方参考，不是卡片必需项）

| 变异 | 编译 | 红？ | 结论 |
|---|---|---|---|
| M5 `internal/pool/refresh.go:231` 去掉 `util.RedactText` | 过 | **真红**（`TestRefreshFailureReasonHasNoCredentials` FAIL，`Reason` 里留下 `leaky@example.invalid`） | 该写入点**有牙** ✔ |
| M6 `internal/pool/refresh.go:480`（`releaseFailureReason` 里那道）去掉脱敏 | 过 | **全量仍绿（FULL_EXIT=0）** | **该行无护栏** ⇒ **I-3** |
| M4 `internal/pool/expiry.go:177` 去掉 `util.RedactText` | **编译不过**（`util` import 变未使用） | — | 这是**「假红」的一个反例**：expiry 那个写入点**不能**用「去掉调用」的方式证伪；换成 `err.Error()`（保留 import）即可证伪，与 M5 同形 ⇒ 该点**有牙**（用例 #6 已实测红） |

#### 还原纪律与最终态

- 所有变异都在**仓库外副本**上做；还原用**逐字节写回 + sha1 校验**（`sha_before == sha_after`）。
- 结束时用 `git archive 3523b25` **整棵重铺**副本，并核对 4 个关键文件 sha1：
  `internal/util/text.go` = `f798b819…`、`cmd/gateway/import.go` = `18f43281…`、
  `internal/pool/refresh.go` = `60d1b89e…`、`internal/pool/expiry.go` = `5b7d9dfb…` ⇒ 与变异前一致 ✔
- 随后 `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全量绿（32 包 ok，FULL_EXIT=0）** ✔
- 探针文件（`zz_probe_x12_test.go` × 2）**用完即删**，副本里已无残留 ✔

#### ⚠️ 一个**工具坑**（给以后做变异自证的人）

在 **Windows** 上用 Python `subprocess(shell=True)` 跑 `go test -run 'A|B'` 时，
单引号**不是 `cmd.exe` 的引号** ⇒ `|` 被当成**管道** ⇒ 退出码 255、输出为空 ⇒ **会拿到「假红」**。
我第一轮跑 M1/M2 就是这样拿到 255 的（后来发现是 M1 的还原脚本没生效，把两条变异叠在了一起，
才多出两条 DSN 用例的红；**单独跑 M2 后与报告完全一致**）。
⇒ 变异脚本要么放在 bash 里跑，要么把 `|` 换成别的写法，**否则「红」可能是假的**。

---

### 越界检查

| 项 | 结论 | 证据 |
|---|---|---|
| `internal/cliconf` | **未碰** ✔ | `git diff --name-only a371661..3523b25` 里无 `cliconf` |
| `util.RedactProxy` / `HasProxyCredentials` / `RedactProxyCredentials` 的既有语义与既有用例 | **一字未改** ✔ | `internal/util/redact.go` 与 `internal/util/secrets.go` **都不在 diff 里** |
| 掩码标记字面量 `xxxxx` | **未改** ✔ | 同上；新代码只是**复用**，没有改标记 |
| M730（上游示例 URL 可读性回退） | **未顺手改** ✔ | `redact.go`/`secrets.go` 未动。**但**：`RedactText` 复用「URL 步 + 凭据词步」⇒ M730 那个形态在**新入口**上同样会出现（实测 `postgres://user:placeholder-pass@db.example.invalid/app` → `postgres://user:***/app`，**host 也被吃掉**）。这是**复用既有语义**的必然结果，**不是**改动 M730；按裁定本卡不许改，我也没要求改。⇒ **记一条给整枝评审 / P5-3 解冻后统一处理** |
| P5-3 的 F13（DSN 片段之后的凭据泄漏） | **未碰** ✔ | `internal/pool/postgres`、`internal/pgdsn` 均不在 diff 里 |
| 卡片 frontmatter | **未改** ✔ | `docs/orchestration/tasks/X-12.md` 不在 diff 里 |
| 转发 / 调用点（imgapi） | **未删、未改** ✔ | `git diff -- internal/imgapi/` 去掉注释行后零命中 |
| `internal/util` 仍是 stdlib-only 叶子包 / 不成环 | **成立** ✔ | `grep -rn gptrgtry internal/util/*.go`（排除 `_test`）零命中；`internal/pool` 早已 import `internal/util` |
| 真实凭据 | **无** ✔ | diff 里全是占位值：`leaky@example.invalid` / `placeholder-pass` / `old-access-token` / `x12-*.example.invalid` / 假 JWT `eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc123`；`grep` 真实域名（gmail/qq/outlook/hotmail/163）、`sk-*`、真 JWT 均无命中 |
| 测试离线 | **成立** ✔ | 新增用例不发网络请求（假存储层 / 假续期器 / 本地 `t.TempDir()`）；跑测试前显式 unset 4 个 `OPENAI_*` |
| 提交纪律 | **基本合规** ✔ | 2 个提交；作者 `lingoox <作者邮箱见提交元数据>`；都带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`；diff 只含 12 个文件（显式 pathspec，无 `git add -A` / `commit -a` / `--amend` / `reset` 痕迹）。**push**：事后由用户授权（见 m-6） |

---

### 关于「工作区被改动」的如实说明（协调方要求单列一节）

**事实：本次评审没有改动工作区的任何文件。**

- 我对**工作区**只做过**读**操作（`Read` / `Grep` / `git log` / `git status` / `git diff` / `git diff --name-only` / `ls`）。
- 我的**全部写入**都落在仓库外的独占副本 `D:\lingoox_workspace\_x12rev\` 下：
  `repo/`（`git archive 3523b25` 铺出来的拷贝）、`mutate_review.py`、两个探针 `zz_probe_x12_test.go`。
  我**没有**执行过任何针对工作区路径的写脚本，**也没有**在本次评审里启动过任何子代理。
- 评审结束时 `git status` 显示工作区有 **11 个**文件被改动（协调方列了 10 个，另加
  `internal/sentinel/testdata/sentinel_20260810913b.json`），mtime 集中在 **16:42:35**（该 json 是 **16:45:16**），
  内容是「全仓批量脱敏」（真实邮箱 → `lingoox@users.noreply.github.com`、真实出口 IP → `203.0.113.x`、
  真实 session id → 全零 UUID、真实 auth code → 占位）。
  **这些改动不是本评审产生的**；按 mtime 看是评审期间由**别的执行者**（并行会话 / 另一个 agent）写入的。
- **事后追认（本评审写这份报告时状态又变了）**：那些改动随后被**别的会话**提交为
  `960de0d chore(public): 脱敏 —— 仓库准备转公开`（作者 `lingoox <作者邮箱见提交元数据>`，
  `Co-Authored-By: Claude Opus 4.8 (1M context)`；提交信息里还提到用 `gptimg2/tools/redact.py`
  重新加密了 sentinel fixture 的 requirements），并另有 `.git-rewrite/`（历史改写在跑）。
  ⇒ 进一步佐证：**这不是本评审做的**（本评审的提交信息署名是 `Claude Code`，
  且本评审**没有**任何提交）。该提交**不在 X-12 的评审范围**（本评审范围固定为 `a371661..3523b25`），
  本评审**也没有**在 `960de0d` 上重跑验收。
- 我**没有**做过的其它越界动作，逐条列出：
  - 没有提交任何东西（`3523b25` 之后工作区历史里只有协调方的 `91d2ed5`）；
  - 没有改 HEAD / 分支 / 索引 / 卡片 frontmatter；
  - 没有 push；没有改写 git 历史；没有用过 `--amend` / `git reset`；
  - 还原变异**没有**用 `git checkout --` / `git restore`（全部是逐字节写回 + sha1 校验）；
  - 没有碰 `internal/cliconf`、没有改掩码标记 `xxxxx`、没有动 M730 / F13；
  - 没有删 imgapi 的转发、没有改调用点；
  - 没有把探针文件留在仓库里（探针只在仓库外副本，已删）。

**评审意见（与协调方的三条理由一致，但处理方式应不同）**：那 10(11) 个文件里的改动**本身是错的**
（历史归档记录 `P3-13-task1-review.md` / `X-11.md` 不该被改；`P0-8.md` 里的实测表不该被改；
`X-12.md` 的作者身份应与仓库 `git config user.email` 的现值一致）。
但**不该在一次任务评审里顺手做** —— 正确做法是**另开一张卡**，把「仓库里出现过的真实邮箱 / 出口 IP /
session id / auth code 要不要占位化（含**历史归档要不要改**的裁决）」作为一个**明确范围**来做，
而不是在评审过程中批量替换。⇒ 建议协调方按原计划**逐字节还原**（`git show HEAD:<path>` 写回 + sha1 校验），
然后另开卡处理。

---

### 结论

**通过（带保留意见）。**

- M347 / M564 / M729 三项的「结果（完成的定义）」**全部 ADDRESSED**（M347 在**卡片指定的口径内**达成，
  残留的裸形态代理地址见 I-1）。
- 验收命令（`go build` / `go vet` / `go test ./... -count=1`，`OPENAI_*` 已 unset）**全绿**（仓库外干净拷贝实测）。
- 报告里的 **3 条变异自证全部属实**（锚点唯一、编译过、**真红**、sha1 还原一致、还原后全量绿），**无假红**。
- **无越界**：cliconf / `RedactProxy` 语义 / 掩码标记 `xxxxx` / M730 / F13 / 卡片 frontmatter / imgapi 转发与调用点，全部未动。
- **未修的发现**（都**不需要**在本卡里改，建议记账本另开）：
  - **I-1** 裸形态代理地址（`user:pass@host:port` / `host:port:user:pass`）的口令过 `RedactText` **仍在**
    —— 卡片自身指定的口径留下的洞，实现者未跑偏；
  - **I-2** `internal/pool/quota.go:258` 的 `QuotaFailure.Reason` 仍原样存 `err.Error()`，注释仍写「不做脱敏」；
  - **I-3** `internal/pool/refresh.go:480`（`releaseFailureReason` 里那道脱敏）**没有任何用例有牙**
    —— 实测把它删掉，**全量测试依然全绿**；
  - **m-1** 报告 §六.3「`errors.As` 仍成立」措辞过强（实测 `As(*fs.PathError)` = false；卡片只要求 `errors.Is`）；
  - **m-2** `openFileReason` 的兜底分支 / `nil` 分支无用例，`%!w(<nil>)` 形态不可达但留着隐患；
  - **m-3** `TestRedactText_SameAsProxyErrText` 近乎恒真，且 `proxyErrText` 有 `TrimSpace`、`RedactText` 没有 ⇒ 口径并不完全一致；
  - **m-4** 两条路径的 `Reason` 形态不一致（卡片已判定可接受）；
  - **m-5** 报告头部 BASE 写成 `fade309`（应为 `a371661`）；
  - **m-6** 分支事后被 push（用户后续授权，另行记录）。
