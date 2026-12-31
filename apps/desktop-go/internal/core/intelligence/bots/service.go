package bots

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type ServiceDeps struct {
	DBFile                 string
	LLM                    LLMRunner
	Agent                  AgentRunner
	Connector              ConnectorRunner
	Blackboard             BlackboardRunner
	EventBus               EventEmitter
	Hook                   HookRunner
	IsMCPToolReadOnly      func(action string) bool
	ResolveProjectRoot     func(projectID string) string
	ListProjects           func() []ProjectSummary
	ComputerIsolationReady func() bool
	CloseBrowserRun        func(runID string)
	RestoreBrowserHandoff  func(BrowserHandoff)
	ResolveBrowserHandoff  func(inboxID string, proceeded bool)
	Emit                   func(event string, payload any)
	Now                    func() int64
	Location               *time.Location
}

// Service is the facade exposing durable Bot management, DAG validation,
// scheduled execution, entity ledgers, HITL approvals, and DLQ operations.
type Service struct {
	Store           *Store
	Blackboards     *BlackboardService
	EventBus        *EventBus
	Engine          *Engine
	Scheduler       *Scheduler
	d               ServiceDeps
	mu              sync.RWMutex
	pluginTemplates []BotTemplate
	onBotsChange    func()
	liveMu          sync.Mutex
	liveRuns        map[string]*runLiveTracker
	runSteerer      func(runID, text string) bool
}

// SetRunSteerer registers a runtime hook that can inject follow-up user text
// into an active manual Bot run without interrupting the turn.
func (s *Service) SetRunSteerer(fn func(runID, text string) bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.runSteerer = fn
	s.mu.Unlock()
}

// SetOnBotsChange registers a listener notified whenever bot specs/enabled state change.
func (s *Service) SetOnBotsChange(fn func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onBotsChange = fn
	s.mu.Unlock()
}

func NewService(d ServiceDeps) (*Service, error) {
	store, err := NewStore(d.DBFile, d.Now)
	if err != nil {
		return nil, err
	}
	bb := NewBlackboardService(store, d.Emit)
	bbRunner := d.Blackboard
	if bbRunner == nil {
		bbRunner = bb.ExecuteNodeOp
	}
	engine := NewEngine(EngineDeps{
		Store:                    store,
		LLM:                      d.LLM,
		Agent:                    d.Agent,
		Connector:                d.Connector,
		Blackboard:               bbRunner,
		EventBus:                 d.EventBus,
		Hook:                     d.Hook,
		IsMCPToolReadOnly:        d.IsMCPToolReadOnly,
		ResolveProjectRoot:       d.ResolveProjectRoot,
		ListProjects:             d.ListProjects,
		ComputerIsolationReady:   d.ComputerIsolationReady,
		CloseBrowserRun:          d.CloseBrowserRun,
		OnBrowserHandoff:         d.RestoreBrowserHandoff,
		OnBrowserHandoffResolved: d.ResolveBrowserHandoff,
		Emit:                     d.Emit,
		Now:                      d.Now,
		Location:                 d.Location,
	})
	sched := NewScheduler(SchedulerDeps{
		Store:    store,
		Engine:   engine,
		Emit:     d.Emit,
		Now:      d.Now,
		Location: d.Location,
	})
	eb := NewEventBus(store, sched, d.Emit)
	if engine.d.EventBus == nil {
		engine.d.EventBus = eb.Emit
	}
	bb.OnEvent(eb.HandleBlackboardEvent)

	svc := &Service{
		Store:       store,
		Blackboards: bb,
		EventBus:    eb,
		Engine:      engine,
		Scheduler:   sched,
		d:           d,
		liveRuns:    map[string]*runLiveTracker{},
	}
	engine.d.OnRunTerminal = svc.ClearRunLiveStream
	return svc, nil
}

func (s *Service) Start(ctx context.Context) error {
	s.Engine.reclaimOrphanedLeases()
	s.Scheduler.Start(ctx)
	s.mu.RLock()
	restore := s.d.RestoreBrowserHandoff
	s.mu.RUnlock()
	if restore != nil {
		s.restorePendingBrowserHandoffs(restore)
	}
	return nil
}

func (s *Service) restorePendingBrowserHandoffs(restore func(BrowserHandoff)) {
	items, err := s.Store.ListInbox("", HITLPending)
	if err != nil {
		return
	}
	for _, item := range items {
		recovery, ok := item.ImpactDiff["browserRecovery"].(map[string]any)
		if !ok || recovery["required"] != true {
			continue
		}
		entry, _ := recovery["entry"].(string)
		tab, _ := recovery["tab"].(string)
		if entry == "" || tab == "" {
			continue
		}
		bot, err := s.Store.GetBot(item.BotID)
		if err != nil {
			continue
		}
		site, _ := recovery["site"].(string)
		reason, _ := recovery["reason"].(string)
		restore(BrowserHandoff{InboxID: item.ID, BotID: item.BotID, RunID: item.RunID, NodeID: item.NodeID, Actor: bot.Name, Site: site, Entry: entry, Tab: tab, Reason: reason})
	}
}

func (s *Service) SetRunners(llm LLMRunner, agent AgentRunner, hook HookRunner) {
	s.Engine.SetRunners(llm, agent, hook)
}

func (s *Service) SetActionHelpers(isMCPReadOnly func(action string) bool, resolveProjRoot func(projectID string) string) {
	s.Engine.SetActionHelpers(isMCPReadOnly, resolveProjRoot)
}

// SetProjectLister binds a live host project lister for Bot project discovery.
func (s *Service) SetProjectLister(fn func() []ProjectSummary) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.d.ListProjects = fn
	s.mu.Unlock()
	s.Engine.SetProjectLister(fn)
}

// SetComputerIsolationReady binds a host probe reporting whether an isolated
// desktop sandbox is ready for Bot Computer Use runs.
func (s *Service) SetComputerIsolationReady(fn func() bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.d.ComputerIsolationReady = fn
	s.mu.Unlock()
	s.Engine.SetComputerIsolationReady(fn)
}

// SetBrowserRunCloser binds terminal Bot lifecycle events to browser cleanup.
func (s *Service) SetBrowserRunCloser(fn func(runID string)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.d.CloseBrowserRun = fn
	s.mu.Unlock()
	s.Engine.SetBrowserRunCloser(fn)
}

// SetBrowserHandoffRestorer binds durable browser pauses to the native host.
// Existing pending items are replayed so a reconnecting chat surface receives
// a fresh request even when the pause predates the current process.
func (s *Service) SetBrowserHandoffRestorer(fn func(BrowserHandoff)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.d.RestoreBrowserHandoff = fn
	s.mu.Unlock()
	s.Engine.SetBrowserHandoffRestorer(fn)
}

// SetBrowserHandoffResolver notifies the browser manager when a pending inbox
// item is resolved from outside the browser tab (console or mobile companion).
func (s *Service) SetBrowserHandoffResolver(fn func(inboxID string, proceeded bool)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.d.ResolveBrowserHandoff = fn
	s.mu.Unlock()
	s.Engine.SetBrowserHandoffResolver(fn)
}

// ListProjects returns host projects currently available to Bots.
func (s *Service) ListProjects() []ProjectSummary {
	if s == nil {
		return nil
	}
	return s.Engine.ListProjects()
}

// HasActiveFileWatchTriggers reports whether at least one enabled Bot uses a filewatch trigger.
func (s *Service) HasActiveFileWatchTriggers() bool {
	if s == nil || s.Store == nil {
		return false
	}
	list, err := s.Store.ListBots()
	if err != nil {
		return false
	}
	for _, b := range list {
		if !b.Enabled {
			continue
		}
		for _, tr := range b.Triggers {
			if tr.Enabled && tr.Kind == "filewatch" {
				return true
			}
		}
	}
	return false
}

// TriggerFileWatch dispatches batched filesystem change events to enabled bots declaring filewatch triggers.
func (s *Service) TriggerFileWatch(event string, payload map[string]string) {
	list, err := s.Store.ListBots()
	if err != nil {
		return
	}
	var paths []string
	if rawArr := payload["paths"]; rawArr != "" {
		_ = json.Unmarshal([]byte(rawArr), &paths)
	}
	if len(paths) == 0 && payload["path"] != "" {
		paths = []string{payload["path"]}
	}

	rawPayload := make(map[string]any, len(payload)+2)
	rawPayload["event"] = event
	for k, v := range payload {
		rawPayload[k] = v
	}
	if len(paths) > 0 {
		rawPayload["paths"] = paths
		if _, ok := rawPayload["path"]; !ok {
			rawPayload["path"] = paths[0]
		}
	}

	for _, bot := range list {
		if !bot.Enabled {
			continue
		}
		matched := false
		for _, tr := range bot.Triggers {
			if !tr.Enabled || tr.Kind != "filewatch" {
				continue
			}
			prefix, _ := tr.Config["pathPrefix"].(string)
			if prefix == "" {
				matched = true
				break
			}
			for _, p := range paths {
				if strings.HasPrefix(p, prefix) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if matched {
			_, _ = s.Scheduler.Enqueue(TriggerEvent{
				BotID:       bot.ID,
				TriggerKind: "filewatch",
				Payload:     rawPayload,
			})
		}
	}
}

func (s *Service) Stop() error {
	s.Scheduler.Stop()
	return s.Store.Close()
}

func (s *Service) emit(ev string, payload any) {
	if s.d.Emit != nil {
		s.d.Emit(ev, payload)
	}
	if ev == "bots.changed" {
		s.mu.RLock()
		fn := s.onBotsChange
		s.mu.RUnlock()
		if fn != nil {
			fn()
		}
	}
}

func (s *Service) ValidateDAG(dag PlaybookDAG, budget BudgetPolicy, caps CapabilityGrant) ValidationResult {
	b := BotSpec{Budget: budget, Playbook: dag, Capabilities: caps}
	b.NormalizeDefaults()
	return ValidateDAG(b.Playbook, b.Budget, b.Capabilities)
}

func (s *Service) ValidateBot(bot BotSpec) ValidationResult {
	bot.NormalizeDefaults()
	res := ValidateDAG(bot.Playbook, bot.Budget, bot.Capabilities)
	if issues := bot.validateWorkflows(); len(issues) > 0 {
		res.Valid = false
		res.Issues = append(res.Issues, issues...)
	}
	trigIssues := ValidateBotTriggers(bot.Triggers)
	if len(trigIssues) > 0 {
		res.Issues = append(res.Issues, trigIssues...)
		if bot.Enabled {
			res.Valid = false
		}
	}
	return res
}

func (s *Service) CreateBot(bot BotSpec) (BotSpec, error) {
	if bot.ID == "" {
		bot.ID = uuid.NewString()
	}
	bot.NormalizeDefaults()
	res := s.ValidateBot(bot)
	if !res.Valid {
		return BotSpec{}, fmt.Errorf("%w: %s", ErrValidation, res.Issues[0].Message)
	}
	saved, err := s.Store.UpsertBot(bot)
	if err != nil {
		return BotSpec{}, err
	}
	s.emit("bots.changed", map[string]any{"botId": saved.ID})
	return saved, nil
}

func (s *Service) UpdateBot(bot BotSpec) (BotSpec, error) {
	if bot.ID == "" {
		return BotSpec{}, fmt.Errorf("%w: bot id required", ErrValidation)
	}
	if _, err := s.Store.GetBot(bot.ID); err != nil {
		return BotSpec{}, err
	}
	bot.NormalizeDefaults()
	res := s.ValidateBot(bot)
	if !res.Valid {
		return BotSpec{}, fmt.Errorf("%w: %s", ErrValidation, res.Issues[0].Message)
	}
	saved, err := s.Store.UpsertBot(bot)
	if err != nil {
		return BotSpec{}, err
	}
	s.emit("bots.changed", map[string]any{"botId": saved.ID})
	return saved, nil
}

func (s *Service) GetBot(id string) (BotSpec, error) { return s.Store.GetBot(id) }
func (s *Service) ListBots() ([]BotSpec, error)      { return s.Store.ListBots() }
func (s *Service) DeleteBot(id string) error {
	var openRunIDs []string
	if runs, err := s.Store.ListRuns(id, 100); err == nil {
		for _, r := range runs {
			if r.Status == RunRunning || r.Status == RunWaitingApproval || r.Status == RunQueued {
				openRunIDs = append(openRunIDs, r.ID)
			}
		}
	}
	s.Scheduler.CleanupBot(id)
	if closer := s.Engine.snapshotDeps().CloseBrowserRun; closer != nil {
		for _, runID := range openRunIDs {
			closer(runID)
		}
	}
	if err := s.Store.DeleteBot(id); err != nil {
		return err
	}
	for _, runID := range openRunIDs {
		s.Engine.reclaimRunLeases(runID, true)
	}
	s.emit("bots.changed", map[string]any{"deletedId": id})
	return nil
}

func (s *Service) SetEnabled(id string, enabled bool) error {
	if enabled {
		bot, err := s.Store.GetBot(id)
		if err != nil {
			return err
		}
		bot.Enabled = true
		res := s.ValidateBot(bot)
		if !res.Valid {
			return fmt.Errorf("%w: %s", ErrValidation, res.Issues[0].Message)
		}
	}
	if err := s.Store.SetBotEnabled(id, enabled); err != nil {
		return err
	}
	if enabled {
		s.Scheduler.ResetBreaker(id)
	}
	s.emit("bots.changed", map[string]any{"botId": id, "enabled": enabled})
	return nil
}

func (s *Service) TriggerManual(botID string, payload map[string]any) (*BotRun, error) {
	return s.Scheduler.Enqueue(TriggerEvent{
		BotID:       botID,
		TriggerKind: "manual",
		Payload:     payload,
	})
}

func (s *Service) EnqueueTrigger(ev TriggerEvent) (*BotRun, error) {
	if ev.Payload != nil {
		rawSteerID, hasSteer := ev.Payload["steerRunId"]
		if hasSteer {
			steerRunID := ""
			if str, ok := rawSteerID.(string); ok {
				steerRunID = strings.TrimSpace(str)
			}
			// Always strip steerRunId before falling back to enqueueing a queued run.
			cleanPayload := make(map[string]any, len(ev.Payload))
			for k, v := range ev.Payload {
				if k == "steerRunId" {
					continue
				}
				cleanPayload[k] = v
			}
			ev.Payload = cleanPayload
			if steerRunID != "" && ev.TriggerKind == "manual" && !ev.TaintedFromExternal && ev.WorkflowID == "" {
				text := extractTriggerUserText(cleanPayload)
				if text != "" && s.Store != nil {
					if target, err := s.Store.GetRun(steerRunID); err == nil &&
						target.BotID == ev.BotID &&
						target.Status == RunRunning &&
						target.TriggerKind == "manual" &&
						!target.TaintedFromExternal {
						s.mu.RLock()
						steerer := s.runSteerer
						s.mu.RUnlock()
						if steerer != nil && steerer(steerRunID, text) {
							return &target, nil
						}
					}
				}
			}
		}
	}
	return s.Scheduler.Enqueue(ev)
}

func extractInboundDedupeKey(ev TriggerEvent) string {
	if ev.Payload != nil {
		for _, k := range []string{"deliveryId", "messageId", "uid", "id", "sha"} {
			if v, ok := ev.Payload[k]; ok && v != nil {
				if sv := strings.TrimSpace(fmt.Sprint(v)); sv != "" && sv != "<nil>" {
					return sv
				}
			}
		}
		if item, ok := ev.Payload["item"].(map[string]any); ok {
			for _, k := range []string{"id", "sha"} {
				if v, exists := item[k]; exists && v != nil {
					if sv := strings.TrimSpace(fmt.Sprint(v)); sv != "" && sv != "<nil>" {
						return sv
					}
				}
			}
		}
	}
	return uuid.NewString()
}

// DeliverInboundTrigger persists inbound connector events to bot_trigger_inbox
// for each matching enabled Bot with an explicit connectorId binding before acking
// the external connector (S17, C1).
func (s *Service) DeliverInboundTrigger(ev TriggerEvent) error {
	if s == nil || s.Store == nil {
		return errors.New("bots service unavailable")
	}
	connID, _ := ev.Payload["connectorId"].(string)
	connID = strings.TrimSpace(connID)
	if connID == "" {
		return fmt.Errorf("%w: inbound connector trigger requires connectorId", ErrValidation)
	}
	rawDedupe := extractInboundDedupeKey(ev)
	probe := TriggerInboxItem{
		ConnectorID: connID,
		TriggerKind: ev.TriggerKind,
		Payload:     ev.Payload,
	}

	var targetIDs []string
	if ev.BotID != "" {
		bt, err := s.Store.GetBot(ev.BotID)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil
			}
			return err
		}
		if bt.Enabled && matchesTriggerItem(bt, probe) {
			targetIDs = append(targetIDs, bt.ID)
		}
	} else {
		list, err := s.Store.ListBots()
		if err != nil {
			return err
		}
		for _, bt := range list {
			if bt.Enabled && matchesTriggerItem(bt, probe) {
				targetIDs = append(targetIDs, bt.ID)
			}
		}
	}
	if len(targetIDs) == 0 {
		return nil
	}

	for _, targetID := range targetIDs {
		dedupeKey := fmt.Sprintf("%s:%s:%s:%s", ev.TriggerKind, connID, targetID, rawDedupe)
		if _, _, err := s.Store.EnqueueTriggerInbox(TriggerInboxItem{
			ConnectorID:         connID,
			TriggerKind:         ev.TriggerKind,
			TargetBotID:         targetID,
			DedupeKey:           dedupeKey,
			Payload:             ev.Payload,
			CausationID:         ev.CausationID,
			CorrelationID:       ev.CorrelationID,
			HopCount:            ev.HopCount,
			TaintedFromExternal: ev.TaintedFromExternal,
		}); err != nil {
			return err
		}
	}
	s.Scheduler.WakeInbox()
	return nil
}

func (s *Service) hydrateRunWorkflowName(cache map[string]BotSpec, r *BotRun) {
	if r == nil || r.BotID == "" {
		return
	}
	var bot BotSpec
	if cache != nil {
		if b, ok := cache[r.BotID]; ok {
			bot = b
		}
	}
	if bot.ID == "" {
		b, err := s.Store.GetBot(r.BotID)
		if err != nil {
			return
		}
		bot = b
		if cache != nil {
			cache[r.BotID] = bot
		}
	}
	if r.WorkflowID == "" || r.WorkflowID == "primary" {
		r.WorkflowName = bot.Name
		if r.PlaybookSnapshot != nil {
			r.PlaybookSnapshot.WorkflowName = bot.Name
		}
		return
	}
	for _, w := range bot.Workflows {
		if w.ID == r.WorkflowID {
			r.WorkflowName = w.Name
			if r.PlaybookSnapshot != nil {
				r.PlaybookSnapshot.WorkflowName = w.Name
			}
			return
		}
	}
}

func (s *Service) ListRuns(botID string, limit int) ([]BotRun, error) {
	runs, err := s.Store.listRuns(botID, limit, true)
	if err != nil {
		return nil, err
	}
	runIDs := make([]string, 0, len(runs))
	for i := range runs {
		runIDs = append(runIDs, runs[i].ID)
	}
	timingsByRun, _ := s.Store.ListCheckpointTimings(runIDs)
	now := s.nowMs()
	cache := make(map[string]BotSpec)
	for i := range runs {
		s.hydrateRunWorkflowName(cache, &runs[i])
		runs[i].ActiveStartedAt, runs[i].ActiveDurationMs = ComputeRunTiming(runs[i], timingsByRun[runs[i].ID], now)
	}
	return runs, nil
}

func (s *Service) GetRunDetail(runID string) (RunDetail, error) {
	run, err := s.Store.GetRun(runID)
	if err != nil {
		return RunDetail{}, err
	}
	s.hydrateRunWorkflowName(nil, &run)
	cps, err := s.Store.ListCheckpoints(runID)
	if err != nil {
		return RunDetail{}, err
	}
	now := s.nowMs()
	run.ActiveStartedAt, run.ActiveDurationMs = ComputeRunTiming(run, cps, now)
	var live *RunLiveState
	if run.Status == RunRunning || run.Status == RunQueued {
		live = s.GetLiveRunState(runID)
		if live != nil && live.NodeID != "" && len(live.Trace) > 0 {
			for i := range cps {
				if cps[i].NodeID == live.NodeID && cps[i].Status == StepRunning && len(live.Trace) > len(cps[i].Trace) {
					cps[i].Trace = cloneTraceSlice(live.Trace)
				}
			}
		}
	}
	return RunDetail{Run: run, Checkpoints: cps, Live: live}, nil
}

func (s *Service) CancelRun(runID string) (BotRun, error) {
	return s.CancelSelectedRun(runID, false)
}

func (s *Service) CancelSelectedRun(runID string, onlyActive bool) (BotRun, error) {
	now := s.Engine.d.Now()
	run, err := s.Store.cancelRun(runID, "cancelled by user", now, onlyActive)
	if err != nil {
		return run, err
	}
	s.Scheduler.CancelRun(runID)
	_ = s.Store.ExpireInboxByRun(runID)
	s.mu.RLock()
	closeBrowser := s.d.CloseBrowserRun
	s.mu.RUnlock()
	if closeBrowser != nil {
		closeBrowser(runID)
	}
	s.Engine.reclaimRunLeases(runID, true)
	s.ClearRunLiveStream(runID)
	s.emit("bots.runUpdated", run.ToUpdatedEvent())
	return run, nil
}

func (s *Service) ReplayFromStep(ctx context.Context, runID, fromNodeID string) (BotRun, error) {
	return s.Engine.ReplayFromStep(ctx, runID, fromNodeID)
}

func (s *Service) ReplayFromStepAsync(runID, fromNodeID string) (BotRun, error) {
	bot, newRun, err := s.Engine.ReplayFromStepPrepare(runID, fromNodeID)
	if err != nil {
		return BotRun{}, err
	}
	s.Scheduler.ScheduleExistingRun(bot, newRun, nil)
	return newRun, nil
}

func (s *Service) ListLedger(botID, status, tag string, limit int) ([]LedgerRecord, error) {
	return s.Store.QueryLedger(botID, status, tag, limit)
}

func (s *Service) UpsertLedger(rec LedgerRecord) (LedgerRecord, error) {
	return s.Store.UpsertLedger(rec)
}

func (s *Service) DeleteLedger(botID, entityKey string) error {
	return s.Store.DeleteLedger(botID, entityKey)
}

func (s *Service) ListInbox(botID, status string) ([]HITLInboxItem, error) {
	return s.Store.ListInbox(botID, status)
}

func (s *Service) ResolveInbox(ctx context.Context, inboxID string, res HITLResolution) (BotRun, error) {
	return s.Engine.ResolveHITL(ctx, inboxID, res)
}

func (s *Service) ResolveInboxAsync(inboxID string, res HITLResolution) (BotRun, error) {
	bot, run, aborted, overrides, err := s.Engine.ResolveHITLPrepare(inboxID, res)
	if err != nil {
		return run, err
	}
	if aborted {
		s.mu.RLock()
		closeBrowser := s.d.CloseBrowserRun
		s.mu.RUnlock()
		if closeBrowser != nil {
			closeBrowser(run.ID)
		}
		s.Engine.reclaimRunLeases(run.ID, true)
		return run, nil
	}
	if run.Status == RunWaitingApproval {
		return run, nil
	}
	s.Scheduler.ScheduleExistingRun(bot, run, overrides)
	return run, nil
}

func (s *Service) ListDLQ(botID, status string) ([]DLQEntry, error) {
	return s.Store.ListDLQ(botID, status)
}

func (s *Service) ReplayDLQ(dlqID string, overridePayload map[string]any) (*BotRun, error) {
	return s.Scheduler.ReplayDLQ(dlqID, overridePayload)
}

func (s *Service) DismissDLQ(dlqID string) error {
	if err := s.Store.UpdateDLQStatus(dlqID, DLQDismissed); err != nil {
		return err
	}
	s.emit("bots.dlqChanged", map[string]any{"id": dlqID, "status": DLQDismissed})
	return nil
}
