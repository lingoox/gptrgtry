package prooftoken

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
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
