package assetproto

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const StudioAssetScheme = "studio-asset"

var studioDocIDRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$`)

var studioAssetMime = map[string]string{
	".png":   "image/png",
	".jpg":   "image/jpeg",
	".jpeg":  "image/jpeg",
	".webp":  "image/webp",
	".gif":   "image/gif",
	".avif":  "image/avif",
	".svg":   "image/svg+xml",
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".md":    "text/markdown; charset=utf-8",
	".txt":   "text/plain; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".woff":  "font/woff",
	".woff2": "font/woff2",
	".ttf":   "font/ttf",
	".otf":   "font/otf",
}

// StudioMimeFor returns the allowed MIME type for studio-asset:// resources.
func StudioMimeFor(file string) string {
	return studioAssetMime[strings.ToLower(extname(file))]
}

// ResolveStudioAssetURL resolves studio-asset://<docId>/<relPath> within a verified document root.
func ResolveStudioAssetURL(rawURL string, resolveDocRoot func(docID string) (string, bool)) string {
	if resolveDocRoot == nil {
		return ""
	}
	u, ok := parseURL(rawURL)
	if !ok || u.Protocol != StudioAssetScheme+":" || !studioDocIDRe.MatchString(u.Hostname) {
		return ""
	}
	root, found := resolveDocRoot(u.Hostname)
	if !found || root == "" {
		return ""
	}
	return resolveSafeRel(root, u.Pathname, StudioMimeFor)
}

// ServeStudioAsset serves read-only studio-asset://<docId>/... assets with strict CSP on HTML/SVG.
func ServeStudioAsset(w http.ResponseWriter, r *http.Request, rawURL string, resolveDocRoot func(docID string) (string, bool)) {
	file := ResolveStudioAssetURL(rawURL, resolveDocRoot)
	var f *os.File
	var st os.FileInfo
	var err error
	if file != "" {
		if f, err = os.Open(file); err == nil {
			defer f.Close()
			st, err = f.Stat()
		}
	}
	if file == "" || err != nil || st.IsDir() {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("not found"))
		return
	}
	ct := StudioMimeFor(file)
	if ct == "" {
		ct = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", ct)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	ext := strings.ToLower(extname(file))
	if ext == ".html" || ext == ".htm" || ext == ".svg" {
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data: blob:; style-src 'unsafe-inline'; font-src 'self' data:;")
	}
	http.ServeContent(w, r, filepath.Base(file), st.ModTime(), f)
}
