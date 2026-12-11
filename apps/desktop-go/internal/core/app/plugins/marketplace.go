package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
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
	UpdatedAt     int64  `json:"updatedAt"`
}

// MarketplaceCatalogEntry represents one installable plugin listed by a marketplace source.
type MarketplaceCatalogEntry struct {
	ID          string            `json:"id"`
	Version     string            `json:"version"`
	Name        map[string]string `json:"name"`
	Description map[string]string `json:"description,omitempty"`
	Author      string            `json:"author,omitempty"`
	DownloadURL string            `json:"downloadUrl"`
	Sha256      string            `json:"sha256"`
	Tags        []string          `json:"tags,omitempty"`
	Tier        string            `json:"tier,omitempty"`
	SourceID    string            `json:"sourceId"`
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
	if u.Scheme != "https" {
		if !(u.Scheme == "http" && src.AllowLoopback && isLoopbackHost(u.Hostname())) {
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

// marketplaceDialContext resolves the host and dials only an address that passed
// the SSRF checks. Connecting to the checked IP (instead of re-resolving the name)
// closes DNS rebinding between the check and the connection.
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
			return dialer.DialContext(ctx, network, addr)
		}
		if isBlockedMarketplaceHost(host, allowLoopback) {
			return nil, ErrMarketplaceBlocked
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
	transport.DialContext = marketplaceDialContext(allowLoopback)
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

func (s *Service) loadMarketplacesLocked() []MarketplaceSource {
	raw, err := os.ReadFile(s.marketplacesPath())
	if err != nil {
		return []MarketplaceSource{}
	}
	var store persistedMarketplaces
	if err := json.Unmarshal(raw, &store); err != nil {
		return []MarketplaceSource{}
	}
	out := make([]MarketplaceSource, 0, len(store.Sources))
	for i := range store.Sources {
		src := store.Sources[i]
		if sanitizeMarketplaceSource(&src) {
			out = append(out, src)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) saveMarketplacesLocked(sources []MarketplaceSource) error {
	sort.Slice(sources, func(i, j int) bool { return sources[i].ID < sources[j].ID })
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
func (s *Service) SaveMarketplaceSource(input MarketplaceSource) (MarketplaceSource, error) {
	input.UpdatedAt = time.Now().UnixMilli()
	if !sanitizeMarketplaceSource(&input) {
		return MarketplaceSource{}, ErrInvalidMarketplace
	}

	s.mu.Lock()
	defer s.mu.Unlock()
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

func fetchSourceCatalog(ctx context.Context, src MarketplaceSource) ([]MarketplaceCatalogEntry, error) {
	if isBlockedMarketplaceURL(src.URL, src.AllowLoopback) {
		return nil, ErrMarketplaceBlocked
	}
	client := newMarketplaceHTTPClient(src.AllowLoopback, 8*time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return decodeCatalogPayload(body, src.ID, src.AllowLoopback), nil
}

// MarketplaceCatalog concurrently fetches catalog entries across all enabled marketplace sources.
func (s *Service) MarketplaceCatalog(ctx context.Context) (MarketplaceCatalogResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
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
					status: MarketplaceSourceStatus{ID: sCfg.ID, OK: false, Error: err.Error()},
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
	var wrapped struct {
		Plugins []MarketplaceCatalogEntry `json:"plugins"`
	}
	var list []MarketplaceCatalogEntry
	if err := json.Unmarshal(body, &wrapped); err == nil && len(wrapped.Plugins) > 0 {
		list = wrapped.Plugins
	} else if err := json.Unmarshal(body, &list); err != nil {
		return nil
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
		item.Sha256 = sha
		item.SourceID = sourceID
		out = append(out, item)
	}
	return out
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

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, matched.DownloadURL, nil)
	if err != nil {
		return InstalledPlugin{}, err
	}
	client := newMarketplaceHTTPClient(targetSrc.AllowLoopback, 30*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrMarketplaceBlocked) || strings.Contains(err.Error(), ErrMarketplaceBlocked.Error()) {
			return InstalledPlugin{}, ErrMarketplaceBlocked
		}
		return InstalledPlugin{}, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return InstalledPlugin{}, fmt.Errorf("marketplace download HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxZipBytes+1))
	if err != nil {
		return InstalledPlugin{}, err
	}
	if len(raw) > MaxZipBytes {
		return InstalledPlugin{}, ErrTooLarge
	}

	sum := sha256.Sum256(raw)
	actual := hex.EncodeToString(sum[:])
	if actual != expected {
		return InstalledPlugin{}, ErrChecksumMismatch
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

	return s.InstallData(raw)
}
