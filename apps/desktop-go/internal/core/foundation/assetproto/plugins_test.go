package assetproto

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolvePluginAssetURL(t *testing.T) {
	tmp := t.TempDir()
	pluginRoot := filepath.Join(tmp, "demo-plugin")
	outsideDir := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(filepath.Join(pluginRoot, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	htmlPath := filepath.Join(pluginRoot, "ui", "index.html")
	if err := os.WriteFile(htmlPath, []byte("<h1>ok</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginRoot, "evil.exe"), []byte("mz"), 0o644); err != nil {
		t.Fatal(err)
	}

	resolveRoot := func(id string) string {
		if id == "studio.demo" {
			return pluginRoot
		}
		return ""
	}

	got := ResolvePluginAssetURL("plugin://studio.demo/ui/index.html", resolveRoot)
	if got == "" || !strings.HasSuffix(got, filepath.Join("ui", "index.html")) {
		t.Fatalf("expected resolved html path, got %q", got)
	}

	bad := []string{
		"plugin://studio.demo/../outside/secret.txt",
		"plugin://studio.demo/ui/%2e%2e/../../outside/secret.txt",
		"plugin://studio.demo/evil.exe",
		"plugin://UNKNOWN/ui/index.html",
		"plugin://other.id/ui/index.html",
		"plugin://studio.demo/ui/index.html\x00.png",
	}
	for _, u := range bad {
		if res := ResolvePluginAssetURL(u, resolveRoot); res != "" {
			t.Errorf("ResolvePluginAssetURL(%q) = %q, want empty", u, res)
		}
	}

	if runtime.GOOS != "windows" {
		link := filepath.Join(pluginRoot, "ui", "escape.html")
		if err := os.Symlink(outsideFile, link); err == nil {
			if res := ResolvePluginAssetURL("plugin://studio.demo/ui/escape.html", resolveRoot); res != "" {
				t.Errorf("symlink escape should be rejected, got %q", res)
			}
		}
	}
}

func TestServePluginAssetCSPAndRange(t *testing.T) {
	tmp := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmp, "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "ui", "bg.html"), []byte("<!doctype html><body>bg</body>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "loop.mp4"), []byte("0123456789abcdef"), 0o644); err != nil {
		t.Fatal(err)
	}

	mw := MiddlewareWithReq(map[string]func(http.ResponseWriter, *http.Request, string){
		PluginScheme: func(w http.ResponseWriter, r *http.Request, rawURL string) {
			ServePluginAsset(w, r, rawURL, func(id string) string {
				if id == "pack.test" {
					return tmp
				}
				return ""
			})
		},
		WorkbenchAssetScheme: func(w http.ResponseWriter, r *http.Request, rawURL string) {
			ServeWorkbenchAsset(w, r, tmp, rawURL)
		},
	})(http.NotFoundHandler())

	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, httptest.NewRequest("GET", "/__scheme/plugin/pack.test/ui/bg.html", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("html status = %d", rec.Code)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing nosniff header")
	}
	csp := rec.Header().Get("Content-Security-Policy")
	for _, directive := range []string{"connect-src 'none'", "form-action 'none'", "base-uri 'none'", "frame-src 'self'"} {
		if !strings.Contains(csp, directive) {
			t.Fatalf("missing directive %q in CSP header: %q", directive, csp)
		}
	}

	req := httptest.NewRequest("GET", "/__scheme/workbench-asset/media/loop.mp4", nil)
	req.Header.Set("Range", "bytes=2-5")
	rangeRec := httptest.NewRecorder()
	mw.ServeHTTP(rangeRec, req)
	if rangeRec.Code != http.StatusPartialContent || rangeRec.Body.String() != "2345" {
		t.Fatalf("range response code=%d body=%q", rangeRec.Code, rangeRec.Body.String())
	}
}
