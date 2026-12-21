package clisession

import (
	"context"
	"testing"
	"time"
)

func TestParseStreamJSONLine(t *testing.T) {
	kind, txt := ParseStreamJSONLine(`{"type":"stream_event","event":{"delta":{"type":"text_delta","text":"hi "}}}`)
	if kind != "delta" || txt != "hi " {
		t.Fatalf("delta = (%q, %q)", kind, txt)
	}
	kind, txt = ParseStreamJSONLine(`{"type":"assistant","message":{"content":[{"type":"text","text":"hello"},{"type":"tool_use","text":"skip"}]}}`)
	if kind != "assistant" || txt != "hello" {
		t.Fatalf("assistant = (%q, %q)", kind, txt)
	}
	kind, txt = ParseStreamJSONLine(`{"type":"result","result":"final"}`)
	if kind != "result" || txt != "final" {
		t.Fatalf("result = (%q, %q)", kind, txt)
	}
	if k, s := ParseStreamJSONLine("not json"); k != "" || s != "" {
		t.Fatalf("non-json = (%q, %q)", k, s)
	}
}

func TestRunOneShotStreamJSONDeduplicatesDeltaOverAssistantAndResult(t *testing.T) {
	var chunks []string
	err := RunOneShotStreamJSON(
		context.Background(),
		"/bin/sh",
		[]string{"-c", `cat >/dev/null; printf '%s\n' '{"type":"stream_event","event":{"delta":{"type":"text_delta","text":"A"}}}' '{"type":"assistant","message":{"content":"AB"}}' '{"type":"result","result":"AB"}'`},
		nil,
		t.TempDir(),
		"ping",
		5*time.Second,
		func(s string) { chunks = append(chunks, s) },
	)
	if err != nil {
		t.Fatalf("RunOneShotStreamJSON failed: %v", err)
	}
	if len(chunks) != 1 || chunks[0] != "A" {
		t.Fatalf("chunks = %v, want [A]", chunks)
	}
}

func TestRunOneShotStreamJSONReturnsErrorAfterPartialDelta(t *testing.T) {
	var chunks []string
	err := RunOneShotStreamJSON(
		context.Background(),
		"/bin/sh",
		[]string{"-c", `cat >/dev/null; printf '%s\n' '{"type":"stream_event","event":{"delta":{"type":"text_delta","text":"partial"}}}'; echo 'boom' >&2; exit 2`},
		nil,
		t.TempDir(),
		"ping",
		5*time.Second,
		func(s string) { chunks = append(chunks, s) },
	)
	if err == nil {
		t.Fatalf("expected error when subprocess exits non-zero after partial output")
	}
	if len(chunks) != 1 || chunks[0] != "partial" {
		t.Fatalf("chunks = %v, want [partial]", chunks)
	}
}
