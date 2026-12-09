package shellhandlers

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/customagents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/hooks"
)

func syncPluginContributions(b *Bundle) {
	if b == nil || b.Plugins == nil {
		return
	}

	if b.CustomAgents != nil || b.ExtAgents != nil {
		agentAssets := b.Plugins.ActiveAgentAssets()
		customList := make([]customagents.CustomAgent, 0)
		extList := make([]extagents.ExternalAgentDriver, 0)

		for _, asset := range agentAssets {
			source := "plugin:" + asset.PluginID
			switch asset.Type {
			case "custom":
				agent := customagents.CustomAgent{Enabled: true, Source: source}
				if err := json.Unmarshal([]byte(asset.RawJSON), &agent); err == nil {
					agent.Source = source
					if agent.ID == "" {
						agent.ID = strings.ReplaceAll(asset.PluginID, ".", "-")
					}
					customList = append(customList, agent)
				}
			case "acp", "http":
				driver := extagents.ExternalAgentDriver{Enabled: true, Source: source}
				if err := json.Unmarshal([]byte(asset.RawJSON), &driver); err == nil {
					driver.Source = source
					if driver.ID == "" {
						driver.ID = strings.ReplaceAll(asset.PluginID, ".", "-")
					}
					if driver.Protocol == "" {
						if asset.Type == "acp" {
							driver.Protocol = extagents.ProtocolACP
						} else {
							driver.Protocol = extagents.ProtocolHTTPOpenAI
						}
					}
					extList = append(extList, driver)
				}
			}
		}

		if b.CustomAgents != nil {
			b.CustomAgents.SetPluginAgents(customList)
		}
		if b.ExtAgents != nil {
			b.ExtAgents.SetPluginDrivers(extList)
		}
	}

	if b.Hooks != nil {
		hookAssets := b.Plugins.ActiveHookAssets()
		hookList := make([]hooks.HookRule, 0, len(hookAssets))
		for _, asset := range hookAssets {
			source := "plugin:" + asset.PluginID
			rule := hooks.HookRule{
				Source:  source,
				Enabled: true,
				Event:   asset.Event,
				Runtime: asset.Runtime,
			}
			if asset.RawJSON != "" {
				if err := json.Unmarshal([]byte(asset.RawJSON), &rule); err != nil {
					continue
				}
				rule.Source = source
				if rule.Event == "" {
					rule.Event = asset.Event
				}
				if rule.Runtime == "" {
					rule.Runtime = asset.Runtime
				}
			}
			if rule.ID == "" {
				base := strings.TrimSuffix(filepath.Base(asset.Entry), filepath.Ext(asset.Entry))
				rule.ID = asset.PluginID + "-" + base
			}
			if rule.Name == "" {
				rule.Name = rule.ID
			}
			if rule.Runtime == hooks.RuntimeWasm && rule.WasmEntry == "" {
				rule.WasmEntry = asset.AbsPath
			}
			hookList = append(hookList, rule)
		}
		b.Hooks.SetPluginHooks(hookList)
	}
}
