package bootstrap

// wirePluginConsumers registers the remaining domain-owned ContributionConsumers
// (MCP extensions, Bots templates, Bot connectors, Character plugin pool) and runs the single startup SyncConsumers pass (A1).
func (a *bootstrapApp) wirePluginConsumers() {
	if a.bundle == nil || a.bundle.Plugins == nil {
		return
	}
	if a.b8 != nil {
		if a.b8.Ext != nil {
			a.bundle.Plugins.RegisterConsumer(a.b8.Ext.NewPluginConsumer(a.bundle.Plugins))
		}
		if a.b8.Bots != nil {
			a.bundle.Plugins.RegisterConsumer(a.b8.Bots.NewPluginConsumer(a.bundle.Plugins))
		}
		if a.b8.BotConnectors != nil {
			a.bundle.Plugins.RegisterConsumer(a.b8.BotConnectors.NewPluginConsumer(a.bundle.Plugins))
		}
	}
	if a.charSvc != nil {
		a.bundle.Plugins.RegisterConsumer(a.charSvc.NewPluginConsumer(a.bundle.Plugins))
	}
	a.bundle.Plugins.SyncConsumers()
}
