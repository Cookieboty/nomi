package viewpage

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
)

var staticMIMEByExt = map[string]string{
	".js":   "text/javascript; charset=utf-8",
	".mjs":  "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".svg":  "image/svg+xml",
	".json": "application/json; charset=utf-8",
	".wasm": "application/wasm",
}

func acceptsGzip(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip")
}

func staticContentType(p string) string {
	ext := strings.ToLower(path.Ext(p))
	if ct, ok := staticMIMEByExt[ext]; ok {
		return ct
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

// servePrecompressed serves <asset>.gz when present in assets.
// Returns true if the request was handled.
func servePrecompressed(assets fs.FS, w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if clean == "" || strings.HasSuffix(clean, ".gz") || strings.Contains(clean, "..") {
		return false
	}
	gzPath := clean + ".gz"
	gzData, err := fs.ReadFile(assets, gzPath)
	if err != nil {
		return false
	}
	w.Header().Set("Content-Type", staticContentType(clean))
	w.Header().Add("Vary", "Accept-Encoding")
	if acceptsGzip(r) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(gzData)))
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return true
		}
		_, _ = w.Write(gzData)
		return true
	}
	zr, err := gzip.NewReader(bytes.NewReader(gzData))
	if err != nil {
		return false
	}
	defer func() { _ = zr.Close() }()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return false
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(raw)))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return true
	}
	_, _ = w.Write(raw)
	return true
}
