// Package pkce 实现 RFC 7636 的 PKCE (S256)。
//
// auth.openai.com 的 authorize 端点要求 code_challenge_method=S256,
// 换 token 时必须回传原始 code_verifier。
package pkce

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
)

// Method 是本包固定使用的 code_challenge_method。
const Method = "S256"

// Pair 是一组 code_verifier 与它对应的 code_challenge。
type Pair struct {
	// Verifier 是要保存在客户端、换 token 时回传的密钥。
	Verifier string
	// Challenge 是 authorize 请求里的 code_challenge 参数。
	Challenge string
	// Method 是 code_challenge_method,固定为 "S256"。
	Method string
}

// New 生成一对新的 verifier/challenge。
// verifier 是 48 字节随机数的 base64url(无 padding)编码,长度 64,
// 全部落在 RFC 7636 允许的字符集 [A-Za-z0-9-._~] 内。
func New() (*Pair, error) {
	buf := make([]byte, 48)
	if _, err := rand.Read(buf); err != nil {
		return nil, fmt.Errorf("pkce: read random: %w", err)
	}
	verifier := base64.RawURLEncoding.EncodeToString(buf)
	challenge, err := Challenge(verifier)
	if err != nil {
		return nil, err
	}
	return &Pair{Verifier: verifier, Challenge: challenge, Method: Method}, nil
}

// Challenge 按 S256 计算 code_challenge:
//
//	base64url( sha256(code_verifier) ) —— 无 padding
func Challenge(verifier string) (string, error) {
	if len(verifier) < 43 || len(verifier) > 128 {
		return "", errors.New("pkce: verifier length must be between 43 and 128")
	}
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}
