package cli

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// PluginSlashEntry represents a skill, slash command, or role agent contributed by an enabled
// .nomiplugin package and shared across managed Coding CLI sessions without mutating global CLI config.
type PluginSlashEntry struct {
	PluginID     string
	PluginName   string
	Kind         string // "skill" | "command" | "agent"
	Name         string
	Description  string
	ArgumentHint string
	File         string // absolute file path (SKILL.md / command .md / role .md)
	Dir          string // optional skill directory
	InlineBody   string // inline markdown prompt when no File is provided
}

var (
	pluginSlashMu       sync.RWMutex
	pluginSlashProvider func(backend string) []PluginSlashEntry
)

// SetPluginSlashProvider registers the live provider supplying enabled plugin slash entries per CLI backend.
func SetPluginSlashProvider(fn func(backend string) []PluginSlashEntry) {
	pluginSlashMu.Lock()
	pluginSlashProvider = fn
	pluginSlashMu.Unlock()
}

func currentPluginSlashEntries(backend string) []PluginSlashEntry {
	pluginSlashMu.RLock()
	fn := pluginSlashProvider
	pluginSlashMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(backend)
}

func (c *slashCollector) addPluginEntries(backend string) {
	for _, pe := range currentPluginSlashEntries(backend) {
		name := strings.TrimSpace(pe.Name)
		if name == "" {
			continue
		}
		kind := pe.Kind
		if kind != "skill" && kind != "command" && kind != "agent" {
			continue
		}
		plugin := strings.TrimSpace(pe.PluginID)
		id := "plugin:" + kind + ":" + plugin + ":" + name
		e := entryObj(id, name, kind, "plugin", clip(pe.Description, slashDescMax))
		if pe.ArgumentHint != "" {
			e.Set("argumentHint", clip(pe.ArgumentHint, 80))
		}
		e.Set("userInvocable", kind == "command" || kind == "skill")
		if plugin != "" {
			e.Set("plugin", plugin)
		}
		if pe.File != "" {
			e.Set("where", pe.File)
		} else if pe.Dir != "" {
			e.Set("where", pe.Dir)
		}
		if pe.InlineBody != "" {
			e.Set("_inlineBody", pe.InlineBody)
		}
		c.add(slashInternal{entry: e, file: pe.File, dir: pe.Dir})
	}
}

func readPluginSlashBody(hit *slashInternal) (string, bool) {
	if hit == nil {
		return "", false
	}
	if inline, ok := hit.entry.Get("_inlineBody").(string); ok && inline != "" {
		return inline, true
	}
	if hit.file == "" {
		return "", false
	}
	real, err := filepath.EvalSymlinks(hit.file)
	if err != nil {
		return "", false
	}
	if SlashDeny(slashNorm(real)) || SlashDenyDir(slashNorm(real)) {
		return "", false
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return "", false
	}
	if len(b) > slashBodyBytes {
		b = b[:slashBodyBytes]
	}
	return string(b), true
}

func stripInternalSlashFields(e *util.Obj) *util.Obj {
	if e == nil || e.Get("_inlineBody") == nil {
		return e
	}
	cp := util.NewObj()
	for _, k := range e.Keys() {
		if k == "_inlineBody" {
			continue
		}
		cp.Set(k, e.Get(k))
	}
	return cp
}

// BuildPluginSlashEntries collects skills, slash commands, and role agents from enabled
// plugins that are permitted to share with the specified Coding CLI backend.
func BuildPluginSlashEntries(
	reg pluginport.RegistryPort,
	backend string,
	allow func(pluginID, backend string) bool,
) []PluginSlashEntry {
	if reg == nil {
		return nil
	}
	okAllow := func(pluginID string) bool {
		return allow == nil || allow(pluginID, backend)
	}
	pickText := func(m map[string]string) string {
		if m == nil {
			return ""
		}
		if v := strings.TrimSpace(m["zh"]); v != "" {
			return v
		}
		if v := strings.TrimSpace(m["en"]); v != "" {
			return v
		}
		for _, v := range m {
			if t := strings.TrimSpace(v); t != "" {
				return t
			}
		}
		return ""
	}
	var out []PluginSlashEntry
	for _, a := range reg.ActiveSkillAssets() {
		if !okAllow(a.PluginID) {
			continue
		}
		skillFile := filepath.Join(a.AbsPath, "SKILL.md")
		desc := ""
		if b, err := os.ReadFile(skillFile); err == nil {
			if len(b) > slashHeadBytes {
				b = b[:slashHeadBytes]
			}
			meta, body := ParseFrontmatter(string(b))
			desc, _ = metaStr(meta, "description")
			if desc == "" {
				desc = firstLine(body)
			}
		}
		out = append(out, PluginSlashEntry{
			PluginID:    a.PluginID,
			Kind:        "skill",
			Name:        a.Name,
			Description: desc,
			File:        skillFile,
			Dir:         a.AbsPath,
		})
	}
	for _, c := range reg.ActiveCommandAssets() {
		if !okAllow(c.PluginID) {
			continue
		}
		desc := pickText(c.Description)
		if desc == "" {
			desc = pickText(c.Title)
		}
		pe := PluginSlashEntry{
			PluginID:     c.PluginID,
			Kind:         "command",
			Name:         c.ID,
			Description:  desc,
			ArgumentHint: c.ArgumentHint,
			File:         c.AbsPath,
		}
		if pe.File == "" {
			pe.InlineBody = c.Body
		}
		out = append(out, pe)
	}
	for _, ag := range reg.ActiveAgentAssets() {
		if ag.Type != "role" || !okAllow(ag.PluginID) {
			continue
		}
		meta, body := ParseFrontmatter(ag.RawJSON)
		name, _ := metaStr(meta, "name")
		name = strings.TrimSpace(name)
		if name == "" {
			name = strings.TrimSuffix(filepath.Base(ag.Entry), filepath.Ext(ag.Entry))
		}
		desc, _ := metaStr(meta, "description")
		if desc == "" {
			desc = firstLine(body)
		}
		out = append(out, PluginSlashEntry{
			PluginID:    ag.PluginID,
			Kind:        "agent",
			Name:        name,
			Description: desc,
			InlineBody:  ag.RawJSON,
		})
	}
	return out
}
