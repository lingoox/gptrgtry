# X-7 报告 · 重试时长加上限钳制

- **卡片**：[X-7](tasks/X-7.md) · **实现提交**：`b3f0ea0` · **账本提交**：`2228c0b`
- **分支/工作区**：`feature+p2-imgapi-fingerprint-templates`（worktree）
- **状态**：DONE

---

## 一、交付物清单

| 文件 | 做了什么 |
|---|---|
| `internal/imgapi/retry.go` | ① 新增具名常量 `maxRetryAfter`（= 1 小时）+ 「为什么是这个值」的中文注释；② `retryAfter` 改成先取来源、再**过出口钳制**；③ 新增私有 `clampRetryAfter`（把时长钳到 `[0, 上限]`，并把溢出成负数的值按上限救回来）。**没有**改动 `parseRetryAfterHeader` / `parseRetryValue` 的换算点，也**没有**动 HTTP-date 与 `time.ParseDuration` 两条自带保护的路径。 |
| `internal/imgapi/retry_test.go` | 追加 4 个测试函数（含子用例共 11 条断言组）：三个荒谬来源各一条 + 正常小值原样返回（4 个子用例）+ 上限是常量 + 「已过期 HTTP-date 仍是 0」（钉住下限语义没被改动）。既有测试一条未动。 |
| `docs/orchestration/deferred-minors.md` | **只改 M12 一节**的状态行 ⇒ `fixed（commit b3f0ea0）` + 一句理由。其它 695 条一字未动。 |
| `docs/orchestration/reports/X-7-report.md` | 本文件。 |

⚠️ **没有碰** `internal/imgapi` 的其它文件（`assets.go` / `errors.go` / `imgapi.go` 及其测试 —— 那是 X-6 的），
也没有碰 `cmd/**` 与 `internal/pool/**`（P5-3 Task 5 的）。

---

## 二、上限常量

- **名字**：`maxRetryAfter`
- **值**：`time.Hour`（1 小时）
- **注释原文**（`internal/imgapi/retry.go`，逐字）：

```go
// maxRetryAfter 是解析出来的重试时长的上限。
//
// 为什么是 1 小时:上游说「等很久」时,账号池的正确反应是**换号**,
// 而不是把一个正在被限流的号**钉死**一小时 —— 上限的作用是
// 「别让荒谬的值把冷却时长撑到没有意义」,不是「精确表达上游的意图」。
// 1 小时足够长到真的避开一个限流窗口,又短到不会让一个号白等死。
//
// ⚠️ 这个值必须 > 0:它是**上限**,不是下限。
const maxRetryAfter = time.Hour
```

- 值 > 0 ✓（`time.Hour`），不是 0、不是负数 ✓（另有用例 `TestRetryAfter_UpperBoundIsConstant` 钉住）。

---

## 三、钳制放在哪、为什么放在出口

**一句话**：钳制放在 `retryAfter` 的**出口**（`return clampRetryAfter(d)`），因为它是所有来源
（响应头 delta-seconds / HTTP-date、body 的 JSON number / 数字字符串 / 时长串）**唯一的汇合点** ——
一处钳 ⇒ 不会漏掉某个来源，将来新增字段也自动被钳。

**佐证（只读已提交的代码）**：`git show HEAD:internal/imgapi/errors.go` 的第 104 行是
`RetryAfter: retryAfter(header, raw)` ⇒ 包里**只有这一处**取重试时长（`grep` 确认
`parseRetryAfterHeader` / `parseRetryAfterBody` / `parseRetryValue` 无其它调用点），
所以出口钳制就是全覆盖。

**钳制的两个方向**（`clampRetryAfter`）：

```go
func clampRetryAfter(d time.Duration) time.Duration {
	if d < 0 {
		return maxRetryAfter
	}
	if d > maxRetryAfter {
		return maxRetryAfter
	}
	return d
}
```

- `d > 上限` ⇒ 压到上限（**只压上限**，小值不动）。
- `d < 0` ⇒ 按**上限**处理，而不是按 0 处理。理由：负值只可能来自**溢出**
  （输入本身为负的路径本来就返回 `false` ⇒ 当「没有」忽略），而溢出说明上游要的是
  「很久以后」；按 0 处理等于「立刻再打一次」⇒ 正是本卡要消灭的后果。
  ⚠️ 这**没有**改动「负数 ⇒ 0」的既有行为：`parseRetryAfterHeader` 的 HTTP-date 分支里
  「时刻已经过去 ⇒ 取 0」照旧（在到达出口之前就定了），出口钳制见不到它。

---

## 四、五条用例（清单 + 真实输出行）

| # | 用例 | 断言 |
|---|---|---|
| 1 | `TestRetryAfter_AbsurdValueClampedToUpperBound/响应头_delta-seconds_溢出成负数` | 头 `Retry-After: 9223372037` ⇒ `0 < d ≤ 上限` 且 `d == 上限`（9223372037 × 1e9 ns > MaxInt64 ⇒ int64 溢出 ⇒ 绕回负数） |
| 2 | `TestRetryAfter_AbsurdValueClampedToUpperBound/body_JSON_number_极大` | body `{"retry_after": 5e9}`（约 158 年）⇒ `0 < d ≤ 上限` 且 `d == 上限` |
| 3 | `TestRetryAfter_AbsurdValueClampedToUpperBound/body_数字字符串_溢出成负数` | body `{"retry_after": "09223372037"}` ⇒ 同上（**前导零是故意的**：JSON 数字不允许前导零 ⇒ `json.Number` 拒收 ⇒ 它落到 `strconv.Atoi` 那条分支） |
| 4 | `TestRetryAfter_NormalValueUnchanged`（4 个子用例：头 120 秒 / body 数字 30 秒 / body 数字串 120 秒 / body 时长串 90 秒） | **原样**返回（不许被改大、不许被改成 0） |
| 5 | `TestRetryAfter_UpperBoundIsConstant` | `maxRetryAfter == time.Hour` 且 `> 0`；正好 3600 秒**原样**返回；3601 秒被钳到上限（头与 body 各一条） |

**外加一条（钉住下限语义没被本卡改动）**：`TestRetryAfter_PastHTTPDateStillZero`
—— 已过期的 HTTP-date 仍然返回 **0**（不是上限、不是负数）。

### 真实输出（`go test ./internal/imgapi/ -run 'TestRetryAfter' -count=1 -v`，逐字）

```
--- PASS: TestRetryAfter_AbsurdValueClampedToUpperBound (0.00s)
    --- PASS: TestRetryAfter_AbsurdValueClampedToUpperBound/响应头_delta-seconds_溢出成负数 (0.00s)
    --- PASS: TestRetryAfter_AbsurdValueClampedToUpperBound/body_JSON_number_极大 (0.00s)
    --- PASS: TestRetryAfter_AbsurdValueClampedToUpperBound/body_数字字符串_溢出成负数 (0.00s)
--- PASS: TestRetryAfter_NormalValueUnchanged (0.00s)
    --- PASS: TestRetryAfter_NormalValueUnchanged/响应头_delta-seconds_120_秒 (0.00s)
    --- PASS: TestRetryAfter_NormalValueUnchanged/body_JSON_number_30_秒 (0.00s)
    --- PASS: TestRetryAfter_NormalValueUnchanged/body_数字字符串_120_秒 (0.00s)
    --- PASS: TestRetryAfter_NormalValueUnchanged/body_时长串_90_秒 (0.00s)
--- PASS: TestRetryAfter_UpperBoundIsConstant (0.00s)
--- PASS: TestRetryAfter_PastHTTPDateStillZero (0.00s)
PASS
ok  	gptrgtry/internal/imgapi	0.241s
```

---

## 五、变异的证据

⚠️ 变异**一律在「仓库外的干净拷贝」上做**（`git archive HEAD | tar -x -C /tmp/x7-mut`，
再把实现与测试拷进去），**工作区里的实现一行都没改坏**（同包的 X-6 执行者不受影响）。
临时目录 `/tmp/x7-mut` 用完已删。

**基线**（干净拷贝，未变异）：

```
ok  	gptrgtry/internal/imgapi	0.203s
```

### 变异 ①：把出口的钳制**去掉**（`clampRetryAfter` 变成直通）

- **锚点原文**（字面、唯一）：

```
	if d < 0 {
		return maxRetryAfter
	}
	if d > maxRetryAfter {
		return maxRetryAfter
	}
	return d
```

- **命中数**：**1**（perl 字面计数，`(anchor occurrences: 1)`）⇒ 唯一，可安全改。
- **改成了什么**：

```go
func clampRetryAfter(d time.Duration) time.Duration {
	return d
}
```

- **编译**：`MUTANT BUILD OK (编译得过)` ⇒ `go build ./...` 通过，**不是假红**（没编译失败、没 panic）。
- **红在哪些用例**（真实输出行）：

```
    retry_test.go:140: retryAfter=-2562047h47m16.709551616s,必须 > 0(绝不许是负数 —— 负数等于「立刻重试」)
    retry_test.go:143: retryAfter=1388888h53m20s,超过上限 1h0m0s
    retry_test.go:140: retryAfter=-2562047h47m16.709551616s,必须 > 0(绝不许是负数 —— 负数等于「立刻重试」)
--- FAIL: TestRetryAfter_AbsurdValueClampedToUpperBound (0.00s)
    --- FAIL: TestRetryAfter_AbsurdValueClampedToUpperBound/响应头_delta-seconds_溢出成负数 (0.00s)
    --- FAIL: TestRetryAfter_AbsurdValueClampedToUpperBound/body_JSON_number_极大 (0.00s)
    --- FAIL: TestRetryAfter_AbsurdValueClampedToUpperBound/body_数字字符串_溢出成负数 (0.00s)
--- PASS: TestRetryAfter_NormalValueUnchanged (0.00s)
    retry_test.go:202: 超过上限时 retryAfter=1h0m1s,想要 1h0m0s
--- FAIL: TestRetryAfter_UpperBoundIsConstant (0.00s)
--- PASS: TestRetryAfter_PastHTTPDateStillZero (0.00s)
FAIL	gptrgtry/internal/imgapi	0.192s
```

- **结论**：**三条荒谬来源的用例全部变红**；两条溢出路径的红因正是
  `-2562047h47m16.709551616s`（**负数** ⇒ 账号池会「立刻重试」）——
  这就是本卡要消灭的后果；JSON number 那条红在「超过上限 1h0m0s」。
  而**正常值那四条仍然绿** ⇒ 正常值与钳制无关（钳制只压上限）。
- **还原**：把工作区的 `retry.go` 逐字节拷回 ⇒ `sha1 = a2a8dfdec16dcf22565da65dd5c94986c20fca80`
  （与变异前的 sha1 **完全一致**），还原后 `ok gptrgtry/internal/imgapi 0.215s`。

### 变异 ②：把上限常量改成 **0**

- **锚点原文**（字面、唯一）：`const maxRetryAfter = time.Hour`（命中数 **1**）。
- **改成了什么**：`const maxRetryAfter = 0`（`grep -n` 确认 `:41:const maxRetryAfter = 0`）。
- **编译**：`MUTANT2 BUILD OK (编译得过)` ⇒ 编译通过，不是假红。
- **红在哪些用例**（真实输出行）：

```
    retry_test.go:140: retryAfter=0s,必须 > 0(绝不许是负数 —— 负数等于「立刻重试」)
    retry_test.go:140: retryAfter=0s,必须 > 0(绝不许是负数 —— 负数等于「立刻重试」)
    retry_test.go:140: retryAfter=0s,必须 > 0(绝不许是负数 —— 负数等于「立刻重试」)
--- FAIL: TestRetryAfter_AbsurdValueClampedToUpperBound (0.00s)
    --- FAIL: TestRetryAfter_AbsurdValueClampedToUpperBound/响应头_delta-seconds_溢出成负数 (0.00s)
    --- FAIL: TestRetryAfter_AbsurdValueClampedToUpperBound/body_JSON_number_极大 (0.00s)
    --- FAIL: TestRetryAfter_AbsurdValueClampedToUpperBound/body_数字字符串_溢出成负数 (0.00s)
    retry_test.go:175: retryAfter=0s,想要 2m0s(正常值必须原样返回)
    retry_test.go:175: retryAfter=0s,想要 30s(正常值必须原样返回)
    retry_test.go:175: retryAfter=0s,想要 2m0s(正常值必须原样返回)
    retry_test.go:175: retryAfter=0s,想要 1m30s(正常值必须原样返回)
--- FAIL: TestRetryAfter_NormalValueUnchanged (0.00s)
    retry_test.go:187: maxRetryAfter=0,想要 1h0m0s
--- FAIL: TestRetryAfter_UpperBoundIsConstant (0.00s)
--- PASS: TestRetryAfter_PastHTTPDateStillZero (0.00s)
FAIL	gptrgtry/internal/imgapi	0.212s
```

- **结论**：三条荒谬用例同样全红（`retryAfter=0s`），「上限是常量」那条也红了
  （`maxRetryAfter=0`）⇒ 常量被钉住了。
- **还原**：同样逐字节拷回，`sha1 = a2a8dfdec16dcf22565da65dd5c94986c20fca80`。

---

## 六、「钳制只压上限、不动下限」的证据

`TestRetryAfter_NormalValueUnchanged` 的四条**正常值全部原样返回**（真实输出行）：

```
--- PASS: TestRetryAfter_NormalValueUnchanged (0.00s)
    --- PASS: TestRetryAfter_NormalValueUnchanged/响应头_delta-seconds_120_秒 (0.00s)
    --- PASS: TestRetryAfter_NormalValueUnchanged/body_JSON_number_30_秒 (0.00s)
    --- PASS: TestRetryAfter_NormalValueUnchanged/body_数字字符串_120_秒 (0.00s)
    --- PASS: TestRetryAfter_NormalValueUnchanged/body_时长串_90_秒 (0.00s)
```

- 120 秒 → 仍是 120 秒（**没被改大成 1 小时**）；30 秒 → 30 秒；90 秒 → 90 秒。
- 下限语义另有专门一条钉住：`TestRetryAfter_PastHTTPDateStillZero` ⇒ 已过期的 HTTP-date
  **仍是 0**（`--- PASS: TestRetryAfter_PastHTTPDateStillZero (0.00s)`），
  即「负数/已过期 ⇒ 0」这条既有行为**没有被本卡改掉**。
- 变异 ① 的输出里，正常值那四条在钳制被去掉时**依然绿** ⇒ 正常值与钳制无关（旁证）。

---

## 七、验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
$ go build ./...
BUILD: (无输出 = 通过)
$ go vet ./...
VET: (无输出 = 通过)
$ go test ./... -count=1
ok  	gptrgtry/cmd/control	3.755s
ok  	gptrgtry/cmd/gateway	6.671s
ok  	gptrgtry/cmd/regtest	0.633s
ok  	gptrgtry/internal/auth	0.275s
ok  	gptrgtry/internal/browserfp	0.691s
ok  	gptrgtry/internal/cliconf	0.741s
ok  	gptrgtry/internal/control	0.761s
ok  	gptrgtry/internal/control/agent	2.837s
ok  	gptrgtry/internal/control/master	3.121s
ok  	gptrgtry/internal/fingerprint	0.694s
ok  	gptrgtry/internal/gateway	0.370s
ok  	gptrgtry/internal/httpclient	0.931s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.875s
ok  	gptrgtry/internal/mailbox	2.319s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pgdsn	0.686s
ok  	gptrgtry/internal/pkce	0.672s
ok  	gptrgtry/internal/pool	6.608s
ok  	gptrgtry/internal/pool/authrefresh	0.215s
ok  	gptrgtry/internal/pool/errmap	1.118s
ok  	gptrgtry/internal/pool/imgquota	0.244s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/postgres	0.273s
ok  	gptrgtry/internal/pool/sqlite	3.653s
ok  	gptrgtry/internal/prooftoken	1.013s
ok  	gptrgtry/internal/proxy	0.284s
ok  	gptrgtry/internal/register	0.408s
ok  	gptrgtry/internal/sentinel	0.448s
ok  	gptrgtry/internal/so	0.726s
ok  	gptrgtry/internal/token	0.206s
ok  	gptrgtry/internal/totp	0.566s
ok  	gptrgtry/internal/turnstile	1.077s
ok  	gptrgtry/internal/usage	0.247s
ok  	gptrgtry/internal/util	0.855s
```

- `internal/imgapi` 包：**145 条 PASS、0 条 FAIL**（`go test ./internal/imgapi/ -count=1 -v` 计数）。
- ⚠️ **别人的在途文件**：第一次跑包测试时，`internal/imgapi/errors_test.go` 的
  `TestRedactSecrets_SecretValuesAreGone` 是红的（`cookie 多段值:输出里还留着凭据 "zzz987654"`）
  —— 那是 **X-6 的在途代码**（`errors.go` / `errors_test.go`），**不是本卡的**。
  按卡片的规矩等了一两分钟重试，X-6 修完后**整包已全绿**（上面的整仓输出就是复跑的结果）。
  本卡**没有**碰过那两个文件。
- `gofmt`（看**索引**里的版本，因为 `core.autocrlf=true`）：
  `git show :internal/imgapi/retry.go | gofmt -d` 与 `git show :internal/imgapi/retry_test.go | gofmt -d`
  **均无输出**（干净）；索引里两个文件都**不含 CR**（纯 LF），工作区是 CRLF。

---

## 八、提交号

| # | sha | 内容 |
|---|---|---|
| ① | `b3f0ea0` | `fix(imgapi): 重试时长加上限钳制,极大值不再溢出成负数`（`internal/imgapi/retry.go` + `internal/imgapi/retry_test.go`） |
| ② | `2228c0b` | `docs(ledger): M12 标记为 fixed(重试时长上限钳制,commit b3f0ea0)`（`docs/orchestration/deferred-minors.md` 的 M12 一节） |
| ③ | `fc69ffe` | `docs(orchestration): X-7 报告(...)`（本文件；卡片只要求 ①② 两个提交，③ 是报告文件自身的提交） |

两个提交都带**显式 pathspec**（`git commit --only -F - -- <paths>`），提交信息末尾带
`Co-Authored-By: Claude Code <noreply@anthropic.com>`。**没有** push、**没有**改写历史。

---

## 九、顾虑

1. **「溢出成负数 ⇒ 按上限处理」是本卡的一个判断**，卡片只要求「返回 0 或正数」，
   但「结果的定义」又要求荒谬值「> 0 且 ≤ 上限」⇒ 负数只能映射到**上限**（0 不满足 > 0）。
   语义上也说得通（溢出说明上游要的是「很久以后」），但**它不是「负数 ⇒ 0」**——
   与卡片「不许改『负数 ⇒ 0』的既有行为」字面上有张力。
   ⇒ 我的处理是：**输入为负的既有路径一条没动**（`parseRetryAfterHeader` /
   `parseRetryValue` 里 `n < 0 ⇒ return 0, false` 原样保留），
   出口的 `d < 0` 分支**只可能**接住溢出产生的负数（`TestRetryAfter_PastHTTPDateStillZero`
   钉住了 HTTP-date 过期仍是 0）。**若协调方认为负数应映射到 0**，改 `clampRetryAfter` 的
   `if d < 0` 分支即可，但那样「结果的定义 1/2/3」的「> 0」就不成立 —— 需要协调方拍板。
2. **JSON number 那条用的 `5e9`**：这是「荒谬但仍落在 int64 内」的值（约 158 年），
   目的是让断言与平台无关（float→int64 的**超范围**转换在 amd64/arm64 上符号不同，
   Go 规范说是 implementation-dependent）。真正**溢出**的证据由另外两条
   （delta-seconds / 数字字符串）给出 —— 变异输出里的 `-2562047h47m16.709551616s` 就是实证。
3. **32 位平台**：delta-seconds 与数字字符串两条用例在 `strconv.IntSize < 64` 时**跳过**
   （Atoi 在 32 位上装不下 9223372037，根本走不到溢出分支 ⇒ 32 位上这个洞不存在）。
4. **字段形态仍未实测**（规格 §9.4 / §11 的待实测项没勾）⇒ 按卡片要求，
   本卡**只加上限**，没有动「哪个字段优先」「单位是秒还是别的」。
