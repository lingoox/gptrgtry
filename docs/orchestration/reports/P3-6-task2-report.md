# P3-6 Task 2 实施报告 —— 额度巡检器 + imgapi 桥接

> **卡片**：[P3-6](../tasks/P3-6.md) 的 Task 2
> **需求书**：`.superpowers/sdd/2026-12-02-p3-6-quota-inspection/task-2-brief.md`
> **实施提交**：`15a0ded34257a93ab99021bd9b2f7dc347535166`
> **前置**：Task 1 已验收通过（`0b4d2ce` + `e867cfa`），本 Task 消费它改好的
> `pool.Store.SetQuota(ctx, id, remaining *int, resetAt time.Time) error`。
> **状态**：DONE_WITH_CONCERNS（实现与 21 条测试全绿、14 条变异全部自证变红；
> 顾虑集中在「方案没写到的边角」与「一处红因与 brief 表述的对齐」，详见 §七、§八）

---

## 一、结论速览

| 项 | 结果 |
|---|---|
| 新增文件 | 4 个（`internal/pool/quota.go`、`internal/pool/quota_test.go`、`internal/pool/imgquota/imgquota.go`、`internal/pool/imgquota/imgquota_test.go`） |
| 改动文件 | **0 个既有文件**（本 Task 完全不碰 Task 1 的产物与 `internal/imgapi`） |
| 新增测试 | **21 条**（`quota_test.go` 15 条 = T2.1~T2.15；`imgquota_test.go` 6 条 = T2.16~T2.21） |
| 变异自证 | **M3 ~ M16 共 14 条，全部变红**，红因与 brief §六 一致；另补跑 **M5b**（见 §六 M5 条） |
| `go build ./... && go vet ./... && go test ./... -count=1` | **全绿**（21 个包 ok / no test files） |
| `git show :<file> \| gofmt -d`（4 个新文件） | **空**（格式干净） |
| L1 边界自检 | `go list -deps ./internal/pool/` 里**没有** `internal/imgapi` ✅ |

---

## 二、改了哪些文件、每一处改动的「为什么」

### 2.1 `internal/pool/quota.go`（新增，package `pool`）

**为什么要有这个文件**：账号表里 `image_remaining` / `image_reset_at` / `quota_checked_at`
三个字段**至今没有任何代码往里写** —— 本文件是那根线的巡检端。

**内容**：按 brief §4.1 逐字实现（参考实现照抄），对外暴露：
`QuotaInfo` / `QuotaProber` / `QuotaFailure` / `QuotaSweepReport` /
`QuotaChecker` / `QuotaCheckerOptions` / `DefaultQuotaInterval` / `DefaultQuotaDelay` /
`NewQuotaChecker` / `(*QuotaChecker).Refresh` / `(*QuotaChecker).Sweep` / `(*QuotaChecker).Run`。

**几个「为什么」在注释里写死了**（这些是方案 L5~L13 的落点）：

- `QuotaInfo.Remaining` 是 `*int`（L4）—— `nil` = 未知，`0` = 用完了。
  写成普通 `int` 的话「未知」只能落成 `0`，好号会被当成用完的号白下架。
- `QuotaProber` 的契约注释写死「返回的 error 里不含 token / cookie / 邮箱」（L9）——
  因为调用方会把它原样写进巡检报告。
- `QuotaFailure.ID` 是账号 id 而不是邮箱（L9）—— 账号 id 不是凭据，邮箱是。
- `skip()` 的两半：`banned/dead/disabled` 跳过（人工排除的号查了也白耗上游额度）、
  `quota_checked_at` 距今不足 `Interval` 跳过（**「轮询频率不能太高」靠数据模型保证，
  不靠调用方自觉**）。
- `Refresh` / `Sweep` 的探测失败分支**都不写库**（L7）——
  「查不到」与「查到是 0」必须分开；写 0 就是撒谎。
  「查不到」这件事本身由 `quota_checked_at` 的陈旧度表达，下一轮自然还会再查。
- `Sweep` 的失败分支是 `continue` 而不是 `return`（L8）—— 一个坏号不该毁掉整轮。
- `Run` **自己不起 goroutine**（L12）—— 进程生命周期归 P4。
- `NewQuotaChecker` 把 `Interval <= 0` / `PerAccountDelay <= 0` 一律换成默认值（L11）
  —— **「置 0」不是「不延迟」**；想在测试里断言「sleep 了多久」就设一个非零值。

### 2.2 `internal/pool/quota_test.go`（新增，package **`pool_test`**）

**为什么必须是 `pool_test`**：`internal/pool/sqlite` 依赖 `internal/pool`，
同包测试再 import sqlite 就成了 import cycle，包根本编译不过。
（这不只是形式要求 —— 我第一版就是同包测试，`go vet` 直接报 `import cycle`。）

**为什么用 SQLite 实现做夹具**：跳过规则拿的是**巡检器的 now** 去比**库里的
`quota_checked_at`**（那是**存储层自己的时钟**写进去的）⇒ 测试里两者必须对齐
（brief §三 3.2）。做法：`sqlite.Open(dsn, sqlite.WithClock(func() time.Time { return quotaBaseTime }))`
+ `QuotaCheckerOptions.Now` 用同一个 `quotaBaseTime`。

**辅助件**（都有中文注释说明「为什么」）：

- `quotaBaseTime` —— 固定「现在」的基准时刻（整秒、UTC；存储层是整数秒，
  基准时刻必须整秒否则往返会漂）。
- `noSleep` —— 假等待，**故意忽略 ctx**（只当计数器）。
  如果它像真实等待那样在 ctx 取消时返回 `ctx.Err()`，T2.12 就分不清
  「是循环里的 ctx 检查拦下的」还是「是 sleep 冒出来的」⇒ M11 那条变异永远变不红。
- `countingSleeper` —— 记录每次 sleep 的时长，用来断言「只在两个**探测**之间等」。
- `fakeProber` —— 假额度查询器：按账号给结果、统计调用次数。
- `insertAccount` —— 插账号，邮箱/device_id/session_id 全用占位值。

### 2.3 `internal/pool/imgquota/imgquota.go`（新增，package `imgquota`）

**为什么需要这个桥接包**（L1 + L2）：规格 §12.3 规定「imgapi 是账号池的**消费者**」，
所以 `internal/pool` **不能** import `internal/imgapi`；
而「账号 → imgapi 客户端」的映射又必须**只有一份**（L14）——
复制两份迟早漂（`internal/pool/model.go` 开头就是这么告诫的）。
⇒ 桥接包是全仓唯一允许同时依赖两边的包。

**内容**：`Prober`（实现 `pool.QuotaProber`）/ `NewProber()` / `NewClient(acc)` /
`(*Prober).ProbeQuota(ctx, acc)`。

**几个「为什么」**：

- `NewClient` 用 `id.EffectiveSessionID()` 而不是 `id.SessionID` ——
  空 SessionID 时回落到 DeviceID，但**不能是空串**（空串会被当成「没有会话」）。
- `ProbeQuota` 在 `q.HasLimit == false` 时返回 `Remaining == nil`，
  **不是 0** —— 0 的含义是「额度用完了」，两者必须能分开（这正是 T2.17 存在的理由）。
- `ProbeQuota` 里 `if p.BaseURL != "" { c.BaseURL = p.BaseURL }` ——
  生产留空走 `imgapi.DefaultBaseURL`，测试指向 httptest 假服务器。

### 2.4 `internal/pool/imgquota/imgquota_test.go`（新增，package `imgquota`）

**为什么夹具必须这么造**（brief §五 点名的两个坑）：

1. **`session_id` 必须与 `device_id` 不同** —— `imgapi` 在 `SessionID` 为空时
   **回落成 `DeviceID`**（`imgapi.go:108-111`）。两者相同 ⇒ M15（「imgquota 不带
   `SessionID`」）变不红。
2. **`proxy_url` 必须留空** —— `imgapi.New` 会把非空 `Proxy` 设成**真代理**，
   请求发不到 httptest 假服务器 ⇒ 测试会以「连不上」失败，而不是断言失败。

另外加了一条 `var _ pool.QuotaProber = (*Prober)(nil)` ——
桥接包存在的全部意义就是把这个接口填上，写出来比在注释里说更硬。

---

## 三、21 条测试：测试名 + 断言的是什么

### 3.1 `internal/pool/quota_test.go`（T2.1 ~ T2.15）

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T2.1 | `TestQuotaChecker_RefreshStoresQuota` | 假 prober 返回 `remaining=3` + `resetAt` ⇒ 返回值里的额度是 3；库里 `image_remaining == 3`、`image_reset_at == resetAt`（秒精度相等）、`quota_checked_at` 非零且等于基准时刻 |
| T2.2 | `TestQuotaChecker_RefreshUnknownStoresNull` | prober 返回 `Remaining == nil` ⇒ 库里 `image_remaining == nil`（**不是 0**）。这是「未知 ≠ 用完」的核心断言 |
| T2.3 | `TestQuotaChecker_RefreshProberErrorDoesNotWrite` | prober 报错 ⇒ `Refresh` 返回错误；且库里 `quota_checked_at` **仍是零值**、`image_remaining` 仍是 NULL（失败**不写库**） |
| T2.4 | `TestQuotaChecker_RefreshUnknownAccount` | id 不存在 ⇒ 报错，且 `errors.Is(err, pool.ErrNotFound)` |
| T2.5 | `TestQuotaChecker_SweepProbesAllAccounts` | 3 个从没查过的号 ⇒ `Checked == 3`、`Failed == 0`、`Skipped == 0`，且 prober 被调用 3 次 |
| T2.6 | `TestQuotaChecker_SweepSkipsRecentlyChecked` | 先用 `SetQuota` 把 `quota_checked_at` 写成基准时刻 ⇒ `Skipped == 1`、`Checked == 0`，prober **一次都没被调用**（轮询频率约束的落点） |
| T2.7 | `TestQuotaChecker_SweepSkipsHumanExcluded` | `banned` / `dead` / `disabled` 各一个 ⇒ `Skipped == 3`、`Checked == 0`、prober 0 次调用 |
| T2.8 | `TestQuotaChecker_SweepContinuesAfterFailure` | 3 个号、中间那个探测失败 ⇒ `Failed == 1`、`Checked == 2`（其余照查）、`Failures` 恰好 1 条且 `ID` 是中间那个 |
| T2.9 | `TestQuotaChecker_SweepFailureLeavesQuotaUnwritten` | 失败的号 `quota_checked_at` 保持**零值**、`image_remaining` 仍是 NULL ⇒ 下一轮还会再查它 |
| T2.10 | `TestQuotaChecker_SweepFailureHasNoEmail` | 账号邮箱 `user@example.com`、探测失败 ⇒ `Failures[0].Reason` 里**既不含**该邮箱、**也不含** `@`（连邮箱形状都不许有） |
| T2.11 | `TestQuotaChecker_SweepSleepsBetweenProbes` | 2 个号、`PerAccountDelay = 5ms` ⇒ 假 `Sleep` 被调用 **1 次**，且时长**等于** `5ms`（只在两个**探测**之间等，跳过的号不占时间） |
| T2.12 | `TestQuotaChecker_SweepRespectsContextCancel` | 2 个号，假 prober 在**第一次**被调用时取消 ctx，假 `Sleep` **忽略 ctx 固定返回 nil** ⇒ `Sweep` 返回错误且 `errors.Is(err, context.Canceled)` |
| T2.13 | `TestQuotaChecker_RunLoopsUntilContextDone` | `Interval = 1ms`（`Run` 由 **ticker** 驱动、不是 `Sleep` 驱动），report 回调在第 2 次被调用时 cancel ⇒ `Run` 返回 `context.Canceled`，且回调**至少被调用 2 次** |
| T2.14 | `TestQuotaChecker_RefreshDoesNotChangeStatus` | 账号 `status = cooldown` + `status_until = 基准+1h`，prober 返回**额度 0**（最容易让人「顺手」改状态的情形）⇒ 巡检后 `status` 与 `status_until` **都不变**（L10 的边界护栏） |
| T2.15 | `TestQuotaChecker_ProberContractErrorTextIsUsedAsIs` | prober 返回一个干净错误「上游返回 502」⇒ `Failures[0].Reason` **原样包含**它，且**不含**账号邮箱 |

### 3.2 `internal/pool/imgquota/imgquota_test.go`（T2.16 ~ T2.21）

| # | 测试名 | 断言的是什么 |
|---|---|---|
| T2.16 | `TestProber_ReadsImageGenLimit` | 假服务器返回 `limits_progress`（含 `deep_research` 与 `image_gen`）⇒ `Remaining != nil && *Remaining == 5`；`ResetAt` 与 fixture 里的时刻**完全相等**（`.504559` 秒的小数**不能丢**） |
| T2.17 | `TestProber_NoImageGenLimitYieldsUnknown` | 没有 `image_gen` 项 ⇒ `Remaining == nil`（**不是 0**） |
| T2.18 | `TestProber_ZeroRemainingIsZeroNotNil` | `image_gen` 的 `remaining` 是 0 ⇒ `Remaining != nil && *Remaining == 0`（用完 ≠ 未知） |
| T2.19 | `TestProber_HTTPErrorReturnsError` | 401 ⇒ 报错，且错误文本**不含** `test-access-token` |
| T2.20 | `TestNewClient_UsesAccountIdentity` | httptest handler 收到的请求头里：`oai-device-id == 账号的 device_id`、`oai-session-id == 账号的 session_id`、`User-Agent == 指纹模板的 UA` |
| T2.21 | `TestProber_UnknownTemplateErrors` | 账号 `fingerprint_id = 999999`（模板不存在）⇒ 报错（`Account.Identity()` 那条），且错误文本**不含邮箱** |

**测试风格约定**（硬性约束的落地）：

- **全部离线**：HTTP 一律 `net/http/httptest` 假服务器；无任何真实域名。
- **不用 `time.Sleep`**：「等一会儿」一律靠注入的假 `Sleep`；`Run` 那条用 1ms 的
  **真实 ticker**（brief §五 T2.13 已认可）。
- **凭据一律占位值**：`test-access-token` / `test-refresh-token` / `xxx@example.com`。
- **错误文本不回显凭据**：T2.10 / T2.15 / T2.19 / T2.21 都有对应断言。

---

## 四、边界自检

```
$ go list -deps ./internal/pool/ | grep "gptrgtry"
gptrgtry/internal/browserfp
gptrgtry/internal/util
gptrgtry/internal/pool
```

⇒ `internal/imgapi` **不出现**在 `internal/pool` 的依赖里（L1 成立）。
`internal/pool/imgquota` 是全仓唯一同时依赖两边的包（L2 成立）。

```
$ grep -rn "UpdateAccount(" --include="*.go" . | grep -v _test.go
./internal/pool/sqlite/sqlite.go:355:func (s *Store) UpdateAccount(...)
./internal/pool/store.go:189:	UpdateAccount(ctx context.Context, a Account) error
```

⇒ 账本 **M201** 描述的「`UpdateAccount` 也会写额度三字段」在**代码层**依然成立，
但**仍然没有生产调用方** ⇒ 暂时还不是活的问题。
**本 Task 没有碰 `UpdateAccount`**，额度只走 `SetQuota`（符合协调方的交底）。

---

## 五、验收命令与输出

```
$ go build ./...
（无输出 = 通过）

$ go vet ./...
（无输出 = 通过）

$ go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.470s
ok  	gptrgtry/internal/auth	0.230s
ok  	gptrgtry/internal/browserfp	0.566s
ok  	gptrgtry/internal/fingerprint	0.590s
ok  	gptrgtry/internal/httpclient	0.903s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.372s
ok  	gptrgtry/internal/mailbox	1.284s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.554s
ok  	gptrgtry/internal/pool	2.252s          ← 含 T2.1~T2.15
ok  	gptrgtry/internal/pool/imgquota	0.190s   ← 含 T2.16~T2.21
ok  	gptrgtry/internal/pool/sqlite	2.489s
ok  	gptrgtry/internal/prooftoken	0.686s
ok  	gptrgtry/internal/proxy	0.264s
ok  	gptrgtry/internal/register	0.332s
ok  	gptrgtry/internal/sentinel	0.292s
ok  	gptrgtry/internal/so	0.530s
ok  	gptrgtry/internal/totp	0.485s
ok  	gptrgtry/internal/turnstile	0.711s
ok  	gptrgtry/internal/util	0.605s
```

**新测试逐条列举**（`-v`）：

```
=== RUN   TestQuotaChecker_RefreshStoresQuota            --- PASS (0.06s)
=== RUN   TestQuotaChecker_RefreshUnknownStoresNull      --- PASS (0.06s)
=== RUN   TestQuotaChecker_RefreshProberErrorDoesNotWrite --- PASS (0.06s)
=== RUN   TestQuotaChecker_RefreshUnknownAccount         --- PASS (0.05s)
=== RUN   TestQuotaChecker_SweepProbesAllAccounts        --- PASS (0.08s)
=== RUN   TestQuotaChecker_SweepSkipsRecentlyChecked     --- PASS (0.08s)
=== RUN   TestQuotaChecker_SweepSkipsHumanExcluded       --- PASS (0.07s)
=== RUN   TestQuotaChecker_SweepContinuesAfterFailure    --- PASS (0.08s)
=== RUN   TestQuotaChecker_SweepFailureLeavesQuotaUnwritten --- PASS (0.06s)
=== RUN   TestQuotaChecker_SweepFailureHasNoEmail         --- PASS (0.06s)
=== RUN   TestQuotaChecker_SweepSleepsBetweenProbes       --- PASS (0.06s)
=== RUN   TestQuotaChecker_SweepRespectsContextCancel     --- PASS (0.06s)
=== RUN   TestQuotaChecker_RunLoopsUntilContextDone       --- PASS (0.06s)
=== RUN   TestQuotaChecker_RefreshDoesNotChangeStatus     --- PASS (0.06s)
=== RUN   TestQuotaChecker_ProberContractErrorTextIsUsedAsIs --- PASS (0.06s)
ok  	gptrgtry/internal/pool	1.207s

=== RUN   TestProber_ReadsImageGenLimit                   --- PASS (0.03s)
=== RUN   TestProber_NoImageGenLimitYieldsUnknown         --- PASS (0.00s)
=== RUN   TestProber_ZeroRemainingIsZeroNotNil            --- PASS (0.00s)
=== RUN   TestProber_HTTPErrorReturnsError                --- PASS (0.00s)
=== RUN   TestNewClient_UsesAccountIdentity               --- PASS (0.00s)
=== RUN   TestProber_UnknownTemplateErrors                --- PASS (0.00s)
ok  	gptrgtry/internal/pool/imgquota	0.273s
```

**格式（看索引，不是工作区）**：

```
$ for f in internal/pool/quota.go internal/pool/quota_test.go \
           internal/pool/imgquota/imgquota.go internal/pool/imgquota/imgquota_test.go; do
      git show :$f | gofmt -d; done
（4 个文件全部无输出 = 干净）
```

---

## 六、变异自证：M3 ~ M16 逐条证据

### 6.1 方法与还原纪律（账本 M173 的坑）

⚠️ `internal/pool/quota.go` 与 `internal/pool/imgquota/imgquota.go` 在提交前**未被跟踪**
⇒ `git checkout --` 是**空操作** ⇒ 变异还原不掉 ⇒ 后面跑的测试跑的是改坏的实现。

**本次的做法**（按 brief §六 的要求）：

1. 动手改之前先 `cp <文件> /tmp/p3-6-task2-mut/<名字>.pristine` 留 pristine 副本；
   记录 md5：
   ```
   d41c19bb0a17a96a810295a98d230d92  internal/pool/quota.go
   949a225b1a52d905ca103cfa914c19b7  internal/pool/imgquota/imgquota.go
   ```
2. 每条变异用脚本做**二进制精确替换**（anchor 必须**恰好命中 1 处**，
   否则脚本直接退出，避免「改了个寂寞」）；
3. 跑对应测试 ⇒ 必须红；
4. `cp` 回 pristine ⇒ **md5sum 校验**两个文件的 md5 一致；
5. 14 条跑完后**再核一次**工作区 md5 与 pristine 一致。

**还原校验统计**（脚本每次还原都打印两行 md5）：

```
$ grep -A2 "还原校验" mutation.log | grep -c "d41c19bb0a17a96a810295a98d230d92"
22      # 11 条 quota.go 变异 × 2 行（工作区 + pristine）
$ grep -A2 "还原校验" mutation.log | grep -c "949a225b1a52d905ca103cfa914c19b7"
6       # 3 条 imgquota.go 变异 × 2 行
$ md5sum internal/pool/quota.go internal/pool/imgquota/imgquota.go
d41c19bb0a17a96a810295a98d230d92 *internal/pool/quota.go
949a225b1a52d905ca103cfa914c19b7 *internal/pool/imgquota/imgquota.go
```

⇒ **全部还原到位**（工作区 md5 == pristine md5 == 变异前的 md5）。

### 6.2 逐条证据

| # | 怎么改坏的 | 哪个测试红了 | 红因（关键输出） |
|---|---|---|---|
| **M3** | `Refresh` 里把 `c.store.SetQuota(ctx, id, q.Remaining, q.ResetAt)` 整段换成 `_ = q`（查完**不调** `SetQuota`） | `TestQuotaChecker_RefreshStoresQuota` | `quota_test.go:152: 库里 image_remaining 是 NULL,想要 3` —— 额度字段还是空 ✅ |
| **M4** | `Refresh` 拿到结果后加 `if q.Remaining == nil { zero := 0; q.Remaining = &zero }`（把 nil 落成 0） | `TestQuotaChecker_RefreshUnknownStoresNull` | `quota_test.go:188: image_remaining=0,想要 NULL(未知不是 0)` ✅ |
| **M5** | `Refresh` 的探测失败分支加 `_ = c.store.SetQuota(ctx, id, nil, time.Time{})`（失败也写库） | `TestQuotaChecker_RefreshProberErrorDoesNotWrite` | `quota_test.go:213: quota_checked_at=2026-12-01 12:00:00 +0000 UTC,想要零值(探测失败不该写库)` ✅ |
| **M5b**（**本 Task 补跑**，见 §七 偏离 3） | `Sweep` 的探测失败分支加 `_ = c.store.SetQuota(ctx, acc.ID, nil, time.Time{})` | `TestQuotaChecker_SweepFailureLeavesQuotaUnwritten` | `quota_test.go:366: quota_checked_at=2026-12-01 12:00:00 +0000 UTC,想要零值(失败不写库 ⇒ 下轮还会查)` ✅ |
| **M6** | `Sweep` 的探测失败分支由 `rep.failed(acc, err); continue` 改成 `rep.failed(acc, err); return rep, err`（中断整轮） | `TestQuotaChecker_SweepContinuesAfterFailure` | `quota_test.go:332: Sweep 不该因为一个账号失败就中断整轮: 上游 500`<br>`quota_test.go:335: Checked=1,想要 2(失败后面的号要照查)` ✅ |
| **M7** | `skip` 里删掉 `if !acc.QuotaCheckedAt.IsZero() && now.Sub(acc.QuotaCheckedAt) < c.interval { return true }` | `TestQuotaChecker_SweepSkipsRecentlyChecked` | `quota_test.go:281: Skipped=0,想要 1`<br>`quota_test.go:284: Checked=1,想要 0(刚查过的不该再查)`<br>`quota_test.go:287: 探测了 1 次,想要 0` ✅ |
| **M8** | `skip` 里删掉 `switch acc.Status { case StatusBanned, StatusDead, StatusDisabled: return true }` | `TestQuotaChecker_SweepSkipsHumanExcluded` | `quota_test.go:304: Skipped=0,想要 3`<br>`quota_test.go:307: Checked=3,想要 0`<br>`quota_test.go:310: 探测了 3 次,想要 0(人工排除的号不该消耗上游额度)` ✅ |
| **M9** | `failed` 里把 `Reason: err.Error()` 改成 `Reason: acc.Email + ": " + err.Error()` | `TestQuotaChecker_SweepFailureHasNoEmail` **和** `TestQuotaChecker_ProberContractErrorTextIsUsedAsIs` | `quota_test.go:390: 失败原因里出现了邮箱:"user@example.com: 上游 500"`<br>`quota_test.go:547: 失败原因里出现了邮箱:"clean@example.com: 上游返回 502"` ✅（两条都红） |
| **M10** | `Sweep` 里把 `if probed > 0 && c.delay > 0 { ... c.sleep(ctx, c.delay) ... }` 整段换成 `_ = probed`（不 sleep） | `TestQuotaChecker_SweepSleepsBetweenProbes` | `quota_test.go:423: Sleep 被调用 0 次,想要 1(只在两个探测之间等)` ✅ |
| **M11** | `Sweep` 循环体开头删掉 `if err := ctx.Err(); err != nil { return rep, err }` | `TestQuotaChecker_SweepRespectsContextCancel` | `quota_test.go:456: ctx 取消后 Sweep 应该返回错误` —— ctx 取消后仍然跑完、返回 nil ✅ |
| **M12** | `Run` 整个函数体换成「跑一轮就 `return nil`」 | `TestQuotaChecker_RunLoopsUntilContextDone` | `quota_test.go:487: Run 只跑了 1 轮,想要 ≥ 2`<br>`quota_test.go:490: Run 应该返回 context.Canceled:<nil>` ✅ |
| **M13** | `Refresh` 的 `SetQuota` 之后加 `_ = c.store.SetStatus(ctx, id, StatusQuotaExhausted, time.Time{}, "额度巡检")` | `TestQuotaChecker_RefreshDoesNotChangeStatus` | `quota_test.go:520: status="quota_exhausted",想要 "cooldown"(巡检不改状态)`<br>`quota_test.go:523: status_until=0001-01-01 00:00:00 +0000 UTC,想要 2026-12-01 13:00:00 +0000 UTC` ✅ |
| **M14** | `imgquota.ProbeQuota` 里删掉 `if q.HasLimit { ... }` 判断，永远 `out.Remaining = &remaining`（`HasLimit == false` 当成 0） | `TestProber_NoImageGenLimitYieldsUnknown` | `imgquota_test.go:101: Remaining=0,想要 nil(未知不是 0)` ✅ |
| **M15** | `imgquota.NewClient` 里 `SessionID: id.EffectiveSessionID()` 改成 `SessionID: ""` | `TestNewClient_UsesAccountIdentity` | `imgquota_test.go:176: oai-session-id="device-under-test",想要 "session-under-test"` —— 回落到 DeviceID 了 ✅ |
| **M16** | `imgquota.ProbeQuota` 里 `out := pool.QuotaInfo{ResetAt: q.ResetAt}` 改成 `q.ResetAt.Truncate(time.Second)`（并补 `time` import） | `TestProber_ReadsImageGenLimit` | `imgquota_test.go:85: ResetAt=2026-12-02 05:42:33 +0000 +0000,想要 2026-12-02 05:42:33.504559 +0000 UTC(不能截断到整秒)` ✅ |

### 6.3 变异跑完之后：**还原 → 重跑 → 必须全绿**

```
$ md5sum internal/pool/quota.go internal/pool/imgquota/imgquota.go
d41c19bb0a17a96a810295a98d230d92 *internal/pool/quota.go
949a225b1a52d905ca103cfa914c19b7 *internal/pool/imgquota/imgquota.go
（== pristine 的 md5 ⇒ 还原到位）

$ go test ./... -count=1
（全部 ok，见 §五）
```

### 6.4 变异自证的两条「自洽性」检查（brief §六 的硬性要求）

- **M11 与 T2.12 的取消时机**：T2.12 的账号数 = 2、假 prober 在**第一次**被调用时取消 ctx、
  假 `Sleep` **忽略 ctx 固定返回 nil** ⇒ 真实实现下错误一定来自循环开头的 `ctx.Err()`，
  M11 拿掉那行后循环走完返回 `nil` ⇒ **变红**（已实证）。
  （若在调用 `Sweep` **之前**取消，`ListAccounts` 会先失败 ⇒ M11 前后返回值一样 ⇒ 永不变红；
  若假 `Sleep` 在 ctx 取消时返回 `ctx.Err()`，错误会从 sleep 冒出来 ⇒ 同样永不变红。
  这两种「错误写法」本 Task **都没有采用**。）
- **M10 与 T2.11 的 `PerAccountDelay`**：T2.11 显式设 `PerAccountDelay = 5ms`
  （非零！`NewQuotaChecker` 会把 `<= 0` 换成 1 秒，置 0 断言就对不上），
  真不等待靠**假 `Sleep` 本身不真等**。

---

## 七、与方案（brief）**不一致**的地方 —— 请协调方裁定

> 按交底要求：**没有偷偷改方案**，以下全部列出来由协调方裁定。

### 偏离 1 · 测试辅助符号改名（`baseTime` → `quotaBaseTime`，`newStore` → `newQuotaStore`）

- **为什么必须改**：`internal/pool` 目录下的 `internal/pool/lease_test.go` 与
  `internal/pool/import_test.go` **也是 `package pool_test`**，且**已经**声明了
  `baseTime` 与 `newStore`。同包同名 ⇒ `go vet` 直接报
  `baseTime redeclared in this block`（我第一版就是撞上这个）。
- **影响范围**：**只是测试内部的辅助符号**，不涉及任何对外接口、不涉及 brief §五 的
  任何测试名或断言内容。brief 没提这一点 ⇒ 属于「brief 漏写的实现约束」。
- **裁定请求**：认可即可（无需改代码）。

### 偏离 2 · T2.8 / T2.13 的断言「致命性」与顺序被调整（`t.Fatalf` → `t.Errorf`）

- **为什么改**：brief §六 规定 M6 的红因应该是「后面的账号没被查（`Checked` 少了）」、
  M12 的红因应该是「report 回调只被调用一次」。
  但按我最初的写法（`Sweep` 返回错误 ⇒ `t.Fatalf("Sweep: %v", err)`；
  `Run` 先断言返回值 ⇒ `t.Fatalf`），这两条变异会**先炸在更早的断言上**：
  M6 停在「Sweep 返回了错误」、M12 停在「Run 应该返回 context.Canceled」——
  **红因与 brief §六 描述的对不上**（虽然同样是红）。
- **怎么改的**：
  - T2.8：`Sweep` 的错误从 `t.Fatalf` 改成 `t.Errorf`（让断言继续往下走），
    并在注释里写明「一个账号失败**不该**让 Sweep 返回错误（L8）」。
  - T2.13：把「轮数 ≥ 2」的断言**排在**「返回值是 `context.Canceled`」**前面**，
    且两条都用 `t.Errorf`。
- **影响范围**：只改断言的**致命性与顺序**，**断言的内容与阈值一个没变**。
  改完后 M6/M12 的红因与 brief §六 一致（已在 §六.2 贴出实测输出）。
- **裁定请求**：认可即可（brief §五 给的是「断言什么」，没规定断言顺序/致命性）。

### 偏离 3 · M5 的覆盖面不足 ⇒ 补跑了 M5b

- **brief §六 写的**：M5 = 「`Refresh` 探测失败时**也调** `SetQuota`（把零值写进去）」，
  期望变红的测试是「T2.3 / T2.9」。
- **实际**：M5 的改法**只影响 `Refresh`**，而 **T2.9 测的是 `Sweep` 的失败路径**
  ⇒ 只跑 M5 时 **T2.3 变红、T2.9 仍然绿**。
  （这不是我实现的问题，是 brief 把两条不同路径的用例并列在了一条只覆盖一条路径的变异下。）
- **补跑**：额外跑了 **M5b**（把 `Sweep` 的探测失败分支也加上 `SetQuota`）⇒
  **T2.9 变红**，红因 `quota_checked_at` 变成非零（见 §六.2）。
  ⇒ 「探测失败不写库」这条约束在 **`Refresh` 与 `Sweep` 两条路径上都有红灯盯着**。
- **裁定请求**：把 M5b 正式并入变异表（编号建议 M5b，或并入 M5 描述）。

### 偏离 4 · **没有**改 `docs/orchestration/deferred-minors.md`（账本登记）

- brief §七 第 6 条写的是「本卡新发现的 Minor 与已修项，登记进
  `docs/orchestration/deferred-minors.md`（编号接在现有最大号之后）」。
- **但本次交底明确说**：「你只负责：实现、跑验收命令、提交代码、把完整报告写进报告文件」，
  且「不要改卡片状态 —— 状态由协调方统一改写」。
- **观察**：Task 1 的同类登记也是协调方自己提交的
  （`630c26d docs(ledger): P3-6 Task 1 登记 M201~M207`、
  `66ad699 docs(ledger): ... M208~M211`）⇒ **惯例就是协调方登记**。
- **⇒ 我没动账本文件**，把候选 Minor 列在 §八.1，请协调方按 **M212 起** 登记。

### 偏离 5 · 顺手做了「一处边界强化」：`var _ pool.QuotaProber = (*Prober)(nil)`

- brief §4.2 的参考实现没有这一行，我加在了 `imgquota_test.go` 末尾。
- **为什么**：桥接包存在的**全部意义**就是把这个接口填上；写成编译期断言比写在注释里硬。
- **影响**：零行为变化。**裁定请求**：认可即可。

---

## 八、我**没有**验证但认为有风险的地方

### 8.1 候选 Minor（请协调方按 M212 起登记进账本）

| 候选 | 问题 | 影响 | 建议 |
|---|---|---|---|
| **A** | **`imgquota.ProbeQuota` 的错误文本可能带出「非 JWT 形态」的 access token** | `imgapi` 的 `redactSecrets` 覆盖 JWT、`Bearer xxx`、带标签（`token:`/`authorization:`）与 cookie、邮箱，**但**如果上游把一个**裸的、非 JWT 的** token 原样回显在响应体里且不带标签，它不会被抹掉 ⇒ 该文本会经 `QuotaFailure.Reason` 进入巡检报告（可能被记进日志）。本 Task **没有**修（`internal/imgapi` 不在本卡范围），也**没有**为此写测试 | 巡检报告里可能残留上游回显的 token | 要么在 `imgquota` 侧对 `QuotaFailure.Reason` 再过一遍脱敏，要么在 `imgapi` 侧补「裸 token」形态的规则 |
| **B** | **`QuotaFailure.Reason` 原样存 `err.Error()`** | 巡检报告的「已脱敏」承诺**完全依赖 `QuotaProber` 实现方**（契约注释里写死了）。本卡只有一个实现方（`imgquota`），风险见上一条 | 契约已有；建议 P4/P5 真正落巡检报告时再加一道兜底脱敏 |
| **C** | **巡检器与「整条账号读-改-写」调用方之间的覆盖窗口** | 账本 **M201**：`sqlite.UpdateAccount` 也写 `image_remaining` / `image_reset_at` / `quota_checked_at` 三个字段。当前**仍无生产调用方**（本 Task 已复核，见 §四）⇒ 暂时不是活的问题；但 P4/P5 一旦有人调 `UpdateAccount`，就会把巡检刚写的额度盖回旧值 | 等 P3-10 定口径；本 Task 已按交底**不碰** `UpdateAccount` |

### 8.2 我**没有**验证、但认为有风险的地方

1. **真实上游的行为**：所有 HTTP 交互都对着 `httptest` 假服务器。
   `imgapi.Client.Quota` 的解析本身是 P2-3 的产物（已有自己的测试），
   但「**上游真的返回 `limits_progress`**」这件事本卡**没有**在真实环境验证过。
2. **`PerAccountDelay` 默认 1 秒是否够**：一次巡检 N 个号 ⇒ N×1 秒。
   N 大不大、1 秒够不够不被上游限流，**必须**在真实环境量；本卡**没有**做这个实验。
   （顺带：`imgapi.Quota` 走的是 `POST /backend-api/conversation/init`，
   **不消耗生图次数**，所以频率压力主要来自上游的普通限流而不是生图额度。）
3. **`Run` 的 ticker 与 `Sweep` 的实际耗时重叠**：若一轮 `Sweep` 耗时超过一个 `Interval`，
   `time.Ticker` 会缓冲一次 tick ⇒ 巡检周期被拉长（**不会并发**，因为 `Run` 是串行的）。
   这是安全的方向，但**没有**为此写测试。
4. **系统时钟回拨**：`skip` 里 `now.Sub(acc.QuotaCheckedAt) < c.interval`，
   时钟回拨时 `Sub` 为负 ⇒ 仍然 `< interval` ⇒ **跳过**（保守、安全方向）。
   本卡**没有**为这个场景写测试。
5. **`imgquota.NewClient` 每次 `ProbeQuota` 都新建一个 `imgapi.Client`**
   （含新的 TLS 客户端与 cookie jar）⇒ 连接不复用。巡检频率低（默认 30 分钟）所以无所谓，
   但如果将来 `Interval` 被调到秒级，这会成为可观的开销。
   本卡**没有**为此写测试（也没改实现 —— brief §4.2 就是照抄的参考实现）。
6. **`image_reset_at` 的存储精度是整数秒**：`sqlite` 的 `toDBTime` 会截断到秒。
   而 `imgquota` 侧 `ResetAt` 保留上游给的小数（`.504559`）。
   ⇒ 巡检落库后，小数部分**会丢**（T2.16 断言的是 `imgquota` 侧的值、没经过落库）。
   截断方向是**向过去**，理论上会让调度侧以为额度早一点就放开了
   （`imgapi/quota.go` 的注释正是为这个才强调「不要截断」）。
   **但落库这一层是 Task 1 定下的**（`toDBTime` 既有实现），
   本 Task **没有**动它（不在授权范围），也**没有**为此写测试。
   ⇒ **建议 P3-10 关注**：额度为 0 ⇒ `status_until = image_reset_at` 时，
   那个被截到秒的时刻是否够精确。

---

## 九、交给下游的义务（复述 brief §七，落地在别的卡）

1. **P4-1（网关）建客户端必须复用 `imgquota.NewClient`** —— 不要自己再写一遍
   「账号 → `imgapi.Config`」的映射（L14）。
2. **P3-10（额度用尽标记与恢复时间）**：本卡只落额度事实、**不改状态**（L10）。
   P3-10 负责「额度为 0 ⇒ `quota_exhausted` + `status_until = image_reset_at`」。
   ⚠️ P3-10 上线前，额度为 0 的号仍会被取到（已知中间态）。
3. **P3-7（动态加载账号）**：巡检会写 `quota_checked_at`；选号策略**不要**把它当「用过的次数」。
4. **P4 / P5（谁起巡检循环）**：`Run(ctx, report)` 自己不起 goroutine ⇒ 谁需要谁
   `go checker.Run(ctx)`（L12）。多节点时每个节点各巡各的（P5-3 的跨节点分配**不覆盖**这件事）。
5. **P2-8 / P4-2（多图）**：额度是按「张」计的。

---

## 十、临时辅助工具清理

- 变异脚本、pristine 副本、日志放在 **`/tmp/p3-6-task2-mut/`**（在仓库外），
  跑完已删除；`D:\tmp\p3-6-task2-mut\`（Write 工具落地的同一份）也已删除。
- **仓库内没有留下任何临时文件**（`git status` 只有本 Task 的 4 个新文件 +
  一开始就存在的 `docs/orchestration/logs/2026-12-02.md` 改动，**后者不是我改的**，
  未被 `git add`）。

## 十一、提交

```
$ git add internal/pool/quota.go internal/pool/quota_test.go \
         internal/pool/imgquota/imgquota.go internal/pool/imgquota/imgquota_test.go
$ git commit -m "feat(pool): 额度巡检器 —— 定期读 image_gen 额度并落库,坏号不毁整轮

Co-Authored-By: Claude Code <noreply@anthropic.com>" -- \
         internal/pool/quota.go internal/pool/quota_test.go \
         internal/pool/imgquota/imgquota.go internal/pool/imgquota/imgquota_test.go
[worktree-feature+p2-imgapi-fingerprint-templates 15a0ded] feat(pool): 额度巡检器 —— 定期读 image_gen 额度并落库,坏号不毁整轮
 4 files changed, 1072 insertions(+)
 create mode 100644 internal/pool/imgquota/imgquota.go
 create mode 100644 internal/pool/imgquota/imgquota_test.go
 create mode 100644 internal/pool/quota.go
 create mode 100644 internal/pool/quota_test.go
```

- **commit SHA**：`15a0ded34257a93ab99021bd9b2f7dc347535166`
- **提交路径**：**显式 4 个路径**，`git add -A` **一次都没用过**。
- **提交信息**：含 `Co-Authored-By: Claude Code <noreply@anthropic.com>`；
  **不含任何邮箱 / token / 代理口令**（只有占位值 `test-access-token` 出现在**代码**里，不在提交信息里）。
---
---

# 修复轮 1 —— 评审 Important 3 / Minor 6 的处置

> **评审结论**：需求符合度「基本满足」/ 任务质量「合格，可进下游」/
> **Critical 0** / **Important 3** / **Minor 6**。
> **本轮只做 7 件事**（协调方点名）：Important 1~3 + Minor 1 / 2 / 4 / 5。
> **明确不做**的（已登记进账本）：Minor 3（M229）、Minor 6（M232）、
> ⚠️ 3（M215）、⚠️ 4（M201/M217）、⚠️ 5（M218）、⚠️ 6（M233）、⚠️ 8/9。
> ⇒ **本轮没有碰** `internal/pool/imgquota/imgquota.go`、
> `internal/pool/store.go`、`internal/pool/sqlite/`、`internal/imgapi`（除 M20 的**临时**改动，已还原）。

---

## 一、本轮改了哪些文件、每一处改动的「为什么」

| # | 文件 | 改了什么 | 为什么（评审条目） |
|---|---|---|---|
| 1 | `internal/pool/quota.go` | **只改注释**：`QuotaFailure.Reason` 的注释 | **Important 3（M226）** —— 原文写「Reason 是**已脱敏**的短描述」，但实现是**原样** `err.Error()`、巡检器**不做**任何脱敏 ⇒ 承诺的主体写错了。改后写准：**脱敏是 `QuotaProber` 实现方的责任**（契约里写死了），巡检器只是**原样转述**、不做二次加工。**行为一个字没改** |
| 2 | `internal/pool/quota.go` | **只改注释**：`Refresh` 的文档注释 | **Minor 1（M227）** —— 补一句「`Refresh` **不套用 `skip` 规则** ⇒ 对 `banned`/`dead`/`disabled` 的号也照查」，并说明为什么（`skip` 是 `Sweep` 的**批量策略**，`Refresh` 是**调用方点名**要查 ⇒ 巡检器不越权替他决定）。**行为一个字没改** |
| 3 | `internal/pool/quota_test.go` | **新增 T2.22** `TestQuotaChecker_SweepProbesQuotaExhausted` | **Important 1（M224）** —— L6 的例外：`quota_exhausted` 的号**要查**（正是要知道它什么时候恢复）。评审者实测：没有这条用例时 M17（全仓全绿的改坏）无人盯着 |
| 4 | `internal/pool/quota_test.go` | **新增 T2.23** `TestQuotaChecker_SweepDoesNotChangeStatus` | **Important 2（M225）** —— L10 在 **`Sweep` 这条主路径**上的护栏（T2.14 只护住了 `Refresh`，而生产上定时巡检走的是 `Sweep`） |
| 5 | `internal/pool/quota_test.go` | **新增 T2.24** `TestQuotaChecker_PerAccountDelayDefaultsToOneSecond` | **Minor 5（M231）** —— L11：「**置 0 不是「不延迟」**」⇒ `PerAccountDelay` 置 0 必须回落到 **1 秒** |
| 6 | `internal/pool/quota_test.go` | **T2.12 补一条断言** | **Minor 2（M228）** —— 取消后**第二个号没有被探测**（假 prober 调用次数 = 1）。这一条比「返回 `ctx.Err()`」更强：只有返回错误时，错误可能来自别处（例如从 sleep 冒出来）；加上「探测次数 = 1」才能证明**是循环开头的 `ctx.Err()` 检查拦下了整轮** |
| 7 | `internal/pool/imgquota/imgquota_test.go` | **T2.19 的假服务器改成回显 `Authorization` 头的值** | **Minor 4（M230）** —— 原来响应体里本来就没有 token ⇒「错误文本不含 token」是**恒真**断言，测不出任何东西。回显之后，这条断言才真的在断言 `imgapi` 的脱敏规则生效 |
| 8 | `docs/orchestration/reports/P3-6-task2-report.md` | 本节 | 交底要求：完整报告**追加**到本文件 |

**`internal/pool/imgquota/imgquota.go` 本轮一个字没改**（`git status` 里它是干净的）。

---

## 二、新增 / 改动的测试：测试名 + 断言的是什么

### 2.1 T2.22 `TestQuotaChecker_SweepProbesQuotaExhausted`（新增）

一个 `status = quota_exhausted` 的号（**从没查过** ⇒ `quota_checked_at` 是零值，
所以「刚查过就跳过」那条规则不会命中）⇒ 断言：

- `Checked == 1` —— **要查**（L6 的例外）；
- `Skipped == 0`；
- 假 prober 被调用 **1 次**。

**为什么这条用例必须有**：`skip` 的跳过名单是 `banned` / `dead` / `disabled`，
**`quota_exhausted` 不在里面** —— 额度用完的号正是要知道它**什么时候恢复**，
不查它就永远拿不到 `image_reset_at`。
没有这条用例时，把 `StatusQuotaExhausted` 加进跳过名单是**全仓全绿**的改坏。

### 2.2 T2.23 `TestQuotaChecker_SweepDoesNotChangeStatus`（新增）

两个号（一个 `cooldown` + `status_until = 基准+1h`、一个 `fresh`），
假 prober 一律返回**额度 0**（最容易让人「顺手」标 `quota_exhausted` 的情形）⇒ 断言：

- `Checked == 2`（两个都被查了 —— 用例本身要成立，先证明巡检真的跑了）；
- 巡检**前后**两个号的 `status` **都不变**、`status_until` **都不变**。

**与 T2.14 的分工**：T2.14 护 `Refresh`，T2.23 护 **`Sweep`**（生产主路径）。

### 2.3 T2.24 `TestQuotaChecker_PerAccountDelayDefaultsToOneSecond`（新增）

`PerAccountDelay` 显式置 **0** + 注入计数的假 `Sleep` + 2 个号 ⇒ 断言：

- `Checked == 2`；
- 假 `Sleep` 被调用 **1 次**；
- 这次的时长 **== `pool.DefaultQuotaDelay`**（1 秒）；
- 另加一条：`pool.DefaultQuotaDelay == time.Second`（把「默认就是 1 秒」也钉住）。

**为什么「置 0」不能等于「不延迟」**：生产上「不延迟」等于「一轮巡检把上游打爆」，
而 L5/L11 的整条精神就是「轮询频率不能太高」。

### 2.4 T2.12 `TestQuotaChecker_SweepRespectsContextCancel`（补一条断言）

在原有的「`Sweep` 返回 `ctx.Err()`」之外补：

```go
if p.calls != 1 {
    t.Errorf("假 prober 被调用 %d 次,想要 1(ctx 取消后第二个号不该再被探测)", p.calls)
}
```

取消的时机不变（账号数 ≥ 2、假 prober 在**第一次**被调用时取消 ctx、
假 `Sleep` **忽略 ctx 固定返回 nil**）⇒ M11 仍然变红（见 §三）。

### 2.5 T2.19 `TestProber_HTTPErrorReturnsError`（改夹具）

假服务器改成**回显请求头里的 `Authorization`**：

```go
w.WriteHeader(http.StatusUnauthorized)
// ⚠️ 把请求头里的凭据原样回显进响应体(脱敏要靠 imgapi 那一侧做)。
_, _ = w.Write([]byte(`{"detail":"` + r.Header.Get("Authorization") + `"}`))
```

⇒ 断言「错误文本**不含** `test-access-token`」从**恒真**变成**真的在测脱敏**：
`imgapi` 的 `redactSecrets` 认出 `Bearer xxx` 形态 ⇒ 抹成 `Bearer ***` ⇒ 断言成立；
一旦脱敏失效（M20）⇒ token 原样进错误文本 ⇒ 断言变红。

---

## 三、变异自证：M3 ~ M20（本轮重跑 19 条）+ M20 的还原证据

### 3.1 方法（与上一轮同一套纪律）

1. 动手改之前先 `cp` 留 pristine 副本，**记录 md5**：

   ```
   cb7ab8a7c2af9233d13e39baf7aa8f00  internal/pool/quota.go
   949a225b1a52d905ca103cfa914c19b7  internal/pool/imgquota/imgquota.go
   013e40c8d2a304f5fbe3b948fb5ce0ad  internal/imgapi/errors.go      ← M20 专用
   ```

2. 每条变异用脚本做**二进制精确替换**，anchor 必须**恰好命中 1 处**
   （命中 0 处 ⇒ 脚本直接退出并打印 `ANCHOR-COUNT=0` ⇒ **不会**悄悄跑一个没改坏的实现）。
3. 跑对应测试 ⇒ 必须红；
4. `cp` 回 pristine ⇒ **md5sum 校验**；
5. 全部跑完再核一次工作区 md5 + `git status`。

### 3.2 逐条证据（**19 条，全部真红**）

| # | 怎么改坏的 | 哪个测试红了 | 红因（实测输出） |
|---|---|---|---|
| **M3** | `Refresh` 里把 `SetQuota` 整段换成 `_ = q` | `TestQuotaChecker_RefreshStoresQuota` | `quota_test.go:152: 库里 image_remaining 是 NULL,想要 3` |
| **M4** | `Refresh` 拿到结果后把 `nil` 的 `Remaining` 落成 0 | `TestQuotaChecker_RefreshUnknownStoresNull` | `quota_test.go:188: image_remaining=0,想要 NULL(未知不是 0)` |
| **M5** | `Refresh` 的探测失败分支加 `SetQuota(ctx, id, nil, time.Time{})` | `TestQuotaChecker_RefreshProberErrorDoesNotWrite` | `quota_test.go:213: quota_checked_at=2026-12-01 12:00:00 +0000 UTC,想要零值(探测失败不该写库)` |
| **M5b** | `Sweep` 的探测失败分支加 `SetQuota(ctx, acc.ID, nil, time.Time{})` | `TestQuotaChecker_SweepFailureLeavesQuotaUnwritten` | `quota_test.go:366: quota_checked_at=2026-12-01 12:00:00 +0000 UTC,想要零值(失败不写库 ⇒ 下轮还会查)` |
| **M6** | `Sweep` 的探测失败分支 `continue` → `return rep, err` | `TestQuotaChecker_SweepContinuesAfterFailure` | `quota_test.go:332: Sweep 不该因为一个账号失败就中断整轮: 上游 500`<br>`quota_test.go:335: Checked=1,想要 2(失败后面的号要照查)` |
| **M7** | `skip` 删掉 `QuotaCheckedAt` 那一半 | `TestQuotaChecker_SweepSkipsRecentlyChecked` | `quota_test.go:281: Skipped=0,想要 1` / `:284: Checked=1,想要 0` / `:287: 探测了 1 次,想要 0` |
| **M8** | `skip` 删掉 `banned/dead/disabled` 那一半 | `TestQuotaChecker_SweepSkipsHumanExcluded` | `quota_test.go:304: Skipped=0,想要 3` / `:307: Checked=3,想要 0` / `:310: 探测了 3 次,想要 0` |
| **M9** | `failed` 把 `Reason` 改成 `acc.Email + ": " + err.Error()` | `TestQuotaChecker_SweepFailureHasNoEmail` **和** `TestQuotaChecker_ProberContractErrorTextIsUsedAsIs` | `quota_test.go:390: 失败原因里出现了邮箱:"user@example.com: 上游 500"`<br>`quota_test.go:553: 失败原因里出现了邮箱:"clean@example.com: 上游返回 502"` |
| **M10** | `Sweep` 去掉 `c.sleep` 调用 | `TestQuotaChecker_SweepSleepsBetweenProbes` | `quota_test.go:423: Sleep 被调用 0 次,想要 1(只在两个探测之间等)` |
| **M11** | `Sweep` 删掉循环开头的 `ctx.Err()` 检查 | `TestQuotaChecker_SweepRespectsContextCancel` | `quota_test.go:456: ctx 取消后 Sweep 应该返回错误`（本轮 T2.12 补了「探测次数 = 1」，该断言在 `t.Fatal` 之后 ⇒ 同一条变异仍红） |
| **M12** | `Run` 整个函数体换成「跑一轮就 `return nil`」 | `TestQuotaChecker_RunLoopsUntilContextDone` | `quota_test.go:493: Run 只跑了 1 轮,想要 ≥ 2` / `:496: Run 应该返回 context.Canceled:<nil>` |
| **M13** | `Refresh` 的 `SetQuota` 之后加 `SetStatus(..., StatusQuotaExhausted, ...)` | `TestQuotaChecker_RefreshDoesNotChangeStatus` | `quota_test.go:526: status="quota_exhausted",想要 "cooldown"(巡检不改状态)` / `:529: status_until=0001-01-01 ...,想要 2026-12-01 13:00:00 +0000 UTC` |
| **M14** | `imgquota` 删掉 `if q.HasLimit { ... }` 判断 | `TestProber_NoImageGenLimitYieldsUnknown` | `imgquota_test.go:101: Remaining=0,想要 nil(未知不是 0)` |
| **M15** | `imgquota` 的 `SessionID` 改成 `""` | `TestNewClient_UsesAccountIdentity` | `imgquota_test.go:181: oai-session-id="device-under-test",想要 "session-under-test"` |
| **M16** | `imgquota` 把 `ResetAt` 截断到整秒 | `TestProber_ReadsImageGenLimit` | `imgquota_test.go:85: ResetAt=2026-12-02 05:42:33 +0000 +0000,想要 2026-12-02 05:42:33.504559 +0000 UTC(不能截断到整秒)` |
| **M17**（新） | `skip` 的 case 列表加上 `StatusQuotaExhausted` | `TestQuotaChecker_SweepProbesQuotaExhausted` | `quota_test.go:583: Checked=0,想要 1(quota_exhausted 的号要查 —— 得知道它什么时候恢复)`<br>`quota_test.go:586: Skipped=1,想要 0`<br>`quota_test.go:589: 探测了 0 次,想要 1` ✅ **正是评审者说的「L6 的例外被删掉」** |
| **M18**（新） | `Sweep` 的成功分支加 `SetStatus(ctx, acc.ID, StatusQuotaExhausted, time.Time{}, "额度巡检")` | `TestQuotaChecker_SweepDoesNotChangeStatus` | `quota_test.go:636: id=1 的 status="quota_exhausted",想要 "cooldown"(巡检不改状态)`<br>`quota_test.go:639: id=1 的 status_until=0001-01-01 ...,想要 2026-12-01 13:00:00 +0000 UTC`<br>`quota_test.go:636: id=2 的 status="quota_exhausted",想要 "fresh"(巡检不改状态)` ✅ |
| **M19**（新） | `NewQuotaChecker` 把 `delay <= 0` 改成 `delay < 0` | `TestQuotaChecker_PerAccountDelayDefaultsToOneSecond` | `quota_test.go:674: Sleep 被调用 0 次,想要 1` —— 置 0 时不再回落到 1 秒 ⇒ `delay` 变成 0 ⇒ `Sweep` 里 `c.delay > 0` 不成立 ⇒ **一次都不等** ✅ |
| **M20**（新，**临时改 `internal/imgapi`**） | `internal/imgapi/errors.go` 的 `httpError` 里把 `snippet([]byte(redactSecrets(string(raw))), 300)` 改成 `snippet(raw, 300)`（原样回显响应体） | `TestProber_HTTPErrorReturnsError` | `imgquota_test.go:145: 错误文本回显了 access token:"imgapi: token 无效 (HTTP 401): /backend-api/conversation/init: {\"detail\":\"Bearer test-access-token\"}"` ✅ |

### 3.3 M20 的**还原证据**（`internal/imgapi` 必须干净）

```
--- diff (mutated vs pristine) ---
--- /tmp/p3-6-task2-mut1/errors.go.pristine	2026-12-02 15:02:24
+++ internal/imgapi/errors.go	2026-12-02 15:04:32
@@ -118,7 +118,7 @@
-		Message: fmt.Sprintf("%s: %s", path, snippet([]byte(redactSecrets(string(raw))), 300)),
+		Message: fmt.Sprintf("%s: %s", path, snippet(raw, 300)),
 	}
 }

--- go test ./internal/pool/imgquota/ -run TestProber_HTTPErrorReturnsError ---
--- FAIL: TestProber_HTTPErrorReturnsError (0.00s)
    imgquota_test.go:145: 错误文本回显了 access token:"imgapi: token 无效 (HTTP 401): /backend-api/conversation/init: {\"detail\":\"Bearer test-access-token\"}"
FAIL
FAIL	gptrgtry/internal/pool/imgquota	0.224s
EXIT=1

--- 还原校验 ---
013e40c8d2a304f5fbe3b948fb5ce0ad *internal/imgapi/errors.go
013e40c8d2a304f5fbe3b948fb5ce0ad */tmp/p3-6-task2-mut1/errors.go.pristine     ← 一致

--- git status --short internal/imgapi (必须为空) ---
（空）
```

**全部还原后（19 条跑完）的整体校验**：

```
$ md5sum internal/pool/quota.go internal/pool/imgquota/imgquota.go internal/imgapi/errors.go
cb7ab8a7c2af9233d13e39baf7aa8f00 *internal/pool/quota.go
949a225b1a52d905ca103cfa914c19b7 *internal/pool/imgquota/imgquota.go
013e40c8d2a304f5fbe3b948fb5ce0ad *internal/imgapi/errors.go
$ md5sum /tmp/p3-6-task2-mut1/*.pristine
013e40c8d2a304f5fbe3b948fb5ce0ad */tmp/p3-6-task2-mut1/errors.go.pristine
949a225b1a52d905ca103cfa914c19b7 */tmp/p3-6-task2-mut1/imgquota.go.pristine
cb7ab8a7c2af9233d13e39baf7aa8f00 */tmp/p3-6-task2-mut1/quota.go.pristine
（三个 md5 全部两两相等 ⇒ 还原到位）

$ git status --short
 M docs/orchestration/logs/2026-12-02.md     ← 本来就有，不是我改的
 M internal/pool/imgquota/imgquota_test.go   ← 本轮的 T2.19 改动
 M internal/pool/quota.go                    ← 本轮的两处注释
 M internal/pool/quota_test.go               ← 本轮的新增测试
（internal/imgapi 干净 ✅；internal/pool/imgquota/imgquota.go 干净 ✅）
```

### 3.4 ⚠️ 本轮踩到的一个**新坑**（建议登记账本）

**M20 第一次跑时 anchor 命中 0 处（`ANCHOR-COUNT=0`）⇒ 那一轮其实是「没改坏」的空跑**，
测试当然绿（`EXIT=0`）。原因是：

> `internal/imgapi/errors.go` 是**已跟踪**文件，工作区是 **CRLF**（`core.autocrlf=true`）；
> 而我写的 anchor 文件是 **LF** ⇒ 二进制匹配不上。

修正：anchor **不带行尾**（只到 `,` 为止）⇒ 命中 1 处 ⇒ 变异生效 ⇒ 测试变红。

**教训（值得进账本）**：变异脚本必须**打印 anchor 命中次数**并在 ≠ 1 时**中止** ——
否则「变异没生效」会被误读成「这条变异是恒等变换 / GREEN」。
本轮的脚本已经这么做了（`ANCHOR-COUNT=%d` ⇒ `exit 2`），
但**第一版 M20 我手工跑的那次没走脚本的检查**，所以如实记录在日志里。

### 3.5 还原后重跑 ⇒ 必须全绿

```
$ go build ./... && go vet ./... && go test ./... -count=1
ok  	gptrgtry/internal/imgapi	0.437s
ok  	gptrgtry/internal/pool	2.177s
ok  	gptrgtry/internal/pool/imgquota	0.223s
ok  	gptrgtry/internal/pool/sqlite	2.687s
（其余包同样 ok；无 FAIL）
```

---

## 四、本轮与方案（brief）**不一致**的地方 —— 请协调方裁定

1. **无功能性偏离**。本轮的 7 件事全部按 brief 更新后的 §五/§六 实现，
   断言内容与阈值与 brief 的表述**逐字对齐**。
2. **一处「注释措辞」是我的自主判断，请过目**：`QuotaFailure.Reason` 的注释里
   我额外加了一句「要给 `Reason` 加一道兜底脱敏，得先在 `internal/imgapi` 侧把脱敏规则补全
   （裸 token 形态目前不覆盖）—— 那是账本 M215，不在本卡范围」。
   **只改注释、零行为变化**；这句话只是把 M215 的边界点在代码里点明，避免下一个人
   以为「巡检器自己会脱敏」。若协调方认为不该在代码注释里引用账本编号，删掉即可。
3. **T2.22 / T2.23 / T2.24 的断言细节比 brief 更严**（brief 只写了「要查」「不变」「1 秒」）：

   - T2.22 额外断言 `Skipped == 0` 与「假 prober 被调用 1 次」；
   - T2.23 额外断言 `Checked == 2`（先证明巡检真的跑了，否则「状态没变」可能是
     「压根没巡检」的假绿）并对**两个**号（`cooldown` 与 `fresh`）都断言；
   - T2.24 额外断言 `pool.DefaultQuotaDelay == time.Second`。

   ⇒ 都是**同方向**的加严，不改变 brief 的语义。
4. **T2.12 的新断言放在 `t.Fatalf` 之后** ⇒ 在 M11 下**先炸在**「ctx 取消后 Sweep 应该返回错误」
   这一条（`t.Fatal` 会中止用例），新加的「探测次数 = 1」**不会**在同一次运行里被打印出来。
   这不是问题（红因已经成立），但如果协调方希望 M11 的日志里**同时**出现两条红因，
   需要把 `t.Fatal` 改成 `t.Errorf` —— **我没改**（保持 M11 的既有红因不变，避免动到已验收的证据）。
   ⇒ **请裁定**：要不要为了「两条红因都出现」而把 T2.12 的 `t.Fatal` 改成 `t.Errorf`。

---

## 五、本轮**没有**验证但认为有风险的地方

- **§八 的风险清单（上一轮）全部维持不变**：M215（裸 token）、M201/M217（`UpdateAccount`）、
  M218（`image_reset_at` 截断）等等，本轮**没有**动它们，也不重复展开。
- **新增一条（低风险，仅记录）**：T2.19 现在依赖 `imgapi` 的 `bearerSecretRe`
  （`Bearer <token>` 形态）来脱敏。若将来 `imgapi` 改了认证头的形态，
  T2.19 会**变红**（它是一条「脱敏规则生效」的契约测试，不是「巡检器脱敏」的测试）。
  这是**想要**的行为（契约变了就该红），但要知道它是一条**耦合到 `imgapi` 内部规则**的用例。
- **M20 的边界**：`internal/imgapi` 的脱敏规则**不在本卡范围**（M215），
  所以 M20 只能证「**如果**脱敏失效，测试会红」，
  证不了「脱敏规则本身够不够」—— 后者是账本 M215 的事。

---

## 六、临时辅助工具清理

- 变异脚本 / pristine 副本 / 日志在 **`/tmp/p3-6-task2-mut1/`**（仓库外），跑完已删除。
- 仓库内**没有**留下任何临时文件；`git status` 里只有本轮改动的 3 个 `.go` 文件
  + 报告文件（+ 一开始就存在的 `docs/orchestration/logs/2026-12-02.md` 改动，**不是我改的**）。
