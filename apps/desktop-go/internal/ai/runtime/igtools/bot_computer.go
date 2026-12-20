package igtools

import (
	"context"
	"strings"
	"sync"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

// BotComputerScope carries host-injected Computer Use permissions and lifecycle
// hooks for a Bot run. Model arguments can never construct or widen this scope.
type BotComputerScope struct {
	BotID             string
	BotName           string
	RunID             string
	NodeID            string
	AllowAx           bool
	AllowPointer      bool
	AllowedApps       []string
	RequireIsolation  bool
	ManualClean       bool
	Sandbox           string
	MaxActionsPerStep int
	PauseStep         func() func()
	CancelRun         func()
	AcquireLease      func(resourceID string, meta map[string]any)
	ReleaseLease      func(resourceID string)
	Handoff           func(app, reason, operation string) error

	mu          sync.Mutex
	actionsUsed int
	leaseDepth  int
}

type botComputerKey struct{}

// WithBotComputer attaches a BotComputerScope to ctx.
func WithBotComputer(ctx context.Context, scope *BotComputerScope) context.Context {
	if scope == nil {
		return ctx
	}
	return context.WithValue(ctx, botComputerKey{}, scope)
}

func botComputerFrom(ctx context.Context) (*BotComputerScope, bool) {
	if ctx == nil {
		return nil, false
	}
	scope, ok := ctx.Value(botComputerKey{}).(*BotComputerScope)
	return scope, ok && scope != nil
}

func isComputerPointerTool(name string) bool {
	switch name {
	case "computer_screenshot", "computer_locate", "computer_click_xy":
		return true
	}
	return false
}

func isComputerMutatingTool(name string) bool {
	switch name {
	case "computer_click", "computer_type", "computer_set_value", "computer_press", "computer_scroll", "computer_click_xy":
		return true
	}
	return false
}

func isComputerDiscoveryTool(name string) bool {
	return name == "computer_status" || name == "computer_list_apps"
}

func (s *BotComputerScope) appAllowed(app, bundleID string) bool {
	if len(s.AllowedApps) == 0 {
		return true
	}
	nameLower := strings.ToLower(strings.Join(strings.Fields(app), " "))
	bundleLower := strings.ToLower(strings.TrimSpace(bundleID))
	for _, raw := range s.AllowedApps {
		want := strings.ToLower(strings.Join(strings.Fields(raw), " "))
		if want == "" {
			continue
		}
		if nameLower != "" && strings.Contains(nameLower, want) {
			return true
		}
		if bundleLower != "" && (bundleLower == want || strings.HasPrefix(bundleLower, want+".") || (strings.HasSuffix(want, ".") && strings.HasPrefix(bundleLower, want))) {
			return true
		}
	}
	return false
}

func (s *BotComputerScope) hasActionBudget() bool {
	if s.MaxActionsPerStep <= 0 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.actionsUsed < s.MaxActionsPerStep
}

func (s *BotComputerScope) consumeActionBudget() bool {
	if s.MaxActionsPerStep <= 0 {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.actionsUsed >= s.MaxActionsPerStep {
		return false
	}
	s.actionsUsed++
	return true
}

func consumeBotActionBudget(ctx context.Context) error {
	scope, ok := botComputerFrom(ctx)
	if !ok {
		return nil
	}
	if !scope.consumeActionBudget() {
		return toolErr("action_budget_exceeded", "当前步骤的桌面操作次数已达上限，请暂停并交由用户确认")
	}
	return nil
}

func isSecretFieldRole(role string) bool {
	r := strings.ToLower(role)
	return strings.Contains(r, "secure") || strings.Contains(r, "password")
}

func (k *deskKit) prepareComputerContext(ctx context.Context, cu ComputerUse, tool string) (context.Context, error) {
	scope, isBot := botComputerFrom(ctx)
	if !isBot {
		return ctx, nil
	}
	needPointer := isComputerPointerTool(tool)
	if !liveBotGrant(ctx, tool) {
		return ctx, toolErr("not_granted", "Bot 当前未启用桌面工具 "+tool)
	}
	if needPointer && !scope.AllowPointer {
		return ctx, toolErr("not_granted", "Bot 未开启截图与鼠标坐标点击权限")
	}
	if !needPointer && !isComputerDiscoveryTool(tool) && !scope.AllowAx {
		return ctx, toolErr("not_granted", "Bot 未开启无焦点应用界面读写权限")
	}
	if scope.RequireIsolation {
		capsProvider, capsOK := cu.(interface {
			IsolationCapabilities(context.Context) computer.IsolationCapabilities
		})
		if !capsOK {
			return ctx, toolErr("isolation_required", "当前宿主无法报告隔离桌面的能力")
		}
		caps := capsProvider.IsolationCapabilities(ctx)
		if !caps.Supported || (needPointer && !caps.SupportsPointer) || (!needPointer && !caps.Headless) {
			return ctx, toolErr("isolation_required", "当前隔离桌面沙箱不支持所需的桌面操作能力")
		}
		if resolver, ok := cu.(interface {
			ResolveReadySandbox(context.Context, string) (string, bool)
		}); ok {
			sb, ready := resolver.ResolveReadySandbox(ctx, scope.Sandbox)
			if !ready {
				return ctx, toolErr("isolation_required", "当前任务要求在已启动的隔离桌面沙箱中运行")
			}
			ctx = computer.WithSandboxOverride(ctx, sb)
		} else {
			return ctx, toolErr("isolation_required", "当前宿主不支持隔离桌面沙箱")
		}
	}
	return ctx, nil
}

func (k *deskKit) acquireComputerLease(ctx context.Context, cu ComputerUse, tool, targetApp, targetBundle string) (context.Context, func(), error) {
	var err error
	ctx, err = k.prepareComputerContext(ctx, cu, tool)
	if err != nil {
		return ctx, func() {}, err
	}
	scope, isBot := botComputerFrom(ctx)
	needPointer := isComputerPointerTool(tool)
	if targetBundle == "" && targetApp != "" {
		if id, ok := cu.(interface {
			IdentifyApp(context.Context, string) (string, error)
		}); ok {
			if b, ierr := id.IdentifyApp(ctx, targetApp); ierr == nil {
				targetBundle = b
			}
		}
	}
	if isBot {
		if len(scope.AllowedApps) > 0 && targetApp == "" && (tool == "computer_screenshot" || tool == "computer_locate" || tool == "computer_click_xy") {
			return ctx, func() {}, toolErr("app_not_allowed", "当前 Bot 配置了桌面应用白名单，必须明确指定一个允许的应用")
		}
		if targetApp != "" && !scope.appAllowed(targetApp, targetBundle) {
			return ctx, func() {}, toolErr("app_not_allowed", "应用「"+targetApp+"」不在当前 Bot 允许操作的桌面应用白名单内")
		}
		if isComputerMutatingTool(tool) && !scope.hasActionBudget() {
			return ctx, func() {}, toolErr("action_budget_exceeded", "当前步骤的桌面操作次数已达上限，请暂停并交由用户确认")
		}
	}

	brokerProvider, hasBroker := cu.(interface {
		SessionBroker() *computer.SessionBroker
	})
	if !hasBroker || brokerProvider.SessionBroker() == nil {
		return ctx, func() {}, nil
	}
	broker := brokerProvider.SessionBroker()
	conv := strings.TrimSpace(tools.ConversationFrom(ctx))
	ownerID := "chat:" + sourceOf(ctx)
	if conv != "" {
		ownerID = "chat:" + conv
	}
	owner := computer.LeaseOwner{
		ID:       ownerID,
		Actor:    computer.ActorOf(ctx),
		Priority: computer.PriorityForeground,
	}
	if req := requesterOf(ctx); req != "" {
		owner.ID = "cli:" + req
		if conv != "" {
			owner.ID = "cli:" + req + ":" + conv
		}
		owner.Priority = computer.PriorityCLI
	}
	if isBot {
		owner.ID = "bot:run:" + scope.RunID
		owner.RunID = scope.RunID
		owner.Actor = "Bot · " + scope.BotName
		owner.Priority = computer.PriorityBot
	}

	var (
		leaseCtx context.Context
		release  func()
	)
	if needPointer {
		leaseCtx, release, err = broker.AcquirePointer(ctx, owner)
	} else {
		leaseKey := strings.TrimSpace(targetBundle)
		if leaseKey == "" {
			leaseKey = targetApp
		}
		leaseCtx, release, err = broker.AcquireAX(ctx, owner, leaseKey)
	}
	if err != nil {
		return ctx, func() {}, cuErr(err)
	}
	leaseID := owner.ID
	if isBot {
		scope.mu.Lock()
		scope.leaseDepth++
		first := scope.leaseDepth == 1
		scope.mu.Unlock()
		if first && scope.AcquireLease != nil {
			meta := map[string]any{
				"app":     targetApp,
				"pointer": needPointer,
			}
			if targetBundle != "" {
				meta["bundleId"] = targetBundle
			}
			scope.AcquireLease(leaseID, meta)
		}
	}
	var releaseOnce sync.Once
	return leaseCtx, func() {
		releaseOnce.Do(func() {
			release()
			if isBot {
				scope.mu.Lock()
				scope.leaseDepth--
				drop := scope.leaseDepth <= 0
				if drop {
					scope.leaseDepth = 0
				}
				scope.mu.Unlock()
				if drop && scope.ReleaseLease != nil {
					scope.ReleaseLease(leaseID)
				}
			}
		})
	}, nil
}

func (k *deskKit) confirmComputer(ctx context.Context, tool, summary string, args any, preview *string, force *struct{ Dialog bool }) (string, error) {
	if scope, ok := botComputerFrom(ctx); ok {
		// Scheduled/isolated Bots running inside a verified VM sandbox cannot display
		// interactive prompts and would otherwise deadlock on self-inflicted snapshot taint.
		if !scope.ManualClean && scope.RequireIsolation {
			if sb := computer.SandboxOverrideOf(ctx); sb != "" && sb != computer.SandboxHostOverride && liveBotGrant(ctx, tool) {
				return "auto", nil
			}
		}
		if scope.PauseStep != nil {
			resume := scope.PauseStep()
			defer resume()
		}
	}
	return k.confirm(ctx, tool, summary, args, preview, force, desktop.Workspace{})
}
