package harness

import (
	"testing"

	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestNormalizeTurnUsage(t *testing.T) {
	o := &Orchestrator{
		d: Deps{
			CostOfTokens: func(model string, in, out, cacheRead, cacheWrite float64) (float64, bool) {
				if model == "provider/deepseek-v4.1-flash" {
					return 0.78, true
				}
				return 0, false
			},
		},
	}

	// 命中本地定价的第三方模型：使用权威价格覆盖 CLI 自报的虚高 total_cost_usd
	u1 := util.NewObj("inputTokens", 500000.0, "outputTokens", 5000.0, "cacheReadTokens", 450000.0, "costUsd", 35.24)
	o.normalizeTurnUsage("claude", "provider/deepseek-v4.1-flash", u1)
	if got, _ := u1.Get("costUsd").(float64); got != 0.78 {
		t.Fatalf("expected overridden cost 0.78, got %v", got)
	}

	// 未命中本地定价的第三方非 Claude 模型：删除不可信的 costUsd，避免展示虚高假账
	u2 := util.NewObj("inputTokens", 1000.0, "outputTokens", 100.0, "costUsd", 19.8)
	o.normalizeTurnUsage("claude", "provider/unknown-custom-model", u2)
	if u2.Has("costUsd") {
		t.Fatalf("expected costUsd deleted for unpriced third-party model, got %v", u2.Get("costUsd"))
	}

	// 官方 Claude 模型未命中本地定价时，保留 CLI 原生 total_cost_usd
	u3 := util.NewObj("inputTokens", 1000.0, "outputTokens", 100.0, "costUsd", 0.05)
	o.normalizeTurnUsage("claude", "claude-sonnet-4-6", u3)
	if got, _ := u3.Get("costUsd").(float64); got != 0.05 {
		t.Fatalf("expected official claude cost 0.05 preserved, got %v", got)
	}
}
