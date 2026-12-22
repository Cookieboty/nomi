package bots

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

type pausedNodeHITL struct {
	nodeID string
	pause  *PauseForHITL
}

func sortPausedHITLs(nodes []DAGNode, paused []pausedNodeHITL) []pausedNodeHITL {
	order := make(map[string]int, len(nodes))
	for i, n := range nodes {
		order[n.ID] = i
	}
	out := slices.Clone(paused)
	slices.SortStableFunc(out, func(a, b pausedNodeHITL) int {
		return order[a.nodeID] - order[b.nodeID]
	})
	return out
}

func (e *Engine) pauseRunForHITLs(bot BotSpec, run BotRun, paused []pausedNodeHITL) (BotRun, error) {
	if cur, cerr := e.d.Store.GetRun(run.ID); cerr == nil && cur.Status == RunCancelled {
		return cur, context.Canceled
	}
	ordered := sortPausedHITLs(bot.Playbook.Nodes, paused)
	items := make([]HITLInboxItem, 0, len(ordered))
	for _, p := range ordered {
		item := HITLInboxItem{
			ID:           uuid.NewString(),
			BotID:        bot.ID,
			RunID:        run.ID,
			NodeID:       p.nodeID,
			Title:        p.pause.Title,
			TargetAction: p.pause.TargetAction,
			Status:       HITLPending,
			Provenance: HITLProvenance{
				TriggerKind: run.TriggerKind,
				CausationID: run.CausationID,
				Summary:     p.pause.Summary,
				Tainted:     run.TaintedFromExternal,
			},
			ImpactDiff:     p.pause.ImpactDiff,
			AllowedActions: p.pause.AllowedActions,
		}
		if len(item.AllowedActions) == 0 {
			item.AllowedActions = []string{HITLActionApprove, HITLActionEditPayload, HITLActionRejectWithFeedback, HITLActionAbort}
		}
		items = append(items, item)
	}
	createdItems, err := e.d.Store.pauseForDecisions(run, items)
	if err != nil {
		return e.failRun(run, err)
	}
	run.Status = RunWaitingApproval
	for _, created := range createdItems {
		e.emit("bots.inboxChanged", map[string]any{
			"id":           created.ID,
			"botId":        created.BotID,
			"runId":        created.RunID,
			"nodeId":       created.NodeID,
			"status":       created.Status,
			"targetAction": created.TargetAction,
		})
	}
	e.emit("bots.runUpdated", run.ToUpdatedEvent())
	if restore := e.snapshotDeps().OnBrowserHandoff; restore != nil {
		for i, p := range ordered {
			if p.pause.Browser == nil {
				continue
			}
			handoff := *p.pause.Browser
			handoff.InboxID = createdItems[i].ID
			handoff.BotID = bot.ID
			handoff.RunID = run.ID
			handoff.NodeID = p.nodeID
			if handoff.Actor == "" {
				handoff.Actor = bot.Name
			}
			restore(handoff)
		}
	}
	return run, nil
}

// ResolveHITLPrepare validates and commits the inbox decision synchronously and returns the prepared Bot/Run state.
// When other HITL items from the same parallel wave are still pending, run.Status remains RunWaitingApproval
// and overrides is nil so callers do not resume the run prematurely.
func (e *Engine) ResolveHITLPrepare(inboxID string, res HITLResolution) (bot BotSpec, run BotRun, aborted bool, overrides map[string]*HITLResolution, err error) {
	if err := ValidateHITLResolution(res); err != nil {
		return BotSpec{}, BotRun{}, false, nil, err
	}
	item, err := e.d.Store.GetInboxItem(inboxID)
	if err != nil {
		return BotSpec{}, BotRun{}, false, nil, err
	}
	if item.Status != HITLPending {
		return BotSpec{}, BotRun{}, false, nil, fmt.Errorf("inbox item %s is already %s", inboxID, item.Status)
	}
	if len(item.AllowedActions) > 0 && !slices.Contains(item.AllowedActions, res.Action) {
		return BotSpec{}, BotRun{}, false, nil, fmt.Errorf("%w: action %q not allowed for this inbox item", ErrInvalidResolution, res.Action)
	}
	run, err = e.d.Store.GetRun(item.RunID)
	if err != nil {
		return BotSpec{}, BotRun{}, false, nil, err
	}
	if run.Status != RunWaitingApproval {
		return BotSpec{}, BotRun{}, false, nil, fmt.Errorf("run %s is %s, not waiting_approval", run.ID, run.Status)
	}

	newStatus := HITLApproved
	switch res.Action {
	case HITLActionEditPayload:
		newStatus = HITLEdited
	case HITLActionRejectWithFeedback, HITLActionAbort:
		newStatus = HITLRejected
	}
	bot, err = e.d.Store.GetBot(item.BotID)
	if err != nil {
		return BotSpec{}, BotRun{}, false, nil, err
	}
	run.Status = RunRunning
	run.LeaseOwner, run.LeaseExpires = "", 0
	if res.Action == HITLActionAbort {
		fin := e.d.Now()
		run.Status = RunCancelled
		run.FinishedAt = &fin
		run.Error = "aborted by user"
	}
	readyToResume, expiredSiblings, err := e.d.Store.commitDecision(item, newStatus, res, run)
	if err != nil {
		return BotSpec{}, BotRun{}, false, nil, err
	}
	if !readyToResume && run.Status != RunCancelled {
		run.Status = RunWaitingApproval
	}
	if resolver := e.snapshotDeps().OnBrowserHandoffResolved; resolver != nil {
		resolver(inboxID, run.Status != RunCancelled)
		for _, sib := range expiredSiblings {
			resolver(sib.ID, false)
		}
	}
	e.emit("bots.inboxChanged", map[string]any{
		"id": item.ID, "botId": item.BotID, "runId": item.RunID,
		"nodeId": item.NodeID, "status": newStatus, "targetAction": item.TargetAction,
	})
	for _, sib := range expiredSiblings {
		e.emit("bots.inboxChanged", map[string]any{
			"id": sib.ID, "botId": sib.BotID, "runId": sib.RunID,
			"nodeId": sib.NodeID, "status": HITLExpired, "targetAction": sib.TargetAction,
		})
	}
	e.emit("bots.runUpdated", run.ToUpdatedEvent())
	if run.Status == RunCancelled {
		if closer := e.snapshotDeps().CloseBrowserRun; closer != nil {
			closer(run.ID)
		}
		e.reclaimRunLeases(run.ID, true)
		return bot, run, true, nil, nil
	}
	if !readyToResume {
		return bot, run, false, nil, nil
	}
	decisions, err := e.d.Store.pendingDecisions(run.ID)
	if err != nil {
		return BotSpec{}, BotRun{}, false, nil, err
	}
	if decisions == nil {
		decisions = make(map[string]*HITLResolution)
	}
	decisions[item.NodeID] = &res
	return bot, run, false, decisions, nil
}

// ResolveHITL applies a structured human decision to a pending inbox item and wakes or aborts the Run.
func (e *Engine) ResolveHITL(ctx context.Context, inboxID string, res HITLResolution) (BotRun, error) {
	bot, run, aborted, overrides, err := e.ResolveHITLPrepare(inboxID, res)
	if err != nil || aborted || run.Status == RunWaitingApproval {
		return run, err
	}
	return e.executeRun(ctx, bot, run, overrides)
}
