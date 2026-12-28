package assetproto

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestServeChatAssetVideoRange(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "videos"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "videos", "a.mp4"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "images", "a.png"), []byte("PNGDATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	get := func(u string, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "http://nomi.local/", nil)
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		ServeChatAssetRequest(w, req, root, "", u)
		return w
	}
	w := get("chat-asset://videos/a.mp4", map[string]string{"Range": "bytes=2-5"})
	if w.Code != http.StatusPartialContent || w.Body.String() != "2345" {
		t.Fatalf("range: %d %q", w.Code, w.Body.String())
	}
	if w.Header().Get("Content-Range") != "bytes 2-5/10" || w.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("headers: %v", w.Header())
	}
	if w.Header().Get("Access-Control-Allow-Origin") != "*" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("chat headers lost: %v", w.Header())
	}
	w = get("chat-asset://videos/a.mp4", map[string]string{"Range": "bytes=-3"})
	if w.Code != http.StatusPartialContent || w.Body.String() != "789" {
		t.Fatalf("suffix range: %d %q", w.Code, w.Body.String())
	}
	w = get("chat-asset://videos/a.mp4", nil)
	if w.Code != http.StatusOK || w.Body.String() != "0123456789" || w.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("full: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	w = get("chat-asset://videos/a.mp4", map[string]string{"Range": "bytes=50-60"})
	if w.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("bad range: %d", w.Code)
	}
	// 图片带 Range 仍整读返回 200
	w = get("chat-asset://images/a.png", map[string]string{"Range": "bytes=1-2"})
	if w.Code != http.StatusOK || w.Body.String() != "PNGDATA" {
		t.Fatalf("image: %d %q", w.Code, w.Body.String())
	}
	// 缺失 / 越界仍 404
	for _, u := range []string{"chat-asset://videos/missing.mp4", "chat-asset://videos/../images/a.png"} {
		if w = get(u, map[string]string{"Range": "bytes=0-1"}); w.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", u, w.Code)
		}
	}
	// 区域与扩展名绑定：即使磁盘上存在，也不允许跨区域类型读取
	if err := os.WriteFile(filepath.Join(root, "images", "a.mp4"), []byte("MP4"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "videos", "a.png"), []byte("PNG"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"chat-asset://images/a.mp4", "chat-asset://videos/a.png"} {
		if w = get(u, nil); w.Code != http.StatusNotFound {
			t.Fatalf("%s should be 404, got %d", u, w.Code)
		}
	}
}
