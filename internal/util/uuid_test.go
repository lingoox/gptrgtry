package util

import (
	"regexp"
	"testing"
)

// uuidV4Pattern 是 v4 UUID 的标准格式:8-4-4-4-12 的小写十六进制。
var uuidV4Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// TestNewUUID_Format 生成的必须是合法的 v4 UUID。
func TestNewUUID_Format(t *testing.T) {
	for i := 0; i < 100; i++ {
		got := NewUUID()
		if got == "" {
			t.Fatal("NewUUID() returned empty string")
		}
		if !uuidV4Pattern.MatchString(got) {
			t.Fatalf("NewUUID() = %q, want v4 format", got)
		}
	}
}

// TestNewUUID_Unique 两次调用不能撞车。
func TestNewUUID_Unique(t *testing.T) {
	seen := make(map[string]bool, 1000)
	for i := 0; i < 1000; i++ {
		got := NewUUID()
		if seen[got] {
			t.Fatalf("NewUUID() returned a duplicate: %q", got)
		}
		seen[got] = true
	}
}
