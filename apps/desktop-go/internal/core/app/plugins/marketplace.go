package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/downloadmirror"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

const marketplacesFileName = "marketplaces.json"

var (
	ErrInvalidMarketplace = errors.New("plugins: invalid marketplace source")
	ErrMarketplaceBlocked = errors.New("plugins: loopback marketplace URL blocked")
	ErrChecksumMismatch   = errors.New("plugins: plugin sha256 checksum mismatch")
	ErrChecksumRequired   = errors.New("plugins: marketplace plugin sha256 checksum is required")
	marketplaceIDRe       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
)

// MarketplaceSource defines a federated plugin catalog JSON URL.
type MarketplaceSource struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	URL           string `json:"url"`
	Enabled       bool   `json:"enabled"`
	AllowLoopback bool   `json:"allowLoopback"`
	Builtin       bool   `json:"builtin,omitempty"`
	UpdatedAt     int64  `json:"updatedAt"`
}

// MarketplaceCatalogEntry represents one installable plugin listed by a marketplace source.
type MarketplaceCatalogEntry struct {
	ID             string            `json:"id"`
	Version        string            `json:"version"`
	Name           map[string]string `json:"name"`
	Description    map[string]string `json:"description,omitempty"`
	Author         string            `json:"author,omitempty"`
	DownloadURL    string            `json:"downloadUrl"`
	Sha256         string            `json:"sha256"`
	Tags           []string          `json:"tags,omitempty"`
	Tier           string            `json:"tier,omitempty"`
	SourceID       string            `json:"sourceId"`
	Kind           string            `json:"kind,omitempty"`
	PreviewURL     string            `json:"previewUrl,omitempty"`
	CharacterMode  string            `json:"characterMode,omitempty"`
	ThemeBase      string            `json:"themeBase,omitempty"`
	Swatch         []string          `json:"swatch,omitempty"`
	PackageBytes   int64             `json:"packageBytes,omitempty"`
	Capabilities   []string          `json:"capabilities,omitempty"`
	License        string            `json:"license,omitempty"`
	TemplateFormat string            `json:"templateFormat,omitempty"`
	VendorID       string            `json:"vendorId,omitempty"`
	PresetID       string            `json:"presetId,omitempty"`
}

// MarketplaceSourceStatus captures per-source catalog fetch outcomes.
type MarketplaceSourceStatus struct {
	ID    string `json:"id"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// MarketplaceCatalogResult aggregates catalog entries and per-source diagnostics.
type MarketplaceCatalogResult struct {
	Entries []MarketplaceCatalogEntry `json:"entries"`
	Sources []MarketplaceSourceStatus `json:"sources"`
}

type persistedMarketplaces struct {
	Sources []MarketplaceSource `json:"sources"`
}

func (s *Service) marketplacesPath() string {
	return filepath.Join(s.root, marketplacesFileName)
}

func sanitizeMarketplaceSource(src *MarketplaceSource) bool {
	if src == nil {
		return false
	}
	id := strings.ToLower(strings.TrimSpace(src.ID))
	if !marketplaceIDRe.MatchString(id) {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(src.URL))
	if err != nil || u.Hostname() == "" {
		return false
	}
	loopbackHost := isLoopbackHost(u.Hostname())
	if !loopbackHost {
		src.AllowLoopback = false
	}
	if u.Scheme != "https" {
		if !(u.Scheme == "http" && src.AllowLoopback && loopbackHost) {
			return false
		}
	}
	src.ID = id
	src.URL = u.String()
	src.Name = strings.TrimSpace(src.Name)
	if src.Name == "" {
		src.Name = id
	}
	if src.UpdatedAt <= 0 {
		src.UpdatedAt = time.Now().UnixMilli()
	}
	return true
}

func isLoopbackHTTPURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "localhost" || host == "127.0.0.1" || host == "::1" || host == "0.0.0.0" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

func isHexSha256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// isBlockedMarketplaceHost reports hosts that must never be fetched unless they are
// loopback and the marketplace source explicitly set AllowLoopback.
// Private, link-local, and multicast addresses are always blocked (SSRF guard).
func isBlockedMarketplaceHost(host string, allowLoopback bool) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return true
	}
	if isLoopbackHost(host) {
		return !allowLoopback
	}
	ip := net.ParseIP(host)
	if ip == nil {
		if !allowLoopback && gwnet.IsPrivateHost(host) && !gwnet.IsFakeIp(host) {
			return true
		}
		return false
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	return false
}

func isBlockedMarketplaceURL(raw string, allowLoopback bool) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return true
	}
	if u.Scheme != "https" {
		if !(u.Scheme == "http" && allowLoopback && isLoopbackHost(u.Hostname())) {
			return true
		}
	}
	return isBlockedMarketplaceHost(u.Hostname(), allowLoopback)
}

func isBlockedMarketplaceIP(ip net.IP, allowLoopback bool) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() {
		return !allowLoopback
	}
	return ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

// marketplaceDialContext checks the target host against SSRF rules before either
// tunneling through the active HTTP/HTTPS/SOCKS proxy (without substituting the
// proxy address into SSRF checks) or resolving DNS and dialing a checked IP.
func marketplaceDialContext(allowLoopback bool) func(context.Context, string, string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if ip := net.ParseIP(host); ip != nil {
			if isBlockedMarketplaceIP(ip, allowLoopback) {
				return nil, ErrMarketplaceBlocked
			}
			if isLoopbackHost(host) {
				return dialer.DialContext(ctx, network, addr)
			}
			portNum, _ := strconv.Atoi(port)
			if portNum == 0 {
				portNum = 443
			}
			if conn, usedProxy, perr := gwnet.DialThroughActiveProxy(ctx, dialer, "https", host, portNum); usedProxy {
				return conn, perr
			}
			return dialer.DialContext(ctx, network, addr)
		}
		if isBlockedMarketplaceHost(host, allowLoopback) {
			return nil, ErrMarketplaceBlocked
		}
		if isLoopbackHost(host) {
			return dialer.DialContext(ctx, network, addr)
		}
		portNum, _ := strconv.Atoi(port)
		if portNum == 0 {
			portNum = 443
		}
		if conn, usedProxy, perr := gwnet.DialThroughActiveProxy(ctx, dialer, "https", host, portNum); usedProxy {
			return conn, perr
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		var last error = ErrMarketplaceBlocked
		for _, ipa := range ips {
			if isBlockedMarketplaceIP(ipa.IP, allowLoopback) {
				continue
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ipa.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			last = err
		}
		return nil, last
	}
}

func newMarketplaceHTTPClient(allowLoopback bool, timeout time.Duration) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Disable http.Transport's own Proxy hook so DialContext always sees the real target host:port
	// on initial requests and redirect hops, then tunnels via gwnet.DialThroughActiveProxy.
	transport.Proxy = nil
	transport.DialContext = marketplaceDialContext(allowLoopback)
	transport.ForceAttemptHTTP2 = false
	transport.ResponseHeaderTimeout = 25 * time.Second
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("marketplace: too many redirects")
			}
			if isBlockedMarketplaceURL(req.URL.String(), allowLoopback) {
				return ErrMarketplaceBlocked
			}
			return nil
		},
	}
}

var urlQueryFragRe = regexp.MustCompile(`[?#][^"\s)]*`)

// SanitizeMarketplaceError strips signed query strings, fragments, and JWT tokens
// from marketplace fetch errors while preserving a concise host + reason summary.
func SanitizeMarketplaceError(err error) string {
	if err == nil {
		return ""
	}
	var host string
	var ue *url.Error
	if errors.As(err, &ue) && ue != nil {
		if parsed, perr := url.Parse(ue.URL); perr == nil && parsed.Hostname() != "" {
			host = parsed.Hostname()
		}
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		if host != "" {
			return host + ": connection timed out"
		}
		return "connection timed out"
	}
	if ue != nil && ue.Err != nil {
		cleanInner := strings.TrimSpace(urlQueryFragRe.ReplaceAllString(ue.Err.Error(), ""))
		if host != "" && cleanInner != "" {
			return fmt.Sprintf("%s: %s", host, cleanInner)
		}
		if cleanInner != "" {
			return cleanInner
		}
	}
	return strings.TrimSpace(urlQueryFragRe.ReplaceAllString(err.Error(), ""))
}

// SetBuiltinMarketplaceSources configures official read-only catalog sources seeded at runtime
// (kept opt-in so unit tests using plugins.New remain offline and hermetic).
func (s *Service) SetBuiltinMarketplaceSources(sources []MarketplaceSource) {
	if s == nil {
		return
	}
	s.mu.Lock()
	cp := make([]MarketplaceSource, 0, len(sources))
	for _, src := range sources {
		if sanitizeMarketplaceSource(&src) {
			src.Builtin = true
			cp = append(cp, src)
		}
	}
	s.builtinSources = cp
	s.mu.Unlock()
}

func (s *Service) isBuiltinSourceLocked(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, b := range s.builtinSources {
		if b.ID == norm {
			return true
		}
	}
	return false
}

func (s *Service) loadMarketplacesLocked() []MarketplaceSource {
	byID := make(map[string]MarketplaceSource)
	for _, b := range s.builtinSources {
		byID[b.ID] = b
	}
	if raw, err := os.ReadFile(s.marketplacesPath()); err == nil {
		var store persistedMarketplaces
		if err := json.Unmarshal(raw, &store); err == nil {
			for i := range store.Sources {
				src := store.Sources[i]
				if b, isBuiltin := byID[strings.ToLower(strings.TrimSpace(src.ID))]; isBuiltin {
					b.Enabled = src.Enabled
					if src.UpdatedAt > 0 {
						b.UpdatedAt = src.UpdatedAt
					}
					byID[b.ID] = b
					continue
				}
				src.Builtin = false
				if sanitizeMarketplaceSource(&src) {
					byID[src.ID] = src
				}
			}
		}
	}
	out := make([]MarketplaceSource, 0, len(byID))
	for _, src := range byID {
		out = append(out, src)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return out[i].Builtin
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *Service) saveMarketplacesLocked(sources []MarketplaceSource) error {
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].Builtin != sources[j].Builtin {
			return sources[i].Builtin
		}
		return sources[i].ID < sources[j].ID
	})
	data, err := json.MarshalIndent(persistedMarketplaces{Sources: sources}, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.marketplacesPath(), data)
}

// MarketplaceSources returns all configured federated marketplace registries.
func (s *Service) MarketplaceSources() []MarketplaceSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadMarketplacesLocked()
}

// SaveMarketplaceSource creates or updates a marketplace registry source.
// For built-in official sources, only the Enabled toggle may be changed.
func (s *Service) SaveMarketplaceSource(input MarketplaceSource) (MarketplaceSource, error) {
	input.UpdatedAt = time.Now().UnixMilli()
	normID := strings.ToLower(strings.TrimSpace(input.ID))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isBuiltinSourceLocked(normID) {
		sources := s.loadMarketplacesLocked()
		for i := range sources {
			if sources[i].ID == normID {
				sources[i].Enabled = input.Enabled
				sources[i].UpdatedAt = input.UpdatedAt
				if err := s.saveMarketplacesLocked(sources); err != nil {
					return MarketplaceSource{}, err
				}
				return sources[i], nil
			}
		}
	}
	input.Builtin = false
	if !sanitizeMarketplaceSource(&input) {
		return MarketplaceSource{}, ErrInvalidMarketplace
	}

	sources := s.loadMarketplacesLocked()
	replaced := false
	for i := range sources {
		if sources[i].ID == input.ID {
			sources[i] = input
			replaced = true
			break
		}
	}
	if !replaced {
		sources = append(sources, input)
	}
	if err := s.saveMarketplacesLocked(sources); err != nil {
		return MarketplaceSource{}, err
	}
	return input, nil
}

// DeleteMarketplaceSource removes a configured marketplace registry source.
func (s *Service) DeleteMarketplaceSource(id string) error {
	norm := strings.ToLower(strings.TrimSpace(id))
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isBuiltinSourceLocked(norm) {
		return ErrInvalidMarketplace
	}
	sources := s.loadMarketplacesLocked()
	next := make([]MarketplaceSource, 0, len(sources))
	found := false
	for _, src := range sources {
		if src.ID == norm {
			found = true
			continue
		}
		next = append(next, src)
	}
	if !found {
		return ErrNotFound
	}
	return s.saveMarketplacesLocked(next)
}

func fetchSourceCatalogOnce(ctx context.Context, rawURL string, allowLoopback bool, sourceID string) ([]MarketplaceCatalogEntry, int, error) {
	if isBlockedMarketplaceURL(rawURL, allowLoopback) {
		return nil, 0, ErrMarketplaceBlocked
	}
	client := defaultMarketplaceClientFactory(allowLoopback, 20*time.Second)
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, resp.StatusCode, readErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	entries, err := decodeCatalogPayloadStrict(body, sourceID, allowLoopback)
	return entries, resp.StatusCode, err
}

func fetchSourceCatalog(ctx context.Context, src MarketplaceSource) ([]MarketplaceCatalogEntry, error) {
	candidates := downloadmirror.Candidates(src.URL)
	if len(candidates) == 0 {
		return nil, ErrInvalidMarketplace
	}
	var lastErr error
	for i, candidate := range candidates {
		isLast := i == len(candidates)-1
		entries, status, err := fetchSourceCatalogOnce(ctx, candidate, src.AllowLoopback, src.ID)
		if err == nil {
			return entries, nil
		}
		if errors.Is(err, ErrMarketplaceBlocked) || ctx.Err() != nil {
			return nil, err
		}
		lastErr = err
		if !isLast {
			continue
		}
		if status >= 400 && status < 500 {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(300 * time.Millisecond):
		}
		entries, _, err = fetchSourceCatalogOnce(ctx, candidate, src.AllowLoopback, src.ID)
		if err == nil {
			return entries, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// MarketplaceCatalog concurrently fetches catalog entries across all enabled marketplace sources.
func (s *Service) MarketplaceCatalog(ctx context.Context) (MarketplaceCatalogResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	sources := s.MarketplaceSources()
	enabledSources := make([]MarketplaceSource, 0, len(sources))
	for _, src := range sources {
		if src.Enabled {
			enabledSources = append(enabledSources, src)
		}
	}

	res := MarketplaceCatalogResult{
		Entries: make([]MarketplaceCatalogEntry, 0),
		Sources: make([]MarketplaceSourceStatus, len(enabledSources)),
	}
	if len(enabledSources) == 0 {
		return res, nil
	}

	type fetchOut struct {
		idx     int
		entries []MarketplaceCatalogEntry
		status  MarketplaceSourceStatus
	}
	ch := make(chan fetchOut, len(enabledSources))
	var wg sync.WaitGroup
	for i, src := range enabledSources {
		wg.Add(1)
		go func(idx int, sCfg MarketplaceSource) {
			defer wg.Done()
			entries, err := fetchSourceCatalog(fetchCtx, sCfg)
			if err != nil {
				ch <- fetchOut{
					idx:    idx,
					status: MarketplaceSourceStatus{ID: sCfg.ID, OK: false, Error: SanitizeMarketplaceError(err)},
				}
				return
			}
			ch <- fetchOut{
				idx:     idx,
				entries: entries,
				status:  MarketplaceSourceStatus{ID: sCfg.ID, OK: true},
			}
		}(i, src)
	}
	wg.Wait()
	close(ch)

	perSourceEntries := make([][]MarketplaceCatalogEntry, len(enabledSources))
	for item := range ch {
		res.Sources[item.idx] = item.status
		perSourceEntries[item.idx] = item.entries
	}
	for _, list := range perSourceEntries {
		res.Entries = append(res.Entries, list...)
	}
	return res, nil
}

func decodeCatalogPayload(body []byte, sourceID string, allowLoopback bool) []MarketplaceCatalogEntry {
	entries, err := decodeCatalogPayloadStrict(body, sourceID, allowLoopback)
	if err != nil {
		return nil
	}
	return entries
}

func decodeCatalogPayloadStrict(body []byte, sourceID string, allowLoopback bool) ([]MarketplaceCatalogEntry, error) {
	var wrapped struct {
		Plugins []MarketplaceCatalogEntry `json:"plugins"`
	}
	var list []MarketplaceCatalogEntry
	if err := json.Unmarshal(body, &wrapped); err == nil && wrapped.Plugins != nil {
		list = wrapped.Plugins
	} else if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("invalid catalog payload: %w", err)
	}
	out := make([]MarketplaceCatalogEntry, 0, len(list))
	for _, item := range list {
		if !IsValidID(item.ID) || strings.TrimSpace(item.DownloadURL) == "" {
			continue
		}
		if isBlockedMarketplaceURL(item.DownloadURL, allowLoopback) {
			continue
		}
		sha := strings.ToLower(strings.TrimSpace(item.Sha256))
		if !isHexSha256(sha) {
			continue
		}
		if preferred := downloadmirror.PreferredURL(item.DownloadURL); !isBlockedMarketplaceURL(preferred, allowLoopback) {
			item.DownloadURL = preferred
		}
		item.Sha256 = sha
		item.SourceID = sourceID
		if item.PreviewURL != "" {
			if isBlockedMarketplaceURL(item.PreviewURL, allowLoopback) {
				item.PreviewURL = ""
			} else if preferred := downloadmirror.PreferredURL(item.PreviewURL); !isBlockedMarketplaceURL(preferred, allowLoopback) {
				item.PreviewURL = preferred
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// InstallFromMarketplace resolves pluginID/version from the authoritative marketplace source,
// downloads its archive over the SSRF guard, verifies SHA-256 and manifest identity, then installs it.
func (s *Service) InstallFromMarketplace(
	ctx context.Context,
	sourceID string,
	pluginID string,
	version string,
) (InstalledPlugin, error) {
	normSource := strings.ToLower(strings.TrimSpace(sourceID))
	normPlugin := strings.TrimSpace(pluginID)
	normVersion := strings.TrimSpace(version)
	if normSource == "" || !IsValidID(normPlugin) {
		return InstalledPlugin{}, ErrInvalidMarketplace
	}

	unlock := s.lockPluginInstall(normPlugin)
	defer unlock()

	s.mu.Lock()
	_, wasInstalled := s.entries[normPlugin]
	startGen := s.uninstallGen[normPlugin]
	s.mu.Unlock()

	var targetSrc *MarketplaceSource
	for _, src := range s.MarketplaceSources() {
		if src.ID == normSource && src.Enabled {
			cp := src
			targetSrc = &cp
			break
		}
	}
	if targetSrc == nil {
		return InstalledPlugin{}, ErrNotFound
	}

	catalogEntries, err := fetchSourceCatalog(ctx, *targetSrc)
	if err != nil {
		if errors.Is(err, ErrMarketplaceBlocked) {
			return InstalledPlugin{}, ErrMarketplaceBlocked
		}
		return InstalledPlugin{}, err
	}

	var matched *MarketplaceCatalogEntry
	for i := range catalogEntries {
		e := catalogEntries[i]
		if e.ID != normPlugin {
			continue
		}
		if normVersion != "" && e.Version != normVersion {
			continue
		}
		cp := e
		matched = &cp
		break
	}
	if matched == nil {
		return InstalledPlugin{}, ErrNotFound
	}

	if isBlockedMarketplaceURL(matched.DownloadURL, targetSrc.AllowLoopback) {
		return InstalledPlugin{}, ErrMarketplaceBlocked
	}
	expected := strings.ToLower(strings.TrimSpace(matched.Sha256))
	if !isHexSha256(expected) {
		return InstalledPlugin{}, ErrChecksumRequired
	}

	raw, actual, err := downloadMarketplaceArchive(
		ctx,
		matched.DownloadURL,
		expected,
		targetSrc.AllowLoopback,
		MaxZipBytes,
		defaultMarketplaceClientFactory,
		"marketplace download",
	)
	if err != nil {
		return InstalledPlugin{}, err
	}

	// Verify the package's inner manifest identity & version match the catalog entry before installing.
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return InstalledPlugin{}, fmt.Errorf("%w: invalid zip: %v", ErrInvalid, err)
	}
	m, err := readZipManifest(zr)
	if err != nil {
		return InstalledPlugin{}, err
	}
	if m.ID != matched.ID || (matched.Version != "" && m.Version != matched.Version) {
		return InstalledPlugin{}, fmt.Errorf("%w: manifest identity mismatch (%s@%s != %s@%s)",
			ErrInvalidMarketplace, m.ID, m.Version, matched.ID, matched.Version)
	}

	return s.installDataWithGuard(raw, *targetSrc, actual, wasInstalled, startGen)
}
