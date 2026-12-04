package imgapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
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

// maxSSEFrameBytes 是单个 SSE 帧的字节上限。
//
// ⚠️ **它是包内变量(不是常量)** —— 用例要能临时改小,
// 才能在测试里造出「超长帧」而不必真的分配 8MB;改了必须复原。
//
// 为什么这条上限是硬的:超长的帧**只丢内容**,不放大缓冲 ——
// 「把上限调大」只是把内存风险换回来。
var maxSSEFrameBytes int64 = 8 << 20

// parseSSE 读 SSE 流,逐个 data: 帧解析成事件。
//
// 返回:事件列表、**被跳过的超长帧数**、错误。
//
// ⚠️ **超长的帧只跳那一帧,不再丢掉整条流** ——
// 已解析出来的事件必须保留(丢掉 = 一次生图白费,
// 连同那个 540 秒有效期的 sentinel token)。
//
// ⚠️ **跳过必须可观测**:被跳过的帧数由第二个返回值带出去,
// 上层(Generate)据此判断「是不是一张图都没拿到」。
//
// ⚠️ 错误文本里**不许**回显被跳过的帧内容(它可能带凭据)。
//
// 上游的帧可能不是合法 JSON(比如心跳),坏帧直接跳过 ——
// 一帧坏了不该让整个生图失败。
//
// "[DONE]" 是流结束标记,不算事件。
func parseSSE(r io.Reader) ([]streamEvent, int, error) {
	var out []streamEvent
	lr := newSSELineReader(r)
	for {
		line, skipped, err := lr.next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return out, lr.skippedFrames(), err
		}
		if skipped {
			// 这一帧超了上限 ⇒ 内容已被丢弃,只记一笔账。
			continue
		}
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
	return out, lr.skippedFrames(), nil
}

// sseLineReader 逐行读 SSE 流,单行超上限时**丢弃这一行**并计数。
//
// ⚠️ **为什么不能用 bufio.Scanner**:Scanner 撞到 ErrTooLong 就**终止扫描**,
// 它不会把超长的那一帧跳过去 ⇒ 一帧超长 = 整条流作废
// (连同已经解析出来的事件一起丢 ⇒ 一次生图白费)。
//
// ⚠️ **为什么不用「把上限调大」**:那只是把内存风险换回来。
// 这里的上限是硬的:超过上限的行**只留「有这一行」这件事**,不留内容 ——
// 留着它就等于把内存上限架空。
type sseLineReader struct {
	br      *bufio.Reader
	max     int64
	skipped int
}

// newSSELineReader 造一个读 SSE 流的行读取器。
//
// 上限在**构造时**读一次 —— 一条流里上限不许中途变。
func newSSELineReader(r io.Reader) *sseLineReader {
	return &sseLineReader{
		// 64KB 的行缓冲:够读常见的帧,又不会让内存随帧长膨胀。
		br:  bufio.NewReaderSize(r, 64<<10),
		max: maxSSEFrameBytes,
	}
}

// next 返回下一行。
//
// 返回值:行内容、这一行是不是「超长被跳过」、错误。
//
// ⚠️ 超长的行返回**空内容** —— 内容不保留(它可能带凭据)。
func (r *sseLineReader) next() (string, bool, error) {
	var buf bytes.Buffer
	var prefix []byte
	first := true
	over := false
	for {
		chunk, isPrefix, err := r.br.ReadLine()
		if first {
			first = false
			prefix = takeSSEPrefix(prefix, chunk)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				// 末尾没有换行符的那一行也超了 ⇒ 照样记一笔。
				if over {
					r.countSkipped(prefix)
					return "", true, nil
				}
				return "", false, io.EOF
			}
			return "", false, err
		}
		if !over {
			if int64(buf.Len()+len(chunk)) > r.max {
				// 这一帧超了上限 ⇒ 内容丢弃,只留「有这一帧」这件事。
				over = true
				buf.Reset()
			} else {
				buf.Write(chunk)
			}
		}
		if isPrefix {
			// 这一行还没读完(行缓冲不够)⇒ 接着读。
			continue
		}
		if over {
			r.countSkipped(prefix)
			return "", true, nil
		}
		return buf.String(), false, nil
	}
}

// skippedFrames 返回被跳过的超长帧数。
func (r *sseLineReader) skippedFrames() int { return r.skipped }

// countSkipped 记一笔「有一帧被跳过」。
//
// ⚠️ **只数 data: 行**:SSE 的「帧」就是 data: 行 ——
// 一个超长的空行 / 注释行不代表「少了一个事件」。
func (r *sseLineReader) countSkipped(prefix []byte) {
	if bytes.HasPrefix(prefix, []byte("data:")) {
		r.skipped++
	}
}

// ssePrefixLen 是「判断一行是不是 data: 帧」需要的前缀长度。
const ssePrefixLen = len("data:")

// takeSSEPrefix 记下一行的前若干字节(用来判断它是不是 data: 帧)。
//
// ⚠️ 只留前缀、不留内容 —— 留内容就等于把内存上限架空。
func takeSSEPrefix(dst, chunk []byte) []byte {
	if len(dst) >= ssePrefixLen {
		return dst
	}
	n := ssePrefixLen - len(dst)
	if n > len(chunk) {
		n = len(chunk)
	}
	return append(dst, chunk[:n]...)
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
