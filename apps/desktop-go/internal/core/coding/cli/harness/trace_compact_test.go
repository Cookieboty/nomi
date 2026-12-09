package harness

import (
	"strings"
	"testing"
	"unicode/utf8"

	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestAppendPartTraceEventMergesAdjacentThinkingAndIsolatesInput(t *testing.T) {
	first := util.NewObj("type", "thinking", "text", "思", "at", float64(1000), "textAt", float64(0))
	second := util.NewObj("type", "thinking", "text", "考", "at", float64(1200))
	tool := util.NewObj("type", "tool", "name", "Read", "status", "start", "at", float64(1500))
	subA := util.NewObj("type", "thinking", "text", "a", "at", float64(1600), "parentId", "sub-1")
	subB := util.NewObj("type", "thinking", "text", "b", "at", float64(1700), "parentId", "sub-1", "endedAt", float64(1800))
	subC := util.NewObj("type", "thinking", "text", "c", "at", float64(1900), "parentId", "sub-2")
	nextSeg := util.NewObj("type", "thinking", "text", "d", "at", float64(2000), "textAt", float64(42))

	var events []*util.Obj
	for _, ev := range []*util.Obj{first, second, tool, subA, subB, subC, nextSeg} {
		events = appendPartTraceEvent(events, ev)
	}
	if len(events) != 5 {
		t.Fatalf("expected 5 merged events, got %d", len(events))
	}
	// 原始传出的 first 不应被就地修改，避免污染 eventBatcher / Emit
	if first.Get("text") != "思" {
		t.Fatalf("expected input event not mutated, got %v", first.Get("text"))
	}
	if events[0].Get("text") != "思考" || events[0].Get("at") != float64(1000) || events[0].Get("lastAt") != float64(1200) {
		t.Fatalf("unexpected merged main thinking: %v", util.Stringify(events[0]))
	}
	if hasTraceValue(events[0], "endedAt") {
		t.Fatalf("must not synthesize endedAt: %v", util.Stringify(events[0]))
	}
	if events[2].Get("text") != "ab" || events[2].Get("endedAt") != float64(1800) {
		t.Fatalf("unexpected merged sub-1 thinking: %v", util.Stringify(events[2]))
	}
	if events[3].Get("parentId") != "sub-2" || events[4].Get("textAt") != float64(42) {
		t.Fatalf("distinct parentId/textAt should remain separate")
	}
}

func TestCompactMessageListTracesCompactsMassiveFragments(t *testing.T) {
	trace := make([]any, 0, 10_002)
	for i := 0; i < 10_000; i++ {
		trace = append(trace, util.NewObj("type", "thinking", "text", "a", "at", float64(1000+i)))
	}
	trace = append(trace,
		util.NewObj("type", "tool", "name", "Bash", "status", "done", "at", float64(12_000)),
		util.NewObj("type", "thinking", "text", "x", "at", float64(13_000)),
	)
	msg := util.NewObj("id", "m1", "role", "assistant", "trace", trace)
	compactMessageListTraces([]*util.Obj{msg})

	out, ok := msg.Get("trace").([]any)
	if !ok || len(out) != 3 {
		t.Fatalf("expected 3 trace entries after compaction, got %d", len(out))
	}
	first := out[0].(*util.Obj)
	text := str(first, "text")
	if utf8.RuneCountInString(text) != maxCompactedThinkingRunes || !strings.HasPrefix(text, "aaa") {
		t.Fatalf("expected %d runes in compacted thinking, got %d", maxCompactedThinkingRunes, utf8.RuneCountInString(text))
	}
	if first.Get("at") != float64(1000) || first.Get("lastAt") != float64(10999) {
		t.Fatalf("unexpected timestamps on compacted thinking: at=%v lastAt=%v", first.Get("at"), first.Get("lastAt"))
	}
	if hasTraceValue(first, "endedAt") {
		t.Fatalf("must not synthesize endedAt during compaction")
	}
}

func TestSlimTabMessagesForDisplayTruncatesLargeFieldsWithoutMutatingSource(t *testing.T) {
	huge := strings.Repeat("x", maxDisplayToolFieldRunes+1000)
	hugePlanMD := strings.Repeat("m", maxDisplayPlanMarkdownRune+1000)
	shortEv := util.NewObj("type", "tool", "name", "Read", "input", "small.ts")
	hugeToolEv := util.NewObj("type", "tool", "name", "Bash", "input", huge, "output", huge)
	hugePlanEv := util.NewObj("type", "plan", "markdown", hugePlanMD)

	msgSmall := util.NewObj("id", "m-small", "role", "assistant", "trace", []any{shortEv})
	msgHuge := util.NewObj("id", "m-huge", "role", "assistant", "trace", []any{shortEv, hugeToolEv, hugePlanEv})

	slimmed := SlimTabMessagesForDisplay([]*util.Obj{msgSmall, msgHuge})
	if slimmed[0] != msgSmall {
		t.Fatal("expected unexceeded message pointer to be reused")
	}
	if slimmed[1] == msgHuge {
		t.Fatal("expected exceeded message to be cloned")
	}

	// 原始 hugeToolEv 和 hugePlanEv 不得被修改
	if len([]rune(str(hugeToolEv, "input"))) != maxDisplayToolFieldRunes+1000 {
		t.Fatal("original trace event input mutated")
	}
	if len([]rune(str(hugePlanEv, "markdown"))) != maxDisplayPlanMarkdownRune+1000 {
		t.Fatal("original plan event markdown mutated")
	}

	outTrace := slimmed[1].Get("trace").([]any)
	slimTool := outTrace[1].(*util.Obj)
	if len([]rune(str(slimTool, "input"))) != maxDisplayToolFieldRunes+1 || !strings.HasSuffix(str(slimTool, "input"), "…") {
		t.Fatalf("unexpected truncated tool input length: %d", len([]rune(str(slimTool, "input"))))
	}
	if len([]rune(str(slimTool, "output"))) != maxDisplayToolFieldRunes+1 || !strings.HasSuffix(str(slimTool, "output"), "…") {
		t.Fatalf("unexpected truncated tool output length: %d", len([]rune(str(slimTool, "output"))))
	}
	slimPlan := outTrace[2].(*util.Obj)
	if len([]rune(str(slimPlan, "markdown"))) != maxDisplayPlanMarkdownRune+1 || !strings.HasSuffix(str(slimPlan, "markdown"), "…") {
		t.Fatalf("unexpected truncated plan markdown length: %d", len([]rune(str(slimPlan, "markdown"))))
	}
}
