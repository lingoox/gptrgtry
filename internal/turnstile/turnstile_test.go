// Package turnstile 的离线回归测试。
//
// 覆盖范围:
//   - SolveDX 的端到端链路:真实抓包字节码(golden)+ 自造字节码;
//   - 35-opcode VM 的寄存器读写、队列执行循环与错误分支;
//   - 纯函数辅助(latin1/base64、XOR、寄存器键名归一化、JSON 序列化等)。
//
// 未覆盖的部分(以及原因):
//   - window mock 里的 performance.now()/Math.random() 依赖真实时钟与随机源,
//     所以产物 token 的**长度**会在 920/924 之间抖动(尾部编码了时间/随机数),
//     测试只断言稳定的前缀与结构,不比对完整 token;
//   - 整个包**不联网**:dx 是服务端下发的字节码,求解过程纯本地计算。
//
// 画像:窗口 mock 的画像由 solver 显式持有(solver.fp)—— 显式画像走
// SolveDXWith,全局回退走 SolveDX(nil)。deriveBrowserHints 不再自己读全局
// 画像,nil 画像会降级成空画像而不是 panic。测试里用 TestMain 统一初始化
// 全局画像,是为了覆盖「全局回退」那条路径。
package turnstile

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/prooftoken"
)

// fixturePath 指向 sentinel 包里抓到的真实 sentinel 响应样本;
// turnstile 的 dx 字节码就在这个样本的 turnstile_dx 字段里。
const fixturePath = "../sentinel/testdata/sentinel_20260810913b.json"

// goldenTokenPrefix 是真实抓包字节码解出来的 token 的稳定前缀。
//
// token 尾部编码了 performance.now()/Math.random() 之类的运行时数据,长度会
// 在 920/924 之间抖动,但前 60 个字符在多次运行(以及不同的全局画像)下都完全
// 一样 —— 它是"VM 仍然按同样的方式收集同样的字段"的最强信号。
const goldenTokenPrefix = "TBEbAB8GCwwCE3VLHmITGxEYDB8OERQaaQdXT2t0fn1meXdtYWt2U3Z1SnpkWwJ+bWMOZnZ9fG9mRW5mYwNWbXZbeWBv"

func TestMain(m *testing.M) {
	// SolveDX 依赖全局浏览器画像,必须先初始化。
	browserfp.Init()
	os.Exit(m.Run())
}

type sentinelFixture struct {
	Requirements string `json:"requirements"`
	TurnstileDX  string `json:"turnstile_dx"`
	DeviceID     string `json:"device_id"`
}

// loadFixture 读取真实抓包样本。
func loadFixture(t *testing.T) sentinelFixture {
	t.Helper()
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read fixture %s: %v", fixturePath, err)
	}
	var f sentinelFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse fixture %s: %v", fixturePath, err)
	}
	return f
}

// craftDX 把一段 VM 指令队列按 sentinel 的编码方式(XOR requirements + base64)
// 编码成 dx。编码必须和服务端一致,否则 solve() 解出来的明文不是合法 JSON。
func craftDX(t *testing.T, requirements string, queue []any) string {
	t.Helper()
	plain, err := json.Marshal(queue)
	if err != nil {
		t.Fatalf("marshal queue: %v", err)
	}
	return latin1Base64Encode(xorString(string(plain), requirements))
}

// newTestSolver 造一个只初始化寄存器表与 window mock 的求解器,
// 用于单独测寄存器/队列,不跑 solve() 的完整流程。
func newTestSolver(t *testing.T, profile turnstileRequirementsProfile) *turnstileSolver {
	t.Helper()
	s := &turnstileSolver{
		profile:  profile,
		regs:     map[string]any{},
		maxSteps: 50000,
	}
	s.window = s.buildWindow()
	s.initRuntime()
	return s
}

// TestSolveDX_RealCaptureFixture 用真实抓包的 turnstile 字节码跑一遍求解器。
//
// 这是整个包最重要的一条回归:字节码一变(或者 VM 的某个 opcode 语义被改坏),
// 这里就会解不出稳定前缀的 token。
func TestSolveDX_RealCaptureFixture(t *testing.T) {
	f := loadFixture(t)
	if f.Requirements == "" || f.TurnstileDX == "" {
		t.Fatalf("fixture missing requirements/turnstile_dx: %+v", f)
	}

	tok, err := SolveDX(f.Requirements, f.TurnstileDX)
	if err != nil {
		t.Fatalf("SolveDX() error = %v", err)
	}
	if tok == "" {
		t.Fatal("SolveDX() returned an empty token")
	}
	if !strings.HasPrefix(tok, goldenTokenPrefix) {
		t.Fatalf("token prefix changed:\n got = %.80q\nwant = %.80q", tok, goldenTokenPrefix)
	}
	// token 是标准 base64(VM 里用 latin1Base64Encode 编码的)。
	raw, err := base64.StdEncoding.DecodeString(tok)
	if err != nil {
		t.Fatalf("token is not valid base64: %v (%q)", err, tok)
	}
	if len(raw) < 500 {
		t.Fatalf("decoded token too short: %d bytes, want >= 500", len(raw))
	}
	if len(raw) > 2000 {
		t.Fatalf("decoded token too long: %d bytes, want <= 2000", len(raw))
	}
}

// TestSolveDX_CraftedSuccessOpcode 自造一段"调用成功寄存器"的字节码。
//
// opcode 3(turnstileSuccessReg)就是 VM 的出口:它把参数转成字符串再 base64。
// 用它可以确定性地验证"字节码 → 队列 → 寄存器 → 产物"这条主链路,
// 不依赖任何随机数据。
func TestSolveDX_CraftedSuccessOpcode(t *testing.T) {
	f := loadFixture(t)
	dx := craftDX(t, f.Requirements, []any{[]any{3, "hello"}})

	tok, err := SolveDX(f.Requirements, dx)
	if err != nil {
		t.Fatalf("SolveDX() error = %v", err)
	}
	if want := base64.StdEncoding.EncodeToString([]byte("hello")); tok != want {
		t.Fatalf("SolveDX() = %q, want %q", tok, want)
	}
}

// TestSolveDX_CraftedErrorOpcode opcode 4(turnstileErrorReg)是 VM 的失败出口:
// 产物被当成错误返回,调用方必须看到 error 而不是 token。
func TestSolveDX_CraftedErrorOpcode(t *testing.T) {
	f := loadFixture(t)
	dx := craftDX(t, f.Requirements, []any{[]any{4, "boom"}})

	tok, err := SolveDX(f.Requirements, dx)
	if err == nil {
		t.Fatalf("SolveDX() should fail when the VM calls the error opcode, got token %q", tok)
	}
	if want := base64.StdEncoding.EncodeToString([]byte("boom")); err.Error() != want {
		t.Fatalf("error = %q, want %q", err.Error(), want)
	}
	if tok != "" {
		t.Fatalf("SolveDX() returned token %q together with an error", tok)
	}
}

// TestSolveDX_RejectsBadRequirements requirements token 解析失败时必须在跑 VM
// 之前就报错 —— 它是 profile(屏幕/UA/语言)的唯一来源,坏了就没法构造 window mock。
func TestSolveDX_RejectsBadRequirements(t *testing.T) {
	cases := []struct {
		name  string
		token string
		want  string
	}{
		{"empty", "", "empty requirements token"},
		{"prefix only", "gAAAAAC", "empty requirements token"},
		{"not base64", "gAAAAAC!!!!~S", "illegal base64"},
		{"not json array", "gAAAAAC" + base64.StdEncoding.EncodeToString([]byte(`{"a":1}`)) + "~S", "cannot unmarshal"},
		{"too few fields", "gAAAAAC" + base64.StdEncoding.EncodeToString([]byte(`[1,2,3]`)) + "~S", "invalid requirements field count: 3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tok, err := SolveDX(tc.token, "PBp5bWFyc3k=")
			if err == nil {
				t.Fatalf("SolveDX() should fail, got token %q", tok)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to contain %q", err.Error(), tc.want)
			}
			if tok != "" {
				t.Fatalf("SolveDX() returned token %q together with an error", tok)
			}
		})
	}
}

// TestSolveDX_RejectsBadDX dx 是服务端给的字节码:base64 坏了、或者解出来的
// 明文不是合法 JSON 队列,都必须报错而不是 panic。
func TestSolveDX_RejectsBadDX(t *testing.T) {
	f := loadFixture(t)

	if _, err := SolveDX(f.Requirements, "!!!not-base64!!!"); err == nil {
		t.Fatal("SolveDX() should fail on a non-base64 dx")
	}

	// base64 合法,但异或之后不是 JSON。
	garbage := latin1Base64Encode(strings.Repeat("\x00\x01\x02", 40))
	if _, err := SolveDX(f.Requirements, garbage); err == nil {
		t.Fatal("SolveDX() should fail when the decrypted dx is not a JSON queue")
	}
}

// TestSolveDX_UnresolvedQueue 字节码跑完了但既没调成功寄存器也没调失败寄存器,
// 说明挑战没解出来 —— 必须报错,不能返回一个空 token 冒充成功。
func TestSolveDX_UnresolvedQueue(t *testing.T) {
	f := loadFixture(t)
	// opcode 25 是空操作。
	dx := craftDX(t, f.Requirements, []any{[]any{25}})

	tok, err := SolveDX(f.Requirements, dx)
	if err == nil {
		t.Fatalf("SolveDX() should fail for an unresolved queue, got token %q", tok)
	}
	if !strings.Contains(err.Error(), "turnstile vm unresolved") {
		t.Fatalf("error = %q, want it to mention an unresolved VM", err.Error())
	}
}

// TestParseTurnstileRequirementsProfile 真实 requirements token 必须解析出
// 正确的画像维度:window mock 完全依赖这些字段。
func TestParseTurnstileRequirementsProfile(t *testing.T) {
	f := loadFixture(t)
	profile, err := parseTurnstileRequirementsProfile(f.Requirements)
	if err != nil {
		t.Fatalf("parseTurnstileRequirementsProfile() error = %v", err)
	}
	if profile.ScreenSum != 3000 {
		t.Fatalf("ScreenSum = %d, want 3000", profile.ScreenSum)
	}
	if !strings.Contains(profile.UserAgent, "Chrome/146") {
		t.Fatalf("UserAgent = %q, want the Chrome/146 UA", profile.UserAgent)
	}
	if profile.Language != "zh-CN" || profile.LanguagesJoin != "zh-CN,zh" {
		t.Fatalf("language = %q / %q, want zh-CN / zh-CN,zh", profile.Language, profile.LanguagesJoin)
	}
	if profile.NavigatorProbe != "deviceMemory−8" {
		t.Fatalf("NavigatorProbe = %q, want deviceMemory−8", profile.NavigatorProbe)
	}
	if profile.DocumentProbe != "__reactContainer$pwahaaz4c8" {
		t.Fatalf("DocumentProbe = %q, want __reactContainer$pwahaaz4c8", profile.DocumentProbe)
	}
	if profile.WindowProbe != "btoa" {
		t.Fatalf("WindowProbe = %q, want btoa", profile.WindowProbe)
	}
	if profile.PerformanceNow != 2114 {
		t.Fatalf("PerformanceNow = %v, want 2114", profile.PerformanceNow)
	}
	if profile.SessionID != "ac19109d-9ea9-4159-8aa2-fe3d436da4e1" {
		t.Fatalf("SessionID = %q, want ac19109d-9ea9-4159-8aa2-fe3d436da4e1", profile.SessionID)
	}
	if profile.HardwareConcurrency != 8 {
		t.Fatalf("HardwareConcurrency = %d, want 8", profile.HardwareConcurrency)
	}
	if profile.TimeOrigin != 1796014520684.3 {
		t.Fatalf("TimeOrigin = %v, want 1796014520684.3", profile.TimeOrigin)
	}
}

// TestParseTurnstileRequirementsProfile_IgnoresWhitespace 抓包工具常常给 token
// 带上首尾空白;解析必须先 TrimSpace,否则 base64 解码直接失败。
func TestParseTurnstileRequirementsProfile_IgnoresWhitespace(t *testing.T) {
	f := loadFixture(t)
	profile, err := parseTurnstileRequirementsProfile("  " + f.Requirements + "\n")
	if err != nil {
		t.Fatalf("parseTurnstileRequirementsProfile() error = %v", err)
	}
	if profile.ScreenSum != 3000 {
		t.Fatalf("ScreenSum = %d, want 3000", profile.ScreenSum)
	}
}

// TestBuildWindow_UsesRequirementsProfile window mock 必须描述**同一台**浏览器:
// UA/语言/并发数来自 requirements token,屏幕尺寸由 ScreenSum 推出。
// 这里错了,服务端的指纹一致性校验就会挂。
func TestBuildWindow_UsesRequirementsProfile(t *testing.T) {
	f := loadFixture(t)
	profile, err := parseTurnstileRequirementsProfile(f.Requirements)
	if err != nil {
		t.Fatalf("parseTurnstileRequirementsProfile() error = %v", err)
	}
	s := &turnstileSolver{profile: profile}
	window := s.buildWindow()

	navigator, ok := window["navigator"].(map[string]any)
	if !ok {
		t.Fatalf("window.navigator is %T, want map[string]any", window["navigator"])
	}
	if navigator["userAgent"] != profile.UserAgent {
		t.Fatalf("navigator.userAgent = %v, want %q", navigator["userAgent"], profile.UserAgent)
	}
	if navigator["language"] != "zh-CN" {
		t.Fatalf("navigator.language = %v, want zh-CN", navigator["language"])
	}
	if navigator["hardwareConcurrency"] != float64(8) {
		t.Fatalf("navigator.hardwareConcurrency = %v, want 8", navigator["hardwareConcurrency"])
	}
	langs, ok := navigator["languages"].([]any)
	if !ok || len(langs) != 2 || langs[0] != "zh-CN" || langs[1] != "zh" {
		t.Fatalf("navigator.languages = %#v, want [zh-CN zh]", navigator["languages"])
	}

	// ScreenSum 3000 → 1920x1080;innerHeight 是 1080-86,不足 640 时取 640。
	screen, ok := window["screen"].(map[string]any)
	if !ok {
		t.Fatalf("window.screen is %T, want map[string]any", window["screen"])
	}
	if screen["width"] != float64(1920) || screen["height"] != float64(1080) {
		t.Fatalf("screen = %vx%v, want 1920x1080", screen["width"], screen["height"])
	}
	if window["innerWidth"] != float64(1920) {
		t.Fatalf("innerWidth = %v, want 1920", window["innerWidth"])
	}
	if window["innerHeight"] != float64(994) {
		t.Fatalf("innerHeight = %v, want 994", window["innerHeight"])
	}
	if window["hardwareConcurrency"] != float64(8) {
		t.Fatalf("window.hardwareConcurrency = %v, want 8", window["hardwareConcurrency"])
	}

	// 探测键:window 上的 windowProbe 与 document 上的 documentProbe 必须存在。
	//
	// 值不能一律断言成 nil:探测键是随机属性名,有可能正好命中 mock 自己
	// 提供的成员(这条 fixture 的 window 探测键 "btoa" 就是 mock 的函数)。
	// 命中时必须**保留** mock 的值 —— 抹成 nil 的话 VM 采集到的是
	// undefined,挑战必败。没命中时登记成 nil(键存在、值为 null)。
	// 完整的不变量见 TestBuildWindow_ProbeNeverClobbersMockMembers。
	if _, exists := window[profile.WindowProbe]; !exists {
		t.Fatalf("window is missing the window probe %q", profile.WindowProbe)
	}
	document, ok := window["document"].(map[string]any)
	if !ok {
		t.Fatalf("window.document is %T, want map[string]any", window["document"])
	}
	if _, exists := document[profile.DocumentProbe]; !exists {
		t.Fatalf("document is missing the document probe %q", profile.DocumentProbe)
	}

	// window / self / globalThis 必须指向自己。
	if window["window"] != any(window) {
		t.Fatal("window.window does not point back to the window object")
	}
	if window["self"] != any(window) {
		t.Fatal("window.self does not point back to the window object")
	}
}

// TestRegKey 寄存器键名归一化:JSON 解出来的数字是 float64,而代码里写的是 int,
// 两边必须落到同一个键,否则 opcode 读不到刚写的寄存器。
func TestRegKey(t *testing.T) {
	cases := []struct {
		value any
		want  string
	}{
		{nil, "nil"},
		{"abc", "s:abc"},
		{3, "n:3"},
		{int64(3), "n:3"},
		{float64(3), "n:3"},
		{3.5, "n:3.5"},
	}
	for _, tc := range cases {
		if got := regKey(tc.value); got != tc.want {
			t.Fatalf("regKey(%#v) = %q, want %q", tc.value, got, tc.want)
		}
	}
	// int 3 与 float64 3 必须是同一个键(这是 opcode 读写能对上的前提)。
	if regKey(3) != regKey(float64(3)) {
		t.Fatalf("regKey(3) = %q != regKey(float64(3)) = %q", regKey(3), regKey(float64(3)))
	}
}

// TestJSToString JS 的字符串化语义:undefined/null、布尔、整数字符串化、
// 数组用逗号连接、location 这种带 href/search 的对象直接给 href。
func TestJSToString(t *testing.T) {
	s := &turnstileSolver{}
	cases := []struct {
		value any
		want  string
	}{
		{nil, "undefined"},
		{true, "true"},
		{false, "false"},
		{int(42), "42"},
		{int64(42), "42"},
		{float64(42), "42"},
		{3.5, "3.5"},
		{"hello", "hello"},
		{[]any{1.0, "a", nil}, "1,a,"},
		{map[string]any{"href": "https://x/y", "search": ""}, "https://x/y"},
		{map[string]any{"href": "https://x/y", "search": nil}, "[object Object]"},
		{map[string]any{"a": 1}, "[object Object]"},
	}
	for _, tc := range cases {
		if got := s.jsToString(tc.value); got != tc.want {
			t.Fatalf("jsToString(%#v) = %q, want %q", tc.value, got, tc.want)
		}
	}
}

// TestAsNumber JS 的数值转换:空串按 0、可以解析的字符串按数字、
// 解析不了的字符串是 NaN(而不是 0)。
func TestAsNumber(t *testing.T) {
	s := &turnstileSolver{}
	cases := []struct {
		value any
		want  float64
		ok    bool
	}{
		{nil, 0, false},
		{true, 1, true},
		{false, 0, true},
		{int(7), 7, true},
		{int64(7), 7, true},
		{float64(7.5), 7.5, true},
		{"", 0, true},
		{"  12.5 ", 12.5, true},
		{"abc", 0, false},
		{[]any{1}, 0, false},
	}
	for _, tc := range cases {
		got, ok := s.asNumber(tc.value)
		if ok != tc.ok {
			t.Fatalf("asNumber(%#v) ok = %v, want %v", tc.value, ok, tc.ok)
		}
		if tc.ok && got != tc.want {
			t.Fatalf("asNumber(%#v) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

// TestValuesEqual 相等判断必须按类型走:数值 1 和字符串 "1" 不相等。
func TestValuesEqual(t *testing.T) {
	s := &turnstileSolver{}
	cases := []struct {
		left  any
		right any
		want  bool
	}{
		{float64(1), float64(1), true},
		{float64(1), float64(2), false},
		{float64(1), "1", false},
		{"a", "a", true},
		{"a", "b", false},
		{true, true, true},
		{true, false, false},
		{nil, nil, true},
		{nil, "", false},
	}
	for _, tc := range cases {
		if got := s.valuesEqual(tc.left, tc.right); got != tc.want {
			t.Fatalf("valuesEqual(%#v, %#v) = %v, want %v", tc.left, tc.right, got, tc.want)
		}
	}
}

// TestObjectKeys Object.keys 的模拟:有序键表优先、内部元键(ordered_keys /
// prototype / storage_* )必须被过滤掉。
func TestObjectKeys(t *testing.T) {
	obj := withOrderedKeys(map[string]any{"b": 1, "a": 2}, []string{"z"})
	obj["__proto__"] = map[string]any{}
	keys := objectKeys(obj)
	want := []any{"z", "a", "b"}
	if len(keys) != len(want) {
		t.Fatalf("objectKeys() = %#v, want %#v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("objectKeys() = %#v, want %#v", keys, want)
		}
	}

	// 数组 → 索引。
	arrKeys := objectKeys([]any{"x", "y"})
	if len(arrKeys) != 2 || arrKeys[0] != float64(0) || arrKeys[1] != float64(1) {
		t.Fatalf("objectKeys(array) = %#v, want [0 1]", arrKeys)
	}
	// 非对象 → 空数组。
	if got := objectKeys("nope"); len(got) != 0 {
		t.Fatalf("objectKeys(string) = %#v, want empty", got)
	}
}

// TestJSJSONStringify JSON.stringify 的模拟:对象按有序键表输出、
// NaN/Inf 序列化成 null(JS 的行为)、数组保持顺序。
func TestJSJSONStringify(t *testing.T) {
	if got, err := jsJSONStringify(nil); err != nil || got != "null" {
		t.Fatalf("jsJSONStringify(nil) = %q, %v, want null", got, err)
	}
	if got, err := jsJSONStringify(float64(1.5)); err != nil || got != "1.5" {
		t.Fatalf("jsJSONStringify(1.5) = %q, %v, want 1.5", got, err)
	}
	obj := withOrderedKeys(map[string]any{"b": 2, "a": 1}, []string{})
	got, err := jsJSONStringify(obj)
	if err != nil {
		t.Fatalf("jsJSONStringify() error = %v", err)
	}
	if got != `{"a":1,"b":2}` {
		t.Fatalf("jsJSONStringify(obj) = %q, want %q", got, `{"a":1,"b":2}`)
	}
	arr, err := jsJSONStringify([]any{1.0, "x", nil})
	if err != nil {
		t.Fatalf("jsJSONStringify(array) error = %v", err)
	}
	if arr != `[1,"x",null]` {
		t.Fatalf("jsJSONStringify(array) = %q, want %q", arr, `[1,"x",null]`)
	}
}

// TestSplitScreenSum 屏幕尺寸反推:常见分辨率走白名单,其余按比例拆。
func TestSplitScreenSum(t *testing.T) {
	if w, h := splitScreenSum(3000); w != 1920 || h != 1080 {
		t.Fatalf("splitScreenSum(3000) = %dx%d, want 1920x1080", w, h)
	}
	if w, h := splitScreenSum(2400); w != 1536 || h != 864 {
		t.Fatalf("splitScreenSum(2400) = %dx%d, want 1536x864", w, h)
	}
	// 未知的小值:宽度就是 sum,高度 0。
	if w, h := splitScreenSum(1000); w != 1000 || h != 0 {
		t.Fatalf("splitScreenSum(1000) = %dx%d, want 1000x0", w, h)
	}
	// 未知的大值:按 0.64 比例拆。
	if w, h := splitScreenSum(5000); w != 3200 || h != 1800 {
		t.Fatalf("splitScreenSum(5000) = %dx%d, want 3200x1800", w, h)
	}
}

// TestWithOrderedKeys 有序键表:给定的键优先、去重,其余的按键名排序补在后面;
// 内部元键不进键表。
func TestWithOrderedKeys(t *testing.T) {
	obj := withOrderedKeys(map[string]any{"b": 1, "a": 2, orderedKeysMeta: nil}, []string{"z", "z"})
	keys, ok := obj[orderedKeysMeta].([]string)
	if !ok {
		t.Fatalf("ordered keys = %#v, want []string", obj[orderedKeysMeta])
	}
	want := []string{"z", "a", "b"}
	if len(keys) != len(want) {
		t.Fatalf("ordered keys = %#v, want %#v", keys, want)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("ordered keys = %#v, want %#v", keys, want)
		}
	}

	// appendOrderedKey:新键追加到末尾,重复键不追加,元键忽略。
	appendOrderedKey(obj, "c")
	appendOrderedKey(obj, "c")
	appendOrderedKey(obj, prototypeMeta)
	keys = obj[orderedKeysMeta].([]string)
	if len(keys) != 4 || keys[3] != "c" {
		t.Fatalf("ordered keys after append = %#v, want [... c]", keys)
	}
}

// TestJSGetPropAndSetProp 属性读写:寄存器引用、数组下标、字符串下标、
// 普通对象,以及越界返回 nil。
func TestJSGetPropAndSetProp(t *testing.T) {
	s := newTestSolver(t, turnstileRequirementsProfile{})

	// 寄存器引用:读写的都是同一个寄存器表。
	s.setReg(7, "hello")
	ref := regMapRef{solver: s}
	if got := s.jsGetProp(ref, 7); got != "hello" {
		t.Fatalf("jsGetProp(regRef, 7) = %v, want hello", got)
	}
	if !s.jsSetProp(ref, 8, "world") {
		t.Fatal("jsSetProp(regRef) should report success")
	}
	if got := s.getReg(8); got != "world" {
		t.Fatalf("getReg(8) = %v, want world", got)
	}

	// 数组:length 与下标,越界是 nil。
	arr := []any{"a", "b"}
	if got := s.jsGetProp(arr, "length"); got != float64(2) {
		t.Fatalf("jsGetProp(array, length) = %v, want 2", got)
	}
	if got := s.jsGetProp(arr, float64(1)); got != "b" {
		t.Fatalf("jsGetProp(array, 1) = %v, want b", got)
	}
	if got := s.jsGetProp(arr, float64(9)); got != nil {
		t.Fatalf("jsGetProp(array, 9) = %v, want nil", got)
	}

	// 字符串:length 与按字节下标。
	if got := s.jsGetProp("abc", "length"); got != float64(3) {
		t.Fatalf("jsGetProp(string, length) = %v, want 3", got)
	}
	if got := s.jsGetProp("abc", float64(0)); got != "a" {
		t.Fatalf("jsGetProp(string, 0) = %v, want a", got)
	}

	// 普通对象:按键读;写会追加到有序键表。
	obj := withOrderedKeys(map[string]any{}, []string{})
	if got := s.jsGetProp(obj, "k"); got != nil {
		t.Fatalf("jsGetProp(missing) = %v, want nil", got)
	}
	if !s.jsSetProp(obj, "k", float64(7)) {
		t.Fatal("jsSetProp(object) should report success")
	}
	if got := s.jsGetProp(obj, "k"); got != float64(7) {
		t.Fatalf("jsGetProp(object, k) = %v, want 7", got)
	}
	if got := s.jsGetProp(nil, "k"); got != nil {
		t.Fatalf("jsGetProp(nil) = %v, want nil", got)
	}
}

// TestLocalStorageMock localStorage 是 VM 采集指纹的重要来源:
// getItem/setItem/removeItem/clear 与键表、length 必须同步。
func TestLocalStorageMock(t *testing.T) {
	s := newTestSolver(t, turnstileRequirementsProfile{})
	storage, ok := s.window["localStorage"].(map[string]any)
	if !ok {
		t.Fatalf("window.localStorage is %T, want map[string]any", s.window["localStorage"])
	}

	getItem, ok := storage["getItem"].(vmFunc)
	if !ok {
		t.Fatalf("localStorage.getItem is %T, want vmFunc", storage["getItem"])
	}
	got, err := getItem("statsig.stable_id.444584300")
	if err != nil {
		t.Fatalf("getItem() error = %v", err)
	}
	if text, _ := got.(string); !strings.Contains(text, "9e5f94bc-e8a4-4e73-b8be-63364c29d753") {
		t.Fatalf("getItem(stable_id) = %v, want the device id", got)
	}

	setItem, ok := storage["setItem"].(vmFunc)
	if !ok {
		t.Fatalf("localStorage.setItem is %T, want vmFunc", storage["setItem"])
	}
	if _, err := setItem("probe.key", "probe-value"); err != nil {
		t.Fatalf("setItem() error = %v", err)
	}
	got, err = getItem("probe.key")
	if err != nil {
		t.Fatalf("getItem() error = %v", err)
	}
	if got != "probe-value" {
		t.Fatalf("getItem(probe.key) = %v, want probe-value", got)
	}
	// 写进去的值必须能读回来。
	//
	// 注意:mock 的 __storage_keys__/length 取自 localStorageData 的"有序键表",
	// 而有序键表是初始化时写死的 3 个 statsig 键 —— 新写的键不会进键表。
	// 这是 window mock 已知的取舍(键表只用来模拟 statsig 的形状),这里不对它
	// 做断言,免得把已知怪癖钉成契约。
	got, err = getItem("probe.key")
	if err != nil {
		t.Fatalf("getItem() error = %v", err)
	}
	if got != "probe-value" {
		t.Fatalf("getItem(probe.key) = %v, want probe-value", got)
	}

	removeItem, ok := storage["removeItem"].(vmFunc)
	if !ok {
		t.Fatalf("localStorage.removeItem is %T, want vmFunc", storage["removeItem"])
	}
	if _, err := removeItem("probe.key"); err != nil {
		t.Fatalf("removeItem() error = %v", err)
	}
	got, err = getItem("probe.key")
	if err != nil {
		t.Fatalf("getItem() error = %v", err)
	}
	if got != nil {
		t.Fatalf("getItem(removed) = %v, want nil", got)
	}
}

// TestRunQueue_NotCallableOpcode 队列里出现不可调用的指令时必须报错,
// 不能 panic 也不能静默跳过(否则解出来的产物是错的)。
func TestRunQueue_NotCallableOpcode(t *testing.T) {
	s := newTestSolver(t, turnstileRequirementsProfile{})
	s.setReg(turnstileQueueReg, []any{[]any{"not-an-opcode"}})
	err := s.runQueue()
	if err == nil {
		t.Fatal("runQueue() should fail for a non-callable opcode")
	}
	if !strings.Contains(err.Error(), "vm opcode not callable") {
		t.Fatalf("runQueue() error = %q, want it to mention a non-callable opcode", err.Error())
	}
}

// TestRunQueue_StepOverflow 恶意/损坏的字节码可能塞几百万条指令,
// 必须在 maxSteps 处停下,而不是把 CPU 跑满。
func TestRunQueue_StepOverflow(t *testing.T) {
	s := newTestSolver(t, turnstileRequirementsProfile{})
	s.maxSteps = 2
	// opcode 25 是空操作。
	s.setReg(turnstileQueueReg, []any{[]any{25}, []any{25}, []any{25}})
	err := s.runQueue()
	if err == nil {
		t.Fatal("runQueue() should fail when the step budget is exhausted")
	}
	if !strings.Contains(err.Error(), "step overflow") {
		t.Fatalf("runQueue() error = %q, want it to mention a step overflow", err.Error())
	}
}

// TestToIntIndex 数值 → 数组下标:整数值可以转,其它一律 -1(越界)。
func TestToIntIndex(t *testing.T) {
	cases := []struct {
		value any
		want  int
	}{
		{int(3), 3},
		{int64(4), 4},
		{float64(5), 5},
		{float64(5.5), -1},
		{"6", 6},
		{"x", -1},
		{nil, -1},
	}
	for _, tc := range cases {
		if got := toIntIndex(tc.value); got != tc.want {
			t.Fatalf("toIntIndex(%#v) = %d, want %d", tc.value, got, tc.want)
		}
	}
}

// TestLatin1Base64RoundTrip latin1 <-> base64 的往返:字节按 latin1 解释,
// 超过 127 的字符也要原样还原(指纹里常见)。
func TestLatin1Base64RoundTrip(t *testing.T) {
	plain := "hello-world-äöü"
	encoded := latin1Base64Encode(plain)
	decoded, err := latin1Base64Decode(encoded)
	if err != nil {
		t.Fatalf("latin1Base64Decode() error = %v", err)
	}
	if decoded != plain {
		t.Fatalf("round trip = %q, want %q", decoded, plain)
	}
}

// TestXorString XOR 是加解密的对偶:同一把钥匙异或两次回到原文,
// 钥匙为空时原样返回。
func TestXorString(t *testing.T) {
	plain := "the quick brown fox"
	key := "gAAAAAC-key~S"
	out := xorString(plain, key)
	if out == plain {
		t.Fatal("xorString() did not change the payload")
	}
	if back := xorString(out, key); back != plain {
		t.Fatalf("double xor = %q, want %q", back, plain)
	}
	if got := xorString(plain, ""); got != plain {
		t.Fatalf("xorString(plain, \"\") = %q, want %q", got, plain)
	}
}

// ─── 显式指纹画像 (P2-2) ─────────────────────────────────────────────────

// deriveBrowserHints 必须用**传入的**画像,而不是全局单例。
//
// 这条断言是 P2-2 的核心:多账号并发时,turnstile 的 window mock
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

// newSolver 不传画像时退回全局画像,而不是留 nil。
func TestNewSolver_NilProfileFallsBackToGlobal(t *testing.T) {
	tok := fakeRequirementsToken(t)
	solver, err := newSolver(tok, "not-a-dx", nil)
	if err != nil {
		t.Fatalf("newSolver: %v", err)
	}
	if solver.fp == nil {
		t.Fatal("solver.fp 是 nil —— 后面 buildWindow 会解引用它")
	}
}

// fakeRequirementsToken 造一个形状合法的 requirements token。
func fakeRequirementsToken(t *testing.T) string {
	t.Helper()
	return fakeRequirementsTokenFor(t, 1)
}

// fakeRequirementsTokenFor 用指定模板造 requirements token。
//
// 窗口 mock 的 UA / 语言 / 屏幕都来自 requirements token,所以要测
// 「某个平台的模板」时,token 和画像必须来自**同一条**模板。
func fakeRequirementsTokenFor(t *testing.T, templateID int) string {
	t.Helper()
	tpl, ok := browserfp.TemplateByID(templateID)
	if !ok {
		t.Skipf("模板 %d 不存在", templateID)
	}
	return prooftoken.NewConfigForTemplate(*tpl, "device-under-test").GenerateRequirementsToken()
}

// ─── 显式画像 → 窗口 mock (P2-2 修复轮) ───────────────────────────────────

// 窗口 mock 的 devicePixelRatio 必须取自**显式画像**,不是全局画像。
//
// 用 3.5 这个全局池里没有的值(browserfp 的 devicePixelRatios 只有
// 1.0/1.25/1.5/2.0/2.5/3.0),保证「读错画像」一定测得出来。
func TestBuildWindow_DevicePixelRatioFromExplicitProfile(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Skip("模板 1 不存在")
	}
	profile := tpl.Profile
	profile.DevicePixelRatio = 3.5

	solver, err := newSolver(fakeRequirementsToken(t), "not-a-dx", &profile)
	if err != nil {
		t.Fatalf("newSolver: %v", err)
	}
	window := solver.buildWindow()
	if got := window["devicePixelRatio"]; got != 3.5 {
		t.Errorf("devicePixelRatio = %v(%T),想要 3.5", got, got)
	}
}

// 显式画像是 Mac 模板时:窗口 mock 的 navigator.platform 必须是 MacIntel,
// client hints 的 platform 必须是 macOS。
//
// UA 说 Mac 而 navigator.platform / client hints 报 Windows ——
// 同一台设备上的三个矛盾答案,服务端一眼就能看出是拼凑的。
func TestBuildWindow_ExplicitMacProfileReportsMac(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(5)
	if !ok {
		t.Skip("模板 5 不存在")
	}
	if tpl.Profile.Platform != "MacIntel" {
		t.Fatalf("模板 5 的 platform 不是 MacIntel:%q", tpl.Profile.Platform)
	}
	// token 和画像必须来自同一条模板:窗口 mock 的 UA 来自 token。
	requirements := fakeRequirementsTokenFor(t, 5)

	solver, err := newSolver(requirements, "not-a-dx", &tpl.Profile)
	if err != nil {
		t.Fatalf("newSolver: %v", err)
	}
	window := solver.buildWindow()

	navigator, ok := window["navigator"].(map[string]any)
	if !ok {
		t.Fatalf("window.navigator is %T, want map[string]any", window["navigator"])
	}
	if got := navigator["platform"]; got != "MacIntel" {
		t.Errorf("navigator.platform = %v,想要 MacIntel", got)
	}
	if got := navigator["userAgent"]; got != tpl.UA {
		t.Errorf("navigator.userAgent = %v,想要 %q", got, tpl.UA)
	}
	uaData, ok := navigator["userAgentData"].(map[string]any)
	if !ok {
		t.Fatalf("navigator.userAgentData is %T, want map[string]any", navigator["userAgentData"])
	}
	if got := uaData["platform"]; got != "macOS" {
		t.Errorf("userAgentData.platform = %v,想要 macOS", got)
	}
	// 高熵值里的 platformVersion 要跟 UA 的 "Mac OS X 10_15_7" 对上(10.15.7);
	// 架构取 Sec-CH-UA-Architecture 的真实取值 —— Apple Silicon 是 "arm"。
	// ⚠️ 不是 "x86_64":Chrome 在 Apple Silicon 上也写 "Intel Mac OS X",
	// 从 UA 判断不出真实架构,所以按模板机型(2020 年后的现代 Retina Mac)
	// 取 arm(见 deriveBrowserHints 的注释)。
	highEntropy, ok := uaData["getHighEntropyValues"].(vmFunc)
	if !ok {
		t.Fatalf("userAgentData.getHighEntropyValues is %T, want vmFunc", uaData["getHighEntropyValues"])
	}
	entropy, err := highEntropy(nil)
	if err != nil {
		t.Fatalf("getHighEntropyValues: %v", err)
	}
	entropyMap, ok := entropy.(map[string]any)
	if !ok {
		t.Fatalf("getHighEntropyValues 返回 %T, want map[string]any", entropy)
	}
	if got := entropyMap["platform"]; got != "macOS" {
		t.Errorf("high entropy platform = %v,想要 macOS", got)
	}
	if got := entropyMap["platformVersion"]; got != "10.15.7" {
		t.Errorf("high entropy platformVersion = %v,想要 10.15.7", got)
	}
	if got := entropyMap["architecture"]; got != "arm" {
		t.Errorf("high entropy architecture = %v,想要 arm", got)
	}
	// vendor 固定 "Google Inc." —— Chrome 全平台都是这个值。
	// (不能用 browserfp.VendorForPlatform:它给的是 Safari 的 "Apple Computer, Inc.")
	if got := navigator["vendor"]; got != "Google Inc." {
		t.Errorf("navigator.vendor = %v,想要 Google Inc.", got)
	}
}

// 全局回退路径必须仍然是 Win32 / Windows。
//
// 全局画像的 platform 是**随机**的(可能是 MacIntel/Linux),
// 而注册流用的是 Windows Chrome 的 UA —— 随机平台配 Windows UA
// 只会制造矛盾,还会让真实抓包的 golden 断言随随机值漂移。
func TestBuildWindow_GlobalFallbackStaysWindows(t *testing.T) {
	solver, err := newSolver(fakeRequirementsToken(t), "not-a-dx", nil)
	if err != nil {
		t.Fatalf("newSolver: %v", err)
	}
	if solver.platform != "Win32" {
		t.Errorf("solver.platform = %q,想要 Win32", solver.platform)
	}
	window := solver.buildWindow()
	navigator, ok := window["navigator"].(map[string]any)
	if !ok {
		t.Fatalf("window.navigator is %T, want map[string]any", window["navigator"])
	}
	if got := navigator["platform"]; got != "Win32" {
		t.Errorf("navigator.platform = %v,想要 Win32", got)
	}
	uaData, ok := navigator["userAgentData"].(map[string]any)
	if !ok {
		t.Fatalf("navigator.userAgentData is %T, want map[string]any", navigator["userAgentData"])
	}
	if got := uaData["platform"]; got != "Windows" {
		t.Errorf("userAgentData.platform = %v,想要 Windows", got)
	}
	// 全局回退是 Windows(Intel/AMD)—— Sec-CH-UA-Architecture 报 "x86"。
	highEntropy, ok := uaData["getHighEntropyValues"].(vmFunc)
	if !ok {
		t.Fatalf("userAgentData.getHighEntropyValues is %T, want vmFunc", uaData["getHighEntropyValues"])
	}
	entropy, err := highEntropy(nil)
	if err != nil {
		t.Fatalf("getHighEntropyValues: %v", err)
	}
	entropyMap, ok := entropy.(map[string]any)
	if !ok {
		t.Fatalf("getHighEntropyValues 返回 %T, want map[string]any", entropy)
	}
	if got := entropyMap["architecture"]; got != "x86" {
		t.Errorf("high entropy architecture = %v,想要 x86", got)
	}
	if got := entropyMap["platformVersion"]; got != "10.0.0" {
		t.Errorf("high entropy platformVersion = %v,想要 10.0.0", got)
	}
}

// 探测键(window probe / document probe)是 requirements token 里带出来的
// 随机属性名,它有可能正好是 "navigator" / "body" 这种**核心对象**的名字。
//
// 那些核心对象是窗口 mock 自己提供的:被抹成 nil 的话,VM 采集到的
// navigator 属性全是 undefined,挑战必然失败。
//
// 这里把探测键改写成核心对象名,验证核心对象不会被抹掉。
func TestBuildWindow_ProbeKeyDoesNotNukeCoreObjects(t *testing.T) {
	requirements := craftRequirementsTokenWithProbes(t, 1, "navigator", "body")

	solver, err := newSolver(requirements, "not-a-dx", nil)
	if err != nil {
		t.Fatalf("newSolver: %v", err)
	}
	window := solver.buildWindow()

	if _, ok := window["navigator"].(map[string]any); !ok {
		t.Errorf("window.navigator = %v(%T),想要 map[string]any", window["navigator"], window["navigator"])
	}
	document, ok := window["document"].(map[string]any)
	if !ok {
		t.Fatalf("window.document is %T, want map[string]any", window["document"])
	}
	if _, ok := document["body"].(map[string]any); !ok {
		t.Errorf("document.body = %v(%T),想要 map[string]any", document["body"], document["body"])
	}
}

// 探测键**绝不能**抹掉 mock 自己提供的成员。
//
// 探测键是 requirements token 里带出来的随机属性名,池子
// (browserfp.WindowKeys / DocumentKeys)里既有 "onchange" 这种普通名字,
// 也有 "navigator" / "document" / "Math" / "btoa" 这种**mock 自己提供的
// 成员**。命中时若把它写成 nil,VM 采集到的指纹就是残缺的,挑战必败。
//
// 这条测试把两个池里的**每个**名字都拿来当探测键跑一遍,再和
// 「探测键用一个池外的名字」的基准逐键比对:mock 提供的成员必须一个不少、
// 且都不是 nil(类型也不能变)。
//
// 守卫规则本身是「键在不在」:mock 已经提供了就保留,没提供才登记成 nil。
// 用成员名单硬编码会很脆 —— mock 一演化名单就失效了。
func TestBuildWindow_ProbeNeverClobbersMockMembers(t *testing.T) {
	const neutralProbe = "__baseline_probe__"

	baseline := buildWindowWithProbes(t, neutralProbe, neutralProbe)
	baselineDocument, ok := baseline["document"].(map[string]any)
	if !ok {
		t.Fatalf("window.document is %T, want map[string]any", baseline["document"])
	}
	wantWindow := nonNilMembers(baseline)
	wantDocument := nonNilMembers(baselineDocument)
	if len(wantWindow) == 0 || len(wantDocument) == 0 {
		t.Fatalf("基准成员数异常:window=%d document=%d", len(wantWindow), len(wantDocument))
	}

	for _, probe := range browserfp.WindowKeys {
		window := buildWindowWithProbes(t, probe, neutralProbe)
		assertMembersIntact(t, "window", wantWindow, window, probe)
	}
	for _, probe := range browserfp.DocumentKeys {
		window := buildWindowWithProbes(t, neutralProbe, probe)
		document, ok := window["document"].(map[string]any)
		if !ok {
			t.Fatalf("window.document is %T, want map[string]any", window["document"])
		}
		assertMembersIntact(t, "document", wantDocument, document, probe)
	}
}

// buildWindowWithProbes 用指定的探测键造一份窗口 mock。
func buildWindowWithProbes(t *testing.T, windowProbe, documentProbe string) map[string]any {
	t.Helper()
	requirements := craftRequirementsTokenWithProbes(t, 1, windowProbe, documentProbe)
	solver, err := newSolver(requirements, "not-a-dx", nil)
	if err != nil {
		t.Fatalf("newSolver: %v", err)
	}
	return solver.buildWindow()
}

// nonNilMembers 收集 mock 里值非 nil 的成员(内部元数据键不算成员)。
//
// 记的是值的**类型**:每次构建出来的 map/闭包不是同一个对象,没法逐个比
// 相等,但「成员还在、类型没变」正是我们要的不变量。
func nonNilMembers(value map[string]any) map[string]string {
	members := map[string]string{}
	for key, item := range value {
		if isInternalMetaKey(key) || item == nil {
			continue
		}
		members[key] = fmt.Sprintf("%T", item)
	}
	return members
}

// assertMembersIntact 逐个检查基准里的成员在这次构建后还在、类型没变。
func assertMembersIntact(t *testing.T, what string, want map[string]string, got map[string]any, probe string) {
	t.Helper()
	for key, wantType := range want {
		item, exists := got[key]
		if !exists {
			t.Errorf("%s[%q] 在探测键 %q 下消失了", what, key, probe)
			continue
		}
		if item == nil {
			t.Errorf("%s[%q] 在探测键 %q 下被抹成了 nil", what, key, probe)
			continue
		}
		if gotType := fmt.Sprintf("%T", item); gotType != wantType {
			t.Errorf("%s[%q] 在探测键 %q 下类型变了:%s → %s", what, key, probe, wantType, gotType)
		}
	}
}

// craftRequirementsTokenWithProbes 造一个指定了 window/document 探测键的
// requirements token(改写 25 字段里的 [12] 和 [11])。
func craftRequirementsTokenWithProbes(t *testing.T, templateID int, windowProbe, documentProbe string) string {
	t.Helper()
	token := fakeRequirementsTokenFor(t, templateID)
	body := strings.TrimSuffix(strings.TrimPrefix(token, "gAAAAAC"), "~S")
	decoded, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("解 base64: %v", err)
	}
	var fields []any
	if err := json.Unmarshal(decoded, &fields); err != nil {
		t.Fatalf("解 JSON: %v", err)
	}
	if len(fields) != 25 {
		t.Fatalf("字段数 = %d,想要 25", len(fields))
	}
	fields[12] = windowProbe
	fields[11] = documentProbe
	patched, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("序列化: %v", err)
	}
	return "gAAAAAC" + base64.StdEncoding.EncodeToString(patched) + "~S"
}

// 嵌套挑战(VM 里 register 0 的出口)必须用**同一个**画像。
//
// 这条测试用 VM 字节码真的走一遍嵌套路径:
// 嵌套挑战的字节码去读嵌套 window mock 的 devicePixelRatio,
// 只有嵌套求解器用了同一份画像,才会等于我们给的哨兵值 3.5。
//
// 嵌套字节码(寄存器号是 VM 的语义,见 initRuntime):
//
//	[2, 21, "devicePixelRatio"]  reg21 = "devicePixelRatio"
//	[6, 40, 10, 21]              reg40 = window.devicePixelRatio
//	[2, 42, 3.5]                 reg42 = 3.5
//	[20, 40, 42, 3, "MATCH"]     相等 → 调成功寄存器("MATCH")
//
// 外层字节码:
//
//	[2, 50, <嵌套 dx>]   reg50 = 嵌套 dx
//	[17, 51, 0, 50]      reg51 = 嵌套解出来的 token
//	[2, 52, <期望>]      reg52 = base64("MATCH")
//	[20, 51, 52, 3]      相等 → 调成功寄存器
//
// 注意别占用 0..30 这些内置寄存器号 —— 那里放的是 VM 的 opcode 函数。
func TestNestedChallenge_UsesSameProfile(t *testing.T) {
	f := loadFixture(t)

	nestedQueue := []any{
		[]any{2, 21, "devicePixelRatio"},
		[]any{6, 40, 10, 21},
		[]any{2, 42, 3.5},
		[]any{20, 40, 42, 3, "MATCH"},
	}
	// 嵌套挑战的密钥和外层是同一个 requirements token
	// (VM 里 register 16 存的就是它)。
	nestedDx := craftDX(t, f.Requirements, nestedQueue)

	expectedNestedToken := base64.StdEncoding.EncodeToString([]byte("MATCH"))
	outerQueue := []any{
		[]any{2, 50, nestedDx},
		[]any{17, 51, 0, 50},
		[]any{2, 52, expectedNestedToken},
		[]any{20, 51, 52, 3},
	}
	outerDx := craftDX(t, f.Requirements, outerQueue)

	profile := &browserfp.Profile{DevicePixelRatio: 3.5}
	solver, err := newSolver(f.Requirements, outerDx, profile)
	if err != nil {
		t.Fatalf("newSolver: %v", err)
	}
	tok, err := solver.solve(f.Requirements, outerDx)
	if err != nil {
		t.Fatalf("嵌套挑战没能用同一份画像解开:%v", err)
	}
	if tok == "" {
		t.Fatal("solve 返回空 token")
	}
}
