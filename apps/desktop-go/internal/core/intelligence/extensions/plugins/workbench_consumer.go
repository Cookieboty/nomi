package plugins

import (
	"context"
	"encoding/json"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

// NewWorkbenchProviderConsumer registers declarative model-provider manifests contributed
// by unified .nomiplugin packages (contributes.providers) into this provider plugin Service.
func (s *Service) NewWorkbenchProviderConsumer(reg pluginport.RegistryPort) pluginport.ContributionConsumer {
	return pluginport.ContributionConsumerFunc{
		KindName: "providers",
		Fn: func(_ context.Context, _ []pluginport.InstalledPlugin, _ *pluginport.PluginScope) error {
			if s == nil || reg == nil {
				return nil
			}
			assets := reg.ActiveProviderAssets()
			s.mu.Lock()
			changed := false
			for _, asset := range assets {
				var m Manifest
				if err := json.Unmarshal([]byte(asset.RawJSON), &m); err != nil {
					continue
				}
				if err := ValidateManifest(m, asset.IconSVG); err != nil {
					s.logWarn("plugins: skip invalid workbench provider contribution", "plugin", asset.PluginID, "id", m.ID, "err", err)
					continue
				}
				if _, exists := s.bundles[m.ID]; exists {
					// Preserve explicit standalone provider installation if same ID exists.
					continue
				}
				mono := true
				if m.Icon != nil && m.Icon.Mono != nil {
					mono = *m.Icon.Mono
				}
				s.bundles[m.ID] = BundlePayload{
					SchemaVersion: 1,
					ID:            m.ID,
					Kind:          m.Kind,
					Tier:          "community",
					Version:       m.Version,
					Name:          m.Name,
					Description:   m.Description,
					Locales:       m.Locales,
					Author:        m.Author,
					License:       m.License,
					Homepage:      m.Homepage,
					IconSvg:       asset.IconSVG,
					IconMono:      mono,
					Manifest:      m,
				}
				changed = true
			}
			if changed {
				s.syncRuntimeLocked()
			}
			s.mu.Unlock()
			if changed {
				s.emitChanged()
			}
			return nil
		},
	}
}
