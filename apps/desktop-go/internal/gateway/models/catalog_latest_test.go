package models

import (
	"strings"
	"testing"
)

func TestLatestModelsCatalogAndThinkingProfiles(t *testing.T) {
	if CatalogVersion != "2026-12-12" {
		t.Fatalf("unexpected CatalogVersion: %q", CatalogVersion)
	}

	cases := []struct {
		id       string
		family   string
		levels   string
		defLevel string
		control  string
	}{
		{"gpt-6.3-astra", "gpt-astra", "low,medium,high,xhigh,max", "xhigh", "effort"},
		{"gpt-6.2-sol", "gpt-sol", "low,medium,high,xhigh,max", "xhigh", "effort"},
		{"gemini-4-neon", "gemini", "low,medium,high,xhigh", "high", "effort"},
		{"gemini-4-carbon", "gemini", "low,medium,high", "medium", "effort"},
		{"gemini-4-hydrogen", "gemini", "low,medium,high,xhigh", "high", "effort"},
		{"claude-fable-5-2", "claude-fable", "low,medium,high,xhigh,max", "xhigh", "adaptive"},
		{"minimax-m4", "minimax-m", "low,medium,high,xhigh,max", "xhigh", "effort"},
		{"glm-5.4", "glm", "low,high,max", "high", "effort"},
		{"qwen4-max", "qwen-max", "off,low,high,xhigh", "high", "effort"},
	}

	for _, c := range cases {
		e := CatalogEntry(c.id)
		if e == nil {
			t.Fatalf("CatalogEntry(%q) is nil", c.id)
		}
		if gotFam, _ := e.Get("family").(string); gotFam != c.family {
			t.Errorf("%s: family=%q, want %q", c.id, gotFam, c.family)
		}
		p := ProfileOf(c.id, nil)
		gotLevels := strings.Join(p.Levels, ",")
		if gotLevels != c.levels || p.Default != c.defLevel || p.Control != c.control {
			t.Errorf("%s: profile=(levels=%q def=%q ctrl=%q), want (levels=%q def=%q ctrl=%q)",
				c.id, gotLevels, p.Default, p.Control, c.levels, c.defLevel, c.control)
		}
	}
}
