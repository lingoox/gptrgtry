package sentinel

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gptrgtry/internal/browserfp"
	"gptrgtry/internal/httpclient/bogdanfinn"
	"gptrgtry/internal/so"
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

// TestClient_PrepareAgainstFakeServer 用假 sentinel 服务器验证请求形状与
// 挑战求解链路(不含 so —— so 求解尚不可用,见计划 Task 12)。
func TestClient_PrepareAgainstFakeServer(t *testing.T) {
	browserfp.Init()

	// 服务端 handler 在另一个 goroutine 上跑,写入的三个变量必须加锁,
	// 否则与测试 goroutine 的读取构成数据竞争(内存模型意义上的)。
	var mu sync.Mutex
	var gotPath, gotContentType, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		gotBody = string(raw)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{
  "persona": "chatgpt-noauth",
  "token": "sentinel-token-value",
  "expire_after": 540,
  "turnstile": {"required": false},
  "proofofwork": {"required": false},
  "so": {"required": false}
}`)
	}))
	defer srv.Close()

	client := NewClient(bogdanfinn.NewStdClient(), Config{
		DeviceID:    "device-1",
		UserAgent:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/146.0.0.0 Safari/537.36",
		Language:    "zh-CN",
		Languages:   "zh-CN,zh",
		Timezone:    "Asia/Shanghai",
		SentinelSV:  SDKVersion,
		NullBuildID: true,
	})
	client.ReqURL = srv.URL + "/backend-api/sentinel/req"

	tokens, err := client.Prepare(context.Background(), "authorize_continue", time.Now())
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}

	mu.Lock()
	path, contentType, body := gotPath, gotContentType, gotBody
	mu.Unlock()

	if path != "/backend-api/sentinel/req" {
		t.Fatalf("path = %q", path)
	}
	if contentType != "text/plain;charset=UTF-8" {
		t.Fatalf("content-type = %q, want text/plain;charset=UTF-8", contentType)
	}
	if !strings.Contains(body, `"flow":"authorize_continue"`) {
		t.Fatalf("body missing flow: %q", body)
	}
	if !strings.Contains(body, `"p":"gAAAAAC`) {
		t.Fatalf("body missing requirements token: %q", body)
	}
	if tokens.Sentinel != "sentinel-token-value" {
		t.Fatalf("sentinel token = %q", tokens.Sentinel)
	}
	if tokens.Flow != "authorize_continue" || tokens.DeviceID != "device-1" {
		t.Fatalf("tokens meta wrong: %#v", tokens)
	}
}

// decodeFingerprint 从 requirements token (gAAAAAC<base64>~S) 里解出 25 字段指纹。
func decodeFingerprint(t *testing.T, requirements string) []any {
	t.Helper()
	if !strings.HasPrefix(requirements, "gAAAAAC") || !strings.HasSuffix(requirements, "~S") {
		t.Fatalf("requirements token has wrong shape: %.30q", requirements)
	}
	body := strings.TrimSuffix(strings.TrimPrefix(requirements, "gAAAAAC"), "~S")
	raw, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("decode fingerprint: %v", err)
	}
	var fp []any
	if err := json.Unmarshal(raw, &fp); err != nil {
		t.Fatalf("parse fingerprint: %v", err)
	}
	if len(fp) != 25 {
		t.Fatalf("fingerprint length = %d, want 25", len(fp))
	}
	return fp
}

// TestClient_Prepare_FingerprintFields auth 域专用的四个指纹维度必须真的进到
// prooftoken.Config 里:[6] 为 null、[14] 是 SDK 会话 id 且在同一个 client 上
// 保持稳定、[15] 是 auth_page、[13] 是页面加载至今的真实秒数。
func TestClient_Prepare_FingerprintFields(t *testing.T) {
	browserfp.Init()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"persona":"chatgpt-noauth","token":"sentinel-token-value","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
	}))
	defer srv.Close()

	client := NewClient(bogdanfinn.NewStdClient(), Config{
		DeviceID:   "device-1",
		UserAgent:  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/146.0.0.0 Safari/537.36",
		SentinelSV: SDKVersion,
	})
	client.ReqURL = srv.URL + "/backend-api/sentinel/req"

	pageOpen := time.Now().Add(-3 * time.Second)
	first, err := client.Prepare(context.Background(), "email_otp_validate", pageOpen)
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	fp := decodeFingerprint(t, first.Requirements)

	if fp[6] != nil {
		t.Fatalf("fingerprint [6] = %v, want null (auth domain has no data-build)", fp[6])
	}
	if fp[14] != client.SessionID {
		t.Fatalf("fingerprint [14] = %v, want session id %q", fp[14], client.SessionID)
	}
	if fp[15] != "auth_page" {
		t.Fatalf("fingerprint [15] = %v, want auth_page", fp[15])
	}
	opened, ok := fp[13].(float64)
	if !ok || opened < 2500 {
		t.Fatalf("fingerprint [13] = %v, want page opened seconds >= 2500", fp[13])
	}

	// 同一个 client 上的第二次调用必须复用同一个 SessionID。
	second, err := client.Prepare(context.Background(), "email_otp_validate", pageOpen)
	if err != nil {
		t.Fatalf("Prepare() second call error = %v", err)
	}
	fp2 := decodeFingerprint(t, second.Requirements)
	if fp2[14] != fp[14] {
		t.Fatalf("session id changed between calls: %v -> %v", fp[14], fp2[14])
	}
}

// TestClient_Prepare_EmptyFlowIsRejected flow 为空时必须报错,否则
// prooftoken 会把它换成 chatgpt.com 的 "chatgpt" flow,在 auth 域是错的。
func TestClient_Prepare_EmptyFlowIsRejected(t *testing.T) {
	client := NewClient(bogdanfinn.NewStdClient(), Config{DeviceID: "device-1"})
	if _, err := client.Prepare(context.Background(), "", time.Now()); err == nil {
		t.Fatal("Prepare() with empty flow should fail")
	}
}

// TestClient_Prepare_SOFailureDoesNotFailPrepare so 段解不出来时 Prepare 必须
// 继续成功(只是不带 so 头),抓包里 password_verify 就是不带 so 头的。
func TestClient_Prepare_SOFailureDoesNotFailPrepare(t *testing.T) {
	browserfp.Init()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"persona":"chatgpt-noauth","token":"sentinel-token-value","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":true,"collector_dx":"!!not-base64!!","snapshot_dx":"!!not-base64!!"}}`)
	}))
	defer srv.Close()

	client := NewClient(bogdanfinn.NewStdClient(), Config{
		DeviceID:   "device-1",
		UserAgent:  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/146.0.0.0 Safari/537.36",
		SentinelSV: SDKVersion,
	})
	client.ReqURL = srv.URL + "/backend-api/sentinel/req"

	tokens, err := client.Prepare(context.Background(), "password_verify", time.Now())
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	if tokens.SO != "" {
		t.Fatalf("expected empty so token, got %q", tokens.SO)
	}
	if h := tokens.SOTokenHeader(); h != "" {
		t.Fatalf("expected empty so header, got %q", h)
	}
}

// TestNewClient_ProfileIsStable 全局 browser 画像不能在两次 NewClient 之间被重建:
// browserfp.Init() 会重新随机生成画像,一旦重建,指纹(屏幕/语言/并发数,来自调用方
// 先前读到的画像)与 turnstile/so 的 window mock(来自新画像)就会描述两个不同的
// 浏览器,同一请求里的两处自相矛盾。
func TestNewClient_ProfileIsStable(t *testing.T) {
	browserfp.Init()
	before := browserfp.Get()

	NewClient(bogdanfinn.NewStdClient(), Config{DeviceID: "device-1"})
	if after := browserfp.Get(); after != before {
		t.Fatalf("browser profile was regenerated by NewClient: %p -> %p", before, after)
	}

	NewClient(bogdanfinn.NewStdClient(), Config{DeviceID: "device-2"})
	if after := browserfp.Get(); after != before {
		t.Fatalf("browser profile was regenerated by second NewClient: %p -> %p", before, after)
	}
}

// profileChanged 判断两个全局画像的关键维度是否不同。
func profileChanged(a, b *browserfp.Profile) bool {
	return a.ScreenWidth != b.ScreenWidth || a.ScreenHeight != b.ScreenHeight ||
		a.HardwareConcurrency != b.HardwareConcurrency || a.Language != b.Language
}

// TestClient_Prepare_UsesLiveBrowserProfile 指纹维度必须在 Prepare 时从**活的**
// 全局画像取:client 构造之后如果有人重新 Init 了 browserfp,指纹必须跟着新画像走,
// 否则指纹与 turnstile/so 的 window mock 会描述两个不同的浏览器。
func TestClient_Prepare_UsesLiveBrowserProfile(t *testing.T) {
	browserfp.Init()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"persona":"chatgpt-noauth","token":"sentinel-token-value","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
	}))
	defer srv.Close()

	client := NewClient(bogdanfinn.NewStdClient(), Config{
		DeviceID:  "device-1",
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/146.0.0.0 Safari/537.36",
	})
	client.ReqURL = srv.URL + "/backend-api/sentinel/req"

	// client 构造之后重建全局画像,指纹必须跟着**新**画像走。
	// 注意 browserfp 用 time.Now().UnixNano() 播种,同一时钟刻度里的两次 Init
	// 会得到同一份画像,所以每次重建之间要等一个刻度。
	before := browserfp.Get()
	after := before
	for i := 0; i < 20; i++ {
		time.Sleep(5 * time.Millisecond)
		browserfp.Init()
		after = browserfp.Get()
		if profileChanged(before, after) {
			break
		}
	}
	if !profileChanged(before, after) {
		t.Fatal("browser profile did not change after 20 regenerations")
	}

	tokens, err := client.Prepare(context.Background(), "authorize_continue", time.Now())
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	fp := decodeFingerprint(t, tokens.Requirements)

	if want := float64(after.ScreenWidth + after.ScreenHeight); fp[0] != want {
		t.Fatalf("fingerprint [0] = %v, want live profile screen sum %v", fp[0], want)
	}
	if want := float64(after.HardwareConcurrency); fp[16] != want {
		t.Fatalf("fingerprint [16] = %v, want live profile %v", fp[16], want)
	}
	wantLang := strings.Split(browserfp.LanguageJoin(after.Language), ",")[0]
	if fp[7] != wantLang {
		t.Fatalf("fingerprint [7] = %v, want live profile language %q", fp[7], wantLang)
	}
}

// TestClient_Prepare_ExplicitFingerprintOverridesWin 调用方显式给的指纹维度必须
// 压过全局画像(画像只是"未设置"时的兜底)。
func TestClient_Prepare_ExplicitFingerprintOverridesWin(t *testing.T) {
	browserfp.Init()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"persona":"chatgpt-noauth","token":"sentinel-token-value","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
	}))
	defer srv.Close()

	client := NewClient(bogdanfinn.NewStdClient(), Config{
		DeviceID:            "device-1",
		UserAgent:           "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/146.0.0.0 Safari/537.36",
		ScreenWidth:         1234,
		ScreenHeight:        567,
		HardwareConcurrency: 3,
		Language:            "zh-CN",
		Languages:           "zh-CN,zh",
	})
	client.ReqURL = srv.URL + "/backend-api/sentinel/req"

	tokens, err := client.Prepare(context.Background(), "authorize_continue", time.Now())
	if err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	fp := decodeFingerprint(t, tokens.Requirements)

	if want := float64(1234 + 567); fp[0] != want {
		t.Fatalf("fingerprint [0] = %v, want explicit screen sum %v", fp[0], want)
	}
	if want := float64(3); fp[16] != want {
		t.Fatalf("fingerprint [16] = %v, want explicit %v", fp[16], want)
	}
	if fp[7] != "zh-CN" {
		t.Fatalf("fingerprint [7] = %v, want explicit zh-CN", fp[7])
	}
}

// TestSolveSO_CollectorFinishesInsideBudget 用真实抓包字节码跑 collector,测量它
// 到底要多久:必须远快于 SOBudget(默认 5s),否则每次 Prepare 都会白等满预算。
//
// snapshot 侧目前还解不出结果(Task 12 的活:snapshot 队列没有结果寄存器约定、
// window mock 没有 Date、setInterval mock 不会触发回调),所以这里只测 collector
// 的完成时间,不对 snapshot 的结果做断言。
func TestSolveSO_CollectorFinishesInsideBudget(t *testing.T) {
	browserfp.Init()
	f := loadFixture(t)
	if f.CollectorDX == "" {
		t.Skip("fixture has no collector_dx")
	}

	client := NewClient(bogdanfinn.NewStdClient(), Config{DeviceID: "device-1"})
	session := so.NewSession(f.Requirements, f.CollectorDX)

	start := time.Now()
	done := session.Start()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("so collector did not finish within 30s")
	}
	elapsed := time.Since(start)
	t.Logf("so collector finished in %v (budget %v)", elapsed, client.Cfg.SOBudget)

	if elapsed >= client.Cfg.SOBudget {
		t.Fatalf("so collector took %v, must stay well inside the %v budget", elapsed, client.Cfg.SOBudget)
	}
}

// craftCollectorDX 把一段指令队列按 sentinel 的编码方式(XOR requirements + base64)
// 变成 collector_dx。opcode 25 是空操作,用来把 collector 的执行时间拉长。
func craftCollectorDX(t *testing.T, reqToken string, instructions int) string {
	t.Helper()
	queue := make([]any, 0, instructions)
	for i := 0; i < instructions; i++ {
		queue = append(queue, []any{25})
	}
	plain, err := json.Marshal(queue)
	if err != nil {
		t.Fatalf("marshal queue: %v", err)
	}
	key := []byte(reqToken)
	out := make([]byte, len(plain))
	for i, b := range plain {
		out[i] = b ^ key[i%len(key)]
	}
	return base64.StdEncoding.EncodeToString(out)
}

// TestClient_Prepare_CancelledDuringSO ctx 在 so 段被取消时,Prepare 必须返回错误:
// so 段的"解不出来就放过"逻辑不能把 ctx 取消也一起吞掉。
func TestClient_Prepare_CancelledDuringSO(t *testing.T) {
	browserfp.Init()
	f := loadFixture(t)
	// 200000 条空指令 ≈ 150ms 的 collector 执行时间,保证取消发生在 so 段中间。
	collectorDX := craftCollectorDX(t, f.Requirements, 200000)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	served := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"persona":"chatgpt-noauth","token":"sentinel-token-value","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":true,"collector_dx":"`+collectorDX+`","snapshot_dx":"!!not-base64!!"}}`)
		close(served)
	}))
	defer srv.Close()

	client := NewClient(bogdanfinn.NewStdClient(), Config{
		DeviceID:  "device-1",
		SOBudget:  30 * time.Second,
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/146.0.0.0 Safari/537.36",
	})
	client.ReqURL = srv.URL + "/backend-api/sentinel/req"

	// 服务端响应之后不久取消 ctx:此时 Prepare 正在跑 so 段。
	go func() {
		<-served
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	_, err := client.Prepare(ctx, "password_verify", time.Now())
	if err == nil {
		t.Fatal("Prepare() with cancelled context should fail")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Prepare() error = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed < 20*time.Millisecond {
		t.Fatalf("Prepare() returned after %v, expected it to be cancelled during the so segment", elapsed)
	}
}

// TestClient_ReqHeaders_SecCHUA sec-ch-ua 必须带上,且主版本与 UA 一致
// (抓包 §2.3):UA 里取不到 Chrome 版本时干脆不发这个头。
func TestClient_ReqHeaders_SecCHUA(t *testing.T) {
	cases := []struct {
		name       string
		userAgent  string
		want       string
		wantHeader bool
	}{
		{
			name:       "chrome 146",
			userAgent:  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/146.0.0.0 Safari/537.36",
			want:       `"Chromium";v="146", "Not-A.Brand";v="24", "Google Chrome";v="146"`,
			wantHeader: true,
		},
		{
			name:       "chrome 148",
			userAgent:  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.0.0 Safari/537.36",
			want:       `"Chromium";v="148", "Not-A.Brand";v="24", "Google Chrome";v="148"`,
			wantHeader: true,
		},
		{
			name:       "no chrome version",
			userAgent:  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Safari/537.36",
			wantHeader: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := NewClient(bogdanfinn.NewStdClient(), Config{DeviceID: "device-1", UserAgent: tc.userAgent})
			h := c.reqHeaders()
			got, ok := h["sec-ch-ua"]
			if !tc.wantHeader {
				if ok {
					t.Fatalf("sec-ch-ua = %q, want the header to be absent", got)
				}
				return
			}
			if !ok {
				t.Fatal("sec-ch-ua header is missing")
			}
			if got != tc.want {
				t.Fatalf("sec-ch-ua = %q, want %q", got, tc.want)
			}
		})
	}
}
