package bots

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"
)

type ServiceDeps struct {
	DBFile     string
	LLM        LLMRunner
	Agent      AgentRunner
	Connector  ConnectorRunner
	Blackboard BlackboardRunner
	EventBus   EventEmitter
	Hook       HookRunner
	Emit       func(event string, payload any)
	Now        func() int64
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
		Store:      store,
		LLM:        d.LLM,
		Agent:      d.Agent,
		Connector:  d.Connector,
		Blackboard: bbRunner,
		EventBus:   d.EventBus,
		Hook:       d.Hook,
		Emit:       d.Emit,
		Now:        d.Now,
	})
	sched := NewScheduler(SchedulerDeps{
		Store:  store,
		Engine: engine,
		Emit:   d.Emit,
		Now:    d.Now,
	})
	eb := NewEventBus(store, sched, d.Emit)
	if engine.d.EventBus == nil {
		engine.d.EventBus = eb.Emit
	}
	bb.OnEvent(eb.HandleBlackboardEvent)

	return &Service{
		Store:       store,
		Blackboards: bb,
		EventBus:    eb,
		Engine:      engine,
		Scheduler:   sched,
		d:           d,
	}, nil
}

func (s *Service) Start(ctx context.Context) error {
	s.Scheduler.Start(ctx)
	snapshot := s.collectRecoveryRuns()
	if len(snapshot) > 0 {
		go s.dispatchRecoveryRuns(snapshot)
	}
	return nil
}

type recoveryPair struct {
	bot BotSpec
	run BotRun
}

func (s *Service) collectRecoveryRuns() []recoveryPair {
	var out []recoveryPair
	seen := make(map[string]struct{})
	for _, status := range []string{RunRunning, RunQueued} {
		runs, err := s.Store.ListRunsByStatus(status)
		if err != nil {
			continue
		}
		for _, run := range runs {
			if _, ok := seen[run.ID]; ok {
				continue
			}
			bot, err := s.Store.GetBot(run.BotID)
			if err != nil || !bot.Enabled {
				continue
			}
			seen[run.ID] = struct{}{}
			out = append(out, recoveryPair{bot: bot, run: run})
		}
	}
	return out
}

func (s *Service) dispatchRecoveryRuns(items []recoveryPair) {
	for _, item := range items {
		s.Scheduler.RunExistingAsync(item.bot, item.run, nil)
	}
}

func (s *Service) SetRunners(llm LLMRunner, agent AgentRunner, hook HookRunner) {
	s.Engine.SetRunners(llm, agent, hook)
}

// TriggerFileWatch dispatches filesystem change events to enabled bots declaring filewatch triggers.
func (s *Service) TriggerFileWatch(event string, payload map[string]string) {
	list, err := s.Store.ListBots()
	if err != nil {
		return
	}
	rawPayload := make(map[string]any, len(payload)+1)
	rawPayload["event"] = event
	for k, v := range payload {
		rawPayload[k] = v
	}
	filePath := payload["path"]
	for _, bot := range list {
		if !bot.Enabled {
			continue
		}
		for _, tr := range bot.Triggers {
			if !tr.Enabled || tr.Kind != "filewatch" {
				continue
			}
			if prefix, _ := tr.Config["pathPrefix"].(string); prefix != "" && !strings.HasPrefix(filePath, prefix) {
				continue
			}
			_, _ = s.Scheduler.Enqueue(TriggerEvent{
				BotID:       bot.ID,
				TriggerKind: "filewatch",
				Payload:     rawPayload,
			})
			break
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
}

func (s *Service) ValidateDAG(dag PlaybookDAG, budget BudgetPolicy, caps CapabilityGrant) ValidationResult {
	b := BotSpec{Budget: budget, Playbook: dag, Capabilities: caps}
	b.NormalizeDefaults()
	return ValidateDAG(b.Playbook, b.Budget, b.Capabilities)
}

func (s *Service) CreateBot(bot BotSpec) (BotSpec, error) {
	if bot.ID == "" {
		bot.ID = uuid.NewString()
	}
	bot.NormalizeDefaults()
	res := ValidateDAG(bot.Playbook, bot.Budget, bot.Capabilities)
	if !res.Valid {
		return BotSpec{}, fmt.Errorf("invalid playbook DAG: %s", res.Issues[0].Message)
	}
	saved, err := s.Store.UpsertBot(bot)
	if err != nil {
		return BotSpec{}, err
	}
	s.emit("bots.changed", saved)
	return saved, nil
}

func (s *Service) UpdateBot(bot BotSpec) (BotSpec, error) {
	if bot.ID == "" {
		return BotSpec{}, fmt.Errorf("bot id required")
	}
	if _, err := s.Store.GetBot(bot.ID); err != nil {
		return BotSpec{}, err
	}
	bot.NormalizeDefaults()
	res := ValidateDAG(bot.Playbook, bot.Budget, bot.Capabilities)
	if !res.Valid {
		return BotSpec{}, fmt.Errorf("invalid playbook DAG: %s", res.Issues[0].Message)
	}
	saved, err := s.Store.UpsertBot(bot)
	if err != nil {
		return BotSpec{}, err
	}
	s.emit("bots.changed", saved)
	return saved, nil
}

func (s *Service) GetBot(id string) (BotSpec, error) { return s.Store.GetBot(id) }
func (s *Service) ListBots() ([]BotSpec, error)      { return s.Store.ListBots() }
func (s *Service) DeleteBot(id string) error {
	s.Scheduler.CleanupBot(id)
	if err := s.Store.DeleteBot(id); err != nil {
		return err
	}
	s.emit("bots.changed", map[string]any{"deletedId": id})
	return nil
}

func (s *Service) SetEnabled(id string, enabled bool) error {
	if err := s.Store.SetBotEnabled(id, enabled); err != nil {
		return err
	}
	if enabled {
		s.Scheduler.mu.Lock()
		s.Scheduler.failures[id] = 0
		delete(s.Scheduler.cooldownEnd, id)
		s.Scheduler.mu.Unlock()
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
	return s.Scheduler.Enqueue(ev)
}

func (s *Service) ListRuns(botID string, limit int) ([]BotRun, error) {
	return s.Store.ListRuns(botID, limit)
}

func (s *Service) GetRunDetail(runID string) (RunDetail, error) {
	run, err := s.Store.GetRun(runID)
	if err != nil {
		return RunDetail{}, err
	}
	cps, err := s.Store.ListCheckpoints(runID)
	if err != nil {
		return RunDetail{}, err
	}
	return RunDetail{Run: run, Checkpoints: cps}, nil
}

func (s *Service) CancelRun(runID string) (BotRun, error) {
	run, err := s.Store.GetRun(runID)
	if err != nil {
		return BotRun{}, err
	}
	switch run.Status {
	case RunCompleted, RunFailed, RunDeadLettered, RunCancelled:
		return run, fmt.Errorf("run %s is already terminal (%s)", runID, run.Status)
	}
	s.Scheduler.CancelRun(runID)
	now := s.Engine.d.Now()
	run.Status = RunCancelled
	run.FinishedAt = &now
	run.Error = "cancelled by user"
	if err := s.Store.UpdateRun(run); err != nil {
		return BotRun{}, err
	}
	_ = s.Store.ExpireInboxByRun(runID)
	s.emit("bots.runUpdated", run)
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
	s.Scheduler.RunExistingAsync(bot, newRun, nil)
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
	if err != nil || aborted {
		return run, err
	}
	s.Scheduler.RunExistingAsync(bot, run, overrides)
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
