package mailclient

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// InitSession 通过 POST /api/security-session 建立安全会话，
// 并把会话与解码后的 sessionKey 存入 Client。
func (c *Client) InitSession() error {
	req, err := http.NewRequest("POST", strings.TrimRight(c.BaseURL, "/")+"/api/security-session", nil)
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("do security-session: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body) // drain so the connection can be reused
		return fmt.Errorf("init session: unexpected status %d", resp.StatusCode)
	}

	var session SecuritySession
	if err := json.NewDecoder(resp.Body).Decode(&session); err != nil {
		return fmt.Errorf("decode security-session: %w", err)
	}

	if !session.Success {
		return fmt.Errorf("init session: server reported success=false")
	}

	key, err := Base64URLDecode(session.SessionKey)
	if err != nil {
		return fmt.Errorf("decode sessionKey: %w", err)
	}

	c.Session = &session
	c.Key = key
	return nil
}
