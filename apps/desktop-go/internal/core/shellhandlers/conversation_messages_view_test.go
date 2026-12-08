package shellhandlers

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestSlimMessageForDisplayDropsStepsAndTruncatesTrace(t *testing.T) {
	raw := json.RawMessage(`{"id":"a","role":"assistant","content":"hi","steps":"[{\"huge\":true}]","trace":[{"type":"tool","input":"` + strings.Repeat("x", 3000) + `","output":"ok"}]}`)
	out := slimMessageForDisplay(raw)
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["steps"]; ok {
		t.Fatalf("steps should be stripped for display: %s", out)
	}
	var trace []map[string]any
	if err := json.Unmarshal(obj["trace"], &trace); err != nil {
		t.Fatal(err)
	}
	in, _ := trace[0]["input"].(string)
	if len([]rune(in)) > displayTraceFieldMax+1 {
		t.Fatalf("input not truncated: %d runes", len([]rune(in)))
	}
	if !strings.HasSuffix(in, "…") {
		t.Fatalf("expected ellipsis suffix, got %q", in[len(in)-3:])
	}
}

func TestSlimMessagesForViewFullPassthrough(t *testing.T) {
	raw := []json.RawMessage{json.RawMessage(`{"id":"a","steps":"keep"}`)}
	out := slimMessagesForView(raw, "full")
	if string(out[0]) != string(raw[0]) {
		t.Fatalf("full view should pass through")
	}
}

func TestSlimMessagesForViewFullPrunesStepsBeforeLastValidCompaction(t *testing.T) {
	raw := []json.RawMessage{
		json.RawMessage(`{"id":"a1","role":"assistant","content":"old","steps":"old-steps"}`),
		json.RawMessage(`{"id":"c1","role":"assistant","origin":"compaction","content":"summary ok"}`),
		json.RawMessage(`{"id":"c2","role":"assistant","origin":"compaction","content":"","error":"failed"}`),
		json.RawMessage(`{"id":"a2","role":"assistant","content":"new","steps":"keep-steps"}`),
	}
	out := slimMessagesForView(raw, "full")
	if strings.Contains(string(out[0]), `"steps"`) {
		t.Fatalf("expected steps before last valid compaction to be pruned, got %s", out[0])
	}
	if !strings.Contains(string(out[3]), `"steps":"keep-steps"`) {
		t.Fatalf("expected steps after last valid compaction to remain, got %s", out[3])
	}
}

func TestFitMessageBytesDropsFromHead(t *testing.T) {
	msgs := []json.RawMessage{
		json.RawMessage(`{"id":"1","content":"` + strings.Repeat("a", 100) + `"}`),
		json.RawMessage(`{"id":"2","content":"` + strings.Repeat("b", 100) + `"}`),
		json.RawMessage(`{"id":"3","content":"c"}`),
	}
	out, dropped, truncated := fitMessageBytes(msgs, 80)
	if !truncated {
		t.Fatal("expected truncated")
	}
	if dropped < 1 {
		t.Fatalf("expected dropped>=1, got %d", dropped)
	}
	if len(out) == 0 {
		t.Fatal("expected at least one message")
	}
	if messageBytes(out) > 80 && len(out) > 1 {
		t.Fatalf("still over budget: %d bytes, %d msgs", messageBytes(out), len(out))
	}
	// last message should survive
	if !strings.Contains(string(out[len(out)-1]), `"id":"3"`) {
		t.Fatalf("tail should remain: %s", out[len(out)-1])
	}
}

func TestFitMessageBytesNoopWhenUnderBudget(t *testing.T) {
	msgs := []json.RawMessage{json.RawMessage(`{"id":"1"}`)}
	out, dropped, truncated := fitMessageBytes(msgs, 10_000)
	if truncated || dropped != 0 || len(out) != 1 {
		t.Fatalf("unexpected: trunc=%v dropped=%d len=%d", truncated, dropped, len(out))
	}
}

func TestFitMessageBytesSingleOversizeDoesNotTruncate(t *testing.T) {
	msgs := []json.RawMessage{json.RawMessage(`{"id":"1","content":"` + strings.Repeat("a", 500) + `"}`)}
	out, dropped, truncated := fitMessageBytes(msgs, 80)
	if truncated || dropped != 0 || len(out) != 1 {
		t.Fatalf("single oversize message should remain without truncated/dropped: trunc=%v dropped=%d len=%d", truncated, dropped, len(out))
	}
}

func TestSlimMessagesForViewMergesAdjacentThinkingFragments(t *testing.T) {
	var trace []map[string]any
	for i := 0; i < 50_000; i++ {
		ev := map[string]any{
			"type": "thinking",
			"text": "思",
			"at":   1000 + i,
		}
		if i%2 == 0 {
			ev["textAt"] = 0
		}
		trace = append(trace, ev)
	}
	trace = append(trace,
		map[string]any{"type": "tool", "name": "Read", "status": "done", "at": 60_000},
		map[string]any{"type": "thinking", "text": "a", "at": 61_000, "parentId": "sub-1", "textAt": 0},
		map[string]any{"type": "thinking", "text": "b", "at": 61_500, "parentId": "sub-1", "textAt": 0, "endedAt": 61_800},
		map[string]any{"type": "thinking", "text": "c", "at": 62_000, "parentId": "sub-2", "textAt": 0},
		map[string]any{"type": "thinking", "text": "d", "at": 62_500, "textAt": 12},
	)
	msgBytes, err := json.Marshal(map[string]any{
		"id":      "m1",
		"role":    "assistant",
		"content": "ok",
		"trace":   trace,
	})
	if err != nil {
		t.Fatal(err)
	}

	out := slimMessagesForView([]json.RawMessage{msgBytes}, "display")
	if len(out) != 1 {
		t.Fatalf("expected 1 message, got %d", len(out))
	}
	var parsed struct {
		Trace []map[string]any `json:"trace"`
	}
	if err := json.Unmarshal(out[0], &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Trace) != 5 {
		t.Fatalf("expected 5 merged trace events, got %d: %+v", len(parsed.Trace), parsed.Trace)
	}

	first := parsed.Trace[0]
	if first["type"] != "thinking" {
		t.Fatalf("expected first event thinking, got %v", first["type"])
	}
	if got := len([]rune(first["text"].(string))); got != displayTraceFieldMax+1 {
		t.Fatalf("expected merged text truncated to %d runes, got %d", displayTraceFieldMax+1, got)
	}
	if first["at"] != float64(1000) {
		t.Fatalf("expected first at=1000, got %v", first["at"])
	}
	if first["lastAt"] != float64(50999) {
		t.Fatalf("expected lastAt=50999, got %v", first["lastAt"])
	}
	if _, hasEnded := first["endedAt"]; hasEnded {
		t.Fatalf("must not synthesize endedAt when fragments did not carry it: %+v", first)
	}

	sub1 := parsed.Trace[2]
	if sub1["text"] != "ab" || sub1["at"] != float64(61_000) || sub1["endedAt"] != float64(61_800) {
		t.Fatalf("unexpected sub-1 merged event: %+v", sub1)
	}
	if parsed.Trace[3]["parentId"] != "sub-2" || parsed.Trace[4]["text"] != "d" {
		t.Fatalf("distinct parentId or textAt should not merge: %+v", parsed.Trace)
	}
	if len(out[0]) >= 32_768 {
		t.Fatalf("expected compact payload, got %d bytes", len(out[0]))
	}
}

func TestSlimMessagesForViewCapsTraceEventsKeepingTail(t *testing.T) {
	trace := make([]map[string]any, 0, 2500)
	for i := 0; i < 2500; i++ {
		trace = append(trace, map[string]any{
			"type":   "tool",
			"id":     fmt.Sprintf("call-%d", i),
			"name":   "Read",
			"status": "done",
			"at":     1000 + i,
		})
	}
	raw, err := json.Marshal(map[string]any{
		"id":      "m-many",
		"role":    "assistant",
		"content": "done",
		"trace":   trace,
	})
	if err != nil {
		t.Fatal(err)
	}

	disp := slimMessagesForView([]json.RawMessage{raw}, "display")
	var dispParsed struct {
		Trace []map[string]any `json:"trace"`
	}
	if err := json.Unmarshal(disp[0], &dispParsed); err != nil {
		t.Fatal(err)
	}
	if len(dispParsed.Trace) != displayMaxTraceEvents {
		t.Fatalf("expected display trace capped at %d, got %d", displayMaxTraceEvents, len(dispParsed.Trace))
	}
	if dispParsed.Trace[0]["id"] != "call-1500" || dispParsed.Trace[len(dispParsed.Trace)-1]["id"] != "call-2499" {
		t.Fatalf("expected tail preserved, got first=%v last=%v", dispParsed.Trace[0]["id"], dispParsed.Trace[len(dispParsed.Trace)-1]["id"])
	}

	full := slimMessagesForView([]json.RawMessage{raw}, "full")
	var fullParsed struct {
		Trace []map[string]any `json:"trace"`
	}
	if err := json.Unmarshal(full[0], &fullParsed); err != nil {
		t.Fatal(err)
	}
	if len(fullParsed.Trace) != 2500 {
		t.Fatalf("expected full view to preserve all 2500 events, got %d", len(fullParsed.Trace))
	}
}
