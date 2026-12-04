package imgapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

// 端到端(假服务器):prepare → conversation → SSE → 两跳下载 → 图片字节。
func TestGenerate_EndToEnd(t *testing.T) {
	var convBody map[string]any
	var convHeaders http.Header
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
			convHeaders = r.Header.Clone()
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

	// ⚠️ token 链路的头必须真的发出去。少了任何一个,
	// 上游对 f/conversation 直接 401/403 —— 每次生图全挂,
	// 而没有这条断言的话测试照样全绿(评审的变异验证)。
	if got := convHeaders.Get("X-Conduit-Token"); got != "conduit-abc" {
		t.Errorf("X-Conduit-Token=%q,想要 conduit-abc", got)
	}
	if got := convHeaders.Get("OpenAI-Sentinel-Chat-Requirements-Token"); got != "crt" {
		t.Errorf("OpenAI-Sentinel-Chat-Requirements-Token=%q,想要 crt", got)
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

// 纯空白的提示词也该在本地拦掉 —— 照发上游就是白白浪费一次生图额度。
func TestGenerate_RejectsBlankPrompt(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("空白提示词不该打上游")
	}))
	if _, err := c.Generate(context.Background(), GenerateOptions{Prompt: "   \t\n "}); err == nil {
		t.Error("空白提示词应该报错")
	}
}

// 上游要求 PoW 与 turnstile 时,两个头必须发出去。
//
// 规格 §9.1 的真实链路里这两个都是 required 且被解出来的 ——
// 而夹具写 required:false 时,那两个分支**一次都没被执行过**。
func TestGenerate_SendsProofAndTurnstileTokens(t *testing.T) {
	var finalizeBody map[string]string
	var convHeaders http.Header

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			// 上游**要求** PoW 与 turnstile —— 夹具必须要求它们,
			// 否则那两个分支永远不执行。
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"persona":"chatgpt-freeaccount","prepare_token":"pt",` +
				`"proofofwork":{"required":true,"seed":"seed-under-test","difficulty":"f"},` +
				`"turnstile":{"required":true,"dx":"` + craftTurnstileDX(req["p"], turnstileQueue) + `"}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_ = json.NewDecoder(r.Body).Decode(&finalizeBody)
			_, _ = w.Write([]byte(`{"token":"crt","expire_after":540}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			convHeaders = r.Header.Clone()
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: [DONE]\n\n"))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	_, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	// finalize 必须带上解出来的 PoW 与 turnstile。
	if finalizeBody["proofofwork"] == "" {
		t.Error("finalize 请求体里没有 proofofwork")
	}
	if finalizeBody["turnstile"] == "" {
		t.Error("finalize 请求体里没有 turnstile")
	}
	// turnstile 的产物是确定的:opcode 3 的参数 "hello" 被 base64 编码。
	if want := base64.StdEncoding.EncodeToString([]byte("hello")); finalizeBody["turnstile"] != want {
		t.Errorf("turnstile token=%q,想要 %q", finalizeBody["turnstile"], want)
	}
	// 两个头必须发到 f/conversation 上。
	if got := convHeaders.Get("OpenAI-Sentinel-Proof-Token"); got != finalizeBody["proofofwork"] {
		t.Errorf("OpenAI-Sentinel-Proof-Token=%q,想要 %q", got, finalizeBody["proofofwork"])
	}
	if got := convHeaders.Get("OpenAI-Sentinel-Turnstile-Token"); got != finalizeBody["turnstile"] {
		t.Errorf("OpenAI-Sentinel-Turnstile-Token=%q,想要 %q", got, finalizeBody["turnstile"])
	}
}

// 上游在多个事件里重复回显同一个资产指针时,只该下载一次。
func TestGenerate_DedupesRepeatedAssetPointers(t *testing.T) {
	downloads := 0
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt"}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(
				"data: {\"conversation_id\":\"conv-d\",\"message\":{\"content\":{\"content_type\":\"image_asset_pointer\",\"asset_pointer\":\"sediment://file_dup\"}}}\n\n" +
					"data: {\"message\":{\"content\":{\"content_type\":\"image_asset_pointer\",\"asset_pointer\":\"sediment://file_dup\"}}}\n\n" +
					"data: [DONE]\n\n"))
		case "/backend-api/conversation/conv-d/attachment/file_dup/download":
			downloads++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"http://` + r.Host +
				`/backend-api/estuary/content?id=file_dup&sig=s"}`))
		case "/backend-api/estuary/content":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG dup"))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	res, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if len(res.Images) != 1 {
		t.Errorf("拿到 %d 张图,想要 1", len(res.Images))
	}
	if downloads != 1 {
		t.Errorf("资产定位端点被打了 %d 次,想要 1 次(重复指针不该重复下载)", downloads)
	}
}

// 有资产 + 正文含额度关键词 → **必须成功返回图片**。
//
// 守的是 Generate 里那道闸门:拿到资产 ⇒ 上游确实出图了 ⇒
// 正文里的「用量上限」是图注/闲聊,不是拒绝文案。
//
// 评审实测过的坏情况:无条件做文案分类时,「你的套餐用量上限是每月 100 张」
// 这种**正常回答**会被判成「额度用完」—— 已经生成好的图被丢弃(白扔一次额度),
// 健康账号还被按「额度耗尽」标上(规格 §4.1:要停小时~天)。
func TestGenerate_AssetGateIgnoresQuotaWordsInText(t *testing.T) {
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
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(
				"data: {\"conversation_id\":\"conv-g\",\"message\":{\"content\":{\"content_type\":\"text\",\"parts\":[\"你的套餐用量上限是每月 100 张\"]}}}\n\n" +
					"data: {\"message\":{\"content\":{\"content_type\":\"image_asset_pointer\",\"asset_pointer\":\"sediment://file_g\"}}}\n\n" +
					"data: [DONE]\n\n"))
		case "/backend-api/conversation/conv-g/attachment/file_g/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"http://` + r.Host +
				`/backend-api/estuary/content?id=file_g&sig=s"}`))
		case "/backend-api/estuary/content":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	res, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("有资产时不该报文案分类错,却拿到 %v", err)
	}
	if len(res.Images) != 1 {
		t.Fatalf("拿到 %d 张图,想要 1", len(res.Images))
	}
	if string(res.Images[0].Data) != string(pngBytes) {
		t.Errorf("图片字节不对:%q", res.Images[0].Data)
	}
}

// 无资产 + 正文是额度拒绝文案 → **必须报额度用完**,且 ResetAt 非零。
//
// 这条守的是闸门的另一半:没有资产时,拒绝文案不能被放过
// (否则请求会静默返回空结果,而不是「额度用完」的语义)。
func TestGenerate_QuotaTextWithoutAssetsIsClassified(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"persona":"chatgpt-freeaccount","prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt","expire_after":540}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(
				"data: {\"conversation_id\":\"conv-q\",\"message\":{\"content\":{\"content_type\":\"text\",\"parts\":[\"图像生成请求上限已达到,你的额度将在 3 小时后重置。\"]}}}\n\n" +
					"data: [DONE]\n\n"))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	_, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err == nil {
		t.Fatal("无资产 + 额度文案应该报错")
	}
	if !isKind(err, ErrQuotaExhausted) {
		t.Fatalf("判成了 %v,想要额度用完", err)
	}
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("错误类型不对:%T", err)
	}
	if e.ResetAt.IsZero() {
		t.Error("ResetAt 没解析出来")
	}
}

// SSE 里有一帧超长,但**后面那帧出了图** ⇒ 必须成功,且跳过的帧数可观测。
//
// 为什么重要:超长的帧被跳过后,**已经解析出来的事件不许丢**
// (丢一次生图 = 白扔一次额度 + 白费那个 540 秒有效期的 sentinel token)。
func TestGenerate_ReportsSkippedFrames(t *testing.T) {
	shrinkSSELimit(t, 512)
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
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(
				"data: " + strings.Repeat("A", 600) + "\n\n" +
					"data: {\"conversation_id\":\"conv-s\",\"message\":{\"content\":{\"content_type\":\"image_asset_pointer\",\"asset_pointer\":\"sediment://file_s\"}}}\n\n" +
					"data: [DONE]\n\n"))
		case "/backend-api/conversation/conv-s/attachment/file_s/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"http://` + r.Host +
				`/backend-api/estuary/content?id=file_s&sig=s"}`))
		case "/backend-api/estuary/content":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	res, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err != nil {
		t.Fatalf("有一帧超长但后面出了图,不该报错:%v", err)
	}
	// ⚠️ **跳过必须可观测** —— 静默跳过等于「上游少给了一张图」。
	if res.SkippedFrames != 1 {
		t.Errorf("SkippedFrames=%d,想要 1", res.SkippedFrames)
	}
	if len(res.Images) != 1 {
		t.Fatalf("拿到 %d 张图,想要 1", len(res.Images))
	}
	if string(res.Images[0].Data) != string(pngBytes) {
		t.Errorf("图片字节不对:%q", res.Images[0].Data)
	}
}

// 一张图都没拿到 **且** 有帧被跳过 ⇒ **必须报错**。
//
// 为什么:静默返回空结果会被上层网关当成**一次成功**记账
// ⇒ 生图链路看起来是通的,而实际上被跳过的那一帧里
// 可能正带着资产指针 ⇒ 这次生图其实失败了。
//
// 守的是 Generate 里那道闸门:去掉它,这里就会绿(而线上是静默失败)。
func TestGenerate_NoAssetsWithSkippedFramesIsError(t *testing.T) {
	shrinkSSELimit(t, 512)
	// 被跳过的帧里放一个占位标记 —— 错误文本里**不许**出现它。
	const marker = "FRAME-CONTENT-MUST-NOT-LEAK"
	long := strings.Repeat("A", 300) + marker + strings.Repeat("B", 300)

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"persona":"chatgpt-freeaccount","prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt","expire_after":540}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: " + long + "\n\ndata: [DONE]\n\n"))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	res, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err == nil {
		t.Fatalf("一张图都没拿到 + 有帧被跳过,必须报错,却拿到 res=%+v", res)
	}
	if res == nil {
		t.Fatal("报错时也该把 res 带回来(跳过的帧数在里面)")
	}
	if len(res.Images) != 0 {
		t.Errorf("不该有图:%d 张", len(res.Images))
	}
	// ⚠️ 错误文本里**不许**回显被跳过的帧内容(它可能带凭据)。
	if strings.Contains(err.Error(), marker) {
		t.Errorf("错误文本里带出了被跳过的帧内容:%s", err.Error())
	}
	// 跳过的帧数仍然要能观测到(它在 res 里)。
	if res.SkippedFrames != 1 {
		t.Errorf("SkippedFrames=%d,想要 1", res.SkippedFrames)
	}
}

// 错误分支的响应体超上限 ⇒ 必须**明确报错**,且**状态码分类要留着**。
//
// 为什么分类要留着:429 → 限流,账号池靠它算冷却时长
// ⇒ 把 429 降级成一句普通的错误 = 冷却时长没了 = 同一个号被立刻再打一次。
func TestGenerate_OversizedErrorBodyKeepsClassification(t *testing.T) {
	shrinkResponseLimit(t, 256)
	const marker = "BODY-CONTENT-MUST-NOT-LEAK"

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/sentinel/chat-requirements/prepare":
			_, _ = w.Write([]byte(`{"persona":"chatgpt-freeaccount","prepare_token":"pt","proofofwork":{"required":false},"turnstile":{"required":false}}`))
		case "/backend-api/sentinel/chat-requirements/finalize":
			_, _ = w.Write([]byte(`{"token":"crt","expire_after":540}`))
		case "/backend-api/f/conversation/prepare":
			_, _ = w.Write([]byte(`{"conduit_token":"conduit-abc"}`))
		case "/backend-api/f/conversation":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"detail":"` + marker + `","pad":"` + strings.Repeat("p", 512) + `"}`))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	_, err := c.Generate(context.Background(), GenerateOptions{Prompt: "a cat"})
	if err == nil {
		t.Fatal("429 应该报错")
	}
	if !isKind(err, ErrRateLimited) {
		t.Fatalf("判成了 %v,想要限流(状态码分类必须留着)", err)
	}
	// ⚠️ 响应体内容**不许**进错误文本(它可能带凭据)。
	if strings.Contains(err.Error(), marker) {
		t.Errorf("错误文本里带出了响应体内容:%s", err.Error())
	}
}

// turnstileQueue 是自造的 VM 指令队列。
//
// opcode 3 是 VM 的成功出口,参数 "hello" → 产物是 base64("hello")。
const turnstileQueue = `[[3,"hello"]]`

// craftTurnstileDX 造一段 turnstile 字节码。
//
// 编码方向与 internal/turnstile 的解码相反:
// 解码是 base64 → latin1 字节 → 与 requirements token 异或;
// 编码就是反过来:明文 → 与 requirements token 异或(latin1 字节)→ base64。
//
// requirements token(请求体里的 `p`)每次调用都不一样(里面有随机数),
// 所以夹具只能在**收到 prepare 请求之后**现造这段字节码。
func craftTurnstileDX(requirements, plain string) string {
	data := latin1Bytes(plain)
	key := latin1Bytes(requirements)
	if len(key) == 0 {
		return base64.StdEncoding.EncodeToString(data)
	}
	out := make([]byte, len(data))
	for i := range data {
		out[i] = data[i] ^ key[i%len(key)]
	}
	return base64.StdEncoding.EncodeToString(out)
}

// latin1Bytes 把字符串按 latin1 字节取(与 internal/turnstile 的编码一致)。
func latin1Bytes(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		out = append(out, byte(r))
	}
	return out
}
