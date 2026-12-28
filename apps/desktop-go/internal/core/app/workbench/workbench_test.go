package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

func TestWorkbenchPersistenceAndSafeMode(t *testing.T) {
	t.Setenv("NOMI_SAFE_MODE", "1")
	root := t.TempDir()
	svc := New(root, nil)
	if !svc.Get().SafeMode {
		t.Fatal("expected NOMI_SAFE_MODE=1 to enable safeMode on boot")
	}

	st, err := svc.SetSafeMode(false)
	if err != nil || st.SafeMode {
		t.Fatalf("failed to clear safeMode: st=%+v err=%v", st, err)
	}

	st, err = svc.SaveCssSnippet(CssSnippet{
		ID:       "glass-sidebar",
		Name:     "Glass Sidebar",
		Enabled:  true,
		Scope:    "chat",
		Priority: 10,
		Code:     `[data-nomi-part="sidebar"] { backdrop-filter: blur(12px); }`,
	})
	if err != nil || len(st.CssSnippets) != 1 {
		t.Fatalf("unexpected snippet save: %+v err=%v", st.CssSnippets, err)
	}

	st, err = svc.SetBackground(BackgroundState{
		Enabled: true,
		Layers: []BackgroundLayer{
			{ID: "l1", Name: "Aurora", Kind: "shader", ShaderPreset: "aurora", Enabled: true, Opacity: 0.9, Speed: 1.5, PlaybackRate: 1},
		},
		Scoped: []ScopedBackground{
			{ID: "sc1", Scope: "project", TargetID: "proj-1", Layers: []BackgroundLayer{{ID: "l2", Kind: "gradient", Gradient: "linear-gradient(#000,#111)", Enabled: true, Opacity: 1, Speed: 1, PlaybackRate: 1}}},
		},
	})
	if err != nil || !st.Background.Enabled || len(st.Background.Layers) != 1 || len(st.Background.Scoped) != 1 {
		t.Fatalf("unexpected background state: %+v err=%v", st.Background, err)
	}

	st, err = svc.SaveLayoutPreset(LayoutPreset{
		ID:           "custom-deck",
		Name:         "Custom Deck",
		MessageStyle: "bubble",
		Density:      "compact",
		GlassBlur:    18,
	})
	if err != nil || st.Layout.ActivePresetID != "custom-deck" {
		t.Fatalf("unexpected layout preset save: %+v err=%v", st.Layout, err)
	}

	// Reload from disk with NOMI_SAFE_MODE unset
	t.Setenv("NOMI_SAFE_MODE", "")
	svc2 := New(root, nil)
	got := svc2.Get()
	if len(got.CssSnippets) != 1 || !got.Background.Enabled || got.Layout.ActivePresetID != "custom-deck" {
		t.Fatalf("state did not persist cleanly: %+v", got)
	}

	st, err = svc2.DeleteCssSnippet("glass-sidebar")
	if err != nil || len(st.CssSnippets) != 0 {
		t.Fatalf("delete snippet failed: %+v err=%v", st, err)
	}
	st, err = svc2.DeleteLayoutPreset("custom-deck")
	if err != nil || st.Layout.ActivePresetID != "default" {
		t.Fatalf("delete preset failed: %+v err=%v", st.Layout, err)
	}
	st, err = svc2.Reset()
	if err != nil || st.Background.Enabled || len(st.Layout.Presets) != 3 {
		t.Fatalf("reset failed: %+v err=%v", st, err)
	}
}

func TestImportMediaFileAndResolve(t *testing.T) {
	root := t.TempDir()
	svc := New(root, nil)

	src := filepath.Join(t.TempDir(), "bg.mp4")
	if err := os.WriteFile(src, []byte("ftypisom"), 0o644); err != nil {
		t.Fatal(err)
	}
	asset, err := svc.ImportMediaFile(src)
	if err != nil {
		t.Fatalf("import mp4 failed: %v", err)
	}
	if !strings.HasPrefix(asset.URL, MediaURLPrefix) || asset.Kind != "video" || asset.Mime != "video/mp4" {
		t.Fatalf("unexpected asset: %+v", asset)
	}
	resolved := svc.ResolveMediaURL(asset.URL)
	if resolved == "" {
		t.Fatal("expected resolved media path")
	}

	bad := filepath.Join(t.TempDir(), "bad.exe")
	if err := os.WriteFile(bad, []byte("mz"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ImportMediaFile(bad); !errors.Is(err, ErrUnsupportedMedia) {
		t.Fatalf("expected ErrUnsupportedMedia, got %v", err)
	}
}

func TestSetPluginWorkbenchOverlay(t *testing.T) {
	dir := t.TempDir()
	svc := New(dir, nil)

	pluginPreset := LayoutPreset{
		ID: "plugin.pack.look.glass", Name: "Glass", MessageStyle: "card", Density: "compact",
		GlassBlur: 12, SurfaceOpacity: 0.8, RadiusScale: 1, SidebarPosition: "left", ComposerPosition: "bottom",
	}
	bg := BackgroundState{
		Enabled: true,
		Layers: []BackgroundLayer{{
			ID: "l1", Name: "Bg", Kind: "image", Enabled: true,
			Src: "plugin://pack.look/backgrounds/media/bg.png",
			Opacity: 1, Blur: 0, Speed: 1, PlaybackRate: 1,
		}},
	}
	st := svc.SetPluginWorkbench([]LayoutPreset{pluginPreset}, &bg, "pack.look")
	if !st.Background.Enabled || len(st.Background.Layers) != 1 {
		t.Fatalf("expected plugin background overlay, got %+v", st.Background)
	}
	found := false
	for _, p := range st.Layout.Presets {
		if p.ID == pluginPreset.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("plugin layout missing: %+v", st.Layout.Presets)
	}

	// User set background clears overlay
	st, err := svc.SetBackground(BackgroundState{Enabled: false, Layers: nil, Scoped: nil})
	if err != nil {
		t.Fatal(err)
	}
	if st.Background.Enabled {
		t.Fatalf("user background should clear plugin overlay: %+v", st.Background)
	}

	// Re-apply plugin overlay
	st = svc.SetPluginWorkbench([]LayoutPreset{pluginPreset}, &bg, "pack.look")
	if !st.Background.Enabled {
		t.Fatal("plugin background should return after re-apply")
	}
	// Clear plugins
	st = svc.SetPluginWorkbench(nil, nil, "")
	if st.Background.Enabled {
		t.Fatalf("clearing plugins should remove overlay: %+v", st.Background)
	}
}

func TestSetPluginWorkbenchLayoutOnlyActivates(t *testing.T) {
	dir := t.TempDir()
	svc := New(dir, nil)
	pluginPreset := LayoutPreset{
		ID: "plugin.pack.layout.glass", Name: "Glass", MessageStyle: "card", Density: "compact",
		GlassBlur: 12, SurfaceOpacity: 0.8, RadiusScale: 1, SidebarPosition: "left", ComposerPosition: "bottom",
	}
	st := svc.SetPluginWorkbench([]LayoutPreset{pluginPreset}, nil, "")
	if st.Layout.ActivePresetID != pluginPreset.ID {
		t.Fatalf("layout-only plugin should activate, got %q", st.Layout.ActivePresetID)
	}
	st = svc.SetPluginWorkbench(nil, nil, "")
	if st.Layout.ActivePresetID != "default" {
		t.Fatalf("disabling plugin layout should fall back to default, got %q", st.Layout.ActivePresetID)
	}
}

func writeTestPlugin(t *testing.T, manifest string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestNewPluginConsumerScopesThemeSuites(t *testing.T) {
	pluginSvc := plugins.New(t.TempDir(), nil)
	suiteDir := writeTestPlugin(t, `{
		"schemaVersion": 1,
		"id": "pack.aurora",
		"version": "1.0.0",
		"name": {"en": "Aurora Suite"},
		"contributes": {
			"themes": ["themes/aurora.json"],
			"layouts": ["layouts/glass.json"],
			"backgrounds": ["backgrounds/aurora.json"]
		}
	}`, map[string]string{
		"themes/aurora.json": `{"format":2,"name":{"en":"Aurora"},"base":"dark","seeds":{"accent":"#38bdf8"}}`,
		"layouts/glass.json": `{"id":"glass","name":"Aurora Glass","messageStyle":"bubble","density":"comfortable","glassBlur":14,"surfaceOpacity":0.8,"radiusScale":1.2}`,
		"backgrounds/aurora.json": `{"enabled":true,"layers":[{"id":"l1","name":"Aurora","kind":"shader","shaderPreset":"aurora","enabled":true,"opacity":0.6,"speed":1,"playbackRate":1}]}`,
	})
	standaloneDir := writeTestPlugin(t, `{
		"schemaVersion": 1,
		"id": "pack.standalone",
		"version": "1.0.0",
		"name": {"en": "Standalone Layout"},
		"contributes": {
			"layouts": ["layouts/compact.json"]
		}
	}`, map[string]string{
		"layouts/compact.json": `{"id":"compact","name":"Compact","messageStyle":"flat","density":"compact","glassBlur":0,"surfaceOpacity":1,"radiusScale":1}`,
	})

	if _, err := pluginSvc.MountDevDir(suiteDir); err != nil {
		t.Fatalf("MountDevDir suite: %v", err)
	}
	if _, err := pluginSvc.MountDevDir(standaloneDir); err != nil {
		t.Fatalf("MountDevDir standalone: %v", err)
	}

	activeThemePlugin := ""
	svc := New(t.TempDir(), nil)
	consumer := svc.NewPluginConsumer(pluginSvc, func() string { return activeThemePlugin })

	// Built-in / other theme active: theme-suite layout & background must NOT apply,
	// while standalone layout stays available.
	if err := consumer.Sync(context.Background(), pluginSvc.List(), nil); err != nil {
		t.Fatalf("sync inactive: %v", err)
	}
	st := svc.Get()
	if st.Background.Enabled {
		t.Fatalf("inactive theme-suite background leaked: %+v", st.Background)
	}
	for _, p := range st.Layout.Presets {
		if p.ID == "plugin.pack.aurora.glass" {
			t.Fatalf("inactive theme-suite layout leaked: %+v", st.Layout.Presets)
		}
	}
	if st.Layout.ActivePresetID != "plugin.pack.standalone.compact" {
		t.Fatalf("expected standalone layout active, got %q", st.Layout.ActivePresetID)
	}

	// Switch theme to Aurora: theme-suite layout & background become available.
	activeThemePlugin = "pack.aurora"
	if err := consumer.Sync(context.Background(), pluginSvc.List(), nil); err != nil {
		t.Fatalf("sync active: %v", err)
	}
	st = svc.Get()
	if !st.Background.Enabled || len(st.Background.Layers) != 1 {
		t.Fatalf("expected active theme-suite background applied: %+v", st.Background)
	}
	foundSuiteLayout := false
	for _, p := range st.Layout.Presets {
		if p.ID == "plugin.pack.aurora.glass" {
			foundSuiteLayout = true
		}
	}
	if !foundSuiteLayout {
		t.Fatalf("expected active theme-suite layout present: %+v", st.Layout.Presets)
	}

	// Select Aurora layout explicitly, then switch back to built-in theme -> must drop Aurora
	// and fall back to remaining standalone layout (and then default once standalone is disabled).
	if _, err := svc.SetLayout(LayoutState{ActivePresetID: "plugin.pack.aurora.glass", Presets: st.Layout.Presets}); err != nil {
		t.Fatalf("SetLayout: %v", err)
	}
	activeThemePlugin = ""
	if err := consumer.Sync(context.Background(), pluginSvc.List(), nil); err != nil {
		t.Fatalf("sync switched away: %v", err)
	}
	st = svc.Get()
	if st.Background.Enabled {
		t.Fatalf("theme-suite background persisted after switching theme: %+v", st.Background)
	}
	if st.Layout.ActivePresetID != "plugin.pack.standalone.compact" {
		t.Fatalf("expected fallback to standalone layout, got %q", st.Layout.ActivePresetID)
	}
	if _, err := pluginSvc.SetEnabled("pack.standalone", false); err != nil {
		t.Fatalf("disable standalone: %v", err)
	}
	if err := consumer.Sync(context.Background(), pluginSvc.List(), nil); err != nil {
		t.Fatalf("sync without standalone: %v", err)
	}
	if got := svc.Get().Layout.ActivePresetID; got != "default" {
		t.Fatalf("expected fallback to default layout, got %q", got)
	}
}
