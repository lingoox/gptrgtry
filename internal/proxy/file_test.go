package proxy

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFileProvider_SkipsCommentsAndBlankLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxies.txt")
	content := "# 这是注释\n" +
		"\n" +
		"http://1.2.3.4:8080\n" +
		"5.6.7.8:9000\n" +
		"not a proxy\n" +
		"http://9.9.9.9:3128\r\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("写临时文件: %v", err)
	}

	p, err := NewFileProvider(path)
	if err != nil {
		t.Fatalf("NewFileProvider 报错: %v", err)
	}
	if p.Len() != 3 {
		t.Fatalf("Len = %d, want 3", p.Len())
	}
	// 解析不了的那行必须被报出来,不能静默吞掉。
	if len(p.Problems()) != 1 {
		t.Errorf("Problems = %v, want 1 条", p.Problems())
	}

	want := []string{"http://1.2.3.4:8080", "http://5.6.7.8:9000", "http://9.9.9.9:3128"}
	for i, w := range want {
		got, err := p.Next(context.Background())
		if err != nil {
			t.Fatalf("第 %d 次 Next 报错: %v", i+1, err)
		}
		if got.URL != w {
			t.Errorf("第 %d 个 = %q, want %q", i+1, got.URL, w)
		}
	}
	// 取完一遍会从头再来(文件池是循环使用的)。
	got, err := p.Next(context.Background())
	if err != nil {
		t.Fatalf("循环取用报错: %v", err)
	}
	if got.URL != want[0] {
		t.Errorf("循环后 = %q, want %q", got.URL, want[0])
	}
}

func TestFileProvider_AllLinesBad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.txt")
	if err := os.WriteFile(path, []byte("nope\nalso-nope\n"), 0o600); err != nil {
		t.Fatalf("写临时文件: %v", err)
	}
	if _, err := NewFileProvider(path); err == nil {
		t.Fatal("全是坏行时应该报错")
	}
}

func TestFileProvider_MissingFile(t *testing.T) {
	if _, err := NewFileProvider(filepath.Join(t.TempDir(), "nope.txt")); err == nil {
		t.Fatal("文件不存在时应该报错")
	}
}
