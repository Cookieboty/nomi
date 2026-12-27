package plugins

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

const (
	marketplaceCacheFileName = "marketplace-cache.json"
	marketplaceCacheTTL      = 30 * time.Minute
)

type persistedMarketplaceCache struct {
	UpdatedAt int64                    `json:"updatedAt"`
	Result    MarketplaceCatalogResult `json:"result"`
}

func (s *Service) marketplaceCachePath() string {
	return filepath.Join(s.root, marketplaceCacheFileName)
}

// SetCatalogChangeHook registers a callback invoked whenever a fresh catalog snapshot is fetched.
func (s *Service) SetCatalogChangeHook(fn func(MarketplaceCatalogResult)) {
	if s == nil {
		return
	}
	s.catalogMu.Lock()
	s.onCatalogChange = fn
	s.catalogMu.Unlock()
}

func (s *Service) loadCatalogCacheLocked() (*MarketplaceCatalogResult, time.Time) {
	if s.catalogCache != nil {
		return cloneCatalogResult(s.catalogCache), s.catalogCachedAt
	}
	raw, err := os.ReadFile(s.marketplaceCachePath())
	if err != nil {
		return nil, time.Time{}
	}
	var disk persistedMarketplaceCache
	if err := json.Unmarshal(raw, &disk); err != nil {
		return nil, time.Time{}
	}
	if disk.Result.Entries == nil {
		disk.Result.Entries = make([]MarketplaceCatalogEntry, 0)
	}
	if disk.Result.Sources == nil {
		disk.Result.Sources = make([]MarketplaceSourceStatus, 0)
	}
	s.catalogCache = cloneCatalogResult(&disk.Result)
	if disk.UpdatedAt > 0 {
		s.catalogCachedAt = time.UnixMilli(disk.UpdatedAt)
	}
	return cloneCatalogResult(s.catalogCache), s.catalogCachedAt
}

func (s *Service) saveCatalogCacheLocked(res MarketplaceCatalogResult, now time.Time) {
	cp := cloneCatalogResult(&res)
	s.catalogCache = cp
	s.catalogCachedAt = now
	data, err := json.MarshalIndent(persistedMarketplaceCache{
		UpdatedAt: now.UnixMilli(),
		Result:    *cp,
	}, "", "  ")
	if err == nil {
		_ = utils.WritePrivateFileAtomic(s.marketplaceCachePath(), data)
	}
}

func cloneCatalogResult(in *MarketplaceCatalogResult) *MarketplaceCatalogResult {
	if in == nil {
		return &MarketplaceCatalogResult{
			Entries: make([]MarketplaceCatalogEntry, 0),
			Sources: make([]MarketplaceSourceStatus, 0),
		}
	}
	out := &MarketplaceCatalogResult{
		Entries: make([]MarketplaceCatalogEntry, len(in.Entries)),
		Sources: make([]MarketplaceSourceStatus, len(in.Sources)),
	}
	copy(out.Entries, in.Entries)
	copy(out.Sources, in.Sources)
	return out
}

// MarketplaceCatalogCached returns cached catalog entries if fresh (and !forceRefresh);
// otherwise fetches all enabled sources, updates the cache, and notifies listeners.
func (s *Service) MarketplaceCatalogCached(ctx context.Context, forceRefresh bool) (MarketplaceCatalogResult, error) {
	s.catalogMu.Lock()
	cached, cachedAt := s.loadCatalogCacheLocked()
	s.catalogMu.Unlock()

	if !forceRefresh && cached != nil && len(cached.Entries) > 0 && time.Since(cachedAt) < marketplaceCacheTTL {
		return *cached, nil
	}

	fresh, err := s.MarketplaceCatalog(ctx)
	if err != nil {
		if cached != nil {
			return *cached, nil
		}
		return fresh, err
	}

	anyOK := false
	for _, st := range fresh.Sources {
		if st.OK {
			anyOK = true
			break
		}
	}
	if !anyOK && cached != nil && len(cached.Entries) > 0 {
		// Preserve last-known-good entries while surfacing per-source error diagnostics.
		merged := MarketplaceCatalogResult{
			Entries: cached.Entries,
			Sources: fresh.Sources,
		}
		return merged, nil
	}

	now := time.Now()
	s.catalogMu.Lock()
	s.saveCatalogCacheLocked(fresh, now)
	hook := s.onCatalogChange
	s.catalogMu.Unlock()

	if hook != nil {
		hook(*cloneCatalogResult(&fresh))
	}
	return fresh, nil
}

// PrefetchMarketplaceCatalogAsync fetches enabled marketplace catalogs in the background.
func (s *Service) PrefetchMarketplaceCatalogAsync(ctx context.Context) {
	if s == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		_, _ = s.MarketplaceCatalogCached(ctx, true)
	}()
}

// DownloadMarketplaceArchive fetches a verified archive (SSRF guard + SHA-256) without installing it,
// returning the raw bytes and suggested filename (useful for saving starter templates to disk).
func (s *Service) DownloadMarketplaceArchive(
	ctx context.Context,
	sourceID string,
	pluginID string,
	version string,
) ([]byte, string, error) {
	normSource := strings.ToLower(strings.TrimSpace(sourceID))
	normPlugin := strings.TrimSpace(pluginID)
	normVersion := strings.TrimSpace(version)
	if normSource == "" || !IsValidID(normPlugin) {
		return nil, "", ErrInvalidMarketplace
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
		return nil, "", ErrNotFound
	}

	catalogEntries, err := fetchSourceCatalog(ctx, *targetSrc)
	if err != nil {
		return nil, "", err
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
		return nil, "", ErrNotFound
	}
	if isBlockedMarketplaceURL(matched.DownloadURL, targetSrc.AllowLoopback) {
		return nil, "", ErrMarketplaceBlocked
	}
	expected := strings.ToLower(strings.TrimSpace(matched.Sha256))
	if !isHexSha256(expected) {
		return nil, "", ErrChecksumRequired
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, matched.DownloadURL, nil)
	if err != nil {
		return nil, "", err
	}
	client := newMarketplaceHTTPClient(targetSrc.AllowLoopback, 30*time.Second)
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrMarketplaceBlocked) || strings.Contains(err.Error(), ErrMarketplaceBlocked.Error()) {
			return nil, "", ErrMarketplaceBlocked
		}
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("marketplace download HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxZipBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(raw) > MaxZipBytes {
		return nil, "", ErrTooLarge
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != expected {
		return nil, "", ErrChecksumMismatch
	}
	if !bytes.HasPrefix(raw, []byte("PK\x03\x04")) {
		return nil, "", fmt.Errorf("%w: downloaded archive is not a zip", ErrInvalid)
	}
	ext := PackExt
	if matched.TemplateFormat == "starter-zip" {
		ext = ".zip"
	}
	fileName := matched.ID
	if matched.Version != "" {
		fileName += "-" + matched.Version
	}
	return raw, fileName + ext, nil
}
