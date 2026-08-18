package util

import (
	"strings"
	"testing"
)

func TestRandomUserAgent(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 200; i++ {
		ua := RandomUserAgent()
		if strings.TrimSpace(ua) == "" {
			t.Fatalf("empty UA at iter %d", i)
		}
		if !strings.HasPrefix(ua, "Mozilla/5.0") {
			t.Errorf("UA does not start with Mozilla/5.0: %s", ua)
		}
		seen[ua] = true
	}
	// 上游 2026-06 重构后 userAgentSpecs 仅保留单个 Chrome/148 模板（生产走 FixedUserAgent），
	// 200 次必然产出同一条 UA —— 断言恰好 1 条，验证版本替换未退化。
	if len(seen) != 1 {
		t.Errorf("expected exactly 1 distinct UA in 200 draws, got %d", len(seen))
	}
}
