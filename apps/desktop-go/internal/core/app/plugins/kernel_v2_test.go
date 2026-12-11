package plugins_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

func TestManifestV11StudiosCommandsAndBridgeTier(t *testing.T) {
	m := plugins.Manifest{
		SchemaVersion:    1,
		ID:               "nomi.studio.demo",
		Version:          "1.0.0",
		BridgeAPIVersion: "1.0",
		Name:             map[string]string{"en": "Studio Demo", "zh": "画布示例"},
		Permissions:      []string{"bridge:studio.read", "bridge:kv"},
		Contributes: plugins.Contributes{
			Studios: []plugins.StudioContrib{{
				StudioType:     "ui-canvas",
				ID:             "main-canvas",
				Title:          map[string]string{"en": "Canvas", "zh": "画布"},
				Icon:           "assets/icon.svg",
				Entry:          "ui/canvas.html",
				FileExtensions: []string{".canvas.json"},
				Capabilities:   []string{"multiPage", "pinComment", "export"},
			}},
			Commands: []plugins.CommandContrib{{
				ID:       "open-canvas",
				Title:    map[string]string{"en": "Open Canvas", "zh": "打开画布"},
				Category: "studio",
			}},
		},
	}
	if err := plugins.ValidateManifest(&m); err != nil {
		t.Fatalf("expected valid Manifest v1.1, got %v", err)
	}
	if tier := plugins.ComputeTrustTier(m); tier != plugins.TierSandboxed {
		t.Fatalf("expected TierSandboxed for studios/bridge:*, got %s", tier)
	}

	badCap := m
	badCap.Contributes.Studios = []plugins.StudioContrib{{
		StudioType:   "ui-canvas",
		ID:           "main-canvas",
		Title:        map[string]string{"en": "Canvas"},
		Entry:        "ui/canvas.html",
		Capabilities: []string{"arbitraryExec"},
	}}
	if err := plugins.ValidateManifest(&badCap); !errors.Is(err, plugins.ErrInvalid) {
		t.Fatalf("expected ErrInvalid for unsupported studio capability, got %v", err)
	}
}

func TestContributionRegistryScopeSafeModeAndActiveStudios(t *testing.T) {
	root := t.TempDir()
	devDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(devDir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "ui", "canvas.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifestJSON := `{
  "schemaVersion": 1,
  "id": "acme.studio",
  "version": "1.0.0",
  "bridgeApiVersion": "1.0",
  "name": {"en": "Acme Studio", "zh": "Acme 工坊"},
  "permissions": ["bridge:kv"],
  "contributes": {
    "studios": [{
      "studioType": "ui-canvas",
      "id": "board",
      "title": {"en": "Board", "zh": "画板"},
      "entry": "ui/canvas.html",
      "capabilities": ["multiPage", "pinComment"]
    }]
  }
}`
	if err := os.WriteFile(filepath.Join(devDir, "manifest.json"), []byte(manifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := plugins.New(root, nil)
	var events []string
	var activeCounts []int
	svc.RegisterConsumer(plugins.ContributionConsumerFunc{
		KindName: "test.studio",
		Fn: func(_ context.Context, active []plugins.InstalledPlugin, scope *plugins.PluginScope) error {
			activeCounts = append(activeCounts, len(active))
			events = append(events, "sync")
			scope.OnDispose(func() { events = append(events, "dispose-1") })
			scope.OnDispose(func() { events = append(events, "dispose-2") })
			return nil
		},
	})
	svc.RegisterConsumer(plugins.ContributionConsumerFunc{
		KindName: "test.panicking",
		Fn: func(context.Context, []plugins.InstalledPlugin, *plugins.PluginScope) error {
			panic("boom")
		},
	})

	p, err := svc.MountDevDir(devDir)
	if err != nil {
		t.Fatalf("MountDevDir: %v", err)
	}
	if _, err := svc.Grant("acme.studio", []string{"bridge:kv"}); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	if _, err := svc.SetEnabled("acme.studio", true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if len(p.ResolvedStudios) != 1 || p.ResolvedStudios[0].URL != "plugin://acme.studio/ui/canvas.html" {
		t.Fatalf("expected resolved studio URL, got %+v", p.ResolvedStudios)
	}
	if got := svc.ActiveStudioAssets(); len(got) != 1 {
		t.Fatalf("expected 1 ActiveStudioAsset, got %d", len(got))
	}

	// Safe Mode tears down previous scope in reverse order and hides active studio assets.
	svc.SetSafeMode(true)
	if got := svc.ActiveStudioAssets(); len(got) != 0 {
		t.Fatalf("expected 0 ActiveStudioAssets during Safe Mode, got %d", len(got))
	}
	if activeCounts[len(activeCounts)-1] != 0 {
		t.Fatalf("expected empty active slice synced on Safe Mode, counts=%v", activeCounts)
	}
	// Dispose ran dispose-2 then dispose-1 before the Safe Mode sync.
	joined := strings.Join(events, ",")
	if !strings.Contains(joined, "dispose-2,dispose-1,sync") {
		t.Fatalf("expected LIFO disposal order before next sync, events=%s", joined)
	}

	// Safe Mode off restores active studios.
	svc.SetSafeMode(false)
	if got := svc.ActiveStudioAssets(); len(got) != 1 {
		t.Fatalf("expected ActiveStudioAssets restored after Safe Mode off, got %d", len(got))
	}

	svc.Dispose()
}

func TestKVStoreQuotasIsolationAndBridgeRouterGates(t *testing.T) {
	root := t.TempDir()
	devDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(devDir, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "ui", "view.html"), []byte("<!doctype html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Plugin without bridge:kv permission first.
	writeManifest := func(perms string) {
		m := `{
  "schemaVersion": 1,
  "id": "acme.bridge",
  "version": "1.0.0",
  "name": {"en": "Bridge Test", "zh": "桥接测试"},` + perms + `
  "contributes": {
    "uiSlots": [{"slot": "workbench.widget", "id": "w1", "title": "W1", "entry": "ui/view.html"}]
  }
}`
		if err := os.WriteFile(filepath.Join(devDir, "manifest.json"), []byte(m), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeManifest("")

	svc := plugins.New(root, nil)
	if _, err := svc.MountDevDir(devDir); err != nil {
		t.Fatalf("MountDevDir: %v", err)
	}
	if _, err := svc.Grant("acme.bridge", nil); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	if _, err := svc.SetEnabled("acme.bridge", true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}

	// Gate 1: missing permission denied.
	resp := svc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "acme.bridge",
		MountID:  "mnt-1",
		Method:   "kv.set",
		Params:   map[string]any{"key": "zoom", "value": 0.5},
	})
	if resp.OK || resp.ErrorCode != "PERMISSION_DENIED" {
		t.Fatalf("expected PERMISSION_DENIED without bridge:kv, got %+v", resp)
	}

	// Gate 2: host.ping allowed without permission.
	ping := svc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "acme.bridge",
		MountID:  "mnt-1",
		Method:   "host.ping",
	})
	if !ping.OK {
		t.Fatalf("expected host.ping OK, got %+v", ping)
	}

	// Gate 3: Safe Mode blocks calls.
	svc.SetSafeMode(true)
	blocked := svc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "acme.bridge",
		MountID:  "mnt-1",
		Method:   "host.ping",
	})
	if blocked.OK || blocked.ErrorCode != "SAFE_MODE_ACTIVE" {
		t.Fatalf("expected SAFE_MODE_ACTIVE, got %+v", blocked)
	}
	svc.SetSafeMode(false)

	// Gate 4: grant bridge:kv, reload, and verify privilege escalation disables until re-granted & enabled.
	writeManifest(`"permissions": ["bridge:kv"],`)
	reloaded, err := svc.Reload("acme.bridge")
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if reloaded.Enabled {
		t.Fatal("expected Reload adding bridge:kv to reset Enabled=false")
	}
	if _, err := svc.Grant("acme.bridge", []string{"bridge:kv"}); err != nil {
		t.Fatalf("Grant(bridge:kv): %v", err)
	}
	if _, err := svc.SetEnabled("acme.bridge", true); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	if r := svc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "acme.bridge",
		MountID:  "mnt-1",
		Method:   "kv.set",
		Params:   map[string]any{"scope": "doc:1", "key": "zoom", "value": 0.75},
	}); !r.OK {
		t.Fatalf("kv.set failed: %+v", r)
	}
	getResp := svc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "acme.bridge",
		MountID:  "mnt-1",
		Method:   "kv.get",
		Params:   map[string]any{"scope": "doc:1", "key": "zoom"},
	})
	if !getResp.OK {
		t.Fatalf("kv.get failed: %+v", getResp)
	}
	if m, ok := getResp.Result.(map[string]any); !ok || m["found"] != true || m["value"] != 0.75 {
		t.Fatalf("unexpected kv.get result: %+v", getResp.Result)
	}
	listResp := svc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "acme.bridge",
		MountID:  "mnt-1",
		Method:   "kv.list",
		Params:   map[string]any{"scope": "doc:1"},
	})
	if keys, _ := listResp.Result.(map[string]any)["keys"].([]string); !slices.Equal(keys, []string{"zoom"}) {
		t.Fatalf("unexpected kv.list keys: %+v", listResp.Result)
	}

	// KV quota check (>512 KiB).
	oversize := strings.Repeat("a", plugins.MaxKVValueBytes+16)
	if err := svc.KV().Set("acme.bridge", "doc:1", "big", oversize); !errors.Is(err, plugins.ErrKVQuotaExceeded) {
		t.Fatalf("expected ErrKVQuotaExceeded, got %v", err)
	}

	// Disabling preserves KV; calling bridge while disabled returns PLUGIN_INACTIVE.
	if _, err := svc.SetEnabled("acme.bridge", false); err != nil {
		t.Fatalf("SetEnabled false: %v", err)
	}
	inact := svc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "acme.bridge",
		MountID:  "mnt-1",
		Method:   "host.ping",
	})
	if inact.OK || inact.ErrorCode != "PLUGIN_INACTIVE" {
		t.Fatalf("expected PLUGIN_INACTIVE, got %+v", inact)
	}
	if _, err := svc.SetEnabled("acme.bridge", true); err != nil {
		t.Fatalf("SetEnabled true: %v", err)
	}
	if _, found, err := svc.KV().Get("acme.bridge", "doc:1", "zoom"); err != nil || !found {
		t.Fatalf("expected KV preserved across disable/enable, found=%v err=%v", found, err)
	}

	// Rate limit enforcement.
	svc.Bridge().SetRateLimit(2, time.Minute)
	for i := 0; i < 2; i++ {
		if r := svc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
			PluginID: "acme.bridge", MountID: "mnt-1", Method: "host.ping",
		}); !r.OK {
			t.Fatalf("expected call %d allowed, got %+v", i, r)
		}
	}
	rl := svc.Bridge().Dispatch(context.Background(), plugins.BridgeRequest{
		PluginID: "acme.bridge", MountID: "mnt-1", Method: "host.ping",
	})
	if rl.OK || rl.ErrorCode != "RATE_LIMITED" {
		t.Fatalf("expected RATE_LIMITED on 3rd call, got %+v", rl)
	}

	// Uninstall cleans up KV file.
	if err := svc.Uninstall("acme.bridge"); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, found, err := svc.KV().Get("acme.bridge", "doc:1", "zoom"); err != nil || found {
		t.Fatalf("expected KV cleared on Uninstall, found=%v err=%v", found, err)
	}
}
