package bootstrap

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
)

// wirePluginConsumers registers the remaining domain-owned ContributionConsumers
// (MCP extensions, Bots templates, Bot connectors, Character plugin pool), wires cross-CLI
// plugin sharing providers, and runs the single startup SyncConsumers pass (A1).
func (a *bootstrapApp) wirePluginConsumers() {
	if a.bundle == nil || a.bundle.Plugins == nil {
		return
	}
	pSvc := a.bundle.Plugins
	cli.SetPluginSlashProvider(func(backend string) []cli.PluginSlashEntry { return cli.BuildPluginSlashEntries(pSvc, backend, pSvc.IsSharedWithCli) })
	pSvc.RegisterConsumer(pSvc.NewToolConsumer(a.toolRegistry, setDynamicContextMcpTools))
	if a.b8 != nil {
		if a.b8.Ext != nil {
			extSvc := a.b8.Ext
			pSvc.RegisterConsumer(extSvc.NewPluginConsumer(pSvc))
			if pp := extSvc.Plugins(); pp != nil {
				pSvc.RegisterConsumer(pp.NewWorkbenchProviderConsumer(pSvc))
			}
			harness.SetPluginMcpProvider(func(_, backend string, readOnly bool) []*harness.McpLaunch {
				if readOnly {
					return nil
				}
				var out []*harness.McpLaunch
				for _, sp := range extSvc.ActiveCliPluginMcpSpecs(backend, pSvc.IsSharedWithCli) {
					out = append(out, &harness.McpLaunch{Name: harness.SanitizePluginMcpName(sp.PluginID, sp.ServerID), Command: sp.Command, Args: sp.Args, URL: sp.URL})
				}
				return out
			})
		}
		if a.b8.Bots != nil {
			pSvc.RegisterConsumer(a.b8.Bots.NewPluginConsumer(pSvc))
		}
		if a.b8.BotConnectors != nil {
			pSvc.RegisterConsumer(a.b8.BotConnectors.NewPluginConsumer(pSvc))
		}
	}
	if a.charSvc != nil {
		pSvc.RegisterConsumer(a.charSvc.NewPluginConsumer(pSvc))
	}
	pSvc.SyncConsumers()
}
