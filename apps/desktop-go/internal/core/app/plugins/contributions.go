package plugins

import (
	"encoding/json"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const maxContribAssetBytes = 512 << 10

// PluginUISlotAsset represents an enabled UI slot resolved to a sandboxed plugin:// URL.
type PluginUISlotAsset struct {
	Slot  string `json:"slot"`
	ID    string `json:"id"`
	Title string `json:"title"`
	Entry string `json:"entry"`
	URL   string `json:"url"`
}

// PluginStudioAsset represents a Studio workspace surface resolved to a sandboxed plugin:// URL.
type PluginStudioAsset struct {
	PluginID       string            `json:"pluginId,omitempty"`
	StudioType     string            `json:"studioType"`
	ID             string            `json:"id"`
	Title          map[string]string `json:"title"`
	IconURL        string            `json:"iconUrl,omitempty"`
	Entry          string            `json:"entry"`
	URL            string            `json:"url"`
	FileExtensions []string          `json:"fileExtensions,omitempty"`
	Capabilities   []string          `json:"capabilities,omitempty"`
}

// PluginAgentAsset carries raw JSON/metadata of an enabled plugin's contributed agent definition.
type PluginAgentAsset struct {
	PluginID string `json:"pluginId"`
	Type     string `json:"type"` // custom | acp | http
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

// PluginHookAsset carries raw JSON/path metadata of an enabled plugin's contributed hook rule.
type PluginHookAsset struct {
	PluginID string `json:"pluginId"`
	Event    string `json:"event"`
	Runtime  string `json:"runtime"` // declarative | wasm | process | http
	Entry    string `json:"entry"`
	AbsPath  string `json:"absPath,omitempty"`
	RawJSON  string `json:"rawJson,omitempty"`
}

func resolveSafeAssetFile(dir, rel string) (string, []byte, bool) {
	if ValidateRelPath(rel) != nil {
		return "", nil, false
	}
	baseAbs, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, false
	}
	target := filepath.Join(baseAbs, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
		return "", nil, false
	}
	// Resolve symlinks to prevent DevPath symlink escapes outside the plugin directory.
	realBase, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return "", nil, false
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", nil, false
	}
	if !strings.HasPrefix(realTarget, realBase+string(filepath.Separator)) {
		return "", nil, false
	}
	f, err := os.Open(realTarget)
	if err != nil {
		return "", nil, false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxContribAssetBytes+1))
	if err != nil || len(data) > maxContribAssetBytes {
		return "", nil, false
	}
	return realTarget, data, true
}

func resolveUISlots(pluginID, dir string, contribs []UISlotContrib) []PluginUISlotAsset {
	if len(contribs) == 0 {
		return nil
	}
	baseAbs, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	out := make([]PluginUISlotAsset, 0, len(contribs))
	for _, c := range contribs {
		if ValidateRelPath(c.Entry) != nil {
			continue
		}
		target := filepath.Join(baseAbs, filepath.FromSlash(c.Entry))
		if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
			continue
		}
		if info, err := os.Stat(target); err != nil || info.IsDir() {
			continue
		}
		cleanEntry := strings.TrimPrefix(path.Clean(c.Entry), "/")
		out = append(out, PluginUISlotAsset{
			Slot:  strings.TrimSpace(c.Slot),
			ID:    strings.TrimSpace(c.ID),
			Title: strings.TrimSpace(c.Title),
			Entry: cleanEntry,
			URL:   "plugin://" + pluginID + "/" + cleanEntry,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func resolveSafeFileCleanEntry(dir, rel string) (string, bool) {
	if ValidateRelPath(rel) != nil {
		return "", false
	}
	baseAbs, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	target := filepath.Join(baseAbs, filepath.FromSlash(rel))
	if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
		return "", false
	}
	realBase, err := filepath.EvalSymlinks(baseAbs)
	if err != nil {
		return "", false
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return "", false
	}
	if !strings.HasPrefix(realTarget, realBase+string(filepath.Separator)) {
		return "", false
	}
	info, err := os.Stat(realTarget)
	if err != nil || info.IsDir() {
		return "", false
	}
	return strings.TrimPrefix(path.Clean(rel), "/"), true
}

func resolveStudios(pluginID, dir string, contribs []StudioContrib) []PluginStudioAsset {
	if len(contribs) == 0 {
		return nil
	}
	out := make([]PluginStudioAsset, 0, len(contribs))
	for _, c := range contribs {
		cleanEntry, ok := resolveSafeFileCleanEntry(dir, c.Entry)
		if !ok {
			continue
		}
		var iconURL string
		if strings.TrimSpace(c.Icon) != "" {
			if cleanIcon, okIcon := resolveSafeFileCleanEntry(dir, c.Icon); okIcon {
				iconURL = "plugin://" + pluginID + "/" + cleanIcon
			}
		}
		titleCopy := make(map[string]string, len(c.Title))
		for k, v := range c.Title {
			titleCopy[k] = v
		}
		out = append(out, PluginStudioAsset{
			PluginID:       pluginID,
			StudioType:     strings.TrimSpace(c.StudioType),
			ID:             strings.TrimSpace(c.ID),
			Title:          titleCopy,
			IconURL:        iconURL,
			Entry:          cleanEntry,
			URL:            "plugin://" + pluginID + "/" + cleanEntry,
			FileExtensions: append([]string(nil), c.FileExtensions...),
			Capabilities:   append([]string(nil), c.Capabilities...),
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ActiveAgentAssets returns readable agent contributions across all enabled plugins.
func (s *Service) ActiveAgentAssets() []PluginAgentAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.IsSafeMode() {
		return nil
	}

	ids := make([]string, 0, len(s.plugins))
	for id, p := range s.plugins {
		if p.Enabled && p.Error == "" && len(p.Manifest.Contributes.Agents) > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	var out []PluginAgentAsset
	for _, id := range ids {
		p := s.plugins[id]
		entry, ok := s.entries[id]
		if !ok {
			continue
		}
		dir := s.dirForEntry(entry)
		for _, a := range p.Manifest.Contributes.Agents {
			_, data, ok := resolveSafeAssetFile(dir, a.Entry)
			if !ok {
				continue
			}
			out = append(out, PluginAgentAsset{
				PluginID: id,
				Type:     a.Type,
				Entry:    a.Entry,
				RawJSON:  string(data),
			})
		}
	}
	return out
}

// ActiveHookAssets returns readable hook contributions across all enabled plugins.
func (s *Service) ActiveHookAssets() []PluginHookAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.IsSafeMode() {
		return nil
	}

	ids := make([]string, 0, len(s.plugins))
	for id, p := range s.plugins {
		if p.Enabled && p.Error == "" && len(p.Manifest.Contributes.Hooks) > 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	var out []PluginHookAsset
	for _, id := range ids {
		p := s.plugins[id]
		entry, ok := s.entries[id]
		if !ok {
			continue
		}
		dir := s.dirForEntry(entry)
		for _, h := range p.Manifest.Contributes.Hooks {
			absPath, data, ok := resolveSafeAssetFile(dir, h.Entry)
			if !ok {
				continue
			}
			asset := PluginHookAsset{
				PluginID: id,
				Event:    h.Event,
				Runtime:  h.Runtime,
				Entry:    h.Entry,
				AbsPath:  absPath,
			}
			if strings.HasSuffix(strings.ToLower(h.Entry), ".json") {
				asset.RawJSON = string(data)
			}
			out = append(out, asset)
		}
	}
	return out
}

// PluginThemeAsset is a theme JSON contributed by an enabled plugin.
type PluginThemeAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

// PluginBackgroundAsset is a workbench background definition contributed by an enabled plugin.
// Media src values that point inside the plugin are rewritten to plugin:// URLs.
type PluginBackgroundAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

// PluginLayoutAsset is a workbench layout preset contributed by an enabled plugin.
type PluginLayoutAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

// PluginSkillAsset points at a skill directory (containing SKILL.md) inside an enabled plugin.
type PluginSkillAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	AbsPath  string `json:"absPath"`
	Name     string `json:"name"`
}

// PluginMcpAsset is an MCP server JSON contributed by an enabled plugin.
type PluginMcpAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
	// Dir is the directory containing the MCP JSON file, for relative commands.
	Dir string `json:"dir,omitempty"`
}

// PluginCharacterAsset points at a character-pack directory contributed by an enabled plugin.
type PluginCharacterAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	AbsPath  string `json:"absPath"`
}

// PluginBotAsset is a declarative Bot blueprint JSON/YAML contributed by an enabled plugin.
type PluginBotAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawData  string `json:"rawData"`
}

// PluginConnectorAsset is a declarative Connector preset JSON contributed by an enabled plugin.
type PluginConnectorAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

func rewriteBackgroundPluginMedia(pluginID string, raw []byte) string {
	var bg map[string]any
	if err := json.Unmarshal(raw, &bg); err != nil {
		return string(raw)
	}
	rewrite := func(list []any) {
		for _, item := range list {
			layer, ok := item.(map[string]any)
			if !ok {
				continue
			}
			src, _ := layer["src"].(string)
			src = strings.TrimSpace(src)
			if src == "" {
				continue
			}
			if strings.HasPrefix(src, "plugin://") || strings.HasPrefix(src, "workbench-asset://") || strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "data:") {
				continue
			}
			if ValidateRelPath(src) != nil {
				continue
			}
			clean := strings.TrimPrefix(path.Clean(src), "/")
			layer["src"] = "plugin://" + pluginID + "/" + clean
		}
	}
	if layers, ok := bg["layers"].([]any); ok {
		rewrite(layers)
	}
	if scoped, ok := bg["scoped"].([]any); ok {
		for _, item := range scoped {
			sc, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if layers, ok := sc["layers"].([]any); ok {
				rewrite(layers)
			}
		}
	}
	out, err := json.Marshal(bg)
	if err != nil {
		return string(raw)
	}
	return string(out)
}

func (s *Service) walkEnabledContrib(need func(Manifest) bool, fn func(id, dir string, m Manifest)) {
	if s.IsSafeMode() {
		return
	}
	ids := make([]string, 0, len(s.plugins))
	for id, p := range s.plugins {
		if p.Enabled && p.Error == "" && need(p.Manifest) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := s.plugins[id]
		entry, ok := s.entries[id]
		if !ok {
			continue
		}
		fn(id, s.dirForEntry(entry), p.Manifest)
	}
}

// ActiveThemeAssets returns theme JSON contributed by enabled plugins.
func (s *Service) ActiveThemeAssets() []PluginThemeAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PluginThemeAsset
	s.walkEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Themes) > 0 }, func(id, dir string, m Manifest) {
		for _, rel := range m.Contributes.Themes {
			_, data, ok := resolveSafeAssetFile(dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginThemeAsset{PluginID: id, Entry: rel, RawJSON: string(data)})
		}
	})
	return out
}

// ActiveBackgroundAssets returns background definitions contributed by enabled plugins.
func (s *Service) ActiveBackgroundAssets() []PluginBackgroundAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PluginBackgroundAsset
	s.walkEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Backgrounds) > 0 }, func(id, dir string, m Manifest) {
		for _, rel := range m.Contributes.Backgrounds {
			_, data, ok := resolveSafeAssetFile(dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginBackgroundAsset{
				PluginID: id,
				Entry:    rel,
				RawJSON:  rewriteBackgroundPluginMedia(id, data),
			})
		}
	})
	return out
}

// ActiveLayoutAssets returns layout presets contributed by enabled plugins.
func (s *Service) ActiveLayoutAssets() []PluginLayoutAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PluginLayoutAsset
	s.walkEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Layouts) > 0 }, func(id, dir string, m Manifest) {
		for _, rel := range m.Contributes.Layouts {
			_, data, ok := resolveSafeAssetFile(dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginLayoutAsset{PluginID: id, Entry: rel, RawJSON: string(data)})
		}
	})
	return out
}

// ActiveSkillAssets returns skill directories contributed by enabled plugins.
func (s *Service) ActiveSkillAssets() []PluginSkillAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PluginSkillAsset
	s.walkEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Skills) > 0 }, func(id, dir string, m Manifest) {
		baseAbs, err := filepath.Abs(dir)
		if err != nil {
			return
		}
		for _, rel := range m.Contributes.Skills {
			if ValidateRelPath(rel) != nil {
				continue
			}
			target := filepath.Join(baseAbs, filepath.FromSlash(rel))
			if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
				continue
			}
			info, err := os.Stat(target)
			if err != nil || !info.IsDir() {
				continue
			}
			if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err != nil {
				continue
			}
			name := filepath.Base(target)
			out = append(out, PluginSkillAsset{
				PluginID: id,
				Entry:    rel,
				AbsPath:  target,
				Name:     name,
			})
		}
	})
	return out
}

// ActiveMcpAssets returns MCP server JSON contributed by enabled plugins.
func (s *Service) ActiveMcpAssets() []PluginMcpAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PluginMcpAsset
	s.walkEnabledContrib(func(m Manifest) bool { return len(m.Contributes.McpServers) > 0 }, func(id, dir string, m Manifest) {
		for _, rel := range m.Contributes.McpServers {
			target, data, ok := resolveSafeAssetFile(dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginMcpAsset{PluginID: id, Entry: rel, RawJSON: string(data), Dir: filepath.Dir(target)})
		}
	})
	return out
}

// ActiveCharacterAssets returns character-pack directories contributed by enabled plugins.
func (s *Service) ActiveCharacterAssets() []PluginCharacterAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PluginCharacterAsset
	s.walkEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Characters) > 0 }, func(id, dir string, m Manifest) {
		baseAbs, err := filepath.Abs(dir)
		if err != nil {
			return
		}
		for _, rel := range m.Contributes.Characters {
			if ValidateRelPath(rel) != nil {
				continue
			}
			target := filepath.Join(baseAbs, filepath.FromSlash(rel))
			if !strings.HasPrefix(target, baseAbs+string(filepath.Separator)) {
				continue
			}
			info, err := os.Stat(target)
			if err != nil || !info.IsDir() {
				continue
			}
			out = append(out, PluginCharacterAsset{PluginID: id, Entry: rel, AbsPath: target})
		}
	})
	return out
}

// ActiveBotAssets returns Bot blueprint files contributed by enabled plugins.
func (s *Service) ActiveBotAssets() []PluginBotAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PluginBotAsset
	s.walkEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Bots) > 0 }, func(id, dir string, m Manifest) {
		for _, rel := range m.Contributes.Bots {
			_, data, ok := resolveSafeAssetFile(dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginBotAsset{PluginID: id, Entry: rel, RawData: string(data)})
		}
	})
	return out
}

// ActiveConnectorAssets returns Connector preset JSON files contributed by enabled plugins.
func (s *Service) ActiveConnectorAssets() []PluginConnectorAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PluginConnectorAsset
	s.walkEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Connectors) > 0 }, func(id, dir string, m Manifest) {
		for _, rel := range m.Contributes.Connectors {
			_, data, ok := resolveSafeAssetFile(dir, rel)
			if !ok {
				continue
			}
			out = append(out, PluginConnectorAsset{PluginID: id, Entry: rel, RawJSON: string(data)})
		}
	})
	return out
}

// ActiveStudioAssets returns enabled Studio surfaces across enabled plugins.
func (s *Service) ActiveStudioAssets() []PluginStudioAsset {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PluginStudioAsset
	s.walkEnabledContrib(func(m Manifest) bool { return len(m.Contributes.Studios) > 0 }, func(id, dir string, m Manifest) {
		out = append(out, resolveStudios(id, dir, m.Contributes.Studios)...)
	})
	return out
}
