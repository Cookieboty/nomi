package extensions

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

// NewPluginConsumer returns a ContributionConsumer that reconciles enabled plugins'
// MCP server contributions directly into this extensions Service (A1).
func (s *Service) NewPluginConsumer(pluginSvc pluginport.RegistryPort) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "mcp",
		Fn: func(_ context.Context, _ []pluginport.InstalledPlugin, _ *pluginport.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			assets := pluginSvc.ActiveMcpAssets()
			inputs := make([]PluginMcpInput, 0, len(assets))
			for _, asset := range assets {
				inputs = append(inputs, PluginMcpInput{
					PluginID: asset.PluginID,
					Entry:    asset.Entry,
					RawJSON:  asset.RawJSON,
					Dir:      asset.Dir,
				})
			}
			s.SetPluginMcpServers(inputs)
			return nil
		},
	}
}
