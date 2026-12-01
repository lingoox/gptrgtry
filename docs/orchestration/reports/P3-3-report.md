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
