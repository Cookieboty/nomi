package igtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/media"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func videoSetup(t *testing.T, ref string) (tools.Definition, *[]imgCall, string) {
	t.Helper()
	calls := &[]imgCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var b map[string]any
		_ = json.Unmarshal(raw, &b)
		*calls = append(*calls, imgCall{r.URL.Path, r.Header.Clone(), b})
		_ = json.NewEncoder(w).Encode(map[string]any{"output": map[string]any{"task_id": "t1", "task_status": "FAILED", "message": "stop here"}})
	}))
	t.Cleanup(srv.Close)
	images := filepath.Join(t.TempDir(), "images")
	_ = os.MkdirAll(images, 0o755)
	_ = os.WriteFile(filepath.Join(images, "nomi-src.png"), png, 0o600)
	defs := VideoTools(VideoDeps{
		VideoRef: func() string { return ref },
		VideoProvider: func(id string) *ImageAccess {
			if id != "bailian" {
				return nil
			}
			return &ImageAccess{Info: media.ProviderInfo{ID: "bailian", PresetID: "dashscope", URLs: map[string]string{"chat": srv.URL + "/compatible-mode/v1"}}, KeyFor: func(string) string { return "k" }}
		},
		VideosDir: filepath.Join(t.TempDir(), "videos"),
		Images:    ImageDeps{ImagesDir: images},
		Sleep:     func(time.Duration) {},
	})
	return defs[0], calls, images
}

func TestVideoToolImageToVideoNeedsReferenceImage(t *testing.T) {
	tool, calls, _ := videoSetup(t, "bailian/wan2.6-i2v")
	_, err := tool.Execute(context.Background(), u.NewObj("prompt", "move"), tools.ExecContext{})
	if err == nil || !strings.Contains(err.Error(), "wan2.6-i2v") {
		t.Fatalf("i2v without a reference image should fail clearly, got %v", err)
	}
	if len(*calls) != 0 {
		t.Fatalf("should not call the provider: %v", *calls)
	}
	_, _ = tool.Execute(context.Background(), u.NewObj("prompt", "move", "reference_image", "chat-asset://images/nomi-src.png"), tools.ExecContext{ConversationID: "c1"})
	if len(*calls) != 1 {
		t.Fatalf("expected one provider call, got %d", len(*calls))
	}
	in, _ := (*calls)[0].body["input"].(map[string]any)
	if s, _ := in["img_url"].(string); !strings.HasPrefix(s, "data:image/png;base64,") {
		t.Fatalf("img_url missing: %v", in)
	}
}

func TestVideoToolTextToVideoWithoutReference(t *testing.T) {
	tool, calls, _ := videoSetup(t, "bailian/wan2.6-t2v")
	_, _ = tool.Execute(context.Background(), u.NewObj("prompt", "move", "duration_sec", float64(30)), tools.ExecContext{})
	if len(*calls) != 1 {
		t.Fatalf("expected one provider call, got %d", len(*calls))
	}
	in, _ := (*calls)[0].body["input"].(map[string]any)
	if _, ok := in["img_url"]; ok {
		t.Fatalf("t2v should not send img_url: %v", in)
	}
	params, _ := (*calls)[0].body["parameters"].(map[string]any)
	if d, _ := params["duration"].(float64); d != 15 {
		t.Fatalf("wan2.6 duration should clamp to 15, got %v", params["duration"])
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestVideoToolServiceErrorUsesVideoMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "upstream boom"}})
	}))
	t.Cleanup(srv.Close)
	defs := VideoTools(VideoDeps{
		VideoRef: func() string { return "bailian/wan2.6-t2v" },
		VideoProvider: func(id string) *ImageAccess {
			return &ImageAccess{Info: media.ProviderInfo{ID: id, PresetID: "dashscope", URLs: map[string]string{"chat": srv.URL + "/compatible-mode/v1"}}, KeyFor: func(string) string { return "k" }}
		},
		VideosDir: filepath.Join(t.TempDir(), "videos"),
	})
	_, err := defs[0].Execute(context.Background(), u.NewObj("prompt", "move"), tools.ExecContext{})
	want := i18n.T("electron.video.service-returned", 500, "upstream boom")
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestVideoToolPollHonorsContextCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"output": map[string]any{"task_id": "t1", "task_status": "RUNNING"}})
	}))
	t.Cleanup(srv.Close)
	d := VideoDeps{
		VideoRef: func() string { return "bailian/wan2.6-t2v" },
		VideoProvider: func(id string) *ImageAccess {
			return &ImageAccess{Info: media.ProviderInfo{ID: id, PresetID: "dashscope", URLs: map[string]string{"chat": srv.URL + "/compatible-mode/v1"}}, KeyFor: func(string) string { return "k" }}
		},
		VideosDir: filepath.Join(t.TempDir(), "videos"),
	}
	target := d.target()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	_, err := d.run(ctx, target, "move", "16:9", 5, nil)
	if err != context.Canceled {
		t.Fatalf("got %v, want context.Canceled", err)
	}
	if time.Since(start) >= time.Second {
		t.Fatalf("poll did not cancel promptly: %v", time.Since(start))
	}
}

func TestVideoDownloadContentLengthAndExtension(t *testing.T) {
	lookup := func(string) ([]security.LookupAddress, error) {
		return []security.LookupAddress{{Address: "93.184.216.34", Family: 4}}, nil
	}
	dir := filepath.Join(t.TempDir(), "videos")
	tooLarge := VideoDeps{
		VideosDir: dir,
		LookupAll: lookup,
		Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: maxVideoBytes + 1,
				Header:        http.Header{"Content-Type": []string{"video/mp4"}},
				Body:          io.NopCloser(strings.NewReader("")),
			}, nil
		})},
	}
	_, err := tooLarge.downloadVideo(context.Background(), media.Video{URL: "https://example.com/big.mp4", Mime: "video/mp4"})
	if err == nil || err.Error() != i18n.T("electron.video.too-large") {
		t.Fatalf("too large got %v", err)
	}

	okDeps := VideoDeps{
		VideosDir: dir,
		LookupAll: lookup,
		Now:       func() time.Time { return time.UnixMilli(1_700_000_000_000) },
		Client: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"video/webm; codecs=vp9"}},
				Body:       io.NopCloser(strings.NewReader("WEBM")),
			}, nil
		})},
	}
	name, err := okDeps.downloadVideo(context.Background(), media.Video{URL: "https://example.com/clip.webm"})
	if err != nil {
		t.Fatalf("download failed: %v", err)
	}
	if !strings.HasPrefix(name, "nomi-") || !strings.HasSuffix(name, ".webm") {
		t.Fatalf("unexpected filename: %q", name)
	}
	wantPrefix := "nomi-" + strconv.FormatInt(1_700_000_000_000, 36) + "-"
	if !strings.HasPrefix(name, wantPrefix) {
		t.Fatalf("filename did not use injected Now: %q (want prefix %q)", name, wantPrefix)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != name {
		t.Fatalf("unexpected dir entries: %v, err=%v", entries, err)
	}
}
