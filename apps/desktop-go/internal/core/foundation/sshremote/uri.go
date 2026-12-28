// Package sshremote manages SSH connections, encrypted credentials, host key verification,
// canonical ssh:// URIs, remote filesystem/git/shell execution, interactive PTYs, and remote
// CLI process spawning (with loopback reverse tunnels for Nomi's local model gateway).
package sshremote

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

const DefaultPort = 22

// ParsedURI is a canonicalized ssh://[user@]host[:port]/abs/posix/path reference.
type ParsedURI struct {
	Raw        string
	User       string
	Host       string
	Port       int
	RemotePath string // always POSIX absolute path starting with "/"
	Authority  string // normalized "user@host:port" (host lowercased, port omitted when 22)
}

var (
	reHostPort    = regexp.MustCompile(`^\[([^\]]+)\]:(\d+)$`)
	reSimpleHP    = regexp.MustCompile(`^([^:/\s]+):(\d+)$`)
	reSSHFlagPort = regexp.MustCompile(`(?i)(?:^|\s)-p\s*(\d+)(?:\s|$)`)
	reSSHPrefix   = regexp.MustCompile(`(?i)^\s*ssh\s+`)
)

// IsURI reports whether raw is an ssh:// URI.
func IsURI(raw string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "ssh://")
}

// normalizeHost trims brackets/whitespace and lowercases hostnames.
func normalizeHost(host string) string {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	return strings.ToLower(h)
}

func formatHostPort(host string, port int) string {
	h := normalizeHost(host)
	if strings.Contains(h, ":") {
		h = "[" + h + "]"
	}
	if port > 0 && port != DefaultPort {
		return fmt.Sprintf("%s:%d", h, port)
	}
	return h
}

func buildAuthority(user, host string, port int) string {
	hp := formatHostPort(host, port)
	if u := strings.TrimSpace(user); u != "" {
		return u + "@" + hp
	}
	return hp
}

// CleanRemotePath cleans a remote POSIX path (preserving leading "/").
// Empty paths return "/". Relative paths without "~" are anchored at "/".
func CleanRemotePath(remotePath string) string {
	p := strings.TrimSpace(strings.ReplaceAll(remotePath, `\`, "/"))
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == "" {
		return "/"
	}
	return cleaned
}

// FormatURI builds a canonical ssh://[user@]host[:port]/abs/posix/path URI.
func FormatURI(host, user string, port int, remotePath string) (string, error) {
	h := normalizeHost(host)
	if h == "" {
		return "", errors.New("ssh host is required")
	}
	if strings.ContainsAny(h, "/\\ \t\r\n@") {
		return "", fmt.Errorf("invalid ssh host: %q", host)
	}
	if port <= 0 {
		port = DefaultPort
	}
	if port > 65535 {
		return "", fmt.Errorf("invalid ssh port: %d", port)
	}
	rp := CleanRemotePath(remotePath)
	auth := buildAuthority(strings.TrimSpace(user), h, port)
	return "ssh://" + auth + rp, nil
}

// ParseURI parses and canonicalizes an ssh:// URI.
func ParseURI(raw string) (ParsedURI, error) {
	s := strings.TrimSpace(raw)
	if !IsURI(s) {
		return ParsedURI{}, fmt.Errorf("not an ssh:// URI: %q", raw)
	}
	u, err := url.Parse(s)
	if err != nil {
		return ParsedURI{}, fmt.Errorf("invalid ssh:// URI %q: %w", raw, err)
	}
	host := normalizeHost(u.Hostname())
	if host == "" {
		return ParsedURI{}, fmt.Errorf("missing host in ssh:// URI %q", raw)
	}
	port := DefaultPort
	if ps := u.Port(); ps != "" {
		p, err := strconv.Atoi(ps)
		if err != nil || p <= 0 || p > 65535 {
			return ParsedURI{}, fmt.Errorf("invalid port %q in ssh:// URI %q", ps, raw)
		}
		port = p
	}
	user := ""
	if u.User != nil {
		user = u.User.Username()
	}
	rp := u.Path
	if rp == "" {
		rp = "/"
	}
	rp = CleanRemotePath(rp)
	canon, err := FormatURI(host, user, port, rp)
	if err != nil {
		return ParsedURI{}, err
	}
	return ParsedURI{
		Raw:        canon,
		User:       user,
		Host:       host,
		Port:       port,
		RemotePath: rp,
		Authority:  buildAuthority(user, host, port),
	}, nil
}

// CleanURI returns the canonicalized URI when raw is a valid ssh:// URI, or trimmed raw otherwise.
func CleanURI(raw string) string {
	p, err := ParseURI(raw)
	if err != nil {
		return strings.TrimSpace(raw)
	}
	return p.Raw
}

// BaseName returns the POSIX basename of a remote path or ssh:// URI.
func BaseName(raw string) string {
	if IsURI(raw) {
		if p, err := ParseURI(raw); err == nil {
			b := path.Base(p.RemotePath)
			if b == "/" || b == "." || b == "" {
				return p.Host
			}
			return b
		}
	}
	b := path.Base(CleanRemotePath(raw))
	if b == "/" || b == "." || b == "" {
		return raw
	}
	return b
}

// JoinURI appends a POSIX relative path onto a base ssh:// URI, keeping it canonical.
func JoinURI(baseURI, rel string) (string, error) {
	p, err := ParseURI(baseURI)
	if err != nil {
		return "", err
	}
	cleanRel := strings.TrimSpace(strings.ReplaceAll(rel, `\`, "/"))
	if cleanRel == "" {
		return p.Raw, nil
	}
	var next string
	if strings.HasPrefix(cleanRel, "/") {
		next = CleanRemotePath(cleanRel)
	} else {
		next = CleanRemotePath(path.Join(p.RemotePath, cleanRel))
	}
	return FormatURI(p.Host, p.User, p.Port, next)
}

// InsideURI reports whether child is equal to or nested under parent (same authority, POSIX boundary).
func InsideURI(child, parent string) bool {
	cp, err := ParseURI(child)
	if err != nil {
		return false
	}
	pp, err := ParseURI(parent)
	if err != nil {
		return false
	}
	if cp.Authority != pp.Authority {
		return false
	}
	if cp.RemotePath == pp.RemotePath {
		return true
	}
	if pp.RemotePath == "/" {
		return strings.HasPrefix(cp.RemotePath, "/")
	}
	return strings.HasPrefix(cp.RemotePath, pp.RemotePath+"/")
}

// InsidePOSIX reports whether childPath is equal to or nested under parentPath on a POSIX host.
func InsidePOSIX(childPath, parentPath string) bool {
	c := CleanRemotePath(childPath)
	p := CleanRemotePath(parentPath)
	if c == p {
		return true
	}
	if p == "/" {
		return strings.HasPrefix(c, "/")
	}
	return strings.HasPrefix(c, p+"/")
}

var broadRemoteDirs = map[string]bool{
	"/": true, "/home": true, "/Users": true, "/etc": true, "/var": true,
	"/usr": true, "/bin": true, "/sbin": true, "/opt": true, "/tmp": true,
	"/proc": true, "/sys": true, "/dev": true, "/boot": true, "/lib": true,
	"/lib64": true, "/run": true, "/srv": true, "/mnt": true, "/media": true,
}

var protectedRemoteDirNames = map[string]bool{
	".ssh": true, ".gnupg": true, ".aws": true, ".kube": true, ".docker": true,
}

// IsBroadRemotePath rejects filesystem roots, system roots, home dir itself (or its parent),
// and sensitive credential directories.
func IsBroadRemotePath(remotePath, remoteHome string) bool {
	clean := CleanRemotePath(remotePath)
	if broadRemoteDirs[clean] {
		return true
	}
	if remoteHome != "" {
		home := CleanRemotePath(remoteHome)
		if home != "/" && InsidePOSIX(home, clean) {
			return true
		}
	}
	for _, seg := range strings.Split(clean, "/") {
		if protectedRemoteDirNames[seg] {
			return true
		}
	}
	return false
}

// IsSensitiveRemotePath rejects credential directories and secret filenames inside remote projects.
func IsSensitiveRemotePath(remotePath string) string {
	clean := CleanRemotePath(remotePath)
	for _, seg := range strings.Split(clean, "/") {
		if protectedRemoteDirNames[seg] {
			return "protected directory: " + seg
		}
	}
	base := strings.ToLower(path.Base(clean))
	switch base {
	case "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa", "authorized_keys", "known_hosts", ".netrc", ".git-credentials":
		return "protected credential file: " + base
	}
	if base == ".env" || (strings.HasPrefix(base, ".env.") && base != ".env.example" && base != ".env.sample") {
		return "protected secret file: " + base
	}
	if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".key") || strings.HasSuffix(base, ".kdbx") || strings.HasSuffix(base, ".p12") || strings.HasSuffix(base, ".pfx") {
		return "protected key file: " + base
	}
	return ""
}

// ParseHostSpec parses pasted strings such as:
//   - "example.com"
//   - "user@example.com"
//   - "user@example.com:2222"
//   - "[::1]:2222"
//   - "ssh -p 2222 user@example.com"
//   - "ssh://user@example.com:2222/srv/app"
func ParseHostSpec(input string) (user, host string, port int) {
	s := strings.TrimSpace(input)
	if s == "" {
		return "", "", 0
	}
	if IsURI(s) {
		if p, err := ParseURI(s); err == nil {
			return p.User, p.Host, p.Port
		}
	}
	if reSSHPrefix.MatchString(s) {
		s = reSSHPrefix.ReplaceAllString(s, "")
		if m := reSSHFlagPort.FindStringSubmatch(s); len(m) == 2 {
			if p, err := strconv.Atoi(m[1]); err == nil && p > 0 && p <= 65535 {
				port = p
			}
		}
		fields := strings.Fields(s)
		skipNext := false
		for _, f := range fields {
			if skipNext {
				skipNext = false
				continue
			}
			if f == "-p" || f == "-i" || f == "-l" || f == "-J" || f == "-o" || f == "-F" {
				skipNext = true
				continue
			}
			if strings.HasPrefix(f, "-") {
				continue
			}
			s = f
			break
		}
	}
	if at := strings.LastIndex(s, "@"); at >= 0 {
		user = strings.TrimSpace(s[:at])
		s = strings.TrimSpace(s[at+1:])
	}
	if slash := strings.Index(s, "/"); slash >= 0 {
		s = s[:slash]
	}
	if m := reHostPort.FindStringSubmatch(s); len(m) == 3 {
		host = normalizeHost(m[1])
		if p, err := strconv.Atoi(m[2]); err == nil && p > 0 && p <= 65535 {
			port = p
		}
		return user, host, port
	}
	if m := reSimpleHP.FindStringSubmatch(s); len(m) == 3 {
		host = normalizeHost(m[1])
		if p, err := strconv.Atoi(m[2]); err == nil && p > 0 && p <= 65535 {
			port = p
		}
		return user, host, port
	}
	host = normalizeHost(s)
	return user, host, port
}
