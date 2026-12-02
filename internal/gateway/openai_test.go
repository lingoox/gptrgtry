package gateway

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"gptrgtry/internal/imgapi"
)

// p41Recorder 是一个最小的 http.ResponseWriter 实现。
//
// ⚠️ **不用 net/http/httptest** —— 本 Task 的用例全是纯函数,
// 自己写个 recorder 就够,不必把测试依赖拖到 httptest 上。
type p41Recorder struct {
	header http.Header
	code   int
	body   strings.Builder
}

func newP41Recorder() *p41Recorder {
	return &p41Recorder{header: make(http.Header)}
}

func (r *p41Recorder) Header() http.Header { return r.header }

func (r *p41Recorder) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = http.StatusOK
	}
	return r.body.Write(b)
}

func (r *p41Recorder) WriteHeader(code int) {
	if r.code == 0 {
		r.code = code
	}
}

// p41BadRequest 断言 err 是一个 *BadRequest,并把它取出来。
func p41BadRequest(t *testing.T, err error) *BadRequest {
	t.Helper()
	if err == nil {
		t.Fatalf("期望 *BadRequest,实际是 nil")
	}
	var br *BadRequest
	if !errors.As(err, &br) {
		t.Fatalf("期望 *BadRequest,实际是 %T(%v)", err, err)
	}
	return br
}

// T1.1 —— 字段名必须照 OpenAI 规范读,不许自造。
func TestParseImageRequestReadsOpenAIFields(t *testing.T) {
	body := []byte(`{
		"model": "gpt-image-2",
		"prompt": "a red panda coding",
		"n": 1,
		"size": "1024x1024",
		"response_format": "b64_json",
		"quality": "high",
		"style": "vivid",
		"user": "user-123"
	}`)

	req, err := ParseImageRequest(body)
	if err != nil {
		t.Fatalf("不该报错,实际 %v", err)
	}
	if req.Model != ModelGPTImage2 {
		t.Errorf("model = %q,想要 %q", req.Model, ModelGPTImage2)
	}
	if req.Prompt != "a red panda coding" {
		t.Errorf("prompt = %q,想要 %q", req.Prompt, "a red panda coding")
	}
	if req.N != 1 {
		t.Errorf("n = %d,想要 1", req.N)
	}
	if req.Size != "1024x1024" {
		t.Errorf("size = %q,想要 %q", req.Size, "1024x1024")
	}
	if req.ResponseFormat != ResponseFormatB64 {
		t.Errorf("response_format = %q,想要 %q", req.ResponseFormat, ResponseFormatB64)
	}
	// quality / style / user 上游没有 ⇒ 接受但忽略(不许报错)。
	if req.Quality != "high" || req.Style != "vivid" || req.User != "user-123" {
		t.Errorf("quality/style/user = %q/%q/%q,想要 high/vivid/user-123", req.Quality, req.Style, req.User)
	}
}

// T1.2 —— body 不是合法 JSON ⇒ *BadRequest。
func TestParseImageRequestRejectsBadJSON(t *testing.T) {
	for _, body := range []string{`{"model":`, `not json at all`, ``, `{"prompt": "x",}`} {
		req, err := ParseImageRequest([]byte(body))
		if err == nil {
			t.Fatalf("body %q 不该被接受,实际解析成 %+v", body, req)
		}
		br := p41BadRequest(t, err)
		if br.Type != "invalid_request_error" {
			t.Errorf("body %q 的 type = %q,想要 invalid_request_error", body, br.Type)
		}
	}
}

// T1.3 —— prompt 为空串或纯空白 ⇒ *BadRequest。
func TestParseImageRequestRejectsBlankPrompt(t *testing.T) {
	for _, body := range []string{
		`{"prompt": ""}`,
		`{"prompt": "   "}`,
		`{"prompt": "\n\t  "}`,
		`{"model": "auto"}`,
	} {
		req, err := ParseImageRequest([]byte(body))
		if err == nil {
			t.Fatalf("body %q 不该被接受,实际解析成 %+v", body, req)
		}
		br := p41BadRequest(t, err)
		if !strings.Contains(br.Message, "prompt") {
			t.Errorf("body %q 的错误信息 %q 里应当提到 prompt", body, br.Message)
		}
	}
}

// T1.4 —— model 不在 {gpt-image-2, auto, 空} ⇒ *BadRequest;空 model ⇒ 接受(当 auto)。
func TestParseImageRequestRejectsUnknownModel(t *testing.T) {
	for _, model := range []string{"dall-e-3", "gpt-image-1", "GPT-IMAGE-2", "auto2"} {
		body := []byte(`{"model": "` + model + `", "prompt": "x"}`)
		req, err := ParseImageRequest(body)
		if err == nil {
			t.Fatalf("model %q 不该被接受,实际解析成 %+v", model, req)
		}
		p41BadRequest(t, err)
	}

	// 两个公开名都要放过。
	for _, model := range []string{ModelGPTImage2, ModelAuto} {
		req, err := ParseImageRequest([]byte(`{"model": "` + model + `", "prompt": "x"}`))
		if err != nil {
			t.Fatalf("model %q 应当被接受,实际 %v", model, err)
		}
		if req.Model != model {
			t.Errorf("model = %q,想要 %q", req.Model, model)
		}
	}

	// 空 model ⇒ 接受,并按 auto 处理。
	req, err := ParseImageRequest([]byte(`{"prompt": "x"}`))
	if err != nil {
		t.Fatalf("空 model 应当被接受,实际 %v", err)
	}
	// ⚠️ **这条断言不能省** —— 它钉住「缺省落定」。
	// 没有它,删掉 ParseImageRequest 里「空 model ⇒ auto」那三行,十条用例仍然全绿(评审实测)。
	if req.Model != ModelAuto {
		t.Errorf("空 model 解析后 = %q,想要 %q", req.Model, ModelAuto)
	}
}

// T1.5 —— n=2 被接受;n=11 ⇒ *BadRequest 且 Code == "unsupported_n"。
//
// ⚠️ **P4-2 起 n > 1 合法了** —— 网关把 n 张图拆成 n 个单图子请求去拼。
// 缺的「n <= 0 ⇒ 1」那段搬进 T42.2 了。
func TestParseImageRequestRejectsNGreaterThanMax(t *testing.T) {
	req, err := ParseImageRequest([]byte(`{"prompt": "x", "n": 2}`))
	if err != nil {
		t.Fatalf("n=2 应当被接受,实际 %v", err)
	}
	if req.N != 2 {
		t.Errorf("n=2 的 n = %d,想要 2", req.N)
	}

	_, err = ParseImageRequest([]byte(`{"prompt": "x", "n": 11}`))
	if err == nil {
		t.Fatalf("n=11 不该被接受,实际解析成 %+v", req)
	}
	br := p41BadRequest(t, err)
	if br.Code != "unsupported_n" {
		t.Errorf("n=11 的 Code = %q,想要 unsupported_n", br.Code)
	}
}

// T42.1 —— n 的取值范围:1..MaxImages 都放行,超过就是 400。
//
// ⚠️ **上限是 MaxImages(10)** —— 上限存在的实质理由是账号额度:
// 每张图都要烧一个号的额度,n 越大越快把池子打空。
func TestParseImageRequestAcceptsNUpToMax(t *testing.T) {
	for _, n := range []int{2, MaxImages} {
		req, err := ParseImageRequest([]byte(`{"prompt": "x", "n": ` + strconv.Itoa(n) + `}`))
		if err != nil {
			t.Fatalf("n=%d 应当被接受,实际 %v", n, err)
		}
		if req.N != n {
			t.Errorf("n=%d 解析后 = %d,想要 %d", n, req.N, n)
		}
	}

	_, err := ParseImageRequest([]byte(`{"prompt": "x", "n": 11}`))
	if err == nil {
		t.Fatal("n=11 不该被接受")
	}
	br := p41BadRequest(t, err)
	if br.Code != "unsupported_n" {
		t.Errorf("n=11 的 Code = %q,想要 unsupported_n", br.Code)
	}
}

// T42.2 —— 缺省 / 0 / 负数 ⇒ 落定成 1。
//
// ⚠️ **P4-1 的行为不许变** —— 缺省落定在 ParseImageRequest 里做一次,
// 下游只读确定的值。
func TestParseImageRequestDefaultsNToOne(t *testing.T) {
	for _, body := range []string{
		`{"prompt": "x"}`,
		`{"prompt": "x", "n": 0}`,
		`{"prompt": "x", "n": -3}`,
	} {
		req, err := ParseImageRequest([]byte(body))
		if err != nil {
			t.Fatalf("body %q 应当被接受,实际 %v", body, err)
		}
		if req.N != 1 {
			t.Errorf("body %q 的 n = %d,想要 1", body, req.N)
		}
	}
}

// T1.6 —— response_format="url" ⇒ *BadRequest;缺省 ⇒ 当 b64_json。
func TestParseImageRequestRejectsUnsupportedResponseFormat(t *testing.T) {
	req, err := ParseImageRequest([]byte(`{"prompt": "x", "response_format": "url"}`))
	if err == nil {
		t.Fatalf("response_format=url 不该被接受,实际解析成 %+v", req)
	}
	br := p41BadRequest(t, err)
	if br.Code != "unsupported_response_format" {
		t.Errorf("response_format=url 的 Code = %q,想要 unsupported_response_format", br.Code)
	}

	req, err = ParseImageRequest([]byte(`{"prompt": "x"}`))
	if err != nil {
		t.Fatalf("缺省 response_format 应当被接受,实际 %v", err)
	}
	if req.ResponseFormat != ResponseFormatB64 {
		t.Errorf("缺省 response_format = %q,想要 %q", req.ResponseFormat, ResponseFormatB64)
	}
}

// T1.7 —— 未知字段一律忽略(真实 OpenAI 客户端会带一堆别的字段)。
func TestParseImageRequestIgnoresUnknownFields(t *testing.T) {
	body := []byte(`{
		"model": "auto",
		"prompt": "x",
		"background": "transparent",
		"output_format": "png",
		"partial_images": 2,
		"stream": false,
		"moderation": "low"
	}`)

	req, err := ParseImageRequest(body)
	if err != nil {
		t.Fatalf("带未知字段不该报错,实际 %v", err)
	}
	if req.Prompt != "x" {
		t.Errorf("prompt = %q,想要 x", req.Prompt)
	}
}

// T1.8 —— 响应是 OpenAI 形状:created 是 unix 秒,b64_json 是标准 base64,data 是数组不是 null。
func TestBuildImageResponseIsOpenAIShaped(t *testing.T) {
	// 0xfb 0xff 在标准 base64 里是 "+/8="(URL-safe 变体里是 "-_8=")⇒ 能区分两种编码。
	raw := []byte{0xfb, 0xff, 0x00, 0x10}
	const created int64 = 1700000000

	resp := buildImageResponse(created, []imgapi.Image{{
		FileID:   "file-1",
		Filename: "image.png",
		MIME:     "image/png",
		Data:     raw,
	}})

	if resp.Created != created {
		t.Errorf("created = %d,想要 %d", resp.Created, created)
	}
	if len(resp.Data) != 1 {
		t.Fatalf("data 长度 = %d,想要 1", len(resp.Data))
	}
	if resp.Data[0].URL != "" {
		t.Errorf("本卡不该填 url,实际 %q", resp.Data[0].URL)
	}

	got, err := base64.StdEncoding.DecodeString(resp.Data[0].B64JSON)
	if err != nil {
		t.Fatalf("标准 base64 解不开 %q:%v", resp.Data[0].B64JSON, err)
	}
	if string(got) != string(raw) {
		t.Errorf("解出来的字节 = %v,想要 %v", got, raw)
	}
	if resp.Data[0].B64JSON != base64.StdEncoding.EncodeToString(raw) {
		t.Errorf("b64_json = %q,想要标准 base64 %q", resp.Data[0].B64JSON, base64.StdEncoding.EncodeToString(raw))
	}

	// 整个响应体序列化之后:created 是数字,data 是数组。
	buf, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("序列化失败:%v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(buf, &decoded); err != nil {
		t.Fatalf("反序列化失败:%v", err)
	}
	if _, ok := decoded["created"].(float64); !ok {
		t.Errorf("created 不是数字:%#v", decoded["created"])
	}
	if _, ok := decoded["data"].([]any); !ok {
		t.Errorf("data 不是数组:%#v", decoded["data"])
	}

	// 没有图时 data 也必须是 [] 而不是 null。
	empty := buildImageResponse(created, nil)
	buf, err = json.Marshal(empty)
	if err != nil {
		t.Fatalf("序列化失败:%v", err)
	}
	if !strings.Contains(string(buf), `"data":[]`) {
		t.Errorf("空结果的响应体 = %s,想要 data 是 [] 而不是 null", buf)
	}
}

// T1.9 —— 错误体是 OpenAI 形状,param 与 code 序列化出来必须是 null。
func TestErrorResponseShape(t *testing.T) {
	body := ErrorResponse{Error: ErrorDetail{
		Message: "prompt 不能为空",
		Type:    "invalid_request_error",
	}}

	buf, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("序列化失败:%v", err)
	}
	got := string(buf)
	want := `{"error":{"message":"prompt 不能为空","type":"invalid_request_error","param":null,"code":null}}`
	if got != want {
		t.Errorf("错误体 =\n%s\n想要\n%s", got, want)
	}
	for _, needle := range []string{`"param":null`, `"code":null`} {
		if !strings.Contains(got, needle) {
			t.Errorf("错误体 %s 里缺 %s(param/code 必须是 null,不是空串也不是省略)", got, needle)
		}
	}

	// writeError 走同一条路:状态码 + Content-Type + 同样的形状。
	rec := newP41Recorder()
	writeError(rec, http.StatusBadRequest, "invalid_request_error", "prompt 不能为空")
	if rec.code != http.StatusBadRequest {
		t.Errorf("状态码 = %d,想要 400", rec.code)
	}
	if ct := rec.header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q,想要 application/json", ct)
	}
	if !strings.Contains(rec.body.String(), `"param":null`) || !strings.Contains(rec.body.String(), `"code":null`) {
		t.Errorf("writeError 的响应体 = %s,想要 param/code 都是 null", rec.body.String())
	}
}

// T1.10 —— 提示词原样下发(检查用 TrimSpace,下发用原文);model 换算成 auto。
func TestGenerateOptionsKeepsPromptVerbatim(t *testing.T) {
	const prompt = "\n  一只戴眼镜的猫\n  在写代码  \t"

	// ⚠️ 这里的 \n / \t 是 **JSON 的转义**(raw string 里就是反斜杠+n),
	// 解出来正好是带首尾空白的原文。
	body := []byte(`{"model": "gpt-image-2", "prompt": "\n  一只戴眼镜的猫\n  在写代码  \t"}`)

	req, err := ParseImageRequest(body)
	if err != nil {
		t.Fatalf("不该报错,实际 %v", err)
	}
	if req.Prompt != prompt {
		t.Fatalf("解析出来的 prompt = %q,想要原文 %q", req.Prompt, prompt)
	}

	opts := req.GenerateOptions()
	if opts.Prompt != prompt {
		t.Errorf("下发的 prompt = %q,想要原文 %q", opts.Prompt, prompt)
	}
	// ⚠️ **这条钉的是「公开名 → 上游名」的映射**:输入是 gpt-image-2,下发必须是 auto。
	// 若 UpstreamModel() 改成透传,这条会红 —— 所以**不能**改成
	// 「opts.Model == req.UpstreamModel()」那种关系断言(两边一起变 ⇒ 照样全绿)。
	if opts.Model != ModelAuto {
		t.Errorf("下发的 model = %q,想要 %q", opts.Model, ModelAuto)
	}
}
