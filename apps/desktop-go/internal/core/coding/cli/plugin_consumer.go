package cli

import (
	"context"
	"encoding/json"
	"log"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/builtin"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/declarative"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

// NewAcpCliPluginConsumer registers declarative "acp-cli" contributions from enabled
// TierNative plugins that hold the "cli:spawn" permission grant.
func NewAcpCliPluginConsumer(
	reg pluginport.RegistryPort,
	host *CliPluginHost,
	onSynced func(),
) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "acp-cli",
		Fn: func(_ context.Context, active []pluginport.InstalledPlugin, _ *pluginport.PluginScope) error {
			if reg == nil {
				return nil
			}
			byID := pluginport.BuildPluginMap(active)
			var specs []declarative.Spec
			for _, asset := range reg.ActiveAgentAssets() {
				if asset.Type != "acp-cli" {
					continue
				}
				p, ok := byID[asset.PluginID]
				if !ok || p.Tier != pluginport.TierNative || !pluginport.HasGrantedPermission(p, "cli:spawn") {
					continue
				}
				raw := strings.TrimSpace(asset.RawJSON)
				if raw == "" {
					continue
				}
				if strings.HasPrefix(raw, "[") {
					var list []declarative.Spec
					if err := json.Unmarshal([]byte(raw), &list); err != nil {
						log.Printf("[acp-cli] plugin %s asset %s invalid JSON array: %v", asset.PluginID, asset.Entry, err)
						continue
					}
					specs = append(specs, list...)
				} else {
					var spec declarative.Spec
					if err := json.Unmarshal([]byte(raw), &spec); err != nil {
						log.Printf("[acp-cli] plugin %s asset %s invalid JSON: %v", asset.PluginID, asset.Entry, err)
						continue
					}
					specs = append(specs, spec)
				}
			}
			if errs := builtin.SyncDynamicPlugins(specs); len(errs) > 0 {
				for _, err := range errs {
					log.Printf("[acp-cli] skipped invalid spec: %v", err)
				}
			}
			if host != nil {
				host.ReloadDynamic()
			}
			if onSynced != nil {
				onSynced()
			}
			return nil
		},
	}
}
