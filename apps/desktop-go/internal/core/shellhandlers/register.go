// Package shellhandlers 把 theme/locale/startup/onboarding 等契约 shell 域的过程挂到 Router。
package shellhandlers

import (
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"path/filepath"
	"sync"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/account"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/onboarding"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/plugins"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/settings"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/startup"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/theme"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/workbench"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/customagents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/hooks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/services"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/studio"
)

type Deps struct {
	UserData    string
	Router      *contract.Router
	OpenChat    func()
	SystemLangs []string
	IsDark      func() bool
	// LiveWindows：宿主存活窗口数（= host.liveWindows；onboarding.mascot 据此判断送达）
	LiveWindows func() int
	// ThemeDialogs：主题包导入 / 导出的系统对话框
	ThemeDialogs ThemeDialogs
	// DeferPluginSync：由宿主 bootstrap 统一追加领域 consumer 后单次触发 SyncConsumers（A1）。
	DeferPluginSync bool
	// BuiltinPluginDirs / BuiltinPluginFS：官方内置插件目录或嵌入式文件系统。
	BuiltinPluginDirs []string
	BuiltinPluginFS   []fs.FS
}

type Bundle struct {
	Theme        *theme.Service
	Account      *account.Service
	Plugins      *plugins.Service
	Studio       *studio.Service
	Workbench    *workbench.Service
	CustomAgents *customagents.Service
	ExtAgents    *extagents.Service
	Hooks        *hooks.Service
	Startup      *startup.Service
	Onboarding   *onboarding.Service
	Locale       *i18n.Service
	Config       *services.ConfigService
	Settings     *settings.Store
	// OnLocaleChange：界面语言变化后回调（= i18n.onChange，人设据此重算）
	OnLocaleChange []func()
	// OnStartupChange：启动偏好变化后回调（= startup.onChange，宿主据此显隐桌面角色）
	OnStartupChange []func(startup.State)
	// ConversationWrites：会话写入的进行情况（退出前等对话窗口排着的写入写完）
	ConversationWrites *ConversationWrites
	// Conversations：会话存储（首启迁移改元信息用；与契约过程共用同一个实例）
	Conversations       *convstore.Store
	ConversationRuntime *mainchat.Registry
	// RuntimeListeners：运行时装好之后才挂上的订阅者（手机控制面的会话适配器，见 wireMobilecpSessions）。
	// 推给对话窗口的事件照旧先走；这里是同在一条链上的第二份。
	RuntimeListeners *RuntimeListeners
	// ConvListeners：convstore 写入后的订阅表（供非托管 Nomi 会话同步到手机控制面）。
	ConvListeners *ConversationListeners
	extAgentsMu   sync.Mutex
	extAgentSubs  map[uint64]func([]extagents.ExternalAgentDriver)
	extAgentSeq   uint64
}

// SubscribeExtAgentsChange thread-safely subscribes to external agent driver changes.
func (b *Bundle) SubscribeExtAgentsChange(fn func([]extagents.ExternalAgentDriver)) func() {
	if b == nil || fn == nil {
		return func() {}
	}
	b.extAgentsMu.Lock()
	if b.extAgentSubs == nil {
		b.extAgentSubs = make(map[uint64]func([]extagents.ExternalAgentDriver))
	}
	b.extAgentSeq++
	id := b.extAgentSeq
	b.extAgentSubs[id] = fn
	b.extAgentsMu.Unlock()
	return func() {
		b.extAgentsMu.Lock()
		delete(b.extAgentSubs, id)
		b.extAgentsMu.Unlock()
	}
}

func (b *Bundle) notifyExtAgentsChange(list []extagents.ExternalAgentDriver) {
	b.extAgentsMu.Lock()
	subs := make([]func([]extagents.ExternalAgentDriver), 0, len(b.extAgentSubs))
	for _, fn := range b.extAgentSubs {
		subs = append(subs, fn)
	}
	b.extAgentsMu.Unlock()
	for _, fn := range subs {
		fn(list)
	}
}

func Install(d Deps) *Bundle {
	r := d.Router
	b := &Bundle{
		Config:   services.NewConfig(d.UserData),
		Settings: settings.New(filepath.Join(d.UserData, "settings.json")),
	}
	b.Theme = theme.New(filepath.Join(d.UserData, "theme.json"), d.IsDark, func(s theme.State) {
		r.Emit("theme.changed", s)
	})
	b.Account = account.New(account.Deps{
		UserData: d.UserData,
		OnChanged: func(st account.State) {
			r.Emit("account.changed", st)
		},
	})
	b.Account.StartBackground()
	InstallAccount(r, func() *account.Service { return b.Account })
	b.Startup = startup.New(filepath.Join(d.UserData, "startup.json"), func(s startup.State) {
		r.Emit("startup.changed", s)
		for _, fn := range b.OnStartupChange {
			fn(s)
		}
	})
	b.Locale = i18n.New(filepath.Join(d.UserData, "locale.json"), d.SystemLangs, func(s i18n.State) {
		r.Emit("locale.changed", s)
		for _, fn := range b.OnLocaleChange {
			fn()
		}
	})
	b.Onboarding = onboarding.New(d.UserData, d.OpenChat, func(s onboarding.State) {
		r.Emit("onboarding.show", s)
	}, func(p onboarding.Profile) {
		r.Emit("onboarding.profileChanged", p)
	})
	b.Onboarding.SetMascotPorts(onboarding.MascotPorts{Publish: r.Emit, LiveWindows: d.LiveWindows})

	b.Conversations = convstore.New(d.UserData)
	if err := b.Conversations.Heal(); err != nil {
		log.Printf("[conversations] index heal pending: %v", err)
	}
	if err := resumeConversationDeletes(b.Conversations); err != nil {
		log.Printf("[conversations] cleanup pending: %v", err)
	}
	if err := b.Conversations.ResumeArchiveImports(); err != nil {
		log.Printf("[conversations] archive rollback pending: %v", err)
	}
	go func(store *convstore.Store) {
		// 启动卫生异步执行：不阻塞首窗出现。
		if gc, err := store.GC(time.Now()); err != nil {
			log.Printf("[conversations] gc pending: %v", err)
		} else if !gc.Empty() {
			log.Printf("[conversations] gc: %d empty conversation(s), %d orphan preview(s), %d stale lock(s)",
				len(gc.EmptyShells), len(gc.OrphanPreviews), len(gc.StaleLocks))
		}
		if _, err := store.Assets().CollectOrphans(time.Now(), 7*24*time.Hour); err != nil {
			log.Printf("[conversation-assets] orphan cleanup pending: %v", err)
		}
	}(b.Conversations)
	b.CustomAgents = customagents.New(d.UserData, func(list []customagents.CustomAgent) {
		r.Emit("customAgents.changed", list)
	})
	b.RuntimeListeners = &RuntimeListeners{}
	b.ConvListeners = &ConversationListeners{}
	b.ConversationRuntime = InstallConversationRuntimeFull(r, b.Conversations, b.RuntimeListeners, b.CustomAgents)
	b.ConversationWrites = InstallConversationsWith(r, b.Conversations, b.ConvListeners, b.ConversationRuntime)
	installConversationExport(r, d.ThemeDialogs)
	installConversationAttachments(r, b.Conversations, d.ThemeDialogs)

	contract.CallTyped(r, gen.ProcThemeGet, func(context.Context, contract.Caller, gen.ThemeGetInputT) (gen.ThemeGetOutputT, error) {
		return contract.Transcode[gen.ThemeGetOutputT](b.Theme.Get())
	})
	contract.CallTyped(r, gen.ProcThemeSet, func(_ context.Context, _ contract.Caller, in gen.ThemeSetInputT) (gen.ThemeSetOutputT, error) {
		prevPlugin := b.Theme.ActivePluginID()
		st, err := b.Theme.Set(in.Pref)
		if err != nil {
			return gen.ThemeSetOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		if b.Plugins != nil && b.Theme.ActivePluginID() != prevPlugin {
			b.Plugins.SyncConsumers()
		}
		return contract.Transcode[gen.ThemeSetOutputT](st)
	})

	installCustomThemes(r, b.Theme, d.ThemeDialogs)
	b.Workbench = workbench.New(d.UserData, func(s workbench.State) {
		if b.Plugins != nil {
			b.Plugins.SetSafeMode(s.SafeMode)
		}
		r.Emit("workbench.changed", s)
	})
	b.Plugins = plugins.NewMarketplaceOnly(filepath.Join(d.UserData, "plugins"), func(list []plugins.InstalledPlugin) {
		r.Emit("plugins.changed", list)
	})
	b.Plugins.PruneRetiredBuiltins(plugins.LibraryID, plugins.CanvasID)
	if err := b.Plugins.RegisterACPAgentsPack(); err != nil {
		log.Printf("[plugins] register acp agents pack: %v", err)
	}
	for _, bfs := range d.BuiltinPluginFS {
		if _, err := b.Plugins.RegisterBuiltinFS(bfs); err != nil {
			log.Printf("[plugins] skip builtin fs: %v", err)
		}
	}
	for _, dir := range d.BuiltinPluginDirs {
		if _, err := b.Plugins.RegisterBuiltinDir(dir); err != nil {
			log.Printf("[plugins] skip builtin dir %s: %v", dir, err)
		}
	}
	b.Plugins.SetSafeMode(b.Workbench.Get().SafeMode)
	b.Studio = studio.New(studio.Options{
		LibraryState: b.Plugins.LibraryState,
		SessionProject: func(id string) (string, bool) {
			raw, ok, err := b.Conversations.ConversationMeta(id)
			var meta struct {
				ProjectID string `json:"projectId"`
			}
			valid := ok && err == nil && json.Unmarshal(raw, &meta) == nil
			return meta.ProjectID, valid
		},
		UserData: d.UserData,
		OnDocChanged: func(ev studio.DocChangedEvent) {
			r.Emit("studio.docChanged", ev)
		},
		OnSummaryChanged: func(sum studio.StudioSummary) {
			r.Emit("studio.summaryChanged", sum)
		},
		OnHandoff: func(ev studio.HandoffEvent) {
			r.Emit("studio.handoffRequested", ev)
		},
	})
	installWorkbench(r, b.Workbench, d.ThemeDialogs)
	installPlugins(r, b.Plugins, b.Workbench, b.Theme, d.ThemeDialogs)
	installStudio(r, b.Studio)
	studio.RegisterBridgeMethods(b.Plugins.Bridge(), b.Studio, b.Plugins, d.ThemeDialogs.SaveFile)

	b.ExtAgents = extagents.New(d.UserData, func(list []extagents.ExternalAgentDriver) {
		b.notifyExtAgentsChange(list)
		r.Emit("extAgents.changed", list)
	})
	b.Hooks = hooks.New(d.UserData, func(list []hooks.HookRule) {
		r.Emit("hooks.changed", list)
	})
	registerShellPluginConsumers(b)
	if !d.DeferPluginSync {
		b.Plugins.SyncConsumers()
	}
	installCustomAgents(r, b.CustomAgents)
	installExtAgents(r, b.ExtAgents)
	installHooks(r, b.Hooks)

	contract.CallTyped(r, gen.ProcStartupGet, func(context.Context, contract.Caller, gen.StartupGetInputT) (gen.StartupGetOutputT, error) {
		return contract.Transcode[gen.StartupGetOutputT](b.Startup.Get())
	})
	contract.CallTyped(r, gen.ProcStartupSet, func(_ context.Context, _ contract.Caller, in gen.StartupSetInputT) (gen.StartupSetOutputT, error) {
		patch := map[string]any{}
		if in.DefaultView != nil {
			patch["defaultView"] = *in.DefaultView
		}
		if in.CloseMain != nil {
			patch["closeMain"] = *in.CloseMain
		}
		if in.ShowMascot != nil {
			patch["showMascot"] = *in.ShowMascot
		}
		st, err := b.Startup.Set(patch)
		if err != nil {
			return gen.StartupSetOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		return contract.Transcode[gen.StartupSetOutputT](st)
	})

	contract.CallTyped(r, gen.ProcLocaleGet, func(context.Context, contract.Caller, gen.LocaleGetInputT) (gen.LocaleGetOutputT, error) {
		return contract.Transcode[gen.LocaleGetOutputT](b.Locale.Get())
	})
	contract.CallTyped(r, gen.ProcLocaleSet, func(_ context.Context, _ contract.Caller, in gen.LocaleSetInputT) (gen.LocaleSetOutputT, error) {
		st, err := b.Locale.Set(in.Pref)
		if err != nil {
			return gen.LocaleSetOutputT{}, &contract.Error{Code: "BAD_INPUT", Message: err.Error()}
		}
		return contract.Transcode[gen.LocaleSetOutputT](st)
	})
	contract.CallTyped(r, gen.ProcLocaleDict, func(context.Context, contract.Caller, gen.LocaleDictInputT) (gen.LocaleDictOutputT, error) {
		return b.Locale.Dict(), nil
	})

	contract.CallTyped(r, gen.ProcOnboardingGet, func(context.Context, contract.Caller, gen.OnboardingGetInputT) (gen.OnboardingGetOutputT, error) {
		return contract.Transcode[gen.OnboardingGetOutputT](b.Onboarding.Get())
	})
	contract.CallTyped(r, gen.ProcOnboardingComplete, func(_ context.Context, _ contract.Caller, in gen.OnboardingCompleteInputT) (gen.OnboardingCompleteOutputT, error) {
		return contract.Transcode[gen.OnboardingCompleteOutputT](b.Onboarding.Complete(in.Skipped != nil && *in.Skipped))
	})
	contract.CallTyped(r, gen.ProcOnboardingReopen, func(context.Context, contract.Caller, gen.OnboardingReopenInputT) (gen.OnboardingReopenOutputT, error) {
		return contract.Transcode[gen.OnboardingReopenOutputT](b.Onboarding.Reopen())
	})
	contract.CallTyped(r, gen.ProcOnboardingProfile, func(context.Context, contract.Caller, gen.OnboardingProfileInputT) (gen.OnboardingProfileOutputT, error) {
		out, err := contract.Transcode[gen.OnboardingProfileOutputT](b.Onboarding.Profile())
		if err != nil {
			return gen.OnboardingProfileOutputT{}, err
		}
		out.Interests = contract.NonNilSlice(out.Interests)
		return out, nil
	})
	contract.CallTyped(r, gen.ProcOnboardingSetProfile, func(_ context.Context, _ contract.Caller, in gen.OnboardingSetProfileInputT) (gen.OnboardingSetProfileOutputT, error) {
		out, err := contract.Transcode[gen.OnboardingSetProfileOutputT](b.Onboarding.SetProfile(in.Role, in.Interests))
		if err != nil {
			return gen.OnboardingSetProfileOutputT{}, err
		}
		out.Interests = contract.NonNilSlice(out.Interests)
		return out, nil
	})
	contract.CallTyped(r, gen.ProcOnboardingMascot, func(_ context.Context, _ contract.Caller, in gen.OnboardingMascotInputT) (gen.OnboardingMascotOutputT, error) {
		return b.Onboarding.Mascot(in), nil
	})

	return b
}
