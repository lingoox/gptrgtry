# P3-6 Task 1 报告：存储层的 `SetQuota` 改成 `*int`

- **卡**：`docs/orchestration/tasks/P3-6.md`（额度巡检）
- **Task**：Task 1（存储层地基）—— 让存储层能表达「额度未知」
- **实现提交**：`0b4d2ce417208aae1608788e6413569dcedfd93f`
- **后续修复**：修复轮 1 `e867cfae7e3cc543005cab645e6341c518a94600`（Important 1 的契约注释 + 报告订正）；修复轮 2（**仅本报告的文字**，SHA 见 `git log -1 -- <本文件>`）。⚠️ **交接请三个都取** —— 只取 `0b4d2ce` 会漏掉 Important 1 的修复，见 §八 第 2 项。
- **状态**：`DONE`
- **范围声明**：**只做 Task 1**。`internal/pool/quota.go`、`internal/pool/imgquota/`、`internal/pool` 里的其它文件一概没碰（那是 Task 2）。

---

## 一、改了哪些文件、每一处改动的**为什么**

只动了三个文件，与方案 §二「改动面就这三处」完全一致。

### 1. `internal/pool/store.go`（接口签名 + 契约注释）

```go
	// SetQuota 记一次额度查询结果。
	//
	// ⚠️ **remaining 是指针**:nil = 未知(还没查过,或上游没报限额),
	// 0 = 额度用完了 —— **两者必须能分开**。
	// 把它写成普通 int 的话,「未知」只能落成 0,
	// 于是「没查到额度」的号会被当成「额度用完」而白下架。
	SetQuota(ctx context.Context, id int64, remaining *int, resetAt time.Time) error
```

**为什么**：这是方案 L3 的核心。改动前签名只收 `int`，**表达不了「未知」** —— 巡检遇到「上游没报限额」的账号（`imgapi.Quota.HasLimit == false`）时只能写 `0`，而 `0` 的语义是「额度用完了」⇒ 那个号会被误判下架。领域模型 `pool.Account.ImageRemaining` 本来就是 `*int`（`store.go:114-117` 的注释原文：「0 = 用完了(要下架)，未知 = 还没查过(不能当成 0 处理)」），**存储层却写不进去** —— 这是个实打实的接口缺口。

契约注释写进接口里，是因为**换 Postgres 实现时（分布式阶段）会照着这份注释写第二遍**；把「nil 与 0 必须能分开」这条语义钉在契约上，第二遍就不会写错。

### 2. `internal/pool/sqlite/sqlite.go`（`SetQuota` 的实现）

```go
func (s *Store) SetQuota(ctx context.Context, id int64, remaining *int, resetAt time.Time) error {
	now := s.nowSec()
	res, err := s.q.ExecContext(ctx, `
UPDATE accounts SET image_remaining = ?, image_reset_at = ?, quota_checked_at = ?, updated_at = ?
WHERE id = ?`,
		nullInt(remaining), toDBTime(resetAt), toDBTime(now), toDBTime(now), id,
	)
	if err != nil {
		return fmt.Errorf("写额度 id=%d: %w", id, err)
	}
	return checkAffected(res, id)
}
```

**为什么**：
- `remaining` 传参从 `remaining` 改成 **`nullInt(remaining)`** —— `nullInt(v *int) any` 是**该包里现成的辅助函数**（`sqlite.go:822-827`，本来给 `InsertAccount`/`UpdateAccount` 的 `a.ImageRemaining` 用的）。**没有另写一个**，方案 §二 明确警告过不要重复造。
- `nullInt` 的语义正好对上：`nil → SQL NULL`、`非 nil → *v`。SQLite 里 `NULL` 与 `0` 是两个不同的值 ⇒ 「未知」与「用完了」在**库里**就分开了。
- 其余逻辑（`image_reset_at` / `quota_checked_at` / `updated_at` 三个时间戳、`checkAffected` 翻译 `ErrNotFound`）**一行没动** —— 它们与 `remaining` 的类型无关。

⚠️ **为什么显式用 `nullInt` 而不是把 `remaining` 直接传给驱动**：`database/sql` 的默认参数转换器**本来就会解引用指针**（nil 指针也照样落成 SQL NULL）⇒ 直接传 `remaining` 与传 `nullInt(remaining)` 在行为上等价。
**显式写 `nullInt` 是为了意图明确**：这一列的语义是「nil = 未知 ⇒ NULL」,写成 `nullInt(...)` 之后，读代码的人一眼能看出「这里刻意要 NULL」,而不是「碰巧传了个指针」。
（⚠️ 修复轮 1 更正：本段原先写成「`*int` 传进驱动不会自动变成 SQL NULL、必须显式翻译」——**那是错的**。评审者的探针 F 实测确认 `database/sql` 的默认转换器会解引用指针、nil 指针即 NULL。**代码用 `nullInt` 仍然正确，错的是理由**。）

### 3. `internal/pool/sqlite/sqlite_test.go`（改现有 `TestSetQuota` + 补 T1.1~T1.5）

- 现有 `TestSetQuota` 的调用点 `st.SetQuota(ctx, id, 42, resetAt)` ⇒ `st.SetQuota(ctx, id, &fortyTwo, resetAt)`（并在测试里 `fortyTwo := 42`），**断言本身一个字没改** —— 它验的是「42 能原样往返」，语义与新签名无关。
- 新增 5 条测试 T1.1~T1.5（详见第二节）。
- 新增一个测试辅助函数 `remainingValue(v *int) any` —— **为什么需要它**：直接用 `%v` 打 `*int` 只会打出一串地址（`0xc00000abf8`），失败信息里**看不出「未知被写成了 0」还是「写成了 5」**，红因就白红了。变异自证 M1/M2 的第一轮就是因为这个，红因读不出来（见 §三「第一轮红因不可读 ⇒ 补了 `remainingValue` 后重跑」）。

---

## 二、每条测试的**测试名 + 断言的是什么**

| # | 测试名 | 断言的是什么 | 位置 |
|---|---|---|---|
| 原有 | `TestSetQuota` | `SetQuota(id, &42, resetAt)` 之后：`*ImageRemaining == 42`、`ImageResetAt == resetAt`、`QuotaCheckedAt == baseTime`（库的时钟）—— 往返不变 | `sqlite_test.go:1123` |
| **T1.1** | `TestSetQuota_NilRemainingStoresNull` | `SetQuota(id, nil, resetAt)` ⇒ 读回来 **`ImageRemaining == nil`**（库里是 SQL NULL，不是 0） | `sqlite_test.go:1147` |
| **T1.2** | `TestSetQuota_ZeroRemainingStoresZero` | `SetQuota(id, &zero, resetAt)` ⇒ **`ImageRemaining != nil` 且 `*ImageRemaining == 0`** —— 与 T1.1 合起来证明 **0 与 nil 能分开** | `sqlite_test.go:1167` |
| **T1.3** | `TestSetQuota_WritesResetAtAndCheckedAt` | `ImageResetAt` **等于**传入的 `resetAt`（秒精度相等）；`QuotaCheckedAt` **非零** | `sqlite_test.go:1186` |
| **T1.4** | `TestSetQuota_UnknownAccount` | 对不存在的 id（9999）调 `SetQuota` ⇒ **报错**，且 `errors.Is(err, pool.ErrNotFound)` 成立（不是静默成功） | `sqlite_test.go:1202` |
| **T1.5** | `TestSetQuota_OverwritesPreviousValue` | 先写 `5`，再写 `nil` ⇒ 读回来 **`ImageRemaining == nil`**（不是残留的 5）—— 证明重写会真的抹掉旧值 | `sqlite_test.go:1217` |

补充说明：
- 全部用 `newStore(t)`（时钟固定在 `baseTime`），**没有 `time.Sleep`**（方案硬约束 40）。
- 全部离线：只碰本地 SQLite 临时文件（`t.TempDir()`），**不访问任何真实域名**。
- 凭据一律用占位值（`test@example.com` / `test-access-token`，沿用该文件既有的 `insertFresh` 夹具）。
- 错误路径断言用 `pool.ErrNotFound` 的 `errors.Is` 语义，而不是比字符串 —— 因为 `checkAffected` 包装成了 `fmt.Errorf("%w: id=%d", pool.ErrNotFound, id)`，文本比对会把「id 变了」也当成失败。

**为什么 T1.4 是必要的**：若 `SetQuota` 对不存在的账号**静默成功**（比如 UPDATE 影响 0 行却不报错），巡检器（Task 2）就会把「账号已被删」误当成「额度查到了」⇒ 计数漂移。T1.4 把这条钉死。

---

## 三、变异自证（方案 §六 的 **M1、M2** 两条）

### 还原机制（按 §六 的「还原命令的坑」）

**没有用 `git checkout --`** —— 本 Task 的 `sqlite.go` 与 `sqlite_test.go` **本次都改过**，`git checkout --` 会把签名改动与新写的 T1.1~T1.5 **一起退掉** ⇒ 包编译不过。

实际做法（方案 §六 的「正确做法」）：

```bash
mkdir -p /tmp/p36mut
cp internal/pool/sqlite/sqlite.go     /tmp/p36mut/sqlite.go.pristine
cp internal/pool/sqlite/sqlite_test.go /tmp/p36mut/sqlite_test.go.pristine
# ...改坏 → 跑测试 → 还原:
cp /tmp/p36mut/sqlite.go.pristine internal/pool/sqlite/sqlite.go
md5sum internal/pool/sqlite/sqlite.go /tmp/p36mut/sqlite.go.pristine
```

临时目录 `/tmp/p36mut` **用完即删**（`rm -rf /tmp/p36mut`），未进仓库。

---

### M1：`SetQuota` 里把 `nullInt(remaining)` 换成写 `0`

**怎么改的**（`sqlite.go:761`，SQL 参数那一行）：

```diff
 761c761
 < 		nullInt(remaining), toDBTime(resetAt), toDBTime(now), toDBTime(now), id,
 ---
 > 		0, toDBTime(resetAt), toDBTime(now), toDBTime(now), id,
```

**跑的命令**：`go test ./internal/pool/sqlite/ -run 'TestSetQuota' -v -count=1`

**结果（红）**：

```
=== RUN   TestSetQuota
    sqlite_test.go:1137: image_remaining = 0,想要 42
--- FAIL: TestSetQuota (0.02s)
=== RUN   TestSetQuota_NilRemainingStoresNull
    sqlite_test.go:1163: image_remaining = 0,想要 nil(未知)
--- FAIL: TestSetQuota_NilRemainingStoresNull (0.04s)
=== RUN   TestSetQuota_ZeroRemainingStoresZero
--- PASS: TestSetQuota_ZeroRemainingStoresZero (0.03s)
=== RUN   TestSetQuota_WritesResetAtAndCheckedAt
--- PASS: TestSetQuota_WritesResetAtAndCheckedAt (0.02s)
=== RUN   TestSetQuota_UnknownAccount
--- PASS: TestSetQuota_UnknownAccount (0.02s)
=== RUN   TestSetQuota_OverwritesPreviousValue
    sqlite_test.go:1247: image_remaining = 0,想要 nil(不是残留的 5)
--- FAIL: TestSetQuota_OverwritesPreviousValue (0.02s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.402s
```

**红因与方案对得上吗**：✅ 对得上。方案 §六 说 M1 应让 **T1.1** 变红，红因是「未知被写成了 0」—— 实际 T1.1 红了，报错信息正是 `image_remaining = 0,想要 nil(未知)`，**红因与被测的约束逐字对应**。
额外红的两条（T1.5 与原有的 `TestSetQuota`）是**同一约束的另一面**，属预期内的连带红：
- `TestSetQuota`（写 42）红 ⇒ 证明 M1 把「所有值」都变成了 0，不只是 nil；
- T1.5（写 5 再写 nil）红 ⇒ 证明「写 nil 必须抹掉旧值」这条也真的被测到了。

⚠️ **T1.2 在 M1 下是绿的**（它写 0，变异也写 0）—— 这是**恒等**的那一半，符合预期：M1 变的是「nil → 0」，与 T1.2 的「0 → 0」无关。M1 的靶子本来就是 T1.1。

**怎么确认还原到位**：

```
=== md5 after restore ===
225ebe73bce7dc02bd7724a81382d535 *internal/pool/sqlite/sqlite.go
225ebe73bce7dc02bd7724a81382d535 */tmp/p36mut/sqlite.go.pristine
a0cde07ea855fc99b94b03592ad810bd *internal/pool/sqlite/sqlite_test.go
a0cde07ea855fc99b94b03592ad810bd */tmp/p36mut/sqlite_test.go.pristine
=== diff (empty = restored) ===
[sqlite.go restored OK]
=== tests green again ===
ok  	gptrgtry/internal/pool/sqlite	1.547s
```

md5 **完全一致** + `diff` 为空 + 测试重新变绿 ⇒ 还原到位。

---

### M2：`SetQuota` 忽略 `remaining`，永远写 5

**怎么改的**（`sqlite.go:761`，同一行）：

```diff
 761c761
 < 		nullInt(remaining), toDBTime(resetAt), toDBTime(now), toDBTime(now), id,
 ---
 > 		5, toDBTime(resetAt), toDBTime(now), toDBTime(now), id,
```

**跑的命令**：`go test ./internal/pool/sqlite/ -run 'TestSetQuota' -v -count=1`

**结果（红）**：

```
=== RUN   TestSetQuota
    sqlite_test.go:1137: image_remaining = 5,想要 42
--- FAIL: TestSetQuota (0.02s)
=== RUN   TestSetQuota_NilRemainingStoresNull
    sqlite_test.go:1163: image_remaining = 5,想要 nil(未知)
--- FAIL: TestSetQuota_NilRemainingStoresNull (0.04s)
=== RUN   TestSetQuota_ZeroRemainingStoresZero
    sqlite_test.go:1186: image_remaining = 5,想要 0
--- FAIL: TestSetQuota_ZeroRemainingStoresZero (0.06s)
=== RUN   TestSetQuota_WritesResetAtAndCheckedAt
--- PASS: TestSetQuota_WritesResetAtAndCheckedAt (0.06s)
=== RUN   TestSetQuota_UnknownAccount
--- PASS: TestSetQuota_UnknownAccount (0.05s)
=== RUN   TestSetQuota_OverwritesPreviousValue
    sqlite_test.go:1247: image_remaining = 5,想要 nil(不是残留的 5)
--- FAIL: TestSetQuota_OverwritesPreviousValue (0.06s)
FAIL
FAIL	gptrgtry/internal/pool/sqlite	1.450s
```

**红因与方案对得上吗**：✅ 对得上。方案 §六 说 M2 应让 **T1.2 / T1.5** 变红，红因是「值对不上；重写也没生效」——
- T1.2 红：`image_remaining = 5,想要 0` ⇒ 值对不上 ✅
- T1.5 红：`image_remaining = 5,想要 nil(不是残留的 5)` ⇒ 重写没生效（写 nil 之后库里还是 5）✅
额外的 T1.1 与原有 `TestSetQuota` 也红了（同属「值对不上」这一条约束）。

**怎么确认还原到位**：

```
=== md5 after restore ===
225ebe73bce7dc02bd7724a81382d535 *internal/pool/sqlite/sqlite.go
225ebe73bce7dc02bd7724a81382d535 */tmp/p36mut/sqlite.go.pristine
=== diff (empty = restored) ===
[sqlite.go restored OK]
```

还原后重跑 `go test ./internal/pool/sqlite/ -count=1 -v` ⇒ **60 条全 PASS，`ok gptrgtry/internal/pool/sqlite 4.991s`**（含 6 条 SetQuota 相关）。

---

### M1/M2 的一处过程记录（**不是方案偏差，是自证过程**）

M1 **第一轮**跑出来的红因是 `image_remaining = 0xc00000abf8,想要 nil(未知)` —— 打的是**指针地址**，从红因里看不出「写成了几」。
⇒ 我补了测试辅助函数 `remainingValue(v *int) any`（`nil → "nil"`，否则 `*v`），把三处失败信息改成打**值**，然后**把 M1 重跑了一遍**，上面贴的 M1 输出就是补完之后的那一轮。
**这个改动只动了测试的错误信息，没动任何断言的判定条件**，所以不影响「测试是否真的在测这条约束」的结论。

---

## 四、验收命令与结果

```
$ go build ./...                    → BUILD OK
$ go vet ./...                      → VET OK
$ go test ./... -count=1            → 全绿（20 个包，18 个 ok + 2 个 no test files，0 FAIL）

ok  	gptrgtry/cmd/regtest	0.494s
ok  	gptrgtry/internal/auth	0.214s
ok  	gptrgtry/internal/browserfp	0.547s
ok  	gptrgtry/internal/fingerprint	0.608s
ok  	gptrgtry/internal/httpclient	0.745s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.440s
ok  	gptrgtry/internal/mailbox	1.719s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.534s
ok  	gptrgtry/internal/pool	1.781s
ok  	gptrgtry/internal/pool/sqlite	2.682s
ok  	gptrgtry/internal/prooftoken	0.770s
ok  	gptrgtry/internal/proxy	0.209s
ok  	gptrgtry/internal/register	0.277s
ok  	gptrgtry/internal/sentinel	0.273s
ok  	gptrgtry/internal/so	0.513s
ok  	gptrgtry/internal/totp	0.475s
ok  	gptrgtry/internal/turnstile	0.738s
ok  	gptrgtry/internal/util	0.630s
```

**格式检查（看索引，不是工作区）**：

```
$ for f in internal/pool/store.go internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go; do git show :$f | gofmt -d; done
--- internal/pool/store.go ---
--- internal/pool/sqlite/sqlite.go ---
--- internal/pool/sqlite/sqlite_test.go ---
[gofmt check done]        ← 三个文件都为空 = 干净
```

**没有对全仓库跑 `gofmt -w`**（工作区是 CRLF / 索引是 LF，会污染几十个无关文件）。

**提交**：

```
$ git add internal/pool/store.go internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go
$ git commit -m "feat(pool): SetQuota 的 remaining 改成 *int —— 0(用完)与 nil(未知)必须能分开
...
Co-Authored-By: Claude Code <noreply@anthropic.com>" -- internal/pool/store.go internal/pool/sqlite/sqlite.go internal/pool/sqlite/sqlite_test.go
[worktree-feature+p2-imgapi-fingerprint-templates 0b4d2ce] feat(pool): SetQuota 的 remaining 改成 *int —— 0(用完)与 nil(未知)必须能分开
 3 files changed, 127 insertions(+), 5 deletions(-)
```

**显式路径提交，没有 `git add -A`**。

---

## 五、与方案**不一致**的地方

**没有实质偏差。** 逐条核对：

| 方案要求 | 实际 | 结论 |
|---|---|---|
| §二 接口签名 `remaining *int` | 一字不差 | ✅ |
| §二 实现用 `nullInt(remaining)` | 一字不差，**没有另写辅助函数** | ✅ |
| §二 现有 `TestSetQuota` 改 `&fortyTwo` | 改了，断言未动 | ✅ |
| §五 T1.1~T1.5 五条测试 | 五条都在，名字与方案完全一致 | ✅ |
| §六 M1、M2 两条变异自证 | 都跑了、都红了、红因对得上、还原有 md5 证据 | ✅ |
| Step 5 验收命令 | 全绿 | ✅ |
| Step 6 提交（显式路径 + Co-Authored-By） | 一致 | ✅ |
| 「不碰 Task 2 的文件」 | `internal/pool/quota.go` / `internal/pool/imgquota/` 未创建、未改 | ✅ |
| 「不改卡片状态」 | `docs/orchestration/tasks/P3-6.md` **未改** | ✅ |

**两处「多出来的」改动**（都是测试侧的辅助，不影响行为，列出来由协调方裁定）：

1. **`remainingValue(v *int) any` 测试辅助函数**（`sqlite_test.go:1110-1120`）。
   **为什么加**：变异 M1 的第一轮红因打的是指针地址，读不出「写成了几」—— 违背「红因要能对得上被测约束」的要求。
   **影响范围**：只改失败信息的**呈现**，不改任何断言的**判定条件**。
   **是否属于「偷偷改方案」**：不是 —— 方案 §五 对测试**内容**有约束（测名 + 断言），对失败信息的**可读性**没有约束，且 §六 明确要求「红因应该是……」，红因不可读会直接妨碍自证。

2. **失败的额外两条**（`TestSetQuota`、`TestSetQuota_OverwritesPreviousValue`）在 M1/M2 下**连带变红**。
   **是否属于问题**：不是 —— 方案只规定了「期望变红的测试」，没规定「**只有**这几条会红」。连带红恰好说明这些测试真的在测这条约束。

**给协调方的一条建议（不自行拍板）**：方案 §六 说 M1 的靶子是 T1.1，但**T1.2 在 M1 下是绿的**（写 0、变异也写 0 ⇒ 恒等）。这是方案设计上的正常现象（0 与 nil 各打一半），不是缺陷。若协调方希望 M1 连 T1.2 一起红，需要另加一条「写 0 时被写成 nil」的反向变异 —— 但那不在本卡 M1/M2 的范围内，**我没有自行添加**。

---

## 六、我**没有**验证但认为有风险的地方

1. **Postgres 实现（本卡范围外，但签名变了）**。
   `pool.Store` 是为「换 Postgres」而设的契约，**本仓现在只有 SQLite 一份实现**。我改了契约签名 ⇒ **将来写 Postgres 实现时，`remaining *int` 必须翻译成 `NULL` 而不是 `0`**（Postgres 的 `NULL` 语义与 SQLite 一致，照 `nullInt` 的语义翻译即可）。
   ⚠️ 我**无法**在本次验证这一点（没有 Postgres 实现，也没装 Postgres）。**风险**：下游若照着旧签名 `int` 写，会把「未知」变成 0。
   **建议**：P3-6 Task 2 或后续 Postgres 卡开工时，把「`*int` ⇒ `NULL` 的翻译」写进实现契约（现在的 `store.go` 注释里已经写了「nil = 未知」，但**没写「必须落成 NULL」**）。**要不要现在就把这句加进 `store.go` 的契约注释，请协调方裁定** —— 我没自行加，因为它超出方案给的注释原文。
   ✅ **已在「修复轮 1」解决**：协调方拍板要补，`store.go` 的契约注释现已写上「实现必须把 nil 落成 SQL NULL（不是 0）」。**本条剩下的只有「Postgres 实现本身没写、没验」这一半**（见 §八 顾虑 4 与账本 M202）。

2. **`nullInt` 在 `InsertAccount` / `UpdateAccount` 路径上的既有行为**。
   `UpdateAccount` 也用 `nullInt(a.ImageRemaining)`，而 `UpdateAccount` 的注释明确说「不改 forbidden_count / used_count」但**确实改 image_remaining**。
   ⚠️ 这意味着：**Task 2 的巡检器如果先 `SetQuota` 再被别的路径 `UpdateAccount`（带着过期的 `ImageRemaining`）覆盖，额度会被抹掉**。
   这**不是本 Task 引入的问题**（`UpdateAccount` 本来就写 `image_remaining`），但**它是本卡这条线上的真实隐患**：巡检器与资料更新并发时，后者可能把前者刚写的额度盖回旧值。
   我**没有**验证（没有并发测试、也没写并发测试 —— 那超出 Task 1 的范围）。**建议协调方在 Task 2 或 P3-10 派单时明确这条**：要么 `UpdateAccount` 不再写 `image_remaining`，要么巡检器落库后由 `UpdateAccount` 的调用方带上最新的 `ImageRemaining`。
   **我没有自行改 `UpdateAccount` 的行为**（超出本 Task 范围，且会牵动既有测试 `TestUpdateAccount_KeepsStatus` 等）。

3. **CRLF/LF 的工作区/索引差异**。
   我只用 `git show :<file> | gofmt -d` 验了**索引**里三个文件的格式（都干净），**没有**对工作区跑 `gofmt -l`（那会把几十个 CRLF 文件全列出来，属噪音）。提交后工作区与索引的换行符差异由 git 的 `core.autocrlf=true` 处理，与本次改动无关。

4. **并发场景**（多个 `SetQuota` 同时打同一个账号）。
   `SetQuota` 是单条 UPDATE，没有显式事务，但 SQLite 连接池上限为 1（`sqlite.go:93`）⇒ 语句本身是串行的。**没有**并发测试（方案没要求）。风险低，但没验证。

5. **Task 2 的巡检器依赖本卡的签名**。
   `pool.QuotaInfo.Remaining` 是 `*int`（方案 L4），巡检器会把它**原样**传给 `SetQuota` —— 契约已对齐 ✅。但**巡检器那一侧我一行都没写、也没测**（本卡不归我管）。

---

## 七、硬性约束自查

| 约束 | 自查结果 |
|---|---|
| 真实凭据只走 env / CLI | ✅ 代码、测试、提交信息里没有真实邮箱/密码/token/代理口令；测试用 `test@example.com`、`test-access-token` 等占位值 |
| 测试全部离线 | ✅ 只碰本地 SQLite 临时文件（`t.TempDir()`），**不访问 `chatgpt.com` 或任何真实域名**；本 Task 没有 HTTP |
| 错误信息里不回显凭据 | ✅ `SetQuota` 的错误文本只有 `id=%d`（id 不是凭据）；测试断言里不含邮箱 |
| 不实现手机短信验证码 | ✅ 没碰 |
| 不碰真实账号 / 不批量注册 | ✅ 没碰 |
| 注释与文档用中文、标识符用英文、注释说「为什么」 | ✅ 本次新增的注释都在解释「为什么」 |
| `internal/pool` 不 import `internal/imgapi` | ✅ 本次没新增任何 import（`store.go` 没变 import；`sqlite.go` 的 import 未变） |
| 临时辅助工具用完即删、不提交 | ✅ `/tmp/p36mut` 已 `rm -rf`；仓库里没留任何临时文件 |
| 不改卡片状态 | ✅ `docs/orchestration/tasks/P3-6.md` 未改 |
| 不碰 git 历史里的凭据残留 | ✅ 没改写历史、没 push |
| 提交用显式路径、绝不 `git add -A` | ✅ 显式三路径 `git add` + `git commit -- <三路径>` |
| 提交信息末尾带 Co-Authored-By | ✅ |

**工作区状态**：提交后 `git status --short` 只剩 `M docs/orchestration/logs/2026-12-02.md` —— **那是本次开工前就存在的改动**（会话开始的 git status 快照里已有），**不是本次产生的**，我没有提交它、也没有回退它（回退会毁掉协调方正在写的东西）。

---

## 八、回给协调方的四样

1. **状态**：`DONE`
2. **commit SHA**：
   - **代码提交**：`0b4d2ce417208aae1608788e6413569dcedfd93f` —— `feat(pool): SetQuota 的 remaining 改成 *int`（含 `store.go` / `sqlite.go` / `sqlite_test.go` 三个文件）。
   - **修复轮 1 提交**：`e867cfae7e3cc543005cab645e6341c518a94600` —— `docs(pool): SetQuota 契约补「nil 必须落成 SQL NULL」，订正实现注释措辞与报告的错误理由`。
     ⚠️ **只取 `0b4d2ce` 会漏掉 Important 1 的修复**（契约注释里「实现必须把 nil 落成 SQL NULL」那句在 `e867cfa` 里）⇒ 交接请取**两个提交都要**。
   （代码提交；本报告文件另起一个 `docs(...)` 提交，因为方案的 Task 1 Step 6 只让提交那三个代码文件）
3. **测试摘要**：`go build ./... && go vet ./... && go test ./... -count=1` **全绿**（20 个包 / 18 个 ok + 2 个 no test files / 0 FAIL）；`internal/pool/sqlite` 包 **60 条测试全 PASS**，其中 SetQuota 相关 **6 条**（原有 1 条 + 新增 T1.1~T1.5）；变异 **M1、M2 均按预期变红**（M1 ⇒ T1.1 红 + 连带 T1.5/原 TestSetQuota 红；M2 ⇒ T1.2、T1.5 红 + 连带 T1.1/原 TestSetQuota 红），还原后 md5 校验一致、测试重新变绿；`git show :<file> | gofmt -d` 三个文件全为空。
4. **顾虑**：
   - `UpdateAccount` 也会写 `image_remaining`（**既有问题，非本卡引入**）⇒ 巡检器落库后若被资料更新覆盖，额度可能被盖回旧值。**建议在 Task 2 / P3-10 派单时定这条**（§六.2）。
     ✅ **已在「修复轮 1」澄清**：协调方查实**全仓目前没有 `UpdateAccount` 的生产调用方**（只有接口声明 + SQLite 实现 `internal/pool/sqlite/sqlite.go:355`，**无生产调用方**）⇒ 暂时不是活的问题 ⇒ 本轮不动该行为，交 P3-10 / 下游卡定口径。
   - `store.go` 的契约注释写了「nil = 未知」，但**没写「必须落成 NULL」** ⇒ 未来的 Postgres 实现有把 `nil` 写成 0 的风险。**要不要把这句补进契约注释，请协调方裁定**（§六.1）。
     ✅ **已在「修复轮 1」解决**：协调方拍板要补，`store.go` 的契约注释已加上「实现必须把 nil 落成 SQL NULL(不是 0)」。本条**不再是待决项**。
   - M1 的靶子 T1.2 在 M1 变异下是绿的（写 0 的那一半是恒等的）—— 属方案设计的正常现象，我**没有**自行追加反向变异。
   - 本 Task **只有 SQLite 一份实现**，Postgres 路径上的 `*int → NULL` 翻译**未经验证**。

---

# 修复轮 1

**评审结论**：需求符合度 ✅ / 任务质量 ✅ / Critical 0 条 / Important 1 条 / Minor 4 条。
**本轮性质**：**只改注释与报告，不改任何行为、不动任何测试**。

## 本轮改了什么（4 处）与每一处的**为什么**

### 1. Important 1 —— `internal/pool/store.go`：`SetQuota` 的契约注释补「nil 必须落成 SQL NULL」

**改前**：

```go
	// SetQuota 记一次额度查询结果。
	//
	// ⚠️ **remaining 是指针**:nil = 未知(还没查过,或上游没报限额),
	// 0 = 额度用完了 —— **两者必须能分开**。
	// 把它写成普通 int 的话,「未知」只能落成 0,
	// 于是「没查到额度」的号会被当成「额度用完」而白下架。
```

**改后**（新增最后一段）：

```go
	//
	// ⚠️ **实现必须把 nil 落成 SQL NULL(不是 0)** ——
	// 将来上 Postgres 时,把 nil 翻译成 0 就等于把「额度未知」写成「额度用完」,
	// 账号会被白下架,而调用方从返回值上根本看不出来。
```

**为什么**：这是我上一轮上报的**顾虑 2**，**协调方已拍板要补**（方案 §一 L3 就是这么定的，§二给的注释原文只是漏了这半句）。
**为什么要写进「契约」而不是只写进 SQLite 实现**：`pool.Store` 是为「将来换 Postgres」而设的抽象，**Postgres 实现是照着这份契约注释写的**，不是照着 SQLite 的实现写的。
契约里只说「nil = 未知」而不说「**必须落成 NULL**」，第二种实现很容易顺手写成 `0` —— 因为在 Go 里 `*int` 的零值读出来就是 0，写 `image_remaining = ?` 时传一个解引用后的 int 是最自然的写法。
而一旦把 nil 写成 0，**调用方从返回值上完全看不出来**（`SetQuota` 返回 nil error，「未知」被静默降级成「用完」）⇒ 好号被白下架。这就是为什么这句必须写死。

### 2. Minor 3 —— `internal/pool/sqlite/sqlite.go`：`SetQuota` 的实现注释改成能区分「传 nil」与「传非 nil 的 0」

**改前**（措辞是 `int` 时代的老话，签名变成 `*int` 之后已经过时）：

```go
// ⚠️ remaining 传 0 是「额度用完了」,**不是**「未知」——
//
//	未知走 nil,SQL 里是 NULL,两者必须能分开。
```

**改后**：

```go
// ⚠️ remaining 是 *int,两个值必须能分开:
//
//	传 nil        = 「额度未知」(还没查过,或上游没报限额)⇒ 落成 SQL NULL;
//	传非 nil 的 0 = 「额度用完了」                      ⇒ 落成 0。
//
//	把 nil 落成 0 就等于把好号当成用完的号下架了。
```

**为什么**：老措辞只说了「传 0 = 用完了」，**没说出「那传什么才是未知」**—— 而签名变成 `*int` 之后，「传什么」正是调用方最需要看一眼的东西。
新措辞把**两个分支都写出来**（nil ⇒ NULL / 非 nil 的 0 ⇒ 0），读者不用回头翻接口契约就能对上。
（实现代码**一行没动**。）

### 3. Minor 1 —— 报告 §一.2：更正「`*int` 传进驱动不会自动变成 SQL NULL」这段**错误的理由**

**改前**：

> ⚠️ **一个容易踩的坑（顺带说明为什么用 `nullInt` 而不是 `remaining` 直接传）**：`database/sql` 传 `*int` 指针进驱动时**不会**自动变成 SQL NULL —— 驱动拿到的是指针本身的行为取决于驱动。所以必须显式用 `nullInt` 把 `nil` 翻译成 `nil`（SQL NULL）。这条是 T1.1 的断言直接盯着的。

**改后**：

> ⚠️ **为什么显式用 `nullInt` 而不是把 `remaining` 直接传给驱动**：`database/sql` 的默认参数转换器**本来就会解引用指针**（nil 指针也照样落成 SQL NULL）⇒ 直接传 `remaining` 与传 `nullInt(remaining)` 在行为上等价。
> **显式写 `nullInt` 是为了意图明确**：这一列的语义是「nil = 未知 ⇒ NULL」,写成 `nullInt(...)` 之后，读代码的人一眼能看出「这里刻意要 NULL」,而不是「碰巧传了个指针」。

**为什么**：**我原来的理由是错的**。评审者的探针 F 实测确认：`database/sql` 的默认转换器会解引用指针，**nil 指针一样落成 SQL NULL** ⇒ 直接传 `*int` 与传 `nullInt(*int)` 行为等价。
**代码用 `nullInt` 依然正确**（它是包内现成的辅助函数，语义显式，且方案 §二 就是这么写的）—— **错的只是我给出的理由**。
把错误的理由留在报告里，会让后来的实施者以为「不用 `nullInt` 就会写出错误的 NULL」⇒ 可能引发一次不必要的「防御性改造」。所以更正。

### 4. Minor 2 —— 报告里的测试条数不一致（§三 说 62 / §八 说 60）⇒ 统一成 **60**

**为什么**：§三 那句「62 条全 PASS」是我按 `go test -v` 输出的**可见行数**数的，漏算了被 `tail` 截掉的部分；实际 `grep -c '^--- PASS'` 的结果是 **60**。§八 当时是用 `grep -c` 数的（60）—— 两处口径不同。
报告里的条数是**给人核对的证据**，两个数字不一致就等于没有证据。已把 §三 改成 60，与 §八 一致。

## 本轮**没有**改的（按协调方的口径）

- **顾虑 1（`UpdateAccount` 也会写 `image_remaining`）**：协调方已查实 **全仓目前没有 `UpdateAccount` 的生产调用方**（只有接口声明 + SQLite 实现 `internal/pool/sqlite/sqlite.go:355`，**无生产调用方**）⇒ **暂时不是活的问题** ⇒ **本轮不动 `UpdateAccount` 的行为**，交 P3-10 / 下游卡定口径。
  ✅ **账本已登记** —— 协调方已在 `630c26d`（`docs(ledger): P3-6 Task 1 登记 M201~M207`）登记 **M201~M207**（其中 M204 状态已写 `fixed（修复轮 1 执行）`）⇒ 本条**不再是待办**。
- **Minor 4（`remainingValue` 风格不统一）**：按协调方口径 **不进本轮** ⇒ 留给最终整枝评审 triage。
- **卡片状态**（`docs/orchestration/tasks/P3-6.md`）：**未改**。

## 验收

```
$ go build ./...                    → OK
$ go vet ./...                      → OK
$ go test ./... -count=1            → 全绿（20 个包 / 18 ok + 2 no test files / 0 FAIL）

$ git show HEAD:internal/pool/store.go            | gofmt -d   → 空
$ git show HEAD:internal/pool/sqlite/sqlite.go     | gofmt -d   → 空
$ git show HEAD:docs/.../P3-6-task1-report.md      → （md，不适用）
```

**提交**：显式路径 `git add internal/pool/store.go internal/pool/sqlite/sqlite.go docs/orchestration/reports/P3-6-task1-report.md` + `git commit -- <同三路径>`，**没有 `git add -A`**。

---

# 修复轮 2

**定向复审结论**：Important 1 / Minor 1 / Minor 2 / Minor 3 **全部 ADDRESSED**，无 Critical、无 Important，**零行为改动**，注释与代码逐字相符。
**本轮性质**：**只改本报告的文字**，**不动任何 `.go` 文件**、不动行为、不动测试。

## 本轮改了什么（3 处 + 2 处顺带订正）与每一处的**为什么**

本轮授权的 3 处，问题都是**同一类**：**这份报告已入库当归档证据，而里面的文字已经不反映仓库的现状** ⇒ 下一个照着它交接的人会被误导。

### 1. §八 第 2 项的 `commit SHA` 只有 `0b4d2ce` ⇒ 补上修复轮 1 的提交

**改前**：

```
2. **commit SHA**：`0b4d2ce417208aae1608788e6413569dcedfd93f`
```

**改后**：

```
2. **commit SHA**：
   - **代码提交**：`0b4d2ce417208aae1608788e6413569dcedfd93f` —— feat(pool): SetQuota 的 remaining 改成 *int（含 store.go / sqlite.go / sqlite_test.go 三个文件）。
   - **修复轮 1 提交**：`e867cfae7e3cc543005cab645e6341c518a94600` —— docs(pool): SetQuota 契约补「nil 必须落成 SQL NULL」，订正实现注释措辞与报告的错误理由。
     ⚠️ **只取 0b4d2ce 会漏掉 Important 1 的修复**（契约注释里「实现必须把 nil 落成 SQL NULL」那句在 e867cfa 里）⇒ 交接请取两个提交都要。
```

**为什么**：§八 是**给人交接用的摘要**。只写 `0b4d2ce` 的话，接手的人 checkout 到那一个提交，就会**拿不到 Important 1 的修复** —— 契约注释里「实现必须把 nil 落成 SQL NULL（不是 0）」那句话是在 `e867cfa` 里加的。
**这个坑很隐蔽**：代码能编译、测试全绿，看着一切正常，缺的是那句给**未来的 Postgres 实现**看的契约 ⇒ 缺陷会一路潜伏到分布式阶段才爆。所以必须把两个 SHA 都写出来，并明说「只取一个会漏」。

### 2. 「修复轮 1」小节末尾「账本登记本轮没做……请协调方补登记」⇒ 已过时，改成「✅ 已登记」

**改前**：

> ⚠️ **账本登记本轮没做** —— 本轮授权改动的路径只有 `internal/pool/store.go`、`internal/pool/sqlite/sqlite.go`、本报告三个，`docs/orchestration/deferred-minors.md` **不在授权范围内**，故未擅自写入。**请协调方补登记，或另行授权。**

**改后**：

> ✅ **账本已登记** —— 协调方已在 `630c26d`（`docs(ledger): P3-6 Task 1 登记 M201~M207`）登记 **M201~M207**（其中 M204 状态已写 `fixed（修复轮 1 执行）`）⇒ 本条**不再是待办**。

**为什么**：协调方**已经登记了**（`630c26d`，M201~M207，我已核对过该提交确实新增了这 7 条条目，M204 的状态写的是 `fixed（修复轮 1 执行）`）。
报告里留着「请协调方补登记」会让下一个读它的人**以为账本还缺东西**，可能重复登记、或把 M201~M207 再追一遍。
**这一条必须订正**：它是**待办**，而过期的待办比过期的描述更有害 —— 过期描述会被忽略，过期待办会占掉别人的时间。

### 3. §八 顾虑 1 的括注「（只有接口声明）」写窄了 ⇒ 改成「（只有接口声明 + SQLite 实现，**无生产调用方**）」

**改前**：

> 协调方查实**全仓目前没有 `UpdateAccount` 的生产调用方**（只有接口声明）⇒ …

**改后**：

> 协调方查实**全仓目前没有 `UpdateAccount` 的生产调用方**（只有接口声明 + SQLite 实现 `internal/pool/sqlite/sqlite.go:355`，**无生产调用方**）⇒ …

**为什么**：复审确认**实质主张「无生产调用方」成立**，只是括注写窄了。
「只有接口声明」这句话**字面上是错的** —— 仓库里明明有 SQLite 实现（`internal/pool/sqlite/sqlite.go:355` 的 `func (s *Store) UpdateAccount(...)`）。
**为什么这个错值得改**：读者看到「只有接口声明」，会去 `grep "UpdateAccount"` 找到一个**实现**，然后以为协调方的结论（「无生产调用方」）是假的 ⇒ **把一个正确的结论当成错误的重新提一遍**。
括注要写成「有实现，但**没有调用方**」—— 结论与事实都准确。

### 顺带订正 2 处（**不在协调方列的 3 处里，本轮一并订正**，请复审时一并核对）

这两处与上面 3 处是**同一类问题**（报告文字已不反映仓库现状），改起来同样便宜，故一并订正，**没有动任何 `.go` 文件**。

**顺带 1（§六.1）**：那段结尾原本写着「现在的 `store.go` 注释里已经写了「nil = 未知」，但**没写「必须落成 NULL」**」—— 修复轮 1 已经把那句补上了，**这句现在是陈旧的**。
⇒ 加了一行标记：「✅ **已在「修复轮 1」解决**：协调方拍板要补，`store.go` 的契约注释现已写上「实现必须把 nil 落成 SQL NULL（不是 0）」。**本条剩下的只有「Postgres 实现本身没写、没验」这一半**（见 §八 顾虑 4 与账本 M202）。」
**为什么**：§六 是「我没有验证但认为有风险的地方」清单。留着一句已经不成立的事实，会让人以为**契约注释还没补**（其实补了）⇒ 可能重复提一条已经关掉的发现。

**顺带 2（§八 顾虑 1 的新增行 与「修复轮 1」小节里同一处措辞）**：两处的括注都是「（只有接口声明）」⇒ **两处都**按第 3 条改法改了。
**为什么**：协调方只点了 §八 那一处，但「修复轮 1」小节里**同一句话也写着「（只有接口声明）」** —— 只改一处会留下一处同样的错字，属于治标不治本。

## 本轮**没有**改的

- **任何 `.go` 文件**：**一个字节都没动**（`git show --stat` 里只有本报告一个文件）。
- **任何测试**、**任何行为**、**任何卡片状态**（`docs/orchestration/tasks/P3-6.md` 未改）。
- **Minor 4（`remainingValue` 风格不统一）**：按协调方口径 **不进本轮** ⇒ 已登记为账本 **M203**（`630c26d`），留待最终整枝评审 triage。

## 验收

```
$ git show --stat HEAD     → 只有 docs/orchestration/reports/P3-6-task1-report.md 一个文件
$ go build ./...           → OK
$ go vet ./...             → OK
$ go test ./... -count=1   → 全绿（18 个包 ok / 0 FAIL；本轮零行为变化）
```

**提交**：显式路径 `git add docs/orchestration/reports/P3-6-task1-report.md` + `git commit -- <同一路径>`，**没有 `git add -A`**。
