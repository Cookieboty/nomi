package connectors

import "errors"

const (
	ProviderWebhook = "webhook"
	ProviderGitHub  = "github"
	ProviderEmail   = "email"
)

var (
	ErrNotFound          = errors.New("connector not found")
	ErrUnauthorized      = errors.New("connector authentication failed")
	ErrReplayDetected    = errors.New("webhook delivery replay detected")
	ErrRateLimited       = errors.New("connector rate limit exceeded")
	ErrPayloadTooLarge   = errors.New("webhook payload exceeds limit")
	ErrInsecureTransport = errors.New("plaintext transport is not allowed")
	ErrRecipientDenied   = errors.New("email recipient domain not in allowlist")
	ErrBadConfig         = errors.New("invalid connector configuration")
	ErrSecretDecrypt     = errors.New("failed to decrypt connector credential")
)

// ConnectorConfig represents a redacted persisted connector configuration returned to callers/UI.
type ConnectorConfig struct {
	ID        string         `json:"id"`
	Provider  string         `json:"provider"` // webhook | github | email
	Name      string         `json:"name"`
	Enabled   bool           `json:"enabled"`
	Settings  map[string]any `json:"settings"`
	HasSecret bool           `json:"hasSecret"`
	Status    string         `json:"status"` // ok | error | unconfigured
	LastError string         `json:"lastError,omitempty"`
	CreatedAt int64          `json:"createdAt"`
	UpdatedAt int64          `json:"updatedAt"`
}

type ConnectorCreateInput struct {
	ID       string         `json:"id,omitempty"`
	Provider string         `json:"provider"`
	Name     string         `json:"name"`
	Enabled  bool           `json:"enabled"`
	Settings      map[string]any `json:"settings"`
	Secret        string         `json:"secret,omitempty"`
	WebhookSecret string         `json:"webhookSecret,omitempty"`
}

type ConnectorUpdateInput struct {
	ID          string         `json:"id"`
	Name        *string        `json:"name,omitempty"`
	Enabled     *bool          `json:"enabled,omitempty"`
	Settings    map[string]any `json:"settings,omitempty"`
	Secret      *string        `json:"secret,omitempty"`
	WebhookSecret *string        `json:"webhookSecret,omitempty"`
	ClearSecret   bool           `json:"clearSecret,omitempty"`
}

type TestResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

type WebhookRouteView struct {
	ConnectorID   string `json:"connectorId"`
	Name          string `json:"name"`
	RouteID       string `json:"routeId"`
	LocalURL      string `json:"localUrl"`
	PublicURL     string `json:"publicUrl"`
	AuthMode      string `json:"authMode"` // hmac_sha256 | bearer
	TunnelBaseURL string `json:"tunnelBaseUrl,omitempty"`
}

type WebhookRouteStatus struct {
	Listening     bool               `json:"listening"`
	ListenAddr    string             `json:"listenAddr"`
	Port          int                `json:"port"`
	TunnelBaseURL string             `json:"tunnelBaseUrl,omitempty"`
	Routes        []WebhookRouteView `json:"routes"`
}
