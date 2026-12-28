package extensions

import (
	"slices"
	"strings"
)

// CliPluginMcpSpec describes an enabled plugin-contributed MCP server safe to inject into Coding CLIs.
type CliPluginMcpSpec struct {
	PluginID  string
	ServerID  string
	Name      string
	Transport string // stdio | http | sse
	Command   string
	Args      []string
	URL       string
	Env       map[string]string
	Headers   map[string]string
}

// ActiveCliPluginMcpSpecs returns user-enabled plugin MCP servers permitted for the given CLI backend.
func (s *Service) ActiveCliPluginMcpSpecs(backend string, allow func(pluginID, backend string) bool) []CliPluginMcpSpec {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	servers := make([]McpServerEntry, 0, len(s.pluginServers))
	for _, e := range s.pluginServers {
		if e == nil || e.Origin != "plugin" || !e.Enabled {
			continue
		}
		cp := *e
		cp.Args = slices.Clone(e.Args)
		servers = append(servers, cp)
	}
	s.mu.Unlock()

	out := make([]CliPluginMcpSpec, 0, len(servers))
	for _, e := range servers {
		if allow != nil && !allow(e.PluginID, backend) {
			continue
		}
		if e.Transport == "stdio" && strings.TrimSpace(e.Command) == "" {
			continue
		}
		if (e.Transport == "http" || e.Transport == "sse") && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(e.URL)), "https://") {
			continue
		}
		out = append(out, CliPluginMcpSpec{
			PluginID:  e.PluginID,
			ServerID:  e.ID,
			Name:      e.Name,
			Transport: e.Transport,
			Command:   e.Command,
			Args:      e.Args,
			URL:       e.URL,
			Env:       e.Env,
			Headers:   e.Headers,
		})
	}
	return out
}
