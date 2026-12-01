package prooftoken

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"gptrgtry/internal/browserfp"
)

// TestSolveProofOfWork_FallbackFormat 验证 fallback 格式对齐 SDK:
//
//	"gAAAAAB" + ErrorPrefix + base64(JSON.stringify("e")) + "~S"
//
// 期望 token 形如: gAAAAABwQ8Lk5FbGpA2NcR9dShT6gYjU7VxZ4DImUi~S
//   - gAAAAAB                            PrefixProof
//   - wQ8Lk5FbGpA2NcR9dShT6gYjU7VxZ4D    ErrorPrefix (32 chars)
//   - ImUi                               base64(JSON.stringify("e")) = base64("\"e\"")
//   - ~S                                 Suffix
func TestSolveProofOfWork_FallbackFormat(t *testing.T) {
	// 用空 seed/empty difficulty 走短路,不应进 fallback
	tok := (&Config{}).SolveProofOfWork("", "")
	if tok != PrefixProof+Suffix {
		t.Fatalf("empty inputs should short-circuit to %q, got %q", PrefixProof+Suffix, tok)
	}

	// 真正触发 500k 循环 + fallback — 用极难 difficulty 强制 fallback
	// (5e5 次循环在不命中条件下大约几秒;这里测 BuildFailToken 直接验证格式)
	tok = BuildFailToken("")
	if !strings.HasPrefix(tok, PrefixProof+ErrorPrefix) {
		t.Fatalf("BuildFailToken prefix wrong: %q", tok)
	}
	if !strings.HasSuffix(tok, Suffix) {
		t.Fatalf("BuildFailToken suffix wrong: %q", tok)
	}
	// 中间段应该是 DefaultErrorPayload
	mid := tok[len(PrefixProof+ErrorPrefix) : len(tok)-len(Suffix)]
	if mid != DefaultErrorPayload {
		t.Fatalf("BuildFailToken middle = %q, want %q (= base64(JSON.stringify(\"e\")))", mid, DefaultErrorPayload)
	}

	// 显式错误信息:应该 base64(JSON.stringify(message))
	tok = BuildFailToken("hash error")
	if !strings.HasPrefix(tok, PrefixProof+ErrorPrefix) {
		t.Fatalf("BuildFailToken(err) prefix wrong: %q", tok)
	}
	if !strings.HasSuffix(tok, Suffix) {
		t.Fatalf("BuildFailToken(err) suffix wrong: %q", tok)
	}
	mid = tok[len(PrefixProof+ErrorPrefix) : len(tok)-len(Suffix)]
	wantMid := EncodeString("hash error")
	if mid != wantMid {
		t.Fatalf("BuildFailToken(err) middle = %q, want %q", mid, wantMid)
	}
}

// TestEncodeString 验证 EncodeString 行为 = base64(JSON.stringify(s))。
// JSON.stringify("e") = `"e"` (含引号) → base64 = "ImUi"
// JSON.stringify("hello") = `"hello"` (含引号) → base64 = "ImhlbGxvIg=="
func TestEncodeString(t *testing.T) {
	if got := EncodeString("e"); got != "ImUi" {
		t.Fatalf("EncodeString(\"e\") = %q, want %q", got, "ImUi")
	}
	if got := EncodeString("hello"); got != "ImhlbGxvIg==" {
		t.Fatalf("EncodeString(\"hello\") = %q, want %q", got, "ImhlbGxvIg==")
	}
}

// TestConfig_SessionIDOverridesDeviceID auth 域下 [14] 是 SDK 会话 id,
// 不是 device_id;SessionID 为空时必须退回 DeviceID(保持 chatgpt.com 行为)。
func TestConfig_SessionIDOverridesDeviceID(t *testing.T) {
	c := &Config{DeviceID: "device-uuid", SessionID: "session-uuid"}
	cfg := c.buildConfig(mathRandNew(1), nil, nil)
	if cfg[14] != "session-uuid" {
		t.Fatalf("[14] = %#v, want session-uuid", cfg[14])
	}

	c2 := &Config{DeviceID: "device-uuid"}
	cfg2 := c2.buildConfig(mathRandNew(1), nil, nil)
	if cfg2[14] != "device-uuid" {
		t.Fatalf("[14] = %#v, want device-uuid (fallback)", cfg2[14])
	}
}

// TestConfig_SearchKeysAndPageOpenedSeconds 验证 [15] query keys 与 [13] 页面时长。
func TestConfig_SearchKeysAndPageOpenedSeconds(t *testing.T) {
	c := &Config{SearchKeys: "auth_page", PageOpenedSeconds: 33.5}
	cfg := c.buildConfig(mathRandNew(1), nil, nil)
	if cfg[15] != "auth_page" {
		t.Fatalf("[15] = %#v, want auth_page", cfg[15])
	}
	v, ok := cfg[13].(float64)
	if !ok || v != 33500.0 {
		t.Fatalf("[13] = %#v, want 33500", cfg[13])
	}
}

// TestSolveProofOfWork_EasyDifficultySucceeds 用一个"必然命中"的难度
// ("ffffffff" 是 8 位小写 hex 的上界,任何 FNV-1a 结果都 <= 它)跑通**完整的
// 挖矿循环**:这条用例覆盖的是之前完全没被执行过的循环体
// (buildConfig → EncodeConfig → FNV1aHash → 比较)。
//
// 断言三件事:
//  1. token 以 gAAAAAB 开头、以 ~S 结尾;
//  2. token **不是**失败形态(gAAAAAB + ErrorPrefix + DefaultErrorPayload + ~S);
//  3. 中间段是 base64(JSON) 的 25 元素指纹数组 —— 也就是真正解出来的解。
func TestSolveProofOfWork_EasyDifficultySucceeds(t *testing.T) {
	c := &Config{DeviceID: "device-uuid", UserAgent: "Mozilla/5.0 Chrome/148.0.0.0"}
	tok := c.SolveProofOfWork("seed-value", "ffffffff")

	if !strings.HasPrefix(tok, PrefixProof) {
		t.Fatalf("token %q does not start with %q", tok, PrefixProof)
	}
	if !strings.HasSuffix(tok, Suffix) {
		t.Fatalf("token %q does not end with %q", tok, Suffix)
	}
	failToken := PrefixProof + ErrorPrefix + DefaultErrorPayload + Suffix
	if tok == failToken {
		t.Fatalf("token is the failure form %q, want a real solution", failToken)
	}
	if strings.Contains(tok, ErrorPrefix) {
		t.Fatalf("token %q unexpectedly contains the error prefix %q", tok, ErrorPrefix)
	}

	// 中间段必须是 base64 编码的 25 元素 config。
	mid := tok[len(PrefixProof) : len(tok)-len(Suffix)]
	raw, err := base64.StdEncoding.DecodeString(mid)
	if err != nil {
		t.Fatalf("token body is not base64: %v (%q)", err, mid)
	}
	var cfg []any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("token body is not a JSON array: %v (%q)", err, raw)
	}
	if len(cfg) != fingerprintSize {
		t.Fatalf("config length = %d, want %d", len(cfg), fingerprintSize)
	}
}

// TestSolveProofOfWork_DifficultyLongerThanHashNoPanic 覆盖刚修的 panic:
// difficulty 是服务端给的**不可信输入**,而 FNV-1a 的十六进制输出是定长 8 位。
// difficulty 比 8 长时,`hashResult[:diffLen]` 会切片越界 panic。
// 现在必须返回失败 token 而不是 panic —— 服务端给个 9 位难度不该把进程打挂。
func TestSolveProofOfWork_DifficultyLongerThanHashNoPanic(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("SolveProofOfWork panicked on oversized difficulty: %v", r)
		}
	}()

	c := &Config{DeviceID: "device-uuid"}
	want := PrefixProof + ErrorPrefix + DefaultErrorPayload + Suffix
	got := c.SolveProofOfWork("seed-value", "fffffffff")
	if got != want {
		t.Fatalf("SolveProofOfWork(9-char difficulty) = %q, want %q", got, want)
	}
}

// TestSolveProofOfWork_EmptySeedOrDifficulty seed 或 difficulty 为空时直接短路,
// 返回"没有错误标记"的空解(gAAAAAB~S):服务端没给挑战时不应该伪造一个失败
// token(那会让服务端以为 PoW 跑完了但失败了)。
func TestSolveProofOfWork_EmptySeedOrDifficulty(t *testing.T) {
	c := &Config{DeviceID: "device-uuid"}
	want := PrefixProof + Suffix

	got := c.SolveProofOfWork("", "x")
	if got != want {
		t.Fatalf("SolveProofOfWork(\"\", \"x\") = %q, want %q", got, want)
	}
	got = c.SolveProofOfWork("seed", "")
	if got != want {
		t.Fatalf("SolveProofOfWork(\"seed\", \"\") = %q, want %q", got, want)
	}
}

// TestBuildFailToken_DefaultAndMessage 失败 token 的两段内容:
// 空消息 → SDK 默认 "e"(base64 = DefaultErrorPayload);
// 非空消息 → base64(JSON.stringify(message))(带引号)。
func TestBuildFailToken_DefaultAndMessage(t *testing.T) {
	tok := BuildFailToken("")
	if !strings.HasPrefix(tok, PrefixProof+ErrorPrefix) {
		t.Fatalf("BuildFailToken(\"\") = %q, want prefix %q", tok, PrefixProof+ErrorPrefix)
	}
	if !strings.HasSuffix(tok, Suffix) {
		t.Fatalf("BuildFailToken(\"\") = %q, want suffix %q", tok, Suffix)
	}
	mid := tok[len(PrefixProof+ErrorPrefix) : len(tok)-len(Suffix)]
	if mid != DefaultErrorPayload {
		t.Fatalf("BuildFailToken(\"\") body = %q, want %q", mid, DefaultErrorPayload)
	}
	if mid != EncodeString("e") {
		t.Fatalf("default body = %q, want EncodeString(\"e\") = %q", mid, EncodeString("e"))
	}

	tok = BuildFailToken("boom")
	mid = tok[len(PrefixProof+ErrorPrefix) : len(tok)-len(Suffix)]
	if want := "ImJvb20i"; mid != want {
		t.Fatalf("BuildFailToken(\"boom\") body = %q, want %q", mid, want)
	}
	if want := EncodeString("boom"); mid != want {
		t.Fatalf("BuildFailToken(\"boom\") body = %q, want EncodeString(\"boom\") = %q", mid, want)
	}
}

// ─── 指纹模板 (P2-2) ──────────────────────────────────────────────────────

// TestNewConfigForTemplate_UsesTemplateValues 按模板构造的配置必须**逐字段**
// 来自那条模板 —— 模板是账号的「设备身份」,混进全局随机值等于换设备。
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
//
// 注意:25 字段整体是 JSON 序列化后再 base64 的,所以 device id **不会**以
// 明文出现在 token 串里 —— 必须先解 base64 再看 [14]。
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
	body := strings.TrimSuffix(strings.TrimPrefix(tok, PrefixRequirements), Suffix)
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
	if got := fields[14]; got != any(device) {
		t.Errorf("[14] = %v(%T),想要 %q", got, got, device)
	}
}

// Mac 模板不能算出 Win32 指纹 —— buildConfig 之前把 Platform 写死成 "Win32"。
//
// 注意:25 字段里**没有** platform 这一项(fingerprint.Build25 目前直接丢弃
// Options.Platform),所以这条断言只能落在 Config 上;token 层面能查的只有
// UA —— 它必须是模板的 Mac UA,不能出现 "Win32"。
func TestNewConfigForTemplate_MacTemplateKeepsItsPlatform(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(5)
	if !ok {
		t.Skip("模板 5 不存在")
	}
	if tpl.Profile.Platform != "MacIntel" {
		t.Fatalf("模板 5 的 platform 不是 MacIntel:%q", tpl.Profile.Platform)
	}
	c := NewConfigForTemplate(*tpl, "device-under-test")
	if c.Platform != "MacIntel" {
		t.Errorf("Platform=%q,想要 MacIntel", c.Platform)
	}
	tok := c.GenerateRequirementsToken()
	// 解 base64 段,断言里面用的是模板的 UA 而不是 Win32 那套。
	body := strings.TrimSuffix(strings.TrimPrefix(tok, PrefixRequirements), Suffix)
	decoded, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("解 base64: %v", err)
	}
	if !strings.Contains(string(decoded), "Macintosh") {
		t.Errorf("指纹里没有模板的 Mac UA:%s", decoded)
	}
	if strings.Contains(string(decoded), "Win32") {
		t.Errorf("指纹里出现了 Win32:%s", decoded)
	}
}

// 同一账号多次运行,画像必须一模一样 —— 模板 + 固定 device id 决定一切。
func TestNewConfigForTemplate_SameTemplateSameIdentity(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Skip("模板 1 不存在")
	}
	const device = "device-under-test"
	a := NewConfigForTemplate(*tpl, device)
	b := NewConfigForTemplate(*tpl, device)

	if a.DeviceID != b.DeviceID || a.UserAgent != b.UserAgent ||
		a.Timezone != b.Timezone || a.Platform != b.Platform ||
		a.JSHeapSizeLimit != b.JSHeapSizeLimit ||
		a.ScreenWidth != b.ScreenWidth || a.ScreenHeight != b.ScreenHeight {
		t.Fatalf("同一模板两次构造的画像不一致:\n%+v\n%+v", a, b)
	}
}

// NewConfig 在全局画像还没初始化时不能 panic —— 之前它直接解引用 nil。
func TestNewConfig_NoGlobalProfileDoesNotPanic(t *testing.T) {
	c := NewConfig("")
	if c.DeviceID == "" {
		t.Error("DeviceID 不该为空")
	}
	if c.Platform != defaultPlatform {
		t.Errorf("Platform=%q,想要 %q", c.Platform, defaultPlatform)
	}
	if c.JSHeapSizeLimit != defaultJSHeapSizeLimit {
		t.Errorf("JSHeapSizeLimit=%d,想要 %d", c.JSHeapSizeLimit, defaultJSHeapSizeLimit)
	}
	if c.Timezone != "America/Los_Angeles" {
		t.Errorf("Timezone=%q,想要 America/Los_Angeles(注册流程的既有行为)", c.Timezone)
	}
}

// 零值 Config 走 buildConfig 时,platform / heap 必须兜底成注册流程的固定值,
// 而不是 0(0 会写出和浏览器对不上的指纹)。
//
// buildConfig 是纯函数:它**不能**改调用方持有的 Config。
func TestBuildConfig_ZeroValueFallsBackToDefaults(t *testing.T) {
	c := &Config{DeviceID: "device-under-test"}
	rng := mathRandNew(1)
	attempt := 0
	elapsed := int64(0)
	cfg := c.buildConfig(rng, &attempt, &elapsed)

	if got := cfg[2]; got != any(defaultJSHeapSizeLimit) {
		t.Errorf("[2] jsHeapSizeLimit = %v(%T),想要 %d", got, got, defaultJSHeapSizeLimit)
	}
	if got := c.effectivePlatform(); got != defaultPlatform {
		t.Errorf("effectivePlatform() = %q,想要 %q", got, defaultPlatform)
	}
	if got := c.effectiveJSHeapSizeLimit(); got != defaultJSHeapSizeLimit {
		t.Errorf("effectiveJSHeapSizeLimit() = %d,想要 %d", got, defaultJSHeapSizeLimit)
	}
	// buildConfig 不能顺手改调用方的 Config。
	if c.Platform != "" {
		t.Errorf("buildConfig 改了调用方的 Platform:%q", c.Platform)
	}
	if c.JSHeapSizeLimit != 0 {
		t.Errorf("buildConfig 改了调用方的 JSHeapSizeLimit:%d", c.JSHeapSizeLimit)
	}
}

// 空 device id 会让 25 字段 [14] 是空的(服务端会把设备判成空设备)。
// NewConfigForTemplate 必须兜底成非空值。
func TestNewConfigForTemplate_EmptyDeviceIDFallsBackToNonEmpty(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Skip("模板 1 不存在")
	}
	c := NewConfigForTemplate(*tpl, "   ")
	if strings.TrimSpace(c.DeviceID) == "" {
		t.Fatal("device id 为空 —— 25 字段 [14] 会是空的")
	}
	tok := c.GenerateRequirementsToken()
	body := strings.TrimSuffix(strings.TrimPrefix(tok, PrefixRequirements), Suffix)
	decoded, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("解 base64: %v", err)
	}
	var fields []any
	if err := json.Unmarshal(decoded, &fields); err != nil {
		t.Fatalf("解 JSON: %v", err)
	}
	if got := fields[14]; got == nil || strings.TrimSpace(fmt.Sprint(got)) == "" {
		t.Errorf("[14] = %v,想要非空", got)
	}
}

// 卡片「结果」的直接断言:同一账号(同模板 + 同 device id)两次产出的 token,
// **身份字段**必须完全一样。
//
// 不比的字段:时间(Math.random / performance.now / Date.toString)和
// 随机探测键(script URL / navigator 探测 / document 键 / window 键)——
// 它们本来就每次都变,不是「设备身份」。
func TestNewConfigForTemplate_TokenIdentityStableAcrossRuns(t *testing.T) {
	tpl, ok := browserfp.TemplateByID(1)
	if !ok {
		t.Skip("模板 1 不存在")
	}
	const device = "device-under-test"

	decode := func(t *testing.T) []any {
		t.Helper()
		tok := NewConfigForTemplate(*tpl, device).GenerateRequirementsToken()
		body := strings.TrimSuffix(strings.TrimPrefix(tok, PrefixRequirements), Suffix)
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
		return fields
	}

	first := decode(t)
	second := decode(t)

	// 身份字段:屏幕和、堆上限、UA、buildID、语言、语言表、device id、并发数。
	identity := []int{0, 2, 4, 6, 7, 8, 14, 16}
	for _, idx := range identity {
		if fmt.Sprint(first[idx]) != fmt.Sprint(second[idx]) {
			t.Errorf("[%d] 两次不一样:%v vs %v", idx, first[idx], second[idx])
		}
	}
}
