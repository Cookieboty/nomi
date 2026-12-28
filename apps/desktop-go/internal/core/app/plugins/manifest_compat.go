package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// readCompatManifestDir attempts to load a standard manifest.json, falling back to
// nomi-plugin.json (declarative model provider) or plugin.json (agent-plugins.org 1.0).
func readCompatManifestDir(dir string) (Manifest, bool, error) {
	if raw, err := os.ReadFile(filepath.Join(dir, manifestFileName)); err == nil {
		m, perr := parseManifestBytes(raw)
		return m, false, perr
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "nomi-plugin.json")); err == nil {
		m, perr := synthesizeFromProviderManifest(raw)
		return m, true, perr
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "plugin.json")); err == nil {
		m, perr := synthesizeFromOpenAgentPlugin(dir, raw)
		return m, true, perr
	}
	if _, err := os.Stat(filepath.Join(dir, "workflow.yaml")); err == nil {
		m := synthesizeFromStandaloneWorkflow(dir, "workflow.yaml")
		return m, true, ValidateManifest(&m)
	}
	return Manifest{}, false, os.ErrNotExist
}

func synthesizeFromProviderManifest(raw []byte) (Manifest, error) {
	var src struct {
		ID          string `json:"id"`
		Version     string `json:"version"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Author      string `json:"author"`
		Locales     map[string]struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"locales"`
	}
	if err := json.Unmarshal(raw, &src); err != nil {
		return Manifest{}, err
	}
	id := strings.ToLower(strings.TrimSpace(src.ID))
	ver := strings.TrimSpace(src.Version)
	if ver == "" {
		ver = "1.0.0"
	}
	nameMap := map[string]string{}
	descMap := map[string]string{}
	if strings.TrimSpace(src.Name) != "" {
		nameMap["en"] = strings.TrimSpace(src.Name)
	}
	if strings.TrimSpace(src.Description) != "" {
		descMap["en"] = strings.TrimSpace(src.Description)
	}
	for lang, lc := range src.Locales {
		if strings.TrimSpace(lc.Name) != "" {
			nameMap[lang] = strings.TrimSpace(lc.Name)
		}
		if strings.TrimSpace(lc.Description) != "" {
			descMap[lang] = strings.TrimSpace(lc.Description)
		}
	}
	if len(nameMap) == 0 {
		nameMap["en"] = id
	}
	m := Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ID:            id,
		Version:       ver,
		Name:          nameMap,
		Description:   descMap,
		Author:        strings.TrimSpace(src.Author),
		Contributes: Contributes{
			Providers: []string{"nomi-plugin.json"},
		},
	}
	return m, ValidateManifest(&m)
}

func synthesizeFromOpenAgentPlugin(dir string, raw []byte) (Manifest, error) {
	var src struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
		Author      any    `json:"author"`
		Extensions  map[string]struct {
			Contributes *Contributes `json:"contributes"`
			Permissions []string     `json:"permissions"`
		} `json:"extensions"`
	}
	if err := json.Unmarshal(raw, &src); err != nil {
		return Manifest{}, err
	}
	id := sanitizePluginID(src.Name)
	if id == "" {
		id = sanitizePluginID(filepath.Base(dir))
	}
	ver := strings.TrimSpace(src.Version)
	if ver == "" {
		ver = "1.0.0"
	}
	author := ""
	switch a := src.Author.(type) {
	case string:
		author = strings.TrimSpace(a)
	case map[string]any:
		if n, ok := a["name"].(string); ok {
			author = strings.TrimSpace(n)
		}
	}
	title := strings.TrimSpace(src.Name)
	if title == "" {
		title = id
	}
	m := Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ID:            id,
		Version:       ver,
		Name:          map[string]string{"en": title},
		Author:        author,
	}
	if d := strings.TrimSpace(src.Description); d != "" {
		m.Description = map[string]string{"en": d}
	}
	if ext, ok := src.Extensions["app.withnomi"]; ok {
		if ext.Contributes != nil {
			m.Contributes = *ext.Contributes
		}
		m.Permissions = append([]string(nil), ext.Permissions...)
	}
	// Auto-discover standard agent-plugins.org subdirectories.
	if ents, err := os.ReadDir(filepath.Join(dir, "skills")); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				if _, err := os.Stat(filepath.Join(dir, "skills", e.Name(), "SKILL.md")); err == nil {
					m.Contributes.Skills = append(m.Contributes.Skills, "skills/"+e.Name())
				}
			}
		}
	}
	for _, mcpFile := range []string{"mcp.json", ".mcp.json"} {
		if st, err := os.Stat(filepath.Join(dir, mcpFile)); err == nil && !st.IsDir() {
			m.Contributes.McpServers = append(m.Contributes.McpServers, mcpFile)
		}
	}
	if ents, err := os.ReadDir(filepath.Join(dir, "commands")); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
				cmdID := sanitizePluginID(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
				if cmdID != "" {
					m.Contributes.Commands = append(m.Contributes.Commands, CommandContrib{
						ID:    cmdID,
						Title: map[string]string{"en": cmdID},
						Entry: "commands/" + e.Name(),
					})
				}
			}
		}
	}
	if ents, err := os.ReadDir(filepath.Join(dir, "roles")); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
				m.Contributes.Agents = append(m.Contributes.Agents, AgentContrib{
					Type:  "role",
					Entry: "roles/" + e.Name(),
				})
			}
		}
	}
	if ents, err := os.ReadDir(filepath.Join(dir, "workflows")); err == nil {
		for _, e := range ents {
			if e.IsDir() {
				cand := filepath.Join(dir, "workflows", e.Name(), "workflow.yaml")
				if _, err := os.Stat(cand); err == nil {
					m.Contributes.Workflows = append(m.Contributes.Workflows, "workflows/"+e.Name()+"/workflow.yaml")
				}
			} else if strings.HasSuffix(strings.ToLower(e.Name()), ".yaml") {
				m.Contributes.Workflows = append(m.Contributes.Workflows, "workflows/"+e.Name())
			}
		}
	}
	if ents, err := os.ReadDir(filepath.Join(dir, "templates")); err == nil {
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
				m.Contributes.StudioTemplates = append(m.Contributes.StudioTemplates, "templates/"+e.Name())
			}
		}
	}
	return m, ValidateManifest(&m)
}

func synthesizeFromStandaloneWorkflow(dir, rel string) Manifest {
	base := sanitizePluginID(filepath.Base(dir))
	if base == "" {
		base = "workflow-pack"
	}
	return Manifest{
		SchemaVersion: CurrentSchemaVersion,
		ID:            "wf-" + base,
		Version:       "1.0.0",
		Name:          map[string]string{"en": base},
		Contributes: Contributes{
			Workflows: []string{rel},
		},
	}
}

func sanitizePluginID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, s)
	s = strings.Trim(s, ".-_")
	if len(s) > 48 {
		s = s[:48]
	}
	if len(s) < 2 {
		return ""
	}
	return s
}

func writeSynthesizedManifestIfMissing(dir string, m Manifest) error {
	target := filepath.Join(dir, manifestFileName)
	if _, err := os.Stat(target); err == nil {
		return nil
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(target, append(b, '\n'), 0o600)
}
