package sshremote

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"golang.org/x/crypto/ssh"
)

// RemotePTY wraps an SSH shell session with a PTY (satisfies sideterminal.PTY).
type RemotePTY struct {
	sess   *ssh.Session
	stdin  io.WriteCloser
	stdout io.Reader
	stderr io.Reader
	mu     sync.Mutex
	closed bool
	waitCh chan error
}

// OpenPTY opens an interactive SSH login shell in remoteCwd with xterm-256color PTY.
func (m *Manager) OpenPTY(ctx context.Context, projectID, remoteCwd string, cols, rows int) (*RemotePTY, string, error) {
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return nil, "", err
	}
	sess, err := pc.client.NewSession()
	if err != nil {
		return nil, "", err
	}
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sess.RequestPty("xterm-256color", rows, cols, modes); err != nil {
		_ = sess.Close()
		return nil, "", fmt.Errorf("SSH PTY request failed: %w", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		return nil, "", err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		return nil, "", err
	}
	var qTarget string
	if remoteCwd != "" {
		qTarget = ShellQuote(CleanRemotePath(remoteCwd))
	} else {
		qTarget = `"$HOME"`
	}
	cmd := fmt.Sprintf(`cd -- %s 2>/dev/null || cd "$HOME"; exec "${SHELL:-/bin/sh}" -l`, qTarget)
	if err := sess.Start(cmd); err != nil {
		_ = sess.Close()
		return nil, "", fmt.Errorf("SSH shell start failed: %w", err)
	}
	rp := &RemotePTY{
		sess:   sess,
		stdin:  stdin,
		stdout: stdout,
		waitCh: make(chan error, 1),
	}
	go func() {
		rp.waitCh <- sess.Wait()
	}()
	cfg, _, _ := m.getProjectConfig(projectID)
	host, user, port, _ := m.EffectiveConfig(cfg)
	label := fmt.Sprintf("ssh %s", buildAuthority(user, host, port))
	return rp, label, nil
}

func (p *RemotePTY) Read(b []byte) (int, error)  { return p.stdout.Read(b) }
func (p *RemotePTY) Write(b []byte) (int, error) { return p.stdin.Write(b) }

func (p *RemotePTY) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return errors.New("ssh pty closed")
	}
	return p.sess.WindowChange(rows, cols)
}

func (p *RemotePTY) Wait() (int, error) {
	err := <-p.waitCh
	if err == nil {
		return 0, nil
	}
	var ee *ssh.ExitError
	if errors.As(err, &ee) {
		return ee.ExitStatus(), nil
	}
	return -1, err
}

func (p *RemotePTY) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()
	_ = p.stdin.Close()
	return p.sess.Close()
}

// RemoteChild implements clisdk.ChildLike over an SSH exec session.
type RemoteChild struct {
	mu       sync.Mutex
	sess     *ssh.Session
	stdin    *remoteStdin
	exitCode *int
	killed   bool
	signal   string
	stdoutCb []func(string)
	stderrCb []func(string)
	closeCb  []func(*int, string)
	errCb    []func(error)
	closed   bool
}

type remoteStdin struct {
	mu     sync.Mutex
	w      io.WriteCloser
	closed bool
}

func (s *remoteStdin) Writable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.closed && s.w != nil
}

func (s *remoteStdin) Write(chunk string) bool {
	s.mu.Lock()
	if s.closed || s.w == nil {
		s.mu.Unlock()
		return false
	}
	w := s.w
	s.mu.Unlock()
	if _, err := io.WriteString(w, chunk); err != nil {
		return false
	}
	return true
}

func (s *remoteStdin) End() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	w := s.w
	s.mu.Unlock()
	if w != nil {
		_ = w.Close()
	}
}

func (c *RemoteChild) PID() int { return 0 }

func (c *RemoteChild) ExitCode() *int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.exitCode == nil {
		return nil
	}
	v := *c.exitCode
	return &v
}

func (c *RemoteChild) Killed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.killed
}

func (c *RemoteChild) SignalCode() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.signal
}

func (c *RemoteChild) Stdin() clisdk.StdinLike { return c.stdin }

func (c *RemoteChild) OnStdout(fn func(string)) {
	c.mu.Lock()
	c.stdoutCb = append(c.stdoutCb, fn)
	c.mu.Unlock()
}

func (c *RemoteChild) OnStderr(fn func(string)) {
	c.mu.Lock()
	c.stderrCb = append(c.stderrCb, fn)
	c.mu.Unlock()
}

func (c *RemoteChild) OnClose(fn func(*int, string)) {
	c.mu.Lock()
	if c.closed {
		ec, sig := c.exitCode, c.signal
		c.mu.Unlock()
		go fn(ec, sig)
		return
	}
	c.closeCb = append(c.closeCb, fn)
	c.mu.Unlock()
}

func (c *RemoteChild) OnError(fn func(error)) {
	c.mu.Lock()
	c.errCb = append(c.errCb, fn)
	c.mu.Unlock()
}

func (c *RemoteChild) Kill(sig string) bool {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	c.killed = true
	if sig != "" {
		c.signal = sig
	}
	sess := c.sess
	c.mu.Unlock()
	if sess != nil {
		s := ssh.SIGKILL
		if strings.EqualFold(sig, "SIGINT") || strings.EqualFold(sig, "INT") {
			s = ssh.SIGINT
		} else if strings.EqualFold(sig, "SIGTERM") || strings.EqualFold(sig, "TERM") {
			s = ssh.SIGTERM
		}
		_ = sess.Signal(s)
		_ = sess.Close()
	}
	return true
}

func (c *RemoteChild) emitStdout(chunk string) {
	c.mu.Lock()
	cbs := append([]func(string){}, c.stdoutCb...)
	c.mu.Unlock()
	for _, fn := range cbs {
		fn(chunk)
	}
}

func (c *RemoteChild) emitStderr(chunk string) {
	c.mu.Lock()
	cbs := append([]func(string){}, c.stderrCb...)
	c.mu.Unlock()
	for _, fn := range cbs {
		fn(chunk)
	}
}

func (c *RemoteChild) emitError(err error) {
	c.mu.Lock()
	cbs := append([]func(error){}, c.errCb...)
	c.mu.Unlock()
	for _, fn := range cbs {
		fn(err)
	}
}

func (c *RemoteChild) finish(code *int, sig string) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.exitCode = code
	if sig != "" {
		c.signal = sig
	}
	cbs := append([]func(*int, string){}, c.closeCb...)
	c.closeCb = nil
	outSig := c.signal
	c.mu.Unlock()
	for _, fn := range cbs {
		fn(code, outSig)
	}
}

var reLoopbackURL = regexp.MustCompile(`http://(?:127\.0\.0\.1|localhost|\[::1\]):(\d+)`)

// SpawnChildOptions configures remote CLI process spawning.
type SpawnChildOptions struct {
	ProjectID        string
	RemoteCwd        string
	Command          string
	Args             []string
	Env              map[string]string
	TabID            string
	LocalGatewayDirs []string // optional local directories (e.g. GatewayAgentDir) to sync
}

// SpawnChild launches command with args on the remote SSH host inside a login shell.
// Any http://127.0.0.1:<port> URLs in env are forwarded over an SSH reverse loopback tunnel
// and rewritten to the remote tunneled port.
func (m *Manager) SpawnChild(ctx context.Context, opts SpawnChildOptions) (clisdk.ChildLike, error) {
	child := &RemoteChild{stdin: &remoteStdin{}}
	pc, err := m.acquireProject(ctx, opts.ProjectID)
	if err != nil {
		return nil, err
	}

	// Build reverse tunnels for any loopback gateway URLs present in env.
	rewrites := map[string]string{} // localHostPort -> remoteHostPort
	envCopy := make(map[string]string, len(opts.Env))
	for k, v := range opts.Env {
		if !isSafeEnvKey(k) {
			continue
		}
		// Never leak Windows paths or local-only CLI private config dirs into remote env unless synced.
		if strings.HasSuffix(k, "_CONFIG_DIR") || k == "PATH" || k == "HOME" || k == "USERPROFILE" || k == "TEMP" || k == "TMP" || k == "APPDATA" || k == "LOCALAPPDATA" || k == "COMSPEC" || k == "ComSpec" {
			continue
		}
		rewritten := reLoopbackURL.ReplaceAllStringFunc(v, func(match string) string {
			u, uerr := url.Parse(match)
			if uerr != nil {
				return match
			}
			localAddr := "127.0.0.1:" + u.Port()
			if remoteAddr, ok := rewrites[localAddr]; ok {
				return "http://" + remoteAddr
			}
			remoteAddr, ferr := pc.EnsureReverseForward(localAddr)
			if ferr != nil {
				return match
			}
			rewrites[localAddr] = remoteAddr
			return "http://" + remoteAddr
		})
		envCopy[k] = rewritten
	}

	// Sync optional local GatewayAgentDir config files with rewritten loopback URLs.
	if len(opts.LocalGatewayDirs) > 0 && opts.TabID != "" {
		safeTab := sanitizeToken(opts.TabID)
		remoteDir := "~/.cache/nomi-remote/gw-" + safeTab
		for _, localDir := range opts.LocalGatewayDirs {
			m.syncLocalGatewayDir(ctx, pc.client, localDir, remoteDir, rewrites)
		}
	}

	sess, err := pc.client.NewSession()
	if err != nil {
		return nil, err
	}
	stdinPipe, err := sess.StdinPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	stdoutPipe, err := sess.StdoutPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	stderrPipe, err := sess.StderrPipe()
	if err != nil {
		_ = sess.Close()
		return nil, err
	}
	child.sess = sess
	child.stdin.w = stdinPipe

	var script strings.Builder
	script.WriteString("cd -- " + ShellQuote(CleanRemotePath(opts.RemoteCwd)) + " || exit 1\n")
	for k, v := range envCopy {
		script.WriteString("export " + k + "=" + ShellQuote(v) + "\n")
	}
	script.WriteString("exec " + ShellQuote(opts.Command))
	for _, a := range opts.Args {
		script.WriteString(" " + ShellQuote(a))
	}

	if err := sess.Start(`exec "${SHELL:-/bin/sh}" -lc ` + ShellQuote(script.String())); err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("remote CLI start failed: %w", err)
	}

	var ioWG sync.WaitGroup
	ioWG.Add(2)
	go func() {
		defer ioWG.Done()
		streamLines(stdoutPipe, child.emitStdout)
	}()
	go func() {
		defer ioWG.Done()
		streamLines(stderrPipe, child.emitStderr)
	}()

	go func() {
		waitErr := sess.Wait()
		ioWG.Wait()
		if waitErr == nil {
			zero := 0
			child.finish(&zero, "")
			return
		}
		var ee *ssh.ExitError
		if errors.As(waitErr, &ee) {
			code := ee.ExitStatus()
			child.finish(&code, ee.Signal())
			return
		}
		child.emitError(waitErr)
		neg := -1
		child.finish(&neg, "")
	}()
	return child, nil
}

func streamLines(r io.Reader, emit func(string)) {
	br := bufio.NewReaderSize(r, 64*1024)
	for {
		chunk, err := br.ReadString('\n')
		if len(chunk) > 0 {
			emit(chunk)
		}
		if err != nil {
			return
		}
	}
}

func isSafeEnvKey(k string) bool {
	if k == "" {
		return false
	}
	for i := 0; i < len(k); i++ {
		c := k[i]
		if i == 0 && !(c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')) {
			return false
		}
		if !(c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func sanitizeToken(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	return b.String()
}

func (m *Manager) syncLocalGatewayDir(ctx context.Context, client *ssh.Client, localDir, remoteDir string, rewrites map[string]string) {
	entries, err := os.ReadDir(localDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		full := filepath.Join(localDir, e.Name())
		data, err := os.ReadFile(full)
		if err != nil || len(data) > 512*1024 {
			continue
		}
		text := string(data)
		for localAddr, remoteAddr := range rewrites {
			text = strings.ReplaceAll(text, "http://"+localAddr, "http://"+remoteAddr)
			text = strings.ReplaceAll(text, "http://localhost:"+strings.Split(localAddr, ":")[1], "http://"+remoteAddr)
		}
		target := path.Join(remoteDir, e.Name())
		script := fmt.Sprintf("set -e; d=%s; mkdir -p \"$d\" && chmod 700 \"$d\" && cat > \"$d/\"%s", remoteDir, ShellQuote(path.Base(target)))
		_, _, _, _ = runSimple(ctx, client, script, strings.NewReader(text), 1024)
	}
}
