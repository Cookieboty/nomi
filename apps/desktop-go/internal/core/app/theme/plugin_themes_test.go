package theme_test

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/theme"
)

func TestSetPluginThemesInMemoryIsolationAndFallback(t *testing.T) {
	dir := t.TempDir()
	var last theme.State
	svc := theme.New(filepath.Join(dir, "theme.json"), func() bool { return false }, func(st theme.State) {
		last = st
	})

	raw := `{"format":2,"name":{"en":"Plugin Dark","zh":"插件暗色"},"base":"dark","seeds":{"accent":"#112233","background":"#000000","surface":"#111111","text":"#eeeeee"},"background":{"image":"plugin://pack.look/backgrounds/wall.webp","blur":8,"opacity":0.5}}`
	// Sync with applyFirst=false must NOT hijack user's active theme
	svc.SetPluginThemes([]theme.PluginThemeInput{{
		PluginID:   "pack.look",
		Entry:      "themes/theme-1.json",
		RawJSON:    raw,
		PreviewURL: "plugin://pack.look/preview.svg",
	}}, false)

	list := svc.ListCustom()
	if len(list) != 1 {
		t.Fatalf("expected 1 plugin theme, got %+v", list)
	}
	if list[0].PluginID != "pack.look" || list[0].PreviewURL != "plugin://pack.look/preview.svg" {
		t.Fatalf("expected plugin metadata preserved, got %+v", list[0])
	}
	if list[0].Background == nil || list[0].Background.Image != "plugin://pack.look/backgrounds/wall.webp" {
		t.Fatalf("expected safe plugin:// background preserved, got %+v", list[0].Background)
	}
	// Must NOT be persisted under userData/themes/
	if ents, _ := os.ReadDir(filepath.Join(dir, "themes")); len(ents) != 0 {
		t.Fatalf("plugin theme must stay in memory, found disk files: %+v", ents)
	}
	if svc.Get().Pref != theme.DefaultTheme {
		t.Fatalf("sync must not hijack active theme, got %q", svc.Get().Pref)
	}

	// Explicitly select it, verify read-only guard on Save/Delete
	if _, err := svc.Set(theme.CustomPrefix + list[0].ID); err != nil {
		t.Fatalf("selecting plugin theme failed: %v", err)
	}
	if svc.ActivePluginID() != "pack.look" {
		t.Fatalf("expected ActivePluginID=pack.look, got %q", svc.ActivePluginID())
	}
	if err := svc.DeleteCustom(list[0].ID); err == nil {
		t.Fatalf("expected DeleteCustom to reject read-only plugin theme")
	}

	// Clearing plugin themes falls back by polarity (dark -> obsidian)
	svc.SetPluginThemes(nil, false)
	if got := svc.ListCustom(); len(got) != 0 {
		t.Fatalf("expected plugin themes cleared, got %+v", got)
	}
	if last.Pref != "obsidian" {
		t.Fatalf("expected dark plugin theme fallback to obsidian, got %q", last.Pref)
	}
}

func TestBuildTemplateZip(t *testing.T) {
	for _, mode := range []string{"palette", "workbench-suite", "sandboxed-pro"} {
		data, name, err := theme.BuildTemplateZip(mode)
		if err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		if len(data) == 0 || name == "" {
			t.Fatalf("%s: empty archive or filename", mode)
		}
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("%s: invalid zip: %v", mode, err)
		}
		var hasManifest bool
		for _, f := range zr.File {
			if f.Name == "manifest.json" {
				hasManifest = true
			}
		}
		if !hasManifest {
			t.Fatalf("%s: missing manifest.json", mode)
		}
	}
}
