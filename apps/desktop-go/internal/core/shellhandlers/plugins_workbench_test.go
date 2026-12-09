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

func callRouter(t *testing.T, s *contract.Session, ch <-chan contract.ServerFrame, frame string) contract.ServerFrame {
	t.Helper()
	s.Handle([]byte(frame))
	select {
	case f := <-ch:
		return f
	case <-time.After(3 * time.Second):
		t.Fatalf("timeout waiting for response to %s", frame)
		return contract.ServerFrame{}
	}
}

func TestPluginsAndWorkbenchHandlers(t *testing.T) {
	dir := t.TempDir()
	devPlugin := t.TempDir()
	if err := os.WriteFile(filepath.Join(devPlugin, "manifest.json"), []byte(`{"schemaVersion":1,"id":"test.wb","version":"1.0.0","name":{"en":"Test WB"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	r := contract.NewRouter()
	shellhandlers.Install(shellhandlers.Deps{
		UserData:    dir,
		Router:      r,
		SystemLangs: []string{"zh-CN"},
	})
	procs.Install(r)

	ch := make(chan contract.ServerFrame, 16)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()

	// workbench.get
	res := callRouter(t, s, ch, `{"t":"req","id":"1","kind":"call","name":"workbench.get"}`)
	if res.T != "res" {
		t.Fatalf("workbench.get failed: %+v", res)
	}

	// workbench.setSafeMode
	res = callRouter(t, s, ch, `{"t":"req","id":"2","kind":"call","name":"workbench.setSafeMode","input":{"enabled":true}}`)
	if res.T != "res" {
		t.Fatalf("workbench.setSafeMode failed: %+v", res)
	}
	b, _ := json.Marshal(res.Output)
	var wbOut struct {
		SafeMode bool `json:"safeMode"`
	}
	if err := json.Unmarshal(b, &wbOut); err != nil || !wbOut.SafeMode {
		t.Fatalf("expected safeMode=true, got %s err=%v", string(b), err)
	}

	// plugins.mountDev
	mountInput, _ := json.Marshal(map[string]any{
		"t":    "req",
		"id":   "3",
		"kind": "call",
		"name": "plugins.mountDev",
		"input": map[string]any{
			"dir": devPlugin,
		},
	})
	res = callRouter(t, s, ch, string(mountInput))
	if res.T != "res" {
		t.Fatalf("plugins.mountDev failed: %+v", res)
	}

	// plugins.list
	res = callRouter(t, s, ch, `{"t":"req","id":"4","kind":"call","name":"plugins.list"}`)
	if res.T != "res" {
		t.Fatalf("plugins.list failed: %+v", res)
	}
	lb, _ := json.Marshal(res.Output)
	var list []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(lb, &list); err != nil || len(list) != 1 || list[0].ID != "test.wb" {
		t.Fatalf("unexpected plugins.list output: %s err=%v", string(lb), err)
	}

	// marketplace sources CRUD
	res = callRouter(t, s, ch, `{"t":"req","id":"5","kind":"call","name":"plugins.saveMarketplaceSource","input":{"id":"community","name":"Community","url":"https://example.com/plugins.json","enabled":true,"allowLoopback":false,"updatedAt":0}}`)
	if res.T != "res" {
		t.Fatalf("plugins.saveMarketplaceSource failed: %+v", res)
	}
	res = callRouter(t, s, ch, `{"t":"req","id":"6","kind":"call","name":"plugins.marketplaceSources"}`)
	if res.T != "res" {
		t.Fatalf("plugins.marketplaceSources failed: %+v", res)
	}
	res = callRouter(t, s, ch, `{"t":"req","id":"7","kind":"call","name":"plugins.deleteMarketplaceSource","input":{"id":"community"}}`)
	if res.T != "res" {
		t.Fatalf("plugins.deleteMarketplaceSource failed: %+v", res)
	}
}
