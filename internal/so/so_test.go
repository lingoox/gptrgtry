package so

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"gptrgtry/internal/browserfp"
)

// makeToken 造一个 requirements token:base64 编码的 25 字段指纹数组,
// 第 [4] 位放 UA(与 internal/turnstile 解析的是同一个结构)。
func makeToken(ua string) string {
	fields := make([]any, 25)
	for i := range fields {
		fields[i] = ""
	}
	fields[4] = ua
	raw, err := json.Marshal(fields)
	if err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

// TestUserAgentFromToken token 里的 [4] 就是 UA;取不到就返回空串。
func TestUserAgentFromToken(t *testing.T) {
	const ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36"

	if got := userAgentFromToken(makeToken(ua)); got != ua {
		t.Fatalf("userAgentFromToken() = %q, want %q", got, ua)
	}
	if got := userAgentFromToken(""); got != "" {
		t.Fatalf("userAgentFromToken(\"\") = %q, want empty", got)
	}
	if got := userAgentFromToken("not-base64-$$$"); got != "" {
		t.Fatalf("userAgentFromToken(garbage) = %q, want empty", got)
	}
}

// TestBuildWindow_UsesTokenUserAgent mock 里的 navigator.userAgent 必须与
// 请求头的 UA 同版本 —— 请求头的 UA 就是 25 字段指纹的 [4]。
//
// 之前这里写死 defaultUA(Chrome/148),而 auth 域的请求头已经改成 Chrome/146,
// 两边会对不上浏览器版本。
func TestBuildWindow_UsesTokenUserAgent(t *testing.T) {
	browserfp.Init()

	const ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36"

	s := newSOSolver()
	s.userAgent = userAgentFromToken(makeToken(ua))
	win := s.buildWindow()

	nav, ok := win["navigator"].(map[string]any)
	if !ok {
		t.Fatalf("window[navigator] = %T, want map[string]any", win["navigator"])
	}
	if got := nav["userAgent"]; got != ua {
		t.Fatalf("navigator.userAgent = %v, want %q", got, ua)
	}
}

// TestBuildWindow_FallsBackToDefaultUA token 取不到 UA 时退回默认值,
// 而不是发一个空串。
func TestBuildWindow_FallsBackToDefaultUA(t *testing.T) {
	browserfp.Init()

	s := newSOSolver()
	s.userAgent = ""
	win := s.buildWindow()

	nav, ok := win["navigator"].(map[string]any)
	if !ok {
		t.Fatalf("window[navigator] = %T, want map[string]any", win["navigator"])
	}
	if got := nav["userAgent"]; got != defaultUA {
		t.Fatalf("navigator.userAgent = %v, want %q", got, defaultUA)
	}
}
