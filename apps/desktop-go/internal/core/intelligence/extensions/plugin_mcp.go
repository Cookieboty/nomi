package extensions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"hash"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
)

// PluginMcpInput is one MCP server JSON file contributed by an enabled plugin.
type PluginMcpInput struct {
	PluginID string
	Entry    string
	RawJSON  string
	// Dir is the directory containing the MCP JSON, used to resolve relative commands.
	Dir string
}

func (s *Service) pluginEnabledPath() string {
	return filepath.Join(s.d.Root, "plugin-mcp-enabled.json")
}

func (s *Service) loadPluginEnabledLocked() map[string]bool {
	if s.pluginEnabled != nil {
		return s.pluginEnabled
	}
	s.pluginEnabled = map[string]bool{}
	b, err := os.ReadFile(s.pluginEnabledPath())
	if err != nil {
		return s.pluginEnabled
	}
	_ = json.Unmarshal(b, &s.pluginEnabled)
	if s.pluginEnabled == nil {
		s.pluginEnabled = map[string]bool{}
	}
	return s.pluginEnabled
}

func (s *Service) savePluginEnabledLocked() error {
	b, err := json.MarshalIndent(s.pluginEnabled, "", "  ")
	if err != nil {
		return err
	}
	return utils.WritePrivateFileAtomic(s.pluginEnabledPath(), b)
}

func writeSortedMapFingerprint(h hash.Hash, m map[string]string) {
	if len(m) == 0 {
		h.Write([]byte{0})
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		h.Write([]byte(k))
		h.Write([]byte{'='})
		h.Write([]byte(m[k]))
		h.Write([]byte{0})
	}
}

func pluginServerFingerprint(e McpServerEntry) string {
	h := sha256.New()
	h.Write([]byte(e.Transport))
	h.Write([]byte{0})
	h.Write([]byte(e.Command))
	h.Write([]byte{0})
	h.Write([]byte(strings.Join(e.Args, "\x00")))
	h.Write([]byte{0})
	h.Write([]byte(e.URL))
	h.Write([]byte{0})
	h.Write([]byte(e.OAuthClientID))
	h.Write([]byte{0})
	h.Write([]byte(e.Trust))
	h.Write([]byte{0})
	writeSortedMapFingerprint(h, e.Env)
	h.Write([]byte{0})
	writeSortedMapFingerprint(h, e.Headers)
	return hex.EncodeToString(h.Sum(nil))
}

func pluginServerStateKey(pluginID string, e McpServerEntry) string {
	return pluginID + "/" + e.ID + "#" + pluginServerFingerprint(e)
}

func (s *Service) pluginEnableKey(e *McpServerEntry) string {
	if s.pluginEnableKeys != nil {
		if k, ok := s.pluginEnableKeys[e.ID]; ok && k != "" {
			return k
		}
	}
	return pluginServerStateKey("unknown", *e)
}

// SetPluginMcpServers replaces MCP servers contributed by enabled plugins.
// They are listed beside user servers but are not written into mcp.json, so
// disabling the plugin removes them. New plugin servers stay disabled until the
// user turns them on; that choice is keyed by pluginId/serverId#sha256(cmd/url).
func (s *Service) SetPluginMcpServers(inputs []PluginMcpInput) {
	s.mu.Lock()
	enabled := s.loadPluginEnabledLocked()
	taken := map[string]bool{}
	for _, e := range s.servers {
		taken[e.ID] = true
	}
	next := make([]*McpServerEntry, 0, len(inputs))
	nextKeys := make(map[string]string, len(inputs))
	for _, in := range inputs {
		entries := parsePluginMcpJSON(in.RawJSON, taken)
		for i := range entries {
			e := entries[i]
			e.Origin = "plugin"
			e.PluginID = in.PluginID
			// Plugin-contributed MCP servers must never bypass user confirmation via "auto" trust.
			e.Trust = "ask"
			if in.Dir != "" && e.Transport == "stdio" && e.Command != "" && !filepath.IsAbs(e.Command) && strings.ContainsAny(e.Command, `/\`) {
				cand := filepath.Join(in.Dir, filepath.FromSlash(e.Command))
				if st, err := os.Stat(cand); err == nil && !st.IsDir() {
					e.Command = cand
				}
			}
			key := pluginServerStateKey(in.PluginID, e)
			e.Enabled = enabled[key]
			taken[e.ID] = true
			nextKeys[e.ID] = key
			cp := e
			next = append(next, &cp)
		}
	}
	nextByID := make(map[string]*McpServerEntry, len(next))
	for _, e := range next {
		nextByID[e.ID] = e
	}
	toDisconnect := []string{}
	seenDisconnect := make(map[string]bool)
	for _, old := range s.pluginServers {
		if seenDisconnect[old.ID] {
			continue
		}
		nxt := nextByID[old.ID]
		liveStatus := s.live[old.ID].Status
		shouldDisconnect := nxt == nil ||
			s.pluginEnableKeys[old.ID] != nextKeys[old.ID] ||
			(!nxt.Enabled && (old.Enabled || (liveStatus != "" && liveStatus != "off")))
		if shouldDisconnect {
			seenDisconnect[old.ID] = true
			toDisconnect = append(toDisconnect, old.ID)
		}
	}
	s.pluginServers = next
	s.pluginEnableKeys = nextKeys
	s.mu.Unlock()
	for _, id := range toDisconnect {
		s.Disconnect(context.Background(), id)
	}
	s.mu.Lock()
	s.changed()
	s.mu.Unlock()
}

func parsePluginMcpJSON(raw string, taken map[string]bool) []McpServerEntry {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if list, err := ParseImport(raw, keysOf(taken)); err == nil && len(list) > 0 {
		return list
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return nil
	}
	e, err := SanitizeServer(obj, taken)
	if err != nil {
		return nil
	}
	return []McpServerEntry{e}
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func (s *Service) allServersLocked() []*McpServerEntry {
	out := make([]*McpServerEntry, 0, len(s.servers)+len(s.pluginServers))
	out = append(out, s.servers...)
	out = append(out, s.pluginServers...)
	return out
}
