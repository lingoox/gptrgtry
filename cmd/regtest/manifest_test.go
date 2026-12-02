package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestManifestAppendsJSONLWithoutTokens 清单是**追加**的 JSONL:
// 追加两次就有两行,每行是合法 JSON、含 email 与 device_id,
// 且**不含任何 token** —— 凭据不落盘是工具的既有立场。
func TestManifestAppendsJSONLWithoutTokens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts-test.jsonl")

	if err := appendManifest(path, manifestRecord{Email: "alice@example.com", DeviceID: "dev-1"}); err != nil {
		t.Fatalf("appendManifest() error = %v", err)
	}
	if err := appendManifest(path, manifestRecord{Email: "bob@example.com", DeviceID: "dev-2"}); err != nil {
		t.Fatalf("appendManifest() error = %v", err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("manifest has %d lines, want 2 (append, not overwrite): %q", len(lines), string(raw))
	}
	for i, line := range lines {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("line %d = %q, want valid JSON: %v", i, line, err)
		}
		if rec["email"] == nil || rec["device_id"] == nil {
			t.Errorf("line %d = %q, want it to carry both email and device_id", i, line)
		}
		for _, key := range []string{"access_token", "refresh_token", "id_token"} {
			if _, ok := rec[key]; ok {
				t.Errorf("line %d = %q, want no %q in the manifest (tokens must never hit the disk)", i, line, key)
			}
		}
	}
}

// TestManifestErrorDoesNotLeakPath 清单相关的错误文本里**不许带路径**:
// 运营爱用账号名命名文件(alice@example.com.jsonl),
// 路径进了错误文本就是凭据进了错误文本。
func TestManifestErrorDoesNotLeakPath(t *testing.T) {
	dir := t.TempDir()
	// 父目录不存在 ⇒ 打开清单文件必然失败。
	path := filepath.Join(dir, "no-such-dir", "alice@example.com.jsonl")

	err := appendManifest(path, manifestRecord{Email: "alice@example.com", DeviceID: "dev-1"})
	if err == nil {
		t.Fatal("appendManifest() error = nil, want an error for an unwritable path")
	}
	if strings.Contains(err.Error(), "alice@example.com") {
		t.Errorf("error = %q, want it to not leak the path (the path may contain an email)", err.Error())
	}
	if strings.Contains(err.Error(), dir) {
		t.Errorf("error = %q, want it to not leak the path at all", err.Error())
	}
}

// TestWriteManifestWritesOneLineWithoutTokens writeManifest 自己也要有测试 ——
// T2.4/T2.5 测的是 appendManifest,而「注册成功 ⇒ 清单里有一行」这条
// 本卡的核心交付走的是 writeManifest。
//
// 断言两半:
//   - 路径为空 ⇒ 空操作(不报错、不建文件);
//   - 路径非空 ⇒ 追加**一行**「邮箱 + 设备 id」,**不含 token**。
func TestWriteManifestWritesOneLineWithoutTokens(t *testing.T) {
	dir := t.TempDir()

	// 路径为空 ⇒ 空操作。
	o := options{email: "alice@example.com"}
	if err := writeManifest(o, "dev-1"); err != nil {
		t.Fatalf("writeManifest() error = %v, want nil when no manifest path is given", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("dir has %d entries, want none (an empty manifest path must not create a file)", len(entries))
	}

	// 路径非空 ⇒ 一行「邮箱 + 设备 id」。
	path := filepath.Join(dir, "accounts-test.jsonl")
	o.manifestPath = path
	if err := writeManifest(o, "dev-1"); err != nil {
		t.Fatalf("writeManifest() error = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("manifest has %d lines, want 1: %q", len(lines), string(raw))
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatalf("line = %q, want valid JSON: %v", lines[0], err)
	}
	if rec["email"] != "alice@example.com" {
		t.Errorf("email = %v, want %q", rec["email"], "alice@example.com")
	}
	if rec["device_id"] != "dev-1" {
		t.Errorf("device_id = %v, want %q", rec["device_id"], "dev-1")
	}
	for _, key := range []string{"access_token", "refresh_token", "id_token"} {
		if _, ok := rec[key]; ok {
			t.Errorf("line = %q, want no %q in the manifest (tokens must never hit the disk)", lines[0], key)
		}
	}
}
