package viewpage

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestMiddlewareServesPrecompressedAssets(t *testing.T) {
	src := []byte("console.log('hello world');")
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(src); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	assets := fstest.MapFS{
		"chat/assets/app.js.gz": {Data: buf.Bytes()},
	}
	h := Middleware(assets, "/chat/index.html")(http.NotFoundHandler())

	// Client accepts gzip
	req := httptest.NewRequest(http.MethodGet, "/chat/assets/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if !bytes.Equal(rec.Body.Bytes(), buf.Bytes()) {
		t.Fatalf("gzip body mismatch")
	}

	// Client does not accept gzip -> transparently gunzipped
	req2 := httptest.NewRequest(http.MethodGet, "/chat/assets/app.js", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec2.Code)
	}
	if got := rec2.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("unexpected Content-Encoding %q", got)
	}
	got, _ := io.ReadAll(rec2.Body)
	if !bytes.Equal(got, src) {
		t.Fatalf("gunzipped body = %q, want %q", got, src)
	}
}
