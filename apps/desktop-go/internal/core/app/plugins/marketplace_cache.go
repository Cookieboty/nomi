package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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
