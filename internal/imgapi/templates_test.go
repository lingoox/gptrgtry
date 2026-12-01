package imgapi

import (
	"regexp"
	"strings"
	"testing"

	"gptrgtry/internal/browserfp"
)

// 模板池的**每一条**模板派生出来的请求头都要自洽。
//
// 为什么重要:请求头是按模板派生的,模板池里那 11 条(id 2..12,
// 含 3 条 Linux、3 条 MacIntel)从来没被断言过 ——
// 「UA 说 Windows 而 sec-ch-ua-platform 说 macOS」这类矛盾只有断言能挡住。
func TestTemplates_HeadersAreSelfConsistent(t *testing.T) {
	tpls := browserfp.Templates()
	if len(tpls) != 12 {
		t.Fatalf("模板库有 %d 条(期望 12 条)—— 模板池变了,这条覆盖测试要跟着更新", len(tpls))
	}

	chromeVerRe := regexp.MustCompile(`Chrome/(\d+)`)
	secChromeRe := regexp.MustCompile(`"Google Chrome";v="(\d+)"`)

	for _, tpl := range tpls {
		t.Run(tpl.Name, func(t *testing.T) {
			c, err := New(Config{
				AccessToken: "test-access-token",
				Fingerprint: tpl,
				DeviceID:    "device-under-test",
			})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			h := c.headers("application/json")

			// 1. sec-ch-ua 里的 Chrome 版本 == UA 里的 Chrome 版本。
			uaM := chromeVerRe.FindStringSubmatch(tpl.UA)
			if uaM == nil {
				t.Fatalf("模板 UA 里没有 Chrome 版本:%q", tpl.UA)
			}
			secM := secChromeRe.FindStringSubmatch(h["Sec-Ch-Ua"])
			if secM == nil {
				t.Fatalf("Sec-Ch-Ua=%q,里面没有 Google Chrome 的版本", h["Sec-Ch-Ua"])
			}
			if secM[1] != uaM[1] {
				t.Errorf("Sec-Ch-Ua 的 Chrome 版本=%s,UA 里的是 %s", secM[1], uaM[1])
			}

			// 2. sec-ch-ua-platform 与 navigator.platform 相符。
			wantPlatform := wantSecPlatform(tpl.Profile.Platform)
			if h["Sec-Ch-Ua-Platform"] != wantPlatform {
				t.Errorf("Sec-Ch-Ua-Platform=%q,想要 %q(platform=%q)",
					h["Sec-Ch-Ua-Platform"], wantPlatform, tpl.Profile.Platform)
			}

			// 3. Accept-Language 的第一个语言码 == 模板语言。
			first := strings.Split(h["Accept-Language"], ",")[0]
			if first != tpl.Profile.Language {
				t.Errorf("Accept-Language=%q,第一个语言码=%q,想要 %q",
					h["Accept-Language"], first, tpl.Profile.Language)
			}

			// 4. oai-client-version == 模板 BuildID。
			if h["Oai-Client-Version"] != tpl.Profile.BuildID {
				t.Errorf("Oai-Client-Version=%q,想要 %q", h["Oai-Client-Version"], tpl.Profile.BuildID)
			}

			// 5. oai-language == 模板语言。
			if h["Oai-Language"] != tpl.Profile.Language {
				t.Errorf("Oai-Language=%q,想要 %q", h["Oai-Language"], tpl.Profile.Language)
			}
		})
	}
}

// wantSecPlatform 是 secCHUAPlatform 的独立复述 ——
// 判据写在这里,实现改了这条测试就会红(而不是跟着实现一起漂)。
func wantSecPlatform(platform string) string {
	switch platform {
	case "MacIntel":
		return `"macOS"`
	case "Linux x86_64", "Linux armv8l", "Linux i686":
		return `"Linux"`
	default:
		return `"Windows"`
	}
}
