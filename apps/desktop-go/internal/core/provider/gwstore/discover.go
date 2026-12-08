package gwstore

// discover.go：只读扫描外部 CLI 配置文件（Claude Code / Codex / OpenCode），
// 识别已知服务商并支持一键导入 Nomi 网关（不修改原文件，不向视图返回明文 Key）。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/providerlink"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// DiscoveredProvider 是返回给前端的已发现外部服务商条目（Key 仅返回掩码）。
type DiscoveredProvider struct {
	ID            string            `json:"id"`
	DisplayName   string            `json:"displayName"`
	Client        string            `json:"client"`       // "claude" | "codex" | "opencode"
	SourceFile    string            `json:"sourceFile"`   // 如 "~/.claude/settings.json"
	SourceDetail  string            `json:"sourceDetail"` // 如 "env" | "model_providers" | "provider"
	MatchedPreset string            `json:"matchedPreset,omitempty"`
	MatchedName   string            `json:"matchedName,omitempty"`
	URLs          map[string]string `json:"urls"`
	KeyMasked     string            `json:"keyMasked"`
	Models        []string          `json:"models,omitempty"`
}

type discoveredSecret struct {
	item   DiscoveredProvider
	rawKey string
}

func (s *Service) discoverHomeAndEnv() (string, *u.Obj) {
	home := ""
	if s.rt != nil {
		home = strings.TrimSpace(s.rt.d.Home)
	}
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	envObj := u.NewObj()
	if s.rt != nil {
		for k, v := range s.rt.d.Env {
			envObj.Set(k, v)
		}
	}
	return home, envObj
}

func isLoopbackOrSelfURL(raw string) bool {
	pu, err := gwnet.ParseURL(strings.TrimSpace(raw))
	if err != nil || pu == nil || pu.Hostname() == "" {
		return true
	}
	if pu.Scheme != "http" && pu.Scheme != "https" {
		return true
	}
	h := strings.ToLower(strings.Trim(pu.Hostname(), "[]"))
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || strings.HasPrefix(h, "127.")
}

func hostOfDiscoveredURL(raw string) string {
	pu, err := gwnet.ParseURL(strings.TrimSpace(raw))
	if err != nil || pu == nil {
		return ""
	}
	return strings.ToLower(strings.Trim(pu.Hostname(), "[]"))
}

func displayURLTitle(raw string) string {
	pu, err := gwnet.ParseURL(strings.TrimSpace(raw))
	if err != nil || pu == nil {
		return raw
	}
	p := strings.TrimRight(pu.EscapedPath(), "/")
	if p == "" {
		return pu.Hostname()
	}
	return pu.Hostname() + p
}

func shortenPathHome(home, full string) string {
	if home != "" {
		cleanHome := filepath.Clean(home)
		cleanFull := filepath.Clean(full)
		if rel, err := filepath.Rel(cleanHome, cleanFull); err == nil && !strings.HasPrefix(rel, "..") {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(full)
}

func matchPresetByHost(urls map[string]string) (presetID, presetName string) {
	hosts := []string{}
	for _, raw := range urls {
		if h := hostOfDiscoveredURL(raw); h != "" {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		return "", ""
	}
	for _, pr := range providers.ProviderPresets() {
		pid, _ := pr.Get("id").(string)
		if pid == "" || pid == "custom" {
			continue
		}
		presetHosts := []string{}
		if hs, ok := pr.Get("hosts").([]any); ok {
			for _, x := range hs {
				if s, ok := x.(string); ok && s != "" {
					presetHosts = append(presetHosts, strings.ToLower(s))
				}
			}
		}
		if uo := asObj(pr.Get("urls")); uo != nil {
			for _, k := range uo.Keys() {
				if s, ok := strOf(uo.Get(k)); ok {
					if h := hostOfDiscoveredURL(s); h != "" {
						presetHosts = append(presetHosts, h)
					}
				}
			}
		}
		if bu, ok := strOf(pr.Get("baseURL")); ok && bu != "" {
			if h := hostOfDiscoveredURL(bu); h != "" {
				presetHosts = append(presetHosts, h)
			}
		}
		for _, h := range hosts {
			for _, ph := range presetHosts {
				if h == ph || strings.HasSuffix(h, "."+ph) {
					name, _ := strOf(pr.Get("name"))
					return pid, name
				}
			}
		}
	}
	return "", ""
}

func discoveredID(client, sourceFile, detail, urlStr string) string {
	sum := sha256.Sum256([]byte(client + "\x00" + sourceFile + "\x00" + detail + "\x00" + urlStr))
	return "disc-" + hex.EncodeToString(sum[:8])
}

func (s *Service) alreadyImportedURLs(urls map[string]string) bool {
	list := make([]string, 0, len(urls))
	for _, v := range urls {
		if v != "" {
			list = append(list, v)
		}
	}
	if len(list) == 0 {
		return true
	}
	for _, raw := range s.Store.View().Providers() {
		p := asObj(raw)
		if p == nil {
			continue
		}
		pu := asObj(p.Get("urls"))
		if pu == nil {
			continue
		}
		for _, v := range list {
			for _, k := range pu.Keys() {
				if h, ok := strOf(pu.Get(k)); ok && h != "" {
					if providerlink.SameURL(h, v) || providerlink.SameOrigin(h, v) {
						return true
					}
				}
			}
		}
	}
	return false
}

func envLookup(env *u.Obj, key string) string {
	if env != nil {
		if v, ok := strOf(env.Get(key)); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return strings.TrimSpace(os.Getenv(key))
}

func scanClaudeConfigs(home string, env *u.Obj) []discoveredSecret {
	dir := usage.ClaudeConfigDir(home, env)
	var out []discoveredSecret
	for _, name := range []string{"settings.json", "settings.local.json"} {
		file := filepath.Join(dir, name)
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var doc map[string]any
		if json.Unmarshal(raw, &doc) != nil {
			continue
		}
		envMap, _ := doc["env"].(map[string]any)
		if envMap == nil {
			continue
		}
		baseURL, _ := envMap["ANTHROPIC_BASE_URL"].(string)
		baseURL = strings.TrimSpace(baseURL)
		if baseURL == "" || isLoopbackOrSelfURL(baseURL) {
			continue
		}
		key, _ := envMap["ANTHROPIC_AUTH_TOKEN"].(string)
		if strings.TrimSpace(key) == "" {
			key, _ = envMap["ANTHROPIC_API_KEY"].(string)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		models := []string{}
		if m, _ := envMap["ANTHROPIC_MODEL"].(string); strings.TrimSpace(m) != "" {
			models = append(models, strings.TrimSpace(m))
		}
		urls := map[string]string{"messages": baseURL}
		pid, pname := matchPresetByHost(urls)
		srcFile := shortenPathHome(home, file)
		out = append(out, discoveredSecret{
			item: DiscoveredProvider{
				ID:            discoveredID("claude", srcFile, "env", baseURL),
				DisplayName:   displayURLTitle(baseURL),
				Client:        "claude",
				SourceFile:    srcFile,
				SourceDetail:  "env",
				MatchedPreset: pid,
				MatchedName:   pname,
				URLs:          urls,
				KeyMasked:     MaskKey(key),
				Models:        models,
			},
			rawKey: key,
		})
	}
	return out
}

var (
	codexSectionRe = regexp.MustCompile(`^\s*\[([^\]]+)\]\s*(?:#.*)?$`)
	codexKVRe      = regexp.MustCompile(`^\s*([A-Za-z0-9_-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')\s*(?:#.*)?$`)
)

func scanCodexConfig(home string, env *u.Obj) []discoveredSecret {
	dir := usage.CodexHomeDir(home, env)
	file := filepath.Join(dir, "config.toml")
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	authKeys := map[string]string{}
	if ab, err := os.ReadFile(filepath.Join(dir, "auth.json")); err == nil {
		var authDoc map[string]any
		if json.Unmarshal(ab, &authDoc) == nil {
			for k, v := range authDoc {
				if sv, ok := v.(string); ok && strings.TrimSpace(sv) != "" {
					authKeys[k] = strings.TrimSpace(sv)
				}
			}
		}
	}

	type codexSection struct {
		id      string
		name    string
		baseURL string
		wireAPI string
		envKey  string
	}
	sections := []*codexSection{}
	var cur *codexSection
	for _, line := range strings.Split(string(raw), "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if sm := codexSectionRe.FindStringSubmatch(line); sm != nil {
			sec := strings.TrimSpace(sm[1])
			if strings.HasPrefix(sec, "model_providers.") {
				pid := strings.Trim(strings.TrimPrefix(sec, "model_providers."), `"' `)
				cur = &codexSection{id: pid}
				sections = append(sections, cur)
			} else {
				cur = nil
			}
			continue
		}
		if cur == nil {
			continue
		}
		if km := codexKVRe.FindStringSubmatch(line); km != nil {
			k := km[1]
			v := km[2]
			if v == "" {
				v = km[3]
			}
			switch k {
			case "name":
				cur.name = v
			case "base_url":
				cur.baseURL = strings.TrimSpace(v)
			case "wire_api":
				cur.wireAPI = strings.ToLower(strings.TrimSpace(v))
			case "env_key":
				cur.envKey = strings.TrimSpace(v)
			}
		}
	}

	var out []discoveredSecret
	srcFile := shortenPathHome(home, file)
	for _, sec := range sections {
		if sec.id == "" || sec.baseURL == "" || isLoopbackOrSelfURL(sec.baseURL) {
			continue
		}
		key := ""
		if sec.envKey != "" {
			if v := envLookup(env, sec.envKey); v != "" {
				key = v
			} else if v := authKeys[sec.envKey]; v != "" {
				key = v
			}
		}
		if key == "" && authKeys["OPENAI_API_KEY"] != "" && sec.envKey == "" {
			key = authKeys["OPENAI_API_KEY"]
		}
		if key == "" {
			continue
		}
		wire := "responses"
		if sec.wireAPI == "chat" || sec.wireAPI == "chat_completions" {
			wire = "chat"
		}
		urls := map[string]string{wire: sec.baseURL}
		pid, pname := matchPresetByHost(urls)
		disp := strings.TrimSpace(sec.name)
		if disp == "" {
			disp = sec.id
		}
		out = append(out, discoveredSecret{
			item: DiscoveredProvider{
				ID:            discoveredID("codex", srcFile, "model_providers."+sec.id, sec.baseURL),
				DisplayName:   disp,
				Client:        "codex",
				SourceFile:    srcFile,
				SourceDetail:  "model_providers",
				MatchedPreset: pid,
				MatchedName:   pname,
				URLs:          urls,
				KeyMasked:     MaskKey(key),
			},
			rawKey: key,
		})
	}
	return out
}

func scanOpenCodeConfig(home string, env *u.Obj) []discoveredSecret {
	xdg := envLookup(env, "XDG_CONFIG_HOME")
	cfgDir := filepath.Join(home, ".config")
	if xdg != "" {
		cfgDir = xdg
	}
	file := filepath.Join(cfgDir, "opencode", "opencode.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var doc map[string]any
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	provMap, _ := doc["provider"].(map[string]any)
	if len(provMap) == 0 {
		return nil
	}
	srcFile := shortenPathHome(home, file)
	var out []discoveredSecret
	for id, val := range provMap {
		po, _ := val.(map[string]any)
		if po == nil {
			continue
		}
		opts, _ := po["options"].(map[string]any)
		if opts == nil {
			continue
		}
		baseURL, _ := opts["baseURL"].(string)
		baseURL = strings.TrimSpace(baseURL)
		key, _ := opts["apiKey"].(string)
		key = strings.TrimSpace(key)
		if baseURL == "" || key == "" || isLoopbackOrSelfURL(baseURL) {
			continue
		}
		models := []string{}
		if mm, _ := po["models"].(map[string]any); mm != nil {
			for mid := range mm {
				if strings.TrimSpace(mid) != "" {
					models = append(models, strings.TrimSpace(mid))
				}
			}
		}
		disp, _ := po["name"].(string)
		if strings.TrimSpace(disp) == "" {
			disp = id
		}
		urls := map[string]string{"chat": baseURL}
		pid, pname := matchPresetByHost(urls)
		out = append(out, discoveredSecret{
			item: DiscoveredProvider{
				ID:            discoveredID("opencode", srcFile, "provider."+id, baseURL),
				DisplayName:   strings.TrimSpace(disp),
				Client:        "opencode",
				SourceFile:    srcFile,
				SourceDetail:  "provider",
				MatchedPreset: pid,
				MatchedName:   pname,
				URLs:          urls,
				KeyMasked:     MaskKey(key),
				Models:        models,
			},
			rawKey: key,
		})
	}
	return out
}

// DiscoverProviders 只读扫描外部 CLI 配置文件，过滤掉回环与已导入的服务商，仅返回掩码视图。
func (s *Service) DiscoverProviders() []DiscoveredProvider {
	home, env := s.discoverHomeAndEnv()
	if home == "" {
		return []DiscoveredProvider{}
	}
	candidates := []discoveredSecret{}
	candidates = append(candidates, scanClaudeConfigs(home, env)...)
	candidates = append(candidates, scanCodexConfig(home, env)...)
	candidates = append(candidates, scanOpenCodeConfig(home, env)...)

	out := []DiscoveredProvider{}
	cache := map[string]discoveredSecret{}
	seenKey := map[string]bool{}
	for _, c := range candidates {
		if s.alreadyImportedURLs(c.item.URLs) {
			continue
		}
		dedup := c.item.Client + "|" + strings.Join(mapVals(c.item.URLs), ",")
		if seenKey[dedup] {
			continue
		}
		seenKey[dedup] = true
		cache[c.item.ID] = c
		out = append(out, c.item)
	}
	if s.rt != nil {
		s.rt.discoverMu.Lock()
		s.rt.discovered = cache
		s.rt.discoverMu.Unlock()
	}
	return out
}

func mapVals(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// ImportDiscovered 根据发现 ID 从内存暂存读取凭据并导入 Nomi 网关（不修改原 CLI 配置文件）。
func (s *Service) ImportDiscovered(id string) (*u.Obj, error) {
	if s.rt == nil {
		return nil, errors.New("gateway runtime is not attached")
	}
	s.rt.discoverMu.Lock()
	entry, ok := s.rt.discovered[id]
	s.rt.discoverMu.Unlock()
	if !ok {
		// 刷新一次再查
		_ = s.DiscoverProviders()
		s.rt.discoverMu.Lock()
		entry, ok = s.rt.discovered[id]
		s.rt.discoverMu.Unlock()
	}
	if !ok {
		return nil, trErr("electron.common.provider-not-found")
	}

	name := entry.item.MatchedName
	if name == "" {
		name = entry.item.DisplayName
	}
	urls := u.NewObj()
	baseURL := ""
	for _, w := range []string{"chat", "responses", "messages", "gemini"} {
		if v := entry.item.URLs[w]; v != "" {
			urls.Set(w, v)
			if baseURL == "" {
				if pu, err := url.Parse(v); err == nil && pu != nil {
					baseURL = v
				}
			}
		}
	}
	in := u.NewObj(
		"name", name,
		"urls", urls,
		"newKeys", []any{u.NewObj("value", entry.rawKey)},
		"models", modelObjs(entry.item.Models),
	)
	if entry.item.MatchedPreset != "" {
		in.Set("presetId", entry.item.MatchedPreset)
		if pr := providers.FindPreset(entry.item.MatchedPreset); pr != nil {
			if pu := asObj(pr.Get("urls")); pu != nil {
				for _, k := range pu.Keys() {
					if !urls.Has(k) {
						if v, ok := strOf(pu.Get(k)); ok && v != "" {
							urls.Set(k, v)
						}
					}
				}
			}
		}
	}
	if baseURL != "" {
		in.Set("baseUrl", baseURL)
	}
	view, err := s.UpsertProvider(in)
	if err != nil {
		return nil, err
	}
	s.rt.discoverMu.Lock()
	delete(s.rt.discovered, id)
	s.rt.discoverMu.Unlock()
	return view, nil
}
