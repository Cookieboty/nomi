package sshremote

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

var defaultMgr atomic.Pointer[Manager]

// SetDefault registers the process-wide SSH manager (used by tool wiring).
func SetDefault(m *Manager) { defaultMgr.Store(m) }

// Default returns the process-wide SSH manager (may be nil in unit tests).
func Default() *Manager { return defaultMgr.Load() }

const (
	connectTimeout   = 15 * time.Second
	keepaliveTimeout = 3 * time.Second
)

// AuthKind enumerates SSH authentication strategies.
const (
	AuthConfig   = "config"
	AuthAgent    = "agent"
	AuthKey      = "key"
	AuthPassword = "password"
)

// Config defines a non-secret SSH endpoint configuration.
type Config struct {
	Host        string `json:"host"`
	Port        int    `json:"port,omitempty"`
	User        string `json:"user,omitempty"`
	AuthKind    string `json:"authKind,omitempty"` // "config" | "agent" | "key" | "password"
	KeyPath     string `json:"keyPath,omitempty"`
	ConfigAlias string `json:"configAlias,omitempty"`
}

// EffectiveConfig resolves defaults from ~/.ssh/config when applicable.
func (m *Manager) EffectiveConfig(cfg Config) (host, user string, port int, keyPaths []string) {
	home := m.homeDir()
	alias := strings.TrimSpace(cfg.ConfigAlias)
	if alias == "" {
		alias = strings.TrimSpace(cfg.Host)
	}
	resolved := ResolveHostConfig(home, alias)

	host = strings.TrimSpace(cfg.Host)
	if host == "" {
		host = resolved.HostName
	} else if resolved.HostName != "" && strings.EqualFold(host, alias) {
		host = resolved.HostName
	}
	// Strip user@ / :port if caller passed combined form in Host.
	if u, h, p := ParseHostSpec(host); h != "" {
		host = h
		if user == "" && cfg.User == "" && u != "" {
			user = u
		}
		if port == 0 && cfg.Port == 0 && p > 0 {
			port = p
		}
	}
	if user == "" {
		user = strings.TrimSpace(cfg.User)
	}
	if user == "" {
		user = resolved.User
	}
	if user == "" {
		user = currentOSUsername()
	}
	if port == 0 {
		port = cfg.Port
	}
	if port <= 0 {
		port = resolved.Port
	}
	if port <= 0 {
		port = DefaultPort
	}
	if kp := strings.TrimSpace(cfg.KeyPath); kp != "" {
		keyPaths = append(keyPaths, expandLocalTilde(home, kp))
	}
	for _, f := range resolved.IdentityFiles {
		if !containsStr(keyPaths, f) {
			keyPaths = append(keyPaths, f)
		}
	}
	return normalizeHost(host), user, port, keyPaths
}

func currentOSUsername() string {
	for _, k := range []string{"USER", "USERNAME", "LOGNAME"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return "root"
}

// ProjectResolver looks up an SSH project's non-secret config by project ID.
type ProjectResolver func(projectID string) (Config, string, bool) // cfg, primaryURI, ok

type reverseTunnel struct {
	listener   net.Listener
	remoteAddr string
	closed     chan struct{}
}

type pooledConn struct {
	client    *ssh.Client
	agentConn net.Conn
	key       string
	mu        sync.Mutex
	forwards  map[string]*reverseTunnel // localAddr -> tunnel
}

func (p *pooledConn) close() {
	p.mu.Lock()
	fwds := make([]*reverseTunnel, 0, len(p.forwards))
	for _, f := range p.forwards {
		fwds = append(fwds, f)
	}
	p.forwards = nil
	p.mu.Unlock()

	for _, f := range fwds {
		_ = f.listener.Close()
		<-f.closed
	}
	if p.client != nil {
		_ = p.client.Close()
	}
	if p.agentConn != nil {
		_ = p.agentConn.Close()
	}
}

// Manager holds pooled SSH clients, known_hosts verification, and project resolution hooks.
type Manager struct {
	userData string
	home     string
	known    *knownHostsStore
	resolve  ProjectResolver

	mu   sync.Mutex
	pool map[string]*pooledConn
	// byProj maps projectID -> pool key for fast invalidation on project update/remove.
	byProj map[string]string
	// byAuth maps canonical authority ("user@host:port") -> projectID for URI lookups.
	byAuth map[string]string
	// listProjects returns all SSH project IDs and their primary URI (optional).
	listProjects func() []struct{ ID, Primary string }
	// hostKeyOverride is only set in unit tests using an in-process SSH server.
	hostKeyOverride ssh.HostKeyCallback
}

// NewManager creates an SSH connection manager rooted at userData.
func NewManager(userData string) *Manager {
	home, _ := os.UserHomeDir()
	return &Manager{
		userData: userData,
		home:     home,
		known:    newKnownHostsStore(home, userData),
		pool:     map[string]*pooledConn{},
		byProj:   map[string]string{},
		byAuth:   map[string]string{},
	}
}

// SetHomeDir overrides the local home directory used for ~/.ssh/config and default keys (for tests).
func (m *Manager) SetHomeDir(home string) {
	m.mu.Lock()
	m.home = home
	m.known = newKnownHostsStore(home, m.userData)
	m.mu.Unlock()
}

// SetProjectResolver injects project configuration lookup.
func (m *Manager) SetProjectResolver(fn ProjectResolver) {
	m.mu.Lock()
	m.resolve = fn
	m.mu.Unlock()
}

// SetProjectLister injects a callback returning known SSH projects (for URI -> project lookup).
func (m *Manager) SetProjectLister(fn func() []struct{ ID, Primary string }) {
	m.mu.Lock()
	m.listProjects = fn
	m.mu.Unlock()
}

func (m *Manager) homeDir() string {
	m.mu.Lock()
	h := m.home
	m.mu.Unlock()
	if h == "" {
		h, _ = os.UserHomeDir()
	}
	return h
}

// ListConfigHosts returns concrete host aliases from local ~/.ssh/config.
func (m *Manager) ListConfigHosts() []ConfigHost {
	return ListConfigHosts(m.homeDir())
}

// ProjectIDForURI resolves the SSH project ID owning uri (by exact project root containment).
func (m *Manager) ProjectIDForURI(uri string) (string, ParsedURI, bool) {
	parsed, err := ParseURI(uri)
	if err != nil {
		return "", ParsedURI{}, false
	}
	m.mu.Lock()
	lister := m.listProjects
	m.mu.Unlock()
	if lister != nil {
		bestID := ""
		bestLen := -1
		for _, item := range lister() {
			if !IsURI(item.Primary) {
				continue
			}
			if InsideURI(parsed.Raw, item.Primary) && len(item.Primary) > bestLen {
				bestID, bestLen = item.ID, len(item.Primary)
			}
		}
		if bestID != "" {
			return bestID, parsed, true
		}
	}
	m.mu.Lock()
	id := m.byAuth[parsed.Authority]
	m.mu.Unlock()
	if id != "" {
		return id, parsed, true
	}
	return "", parsed, false
}

// RegisterProjectAuthority records an SSH project's authority mapping for fast URI lookups.
func (m *Manager) RegisterProjectAuthority(projectID, primaryURI string) {
	if projectID == "" || !IsURI(primaryURI) {
		return
	}
	if p, err := ParseURI(primaryURI); err == nil {
		m.mu.Lock()
		m.byAuth[p.Authority] = projectID
		m.mu.Unlock()
	}
}

// InvalidateProject closes and removes any pooled SSH client associated with projectID.
func (m *Manager) InvalidateProject(projectID string) {
	m.mu.Lock()
	key := m.byProj[projectID]
	delete(m.byProj, projectID)
	for auth, pid := range m.byAuth {
		if pid == projectID {
			delete(m.byAuth, auth)
		}
	}
	var pc *pooledConn
	if key != "" {
		pc = m.pool[key]
		delete(m.pool, key)
	}
	m.mu.Unlock()
	if pc != nil {
		pc.close()
	}
}

// CloseAll tears down all pooled SSH clients and reverse tunnels.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	all := make([]*pooledConn, 0, len(m.pool))
	for _, pc := range m.pool {
		all = append(all, pc)
	}
	m.pool = map[string]*pooledConn{}
	m.byProj = map[string]string{}
	m.mu.Unlock()
	for _, pc := range all {
		pc.close()
	}
}

func (m *Manager) dial(ctx context.Context, cfg Config, creds Credentials) (*pooledConn, error) {
	host, user, port, keyPaths := m.EffectiveConfig(cfg)
	if host == "" {
		return nil, errors.New("ssh host is required")
	}
	authMethods, agentConn, err := m.buildAuthMethods(cfg.AuthKind, keyPaths, creds)
	if err != nil {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, err
	}
	if len(authMethods) == 0 {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, errors.New("no SSH authentication method available")
	}

	m.mu.Lock()
	hk := m.hostKeyOverride
	known := m.known
	m.mu.Unlock()
	if hk == nil {
		hk = known.hostKeyCallback()
	}

	clientCfg := &ssh.ClientConfig{
		User:            user,
		Auth:            authMethods,
		HostKeyCallback: hk,
		Timeout:         connectTimeout,
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	dialer := &net.Dialer{Timeout: connectTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, fmt.Errorf("SSH dial %s failed: %w", addr, err)
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, clientCfg)
	if err != nil {
		_ = conn.Close()
		if agentConn != nil {
			_ = agentConn.Close()
		}
		return nil, fmt.Errorf("SSH handshake %s failed: %w", addr, err)
	}
	client := ssh.NewClient(c, chans, reqs)
	return &pooledConn{
		client:    client,
		agentConn: agentConn,
		key:       fmt.Sprintf("%s@%s:%d|%s|%s", user, host, port, cfg.AuthKind, cfg.KeyPath),
		forwards:  map[string]*reverseTunnel{},
	}, nil
}

func (m *Manager) buildAuthMethods(authKind string, keyPaths []string, creds Credentials) ([]ssh.AuthMethod, net.Conn, error) {
	kind := strings.ToLower(strings.TrimSpace(authKind))
	if kind == "" {
		kind = AuthConfig
	}
	var methods []ssh.AuthMethod
	var agentConn net.Conn

	addPassword := func(pw string) {
		if pw == "" {
			return
		}
		methods = append(methods, ssh.Password(pw))
		methods = append(methods, ssh.KeyboardInteractive(func(_ string, _ string, questions []string, _ []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range questions {
				answers[i] = pw
			}
			return answers, nil
		}))
	}

	addAgent := func() {
		if agentConn != nil {
			return
		}
		conn, err := dialSSHAgent()
		if err != nil {
			return
		}
		agentConn = conn
		ac := agent.NewClient(conn)
		methods = append(methods, ssh.PublicKeysCallback(ac.Signers))
	}

	addKeyFiles := func(paths []string, passphrase string) error {
		var signers []ssh.Signer
		var lastErr error
		for _, p := range paths {
			if p == "" {
				continue
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				lastErr = err
				continue
			}
			var signer ssh.Signer
			if passphrase != "" {
				signer, err = ssh.ParsePrivateKeyWithPassphrase(raw, []byte(passphrase))
			} else {
				signer, err = ssh.ParsePrivateKey(raw)
			}
			if err != nil {
				lastErr = err
				continue
			}
			signers = append(signers, signer)
		}
		if len(signers) > 0 {
			methods = append(methods, ssh.PublicKeys(signers...))
			return nil
		}
		return lastErr
	}

	switch kind {
	case AuthPassword:
		if creds.Password == "" {
			return nil, nil, errors.New("SSH password is required")
		}
		addPassword(creds.Password)
	case AuthKey:
		if len(keyPaths) == 0 {
			return nil, nil, errors.New("SSH private key path is required")
		}
		if err := addKeyFiles(keyPaths, creds.Passphrase); err != nil {
			return nil, nil, fmt.Errorf("failed to load SSH private key: %w", err)
		}
		addAgent()
	case AuthAgent:
		addAgent()
		defaultKeys := defaultIdentityPaths(m.homeDir())
		_ = addKeyFiles(append(keyPaths, defaultKeys...), creds.Passphrase)
	default: // AuthConfig
		addAgent()
		defaultKeys := defaultIdentityPaths(m.homeDir())
		_ = addKeyFiles(append(keyPaths, defaultKeys...), creds.Passphrase)
		addPassword(creds.Password)
	}
	return methods, agentConn, nil
}

func defaultIdentityPaths(home string) []string {
	if home == "" {
		return nil
	}
	names := []string{"id_ed25519", "id_rsa", "id_ecdsa"}
	out := make([]string, 0, len(names))
	for _, n := range names {
		p := filepath.Join(home, ".ssh", n)
		if _, err := os.Stat(p); err == nil {
			out = append(out, p)
		}
	}
	return out
}

func isAlive(c *ssh.Client) bool {
	if c == nil {
		return false
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
		done <- err
	}()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(keepaliveTimeout):
		return false
	}
}

func (m *Manager) getProjectConfig(projectID string) (Config, string, error) {
	m.mu.Lock()
	resolver := m.resolve
	m.mu.Unlock()
	if resolver == nil {
		return Config{}, "", errors.New("ssh project resolver not configured")
	}
	cfg, primary, ok := resolver(projectID)
	if !ok {
		return Config{}, "", fmt.Errorf("ssh project %q not found", projectID)
	}
	return cfg, primary, nil
}

// acquireProject returns a live pooled SSH connection for projectID.
func (m *Manager) acquireProject(ctx context.Context, projectID string) (*pooledConn, error) {
	cfg, primary, err := m.getProjectConfig(projectID)
	if err != nil {
		return nil, err
	}
	m.RegisterProjectAuthority(projectID, primary)

	host, user, port, _ := m.EffectiveConfig(cfg)
	poolKey := fmt.Sprintf("proj:%s|%s@%s:%d|%s|%s", projectID, user, host, port, cfg.AuthKind, cfg.KeyPath)

	m.mu.Lock()
	existing := m.pool[poolKey]
	m.mu.Unlock()

	if existing != nil {
		if isAlive(existing.client) {
			return existing, nil
		}
		m.mu.Lock()
		if m.pool[poolKey] == existing {
			delete(m.pool, poolKey)
		}
		m.mu.Unlock()
		existing.close()
	}

	creds, _ := LoadCredentials(projectID)
	pc, err := m.dial(ctx, cfg, creds)
	if err != nil {
		return nil, err
	}
	pc.key = poolKey

	m.mu.Lock()
	if old := m.pool[poolKey]; old != nil {
		m.mu.Unlock()
		pc.close()
		return old, nil
	}
	if prevKey := m.byProj[projectID]; prevKey != "" && prevKey != poolKey {
		if old := m.pool[prevKey]; old != nil {
			delete(m.pool, prevKey)
			go old.close()
		}
	}
	m.pool[poolKey] = pc
	m.byProj[projectID] = poolKey
	m.mu.Unlock()
	return pc, nil
}

// EnsureReverseForward listens on 127.0.0.1:0 on the remote host and proxies
// accepted connections to localAddr on the local machine (e.g. Nomi's local gateway).
func (p *pooledConn) EnsureReverseForward(localAddr string) (string, error) {
	p.mu.Lock()
	if existing := p.forwards[localAddr]; existing != nil {
		addr := existing.remoteAddr
		p.mu.Unlock()
		return addr, nil
	}
	ln, err := p.client.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		p.mu.Unlock()
		return "", fmt.Errorf("SSH reverse forward listen failed: %w", err)
	}
	rt := &reverseTunnel{
		listener:   ln,
		remoteAddr: ln.Addr().String(),
		closed:     make(chan struct{}),
	}
	if p.forwards == nil {
		p.forwards = map[string]*reverseTunnel{}
	}
	p.forwards[localAddr] = rt
	p.mu.Unlock()

	go func() {
		defer close(rt.closed)
		for {
			remoteConn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(rc net.Conn) {
				defer rc.Close()
				lc, err := net.DialTimeout("tcp", localAddr, 5*time.Second)
				if err != nil {
					return
				}
				defer lc.Close()
				var wg sync.WaitGroup
				wg.Add(2)
				go func() {
					defer wg.Done()
					_, _ = io.Copy(lc, rc)
				}()
				go func() {
					defer wg.Done()
					_, _ = io.Copy(rc, lc)
				}()
				wg.Wait()
			}(remoteConn)
		}
	}()
	return rt.remoteAddr, nil
}
