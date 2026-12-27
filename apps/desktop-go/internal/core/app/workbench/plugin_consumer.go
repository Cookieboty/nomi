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
// Scoped backgrounds (e.g. character-scoped backgrounds) merge across all enabled plugins,
// while global background layers prefer the currently active theme's owning plugin when available.
func (s *Service) NewPluginConsumer(pluginSvc *plugins.Service, activeThemePluginID ...func() string) plugins.ContributionConsumer {
	var resolveThemePlugin func() string
	if len(activeThemePluginID) > 0 {
		resolveThemePlugin = activeThemePluginID[0]
	}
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
				preferred := ""
				if resolveThemePlugin != nil {
					preferred = strings.TrimSpace(resolveThemePlugin())
				}
				var mergedScoped []ScopedBackground
				var globalLayers []BackgroundLayer
				globalEnabled := false
				globalPicked := false
				globalPreferredMatched := false
				for _, asset := range bgAssets {
					var parsed BackgroundState
					if err := json.Unmarshal([]byte(asset.RawJSON), &parsed); err != nil {
						continue
					}
					for _, sc := range parsed.Scoped {
						origID := strings.TrimSpace(sc.ID)
						if origID == "" {
							origID = "scoped"
						}
						sc.ID = "plugin." + asset.PluginID + "." + origID
						mergedScoped = append(mergedScoped, sc)
					}
					if len(parsed.Layers) > 0 {
						if preferred != "" && asset.PluginID == preferred && !globalPreferredMatched {
							globalLayers = parsed.Layers
							globalEnabled = parsed.Enabled
							bgSource = asset.PluginID
							globalPicked = true
							globalPreferredMatched = true
						} else if !globalPicked {
							globalLayers = parsed.Layers
							globalEnabled = parsed.Enabled
							bgSource = asset.PluginID
							globalPicked = true
						}
					}
				}
				if globalPicked || len(mergedScoped) > 0 {
					bg = &BackgroundState{
						Enabled: globalEnabled || len(mergedScoped) > 0,
						Layers:  globalLayers,
						Scoped:  mergedScoped,
					}
				}
			}
			s.SetPluginWorkbench(presets, bg, bgSource)
			return nil
		},
	}
}
