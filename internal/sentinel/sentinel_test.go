package sentinel

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

type captureFixture struct {
	Requirements string `json:"requirements"`
	CollectorDX  string `json:"collector_dx"`
	SnapshotDX   string `json:"snapshot_dx"`
	TurnstileDX  string `json:"turnstile_dx"`
	Pow          struct {
		Required   bool   `json:"required"`
		Seed       string `json:"seed"`
		Difficulty string `json:"difficulty"`
	} `json:"pow"`
	SentinelToken string `json:"sentinel_token"`
	DeviceID      string `json:"device_id"`
}

func loadFixture(t *testing.T) captureFixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/sentinel_20260810913b.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var f captureFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	return f
}

// TestParseChallenge_RealCapture 用真实抓包响应验证解析。
func TestParseChallenge_RealCapture(t *testing.T) {
	body := `{
  "persona": "chatgpt-noauth",
  "token": "gAAAAABrDQG7T3nwlSVPiLEStV7Cq1QNea7-BKRrh2Zzq2Dds30cyHEwY9YcKzuKA2y",
  "expire_after": 540,
  "expire_at": 1796015099,
  "turnstile": {"required": true, "dx": "PBp5bWFybWNMYVd1GW1TElgfQlRFYn5XHWFUYVpwUhBGYSJ9R3VOYUpXBmBhXVVtWHcVeHYKQWNwUVttcnBBB3tFVAQHWRluQm18A3VFdQdeXAoaelRtZ3MSQGBwfxlucFwceEtlFXk0WxAXcGR6VB9QSFJpSFl"},
  "proofofwork": {"required": true, "seed": "0.17884544569842986", "difficulty": "067044"},
  "so": {"required": true, "collector_dx": "PBp5bWF5cXlLe1tt", "snapshot_dx": "PBp5bWFydnlMfFttfBxfaTACQ0xfc2NCBmhJfkttR383bVkVXHBWfltDEXdhQU10RWJqCwk+"}
}`
	ch, err := ParseChallenge([]byte(body))
	if err != nil {
		t.Fatalf("ParseChallenge() error = %v", err)
	}
	if ch.Token == "" || ch.Persona != "chatgpt-noauth" {
		t.Fatalf("token/persona wrong: %#v", ch)
	}
	if ch.ExpireAfter != 540 || ch.ExpireAt != 1796015099 {
		t.Fatalf("expire wrong: %#v", ch)
	}
	if !ch.Turnstile.Required || !strings.HasPrefix(ch.Turnstile.DX, "PBp5") {
		t.Fatalf("turnstile wrong: %#v", ch.Turnstile)
	}
	if !ch.ProofOfWork.Required || ch.ProofOfWork.Seed != "0.17884544569842986" || ch.ProofOfWork.Difficulty != "067044" {
		t.Fatalf("proofofwork wrong: %#v", ch.ProofOfWork)
	}
	if !ch.SO.Required || ch.SO.CollectorDX == "" || ch.SO.SnapshotDX == "" {
		t.Fatalf("so wrong: %#v", ch.SO)
	}
}

// TestParseChallenge_NoChallenges 解析一个不含任何挑战的响应(required 全 false)。
func TestParseChallenge_NoChallenges(t *testing.T) {
	ch, err := ParseChallenge([]byte(`{"persona":"x","token":"t","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`))
	if err != nil {
		t.Fatalf("ParseChallenge() error = %v", err)
	}
	if ch.Turnstile.Required || ch.ProofOfWork.Required || ch.SO.Required {
		t.Fatalf("expected no challenges: %#v", ch)
	}
}

// TestParseChallenge_RejectsGarbage 非法 JSON 必须报错。
func TestParseChallenge_RejectsGarbage(t *testing.T) {
	if _, err := ParseChallenge([]byte("not json")); err == nil {
		t.Fatal("ParseChallenge(garbage) should fail")
	}
}

// TestTokens_SentinelTokenHeader 头必须是裸 JSON,字段名 p/t/c/id/flow。
func TestTokens_SentinelTokenHeader(t *testing.T) {
	tok := Tokens{
		Proof:     "gAAAAABxxx",
		Turnstile: "tttt",
		Sentinel:  "cccc",
		DeviceID:  "device-1",
		Flow:      "authorize_continue",
	}
	h := tok.SentinelTokenHeader()
	var m map[string]string
	if err := json.Unmarshal([]byte(h), &m); err != nil {
		t.Fatalf("header is not raw JSON: %v (%q)", err, h)
	}
	if m["p"] != "gAAAAABxxx" || m["t"] != "tttt" || m["c"] != "cccc" ||
		m["id"] != "device-1" || m["flow"] != "authorize_continue" {
		t.Fatalf("header fields wrong: %#v", m)
	}
}

// TestTokens_SOTokenHeader so 头也必须是裸 JSON(不是 base64)。
func TestTokens_SOTokenHeader(t *testing.T) {
	tok := Tokens{SO: "sovalue", Sentinel: "cccc", DeviceID: "device-1", Flow: "email_otp_validate"}
	h := tok.SOTokenHeader()
	if strings.HasPrefix(h, "ey") {
		t.Fatalf("so header must be raw JSON, got base64-looking %q", h)
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(h), &m); err != nil {
		t.Fatalf("so header is not raw JSON: %v (%q)", err, h)
	}
	if m["so"] != "sovalue" || m["c"] != "cccc" || m["id"] != "device-1" || m["flow"] != "email_otp_validate" {
		t.Fatalf("so header fields wrong: %#v", m)
	}
}

// TestTokens_SOTokenHeader_EmptySO 没有 so 产物时整个 so 头都不发(返回空串);
// 有 so 产物时仍然是裸 JSON 的 so/c/id/flow 四个字段。
func TestTokens_SOTokenHeader_EmptySO(t *testing.T) {
	tok := Tokens{Sentinel: "cccc", DeviceID: "device-1", Flow: "email_otp_validate"}
	h := tok.SOTokenHeader()
	if h != "" {
		t.Fatalf("expected empty so header when no so token, got %q", h)
	}

	withSO := Tokens{SO: "sovalue", Sentinel: "cccc", DeviceID: "device-1", Flow: "email_otp_validate"}
	h2 := withSO.SOTokenHeader()
	if strings.HasPrefix(h2, "ey") {
		t.Fatalf("so header must be raw JSON, got base64-looking %q", h2)
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(h2), &m); err != nil {
		t.Fatalf("so header is not raw JSON: %v (%q)", err, h2)
	}
	if m["so"] != "sovalue" || m["c"] != "cccc" || m["id"] != "device-1" || m["flow"] != "email_otp_validate" {
		t.Fatalf("so header fields wrong: %#v", m)
	}
}

// TestTokens_FixtureFileReadable 确认抓包样本文件在位且字段齐全。
func TestTokens_FixtureFileReadable(t *testing.T) {
	f := loadFixture(t)
	if !strings.HasPrefix(f.Requirements, "gAAAAAC") {
		t.Fatalf("fixture requirements prefix wrong: %.20q", f.Requirements)
	}
	if f.DeviceID == "" || f.SentinelToken == "" {
		t.Fatalf("fixture missing device_id/sentinel_token")
	}
}
