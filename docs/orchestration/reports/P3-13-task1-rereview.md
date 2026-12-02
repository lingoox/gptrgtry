# P3-13 Task 1 复审(fix 轮 1)—— 范围受限复审

- **复审对象**:`0d96000`(代码)+ `f4611f3`(报告);BASE `3faddc2`,HEAD `f4611f3`
  (注:HEAD 之后协调方又提交了 `d41b154`,把方案/卡片里的 P313-M10 订正成 M10 / M10b 两条 —— 本轮一并核对)
- **工作目录**:`D:/lingoox_workspace/gptrgtry/.claude/worktrees/feature+p2-imgapi-fingerprint-templates`
- **被复审的评审**:`docs/orchestration/reports/P3-13-task1-review.md`(0 Critical / **2 Important**:I-1、I-2)
- **需求来源(唯一事实来源)**:方案 `docs/superpowers/plans/2026-12-02-p3-13-refresh-worker.md`
  (卡片 `docs/orchestration/tasks/P3-13.md:845-848` / `:885-886` 内联同一份正文 ⇒ 读方案即可)
- **复审方式**:读本轮 diff 与当前代码 + 只读探针(`git show :<file> | gofmt -d`、`go vet ./internal/pool/...`、
  标点扫描、调用方比对、4 条新测试的**定向** `-run` 探针)。**没有重跑实施者已跑过的整套测试**。

---

## 一、结论(先给答案)

| 项 | 结论 |
|---|---|
| **I-1(池侧缺「新 token 为空」守卫)** | ✅ **已关闭** —— 两道防线都到位,位置正确,不误伤合法路径,错误文案不带凭据 |
| **I-2(`RefreshOne` 注释与行为相反 / 返回值二义)** | ✅ **已关闭** —— 注释整体重写并与代码逐句对齐;返回值语义定死为「这个号现在是不是 `fresh`」,**二义消失**;`T1.14` 原断言一字未改弱 |
| **新引入 Critical / Important** | **0 Critical / 0 Important** —— 守卫不会把正常续期误判成失败;`RefreshOne` 多查一次库在事务外,无死锁、无性能问题 |
| **要不要进 fix 轮 2** | **不需要** —— 两条 Important 均已关闭,剩下的全是 Minor(可归档时顺手改两行注释,或入账本) |

**总体:本轮 fix 可以收口。**

---

## 二、I-1 的复审(逐条)

### 2.1 池侧守卫:位置**正确**

`internal/pool/refresh.go:248-262`:

```go
	if outcome.Dead {
		return w.markDead(ctx, acc.ID, outcome.Reason)   // ← 判死路径不受影响
	}
	// ⚠️ **新 token 为空 ⇒ 当作系统级失败**,状态与凭据都不动。
	if outcome.AccessToken == "" || outcome.RefreshToken == "" {
		return refreshOutcome{}, errors.New("续期结果里没有新 token")
	}
	return w.applyTokens(ctx, acc.ID, outcome)             // ← 守卫在落库之前
```

- 位置与协调方给的**逐字一致**:在 `if outcome.Dead { ... }` **之后**、`return w.applyTokens(...)` **之前**。
- **判死路径不受影响**:`outcome.Dead` 先于空 token 判断 ⇒ 账号侧终态(`refresh_token` 被作废)仍然照常判死,
  不会被空 token 守卫截胡(截胡了反而会把死号留在 `need_refresh`)。
- 返回 `refreshOutcome{}` + `error` ⇒ 走 `Sweep` 的**系统级失败**分支(`rep.Failed++`,`Failures` 记一条),
  **状态与凭据都不动** ⇒ 下一轮再来。语义与 L19 一致。

### 2.2 存储层守卫:根因封死,**不误伤**合法路径

`internal/pool/sqlite/sqlite.go:523-527`(在任何 `Exec` **之前**):

```go
func (s *Store) SetTokens(ctx context.Context, id int64, accessToken, refreshToken string) error {
	if accessToken == "" || refreshToken == "" {
		return fmt.Errorf("账号 id=%d: 新 token 不能为空", id)
	}
```

- **不误伤**:全仓 `SetTokens` 的**生产调用方只有一个** —— `internal/pool/refresh.go:287`(`applyTokens`),
  而池侧守卫已经保证传进去的两个 token 非空 ⇒ 合法路径永远碰不到这道守卫。
  (复核:`grep -rn "SetTokens" --include=*.go` 除接口声明外,生产代码只有 `refresh.go:287` 一处;
  测试里的 `T1.8` 传的是非空 token ⇒ 仍 PASS。)
- **守卫在写之前**:返回时一次 `Exec` 都没发生 ⇒ 不会出现「一半写进去」的中间态。
- **事务内同样生效**:`WithTx` 里造的是**同一个 `*Store` 类型**(`sqlite.go:257`:`&Store{db: s.db, q: tx, ... inTx: true}`)
  ⇒ 事务路径上的 `SetTokens` 也带这道守卫 —— 这正是 P313-M10 的红因能成立的前提(见 §四)。
- **错误信息不回显凭据**:只有账号 **id**(`id=%d`),没有 token 值、没有邮箱。✅

### 2.3 守卫会不会把「正常续期」误判成失败?

**不会。** 正常路径上上游 200 会同时给 `access_token` 与**轮换后的** `refresh_token`
(`internal/auth/refresh.go:35-38` 的注释:「**refresh_token 会被轮换**:响应里的 refresh_token 是新的,旧的那个立刻失效」)
⇒ 两个字段都非空 ⇒ 两道守卫都不触发。

**唯一被拦下的是「上游 200 但没给新 token」**——按 L19 就是**系统级失败**:
状态不动、库里那份**还有效**的 refresh_token 一个字节没变、下一轮重试。
即使上游其实**没轮换**(旧 rt 仍有效),下一轮仍能用旧 rt 续成功;若上游其实**已经轮换**了,
下一轮会拿到 400 invalid_grant ⇒ 桥包判死 ⇒ 号正常退池。**两种走向都不会丢号**,没有新的不可逆损失路径。

> 附:`internal/auth/refresh.go:88-90` 仍然只校验 `access_token` 非空、不校验 `refresh_token`(本卡范围外,评审已记)。
> 现在池侧把这条缺口**挡住了** ⇒ I-1 描述的「好号被打死」链已被彻底关闭。

---

## 三、I-2 的复审(逐条)

### 3.1 注释与代码是否逐句一致?

`internal/pool/refresh.go:193-204` 现在的注释逐句对照实现:

| 注释里的断言 | 代码 | 一致? |
|---|---|---|
| 「续期成功 ⇒ fresh ⇒ true」 | `applyTokens` → `Step(TriggerRefreshSucceeded)` → `Next: StatusFresh`(`state.go:150-154`,只允许 `need_refresh → fresh`) | ✅ |
| 「被判死 ⇒ dead ⇒ false」 | `markDead` → `Step(TriggerRefreshFailed)` → `Next: StatusDead`(`state.go:155-159`) | ✅ |
| 「它已经不是 need_refresh ⇒ 什么都没做,返回值按它现在的状态算」 | `refreshOne` 首行 `acc.Status != StatusNeedRefresh ⇒ skipped`(不调续期器、不写库) | ✅ |
| 「点名了一个不是 need_refresh 的号**不算错误**」 | `RefreshOne` 对 skipped **不返回 error** | ✅ |
| 「判死时返回 false」 | `cur.Status == StatusFresh` ⇒ dead ⇒ false | ✅ |

**旧的错误句子(「不套用跳过规则」)已被整体删除** —— 评审指出的「注释与行为相反」不再存在。

### 3.2 返回值语义是否真的没有二义了?

实现(`refresh.go:216-225`):

```go
	if _, err := w.refreshOne(ctx, acc); err != nil {
		return false, err
	}
	// ⚠️ **重读一次状态** …
	cur, err := w.store.GetAccount(ctx, id)
	if err != nil {
		return false, err
	}
	return cur.Status == StatusFresh, nil
```

- `false` 现在**只有一个含义**:「这个号现在**不是** `fresh`」(判死 / 被跳过 / 本来就不是 / 续期失败——但续期失败时 `err != nil`,由 error 通道区分)。
- 原来的二义(`false + err == nil` 既可能是判死也可能是被跳过)**消失了**:跳过与否都变成「按当前状态算」。
- **「能取号 ⇔ `fresh`」这个映射是准确的**:取号只从 `fresh` 里挑
  (`sqlite.go:435` `WHERE status = 'fresh'`、`sqlite.go:621` 领租约的 `UPDATE … WHERE id=? AND status='fresh'`)
  ⇒ 返回值 = 「它现在能不能被领走」,与下游(P4-1)的真实问题对得上。
- **API 形态不变**:`(bool, error)` 未变 ⇒ 不影响任何已存在的调用方。
  复核:`grep -rn "RefreshOne(" --include=*.go` 除 `internal/pool/refresh.go` 与测试外**零命中**
  ⇒ P4-1 还没接线,**本轮没有下游被破坏**。

### 3.3 `T1.14` 的原断言有没有被改弱?

**没有。** 本轮 `refresh_test.go` 的 diff 是**纯追加**(`@@ -903,3 +903,274 @@`,只有 `+` 行,无 `-` 行),
`T1.14`(`refresh_test.go:812-853`)一行未动:仍断言「返回 `true`」「续期器被调 1 次」「状态 `fresh`」
「两个 token 都换成新值」「不存在的号要报错」。且新语义下它**继续成立**(实测 PASS,见 §六探针)。

### 3.4 多查一次库:并发 / 死锁 / 性能

- **死锁:无。** `refreshOne` 内部的事务(`applyTokens` / `markDead`)在 `refreshOne` 返回前**已经提交或回滚**
  ⇒ 后续这次 `GetAccount` 走的是**事务外**的那份 store ⇒ 不会去抢那条正被占着的写连接
  (sqlite 连接池上限 1 的老坑在事务**内**才成立,这里不成立)。
- **性能:可忽略。** 一次本地 sqlite 主键读,`RefreshOne` 是**人工/低频**接口(P4-1 的续期探针),不在热路径上;
  `Sweep` 走的是 `refreshOne`,**没有**这次额外读 ⇒ 轮询路径零成本。
- **并发:良性 TOCTOU。** 事务提交与重读之间,别的进程可能把状态改掉(如被领走成 `in_use`)⇒ 返回值是
  「**重读那一刻**的状态」。这与新语义一致(返回的是「现在」),不是缺陷,但注释没点破(见 Minor m-5)。

---

## 四、4 条新测试:是不是真的在守护行为

| 编号 | 函数(`refresh_test.go`) | 断言的东西 | 判定 |
|---|---|---|---|
| T1.16 | `TestRefreshWorkerRejectsEmptyRefreshToken`(:920) | `Failed=1`、`Refreshed=0`、`Dead=0`、`Failures` 恰好 1 条且 `Failures[0].ID` 是那个 id、`Failures[0].Reason` **逐字**等于池侧守卫文案;**状态仍是 `need_refresh`**;`access_token`/`refresh_token` **都**逐字等于旧值;**续期器被调了 1 次** | ✅ 不是空断言:状态、两个 token、报告三个计数、失败明细、调用次数**七项**都断言到具体值 |
| T1.17 | `TestRefreshWorkerRejectsEmptyAccessToken`(:982) | 同上(空的是 access token) | ✅ 同上 |
| T1.18 | `TestSetTokensRejectsEmptyTokens`(:1036) | 空 access / 空 refresh / 两个都空**三种**都**报错**;错误里**有** `id=N`、**没有**任何 token 值;报错后**行一个字段都没变**:`access_token` / `refresh_token` / `status` / `last_error` / `updated_at` 前后全等 | ✅ 断言的是**对的对象**(错误文本 + 行未变);「错误里不许出现 token 值」这一条能真的抓住「把 token 值拼进错误」的写法 |
| T1.19 | `TestRefreshWorkerRefreshOneReportsCurrentFreshness`(:1101) | 点名 `fresh` 的号 ⇒ **返回 `true`**、**续期器 0 次**、token 未被动;点名 `dead` 的号 ⇒ **返回 `false`**、续期器 0 次;点名 `need_refresh` 的号而续期判死 ⇒ **返回 `false`** 且号真的变成 `dead` | ✅ 覆盖了协调方要的两条(fresh⇒true / dead⇒false),并多补了「判死 ⇒ false」 |

**没有「只断言不崩」式的空断言**;没有断言错对象(报告计数断言的是 `rep`,状态/token 断言的是**库里那个号**,调用次数断言的是**注入的假续期器**)。
`Failures` 条数用 `Errorf` 不用 `Fatalf`(:955 的注释已说明)⇒ 后续状态/凭据断言仍会跑 ⇒ 变异自证看得到全部红因。

⚠️ 唯一的小瑕疵:T1.17 **没有**像 T1.16 那样断言 `Failures[0].ID`(= Minor m-6)。不影响护栏有效性(其余断言已足够定位)。

---

## 五、P313-M10 / P313-M10b 的红因与实现是否自洽

**核对对象**:方案 `:781-782` / 卡片 `:885-886`(`d41b154` 已订正)与实施报告 §十一·1 的两段真实输出。

### 5.1 P313-M10(只删**池侧**守卫)

方案写的红因:*「空 token 落到存储层 ⇒ 被 `SetTokens` 的**第二道防线**挡住(错误文案变成「账号 id=N: 新 token 不能为空」)⇒ T1.16/T1.17 断言的池侧守卫文案对不上 ⇒ 红。」*

**代码路径复核**(不依赖实施者的输出,独立推演):
`refreshOne` 不再拦 ⇒ 走 `applyTokens` ⇒ 事务内 `tx.GetAccount`(状态仍 `need_refresh`)⇒ `tx.SetTokens(ctx, id, "", "new-refresh-token")`
⇒ **事务内的 `*Store` 也带存储层守卫**(`sqlite.go:257` 是同一个类型)⇒ 返回 `"账号 id=1: 新 token 不能为空"` ⇒ 事务回滚
⇒ `refreshOne` 返回 error ⇒ `Sweep` 记 `Failed=1`、`Failures[0].Reason = "账号 id=1: 新 token 不能为空"`
⇒ T1.16/T1.17 断言 `Reason == "续期结果里没有新 token"` ⇒ **红**,红因**逐字**等于方案写的那条。✅

实施者实测输出(`Failures[0].Reason="账号 id=1: 新 token 不能为空"`)与推演一致 ⇒ **自洽**。

### 5.2 P313-M10b(两道守卫都删)

方案写的红因:*「空 token 真落库(`refresh_token` 落成 NULL)⇒ 状态却回了 `fresh` ⇒ 断言「状态仍是 need_refresh」「库里 token 一个字节都没变」红。」*

**代码路径复核**:两道都没了 ⇒ `SetTokens` 把空串经 `nullString` 写成 SQL NULL、`applyTokens` 继续 `Step(TriggerRefreshSucceeded)`
⇒ 状态 `need_refresh → fresh` ⇒ 断言「状态仍是 `need_refresh`」「`access_token`/`refresh_token` 仍是旧值」**双双变红**。
实施者实测输出正是 `status="fresh"` + `refresh_token=""`(= NULL)+ `Refreshed=1` ⇒ **自洽**。✅

### 5.3 结论

**两条变异的红因都与实现路径自洽、与协调方订正后的方案/卡片逐字对上。** 实施者的顾虑 1 描述准确:
「空 token 落库 ⇒ 状态却回了 fresh」这个红因**在存储层守卫存在时确实发生不了**(两道都挡),
差异只在**哪一道在挡**(错误文案)⇒ 断言池侧守卫的固定文案是「池侧守卫在不在」的**唯一可观测抓手**。
补跑 P313-M10b 把协调方写的那条链**完整演示**了一遍(证明它真能走通)—— 这是**加分项**,不是放水。

> 附:断言错误文案这种做法,把「续期结果里没有新 token」这句文案事实上变成了池侧的**对外契约**
> (改文案就要同步改测试)。取舍合理(行为后果在两道守卫都在时本来就一样),但建议在守卫注释里点一句(Minor m-3)。

---

## 六、只读探针(本轮自己跑的)

```
$ git show :internal/pool/refresh.go | gofmt -d          # 无输出
$ git show :internal/pool/refresh_test.go | gofmt -d      # 无输出
$ git show :internal/pool/sqlite/sqlite.go | gofmt -d     # 无输出
$ go vet ./internal/pool/...                             # 无输出
$ go test ./internal/pool/ -run 'TestRefreshWorkerRejectsEmpty|TestSetTokensRejectsEmptyTokens|TestRefreshWorkerRefreshOneReportsCurrentFreshness|TestRefreshWorkerRefreshOne$' -count=1 -v
--- PASS: TestRefreshWorkerRefreshOne (0.07s)
--- PASS: TestRefreshWorkerRejectsEmptyRefreshToken (0.07s)
--- PASS: TestRefreshWorkerRejectsEmptyAccessToken (0.07s)
--- PASS: TestSetTokensRejectsEmptyTokens (0.07s)
--- PASS: TestRefreshWorkerRefreshOneReportsCurrentFreshness (0.07s)
ok  gptrgtry/internal/pool 0.581s
```

- 标点扫描(新增行):全角 `，；：（）` 与「中文后跟半角句点」**零命中** ⇒ 注释口径合规。
- 凭据扫描:新增代码/测试里只有 `example.com` 占位与 `old-/new-/keep-` 假 token ⇒ 无真实凭据。
- 新增测试**无** `time.Sleep`、**无**网络调用(续期器是注入的假实现)⇒ 全离线。
- `RefreshOne` 的仓内调用方:除池侧自身与测试外**零命中** ⇒ 语义变更本轮无破坏面。
- 探针产物:无临时文件残留(`git status --porcelain` 只多出本报告文件)。

---

## 七、实施者 5 条顾虑的逐条裁决

| # | 顾虑 | 裁决 | 归属 |
|---|---|---|---|
| 1 | **P313-M10 的红因与协调方给的不一样**(因为存储层那道也挡 ⇒ 「落库 ⇒ 回 fresh」发生不了,差异只在错误文案);补跑 P313-M10b 后与协调方写的逐字对上 | **描述准确,不是误判**。协调方已在 `d41b154` 把方案/卡片订正成 M10 / M10b 两条、红因分别写清 ⇒ **文档侧已闭环**;本轮代码/测试**不需要再动**。T1.16/T1.17 额外断言池侧守卫文案是**必要**的(否则 P313-M10 变不红),不是「为变红而写死」 | 已闭环(无代码动作) |
| 2 | `SetTokens` 从此不能用来「清空」token | **真取舍,成立**。当前全仓没有「清空凭据」的调用方;将来若要注销凭据,应另开语义不同的方法。**不要放宽这道守卫**(放宽就等于把「空 rt ⇒ 判死」重新变成自噬)。代码注释(`sqlite.go:518-522`)已把这个理由写清楚 | Minor(账本),**明确不建议改** |
| 3 | `RefreshOne` 返回语义变了,下游要同步改;现在多查一次库(事务外,不死锁) | **描述准确**。补充两点:① 仓内**暂无**外部调用方(P4-1 未接线)⇒ 本轮无破坏面;② 「多查一次库」无死锁(事务已提交/回滚)、无性能问题(`Sweep` 热路径**不受影响**)。P4-1 接线时必须按新语义读 | Minor(账本 + P4-1 前置提醒) |
| 4 | 存量库里 `refresh_token` 为 NULL 的号上线即死 | **真问题,且本卡改不了**(要动数据)。上线前应查一遍存量(评审 §六·4 已记)⇒ 建议入账本并列为上线前检查项 | Minor(账本 + 上线检查项) |
| 5 | 8 条 Minor 按指示一条未改代码 | **与指示一致,核对无夹带**:本轮代码改动只有 `internal/pool/refresh.go` / `internal/pool/refresh_test.go` / `internal/pool/sqlite/sqlite.go` 三个文件,没有顺手改 `state.go`、索引、超时时长等任何 Minor 涉及的地方 | ✅ 无问题 |

---

## 八、问题清单(本轮新增 / 遗留)

### Critical

**无。**

### Important

**无。** 两条 Important(I-1、I-2)均已关闭;本轮没有引入新的 Critical / Important。

### Minor(全部可归档时顺手改,或入账本;**不构成 fix 轮 2 的理由**)

| # | 位置 | 问题 | 为什么 | 具体修法 |
|---|---|---|---|---|
| m-1 | `internal/pool/refresh_test.go:909`、`:981`;`docs/orchestration/reports/P3-13-task1-report.md:573-574` | **T 编号与方案/卡片相反**:方案 `:741-742` 写 T1.16 = `TestRefreshWorkerRejectsEmptyAccessToken`(空 **access** token)、T1.17 = `TestRefreshWorkerRejectsEmptyRefreshToken`(空 **refresh** token);而代码注释把「T1.16」写在 `TestRefreshWorkerRejectsEmptyRefreshToken` 头上、「T1.17」写在 `TestRefreshWorkerRejectsEmptyAccessToken` 头上,报告 §十一·1 的表**同样写反** | 函数名与 payload 都与方案一致,**行为覆盖不受影响**(两个方向都有全套断言);但按 T 编号查用例会查错行,变异自证的锚点也会指错用例 ⇒ 追账时容易误判「少了一条测试」 | 把 `refresh_test.go:909` 与 `:981` 两处注释的 T 编号对调;报告 §十一·1 的表同步对调。**建议以方案(函数名+payload)为准** |
| m-2 | `internal/pool/refresh_test.go:1101` | T1.19 的函数名 `TestRefreshWorkerRefreshOneReportsCurrentFreshness` 与方案/卡片写的 `TestRefreshWorkerRefreshOneOnNonNeedRefreshAccount` **不一致** | 行为上实现更全(多测了「判死 ⇒ false」),但方案里写死的函数名对不上 ⇒ 验收清单按名字核对会扑空 | 推荐改**方案/卡片**(实现的函数名更准,覆盖更多);若要保持方案原样,则把实现改名。**二选一,别两边都留** |
| m-3 | `internal/pool/refresh.go:260` | 池侧守卫的错误文案「续期结果里没有新 token」被 T1.16/T1.17 **逐字断言**着,但守卫的注释里没说这句子是契约 | 将来有人只想改个措辞就会把两条测试改红,且不知道为什么 ⇒ 容易出现「为了过测试把断言改弱」的坏修法 | 在守卫的注释里补一句:「⚠️ 这句文案被 T1.16/T1.17 逐字断言着(它是『池侧守卫在不在』的唯一可观测抓手)⇒ 改文案要同步改那两条用例」 |
| m-4 | `internal/pool/refresh.go:251-261` | 空 token ⇒ 系统级失败 ⇒ **状态与 `last_error` 都不动** ⇒ 库里查不到「这个号一直在失败」,只有内存报告里有 | 与遗留 M-4(错误码不落库)同源;账号若持续空 token,每分钟重试一次且**无痕** ⇒ 运维看不见 | 承 M-4 入账本;若要留痕,需给状态机加「连续系统级失败计数」或写 `last_error`(**另开卡**,别在本卡加) |
| m-5 | `internal/pool/refresh.go:219-225` | `RefreshOne` 的返回值是「**重读那一刻**的状态」;事务提交与重读之间若被别的进程改状态(例如被领走成 `in_use`),返回值会与本轮续期结果不一致 | 良性 TOCTOU,与新语义一致(返回的是「现在」);但注释没点破,下游 P4-1 可能误以为返回值与本次调用强相关 | 注释里补半句:「⚠️ 返回的是**重读那一刻**的状态 —— 提交与重读之间状态若被别的进程改掉(例如被领走成 in_use),返回值会随之变化」 |
| m-6 | `internal/pool/refresh_test.go:1000` 附近 | T1.17 **没有**像 T1.16 那样断言 `Failures[0].ID` | 不影响护栏有效性(其余六项断言已足够定位),但两条姊妹用例不对称 | 补两行(`Failures[0].ID != id` ⇒ `t.Errorf`) |

---

## 九、总体结论

- **I-1 ✅ 关闭**、**I-2 ✅ 关闭**;**新引入 0 Critical / 0 Important**。
- **不需要进 fix 轮 2。** m-1 / m-2 是文档与注释层的编号/命名对齐(两行注释 + 一处方案措辞),
  建议协调方在**归档时顺手改掉**(以方案/卡片的函数名为准),或直接入账本;其余 Minor 一律入账本。
- 落地前仍需协调方处理的两件**非本卡**事项(承接评审 §六):
  ① **上线前查一遍存量** `refresh_token` 为 NULL 的账号(顾虑 4);
  ② **P4-1 接线时按新语义**消费 `RefreshOne`(顾虑 3),并让 **Task 2 的桥包**也校验新 `refresh_token` 非空(双保险,池侧那道已挡但桥包侧仍值得加)。
