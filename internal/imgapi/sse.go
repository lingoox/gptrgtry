package imgapi

import (
	"bufio"
	"encoding/json"
	"io"
	"sort"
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
	return dedupeAssets(out)
}

// dedupeAssets 按 Scheme+ID 去重,保留**首次出现**的顺序。
//
// 为什么必须去重:上游的真实 SSE 有 26 个 `(no type)` 事件,同一个资产指针
// 在多个事件里重复回显完全正常。不去重的话同一张图会被下载两次
// (两跳下载 = 两次往返),还可能撞上限流。
func dedupeAssets(in []assetPointer) []assetPointer {
	if len(in) < 2 {
		return in
	}
	seen := make(map[string]bool, len(in))
	out := make([]assetPointer, 0, len(in))
	for _, a := range in {
		key := a.Scheme + "://" + a.ID
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, a)
	}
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
//
// ⚠️ map **按 key 排序**后再走 —— 不能用 `for k, v := range m` 的随机序。
//
// 为什么:同一事件里多个 text 块的拼接顺序会跟着 map 迭代序飘,
// 评审实测 200 次得到 "ALPHABRAVO" 177 次 / "BRAVOALPHA" 23 次。
// P2-5 的 classifyText 如果按「串里先匹配谁」判(而不是按规则优先级判),
// 顺序一飘就会在 ErrQuotaExhausted 与 ErrContentPolicy 之间**随机翻转** ——
// 那正是规格 §3.4 点名的最坏误判(额度耗尽被误判成策略拒绝)。
func walk(v any, fn func(any)) {
	fn(v)
	switch t := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			walk(t[k], fn)
		}
	case []any:
		for _, x := range t {
			walk(x, fn)
		}
	}
}
