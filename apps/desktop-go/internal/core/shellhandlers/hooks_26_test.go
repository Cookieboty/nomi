package shellhandlers_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procs"
)

func callRouterRes(t *testing.T, s *contract.Session, ch <-chan contract.ServerFrame, frame string) contract.ServerFrame {
	t.Helper()
	s.Handle([]byte(frame))
	deadline := time.After(3 * time.Second)
	for {
		select {
		case f := <-ch:
			if f.T == "res" || f.T == "err" {
				return f
			}
		case <-deadline:
			t.Fatalf("timeout waiting for response frame to %s", frame)
			return contract.ServerFrame{}
		}
	}
}

func TestHooksAndPluginSyncHandlers(t *testing.T) {
	dir := t.TempDir()
	devPlugin := t.TempDir()
	if err := os.MkdirAll(filepath.Join(devPlugin, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(devPlugin, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(devPlugin, "slots"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "slots", "card.html"), []byte("<!doctype html><html><body>Hi</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "agents", "custom.json"), []byte(`{"id":"plugin-arch","name":"Plugin Architect","systemPrompt":"From plugin","outputStyle":"concise"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "hooks", "prefix.json"), []byte(`{"id":"plugin-prefix","name":"Plugin Prefix","action":"prepend","value":"[PLUGIN] "}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "manifest.json"), []byte(`{
		"schemaVersion":1,
		"id":"sync.demo",
		"version":"1.0.0",
		"name":{"en":"Sync Demo"},
		"contributes":{
			"agents":[{"type":"custom","entry":"agents/custom.json"}],
			"hooks":[{"event":"prompt:beforeBuild","runtime":"declarative","entry":"hooks/prefix.json"}],
			"uiSlots":[{"slot":"workbench.widget","id":"card","title":"Card","entry":"slots/card.html"}]
		}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := contract.NewRouter()
	b := shellhandlers.Install(shellhandlers.Deps{
		UserData:    dir,
		Router:      r,
		SystemLangs: []string{"zh-CN"},
	})
	procs.Install(r)

	ch := make(chan contract.ServerFrame, 64)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()

	// Drain or call directly: use distinct request ID matching to ignore async events safely.
	mountReq, _ := json.Marshal(map[string]any{
		"t": "req", "id": "m1", "kind": "call", "name": "plugins.mountDev",
		"input": map[string]any{"dir": devPlugin},
	})
	res := callRouterRes(t, s, ch, string(mountReq))
	if res.T != "res" {
		t.Fatalf("plugins.mountDev failed: %+v", res)
	}

	if _, ok := b.CustomAgents.Get("plugin-arch"); !ok {
		t.Fatal("expected synced plugin custom agent in b.CustomAgents")
	}

	res = callRouterRes(t, s, ch, `{"t":"req","id":"h1","kind":"call","name":"hooks.dispatch","input":{"event":"prompt:beforeBuild","payload":{"text":"hello"}}}`)
	if res.T != "res" {
		t.Fatalf("hooks.dispatch failed: %+v", res)
	}
	rawTrace, _ := json.Marshal(res.Output)
	var trace struct {
		Payload map[string]string `json:"payload"`
		Steps   []any             `json:"steps"`
	}
	if err := json.Unmarshal(rawTrace, &trace); err != nil || trace.Payload["text"] != "[PLUGIN] hello" || len(trace.Steps) != 1 {
		t.Fatalf("unexpected dispatch trace: err=%v body=%s", err, string(rawTrace))
	}

	// Save and delete a user hook via RPC
	res = callRouterRes(t, s, ch, `{"t":"req","id":"h2","kind":"call","name":"hooks.save","input":{"id":"user-log","name":"User Log","source":"user","enabled":true,"event":"turn:finished","runtime":"declarative","priority":50,"timeoutMs":1000,"allowLoopback":false,"action":"log","value":"logged","updatedAt":0}}`)
	if res.T != "res" {
		t.Fatalf("hooks.save failed: %+v", res)
	}
	res = callRouterRes(t, s, ch, `{"t":"req","id":"h3","kind":"call","name":"hooks.delete","input":{"id":"user-log"}}`)
	if res.T != "res" {
		t.Fatalf("hooks.delete failed: %+v", res)
	}
}
