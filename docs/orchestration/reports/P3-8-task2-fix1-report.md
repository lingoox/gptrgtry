# P3-8 Task 2 修复轮 1 报告（I-1 + M-1 / M-2 / M-4 / M-5 / M-6）

- **commit**：`0c807b1` — `fix(pool): 边界守卫查本地 import 闭包,补 last_error 与两账号落库断言`
- **上一轮交付**：`e9d2238`（Task 2 实现）
- **worktree**：`worktree-feature+p2-imgapi-fingerprint-templates`
- **状态**：**DONE_WITH_CONCERNS**（I-1 与四条 Minor 全部修完；**M-4 有一条与协调方给的预期不符**——见 §四·1，证据在 §三·4）

---

## 一、逐条修了什么、改在哪、为什么

本轮只碰了**两个文件**：`internal/pool/errmap/errmap.go`（1 处）与 `internal/pool/errmap/errmap_test.go`（重写守卫 + 补断言 + 新增 T2.18）。
**没有碰** `internal/pool/errors.go`、`state.go`、`lease.go`、`internal/imgapi`、卡片与方案文件。

### I-1 · T2.16 守卫改成**本地 import 闭包**检查（Important）

**问题**：原守卫只解析 `internal/pool/*.go` **自己**的 import 段 ⇒ 将来某个**被池 import 的新包**自己 import 了 `internal/imgapi`，池就传递依赖协议客户端了，而守卫**照样绿** —— 一个会静默失效的守卫比没有守卫更坏。

**改法**（`internal/pool/errmap/errmap_test.go`）：T2.16 重写成闭包检查，并新增 6 个辅助函数：

| 辅助函数 | 干什么 | 为什么 |
|---|---|---|
| `importClosure` | 从 `internal/pool` 出发，沿**本模块内**的 import **递归**收集闭包里的全部 `.go` 文件；用 `visited` 集合防环（`pool` 与 `pool/sqlite` 互相 import） | 递归是这条守卫的关键：只看一层 ⇒ 传递依赖静默放行 |
| `localDirFor` | 把 `gptrgtry/internal/X` 翻成目录 `<仓库根>/internal/X` | 别的模块的包（`modernc.org/sqlite`）不在本仓里 ⇒ 扫不到 ⇒ 不跟进 |
| `importsOf` | 用 `go/parser`（`parser.ImportsOnly`）读一个文件的 import 路径 | ⚠️ **不用文本扫描**：池侧的**注释**里到处写着「internal/imgapi」这几个字，文本扫描会把注释当成 import ⇒ 误报。AST 只看真 import，且**空白导入（`_ "..."`）照样认出来**（那也是一条依赖边） |
| `poolPackageDir` | 定位 `internal/pool` 包目录（**主路径 `os.Getwd()`**，`runtime.Caller` 只作兜底），并用「池自己的三个文件」做**形状检查** | 见 M-2 |
| `moduleRootAndPath` | 往上找 `go.mod`，读出 `module` 行 | 见 M-1 |
| `forbiddenImportPath` / `isForbiddenImport` | 拼出禁包路径并判断 | 见 M-1 |

⚠️ **边界没有扩大**：闭包里**只查 `internal/imgapi` 这一个包** —— 不是「池不许依赖任何东西」。
⚠️ 只用 **`go/parser` + 标准库**（`os`/`path/filepath`/`strings`/`strconv`），**没有引任何外部依赖**。

**顺带加了一道「守卫自身不许空转」的自检**：闭包里若**扫不到 `internal/pool` 自己的文件** ⇒ 直接 `t.Fatalf`（永绿空守卫的防护）。

### M-1 · 禁包路径**不再写死模块名**（Minor）

**改法**：从 `go.mod` 的 `module` 行读出模块名，拼出 `<module>/internal/imgapi`；**另外**用 `strings.HasSuffix(path, "/internal/imgapi")` 兜底（模块改名、目录没改名的情况）。
**为什么**：写死的 `gptrgtry/internal/imgapi` 在模块改名后会**永远匹配不上** ⇒ 守卫退化成**永绿空守卫**。

### M-2 · 守卫**不再依赖 `runtime.Caller` 的绝对路径**（Minor）

**改法**：主路径改用 **`os.Getwd()`**（`go test` 的**工作目录就是包目录**，且是绝对路径，连 `-trimpath` 也不受影响——trimpath 只改二进制里记的源码路径）；`runtime.Caller` 降为兜底；两条候选都要过「形状检查」才算数。

**实测**（评审者报告的误红已消失）：

```
$ go test -trimpath ./internal/pool/errmap/ -count=1
ok  	gptrgtry/internal/pool/errmap	1.066s
```

（改之前这条命令会报「没扫到 internal/pool 下的任何 .go 文件」。）

### M-4 · `lastError` 死字段 ⇒ **补断言**（Minor）

**改法**：`rawRow.lastError` 现在被真正断言了（见 §二）。**没有删字段**。
**为什么**：这条断言顺带钉住一条**凭据约束** —— 库里只落**短标签**，**上游原文绝不进库**。

⚠️ **其中一条与协调方给的预期不符**（策略拒绝那条）：池侧**根本不会**为策略拒绝写 `last_error`
—— `Scheduler.Release` 只在 `t.Next != StatusFresh` 时才调 `SetStatus`，而策略拒绝回到 `fresh` ⇒ **一次都不写**。
**实测证据**（临时探针，用完即删、未提交）：

```
probe_test.go:17: PROBE 策略拒绝后: status="fresh" last_error.Valid=false last_error="" forbidden=0
```

⇒ 因此本轮把策略那条断言写成「**last_error 保持为空**（不落任何文本）」，而不是「等于 `content_policy`」。
**详见 §四·1**（请协调方裁定）。

### M-5 · `return 0, pool.Params{}, false` ⇒ 具名常量（Minor）

`internal/pool/errmap/errmap.go` 的 `Map`：

```go
	f, ok := From(err)
	if !ok {
		// ⚠️ **写具名常量,不写字面量 0** ——
		//	state.go 的 iota 顺序一变,字面量 0 就悄悄变成另一个触发信号,
		//	而「零值 = TriggerLeased」这句话也就失真了。
		return pool.TriggerLeased, pool.Params{}, false
	}
```

**行为不变**（`pool.TriggerLeased` 今天就是 0），但 `state.go` 的 iota 顺序一变时，**编译期**就会发现。

### M-6 · 补 T2.18：**归还只碰被归还的那个号**（Minor）

见 §二·T2.18。

---

## 二、测试：**测试名 + 断言的是什么**

测试文件：`internal/pool/errmap/errmap_test.go`（`package errmap_test`），**18 条顶层测试**（原 17 条 + 新增 T2.18）。
夹具不变：`baseTime = 2026-12-02 10:00:00 UTC` 固定时钟（`sqlite.WithClock` + `SchedulerOptions.Now` 同源），**全程不用 `time.Sleep`**；`status_until` 按**整数秒**比；落库值经只读旁路连接查。凭据仍是占位值（`test-access-token` / `acct-*-@example.invalid`）。

### 本轮**改动**的测试

| # | 测试名 | 断言的是什么（本轮变化） |
|---|---|---|
| T2.9 | `TestEndToEnd_RateLimitedGoesCooldown` | **新增**：`last_error == "http_429"`（库里只落**短标签**，上游原文绝不进库） |
| T2.10 | `TestEndToEnd_UnauthorizedGoesNeedRefresh` | **新增**：`last_error == "http_401"` |
| T2.11 | `TestEndToEnd_ForbiddenGoesSuspectAndCounts` | **新增**：`last_error == "http_403"` |
| T2.12 | `TestEndToEnd_QuotaExhaustedGoesQuotaExhausted` | **新增**：`last_error == "quota_exhausted"` |
| T2.13 | `TestEndToEnd_ContentPolicyKeepsAccountAndDoesNotCount` | **新增**：策略拒绝后 **`last_error` 保持为空**（池侧对「回到 fresh」这条路**不写** last_error ⇒ 策略文案绝不进库）⚠️ 与协调方给的「等于 content_policy」不符，见 §四·1 |
| T2.16 | `TestPoolPackageDoesNotImportImgapi` | **重写**：从「扫 `internal/pool/*.go` 自己的 import 段」改成「**本地 import 闭包**」—— 闭包里任何文件 import `internal/imgapi` 都红；**只查这一个包**（边界不扩大）；**禁包路径从 `go.mod` 读**（不写死模块名）；**目录定位用 `os.Getwd()`**（`-trimpath` 下不误红）；**扫不到池自己的文件 ⇒ 硬失败**（防空转） |

### 本轮**新增**的测试

| # | 测试名 | 断言的是什么 |
|---|---|---|
| **T2.18** | `TestEndToEnd_ReleaseTouchesOnlyTheReturnedAccount` | 池里放**两个**账号（A、B），**B 先插、A 后插** ⇒ **A 的 id 更大**（这样「改错了行」——比如改的是「第一行」而不是「被归还的那一行」——才会被抓到；若 A 的 id 最小，这两种错结果一样、测不出来）；**只领 A**（限定候选，否则调度器按「最少使用」挑、挑中哪个不确定）⇒ 归还 A（429）后：**A 落库 `cooldown` + `last_error == "http_429"`**；**B 一切不变** —— `status == fresh`、`status_until` 为 NULL、`forbidden_count == 0`、`used_count == 0`（B 从没被领用过）、`last_error` 为空。⚠️ 库里只有一个号时，「落库到正确的行」是**平凡成立**的 —— 断言的是「状态变了」，不是「变的是**那一行**」 |

### 本轮**未改动**的测试

T2.1 ~ T2.8、T2.14、T2.15、T2.17 —— 逻辑一字未动（T2.17 按协调方指示**只补了一句注释**：点明「响亮」的前提是账号处于 `in_use`）。

---

## 三、变异自证（本轮重跑）

通用手法：先把目标文件 `cp` 一份 pristine 副本（`/tmp/mut/pristine/`，**仓库之外**），改坏 → 跑指定测试（确认红）+ 跑整包 → **`cp` pristine 回去** → **`md5sum` 校验**。
⚠️ **全程没用 `git checkout --`**；⚠️ 变异脚本**打印 anchor 命中次数**，≠1 就 `ABORT`（每条都打印了「anchor 命中次数 = 1」）。

pristine 的 md5（变异前后一致 = 「还原到位」的凭据）：

```
6299b557f87f64d1ef0934957ec6e92a  internal/pool/errmap/errmap.go
4b7104a6200a6b01248e9627b5f34e75  internal/pool/errmap/errmap_test.go
b15fd27132e1c158769605a46e4c1a92  internal/pool/errors.go
```

### 3.1 · M15a —— 普通 import（期望：**编译红**）

- **怎么改坏**：`internal/pool/errors.go` 的 `import "time"` 换成
  ```go
  import (
      "time"

      "gptrgtry/internal/imgapi"
  )
  ```
- **结果**：**编译红**（红因就是编译器）：
  ```
  # gptrgtry/internal/pool
  internal\pool\errors.go:6:2: "gptrgtry/internal/imgapi" imported and not used
  FAIL	gptrgtry/internal/pool/errmap [build failed]
  FAIL
  ```
- **还原**：`cp` pristine 回去 + `md5sum` 两边同为 `b15fd27132e1c158769605a46e4c1a92`；`git status` 里 `internal/pool/errors.go` **零改动**。

### 3.2 · M15b —— 空白导入（期望：**编译过**，T2.16 报出边界违规）

- **怎么改坏**：同上，但用 `_ "gptrgtry/internal/imgapi"`（空白导入 ⇒ 能编译，依赖边照样成立）。
- **结果**：**编译过**，T2.16 **红**，红因正是「边界守卫发现池依赖了协议客户端」：
  ```
  --- FAIL: TestPoolPackageDoesNotImportImgapi (0.02s)
      errmap_test.go:532: internal/pool/errors.go import 了 gptrgtry/internal/imgapi —— 池(及其依赖闭包)不许依赖协议客户端(规格 §12.3 / 决定 D5)
  FAIL	gptrgtry/internal/pool/errmap	0.236s
  ```
- **还原**：md5 一致（同上）。

### 3.3 · M15c —— **传递依赖**（本轮新增；期望：T2.16 抓闭包里的 imgapi）

- **怎么改坏**（**临时新包，用完即删，不提交**）：
  1. 新建 `internal/pool/pooltmp/pooltmp.go`：
     ```go
     // Package pooltmp 是变异 M15c 用的临时包(用完即删,不提交)。
     package pooltmp

     import "gptrgtry/internal/imgapi"

     // Marker 让这个 import 不是「未使用」。
     var Marker = imgapi.ErrUnauthorized
     ```
  2. `internal/pool/errors.go` 的 import 段加一行 `_ "gptrgtry/internal/pool/pooltmp"`（空白导入 ⇒ 池能编译）⇒ 池**传递依赖** imgapi。
- **结果**：**编译过**，T2.16 **红**，红因点名了**闭包里的那个文件**：
  ```
  --- FAIL: TestPoolPackageDoesNotImportImgapi (0.02s)
      errmap_test.go:532: internal/pool/pooltmp/pooltmp.go import 了 gptrgtry/internal/imgapi —— 池(及其依赖闭包)不许依赖协议客户端(规格 §12.3 / 决定 D5)
  FAIL	gptrgtry/internal/pool/errmap	0.237s
  ```
  ⇒ **证明加固后的守卫真的会抓传递依赖**（旧守卫在这一条上是**绿的**）。
- **还原**：`cp` pristine 回去（md5 一致）+ **`rm -rf internal/pool/pooltmp`**。
- **还原验证**（脚本自带）：
  ```
  ---- internal/pool 目录内容(临时新包应已删) ----
  errmap errors.go errors_test.go imgquota import.go import_test.go lease.go lease_test.go loader.go loader_test.go model.go model_test.go quota.go quota_test.go sqlite state.go state_test.go store.go store_test.go
  ---- git status ----
   M internal/pool/errmap/errmap.go
   M internal/pool/errmap/errmap_test.go
  ```
  ⇒ **没有 `pooltmp` 的痕迹**，`git status` 里只有本轮那两个文件（`go.mod` 与其它文件**零改动**）。

### 3.4 · M8 ~ M14 —— **全部重跑**（我的判断：需要重跑）

**判断依据**：本轮改了 `errmap.go` 的**一处字面量**（M-5，不影响任何映射分支），也改了**测试文件**（新增 last_error 断言、T2.18、守卫重写）—— 后者会改变**端到端用例里「最先失败的那条断言」**，所以**重跑全部 7 条**，不靠推理。
**结果**（全部红，红因与 §六 表一致；还原后 md5 一致）：

| # | 怎么改坏 | 红了哪个测试 | 红因 |
|---|---|---|---|
| M8 | 429 分支 ⇒ `FailureForbidden` | **T2.2**（整包另红 T2.9、T2.18） | `errmap_test.go:194: Kind = forbidden,想要 rate_limited` |
| M9 | 删 `RetryAfter: e.RetryAfter,` | **T2.2**（另红 T2.9） | `errmap_test.go:197: RetryAfter = 0s,想要 30s` |
| M10 | 额度分支 ⇒ `FailureContentPolicy` | **T2.4**（另红 T2.12） | `errmap_test.go:228: Kind = content_policy,想要 quota_exhausted` |
| M11 | `Kind == nil` 那支 ⇒ `FailureUnauthorized` | **T2.6**（另红 T2.14） | `errmap_test.go:264: Kind = unauthorized,想要 transient` |
| M12 | 非 imgapi 错 ⇒ `FailureContentPolicy` | **T2.7** | `errmap_test.go:278: Kind = content_policy,想要 transient` |
| M13 | `From(nil)` ⇒ `ok == true` | **T2.8**（另红 T2.15、T2.17） | `errmap_test.go:286: From(nil) 的 ok = true,想要 false` |
| M14 | 删 `ResetAt: e.ResetAt,` | **T2.4**（另红 T2.12） | `errmap_test.go:234: ResetAt = 0001-01-01 00:00:00 +0000 UTC,想要 2026-12-02 16:00:00 +0000 UTC` |

⚠️ M8 额外红了 T2.18（新用例也走 429 那条链）—— 属预期。

### 3.5 · 探针（只为取证，用完即删、未提交）

为了给 §四·1 取证，临时加过 `internal/pool/errmap/probe_test.go`（打印策略拒绝后 `last_error` 的实际值）⇒ 输出见 §二 M-4 那段 ⇒ **已删除**（`git status` 里没有它）。

---

## 四、与 brief / 方案**不一致**的地方（未擅自改 brief，交协调方裁定）

1. **⚠️ M-4 的「策略拒绝 ⇒ `last_error == content_policy`」与池侧实际行为不符。**
   `internal/pool/lease.go` 的 `Release` 只在 `t.Next != StatusFresh` 时调 `SetStatus`；策略拒绝回到 `fresh` ⇒ **一次都不写 `last_error`** ⇒ 库里是 **NULL**（探针实测：`last_error.Valid=false`）。
   **本轮实现**：策略那条断言写成「**`last_error` 保持为空**」。
   **请协调方裁定**：是要 (a) 保持现状（本轮实现），还是 (b) 改 `Scheduler.Release` 让「回到 fresh 但有原因」的情况也记 `last_error` —— 那是 **P3-4 的 `lease.go`**，本卡明令不许碰。
2. **brief §五 的 T2.16 那一行仍写「扫 `internal/pool/*.go`（不含子目录）的 import 段」**，与本轮（协调方授权的 I-1）改成的**闭包检查**不一致 —— **brief 未改**，按协调方指令办。
3. **brief §三 的参考实现里 `Map` 仍写 `return 0, pool.Params{}, false`**，本轮按 M-5 改成了 `return pool.TriggerLeased, pool.Params{}, false`（**行为不变**）—— **brief §三 未改**。
4. **T2.18 不在 brief §五 的测试表里**（是本轮 M-6 新增的），brief 未补 —— 记在这里，请协调方补表。

---

## 五、验收命令与结果

```
go build ./...                                     → OK
go vet ./...                                       → OK
go test ./... -count=1                             → 全绿(20 个包 ok,0 个 FAIL)
go test -trimpath ./internal/pool/errmap/ -count=1 → ok(M-2 的实测)
go test ./internal/pool/errmap/ -count=1 -v        → 18 个顶层测试全 PASS(T2.15 另有 7 个子用例)
git show :internal/pool/errmap/errmap.go      | gofmt -d → 空
git show :internal/pool/errmap/errmap_test.go | gofmt -d → 空
```

**约束自查**：测试全离线；凭据只有占位值；错误文本里没有邮箱/token/上游原文；未实现短信验证码；未碰真实账号；`internal/pool` **本体**没有 import `internal/imgapi`（闭包守卫守着，M15a/b/c 三条都证明它会红）；提交用**显式路径 spec**（`git add internal/pool/errmap/errmap.go internal/pool/errmap/errmap_test.go`），**没有 `git add -A`**；提交信息末尾带 `Co-Authored-By: Claude Code <noreply@anthropic.com>`；**没有改卡片状态**；临时工具（`/tmp/mut/`：变异脚本 + pristine 副本 + 探针）**用完即删、未进仓库**。

---

## 六、顾虑与**没有验证但认为有风险**的地方

1. **⚠️ 闭包守卫只覆盖「本模块内」的 import。** 别的模块（`modernc.org/sqlite` 等）不在本仓里 ⇒ 扫不到 ⇒ 若将来池通过**第三方模块**间接依赖到 imgapi（可能性极低：imgapi 是本仓的包），守卫看不见。
2. **⚠️ 闭包是「按目录」解析的，不是按「Go 包的真实依赖」解析的。** 一个目录里的**所有** `.go` 文件（包括 `_test.go`）都算进闭包 ⇒ 略偏严（可能报出「测试文件 import 了 imgapi」这种不致命的违规）。**这是有意的取舍**：宁可多报，不可漏报。
3. **⚠️ 闭包守卫会随仓库长大而变慢**（每条 import 都要解析一个文件）。当前池的闭包只有十几个文件、单测耗时 0.01s，可接受；但池长到几十个包时，这条测试会变成「仓库里最慢的测试」。真到那一步，可以给 `parser.ParseFile` 加缓存。
4. **⚠️ `os.Getwd()` 依赖「`go test` 的工作目录 = 包目录」这个约定。** 这是 Go 的既定行为（`go test` 把工作目录设成包的源码目录），但它是**约定**不是**契约**；若将来有工具链改动（例如某种自定义 runner），这条守卫会误红 —— 所以保留了 `runtime.Caller` 兜底与「形状检查」双重保险。
5. **⚠️ T2.18 只覆盖「两个号、归还的是 id 较大的那个」这一种情形。** 「归还只碰被归还的号」这条不变量在**三号以上**时同样成立，但本轮只钉了两个号。（首轮实现里 A 是 id **最小**的那个 ⇒ 「改错了行」测不出来；**已修**：改成 B 先插、A 后插，并加了 `idA > idB` 的前提断言 ⇒ 「改第一行」这类错现在会被抓到。）
6. **上一轮那条老顾虑仍然成立**：端到端六条路径的输入仍是**手工构造的 `*imgapi.Error`**，不是真实 `imgapi.Generate` 的产物 ⇒ 「上游会不会真把 401 包成 `ErrUnauthorized`」没有连起来验过。brief §七·3 已把它写成交给 P4-1 的义务（并记了协调方用真产物独立验过一遍、但探针没进仓）。本轮**没有**补那条常驻冒烟测试（不在本轮授权范围）。
