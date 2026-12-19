package bootstrap

import (
	"context"
	"fmt"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func (a *bootstrapApp) runBotDriverDelegation(ctx context.Context, req bots.AgentRequest, broker *desktop.PermissionBroker) (bots.AgentResponse, error) {
	if a.toolRegistry == nil {
		return bots.AgentResponse{}, fmt.Errorf("tool registry unavailable for driver %q", req.Driver)
	}
	toolName := "delegate_to_cli"
	if req.Driver == "nomi" {
		toolName = "delegate_to_nomi"
	}
	def, ok := a.toolRegistry.Get(toolName)
	if !ok || def.Execute == nil {
		return bots.AgentResponse{}, fmt.Errorf("delegation tool %q not found", toolName)
	}
	allowedIDs := botAllowedProjectIDs(req.ProjectID, req.ProjectBound, req.Projects)
	store := a.b8.Bots.Store
	state, err := store.LoadProgress(req.RunID, req.NodeID)
	if err != nil {
		return bots.AgentResponse{}, err
	}
	call, cancel := context.WithCancel(ctx)
	defer cancel()
	manualClean := req.TriggerKind == "manual" && !req.Tainted
	w := &botWork{
		store:           store,
		run:             req.RunID,
		node:            req.NodeID,
		lease:           bots.StepLease(ctx),
		botID:           req.BotID,
		botName:         req.BotName,
		projectBound:    req.ProjectBound,
		allowedProjects: req.Projects,
		broker:          broker,
		computerEnabled: req.Computer != nil,
		computerManual:  manualClean,
		state:           state,
		cancel:          cancel,
	}
	decision := bots.StepDecision(ctx)
	w.mu.Lock()
	prepErr := w.prepare(decision)
	w.stateMu.Lock()
	aggStatus := w.state.AggregateStatus
	feedback := w.state.Feedback
	w.stateMu.Unlock()
	w.mu.Unlock()
	if prepErr != nil {
		return bots.AgentResponse{}, prepErr
	}
	if decision != nil && decision.Action == bots.HITLActionApprove && aggStatus == "all_applied" {
		summary := feedback
		if summary == "" {
			summary = "Approved isolated changes applied."
		}
		return bots.AgentResponse{Summary: summary}, nil
	}

	computerPolicy := &harness.ComputerMcpPolicy{Enabled: false}
	if req.Computer != nil {
		scope := w.computerScope(call, req.Computer, cancel)
		computerPolicy.Enabled = req.Computer.AllowAx || req.Computer.AllowPointer
		computerPolicy.Wrap = func(mcpCtx context.Context) context.Context {
			// Isolate Bot MCP permissions and emergency-stop routing from the underlying CLI tab.
			mcpCtx = tools.WithConversation(mcpCtx, "bot:run:"+req.RunID)
			mcpCtx = igtools.WithRequester(mcpCtx, "Bot · "+req.BotName)
			mcpCtx = igtools.WithLiveBotGrant(mcpCtx, w.granted)
			mcpCtx = igtools.WithBotComputer(mcpCtx, scope)
			return withComputerBotActor(mcpCtx, req.BotName)
		}
	}
	call = harness.WithComputerMcpPolicy(call, computerPolicy)
	call = desktop.WithRootProvenance(call, desktop.CallProvenance{
		RootKind:          desktop.ProvenanceBotManual,
		BotID:             req.BotID,
		BotName:           req.BotName,
		RunID:             req.RunID,
		NodeID:            req.NodeID,
		Depth:             0,
		Tainted:           req.Tainted,
		AllowedProjectIDs: allowedIDs,
		WorktreeFor:       w.worktreeFor,
		ActiveWorktrees:   w.activeWorktrees,
		EnsureWriteScope:  w.ensureWriteScope,
		PauseParent:       func() func() { return bots.PauseStepForUser(ctx) },
		AcquireLease:      w.acquireLease,
		ReleaseLease:      w.releaseLease,
		RecordDelegation:  w.recordDelegation,
	})
	in := u.NewObj(
		"goal", req.Brief,
		"done_when", "Complete the requested task and report results.",
		"background", false,
	)
	if toolName == "delegate_to_cli" {
		in.Set("cli", req.Driver)
	}
	if req.ProjectID != "" {
		in.Set("projectId", req.ProjectID)
	}
	if req.Cwd != "" {
		in.Set("cwd", req.Cwd)
	}
	if req.Model != "" {
		in.Set("model", req.Model)
	}
	out, err := def.Execute(call, in, tools.ExecContext{
		ConversationID: botConversationID(req.BotID, req.RunID, req.TriggerKind, req.Tainted),
		ProjectID:      req.ProjectID,
		Cwd:            req.Cwd,
		UserText:       req.Brief,
	})
	w.stateMu.Lock()
	failErr := w.failure
	w.stateMu.Unlock()
	if failErr != nil {
		return bots.AgentResponse{}, failErr
	}
	if err != nil {
		return bots.AgentResponse{}, err
	}
	if o, ok := out.(*u.Obj); ok {
		if o.Get("ok") == false {
			errObj, _ := o.Get("error").(*u.Obj)
			msg := u.Str(o.Get("error"))
			if errObj != nil {
				msg = u.Str(errObj.Get("message"))
			}
			return bots.AgentResponse{}, fmt.Errorf("driver %s failed: %s", req.Driver, msg)
		}
		data, _ := o.Get("data").(*u.Obj)
		if data == nil {
			data = o
		}
		summary := u.Str(data.Get("summary"))
		if summary == "" {
			summary = u.Stringify(data)
		}
		var arts []string
		if rawFiles, ok := data.Get("changedFiles").([]any); ok {
			for _, f := range rawFiles {
				if fs := u.Str(f); fs != "" {
					arts = append(arts, fs)
				}
			}
		}
		if ctx.Err() == nil {
			w.mpMu.Lock()
			hasIsolated := w.refreshIsolatedChangesLocked()
			w.mpMu.Unlock()
			if hasIsolated {
				w.stateMu.Lock()
				w.state.Pending = "multi_project_review"
				if w.state.ReviewSummary == "" {
					w.state.ReviewSummary = summary
				}
				saveErr := w.saveStateLocked()
				pauseErr := w.pauseLocked()
				w.stateMu.Unlock()
				if saveErr != nil {
					return bots.AgentResponse{}, saveErr
				}
				return bots.AgentResponse{}, pauseErr
			}
		}
		return bots.AgentResponse{Summary: summary, Artifacts: arts, Data: data}, nil
	}
	return bots.AgentResponse{Summary: fmt.Sprint(out), Data: out}, nil
}
