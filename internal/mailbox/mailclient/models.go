package mailclient

// SecuritySession 是 POST /api/security-session 返回的会话信息。
type SecuritySession struct {
	Success      bool   `json:"success"`
	SessionID    string `json:"sessionId"`
	SessionKey   string `json:"sessionKey"`
	SessionToken string `json:"sessionToken"`
	ExpiresAt    string `json:"expiresAt"`
}

// Payload 是需要加密进信封的账号与凭据信息。
type Payload struct {
	Email        string `json:"email"`
	ClientID     string `json:"clientId"`
	RefreshToken string `json:"refreshToken"`
}

// Envelope 是发送给抓取接口的加密信封（AES-256-GCM + HMAC-SHA256 签名）。
type Envelope struct {
	Secure       bool   `json:"secure"`
	SessionID    string `json:"sessionId"`
	SessionToken string `json:"sessionToken"`
	Nonce        string `json:"nonce"`
	Timestamp    int64  `json:"timestamp"`
	IV           string `json:"iv"`
	Ciphertext   string `json:"ciphertext"`
	Signature    string `json:"signature"`
}

// Email 是抓取接口返回的单封邮件。
type Email struct {
	ID       string `json:"id"`
	Subject  string `json:"subject"`
	From     string `json:"from"`
	FromName string `json:"fromName"`
	Date     string `json:"date"`
	BodyText string `json:"bodyText"`
	BodyHTML string `json:"bodyHtml"`
}
