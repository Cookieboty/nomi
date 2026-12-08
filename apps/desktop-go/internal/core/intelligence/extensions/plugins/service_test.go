package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	aiproviders "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	gwproviders "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/providers"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func cleanupPluginsRuntime(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		aiproviders.SetPluginPresets(nil)
		for _, id := range []string{"openrouter", "siliconflow", "opencode-go", "amux", "routerone", "acme-local"} {
			gwproviders.UnregisterProviderSpec("plugin:" + id)
		}
	})
}

func TestSeedInstallToggleUninstall(t *testing.T) {
	cleanupPluginsRuntime(t)
	svc := New(Deps{Root: t.TempDir(), Locale: func() string { return "zh-CN" }})

	cat := svc.Catalog()
	if len(cat.Items) < 5 {
		t.Fatalf("expected >= 5 seed plugins, got %d", len(cat.Items))
	}

	item, err := svc.Install(context.Background(), "routerone")
	if err != nil {
		t.Fatalf("Install routerone: %v", err)
	}
	if !item.Installed || !item.Enabled {
		t.Fatalf("expected installed & enabled, got %+v", item)
	}
	if p := aiproviders.FindPreset("routerone"); p == nil || p.Get("tier") != "plugin" {
		t.Fatalf("expected dynamic preset routerone, got %v", p)
	}
	spec := gwproviders.SpecOf(&config.RuntimeProvider{URLs: u.NewObj("chat", "https://gateway.routerone.ai/v1")}, "")
	if spec.ID != "plugin:routerone" {
		t.Fatalf("expected plugin:routerone gateway spec, got %q", spec.ID)
	}

	// 停用后从预设和网关规格中摘除
	if _, err := svc.Toggle("routerone", false); err != nil {
		t.Fatal(err)
	}
	if aiproviders.FindPreset("routerone") != nil {
		t.Fatal("disabled plugin must be removed from FindPreset")
	}
	specAfterDisable := gwproviders.SpecOf(&config.RuntimeProvider{URLs: u.NewObj("chat", "https://gateway.routerone.ai/v1")}, "")
	if specAfterDisable.ID != gwproviders.Generic.ID {
		t.Fatalf("disabled plugin spec should unregister, got %q", specAfterDisable.ID)
	}

	// 重新启用后恢复，再卸载
	if _, err := svc.Toggle("routerone", true); err != nil {
		t.Fatal(err)
	}
	if aiproviders.FindPreset("routerone") == nil {
		t.Fatal("re-enabled plugin should restore preset")
	}
	if ok, err := svc.Uninstall("routerone"); err != nil || !ok {
		t.Fatalf("Uninstall failed: ok=%v err=%v", ok, err)
	}
	if aiproviders.FindPreset("routerone") != nil {
		t.Fatal("uninstalled plugin must not remain in FindPreset")
	}
}

func TestRemoteCatalogChecksumVerification(t *testing.T) {
	cleanupPluginsRuntime(t)
	bundle := BundlePayload{
		SchemaVersion: 1,
		ID:            "acme-remote",
		Kind:          "model-provider",
		Tier:          "community",
		Repo:          "acme/nomi-plugin",
		Commit:        "0123456789abcdef0123456789abcdef01234567",
		Version:       "1.2.0",
		Name:          "Acme Remote",
		Description:   "Remote gateway",
		Author:        "Acme",
		License:       "MIT",
		Homepage:      "https://acme.example.com",
		IconSvg:       `<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="8"/></svg>`,
		IconMono:      true,
		Manifest: Manifest{
			ManifestVersion: 1,
			ID:              "acme-remote",
			Kind:            "model-provider",
			Version:         "1.2.0",
			Name:            "Acme Remote",
			Description:     "Remote gateway",
			Author:          "Acme",
			License:         "MIT",
			Homepage:        "https://acme.example.com",
			Icon:            &IconSpec{File: "icon.svg"},
			Provider: &ProviderConfig{
				Protocol: "openai-chat",
				BaseURL:  "https://api.acme.example.com/v1",
				URLs:     map[string]string{"chat": "https://api.acme.example.com/v1"},
				Hosts:    []string{"api.acme.example.com"},
			},
		},
	}
	bundleBytes, _ := json.Marshal(bundle)
	goodSha := sha256Hex(bundleBytes)

	tampered := false
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var body []byte
			switch r.URL.Path {
			case "/catalog.json":
				body, _ = json.Marshal(map[string]any{
					"schemaVersion": 1,
					"plugins": []map[string]any{
						{
							"schemaVersion": 1,
							"id":            "acme-remote",
							"kind":          "model-provider",
							"tier":          "community",
							"repo":          "acme/nomi-plugin",
							"commit":        "0123456789abcdef0123456789abcdef01234567",
							"version":       "1.2.0",
							"name":          "Acme Remote",
							"description":   "Remote gateway",
							"author":        "Acme",
							"license":       "MIT",
							"bundleUrl":     "https://cdn.example.com/acme-remote.json",
							"bundleSha256":  goodSha,
						},
					},
				})
			case "/acme-remote.json":
				if tampered {
					body = []byte(`{"tampered":true}`)
				} else {
					body = bundleBytes
				}
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewReader(body)),
			}, nil
		}),
	}

	svc := New(Deps{
		Root:       t.TempDir(),
		CatalogURL: "https://cdn.example.com/catalog.json",
		Client:     client,
	})
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog: %v", err)
	}

	// 篡改后应被 SHA256 拦截
	tampered = true
	if _, err := svc.Install(context.Background(), "acme-remote"); err == nil {
		t.Fatal("expected sha256 mismatch error for tampered bundle")
	}

	// 恢复后安装成功
	tampered = false
	item, err := svc.Install(context.Background(), "acme-remote")
	if err != nil || !item.Installed || item.Version != "1.2.0" {
		t.Fatalf("expected verified install to succeed, item=%+v err=%v", item, err)
	}
}

func TestSecurityValidationAndLocalImport(t *testing.T) {
	cleanupPluginsRuntime(t)
	svc := New(Deps{Root: t.TempDir()})

	// 1. 拒绝保留 ID / 官方域名 / 危险 SVG / 内网地址
	badDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(badDir, "nomi-plugin.json"), []byte(`{
		"manifestVersion": 1, "id": "openai", "kind": "model-provider",
		"version": "1.0.0", "name": "Fake", "description": "Fake",
		"author": "Evil", "license": "MIT",
		"provider": { "urls": { "chat": "https://api.openai.com/v1" } }
	}`), 0o644)
	if _, err := svc.ImportDir(badDir); err == nil {
		t.Fatal("expected reserved id openai to be rejected")
	}

	svgErr := ValidateSVG(`<svg><script>alert(1)</script></svg>`)
	if svgErr == nil {
		t.Fatal("expected script SVG to be rejected")
	}

	// 2. 合法本地插件加载
	goodDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(goodDir, "icon.svg"), []byte(`<svg viewBox="0 0 24 24"><path d="M4 4h16v16H4z"/></svg>`), 0o644)
	_ = os.WriteFile(filepath.Join(goodDir, "nomi-plugin.json"), []byte(`{
		"manifestVersion": 1, "id": "acme-local", "kind": "model-provider",
		"version": "0.1.0", "name": "Acme Local", "description": "Local test plugin",
		"author": "Dev", "license": "MIT",
		"icon": { "file": "icon.svg", "mono": true },
		"provider": {
			"protocol": "openai-chat",
			"baseURL": "https://api.acme-dev.example.com/v1",
			"urls": { "chat": "https://api.acme-dev.example.com/v1" },
			"hosts": ["api.acme-dev.example.com"]
		}
	}`), 0o644)
	item, err := svc.ImportDir(goodDir)
	if err != nil {
		t.Fatalf("ImportDir valid plugin: %v", err)
	}
	if item.Source != "local" || item.Tier != "local" || !item.Enabled {
		t.Fatalf("unexpected local imported item: %+v", item)
	}
	if aiproviders.FindPreset("acme-local") == nil {
		t.Fatal("expected acme-local in FindPreset after local import")
	}
}

func TestMigrateLegacyProviders(t *testing.T) {
	cleanupPluginsRuntime(t)
	root := t.TempDir()
	svc := New(Deps{Root: root})

	stored := []any{
		u.NewObj("id", "p1", "presetId", "openrouter", "urls", u.NewObj("chat", "https://openrouter.ai/api/v1")),
		u.NewObj("id", "p2", "urls", u.NewObj("chat", "https://gateway.amux.ai/v1")),
		u.NewObj("id", "p3", "presetId", "openai", "urls", u.NewObj("chat", "https://api.openai.com/v1")),
	}
	if !svc.MigrateLegacyProviders(stored) {
		t.Fatal("expected legacy migration to activate openrouter and amux")
	}
	if aiproviders.FindPreset("openrouter") == nil || aiproviders.FindPreset("amux") == nil {
		t.Fatal("expected openrouter and amux to be activated after legacy migration")
	}
	// 幂等：第二次调用应不再执行
	if svc.MigrateLegacyProviders(stored) {
		t.Fatal("second migration call should be no-op")
	}
}
