package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func writeSampleBuiltinCanvasPlugin(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "ui"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := `{
  "schemaVersion": 1,
  "id": "nomi.studio.canvas",
  "version": "1.0.0",
  "name": {"zh": "空间画板", "en": "Spatial Canvas"},
  "permissions": ["bridge:studio.read", "bridge:studio.write"],
  "contributes": {
    "studios": [{
      "studioType": "ui-canvas",
      "id": "main-canvas",
      "title": {"zh": "空间画板", "en": "Spatial Canvas"},
      "icon": "icon.svg",
      "entry": "ui/index.html"
    }]
  }
}`
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "icon.svg"), []byte(`<svg viewBox="0 0 24 24"></svg>`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ui", "index.html"), []byte(`<!doctype html><html><body>ok</body></html>`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestBuiltinPluginUnderMarketplaceOnly(t *testing.T) {
	root := t.TempDir()
	builtinDir := filepath.Join(t.TempDir(), "nomi.studio.canvas")
	writeSampleBuiltinCanvasPlugin(t, builtinDir)

	svc := NewMarketplaceOnly(root, nil)
	got, err := svc.RegisterBuiltinDir(builtinDir)
	if err != nil {
		t.Fatalf("RegisterBuiltinDir failed: %v", err)
	}
	if !got.Enabled || got.RequiresMarketplaceInstall {
		t.Fatalf("expected builtin plugin enabled without marketplace block: %+v", got)
	}
	if len(got.ResolvedStudios) != 1 || got.ResolvedStudios[0].URL != "plugin://nomi.studio.canvas/ui/index.html" {
		t.Fatalf("unexpected resolved studios: %+v", got.ResolvedStudios)
	}
	if svc.ResolveRoot("nomi.studio.canvas") == "" {
		t.Fatalf("expected ResolveRoot to return builtin dir")
	}

	// Safe Mode blocks asset resolution immediately.
	svc.SetSafeMode(true)
	if svc.ResolveRoot("nomi.studio.canvas") != "" {
		t.Fatalf("expected empty ResolveRoot under safe mode")
	}
	svc.SetSafeMode(false)

	// Builtin plugins cannot be uninstalled, but can be disabled and stay disabled across restart.
	if err := svc.Uninstall("nomi.studio.canvas"); err == nil {
		t.Fatalf("expected Uninstall to reject builtin plugin")
	}
	if _, err := svc.SetEnabled("nomi.studio.canvas", false); err != nil {
		t.Fatalf("SetEnabled(false) failed: %v", err)
	}

	// Restarting without calling RegisterBuiltinDir keeps unclaimed entries locked down in marketplaceOnly mode.
	svcUnclaimed := NewMarketplaceOnly(root, nil)
	listed := svcUnclaimed.List()
	if len(listed) != 1 || listed[0].Enabled || !listed[0].RequiresMarketplaceInstall {
		t.Fatalf("expected unclaimed entry disabled with RequiresMarketplaceInstall: %+v", listed)
	}
	if svcUnclaimed.ResolveRoot("nomi.studio.canvas") != "" {
		t.Fatalf("expected empty ResolveRoot when entry is unclaimed after restart")
	}

	// Re-enabling restores builtinDisabled=false across subsequent restarts.
	svc2 := NewMarketplaceOnly(root, nil)
	got2, err := svc2.RegisterBuiltinDir(builtinDir)
	if err != nil {
		t.Fatalf("RegisterBuiltinDir after restart failed: %v", err)
	}
	if got2.Enabled {
		t.Fatalf("expected disabled preference to persist across restart")
	}
	if _, err := svc2.SetEnabled("nomi.studio.canvas", true); err != nil {
		t.Fatalf("SetEnabled(true) failed: %v", err)
	}
	svc3 := NewMarketplaceOnly(root, nil)
	got3, err := svc3.RegisterBuiltinDir(builtinDir)
	if err != nil {
		t.Fatalf("RegisterBuiltinDir after re-enable failed: %v", err)
	}
	if !got3.Enabled {
		t.Fatalf("expected re-enabled builtin plugin to stay enabled across restart")
	}

	// Tampered registry.json with enabled:true for an unclaimed non-marketplace entry must stay blocked.
	regPath := filepath.Join(root, "registry.json")
	if raw, err := os.ReadFile(regPath); err == nil {
		tampered := strings.ReplaceAll(string(raw), `"enabled":false`, `"enabled":true`)
		if err := os.WriteFile(regPath, []byte(tampered), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	svcTampered := NewMarketplaceOnly(root, nil)
	for _, p := range svcTampered.List() {
		if p.Enabled || !p.RequiresMarketplaceInstall {
			t.Fatalf("expected tampered unclaimed entry disabled: %+v", p)
		}
	}
	if svcTampered.ResolveRoot("nomi.studio.canvas") != "" {
		t.Fatalf("expected empty ResolveRoot for tampered unclaimed entry")
	}

	// Unverified non-marketplace directory mount must still be rejected.
	if _, err := svc3.MountDevDir(builtinDir); err == nil {
		t.Fatalf("expected MountDevDir to stay rejected under marketplaceOnly")
	}
}

func TestRegisterBuiltinFSAndDevDirPrecedence(t *testing.T) {
	root := t.TempDir()
	svc := NewMarketplaceOnly(root, nil)
	memFS := fstest.MapFS{
		"manifest.json": {Data: []byte(`{
  "schemaVersion": 1,
  "id": "nomi.studio.canvas",
  "version": "1.0.0",
  "name": {"zh": "空间画板", "en": "Spatial Canvas"},
  "permissions": ["bridge:studio.read"],
  "contributes": {
    "studios": [{
      "studioType": "ui-canvas",
      "id": "main-canvas",
      "title": {"zh": "空间画板", "en": "Spatial Canvas"},
      "entry": "ui/index.html"
    }]
  }
}`)},
		"ui/index.html": {Data: []byte(`<!doctype html><html><body>fs</body></html>`)},
	}
	got, err := svc.RegisterBuiltinFS(memFS)
	if err != nil {
		t.Fatalf("RegisterBuiltinFS failed: %v", err)
	}
	if !got.Enabled || svc.ResolveRoot("nomi.studio.canvas") == "" {
		t.Fatalf("expected embedded builtin plugin active: %+v", got)
	}

	// Mounting an official workspace dir after embedded FS overrides the resolved root.
	devDir := filepath.Join(t.TempDir(), "nomi.studio.canvas")
	writeSampleBuiltinCanvasPlugin(t, devDir)
	realDevDir, err := filepath.EvalSymlinks(devDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RegisterBuiltinDir(devDir); err != nil {
		t.Fatalf("RegisterBuiltinDir override failed: %v", err)
	}
	if gotRoot := svc.ResolveRoot("nomi.studio.canvas"); gotRoot != realDevDir {
		t.Fatalf("expected dev dir %q to override embedded FS, got %q", realDevDir, gotRoot)
	}
}
func TestLibraryStateAndPruneRetiredBuiltins(t *testing.T) {
	root := t.TempDir()
	// Seed a legacy untrusted registry entry for retired builtins.
	if err := os.MkdirAll(filepath.Join(root, "builtin", "nomi.studio.canvas@1.0.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	regJSON := `{"plugins":{"nomi.artifact-library":{"id":"nomi.artifact-library","enabled":true},"nomi.studio.canvas":{"id":"nomi.studio.canvas","enabled":true}}}`
	if err := os.WriteFile(filepath.Join(root, "registry.json"), []byte(regJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewMarketplaceOnly(root, nil)
	svc.PruneRetiredBuiltins(LibraryID, CanvasID)
	if len(svc.List()) != 0 {
		t.Fatalf("expected retired untrusted builtins pruned, got %+v", svc.List())
	}
	if _, err := os.Stat(filepath.Join(root, "builtin", "nomi.studio.canvas@1.0.0")); !os.IsNotExist(err) {
		t.Fatalf("expected retired builtin dir removed, err=%v", err)
	}

	// Without vault plugin, manual save stays enabled while automatic delivery is off.
	if enabled, auto := svc.LibraryState(); !enabled || auto {
		t.Fatalf("expected enabled=true auto=false without vault plugin, got %v/%v", enabled, auto)
	}
	svc.SetSafeMode(true)
	if enabled, auto := svc.LibraryState(); enabled || auto {
		t.Fatalf("expected disabled in safe mode, got %v/%v", enabled, auto)
	}
	svc.SetSafeMode(false)

	// Installing a marketplace vault plugin turns automatic delivery on, and manualOnly turns it off.
	vaultZip := buildTestPluginZip(t, map[string]any{
		"schemaVersion": 1,
		"id":            LibraryID,
		"version":       "1.0.0",
		"name":          map[string]string{"en": "Artifact Library"},
		"permissions":   []string{"bridge:artifacts.read"},
	}, nil)
	p, err := svc.ImportLocalData(vaultZip)
	if err != nil {
		t.Fatalf("import vault: %v", err)
	}
	if _, err := svc.Grant(p.ID, []string{"bridge:artifacts.read"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetEnabled(p.ID, true); err != nil {
		t.Fatal(err)
	}
	if enabled, auto := svc.LibraryState(); !enabled || !auto {
		t.Fatalf("expected enabled=true auto=true with vault plugin, got %v/%v", enabled, auto)
	}
	// Pruning retired builtins must preserve trusted local-import/marketplace installs.
	svc.PruneRetiredBuiltins(LibraryID, CanvasID)
	if _, ok := svc.Get(LibraryID); !ok {
		t.Fatal("expected trusted vault plugin preserved across prune")
	}
	if _, err := svc.SetSettings(LibraryID, map[string]any{"manualOnly": true}); err != nil {
		t.Fatal(err)
	}
	if enabled, auto := svc.LibraryState(); !enabled || auto {
		t.Fatalf("expected manualOnly to disable auto delivery, got %v/%v", enabled, auto)
	}
}

func TestACPAgentsPackDisabledByDefault(t *testing.T) {
	svc := NewMarketplaceOnly(t.TempDir(), nil)
	if err := svc.RegisterACPAgentsPack(); err != nil {
		t.Fatalf("RegisterACPAgentsPack failed: %v", err)
	}
	var found *InstalledPlugin
	for _, p := range svc.List() {
		if p.ID == ACPAgentsPackID {
			cp := p
			found = &cp
			break
		}
	}
	if found == nil {
		t.Fatal("expected nomi.acp-agents-pack to be registered")
	}
	if found.Enabled || !found.Builtin || len(found.GrantedPermissions) != 0 || found.GrantedAt != 0 {
		t.Fatalf("expected acp pack disabled with zero grants by default: %+v", *found)
	}
}

func TestMarketplaceOverridesBuiltinStudioPlugin(t *testing.T) {
	root := t.TempDir()
	builtinDir := filepath.Join(t.TempDir(), "nomi.studio.canvas")
	writeSampleBuiltinCanvasPlugin(t, builtinDir)

	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	writeEntry := func(name, content string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry("manifest.json", `{
  "schemaVersion": 1,
  "id": "nomi.studio.canvas",
  "version": "1.1.0",
  "name": {"zh": "空间画板", "en": "Spatial Canvas"},
  "permissions": ["bridge:studio.read", "bridge:studio.write"],
  "contributes": {
    "studios": [{
      "studioType": "ui-canvas",
      "id": "main-canvas",
      "title": {"zh": "空间画板", "en": "Spatial Canvas"},
      "entry": "ui/index.html"
    }]
  }
}`)
	writeEntry("ui/index.html", `<!doctype html><html><body>v1.1.0</body></html>`)
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(zipBuf.Bytes())
	shaHex := hex.EncodeToString(sum[:])

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/catalog.json" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"plugins": []map[string]any{{
					"id":          "nomi.studio.canvas",
					"version":     "1.1.0",
					"name":        map[string]string{"en": "Spatial Canvas"},
					"downloadUrl": srvURL + "/canvas.nomiplugin",
					"sha256":      shaHex,
				}},
			})
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(zipBuf.Bytes())
	}))
	defer srv.Close()
	srvURL = srv.URL

	svc := NewMarketplaceOnly(root, nil)
	if _, err := svc.RegisterBuiltinDir(builtinDir); err != nil {
		t.Fatalf("RegisterBuiltinDir failed: %v", err)
	}
	if _, err := svc.SaveMarketplaceSource(MarketplaceSource{
		ID:            "local-test",
		Name:          "Local Test",
		URL:           srv.URL + "/catalog.json",
		Enabled:       true,
		AllowLoopback: true,
	}); err != nil {
		t.Fatalf("SaveMarketplaceSource failed: %v", err)
	}
	got, err := svc.InstallFromMarketplace(context.Background(), "local-test", "nomi.studio.canvas", "1.1.0")
	if err != nil {
		t.Fatalf("InstallFromMarketplace failed: %v", err)
	}
	if got.Manifest.Version != "1.1.0" || got.MarketplaceSourceID != "local-test" {
		t.Fatalf("expected marketplace version 1.1.0 to override builtin: %+v", got)
	}

	// Re-registering builtin directory on restart must preserve the installed marketplace version.
	svc2 := NewMarketplaceOnly(root, nil)
	after, err := svc2.RegisterBuiltinDir(builtinDir)
	if err != nil {
		t.Fatalf("RegisterBuiltinDir after restart failed: %v", err)
	}
	if after.Manifest.Version != "1.1.0" || after.MarketplaceSourceID != "local-test" {
		t.Fatalf("expected marketplace version 1.1.0 preserved after restart: %+v", after)
	}
}
