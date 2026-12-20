package hostadapter

import (
	"encoding/json"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
)

func categoryTotals(t *testing.T, ctx mobilecp.SessionContext) map[string]int64 {
	t.Helper()
	got := map[string]int64{}
	var sum int64
	for _, c := range ctx.Categories {
		got[c.Key] += c.Tokens
		sum += c.Tokens
	}
	if sum != ctx.UsedTokens {
		t.Fatalf("category sum %d differs from total: %+v", sum, ctx)
	}
	return got
}

func TestMobilecpSessionContextAttribution(t *testing.T) {
	msg := parseConvJSONContextMsg(json.RawMessage(`{"role":"assistant","runtimeBackend":"codex","content":"ok","usage":{"contextTokens":103730,"inputTokens":2215123,"cacheReadTokens":1227915},"trace":[{"type":"tool","name":"run","status":"done","input":"abcd","output":"truncated","outputTokenEstimate":28757}]}`))
	ctx := buildSessionContextResult([]parsedContextMsg{msg}, buildContextParams{backend: "codex"})
	got := categoryTotals(t, ctx)
	if got["system"] != 0 || got["tools"] != 28759 || got["unclassified"] != 74970 || ctx.CacheHitPct == nil || *ctx.CacheHitPct != 55 {
		t.Fatalf("unexpected attribution: %+v", ctx)
	}
	split := parseConvJSONContextMsg(json.RawMessage(`{"trace":[{"type":"tool","name":"run","id":"x","status":"start","input":"abcd"},{"type":"tool","name":"run","id":"x","status":"done","input":"abcd","output":"done"}]}`))
	if split.traceCounts.tools != 3 {
		t.Fatalf("split tool counted twice: %+v", split)
	}
}

func TestMobilecpSessionContextKnownBreakdown(t *testing.T) {
	msg := parseConvJSONContextMsg(json.RawMessage(`{"role":"assistant","runtimeBackend":"api","usage":{"contextTokens":100,"inputTokens":1000,"cacheReadTokens":900,"cacheWriteTokens":50,"breakdown":{"system":40,"memory":10,"toolDefs":20,"user":15,"assistant":15}}}`))
	next := parseConvJSONContextMsg(json.RawMessage(`{"role":"user","content":[{"type":"text","text":"继续"},{"type":"image","text":"ignore"}]}`))
	ctx := buildSessionContextResult([]parsedContextMsg{msg, next}, buildContextParams{backend: "nomi"})
	got := categoryTotals(t, ctx)
	if ctx.UsedTokens != 102 || got["systemPrompt"] != 40 || got["memory"] != 10 || got["user"] != 17 || ctx.CacheHitPct == nil || *ctx.CacheHitPct != 90 {
		t.Fatalf("unexpected breakdown: %+v", ctx)
	}
	record := buildSessionContextResult(nil, buildContextParams{backend: "claude", liveCtxTokens: 100, recordBreakdown: map[string]int64{"unclassified": 95, "user": 5}})
	if categoryTotals(t, record)["unclassified"] != 95 {
		t.Fatalf("lost CLI breakdown: %+v", record)
	}
}

func TestMobilecpSessionContextResetAndSwitch(t *testing.T) {
	old := parsedContextMsg{role: "assistant", backend: "codex", text: "old", hasUsage: true, ctxTokens: 50000}
	reset := parseConvJSONContextMsg(json.RawMessage(`{"role":"assistant","usage":{"contextTokens":0}}`))
	for _, ctx := range []mobilecp.SessionContext{
		buildSessionContextResult([]parsedContextMsg{old, reset}, buildContextParams{backend: "codex"}),
		buildSessionContextResult([]parsedContextMsg{old}, buildContextParams{backend: "codex", liveReset: true}),
		buildSessionContextResult([]parsedContextMsg{old}, buildContextParams{backend: "claude"}),
	} {
		if ctx.UsedTokens != 1 || ctx.Basis != "estimate" {
			t.Fatalf("reused stale context: %+v", ctx)
		}
	}
	ctx := buildSessionContextResult([]parsedContextMsg{old, {role: "user", text: "12345678"}, {role: "assistant", text: "ok", traceCounts: ctxCounts{tools: 3}}}, buildContextParams{liveCtxTokens: 3})
	if categoryTotals(t, ctx)["user"] != 0 {
		t.Fatalf("exceeded compressed budget: %+v", ctx)
	}
}
