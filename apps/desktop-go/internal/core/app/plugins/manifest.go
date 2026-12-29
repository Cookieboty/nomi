package plugins

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/pluginport"
)

const CurrentSchemaVersion = 1

const (
	TierSafe      = pluginport.TierSafe
	TierSandboxed = pluginport.TierSandboxed
	TierNative    = pluginport.TierNative
)

var (
	ErrInvalid  = errors.New("invalid plugin")
	ErrNotFound = errors.New("plugin not found")
	ErrTooLarge = errors.New("plugin archive too large")
)

var (
	idRe         = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	permissionRe = regexp.MustCompile(`^[a-z0-9][a-zA-Z0-9:*._-]{1,95}$`)
)

type AgentContrib = pluginport.AgentContrib
type HookContrib = pluginport.HookContrib
type UISlotContrib = pluginport.UISlotContrib
type StudioContrib = pluginport.StudioContrib
type CommandContrib = pluginport.CommandContrib
type ToolContrib = pluginport.ToolContrib
type Contributes = pluginport.Contributes
type Manifest = pluginport.Manifest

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
		{"workflows", m.Contributes.Workflows},
		{"connectors", m.Contributes.Connectors},
		{"studioTemplates", m.Contributes.StudioTemplates},
		{"providers", m.Contributes.Providers},
	} {
		if err := checkList(pair.label, pair.items); err != nil {
			return err
		}
	}
	for _, a := range m.Contributes.Agents {
		switch a.Type {
		case "custom", "acp", "acp-cli", "http", "role":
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
	for i := range m.Contributes.UISlots {
		u := &m.Contributes.UISlots[i]
		u.Slot = strings.TrimSpace(u.Slot)
		u.ID = strings.TrimSpace(u.ID)
		if u.Slot == "" || u.ID == "" {
			return invalidf("uiSlot requires slot and id")
		}
		if strings.TrimSpace(u.Title) == "" && len(u.Titles) == 0 {
			return invalidf("uiSlot %q requires title", u.ID)
		}
		entry := strings.TrimSpace(u.Entry)
		popoverEntry := strings.TrimSpace(u.PopoverEntry)
		modalEntry := strings.TrimSpace(u.ModalEntry)
		if entry == "" && popoverEntry == "" && modalEntry == "" {
			return invalidf("uiSlot %q requires at least one of entry, popoverEntry, or modalEntry", u.ID)
		}
		if entry != "" {
			if err := ValidateRelPath(entry); err != nil {
				return fmt.Errorf("uiSlots[%s].entry: %w", u.ID, err)
			}
		}
		if popoverEntry != "" {
			if err := ValidateRelPath(popoverEntry); err != nil {
				return fmt.Errorf("uiSlots[%s].popoverEntry: %w", u.ID, err)
			}
		}
		if modalEntry != "" {
			if err := ValidateRelPath(modalEntry); err != nil {
				return fmt.Errorf("uiSlots[%s].modalEntry: %w", u.ID, err)
			}
		}
		if icon := strings.TrimSpace(u.Icon); icon != "" {
			if err := ValidateRelPath(icon); err != nil {
				return fmt.Errorf("uiSlots[%s].icon: %w", u.ID, err)
			}
			if !strings.HasSuffix(strings.ToLower(icon), ".svg") {
				return invalidf("uiSlot %q icon must be an .svg file", u.ID)
			}
		}
		if u.DefaultSize != nil {
			if u.DefaultSize.Width < 0 || u.DefaultSize.Width > 4096 || u.DefaultSize.Height < 0 || u.DefaultSize.Height > 4096 {
				return invalidf("uiSlot %q defaultSize out of range (0..4096)", u.ID)
			}
		}
	}
	for i := range m.Contributes.Studios {
		s := &m.Contributes.Studios[i]
		s.StudioType = strings.TrimSpace(s.StudioType)
		s.ID = strings.TrimSpace(s.ID)
		if !IsValidID(s.StudioType) || !IsValidID(s.ID) {
			return invalidf("studio requires valid studioType and id")
		}
		if !hasLocaleText(s.Title) {
			return invalidf("studio %q title must have at least one non-empty locale entry", s.ID)
		}
		if err := ValidateRelPath(s.Entry); err != nil {
			return fmt.Errorf("studios[%s].entry: %w", s.ID, err)
		}
		if strings.TrimSpace(s.Icon) != "" {
			if err := ValidateRelPath(s.Icon); err != nil {
				return fmt.Errorf("studios[%s].icon: %w", s.ID, err)
			}
		}
		for _, ext := range s.FileExtensions {
			e := strings.TrimSpace(ext)
			if len(e) < 2 || len(e) > 16 || !strings.HasPrefix(e, ".") || strings.ContainsAny(e, "/\\ \t\x00") {
				return invalidf("studio %q invalid fileExtension %q", s.ID, ext)
			}
		}
		for _, capName := range s.Capabilities {
			switch capName {
			case "multiPage", "pinComment", "revisions", "handoffIn", "handoffOut", "export":
			default:
				return invalidf("studio %q unsupported capability %q", s.ID, capName)
			}
		}
	}
	for i := range m.Contributes.Commands {
		c := &m.Contributes.Commands[i]
		c.ID = strings.TrimSpace(c.ID)
		if !IsValidID(c.ID) {
			return invalidf("command invalid id %q", c.ID)
		}
		if !hasLocaleText(c.Title) {
			return invalidf("command %q title must have at least one non-empty locale entry", c.ID)
		}
		if strings.TrimSpace(c.Entry) != "" {
			if err := ValidateRelPath(c.Entry); err != nil {
				return fmt.Errorf("commands[%s].entry: %w", c.ID, err)
			}
		}
	}
	for i := range m.Contributes.Tools {
		tool := &m.Contributes.Tools[i]
		tool.Name = strings.TrimSpace(tool.Name)
		if !toolNameRe.MatchString(tool.Name) {
			return invalidf("invalid tool name %q", tool.Name)
		}
		switch tool.Runtime {
		case "declarative-http", "wasm":
		default:
			return invalidf("unsupported tool runtime %q", tool.Runtime)
		}
		if err := ValidateRelPath(tool.Entry); err != nil {
			return fmt.Errorf("tools[%s].entry: %w", tool.Name, err)
		}
	}
	return nil
}

var toolNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,47}$`)

func hasLocaleText(m map[string]string) bool {
	for k, v := range m {
		t := strings.TrimSpace(v)
		if t != "" {
			m[k] = t
			return true
		}
	}
	return false
}

// ComputeTrustTier 根据插件声明的权限与贡献点计算信任等级（safe / sandboxed / native）。
func ComputeTrustTier(m Manifest) string {
	for _, p := range m.Permissions {
		if p == "cli:spawn" || p == "hooks:process" || p == "service:native" || strings.HasPrefix(p, "fs:") {
			return TierNative
		}
	}
	for _, a := range m.Contributes.Agents {
		if a.Type == "acp" || a.Type == "acp-cli" {
			return TierNative
		}
	}
	for _, h := range m.Contributes.Hooks {
		if h.Runtime == "process" {
			return TierNative
		}
	}
	for _, p := range m.Permissions {
		if p == "ui:css" || p == "ui:slots" || p == "background:sandbox-html" || p == "hooks:wasm" || p == "hooks:read-tool-output" || strings.HasPrefix(p, "network:") || strings.HasPrefix(p, "bridge:") {
			return TierSandboxed
		}
	}
	if len(m.Contributes.Styles) > 0 || len(m.Contributes.UISlots) > 0 || len(m.Contributes.McpServers) > 0 || len(m.Contributes.Bots) > 0 || len(m.Contributes.Workflows) > 0 || len(m.Contributes.Connectors) > 0 || len(m.Contributes.Studios) > 0 || len(m.Contributes.Tools) > 0 {
		return TierSandboxed
	}
	for _, h := range m.Contributes.Hooks {
		if h.Runtime == "wasm" || h.Runtime == "http" {
			return TierSandboxed
		}
	}
	return TierSafe
}
