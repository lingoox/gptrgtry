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
// webglUnmaskedRenderersMap(这两者按**同一下标**对齐,不是按 vendor 名查表:
// renderer 必须取自它自己 vendor 那一组的列表),分辨率取 screenResolutions,
// DPR 取 devicePixelRatios,网络取 networkDownlinks 与 networkRTTs。
// 单测会挡住不配对的 GPU。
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
	{
		ID:       7,
		Name:     "win-chrome148-2560x1440-en-US",
		UA:       "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/New_York",
		Profile: Profile{
			Language:              "en-US",
			BuildID:               DefaultBuildID,
			Platform:              "Win32",
			ScreenWidth:           2560,
			ScreenHeight:          1440,
			ScreenAvailHeight:     1400,
			ScreenColorDepth:      24,
			HardwareConcurrency:   12,
			DeviceMemory:          8,
			JSHeapSizeLimit:       4294967296,
			NetworkDownlink:       9.75,
			NetworkRTT:            50,
			DevicePixelRatio:      1,
			TimezoneOffset:        -300,
			WebGLUnmaskedVendor:   "Google Inc. (NVIDIA)",
			WebGLUnmaskedRenderer: "ANGLE (NVIDIA, NVIDIA GeForce RTX 3080 (0x00002206) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:       8,
		Name:     "win-chrome147-1366x768-zh-CN",
		UA:       "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		Timezone: "Asia/Shanghai",
		Profile: Profile{
			Language:              "zh-CN",
			BuildID:               DefaultBuildID,
			Platform:              "Win32",
			ScreenWidth:           1366,
			ScreenHeight:          768,
			ScreenAvailHeight:     728,
			ScreenColorDepth:      24,
			HardwareConcurrency:   8,
			DeviceMemory:          8,
			JSHeapSizeLimit:       4294967296,
			NetworkDownlink:       9.35,
			NetworkRTT:            100,
			DevicePixelRatio:      1,
			TimezoneOffset:        480,
			WebGLUnmaskedVendor:   "Google Inc. (Intel)",
			WebGLUnmaskedRenderer: "ANGLE (Intel, Intel(R) Arc(TM) A750 Graphics (0x000056A1) Direct3D11 vs_5_0 ps_5_0, D3D11)",
		},
	},
	{
		ID:       9,
		Name:     "mac-chrome148-1440x900-en-US",
		UA:       "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/Chicago",
		Profile: Profile{
			Language:              "en-US",
			BuildID:               DefaultBuildID,
			Platform:              "MacIntel",
			ScreenWidth:           1440,
			ScreenHeight:          900,
			ScreenAvailHeight:     875,
			ScreenColorDepth:      30,
			HardwareConcurrency:   8,
			DeviceMemory:          8,
			JSHeapSizeLimit:       4294967296,
			NetworkDownlink:       8.45,
			NetworkRTT:            50,
			DevicePixelRatio:      2,
			TimezoneOffset:        -360,
			WebGLUnmaskedVendor:   "Google Inc. (Apple)",
			WebGLUnmaskedRenderer: "ANGLE (Apple, ANGLE Metal Renderer: Apple M1, Unspecified Version)",
		},
	},
	{
		ID:       10,
		Name:     "linux-chrome148-1920x1080-en-US",
		UA:       "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
		Timezone: "America/Los_Angeles",
		Profile: Profile{
			Language:              "en-US",
			BuildID:               DefaultBuildID,
			Platform:              "Linux x86_64",
			ScreenWidth:           1920,
			ScreenHeight:          1080,
			ScreenAvailHeight:     1040,
			ScreenColorDepth:      24,
			HardwareConcurrency:   8,
			DeviceMemory:          8,
			JSHeapSizeLimit:       4294967296,
			NetworkDownlink:       9.75,
			NetworkRTT:            50,
			DevicePixelRatio:      1,
			TimezoneOffset:        -480,
			WebGLUnmaskedVendor:   "Google Inc. (Intel)",
			WebGLUnmaskedRenderer: "ANGLE (Intel, Mesa Intel(R) HD Graphics 630 (KBL GT2), OpenGL 4.6)",
		},
	},
	{
		ID:       11,
		Name:     "linux-chrome147-1920x1080-zh-CN",
		UA:       "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/147.0.0.0 Safari/537.36",
		Timezone: "Asia/Shanghai",
		Profile: Profile{
			Language:              "zh-CN",
			BuildID:               DefaultBuildID,
			Platform:              "Linux x86_64",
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
			WebGLUnmaskedRenderer: "ANGLE (AMD, AMD Radeon RX 6700 XT (radeonsi, navi22, LLVM 16.0.0, DRM 3.49, 6.5.0-15-generic), OpenGL 4.6)",
		},
	},
	{
		ID:       12,
		Name:     "linux-chrome146-1536x864-en-US",
		UA:       "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36",
		Timezone: "America/New_York",
		Profile: Profile{
			Language:              "en-US",
			BuildID:               DefaultBuildID,
			Platform:              "Linux x86_64",
			ScreenWidth:           1536,
			ScreenHeight:          864,
			ScreenAvailHeight:     824,
			ScreenColorDepth:      24,
			HardwareConcurrency:   12,
			DeviceMemory:          8,
			JSHeapSizeLimit:       4294967296,
			NetworkDownlink:       8.45,
			NetworkRTT:            100,
			DevicePixelRatio:      1.25,
			TimezoneOffset:        -300,
			WebGLUnmaskedVendor:   "Google Inc. (NVIDIA)",
			WebGLUnmaskedRenderer: "ANGLE (NVIDIA Corporation, NVIDIA GeForce RTX 3060/PCIe/SSE2, OpenGL 4.6.0 NVIDIA 535.146.02)",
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
