package auth

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestRefresh_RotatesRefreshToken refresh 必须带对请求体,
// 并且把响应里的新 refresh_token 与 earliest_refresh_at 都交出去。
func TestRefresh_RotatesRefreshToken(t *testing.T) {
	var gotBody map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/accounts/oauth/token" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got := r.Header.Get("Origin"); got != "https://auth.openai.com" {
			t.Errorf("origin = %q", got)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"access_token":"AT2","refresh_token":"RT2","id_token":"IT2","expires_in":3600,"scope":"openid","earliest_refresh_at":1800000000}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	out, err := c.Refresh("RT1")
	if err != nil {
		t.Fatalf("Refresh() error = %v", err)
	}
	if gotBody["grant_type"] != "refresh_token" {
		t.Fatalf("grant_type = %q", gotBody["grant_type"])
	}
	if gotBody["refresh_token"] != "RT1" {
		t.Fatalf("refresh_token = %q", gotBody["refresh_token"])
	}
	if gotBody["client_id"] != ClientID {
		t.Fatalf("client_id = %q", gotBody["client_id"])
	}
	if out.AccessToken != "AT2" || out.RefreshToken != "RT2" || out.IDToken != "IT2" {
		t.Fatalf("tokens = %+v", out.TokenResponse)
	}
	if out.EarliestRefreshAt != 1800000000 {
		t.Fatalf("earliest_refresh_at = %d", out.EarliestRefreshAt)
	}
}

// TestRefresh_InvalidatedRefreshToken 服务端把 refresh token 吊销时回
// 400 invalid_grant;这个原因必须原样出现在错误里 —— 它与账号被停用
// (403 account_deactivated)是**两回事**,排查时要能一眼分开。
func TestRefresh_InvalidatedRefreshToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"error":"invalid_grant","error_reason":"refresh_token_invalidated","error_description":"The refresh token has been invalidated. A fresh sign-in is required."}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.Refresh("RT1")
	if err == nil {
		t.Fatal("Refresh() error = nil, want an error")
	}
	if got := err.Error(); !strings.Contains(got, "refresh_token_invalidated") {
		t.Fatalf("error = %v, want it to mention refresh_token_invalidated", err)
	}
}

// TestRefresh_DeactivatedAccount 账号被停用时回 403 account_deactivated。
func TestRefresh_DeactivatedAccount(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":{"code":"account_deactivated","message":"You do not have an account because it has been deleted or deactivated."}}`)
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	_, err := c.Refresh("RT1")
	if err == nil {
		t.Fatal("Refresh() error = nil, want an error")
	}
	if got := err.Error(); !strings.Contains(got, "account_deactivated") {
		t.Fatalf("error = %v, want it to mention account_deactivated", err)
	}
}

// TestRefresh_EmptyToken 空 refresh token 直接报错,不打服务端。
func TestRefresh_EmptyToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("server must not be called for an empty refresh token")
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	if _, err := c.Refresh("  "); err == nil {
		t.Fatal("Refresh(\"\") error = nil, want an error")
	}
}
