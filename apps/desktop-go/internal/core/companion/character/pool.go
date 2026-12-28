package character

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

// ErrNotInstalled is returned when selecting a character UID that is not in the active pool.
var ErrNotInstalled = errors.New("character not installed")

// PluginCharacterSource describes a character-pack directory contributed by an enabled plugin.
type PluginCharacterSource struct {
	PluginID   string
	Entry      string
	AbsPath    string
	PreviewURL string
	Version    string
	Author     string
}

// InstalledItem mirrors the contract InstalledCharacterItem for UI character selection.
type InstalledItem struct {
	UID         string  `json:"uid"`
	Source      string  `json:"source"`
	PluginID    *string `json:"pluginId"`
	CharacterID string  `json:"characterId"`
	DisplayName Names   `json:"displayName"`
	ShortName   Names   `json:"shortName"`
	Mode        string  `json:"mode"`
	HasStatic   bool    `json:"hasStatic"`
	HasRive     bool    `json:"hasRive"`
	HasVoice    bool    `json:"hasVoice"`
	PreviewURL  *string `json:"previewUrl"`
	Version     *string `json:"version,omitempty"`
	Author      *string `json:"author,omitempty"`
}

// ListResult mirrors the contract CharacterListOutput.
type ListResult struct {
	ActiveUID *string         `json:"activeUid"`
	Items     []InstalledItem `json:"items"`
}

type poolCandidate struct {
	uid        string
	source     string
	pluginID   string
	previewURL string
	version    string
	author     string
	pack       *Pack
}

// SetActivePrefHooks wires persistent storage (settings.json mascot.activeCharacter) for the selected character UID.
func (s *Service) SetActivePrefHooks(get func() string, set func(string) error) {
	s.mu.Lock()
	s.getActivePref = get
	s.setActivePref = set
	s.mu.Unlock()
}

// SetPluginCharacters replaces the enabled plugin character candidate pool and re-resolves the active pack.
func (s *Service) SetPluginCharacters(items []PluginCharacterSource) {
	cp := make([]PluginCharacterSource, len(items))
	copy(cp, items)
	s.mu.Lock()
	s.pluginChars = cp
	s.mu.Unlock()
	s.Reload()
}

func (s *Service) buildPoolLocked() []poolCandidate {
	var pool []poolCandidate
	seen := map[string]bool{}
	add := func(source, pluginID, root, previewURL, version, author string, lenient bool) {
		if root == "" || !exists(root, "manifest.json") {
			return
		}
		p, err := LoadPackAt(root, lenient)
		if err != nil {
			return
		}
		uid := source + ":" + p.Manifest.ID
		if pluginID != "" {
			uid = pluginID + ":" + p.Manifest.ID
		}
		if seen[uid] {
			return
		}
		seen[uid] = true
		pool = append(pool, poolCandidate{
			uid:        uid,
			source:     source,
			pluginID:   pluginID,
			previewURL: previewURL,
			version:    version,
			author:     author,
			pack:       p,
		})
	}

	// 1. Developer local overlay (highest priority)
	add("userData", "", filepath.Join(s.userData, "character-pack"), "", "", "", true)

	// 2. Enabled plugin character packs (sorted deterministically)
	plugins := append([]PluginCharacterSource(nil), s.pluginChars...)
	sort.Slice(plugins, func(i, j int) bool {
		if plugins[i].PluginID != plugins[j].PluginID {
			return plugins[i].PluginID < plugins[j].PluginID
		}
		return plugins[i].AbsPath < plugins[j].AbsPath
	})
	for _, src := range plugins {
		add("plugin", src.PluginID, src.AbsPath, src.PreviewURL, src.Version, src.Author, true)
	}

	// 3. Resources / optional OEM built-in pack
	if s.resources != "" {
		add("resources", "", filepath.Join(s.resources, "character-pack"), "", "", "", true)
	}
	if s.built != "" {
		add("builtin", "", s.built, "", "", "", false)
	}
	return pool
}

func (s *Service) resolveAndStore() (Resolved, bool) {
	s.mu.Lock()
	getPref := s.getActivePref
	setPref := s.setActivePref
	prev := s.cur
	pool := s.buildPoolLocked()
	pref := ""
	if getPref != nil {
		pref = strings.TrimSpace(getPref())
	}

	var chosen *poolCandidate
	// Developer userData overlay always wins when present.
	for i := range pool {
		if pool[i].source == "userData" {
			chosen = &pool[i]
			break
		}
	}
	// Otherwise match activeCharacter preference across plugin pool, then first plugin.
	var persistUID *string
	if chosen == nil {
		var pluginPool []*poolCandidate
		for i := range pool {
			if pool[i].source == "plugin" {
				pluginPool = append(pluginPool, &pool[i])
			}
		}
		if len(pluginPool) > 0 {
			for _, c := range pluginPool {
				if pref != "" && c.uid == pref {
					chosen = c
					break
				}
			}
			if chosen == nil {
				chosen = pluginPool[0]
				u := chosen.uid
				persistUID = &u
			}
		} else if pref != "" {
			empty := ""
			persistUID = &empty
		}
	}
	// Fallback to resources / optional OEM built-in pack.
	if chosen == nil {
		for i := range pool {
			if pool[i].source == "resources" || pool[i].source == "builtin" {
				chosen = &pool[i]
				break
			}
		}
	}

	var next Resolved
	if chosen != nil {
		next = Resolved{
			Source:     chosen.source,
			PluginID:   chosen.pluginID,
			UID:        chosen.uid,
			PreviewURL: chosen.previewURL,
			Pack:       chosen.pack,
		}
	} else {
		next = Resolved{Source: "none", Reason: "no character pack installed"}
	}
	changed := prev.Source != next.Source || prev.UID != next.UID || prev.PluginID != next.PluginID ||
		packRoot(prev.Pack) != packRoot(next.Pack) || prev.PreviewURL != next.PreviewURL
	s.cur = next
	s.mu.Unlock()

	if persistUID != nil && setPref != nil {
		_ = setPref(*persistUID)
	}
	return next, changed
}

func packRoot(p *Pack) string {
	if p == nil {
		return ""
	}
	return p.Root
}

// List returns all available character packs and the active character UID.
func (s *Service) List() ListResult {
	s.mu.Lock()
	pool := s.buildPoolLocked()
	curUID := s.cur.UID
	s.mu.Unlock()

	items := make([]InstalledItem, 0, len(pool))
	for _, c := range pool {
		dn, sn := namesOf(c.pack)
		var pid, prev, ver, auth *string
		if c.pluginID != "" {
			pid = sp(c.pluginID)
		}
		if c.previewURL != "" {
			prev = sp(c.previewURL)
		}
		if c.version != "" {
			ver = sp(c.version)
		}
		if c.author != "" {
			auth = sp(c.author)
		}
		items = append(items, InstalledItem{
			UID:         c.uid,
			Source:      c.source,
			PluginID:    pid,
			CharacterID: c.pack.Manifest.ID,
			DisplayName: dn,
			ShortName:   sn,
			Mode:        c.pack.Mode,
			HasStatic:   c.pack.Static != "",
			HasRive:     c.pack.Rive != "",
			HasVoice:    exists(c.pack.Root, c.pack.VoiceDir+"/zh/manifest.json"),
			PreviewURL:  prev,
			Version:     ver,
			Author:      auth,
		})
	}
	var active *string
	if curUID != "" {
		active = sp(curUID)
	}
	return ListResult{ActiveUID: active, Items: items}
}

// SelectActive persists and activates the requested character UID (or clears selection when empty).
func (s *Service) SelectActive(uid string) (ActiveSnapshot, error) {
	uid = strings.TrimSpace(uid)
	s.mu.Lock()
	pool := s.buildPoolLocked()
	setPref := s.setActivePref
	s.mu.Unlock()

	if uid != "" {
		found := false
		for _, c := range pool {
			if c.uid == uid {
				found = true
				break
			}
		}
		if !found {
			return ActiveSnapshot{}, ErrNotInstalled
		}
	}
	if setPref != nil {
		if err := setPref(uid); err != nil {
			return ActiveSnapshot{}, err
		}
	}
	s.Reload()
	return s.Active(), nil
}

// NewPluginConsumer returns a ContributionConsumer that keeps the enabled plugin
// character-pack pool synchronized with the plugin registry.
func (s *Service) NewPluginConsumer(reg pluginport.RegistryPort) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "character-pool",
		Fn: func(_ context.Context, _ []pluginport.InstalledPlugin, _ *pluginport.PluginScope) error {
			if s == nil || reg == nil {
				return nil
			}
			assets := reg.ActiveCharacterAssets()
			sources := make([]PluginCharacterSource, 0, len(assets))
			for _, item := range assets {
				sources = append(sources, PluginCharacterSource{
					PluginID:   item.PluginID,
					Entry:      item.Entry,
					AbsPath:    item.AbsPath,
					PreviewURL: item.PreviewURL,
					Version:    item.Version,
					Author:     item.Author,
				})
			}
			s.SetPluginCharacters(sources)
			return nil
		},
	}
}
