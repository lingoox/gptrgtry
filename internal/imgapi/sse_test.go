package imgapi

import (
	"strings"
	"testing"
)

func TestParseSSE_ExtractsAssetsAndText(t *testing.T) {
	raw := strings.Join([]string{
		`data: {"type":"message_marker","message_type":"next"}`,
		``,
		`data: {"conversation_id":"conv-123","message":{"content":{"content_type":"text","parts":["hello world"]}}}`,
		``,
		`data: {"message":{"content":{"content_type":"image_asset_pointer","asset_pointer":"sediment://file_abc123"}}}`,
		``,
		`data: {"message":{"content":{"content_type":"image_asset_pointer","asset_pointer":"file-service://file_xyz789"}}}`,
		``,
		`data: [DONE]`,
		``,
	}, "\n")

	events, err := parseSSE(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parseSSE: %v", err)
	}
	var gotAssets []assetPointer
	var gotText, gotConv string
	var types []string
	for _, ev := range events {
		gotAssets = append(gotAssets, ev.Assets...)
		gotText += ev.Text
		if ev.ConversationID != "" && gotConv == "" {
			gotConv = ev.ConversationID
		}
		types = append(types, ev.Type)
	}
	if len(gotAssets) != 2 {
		t.Fatalf("拿到 %d 个资产,想要 2:%v", len(gotAssets), gotAssets)
	}
	if gotAssets[0].Scheme != "sediment" || gotAssets[0].ID != "file_abc123" {
		t.Errorf("资产0=%+v", gotAssets[0])
	}
	if gotAssets[1].Scheme != "file-service" || gotAssets[1].ID != "file_xyz789" {
		t.Errorf("资产1=%+v", gotAssets[1])
	}
	if !strings.Contains(gotText, "hello world") {
		t.Errorf("文本=%q", gotText)
	}
	if gotConv != "conv-123" {
		t.Errorf("conversation_id=%q", gotConv)
	}
	// 4 个事件:5 行 data 里有一行是 [DONE] —— 那是流结束标记,不是事件
	// (同文件下面的 TestParseSSE_IgnoresBadJSON 明确要求 [DONE] 不产生事件)。
	if len(types) != 4 {
		t.Errorf("事件数=%d,想要 4:%v", len(types), types)
	}
}

// 真实上游的事件大多**没有** type 字段 —— 消息类型在 message_type 里。
func TestParseSSE_MessageTypeWithoutType(t *testing.T) {
	raw := `data: {"message_type":"next","message":{"content":{"content_type":"text","parts":["x"]}}}`
	events, err := parseSSE(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parseSSE: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("事件数=%d", len(events))
	}
	if events[0].MessageType != "next" {
		t.Errorf("MessageType=%q", events[0].MessageType)
	}
	if events[0].Type == "" {
		t.Error("Type 应该被填成 \"(no type)\" 之类的占位,不能是空串")
	}
}

func TestParseSSE_IgnoresBadJSON(t *testing.T) {
	raw := "data: {not json\n\ndata: [DONE]\n"
	events, err := parseSSE(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parseSSE 不该因为坏 JSON 报错:%v", err)
	}
	if len(events) != 0 {
		t.Errorf("坏 JSON 不该产生事件,拿到 %d 个", len(events))
	}
}
