package shellhandlers

import (
	"encoding/json"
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
