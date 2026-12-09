package theme

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
)

const pluginThemeIDPrefix = "p"

func pluginThemeID(pluginID, entry string) string {
	sum := sha256.Sum256([]byte(pluginID + "\n" + entry))
	return pluginThemeIDPrefix + hex.EncodeToString(sum[:15])
}

// PluginThemeInput is raw theme JSON contributed by a plugin, keyed for stable IDs.
type PluginThemeInput struct {
	PluginID string
	Entry    string
	RawJSON  string
}

// SetPluginThemes replaces all plugin-managed custom themes (IDs matching p + 30 hex)
// with the provided set. Themes that fail validation are skipped. When applyFirst is true and
// at least one theme was installed, the active preference switches to that theme.
func (s *Service) SetPluginThemes(inputs []PluginThemeInput, applyFirst bool) {
	wanted := make(map[string]Custom, len(inputs))
	order := make([]string, 0, len(inputs))
	for _, in := range inputs {
		id := pluginThemeID(in.PluginID, in.Entry)
		c, err := ParsePack([]byte(in.RawJSON))
		if err != nil {
			continue
		}
		// Drop backgrounds that point at chat-asset URLs we cannot re-stage from a plugin pack.
		if c.Background != nil && strings.HasPrefix(c.Background.Image, BackgroundURLPrefix) {
			c.Background = nil
		}
		c.ID = id
		wanted[id] = c
		order = append(order, id)
	}

	s.mu.Lock()
	for id, c := range s.customs {
		if !isPluginThemeID(id) {
			continue
		}
		if _, ok := wanted[id]; ok {
			continue
		}
		_ = os.Remove(s.customFile(id))
		if c.Background != nil {
			if f := s.bgFile(c.Background.Image); f != "" {
				_ = os.Remove(f)
			}
		}
		delete(s.customs, id)
		if s.pref == CustomPrefix+id {
			s.pref = DefaultTheme
		}
	}
	for _, id := range order {
		c := wanted[id]
		prev := s.customs[id]
		_ = s.writeCustom(c)
		s.customs[id] = c
		if prev.Background != nil && (c.Background == nil || c.Background.Image != prev.Background.Image) {
			if f := s.bgFile(prev.Background.Image); f != "" {
				_ = os.Remove(f)
			}
		}
	}
	if applyFirst && len(order) > 0 {
		s.pref = CustomPrefix + order[0]
	}
	_ = s.persist()
	activeChanged := applyFirst && len(order) > 0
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
