package customagents

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

// NewPluginConsumer returns a ContributionConsumer that reconciles enabled plugins'
// custom agent contributions directly into this Service (A1).
func (s *Service) NewPluginConsumer(pluginSvc pluginport.RegistryPort) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "customagents",
		Fn: func(_ context.Context, _ []pluginport.InstalledPlugin, _ *pluginport.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			agentAssets := pluginSvc.ActiveAgentAssets()
			installedMap := pluginport.BuildPluginMap(pluginSvc.List())
			customList := make([]CustomAgent, 0)
			for _, asset := range agentAssets {
				if asset.Type != "custom" {
					continue
				}
				p, ok := installedMap[asset.PluginID]
				if !ok || !p.Enabled || p.Error != "" {
					continue
				}
				source := "plugin:" + asset.PluginID
				agent := CustomAgent{Enabled: true, Source: source}
				if err := json.Unmarshal([]byte(asset.RawJSON), &agent); err == nil {
					agent.Source = source
					if agent.ID == "" {
						agent.ID = strings.ReplaceAll(asset.PluginID, ".", "-")
					}
					customList = append(customList, agent)
				}
			}
			s.SetPluginAgents(customList)
			return nil
		},
	}
}
