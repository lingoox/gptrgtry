package auth

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// mfaTestServer 造一个只服务 MFA 端点的假服务器。
//
// sentinel/req 也在这里应答:VerifyMFA 走 postJSON,会先跑一次 sentinel/req
// 拿 openai-sentinel-token 头。
func mfaTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/backend-api/sentinel/req") {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"token":"sentinel-token","turnstile":{"required":false},"proofofwork":{"required":false},"so":{"required":false}}`)
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestIssueMFAChallenge issue_challenge 必须:
//   - POST /api/accounts/mfa/issue_challenge
//   - 请求体是 {"id":..,"type":"totp","force_fresh_challenge":false}
//   - 带 openai-auth-page 头
//   - **不带** openai-sentinel-token 头,也不打 sentinel/req
//
// 最后两条是抓包结论(报告 §11.3):这个端点与其它账号端点不一样。
func TestIssueMFAChallenge(t *testing.T) {
	var gotBody map[string]any
	var gotAuthPage, gotSentinel string
	srv := mfaTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/accounts/mfa/issue_challenge" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		gotAuthPage = r.Header.Get("openai-auth-page")
		gotSentinel = r.Header.Get("openai-sentinel-token")
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"oai-client-auth-session":{"session_id":"s1"},"mfa_challenge_factors":[{"id":"factor-1","factor_type":"totp"}]}`)
	})

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE1"

	ch, err := c.IssueMFAChallenge("factor-1")
	if err != nil {
		t.Fatalf("IssueMFAChallenge() error = %v", err)
	}
	if gotBody["id"] != "factor-1" {
		t.Fatalf("request id = %v, want factor-1", gotBody["id"])
	}
	if gotBody["type"] != MFAFactorTypeTOTP {
		t.Fatalf("request type = %v, want totp", gotBody["type"])
	}
	if gotBody["force_fresh_challenge"] != false {
		t.Fatalf("force_fresh_challenge = %v, want false", gotBody["force_fresh_challenge"])
	}
	if gotAuthPage != "PAGE1" {
		t.Fatalf("openai-auth-page = %q, want PAGE1", gotAuthPage)
	}
	if gotSentinel != "" {
		t.Fatalf("issue_challenge must not carry a sentinel header, got %q", gotSentinel)
	}
	if len(ch.Factors) != 1 || ch.Factors[0].ID != "factor-1" {
		t.Fatalf("factors = %+v", ch.Factors)
	}
	if ch.Session["session_id"] != "s1" {
		t.Fatalf("session = %+v", ch.Session)
	}
}

// TestVerifyMFA mfa/verify 必须带 verify_mfa 这个 sentinel flow ——
// 不是 password_verify(抓包报告 §11.3)。
func TestVerifyMFA(t *testing.T) {
	var gotBody map[string]string
	var gotSentinelHeader string
	srv := mfaTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/accounts/mfa/verify" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotSentinelHeader = r.Header.Get("openai-sentinel-token")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"continue_url":"https://platform.openai.com/auth/callback?code=ac.1.CODE","method":"GET","page":{"type":"external_url"}}`)
	})

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE1"

	step, err := c.VerifyMFA("factor-1", "123456")
	if err != nil {
		t.Fatalf("VerifyMFA() error = %v", err)
	}
	if gotBody["id"] != "factor-1" || gotBody["type"] != "totp" || gotBody["code"] != "123456" {
		t.Fatalf("request body = %+v", gotBody)
	}
	if !strings.Contains(gotSentinelHeader, `"flow":"verify_mfa"`) {
		t.Fatalf("sentinel header = %q, want flow verify_mfa", gotSentinelHeader)
	}
	if !strings.Contains(step.ContinueURL, "ac.1.CODE") {
		t.Fatalf("continue_url = %q", step.ContinueURL)
	}
}

// TestMFAFactorID 因子 id 的来源有 payload 与 session 两处,都能取到。
func TestMFAFactorID(t *testing.T) {
	factor := []any{map[string]any{"id": "f-1", "factor_type": "totp"}}

	withPayload := &StepResponse{}
	withPayload.Page.Payload = map[string]any{"mfa_challenge_factors": factor}
	if got := MFAFactorID(withPayload); got != "f-1" {
		t.Fatalf("from payload = %q, want f-1", got)
	}

	withSession := &StepResponse{}
	withSession.Session = map[string]any{"mfa_factors": factor}
	if got := MFAFactorID(withSession); got != "f-1" {
		t.Fatalf("from session = %q, want f-1", got)
	}

	if got := MFAFactorID(&StepResponse{}); got != "" {
		t.Fatalf("no factors = %q, want empty", got)
	}
	if got := MFAFactorID(nil); got != "" {
		t.Fatalf("nil step = %q, want empty", got)
	}
}

// TestMFAFactorIDSkipsOtherTypes 因子列表里若有非 totp 类型,不能被误当成
// 可用的 totp 因子(服务端以后加别的因子类型时不能踩这个坑)。
func TestMFAFactorIDSkipsOtherTypes(t *testing.T) {
	step := &StepResponse{}
	step.Page.Payload = map[string]any{
		"mfa_challenge_factors": []any{
			map[string]any{"id": "sms-1", "factor_type": "sms"},
			map[string]any{"id": "f-2", "factor_type": "totp"},
		},
	}
	if got := MFAFactorID(step); got != "f-2" {
		t.Fatalf("factor id = %q, want f-2", got)
	}
}
