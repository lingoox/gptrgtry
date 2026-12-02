// Package gateway 是 gpt-img2 的对外网关。
//
// ⚠️ 它是**薄层**:只做两件事 ——
//  1. 协议层(openai.go):把 OpenAI 的请求/响应格式翻译成内部形状;
//  2. 编排层(server.go):从账号池取号 → 生图 → 归还账号。
//
// ⚠️ **它不碰数据库、不碰上游协议细节**:
//   - 账号从 internal/pool 借(租约),生图走 internal/imgapi;
//   - 「账号 → imgapi 客户端」的映射复用 internal/pool/imgquota.NewClient(唯一映射);
//   - 上游错误经 internal/pool/errmap.Map 翻成池的触发。
package gateway

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"gptrgtry/internal/imgapi"
)

// ImagesPath 是生图端点的路径。
const ImagesPath = "/v1/images/generations"

// 支持的 model。
//
// ⚠️ 上游只认 "auto",而 internal/imgapi 的 model() **只把空串换成 auto**
// (别的名字原样下发)⇒ **换算必须在这里做**,网关只放行两个公开名字,
// 其余 400 —— 静默换一个模型是最难查的一类错。
const (
	// ModelGPTImage2 是公开的模型名。
	ModelGPTImage2 = "gpt-image-2"
	// ModelAuto 让上游自己挑。
	ModelAuto = "auto"
)

// ResponseFormatB64 是本卡唯一支持的响应格式。
//
// ⚠️ "url" 需要资产服务器(GET /v1/images/{id})才能给出真的 URL —— 本卡没有,
// 所以明确 400,而不是糊一个 data: URL 过去。
const ResponseFormatB64 = "b64_json"

// MaxImages 是一次请求最多要几张图。
//
// ⚠️ 10 与 OpenAI 的接口约定一致;上限存在的实质理由是**账号额度** ——
// 每张图都要烧一个号的额度,n 越大越快把池子打空。
const MaxImages = 10

// ImageRequest 是 OpenAI 兼容的生图请求。
//
// ⚠️ **字段名照 OpenAI 规范**(别自造)。
type ImageRequest struct {
	// Model 是模型名;空 ⇒ ModelAuto。
	Model string `json:"model"`
	// Prompt 是提示词。
	Prompt string `json:"prompt"`
	// N 是要几张图;<= 0 ⇒ 1;> MaxImages ⇒ 400。
	//
	// ⚠️ **上游没有 n 这个旋钮** ⇒ n > 1 由网关**拆成 n 个单图子请求**去拼
	// (见 internal/gateway/images.go)。
	N int `json:"n"`
	// Size 是尺寸;上游没有这个旋钮 ⇒ **接受但忽略**。
	Size string `json:"size"`
	// ResponseFormat 是响应格式;空 ⇒ ResponseFormatB64。
	ResponseFormat string `json:"response_format"`
	// Quality / Style / User 上游都没有 ⇒ **接受但忽略**。
	//
	// ⚠️ 不许因为「不支持」就报错 —— 真实客户端会发这些字段。
	Quality string `json:"quality"`
	Style   string `json:"style"`
	User    string `json:"user"`
}

// ImageData 是响应里的一张图。
type ImageData struct {
	// B64JSON 是图片字节的标准 base64(带 padding、无换行)。
	B64JSON string `json:"b64_json,omitempty"`
	// URL 本卡**永远不填**(没有资产服务器)。
	URL string `json:"url,omitempty"`
}

// ImageResponse 是 OpenAI 兼容的生图响应。
type ImageResponse struct {
	// Created 是 unix 秒(OpenAI 的口径,不是 RFC3339)。
	Created int64 `json:"created"`
	// Data 是图片列表。
	Data []ImageData `json:"data"`
}

// ErrorDetail 是 OpenAI 兼容的错误详情。
type ErrorDetail struct {
	// Message 是给调用方看的说明。
	Message string `json:"message"`
	// Type 是错误类别,例如 "invalid_request_error"。
	Type string `json:"type"`
	// Param / Code 在 OpenAI 的响应里就是 null ⇒ 用 any 承载。
	Param any `json:"param"`
	Code  any `json:"code"`
}

// ErrorResponse 是 OpenAI 兼容的错误体。
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// BadRequest 是「请求不合法」—— 映射成 400。
type BadRequest struct {
	// Message 是给调用方看的说明。
	Message string
	// Type 是错误类别。
	Type string
	// Code 是可选的机器可读码。
	Code string
}

// Error 实现 error。
func (e *BadRequest) Error() string { return e.Message }

// badRequest 造一个 BadRequest。
func badRequest(format string, args ...any) *BadRequest {
	return &BadRequest{
		Message: fmt.Sprintf(format, args...),
		Type:    "invalid_request_error",
	}
}

// ParseImageRequest 解析并校验请求体。
//
// ⚠️ **未知字段一律忽略** —— 真实 OpenAI 客户端会带 background / output_format 等字段,
// 严格解析会让它们全部失败 ⇒ **不许**用 json.Decoder.DisallowUnknownFields()。
func ParseImageRequest(body []byte) (ImageRequest, error) {
	var req ImageRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return ImageRequest{}, badRequest("请求体不是合法的 JSON")
	}
	if err := req.Validate(); err != nil {
		return ImageRequest{}, err
	}
	// ⚠️ **把缺省值在这里落实成具体值** —— 字段注释里写着「空 ⇒ auto」「<= 0 ⇒ 1」,
	// 若把空串/0 原样留给下游,「缺省到底等于什么」就变成每个调用点各自的解读 ⇒
	// 解析一次、落定一次,下游只读确定的值。
	if req.Model == "" {
		req.Model = ModelAuto
	}
	if req.N <= 0 {
		req.N = 1
	}
	if req.ResponseFormat == "" {
		req.ResponseFormat = ResponseFormatB64
	}
	return req, nil
}

// Validate 校验请求。
func (r ImageRequest) Validate() error {
	// ⚠️ **检查用 TrimSpace,下发用原文** —— 提示词里的首尾空白是有意义的。
	if strings.TrimSpace(r.Prompt) == "" {
		return badRequest("prompt 不能为空")
	}
	switch r.Model {
	case "", ModelAuto, ModelGPTImage2:
	default:
		return badRequest("不支持的 model: %q", r.Model)
	}
	if r.N > MaxImages {
		// ⚠️ **不许静默只返几张** —— 客户端要 11 张却只拿到 1 张,比直接报错难查得多。
		return &BadRequest{
			Message: fmt.Sprintf("n=%d 超出上限(最多 %d 张)", r.N, MaxImages),
			Type:    "invalid_request_error",
			Code:    "unsupported_n",
		}
	}
	switch r.ResponseFormat {
	case "", ResponseFormatB64:
	default:
		return &BadRequest{
			Message: fmt.Sprintf("不支持的 response_format: %q(只支持 %s)", r.ResponseFormat, ResponseFormatB64),
			Type:    "invalid_request_error",
			Code:    "unsupported_response_format",
		}
	}
	return nil
}

// UpstreamModel 把公开的 model 名换算成上游认识的 slug。
//
// ⚠️ 上游只认 "auto",而 internal/imgapi 不会替我们换 ⇒ 这里两个公开名都换算成它。
func (r ImageRequest) UpstreamModel() string {
	return ModelAuto
}

// GenerateOptions 把请求换算成 imgapi 的调用参数。
func (r ImageRequest) GenerateOptions() imgapi.GenerateOptions {
	return imgapi.GenerateOptions{
		// ⚠️ **原文下发**,不 TrimSpace。
		Prompt: r.Prompt,
		Model:  r.UpstreamModel(),
	}
}

// buildImageResponse 把生图结果拼成 OpenAI 的响应。
func buildImageResponse(created int64, images []imgapi.Image) ImageResponse {
	out := ImageResponse{
		Created: created,
		Data:    make([]ImageData, 0, len(images)),
	}
	for _, img := range images {
		out.Data = append(out.Data, ImageData{
			// ⚠️ **标准 base64** —— URL-safe 变体客户端解不开。
			B64JSON: base64.StdEncoding.EncodeToString(img.Data),
		})
	}
	return out
}

// writeJSON 写一个 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, body any) {
	buf, err := json.Marshal(body)
	if err != nil {
		// ⚠️ 序列化失败只可能是「网关自己写错了结构」⇒ 500 + 固定文案。
		w.WriteHeader(500)
		_, _ = w.Write([]byte(`{"error":{"message":"网关内部错误","type":"internal_error","param":null,"code":null}}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(buf)
}

// writeError 写一个 OpenAI 形状的错误响应。
//
// ⚠️ **不回显原始错误文本**(L21):上游错误里可能带代理口令 ⇒
// 调用方只拿到这里给的固定文案,原始错误只进日志。
func writeError(w http.ResponseWriter, status int, errType, message string) {
	writeJSON(w, status, ErrorResponse{
		Error: ErrorDetail{
			Message: message,
			Type:    errType,
			// ⚠️ param / code 在 OpenAI 的响应里就是 null ⇒ 用 any 的零值承载。
		},
	})
}
