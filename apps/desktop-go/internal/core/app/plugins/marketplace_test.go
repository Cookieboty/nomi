package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMarketplaceCatalogChecksumAndInstall(t *testing.T) {
	pkg := buildTestZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"id":"mkt.demo","version":"1.0.0","name":{"en":"Market Demo"},"contributes":{"styles":["a.css"]}}`,
		"a.css":         `:root { --mkt: 1; }`,
	})
	sum := sha256.Sum256(pkg)
	validSha := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"plugins": []map[string]any{
					{
						"id":          "mkt.demo",
						"version":     "1.0.0",
						"name":        map[string]string{"en": "Market Demo"},
						"downloadUrl": srv.URL + "/mkt.demo.nomiplugin",
						"sha256":      validSha,
						"tier":        "sandboxed",
					},
				},
			})
		case "/mkt.demo.nomiplugin":
			_, _ = w.Write(pkg)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := New(t.TempDir(), nil)

	// AllowLoopback=false 时直接拒绝注册 http://127.0.0.1 源
	if _, err := svc.SaveMarketplaceSource(MarketplaceSource{
		ID:            "local-blocked",
		Name:          "Local Blocked",
		URL:           srv.URL + "/catalog.json",
		Enabled:       true,
		AllowLoopback: false,
	}); !errors.Is(err, ErrInvalidMarketplace) {
		t.Fatalf("expected ErrInvalidMarketplace for loopback http without AllowLoopback, got %v", err)
	}

	// 已保存但被阻止（例如从旧配置升级遗留或指向 https://localhost）时，InstallFromMarketplace 返回 ErrMarketplaceBlocked
	if _, err := svc.SaveMarketplaceSource(MarketplaceSource{
		ID:            "local-blocked",
		Name:          "Local Blocked",
		URL:           "https://127.0.0.1/catalog.json",
		Enabled:       true,
		AllowLoopback: false,
	}); err != nil {
		t.Fatalf("SaveMarketplaceSource https loopback failed: %v", err)
	}
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-blocked", "mkt.demo", "1.0.0"); !errors.Is(err, ErrMarketplaceBlocked) {
		t.Fatalf("expected ErrMarketplaceBlocked, got %v", err)
	}

	// Enabled with AllowLoopback=true
	_, err := svc.SaveMarketplaceSource(MarketplaceSource{
		ID:            "local-ok",
		Name:          "Local OK",
		URL:           srv.URL + "/catalog.json",
		Enabled:       true,
		AllowLoopback: true,
	})
	if err != nil {
		t.Fatalf("SaveMarketplaceSource local-ok failed: %v", err)
	}

	catalog, err := svc.MarketplaceCatalog(context.Background())
	if err != nil || len(catalog.Entries) != 1 || catalog.Entries[0].ID != "mkt.demo" {
		t.Fatalf("unexpected catalog: err=%v catalog=%+v", err, catalog)
	}
	if len(catalog.Sources) != 2 {
		t.Fatalf("expected 2 source statuses, got %+v", catalog.Sources)
	}

	// 未知插件 ID 被拒绝
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-ok", "mkt.unknown", "1.0.0"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown plugin, got %v", err)
	}

	// 版本不匹配被拒绝
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-ok", "mkt.demo", "9.9.9"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for unknown version, got %v", err)
	}

	// 从受信任目录解析下载并验证 sha256 与 manifest 身份后干净安装（sandboxed 默认禁用）
	inst, err := svc.InstallFromMarketplace(context.Background(), "local-ok", "mkt.demo", "1.0.0")
	if err != nil || inst.ID != "mkt.demo" || len(inst.ResolvedStyles) != 1 || inst.Enabled {
		t.Fatalf("InstallFromMarketplace failed or expected disabled by default: err=%v inst=%+v", err, inst)
	}

	// 清理 local-blocked，避免影响其它测试
	if err := svc.DeleteMarketplaceSource("local-blocked"); err != nil {
		t.Fatalf("DeleteMarketplaceSource failed: %v", err)
	}
}

func TestMarketplaceRejectsBadShaMismatchAndHttpNonLoopback(t *testing.T) {
	pkgOK := buildTestZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"id":"mkt.ok","version":"1.0.0","name":{"en":"OK"}}`,
	})
	sumOK := sha256.Sum256(pkgOK)
	validSha := hex.EncodeToString(sumOK[:])

	pkgMismatch := buildTestZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"id":"mkt.imposter","version":"1.0.0","name":{"en":"Imposter"}}`,
	})
	sumMismatch := sha256.Sum256(pkgMismatch)
	mismatchSha := hex.EncodeToString(sumMismatch[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"plugins": []map[string]any{
					{
						"id": "mkt.badsha", "version": "1.0.0",
						"name":        map[string]string{"en": "BadSha"},
						"downloadUrl": srv.URL + "/ok.nomiplugin",
						"sha256":      strings.Repeat("0", 64),
					},
					{
						"id": "mkt.mismatch", "version": "1.0.0",
						"name":        map[string]string{"en": "Mismatch"},
						"downloadUrl": srv.URL + "/mismatch.nomiplugin",
						"sha256":      mismatchSha,
					},
					{
						"id": "mkt.http", "version": "1.0.0",
						"name":        map[string]string{"en": "PlainHTTP"},
						"downloadUrl": "http://example.com/plain.nomiplugin",
						"sha256":      validSha,
					},
				},
			})
		case "/ok.nomiplugin":
			_, _ = w.Write(pkgOK)
		case "/mismatch.nomiplugin":
			_, _ = w.Write(pkgMismatch)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := New(t.TempDir(), nil)
	if _, err := svc.SaveMarketplaceSource(MarketplaceSource{
		ID: "local-sec", Name: "Local", URL: srv.URL + "/catalog.json", Enabled: true, AllowLoopback: true,
	}); err != nil {
		t.Fatal(err)
	}

	// 错误 sha256 被拒绝
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-sec", "mkt.badsha", "1.0.0"); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}
	// catalog 中 http://example.com 被 decodeCatalogPayload 过滤丢弃
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-sec", "mkt.http", "1.0.0"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected non-loopback http entry dropped from catalog (ErrNotFound), got %v", err)
	}
	// zip 内 manifest.id 与 catalog id 不一致被拒绝
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-sec", "mkt.mismatch", "1.0.0"); !errors.Is(err, ErrInvalidMarketplace) {
		t.Fatalf("expected ErrInvalidMarketplace on manifest identity mismatch, got %v", err)
	}
}

func TestMarketplaceBlocksPrivateAndRedirect(t *testing.T) {
	pkg := buildTestZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"id":"mkt.ssrf","version":"1.0.0","name":{"en":"SSRF"},"contributes":{"styles":["a.css"]}}`,
		"a.css":         `:root{--x:1}`,
	})
	sum := sha256.Sum256(pkg)
	validSha := hex.EncodeToString(sum[:])

	pkgRedirLoop := buildTestZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"id":"mkt.redir-loop","version":"1.0.0","name":{"en":"RedirLoop"},"contributes":{"styles":["a.css"]}}`,
		"a.css":         `:root{--x:2}`,
	})
	sumRedirLoop := sha256.Sum256(pkgRedirLoop)
	redirLoopSha := hex.EncodeToString(sumRedirLoop[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.nomiplugin":
			_, _ = w.Write(pkg)
		case "/redir-loop.nomiplugin":
			_, _ = w.Write(pkgRedirLoop)
		case "/redir-private":
			http.Redirect(w, r, "http://10.0.0.1/secret.nomiplugin", http.StatusFound)
		case "/redir-loopback":
			http.Redirect(w, r, srv.URL+"/redir-loop.nomiplugin", http.StatusFound)
		case "/catalog.json":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": "mkt.ssrf", "version": "1.0.0",
					"name":        map[string]string{"en": "SSRF"},
					"downloadUrl": srv.URL + "/ok.nomiplugin",
					"sha256":      validSha,
				},
				{
					"id": "mkt.redir-priv", "version": "1.0.0",
					"name":        map[string]string{"en": "RedirPriv"},
					"downloadUrl": srv.URL + "/redir-private",
					"sha256":      validSha,
				},
				{
					"id": "mkt.redir-loop", "version": "1.0.0",
					"name":        map[string]string{"en": "RedirLoop"},
					"downloadUrl": srv.URL + "/redir-loopback",
					"sha256":      redirLoopSha,
				},
				{
					"id": "mkt.priv-direct", "version": "1.0.0",
					"name":        map[string]string{"en": "PrivDirect"},
					"downloadUrl": "http://192.168.1.10/x.nomiplugin",
					"sha256":      validSha,
				},
				{
					"id": "mkt.nosha", "version": "1.0.0",
					"name":        map[string]string{"en": "NoSha"},
					"downloadUrl": srv.URL + "/ok.nomiplugin",
					"sha256":      "",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := New(t.TempDir(), nil)
	_, err := svc.SaveMarketplaceSource(MarketplaceSource{
		ID: "local-ok", Name: "Local", URL: srv.URL + "/catalog.json", Enabled: true, AllowLoopback: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.SaveMarketplaceSource(MarketplaceSource{
		ID: "local-down", Name: "Down", URL: "http://127.0.0.1:1/unreachable.json", Enabled: true, AllowLoopback: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	catalog, err := svc.MarketplaceCatalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// mkt.nosha 与 mkt.priv-direct 均在 decodeCatalogPayload 被过滤，剩余 3 条；local-down 报错不阻断 local-ok
	if len(catalog.Entries) != 3 {
		t.Fatalf("unexpected catalog entries (expected 3): %+v", catalog.Entries)
	}
	if len(catalog.Sources) != 2 {
		t.Fatalf("expected 2 source statuses, got %+v", catalog.Sources)
	}

	// Direct private IP entry dropped from catalog (not found)
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-ok", "mkt.priv-direct", "1.0.0"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected private IP entry rejected, got %v", err)
	}

	// Redirect to private IP blocked
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-ok", "mkt.redir-priv", "1.0.0"); !errors.Is(err, ErrMarketplaceBlocked) {
		t.Fatalf("expected redirect-to-private blocked, got %v", err)
	}

	// Redirect to allowed loopback source still works
	inst, err := svc.InstallFromMarketplace(context.Background(), "local-ok", "mkt.redir-loop", "1.0.0")
	if err != nil || inst.ID != "mkt.redir-loop" {
		t.Fatalf("redirect to loopback install failed: err=%v inst=%+v", err, inst)
	}
}

func TestWorkbenchAssetsResolvedFromEnabledPlugin(t *testing.T) {
	svc := New(t.TempDir(), nil)
	pkg := buildTestZip(t, map[string]string{
		"manifest.json": `{
			"schemaVersion":1,"id":"pack.look","version":"1.0.0","name":{"en":"Look"},
			"contributes":{
				"backgrounds":["backgrounds/background.json"],
				"layouts":["layouts/preset-1.json"],
				"themes":["themes/theme-1.json"],
				"skills":["skills/demo"],
				"mcpServers":["mcp/demo.json"],
				"characters":["characters/hero"]
			}
		}`,
		"backgrounds/background.json":   `{"enabled":true,"layers":[{"id":"l1","name":"Bg","kind":"image","src":"backgrounds/media/bg.png","opacity":1,"blur":0,"speed":1,"interactive":false,"playbackRate":1}],"scoped":[]}`,
		"backgrounds/media/bg.png":      "fakepng",
		"layouts/preset-1.json":         `{"id":"glass","name":"Glass","messageStyle":"card","density":"compact","glassBlur":10,"surfaceOpacity":0.8,"radiusScale":1,"hideTitlebar":false,"hideSidebar":false,"hideRail":false,"hideSideWorkspace":false,"sidebarPosition":"left","composerPosition":"bottom","maxContentWidth":0}`,
		"themes/theme-1.json":           `{"format":1,"name":{"en":"Plugin Theme","zh":"插件主题"},"base":"dark","seeds":{"accent":"#112233","background":"#000000","surface":"#111111","text":"#eeeeee"}}`,
		"skills/demo/SKILL.md":          "---\nname: demo\ndescription: Demo skill\n---\n\nHi\n",
		"mcp/demo.json":                 `{"name":"Demo MCP","transport":"stdio","command":"echo","args":["hi"]}`,
		"characters/hero/manifest.json": `{"id":"hero"}`,
	})
	inst, err := svc.InstallData(pkg)
	if err != nil {
		t.Fatalf("InstallData: %v", err)
	}
	if inst.Enabled {
		t.Fatal("mcpServers/sandboxed plugin must default to disabled before grant")
	}
	if _, err := svc.SetEnabled("pack.look", true); !errors.Is(err, ErrPermissionRequired) {
		t.Fatalf("expected ErrPermissionRequired before Grant, got %v", err)
	}
	if _, err := svc.Grant("pack.look", nil); err != nil {
		t.Fatalf("Grant: %v", err)
	}
	if _, err := svc.SetEnabled("pack.look", true); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	bgs := svc.ActiveBackgroundAssets()
	if len(bgs) != 1 || !strings.Contains(bgs[0].RawJSON, "plugin://pack.look/backgrounds/media/bg.png") {
		t.Fatalf("background media not rewritten: %+v", bgs)
	}
	if got := svc.ActiveLayoutAssets(); len(got) != 1 {
		t.Fatalf("layouts: %+v", got)
	}
	if got := svc.ActiveThemeAssets(); len(got) != 1 {
		t.Fatalf("themes: %+v", got)
	}
	if got := svc.ActiveSkillAssets(); len(got) != 1 || got[0].Name != "demo" {
		t.Fatalf("skills: %+v", got)
	}
	if got := svc.ActiveMcpAssets(); len(got) != 1 {
		t.Fatalf("mcp: %+v", got)
	}
	if got := svc.ActiveCharacterAssets(); len(got) != 1 {
		t.Fatalf("characters: %+v", got)
	}

	// Disable clears active assets
	if _, err := svc.SetEnabled("pack.look", false); err != nil {
		t.Fatal(err)
	}
	if len(svc.ActiveBackgroundAssets()) != 0 || len(svc.ActiveSkillAssets()) != 0 {
		t.Fatal("disabled plugin should contribute nothing")
	}
}

func TestMarketplaceDialBlocksResolvedLoopback(t *testing.T) {
	dial := marketplaceDialContext(false)
	_, err := dial(context.Background(), "tcp", "localhost:9")
	if !errors.Is(err, ErrMarketplaceBlocked) {
		t.Fatalf("localhost should be blocked when loopback is not allowed, got %v", err)
	}
	dial = marketplaceDialContext(true)
	conn, err := dial(context.Background(), "tcp", "127.0.0.1:9")
	if conn != nil {
		_ = conn.Close()
	}
	if errors.Is(err, ErrMarketplaceBlocked) {
		t.Fatal("explicit loopback source should not be blocked by the dial guard")
	}
}
