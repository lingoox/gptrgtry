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

	events, _, err := parseSSE(strings.NewReader(raw))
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
	events, _, err := parseSSE(strings.NewReader(raw))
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
	events, _, err := parseSSE(strings.NewReader(raw))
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
		events, _, err := parseSSE(strings.NewReader(raw))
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
		events, _, err := parseSSE(strings.NewReader(raw))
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

// 一帧超过上限 ⇒ **只跳那一帧**,后面的帧照样解析出来。
//
// ⚠️ **真的造一条超过 8MB 的帧**(不是把上限调小)——
// 上限就是 8MB,这条 data: 行真的超过它。
//
// 为什么这条用例值钱:改回「超限即整条流失败」时,这里会红
// (后面那一帧拿不到 + parseSSE 返回错误)
// ⇒ 一次生图就白费(连同那个 540 秒有效期的 sentinel token)。
func TestParseSSE_SkipsOverlongFrameAndKeepsFollowing(t *testing.T) {
	long := strings.Repeat("x", 8<<20)
	raw := "data: {\"conversation_id\":\"conv-before\"}\n\n" +
		"data: " + long + "\n\n" +
		"data: {\"conversation_id\":\"conv-after\"}\n\n" +
		"data: [DONE]\n\n"

	events, skipped, err := parseSSE(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("超长的帧只该跳那一帧,不该让整条流失败:%v", err)
	}
	if skipped != 1 {
		t.Errorf("被跳过的帧数=%d,想要 1(跳过必须可观测)", skipped)
	}
	if len(events) != 2 {
		t.Fatalf("事件数=%d,想要 2(超长帧前后的两个事件都得在):%v", len(events), events)
	}
	if events[0].ConversationID != "conv-before" {
		t.Errorf("第 0 个事件=%q,想要 conv-before", events[0].ConversationID)
	}
	// ⚠️ **关键断言**:超长帧**后面**的那一帧照样解析出来了。
	if events[1].ConversationID != "conv-after" {
		t.Errorf("第 1 个事件=%q,想要 conv-after(超长帧后面的帧不许丢)", events[1].ConversationID)
	}
}

// 超长的帧**只丢那一帧**,后面的正常帧不受影响(用小上限跑,免得造 8MB)。
//
// 顺带钉住「上限内的帧不算被跳过」——
// 跳过计数只数真的超了上限的那些帧。
func TestParseSSE_SkippedCountOnlyCountsOverlongFrames(t *testing.T) {
	shrinkSSELimit(t, 512)
	long := strings.Repeat("y", 600)
	raw := "data: {\"conversation_id\":\"conv-a\"}\n\n" +
		"data: " + long + "\n\n" +
		"data: {\"conversation_id\":\"conv-b\"}\n\n"

	events, skipped, err := parseSSE(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("parseSSE: %v", err)
	}
	if skipped != 1 {
		t.Errorf("被跳过的帧数=%d,想要 1(上限内的帧不算跳过)", skipped)
	}
	if len(events) != 2 {
		t.Fatalf("事件数=%d,想要 2:%v", len(events), events)
	}
	if events[1].ConversationID != "conv-b" {
		t.Errorf("第 1 个事件=%q,想要 conv-b", events[1].ConversationID)
	}
}

// 同一个资产指针重复回显时只该产出一个资产。
func TestParseSSE_DedupesRepeatedAssetPointers(t *testing.T) {
	raw := `data: {"message":{"content":{"content_type":"image_asset_pointer","asset_pointer":"sediment://file_dup"},"other":{"content_type":"image_asset_pointer","asset_pointer":"sediment://file_dup"}}}`
	events, _, err := parseSSE(strings.NewReader(raw))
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
