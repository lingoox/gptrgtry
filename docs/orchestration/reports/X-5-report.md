# X-5 报告 · 额度 `remaining` 的 `null` 与 `0` 必须分开

- **卡**：[X-5](docs/orchestration/tasks/X-5.md) —— 让 `internal/imgapi` 保住上游 `remaining` 的「null（没报数）」与「0（真用完了）」的区别，并让账号池侧的额度桥包按「未知」落库。
- **状态**：DONE
- **提交**：
  - 代码与测试：`62f34ba` — `fix(imgapi,imgquota): 额度 remaining 的 null 与 0 必须分开`
  - 账本（M7 状态行）：`ef95371` — `docs(orchestration): deferred-minors 的 M7 标记为 fixed(X-5)`
  - 本报告：`555e769` — `docs(orchestration): X-5 报告补记(...)`
- **范围**：只碰了 4 个代码/测试文件 + `docs/orchestration/deferred-minors.md` 的 M7 一节。
  **没碰** `internal/pool/quota.go`（P5-3 的活）、存储层 `internal/pool/sqlite`、卡片 frontmatter（状态由协调方改写）。

---

## 一、改了什么

### 1. `internal/imgapi/quota.go:10-31` —— 加 `RemainingKnown bool`

```go
type Quota struct {
	// Remaining 是剩余可生成次数。
	//
	// ⚠️ **这个数只有在 RemainingKnown 为 true 时才有意义** ——
	// 上游的 remaining 可能是 null(上游没报这个数),
	// 那是「未知」,不是「0 次可用」。
	// 零值 0 与 null 必须能分开:混成同一个值时,
	// 账号池会把**健康号**当成额度用完给下架(最贵的一类误判)。
	Remaining int
	// RemainingKnown 表示上游**报了** remaining 这个数。
	//
	// false = 上游没给(remaining 为 null)⇒ 额度未知,不是用完了。
	// 它与 HasLimit 是两件事:HasLimit 说「上游给了 image_gen 这一项」,
	// RemainingKnown 说「这一项里带没带着可用的次数」。
	RemainingKnown bool
	// ResetAt 是额度重置时刻(上游给的是 UTC)。
	ResetAt time.Time
	// HasLimit 表示上游给了 image_gen 这一项。
	// false = 上游没报限额(可能是不限量的套餐)。
	HasLimit bool
}
```

**为什么**：`Remaining` 是 `int`（卡片明令不许改成 `*int` —— 会牵连 `cmd/regtest/image.go:269` 的打印与既有测试），
所以「上游没报数」在类型上**只能落成零值 0**。要把它和「0 次可用」分开，
必须**另加一个维度**表达「上游到底报没报这个数」—— 这就是 `RemainingKnown`。
`HasLimit` 的语义**一个字没改**（它说的是「上游给了 `image_gen` 这一项」，
`internal/pool/imgquota` 与 `cmd/regtest` 都依赖这个含义）。

### 2. `internal/imgapi/quota.go:63-71` —— 只在真拿到数的时候才置 `RemainingKnown`

```go
		q := Quota{HasLimit: true}
		// ⚠️ **只在真拿到数的时候才置 RemainingKnown** ——
		// 上游给了 image_gen 但 remaining 为 null ⇒ 「上游没报数」,
		// 与「0 次可用」是两回事,必须能分开。
		if it.Remaining != nil {
			q.Remaining = *it.Remaining
			q.RemainingKnown = true
		}
```

**为什么**：`it.Remaining` 是 `*int`，`null` 时是 `nil` —— 这是**唯一**能分辨「没报数」的时点；
过了这一行信息就没了（`it.Remaining` 出了作用域）。所以判定必须钉在这一处。

### 3. `internal/pool/imgquota/imgquota.go:53-84` —— 桥包改判定

```go
	out := pool.QuotaInfo{ResetAt: q.ResetAt}
	// ⚠️ **两个条件缺一不可**:
	//   - HasLimit:上游给了 image_gen 这一项;
	//   - RemainingKnown:上游**报了** remaining 这个数。
	// 少任何一个都会把「额度未知」当成「额度用完」落库。
	if q.HasLimit && q.RemainingKnown {
		remaining := q.Remaining
		out.Remaining = &remaining
	}
```

**为什么**：这一行是**本卡的破口**。池侧 `internal/pool/quota.go:185` 的 `applyQuota` 判据是
「`q.Remaining == nil` ⇒ 不下架；`*q.Remaining == 0` ⇒ 下架成 `quota_exhausted`」，
而存储层 `internal/pool/sqlite` 的 `nullInt(nil)` 落 SQL NULL —— **池侧与存储层本来就是对的**。
桥包只要把「上游没报数」落成 `&0`，池侧的「nil ⇒ 不下架」守卫就永远进不去 ⇒
**健康号被当成额度用完给下架**（规格 §4.1 要求这种号停小时～天 ⇒ 本项目最贵的一类误判）。
改成 `HasLimit && RemainingKnown` 之后：
上游 `remaining: null` ⇒ 池侧 `Remaining` 是 `nil` ⇒ 落 SQL NULL ⇒ 不下架。

### 4. 测试

- `internal/imgapi/quota_test.go:70` `TestQuota_NullRemainingIsUnknownNotZero`（**新增**）
- `internal/imgapi/quota_test.go:98` `TestQuota_ZeroRemainingIsKnownZero`（**新增**）
- `internal/imgapi/quota_test.go:33-35` `TestQuota_ParsesImageGenLimit` 补 `RemainingKnown` 断言
- `internal/imgapi/quota_test.go:57-59` `TestQuota_NoImageGenLimit` 补 `RemainingKnown == false` 断言
- `internal/pool/imgquota/imgquota_test.go:133` `TestProber_NullRemainingYieldsUnknown`（**新增**）

### 5. `docs/orchestration/deferred-minors.md:106-112` —— M7 状态行

```
- **状态**：**fixed**（X-5，commit `62f34ba`）——
  `internal/imgapi.Quota` 加了 `RemainingKnown bool` 单独表达「上游有没有报 `remaining` 这个数」
  （`HasLimit` 的语义不变：它说的是「上游给了 `image_gen` 这一项」）；
  桥包 `internal/pool/imgquota.ProbeQuota` 改成 `if q.HasLimit && q.RemainingKnown` 才落 `&remaining`
  ⇒ 上游 `remaining` 为 `null` 时池侧额度字段落 NULL（未知），`applyQuota` 的「nil ⇒ 不下架」守卫得以生效，
  **健康号不会再被当成额度耗尽下架**；上游真报 `0` 时照旧落 0 ⇒ fresh 账号仍被下架成 `quota_exhausted`。
```

---

## 二、四条用例的断言清单与真实输出行

**全部离线**：HTTP 一律走 `net/http/httptest` 假服务器；假服务器返回
`{"limits_progress":[{"feature_name":"image_gen","remaining":null,...}]}`；
**没有任何测试访问 `chatgpt.com` 或其它真实域名**；凭据一律用占位值
（`test-access-token` / `quota-fixture@example.com` / `device-under-test` / `session-under-test`）。

| # | 形态 | 用例 | 断言 | 真实输出行 |
|---|---|---|---|---|
| 1 | 上游给了 `image_gen` 且 `remaining: null` | `internal/pool/imgquota/imgquota_test.go:133` `TestProber_NullRemainingYieldsUnknown` | `q.Remaining != nil` ⇒ 失败信息 `Remaining=%d,想要 nil(上游没报数 ≠ 额度用完)` | `--- PASS: TestProber_NullRemainingYieldsUnknown (0.00s)` |
| 1' | 同上（imgapi 层） | `internal/imgapi/quota_test.go:70` `TestQuota_NullRemainingIsUnknownNotZero` | `q.HasLimit == true`（语义不变）**且** `q.RemainingKnown == false` | `--- PASS: TestQuota_NullRemainingIsUnknownNotZero (0.00s)` |
| 2 | 上游给了 `image_gen` 且 `remaining: 0` | `internal/pool/imgquota/imgquota_test.go:106` `TestProber_ZeroRemainingIsZeroNotNil` | `q.Remaining != nil` 且 `*q.Remaining == 0` | `--- PASS: TestProber_ZeroRemainingIsZeroNotNil (0.00s)` |
| 2' | 同上（imgapi 层） | `internal/imgapi/quota_test.go:98` `TestQuota_ZeroRemainingIsKnownZero` | `q.HasLimit == true` 且 `q.RemainingKnown == true` 且 `q.Remaining == 0` | `--- PASS: TestQuota_ZeroRemainingIsKnownZero (0.00s)` |
| 3 | 上游**根本没给** `image_gen` 这一项 | `internal/pool/imgquota/imgquota_test.go:92` `TestProber_NoImageGenLimitYieldsUnknown` | `q.Remaining == nil`（现有行为不许变） | `--- PASS: TestProber_NoImageGenLimitYieldsUnknown (0.00s)` |
| 3' | 同上（imgapi 层） | `internal/imgapi/quota_test.go:47` `TestQuota_NoImageGenLimit` | `q.HasLimit == false` 且 `q.RemainingKnown == false` | `--- PASS: TestQuota_NoImageGenLimit (0.00s)` |
| — | 上游给了 `image_gen` 且 `remaining: 5`（回归护栏） | `internal/pool/imgquota/imgquota_test.go:62` / `internal/imgapi/quota_test.go:10` | `*q.Remaining == 5`、`ResetAt` 不截断到整秒、`RemainingKnown == true` | `--- PASS: TestProber_ReadsImageGenLimit (0.02s)`、`--- PASS: TestQuota_ParsesImageGenLimit (0.02s)` |

**全量逐条输出**（`go test ./internal/imgapi/... ./internal/pool/imgquota/... -count=1 -v` 的相关行）：

```
--- PASS: TestQuota_ParsesImageGenLimit (0.02s)
--- PASS: TestQuota_NoImageGenLimit (0.00s)
--- PASS: TestQuota_NullRemainingIsUnknownNotZero (0.00s)
--- PASS: TestQuota_ZeroRemainingIsKnownZero (0.00s)
--- PASS: TestQuota_HTTPError (0.00s)
ok  	gptrgtry/internal/imgapi	0.448s
--- PASS: TestProber_ReadsImageGenLimit (0.02s)
--- PASS: TestProber_NoImageGenLimitYieldsUnknown (0.00s)
--- PASS: TestProber_ZeroRemainingIsZeroNotNil (0.00s)
--- PASS: TestProber_NullRemainingYieldsUnknown (0.00s)
--- PASS: TestProber_HTTPErrorReturnsError (0.00s)
--- PASS: TestNewClient_UsesAccountIdentity (0.00s)
--- PASS: TestProber_UnknownTemplateErrors (0.00s)
ok  	gptrgtry/internal/pool/imgquota	0.244s
```

---

## 三、变异自证

**做法（按卡片 + brief 的纪律）**：**先提交实现**（`62f34ba`），再 `git archive HEAD` 解到**仓库外**的干净拷贝
（`D:/lingoox_workspace/_mut_x5`，**不在** `D:/lingoox_workspace/gptrgtry` 之内），
在那儿做变异 ⇒ **仓库里的代码一个字节都没被改坏**。
变异与探针都在那份拷贝上跑，**没有用** `git checkout --` / `git restore` 还原。

### 3.1 锚点（字面且唯一）

锚点原文（`internal/pool/imgquota/imgquota.go:79`，实测）：

```
	if q.HasLimit && q.RemainingKnown {
```

命中数（`grep -c -F 'if q.HasLimit && q.RemainingKnown {'`）：

```
=== 锚点命中数(变异前,应 1) ===
1
=== 锚点命中数(变异后,应 0) ===
0
```

**命中数 = 1** ⇒ 锚点唯一，可以继续。

### 3.2 变异内容

把 `if q.HasLimit && q.RemainingKnown {` 改成 `if q.HasLimit {`（去掉新增的那个判定），
变异后该片段（实测）：

```go
	out := pool.QuotaInfo{ResetAt: q.ResetAt}
	// ⚠️ **两个条件缺一不可**:
	//   - HasLimit:上游给了 image_gen 这一项;
	//   - RemainingKnown:上游**报了** remaining 这个数。
	// 少任何一个都会把「额度未知」当成「额度用完」落库。
	if q.HasLimit {
		remaining := q.Remaining
		out.Remaining = &remaining
	}
	return out, nil
}
```

### 3.3 变异必须编译得过（**编译失败 / panic = 假红，不算证据**）

```
=== go build ===
BUILD OK(编译通过)
=== go vet ===
VET OK
```

⇒ **编译通过、`vet` 通过**（不是编译失败造成的假红）。

### 3.4 红在哪个用例的哪一行

```
=== go test (变异体) ===
=== RUN   TestProber_ReadsImageGenLimit
--- PASS: TestProber_ReadsImageGenLimit (0.02s)
=== RUN   TestProber_NoImageGenLimitYieldsUnknown
--- PASS: TestProber_NoImageGenLimitYieldsUnknown (0.00s)
=== RUN   TestProber_ZeroRemainingIsZeroNotNil
--- PASS: TestProber_ZeroRemainingIsZeroNotNil (0.00s)
=== RUN   TestProber_NullRemainingYieldsUnknown
    imgquota_test.go:146: Remaining=0,想要 nil(上游没报数 ≠ 额度用完)
--- FAIL: TestProber_NullRemainingYieldsUnknown (0.00s)
=== RUN   TestProber_HTTPErrorReturnsError
--- PASS: TestProber_HTTPErrorReturnsError (0.00s)
=== RUN   TestNewClient_UsesAccountIdentity
--- PASS: TestNewClient_UsesAccountIdentity (0.00s)
=== RUN   TestProber_UnknownTemplateErrors
--- PASS: TestProber_UnknownTemplateErrors (0.00s)
FAIL
FAIL	gptrgtry/internal/pool/imgquota	0.204s
FAIL
```

- **红的用例**：`TestProber_NullRemainingYieldsUnknown`（**正是卡片点名的那条**）
- **红的行**：`internal/pool/imgquota/imgquota_test.go:146`
- **红的断言**：`q.Remaining != nil` ⇒ 报 `Remaining=0,想要 nil(上游没报数 ≠ 额度用完)`
  （变异后 `&0` 落进池侧 ⇒ 正是「健康号被当成额度用完」的那条路径）
- 其余用例**全绿** ⇒ 红是**定向**的，不是全局崩。

### 3.5 基线（变异前，同一份拷贝）

```
--- PASS: TestProber_ReadsImageGenLimit (0.02s)
--- PASS: TestProber_NoImageGenLimitYieldsUnknown (0.00s)
--- PASS: TestProber_ZeroRemainingIsZeroNotNil (0.00s)
--- PASS: TestProber_NullRemainingYieldsUnknown (0.00s)
--- PASS: TestProber_HTTPErrorReturnsError (0.00s)
--- PASS: TestNewClient_UsesAccountIdentity (0.00s)
--- PASS: TestProber_UnknownTemplateErrors (0.00s)
PASS
ok  	gptrgtry/internal/pool/imgquota	0.230s
```

⇒ 基线绿、变异红 ⇒ 这条用例**确实**咬住了那个判定。

### 3.6 还原（**逐字节**，用 pristine 副本，不碰 `git checkout` / `git restore`）

还原方式：变异前先 `cp` 出一份 pristine 副本（`pristine_imgquota.go`），变异后 `cp` 回去，再核对 sha1。

```
=== 还原后 sha1 ===
c89a9f8611bd85fea129d61612bb6d559ebcc416 *D:/lingoox_workspace/_mut_x5/internal/pool/imgquota/imgquota.go
=== pristine sha1(基准) ===
c89a9f8611bd85fea129d61612bb6d559ebcc416 *D:/lingoox_workspace/_mut_x5/pristine_imgquota.go
```

**还原后 sha1 == pristine sha1 == `c89a9f8611bd85fea129d61612bb6d559ebcc416`** ⇒ 逐字节一致。

还原后再跑一次该包：

```
ok  	gptrgtry/internal/pool/imgquota	0.232s
```

### 3.7 临时目录用完即删 + 仓库没被碰坏

```
$ ls -d D:/lingoox_workspace/_mut_x5
ls: cannot access 'D:/lingoox_workspace/_mut_x5': No such file or directory

$ git status --short          # 空
$ git log --oneline -2
ef95371 docs(orchestration): deferred-minors 的 M7 标记为 fixed(X-5)
62f34ba fix(imgapi,imgquota): 额度 remaining 的 null 与 0 必须分开

$ sha1sum internal/pool/imgquota/imgquota.go
eefce79d69b49b5978f08797a3c624f80b02f666 *internal/pool/imgquota/imgquota.go
$ git show HEAD:internal/pool/imgquota/imgquota.go | sha1sum
eefce79d69b49b5978f08797a3c624f80b02f666 *-
```

⇒ 仓库工作区**干净**（无残留临时文件），仓库内的 `imgquota.go` 与 HEAD 的 blob **sha1 一致**（未被变异污染）。
（拷贝里的 sha1 `c89a9f…` 与仓库里的 `eefce79…` 不同，是因为 `git archive` 导出的是 **LF** 版本、
而工作区是 `core.autocrlf=true` 的 **CRLF** 版本 —— 两边各自内部自洽即可。）

---

## 四、验收命令的真实输出

```
$ unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN
$ go build ./...
（无输出 = 通过）

$ go vet ./...
（无输出 = 通过）

$ go test ./internal/imgapi/... ./internal/pool/... -count=1
ok  	gptrgtry/internal/imgapi	0.339s
ok  	gptrgtry/internal/pool	5.357s
ok  	gptrgtry/internal/pool/authrefresh	0.128s
ok  	gptrgtry/internal/pool/errmap	0.506s
ok  	gptrgtry/internal/pool/imgquota	0.140s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.926s
```

全仓（额外跑的，brief 要求「完工前 `go build ./... && go vet ./... && go test ./... -count=1` 全绿」）：

```
$ go test ./... -count=1
ok  	gptrgtry/internal/control/master	3.065s
ok  	gptrgtry/internal/fingerprint	0.671s
ok  	gptrgtry/internal/gateway	0.414s
ok  	gptrgtry/internal/httpclient	0.899s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/imgapi	0.567s
ok  	gptrgtry/internal/mailbox	1.798s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.677s
ok  	gptrgtry/internal/pool	5.480s
ok  	gptrgtry/internal/pool/authrefresh	0.264s
ok  	gptrgtry/internal/pool/errmap	0.829s
ok  	gptrgtry/internal/pool/imgquota	0.288s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.681s
ok  	gptrgtry/internal/prooftoken	0.955s
ok  	gptrgtry/internal/proxy	0.327s
ok  	gptrgtry/internal/register	0.390s
ok  	gptrgtry/internal/sentinel	0.435s
ok  	gptrgtry/internal/so	0.609s
ok  	gptrgtry/internal/token	1.247s
ok  	gptrgtry/internal/totp	0.701s
ok  	gptrgtry/internal/turnstile	1.047s
ok  	gptrgtry/internal/usage	1.559s
ok  	gptrgtry/internal/util	0.587s
```

**全绿，零失败。**

`gofmt` 核对（用**索引里**的版本 —— `core.autocrlf=true` 下工作区是 CRLF、`gofmt -l` 会把 CRLF 文件全列出来，
所以按 brief 用 `git show :<file> | gofmt -d` 核对）：

```
$ for f in internal/imgapi/quota.go internal/imgapi/quota_test.go internal/pool/imgquota/imgquota.go internal/pool/imgquota/imgquota_test.go; do git show ":$f" | gofmt -d; done
（全部无输出 = 干净）
```

---

## 五、约束自查

| 约束 | 结果 |
|---|---|
| 真实凭据只走环境变量/命令行 | ✅ 全部测试用占位值（`test-access-token`、`quota-fixture@example.com`）；代码/文档/提交信息里无真实邮箱、密码、token、TOTP 密钥、代理口令 |
| 测试全部离线（`httptest` 假服务器） | ✅ 额度查询的 4 条新/改用例都走 `httptest` 假服务器；无任何真实域名访问 |
| 测试不继承 `OPENAI_*` | ✅ 每次跑测试前 `unset OPENAI_API_KEY OPENAI_ACCESS_TOKEN OPENAI_BASE_URL OPENAI_SESSION_TOKEN` |
| 不实现手机短信验证码 | ✅ 本卡不涉及 |
| 临时辅助工具用完即删、不提交 | ✅ 变异用的 `D:/lingoox_workspace/_mut_x5` 已删除；仓库里没有新增任何临时文件 |
| `core.autocrlf=true` 的 gofmt 处理 | ✅ 只在 `gofmt -d` 显示真实差异时才格式化（本次为 0 处改动，未对全仓跑 `gofmt -w`）；索引版本已逐个核对 |
| 注释与文档用中文、说「为什么」 | ✅ 新增注释均写明「为什么必须分开」「为什么两个条件缺一不可」 |
| 错误信息不回显凭据 | ✅ 本卡没新增任何错误路径；既有的 `TestProber_HTTPErrorReturnsError`（回显 Authorization 头后断言错误文本不含 token）仍绿 |
| 提交带显式 pathspec | ✅ 三次提交都用 `git commit --only -m "..." -- <路径>`；**没用** `git add -A` / `git commit -a` |
| 不碰 `internal/pool/quota.go` / 存储层 | ✅ 两个文件一个字节没动（`git show --stat` 见 §六） |
| 不改 `HasLimit` 语义 | ✅ 语义与判定位置（`it.FeatureName == "image_gen"` ⇒ `HasLimit=true`）原样保留，并有断言钉住 |
| 不把 `imgapi.Quota.Remaining` 改成 `*int` | ✅ 仍是 `int`；`cmd/regtest/image.go:269` 的打印与既有测试未受影响 |
| 不改卡片 frontmatter | ✅ `docs/orchestration/tasks/X-5.md` 一个字节没动（状态由协调方改写） |

### ⚠️ 提交时索引里压着**别的执行者**的文件（P5-3 修复轮）

本卡提交期间，索引里出现了 **`internal/pool/maintenance_test.go`（+152 行）的暂存改动** —— 那是 P5-3 执行者的活。

- **我一个字节都没碰它**，也**没有**把它带进任何提交：
  `git show --stat` 三个提交分别是 4 / 1 / 1 个文件，**没有** `internal/pool/**`；
- 提交后 `git status --short` 仍显示 `M  internal/pool/maintenance_test.go`（暂存态，未提交）⇒ **原样留给对方**；
- 带着这份改动重跑验收仍然全绿：

```
$ go build ./...   # BUILD OK
$ go vet ./...     # VET OK
$ go test ./internal/imgapi/... ./internal/pool/... -count=1
ok  	gptrgtry/internal/imgapi	0.354s
ok  	gptrgtry/internal/pool	5.211s
ok  	gptrgtry/internal/pool/authrefresh	0.141s
ok  	gptrgtry/internal/pool/errmap	0.542s
ok  	gptrgtry/internal/pool/imgquota	0.150s
?   	gptrgtry/internal/pool/pooltest	[no test files]
ok  	gptrgtry/internal/pool/sqlite	3.649s
```

### ⚠️ 另一个执行者（P5-3）在本卡提交期间动过 HEAD —— 我的**代码与账本提交没受影响**

- reflog 里出现 `reset: moving to ef95371`（P5-3 执行者把自己 amend 过的提交撤下来时顺手做的），
  那次 reset **把我最早那一次「报告文件」的提交（`eee8fc9`）从分支上摘掉了**；
- **内容没丢**：报告文件的工作区副本还在，被后续提交重新提交为 `555e769`（445 行，内容完整，已核对章节齐全）；
- **我的两个实质性提交 `62f34ba`（代码与测试）与 `ef95371`（M7 账本）始终在分支上**，没被任何 reset 摘掉；
- 本卡全程用 `git commit --only -- <显式路径>` ⇒ **任何别人的暂存内容都不可能被我带进提交**
  （三个提交 `git show --stat` 分别只含 4 / 1 / 1 个文件，无 `internal/pool/**`）。

---

## 六、提交内容

```
$ git show --stat 62f34ba
 internal/imgapi/quota.go                | 16 ++++++++
 internal/imgapi/quota_test.go           | 66 +++++++++++++++++++++++++++++++++
 internal/pool/imgquota/imgquota.go      | 11 +++++-
 internal/pool/imgquota/imgquota_test.go | 24 ++++++++++++++
 4 files changed, 116 insertions(+), 1 deletion(-)

$ git show --stat ef95371
 docs/orchestration/deferred-minors.md | 6 +++++-
 1 file changed, 6 insertions(+), 1 deletion(-)
```

本报告文件本身另有一次提交（标题 `docs(orchestration): X-5 报告(额度 remaining 的 null 与 0 分开)`，
只带 `docs/orchestration/reports/X-5-report.md` 一个文件），
以及一次同标题的补记提交（补 §五 末尾「索引里压着别的执行者的文件」那一节）。
两次都只用 `git commit --only -- <单个路径>`，**没带**任何 `internal/pool/**`。

---

## 七、顾虑

1. **`cmd/regtest/image.go:269` 的打印仍会显示 `remaining=0`（未修，但也不该由本卡修）**
   —— 那里打的是 `quota.Remaining`（`int`），上游 `remaining: null` 时它打出来是 `0`，
   与「真 0」在**人眼**上分不开。卡片明令「不要把 `Remaining` 改成 `*int`」（会牵连这个打印与既有测试），
   所以本卡**没有**动它。
   ⇒ 这是**人读的口径**问题，不是**池侧落库**问题（池侧已修好，见 §一3）。
   如果希望 CLI 也不误报，可以另开一条 Minor：在 `cmd/regtest/image.go` 的打印里加上
   `quota.RemainingKnown` 的判断（例如 `remaining=unknown`）。**本卡没做**，因为它不在交付物里，
   且改它会牵扯该文件既有测试。
   ⇒ 建议协调方记一条 Minor。

2. **`imgapi.Quota` 是公开 struct，新增字段对外部构造者不兼容**
   —— 若将来有人手搓 `imgapi.Quota{Remaining: 5}`，`RemainingKnown` 会是 `false` ⇒ 桥包会当成「未知」而不落额度。
   目前全仓构造 `imgapi.Quota` 的地方**只有** `internal/imgapi/quota.go:64` 一处（`grep` 确认），
   所以风险为零；但这是「零值语义」类的坑，值得在合入后的整枝评审里瞄一眼。

3. **`RemainingKnown` 与 `HasLimit` 语义相邻，容易被后人合并**
   —— 两个字段讲的是两件事（「给了这一项」vs「这一项带没带着次数」）。
   已在两处注释里写明区别，但**没有**做「合并成一个字段」的判断 —— 卡片明令不改 `HasLimit` 语义。

4. **`internal/pool/quota.go` 的 `applyQuota` 未复核改动后的端到端效果**
   —— 卡片不许碰它，且它本来就对（`nil` ⇒ 不下架；`0` ⇒ 下架 fresh）。
   本卡的验证止于「池侧 `QuotaInfo.Remaining` 是不是 `nil`」这一层，
   「`nil` 落成 SQL NULL 且不下架」那一段由 `internal/pool/sqlite` 与 `internal/pool` 的既有测试覆盖（本次全绿）。
   ⇒ **没有**新增一条从 `Prober` 一路到「账号被下架」的端到端集成测试；
   若协调方想要更强的钉子，可另开一卡在 `internal/pool` 的测试里做（需要 `internal/pool` 依赖 `internal/pool/imgquota` ⇒ 方向反了 ⇒ 要绕）。

5. **变异自证只在 `internal/pool/imgquota` 这一层做的**
   —— 卡片要求的正是这一层。若把变异往上推到「把 `imgapi` 的 `RemainingKnown` 赋值去掉」，
   红的会是 `imgapi` 层的 `TestQuota_NullRemainingIsUnknownNotZero`（也能证），但卡片指定的是去掉**桥包**的判定 ⇒ 以卡片为准。
