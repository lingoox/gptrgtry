# P2-2 实现报告 —— 指纹「同一份」喂两处（prooftoken + turnstile）

- 卡片：`docs/orchestration/tasks/P2-2.md`
- 依赖：P2-1（`internal/browserfp` 模板库，12 条模板）
- 分支：`worktree-feature+p2-imgapi-fingerprint-templates`

---

## 1. 做了什么

### 1.1 `internal/prooftoken/prooftoken.go`

| 改动 | 为什么 |
|---|---|
| `Config` 新增 `Platform string` / `JSHeapSizeLimit int64` | 之前这两个值写死在 `buildConfig` 里（`"Win32"` / `4294967296`），按模板构造时没法覆盖；Mac 模板会算出 Win32 的堆上限和平台。 |
| 新增常量 `defaultSentinelSV` / `defaultPlatform` / `defaultJSHeapSizeLimit` | 把「写死」从 `buildConfig` 挪到 `Config`，注册流程的既有行为（Win32 + 4GB + `20260423af3c`）**一点没变**。 |
| `NewConfig` 加 nil 保护（`browserfp.Get()` 为 nil 时 `EnsureInit()` 一次） | 之前全局画像没初始化时 `NewConfig` 直接解引用 nil → panic。`EnsureInit` 只在「还没有」时补一次，不会换掉已有画像。 |
| 新增 `NewConfigForTemplate(tpl browserfp.Template, deviceID string) *Config` | 卡片要求的新入口：**不读全局画像**，device id 由调用方给（账号级唯一），UA / 时区 / 语言 / 屏幕 / 并发数 / BuildID / Platform / JSHeapSizeLimit 全部来自模板。chatgpt.com 域约定：`SessionID` 留空（25 字段 [14] 退回 DeviceID）、`SearchKeys` 留空、`NullBuildID=false`。 |
| `buildConfig` 改读 `c.Platform` / `c.JSHeapSizeLimit`，并在开头兜底零值 | 直接 `&prooftoken.Config{...}` 的调用方（目前是 `internal/sentinel/client.go:249`）不会因为新增字段而写出 0 值指纹；兜底值就是注册流程一直在用的 Win32 + 4GB，既有行为保持不变。 |

### 1.2 `internal/turnstile/turnstile.go`

| 改动 | 为什么 |
|---|---|
| `turnstileSolver` 新增 `fp *browserfp.Profile` | window mock 描述的浏览器必须和同一请求里 25 字段描述的是同一台设备；全局画像是进程级共享的，多账号并发时两个号会共用一份画像。 |
| `SolveDX` 变成薄封装，新增 `SolveDXWith(requirementsToken, dx string, p *browserfp.Profile)` 和 `newSolver(...)` | `p == nil` 时退回全局画像（等价于旧 `SolveDX`）。画像在 **solver 构造时定格**，之后全局画像怎么变都不影响这次求解。 |
| `buildWindow` 里的 `devicePixelRatio` 从 `browserfp.Get()` 改成 `s.fp` | 卡片点名的 3 处全局画像读取之一。 |
| `deriveBrowserHints` 签名改成 `(ua, platform, vendor string, fp *browserfp.Profile)`，函数体不再读全局 | 卡片点名的 3 处之一。 |
| 嵌套挑战 opcode（`initRuntime` 里 register 0）从 `SolveDX(...)` 改成 `SolveDXWith(..., s.fp)` | **卡片漏掉的第 4 处**：嵌套挑战是同一次求解里的第二层 window mock，原来它经由包级 `SolveDX` 又回到全局画像 —— 显式画像的路径上会出现「外层用模板、内层用全局」的分裂。 |
| 新增 `defaultWebGLVendor` / `defaultWebGLRenderer` 兜底常量 | 画像缺失时 WebGL 信息会退化成空串；真实 Chrome 一定报得出 vendor，空串反而更像伪造的自动化。取值与 `browserfp` 模板 1（Windows/Intel）一致。 |

改完之后，`internal/turnstile/turnstile.go` 里读全局画像的地方只剩 `newSolver` 内部的兜底（显式传 `nil` 时的合法回退）。

### 1.3 测试

- `internal/prooftoken/prooftoken_test.go`（追加）：`TestNewConfigForTemplate_UsesTemplateValues`、`TestNewConfigForTemplate_TokenCarriesDeviceID`、`TestNewConfigForTemplate_MacTemplateKeepsItsPlatform`、`TestNewConfigForTemplate_SameTemplateSameIdentity`、`TestNewConfig_NoGlobalProfileDoesNotPanic`、`TestBuildConfig_ZeroValueFallsBackToDefaults`。
  （卡片说这两个测试文件「新建」，实际仓库里已存在同名的旧测试文件 —— 本次是**追加**，没有覆盖既有测试。）
- `internal/turnstile/turnstile_test.go`（追加）：`TestDeriveBrowserHints_UsesGivenProfile`、`TestDeriveBrowserHints_NilProfileDoesNotPanic`、`TestNewSolver_KeepsGivenProfile`、`TestNewSolver_NilProfileFallsBackToGlobal` + 辅助函数 `fakeRequirementsToken`。

全部离线，没有任何真实域名 / 凭据；占位值统一用 `device-under-test` / `SENTINEL-*`。

---

## 2. 测试证据（真实输出）

### 2.1 TDD：先写测试，确认失败

```
$ go test ./internal/prooftoken/ ./internal/turnstile/ -count=1
# gptrgtry/internal/prooftoken [gptrgtry/internal/prooftoken.test]
internal\prooftoken\prooftoken_test.go:216:7: undefined: NewConfigForTemplate
internal\prooftoken\prooftoken_test.go:341:17: c.Platform undefined (type *Config has no field or method Platform)
internal\prooftoken\prooftoken_test.go:341:19: undefined: defaultPlatform
internal\prooftoken\prooftoken_test.go:344:17: c.JSHeapSizeLimit undefined (type *Config has no field or method JSHeapSizeLimit)
internal\prooftoken\prooftoken_test.go:344:49: too many errors
FAIL	gptrgtry/internal/prooftoken [build failed]
# gptrgtry/internal/turnstile [gptrgtry/internal/turnstile.test]
internal\turnstile\turnstile_test.go:775:58: too many arguments in call to deriveBrowserHints
	have (string, string, string, *browserfp.Profile)
	want (string, string, string)
internal\turnstile\turnstile_test.go:802:17: undefined: newSolver
internal\turnstile\turnstile_test.go:830:20: undefined: prooftoken.NewConfigForTemplate
FAIL	gptrgtry/internal/turnstile [build failed]
FAIL
```

### 2.2 实现后：本卡验收命令

```
$ go test ./internal/prooftoken/ ./internal/turnstile/ ./internal/browserfp/ -count=1
ok  	gptrgtry/internal/prooftoken	0.863s
ok  	gptrgtry/internal/turnstile	0.899s
ok  	gptrgtry/internal/browserfp	0.503s
```

新加的用例逐条：

```
$ go test ./internal/turnstile/ -count=1 -v -run "DeriveBrowserHints|NewSolver"
=== RUN   TestDeriveBrowserHints_UsesGivenProfile
--- PASS: TestDeriveBrowserHints_UsesGivenProfile (0.00s)
=== RUN   TestDeriveBrowserHints_NilProfileDoesNotPanic
--- PASS: TestDeriveBrowserHints_NilProfileDoesNotPanic (0.00s)
=== RUN   TestNewSolver_KeepsGivenProfile
--- PASS: TestNewSolver_KeepsGivenProfile (0.00s)
=== RUN   TestNewSolver_NilProfileFallsBackToGlobal
--- PASS: TestNewSolver_NilProfileFallsBackToGlobal (0.00s)
PASS
ok  	gptrgtry/internal/turnstile	0.961s
```

```
$ go test ./internal/prooftoken/ -count=1 -v
--- PASS: TestNewConfigForTemplate_UsesTemplateValues (0.00s)
--- PASS: TestNewConfigForTemplate_TokenCarriesDeviceID (0.00s)
--- PASS: TestNewConfigForTemplate_MacTemplateKeepsItsPlatform (0.00s)
--- PASS: TestNewConfigForTemplate_SameTemplateSameIdentity (0.00s)
--- PASS: TestNewConfig_NoGlobalProfileDoesNotPanic (0.00s)
--- PASS: TestBuildConfig_ZeroValueFallsBackToDefaults (0.00s)
PASS
ok  	gptrgtry/internal/prooftoken	0.879s
```

### 2.3 全仓库验证

```
$ go build ./... && go vet ./... && go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.287s
ok  	gptrgtry/internal/auth	0.188s
ok  	gptrgtry/internal/browserfp	0.538s
ok  	gptrgtry/internal/fingerprint	0.433s
ok  	gptrgtry/internal/httpclient	0.727s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/mailbox	1.583s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.445s
ok  	gptrgtry/internal/prooftoken	0.744s
ok  	gptrgtry/internal/proxy	0.198s
ok  	gptrgtry/internal/register	0.264s
ok  	gptrgtry/internal/sentinel	0.298s
ok  	gptrgtry/internal/so	0.526s
ok  	gptrgtry/internal/totp	0.423s
ok  	gptrgtry/internal/turnstile	0.982s
ok  	gptrgtry/internal/util	0.590s
```

`go build` / `go vet` 无输出（通过）。

### 2.4 抗抖动

```
$ go test ./internal/turnstile/ ./internal/prooftoken/ -count=5
ok  	gptrgtry/internal/turnstile	1.050s
ok  	gptrgtry/internal/prooftoken	0.671s
```

### 2.5 格式

工作区是 CRLF（`core.autocrlf=true`），`gofmt -d` 对 CRLF 文件会把整份文件列成 diff。把四个改动文件转成 LF 后再检查，**没有任何真实格式差异**，所以没有跑 `gofmt -w`（避免污染无关文件的行尾）：

```
$ for f in <四个改动文件>; do tr -d '\r' < "$f" > /tmp/fmtchk/...; done
$ gofmt -l /tmp/fmtchk/
(无输出)
$ gofmt -d /tmp/fmtchk/
(无输出)
```

---

## 3. 与卡片的偏差

卡片里有四处规格与源码实际形状对不上，下面逐条说明「卡片写的 / 实际做的 / 为什么」。

### 3.1 `TestNewConfigForTemplate_TokenCarriesDeviceID`：卡片断言在 token 串里找 device id（做不到）

- 卡片原文：`if !strings.Contains(tok, device) { t.Error("requirements token 里没有 device id —— [14] 没写进去") }`
- 实际：25 字段是 **JSON 序列化后再 base64** 的，device id 在 base64 里，**明文子串查不到**。这条断言按原样写必然失败。
- 改成：先 `base64.StdEncoding.DecodeString` 解出 JSON，再断言 `fields[14] == device`（顺带断言字段数是 25）。语义更强，也仍然守住「[14] 必须是传入的 device id」这个意图。

### 3.2 `TestNewConfigForTemplate_MacTemplateKeepsItsPlatform`：卡片断言 token 里能看到 `MacIntel`（做不到）

- 卡片原文：解 base64 后断言 `strings.Contains(decoded, "MacIntel")`，并且卡片注释说「25 字段的 platform 落在哪个下标由 `fingerprint.Build25` 决定」。
- 实际：**`fingerprint.Build25` 根本不产出 platform 字段** —— `internal/fingerprint/fingerprint.go:99-102` 取了 `opts.Platform`，但第 190 行直接 `_ = platform` 丢掉了。25 个下标里没有 platform（0=屏幕和, 1=Date, 2=heap, 4=UA, 6=buildID, 7/8=语言, 14=device, 16=并发数 …）。所以 token 里既不会出现 `MacIntel`，也不会出现 `Win32`。
- 改成：断言 `c.Platform == "MacIntel"`（这才是本卡真正要保证的东西：Config 不再被写死成 Win32），token 层面改断言「用的是模板的 Mac UA（`Macintosh`）且不出现 `Win32`」。
- 注意：**没有去改 `internal/fingerprint`** —— 往 25 字段里加一个 platform 会改变上送格式、会让 `internal/turnstile` 的真实抓包 golden 回归失效，而且指纹包不在本卡边界内。这是一个独立的产品决策，建议单独开卡（见「顾虑」）。

### 3.3 `TestDeriveBrowserHints_NilProfileDoesNotPanic`：卡片的实现与自己的断言互相矛盾

- 卡片断言：`hints.webGLVendor == ""` 时报错「降级时 webGLVendor 不该是空串」。
- 卡片给的实现：nil → `fp = &browserfp.Profile{}` → `webGLVendor` 就是空串。
- 两者同时成立不可能。按断言的意图（降级不能产出「空 GPU 信息」这种更像自动化的特征）实现：新增 `defaultWebGLVendor` / `defaultWebGLRenderer` 兜底，取值与模板 1 一致。卡片的测试用例**逐字保留**，实现比卡片多了一个兜底分支。

### 3.4 卡片说两个测试文件「新建」，实际已存在

`internal/prooftoken/prooftoken_test.go`（202 行）和 `internal/turnstile/turnstile_test.go`（756 行）在本次开工前就已存在（来自更早的 commit）。本次是**追加**新用例，没有覆盖、重排既有测试。

### 3.5 卡片漏掉的一处全局画像读取（已补）

卡片说「turnstile 有 3 处全局画像读取要改成显式传入」，实际是 4 处 —— 除了 `SolveDX` 入口的 `EnsureInit`、`buildWindow` 的 `browserfp.Get()`（DPR）、`deriveBrowserHints` 的 `browserfp.Get()`（WebGL），还有 `initRuntime` 里嵌套挑战 opcode 调用的**包级 `SolveDX`**，它会绕回全局画像。已改成 `SolveDXWith(..., s.fp)`。

---

## 4. 顾虑 / 下一个任务要注意

1. **`internal/fingerprint.Build25` 丢弃 `Options.Platform`**（`_ = platform`）。本卡把 platform 一路从模板传到了 `Config` 和 `fingerprint.Options`，但**终点仍然把它扔了**。也就是说「Mac 模板算出 Win32 指纹」这个问题在 25 字段层面**还没真正修好** —— 现在只是把数据准备好了。要修得动 `internal/fingerprint`（不在本卡边界）并接受 25 字段格式变化。**建议在 P2-3/P2-4 里显式处理，或单开一张卡。**
2. **turnstile 的 window mock 里 `platform` 和 `vendor` 仍然是写死的**（`buildWindow` 里 `platform := "Win32"`、`vendor := "Google Inc."`），client hints 的 `platformName` 因此恒为 `"Windows"`。结果：Mac / Linux 模板的 **UA 是 Mac/Linux、`navigator.platform` 却报 Win32** —— 同一台「设备」内部自相矛盾。本卡没动它，因为：`deriveBrowserHints` 只认 `"Win32"`，改成按模板推导要同时改 platformName/platformVersion/architecture 的推导；而 `SolveDX` 走全局画像时 `browserfp.Generate()` 的 platform 是**随机**的，一改就会让 `internal/turnstile` 的真实抓包 golden 前缀随随机值漂移，直接打破 `TestSolveDX_RealCaptureFixture`。**建议：显式画像路径（`SolveDXWith`）用模板的 platform/vendor，全局回退路径保持 Win32，并同步更新 golden —— 需要一张单独的卡。**
3. **调用方还没接上**：`internal/sentinel/client.go:188` 仍在用包级 `turnstile.SolveDX`（全局画像），`internal/sentinel/client.go:249` 仍手搓 `prooftoken.Config`（没有 Platform/JSHeapSizeLimit，走零值兜底 = Win32 + 4GB）。`internal/sentinel` 不在本卡边界，所以没动。**下一个任务（把模板落到账号表上、跑真实链路）必须把这两处改成 `SolveDXWith` + `NewConfigForTemplate`，否则「同一份画像」在真实链路上还不成立。**
4. **`newSolver` 的 `dx` 参数目前没被使用**（按卡片签名保留）。将来若要在 solver 里缓存 dx（例如做重试/复用）再接上。
5. **画像是在 solver 构造时定格的**（`newSolver` 里 `p` 指针快照）。全局画像路径下如果调用方在求解过程中调 `browserfp.Init()`（它会**换掉**全局画像），已构造的 solver 仍指向旧画像 —— 这是有意的（保证同一次请求里两处一致），但语义上和「活画像」不同，接线时别搞混。
6. **兜底常量的取值**（`defaultWebGLVendor` / `defaultWebGLRenderer`）是「Windows + Intel UHD 630」，和 `browserfp` 模板 1 对齐。真实浏览器没有「没有 WebGL vendor」的情况，所以这个兜底只是防御性的，正常链路不会走到。

---

# 修复轮 1（代码评审反馈）

评审结论：**spec 符合性 ✅**，1 条 Important + 7 条 Minor。本轮把下面每一条都处理了，
并按评审给出的前提更正了我上一轮报告里的一个错误结论。

## 0. 先更正上一轮报告的一个错误结论

上一轮我在「顾虑 2」里写：改 platform/vendor 会让真实抓包的 golden 断言漂移，
所以不敢动。**这个结论是错的**（评审已在副本上实测：platform 改成 MacIntel /
vendor 改成 Apple / platform 取随机全局画像，golden 都 5/5 PASS）——
原因是 golden 只断言 **token 前缀 + 解码长度区间**，platform / vendor 落在
token 尾部「被采集字段」区，不在断言范围内。

本轮据此把 window mock 的 platform / vendor 改成按画像走，**golden 断言一个字没动**，
`TestSolveDX_RealCaptureFixture` 依然 PASS。

## 1. Important：窗口 mock 的 platform / vendor 写死

**改前**（`internal/turnstile/turnstile.go`）：

```go
vendor := "Google Inc."
platform := "Win32"
```

**改后**：

- `turnstileSolver` 新增 `platform string` 字段，在 `newSolver` 里定下来：
  - **显式画像路径**：`platform = p.Platform`（空则回落 `"Win32"`）；
  - **全局回退路径**（`p == nil`）：固定 `"Win32"` —— 全局画像的 platform 是随机的，
    配注册流的 Windows UA 只会制造矛盾。
- `vendor` 固定 `chromeVendor = "Google Inc."`。

⚠️ **刻意没有用 `browserfp.VendorForPlatform`**：它在 `MacIntel` 上返回
`"Apple Computer, Inc."`，那是 **Safari** 的 `navigator.vendor`；Chrome 在 macOS 上
仍然是 `"Google Inc."`。用它会给 Mac 模板引入一个新的矛盾。代码里写了注释警示。

**为什么平台要单独存一个字段、而不是每次从画像反推**：嵌套挑战（见 §3）要用
**同一个**平台，而全局回退路径的画像平台是随机的 —— 反推会得到随机平台。
所以平台在 solver 构造时定死，嵌套求解直接继承。

## 2. Important：client hints 按 platform 推导

`deriveBrowserHints` 原来只认 `"Win32"`，其余一律 Windows。现在按平台分支：

| platform | platformName | platformVersion | architecture |
|---|---|---|---|
| `Win32`（及未知平台） | `Windows` | `10.0.0` | ~~`x86_64`~~ → **`x86`**（见修复轮 2） |
| `MacIntel` | `macOS` | 从 UA 的 `Mac OS X 10_15_7` 取 → `10.15.7` | ~~`x86_64`~~ → **`arm`**（见修复轮 2） |
| `Linux *` | `Linux` | `""`（真实 Chrome 在 Linux 上报空） | ~~`x86_64`~~ → **`x86`**（见修复轮 2） |

新增辅助函数 `macOSVersionFromUA(ua)`（`Mac OS X 10_15_7` → `10.15.7`）。

**架构为什么固定 ~~`x86_64`~~**：（修复轮 1 的原文，**已作废**）
Chrome 的 UA 出于兼容性，在 Apple Silicon 上也写 `Intel Mac OS X`，
从 UA 判断不出真实架构 —— 只能取与 UA 一致的 `x86_64`。
代码注释里写明了这个取舍。

> **修复轮 2 的更正**：`Sec-CH-UA-Architecture` 的合法取值只有 `x86` / `arm`，
> **没有 `x86_64`**。Win32 / Linux → `x86`；MacIntel → `arm`
> （Chrome 在 Apple Silicon 上 `navigator.platform` 仍报 `MacIntel`、
> `Sec-CH-UA-Architecture` 报 `arm`，两者不矛盾）。
> 取 `arm` 的依据是模板机型：模板库里 3 条 Mac 的 WebGL 都是
> `ANGLE (Apple, ANGLE Metal Renderer: Apple M2 / M3 / M1)`，即 Apple Silicon。
> 这是**自洽的近似**，不是真机原样（真机的 `platformVersion` 是真实 OS 版本，
> UA 冻结在 10_15_7 而 client hints 不冻结）。

## 3. Minor：嵌套挑战（opcode 0）要用同一个画像 **和** 同一个平台

原来（上一轮我改的）：`SolveDXWith(key, dx, s.fp)`。这版把「平台」也带上了：

```go
// solveNested 解嵌套挑战(VM 里 register 0 的出口)。
func (s *turnstileSolver) solveNested(requirementsToken, dx string) (string, error) {
	solver, err := newSolverWith(requirementsToken, dx, s.fp, s.platform)
	...
}
```

`newSolver` 拆成了两个：`newSolver`（对外，决定平台）+ `newSolverWith`（平台由调用方给定，
供嵌套挑战继承）。

## 4. Minor：WebGL 空值兜底按 platform 选

新增 `defaultWebGLForPlatform(platform)`：

- `MacIntel` → `Google Inc. (Apple)` / `ANGLE (Apple, ANGLE Metal Renderer: Apple M2, Unspecified Version)`
- `Linux *` → `Google Inc. (Intel)` / `ANGLE (Intel, Mesa Intel(R) HD Graphics 630 (KBL GT2), OpenGL 4.6)`
- 其它 → `Google Inc. (Intel)` / `ANGLE (Intel, Intel(R) UHD Graphics 630 (0x00003E9B) Direct3D11 vs_5_0 ps_5_0, D3D11)`

取值都取自 `internal/browserfp` 的真实 GPU 池，不是手写。

## 5. Minor：`buildConfig` 不再改 receiver

上一轮 `buildConfig` 会写 `c.Platform` / `c.JSHeapSizeLimit`（改调用方持有的结构体）。
现在改成两个不改状态的辅助方法：

```go
func (c *Config) effectivePlatform() string        // 空 → defaultPlatform
func (c *Config) effectiveJSHeapSizeLimit() int64   // 0 → defaultJSHeapSizeLimit
```

`buildConfig` 只读不写。测试断言 buildConfig 之后 `c.Platform` 仍是 `""`、
`c.JSHeapSizeLimit` 仍是 `0`。

## 6. Minor：`newSolver` 在显式画像路径不碰全局单例

```go
explicit := p != nil
if p == nil {
    browserfp.EnsureInit()   // 只有全局回退路径才碰全局画像
    p = browserfp.Get()
}
```

显式画像路径现在完全不读/不初始化全局画像。

## 7. Minor：补测试

| 测试 | 断言什么 |
|---|---|
| `TestBuildWindow_DevicePixelRatioFromExplicitProfile` | window mock 的 `devicePixelRatio` 取自显式画像（用 `3.5` 这个全局池里没有的值做哨兵） |
| `TestNestedChallenge_UsesSameProfile` | **用 VM 字节码真的走一遍嵌套路径**：嵌套挑战读嵌套 window mock 的 `devicePixelRatio`，只有嵌套求解器用了同一份画像才会等于哨兵值 `3.5` |
| `TestNewConfigForTemplate_TokenIdentityStableAcrossRuns` | 卡片「结果」的直接断言：同一账号两次产出的 token，**身份字段**（[0][2][4][6][7][8][14][16]）完全一样（时间/随机探测键不比） |
| `TestBuildWindow_ExplicitMacProfileReportsMac` | 显式 Mac 画像：`navigator.platform == "MacIntel"`、`userAgentData.platform == "macOS"`、高熵值 `platformVersion == "10.15.7"`、~~`architecture == "x86_64"`~~ → **`architecture == "arm"`**（修复轮 2 改）、`vendor == "Google Inc."` |
| `TestBuildWindow_GlobalFallbackStaysWindows` | 全局回退路径仍是 `Win32` / `Windows`（守住 golden 的前提） |
| `TestBuildWindow_ProbeKeyDoesNotNukeCoreObjects` | 见 §8（这条是本轮顺带发现的一个真 bug 的回归测试） |
| `TestNewConfigForTemplate_EmptyDeviceIDFallsBackToNonEmpty` | 空 device id 必须兜底成非空（25 字段 [14] 不能是空的） |
| `TestBuildConfig_ZeroValueFallsBackToDefaults`（改写） | 零值兜底 + **buildConfig 不改调用方的 Config** |

**嵌套挑战测试的构造**（VM 字节码，寄存器号是 VM 语义，见 `initRuntime`）：

```
嵌套: [2, 21, "devicePixelRatio"]  reg21 = "devicePixelRatio"
      [6, 40, 10, 21]              reg40 = window.devicePixelRatio
      [2, 42, 3.5]                 reg42 = 3.5
      [20, 40, 42, 3, "MATCH"]     相等 → 调成功寄存器("MATCH")
外层: [2, 50, <嵌套 dx>]           reg50 = 嵌套 dx
      [17, 51, 0, 50]              reg51 = 嵌套解出来的 token
      [2, 52, <base64("MATCH")>]   reg52 = 期望值
      [20, 51, 52, 3]              相等 → 调成功寄存器
```

（内层寄存器 40/42、外层 50/51/52 都避开了 0..30 —— 那里放的是 VM 的 opcode 函数。
踩过坑：第一次把值写进了寄存器 20，结果 20 是 `ifEqual` 的 opcode，
被覆盖成数值后报 `vm opcode not callable: 20`。）

**这条测试有牙**：把 `solveNested` 临时改成用全局画像后，测试立刻失败：

```
$ go test ./internal/turnstile/ -run TestNestedChallenge_UsesSameProfile -v
    turnstile_test.go:992: 嵌套挑战没能用同一份画像解开:turnstile vm unresolved after 4 steps
--- FAIL: TestNestedChallenge_UsesSameProfile (0.00s)
```

（`3.5` 这个哨兵值是必需的：全局画像的 `devicePixelRatio` 池是
1.0/1.25/1.5/2.0/2.5/3.0，没有 3.5，所以「用错画像」一定测得出来。）

## 8. 顺带发现并修掉的一个真 bug（不在评审清单里）

新测试偶发失败（`-count=5` 大约每 20 次挂一次），查出来是**既有代码**的问题：

```go
window[windowProbe] = nil        // ← 无条件
document[documentProbe] = nil
```

`windowProbe` / `documentProbe` 是 requirements token 里带出来的随机属性名，
而 `browserfp` 的属性名池里**混着核心对象的名字**（`navigator`、`document`、
`screen`、`body`、`documentElement` …）。探测键正好是 `navigator` 时，
窗口 mock 自己的 `navigator` 被抹成 nil —— VM 采集到的 navigator 属性全是
undefined，**挑战必然失败**（概率约 1/60）。

修法：核心对象只登记键顺序，不覆盖值。

```go
if !isCoreWindowObject(windowProbe) { window[windowProbe] = nil }
if !isCoreDocumentObject(documentProbe) { document[documentProbe] = nil }
```

**既有行为保持不变**：真实抓包样本的探测键是 `btoa`（不是核心对象），仍然被写成
nil —— `TestBuildWindow_UsesRequirementsProfile` 断言的正是这一点，**没有改动**，
golden 也不受影响。

回归测试 `TestBuildWindow_ProbeKeyDoesNotNukeCoreObjects` 把探测键改写成
`navigator` / `body`（改写 25 字段的 [12] / [11]），断言核心对象还在。
把保护去掉后测试立刻失败：

```
    turnstile_test.go:958: window.navigator = <nil>(<nil>),想要 map[string]any
--- FAIL: TestBuildWindow_ProbeKeyDoesNotNukeCoreObjects (0.00s)
```

## 9. Minor：更新过时的包注释

`internal/turnstile/turnstile_test.go` 顶部原来写着「deriveBrowserHints 直接读
fp.WebGLUnmaskedVendor，画像没初始化时会 nil panic」—— 现在不成立了，已改成
描述「画像由 solver 显式持有 / 显式画像走 SolveDXWith / 全局回退走 SolveDX(nil)」。
同时删掉了「嵌套求解路径没有被覆盖」那句（现在有 `TestNestedChallenge_UsesSameProfile` 覆盖了）。

## 10. 本轮测试证据（真实输出）

```
$ go build ./... && go vet ./... && go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.261s
ok  	gptrgtry/internal/auth	0.212s
ok  	gptrgtry/internal/browserfp	0.528s
ok  	gptrgtry/internal/fingerprint	0.515s
ok  	gptrgtry/internal/httpclient	0.760s
?   	gptrgtry/internal/httpclient/bogdanfinn	[no test files]
ok  	gptrgtry/internal/mailbox	1.579s
?   	gptrgtry/internal/mailbox/mailclient	[no test files]
ok  	gptrgtry/internal/pkce	0.486s
ok  	gptrgtry/internal/prooftoken	0.834s
ok  	gptrgtry/internal/proxy	0.219s
ok  	gptrgtry/internal/register	0.264s
ok  	gptrgtry/internal/sentinel	0.334s
ok  	gptrgtry/internal/so	0.549s
ok  	gptrgtry/internal/totp	0.486s
ok  	gptrgtry/internal/turnstile	1.009s
ok  	gptrgtry/internal/util	0.616s
```

新加/改写的用例逐条：

```
$ go test ./internal/prooftoken/ ./internal/turnstile/ -count=1 -v | grep -E "^--- (PASS|FAIL)"
--- PASS: TestNewConfigForTemplate_UsesTemplateValues
--- PASS: TestNewConfigForTemplate_TokenCarriesDeviceID
--- PASS: TestNewConfigForTemplate_MacTemplateKeepsItsPlatform
--- PASS: TestNewConfigForTemplate_SameTemplateSameIdentity
--- PASS: TestNewConfigForTemplate_EmptyDeviceIDFallsBackToNonEmpty
--- PASS: TestNewConfigForTemplate_TokenIdentityStableAcrossRuns
--- PASS: TestNewConfig_NoGlobalProfileDoesNotPanic
--- PASS: TestBuildConfig_ZeroValueFallsBackToDefaults
--- PASS: TestDeriveBrowserHints_UsesGivenProfile
--- PASS: TestDeriveBrowserHints_NilProfileDoesNotPanic
--- PASS: TestNewSolver_KeepsGivenProfile
--- PASS: TestNewSolver_NilProfileFallsBackToGlobal
--- PASS: TestBuildWindow_DevicePixelRatioFromExplicitProfile
--- PASS: TestBuildWindow_ExplicitMacProfileReportsMac
--- PASS: TestBuildWindow_GlobalFallbackStaysWindows
--- PASS: TestBuildWindow_ProbeKeyDoesNotNukeCoreObjects
--- PASS: TestNestedChallenge_UsesSameProfile
--- PASS: TestSolveDX_RealCaptureFixture        ← golden 没动,依然 PASS
```

抗抖动（`-count=5` 连跑 8 轮 = 40 次）：

```
$ for i in $(seq 1 8); do go test ./internal/turnstile/ ./internal/prooftoken/ -count=5; done
ok  	gptrgtry/internal/turnstile	1.067s ok  	gptrgtry/internal/prooftoken	0.872s
ok  	gptrgtry/internal/turnstile	1.054s ok  	gptrgtry/internal/prooftoken	0.965s
ok  	gptrgtry/internal/turnstile	1.049s ok  	gptrgtry/internal/prooftoken	0.814s
ok  	gptrgtry/internal/turnstile	1.117s ok  	gptrgtry/internal/prooftoken	0.942s
ok  	gptrgtry/internal/turnstile	1.084s ok  	gptrgtry/internal/prooftoken	0.916s
ok  	gptrgtry/internal/turnstile	0.988s ok  	gptrgtry/internal/prooftoken	0.896s
ok  	gptrgtry/internal/turnstile	1.026s ok  	gptrgtry/internal/prooftoken	0.864s
ok  	gptrgtry/internal/turnstile	1.104s ok  	gptrgtry/internal/prooftoken	0.914s
```

格式检查（工作区 CRLF，先转 LF 再查真实差异）：

```
$ for f in <四个改动文件>; do tr -d '\r' < "$f" > /tmp/fmtchk3/...; done
$ gofmt -l /tmp/fmtchk3/
(无输出)
```

## 11. 本轮改动的文件

| 文件 | 改动 |
|---|---|
| `internal/turnstile/turnstile.go` | platform 字段 + `newSolverWith`/`solveNested`；client hints 按平台推导；WebGL 兜底按平台；vendor 固定 `Google Inc.`；`newSolver` 显式路径不碰全局；探测键不再抹掉核心对象 |
| `internal/turnstile/turnstile_test.go` | 新增 6 条用例 + 2 个辅助函数；更新包注释 |
| `internal/prooftoken/prooftoken.go` | `effectivePlatform`/`effectiveJSHeapSizeLimit`（不改 receiver）；`NewConfigForTemplate` 空 device id 兜底 |
| `internal/prooftoken/prooftoken_test.go` | 新增 2 条用例；改写 1 条（buildConfig 不改 receiver） |

## 12. 本轮之后还剩的顾虑

1. **`internal/fingerprint.Build25` 仍然丢弃 `Options.Platform`**（`_ = platform`）。
   本卡把 platform 一路传到了 `Config` 和 `fingerprint.Options`，但终点仍然把它扔了 ——
   「Mac 模板算出 Win32 指纹」在 **25 字段层面**还没真正修好。
   修它要动 `internal/fingerprint`（不在本卡边界）并改变 25 字段上送格式。**仍需一张单独的卡。**
2. **`internal/sentinel/client.go` 还没接线**（`:188` 包级 `turnstile.SolveDX`、
   `:249` 手搓 `prooftoken.Config`）—— 按评审指示**没动**，已拆成新卡 P2-9。
   在 P2-9 落地之前，真实链路上「同一份画像」仍然不成立。
3. **`internal/so/so.go:164` 的 window mock 仍读全局画像**并上报
   `hardwareConcurrency` / `deviceMemory` / `jsHeapSizeLimit` / `screen.*` /
   `devicePixelRatio` —— 它和 turnstile 在**同一个 sentinel 请求**里。
   按评审指示**没动**，也在 P2-9。
   ⚠️ 注意：P2-9 里 `so` 的 window mock 也要按模板走，否则同一请求里
   turnstile 报 Mac、`so` 报 Win32，又是一组矛盾。
4. **架构固定 ~~`x86_64`~~**：（修复轮 1 的原文，**已作废**）Chrome 的 UA 在 Apple Silicon 上也写 `Intel Mac OS X`，
   真要区分 arm64 就得看别的信号 —— 但~~现实中 Chrome 在 Mac 上确实报 x86_64，
   所以现在的取值与真机一致~~。

   > **修复轮 2 的更正**：取值改成 `arm`（Apple Silicon 的真实取值），
   > Win32 / Linux 改成 `x86`。**「与真机一致」这句作废** ——
   > 现在的取值是**自洽的近似**：架构按模板机型推断，不是从 UA 推出来的
   > （UA 判断不出架构）。理由与依据见修复轮 2 的 §2。
5. **探测键抹核心对象的 bug 修在了 turnstile 侧**，根因在
   `internal/browserfp` 的 `WindowKeys` / `DocumentKeys` 池里混着核心对象名。
   本卡在 turnstile 侧做了保护（不改 browserfp）—— 如果以后有人从别的角度
   用这两个池，需要知道这个约定。

# 修复轮 2（第二轮代码评审反馈）

本轮只处理 3 条在范围内的 Minor：`internal/browserfp/`、`internal/sentinel/`、
`internal/so/`、`internal/fingerprint/`、`internal/imgapi/`、`cmd/` 都没动。

## 1. Minor：探测键守卫要覆盖 mock **真正提供的**全部成员

### 1.1 问题

修复轮 1 的守卫是**黑名单**：`isCoreWindowObject` / `isCoreDocumentObject`
硬编码了一份「核心对象名单」，命中就只登记键顺序、不覆盖值。名单之外的成员
（mock 提供、但没进名单的）仍然会被探测键抹成 nil。

### 1.2 我实际核了一遍 mock 提供了哪些成员

不用猜，直接把 mock 构建出来、逐键列出（一次性探针，验完即删）：

- **window 侧**：非 nil 成员 **53** 个（`navigator` / `document` / `screen` /
  `location` / `history` / `localStorage` / `performance` / `Math` / `JSON` /
  `atob` / `btoa` / `isSecureContext` / `crossOriginIsolated` /
  `clientInformation` / `__reactRouterContext` / `$RB` / `$RV` / `$RC` /
  `$RT` / `SentinelSDK` / `rwha4gh7no` / 一堆 React 运行时脚手架 …）。
- **document 侧**：非 nil 成员 **8** 个 —— `location`、`body`、
  `documentElement`、`scripts`、`_reactListeningj3rmi50kcy`，以及
  `getElementById` / `querySelector` / `createElement` 三个函数。

⚠️ **与评审给的清单不一致**：评审列的 `cookie` / `referrer` /
`currentScript` / `head` 在 window mock / document mock 里**并不存在** ——
它们只是 `browserfp.DocumentKeys` 池里的名字。命中它们时按「键存在、值为
null」处理，正是 mock 想要的语义（真浏览器上 `document.cookie` 有值，但这里
探的是「随机名字在不在」）。

真正被漏掉的是 **window 侧的 `isSecureContext` 和 `crossOriginIsolated`** ——
它们在 mock 里是实打实的值（`true` / `false`），而修复轮 1 的黑名单里没有，
所以探测键撞上时会被抹成 nil。

### 1.3 改法：把黑名单换成「键在不在」

不再维护名单（名单会随 mock 演化而失效），改成：

```go
// 所以规则是「mock 已经提供了这个键 → 保留它;没提供 → 登记成 nil」。
if _, exists := window[windowProbe]; !exists {
    window[windowProbe] = nil
}
appendOrderedKey(window, windowProbe)
if _, exists := document[documentProbe]; !exists {
    document[documentProbe] = nil
}
```

`isCoreWindowObject` / `isCoreDocumentObject` 两个函数删掉。这个规则是
**自维护**的：mock 加成员 → 自动被保护；mock 删成员 → 自动不再保护。

### 1.4 新测试：把两个池里的每个名字都拿来当探测键跑一遍

`TestBuildWindow_ProbeNeverClobbersMockMembers`（新增）：以「池外的探测键」
为基准，把 `browserfp.WindowKeys`（76 个）和 `browserfp.DocumentKeys`
（11 个）里的**每个**名字都拿来当探测键各构建一次窗口，逐键比对基准 ——
mock 提供的成员必须**一个不少、值不是 nil、类型没变**。

变异测试（把守卫改回「一律写 nil」）确实会红：

```
--- FAIL: TestBuildWindow_ProbeNeverClobbersMockMembers
    window["performance"] 在探测键 "performance" 下被抹成了 nil
    window["navigator"] 在探测键 "navigator" 下被抹成了 nil
    window["document"] 在探测键 "document" 下被抹成了 nil
    window["location"] 在探测键 "location" 下被抹成了 nil
    window["history"] 在探测键 "history" 下被抹成了 nil
    window["localStorage"] 在探测键 "localStorage" 下被抹成了 nil
    window["isSecureContext"] 在探测键 "isSecureContext" 下被抹成了 nil
    window["crossOriginIsolated"] 在探测键 "crossOriginIsolated" 下被抹成了 nil
    document["location"] 在探测键 "location" 下被抹成了 nil
    document["body"] 在探测键 "body" 下被抹成了 nil
    document["documentElement"] 在探测键 "documentElement" 下被抹成了 nil
```

### 1.5 既有测试的连带修改

`TestBuildWindow_UsesRequirementsProfile` 原来断言「window 上的探测键必须
为 nil」。这条 fixture 的 window 探测键是 `btoa` —— **mock 自己提供了这个
函数**，新规则下必须保留，所以那个断言已经不成立。改成只断言「探测键存在」，
值的语义交给上面那条不变量测试管。

## 2. Minor：`architecture` 改成真实取值

`Sec-CH-UA-Architecture` 的合法取值是 `x86`（Intel/AMD）和 `arm`
（Apple Silicon），**没有 `x86_64`**。修复轮 1 写的 `x86_64` 是错的：

| platform | platformName | platformVersion | architecture |
|---|---|---|---|
| `Win32`（及未知平台） | `Windows` | `10.0.0` | `x86` |
| `MacIntel` | `macOS` | 从 UA 的 `Mac OS X 10_15_7` 取 → `10.15.7` | `arm` |
| `Linux *` | `Linux` | `""`（真实 Chrome 在 Linux 上报空） | `x86` |

**Mac 为什么是 `arm`**：Chrome 出于兼容性把 UA 冻结在 `Intel Mac OS X`，
真机是 Apple Silicon 也这么写 —— 从 UA 判断不出真实架构。模板库里那三条
Mac（2560x1600 / 2880x1800 / 1440x900）都是 2020 年后的现代 Retina 机型，
均为 Apple Silicon → `arm`。

⚠️ **这是自洽的近似，不是真机原样**：真机的 `platformVersion` 是真实 OS
版本（UA 冻结在 `10_15_7`，client hints 不冻结），这里取的是 UA 里的版本。
代码注释里写明了这一点。

> **更正上文**：修复轮 1 的 §2 表格（architecture 列全写 `x86_64`）、
> §2 的「架构为什么固定 x86_64」段落、§7 测试清单里
> `TestBuildWindow_ExplicitMacProfileReportsMac` 那行的 `architecture == "x86_64"`、
> 以及 §12 第 4 条（「现在的取值与真机一致」）**都是错的**，以本节为准。
> （scoped re-review 指出后，修复轮 2 汇报时由协调方把这几处原文就地划掉并标注，
> 而不是只在末尾追加更正 —— 顺序读文件的人不该先读到错的再读到对的。）
> 原文的推理（「从 UA 判断不出真实架构 —— 只能取与 UA 一致的 `x86_64`」）
> 把「UA 里的架构串」当成了 client hints 的取值依据；这两者不是一回事：
> UA 里的 `Intel` / `x64` 是兼容性冻结，client hints 报的是真实架构。

## 3. Minor：更正「与真机一致」的表述

- **代码注释**：`deriveBrowserHints` 里改成显式写明「`x86`/`arm` 是
  `Sec-CH-UA-Architecture` 的真实取值」+「这是自洽的近似，不是真机原样」。
- **报告**：本节即更正（上文 §12.4 的说法作废）。

## 4. 本轮测试证据（真实输出）

```
$ go build ./... && go vet ./... && go test ./... -count=1
ok  	gptrgtry/cmd/regtest	0.345s
ok  	gptrgtry/internal/auth	0.176s
ok  	gptrgtry/internal/browserfp	0.572s
ok  	gptrgtry/internal/fingerprint	0.540s
ok  	gptrgtry/internal/httpclient	0.699s
ok  	gptrgtry/internal/mailbox	1.717s
ok  	gptrgtry/internal/pkce	0.492s
ok  	gptrgtry/internal/prooftoken	0.770s
ok  	gptrgtry/internal/proxy	0.191s
ok  	gptrgtry/internal/register	0.238s
ok  	gptrgtry/internal/sentinel	0.382s
ok  	gptrgtry/internal/so	0.527s
ok  	gptrgtry/internal/totp	0.482s
ok  	gptrgtry/internal/turnstile	1.081s
ok  	gptrgtry/internal/util	0.593s

$ go test ./internal/turnstile/ ./internal/prooftoken/ -count=5
ok  	gptrgtry/internal/turnstile	1.337s
ok  	gptrgtry/internal/prooftoken	0.942s
```

格式检查（工作区 CRLF，先转 LF 再查真实差异）：

```
$ gofmt -l /tmp/fmtchk/     # 转 LF 后的四个改动文件
(无输出)
```

golden 断言一个字没动：`TestSolveDX_RealCaptureFixture` 依然 PASS。

## 5. 本轮改动的文件

| 文件 | 改动 |
|---|---|
| `internal/turnstile/turnstile.go` | 探测键守卫从黑名单换成「键在不在」（删掉 `isCoreWindowObject`/`isCoreDocumentObject`）；client hints 的 `architecture` 改成 `x86`/`arm`；相关注释 |
| `internal/turnstile/turnstile_test.go` | 新增 `TestBuildWindow_ProbeNeverClobbersMockMembers` + 3 个辅助函数；更新 `TestBuildWindow_UsesRequirementsProfile` 的探测键断言；Mac 用例的 architecture 期望改成 `arm`；全局回退用例补 architecture/platformVersion 断言 |

## 6. 本轮之后还剩的顾虑

1. **`internal/browserfp` 的池仍然混着核心对象名**（根因）。本卡在
   turnstile 侧做了自维护的保护，但 `internal/so/so.go:164` 也有自己的
   window mock —— 如果它也按池取键，同样的问题会在那里复现。
   按评审指示本轮**没动** `internal/so/`（在 P2-9），也没动
   `internal/browserfp`。评审提到会由 `internal/browserfp` 导出共享的
   `IsCoreObjectName` —— 落地后 turnstile 侧的「键在不在」规则可以换成
   「核心对象名 → 不登记」，语义等价但更显式。
2. **上文的 §12.1 / §12.2 / §12.3 仍然成立**：`internal/fingerprint.Build25`
   丢弃 platform、`internal/sentinel/client.go` 没接线、`internal/so/so.go`
   的 window mock 仍读全局画像。这三条都在 P2-9 或单独卡里。
3. **`architecture` 的 `arm` 是按模板机型推的**，不是按真机信号读的。
   模板库以后如果加入 Intel Mac 的机型，这里要跟着分。

