package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"

	"gptrgtry/internal/token"
)

// 访问令牌鉴权失败时对外的错误类别与机器可读码。
//
// ⚠️ **与白名单 / 限流那两组分开** —— 「你不许来」(403/ip_not_allowed)、
// 「你叫得太勤」(429/rate_limit_error)、「你是谁」(401/invalid_api_key) 是三回事。
//
// ⚠️ **P4-7（对外错误码定稿）已把这一组收进 `errors.go` 的表** —— 见 errors.go 的 outwardTable。
const (
	// kindInvalidAPIKey 是「令牌缺失或不对」。
	//
	// ⚠️ **与 kindInvalidRequest 同值** —— OpenAI 把「参数不合法」(400)与
	// 「令牌无效」(401)都归到 invalid_request_error;
	// 但**状态码不同** ⇒ 不许合并成一个常量(P4-7 的 L5)。
	kindInvalidAPIKey = kindInvalidRequest
	// codeInvalidAPIKey 是令牌鉴权失败的机器可读码。
	codeInvalidAPIKey = "invalid_api_key"
)

// errNoToken 表示「这个请求里没有令牌」。
//
// ⚠️ **只给包内用** —— 它不进任何对外的错误文本。
var errNoToken = errors.New("请求里没有访问令牌")

// TokenResolver 把「明文 secret」解析成令牌。
//
// ⚠️ **接口而不是具体类型** —— 测试要能塞假解析器;
//
//	生产实现是 *token.Service(方法名与签名逐字相同)。
type TokenResolver interface {
	// Resolve 按明文 secret 解析令牌;失败返回错误。
	Resolve(ctx context.Context, secret string) (token.Token, error)
}

// TokenAuthenticator 从请求里取访问令牌并校验。
type TokenAuthenticator struct {
	resolver TokenResolver
}

// NewTokenAuthenticator 造鉴权器。
//
// ⚠️ resolver 为 nil ⇒ 造出来也没用(Authenticate 一律失败)⇒ 宁可返回错误。
func NewTokenAuthenticator(resolver TokenResolver) (*TokenAuthenticator, error) {
	if resolver == nil {
		return nil, errors.New("令牌鉴权器没有解析器")
	}
	return &TokenAuthenticator{resolver: resolver}, nil
}

// Authenticate 校验请求里的访问令牌。
//
// ⚠️ **任何失败都只返回 errInvalidToken** —— 不把「没这个令牌」/「已吊销」/
// 「格式不对」区分开告诉调用方,那是在给攻击者做免费的探测器。
func (a *TokenAuthenticator) Authenticate(r *http.Request) (token.Token, error) {
	if a == nil || a.resolver == nil {
		return token.Token{}, errInvalidToken
	}
	secret, ok := BearerSecret(r.Header.Get("Authorization"))
	if !ok {
		return token.Token{}, errInvalidToken
	}
	tok, err := a.resolver.Resolve(r.Context(), secret)
	if err != nil {
		return token.Token{}, errInvalidToken
	}
	return tok, nil
}

// errInvalidToken 是「令牌鉴权没过」的包内错误。
//
// ⚠️ **固定文案** —— 不带 token id、不带 secret、不带哈希。
var errInvalidToken = errors.New("访问令牌无效")

// BearerSecret 从 Authorization 头里取出 secret。
//
// ⚠️ **scheme 大小写不敏感**(RFC 7235)—— "Bearer" 与 "bearer" 都认;
//
//	但**只认 bearer**,别的 scheme 一律不认。
//
// ⚠️ **secret 前后可以有空白** —— 有些客户端会多打一个空格。
func BearerSecret(header string) (string, bool) {
	const prefix = "bearer "
	if len(header) <= len(prefix) {
		return "", false
	}
	if !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	secret := strings.TrimSpace(header[len(prefix):])
	if secret == "" {
		return "", false
	}
	return secret, true
}

// tokenCtxKey 是令牌在 context 里的键。
//
// ⚠️ **用私有空结构体当键** —— 别的包拿不到这个类型 ⇒ 不可能撞键。
type tokenCtxKey struct{}

// WithToken 把令牌放进请求的 context。
//
// ⚠️ **返回新的 request** —— 原 request 的 context 不可改。
func WithToken(r *http.Request, tok token.Token) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), tokenCtxKey{}, tok))
}

// TokenFromContext 从 context 里取令牌。
//
// ⚠️ **这是 P4-6（按 apikey 查用量）的取数口子** —— 用量记账按它归集。
func TokenFromContext(ctx context.Context) (token.Token, bool) {
	tok, ok := ctx.Value(tokenCtxKey{}).(token.Token)
	return tok, ok
}

// TokenWhitelistKey 按**令牌 id**判定白名单。
//
// ⚠️ **认不出令牌 ⇒ 报错 ⇒ 白名单拒绝**(fail-closed)。
// ⚠️ **地址给零值** —— 判定主体只有一种:要么按 IP,要么按令牌,不混装。
func TokenWhitelistKey(r *http.Request) (netip.Addr, string, error) {
	tok, ok := TokenFromContext(r.Context())
	if !ok {
		return netip.Addr{}, "", errNoToken
	}
	return netip.Addr{}, tok.ID, nil
}

// TokenRateLimitKey 按**令牌 id**分桶。
//
// ⚠️ **没有令牌 ⇒ 退化到按 IP**(P4-3 的既有口径)——
//
//	没启用令牌鉴权时,限流行为与本卡之前完全一致。
func TokenRateLimitKey(r *http.Request) string {
	if tok, ok := TokenFromContext(r.Context()); ok {
		return tok.ID
	}
	return defaultRateLimitKey(r)
}

// writeInvalidAPIKey 写一个 401 响应。
//
// ⚠️ **固定文案** —— 不回显 secret、不回显哈希、不回显 token id。
func writeInvalidAPIKey(w http.ResponseWriter) {
	writeJSON(w, http.StatusUnauthorized, ErrorResponse{
		Error: ErrorDetail{
			Message: "访问令牌无效",
			Type:    kindInvalidAPIKey,
			Code:    codeInvalidAPIKey,
		},
	})
}
