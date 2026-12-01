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
