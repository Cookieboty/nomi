package customagents

import "testing"

func TestResolveFallbackChainID(t *testing.T) {
	cases := []struct {
		in         string
		wantProv   string
		wantModel  string
		wantOK     bool
	}{
		{"openai/gpt-4o-mini", "openai", "gpt-4o-mini", true},
		{"  acme/cool-model  ", "acme", "cool-model", true},
		{"missing-chain", "", "", false},
		{"/no-provider", "", "", false},
		{"provider-only/", "", "", false},
		{"", "", "", false},
		{"a/b/c", "a", "b/c", true},
	}
	for _, c := range cases {
		p, m, ok := ResolveFallbackChainID(c.in)
		if ok != c.wantOK || p != c.wantProv || m != c.wantModel {
			t.Fatalf("ResolveFallbackChainID(%q) = (%q,%q,%v), want (%q,%q,%v)", c.in, p, m, ok, c.wantProv, c.wantModel, c.wantOK)
		}
	}
}
