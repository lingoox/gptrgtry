package imgapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

// 端到端(假服务器):prepare → conversation → SSE → 两跳下载 → 图片字节。
func TestGenerate_EndToEnd(t *testing.T) {
	var convBody map[string]any
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake-image-bytes")

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"persona":"chatgpt-freeaccount","prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt","expire_after":540}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &convBody)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(
				"data: {\"conversation_id\":\"conv-9\",\"message\":{\"content\":{\"content_type\":\"image_asset_pointer\",\"asset_pointer\":\"sediment://file_1\"}}}\n\n" +
					"data: [DONE]\n\n"))
		case "/backend-api/conversation/conv-9/attachment/file_1/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"` + "http://" + r.Host +
				`/backend-api/estuary/content?id=file_1&sig=s"}`))
		case "/backend-api/estuary/content":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	res, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if res.ConversationID != "conv-9" {
		t.Errorf("ConversationID=%q", res.ConversationID)
	}
	if len(res.Images) != 1 {
		t.Fatalf("拿到 %d 张图,想要 1", len(res.Images))
	}
	if string(res.Images[0].Data) != string(pngBytes) {
		t.Errorf("图片字节不对:%q", res.Images[0].Data)
	}
	if res.Images[0].FileID != "file_1" {
		t.Errorf("FileID=%q", res.Images[0].FileID)
	}
	if res.Images[0].MIME != "image/png" {
		t.Errorf("MIME=%q", res.Images[0].MIME)
	}

	// 请求体必须带 picture_v2 的 system_hints —— 不带就不走生图。
	hints, _ := convBody["system_hints"].([]any)
	found := false
	for _, h := range hints {
		if h == "picture_v2" {
			found = true
		}
	}
	if !found {
		t.Errorf("system_hints 里没有 picture_v2:%v", convBody["system_hints"])
	}
}

// 请求体里 model 必须是 "auto"(上游只认这个 slug)。
func TestGenerate_UsesAutoModel(t *testing.T) {
	var convBody map[string]any
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt"}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			body, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(body, &convBody)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		}
	}))

	_, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if convBody["model"] != "auto" {
		t.Errorf("model=%v,想要 auto", convBody["model"])
	}
}

// 空提示词直接报错,不该打上游。
func TestGenerate_RejectsEmptyPrompt(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("空提示词不该打上游")
	}))
	if _, err := c.Generate(context.Background(), GenerateOptions{}); err == nil {
		t.Error("空提示词应该报错")
	}
}
