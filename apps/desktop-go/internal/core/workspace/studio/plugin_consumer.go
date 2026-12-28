package studio

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

// NewPluginConsumer returns a ContributionConsumer that keeps Studio's enabled plugin
// surface inventory synchronized via plugins.ContributionRegistry (A1).
func (s *Service) NewPluginConsumer(pluginSvc pluginport.RegistryPort) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "studio",
		Fn: func(_ context.Context, _ []pluginport.InstalledPlugin, _ *pluginport.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			s.SetPluginStudios(pluginSvc.ActiveStudioAssets())
			s.SetPluginTemplates(ParsePluginStudioTemplates(pluginSvc.ActiveStudioTemplateAssets()))
			return nil
		},
	}
}
