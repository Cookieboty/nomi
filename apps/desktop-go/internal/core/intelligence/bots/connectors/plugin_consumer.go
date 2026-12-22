package connectors

import (
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

// NewPluginConsumer returns a ContributionConsumer that registers plugin connector
// presets with secrets scrubbed and Enabled locked to false (A1).
func (m *Manager) NewPluginConsumer(pluginSvc pluginport.RegistryPort) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "connectors",
		Fn: func(_ context.Context, _ []pluginport.InstalledPlugin, _ *pluginport.PluginScope) error {
			if m == nil || pluginSvc == nil {
				return nil
			}
			connAssets := pluginSvc.ActiveConnectorAssets()
			presets := make([]ConnectorCreateInput, 0, len(connAssets))
			for _, asset := range connAssets {
				var in ConnectorCreateInput
				if err := json.Unmarshal([]byte(asset.RawJSON), &in); err != nil {
					log.Printf("[plugins] connector asset %s/%s invalid json: %v", asset.PluginID, asset.Entry, err)
					continue
				}
				if in.Provider != ProviderWebhook && in.Provider != ProviderGitHub && in.Provider != ProviderEmail {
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
				in.Secret = ""
				in.WebhookSecret = ""
				in.Enabled = false
				presets = append(presets, in)
			}
			m.SetPluginPresets(presets)
			return nil
		},
	}
}
