package extagents

import (
	"context"
	"encoding/json"
	"log"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

// NewPluginConsumer returns a ContributionConsumer that reconciles enabled plugins'
// ACP/HTTP external agent driver contributions with strict permission and protocol locks (A1).
func (s *Service) NewPluginConsumer(pluginSvc pluginport.RegistryPort) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "extagents",
		Fn: func(_ context.Context, _ []pluginport.InstalledPlugin, _ *pluginport.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			agentAssets := pluginSvc.ActiveAgentAssets()
			installedMap := pluginport.BuildPluginMap(pluginSvc.List())
			extList := make([]ExternalAgentDriver, 0)
			for _, asset := range agentAssets {
				if asset.Type != "acp" && asset.Type != "http" {
					continue
				}
				p, ok := installedMap[asset.PluginID]
				if !ok || !p.Enabled || p.Error != "" {
					continue
				}
				var rawDriver ExternalAgentDriver
				if err := json.Unmarshal([]byte(asset.RawJSON), &rawDriver); err != nil {
					log.Printf("[plugin-sync] skip invalid agent JSON for %s/%s: %v", asset.PluginID, asset.Entry, err)
					continue
				}
				if asset.Type == "http" {
					if rawDriver.Protocol != "" && rawDriver.Protocol != ProtocolHTTPOpenAI && rawDriver.Protocol != ProtocolHTTPSSE {
						log.Printf("[plugin-sync] reject protocol %q for http agent %s/%s", rawDriver.Protocol, asset.PluginID, asset.Entry)
						continue
					}
					if rawDriver.Protocol == "" {
						rawDriver.Protocol = ProtocolHTTPOpenAI
					}
					rawDriver.Command = ""
					rawDriver.Args = nil
					rawDriver.Env = nil
					rawDriver.AllowLoopback = false
				} else {
					if p.Tier != pluginport.TierNative || !pluginport.HasGrantedPermission(p, "cli:spawn") {
						log.Printf("[plugin-sync] reject acp agent %s/%s without native cli:spawn grant", asset.PluginID, asset.Entry)
						continue
					}
					if rawDriver.Protocol != "" && rawDriver.Protocol != ProtocolACP {
						log.Printf("[plugin-sync] reject protocol %q for acp agent %s/%s", rawDriver.Protocol, asset.PluginID, asset.Entry)
						continue
					}
					rawDriver.Protocol = ProtocolACP
					rawDriver.Endpoint = ""
					rawDriver.Headers = nil
					rawDriver.AllowLoopback = false
				}
				rawDriver.Source = "plugin:" + asset.PluginID
				rawDriver.Enabled = false
				if rawDriver.ID == "" {
					rawDriver.ID = strings.ReplaceAll(asset.PluginID, ".", "-")
				}
				extList = append(extList, rawDriver)
			}
			s.SetPluginDrivers(extList)
			return nil
		},
	}
}
