package bots

import "testing"

func TestSafePublicEntryURL(t *testing.T) {
	tests := []struct {
		raw, want string
	}{
		{"https://Example.com/path?a=1&token=secret&view=full#fragment", "https://example.com/path?a=1&view=full"},
		{"https://example.com/?auth=1&code=2&key=3&safe=yes", "https://example.com/?safe=yes"},
		{"https://example.com/path", "https://example.com/path"},
		{"file:///tmp/private", ""},
		{"https://user:pass@example.com/private", ""},
		{"javascript:alert(1)", ""},
	}
	for _, tt := range tests {
		if got := SafePublicEntryURL(tt.raw); got != tt.want {
			t.Errorf("SafePublicEntryURL(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}
