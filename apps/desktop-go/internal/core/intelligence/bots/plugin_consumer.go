package bots

import (
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

// NewPluginConsumer returns a ContributionConsumer that decodes, validates, and
// syncs enabled plugin Bot blueprints directly into this Service (A1).
func (s *Service) NewPluginConsumer(pluginSvc pluginport.RegistryPort) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "bots",
		Fn: func(_ context.Context, _ []pluginport.InstalledPlugin, _ *pluginport.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			botAssets := pluginSvc.ActiveBotAssets()
			wfAssets := pluginSvc.ActiveWorkflowAssets()
			templates := make([]BotTemplate, 0, len(botAssets)+len(wfAssets))
			for _, asset := range botAssets {
				if tpl, ok := ParsePluginBotTemplate(asset.PluginID, asset.Entry, asset.RawData); ok {
					templates = append(templates, tpl)
				}
			}
			for _, asset := range wfAssets {
				if tpl, ok := ParseWorkflowTemplate(asset.PluginID, asset.Entry, asset.RawData); ok {
					templates = append(templates, tpl)
				}
			}
			s.SetPluginTemplates(templates)
			return nil
		},
	}
}

// ParsePluginBotTemplate decodes JSON or YAML plugin bot blueprints and validates safety caps.
func ParsePluginBotTemplate(pluginID, entry, rawData string) (BotTemplate, bool) {
	payload := []byte(rawData)
	ext := strings.ToLower(filepath.Ext(entry))
	if ext == ".yaml" || ext == ".yml" {
		if converted, ok := decodeYAMLToJSON(rawData); ok {
			payload = converted
		} else {
			log.Printf("[plugins] bot asset %s/%s failed YAML decode", pluginID, entry)
			return BotTemplate{}, false
		}
	}
	baseName := strings.TrimSuffix(filepath.Base(entry), filepath.Ext(entry))
	var tpl BotTemplate
	if err := json.Unmarshal(payload, &tpl); err != nil || len(tpl.Bots) == 0 {
		var single BotSpec
		if err := json.Unmarshal(payload, &single); err != nil || (strings.TrimSpace(single.Name) == "" && len(single.Playbook.Nodes) == 0) {
			log.Printf("[plugins] bot asset %s/%s invalid blueprint", pluginID, entry)
			return BotTemplate{}, false
		}
		if single.Name == "" {
			single.Name = baseName
		}
		tpl = BotTemplate{
			ID:          strings.TrimSpace(single.ID),
			Name:        single.Name,
			Description: single.Description,
			Category:    "custom",
			Bots:        []BotSpec{single},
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
			return BotTemplate{}, false
		}
		b.NormalizeDefaults()
		res := ValidateDAG(b.Playbook, b.Budget, b.Capabilities)
		if !res.Valid {
			log.Printf("[plugins] bot asset %s/%s failed DAG validation (%s): %v", pluginID, entry, b.Name, res.Issues)
			return BotTemplate{}, false
		}
	}
	return tpl, true
}

func sanitizePluginBot(b *BotSpec) bool {
	// Plugin templates grant access only to their reviewed primary DAG.
	if len(b.Workflows) > 0 {
		return false
	}
	// Plugins cannot pre-grant taint bypass or wildcard tool/path/agent capabilities.
	for i := range b.Capabilities.SafeOutputs {
		b.Capabilities.SafeOutputs[i].AllowWhenTainted = false
	}
	if hasWildcardStr(b.Capabilities.AllowedTools) || hasWildcardStr(b.Capabilities.AllowedPaths) || hasWildcardStr(b.Capabilities.AllowedCustomAgents) {
		return false
	}
	for _, cg := range b.Capabilities.Connections {
		if strings.TrimSpace(cg.ConnectionID) == "*" || hasWildcardStr(cg.Capabilities) || hasWildcardStr(cg.Resources) {
			return false
		}
	}
	return true
}
