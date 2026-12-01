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
//
// ⚠️ 表里的值必须逐字取自本包的数据池
// (UserAgents / webglUnmaskedVendors / webglUnmaskedRenderersMap /
//
//	screenResolutions / devicePixelRatios / networkDownlinks / networkRTTs),
//
// 不要手写「看起来对」的字符串 —— 单测会挡住不配对的 GPU。
var templates = []Template{
	{
		ID:       1,
		Name:     "win-chrome148-1920x1080-en-US",
		UA:       "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/New_York",
		Profile: Profile{
			Language:              "en-US",
			BuildID:               DefaultBuildID,
			Platform:              "Win32",
			ScreenWidth:           1920,
			ScreenHeight:          1080,
			ScreenAvailHeight:     1040,
			ScreenColorDepth:      24,
			HardwareConcurrency:   8,
			DeviceMemory:          8,
			JSHeapSizeLimit:       4294967296,
			NetworkDownlink:       10,
			NetworkRTT:            50,
			DevicePixelRatio:      1,
			TimezoneOffset:        -300,
			WebGLUnmaskedVendor:   "Google Inc. (Intel)",
			WebGLUnmaskedRenderer: "ANGLE (Intel, Intel(R) UHD Graphics 630 (0x00003E9B) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:       2,
		Name:     "win-chrome148-1536x864-en-US",
		UA:       "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/Los_Angeles",
		Profile: Profile{
			Language:              "en-US",
			BuildID:               DefaultBuildID,
			Platform:              "Win32",
			ScreenWidth:           1536,
			ScreenHeight:          864,
			ScreenAvailHeight:     824,
			ScreenColorDepth:      24,
			HardwareConcurrency:   12,
			DeviceMemory:          16,
			JSHeapSizeLimit:       8589934592,
			NetworkDownlink:       9.75,
			NetworkRTT:            50,
			DevicePixelRatio:      1.25,
			TimezoneOffset:        -480,
			WebGLUnmaskedVendor:   "Google Inc. (NVIDIA)",
			WebGLUnmaskedRenderer: "ANGLE (NVIDIA, NVIDIA GeForce RTX 3060 (0x00002504) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:       3,
		Name:     "win-chrome147-1920x1080-zh-CN",
		UA:       "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		Timezone: "Asia/Shanghai",
		Profile: Profile{
			Language:              "zh-CN",
			BuildID:               DefaultBuildID,
			Platform:              "Win32",
			ScreenWidth:           1920,
			ScreenHeight:          1080,
			ScreenAvailHeight:     1032,
			ScreenColorDepth:      24,
			HardwareConcurrency:   16,
			DeviceMemory:          16,
			JSHeapSizeLimit:       8589934592,
			NetworkDownlink:       10,
			NetworkRTT:            50,
			DevicePixelRatio:      1,
			TimezoneOffset:        480,
			WebGLUnmaskedVendor:   "Google Inc. (AMD)",
			WebGLUnmaskedRenderer: "ANGLE (AMD, AMD Radeon RX 6600 (0x000073FF) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:       4,
		Name:     "win-chrome146-1366x768-zh-CN",
		UA:       "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36",
		Timezone: "Asia/Shanghai",
		Profile: Profile{
			Language:              "zh-CN",
			BuildID:               DefaultBuildID,
			Platform:              "Win32",
			ScreenWidth:           1366,
			ScreenHeight:          768,
			ScreenAvailHeight:     728,
			ScreenColorDepth:      24,
			HardwareConcurrency:   4,
			DeviceMemory:          8,
			JSHeapSizeLimit:       4294967296,
			NetworkDownlink:       9.35,
			NetworkRTT:            100,
			DevicePixelRatio:      1,
			TimezoneOffset:        480,
			WebGLUnmaskedVendor:   "Google Inc. (Intel)",
			WebGLUnmaskedRenderer: "ANGLE (Intel, Intel(R) UHD Graphics 620 (0x00005917) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:       5,
		Name:     "mac-chrome148-2560x1600-en-US",
		UA:       "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/New_York",
		Profile: Profile{
			Language:              "en-US",
			BuildID:               DefaultBuildID,
			Platform:              "MacIntel",
			ScreenWidth:           2560,
			ScreenHeight:          1600,
			ScreenAvailHeight:     1575,
			ScreenColorDepth:      30,
			HardwareConcurrency:   8,
			DeviceMemory:          16,
			JSHeapSizeLimit:       8589934592,
			NetworkDownlink:       10,
			NetworkRTT:            50,
			DevicePixelRatio:      2,
			TimezoneOffset:        -300,
			WebGLUnmaskedVendor:   "Google Inc. (Apple)",
			WebGLUnmaskedRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M2, Unspecified Version)",
		},
	},
	{
		ID:       6,
		Name:     "mac-chrome147-2880x1800-en-US",
		UA:       "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		Timezone: "America/Los_Angeles",
		Profile: Profile{
			Language:              "en-US",
			BuildID:               DefaultBuildID,
			Platform:              "MacIntel",
			ScreenWidth:           2880,
			ScreenHeight:          1800,
			ScreenAvailHeight:     1775,
			ScreenColorDepth:      30,
			HardwareConcurrency:   12,
			DeviceMemory:          16,
			JSHeapSizeLimit:       8589934592,
			NetworkDownlink:       9.75,
			NetworkRTT:            50,
			DevicePixelRatio:      2,
			TimezoneOffset:        -480,
			WebGLUnmaskedVendor:   "Google Inc. (Apple)",
			WebGLUnmaskedRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M3, Unspecified Version)",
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
