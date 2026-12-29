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

func buildTestPluginZip(t *testing.T, manifest map[string]any, extra map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	w, err := zw.Create("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	for name, data := range extra {
		ew, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ew.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestImportLocalDataSafeAutoEnablesAndDetectsTampering(t *testing.T) {
	root := t.TempDir()
	svc := NewMarketplaceOnly(root, nil)

	called := false
	svc.SetCharacterValidator(func(dir string) error {
		called = true
		if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
			return err
		}
		return nil
	})

	data := buildTestPluginZip(t, map[string]any{
		"schemaVersion": 1,
		"id":            "com.example.local-char",
		"version":       "1.0.0",
		"name":          map[string]string{"en": "Local Char", "zh": "本地角色"},
		"contributes":   map[string]any{"characters": []string{"character"}},
	}, map[string][]byte{
		"character/manifest.json": []byte(`{"schema":1,"id":"local-char","contractVersion":1,"assets":{"mode":"static"}}`),
	})

	p, err := svc.ImportLocalData(data)
	if err != nil {
		t.Fatalf("ImportLocalData failed: %v", err)
	}
	if !called {
		t.Fatal("expected character validator called")
	}
	if !p.Enabled || p.InstallOrigin != InstallOriginLocalImport || p.RequiresMarketplaceInstall {
		t.Fatalf("unexpected imported plugin state: %+v", p)
	}

	// Reload from disk stays enabled while intact.
	restarted := NewMarketplaceOnly(root, nil)
	got, ok := restarted.Get("com.example.local-char")
	if !ok || !got.Enabled || got.InstallOrigin != InstallOriginLocalImport {
		t.Fatalf("expected persisted local-import plugin enabled on restart: %+v", got)
	}

	// Tampering with extracted files must fail TreeSHA256 verification.
	dir := restarted.dirForEntry(restarted.entries["com.example.local-char"])
	if err := os.WriteFile(filepath.Join(dir, "character", "tampered.txt"), []byte("bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	tampered := NewMarketplaceOnly(root, nil)
	got, _ = tampered.Get("com.example.local-char")
	if got.Enabled || got.Error == "" {
		t.Fatalf("expected tampered local-import plugin disabled with checksum error: %+v", got)
	}
}

func TestImportLocalDataUpdateRevokesGrantsWhenContentChanges(t *testing.T) {
	root := t.TempDir()
	svc := NewMarketplaceOnly(root, nil)

	manifest := map[string]any{
		"schemaVersion": 1,
		"id":            "com.example.local-sandboxed",
		"version":       "1.0.0",
		"name":          map[string]string{"en": "Local Tool", "zh": "本地工具"},
		"permissions":   []string{"bridge:kv"},
		"contributes": map[string]any{
			"uiSlots": []map[string]any{
				{"slot": "workbench.page", "id": "main", "title": "Main", "entry": "ui/index.html"},
			},
		},
	}
	v1 := buildTestPluginZip(t, manifest, map[string][]byte{
		"ui/index.html": []byte("<!doctype html><html><body>v1</body></html>"),
	})
	p1, err := svc.ImportLocalData(v1)
	if err != nil {
		t.Fatalf("ImportLocalData v1 failed: %v", err)
	}
	if p1.Enabled {
		t.Fatal("expected initial sandboxed import disabled")
	}
	if _, err := svc.Grant(p1.ID, []string{"bridge:kv"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetEnabled(p1.ID, true); err != nil {
		t.Fatal(err)
	}

	// 同包幂等重导（TreeSHA256 相同且无提权）保留授权
	reimport, err := svc.ImportLocalData(v1)
	if err != nil {
		t.Fatalf("idempotent reimport failed: %v", err)
	}
	if !reimport.Enabled || reimport.GrantedAt == 0 || len(reimport.GrantedPermissions) != 1 {
		t.Fatalf("expected idempotent local import to keep grants, got %+v", reimport)
	}

	// 内容发生变更的本地更新（即使权限未提升）必须撤销旧授权并停用
	v2 := buildTestPluginZip(t, manifest, map[string][]byte{
		"ui/index.html": []byte("<!doctype html><html><body>v2-changed</body></html>"),
	})
	p2, err := svc.ImportLocalData(v2)
	if err != nil {
		t.Fatalf("ImportLocalData v2 failed: %v", err)
	}
	if p2.Enabled || p2.GrantedAt != 0 || len(p2.GrantedPermissions) != 0 {
		t.Fatalf("expected modified local import update to revoke grants and disable, got %+v", p2)
	}
}

func TestBuiltinMarketplaceSourcesAreOptInAndProtected(t *testing.T) {
	root := t.TempDir()
	svc := New(root, nil)
	if len(svc.MarketplaceSources()) != 0 {
		t.Fatalf("expected 0 default sources before opt-in, got %+v", svc.MarketplaceSources())
	}

	svc.SetBuiltinMarketplaceSources(BuiltinMarketplaceSources())
	sources := svc.MarketplaceSources()
	if len(sources) != 3 || sources[0].ID != OfficialCharactersSourceID || sources[1].ID != OfficialThemesSourceID || sources[2].ID != OfficialWorkbenchSourceID || !sources[0].Builtin || !sources[1].Builtin || !sources[2].Builtin {
		t.Fatalf("unexpected builtin sources: %+v", sources)
	}
	if err := svc.DeleteMarketplaceSource(OfficialCharactersSourceID); !errors.Is(err, ErrInvalidMarketplace) {
		t.Fatalf("expected ErrInvalidMarketplace deleting builtin source, got %v", err)
	}
	if err := svc.DeleteMarketplaceSource(OfficialThemesSourceID); !errors.Is(err, ErrInvalidMarketplace) {
		t.Fatalf("expected ErrInvalidMarketplace deleting builtin theme source, got %v", err)
	}
	if err := svc.DeleteMarketplaceSource(OfficialWorkbenchSourceID); !errors.Is(err, ErrInvalidMarketplace) {
		t.Fatalf("expected ErrInvalidMarketplace deleting builtin workbench source, got %v", err)
	}
	disabled, err := svc.SaveMarketplaceSource(MarketplaceSource{ID: OfficialCharactersSourceID, Enabled: false})
	if err != nil || disabled.Enabled || !disabled.Builtin {
		t.Fatalf("expected builtin source toggleable, got %+v err=%v", disabled, err)
	}
}
