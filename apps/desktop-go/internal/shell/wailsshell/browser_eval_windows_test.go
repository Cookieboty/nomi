//go:build windows

package wailsshell

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/repotest"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows"
)

// Run in a separate test process. Wails owns a process-global application.
func TestBrowserNativeRoundTrip(t *testing.T) {
	if os.Getenv("NOMI_TEST_WEBVIEW2") != "1" {
		t.Skip("requires an interactive Windows desktop")
	}
	// The WebView2 process holds profile files until its host exits.
	profile := os.Getenv("NOMI_TEST_WEBVIEW2_CHILD")
	if profile == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 32*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBrowserNativeRoundTrip$", "-test.v")
		cmd.Env = append(os.Environ(), "NOMI_TEST_WEBVIEW2_CHILD="+t.TempDir())
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("WebView2 child: %v\n%s", err, out)
		}
		t.Log(string(out))
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	source, err := os.ReadFile(repotest.RepoPath("apps/desktop-go/internal/ai/runtime/igtools/browser_page.js"))
	if err != nil {
		t.Fatal(err)
	}
	snapshot := "(()=>{\n" + string(source) + "\nreturn browserPage({action:'read',snapshot:'abc123def456',limit:500});})()"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<title>fixture</title><section>private fixture<input type="password"></section><button onclick="document.querySelector('section').remove();this.textContent='done'">click</button>`)
	}))
	defer server.Close()
	w := &Wails{wins: map[shell.WindowKind]*application.WebviewWindow{}, browsers: map[string]*browserWin{}, started: true}
	w.app = application.New(application.Options{Name: "BrowserFixture", Windows: application.WindowsOptions{WebviewUserDataPath: profile, DisableQuitOnLastWindowClosed: true}, RawMessageHandler: func(win application.Window, msg string, origin *application.OriginInfo) {
		if win != nil && shell.IsBrowserWindow(win.Name()) && browserReplyOrigin(origin) {
			w.browserReplies.receive(win.Name(), msg)
		}
	}})
	parent := w.app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "fixture", Hidden: true, URL: server.URL})
	w.wins[shell.Chat] = parent
	ready := make(chan struct{}, 1)
	parent.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		defer w.app.Quit()
		select {
		case <-ready:
		case <-ctx.Done():
			done <- fmt.Errorf("parent: %w", ctx.Err())
			return
		}
		loaded := make(chan struct{}, 1)
		err := w.OpenBrowser("fixture", server.URL+"/child", shell.BrowserRegion{Width: 450, Height: 260}, shell.BrowserEvents{Loaded: func(string, bool, string) {
			select {
			case loaded <- struct{}{}:
			default:
			}
		}})
		if err != nil {
			done <- err
			return
		}
		select {
		case <-loaded:
		case <-ctx.Done():
			done <- fmt.Errorf("child: %w", ctx.Err())
			return
		}
		login, err := w.EvaluateBrowser(ctx, "fixture", snapshot)
		if err != nil || !strings.Contains(login, `"handoff":true`) || strings.Contains(login, "private fixture") || strings.Contains(login, `"elements"`) {
			done <- fmt.Errorf("login: %q, %v", login, err)
			return
		}
		// Simulate the person completing the verification step on the local page.
		result, err := w.EvaluateBrowser(ctx, "fixture", `(()=>{const b=document.querySelector('button');b.click();return document.title+':'+b.textContent})()`)
		if err != nil || result != "fixture:done" {
			done <- fmt.Errorf("evaluate: %q, %v", result, err)
			return
		}
		after, err := w.EvaluateBrowser(ctx, "fixture", snapshot)
		if err != nil || !strings.Contains(after, `"text":"done"`) || !strings.Contains(after, "@abc123def456-1") {
			done <- fmt.Errorf("snapshot: %q, %v", after, err)
			return
		}
		done <- nil
	}()
	if err := w.Run(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
