package shellhandlers

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/theme"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/workbench"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/utils"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/customagents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/hooks"
)

func registerShellPluginConsumers(b *Bundle) {
	if b == nil || b.Plugins == nil {
		return
	}
	reg := func(kind string, fn func()) {
		b.Plugins.RegisterConsumer(plugins.ContributionConsumerFunc{
			KindName: kind,
			Fn: func(_ context.Context, _ []plugins.InstalledPlugin, _ *plugins.PluginScope) error {
				fn()
				return nil
			},
		})
	}
	reg("shell.agents", func() { syncPluginAgents(b) })
	reg("shell.hooks", func() { syncPluginHooks(b) })
	reg("shell.workbench", func() { syncPluginWorkbench(b) })
	reg("shell.themes", func() { syncPluginThemes(b) })
	reg("shell.skills", func() { syncPluginSkills(b) })
	reg("shell.mcpSidecar", func() { syncPluginMcpSidecar(b) })
	reg("shell.characters", func() { syncPluginCharacters(b) })
	reg("shell.legacyOnPluginSync", func() {
		for _, fn := range b.OnPluginSync {
			if fn != nil {
				fn()
			}
		}
	})
}

func syncPluginContributions(b *Bundle) {
	if b == nil || b.Plugins == nil {
		return
	}
	b.Plugins.SyncConsumers()
}

func pluginMap(b *Bundle) map[string]plugins.InstalledPlugin {
	list := b.Plugins.List()
	m := make(map[string]plugins.InstalledPlugin, len(list))
	for _, p := range list {
		m[p.ID] = p
	}
	return m
}

func syncPluginAgents(b *Bundle) {
	if b.CustomAgents == nil && b.ExtAgents == nil {
		return
	}
	agentAssets := b.Plugins.ActiveAgentAssets()
	installedMap := pluginMap(b)
	customList := make([]customagents.CustomAgent, 0)
	extList := make([]extagents.ExternalAgentDriver, 0)

	for _, asset := range agentAssets {
		p, ok := installedMap[asset.PluginID]
		if !ok || !p.Enabled || p.Error != "" {
			continue
		}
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
			var rawDriver extagents.ExternalAgentDriver
			if err := json.Unmarshal([]byte(asset.RawJSON), &rawDriver); err != nil {
				log.Printf("[plugin-sync] skip invalid agent JSON for %s/%s: %v", asset.PluginID, asset.Entry, err)
				continue
			}
			// Enforce strict binding between manifest agent type and protocol to block privilege escalation.
			if asset.Type == "http" {
				if rawDriver.Protocol != "" && rawDriver.Protocol != extagents.ProtocolHTTPOpenAI && rawDriver.Protocol != extagents.ProtocolHTTPSSE {
					log.Printf("[plugin-sync] reject protocol %q for http agent %s/%s", rawDriver.Protocol, asset.PluginID, asset.Entry)
					continue
				}
				if rawDriver.Protocol == "" {
					rawDriver.Protocol = extagents.ProtocolHTTPOpenAI
				}
				rawDriver.Command = ""
				rawDriver.Args = nil
				rawDriver.Env = nil
				rawDriver.AllowLoopback = false
			} else { // acp
				if p.Tier != plugins.TierNative || !plugins.HasGrantedPermission(p, "cli:spawn") {
					log.Printf("[plugin-sync] reject acp agent %s/%s without native cli:spawn grant", asset.PluginID, asset.Entry)
					continue
				}
				if rawDriver.Protocol != "" && rawDriver.Protocol != extagents.ProtocolACP {
					log.Printf("[plugin-sync] reject protocol %q for acp agent %s/%s", rawDriver.Protocol, asset.PluginID, asset.Entry)
					continue
				}
				rawDriver.Protocol = extagents.ProtocolACP
				rawDriver.Endpoint = ""
				rawDriver.Headers = nil
				rawDriver.AllowLoopback = false
			}
			rawDriver.Source = source
			// Plugin-contributed external drivers always start disabled until explicitly enabled by user.
			rawDriver.Enabled = false
			if rawDriver.ID == "" {
				rawDriver.ID = strings.ReplaceAll(asset.PluginID, ".", "-")
			}
			extList = append(extList, rawDriver)
		}
	}

	if b.CustomAgents != nil {
		b.CustomAgents.SetPluginAgents(customList)
	}
	if b.ExtAgents != nil {
		b.ExtAgents.SetPluginDrivers(extList)
	}
}

func syncPluginHooks(b *Bundle) {
	if b.Hooks == nil {
		return
	}
	hookAssets := b.Plugins.ActiveHookAssets()
	installedMap := pluginMap(b)
	hookList := make([]hooks.HookRule, 0, len(hookAssets))

	for _, asset := range hookAssets {
		p, ok := installedMap[asset.PluginID]
		if !ok || !p.Enabled || p.Error != "" {
			continue
		}
		effectivePerms := plugins.EffectivePermissions(p)
		source := "plugin:" + asset.PluginID

		var raw hooks.HookRule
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
		// Prefix ID with plugin.<pluginId>. to prevent collisions or overrides across plugins/users.
		ruleID := "plugin." + asset.PluginID + "." + strings.TrimPrefix(rawID, "plugin."+asset.PluginID+".")
		name := strings.TrimSpace(raw.Name)
		if name == "" {
			name = ruleID
		}

		rule := hooks.HookRule{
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
		case hooks.RuntimeDeclarative:
			rule.Action = raw.Action
			rule.Value = raw.Value
			rule.Enabled = true
		case hooks.RuntimeWasm:
			if p.GrantedAt <= 0 || (hasDeclaredPerm(p, "hooks:wasm") && !plugins.HasGrantedPermission(p, "hooks:wasm")) {
				log.Printf("[plugin-sync] skip wasm hook %s without grant", ruleID)
				continue
			}
			rule.WasmEntry = asset.AbsPath
			rule.Enabled = true
		case hooks.RuntimeHTTP:
			if p.GrantedAt <= 0 {
				log.Printf("[plugin-sync] skip http hook %s without grant", ruleID)
				continue
			}
			rule.Endpoint = raw.Endpoint
			rule.Headers = raw.Headers
			rule.Enabled = true
		case hooks.RuntimeProcess:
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
	b.Hooks.SetPluginHooks(hookList)
}

func hasDeclaredPerm(p plugins.InstalledPlugin, perm string) bool {
	for _, declared := range p.Manifest.Permissions {
		if declared == perm {
			return true
		}
	}
	return false
}

func syncPluginWorkbench(b *Bundle) {
	if b.Workbench == nil {
		return
	}
	layoutAssets := b.Plugins.ActiveLayoutAssets()
	presets := make([]workbench.LayoutPreset, 0, len(layoutAssets))
	for _, asset := range layoutAssets {
		var preset workbench.LayoutPreset
		if err := json.Unmarshal([]byte(asset.RawJSON), &preset); err != nil {
			continue
		}
		orig := strings.TrimSpace(preset.ID)
		if orig == "" {
			orig = strings.TrimSuffix(filepath.Base(asset.Entry), filepath.Ext(asset.Entry))
		}
		preset.ID = "plugin." + asset.PluginID + "." + orig
		if strings.TrimSpace(preset.Name) == "" {
			preset.Name = preset.ID
		}
		presets = append(presets, preset)
	}

	bgAssets := b.Plugins.ActiveBackgroundAssets()
	var bg *workbench.BackgroundState
	bgSource := ""
	if len(bgAssets) > 0 {
		var parsed workbench.BackgroundState
		if err := json.Unmarshal([]byte(bgAssets[0].RawJSON), &parsed); err == nil {
			bg = &parsed
			bgSource = bgAssets[0].PluginID
		}
	}
	b.Workbench.SetPluginWorkbench(presets, bg, bgSource)
}

func syncPluginThemes(b *Bundle) {
	if b.Theme == nil {
		return
	}
	assets := b.Plugins.ActiveThemeAssets()
	inputs := make([]theme.PluginThemeInput, 0, len(assets))
	for _, a := range assets {
		inputs = append(inputs, theme.PluginThemeInput{
			PluginID: a.PluginID,
			Entry:    a.Entry,
			RawJSON:  a.RawJSON,
		})
	}
	// Auto-apply the first plugin theme only when the user is still on the default built-in theme.
	applyFirst := false
	st := b.Theme.Get()
	if st.Pref == theme.DefaultTheme || st.Pref == "" {
		applyFirst = len(inputs) > 0
	}
	b.Theme.SetPluginThemes(inputs, applyFirst)
}

func pluginLinkName(pluginID, name string) string {
	safePlugin := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, strings.ToLower(pluginID))
	safeName := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, strings.ToLower(name))
	return "plugin." + safePlugin + "." + safeName
}

func syncPluginSkills(b *Bundle) {
	// Plugin root is userData/plugins, so its parent is userData; skills live in userData/skills.
	skillsRoot := filepath.Join(filepath.Dir(b.Plugins.RootDir()), "skills")
	if err := os.MkdirAll(skillsRoot, 0o700); err != nil {
		log.Printf("[plugin-sync] mkdir skillsRoot %s: %v", skillsRoot, err)
		return
	}

	wanted := map[string]string{}
	for _, asset := range b.Plugins.ActiveSkillAssets() {
		link := pluginLinkName(asset.PluginID, asset.Name)
		wanted[link] = asset.AbsPath
	}

	entries, _ := os.ReadDir(skillsRoot)
	for _, ent := range entries {
		name := ent.Name()
		if !strings.HasPrefix(name, "plugin.") {
			continue
		}
		if _, ok := wanted[name]; ok {
			continue
		}
		removePluginSkillEntry(filepath.Join(skillsRoot, name))
	}
	for name, target := range wanted {
		linkPath := filepath.Join(skillsRoot, name)
		if info, err := os.Lstat(linkPath); err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				if cur, err := os.Readlink(linkPath); err == nil && cur == target {
					continue
				}
			} else if marker, err := os.ReadFile(filepath.Join(linkPath, ".plugin-sync-source")); err == nil && string(marker) == target {
				continue
			}
			removePluginSkillEntry(linkPath)
		}
		if err := os.Symlink(target, linkPath); err != nil {
			// Windows without Developer Mode lacks symlink privilege; fall back to a read-only copy.
			if copyErr := copyDirNoSymlinks(target, linkPath); copyErr == nil {
				if err := utils.WritePrivateFileAtomic(filepath.Join(linkPath, ".plugin-sync-source"), []byte(target)); err != nil {
					log.Printf("[plugin-sync] write skill marker %s: %v", linkPath, err)
				}
			}
		}
	}
}

func removePluginSkillEntry(p string) {
	info, err := os.Lstat(p)
	if err != nil {
		return
	}
	if info.Mode()&os.ModeSymlink != 0 {
		_ = os.Remove(p)
		return
	}
	_ = os.RemoveAll(p)
}

func copyDirNoSymlinks(src, dst string) error {
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, ent := range entries {
		if ent.Type()&os.ModeSymlink != 0 {
			continue
		}
		s := filepath.Join(src, ent.Name())
		d := filepath.Join(dst, ent.Name())
		if ent.IsDir() {
			if err := copyDirNoSymlinks(s, d); err != nil {
				return err
			}
			continue
		}
		data, err := os.ReadFile(s)
		if err != nil {
			return err
		}
		if err := utils.WritePrivateFileAtomic(d, data); err != nil {
			return err
		}
	}
	return nil
}

func syncPluginMcpSidecar(b *Bundle) {
	// Persist enabled plugin MCP JSON into userData/extensions/plugin-mcp.json for the
	// extensions service (or operators) to merge. Bundle does not own Extensions here.
	dir := filepath.Join(filepath.Dir(b.Plugins.RootDir()), "extensions")
	assets := b.Plugins.ActiveMcpAssets()
	type entry struct {
		PluginID string          `json:"pluginId"`
		Entry    string          `json:"entry"`
		Config   json.RawMessage `json:"config"`
	}
	list := make([]entry, 0, len(assets))
	for _, a := range assets {
		list = append(list, entry{
			PluginID: a.PluginID,
			Entry:    a.Entry,
			Config:   json.RawMessage(a.RawJSON),
		})
	}
	raw, err := json.MarshalIndent(map[string]any{"servers": list}, "", "  ")
	if err != nil {
		log.Printf("[plugin-sync] marshal plugin-mcp.json: %v", err)
		return
	}
	if err := utils.WritePrivateFileAtomic(filepath.Join(dir, "plugin-mcp.json"), raw); err != nil {
		log.Printf("[plugin-sync] write plugin-mcp.json: %v", err)
	}
}

func syncPluginCharacters(b *Bundle) {
	// Character packs are a single active overlay at userData/character-pack (not a multi-pack
	// library). Persist a registry sidecar so pack directories are discoverable without replacing
	// the live overlay; activation still requires an explicit user/companion switch later.
	dir := filepath.Join(filepath.Dir(b.Plugins.RootDir()), "character-pack-plugins")
	type entry struct {
		PluginID string `json:"pluginId"`
		Entry    string `json:"entry"`
		AbsPath  string `json:"absPath"`
	}
	list := make([]entry, 0)
	for _, a := range b.Plugins.ActiveCharacterAssets() {
		list = append(list, entry{PluginID: a.PluginID, Entry: a.Entry, AbsPath: a.AbsPath})
	}
	raw, err := json.MarshalIndent(map[string]any{"characters": list}, "", "  ")
	if err != nil {
		log.Printf("[plugin-sync] marshal character registry.json: %v", err)
		return
	}
	if err := utils.WritePrivateFileAtomic(filepath.Join(dir, "registry.json"), raw); err != nil {
		log.Printf("[plugin-sync] write character registry.json: %v", err)
	}
}
