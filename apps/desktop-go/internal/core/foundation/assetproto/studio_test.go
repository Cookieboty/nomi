package assetproto

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServeStudioAssetSecurityAndCSP(t *testing.T) {
	docRoot := t.TempDir()
	assetsDir := filepath.Join(docRoot, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "screen.html"), []byte("<!doctype html><h1>hi</h1>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "thumb.png"), []byte("PNG"), 0o600); err != nil {
		t.Fatal(err)
	}

	outside := filepath.Join(t.TempDir(), "secret.html")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outside, filepath.Join(assetsDir, "escape.html"))

	resolve := func(docID string) (string, bool) {
		if docID == "doc_123" {
			return docRoot, true
		}
		return "", false
	}

	mw := MiddlewareWithReq(map[string]func(http.ResponseWriter, *http.Request, string){
		StudioAssetScheme: func(w http.ResponseWriter, r *http.Request, rawURL string) {
			ServeStudioAsset(w, r, rawURL, resolve)
		},
	})(http.NotFoundHandler())

	// Valid HTML gets strict CSP + nosniff.
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, httptest.NewRequest("GET", "/__scheme/studio-asset/doc_123/assets/screen.html", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("missing strict CSP on studio html: %q", rec.Header().Get("Content-Security-Policy"))
	}

	// Traversal -> 404.
	trav := httptest.NewRecorder()
	mw.ServeHTTP(trav, httptest.NewRequest("GET", "/__scheme/studio-asset/doc_123/../secret.html", nil))
	if trav.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on traversal, got %d", trav.Code)
	}

	// Unknown doc -> 404.
	unk := httptest.NewRecorder()
	mw.ServeHTTP(unk, httptest.NewRequest("GET", "/__scheme/studio-asset/doc_missing/assets/thumb.png", nil))
	if unk.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown doc, got %d", unk.Code)
	}

	// Disallowed ext (.js) -> 404.
	jsRec := httptest.NewRecorder()
	mw.ServeHTTP(jsRec, httptest.NewRequest("GET", "/__scheme/studio-asset/doc_123/assets/run.js", nil))
	if jsRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on disallowed ext, got %d", jsRec.Code)
	}

	// Symlink escape -> 404 (if symlink creation was permitted by OS).
	if _, err := os.Lstat(filepath.Join(assetsDir, "escape.html")); err == nil {
		escRec := httptest.NewRecorder()
		mw.ServeHTTP(escRec, httptest.NewRequest("GET", "/__scheme/studio-asset/doc_123/assets/escape.html", nil))
		if escRec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 on symlink escape, got %d", escRec.Code)
		}
	}
}
