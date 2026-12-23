package mainchat

import (
	"sort"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

// SetStreamNotify registers a lightweight callback for high-frequency streaming/trace updates.
func (r *Registry) SetStreamNotify(fn func(string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.streamNotify = fn
}
func (r *Registry) Register(name string, f Factory) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.closed && f != nil {
		r.factories[name] = f
	}
}

// RegisterOwned releases cached native processes even when another backend is
// currently selected. The callback runs outside registry/session locks.
func (r *Registry) RegisterOwned(name string, f Factory, release func(string)) {
	r.RegisterStaged(name, f, release, nil, nil)
}

// RegisterStaged lets the host retire old native resources only after a successful switch.
func (r *Registry) RegisterStaged(name string, f Factory, release func(string), begin func(string) func(bool), keepWarm func(string) bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.closed && f != nil {
		r.factories[name] = f
		r.stages[name] = begin
		r.warmChecks[name] = keepWarm
		r.releases[name] = release
	}
}

// Unregister removes a dynamically registered backend factory and invokes its release hook outside locks.
func (r *Registry) Unregister(name string) {
	r.mu.Lock()
	rel := r.releases[name]
	delete(r.factories, name)
	delete(r.releases, name)
	delete(r.stages, name)
	delete(r.warmChecks, name)
	var convIDs []string
	if rel != nil {
		for id := range r.actors {
			convIDs = append(convIDs, id)
		}
	}
	r.mu.Unlock()
	if rel != nil {
		for _, id := range convIDs {
			rel(id)
		}
		// Sentinel "" lets factories with ReleaseAll-style hooks know the whole backend was unregistered.
		rel("")
	}
}

type RuntimeAccountOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type RuntimeModelOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type RuntimeChoice struct {
	ID, Status, Detail, Login  string
	Available, RequiresProject bool
	HasLocalLogin              *bool
	Degraded                   []string
	Accounts                   []RuntimeAccountOption
	Models                     []RuntimeModelOption
	PermissionModes            []string
	Bridges                    *cr.CapabilityBridges
}

func (r *Registry) ConfigFor(id, backend string) RuntimeConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	if perConv := r.configs[id]; perConv != nil {
		return cloneRuntimeConfig(perConv[backend])
	}
	return RuntimeConfig{}
}

func (r *Registry) SetConfig(id, backend string, cfg RuntimeConfig) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.configs == nil {
		r.configs = map[string]map[string]RuntimeConfig{}
	}
	if r.configs[id] == nil {
		r.configs[id] = map[string]RuntimeConfig{}
	}
	r.configs[id][backend] = cloneRuntimeConfig(cfg)
}

func (r *Registry) SetProbe(probe func(string) []RuntimeChoice) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.probe = probe
}

// SetFactoryEnsurer 注册按需补注册工厂回调，用于冷启动 PATH 合并或运行期新装 CLI 时的即时补注册。
func (r *Registry) SetFactoryEnsurer(fn func(name string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ensureFactory = fn
}

// SetExternalChoices appends dynamically registered external-agent choices to Choices().
func (r *Registry) SetExternalChoices(fn func(string) []RuntimeChoice) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.externalChoices = fn
}

// SetPermissionModesLookup 注册纯内存的权限档位查询函数，用于展示态刷新旧会话持久化能力。
func (r *Registry) SetPermissionModesLookup(fn func(backend string) []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.permModes = fn
}

// SetSteerLookup 注册纯内存的 steer 能力查询函数，用于在持久化会话尚未 Reattach 前刷新展示态的 Capabilities.Steer。
func (r *Registry) SetSteerLookup(fn func(backend string) (bool, bool)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.steerLookup = fn
}

// SetBridgesLookup 注册纯内存的能力桥接查询函数，用于在展示态实时反映开关状态。
func (r *Registry) SetBridgesLookup(fn func(backend, convID string) *cr.CapabilityBridges) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bridgesLookup = fn
}

// SetLocalOnly supplies the live privacy setting for native conversation handoffs.
func (r *Registry) SetLocalOnly(fn func() bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.localOnly = fn
}

// SetBeforeTurnCapture 注册发送用户轮次前的工作区快照钩子（失败不阻断对话）。
func (r *Registry) SetBeforeTurnCapture(fn func(convID, turnID, cwd string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.beforeTurnCapture = fn
}
func (r *Registry) Choices(id string) []RuntimeChoice {
	r.mu.Lock()
	probe := r.probe
	extra := r.externalChoices
	r.mu.Unlock()
	var out []RuntimeChoice
	if probe != nil {
		out = append(out, probe(id)...)
	}
	if extra != nil {
		out = append(out, extra(id)...)
	}
	return out
}
func (r *Registry) Available() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []string{}
	if !r.closed && convstore.ManagedSupported() {
		for name := range r.factories {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
