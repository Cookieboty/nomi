package botrt

import (
	"context"
	"io"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	aiproviders "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/providers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/aisdk/mcpbridge"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/accounts"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots/connectors"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/customagents"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/hooks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/gwstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/provider/usage"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer/mcpserve"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

// BrowserRunCloser closes browser windows owned by a bot run without importing app/browserwindow.
type BrowserRunCloser interface {
	CloseRun(runID string)
}

// Options configures a Bot runtime instance without relying on package globals.
type Options struct {
	UserData        string
	ConvStore       *convstore.Store
	Router          *contract.Router
	ToolRegistry    *tools.InMemory
	GatewaySvc      *gwstore.Service
	ProviderSvc     *aiproviders.Service
	DesktopSvc      *desktop.Service
	Bots            *bots.Service
	BotConnectors   *connectors.Manager
	Tasks           *tasks.Service
	Complete        deps.CompleteFunc
	SetBotRunners   func(bots.LLMRunner, bots.AgentRunner, bots.HookRunner, func(context.Context, bots.ConnectorRequest) (bots.ConnectorResponse, error))
	CustomAgents    *customagents.Service
	Hooks           *hooks.Service
	Browsers        BrowserRunCloser
	HeadlessCLI     HeadlessCLIFn
	DelegateSvc     func() *delegate.Service
	HarnessOrch     func() *harness.Orchestrator
	HarnessAccounts func() *accounts.AccountService
	ComputerSvc         func() *computer.Service
	UsageSvc            func() *usage.UsageService
	ExternalGitRepoBusy func(gitRoot, callerConvID, callerTabID, parentTaskID string) bool
	AppendContext       func([]tools.Definition)
}

// Runtime encapsulates Bot runner wiring, CLI/MCP hosting, and computer-use coordination.
type Runtime struct {
	userData       string
	convStore      *convstore.Store
	router         *contract.Router
	toolRegistry   *tools.InMemory
	gatewaySvc     *gwstore.Service
	providerSvc    *aiproviders.Service
	desktopSvc     *desktop.Service
	botsSvc        *bots.Service
	botConnectors  *connectors.Manager
	tasksSvc       *tasks.Service
	completeFn     deps.CompleteFunc
	setBotRunners  func(bots.LLMRunner, bots.AgentRunner, bots.HookRunner, func(context.Context, bots.ConnectorRequest) (bots.ConnectorResponse, error))
	customAgents   *customagents.Service
	hooksSvc       *hooks.Service
	browsers       BrowserRunCloser
	botHeadlessCLI HeadlessCLIFn

	delegateSvcFn     func() *delegate.Service
	harnessOrchFn     func() *harness.Orchestrator
	harnessAccountsFn func() *accounts.AccountService
	computerSvcFn       func() *computer.Service
	usageSvcFn          func() *usage.UsageService
	externalGitRepoBusy func(gitRoot, callerConvID, callerTabID, parentTaskID string) bool
	appendContextFn     func([]tools.Definition)

	computerBots   *bots.Service
	mcpSrv         *mcpserve.Server
	steerMu        sync.Mutex
	steerSeq       int64
	activeSteerers map[string]*botSteerEntry
}

// New constructs a Runtime with explicit dependencies.
func New(o Options) *Runtime {
	return &Runtime{
		userData:          o.UserData,
		convStore:         o.ConvStore,
		router:            o.Router,
		toolRegistry:      o.ToolRegistry,
		gatewaySvc:        o.GatewaySvc,
		providerSvc:       o.ProviderSvc,
		desktopSvc:        o.DesktopSvc,
		botsSvc:             o.Bots,
		botConnectors:       o.BotConnectors,
		tasksSvc:            o.Tasks,
		completeFn:          o.Complete,
		setBotRunners:       o.SetBotRunners,
		customAgents:        o.CustomAgents,
		hooksSvc:            o.Hooks,
		browsers:          o.Browsers,
		botHeadlessCLI:    o.HeadlessCLI,
		delegateSvcFn:     o.DelegateSvc,
		harnessOrchFn:     o.HarnessOrch,
		harnessAccountsFn: o.HarnessAccounts,
		computerSvcFn:       o.ComputerSvc,
		usageSvcFn:          o.UsageSvc,
		externalGitRepoBusy: o.ExternalGitRepoBusy,
		appendContextFn:     o.AppendContext,
	}
}

// UpdateDeps refreshes late-bound references after domains and handlers are initialized.
func (a *Runtime) UpdateDeps(o Options) {
	if o.ConvStore != nil {
		a.convStore = o.ConvStore
	}
	if o.Router != nil {
		a.router = o.Router
	}
	if o.ToolRegistry != nil {
		a.toolRegistry = o.ToolRegistry
	}
	if o.GatewaySvc != nil {
		a.gatewaySvc = o.GatewaySvc
	}
	if o.ProviderSvc != nil {
		a.providerSvc = o.ProviderSvc
	}
	if o.DesktopSvc != nil {
		a.desktopSvc = o.DesktopSvc
	}
	if o.Bots != nil {
		a.botsSvc = o.Bots
	}
	if o.BotConnectors != nil {
		a.botConnectors = o.BotConnectors
	}
	if o.Tasks != nil {
		a.tasksSvc = o.Tasks
	}
	if o.Complete != nil {
		a.completeFn = o.Complete
	}
	if o.SetBotRunners != nil {
		a.setBotRunners = o.SetBotRunners
	}
	if o.CustomAgents != nil {
		a.customAgents = o.CustomAgents
	}
	if o.Hooks != nil {
		a.hooksSvc = o.Hooks
	}
	if o.Browsers != nil {
		a.browsers = o.Browsers
	}
	if o.HeadlessCLI != nil {
		a.botHeadlessCLI = o.HeadlessCLI
	}
	if o.DelegateSvc != nil {
		a.delegateSvcFn = o.DelegateSvc
	}
	if o.HarnessOrch != nil {
		a.harnessOrchFn = o.HarnessOrch
	}
	if o.HarnessAccounts != nil {
		a.harnessAccountsFn = o.HarnessAccounts
	}
	if o.ComputerSvc != nil {
		a.computerSvcFn = o.ComputerSvc
	}
	if o.UsageSvc != nil {
		a.usageSvcFn = o.UsageSvc
	}
	if o.ExternalGitRepoBusy != nil {
		a.externalGitRepoBusy = o.ExternalGitRepoBusy
	}
	if o.AppendContext != nil {
		a.appendContextFn = o.AppendContext
	}
}

func (a *Runtime) getDelegateSvc() *delegate.Service {
	if a != nil && a.delegateSvcFn != nil {
		return a.delegateSvcFn()
	}
	return nil
}

func (a *Runtime) getHarnessOrch() *harness.Orchestrator {
	if a != nil && a.harnessOrchFn != nil {
		return a.harnessOrchFn()
	}
	return nil
}

func (a *Runtime) getHarnessAccounts() *accounts.AccountService {
	if a != nil && a.harnessAccountsFn != nil {
		return a.harnessAccountsFn()
	}
	return nil
}

func (a *Runtime) getComputerSvc() *computer.Service {
	if a != nil && a.computerSvcFn != nil {
		return a.computerSvcFn()
	}
	return nil
}

func (a *Runtime) getUsageSvc() *usage.UsageService {
	if a != nil && a.usageSvcFn != nil {
		return a.usageSvcFn()
	}
	return nil
}

// CancelComputerBotRuns cancels active Bot runs associated with stopped computer leases.
func (a *Runtime) CancelComputerBotRuns(brokerRuns, convs []string) {
	a.cancelComputerBotRuns(brokerRuns, convs)
}

// StopComputerBots stops all active Bot computer leases and cancels their runs (tests / emergency stop).
func (a *Runtime) StopComputerBots() {
	if cs := a.getComputerSvc(); cs != nil {
		rep := cs.StopAll()
		var brokerRuns []string
		if broker := cs.SessionBroker(); broker != nil {
			brokerRuns = broker.StopAllBots()
		}
		a.cancelComputerBotRuns(brokerRuns, rep.Conversations)
	}
}

// MaybeRunCLI dispatches `nomi bot ...` headless CLI invocations.
func MaybeRunCLI(args []string, in io.Reader, out, errOut io.Writer) (bool, int) {
	return maybeRunBotCLI(args, in, out, errOut)
}

// NewConvBridge constructs a delegate.ConvBridge backed by a shared convstore.Store.
func NewConvBridge(userData string, conv *convstore.Store, router *contract.Router, isUserTurnActive ...func(string) bool) delegate.ConvBridge {
	return newBotConvBridge(userData, conv, router, isUserTurnActive...)
}

// WireRunners registers Bot LLM/Agent/Hook runners on the bundle.
func (a *Runtime) WireRunners(chatFacade *facade.Chat, mcpSvc *mcpbridge.Service) {
	if a.botsSvc != nil && a.botsSvc.Engine != nil && a.userData != "" {
		a.botsSvc.Engine.SetWorktreeIsolator(NewWorktreeIsolator(a.userData, a.botsSvc.Store))
	}
	a.wireBotRunners(chatFacade, mcpSvc)
}

// WireCliMcp starts the local loopback MCP server for `nomi bot ...`.
func (a *Runtime) WireCliMcp() func() {
	return a.wireBotCliMcp()
}

// DefaultCLIRunner returns the default CLI runner when no gateway model is configured.
func (a *Runtime) DefaultCLIRunner() *gen.BotsGenerateFromPromptInputRunner {
	return a.defaultBotCLIRunner()
}

// CompleteForSpec returns a completion function respecting a Bot's runtime spec.
func (a *Runtime) CompleteForSpec(bot *bots.BotSpec, fallback deps.CompleteFunc) deps.CompleteFunc {
	return a.completeForBotSpec(bot, fallback)
}
