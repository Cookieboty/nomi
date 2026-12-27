package shellhandlers

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

func registerShellPluginConsumers(b *Bundle) {
	if b == nil || b.Plugins == nil {
		return
	}
	if b.CustomAgents != nil {
		b.Plugins.RegisterConsumer(b.CustomAgents.NewPluginConsumer(b.Plugins))
	}
	if b.ExtAgents != nil {
		b.Plugins.RegisterConsumer(b.ExtAgents.NewPluginConsumer(b.Plugins))
	}
	if b.Hooks != nil {
		b.Plugins.RegisterConsumer(b.Hooks.NewPluginConsumer(b.Plugins))
	}
	if b.Workbench != nil {
		var activeThemePlugin func() string
		if b.Theme != nil {
			activeThemePlugin = b.Theme.ActivePluginID
		}
		b.Plugins.RegisterConsumer(b.Workbench.NewPluginConsumer(b.Plugins, activeThemePlugin))
	}
	if b.Theme != nil {
		b.Plugins.RegisterConsumer(b.Theme.NewPluginConsumer(b.Plugins))
	}
	if b.Studio != nil {
		b.Plugins.RegisterConsumer(b.Studio.NewPluginConsumer(b.Plugins))
	}
	b.Plugins.RegisterConsumer(plugins.NewSkillsConsumer(b.Plugins))
	b.Plugins.RegisterConsumer(plugins.NewCharacterRegistryConsumer(b.Plugins))
}
