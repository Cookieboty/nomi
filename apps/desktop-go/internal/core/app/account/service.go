package account

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
)

const keyringAccountKey = "account:tokens"

// Deps supplies host services and storage configuration for account.Service.
type Deps struct {
	UserData     string
	AppVersion   string
	BaseURL      string
	OpenExternal func(string) error
	OnChanged    func(State)
	HTTPClient   *http.Client
}

// Service manages the optional Nomi cloud account lifecycle.
// It is strictly offline-tolerant: transient network errors never clear cached credentials.
type Service struct {
	mu           sync.Mutex
	baseURL      string
	profilePath  string
	keyringSvc   string
	appVersion   string
	openExternal func(string) error
	onChanged    func(State)
	api          *apiClient

	state   State
	tokens  *storedTokens
	pending *pkceSession

	ctx    context.Context
	cancel context.CancelFunc
	closed bool
}

// New constructs an account Service and hydrates any cached local profile & keyring tokens.
func New(d Deps) *Service {
	baseURL := strings.TrimSpace(d.BaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("NOMI_AUTH_BASE_URL"))
	}
	if baseURL == "" {
		baseURL = DefaultAuthBaseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")

	keyringSvc := hostports.GoProductName
	if strings.TrimSpace(keyringSvc) == "" {
		keyringSvc = "Nomi"
	}
	appVersion := strings.TrimSpace(d.AppVersion)
	if appVersion == "" {
		appVersion = hostports.AppVersion
	}

	ctx, cancel := context.WithCancel(context.Background())
	s := &Service{
		baseURL:      baseURL,
		profilePath:  filepath.Join(d.UserData, "account", "profile.json"),
		keyringSvc:   keyringSvc,
		appVersion:   appVersion,
		openExternal: d.OpenExternal,
		onChanged:    d.OnChanged,
		api:          newAPIClient(baseURL, d.HTTPClient),
		state: State{
			Status:      StatusSignedOut,
			Online:      true,
			AuthBaseURL: baseURL,
		},
		ctx:    ctx,
		cancel: cancel,
	}
	s.loadFromDiskAndKeyring()
	return s
}

func (s *Service) loadFromDiskAndKeyring() {
	var profile UserProfile
	if raw, err := os.ReadFile(s.profilePath); err == nil {
		if json.Unmarshal(raw, &profile) == nil && profile.ID != "" {
			if tokRaw, kerr := security.KeyringGetFor(s.keyringSvc, keyringAccountKey); kerr == nil {
				var tok storedTokens
				if json.Unmarshal([]byte(tokRaw), &tok) == nil && tok.RefreshToken != "" {
					p := profile
					s.tokens = &tok
					s.state = State{
						Status:      StatusSignedIn,
						Online:      true,
						AuthBaseURL: s.baseURL,
						DeviceID:    tok.DeviceID,
						User:        &p,
						UpdatedAt:   time.Now().UnixMilli(),
					}
				}
			}
		}
	}
}

func (s *Service) deviceMetadata() deviceMeta {
	host, _ := os.Hostname()
	host = strings.TrimSpace(host)
	if host == "" {
		host = "Nomi Desktop"
	}
	return deviceMeta{
		Kind:       "desktop",
		Name:       host,
		Platform:   runtime.GOOS + "-" + runtime.GOARCH,
		AppVersion: s.appVersion,
	}
}

func (s *Service) cloneStateLocked() State {
	out := s.state
	if s.state.User != nil {
		u := *s.state.User
		u.Providers = append([]string(nil), s.state.User.Providers...)
		u.Identities = append([]IdentityView(nil), s.state.User.Identities...)
		out.User = &u
	}
	return out
}

func (s *Service) emit(st State) {
	if s.onChanged != nil {
		s.onChanged(st)
	}
}

// StartBackground refreshes the cached account session asynchronously without blocking startup.
func (s *Service) StartBackground() {
	go func() {
		if s.State().Status == StatusSignedIn {
			ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
			_, _ = s.RefreshProfile(ctx)
			cancel()
		}
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				if s.State().Status == StatusSignedIn {
					ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
					_, _ = s.ensureFreshAccessToken(ctx)
					cancel()
				}
			}
		}
	}()
}

// State returns the current sanitized account state.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cloneStateLocked()
}

// StartLogin initiates a loopback PKCE browser login flow for the given provider ("github", "google", or "").
func (s *Service) StartLogin(provider string) (State, error) {
	s.mu.Lock()
	if s.pending != nil {
		s.pending.close()
		s.pending = nil
	}
	sess, authURL, err := startPKCESession(s.baseURL, provider)
	if err != nil {
		s.mu.Unlock()
		return s.State(), err
	}
	s.pending = sess
	s.state.Status = StatusSigningIn
	s.state.PendingProvider = provider
	s.state.LastError = ""
	s.state.UpdatedAt = time.Now().UnixMilli()
	snap := s.cloneStateLocked()
	s.mu.Unlock()

	s.emit(snap)
	go s.waitForLogin(sess)

	if s.openExternal != nil {
		if err := s.openExternal(authURL); err != nil {
			log.Printf("[account] open external browser failed: %v", err)
			s.CancelLogin()
			return s.State(), err
		}
	}
	return snap, nil
}

func (s *Service) waitForLogin(sess *pkceSession) {
	defer sess.close()
	timer := time.NewTimer(pkceTimeout)
	defer timer.Stop()

	var res pkceResult
	select {
	case <-s.ctx.Done():
		return
	case <-timer.C:
		res = pkceResult{errCode: "oauth_state_invalid"}
	case r, ok := <-sess.res:
		if !ok {
			return
		}
		res = r
	}

	s.mu.Lock()
	if s.pending != sess {
		s.mu.Unlock()
		return
	}
	s.pending = nil
	s.mu.Unlock()

	if res.errCode != "" || res.code == "" {
		s.mu.Lock()
		if s.tokens != nil && s.state.User != nil {
			s.state.Status = StatusSignedIn
		} else {
			s.state.Status = StatusSignedOut
		}
		s.state.PendingProvider = ""
		s.state.LastError = res.errCode
		s.state.UpdatedAt = time.Now().UnixMilli()
		snap := s.cloneStateLocked()
		s.mu.Unlock()
		s.emit(snap)
		return
	}

	ctx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
	defer cancel()
	tokResp, err := s.api.exchangeCode(ctx, res.code, sess.verifier, sess.redirectURI, s.deviceMetadata())
	if err != nil {
		s.mu.Lock()
		s.state.Status = StatusSignedOut
		if s.tokens != nil && s.state.User != nil {
			s.state.Status = StatusSignedIn
		}
		s.state.PendingProvider = ""
		s.state.LastError = "exchange_failed"
		s.state.UpdatedAt = time.Now().UnixMilli()
		snap := s.cloneStateLocked()
		s.mu.Unlock()
		s.emit(snap)
		return
	}

	tok := storedTokens{
		AccessToken:  tokResp.AccessToken,
		RefreshToken: tokResp.RefreshToken,
		ExpiresAt:    tokResp.ExpiresAt,
		DeviceID:     tokResp.DeviceID,
	}
	if err := s.persistSession(tok, *tokResp.User); err != nil {
		log.Printf("[account] persist session failed: %v", err)
		s.mu.Lock()
		s.state.Status = StatusSignedOut
		s.state.PendingProvider = ""
		s.state.LastError = "keyring_unavailable"
		snap := s.cloneStateLocked()
		s.mu.Unlock()
		s.emit(snap)
		return
	}

	s.mu.Lock()
	s.tokens = &tok
	u := *tokResp.User
	s.state = State{
		Status:      StatusSignedIn,
		Online:      true,
		AuthBaseURL: s.baseURL,
		DeviceID:    tok.DeviceID,
		User:        &u,
		UpdatedAt:   time.Now().UnixMilli(),
	}
	snap := s.cloneStateLocked()
	s.mu.Unlock()
	s.emit(snap)
}

// HandleDeepLink routes nomi://auth/callback?... URLs to the active PKCE login session.
func (s *Service) HandleDeepLink(rawURL string) bool {
	code, state, errCode, ok := ParseAuthDeepLink(rawURL)
	if !ok {
		return false
	}
	s.mu.Lock()
	sess := s.pending
	s.mu.Unlock()
	if sess == nil {
		return true
	}
	sess.submitDeepLink(code, state, errCode)
	return true
}

// CancelLogin aborts any pending browser login and tears down the loopback listener.
func (s *Service) CancelLogin() State {
	s.mu.Lock()
	if s.pending != nil {
		s.pending.close()
		s.pending = nil
	}
	if s.state.Status == StatusSigningIn {
		if s.tokens != nil && s.state.User != nil {
			s.state.Status = StatusSignedIn
		} else {
			s.state.Status = StatusSignedOut
		}
		s.state.PendingProvider = ""
		s.state.UpdatedAt = time.Now().UnixMilli()
	}
	snap := s.cloneStateLocked()
	s.mu.Unlock()
	s.emit(snap)
	return snap
}

func (s *Service) persistSession(tok storedTokens, user UserProfile) error {
	tokBytes, err := json.Marshal(tok)
	if err != nil {
		return err
	}
	if err := security.KeyringSetFor(s.keyringSvc, keyringAccountKey, string(tokBytes)); err != nil {
		return err
	}
	profileBytes, err := json.MarshalIndent(user, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.profilePath), 0o700); err != nil {
		return err
	}
	return utils.WritePrivateFile(s.profilePath, string(profileBytes)+"\n")
}

// SetOpenExternal updates the browser opener used by StartLogin and OpenWebAccount.
func (s *Service) SetOpenExternal(fn func(string) error) {
	s.mu.Lock()
	s.openExternal = fn
	s.mu.Unlock()
}

func (s *Service) clearLocalSession(reason string) State {
	_ = security.KeyringDeleteFor(s.keyringSvc, keyringAccountKey)
	_ = os.Remove(s.profilePath)
	s.mu.Lock()
	if s.pending != nil {
		s.pending.close()
		s.pending = nil
	}
	s.tokens = nil
	s.state = State{
		Status:      StatusSignedOut,
		Online:      true,
		AuthBaseURL: s.baseURL,
		LastError:   reason,
		UpdatedAt:   time.Now().UnixMilli(),
	}
	snap := s.cloneStateLocked()
	s.mu.Unlock()
	s.emit(snap)
	return snap
}

func (s *Service) ensureFreshAccessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	tok := s.tokens
	s.mu.Unlock()
	if tok == nil || tok.RefreshToken == "" {
		return "", ErrSessionRevoked
	}
	if tok.AccessToken != "" && tok.ExpiresAt > time.Now().Add(90*time.Second).UnixMilli() {
		return tok.AccessToken, nil
	}
	resp, err := s.api.refresh(ctx, tok.RefreshToken, s.deviceMetadata())
	if err != nil {
		if errors.Is(err, ErrSessionRevoked) {
			s.clearLocalSession("session_revoked")
			return "", ErrSessionRevoked
		}
		s.markOffline()
		return "", err
	}
	nextTok := storedTokens{
		AccessToken:  resp.AccessToken,
		RefreshToken: resp.RefreshToken,
		ExpiresAt:    resp.ExpiresAt,
		DeviceID:     resp.DeviceID,
	}
	s.mu.Lock()
	var profile UserProfile
	if resp.User != nil {
		profile = *resp.User
	} else if s.state.User != nil {
		profile = *s.state.User
	}
	s.mu.Unlock()
	if err := s.persistSession(nextTok, profile); err != nil {
		return "", err
	}
	s.mu.Lock()
	s.tokens = &nextTok
	if resp.User != nil {
		u := *resp.User
		s.state.User = &u
	}
	s.state.DeviceID = nextTok.DeviceID
	s.state.Online = true
	s.state.LastError = ""
	s.state.UpdatedAt = time.Now().UnixMilli()
	snap := s.cloneStateLocked()
	s.mu.Unlock()
	s.emit(snap)
	return nextTok.AccessToken, nil
}

func (s *Service) markOffline() {
	s.mu.Lock()
	changed := s.state.Online
	s.state.Online = false
	s.state.UpdatedAt = time.Now().UnixMilli()
	snap := s.cloneStateLocked()
	s.mu.Unlock()
	if changed {
		s.emit(snap)
	}
}

// RefreshProfile updates cached profile details from the server while tolerating offline errors.
func (s *Service) RefreshProfile(ctx context.Context) (State, error) {
	accessToken, err := s.ensureFreshAccessToken(ctx)
	if err != nil {
		return s.State(), err
	}
	user, err := s.api.fetchMe(ctx, accessToken)
	if err != nil {
		if errors.Is(err, ErrSessionRevoked) {
			return s.clearLocalSession("session_revoked"), err
		}
		s.markOffline()
		return s.State(), err
	}
	s.mu.Lock()
	tok := s.tokens
	s.mu.Unlock()
	if tok != nil {
		_ = s.persistSession(*tok, *user)
	}
	s.mu.Lock()
	u := *user
	s.state.User = &u
	s.state.Online = true
	s.state.LastError = ""
	s.state.UpdatedAt = time.Now().UnixMilli()
	snap := s.cloneStateLocked()
	s.mu.Unlock()
	s.emit(snap)
	return snap, nil
}

// ListDevices fetches active devices for the signed-in account.
func (s *Service) ListDevices(ctx context.Context) (ListDevicesOutput, error) {
	accessToken, err := s.ensureFreshAccessToken(ctx)
	if err != nil {
		return ListDevicesOutput{Devices: []DeviceView{}}, err
	}
	devs, err := s.api.listDevices(ctx, accessToken)
	if err != nil {
		if errors.Is(err, ErrSessionRevoked) {
			s.clearLocalSession("session_revoked")
		} else {
			s.markOffline()
		}
		return ListDevicesOutput{Devices: []DeviceView{}}, err
	}
	if devs == nil {
		devs = []DeviceView{}
	}
	return ListDevicesOutput{Devices: devs}, nil
}

// RevokeDevice revokes a device remotely; if it is the current device, local credentials are cleared.
func (s *Service) RevokeDevice(ctx context.Context, deviceID string) (RevokeDeviceOutput, error) {
	accessToken, err := s.ensureFreshAccessToken(ctx)
	if err != nil {
		return RevokeDeviceOutput{Revoked: false, DeviceID: deviceID}, err
	}
	if err := s.api.revokeDevice(ctx, accessToken, deviceID); err != nil {
		return RevokeDeviceOutput{Revoked: false, DeviceID: deviceID}, err
	}
	s.mu.Lock()
	isCurrent := s.state.DeviceID != "" && s.state.DeviceID == deviceID
	s.mu.Unlock()
	if isCurrent {
		s.clearLocalSession("")
	}
	return RevokeDeviceOutput{Revoked: true, DeviceID: deviceID}, nil
}

// SignOut attempts remote revocation and unconditionally clears local credentials.
func (s *Service) SignOut(ctx context.Context) State {
	s.mu.Lock()
	tok := s.tokens
	s.mu.Unlock()
	if tok != nil && tok.RefreshToken != "" {
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = s.api.revokeToken(rctx, tok.RefreshToken)
		cancel()
	}
	return s.clearLocalSession("")
}

// OpenWebAccount opens the web account center in the user's default system browser.
func (s *Service) OpenWebAccount() error {
	if s.openExternal == nil {
		return nil
	}
	return s.openExternal(s.baseURL + "/account")
}

// Close shuts down background refresh loops and any pending loopback listener.
func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	if s.pending != nil {
		s.pending.close()
		s.pending = nil
	}
	s.mu.Unlock()
	s.cancel()
}
