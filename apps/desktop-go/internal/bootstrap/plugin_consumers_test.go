package bootstrap

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
)

func TestDeferredStartupSyncRunsOnceAndCharacterPackRegistryDoesNotSwitch(t *testing.T) {
	userData := t.TempDir()
	devDir := t.TempDir()
	charSubdir := filepath.Join(devDir, "character")
	if err := os.MkdirAll(charSubdir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{
		"schemaVersion": 1,
		"id": "com.acme.combo",
		"name": {"en": "Combo Plugin"},
		"version": "1.0.0",
		"contributes": {
			"characters": ["character"]
		}
	}`
	if err := os.WriteFile(filepath.Join(devDir, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	router := contract.NewRouter()
	b := shellhandlers.Install(shellhandlers.Deps{
		UserData:        userData,
		Router:          router,
		DeferPluginSync: true,
	})
	if b == nil || b.Plugins == nil {
		t.Fatalf("expected plugins service installed")
	}

	var syncCalls atomic.Int32
	b.Plugins.RegisterConsumer(plugins.ContributionConsumerFunc{
		KindName: "test-probe",
		Fn: func(_ context.Context, _ []plugins.InstalledPlugin, _ *plugins.PluginScope) error {
			syncCalls.Add(1)
			return nil
		},
	})
	if syncCalls.Load() != 0 {
		t.Fatalf("expected 0 consumer sync calls while DeferPluginSync=true, got %d", syncCalls.Load())
	}

	a := &bootstrapApp{bundle: b}
	a.wirePluginConsumers()
	if syncCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 SyncConsumers pass after wirePluginConsumers, got %d", syncCalls.Load())
	}

	if _, err := b.Plugins.MountDevDir(devDir); err != nil {
		t.Fatalf("MountDevDir: %v", err)
	}
	if _, err := b.Plugins.SetEnabled("com.acme.combo", true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}

	regPath := filepath.Join(userData, "character-pack-plugins", "registry.json")
	raw, err := os.ReadFile(regPath)
	if err != nil {
		t.Fatalf("expected character-pack-plugins registry written: %v", err)
	}
	var reg struct {
		Characters []struct {
			PluginID string `json:"pluginId"`
			AbsPath  string `json:"absPath"`
		} `json:"characters"`
	}
	if err := json.Unmarshal(raw, &reg); err != nil || len(reg.Characters) != 1 || reg.Characters[0].PluginID != "com.acme.combo" {
		t.Fatalf("unexpected character registry content: %s (err=%v)", string(raw), err)
	}
	if _, err := os.Stat(filepath.Join(userData, "character-pack")); !os.IsNotExist(err) {
		t.Fatalf("character registry consumer must not create/switch live character-pack overlay")
	}
}
