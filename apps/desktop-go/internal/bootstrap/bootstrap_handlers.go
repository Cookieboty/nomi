package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"path/filepath"
	"sync/atomic"
	"time"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/browserwindow"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/remotepeers"
	mobilecphost "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/hostadapter"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/tabwindows"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/extrt"
	mainchathost "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/host"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/accounts"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/extagents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/fleet"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/sideterminal"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/character"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/island"
	islandpending "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/island/pending"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots/botrt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/media/voice"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/mediahandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/providerlink"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/sshremote"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/resourcepreview"
	gwnet "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/net"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/nodeproc"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/procs"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

func (a *bootstrapApp) initHandlers() {
	shellhandlers.InstallGateway(a.router, a.gatewaySvc)
	if a.bundle != nil && a.bundle.Plugins != nil {
		a.bundle.Plugins.SetOpenExternal(a.ports.OpenExternal)
		if a.bundle.Account != nil {
			a.bundle.Account.SetOpenExternal(a.ports.OpenExternal)
			a.addCleanup("account", a.bundle.Account.Close)
		}
		if a.gatewaySvc != nil {
			a.bundle.Plugins.SetManagedGateway(a.gatewaySvc)
		}
	}
	// 第三方供应商链接 nomi://provider/*（docs/integrations/provider-link.md）：宿主经 OnURL 转来，确认框在对话窗口
	a.providerLinks = providerlink.New(providerlink.Deps{
		Gateway: func() providerlink.Gateway {
			if a.gatewaySvc == nil {
				return nil
			}
			return a.gatewaySvc
		},
		OpenExternal: a.ports.OpenExternal,
		Publish:      func(o []providerlink.Offer) { a.router.Emit("providerLink.changed", o) },
		Reveal: func() {
			if a.sh != nil {
				a.sh.Show(shell.Chat)
			}
		},
		// 与网关连上游同一套规则：拒绝本机 / 局域网；代理生效时公网域名跳过本地 DNS 解析
		AssertPublic: func(u string) error {
			parsed, _, isLit, err := gwnet.ValidateUpstreamURL(u, gwnet.GuardOpts{})
			if err != nil {
				var blocked *gwnet.UpstreamBlockedError
				if errors.As(err, &blocked) {
					return &providerlink.Error{Code: "private_host"}
				}
				return &providerlink.Error{Code: "network"}
			}
			if !isLit && gwnet.HasActiveProxyForURL(parsed) {
				return nil
			}
			if _, _, err := gwnet.ResolveUpstreamAddresses(context.Background(), u, gwnet.GuardOpts{}); err != nil {
				var blocked *gwnet.UpstreamBlockedError
				if errors.As(err, &blocked) {
					return &providerlink.Error{Code: "private_host"}
				}
				return &providerlink.Error{Code: "network"}
			}
			return nil
		},
		Logger: deps.StdLogger{Prefix: "[provider-link]"},
	})
	shellhandlers.InstallProviderLink(a.router, a.providerLinks)
	shellhandlers.InstallTerminal(a.router, shellhandlers.NewGatewayTerminal(a.userData, a.gatewaySvc, deps.StdLogger{Prefix: "[gateway]"}))
	// 语音输入（voice.*）/ 朗读（tts.*）/ nav.openVoiceSettings
	voiceSvc, _ := mediahandlers.Wire(mediahandlers.WireDeps{
		Providers:   mediahandlers.GatewayProviders(a.aiGateway),
		Credentials: mediahandlers.GatewayCredentials(a.aiGateway),
		UserData:    a.userData,
		Router:      a.router,
		Config:      a.bundle.Config,
		Env:         processEnv(),
		T:           i18n.T,
		Logf:        log.Printf,
		LocalOnly:   func() bool { return a.desktopSvc.Broker.View().LocalOnly },
		Audit: func(e voice.AuditEvent) {
			a.desktopSvc.Audit.Append(desktop.AuditEntry{Tool: e.Tool, Decision: e.Decision, Result: e.Result, Ms: e.Ms,
				Source: "voice", Provider: e.Provider}, json.RawMessage(util.Stringify(e.Args)))
		},
		OpenChat: func() {
			if a.sh != nil {
				a.sh.Show(shell.Chat)
			}
		},
		OpenChatOnceLoaded: func() func(func()) {
			if l, ok := a.sh.(interface {
				ShowOnceLoaded(shell.WindowKind) func(func())
			}); ok {
				return l.ShowOnceLoaded(shell.Chat)
			}
			if a.sh != nil {
				a.sh.Show(shell.Chat)
			}
			return nil
		},
		DefaultWakePhrase: func() string {
			for _, p := range []*character.Pack{a.charSvc.Resolved(), a.charSvc.Builtin()} {
				if p != nil {
					if w := util.JSTrim(p.Locales["zh"].WakePhrase); w != "" {
						return w
					}
				}
			}
			return ""
		},
	})
	a.shellP = installShellProcs(a.router, a.userData, &a.sh, a.gatewaySvc, a.requestQuit)
	a.addCleanup("cli-trace", a.shellP.Diagnostics.CliTrace.FlushSync)
	a.addCleanup("quality", a.shellP.Quality.Dispose)
	gatewayRequests := wireGatewayRequests(a.userData, a.shellP)
	gatewayRequestsRef.Store(gatewayRequests)
	a.addCleanup("gateway-requests", gatewayRequests.Dispose)
	sshMgr := sshremote.NewManager(a.userData)
	sshremote.SetDefault(sshMgr)
	a.addCleanup("sshremote", sshMgr.CloseAll)
	projs := wireProjects(a.router, a.userData, a.desktopSvc.Broker, sshMgr)
	botrt.RegisterProjectTools(a.toolRegistry, projs)
	if a.bundle != nil && a.bundle.Studio != nil {
		a.bundle.Studio.SetProjectRootResolver(func(projectID string) string {
			return projs.Roots(projectID).Primary
		})
	}
	if a.b8 != nil && a.b8.Bots != nil {
		a.b8.Bots.SetActionHelpers(nil, func(projectID string) string {
			return projs.Roots(projectID).Primary
		})
		a.b8.Bots.SetProjectLister(func() []bots.ProjectSummary {
			return botrt.ProjectSummariesOf(projs)
		})
	}
	a.wireFileWatch(projs)
	a.previewResources = resourcepreview.New(a.userData)
	a.previewResources.Remote = sshMgr
	a.previewResources.Permissions = a.desktopSvc.Broker
	a.previewResources.ProjectRoots = projectRootsOf(projs)
	a.previewResources.OpenExternal = a.ports.OpenExternal
	a.previewResources.OpenFile = func(path string) error {
		if message := a.ports.OpenPath(path); message != "" {
			return errors.New(message)
		}
		return nil
	}
	a.addCleanup("preview-resources", a.previewResources.Shutdown)
	lr := nodeproc.ConfigureLedger(filepath.Join(a.userData, "runtime", "live-procs.json"))
	if lr.Owned {
		a.addCleanup("nodeproc-ledger", nodeproc.ShutdownLedger)
	}
	cliPlugins, disposeHarness := wireHarness(a.router, a.userData, a.home, a.ports, a.gatewaySvc, a.shellP.Quality,
		a.desktopSvc.Broker.CheckCliWorkspace, a.desktopSvc.Broker.CliEnvAllow, sandboxDeps(a.desktopSvc.Broker), projs, lr.Owned, a.bundle.Conversations)
	if harnessAccounts != nil {
		harnessAccounts.SetSuggestGateway(func(ctx context.Context, provider, model *string, system, userJSON string) (string, error) {
			cf := a.chatFacadeRef.Load()
			if cf == nil {
				return "", errors.New("ai service not ready")
			}
			role, maxTok := "chat", float64(128)
			resp, err := cf.SendMessage(ctx, &facade.ChatStreamOptions{
				Role: &role, Provider: provider, Model: model, NoContext: true, MaxTokens: &maxTok,
				Messages: []blm.ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: userJSON}},
				Signal:   ctx.Done(),
			})
			if err != nil || resp == nil || resp.FinishReason != "stop" || len(resp.ToolCalls) > 0 {
				return "", err
			}
			return resp.Content, nil
		})
	}
	cliImageStore := &cli.MessageImageStore{ChatRoot: filepath.Join(a.userData, "chat"), DirOK: cliImageDirectoryAllowed}
	refreshManagedCLI := mainchathost.WireManagedCLIs(a.bundle.ConversationRuntime, a.bundle.Conversations, projs, mainchathost.Deps{
		Gateway:              a.gatewaySvc,
		Accounts:             harnessAccounts,
		AskBroker:            askBroker,
		ContextMcp:           mainchatContextMcp(a.bundle.ConversationRuntime),
		ContextBridgeStatus:  mainchatContextBridgeStatus,
		ComputerBridgeStatus: computerBridgeReady,
		ExtraMcps: func(convID, backend, label string, readOnly bool) []*mainchathost.McpServerSpec {
			var out []*mainchathost.McpServerSpec
			if spec := mainchatComputerMcp(a.bundle.ConversationRuntime, convID, backend, label, readOnly); spec != nil {
				out = append(out, spec)
			}
			if !readOnly && a.b8 != nil && a.b8.Ext != nil && a.bundle.Plugins != nil {
				for _, sp := range a.b8.Ext.ActiveCliPluginMcpSpecs(backend, a.bundle.Plugins.IsSharedWithCli) {
					out = append(out, &mainchathost.McpServerSpec{Name: harness.SanitizePluginMcpName(sp.PluginID, sp.ServerID), Command: sp.Command, Args: sp.Args, URL: sp.URL})
				}
			}
			return out
		},
		ImageStore: cliImageStore,
		OnModelCatalog: func(backend, source string, catalog *util.Obj) {
			if harnessOrch != nil {
				harnessOrch.CacheOfficialModelCatalog(backend, source, catalog)
			}
		},
	})
	if a.bundle.Plugins != nil {
		a.bundle.Plugins.RegisterConsumer(cli.NewAcpCliPluginConsumer(a.bundle.Plugins, cliPlugins, func() {
			refreshManagedCLI("")
		}))
		go a.bundle.Plugins.SyncConsumers()
	}

	// External agent drivers (user + plugin) register into managed mainchat as ext.<id>.
	if a.bundle.ExtAgents != nil {
		extReg := extrt.NewRegistrar(
			a.bundle.ConversationRuntime,
			a.userData,
			func(id string) (string, error) { return mainchathost.ProjectCwd(a.bundle.Conversations, projs, id) },
			a.desktopSvc.Broker.CheckCliWorkspace,
			a.bundle.ExtAgents.BuildLaunchSpec,
		)
		extReg.SetImageStore(cliImageStore)
		a.bundle.ConversationRuntime.SetExternalChoices(func(convID string) []mainchat.RuntimeChoice {
			_, cwdErr := mainchathost.ProjectCwd(a.bundle.Conversations, projs, convID)
			hasProject := convID == "" || cwdErr == nil
			list := a.bundle.ExtAgents.List()
			out := make([]mainchat.RuntimeChoice, 0, len(list))
			for _, d := range list {
				if d.Enabled {
					out = append(out, extrt.Choice(d, hasProject))
				}
			}
			return out
		})
		syncExt := func(list []extagents.ExternalAgentDriver) { extReg.Sync(list) }
		unsubExt := a.bundle.SubscribeExtAgentsChange(syncExt)
		a.addCleanup("ext-agents-sub", unsubExt)
		syncExt(a.bundle.ExtAgents.List())
	}

	a.registerShellPathHook(func() {
		refreshManagedCLI("")
		a.router.EmitTo("cli.launcherChanged", cli.LaunchersView(), "chat")
	})
	a.bundle.ConversationRuntime.SetLocalOnly(a.desktopSvc.Broker.LocalOnly)
	worktreeMainchatRef.Store(a.bundle.ConversationRuntime)
	a.bundle.ConversationRuntime.SetBeforeTurnCapture(func(convID, turnID, cwd string) {
		captureConvCheckpoint(context.Background(), convID, turnID, cwd)
	})
	harnessOrch.AttachPreview(a.previewResources)
	wireNomiBroker(a.desktopSvc.Broker, harnessOrch)
	wireComputerHarness(harnessOrch)
	wireContextHarness(harnessOrch)
	migrateToProjects(projs, a.userData, a.bundle.Conversations, harnessOrch, taskRuntime(a.b8.Tasks))
	watchSandboxPolicy(a.desktopSvc.Broker, harnessOrch)
	taskCliFinished.attach(harnessOrch)
	// 委派 / 任务直接改同一仓库：按文件、按优先级裁决；启动时清理没人认领的委派 worktree
	wireDelegateClaims(harnessOrch)
	go func() {
		sweepDelegateWorktrees(harnessOrch, a.b8.Tasks, a.b8.Bots)
		closeStaleDelegatedTabs(harnessOrch)
	}()
	// 命令自动审核：交给 Nomi 的辅助模型（摘要角色，没设时跟主模型）判风险。没配模型、或这个模型在云端
	// 且用户还没同意过发送（不为审核额外弹窗）时不审，照旧交给人确认
	a.desktopSvc.Broker.AIReview = harnessOrch.AiReviewEnabled
	a.desktopSvc.Broker.Reviewer = func(ctx context.Context, in desktop.CommandReviewInput) *desktop.CommandReview {
		bg := desktop.BackgroundFrom(ctx)
		if !a.desktopSvc.Broker.CanSendQuietly(a.desktopSvc.ProviderFor("summary")) &&
			!(bg != nil && bg.Autonomous && !bg.Tainted && !a.desktopSvc.Broker.LocalOnly()) {
			return nil
		}
		return desktop.ReviewCommand(ctx, in, func(c context.Context, msgs []map[string]string) (string, error) {
			chatFacade := a.chatFacadeRef.Load()
			if chatFacade == nil {
				return "", errors.New(i18n.T("electron.common.ai-service-not-ready"))
			}
			role := "summary"
			cm := make([]blm.ChatMessage, 0, len(msgs))
			for _, m := range msgs {
				cm = append(cm, blm.ChatMessage{Role: m["role"], Content: m["content"]})
			}
			resp, err := chatFacade.SendMessage(c, &facade.ChatStreamOptions{Role: &role, Messages: cm, Signal: c.Done()})
			if err != nil {
				return "", err
			}
			return resp.Content, nil
		}, 0)
	}
	// 素材库：新生成的图按提示词让辅助模型（摘要角色）分类；同命令审核一样，没配模型、或模型在云端而用户还没同意
	// 发送时不分（留着关键词规则的结果）
	a.chatAssetsLib.SetClassify(func(prompt string) (string, error) {
		chatFacade := a.chatFacadeRef.Load()
		if chatFacade == nil || !a.desktopSvc.Broker.CanSendQuietly(a.desktopSvc.ProviderFor("summary")) {
			return "", nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		role := "summary"
		resp, err := chatFacade.SendMessage(ctx, &facade.ChatStreamOptions{Role: &role, Signal: ctx.Done(),
			Messages: []blm.ChatMessage{
				{Role: "system", Content: chatassets.ClassifyInstruction},
				{Role: "user", Content: prompt},
			}})
		if err != nil {
			return "", err
		}
		return chatassets.ParseCategory(resp.Content), nil
	})
	a.desktopSvc.Broker.OnReviewed = func(tool string, r *desktop.CommandReview) {
		log.Printf("[desktop] command reviewed tool=%s risk=%s authorization=%s outcome=%s", tool, r.Risk, r.Authorization, r.Outcome)
	}
	a.addCleanup("coding", wireCoding(a.router, a.userData, a.bundle.Conversations, cliPlugins, a.desktopSvc, a.gatewaySvc, a.toolRegistry, a.b8.Tasks, func(fn func() bool) { a.cliAvailable.Store(&fn) }, refreshManagedCLI))
	a.addCleanup("swarm", wireSwarm(a.router, a.userData, a.desktopSvc, a.toolRegistry, a.bundle.Conversations, func(ctx context.Context, sysPrompt, userPrompt string) (string, error) {
		chatFacade := a.chatFacadeRef.Load()
		if chatFacade == nil {
			return "", errors.New("chat facade unavailable")
		}
		role := "chat"
		resp, err := chatFacade.SendMessage(ctx, &facade.ChatStreamOptions{
			Role:   &role,
			Signal: ctx.Done(),
			Messages: []blm.ChatMessage{
				{Role: "system", Content: sysPrompt},
				{Role: "user", Content: userPrompt},
			},
		})
		if err != nil {
			return "", err
		}
		return resp.Content, nil
	}))
	a.addCleanup("agents", wireAgents(a.router, a.userData, a.desktopSvc))
	a.addCleanup("fleet", wireFleet(a.router, a.userData, a.b8.Tasks, a.chatHandlers, a.toolRegistry, a.bootTasksReady, lr.CrashLoopDetected))
	islHub, stopIslPending := islandpending.Wire(a.isl, islandpending.Sources{
		Orch:       islandHarnessOf(harnessOrch),
		Tasks:      a.b8.Tasks,
		Bots:       a.b8.Bots,
		BotsEvents: a.b8,
		Desktop:    a.desktopSvc,
		AskBroker: askBroker,
		OnWire:    func() { trackIslandActiveTab(harnessOrch) },
		Open:      func(target, id string) { islandOpenItem(a.sh, a.router, target, id) },
		Screen:    func() island.Screen { return islandScreenOf(a.sh) },
	})
	islandHub.Store(islHub)
	a.addCleanup("island-pending", stopIslPending)
	wireScreenAndPending(a.router, a.userData, a.rootLog, a.desktopSvc)
	a.addCleanup("harness", disposeHarness)
	// 对话标签弹到独立窗口（chatWindow.*）：外壳在后面才建，按需取
	tw := tabwindows.New(func() tabwindows.Opener {
		if o, ok := a.sh.(tabwindows.Opener); ok {
			return o
		}
		return nil
	}, func(event string, data any) { a.router.EmitTo(event, data, "chat") })
	tw.SetCallerEmitter(a.router.EmitToCaller)
	tabwindows.Register(a.router, tw)
	// 内置浏览器窗口（browserWindow.*）：网页放在独立原生窗口里（不是 iframe，见 shell.BrowserHost）；
	// 外壳没实现时 show 返回 unsupported，视图退到「在系统浏览器打开」
	browserwindow.Register(a.router, a.browsers)
	sideTermMgr := sideterminal.New(sideterminal.Deps{
		ProjectPrimary: func(id string) string { return projs.Roots(id).Primary },
		FindProjectPrimary: func(dir string) string {
			if p, ok := projs.FindContaining(dir); ok {
				return projs.Roots(p.ID).Primary
			}
			return ""
		},
		IsDeniedDir: a.desktopSvc.Broker.CheckProtectedDir,
		CheckProjectDir: func(dir string) string {
			_, reason := a.desktopSvc.Broker.CheckProjectFolder(dir)
			return reason
		},
		TabPids: func(tabID string) []int {
			if harnessOrch == nil {
				return nil
			}
			return harnessOrch.TabPids(tabID)
		},
		AllTabPids: func() map[string][]int {
			if harnessOrch == nil {
				return nil
			}
			return harnessOrch.AllTabPids()
		},
		Emit:           func(event string, data any) { a.router.EmitTo(event, data, "chat") },
		StartRemotePTY: sideterminal.RemotePTYStarter(sshMgr),
	})
	a.addCleanup("side-terminal", sideTermMgr.CloseAll)
	sideterminal.Register(a.router, sideTermMgr)
	go sideTermMgr.ReapOrphanHelpers()
	// 手机控制面（internal/core/app/mobilecp，见 docs/design/mobile-control-plane.md）：默认关闭。
	// phoneCtl 要等会话适配器，在 procs.Install 之后才构造，所以这里只登记过程，
	// 用 getter 拿到稍后填好的实例（没填好时回 UNAVAILABLE）。
	var phoneCtlHolder atomic.Pointer[mobilecp.Service]
	shellhandlers.InstallMobileCp(a.router, func() *mobilecp.Service { return phoneCtlHolder.Load() })
	shellhandlers.InstallRemotePeers(a.router, func() *remotepeers.Service { return a.remotePeers })
	log.Printf("[desktop-go] %d contract procedures stubbed (not implemented yet)", procs.Install(a.router))

	sessions := mobilecphost.NewSessionSource(a.bundle.Conversations, a.bundle.ConversationRuntime,
		func() *harness.Orchestrator { return harnessOrch })
	sessions.SetWorkspace(projs, func(ids []string) {
		a.router.EmitTo("conversations.changed", map[string]any{"source": "mobilecp", "ids": ids, "index": true}, "chat")
	})
	sessions.SetChatAssets(a.chatAssetsLib, filepath.Join(a.userData, "chat", "images"))
	sessions.SetModelsAndQuota(a.gatewaySvc, func() *usage.UsageService { return usageRef.Load() }, func() *accounts.AccountService { return accountsRef.Load() })
	sessions.SetAskAndWorkspaceGuard(askBroker, a.desktopSvc.Broker.CheckProtectedDir, a.desktopSvc.Broker.CheckProjectFolder)
	sessions.SetBoardServices(a.b8.Tasks, func() *fleet.Service { return fleetSvc.Load() })
	sessions.SetSwarmService(func() *swarm.Service { return swarmSvcRef.Load() })
	sessions.SetBots(a.b8.Bots, a.b8.Complete)
	sessions.SetBotsCompleteFor(func(bot *bots.BotSpec) deps.CompleteFunc { return a.ensureBotRT().CompleteForSpec(bot, a.b8.Complete) })
	sessions.SetVoice(voiceSvc)
	sessions.SetIntelligence(a.b8.Mem, a.b8.KB, a.userData)
	phoneCtl, remoteSvc := remotepeers.Wire(remotepeers.WireConfig{
		UserData: a.userData, HomeDir: a.home, Router: a.router, Sessions: sessions, BootstrapLink: a.opts.BootstrapLink,
		ServeConvAsset: a.bundle.Conversations.Assets().ServeRequest, ChatBgPreset: chatBgPresetFile,
		OnPhoneCtlReady: a.opts.OnPhoneCtlReady, AddCleanup: a.addCleanup,
	})
	a.remotePeers = remoteSvc
	phoneCtlHolder.Store(phoneCtl)
	mobilecphost.WireSessions(sessions, phoneCtl, a.bundle.RuntimeListeners, harnessOrch, func(fn func()) {
		mobilecpAskListener.Store(&fn)
	})
	if unsubBots := mobilecphost.WireBots(a.b8, phoneCtl); unsubBots != nil {
		a.addCleanup("mobilecp-bots", unsubBots)
	}
	sessions.AddConversationListeners(a.bundle.ConvListeners)
	if a.chatHandlers != nil {
		sessions.SetUnmanagedChatAborter(a.chatHandlers.AbortConversation)
		a.chatHandlers.OnStreamEvent(sessions.HandleUnmanagedStream)
	}
	go func() {
		if err := phoneCtl.Start(); err != nil {
			log.Printf("[mobilecp] start failed: %v", err)
		}
	}()
	a.addCleanup("mobilecp-sessions", sessions.Close)
	a.handlersReady.Store(true)
	a.maybeWakeTasks()
}
