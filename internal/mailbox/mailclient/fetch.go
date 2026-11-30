package mailclient

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// GraphResponse 是 fetch-graph 与 fetch-imap 两个接口的统一响应。
type GraphResponse struct {
	Success  bool    `json:"success"`
	Protocol string  `json:"protocol"`
	Count    int     `json:"count"`
	Emails   []Email `json:"emails"`
}

// FetchGraph 通过 Graph 协议抓取邮件。
func (c *Client) FetchGraph(account Payload) (GraphResponse, error) {
	return c.fetchFrom("/api/fetch-graph", account)
}

// FetchIMAP 通过 IMAP 协议抓取邮件。
func (c *Client) FetchIMAP(account Payload) (GraphResponse, error) {
	return c.fetchFrom("/api/fetch-imap", account)
}

// fetchFrom 向给定路径 POST 已签名信封并解码响应。
func (c *Client) fetchFrom(path string, account Payload) (GraphResponse, error) {
	envelope, err := CreateEnvelope(c, account)
	if err != nil {
		return GraphResponse{}, fmt.Errorf("create envelope: %w", err)
	}

	body, err := json.Marshal(envelope)
	if err != nil {
		return GraphResponse{}, fmt.Errorf("marshal envelope: %w", err)
	}

	req, err := http.NewRequest("POST", strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return GraphResponse{}, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return GraphResponse{}, fmt.Errorf("do %s: %w", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		io.Copy(io.Discard, resp.Body) // drain so the connection can be reused
		return GraphResponse{}, fmt.Errorf("fetch %s: unexpected status %d", path, resp.StatusCode)
	}

	var result GraphResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return GraphResponse{}, fmt.Errorf("decode %s response: %w", path, err)
	}
	return result, nil
}
