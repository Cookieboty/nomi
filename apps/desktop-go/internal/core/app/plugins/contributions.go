package plugins

import (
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
	f, err := os.Open(target)
	if err != nil {
		return "", nil, false
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxContribAssetBytes+1))
	if err != nil || len(data) > maxContribAssetBytes {
		return "", nil, false
	}
	return target, data, true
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

// ActiveAgentAssets returns readable agent contributions across all enabled plugins.
func (s *Service) ActiveAgentAssets() []PluginAgentAsset {
	s.mu.Lock()
	defer s.mu.Unlock()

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
