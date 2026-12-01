package proxy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateFile_RoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "used-ips.txt")

	// 文件不存在不算错:第一次用池子时本来就没有记录。
	got, err := LoadUsedIPs(path)
	if err != nil {
		t.Fatalf("LoadUsedIPs 报错: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("空记录 = %v, want 空", got)
	}

	if err := SaveUsedIPs(path, []string{"1.1.1.1", "2.2.2.2"}); err != nil {
		t.Fatalf("SaveUsedIPs 报错: %v", err)
	}
	got, err = LoadUsedIPs(path)
	if err != nil {
		t.Fatalf("LoadUsedIPs 报错: %v", err)
	}
	if !got["1.1.1.1"] || !got["2.2.2.2"] {
		t.Errorf("读回来 = %v", got)
	}

	// 重复写同一个 IP 不该产生重复行。
	if err := SaveUsedIPs(path, []string{"1.1.1.1", "3.3.3.3"}); err != nil {
		t.Fatalf("SaveUsedIPs 报错: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读文件: %v", err)
	}
	lines := 0
	for _, l := range splitLines(string(raw)) {
		if l != "" {
			lines++
		}
	}
	if lines != 3 {
		t.Errorf("记录文件有 %d 行, want 3:\n%s", lines, raw)
	}
}

func TestStateFile_EmptyPath(t *testing.T) {
	got, err := LoadUsedIPs("")
	if err != nil {
		t.Fatalf("LoadUsedIPs 报错: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("空路径应该返回空集合, got %v", got)
	}
	if err := SaveUsedIPs("", []string{"1.1.1.1"}); err != nil {
		t.Fatalf("SaveUsedIPs 空路径报错: %v", err)
	}
}

// splitLines 把内容按行拆开。
func splitLines(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	out = append(out, cur)
	return out
}
