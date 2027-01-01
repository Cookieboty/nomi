package account

import "errors"

// DefaultAuthBaseURL is the production Nomi web & OAuth origin.
const DefaultAuthBaseURL = "https://withnomi.app"

const (
	// StatusSignedOut indicates no account is currently linked on this device.
	StatusSignedOut Status = "signed_out"
	// StatusSigningIn indicates an external browser OAuth PKCE attempt is active.
	StatusSigningIn Status = "signing_in"
	// StatusSignedIn indicates a cached or live verified account identity is present.
	StatusSignedIn Status = "signed_in"
)

// Status represents the high-level desktop account authentication lifecycle.
type Status string

// ErrSessionRevoked is returned when the server explicitly invalidates this device's refresh token.
var ErrSessionRevoked = errors.New("account session revoked")

// IdentityView describes a linked external OAuth identity (never contains provider tokens).
type IdentityView struct {
	Provider  string  `json:"provider"`
	Email     string  `json:"email"`
	Username  *string `json:"username,omitempty"`
	AvatarURL *string `json:"avatarUrl,omitempty"`
	CreatedAt int64   `json:"createdAt,omitempty"`
}

// UserProfile holds the sanitized, non-secret user identity cached for offline cold start.
type UserProfile struct {
	ID          string         `json:"id"`
	Email       string         `json:"email"`
	DisplayName string         `json:"displayName"`
	AvatarURL   *string        `json:"avatarUrl,omitempty"`
	Providers   []string       `json:"providers"`
	Identities  []IdentityView `json:"identities,omitempty"`
}

// State is the contract payload returned to chat and settings views (zero tokens).
type State struct {
	Status          Status       `json:"status"`
	Online          bool         `json:"online"`
	AuthBaseURL     string       `json:"authBaseUrl"`
	DeviceID        string       `json:"deviceId,omitempty"`
	User            *UserProfile `json:"user"`
	PendingProvider string       `json:"pendingProvider,omitempty"`
	LastError       string       `json:"lastError,omitempty"`
	UpdatedAt       int64        `json:"updatedAt,omitempty"`
}

// DeviceView describes a device registered under the signed-in account.
type DeviceView struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	Name       string  `json:"name"`
	Platform   string  `json:"platform"`
	AppVersion *string `json:"appVersion,omitempty"`
	Country    *string `json:"country,omitempty"`
	LastSeenAt int64   `json:"lastSeenAt"`
	CreatedAt  int64   `json:"createdAt,omitempty"`
	Current    bool    `json:"current,omitempty"`
}

// ListDevicesOutput wraps the account device list for contract serialization.
type ListDevicesOutput struct {
	Devices []DeviceView `json:"devices"`
}

// RevokeDeviceOutput reports the outcome of a remote device revocation request.
type RevokeDeviceOutput struct {
	Revoked  bool   `json:"revoked"`
	DeviceID string `json:"deviceId"`
}

// storedTokens is persisted exclusively in the OS keyring (never written to plaintext JSON files).
type storedTokens struct {
	AccessToken  string `json:"accessToken"`
	RefreshToken string `json:"refreshToken"`
	ExpiresAt    int64  `json:"expiresAt"` // Unix ms
	DeviceID     string `json:"deviceId"`
}
