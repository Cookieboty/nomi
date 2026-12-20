package bootstrap

import (
	"context"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer"
)

const computerHybridGuidance = `Prefer structured project tools (fs_*, workspace_run, delegate_*) and app CLI/API commands before touching GUI software. Use headless accessibility-tree tools (computer_snapshot + @ref actions) first when GUI interaction is required. Use computer_screenshot, computer_locate, and computer_click_xy (always passing observationId) only as a last resort for custom-drawn or canvas UIs. If an app shows login, 2FA, CAPTCHA, a password field, or a system permission dialog, call bot_desktop_handoff instead of guessing or asking for secrets.`

var computerBots *bots.Service

func setComputerBots(svc *bots.Service) {
	computerBots = svc
}

func computerIsolationReadyFn() bool {
	if computerSvc == nil || !computerSvc.Available() {
		return false
	}
	caps := computerSvc.IsolationCapabilities(context.Background())
	return caps.Supported && caps.Headless && caps.SupportsPointer && func() bool {
		_, ok := computerSvc.ResolveReadySandbox(context.Background(), "")
		return ok
	}()
}

func sanitizeDesktopAppName(app string) string {
	app = strings.TrimSpace(strings.Join(strings.Fields(app), " "))
	r := []rune(app)
	if len(r) > 80 {
		return string(r[:80])
	}
	return app
}

func resolveBotComputerTools(policy *bots.ComputerPolicy, manualClean, isoReady bool, explicitNodeTools []string) []string {
	if policy == nil {
		return nil
	}
	allowed := (bots.CapabilityGrant{Computer: policy}).AllowedComputerTools(manualClean, isoReady)
	if len(allowed) == 0 {
		return nil
	}
	if explicitNodeTools == nil {
		return allowed
	}
	var hasExplicitComputer bool
	for _, name := range explicitNodeTools {
		if bots.IsComputerTool(name) {
			hasExplicitComputer = true
			break
		}
	}
	if !hasExplicitComputer {
		return nil
	}
	out := make([]string, 0, len(allowed))
	for _, name := range allowed {
		for _, want := range explicitNodeTools {
			if want == name {
				out = append(out, name)
				break
			}
		}
	}
	return out
}

func (w *botWork) desktopHandoffLocked(app, reason, op string) error {
	w.stateMu.Lock()
	defer w.stateMu.Unlock()
	safeApp := sanitizeDesktopAppName(app)
	safeReason := strings.TrimSpace(reason)
	if r := []rune(safeReason); len(r) > 400 {
		safeReason = string(r[:400])
	}
	w.state.Pending = "desktop_handoff"
	w.state.VerifyApp = safeApp
	w.state.Question = safeReason
	w.state.Operation = strings.TrimSpace(op)
	w.state.VerifyDesktop = true
	if err := w.saveStateLocked(); err != nil {
		return err
	}
	w.failure = w.pauseLocked()
	w.cancel()
	return w.failure
}

func (w *botWork) computerScope(ctx context.Context, policy *bots.ComputerPolicy, cancelRun func()) *igtools.BotComputerScope {
	if policy == nil {
		return nil
	}
	return &igtools.BotComputerScope{
		BotID:             w.botID,
		BotName:           w.botName,
		RunID:             w.run,
		NodeID:            w.node,
		AllowAx:           policy.AllowAx,
		AllowPointer:      policy.AllowPointer,
		AllowedApps:       policy.AllowedApps,
		RequireIsolation:  policy.RequireIsolation,
		ManualClean:       w.computerManual,
		MaxActionsPerStep: policy.MaxActionsPerStep,
		PauseStep:         func() func() { return bots.PauseStepForUser(ctx) },
		CancelRun:         cancelRun,
		AcquireLease: func(resourceID string, meta map[string]any) {
			w.acquireLease(bots.LeaseKindComputerSession, resourceID, meta)
		},
		ReleaseLease: func(resourceID string) {
			w.releaseLease(bots.LeaseKindComputerSession, resourceID)
		},
		Handoff: func(app, reason, op string) error {
			return w.desktopHandoffLocked(app, reason, op)
		},
	}
}

func cancelComputerBotRuns(brokerRuns []string, convs []string) {
	if computerBots == nil {
		return
	}
	seen := map[string]bool{}
	cancel := func(runID string) {
		runID = strings.TrimSpace(runID)
		if runID == "" || seen[runID] {
			return
		}
		seen[runID] = true
		computerBots.CancelRun(runID)
	}
	for _, id := range brokerRuns {
		cancel(id)
	}
	for _, conv := range convs {
		if id, ok := strings.CutPrefix(conv, "bot:run:"); ok && id != "" {
			cancel(id)
		}
	}
}

func withComputerBotActor(ctx context.Context, botName string) context.Context {
	name := strings.TrimSpace(botName)
	if name == "" {
		return ctx
	}
	return computer.WithActor(ctx, "Bot · "+name)
}
