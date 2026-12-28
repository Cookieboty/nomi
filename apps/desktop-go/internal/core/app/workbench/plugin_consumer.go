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
// Theme-suite plugins (plugins that contribute themes) only apply their layouts and
// backgrounds while their theme is the currently active theme; standalone layout or
// background plugins remain active across all themes.
func (s *Service) NewPluginConsumer(pluginSvc *plugins.Service, activeThemePluginID ...func() string) plugins.ContributionConsumer {
	var resolveThemePlugin func() string
	if len(activeThemePluginID) > 0 {
		resolveThemePlugin = activeThemePluginID[0]
	}
	return plugins.ContributionConsumerFunc{
		KindName: "workbench",
		Fn: func(_ context.Context, active []plugins.InstalledPlugin, _ *plugins.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			preferred := ""
			if resolveThemePlugin != nil {
				preferred = strings.TrimSpace(resolveThemePlugin())
			}
			themePlugins := map[string]bool{}
			for _, p := range active {
				if p.Enabled && p.Error == "" && len(p.Manifest.Contributes.Themes) > 0 {
					themePlugins[p.ID] = true
				}
			}
			if len(themePlugins) == 0 {
				for _, p := range pluginSvc.List() {
					if p.Enabled && p.Error == "" && len(p.Manifest.Contributes.Themes) > 0 {
						themePlugins[p.ID] = true
					}
				}
			}
			skipInactiveThemeSuite := func(pluginID string) bool {
				return themePlugins[pluginID] && pluginID != preferred
			}

			layoutAssets := pluginSvc.ActiveLayoutAssets()
			presets := make([]LayoutPreset, 0, len(layoutAssets))
			for _, asset := range layoutAssets {
				if skipInactiveThemeSuite(asset.PluginID) {
					continue
				}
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
				var mergedScoped []ScopedBackground
				var globalLayers []BackgroundLayer
				globalEnabled := false
				globalPicked := false
				globalPreferredMatched := false
				for _, asset := range bgAssets {
					if skipInactiveThemeSuite(asset.PluginID) {
						continue
					}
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
