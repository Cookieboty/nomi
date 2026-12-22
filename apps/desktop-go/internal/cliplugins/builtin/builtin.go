// Package builtin：内置 agent 的注册表——内核里要按 CLI 区分的名单、显示名、能力都从这里取，不在各处写死
// （docs/development/coding-agents.md「内置助手注册表」）。
// 数据（清单、顺序、host 信息）只来自 cliplugins/catalog（由 packages/cli-catalog 生成）；这里只登记代码：
// 每个 CLI 的主进程实现（CreateMain）与会话记录解析。
package builtin

import (
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/catalog"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/antigravity"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/claude"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/codex"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/cursor"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/declarative"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/dsh"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/gemini"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/grok"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/kimi"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/minimax"
	sh "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/shared"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// Entry：一个内置 CLI 的代码部分（数据都在清单里：cliplugins/catalog，唯一来源是 packages/cli-catalog）
type Entry struct {
	// CreateMain：主进程实现（启动、权限、账号、历史、斜杠命令、终端……）
	CreateMain func() *clisdk.CliMainImpl
	// Transcript：会话记录 → 消息（历史、接着聊）；nil = 不能读历史（清单 capabilities.history 要与它一致）
	Transcript func(text string, fallbackAt float64) []sh.Json
}

// entries：每个内置 CLI 的代码；id 必须与 catalog 的清单一一对应（测试检查）
var entries = map[string]Entry{
	"antigravity": {CreateMain: antigravity.CreateMain},
	"claude":      {CreateMain: claude.CreateMain, Transcript: claude.ParseTranscript},
	"codex":       {CreateMain: codex.CreateMain, Transcript: codex.ParseTranscript},
	"cursor":      {CreateMain: cursor.CreateMain},
	"dsh":         {CreateMain: dsh.CreateMain, Transcript: dsh.ParseTranscript},
	"gemini":      {CreateMain: gemini.CreateMain, Transcript: gemini.ParseTranscript},
	"grok":        {CreateMain: grok.CreateMain, Transcript: grok.ParseTranscript},
	"kimi":        {CreateMain: kimi.CreateMain},
	"minimax":     {CreateMain: minimax.CreateMain},
}

// IDs：内置 CLI 的 id，按 id 排序（与 cli-catalog 的 BUILTIN_CLI_IDS 一致）
var IDs = catalog.IDs

// Ordered：界面与名单里的顺序（cli-catalog 的 BUILTIN_CLI_ORDER）
var Ordered = catalog.Order

type dynPlugin struct {
	manifest *util.Obj
	specFP   string
	entry    Entry
	impl     *clisdk.CliMainImpl
	plugin   clisdk.CliPlugin
}

var (
	dynMu      sync.RWMutex
	dynOrder   []string
	dynEntries = map[string]dynPlugin{}
)

// IsBuiltinSeedID reports whether id is one of the static built-in CLI plugins (cannot be overridden).
func IsBuiltinSeedID(id string) bool {
	_, known := entries[id]
	return known
}

// SyncDynamicPlugins compiles and atomically replaces the active set of declarative ACP CLI plugins.
// Built-in seed IDs cannot be shadowed. Returned errors are non-fatal per-plugin diagnostics.
func SyncDynamicPlugins(specs []declarative.Spec) []error {
	var errs []error
	nextOrder := make([]string, 0, len(specs))
	nextMap := make(map[string]dynPlugin, len(specs))
	for _, spec := range specs {
		id := strings.TrimSpace(spec.ID)
		if id == "" {
			continue
		}
		if IsBuiltinSeedID(id) {
			errs = append(errs, fmt.Errorf("dynamic acp plugin %q cannot override built-in CLI", id))
			continue
		}
		if _, dup := nextMap[id]; dup {
			errs = append(errs, fmt.Errorf("duplicate dynamic acp plugin %q", id))
			continue
		}
		manifest, createMain, err := declarative.Compile(spec)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		specBytes, _ := json.Marshal(spec)
		dp := dynPlugin{
			manifest: manifest,
			specFP:   string(specBytes),
			entry:    Entry{CreateMain: createMain},
		}
		dp.plugin = clisdk.CliPlugin{
			Manifest: manifest,
			Main: func(clisdk.CliMainHost) (*clisdk.CliMainImpl, error) {
				return Impl(id), nil
			},
		}
		nextOrder = append(nextOrder, id)
		nextMap[id] = dp
	}
	dynMu.Lock()
	dynOrder = nextOrder
	dynEntries = nextMap
	dynMu.Unlock()
	return errs
}

// DynamicManifests returns cloned manifests of all currently active dynamic ACP CLI plugins.
func DynamicManifests() []*util.Obj {
	dynMu.RLock()
	defer dynMu.RUnlock()
	out := make([]*util.Obj, 0, len(dynOrder))
	for _, id := range dynOrder {
		if dp, ok := dynEntries[id]; ok && dp.manifest != nil {
			out = append(out, dp.manifest.Clone())
		}
	}
	return out
}

// AllOrdered returns built-in IDs in display order followed by active dynamic plugin IDs.
func AllOrdered() []string {
	dynMu.RLock()
	defer dynMu.RUnlock()
	if len(dynOrder) == 0 {
		return Ordered
	}
	out := make([]string, 0, len(Ordered)+len(dynOrder))
	out = append(out, Ordered...)
	out = append(out, dynOrder...)
	return out
}

// AllIDs returns all built-in and active dynamic plugin IDs sorted ascending.
func AllIDs() []string {
	dynMu.RLock()
	defer dynMu.RUnlock()
	if len(dynOrder) == 0 {
		return IDs
	}
	out := make([]string, 0, len(IDs)+len(dynOrder))
	out = append(out, IDs...)
	out = append(out, dynOrder...)
	sort.Strings(out)
	return out
}

// AllPluginMap returns built-in plugins merged with active dynamic ACP plugins.
func AllPluginMap() map[string]clisdk.CliPlugin {
	dynMu.RLock()
	defer dynMu.RUnlock()
	out := make(map[string]clisdk.CliPlugin, len(Plugins)+len(dynEntries))
	for k, v := range Plugins {
		out[k] = v
	}
	for k, dp := range dynEntries {
		out[k] = dp.plugin
	}
	return out
}

// IsRegisteredCliID reports whether v is a built-in or active dynamic ACP CLI ID.
func IsRegisteredCliID(v any) bool {
	return IsBuiltinCliID(v)
}

// IsBuiltinCliID：v 是否内置或已激活的动态 ACP CLI 的 id。
func IsBuiltinCliID(v any) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	if _, known := entries[s]; known {
		return true
	}
	dynMu.RLock()
	_, dyn := dynEntries[s]
	dynMu.RUnlock()
	return dyn
}

// Get：id 对应的条目（内置或动态；都没有则 ok=false）
func Get(id string) (Entry, bool) {
	if e, ok := entries[id]; ok {
		return e, true
	}
	dynMu.RLock()
	dp, ok := dynEntries[id]
	dynMu.RUnlock()
	if ok {
		return dp.entry, true
	}
	return Entry{}, false
}

// Manifests = BUILTIN_MANIFESTS（与 catalog 同一对象；调用方需修改时 Clone）。
var Manifests = func() *util.Obj {
	o := util.NewObj()
	for _, id := range IDs {
		o.Set(id, catalog.Manifest(id))
	}
	return o
}()

// Renderers = BUILTIN_RENDERER。
var Renderers = func() *util.Obj {
	o := util.NewObj()
	for _, id := range IDs {
		o.Set(id, sh.RendererInfo(catalog.Manifest(id)))
	}
	return o
}()

func Manifest(id string) *util.Obj {
	if m := catalog.Manifest(id); m != nil {
		return m
	}
	dynMu.RLock()
	dp, ok := dynEntries[id]
	dynMu.RUnlock()
	if ok {
		return dp.manifest
	}
	return nil
}

// Plugins：内置插件（插件宿主用）。Main 返回 Impl(id) 那一份：宿主和直接调 Impl 的地方（账号、权限、模型参数、
// 历史、斜杠命令……）用的是同一个实例，不会各建一份、状态分叉
var Plugins = func() map[string]clisdk.CliPlugin {
	out := map[string]clisdk.CliPlugin{}
	for _, id := range IDs {
		out[id] = clisdk.CliPlugin{Manifest: catalog.Manifest(id),
			Main: func(clisdk.CliMainHost) (*clisdk.CliMainImpl, error) { return Impl(id), nil }}
	}
	return out
}()

var (
	implMu sync.Mutex
	impls  = map[string]*clisdk.CliMainImpl{}
)

// Impl：id 的主进程实现（插件能力：权限、账号、历史、斜杠命令、终端……；每个 id 只建一次）；不是内置或动态的返回 nil
func Impl(id string) *clisdk.CliMainImpl {
	if e, ok := entries[id]; ok {
		implMu.Lock()
		defer implMu.Unlock()
		if m := impls[id]; m != nil {
			return m
		}
		m := e.CreateMain()
		impls[id] = m
		return m
	}
	dynMu.Lock()
	defer dynMu.Unlock()
	dp, ok := dynEntries[id]
	if !ok {
		return nil
	}
	if dp.impl == nil && dp.entry.CreateMain != nil {
		dp.impl = dp.entry.CreateMain()
		dynEntries[id] = dp
	}
	return dp.impl
}

// DisplayName：清单的显示名（「Gemini」）；不是内置的返回空
func DisplayName(id string) string {
	if m := Manifest(id); m != nil {
		return util.Str(m.Get("displayName"))
	}
	return ""
}

// FullName：完整名称（「Gemini CLI」：清单 fullName，缺省 = 显示名）；不是内置的返回空
func FullName(id string) string {
	if m := Manifest(id); m != nil {
		if f := util.Str(m.Get("fullName")); f != "" {
			return f
		}
	}
	return DisplayName(id)
}

// 清单 host 段：内核运行它要知道的事

func hostObj(id string) *util.Obj {
	if h := catalog.Host(id); h != nil {
		return h
	}
	if m := Manifest(id); m != nil {
		if h, ok := m.Get("host").(*util.Obj); ok {
			return h
		}
	}
	return nil
}

func hostList(id, key string) []string {
	if IsBuiltinSeedID(id) {
		return catalog.HostList(id, key)
	}
	h := hostObj(id)
	if h == nil {
		return nil
	}
	raw, ok := h.Get(key).([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if s := util.Str(x); s != "" {
			out = append(out, s)
		}
	}
	return slices.Clone(out)
}

// HomeDirs returns host.homeDirs for built-in or active dynamic ACP CLI plugins.
func HomeDirs(id string) []string { return hostList(id, "homeDirs") }

// MinNode：要求的最低 Node 主版本（0 = 不检查）
func MinNode(id string) int {
	h := hostObj(id)
	if h == nil {
		return 0
	}
	n, _ := h.Get("minNode").(float64)
	return int(n)
}

// SelfUpdate：能不能用 `<bin> update` 自己更新：""（只走 npm）、"native"（原生安装 / 来源不明时）、"always"
func SelfUpdate(id string) string {
	h := hostObj(id)
	if h == nil {
		return ""
	}
	return util.Str(h.Get("selfUpdate"))
}

// Vendor：官方账号的模型厂商（网关 provider id）
func Vendor(id string) string {
	h := hostObj(id)
	if h == nil {
		return ""
	}
	return util.Str(h.Get("vendor"))
}

// AcpArgs：以 ACP 长驻会话启动时的参数
func AcpArgs(id string) []string { return hostList(id, "acpArgs") }

// HomeEnv：指定 CLI 主目录的环境变量（账号目录 / 第三方私有目录经它传入）
func HomeEnv(id string) string {
	h := hostObj(id)
	if h == nil {
		return ""
	}
	return util.Str(h.Get("homeEnv"))
}

// PlanFollowUp：计划模式一轮做完后由 Nomi 提供「执行这个计划」
func PlanFollowUp(id string) bool {
	h := hostObj(id)
	if h == nil {
		return false
	}
	b, _ := h.Get("planFollowUp").(bool)
	return b
}

// NomiCommand：有 ~/.nomi/bin 下的 nomi-<id> 命令
func NomiCommand(id string) bool {
	h := hostObj(id)
	if h == nil {
		return false
	}
	b, _ := h.Get("nomiCommand").(bool)
	return b
}

// Capability：清单 capabilities 里的布尔能力（officialAccount、thirdParty、usageQuota、terminalCommand……）
func Capability(id, name string) bool {
	m := Manifest(id)
	if m == nil {
		return false
	}
	caps, _ := m.Get("capabilities").(*util.Obj)
	if caps == nil {
		return false
	}
	b, _ := caps.Get(name).(bool)
	return b
}

// Transport：清单的传输（stream-json / app-server / acp / exec / dsh）
func Transport(id string) string {
	if m := Manifest(id); m != nil {
		return util.Str(m.Get("transport"))
	}
	return ""
}

// ModelSwitch：清单里的模型切换方式（inplace | restart | gateway）。
func ModelSwitch(id string) string {
	if m := Manifest(id); m != nil {
		return util.Str(m.Get("modelSwitch"))
	}
	return ""
}

// FallbackTransport：清单的退路传输（如 grok 的 exec）；没有返回空
func FallbackTransport(id string) string {
	if m := Manifest(id); m != nil {
		return util.Str(m.Get("fallbackTransport"))
	}
	return ""
}

// Acp：插件声明的 ACP 专属扩展能力；没有返回 nil
func Acp(id string) *clisdk.AcpCapability {
	if m := Impl(id); m != nil {
		return m.Acp
	}
	return nil
}

// Binaries：可执行文件名（清单 binary.names）
func Binaries(id string) []string {
	m := Manifest(id)
	if m == nil {
		return nil
	}
	b, _ := m.Get("binary").(*util.Obj)
	if b == nil {
		return nil
	}
	out := []string{}
	if names, ok := b.Get("names").([]any); ok {
		for _, n := range names {
			out = append(out, util.Str(n))
		}
	}
	return out
}

func installField(id, key string) string {
	m := Manifest(id)
	if m == nil {
		return ""
	}
	b, _ := m.Get("binary").(*util.Obj)
	if b == nil {
		return ""
	}
	in, _ := b.Get("install").(*util.Obj)
	if in == nil {
		return ""
	}
	return util.Str(in.Get(key))
}

// NpmPackage：npm 包名（清单 binary.install.npm）；不是 npm 装的返回空
func NpmPackage(id string) string { return installField(id, "npm") }

// InstallScript：macOS / Linux 官方安装脚本（清单 binary.install.script）
func InstallScript(id string) string { return installField(id, "script") }

// WindowsInstallScript：Windows PowerShell 官方安装脚本（清单 binary.install.windowsScript）
func WindowsInstallScript(id string) string { return installField(id, "windowsScript") }

// SpecFingerprint returns the serialized declarative spec fingerprint for a dynamic plugin.
func SpecFingerprint(id string) string {
	dynMu.RLock()
	dp, ok := dynEntries[id]
	dynMu.RUnlock()
	if !ok {
		return ""
	}
	return dp.specFP
}

// BinEnv：指定可执行文件路径的环境变量（NOMI_<ID>_BIN；非字母数字替换为 _）
func BinEnv(id string) string {
	var b strings.Builder
	b.Grow(len(id))
	for _, r := range strings.ToUpper(id) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return "NOMI_" + b.String() + "_BIN"
}

// Where：满足条件的内置及已激活动态 id（按 AllOrdered）
func Where(pred func(id string) bool) []string {
	out := []string{}
	for _, id := range AllOrdered() {
		if pred(id) {
			out = append(out, id)
		}
	}
	return out
}

// All：所有内置 id（按 Ordered）
func All(string) bool { return true }

// UsesAcp：清单的传输是 ACP（长驻会话走 ACP 驱动）
func UsesAcp(id string) bool { return Transport(id) == "acp" }

// WithAccounts：能多账号（插件有 Accounts）
func WithAccounts(id string) bool { return Impl(id) != nil && Impl(id).Accounts != nil }

// WithHistory：能列历史会话（清单 capabilities.history；插件的 History 与 Transcript 要与它一致，测试检查）
func WithHistory(id string) bool { return Capability(id, "history") }

// WithThirdParty：能接第三方模型（清单 thirdParty；经 Nomi 网关）
func WithThirdParty(id string) bool { return Capability(id, "thirdParty") }

// WithQuota：能查订阅额度（清单 usageQuota）
func WithQuota(id string) bool { return Capability(id, "usageQuota") }

// LocalOnly：既没有 Nomi 管理的官方账号也不走第三方网关转发，仅使用本机 CLI 登录
func LocalOnly(id string) bool {
	return IsBuiltinCliID(id) && !WithAccounts(id) && !WithThirdParty(id)
}

// InteractiveOnly：仅限人工直接交互的薄客户端（禁止自动化编排、跨模型上下文回放与外层系统提示注入）
func InteractiveOnly(id string) bool { return Capability(id, "interactiveOnly") }
