package account

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
)

type memKeyring struct {
	mu   sync.Mutex
	data map[string]string
}

func newMemKeyring() *memKeyring { return &memKeyring{data: map[string]string{}} }
func (m *memKeyring) Get(svc, acc string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[svc+"::"+acc]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}
func (m *memKeyring) Set(svc, acc, val string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[svc+"::"+acc] = val
	return nil
}
func (m *memKeyring) Delete(svc, acc string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, svc+"::"+acc)
	return nil
}

func TestAccountLoopbackPKCEAndOfflineTolerance(t *testing.T) {
	kr := newMemKeyring()
	security.SetKeyringBackend(kr)
	t.Cleanup(func() { security.SetKeyringBackend(nil) })

	var mu sync.Mutex
	refreshMode := "ok"
	var lastAuthURL string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		mode := refreshMode
		mu.Unlock()

		switch r.URL.Path {
		case "/api/oauth/token":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "acc-1",
				"refresh_token": "ref-1",
				"expires_at":    time.Now().Add(-time.Minute).UnixMilli(),
				"device_id":     "dev-1",
				"user": map[string]any{
					"id":          "usr-1",
					"email":       "dev@example.com",
					"displayName": "Dev User",
					"providers":   []string{"github"},
				},
			})
		case "/api/oauth/refresh":
			if mode == "down" {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			if mode == "revoked" {
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "acc-2",
				"refresh_token": "ref-2",
				"expires_at":    time.Now().Add(15 * time.Minute).UnixMilli(),
				"device_id":     "dev-1",
				"user": map[string]any{
					"id":          "usr-1",
					"email":       "dev@example.com",
					"displayName": "Dev User",
					"providers":   []string{"github", "google"},
				},
			})
		case "/api/auth/me":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"authenticated": true,
				"user": map[string]any{
					"id":          "usr-1",
					"email":       "dev@example.com",
					"displayName": "Dev User",
					"providers":   []string{"github"},
				},
			})
		case "/api/auth/devices":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"currentDeviceId": "dev-1",
				"devices": []map[string]any{
					{"id": "dev-1", "kind": "desktop", "name": "My PC", "platform": "windows-amd64", "lastSeenAt": time.Now().UnixMilli()},
				},
			})
		case "/api/oauth/revoke":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	opened := make(chan string, 1)
	svc := New(Deps{
		UserData: t.TempDir(),
		BaseURL:  srv.URL,
		OpenExternal: func(u string) error {
			mu.Lock()
			lastAuthURL = u
			mu.Unlock()
			opened <- u
			return nil
		},
	})
	defer svc.Close()

	if _, err := svc.StartLogin("github"); err != nil {
		t.Fatalf("StartLogin failed: %v", err)
	}
	uStr := <-opened
	if !strings.Contains(uStr, "/api/auth/github/start?") {
		t.Fatalf("unexpected start url: %s", uStr)
	}
	parsed, _ := url.Parse(uStr)
	redirectURI := parsed.Query().Get("redirect_uri")
	state := parsed.Query().Get("state")

	// Wrong state must be rejected.
	badRes, err := http.Get(redirectURI + "?code=abc&state=wrong")
	if err != nil {
		t.Fatalf("loopback bad state request failed: %v", err)
	}
	badRes.Body.Close()
	if badRes.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad state, got %d", badRes.StatusCode)
	}

	// Valid callback completes exchange and stores session.
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	okRes, err := hc.Get(redirectURI + "?code=good-code&state=" + url.QueryEscape(state))
	if err != nil {
		t.Fatalf("loopback callback failed: %v", err)
	}
	okRes.Body.Close()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if svc.State().Status == StatusSignedIn {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if svc.State().Status != StatusSignedIn || svc.State().User == nil || svc.State().User.Email != "dev@example.com" {
		t.Fatalf("expected signed in user, got %+v", svc.State())
	}

	// 503 during refresh keeps local cached session intact and marks online=false.
	mu.Lock()
	refreshMode = "down"
	mu.Unlock()
	st, _ := svc.RefreshProfile(context.Background())
	if st.Status != StatusSignedIn || st.Online {
		t.Fatalf("expected offline tolerance keeping signed_in, got %+v (lastAuth=%s)", st, lastAuthURL)
	}

	// Explicit 401 invalid_grant clears local credentials.
	mu.Lock()
	refreshMode = "revoked"
	mu.Unlock()
	st, _ = svc.RefreshProfile(context.Background())
	if st.Status != StatusSignedOut || st.User != nil {
		t.Fatalf("expected signed_out after invalid_grant, got %+v", st)
	}
}
