# P3-13 Task 1 报告 —— 池侧:存储层窄方法 + 续期工作者

- **卡片**:`docs/orchestration/tasks/P3-13.md`(状态字段**未改**,由协调方统一改写)
- **Task**:Task 1(池侧)。**Task 2(桥包 `internal/pool/authrefresh`)**不是本 Task 的,未做、目录未创建。
- **brief**:`.superpowers/sdd/2026-12-02-p3-13-refresh-worker/task-1-brief.md`
- **commit**:`8aa0f26` —— `feat(pool): 后台续期工作者 —— need_refresh 的号自动续期回来`
  / **`0d96000`** —— `fix(pool): 空 token 守卫 + RefreshOne 的返回值语义(评审 I-1 / I-2)`(fix 轮 1,见 §十一)
- **工作目录**:`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **状态**:`DONE_WITH_CONCERNS`(顾虑见 §九 与 §十一·6;实现本身与 brief 一致,顾虑主要是 brief 侧的**红因描述**与一条**下游语义**)

---

## 一、改了什么

只动了 brief 允许的四个文件(报告文件本身除外):

| 文件 | 改动 | 为什么 |
|---|---|---|
| `internal/pool/store.go`(**+22**) | `Store` 接口加两个方法:`ListByStatus(ctx, statuses, limit)` 与 `SetTokens(ctx, id, accessToken, refreshToken)` | ① **L3**:`ListCandidates` 只给 `fresh`、`ListExpired` 只给「自带到期时间」的三种 ⇒ 「按状态取一批」没有别的入口;`ListAccounts` 是全量,账号池一大就把整表(含所有凭据)读进内存。② **L4**:`UpdateAccount` 是**宽写**(连带写 fingerprint_id / device_id / session_id / last_error / proxy_url / proxy_identity)⇒ 「只换两个 token」属于顺带改别的字段,与本仓「窄写」口径相反(`SetQuota` 是这个口径的先例) |
| `internal/pool/sqlite/sqlite.go`(**+43**) | 上面两个方法的实现(`ListByStatus` 插在 `ListExpired` 之后、`// ---- 租约原语 ----` 之前) | 复用包里已有的 `accountColumns` / `scanAccountRows` / `nullString` / `toDBTime` / `mapWriteError` / `checkAffected`,没有另造一份 |
| `internal/pool/refresh.go`(**新建,+342**) | 续期工作者:`RefreshWorker` / `NewRefreshWorker` / `RefreshWorkerOptions` / `TokenRefresher` / `RefreshOutcome` / `RefreshFailure` / `RefreshSweepReport` / `DefaultRefreshInterval` / `DefaultRefreshBatch` | 本卡要补的是「**号怎么回来**」:状态机早就把迁移规则定好了(`TriggerRefreshSucceeded` → `fresh`,`TriggerRefreshFailed` → `dead`),但**没有任何代码去执行它** —— 本文件就是那个执行者 |
| `internal/pool/refresh_test.go`(**新建,+905**) | 15 条测试(T1.1~T1.15),包名 **`pool_test`** | ⚠️ 必须 `pool_test`:同包 import `internal/pool/sqlite` 会成 import cycle。夹具 `insertAccount` / `newQuotaStore` / `ptrInt` **直接复用** `quota_test.go`(同包),没有写第二份 |

### 产出的符号(给 Task 2 用)

```go
// pool.TokenRefresher —— 桥包实现它
RefreshTokens(ctx context.Context, acc Account) (RefreshOutcome, error)

// pool.RefreshOutcome —— 纯数据,不带任何凭据
type RefreshOutcome struct {
    AccessToken  string
    RefreshToken string
    Dead         bool   // 只有账号侧终态才许 true
    Reason       string // 短标签(如 "refresh_token_invalidated"),不是上游原文
}
```

**判死的权限在池侧**:桥包只负责**如实分类**(`err != nil` = 系统级失败 / `outcome.Dead = true` = 账号侧终态),池侧按 `deadCode` 一份规则处置 ⇒ 分类规则只有一份(L13/L17)。

### 实现取舍(与 brief 一致,逐条对齐)

- **网络调用在事务外**(L5):`refreshOne` 先调 `w.refresher.RefreshTokens`,**之后**才开事务。sqlite 的 DSN 带 `_txlock=immediate` 且 `SetMaxOpenConns(1)` ⇒ 事务一开就持写锁,事务里发网络请求会把整库锁住(账本 M91)。
- **事务里重读账号**(L6/L8):`applyTokens` 与 `markDead` 都在事务内 `tx.GetAccount` 再确认「现在还是 `need_refresh`」,否则**跳过,什么都不做**。
- **失败分三类**(L7):成功 ⇒ 落库回 `fresh`;账号侧终态 ⇒ 打 `dead` 退池;系统级失败 ⇒ **状态一动不动**,只记 `Failures`,下一轮再来。
- **「换 token」与「改状态」同一个事务**(L10):`SetTokens` + `SetStatus` 在同一个 `WithTx` 里。
- **空 `refresh_token` ⇒ 判死 `no_refresh_token`,只在池侧判**(L11):`refreshOne` 里先看 `acc.RefreshToken`,桥包不重复这个判断。
- **报告里只有账号 id,没有邮箱**(L14):`RefreshFailure{ID, Reason}`。
- **`last_error` 落状态机的短标签**(L18):`refresh_ok` / `refresh_failed`;具体错误码只进内存里的报告。
- **工作者不自己起 goroutine**(L16):与 `QuotaChecker.Run` / `ExpiryScanner.Run` 一致,谁需要谁 `go worker.Run(ctx, report)`。
- **周期 1 分钟、批量 20**(L15):`DefaultRefreshInterval` / `DefaultRefreshBatch`。

> ⚠️ `internal/pool/refresh.go` 的**实现代码与 brief §3.1 的参考实现逐字一致**(协调方已编译验证过),注释也**一字未删**(那些注释是这一卡的知识)。
> **测试全部自写**:一条都没有抄,也没有白卷式的断言(每条都断言了具体的值)。

---

## 二、测试清单(15 条,每条断言了什么)

文件:`internal/pool/refresh_test.go`(**`package pool_test`**)

| 编号 | 测试名 | 断言的是什么 |
|---|---|---|
| T1.1 | `TestRefreshWorkerRefreshesNeedRefreshAccount` | `need_refresh` 的号续期成功 ⇒ 库里 **access/refresh token 换成新的**、状态 `fresh`、`last_error = "refresh_ok"`、报告 `Candidates=1 / Refreshed=1`(且 `Dead/Failed/Skipped` 都是 0) |
| T1.2 | `TestRefreshWorkerMarksDeadOnDeadOutcome` | 续期返回 `Dead` ⇒ 状态 `dead`、`last_error = "refresh_failed"`、报告 `Dead=1`、`Deaths[0].ID` 是那个 id、`Deaths[0].Reason = "refresh_token_invalidated"` |
| T1.3 | `TestRefreshWorkerKeepsStatusOnTransientFailure` | 续期返回 `err`(网络错)⇒ 状态**仍是** `need_refresh`、**两个 token 一个字节都没变**、报告 `Failed=1 / Failures[0].ID` 是那个 id、`Dead=0`、`Deaths` 为空;**失败原因里不许出现邮箱** |
| T1.4 | `TestRefreshWorkerOnlyTouchesNeedRefreshAccounts` | `fresh` / `in_use` / `banned` / `dead` 的号**不进候选** ⇒ 候选数 0、**续期器一次都没被调**、它们的 status / access_token / refresh_token / last_error **一个字节都没变** |
| T1.5 | `TestRefreshWorkerSkipsWhenStatusChanged` | 候选读出来之后、落库之前状态被改成 `fresh` ⇒ **什么都不动**(状态还是 `fresh`、两个 token 没换、`last_error` 还是别人写的 `changed_elsewhere`)、报告 `Skipped=1 / Refreshed=0` |
| T1.6 | `TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh` | 判死那条路上,事务里重读发现状态已是 `fresh` ⇒ **不判死**:`Dead=0`、`Deaths` 为空、`Skipped=1`、`Failed=0`、状态**不是** `dead` |
| T1.7 | `TestRefreshWorkerRotatesRefreshToken` | 库里的 `refresh_token` 变成**新值**;再模拟一次 401 后第二轮续期,续期器看到的**必须是新值**(证明库里那份真的轮换过了) |
| T1.8 | `TestSetTokensOnlyWritesTokenFields` | `SetTokens` **只**动 `access_token` / `refresh_token` ⇒ `status` / `status_until` / `image_remaining` / `image_reset_at` / `quota_checked_at` / `last_error` / `fingerprint_id` / `device_id` / `session_id` / `proxy_url` / `proxy_identity` / `forbidden_count` / `used_count` / `email` **全都不变** |
| T1.9 | `TestListByStatusFiltersAndLimits` | 只返回指定状态的号;`limit` 上限在**存储侧**生效(见 §五「毒行」段);按 `id` 升序;不限上限时返回全部 5 条;空状态列表返回空 |
| T1.10 | `TestRefreshWorkerOneFailureDoesNotStopSweep` | 3 个号里中间那个失败 ⇒ 其余 2 个照常续期(`Refreshed=2 / Failed=1`),失败那个号状态仍是 `need_refresh` |
| T1.11 | `TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext` | `Run` **立刻**扫第一轮(`Interval` 设 1 小时 ⇒ 只可能来自「立刻扫的那一轮」)、报告回调被调用、ctx 取消后 `Run` 返回 `context.Canceled` |
| T1.12 | `TestRefreshWorkerMarksDeadWhenNoRefreshToken` | `refresh_token` 为空的号 ⇒ **续期器一次都没被调**、判死、`Deaths[0].Reason == "no_refresh_token"`、状态 `dead` |
| T1.13 | `TestRefreshWorkerRefreshesOutsideTransaction` | **续期期间数据库不被锁住**:假续期器在被调用的那一刻用**外层** store 查一次账号(200ms 超时),必须**立刻成功**;若实现把网络调用放进事务 ⇒ sqlite 连接池上限 1 ⇒ 外层查询被卡住 ⇒ 这里红 |
| T1.14 | `TestRefreshWorkerRefreshOne` | `RefreshOne` 续期指定的号 ⇒ 返回 `true`、续期器被调 1 次、库里 token 更新、状态 `fresh`;点一个不存在的号 ⇒ 报错 |
| T1.15 | `TestRefreshWorkerEndToEndAfterUnauthorized` | **全链闭环**:账号走状态机落 `need_refresh` ⇒ `Sweep` ⇒ 回 `fresh` ⇒ **`AcquireLease` 能取到它**、且取到的账号带的是**新的** access_token |

### 测试设施(全部离线)

- `fakeRefresher`:能**逐个账号给不同结果**,能**记录调用次数 / 调用顺序 / 每次看到的 refresh_token**(「压根没被调」也是要断言的事实)。
- `newRefreshWorker`:时钟对齐 `quotaBaseTime`(与存储层的时钟对齐,理由同 `quota_test.go`)。
- `insertWithoutRefreshToken`:⚠️ **不能**用 `quota_test.go` 的 `insertAccount` —— 它会把空的 refresh_token 填成占位值 ⇒ 「空 rt 判死」那条根本没法测。
- `newRefreshStore`:返回一个**自定义 DSN** 的库(T1.9 要另开一条原生连接往库里写「毒行」)。
- **全程没有 `time.Sleep`**:「等一会儿」一律靠注入的时钟 / ctx 取消。
- **本 Task 的续期器是注入的假实现,一个网络请求都不发** ⇒ 不需要 `httptest`;唯一的非假实现是 T1.9 里另开的**本地文件** sqlite 连接(不是网络)。

---

## 三、红 → 绿的真实输出

三个阶段,同一个测试集合(`-run 'TestRefreshWorker|TestSetTokens|TestListByStatus'`):

### 阶段 ①:基线(本卡实现之前 —— HEAD 的 `store.go`/`sqlite.go`,没有 `refresh.go`)

```
# gptrgtry/internal/pool_test [gptrgtry/internal/pool.test]
internal\pool\refresh_test.go:36:60: undefined: pool.RefreshOutcome
internal\pool\refresh_test.go:47:84: undefined: pool.RefreshOutcome
internal\pool\refresh_test.go:52:15: undefined: pool.RefreshOutcome
internal\pool\refresh_test.go:64:45: undefined: pool.TokenRefresher
internal\pool\refresh_test.go:64:71: undefined: pool.RefreshWorkerOptions
internal\pool\refresh_test.go:64:99: undefined: pool.RefreshWorker
internal\pool\refresh_test.go:68:14: undefined: pool.NewRefreshWorker
internal\pool\refresh_test.go:119:81: undefined: pool.RefreshOutcome
internal\pool\refresh_test.go:120:15: undefined: pool.RefreshOutcome
internal\pool\refresh_test.go:126:43: undefined: pool.RefreshWorkerOptions
internal\pool\refresh_test.go:126:43: too many errors
FAIL	gptrgtry/internal/pool [build failed]
FAIL
```

### 阶段 ②:存储层已就位,但 `refresh.go` 换成**空壳**(API 在、行为不在)⇒ 12/15 红

```
=== RUN   TestRefreshWorkerRefreshesNeedRefreshAccount
    refresh_test.go:131: Candidates=0,想要 1
    refresh_test.go:134: Refreshed=0,想要 1
    refresh_test.go:145: status="need_refresh",想要 "fresh"(续期成功就该回池)
    refresh_test.go:148: access_token="old-access-token",想要 "new-access-token"
    refresh_test.go:151: refresh_token="old-refresh-token",想要 "new-refresh-token"
    refresh_test.go:154: last_error="",想要 "refresh_ok"(状态机的短标签)
--- FAIL: TestRefreshWorkerRefreshesNeedRefreshAccount (0.03s)
=== RUN   TestRefreshWorkerMarksDeadOnDeadOutcome
    refresh_test.go:175: Dead=0,想要 1
    refresh_test.go:181: Deaths 有 0 条,想要 1
--- FAIL: TestRefreshWorkerMarksDeadOnDeadOutcome (0.02s)
=== RUN   TestRefreshWorkerKeepsStatusOnTransientFailure
    refresh_test.go:224: Failed=0,想要 1
    refresh_test.go:233: Failures 有 0 条,想要 1
--- FAIL: TestRefreshWorkerKeepsStatusOnTransientFailure (0.02s)
=== RUN   TestRefreshWorkerOnlyTouchesNeedRefreshAccounts
--- PASS: TestRefreshWorkerOnlyTouchesNeedRefreshAccounts (0.02s)
=== RUN   TestRefreshWorkerSkipsWhenStatusChanged
    refresh_test.go:350: Skipped=0,想要 1
    refresh_test.go:361: status="need_refresh",想要 "fresh"
    refresh_test.go:371: last_error="",想要 "changed_elsewhere"(被跳过的号不许被写 last_error)
--- FAIL: TestRefreshWorkerSkipsWhenStatusChanged (0.02s)
=== RUN   TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh
    refresh_test.go:406: Skipped=0,想要 1(状态已经不是 need_refresh ⇒ 跳过)
    refresh_test.go:417: status="need_refresh",想要 "fresh"(不许打成 dead)
--- FAIL: TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh (0.02s)
=== RUN   TestRefreshWorkerRotatesRefreshToken
    refresh_test.go:450: refresh_token="old-refresh-token",想要 "rotated-refresh-token"(旧值已被服务端作废,库里必须换成新值)
    refresh_test.go:461: 续期器被调用了 0 次,想要 2
--- FAIL: TestRefreshWorkerRotatesRefreshToken (0.02s)
=== RUN   TestSetTokensOnlyWritesTokenFields
--- PASS: TestSetTokensOnlyWritesTokenFields (0.02s)
=== RUN   TestListByStatusFiltersAndLimits
--- PASS: TestListByStatusFiltersAndLimits (0.05s)
=== RUN   TestRefreshWorkerOneFailureDoesNotStopSweep
    refresh_test.go:670: Candidates=0,想要 3
    refresh_test.go:673: Refreshed=0,想要 2(一个坏号不该毁掉整轮)
    refresh_test.go:676: Failed=0,想要 1
    refresh_test.go:685: id=1 的 status="need_refresh",想要 "fresh"(失败后面的号要照续)
    refresh_test.go:685: id=3 的 status="need_refresh",想要 "fresh"(失败后面的号要照续)
--- FAIL: TestRefreshWorkerOneFailureDoesNotStopSweep (0.02s)
=== RUN   TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext
    refresh_test.go:719: Run 扫了 0 轮,想要 ≥ 1(必须立刻扫第一轮)
--- FAIL: TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext (0.02s)
=== RUN   TestRefreshWorkerMarksDeadWhenNoRefreshToken
    refresh_test.go:746: Dead=0,想要 1
    refresh_test.go:749: Deaths 有 0 条,想要 1
--- FAIL: TestRefreshWorkerMarksDeadWhenNoRefreshToken (0.02s)
=== RUN   TestRefreshWorkerRefreshesOutsideTransaction
    refresh_test.go:801: 续期器根本没被调用
--- FAIL: TestRefreshWorkerRefreshesOutsideTransaction (0.02s)
=== RUN   TestRefreshWorkerRefreshOne
    refresh_test.go:829: RefreshOne 返回 false,想要 true(续期成功就该回池)
--- FAIL: TestRefreshWorkerRefreshOne (0.02s)
=== RUN   TestRefreshWorkerEndToEndAfterUnauthorized
    refresh_test.go:890: Refreshed=0,想要 1
--- FAIL: TestRefreshWorkerEndToEndAfterUnauthorized (0.02s)
FAIL
FAIL	gptrgtry/internal/pool	0.541s
FAIL
```

> ⚠️ **T1.4 / T1.8 / T1.9 在空壳下仍然绿** —— 这是**语义决定的**,不是测试没盯住:
> T1.4 断言的是**否定性**性质(别的状态不许被碰),T1.8 / T1.9 断言的是**存储层**性质(窄写口径、上限在存储侧)。
> 这三条的另一半由 §四的变异自证盯住。

### 阶段 ③:完整实现(绿)

```
=== RUN   TestRefreshWorkerRefreshesNeedRefreshAccount
--- PASS: TestRefreshWorkerRefreshesNeedRefreshAccount (0.03s)
=== RUN   TestRefreshWorkerMarksDeadOnDeadOutcome
--- PASS: TestRefreshWorkerMarksDeadOnDeadOutcome (0.02s)
=== RUN   TestRefreshWorkerKeepsStatusOnTransientFailure
--- PASS: TestRefreshWorkerKeepsStatusOnTransientFailure (0.02s)
=== RUN   TestRefreshWorkerOnlyTouchesNeedRefreshAccounts
--- PASS: TestRefreshWorkerOnlyTouchesNeedRefreshAccounts (0.03s)
=== RUN   TestRefreshWorkerSkipsWhenStatusChanged
--- PASS: TestRefreshWorkerSkipsWhenStatusChanged (0.02s)
=== RUN   TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh
--- PASS: TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh (0.02s)
=== RUN   TestRefreshWorkerRotatesRefreshToken
--- PASS: TestRefreshWorkerRotatesRefreshToken (0.02s)
=== RUN   TestSetTokensOnlyWritesTokenFields
--- PASS: TestSetTokensOnlyWritesTokenFields (0.02s)
=== RUN   TestListByStatusFiltersAndLimits
--- PASS: TestListByStatusFiltersAndLimits (0.05s)
=== RUN   TestRefreshWorkerOneFailureDoesNotStopSweep
--- PASS: TestRefreshWorkerOneFailureDoesNotStopSweep (0.03s)
=== RUN   TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext
--- PASS: TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext (0.02s)
=== RUN   TestRefreshWorkerMarksDeadWhenNoRefreshToken
--- PASS: TestRefreshWorkerMarksDeadWhenNoRefreshToken (0.02s)
=== RUN   TestRefreshWorkerRefreshesOutsideTransaction
--- PASS: TestRefreshWorkerRefreshesOutsideTransaction (0.02s)
=== RUN   TestRefreshWorkerRefreshOne
--- PASS: TestRefreshWorkerRefreshOne (0.02s)
=== RUN   TestRefreshWorkerEndToEndAfterUnauthorized
--- PASS: TestRefreshWorkerEndToEndAfterUnauthorized (0.03s)
PASS
ok  	gptrgtry/internal/pool	0.639s
```

---

## 四、变异自证(7 条,每条:锚点命中次数 = 1 ⇒ 变红 ⇒ pristine 副本 cp 回去 + md5 校验)

**做法**:锚点/替换文本放在**仓库外**(`D:/tmp/p313-task1/anchors/`),用脚本做**精确一次**替换(命中数 ≠ 1 立即中止);
跑完用 **pristine 副本 `cp` 回去**(全程**没用** `git checkout --`),再 `md5sum` 校验工作区文件与 pristine 一致。
pristine 副本的 md5(4 个文件,变异前后都一样):

| 文件 | md5 |
|---|---|
| `internal/pool/refresh.go` | `923f99e952de63e22600ba1528a29771` |
| `internal/pool/refresh_test.go` | `9620e64ff4d1e5363e1e9fd5def946fc` |
| `internal/pool/store.go` | `f00becf68e08b8f9268274c90bbff4eb` |
| `internal/pool/sqlite/sqlite.go` | `2417cd2afa89e1f19fd1422dcd6658ca` |

### P313-M1 —— 删掉 `applyTokens` 里的 `tx.SetTokens(...)` 那一行

锚点命中次数:**1**。预期变红的测试:**T1.1、T1.7** ⇒ 实测两条都红:

```
=== RUN   TestRefreshWorkerRefreshesNeedRefreshAccount
    refresh_test.go:148: access_token="old-access-token",想要 "new-access-token"
    refresh_test.go:151: refresh_token="old-refresh-token",想要 "new-refresh-token"
--- FAIL: TestRefreshWorkerRefreshesNeedRefreshAccount (0.03s)
=== RUN   TestRefreshWorkerRotatesRefreshToken
    refresh_test.go:450: refresh_token="old-refresh-token",想要 "rotated-refresh-token"(旧值已被服务端作废,库里必须换成新值)
    refresh_test.go:467: 第二次续期看到的 refresh_token="old-refresh-token",想要 "rotated-refresh-token"(库里那份必须已经轮换)
--- FAIL: TestRefreshWorkerRotatesRefreshToken (0.03s)
FAIL
FAIL	gptrgtry/internal/pool	0.273s
```

**红因对上**:状态回了 `fresh` 但 **token 还是旧的** ⇒ 用旧 token 会又 401。
还原后 md5:`923f99e952de63e22600ba1528a29771` = pristine ✓

### P313-M2 —— `applyTokens` 里**不重读**账号(拿事务外那份候选直接判、直接写)

两个锚点,命中次数:**1 / 1**。预期变红的测试:**T1.5** ⇒ 实测红:

```
=== RUN   TestRefreshWorkerSkipsWhenStatusChanged
    refresh_test.go:350: Skipped=0,想要 1
    refresh_test.go:353: Refreshed=1,想要 0(状态已经不是 need_refresh 就别动它)
    refresh_test.go:364: access_token="new-access-token",想要 "old-access-token"(被跳过的号不该换 token)
    refresh_test.go:367: refresh_token="new-refresh-token",想要 "old-refresh-token"(被跳过的号不该换 token)
    refresh_test.go:371: last_error="refresh_ok",想要 "changed_elsewhere"(被跳过的号不许被写 last_error)
--- FAIL: TestRefreshWorkerSkipsWhenStatusChanged (0.03s)
FAIL
FAIL	gptrgtry/internal/pool	0.252s
```

**红因对上**:状态已经被别人改过的号**也被改了**(token 被换、last_error 被写)⇒ 越权。
还原后 md5:`923f99e952de63e22600ba1528a29771` = pristine ✓

### P313-M3 —— `markDead` 里去掉「状态不是 `need_refresh` 就跳过」的守卫

锚点命中次数:**1**。预期变红的测试:**T1.6** ⇒ 实测红:

```
=== RUN   TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh
    refresh_test.go:406: Skipped=0,想要 1(状态已经不是 need_refresh ⇒ 跳过)
    refresh_test.go:409: Failed=1,想要 0
--- FAIL: TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh (0.07s)
FAIL
FAIL	gptrgtry/internal/pool	0.286s
```

**红因对上(与 brief 写的红因有出入,见 §九·1)**:号**没有**被打成 `dead`(状态机挡住了),而是判死动作变成了一次**系统级失败**(`Failed=1` / `Skipped=0`)。
还原后 md5:`923f99e952de63e22600ba1528a29771` = pristine ✓

### P313-M4 —— 把续期调用**挪进事务里**(`WithTx` 内调 refresher)

锚点命中次数:**1**。预期变红的测试:**T1.13** ⇒ 实测红:

```
=== RUN   TestRefreshWorkerRefreshesOutsideTransaction
    refresh_test.go:798: 续期期间数据库被锁住了(外层查询失败):读账号 id=1: context deadline exceeded
--- FAIL: TestRefreshWorkerRefreshesOutsideTransaction (0.23s)
FAIL
FAIL	gptrgtry/internal/pool	0.436s
```

**红因对上**:事务持写锁 ⇒ 外层 store 的查询被卡住(200ms 超时)⇒ 数据库被锁住。
还原后 md5:`923f99e952de63e22600ba1528a29771` = pristine ✓

### P313-M5 —— 系统级失败(`err != nil`)也去判死

锚点命中次数:**1**。预期变红的测试:**T1.3** ⇒ 实测红:

```
=== RUN   TestRefreshWorkerKeepsStatusOnTransientFailure
    refresh_test.go:224: Failed=0,想要 1
    refresh_test.go:227: Dead=1,想要 0(系统级失败不是账号死了)
    refresh_test.go:230: Deaths 有 1 条,想要 0
    refresh_test.go:233: Failures 有 0 条,想要 1
--- FAIL: TestRefreshWorkerKeepsStatusOnTransientFailure (0.07s)
FAIL
FAIL	gptrgtry/internal/pool	0.303s
```

**红因对上**:网络抖一下就把好号打死 ⇒ 不可逆的损失。
还原后 md5:`923f99e952de63e22600ba1528a29771` = pristine ✓

### P313-M6 —— `SetTokens` 写成宽写(连带写 `status` / `last_error` / `image_remaining`)

锚点命中次数:**1**。预期变红的测试:**T1.8** ⇒ 实测红:

```
=== RUN   TestSetTokensOnlyWritesTokenFields
    refresh_test.go:522: status="fresh",想要 "cooldown"(SetTokens 不许碰状态)
    refresh_test.go:528: image_remaining=0xc00020a508,想要 5(SetTokens 不许碰额度)
    refresh_test.go:537: last_error="refresh_ok",想要 "http_429"(SetTokens 不许碰 last_error)
--- FAIL: TestSetTokensOnlyWritesTokenFields (0.03s)
FAIL
FAIL	gptrgtry/internal/pool	0.241s
```

**红因对上**:窄写的口径被破坏 ⇒ 顺带改掉了别的字段。
还原后 md5:`2417cd2afa89e1f19fd1422dcd6658ca` = pristine ✓

### P313-M7 —— `ListByStatus` 不带 `LIMIT`(改成查完在 Go 侧截)

锚点命中次数:**1**。预期变红的测试:**T1.9** ⇒ 实测红:

```
=== RUN   TestListByStatusFiltersAndLimits
    refresh_test.go:641: ListByStatus(库里有毒行)报错:扫描指定状态的账号行: sql: Scan error on column index 12, name "forbidden_count": converting driver.Value type string ("not-a-number") to a int: invalid syntax —— 说明上限不是在存储侧生效的(全表被读进了内存)
--- FAIL: TestListByStatusFiltersAndLimits (0.11s)
FAIL
FAIL	gptrgtry/internal/pool	0.338s
```

**红因对上**:上限不在存储侧生效 ⇒ 全表进内存(排在上限之外的那一行也被读了出来)。
还原后 md5:`2417cd2afa89e1f19fd1422dcd6658ca` = pristine ✓

> ⚠️ 这条变异**光看返回条数是分不出来的** ——「SQL 里 LIMIT」与「查完在 Go 侧截」返回的结果一模一样。
> 为了让它真的能变红,T1.9 加了「**毒行**」段(见 §五)。这也是本 Task 对 brief 的一处**测试侧加强**。

### P313-M8 / P313-M9 —— 属于 Task 2(桥包那侧的错误分类),本 Task 未做。

---

## 五、T1.9 的「毒行」段(为什么它能分出「Go 侧截断」)

光断言「返回条数 ≤ limit」**分不出**上限是在 SQL 里还是在 Go 里实现的(两种实现返回一模一样)。
所以 T1.9 额外做了一件事:

1. 给**排在上限之外**的那一行(第 5 个 `need_refresh`)投毒:另开一条原生 sqlite 连接,
   `UPDATE accounts SET forbidden_count = 'not-a-number' WHERE id = ?`
   —— `forbidden_count` 是 INTEGER 亲和列,这段文本**不是**合法整数字面量 ⇒ SQLite 按 TEXT 存 ⇒ 扫成 `sql.NullInt64` 会**报错**。
2. **先验毒**:不限上限(`limit = 0`)时读那一行**必须报错** —— 不验这一步,毒行要是没毒住,下面那条断言就是空的。
3. `limit = 3` 时**不许报错**:上限在 SQL 里 ⇒ 那行根本没被读出来;上限在 Go 侧 ⇒ 那行会被读出来并扫 ⇒ 报错(见 P313-M7 的实测输出)。

这样「不许把全表读进内存再截」就有了**可观测的后果**,而不是靠约定。

---

## 六、build / vet / test 的真实输出

```
$ go build ./...
(无输出 = 通过)

$ go vet ./...
(无输出 = 通过)

$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.630s
ok  	gptrgtry/internal/auth	0.311s
ok  	gptrgtry/internal/browserfp	0.630s
ok  	gptrgtry/internal/fingerprint	0.625s
ok  	gptrgtry/internal/httpclient	0.858s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.489s
ok  	gptrgtry/internal/mailbox	1.748s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.604s
ok  	gptrgtry/internal/pool	4.714s
ok  	gptrgtry/internal/pool/errmap	0.625s
ok  	gptrgtry/internal/pool/imgquota	0.219s
ok  	gptrgtry/internal/pool/sqlite	3.407s
ok  	gptrgtry/internal/prooftoken	0.802s
ok  	gptrgtry/internal/proxy	0.232s
ok  	gptrgtry/internal/register	0.323s
ok  	gptrgtry/internal/sentinel	0.372s
ok  	gptrgtry/internal/so	0.520s
ok  	gptrgtry/internal/totp	0.472s
ok  	gptrgtry/internal/turnstile	0.723s
ok  	gptrgtry/internal/util	0.610s
```

本卡 15 条测试的逐条结果:

```
$ go test ./internal/pool/ -count=1 -v -run 'TestRefreshWorker|TestSetTokens|TestListByStatus'
--- PASS: TestRefreshWorkerRefreshesNeedRefreshAccount (0.07s)
--- PASS: TestRefreshWorkerMarksDeadOnDeadOutcome (0.07s)
--- PASS: TestRefreshWorkerKeepsStatusOnTransientFailure (0.07s)
--- PASS: TestRefreshWorkerOnlyTouchesNeedRefreshAccounts (0.08s)
--- PASS: TestRefreshWorkerSkipsWhenStatusChanged (0.07s)
--- PASS: TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh (0.07s)
--- PASS: TestRefreshWorkerRotatesRefreshToken (0.08s)
--- PASS: TestSetTokensOnlyWritesTokenFields (0.07s)
--- PASS: TestListByStatusFiltersAndLimits (0.09s)
--- PASS: TestRefreshWorkerOneFailureDoesNotStopSweep (0.08s)
--- PASS: TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext (0.07s)
--- PASS: TestRefreshWorkerMarksDeadWhenNoRefreshToken (0.07s)
--- PASS: TestRefreshWorkerRefreshesOutsideTransaction (0.07s)
--- PASS: TestRefreshWorkerRefreshOne (0.07s)
--- PASS: TestRefreshWorkerEndToEndAfterUnauthorized (0.07s)
PASS
ok  	gptrgtry/internal/pool	1.294s
```

---

## 七、索引版 gofmt 的真实输出

`core.autocrlf=true` ⇒ 工作区是 CRLF、索引是 LF ⇒ **验格式要看索引**:

```
$ git show :internal/pool/refresh.go | gofmt -d
$ git show :internal/pool/refresh_test.go | gofmt -d
$ git show :internal/pool/store.go | gofmt -d
$ git show :internal/pool/sqlite/sqlite.go | gofmt -d
(四个都**没有任何输出** = 索引版全部干净)
```

> ⚠️ **没有对全仓库跑 `gofmt -w`**。工作区里 `gofmt -l` 会把 `store.go` / `sqlite.go` 报出来 —— 那是 **CRLF 造成的假阳性**(那两个文件本来就是 CRLF),不是格式问题;索引版是干净的。

---

## 八、约束自查

| 约束 | 自查结果 |
|---|---|
| 真实凭据只走环境变量/命令行 | ✅ 代码、测试、文档、提交里**没有**真实邮箱/密码/token/TOTP 密钥/代理口令。测试里只有 `test-access-token` / `old-access-token` / `new-access-token` / `test-refresh-token` / `rotated-refresh-token` 这类占位值,邮箱全是 `example.com` |
| 测试全部离线 | ✅ 本 Task 的续期器是**注入的假实现**,**一个网络请求都不发**;唯一的非假实现是 T1.9 里另开的**本地文件** sqlite 连接(不是网络)。**没有**任何测试访问 `chatgpt.com` / `auth.openai.com` 或别的真实域名 |
| 不实现手机短信验证码 | ✅ 没碰 |
| 临时辅助工具用完即删、不提交 | ✅ 变异脚本/锚点/pristine 副本全在**仓库外** `D:/tmp/p313-task1/`,跑完已删;仓库里没留任何临时文件 |
| 注释与文档用中文;句号全角、逗号冒号半角 | ✅ 新增注释全部照仓库风格(账本 M299) |
| 错误信息里不回显凭据 | ✅ 报告里只有**账号 id**;`RefreshFailure.Reason` 系统级失败时是 `err.Error()`(由实现方保证不含凭据,接口注释里写死了这条);T1.3 额外断言了失败原因里**没有邮箱** |
| 完工前 `go build ./... && go vet ./... && go test ./... -count=1` 全绿 | ✅ 见 §六 |
| 提交信息末尾带 `Co-Authored-By` | ✅ |
| 协调方提交用显式路径,绝不 `git add -A` | ✅ `git add -- <4 个路径>` + `git commit -F <msgfile> -- <4 个路径>` |
| 测试不许 `time.Sleep` | ✅ 全程没有 `sleep`;「等一会儿」靠注入的时钟 / ctx 取消 / ticker |
| 只动 brief 允许的四个文件 | ✅ 代码只动了那四个(另加本报告文件)。**没动**:`internal/pool/state.go`(状态机)、`internal/auth/**`、`internal/pool/errmap/**`、`internal/pool/imgquota/**`、`docs/orchestration/tasks/P3-13.md`、`docs/orchestration/deferred-minors.md` |
| 不创建 `internal/pool/authrefresh` | ✅ Task 2 的目录**没有**创建,`internal/auth/**` **一个字节没碰** |
| 变异自证:先打锚点命中次数、≠1 立即中止;用 pristine `cp` 还原 + md5 校验;全程不用 `git checkout --` | ✅ 见 §四(7 条全部命中 1、全部变红、还原后 md5 与 pristine 一致) |

**工作区里另有一个不是我产生的未跟踪文件**:`docs/orchestration/logs/2026-12-03.md`(别的会话留下的)。**原样留着,没碰。**

---

## 九、顾虑清单

1. **P313-M3 的红因与 brief 写的不完全一样(实测差异,不是测试放水)。**
   brief 说这条变异的红因是「刚被另一个 worker 续期成功的号**被打成 dead**」;
   但当前实现里 `markDead` 走的是状态机 `TriggerRefreshFailed`,而它**只在 `need_refresh` 合法**
   ⇒ 守卫拿掉后 `cur.Step` 返回 `ErrIllegalTransition` ⇒ 事务回滚 ⇒ 号**不会**被打死,
   实际后果是「判死动作变成一次系统级失败」(`Failed=1` / `Skipped=0`)。
   ⇒ **用例照样变红**(断言的是 `Skipped=1` / `Failed=0` / `Dead=0` / 状态不是 `dead`),
   而且**将来若有人把 `markDead` 改成直接 `SetStatus(dead, ...)` 绕开状态机,这条用例仍然会红**
   (状态会变成 `dead` + `Skipped/Failed` 不对)⇒ 护栏有效。
   但 brief 那句「会被打死」在**当前**实现下**发生不了**,记录在此以免验收时对不上。

2. **`RefreshOne` 的注释与代码有出入(参考实现里就有的,本 Task 未改)。**
   brief §3.1 的注释写「调用方点名了某个号 ⇒ **不套用「跳过」的规则**」,但代码路径仍走 `refreshOne` 的
   「状态不是 `need_refresh` 就 skipped」守卫 ⇒ 对一个已经不是 `need_refresh` 的号,
   `RefreshOne` 返回 **`false`、err = nil**。
   ⇒ 调用方拿到 `false` **分不清**「被判死了」还是「状态本来就不对(跳过)」。
   **本 Task 保留了参考实现的代码**(没擅自改语义),但 **Task 2 / P4-1 接线时要注意**:
   若要区分,得让 `RefreshOne` 返回更细的结果(另开卡片)。

3. **具体错误码只进内存里的报告,没有落库。**
   `last_error` 落的是状态机短标签(`refresh_ok` / `refresh_failed`),`refresh_token_invalidated` 这类
   **具体错误码只在 `RefreshSweepReport.Deaths` 里** ⇒ **进程重启后查不到「哪个号为什么死了」**。
   要长期留痕得加列/加表(另开卡片)。这是 brief L14/L18 的既定口径,不是本 Task 的偏差。

4. **`SetTokens` 用 `nullString`:空串会落成 SQL NULL。**
   若某个续期器返回了空的 access/refresh token(理论上不该发生),库里那份会被**清成 NULL**。
   ⇒ Task 2 的桥包实现里值得加一道「新 token 非空」的校验(池侧接口没有表达「新 token 为空」的手段)。

5. **`ListByStatus` 的排序是 `id ASC`,而 `idx_accounts_status` 只覆盖 `status`。**
   ⇒ SQLite 会对「符合状态的行」做一次**临时 B 树排序**再截 LIMIT,DB 侧严格说不是 O(limit)
   (与 `ListCandidates` 当初遇到的 `(status, used_count, id)` 复合索引问题**同构**)。
   `need_refresh` 的行数通常远小于 `fresh`,实际影响很小;要彻底解决需要给
   `schema_index.sql` 加一个 `(status, id)` 复合索引 —— **schema 文件不在本 Task 的允许改动范围里**
   (改动会动 schema),故记为顾虑,建议协调方决定是否另开卡片。

6. **`auth.Client.Refresh` 不吃 ctx ⇒ 续期请求不可取消**(brief 的下游义务 4)。
   池侧接口吃 ctx,但桥包拿不到可取消的请求 ⇒ 批量大时没法及时中断。**另开卡片**给 `internal/auth` 加带 ctx 的入口。

7. **分布式并发**(brief 的下游义务 2):本卡的守卫(L8)只挡得住「另一个 worker **已经改完状态**」这一种;
   两个节点**同时**发起续期时,后到的那个拿到 400 `invalid_grant`,它的判死会被事务内重读挡住(前一个已把状态改成 `fresh`);
   但**若前一个写库失败**,号就会带着一份**已被作废的** refresh_token 留在 `need_refresh`
   ⇒ 分布式阶段要用**租约 / CAS 认领**。本 Task 没做(也不该做)。

8. **`access_token` 的到期时刻没有落库** ⇒ 想做「提前续期」得先加列(另开卡片)。本 Task 未涉及。

9. **本卡不接线**:P4-1 要 `go worker.Run(ctx, report)` 把它挂起来 —— 本卡**只交付库,不接线**
   (与 `QuotaChecker` / `ExpiryScanner` 的现状一致)。

10. **T1.9 用了「毒行」这种偏白盒的手法**(往 INTEGER 列里塞文本让它扫不出来)。
    它的好处是让 P313-M7 那条变异真的能变红;代价是**依赖 SQLite 的类型亲和行为**。
    如果将来换存储实现(Postgres),这段断言要重写。**已知取舍**,记录在此。

---

## 十、给下游的提醒(不改代码,只是提醒)

- **Task 2(桥包 `internal/pool/authrefresh`)**:实现 `pool.TokenRefresher` 即可;
  `err != nil` = **系统级失败**(池侧**不会**因此打死号);`outcome.Dead = true` + `err = nil` = 账号侧终态;
  `outcome.Reason` 填**短标签**(具体错误码),**上游原文一律不进**;
  **「有没有 refresh_token」的判断在池侧**(`refreshOne` 里已经判了),桥包**不要重复**;
  分类规则(`400 refresh_token_invalidated` / `invalid_grant`、`403 account_deactivated` ⇒ 死;
  网络错 / 5xx / 解析错 ⇒ 不死)只写在桥包的 `deadCode` 里**一份**。
- **P4-1(网关)**:`go worker.Run(ctx, report)`;`report` 回调可以给 nil。
- **P5(分布式)**:见 §九·7。

---
---

# 十一、fix 轮 1 —— 评审的 2 条 Important

- **评审**:`docs/orchestration/reports/P3-13-task1-review.md`(规格符合性 ✅ / 代码质量 ❌;0 Critical、**2 Important**)
- **本轮 commit**:`0d96000` —— `fix(pool): 空 token 守卫 + RefreshOne 的返回值语义(评审 I-1 / I-2)`
- **改动文件**:`internal/pool/refresh.go` / `internal/pool/refresh_test.go` / `internal/pool/sqlite/sqlite.go`
  (+ 本报告文件)。**没动**:`internal/auth/**`、`internal/pool/state.go`、`internal/pool/errmap/**`、
  `internal/pool/imgquota/**`;**没创建** `internal/pool/authrefresh/`;**没改**卡片的状态字段。
- **8 条 Minor**:按协调方指示**一条都不改代码**(入账本由协调方统一记)。

---

## 十一·1 I-1 —— 池侧缺「新 token 为空」的守卫(会把**好号**打死)

### 改法与改完后的代码位置

| 位置 | 改了什么 |
|---|---|
| `internal/pool/refresh.go:251-261`(`refreshOne`) | 在 `if outcome.Dead { ... }` **之后**、`return w.applyTokens(...)` **之前**插入空 token 守卫:`if outcome.AccessToken == "" \|\| outcome.RefreshToken == "" { return refreshOutcome{}, errors.New("续期结果里没有新 token") }` —— **当作系统级失败**,状态与凭据**都不动**,下一轮再来。错误文本是固定文案,**不带任何 token 值** |
| `internal/pool/sqlite/sqlite.go:523-528`(`SetTokens`) | **根因**上的第二道防线:开头挡一道 `if accessToken == "" \|\| refreshToken == "" { return fmt.Errorf("账号 id=%d: 新 token 不能为空", id) }` —— 任何调用方都写不进空 token。错误文本里**只有账号 id**,不带 token 值 |

**为什么两道都要**:池侧那道决定「**这是系统级失败,状态不动**」(语义);
存储层那道保证「**凭据永远不会被写成 NULL**」(根因)。
只加存储层那道 ⇒ 空 token 会变成一次**事务里的失败**(状态倒是不变,但错误语义含糊、而且判死原因会变成存储层的报错);
只加池侧那道 ⇒ 别的调用方仍可能把 token 写空。**两道都在,链就断了。**

### 新增测试

| 编号 | 测试名 | 位置 | 断言的是什么 |
|---|---|---|---|
| **T1.17** | `TestRefreshWorkerRejectsEmptyRefreshToken` | `refresh_test.go:920` | 续期返回 `outcome{AccessToken:"new-access-token", RefreshToken:""}` ⇒ 报告 **`Failed=1`**、`Refreshed=0`、`Dead=0`、`Failures[0].ID` 是那个 id、**失败原因是池侧守卫那句固定文案**;**状态仍是 `need_refresh`**;**库里两个 token 一个字节都没变**(`old-access-token` / `old-refresh-token`);**续期器被调了 1 次**(不是 0 次 —— 续期**试过了**,只是结果不完整) |
| **T1.16** | `TestRefreshWorkerRejectsEmptyAccessToken` | `refresh_test.go:982` | 同上,只是空的是 **access_token**(`outcome{AccessToken:"", RefreshToken:"new-refresh-token"}`) |
| **T1.18** | `TestSetTokensRejectsEmptyTokens` | `refresh_test.go:1036` | `SetTokens` 传空 token(**空 access / 空 refresh / 两个都空**三种)⇒ **报错**;错误里**有账号 id**、**没有任何 token 值**;**库里的行一个字段都没变**(access_token / refresh_token / status / last_error / updated_at 前后全等) |
| **T1.19** | `TestRefreshWorkerRefreshOneReportsCurrentFreshness` | `refresh_test.go:1101` | I-2 新语义的断言:点名一个 **`fresh`** 的号 ⇒ 返回 **`true`**、**续期器一次都没被调**、token 没被动;点名一个 **`dead`** 的号 ⇒ 返回 **`false`**、续期器 0 次;点名一个 `need_refresh` 的号而续期说它死了 ⇒ 返回 **`false`**、号被打成 `dead` |

> ⚠️ **T1.14 的原有断言一条都没改弱**:它仍然断言「续期成功 ⇒ 返回 `true` + token 更新 + 状态 `fresh`」,
> 现在**继续要过**(已实测 PASS)。T1.19 是**新增**的一条,专门覆盖新语义。

### P313-M10 变异自证

**变异**:把 `refreshOne` 里那条空 token 守卫**整段删掉**。
**做法**:锚点与替换文本在**仓库外** `D:/tmp/p313-task1/anchors/`,脚本做**精确一次**替换(命中数 ≠ 1 立即中止);
还原用 **pristine 副本 `cp` 回去 + `md5sum` 校验**(全程**没用** `git checkout --`)。

```
=================== P313-M10 ===================
目标文件: internal/pool/refresh.go
--- 变异前 md5 ---
da0ff91755ebf49e3b24eb1106e242a1 *.../internal/pool/refresh.go
--- 锚点命中次数(必须 = 1)---
锚点命中次数: 1
变异已写入: .../internal/pool/refresh.go
--- 变异后 go test -run 'TestRefreshWorkerRejectsEmpty' ---
=== RUN   TestRefreshWorkerRejectsEmptyRefreshToken
    refresh_test.go:960: Failures[0].Reason="账号 id=1: 新 token 不能为空",想要 "续期结果里没有新 token"(池侧的空 token 守卫)
--- FAIL: TestRefreshWorkerRejectsEmptyRefreshToken (0.07s)
=== RUN   TestRefreshWorkerRejectsEmptyAccessToken
    refresh_test.go:1015: Failures[0].Reason="账号 id=1: 新 token 不能为空",想要 "续期结果里没有新 token"
--- FAIL: TestRefreshWorkerRejectsEmptyAccessToken (0.07s)
FAIL
FAIL	gptrgtry/internal/pool	0.371s
FAIL
--- 还原(cp pristine)+ md5 校验 ---
da0ff91755ebf49e3b24eb1106e242a1 *.../internal/pool/refresh.go
da0ff91755ebf49e3b24eb1106e242a1 */d/tmp/p313-task1/pristine/refresh.go
```

**红因**:池侧守卫没了 ⇒ 改成**存储层**那道在挡(错误文案从「续期结果里没有新 token」变成「账号 id=1: 新 token 不能为空」)⇒ 用例红。

> ⚠️ **与协调方给的红因有出入(重要,记录在此)**:协调方写的红因是
> 「空 token 被落库(`refresh_token` 变成 NULL)⇒ **状态却回了 `fresh`** ⇒ 断言『状态仍是 need_refresh』红」。
> **在 I-1 的第二道防线(存储层守卫)存在的前提下,这个红因发生不了** ——
> 两道守卫都会挡住落库,库里那份凭据**在任何一种情况下都不会被写成 NULL**,
> 状态也不会回到 `fresh` ⇒ 差异只在**是哪一道在挡**(错误文案)。
> ⇒ 所以 **T1.16/T1.17 额外断言了「失败原因是池侧守卫那句固定文案」** ——
> 那是「池侧守卫在不在」**唯一的可观测抓手**(断言的是池自己的文案,不含任何凭据)。
>
> 为了把协调方说的那条链**完整演示**一遍(证明它真能走通),补跑了**一条补充变异 P313-M10b**:
> **两道守卫都删掉** ⇒ 这时红因就是协调方写的那一条:

```
=================== P313-M10b(补充)===================
--- 锚点命中次数(两个都必须 = 1)---
锚点命中次数: 1
锚点命中次数: 1
--- 变异后 go test -run 'TestRefreshWorkerRejectsEmpty' ---
=== RUN   TestRefreshWorkerRejectsEmptyRefreshToken
    refresh_test.go:942: Failed=0,想要 1(空 token 是系统级失败)
    refresh_test.go:945: Refreshed=1,想要 0(空 token 不许落库)
    refresh_test.go:953: Failures 有 0 条,想要 1
    refresh_test.go:970: status="fresh",想要 "need_refresh"(空 token 不许改状态)
    refresh_test.go:973: access_token="new-access-token",想要 "old-access-token"(库里那份凭据一个字节都不能变)
    refresh_test.go:976: refresh_token="",想要 "old-refresh-token"(空 token 落库会把这份**还有效**的凭据写成 NULL)
--- FAIL: TestRefreshWorkerRejectsEmptyRefreshToken (0.03s)
=== RUN   TestRefreshWorkerRejectsEmptyAccessToken
    refresh_test.go:1003: Failed=0,想要 1
    refresh_test.go:1006: Refreshed=1,想要 0
    refresh_test.go:1012: Failures 有 0 条,想要 1
    refresh_test.go:1023: status="fresh",想要 "need_refresh"(空 token 不许改状态)
    refresh_test.go:1026: access_token="",想要 "old-access-token"
    refresh_test.go:1029: refresh_token="new-refresh-token",想要 "old-refresh-token"
--- FAIL: TestRefreshWorkerRejectsEmptyAccessToken (0.02s)
FAIL
FAIL	gptrgtry/internal/pool	0.270s
FAIL
--- 还原(cp pristine)+ md5 校验 ---
da0ff91755ebf49e3b24eb1106e242a1 *.../internal/pool/refresh.go
da0ff91755ebf49e3b24eb1106e242a1 */d/tmp/p313-task1/pristine/refresh.go
91d490e08aeb0a662256ee6a7804abd9 *.../internal/pool/sqlite/sqlite.go
91d490e08aeb0a662256ee6a7804abd9 */d/tmp/p313-task1/pristine/sqlite.go
```

⇒ `status="fresh"` + `refresh_token=""`(= NULL)—— 评审 I-1 说的那条链**确实能走通**,
两道守卫把它堵住了。**P313-M10b 是补充证据,不在 brief 的变异清单里**(编号沿用 M10b 以免与账本的 Mnnn 混)。

---

## 十一·2 I-2 —— `RefreshOne` 的文档注释与代码行为相反

### 改法与改完后的代码位置

| 位置 | 改了什么 |
|---|---|
| `internal/pool/refresh.go:193-204`(`RefreshOne` 的文档注释) | **整体重写**:返回值看的是「**这个号现在的状态**(`fresh` ⇒ 能取号 ⇒ true)」;「续期成功 ⇒ fresh ⇒ true」;「被判死 ⇒ dead ⇒ false」;「已经不是 need_refresh ⇒ 什么都没做,返回值按它现在的状态算」;「点名了一个不是 need_refresh 的号**不算错误**,这与 Sweep 的语义一致」 |
| `internal/pool/refresh.go:205-227`(`RefreshOne` 的函数体) | **API 形态不变**(仍是 `(bool, error)`),但 bool 的含义定死成「现在是不是 fresh」:调完 `refreshOne` 之后**重读一次账号**,`return cur.Status == StatusFresh, nil`。原实现返回 `!outcome.skipped && !outcome.dead` ⇒ `false + err == nil` 有**两种**含义(判死 / 跳过),调用方分不清 —— 现在**没有**这种歧义了 |

**为什么这么定**:下游(P4-1)最需要回答的问题是「**这个号现在还能不能取号**」,
而不是「它是被判死了还是被跳过了」—— 后者要回答得再查一次库。
`RefreshOne` 直接把「现在是不是 fresh」这个**最有用的答案**给出去,歧义自然消失。

### 连带影响

- `RefreshOne` 对**一个不是 `need_refresh` 的号** ⇒ **什么都不做**(续期器 0 次),
  返回值按它现在的状态算(`fresh` ⇒ true,`dead` ⇒ false)。**不算错误**。
- `T1.14`(原有)的断言一条没改弱,继续 PASS。

---

## 十一·3 fix 轮 1 的 build / vet / test 真实输出

```
$ go build ./...
BUILD OK

$ go vet ./...
VET OK

$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.560s
ok  	gptrgtry/internal/auth	0.298s
ok  	gptrgtry/internal/browserfp	0.645s
ok  	gptrgtry/internal/fingerprint	0.654s
ok  	gptrgtry/internal/httpclient	0.892s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.430s
ok  	gptrgtry/internal/mailbox	1.828s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.615s
ok  	gptrgtry/internal/pool	4.757s
ok  	gptrgtry/internal/pool/errmap	0.620s
ok  	gptrgtry/internal/pool/imgquota	0.254s
ok  	gptrgtry/internal/pool/sqlite	2.934s
ok  	gptrgtry/internal/prooftoken	0.744s
ok  	gptrgtry/internal/proxy	0.213s
ok  	gptrgtry/internal/register	0.325s
ok  	gptrgtry/internal/sentinel	0.366s
ok  	gptrgtry/internal/so	0.588s
ok  	gptrgtry/internal/totp	0.485s
ok  	gptrgtry/internal/turnstile	0.774s
ok  	gptrgtry/internal/util	0.623s
```

本卡 **19 条**测试(15 条原有 + 4 条新增)逐条:

```
--- PASS: TestRefreshWorkerRefreshesNeedRefreshAccount (0.06s)
--- PASS: TestRefreshWorkerMarksDeadOnDeadOutcome (0.07s)
--- PASS: TestRefreshWorkerKeepsStatusOnTransientFailure (0.07s)
--- PASS: TestRefreshWorkerOnlyTouchesNeedRefreshAccounts (0.07s)
--- PASS: TestRefreshWorkerSkipsWhenStatusChanged (0.06s)
--- PASS: TestRefreshWorkerDoesNotMarkDeadWhenAlreadyFresh (0.07s)
--- PASS: TestRefreshWorkerRotatesRefreshToken (0.08s)
--- PASS: TestSetTokensOnlyWritesTokenFields (0.07s)
--- PASS: TestListByStatusFiltersAndLimits (0.17s)
--- PASS: TestRefreshWorkerOneFailureDoesNotStopSweep (0.03s)
--- PASS: TestRefreshWorkerRunSweepsImmediatelyAndStopsOnContext (0.02s)
--- PASS: TestRefreshWorkerMarksDeadWhenNoRefreshToken (0.02s)
--- PASS: TestRefreshWorkerRefreshesOutsideTransaction (0.02s)
--- PASS: TestRefreshWorkerRefreshOne (0.03s)
--- PASS: TestRefreshWorkerEndToEndAfterUnauthorized (0.03s)
--- PASS: TestRefreshWorkerRejectsEmptyRefreshToken (0.02s)
--- PASS: TestRefreshWorkerRejectsEmptyAccessToken (0.02s)
--- PASS: TestSetTokensRejectsEmptyTokens (0.03s)
--- PASS: TestRefreshWorkerRefreshOneReportsCurrentFreshness (0.03s)
PASS
ok  	gptrgtry/internal/pool	1.211s
```

## 十一·4 fix 轮 1 的索引版 gofmt 真实输出

```
$ git show :internal/pool/refresh.go | gofmt -d
$ git show :internal/pool/refresh_test.go | gofmt -d
$ git show :internal/pool/sqlite/sqlite.go | gofmt -d
(三个都**没有任何输出** = 索引版全部干净)
```

## 十一·5 fix 轮 1 的约束自查

| 约束 | 结果 |
|---|---|
| 只动允许的文件 | ✅ `internal/pool/refresh.go` / `internal/pool/refresh_test.go` / `internal/pool/sqlite/sqlite.go` + 本报告;**没动** `internal/auth/**`、`state.go`、`errmap/**`、`imgquota/**`;**没创建** `internal/pool/authrefresh/` |
| 8 条 Minor 不改代码 | ✅ 一条都没改 |
| 错误信息里不回显凭据 | ✅ 池侧固定文案「续期结果里没有新 token」不含任何值;存储层「账号 id=%d: 新 token 不能为空」**只有 id**。T1.18 专门断言错误里**不出现任何 token 值** |
| 测试不许 `time.Sleep` / 不许访问真实域名 | ✅ 新增 4 条测试没有 `Sleep`、不发任何请求(续期器是注入的假实现) |
| 注释中文;句号全角、逗号冒号半角 | ✅ |
| 提交用显式路径,带 `Co-Authored-By` | ✅ `git add -- <3 个路径>` + `git commit -F <msgfile> -- <3 个路径>` |
| 变异还原用 pristine + md5,不用 `git checkout --` | ✅ P313-M10 / M10b 各跑一轮,还原后 md5 与 pristine 一致(输出见 §十一·1) |
| 临时工具用完即删 | ✅ 全部在仓库外 `D:/tmp/p313-task1/`,跑完已删 |

## 十一·6 fix 轮 1 的顾虑

1. **P313-M10 的红因与协调方给的不一样(见 §十一·1 的说明)**:因为 I-1 同时要求了存储层那道,
   「空 token 落库 ⇒ 状态却回了 fresh」这个红因**在有存储层守卫时发生不了**;
   池侧守卫在不在的唯一可观测抓手是**失败原因的文案** ⇒ T1.16/T1.17 断言了那句固定文案。
   **这不是为了让用例变红而写死文案**:那句文案是池侧守卫**自己**的契约(固定、不含凭据),
   且断言的是**错误原因**而不是行为后果 —— 行为后果(状态不动、凭据不变)在**两道守卫都在**时本来就一样。
   为把协调方说的链完整演示,补跑了 P313-M10b(两道都删)⇒ 红因与协调方写的**逐字对上**。
2. **`SetTokens` 从此不能用来「清空」token**(评审已预告这个代价)。当前**没有**这种需求;
   若将来要「注销一个号的凭据」,得另开一条**语义不同**的方法(比如 `ClearTokens`),
   不要把 `SetTokens` 的守卫放宽 —— 放宽就会把「空 rt ⇒ 判死」那条规则重新变成自噬。
3. **`RefreshOne` 的返回语义变了**(`false` 现在唯一意味着「这个号现在不是 fresh」):
   下游(P4-1)若按旧语义理解「false = 号死了」,行为会变 —— 但**旧语义本来就是错的**
   (它分不清「判死」和「跳过」)⇒ 这次是**修正**,不是**破坏**。
   ⚠️ Task 2 若已经按旧语义写了调用方,需要同步改。
4. **`RefreshOne` 现在会多查一次库**(续期后再 `GetAccount` 一次)。sqlite 连接池上限 1,
   这次查询在事务**外**(续期事务已提交/回滚)⇒ 不会死锁;代价是每调用一次多一次本地读。
5. **存量数据**:`accounts` 表里若已有 `refresh_token` 为 NULL 的账号,它们一旦落 `need_refresh`
   仍会按 L11 判死(设计如此)⇒ 上线前值得先查一遍存量,否则会出现一批「上线即死」的号
   (评审 §六·4 提过,本卡改不了数据)。
