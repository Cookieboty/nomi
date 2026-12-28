package sshremote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/outcap"
	"golang.org/x/crypto/ssh"
)

const (
	defaultShellOutputCap = 30_000
	maxRemoteReadBytes    = 4 * 1024 * 1024
)

// ShellQuote safely single-quotes a string for POSIX /bin/sh.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// TestResult reports remote host info from TestConnection.
type TestResult struct {
	OK       bool   `json:"ok"`
	Platform string `json:"platform,omitempty"`
	HomeDir  string `json:"homeDir,omitempty"`
	Error    string `json:"error,omitempty"`
}

// DirEntry describes one entry in a remote directory listing.
type DirEntry struct {
	Name    string  `json:"name"`
	Path    string  `json:"path"`
	IsDir   bool    `json:"isDir"`
	Size    int64   `json:"size,omitempty"`
	MtimeMs float64 `json:"mtimeMs,omitempty"`
	Symlink bool    `json:"symlink,omitempty"`
}

// ListDirResult is returned by ListDir for the UI remote folder picker.
type ListDirResult struct {
	OK      bool       `json:"ok"`
	Path    string     `json:"path"`
	Parent  string     `json:"parent,omitempty"`
	Entries []DirEntry `json:"entries"`
	Error   string     `json:"error,omitempty"`
}

// FileStat describes remote file metadata.
type FileStat struct {
	Exists  bool
	IsDir   bool
	Symlink bool
	Size    int64
	MtimeMs float64
	Mode    uint32
}

// ShellOutcome mirrors igtools.RunOutcome for remote command execution.
type ShellOutcome struct {
	ExitCode                     *int
	Signal, Stdout, Stderr       string
	TimedOut, Aborted, Truncated bool
	Ms                           int64
}

func runSimple(ctx context.Context, client *ssh.Client, cmd string, stdin io.Reader, maxOut int) (stdout, stderr []byte, exitCode int, err error) {
	sess, err := client.NewSession()
	if err != nil {
		return nil, nil, -1, err
	}
	defer sess.Close()
	if stdin != nil {
		sess.Stdin = stdin
	}
	var outBuf, errBuf limitedBytes
	if maxOut <= 0 {
		maxOut = maxRemoteReadBytes
	}
	outBuf.limit = maxOut
	errBuf.limit = 256 * 1024
	sess.Stdout = &outBuf
	sess.Stderr = &errBuf

	done := make(chan error, 1)
	go func() {
		done <- sess.Run(cmd)
	}()

	select {
	case runErr := <-done:
		if runErr == nil {
			return outBuf.buf.Bytes(), errBuf.buf.Bytes(), 0, nil
		}
		var ee *ssh.ExitError
		if errors.As(runErr, &ee) {
			return outBuf.buf.Bytes(), errBuf.buf.Bytes(), ee.ExitStatus(), nil
		}
		return outBuf.buf.Bytes(), errBuf.buf.Bytes(), -1, runErr
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		return outBuf.buf.Bytes(), errBuf.buf.Bytes(), -1, ctx.Err()
	}
}

type limitedBytes struct {
	buf      bytes.Buffer
	limit    int
	exceeded bool
}

func (l *limitedBytes) Write(p []byte) (int, error) {
	if l.limit > 0 && l.buf.Len()+len(p) > l.limit {
		l.exceeded = true
		rem := l.limit - l.buf.Len()
		if rem > 0 {
			l.buf.Write(p[:rem])
		}
		return len(p), nil
	}
	return l.buf.Write(p)
}

// TestConnection connects to cfg using creds (falling back to projectID's saved keyring creds
// when projectID is non-empty and password/passphrase are omitted) and returns platform + $HOME.
func (m *Manager) TestConnection(ctx context.Context, cfg Config, creds Credentials, projectID string) TestResult {
	if projectID != "" && creds.Password == "" && creds.Passphrase == "" {
		if saved, err := LoadCredentials(projectID); err == nil {
			creds = saved
		}
	}
	pc, err := m.dial(ctx, cfg, creds)
	if err != nil {
		return TestResult{OK: false, Error: err.Error()}
	}
	defer pc.close()
	out, stderr, code, err := runSimple(ctx, pc.client, `uname -s; printf '%s\n' "$HOME"`, nil, 8192)
	if err != nil || code != 0 {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" && err != nil {
			msg = err.Error()
		}
		if msg == "" {
			msg = fmt.Sprintf("probe exited with status %d", code)
		}
		return TestResult{OK: false, Error: msg}
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	plat := ""
	home := ""
	if len(lines) > 0 {
		plat = strings.TrimSpace(lines[0])
	}
	if len(lines) > 1 {
		home = strings.TrimSpace(lines[1])
	}
	return TestResult{OK: true, Platform: plat, HomeDir: home}
}

// ListDirWithConfig connects using ad-hoc config (or saved projectID creds) and lists directory contents.
func (m *Manager) ListDirWithConfig(ctx context.Context, cfg Config, creds Credentials, projectID, dirPath string) ListDirResult {
	if projectID != "" && creds.Password == "" && creds.Passphrase == "" {
		if saved, err := LoadCredentials(projectID); err == nil {
			creds = saved
		}
	}
	pc, err := m.dial(ctx, cfg, creds)
	if err != nil {
		return ListDirResult{OK: false, Error: err.Error()}
	}
	defer pc.close()
	return listDirOnClient(ctx, pc.client, dirPath)
}

func resolveRemoteDirExpr(raw string) string {
	s := strings.TrimSpace(strings.ReplaceAll(raw, `\`, "/"))
	if s == "" || s == "~" {
		return `"$HOME"`
	}
	if strings.HasPrefix(s, "~/") {
		return `"$HOME"/` + ShellQuote(s[2:])
	}
	return ShellQuote(CleanRemotePath(s))
}

// ExpandDirOnConfig validates that remotePath exists as a directory on the remote host
// and returns its canonical POSIX path and the remote $HOME.
func (m *Manager) ExpandDirOnConfig(ctx context.Context, cfg Config, creds Credentials, projectID, remotePath string) (canonicalPath, remoteHome string, err error) {
	if projectID != "" && creds.Password == "" && creds.Passphrase == "" {
		if saved, err := LoadCredentials(projectID); err == nil {
			creds = saved
		}
	}
	pc, err := m.dial(ctx, cfg, creds)
	if err != nil {
		return "", "", err
	}
	defer pc.close()
	return expandDirOnClient(ctx, pc.client, remotePath)
}

func expandDirOnClient(ctx context.Context, client *ssh.Client, remotePath string) (canonicalPath, remoteHome string, err error) {
	expr := resolveRemoteDirExpr(remotePath)
	script := fmt.Sprintf(`printf '%%s\n' "$HOME"; cd -- %s && pwd -P`, expr)
	out, stderr, code, rerr := runSimple(ctx, client, script, nil, 8192)
	if rerr != nil {
		return "", "", rerr
	}
	if code != 0 {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = "remote directory not accessible"
		}
		return "", "", errors.New(msg)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 {
		return "", "", errors.New("unexpected response from remote host")
	}
	return CleanRemotePath(lines[1]), CleanRemotePath(lines[0]), nil
}

func listDirOnClient(ctx context.Context, client *ssh.Client, dirPath string) ListDirResult {
	expr := resolveRemoteDirExpr(dirPath)
	// Emit canonical path on line 1, then NUL-free tab-separated lines: type\tname
	script := fmt.Sprintf(`set -e
target=%s
cd -- "$target"
cwd=$(pwd -P)
printf '%%s\n' "$cwd"
for entry in .* *; do
  [ "$entry" = "." ] || [ "$entry" = ".." ] && continue
  [ -e "$entry" ] || [ -L "$entry" ] || continue
  if [ -d "$entry" ]; then
    t="d"
  elif [ -L "$entry" ]; then
    t="l"
  else
    t="f"
  fi
  printf '%%s\t%%s\n' "$t" "$entry"
done`, expr)
	out, stderr, code, err := runSimple(ctx, client, script, nil, 2*1024*1024)
	if err != nil {
		return ListDirResult{OK: false, Error: err.Error()}
	}
	if code != 0 {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = fmt.Sprintf("cannot list directory (exit %d)", code)
		}
		return ListDirResult{OK: false, Error: msg}
	}
	lines := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	if len(lines) == 0 || lines[0] == "" {
		return ListDirResult{OK: false, Error: "empty response from remote host"}
	}
	cwd := CleanRemotePath(lines[0])
	parent := ""
	if cwd != "/" {
		parent = path.Dir(cwd)
	}
	entries := make([]DirEntry, 0, len(lines)-1)
	for _, line := range lines[1:] {
		tab := strings.IndexByte(line, '\t')
		if tab <= 0 {
			continue
		}
		typ := line[:tab]
		name := line[tab+1:]
		if name == "" || name == "." || name == ".." {
			continue
		}
		full := path.Join(cwd, name)
		entries = append(entries, DirEntry{
			Name:    name,
			Path:    full,
			IsDir:   typ == "d",
			Symlink: typ == "l",
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return ListDirResult{OK: true, Path: cwd, Parent: parent, Entries: entries}
}

// Stat inspects remotePath metadata for projectID.
func (m *Manager) Stat(ctx context.Context, projectID, remotePath string) (FileStat, error) {
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return FileStat{}, err
	}
	p := ShellQuote(CleanRemotePath(remotePath))
	// Use Python3 if available for exact cross-platform (Linux/macOS/BSD) stat, falling back to POSIX shell.
	script := fmt.Sprintf(`if command -v python3 >/dev/null 2>&1; then
  python3 -c '
import os, stat, sys
p = sys.argv[1]
try:
    lst = os.lstat(p)
except FileNotFoundError:
    print("MISSING")
    sys.exit(0)
st = lst
sym = stat.S_ISLNK(lst.st_mode)
if sym:
    try:
        st = os.stat(p)
    except OSError:
        pass
kind = "d" if stat.S_ISDIR(st.st_mode) else "f"
print(f"{kind}\t{int(sym)}\t{st.st_size}\t{st.st_mtime*1000:.3f}\t{stat.S_IMODE(st.st_mode):o}")
' %s
else
  p=%s
  if [ ! -e "$p" ] && [ ! -L "$p" ]; then printf 'MISSING\n'; exit 0; fi
  sym=0; [ -L "$p" ] && sym=1
  if [ -d "$p" ]; then k=d; else k=f; fi
  sz=$(wc -c < "$p" 2>/dev/null || echo 0)
  printf '%%s\t%%s\t%%s\t0\t644\n' "$k" "$sym" "$sz"
fi`, p, p)
	out, stderr, code, rerr := runSimple(ctx, pc.client, script, nil, 4096)
	if rerr != nil {
		return FileStat{}, rerr
	}
	if code != 0 {
		return FileStat{}, errors.New(strings.TrimSpace(string(stderr)))
	}
	line := strings.TrimSpace(string(out))
	if line == "" || line == "MISSING" {
		return FileStat{Exists: false}, nil
	}
	parts := strings.Split(line, "\t")
	if len(parts) < 5 {
		return FileStat{}, fmt.Errorf("unexpected stat output: %q", line)
	}
	sz, _ := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
	mt, _ := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
	mode64, _ := strconv.ParseUint(strings.TrimSpace(parts[4]), 8, 32)
	return FileStat{
		Exists:  true,
		IsDir:   parts[0] == "d",
		Symlink: parts[1] == "1",
		Size:    sz,
		MtimeMs: mt,
		Mode:    uint32(mode64),
	}, nil
}

// ReadDir lists entries with size/mtime for a remote directory inside projectID.
func (m *Manager) ReadDir(ctx context.Context, projectID, remotePath string) ([]DirEntry, error) {
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	res := listDirOnClient(ctx, pc.client, remotePath)
	if !res.OK {
		return nil, errors.New(res.Error)
	}
	return res.Entries, nil
}

// ReadFile reads raw bytes of remotePath up to maxBytes (defaults to maxRemoteReadBytes).
func (m *Manager) ReadFile(ctx context.Context, projectID, remotePath string, maxBytes int) ([]byte, FileStat, error) {
	st, err := m.Stat(ctx, projectID, remotePath)
	if err != nil {
		return nil, FileStat{}, err
	}
	if !st.Exists {
		return nil, st, fmt.Errorf("ENOENT: no such file or directory '%s'", remotePath)
	}
	if st.IsDir {
		return nil, st, fmt.Errorf("EISDIR: illegal operation on a directory '%s'", remotePath)
	}
	if maxBytes <= 0 {
		maxBytes = maxRemoteReadBytes
	}
	if st.Size > int64(maxBytes) {
		return nil, st, fmt.Errorf("file too large: %d bytes (limit %d)", st.Size, maxBytes)
	}
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return nil, st, err
	}
	out, stderr, code, rerr := runSimple(ctx, pc.client, "cat -- "+ShellQuote(CleanRemotePath(remotePath)), nil, maxBytes)
	if rerr != nil {
		return nil, st, rerr
	}
	if code != 0 {
		return nil, st, errors.New(strings.TrimSpace(string(stderr)))
	}
	return out, st, nil
}

// WriteFileAtomic streams data into remotePath safely (optionally mkdir -p and exclusive create).
func (m *Manager) WriteFileAtomic(ctx context.Context, projectID, remotePath string, data []byte, perm uint32, mkdirParents, exclusive bool) error {
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return err
	}
	clean := CleanRemotePath(remotePath)
	qTarget := ShellQuote(clean)
	qDir := ShellQuote(path.Dir(clean))
	var b strings.Builder
	b.WriteString("set -e\n")
	if mkdirParents {
		b.WriteString("mkdir -p -- " + qDir + "\n")
	}
	if exclusive {
		b.WriteString("if [ -e " + qTarget + " ] || [ -L " + qTarget + " ]; then printf 'EEXIST: file already exists' >&2; exit 17; fi\n")
	}
	tmp := clean + ".nomi-tmp-$$"
	qTmp := ShellQuote(tmp)
	b.WriteString("trap 'rm -f -- " + qTmp + "' EXIT\n")
	b.WriteString("cat > " + qTmp + "\n")
	if perm > 0 {
		b.WriteString(fmt.Sprintf("chmod %04o -- %s\n", perm&0o777, qTmp))
	}
	b.WriteString("mv -f -- " + qTmp + " " + qTarget + "\n")
	b.WriteString("trap - EXIT\n")
	_, stderr, code, rerr := runSimple(ctx, pc.client, b.String(), bytes.NewReader(data), 4096)
	if rerr != nil {
		return rerr
	}
	if code != 0 {
		msg := strings.TrimSpace(string(stderr))
		if msg == "" {
			msg = fmt.Sprintf("write failed (exit %d)", code)
		}
		return errors.New(msg)
	}
	return nil
}

// AppendFile appends data to an existing remote file.
func (m *Manager) AppendFile(ctx context.Context, projectID, remotePath string, data []byte) error {
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return err
	}
	q := ShellQuote(CleanRemotePath(remotePath))
	_, stderr, code, rerr := runSimple(ctx, pc.client, "cat >> "+q, bytes.NewReader(data), 4096)
	if rerr != nil {
		return rerr
	}
	if code != 0 {
		return errors.New(strings.TrimSpace(string(stderr)))
	}
	return nil
}

// MkdirAll creates remotePath and parents.
func (m *Manager) MkdirAll(ctx context.Context, projectID, remotePath string) error {
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return err
	}
	_, stderr, code, rerr := runSimple(ctx, pc.client, "mkdir -p -- "+ShellQuote(CleanRemotePath(remotePath)), nil, 4096)
	if rerr != nil {
		return rerr
	}
	if code != 0 {
		return errors.New(strings.TrimSpace(string(stderr)))
	}
	return nil
}

// Move renames/moves a remote file or directory.
func (m *Manager) Move(ctx context.Context, projectID, fromPath, toPath string) error {
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return err
	}
	script := fmt.Sprintf("set -e; mkdir -p -- %s; mv -n -- %s %s",
		ShellQuote(path.Dir(CleanRemotePath(toPath))),
		ShellQuote(CleanRemotePath(fromPath)),
		ShellQuote(CleanRemotePath(toPath)),
	)
	_, stderr, code, rerr := runSimple(ctx, pc.client, script, nil, 4096)
	if rerr != nil {
		return rerr
	}
	if code != 0 {
		return errors.New(strings.TrimSpace(string(stderr)))
	}
	return nil
}

// Copy copies a remote file or directory recursively.
func (m *Manager) Copy(ctx context.Context, projectID, fromPath, toPath string) error {
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return err
	}
	script := fmt.Sprintf("set -e; mkdir -p -- %s; cp -R -p -- %s %s",
		ShellQuote(path.Dir(CleanRemotePath(toPath))),
		ShellQuote(CleanRemotePath(fromPath)),
		ShellQuote(CleanRemotePath(toPath)),
	)
	_, stderr, code, rerr := runSimple(ctx, pc.client, script, nil, 4096)
	if rerr != nil {
		return rerr
	}
	if code != 0 {
		return errors.New(strings.TrimSpace(string(stderr)))
	}
	return nil
}

// Remove deletes a remote file or directory.
func (m *Manager) Remove(ctx context.Context, projectID, remotePath string, recursive bool) error {
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return err
	}
	clean := CleanRemotePath(remotePath)
	if clean == "/" {
		return errors.New("refusing to remove remote root directory")
	}
	flag := "-f"
	if recursive {
		flag = "-rf"
	}
	_, stderr, code, rerr := runSimple(ctx, pc.client, "rm "+flag+" -- "+ShellQuote(clean), nil, 4096)
	if rerr != nil {
		return rerr
	}
	if code != 0 {
		return errors.New(strings.TrimSpace(string(stderr)))
	}
	return nil
}

// ListWorkspaceTree returns git-tracked/unignored relative files (falling back to bounded find).
func (m *Manager) ListWorkspaceTree(ctx context.Context, projectID, remoteRoot string, maxFiles int) (files []string, truncated bool, err error) {
	if maxFiles <= 0 {
		maxFiles = 5000
	}
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return nil, false, err
	}
	qRoot := ShellQuote(CleanRemotePath(remoteRoot))
	script := fmt.Sprintf(`cd -- %s || exit 1
if command -v git >/dev/null 2>&1 && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  LC_ALL=C git ls-files -co --exclude-standard
else
  find . -maxdepth 8 \( -name .git -o -name node_modules -o -name dist -o -name .next -o -name target \) -prune -o -type f -print | sed 's|^\./||'
fi`, qRoot)
	out, stderr, code, rerr := runSimple(ctx, pc.client, script, nil, 4*1024*1024)
	if rerr != nil {
		return nil, false, rerr
	}
	if code != 0 {
		return nil, false, errors.New(strings.TrimSpace(string(stderr)))
	}
	files = []string{}
	for _, raw := range strings.Split(string(out), "\n") {
		f := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if f == "" {
			continue
		}
		if len(files) >= maxFiles {
			truncated = true
			break
		}
		files = append(files, f)
	}
	sort.Strings(files)
	return files, truncated, nil
}

// SearchFiles searches remote roots by filename glob and/or content substring.
func (m *Manager) SearchFiles(ctx context.Context, projectID string, roots []string, nameGlob, contains string, limit int) ([]string, bool, error) {
	if limit <= 0 {
		limit = 20
	}
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return nil, false, err
	}
	var quotedRoots []string
	for _, r := range roots {
		quotedRoots = append(quotedRoots, ShellQuote(CleanRemotePath(r)))
	}
	if len(quotedRoots) == 0 {
		return nil, false, errors.New("no remote roots to search")
	}
	var cmd strings.Builder
	cmd.WriteString("find ")
	cmd.WriteString(strings.Join(quotedRoots, " "))
	cmd.WriteString(` -maxdepth 8 \( -name '.*' -o -name node_modules \) -prune -o -type f `)
	if nameGlob != "" {
		cmd.WriteString("-name " + ShellQuote(nameGlob) + " ")
	}
	if contains != "" {
		cmd.WriteString("-exec grep -I -l -i -F -- " + ShellQuote(contains) + " {} + 2>/dev/null ")
	} else {
		cmd.WriteString("-print 2>/dev/null ")
	}
	cmd.WriteString(fmt.Sprintf("| head -n %d", limit+1))
	out, _, _, rerr := runSimple(ctx, pc.client, cmd.String(), nil, 1024*1024)
	if rerr != nil {
		return nil, false, rerr
	}
	var hits []string
	truncated := false
	for _, line := range strings.Split(string(out), "\n") {
		p := strings.TrimSpace(line)
		if p == "" {
			continue
		}
		if IsSensitiveRemotePath(p) != "" {
			continue
		}
		if len(hits) >= limit {
			truncated = true
			break
		}
		hits = append(hits, p)
	}
	return hits, truncated, nil
}

// RunShell executes command inside remoteCwd via a POSIX login shell with output capping & timeout.
func (m *Manager) RunShell(ctx context.Context, projectID, remoteCwd, command string, timeoutMs int, outputCap int) ShellOutcome {
	t0 := time.Now()
	if outputCap <= 0 {
		outputCap = defaultShellOutputCap
	}
	var runCtx context.Context
	var cancel context.CancelFunc
	if timeoutMs > 0 {
		runCtx, cancel = context.WithTimeout(ctx, time.Duration(timeoutMs)*time.Millisecond)
	} else {
		runCtx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	pc, err := m.acquireProject(runCtx, projectID)
	if err != nil {
		return ShellOutcome{Stderr: err.Error(), Ms: time.Since(t0).Milliseconds()}
	}
	sess, err := pc.client.NewSession()
	if err != nil {
		return ShellOutcome{Stderr: err.Error(), Ms: time.Since(t0).Milliseconds()}
	}
	defer sess.Close()

	var mu sync.Mutex
	var out ShellOutcome
	so := &sshCapWriter{mu: &mu, buf: outcap.New(outputCap), truncated: &out.Truncated}
	se := &sshCapWriter{mu: &mu, buf: outcap.New(outputCap), truncated: &out.Truncated}
	sess.Stdout = so
	sess.Stderr = se

	wrapped := fmt.Sprintf("cd -- %s && %s", ShellQuote(CleanRemotePath(remoteCwd)), command)
	done := make(chan error, 1)
	go func() {
		done <- sess.Run(`exec "${SHELL:-/bin/sh}" -lc ` + ShellQuote(wrapped))
	}()

	select {
	case runErr := <-done:
		mu.Lock()
		out.Stdout = so.buf.String()
		out.Stderr = se.buf.String()
		out.Ms = time.Since(t0).Milliseconds()
		if runErr == nil {
			c := 0
			out.ExitCode = &c
		} else {
			var ee *ssh.ExitError
			if errors.As(runErr, &ee) {
				c := ee.ExitStatus()
				out.ExitCode = &c
				out.Signal = ee.Signal()
			} else {
				if out.Stderr != "" {
					out.Stderr += "\n"
				}
				out.Stderr += runErr.Error()
			}
		}
		mu.Unlock()
		return out
	case <-runCtx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		mu.Lock()
		out.Stdout = so.buf.String()
		out.Stderr = se.buf.String()
		out.Ms = time.Since(t0).Milliseconds()
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			out.TimedOut = true
		} else {
			out.Aborted = true
		}
		mu.Unlock()
		return out
	}
}

type sshCapWriter struct {
	mu        *sync.Mutex
	buf       *outcap.Buf
	truncated *bool
}

func (w *sshCapWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.buf.Add(string(p))
	if w.buf.Truncated {
		*w.truncated = true
	}
	w.mu.Unlock()
	return len(p), nil
}

// RunGit executes git with LC_ALL=C inside remoteCwd.
func (m *Manager) RunGit(ctx context.Context, projectID, remoteCwd string, args []string, stdin []byte) (stdout, stderr string, exitCode int, err error) {
	pc, err := m.acquireProject(ctx, projectID)
	if err != nil {
		return "", err.Error(), -1, err
	}
	parts := make([]string, 0, len(args)+2)
	parts = append(parts, "LC_ALL=C", "git")
	for _, a := range args {
		parts = append(parts, ShellQuote(a))
	}
	cmd := fmt.Sprintf("cd -- %s && %s", ShellQuote(CleanRemotePath(remoteCwd)), strings.Join(parts, " "))
	var r io.Reader
	if len(stdin) > 0 {
		r = bytes.NewReader(stdin)
	}
	so, se, code, rerr := runSimple(ctx, pc.client, cmd, r, maxRemoteReadBytes)
	return string(so), string(se), code, rerr
}
