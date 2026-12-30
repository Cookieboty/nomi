// Package remotepeers implements the desktop-side outbound remote host client
// and HostMux proxy backend (docs/design/remote-desktop-relay.md).
//
// Each paired peer is persisted as non-secret metadata in userData/remote-peers/peers.json
// while device tokens, relay keys, and relay access secrets stay in security.Keyring*For.
package remotepeers

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
)

// Status values exposed to remotePeers.state.
const (
	StatusDisconnected = "disconnected"
	StatusConnecting   = "connecting"
	StatusOnline       = "online"
	StatusConflict     = "conflict"
)

// Path values exposed to remotePeers.state.
const (
	PathNone      = ""
	PathLAN       = "lan"
	PathTunnel    = "tunnel"
	PathRelay     = "relay"
	PathSSHTunnel = "ssh-tunnel"
)

// PeerRecord is stored in peers.json (0600, no secrets).
type PeerRecord struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Hostname       string   `json:"hostname,omitempty"`
	RelayMailbox   string   `json:"relayMailbox,omitempty"`
	RelayURL       string   `json:"relayUrl,omitempty"`
	HasRelayAccess bool     `json:"hasRelayAccess,omitempty"`
	LANAddresses   []string `json:"lanAddresses,omitempty"`
	LANPort        int      `json:"lanPort,omitempty"`
	AdvertisedHost string   `json:"advertisedHost,omitempty"`
	AdvertisedPort int      `json:"advertisedPort,omitempty"`
	TLSPin         string   `json:"tlsPin,omitempty"`
	Scopes         []string `json:"scopes,omitempty"`
	StaticLink     bool     `json:"staticLink,omitempty"`
	LastSeenAt     int64    `json:"lastSeenAt,omitempty"`
}

// ContractVersion mirrors meta.version returned by the remote host.
type ContractVersion struct {
	Major int `json:"major"`
	Minor int `json:"minor"`
}

// PeerView combines persisted metadata with live connection status.
type PeerView struct {
	PeerRecord
	Status          string           `json:"status"`
	Path            string           `json:"path"`
	LastError       string           `json:"lastError,omitempty"`
	RetryAfterMs    int64            `json:"retryAfterMs,omitempty"`
	ContractVersion *ContractVersion `json:"contractVersion,omitempty"`
}

// State is the full snapshot emitted by remotePeers.state and remotePeers.changed.
type State struct {
	ActiveHostID    string     `json:"activeHostId"`
	Epoch           int64      `json:"epoch"`
	LocalHostname   string     `json:"localHostname,omitempty"`
	RelayConfigured bool       `json:"relayConfigured"`
	RelayURL        string     `json:"relayUrl,omitempty"`
	Peers           []PeerView `json:"peers"`
}

// SetActiveHostResult is returned by remotePeers.setActiveHost.
type SetActiveHostResult struct {
	ActiveHostID string `json:"activeHostId"`
	Epoch        int64  `json:"epoch"`
	State        State  `json:"state"`
}

// CreateStaticLinkResult returns the pre-registered peer view and one-time URI.
type CreateStaticLinkResult struct {
	Peer PeerView `json:"peer"`
	Link string   `json:"link"`
}

// SSHHostItem mirrors sshremote.ConfigHost for UI selection.
type SSHHostItem struct {
	Alias        string `json:"alias"`
	HostName     string `json:"hostName"`
	User         string `json:"user,omitempty"`
	Port         int    `json:"port,omitempty"`
	IdentityFile string `json:"identityFile,omitempty"`
}

// SSHPairInput configures SSH stdin bootstrap pairing.
type SSHPairInput struct {
	Host        string   `json:"host"`
	User        string   `json:"user,omitempty"`
	Port        int      `json:"port,omitempty"`
	ConfigAlias string   `json:"configAlias,omitempty"`
	KeyPath     string   `json:"keyPath,omitempty"`
	Name        string   `json:"name,omitempty"`
	SyncRelay   bool     `json:"syncRelay,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
}

// PairProgress reports a stage update during remotePeers.pairViaSsh.
type PairProgress struct {
	Stage   string `json:"stage"`
	Message string `json:"message"`
}

// DirEntry represents one remote directory entry returned by workspace.dirs.
type DirEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
}

// ListDirsOutput matches remotePeers.listRemoteDirs output.
type ListDirsOutput struct {
	OK      bool       `json:"ok"`
	Path    string     `json:"path"`
	Parent  string     `json:"parent,omitempty"`
	Entries []DirEntry `json:"entries"`
	Error   string     `json:"error,omitempty"`
}

// LocalRelayProvider exposes the local desktop's relay settings and TLS pin
// so static links / SSH bootstrap can reuse them and reject self-pairing.
type LocalRelayProvider interface {
	RelayConfigSnapshot() (enabled bool, url string, accessSecret string)
	TLSPin() string
}

// Options constructs a remotepeers.Service.
type Options struct {
	UserData      string
	HomeDir       string
	LocalHostname string
	Router        *contract.Router
	LocalRelay    LocalRelayProvider
	Publish       func(event string, data any)
	// SSHRunner overrides system ssh execution (used by unit tests).
	SSHRunner func(ctx context.Context, args []string, stdin []byte) (stdout, stderr []byte, err error)
}
