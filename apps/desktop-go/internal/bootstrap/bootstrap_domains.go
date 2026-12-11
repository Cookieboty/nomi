package bootstrap

import (
	"fmt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/hooks"
	"strconv"
	"strings"

	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/gateway/media"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	aiproviders "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aifacade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/airouter"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aisdk/mcpbridge"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/chatassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	mainchathost "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat/host"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/sidechat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/security"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/connections"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/extensions"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/local"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/knowledgehandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/gwstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/shellhandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/studio"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/hostports"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/migrate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/shell"
)

func (a *bootstrapApp) initDomains() {
	// 知识库 / 记忆 / 定时 / 本地模型 / 导出 / 扩展；Desktop 与桌面工具共用同一个 DesktopService。
	// complete()：知识库 / 记忆 / 日程的 AI 补全，延迟绑定 ChatFacade（AI runtime 未就绪 → electron.common.ai-service-not-ready）
	complete := func(ctx context.Context, msgs []deps.Msg) (string, error) {
		chatFacade := a.chatFacadeRef.Load()
		if chatFacade == nil {
			return "", errors.New(i18n.T("electron.common.ai-service-not-ready"))
		}
		role := "chat"
		cm := make([]blm.ChatMessage, 0, len(msgs))
		for _, m := range msgs {
			cm = append(cm, blm.ChatMessage{Role: m.Role, Content: m.Content})
		}
		resp, err := chatFacade.SendMessage(ctx, &facade.ChatStreamOptions{Role: &role, Messages: cm, Signal: ctx.Done()})
		if err != nil {
			return "", err
		}
		return resp.Content, nil
	}
	// LocalModelService 的 gateway()（没有网关服务时为 null）；网关服务稍后创建，延迟取
	// aiRuntime 的 listProviders / providerCredentials 走网关；知识库与语音共用
	// AIClient 门面（client.memory）稍后创建，记忆服务用时再取
	a.b8 = knowledgehandlers.Wire(knowledgehandlers.WireDeps{
		Gateway: func() local.GatewayLike {
			if a.gatewaySvc == nil {
				return nil
			}
			return shellhandlers.LocalGateway(a.gatewaySvc)()
		},
		Complete:     complete,
		UserData:     a.userData,
		Router:       a.router,
		Secrets:      security.NewSecretBox("extensions"),
		OpenExternal: a.ports.OpenExternal,
		Desktop:      knowledgehandlers.DesktopAdapter{S: a.desktopSvc},
		LegacyReminders: func() []tasks.LegacyReminder {
			out := []tasks.LegacyReminder{}
			if a.desktopSvc.Reminders == nil {
				return out
			}
			for _, r := range a.desktopSvc.Reminders.List(false, 0) {
				out = append(out, tasks.LegacyReminder{ID: r.ID, Text: r.Text, DueAt: int64(r.DueAt), Status: r.Status, Repeat: r.Repeat})
			}
			return out
		},
		T:     i18n.T,
		Ports: a.ports,
		OpenChat: func() {
			if a.sh != nil {
				a.sh.Show(shell.Chat)
			}
		},
		Providers:    kbProviders(a.aiGateway),
		Credentials:  kbCredentials(a.aiGateway),
		ChatProvider: kbChatProvider(a.desktopSvc),
		MemoryFacade:   aiMemory(&a.aiFacade),
		Confirm:        knowledgehandlers.ConfirmAdapter{B: a.desktopSvc.Broker},
		DeferBotsStart: true,
	})
	closeContextMcp := wireContextMcp(a.userData, a.desktopSvc, a.b8.Mem, a.b8.KB, a.bundle.Conversations.Assets(), a.bundle.Studio)
	a.addCleanup("context-mcp", closeContextMcp)
	// 内存 ProviderStore + ProviderService（providers.* 契约过程 + providers.changed）
	providerBox := security.NewSecretBox("providers")
	// GatewayStore：userData/gateway/store.json（格式 / 迁移 / 归档见 gwstore）
	a.gatewaySvc = gwstore.NewServiceForUserData(a.userData, gwstore.NewCipher(providerBox), nil)
	a.gatewaySvc.Store.SetPresetDeps(gwstore.FindPresetDeps())
	// 开发版用系统分配的端口，避免占用正式版网关（默认 18721）。
	var gatewayPort *int
	if hostports.Development {
		port := 0
		gatewayPort = &port
	}
	a.gatewaySvc.AttachRuntime(gwstore.RuntimeDeps{
		Root: filepath.Join(a.userData, "gateway"), Port: gatewayPort, Lazy: true, Env: processEnv(),
		RouteListening: func() bool { return false },
		Broadcast:      func(ev string, p any) { a.router.Emit(ev, p) },
		EnvProviders:   func() []gwstore.EnvProvider { return shellhandlers.GatewayEnvProviders(processEnv()) },
		OnUsage:        qualityOnUsage,
		// longContextPrice = usage.longContextPrice（UsageService 晚绑定）
		LongContextPrice: usageLongContextPrice,
		TodayRequests:    usageTodayGatewayRequests,
		// 请求正文追踪目录：跟随诊断日志开关（GatewayRequestLog 晚绑定；没接上时不追踪）
		TraceDir: func() string {
			if l := gatewayRequestsRef.Load(); l != nil {
				return l.TraceDir()
			}
			return ""
		},
	})
	// UsageService（构造 + start；网关 init 后 autoSync）
	a.addCleanup("usage", wireUsage(a.router, a.userData, a.desktopSvc, a.gatewaySvc))
	// 2.0.4 密钥迁移屏障。窗口先出（page-loaded mascot），再迁密钥（唯一一次钥匙串授权框），
	// 之后才 gateway Init（含 EnsurePrivacyKey）+ Start；读密钥的契约过程先等它。被拒 = secretsFailed，当空。
	secretGate := migrate.StartSecrets(a.userData, security.NewSecretBox("migrate"), security.NewElectronSafeStorage(),
		firstWindowShown(), 10*time.Second, func(r migrate.Result) {
			if err := a.gatewaySvc.InitAfterMigration(r.SecretsMigrated > 0 || len(r.SecretsFailed) > 0); err != nil {
				log.Printf("[gateway] store init failed: %v", err)
			}
			if a.b8.Ext != nil && a.b8.Ext.Plugins() != nil {
				if a.b8.Ext.Plugins().MigrateLegacyProviders(a.gatewaySvc.Store.View().Providers()) && a.providerSvc != nil {
					a.providerSvc.NotifyChanged()
				}
			}
			a.gatewaySvc.Start()
			hostports.Stage("secrets-ready")
			a.secretsReady.Store(true)
			a.maybeWakeTasks()
		})
	a.router.GateBefore(secretGatedPrefixes, secretGate.Wait)
	a.addCleanup("gateway", a.gatewaySvc.Dispose)
	providerSvc, llmRegistry := shellhandlers.NewProviderRuntimeWithReason(providerBox, processEnv(), nomiUsageRecorder(), func(role string) (*aiproviders.GatewayResolution, string) {
		r, reason := a.gatewaySvc.NomiRouteWithReason(role)
		if r == nil {
			return nil, reason
		}
		return &aiproviders.GatewayResolution{BaseURL: r.BaseURL, Token: r.Token, Model: r.Model, Protocol: r.Protocol,
			Receiver: tools.ToolCallProvider{ID: r.ReceiverID, BaseURL: r.ReceiverBaseURL}, Client: r.Client}, ""
	}, func(opts *aisdk.Options) {
		opts.ResolveAttachment = func(ctx context.Context, conversation, id string) (string, []byte, error) {
			mime, b, err := a.bundle.Conversations.Assets().ResolveImage(ctx, conversation, id)
			// 历史会话里的引用可能根本找不到原件（加附件索引之前不记图片 / 文件）：
			// 这种只降级掉那一张，别让它把整轮请求变成 attachment_not_found。
			if errors.Is(err, convassets.ErrNotFound) {
				return "", nil, aisdk.ErrAttachmentMissing
			}
			return mime, b, err
		}
		opts.ImageCapability = func(model string) *bool {
			if meta := a.gatewaySvc.ModelMetaOf(model, nil); meta != nil {
				return meta.Vision
			}
			return gwstore.ResolveModelMeta(nil, model, nil, nil).Vision
		}
		opts.BeforeToolCall = func(ctx context.Context, name, input string) error {
			_, err := hooks.FireBefore(ctx, a.bundle.Hooks, "tool:beforeCall", map[string]string{
				"tool":  name,
				"input": input,
			})
			return err
		}
		opts.AfterToolCall = func(ctx context.Context, name, input, output string, err error) {
			payload := map[string]string{"tool": name, "input": input, "output": output}
			if err != nil {
				payload["error"] = err.Error()
			} else {
				payload["ok"] = "1"
			}
			_ = hooks.Fire(ctx, a.bundle.Hooks, "tool:afterCall", payload)
		}
	})
	a.providerSvc = providerSvc
	if a.b8.Ext != nil && a.b8.Ext.Plugins() != nil {
		a.b8.Ext.Plugins().SetOnChange(func() {
			if a.providerSvc != nil {
				a.providerSvc.NotifyChanged()
			}
			if a.gatewaySvc != nil {
				a.gatewaySvc.Refresh()
			}
			a.router.Emit("ext.changed", nil)
		})
	}
	if providerBox == nil {
		log.Printf("[ai-runtime] warn: 系统安全存储（safeStorage）不可用：provider token 仅做编码保存，未加密。面板中会提示用户。")
	} else {
		go func(box security.SecretBox) {
			if !box.CanEncrypt() {
				log.Printf("[ai-runtime] warn: 系统安全存储（safeStorage）不可用：provider token 仅做编码保存，未加密。面板中会提示用户。")
			}
		}(providerBox)
	}
	shellhandlers.InstallProviders(a.router, a.providerSvc)
	// ToolRegistry + MCP 桥（AiSdkMcpPlugin / McpBridgePlugin）+ 扩展的 ext.attach
	a.toolRegistry = tools.NewInMemory()
	// 画像落 userData/ai-chat/memory/user_profile.json；引导期 export() 同 createAiSdkBooter。
	nowMs := func() float64 { return float64(time.Now().UnixMilli()) }
	userProfile := aifacade.NewProfileStore(aifacade.ProfilePath(a.userData), nowMs)
	userProfile.Export()
	// 非 MCP 的 ig 工具：builtin → preference → companion → kb → mem → delegate → ext；
	// MCP 工具在异步 connect 后才注册，排在这些之后
	// Nomi 生图（对话的 image_generate 与素材库的「重新生成」共用一套依赖）
	imgDeps := imageToolDeps(a.gatewaySvc, filepath.Join(a.userData, "chat", "images"), a.chatAssetsLib)
	imgDeps.ReadConversationImage = func(ctx context.Context, conversation, ref string) (string, media.Ref, error) {
		mime, b, err := a.bundle.Conversations.Assets().ResolveImage(ctx, conversation, ref)
		if err != nil {
			return "", media.Ref{}, err
		}
		return ref, media.Ref{Mime: mime, B64: base64.StdEncoding.EncodeToString(b)}, nil
	}
	imgDeps.BeforePublish = func(file string, m igtools.GeneratedMeta) error {
		if m.ConversationID == "" {
			return nil
		}
		_, _, err := a.bundle.Conversations.Assets().ResolveReference(m.ConversationID, "chat-asset://images/"+file)
		return err
	}
	computerGW = a.gatewaySvc
	a.chatAssetsLib.SetGenerate(func(req chatassets.GenerateReq) (string, error) {
		r, err := imgDeps.GenerateAsset(context.Background(), igtools.GenerateReq{Prompt: req.Prompt, Aspect: req.Aspect,
			ModelRef: req.ModelRef, EditFrom: req.EditFrom, References: req.References})
		return r.File, err
	})
	wireAskUser(a.router)
	registerIgTools(a.toolRegistry, userProfile, &a.aiFacade, a.b8.KB, a.b8.Mem, a.b8.Ext, a.desktopSvc,
		imgDeps, a.b8.Tasks, a.b8.Conns, a.bundle.Conversations.Assets(), a.userData)
	for _, def := range markExternalReads(a.bundle.Conversations.Assets().Definitions(attachmentToolOptions(a.userData, a.desktopSvc)), a.desktopSvc.Broker.MarkRead) {
		a.toolRegistry.Register(def)
	}
	if a.bundle != nil && a.bundle.Studio != nil {
		for _, def := range studio.ToolDefinitions(a.bundle.Studio) {
			a.toolRegistry.Register(def)
		}
	}
	mcpLog := mcpLogger{}
	mcpSvc := mcpbridge.New(mcpbridge.Options{
		GetRegistry: func() tools.Registry { return a.toolRegistry },
		Logger:      mcpLog,
		GuardTool:   mcpbridge.GuardFromExt(a.b8.Ext),
	})
	mcpbridge.Apply(mcpSvc, mcpbridge.PluginConfig{
		Servers:     mcpbridge.ServersFromEnv(os.LookupEnv),
		AutoConnect: mcpbridge.AutoConnectFromEnv(os.LookupEnv),
	}, mcpLog)
	a.addCleanup("mcp", mcpSvc.Dispose)
	a.b8.Ext.Attach(func() extensions.McpRuntime { return mcpbridge.ExtRuntime{S: mcpSvc} }, mcpbridge.ExtRegistry{R: a.toolRegistry})
	if a.bundle != nil {
		if a.bundle.Plugins != nil {
			a.bundle.Plugins.SetLogger(func(msg string, kv ...any) {
				if a.rootLog != nil {
					a.rootLog.Warn(msg, kv...)
				}
			})
			a.addCleanup("plugins", a.bundle.Plugins.Dispose)
		}
		if a.bundle.Hooks != nil {
			a.addCleanup("hooks", a.bundle.Hooks.Close)
		}
	}
	a.wirePluginContributionConsumers()
	// ChatFacade + AiContractRouter 的 ai.chat.*
	chatFacade := facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return airouter.Routed{R: llmRegistry} },
		Tools: func() tools.Registry { return a.toolRegistry },
		Emit:  airouter.PublishAssistantMessage(a.router.Emit),
		BeforeLLMRequest: func(ctx context.Context, o *facade.ChatStreamOptions) error {
			payload := map[string]string{}
			if o != nil {
				if o.Provider != nil {
					payload["provider"] = *o.Provider
				}
				if o.Model != nil {
					payload["model"] = *o.Model
				}
				if o.ReqID != nil {
					payload["reqId"] = *o.ReqID
				}
			}
			_, err := hooks.FireBefore(ctx, a.bundle.Hooks, "llm:beforeRequest", payload)
			return err
		},
		AfterLLMResponse: func(ctx context.Context, o *facade.ChatStreamOptions, err error) {
			payload := map[string]string{}
			if o != nil {
				if o.Provider != nil {
					payload["provider"] = *o.Provider
				}
				if o.Model != nil {
					payload["model"] = *o.Model
				}
				if o.ReqID != nil {
					payload["reqId"] = *o.ReqID
				}
			}
			if err != nil {
				payload["error"] = err.Error()
			} else {
				payload["ok"] = "1"
			}
			_ = hooks.Fire(ctx, a.bundle.Hooks, "llm:afterResponse", payload)
		},
	})
	a.chatFacadeRef.Store(chatFacade)
	a.wireBotRunners(chatFacade, mcpSvc)
	// desktop.attachRuntime（工具结果接收者 / 摘要补全）+ prepareChat（会话工作区 + 外发检查）
	a.desktopSvc.AttachRuntime(shellhandlers.DesktopRuntimeHooks(a.providerSvc, llmRegistry, a.gatewaySvc,
		func(ctx context.Context, role string, msgs []blm.ChatMessage) (string, error) {
			resp, err := chatFacade.SendMessage(ctx, &facade.ChatStreamOptions{Role: &role, Messages: msgs, Signal: ctx.Done()})
			if err != nil {
				return "", err
			}
			return resp.Content, nil
		}))
	a.chatHandlers = airouter.New(airouter.Options{ActiveImages: a.bundle.Conversations.ActiveImages, IsManaged: a.bundle.Conversations.IsManaged, Chat: chatFacade, Logger: deps.StdLogger{Prefix: "[ai-runtime]"},
		SkillsContext:          a.b8.Ext.SkillsContext,
		ProjectForConversation: func(id string) string { return mainchathost.ConversationProjectID(a.bundle.Conversations, id) },
		BeforeTurnCapture:      captureConvCheckpoint,
		ManagedConfig: func(id string) airouter.ManagedAPIConfig {
			cfg := a.bundle.ConversationRuntime.ConfigFor(id, "api")
			effort, longModel, longOn, longTokens := mainchathost.ConversationNomiOverridesWithWindow(a.bundle.Conversations, id)
			eff := cfg.Effort
			if eff == "" {
				eff = effort
			}
			var lc *bool
			var ct *float64
			if longModel != "" && (longOn != nil || longTokens != nil) && a.gatewaySvc != nil {
				if cur := a.gatewaySvc.NomiContext("chat"); cur != nil {
					if pubModel, _ := cur.Get("model").(string); pubModel == longModel {
						lc = longOn
						ct = longTokens
					}
				}
			}
			if cfg.ContextLimit != nil && *cfg.ContextLimit > 0 {
				ct = cfg.ContextLimit
			}
			return airouter.ManagedAPIConfig{Model: cfg.Model, PermissionMode: cfg.PermissionMode, Effort: eff, LongContext: lc, ContextTokens: ct}
		},
		PrepareChat: func(options map[string]any, method string, signal <-chan struct{}) error {
			// 侧边聊天：只用 Nomi 的模型与只读工具、不挂会话（internal/core/sidechat）
			side := sidechat.Apply(options)
			// 上下文预算：按路由到的模型的窗口算（gwstore nomicontext），不再用固定的 8K
			if a.gatewaySvc != nil {
				gwstore.ApplyNomiContextWithTokens(options, method, a.gatewaySvc.NomiContextWithTokens)
			}
			prep := a.desktopSvc.ChatPrep()
			// 用户对话（带工具的一轮）：追加「现在做还是派出去」的判断规则（docs/features/scheduling-calendar.md）
			prep.AfterWorkspace = func(options map[string]any, method string) error {
				// 只在对话说到要派出去的事时带（和派出去的工具同一个门槛，见 igtools.DispatchRelevant）
				// 带过一次就一直带（tools.Sticky）：系统提示不变，前缀缓存不断
				conv := ""
				if extra, ok := options["extra"].(map[string]any); ok {
					conv, _ = extra["conversationId"].(string)
				}
				if !side && method == "agentStream" && options["role"] == "chat" {
					applySwarmCoordinatorHint(options, conv)
					if a.b8.Tasks != nil && tools.Sticky(conv, "dispatch-hint", igtools.DispatchRelevantFor(options["messages"])) {
						_, err := delegate.ApplyDispatchHint(options)
						return err
					}
				}
				return nil
			}
			return prep.PrepareChat(options, method, signal)
		}})
	a.chatHandlers.Register(a.router)
	a.bundle.ConversationRuntime.Register("api", a.chatHandlers.ManagedAgentTarget)
	a.addCleanup("mainchat", a.bundle.ConversationRuntime.Close)
	computerChats = a.chatHandlers
	shellhandlers.BeforeConversationArchive = func(id string) error {
		meta, ok, err := a.bundle.Conversations.ConversationMeta(id)
		if err != nil {
			return err
		}
		if !ok {
			return convstore.ErrNotFound
		}
		var m struct {
			TabID string `json:"tabId"`
		}
		if err = json.Unmarshal(meta, &m); err != nil {
			return err
		}
		if m.TabID != "" && harnessOrch != nil {
			tabs, _ := harnessOrch.ListTabs().Get("tabs").([]any)
			for _, value := range tabs {
				if tab, ok := value.(*util.Obj); ok && tab.Get("id") == m.TabID {
					if status, _ := tab.Get("status").(string); status == "running" || status == "queued" {
						return errors.New("conversation_busy: stop generation before full export")
					}
				}
			}
			for _, tab := range harnessOrch.TabMessages(m.TabID) {
				if err = a.bundle.Conversations.RecordNativeMessage(m.TabID, []byte(util.Stringify(tab))); err != nil {
					return err
				}
			}
		}
		return nil
	}
	shellhandlers.OnConversationResourcesDeleted = func(id string) error { return a.chatAssetsLib.PruneMissing() }
	shellhandlers.OnConversationDeleted = func(id string) {
		if tabID, err := a.bundle.Conversations.DeletedTab(id); err == nil && tabID != "" {
			if contextMcpSrv != nil {
				contextMcpSrv.Revoke(tabID)
			}
			if harnessOrch != nil {
				tabs, _ := harnessOrch.ListTabs().Get("tabs").([]any)
				for _, v := range tabs {
					if tab, ok := v.(*util.Obj); ok && tab.Get("id") == tabID {
						harnessOrch.CloseTab(tabID)
						break
					}
				}
			}
		}
		if contextMcpSrv != nil {
			contextMcpSrv.Revoke("mainchat:" + id)
		}
		a.chatHandlers.AbortConversation(id)
		if askBroker != nil {
			askBroker.CancelConversation(id)
		}
	}
	a.addCleanup("chat-handlers", a.chatHandlers.Dispose)
	a.addCleanup("ask-broker", func() {
		if askBroker != nil {
			askBroker.CancelAll()
		}
	})
	// AIClient 门面：ai.sessions / tools / memory / asr / tts / avatar（32 个过程）。
	a.aiFacade = aifacade.New(aifacade.Options{Now: nowMs, Tools: a.toolRegistry, Profile: userProfile, Avatar: true,
		AvatarHost: func(cue *util.Obj) { a.router.Emit("avatar.event", cue) }, Emit: a.router.Emit,
		OnMoodChanged: func(name string, weight *float64) {
			payload := map[string]string{"mood": name, "name": name}
			if weight != nil {
				payload["weight"] = strconv.FormatFloat(*weight, 'f', -1, 64)
			}
			_ = hooks.Fire(context.Background(), a.bundle.Hooks, "mascot:moodChanged", payload)
		}})
	a.aiFacade.Register(a.router)
	// 持续任务的 Nomi 无界面执行（docs/features/scheduling-calendar.md）：工具白名单 + 不冒气泡；审批走 broker 的后台模式
	a.b8.Tasks.RegisterExecutor("nomi", tasks.NewNomiExecutor(tasks.NomiDeps{
		AgentStream: func(ctx context.Context, msgs []blm.ChatMessage, toolNames []string, extra map[string]any, emit func(blm.ChatChunk)) error {
			role := "agent-tools"
			if tm, ok := extra["taskModel"].(string); ok {
				if _, valid := sidechat.ModelRef(sidechat.ModelRolePrefix + tm); valid {
					role = sidechat.ModelRolePrefix + tm
				}
			}
			if conv, _ := extra["conversationId"].(string); conv != "" {
				msgs = applySwarmCoordinatorHintToMessages(msgs, conv)
			}
			o := &facade.ChatStreamOptions{Role: &role, Messages: msgs, Signal: ctx.Done(), Tools: toolNames, Quiet: true, Extra: extra}
			// reqId 与 taskModel 不是给工具的上下文：剔除后再往下传
			if id, ok := extra["reqId"].(string); ok && id != "" {
				o.ReqID = &id
			}
			if _, hasReq := extra["reqId"]; hasReq || extra["taskModel"] != nil {
				rest := make(map[string]any, len(extra))
				for k, v := range extra {
					if k != "reqId" && k != "taskModel" {
						rest[k] = v
					}
				}
				o.Extra = rest
			}
			// 上下文预算按路由到的模型的窗口算（同对话的 PrepareChat）：裁历史，也让工具循环按真实用量守护上下文
			if a.gatewaySvc != nil {
				if info := a.gatewaySvc.NomiContext(role); info != nil {
					if b, ok := info.Get("budget").(float64); ok && b > 0 {
						mm := float64(gwstore.NomiMaxMessages)
						o.Context = &facade.ContextBudget{MaxTokens: &b, MaxMessages: &mm}
					}
				}
			}
			return chatFacade.AgentStream(ctx, o, emit)
		},
		SkillsContext: a.b8.Ext.SkillsContext,
		WithBackground: func(ctx context.Context, level int, ask func(tool, summary, detail string) bool, conns []tasks.ConnectionGrant, tainted, trusted bool, external connections.ExternalJournal) context.Context {
			run := &desktop.BackgroundRun{Level: level, Ask: ask, Tainted: tainted, Trusted: trusted, External: external,
				// 授权到跑命令的等级就按风险自动判断（高风险的仍问人），不用用户再逐条批准
				AutoJudge: level >= 3,
				// 前台「全部自动」对后台任务生效（凭据 / 破坏性 / 高风险命令 / 事件触发读过外部内容仍问人）
				AutoAll: func() bool { return a.desktopSvc.Broker.AutoApprove() }}
			for _, g := range conns {
				run.Connections = append(run.Connections, desktop.ConnGrant{ConnectionID: g.ConnectionID, Capabilities: g.Capabilities, Resources: g.Resources})
			}
			return desktop.WithBackground(ctx, run)
		},
		LiveTask: func(id string) *tasks.Task {
			if rec := a.b8.Tasks.Runtime.Get(id); rec != nil {
				t := rec.Task
				return &t
			}
			return nil
		},
		LiveGrant: func(ctx context.Context, live func() (tasks.Grant, bool), trusted bool, extra func([]tasks.ConnectionGrant) []tasks.ConnectionGrant) {
			run := desktop.BackgroundFrom(ctx)
			if run == nil {
				return
			}
			run.Live = func() (desktop.LiveGrant, bool) {
				g, ok := live()
				if !ok {
					return desktop.LiveGrant{}, false
				}
				cs := g.Connections
				if extra != nil {
					cs = extra(cs)
				}
				// 没写 autoJudge 的（旧数据 / 默认授权）按开：L3 及以上按风险自动判断
				out := desktop.LiveGrant{Level: g.Level, Paths: g.Paths, AutoJudge: g.AutoJudge == nil || *g.AutoJudge}
				for _, c := range cs {
					out.Connections = append(out.Connections, desktop.ConnGrant{ConnectionID: c.ConnectionID, Capabilities: c.Capabilities, Resources: c.Resources})
				}
				return out, true
			}
		},
		Ready: func() bool {
			_, _, ok := airouter.Routed{R: llmRegistry}.Resolve("agent-tools")
			return ok
		},
		ReadyFor: func(role string) bool {
			if role == "" {
				role = "agent-tools"
			}
			_, _, ok := airouter.Routed{R: llmRegistry}.Resolve(role)
			return ok
		},
		Route: func() (string, string) {
			pid, model := "", ""
			if p := a.desktopSvc.ProviderFor("agent-tools"); p != nil {
				pid = p.ID
			}
			if _, m, ok := (airouter.Routed{R: llmRegistry}).Resolve("agent-tools"); ok && m != nil {
				model = *m
			}
			return pid, model
		},
		RouteFor: func(role string) (string, string) {
			if role == "" {
				role = "agent-tools"
			}
			pid, model := "", ""
			if p := a.desktopSvc.ProviderFor(desktop.Role(role)); p != nil {
				pid = p.ID
			}
			if _, m, ok := (airouter.Routed{R: llmRegistry}).Resolve(role); ok && m != nil {
				model = *m
			}
			return pid, model
		},
		CostOf: func(model string, in, out int64) (float64, bool) {
			s := usageSvcRef.Load()
			if s == nil {
				return 0, false
			}
			return s.CostOfTokens(model, usage.CostInput{Input: float64(in), Output: float64(out)})
		},
		Trace: func(taskID, attemptID string, line map[string]any) {
			if err := a.b8.Tasks.Store.AppendTrace(taskID, attemptID, line); err != nil {
				log.Printf("[tasks] trace: %v", err)
			}
		},
		EventsFor:       a.b8.Tasks.EventBatch,
		ExternalJournal: a.b8.Tasks.ExternalJournal,
		// 子任务侧栏：插话进正在跑的工具循环；实时事件（正文增量、工具步骤）推给界面
		Steer: chatFacade.Steer,
		Live: func(taskID, attemptID string, ev map[string]any) {
			a.router.Emit("tasks.live", map[string]any{"id": taskID, "attemptId": attemptID, "event": ev})
		},
		// 这次的执行协程退出了：被停下之后迟到的回报到运行时为止（取消 / 停止后不再落盘，#419）
		OnExit: func(taskID string, gen int) { a.b8.Tasks.Runtime.ExecutorExited(taskID, gen) },
		// 派给 Nomi 的执行用对话的工具集
		ToolNames: func() []string {
			defs := a.toolRegistry.List()
			names := make([]string, 0, len(defs))
			for _, d := range defs {
				names = append(names, d.Name)
			}
			return names
		},
	}))
	// 持续任务的 agent 执行（docs/features/scheduling-calendar.md）：后台标签，默认直接在代码目录里改
	// （别的分支做基线时用 worktree，验收时落地）；同一种任务复用会话；审批走任务收件箱
	b8Tasks = a.b8.Tasks
	taskCli := taskCliDeps(a.desktopSvc)
	taskCli.EventsFor = a.b8.Tasks.EventBatch
	a.b8.Tasks.RegisterExecutor("cli", tasks.NewCliExecutor(taskCli))
	// 事件源：web / folder / github / app；agent 的 tab-finished 在 wireHarness 之后接上
	registerTaskSources(a.b8)
	a.b8.ApplyWorktree = taskApplyWorktree(a.desktopSvc)
	a.b8.AbortChatReq = a.chatHandlers.Abort
	// 托管会话（内核单写者）里直接发后台任务 / 进行中转后台：由内核原子取消并写入任务卡记录
	a.b8.ManagedHandoff = shellhandlers.ManagedHandoffRecorder(a.bundle.ConversationRuntime)
	a.b8.ManagedInFlightHandoff = shellhandlers.ManagedInFlightHandoffRecorder(a.bundle.ConversationRuntime)
	a.b8.ResolveWorkspace = func(projectID any) (string, []string) {
		ws := a.desktopSvc.Broker.WorkspaceOf(projectID)
		return ws.Primary, ws.Roots()
	}
	// AI 运行时与门面就绪后再启动（记忆启动时把事实与摘要同步给门面）；
	// handlers 与密钥迁移均就绪前由 SetAdmit 拦住出队，防止恢复出的 running 任务抢跑
	a.b8.Tasks.Runtime.SetAdmit(func(tasks.Task) bool { return a.bootTasksReady() })
	if a.b8.Sched != nil {
		a.b8.Sched.SetHookFire(func(ctx context.Context, event string, payload map[string]string) {
			_ = hooks.Fire(ctx, a.bundle.Hooks, event, payload)
		})
	}
	a.b8.Start()
	a.addCleanup("knowledge-b8", a.b8.Stop)
}

// mcpLogger：mcpbridge.Logger（ConsoleRuntimeLogger 的 [mcp] 前缀）
type mcpLogger struct{}

func (mcpLogger) Info(m string, kv ...any)  { log.Println(append([]any{"[mcp]", m}, kv...)...) }
func (mcpLogger) Warn(m string, kv ...any)  { log.Println(append([]any{"[mcp] WARN", m}, kv...)...) }
func (mcpLogger) Error(m string, kv ...any) { log.Println(append([]any{"[mcp] ERROR", m}, kv...)...) }

// 读 / 写密钥（网关 store、供应商 token、语音 key、AI 聊天）的契约过程：2.0.4 密钥迁移完成前先等
var secretGatedPrefixes = []string{"gateway.", "providers.", "ai.", "voice.", "tts.", "usage.", "harness.", "cli.", "cliAccount.", "delegate.", "local.", "bots.", "blackboards.", "connectors."}

func buildBotAgentBackgroundRun(req bots.AgentRequest) *desktop.BackgroundRun {
	var paths []string
	if strings.TrimSpace(req.Cwd) != "" {
		paths = []string{req.Cwd}
	} else if len(req.AllowedPaths) > 0 {
		paths = slices.Clone(req.AllowedPaths)
	} else {
		paths = []string{}
	}
	pathsCopy := slices.Clone(paths)
	return &desktop.BackgroundRun{
		Level:     2,
		Ask:       func(string, string, string) bool { return false },
		Tainted:   req.Tainted,
		Trusted:   false,
		AutoJudge: false,
		AutoAll:   func() bool { return false },
		Paths:     pathsCopy,
		Live: func() (desktop.LiveGrant, bool) {
			return desktop.LiveGrant{
				Level:     2,
				Paths:     pathsCopy,
				AutoJudge: false,
			}, true
		},
	}
}

func isConnectedMCPTool(mcpSvc *mcpbridge.Service, toolName string) bool {
	if mcpSvc == nil || strings.TrimSpace(toolName) == "" {
		return false
	}
	for _, srv := range mcpSvc.ListServers() {
		if slices.Contains(srv.ToolNames, toolName) {
			return true
		}
	}
	return false
}

func buildBotMCPBackgroundRun(toolName string, req bots.ConnectorRequest) *desktop.BackgroundRun {
	bgRun := &desktop.BackgroundRun{
		Level:     4,
		Ask:       func(string, string, string) bool { return false },
		Tainted:   req.Tainted && !req.HITLApproved,
		Trusted:   false,
		AutoJudge: false,
		AutoAll:   func() bool { return false },
		Paths:     []string{},
	}
	if server, tool, ok := connections.SplitMcpTool(toolName); ok {
		bgRun.Connections = []desktop.ConnGrant{{
			ConnectionID: connections.McpConnectionID(server),
			Capabilities: []string{"mcp.call"},
			Resources:    []string{tool},
		}}
	}
	return bgRun
}

func (a *bootstrapApp) wireBotRunners(chatFacade *facade.Chat, mcpSvc *mcpbridge.Service) {
	if a.b8 == nil || chatFacade == nil {
		return
	}
	extractMCPToolName := func(action string) string {
		act := strings.TrimSpace(action)
		lower := strings.ToLower(act)
		switch {
		case strings.HasPrefix(lower, "mcp."):
			return act[4:]
		case strings.HasPrefix(lower, "mcp:"):
			return act[4:]
		default:
			return act
		}
	}
	isMCPReadOnly := func(action string) bool {
		if a.toolRegistry == nil {
			return false
		}
		def, ok := a.toolRegistry.Get(extractMCPToolName(action))
		return ok && def.ReadOnly
	}
	if a.b8.Bots != nil {
		a.b8.Bots.SetActionHelpers(isMCPReadOnly, nil)
	}
	if a.b8.BotConnectors != nil {
		a.b8.BotConnectors.SetMCPToolReadOnly(isMCPReadOnly)
	}
	if a.b8.Bots == nil {
		return
	}
	usageCost := func(model string, u *blm.ChatUsage) bots.RunUsage {
		if u == nil {
			return bots.RunUsage{}
		}
		inTok := int64(u.PromptTokens)
		outTok := int64(u.CompletionTokens)
		totTok := int64(u.TotalTokens)
		if totTok == 0 {
			totTok = inTok + outTok
		}
		var cost float64
		if s := usageSvcRef.Load(); s != nil && model != "" {
			if c, ok := s.CostOfTokens(model, usage.CostInput{Input: float64(inTok), Output: float64(outTok)}); ok {
				cost = c
			}
		}
		return bots.RunUsage{
			InputTokens:  inTok,
			OutputTokens: outTok,
			TotalTokens:  totTok,
			CostUsd:      cost,
		}
	}
	a.b8.SetBotRunners(
		func(ctx context.Context, req bots.LLMRequest) (bots.LLMResponse, error) {
			var msgs []blm.ChatMessage
			if req.System != "" {
				msgs = append(msgs, blm.ChatMessage{Role: "system", Content: req.System})
			}
			prompt := req.Prompt
			if len(req.Schema) > 0 {
				if sb, err := json.Marshal(req.Schema); err == nil {
					prompt += "\n\nRespond ONLY with valid JSON matching schema:\n" + string(sb)
				}
			}
			msgs = append(msgs, blm.ChatMessage{Role: "user", Content: prompt})
			role := "chat"
			opts := &facade.ChatStreamOptions{
				Role:     &role,
				Messages: msgs,
				Quiet:    true,
				Signal:   ctx.Done(),
			}
			if req.Model != "" {
				m := req.Model
				opts.Model = &m
			}
			resp, err := chatFacade.SendMessage(ctx, opts)
			if err != nil {
				return bots.LLMResponse{}, err
			}
			outVal := any(resp.Content)
			if len(req.Schema) > 0 {
				var parsed any
				if json.Unmarshal([]byte(strings.TrimSpace(resp.Content)), &parsed) == nil {
					outVal = parsed
				}
			}
			return bots.LLMResponse{
				Output: outVal,
				Usage:  usageCost(resp.Model, resp.Usage),
			}, nil
		},
		func(ctx context.Context, req bots.AgentRequest) (bots.AgentResponse, error) {
			role := "agent-tools"
			var msgs []blm.ChatMessage
			var sysParts []string
			if caID := req.AgentID; caID != "" && a.bundle != nil && a.bundle.CustomAgents != nil {
				if ca, ok := a.bundle.CustomAgents.Get(caID); ok && strings.TrimSpace(ca.SystemPrompt) != "" {
					sysParts = append(sysParts, ca.SystemPrompt)
				}
			}
			if len(sysParts) > 0 {
				msgs = append(msgs, blm.ChatMessage{Role: "system", Content: strings.Join(sysParts, "\n\n")})
			}
			prompt := req.Brief
			if req.Cwd != "" {
				prompt = fmt.Sprintf("Working directory: %s\n\n%s", req.Cwd, req.Brief)
			}
			msgs = append(msgs, blm.ChatMessage{Role: "user", Content: prompt})

			bgRun := buildBotAgentBackgroundRun(req)
			bgCtx := desktop.WithBackground(ctx, bgRun)
			resp, err := chatFacade.Agent(bgCtx, &facade.ChatStreamOptions{
				Role:     &role,
				Messages: msgs,
				Tools:    req.Tools,
				Quiet:    true,
				Signal:   bgCtx.Done(),
			})
			if err != nil {
				return bots.AgentResponse{}, err
			}
			return bots.AgentResponse{
				Summary: resp.Content,
				Usage:   usageCost(resp.Model, resp.Usage),
			}, nil
		},
		func(ctx context.Context, hookID string, input any) (any, error) {
			payload := map[string]string{}
			if m, ok := input.(map[string]any); ok {
				for k, v := range m {
					payload[k] = fmt.Sprint(v)
				}
			}
			trace := hooks.Fire(ctx, a.bundle.Hooks, hookID, payload)
			return map[string]any{
				"event":       trace.Event,
				"blocked":     trace.Blocked,
				"blockReason": trace.BlockReason,
				"payload":     trace.Payload,
			}, nil
		},
		func(ctx context.Context, req bots.ConnectorRequest) (bots.ConnectorResponse, error) {
			if a.toolRegistry == nil {
				return bots.ConnectorResponse{}, fmt.Errorf("tool registry unavailable for %q", req.Action)
			}
			if req.Params != nil {
				if rawTool, exists := req.Params["tool"]; exists && strings.TrimSpace(fmt.Sprint(rawTool)) != "" {
					return bots.ConnectorResponse{}, fmt.Errorf("%w: params.tool override is forbidden for MCP actions", bots.ErrActionDenied)
				}
			}
			toolName := extractMCPToolName(req.Action)
			if !isConnectedMCPTool(mcpSvc, toolName) {
				return bots.ConnectorResponse{}, fmt.Errorf("%w: tool %q is not a connected MCP bridge tool", bots.ErrActionDenied, toolName)
			}
			def, ok := a.toolRegistry.Get(toolName)
			if !ok || def.Execute == nil {
				return bots.ConnectorResponse{}, fmt.Errorf("mcp tool %q not found", toolName)
			}
			args := any(req.Params)
			if nested, exists := req.Params["arguments"]; exists {
				args = nested
			}
			bgCtx := desktop.WithBackground(ctx, buildBotMCPBackgroundRun(toolName, req))
			out, err := def.Execute(bgCtx, args, tools.ExecContext{
				ConversationID: "bot:" + req.BotID,
				ReqID:          req.RunID,
			})
			if err != nil {
				return bots.ConnectorResponse{}, err
			}
			return bots.ConnectorResponse{Output: out, Tainted: true}, nil
		},
	)
}

// firstWindowShown：任一窗口页面加载完（桌面角色被设置隐藏时是主窗口）就关闭
func firstWindowShown() <-chan struct{} {
	out := make(chan struct{})
	go func() {
		select {
		case <-hostports.Reached("page-loaded mascot"):
		case <-hostports.Reached("page-loaded chat"):
		case <-hostports.Reached("page-loaded main"):
		}
		close(out)
	}()
	return out
}
