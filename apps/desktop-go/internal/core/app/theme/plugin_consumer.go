package theme

import (
	"context"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

// NewPluginConsumer returns a ContributionConsumer that reconciles enabled plugins'
// theme contributions directly into this theme Service (A1).
func (s *Service) NewPluginConsumer(pluginSvc *plugins.Service) plugins.ContributionConsumer {
	return plugins.ContributionConsumerFunc{
		KindName: "themes",
		Fn: func(_ context.Context, _ []plugins.InstalledPlugin, _ *plugins.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			assets := pluginSvc.ActiveThemeAssets()
			inputs := make([]PluginThemeInput, 0, len(assets))
			for _, a := range assets {
				inputs = append(inputs, PluginThemeInput{
					PluginID: a.PluginID,
					Entry:    a.Entry,
					RawJSON:  a.RawJSON,
				})
			}
			applyFirst := false
			st := s.Get()
			if st.Pref == DefaultTheme || st.Pref == "" {
				applyFirst = len(inputs) > 0
			}
			s.SetPluginThemes(inputs, applyFirst)
			return nil
		},
	}
}
