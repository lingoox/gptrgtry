# P2 纯协议生图核心 + 指纹模板库 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 gptrgtry 里长出两个可复用的库:`internal/imgapi`(纯协议调用 chatgpt.com 生图,含额度查询与错误分类)和 `internal/browserfp` 的**指纹模板库**(账号表只存模板下标 + 每号唯一的 device_id)。

**Architecture:**
`internal/imgapi` 是一个**纯库**,不依赖数据库、不依赖账号池 —— 它只接受「一份已解析好的账号身份」(`Config`:`AccessToken` + `Fingerprint browserfp.Template` + `DeviceID`),产出图片字节和语义化错误。
指纹从**全局随机**改成**模板库**:每条模板是一条手工构造、内部自洽的完整画像,存代码里(`internal/browserfp/templates.go`),append-only;账号表只存 `fingerprint_id` 整数 + 每号唯一的 `device_id`。
这两件事必须配套:25 字段指纹(p token)和 turnstile 的 window mock 必须吃**同一份**画像,否则同一请求里两处描述了两个不同的浏览器。

**Tech Stack:** Go 1.25;`github.com/bogdanfinn/tls-client`(uTLS Chrome 指纹);标准库 `net/http`;测试用 `net/http/httptest`。

**协议依据:** `docs/superpowers/specs/2026-12-01-gpt-img2-gateway-platform-design.md` §9(实测链路)与 §12(P2 实现设计)。
整条链已经用真实账号跑通过一次(登录 → sentinel → 会话 SSE → 两跳下载 → PNG 2.3MB),
本计划**只做产品化**,不再重新逆向。请求头/请求体的字段名以已验证的探针实现为准。

---

## Global Constraints

这些约束对**每个 Task** 都生效:

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里**不出现**真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值(如 `test-access-token`)。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器。**任何 Task 都不允许在测试里访问 `chatgpt.com` 或其它真实域名。**
  (已验证:`bogdanfinn.NewStdClient()` 能正常打普通 `httptest` HTTP 服务器,协议版本 HTTP/1.1。)
- **不实现手机短信验证码。** 本计划不涉及。
- **临时辅助工具用完即删、不提交。** 仓库里已有一个临时探针 `cmd/imgprobe/`(被 `.gitignore` 的 `/cmd/imgprobe/` 忽略,不在 git 里),Task 6 负责在**主仓库**里删掉它。
- **`core.autocrlf=true`**:工作区是 CRLF、索引是 LF,`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**,不要对全仓库跑 `gofmt -w`(会把几十个无关文件的行尾改掉,污染 diff)。
- **注释与文档用中文**,代码标识符用英文。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。
- 每个 Task 结束前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。

### 已核实的现有代码事实(实现时直接用,不要再猜)

| 事实 | 值 |
|---|---|
| `httpclient.AuroraHeaders` | `map[string]string`,有 `Set(key, value string)` 方法 |
| `httpclient.AuroraHttpClient.Request` | `(method HttpMethod, url string, headers AuroraHeaders, cookies []*http.Cookie, body io.Reader) (*http.Response, error)` |
| 方法常量 | `httpclient.GET` / `POST` / `PUT` / `HEAD` / `DELETE` / `OPTIONS`,类型是 `httpclient.HttpMethod` |
| `bogdanfinn.NewStdClient()` | 返回 `*TlsClient`;`.Err() error`;`.SetProxy(url) error`;`.GetProxy() string` |
| `prooftoken.PrefixRequirements` | `"gAAAAAC"`;`Suffix` = `"~S"` |
| `prooftoken.Config` 已有字段 | `DeviceID UserAgent Language Languages Timezone ScreenWidth ScreenHeight HardwareConcurrency SentinelSV BuildID SessionID SearchKeys NullBuildID PageOpenedSeconds FixedRandom` |
| `prooftoken.SolveProofToken` | `func SolveProofToken(seed, difficulty, userAgent string) string` |
| `prooftoken.NewConfig(userAgent)` | **会调 `browserfp.Get()`**(全局没初始化时返回 nil → 解引用 panic);`DeviceID` 是随机 UUID;`Timezone` 硬编码 `"America/Los_Angeles"` |
| `prooftoken.buildConfig` | 把 `Platform` 硬编码 `"Win32"`、`JSHeapSizeLimit` 硬编码 `4294967296` |
| `fingerprint.Options` 字段 | `UserAgent Languages Platform ScreenWidth ScreenHeight HardwareConcurrency Timezone PageOpenedSeconds BuildID RandomDocKey RandomWindowKey JSHeapSizeLimit Rand SessionID SearchKeys NullBuildID` |
| `browserfp.UserAgents` | 5 条:Win Chrome 147 / Win Chrome 148 / Win Chrome 146 / Mac Chrome 147 / Mac Chrome 148 |
| `browserfp.Languages` | `{Code, JoinList}` 对,JoinList **不带 q 值**:`"en-US,en"` / `"zh-CN,zh"` / `"en-GB,en"` / `"ja,en"` / `"de,en"` / `"fr,en"` / `"es,en"` / `"ko,en"` |
| `browserfp.LanguageJoin(code)` | 查 `Languages` 表返回 JoinList;查不到返回 `code + ",en"` |
| `browserfp` 私有池(同包可用) | `webglUnmaskedVendors []string`(5 个 vendor)、`webglUnmaskedRenderersMap [][]string`(**按 vendor 下标对齐,不是 map**)、`screenResolutions [][2]int`、`devicePixelRatios []float64`、`networkDownlinks []float64`、`networkRTTs []int` |
| `browserfp.DefaultBuildID` | `"prod-dbbd612ddb47498515c3eecf8579bcafa0066e07"` |
| `util.NewUUID()` | 返回 UUID 字符串 |
| `util.FixedUserAgent` | Chrome/148 Windows UA |
| `turnstile` 读全局画像的**三处** | `SolveDX` 入口 `browserfp.EnsureInit()`(第 79 行)、`buildWindow` 里 `browserfp.Get()` 取 `DevicePixelRatio`(第 958 行)、`deriveBrowserHints` 里 `browserfp.Get()` 取 WebGL vendor/renderer(第 1021 行) |
| `turnstile.turnstileSolver` | 有 `profile / regs / window / done / resolved / rejected / stepCount / maxSteps` 字段,**没有**画像字段 |
| `turnstile.deriveBrowserHints` | 签名 `(ua, platform, vendor string) browserHints`;`browserHints` 有 `webGLVendor` / `webGLRenderer` 字段 |
| `turnstile.parseTurnstileRequirementsProfile` | `(requirementsToken string) (turnstileRequirementsProfile, error)` |
| `cmd/regtest` 已有 | `options` 结构体、`action` 常量(`actionRegister/actionLogin/actionRefresh/actionSetPassword`)、`resolveAction()`、`validate()`、`run(o options) error`、`refreshTokens(o options) error`、`resolveProxy(ctx, o, isRegister)`(返回带 `.URL`/`.ExitIP`/`.Country` 的 chosen) |
| `auth.Client.Refresh(rt)` | 返回 `*auth.RefreshResponse`,内嵌 `TokenResponse{AccessToken, RefreshToken, ...}` |

---

## 文件结构

| 文件 | 职责 |
|---|---|
| `internal/browserfp/templates.go` | **新** —— 指纹模板库:类型、模板表、查询函数 |
| `internal/browserfp/templates_test.go` | **新** —— 模板自洽性断言 |
| `internal/prooftoken/prooftoken.go` | **改** —— `Config` 加 `Platform`/`JSHeapSizeLimit`;新增 `NewConfigForTemplate` |
| `internal/prooftoken/prooftoken_test.go` | **新** —— |
| `internal/turnstile/turnstile.go` | **改** —— 新增 `SolveDXWith`;`deriveBrowserHints` 吃显式画像 |
| `internal/turnstile/turnstile_test.go` | **新** —— |
| `internal/imgapi/imgapi.go` | **新** —— `Config` / `Client` / `New` / 请求头组装 |
| `internal/imgapi/errors.go` | **新** —— 错误分类底座(5 个语义错误 + `Error` 类型) |
| `internal/imgapi/sentinel.go` | **新** —— chat-requirements prepare → finalize |
| `internal/imgapi/quota.go` | **新** —— `/conversation/init` 额度查询 |
| `internal/imgapi/conversation.go` | **新** —— `/f/conversation/prepare` + `/f/conversation` 请求体 |
| `internal/imgapi/sse.go` | **新** —— SSE 解析:资产指针、文本、事件类型 |
| `internal/imgapi/assets.go` | **新** —— 资产定位 + estuary 取字节(两跳) |
| `internal/imgapi/*_test.go` | **新** —— 全部离线测试 |
| `cmd/regtest/image.go` | **新** —— `-image` 动作:端到端跑一次生图 |
| `cmd/regtest/main.go` | **改** —— 加 flag、加动作 |
| `cmd/imgprobe/` | **删** —— 临时探针,Task 6 在主仓库删除 |

---

## Task 1: 指纹模板库

**Files:**
- Create: `internal/browserfp/templates.go`
- Test: `internal/browserfp/templates_test.go`

**Interfaces:**
- Consumes: 现有 `browserfp.Profile`(16 字段)、`browserfp.UserAgents`、`browserfp.Languages`、`browserfp.DefaultBuildID`、
  同包私有的 `webglUnmaskedVendors` / `webglUnmaskedRenderersMap` / `screenResolutions` / `devicePixelRatios` / `networkDownlinks` / `networkRTTs`
- Produces:
  ```go
  type Template struct {
      ID       int     // 稳定 id,append-only
      Name     string  // 人可读,便于运营挑
      UA       string
      Timezone string  // IANA 名(如 "Asia/Shanghai")
      Profile  Profile
  }
  func Templates() []Template                    // 返回副本,调用方改不到内部状态
  func TemplateByID(id int) (*Template, bool)
  func RandomTemplate(rng *rand.Rand) *Template   // rng 为 nil 时用时间种子

  // CurrentTimezoneOffset 返回该模板**当前生效**的时区偏移(分钟)。
  // Profile.TimezoneOffset 存的是标准时偏移,夏令时期间两者差 60 分钟。
  func (t Template) CurrentTimezoneOffset() int
  ```

**背景(为什么不是继续随机):**
现在的 `Generate(rng)` 是**逐字段独立随机**的,会造出自相矛盾的画像:
`Platform` 随机到 `MacIntel` 而 UA 是 Windows 的;`Language` 随机到 `ja` 而时区是 `+08:00`;
`Profile.TimezoneOffset` 随机,而 25 字段 `[1]` 用的是 `prooftoken` 里**硬编码**的 `America/Los_Angeles`。
模板库把「设备型号」变成一条构造好、验证过自洽的完整画像。

- [ ] **Step 1: 写失败测试**

创建 `internal/browserfp/templates_test.go`:

```go
package browserfp

import (
	"strings"
	"testing"
	"time"
)

// platformForUA 从 UA 推出 navigator.platform 应该是什么。
func platformForUA(ua string) string {
	switch {
	case strings.Contains(ua, "Windows NT"):
		return "Win32"
	case strings.Contains(ua, "Macintosh"):
		return "MacIntel"
	case strings.Contains(ua, "Linux armv8l"):
		return "Linux armv8l"
	case strings.Contains(ua, "Linux i686"):
		return "Linux i686"
	case strings.Contains(ua, "Linux"):
		return "Linux x86_64"
	}
	return ""
}

// uaInPool 判断 UA 是否逐字取自模板库的 UA 池。
//
// ⚠️ 用的是 templateUserAgents() 而不是 browserfp.UserAgents:
// 模板库自带一个池(注册流程的 5 条 + 3 条 Linux),理由见 templates.go。
func uaInPool(ua string) bool {
	for _, u := range templateUserAgents() {
		if u == ua {
			return true
		}
	}
	return false
}

// languageInPool 判断语言代码是否在 Languages 池里。
func languageInPool(code string) bool {
	for _, l := range Languages {
		if l.Code == code {
			return true
		}
	}
	return false
}

// webglPairExists 判断 vendor/renderer 是不是池子里真实配对的一组。
//
// 注意:webglUnmaskedRenderersMap 是 [][]string(按 webglUnmaskedVendors 的
// 下标对齐),不是 map —— 所以要按下标去找,不能直接用 vendor 当键。
func webglPairExists(vendor, renderer string) bool {
	for i, v := range webglUnmaskedVendors {
		if v != vendor {
			continue
		}
		for _, r := range webglUnmaskedRenderersMap[i] {
			if r == renderer {
				return true
			}
		}
	}
	return false
}

// screenInPool 判断分辨率是否在池子里。
func screenInPool(w, h int) bool {
	for _, r := range screenResolutions {
		if r[0] == w && r[1] == h {
			return true
		}
	}
	return false
}

// dprInPool 判断 devicePixelRatio 是否在池子里。
func dprInPool(v float64) bool {
	for _, d := range devicePixelRatios {
		if d == v {
			return true
		}
	}
	return false
}

// downlinkInPool 判断 networkDownlink 是否在池子里。
func downlinkInPool(v float64) bool {
	for _, d := range networkDownlinks {
		if d == v {
			return true
		}
	}
	return false
}

// rttInPool 判断 networkRTT 是否在池子里。
func rttInPool(v int) bool {
	for _, r := range networkRTTs {
		if r == v {
			return true
		}
	}
	return false
}

// validTimezoneOffsets 返回该时区在一年里出现过的全部分钟偏移
// (标准时 ± 夏令时)。模板里的 TimezoneOffset 是**标准时**偏移,
// 夏令时季节浏览器会报另一个值 —— 所以断言要按「合法取值集合」判。
func validTimezoneOffsets(loc *time.Location) []int {
	var out []int
	for _, m := range []time.Month{time.January, time.April, time.July, time.October} {
		_, off := time.Date(2026, m, 15, 12, 0, 0, 0, loc).Zone()
		out = append(out, off/60)
	}
	return out
}

func containsInt(xs []int, want int) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// languageFitsTimezone 判断语言的主语言区是否和时区对得上。
func languageFitsTimezone(lang, tz string) bool {
	switch tz {
	case "Asia/Shanghai":
		return lang == "zh-CN"
	case "America/New_York", "America/Chicago", "America/Denver",
		"America/Los_Angeles", "Europe/London", "Europe/Berlin":
		return lang == "en-US"
	}
	return false
}

func TestTemplates_NonEmpty(t *testing.T) {
	if len(Templates()) == 0 {
		t.Fatal("模板库是空的")
	}
}

func TestTemplates_IDsUnique(t *testing.T) {
	seen := map[int]bool{}
	for _, tpl := range Templates() {
		if tpl.ID <= 0 {
			t.Errorf("模板 %q 的 id=%d,必须为正数", tpl.Name, tpl.ID)
		}
		if seen[tpl.ID] {
			t.Errorf("模板 id 重复:%d (%s)", tpl.ID, tpl.Name)
		}
		seen[tpl.ID] = true
	}
}

// spec §12.1 要求模板库覆盖 Win/Mac/Linux —— 别退回成只有 Windows。
func TestTemplates_CoverAllPlatforms(t *testing.T) {
	seen := map[string]bool{}
	for _, tpl := range Templates() {
		seen[tpl.Profile.Platform] = true
	}
	for _, want := range []string{"Win32", "MacIntel", "Linux x86_64"} {
		if !seen[want] {
			t.Errorf("模板库没有 %s 的模板", want)
		}
	}
}

func TestTemplates_SelfConsistent(t *testing.T) {
	for _, tpl := range Templates() {
		t.Run(tpl.Name, func(t *testing.T) {
			p := tpl.Profile

			// 1. UA 的平台 ↔ navigator.platform
			want := platformForUA(tpl.UA)
			if want == "" {
				t.Fatalf("UA 认不出平台:%q", tpl.UA)
			}
			if p.Platform != want {
				t.Errorf("platform=%q,UA 暗示的是 %q", p.Platform, want)
			}

			// 2. 时区合法,且偏移是该时区的合法取值
			loc, err := time.LoadLocation(tpl.Timezone)
			if err != nil {
				t.Fatalf("时区 %q 非法:%v", tpl.Timezone, err)
			}
			if !containsInt(validTimezoneOffsets(loc), p.TimezoneOffset) {
				t.Errorf("TimezoneOffset=%d 不是时区 %q 的合法偏移 %v",
					p.TimezoneOffset, tpl.Timezone, validTimezoneOffsets(loc))
			}

			// 3. 语言必须落在该时区的常用语言里
			if !languageFitsTimezone(p.Language, tpl.Timezone) {
				t.Errorf("语言 %q 与时区 %q 不匹配", p.Language, tpl.Timezone)
			}

			// 4. UA 必须逐字取自模板库的 UA 池
			if !uaInPool(tpl.UA) {
				t.Errorf("UA 不在模板库的 UA 池里:%q", tpl.UA)
			}

			// 5. 语言必须在 Languages 池里
			if !languageInPool(p.Language) {
				t.Errorf("语言 %q 不在 Languages 池里", p.Language)
			}

			// 6. WebGL vendor/renderer 必须成对
			if p.WebGLUnmaskedVendor == "" || p.WebGLUnmaskedRenderer == "" {
				t.Error("WebGL vendor/renderer 不能为空")
			}
			if !webglPairExists(p.WebGLUnmaskedVendor, p.WebGLUnmaskedRenderer) {
				t.Errorf("WebGL vendor/renderer 不是池子里配对的一组:%q / %q",
					p.WebGLUnmaskedVendor, p.WebGLUnmaskedRenderer)
			}

			// 7. 硬件档位必须合理
			if p.HardwareConcurrency < 2 || p.HardwareConcurrency > 64 {
				t.Errorf("hardwareConcurrency=%d 不合理", p.HardwareConcurrency)
			}
			if p.DeviceMemory != 4 && p.DeviceMemory != 8 && p.DeviceMemory != 16 && p.DeviceMemory != 32 {
				t.Errorf("deviceMemory=%d 不在 {4,8,16,32} 里", p.DeviceMemory)
			}
			if p.JSHeapSizeLimit != 2147483648 && p.JSHeapSizeLimit != 4294967296 &&
				p.JSHeapSizeLimit != 8589934592 && p.JSHeapSizeLimit != 17179869184 {
				t.Errorf("jsHeapSizeLimit=%d 不在池子里", p.JSHeapSizeLimit)
			}
			if p.ScreenWidth < 1024 || p.ScreenHeight < 600 {
				t.Errorf("分辨率 %dx%d 太小", p.ScreenWidth, p.ScreenHeight)
			}
			if p.ScreenAvailHeight <= 0 || p.ScreenAvailHeight > p.ScreenHeight {
				t.Errorf("screenAvailHeight=%d 与 screenHeight=%d 不自洽",
					p.ScreenAvailHeight, p.ScreenHeight)
			}
			if p.ScreenColorDepth != 24 && p.ScreenColorDepth != 30 {
				t.Errorf("screenColorDepth=%d 不合理", p.ScreenColorDepth)
			}
			if p.DevicePixelRatio <= 0 {
				t.Errorf("devicePixelRatio=%v 不合理", p.DevicePixelRatio)
			}
			if p.NetworkDownlink <= 0 {
				t.Errorf("networkDownlink=%v 不合理", p.NetworkDownlink)
			}
			if p.NetworkRTT <= 0 {
				t.Errorf("networkRTT=%d 不合理", p.NetworkRTT)
			}

			// 8. 分辨率 / DPR / 网络值必须逐字取自池子
			if !screenInPool(p.ScreenWidth, p.ScreenHeight) {
				t.Errorf("分辨率 %dx%d 不在 screenResolutions 池里", p.ScreenWidth, p.ScreenHeight)
			}
			if !dprInPool(p.DevicePixelRatio) {
				t.Errorf("devicePixelRatio=%v 不在 devicePixelRatios 池里", p.DevicePixelRatio)
			}
			if !downlinkInPool(p.NetworkDownlink) {
				t.Errorf("networkDownlink=%v 不在 networkDownlinks 池里", p.NetworkDownlink)
			}
			if !rttInPool(p.NetworkRTT) {
				t.Errorf("networkRTT=%d 不在 networkRTTs 池里", p.NetworkRTT)
			}
			if p.BuildID == "" {
				t.Error("buildID 不能为空")
			}
		})
	}
}

// CurrentTimezoneOffset 必须给**当前生效**的偏移(夏令时要跟着变),
// 不能直接吐 Profile.TimezoneOffset 里的标准时值。
func TestTemplate_CurrentTimezoneOffset(t *testing.T) {
	for _, tpl := range Templates() {
		loc, err := time.LoadLocation(tpl.Timezone)
		if err != nil {
			t.Fatalf("%s: 时区非法:%v", tpl.Name, err)
		}
		_, want := time.Now().In(loc).Zone()
		want /= 60
		if got := tpl.CurrentTimezoneOffset(); got != want {
			t.Errorf("%s: CurrentTimezoneOffset()=%d,想要 %d", tpl.Name, got, want)
		}
	}
}

func TestTemplateByID(t *testing.T) {
	tpls := Templates()
	if len(tpls) == 0 {
		t.Fatal("模板库是空的")
	}
	got, ok := TemplateByID(tpls[0].ID)
	if !ok || got.ID != tpls[0].ID {
		t.Fatalf("TemplateByID(%d) 没查到", tpls[0].ID)
	}
	if _, ok := TemplateByID(999999); ok {
		t.Error("TemplateByID 对不存在的 id 返回了 ok")
	}
}

func TestRandomTemplate(t *testing.T) {
	tpl := RandomTemplate(nil)
	if tpl == nil {
		t.Fatal("RandomTemplate 返回 nil")
	}
	if _, ok := TemplateByID(tpl.ID); !ok {
		t.Errorf("随机出来的模板 id=%d 不在库里", tpl.ID)
	}
}

// Templates 返回的必须是副本:改了返回值不能影响库里的模板。
func TestTemplates_ReturnsCopy(t *testing.T) {
	first := Templates()
	if len(first) == 0 {
		t.Fatal("模板库是空的")
	}
	first[0].Name = "被改坏了"
	second := Templates()
	if second[0].Name == "被改坏了" {
		t.Error("Templates 返回的是内部切片,调用方能改坏库")
	}
}
```

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./internal/browserfp/ -run TestTemplate -v`
Expected: FAIL —— 编译错误 `undefined: Templates` / `undefined: TemplateByID` / `undefined: RandomTemplate`。

- [ ] **Step 3: 实现模板库**

创建 `internal/browserfp/templates.go`:

```go
package browserfp

import (
	"math/rand"
	"time"
)

// Template 是一条构造好、验证过自洽的浏览器画像。
//
// 为什么不继续逐字段随机:逐字段随机会造出「UA 说 Windows 而
// navigator.platform 说 MacIntel」「语言是 ja 而时区是 +08:00」
// 这类自相矛盾的画像。模板把「设备型号」固定下来,
// 账号绑定一条模板 = 这个账号永远以同一台「设备」的身份出现。
//
// 约束:
//
//   - ID 稳定且 append-only:改一条模板就是新增一条新 ID,
//     不复用旧 ID、不修改旧模板的内容。
//     否则改了模板 → 已绑定的老账号指纹跟着变 →
//     同一账号前后指纹不一致(注册一套、生图另一套)→ 比指纹随机更可疑。
//   - 一条模板可以被多个账号共用:现实里同型号机器成千上万,
//     共用不构成异常信号。真正必须唯一的是 DeviceID(见账号表)。
type Template struct {
	ID   int    // 稳定 id
	Name string // 人可读,便于运营挑
	UA   string
	// Timezone 是 IANA 时区名。25 字段指纹的 [1](Date.toString())
	// 与 [13]/[17] 的时间自洽都依赖它,不能只存 offset。
	Timezone string
	Profile  Profile
}

// templateUserAgents 是模板库专用的真实 Chrome UA 池。
//
// 为什么不直接用 browserfp.UserAgents:那个池是**注册流程**用的,
// 而注册流程把 navigator.platform 固定成 "Win32"
// (见 internal/prooftoken 的 buildConfig)。往那个池里加 Linux UA,
// 会让注册流程产出「UA 说 Linux、platform 说 Win32」的自相矛盾画像 ——
// 正是这个模板库要消灭的那类缺陷。
//
// 所以模板库自带一个池:注册流程的 5 条 + 3 条 Linux。
func templateUserAgents() []string {
	out := make([]string, 0, len(UserAgents)+3)
	out = append(out, UserAgents...)
	out = append(out,
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
	)
	return out
}

// templates 是模板库本体。
//
// 手工维护:每加一条都要跑 TestTemplates_SelfConsistent。
// 新增只追加到末尾,不要重排 —— ID 是账号表里的外键。
//
// ⚠️ 表里的值必须逐字取自本包的数据池,不要手写「看起来对」的字符串 ——
// UA 取 templateUserAgents(),GPU 取 webglUnmaskedVendors 与
// webglUnmaskedRenderersMap,分辨率取 screenResolutions,DPR 取 devicePixelRatios,
// 网络取 networkDownlinks 与 networkRTTs。单测会挡住不配对的 GPU。
var templates = []Template{
	{
		ID:   1,
		Name: "win-chrome148-1920x1080-en-US",
		UA:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/New_York",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "Win32",
			ScreenWidth:         1920,
			ScreenHeight:        1080,
			ScreenAvailHeight:   1040,
			ScreenColorDepth:    24,
			HardwareConcurrency: 8,
			DeviceMemory:        8,
			JSHeapSizeLimit:     4294967296,
			NetworkDownlink:     10,
			NetworkRTT:          50,
			DevicePixelRatio:    1,
			TimezoneOffset:      -300,
			WebGLUnmaskedVendor: "Google Inc. (Intel)",
			WebGLUnmaskedRenderer: "ANGLE (Intel, Intel(R) UHD Graphics 630 (0x00003E9B) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:   2,
		Name: "win-chrome148-1536x864-en-US",
		UA:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/Los_Angeles",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "Win32",
			ScreenWidth:         1536,
			ScreenHeight:        864,
			ScreenAvailHeight:   824,
			ScreenColorDepth:    24,
			HardwareConcurrency: 12,
			DeviceMemory:        16,
			JSHeapSizeLimit:     8589934592,
			NetworkDownlink:     9.75,
			NetworkRTT:          50,
			DevicePixelRatio:    1.25,
			TimezoneOffset:      -480,
			WebGLUnmaskedVendor: "Google Inc. (NVIDIA)",
			WebGLUnmaskedRenderer: "ANGLE (NVIDIA, NVIDIA GeForce RTX 3060 (0x00002504) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:   3,
		Name: "win-chrome147-1920x1080-zh-CN",
		UA:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		Timezone: "Asia/Shanghai",
		Profile: Profile{
			Language:            "zh-CN",
			BuildID:             DefaultBuildID,
			Platform:            "Win32",
			ScreenWidth:         1920,
			ScreenHeight:        1080,
			ScreenAvailHeight:   1032,
			ScreenColorDepth:    24,
			HardwareConcurrency: 16,
			DeviceMemory:        16,
			JSHeapSizeLimit:     8589934592,
			NetworkDownlink:     10,
			NetworkRTT:          50,
			DevicePixelRatio:    1,
			TimezoneOffset:      480,
			WebGLUnmaskedVendor: "Google Inc. (AMD)",
			WebGLUnmaskedRenderer: "ANGLE (AMD, AMD Radeon RX 6600 (0x000073FF) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:   4,
		Name: "win-chrome146-1366x768-zh-CN",
		UA:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36",
		Timezone: "Asia/Shanghai",
		Profile: Profile{
			Language:            "zh-CN",
			BuildID:             DefaultBuildID,
			Platform:            "Win32",
			ScreenWidth:         1366,
			ScreenHeight:        768,
			ScreenAvailHeight:   728,
			ScreenColorDepth:    24,
			HardwareConcurrency: 4,
			DeviceMemory:        8,
			JSHeapSizeLimit:     4294967296,
			NetworkDownlink:     9.35,
			NetworkRTT:          100,
			DevicePixelRatio:    1,
			TimezoneOffset:      480,
			WebGLUnmaskedVendor: "Google Inc. (Intel)",
			WebGLUnmaskedRenderer: "ANGLE (Intel, Intel(R) UHD Graphics 620 (0x00005917) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:   5,
		Name: "mac-chrome148-2560x1600-en-US",
		UA:   "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/New_York",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "MacIntel",
			ScreenWidth:         2560,
			ScreenHeight:        1600,
			ScreenAvailHeight:   1575,
			ScreenColorDepth:    30,
			HardwareConcurrency: 8,
			DeviceMemory:        16,
			JSHeapSizeLimit:     8589934592,
			NetworkDownlink:     10,
			NetworkRTT:          50,
			DevicePixelRatio:    2,
			TimezoneOffset:      -300,
			WebGLUnmaskedVendor: "Google Inc. (Apple)",
			WebGLUnmaskedRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M2, Unspecified Version)",
		},
	},
	{
		ID:   6,
		Name: "mac-chrome147-2880x1800-en-US",
		UA:   "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		Timezone: "America/Los_Angeles",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "MacIntel",
			ScreenWidth:         2880,
			ScreenHeight:        1800,
			ScreenAvailHeight:   1775,
			ScreenColorDepth:    30,
			HardwareConcurrency: 12,
			DeviceMemory:        16,
			JSHeapSizeLimit:     8589934592,
			NetworkDownlink:     9.75,
			NetworkRTT:          50,
			DevicePixelRatio:    2,
			TimezoneOffset:      -480,
			WebGLUnmaskedVendor: "Google Inc. (Apple)",
			WebGLUnmaskedRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M3, Unspecified Version)",
		},
	},
	{
		ID:   7,
		Name: "win-chrome148-2560x1440-en-US",
		UA:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/New_York",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "Win32",
			ScreenWidth:         2560,
			ScreenHeight:        1440,
			ScreenAvailHeight:   1400,
			ScreenColorDepth:    24,
			HardwareConcurrency: 12,
			DeviceMemory:        8,
			JSHeapSizeLimit:     4294967296,
			NetworkDownlink:     9.75,
			NetworkRTT:          50,
			DevicePixelRatio:    1,
			TimezoneOffset:      -300,
			WebGLUnmaskedVendor: "Google Inc. (NVIDIA)",
			WebGLUnmaskedRenderer: "ANGLE (NVIDIA, NVIDIA GeForce RTX 3080 (0x00002206) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:   8,
		Name: "win-chrome147-1366x768-zh-CN",
		UA:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		Timezone: "Asia/Shanghai",
		Profile: Profile{
			Language:            "zh-CN",
			BuildID:             DefaultBuildID,
			Platform:            "Win32",
			ScreenWidth:         1366,
			ScreenHeight:        768,
			ScreenAvailHeight:   728,
			ScreenColorDepth:    24,
			HardwareConcurrency: 8,
			DeviceMemory:        8,
			JSHeapSizeLimit:     4294967296,
			NetworkDownlink:     9.35,
			NetworkRTT:          100,
			DevicePixelRatio:    1,
			TimezoneOffset:      480,
			WebGLUnmaskedVendor: "Google Inc. (Intel)",
			WebGLUnmaskedRenderer: "ANGLE (Intel, Intel(R) Arc(TM) A750 Graphics (0x000056A1) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:   9,
		Name: "mac-chrome148-1440x900-en-US",
		UA:   "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/Chicago",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "MacIntel",
			ScreenWidth:         1440,
			ScreenHeight:        900,
			ScreenAvailHeight:   875,
			ScreenColorDepth:    30,
			HardwareConcurrency: 8,
			DeviceMemory:        8,
			JSHeapSizeLimit:     4294967296,
			NetworkDownlink:     8.45,
			NetworkRTT:          50,
			DevicePixelRatio:    2,
			TimezoneOffset:      -360,
			WebGLUnmaskedVendor: "Google Inc. (Apple)",
			WebGLUnmaskedRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M1, Unspecified Version)",
		},
	},
	{
		ID:   10,
		Name: "linux-chrome148-1920x1080-en-US",
		UA:   "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/Los_Angeles",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "Linux x86_64",
			ScreenWidth:         1920,
			ScreenHeight:        1080,
			ScreenAvailHeight:   1040,
			ScreenColorDepth:    24,
			HardwareConcurrency: 8,
			DeviceMemory:        8,
			JSHeapSizeLimit:     4294967296,
			NetworkDownlink:     9.75,
			NetworkRTT:          50,
			DevicePixelRatio:    1,
			TimezoneOffset:      -480,
			WebGLUnmaskedVendor: "Google Inc. (Intel)",
			WebGLUnmaskedRenderer: "ANGLE (Intel, Mesa Intel(R) UHD Graphics 630 (KBL GT2), OpenGL 4.6)",
		},
	},
	{
		ID:   11,
		Name: "linux-chrome147-1920x1080-zh-CN",
		UA:   "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		Timezone: "Asia/Shanghai",
		Profile: Profile{
			Language:            "zh-CN",
			BuildID:             DefaultBuildID,
			Platform:            "Linux x86_64",
			ScreenWidth:         1920,
			ScreenHeight:        1080,
			ScreenAvailHeight:   1032,
			ScreenColorDepth:    24,
			HardwareConcurrency: 16,
			DeviceMemory:        16,
			JSHeapSizeLimit:     8589934592,
			NetworkDownlink:     10,
			NetworkRTT:          50,
			DevicePixelRatio:    1,
			TimezoneOffset:      480,
			WebGLUnmaskedVendor: "Google Inc. (AMD)",
			WebGLUnmaskedRenderer: "ANGLE (AMD, AMD Radeon RX 6700 XT (radeonsi, navi22, LLVM 16.0.0, DRM 3.49, 6.5.0-15-generic), OpenGL 4.6)",
		},
	},
	{
		ID:   12,
		Name: "linux-chrome146-1536x864-en-US",
		UA:   "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36",
		Timezone: "America/New_York",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "Linux x86_64",
			ScreenWidth:         1536,
			ScreenHeight:        864,
			ScreenAvailHeight:   824,
			ScreenColorDepth:    24,
			HardwareConcurrency: 12,
			DeviceMemory:        8,
			JSHeapSizeLimit:     4294967296,
			NetworkDownlink:     8.45,
			NetworkRTT:          100,
			DevicePixelRatio:    1.25,
			TimezoneOffset:      -300,
			WebGLUnmaskedVendor: "Google Inc. (NVIDIA)",
			WebGLUnmaskedRenderer: "ANGLE (NVIDIA Corporation, NVIDIA GeForce RTX 3060/PCIe/SSE2, OpenGL 4.6.0 NVIDIA 535.146.02)",
		},
	},

// Templates 返回模板库的副本。调用方改动返回值不会影响库里的模板。
func Templates() []Template {
	out := make([]Template, len(templates))
	copy(out, templates)
	return out
}

// TemplateByID 按 id 取模板。第二个返回值 false 表示没这个 id。
func TemplateByID(id int) (*Template, bool) {
	for i := range templates {
		if templates[i].ID == id {
			t := templates[i]
			return &t, true
		}
	}
	return nil, false
}

// RandomTemplate 随机取一条模板。rng 为 nil 时用时间种子。
func RandomTemplate(rng *rand.Rand) *Template {
	if rng == nil {
		rng = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	t := templates[rng.Intn(len(templates))]
	return &t
}

// CurrentTimezoneOffset 返回该模板**当前生效**的时区偏移(分钟)。
//
// 为什么不能直接用 Profile.TimezoneOffset:那里存的是**标准时**偏移
// (纽约 -300 / 洛杉矶 -480),而浏览器上报的是**当前生效**的偏移 ——
// 夏令时期间两者差 60 分钟。真实浏览器就是这样,所以要现算。
//
// 这不破坏「账号指纹固定」:夏令时切换对所有真实用户同时发生,
// 是时间的函数,不是账号个体的区分信号。
func (t Template) CurrentTimezoneOffset() int {
	loc, err := time.LoadLocation(t.Timezone)
	if err != nil {
		// 时区名非法 —— 退回模板里存的标准时偏移。
		return t.Profile.TimezoneOffset
	}
	_, off := time.Now().In(loc).Zone()
	return off / 60
}
```

> **若 `TestTemplates_SelfConsistent` 报「WebGL vendor/renderer 不是池子里配对的一组」**:
> 说明上面抄的 renderer 字符串与 vendor 池子对不上(下标没对齐)。
> 用这个命令核对,把报错的 vendor 换成池子里真实存在的那个:
> `grep -n "ANGLE (" internal/browserfp/data.go`
> **不要**为了让测试过而改测试 —— 那正是这条测试要拦的东西。

- [ ] **Step 4: 跑测试,确认通过**

Run: `go test ./internal/browserfp/ -v`
Expected: PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/browserfp/templates.go internal/browserfp/templates_test.go
git commit -m "feat(browserfp): 指纹模板库 —— 账号绑定模板 id 而不是逐字段随机的画像"
```

---

## Task 2: 指纹「同一份」喂两处(prooftoken + turnstile)

**Files:**
- Modify: `internal/prooftoken/prooftoken.go`(加 `Platform`/`JSHeapSizeLimit` 字段、加 `NewConfigForTemplate`)
- Modify: `internal/turnstile/turnstile.go`(加 `SolveDXWith`、solver 持有显式画像、`deriveBrowserHints` 吃显式画像)
- Test: `internal/prooftoken/prooftoken_test.go`(新建)、`internal/turnstile/turnstile_test.go`(新建)

**Interfaces:**
- Consumes: Task 1 的 `browserfp.Template` / `browserfp.TemplateByID`
- Produces:
```go
  // internal/prooftoken
  func NewConfigForTemplate(tpl browserfp.Template, deviceID string) *Config

  // internal/turnstile
  func SolveDX(requirementsToken, dx string) (string, error)                       // 保持:用全局画像
  func SolveDXWith(requirementsToken, dx string, p *browserfp.Profile) (string, error) // p 为 nil 时用全局
```

**背景:**
25 字段指纹(p token)和 turnstile 的 window mock 现在**各读各的全局画像**
(`prooftoken` → `fingerprint.Build25` vs `turnstile.SolveDX` 内部 `browserfp.Get()`)。
单账号没事,**多账号并发必崩** —— 两个号共用画像,或请求中途画像被换掉。
而且 `prooftoken.NewConfig` 内部是 `DeviceID: randomUUID()`,`Timezone` 硬编码
`America/Los_Angeles`,`buildConfig` 还把 `Platform` 硬编码 `"Win32"`、
`JSHeapSizeLimit` 硬编码 —— Mac 模板会算出 Win32 指纹。都得改成来自模板。

- [ ] **Step 1: 写失败测试**

创建 `internal/prooftoken/prooftoken_test.go`:

```go
package prooftoken

import (
	"strings"
	"testing"

	"gptrgtry/internal/browserfp"
)

func TestNewConfigForTemplate_UsesTemplateValues(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Skip("模板 1 不存在")
	}
	const device = "device-under-test"
	c := NewConfigForTemplate(*tpl, device)

	if c.DeviceID != device {
		t.Errorf("DeviceID=%q,想要 %q", c.DeviceID, device)
	}
	if c.UserAgent != tpl.UA {
		t.Errorf("UserAgent=%q,想要 %q", c.UserAgent, tpl.UA)
	}
	if c.Timezone != tpl.Timezone {
		t.Errorf("Timezone=%q,想要 %q", c.Timezone, tpl.Timezone)
	}
	if c.ScreenWidth != tpl.Profile.ScreenWidth {
		t.Errorf("ScreenWidth=%d,想要 %d", c.ScreenWidth, tpl.Profile.ScreenWidth)
	}
	if c.ScreenHeight != tpl.Profile.ScreenHeight {
		t.Errorf("ScreenHeight=%d,想要 %d", c.ScreenHeight, tpl.Profile.ScreenHeight)
	}
	if c.HardwareConcurrency != tpl.Profile.HardwareConcurrency {
		t.Errorf("HardwareConcurrency=%d,想要 %d",
			c.HardwareConcurrency, tpl.Profile.HardwareConcurrency)
	}
	if c.Language != tpl.Profile.Language {
		t.Errorf("Language=%q,想要 %q", c.Language, tpl.Profile.Language)
	}
	if c.Languages != browserfp.LanguageJoin(tpl.Profile.Language) {
		t.Errorf("Languages=%q,想要 %q", c.Languages, browserfp.LanguageJoin(tpl.Profile.Language))
	}
	if c.BuildID != tpl.Profile.BuildID {
		t.Errorf("BuildID=%q,想要 %q", c.BuildID, tpl.Profile.BuildID)
	}
	if c.Platform != tpl.Profile.Platform {
		t.Errorf("Platform=%q,想要 %q", c.Platform, tpl.Profile.Platform)
	}
	if c.JSHeapSizeLimit != tpl.Profile.JSHeapSizeLimit {
		t.Errorf("JSHeapSizeLimit=%d,想要 %d", c.JSHeapSizeLimit, tpl.Profile.JSHeapSizeLimit)
	}
	// chatgpt.com 域的约定:SessionID 留空(留空时 25 字段 [14] 退回 DeviceID)、
	// SearchKeys 留空、BuildID 不置 null。
	if c.SessionID != "" {
		t.Errorf("chatgpt.com 域 SessionID 应为空,拿到 %q", c.SessionID)
	}
	if c.NullBuildID {
		t.Error("chatgpt.com 域 BuildID 不应置 null")
	}
	if c.SearchKeys != "" {
		t.Errorf("chatgpt.com 域 SearchKeys 应为空,拿到 %q", c.SearchKeys)
	}
}

// requirements token 的 [14] 必须是传入的 device id。
func TestNewConfigForTemplate_TokenCarriesDeviceID(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Skip("模板 1 不存在")
	}
	const device = "device-under-test"
	c := NewConfigForTemplate(*tpl, device)
	tok := c.GenerateRequirementsToken()
	if !strings.HasPrefix(tok, PrefixRequirements) {
		t.Fatalf("requirements token 前缀不对:%.20q", tok)
	}
	if !strings.HasSuffix(tok, Suffix) {
		t.Fatalf("requirements token 后缀不对:%.20q", tok)
	}
	if !strings.Contains(tok, device) {
		t.Error("requirements token 里没有 device id —— [14] 没写进去")
	}
}

// Mac 模板不能算出 Win32 指纹 —— buildConfig 之前把 Platform 写死成 "Win32"。
func TestNewConfigForTemplate_MacTemplateKeepsItsPlatform(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(5)
	if !ok {
		t.Skip("模板 5 不存在")
	}
	if tpl.Profile.Platform != "MacIntel" {
		t.Fatalf("模板 5 的 platform 不是 MacIntel:%q", tpl.Profile.Platform)
	}
	c := NewConfigForTemplate(*tpl, "device-under-test")
	tok := c.GenerateRequirementsToken()
	// 解 base64 段,断言里面能看到 MacIntel。
	body := strings.TrimSuffix(strings.TrimPrefix(tok, PrefixRequirements), Suffix)
	decoded, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("解 base64: %v", err)
	}
	if !strings.Contains(string(decoded), "MacIntel") {
		t.Errorf("指纹里没有 MacIntel:%s", decoded)
	}
	if strings.Contains(string(decoded), "Win32") {
		t.Errorf("指纹里出现了 Win32:%s", decoded)
	}
}
```

> `prooftoken_test.go` 需要 `import "encoding/base64"`。
> 25 字段的 platform 落在哪个下标由 `fingerprint.Build25` 决定 ——
> 上面的断言只查「解出来的 JSON 里有 MacIntel、没有 Win32」,不依赖具体下标。

创建 `internal/turnstile/turnstile_test.go`:

```go
package turnstile

import (
	"testing"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/prooftoken"
)

// deriveBrowserHints 必须用**传入的**画像,而不是全局单例。
//
// 这条断言是 Task 2 的核心:多账号并发时,turnstile 的 window mock
// 描述的浏览器必须和 25 字段描述的是同一台设备。
// 用哨兵值(SENTINEL-*)保证「用错画像」一定测得出来 ——
// 如果只是拿全局画像碰巧也相等,这个测试就白写了。
func TestDeriveBrowserHints_UsesGivenProfile(t *testing.T) {
	fake := &browserfp.Profile{
		WebGLUnmaskedVendor:   "SENTINEL-VENDOR",
		WebGLUnmaskedRenderer: "SENTINEL-RENDERER",
	}
	const ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
		"(KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36"

	hints := deriveBrowserHints(ua, "Win32", "Google Inc.", fake)

	if hints.webGLVendor != "SENTINEL-VENDOR" {
		t.Errorf("webGLVendor=%q,想要 SENTINEL-VENDOR", hints.webGLVendor)
	}
	if hints.webGLRenderer != "SENTINEL-RENDERER" {
		t.Errorf("webGLRenderer=%q,想要 SENTINEL-RENDERER", hints.webGLRenderer)
	}
}

// 画像为 nil 时不能 panic(降级成空画像)。
func TestDeriveBrowserHints_NilProfileDoesNotPanic(t *testing.T) {
	const ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
		"(KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36"
	hints := deriveBrowserHints(ua, "Win32", "Google Inc.", nil)
	if hints.webGLVendor == "" {
		t.Error("降级时 webGLVendor 不该是空串")
	}
}

// SolveDXWith 传了显式画像时,solver 必须持有它 —— 靠 newSolver 暴露出来断言。
func TestNewSolver_KeepsGivenProfile(t *testing.T) {
	tok := fakeRequirementsToken(t)
	fake := &browserfp.Profile{
		WebGLUnmaskedVendor:   "SENTINEL-VENDOR",
		WebGLUnmaskedRenderer: "SENTINEL-RENDERER",
	}
	solver, err := newSolver(tok, "not-a-dx", fake)
	if err != nil {
		t.Fatalf("newSolver: %v", err)
	}
	if solver.fp != fake {
		t.Error("solver 没拿到传入的画像")
	}
}

// fakeRequirementsToken 造一个形状合法的 requirements token。
func fakeRequirementsToken(t *testing.T) string {
	t.Helper()
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Skip("模板 1 不存在")
	}
	return prooftoken.NewConfigForTemplate(*tpl, "device-under-test").GenerateRequirementsToken()
}
```

> `turnstile` → `prooftoken` 的 import **不成环**:
> `prooftoken` 只 import `browserfp` / `fingerprint` / `util`,不 import `turnstile`。
> 实施前用 `grep -n "turnstile" internal/prooftoken/*.go` 确认没有输出。

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./internal/prooftoken/ ./internal/turnstile/ -v`
Expected: FAIL —— `undefined: NewConfigForTemplate`、`undefined: SolveDXWith`、
`undefined: newSolver`、`deriveBrowserHints` 参数不够。

- [ ] **Step 3: 实现 `prooftoken` 的改动**

① `internal/prooftoken/prooftoken.go` 的 `Config` 结构体里,在 `BuildID` 后面加两个字段:

```go
	// Platform 对应 navigator.platform(如 "Win32" / "MacIntel")。
	//
	// 之前 buildConfig 里写死 "Win32" —— Mac 模板会算出 Win32 指纹,
	// 和 UA 声称的 Mac 对不上。
	Platform string
	// JSHeapSizeLimit 对应 25 字段 [2] 的 jsHeapSizeLimit。
	// 之前 buildConfig 里写死 4294967296。
	JSHeapSizeLimit int64
```

② 把 `SentinelSV` 的字面量提成常量,并在 `NewConfig` 里显式填 `Platform`/`JSHeapSizeLimit`
(**保持现有行为不变**:注册流程一直是 Win32 + 4GB):

```go
// defaultSentinelSV 是 SDK 版本号。
const defaultSentinelSV = "20260423af3c"

// defaultPlatform / defaultJSHeapSizeLimit 是注册流程沿用的固定值。
//
// 为什么固定:注册流程用的 UA 是 util.FixedUserAgent(Windows Chrome),
// 之前 buildConfig 一直写死 "Win32" / 4GB —— 改了它等于改了注册流的指纹,
// 那属于另一个任务的范围。这里只是把「写死」从 buildConfig 挪到 Config,
// 好让按模板构造时能覆盖它。
const (
	defaultPlatform        = "Win32"
	defaultJSHeapSizeLimit = int64(4294967296)
)
```

`NewConfig` 改成:

```go
func NewConfig(userAgent string) *Config {
	if userAgent == "" {
		userAgent = util.FixedUserAgent
	}
	fp := browserfp.Get()
	if fp == nil {
		// 全局画像没初始化时 Get() 返回 nil,直接解引用会 panic。
		// EnsureInit 只在「还没有」的时候补一次,不会换掉已有画像。
		browserfp.EnsureInit()
		fp = browserfp.Get()
	}
	return &Config{
		DeviceID:            randomUUID(),
		UserAgent:           userAgent,
		Language:            fp.Language,
		Languages:           browserfp.LanguageJoin(fp.Language),
		Timezone:            "America/Los_Angeles",
		ScreenWidth:         fp.ScreenWidth,
		ScreenHeight:        fp.ScreenHeight,
		HardwareConcurrency: fp.HardwareConcurrency,
		SentinelSV:          defaultSentinelSV,
		BuildID:             fp.BuildID,
		Platform:            defaultPlatform,
		JSHeapSizeLimit:     defaultJSHeapSizeLimit,
	}
}
```

③ 新增 `NewConfigForTemplate`:

```go
// NewConfigForTemplate 用一条指纹模板和账号级唯一的 device id 构造配置。
//
// 与 NewConfig 的区别有四处,都是多账号场景必须的:
//
//  1. DeviceID 由调用方给 —— NewConfig 内部是 randomUUID(),
//     每次都变的话同一个账号每次请求都像换了一台设备。
//  2. Timezone 来自模板 —— NewConfig 硬编码 "America/Los_Angeles",
//     会和模板里的时区对不上(25 字段 [1] 的 Date.toString 会露馅)。
//  3. Platform / JSHeapSizeLimit 来自模板 —— NewConfig 固定 Win32 + 4GB,
//     Mac 模板用它会自相矛盾。
//  4. **不读全局画像** —— 多账号并发时全局单例是共享状态。
//
// chatgpt.com 域的约定:SessionID 留空(留空时 25 字段 [14] 退回 DeviceID)、
// SearchKeys 留空、BuildID 不置 null。
func NewConfigForTemplate(tpl browserfp.Template, deviceID string) *Config {
	return &Config{
		DeviceID:            deviceID,
		UserAgent:           tpl.UA,
		Language:            tpl.Profile.Language,
		Languages:           browserfp.LanguageJoin(tpl.Profile.Language),
		Timezone:            tpl.Timezone,
		ScreenWidth:         tpl.Profile.ScreenWidth,
		ScreenHeight:        tpl.Profile.ScreenHeight,
		HardwareConcurrency: tpl.Profile.HardwareConcurrency,
		SentinelSV:          defaultSentinelSV,
		BuildID:             tpl.Profile.BuildID,
		Platform:            tpl.Profile.Platform,
		JSHeapSizeLimit:     tpl.Profile.JSHeapSizeLimit,
		SessionID:           "",
		SearchKeys:          "",
		NullBuildID:         false,
	}
}
```

④ `buildConfig` 里改成读 `c.Platform` / `c.JSHeapSizeLimit`:

```go
	opts := fingerprint.Options{
		UserAgent:           c.UserAgent,
		Platform:            c.Platform,
		ScreenWidth:         c.ScreenWidth,
		ScreenHeight:        c.ScreenHeight,
		HardwareConcurrency: c.HardwareConcurrency,
		JSHeapSizeLimit:     c.JSHeapSizeLimit,
		BuildID:             c.BuildID,
		NullBuildID:         c.NullBuildID,
		Timezone:            c.Timezone,
		SessionID:           c.SessionID,
		SearchKeys:          c.SearchKeys,
		PageOpenedSeconds:   c.PageOpenedSeconds,
		Rand:                rng,
	}
```

并在 `buildConfig` 开头兜底(防止有人手搓一个 `&Config{}`):

```go
	// Config 是零值时这两项是 0 —— Build25 会写出和浏览器对不上的指纹。
	// 兜底成注册流程一直用的固定值。
	if c.Platform == "" {
		c.Platform = defaultPlatform
	}
	if c.JSHeapSizeLimit == 0 {
		c.JSHeapSizeLimit = defaultJSHeapSizeLimit
	}
```

- [ ] **Step 4: 实现 `turnstile` 的改动**

① `turnstileSolver` 结构体加字段:

```go
type turnstileSolver struct {
	profile turnstileRequirementsProfile
	// fp 是显式传入的浏览器画像。nil 表示「用全局画像」。
	//
	// 为什么必须有这个字段:window mock 里描述的浏览器必须和 25 字段
	// 描述的是同一台设备。多账号并发时读全局单例 —— 两个号会共用一份画像,
	// 或者请求中途全局画像被换掉,同一请求里两处指纹对不上。
	fp        *browserfp.Profile
	regs      map[string]any
	window    map[string]any
	done      bool
	resolved  string
	rejected  string
	stepCount int
	maxSteps  int
}
```

② `SolveDX` 改成薄封装,并新增 `SolveDXWith` + `newSolver`:

```go
// SolveDX 给定 requirementsToken (gAAAAAC<base64>~S) 和 dx 挑战,返回 turnstile response token。
// 画像取全局单例 —— 单账号场景的快捷方式。
// 多账号并发请用 SolveDXWith 显式传画像。
func SolveDX(requirementsToken, dx string) (string, error) {
	return SolveDXWith(requirementsToken, dx, nil)
}

// SolveDXWith 是 SolveDX 的显式画像版本。
// p 为 nil 时退回全局画像(等价于 SolveDX)。
func SolveDXWith(requirementsToken, dx string, p *browserfp.Profile) (string, error) {
	solver, err := newSolver(requirementsToken, dx, p)
	if err != nil {
		return "", err
	}
	return solver.solve(requirementsToken, dx)
}

// newSolver 造一个 solver。p 为 nil 时用全局画像。
func newSolver(requirementsToken, dx string, p *browserfp.Profile) (*turnstileSolver, error) {
	// 画像没初始化时 deriveBrowserHints 会解引用 nil。
	// EnsureInit 只在「还没有」的时候补一次,不会换掉已有画像。
	browserfp.EnsureInit()
	if p == nil {
		p = browserfp.Get()
	}
	if p == nil {
		p = &browserfp.Profile{}
	}
	profile, err := parseTurnstileRequirementsProfile(requirementsToken)
	if err != nil {
		return nil, err
	}
	return &turnstileSolver{
		profile:  profile,
		fp:       p,
		maxSteps: 50000,
	}, nil
}
```

③ `buildWindow` 里那一行(约 958 行)改成用 solver 的画像:

```go
	dpr := 1.0
	if fp := s.fp; fp != nil && fp.DevicePixelRatio > 0 {
		dpr = fp.DevicePixelRatio
	}
```

④ `deriveBrowserHints` 改成吃显式画像:

```go
// deriveBrowserHints 推导 client hints。
//
// fp 是显式传入的画像;nil 时降级成空画像(不能解引用 nil ——
// 崩在这里会把调用方一起带走)。
func deriveBrowserHints(ua, platform, vendor string, fp *browserfp.Profile) browserHints {
	if fp == nil {
		fp = &browserfp.Profile{}
	}
	hints := browserHints{
		sendClientHints: true,
		versionMajor:    "148",
		versionFull:     "148.0.0.0",
		platformName:    "Windows",
		platformVersion: "10.0.0",
		architecture:    "x86_64",
		vendor:          vendor,
		webGLVendor:     fp.WebGLUnmaskedVendor,
		webGLRenderer:   fp.WebGLUnmaskedRenderer,
	}
	// ...后面的逻辑不变,只是把里面原有的 browserfp.Get() 去掉
	// (函数体里现在只有上面这一处读 fp)。
}
```

⑤ `buildWindow` 里对 `deriveBrowserHints` 的调用(约 615 行)改成传画像:

```go
	browserHints := deriveBrowserHints(ua, platform, vendor, s.fp)
```

- [ ] **Step 5: 跑测试,确认通过**

Run: `go test ./internal/prooftoken/ ./internal/turnstile/ ./internal/browserfp/ -v`
Expected: PASS。

- [ ] **Step 6: 全仓库验证**

Run: `go build ./... && go vet ./... && go test ./... -count=1`
Expected: 全绿(`internal/auth`、`internal/register` 等既有包不能被改坏)。

- [ ] **Step 7: 提交**

```bash
git add internal/prooftoken internal/turnstile
git commit -m "feat(fingerprint): prooftoken/turnstile 支持显式指纹模板 —— 多账号并发不再共用全局画像"
```

---

## Task 3: `internal/imgapi` 骨架 —— Config / Client / 头 / sentinel / 额度

**Files:**
- Create: `internal/imgapi/imgapi.go`
- Create: `internal/imgapi/errors.go`
- Create: `internal/imgapi/sentinel.go`
- Create: `internal/imgapi/quota.go`
- Test: `internal/imgapi/imgapi_test.go`、`internal/imgapi/sentinel_test.go`、`internal/imgapi/quota_test.go`

**Interfaces:**
- Consumes: Task 1 的 `browserfp.Template`;Task 2 的 `prooftoken.NewConfigForTemplate`、`turnstile.SolveDXWith`;
  现有 `httpclient.AuroraHttpClient`、`httpclient/bogdanfinn`、`util.NewUUID`
- Produces:
```go
  package imgapi

  const DefaultBaseURL = "https://chatgpt.com"

  type Config struct {
      AccessToken string
      Proxy       string
      Fingerprint browserfp.Template
      DeviceID    string
      SessionID   string // 空则复用 DeviceID
      UserAgent   string // 空则用 Fingerprint.UA
  }

  type Client struct {
      HTTP    httpclient.AuroraHttpClient
      BaseURL string
      // ...unexported
  }
  func New(cfg Config) (*Client, error)

  type Quota struct {
      Remaining int
      ResetAt   time.Time
      HasLimit  bool
  }
  func (c *Client) Quota(ctx context.Context) (Quota, error)

  // errors.go
  var (
      ErrUnauthorized   = errors.New("imgapi: token 无效")
      ErrRateLimited    = errors.New("imgapi: 被限流")
      ErrForbidden      = errors.New("imgapi: 账号被封")
      ErrQuotaExhausted = errors.New("imgapi: 生图额度用完")
      ErrContentPolicy  = errors.New("imgapi: 内容策略拒绝")
  )
  type Error struct {
      Kind       error
      Status     int
      RetryAfter time.Duration
      ResetAt    time.Time
      Message    string
  }
  func (e *Error) Error() string
  func (e *Error) Unwrap() error
  func isKind(err error, kind error) bool
  func kindForStatus(status int) error
  func snippet(b []byte, n int) string
```

**Interfaces for later tasks:**
```go
  // sentinel.go
  type chatRequirements struct {
      Persona          string
      PrepareToken     string
      ProofRequired    bool
      ProofSeed        string
      ProofDifficulty  string
      ProofToken       string
      TurnstileRequired bool
      TurnstileDX      string
      TurnstileToken   string
  }
  func (c *Client) chatRequirementsToken(ctx context.Context) (*chatRequirements, string, error)
```

- [ ] **Step 1: 写失败测试**

创建 `internal/imgapi/imgapi_test.go`:

```go
package imgapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/httpclient/bogdanfinn"
)

func testTemplate(t *testing.T) browserfp.Template {
	t.Helper()
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Fatal("模板库缺 id=1")
	}
	return *tpl
}

// newTestClient 起一个假服务器,把 baseURL 指过去。
func newTestClient(t *testing.T, handler http.Handler) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	tpl := testTemplate(t)
	c, err := New(Config{
		AccessToken: "test-access-token",
		Fingerprint: tpl,
		DeviceID:    "device-under-test",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.BaseURL = srv.URL
	c.HTTP = bogdanfinn.NewStdClient()
	if c.HTTP.Err() != nil {
		t.Fatalf("tls client: %v", c.HTTP.Err())
	}
	return c, srv
}

func TestNew_RequiresTokenAndDeviceID(t *testing.T) {
	tpl := testTemplate(t)
	if _, err := New(Config{Fingerprint: tpl, DeviceID: "d"}); err == nil {
		t.Error("缺 AccessToken 应该报错")
	}
	if _, err := New(Config{AccessToken: "t", Fingerprint: tpl}); err == nil {
		t.Error("缺 DeviceID 应该报错")
	}
}

func TestNew_RequiresValidTemplate(t *testing.T) {
	if _, err := New(Config{AccessToken: "t", DeviceID: "d"}); err == nil {
		t.Error("缺 Fingerprint 模板应该报错")
	}
}

func TestNew_DefaultsUserAgentToTemplate(t *testing.T) {
	tpl := testTemplate(t)
	c, err := New(Config{AccessToken: "t", Fingerprint: tpl, DeviceID: "d"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.userAgent != tpl.UA {
		t.Errorf("UserAgent=%q,想要模板的 %q", c.userAgent, tpl.UA)
	}
}

// SessionID 留空时复用 DeviceID —— 头不能是空串。
func TestNew_SessionIDFallsBackToDeviceID(t *testing.T) {
	tpl := testTemplate(t)
	c, err := New(Config{AccessToken: "t", Fingerprint: tpl, DeviceID: "device-under-test"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.sessionID != "device-under-test" {
		t.Errorf("sessionID=%q,想要复用 device id", c.sessionID)
	}
}

// 请求头必须带模板的 UA / sec-ch-ua / oai-device-id / Authorization。
func TestRequestHeaders(t *testing.T) {
	tpl := testTemplate(t)
	c, err := New(Config{AccessToken: "test-access-token", Fingerprint: tpl, DeviceID: "device-under-test"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := c.headers("application/json")
	if h["Authorization"] != "Bearer test-access-token" {
		t.Errorf("Authorization=%q", h["Authorization"])
	}
	if h["User-Agent"] != tpl.UA {
		t.Errorf("User-Agent=%q,想要 %q", h["User-Agent"], tpl.UA)
	}
	if h["Oai-Device-Id"] != "device-under-test" {
		t.Errorf("Oai-Device-Id=%q", h["Oai-Device-Id"])
	}
	if h["Oai-Session-Id"] != "device-under-test" {
		t.Errorf("Oai-Session-Id=%q", h["Oai-Session-Id"])
	}
	if h["Oai-Client-Version"] != tpl.Profile.BuildID {
		t.Errorf("Oai-Client-Version=%q,想要 %q", h["Oai-Client-Version"], tpl.Profile.BuildID)
	}
	if !strings.Contains(h["Sec-Ch-Ua"], "148") {
		t.Errorf("Sec-Ch-Ua=%q,应该含 Chrome 主版本 148", h["Sec-Ch-Ua"])
	}
	if h["Origin"] != "https://chatgpt.com" {
		t.Errorf("Origin=%q", h["Origin"])
	}
	if h["Accept-Language"] != "en-US,en;q=0.9" {
		t.Errorf("Accept-Language=%q", h["Accept-Language"])
	}
	if h["Oai-Language"] != "en-US" {
		t.Errorf("Oai-Language=%q", h["Oai-Language"])
	}
}

// 每个客户端的请求头是独立的一份 —— 改一个不能影响另一个。
func TestHeaders_AreNotShared(t *testing.T) {
	tpl := testTemplate(t)
	c1, _ := New(Config{AccessToken: "t", Fingerprint: tpl, DeviceID: "d1"})
	c2, _ := New(Config{AccessToken: "t", Fingerprint: tpl, DeviceID: "d2"})
	h1 := c1.headers("application/json")
	h2 := c2.headers("application/json")
	if h1["Oai-Device-Id"] == h2["Oai-Device-Id"] {
		t.Error("两个客户端的头串了")
	}
	h1.Set("X-Test", "1")
	if _, ok := h2["X-Test"]; ok {
		t.Error("headers 复用了同一张 map")
	}
}

// 代理没生效必须报错,不能静默直连。
func TestNew_RejectsBadProxy(t *testing.T) {
	tpl := testTemplate(t)
	if _, err := New(Config{
		AccessToken: "t", Fingerprint: tpl, DeviceID: "d",
		Proxy: "://not-a-url",
	}); err == nil {
		t.Error("非法代理地址应该报错")
	}
}

// 上下文取消后不能继续发请求。
func TestPostJSON_RespectsContext(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("ctx 已取消,不该真的发请求")
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := c.postJSON(ctx, "/backend-api/conversation/init", c.headers("application/json"), map[string]any{}); err == nil {
		t.Error("ctx 取消后应该报错")
	}
}
```

创建 `internal/imgapi/quota_test.go`:

```go
package imgapi

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestQuota_ParsesImageGenLimit(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/conversation/init" {
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
  "default_model_slug": "auto",
  "limits_progress": [
    {"feature_name": "deep_research", "remaining": 5, "reset_after": "2026-12-31T05:42:33.504535+00:00"},
    {"feature_name": "image_gen", "remaining": 5, "reset_after": "2026-12-02T05:42:33.504559+00:00"}
  ]
}`))
	}))

	q, err := c.Quota(context.Background())
	if err != nil {
		t.Fatalf("Quota: %v", err)
	}
	if !q.HasLimit {
		t.Error("HasLimit 应该是 true")
	}
	if q.Remaining != 5 {
		t.Errorf("Remaining=%d,想要 5", q.Remaining)
	}
	want := time.Date(2026, 12, 2, 5, 42, 33, 0, time.UTC)
	if !q.ResetAt.Equal(want) {
		t.Errorf("ResetAt=%v,想要 %v", q.ResetAt, want)
	}
}

func TestQuota_NoImageGenLimit(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"limits_progress":[{"feature_name":"reason","remaining":20}]}`))
	}))
	q, err := c.Quota(context.Background())
	if err != nil {
		t.Fatalf("Quota: %v", err)
	}
	if q.HasLimit {
		t.Error("没有 image_gen 项时 HasLimit 应该是 false")
	}
}

func TestQuota_HTTPError(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"detail":"unauthorized"}`))
	}))
	_, err := c.Quota(context.Background())
	if err == nil {
		t.Fatal("401 应该报错")
	}
	if !isKind(err, ErrUnauthorized) {
		t.Errorf("错误类型不对:%v", err)
	}
}
```

创建 `internal/imgapi/sentinel_test.go`:

```go
package imgapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// prepare 返回 challenge,finalize 返回 token —— 整条 sentinel 流程跑通。
func TestChatRequirementsToken_FullFlow(t *testing.T) {
	var prepareBody map[string]string
	var finalizeBody map[string]string

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_ = json.NewDecoder(r.Body).Decode(&prepareBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
  "persona": "chatgpt-freeaccount",
  "prepare_token": "prepare-token-abc",
  "proofofwork": {"required": false},
  "turnstile": {"required": false}
}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_ = json.NewDecoder(r.Body).Decode(&finalizeBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token": "chat-requirements-token-xyz", "expire_after": 540}`))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	ch, tok, err := c.chatRequirementsToken(context.Background())
	if err != nil {
		t.Fatalf("chatRequirementsToken: %v", err)
	}
	if tok != "chat-requirements-token-xyz" {
		t.Errorf("token=%q", tok)
	}
	if ch.Persona != "chatgpt-freeaccount" {
		t.Errorf("persona=%q", ch.Persona)
	}
	if prepareBody["p"] == "" {
		t.Error("prepare 请求体里没有 p(requirements token)")
	}
	if !strings.HasPrefix(prepareBody["p"], "gAAAAAC") {
		t.Errorf("p 的形状不对:%.20q", prepareBody["p"])
	}
	if finalizeBody["prepare_token"] != "prepare-token-abc" {
		t.Errorf("finalize 没带上 prepare_token:%v", finalizeBody)
	}
}

// prepare 报 403 → 语义化成 ErrForbidden。
func TestChatRequirementsToken_PrepareFails(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"nope"}`))
	}))
	_, _, err := c.chatRequirementsToken(context.Background())
	if err == nil {
		t.Fatal("prepare 403 应该报错")
	}
	if !isKind(err, ErrForbidden) {
		t.Errorf("错误类型不对:%v", err)
	}
}
```

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./internal/imgapi/ -v`
Expected: FAIL —— 包不存在(`no Go files` / `undefined: New`)。

- [ ] **Step 3: 实现 `imgapi.go`**

创建 `internal/imgapi/imgapi.go`:

```go
// Package imgapi 是 chatgpt.com 生图能力的纯协议客户端。
//
// 它**不**管账号池、不管限流、不管网关 —— 只做一件事:
// 拿一份账号身份(AccessToken + 指纹模板 + DeviceID),
// 调 chatgpt.com 的生图端点,把图片字节取回来。
//
// 协议形状见 docs/superpowers/specs/2026-12-01-gpt-img2-gateway-platform-design.md §9。
package imgapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/httpclient/bogdanfinn"
	"gptrgtry/internal/util"
)

// DefaultBaseURL 是 chatgpt.com 的后端根。
const DefaultBaseURL = "https://chatgpt.com"

// chatgptBuildNumber 是 chatgpt.com 前端的构建号。
// 抓包对齐:浏览器发的是这个值,服务端会拿它做版本校验。
const chatgptBuildNumber = "7823760"

// Config 是一个账号的会话身份。
//
// Fingerprint 是**整体**传的画像,不是零散字段 ——
// 拆开就一定会配错(UA 说 Chrome 148 而 sec-ch-ua 说 146、
// 屏幕尺寸和 turnstile 的 window mock 对不上)。
type Config struct {
	// AccessToken 是 ChatGPT 的 access token。
	AccessToken string
	// Proxy 是 HTTP/SOCKS 代理地址,空表示直连。
	Proxy string
	// Fingerprint 是这个账号绑定的指纹模板。
	Fingerprint browserfp.Template
	// DeviceID 是每号唯一的设备标识:
	// 进 25 字段 [14]、oai-device-id 请求头。
	// 同一账号必须一直用同一个 —— 变了就像换了一台设备登这个号。
	DeviceID string
	// SessionID 是会话 id,进 oai-session-id 请求头。
	// 留空则复用 DeviceID(上游对这个头没有强要求,
	// 但不能是空串 —— 空串会被当成没有会话)。
	//
	// 注意:它**不进** 25 字段 [14] —— chatgpt.com 域的 [14] 是 DeviceID,
	// 所以 prooftoken 那边 SessionID 必须留空。
	SessionID string
	// UserAgent 覆盖模板的 UA,一般不填。
	UserAgent string
}

// Client 是生图客户端。
//
// 每个账号一个 Client:HTTP 客户端带 cookie jar,绑定一个出口 IP。
type Client struct {
	// HTTP 是实际发请求的客户端(可替换,测试用)。
	HTTP httpclient.AuroraHttpClient
	// BaseURL 是后端根(可替换,测试用)。
	BaseURL string

	accessToken string
	proxy       string
	fingerprint browserfp.Template
	deviceID    string
	sessionID   string
	userAgent   string
}

// New 构造客户端。
func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.AccessToken) == "" {
		return nil, errors.New("imgapi: AccessToken 不能为空")
	}
	if strings.TrimSpace(cfg.DeviceID) == "" {
		return nil, errors.New("imgapi: DeviceID 不能为空")
	}
	if cfg.Fingerprint.ID <= 0 {
		return nil, errors.New("imgapi: Fingerprint 必须是有效的模板")
	}
	ua := cfg.UserAgent
	if ua == "" {
		ua = cfg.Fingerprint.UA
	}
	if ua == "" {
		ua = util.FixedUserAgent
	}
	sessionID := cfg.SessionID
	if sessionID == "" {
		sessionID = cfg.DeviceID
	}

	httpClient := bogdanfinn.NewStdClient()
	if err := httpClient.Err(); err != nil {
		return nil, fmt.Errorf("imgapi: tls client: %w", err)
	}
	if cfg.Proxy != "" {
		if err := httpClient.SetProxy(cfg.Proxy); err != nil {
			return nil, fmt.Errorf("imgapi: set proxy: %w", err)
		}
		// 上游 SetProxy 解析失败会**静默回退直连**并返回 nil,
		// 所以必须核对真正生效的代理是不是它 —— 不一致就直接报错。
		if got := httpClient.GetProxy(); got != cfg.Proxy {
			return nil, fmt.Errorf("imgapi: proxy not applied (want %s, got %q)",
				redactProxy(cfg.Proxy), redactProxy(got))
		}
	}

	return &Client{
		HTTP:        httpClient,
		BaseURL:     DefaultBaseURL,
		accessToken: cfg.AccessToken,
		proxy:       cfg.Proxy,
		fingerprint: cfg.Fingerprint,
		deviceID:    cfg.DeviceID,
		sessionID:   sessionID,
		userAgent:   ua,
	}, nil
}

// headers 组装 chatgpt.com 侧的请求头。
func (c *Client) headers(accept string) httpclient.AuroraHeaders {
	return httpclient.AuroraHeaders{
		"Accept":                  accept,
		"Accept-Language":         acceptLanguage(c.fingerprint.Profile.Language),
		"Oai-Language":            c.fingerprint.Profile.Language,
		"Origin":                  "https://chatgpt.com",
		"Referer":                 "https://chatgpt.com/",
		"Sec-Ch-Ua":               secCHUA(c.userAgent),
		"Sec-Ch-Ua-Mobile":        "?0",
		"Sec-Ch-Ua-Platform":      secCHUAPlatform(c.fingerprint.Profile.Platform),
		"Priority":                "u=1, i",
		"Sec-Fetch-Dest":          "empty",
		"Sec-Fetch-Mode":          "cors",
		"Sec-Fetch-Site":          "same-origin",
		"User-Agent":              c.userAgent,
		"Oai-Client-Build-Number": chatgptBuildNumber,
		"Oai-Client-Version":      c.fingerprint.Profile.BuildID,
		"Oai-Device-Id":           c.deviceID,
		"Oai-Session-Id":          c.sessionID,
		"Authorization":           "Bearer " + c.accessToken,
	}
}

// chromeVersionRe 从 UA 里取 Chrome 主版本。
var chromeVersionRe = regexp.MustCompile(`Chrome/(\d+)`)

// secCHUA 按 UA 里的 Chrome 版本拼 sec-ch-ua 头。
//
// GREASE 品牌位固定用抓包看到的那个值 —— 换个写法服务端会当成别的浏览器。
func secCHUA(ua string) string {
	v := "148"
	if m := chromeVersionRe.FindStringSubmatch(ua); m != nil {
		v = m[1]
	}
	return `"Chromium";v="` + v + `", "Google Chrome";v="` + v + `", "Not/A)Brand";v="99"`
}

// secCHUAPlatform 按 navigator.platform 拼 sec-ch-ua-platform。
func secCHUAPlatform(platform string) string {
	switch platform {
	case "MacIntel":
		return `"macOS"`
	case "Linux x86_64", "Linux armv8l", "Linux i686":
		return `"Linux"`
	default:
		return `"Windows"`
	}
}

// acceptLanguage 拼 Accept-Language 头:"en-US,en;q=0.9"。
//
// 注意区分两个东西:
//   - navigator.languages = ["en-US","en"] —— 池子里的 JoinList("en-US,en")
//   - Accept-Language 头 = "en-US,en;q=0.9" —— 带 q 值
func acceptLanguage(code string) string {
	parts := strings.Split(browserfp.LanguageJoin(code), ",")
	if len(parts) < 2 {
		return browserfp.LanguageJoin(code)
	}
	return parts[0] + "," + parts[1] + ";q=0.9"
}

// redactProxy 把代理地址里的账号密码脱敏。
func redactProxy(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "***"
	}
	if u.User != nil {
		u.User = url.UserPassword(u.User.Username(), "xxxxx")
	}
	return u.String()
}

// postJSON 发一个 JSON POST,返回状态码和原始响应体。
func (c *Client) postJSON(ctx context.Context, path string, h httpclient.AuroraHeaders, payload any) (int, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, fmt.Errorf("imgapi: marshal: %w", err)
	}
	h = cloneHeaders(h)
	h.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+path, h, nil, bytes.NewReader(buf))
	if err != nil {
		return 0, nil, fmt.Errorf("imgapi: post %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("imgapi: read %s: %w", path, err)
	}
	return resp.StatusCode, raw, nil
}

// cloneHeaders 复制一份头,避免改到调用方那份。
func cloneHeaders(h httpclient.AuroraHeaders) httpclient.AuroraHeaders {
	out := make(httpclient.AuroraHeaders, len(h))
	for k, v := range h {
		out[k] = v
	}
	return out
}
```

- [ ] **Step 4: 实现 `errors.go`**

创建 `internal/imgapi/errors.go`:

```go
package imgapi

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// 上游错误的五种语义分类。
//
// 账号池靠这些分类决定:换号、冷却、续期、还是打标签。
var (
	// ErrUnauthorized token 失效 —— 走 refresh 续期。
	ErrUnauthorized = errors.New("imgapi: token 无效")
	// ErrRateLimited 被速率限制 —— 短冷却后重试。
	ErrRateLimited = errors.New("imgapi: 被限流")
	// ErrForbidden 账号侧被拒(封禁/风控) —— 换号并累计次数。
	ErrForbidden = errors.New("imgapi: 账号被封")
	// ErrQuotaExhausted 生图额度用完 —— 等 reset_at。
	ErrQuotaExhausted = errors.New("imgapi: 生图额度用完")
	// ErrContentPolicy 内容策略拒绝 —— 调用方的锅,不该换号。
	ErrContentPolicy = errors.New("imgapi: 内容策略拒绝")
)

// Error 是带语义分类的上游错误。
type Error struct {
	// Kind 是上面五个之一。
	Kind error
	// Status 是上游的 HTTP 状态码(0 表示不是 HTTP 错误)。
	Status int
	// RetryAfter 是上游建议的等待时长(429 用)。
	RetryAfter time.Duration
	// ResetAt 是额度重置时刻(额度用完用)。
	ResetAt time.Time
	// Message 是上游原文(已截断)。
	Message string
}

func (e *Error) Error() string {
	var b strings.Builder
	b.WriteString("imgapi: ")
	if e.Kind != nil {
		b.WriteString(e.Kind.Error())
	} else {
		b.WriteString("上游错误")
	}
	if e.Status != 0 {
		fmt.Fprintf(&b, " (HTTP %d)", e.Status)
	}
	if e.RetryAfter > 0 {
		fmt.Fprintf(&b, " retry_after=%s", e.RetryAfter)
	}
	if !e.ResetAt.IsZero() {
		fmt.Fprintf(&b, " reset_at=%s", e.ResetAt.UTC().Format(time.RFC3339))
	}
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	return b.String()
}

// Unwrap 让 errors.Is(err, ErrRateLimited) 能用。
func (e *Error) Unwrap() error { return e.Kind }

// isKind 判断 err 是不是某一类。
func isKind(err error, kind error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind == kind
	}
	return false
}

// kindForStatus 把 HTTP 状态码映射成语义分类。
func kindForStatus(status int) error {
	switch status {
	case http.StatusUnauthorized:
		return ErrUnauthorized
	case http.StatusForbidden:
		return ErrForbidden
	case http.StatusTooManyRequests:
		return ErrRateLimited
	}
	return nil
}

// httpError 把非 2xx 响应变成带分类的错误。
func (c *Client) httpError(path string, status int, raw []byte) error {
	return &Error{
		Kind:    kindForStatus(status),
		Status:  status,
		Message: fmt.Sprintf("%s: %s", path, snippet(raw, 300)),
	}
}

// snippet 截断响应体,按 rune 切(不劈 UTF-8)。
func snippet(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
```

- [ ] **Step 5: 实现 `sentinel.go`**

创建 `internal/imgapi/sentinel.go`:

```go
package imgapi

import (
	"context"
	"encoding/json"
	"fmt"

	"gptrgtry/internal/prooftoken"
	"gptrgtry/internal/turnstile"
)

// chatRequirements 是 chat-requirements/prepare + finalize 的结果。
type chatRequirements struct {
	Persona      string
	PrepareToken string

	// ProofRequired / ProofSeed / ProofDifficulty 来自 proofofwork 段。
	ProofRequired   bool
	ProofSeed       string
	ProofDifficulty string
	// ProofToken 是解出来的 PoW 结果(finalize 时带上去)。
	ProofToken string

	// TurnstileRequired / TurnstileDX 来自 turnstile 段。
	TurnstileRequired bool
	TurnstileDX       string
	// TurnstileToken 是解出来的 turnstile 结果。
	TurnstileToken string
}

// chatRequirementsToken 跑完整的 sentinel 流程:
// prepare → 解 PoW / turnstile → finalize,返回 chat-requirements token。
//
// 这个 token 只有 540 秒有效期(expire_after),长任务要能重跑,
// 不能把过期的 token 缓存起来用。
func (c *Client) chatRequirementsToken(ctx context.Context) (*chatRequirements, string, error) {
	// ⚠️ 必须用账号自己的画像:DeviceID 和模板都是账号级的。
	// prooftoken.NewConfig 会随机 DeviceID、硬编码时区 —— 不能用。
	proofCfg := prooftoken.NewConfigForTemplate(c.fingerprint, c.deviceID)
	requirements := proofCfg.GenerateRequirementsToken()

	h := c.headers("application/json")
	status, raw, err := c.postJSON(ctx, "/backend-api/sentinel/chat-requirements/prepare", h,
		map[string]string{"p": requirements})
	if err != nil {
		return nil, "", err
	}
	if status != 200 {
		return nil, "", c.httpError("/backend-api/sentinel/chat-requirements/prepare", status, raw)
	}

	var resp struct {
		Persona      string `json:"persona"`
		PrepareToken string `json:"prepare_token"`
		Proof        struct {
			Required   bool   `json:"required"`
			Seed       string `json:"seed"`
			Difficulty string `json:"difficulty"`
		} `json:"proofofwork"`
		Turnstile struct {
			Required bool   `json:"required"`
			DX       string `json:"dx"`
		} `json:"turnstile"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, "", fmt.Errorf("imgapi: parse prepare: %w", err)
	}
	ch := &chatRequirements{
		Persona:           resp.Persona,
		PrepareToken:      resp.PrepareToken,
		ProofRequired:     resp.Proof.Required,
		ProofSeed:         resp.Proof.Seed,
		ProofDifficulty:   resp.Proof.Difficulty,
		TurnstileRequired: resp.Turnstile.Required,
		TurnstileDX:       resp.Turnstile.DX,
	}
	if ch.PrepareToken == "" {
		return nil, "", fmt.Errorf("imgapi: prepare 没返回 prepare_token")
	}

	payload := map[string]string{"prepare_token": ch.PrepareToken}
	if ch.ProofRequired {
		ch.ProofToken = prooftoken.SolveProofToken(ch.ProofSeed, ch.ProofDifficulty, c.userAgent)
		if ch.ProofToken == "" {
			return nil, "", fmt.Errorf("imgapi: proof token 解不出来")
		}
		payload["proofofwork"] = ch.ProofToken
	}
	if ch.TurnstileRequired && ch.TurnstileDX != "" {
		// ⚠️ 必须传显式画像:window mock 要和 25 字段说的是同一台设备。
		ts, err := turnstile.SolveDXWith(requirements, ch.TurnstileDX, &c.fingerprint.Profile)
		if err != nil {
			return nil, "", fmt.Errorf("imgapi: solve turnstile: %w", err)
		}
		if ts == "" {
			return nil, "", fmt.Errorf("imgapi: turnstile token 解不出来")
		}
		ch.TurnstileToken = ts
		payload["turnstile"] = ts
	}

	status, raw, err = c.postJSON(ctx, "/backend-api/sentinel/chat-requirements/finalize", h, payload)
	if err != nil {
		return nil, "", err
	}
	if status != 200 {
		return nil, "", c.httpError("/backend-api/sentinel/chat-requirements/finalize", status, raw)
	}
	var fin struct {
		Token       string `json:"token"`
		ExpireAfter int    `json:"expire_after"`
	}
	if err := json.Unmarshal(raw, &fin); err != nil {
		return nil, "", fmt.Errorf("imgapi: parse finalize: %w", err)
	}
	if fin.Token == "" {
		return nil, "", fmt.Errorf("imgapi: finalize 没返回 token")
	}
	return ch, fin.Token, nil
}
```

- [ ] **Step 6: 实现 `quota.go`**

创建 `internal/imgapi/quota.go`:

```go
package imgapi

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Quota 是一个账号的生图额度。
type Quota struct {
	// Remaining 是剩余可生成次数。
	Remaining int
	// ResetAt 是额度重置时刻(上游给的是 UTC)。
	ResetAt time.Time
	// HasLimit 表示上游给了 image_gen 这一项。
	// false = 上游没报限额(可能是不限量的套餐)。
	HasLimit bool
}

// Quota 查生图额度。**不消耗生图次数** —— 上游的 /conversation/init
// 只是返回当前额度和重置时间,所以可以放心用来做配额调度。
func (c *Client) Quota(ctx context.Context) (Quota, error) {
	h := c.headers("application/json")
	status, raw, err := c.postJSON(ctx, "/backend-api/conversation/init", h, map[string]any{
		"gizmo_id":                nil,
		"requested_default_model": nil,
		"conversation_id":         nil,
		"timezone_offset_min":     c.tzOffsetMin(),
	})
	if err != nil {
		return Quota{}, err
	}
	if status != 200 {
		return Quota{}, c.httpError("/backend-api/conversation/init", status, raw)
	}

	var resp struct {
		LimitsProgress []struct {
			FeatureName string `json:"feature_name"`
			Remaining   *int   `json:"remaining"`
			ResetAfter  string `json:"reset_after"`
		} `json:"limits_progress"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return Quota{}, fmt.Errorf("imgapi: parse conversation init: %w", err)
	}
	for _, it := range resp.LimitsProgress {
		if it.FeatureName != "image_gen" {
			continue
		}
		q := Quota{HasLimit: true}
		if it.Remaining != nil {
			q.Remaining = *it.Remaining
		}
		if it.ResetAfter != "" {
			if t, err := time.Parse(time.RFC3339Nano, it.ResetAfter); err == nil {
				q.ResetAt = t
			}
		}
		return q, nil
	}
	return Quota{}, nil
}

// tzOffsetMin 返回该账号时区**当前生效**的分钟偏移(用于上游的 timezone_offset_min)。
//
// 用 CurrentTimezoneOffset 而不是 Profile.TimezoneOffset:后者存的是标准时
// 偏移(纽约 -300 / 洛杉矶 -480),夏令时期间与真实浏览器差 60 分钟。
func (c *Client) tzOffsetMin() int {
	return c.fingerprint.CurrentTimezoneOffset()
}
```

- [ ] **Step 7: 跑测试,确认通过**

Run: `go test ./internal/imgapi/ -v`
Expected: 全 PASS。

- [ ] **Step 8: 提交**

```bash
git add internal/imgapi
git commit -m "feat(imgapi): 生图客户端骨架 —— 账号身份、chat-requirements sentinel、额度查询、错误分类底座"
```

---

## Task 4: `internal/imgapi` 的会话 + SSE + 资产两跳下载

**Files:**
- Create: `internal/imgapi/conversation.go`
- Create: `internal/imgapi/sse.go`
- Create: `internal/imgapi/assets.go`
- Test: `internal/imgapi/conversation_test.go`、`internal/imgapi/sse_test.go`、`internal/imgapi/assets_test.go`

**Interfaces:**
- Consumes: Task 3 的 `Client`、`chatRequirementsToken`、`httpError`
- Produces:
```go
  // conversation.go
  type GenerateOptions struct {
      Prompt string
      Model  string // 空 => "auto"
  }
  type Result struct {
      ConversationID string
      Images         []Image
      Text           string
  }
  type Image struct {
      FileID   string
      Filename string
      MIME     string
      Data     []byte
  }
  func (c *Client) Generate(ctx context.Context, opts GenerateOptions) (*Result, error)

  // sse.go
  type streamEvent struct {
      Type           string
      MessageType    string
      ConversationID string
      Assets         []assetPointer
      Text           string
  }
  type assetPointer struct {
      Scheme string // "file-service" 或 "sediment"
      ID     string
  }
  func parseSSE(r io.Reader) ([]streamEvent, error)

  // assets.go
  func (c *Client) downloadAsset(ctx context.Context, conversationID string, a assetPointer) (Image, error)
```

**背景(两跳,踩过的坑):**
1. 第一个端点返回 **JSON**,里面有 `download_url` —— 它**不是**图片字节。
2. 再拿 `download_url` 去 estuary 取字节才是图。
3. **estuary 不能带 `Origin` / `Sec-Fetch-*` 头** —— 带了返回 404(magpie 踩过)。
   谁「顺手补全 header」谁就把它弄坏,所以这里必须单独组装一份只带 UA 的头。

- [ ] **Step 1: 写失败测试**

创建 `internal/imgapi/sse_test.go`:

```go
package imgapi

import (
	"strings"
	"testing"
)

func TestParseSSE_ExtractsAssetsAndText(t *testing.T) {
	raw := strings.Join([]string{
		`data: {"type":"message_marker","message_type":"next"}`,
		``,
		`data: {"conversation_id":"conv-123","message":{"content":{"content_type":"text","parts":["hello world"]}}}`,
		``,
		`data: {"message":{"content":{"content_type":"image_asset_pointer","asset_pointer":"sediment://file_abc123"}}}`,
		``,
		`data: {"message":{"content":{"content_type":"image_asset_pointer","asset_pointer":"file-service://file_xyz789"}}}`,
		``,
		`data: [DONE]`,
		``,
	}, "\n")

	events, err := parseSSE(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parseSSE: %v", err)
	}
	var gotAssets []assetPointer
	var gotText, gotConv string
	var types []string
	for _, ev := range events {
		gotAssets = append(gotAssets, ev.Assets...)
		gotText += ev.Text
		if ev.ConversationID != "" && gotConv == "" {
			gotConv = ev.ConversationID
		}
		types = append(types, ev.Type)
	}
	if len(gotAssets) != 2 {
		t.Fatalf("拿到 %d 个资产,想要 2:%v", len(gotAssets), gotAssets)
	}
	if gotAssets[0].Scheme != "sediment" || gotAssets[0].ID != "file_abc123" {
		t.Errorf("资产0=%+v", gotAssets[0])
	}
	if gotAssets[1].Scheme != "file-service" || gotAssets[1].ID != "file_xyz789" {
		t.Errorf("资产1=%+v", gotAssets[1])
	}
	if !strings.Contains(gotText, "hello world") {
		t.Errorf("文本=%q", gotText)
	}
	if gotConv != "conv-123" {
		t.Errorf("conversation_id=%q", gotConv)
	}
	if len(types) != 5 {
		t.Errorf("事件数=%d,想要 5:%v", len(types), types)
	}
}

// 真实上游的事件大多**没有** type 字段 —— 消息类型在 message_type 里。
func TestParseSSE_MessageTypeWithoutType(t *testing.T) {
	raw := `data: {"message_type":"next","message":{"content":{"content_type":"text","parts":["x"]}}}`
	events, err := parseSSE(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parseSSE: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("事件数=%d", len(events))
	}
	if events[0].MessageType != "next" {
		t.Errorf("MessageType=%q", events[0].MessageType)
	}
	if events[0].Type == "" {
		t.Error("Type 应该被填成 \"(no type)\" 之类的占位,不能是空串")
	}
}

func TestParseSSE_IgnoresBadJSON(t *testing.T) {
	raw := "data: {not json\n\ndata: [DONE]\n"
	events, err := parseSSE(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parseSSE 不该因为坏 JSON 报错:%v", err)
	}
	if len(events) != 0 {
		t.Errorf("坏 JSON 不该产生事件,拿到 %d 个", len(events))
	}
}
```

创建 `internal/imgapi/conversation_test.go`:

```go
package imgapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// 端到端(假服务器):prepare → conversation → SSE → 两跳下载 → 图片字节。
func TestGenerate_EndToEnd(t *testing.T) {
	var convBody map[string]any
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-image-bytes")

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"persona":"chatgpt-freeaccount","prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt","expire_after":540}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &convBody)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(
				"data: {\"conversation_id\":\"conv-9\",\"message\":{\"content\":{\"content_type\":\"image_asset_pointer\",\"asset_pointer\":\"sediment://file_1\"}}}\n\n" +
					"data: [DONE]\n\n"))
		case "/backend-api/conversation/conv-9/attachment/file_1/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"` + "http://" + r.Host +
				`/backend-api/estuary/content?id=file_1&sig=s"}`))
		case "/backend-api/estuary/content":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	res, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.ConversationID != "conv-9" {
		t.Errorf("ConversationID=%q", res.ConversationID)
	}
	if len(res.Images) != 1 {
		t.Fatalf("拿到 %d 张图,想要 1", len(res.Images))
	}
	if string(res.Images[0].Data) != string(pngBytes) {
		t.Errorf("图片字节不对:%q", res.Images[0].Data)
	}
	if res.Images[0].FileID != "file_1" {
		t.Errorf("FileID=%q", res.Images[0].FileID)
	}
	if res.Images[0].MIME != "image/png" {
		t.Errorf("MIME=%q", res.Images[0].MIME)
	}

	// 请求体必须带 picture_v2 的 system_hints —— 不带就不走生图。
	hints, _ := convBody["system_hints"].([]any)
	found := false
	for _, h := range hints {
		if h == "picture_v2" {
			found = true
		}
	}
	if !found {
		t.Errorf("system_hints 里没有 picture_v2:%v", convBody["system_hints"])
	}
}

// 请求体里 model 必须是 "auto"(上游只认这个 slug)。
func TestGenerate_UsesAutoModel(t *testing.T) {
	var convBody map[string]any
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt"}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &convBody)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		}
	}))

	_, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if convBody["model"] != "auto" {
		t.Errorf("model=%v,想要 auto", convBody["model"])
	}
}

// 空提示词直接报错,不该打上游。
func TestGenerate_RejectsEmptyPrompt(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("空提示词不该打上游")
	}))
	if _, err := c.Generate(context.Background(), GenerateOptions{}); err == nil {
		t.Error("空提示词应该报错")
	}
}
```

创建 `internal/imgapi/assets_test.go`:

```go
package imgapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestDownloadAsset_TwoHops(t *testing.T) {
	var estuaryHeaders http.Header
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake")

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/files/file_abc/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"success","download_url":"` +
				`http://` + r.Host + `/backend-api/estuary/content?id=file_abc&sig=xyz","file_name":"cat.png","mime_type":"image/png"}`))
		case "/backend-api/estuary/content":
			estuaryHeaders = r.Header.Clone()
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	img, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_abc"})
	if err != nil {
		t.Fatalf("downloadAsset: %v", err)
	}
	if string(img.Data) != string(pngBytes) {
		t.Errorf("图片字节不对:%q", img.Data)
	}
	if img.Filename != "cat.png" {
		t.Errorf("Filename=%q", img.Filename)
	}
	if img.MIME != "image/png" {
		t.Errorf("MIME=%q", img.MIME)
	}
	if img.FileID != "file_abc" {
		t.Errorf("FileID=%q", img.FileID)
	}

	// ⚠️ estuary 不能带 Origin / Sec-Fetch-* —— 带了上游会 404。
	if estuaryHeaders.Get("Origin") != "" {
		t.Error("estuary 请求带了 Origin 头 —— 上游会返回 404")
	}
	if estuaryHeaders.Get("Sec-Fetch-Mode") != "" {
		t.Error("estuary 请求带了 Sec-Fetch-Mode 头 —— 上游会返回 404")
	}
	if estuaryHeaders.Get("User-Agent") == "" {
		t.Error("estuary 请求必须带 User-Agent")
	}
}

// sediment:// 的资产要用 conversation_id 拼路径。
func TestDownloadAsset_SedimentUsesConversationPath(t *testing.T) {
	var gotPath string
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/conversation/conv-42/attachment/file_s/download":
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"http://` + r.Host +
				`/backend-api/estuary/content?id=x&sig=y"}`))
		case "/backend-api/estuary/content":
			_, _ = w.Write([]byte("\x89PNG fake"))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	_, err := c.downloadAsset(context.Background(), "conv-42", assetPointer{Scheme: "sediment", ID: "file_s"})
	if err != nil {
		t.Fatalf("downloadAsset: %v", err)
	}
	want := "/backend-api/conversation/conv-42/attachment/file_s/download"
	if gotPath != want {
		t.Errorf("路径=%q,想要 %q", gotPath, want)
	}
}

// 上游没给 file_name 时,文件名留空、内容类型回退到 Content-Type。
func TestDownloadAsset_FallsBackToContentType(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/files/file_x/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"http://` + r.Host +
				`/backend-api/estuary/content?id=x&sig=y"}`))
		case "/backend-api/estuary/content":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("fake"))
		}
	}))
	img, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_x"})
	if err != nil {
		t.Fatalf("downloadAsset: %v", err)
	}
	if img.Filename != "" {
		t.Errorf("Filename=%q,上游没给就该是空", img.Filename)
	}
	if img.MIME != "image/jpeg" {
		t.Errorf("MIME=%q,想要 image/jpeg", img.MIME)
	}
}

func TestDownloadAsset_URLError(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"not found"}`))
	}))
	_, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_x"})
	if err == nil {
		t.Fatal("404 应该报错")
	}
	if strings.Contains(err.Error(), "Bearer") {
		t.Error("错误信息里不能出现凭据")
	}
}
```

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./internal/imgapi/ -v`
Expected: FAIL —— `undefined: parseSSE`、`undefined: Generate`、`undefined: downloadAsset`。

- [ ] **Step 3: 实现 `sse.go`**

创建 `internal/imgapi/sse.go`:

```go
package imgapi

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
)

// assetPointer 是图片资产指针。
//
// 上游有两种前缀,都要认:
//   - "file-service://file_xxx" —— 文件服务
//   - "sediment://file_xxx"      —— 会话附件
type assetPointer struct {
	Scheme string // "file-service" 或 "sediment"
	ID     string
}

// streamEvent 是 SSE 里的一个事件。
type streamEvent struct {
	// Type 是事件的 type 字段。真实上游**大多数事件没有 type**,
	// 这时这里是 "(no type)" —— 判断事件种类要靠 MessageType。
	Type string
	// MessageType 是 message_type 字段(next / message_complete / …)。
	MessageType string
	// ConversationID 是会话 id,出现在部分事件里。
	ConversationID string
	// Assets 是这个事件里带的图片资产指针。
	Assets []assetPointer
	// Text 是这个事件里的文本内容。
	Text string
}

// parseSSE 读 SSE 流,逐个 data: 帧解析成事件。
//
// 上游的帧可能不是合法 JSON(比如心跳),坏帧直接跳过 ——
// 一帧坏了不该让整个生图失败。
func parseSSE(r io.Reader) ([]streamEvent, error) {
	var out []streamEvent
	sc := bufio.NewScanner(r)
	// SSE 帧可能很大(图片元数据),把 buffer 上限放宽。
	sc.Buffer(make([]byte, 0, 1<<20), 8<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var raw any
		if err := json.Unmarshal([]byte(payload), &raw); err != nil {
			continue
		}
		ev := streamEvent{Type: "(no type)"}
		if m, ok := raw.(map[string]any); ok {
			if v, ok := m["type"].(string); ok && v != "" {
				ev.Type = v
			}
			if v, ok := m["message_type"].(string); ok {
				ev.MessageType = v
			}
			if v, ok := m["conversation_id"].(string); ok {
				ev.ConversationID = v
			}
			ev.Assets = collectAssets(m)
			ev.Text = collectText(m)
		}
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return out, err
	}
	return out, nil
}

// collectAssets 递归找出所有 image_asset_pointer。
func collectAssets(v any) []assetPointer {
	var out []assetPointer
	walk(v, func(x any) {
		m, ok := x.(map[string]any)
		if !ok {
			return
		}
		if m["content_type"] != "image_asset_pointer" {
			return
		}
		ap, _ := m["asset_pointer"].(string)
		switch {
		case strings.HasPrefix(ap, "file-service://"):
			out = append(out, assetPointer{Scheme: "file-service", ID: strings.TrimPrefix(ap, "file-service://")})
		case strings.HasPrefix(ap, "sediment://"):
			out = append(out, assetPointer{Scheme: "sediment", ID: strings.TrimPrefix(ap, "sediment://")})
		}
	})
	return out
}

// collectText 递归找出所有 content_type=text 的 parts 文本。
func collectText(v any) string {
	var b strings.Builder
	walk(v, func(x any) {
		m, ok := x.(map[string]any)
		if !ok {
			return
		}
		if m["content_type"] != "text" {
			return
		}
		parts, ok := m["parts"].([]any)
		if !ok {
			return
		}
		for _, p := range parts {
			if s, ok := p.(string); ok && s != "" {
				b.WriteString(s)
			}
		}
	})
	return b.String()
}

// walk 深度优先遍历任意 JSON 结构。
func walk(v any, fn func(any)) {
	fn(v)
	switch t := v.(type) {
	case map[string]any:
		for _, x := range t {
			walk(x, fn)
		}
	case []any:
		for _, x := range t {
			walk(x, fn)
		}
	}
}
```

- [ ] **Step 4: 实现 `conversation.go`**

创建 `internal/imgapi/conversation.go`:

```go
package imgapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/util"
)

// GenerateOptions 是一次生图的参数。
type GenerateOptions struct {
	// Prompt 是提示词。
	Prompt string
	// Model 是模型 slug,空表示 "auto"。
	//
	// ⚠️ 上游只认 "auto"(gpt-image-2 这类名字会被换算成 auto)。
	Model string
}

// Result 是一次生图的结果。
type Result struct {
	// ConversationID 是上游的会话 id。
	ConversationID string
	// Images 是下载好的图片。
	Images []Image
	// Text 是上游返回的文本(正常是空的;被拒绝时是拒绝说明)。
	Text string
}

// Image 是一张生成好的图片。
type Image struct {
	// FileID 是上游的资产 id。
	FileID string
	// Filename 上游给了就有,没给就是空串。
	Filename string
	// MIME 是图片类型。上游没给就从 Content-Type 推。
	MIME string
	// Data 是图片字节。
	Data []byte
}

// Generate 生成一张图片。
func (c *Client) Generate(ctx context.Context, opts GenerateOptions) (*Result, error) {
	if opts.Prompt == "" {
		return nil, fmt.Errorf("imgapi: prompt 不能为空")
	}
	ch, chatToken, err := c.chatRequirementsToken(ctx)
	if err != nil {
		return nil, err
	}

	h := c.headers("*/*")
	h.Set("OpenAI-Sentinel-Chat-Requirements-Token", chatToken)
	if ch.ProofToken != "" {
		h.Set("OpenAI-Sentinel-Proof-Token", ch.ProofToken)
	}
	if ch.TurnstileToken != "" {
		h.Set("OpenAI-Sentinel-Turnstile-Token", ch.TurnstileToken)
	}

	conduit, err := c.prepareConversation(ctx, h, opts)
	if err != nil {
		return nil, err
	}

	events, err := c.runConversation(ctx, h, conduit, opts)
	if err != nil {
		return nil, err
	}

	res := &Result{}
	var assets []assetPointer
	for _, ev := range events {
		if res.ConversationID == "" && ev.ConversationID != "" {
			res.ConversationID = ev.ConversationID
		}
		assets = append(assets, ev.Assets...)
		res.Text += ev.Text
	}

	// 额度用完 / 内容策略拒绝都是「HTTP 200 但正文是拒绝文案」——
	// 所以要在下载之前先判一次,别把错误当成「没出图」。
	if err := classifyText(res.Text); err != nil {
		return res, err
	}

	for _, a := range assets {
		img, err := c.downloadAsset(ctx, res.ConversationID, a)
		if err != nil {
			return res, err
		}
		res.Images = append(res.Images, img)
	}
	return res, nil
}

// prepareConversation 调 /f/conversation/prepare 拿 conduit_token。
func (c *Client) prepareConversation(ctx context.Context, h httpclient.AuroraHeaders, opts GenerateOptions) (string, error) {
	payload := map[string]any{
		"action":                "next",
		"fork_from_shared_post": false,
		"parent_message_id":     util.NewUUID(),
		"model":                 c.model(opts),
		"client_prepare_state":  "success",
		"timezone_offset_min":   c.tzOffsetMin(),
		"timezone":              c.fingerprint.Timezone,
		"conversation_mode":     map[string]string{"kind": "primary_assistant"},
		"system_hints":          []string{"picture_v2"},
		"partial_query": map[string]any{
			"id":      util.NewUUID(),
			"author":  map[string]string{"role": "user"},
			"content": map[string]any{"content_type": "text", "parts": []string{opts.Prompt}},
		},
		"supports_buffering":     true,
		"supported_encodings":    []string{"v1"},
		"client_contextual_info": map[string]any{"app_name": "chatgpt.com"},
	}
	status, raw, err := c.postJSON(ctx, "/backend-api/f/conversation/prepare", h, payload)
	if err != nil {
		return "", err
	}
	if status != 200 {
		return "", c.httpError("/backend-api/f/conversation/prepare", status, raw)
	}
	var resp struct {
		ConduitToken string `json:"conduit_token"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("imgapi: parse conversation prepare: %w", err)
	}
	if resp.ConduitToken == "" {
		return "", fmt.Errorf("imgapi: conversation prepare 没返回 conduit_token")
	}
	return resp.ConduitToken, nil
}

// runConversation 调 /f/conversation,读 SSE。
func (c *Client) runConversation(ctx context.Context, h httpclient.AuroraHeaders, conduit string, opts GenerateOptions) ([]streamEvent, error) {
	h = cloneHeaders(h)
	h.Set("Accept", "text/event-stream")
	h.Set("X-Conduit-Token", conduit)
	h.Set("X-Oai-Turn-Trace-Id", util.NewUUID())

	payload := map[string]any{
		"action": "next",
		"messages": []map[string]any{{
			"id":          util.NewUUID(),
			"author":      map[string]string{"role": "user"},
			"create_time": time.Now().Unix(),
			"content":     map[string]any{"content_type": "text", "parts": []string{opts.Prompt}},
			"metadata": map[string]any{
				"developer_mode_connector_ids": []string{},
				"selected_github_repos":        []string{},
				"selected_all_github_repos":    false,
				"system_hints":                 []string{"picture_v2"},
				"serialization_metadata":       map[string]any{"custom_symbol_offsets": []int{}},
			},
		}},
		"parent_message_id":         util.NewUUID(),
		"model":                     c.model(opts),
		"client_prepare_state":      "sent",
		"timezone_offset_min":       c.tzOffsetMin(),
		"timezone":                  c.fingerprint.Timezone,
		"conversation_mode":         map[string]string{"kind": "primary_assistant"},
		"enable_message_followups":  true,
		"system_hints":              []string{"picture_v2"},
		"supports_buffering":        true,
		"supported_encodings":       []string{"v1"},
		"client_contextual_info": map[string]any{
			"is_dark_mode": false, "time_since_loaded": 1200,
			"page_height": 1072, "page_width": 1724, "pixel_ratio": 1.2,
			"screen_height": 1440, "screen_width": 2560,
			"app_name": "chatgpt.com",
		},
		"paragen_cot_summary_display_override": "allow",
		"force_parallel_switch":                "auto",
		"thinking_effort":                      "standard",
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("imgapi: marshal conversation: %w", err)
	}
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+"/backend-api/f/conversation", h, nil, bytes.NewReader(buf))
	if err != nil {
		return nil, fmt.Errorf("imgapi: f/conversation: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		return nil, c.httpError("/backend-api/f/conversation", resp.StatusCode, raw)
	}
	return parseSSE(resp.Body)
}

// model 返回上游认的模型 slug。
func (c *Client) model(opts GenerateOptions) string {
	if opts.Model == "" {
		return "auto"
	}
	return opts.Model
}
```

> `conversation.go` 的 import 需要补 `"io"`。

- [ ] **Step 5: 实现 `assets.go`**

创建 `internal/imgapi/assets.go`:

```go
package imgapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"gptrgtry/internal/httpclient"
)

// downloadAsset 下载一个图片资产。
//
// **两跳**:第一个端点只返回 JSON(里面有 download_url),
// 再拿 download_url 去 estuary 取字节才是图。
//
// ⚠️ estuary 不能带 Origin / Sec-Fetch-* 头 —— 带了上游返回 404。
// 所以这里单独组装一份只带 User-Agent 的头,不要复用 c.headers()。
func (c *Client) downloadAsset(ctx context.Context, conversationID string, a assetPointer) (Image, error) {
	if err := ctx.Err(); err != nil {
		return Image{}, err
	}
	path := c.assetPath(conversationID, a)

	h := c.headers("application/json")
	status, raw, err := c.getJSON(ctx, path, h)
	if err != nil {
		return Image{}, err
	}
	if status != http.StatusOK {
		return Image{}, c.httpError(path, status, raw)
	}

	var meta struct {
		DownloadURL string `json:"download_url"`
		URL         string `json:"url"`
		FileName    string `json:"file_name"`
		MimeType    string `json:"mime_type"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return Image{}, fmt.Errorf("imgapi: parse asset meta: %w", err)
	}
	u := meta.DownloadURL
	if u == "" {
		u = meta.URL
	}
	if u == "" {
		return Image{}, fmt.Errorf("imgapi: %s 没返回 download_url", path)
	}

	// estuary 的头单独组装:只带 User-Agent。
	estuaryHeaders := httpclient.AuroraHeaders{"User-Agent": c.userAgent}
	resp, err := c.HTTP.Request(httpclient.GET, u, estuaryHeaders, nil, nil)
	if err != nil {
		return Image{}, fmt.Errorf("imgapi: fetch estuary: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return Image{}, fmt.Errorf("imgapi: read estuary: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Image{}, fmt.Errorf("imgapi: estuary HTTP %d (%d bytes)", resp.StatusCode, len(data))
	}

	mime := meta.MimeType
	if mime == "" {
		mime = resp.Header.Get("Content-Type")
	}
	return Image{
		FileID:   a.ID,
		Filename: meta.FileName,
		MIME:     mime,
		Data:     data,
	}, nil
}

// assetPath 按资产类型选定位端点。
func (c *Client) assetPath(conversationID string, a assetPointer) string {
	if a.Scheme == "sediment" && conversationID != "" {
		return "/backend-api/conversation/" + conversationID + "/attachment/" + a.ID + "/download"
	}
	return "/backend-api/files/" + a.ID + "/download"
}

// getJSON 发一个 GET,返回状态码和原始响应体。
func (c *Client) getJSON(ctx context.Context, path string, h httpclient.AuroraHeaders) (int, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, err
	}
	h = cloneHeaders(h)
	h.Set("Accept", "application/json")
	resp, err := c.HTTP.Request(httpclient.GET, c.BaseURL+path, h, nil, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("imgapi: get %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, fmt.Errorf("imgapi: read %s: %w", path, err)
	}
	return resp.StatusCode, raw, nil
}
```

- [ ] **Step 6: 补 `classifyText` 的最小实现(错误分类本体在 Task 5 展开)**

Task 4 的 `conversation.go` 调了 `classifyText`。在 `internal/imgapi/errors.go` 里追加:

```go
// classifyText 把「HTTP 200 但正文是拒绝文案」的情况分类。
//
// Task 5 会把完整的关键词表和顺序规则补齐;这里先给一个
// 保守实现 —— 认不出就返回 nil(别把正常文本误判成错误)。
func classifyText(text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return nil
}
```

- [ ] **Step 7: 跑测试,确认通过**

Run: `go test ./internal/imgapi/ -v`
Expected: 全 PASS,包括 `TestGenerate_EndToEnd`(真的走完了两跳下载拿到字节)。

- [ ] **Step 8: 提交**

```bash
git add internal/imgapi
git commit -m "feat(imgapi): 生图会话 + SSE 解析 + 资产两跳下载"
```

---

## Task 5: 错误分类 —— 正文文案与重试时间

**Files:**
- Modify: `internal/imgapi/errors.go`(把 Task 4 的 `classifyText` 桩换成完整实现,加 `retryAfterFromBody`、文案关键词表)
- Test: `internal/imgapi/errors_test.go`

**Interfaces:**
- Consumes: Task 3 的 `Error` / `kindForStatus`;Task 4 的 `res.Text`
- Produces:
```go
  func classifyText(text string) error          // 把「HTTP 200 但正文是拒绝文案」分类
  func retryAfterFromBody(raw []byte) time.Duration
  func resetAfterDuration(text string) time.Duration
```

**背景(顺序不能反):**
上游的失败有两种形态 —— HTTP 状态码,和「200 但正文是拒绝文案」。后者是 ChatGPT 的常态:
**额度用完**和**内容策略拒绝**都是普通 assistant 消息,不是 HTTP 错误。
magpie 踩过一个坑:笼统的文案(「不能生成」)会把额度耗尽误判成策略拒绝,
所以**额度识别必须排在策略识别之前**,策略关键词表里也不能留泛化短语。

- [ ] **Step 1: 写失败测试**

创建 `internal/imgapi/errors_test.go`:

```go
package imgapi

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// 额度用完的文案必须判成额度用完,**不能**判成策略拒绝。
func TestClassifyText_QuotaBeforePolicy(t *testing.T) {
	msg := "图像生成请求上限已达到,你的额度将在 3 小时后重置。"
	err := classifyText(msg)
	if err == nil {
		t.Fatal("应该识别出额度用完")
	}
	if !isKind(err, ErrQuotaExhausted) {
		t.Errorf("判成了 %v,想要额度用完", err)
	}
	// 重置时长要被解析出来
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.ResetAt.IsZero() {
		t.Error("ResetAt 没解析出来")
	}
	if d := resetAfterDuration(msg); d != 3*time.Hour {
		t.Errorf("resetAfterDuration=%v,想要 3h", d)
	}
}

// 策略拒绝不能被误判成额度用完。
func TestClassifyText_ContentPolicy(t *testing.T) {
	msg := "抱歉,我不能帮助生成这个内容,它违反了内容政策。"
	err := classifyText(msg)
	if err == nil {
		t.Fatal("应该识别出策略拒绝")
	}
	if !isKind(err, ErrContentPolicy) {
		t.Errorf("判成了 %v,想要策略拒绝", err)
	}
}

// 笼统的「不能生成」既不是额度也不是策略 —— 不能瞎判。
func TestClassifyText_GenericIsNotClassified(t *testing.T) {
	if err := classifyText("暂时不能生成这张图片"); err != nil {
		t.Errorf("笼统文案不该被分类,拿到 %v", err)
	}
}

func TestClassifyText_Empty(t *testing.T) {
	if err := classifyText(""); err != nil {
		t.Errorf("空文本不该报错,拿到 %v", err)
	}
}

// 英文文案也要认。
func TestClassifyText_EnglishQuota(t *testing.T) {
	err := classifyText("You have reached your image generation limit for today.")
	if err == nil {
		t.Fatal("应该识别出额度用完")
	}
	if !isKind(err, ErrQuotaExhausted) {
		t.Errorf("判成了 %v,想要额度用完", err)
	}
}

func TestKindForStatus(t *testing.T) {
	cases := map[int]error{
		401: ErrUnauthorized,
		403: ErrForbidden,
		429: ErrRateLimited,
	}
	for status, want := range cases {
		if got := kindForStatus(status); got != want {
			t.Errorf("status %d → %v,想要 %v", status, got, want)
		}
	}
}

func TestError_Unwrap(t *testing.T) {
	err := &Error{Kind: ErrRateLimited, Status: 429}
	if !errors.Is(err, ErrRateLimited) {
		t.Error("errors.Is 认不出来")
	}
	if !strings.Contains(err.Error(), "限流") {
		t.Errorf("错误文本=%q", err.Error())
	}
}

// 429 的重试时间可能放在 body 的几个不同字段里。
func TestRetryAfterFromBody(t *testing.T) {
	cases := []struct {
		body string
		want time.Duration
	}{
		{`{"retry_after": 30}`, 30 * time.Second},
		{`{"resets_in_seconds": 12}`, 12 * time.Second},
		{`{"clears_in": "45"}`, 45 * time.Second},
		{`{"detail": {"retry_after": 7}}`, 7 * time.Second},
		{`{"error": {"resets_in_seconds": 9}}`, 9 * time.Second},
		{`{"detail": "something else"}`, 0},
		{`not json`, 0},
	}
	for _, tc := range cases {
		got := retryAfterFromBody([]byte(tc.body))
		if got != tc.want {
			t.Errorf("retryAfterFromBody(%s)=%v,想要 %v", tc.body, got, tc.want)
		}
	}
}

// 429 的错误里要带上 RetryAfter。
func TestHTTPError_CarriesRetryAfter(t *testing.T) {
	c := &Client{}
	err := c.httpError("/x", 429, []byte(`{"retry_after": 30}`))
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.RetryAfter != 30*time.Second {
		t.Errorf("RetryAfter=%v,想要 30s", e.RetryAfter)
	}
	if e.Status != 429 {
		t.Errorf("Status=%d", e.Status)
	}
}
```

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./internal/imgapi/ -run "TestClassify|TestKindFor|TestError|TestRetryAfter|TestHTTPError" -v`
Expected: FAIL —— `classifyText` 还是桩、`retryAfterFromBody` 未定义。

- [ ] **Step 3: 实现完整的错误分类**

把 `internal/imgapi/errors.go` 里的 `classifyText` 桩替换成完整实现,并追加新代码:

```go
// ─── 正文文案分类 ─────────────────────────────────────────────

// quotaMarkers 是「额度用完」的文案标记。
//
// ⚠️ 这里**不能**放「不能生成」「无法生成」这类笼统短语 ——
// magpie 踩过:它们会把额度耗尽误判成内容策略拒绝。
// 真正的额度文案都带「上限」「用量」「额度」这类词。
var quotaMarkers = []string{
	"图像生成请求上限",
	"图像生成上限",
	"图片生成请求上限",
	"图片生成上限",
	"用量上限",
	"额度已用完",
	"额度用完",
	"额度已耗尽",
	"image generation limit",
	"reached your image",
	"image generations left",
}

// policyMarkers 是「内容策略拒绝」的文案标记。
//
// 真·策略拒绝都会带「内容政策」「防护限制」「违反」这类明确的词。
var policyMarkers = []string{
	"内容政策",
	"防护限制",
	"违反",
	"moderation",
	"content policy",
	"safety system",
	"不能帮助",
	"无法帮助",
}

// resetAfterRe 解析「3 小时后重置」这类文案里的重置时长。
var resetAfterRe = regexp.MustCompile(`(\d+)\s*(天|小时|分钟|秒)\s*后重置`)

// classifyText 把「HTTP 200 但正文是拒绝文案」的情况分类。
//
// ⚠️ **顺序不能反**:额度识别必须在策略识别之前。
func classifyText(text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	low := strings.ToLower(text)

	if containsAny(low, quotaMarkers) {
		e := &Error{Kind: ErrQuotaExhausted, Message: snippet([]byte(text), 300)}
		e.ResetAt = time.Now().Add(resetAfterDuration(text))
		return e
	}
	if containsAny(low, policyMarkers) {
		return &Error{Kind: ErrContentPolicy, Message: snippet([]byte(text), 300)}
	}
	return nil
}

// containsAny 判断小写文本里有没有包含其中任意一个标记。
func containsAny(low string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(low, strings.ToLower(m)) {
			return true
		}
	}
	return false
}

// resetAfterDuration 从「X 后重置」的文案里解析时长。
// 解析不出来返回 0(调用方自己决定兜底)。
func resetAfterDuration(text string) time.Duration {
	m := resetAfterRe.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	switch m[2] {
	case "天":
		return time.Duration(n) * 24 * time.Hour
	case "小时":
		return time.Duration(n) * time.Hour
	case "分钟":
		return time.Duration(n) * time.Minute
	case "秒":
		return time.Duration(n) * time.Second
	}
	return 0
}

// retryAfterFromBody 从响应体里提取重试秒数。
// 上游可能把 retry_after 放在顶、detail 下、或者 error 下。
func retryAfterFromBody(raw []byte) time.Duration {
	var body any
	if err := json.Unmarshal(raw, &body); err != nil {
		return 0
	}
	m, ok := body.(map[string]any)
	if !ok {
		return 0
	}
	candidates := []any{m["retry_after"], m["resets_in_seconds"], m["clears_in"]}
	for _, key := range []string{"detail", "error"} {
		if nested, ok := m[key].(map[string]any); ok {
			candidates = append(candidates,
				nested["retry_after"], nested["resets_in_seconds"], nested["clears_in"])
		}
	}
	for _, c := range candidates {
		switch v := c.(type) {
		case float64:
			if v > 0 {
				return time.Duration(v) * time.Second
			}
		case string:
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return time.Duration(n) * time.Second
			}
		}
	}
	return 0
}
```

同时把 `httpError` 改成带 `RetryAfter`:

```go
// httpError 把非 2xx 响应变成带分类和重试时间的错误。
func (c *Client) httpError(path string, status int, raw []byte) error {
	e := &Error{
		Kind:    kindForStatus(status),
		Status:  status,
		Message: fmt.Sprintf("%s: %s", path, snippet(raw, 300)),
	}
	if e.Kind == ErrRateLimited {
		e.RetryAfter = retryAfterFromBody(raw)
	}
	return e
}
```

`errors.go` 的 import 需要补上 `"encoding/json"`、`"regexp"`、`"strconv"`。

- [ ] **Step 4: 跑测试,确认通过**

Run: `go test ./internal/imgapi/ -v`
Expected: 全 PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/imgapi
git commit -m "feat(imgapi): 错误分类 —— 额度用完排在策略拒绝之前,429/401/403 各自归类"
```

---

## Task 6: `-image` 动作 + 端到端 + 删临时探针

**Files:**
- Create: `cmd/regtest/image.go`
- Modify: `cmd/regtest/main.go`(加 flag、加动作、加 `actionImage`)
- Delete: `cmd/imgprobe/`(**在主仓库 `D:/lingoox_workspace/gptrgtry` 里删** —— 它被 gitignore,不在 worktree 里)
- Test: `cmd/regtest/image_test.go`

**Interfaces:**
- Consumes: Task 1~5 的 `imgapi` 包;已有的 `auth.Client.Refresh`、`resolveProxy`
- Produces: CLI 动作 `-image`:
```bash
  regtest -image -refresh-token "$RT" -device-id "$DEVICE_ID" \
           -fingerprint-id 1 -proxy http://127.0.0.1:7890 \
           -prompt "a red apple on a wooden table" -out ./out
```

**为什么要有这个动作:**
P2 的价值不只在库里 —— 要能在真实账号上跑一次,验证整条链在改动后仍然通。
`-refresh-token` 走已有的 refresh 流程拿 access_token(**不重新登录** ——
重新登录会吊销该账号其它会话的 token)。

- [ ] **Step 1: 写纯函数测试**

创建 `cmd/regtest/image_test.go`:

```go
package main

import "testing"

// 从模板 id 和 device id 组出 imgapi.Config;参数不合法时返回错误。
func TestBuildImageConfig(t *testing.T) {
	if _, err := buildImageConfig("1", "device-under-test", "test-token", ""); err != nil {
		t.Fatalf("buildImageConfig: %v", err)
	}
	if _, err := buildImageConfig("999999", "d", "t", ""); err == nil {
		t.Error("不存在的模板 id 应该报错")
	}
	if _, err := buildImageConfig("1", "", "t", ""); err == nil {
		t.Error("空 device id 应该报错")
	}
	if _, err := buildImageConfig("1", "d", "", ""); err == nil {
		t.Error("空 token 应该报错")
	}
	if _, err := buildImageConfig("abc", "d", "t", ""); err == nil {
		t.Error("非数字模板 id 应该报错")
	}
}
```

再加一个动作选择的断言(挂到已有 `main_test.go` 的风格上):

```go
// -image 必须优先于 -refresh-token 被选中 ——
// 命令行同时给两个时,跑的是生图而不是换 token。
func TestResolveAction_ImageWins(t *testing.T) {
	o := options{doImage: true, refreshToken: "rt"}
	if got := o.resolveAction(); got != actionImage {
		t.Errorf("resolveAction() = %v, want actionImage", got)
	}
}

// -image 不需要邮箱。
func TestValidate_ImageNeedsNoEmail(t *testing.T) {
	o := options{doImage: true, deviceID: "d", imageToken: "t"}
	if err := o.validate(); err != nil {
		t.Errorf("validate: %v", err)
	}
}
```

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./cmd/regtest/ -run "TestBuildImageConfig|TestResolveAction_ImageWins|TestValidate_Image" -v`
Expected: FAIL —— `undefined: buildImageConfig`、`undefined: actionImage`、`options` 没有 `doImage` 字段。

- [ ] **Step 3: 实现 `cmd/regtest/image.go`**

创建 `cmd/regtest/image.go`:

```go
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/imgapi"
)

// buildImageConfig 按模板 id 组出 imgapi 的配置。
//
// device-id 必须由调用方给(每号唯一):它是 25 字段 [14] 和 oai-device-id 头,
// 变了就等于换了一台设备在登这个号。
func buildImageConfig(fingerprintID, deviceID, accessToken, proxy string) (imgapi.Config, error) {
	id, err := strconv.Atoi(fingerprintID)
	if err != nil {
		return imgapi.Config{}, fmt.Errorf("fingerprint id %q 不是数字", fingerprintID)
	}
	tpl, ok := browserfp.TemplateByID(id)
	if !ok {
		return imgapi.Config{}, fmt.Errorf("指纹模板 id=%d 不存在", id)
	}
	if deviceID == "" {
		return imgapi.Config{}, fmt.Errorf("device-id 不能为空")
	}
	if accessToken == "" {
		return imgapi.Config{}, fmt.Errorf("access token 不能为空")
	}
	return imgapi.Config{
		AccessToken: accessToken,
		Proxy:       proxy,
		Fingerprint: *tpl,
		DeviceID:    deviceID,
	}, nil
}

// resolveImageAccessToken 拿到生图用的 access token。
//
// 优先用 -image-token;没有就用 -refresh-token 换 ——
// **不重新登录**:重新登录会吊销该账号其它会话的 token。
func resolveImageAccessToken(ctx context.Context, o options) (string, error) {
	if o.imageToken != "" {
		return o.imageToken, nil
	}
	if o.refreshToken == "" {
		return "", fmt.Errorf("缺 access token:用 -image-token 或 -refresh-token")
	}

	chosen, err := resolveProxy(ctx, o, false)
	if err != nil {
		return "", fmt.Errorf("resolve proxy: %w", err)
	}
	proxyURL := ""
	if chosen != nil {
		proxyURL = chosen.URL
		fmt.Fprintf(os.Stderr, "notice: using proxy %s\n", proxy.Redact(proxyURL))
		if chosen.ExitIP != "" {
			fmt.Fprintf(os.Stderr, "exit_ip=%s %s\n", chosen.ExitIP, chosen.Country)
		}
	}

	client, err := auth.NewClient(auth.Config{
		Proxy:     proxyURL,
		UserAgent: auth.Chrome146UserAgent,
	})
	if err != nil {
		return "", fmt.Errorf("new client: %w", err)
	}
	resp, err := client.Refresh(o.refreshToken)
	if err != nil {
		return "", fmt.Errorf("refresh failed: %w", err)
	}
	if resp.AccessToken == "" {
		return "", fmt.Errorf("refresh 没返回 access_token")
	}
	return resp.AccessToken, nil
}

// runImage 跑一次生图。
func runImage(ctx context.Context, o options) error {
	accessToken, err := resolveImageAccessToken(ctx, o)
	if err != nil {
		return err
	}
	cfg, err := buildImageConfig(o.fingerprintID, o.deviceID, accessToken, o.proxy)
	if err != nil {
		return err
	}
	client, err := imgapi.New(cfg)
	if err != nil {
		return err
	}

	quota, err := client.Quota(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "notice: 额度查询失败(不影响生图): %v\n", err)
	} else {
		fmt.Fprintf(os.Stderr, "notice: 生图额度 remaining=%d reset_at=%s\n",
			quota.Remaining, quota.ResetAt.UTC().Format("2006-01-02T15:04:05Z"))
	}

	res, err := client.Generate(ctx, imgapi.GenerateOptions{Prompt: o.prompt})
	if err != nil {
		return fmt.Errorf("生图失败: %w", err)
	}
	fmt.Fprintf(os.Stderr, "notice: conversation=%s 图片数=%d\n", res.ConversationID, len(res.Images))
	for i, img := range res.Images {
		if o.outDir == "" {
			fmt.Printf("图片 %d: %s (%s, %d bytes)\n", i+1, img.Filename, img.MIME, len(img.Data))
			continue
		}
		name := img.Filename
		if name == "" {
			name = fmt.Sprintf("image_%d.png", i+1)
		}
		path := filepath.Join(o.outDir, name)
		if err := os.WriteFile(path, img.Data, 0o600); err != nil {
			return fmt.Errorf("写 %s: %w", path, err)
		}
		fmt.Printf("%s\n", path)
	}
	return nil
}
```

> `image.go` 的 import 需要 `"gptrgtry/internal/auth"` 和 `"gptrgtry/internal/proxy"`。

- [ ] **Step 4: 在 `main.go` 里挂上 flag 和动作**

① `options` 结构体里加字段:

```go
	// -image 的参数
	doImage       bool
	imageToken    string
	fingerprintID string
	deviceID      string
	prompt        string
	outDir        string
```

② `action` 常量里加一个:

```go
	// actionImage 是纯协议生图(跑一次)。
	actionImage
```

③ `resolveAction()` 改成:

```go
func (o options) resolveAction() action {
	// -image 优先于 -refresh-token:命令行同时给了两个时,
	// 用户要的是「拿 token 然后生图」,不是「只换 token」。
	if o.doImage {
		return actionImage
	}
	if o.doLogin {
		return actionLogin
	}
	if o.refreshToken != "" {
		return actionRefresh
	}
	if o.doSetPassword {
		return actionSetPassword
	}
	return actionRegister
}
```

④ `validate()` 里改两处:

```go
	if strings.TrimSpace(o.email) == "" && o.refreshToken == "" && !o.listProxies && !o.doImage {
		return errors.New("-email is required")
	}
```

并加一条互斥检查(放在 `-watch` 那段之前):

```go
	// -image 只做生图,不建号不登录。
	if o.doImage && (o.doLogin || o.doRegister || o.doSetPassword) {
		return errors.New("-image and -login/-register/-set-password are mutually exclusive")
	}
	if o.doImage && strings.TrimSpace(o.deviceID) == "" {
		return errors.New("-image requires -device-id")
	}
```

⑤ `parseFlags` 里加 flag:

```go
	fs.BoolVar(&o.doImage, "image", false, "纯协议生图(跑一次);配合 -device-id 与 -refresh-token 或 -image-token")
	fs.StringVar(&o.imageToken, "image-token", os.Getenv("OPENAI_ACCESS_TOKEN"), "生图用的 access_token")
	fs.StringVar(&o.fingerprintID, "fingerprint-id", "1", "指纹模板 id(见 internal/browserfp 模板库)")
	fs.StringVar(&o.deviceID, "device-id", os.Getenv("OPENAI_DEVICE_ID"), "账号级唯一的设备 id(每号一个,不要复用)")
	fs.StringVar(&o.prompt, "prompt", "a red apple on a wooden table", "生图提示词")
	fs.StringVar(&o.outDir, "out", "", "图片输出目录;留空只打印信息")
```

⑥ `run(o options)` 里,在 `-list-proxies` 之后、refresh 分支之前加:

```go
	// -image 动作:纯协议生图。它也要用 refresh token 换 access token,
	// 但**不重新登录**(重新登录会吊销该账号其它会话的 token)。
	if o.resolveAction() == actionImage {
		return runImage(context.Background(), o)
	}
```

- [ ] **Step 5: 跑测试**

Run: `go test ./cmd/regtest/ -v`
Expected: 全 PASS(含已有的 `main_test.go` 里的用例)。

- [ ] **Step 6: 删掉临时探针(在主仓库里)**

探针不在 worktree 里(它被 gitignore),要在**主仓库**删:

```bash
rm -rf D:/lingoox_workspace/gptrgtry/cmd/imgprobe
```

> 探针的使命完成了(它验证了协议链)。它的能力现在在 `internal/imgapi` 里,
> 而且是**库**、有测试、能被 CLI 调用 —— 比探针强。
> `.gitignore` 里的 `/cmd/imgprobe/` 规则可以一并删掉(留着无害,但会误导)。
> **注意:** 删主仓库的目录不是 git 操作,不会影响 worktree 的分支。

- [ ] **Step 7: 端到端跑一次(真实网络,人工确认)**

这一步**会消耗账号的一次生图额度**,并且**需要真实凭据**,所以由人手动执行:

```bash
# 用 refresh token 换 token 并跑一次
go run ./cmd/regtest -image \
  -refresh-token "$OPENAI_REFRESH_TOKEN" \
  -device-id "$OPENAI_DEVICE_ID" \
  -fingerprint-id 1 \
  -proxy http://127.0.0.1:7890 \
  -prompt "a red apple on a wooden table" \
  -out ./out
```

预期:stderr 打出额度与图片数,stdout 打出图片路径,`./out/` 下有一张 PNG。
**人工确认图片内容与提示词相符**才算通过。

> ⚠️ 这个命令**不要**由实施者自动执行 —— 它消耗真实额度、且需要真实凭据。
> 把它作为交付前的验收步骤交给人。

- [ ] **Step 8: 提交**

```bash
git add cmd/regtest
git commit -m "feat(regtest): -image 动作 —— 用 refresh token 跑一次纯协议生图"
```

---

## 自查

**spec 覆盖对照:**

| spec 条目 | 落在哪个 Task |
|---|---|
| §12.1 指纹模板库 | Task 1 |
| §12.2 窄账号表 | **不在本计划范围**(属于 P3 账号池);本计划只保证 `Template.ID` 能当外键用 |
| §12.3 `imgapi` 包接口 | Task 3~5 |
| §12.4 指纹「同一份」喂两处 | Task 2 |
| §12.5 错误分类(额度排在策略前) | Task 5 |
| §12.6 三个坑(estuary 头 / message_type / 540 秒) | Task 4(注释)、Task 5 |
| §12.7 测试策略 | 每个 Task 的测试步骤 |

**已知缺口(不在本计划):**
- 账号池的 SQLite 实现、状态机、租约、动态并发 —— P3
- 网关、限流、IP 白名单、访问 token、usage 落库、多图拆分 —— P4
- 分布式控制面 —— P5
- 改图 / 图生图(参考图上传)—— `GenerateOptions` 预留了位置,但本计划不实现
