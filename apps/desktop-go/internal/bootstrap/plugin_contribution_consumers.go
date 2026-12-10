package bootstrap

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/extensions"
)

// wirePluginContributionConsumers connects enabled-plugin MCP servers, character
// packs, and Bot blueprints to the services that actually serve them.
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
		if a.b8.Bots != nil {
			botAssets := a.bundle.Plugins.ActiveBotAssets()
			templates := make([]bots.BotTemplate, 0, len(botAssets))
			for _, asset := range botAssets {
				var tpl bots.BotTemplate
				if err := json.Unmarshal([]byte(asset.RawData), &tpl); err == nil && len(tpl.Bots) > 0 {
					if tpl.ID == "" {
						tpl.ID = asset.PluginID + ":" + strings.TrimSuffix(filepath.Base(asset.Entry), filepath.Ext(asset.Entry))
					}
					tpl.Source = "plugin:" + asset.PluginID
					tpl.PluginID = asset.PluginID
					templates = append(templates, tpl)
					continue
				}
				var single bots.BotSpec
				if err := json.Unmarshal([]byte(asset.RawData), &single); err == nil && single.Name != "" {
					single.Source = "plugin:" + asset.PluginID
					id := asset.PluginID + ":" + strings.TrimSuffix(filepath.Base(asset.Entry), filepath.Ext(asset.Entry))
					templates = append(templates, bots.BotTemplate{
						ID:          id,
						Name:        single.Name,
						Description: single.Description,
						Category:    "custom",
						Source:      "plugin:" + asset.PluginID,
						PluginID:    asset.PluginID,
						Bots:        []bots.BotSpec{single},
					})
				}
			}
			a.b8.Bots.SetPluginTemplates(templates)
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
