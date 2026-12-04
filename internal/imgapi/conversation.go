package imgapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"gptrgtry/internal/httpclient"
	"gptrgtry/internal/util"
)

// GenerateOptions 是一次生图的参数。
type GenerateOptions struct {
	// Prompt 是提示词。
	Prompt string
	// Model 是模型 slug,空表示 "auto"。
	//
	// ⚠️ 上游只认 "auto"(gpt-image-2 这类名字会被换算成 auto)。
	Model string
}

// Result 是一次生图的结果。
type Result struct {
	// ConversationID 是上游的会话 id。
	ConversationID string
	// Images 是下载好的图片。
	Images []Image
	// Text 是上游返回的文本(正常是空的;被拒绝时是拒绝说明)。
	Text string
	// SkippedFrames 是**被跳过的超长 SSE 帧数**。
	//
	// ⚠️ 上游的某一帧超过上限时,那一帧被丢弃(**内容不保留**),
	// 但**流继续解析** —— 已经解析出来的事件不会丢。
	//
	// 为什么要有这个字段:跳过必须**可观测** —— 静默跳过等于
	// 「上游少给了一张图」,调用方无从判断。
	//
	// ⚠️ **>0 不保证图齐了**:被跳过的那一帧里可能正带着资产指针
	// (所以「一张图都没拿到 + 有帧被跳过」必须报错,见 Generate)。
	SkippedFrames int
}

// Image 是一张生成好的图片。
type Image struct {
	// FileID 是上游的资产 id。
	FileID string
	// Filename 上游给了就有,没给就是空串。
	Filename string
	// MIME 是图片类型。上游没给就从 Content-Type 推。
	MIME string
	// Data 是图片字节。
	Data []byte
}

// Generate 生成一张图片。
func (c *Client) Generate(ctx context.Context, opts GenerateOptions) (*Result, error) {
	// 纯空白的提示词也该在本地拦掉 —— 照发上游就是白白浪费一次生图额度。
	if strings.TrimSpace(opts.Prompt) == "" {
		return nil, fmt.Errorf("imgapi: prompt 不能为空")
	}
	ch, chatToken, err := c.chatRequirementsToken(ctx)
	if err != nil {
		return nil, err
	}

	h := c.headers("*/*")
	h.Set("OpenAI-Sentinel-Chat-Requirements-Token", chatToken)
	if ch.ProofToken != "" {
		h.Set("OpenAI-Sentinel-Proof-Token", ch.ProofToken)
	}
	if ch.TurnstileToken != "" {
		h.Set("OpenAI-Sentinel-Turnstile-Token", ch.TurnstileToken)
	}

	conduit, err := c.prepareConversation(ctx, h, opts)
	if err != nil {
		return nil, err
	}

	events, skipped, err := c.runConversation(ctx, h, conduit, opts)
	if err != nil {
		return nil, err
	}

	res := &Result{SkippedFrames: skipped}
	var assets []assetPointer
	for _, ev := range events {
		if res.ConversationID == "" && ev.ConversationID != "" {
			res.ConversationID = ev.ConversationID
		}
		assets = append(assets, ev.Assets...)
		res.Text += ev.Text
	}
	// 同一个资产指针可能在多个事件里被重复回显(真实 SSE 有 26 个 `(no type)`
	// 事件)—— 不去重的话同一张图会被下载两次,还可能撞上限流。
	assets = dedupeAssets(assets)

	// 额度用完 / 内容策略拒绝都是「HTTP 200 但正文是拒绝文案」——
	// 但**只有上游一个资产都没给的时候**才可能是拒绝文案。
	//
	// 为什么必须加这道闸门:规格 §3.4 的关键词表里有「用量上限」「违反」这类
	// **会出现在正常正文里**的词(「你的套餐用量上限是每月 100 张」就是一次
	// 正常的回答)。无条件分类会把一次**成功的生图**判成失败 ——
	// 图被丢弃(白扔一次额度),健康账号还被按「额度耗尽」标上
	// (规格 §4.1:额度耗尽的号要停小时~天)。
	//
	// 闸门的依据:拿到资产 ⇒ 上游**确实出图了** ⇒ 正文里的关键词是
	// 图注/闲聊,不是拒绝文案。
	//
	// 残余风险:上游**既出图又给拒绝文案**(理论上不会,但上游形态未实测)
	// —— 这种情况下拒绝会被当成正常结果放过去。
	if len(assets) == 0 {
		if err := classifyText(res.Text); err != nil {
			return res, err
		}
		// ⚠️ **一张图都没拿到 + 有帧被跳过 ⇒ 必须报错**。
		//
		// 为什么:静默返回空结果会被上层网关当成**一次成功**记账
		// ⇒ 生图链路看起来是通的,而实际上被跳过的那一帧里
		// 可能正带着资产指针 ⇒ 这次生图其实**失败了**。
		// 静默失败比报错更糟。
		//
		// ⚠️ 错误文本里**不许**回显被跳过的帧内容(它可能带凭据)——
		// 这里只报**帧数**。
		if res.SkippedFrames > 0 {
			return res, fmt.Errorf("imgapi: 没有拿到任何图片(SSE 有 %d 帧超长被跳过)", res.SkippedFrames)
		}
	}

	for _, a := range assets {
		img, err := c.downloadAsset(ctx, res.ConversationID, a)
		if err != nil {
			return res, err
		}
		res.Images = append(res.Images, img)
	}
	return res, nil
}

// prepareConversation 调 /f/conversation/prepare 拿 conduit_token。
func (c *Client) prepareConversation(ctx context.Context, h httpclient.AuroraHeaders, opts GenerateOptions) (string, error) {
	payload := map[string]any{
		"action":                "next",
		"fork_from_shared_post": false,
		"parent_message_id":     util.NewUUID(),
		"model":                 c.model(opts),
		"client_prepare_state":  "success",
		"timezone_offset_min":   c.tzOffsetMin(),
		"timezone":              c.fingerprint.Timezone,
		"conversation_mode":     map[string]string{"kind": "primary_assistant"},
		"system_hints":          []string{"picture_v2"},
		"partial_query": map[string]any{
			"id":      util.NewUUID(),
			"author":  map[string]string{"role": "user"},
			"content": map[string]any{"content_type": "text", "parts": []string{opts.Prompt}},
		},
		"supports_buffering":     true,
		"supported_encodings":    []string{"v1"},
		"client_contextual_info": map[string]any{"app_name": "chatgpt.com"},
	}
	status, header, raw, err := c.postJSON(ctx, "/backend-api/f/conversation/prepare", h, payload)
	if err != nil {
		return "", err
	}
	if status != 200 {
		return "", c.httpError("/backend-api/f/conversation/prepare", status, header, raw)
	}
	var resp struct {
		ConduitToken string `json:"conduit_token"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("imgapi: parse conversation prepare: %w", err)
	}
	if resp.ConduitToken == "" {
		return "", fmt.Errorf("imgapi: conversation prepare 没返回 conduit_token")
	}
	return resp.ConduitToken, nil
}

// runConversation 调 /f/conversation,读 SSE。
//
// 返回:事件列表、**被跳过的超长帧数**、错误。
func (c *Client) runConversation(ctx context.Context, h httpclient.AuroraHeaders, conduit string, opts GenerateOptions) ([]streamEvent, int, error) {
	h = cloneHeaders(h)
	h.Set("Accept", "text/event-stream")
	h.Set("X-Conduit-Token", conduit)
	h.Set("X-Oai-Turn-Trace-Id", util.NewUUID())

	payload := map[string]any{
		"action": "next",
		"messages": []map[string]any{{
			"id":          util.NewUUID(),
			"author":      map[string]string{"role": "user"},
			"create_time": time.Now().Unix(),
			"content":     map[string]any{"content_type": "text", "parts": []string{opts.Prompt}},
			"metadata": map[string]any{
				"developer_mode_connector_ids": []string{},
				"selected_github_repos":        []string{},
				"selected_all_github_repos":    false,
				"system_hints":                 []string{"picture_v2"},
				"serialization_metadata":       map[string]any{"custom_symbol_offsets": []int{}},
			},
		}},
		"parent_message_id":        util.NewUUID(),
		"model":                    c.model(opts),
		"client_prepare_state":     "sent",
		"timezone_offset_min":      c.tzOffsetMin(),
		"timezone":                 c.fingerprint.Timezone,
		"conversation_mode":        map[string]string{"kind": "primary_assistant"},
		"enable_message_followups": true,
		"system_hints":             []string{"picture_v2"},
		"supports_buffering":       true,
		"supported_encodings":      []string{"v1"},
		"client_contextual_info": map[string]any{
			"is_dark_mode": false, "time_since_loaded": 1200,
			"page_height": 1072, "page_width": 1724, "pixel_ratio": 1.2,
			"screen_height": 1440, "screen_width": 2560,
			"app_name": "chatgpt.com",
		},
		"paragen_cot_summary_display_override": "allow",
		"force_parallel_switch":                "auto",
		"thinking_effort":                      "standard",
	}
	buf, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, fmt.Errorf("imgapi: marshal conversation: %w", err)
	}
	resp, err := c.HTTP.Request(httpclient.POST, c.BaseURL+"/backend-api/f/conversation", h, nil, bytes.NewReader(buf))
	if err != nil {
		// 这一跳的 URL 里没有凭据(只有 chatgpt.com 的路径),
		// 但统一按「地址不进错误文本」处理更干净。
		return nil, 0, fmt.Errorf("imgapi: f/conversation: %w",
			safeTransportError(c.BaseURL+"/backend-api/f/conversation", err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// ⚠️ 响应体也要**有上限**地读(见 readLimited 的理由)——
		// 错误分支同样可能撞上一个巨大的响应体。
		raw, readErr := readLimited(resp.Body)
		if errors.Is(readErr, errResponseTooLarge) {
			// 响应体超上限 ⇒ 内容一律丢掉(**诊断信息让位给凭据安全**),
			// 但**状态码分类必须留着**(429 → 限流;账号池靠它算冷却时长)。
			return nil, 0, c.httpErrorNoBody("/backend-api/f/conversation", resp.StatusCode, resp.Header,
				fmt.Sprintf("响应体超过 %d 字节上限(内容已丢弃)", maxResponseBytes))
		}
		return nil, 0, c.httpError("/backend-api/f/conversation", resp.StatusCode, resp.Header, raw)
	}
	return parseSSE(resp.Body)
}

// model 返回上游认的模型 slug。
func (c *Client) model(opts GenerateOptions) string {
	if opts.Model == "" {
		return "auto"
	}
	return opts.Model
}
