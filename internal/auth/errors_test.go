package auth

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestAPIError_NestedErrorCode 账号端点的错误形状是
// {"error":{"code":"account_deactivated","message":"…"}} ——
// 调用方要能拿到**结构化**的码(errors.As),不能只靠 strings.Contains 去猜。
func TestAPIError_NestedErrorCode(t *testing.T) {
	raw := []byte(`{"error":{"code":"account_deactivated","message":"You do not have an account because it has been deleted or deactivated."}}`)
	err := newAPIError("/api/accounts/oauth/token", http.StatusForbidden, raw)

	if err.Code != "account_deactivated" {
		t.Fatalf("code = %q, want %q", err.Code, "account_deactivated")
	}
	const wantMsg = "You do not have an account because it has been deleted or deactivated."
	if err.Message != wantMsg {
		t.Fatalf("message = %q, want %q", err.Message, wantMsg)
	}
	if err.Status != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", err.Status, http.StatusForbidden)
	}
	if err.Path != "/api/accounts/oauth/token" {
		t.Fatalf("path = %q, want %q", err.Path, "/api/accounts/oauth/token")
	}
	// 原始响应体不能丢:它是排查的第一手材料。
	if err.Raw != string(raw) {
		t.Fatalf("raw = %q, want %q", err.Raw, string(raw))
	}
}

// TestAPIError_ErrorReasonWinsOverErrorClass oauth/token 的形状是
// {"error":"invalid_grant","error_reason":"refresh_token_invalidated"}:
// invalid_grant 是大类,refresh_token_invalidated 才是结论 ——
// Code 必须取后者,否则「号死了」与「换张码就行」分不开。
func TestAPIError_ErrorReasonWinsOverErrorClass(t *testing.T) {
	raw := []byte(`{"error":"invalid_grant","error_reason":"refresh_token_invalidated","error_description":"The refresh token has been invalidated. A fresh sign-in is required."}`)
	err := newAPIError("/api/accounts/oauth/token", http.StatusBadRequest, raw)

	if err.Code != "refresh_token_invalidated" {
		t.Fatalf("code = %q, want %q", err.Code, "refresh_token_invalidated")
	}
	if err.Status != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", err.Status, http.StatusBadRequest)
	}
}

// TestAPIError_SanitizesSensitiveFields 错误最终会进日志(CI/stderr),
// 响应体里的凭据必须被脱敏 —— 但脱敏**不能**把排查需要的信息一起脱掉:
// 错误码、字段名、其余内容都要留下。
func TestAPIError_SanitizesSensitiveFields(t *testing.T) {
	raw := []byte(`{"error":{"code":"invalid_grant","message":"bad code"},"refresh_token":"secret-rt","access_token":"secret-at","id_token":"secret-it"}`)
	err := newAPIError("/api/accounts/oauth/token", http.StatusBadRequest, raw)
	text := err.Error()

	for _, leak := range []string{"secret-rt", "secret-at", "secret-it"} {
		if strings.Contains(text, leak) {
			t.Fatalf("error text leaks %q: %q", leak, text)
		}
	}
	if !strings.Contains(text, "***") {
		t.Fatalf("error text = %q, want the sensitive values masked with ***", text)
	}
	// 没被脱敏的部分要原样留着:错误码是排查的关键。
	if !strings.Contains(text, "invalid_grant") {
		t.Fatalf("error text = %q, want it to still mention invalid_grant", text)
	}
	if !strings.Contains(text, `"refresh_token":"***"`) {
		t.Fatalf("error text = %q, want the field name kept but the value masked", text)
	}
	// 原始响应体仍然完整保留在 Raw 里(要查的时候还能看)。
	if !strings.Contains(err.Raw, "secret-rt") {
		t.Fatalf("raw = %q, want the original body kept", err.Raw)
	}
}

// TestAPIError_TruncatesLongBody 过长的响应体不能整个塞进错误信息里
// (一屏报错什么都看不清),但截断必须发生在**脱敏之后**,
// 并且要看得出来被截断了。
func TestAPIError_TruncatesLongBody(t *testing.T) {
	long := strings.Repeat("a", 500)
	raw := []byte(`{"error":{"code":"invalid_grant","message":"` + long + `"}}`)
	err := newAPIError("/api/accounts/oauth/token", http.StatusBadRequest, raw)
	text := err.Error()

	if !strings.HasSuffix(text, "…") {
		t.Fatalf("error text = %.80q…, want it truncated", text)
	}
	if len(text) > maxErrorBody+100 {
		t.Fatalf("error text length = %d, want it truncated to about %d", len(text), maxErrorBody)
	}
	// 头部要留着(错误码还在前面),不然截断完就不知道是什么错了。
	if !strings.Contains(text, "invalid_grant") {
		t.Fatalf("error text = %.80q…, want the head of the body kept", text)
	}
	// 原始响应体在 Raw 里没被截断。
	if len(err.Raw) != len(raw) {
		t.Fatalf("raw length = %d, want the full body %d", len(err.Raw), len(raw))
	}
}

// TestAPIError_ErrorsAsOnRealEndpoint 真实调用(refresh)失败时,
// errors.As 必须能拿到 *APIError —— 类型化的意义就在这里:
// 调用方按 apiErr.Code 分支处理,而不是去猜错误字符串。
func TestAPIError_ErrorsAsOnRealEndpoint(t *testing.T) {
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
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v (%T), want an *APIError", err, err)
	}
	if apiErr.Code != "account_deactivated" {
		t.Fatalf("code = %q, want %q", apiErr.Code, "account_deactivated")
	}
	if apiErr.Status != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", apiErr.Status, http.StatusForbidden)
	}
	if apiErr.Path != "/api/accounts/oauth/token" {
		t.Fatalf("path = %q, want %q", apiErr.Path, "/api/accounts/oauth/token")
	}
	if !strings.Contains(err.Error(), "account_deactivated") {
		t.Fatalf("error = %v, want it to mention account_deactivated", err)
	}
}

// TestAPIError_SanitizesCamelCaseAndEscapedQuotes 脱敏不能只认一种写法。
//
// 之前只匹配 snake_case 的字段名和不含转义引号的值:
// "accessToken" 这种驼峰写法完全不匹配;
// 值里有转义引号时(`"password":"ab\"cd"`)只掩到一半,后半截原样漏出去。
func TestAPIError_SanitizesCamelCaseAndEscapedQuotes(t *testing.T) {
	raw := []byte(`{"accessToken":"secret-at","refreshToken":"secret-rt","password":"ab\"cd"}`)
	err := newAPIError("/api/accounts/oauth/token", http.StatusBadRequest, raw)
	text := err.Error()

	for _, leak := range []string{"secret-at", "secret-rt", `cd"`} {
		if strings.Contains(text, leak) {
			t.Fatalf("error text leaks %q: %q", leak, text)
		}
	}
	if !strings.Contains(text, "***") {
		t.Fatalf("error text = %q, want masked values", text)
	}
}

// TestAPIError_SanitizesNonJSONBody 不是 JSON 的响应体也要脱敏。
//
// 上游偶尔回一段 form 或纯文本,JSON 那条正则匹配不到,值就原样漏出去了。
func TestAPIError_SanitizesNonJSONBody(t *testing.T) {
	raw := []byte(`refresh_token=secret-rt&password=secret-pw`)
	err := newAPIError("/api/accounts/oauth/token", http.StatusBadRequest, raw)
	text := err.Error()

	for _, leak := range []string{"secret-rt", "secret-pw"} {
		if strings.Contains(text, leak) {
			t.Fatalf("error text leaks %q: %q", leak, text)
		}
	}
}

// TestAPIError_KeepsErrorCode 脱敏不能把错误码一起吃掉。
//
// "code" 是排查的关键(account_deactivated 之类),不能被当成敏感字段。
func TestAPIError_KeepsErrorCode(t *testing.T) {
	raw := []byte(`{"error":{"code":"account_deactivated","message":"gone"}}`)
	err := newAPIError("/api/accounts/oauth/token", http.StatusForbidden, raw)
	if !strings.Contains(err.Error(), "account_deactivated") {
		t.Fatalf("error text = %q, want it to still mention account_deactivated", err.Error())
	}
}

// TestSanitizeBody_TruncatesOnRuneBoundary 截断不能把一个 UTF-8 字符劈成两半。
func TestSanitizeBody_TruncatesOnRuneBoundary(t *testing.T) {
	raw := []byte(strings.Repeat("中", 400))
	got := sanitizeBody(raw)
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("= %.40q, want it truncated", got)
	}
	for _, r := range got {
		if r == '�' {
			t.Fatalf("截断后出现了半个 UTF-8 字符: %q", got)
		}
	}
}
