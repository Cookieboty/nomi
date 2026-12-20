package mcpserve

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func writeBridgeTokenFile(t *testing.T, url string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "token.json")
	b, err := json.Marshal(map[string]string{"url": url, "token": "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestBridgeRespectsRuntimeOverrides(t *testing.T) {
	t.Setenv("GOGC", "67")
	t.Setenv("GOMEMLIMIT", "128MiB")
	oldGC := debug.SetGCPercent(67)
	defer debug.SetGCPercent(oldGC)
	oldLimit := debug.SetMemoryLimit(128 << 20)
	defer debug.SetMemoryLimit(oldLimit)
	// Use the process entry point but stop before Bridge tries to read stdin.
	if code := Bridge(filepath.Join(t.TempDir(), "missing.json"), os.Stdin, io.Discard, io.Discard); code != 1 {
		t.Fatalf("unexpected exit code %d", code)
	}
	if got := debug.SetGCPercent(67); got != 67 {
		t.Errorf("GOGC overridden: %d", got)
	}
	if got := debug.SetMemoryLimit(-1); got != 128<<20 {
		t.Errorf("GOMEMLIMIT overridden: %d", got)
	}
}

func TestBridgeForwardsAndExitsOnEOF(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`)
	}))
	defer srv.Close()

	tokenFile := writeBridgeTokenFile(t, srv.URL)
	var out, errOut bytes.Buffer
	code := Bridge(tokenFile, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &out, &errOut)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"ok":true`) {
		t.Fatalf("expected forwarded response, got %q", out.String())
	}
}

func TestBridgeLoopExitsWhenTokenRemovedWhileStdinBlocked(t *testing.T) {
	tokenFile := writeBridgeTokenFile(t, "http://127.0.0.1:1/mcp")
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close(); _ = pr.Close() }()

	watched := make(chan struct{})
	var once sync.Once
	done := make(chan int, 1)
	go func() {
		var out, errOut bytes.Buffer
		done <- bridgeLoop(tokenFile, pr, &out, &errOut, &bridgeWatchOptions{
			interval: 15 * time.Millisecond,
			origPPID: 2000,
			ppidFn:   func() int { return 2000 },
			statFn: func(path string) (os.FileInfo, error) {
				info, err := os.Stat(path)
				once.Do(func() { close(watched) })
				return info, err
			},
		})
	}()

	select {
	case <-watched:
	case <-time.After(2 * time.Second):
		t.Fatal("bridgeLoop watcher did not start polling in time")
	}

	if err := os.Remove(tokenFile); err != nil {
		t.Fatal(err)
	}

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("expected exit 0 after token removal, got %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bridgeLoop did not exit promptly when token file was removed")
	}
}

func TestBridgeLoopExitsWhenParentChangesWhileStdinBlocked(t *testing.T) {
	tokenFile := writeBridgeTokenFile(t, "http://127.0.0.1:1/mcp")
	pr, pw := io.Pipe()
	defer func() { _ = pw.Close(); _ = pr.Close() }()

	var ppid atomic.Int32
	ppid.Store(3456)

	done := make(chan int, 1)
	go func() {
		var out, errOut bytes.Buffer
		done <- bridgeLoop(tokenFile, pr, &out, &errOut, &bridgeWatchOptions{
			interval: 15 * time.Millisecond,
			origPPID: 3456,
			ppidFn:   func() int { return int(ppid.Load()) },
			statFn:   os.Stat,
		})
	}()

	time.Sleep(25 * time.Millisecond)
	ppid.Store(1)

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("expected exit 0 after parent exit, got %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("bridgeLoop did not exit promptly when parent pid changed to 1")
	}
}
