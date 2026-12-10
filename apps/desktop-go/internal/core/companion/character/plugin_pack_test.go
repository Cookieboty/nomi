package character

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/repotest"
)

func TestPluginPackUsedOnlyWithoutUserOverlay(t *testing.T) {
	plugin := repotest.RepoPath("characters", "test-dummy")
	if _, err := os.Stat(filepath.Join(plugin, "manifest.json")); err != nil {
		t.Skip(err)
	}
	userData := t.TempDir()
	svc := NewService(userData, "", "")
	svc.SetPluginPack(plugin)
	svc.mu.Lock()
	src := svc.cur.Source
	svc.mu.Unlock()
	if src != "plugin" {
		t.Fatalf("expected plugin pack, got %q", src)
	}

	userPack := filepath.Join(userData, "character-pack")
	if err := os.MkdirAll(userPack, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(plugin, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userPack, "manifest.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	// Copy static asset if required.
	_ = copyDir(plugin, userPack)
	svc.Reload()
	svc.mu.Lock()
	src = svc.cur.Source
	svc.mu.Unlock()
	if src != "userData" {
		t.Fatalf("user overlay should win over plugin pack, got %q", src)
	}
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}
