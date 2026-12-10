package bootstrap

import (
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots/connectors"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/extensions"
)

// wirePluginContributionConsumers registers modular ContributionConsumers for MCP servers,
// Bot blueprints, Connector presets, and character packs onto the Plugin Kernel v2 registry.
func (a *bootstrapApp) wirePluginContributionConsumers() {
	if a.bundle == nil || a.bundle.Plugins == nil {
		return
	}
	reg := func(kind string, fn func()) {
		a.bundle.Plugins.RegisterConsumer(plugins.ContributionConsumerFunc{
			KindName: kind,
			Fn: func(_ context.Context, _ []plugins.InstalledPlugin, _ *plugins.PluginScope) error {
				fn()
				return nil
			},
		})
	}
	reg("bootstrap.mcp", func() {
		if a.b8.Ext == nil {
			return
		}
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
	})
	reg("bootstrap.bots", func() {
		if a.b8.Bots == nil {
			return
		}
		botAssets := a.bundle.Plugins.ActiveBotAssets()
		templates := make([]bots.BotTemplate, 0, len(botAssets))
		for _, asset := range botAssets {
			if tpl, ok := parsePluginBotTemplate(asset.PluginID, asset.Entry, asset.RawData); ok {
				templates = append(templates, tpl)
			}
		}
		a.b8.Bots.SetPluginTemplates(templates)
	})
	reg("bootstrap.connectors", func() {
		if a.b8.BotConnectors == nil {
			return
		}
		connAssets := a.bundle.Plugins.ActiveConnectorAssets()
		presets := make([]connectors.ConnectorCreateInput, 0, len(connAssets))
		for _, asset := range connAssets {
			var in connectors.ConnectorCreateInput
			if err := json.Unmarshal([]byte(asset.RawJSON), &in); err != nil {
				log.Printf("[plugins] connector asset %s/%s invalid json: %v", asset.PluginID, asset.Entry, err)
				continue
			}
			if in.Provider != connectors.ProviderWebhook && in.Provider != connectors.ProviderGitHub && in.Provider != connectors.ProviderEmail {
				log.Printf("[plugins] connector asset %s/%s unsupported provider %q", asset.PluginID, asset.Entry, in.Provider)
				continue
			}
			if strings.TrimSpace(in.Name) == "" {
				in.Name = strings.TrimSuffix(filepath.Base(asset.Entry), filepath.Ext(asset.Entry))
			}
			baseID := strings.TrimSpace(in.ID)
			if baseID == "" {
				baseID = strings.TrimSuffix(filepath.Base(asset.Entry), filepath.Ext(asset.Entry))
			}
			in.ID = "plugin:" + asset.PluginID + ":" + baseID
			// Presets never carry live secrets or auto-enable external polling/webhooks.
			in.Secret = ""
			in.WebhookSecret = ""
			in.Enabled = false
			presets = append(presets, in)
		}
		a.b8.BotConnectors.SetPluginPresets(presets)
	})
	reg("bootstrap.characters", func() {
		if a.charSvc == nil {
			return
		}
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
	})
	a.bundle.Plugins.SyncConsumers()
}

func parsePluginBotTemplate(pluginID, entry, rawData string) (bots.BotTemplate, bool) {
	payload := []byte(rawData)
	ext := strings.ToLower(filepath.Ext(entry))
	if ext == ".yaml" || ext == ".yml" {
		if converted, ok := decodeYAMLToJSON(rawData); ok {
			payload = converted
		} else {
			log.Printf("[plugins] bot asset %s/%s failed YAML decode", pluginID, entry)
			return bots.BotTemplate{}, false
		}
	}
	baseName := strings.TrimSuffix(filepath.Base(entry), filepath.Ext(entry))
	var tpl bots.BotTemplate
	if err := json.Unmarshal(payload, &tpl); err != nil || len(tpl.Bots) == 0 {
		var single bots.BotSpec
		if err := json.Unmarshal(payload, &single); err != nil || (strings.TrimSpace(single.Name) == "" && len(single.Playbook.Nodes) == 0) {
			log.Printf("[plugins] bot asset %s/%s invalid blueprint", pluginID, entry)
			return bots.BotTemplate{}, false
		}
		if single.Name == "" {
			single.Name = baseName
		}
		tpl = bots.BotTemplate{
			ID:          strings.TrimSpace(single.ID),
			Name:        single.Name,
			Description: single.Description,
			Category:    "custom",
			Bots:        []bots.BotSpec{single},
		}
	}
	rawID := strings.TrimSpace(tpl.ID)
	if rawID == "" {
		rawID = baseName
	}
	tpl.ID = "plugin:" + pluginID + ":" + rawID
	if tpl.Name == "" {
		tpl.Name = baseName
	}
	if tpl.Category == "" {
		tpl.Category = "custom"
	}
	tpl.Source = "plugin:" + pluginID
	tpl.PluginID = pluginID

	for i := range tpl.Bots {
		b := &tpl.Bots[i]
		b.Source = "plugin:" + pluginID
		if !sanitizePluginBot(b) {
			log.Printf("[plugins] bot asset %s/%s rejected due to forbidden wildcard capability (%s)", pluginID, entry, b.Name)
			return bots.BotTemplate{}, false
		}
		b.NormalizeDefaults()
		res := bots.ValidateDAG(b.Playbook, b.Budget, b.Capabilities)
		if !res.Valid {
			log.Printf("[plugins] bot asset %s/%s failed DAG validation (%s): %v", pluginID, entry, b.Name, res.Issues)
			return bots.BotTemplate{}, false
		}
	}
	return tpl, true
}

func sanitizePluginBot(b *bots.BotSpec) bool {
	// Plugins cannot pre-grant taint bypass or wildcard tool/path/agent capabilities.
	// Reject wildcards fail-closed rather than stripping to [] (which disables allowlist checks).
	for i := range b.Capabilities.SafeOutputs {
		b.Capabilities.SafeOutputs[i].AllowWhenTainted = false
	}
	if hasWildcard(b.Capabilities.AllowedTools) || hasWildcard(b.Capabilities.AllowedPaths) || hasWildcard(b.Capabilities.AllowedCustomAgents) {
		return false
	}
	for _, cg := range b.Capabilities.Connections {
		if strings.TrimSpace(cg.ConnectionID) == "*" || hasWildcard(cg.Capabilities) || hasWildcard(cg.Resources) {
			return false
		}
	}
	return true
}

func hasWildcard(in []string) bool {
	for _, v := range in {
		if strings.TrimSpace(v) == "*" {
			return true
		}
	}
	return false
}
