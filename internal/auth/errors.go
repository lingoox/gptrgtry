package auth

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// sensitiveFieldRe 匹配响应体里的敏感字段(JSON 形状)。
//
// 只匹配**带引号的字段名**,所以 "code" 不会被误伤
// (错误码 account_deactivated 之类要留着,那是排查的关键信息;
// 而 OAuth 的 authorization code 只会出现在请求里,不会被回显)。
//
// 值部分允许转义引号:`"(?:[^"\\]|\\.)*"` ——
// 用 `[^"]*` 的话,`"password":"ab\"cd"` 只会掩到 `ab\`,
// 后面的 `cd"` 原样漏出去。
var sensitiveFieldRe = regexp.MustCompile(
	`(?i)"(password|passwd|pwd|access_?token|refresh_?token|id_?token|api_?key|secret|client_?secret|authorization|cookie|token|totp|otp)"\s*:\s*"(?:[^"\\]|\\.)*"`)

// sensitiveFormRe 匹配非 JSON 形状的敏感字段(表单 / query 那种 key=value)。
//
// 响应体不一定是 JSON:上游偶尔回一段纯文本或 form。
// 这种形状下 JSON 那条正则匹配不到,值就原样漏出去了。
var sensitiveFormRe = regexp.MustCompile(
	`(?i)\b(password|passwd|pwd|access_?token|refresh_?token|id_?token|api_?key|client_?secret|authorization|cookie|totp|otp)\s*[=:]\s*[^\s&"']+`)

// maxErrorBody 是错误信息里保留的响应体长度上限。
const maxErrorBody = 300

// sanitizeBody 把响应体变成可以安全写进错误信息的文本:
// 敏感字段的值替换成 ***,整体截断。
//
// 为什么需要:错误最终会打到 stderr / CI 日志。
// 一个畸形的 200 响应要是带了 refresh_token,原样打出来就是凭据泄漏。
func sanitizeBody(raw []byte) string {
	text := string(raw)
	text = sensitiveFieldRe.ReplaceAllString(text, `"$1":"***"`)
	text = sensitiveFormRe.ReplaceAllString(text, "$1=***")
	text = strings.TrimSpace(text)
	return truncateRunes(text, maxErrorBody)
}

// truncateRunes 按**字符**截断(不是字节)。
//
// 按字节切会把一个 UTF-8 字符劈成两半,错误信息里出现乱码。
func truncateRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

// APIError 是账号端点返回的错误。
//
// 为什么要有这个类型:服务端把错误码放在 body 里,而且**形状不统一**:
//
//	{"error":{"code":"account_deactivated","message":"..."}}        ← 账号端点
//	{"error":"invalid_grant","error_reason":"refresh_token_invalidated"} ← oauth/token
//
// 以前这些码只是 error 字符串里的裸文本,调用方只能 strings.Contains 去猜。
// 「这个号死了,别再试了」这种判断写得很脆 ——
// 换个字段名(比如服务端把 error_reason 改成 error_detail)就悄悄失效了。
//
// 现在可以 errors.As 拿结构化的码:
//
//	var apiErr *auth.APIError
//	if errors.As(err, &apiErr) && apiErr.Code == "account_deactivated" { ... }
//
// 注意:原始响应体仍然原样带在 Raw 里 —— 但 Error() 的文本是**脱敏后**的,
// 所以「错误信息不能丢」这件事没有因为类型化而改变,
// 同时日志里也不会躺着凭据。
type APIError struct {
	// Status 是 HTTP 状态码。
	Status int
	// Code 是最具体的错误码,例如 account_deactivated / refresh_token_invalidated。
	Code string
	// Message 是服务端给的人话说明(可能有,也可能没有)。
	Message string
	// Path 是出错的端点路径(例如 /api/accounts/password/add)。
	Path string
	// Raw 是**未脱敏**的原始响应体。
	//
	// ⚠️ 它是给排查用的(比如要看服务端到底回了什么),
	// 不是给日志用的:直接 fmt.Println(apiErr.Raw) 会把凭据打出去。
	// 要写进日志请用 Error() —— 那里是脱敏截断过的。
	Raw string
}

// Error 实现 error。
//
// 错误文本里带的是**脱敏截断后**的响应体(见 sanitizeBody):
// 错误是要进日志的,敏感字段不能原样躺在那里。
// 需要原始响应体的话用 Raw。
func (e *APIError) Error() string {
	var b strings.Builder
	b.WriteString("auth: ")
	if e.Path != "" {
		b.WriteString(e.Path)
		b.WriteString(" ")
	}
	fmt.Fprintf(&b, "status %d", e.Status)
	if e.Code != "" {
		fmt.Fprintf(&b, ": %s", e.Code)
	}
	if body := sanitizeBody([]byte(e.Raw)); body != "" {
		fmt.Fprintf(&b, ": %s", body)
	}
	return b.String()
}

// newAPIError 从状态码与响应体构造一个 APIError。
func newAPIError(path string, status int, raw []byte) *APIError {
	e := &APIError{
		Status: status,
		Path:   path,
		Raw:    strings.TrimSpace(string(raw)),
	}
	var body struct {
		Error        any    `json:"error"`
		ErrorReason  string `json:"error_reason"`
		ErrorDetail  string `json:"error_detail"`
		ErrorMessage string `json:"error_message"`
		ErrorDescrip string `json:"error_description"`
		Message      string `json:"message"`
		Code         string `json:"code"`
		Reason       string `json:"reason"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return e
	}
	switch v := body.Error.(type) {
	case string:
		e.Code = v
	case map[string]any:
		if code, ok := v["code"].(string); ok {
			e.Code = code
		}
		if msg, ok := v["message"].(string); ok {
			e.Message = msg
		}
	}
	// error_reason / error_detail 这类"更具体"的字段优先:
	// refresh 的两种形状里,invalid_grant 是大类,refresh_token_invalidated 才是结论。
	for _, cand := range []string{body.ErrorReason, body.ErrorDetail, body.Reason} {
		if cand != "" {
			e.Code = cand
			break
		}
	}
	if e.Code == "" {
		e.Code = body.Code
	}
	if e.Message == "" {
		for _, cand := range []string{body.Message, body.ErrorMessage, body.ErrorDescrip} {
			if cand != "" {
				e.Message = cand
				break
			}
		}
	}
	return e
}
