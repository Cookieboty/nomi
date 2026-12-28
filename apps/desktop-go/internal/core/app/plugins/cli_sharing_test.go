package plugins_test

import (
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

func TestCliSharingPersistence(t *testing.T) {
	dir := t.TempDir()
	svc := plugins.New(dir, nil)

	if !svc.IsSharedWithCli("acme.tools", "claude") {
		t.Fatal("expected CLI sharing enabled by default")
	}

	cfg, err := svc.SetPluginCliEnabled("acme.tools", "codex", false)
	if err != nil {
		t.Fatalf("SetPluginCliEnabled failed: %v", err)
	}
	if !svc.IsSharedWithCli("acme.tools", "claude") || svc.IsSharedWithCli("acme.tools", "codex") {
		t.Fatalf("unexpected sharing state: %+v", cfg)
	}

	// Reload from disk verifies persistence
	svc2 := plugins.New(dir, nil)
	if svc2.IsSharedWithCli("acme.tools", "codex") {
		t.Fatal("expected disabled codex sharing to persist across restarts")
	}

	if _, err := svc2.SetGlobalCliSharing(false); err != nil {
		t.Fatalf("SetGlobalCliSharing failed: %v", err)
	}
	if svc2.IsSharedWithCli("acme.tools", "claude") {
		t.Fatal("expected global disable to block all CLIs")
	}
}
