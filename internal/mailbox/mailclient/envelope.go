package mailclient

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// CreateEnvelope 构造已签名、已加密的请求信封。
// 签名原文：sessionID.nonce.timestamp.iv.ciphertext（timestamp 为 Unix 毫秒）。
// 调用前必须先 InitSession，否则返回错误。
func CreateEnvelope(c *Client, payload Payload) (Envelope, error) {
	switch {
	case c == nil:
		return Envelope{}, errors.New("mailclient: nil client")
	case c.Session == nil:
		return Envelope{}, errors.New("mailclient: session not initialized (call InitSession first)")
	case c.Key == nil || len(c.Key) == 0:
		return Envelope{}, errors.New("mailclient: session key missing (call InitSession first)")
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, fmt.Errorf("marshal payload: %w", err)
	}

	ciphertext, iv, err := AESGCMEncrypt(c.Key, raw)
	if err != nil {
		return Envelope{}, fmt.Errorf("encrypt payload: %w", err)
	}

	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return Envelope{}, fmt.Errorf("generate nonce: %w", err)
	}
	nonce := Base64URLEncode(nonceBytes)

	iv64 := Base64URLEncode(iv)
	cipher64 := Base64URLEncode(ciphertext)

	timestamp := time.Now().UnixMilli()

	signText := c.Session.SessionID + "." + nonce + "." +
		strconv.FormatInt(timestamp, 10) + "." +
		iv64 + "." + cipher64

	signature := HMACSHA256(c.Key, []byte(signText))

	return Envelope{
		Secure:       true,
		SessionID:    c.Session.SessionID,
		SessionToken: c.Session.SessionToken,
		Nonce:        nonce,
		Timestamp:    timestamp,
		IV:           iv64,
		Ciphertext:   cipher64,
		Signature:    Base64URLEncode(signature),
	}, nil
}
