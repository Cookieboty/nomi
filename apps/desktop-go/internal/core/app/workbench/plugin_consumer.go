package workbench

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

// NewPluginConsumer returns a ContributionConsumer that reconciles enabled plugins'
// layout presets and background overlays directly into this workbench Service (A1).
func (s *Service) NewPluginConsumer(pluginSvc *plugins.Service) plugins.ContributionConsumer {
	return plugins.ContributionConsumerFunc{
		KindName: "workbench",
		Fn: func(_ context.Context, _ []plugins.InstalledPlugin, _ *plugins.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			layoutAssets := pluginSvc.ActiveLayoutAssets()
			presets := make([]LayoutPreset, 0, len(layoutAssets))
			for _, asset := range layoutAssets {
				var preset LayoutPreset
				if err := json.Unmarshal([]byte(asset.RawJSON), &preset); err != nil {
					continue
				}
				orig := strings.TrimSpace(preset.ID)
				if orig == "" {
					orig = strings.TrimSuffix(filepath.Base(asset.Entry), filepath.Ext(asset.Entry))
				}
				preset.ID = "plugin." + asset.PluginID + "." + orig
				if strings.TrimSpace(preset.Name) == "" {
					preset.Name = preset.ID
				}
				presets = append(presets, preset)
			}

			bgAssets := pluginSvc.ActiveBackgroundAssets()
			var bg *BackgroundState
			bgSource := ""
			if len(bgAssets) > 0 {
				var parsed BackgroundState
				if err := json.Unmarshal([]byte(bgAssets[0].RawJSON), &parsed); err == nil {
					bg = &parsed
					bgSource = bgAssets[0].PluginID
				}
			}
			s.SetPluginWorkbench(presets, bg, bgSource)
			return nil
		},
	}
}
