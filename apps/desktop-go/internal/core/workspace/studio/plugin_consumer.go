package studio

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

// NewPluginConsumer returns a ContributionConsumer that keeps Studio's enabled plugin
// surface inventory synchronized via plugins.ContributionRegistry (A1).
func (s *Service) NewPluginConsumer(pluginSvc *plugins.Service) plugins.ContributionConsumer {
	return plugins.ContributionConsumerFunc{
		KindName: "studio",
		Fn: func(_ context.Context, _ []plugins.InstalledPlugin, _ *plugins.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			s.SetPluginStudios(pluginSvc.ActiveStudioAssets())
			return nil
		},
	}
}
