package shellhandlers

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/theme"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/workbench"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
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

func syncPluginAgents(b *Bundle) {
	if b.CustomAgents == nil && b.ExtAgents == nil {
		return
	}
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

func syncPluginHooks(b *Bundle) {
	if b.Hooks == nil {
		return
	}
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
	_ = os.MkdirAll(skillsRoot, 0o700)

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
				_ = os.WriteFile(filepath.Join(linkPath, ".plugin-sync-source"), []byte(target), 0o600)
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
		if err := os.WriteFile(d, data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func syncPluginMcpSidecar(b *Bundle) {
	// Persist enabled plugin MCP JSON into userData/extensions/plugin-mcp.json for the
	// extensions service (or operators) to merge. Bundle does not own Extensions here.
	dir := filepath.Join(filepath.Dir(b.Plugins.RootDir()), "extensions")
	_ = os.MkdirAll(dir, 0o700)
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
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "plugin-mcp.json"), raw, 0o600)
}

func syncPluginCharacters(b *Bundle) {
	// Character packs are a single active overlay at userData/character-pack (not a multi-pack
	// library). Persist a registry sidecar so pack directories are discoverable without replacing
	// the live overlay; activation still requires an explicit user/companion switch later.
	dir := filepath.Join(filepath.Dir(b.Plugins.RootDir()), "character-pack-plugins")
	_ = os.MkdirAll(dir, 0o700)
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
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "registry.json"), raw, 0o600)
}
