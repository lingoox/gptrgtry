# P3-13 Task 1 评审 —— 池侧:存储层窄方法 + 续期工作者

- **评审对象**:`8aa0f26`(代码)+ `3faddc2`(报告);BASE `269b1ee`,HEAD `3faddc2`
- **工作目录**:`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **需求(唯一事实来源)**:`.superpowers/sdd/2026-12-02-p3-13-refresh-worker/task-1-brief.md`
- **实施者报告**:`docs/orchestration/reports/P3-13-task1-report.md`
- **评审方式**:读 diff 里的实际代码 + 少量只读探针(`go vet`、`git show :<file> | gofmt -d`、标点扫描、符号比对),**没有重跑实施者已跑过的同一份测试**

---

## 一、两条裁决

| 项 | 裁决 |
|---|---|
| **规格符合性** | ✅ **符合** —— brief §八 的任务书(Files / Produces / Interfaces)与 §五 的 T1.1~T1.15 全部落地,§六 的 7 条变异自证全部交出证据(其中 P313-M3 的**红因措辞**与 brief 不自洽,属 brief 侧缺陷,不是实现的偏差,详见 §四) |
| **代码质量** | ❌ **不通过** —— 有 **0 条 Critical、2 条 Important**:① 池侧缺「新 token 为空」的守卫,会把**好号**写空凭据并最终打死(§三·I-1);② `RefreshOne` 的文档注释与代码行为相反,会误导下游两张卡(§三·I-2)。其余为 Minor,可入账本 |

**总体结论:需要进 fix 循环**(有 Important)。两条 Important 都在 `internal/pool/refresh.go` 一个文件里,改动量都在个位数行。

---

## 二、规格符合性逐条对照

### 2.1 brief §八 Task 1 任务书

| 要求 | 结果 | 证据 |
|---|---|---|
| `internal/pool/store.go` 加 `ListByStatus` / `SetTokens` | ✅ | `store.go:214-232`,两个方法都带「为什么」注释;接口里其它方法一字未动 |
| `internal/pool/sqlite/sqlite.go` 实现这两个方法 | ✅ | `sqlite.go:490`(ListByStatus)/ `:517`(SetTokens);复用包内已有的 `accountColumns` / `scanAccountRows` / `nullString` / `toDBTime` / `mapWriteError` / `checkAffected`,没有另造一份 |
| `internal/pool/refresh.go` 新建 | ✅ | 342 行,实现与 brief §3.1 的参考实现**逐字一致**(评审用 difflib 比对过:唯一差异是文件末尾多一个换行) |
| `internal/pool/refresh_test.go` 新建,包名 `pool_test` | ✅ | 首行 `package pool_test`;夹具复用 `quota_test.go` 的 `newQuotaStore` / `insertAccount` / `ptrInt`,没写第二份 |
| **Produces 符号齐全** | ✅ | `ListByStatus`、`SetTokens`、`TokenRefresher`、`RefreshOutcome`、`RefreshFailure`、`RefreshSweepReport`、`RefreshWorker`、`NewRefreshWorker`、`RefreshWorkerOptions`、`DefaultRefreshInterval`、`DefaultRefreshBatch` —— 逐个核对,全部存在且签名与任务书一致 |
| **Consumes**:状态机触发 / `Store.WithTx` / sqlite 包内已有件 | ✅ | 只用 `TriggerRefreshSucceeded` / `TriggerRefreshFailed`,**没有改 `internal/pool/state.go`**;事务内只用 `tx` 绑定的那份 Store |
| 只动允许的四个文件 | ✅ | 代码改动正好 4 个文件(`git show 8aa0f26 --stat`);另加本报告文件。**没动**:`state.go`、`internal/auth/**`、`errmap/**`、`imgquota/**`、任务卡状态字段 |
| 不创建 `internal/pool/authrefresh` | ✅ | Task 2 的目录不存在 |

### 2.2 brief §五 Task 1 的测试项(T1.1~T1.15)

**15 条全部存在,且每条都有具体值断言,没有「只断言不崩」式的空断言。**

| 编号 | 测试函数 | brief 要求的断言 | 结果 |
|---|---|---|---|
| T1.1 | `TestRefreshWorkerRefreshesNeedRefreshAccount` | token 换新 / `fresh` / `refresh_ok` / `Refreshed=1` | ✅(另加 `Dead/Failed/Skipped` 均为 0) |
| T1.2 | `TestRefreshWorkerMarksDeadOnDeadOutcome` | `dead` / `refresh_failed` / `Dead=1` / `Deaths[0].ID` | ✅(另加 `Deaths[0].Reason` 精确比对) |
| T1.3 | `TestRefreshWorkerKeepsStatusOnTransientFailure` | 状态仍 `need_refresh` / token 未变 / `Failed=1` / `Failures[0].ID` | ✅(另加 `Deaths` 为空、失败原因里不含邮箱) |
| T1.4 | `TestRefreshWorkerOnlyTouchesNeedRefreshAccounts` | 非 `need_refresh` 不进候选 / 一个字节没变 / 续期器 0 次 | ✅(逐字段比对 4 个状态 × 4 个字段) |
| T1.5 | `TestRefreshWorkerSkipsWhenStatusChanged` | 什么都不动 / `Skipped=1` | ✅(连 `last_error` 都不许被写) |
| T1.6 | `TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh` | 不判死 | ✅(断言 `Dead=0`/`Deaths` 空/`Skipped=1`/`Failed=0`/状态不是 `dead`) |
| T1.7 | `TestRefreshWorkerRotatesRefreshToken` | 库里 `refresh_token` 变新值 | ✅(加强:第二轮续期器看到的必须是新值) |
| T1.8 | `TestSetTokensOnlyWritesTokenFields` | 只动两个 token | ✅(覆盖 15 个字段,比 brief 列的还多) |
| T1.9 | `TestListByStatusFiltersAndLimits` | 只返回指定状态 / 上限在存储侧生效 | ✅(见下,实施者做了**加强**) |
| T1.10 | `TestRefreshWorkerOneFailureDoesNotStopSweep` | 一个坏号不毁掉整轮 | ✅ |
| T1.11 | `TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext` | 立刻扫第一轮 / ctx 取消返回 `ctx.Err()` | ✅(`Interval=1h` ⇒ 只可能来自「立刻那一轮」) |
| T1.12 | `TestRefreshWorkerMarksDeadWhenNoRefreshToken` | 续期器 0 次 / 判死 / `no_refresh_token` | ✅ |
| T1.13 | `TestRefreshWorkerRefreshesOutsideTransaction` | 续期期间库不被锁 | ✅(外层 store 查询 + 200ms 超时) |
| T1.14 | `TestRefreshWorkerRefreshOne` | 返回 `true` / token 更新 / `fresh` | ✅(另加不存在的号要报错) |
| T1.15 | `TestRefreshWorkerEndToEndAfterUnauthorized` | 落 `need_refresh` ⇒ `Sweep` ⇒ 回 `fresh` ⇒ `AcquireLease` 取得到 | ✅(并断言取到的号带的是**新** access_token) |

**T1.9 的加强是本卡最有价值的一处测试改进,应表扬并固化**:brief 给的判据(「返回条数 ≤ limit,且库里还有更多同状态的号 ⇒ 证明不是内存里截的」)在逻辑上**证不出**「上限在 SQL 里」——「SQL LIMIT」与「查完在 Go 侧截」返回的结果完全一样。实施者用「毒行」(给排在上限之外的那行往 `forbidden_count` 塞 `'not-a-number'`,靠 SQLite 的 INTEGER 亲和把它存成 TEXT)把这件事变成**可观测**的,并且先「验毒」(不限上限时读那一行必须报错),杜绝了空断言。P313-M7 因此真能变红。

### 2.3 全局约束复核(评审自己查的,不是抄报告)

| 约束 | 结果 | 复核方式 |
|---|---|---|
| 无真实凭据 | ✅ | 全量扫 `8aa0f26` 的邮箱:只有 `example.com` 占位。⚠️ 唯一的真实邮箱是 **git 作者身份** `lingoox@users.noreply.github.com` —— 那是仓库既有的 `git config` 身份,每个提交都有,**不是本卡引入的**;账本里「git 历史凭据残留」一条已在等用户拍板 |
| 测试全部离线 | ✅ | `refresh.go` / `refresh_test.go` 里**没有任何 `net/http` 引用**,连 `httptest` 都不需要(续期器是注入的假实现);T1.9 另开的第二条连接是**本地文件** sqlite,不是网络 |
| 池侧不 import auth | ✅ | `grep internal/auth` 在两个新文件里**零命中** ⇒ L2 成立,判死规则只在池侧一份 |
| 无 `time.Sleep` | ✅ | 两个新文件里 `Sleep` 零命中 |
| 中文注释 + 标点口径(句号全角,`,` `:` `;` `(` `)` 半角) | ✅ | 脚本扫 5 个新文件:全角逗号/分号/冒号/括号、以及「中文后跟半角句点」**零命中** |
| 索引版 gofmt 干净 | ✅ | `git show :<file> \| gofmt -d` 对 4 个文件**零输出** |
| `go vet` | ✅ | `go vet ./internal/pool/...` 零输出 |
| 提交信息带 `Co-Authored-By` | ✅ | 两个提交都有 |
| 工作区干净、无临时工具残留 | ✅ | `git status --porcelain` 零输出 |

---

## 三、发现

### Critical

**无。**

没有发现功能错误、凭据泄露、越权写库、真实网络访问,也没有与 brief 硬性要求冲突的地方。

### Important

#### I-1 `internal/pool/refresh.go:222-241`(`refreshOne`)—— 池侧缺「新 token 为空」的守卫,会把**好号**打死

**问题**:`refreshOne` 拿到 `refresher.RefreshTokens` 的结果后,只判 `outcome.Dead`,**不判 `outcome.AccessToken` / `outcome.RefreshToken` 是否为空**,直接进 `applyTokens`。而 `SetTokens`(`internal/pool/sqlite/sqlite.go:517`)用 `nullString` 落库 ⇒ **空串会写成 SQL NULL**。

**为什么是问题**(这不是假想,是一条能走通的链):

1. `internal/auth/refresh.go:88-90` 只校验了 `out.AccessToken != ""`,**没有校验 `out.RefreshToken != ""`** —— 上游 200 但 body 里没有 `refresh_token` 时,`auth` 层不报错。
2. Task 2 的桥包按契约如实透传 ⇒ `outcome{AccessToken:"xxx", RefreshToken:""}`。
3. 池侧 `applyTokens` 把 `refresh_token` 写成 **NULL**,同时把状态改成 `fresh`(号回到了池子里)。
4. 这个号被取用 ⇒ 401 ⇒ 落 `need_refresh`。
5. 下一轮 `refreshOne` 看到 `acc.RefreshToken == ""` ⇒ 按 L11 判死 `no_refresh_token` ⇒ **一个本来可能还能救的号被打成 dead**。

即使上游确实轮换了 rt(旧值已作废),第 3 步仍然把「库里那份**还有效的** rt」覆盖成 NULL,属于**池侧主动销毁凭据**。这正好撞上 brief L7 的核心立场:「把好号打死是不可逆的损失」。

**建议的修法**(改 `internal/pool/refresh.go`,`refreshOne` 里 `if outcome.Dead` 之后、`return w.applyTokens(...)` 之前插入):

```go
	// ⚠️ **新 token 为空 ⇒ 当作系统级失败**,不许落库。
	//
	// 空 token 落库 = 把库里那份**还有效的** refresh_token 覆盖成 NULL
	// (SetTokens 用 nullString,空串落成 NULL)⇒ 下一轮就会按
	// 「压根没带 refresh_token」把这个**好号**判死。
	//
	// 上游回了 200 却没给 refresh_token 是**上游的毛病**,不是号的毛病
	// ⇒ 状态一律不动,下一轮再来。
	if outcome.AccessToken == "" || outcome.RefreshToken == "" {
		return refreshOutcome{}, errors.New("续期结果里没有新 token")
	}
```

错误文本里不带任何 token 值,符合「错误信息里不回显凭据」。

**可选的加固(更彻底,建议二选一或都做)**:在 `internal/pool/sqlite/sqlite.go:517` 的 `SetTokens` 开头也挡一道 —— `if accessToken == "" || refreshToken == "" { return fmt.Errorf("账号 id=%d: 新 token 不能为空", id) }` —— 这样**任何**调用方都写不进空 token。代价:窄写方法从此不能用来「清空」token(当前无此需求)。

**要连带拍板的事**:brief 里没有这一条(参考实现也没有)。改代码之外,**协调方需要把这条补进 brief/账本**,否则下一个改这块的人会把它当回归删掉。Task 2 的桥包侧也应加一道同样的校验(双保险),但**池侧这道不能省** —— 池侧才拥有「空 rt ⇒ 判死」这条规则,只有池侧能挡住「自己写的 NULL 变成判死依据」这个自噬。

#### I-2 `internal/pool/refresh.go:193-201`(`RefreshOne` 的文档注释)—— 注释与代码行为相反

**问题**:注释写「⚠️ 调用方点名了某个号 ⇒ **不套用「跳过」的规则**:它已经在 `need_refresh`(否则调用方没有理由点名它),续期失败就是失败。」,但代码路径 `RefreshOne` → `refreshOne` → `acc.Status != StatusNeedRefresh ⇒ skipped` ⇒ 返回 **`false`, `err = nil`**。

**为什么是问题**:这是一份**要被 Task 2 与 P4-1 消费的公开 API**(`RefreshWorker` 是本卡交付给下游的主要符号)。注释说「不套用跳过规则」,下游接线的人会以为「返回 false = 判死了」,从而把「状态本来就不对」误当成「号死了」——比如据此把号退池或报警。而真实语义是 `false` 有**两种**含义(被判死 / 被跳过),`err == nil` 也**不区分**。更糟的是,注释与代码矛盾,后来的人读代码会怀疑实现有 bug,可能「顺手修一个」。

**建议的修法**(两处,都在 `internal/pool/refresh.go`):

1. 把 `RefreshOne` 的注释改成与代码一致,并把二义性写明:

```go
// RefreshOne 续期一个指定的账号,返回「它是否回到了池子里」。
//
// ⚠️ **返回值有歧义,调用方要自己再查一次库**:
//   false + err == nil 有**两种**可能 ——
//     ① 这个号被判死了(退池);
//     ② 这个号**已经不是** need_refresh 了(别的 worker 刚处理过 / 人工动过)⇒ 被跳过。
//   要区分只能再 GetAccount 一次看状态。
//   (要一次拿到细结果,得让本方法返回更细的结果 —— 另开卡片。)
//
// ⚠️ 判死时返回 false —— 账号退池了,不在池子里。
```

2. 或者更彻底:**改 `RefreshOne` 的返回形态**(返回 `RefreshOneResult{Skipped, Dead, Refreshed bool}`),但这会改公开 API ⇒ 需要协调方拍板,本卡可先只改注释。

> 注:这段注释在 brief §3.1 的参考实现里**就是错的**(参考实现逐字照抄了它)。实施者如实保留了参考实现并**主动上报**了这一点,处理方式正确;但代码交付出去时,错误注释一起交付了,所以要修。

### Minor

#### M-1 brief §六 P313-M3 的红因描述与实现不自洽(实施者顾虑 1)

- **事实**:brief 写「P313-M3 去掉 `markDead` 的守卫 ⇒ 红因是『**刚被另一个 worker 续期成功的号被打成 dead**』」;实测红因是「判死动作变成一次**系统级失败**(`Failed=1` / `Skipped=0`)」,号**没有**被打成 dead。
- **为什么**:当前 `markDead` 走状态机 `TriggerRefreshFailed`,而它**只在 `need_refresh` 合法**(`internal/pool/state.go:157-160`)⇒ 守卫拿掉后 `cur.Step` 返回 `ErrIllegalTransition` ⇒ 事务回滚 ⇒ 状态没变。
- **推论(比红因不一致更重要)**:brief §二 L8 写的「若不重读,后到的那个会把**刚被另一个 worker 续期成功的号打死**」,在**当前实现下根本不会发生** —— 真正兜住的是**状态机**,不是那道守卫。守卫的真实价值是「**跳过**(正确的计数与语义)」,而不是「防打死」。
- **用例是否仍然守得住**:守得住。T1.6 断言的是 `Skipped=1` / `Failed=0` / `Dead=0` / 状态不是 `dead`;实施者还指出,将来若有人把 `markDead` 改成直接 `SetStatus(dead, ...)` 绕开状态机,这条用例仍会红。⇒ **护栏有效,不必改代码**。
- **建议**:改 **brief / 账本** 的措辞(不是改代码):把 P313-M3 的红因改成「判死动作变成系统级失败(状态机挡住了非法迁移)⇒ `Failed=1`/`Skipped=0`」;把 L8 的表述改成「守卫负责『跳过』语义;状态机是防止非法迁移的第二道防线」。**实施者的判断是对的,不是误判。**

#### M-2 `internal/pool/sqlite/sqlite.go:517` `SetTokens` 用 `nullString` ⇒ 空串落成 NULL(实施者顾虑 6)

- 已被 I-1 覆盖:**根因就是它**。若采纳 I-1 的池侧守卫,这条路径就关掉了;`nullString` 本身与仓库既有口径一致(`InsertAccount` 也这么写),**不必**单独改。

#### M-3 `internal/pool/sqlite/sqlite.go:501` `ORDER BY id ASC` + 只有 status 索引 ⇒ 临时 B-tree(实施者顾虑 5)

- **核实**:已读 `internal/pool/sqlite/schema_index.sql` —— 现有三个索引:`(status)`、`(status, used_count, id)`、`(status, status_until)`。**没有** `(status, id)` ⇒ `ORDER BY id` 用不上索引顺序 ⇒ SQLite 要把符合状态的行排一遍(temp B-tree)再截 LIMIT。
- **判断**:实施者的描述**准确**(与 `ListCandidates` 当初的 `(status, used_count, id)` 问题同构)。`need_refresh` 的行数通常远小于 `fresh`,实际影响很小。
- **建议**:入账本。要彻底解决需给 `schema_index.sql` 加 `CREATE INDEX idx_accounts_status_id ON accounts(status, id);`(加了之后 ORDER BY 就能走索引、LIMIT 可提前停 ⇒ 真正 O(limit))。**schema 文件不在本卡允许改动范围**,故不在本卡修;请协调方决定是否另开卡片。

#### M-4 具体错误码只进内存报告、不落库(实施者顾虑 3)

- brief L14/L18 的**既定口径**(`last_error` 只落状态机短标签,具体码只在报告里)⇒ **不是偏差**。
- 代价是真实的:进程重启后查不到「哪个号为什么死了」。**建议入账本**(要长期留痕得加列/加表,另开卡)。实施者判断准确。

#### M-5 T1.9 的「毒行」手法偏白盒(实施者顾虑 10)

- 依赖 SQLite 的类型亲和行为(INTEGER 列里塞非整数字面量 ⇒ 存成 TEXT ⇒ 扫 `forbidden_count` 报错)。换存储实现(Postgres)这段要重写。
- **接受**:换来的是 P313-M7 真的能变红,且实施者加了「先验毒」防空断言。**建议入账本**(附一句「换库时要重写这条断言」)。

#### M-6 `RefreshOne` 的返回值二义性(实施者顾虑 2 的后半)

- `false + err == nil` 既可能是「判死」也可能是「跳过」,调用方分不清。**与 I-2 同源**:I-2 改注释时把这个二义性写进注释,真正的解法(改返回形态)另开卡片。**建议入账本**。

#### M-7 T1.13 的 200ms 超时偏紧

- 假续期器里用 200ms 超时探测「库没被锁住」。实现正确时这是一次本地 sqlite 读,正常在毫秒级;但在极慢的 CI 上存在**假红**的可能。建议放宽到 1s(不会削弱护栏:锁住时是无界等待,不是慢)。属可选优化。

#### M-8 `internal/pool/refresh_test.go` 新增了共用包级符号 `mustID`

- `mustID` 落在 `package pool_test` 的公共命名空间里,后续别的测试文件若也定义同名 helper 会撞名。建议改名为 `mustAccountID` 之类的更具体名字,或挪进文件内作用域。**可入账本**。

---

## 四、变异自证判定(逐条)

实施者交了 7 条(brief 的 P313-M8/M9 属 Task 2,本卡不做,符合 brief)。报告里每条都有「锚点命中次数 = 1 → 变红 → pristine 副本 `cp` 回去 + md5 校验」,方法与 brief §执行契约·9 一致(没用 `git checkout --`,锚点与脚本放在仓库外)。

| 编号 | 预期变红的测试 | 实测 | **红因是否与 brief 一致** | 判定 |
|---|---|---|---|---|
| P313-M1 | T1.1、T1.7 | 两条都红 | ✅ 「状态回了 fresh 但 token 还是旧的」 | **成立** |
| P313-M2 | T1.5 | 红 | ✅ 「状态被改过的号也被改了(token 被换、last_error 被写)」 | **成立** |
| P313-M3 | T1.6 | 红 | ❌ brief 写「被打成 dead」,实测「变成系统级失败(`Failed=1`/`Skipped=0`),号没被打死」 | **成立但红因措辞不符** ⇒ 见 M-1。**不替它圆场**:brief 那句「会被打死」在当前实现下**不成立**,要改 brief |
| P313-M4 | T1.13 | 红 | ✅ 「外层查询超时 = 事务持写锁把库锁住」 | **成立** |
| P313-M5 | T1.3 | 红 | ✅ 「系统级失败被当成 dead」 | **成立** |
| P313-M6 | T1.8 | 红 | ✅ 「窄写口径被破坏,顺带改了 status/额度/last_error」 | **成立** |
| P313-M7 | T1.9 | 红 | ✅ 「上限不在存储侧生效 ⇒ 排在上限外的那行也被读出来并扫 ⇒ 报错」 | **成立**(且红因正是实施者新加的毒行段 —— 这条比 brief 的判据更强) |

**结论**:变异自证**整体成立**,7 条都真变红,红因 6 条与 brief 逐字对得上;第 3 条红因不同但**用例确实变红、护栏确实有效**,问题出在 brief 的措辞(而非实现的放水)。这条要记进账本并改 brief。

---

## 五、实施者 6 条顾虑的逐条裁决

| # | 顾虑 | 裁决 | 归属 |
|---|---|---|---|
| 1 | P313-M3 的红因描述与实现路径不自洽(拿掉守卫后是「系统级失败」而不是「标记为 dead」) | **实施者判断正确**,不是误判。实测与代码状态机一致(`state.go:157-160`)。⇒ **Minor,入账本 + 改 brief 措辞**,**不进 fix 循环**(代码不必动,用例照样守得住) | M-1 |
| 2 | P313-M7 的测试依赖「毒行」技巧(SQLite 类型亲和) | **接受**。取舍正确:换来了 P313-M7 真能变红,并且加了「先验毒」防空断言。⇒ **Minor,入账本**(换库时要重写) | M-5 |
| 3 | `RefreshOne` 的注释说「不套用跳过规则」但代码**套用了** | **实施者判断正确**(参考实现里注释本身就是错的)。⇒ **必须现在修**(改注释,≤5 行)⇒ 归 **Important**,进 fix 循环;返回值二义性本身 ⇒ Minor 入账本 | I-2 / M-6 |
| 4 | 具体错误码只进内存报告、不落库 | **实施者判断正确**,且这是 brief L14/L18 的既定口径 ⇒ **不是偏差**。⇒ **Minor,入账本** | M-4 |
| 5 | `ListByStatus` 按 `ORDER BY id ASC` 但只有 status 索引 ⇒ 会用临时 B-tree | **实施者判断准确**(已核 `schema_index.sql`,确无 `(status, id)`)。⇒ **Minor,入账本**(彻底解决要改 schema,超出本卡范围) | M-3 |
| 6 | `SetTokens` 用 `nullString` ⇒ 空 token 会把列写成 NULL | **实施者判断正确**,且它**不是纯理论**:与「空 rt ⇒ 判死」这条池侧规则串起来会**打死好号**(链见 I-1)。⇒ **必须现在修**(池侧加守卫)⇒ 归 **Important**,进 fix 循环 | I-1 / M-2 |

> 补充:实施者报告里没有列、但评审发现的一条同族问题 —— `internal/auth/refresh.go:88-90` **只校验 `access_token` 非空,不校验 `refresh_token` 非空**,所以「上游 200 但没给新 rt」是**能发生的**,I-1 不是假想。`internal/auth/**` 不在本卡范围,**不在本卡改**,但 Task 2 的桥包必须知道这件事(见下节)。

---

## 六、⚠️ 无法从 diff 判定(需要跨任务 / 未改动代码的上下文)

1. **Task 2 的桥包会不会把上游原文带进 `outcome.Reason` / `err`** —— 本卡只能规定「必须不含凭据」(`refresh.go` 的接口注释写死了这条),**实现方还没写**。已核 `internal/auth/errors.go:37-43` 的 `sanitizeBody` 会把 `refresh_token` / `access_token` 等字段值替换成 `***`(正则见 `:19-28`)⇒ 只要桥包**不绕过** `APIError.Error()`、不自己去拼 body,凭据就不会进报告。**但桥包若把 `auth.APIError.Raw`(原样响应体)塞进 `Reason`,就会漏** —— 这条要在 Task 2 的验收里查。
2. **Task 2 的桥包是否按「每个号用自己的代理与设备 id」发请求**(brief L12 / §七)—— 本卡不实现桥包,无法判定。桥包必须用 `acc.ProxyURL` / `acc.DeviceID` 建客户端,不能用全局的。
3. **`RefreshOne` 的下游调用方会怎么用返回值** —— P4-1 还没接线。I-2 的注释修法假设调用方「要区分就再查一次库」;若 P4-1 更希望一次拿到细结果,就得改 API 形态 ⇒ 需要协调方拍板。
4. **`accounts` 表有没有 `refresh_token` 为 NULL 的存量账号** —— 若有,它们一旦落 `need_refresh` 就会按 L11 判死(设计如此,但**上线前值得先查一遍存量**,否则会出现一批「上线即死」的号)。本卡改不了数据,只能在 Task 2/P4-1 前提醒。
5. **`idx_accounts_status_id` 复合索引要不要加** —— 会改 `schema_index.sql`(本卡范围外),且要确认迁移路径(现有库怎么补索引)。协调方决定。
6. **git 提交里那条真实邮箱 `lingoox@users.noreply.github.com`** —— 是仓库既有的 `git config` 身份,每个提交都有,**不是本卡引入的**;账本里「git 历史凭据残留」一条正在等用户拍板。本卡不处理,仅提醒。

---

## 七、总体结论

**需要进 fix 循环**(0 Critical / 2 Important)。

- **I-1**(`internal/pool/refresh.go`,`refreshOne`):加「新 token 为空 ⇒ 视为系统级失败、状态与凭据都不动」的守卫(≈6 行,含注释);协调方同时把这条补进 brief/账本,并在 Task 2 的验收清单里加上「桥包也要校验新 rt 非空」。
- **I-2**(`internal/pool/refresh.go`,`RefreshOne`):把与代码相反的注释改成与代码一致,并把 `false + err == nil` 的二义性写进注释(≈5 行)。

两条都在同一个文件、改动量都在个位数行,其余 8 条 Minor 全部入账本即可。
