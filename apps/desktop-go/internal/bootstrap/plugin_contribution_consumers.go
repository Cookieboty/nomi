package bootstrap

import (
	"path/filepath"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/extensions"
)

// wirePluginContributionConsumers connects enabled-plugin MCP servers and character
// packs to the services that actually serve them. The shell bundle does not own
// those services, so the callback is registered here after domains are ready and
// then run once for plugins that were already enabled during foundation startup.
func (a *bootstrapApp) wirePluginContributionConsumers() {
	if a.bundle == nil || a.bundle.Plugins == nil {
		return
	}
	apply := func() {
		if a.b8.Ext != nil {
			assets := a.bundle.Plugins.ActiveMcpAssets()
			inputs := make([]extensions.PluginMcpInput, 0, len(assets))
			for _, asset := range assets {
				inputs = append(inputs, extensions.PluginMcpInput{
					PluginID: asset.PluginID,
					Entry:    asset.Entry,
					RawJSON:  asset.RawJSON,
					Dir:      asset.Dir,
				})
			}
			a.b8.Ext.SetPluginMcpServers(inputs)
		}
		if a.charSvc != nil {
			root := ""
			for _, asset := range a.bundle.Plugins.ActiveCharacterAssets() {
				if asset.AbsPath == "" {
					continue
				}
				if _, err := filepath.Abs(asset.AbsPath); err != nil {
					continue
				}
				root = asset.AbsPath
				break
			}
			a.charSvc.SetPluginPack(root)
		}
	}
	a.bundle.OnPluginSync = append(a.bundle.OnPluginSync, apply)
	apply()
}
