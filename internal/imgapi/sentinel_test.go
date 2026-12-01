package imgapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// prepare 返回 challenge,finalize 返回 token —— 整条 sentinel 流程跑通。
func TestChatRequirementsToken_FullFlow(t *testing.T) {
	var prepareBody map[string]string
	var finalizeBody map[string]string

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_ = json.NewDecoder(r.Body).Decode(&prepareBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
  "persona": "chatgpt-freeaccount",
  "prepare_token": "prepare-token-abc",
  "proofofwork": {"required": false},
  "turnstile": {"required": false}
}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_ = json.NewDecoder(r.Body).Decode(&finalizeBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token": "chat-requirements-token-xyz", "expire_after": 540}`))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	ch, tok, err := c.chatRequirementsToken(context.Background())
	if err != nil {
		t.Fatalf("chatRequirementsToken: %v", err)
	}
	if tok != "chat-requirements-token-xyz" {
		t.Errorf("token=%q", tok)
	}
	if ch.Persona != "chatgpt-freeaccount" {
		t.Errorf("persona=%q", ch.Persona)
	}
	if prepareBody["p"] == "" {
		t.Error("prepare 请求体里没有 p(requirements token)")
	}
	if !strings.HasPrefix(prepareBody["p"], "gAAAAAC") {
		t.Errorf("p 的形状不对:%.20q", prepareBody["p"])
	}
	if finalizeBody["prepare_token"] != "prepare-token-abc" {
		t.Errorf("finalize 没带上 prepare_token:%v", finalizeBody)
	}
}

// prepare 报 403 → 语义化成 ErrForbidden。
func TestChatRequirementsToken_PrepareFails(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"detail":"nope"}`))
	}))
	_, _, err := c.chatRequirementsToken(context.Background())
	if err == nil {
		t.Fatal("prepare 403 应该报错")
	}
	if !isKind(err, ErrForbidden) {
		t.Errorf("错误类型不对:%v", err)
	}
}
