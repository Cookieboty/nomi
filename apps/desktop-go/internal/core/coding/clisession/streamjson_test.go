package clisession

import (
	"context"
	"fmt"
	"os"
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

func TestRunOneShotStreamJSONHelperProcess(t *testing.T) {
	if os.Getenv("NOMI_TEST_STREAM_JSON") == "" {
		return
	}
	text := "A"
	if os.Getenv("NOMI_TEST_STREAM_JSON") == "error" {
		text = "partial"
	}
	_, _ = fmt.Fprintf(os.Stdout, `{"type":"stream_event","event":{"delta":{"type":"text_delta","text":"%s"}}}`+"\n", text)
	if os.Getenv("NOMI_TEST_STREAM_JSON") == "error" {
		_, _ = fmt.Fprintln(os.Stderr, "boom")
		os.Exit(2)
	}
	_, _ = fmt.Fprintln(os.Stdout, `{"type":"assistant","message":{"content":"AB"}}`)
	_, _ = fmt.Fprintln(os.Stdout, `{"type":"result","result":"AB"}`)
	os.Exit(0)
}

func streamJSONHelperCommand(t *testing.T, mode string) (string, []string, []string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe, []string{"-test.run=^TestRunOneShotStreamJSONHelperProcess$"}, append(os.Environ(), "NOMI_TEST_STREAM_JSON="+mode)
}

func TestRunOneShotStreamJSONDeduplicatesDeltaOverAssistantAndResult(t *testing.T) {
	var chunks []string
	command, args, env := streamJSONHelperCommand(t, "ok")
	err := RunOneShotStreamJSON(
		context.Background(),
		command,
		args,
		env,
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
	command, args, env := streamJSONHelperCommand(t, "error")
	err := RunOneShotStreamJSON(
		context.Background(),
		command,
		args,
		env,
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
