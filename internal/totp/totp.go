// Package totp 实现 RFC 6238 的 TOTP (HMAC-SHA1, 30 秒窗口, 6 位数字)。
//
// 用于 auth.openai.com 的 MFA 挑战 (page.type == "mfa_challenge")。
// 只用标准库,零外部依赖。
package totp

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"strings"
	"time"
)

const (
	// Digits 是验证码位数。
	Digits = 6
	// Period 是时间步长(秒)。
	Period = 30
)

// Code 按给定时刻计算 TOTP 验证码。
// secret 是 Base32 字符串,允许带空格、连字符、大小写混写。
func Code(secret string, t time.Time) (string, error) {
	key, err := decodeSecret(secret)
	if err != nil {
		return "", err
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(t.Unix()/Period))
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%0*d", Digits, value%1000000), nil
}

// Now 用当前时间计算 TOTP 验证码。
func Now(secret string) (string, error) {
	return Code(secret, time.Now())
}

// decodeSecret 把用户输入的密钥规整成原始字节。
func decodeSecret(secret string) ([]byte, error) {
	s := strings.ToUpper(strings.TrimSpace(secret))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	if s == "" {
		return nil, fmt.Errorf("totp: empty secret")
	}
	if pad := (8 - len(s)%8) % 8; pad > 0 {
		s += strings.Repeat("=", pad)
	}
	key, err := base32.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("totp: decode secret: %w", err)
	}
	if len(key) == 0 {
		return nil, fmt.Errorf("totp: empty secret")
	}
	return key, nil
}
