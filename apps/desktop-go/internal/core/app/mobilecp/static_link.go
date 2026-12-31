package mobilecp

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/staticlink"
)

// StaticLinkInfo summarizes an imported or generated static link (no secret URI).
type StaticLinkInfo struct {
	Device Device `json:"device"`
	Link   string `json:"link,omitempty"` // populated only on CreateStaticLink
}

// RelayConfigSnapshot returns the current relay URL and optional access secret for host pairing.
func (s *Service) RelayConfigSnapshot() (enabled bool, url string, accessSecret string) {
	s.mu.Lock()
	enabled, url = s.relay.Enabled, s.relay.URL
	s.mu.Unlock()
	accessSecret = relayAccessSecret()
	return enabled, url, accessSecret
}

// CreateStaticLink creates a nomi-link://v1 static connection link using the currently
// configured relay (or explicit overrides) and registers the corresponding desktop device.
func (s *Service) CreateStaticLink(name string, scopes []string, relayURL, relayAccess string) (StaticLinkInfo, error) {
	if relayURL == "" {
		_, curURL, curSecret := s.RelayConfigSnapshot()
		relayURL = curURL
		if relayAccess == "" {
			relayAccess = curSecret
		}
	}
	if relayURL == "" {
		return StaticLinkInfo{}, ErrRelayNeedsURL
	}
	uri, payload, derived, err := staticlink.Generate(relayURL, relayAccess, name, scopes)
	if err != nil {
		return StaticLinkInfo{}, errCode(CodeBadInput, err.Error())
	}
	var accPtr *string
	if payload.A != "" {
		v := payload.A
		accPtr = &v
	}
	if err := s.SetRelay(true, payload.R, accPtr); err != nil {
		return StaticLinkInfo{}, err
	}
	dev, err := s.devices.upsertStatic(
		derived.DeviceID,
		firstNonEmpty(payload.N, "desktop"),
		derived.DeviceToken,
		derived.RelayKeyB64,
		derived.MailboxID,
		derived.KeyDigest,
		payload.S,
	)
	if err != nil {
		return StaticLinkInfo{}, err
	}
	s.refreshRelay()
	s.changed()
	return StaticLinkInfo{Device: dev, Link: uri}, nil
}

// ImportStaticLink validates and imports a nomi-link://v1 connection link, configures
// the relay if not disabled, registers the static desktop device idempotently, and
// immediately refreshes relay workers without restarting the daemon.
func (s *Service) ImportStaticLink(uri string) (Device, error) {
	payload, derived, err := staticlink.Parse(uri)
	if err != nil {
		return Device{}, errCode(CodeBadInput, err.Error())
	}
	var accPtr *string
	if payload.A != "" {
		v := payload.A
		accPtr = &v
	} else if _, curURL, _ := s.RelayConfigSnapshot(); curURL != "" && curURL != payload.R {
		empty := ""
		accPtr = &empty
	}
	if err := s.SetRelay(true, payload.R, accPtr); err != nil {
		return Device{}, err
	}
	dev, err := s.devices.upsertStatic(
		derived.DeviceID,
		firstNonEmpty(payload.N, "desktop"),
		derived.DeviceToken,
		derived.RelayKeyB64,
		derived.MailboxID,
		derived.KeyDigest,
		payload.S,
	)
	if err != nil {
		return Device{}, err
	}
	_ = s.devices.markRelaySynced(dev.ID, payload.R)
	s.refreshRelay()
	s.changed()
	return dev, nil
}

// SSHPairRequest carries non-secret & relay bootstrap fields passed over SSH stdin JSON.
type SSHPairRequest struct {
	ClientName   string   `json:"clientName"`
	ClientTLSPin string   `json:"clientTlsPin,omitempty"`
	Scopes       []string `json:"scopes,omitempty"`
	SyncRelay    bool     `json:"syncRelay,omitempty"`
	RelayURL     string   `json:"relayUrl,omitempty"`
	RelayAccess  string   `json:"relayAccess,omitempty"`
}

// SSHPairResponse is written back to SSH stdout JSON after issuing desktop credentials.
type SSHPairResponse struct {
	DeviceID     string   `json:"deviceId"`
	DeviceToken  string   `json:"deviceToken"`
	RelayKey     string   `json:"relayKey,omitempty"`
	RelayMailbox string   `json:"relayMailbox,omitempty"`
	RelayURL     string   `json:"relayUrl,omitempty"`
	RelayAccess  string   `json:"relayAccess,omitempty"`
	TLSPin       string   `json:"tlsPin"`
	Hostname     string   `json:"hostname"`
	Port         int      `json:"port,omitempty"`
	LANAddresses []string `json:"lanAddresses,omitempty"`
	Scopes       []string `json:"scopes"`
}

// IssueSSHBootstrapPair registers a desktop peer authorized via SSH stdin bootstrap.
func (s *Service) IssueSSHBootstrapPair(req SSHPairRequest) (SSHPairResponse, error) {
	if req.ClientTLSPin != "" && req.ClientTLSPin == s.TLSPin() {
		return SSHPairResponse{}, errors.New("refusing to pair with self (matching TLS pin)")
	}
	scopes := staticlink.NormalizeScopes(req.Scopes)
	if req.SyncRelay && req.RelayURL != "" {
		var accPtr *string
		if req.RelayAccess != "" {
			v := req.RelayAccess
			accPtr = &v
		}
		if err := s.SetRelay(true, req.RelayURL, accPtr); err != nil {
			return SSHPairResponse{}, err
		}
	}
	digest := sha256.Sum256([]byte("ssh-bootstrap:" + req.ClientName + ":" + hex.EncodeToString([]byte(s.now().String()))))
	dev, tok, relayCred, err := s.devices.issueDesktop(cleanPeerLabel(req.ClientName, "desktop"), digest, scopes)
	if err != nil {
		return SSHPairResponse{}, err
	}
	_, curURL, curSecret := s.RelayConfigSnapshot()
	if curURL != "" {
		_ = s.devices.markRelaySynced(dev.ID, curURL)
	}
	s.refreshRelay()
	s.changed()
	return SSHPairResponse{
		DeviceID:     dev.ID,
		DeviceToken:  tok,
		RelayKey:     relayCred.Key,
		RelayMailbox: relayCred.Mailbox,
		RelayURL:     curURL,
		RelayAccess:  curSecret,
		TLSPin:       s.TLSPin(),
		Hostname:     ComputerName(),
		Port:         s.listenPort(),
		LANAddresses: s.lan(),
		Scopes:       scopes,
	}, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func cleanPeerLabel(raw, fallback string) string {
	if raw == "" {
		return fallback
	}
	if len(raw) > 64 {
		return raw[:64]
	}
	return raw
}
