package harness

import (
	"testing"

	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestPluginMcpsRespectsPlanModeAndSanitizesNames(t *testing.T) {
	called := 0
	o := &Orchestrator{d: Deps{
		PluginMcps: func(_, backend string, _ bool) []*McpLaunch {
			called++
			return []*McpLaunch{
				{Name: "nomi-context", Command: "/bad"},
				{Name: SanitizePluginMcpName("acme.linear", "srv-1"), Command: "/bin/linear"},
			}
		},
	}}

	// plan mode must skip external plugin MCP servers
	planTab := util.NewObj("id", "t1", "backend", "claude", "permissionMode", "plan")
	if got := o.pluginMcps(planTab); len(got) != 0 || called != 0 {
		t.Fatalf("expected 0 launches in plan mode, got %d (called=%d)", len(got), called)
	}

	// normal mode injects plugin MCP and drops reserved host name collisions
	normalTab := util.NewObj("id", "t2", "backend", "claude", "permissionMode", "manual")
	got := o.pluginMcps(normalTab)
	if len(got) != 1 || got[0].Name != "nomi_plugin_acme_linear_srv_1" {
		t.Fatalf("unexpected plugin MCP launches: %+v", got)
	}
}
