// Package extagents manages declarative external agent drivers (ACP, stream-JSON CLI,
// one-shot exec, and HTTP OpenAI/SSE endpoints) contributed by users or plugins.
package extagents

import (
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// MaxDrivers caps stored user-defined external drivers.
	MaxDrivers = 100
	// DefaultTimeoutMs is used when a driver does not set a timeout.
	DefaultTimeoutMs = 30000
	// MaxTimeoutMs caps per-invocation timeouts.
	MaxTimeoutMs = 600000

	ProtocolACP        = "acp"
	ProtocolStreamJSON = "stream-json"
	ProtocolExec       = "exec"
	ProtocolHTTPOpenAI = "http-openai"
	ProtocolHTTPSSE    = "http-sse"
)

var validDriverID = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ExternalAgentDriver describes a user- or plugin-supplied external agent adapter.
type ExternalAgentDriver struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Description   string            `json:"description,omitempty"`
	Source        string            `json:"source"` // "user" | "plugin:<id>"
	Enabled       bool              `json:"enabled"`
	Protocol      string            `json:"protocol"` // acp | stream-json | exec | http-openai | http-sse
	Command       string            `json:"command,omitempty"`
	Args          []string          `json:"args,omitempty"`
	Endpoint      string            `json:"endpoint,omitempty"`
	Headers       map[string]string `json:"headers,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	AllowLoopback bool              `json:"allowLoopback"`
	TimeoutMs     int               `json:"timeoutMs"`
	UpdatedAt     int64             `json:"updatedAt"`
}

// ProbeResult summarizes availability checks for a configured driver.
type ProbeResult struct {
	ID         string `json:"id"`
	Available  bool   `json:"available"`
	Protocol   string `json:"protocol"`
	BinaryPath string `json:"binaryPath,omitempty"`
	Version    string `json:"version,omitempty"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
	LatencyMs  int64  `json:"latencyMs"`
	Error      string `json:"error,omitempty"`
}

// LaunchSpec represents an executable invocation derived safely without shell expansion.
type LaunchSpec struct {
	Command  string   `json:"command"`
	Args     []string `json:"args"`
	Env      []string `json:"env,omitempty"`
	UseStdin bool     `json:"useStdin,omitempty"`
}

// NormalizeID normalizes and validates a driver ID.
func NormalizeID(raw string) string {
	id := strings.ToLower(strings.TrimSpace(raw))
	if !validDriverID.MatchString(id) {
		return ""
	}
	return id
}

// IsHTTPProtocol reports whether the protocol targets an HTTP endpoint rather than a local CLI.
func IsHTTPProtocol(protocol string) bool {
	return protocol == ProtocolHTTPOpenAI || protocol == ProtocolHTTPSSE
}

// IsValidProtocol checks whether protocol is one of the supported adapter kinds.
func IsValidProtocol(protocol string) bool {
	switch protocol {
	case ProtocolACP, ProtocolStreamJSON, ProtocolExec, ProtocolHTTPOpenAI, ProtocolHTTPSSE:
		return true
	default:
		return false
	}
}

// Sanitize clamps fields and validates structural requirements.
func Sanitize(d *ExternalAgentDriver) bool {
	if d == nil {
		return false
	}
	id := NormalizeID(d.ID)
	if id == "" {
		return false
	}
	d.ID = id
	d.Name = strings.TrimSpace(d.Name)
	if d.Name == "" {
		d.Name = id
	}
	d.Description = strings.TrimSpace(d.Description)
	if d.Source == "" {
		d.Source = "user"
	}
	if !IsValidProtocol(d.Protocol) {
		return false
	}
	d.Command = strings.TrimSpace(d.Command)
	d.Endpoint = strings.TrimSpace(d.Endpoint)
	if IsHTTPProtocol(d.Protocol) {
		if d.Endpoint == "" || !IsValidEndpointURL(d.Endpoint) {
			return false
		}
	} else if d.Command == "" {
		return false
	}
	if d.TimeoutMs <= 0 {
		d.TimeoutMs = DefaultTimeoutMs
	}
	if d.TimeoutMs > MaxTimeoutMs {
		d.TimeoutMs = MaxTimeoutMs
	}
	if len(d.Args) > 0 {
		cleanArgs := make([]string, 0, len(d.Args))
		seenDoubleDash := false
		for _, arg := range d.Args {
			if strings.TrimSpace(arg) == "" {
				continue
			}
			if arg == "--" {
				seenDoubleDash = true
			}
			if !IsHTTPProtocol(d.Protocol) && strings.Contains(arg, "{{prompt}}") && !seenDoubleDash {
				return false
			}
			cleanArgs = append(cleanArgs, arg)
		}
		d.Args = cleanArgs
	}
	if d.UpdatedAt <= 0 {
		d.UpdatedAt = time.Now().UnixMilli()
	}
	return true
}

// IsValidEndpointURL validates HTTP(S) URL syntax.
func IsValidEndpointURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Hostname() != ""
}

// IsLoopbackHost reports whether host resolves syntactically to a local loopback or unspecified address.
func IsLoopbackHost(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "0.0.0.0" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}
