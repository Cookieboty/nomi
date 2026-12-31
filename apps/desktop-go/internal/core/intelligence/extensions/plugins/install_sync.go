package plugins

import (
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
	"sort"
	"strings"
	"time"

	aiproviders "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/downloadmirror"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/config"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	gwproviders "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/providers"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *Service) downloadVerified(ctx context.Context, rawURL, expectedSha string, maxBytes int64) ([]byte, error) {
	candidates := downloadmirror.Candidates(rawURL)
	if len(candidates) == 0 {
		return nil, errors.New("url: empty download URL")
	}
	var lastErr error
	for i, candidate := range candidates {
		isLast := i == len(candidates)-1
		if err := validatePublicHTTPS(candidate, "url"); err != nil {
			lastErr = err
			if !isLast {
				s.logWarn("plugins: download mirror rejected, trying fallback", "url", candidate, "err", err)
			}
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, candidate, nil)
		if err != nil {
			lastErr = err
			continue
		}
		res, err := s.httpClient().Do(req)
		if err != nil {
			lastErr = err
			if !isLast {
				s.logWarn("plugins: download mirror failed, trying fallback", "url", candidate, "err", err)
			}
			continue
		}
		if res.StatusCode != http.StatusOK {
			_ = res.Body.Close()
			lastErr = fmt.Errorf("download HTTP %d", res.StatusCode)
			if !isLast {
				s.logWarn("plugins: download mirror returned error, trying fallback", "url", candidate, "status", res.StatusCode)
			}
			continue
		}
		b, readErr := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
		_ = res.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if !isLast {
				s.logWarn("plugins: download mirror read failed, trying fallback", "url", candidate, "err", readErr)
			}
			continue
		}
		if int64(len(b)) > maxBytes {
			lastErr = errors.New("downloaded plugin payload exceeds size limit")
			if !isLast {
				s.logWarn("plugins: download mirror payload exceeded limit, trying fallback", "url", candidate)
			}
			continue
		}
		if expectedSha != "" && sha256Hex(b) != expectedSha {
			lastErr = errors.New("plugin sha256 checksum mismatch")
			if !isLast {
				s.logWarn("plugins: download mirror checksum mismatch, trying fallback", "url", candidate)
			}
			continue
		}
		return b, nil
	}
	return nil, lastErr
}

func (s *Service) fetchBundle(ctx context.Context, entry CatalogEntry) (BundlePayload, error) {
	for _, seed := range SeedPlugins() {
		if seed.ID == entry.ID && (entry.BundleURL == "" || entry.BundleSha256 == seed.BundleSha256) {
			return seed, nil
		}
	}
	if entry.BundleURL != "" {
		if !sha256Re.MatchString(entry.BundleSha256) {
			return BundlePayload{}, errors.New("plugin catalog entry missing bundleSha256")
		}
		raw, err := s.downloadVerified(ctx, entry.BundleURL, entry.BundleSha256, maxBundleBytes)
		if err != nil {
			return BundlePayload{}, err
		}
		var b BundlePayload
		if err := json.Unmarshal(raw, &b); err != nil {
			return BundlePayload{}, err
		}
		b.BundleSha256 = entry.BundleSha256
		return b, nil
	}

	if !repoRe.MatchString(entry.Repo) || !commitSHARe.MatchString(entry.Commit) {
		return BundlePayload{}, errors.New("plugin catalog entry missing pinned 40-char commit SHA")
	}
	sub := strings.Trim(entry.Path, "/")
	if sub == "." {
		sub = ""
	}
	rawURL := func(rel string) string {
		base := strings.TrimRight(s.d.RawBaseURL, "/") + "/" + entry.Repo + "/" + entry.Commit
		if sub != "" {
			return base + "/" + sub + "/" + rel
		}
		return base + "/" + rel
	}
	manifestSha := entry.Sha256["nomi-plugin.json"]
	if !sha256Re.MatchString(manifestSha) {
		return BundlePayload{}, errors.New("plugin catalog entry missing manifest sha256")
	}
	mb, err := s.downloadVerified(ctx, rawURL("nomi-plugin.json"), manifestSha, maxPluginFileLen)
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
		iconSha := entry.Sha256[m.Icon.File]
		if !sha256Re.MatchString(iconSha) {
			return BundlePayload{}, fmt.Errorf("plugin catalog entry missing sha256 for %s", m.Icon.File)
		}
		ib, err := s.downloadVerified(ctx, rawURL(m.Icon.File), iconSha, maxPluginFileLen)
		if err != nil {
			return BundlePayload{}, err
		}
		svg = string(ib)
	}
	return BundlePayload{
		SchemaVersion: 1,
		ID:            entry.ID,
		Kind:          entry.Kind,
		Tier:          entry.Tier,
		Repo:          entry.Repo,
		Commit:        entry.Commit,
		Path:          entry.Path,
		Version:       m.Version,
		Name:          m.Name,
		Description:   m.Description,
		Locales:       m.Locales,
		Author:        m.Author,
		License:       m.License,
		Homepage:      m.Homepage,
		IconSvg:       svg,
		IconMono:      mono,
		BundleSha256:  entry.BundleSha256,
		Manifest:      m,
	}, nil
}

func (s *Service) writeBundleToDisk(b BundlePayload) error {
	dir := s.pluginDir(b.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	mb, err := json.MarshalIndent(b.Manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := utils.WritePrivateFileAtomic(filepath.Join(dir, "nomi-plugin.json"), append(mb, '\n')); err != nil {
		return err
	}
	if b.Manifest.Icon != nil && b.Manifest.Icon.File != "" && b.IconSvg != "" {
		if err := utils.WritePrivateFileAtomic(filepath.Join(dir, b.Manifest.Icon.File), []byte(b.IconSvg)); err != nil {
			return err
		}
	}
	return nil
}

// Install 安装或更新市场中的插件，校验 manifest 与 SHA256 后立即生效。
func (s *Service) Install(ctx context.Context, id string) (CatalogItemView, error) {
	s.mu.Lock()
	entries, _ := s.mergedCatalogLocked()
	var target *CatalogEntry
	for i := range entries {
		if entries[i].ID == id {
			e := entries[i]
			target = &e
			break
		}
	}
	s.mu.Unlock()
	if target == nil {
		return CatalogItemView{}, fmt.Errorf("plugin %q not found in catalog", id)
	}

	b, err := s.fetchBundle(ctx, *target)
	if err != nil {
		return CatalogItemView{}, err
	}
	if b.ID != target.ID || b.Manifest.ID != target.ID {
		return CatalogItemView{}, fmt.Errorf("plugin manifest id %q does not match %q", b.Manifest.ID, target.ID)
	}
	if err := ValidateManifest(b.Manifest, b.IconSvg); err != nil {
		return CatalogItemView{}, err
	}

	s.mu.Lock()
	if err := s.writeBundleToDisk(b); err != nil {
		s.mu.Unlock()
		return CatalogItemView{}, err
	}
	now := time.Now().UnixMilli()
	installedAt := now
	if prev := s.state.Installed[id]; prev != nil && prev.InstalledAt > 0 {
		installedAt = prev.InstalledAt
	}
	rec := &InstalledRecord{
		ID:           id,
		Kind:         b.Kind,
		Tier:         target.Tier,
		Source:       "marketplace",
		Repo:         target.Repo,
		Commit:       target.Commit,
		Version:      b.Version,
		Enabled:      true,
		BundleSha256: b.BundleSha256,
		InstalledAt:  installedAt,
		UpdatedAt:    now,
	}
	s.state.Installed[id] = rec
	s.bundles[id] = b
	_ = s.saveStateLocked()
	s.syncRuntimeLocked()
	view := s.toItemViewLocked(*target, rec, s.lang())
	s.mu.Unlock()
	s.emitChanged()
	return view, nil
}

// ImportLocal 弹出文件夹选择框并加载本地插件目录供开发者测试。
func (s *Service) ImportLocal(ctx context.Context) (*CatalogItemView, error) {
	if s.d.PickFolder == nil {
		return nil, errors.New("folder picker is not available")
	}
	dir := s.d.PickFolder("Choose plugin folder (nomi-plugin.json)")
	if strings.TrimSpace(dir) == "" {
		return nil, nil
	}
	item, err := s.ImportDir(dir)
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// ImportDir 从指定本地目录读取、校验并加载插件。
func (s *Service) ImportDir(src string) (CatalogItemView, error) {
	absDir, err := filepath.Abs(src)
	if err != nil {
		return CatalogItemView{}, err
	}
	mb, err := os.ReadFile(filepath.Join(absDir, "nomi-plugin.json"))
	if err != nil {
		return CatalogItemView{}, fmt.Errorf("nomi-plugin.json: %w", err)
	}
	if int64(len(mb)) > maxPluginFileLen {
		return CatalogItemView{}, errors.New("nomi-plugin.json exceeds size limit")
	}
	var m Manifest
	if err := json.Unmarshal(mb, &m); err != nil {
		return CatalogItemView{}, err
	}
	svg := ""
	mono := true
	if m.Icon != nil && m.Icon.File != "" {
		if m.Icon.Mono != nil {
			mono = *m.Icon.Mono
		}
		if !iconFileRe.MatchString(m.Icon.File) {
			return CatalogItemView{}, fmt.Errorf("invalid icon.file %q", m.Icon.File)
		}
		iconPath := filepath.Join(absDir, m.Icon.File)
		info, lerr := os.Lstat(iconPath)
		if lerr != nil || info.Mode()&os.ModeSymlink != 0 {
			return CatalogItemView{}, fmt.Errorf("icon file %q unavailable or is a symlink", m.Icon.File)
		}
		ib, rerr := os.ReadFile(iconPath)
		if rerr != nil {
			return CatalogItemView{}, rerr
		}
		svg = string(ib)
	}
	if err := ValidateManifest(m, svg); err != nil {
		return CatalogItemView{}, err
	}

	b := BundlePayload{
		SchemaVersion: 1,
		ID:            m.ID,
		Kind:          m.Kind,
		Tier:          "local",
		Version:       m.Version,
		Name:          m.Name,
		Description:   m.Description,
		Locales:       m.Locales,
		Author:        m.Author,
		License:       m.License,
		Homepage:      m.Homepage,
		IconSvg:       svg,
		IconMono:      mono,
		Manifest:      m,
	}

	s.mu.Lock()
	if err := s.writeBundleToDisk(b); err != nil {
		s.mu.Unlock()
		return CatalogItemView{}, err
	}
	now := time.Now().UnixMilli()
	rec := &InstalledRecord{
		ID:          m.ID,
		Kind:        m.Kind,
		Tier:        "local",
		Source:      "local",
		Version:     m.Version,
		Enabled:     true,
		InstalledAt: now,
		UpdatedAt:   now,
	}
	s.state.Installed[m.ID] = rec
	s.bundles[m.ID] = b
	_ = s.saveStateLocked()
	s.syncRuntimeLocked()
	entry := CatalogEntry{
		ID:          b.ID,
		Kind:        b.Kind,
		Tier:        "local",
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
	view := s.toItemViewLocked(entry, rec, s.lang())
	s.mu.Unlock()
	s.emitChanged()
	return view, nil
}

// Toggle 启用或停用已安装的插件。
func (s *Service) Toggle(id string, enabled bool) (bool, error) {
	s.mu.Lock()
	rec := s.state.Installed[id]
	if rec == nil {
		s.mu.Unlock()
		return false, fmt.Errorf("plugin %q is not installed", id)
	}
	rec.Enabled = enabled
	rec.UpdatedAt = time.Now().UnixMilli()
	_ = s.saveStateLocked()
	s.syncRuntimeLocked()
	s.mu.Unlock()
	s.emitChanged()
	return true, nil
}

// Uninstall 卸载插件并注销对应运行时预设与网关规格。
func (s *Service) Uninstall(id string) (bool, error) {
	s.mu.Lock()
	if s.state.Installed[id] == nil {
		s.mu.Unlock()
		return false, nil
	}
	delete(s.state.Installed, id)
	delete(s.bundles, id)
	_ = os.RemoveAll(s.pluginDir(id))
	gwproviders.UnregisterProviderSpec("plugin:" + id)
	_ = s.saveStateLocked()
	s.syncRuntimeLocked()
	s.mu.Unlock()
	s.emitChanged()
	return true, nil
}

func (s *Service) syncRuntimeLocked() {
	lang := s.lang()
	ids := make([]string, 0, len(s.state.Installed))
	for id := range s.state.Installed {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	presets := make([]*u.Obj, 0, len(ids))
	for _, id := range ids {
		rec := s.state.Installed[id]
		b, ok := s.bundles[id]
		if reservedProviderIDs[id] || rec == nil || !ok || !rec.Enabled {
			gwproviders.UnregisterProviderSpec("plugin:" + id)
			continue
		}
		presets = append(presets, bundleToPresetObj(b, lang))
		if spec := bundleToGatewaySpec(b); spec != nil {
			gwproviders.RegisterProviderSpec(spec)
		} else {
			gwproviders.UnregisterProviderSpec("plugin:" + id)
		}
	}
	aiproviders.SetPluginPresets(presets)

	// 同步付费赞助扩展位网关 Spec（若有声明 hosts/quirks/response）
	for _, sp := range aiproviders.SponsoredPresets() {
		if spec := presetObjToGatewaySpec(sp); spec != nil {
			gwproviders.RegisterProviderSpec(spec)
		}
	}
}

// MigrateLegacyProviders 自动为升级的老用户激活其已配置过的首批市场插件。
func (s *Service) MigrateLegacyProviders(storedProviders []any) bool {
	s.mu.Lock()
	if s.state.MigratedLegacyPresets {
		s.mu.Unlock()
		return false
	}
	seeds := SeedPlugins()
	seedByID := map[string]BundlePayload{}
	hostToSeed := map[string]string{}
	for _, sd := range seeds {
		seedByID[sd.ID] = sd
		if sd.Manifest.Provider != nil {
			for _, h := range sd.Manifest.Provider.Hosts {
				hostToSeed[strings.ToLower(h)] = sd.ID
			}
		}
	}

	needed := map[string]bool{}
	for _, raw := range storedProviders {
		p, ok := raw.(*u.Obj)
		if !ok || p == nil {
			continue
		}
		if pid, _ := p.Get("presetId").(string); pid != "" {
			if _, ok := seedByID[pid]; ok {
				needed[pid] = true
			}
		}
		if urls, ok := p.Get("urls").(*u.Obj); ok && urls != nil {
			for _, k := range urls.Keys() {
				if rawURL, _ := urls.Get(k).(string); rawURL != "" {
					if pu, err := gwnet.ParseURL(rawURL); err == nil && pu != nil {
						host := strings.ToLower(pu.Hostname())
						for h, sid := range hostToSeed {
							if host == h || strings.HasSuffix(host, "."+h) {
								needed[sid] = true
							}
						}
					}
				}
			}
		}
	}

	activated := false
	now := time.Now().UnixMilli()
	for id := range needed {
		if s.state.Installed[id] != nil {
			continue
		}
		b := seedByID[id]
		if err := s.writeBundleToDisk(b); err != nil {
			s.logWarn("plugins: migrate legacy seed failed", "id", id, "err", err)
			continue
		}
		s.state.Installed[id] = &InstalledRecord{
			ID:           id,
			Kind:         b.Kind,
			Tier:         b.Tier,
			Source:       "marketplace",
			Repo:         b.Repo,
			Commit:       b.Commit,
			Version:      b.Version,
			Enabled:      true,
			BundleSha256: b.BundleSha256,
			InstalledAt:  now,
			UpdatedAt:    now,
		}
		s.bundles[id] = b
		activated = true
	}
	s.state.MigratedLegacyPresets = true
	_ = s.saveStateLocked()
	if activated {
		s.syncRuntimeLocked()
	}
	s.mu.Unlock()
	if activated {
		s.emitChanged()
	}
	return activated
}

func bundleToPresetObj(b BundlePayload, lang string) *u.Obj {
	name, desc, hint := localizedCopy(b.Locales, lang, b.Name, b.Description)
	p := b.Manifest.Provider
	proto := p.Protocol
	if proto == "" {
		proto = "openai-chat"
	}
	reqKey := true
	if p.RequiresAPIKey != nil {
		reqKey = *p.RequiresAPIKey
	}
	baseURL := p.BaseURL
	if baseURL == "" {
		for _, w := range []string{"chat", "responses", "messages", "gemini"} {
			if v := p.URLs[w]; v != "" {
				baseURL = v
				break
			}
		}
	}
	urlsObj := u.NewObj()
	for _, k := range []string{"chat", "responses", "messages", "gemini"} {
		if v := p.URLs[k]; v != "" {
			urlsObj.Set(k, v)
		}
	}
	models := make([]any, 0, len(p.Models))
	for _, m := range p.Models {
		models = append(models, m)
	}
	o := u.NewObj(
		"id", b.ID,
		"name", name,
		"description", desc,
		"category", "platform",
		"tier", "plugin",
		"pluginId", b.ID,
		"protocol", proto,
		"baseURL", baseURL,
		"urls", urlsObj,
		"defaultModel", p.DefaultModel,
		"models", models,
		"requiresApiKey", reqKey,
		"verified", true,
		"icon", b.ID,
		"iconSvg", b.IconSvg,
		"iconMono", b.IconMono,
	)
	if hint != "" {
		o.Set("hint", hint)
	}
	if b.Homepage != "" {
		o.Set("websiteUrl", b.Homepage)
	}
	if p.APIKeyURL != "" {
		o.Set("apiKeyUrl", p.APIKeyURL)
	}
	if p.DocsURL != "" {
		o.Set("docsUrl", p.DocsURL)
	}
	if p.ModelsEndpoint != nil {
		o.Set("modelsEndpoint", *p.ModelsEndpoint)
	}
	if len(p.Keywords) > 0 {
		kw := make([]any, len(p.Keywords))
		for i, k := range p.Keywords {
			kw[i] = k
		}
		o.Set("keywords", kw)
	}
	if p.Quirks != nil {
		o.Set("quirks", p.Quirks.Clone())
	}
	if p.CodingPlan != nil && *p.CodingPlan {
		o.Set("codingPlan", true)
	}
	if p.Balance != nil {
		bo := u.NewObj("url", p.Balance.URL)
		if p.Balance.Method != "" {
			bo.Set("method", p.Balance.Method)
		}
		if p.Balance.Auth != "" {
			bo.Set("auth", p.Balance.Auth)
		}
		if p.Balance.AuthHeader != "" {
			bo.Set("authHeader", p.Balance.AuthHeader)
		}
		if len(p.Balance.Headers) > 0 {
			hs := u.NewObj()
			for k, v := range p.Balance.Headers {
				hs.Set(k, v)
			}
			bo.Set("headers", hs)
		}
		if p.Balance.Mode != "" {
			bo.Set("mode", p.Balance.Mode)
		}
		if p.Balance.ValuePath != "" {
			bo.Set("valuePath", p.Balance.ValuePath)
		}
		if p.Balance.TotalPath != "" {
			bo.Set("totalPath", p.Balance.TotalPath)
		}
		if p.Balance.UsedPath != "" {
			bo.Set("usedPath", p.Balance.UsedPath)
		}
		if p.Balance.RemainingPath != "" {
			bo.Set("remainingPath", p.Balance.RemainingPath)
		}
		if p.Balance.UsedPercentPath != "" {
			bo.Set("usedPercentPath", p.Balance.UsedPercentPath)
		}
		if p.Balance.RemainingPercentPath != "" {
			bo.Set("remainingPercentPath", p.Balance.RemainingPercentPath)
		}
		if p.Balance.ResetAtPath != "" {
			bo.Set("resetAtPath", p.Balance.ResetAtPath)
		}
		if p.Balance.Currency != "" {
			bo.Set("currency", p.Balance.Currency)
		}
		if p.Balance.CurrencyPath != "" {
			bo.Set("currencyPath", p.Balance.CurrencyPath)
		}
		if p.Balance.Unit != "" {
			bo.Set("unit", p.Balance.Unit)
		}
		if p.Balance.Plan != "" {
			bo.Set("plan", p.Balance.Plan)
		}
		if p.Balance.PlanPath != "" {
			bo.Set("planPath", p.Balance.PlanPath)
		}
		if p.Balance.Scale != 0 {
			bo.Set("scale", p.Balance.Scale)
		}
		if len(p.Balance.Windows) > 0 {
			ws := make([]any, 0, len(p.Balance.Windows))
			for _, w := range p.Balance.Windows {
				wo := u.NewObj("id", w.ID)
				if w.Label != "" {
					wo.Set("label", w.Label)
				}
				if w.WindowMinutes > 0 {
					wo.Set("windowMinutes", w.WindowMinutes)
				}
				if w.TotalPath != "" {
					wo.Set("totalPath", w.TotalPath)
				}
				if w.UsedPath != "" {
					wo.Set("usedPath", w.UsedPath)
				}
				if w.RemainingPath != "" {
					wo.Set("remainingPath", w.RemainingPath)
				}
				if w.UsedPercentPath != "" {
					wo.Set("usedPercentPath", w.UsedPercentPath)
				}
				if w.RemainingPercentPath != "" {
					wo.Set("remainingPercentPath", w.RemainingPercentPath)
				}
				if w.ResetAtPath != "" {
					wo.Set("resetAtPath", w.ResetAtPath)
				}
				if w.Unit != "" {
					wo.Set("unit", w.Unit)
				}
				if w.Scale != 0 {
					wo.Set("scale", w.Scale)
				}
				ws = append(ws, wo)
			}
			bo.Set("windows", ws)
		}
		o.Set("balance", bo)
	}
	if len(p.ModelMeta) > 0 {
		mm := make([]any, 0, len(p.ModelMeta))
		for _, item := range p.ModelMeta {
			mo := u.NewObj("id", item.ID)
			if item.Ctx > 0 {
				mo.Set("ctx", float64(item.Ctx))
			}
			if item.CtxStandard > 0 {
				mo.Set("ctxStandard", float64(item.CtxStandard))
			}
			if item.MaxOutput > 0 {
				mo.Set("maxOutput", float64(item.MaxOutput))
			}
			if item.Reasoning != nil {
				mo.Set("reasoning", *item.Reasoning)
			}
			if item.Vision != nil {
				mo.Set("vision", *item.Vision)
			}
			if item.ToolCalling != nil {
				mo.Set("toolCalling", *item.ToolCalling)
			}
			mm = append(mm, mo)
		}
		o.Set("modelMeta", mm)
	}
	if len(b.Locales) > 0 {
		loc := u.NewObj()
		for l, c := range b.Locales {
			lo := u.NewObj()
			if c.Name != "" {
				lo.Set("name", c.Name)
			}
			if c.Description != "" {
				lo.Set("description", c.Description)
			}
			if c.Hint != "" {
				lo.Set("hint", c.Hint)
			}
			loc.Set(l, lo)
		}
		o.Set("locales", loc)
	}
	return o
}

func bundleToGatewaySpec(b BundlePayload) *gwproviders.Spec {
	p := b.Manifest.Provider
	if p == nil || (len(p.Hosts) == 0 && p.Quirks == nil && p.Response == nil && p.Native == "") {
		return nil
	}
	spec := &gwproviders.Spec{
		ID:      "plugin:" + b.ID,
		Presets: []string{b.ID},
		Hosts:   append([]string(nil), p.Hosts...),
		Native:  p.Native,
	}
	if p.Quirks != nil {
		spec.Request = config.QuirksFromObj(p.Quirks.Clone())
	}
	if p.Response != nil {
		resp := &gwproviders.Response{}
		for _, ka := range p.Response.KeepAlive {
			resp.KeepAlive = append(resp.KeepAlive, gwproviders.KeepAlive{Field: ka.Field, Equals: ka.Equals})
		}
		if len(p.Response.Events) > 0 {
			resp.Events = map[string]gwproviders.EventRule{}
			for evName, rule := range p.Response.Events {
				resp.Events[evName] = gwproviders.EventRule{Drop: rule.Drop, Rename: rule.Rename}
			}
		}
		spec.Resp = resp
	}
	return spec
}

func presetObjToGatewaySpec(p *u.Obj) *gwproviders.Spec {
	id, _ := p.Get("id").(string)
	if id == "" {
		return nil
	}
	var hosts []string
	if hs, ok := p.Get("hosts").([]any); ok {
		for _, h := range hs {
			if s, ok := h.(string); ok && s != "" {
				hosts = append(hosts, s)
			}
		}
	}
	qo, _ := p.Get("quirks").(*u.Obj)
	nat, _ := p.Get("native").(string)
	if len(hosts) == 0 && qo == nil && nat == "" {
		return nil
	}
	spec := &gwproviders.Spec{
		ID:      "sponsored:" + id,
		Presets: []string{id},
		Hosts:   hosts,
		Native:  nat,
	}
	if qo != nil {
		spec.Request = config.QuirksFromObj(qo.Clone())
	}
	return spec
}
