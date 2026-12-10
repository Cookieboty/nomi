package shell

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAcceptPageMessageDropsBrowserWindows(t *testing.T) {
	for _, tc := range []struct {
		name string
		main bool
		want bool
	}{
		{"chat", true, true},
		{"mascot", true, true},
		{"chat", false, false},                // 内嵌 iframe
		{"browser-0123456789ab", true, false}, // 外部网页的主框架也不收
		{"browser-0123456789ab", false, false},
	} {
		if got := AcceptPageMessage(tc.name, tc.main); got != tc.want {
			t.Errorf("AcceptPageMessage(%q, %v) = %v, want %v", tc.name, tc.main, got, tc.want)
		}
	}
}

func TestGuardBrowserWindowAssetsBlocksRuntimeAndPages(t *testing.T) {
	reached := 0
	h := GuardBrowserWindowAssets(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached++
		w.WriteHeader(http.StatusOK)
	}))
	for _, path := range []string{"/wails/runtime", "/wails/runtime.js", "/chat/index.html"} {
		req := httptest.NewRequest(http.MethodPost, "http://wails.localhost"+path, nil)
		req.Header.Set(wailsWindowNameHeader, "browser-0123456789ab")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s from browser window: status %d, want 403", path, rec.Code)
		}
	}
	if reached != 0 {
		t.Fatalf("browser-window requests reached the asset handler %d times", reached)
	}
	for _, name := range []string{"chat", "mascot", ""} {
		req := httptest.NewRequest(http.MethodPost, "http://wails.localhost/wails/runtime", nil)
		if name != "" {
			req.Header.Set(wailsWindowNameHeader, name)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("window %q: status %d, want 200", name, rec.Code)
		}
	}
	if reached != 3 {
		t.Fatalf("app windows reached handler %d times, want 3", reached)
	}
}

func TestAcceptPageMessageOriginCrossPlatform(t *testing.T) {
	cases := []struct {
		desc   string
		goos   string
		window string
		origin *PageOrigin
		want   bool
	}{
		{"nil origin on app window", "windows", "chat", nil, true},
		{"nil origin on browser window", "windows", "browser-1", nil, false},
		{"darwin main frame", "darwin", "chat", &PageOrigin{IsMainFrame: true}, true},
		{"darwin child frame even with wails origin", "darwin", "chat", &PageOrigin{Origin: "wails://localhost/chat/index.html", IsMainFrame: false}, false},
		{"darwin browser window", "darwin", "browser-1", &PageOrigin{IsMainFrame: true}, false},
		{"windows app page http wails.localhost", "windows", "chat", &PageOrigin{Origin: "http://wails.localhost/chat/index.html#ws=1", TopOrigin: "http://wails.localhost/chat/index.html#ws=1"}, true},
		{"windows app page https wails.localhost", "windows", "mascot", &PageOrigin{Origin: "https://wails.localhost/mascot/index.html", TopOrigin: "https://wails.localhost/mascot/index.html"}, true},
		{"windows app page wails scheme", "windows", "chat", &PageOrigin{Origin: "wails://wails.localhost/chat/index.html", TopOrigin: "wails://wails.localhost/chat/index.html"}, true},
		{"windows external iframe inside chat", "windows", "chat", &PageOrigin{Origin: "https://example.com/embed", TopOrigin: "http://wails.localhost/chat/index.html"}, false},
		{"windows about:blank iframe inside chat", "windows", "chat", &PageOrigin{Origin: "about:blank", TopOrigin: "http://wails.localhost/chat/index.html"}, false},
		{"windows missing top origin", "windows", "chat", &PageOrigin{Origin: "http://wails.localhost/chat/index.html"}, false},
		{"windows browser window with app origin", "windows", "browser-abc", &PageOrigin{Origin: "http://wails.localhost/chat/index.html", TopOrigin: "http://wails.localhost/chat/index.html"}, false},
		{"linux app page wails scheme", "linux", "chat", &PageOrigin{Origin: "wails://localhost/chat/index.html"}, true},
		{"linux app page http wails.localhost", "linux", "chat", &PageOrigin{Origin: "http://wails.localhost/chat/index.html"}, true},
		{"linux external origin rejected", "linux", "chat", &PageOrigin{Origin: "https://example.com/page"}, false},
		{"linux browser window rejected", "linux", "browser-abc", &PageOrigin{Origin: "wails://localhost/chat/index.html"}, false},
	}
	for _, tc := range cases {
		if got := AcceptPageMessageOrigin(tc.goos, tc.window, tc.origin); got != tc.want {
			t.Errorf("%s: AcceptPageMessageOrigin(%q, %q, %+v) = %v, want %v", tc.desc, tc.goos, tc.window, tc.origin, got, tc.want)
		}
	}
}
