package auth

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// TestAddPassword password/add 的形状:
//   - POST /api/accounts/password/add
//   - body {"password":"…"}
//   - sentinel flow = **password_reset**(不是 password_verify,也不是 username_password_create)
func TestAddPassword(t *testing.T) {
	var gotBody map[string]string
	var gotSentinelHeader string
	srv := mfaTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/accounts/password/add" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotSentinelHeader = r.Header.Get("openai-sentinel-token")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"continue_url":"https://auth.openai.com/password-added?auth_page=PA","method":"GET","page":{"type":"external_url"}}`)
	})
	defer srv.Close()

	c := newTestClient(t, srv)
	c.AuthPage = "PAGE1"

	step, err := c.AddPassword("new-password-123")
	if err != nil {
		t.Fatalf("AddPassword() error = %v", err)
	}
	if gotBody["password"] != "new-password-123" {
		t.Fatalf("password = %q", gotBody["password"])
	}
	if !strings.Contains(gotSentinelHeader, `"flow":"password_reset"`) {
		t.Fatalf("sentinel header = %q, want flow password_reset", gotSentinelHeader)
	}
	if !strings.Contains(step.ContinueURL, "auth_page=PA") {
		t.Fatalf("continue_url = %q", step.ContinueURL)
	}
}
