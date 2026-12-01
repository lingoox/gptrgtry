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

func TestDownloadAsset_URLError(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"not found"}`))
	}))
	_, err := c.downloadAsset(context.Background(), "conv-1", assetPointer{Scheme: "file-service", ID: "file_x"})
	if err == nil {
		t.Fatal("404 应该报错")
	}
	if strings.Contains(err.Error(), "Bearer") {
		t.Error("错误信息里不能出现凭据")
	}
}
