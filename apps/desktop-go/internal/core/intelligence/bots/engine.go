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
	Store                    *Store
	LLM                      LLMRunner
	Agent                    AgentRunner
	Connector                ConnectorRunner
	Blackboard               BlackboardRunner
	EventBus                 EventEmitter
	Hook                     HookRunner
	IsMCPToolReadOnly        func(action string) bool
	ResolveProjectRoot       func(projectID string) string
	ListProjects             func() []ProjectSummary
	ComputerIsolationReady   func() bool
	CloseBrowserRun          func(runID string)
	ReclaimResourceLease     func(ResourceLease) error
	CheckWorkspaceDir        func(dir string) bool
	OnBrowserHandoff         func(BrowserHandoff)
	OnBrowserHandoffResolved func(inboxID string, proceeded bool)
	OnRunTerminal            func(runID string)
	Emit                     func(event string, payload any)
	Now                      func() int64
	Location                 *time.Location
}

// Engine executes BotRun DAGs with per-step SQLite checkpoints, parallel branches,
// branch pruning, durable HITL pauses, and step-level replay.
type Engine struct {
	d          EngineDeps
	dMu        sync.RWMutex
	cancelMu   sync.Mutex
	runCancels map[string]context.CancelCauseFunc
}

func NewEngine(d EngineDeps) *Engine {
	if d.Now == nil {
		d.Now = func() int64 { return time.Now().UnixMilli() }
	}
	if d.Location == nil {
		d.Location = time.Local
	}
	return &Engine{
		d:          d,
		runCancels: map[string]context.CancelCauseFunc{},
	}
}

// SetRunners allows late binding of desktop LLM / Agent / Hook runners after bootstrap assembly.
func (e *Engine) SetRunners(llm LLMRunner, agent AgentRunner, hook HookRunner) {
	e.dMu.Lock()
	if llm != nil {
		e.d.LLM = llm
	}
	if agent != nil {
		e.d.Agent = agent
	}
	if hook != nil {
		e.d.Hook = hook
	}
	e.dMu.Unlock()
}

// SetActionHelpers binds MCP read-only metadata lookup and host project root resolution.
func (e *Engine) SetActionHelpers(isMCPReadOnly func(action string) bool, resolveProjRoot func(projectID string) string) {
	e.dMu.Lock()
	if isMCPReadOnly != nil {
		e.d.IsMCPToolReadOnly = isMCPReadOnly
	}
	if resolveProjRoot != nil {
		e.d.ResolveProjectRoot = resolveProjRoot
	}
	e.dMu.Unlock()
}

// SetProjectLister binds a live host project lister for Bot workflows and dialogues.
func (e *Engine) SetProjectLister(fn func() []ProjectSummary) {
	e.dMu.Lock()
	if fn != nil {
		e.d.ListProjects = fn
	}
	e.dMu.Unlock()
}

// SetComputerIsolationReady binds a host probe reporting whether an isolated
// virtual desktop sandbox is currently running and ready for Bot Computer Use.
func (e *Engine) SetComputerIsolationReady(fn func() bool) {
	e.dMu.Lock()
	e.d.ComputerIsolationReady = fn
	e.dMu.Unlock()
}

// SetBrowserRunCloser binds the browser lifecycle to durable Bot runs after
// the browser host has been created by the desktop bootstrap.
func (e *Engine) SetBrowserRunCloser(fn func(runID string)) {
	e.dMu.Lock()
	e.d.CloseBrowserRun = fn
	e.dMu.Unlock()
}

// SetBrowserHandoffRestorer binds durable user-only browser pauses to the
// native browser host after bootstrap has finished assembling the UI.
func (e *Engine) SetBrowserHandoffRestorer(fn func(BrowserHandoff)) {
	e.dMu.Lock()
	e.d.OnBrowserHandoff = fn
	e.dMu.Unlock()
}

// SetBrowserHandoffResolver clears any recovered browser handoff banner when
// the inbox item is resolved from the console or mobile companion.
func (e *Engine) SetBrowserHandoffResolver(fn func(inboxID string, proceeded bool)) {
	e.dMu.Lock()
	e.d.OnBrowserHandoffResolved = fn
	e.dMu.Unlock()
}

// ListProjects returns the current snapshot of safe host projects.
func (e *Engine) ListProjects() []ProjectSummary {
	deps := e.snapshotDeps()
	if deps.ListProjects == nil {
		return nil
	}
	return deps.ListProjects()
}

func (e *Engine) snapshotDeps() EngineDeps {
	e.dMu.RLock()
	defer e.dMu.RUnlock()
	return e.d
}

func (e *Engine) registerCancel(runID string, fn context.CancelCauseFunc) {
	e.cancelMu.Lock()
	if e.runCancels == nil {
		e.runCancels = map[string]context.CancelCauseFunc{}
	}
	e.runCancels[runID] = fn
	e.cancelMu.Unlock()
}

func (e *Engine) unregisterCancel(runID string) {
	e.cancelMu.Lock()
	delete(e.runCancels, runID)
	e.cancelMu.Unlock()
}

// CancelRun aborts an active in-flight run context immediately.
func (e *Engine) CancelRun(runID string) {
	e.cancelMu.Lock()
	fn := e.runCancels[runID]
	e.cancelMu.Unlock()
	if fn != nil {
		fn(context.Canceled)
	}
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

func (e *Engine) executeRun(ctx context.Context, bot BotSpec, run BotRun, resumeRes map[string]*HITLResolution) (result BotRun, resultErr error) {
	defer func() {
		terminal := result.Status == RunCompleted || result.Status == RunFailed || result.Status == RunCancelled || result.Status == RunDeadLettered
		shutdown := errors.Is(resultErr, ErrShutdown)
		if !terminal && !errors.Is(resultErr, context.Canceled) && !shutdown && !errors.Is(resultErr, ErrLeaseLost) {
			return
		}
		if closer := e.snapshotDeps().CloseBrowserRun; closer != nil {
			closer(result.ID)
		}
		if onTerminal := e.snapshotDeps().OnRunTerminal; onTerminal != nil && (terminal || errors.Is(resultErr, context.Canceled)) {
			onTerminal(result.ID)
		}
		if shutdown {
			e.reclaimEphemeralRunLeases(result.ID)
			return
		}
		e.reclaimRunLeases(result.ID, false)
	}()
	if run.PlaybookSnapshot != nil {
		bot.Playbook = run.PlaybookSnapshot.Playbook
		bot.Capabilities = run.PlaybookSnapshot.Capabilities
		bot.Budget = run.PlaybookSnapshot.Budget
	}
	bot.NormalizeDefaults()
	val := ValidateDAG(bot.Playbook, bot.Budget, bot.Capabilities)
	if !val.Valid {
		msg := "invalid playbook DAG"
		if len(val.Issues) > 0 {
			msg = val.Issues[0].Message
		}
		return e.failRun(run, fmt.Errorf("%w: %s", ErrValidation, msg))
	}

	runCtx, cancelRun := context.WithCancelCause(ctx)
	e.registerCancel(run.ID, cancelRun)
	defer func() {
		cancelRun(nil)
		e.unregisterCancel(run.ID)
	}()
	isShutdown := func() bool {
		return errors.Is(context.Cause(runCtx), ErrShutdown) || errors.Is(context.Cause(ctx), ErrShutdown)
	}
	if runCtx.Err() != nil {
		if isShutdown() {
			return run, ErrShutdown
		}
		if cur, cerr := e.d.Store.GetRun(run.ID); cerr == nil && cur.Status == RunCancelled {
			return cur, context.Canceled
		}
		return run, runCtx.Err()
	}
	if cur, cerr := e.d.Store.GetRun(run.ID); cerr == nil && cur.Status == RunCancelled {
		return cur, context.Canceled
	}

	now := e.d.Now()
	loc := e.d.Location
	if loc == nil {
		loc = time.Local
	}
	lt := time.UnixMilli(now).In(loc)
	dayStart := time.Date(lt.Year(), lt.Month(), lt.Day(), 0, 0, 0, 0, loc).UnixMilli()
	dailyUsage, _ := e.d.Store.DailyUsageExcluding(bot.ID, run.ID, dayStart)
	if err := CheckBudget(&run, bot.Budget, 0, dailyUsage); err != nil {
		return e.failRun(run, err)
	}

	run.Status = RunRunning
	run.TriggerPayload = normalizeJSONValue(run.TriggerPayload)
	if uerr := e.d.Store.UpdateRun(run); errors.Is(uerr, ErrLeaseLost) {
		return run, ErrLeaseLost
	}
	if cur, cerr := e.d.Store.GetRun(run.ID); cerr == nil && cur.Status == RunCancelled {
		return cur, context.Canceled
	}
	e.emit("bots.runUpdated", run.ToUpdatedEvent())

	// Load existing checkpoints for crash recovery / step replay.
	existingCPs, err := e.d.Store.ListCheckpoints(run.ID)
	if err != nil {
		return e.failRun(run, err)
	}
	cpMap := make(map[string]StepCheckpoint, len(existingCPs))
	for _, cp := range existingCPs {
		cpMap[cp.NodeID] = cp
	}

	type indexedEdge struct {
		idx int
		ed  DAGEdge
	}
	nodeMap := make(map[string]DAGNode, len(bot.Playbook.Nodes))
	inEdges := make(map[string][]indexedEdge, len(bot.Playbook.Nodes))
	outEdges := make(map[string][]indexedEdge, len(bot.Playbook.Nodes))
	for _, n := range bot.Playbook.Nodes {
		nodeMap[n.ID] = n
	}
	for i, ed := range bot.Playbook.Edges {
		ie := indexedEdge{idx: i, ed: ed}
		inEdges[ed.Target] = append(inEdges[ed.Target], ie)
		outEdges[ed.Source] = append(outEdges[ed.Source], ie)
	}

	type edgeState int
	const (
		edgeUnknown edgeState = iota
		edgeActive
		edgeInactive
	)

	var mu sync.Mutex
	edgeStates := make([]edgeState, len(bot.Playbook.Edges))
	stepOutputs := make(map[string]any, len(bot.Playbook.Nodes))
	doneNodes := make(map[string]bool, len(bot.Playbook.Nodes))
	inFlight := make(map[string]bool, len(bot.Playbook.Nodes))
	executedCount := 0

	markOutgoing := func(srcID, srcType string, skipped bool, selectedPorts []string) {
		strictReject := srcType == NodeHITLGate || slices.Contains(selectedPorts, "rejected")
		for _, ie := range outEdges[srcID] {
			if skipped {
				edgeStates[ie.idx] = edgeInactive
				continue
			}
			if len(selectedPorts) == 0 || (!strictReject && ie.ed.SourceHandle == "") || slices.Contains(selectedPorts, ie.ed.SourceHandle) {
				edgeStates[ie.idx] = edgeActive
			} else {
				edgeStates[ie.idx] = edgeInactive
			}
		}
	}

	buildEnvLocked := func(r BotRun) map[string]any {
		steps := make(map[string]any, len(stepOutputs))
		for k, v := range stepOutputs {
			steps[k] = map[string]any{"output": v}
		}
		env := map[string]any{
			"bot": map[string]any{
				"id":   bot.ID,
				"name": bot.Name,
			},
			"trigger": map[string]any{
				"kind":    r.TriggerKind,
				"payload": r.TriggerPayload,
			},
			"run": map[string]any{
				"id":       r.ID,
				"hopCount": r.HopCount,
				"tainted":  r.TaintedFromExternal,
			},
			"steps": steps,
		}
		if r.TriggerKind == "manual" && !r.TaintedFromExternal {
			deps := e.snapshotDeps()
			if deps.ListProjects != nil {
				scope := resolveManualProjectScope(bot, nil, extractTriggerUserText(r.TriggerPayload), nil, "", NodeExecutorDeps{
					ResolveProjectRoot: deps.ResolveProjectRoot,
					ListProjects:       deps.ListProjects,
				})
				if len(scope.Projects) > 0 {
					env["projects"] = scope.Projects
				}
				if scope.Active != nil {
					env["project"] = scope.Active
				}
			}
		}
		return env
	}

	var firstErr error
	var pausedHITL *PauseForHITL
	var pausedNodeID string

	for {
		if runCtx.Err() != nil {
			if isShutdown() {
				return run, ErrShutdown
			}
			if errors.Is(context.Cause(runCtx), ErrLeaseLost) {
				return run, ErrLeaseLost
			}
			run.Status = RunCancelled
			fin := e.d.Now()
			run.FinishedAt = &fin
			run.Error = runCtx.Err().Error()
			_ = e.d.Store.UpdateRun(run)
			e.emit("bots.runUpdated", run.ToUpdatedEvent())
			return run, runCtx.Err()
		}

		mu.Lock()
		if firstErr != nil || pausedHITL != nil {
			mu.Unlock()
			break
		}

		// Propagate skipped nodes & collect ready nodes.
		var ready []DAGNode
		var newlySkipped []string
		progressed := false
		for _, n := range bot.Playbook.Nodes {
			if doneNodes[n.ID] || inFlight[n.ID] {
				continue
			}
			inc := inEdges[n.ID]
			if len(inc) == 0 {
				if n.Type != NodeTrigger {
					// Never auto-execute disconnected non-trigger draft nodes.
					doneNodes[n.ID] = true
					markOutgoing(n.ID, n.Type, true, nil)
					newlySkipped = append(newlySkipped, n.ID)
					progressed = true
					continue
				}
				ready = append(ready, n)
				continue
			}
			allResolved := true
			anyActive := false
			for _, ie := range inc {
				st := edgeStates[ie.idx]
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
				markOutgoing(n.ID, n.Type, true, nil)
				newlySkipped = append(newlySkipped, n.ID)
				progressed = true
				continue
			}
			ready = append(ready, n)
		}

		if len(ready) == 0 {
			allDone := len(doneNodes) == len(bot.Playbook.Nodes)
			hasInFlight := len(inFlight) > 0
			mu.Unlock()
			for _, nid := range newlySkipped {
				nowSkip := e.d.Now()
				_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
					RunID:      run.ID,
					NodeID:     nid,
					Status:     StepSkipped,
					StartedAt:  nowSkip,
					FinishedAt: &nowSkip,
				})
			}
			if progressed {
				continue
			}
			if allDone {
				break
			}
			if !hasInFlight {
				return e.failRun(run, errors.New("DAG execution stalled with unresolved edges"))
			}
			break
		}

		for _, n := range ready {
			inFlight[n.ID] = true
		}
		mu.Unlock()

		for _, nid := range newlySkipped {
			nowSkip := e.d.Now()
			_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
				RunID:      run.ID,
				NodeID:     nid,
				Status:     StepSkipped,
				StartedAt:  nowSkip,
				FinishedAt: &nowSkip,
			})
		}

		var wg sync.WaitGroup
		for _, n := range ready {
			node := n
			wg.Add(1)
			go func() {
				defer wg.Done()

				mu.Lock()
				prevCP, hasPrevCP := cpMap[node.ID]
				if hasPrevCP && (prevCP.Status == StepCompleted || prevCP.Status == StepSkipped) {
					doneNodes[node.ID] = true
					delete(inFlight, node.ID)
					if prevCP.Status == StepCompleted {
						stepOutputs[node.ID] = normalizeJSONValue(prevCP.Output)
						markOutgoing(node.ID, node.Type, false, prevCP.SelectedPorts)
					} else {
						markOutgoing(node.ID, node.Type, true, nil)
					}
					mu.Unlock()
					return
				}
				attempt := 1
				var prevDurationMs int64
				var prevTraceRaw []map[string]any
				if hasPrevCP {
					if prevCP.Attempt >= 1 {
						attempt = prevCP.Attempt + 1
					}
					if prevCP.Status == StepWaitingApproval && prevCP.DurationMs > 0 {
						prevDurationMs = prevCP.DurationMs
					}
					prevTraceRaw = prevCP.Trace
				}
				executedCount++
				stepNum := executedCount
				runSnap := run
				env := buildEnvLocked(runSnap)
				mu.Unlock()

				if err := CheckBudget(&runSnap, bot.Budget, stepNum, dailyUsage); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					delete(inFlight, node.ID)
					mu.Unlock()
					return
				}

				started := e.d.Now()
				priorTrace := SanitizePriorTrace(prevTraceRaw, started)
				if runCtx.Err() != nil {
					mu.Lock()
					delete(inFlight, node.ID)
					mu.Unlock()
					return
				}
				if cur, cerr := e.d.Store.GetRun(runSnap.ID); cerr == nil && cur.Status == RunCancelled {
					cancelRun(context.Canceled)
					mu.Lock()
					delete(inFlight, node.ID)
					mu.Unlock()
					return
				}
				if err := e.d.Store.UpsertCheckpoint(StepCheckpoint{
					RunID:      runSnap.ID,
					NodeID:     node.ID,
					Attempt:    attempt,
					Status:     StepRunning,
					Input:      node.Config,
					Trace:      priorTrace,
					StartedAt:  started,
					DurationMs: prevDurationMs,
				}); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					delete(inFlight, node.ID)
					mu.Unlock()
					return
				}

				stepCtx := runCtx
				var cancel context.CancelFunc
				if bot.Budget.StepTimeoutMs > 0 {
					timeout := time.Duration(bot.Budget.StepTimeoutMs) * time.Millisecond
					if runSnap.TriggerKind == "manual" && !runSnap.TaintedFromExternal && (node.Type == NodeAgent || node.Type == NodeLLM) {
						if bot.Budget.StepTimeoutMs == DefaultStepTimeoutMs && timeout < DefaultInteractiveStepTimeout {
							timeout = DefaultInteractiveStepTimeout
						}
						stepCtx, cancel = interactiveStepContext(runCtx, timeout)
					} else {
						stepCtx, cancel = context.WithTimeout(runCtx, timeout)
					}
				}

				stepCtx = context.WithValue(stepCtx, leaseKey{}, runSnap.LeaseOwner)
				var resPtr *HITLResolution
				if resumeRes != nil {
					resPtr = resumeRes[node.ID]
				}
				if resPtr != nil {
					stepCtx = context.WithValue(stepCtx, decisionKey{}, resPtr)
				}
				depsSnap := e.snapshotDeps()
				execRes, err := executeNode(stepCtx, NodeExecutorDeps{
					Store:                  depsSnap.Store,
					LLM:                    depsSnap.LLM,
					Agent:                  depsSnap.Agent,
					Connector:              depsSnap.Connector,
					Blackboard:             depsSnap.Blackboard,
					EventBus:               depsSnap.EventBus,
					Hook:                   depsSnap.Hook,
					IsMCPToolReadOnly:      depsSnap.IsMCPToolReadOnly,
					ResolveProjectRoot:     depsSnap.ResolveProjectRoot,
					ListProjects:           depsSnap.ListProjects,
					ComputerIsolationReady: depsSnap.ComputerIsolationReady,
				}, NodeExecContext{
					Bot:              bot,
					Run:              &runSnap,
					Node:             node,
					Env:              env,
					ResumeResolution: resPtr,
					Attempt:          attempt,
					PriorTrace:       priorTrace,
				})
				if cancel != nil {
					cancel()
				}

				fin := e.d.Now()
				totalStepDuration := prevDurationMs + max(0, fin-started)
				effectiveTrace := execRes.Trace
				if len(effectiveTrace) == 0 && len(priorTrace) > 0 {
					effectiveTrace = priorTrace
				}
				if err != nil {
					if isShutdown() {
						if len(effectiveTrace) > 0 {
							_ = e.d.Store.UpdateRunningCheckpointTrace(runSnap.ID, node.ID, runSnap.LeaseOwner, effectiveTrace)
						}
						mu.Lock()
						delete(inFlight, node.ID)
						mu.Unlock()
						return
					}
					var pauseErr *PauseForHITL
					if errors.As(err, &pauseErr) {
						mu.Lock()
						if execRes.Usage.TotalTokens > 0 || execRes.Usage.InputTokens > 0 || execRes.Usage.OutputTokens > 0 {
							run.Usage.InputTokens += execRes.Usage.InputTokens
							run.Usage.OutputTokens += execRes.Usage.OutputTokens
							run.Usage.TotalTokens += execRes.Usage.TotalTokens
							run.Usage.CostUsd += execRes.Usage.CostUsd
						}
						mu.Unlock()
						effectiveOutput := normalizeJSONValue(execRes.Output)
						if effectiveOutput == nil && hasPrevCP && prevCP.Status == StepWaitingApproval {
							effectiveOutput = prevCP.Output
						}
						checkpointErr := e.d.Store.UpsertCheckpoint(StepCheckpoint{
							RunID:      runSnap.ID,
							NodeID:     node.ID,
							Attempt:    attempt,
							Status:     StepWaitingApproval,
							Input:      pauseErr.ImpactDiff,
							Output:     effectiveOutput,
							Trace:      effectiveTrace,
							StartedAt:  started,
							DurationMs: totalStepDuration,
							TokensUsed: execRes.Usage.TotalTokens,
						})
						mu.Lock()
						if checkpointErr != nil && firstErr == nil {
							firstErr = checkpointErr
						} else if pausedHITL == nil {
							pausedHITL = pauseErr
							pausedNodeID = node.ID
						}
						delete(inFlight, node.ID)
						mu.Unlock()
						return
					}

					mu.Lock()
					if execRes.Usage.TotalTokens > 0 || execRes.Usage.InputTokens > 0 || execRes.Usage.OutputTokens > 0 {
						run.Usage.InputTokens += execRes.Usage.InputTokens
						run.Usage.OutputTokens += execRes.Usage.OutputTokens
						run.Usage.TotalTokens += execRes.Usage.TotalTokens
						run.Usage.CostUsd += execRes.Usage.CostUsd
					}
					mu.Unlock()
					_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
						RunID:      runSnap.ID,
						NodeID:     node.ID,
						Attempt:    attempt,
						Status:     StepFailed,
						Input:      node.Config,
						Trace:      effectiveTrace,
						StartedAt:  started,
						FinishedAt: &fin,
						DurationMs: totalStepDuration,
						TokensUsed: execRes.Usage.TotalTokens,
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

				normOut := normalizeJSONValue(execRes.Output)
				mu.Lock()
				run.Usage.InputTokens += execRes.Usage.InputTokens
				run.Usage.OutputTokens += execRes.Usage.OutputTokens
				run.Usage.TotalTokens += execRes.Usage.TotalTokens
				run.Usage.CostUsd += execRes.Usage.CostUsd
				if execRes.Tainted {
					run.TaintedFromExternal = true
				}
				stepOutputs[node.ID] = normOut
				doneNodes[node.ID] = true
				delete(inFlight, node.ID)
				markOutgoing(node.ID, node.Type, false, execRes.SelectedPorts)
				updatedRunSnap := run
				budgetErr := CheckBudget(&updatedRunSnap, bot.Budget, stepNum, dailyUsage)
				mu.Unlock()

				_ = e.d.Store.UpsertCheckpoint(StepCheckpoint{
					RunID:         updatedRunSnap.ID,
					NodeID:        node.ID,
					Attempt:       attempt,
					Status:        StepCompleted,
					Input:         node.Config,
					Output:        normOut,
					Trace:         effectiveTrace,
					SelectedPorts: execRes.SelectedPorts,
					StartedAt:     started,
					FinishedAt:    &fin,
					DurationMs:    totalStepDuration,
					TokensUsed:    execRes.Usage.TotalTokens,
				})
				if cur, cerr := e.d.Store.GetRun(run.ID); runCtx.Err() == nil && (cerr != nil || cur.Status != RunCancelled) {
					if uerr := e.d.Store.UpdateRun(updatedRunSnap); errors.Is(uerr, ErrLeaseLost) {
						cancelRun(ErrLeaseLost)
						return
					}
					e.emit("bots.runUpdated", updatedRunSnap.ToUpdatedEvent())
				}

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

	if runCtx.Err() != nil {
		if isShutdown() {
			return run, ErrShutdown
		}
		if errors.Is(context.Cause(runCtx), ErrLeaseLost) {
			return run, ErrLeaseLost
		}
		run.Status = RunCancelled
		fin := e.d.Now()
		run.FinishedAt = &fin
		run.Error = runCtx.Err().Error()
		_ = e.d.Store.UpdateRun(run)
		if cps, cerr := e.d.Store.ListCheckpoints(run.ID); cerr == nil {
			for _, cp := range cps {
				if cp.Status == StepRunning || cp.Status == StepWaitingApproval {
					cp.Status = StepFailed
					cp.FinishedAt = &fin
					cp.Error = run.Error
					_ = e.d.Store.UpsertCheckpoint(cp)
				}
			}
		}
		e.emit("bots.runUpdated", run.ToUpdatedEvent())
		return run, runCtx.Err()
	}

	if firstErr != nil {
		return e.failRun(run, firstErr)
	}

	if pausedHITL != nil {
		if cur, cerr := e.d.Store.GetRun(run.ID); cerr == nil && cur.Status == RunCancelled {
			return cur, context.Canceled
		}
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
		created, err := e.d.Store.pauseForDecision(run, item)
		if err != nil {
			return e.failRun(run, err)
		}
		run.Status = RunWaitingApproval
		e.emit("bots.inboxChanged", map[string]any{
			"id":           created.ID,
			"botId":        created.BotID,
			"runId":        created.RunID,
			"nodeId":       created.NodeID,
			"status":       created.Status,
			"targetAction": created.TargetAction,
		})
		e.emit("bots.runUpdated", run.ToUpdatedEvent())
		if pausedHITL.Browser != nil {
			handoff := *pausedHITL.Browser
			handoff.InboxID = created.ID
			handoff.BotID = bot.ID
			handoff.RunID = run.ID
			handoff.NodeID = pausedNodeID
			if handoff.Actor == "" {
				handoff.Actor = bot.Name
			}
			if restore := e.snapshotDeps().OnBrowserHandoff; restore != nil {
				restore(handoff)
			}
		}
		return run, nil
	}

	if cur, cerr := e.d.Store.GetRun(run.ID); cerr == nil && cur.Status == RunCancelled {
		return cur, context.Canceled
	}
	fin := e.d.Now()
	run.Status = RunCompleted
	run.FinishedAt = &fin
	_ = e.d.Store.UpdateRun(run)
	e.emit("bots.runUpdated", run.ToUpdatedEvent())
	return run, nil
}

func (e *Engine) failRun(run BotRun, err error) (BotRun, error) {
	if cur, cerr := e.d.Store.GetRun(run.ID); cerr == nil && cur.Status == RunCancelled {
		return cur, context.Canceled
	}
	fin := e.d.Now()
	run.Status = RunFailed
	run.FinishedAt = &fin
	run.Error = err.Error()
	_ = e.d.Store.UpdateRun(run)
	e.emit("bots.runUpdated", run.ToUpdatedEvent())
	return run, err
}

// ResolveHITLPrepare validates and commits the inbox decision synchronously and returns the prepared Bot/Run state.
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
	if err := e.d.Store.commitDecision(item, newStatus, res, run); err != nil {
		return BotSpec{}, BotRun{}, false, nil, err
	}
	if resolver := e.snapshotDeps().OnBrowserHandoffResolved; resolver != nil {
		resolver(inboxID, run.Status != RunCancelled)
	}
	e.emit("bots.inboxChanged", map[string]any{
		"id": item.ID, "botId": item.BotID, "runId": item.RunID,
		"nodeId": item.NodeID, "status": newStatus, "targetAction": item.TargetAction,
	})
	e.emit("bots.runUpdated", run.ToUpdatedEvent())
	if run.Status == RunCancelled {
		if closer := e.snapshotDeps().CloseBrowserRun; closer != nil {
			closer(run.ID)
		}
		e.reclaimRunLeases(run.ID, true)
		return bot, run, true, nil, nil
	}
	return bot, run, false, map[string]*HITLResolution{item.NodeID: &res}, nil
}

// ResolveHITL applies a structured human decision to a pending inbox item and wakes or aborts the Run.
func (e *Engine) ResolveHITL(ctx context.Context, inboxID string, res HITLResolution) (BotRun, error) {
	bot, run, aborted, overrides, err := e.ResolveHITLPrepare(inboxID, res)
	if err != nil || aborted {
		return run, err
	}
	return e.executeRun(ctx, bot, run, overrides)
}

// ReplayFromStepPrepare validates and creates a new Run copying upstream completed checkpoints before execution.
func (e *Engine) ReplayFromStepPrepare(runID, fromNodeID string) (BotSpec, BotRun, error) {
	origRun, err := e.d.Store.GetRun(runID)
	if err != nil {
		return BotSpec{}, BotRun{}, err
	}
	bot, err := e.d.Store.GetBot(origRun.BotID)
	if err != nil {
		return BotSpec{}, BotRun{}, err
	}
	if !bot.Enabled {
		return BotSpec{}, BotRun{}, fmt.Errorf("%w: bot %s is disabled", ErrDisabled, bot.ID)
	}
	effectivePlaybook := bot.Playbook
	snap := &PlaybookSnapshot{
		Playbook:     bot.Playbook,
		Capabilities: bot.Capabilities,
		Budget:       bot.Budget,
	}
	if origRun.PlaybookSnapshot != nil {
		effectivePlaybook = origRun.PlaybookSnapshot.Playbook
		snap = origRun.PlaybookSnapshot
	}

	adj := make(map[string][]string, len(effectivePlaybook.Nodes))
	nodeExists := false
	for _, n := range effectivePlaybook.Nodes {
		if n.ID == fromNodeID {
			nodeExists = true
		}
	}
	if !nodeExists {
		return BotSpec{}, BotRun{}, fmt.Errorf("%w: node %q not found in playbook", ErrValidation, fromNodeID)
	}
	for _, ed := range effectivePlaybook.Edges {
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
		CausationID:         nonEmpty(origRun.CausationID, origRun.ID),
		CorrelationID:       nonEmpty(origRun.CorrelationID, origRun.ID),
		HopCount:            origRun.HopCount,
		TaintedFromExternal: origRun.TaintedFromExternal,
		PlaybookSnapshot:    snap,
	})
	if err != nil {
		return BotSpec{}, BotRun{}, err
	}

	origCPs, err := e.d.Store.ListCheckpoints(origRun.ID)
	if err != nil {
		return BotSpec{}, BotRun{}, err
	}
	for _, cp := range origCPs {
		if resetSet[cp.NodeID] {
			continue
		}
		if cp.Status == StepCompleted || cp.Status == StepSkipped {
			cp.RunID = newRun.ID
			if err := e.d.Store.UpsertCheckpoint(cp); err != nil {
				return BotSpec{}, BotRun{}, err
			}
		}
	}
	return bot, newRun, nil
}

// ReplayFromStep creates a new Run copying upstream completed checkpoints and re-executing from fromNodeID onward.
func (e *Engine) ReplayFromStep(ctx context.Context, runID, fromNodeID string) (BotRun, error) {
	bot, newRun, err := e.ReplayFromStepPrepare(runID, fromNodeID)
	if err != nil {
		return BotRun{}, err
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
		decisions, err := e.d.Store.pendingDecisions(run.ID)
		if err != nil {
			return err
		}
		_, _ = e.executeRun(ctx, bot, run, decisions)
	}
	return nil
}
