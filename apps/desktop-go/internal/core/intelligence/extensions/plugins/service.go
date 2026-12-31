package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/downloadmirror"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
)

type Service struct {
	d       Deps
	mu      sync.Mutex
	state   stateFile
	cache   *catalogCacheFile
	bundles map[string]BundlePayload
}

func New(d Deps) *Service {
	if d.CatalogURL == "" {
		if envURL := strings.TrimSpace(os.Getenv(CatalogURLEnv)); envURL != "" {
			d.CatalogURL = envURL
		} else {
			d.CatalogURL = downloadmirror.PreferredURL(DefaultCatalogURL)
		}
	}
	if d.RawBaseURL == "" {
		d.RawBaseURL = RawGitHubBaseURL
	}
	s := &Service{
		d:       d,
		bundles: map[string]BundlePayload{},
	}
	_ = os.MkdirAll(s.installedDir(), 0o755)
	s.loadState()
	s.loadCache()
	s.loadInstalledBundles()
	s.syncRuntimeLocked()
	return s
}

func (s *Service) SetOnChange(fn func()) {
	s.mu.Lock()
	s.d.OnChange = fn
	s.mu.Unlock()
}

func (s *Service) emitChanged() {
	s.mu.Lock()
	fn := s.d.OnChange
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (s *Service) statePath() string     { return filepath.Join(s.d.Root, "state.json") }
func (s *Service) cachePath() string     { return filepath.Join(s.d.Root, "catalog-cache.json") }
func (s *Service) installedDir() string  { return filepath.Join(s.d.Root, "installed") }
func (s *Service) pluginDir(id string) string {
	return filepath.Join(s.installedDir(), id)
}

func (s *Service) lang() string {
	if s.d.Locale != nil {
		l := strings.ToLower(s.d.Locale())
		if strings.HasPrefix(l, "en") {
			return "en"
		}
	}
	return "zh"
}

func (s *Service) httpClient() *http.Client {
	if s.d.Client != nil {
		return s.d.Client
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, portStr, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if !gwnet.IsPrivateHost(host) || gwnet.IsFakeIp(host) {
			portNum, _ := strconv.Atoi(portStr)
			if portNum == 0 {
				portNum = 443
			}
			if conn, usedProxy, perr := gwnet.DialThroughActiveProxy(ctx, dialer, "https", host, portNum); usedProxy {
				return conn, perr
			}
		}
		return dialer.DialContext(ctx, network, addr)
	}
	return &http.Client{Timeout: 20 * time.Second, Transport: transport}
}

func (s *Service) logWarn(msg string, kv ...any) {
	if s.d.Logger != nil {
		s.d.Logger.Warn(msg, kv...)
	}
}

func (s *Service) loadState() {
	s.state = stateFile{Version: 1, Installed: map[string]*InstalledRecord{}}
	b, err := os.ReadFile(s.statePath())
	if err != nil {
		return
	}
	var loaded stateFile
	if json.Unmarshal(b, &loaded) != nil {
		return
	}
	if loaded.Installed == nil {
		loaded.Installed = map[string]*InstalledRecord{}
	}
	s.state = loaded
}

func (s *Service) saveStateLocked() error {
	b, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.statePath(), append(b, '\n'))
}

func (s *Service) loadCache() {
	b, err := os.ReadFile(s.cachePath())
	if err != nil {
		return
	}
	var c catalogCacheFile
	if json.Unmarshal(b, &c) == nil && c.SchemaVersion == 1 {
		s.cache = &c
	}
}

func (s *Service) saveCacheLocked() error {
	if s.cache == nil {
		return nil
	}
	b, err := json.MarshalIndent(s.cache, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.cachePath(), append(b, '\n'))
}

func (s *Service) loadInstalledBundles() {
	for id, rec := range s.state.Installed {
		if rec == nil || !pluginIDRe.MatchString(id) || reservedProviderIDs[id] {
			delete(s.state.Installed, id)
			continue
		}
		b, err := s.readBundleFromDir(s.pluginDir(id), rec)
		if err != nil {
			s.logWarn("plugins: skip invalid installed plugin", "id", id, "err", err)
			continue
		}
		s.bundles[id] = b
	}
}

func (s *Service) readBundleFromDir(dir string, rec *InstalledRecord) (BundlePayload, error) {
	mb, err := os.ReadFile(filepath.Join(dir, "nomi-plugin.json"))
	if err != nil {
		return BundlePayload{}, err
	}
	var m Manifest
	if err := json.Unmarshal(mb, &m); err != nil {
		return BundlePayload{}, err
	}
	svg := ""
	mono := true
	if m.Icon != nil && m.Icon.File != "" {
		if m.Icon.Mono != nil {
			mono = *m.Icon.Mono
		}
		iconPath := filepath.Join(dir, m.Icon.File)
		if info, err := os.Lstat(iconPath); err == nil && info.Mode()&os.ModeSymlink == 0 {
			if ib, err := os.ReadFile(iconPath); err == nil {
				svg = string(ib)
			}
		}
	}
	if err := ValidateManifest(m, svg); err != nil {
		return BundlePayload{}, err
	}
	tier := rec.Tier
	if tier == "" {
		tier = "community"
	}
	return BundlePayload{
		SchemaVersion: 1,
		ID:            m.ID,
		Kind:          m.Kind,
		Tier:          tier,
		Repo:          rec.Repo,
		Commit:        rec.Commit,
		Version:       m.Version,
		Name:          m.Name,
		Description:   m.Description,
		Locales:       m.Locales,
		Author:        m.Author,
		License:       m.License,
		Homepage:      m.Homepage,
		IconSvg:       svg,
		IconMono:      mono,
		BundleSha256:  rec.BundleSha256,
		Manifest:      m,
	}, nil
}

func (s *Service) mergedCatalogLocked() ([]CatalogEntry, int64) {
	byID := map[string]CatalogEntry{}
	order := []string{}
	put := func(e CatalogEntry) {
		if _, ok := byID[e.ID]; !ok {
			order = append(order, e.ID)
		}
		byID[e.ID] = e
	}
	for _, seed := range SeedPlugins() {
		mono := seed.IconMono
		put(CatalogEntry{
			SchemaVersion: 1,
			ID:            seed.ID,
			Kind:          seed.Kind,
			Tier:          seed.Tier,
			Repo:          seed.Repo,
			Commit:        seed.Commit,
			Path:          seed.Path,
			Version:       seed.Version,
			Name:          seed.Name,
			Description:   seed.Description,
			Locales:       seed.Locales,
			Author:        seed.Author,
			License:       seed.License,
			Homepage:      seed.Homepage,
			IconSvg:       seed.IconSvg,
			IconMono:      &mono,
			BundleSha256:  seed.BundleSha256,
		})
	}
	var fetchedAt int64
	if s.cache != nil {
		fetchedAt = s.cache.FetchedAt
		for _, e := range s.cache.Plugins {
			put(e)
		}
	}
	sort.Strings(order)
	out := make([]CatalogEntry, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out, fetchedAt
}

func localizedCopy(locales map[string]LocaleCopy, lang, fallbackName, fallbackDesc string) (name, desc, hint string) {
	name, desc = fallbackName, fallbackDesc
	if locales == nil {
		return
	}
	if lc, ok := locales[lang]; ok {
		if lc.Name != "" {
			name = lc.Name
		}
		if lc.Description != "" {
			desc = lc.Description
		}
		hint = lc.Hint
		return
	}
	if lc, ok := locales["en"]; ok {
		if lc.Name != "" {
			name = lc.Name
		}
		if lc.Description != "" {
			desc = lc.Description
		}
		hint = lc.Hint
	}
	return
}

func (s *Service) toItemViewLocked(e CatalogEntry, rec *InstalledRecord, lang string) CatalogItemView {
	name, desc, hint := localizedCopy(e.Locales, lang, e.Name, e.Description)
	mono := true
	if e.IconMono != nil {
		mono = *e.IconMono
	}
	item := CatalogItemView{
		ID:          e.ID,
		Kind:        e.Kind,
		Tier:        e.Tier,
		Source:      "marketplace",
		Name:        name,
		Description: desc,
		Hint:        hint,
		Version:     e.Version,
		Author:      e.Author,
		License:     e.License,
		Homepage:    e.Homepage,
		Repo:        e.Repo,
		Commit:      e.Commit,
		IconSvg:     e.IconSvg,
		IconMono:    mono,
	}
	if rec != nil {
		item.Installed = true
		item.Enabled = rec.Enabled
		item.InstalledVersion = rec.Version
		item.Source = rec.Source
		if rec.Source == "marketplace" {
			if (e.BundleSha256 != "" && rec.BundleSha256 != "" && e.BundleSha256 != rec.BundleSha256) ||
				(e.Version != "" && rec.Version != "" && e.Version != rec.Version) {
				item.UpdateAvailable = true
			}
		}
	}
	return item
}

// Catalog 返回合并后的市场目录与本地已安装插件状态。
func (s *Service) Catalog() CatalogStateView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.catalogLocked()
}

func (s *Service) catalogLocked() CatalogStateView {
	lang := s.lang()
	entries, fetchedAt := s.mergedCatalogLocked()
	items := make([]CatalogItemView, 0, len(entries)+len(s.state.Installed))
	seen := map[string]bool{}
	for _, e := range entries {
		seen[e.ID] = true
		items = append(items, s.toItemViewLocked(e, s.state.Installed[e.ID], lang))
	}
	// 追加仅本地导入、不在远端目录中的插件
	var extraIDs []string
	for id := range s.state.Installed {
		if !seen[id] {
			extraIDs = append(extraIDs, id)
		}
	}
	sort.Strings(extraIDs)
	for _, id := range extraIDs {
		rec := s.state.Installed[id]
		b, ok := s.bundles[id]
		if !ok {
			continue
		}
		mono := b.IconMono
		e := CatalogEntry{
			ID:          b.ID,
			Kind:        b.Kind,
			Tier:        rec.Tier,
			Version:     b.Version,
			Name:        b.Name,
			Description: b.Description,
			Locales:     b.Locales,
			Author:      b.Author,
			License:     b.License,
			Homepage:    b.Homepage,
			IconSvg:     b.IconSvg,
			IconMono:    &mono,
		}
		items = append(items, s.toItemViewLocked(e, rec, lang))
	}
	return CatalogStateView{Items: items, FetchedAt: fetchedAt, Catalog: s.d.CatalogURL}
}

// RefreshCatalog 拉取并校验最新市场目录索引。
func (s *Service) RefreshCatalog(ctx context.Context) (CatalogStateView, error) {
	s.mu.Lock()
	rawURL := s.d.CatalogURL
	etag := ""
	if s.cache != nil {
		etag = s.cache.ETag
	}
	client := s.httpClient()
	s.mu.Unlock()

	candidates := downloadmirror.Candidates(rawURL)
	if len(candidates) == 0 {
		return CatalogStateView{}, errors.New("catalogUrl: empty URL")
	}

	var valid []CatalogEntry
	var respETag string
	var lastErr error
	notModified := false

	for i, candidate := range candidates {
		isLast := i == len(candidates)-1
		if err := validatePublicHTTPS(candidate, "catalogUrl"); err != nil {
			lastErr = err
			if !isLast {
				s.logWarn("plugins: catalog mirror rejected, trying fallback", "url", candidate, "err", err)
			}
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, candidate, nil)
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Accept", "application/json")
		if i == 0 && etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		res, err := client.Do(req)
		if err != nil {
			lastErr = err
			if !isLast {
				s.logWarn("plugins: catalog mirror failed, trying fallback", "url", candidate, "err", err)
			}
			continue
		}
		if res.StatusCode == http.StatusNotModified {
			_ = res.Body.Close()
			notModified = true
			lastErr = nil
			break
		}
		if res.StatusCode != http.StatusOK {
			_ = res.Body.Close()
			lastErr = fmt.Errorf("catalog HTTP %d", res.StatusCode)
			if !isLast {
				s.logWarn("plugins: catalog mirror returned error, trying fallback", "url", candidate, "status", res.StatusCode)
			}
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(res.Body, maxCatalogBytes+1))
		_ = res.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if !isLast {
				s.logWarn("plugins: catalog mirror read failed, trying fallback", "url", candidate, "err", readErr)
			}
			continue
		}
		if len(body) > maxCatalogBytes {
			lastErr = errors.New("catalog exceeds size limit")
			if !isLast {
				s.logWarn("plugins: catalog mirror exceeded size limit, trying fallback", "url", candidate)
			}
			continue
		}
		var parsed struct {
			SchemaVersion int            `json:"schemaVersion"`
			Plugins       []CatalogEntry `json:"plugins"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil || parsed.SchemaVersion != 1 {
			lastErr = errors.New("catalog: invalid schema")
			if !isLast {
				s.logWarn("plugins: catalog mirror returned invalid schema, trying fallback", "url", candidate)
			}
			continue
		}
		valid = make([]CatalogEntry, 0, len(parsed.Plugins))
		for _, entry := range parsed.Plugins {
			if err := validateCatalogEntry(entry); err != nil {
				s.logWarn("plugins: skip invalid remote catalog entry", "id", entry.ID, "err", err)
				continue
			}
			if entry.IconSvg != "" {
				if err := ValidateSVG(entry.IconSvg); err != nil {
					s.logWarn("plugins: strip invalid svg from catalog entry", "id", entry.ID, "err", err)
					entry.IconSvg = ""
				}
			}
			valid = append(valid, entry)
		}
		respETag = res.Header.Get("ETag")
		lastErr = nil
		break
	}
	if lastErr != nil {
		return CatalogStateView{}, lastErr
	}
	if notModified {
		s.mu.Lock()
		if s.cache != nil {
			s.cache.FetchedAt = time.Now().UnixMilli()
			_ = s.saveCacheLocked()
		}
		st := s.catalogLocked()
		s.mu.Unlock()
		return st, nil
	}

	s.mu.Lock()
	s.cache = &catalogCacheFile{
		SchemaVersion: 1,
		FetchedAt:     time.Now().UnixMilli(),
		ETag:          respETag,
		Plugins:       valid,
	}
	_ = s.saveCacheLocked()
	st := s.catalogLocked()
	s.mu.Unlock()
	s.emitChanged()
	return st, nil
}
