// Package daemonctl exposes a local-only 0600 control endpoint for nomi-daemon
// so CLI subcommands (link create/import/revoke, pair --stdin, relay set --stdin)
// can hot-reload the running daemon without restarting it.
//
// On Unix it listens on <userData>/daemon.sock (chmod 0600).
// On Windows it listens on 127.0.0.1:0 with a random bearer token saved in 0600 daemon.ctl.json.
package daemonctl

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

const (
	socketFileName       = "daemon.sock"
	ctlJSONName          = "daemon.ctl.json"
	tokenHeader          = "X-Nomi-Daemon-Token"
	maxUnixSocketPathLen = 100 // keep margin under macOS 104-byte & Linux 108-byte sun_path limit
)

type ctlEndpoint struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
}

// Request is the JSON envelope accepted by the local daemonctl server.
type Request struct {
	Op          string                  `json:"op"`
	Name        string                  `json:"name,omitempty"`
	Link        string                  `json:"link,omitempty"`
	DeviceID    string                  `json:"deviceId,omitempty"`
	Scopes      []string                `json:"scopes,omitempty"`
	RelayURL    string                  `json:"relayUrl,omitempty"`
	RelayAccess *string                 `json:"relayAccess,omitempty"`
	RelayOn     *bool                   `json:"relayOn,omitempty"`
	Pair        *mobilecp.SSHPairRequest `json:"pair,omitempty"`
}

// Response is the JSON envelope returned by daemonctl.
type Response struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// Server serves local daemon management commands against a running mobilecp.Service.
type Server struct {
	userData string
	svc      *mobilecp.Service
	token    string
	ln       net.Listener
	srv      *http.Server
	mu       sync.Mutex
	closed   bool
	isUnix   bool
}

// Start creates and starts the local 0600 control server.
func Start(userData string, svc *mobilecp.Service) (*Server, error) {
	if svc == nil {
		return nil, errors.New("daemonctl: service is nil")
	}
	if err := os.MkdirAll(userData, 0o700); err != nil {
		return nil, err
	}
	s := &Server{
		userData: userData,
		svc:      svc,
		token:    randomToken(),
	}
	sockPath := filepath.Join(userData, socketFileName)
	ctlPath := filepath.Join(userData, ctlJSONName)
	_ = os.Remove(sockPath)
	_ = os.Remove(ctlPath)

	var err error
	if runtime.GOOS != "windows" && len(sockPath) <= maxUnixSocketPathLen {
		if ln, uerr := net.Listen("unix", sockPath); uerr == nil {
			if chmodErr := os.Chmod(sockPath, 0o600); chmodErr != nil {
				_ = ln.Close()
				_ = os.Remove(sockPath)
				return nil, chmodErr
			}
			s.ln = ln
			s.isUnix = true
		}
	}
	if s.ln == nil {
		s.ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		meta, _ := json.Marshal(ctlEndpoint{Addr: s.ln.Addr().String(), Token: s.token})
		if err := utils.WritePrivateFileAtomic(ctlPath, append(meta, '\n')); err != nil {
			_ = s.ln.Close()
			return nil, err
		}
	}
	s.srv = &http.Server{
		Handler:           http.HandlerFunc(s.handleHTTP),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = s.srv.Serve(s.ln) }()
	return s, nil
}

// Close shuts down the control endpoint and removes its socket / endpoint file.
func (s *Server) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	srv, ln := s.srv, s.ln
	s.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	if ln != nil {
		_ = ln.Close()
	}
	if s.isUnix {
		_ = os.Remove(filepath.Join(s.userData, socketFileName))
	} else {
		_ = os.Remove(filepath.Join(s.userData, ctlJSONName))
	}
}

func (s *Server) handleHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, Response{Error: "method not allowed"})
		return
	}
	if !s.isUnix {
		got := r.Header.Get(tokenHeader)
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeJSON(w, http.StatusUnauthorized, Response{Error: "unauthorized"})
			return
		}
	}
	var req Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, Response{Error: "invalid request json"})
		return
	}
	out, err := s.dispatch(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, Response{Error: err.Error()})
		return
	}
	raw, err := json.Marshal(out)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, Response{Error: "marshal failed"})
		return
	}
	writeJSON(w, http.StatusOK, Response{OK: true, Data: raw})
}

func (s *Server) dispatch(req Request) (any, error) {
	switch req.Op {
	case "status":
		return s.svc.State(), nil
	case "devices.list":
		return s.svc.State().Devices, nil
	case "devices.revoke", "link.revoke":
		if req.DeviceID == "" {
			return nil, errors.New("deviceId is required")
		}
		if err := s.svc.RevokeDevice(req.DeviceID); err != nil {
			return nil, err
		}
		return map[string]any{"revoked": true}, nil
	case "link.create":
		acc := ""
		if req.RelayAccess != nil {
			acc = *req.RelayAccess
		}
		return s.svc.CreateStaticLink(req.Name, req.Scopes, req.RelayURL, acc)
	case "link.import":
		return s.svc.ImportStaticLink(req.Link)
	case "pair.bootstrap":
		if req.Pair == nil {
			return nil, errors.New("pair request is required")
		}
		return s.svc.IssueSSHBootstrapPair(*req.Pair)
	case "relay.set":
		enabled := true
		if req.RelayOn != nil {
			enabled = *req.RelayOn
		}
		if err := s.svc.SetRelay(enabled, req.RelayURL, req.RelayAccess); err != nil {
			return nil, err
		}
		return s.svc.State(), nil
	default:
		return nil, errors.New("unknown op: " + req.Op)
	}
}

func writeJSON(w http.ResponseWriter, status int, v Response) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func randomToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
