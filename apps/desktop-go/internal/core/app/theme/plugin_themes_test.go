package theme_test

import (
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/theme"
)

func TestSetPluginThemesUpsertAndClear(t *testing.T) {
	dir := t.TempDir()
	var last theme.State
	svc := theme.New(filepath.Join(dir, "theme.json"), func() bool { return false }, func(st theme.State) {
		last = st
	})

	raw := `{"format":1,"name":{"en":"Plugin Dark","zh":"插件暗色"},"base":"dark","seeds":{"accent":"#112233","background":"#000000","surface":"#111111","text":"#eeeeee"}}`
	svc.SetPluginThemes([]theme.PluginThemeInput{{
		PluginID: "pack.look",
		Entry:    "themes/theme-1.json",
		RawJSON:  raw,
	}}, true)

	list := svc.ListCustom()
	if len(list) != 1 {
		t.Fatalf("expected 1 plugin theme, got %+v", list)
	}
	if last.Pref != theme.CustomPrefix+list[0].ID {
		t.Fatalf("expected pref switched to plugin theme, got %q", last.Pref)
	}

	svc.SetPluginThemes(nil, false)
	if got := svc.ListCustom(); len(got) != 0 {
		t.Fatalf("expected plugin themes cleared, got %+v", got)
	}
}
