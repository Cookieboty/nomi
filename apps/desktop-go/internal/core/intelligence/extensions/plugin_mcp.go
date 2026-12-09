package extensions

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

func (s *Service) savePluginEnabledLocked() {
	b, err := json.MarshalIndent(s.pluginEnabled, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(s.pluginEnabledPath(), b, 0o600)
}

// SetPluginMcpServers replaces MCP servers contributed by enabled plugins.
// They are listed beside user servers but are not written into mcp.json, so
// disabling the plugin removes them. New plugin servers stay disabled until the
// user turns them on; that choice is remembered in plugin-mcp-enabled.json.
func (s *Service) SetPluginMcpServers(inputs []PluginMcpInput) {
	s.mu.Lock()
	enabled := s.loadPluginEnabledLocked()
	taken := map[string]bool{}
	for _, e := range s.servers {
		taken[e.ID] = true
	}
	next := make([]*McpServerEntry, 0, len(inputs))
	for _, in := range inputs {
		entries := parsePluginMcpJSON(in.RawJSON, taken)
		for i := range entries {
			e := entries[i]
			e.Origin = "plugin"
			e.Enabled = enabled[e.ID]
			if in.Dir != "" && e.Transport == "stdio" && e.Command != "" && !filepath.IsAbs(e.Command) && strings.ContainsAny(e.Command, `/\`) {
				cand := filepath.Join(in.Dir, filepath.FromSlash(e.Command))
				if st, err := os.Stat(cand); err == nil && !st.IsDir() {
					e.Command = cand
				}
			}
			taken[e.ID] = true
			cp := e
			next = append(next, &cp)
		}
	}
	removed := []string{}
	keep := map[string]bool{}
	for _, e := range next {
		keep[e.ID] = true
	}
	for _, e := range s.pluginServers {
		if !keep[e.ID] {
			removed = append(removed, e.ID)
		}
	}
	s.pluginServers = next
	s.mu.Unlock()
	for _, id := range removed {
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
