package harness

import (
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

var (
	pluginMcpMu       sync.RWMutex
	pluginMcpProvider func(tabID, backend string, readOnly bool) []*McpLaunch
)

// SetPluginMcpProvider registers a host-wide callback providing enabled plugin MCP launches per CLI backend.
func SetPluginMcpProvider(fn func(tabID, backend string, readOnly bool) []*McpLaunch) {
	pluginMcpMu.Lock()
	pluginMcpProvider = fn
	pluginMcpMu.Unlock()
}

// pluginMcps returns enabled plugin-contributed MCP launches shared with this CLI backend.
// Read-only plan mode excludes external plugin MCP servers to preserve read-only guarantees.
func (o *Orchestrator) pluginMcps(tab *util.Obj) []*McpLaunch {
	fn := o.d.PluginMcps
	if fn == nil {
		pluginMcpMu.RLock()
		fn = pluginMcpProvider
		pluginMcpMu.RUnlock()
	}
	if fn == nil {
		return nil
	}
	backend := str(tab, "backend")
	if builtin.InteractiveOnly(backend) {
		return nil
	}
	readOnly := str(tab, "permissionMode") == "plan"
	if readOnly {
		return nil
	}
	list := fn(str(tab, "id"), backend, readOnly)
	if len(list) == 0 {
		return nil
	}
	out := make([]*McpLaunch, 0, len(list))
	seen := map[string]bool{
		"nomi-computer": true,
		"nomi-context":  true,
		"nomi-swarm":    true,
	}
	for _, m := range list {
		if m == nil || strings.TrimSpace(m.Name) == "" {
			continue
		}
		if seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		out = append(out, m)
	}
	return out
}

// SanitizePluginMcpName maps a plugin/server identifier into a collision-free CLI MCP server name.
func SanitizePluginMcpName(pluginID, serverID string) string {
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
				return r
			case r >= 'A' && r <= 'Z':
				return r - 'A' + 'a'
			default:
				return '_'
			}
		}, strings.TrimSpace(s))
	}
	p := clean(pluginID)
	sv := clean(serverID)
	if p == "" {
		p = "ext"
	}
	if sv == "" {
		sv = "mcp"
	}
	name := "nomi_plugin_" + p + "_" + sv
	if len(name) > 56 {
		name = name[:56]
	}
	return name
}
