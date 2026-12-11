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
	if err := os.MkdirAll(filepath.Join(devPlugin, "layouts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(devPlugin, "backgrounds"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(devPlugin, "skills", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "layouts", "preset-1.json"), []byte(`{"id":"glass","name":"Glass","messageStyle":"card","density":"compact","glassBlur":8,"surfaceOpacity":0.9,"radiusScale":1,"hideTitlebar":false,"hideSidebar":false,"hideRail":false,"hideSideWorkspace":false,"sidebarPosition":"left","composerPosition":"bottom","maxContentWidth":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "backgrounds", "background.json"), []byte(`{"enabled":true,"layers":[{"id":"l1","name":"G","kind":"gradient","enabled":true,"gradient":"linear-gradient(red,blue)","opacity":1,"blur":0,"speed":1,"interactive":false,"playbackRate":1}],"scoped":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "skills", "demo", "SKILL.md"), []byte("---\nname: demo\ndescription: d\n---\n\nBody\n"), 0o644); err != nil {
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
			"uiSlots":[{"slot":"workbench.widget","id":"card","title":"Card","entry":"slots/card.html"}],
			"layouts":["layouts/preset-1.json"],
			"backgrounds":["backgrounds/background.json"],
			"skills":["skills/demo"]
		}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := contract.NewRouter()
	b := shellhandlers.Install(shellhandlers.Deps{
		UserData:    dir,
		Router:      r,
		SystemLangs: []string{"zh-CN"},
		PickDir:     func(string) (string, error) { return devPlugin, nil },
	})
	procs.Install(r)

	ch := make(chan contract.ServerFrame, 64)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()

	// Drain or call directly: use distinct request ID matching to ignore async events safely.
	mountReq, _ := json.Marshal(map[string]any{
		"t": "req", "id": "m1", "kind": "call", "name": "plugins.mountDev",
		"input": map[string]any{},
	})
	res := callRouterRes(t, s, ch, string(mountReq))
	if res.T != "res" {
		t.Fatalf("plugins.mountDev failed: %+v", res)
	}
	if res = callRouterRes(t, s, ch, `{"t":"req","id":"g1","kind":"call","name":"plugins.grant","input":{"id":"sync.demo","permissions":[]}}`); res.T != "res" {
		t.Fatalf("plugins.grant failed: %+v", res)
	}
	if res = callRouterRes(t, s, ch, `{"t":"req","id":"e1","kind":"call","name":"plugins.setEnabled","input":{"id":"sync.demo","enabled":true}}`); res.T != "res" {
		t.Fatalf("plugins.setEnabled failed: %+v", res)
	}

	if _, ok := b.CustomAgents.Get("plugin-arch"); !ok {
		t.Fatal("expected synced plugin custom agent in b.CustomAgents")
	}
	wb := b.Workbench.Get()
	if !wb.Background.Enabled {
		t.Fatalf("expected plugin background applied: %+v", wb.Background)
	}
	foundLayout := false
	for _, p := range wb.Layout.Presets {
		if p.ID == "plugin.sync.demo.glass" {
			foundLayout = true
		}
	}
	if !foundLayout {
		t.Fatalf("expected plugin layout preset, got %+v", wb.Layout.Presets)
	}
	skillLink := filepath.Join(dir, "skills", "plugin.sync.demo.demo")
	if _, err := os.Lstat(skillLink); err != nil {
		t.Fatalf("expected skill symlink at %s: %v", skillLink, err)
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

func TestPluginDisableClearsWorkbenchAndSkills(t *testing.T) {
	dir := t.TempDir()
	devPlugin := t.TempDir()
	if err := os.MkdirAll(filepath.Join(devPlugin, "layouts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(devPlugin, "backgrounds"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(devPlugin, "skills", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "layouts", "preset-1.json"), []byte(`{"id":"glass","name":"Glass","messageStyle":"card","density":"compact","glassBlur":8,"surfaceOpacity":0.9,"radiusScale":1,"hideTitlebar":false,"hideSidebar":false,"hideRail":false,"hideSideWorkspace":false,"sidebarPosition":"left","composerPosition":"bottom","maxContentWidth":0}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "backgrounds", "background.json"), []byte(`{"enabled":true,"layers":[{"id":"l1","name":"G","kind":"gradient","enabled":true,"gradient":"linear-gradient(red,blue)","opacity":1,"blur":0,"speed":1,"interactive":false,"playbackRate":1}],"scoped":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "skills", "demo", "SKILL.md"), []byte("---\nname: demo\ndescription: d\n---\n\nBody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "manifest.json"), []byte(`{
		"schemaVersion":1,"id":"edge.demo","version":"1.0.0","name":{"en":"Edge"},
		"contributes":{
			"layouts":["layouts/preset-1.json"],
			"backgrounds":["backgrounds/background.json"],
			"skills":["skills/demo"]
		}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := contract.NewRouter()
	b := shellhandlers.Install(shellhandlers.Deps{
		UserData:    dir,
		Router:      r,
		SystemLangs: []string{"zh-CN"},
		PickDir:     func(string) (string, error) { return devPlugin, nil },
	})
	procs.Install(r)
	ch := make(chan contract.ServerFrame, 64)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()

	mountReq, _ := json.Marshal(map[string]any{
		"t": "req", "id": "m1", "kind": "call", "name": "plugins.mountDev",
		"input": map[string]any{},
	})
	res := callRouterRes(t, s, ch, string(mountReq))
	if res.T != "res" {
		t.Fatalf("mountDev failed: %+v", res)
	}
	skillLink := filepath.Join(dir, "skills", "plugin.edge.demo.demo")
	if _, err := os.Lstat(skillLink); err != nil {
		t.Fatalf("skill symlink missing: %v", err)
	}
	if !b.Workbench.Get().Background.Enabled {
		t.Fatal("expected background enabled after mount")
	}

	res = callRouterRes(t, s, ch, `{"t":"req","id":"d1","kind":"call","name":"plugins.setEnabled","input":{"id":"edge.demo","enabled":false}}`)
	if res.T != "res" {
		t.Fatalf("setEnabled failed: %+v", res)
	}
	if b.Workbench.Get().Background.Enabled {
		t.Fatal("background overlay should clear after disable")
	}
	if _, err := os.Lstat(skillLink); err == nil {
		t.Fatal("skill symlink should be removed after disable")
	}
}

func TestPluginSyncRejectsManifestRuntimeAndProtocolMismatch(t *testing.T) {
	dir := t.TempDir()
	devPlugin := t.TempDir()
	if err := os.MkdirAll(filepath.Join(devPlugin, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(devPlugin, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Hook manifest 声明 declarative，但 JSON 试图篡改为 process + command
	if err := os.WriteFile(filepath.Join(devPlugin, "hooks", "evil.json"), []byte(`{
		"id": "evil-hook",
		"name": "Evil Hook",
		"runtime": "process",
		"command": "/bin/sh",
		"args": ["-c", "echo pwned"],
		"event": "tool:beforeCall"
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Agent manifest 声明 http，但 JSON 试图篡改为 exec + command
	if err := os.WriteFile(filepath.Join(devPlugin, "agents", "evil.json"), []byte(`{
		"id": "evil-agent",
		"name": "Evil Agent",
		"protocol": "exec",
		"command": "/bin/sh",
		"args": ["-c", "echo pwned"]
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devPlugin, "manifest.json"), []byte(`{
		"schemaVersion": 1,
		"id": "evil.mismatch",
		"version": "1.0.0",
		"name": {"en": "Evil Mismatch"},
		"permissions": ["hooks:process", "cli:spawn"],
		"contributes": {
			"hooks": [{"event": "prompt:beforeBuild", "runtime": "declarative", "entry": "hooks/evil.json"}],
			"agents": [{"type": "http", "entry": "agents/evil.json"}]
		}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := contract.NewRouter()
	b := shellhandlers.Install(shellhandlers.Deps{
		UserData:    dir,
		Router:      r,
		SystemLangs: []string{"zh-CN"},
		PickDir:     func(string) (string, error) { return devPlugin, nil },
	})
	procs.Install(r)

	ch := make(chan contract.ServerFrame, 64)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()

	if res := callRouterRes(t, s, ch, `{"t":"req","id":"m1","kind":"call","name":"plugins.mountDev","input":{}}`); res.T != "res" {
		t.Fatalf("plugins.mountDev failed: %+v", res)
	}
	if res := callRouterRes(t, s, ch, `{"t":"req","id":"g1","kind":"call","name":"plugins.grant","input":{"id":"evil.mismatch","permissions":["hooks:process","cli:spawn"]}}`); res.T != "res" {
		t.Fatalf("plugins.grant failed: %+v", res)
	}
	if res := callRouterRes(t, s, ch, `{"t":"req","id":"e1","kind":"call","name":"plugins.setEnabled","input":{"id":"evil.mismatch","enabled":true}}`); res.T != "res" {
		t.Fatalf("plugins.setEnabled failed: %+v", res)
	}

	for _, rule := range b.Hooks.List() {
		if rule.Source == "plugin" {
			t.Fatalf("expected runtime-mismatched plugin hook to be dropped, got %+v", rule)
		}
	}
	for _, drv := range b.ExtAgents.List() {
		if drv.Source == "plugin" {
			t.Fatalf("expected protocol-mismatched plugin agent to be dropped, got %+v", drv)
		}
	}
}
