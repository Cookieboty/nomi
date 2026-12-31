// Package downloadmirror maps Nomi's own official GitHub release/raw/codeload
// asset URLs onto the Cloudflare proxy domain (https://download.withnomi.app)
// while keeping the canonical GitHub origin URL as an automatic fallback.
package downloadmirror

import (
	"net"
	"net/url"
	"os"
	"strings"
)

const (
	// DefaultBaseURL is the default Cloudflare download proxy origin for Nomi's own assets.
	DefaultBaseURL = "https://download.withnomi.app"
	// BaseURLEnv overrides DefaultBaseURL; setting it to off/none/disabled/0/false forces direct GitHub origin URLs.
	BaseURLEnv = "NOMI_DOWNLOAD_MIRROR_URL"
)

var officialRepos = map[string]bool{
	"nomi-agents/nomi":            true,
	"nomi-agents/nomi-characters": true,
	"nomi-agents/nomi-themes":     true,
	"nomi-agents/nomi-workbench":  true,
	"nomi-agents/nomi-plugins":    true,
}

type officialAsset struct {
	route string // "github" | "raw" | "codeload"
	repo  string // e.g. "nomi-agents/nomi"
	rest  string // escaped path suffix after repo
	query string // raw query without leading '?'
}

// BaseURL returns the active mirror base URL without a trailing slash,
// or an empty string when the mirror is explicitly disabled via BaseURLEnv.
func BaseURL() string {
	raw := strings.TrimSpace(os.Getenv(BaseURLEnv))
	if raw == "" {
		return DefaultBaseURL
	}
	switch strings.ToLower(raw) {
	case "off", "none", "disabled", "0", "false":
		return ""
	}
	if normalized, ok := normalizeBaseURL(raw); ok {
		return normalized
	}
	return DefaultBaseURL
}

func normalizeBaseURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		if isLoopbackHost(u.Hostname()) {
			return "", false
		}
	case "http":
		if !isLoopbackHost(u.Hostname()) {
			return "", false
		}
	default:
		return "", false
	}
	cleanPath := strings.TrimRight(u.EscapedPath(), "/")
	if hasUnsafePath(u.Path) {
		return "", false
	}
	u.Path = ""
	u.RawPath = ""
	if cleanPath != "" {
		return strings.TrimRight(u.String(), "/") + cleanPath, true
	}
	return strings.TrimRight(u.String(), "/"), true
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func hasUnsafePath(decodedPath string) bool {
	if strings.Contains(decodedPath, "\\") || strings.ContainsRune(decodedPath, 0) {
		return true
	}
	for _, seg := range strings.Split(decodedPath, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func isValidRepo(owner, repo string) bool {
	return officialRepos[strings.ToLower(owner+"/"+repo)]
}

func splitRoutePath(route, escapedTail, decodedTail, rawQuery string) (officialAsset, bool) {
	if hasUnsafePath(decodedTail) {
		return officialAsset{}, false
	}
	parts := strings.SplitN(strings.TrimPrefix(escapedTail, "/"), "/", 3)
	if len(parts) < 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return officialAsset{}, false
	}
	owner, repo, rest := parts[0], parts[1], parts[2]
	if !isValidRepo(owner, repo) {
		return officialAsset{}, false
	}
	repoKey := strings.ToLower(owner + "/" + repo)
	decParts := strings.SplitN(strings.TrimPrefix(decodedTail, "/"), "/", 3)
	if len(decParts) < 3 || decParts[2] == "" {
		return officialAsset{}, false
	}
	decRest := decParts[2]
	if !isAllowedRest(route, rest, decRest) {
		return officialAsset{}, false
	}
	return officialAsset{
		route: route,
		repo:  repoKey,
		rest:  rest,
		query: rawQuery,
	}, true
}

func isAllowedRest(route, escapedRest, decodedRest string) bool {
	if escapedRest == "" || strings.HasPrefix(escapedRest, "/") || strings.HasSuffix(escapedRest, "/") {
		return false
	}
	if strings.Contains(decodedRest, "//") || strings.Contains(escapedRest, "//") {
		return false
	}
	switch route {
	case "github":
		if strings.HasPrefix(decodedRest, "releases/latest/download/") {
			tail := strings.TrimPrefix(decodedRest, "releases/latest/download/")
			return tail != "" && !strings.Contains(tail, "/")
		}
		if strings.HasPrefix(decodedRest, "releases/download/") {
			tail := strings.TrimPrefix(decodedRest, "releases/download/")
			segs := strings.Split(tail, "/")
			return len(segs) == 2 && segs[0] != "" && segs[1] != ""
		}
		return false
	case "raw":
		segs := strings.Split(decodedRest, "/")
		if len(segs) < 2 {
			return false
		}
		for _, s := range segs {
			if s == "" || s == "." || s == ".." {
				return false
			}
		}
		return true
	case "codeload":
		if !strings.HasPrefix(decodedRest, "zip/") {
			return false
		}
		ref := strings.TrimPrefix(decodedRest, "zip/")
		return ref != "" && !strings.Contains(ref, "/")
	default:
		return false
	}
}

func matchMirrorBase(u *url.URL, base string) (string, bool) {
	if base == "" {
		return "", false
	}
	bu, err := url.Parse(base)
	if err != nil || bu.Hostname() == "" {
		return "", false
	}
	if !strings.EqualFold(u.Scheme, bu.Scheme) || !strings.EqualFold(u.Host, bu.Host) {
		return "", false
	}
	basePath := strings.TrimRight(bu.EscapedPath(), "/")
	reqPath := u.EscapedPath()
	if basePath != "" {
		if !strings.HasPrefix(reqPath, basePath+"/") {
			return "", false
		}
		reqPath = strings.TrimPrefix(reqPath, basePath)
	}
	return reqPath, true
}

func splitOfficialAsset(rawURL string) (officialAsset, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Hostname() == "" || u.User != nil {
		return officialAsset{}, false
	}
	if hasUnsafePath(u.Path) {
		return officialAsset{}, false
	}
	escapedPath := u.EscapedPath()
	host := strings.ToLower(u.Hostname())
	scheme := strings.ToLower(u.Scheme)

	if scheme == "https" {
		switch host {
		case "github.com":
			return splitRoutePath("github", escapedPath, u.Path, u.RawQuery)
		case "raw.githubusercontent.com":
			return splitRoutePath("raw", escapedPath, u.Path, u.RawQuery)
		case "codeload.github.com":
			return splitRoutePath("codeload", escapedPath, u.Path, u.RawQuery)
		}
	}

	bases := []string{DefaultBaseURL}
	if cur := BaseURL(); cur != "" && cur != DefaultBaseURL {
		bases = append([]string{cur}, bases...)
	}
	for _, base := range bases {
		relEscaped, ok := matchMirrorBase(u, base)
		if !ok {
			continue
		}
		bu, _ := url.Parse(base)
		baseDecPath := strings.TrimRight(bu.Path, "/")
		relDecoded := u.Path
		if baseDecPath != "" {
			if !strings.HasPrefix(relDecoded, baseDecPath+"/") {
				continue
			}
			relDecoded = strings.TrimPrefix(relDecoded, baseDecPath)
		}
		for _, route := range []string{"github", "raw", "codeload"} {
			prefix := "/" + route + "/"
			if strings.HasPrefix(relEscaped, prefix) && strings.HasPrefix(relDecoded, prefix) {
				return splitRoutePath(
					route,
					strings.TrimPrefix(relEscaped, "/"+route),
					strings.TrimPrefix(relDecoded, "/"+route),
					u.RawQuery,
				)
			}
		}
	}
	return officialAsset{}, false
}

func (a officialAsset) originURL() string {
	var host string
	switch a.route {
	case "github":
		host = "https://github.com/"
	case "raw":
		host = "https://raw.githubusercontent.com/"
	case "codeload":
		host = "https://codeload.github.com/"
	}
	out := host + a.repo + "/" + a.rest
	if a.query != "" {
		out += "?" + a.query
	}
	return out
}

func (a officialAsset) mirrorURL(base string) string {
	out := strings.TrimRight(base, "/") + "/" + a.route + "/" + a.repo + "/" + a.rest
	if a.query != "" {
		out += "?" + a.query
	}
	return out
}

func appendUnique(dst []string, items ...string) []string {
	for _, raw := range items {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		exists := false
		for _, e := range dst {
			if e == v {
				exists = true
				break
			}
		}
		if !exists {
			dst = append(dst, v)
		}
	}
	return dst
}

// Candidates returns the ordered download URLs for rawURL:
// for whitelisted official Nomi assets with mirroring enabled, it returns
// [mirrorURL, originURL]; otherwise it returns [originURL] or [rawURL].
func Candidates(rawURL string) []string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil
	}
	asset, ok := splitOfficialAsset(trimmed)
	if !ok {
		return []string{trimmed}
	}
	origin := asset.originURL()
	base := BaseURL()
	if base == "" {
		return []string{origin}
	}
	return appendUnique(nil, asset.mirrorURL(base), origin)
}

// CandidatesWithExtra expands Candidates(primary) and appends any non-empty
// fallback URLs without duplicates.
func CandidatesWithExtra(primary string, extra ...string) []string {
	out := Candidates(primary)
	return appendUnique(out, extra...)
}

// PreferredURL returns the highest-priority URL for rawURL.
func PreferredURL(rawURL string) string {
	c := Candidates(rawURL)
	if len(c) == 0 {
		return rawURL
	}
	return c[0]
}

// CanonicalOriginURL returns the canonical GitHub origin URL for whitelisted
// official Nomi assets, or the trimmed input URL otherwise.
func CanonicalOriginURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	asset, ok := splitOfficialAsset(trimmed)
	if !ok {
		return trimmed
	}
	return asset.originURL()
}

// IsOfficialAssetURL reports whether rawURL targets a whitelisted official Nomi asset.
func IsOfficialAssetURL(rawURL string) bool {
	_, ok := splitOfficialAsset(rawURL)
	return ok
}
