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
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/downloadmirror"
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
		for _, id := range []string{"openrouter", "siliconflow", "opencode-go", "acme-local"} {
			gwproviders.UnregisterProviderSpec("plugin:" + id)
		}
	})
}

func TestSeedInstallToggleUninstall(t *testing.T) {
	cleanupPluginsRuntime(t)
	svc := New(Deps{Root: t.TempDir(), Locale: func() string { return "zh-CN" }})

	cat := svc.Catalog()
	if len(cat.Items) < 3 {
		t.Fatalf("expected >= 3 seed plugins, got %d", len(cat.Items))
	}

	item, err := svc.Install(context.Background(), "opencode-go")
	if err != nil {
		t.Fatalf("Install opencode-go: %v", err)
	}
	if !item.Installed || !item.Enabled {
		t.Fatalf("expected installed & enabled, got %+v", item)
	}
	if p := aiproviders.FindPreset("opencode-go"); p == nil || p.Get("tier") != "plugin" {
		t.Fatalf("expected dynamic preset opencode-go, got %v", p)
	}
	spec := gwproviders.SpecOf(&config.RuntimeProvider{URLs: u.NewObj("chat", "https://opencode.ai/inference/go/openai/v1")}, "")
	if spec.ID != "plugin:opencode-go" {
		t.Fatalf("expected plugin:opencode-go gateway spec, got %q", spec.ID)
	}

	// 停用后从预设和网关规格中摘除
	if _, err := svc.Toggle("opencode-go", false); err != nil {
		t.Fatal(err)
	}
	if aiproviders.FindPreset("opencode-go") != nil {
		t.Fatal("disabled plugin must be removed from FindPreset")
	}
	specAfterDisable := gwproviders.SpecOf(&config.RuntimeProvider{URLs: u.NewObj("chat", "https://opencode.ai/inference/go/openai/v1")}, "")
	if specAfterDisable.ID != gwproviders.Generic.ID {
		t.Fatalf("disabled plugin spec should unregister, got %q", specAfterDisable.ID)
	}

	// 重新启用后恢复，再卸载
	if _, err := svc.Toggle("opencode-go", true); err != nil {
		t.Fatal(err)
	}
	if aiproviders.FindPreset("opencode-go") == nil {
		t.Fatal("re-enabled plugin should restore preset")
	}
	if ok, err := svc.Uninstall("opencode-go"); err != nil || !ok {
		t.Fatalf("Uninstall failed: ok=%v err=%v", ok, err)
	}
	if aiproviders.FindPreset("opencode-go") != nil {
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
		u.NewObj("id", "p2", "urls", u.NewObj("chat", "https://api.siliconflow.cn/v1")),
		u.NewObj("id", "p3", "presetId", "amux", "urls", u.NewObj("chat", "https://gateway.amux.ai/v1")),
		u.NewObj("id", "p4", "presetId", "openai", "urls", u.NewObj("chat", "https://api.openai.com/v1")),
	}
	if !svc.MigrateLegacyProviders(stored) {
		t.Fatal("expected legacy migration to activate openrouter and siliconflow")
	}
	if aiproviders.FindPreset("openrouter") == nil || aiproviders.FindPreset("siliconflow") == nil {
		t.Fatal("expected openrouter and siliconflow to be activated after legacy migration")
	}
	// amux 已内置，不再重复作为插件安装
	for _, it := range svc.Catalog().Items {
		if it.ID == "amux" || it.ID == "routerone" {
			t.Fatalf("built-in platform %q must not appear in plugin catalog", it.ID)
		}
	}
	// 幂等：第二次调用应不再执行
	if svc.MigrateLegacyProviders(stored) {
		t.Fatal("second migration call should be no-op")
	}
}

func TestImportDirBalanceValidationAndPresetSync(t *testing.T) {
	cleanupPluginsRuntime(t)
	t.Cleanup(func() { gwproviders.UnregisterProviderSpec("plugin:acme-bal") })
	svc := New(Deps{Root: t.TempDir()})

	goodDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(goodDir, "nomi-plugin.json"), []byte(`{
		"manifestVersion": 1,
		"kind": "model-provider",
		"id": "acme-bal",
		"name": "Acme Balance",
		"description": "Balance test",
		"author": "Dev",
		"license": "MIT",
		"version": "1.0.0",
		"provider": {
			"protocol": "openai-chat",
			"baseURL": "https://api.acme-bal.example.com/v1",
			"urls": { "chat": "https://api.acme-bal.example.com/v1" },
			"hosts": ["api.acme-bal.example.com"],
			"balance": {
				"url": "https://api.acme-bal.example.com/v1/credits",
				"mode": "subtract",
				"totalPath": "data.limit",
				"usedPath": "data.usage",
				"currency": "USD"
			}
		}
	}`), 0o644)
	if _, err := svc.ImportDir(goodDir); err != nil {
		t.Fatalf("ImportDir with valid balance failed: %v", err)
	}
	preset := aiproviders.FindPreset("acme-bal")
	if preset == nil {
		t.Fatal("expected acme-bal in FindPreset")
	}
	bal, _ := preset.Get("balance").(*u.Obj)
	if bal == nil || bal.Get("url") != "https://api.acme-bal.example.com/v1/credits" || bal.Get("mode") != "subtract" {
		t.Fatalf("unexpected preset balance: %+v", bal)
	}

	badDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(badDir, "nomi-plugin.json"), []byte(`{
		"manifestVersion": 1,
		"kind": "model-provider",
		"id": "acme-bal-bad",
		"name": "Acme Bad Balance",
		"description": "Balance test",
		"author": "Dev",
		"license": "MIT",
		"version": "1.0.0",
		"provider": {
			"protocol": "openai-chat",
			"baseURL": "https://api.acme-bal.example.com/v1",
			"urls": { "chat": "https://api.acme-bal.example.com/v1" },
			"hosts": ["api.acme-bal.example.com"],
			"balance": {
				"url": "http://api.acme-bal.example.com/credits",
				"headers": { "Cookie": "bad=1" }
			}
		}
	}`), 0o644)
	if _, err := svc.ImportDir(badDir); err == nil {
		t.Fatal("expected ImportDir with http/forbidden header balance to fail")
	}
}

func TestImportDirCodingPlanQuotaPresetSync(t *testing.T) {
	cleanupPluginsRuntime(t)
	t.Cleanup(func() { gwproviders.UnregisterProviderSpec("plugin:acme-coding") })
	svc := New(Deps{Root: t.TempDir()})

	goodDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(goodDir, "nomi-plugin.json"), []byte(`{
		"manifestVersion": 1,
		"kind": "model-provider",
		"id": "acme-coding",
		"name": "Acme Coding",
		"description": "Coding plan quota test",
		"author": "Dev",
		"license": "MIT",
		"version": "1.0.0",
		"provider": {
			"protocol": "openai-chat",
			"baseURL": "https://api.acme-coding.example.com/v1",
			"urls": { "chat": "https://api.acme-coding.example.com/v1" },
			"hosts": ["api.acme-coding.example.com"],
			"codingPlan": true,
			"balance": {
				"url": "https://api.acme-coding.example.com/v1/quota",
				"mode": "quota",
				"planPath": "data.plan",
				"windows": [
					{
						"id": "5h",
						"label": "5h",
						"windowMinutes": 300,
						"usedPercentPath": "data.pct"
					}
				]
			}
		}
	}`), 0o644)
	if _, err := svc.ImportDir(goodDir); err != nil {
		t.Fatalf("ImportDir with valid codingPlan quota failed: %v", err)
	}
	preset := aiproviders.FindPreset("acme-coding")
	if preset == nil || preset.Get("codingPlan") != true {
		t.Fatalf("expected codingPlan=true in preset, got %+v", preset)
	}
	bal, _ := preset.Get("balance").(*u.Obj)
	if bal == nil || bal.Get("mode") != "quota" || bal.Get("planPath") != "data.plan" {
		t.Fatalf("unexpected codingPlan balance preset: %+v", bal)
	}
	wins, _ := bal.Get("windows").([]any)
	if len(wins) != 1 {
		t.Fatalf("expected 1 quota window in preset, got %v", bal.Get("windows"))
	}

	// 空 quota mode（没有任何指标路径和 windows）必须被拦截
	badDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(badDir, "nomi-plugin.json"), []byte(`{
		"manifestVersion": 1,
		"kind": "model-provider",
		"id": "acme-coding-bad",
		"name": "Acme Bad Coding",
		"description": "Invalid quota test",
		"author": "Dev",
		"license": "MIT",
		"version": "1.0.0",
		"provider": {
			"protocol": "openai-chat",
			"baseURL": "https://api.acme-coding.example.com/v1",
			"urls": { "chat": "https://api.acme-coding.example.com/v1" },
			"hosts": ["api.acme-coding.example.com"],
			"balance": {
				"url": "https://api.acme-coding.example.com/v1/quota",
				"mode": "quota"
			}
		}
	}`), 0o644)
	if _, err := svc.ImportDir(badDir); err == nil {
		t.Fatal("expected ImportDir with empty quota spec to fail")
	}
}

func TestProviderPluginsMirrorFallbackAndThirdPartyUntouched(t *testing.T) {
	cleanupPluginsRuntime(t)
	t.Cleanup(func() {
		gwproviders.UnregisterProviderSpec("plugin:official-bundle")
		gwproviders.UnregisterProviderSpec("plugin:official-raw")
		gwproviders.UnregisterProviderSpec("plugin:third-raw")
	})
	t.Setenv(downloadmirror.BaseURLEnv, "")
	t.Setenv(CatalogURLEnv, "")

	const pinSHA = "0123456789abcdef0123456789abcdef01234567"
	makeManifest := func(id, host string) ([]byte, string) {
		m := Manifest{
			ManifestVersion: 1,
			ID:              id,
			Kind:            "model-provider",
			Version:         "1.0.0",
			Name:            id,
			Description:     "test provider plugin",
			Author:          "Test",
			License:         "MIT",
			Provider: &ProviderConfig{
				Protocol: "openai-chat",
				BaseURL:  "https://" + host + "/v1",
				URLs:     map[string]string{"chat": "https://" + host + "/v1"},
				Hosts:    []string{host},
			},
		}
		b, _ := json.Marshal(m)
		return b, sha256Hex(b)
	}

	rawOfficialManifest, rawOfficialSha := makeManifest("official-raw", "api.off-raw.example.com")
	rawThirdManifest, rawThirdSha := makeManifest("third-raw", "api.third-raw.example.com")

	bundleObj := BundlePayload{
		SchemaVersion: 1,
		ID:            "official-bundle",
		Kind:          "model-provider",
		Tier:          "official",
		Repo:          "nomi-agents/nomi-plugins",
		Commit:        pinSHA,
		Version:       "1.0.0",
		Name:          "Official Bundle",
		Description:   "official bundle plugin",
		Author:        "Nomi",
		License:       "MIT",
		Manifest: Manifest{
			ManifestVersion: 1,
			ID:              "official-bundle",
			Kind:            "model-provider",
			Version:         "1.0.0",
			Name:            "Official Bundle",
			Description:     "official bundle plugin",
			Author:          "Nomi",
			License:         "MIT",
			Provider: &ProviderConfig{
				Protocol: "openai-chat",
				BaseURL:  "https://api.off-bundle.example.com/v1",
				URLs:     map[string]string{"chat": "https://api.off-bundle.example.com/v1"},
				Hosts:    []string{"api.off-bundle.example.com"},
			},
		},
	}
	bundleBytes, _ := json.Marshal(bundleObj)
	bundleSha := sha256Hex(bundleBytes)

	originBundleURL := "https://github.com/nomi-agents/nomi-plugins/releases/download/v1.0.0/official-bundle.json"
	mirrorBundleURL := downloadmirror.PreferredURL(originBundleURL)
	originRawOfficialURL := "https://raw.githubusercontent.com/nomi-agents/nomi-plugins/" + pinSHA + "/plugins/official-raw/nomi-plugin.json"
	mirrorRawOfficialURL := downloadmirror.PreferredURL(originRawOfficialURL)
	thirdRawURL := "https://raw.githubusercontent.com/acme/community-plugins/" + pinSHA + "/plugins/third-raw/nomi-plugin.json"

	catalogBody, _ := json.Marshal(map[string]any{
		"schemaVersion": 1,
		"plugins": []map[string]any{
			{
				"schemaVersion": 1,
				"id":            "official-bundle",
				"kind":          "model-provider",
				"tier":          "official",
				"repo":          "nomi-agents/nomi-plugins",
				"commit":        pinSHA,
				"version":       "1.0.0",
				"name":          "Official Bundle",
				"description":   "official bundle plugin",
				"author":        "Nomi",
				"license":       "MIT",
				"bundleUrl":     originBundleURL,
				"bundleSha256":  bundleSha,
			},
			{
				"schemaVersion": 1,
				"id":            "official-raw",
				"kind":          "model-provider",
				"tier":          "official",
				"repo":          "nomi-agents/nomi-plugins",
				"commit":        pinSHA,
				"path":          "plugins/official-raw",
				"version":       "1.0.0",
				"name":          "Official Raw",
				"description":   "official raw plugin",
				"author":        "Nomi",
				"license":       "MIT",
				"sha256":        map[string]string{"nomi-plugin.json": rawOfficialSha},
			},
			{
				"schemaVersion": 1,
				"id":            "third-raw",
				"kind":          "model-provider",
				"tier":          "community",
				"repo":          "acme/community-plugins",
				"commit":        pinSHA,
				"path":          "plugins/third-raw",
				"version":       "1.0.0",
				"name":          "Third Raw",
				"description":   "third party raw plugin",
				"author":        "Acme",
				"license":       "MIT",
				"sha256":        map[string]string{"nomi-plugin.json": rawThirdSha},
			},
		},
	})

	var requests []string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			u := r.URL.String()
			requests = append(requests, u)
			var status = http.StatusOK
			var body []byte
			switch u {
			case DefaultCatalogURL:
				status = http.StatusBadGateway
				body = []byte("mirror down")
			case OriginCatalogURL:
				body = catalogBody
			case mirrorBundleURL:
				body = []byte(`{"bad":"bundle"}`)
			case originBundleURL:
				body = bundleBytes
			case mirrorRawOfficialURL:
				status = http.StatusServiceUnavailable
			case originRawOfficialURL:
				body = rawOfficialManifest
			case thirdRawURL:
				body = rawThirdManifest
			default:
				status = http.StatusNotFound
			}
			return &http.Response{
				StatusCode: status,
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewReader(body)),
			}, nil
		}),
	}

	svc := New(Deps{Root: t.TempDir(), Client: client})
	if svc.Catalog().Catalog != DefaultCatalogURL {
		t.Fatalf("expected default catalog URL %s, got %s", DefaultCatalogURL, svc.Catalog().Catalog)
	}
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog mirror fallback failed: %v", err)
	}
	if _, err := svc.Install(context.Background(), "official-bundle"); err != nil {
		t.Fatalf("Install official-bundle fallback failed: %v", err)
	}
	if _, err := svc.Install(context.Background(), "official-raw"); err != nil {
		t.Fatalf("Install official-raw fallback failed: %v", err)
	}
	if _, err := svc.Install(context.Background(), "third-raw"); err != nil {
		t.Fatalf("Install third-raw failed: %v", err)
	}
	for _, r := range requests {
		if r == downloadmirror.DefaultBaseURL+"/raw/acme/community-plugins/"+pinSHA+"/plugins/third-raw/nomi-plugin.json" {
			t.Fatalf("third-party repo must not be routed through download.withnomi.app: %s", r)
		}
	}
}
