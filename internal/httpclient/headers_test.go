package httpclient

import "testing"

func TestAuroraHeadersSet(t *testing.T) {
	h := AuroraHeaders{}
	h.Set("User-Agent", "x")
	h.Set("User-Agent", "y")
	if got := h["User-Agent"]; got != "y" {
		t.Fatalf("User-Agent = %q, want %q", got, "y")
	}
}
