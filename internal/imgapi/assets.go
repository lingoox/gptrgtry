package imgapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"gptrgtry/internal/httpclient"
)

// downloadAsset 下载一个图片资产。
//
// **两跳**:第一个端点只返回 JSON(里面有 download_url),
// 再拿 download_url 去 estuary 取字节才是图。
//
// ⚠️ estuary 不能带 Origin / Sec-Fetch-* 头 —— 带了上游返回 404。
// 所以这里单独组装一份只带 User-Agent 的头,不要复用 c.headers()。
func (c *Client) downloadAsset(ctx context.Context, conversationID string, a assetPointer) (Image, error) {
	if err := ctx.Err(); err != nil {
		return Image{}, err
	}
	path := c.assetPath(conversationID, a)

	h := c.headers("application/json")
	status, header, raw, err := c.getJSON(ctx, path, h)
	if err != nil {
		return Image{}, err
	}
	if status != http.StatusOK {
		return Image{}, c.httpError(path, status, header, raw)
	}

	var meta struct {
		DownloadURL string `json:"download_url"`
		URL         string `json:"url"`
		FileName    string `json:"file_name"`
		MimeType    string `json:"mime_type"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return Image{}, fmt.Errorf("imgapi: parse asset meta: %w", err)
	}
	u := meta.DownloadURL
	if u == "" {
		u = meta.URL
	}
	if u == "" {
		return Image{}, fmt.Errorf("imgapi: %s 没返回 download_url", path)
	}

	// estuary 的头单独组装:只带 User-Agent。
	estuaryHeaders := httpclient.AuroraHeaders{"User-Agent": c.userAgent}
	resp, err := c.HTTP.Request(httpclient.GET, u, estuaryHeaders, nil, nil)
	if err != nil {
		return Image{}, fmt.Errorf("imgapi: fetch estuary: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return Image{}, fmt.Errorf("imgapi: read estuary: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return Image{}, fmt.Errorf("imgapi: estuary HTTP %d (%d bytes)", resp.StatusCode, len(data))
	}

	mime := meta.MimeType
	if mime == "" {
		mime = resp.Header.Get("Content-Type")
	}
	return Image{
		FileID:   a.ID,
		Filename: meta.FileName,
		MIME:     mime,
		Data:     data,
	}, nil
}

// assetPath 按资产类型选定位端点。
func (c *Client) assetPath(conversationID string, a assetPointer) string {
	if a.Scheme == "sediment" && conversationID != "" {
		return "/backend-api/conversation/" + conversationID + "/attachment/" + a.ID + "/download"
	}
	return "/backend-api/files/" + a.ID + "/download"
}

// getJSON 发一个 GET,返回状态码、响应头和原始响应体。
//
// 响应头要一起带出来:429 的 Retry-After 只在头里,
// 丢了它 Error.RetryAfter 就永远是 0(账号池拿不到冷却时长)。
func (c *Client) getJSON(ctx context.Context, path string, h httpclient.AuroraHeaders) (int, http.Header, []byte, error) {
	if err := ctx.Err(); err != nil {
		return 0, nil, nil, err
	}
	h = cloneHeaders(h)
	h.Set("Accept", "application/json")
	resp, err := c.HTTP.Request(httpclient.GET, c.BaseURL+path, h, nil, nil)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("imgapi: get %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("imgapi: read %s: %w", path, err)
	}
	return resp.StatusCode, resp.Header, raw, nil
}
