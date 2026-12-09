package hooks

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHooksDeclarativeChainHTTPAndWasm(t *testing.T) {
	dir := t.TempDir()
	svc := New(dir, nil)

	// Priority 10: prepend marker
	_, err := svc.Save(HookRule{
		ID:       "tag-prompt",
		Name:     "Tag Prompt",
		Enabled:  true,
		Event:    "prompt:beforeBuild",
		Runtime:  RuntimeDeclarative,
		Priority: 10,
		Action:   ActionPrepend,
		Value:    "[TAG] ",
	})
	if err != nil {
		t.Fatalf("Save tag-prompt failed: %v", err)
	}

	// Priority 20: block banned keyword
	_, err = svc.Save(HookRule{
		ID:       "block-secret",
		Name:     "Block Secret",
		Enabled:  true,
		Event:    "prompt:beforeBuild",
		Runtime:  RuntimeDeclarative,
		Priority: 20,
		Pattern:  `TOPSECRET`,
		Action:   ActionBlock,
		Value:    "secret leakage denied",
	})
	if err != nil {
		t.Fatalf("Save block-secret failed: %v", err)
	}

	traceOK := svc.Dispatch(context.Background(), DispatchInput{
		Event:   "prompt:beforeBuild",
		Payload: map[string]string{"text": "hello world"},
	})
	if traceOK.Blocked || traceOK.Payload["text"] != "[TAG] hello world" || len(traceOK.Steps) != 2 {
		t.Fatalf("unexpected non-blocking trace: %+v", traceOK)
	}
	if traceOK.Steps[0].Status != "applied" || traceOK.Steps[1].Status != "skipped" {
		t.Fatalf("unexpected step statuses: %+v", traceOK.Steps)
	}

	traceBlocked := svc.Dispatch(context.Background(), DispatchInput{
		Event:   "prompt:beforeBuild",
		Payload: map[string]string{"text": "TOPSECRET key"},
	})
	if !traceBlocked.Blocked || traceBlocked.BlockReason != "secret leakage denied" {
		t.Fatalf("expected blocked trace, got %+v", traceBlocked)
	}

	// HTTP runtime + loopback check
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	_, err = svc.Save(HookRule{
		ID:       "http-blocked",
		Name:     "HTTP Blocked",
		Enabled:  true,
		Event:    "turn:finished",
		Runtime:  RuntimeHTTP,
		Priority: 5,
		Endpoint: srv.URL,
	})
	if err != nil {
		t.Fatalf("Save http-blocked failed: %v", err)
	}
	_, err = svc.Save(HookRule{
		ID:            "http-allowed",
		Name:          "HTTP Allowed",
		Enabled:       true,
		Event:         "turn:finished",
		Runtime:       RuntimeHTTP,
		Priority:      10,
		Endpoint:      srv.URL,
		AllowLoopback: true,
	})
	if err != nil {
		t.Fatalf("Save http-allowed failed: %v", err)
	}
	turnTrace := svc.Dispatch(context.Background(), DispatchInput{
		Event:   "turn:finished",
		Payload: map[string]string{"summary": "done"},
	})
	if len(turnTrace.Steps) != 2 || turnTrace.Steps[0].Status != "error" || turnTrace.Steps[1].Status != "applied" || calls != 1 {
		t.Fatalf("unexpected HTTP dispatch trace (calls=%d): %+v", calls, turnTrace)
	}

	// WASM header check + invoker
	wasmFile := filepath.Join(t.TempDir(), "hook.wasm")
	if err := os.WriteFile(wasmFile, []byte("\x00asm\x01\x00\x00\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Save(HookRule{
		ID:        "wasm-check",
		Name:      "Wasm Check",
		Enabled:   true,
		Event:     "schedule:tick",
		Runtime:   RuntimeWasm,
		WasmEntry: wasmFile,
	})
	if err != nil {
		t.Fatalf("Save wasm hook failed: %v", err)
	}
	wasmTrace := svc.Dispatch(context.Background(), DispatchInput{Event: "schedule:tick"})
	if len(wasmTrace.Steps) != 1 || wasmTrace.Steps[0].Status != "applied" || !strings.Contains(wasmTrace.Steps[0].Output, "verified") {
		t.Fatalf("unexpected wasm trace: %+v", wasmTrace)
	}

	// Plugin-managed hook protection
	svc.SetPluginHooks([]HookRule{
		{
			ID:      "plugin-hook",
			Name:    "Plugin Hook",
			Source:  "plugin:acme.hook",
			Enabled: true,
			Event:   "file:changed",
			Runtime: RuntimeDeclarative,
			Action:  ActionLog,
			Value:   "seen",
		},
	})
	if err := svc.Delete("plugin-hook"); !errors.Is(err, ErrPluginManaged) {
		t.Fatalf("expected ErrPluginManaged, got %v", err)
	}
}
