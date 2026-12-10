package bots

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

type EngineDeps struct {
	Store      *Store
	LLM        LLMRunner
	Agent      AgentRunner
	Connector  ConnectorRunner
	Blackboard BlackboardRunner
	EventBus   EventEmitter
	Hook       HookRunner
	Emit       func(event string, payload any)
	Now        func() int64
}

// Engine executes BotRun DAGs with per-step SQLite checkpoints, parallel branches,
// branch pruning, durable HITL pauses, and step-level replay.
type Engine struct {
	d EngineDeps
}

func NewEngine(d EngineDeps) *Engine {
	if d.Now == nil {
		d.Now = func() int64 { return time.Now().UnixMilli() }
	}
	return &Engine{d: d}
}

func (e *Engine) emit(ev string, payload any) {
	if e.d.Emit != nil {
		e.d.Emit(ev, payload)
	}
}

// Execute runs or resumes a BotRun synchronously until completion, HITL pause, cancellation, or error.
func (e *Engine) Execute(ctx context.Context, bot BotSpec, run BotRun) (BotRun, error) {
	return e.executeRun(ctx, bot, run, nil)
}

func (e *Engine) executeRun(ctx context.Context, bot BotSpec, run BotRun, resumeRes map[string]*HITLResolution) (BotRun, error) {
	bot.NormalizeDefaults()
	val := ValidateDAG(bot.Playbook, bot.Budget, bot.Capabilities)
	if !val.Valid {
		msg := "invalid playbook DAG"
		if len(val.Issues) > 0 {
			msg = val.Issues[0].Message
		}
		return e.failRun(run, errors.New(msg))
	}

	now := e.d.Now()
	dayStart := now - (now % 86_400_000)
	dailyUsage, _ := e.d.Store.DailyUsage(bot.ID, dayStart)
	if err := CheckBudget(&run, bot.Budget, 0, dailyUsage); err != nil {
		return e.failRun(run, err)
	}

	run.Status = RunRunning
	_ = e.d.Store.UpdateRun(run)
	e.emit("bots.runUpdated", run)

	// Load existing checkpoints for crash recovery / step replay.
	existingCPs, err := e.d.Store.ListCheckpoints(run.ID)
	if err != nil {
		return e.failRun(run, err)
	}
	cpMap := make(map[string]StepCheckpoint, len(existingCPs))
	for _, cp := range existingCPs {
		cpMap[cp.NodeID] = cp
	}

	nodeMap := make(map[string]DAGNode, len(bot.Playbook.Nodes))
	inEdges := make(map[string][]DAGEdge, len(bot.Playbook.Nodes))
	outEdges := make(map[string][]DAGEdge, len(bot.Playbook.Nodes))
	for _, n := range bot.Playbook.Nodes {
		nodeMap[n.ID] = n
	}
	for _, ed := range bot.Playbook.Edges {
		inEdges[ed.Target] = append(inEdges[ed.Target], ed)
		outEdges[ed.Source] = append(outEdges[ed.Source], ed)
	}

	type edgeState int
	const (
		edgeUnknown edgeState = iota
		edgeActive
		edgeInactive
	)

	var mu sync.Mutex
	edgeStates := make(map[string]edgeState, len(bot.Playbook.Edges))
	stepOutputs := make(map[string]any, len(bot.Playbook.Nodes))
	doneNodes := make(map[string]bool, len(bot.Playbook.Nodes))
	inFlight := make(map[string]bool, len(bot.Playbook.Nodes))
	executedCount := 0

	markOutgoing := func(srcID string, skipped bool, selectedPorts []string) {
		for _, ed := range outEdges[srcID] {
			if skipped {
				edgeStates[ed.ID] = edgeInactive
				continue
			}
			if len(selectedPorts) == 0 || ed.SourceHandle == "" || slices.Contains(selectedPorts, ed.SourceHandle) {
				edgeStates[ed.ID] = edgeActive
			} else {
				edgeStates[ed.ID] = edgeInactive
			}
		}
	}

	// Hydrate already-completed/skipped nodes first? Only topological progression will verify ports,
	// so inside the loop when a node already has StepCompleted/StepSkipped in cpMap, we emit its edges cleanly.
	buildEnvLocked := func() map[string]any {
		steps := make(map[string]any, len(stepOutputs))
		for k, v := range stepOutputs {
			steps[k] = map[string]any{"output": v}
		}
		return map[string]any{
			"bot": map[string]any{
				"id":   bot.ID,
				"name": bot.Name,
			},
			"trigger": map[string]any{
				"kind":    run.TriggerKind,
				"payload": run.TriggerPayload,
			},
			"run": map[string]any{
				"id":       run.ID,
				"hopCount": run.HopCount,
				"tainted":  run.TaintedFromExternal,
			},
			"steps": steps,
		}
	}

	var firstErr error
	var pausedHITL *PauseForHITL
	var pausedNodeID string

	for {
		if ctx.Err() != nil {
			run.Status = RunCancelled
			fin := e.d.Now()
			run.FinishedAt = &fin
			run.Error = ctx.Err().Error()
			_ = e.d.Store.UpdateRun(run)
			e.emit("bots.runUpdated", run)
			return run, ctx.Err()
		}

		mu.Lock()
		if firstErr != nil || pausedHITL != nil {
			mu.Unlock()
			break
		}

		// Propagate skipped nodes & collect ready nodes.
		var ready []DAGNode
		progressed := false
		for _, n := range bot.Playbook.Nodes {
			if doneNodes[n.ID] || inFlight[n.ID] {
				continue
			}
			inc := inEdges[n.ID]
			if len(inc) == 0 {
				ready = append(ready, n)
				continue
			}
			allResolved := true
			anyActive := false
			for _, ed := range inc {
				st := edgeStates[ed.ID]
				if st == edgeUnknown {
					allResolved = false
					break
				}
				if st == edgeActive {
					anyActive = true
				}
			}
			if !allResolved {
				continue
			}
			if !anyActive {
				doneNodes[n.ID] = true
				markOutgoing(n.ID, true, nil)
				nowSkip := e.d.Now()
				_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
					RunID:      run.ID,
					NodeID:     n.ID,
					Status:     StepSkipped,
					StartedAt:  nowSkip,
					FinishedAt: &nowSkip,
				})
				progressed = true
				continue
			}
			ready = append(ready, n)
		}

		if len(ready) == 0 {
			allDone := len(doneNodes) == len(bot.Playbook.Nodes)
			hasInFlight := len(inFlight) > 0
			mu.Unlock()
			if progressed {
				continue
			}
			if allDone {
				break
			}
			if !hasInFlight {
				// Deadlock / unexpected unresolved dependency
				return e.failRun(run, errors.New("DAG execution stalled with unresolved edges"))
			}
			// Wait a short moment — actually we execute batches synchronously per wave below, so !hasInFlight is guaranteed.
			break
		}

		for _, n := range ready {
			inFlight[n.ID] = true
		}
		mu.Unlock()

		var wg sync.WaitGroup
		for _, n := range ready {
			node := n
			wg.Add(1)
			go func() {
				defer wg.Done()

				mu.Lock()
				if cp, ok := cpMap[node.ID]; ok && (cp.Status == StepCompleted || cp.Status == StepSkipped) {
					doneNodes[node.ID] = true
					delete(inFlight, node.ID)
					if cp.Status == StepCompleted {
						stepOutputs[node.ID] = cp.Output
						markOutgoing(node.ID, false, cp.SelectedPorts)
					} else {
						markOutgoing(node.ID, true, nil)
					}
					mu.Unlock()
					return
				}
				executedCount++
				stepNum := executedCount
				env := buildEnvLocked()
				taintedRun := run.TaintedFromExternal
				mu.Unlock()

				if err := CheckBudget(&run, bot.Budget, stepNum, dailyUsage); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					delete(inFlight, node.ID)
					mu.Unlock()
					return
				}

				started := e.d.Now()
				_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
					RunID:     run.ID,
					NodeID:    node.ID,
					Attempt:   1,
					Status:    StepRunning,
					Input:     node.Config,
					StartedAt: started,
				})

				stepCtx := ctx
				var cancel context.CancelFunc
				if bot.Budget.StepTimeoutMs > 0 {
					stepCtx, cancel = context.WithTimeout(ctx, time.Duration(bot.Budget.StepTimeoutMs)*time.Millisecond)
				}

				var resPtr *HITLResolution
				if resumeRes != nil {
					resPtr = resumeRes[node.ID]
				}
				execRes, err := executeNode(stepCtx, NodeExecutorDeps{
					Store:      e.d.Store,
					LLM:        e.d.LLM,
					Agent:      e.d.Agent,
					Connector:  e.d.Connector,
					Blackboard: e.d.Blackboard,
					EventBus:   e.d.EventBus,
					Hook:       e.d.Hook,
				}, NodeExecContext{
					Bot:              bot,
					Run:              &run,
					Node:             node,
					Env:              env,
					ResumeResolution: resPtr,
				})
				if cancel != nil {
					cancel()
				}

				fin := e.d.Now()
				if err != nil {
					var pauseErr *PauseForHITL
					if errors.As(err, &pauseErr) {
						_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
							RunID:     run.ID,
							NodeID:    node.ID,
							Attempt:   1,
							Status:    StepWaitingApproval,
							Input:     pauseErr.ImpactDiff,
							StartedAt: started,
						})
						mu.Lock()
						if pausedHITL == nil {
							pausedHITL = pauseErr
							pausedNodeID = node.ID
						}
						delete(inFlight, node.ID)
						mu.Unlock()
						return
					}

					_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
						RunID:      run.ID,
						NodeID:     node.ID,
						Attempt:    1,
						Status:     StepFailed,
						Input:      node.Config,
						StartedAt:  started,
						FinishedAt: &fin,
						DurationMs: fin - started,
						Error:      err.Error(),
					})
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					delete(inFlight, node.ID)
					mu.Unlock()
					return
				}

				mu.Lock()
				run.Usage.InputTokens += execRes.Usage.InputTokens
				run.Usage.OutputTokens += execRes.Usage.OutputTokens
				run.Usage.TotalTokens += execRes.Usage.TotalTokens
				run.Usage.CostUsd += execRes.Usage.CostUsd
				if execRes.Tainted || taintedRun {
					run.TaintedFromExternal = true
				}
				stepOutputs[node.ID] = execRes.Output
				doneNodes[node.ID] = true
				delete(inFlight, node.ID)
				markOutgoing(node.ID, false, execRes.SelectedPorts)
				budgetErr := CheckBudget(&run, bot.Budget, stepNum, dailyUsage)
				mu.Unlock()

				_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
					RunID:         run.ID,
					NodeID:        node.ID,
					Attempt:       1,
					Status:        StepCompleted,
					Input:         node.Config,
					Output:        execRes.Output,
					SelectedPorts: execRes.SelectedPorts,
					StartedAt:     started,
					FinishedAt:    &fin,
					DurationMs:    fin - started,
					TokensUsed:    execRes.Usage.TotalTokens,
				})
				_ = e.d.Store.UpdateRun(run)
				e.emit("bots.runUpdated", run)

				if budgetErr != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = budgetErr
					}
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
	}

	if pausedHITL != nil {
		item := HITLInboxItem{
			ID:           uuid.NewString(),
			BotID:        bot.ID,
			RunID:        run.ID,
			NodeID:       pausedNodeID,
			Title:        pausedHITL.Title,
			TargetAction: pausedHITL.TargetAction,
			Status:       HITLPending,
			Provenance: HITLProvenance{
				TriggerKind: run.TriggerKind,
				CausationID: run.CausationID,
				Summary:     pausedHITL.Summary,
				Tainted:     run.TaintedFromExternal,
			},
			ImpactDiff:     pausedHITL.ImpactDiff,
			AllowedActions: pausedHITL.AllowedActions,
		}
		if len(item.AllowedActions) == 0 {
			item.AllowedActions = []string{HITLActionApprove, HITLActionEditPayload, HITLActionRejectWithFeedback, HITLActionAbort}
		}
		created, err := e.d.Store.CreateInboxItem(item)
		if err != nil {
			return e.failRun(run, err)
		}
		run.Status = RunWaitingApproval
		_ = e.d.Store.UpdateRun(run)
		e.emit("bots.inboxChanged", created)
		e.emit("bots.runUpdated", run)
		return run, nil
	}

	if firstErr != nil {
		return e.failRun(run, firstErr)
	}

	fin := e.d.Now()
	run.Status = RunCompleted
	run.FinishedAt = &fin
	_ = e.d.Store.UpdateRun(run)
	e.emit("bots.runUpdated", run)
	return run, nil
}

func (e *Engine) failRun(run BotRun, err error) (BotRun, error) {
	fin := e.d.Now()
	run.Status = RunFailed
	run.FinishedAt = &fin
	run.Error = err.Error()
	_ = e.d.Store.UpdateRun(run)
	e.emit("bots.runUpdated", run)
	return run, err
}

// ResolveHITL applies a structured human decision to a pending inbox item and wakes or aborts the Run.
func (e *Engine) ResolveHITL(ctx context.Context, inboxID string, res HITLResolution) (BotRun, error) {
	if err := ValidateHITLResolution(res); err != nil {
		return BotRun{}, err
	}
	item, err := e.d.Store.GetInboxItem(inboxID)
	if err != nil {
		return BotRun{}, err
	}
	if item.Status != HITLPending {
		return BotRun{}, fmt.Errorf("inbox item %s is already %s", inboxID, item.Status)
	}

	newStatus := HITLApproved
	switch res.Action {
	case HITLActionEditPayload:
		newStatus = HITLEdited
	case HITLActionRejectWithFeedback, HITLActionAbort:
		newStatus = HITLRejected
	}
	updated, err := e.d.Store.ResolveInboxItem(inboxID, newStatus, res)
	if err != nil {
		return BotRun{}, err
	}
	e.emit("bots.inboxChanged", updated)

	bot, err := e.d.Store.GetBot(item.BotID)
	if err != nil {
		return BotRun{}, err
	}
	run, err := e.d.Store.GetRun(item.RunID)
	if err != nil {
		return BotRun{}, err
	}

	if res.Action == HITLActionAbort {
		fin := e.d.Now()
		_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
			RunID:      run.ID,
			NodeID:     item.NodeID,
			Status:     StepFailed,
			FinishedAt: &fin,
			Error:      "aborted by user",
		})
		run.Status = RunCancelled
		run.FinishedAt = &fin
		run.Error = "aborted by user"
		_ = e.d.Store.UpdateRun(run)
		e.emit("bots.runUpdated", run)
		return run, nil
	}

	overrides := map[string]*HITLResolution{
		item.NodeID: &res,
	}
	return e.executeRun(ctx, bot, run, overrides)
}

// ReplayFromStep creates a new Run copying upstream completed checkpoints and re-executing from fromNodeID onward.
func (e *Engine) ReplayFromStep(ctx context.Context, runID, fromNodeID string) (BotRun, error) {
	origRun, err := e.d.Store.GetRun(runID)
	if err != nil {
		return BotRun{}, err
	}
	bot, err := e.d.Store.GetBot(origRun.BotID)
	if err != nil {
		return BotRun{}, err
	}

	adj := make(map[string][]string, len(bot.Playbook.Nodes))
	nodeExists := false
	for _, n := range bot.Playbook.Nodes {
		if n.ID == fromNodeID {
			nodeExists = true
		}
	}
	if !nodeExists {
		return BotRun{}, fmt.Errorf("node %q not found in playbook", fromNodeID)
	}
	for _, ed := range bot.Playbook.Edges {
		adj[ed.Source] = append(adj[ed.Source], ed.Target)
	}

	resetSet := map[string]bool{fromNodeID: true}
	queue := []string{fromNodeID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, nxt := range adj[cur] {
			if !resetSet[nxt] {
				resetSet[nxt] = true
				queue = append(queue, nxt)
			}
		}
	}

	newRun, err := e.d.Store.CreateRun(BotRun{
		ID:                  uuid.NewString(),
		BotID:               bot.ID,
		Status:              RunQueued,
		TriggerKind:         origRun.TriggerKind,
		TriggerPayload:      origRun.TriggerPayload,
		CausationID:         origRun.ID,
		CorrelationID:       nonEmpty(origRun.CorrelationID, origRun.ID),
		HopCount:            origRun.HopCount,
		TaintedFromExternal: origRun.TaintedFromExternal,
	})
	if err != nil {
		return BotRun{}, err
	}

	origCPs, err := e.d.Store.ListCheckpoints(origRun.ID)
	if err != nil {
		return BotRun{}, err
	}
	for _, cp := range origCPs {
		if resetSet[cp.NodeID] {
			continue
		}
		if cp.Status == StepCompleted || cp.Status == StepSkipped {
			cp.RunID = newRun.ID
			_ = e.d.Store.UpsertCheckpoint(cp)
		}
	}

	return e.Execute(ctx, bot, newRun)
}

// RecoverRunningRuns resumes any in-flight runs left in RunRunning state from an ungraceful exit.
func (e *Engine) RecoverRunningRuns(ctx context.Context) error {
	runs, err := e.d.Store.ListRunsByStatus(RunRunning)
	if err != nil {
		return err
	}
	for _, run := range runs {
		bot, err := e.d.Store.GetBot(run.BotID)
		if err != nil || !bot.Enabled {
			continue
		}
		_, _ = e.Execute(ctx, bot, run)
	}
	return nil
}
