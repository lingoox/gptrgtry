package imgapi

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
)

// assetPointer 是图片资产指针。
//
// 上游有两种前缀,都要认:
//   - "file-service://file_xxx" —— 文件服务
//   - "sediment://file_xxx"      —— 会话附件
type assetPointer struct {
	Scheme string // "file-service" 或 "sediment"
	ID     string
}

// streamEvent 是 SSE 里的一个事件。
type streamEvent struct {
	// Type 是事件的 type 字段。真实上游**大多数事件没有 type**,
	// 这时这里是 "(no type)" —— 判断事件种类要靠 MessageType。
	Type string
	// MessageType 是 message_type 字段(next / message_complete / …)。
	MessageType string
	// ConversationID 是会话 id,出现在部分事件里。
	ConversationID string
	// Assets 是这个事件里带的图片资产指针。
	Assets []assetPointer
	// Text 是这个事件里的文本内容。
	Text string
}

// parseSSE 读 SSE 流,逐个 data: 帧解析成事件。
//
// 上游的帧可能不是合法 JSON(比如心跳),坏帧直接跳过 ——
// 一帧坏了不该让整个生图失败。
//
// "[DONE]" 是流结束标记,不算事件。
func parseSSE(r io.Reader) ([]streamEvent, error) {
	var out []streamEvent
	sc := bufio.NewScanner(r)
	// SSE 帧可能很大(图片元数据),把 buffer 上限放宽。
	sc.Buffer(make([]byte, 0, 1<<20), 8<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var raw any
		if err := json.Unmarshal([]byte(payload), &raw); err != nil {
			continue
		}
		ev := streamEvent{Type: "(no type)"}
		if m, ok := raw.(map[string]any); ok {
			if v, ok := m["type"].(string); ok && v != "" {
				ev.Type = v
			}
			if v, ok := m["message_type"].(string); ok {
				ev.MessageType = v
			}
			if v, ok := m["conversation_id"].(string); ok {
				ev.ConversationID = v
			}
			ev.Assets = collectAssets(m)
			ev.Text = collectText(m)
		}
		out = append(out, ev)
	}
	if err := sc.Err(); err != nil {
		return out, err
	}
	return out, nil
}

// collectAssets 递归找出所有 image_asset_pointer。
func collectAssets(v any) []assetPointer {
	var out []assetPointer
	walk(v, func(x any) {
		m, ok := x.(map[string]any)
		if !ok {
			return
		}
		if m["content_type"] != "image_asset_pointer" {
			return
		}
		ap, _ := m["asset_pointer"].(string)
		switch {
		case strings.HasPrefix(ap, "file-service://"):
			out = append(out, assetPointer{Scheme: "file-service", ID: strings.TrimPrefix(ap, "file-service://")})
		case strings.HasPrefix(ap, "sediment://"):
			out = append(out, assetPointer{Scheme: "sediment", ID: strings.TrimPrefix(ap, "sediment://")})
		}
	})
	return out
}

// collectText 递归找出所有 content_type=text 的 parts 文本。
func collectText(v any) string {
	var b strings.Builder
	walk(v, func(x any) {
		m, ok := x.(map[string]any)
		if !ok {
			return
		}
		if m["content_type"] != "text" {
			return
		}
		parts, ok := m["parts"].([]any)
		if !ok {
			return
		}
		for _, p := range parts {
			if s, ok := p.(string); ok && s != "" {
				b.WriteString(s)
			}
		}
	})
	return b.String()
}

// walk 深度优先遍历任意 JSON 结构。
func walk(v any, fn func(any)) {
	fn(v)
	switch t := v.(type) {
	case map[string]any:
		for _, x := range t {
			walk(x, fn)
		}
	case []any:
		for _, x := range t {
			walk(x, fn)
		}
	}
}
