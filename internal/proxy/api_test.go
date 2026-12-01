package proxy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAPIProvider_JSONWithPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("authorization"); got != "Bearer secret-token" {
			t.Errorf("authorization = %q, want %q", got, "Bearer secret-token")
		}
		fmt.Fprint(w, `{"code":0,"data":{"list":[
			{"host":"1.2.3.4","port":8080,"username":"u1","password":"p1"},
			{"host":"5.6.7.8","port":9000}
		]}}`)
	}))
	defer srv.Close()

	p, err := NewAPIProvider(APIConfig{
		Endpoint: srv.URL,
		Token:    "secret-token",
		JSONPath: "data.list",
	})
	if err != nil {
		t.Fatalf("NewAPIProvider 报错: %v", err)
	}
	first, err := p.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if first.URL != "http://u1:p1@1.2.3.4:8080" {
		t.Errorf("第一个 = %q, want %q", first.URL, "http://u1:p1@1.2.3.4:8080")
	}
	second, err := p.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if second.URL != "http://5.6.7.8:9000" {
		t.Errorf("第二个 = %q, want %q", second.URL, "http://5.6.7.8:9000")
	}
}

func TestAPIProvider_JSONRootArray(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `["http://1.2.3.4:8080","5.6.7.8:9000"]`)
	}))
	defer srv.Close()

	p, err := NewAPIProvider(APIConfig{Endpoint: srv.URL})
	if err != nil {
		t.Fatalf("NewAPIProvider 报错: %v", err)
	}
	got, err := p.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if got.URL != "http://1.2.3.4:8080" {
		t.Errorf("第一个 = %q", got.URL)
	}
	got, err = p.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if got.URL != "http://5.6.7.8:9000" {
		t.Errorf("第二个 = %q", got.URL)
	}
}

func TestAPIProvider_CustomFieldsAndTemplate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"result":{"proxies":[{"ip":"1.2.3.4","port":8080,"u":"bob","p":"secret"}]}}`)
	}))
	defer srv.Close()

	p, err := NewAPIProvider(APIConfig{
		Endpoint: srv.URL,
		JSONPath: "result.proxies",
		Fields:   Fields{Host: "ip", Port: "port", User: "u", Pass: "p"},
		Template: "socks5://{user}:{pass}@{host}:{port}",
	})
	if err != nil {
		t.Fatalf("NewAPIProvider 报错: %v", err)
	}
	got, err := p.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if got.URL != "socks5://bob:secret@1.2.3.4:8080" {
		t.Errorf("= %q, want %q", got.URL, "socks5://bob:secret@1.2.3.4:8080")
	}
}

func TestAPIProvider_TextFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "http://1.2.3.4:8080\n5.6.7.8:9000\n")
	}))
	defer srv.Close()

	p, err := NewAPIProvider(APIConfig{Endpoint: srv.URL, Format: "text"})
	if err != nil {
		t.Fatalf("NewAPIProvider 报错: %v", err)
	}
	got, err := p.Next(context.Background())
	if err != nil {
		t.Fatalf("Next 报错: %v", err)
	}
	if got.URL != "http://1.2.3.4:8080" {
		t.Errorf("第一个 = %q", got.URL)
	}
}

func TestAPIProvider_BadStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		fmt.Fprint(w, "boom")
	}))
	defer srv.Close()

	p, err := NewAPIProvider(APIConfig{Endpoint: srv.URL})
	if err != nil {
		t.Fatalf("NewAPIProvider 报错: %v", err)
	}
	if _, err := p.Next(context.Background()); err == nil {
		t.Fatal("500 应该报错")
	}
}

func TestAPIProvider_MissingPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":{}}`)
	}))
	defer srv.Close()

	p, err := NewAPIProvider(APIConfig{Endpoint: srv.URL, JSONPath: "data.list"})
	if err != nil {
		t.Fatalf("NewAPIProvider 报错: %v", err)
	}
	if _, err := p.Next(context.Background()); err == nil {
		t.Fatal("路径不存在应该报错")
	}
}

// TestAPIProvider_UnusableEntriesAreReported 一条都拼不出来时要报错并说清原因。
//
// 之前这种情况是静默丢弃:用户看到的是「代理池: 0 条」,
// 完全看不出是字段名配错了、还是服务端真的返回了空列表。
func TestAPIProvider_UnusableEntriesAreReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"code":0,"data":{"list":[{"ip":"1.2.3.4"},{"ip":"5.6.7.8"}]}}`)
	}))
	defer srv.Close()

	p, err := NewAPIProvider(APIConfig{Endpoint: srv.URL, JSONPath: "data.list"})
	if err != nil {
		t.Fatalf("NewAPIProvider 报错: %v", err)
	}
	if _, err := p.Entries(context.Background()); err == nil {
		t.Fatal("一条都拼不出来应该报错")
	}
	if len(p.Problems()) == 0 {
		t.Fatal("Problems() 应该有每一条为什么拼不出来")
	}
	if !strings.Contains(p.Problems()[0], "host/port") {
		t.Errorf("问题说明 = %q, want 提到缺 host/port", p.Problems()[0])
	}
}

// TestAPIProvider_FullURLWinsOverTemplate 服务端直接给整条 URL 时不用拼。
//
// 用户按文档配了 -proxy-api-template,服务端返回的却是 {"proxy":"socks5://..."} ——
// 这时必须用服务端给的那条,不能拿空字段去套模板(套出来是 "socks5://:@:" )。
func TestAPIProvider_FullURLWinsOverTemplate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"list":[{"proxy":"socks5://1.2.3.4:1080"}]}`)
	}))
	defer srv.Close()

	p, err := NewAPIProvider(APIConfig{
		Endpoint: srv.URL,
		JSONPath: "list",
		Template: "http://{user}:{pass}@{host}:{port}",
	})
	if err != nil {
		t.Fatalf("NewAPIProvider 报错: %v", err)
	}
	entries, err := p.Entries(context.Background())
	if err != nil {
		t.Fatalf("Entries 报错: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d 条, want 1", len(entries))
	}
	if entries[0].URL != "socks5://1.2.3.4:1080" {
		t.Errorf("URL = %q, want %q", entries[0].URL, "socks5://1.2.3.4:1080")
	}
}
