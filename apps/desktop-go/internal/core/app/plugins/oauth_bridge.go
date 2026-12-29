package plugins

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const (
	defaultPkceTimeout       = 5 * time.Minute
	pkceExchangeTimeout      = 30 * time.Second
	maxOpenExternalPerWin    = 5
	openExternalRateWindow   = 10 * time.Second
	externalConfirmTTL       = 2 * time.Minute
	maxExternalConfirmTokens = 32
)

var lockedAuthQueryParams = map[string]bool{
	"redirect_uri":          true,
	"code_challenge":        true,
	"code_challenge_method": true,
	"state":                 true,
	"client_id":             true,
	"response_type":         true,
	"response_mode":         true,
}

var lockedTokenBodyKeys = map[string]bool{
	"grant_type":    true,
	"granttype":     true,
	"code":          true,
	"code_verifier": true,
	"codeverifier":  true,
	"redirect_uri":  true,
	"redirecturi":   true,
	"client_id":     true,
	"clientid":      true,
}

type pendingExternalConfirm struct {
	pluginID  string
	exactURL  string
	expiresAt int64
}

func newNoRedirectAuthHTTPClient(allowLoopback bool, timeout time.Duration) *http.Client {
	hc := newMarketplaceHTTPClient(allowLoopback, timeout)
	hc.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return hc
}

func formatExternalDisplayURL(u *url.URL) string {
	base := u.Scheme + "://" + u.Host + u.EscapedPath()
	if u.RawQuery != "" {
		q := u.RawQuery
		if len(q) > 80 {
			q = q[:80] + "…"
		}
		return base + "?" + q
	}
	return base
}

type pkceAttempt struct {
	pluginID    string
	slot        string
	authURL     string
	tokenURL    string
	tokenHost   string
	clientID    string
	redirectURI string
	verifier    string
	state       string
	bodyFormat  string
	tokenPath   string
	extraBody   map[string]any

	mu        sync.Mutex
	phase     string
	reason    string
	startedAt int64
	expiresAt int64
	cancel    context.CancelFunc
	srv       *http.Server
	ln        net.Listener
	handled   atomic.Bool
}

type pkceManager struct {
	mu          sync.Mutex
	attempts    map[string]*pkceAttempt // key: pluginID + ":" + slot
	extHistory  map[string][]int64
	extConfirms map[string]pendingExternalConfirm
	timeout     time.Duration
	now         func() time.Time
}

func newPkceManager() *pkceManager {
	return &pkceManager{
		attempts:    make(map[string]*pkceAttempt),
		extHistory:  make(map[string][]int64),
		extConfirms: make(map[string]pendingExternalConfirm),
		timeout:     defaultPkceTimeout,
		now:         time.Now,
	}
}

func (m *pkceManager) issueExternalConfirm(pluginID, exactURL string) string {
	nowMs := m.now().UnixMilli()
	tok := uuid.NewString()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.extConfirms == nil {
		m.extConfirms = make(map[string]pendingExternalConfirm)
	}
	for k, v := range m.extConfirms {
		if v.expiresAt < nowMs {
			delete(m.extConfirms, k)
		}
	}
	for len(m.extConfirms) >= maxExternalConfirmTokens {
		var oldestKey string
		var oldestExp int64
		for k, v := range m.extConfirms {
			if oldestKey == "" || v.expiresAt < oldestExp {
				oldestKey, oldestExp = k, v.expiresAt
			}
		}
		if oldestKey == "" {
			break
		}
		delete(m.extConfirms, oldestKey)
	}
	m.extConfirms[tok] = pendingExternalConfirm{
		pluginID:  pluginID,
		exactURL:  exactURL,
		expiresAt: nowMs + externalConfirmTTL.Milliseconds(),
	}
	return tok
}

func (m *pkceManager) consumeExternalConfirm(token, pluginID, exactURL string) bool {
	if token == "" {
		return false
	}
	nowMs := m.now().UnixMilli()
	m.mu.Lock()
	defer m.mu.Unlock()
	pc, ok := m.extConfirms[token]
	if !ok {
		return false
	}
	if pc.expiresAt < nowMs {
		delete(m.extConfirms, token)
		return false
	}
	if pc.pluginID != pluginID || pc.exactURL != exactURL {
		return false
	}
	delete(m.extConfirms, token)
	return true
}

func pkceKey(pluginID, slot string) string { return pluginID + ":" + slot }

func randBase64URL(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func pkceS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *Service) validatePluginPublicURL(raw string, granted []string, allowLoopback bool) (*url.URL, string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil {
		return nil, "", fmt.Errorf("%w: invalid URL", ErrInvalid)
	}
	host := normalizeSecretHost(u.Hostname())
	schemeOK := u.Scheme == "https" || (allowLoopback && u.Scheme == "http" && isLoopbackHost(host))
	if !schemeOK {
		return nil, "", fmt.Errorf("%w: URL must use https://", ErrInvalid)
	}
	if isBlockedMarketplaceHost(host, allowLoopback) {
		return nil, "", codedBridgeErr("FORBIDDEN", "private or loopback host blocked: "+host)
	}
	requiredPerm := "network:hosts:" + host
	if !slices.Contains(granted, requiredPerm) {
		return nil, "", codedBridgeErr("PERMISSION_DENIED", "missing required permission: "+requiredPerm)
	}
	return u, host, nil
}

func codedBridgeErr(code, msg string) error {
	return &bridgeCodeErr{code: code, msg: msg}
}

type bridgeCodeErr struct {
	code string
	msg  string
}

func (e *bridgeCodeErr) Error() string      { return e.msg }
func (e *bridgeCodeErr) BridgeCode() string { return e.code }

func (s *Service) cancelPluginPkce(pluginID string) {
	if s == nil || s.pkce == nil {
		return
	}
	prefix := pluginID + ":"
	s.pkce.mu.Lock()
	var list []*pkceAttempt
	for k, a := range s.pkce.attempts {
		if strings.HasPrefix(k, prefix) {
			list = append(list, a)
			delete(s.pkce.attempts, k)
		}
	}
	s.pkce.mu.Unlock()
	for _, a := range list {
		a.stop("cancelled")
	}
}

func (a *pkceAttempt) stop(reason string) {
	a.mu.Lock()
	if a.phase == "pending" {
		a.phase = "cancelled"
		a.reason = reason
	}
	cancel := a.cancel
	srv := a.srv
	ln := a.ln
	a.cancel = nil
	a.srv = nil
	a.ln = nil
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if srv != nil {
		c, cCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cCancel()
		_ = srv.Shutdown(c)
	}
	if ln != nil {
		_ = ln.Close()
	}
}

func (a *pkceAttempt) snapshot() map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	pending := a.phase == "pending"
	return map[string]any{
		"phase":     a.phase,
		"reason":    a.reason,
		"slot":      a.slot,
		"startedAt": a.startedAt,
		"expiresAt": a.expiresAt,
		"canReopen": pending && a.authURL != "",
		"canCancel": pending,
	}
}

func (s *Service) registerOAuthBridgeMethods(r *BridgeRouter) {
	r.Register(BridgeMethodSpec{
		Method:             "auth.startPkce",
		RequiredPermission: "bridge:auth.oauth",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			return s.handleAuthStartPkce(call, params)
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "auth.reopenPkce",
		RequiredPermission: "bridge:auth.oauth",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			slot, _ := params["slot"].(string)
			s.pkce.mu.Lock()
			a := s.pkce.attempts[pkceKey(call.Plugin.ID, strings.TrimSpace(slot))]
			s.pkce.mu.Unlock()
			if a == nil {
				return nil, codedBridgeErr("NOT_FOUND", "no active sign-in attempt")
			}
			a.mu.Lock()
			phase, authURL := a.phase, a.authURL
			a.mu.Unlock()
			if phase != "pending" || authURL == "" {
				return nil, codedBridgeErr("EXPIRED", "sign-in attempt is no longer active")
			}
			if err := s.callOpenExternal(authURL); err != nil {
				return nil, err
			}
			return a.snapshot(), nil
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "auth.cancelPkce",
		RequiredPermission: "bridge:auth.oauth",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			slot, _ := params["slot"].(string)
			key := pkceKey(call.Plugin.ID, strings.TrimSpace(slot))
			s.pkce.mu.Lock()
			a := s.pkce.attempts[key]
			s.pkce.mu.Unlock()
			if a != nil {
				a.stop("cancelled")
				return a.snapshot(), nil
			}
			return map[string]any{"phase": "idle", "slot": strings.TrimSpace(slot)}, nil
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "auth.status",
		RequiredPermission: "bridge:auth.oauth",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			slot, _ := params["slot"].(string)
			slot = strings.TrimSpace(slot)
			meta, hasSecret := s.secrets.Meta(call.Plugin.ID, slot)
			out := map[string]any{
				"signedIn":  hasSecret,
				"phase":     "idle",
				"slot":      slot,
				"boundHost": meta.BoundHost,
				"mask":      meta.Mask,
			}
			if meta.ExpiresAt != "" {
				out["expiresAtText"] = meta.ExpiresAt
			}
			s.pkce.mu.Lock()
			a := s.pkce.attempts[pkceKey(call.Plugin.ID, slot)]
			s.pkce.mu.Unlock()
			if a != nil {
				snap := a.snapshot()
				if hasSecret && snap["phase"] == "signed_in" {
					out["phase"] = "signed_in"
				} else if snap["phase"] == "pending" || !hasSecret {
					out["phase"] = snap["phase"]
					out["reason"] = snap["reason"]
					out["canReopen"] = snap["canReopen"]
					out["canCancel"] = snap["canCancel"]
					out["expiresAt"] = snap["expiresAt"]
				}
			} else if hasSecret {
				out["phase"] = "signed_in"
			}
			return out, nil
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "auth.signOut",
		RequiredPermission: "bridge:auth.oauth",
		Handler: func(ctx context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			slot, _ := params["slot"].(string)
			slot = strings.TrimSpace(slot)
			if !isValidSecretSlot(slot) {
				return nil, fmt.Errorf("%w: invalid slot", ErrInvalid)
			}
			key := pkceKey(call.Plugin.ID, slot)
			s.pkce.mu.Lock()
			a := s.pkce.attempts[key]
			delete(s.pkce.attempts, key)
			s.pkce.mu.Unlock()
			if a != nil {
				a.stop("signed_out")
			}
			revokeURL, _ := params["revokeUrl"].(string)
			revokeMethod, _ := params["revokeMethod"].(string)
			if strings.TrimSpace(revokeURL) != "" {
				if plain, meta, ok, _ := s.secrets.Get(call.Plugin.ID, slot); ok && plain != "" {
					granted := EffectivePermissions(call.Plugin)
					if ru, rHost, err := s.validatePluginPublicURL(revokeURL, granted, s.allowLoopbackNet); err == nil && rHost == meta.BoundHost {
						m := strings.ToUpper(strings.TrimSpace(revokeMethod))
						if m != http.MethodDelete {
							m = http.MethodPost
						}
						rCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
						req, _ := http.NewRequestWithContext(rCtx, m, ru.String(), bytes.NewReader([]byte("{}")))
						if req != nil {
							req.Header.Set("Authorization", "Bearer "+plain)
							req.Header.Set("Content-Type", "application/json")
							hc := newNoRedirectAuthHTTPClient(s.allowLoopbackNet, 10*time.Second)
							resp, rErr := hc.Do(req)
							if rErr == nil {
								_ = resp.Body.Close()
							}
							hc.CloseIdleConnections()
						}
						cancel()
					}
				}
			}
			if err := s.secrets.Delete(call.Plugin.ID, slot); err != nil {
				return nil, err
			}
			if clearAll, _ := params["clearAllSecrets"].(bool); clearAll {
				if err := s.secrets.ClearPlugin(call.Plugin.ID); err != nil {
					return nil, err
				}
			} else if rawPrefixes := params["clearSlotPrefixes"]; rawPrefixes != nil {
				switch list := rawPrefixes.(type) {
				case []any:
					for _, item := range list {
						if pfx, ok := item.(string); ok && strings.TrimSpace(pfx) != "" {
							_, _ = s.secrets.DeleteByPrefix(call.Plugin.ID, pfx)
						}
					}
				case []string:
					for _, pfx := range list {
						if strings.TrimSpace(pfx) != "" {
							_, _ = s.secrets.DeleteByPrefix(call.Plugin.ID, pfx)
						}
					}
				}
			}
			s.clearPluginPresignTickets(call.Plugin.ID)
			return map[string]any{"signedIn": false}, nil
		},
	})
	r.Register(BridgeMethodSpec{
		Method:             "auth.openExternal",
		RequiredPermission: "bridge:ui.openExternal",
		Handler: func(_ context.Context, call BridgeCallContext, params map[string]any) (any, error) {
			rawURL, _ := params["url"].(string)
			u, err := url.Parse(strings.TrimSpace(rawURL))
			allowLoopback := s.loopbackAllowed()
			if err != nil || u.Hostname() == "" || u.User != nil {
				return nil, fmt.Errorf("%w: openExternal requires a valid https:// URL", ErrInvalid)
			}
			host := normalizeSecretHost(u.Hostname())
			schemeOK := u.Scheme == "https" || (allowLoopback && u.Scheme == "http" && isLoopbackHost(host))
			if !schemeOK {
				return nil, fmt.Errorf("%w: openExternal requires a valid https:// URL", ErrInvalid)
			}
			if isBlockedMarketplaceHost(host, allowLoopback) {
				return nil, codedBridgeErr("FORBIDDEN", "private or loopback URL blocked")
			}
			exact := u.String()
			granted := EffectivePermissions(call.Plugin)
			if !slices.Contains(granted, "network:hosts:"+host) {
				confirmToken, _ := params["confirmToken"].(string)
				if !s.pkce.consumeExternalConfirm(strings.TrimSpace(confirmToken), call.Plugin.ID, exact) {
					tok := s.pkce.issueExternalConfirm(call.Plugin.ID, exact)
					return map[string]any{
						"opened":            false,
						"needsConfirmation": true,
						"confirmToken":      tok,
						"host":              host,
						"displayUrl":        formatExternalDisplayURL(u),
					}, nil
				}
			}
			if !s.allowOpenExternal(call.Plugin.ID) {
				return nil, codedBridgeErr("RATE_LIMITED", "openExternal rate limit exceeded")
			}
			if err := s.callOpenExternal(exact); err != nil {
				return nil, err
			}
			return map[string]any{"opened": true}, nil
		},
	})
}

func (s *Service) allowOpenExternal(pluginID string) bool {
	s.pkce.mu.Lock()
	defer s.pkce.mu.Unlock()
	nowMs := s.pkce.now().UnixMilli()
	cutoff := nowMs - openExternalRateWindow.Milliseconds()
	hist := s.pkce.extHistory[pluginID]
	kept := hist[:0]
	for _, ts := range hist {
		if ts >= cutoff {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= maxOpenExternalPerWin {
		s.pkce.extHistory[pluginID] = kept
		return false
	}
	s.pkce.extHistory[pluginID] = append(kept, nowMs)
	return true
}

func (s *Service) callOpenExternal(rawURL string) error {
	s.mu.Lock()
	fn := s.openExternal
	s.mu.Unlock()
	if fn == nil {
		return codedBridgeErr("UNAVAILABLE", "system browser handler unavailable")
	}
	return fn(rawURL)
}

func (s *Service) handleAuthStartPkce(call BridgeCallContext, params map[string]any) (any, error) {
	slot, _ := params["slot"].(string)
	slot = strings.TrimSpace(slot)
	if !isValidSecretSlot(slot) {
		return nil, fmt.Errorf("%w: invalid secret slot", ErrInvalid)
	}
	granted := EffectivePermissions(call.Plugin)
	authRaw, _ := params["authorizationUrl"].(string)
	tokenRaw, _ := params["tokenUrl"].(string)
	authU, _, err := s.validatePluginPublicURL(authRaw, granted, s.allowLoopbackNet)
	if err != nil {
		return nil, err
	}
	tokenU, tokenHost, err := s.validatePluginPublicURL(tokenRaw, granted, s.allowLoopbackNet)
	if err != nil {
		return nil, err
	}
	verifier, err := randBase64URL(32)
	if err != nil {
		return nil, err
	}
	state, err := randBase64URL(16)
	if err != nil {
		return nil, err
	}
	cbPath, _ := params["callbackPath"].(string)
	cbPath = strings.TrimSpace(cbPath)
	if cbPath == "" || !strings.HasPrefix(cbPath, "/") {
		cbPath = "/callback"
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	tcpAddr := ln.Addr().(*net.TCPAddr)
	redirectURI := "http://127.0.0.1:" + strconv.Itoa(tcpAddr.Port) + cbPath

	q := authU.Query()
	if extra, ok := params["extraAuthParams"].(map[string]any); ok {
		for k, v := range extra {
			tk := strings.TrimSpace(k)
			if tk == "" || lockedAuthQueryParams[strings.ToLower(tk)] {
				continue
			}
			if str, okS := v.(string); okS {
				q.Set(tk, str)
			}
		}
	}
	// 固定核心 OAuth PKCE 参数，防止初始 URL 查询串或 extraAuthParams 覆盖
	q.Set("response_type", "code")
	q.Set("redirect_uri", redirectURI)
	q.Set("code_challenge", pkceS256(verifier))
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	if clientID, _ := params["clientId"].(string); strings.TrimSpace(clientID) != "" {
		q.Set("client_id", strings.TrimSpace(clientID))
	} else {
		q.Del("client_id")
	}
	q.Del("response_mode")
	authU.RawQuery = q.Encode()

	ctx, cancel := context.WithTimeout(context.Background(), s.pkce.timeout)
	now := s.pkce.now()
	bodyFmt, _ := params["tokenBodyFormat"].(string)
	if bodyFmt != "form" {
		bodyFmt = "json"
	}
	tokenPath, _ := params["tokenJsonPath"].(string)
	clientID, _ := params["clientId"].(string)
	extraBody, _ := params["extraTokenBody"].(map[string]any)

	attempt := &pkceAttempt{
		pluginID:    call.Plugin.ID,
		slot:        slot,
		authURL:     authU.String(),
		tokenURL:    tokenU.String(),
		tokenHost:   tokenHost,
		clientID:    strings.TrimSpace(clientID),
		redirectURI: redirectURI,
		verifier:    verifier,
		state:       state,
		bodyFormat:  bodyFmt,
		tokenPath:   strings.TrimSpace(tokenPath),
		extraBody:   extraBody,
		phase:       "pending",
		startedAt:   now.UnixMilli(),
		expiresAt:   now.Add(s.pkce.timeout).UnixMilli(),
		cancel:      cancel,
		ln:          ln,
	}

	key := pkceKey(call.Plugin.ID, slot)
	s.pkce.mu.Lock()
	prev := s.pkce.attempts[key]
	s.pkce.attempts[key] = attempt
	s.pkce.mu.Unlock()
	if prev != nil {
		prev.stop("replaced")
	}

	mux := http.NewServeMux()
	mux.HandleFunc(cbPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet || r.URL.Path != cbPath || r.Header.Get("Origin") != "" {
			http.Error(w, "Not found", http.StatusNotFound)
			return
		}
		gotState := r.URL.Query().Get("state")
		if len(gotState) != len(attempt.state) || subtle.ConstantTimeCompare([]byte(gotState), []byte(attempt.state)) != 1 {
			http.Error(w, "Invalid state", http.StatusBadRequest)
			return
		}
		if errParam := r.URL.Query().Get("error"); errParam != "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, pkceResultPage("Authorization was cancelled. You can close this window."))
			go attempt.stop("denied")
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" || !attempt.handled.CompareAndSwap(false, true) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, pkceResultPage("This sign-in link is invalid or already used."))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, pkceResultPage("Signed in. You can close this window and return to Nomi."))
		go s.finishPkceExchange(ctx, attempt, code)
	})
	attempt.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = attempt.srv.Serve(ln) }()
	go func() {
		<-ctx.Done()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			attempt.stop("timeout")
		}
	}()

	if err := s.callOpenExternal(attempt.authURL); err != nil {
		attempt.stop("browser_unavailable")
		return nil, err
	}
	return attempt.snapshot(), nil
}

func (s *Service) finishPkceExchange(parentCtx context.Context, a *pkceAttempt, code string) {
	defer a.stop("done")
	exCtx, cancel := context.WithTimeout(parentCtx, pkceExchangeTimeout)
	defer cancel()

	var bodyReader io.Reader
	var contentType string
	if a.bodyFormat == "form" {
		form := url.Values{}
		form.Set("grant_type", "authorization_code")
		form.Set("code", code)
		form.Set("code_verifier", a.verifier)
		form.Set("redirect_uri", a.redirectURI)
		if a.clientID != "" {
			form.Set("client_id", a.clientID)
		}
		bodyReader = strings.NewReader(form.Encode())
		contentType = "application/x-www-form-urlencoded"
	} else {
		payload := map[string]any{}
		for k, v := range a.extraBody {
			tk := strings.TrimSpace(k)
			if tk == "" || lockedTokenBodyKeys[strings.ToLower(tk)] {
				continue
			}
			payload[tk] = v
		}
		payload["grant_type"] = "authorization_code"
		payload["code"] = code
		payload["codeVerifier"] = a.verifier
		payload["code_verifier"] = a.verifier
		payload["redirectUri"] = a.redirectURI
		payload["redirect_uri"] = a.redirectURI
		if a.clientID != "" {
			payload["clientId"] = a.clientID
			payload["client_id"] = a.clientID
		}
		b, _ := json.Marshal(payload)
		bodyReader = bytes.NewReader(b)
		contentType = "application/json"
	}

	req, err := http.NewRequestWithContext(exCtx, http.MethodPost, a.tokenURL, bodyReader)
	if err != nil {
		a.mu.Lock()
		a.phase, a.reason = "error", "exchange_request_failed"
		a.mu.Unlock()
		return
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Cache-Control", "no-store")

	hc := newNoRedirectAuthHTTPClient(s.allowLoopbackNet, pkceExchangeTimeout)
	defer hc.CloseIdleConnections()
	resp, err := hc.Do(req)
	if err != nil {
		a.mu.Lock()
		a.phase, a.reason = "error", "network"
		a.mu.Unlock()
		return
	}
	defer func() { _ = resp.Body.Close() }()
	buf, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		a.mu.Lock()
		a.phase, a.reason = "error", "redirect_rejected"
		a.mu.Unlock()
		return
	}
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		a.mu.Lock()
		a.phase, a.reason = "error", fmt.Sprintf("http_%d", resp.StatusCode)
		a.mu.Unlock()
		return
	}
	var parsed any
	if err := json.Unmarshal(buf, &parsed); err != nil {
		a.mu.Lock()
		a.phase, a.reason = "error", "invalid_token_json"
		a.mu.Unlock()
		return
	}
	token, expiresAt := extractTokenFromJSON(parsed, a.tokenPath)
	if token == "" {
		a.mu.Lock()
		a.phase, a.reason = "error", "token_missing"
		a.mu.Unlock()
		return
	}
	if _, err := s.secrets.Set(a.pluginID, a.slot, token, a.tokenHost, expiresAt); err != nil {
		a.mu.Lock()
		a.phase, a.reason = "error", "secret_store_failed"
		a.mu.Unlock()
		return
	}
	a.mu.Lock()
	a.phase = "signed_in"
	a.reason = ""
	a.mu.Unlock()
}

func extractTokenFromJSON(parsed any, explicitPath string) (string, string) {
	paths := []string{"token", "access_token", "data.token", "data.access_token"}
	if explicitPath != "" {
		paths = append([]string{explicitPath}, paths...)
	}
	token := ""
	for _, p := range paths {
		if v, ok := getJSONPath(parsed, p); ok {
			if s, okS := v.(string); okS && strings.TrimSpace(s) != "" {
				token = strings.TrimSpace(s)
				break
			}
		}
	}
	expiresAt := ""
	for _, ep := range []string{"expiresAt", "expires_at", "data.expiresAt"} {
		if v, ok := getJSONPath(parsed, ep); ok {
			if s, okS := v.(string); okS && strings.TrimSpace(s) != "" {
				expiresAt = strings.TrimSpace(s)
				break
			}
		}
	}
	return token, expiresAt
}

func pkceResultPage(msg string) string {
	return `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Nomi</title></head>` +
		`<body style="font:15px/1.5 -apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;margin:0;display:grid;place-items:center;min-height:100vh;color:#18181b;background:#f6f6f7">` +
		`<main style="max-width:360px;padding:32px;text-align:center"><p>` + html.EscapeString(msg) + `</p></main></body></html>`
}
