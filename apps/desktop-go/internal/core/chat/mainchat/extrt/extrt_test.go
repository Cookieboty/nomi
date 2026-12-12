package extrt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
)

func TestExtrtHelperProcess(t *testing.T) {
	switch os.Getenv("GO_WANT_EXTRT_HELPER") {
	case "exec":
		_, _ = fmt.Fprint(os.Stdout, "hello-ext")
		os.Exit(0)
	case "stream-json":
		if p := os.Getenv("EXTRT_STDIN_FILE"); p != "" {
			data, _ := io.ReadAll(os.Stdin)
			_ = os.WriteFile(p, data, 0o600)
		}
		_, _ = fmt.Fprintln(os.Stdout, `{"type":"stream_event","event":{"delta":{"type":"text_delta","text":"hel"}}}`)
		_, _ = fmt.Fprintln(os.Stdout, `{"type":"stream_event","event":{"delta":{"type":"text_delta","text":"lo"}}}`)
		_, _ = fmt.Fprintln(os.Stdout, `{"type":"assistant","message":{"content":[{"type":"text","text":"hello"}]}}`)
		_, _ = fmt.Fprintln(os.Stdout, `{"type":"result","result":"hello"}`)
		os.Exit(0)
	}
}

func TestBackendIDHelpers(t *testing.T) {
	if got := BackendID("My.Driver"); got != "ext.my.driver" {
		t.Fatalf("BackendID = %q", got)
	}
	id, ok := ParseDriverID("ext.my.driver")
	if !ok || id != "my.driver" {
		t.Fatalf("ParseDriverID = %q %v", id, ok)
	}
	if IsExternalBackend("claude") {
		t.Fatal("claude should not be external")
	}
}

func TestChoiceReadyAndUnsupported(t *testing.T) {
	ready := Choice(extagents.ExternalAgentDriver{
		ID: "echo", Name: "Echo", Enabled: true, Protocol: extagents.ProtocolExec, Command: os.Args[0],
	}, true)
	if ready.Status != "ready" || ready.ID != "ext.echo" {
		t.Fatalf("exec choice = %+v", ready)
	}
	streamJSON := Choice(extagents.ExternalAgentDriver{
		ID: "sj", Name: "SJ", Enabled: true, Protocol: extagents.ProtocolStreamJSON, Command: os.Args[0],
	}, true)
	if !streamJSON.Available || streamJSON.Status != "ready" {
		t.Fatalf("stream-json choice = %+v", streamJSON)
	}
}

func TestExecRuntimeStreamsStdout(t *testing.T) {
	dir := t.TempDir()
	d := extagents.ExternalAgentDriver{
		ID: "reply", Name: "Reply", Enabled: true, Protocol: extagents.ProtocolExec,
		Command: os.Args[0], TimeoutMs: 5000,
	}
	f := NewFactory(d,
		func(string) (string, error) { return dir, nil },
		func(string) string { return "" },
		func(id, prompt, cwd string) (extagents.LaunchSpec, error) {
			return extagents.LaunchSpec{
				Command: os.Args[0],
				Args:    []string{"-test.run=^TestExtrtHelperProcess$"},
				Env:     append(os.Environ(), "GO_WANT_EXTRT_HELPER=exec"),
			}, nil
		},
	)
	target, err := f.Target("c1")
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	done := make(chan struct{})
	res := target.Runtime.Start(context.Background(), cr.RuntimeRequest{
		Token:           cr.AttemptToken{ConversationID: "c1", AttemptID: "a1", Generation: 1},
		NativeSessionID: "n1",
		Plan:            cr.Plan{ID: "p1", Payload: "ping"},
	}, func(ev cr.Event) error {
		if ev.Kind == cr.EventStream && ev.Text != "" {
			text.WriteString(ev.Text)
		}
		if ev.Kind == cr.EventCompleted || ev.Kind == cr.EventFailed {
			close(done)
		}
		return nil
	})
	if res.Kind != cr.SubmitAccepted {
		t.Fatalf("submit = %+v", res)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout")
	}
	if text.String() != "hello-ext" {
		t.Fatalf("text = %q", text.String())
	}
}

func TestHTTPRuntimeReturnsContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": "from-http"}}},
		})
	}))
	defer srv.Close()
	d := extagents.ExternalAgentDriver{
		ID: "http1", Name: "HTTP", Enabled: true, Protocol: extagents.ProtocolHTTPOpenAI,
		Endpoint: srv.URL, AllowLoopback: true, TimeoutMs: 5000,
	}
	f := NewFactory(d, nil, nil, nil)
	target, err := f.Target("c1")
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	done := make(chan struct{})
	_ = target.Runtime.Start(context.Background(), cr.RuntimeRequest{
		Token:           cr.AttemptToken{ConversationID: "c1", AttemptID: "a1", Generation: 1},
		NativeSessionID: "n1",
		Plan:            cr.Plan{ID: "p1", Payload: "hi"},
	}, func(ev cr.Event) error {
		if ev.Kind == cr.EventStream {
			text.WriteString(ev.Text)
		}
		if ev.Kind == cr.EventCompleted || ev.Kind == cr.EventFailed {
			close(done)
		}
		return nil
	})
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout")
	}
	if text.String() != "from-http" {
		t.Fatalf("text = %q", text.String())
	}
}

func TestStreamJSONRuntimeDedupesAssistantSnapshot(t *testing.T) {
	dir := t.TempDir()
	stdinFile := filepath.Join(dir, "sj.stdin")
	d := extagents.ExternalAgentDriver{
		ID: "sj", Name: "SJ", Enabled: true, Protocol: extagents.ProtocolStreamJSON,
		Command: os.Args[0], TimeoutMs: 5000,
	}
	f := NewFactory(d,
		func(string) (string, error) { return dir, nil },
		func(string) string { return "" },
		func(id, prompt, cwd string) (extagents.LaunchSpec, error) {
			return extagents.LaunchSpec{
				Command: os.Args[0],
				Args:    []string{"-test.run=^TestExtrtHelperProcess$"},
				Env:     append(os.Environ(), "GO_WANT_EXTRT_HELPER=stream-json", "EXTRT_STDIN_FILE="+stdinFile),
			}, nil
		},
	)
	target, err := f.Target("c1")
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	done := make(chan struct{})
	res := target.Runtime.Start(context.Background(), cr.RuntimeRequest{
		Token:           cr.AttemptToken{ConversationID: "c1", AttemptID: "a1", Generation: 1},
		NativeSessionID: "n1",
		Plan:            cr.Plan{ID: "p1", Payload: "ping"},
	}, func(ev cr.Event) error {
		if ev.Kind == cr.EventStream && ev.Text != "" {
			text.WriteString(ev.Text)
		}
		if ev.Kind == cr.EventCompleted || ev.Kind == cr.EventFailed {
			close(done)
		}
		return nil
	})
	if res.Kind != cr.SubmitAccepted {
		t.Fatalf("submit = %+v", res)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout")
	}
	if text.String() != "hello" {
		t.Fatalf("text = %q", text.String())
	}
	stdin, err := os.ReadFile(stdinFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stdin), "ping") || !strings.Contains(string(stdin), "\"type\":\"user\"") {
		t.Fatalf("stdin = %s", stdin)
	}
}

func TestRegistrarSyncAndPluginLoopbackAndAbsExecutable(t *testing.T) {
	reg := mainchat.New(nil, nil)
	defer reg.Close()

	userData := t.TempDir()
	r := NewRegistrar(reg, userData, func(string) (string, error) { return t.TempDir(), nil }, nil, nil)

	drivers := []extagents.ExternalAgentDriver{
		{
			ID:       "echo-drv",
			Name:     "Echo",
			Source:   "user",
			Enabled:  true,
			Protocol: extagents.ProtocolExec,
			Command:  "go",
		},
	}
	r.Sync(drivers)
	if len(r.active) != 1 {
		t.Fatalf("expected 1 registered backend, got %d", len(r.active))
	}
	prevFP := r.active["ext.echo-drv"].fp
	r.Sync(drivers)
	if r.active["ext.echo-drv"].fp != prevFP {
		t.Fatal("expected unchanged fingerprint")
	}

	drivers[0].Enabled = false
	r.Sync(drivers)
	if len(r.active) != 0 {
		t.Fatalf("expected backend unregistered after disable, got %d", len(r.active))
	}

	missingDrv := extagents.ExternalAgentDriver{
		ID:       "missing-acp",
		Name:     "Missing",
		Source:   "user",
		Enabled:  true,
		Protocol: extagents.ProtocolACP,
		Command:  "definitely-not-installed-nomi-binary-xyz",
	}
	choice := Choice(missingDrv, true)
	if choice.Available || choice.Status != "missing-executable" {
		t.Fatalf("expected missing-executable, got %+v", choice)
	}
	r.Sync([]extagents.ExternalAgentDriver{missingDrv})
	if _, err := os.Stat(filepath.Join(userData, "ext-agents", "missing-acp")); err == nil {
		t.Fatal("expected ACP config dir not created eagerly")
	}

	// 插件源即使 AllowLoopback=true 也必须被拒绝访问回环地址
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	f := NewFactory(extagents.ExternalAgentDriver{
		ID:            "plug-http",
		Source:        "plugin:acme.plug",
		Enabled:       true,
		Protocol:      extagents.ProtocolHTTPOpenAI,
		Endpoint:      srv.URL,
		AllowLoopback: true,
	}, nil, nil, nil)
	tgt, err := f.Target("c1")
	if err != nil {
		t.Fatal(err)
	}
	var failed cr.Event
	done := make(chan struct{})
	_ = tgt.Runtime.Start(context.Background(), cr.RuntimeRequest{
		Token:           cr.AttemptToken{ConversationID: "c1", AttemptID: "a-pl", Generation: 1},
		NativeSessionID: "ns-1",
		Plan:            cr.Plan{ID: "p1", Payload: "hello"},
	}, func(ev cr.Event) error {
		if ev.Kind == cr.EventFailed || ev.Kind == cr.EventCompleted {
			failed = ev
			close(done)
		}
		return nil
	})
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for plugin http failure")
	}
	if failed.Kind != cr.EventFailed || !strings.Contains(failed.Detail, extagents.ErrLoopbackBlocked.Error()) {
		t.Fatalf("expected plugin loopback blocked, got %+v", failed)
	}

	// AbsExecutable 不得拼接 os.Getwd()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	relFake := filepath.Join(wd, "tmp_no_cwd_fallback_test_bin")
	if err := os.WriteFile(relFake, []byte("#!/bin/sh\n"), 0o755); err == nil {
		defer func() { _ = os.Remove(relFake) }()
		if got := AbsExecutable("tmp_no_cwd_fallback_test_bin"); got != "" {
			t.Fatalf("AbsExecutable must not fall back to os.Getwd(), got %q", got)
		}
	}
}
