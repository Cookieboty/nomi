// Package pluginport provides pure plugin manifest, installed plugin snapshot,
// contribution consumer, and bridge registration types shared across bounded contexts
// without forcing domain packages to depend on internal/core/app/plugins.
package pluginport

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

const (
	TierSafe      = "safe"
	TierSandboxed = "sandboxed"
	TierNative    = "native"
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

type StudioContrib struct {
	StudioType     string            `json:"studioType"`
	ID             string            `json:"id"`
	Title          map[string]string `json:"title"`
	Icon           string            `json:"icon,omitempty"`
	Entry          string            `json:"entry"`
	FileExtensions []string          `json:"fileExtensions,omitempty"`
	Capabilities   []string          `json:"capabilities,omitempty"`
}

type CommandContrib struct {
	ID           string            `json:"id"`
	Title        map[string]string `json:"title"`
	Description  map[string]string `json:"description,omitempty"`
	Category     string            `json:"category,omitempty"`
	ArgumentHint string            `json:"argumentHint,omitempty"`
	Entry        string            `json:"entry,omitempty"`
	Prompt       string            `json:"prompt,omitempty"`
}

type ToolContrib struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Runtime     string         `json:"runtime"` // declarative-http | wasm
	Entry       string         `json:"entry"`
	ReadOnly    bool           `json:"readOnly,omitempty"`
	InputSchema map[string]any `json:"inputSchema,omitempty"`
}

type Contributes struct {
	Themes          []string         `json:"themes,omitempty"`
	Styles          []string         `json:"styles,omitempty"`
	Backgrounds     []string         `json:"backgrounds,omitempty"`
	Layouts         []string         `json:"layouts,omitempty"`
	Characters      []string         `json:"characters,omitempty"`
	Agents          []AgentContrib   `json:"agents,omitempty"`
	Skills          []string         `json:"skills,omitempty"`
	McpServers      []string         `json:"mcpServers,omitempty"`
	Hooks           []HookContrib    `json:"hooks,omitempty"`
	UISlots         []UISlotContrib  `json:"uiSlots,omitempty"`
	Bots            []string         `json:"bots,omitempty"`
	Workflows       []string         `json:"workflows,omitempty"`
	Connectors      []string         `json:"connectors,omitempty"`
	Studios         []StudioContrib  `json:"studios,omitempty"`
	StudioTemplates []string         `json:"studioTemplates,omitempty"`
	Providers       []string         `json:"providers,omitempty"`
	Tools           []ToolContrib    `json:"tools,omitempty"`
	Commands        []CommandContrib `json:"commands,omitempty"`
}

type Manifest struct {
	SchemaVersion    int               `json:"schemaVersion"`
	ID               string            `json:"id"`
	Version          string            `json:"version"`
	BridgeAPIVersion string            `json:"bridgeApiVersion,omitempty"`
	Name             map[string]string `json:"name"`
	Description      map[string]string `json:"description,omitempty"`
	Author           string            `json:"author,omitempty"`
	MinNomiVersion   string            `json:"minNomiVersion,omitempty"`
	Permissions      []string          `json:"permissions,omitempty"`
	SettingsSchema   map[string]any    `json:"settingsSchema,omitempty"`
	Contributes      Contributes       `json:"contributes,omitempty"`
}

type PluginStyleAsset struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

type PluginUISlotAsset struct {
	Slot  string `json:"slot"`
	ID    string `json:"id"`
	Title string `json:"title"`
	Entry string `json:"entry"`
	URL   string `json:"url"`
}

type PluginStudioAsset struct {
	PluginID       string            `json:"pluginId,omitempty"`
	StudioType     string            `json:"studioType"`
	ID             string            `json:"id"`
	Title          map[string]string `json:"title"`
	IconURL        string            `json:"iconUrl,omitempty"`
	Entry          string            `json:"entry"`
	URL            string            `json:"url"`
	FileExtensions []string          `json:"fileExtensions,omitempty"`
	Capabilities   []string          `json:"capabilities,omitempty"`
}

type PluginAgentAsset struct {
	PluginID string `json:"pluginId"`
	Type     string `json:"type"` // custom | acp | acp-cli | http
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

type PluginHookAsset struct {
	PluginID string `json:"pluginId"`
	Event    string `json:"event"`
	Runtime  string `json:"runtime"` // declarative | wasm | process | http
	Entry    string `json:"entry"`
	AbsPath  string `json:"absPath,omitempty"`
	RawJSON  string `json:"rawJson,omitempty"`
}

type PluginThemeAsset struct {
	PluginID   string `json:"pluginId"`
	Entry      string `json:"entry"`
	RawJSON    string `json:"rawJson"`
	PreviewURL string `json:"previewUrl,omitempty"`
}

type PluginBackgroundAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

type PluginLayoutAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

type PluginSkillAsset struct {
	PluginID        string `json:"pluginId"`
	Entry           string `json:"entry"`
	AbsPath         string `json:"absPath"`
	Name            string `json:"name"`
	RuntimeRevision string `json:"runtimeRevision,omitempty"`
}

type PluginMcpAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
	Dir      string `json:"dir,omitempty"`
}

type PluginCharacterAsset struct {
	PluginID   string `json:"pluginId"`
	Entry      string `json:"entry"`
	AbsPath    string `json:"absPath"`
	PreviewURL string `json:"previewUrl,omitempty"`
	Version    string `json:"version,omitempty"`
	Author     string `json:"author,omitempty"`
}

type PluginBotAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawData  string `json:"rawData"`
}

type PluginConnectorAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

type PluginStudioTemplateAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
}

type PluginCommandAsset struct {
	PluginID     string            `json:"pluginId"`
	ID           string            `json:"id"`
	Title        map[string]string `json:"title"`
	Description  map[string]string `json:"description,omitempty"`
	Category     string            `json:"category,omitempty"`
	ArgumentHint string            `json:"argumentHint,omitempty"`
	Entry        string            `json:"entry,omitempty"`
	AbsPath      string            `json:"absPath,omitempty"`
	Body         string            `json:"body,omitempty"`
}

type PluginProviderAsset struct {
	PluginID string `json:"pluginId"`
	Entry    string `json:"entry"`
	RawJSON  string `json:"rawJson"`
	IconSVG  string `json:"iconSvg,omitempty"`
}

type PluginToolAsset struct {
	PluginID           string         `json:"pluginId"`
	Name               string         `json:"name"`
	Description        string         `json:"description"`
	Runtime            string         `json:"runtime"`
	Entry              string         `json:"entry"`
	AbsPath            string         `json:"absPath,omitempty"`
	RawJSON            string         `json:"rawJson,omitempty"`
	ReadOnly           bool           `json:"readOnly,omitempty"`
	InputSchema        map[string]any `json:"inputSchema,omitempty"`
	Settings           map[string]any `json:"settings,omitempty"`
	GrantedPermissions []string       `json:"grantedPermissions,omitempty"`
}

type InstalledPlugin struct {
	Builtin                    bool                `json:"builtin,omitempty"`
	RuntimeRevision            string              `json:"runtimeRevision"`
	MarketplaceSourceID        string              `json:"marketplaceSourceId,omitempty"`
	InstallOrigin              string              `json:"installOrigin,omitempty"`
	RequiresMarketplaceInstall bool                `json:"requiresMarketplaceInstall,omitempty"`
	ID                         string              `json:"id"`
	Manifest                   Manifest            `json:"manifest"`
	Enabled                    bool                `json:"enabled"`
	Tier                       string              `json:"tier"`
	Settings                   map[string]any      `json:"settings,omitempty"`
	DevPath                    string              `json:"-"`
	InstalledAt                int64               `json:"installedAt"`
	GrantedPermissions         []string            `json:"grantedPermissions,omitempty"`
	GrantedAt                  int64               `json:"grantedAt,omitempty"`
	Error                      string              `json:"error,omitempty"`
	ResolvedStyles             []PluginStyleAsset  `json:"resolvedStyles,omitempty"`
	ResolvedUISlots            []PluginUISlotAsset `json:"resolvedUISlots,omitempty"`
	ResolvedStudios            []PluginStudioAsset `json:"resolvedStudios,omitempty"`
}

// PluginScope tracks cleanup callbacks registered during a contribution sync pass.
type PluginScope struct {
	mu        sync.Mutex
	disposers []func()
	disposed  bool
	logFn     func(string, ...any)
}

func NewPluginScope(logFn func(string, ...any)) *PluginScope {
	return &PluginScope{logFn: logFn}
}

func (s *PluginScope) OnDispose(fn func()) {
	if s == nil || fn == nil {
		return
	}
	s.mu.Lock()
	if s.disposed {
		logFn := s.logFn
		s.mu.Unlock()
		runProtectedDispose(fn, logFn)
		return
	}
	s.disposers = append(s.disposers, fn)
	s.mu.Unlock()
}

func (s *PluginScope) Dispose() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.disposed {
		s.mu.Unlock()
		return
	}
	s.disposed = true
	list := s.disposers
	s.disposers = nil
	logFn := s.logFn
	s.mu.Unlock()

	for i := len(list) - 1; i >= 0; i-- {
		runProtectedDispose(list[i], logFn)
	}
}

func runProtectedDispose(fn func(), logFn func(string, ...any)) {
	defer func() {
		if r := recover(); r != nil && logFn != nil {
			logFn("scope disposer panic", "panic", fmt.Sprintf("%v", r))
		}
	}()
	fn()
}

type ContributionConsumer interface {
	Kind() string
	Sync(ctx context.Context, active []InstalledPlugin, scope *PluginScope) error
}

type ContributionConsumerFunc struct {
	KindName string
	Fn       func(ctx context.Context, active []InstalledPlugin, scope *PluginScope) error
}

func (f ContributionConsumerFunc) Kind() string { return f.KindName }

func (f ContributionConsumerFunc) Sync(ctx context.Context, active []InstalledPlugin, scope *PluginScope) error {
	if f.Fn == nil {
		return nil
	}
	return f.Fn(ctx, active, scope)
}

type BridgeMount struct {
	RuntimeRevision string `json:"runtimeRevision"`
	MountID         string `json:"mountId"`
	PluginID        string `json:"pluginId"`
	Slot            string `json:"slot"`
	SlotID          string `json:"slotId"`
	DocID           string `json:"docId,omitempty"`
	ProjectID       string `json:"projectId,omitempty"`
	SessionID       string `json:"sessionId,omitempty"`
	StudioType      string `json:"studioType,omitempty"`
	OpenedAt        int64  `json:"openedAt"`
}

type BridgeCallContext struct {
	Plugin  InstalledPlugin
	MountID string
	Mount   *BridgeMount
}

type BridgeHandler func(ctx context.Context, call BridgeCallContext, params map[string]any) (any, error)

type BridgeMethodSpec struct {
	Method             string
	RequiredPermission string
	AllowWhenSafeMode  bool
	Handler            BridgeHandler
}

type BridgeRegistrar interface {
	Register(spec BridgeMethodSpec)
}

// RegistryPort exposes read-only active plugin contribution queries to domain consumers.
type RegistryPort interface {
	List() []InstalledPlugin
	ActiveAgentAssets() []PluginAgentAsset
	ActiveHookAssets() []PluginHookAsset
	ActiveThemeAssets() []PluginThemeAsset
	ActiveBackgroundAssets() []PluginBackgroundAsset
	ActiveLayoutAssets() []PluginLayoutAsset
	ActiveSkillAssets() []PluginSkillAsset
	ActiveMcpAssets() []PluginMcpAsset
	ActiveCharacterAssets() []PluginCharacterAsset
	ActiveBotAssets() []PluginBotAsset
	ActiveConnectorAssets() []PluginConnectorAsset
	ActiveStudioAssets() []PluginStudioAsset
	ActiveStudioTemplateAssets() []PluginStudioTemplateAsset
	ActiveCommandAssets() []PluginCommandAsset
	ActiveWorkflowAssets() []PluginBotAsset
	ActiveProviderAssets() []PluginProviderAsset
	ActiveToolAssets() []PluginToolAsset
}

func BuildPluginMap(list []InstalledPlugin) map[string]InstalledPlugin {
	out := make(map[string]InstalledPlugin, len(list))
	for _, p := range list {
		out[p.ID] = p
	}
	return out
}

func IntersectPermissions(granted, declared []string) []string {
	if len(granted) == 0 || len(declared) == 0 {
		return nil
	}
	declSet := make(map[string]bool, len(declared))
	for _, p := range declared {
		declSet[p] = true
	}
	seen := make(map[string]bool, len(granted))
	out := make([]string, 0, len(granted))
	for _, p := range granted {
		if declSet[p] && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

func EffectivePermissions(p InstalledPlugin) []string {
	if p.GrantedAt <= 0 {
		return nil
	}
	return IntersectPermissions(p.GrantedPermissions, p.Manifest.Permissions)
}

func HasGrantedPermission(p InstalledPlugin, perm string) bool {
	for _, g := range EffectivePermissions(p) {
		if g == perm {
			return true
		}
	}
	return false
}
