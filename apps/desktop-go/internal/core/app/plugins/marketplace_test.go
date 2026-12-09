package plugins

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMarketplaceCatalogChecksumAndInstall(t *testing.T) {
	pkg := buildTestZip(t, map[string]string{
		"manifest.json":   `{"schemaVersion":1,"id":"mkt.demo","version":"1.0.0","name":{"en":"Market Demo"},"contributes":{"styles":["a.css"]}}`,
		"a.css":           `:root { --mkt: 1; }`,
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

	// Bad checksum rejected
	if _, err := svc.InstallFromMarketplace(context.Background(), "local-ok", catalog[0].DownloadURL, "0000bad"); !errors.Is(err, ErrChecksumMismatch) {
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
