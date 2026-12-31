package updates

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/downloadmirror"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

func TestCompareVersions(t *testing.T) {
	for _, c := range []struct {
		a, b string
		w    int
	}{{"2.0.5", "2.0.4", 1}, {"2.0.5", "2.0.5", 0}, {"v2.1.0", "2.0.9", 1}, {"2.0.5-beta.1", "2.0.5", -1}, {"2.0.10", "2.0.9", 1}} {
		if g := CompareVersions(c.a, c.b); g != c.w {
			t.Errorf("%s vs %s = %d", c.a, c.b, g)
		}
	}
}

func TestGitHubUpdater(t *testing.T) {
	body := []byte("installer-bytes")
	sum := sha256.Sum256(body)
	status, sha := 200, hex.EncodeToString(sum[:])
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest-go.json":
			if status != 200 {
				w.WriteHeader(status)
				return
			}
			fmt.Fprintf(w, `{"schemaVersion":1,"version":"2.0.6","tag":"v2.0.6","platforms":{"k":{"file":"Nomi.AppImage","url":"%s/f","size":%d,"sha256":"%s"}}}`, srv.URL, len(body), sha)
		case "/f":
			w.Write(body)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	g := &GitHubUpdater{URL: srv.URL + "/latest-go.json", Version: func() string { return "2.0.5" }, CacheDir: dir, PlatformKey: func() string { return "k" }}
	var log []string
	g.On(UpdaterEvents{
		CheckingForUpdate:  func() { log = append(log, "checking") },
		UpdateAvailable:    func(i UpdateInfo) { log = append(log, "available "+i.Version+" "+*i.ReleaseName.V) },
		UpdateNotAvailable: func() { log = append(log, "none") },
		DownloadProgress:   func(p ProgressInfo) { log = append(log, fmt.Sprintf("progress %.0f", p.Percent)) },
		UpdateDownloaded:   func(i UpdateInfo) { log = append(log, "downloaded") },
	})
	if _, err := g.CheckForUpdates(); err != nil {
		t.Fatal(err)
	}
	if err := g.DownloadUpdate(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Nomi.AppImage")); string(b) != string(body) {
		t.Fatalf("file %q", b)
	}
	want := "[checking available 2.0.6 v2.0.6 progress 100 downloaded]"
	if fmt.Sprint(log) != want {
		t.Fatalf("log %v", log)
	}
	// 缓存命中：不再下载
	log = nil
	if err := g.DownloadUpdate(); err != nil || fmt.Sprint(log) != "[downloaded]" {
		t.Fatalf("cached %v %v", err, log)
	}
	// sha 不符
	os.Remove(filepath.Join(dir, "Nomi.AppImage"))
	sha = "00"
	g.CheckForUpdates()
	if err := g.DownloadUpdate(); err == nil {
		t.Fatal("want checksum error")
	}
	// 同版本
	g.Version = func() string { return "2.0.6" }
	log = nil
	g.CheckForUpdates()
	if fmt.Sprint(log) != "[checking none]" {
		t.Fatalf("same %v", log)
	}
	// 清单缺失 → 发布中
	status = 404
	if _, err := g.CheckForUpdates(); !IsMissingUpdateMetadata(err) {
		t.Fatalf("404 %v", err)
	}
	if err := (&GitHubUpdater{}).QuitAndInstall(false, true); err == nil {
		t.Fatal("install without download")
	}
}

// mac：清单带 macUpdate（-mac.zip）且应用可原地替换时下载 zip、安装走替换；不能替换时仍下 dmg、交给系统打开
func TestGitHubUpdaterInPlaceSwap(t *testing.T) {
	dmg, zip := []byte("dmg-bytes"), []byte("zip-bytes")
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest-go.json":
			fmt.Fprintf(w, `{"schemaVersion":1,"version":"2.2.0","tag":"v2.2.0","platforms":{"darwin-arm64":{"file":"Nomi-2.2.0-arm64.dmg","url":"%[1]s/dmg","size":%[2]d,"sha256":"%[3]s","macUpdate":{"file":"Nomi-2.2.0-arm64-mac.zip","url":"%[1]s/zip","size":%[4]d,"sha256":"%[5]s"}}}}`,
				srv.URL, len(dmg), sum(dmg), len(zip), sum(zip))
		case "/dmg":
			w.Write(dmg)
		case "/zip":
			w.Write(zip)
		}
	}))
	defer srv.Close()
	for _, swappable := range []bool{true, false} {
		dir := t.TempDir()
		var swapped []string
		quit := false
		var installStages []string
		g := &GitHubUpdater{
			URL: srv.URL + "/latest-go.json", Version: func() string { return "2.1.2" }, CacheDir: dir,
			PlatformKey: func() string { return "darwin-arm64" },
			SwapTarget:  func() (string, bool) { return "/Applications/Nomi.app", swappable },
			Quit:        func() { quit = true },
		}
		g.On(UpdaterEvents{
			InstallProgress: func(stage string, _ float64) { installStages = append(installStages, stage) },
		})
		g.startSwap = func(z, b string, relaunch bool) error {
			swapped = append(swapped, filepath.Base(z), b, fmt.Sprint(relaunch))
			return nil
		}
		if _, err := g.CheckForUpdates(); err != nil {
			t.Fatal(err)
		}
		if err := g.DownloadUpdate(); err != nil {
			t.Fatal(err)
		}
		if !swappable {
			// 不能替换：下的是 dmg；安装会 open 它（这里不真的跑安装）
			if _, err := os.Stat(filepath.Join(dir, "Nomi-2.2.0-arm64.dmg")); err != nil {
				t.Fatal("dmg not downloaded", err)
			}
			continue
		}
		if err := g.QuitAndInstall(false, true); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(swapped) != "[Nomi-2.2.0-arm64-mac.zip /Applications/Nomi.app true]" || !quit {
			t.Fatalf("swap %v quit %v", swapped, quit)
		}
		if fmt.Sprint(installStages) != "[extracting replacing]" {
			t.Fatalf("installStages %v", installStages)
		}
		if _, err := os.Stat(filepath.Join(dir, "Nomi-2.2.0-arm64-mac.zip")); !os.IsNotExist(err) {
			t.Fatal("zip still in the update cache after a successful swap")
		}
	}
}

func TestQuitAndInstallKeepsZipWhenSwapFails(t *testing.T) {
	dir := t.TempDir()
	zip := filepath.Join(dir, "Nomi-2.2.0-arm64-mac.zip")
	if err := os.WriteFile(zip, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &GitHubUpdater{CacheDir: dir, downloaded: "unused"}
	g.mu.Lock()
	g.downloaded = zip
	g.swapBundle = "/Applications/Nomi.app"
	g.mu.Unlock()
	g.startSwap = func(string, string, bool) error { return fmt.Errorf("verify failed") }
	if err := g.QuitAndInstall(false, true); err == nil {
		t.Fatal("want swap error")
	}
	if _, err := os.Stat(zip); err != nil {
		t.Fatal("failed swap must keep the zip", err)
	}
}

func TestServiceInstallFailureSetsErrorStage(t *testing.T) {
	dir := t.TempDir()
	zip := filepath.Join(dir, "Nomi-2.2.0-arm64-mac.zip")
	if err := os.WriteFile(zip, []byte("zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	g := &GitHubUpdater{CacheDir: dir}
	g.mu.Lock()
	g.downloaded = zip
	g.swapBundle = "/Applications/Nomi.app"
	g.mu.Unlock()
	g.startSwap = func(string, string, bool) error { return fmt.Errorf("verify failed") }

	var events []State
	svc := New(nopLog{}, Options{
		Version:  func() string { return "2.1.2" },
		Packaged: true,
		Publish:  func(ev string, p any) { events = append(events, p.(State)) },
		Updater:  g,
	})
	svc.Start()
	defer svc.Stop()
	svc.patch(func(st *State) { st.Status = "downloaded"; st.Percent = ptr(100.0) })
	res := svc.Install()
	if res.Status != "error" || res.ErrorStage == nil || *res.ErrorStage != "install" {
		t.Fatalf("expected install error stage, got status=%s stage=%v", res.Status, res.ErrorStage)
	}
	if len(events) == 0 {
		t.Fatal("expected state events")
	}
}

type nopLog struct{}

func (nopLog) Info(string, ...any)  {}
func (nopLog) Warn(string, ...any)  {}
func (nopLog) Error(string, ...any) {}
func (nopLog) Debug(string, ...any) {}

func TestAppImageReplaceRemovesCachedCopy(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("AppImage replace only runs on Linux")
	}
	dir := t.TempDir()
	cur := filepath.Join(dir, "Nomi.AppImage")
	if err := os.WriteFile(cur, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(dir, "cache")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(cache, "Nomi-2.3.10.AppImage")
	if err := os.WriteFile(pkg, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPIMAGE", cur)
	if err := installerCommand(pkg, false); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(cur); err != nil || string(b) != "new" {
		t.Fatalf("installed app %q %v", b, err)
	}
	if _, err := os.Stat(pkg); !os.IsNotExist(err) {
		t.Fatal("cached AppImage copy should be removed after replace")
	}
}

func TestGitHubUpdaterUsesFallbackProxy(t *testing.T) {
	for _, k := range []string{"http_proxy", "https_proxy", "all_proxy", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "no_proxy", "NO_PROXY"} {
		t.Setenv(k, "")
	}
	payload := []byte("proxied-installer-bytes")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])
	manifestBody := fmt.Sprintf(
		`{"schemaVersion":1,"version":"2.6.12","tag":"v2.6.12","platforms":{"k":{"file":"Nomi-2.6.12.AppImage","url":"http://updates.invalid/f","size":%d,"sha256":"%s"}}}`,
		len(payload), sha,
	)

	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		switch r.URL.Path {
		case "/latest-go.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(manifestBody))
		case "/f":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer proxySrv.Close()

	origFallback := gwnet.FallbackProxyEnv
	t.Cleanup(func() { gwnet.FallbackProxyEnv = origFallback })
	gwnet.FallbackProxyEnv = func() map[string]string {
		return map[string]string{
			"http_proxy":  proxySrv.URL,
			"https_proxy": proxySrv.URL,
			"no_proxy":    "localhost,127.0.0.1,::1",
		}
	}

	dir := t.TempDir()
	g := &GitHubUpdater{
		URL:            "http://updates.invalid/latest-go.json",
		Version:        func() string { return "2.6.11" },
		CacheDir:       dir,
		PlatformKey:    func() string { return "k" },
		RetryBaseDelay: time.Millisecond,
	}
	if _, err := g.CheckForUpdates(); err != nil {
		t.Fatalf("CheckForUpdates via fallback proxy failed: %v", err)
	}
	if err := g.DownloadUpdate(); err != nil {
		t.Fatalf("DownloadUpdate via fallback proxy failed: %v", err)
	}
	if proxyHits.Load() < 2 {
		t.Fatalf("expected manifest and file requests via fallback proxy, hits=%d", proxyHits.Load())
	}
	if b, err := os.ReadFile(filepath.Join(dir, "Nomi-2.6.12.AppImage")); err != nil || !bytes.Equal(b, payload) {
		t.Fatalf("downloaded file mismatch: err=%v len=%d", err, len(b))
	}
}

func TestGitHubUpdaterResumeAfterDropsAndStall(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789abcdef"), 4096) // 64 KiB
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])

	var attempt atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest-go.json":
			if attempt.Add(1) == 1 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			fmt.Fprintf(w, `{"schemaVersion":1,"version":"2.6.12","tag":"v2.6.12","platforms":{"k":{"file":"Nomi-2.6.12.AppImage","url":"%s/f","size":%d,"sha256":"%s"}}}`, srv.URL, len(payload), sha)
		case "/f":
			var start int64
			if rng := r.Header.Get("Range"); strings.HasPrefix(rng, "bytes=") {
				s := strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-")
				start, _ = strconv.ParseInt(s, 10, 64)
			}
			if start == 0 {
				// Send partial body then drop cleanly (truncated EOF).
				w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
				w.Header().Set("ETag", `"v1"`)
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(payload[:16384])
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				return
			}
			if start == 16384 {
				// Send another chunk then stall so ReadIdleTimeout triggers reconnect.
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
				w.Header().Set("Content-Length", strconv.Itoa(len(payload)-int(start)))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(payload[start : start+16384])
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				select {
				case <-r.Context().Done():
				case <-time.After(2 * time.Second):
				}
				return
			}
			// Final chunk completes the download.
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)-int(start)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[start:])
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	g := &GitHubUpdater{
		URL:             srv.URL + "/latest-go.json",
		Version:         func() string { return "2.6.11" },
		CacheDir:        dir,
		PlatformKey:     func() string { return "k" },
		ReadIdleTimeout: 60 * time.Millisecond,
		RetryBaseDelay:  time.Millisecond,
	}
	if _, err := g.CheckForUpdates(); err != nil {
		t.Fatalf("CheckForUpdates failed after transient 502: %v", err)
	}
	if err := g.DownloadUpdate(); err != nil {
		t.Fatalf("DownloadUpdate resume failed: %v", err)
	}
	dst := filepath.Join(dir, "Nomi-2.6.12.AppImage")
	if b, err := os.ReadFile(dst); err != nil || !bytes.Equal(b, payload) {
		t.Fatalf("resumed file mismatch: err=%v len=%d", err, len(b))
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Fatal(".part should be gone after completion")
	}
	if _, err := os.Stat(dst + partMetaSuffix); !os.IsNotExist(err) {
		t.Fatal(".part.json should be gone after completion")
	}
}

func TestGitHubUpdaterCorruptPartAnd416Recovery(t *testing.T) {
	payload := []byte("fresh-complete-installer-payload-1234567890")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])

	var saw416 atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest-go.json":
			fmt.Fprintf(w, `{"schemaVersion":1,"version":"2.6.12","tag":"v2.6.12","platforms":{"k":{"file":"Nomi-2.6.12.AppImage","url":"%s/f","size":%d,"sha256":"%s"}}}`, srv.URL, len(payload), sha)
		case "/f":
			if rng := r.Header.Get("Range"); rng != "" && !saw416.Swap(true) {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			_, _ = w.Write(payload)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "Nomi-2.6.12.AppImage")
	// Seed a corrupt partial file with matching sha metadata.
	if err := os.WriteFile(dst+".part", []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	writePartMeta(dst+partMetaSuffix, partMeta{Sha256: sha, Size: int64(len(payload)), ETag: `"old"`})

	g := &GitHubUpdater{
		URL:            srv.URL + "/latest-go.json",
		Version:        func() string { return "2.6.11" },
		CacheDir:       dir,
		PlatformKey:    func() string { return "k" },
		RetryBaseDelay: time.Millisecond,
	}
	if _, err := g.CheckForUpdates(); err != nil {
		t.Fatal(err)
	}
	if err := g.DownloadUpdate(); err != nil {
		t.Fatalf("expected recovery after 416: %v", err)
	}
	if !saw416.Load() {
		t.Fatal("expected initial resume attempt to hit 416")
	}
	if b, err := os.ReadFile(dst); err != nil || !bytes.Equal(b, payload) {
		t.Fatalf("recovered file mismatch: err=%v got=%q", err, b)
	}
}

func TestGitHubUpdaterPreservesPartOnFailureAndResumesNextCall(t *testing.T) {
	payload := bytes.Repeat([]byte("resume-me!"), 2048)
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])

	var failAfterFirst atomic.Bool
	failAfterFirst.Store(true)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest-go.json":
			fmt.Fprintf(w, `{"schemaVersion":1,"version":"2.6.12","tag":"v2.6.12","platforms":{"k":{"file":"Nomi-2.6.12.AppImage","url":"%s/f","size":%d,"sha256":"%s"}}}`, srv.URL, len(payload), sha)
		case "/f":
			rng := r.Header.Get("Range")
			if rng == "" {
				w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(payload[:4096])
				return
			}
			if failAfterFirst.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			s := strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-")
			start, _ := strconv.ParseInt(s, 10, 64)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(payload)-1, len(payload)))
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)-int(start)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[start:])
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	g := &GitHubUpdater{
		URL:               srv.URL + "/latest-go.json",
		Version:           func() string { return "2.6.11" },
		CacheDir:          dir,
		PlatformKey:       func() string { return "k" },
		RetryBaseDelay:    time.Millisecond,
		MaxStalledRetries: 1,
	}
	if _, err := g.CheckForUpdates(); err != nil {
		t.Fatal(err)
	}
	if err := g.DownloadUpdate(); err == nil {
		t.Fatal("expected failure while server returns 503")
	}
	dst := filepath.Join(dir, "Nomi-2.6.12.AppImage")
	st, err := os.Stat(dst + ".part")
	if err != nil || st.Size() != 4096 {
		t.Fatalf(".part must be preserved at 4096 bytes after failure, stat=%v err=%v", st, err)
	}
	if _, err := os.Stat(dst + partMetaSuffix); err != nil {
		t.Fatalf(".part.json must be preserved after failure: %v", err)
	}

	failAfterFirst.Store(false)
	if err := g.DownloadUpdate(); err != nil {
		t.Fatalf("second DownloadUpdate should resume and succeed: %v", err)
	}
	if b, err := os.ReadFile(dst); err != nil || !bytes.Equal(b, payload) {
		t.Fatalf("resumed file mismatch: err=%v len=%d", err, len(b))
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func httpResponse(status int, header http.Header, body []byte) *http.Response {
	if header == nil {
		header = make(http.Header)
	}
	return &http.Response{
		StatusCode:    status,
		Status:        fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:        header,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
	}
}

func TestGitHubUpdaterPrefersMirrorAndFallsBackToOrigin(t *testing.T) {
	t.Setenv(downloadmirror.BaseURLEnv, "")

	payload := []byte("verified-installer-payload-0123456789")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])

	mirrorAssetURL := "https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.7.0/Nomi-2.7.0.AppImage"
	originAssetURL := "https://github.com/nomi-agents/nomi/releases/download/v2.7.0/Nomi-2.7.0.AppImage"
	manifestJSON := fmt.Sprintf(
		`{"schemaVersion":1,"version":"2.7.0","tag":"v2.7.0","platforms":{"k":{"file":"Nomi-2.7.0.AppImage","url":"%s","originUrl":"%s","size":%d,"sha256":"%s"}}}`,
		mirrorAssetURL, originAssetURL, len(payload), sha,
	)

	// 1) Mirror healthy: only download.withnomi.app is hit.
	var seen []string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seen = append(seen, r.URL.String())
			switch r.URL.String() {
			case ManifestURL:
				return httpResponse(http.StatusOK, nil, []byte(manifestJSON)), nil
			case mirrorAssetURL:
				return httpResponse(http.StatusOK, nil, payload), nil
			default:
				return httpResponse(http.StatusNotFound, nil, nil), nil
			}
		}),
	}
	dir := t.TempDir()
	g := &GitHubUpdater{
		Client:         client,
		Version:        func() string { return "2.6.16" },
		CacheDir:       dir,
		PlatformKey:    func() string { return "k" },
		RetryBaseDelay: time.Millisecond,
	}
	if _, err := g.CheckForUpdates(); err != nil {
		t.Fatalf("CheckForUpdates via mirror failed: %v", err)
	}
	if err := g.DownloadUpdate(); err != nil {
		t.Fatalf("DownloadUpdate via mirror failed: %v", err)
	}
	if len(seen) != 2 || seen[0] != ManifestURL || seen[1] != mirrorAssetURL {
		t.Fatalf("expected mirror-only requests, got %v", seen)
	}

	// 2) Mirror returns 502 / 404 / invalid JSON: CheckForUpdates falls back to GitHub origin.
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"502", http.StatusBadGateway, "bad gateway"},
		{"404", http.StatusNotFound, "not found"},
		{"invalid-json", http.StatusOK, "<html>error</html>"},
	} {
		t.Run("manifest-fallback-"+tc.name, func(t *testing.T) {
			var hosts []string
			g2 := &GitHubUpdater{
				Client: &http.Client{
					Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
						hosts = append(hosts, r.URL.Host)
						if r.URL.Host == "download.withnomi.app" {
							return httpResponse(tc.status, nil, []byte(tc.body)), nil
						}
						if r.URL.String() == OriginManifestURL {
							return httpResponse(http.StatusOK, nil, []byte(manifestJSON)), nil
						}
						return httpResponse(http.StatusNotFound, nil, nil), nil
					}),
				},
				Version:        func() string { return "2.6.16" },
				CacheDir:       t.TempDir(),
				PlatformKey:    func() string { return "k" },
				RetryBaseDelay: time.Millisecond,
			}
			res, err := g2.CheckForUpdates()
			if err != nil || res.Info.Version != "2.7.0" {
				t.Fatalf("expected fallback manifest success, res=%+v err=%v", res, err)
			}
			if hosts[0] != "download.withnomi.app" || hosts[len(hosts)-1] != "github.com" {
				t.Fatalf("expected mirror then github.com, got %v", hosts)
			}
		})
	}
}

func TestGitHubUpdaterDownloadFallsBackAndResumesOnOrigin(t *testing.T) {
	t.Setenv(downloadmirror.BaseURLEnv, "")

	payload := bytes.Repeat([]byte("chunk-data-012345"), 512)
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])

	mirrorAssetURL := "https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.7.1/Nomi-2.7.1.AppImage"
	originAssetURL := "https://github.com/nomi-agents/nomi/releases/download/v2.7.1/Nomi-2.7.1.AppImage"
	manifestJSON := fmt.Sprintf(
		`{"schemaVersion":1,"version":"2.7.1","tag":"v2.7.1","platforms":{"k":{"file":"Nomi-2.7.1.AppImage","url":"%s","originUrl":"%s","size":%d,"sha256":"%s"}}}`,
		mirrorAssetURL, originAssetURL, len(payload), sha,
	)

	var mirrorCalls atomic.Int32
	var originRange string
	var originIfRange string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			switch r.URL.String() {
			case ManifestURL:
				return httpResponse(http.StatusOK, nil, []byte(manifestJSON)), nil
			case mirrorAssetURL:
				if mirrorCalls.Add(1) == 1 {
					h := make(http.Header)
					h.Set("ETag", `"cf-etag-1"`)
					return &http.Response{
						StatusCode:    http.StatusOK,
						Status:        "200 OK",
						Header:        h,
						ContentLength: int64(len(payload)),
						Body:          io.NopCloser(bytes.NewReader(payload[:2048])), // truncated EOF
					}, nil
				}
				return httpResponse(http.StatusServiceUnavailable, nil, nil), nil
			case originAssetURL:
				originRange = r.Header.Get("Range")
				originIfRange = r.Header.Get("If-Range")
				h := make(http.Header)
				h.Set("Content-Range", fmt.Sprintf("bytes 2048-%d/%d", len(payload)-1, len(payload)))
				return httpResponse(http.StatusPartialContent, h, payload[2048:]), nil
			default:
				return httpResponse(http.StatusNotFound, nil, nil), nil
			}
		}),
	}
	dir := t.TempDir()
	g := &GitHubUpdater{
		Client:         client,
		Version:        func() string { return "2.6.16" },
		CacheDir:       dir,
		PlatformKey:    func() string { return "k" },
		RetryBaseDelay: time.Millisecond,
	}
	if _, err := g.CheckForUpdates(); err != nil {
		t.Fatal(err)
	}
	if err := g.DownloadUpdate(); err != nil {
		t.Fatalf("DownloadUpdate fallback resume failed: %v", err)
	}
	if originRange != "bytes=2048-" {
		t.Fatalf("expected resume Range bytes=2048- on origin, got %q", originRange)
	}
	if originIfRange != "" {
		t.Fatalf("expected If-Range cleared when switching mirrors, got %q", originIfRange)
	}
	dst := filepath.Join(dir, "Nomi-2.7.1.AppImage")
	if b, err := os.ReadFile(dst); err != nil || !bytes.Equal(b, payload) {
		t.Fatalf("resumed file mismatch: err=%v len=%d", err, len(b))
	}
}

func TestGitHubUpdaterDownloadFallsBackOnChecksumMismatch(t *testing.T) {
	t.Setenv(downloadmirror.BaseURLEnv, "")

	payload := []byte("authentic-release-binary-payload-xyz")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])

	mirrorAssetURL := "https://download.withnomi.app/github/nomi-agents/nomi/releases/download/v2.7.2/Nomi-2.7.2.AppImage"
	originAssetURL := "https://github.com/nomi-agents/nomi/releases/download/v2.7.2/Nomi-2.7.2.AppImage"
	manifestJSON := fmt.Sprintf(
		`{"schemaVersion":1,"version":"2.7.2","tag":"v2.7.2","platforms":{"k":{"file":"Nomi-2.7.2.AppImage","url":"%s","originUrl":"%s","size":%d,"sha256":"%s"}}}`,
		mirrorAssetURL, originAssetURL, len(payload), sha,
	)

	var seen []string
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seen = append(seen, r.URL.Host)
			switch r.URL.String() {
			case ManifestURL:
				return httpResponse(http.StatusOK, nil, []byte(manifestJSON)), nil
			case mirrorAssetURL:
				return httpResponse(http.StatusOK, nil, bytes.Repeat([]byte("X"), len(payload))), nil
			case originAssetURL:
				return httpResponse(http.StatusOK, nil, payload), nil
			default:
				return httpResponse(http.StatusNotFound, nil, nil), nil
			}
		}),
	}
	dir := t.TempDir()
	g := &GitHubUpdater{
		Client:         client,
		Version:        func() string { return "2.6.16" },
		CacheDir:       dir,
		PlatformKey:    func() string { return "k" },
		RetryBaseDelay: time.Millisecond,
	}
	if _, err := g.CheckForUpdates(); err != nil {
		t.Fatal(err)
	}
	if err := g.DownloadUpdate(); err != nil {
		t.Fatalf("expected fallback to origin after mirror checksum mismatch: %v", err)
	}
	dst := filepath.Join(dir, "Nomi-2.7.2.AppImage")
	if b, err := os.ReadFile(dst); err != nil || !bytes.Equal(b, payload) {
		t.Fatalf("file mismatch: err=%v got=%q", err, b)
	}
	if len(seen) != 3 || seen[1] != "download.withnomi.app" || seen[2] != "github.com" {
		t.Fatalf("unexpected request host sequence: %v", seen)
	}
}
