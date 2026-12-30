// Package staticlink implements pre-shared relay connection links (nomi-link://v1#<base64url JSON>).
// A 256-bit linkKey deterministically derives both relayKey (which in turn derives mailboxId and
// relayAuth via relaycrypto.Derive) and deviceToken via HKDF-SHA256.
//
// The relay server only ever sees mailboxId and relayAuth; it cannot derive linkKey, relayKey,
// deviceToken, or decrypt any E2EE traffic. See docs/design/remote-desktop-relay.md §5.2.
package staticlink

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/relaycrypto"
)

const (
	SchemePrefix = "nomi-link://v1#"
	Version      = 1
	KeySize      = 32

	infoRelayKey    = "nomi-link/v1/relay-key"
	infoDeviceToken = "nomi-link/v1/device-token"
	tokenPrefix     = "nomi-dev-"
)

var (
	ErrInvalidLink = errors.New("staticlink: invalid connection link")
	ErrInvalidKey  = errors.New("staticlink: invalid link key")
)

// Payload is the compact JSON stored in the URL fragment (never sent to HTTP servers).
type Payload struct {
	V int      `json:"v"`
	K string   `json:"k"`           // 43-char base64url(32B linkKey)
	R string   `json:"r"`           // wss:// relay base URL (ws:// allowed for loopback tests)
	A string   `json:"a,omitempty"` // optional relay access secret
	N string   `json:"n,omitempty"` // optional human-readable display name
	S []string `json:"s,omitempty"` // granted scopes (default ["control"])
}

// Derived holds the deterministic credentials derived from a linkKey.
type Derived struct {
	DeviceID    string
	DeviceToken string
	RelayKey    []byte
	RelayKeyB64 string
	MailboxID   string
	RelayAuth   string
	KeyDigest   [sha256.Size]byte
}

// NewLinkKey generates a fresh 256-bit random root key.
func NewLinkKey() ([]byte, error) {
	k := make([]byte, KeySize)
	if _, err := rand.Read(k); err != nil {
		return nil, fmt.Errorf("staticlink: random key: %w", err)
	}
	return k, nil
}

// NormalizeScopes validates and deduplicates scopes, defaulting to ["control"].
func NormalizeScopes(scopes []string) []string {
	allowed := map[string]bool{
		"control":         true,
		"workspace.read":  true,
		"terminal":        true,
		"providers.write": true,
		"delegate":        true,
	}
	seen := map[string]bool{}
	var out []string
	for _, s := range scopes {
		s = strings.TrimSpace(s)
		if !allowed[s] || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if len(out) == 0 {
		return []string{"control"}
	}
	return out
}

// Derive deterministically computes deviceId, deviceToken, relayKey, mailboxId, and relayAuth.
func Derive(linkKey []byte) (Derived, error) {
	if len(linkKey) != KeySize {
		return Derived{}, ErrInvalidKey
	}
	relayKey, err := hkdf.Key(sha256.New, linkKey, nil, infoRelayKey, relaycrypto.KeySize)
	if err != nil {
		return Derived{}, fmt.Errorf("staticlink: derive relay key: %w", err)
	}
	tokBytes, err := hkdf.Key(sha256.New, linkKey, nil, infoDeviceToken, 32)
	if err != nil {
		return Derived{}, fmt.Errorf("staticlink: derive device token: %w", err)
	}
	mailbox, auth, err := relaycrypto.Derive(relayKey)
	if err != nil {
		return Derived{}, err
	}
	prefix := mailbox
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	return Derived{
		DeviceID:    "lnk-" + prefix,
		DeviceToken: tokenPrefix + hex.EncodeToString(tokBytes),
		RelayKey:    relayKey,
		RelayKeyB64: base64.RawURLEncoding.EncodeToString(relayKey),
		MailboxID:   mailbox,
		RelayAuth:   auth,
		KeyDigest:   sha256.Sum256(linkKey),
	}, nil
}

// Generate creates a new static link URI and its derived credentials.
func Generate(relayURL, relayAccess, name string, scopes []string) (string, Payload, Derived, error) {
	cleanURL, err := validateRelayURL(relayURL)
	if err != nil {
		return "", Payload{}, Derived{}, err
	}
	key, err := NewLinkKey()
	if err != nil {
		return "", Payload{}, Derived{}, err
	}
	derived, err := Derive(key)
	if err != nil {
		return "", Payload{}, Derived{}, err
	}
	p := Payload{
		V: Version,
		K: base64.RawURLEncoding.EncodeToString(key),
		R: cleanURL,
		A: strings.TrimSpace(relayAccess),
		N: cleanLabel(name),
		S: NormalizeScopes(scopes),
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", Payload{}, Derived{}, err
	}
	return SchemePrefix + base64.RawURLEncoding.EncodeToString(raw), p, derived, nil
}

// Parse validates and decodes a nomi-link://v1#<base64url JSON> connection link.
func Parse(uri string) (Payload, Derived, error) {
	s := strings.TrimSpace(uri)
	frag, ok := strings.CutPrefix(s, SchemePrefix)
	if !ok || frag == "" {
		return Payload{}, Derived{}, ErrInvalidLink
	}
	raw, err := base64.RawURLEncoding.DecodeString(frag)
	if err != nil {
		return Payload{}, Derived{}, ErrInvalidLink
	}
	var p Payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return Payload{}, Derived{}, ErrInvalidLink
	}
	if p.V != Version || len(p.K) == 0 {
		return Payload{}, Derived{}, ErrInvalidLink
	}
	key, err := base64.RawURLEncoding.DecodeString(p.K)
	if err != nil || len(key) != KeySize {
		return Payload{}, Derived{}, ErrInvalidKey
	}
	cleanURL, err := validateRelayURL(p.R)
	if err != nil {
		return Payload{}, Derived{}, err
	}
	p.R = cleanURL
	p.A = strings.TrimSpace(p.A)
	if p.A != "" && !validAccessSecret(p.A) {
		return Payload{}, Derived{}, fmt.Errorf("%w: invalid relay access secret", ErrInvalidLink)
	}
	p.N = cleanLabel(p.N)
	p.S = NormalizeScopes(p.S)
	d, err := Derive(key)
	if err != nil {
		return Payload{}, Derived{}, err
	}
	return p, d, nil
}

func validateRelayURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("%w: relay url is required", ErrInvalidLink)
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w: invalid relay url", ErrInvalidLink)
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	loopback := host == "127.0.0.1" || host == "localhost" || host == "::1"
	if scheme != "wss" && !(scheme == "ws" && loopback) {
		return "", fmt.Errorf("%w: relay url must use wss:// (ws:// allowed on loopback)", ErrInvalidLink)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func validAccessSecret(s string) bool {
	if len(s) == 0 || len(s) > 110 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '~' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

func cleanLabel(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}
