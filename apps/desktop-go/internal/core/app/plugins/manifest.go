package plugins

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

const CurrentSchemaVersion = 1

const (
	TierSafe      = "safe"
	TierSandboxed = "sandboxed"
	TierNative    = "native"
)

var (
	ErrInvalid  = errors.New("invalid plugin")
	ErrNotFound = errors.New("plugin not found")
	ErrTooLarge = errors.New("plugin archive too large")
)

var (
	idRe         = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	permissionRe = regexp.MustCompile(`^[a-z0-9][a-z0-9:._-]{1,95}$`)
)

type AgentContrib struct {
	Type  string `json:"type"`
	Entry string `json:"entry"`
}

type HookContrib struct {
	Event   string `json:"event"`
	Runtime string `json:"runtime"`
	Entry   string `json:"entry"`
}

type UISlotContrib struct {
	Slot  string `json:"slot"`
	ID    string `json:"id"`
	Title string `json:"title"`
	Entry string `json:"entry"`
}

type Contributes struct {
	Themes      []string        `json:"themes,omitempty"`
	Styles      []string        `json:"styles,omitempty"`
	Backgrounds []string        `json:"backgrounds,omitempty"`
	Layouts     []string        `json:"layouts,omitempty"`
	Characters  []string        `json:"characters,omitempty"`
	Agents      []AgentContrib  `json:"agents,omitempty"`
	Skills      []string        `json:"skills,omitempty"`
	McpServers  []string        `json:"mcpServers,omitempty"`
	Hooks       []HookContrib   `json:"hooks,omitempty"`
	UISlots     []UISlotContrib `json:"uiSlots,omitempty"`
	Bots        []string        `json:"bots,omitempty"`
	Connectors  []string        `json:"connectors,omitempty"`
}

type Manifest struct {
	SchemaVersion  int               `json:"schemaVersion"`
	ID             string            `json:"id"`
	Version        string            `json:"version"`
	Name           map[string]string `json:"name"`
	Description    map[string]string `json:"description,omitempty"`
	Author         string            `json:"author,omitempty"`
	MinNomiVersion string            `json:"minNomiVersion,omitempty"`
	Permissions    []string          `json:"permissions,omitempty"`
	SettingsSchema map[string]any    `json:"settingsSchema,omitempty"`
	Contributes    Contributes       `json:"contributes,omitempty"`
}

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func IsValidID(id string) bool {
	return idRe.MatchString(id)
}

func ValidateRelPath(p string) error {
	p = strings.TrimSpace(p)
	if p == "" {
		return invalidf("empty relative path")
	}
	if strings.ContainsRune(p, '\x00') || strings.ContainsRune(p, '\\') || strings.Contains(p, "://") {
		return invalidf("invalid path %q", p)
	}
	if strings.HasPrefix(p, "/") || (len(p) >= 2 && p[1] == ':') {
		return invalidf("path must be relative: %q", p)
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return invalidf("path escapes plugin root: %q", p)
	}
	return nil
}

// ValidateManifest 校验插件清单字段、权限声明与贡献项相对路径合法性。
func ValidateManifest(m *Manifest) error {
	if m == nil {
		return invalidf("nil manifest")
	}
	if m.SchemaVersion != CurrentSchemaVersion {
		return invalidf("unsupported schemaVersion %d", m.SchemaVersion)
	}
	m.ID = strings.TrimSpace(m.ID)
	if !IsValidID(m.ID) {
		return invalidf("invalid id %q", m.ID)
	}
	m.Version = strings.TrimSpace(m.Version)
	if m.Version == "" || len(m.Version) > 32 {
		return invalidf("invalid version %q", m.Version)
	}
	hasName := false
	for k, v := range m.Name {
		t := strings.TrimSpace(v)
		if t != "" {
			hasName = true
		}
		m.Name[k] = t
	}
	if !hasName {
		return invalidf("name must have at least one non-empty locale entry")
	}
	m.Author = strings.TrimSpace(m.Author)
	for i, perm := range m.Permissions {
		p := strings.TrimSpace(perm)
		if !permissionRe.MatchString(p) {
			return invalidf("invalid permission %q", perm)
		}
		m.Permissions[i] = p
	}

	checkList := func(label string, items []string) error {
		for _, item := range items {
			if err := ValidateRelPath(item); err != nil {
				return fmt.Errorf("%s: %w", label, err)
			}
		}
		return nil
	}
	for _, pair := range []struct {
		label string
		items []string
	}{
		{"themes", m.Contributes.Themes},
		{"styles", m.Contributes.Styles},
		{"backgrounds", m.Contributes.Backgrounds},
		{"layouts", m.Contributes.Layouts},
		{"characters", m.Contributes.Characters},
		{"skills", m.Contributes.Skills},
		{"mcpServers", m.Contributes.McpServers},
		{"bots", m.Contributes.Bots},
		{"connectors", m.Contributes.Connectors},
	} {
		if err := checkList(pair.label, pair.items); err != nil {
			return err
		}
	}
	for _, a := range m.Contributes.Agents {
		switch a.Type {
		case "custom", "acp", "http":
		default:
			return invalidf("unsupported agent contribution type %q", a.Type)
		}
		if err := ValidateRelPath(a.Entry); err != nil {
			return err
		}
	}
	for _, h := range m.Contributes.Hooks {
		if strings.TrimSpace(h.Event) == "" {
			return invalidf("hook event required")
		}
		switch h.Runtime {
		case "declarative", "wasm", "process", "http":
		default:
			return invalidf("unsupported hook runtime %q", h.Runtime)
		}
		if err := ValidateRelPath(h.Entry); err != nil {
			return err
		}
	}
	for _, u := range m.Contributes.UISlots {
		if strings.TrimSpace(u.Slot) == "" || strings.TrimSpace(u.ID) == "" {
			return invalidf("uiSlot requires slot and id")
		}
		if err := ValidateRelPath(u.Entry); err != nil {
			return err
		}
	}
	return nil
}

// ComputeTrustTier 根据插件声明的权限与贡献点计算信任等级（safe / sandboxed / native）。
func ComputeTrustTier(m Manifest) string {
	for _, p := range m.Permissions {
		if p == "cli:spawn" || p == "hooks:process" || p == "service:native" || strings.HasPrefix(p, "fs:") {
			return TierNative
		}
	}
	for _, a := range m.Contributes.Agents {
		if a.Type == "acp" {
			return TierNative
		}
	}
	for _, h := range m.Contributes.Hooks {
		if h.Runtime == "process" {
			return TierNative
		}
	}
	for _, p := range m.Permissions {
		if p == "ui:css" || p == "ui:slots" || p == "background:sandbox-html" || p == "hooks:wasm" || strings.HasPrefix(p, "network:") {
			return TierSandboxed
		}
	}
	if len(m.Contributes.Styles) > 0 || len(m.Contributes.UISlots) > 0 || len(m.Contributes.McpServers) > 0 || len(m.Contributes.Bots) > 0 || len(m.Contributes.Connectors) > 0 {
		return TierSandboxed
	}
	for _, h := range m.Contributes.Hooks {
		if h.Runtime == "wasm" || h.Runtime == "http" {
			return TierSandboxed
		}
	}
	return TierSafe
}
