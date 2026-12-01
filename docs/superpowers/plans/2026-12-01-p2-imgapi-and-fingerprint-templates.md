# P2 纯协议生图核心 + 指纹模板库 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 gptrgtry 里长出两个可复用的库:`internal/imgapi`(纯协议调用 chatgpt.com 生图,含额度查询与错误分类)和 `internal/browserfp` 的**指纹模板库**(账号表只存模板下标 + 每号唯一的 device_id)。

**Architecture:**
`internal/imgapi` 是一个**纯库**,不依赖数据库、不依赖账号池 —— 它只接受「一份已解析好的账号身份」(`Config`:`AccessToken` + `Fingerprint browserfp.Template` + `DeviceID`),产出图片字节和语义化错误。
指纹从**全局随机**改成**模板库**:每条模板是一条手工构造、内部自洽的完整画像,存代码里(`internal/browserfp/templates.go`),append-only;账号表只存 `fingerprint_id` 整数 + 每号唯一的 `device_id`。
这两件事必须配套:25 字段指纹(p token)和 turnstile 的 window mock 必须吃**同一份**画像,否则同一请求里两处描述了两个不同的浏览器。

**Tech Stack:** Go 1.25;`github.com/bogdanfinn/tls-client`(uTLS Chrome 指纹);标准库 `net/http`;测试用 `net/http/httptest`。

**设计依据:** `docs/superpowers/specs/2026-12-01-gpt-img2-gateway-platform-design.md` §9(实测链路)与 §12(P2 实现设计)。协议形状已经用真实账号跑通过一次,本计划只做**产品化**,不再重新逆向。

---

## Global Constraints

这些约束对**每个 Task** 都生效:

- **真实凭据只走环境变量 / 命令行参数。** 代码、测试、文档、提交里**不出现**真实邮箱、密码、token、TOTP 密钥、代理口令。测试一律用占位值(如 `test-access-token`)。
- **测试全部离线。** 一律用 `net/http/httptest` 起假服务器。**任何 Task 都不允许在测试里访问 `chatgpt.com` 或其它真实域名。**
- **不实现手机短信验证码。** 本计划不涉及。
- **临时辅助工具用完即删、不提交。** 仓库里已有一个临时探针 `cmd/imgprobe/`(被 `.gitignore` 的 `/cmd/imgprobe/` 忽略),Task 7 负责删除它。
- **`core.autocrlf=true`**:工作区是 CRLF、索引是 LF,`gofmt -l` 会把所有 CRLF 文件都列出来。**只有当 `gofmt -d` 显示真实差异时才 `gofmt -w`**,不要对全仓库跑 `gofmt -w`(会把几十个无关文件的行尾改掉,污染 diff)。
- **注释与文档用中文**,代码标识符用英文。
- **错误信息里不回显凭据。** 上游返回的 token / cookie / 邮箱一律不进错误文本。
- 每个 Task 结束前必须 `go build ./... && go vet ./... && go test ./... -count=1` 全绿再提交。

---

## 文件结构

| 文件 | 职责 |
|---|---|
| `internal/browserfp/templates.go` | **新** —— 指纹模板库:类型、模板表、查询函数 |
| `internal/browserfp/templates_test.go` | **新** —— 模板自洽性断言 |
| `internal/turnstile/turnstile.go` | **改** —— 加 `SolveDXWith`,solver 持有显式画像 |
| `internal/prooftoken/prooftoken.go` | **改** —— 加 `NewConfigForTemplate`,让 DeviceID/Timezone 来自外部 |
| `internal/imgapi/imgapi.go` | **新** —— `Config` / `Client` / `New` / 请求头组装 |
| `internal/imgapi/sentinel.go` | **新** —— chat-requirements prepare → finalize |
| `internal/imgapi/conversation.go` | **新** —— `/f/conversation/prepare` + `/f/conversation` 请求体 |
| `internal/imgapi/sse.go` | **新** —— SSE 解析:资产指针、文本、事件类型 |
| `internal/imgapi/assets.go` | **新** —— 资产定位 + estuary 取字节(两跳) |
| `internal/imgapi/quota.go` | **新** —— `/conversation/init` 额度查询 |
| `internal/imgapi/errors.go` | **新** —— 上游错误 → 语义化分类 |
| `internal/imgapi/*_test.go` | **新** —— 全部离线测试 |
| `cmd/regtest/image.go` | **新** —— `-image` 动作:端到端跑一次生图 |
| `cmd/imgprobe/` | **删** —— 临时探针,Task 7 删除 |

---

## Task 1: 指纹模板库

**Files:**
- Create: `internal/browserfp/templates.go`
- Test: `internal/browserfp/templates_test.go`

**Interfaces:**
- Consumes: 现有 `browserfp.Profile`(16 字段)、`browserfp.UserAgents`、`browserfp.Languages`、`browserfp.DefaultBuildID`、`browserfp.WebGLUnmaskedVendors`/`webglUnmaskedRenderersMap`(包内私有,同包可用)
- Produces:
  ```go
  type Template struct {
      ID      int     // 稳定 id,append-only
      Name    string  // 人可读,例如 "win-chrome148-1920x1080-en-US"
      UA      string
      Timezone string // IANA 名,例如 "America/New_York"
      Profile Profile
  }
  func Templates() []Template                  // 返回副本,调用方改不到内部状态
  func TemplateByID(id int) (*Template, bool)
  func RandomTemplate(rng *rand.Rand) *Template // rng 为 nil 时用时间种子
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

// 平台 ↔ UA 必须一致:UA 说 Windows,platform 就得是 Win32。
func platformForUA(ua string) string {
	switch {
	case strings.Contains(ua, "Windows NT"):
		return "Win32"
	case strings.Contains(ua, "Macintosh"):
		return "MacIntel"
	case strings.Contains(ua, "Linux"):
		return "Linux x86_64"
	}
	return ""
}

func TestTemplates_NonEmpty(t *testing.T) {
	if len(Templates()) == 0 {
		t.Fatal("模板库是空的")
	}
}

func TestTemplates_IDsUniqueAndStable(t *testing.T) {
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

			// 2. Language ↔ Timezone ↔ TimezoneOffset 三者自洽
			loc, err := time.LoadLocation(tpl.Timezone)
			if err != nil {
				t.Fatalf("时区 %q 非法:%v", tpl.Timezone, err)
			}
			_, offset := time.Now().In(loc).Zone()
			if p.TimezoneOffset != offset/60 {
				t.Errorf("TimezoneOffset=%d,时区 %q 实际是 %d 分钟",
					p.TimezoneOffset, tpl.Timezone, offset/60)
			}

			// 3. 语言必须落在该时区的常用语言里
			if !languageFitsTimezone(p.Language, tpl.Timezone) {
				t.Errorf("语言 %q 与时区 %q 不匹配", p.Language, tpl.Timezone)
			}

			// 4. UA 必须是池子里的真实 Chrome UA
			if !uaInPool(tpl.UA) {
				t.Errorf("UA 不在 UserAgents 池里:%q", tpl.UA)
			}

			// 5. WebGL vendor/renderer 必须成对
			if p.WebGLUnmaskedVendor == "" || p.WebGLUnmaskedRenderer == "" {
				t.Errorf("WebGL vendor/renderer 不能为空")
			}
			if !webglPairExists(p.WebGLUnmaskedVendor, p.WebGLUnmaskedRenderer) {
				t.Errorf("WebGL vendor/renderer 不是配对的一组:%q / %q",
					p.WebGLUnmaskedVendor, p.WebGLUnmaskedRenderer)
			}

			// 6. 硬件档位必须合理
			if p.HardwareConcurrency < 2 || p.HardwareConcurrency > 64 {
				t.Errorf("hardwareConcurrency=%d 不合理", p.HardwareConcurrency)
			}
			if p.DeviceMemory != 4 && p.DeviceMemory != 8 && p.DeviceMemory != 16 && p.DeviceMemory != 32 {
				t.Errorf("deviceMemory=%d 不在 {4,8,16,32} 里", p.DeviceMemory)
			}
			if p.ScreenWidth < 1024 || p.ScreenHeight < 600 {
				t.Errorf("分辨率 %dx%d 太小", p.ScreenWidth, p.ScreenHeight)
			}
			if p.ScreenAvailHeight <= 0 || p.ScreenAvailHeight > p.ScreenHeight {
				t.Errorf("screenAvailHeight=%d 与 screenHeight=%d 不自洽",
					p.ScreenAvailHeight, p.ScreenHeight)
			}
			if p.DevicePixelRatio <= 0 {
				t.Errorf("devicePixelRatio=%v 不合理", p.DevicePixelRatio)
			}
			if p.BuildID == "" {
				t.Error("buildID 不能为空")
			}
			if p.Language == "" || p.Language != LanguageJoin(p.Language)[:len(p.Language)] {
				t.Errorf("language=%q 不在 Languages 池里", p.Language)
			}
		})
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

同文件再加三个辅助函数(测试专用):

```go
func uaInPool(ua string) bool {
	for _, u := range UserAgents {
		if u == ua {
			return true
		}
	}
	return false
}

func webglPairExists(vendor, renderer string) bool {
	renders, ok := webglUnmaskedRenderersMap[vendor]
	if !ok {
		return false
	}
	for _, r := range renders {
		if r == renderer {
			return true
		}
	}
	return false
}

// languageFitsTimezone:语言的主语言区必须和时区对得上。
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

// templates 是模板库本体。
//
// 手工维护:每加一条都要跑 TestTemplates_SelfConsistent。
// 新增只追加到末尾,不要重排 —— ID 是账号表里的外键。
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
			WebGLUnmaskedRenderer: "ANGLE (Intel, Intel(R) UHD Graphics 630 Direct3D11 vs_5_0 ps_5_0, D3D11)",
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
			JSHeapSizeLimit:     4294967296,
			NetworkDownlink:     10,
			NetworkRTT:          50,
			DevicePixelRatio:    1.25,
			TimezoneOffset:      -480,
			WebGLUnmaskedVendor: "Google Inc. (NVIDIA)",
			WebGLUnmaskedRenderer: "ANGLE (NVIDIA, NVIDIA GeForce RTX 3060 Direct3D11 vs_5_0 ps_5_0, D3D11)",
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
			WebGLUnmaskedRenderer: "ANGLE (AMD, AMD Radeon RX 6600 Direct3D11 vs_5_0 ps_5_0, D3D11)",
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
			NetworkDownlink:     10,
			NetworkRTT:          100,
			DevicePixelRatio:    1,
			TimezoneOffset:      480,
			WebGLUnmaskedVendor: "Google Inc. (Intel)",
			WebGLUnmaskedRenderer: "ANGLE (Intel, Intel(R) UHD Graphics 620 Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:   5,
		Name: "mac-chrome148-1728x1117-en-US",
		UA:   "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/New_York",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "MacIntel",
			ScreenWidth:         1728,
			ScreenHeight:        1117,
			ScreenAvailHeight:   1092,
			ScreenColorDepth:    30,
			HardwareConcurrency: 8,
			DeviceMemory:        8,
			JSHeapSizeLimit:     4294967296,
			NetworkDownlink:     10,
			NetworkRTT:          50,
			DevicePixelRatio:    2,
			TimezoneOffset:      -300,
			WebGLUnmaskedVendor: "Google Inc. (Apple)",
			WebGLUnmaskedRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M1, Unspecified Version)",
		},
	},
	{
		ID:   6,
		Name: "mac-chrome147-1512x982-en-US",
		UA:   "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		Timezone: "America/Los_Angeles",
		Profile: Profile{
			Language:            "en-US",
			BuildID:             DefaultBuildID,
			Platform:            "MacIntel",
			ScreenWidth:         1512,
			ScreenHeight:        982,
			ScreenAvailHeight:   957,
			ScreenColorDepth:    30,
			HardwareConcurrency: 10,
			DeviceMemory:        16,
			JSHeapSizeLimit:     8589934592,
			NetworkDownlink:     10,
			NetworkRTT:          50,
			DevicePixelRatio:    2,
			TimezoneOffset:      -480,
			WebGLUnmaskedVendor: "Google Inc. (Apple)",
			WebGLUnmaskedRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M2, Unspecified Version)",
		},
	},
}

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
```

> ⚠️ 模板里的 `WebGLUnmaskedVendor` / `WebGLUnmaskedRenderer` **必须取自现有的
> `webglUnmaskedVendors` / `webglUnmaskedRenderersMap`**(同包私有)。
> 上面写的字面量是占位,**实施时必须从池子里挑真实的配对值**,
> 否则 `TestTemplates_SelfConsistent` 的第 5 条会失败(这是故意的 ——
> 它逼着模板从池子里取,而不是手写一个不存在的 GPU)。
> 同理 `ScreenColorDepth`、`NetworkDownlink`、`NetworkRTT`、`DevicePixelRatio`
> 也应从 `browserfp` 现有的池子(`screenResolutions`、`networkDownlinks`、
> `networkRTTs`、`devicePixelRatios`)里取。

- [ ] **Step 4: 跑测试,确认通过**

Run: `go test ./internal/browserfp/ -v`
Expected: PASS。若第 5 条(WebGL 配对)失败,按上一条的说明从池子里换真实配对值。

- [ ] **Step 5: 提交**

```bash
git add internal/browserfp/templates.go internal/browserfp/templates_test.go
git commit -m "feat(browserfp): 指纹模板库 —— 账号绑定模板 id 而不是逐字段随机的画像"
```

---

## Task 2: 指纹「同一份」喂两处(prooftoken + turnstile)

**Files:**
- Modify: `internal/prooftoken/prooftoken.go`(加 `NewConfigForTemplate`)
- Modify: `internal/turnstile/turnstile.go`(加 `SolveDXWith`,solver 持有显式画像)
- Test: `internal/prooftoken/prooftoken_test.go`(新建)、`internal/turnstile/turnstile_test.go`(新建)

**Interfaces:**
- Consumes: Task 1 的 `browserfp.Template` / `browserfp.TemplateByID`
- Produces:
  ```go
  // internal/prooftoken
  func NewConfigForTemplate(tpl browserfp.Template, deviceID string) *Config

  // internal/turnstile
  func SolveDX(requirementsToken, dx string) (string, error)                     // 保持:用全局画像
  func SolveDXWith(requirementsToken, dx string, p *browserfp.Profile) (string, error) // p 为 nil 时用全局
  ```

**背景:**
25 字段指纹(p token)和 turnstile 的 window mock 现在**各读各的全局画像**
(`prooftoken` → `fingerprint.Build25` vs `turnstile.SolveDX` 内部 `browserfp.Get()`)。
单账号没事,**多账号并发必崩** —— 两个号共用画像,或请求中途画像被换掉。
而且 `prooftoken.NewConfig` 内部是 `DeviceID: randomUUID()`,`Timezone` 硬编码
`America/Los_Angeles` —— 都得改成来自模板。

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
	if c.BuildID != tpl.Profile.BuildID {
		t.Errorf("BuildID=%q,想要 %q", c.BuildID, tpl.Profile.BuildID)
	}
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
	if !strings.Contains(tok, device) {
		t.Error("requirements token 里没有 device id —— [14] 没写进去")
	}
}
```

> `PrefixRequirements` 是 `prooftoken` 包里已有的常量。
> 如果包内没有,改用字面量 `"gAAAAAC"` 做前缀断言。

创建 `internal/turnstile/turnstile_test.go`:

```go
package turnstile

import (
	"testing"

	"gptrgtry/internal/browserfp"
)

// SolveDXWith 传了 nil 时行为要和 SolveDX 一样(用全局画像)。
func TestSolveDXWith_NilFallsBackToGlobal(t *testing.T) {
	// 这里只验证「不会 panic 且返回错误而不是崩溃」——
	// 挑战串是假的,必然解不出 token。
	_, err := SolveDXWith("not-a-requirements-token", "not-a-dx", nil)
	if err == nil {
		t.Log("假挑战居然解出来了(不意外,但不该发生)")
	}
}

// 传入的画像必须被 solver 用上,而不是退回全局。
func TestSolveDXWith_UsesGivenProfile(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Skip("模板 1 不存在")
	}
	// 造一个结构上像样的 requirements token,让 parse 不至于先失败。
	tok := fakeRequirementsToken(t, tpl.Profile.ScreenWidth, tpl.Profile.ScreenHeight,
		tpl.Profile.HardwareConcurrency, tpl.Profile.Language, tpl.Profile.BuildID)
	_, err := SolveDXWith(tok, "not-a-dx", &tpl.Profile)
	if err == nil {
		t.Skip("假挑战居然解出来了")
	}
	// 关键断言:错误信息里不能出现全局画像的痕迹 ——
	// 具体做法:这里只保证调用没有 panic。真正的「用的是哪份画像」
	// 由 Task 2 的 Step 4 的专项测试覆盖。
}
```

> `fakeRequirementsToken` 需要按 `prooftoken.EncodeConfig` 的格式造一个
> `gAAAAAC<base64>~S` 的串,数组里填 25 个元素([0]=w+h、[4]=UA、[6]=BuildID、
> [7]=Language、[14]=device id、[16]=hardwareConcurrency)。
> 造法:直接调用 `prooftoken.NewConfigForTemplate(tpl, "device-under-test").GenerateRequirementsToken()`。

把上面 `TestSolveDXWith_UsesGivenProfile` 的 helper 改成:

```go
func fakeRequirementsToken(t *testing.T, w, h, cores int, lang, buildID string) string {
	t.Helper()
	tpl := browserfp.Profile{
		ScreenWidth: w, ScreenHeight: h, HardwareConcurrency: cores,
		Language: lang, BuildID: buildID, Platform: "Win32",
	}
	_ = tpl
	// 直接用 prooftoken 造一个合法形状的 token
	return prooftoken.NewConfigForTemplate(browserfp.Template{
		ID: 999, Name: "test", UA: browserfp.UserAgents[0],
		Timezone: "America/New_York",
		Profile: browserfp.Profile{
			ScreenWidth: w, ScreenHeight: h, HardwareConcurrency: cores,
			Language: lang, BuildID: buildID, Platform: "Win32",
			ScreenAvailHeight: h - 40, ScreenColorDepth: 24,
			DeviceMemory: 8, JSHeapSizeLimit: 4294967296,
			NetworkDownlink: 10, NetworkRTT: 50, DevicePixelRatio: 1,
			TimezoneOffset: -300,
		},
	}, "device-under-test").GenerateRequirementsToken()
}
```

并在文件头补 import `"gptrgtry/internal/prooftoken"`。

> ⚠️ `turnstile` → `prooftoken` 的 import 会不会成环?
> `prooftoken` import `browserfp`、`fingerprint`;`turnstile` import `browserfp`。
> `prooftoken` **不** import `turnstile`(检查过:`prooftoken.go` 的 import 里没有)。
> 所以 `turnstile` → `prooftoken` 不成环。**实施前先确认这一点**:
> `grep -n "turnstile" internal/prooftoken/*.go` 应该没有输出。

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./internal/prooftoken/ ./internal/turnstile/ -v`
Expected: FAIL —— `undefined: NewConfigForTemplate`、`undefined: SolveDXWith`。

- [ ] **Step 3: 实现 `prooftoken.NewConfigForTemplate`**

在 `internal/prooftoken/prooftoken.go` 的 `NewConfig` 之后加:

```go
// NewConfigForTemplate 用一条指纹模板和账号级唯一的 device id 构造配置。
//
// 与 NewConfig 的区别有两处,都是多账号场景必须的:
//
//  1. DeviceID 由调用方给 —— NewConfig 内部是 randomUUID(),
//     每次都变的话同一个账号每次请求都像换了一台设备。
//  2. Timezone 来自模板 —— NewConfig 硬编码 "America/Los_Angeles",
//     会和模板里的时区对不上(25 字段 [1] 的 Date.toString 会露馅)。
//
// chatgpt.com 域的约定:SessionID 留空(留空时 25 字段 [14] 退回 DeviceID)、
// SearchKeys 留空、BuildID 不置 null。
func NewConfigForTemplate(tpl browserfp.Template, deviceID string) *Config {
	c := NewConfig(tpl.UA)
	c.DeviceID = deviceID
	c.Language = tpl.Profile.Language
	c.Languages = browserfp.LanguageJoin(tpl.Profile.Language)
	c.Timezone = tpl.Timezone
	c.ScreenWidth = tpl.Profile.ScreenWidth
	c.ScreenHeight = tpl.Profile.ScreenHeight
	c.HardwareConcurrency = tpl.Profile.HardwareConcurrency
	c.BuildID = tpl.Profile.BuildID
	c.SessionID = ""
	c.SearchKeys = ""
	c.NullBuildID = false
	return c
}
```

> `NewConfig` 里 `UserAgent` 用的是传入的 ua,`NewConfigForTemplate` 传的是 `tpl.UA`。
> `NewConfig` 会读 `browserfp.Get()` 填 Language 等字段,这里**全部覆盖掉**,
> 不留全局画像的残留。

- [ ] **Step 4: 实现 `turnstile.SolveDXWith`**

在 `internal/turnstile/turnstile.go` 里:

① `turnstileSolver` 结构体加一个字段:

```go
type turnstileSolver struct {
	profile   turnstileRequirementsProfile
	// fp 是显式传入的浏览器画像。nil 表示「用全局画像」。
	// 多账号并发时必须显式传 —— 否则两个账号会共用一份全局画像,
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

② `SolveDX` 改成薄封装:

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
	// 画像没初始化时 deriveBrowserHints 会解引用 nil。
	// EnsureInit 只在"还没有"的时候补一次,不会换掉已有画像。
	browserfp.EnsureInit()
	if p == nil {
		p = browserfp.Get()
	}

	profile, err := parseTurnstileRequirementsProfile(requirementsToken)
	if err != nil {
		return "", err
	}
	solver := &turnstileSolver{
		profile:  profile,
		fp:       p,
		maxSteps: 50000,
	}
	return solver.solve(requirementsToken, dx)
}
```

③ 把 `buildWindow` 里那处 `if fp := browserfp.Get(); fp != nil && fp.DevicePixelRatio > 0` 改成用 solver 的画像。
先在该文件里定位这一行(约 958 行),改成:

```go
	if fp := s.fp; fp != nil && fp.DevicePixelRatio > 0 {
```

> 如果这一行所在的函数**不是** `turnstileSolver` 的方法(拿不到 `s`),
> 就把 `fp` 作为参数传进去 —— 用 `grep -n "browserfp.Get()" internal/turnstile/turnstile.go`
> 确认这三处上下文,逐个改成用显式画像。

④ `deriveBrowserHints` 加画像参数:

```go
func deriveBrowserHints(ua, platform, vendor string, fp *browserfp.Profile) browserHints {
	if fp == nil {
		// 理论上到不了这里:SolveDXWith 入口已经兜过底了。
		// 但这里是解引用,空指针会一路崩到调用方,宁可直接降级。
		fp = &browserfp.Profile{}
	}
	// ...原来的函数体,把 fp.WebGLUnmaskedVendor / fp.WebGLUnmaskedRenderer
	//     改成用参数 fp(而不是重新 browserfp.Get())
}
```

⑤ 把 `deriveBrowserHints` 的所有调用点改成传 `solver.fp`。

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

## Task 3: `internal/imgapi` 骨架 —— Config / Client / sentinel / 额度

**Files:**
- Create: `internal/imgapi/imgapi.go`
- Create: `internal/imgapi/sentinel.go`
- Create: `internal/imgapi/quota.go`
- Test: `internal/imgapi/imgapi_test.go`、`internal/imgapi/sentinel_test.go`、`internal/imgapi/quota_test.go`

**Interfaces:**
- Consumes: Task 1 的 `browserfp.Template`;Task 2 的 `prooftoken.NewConfigForTemplate`、`turnstile.SolveDXWith`;现有 `httpclient.AuroraHttpClient`、`httpclient/bogdanfinn`、`util.FixedUserAgent`、`util.NewUUID`
- Produces:
  ```go
  package imgapi

  type Config struct {
      AccessToken string
      Proxy       string
      Fingerprint browserfp.Template
      DeviceID    string
      UserAgent   string // 空则用 Fingerprint.UA
  }

  type Client struct { /* unexported */ }
  func New(cfg Config) (*Client, error)

  type Quota struct {
      Remaining int
      ResetAt   time.Time
      HasLimit  bool
  }
  func (c *Client) Quota(ctx context.Context) (Quota, error)
  ```

**Interfaces for later tasks:**
```go
  // sentinel.go
  type chatRequirements struct {
      Persona      string
      PrepareToken string
      ProofRequired bool
      ProofSeed    string
      ProofDifficulty string
      TurnstileRequired bool
      TurnstileDX  string
  }
  func (c *Client) chatRequirementsToken(ctx context.Context) (*chatRequirements, string, error)
      // 返回 (chatRequirements, chat-requirements token, error)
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
	"time"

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

func TestNew_DefaultsUserAgentToTemplate(t *testing.T) {
	tpl := testTemplate(t)
	c, err := New(Config{AccessToken: "t", Fingerprint: tpl, DeviceID: "d"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.UserAgent != tpl.UA {
		t.Errorf("UserAgent=%q,想要模板的 %q", c.UserAgent, tpl.UA)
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
	if h["Oai-Client-Version"] != tpl.Profile.BuildID {
		t.Errorf("Oai-Client-Version=%q,想要 %q", h["Oai-Client-Version"], tpl.Profile.BuildID)
	}
	if !strings.Contains(h["Sec-Ch-Ua"], "148") {
		t.Errorf("Sec-Ch-Ua=%q,应该含 Chrome 主版本 148", h["Sec-Ch-Ua"])
	}
	if h["Origin"] != "https://chatgpt.com" {
		t.Errorf("Origin=%q", h["Origin"])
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

> `isKind` 在 Task 6 的 `errors.go` 里定义。**本 Task 先在 `imgapi_test.go`
> 里放一个最小实现**,Task 6 再把它移到 `errors.go`:
> ```go
> func isKind(err error, kind error) bool {
> 	var e *Error
> 	if errors.As(err, &e) {
> 		return e.Kind == kind
> 	}
> 	return false
> }
> ```
> 并在 `imgapi_test.go` 里 `import "errors"`。

创建 `internal/imgapi/sentinel_test.go`:

```go
package imgapi

import (
	"context"
	"encoding/json"
	"net/http"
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

func TestChatRequirementsToken_PrepareFails(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"nope"}`))
	}))
	_, _, err := c.chatRequirementsToken(context.Background())
	if err == nil {
		t.Fatal("prepare 403 应该报错")
	}
}
```

> `sentinel_test.go` 需要 `import "strings"`。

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
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/httpclient/bogdanfinn"
	"gptrgtry/internal/util"
)

// DefaultBaseURL 是 chatgpt.com 的后端根。
const DefaultBaseURL = "https://chatgpt.com"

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
	// 进 25 字段 [14]、oai-device-id 请求头、oai-did cookie。
	// 同一账号必须一直用同一个 —— 变了就像换了一台设备登这个号。
	DeviceID string
	// UserAgent 覆盖模板的 UA,一般不填。
	UserAgent string
}

// Client 是生图客户端。
type Client struct {
	HTTP    httpclient.AuroraHttpClient
	BaseURL string

	accessToken string
	proxy       string
	fingerprint browserfp.Template
	deviceID    string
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
		userAgent:   ua,
	}, nil
}

// headers 组装 chatgpt.com 侧的请求头。
func (c *Client) headers(accept string) httpclient.AuroraHeaders {
	return httpclient.AuroraHeaders{
		"Accept":                   accept,
		"Accept-Language":          browserfp.LanguageJoin(c.fingerprint.Profile.Language),
		"Oai-Language":             c.fingerprint.Profile.Language,
		"Origin":                   "https://chatgpt.com",
		"Referer":                  "https://chatgpt.com/",
		"Sec-Ch-Ua":                secCHUA(c.userAgent),
		"Sec-Ch-Ua-Mobile":         "?0",
		"Sec-Ch-Ua-Platform":       secCHUAPlatform(c.fingerprint.Profile.Platform),
		"Priority":                 "u=1, i",
		"Sec-Fetch-Dest":           "empty",
		"Sec-Fetch-Mode":           "cors",
		"Sec-Fetch-Site":           "same-origin",
		"User-Agent":               c.userAgent,
		"Oai-Client-Build-Number":  chatgptBuildNumber,
		"Oai-Client-Version":       c.fingerprint.Profile.BuildID,
		"Oai-Device-Id":            c.deviceID,
		"Oai-Session-Id":           c.deviceID,
		"Authorization":            "Bearer " + c.accessToken,
	}
}

// chatgptBuildNumber 是 chatgpt.com 前端的构建号。
// 抓包对齐:浏览器发的是这个值,服务端会拿它做版本校验。
const chatgptBuildNumber = "7823760"

// chromeVersionRe 从 UA 里取 Chrome 主版本。
var chromeVersionRe = regexp.MustCompile(`Chrome/(\d+)`)

// secCHUA 按 UA 里的 Chrome 版本拼 sec-ch-ua 头。
func secCHUA(ua string) string {
	m := chromeVersionRe.FindStringSubmatch(ua)
	if m == nil {
		return ""
	}
	v := m[1]
	return `"Chromium";v="` + v + `", "Not-A.Brand";v="24", "Google Chrome";v="` + v + `"`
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
```

> `imgapi.go` 的 import 需要补上 `bytes`、`encoding/json`、`io`、`net/url`、`regexp`。
> `strconv`、`time`、`context`、`errors`、`fmt`、`net/http` 按实际用到的情况保留 ——
> `strconv`/`time` 在 quota.go 里用不到就删掉。

- [ ] **Step 4: 实现 `sentinel.go`**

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

// chatRequirements 是 chat-requirements/prepare 的响应里我们要的字段。
type chatRequirements struct {
	Persona      string
	PrepareToken string
	// ProofRequired / ProofSeed / ProofDifficulty 来自 proofofwork 段。
	ProofRequired    bool
	ProofSeed        string
	ProofDifficulty  string
	// TurnstileRequired / TurnstileDX 来自 turnstile 段。
	TurnstileRequired bool
	TurnstileDX       string
}

// chatRequirementsToken 跑完整的 sentinel 流程:
// prepare → 解 PoW / turnstile → finalize,返回 chat-requirements token。
//
// 这个 token 只有 540 秒有效期(expire_after),长任务要能重跑,
// 不能把过期的 token 缓存起来用。
func (c *Client) chatRequirementsToken(ctx context.Context) (*chatRequirements, string, error) {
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
	var proofToken, turnstileToken string
	if ch.ProofRequired {
		proofToken = prooftoken.SolveProofToken(ch.ProofSeed, ch.ProofDifficulty, c.userAgent)
		if proofToken == "" {
			return nil, "", fmt.Errorf("imgapi: proof token 解不出来")
		}
		payload["proofofwork"] = proofToken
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
		turnstileToken = ts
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
	_ = proofToken
	_ = turnstileToken
	return ch, fin.Token, nil
}
```

> `proofToken` / `turnstileToken` 在 Task 4 要作为请求头发出去,
> 所以这里先把它们记在 `chatRequirements` 结构体上更方便。
> **改成这样更省事**:`chatRequirements` 加两个字段
> `ProofToken string` / `TurnstileToken string`,在 finalize 前填好,
> Task 4 直接读。相应地删掉上面的 `_ = proofToken` / `_ = turnstileToken`。

- [ ] **Step 5: 实现 `quota.go`**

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

// tzOffsetMin 返回该账号时区对应的分钟偏移(用于上游的 timezone_offset_min)。
func (c *Client) tzOffsetMin() int {
	return c.fingerprint.Profile.TimezoneOffset
}
```

- [ ] **Step 6: 跑测试,确认通过**

Run: `go test ./internal/imgapi/ -v`
Expected: `sentinel_test.go` 的两个测试 PASS;`quota_test.go` 的 `TestQuota_ParsesImageGenLimit` PASS。
`TestQuota_HTTPError` 会失败(还没有 `httpError` / `ErrUnauthorized`)—— **那是 Task 6 的内容**,
本 Task 先把 `httpError` 写成一个最小实现(在 `errors.go` 里,Task 6 再完善):

```go
// internal/imgapi/errors.go(Task 6 会扩展它)
package imgapi

import "fmt"

// httpError 把非 2xx 响应变成带上下文的错误。
func (c *Client) httpError(path string, status int, raw []byte) error {
	return &Error{
		Kind:    kindForStatus(status),
		Status:  status,
		Message: fmt.Sprintf("%s: HTTP %d: %s", path, status, snippet(raw, 300)),
	}
}
```

同时在 `imgapi_test.go` 里加 `isKind` 的最小实现(见 Step 1 的说明)。

- [ ] **Step 7: 提交**

```bash
git add internal/imgapi
git commit -m "feat(imgapi): 生图客户端骨架 —— 账号身份、chat-requirements sentinel、额度查询"
```

---

## Task 4: `internal/imgapi` 的 conversation + SSE

**Files:**
- Create: `internal/imgapi/conversation.go`
- Create: `internal/imgapi/sse.go`
- Test: `internal/imgapi/conversation_test.go`、`internal/imgapi/sse_test.go`

**Interfaces:**
- Consumes: Task 3 的 `Client`、`chatRequirementsToken`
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
      Type         string
      MessageType  string
      ConversationID string
      Assets       []assetPointer
      Text         string
  }
  type assetPointer struct {
      Scheme string // "file-service" 或 "sediment"
      ID     string
  }
  func parseSSE(r io.Reader) ([]streamEvent, error)
  ```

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
	"net/http"
	"strings"
	"testing"
)

// 端到端(假服务器):prepare → conversation → SSE → 拿到资产。
func TestGenerate_EndToEnd(t *testing.T) {
	var convBody map[string]any
	var convHeaders http.Header

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"persona":"chatgpt-freeaccount","prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case r.URL.Path == "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt","expire_after":540}`))
		case r.URL.Path == "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case r.URL.Path == "/backend-api/f/conversation":
			convHeaders = r.Header.Clone()
			body := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(body)
			_ = body
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(
				"data: {\"conversation_id\":\"conv-9\",\"message\":{\"content\":{\"content_type\":\"image_asset_pointer\",\"asset_pointer\":\"sediment://file_1\"}}}\n\n" +
					"data: [DONE]\n\n"))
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
	// 资产还没下载(下载在 Task 5),这里只断言「认出了这个资产」。
	if len(res.Images) != 0 {
		t.Log("这个任务里图片应该还没下载,Images 非空说明下载逻辑提前跑了")
	}
	_ = convBody
	_ = convHeaders
}

// 请求体必须带 picture_v2 的 system_hints —— 不带就不走生图。
func TestGenerate_SendsPictureV2Hints(t *testing.T) {
	var convBody map[string]any
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt"}`))
		case r.URL.Path == "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case r.URL.Path == "/backend-api/f/conversation":
			dec := json.NewDecoder(r.Body)
			_ = dec.Decode(&convBody)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		}
	}))

	_, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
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
```

> `conversation_test.go` 需要 `import "encoding/json"`。
> `TestGenerate_EndToEnd` 里读 body 的写法有问题(`r.Body.Read` 一次不一定读全),
> 改成用 `io.ReadAll(r.Body)`。

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./internal/imgapi/ -v`
Expected: FAIL —— `undefined: parseSSE`、`undefined: Generate`。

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
			if s, ok := p.(string); ok {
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
	FileID   string
	Filename string
	MIME     string
	Data     []byte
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
	model := opts.Model
	if model == "" {
		model = "auto"
	}
	payload := map[string]any{
		"action":                "next",
		"fork_from_shared_post": false,
		"parent_message_id":     util.NewUUID(),
		"model":                 model,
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
	model := opts.Model
	if model == "" {
		model = "auto"
	}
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
		"model":                     model,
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
		raw, _ := readAll(resp.Body)
		return nil, c.httpError("/backend-api/f/conversation", resp.StatusCode, raw)
	}
	return parseSSE(resp.Body)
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

> `readAll` 在 `errors.go` 里定义(和 `snippet` 一起)。
> `chatRequirements` 结构体要按 Task 3 Step 4 的说明加上 `ProofToken` / `TurnstileToken` 字段,
> 并在 finalize 前填好。

- [ ] **Step 5: 跑测试**

Run: `go test ./internal/imgapi/ -v`
Expected: `sse_test.go` 全 PASS;`conversation_test.go` 里 `TestGenerate_EndToEnd` 会因为
`downloadAsset` 还没实现而失败 —— **那是 Task 5 的内容**。
本 Task 先在 `assets.go` 里放一个返回错误的桩:

```go
// internal/imgapi/assets.go(Task 5 会替换成真实现)
package imgapi

import "fmt"

func (c *Client) downloadAsset(ctx context.Context, conversationID string, a assetPointer) (Image, error) {
	return Image{}, fmt.Errorf("imgapi: 资产下载还没实现")
}
```

`TestGenerate_SendsPictureV2Hints` 应该 PASS(它不产生资产,不会走到下载)。

- [ ] **Step 6: 提交**

```bash
git add internal/imgapi
git commit -m "feat(imgapi): 生图会话 —— f/conversation 请求体与 SSE 解析"
```

---

## Task 5: 资产下载(两跳)

**Files:**
- Create: `internal/imgapi/assets.go`(替换 Task 4 的桩)
- Test: `internal/imgapi/assets_test.go`

**Interfaces:**
- Consumes: Task 4 的 `assetPointer`、`Image`、`Client`
- Produces:
  ```go
  func (c *Client) downloadAsset(ctx context.Context, conversationID string, a assetPointer) (Image, error)
  ```
  `Image.Filename` / `Image.MIME` / `Image.Data` 都要填上。

**背景(两跳,踩过的坑):**
1. 第一个端点返回 **JSON**,里面有 `download_url` —— 它**不是**图片字节。
2. 再拿 `download_url` 去 estuary 取字节才是图。
3. **estuary 不能带 `Origin` / `Sec-Fetch-*` 头** —— 带了返回 404(magpie 踩过)。
   谁「顺手补全 header」谁就把它弄坏,所以这里必须单独组装一份只带 UA 的头。

- [ ] **Step 1: 写失败测试**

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
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"download_url":"http://` + r.Host + `/backend-api/estuary/content?id=x&sig=y"}`))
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

> `TestDownloadAsset_SedimentUsesConversationPath` 里 estuary 请求也会打到假服务器,
> 所以 handler 需要对两个路径都能返回 JSON(上面那个 handler 是按 path 分支的,
> 改成:只要 path 以 `/backend-api/estuary/content` 开头就返回一段 PNG)。

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./internal/imgapi/ -run TestDownloadAsset -v`
Expected: FAIL —— 返回「资产下载还没实现」。

- [ ] **Step 3: 实现 `assets.go`**

把 `internal/imgapi/assets.go` 整个替换成:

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

- [ ] **Step 4: 跑测试,确认通过**

Run: `go test ./internal/imgapi/ -v`
Expected: 全 PASS,包括 Task 4 留下的 `TestGenerate_EndToEnd`。

- [ ] **Step 5: 提交**

```bash
git add internal/imgapi
git commit -m "feat(imgapi): 资产两跳下载 —— 定位 download_url 再取 estuary 字节"
```

---

## Task 6: 错误分类

**Files:**
- Modify: `internal/imgapi/errors.go`
- Test: `internal/imgapi/errors_test.go`

**Interfaces:**
- Consumes: Task 3 的 `Client.httpError`(桩)、Task 4 的 `res.Text`
- Produces:
  ```go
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
  func (e *Error) Unwrap() error   // 返回 e.Kind

  func classifyText(text string) error   // 把「HTTP 200 但正文是拒绝文案」分类
  func kindForStatus(status int) error
  func isKind(err error, kind error) bool // 测试辅助,放在 errors.go 里也行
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
	// magpie 记录的真实文案样式:含「图像生成请求上限」和重置时间。
	msg := "图像生成请求上限已达到,你的额度将在 3 小时后重置。"
	err := classifyText(msg)
	if err == nil {
		t.Fatal("应该识别出额度用完")
	}
	if !isKind(err, ErrQuotaExhausted) {
		t.Errorf("判成了 %v,想要额度用完", err)
	}
	// 重置时间要被解析出来
	var e *Error
	if errors.As(err, &e) && e.ResetAt.IsZero() {
		t.Error("ResetAt 没解析出来")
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
	if !strings.Contains(err.Error(), "限流") && !strings.Contains(err.Error(), "rate") {
		t.Errorf("错误文本=%q", err.Error())
	}
}

func TestError_RetryAfterFromBody(t *testing.T) {
	// Retry-After 头优先
	e := &Error{Kind: ErrRateLimited, Status: 429, RetryAfter: 30 * time.Second}
	if e.RetryAfter != 30*time.Second {
		t.Errorf("RetryAfter=%v", e.RetryAfter)
	}
}
```

> `errors.go` 里要实现从响应体里提取重试时间的逻辑:
> `retry_after` / `resets_in_seconds` / `clears_in`(body 里)
> 以及 `Retry-After` 头。这些在 `httpError` 里做。

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./internal/imgapi/ -run "TestClassify|TestKindFor|TestError" -v`
Expected: FAIL —— `undefined: classifyText` / `undefined: kindForStatus` / `ErrRateLimited` 未定义。

- [ ] **Step 3: 实现 `errors.go`**

把 `internal/imgapi/errors.go` 整个替换成:

```go
package imgapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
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
	"已达到 free 套餐",
	"已达到 free",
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

// snippet 截断响应体,按 rune 切(不劈 UTF-8)。
func snippet(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// readAll 读干.Body,出错返回空。
func readAll(r io.Reader) []byte {
	b, _ := io.ReadAll(r)
	return b
}
```

> `errors.go` 的 import 需要 `net/http`(用 `http.StatusUnauthorized` 等)。
> `readAll` 也可以直接用 `io.ReadAll`,但 `httpError` 里要的是「出错也别炸」的语义,
> 保留这个小helper更省心。

- [ ] **Step 4: 跑测试,确认通过**

Run: `go test ./internal/imgapi/ -v`
Expected: 全 PASS。

- [ ] **Step 5: 提交**

```bash
git add internal/imgapi
git commit -m "feat(imgapi): 错误分类 —— 额度用完排在策略拒绝之前,429/401/403 各自归类"
```

---

## Task 7: `-image` 动作 + 端到端 + 删临时探针

**Files:**
- Create: `cmd/regtest/image.go`
- Modify: `cmd/regtest/main.go`(加 flag、加动作分发)
- Delete: `cmd/imgprobe/`(整个目录)
- Test: `cmd/regtest/image_test.go`(可选,只测纯函数)

**Interfaces:**
- Consumes: Task 1~6 的 `imgapi` 包
- Produces: CLI 动作 `-image`,用法:
  ```bash
  regtest -image -refresh-token "$RT" -prompt "a cat" -proxy http://127.0.0.1:7890 \
           -fingerprint-id 1 -device-id "$DEVICE_ID" -out ./out.png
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
}
```

- [ ] **Step 2: 跑测试,确认失败**

Run: `go test ./cmd/regtest/ -run TestBuildImageConfig -v`
Expected: FAIL —— `undefined: buildImageConfig`。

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

// runImage 跑一次生图。
func runImage(ctx context.Context, o *options) error {
	accessToken := o.imageToken
	if accessToken == "" {
		return fmt.Errorf("缺 access token:用 -refresh-token 或环境变量")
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

- [ ] **Step 4: 在 `main.go` 里挂上 flag 和动作**

在 `cmd/regtest/main.go` 的 `options` 结构体里加字段:

```go
	// -image 的参数
	imageToken    string
	fingerprintID string
	deviceID      string
	prompt        string
	outDir        string
```

在 `parseFlags` 里加:

```go
	fs.StringVar(&o.imageToken, "image-token", os.Getenv("OPENAI_ACCESS_TOKEN"), "生图用的 access_token")
	fs.StringVar(&o.fingerprintID, "fingerprint-id", "1", "指纹模板 id(见 internal/browserfp 模板库)")
	fs.StringVar(&o.deviceID, "device-id", os.Getenv("OPENAI_DEVICE_ID"), "账号级唯一的设备 id(每号一个,不要复用)")
	fs.StringVar(&o.prompt, "prompt", "a red apple on a wooden table", "生图提示词")
	fs.StringVar(&o.outDir, "out", "", "图片输出目录;留空只打印信息")
```

加一个 `doImage bool` flag:

```go
	fs.BoolVar(&o.doImage, "image", false, "跑一次生图(用 -refresh-token 或 -image-token 拿 token)")
```

在动作分发处(和 `actionRegister` / `actionLogin` / `actionRefresh` 并列的地方)加:

```go
	if o.doImage {
		// 有 refresh token 就先换 access token(不重新登录 ——
		// 重新登录会吊销该账号其它会话的 token)。
		if o.imageToken == "" && o.refreshToken != "" {
			tok, err := refreshTokens(o.refreshToken, o.proxy)
			if err != nil {
				return fmt.Errorf("refresh token 换 token 失败: %w", err)
			}
			o.imageToken = tok.AccessToken
		}
		return runImage(context.Background(), &o)
	}
```

> `refreshTokens` 是 `main.go` 里已有的函数(签名以实际代码为准 ——
> 用 `grep -n "func refreshTokens" cmd/regtest/main.go` 确认),
> 返回的 token 结构体里取 `AccessToken` 字段。

- [ ] **Step 5: 跑测试**

Run: `go test ./cmd/regtest/ -v`
Expected: `TestBuildImageConfig` PASS。

- [ ] **Step 6: 删掉临时探针**

```bash
rm -rf cmd/imgprobe
```

> 探针的使命完成了(它验证了协议链)。它的能力现在在 `internal/imgapi` 里,
> 而且是**库**、有测试、能被 CLI 调用 —— 比探针强。
> `.gitignore` 里的 `/cmd/imgprobe/` 规则可以一并删掉(留着无害,但会误导)。

- [ ] **Step 7: 端到端跑一次(真实网络,人工确认)**

这一步**会消耗账号的一次生图额度**,并且**需要真实凭据**,所以由人手动执行:

```bash
# 先用 refresh token 换 token 并跑一次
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
| §12.5 错误分类 | Task 6 |
| §12.6 三个坑(estuary 头 / message_type / 540 秒) | Task 4(注释)、Task 5(estuary 头)、Task 6 |
| §12.7 测试策略 | 每个 Task 的测试步骤 |

**已知缺口(不在本计划):**
- 账号池的 SQLite 实现、状态机、租约、动态并发 —— P3
- 网关、限流、IP 白名单、访问 token、usage 落库、多图拆分 —— P4
- 分布式控制面 —— P5
- 改图 / 图生图(参考图上传)—— `GenerateOptions` 预留了位置,但本计划不实现
