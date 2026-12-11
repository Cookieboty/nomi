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
		PickDir:     func(string) (string, error) { return devPlugin, nil },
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
		"t":     "req",
		"id":    "3",
		"kind":  "call",
		"name":  "plugins.mountDev",
		"input": map[string]any{},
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

	// plugins.bridgeCall blocked while Safe Mode is ON (line 54 enabled it)
	res = callRouter(t, s, ch, `{"t":"req","id":"8","kind":"call","name":"plugins.bridgeCall","input":{"pluginId":"test.wb","mountId":"mnt-1","method":"host.ping"}}`)
	if res.T != "res" {
		t.Fatalf("plugins.bridgeCall call failed: %+v", res)
	}
	var br struct {
		OK        bool   `json:"ok"`
		ErrorCode string `json:"errorCode"`
	}
	brBytes, _ := json.Marshal(res.Output)
	if err := json.Unmarshal(brBytes, &br); err != nil || br.OK || br.ErrorCode != "SAFE_MODE_ACTIVE" {
		t.Fatalf("expected SAFE_MODE_ACTIVE while Safe Mode on, got %s err=%v", string(brBytes), err)
	}

	// Turn Safe Mode OFF -> unregistered mount is rejected, mountOpen + host.ping succeeds, kv.set denied without permission
	res = callRouter(t, s, ch, `{"t":"req","id":"9","kind":"call","name":"workbench.setSafeMode","input":{"enabled":false}}`)
	if res.T != "res" {
		t.Fatalf("workbench.setSafeMode off failed: %+v", res)
	}
	res = callRouter(t, s, ch, `{"t":"req","id":"9u","kind":"call","name":"plugins.bridgeCall","input":{"pluginId":"test.wb","mountId":"mnt-unreg","method":"host.ping"}}`)
	brBytes, _ = json.Marshal(res.Output)
	if err := json.Unmarshal(brBytes, &br); err != nil || br.OK || br.ErrorCode != "UNAUTHORIZED" {
		t.Fatalf("expected UNAUTHORIZED for unregistered mountId, got %s err=%v", string(brBytes), err)
	}
	res = callRouter(t, s, ch, `{"t":"req","id":"9m","kind":"call","name":"plugins.mountOpen","input":{"pluginId":"test.wb","mountId":"mnt-1","slot":"sidebar","slotId":"main"}}`)
	if res.T != "res" {
		t.Fatalf("plugins.mountOpen failed: %+v", res)
	}
	res = callRouter(t, s, ch, `{"t":"req","id":"10","kind":"call","name":"plugins.bridgeCall","input":{"pluginId":"test.wb","mountId":"mnt-1","method":"host.ping"}}`)
	brBytes, _ = json.Marshal(res.Output)
	if err := json.Unmarshal(brBytes, &br); err != nil || !br.OK {
		t.Fatalf("expected host.ping ok with Safe Mode off, got %s err=%v", string(brBytes), err)
	}
	res = callRouter(t, s, ch, `{"t":"req","id":"11","kind":"call","name":"plugins.bridgeCall","input":{"pluginId":"test.wb","mountId":"mnt-1","method":"kv.set","params":{"key":"k","value":1}}}`)
	brBytes, _ = json.Marshal(res.Output)
	if err := json.Unmarshal(brBytes, &br); err != nil || br.OK || br.ErrorCode != "PERMISSION_DENIED" {
		t.Fatalf("expected PERMISSION_DENIED for kv.set, got %s err=%v", string(brBytes), err)
	}
	res = callRouter(t, s, ch, `{"t":"req","id":"12","kind":"call","name":"plugins.mountClose","input":{"mountId":"mnt-1"}}`)
	if res.T != "res" {
		t.Fatalf("plugins.mountClose failed: %+v", res)
	}
	res = callRouter(t, s, ch, `{"t":"req","id":"13","kind":"call","name":"plugins.bridgeCall","input":{"pluginId":"test.wb","mountId":"mnt-1","method":"host.ping"}}`)
	brBytes, _ = json.Marshal(res.Output)
	if err := json.Unmarshal(brBytes, &br); err != nil || br.OK || br.ErrorCode != "UNAUTHORIZED" {
		t.Fatalf("expected UNAUTHORIZED after mountClose, got %s err=%v", string(brBytes), err)
	}
}
