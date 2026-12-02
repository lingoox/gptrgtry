# P3-5 · Task 2「批量导入器」实施报告

> 实施者：Task 2 实施者（Claude Code）
> 日期：2026-12-02
> 状态：**DONE_WITH_CONCERNS**（实现与验收全绿；有 3 处与方案文字的差异与 2 处风险，已在 §六 逐条列出，等协调方裁定）

---

## 一、结论摘要

| 项 | 结果 |
|---|---|
| 新增文件 | `internal/pool/import.go`（生产代码）、`internal/pool/import_test.go`（测试） |
| 改动文件 | **无**（未碰 `internal/pool/sqlite/sqlite.go`、未碰 `internal/proxy` 任何文件） |
| 测试条数 | 方案要求的 T2.1~T2.23 共 **23 条** + 实施时自加的 **2 条**硬约束守卫（§五 末尾说明） |
| 变异自证 | M3~M15 共 **13 条**，逐条红/绿证据见 §四 |
| 验收命令 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿** |
| import 边界 | `internal/pool` 生产代码只 import `internal/browserfp` + `internal/util`；`internal/proxy` 不 import `internal/pool`（`go list -deps` 已核） |
| 离线 | 全部测试用假分配器替身，**没有任何测试发过网络请求**（连 `httptest` 都不需要） |

---

## 二、改了哪些文件、每一处改动的**为什么**

### 2.1 `internal/pool/import.go`（新增，package `pool`）

方案 §4.1 已给出参考实现；本实施**按方案照抄 API 全文**（导出面一字不差），只在**注释**上按本仓库风格重写（中文、说「为什么」）。落地的东西：

| 导出物 | 为什么有它 |
|---|---|
| `ImportRecord` | JSONL 一行的结构（L1：字段名固定 `email`/`access_token`/`refresh_token`/`device_id`/`fingerprint_id`/`proxy_url`/`proxy_identity`）。**里面带凭据**，所以解析失败时绝不能把原始行拼进错误文本。 |
| `ProxyAllocator` | 代理绑定的注入点（L3）：接口方法**只用基本类型** `(ctx, email) (string, string, error)` ⇒ `internal/proxy` 侧的实现**不需要 import `internal/pool`** 就能满足它（Go 的结构化接口）⇒ 两边都不新增 import 边。 |
| `ImportOptions` | 两个可注入点：`UUID`（生成 `device_id`/`session_id`，测试用替身）与 `Templates`（模板候选，nil = `browserfp.Templates()`）。零值即可用。 |
| `ImportResult` | `Imported`（写了几条）+ `IDs`（写入顺序的账号 id）。 |
| `Importer` / `NewImporter(store, allocator, opts)` | 导入器本体。 |
| `(*Importer).Import(ctx, r) (ImportResult, error)` | 吃 `io.Reader`（L16：库只吃 `io.Reader` ⇒ 它自己永远碰不到磁盘上的文件 ⇒「文件本身不入库」由结构保证）。 |

流程（§三，顺序**不可颠倒**）：

```
读 JSONL ──► 逐条 prepare(模板 id / 设备 id / 会话 id / 代理绑定) ──► 批内重复预检 ──► 一个事务批量写
              ▲(可能探活:有网络)                    ▲(事务之外 —— 绝不放进事务,M91)
```

- **`parseRecords`**：`bufio.Scanner` 逐行读，单行上限 1MB（够放一个账号，又不至于让恶意行吃光内存）；空行跳过（不算一条记录）；JSON 解析失败时**只报行号**，不用 `err` 的文本（json 的报错可能带上原始片段）。
- **`prepare`**：算模板 id（记录给了就校验存在，没给就按**批次内序号轮询** `browserfp.Templates()[i % len]`——轮询比随机均衡且可复现）、设备 id（记录给了就用，没给就 `util.NewUUID()`）、会话 id（**永远新生成**且必须与设备 id 不同）、代理绑定（记录手工指定就用它，否则向分配器要）。
- **`newSessionID`**：生成后与 `device_id` 比较，相同就再生成，最多 5 次（L7 / P3-2-D3）。
- **`checkBatchDuplicates`**：批内 `device_id` / `session_id` 唯一性预检，错误文本**同时给出两条的行号**（L8）——数据库的 UNIQUE 也能兜住，但那只说「哪一列撞了」，不说「和第几行撞的」。
- **`Import`**：prepare 全部在**事务之外**（L11：`Allocate` 可能探活要走网络，事务里绝不能有网络调用）；批内预检之后**开一个事务**写完全部（L10：任一条失败 ⇒ 全批回滚，不留半批状态）。

### 2.2 `internal/pool/import_test.go`（新增，**包名 `pool_test`**）

- ⚠️ 必须是 `pool_test`：`internal/pool/sqlite` 依赖 `internal/pool`，同包测试再 import sqlite 会 **import cycle**；而 `package pool_test` import `internal/proxy` **不产生循环**（`internal/proxy` 不 import `internal/pool`）。
- **跨包编译期断言**（账本 **M152**）写在文件顶部：

  ```go
  var (
      _ pool.ProxyAllocator = (*proxy.EmailAllocator)(nil)
      _ pool.ProxyAllocator = (*proxy.PoolAllocator)(nil)
  )
  ```

  `internal/proxy/alloc.go` 里那份**镜像**接口只能锁住 proxy 侧的签名，锁不住 pool 侧；这里才是真正的跨包护栏——少一个方法或改了参数类型，`go build` 立刻红。**本轮没有改动 proxy 侧**，该断言当场就通过（绿灯 = 两侧签名当前一致）。

### 2.3 没有改的东西（按硬性约束）

- `internal/pool/sqlite/sqlite.go`（Task 1 改过）—— **未碰**。
- `internal/proxy/**`（Task 1 产物）—— **未碰**。
- `pool.Store` 接口 —— 未改（导入只用已有的 `InsertAccount` / `WithTx`）。
- 账号表结构 —— 未加 `exit_ip`（L15），未加任何新列。

---

## 三、每条测试：**测试名 + 断言的是什么**

方案 §五 给的是「测试名 + 断言什么」，**测试代码全部由本实施自己写**。下面逐条列出断言内容（含方案未写明、但实现里必须体现的细节）。

### 方案要求的 23 条（T2.1~T2.23）

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T2.1 | `TestImport_InitialStateIsFresh` | 导入 1 条 ⇒ 库里那条：`Status == pool.StatusFresh`、`StatusUntil.IsZero()`（存 NULL）、`UsedCount == 0`、`ForbiddenCount == 0`、`ImageRemaining == nil`（额度**未知**不是 0）。 |
| T2.2 | `TestImport_SessionIDDiffersFromDeviceID` | 注入固定序列的 uuid 生成器 ⇒ 落库 `device_id` = 第 1 个值、`session_id` = 第 3 个值，且**两者不相等**。⚠️ 生成器的形状被刻意设计过（见 §六-1）：前两次吐同一个值、第三次才吐另一个值。 |
| T2.3 | `TestImport_SessionIDAlwaysEqual_FailsAndWritesNothing` | 生成器永远吐同一个值 ⇒ 导入**报错**（文案含「会话 id」），且 `ListAccounts` **为空**（失败发生在写库之前）。 |
| T2.4 | `TestImport_DeviceIDUniquePerAccount` | 默认生成器（真 `util.NewUUID`）⇒ 两条记录的 `device_id` 不同，且都非空串。 |
| T2.5 | `TestImport_SessionIDUniquePerAccount` | 两条记录的 `session_id` 不同，且都非空串。 |
| T2.6 | `TestImport_TemplateRoundRobin` | 3 条记录都没给 `fingerprint_id` ⇒ 落库的模板 id **依次**是 `browserfp.Templates()[0].ID / [1].ID / [2].ID`（断言「依次」，不是「随便三条」—— 轮询的意义就是可复现）。 |
| T2.7 | `TestImport_RecordFingerprintIDHonored` | 记录给 `fingerprint_id: 5` ⇒ 落库是 **5**（不是轮询结果）。 |
| T2.8 | `TestImport_UnknownFingerprintIDRejected` | 记录给 `fingerprint_id: 999` ⇒ 报错**同时含 `999` 与「不存在」**，且 `ListAccounts` **为空**。 |
| T2.9 | `TestImport_RecordDeviceIDHonored` | 记录给 `device_id: "fixed-device-1"` ⇒ 落库就是这个值。 |
| T2.10 | `TestImport_UsesAllocatorForProxy` | 假分配器返回 `("http://proxy.local:8080", "acct-xyz")` ⇒ 分配器被调 **1** 次，落库的 `proxy_url` / `proxy_identity` 就是它们。 |
| T2.11 | `TestImport_RecordProxyOverridesAllocator` | 记录里带了 `proxy_url` + `proxy_identity` ⇒ **分配器调用次数 == 0**，落库用的是记录里的那两个值。 |
| T2.12 | `TestImport_AllocatorFailureAbortsEverything` | 分配器返回错误 ⇒ 导入报错（文案含「分配代理失败」），且 `ListAccounts` **为空**。 |
| T2.13 | `TestImport_DuplicateEmailInDB_RollsBackWholeBatch` | 先插一条邮箱 X ⇒ 再导入 2 条：**第 1 条是别的邮箱**（会被写进事务）、**第 2 条才是 X** ⇒ 报错含「邮箱已存在」**且含「第 2 条」**（失败点指向正确的那条记录），且 `ListAccounts` **数量与导入前相同**、**库里没有第 1 条那个邮箱**（第 1 条也被回滚）。⚠️ 修复轮 1 改过：重复邮箱在**第一条**时「数量不变」这条断言**恒真**（账本 M175）。 |
| T2.14 | `TestImport_DuplicateDeviceInBatch_NamesBothLines` | 两条记录给了同一个 `device_id` ⇒ 报错文本**同时含「第 1 条」与「第 2 条」**且含「设备 id」，且什么都没写。 |
| T2.15 | `TestImport_DuplicateSessionInBatch_NamesBothLines` | 同上（会话 id 撞车）：报错文本同时含两条行号，且含「会话 id」。⚠️ 会话 id 永远新生成，所以要让它撞车得注入「设备 id 各不相同、会话 id 却重复」的生成器（`dev-1, sess-1, dev-2, sess-1`）。 |
| T2.16 | `TestImport_MalformedJSONLine_ReportsLineNumber` | 第 2 行是垃圾 ⇒ 报错含「第 2 行」，且**不含**那一行的原文（原文里可能有 access_token）。 |
| T2.17 | `TestImport_MissingEmail_ReportsLineNumber` | 记录没有邮箱 ⇒ 报错含「第 1 条」与「缺少邮箱」。 |
| T2.18 | `TestImport_ErrorTextNeverContainsCredentials` | 两个子用例：`解析失败`（坏 JSON 行里带着邮箱与 token）与 `准备失败`（合法 JSON 但模板 999 不存在）⇒ 两种错误文本里**既不含邮箱、也不含 access token、也不含 refresh token**。⚠️ 它守的是「**别回显**」，**不是**「收到了」⇒ JSON tag 拼错它抓不住（账本 M189）。 |
| T2.19 | `TestImport_EmptyInput_Errors` | 空输入 ⇒ 报错，且什么都没写。 |
| T2.20 | `TestImport_BlankLinesSkipped` | 文件里有空行与全空格行 ⇒ 空行**不算记录**（`Imported == 2`，库里 2 条）。 |
| T2.21 | `TestImport_ResultReportsIDs` | `Imported == n`，`IDs` 长度 n 且**互不相同**，每个 id 都能 `GetAccount` 取回来且 `a.ID == id`。 |
| T2.22 | `TestImport_StoredIdentityResolvesTemplate` | 导入后取账号调 `Identity()` ⇒ `Identity().Template.ID == 落库的 fingerprint_id`，且模板的 `Name` 与 `browserfp.TemplateByID(5)` 一致；`Identity()` 的设备/会话 id 与落库一致。 |
| T2.23 | `TestImport_DefaultAllocatorNil_IsRejected` | 分配器为 nil 且记录没给 `proxy_url` ⇒ 报错含「没有代理绑定」，且什么都没写。 |

### 方案外自加的 2 条（硬约束的自动化守卫）

| 测试名 | 断言的是什么 | 为什么加 |
|---|---|---|
| `TestImport_ProxyAllocationHappensOutsideTransaction` | 分配器被调用时**不在事务里**（用一个只重写 `WithTx` 的 Store 包装记录事务边界）。 | **L11**「代理分配全部在事务之外」此前**没有任何自动化守卫**——只有注释里的承诺。同源于账本 M163 的判断：*注释里的承诺不能只靠人读*。 |
| `TestImport_UsesExactlyOneTransaction` | 整批导入只开 **1** 个事务（`WithTx` 调用次数 == 1）。 | **L10**「整批一个事务」同上。每条记录开一个事务 = 半批状态可见，正是「要么全进要么全不进」要防的东西。 |

### 修复轮 1 新增的 3 条

| 测试名 | 断言的是什么 | 为什么加 |
|---|---|---|
| T2.26 `TestImport_PersistsCredentials` | 导入**两条带不同值**的记录（`test-access-token-A/B`、`test-refresh-token-A/B`）⇒ **按邮箱分别**断言落库的 `AccessToken` / `RefreshToken` 等于各自输入值（**等值**，不是「非空」）。 | 方案 §五 补的 T2.26（账本 M176）：导入器唯一的业务载荷就是凭据，此前**零断言**。⚠️ 必须是**两条不同的值** ⇒ 才排得掉「写死常量」（账本 M189）。 |
| T2.27 `TestImport_FirstLineBOMIsTolerated` | 两个子用例：① 首行带 UTF-8 BOM ⇒ 导入**成功**、落库 1 条，且**内容正确**（邮箱、设备 id、会话 id 都对）；② **中间行带 BOM ⇒ 必须报错**（含「第 2 行」「不是合法的 JSON」），不许把它也剥掉。 | 实施者自加：给 M179 的修复装上自动化守卫（账本 M191 的边界、M192 的内容断言）。 |
| T2.28 `TestImport_OversizedLineReportsLineNumber` | 单行 >1MB ⇒ 报错含「第 2 行」与「读取导入文件」，且库里为空。⚠️ **行号算术要真的对**（`line+1` 写成 `line` 必须变红，账本 M192）。 | 实施者自加：给 M178 的修复装上自动化守卫。 |

这两条守卫（T2.24 / T2.25）**有牙**（自证见 §四-末尾的**两个最小变异**：R5 只红 T2.24、R6 只红 T2.25 —— 各自守一条，互补）。
⚠️ 初版报告在这里贴的是「两条一起红」，评审者复现不出来 ⇒ 已按账本 **M180** 改成两个最小形态（修复轮 1 §六）。

---

## 四、变异自证（M3~M15，逐条证据）

做法（临时脚本，**用完即删、未提交**）：把 `internal/pool/import.go` 复制一份 pristine 到临时目录 → 用脚本按方案 §六 的描述**精确替换**代码片段 → 跑目标测试 → **还原**（`cp` 回 pristine）→ 再跑一次确认变绿。

> ⚠️ **还原方式与方案写的不同**：方案 Step 5 写「跑完 `git checkout -- internal/pool/import.go` 还原」——但本轮 `import.go` 是**尚未入库的新文件**（Step 7 才提交），`git checkout --` 对未跟踪文件是**空操作** ⇒ 实际用 pristine 副本 `cp` 还原，并用 `md5sum` 校验一致（还原后 `b304d6e0b792eff9722ade74770a5e21`，与 pristine 相同）。

### M3 · `newSessionID` 去掉「与 device id 比较」

- **怎么改的**：`if s != "" && s != deviceID {` ⇒ `if s != "" {`（直接返回第一次生成的值）。
- **红**：T2.2
  ```
      import_test.go:278: SessionID = "same-value", 期望 "second-value"
      import_test.go:281: SessionID 与 DeviceID 相同("same-value")—— 会话 id 必须与设备 id 不同
  --- FAIL: TestImport_SessionIDDiffersFromDeviceID (0.05s)
  FAIL	gptrgtry/internal/pool	0.247s
  ```
- **红因**：`session_id == device_id` —— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.275s` ✅ 绿。

### M4 · 连续相同时不报错，直接返回最后一个候选

- **怎么改的**：整个循环改成「记下最后一个非空候选，循环完直接返回它」，删掉那句 `连续 %d 次生成的会话 id 都与设备 id 相同` 的报错。
- **红**：T2.3
  ```
      import_test.go:300: 导入应当失败(会话 id 与设备 id 永远相同), 却成功了
  --- FAIL: TestImport_SessionIDAlwaysEqual_FailsAndWritesNothing (0.02s)
  FAIL	gptrgtry/internal/pool	0.206s
  ```
- **红因**：不再报错，且会话 id 与设备 id 相同 —— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.267s` ✅ 绿。

### M5 · 模板轮询改成「永远取第一条」

- **怎么改的**：`fpID = tpls[idx%len(tpls)].ID` ⇒ `fpID = tpls[0].ID`。
- **红**：T2.6
  ```
      import_test.go:401: 第 2 条的 fingerprint_id = 1, 期望 2
      import_test.go:401: 第 3 条的 fingerprint_id = 1, 期望 3
  --- FAIL: TestImport_TemplateRoundRobin (0.06s)
  FAIL	gptrgtry/internal/pool	0.311s
  ```
- **红因**：第 2、3 条的模板 id 不再是 `Templates()[1]`/`[2]` —— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.277s` ✅ 绿。

### M6 · 忽略记录里的 `fingerprint_id`（总是轮询）

- **怎么改的**：`if fpID == 0 {` ⇒ `if true {`（记录里给的模板 id 被轮询结果覆盖）。
- **红**：T2.7
  ```
      import_test.go:426: FingerprintID = 1, 期望 5(记录里指定的)
  --- FAIL: TestImport_RecordFingerprintIDHonored (0.06s)
  FAIL	gptrgtry/internal/pool	0.271s
  ```
- **红因**：落库的模板 id 不是 5 —— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.288s` ✅ 绿。

### M7 · 忽略记录里的 `device_id`（总是新生成）

- **怎么改的**：`deviceID := strings.TrimSpace(p.rec.DeviceID); if deviceID == "" { deviceID = im.newUUID() ... }` ⇒ `deviceID := im.newUUID()`。
- **红**：T2.9
  ```
      import_test.go:479: DeviceID = "7875904b-59e8-42d7-b9a9-42fce6a1bbe2", 期望 "fixed-device-1"
  --- FAIL: TestImport_RecordDeviceIDHonored (0.06s)
  FAIL	gptrgtry/internal/pool	0.272s
  ```
- **红因**：落库的不是 `fixed-device-1` —— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.262s` ✅ 绿。

### M8 · 即使记录里带了 `proxy_url` 也去调分配器

- **怎么改的**：`if proxyURL == "" {` ⇒ `if true {`。
- **红**：T2.11
  ```
      import_test.go:536: 分配器被调用 1 次, 期望 0(记录里已经给了代理绑定)
      import_test.go:546: ProxyURL = "http://proxy.local:8080", 期望记录里给的值
      import_test.go:549: ProxyIdentity = "acct-xyz", 期望 "acct-record"
  --- FAIL: TestImport_RecordProxyOverridesAllocator (0.02s)
  FAIL	gptrgtry/internal/pool	0.225s
  ```
- **红因**：分配器调用次数变成 1（且落库被覆盖成分配器的值）—— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.216s` ✅ 绿。

### M9 · 吞掉分配器的错误（用空 url 继续往下走）

- **怎么改的**：`Allocate` 出错时把 `err` 吞掉、`u, id = "", ""`，继续往下走。
- **红**：T2.12
  ```
      import_test.go:566: 导入应当失败(分配器报错), 却成功了
  --- FAIL: TestImport_AllocatorFailureAbortsEverything (0.02s)
  FAIL	gptrgtry/internal/pool	0.210s
  ```
- **红因**：不再报错（并且有账号被写进去了）—— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.193s` ✅ 绿。

### M10 · 去掉批内重复预检 `checkBatchDuplicates`

- **怎么改的**：删掉 `Import` 里那段 `if err := checkBatchDuplicates(items); err != nil { return ImportResult{}, err }`。
- **红**：T2.14 + T2.15
  ```
      import_test.go:640: 错误文本 = "第 2 条记录写入失败: 设备 id 已被占用", 期望同时含「第 1 条」与「第 2 条」
  --- FAIL: TestImport_DuplicateDeviceInBatch_NamesBothLines (0.06s)
      import_test.go:681: 错误文本 = "第 2 条记录写入失败: 会话 id 已被占用", 期望同时含「第 1 条」与「第 2 条」
  --- FAIL: TestImport_DuplicateSessionInBatch_NamesBothLines (0.06s)
  FAIL	gptrgtry/internal/pool	0.337s
  ```
- **红因**：错误文本从「第 N 条与第 M 条…」变成数据库的 `设备 id 已被占用` / `会话 id 已被占用`。
  ⚠️ **与方案表的措辞有一处出入**（见 §六-3）：方案写「**行号消失**」，实测是「**先撞的那条的行号消失**」—— 失败行自己的行号仍在（「第 2 条记录写入失败」是导入器的包裹文案），消失的是**与它相撞的那一条**的行号。测试断言的是「同时含两条行号」，照样红。
- **还原后**：`ok  gptrgtry/internal/pool  0.320s` ✅ 绿。

### M11 · `WithTx` 的回调里忽略 `InsertAccount` 的错误并继续

- **怎么改的**：`if err != nil { return fmt.Errorf(...) }` ⇒ `if err != nil { continue }`。
- **红**：T2.13
  ```
      import_test.go:607: 导入应当失败(邮箱已存在), 却成功了
  --- FAIL: TestImport_DuplicateEmailInDB_RollsBackWholeBatch (0.06s)
  FAIL	gptrgtry/internal/pool	0.269s
  ```
- **红因**：半批状态 —— 邮箱那条没写进去，但**另一条写进去了**（且导入还「成功」了）—— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.270s` ✅ 绿。

### M12 · 导入时把 `status` 写成 `in_use`

- **怎么改的**：`Status: StatusFresh,` ⇒ `Status: StatusInUse,`。
- **红**：T2.1
  ```
      import_test.go:220: Status = "in_use", 期望 "fresh"
  --- FAIL: TestImport_InitialStateIsFresh (0.06s)
  FAIL	gptrgtry/internal/pool	0.298s
  ```
- **红因**：`status` 不是 `fresh` —— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.218s` ✅ 绿。

### M13 · 导入时把 `used_count` 写成 1

- **怎么改的**：`Account{…}` 里加 `UsedCount: 1,`。
- **红**：T2.1
  ```
      import_test.go:226: UsedCount = 1, 期望 0
  --- FAIL: TestImport_InitialStateIsFresh (0.06s)
  FAIL	gptrgtry/internal/pool	0.272s
  ```
- **红因**：`used_count != 0` —— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.261s` ✅ 绿。

### M14 · 解析失败时把原始行内容拼进错误文本

- **怎么改的**：`fmt.Errorf("第 %d 行不是合法的 JSON", line)` ⇒ `fmt.Errorf("第 %d 行不是合法的 JSON: %s", line, text)`。
- **红**：T2.16 + T2.18
  ```
      import_test.go:718: 错误文本 = "第 2 行不是合法的 JSON: <<<not-json-at-all>>>", 不该含那一行的原文
  --- FAIL: TestImport_MalformedJSONLine_ReportsLineNumber (0.02s)
      import_test.go:785: 错误文本里出现了邮箱: "第 1 行不是合法的 JSON: {\"email\":\"leaky@example.invalid\",\"access_token\":\"SUPER-SECRET-TOKEN\""
      import_test.go:788: 错误文本里出现了 token: "第 1 行不是合法的 JSON: {\"email\":\"leaky@example.invalid\",\"access_token\":\"SUPER-SECRET-TOKEN\""
  --- FAIL: TestImport_ErrorTextNeverContainsCredentials (0.03s)
  FAIL	gptrgtry/internal/pool	0.247s
  ```
- **红因**：错误文本里出现了那一行的原文（含 token 与邮箱）—— 与方案表一致。
- **还原后**：`ok  gptrgtry/internal/pool  0.351s` ✅ 绿。

### M15 · 去掉空行过滤（空行当成一条记录）

- **怎么改的**：删掉 `if text == "" { continue }`。
- **红**：T2.20
  ```
      import_test.go:831: 导入: 第 1 行不是合法的 JSON
  --- FAIL: TestImport_BlankLinesSkipped (0.06s)
  FAIL	gptrgtry/internal/pool	0.284s
  ```
- **红因**：⚠️ **与方案表写的红因不同**（见 §六-4）：方案预期是「`Imported` 多了 1，或报『缺少邮箱』」，实测是**空行在 JSON 解析那一步就炸了**（空串不是合法 JSON）⇒ 报「第 1 行不是合法的 JSON」。仍然是红、仍然说明「空行被当成记录」这个缺陷，只是拦在更早的一步。
- **还原后**：`ok  gptrgtry/internal/pool  0.218s` ✅ 绿。

### 额外：方案外自加的 2 条守卫也有牙

> ⚠️ **本节证据在修复轮 1 被改过**（账本 **M180**）：初版贴的是「把 prepare 挪进事务 ⇒ **两条一起红**、`WithTx` 被调用 2 次」，
> 评审者按**最小形态**（prepare 挪进**同一个** `WithTx`）复现 ⇒ **只有 T2.24 红**，T2.25 仍绿
> ⇒ 那条证据**不可复现**。下面是**两个各守一条**的最小变异，可复现。

**最小形态 A · prepare 挪进同一个 `WithTx`**（改动：`Import` 里 prepare 循环移进写库那个 `WithTx` 的回调里，`WithTx` 仍然只开一次）：

```
    import_test.go:147: 分配器是在事务里被调用的 —— 探活(网络)绝不能进事务(_txlock=immediate 会长时间持写锁)
--- FAIL: TestImport_ProxyAllocationHappensOutsideTransaction (0.05s)
--- 还原后 ---
ok  	gptrgtry/internal/pool	0.275s
```

⇒ **只有 T2.24 红**（`WithTx` 仍只开 1 次 ⇒ T2.25 绿）—— 与评审者的复现一致。

**最小形态 B · 每条记录各开一个事务**（改动：写库循环里每条记录单独 `WithTx` 一次；prepare 仍在事务外）：

```
    import_test.go:186: WithTx 被调用 3 次, 期望 1(整批一个事务)
--- FAIL: TestImport_UsesExactlyOneTransaction (0.06s)
--- 还原后 ---
ok  	gptrgtry/internal/pool	0.333s
```

⇒ **只有 T2.25 红**（prepare 仍在事务外 ⇒ T2.24 绿）。

**结论**：两条守卫**各自有效、互补** —— T2.24 守 L11（网络不在事务里），T2.25 守 L10（整批一个事务）。
本报告 §七「修复轮 1」一节里有这两条变异的完整可复现输出。

---

## 五、与方案**不一致**的地方（不自拍板，交协调方裁定）

### 1. T2.2 的 uuid 生成器形状被**加强**（判别力所迫）

- **方案原文**：「注入一个返回**固定两个不同值**的 UUID 生成器 ⇒ 落库的 `session_id != device_id`，且 `session_id` 是第二个值」。
- **实测**：照字面写（交替返回 A、B）⇒ **M3 测不出来** —— 因为设备 id 取到 A、会话 id 取到 B，两者在 M3 下**依然不相等** ⇒ 测试照样绿 ⇒ M3 这条变异白跑。
- **本实施的做法**：生成器吐固定序列 `["same-value", "same-value", "second-value"]` ⇒ 设备 id = 第 1 个值；会话 id 的候选依次是第 2、第 3 个值 ⇒ 正确实现取第 3 个（因为第 2 个与设备 id 相同被拒），M3 下取第 2 个（= 设备 id）⇒ **红**。
- **影响**：只改**测试数据**，不改被测契约；断言仍是「`session_id != device_id`」且「`session_id` 是第二个（不同的）值」。依据账本 **M138**。
- **裁定请求**：认可这条加强，还是要求回退到字面写法（M3 将变成一条「测不出来」的变异）。

### 2. 自加了 2 条测试（超出方案 §五 的 23 条）

`TestImport_ProxyAllocationHappensOutsideTransaction`（守 L11）与 `TestImport_UsesExactlyOneTransaction`（守 L10）—— 见 §三末尾。理由：**这两条硬约束此前只有注释里的承诺，没有任何自动化守卫**（与账本 M163 同源）。若协调方认为超范围，删掉即可，不影响其余 23 条。

### 3. M10 的红因措辞与方案表不同（见 §四 M10）

方案写「行号消失」；实测是「**与失败行相撞的那条的行号**消失，失败行自己的行号仍在（导入器的包裹文案『第 N 条记录写入失败: …』）」。测试断言「同时含两条行号」，照样红。**不是实现问题，是方案对红因的措辞不准。**

### 4. M15 的红因与方案表不同（见 §四 M15）

方案写「`Imported` 多了 1，或报『缺少邮箱』」；实测空行在 **JSON 解析**那一步就炸了 ⇒ 报「第 1 行不是合法的 JSON」。同样是「红」，拦在更早的一步。

### 5. 方案 Step 5 的还原命令对本轮无效

方案写「跑完 `git checkout -- internal/pool/import.go` 还原」—— 但 Step 5 在 Step 7（提交）**之前**，`import.go` 此时是**未跟踪文件**，`git checkout --` 对它是空操作。本实施改用 pristine 副本 `cp` 还原 + `md5sum` 校验。**后续卡若沿用这个 Step 顺序，建议改成「先提交再变异」或改用 `cp` 还原。**

### 6. 未与方案冲突、但值得记一笔的实现细节

`ImportOptions.Templates` 注入自定义模板候选时，**记录里指定的 `fingerprint_id` 仍然拿全局 `browserfp.TemplateByID` 校验**（方案 §4.1 的代码就是这么写的）。⇒ 自定义模板列表与「记录指定的模板 id」两套坐标系可能对不上。本轮**照方案实现、未擅自改动**（该选项目前只有测试会用，生产路径走 `browserfp.Templates()`）。

---

## 六、没有验证、但我认为有风险的地方

1. **真实分配器的运行时行为**：`proxy.EmailAllocator` / `proxy.PoolAllocator` 只做了**编译期断言**（M152），**没有运行时测试** —— 它们要真代理/真出口（`PoolAllocator` 会探活、要网络）。本轮测试全部用假分配器替身 ⇒ 「导入器对真分配器的行为假设」未被运行时验证（例如：`PoolAllocator` 返回的 `proxy_identity` 是空串 ⇒ 落库 `proxy_identity` 为空 ⇒ 是否影响下游建客户端？由 P3-7/P4-1 负责）。
2. **大批量 / 长文件的导入**：没有压测（例如 1 万条 JSONL）。已知边界：单行上限 1MB（超了会走 `sc.Err()` ⇒ 报「读取导入文件」——**这条路径没有测试**）；事务内逐条 `InsertAccount`（每条一次 INSERT）在 SQLite 上够用，但大批量下的耗时/锁持有时间未测。
3. **`Import` 返回值在失败路径的形状**：失败时返回**零值** `ImportResult{}`（不含部分成功的 id）。已由 T2.12/T2.13 间接覆盖（库里没东西），但「`IDs` 为空」这一点没有单独断言。
4. **邮箱归一化**：导入器**不做**批内邮箱预检（L8 注：归一化函数在 `internal/pool/sqlite` 里是私有的，不复制一份到 `internal/pool`）⇒ 批内两个「大小写不同的同一邮箱」要等数据库的 UNIQUE 报错（`ErrEmailExists`）⇒ 那时**报错里只有邮箱已存在，没有行号**（行号只在包裹文案里）。这是方案的既定取舍，但**批内邮箱撞车时用户体验较差**（看不出是哪两条撞的）—— 与 L8「邮箱不预检」一致，仅作登记。
5. **`AccessToken` / `RefreshToken` 空串 vs NULL**：导入器原样传空串给 `InsertAccount`，存储层 `nullString` 把空串转成 NULL。往返一致，但**导入过的号与「后来手工插的号」在 NULL/空串上无差别** —— 符合预期，只是记一笔。
6. **未做真实账号演练**（按方案范围外处理）：没有拿真账号跑一遍导入 ⇒ 「导入 → 建客户端 → 发请求」的端到端链路未验证。

---

## 七、自检清单（方案 Global Constraints 逐条）

| 项 | 结果 |
|---|---|
| 没有真实凭据进代码 / 测试 / 文档 / 提交信息 | ✅ 测试里全是占位值（`test-access-token`、`SUPER-SECRET-TOKEN`、`acct-xyz`、`http://proxy.local:8080`、`*.example.invalid`） |
| 测试全部离线，不访问真实域名 | ✅ 无任何网络调用（连 `httptest` 都不需要） |
| 错误文本里没有邮箱 / token / 原始行内容，也没有**带口令的**代理 URL | ✅ T2.16 / T2.17 / T2.18 三条守着；分配器错误用 `%w` 透传（契约 L4 保证其已脱敏） |
| `internal/pool` 没有 import `internal/proxy` | ✅ `go list -deps ./internal/pool` 无 `internal/proxy`；生产代码只 import `browserfp` + `util` |
| `internal/proxy` 没有 import `internal/pool` | ✅ `go list -deps ./internal/proxy` 无 `internal/pool` |
| 没有给 `accounts` 表加 `exit_ip` 列 | ✅ 未碰 schema |
| 导入的账号 `status=fresh` / `status_until` NULL / `used_count=0` / `forbidden_count=0` / `image_remaining` NULL | ✅ T2.1 断言 |
| 每个账号 `session_id` 非空、每批唯一、且与自己的 `device_id` 不同 | ✅ T2.2 / T2.3 / T2.5 / T2.15 |
| 每个账号 `device_id` 非空、每批唯一 | ✅ T2.4 / T2.9 / T2.14 |
| `go build ./... && go vet ./... && go test ./... -count=1` 全绿 | ✅ |
| 索引里的 .go 文件 `gofmt -d` 为空 | ✅ `git show :internal/pool/import.go \| gofmt -d` 与 `git show :internal/pool/import_test.go \| gofmt -d` 均为空 |
| 提交用显式路径、提交信息末尾带 Co-Authored-By | ✅ `git add internal/pool/import.go internal/pool/import_test.go docs/orchestration/reports/P3-5-task2-report.md`（无 `git add -A`） |
| 临时辅助工具用完即删、不提交 | ✅ 变异脚本与日志在系统临时目录，**未进仓库**；已在结束时删除 |
| 不碰 `internal/pool/sqlite/sqlite.go`、不碰 `internal/proxy` | ✅ `git status` 只有 3 个新文件 |
| 不改卡片状态 | ✅ 未改 `docs/orchestration/tasks/P3-5.md`、未改 `status.json` |

---

# 修复轮 1（任务评审「通过，但附 2 条 Important 的测试补强」）

> BASE = `fb66521`（协调方的方案/账本提交）。评审结论：**需求符合度 ✅ / 任务质量「通过，但附 2 条 Important 的测试补强」**。
> 缺陷全在**测试的判别力**上；**没有一条要求改实现的架构**。
> 本轮改动：`internal/pool/import_test.go`（T2.13 挪数据 + 新增 T2.26/T2.27/T2.28）、
> `internal/pool/import.go`（**两处各一行**：行号 + BOM；外加一处注释）、
> 本报告（证据改准）。

## 修复轮 1 · 结论摘要

| 项 | 结果 |
|---|---|
| 改动文件 | `internal/pool/import.go`（2 行实现 + 1 处注释）、`internal/pool/import_test.go`、本报告 |
| 未碰 | `internal/pool/sqlite/sqlite.go`、`internal/proxy/**`、`internal/browserfp`、`docs/orchestration/deferred-minors.md`（账本归协调方）、卡片与 `status.json` |
| 测试条数 | 25 ⇒ **28**（新增 T2.26 方案要求 + T2.27/T2.28 实施者自加） |
| 变异自证 | 本轮 **7 条**（R1~R7）逐条红/绿，证据见下 |
| 验收 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**；索引里的 .go 文件 `gofmt -d` 为空 |

## 修复轮 1 · 逐条改动（位置 + 为什么）

### 1. [Important] 落库的**凭据**零断言 ⇒ 新增 T2.26（账本 M176）

- **改动位置**：`internal/pool/import_test.go` —— 新增 `TestImport_PersistsCredentials`；
  并把 `TestImport_ErrorTextNeverContainsCredentials`（T2.18）的**两组数据都加上 `refresh_token`**。
- **为什么**：导入器**唯一的业务载荷就是凭据**；评审者实测把那两行改成 `""` ⇒ 全套测试照样全绿。
  ⇒ 必须有一条测试**断言到具体值**。
- **T2.26 断言的具体值**（不是「不为空」——「不为空」在「写死成常量」的实现下也成立 ⇒ 恒真）：

  | 输入（JSONL 一行） | 期望落库 |
  |---|---|
  | `{"email":"acct-1@example.invalid","access_token":"test-access-token","refresh_token":"test-refresh-token"}` | `Account.AccessToken == "test-access-token"`、`Account.RefreshToken == "test-refresh-token"` |

  ⚠️ 断言写成**等值**（与具体常量比），不是「非空」。
  ⚠️ **两条不同的值**才排得掉「把落库写成写死的常量」（账本 M189）—— 只有一条记录时，写死常量的实现照样能过 ⇒ 本轮已改成**两条带不同值的记录、分别断言**。
- **为什么还要动 T2.18**：`refresh_token` 这个 **L1 钉死的字段名**此前在全仓**一次都没被用过**
  ⇒ JSON tag 拼错（如 `refreshToken`）不会被发现。现在 T2.18 的两组数据都带 `refresh_token`，
  T2.26 的数据也带 ⇒ tag 拼错 ⇒ **只有 T2.26 抓得住**。
  ⚠️ **T2.18 抓不住**：tag 拼错 ⇒ 值根本没进 record ⇒ T2.18 那条「错误文本里不该出现 token」的断言**空转**（它守的是「别回显」，不是「收到了」）。

### 2. [Important] T2.13 的「整批回滚」断言**恒真** ⇒ 重复邮箱挪到**第二条**（账本 M175）

- **改动位置**：`internal/pool/import_test.go` —— `TestImport_DuplicateEmailInDB_RollsBackWholeBatch`。
- **为什么**：重复邮箱放在**第一条**时，失败发生在事务的**第一次** INSERT ⇒ 库里本来就没东西可回滚
  ⇒「数量不变」这条断言**恒真**，验不到「半批状态」（第一条已写、第二条失败）这个真正危险的场景。
- **改动前后的数据顺序**：

  ```
  改动前(恒真):              改动后(有牙):
    第 1 条 = dup@…(重复邮箱)     第 1 条 = fresh-1@…(别的邮箱)   ← 它会被写进事务,失败时必须被回滚
    第 2 条 = fresh-2@…           第 2 条 = dup@…(重复邮箱)        ← 这里失败
  ```
- **新增的断言**（三条）：
  1. 报错含「邮箱已存在」；
  2. **报错含「第 2 条」** —— 失败点必须指向真正失败的那条记录
     （⇒ 重复邮箱挪回第一条时这条会红，见 §变异自证 R2）；
  3. `ListAccounts` **数量与导入前相同**，且**逐条检查库里没有 `fresh-1@example.invalid`**
     —— 第 1 条也必须被回滚（⇒ 没有事务的实现会让这条红，见 §变异自证 R7）。
- ⚠️ 实施者无过：评审者判是 brief 措辞有歧义，协调方已把方案 §五 T2.13 行钉死成「重复邮箱在第二条」。

### 3. [Minor] 超长行（>1MB）的报错**没有行号**（账本 M178）

- **改动位置**：`internal/pool/import.go` —— `parseRecords` 的 `sc.Err()` 分支（**一行**）。
- **改动前**：`return nil, fmt.Errorf("读取导入文件: %w", err)`
  ⇒ 实测 `读取导入文件: bufio.Scanner: token too long` —— 没有行号。
- **改动后**：`return nil, fmt.Errorf("读取导入文件失败(第 %d 行): %w", line+1, err)`
  —— `line` 是已读到的行数，出错的那一行是它的下一行。
- **为什么**：L1 的理由恰恰是「一行坏掉能精确定位到**行号**」⇒ 超长行也属于「一行坏掉」。
- **配套测试**：新增 **T2.28** `TestImport_OversizedLineReportsLineNumber`（>1MB 的一行 ⇒ 报错含「第 2 行」与「读取导入文件」，且库里为空）。

### 4. [Minor] UTF-8 **BOM** 让整批导入失败（账本 M179）

- **改动位置**：`internal/pool/import.go` —— `parseRecords` 的解析前（**一处**）。
- **改动**：首行（严格说是「第一个非空行」）在解析前 `strings.TrimPrefix(text, "\uFEFF")`；
  若该行**只有** BOM ⇒ 当空行跳过。
- **为什么**：Windows 侧工具导出的 JSONL 很常见带 BOM，而 BOM **不是空白字符**
  ⇒ `json.Unmarshal` 直接失败 ⇒ 报「第 1 行不是合法的 JSON」⇒ **整批导入失败**。
  本仓 `core.autocrlf=true` 也是 Windows 工作流 ⇒ 不是假想场景。
- **实现细节**：BOM 在源码里写成 `"\uFEFF"` **转义**而不是那个看不见的字符本身
  —— 源码里放不可见字符，迟早变成看不懂的乱码。
- **配套测试**：新增 **T2.27** `TestImport_FirstLineBOMIsTolerated`（首行带 BOM ⇒ 导入成功、落库 1 条）。

### 5. [Minor] `ImportOptions.Templates` 与 `browserfp.TemplateByID` 两套坐标系（账本 M177）

- **改动位置**：`internal/pool/import.go` —— `ImportOptions.Templates` 的注释（**只补注释，不改行为**）。
- **补的注释**（照抄方案 §4.1）：

  ```
  // ⚠️ **它只影响「轮询」的候选集**(记录没给 fingerprint_id 时用)。
  // 记录**指定**了 fingerprint_id 时,一律按**全局** browserfp.TemplateByID 校验 ——
  // 模板库是画像的唯一事实源,注入一份候选列表不该另起一套编号体系(账本 M177)。
  ```

- **为什么**（= 协调方的裁定理由）：**模板库是画像的唯一事实源** —— 记录指定的 id 必须按全局库校验
  （那才是「绑到某个真实模板上」）；注入的 `Templates` 只是**轮询候选集**。
  ⚠️ 评审者判这是 **brief §4.1 参考实现本身的缺陷**，实施者照抄**无过** ⇒ 本轮只补注释、不改行为。

### 6. [Minor] 报告贴的「额外 2 条守卫也有牙」的证据**不可复现**（账本 M180）

- **改动位置**：本报告 **§四 末尾**那一节（已改写）+ 本节（完整可复现输出）。
- **初版证据的问题**：贴的是「把 prepare 挪进事务 ⇒ **两条一起红**、`WithTx` 被调用 2 次」；
  评审者按**最小形态**（prepare 挪进**同一个** `WithTx`）复现 ⇒ **只有 T2.24 红**，T2.25 仍绿。
- **现在的做法**：改成**两个各守一条**的最小变异（见 §变异自证 R5 / R6），可复现。
- **结论不变**：两条守卫**各自有效、互补** —— T2.24 守 L11（网络不在事务里），T2.25 守 L10（整批一个事务）。

### 7. 实施者自报的 6 条风险 —— **不用登记**

协调方已把 §六 的 6 条全部登记进 `docs/orchestration/deferred-minors.md`（**M182~M187**）。
⚠️ **本轮没有动那个文件**（账本归协调方）。

## 修复轮 1 · 变异自证（7 条）

做法同上一轮：临时脚本精确替换代码片段 → 跑目标测试 → **还原**（`cp` 回 pristine 副本）→ 再跑一次确认变绿。
脚本与日志在系统临时目录，**未进仓库**，结束时删除。

### R1 · 落库那两行改成空串（凭据被静默丢弃）—— 评审者的 MUT-A

- **怎么改的**：`AccessToken: p.rec.AccessToken,` / `RefreshToken: p.rec.RefreshToken,` ⇒ `""` / `""`。
- **红**：T2.26

  ```
      import_test.go:792: AccessToken = "", 期望 "test-access-token"(凭据必须原样落库)
      import_test.go:795: RefreshToken = "", 期望 "test-refresh-token"(凭据必须原样落库)
  --- FAIL: TestImport_PersistsCredentials (0.02s)
  FAIL	gptrgtry/internal/pool	0.239s
  ```

- **红因**：凭据没落库（正是评审者指出的「静默丢弃凭据、全套测试照样全绿」那个洞，现在被这条抓住）。
- **还原后**：`ok  	gptrgtry/internal/pool	0.271s` ✅ 绿。

### R2 · T2.13 的数据顺序改回「重复邮箱在第一条」

- **怎么改的**：**改测试数据**（把两行对调）⇒ 重复邮箱回到第 1 条。
- **红**：T2.13

  ```
      import_test.go:620: 错误文本 = "第 1 条记录写入失败: 邮箱已存在", 期望含「第 2 条」(失败的是第 2 条记录)
  --- FAIL: TestImport_DuplicateEmailInDB_RollsBackWholeBatch (0.07s)
  FAIL	gptrgtry/internal/pool	0.277s
  ```

- **红因**：报错指向了错误的记录（失败点定位错）⇒ 证明新加的「第 2 条」断言有牙。
- **还原后**：`ok  	gptrgtry/internal/pool	0.233s` ✅ 绿。

### R3b · 去掉首行 BOM 的剥离

- **怎么改的**：删掉 `text = strings.TrimPrefix(text, "\uFEFF")`（保留 `firstContent` 的使用，避免编译不过）。
- **红**：T2.27

  ```
      import_test.go:812: 导入(首行带 BOM): 第 1 行不是合法的 JSON
  --- FAIL: TestImport_FirstLineBOMIsTolerated (0.05s)
  FAIL	gptrgtry/internal/pool	0.271s
  ```

- **红因**：首行带 BOM ⇒ 解析直接失败（整批导入失败）—— 与账本 M179 描述的现象一致。
- **还原后**：`ok  	gptrgtry/internal/pool	0.283s` ✅ 绿。

### R4 · `sc.Err()` 的报错不带行号

- **怎么改的**：`fmt.Errorf("读取导入文件失败(第 %d 行): %w", line+1, err)` ⇒ `fmt.Errorf("读取导入文件: %w", err)`。
- **红**：T2.28

  ```
      import_test.go:847: 错误文本 = "读取导入文件: bufio.Scanner: token too long", 期望含「第 2 行」(坏掉的那一行)
  --- FAIL: TestImport_OversizedLineReportsLineNumber (0.09s)
  FAIL	gptrgtry/internal/pool	0.320s
  ```

- **红因**：超长行的报错没有行号（账本 M178 的现象）。
- **还原后**：`ok  	gptrgtry/internal/pool	0.266s` ✅ 绿。

### R5 · 【守卫证据·最小形态 A】prepare 挪进**同一个** `WithTx`（评审者的复现形态）

- **怎么改的**：`Import` 里 prepare 循环移进**写库那个** `WithTx` 的回调里（`WithTx` 仍然只开一次）。
- **红**：**只有 T2.24**

  ```
      import_test.go:147: 分配器是在事务里被调用的 —— 探活(网络)绝不能进事务(_txlock=immediate 会长时间持写锁)
  --- FAIL: TestImport_ProxyAllocationHappensOutsideTransaction (0.05s)
  --- 还原后 ---
  ok  	gptrgtry/internal/pool	0.275s
  ```

  ⚠️ **T2.25 这次是绿的**（`WithTx` 只开 1 次）—— 与评审者的复现**完全一致**；
  初版报告贴的「两条一起红」是**不可复现**的证据，本轮已按 M180 改成两个最小形态。
- **还原后**：绿 ✅。

### R6 · 【守卫证据·最小形态 B】每条记录各开一个事务

- **怎么改的**：写库循环里每条记录单独 `WithTx` 一次（prepare 仍在事务外）。
- **红**：**T2.25 红；T2.13 也红 —— 半批状态**（第 1 条被单独提交、留在库里）

  ```
      import_test.go:186: WithTx 被调用 3 次, 期望 1(整批一个事务)
  --- FAIL: TestImport_UsesExactlyOneTransaction (0.02s)
      import_test.go:629: 库里 2 个账号, 期望 1(第 1 条也必须被回滚 —— 不留半批状态)
      import_test.go:633: 第 1 条记录留在了库里 —— 整批必须回滚,不留半批状态
  --- FAIL: TestImport_DuplicateEmailInDB_RollsBackWholeBatch (0.02s)
  FAIL	gptrgtry/internal/pool	0.282s
  ```

  （T2.24 这次是绿的 —— prepare 仍在事务外。）
- **还原后**：`ok  	gptrgtry/internal/pool	0.338s` ✅ 绿。
  ⚠️ 初版这一节只贴了 T2.25 ⇒ **漏了 T2.13 也红**（半批状态），账本 **M193**；本轮已补。

⇒ **R5 + R6 合起来证明两条守卫各自有效、互补**（一条守 L11，一条守 L10）。

### R7 · 【L10 半批状态】完全不用事务：逐条 `InsertAccount`、遇错即返

- **怎么改的**：`WithTx` 整块换成「直接 `im.store.InsertAccount`，遇错即返」。
- **红**：T2.25 + **T2.13**

  ```
      import_test.go:186: WithTx 被调用 0 次, 期望 1(整批一个事务)
  --- FAIL: TestImport_UsesExactlyOneTransaction (0.07s)
      import_test.go:629: 库里 2 个账号, 期望 1(第 1 条也必须被回滚 —— 不留半批状态)
      import_test.go:633: 第 1 条记录留在了库里 —— 整批必须回滚,不留半批状态
  --- FAIL: TestImport_DuplicateEmailInDB_RollsBackWholeBatch (0.06s)
  FAIL	gptrgtry/internal/pool	0.327s
  ```

- **红因**：**半批状态** —— 第 1 条（别的邮箱）留在了库里。
  ⚠️ 这正是评审者指出的「同样的变异下 T2.13 依然绿」的洞：**改完数据顺序后，它红了。**
- **还原后**：`ok  	gptrgtry/internal/pool	0.346s` ✅ 绿。

## 修复轮 1 · 没有验证、但我认为有风险的地方

1. **T2.28 的 1MB 边界是「拍」的**：`sc.Buffer(…, 1024*1024)` 的上限来自方案（账本 M146 只记了「1MB 是拍的」）。
   本轮只验证了「**超过**上限时报错带行号」；**恰好等于**上限的行是否正常解析，没有测（边界值两侧行为未验证）。
2. **BOM 只处理「第一个非空行」**：文件开头若有若干空行、BOM 落在第 2 行，我的实现也会剥掉（判据是「第一个非空行」）；
   但**中间**的行带 BOM ⇒ 仍然报「第 N 行不是合法的 JSON」（这是合理的：中间的 BOM 是数据损坏，不是格式方言）。
   这条分界**没有专门的测试**（只测了「首行带 BOM」这一种）。
3. **T2.13 的「第 2 条」断言依赖错误文本格式**：导入器的包裹文案是「第 %d 条记录写入失败: %w」。
   若将来有人改了这条文案（而不改行号语义），T2.13 会红 —— 这是**有意的**（文案里带行号是 L8 的要求），
   但它把「文案格式」也变成了契约。
4. **真实分配器仍只有编译期断言**（M152）、**大批量导入仍无压测**、**端到端链路仍未验证** ——
   这三条是上一轮 §六 的 M182/M183/M187，**已由协调方登记进账本**，本轮没有新增验证手段。
5. **`ImportOptions.Templates` 的两套坐标系**：本轮只补注释、**不改行为**（协调方裁定）。
   ⇒ 若将来真的注入一份与全局库 id 不一致的自定义模板列表，「轮询得到的 id」会指向全局库里**不存在**的模板
   ⇒ 落库后 `Account.Identity()` 会报「指纹模板 %d 不存在」。**这条路径没有测试**（照方案实现，未擅改）。

## 修复轮 1 · 自检清单（增量）

| 项 | 结果 |
|---|---|
| 没碰 `internal/pool/sqlite/sqlite.go`、`internal/proxy/**`、`internal/browserfp` | ✅ `git status` 只有 `internal/pool/import.go`、`internal/pool/import_test.go`、本报告 |
| 没碰 `docs/orchestration/deferred-minors.md` | ✅ |
| 没改卡片状态 | ✅ 未改 `docs/orchestration/tasks/P3-5.md`、未改 `status.json` |
| 无真实凭据进代码 / 测试 / 文档 / 提交信息 | ✅ 全部占位值（`test-access-token`、`test-refresh-token`、`SUPER-SECRET-TOKEN`、`*.example.invalid`） |
| 测试全部离线 | ✅ 无任何网络调用 |
| 错误文本不回显凭据 | ✅ T2.18 两个子用例现在同时守着邮箱 / access token / **refresh token** |
| 索引里的 .go 文件 `gofmt -d` 为空 | ✅ `git show :internal/pool/import.go \| gofmt -d` 与 `git show :internal/pool/import_test.go \| gofmt -d` 均为空 |
| `go build ./... && go vet ./... && go test ./... -count=1` 全绿 | ✅（`internal/pool` 28 条 `TestImport_*` 全绿） |
| 提交用显式路径、末尾带 Co-Authored-By | ✅ 无 `git add -A` |
| 临时辅助工具用完即删、不提交 | ✅ 脚本与日志在系统临时目录，结束时删除 |

---

# 修复轮 2（scoped re-review 的 7 个 Minor · 收尾轮）

> BASE = `7589819`。scoped re-review 判定：**7 条全部 ADDRESSED**（两条 Important 都真正补上了牙）、
> **无新的 Critical/Important**、**Task 2 可以置 done**。
> 本轮只做协调方裁定的 **5 个 Minor**（N-1、N-2、N-3、N-4、N-5）；N-6（卡片收录）协调方已做，N-7（物理行号）不修、登记为 M195。
> 改动范围：`internal/pool/import_test.go`（T2.26 改数据 + T2.27 补两条断言 + T2.27/T2.28 改名）、
> `internal/pool/import.go`（**只改一行注释**）、本报告（两处措辞改准 + R6 红因补全 + 本节）。

## 修复轮 2 · 结论摘要

| 项 | 结果 |
|---|---|
| 改动文件 | `internal/pool/import.go`（**注释 1 处**，行为零变更）、`internal/pool/import_test.go`、本报告 |
| 未碰 | `internal/pool/sqlite/sqlite.go`、`internal/proxy/**`、`internal/browserfp`、`docs/orchestration/deferred-minors.md`、卡片与 `status.json` |
| 测试条数 | 28 ⇒ **28**（T2.26 改成两条记录；T2.27 拆成两个子用例；T2.27/T2.28 按方案改名） |
| 变异自证 | 本轮 **5 条**（S1~S5）逐条红/绿，证据见下 |
| 验收 | `go build ./... && go vet ./... && go test ./... -count=1` ⇒ **全绿**；索引里的 .go 文件 `gofmt -d` 为空 |

## 修复轮 2 · 逐条改动（位置 + 为什么）

### N-1 · T2.26 的「等值断言」分不清「原样落库」与「写死常量」（账本 M189）

- **改动位置**：`internal/pool/import_test.go` —— `TestImport_PersistsCredentials`。
- **问题**：测试的**输入值恰好就是**那个常量 ⇒ 把实现改成
  `AccessToken: "test-access-token"` / `RefreshToken: "test-refresh-token"`（**写死**）⇒ 全套测试全绿。
- **怎么改的**：**导入两条带不同值的记录**，**按邮箱分别**断言落库值：

  | 记录 | 输入 `access_token` | 输入 `refresh_token` | 期望落库 |
  |---|---|---|---|
  | 第 1 条 `acct-1@example.invalid` | `test-access-token-A` | `test-refresh-token-A` | `AccessToken == "test-access-token-A"`、`RefreshToken == "test-refresh-token-A"` |
  | 第 2 条 `acct-2@example.invalid` | `test-access-token-B` | `test-refresh-token-B` | `AccessToken == "test-access-token-B"`、`RefreshToken == "test-refresh-token-B"` |

  ⇒ **写死常量的实现至少有一条会红**（见 §变异自证 S1）。
- **报告措辞改准（两处）**：
  1. 「断言到具体值 ⇒ 不是恒真」—— 改成「**两条不同的值**才排得掉写死常量」
     （原措辞说过头了：一条记录 + 具体值，仍挡不住「写死成那个具体值」）；
  2. 「T2.18 的断言 + T2.26 一起抓到 tag 拼错」—— 改成「**T2.18 抓不住**（tag 错 ⇒ 值根本没进 record ⇒
     那条断言空转），**只有 T2.26 抓得住**」。
- ⚠️ **本轮自加的证据**：变异 S3（落库改成空串）**复核**了一遍 ⇒ T2.26 两条都红（M176 的洞仍被抓住）。

### N-2 · 名义「1MB 上限」与实际行为**差 1 字节**（账本 M190）

- **改动位置**：`internal/pool/import.go` —— `parseRecords` 里 `sc.Buffer` 上方的注释（**只改注释**）。
- **改动前**：`// 一行最多 1MB:够放一个账号,又不至于让恶意行吃光内存。`
- **改动后**（照抄方案 §4.1）：

  ```go
  // 一行不到 1MB:够放一个账号,又不至于让恶意行吃光内存。
  // ⚠️ **bufio 要留判定边界的余量** ⇒ 恰好 1MB(1048576 字节)的那行**会被拒**,
  // 实际可用上限是**严格小于** 1MB(账本 M190)。
  ```

- **为什么**：实测行长 **1048575 字节 OK**、**1048576 字节（恰好 1MB）被拒** ⇒ 名义与实际差 1 字节，
  注释必须写准，否则下一个人会按「1MB」去估容量。
- ⚠️ **没有改 `sc.Buffer` 的上限值**（那是行为变更，不在本轮授权范围）。

### N-3 · 没有测试守住「BOM 只从第一个非空行剥」（账本 M191）

- **改动位置**：`internal/pool/import_test.go` —— `TestImport_FirstLineBOMIsTolerated` 的**第二个子用例**。
- **补的断言**：**中间行带 BOM ⇒ 必须报错**，且报错文本含「第 2 行」与「不是合法的 JSON」；库里为空。

  ```
  第 1 行 = 正常记录
  第 2 行 = BOM + 正常记录     ← 必须报错,不许把它也剥掉
  ```

- **为什么**：当前行为是**对的** —— 中间行的 BOM 是**数据损坏**，剥掉它会**掩盖损坏**；
  但没有测试守这条边界 ⇒ 变异 S2（「每行都剥」）⇒ 全套测试仍全绿。
- **方案 §五 的 T2.27 行已同步**（`TestImport_FirstLineBOMIsTolerated`），本实施按它写。

### N-4 · T2.27 只断言「成功 + 1 条」，没断言**内容**（账本 M192）

- **改动位置**：`internal/pool/import_test.go` —— `TestImport_FirstLineBOMIsTolerated` 的**第一个子用例**。
- **补的断言**（**内容**，不只是「成功 + 1 条」）：
  - `accounts[0].Email == "acct-1@example.invalid"`；
  - `accounts[0].DeviceID != ""` 且 `accounts[0].SessionID != ""`。
- **为什么**：「把第一个 `{` 之前的内容**全剥掉**」的畸形实现也能过「成功 + 1 条」。

### N-5 · 报告 R6 的红因列表**少列一条**（账本 M193）

- **改动位置**：本报告 §四 的 **R6** 小节（红因列表 + 贴的输出）。
- **补的内容**：R6（每条记录各开一个事务）实测 ⇒ **T2.25 红，且 T2.13 也红**（半批状态：
  第 1 条被单独提交、留在库里）。初版只贴了 T2.25。
- **复核方式**：本轮把 T2.13 也加进 R6 的 `-run` 过滤里重跑（见 §变异自证 S5）⇒ 两条都红。
  ⇒ 结论**不变，反而更强**。

### N-6 / N-7

- **N-6**（卡片 §五 未收录 T2.27/T2.28）：**协调方已做**（方案 §五 已补两行、卡片已重新内联）⇒ 实施者不用管。
- **N-7**（「第 %d 条记录写入失败」用的是**物理行号**）：**不修**，登记为 **M195**，最终整枝评审 triage
  ⇒ **实施者没有动它**。

## 修复轮 2 · 变异自证（5 条）

做法同前两轮：临时脚本精确替换代码片段 → 跑目标测试 → **还原**（字节级还原回 pristine 副本）→ 再跑一次确认变绿。
脚本与日志在系统临时目录，**未进仓库**，结束时删除。

### S1 · 落库那两行写成**写死的常量**（账本 M189）

- **怎么改的**：`AccessToken: p.rec.AccessToken,` / `RefreshToken: p.rec.RefreshToken,`
  ⇒ `AccessToken: "test-access-token-A",` / `RefreshToken: "test-refresh-token-A",`（**两条记录写同一个常量**）。
- **红**：T2.26

  ```
      import_test.go:812: acct-2@example.invalid 的 AccessToken = "test-access-token-A", 期望 "test-access-token-B"(凭据必须原样落库)
      import_test.go:815: acct-2@example.invalid 的 RefreshToken = "test-refresh-token-A", 期望 "test-refresh-token-B"(凭据必须原样落库)
  --- FAIL: TestImport_PersistsCredentials (0.06s)
  FAIL	gptrgtry/internal/pool	0.280s
  ```

- **红因**：**第 2 条**的凭据不是它自己的值 ⇒ 写死常量的实现被抓住（第 1 条恰好与常量相同，所以靠第 2 条抓）。
- **还原后**：`ok  	gptrgtry/internal/pool	0.276s` ✅ 绿。

### S3 · 落库那两行写成空串（**复核** M176 的洞仍被抓住）

- **怎么改的**：`AccessToken: ""` / `RefreshToken: ""`。
- **红**：T2.26

  ```
      import_test.go:812: acct-1@example.invalid 的 AccessToken = "", 期望 "test-access-token-A"(凭据必须原样落库)
      import_test.go:815: acct-1@example.invalid 的 RefreshToken = "", 期望 "test-refresh-token-A"(凭据必须原样落库)
      import_test.go:812: acct-2@example.invalid 的 AccessToken = "", 期望 "test-access-token-B"(凭据必须原样落库)
      import_test.go:815: acct-2@example.invalid 的 RefreshToken = "", 期望 "test-refresh-token-B"(凭据必须原样落库)
  --- FAIL: TestImport_PersistsCredentials (0.02s)
  FAIL	gptrgtry/internal/pool	0.249s
  ```

- **红因**：凭据没落库（两条都红）。
- **还原后**：`ok  	gptrgtry/internal/pool	0.243s` ✅ 绿。

### S2 · BOM 剥离改成「每行都剥」（账本 M191）

- **怎么改的**：把 `if firstContent { … }` 里的剥离改成**无条件**执行（保留 `firstContent` 的读取，避免编译不过）。
- **红**：T2.27 的**中间行子用例**

  ```
      import_test.go:869: 中间行带 BOM 应当报错(剥掉它会掩盖数据损坏), 却成功了
  --- FAIL: TestImport_FirstLineBOMIsTolerated (0.11s)
  FAIL	gptrgtry/internal/pool	0.318s
  ```

- **红因**：中间行的 BOM 被一起剥掉 ⇒ 导入**成功** ⇒ 掩盖了数据损坏。
- **还原后**：`ok  	gptrgtry/internal/pool	0.256s` ✅ 绿。

### S4 · `sc.Err()` 的行号算术 `line+1` → `line`（账本 M192）

- **怎么改的**：`fmt.Errorf("读取导入文件失败(第 %d 行): %w", line+1, err)` ⇒ `…, line, err)`。
- **红**：T2.28

  ```
      import_test.go:911: 错误文本 = "读取导入文件失败(第 1 行): bufio.Scanner: token too long", 期望含「第 2 行」(坏掉的那一行)
  --- FAIL: TestImport_OversizedLineReportsLineNumber (0.07s)
  FAIL	gptrgtry/internal/pool	0.286s
  ```

- **红因**：行号算术错 ⇒ 报的是**已读到的那一行**，不是**坏掉的那一行**。
- **还原后**：`ok  	gptrgtry/internal/pool	0.272s` ✅ 绿。

### S5 · 每条记录各开一个事务（**复核 R6**：T2.13 是不是也红）

- **怎么改的**：写库循环里每条记录单独 `WithTx` 一次（prepare 仍在事务外）；**把 T2.13 也加进 `-run` 过滤**。
- **红**：T2.25 + **T2.13**

  ```
      import_test.go:186: WithTx 被调用 3 次, 期望 1(整批一个事务)
  --- FAIL: TestImport_UsesExactlyOneTransaction (0.02s)
      import_test.go:629: 库里 2 个账号, 期望 1(第 1 条也必须被回滚 —— 不留半批状态)
      import_test.go:633: 第 1 条记录留在了库里 —— 整批必须回滚,不留半批状态
  --- FAIL: TestImport_DuplicateEmailInDB_RollsBackWholeBatch (0.02s)
  FAIL	gptrgtry/internal/pool	0.282s
  ```

- **红因**：T2.25 抓「不是一个记录一个事务」；**T2.13 抓「半批状态」**（第 1 条被单独提交、留在库里）
  ⇒ 初版报告漏列的这条已补（账本 M193）。
- **还原后**：`ok  	gptrgtry/internal/pool	0.338s` ✅ 绿。

## 修复轮 2 · 没有验证、但我认为有风险的地方

1. **T2.26 只覆盖两条记录**：两条不同的值已经能排掉「写死常量」，但**三条及以上**、以及
   「按邮箱取值」的实现（比如按记录序号取值）仍不在断言覆盖内 ⇒ 极端情况下
   「值取错行」这类缺陷要靠人工看。
2. **BOM 的边界只测了两种形态**：首行带 BOM（要剥）、中间行带 BOM（不许剥）。
   **「文件开头有空行、BOM 落在第 2 行」**这个形态没有测（我的实现按「第一个非空行」剥，
   那种情况会被剥掉 —— 但没有测试证明它）。
3. **T2.28 的行号算术只在「坏行是第 2 行」时验证过**：`line+1` 改成 `line` 会红（已证），
   但「坏行是第 1 行」（首行就超长）时 `line+1` 会算出 `1` —— 正确吗？**没有测**（首行超长时
   `line` 是 0 ⇒ `line+1` = 1 ⇒ 报「第 1 行」是对的，但这条路径没有测试）。
4. **1MB 上限的边界值本身没测**：只测了「明显超长」（1MB+16 字节）。**恰好 1048575 / 1048576 字节**
   这两个值的行为（一个 OK、一个被拒）**没有写成测试** —— 账本 M190 只记了实测结论。
5. **T2.26/T2.27 改名后**，方案 §五 的 T2.27/T2.28 行已同步（协调方做的）⇒ 测试名与方案一致；
   但**卡片 §五**是否同步由协调方负责，实施者没碰卡片。
6. 上一轮列的风险（真分配器只有编译期断言 M182、大批量无压测 M183、端到端未验证 M187、
   `ImportOptions.Templates` 两套坐标系 M177 只补注释）**本轮没有新增验证手段**，仍以账本登记为准。

## 修复轮 2 · 自检清单（增量）

| 项 | 结果 |
|---|---|
| 没碰 `internal/pool/sqlite/sqlite.go`、`internal/proxy/**`、`internal/browserfp` | ✅ `git status` 只有 `internal/pool/import.go`、`internal/pool/import_test.go`、本报告 |
| 没碰 `docs/orchestration/deferred-minors.md` | ✅ |
| 没改卡片状态 | ✅ 未改 `docs/orchestration/tasks/P3-5.md`、未改 `status.json` |
| 本轮实现只改了**一行注释**（N-2），行为零变更 | ✅ `git diff` 里 `import.go` 只有注释行变化 |
| 无真实凭据进代码 / 测试 / 文档 / 提交信息 | ✅ 全部占位值（`test-access-token-A/B`、`test-refresh-token-A/B`、`*.example.invalid`） |
| 测试全部离线 | ✅ 无任何网络调用 |
| 错误文本不回显凭据 | ✅ T2.18 两个子用例守着邮箱 / access token / refresh token |
| 索引里的 .go 文件 `gofmt -d` 为空 | ✅ `git show :internal/pool/import.go \| gofmt -d` 与 `git show :internal/pool/import_test.go \| gofmt -d` 均为空 |
| `go build ./... && go vet ./... && go test ./... -count=1` 全绿 | ✅（`internal/pool` 28 条 `TestImport_*` 全绿） |
| 提交用显式路径、末尾带 Co-Authored-By | ✅ 无 `git add -A` |
| 临时辅助工具用完即删、不提交 | ✅ 脚本与日志在系统临时目录，结束时删除 |
