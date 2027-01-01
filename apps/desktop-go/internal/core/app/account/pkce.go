package account

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	desktopClientID = "nomi-desktop"
	pkceTimeout     = 5 * time.Minute
)

type pkceResult struct {
	code    string
	errCode string
}

type pkceSession struct {
	verifier    string
	challenge   string
	state       string
	redirectURI string
	provider    string
	doneURL     string

	ln     net.Listener
	server *http.Server

	once sync.Once
	res  chan pkceResult
}

func randomBase64URL(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func s256Challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func startPKCESession(baseURL, provider string) (*pkceSession, string, error) {
	verifier, err := randomBase64URL(32)
	if err != nil {
		return nil, "", err
	}
	state, err := randomBase64URL(24)
	if err != nil {
		return nil, "", err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, "", fmt.Errorf("account loopback listen: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d/callback", port)

	sess := &pkceSession{
		verifier:    verifier,
		challenge:   s256Challenge(verifier),
		state:       state,
		redirectURI: redirectURI,
		provider:    provider,
		doneURL:     strings.TrimRight(baseURL, "/") + "/auth/done?source=desktop",
		ln:          ln,
		res:         make(chan pkceResult, 1),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", sess.handleCallback)
	sess.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		if err := sess.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			sess.finish(pkceResult{errCode: "loopback_failed"})
		}
	}()

	authURL := buildStartURL(baseURL, provider, redirectURI, sess.challenge, state)
	return sess, authURL, nil
}

func buildStartURL(baseURL, provider, redirectURI, challenge, state string) string {
	base := strings.TrimRight(baseURL, "/")
	q := url.Values{}
	q.Set("client_id", desktopClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	if provider == "github" || provider == "google" {
		return base + "/api/auth/" + provider + "/start?" + q.Encode()
	}
	return base + "/login?" + q.Encode()
}

func (p *pkceSession) handleCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	gotState := q.Get("state")
	if len(gotState) == 0 || subtle.ConstantTimeCompare([]byte(gotState), []byte(p.state)) != 1 {
		http.Error(w, "Invalid OAuth state", http.StatusBadRequest)
		return
	}
	if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
		p.finish(pkceResult{errCode: errCode})
		http.Redirect(w, r, strings.TrimRight(strings.TrimSuffix(p.doneURL, "/auth/done?source=desktop"), "/")+"/login?error="+url.QueryEscape(errCode), http.StatusFound)
		return
	}
	code := strings.TrimSpace(q.Get("code"))
	if code == "" {
		http.Error(w, "Missing authorization code", http.StatusBadRequest)
		return
	}
	p.finish(pkceResult{code: code})
	http.Redirect(w, r, p.doneURL, http.StatusFound)
}

func (p *pkceSession) submitDeepLink(code, state, errCode string) bool {
	if len(state) == 0 || subtle.ConstantTimeCompare([]byte(state), []byte(p.state)) != 1 {
		return false
	}
	if errCode != "" {
		p.finish(pkceResult{errCode: errCode})
		return true
	}
	if code == "" {
		return false
	}
	p.finish(pkceResult{code: code})
	return true
}

func (p *pkceSession) finish(r pkceResult) {
	p.once.Do(func() {
		p.res <- r
		close(p.res)
	})
}

func (p *pkceSession) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = p.server.Shutdown(ctx)
	_ = p.ln.Close()
}

// ParseAuthDeepLink parses nomi://auth/callback?code=...&state=... (or error=...).
func ParseAuthDeepLink(raw string) (code, state, errCode string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", "", "", false
	}
	if !strings.EqualFold(u.Scheme, "nomi") || !strings.EqualFold(u.Host, "auth") {
		return "", "", "", false
	}
	if strings.Trim(strings.ToLower(u.Path), "/") != "callback" {
		return "", "", "", false
	}
	q := u.Query()
	return strings.TrimSpace(q.Get("code")), strings.TrimSpace(q.Get("state")), strings.TrimSpace(q.Get("error")), true
}
