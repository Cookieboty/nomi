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

	// Loopback blocked by default
	_, err := svc.SaveMarketplaceSource(MarketplaceSource{
		ID:            "local-blocked",
		Name:          "Local Blocked",
		URL:           srv.URL + "/catalog.json",
		Enabled:       true,
		AllowLoopback: false,
	})
	if err != nil {
		t.Fatalf("SaveMarketplaceSource failed: %v", err)
	}
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-blocked", srv.URL+"/mkt.demo.nomiplugin", validSha); !errors.Is(err, ErrMarketplaceBlocked) {
		t.Fatalf("expected ErrMarketplaceBlocked, got %v", err)
	}

	// Enabled with AllowLoopback=true
	_, err = svc.SaveMarketplaceSource(MarketplaceSource{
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
	if err != nil || len(catalog) != 1 || catalog[0].ID != "mkt.demo" {
		t.Fatalf("unexpected catalog: err=%v entries=%+v", err, catalog)
	}

	// Empty checksum rejected
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-ok", catalog[0].DownloadURL, ""); !errors.Is(err, ErrChecksumRequired) {
		t.Fatalf("expected ErrChecksumRequired, got %v", err)
	}

	// Bad checksum rejected
	badSha := strings.Repeat("0", 64)
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-ok", catalog[0].DownloadURL, badSha); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}

	// Valid checksum installs plugin cleanly
	inst, err := svc.InstallFromMarketplace(context.Background(), "local-ok", catalog[0].DownloadURL, catalog[0].Sha256)
	if err != nil || inst.ID != "mkt.demo" || len(inst.ResolvedStyles) != 1 {
		t.Fatalf("InstallFromMarketplace failed: err=%v inst=%+v", err, inst)
	}

	if err := svc.DeleteMarketplaceSource("local-blocked"); err != nil {
		t.Fatalf("DeleteMarketplaceSource failed: %v", err)
	}
}

func TestMarketplaceBlocksPrivateAndRedirect(t *testing.T) {
	pkg := buildTestZip(t, map[string]string{
		"manifest.json": `{"schemaVersion":1,"id":"mkt.ssrf","version":"1.0.0","name":{"en":"SSRF"},"contributes":{"styles":["a.css"]}}`,
		"a.css":         `:root{--x:1}`,
	})
	sum := sha256.Sum256(pkg)
	validSha := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.nomiplugin":
			_, _ = w.Write(pkg)
		case "/redir-private":
			http.Redirect(w, r, "http://10.0.0.1/secret.nomiplugin", http.StatusFound)
		case "/redir-loopback":
			http.Redirect(w, r, srv.URL+"/ok.nomiplugin", http.StatusFound)
		case "/catalog.json":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": "mkt.ssrf", "version": "1.0.0",
					"name":        map[string]string{"en": "SSRF"},
					"downloadUrl": srv.URL + "/ok.nomiplugin",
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

	catalog, err := svc.MarketplaceCatalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) != 1 || catalog[0].ID != "mkt.ssrf" {
		t.Fatalf("catalog should drop entries without sha256, got %+v", catalog)
	}

	// Direct private IP download blocked even with AllowLoopback
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-ok", "http://192.168.1.10/x.nomiplugin", validSha); !errors.Is(err, ErrMarketplaceBlocked) {
		t.Fatalf("expected private IP blocked, got %v", err)
	}

	// Redirect to private IP blocked
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-ok", srv.URL+"/redir-private", validSha); !errors.Is(err, ErrMarketplaceBlocked) {
		t.Fatalf("expected redirect-to-private blocked, got %v", err)
	}

	// Redirect to allowed loopback source still works
	inst, err := svc.InstallFromMarketplace(context.Background(), "local-ok", srv.URL+"/redir-loopback", validSha)
	if err != nil || inst.ID != "mkt.ssrf" {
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
	if _, err := svc.InstallData(pkg); err != nil {
		t.Fatalf("InstallData: %v", err)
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
