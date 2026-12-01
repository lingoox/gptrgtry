# P3-3 账号状态机（9 态）—— 实现报告

- **卡**：`docs/orchestration/tasks/P3-3.md`
- **分支 / worktree**：`worktree-feature+p2-imgapi-fingerprint-templates`（`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`）
- **提交**：`f2c909c feat(pool): 账号状态机(9 态迁移表),非法迁移返回哨兵错误`
- **执行者**：实现 agent（Claude Code）
- **日期**：2026-12-02

---

## 一、实现了什么

只新建两个文件，**没有改动任何既有文件**（`internal/pool/store.go`、`internal/pool/sqlite/**`、`internal/pool/model.go` 一律未动）。

### 1. `internal/pool/state.go`（约 260 行）

按卡片「六、API 全文」照抄，外加两个私有辅助函数 `stepRequestOutcome` / `stepTimeElapsed`（逻辑照卡片给的代码块）。交付的对外符号：

| 符号 | 说明 |
|---|---|
| `var ErrIllegalTransition = errors.New("不合法的状态迁移")` | 非法迁移的哨兵错误（S9） |
| `type Trigger int` + 13 个常量 | `TriggerLeased` / `Success` / `Unauthorized` / `RateLimited` / `Forbidden` / `QuotaExhausted` / `ContentPolicy` / `Transient` / `RefreshSucceeded` / `RefreshFailed` / `TimeElapsed` / `ManualEnable` / `ManualDisable`（S3：本包自己的词表，**不 import `internal/imgapi`**） |
| `func (t Trigger) String() string` | 短名；未知值返回 `"unknown"` |
| `type Params struct` | `Now` / `RetryAfter` / `ResetAt` / `ForbiddenThreshold` / `SuspectWindow` |
| `type Transition struct` | `Next` / `Until` / `CountForbidden` / `ReleaseLease` / `Reason`（纯数据，S4 / S5 / S10） |
| `func (a Account) Step(t Trigger, p Params) (Transition, error)` | **纯函数**状态机（S1 / S2） |
| `const DefaultCooldown / DefaultQuotaCooldown / DefaultSuspectWindow` | 60s / 6h / 30min（S11 / S12 + 嫌疑窗口默认值） |

关键语义与卡片「五、迁移表」逐条对齐：

- **R1**：只有 `fresh` 能被领用（`TriggerLeased`）。
- **R2**：只有 `fresh` / `in_use` 能收到请求结果类信号，其余返回 `ErrIllegalTransition`。
- **R3**：`banned` / `dead` / `disabled` 吸收一切请求结果类信号 ⇒ 原地不动、`Reason="terminal_ignored"`、**不是错误**。
- **离开 `in_use` 一律 `ReleaseLease=true`**（S4）：`Success` / `401` / `429` / `403` / `额度用完` / `策略拒绝` / `临时故障` / `ManualDisable` 全都带。
- **403 两分支**：`count = ForbiddenCount+1`，`ForbiddenThreshold > 0 && count >= 阈值` ⇒ `banned`（`Until` 零值）；否则 `suspect` + `Until = now + SuspectWindow`（0 ⇒ 30min）。阈值 ≤ 0 ⇒ 只累计不封。
- **`CountForbidden` 只在 403 分支为真**（策略拒绝绝不计 403）。
- **时间类**：`cooldown` / `quota_exhausted` / `suspect` 到期回 `fresh`；未到期原地不动（**不是错误**）；`suspect` 回 `fresh` 时 `CountForbidden=false`（次数靠原值保留）。
- **人工类**：`ManualEnable` 对 `disabled` / `banned` / `dead` 分别给 `manual_enable` / `manual_unban` / `manual_revive`；`ManualDisable` 对三种终态非法，其余 ⇒ `disabled`（`in_use` 时带 `ReleaseLease=true`）。

### 2. `internal/pool/state_test.go`（约 480 行）

按卡片「七、测试用例表」写满 **T1~T39**，一条不多一条不少，全部离线（不碰数据库、不碰网络、不用 `httptest`）。测试用占位值（`test@example.com` 只作为「不该出现在 Reason 里」的检测串，不含任何真实凭据）。

---

## 二、测了什么 / 测试结果

```
$ go build ./...            # 通过
$ go vet ./...              # 通过
$ CGO_ENABLED=0 go build ./...  # 通过
$ go test ./... -count=1    # 全绿（18 个包 ok，0 FAIL）
```

| 包 | 用例数（`--- PASS` 计数） | 变化 |
|---|---|---|
| `internal/pool` | **45** | 6 → 45（新增 39 条 = T1~T39） |
| `internal/pool/sqlite` | 41 | **未受影响**（本卡不改存储层） |

`internal/pool` 的 45 条 = 既有 6 条（`store_test.go` 2 条 + `model_test.go` 4 条）+ 新增 39 条。

验收命令 `go test ./internal/pool/... -count=1`：

```
ok  	gptrgtry/internal/pool        	0.521s
ok  	gptrgtry/internal/pool/sqlite 	2.202s
```

**格式**：`gofmt -l internal/pool/state.go internal/pool/state_test.go` 无输出；`git show :<file> | gofmt -d` 无输出（索引版本干净）。未对全仓库跑 `gofmt -w`。

**边界自查**：本卡不 import `internal/imgapi`（`go list -deps` 里 `internal/pool` 不依赖 imgapi）；`state.go` 没有包注释（`store.go` 已有，避免重复 package doc）；未新增任何 import `internal/pool/sqlite` 的路径；测试不触网。

---

## 三、变异自证（六条逐条 RED 证据）

方法：改坏 → 跑测试拿 RED → `git checkout -- internal/pool/state.go` 还原 → 复跑确认全绿。**每条还原后工作区都是干净的**（`git status --short` 无输出），**没有任何改坏的代码进入提交**。

### M1 · 删掉 R2 的检查（`if a.Status != StatusFresh && a.Status != StatusInUse` 整块）

预期：T25 / T26 / T27 变红。**实测三条全红**：

```
=== RUN   TestStep_RequestOutcomeOnCooldownIsIllegal
    state_test.go:340: 状态 "cooldown" + 触发 success 应当返回 ErrIllegalTransition,实际 err=<nil>
--- FAIL: TestStep_RequestOutcomeOnCooldownIsIllegal (0.00s)
=== RUN   TestStep_RequestOutcomeOnNeedRefreshIsIllegal
    state_test.go:345: 状态 "need_refresh" + 触发 success 应当返回 ErrIllegalTransition,实际 err=<nil>
--- FAIL: TestStep_RequestOutcomeOnNeedRefreshIsIllegal (0.00s)
=== RUN   TestStep_RequestOutcomeOnSuspectIsIllegal
    state_test.go:350: 状态 "suspect" + 触发 forbidden 应当返回 ErrIllegalTransition,实际 err=<nil>
--- FAIL: TestStep_RequestOutcomeOnSuspectIsIllegal (0.00s)
FAIL	gptrgtry/internal/pool	0.663s
```

### M2 · 删掉 R3 的终态分支（`case StatusBanned, StatusDead, StatusDisabled:` 整块）

预期：T28 变红。**实测红**：

```
=== RUN   TestStep_TerminalStatesAbsorbSignals
    state_test.go:358: 终态 "banned" 吸收信号不该报错,却报: 不合法的状态迁移
--- FAIL: TestStep_TerminalStatesAbsorbSignals (0.00s)
FAIL	gptrgtry/internal/pool	0.600s
```

### M3 · 403 分支 `count >= p.ForbiddenThreshold` 改成 `count > p.ForbiddenThreshold`

预期：T9 变红。**实测红**（T8 / T10 / T11 仍绿，说明它们没有把「恰好等于阈值」和「超过阈值」混为一谈）：

```
=== RUN   TestStep_ForbiddenCountsAndSuspects
--- PASS: TestStep_ForbiddenCountsAndSuspects (0.00s)
=== RUN   TestStep_ForbiddenAtThresholdBans
    state_test.go:139: Next = "suspect",期望 "banned"
    state_test.go:145: banned 是终态不限时,Until 应为零值,实际 2026-12-02 10:30:00 +0000 UTC
--- FAIL: TestStep_ForbiddenAtThresholdBans (0.00s)
=== RUN   TestStep_ForbiddenOverThresholdBans
--- PASS: TestStep_ForbiddenOverThresholdBans (0.00s)
=== RUN   TestStep_ForbiddenWithoutThresholdOnlyCounts
--- PASS: TestStep_ForbiddenWithoutThresholdOnlyCounts (0.00s)
FAIL	gptrgtry/internal/pool	0.657s
```

### M4 · `release := a.Status == StatusInUse` 改成 `release := false`

预期：T3 / T5 变红。**实测两条全红**：

```
=== RUN   TestStep_SuccessFromInUseReleasesLease
    state_test.go:66: 离开 in_use 必须释放租约(ReleaseLease 应为 true)
--- FAIL: TestStep_SuccessFromInUseReleasesLease (0.00s)
=== RUN   TestStep_UnauthorizedGoesNeedRefresh
    state_test.go:88: 离开 in_use 必须释放租约(ReleaseLease 应为 true)
--- FAIL: TestStep_UnauthorizedGoesNeedRefresh (0.00s)
FAIL	gptrgtry/internal/pool	0.752s
```

### M5 · `stepTimeElapsed` 里 `case StatusSuspect:` 的**整个 `if` 守卫**删掉

预期：T21 变红（卡片另称「T17 也一起红，属预期」）。**实测 T21 红**：

```
    state_test.go:300: Next = "fresh",期望 "suspect"
    state_test.go:303: Until = 0001-01-01 00:00:00 +0000 UTC,期望原值 2026-12-02 10:20:00 +0000 UTC
--- FAIL: TestStep_SuspectNotElapsedStays (0.00s)
--- PASS: TestStep_CooldownNotElapsedStays (0.00s)
--- PASS: TestStep_SuspectElapsesToFresh (0.00s)
FAIL	gptrgtry/internal/pool	0.630s
```

⚠️ **T17 在这条变异下仍绿**，与卡片括注不符。原因很直白：M5 按卡片原文只动 `case StatusSuspect:` 这一个分支，`case StatusCooldown:` 的守卫原封不动，所以「cooldown 未到期」的行为压根没被改到。**这一条不是测试没覆盖，是卡片对 M5 的括注写错了**（见「六、顾虑」）。我没有为了凑「T17 也红」去改 cooldown 分支或加额外测试。

### M6 · `TriggerQuotaExhausted` 分支里 `if p.ResetAt.IsZero() { … } else { … }` 整块删掉

预期：T13 变红（T12 也一起红，属预期）。**实测两条全红**：

```
    state_test.go:183: Until = 0001-01-01 00:00:00 +0000 UTC,期望 2026-12-02 13:00:00 +0000 UTC
--- FAIL: TestStep_QuotaExhaustedUsesResetAt (0.00s)
    state_test.go:194: Until = 0001-01-01 00:00:00 +0000 UTC,期望 2026-12-02 16:00:00 +0000 UTC
--- FAIL: TestStep_QuotaExhaustedFallsBackToSixHours (0.00s)
FAIL	gptrgtry/internal/pool	0.660s
```

### 还原确认

六条全部还原后：`go test ./internal/pool/... -count=1` → 两个包全绿；`git status --short` → 空（工作区干净，提交内容 = 原始实现）。

---

## 四、改了哪些文件

| 文件 | 动作 |
|---|---|
| `internal/pool/state.go` | **新建**（本卡交付物） |
| `internal/pool/state_test.go` | **新建**（本卡交付物） |
| `docs/orchestration/reports/P3-3-report.md` | **新建**（本报告） |

未改：`internal/pool/store.go`、`internal/pool/model.go`、`internal/pool/sqlite/**`、`internal/imgapi/**`、卡片状态字段（`status` / `stage` / `agent` / `commit`）、`docs/orchestration/` 下的日志与账本。

---

## 五、自查发现

1. **`gofmt` 与「照抄」的一处冲突（已就地修正，语义不变）**
   卡片「六、API 全文」里 `Step` 的文档注释有一行是缩进续行（`//    调用方负责把 Transition 执行到存储层。`）。Go 1.19+ 的 `gofmt` 会把它改写成 tab 缩进的代码块，于是 `gofmt -d` 不干净。我把那一行**去缩进**成同级的普通注释行（`// 调用方负责把 Transition 执行到存储层。`），既保留原意，又让 `gofmt -d` 无输出、注释读起来更顺。`state_test.go` 里另有一处 map 字面量对齐被 `gofmt` 修正（纯对齐）。除此之外，代码与卡片逐字一致。

2. **T35 断言比卡片要求更强**：卡片只要求「断言 Reason 不含邮箱/token/口令字样」。我加了一张**短标签白名单**（21 个合法 Reason 全列进去）+ 凭据字样黑名单（`test@example.com` / `token` / `password` / `passwd` / `secret` / `cookie` / `@`），并对 **9 态 × 13 触发**的笛卡尔积逐一检查（合法迁移查白名单，非法迁移查错误文本必须等于哨兵原文）。没有断言「一定出现 `***`」这类恒真断言。

3. **T28 三种终态各测一遍**：`banned` / `dead` / `disabled` 各断言「不报错 + `Next == 当前状态` + `Reason == "terminal_ignored"` + `ReleaseLease == false`」。

4. **`Transition.Until` 零值 ≠ 调用方可以不写**：本卡是纯函数，不碰存储层；`Until` 为零值时**调用方应当把 `status_until` 清成 NULL**（否则 `cooldown` → `fresh` 之后还留着旧的到期时刻，`ReclaimExpiredLeases`/巡检会误判）。这属于 P3-4 的存储层义务，卡片「九、交给下游的义务」里已列了 S6/S7，**但没有明写「清 status_until」**。建议协调方在 P3-4 卡片补一条。

5. **`forbidden_count` 的跨窗口累计**：`suspect` → `fresh` 时 `CountForbidden=false`，计数靠数据库里的原值保留（不靠这次 +1）。这一点 T20 断死了（`CountForbidden` 必须为 false），P3-4 落地时**不要**在归还路径上额外 +1。

6. **本卡不 import `internal/imgapi`**（S3）：已核对，`internal/pool` 的依赖里没有 imgapi。上游 sentinel → `pool.Trigger` 的映射留给 P3-8。

---

## 六、顾虑

1. **卡片对 M5 的括注与实现路径不符（唯一需要协调方知情的点）**：卡片写「M5 ⇒ T21 变红（**T17 也一起红**，属预期）」。但 M5 按卡片原文只删 `case StatusSuspect:` 的 `if` 守卫，`case StatusCooldown:` 未被触碰 ⇒ **T17 实测仍绿**。T21（卡片点名的必红项）确实红了，证据见上。判断：卡片括注有误，**代码与测试都不需要改**；若协调方坚持要「T17 也红」，那 M5 的描述应改成「同时删掉 `cooldown` 与 `suspect` 两个分支的守卫」——但那样就不是原卡片描述的变异了。我按卡片原文执行，未凑证据。

2. **`internal/pool/sqlite` 现有 41 条用例**（卡片写「既有 39 条」）。与本卡无关（存储层未动，41 条全绿），只是计数与卡片描述有出入，供协调方核对。

3. **本卡不实现存储侧落地**：S6（`ReleaseLease` 加 `AND status='in_use'`）、S7（`SetStatus` 离 `in_use` 时清租约字段）按卡片约定落在 P3-4，**本卡的 `Transition.ReleaseLease` 只是给 P3-4 的信号**。若 P3-4 落地前有人按现存储层直接调 `ReleaseLease`，仍会出现卡片里说的「suspect 被洗回 fresh」——**这两条必须一起落地，不能只落一半**。

---

## 七、结论

- 39 条测试用例（T1~T39）全部落地并通过；`internal/pool` 6 → 45 条，全绿。
- 六条变异自证全部跑过，**六条都能交出预期的 RED**（M5 的 T21 红、T17 绿，原因见「六、顾虑」1）。
- `go build ./...` / `go vet ./...` / `CGO_ENABLED=0 go build ./...` / `go test ./... -count=1` 全绿；工作区干净；提交只含两个交付文件。
- **状态：DONE_WITH_CONCERNS**（顾虑仅为 M5 括注与卡片表述不符，不影响实现正确性）。

---

# 修复轮 1（2026-12-02）

任务评审提了 3 条 Important，协调方裁定：**两条进修复轮（只改测试，不改状态机语义）**，
一条（Important 3，卡片清单不完整）协调方已自己改完卡片、代码不用动。

- **提交**：`d3e9783 test(pool): 钉住默认值字面值与非法迁移格子`
- **BASE**：修复轮开始时的 HEAD 是 `76d8fb2 docs(pool): P3-3 任务评审裁定…`（协调方先落的那笔）
- **执行者**：实现 agent（Claude Code）

## 一、这一轮改了什么

### 1. Important 1 —— 三个默认时长断**字面值**（不断常量）

| 用例 | 改前 | 改后 |
|---|---|---|
| T7 | `base.Add(DefaultCooldown)` | `base.Add(60 * time.Second)` |
| T11 | 无 `Until` 断言 | 补 `base.Add(30 * time.Minute)`，输入显式写成 `SuspectWindow: 0`（走兜底路径） |
| T13 | `base.Add(DefaultQuotaCooldown)` | `base.Add(6 * time.Hour)` |

三处都加了注释：「**断字面值**不断常量 —— 断常量等于恒真（把常量改掉测试照样绿）；这是**规格值**，要改它先改规格」。
这样把 `60s→5min`、`6h→1h`、`30min→1h` 三条变异变成**可证伪**的（M7 / M8 / M9 见下）。

### 2. Important 2 —— 补 T40~T51（12 条），把非法迁移的格子钉死

按卡片「七、测试用例表」逐字照抄：

| # | 测试名 | 钉住什么 |
|---|---|---|
| T40 | `TestStep_CooldownWithZeroUntilIsTreatedAsElapsed` | 零值 `status_until` ⇒ 视为已到期 ⇒ `fresh` / `cooldown_done` |
| T41 | `TestStep_QuotaWithZeroUntilIsTreatedAsElapsed` | 同上 ⇒ `fresh` / `quota_ready` |
| T42 | `TestStep_SuspectWithZeroUntilIsTreatedAsElapsed` | 同上 ⇒ `fresh` / `suspect_expired`，且 `CountForbidden=false` |
| T43 | `TestStep_RefreshSucceededOnInUseIsIllegal` | `in_use` + `RefreshSucceeded` 非法 |
| T44 | `TestStep_RefreshFailedOnInUseIsIllegal` | `in_use` + `RefreshFailed` 非法 |
| T45 | `TestStep_TimeElapsedOnInUseIsIllegal` | `in_use` + `TimeElapsed` 非法 |
| T46 | `TestStep_TimeElapsedOnNeedRefreshIsIllegal` | `need_refresh` + `TimeElapsed` 非法 |
| T47 | `TestStep_ManualEnableOnNeedRefreshIsIllegal` | `need_refresh` + `ManualEnable` 非法 |
| T48 | `TestStep_ManualDisableOnBannedIsIllegal` | `banned` + `ManualDisable` 非法 |
| T49 | `TestStep_ManualDisableOnDeadIsIllegal` | `dead` + `ManualDisable` 非法 |
| T50 | `TestStep_TimeElapsedOnTerminalIsIllegal` | 三种终态 + `TimeElapsed` 非法（**各测一遍**） |
| T51 | `TestStep_UnknownTriggerIsIllegal` | `Trigger(999)` 非法 |

### 3. `internal/pool/state.go` —— **只加注释，零逻辑改动**

`Transition.Until` 字段注释补一句「⚠️ 零值 ⇒ 调用方把 `status_until` 写成 NULL（见 P3-4 卡片）」。
**状态机语义一个字没动**（零值 `status_until` ⇒ 视为已到期 ⇒ 回 `fresh`，保持协调方裁定的现状）。

## 二、覆盖它的测试（谁钉住哪条变异）

| 变异 | 被哪条测试钉住 |
|---|---|
| M7 `DefaultCooldown` 改值 | T7 |
| M8 `DefaultQuotaCooldown` 改值 | T13 |
| M9 `DefaultSuspectWindow` 改值 | T11 |
| M10 删 `ManualDisable` 的终态守卫 | T48 / T49（外加 T33） |
| M11 `ManualEnable` 守卫放宽 | T47（外加 T29 / T30 / T31 / T39 / T35） |
| M12 零值 `status_until` 语义反转 | T40 / T41 / T42 |
| M13 `RefreshSucceeded` 守卫放宽 | T43 |

## 三、测试命令与输出

```
$ go build ./...            # 通过
$ go vet ./...              # 通过
$ CGO_ENABLED=0 go build ./...  # 通过
$ go test ./... -count=1    # 全绿（18 个包 ok，0 FAIL）

$ go test ./internal/pool/ -count=1 -v | grep -c "^--- PASS"
57                            # 45 → 57（新增 T40~T51 共 12 条）

$ go test ./internal/pool/sqlite/ -count=1 -v | grep -c "^--- PASS"
41                            # 未受影响（本卡不改存储层）
```

格式：`gofmt -l internal/pool/state.go internal/pool/state_test.go` 无输出；
`git show :internal/pool/state.go | gofmt -d` 与 `git show :internal/pool/state_test.go | gofmt -d` 均无输出（索引版本干净）。
工作区：`git status --short` 空。

## 四、变异自证 M7~M13（逐条真实 RED 输出）

方法同上一轮：改坏 → 跑测试拿 RED → `git checkout -- internal/pool/state.go` 还原 → 复跑确认全绿。
**每条还原后工作区都干净**（最后一次还原后只剩 `state.go` 的 CRLF/LF 归一化噪音，
`git diff` 为空、`git add` 后即消失，**内容与 HEAD 逐字一致**），**没有任何改坏的代码进入提交**。

### M7 · `DefaultCooldown`：`60 * time.Second` → `5 * time.Minute`

```
=== RUN   TestStep_RateLimitedFallsBackToDefault
    state_test.go:115: Until = 2026-12-02 10:05:00 +0000 UTC,期望 2026-12-02 10:01:00 +0000 UTC
--- FAIL: TestStep_RateLimitedFallsBackToDefault (0.00s)
FAIL	gptrgtry/internal/pool	0.627s
```

### M8 · `DefaultQuotaCooldown`：`6 * time.Hour` → `1 * time.Hour`

```
=== RUN   TestStep_QuotaExhaustedFallsBackToSixHours
    state_test.go:203: Until = 2026-12-02 11:00:00 +0000 UTC,期望 2026-12-02 16:00:00 +0000 UTC
--- FAIL: TestStep_QuotaExhaustedFallsBackToSixHours (0.00s)
FAIL	gptrgtry/internal/pool	0.672s
```

### M9 · `DefaultSuspectWindow`：`30 * time.Minute` → `1 * time.Hour`

```
=== RUN   TestStep_ForbiddenWithoutThresholdOnlyCounts
    state_test.go:178: Until = 2026-12-02 11:00:00 +0000 UTC,期望 2026-12-02 10:30:00 +0000 UTC
--- FAIL: TestStep_ForbiddenWithoutThresholdOnlyCounts (0.00s)
FAIL	gptrgtry/internal/pool	0.742s
```

### M10 · `TriggerManualDisable` 里拒绝终态的 `case StatusBanned, StatusDead, StatusDisabled:` 整块删掉

```
    state_test.go:429: 状态 "disabled" + 触发 manual_disable 应当返回 ErrIllegalTransition,实际 err=<nil>
--- FAIL: TestStep_ManualDisableFromDisabledIsIllegal (0.00s)
    state_test.go:626: 状态 "banned" + 触发 manual_disable 应当返回 ErrIllegalTransition,实际 err=<nil>
--- FAIL: TestStep_ManualDisableOnBannedIsIllegal (0.00s)
    state_test.go:631: 状态 "dead" + 触发 manual_disable 应当返回 ErrIllegalTransition,实际 err=<nil>
--- FAIL: TestStep_ManualDisableOnDeadIsIllegal (0.00s)
```

（T48 / T49 按卡片点名红；T33 一并红，属预期。）

### M11 · `TriggerManualEnable` 的守卫放宽成「任何 current 都接受」（删掉三个 case，直接返回 `fresh`）

```
--- FAIL: TestStep_ManualEnableFromDisabled (0.00s)
--- FAIL: TestStep_ManualEnableFromBanned (0.00s)
--- FAIL: TestStep_ManualEnableFromDead (0.00s)
--- FAIL: TestStep_ReasonNeverCarriesUpstreamText (0.00s)
--- FAIL: TestStep_ManualEnableFromInUseIsIllegal (0.00s)
--- FAIL: TestStep_ManualEnableOnNeedRefreshIsIllegal (0.00s)
```

（T47 按卡片点名红；T29/T30/T31 按卡片属预期；另有两条**额外**红：T39（`in_use`+`ManualEnable` 现在被放行）
与 T35（`Reason` 变空串，不在短标签白名单里）—— 都是这条变异的合理后果，说明这两格也有牙齿。）

### M12 · 零值 `status_until` 语义反转：三处 `!a.StatusUntil.IsZero() && a.StatusUntil.After(now)` → `a.StatusUntil.After(now) || a.StatusUntil.IsZero()`

```
    state_test.go:560: Next = "cooldown",期望 "fresh"
    state_test.go:563: Reason = "cooldown_not_elapsed",期望 "cooldown_done"
--- FAIL: TestStep_CooldownWithZeroUntilIsTreatedAsElapsed (0.00s)
    state_test.go:573: Next = "quota_exhausted",期望 "fresh"
    state_test.go:576: Reason = "quota_not_ready",期望 "quota_ready"
--- FAIL: TestStep_QuotaWithZeroUntilIsTreatedAsElapsed (0.00s)
    state_test.go:587: Next = "suspect",期望 "fresh"
    state_test.go:590: Reason = "suspect_not_expired",期望 "suspect_expired"
--- FAIL: TestStep_SuspectWithZeroUntilIsTreatedAsElapsed (0.00s)
```

（T40 / T41 / T42 三条全红，与卡片一致。）

### M13 · `TriggerRefreshSucceeded` 的守卫改成 `if a.Status != StatusNeedRefresh && a.Status != StatusInUse`

```
    state_test.go:601: 状态 "in_use" + 触发 refresh_succeeded 应当返回 ErrIllegalTransition,实际 err=<nil>
--- FAIL: TestStep_RefreshSucceededOnInUseIsIllegal (0.00s)
```

### 还原后的最终确认

```
$ go test ./internal/pool/... -count=1
ok  	gptrgtry/internal/pool        	0.731s
ok  	gptrgtry/internal/pool/sqlite 	3.662s

$ go build ./... && go vet ./... && CGO_ENABLED=0 go build ./... && go test ./... -count=1
# 全绿，0 FAIL
```

## 五、改动文件

| 文件 | 动作 |
|---|---|
| `internal/pool/state_test.go` | 改 T7 / T11 / T13 的断言（断字面值）；新增 T40~T51（12 条） |
| `internal/pool/state.go` | **仅注释**：`Transition.Until` 补一句「零值 ⇒ 调用方把 `status_until` 写成 NULL（见 P3-4 卡片）」；逻辑零改动 |
| `docs/orchestration/reports/P3-3-report.md` | 追加本节 |

未改：卡片状态字段（`status` / `stage` / `agent` / `commit` / `fix_round`）、`docs/orchestration/` 下的其它文件、
`internal/pool/store.go`、`internal/pool/model.go`、`internal/pool/sqlite/**`。

## 六、顾虑

1. **Important 1 / 2 两条已闭环**：评审实测存活的三条变异（`60s→5min`、`6h→1h`、`30min→1h`）
   与三条守卫放行（`in_use`+`RefreshSucceeded`、`in_use`+`TimeElapsed`、`banned`+`ManualDisable`）
   现在**全部被测试钉死**（M7~M13 逐条 RED 为证）。**没有为凑证据改任何状态机语义。**

2. **M11 的额外 RED（T35 / T39）**：卡片只点了 T47 与「T29/T30/T31 也会红，属预期」，
   实测还有 T35（`Reason` 空串不在白名单）与 T39（`in_use`+`ManualEnable` 被放行）两条红。
   这是该变异的自然后果，**不是误报**，如实记录。

3. **零值 `status_until` 的语义本轮只做「钉死」，不做「改动」**：
   实现维持协调方裁定的「零值 ⇒ 视为已到期 ⇒ 回 `fresh`」，由 T40/T41/T42 钉住。
   ⚠️ 由此带来一条**下游约束**：调用方若想把一个号停在 `cooldown`/`suspect`/`quota_exhausted`，
   **必须写出非零的 `status_until`** —— 否则那个号会被巡检立刻捞回池。
   这条约束建议协调方在 P3-4 卡片里也写一句（目前 P3-4 只写了「零值 ⇒ 写 NULL」）。

4. **`git checkout --` 还原后 `git status` 偶发显示 ` M internal/pool/state.go`**：
   这是 `core.autocrlf=true` 的老噪音（工作区 LF、索引 LF，但 git 认为需要 CRLF 归一化），
   `git diff` 为空、`git add` 后即消失，**内容与 HEAD 逐字一致**。提交前已确认 index blob 未变。

5. **状态机语义一个字没动**：`state.go` 本轮只加了一行注释。
   协调方裁定的「零值 `status_until` ⇒ 视为已到期」与 Important 3 的清单补全都**不需要改代码**。

## 七、结论

- `internal/pool` 45 → **57** 条（T40~T51 新增 12 条），全绿；`internal/pool/sqlite` 41 条不受影响。
- M7~M13 共 7 条新变异全部跑过，**七条都能交出预期的 RED**。
- `go build ./...` / `go vet ./...` / `CGO_ENABLED=0 go build ./...` / `go test ./... -count=1` 全绿；工作区干净。
- **状态：DONE**（仅剩第 3 条给 P3-4 的建议，不影响本卡验收）。
