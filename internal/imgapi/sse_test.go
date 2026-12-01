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

// 同一事件里两个 text 块的拼接顺序必须**每次都一样**。
//
// map 的迭代序是随机的:不排序的话评审实测 200 次得到
// "ALPHABRAVO" 177 次 / "BRAVOALPHA" 23 次。
// P2-5 的 classifyText 如果按「串里先匹配谁」判,顺序一飘就会在
// ErrQuotaExhausted 与 ErrContentPolicy 之间随机翻转 ——
// 那正是规格 §3.4 点名的最坏误判。
func TestParseSSE_TextOrderIsDeterministic(t *testing.T) {
	raw := `data: {"message":{"content":{"content_type":"text","parts":["ALPHA"]},"other":{"content_type":"text","parts":["BRAVO"]}}}`
	for i := 0; i < 200; i++ {
		events, err := parseSSE(strings.NewReader(raw))
		if err != nil {
			t.Fatalf("parseSSE: %v", err)
		}
		if len(events) != 1 {
			t.Fatalf("事件数=%d", len(events))
		}
		if events[0].Text != "ALPHABRAVO" {
			t.Fatalf("第 %d 次的文本=%q,想要 %q(顺序必须稳定)", i, events[0].Text, "ALPHABRAVO")
		}
	}
}

// 资产的顺序同样必须稳定(排序保证 map 遍历序固定)。
func TestParseSSE_AssetOrderIsDeterministic(t *testing.T) {
	raw := `data: {"message":{"a_asset":{"content_type":"image_asset_pointer","asset_pointer":"sediment://file_a"},"b_asset":{"content_type":"image_asset_pointer","asset_pointer":"sediment://file_b"}}}`
	for i := 0; i < 200; i++ {
		events, err := parseSSE(strings.NewReader(raw))
		if err != nil {
			t.Fatalf("parseSSE: %v", err)
		}
		if len(events) != 1 {
			t.Fatalf("事件数=%d", len(events))
		}
		if len(events[0].Assets) != 2 {
			t.Fatalf("资产数=%d,想要 2", len(events[0].Assets))
		}
		if events[0].Assets[0].ID != "file_a" || events[0].Assets[1].ID != "file_b" {
			t.Fatalf("第 %d 次的资产顺序=%+v,想要 file_a 在前", i, events[0].Assets)
		}
	}
}

// 同一个资产指针重复回显时只该产出一个资产。
func TestParseSSE_DedupesRepeatedAssetPointers(t *testing.T) {
	raw := `data: {"message":{"content":{"content_type":"image_asset_pointer","asset_pointer":"sediment://file_dup"},"other":{"content_type":"image_asset_pointer","asset_pointer":"sediment://file_dup"}}}`
	events, err := parseSSE(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parseSSE: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("事件数=%d", len(events))
	}
	if len(events[0].Assets) != 1 {
		t.Errorf("重复指针只该产出 1 个资产,拿到 %d 个:%+v", len(events[0].Assets), events[0].Assets)
	}
}
