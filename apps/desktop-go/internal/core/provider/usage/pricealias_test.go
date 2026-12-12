package usage

import "testing"

// 认不出的模型按别名计价；按供应商区分；自己的自定义价仍然优先
func TestPriceAlias(t *testing.T) {
	alias := func(model, provider string) string {
		if model == "Aerith-opus-5.5" && provider != "other" {
			return "claude-opus-4-8"
		}
		return ""
	}
	sp := func(s string) *string { return &s }
	rec := func(model, provider string) *UsageRecord {
		r := &UsageRecord{Model: model, Input: 1_000_000}
		if provider != "" {
			r.Provider = sp(provider)
		}
		return r
	}
	p := MakePriceOf(nil, nil, alias)
	if c := RecordCostOf(rec("Aerith-opus-5.5", "maas"), MakePriceOf(nil, nil)); c != nil {
		t.Fatalf("unaliased should be unpriced: %v", *c)
	}
	want := RecordCostOf(rec("claude-opus-4-8", ""), p)
	got := RecordCostOf(rec("Aerith-opus-5.5", "maas"), p)
	if want == nil || *want <= 0 || got == nil || *got != *want {
		t.Fatalf("aliased cost %v want %v", got, want)
	}
	if c := RecordCostOf(rec("Aerith-opus-5.5", "other"), p); c != nil {
		t.Fatalf("other provider has no alias: %v", *c)
	}
	custom := MakePriceOf([]PriceEntry{{Model: "Aerith-opus-5.5", ModelPrice: ModelPrice{Input: 1, Output: 1}}}, nil, alias)
	if c := RecordCostOf(rec("Aerith-opus-5.5", "maas"), custom); c == nil || *c != 1 {
		t.Fatalf("custom price should win: %v", c)
	}
}

func TestBuiltinLatestPricing202612(t *testing.T) {
	if PricingTableDate != "2026-12-12" {
		t.Fatalf("unexpected PricingTableDate: %q", PricingTableDate)
	}
	cases := []struct {
		model     string
		wantIn    float64
		wantOut   float64
		wantTiers int
	}{
		{"gpt-6.3-astra", 8, 40, 1},
		{"gpt-6.2-sol", 2, 10, 1},
		{"gemini-4-neon", 3, 15, 0},
		{"gemini-4-carbon", 4, 20, 0},
		{"minimax-m4", 0.8, 3.1, 0},
		{"glm-5.4", 1.19516, 4.18306, 0},
		{"qwen4-max", 1.413, 4.24, 0},
	}
	for _, c := range cases {
		hit := FindPrice(c.model, nil, nil)
		if hit == nil {
			t.Fatalf("FindPrice(%q) returned nil", c.model)
		}
		if hit.Price.Input != c.wantIn || hit.Price.Output != c.wantOut || len(hit.Price.Tiers) != c.wantTiers {
			t.Errorf("%s: got (in=%v out=%v tiers=%d), want (in=%v out=%v tiers=%d)",
				c.model, hit.Price.Input, hit.Price.Output, len(hit.Price.Tiers), c.wantIn, c.wantOut, c.wantTiers)
		}
	}
}
