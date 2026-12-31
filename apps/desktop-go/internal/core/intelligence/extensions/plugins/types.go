package plugins

import (
	"net/http"

	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const (
	// OriginCatalogURL 是模型供应商插件市场的 GitHub 原始目录索引地址（回退源）。
	OriginCatalogURL = "https://github.com/nomi-agents/nomi-plugins/releases/download/catalog/catalog.json"
	// DefaultCatalogURL 是模型供应商插件市场的默认目录索引地址（优先走 Cloudflare 加速域名）。
	DefaultCatalogURL = "https://download.withnomi.app/github/nomi-agents/nomi-plugins/releases/download/catalog/catalog.json"
	// CatalogURLEnv 可覆盖默认的模型供应商插件目录地址。
	CatalogURLEnv = "NOMI_PROVIDER_CATALOG_URL"
	// RawGitHubBaseURL 用于按精确 40 位 Commit SHA 拉取外部仓库插件文件。
	RawGitHubBaseURL = "https://raw.githubusercontent.com"

	maxCatalogBytes  = 2 << 20
	maxBundleBytes   = 1 << 20
	maxPluginFileLen = 256 << 10
)

type LocaleCopy struct {
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Hint        string `json:"hint,omitempty"`
}

type IconSpec struct {
	File string `json:"file"`
	Mono *bool  `json:"mono,omitempty"`
}

type KeepAliveRule struct {
	Field  string `json:"field"`
	Equals any    `json:"equals"`
}

type EventRule struct {
	Drop   bool   `json:"drop,omitempty"`
	Rename string `json:"rename,omitempty"`
}

type ResponseRules struct {
	KeepAlive []KeepAliveRule      `json:"keepAlive,omitempty"`
	Events    map[string]EventRule `json:"events,omitempty"`
}

type ModelMeta struct {
	ID          string `json:"id"`
	Ctx         int    `json:"ctx,omitempty"`
	CtxStandard int    `json:"ctxStandard,omitempty"`
	MaxOutput   int    `json:"maxOutput,omitempty"`
	Reasoning   *bool  `json:"reasoning,omitempty"`
	Vision      *bool  `json:"vision,omitempty"`
	ToolCalling *bool  `json:"toolCalling,omitempty"`
}

type BalanceWindowSpec struct {
	ID                   string  `json:"id"`
	Label                string  `json:"label,omitempty"`
	WindowMinutes        float64 `json:"windowMinutes,omitempty"`
	TotalPath            string  `json:"totalPath,omitempty"`
	UsedPath             string  `json:"usedPath,omitempty"`
	RemainingPath        string  `json:"remainingPath,omitempty"`
	UsedPercentPath      string  `json:"usedPercentPath,omitempty"`
	RemainingPercentPath string  `json:"remainingPercentPath,omitempty"`
	ResetAtPath          string  `json:"resetAtPath,omitempty"`
	Unit                 string  `json:"unit,omitempty"`
	Scale                float64 `json:"scale,omitempty"`
}

type BalanceSpec struct {
	URL                  string              `json:"url"`
	Method               string              `json:"method,omitempty"`
	Auth                 string              `json:"auth,omitempty"`
	AuthHeader           string              `json:"authHeader,omitempty"`
	Headers              map[string]string   `json:"headers,omitempty"`
	Mode                 string              `json:"mode,omitempty"`
	ValuePath            string              `json:"valuePath,omitempty"`
	TotalPath            string              `json:"totalPath,omitempty"`
	UsedPath             string              `json:"usedPath,omitempty"`
	RemainingPath        string              `json:"remainingPath,omitempty"`
	UsedPercentPath      string              `json:"usedPercentPath,omitempty"`
	RemainingPercentPath string              `json:"remainingPercentPath,omitempty"`
	ResetAtPath          string              `json:"resetAtPath,omitempty"`
	Currency             string              `json:"currency,omitempty"`
	CurrencyPath         string              `json:"currencyPath,omitempty"`
	Unit                 string              `json:"unit,omitempty"`
	Plan                 string              `json:"plan,omitempty"`
	PlanPath             string              `json:"planPath,omitempty"`
	Scale                float64             `json:"scale,omitempty"`
	Windows              []BalanceWindowSpec `json:"windows,omitempty"`
}

type ProviderConfig struct {
	Protocol       string            `json:"protocol,omitempty"`
	BaseURL        string            `json:"baseURL,omitempty"`
	URLs           map[string]string `json:"urls"`
	RequiresAPIKey *bool             `json:"requiresApiKey,omitempty"`
	ModelsEndpoint *bool             `json:"modelsEndpoint,omitempty"`
	APIKeyURL      string            `json:"apiKeyUrl,omitempty"`
	DocsURL        string            `json:"docsUrl,omitempty"`
	Keywords       []string          `json:"keywords,omitempty"`
	DefaultModel   string            `json:"defaultModel,omitempty"`
	Models         []string          `json:"models,omitempty"`
	ModelMeta      []ModelMeta       `json:"modelMeta,omitempty"`
	Hosts          []string          `json:"hosts,omitempty"`
	Native         string            `json:"native,omitempty"`
	CodingPlan     *bool             `json:"codingPlan,omitempty"`
	Quirks         *u.Obj            `json:"quirks,omitempty"`
	Response       *ResponseRules    `json:"response,omitempty"`
	Balance        *BalanceSpec      `json:"balance,omitempty"`
}

type Manifest struct {
	ManifestVersion int                   `json:"manifestVersion"`
	ID              string                `json:"id"`
	Kind            string                `json:"kind"`
	Version         string                `json:"version"`
	Name            string                `json:"name"`
	Description     string                `json:"description"`
	Author          string                `json:"author"`
	License         string                `json:"license"`
	Homepage        string                `json:"homepage,omitempty"`
	Locales         map[string]LocaleCopy `json:"locales,omitempty"`
	Icon            *IconSpec             `json:"icon,omitempty"`
	Provider        *ProviderConfig       `json:"provider"`
}

type CatalogEntry struct {
	SchemaVersion int                   `json:"schemaVersion"`
	ID            string                `json:"id"`
	Kind          string                `json:"kind"`
	Tier          string                `json:"tier"`
	Repo          string                `json:"repo"`
	Commit        string                `json:"commit"`
	Path          string                `json:"path,omitempty"`
	Version       string                `json:"version"`
	Name          string                `json:"name"`
	Description   string                `json:"description"`
	Locales       map[string]LocaleCopy `json:"locales,omitempty"`
	Author        string                `json:"author"`
	License       string                `json:"license"`
	Homepage      string                `json:"homepage,omitempty"`
	IconSvg       string                `json:"iconSvg,omitempty"`
	IconMono      *bool                 `json:"iconMono,omitempty"`
	BundleURL     string                `json:"bundleUrl,omitempty"`
	BundleSize    int64                 `json:"bundleSize,omitempty"`
	BundleSha256  string                `json:"bundleSha256,omitempty"`
	Sha256        map[string]string     `json:"sha256,omitempty"`
}

type BundlePayload struct {
	SchemaVersion int                   `json:"schemaVersion"`
	ID            string                `json:"id"`
	Kind          string                `json:"kind"`
	Tier          string                `json:"tier"`
	Repo          string                `json:"repo"`
	Commit        string                `json:"commit"`
	Path          string                `json:"path,omitempty"`
	Version       string                `json:"version"`
	Name          string                `json:"name"`
	Description   string                `json:"description"`
	Locales       map[string]LocaleCopy `json:"locales,omitempty"`
	Author        string                `json:"author"`
	License       string                `json:"license"`
	Homepage      string                `json:"homepage,omitempty"`
	IconSvg       string                `json:"iconSvg,omitempty"`
	IconMono      bool                  `json:"iconMono"`
	BundleSha256  string                `json:"bundleSha256,omitempty"`
	Manifest      Manifest              `json:"manifest"`
}

type InstalledRecord struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Tier         string `json:"tier"`
	Source       string `json:"source"` // "marketplace" | "local"
	Repo         string `json:"repo,omitempty"`
	Commit       string `json:"commit,omitempty"`
	Version      string `json:"version"`
	Enabled      bool   `json:"enabled"`
	BundleSha256 string `json:"bundleSha256,omitempty"`
	InstalledAt  int64  `json:"installedAt"`
	UpdatedAt    int64  `json:"updatedAt"`
}

type stateFile struct {
	Version               int                         `json:"version"`
	MigratedLegacyPresets bool                        `json:"migratedLegacyPresets"`
	Installed             map[string]*InstalledRecord `json:"installed"`
}

type catalogCacheFile struct {
	SchemaVersion int            `json:"schemaVersion"`
	FetchedAt     int64          `json:"fetchedAt"`
	ETag          string         `json:"etag,omitempty"`
	Plugins       []CatalogEntry `json:"plugins"`
}

// CatalogItemView 是返回给前端（`ext.pluginCatalog` 等契约）的市场条目视图。
type CatalogItemView struct {
	ID               string   `json:"id"`
	Kind             string   `json:"kind"`
	Tier             string   `json:"tier"`
	Source           string   `json:"source"`
	Name             string   `json:"name"`
	Description      string   `json:"description"`
	Hint             string   `json:"hint,omitempty"`
	Version          string   `json:"version"`
	Author           string   `json:"author"`
	License          string   `json:"license"`
	Homepage         string   `json:"homepage,omitempty"`
	Repo             string   `json:"repo,omitempty"`
	Commit           string   `json:"commit,omitempty"`
	IconSvg          string   `json:"iconSvg,omitempty"`
	IconMono         bool     `json:"iconMono"`
	Keywords         []string `json:"keywords,omitempty"`
	Installed        bool     `json:"installed"`
	Enabled          bool     `json:"enabled"`
	InstalledVersion string   `json:"installedVersion,omitempty"`
	UpdateAvailable  bool     `json:"updateAvailable"`
}

type CatalogStateView struct {
	Items     []CatalogItemView `json:"items"`
	FetchedAt int64             `json:"fetchedAt,omitempty"`
	Catalog   string            `json:"catalogUrl"`
}

type Logger interface {
	Info(msg string, kv ...any)
	Warn(msg string, kv ...any)
}

type Deps struct {
	Root         string
	CatalogURL   string
	RawBaseURL   string
	Locale       func() string
	PickFolder   func(title string) string
	Client       *http.Client
	Logger       Logger
	OnChange     func()
}
