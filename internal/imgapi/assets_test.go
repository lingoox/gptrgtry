package imgapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestDownloadAsset_TwoHops(t *testing.T) {
	var estuaryHeaders http.Header
	pngBytes := []byte("\x89PNG\r\n\x1a\nfake")

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/files/file_abc/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"success","download_url":"` +
				`http://` + r.Host + `/backend-api/estuary/content?id=file_abc&sig=xyz","file_name":"cat.png","mime_type":"image/png"}`))
		case "/backend-api/estuary/content":
			estuaryHeaders = r.Header.Clone()
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	img, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_abc"})
	if err != nil {
		t.Fatalf("downloadAsset: %v", err)
	}
	if string(img.Data) != string(pngBytes) {
		t.Errorf("图片字节不对:%q", img.Data)
	}
	if img.Filename != "cat.png" {
		t.Errorf("Filename=%q", img.Filename)
	}
	if img.MIME != "image/png" {
		t.Errorf("MIME=%q", img.MIME)
	}
	if img.FileID != "file_abc" {
		t.Errorf("FileID=%q", img.FileID)
	}

	// ⚠️ estuary 不能带 Origin / Sec-Fetch-* —— 带了上游会 404。
	if estuaryHeaders.Get("Origin") != "" {
		t.Error("estuary 请求带了 Origin 头 —— 上游会返回 404")
	}
	if estuaryHeaders.Get("Sec-Fetch-Mode") != "" {
		t.Error("estuary 请求带了 Sec-Fetch-Mode 头 —— 上游会返回 404")
	}
	if estuaryHeaders.Get("User-Agent") == "" {
		t.Error("estuary 请求必须带 User-Agent")
	}
	// estuary 是取字节的公开端点,不需要也不该带账号凭据。
	if estuaryHeaders.Get("Authorization") != "" {
		t.Error("estuary 请求带了 Authorization 头 —— 凭据不该出现在图片下载请求里")
	}
}

// sediment:// 的资产要用 conversation_id 拼路径。
func TestDownloadAsset_SedimentUsesConversationPath(t *testing.T) {
	var gotPath string
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/conversation/conv-42/attachment/file_s/download":
			gotPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"http://` + r.Host +
				`/backend-api/estuary/content?id=x&sig=y"}`))
		case "/backend-api/estuary/content":
			_, _ = w.Write([]byte("\x89PNG fake"))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	_, err := c.downloadAsset(context.Background(), "conv-42", assetPointer{Scheme: "sediment", ID: "file_s"})
	if err != nil {
		t.Fatalf("downloadAsset: %v", err)
	}
	want := "/backend-api/conversation/conv-42/attachment/file_s/download"
	if gotPath != want {
		t.Errorf("路径=%q,想要 %q", gotPath, want)
	}
}

// 上游没给 file_name 时,文件名留空、内容类型回退到 Content-Type。
func TestDownloadAsset_FallsBackToContentType(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/files/file_x/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"http://` + r.Host +
				`/backend-api/estuary/content?id=x&sig=y"}`))
		case "/backend-api/estuary/content":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("fake"))
		}
	}))
	img, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_x"})
	if err != nil {
		t.Fatalf("downloadAsset: %v", err)
	}
	if img.Filename != "" {
		t.Errorf("Filename=%q,上游没给就该是空", img.Filename)
	}
	if img.MIME != "image/jpeg" {
		t.Errorf("MIME=%q,想要 image/jpeg", img.MIME)
	}
}

// 元数据**只给 url、没给 download_url** ⇒ 必须回退到 url 去下载。
//
// ⚠️ 这条用例守的是 assets.go 里那条回退分支 ——
// 评审做过变异验证:**把回退分支删掉,全套测试仍然全绿**
// ⇒ 这条分支之前没有任何用例钉住。
//
// 断言查**可观察事实**:下载请求确实打到了那个 url、且拿到了图片字节。
func TestDownloadAsset_FallsBackToURL(t *testing.T) {
	pngBytes := []byte("\x89PNG\r\n\x1a\nfallback")
	var estuaryHit bool

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/files/file_u/download":
			w.Header().Set("Content-Type", "application/json")
			// ⚠️ **只给 url**,不给 download_url。
			_, _ = w.Write([]byte(`{"url":"http://` + r.Host +
				`/backend-api/estuary/content?id=file_u&sig=s","file_name":"u.png","mime_type":"image/png"}`))
		case "/backend-api/estuary/content":
			estuaryHit = true
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	img, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_u"})
	if err != nil {
		t.Fatalf("downloadAsset: %v", err)
	}
	// ⚠️ 断言「请求确实发出去了」—— 不是断言某个字面量出现没出现。
	if !estuaryHit {
		t.Error("下载请求没打到 url 指向的那个端点")
	}
	if string(img.Data) != string(pngBytes) {
		t.Errorf("图片字节不对:%q", img.Data)
	}
	if img.Filename != "u.png" {
		t.Errorf("Filename=%q", img.Filename)
	}
	if img.MIME != "image/png" {
		t.Errorf("MIME=%q", img.MIME)
	}
}

func TestDownloadAsset_URLError(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"not found"}`))
	}))
	_, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_x"})
	if err == nil {
		t.Fatal("404 应该报错")
	}
	// 查 token 的**实际值**。查 "Bearer" 这个字面量前缀是恒真的:
	// 测试用的 token 是 "test-access-token",压根不含那三个字 ——
	// 真的把 token 的值塞进错误文本,这条断言也不会响。
	if strings.Contains(err.Error(), c.accessToken) {
		t.Errorf("错误信息里带出了 access token:%s", err.Error())
	}
}

// estuary 主机不可达时,transport 错误里不能带出 download_url 的 sig= 签名
// (那是上游签发的一次性签名,等同资产级 bearer capability)。
//
// 但**诊断信息必须留着** —— 抹成 "***" 等于把排查线索也毁掉。
func TestDownloadAsset_EstuaryTransportErrorRedactsSignature(t *testing.T) {
	const sig = "SUPERSECRET"
	// 127.0.0.1:1 连不上:这一跳必然失败在 transport 层。
	const downloadURL = "http://127.0.0.1:1/backend-api/estuary/content?id=file_x&sig=" + sig

	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/backend-api/files/file_x/download":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"download_url":"` + downloadURL + `"}`))
		default:
			t.Errorf("打错了端点:%s", r.URL.Path)
		}
	}))

	_, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_x"})
	if err == nil {
		t.Fatal("estuary 不可达应该报错")
	}
	msg := err.Error()
	t.Logf("estuary transport 错误的文本:%s", msg)
	if strings.Contains(msg, sig) {
		t.Errorf("错误文本里带出了 sig 的值:%s", msg)
	}
	if strings.Contains(msg, downloadURL) {
		t.Errorf("错误文本里带出了完整的 download_url:%s", msg)
	}
	if !strings.Contains(msg, "dial tcp") && !strings.Contains(msg, "connect") {
		t.Errorf("错误文本里没有诊断信息(host / dial tcp / 连接被拒):%s", msg)
	}
}
