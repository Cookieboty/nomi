package plugins

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func buildTestZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestManifestValidationAndTrustTier(t *testing.T) {
	m := Manifest{
		SchemaVersion: 1,
		ID:            "studio.test-pack",
		Version:       "1.0.0",
		Name:          map[string]string{"en": "Test Pack"},
		Contributes: Contributes{
			Themes: []string{"themes/dark.json"},
		},
	}
	if err := ValidateManifest(&m); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
	if tier := ComputeTrustTier(m); tier != TierSafe {
		t.Fatalf("expected TierSafe, got %s", tier)
	}

	m.Contributes.Styles = []string{"styles/app.css"}
	if tier := ComputeTrustTier(m); tier != TierSandboxed {
		t.Fatalf("expected TierSandboxed, got %s", tier)
	}

	m.Contributes.Agents = []AgentContrib{{Type: "acp", Entry: "agents/opencode.json"}}
	if tier := ComputeTrustTier(m); tier != TierNative {
		t.Fatalf("expected TierNative, got %s", tier)
	}

	bad := m
	bad.Contributes.Themes = []string{"../escape.json"}
	if err := ValidateManifest(&bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for path escape, got %v", err)
	}
}

func TestInstallZipRejectsZipSlipAndPersists(t *testing.T) {
	root := t.TempDir()
	svc := New(root, nil)

	badZip := buildTestZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"id":"bad.slip","version":"1.0.0","name":{"en":"Bad"}}`,
		"../../pwn.txt": "nope",
	})
	if _, err := svc.InstallData(badZip); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid on zip-slip, got %v", err)
	}

	goodZip := buildTestZip(t, map[string]string{
		"manifest.json":   `{"schemaVersion":1,"id":"demo.cyber","version":"1.2.0","name":{"zh":"赛博","en":"Cyber"},"contributes":{"styles":["styles/main.css"]}}`,
		"styles/main.css": `:root { --demo-glow: 1px; }`,
	})
	installed, err := svc.InstallData(goodZip)
	if err != nil {
		t.Fatalf("install failed: %v", err)
	}
	if installed.ID != "demo.cyber" || !installed.Enabled || installed.Tier != TierSandboxed {
		t.Fatalf("unexpected installed plugin: %+v", installed)
	}
	if len(installed.ResolvedStyles) != 1 || installed.ResolvedStyles[0].Code == "" {
		t.Fatalf("expected resolved style, got %+v", installed.ResolvedStyles)
	}

	// Reload from disk
	svc2 := New(root, nil)
	list := svc2.List()
	if len(list) != 1 || list[0].ID != "demo.cyber" {
		t.Fatalf("expected persisted plugin on reload, got %+v", list)
	}

	// Settings and enable/disable
	if _, err := svc2.SetSettings("demo.cyber", map[string]any{"glow": 0.8}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc2.SetEnabled("demo.cyber", false); err != nil {
		t.Fatal(err)
	}
	if r := svc2.ResolveRoot("demo.cyber"); r != "" {
		t.Fatalf("disabled plugin must not resolve asset root, got %q", r)
	}
	if _, err := svc2.SetEnabled("demo.cyber", true); err != nil {
		t.Fatal(err)
	}
	if r := svc2.ResolveRoot("demo.cyber"); r == "" {
		t.Fatal("enabled plugin should resolve asset root")
	}
}

func TestMountDevDirSafeUninstallAndBundleRoundTrip(t *testing.T) {
	devDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(devDir, "styles"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "manifest.json"), []byte(`{"schemaVersion":1,"id":"dev.local","version":"0.1.0","name":{"en":"Dev"},"contributes":{"styles":["styles/dev.css"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(devDir, "styles", "dev.css"), []byte(`body{color:red}`), 0o644); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	svc := New(root, nil)
	p, err := svc.MountDevDir(devDir)
	if err != nil {
		t.Fatalf("mount dev dir failed: %v", err)
	}
	if p.DevPath == "" || len(p.ResolvedStyles) != 1 {
		t.Fatalf("unexpected dev mount: %+v", p)
	}

	// Uninstall dev mount must NOT delete devDir
	if err := svc.Uninstall("dev.local"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(devDir, "manifest.json")); err != nil {
		t.Fatalf("dev source dir must remain intact after uninstall: %v", err)
	}

	// ExportBundle -> InstallData round-trip with media asset embedding
	mediaDir := t.TempDir()
	mediaFile := filepath.Join(mediaDir, "bg.png")
	if err := os.WriteFile(mediaFile, []byte("fakepng"), 0o644); err != nil {
		t.Fatal(err)
	}
	bgRaw := json.RawMessage(`{"enabled":true,"layers":[{"id":"l1","kind":"image","src":"workbench-asset://media/bg.png"}]}`)
	bundleBytes, err := ExportBundle(ExportBundleRequest{
		ID:      "exported.pack",
		Version: "1.0.0",
		Name:    map[string]string{"en": "Exported"},
		CssSnippets: []ExportCssSnippet{
			{ID: "s1", Name: "Glass", Code: `[data-nomi-part="sidebar"]{opacity:0.9}`},
		},
		Background: bgRaw,
		ResolveWorkbenchMedia: func(rawURL string) string {
			if rawURL == "workbench-asset://media/bg.png" {
				return mediaFile
			}
			return ""
		},
	})
	if err != nil {
		t.Fatalf("ExportBundle failed: %v", err)
	}

	inst, err := svc.InstallData(bundleBytes)
	if err != nil {
		t.Fatalf("InstallData(exported) failed: %v", err)
	}
	if len(inst.Manifest.Contributes.Styles) != 1 || len(inst.Manifest.Contributes.Backgrounds) != 1 {
		t.Fatalf("unexpected exported manifest contributes: %+v", inst.Manifest.Contributes)
	}
	if _, err := os.Stat(filepath.Join(svc.ResolveRoot("exported.pack"), "backgrounds", "media", "bg.png")); err != nil {
		t.Fatalf("embedded media missing after install: %v", err)
	}
}

func TestResolvedUISlotsAndContribAssets(t *testing.T) {
	root := t.TempDir()
	svc := New(root, nil)

	pkg := buildTestZip(t, map[string]string{
		"manifest.json": `{
			"schemaVersion": 1,
			"id": "acme.suite",
			"version": "1.0.0",
			"name": {"en": "Acme Suite"},
			"permissions": ["ui:slots", "hooks:wasm"],
			"contributes": {
				"uiSlots": [{"slot": "workbench.widget", "id": "stats", "title": "Stats", "entry": "slots/stats.html"}],
				"agents": [{"type": "custom", "entry": "agents/helper.json"}],
				"hooks": [{"event": "prompt:beforeBuild", "runtime": "http", "entry": "hooks/tag.json"}]
			}
		}`,
		"slots/stats.html":   `<!doctype html><html><body>Stats</body></html>`,
		"agents/helper.json": `{"id":"acme-helper","name":"Acme Helper","enabled":true,"systemPrompt":"Help","outputStyle":"concise"}`,
		"hooks/tag.json":     `{"id":"acme-http","name":"Acme HTTP","endpoint":"https://example.com/hook"}`,
	})
	inst, err := svc.InstallData(pkg)
	if err != nil {
		t.Fatalf("InstallData failed: %v", err)
	}
	if len(inst.ResolvedUISlots) != 1 || inst.ResolvedUISlots[0].URL != "plugin://acme.suite/slots/stats.html" {
		t.Fatalf("unexpected ResolvedUISlots: %+v", inst.ResolvedUISlots)
	}
	if got := svc.ActiveAgentAssets(); len(got) != 1 || got[0].PluginID != "acme.suite" {
		t.Fatalf("unexpected ActiveAgentAssets: %+v", got)
	}
	if got := svc.ActiveHookAssets(); len(got) != 1 || got[0].Runtime != "http" {
		t.Fatalf("unexpected ActiveHookAssets: %+v", got)
	}
}

func TestBotAndConnectorContribAssets(t *testing.T) {
	svc := New(t.TempDir(), nil)
	pkg := buildTestZip(t, map[string]string{
		"manifest.json": `{
			"schemaVersion": 1,
			"id": "acme.bots",
			"version": "1.0.0",
			"name": {"en": "Acme Bots"},
			"contributes": {
				"bots": ["bots/triage.json"],
				"connectors": ["connectors/hook.json"]
			}
		}`,
		"bots/triage.json":     `{"name":"Acme Triage","enabled":true}`,
		"connectors/hook.json": `{"provider":"webhook","name":"Acme Hook"}`,
	})
	if _, err := svc.InstallData(pkg); err != nil {
		t.Fatalf("InstallData failed: %v", err)
	}
	if bots := svc.ActiveBotAssets(); len(bots) != 1 || bots[0].PluginID != "acme.bots" {
		t.Fatalf("unexpected ActiveBotAssets: %+v", bots)
	}
	if conns := svc.ActiveConnectorAssets(); len(conns) != 1 || conns[0].PluginID != "acme.bots" {
		t.Fatalf("unexpected ActiveConnectorAssets: %+v", conns)
	}

	// ComputeTrustTier must classify bots & connectors contributions as TierSandboxed.
	if tier := ComputeTrustTier(Manifest{Contributes: Contributes{Bots: []string{"bots/a.json"}}}); tier != TierSandboxed {
		t.Fatalf("expected TierSandboxed for bots contrib, got %s", tier)
	}
	if tier := ComputeTrustTier(Manifest{Contributes: Contributes{Connectors: []string{"conn/a.json"}}}); tier != TierSandboxed {
		t.Fatalf("expected TierSandboxed for connectors contrib, got %s", tier)
	}

	// resolveSafeAssetFile must block symlink escapes outside the plugin directory.
	pluginDir := filepath.Join(t.TempDir(), "plug")
	outsideDir := t.TempDir()
	outsideSecret := filepath.Join(outsideDir, "secret.json")
	if err := os.MkdirAll(filepath.Join(pluginDir, "bots"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideSecret, []byte(`{"name":"leaked"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(pluginDir, "bots", "escape.json")
	if err := os.Symlink(outsideSecret, linkPath); err == nil {
		if _, _, ok := resolveSafeAssetFile(pluginDir, "bots/escape.json"); ok {
			t.Fatalf("expected resolveSafeAssetFile to reject symlink escaping pluginDir")
		}
	}
}
