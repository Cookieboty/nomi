package theme

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

const pluginThemeIDPrefix = "p"

var pluginBgImageRe = regexp.MustCompile(`^plugin://[a-z0-9][a-z0-9._-]{1,63}/[a-zA-Z0-9._/-]+\.(?:png|jpe?g|webp|svg)$`)

func pluginThemeID(pluginID, entry string) string {
	sum := sha256.Sum256([]byte(pluginID + "\n" + entry))
	return pluginThemeIDPrefix + hex.EncodeToString(sum[:15])
}

func isSafePluginBgURL(raw string) bool {
	if strings.Contains(raw, "..") {
		return false
	}
	rest, ok := strings.CutPrefix(raw, "plugin://")
	if !ok || strings.Contains(rest, "//") {
		return false
	}
	return pluginBgImageRe.MatchString(raw)
}

// PluginThemeInput is raw theme JSON contributed by a plugin, keyed for stable IDs.
type PluginThemeInput struct {
	PluginID   string
	Entry      string
	RawJSON    string
	PreviewURL string
}

// SetPluginThemes replaces the in-memory set of plugin-managed themes (never written to userData/themes/).
// Sync never hijacks the user's active theme unless applyFirst is explicitly requested.
// If the active theme belonged to a plugin that was removed or disabled, it falls back by light/dark polarity.
func (s *Service) SetPluginThemes(inputs []PluginThemeInput, applyFirst bool) {
	wanted := make(map[string]Custom, len(inputs))
	order := make([]string, 0, len(inputs))
	for _, in := range inputs {
		id := pluginThemeID(in.PluginID, in.Entry)
		c, err := parseJSON([]byte(in.RawJSON))
		if err != nil {
			continue
		}
		if c.Background != nil {
			if !isSafePluginBgURL(c.Background.Image) {
				c.Background = nil
			}
		}
		c.ID = id
		c.PluginID = in.PluginID
		c.Entry = in.Entry
		if in.PreviewURL != "" && isSafePluginBgURL(in.PreviewURL) {
			c.PreviewURL = in.PreviewURL
		}
		wanted[id] = c
		order = append(order, id)
	}

	s.mu.Lock()
	activeChanged := false
	if IsCustomPref(s.pref) {
		curID := s.pref[len(CustomPrefix):]
		if isPluginThemeID(curID) {
			if _, stillPresent := wanted[curID]; !stillPresent {
				prev := s.pluginThemes[curID]
				if prev.Base == "dark" {
					s.pref = "obsidian"
				} else {
					s.pref = DefaultTheme
				}
				_ = s.persist()
				activeChanged = true
			}
		}
	}
	s.pluginThemes = wanted
	if applyFirst && len(order) > 0 {
		s.pref = CustomPrefix + order[0]
		_ = s.persist()
		activeChanged = true
	}
	st := s.stateLocked()
	s.mu.Unlock()
	if activeChanged {
		s.syncAppearance()
	}
	if s.emit != nil {
		s.emit(st)
	}
}

func isPluginThemeID(id string) bool {
	if len(id) != 31 || !strings.HasPrefix(id, pluginThemeIDPrefix) {
		return false
	}
	for _, r := range id[1:] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
