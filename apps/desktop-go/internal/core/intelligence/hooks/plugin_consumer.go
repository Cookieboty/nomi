package hooks

import (
	"context"
	"encoding/json"
	"log"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
)

// NewPluginConsumer returns a ContributionConsumer that reconciles enabled plugins'
// lifecycle hook rules with manifest runtime/event locking and permission grants (A1).
func (s *Service) NewPluginConsumer(pluginSvc *plugins.Service) plugins.ContributionConsumer {
	return plugins.ContributionConsumerFunc{
		KindName: "hooks",
		Fn: func(_ context.Context, _ []plugins.InstalledPlugin, _ *plugins.PluginScope) error {
			if s == nil || pluginSvc == nil {
				return nil
			}
			hookAssets := pluginSvc.ActiveHookAssets()
			installedMap := plugins.BuildPluginMap(pluginSvc.List())
			hookList := make([]HookRule, 0, len(hookAssets))

			for _, asset := range hookAssets {
				p, ok := installedMap[asset.PluginID]
				if !ok || !p.Enabled || p.Error != "" {
					continue
				}
				effectivePerms := plugins.EffectivePermissions(p)
				source := "plugin:" + asset.PluginID

				var raw HookRule
				if asset.RawJSON != "" {
					if err := json.Unmarshal([]byte(asset.RawJSON), &raw); err != nil {
						log.Printf("[plugin-sync] skip invalid hook JSON for %s/%s: %v", asset.PluginID, asset.Entry, err)
						continue
					}
					if raw.Runtime != "" && raw.Runtime != asset.Runtime {
						log.Printf("[plugin-sync] reject hook %s/%s runtime override %q != manifest %q", asset.PluginID, asset.Entry, raw.Runtime, asset.Runtime)
						continue
					}
					if raw.Event != "" && raw.Event != asset.Event {
						log.Printf("[plugin-sync] reject hook %s/%s event override %q != manifest %q", asset.PluginID, asset.Entry, raw.Event, asset.Event)
						continue
					}
				}

				rawID := strings.TrimSpace(raw.ID)
				if rawID == "" {
					rawID = strings.TrimSuffix(filepath.Base(asset.Entry), filepath.Ext(asset.Entry))
				}
				ruleID := "plugin." + asset.PluginID + "." + strings.TrimPrefix(rawID, "plugin."+asset.PluginID+".")
				name := strings.TrimSpace(raw.Name)
				if name == "" {
					name = ruleID
				}

				rule := HookRule{
					ID:                 ruleID,
					Name:               name,
					Source:             source,
					Enabled:            false,
					Event:              asset.Event,
					Runtime:            asset.Runtime,
					Priority:           raw.Priority,
					TimeoutMs:          raw.TimeoutMs,
					Pattern:            raw.Pattern,
					AllowLoopback:      false,
					GrantedPermissions: effectivePerms,
				}

				switch asset.Runtime {
				case RuntimeDeclarative:
					rule.Action = raw.Action
					rule.Value = raw.Value
					rule.Enabled = true
				case RuntimeWasm:
					if p.GrantedAt <= 0 || (plugins.HasDeclaredPermission(p, "hooks:wasm") && !plugins.HasGrantedPermission(p, "hooks:wasm")) {
						log.Printf("[plugin-sync] skip wasm hook %s without grant", ruleID)
						continue
					}
					rule.WasmEntry = asset.AbsPath
					rule.Enabled = true
				case RuntimeHTTP:
					if p.GrantedAt <= 0 {
						log.Printf("[plugin-sync] skip http hook %s without grant", ruleID)
						continue
					}
					rule.Endpoint = raw.Endpoint
					rule.Headers = raw.Headers
					rule.Enabled = true
				case RuntimeProcess:
					if p.Tier != plugins.TierNative || !plugins.HasGrantedPermission(p, "hooks:process") {
						log.Printf("[plugin-sync] reject process hook %s without native hooks:process grant", ruleID)
						continue
					}
					rule.Command = raw.Command
					rule.Args = raw.Args
					rule.Enabled = true
				default:
					continue
				}

				hookList = append(hookList, rule)
			}
			s.SetPluginHooks(hookList)
			return nil
		},
	}
}
