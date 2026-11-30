package mailclient

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// Base64URLEncode 使用无填充的 URL 安全 base64 编码。
func Base64URLEncode(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// Base64URLDecode 解码无填充的 URL 安全 base64 字符串。
func Base64URLDecode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(s)
}

// AESGCMEncrypt 用 AES-256-GCM 加密明文，随机生成 12 字节 IV。
// 返回密文与所用 IV。
func AESGCMEncrypt(key, plaintext []byte) ([]byte, []byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, nil, err
	}
	iv := make([]byte, gcm.NonceSize()) // AES-GCM 的 NonceSize 恒为 12
	if _, err := rand.Read(iv); err != nil {
		return nil, nil, err
	}
	ciphertext := gcm.Seal(nil, iv, plaintext, nil)
	return ciphertext, iv, nil
}

// HMACSHA256 计算 key 对 data 的 HMAC-SHA256。
func HMACSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}
