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

const (
	defaultRetentionMaxAgeMs = 30 * 24 * 60 * 60 * 1000
	defaultRetentionMaxRuns  = 500
	runLeaseTTLMs            = 30_000
	runLeaseRenewInterval    = 10 * time.Second
)

type SchedulerDeps struct {
	Store    *Store
	Engine   *Engine
	Emit     func(event string, payload any)
	Now      func() int64
	Location *time.Location
}

type batchState struct {
	events []TriggerEvent
	timer  *time.Timer
	gen    uint64
}

type reactiveState struct {
	latest  TriggerEvent
	timer   *time.Timer
	gen     uint64
	firstAt int64
}

// Scheduler coordinates Meso-level execution per Bot (serial, concurrent, batch, reactive),
// circuit breaking, deduplication, persistent triggers, leases, and DLQ quarantine.
type Scheduler struct {
	d SchedulerDeps

	mu               sync.Mutex
	started          bool
	stopped          bool
	ctx              context.Context
	cancel           context.CancelCauseFunc
	wg               sync.WaitGroup
	serialQueue      map[string][]BotRun
	serialBusy       map[string]bool
	concSlots        map[string]chan struct{}
	activeKeys       map[string]map[string]BotRun
	batches          map[string]*batchState
	reactives        map[string]*reactiveState
	failures         map[string]int
	cooldownEnd      map[string]int64
	cancelledRuns    map[string]struct{}
	waitCancels      map[string]context.CancelCauseFunc
	pendingOverrides map[string]map[string]*HITLResolution
	inboxWake        chan struct{}
}

func NewScheduler(d SchedulerDeps) *Scheduler {
	if d.Now == nil {
		d.Now = func() int64 { return time.Now().UnixMilli() }
	}
	if d.Location == nil {
		d.Location = time.Local
	}
	baseCtx, baseCancel := context.WithCancelCause(context.Background())
	return &Scheduler{
		d:                d,
		ctx:              baseCtx,
		cancel:           baseCancel,
		serialQueue:      map[string][]BotRun{},
		serialBusy:       map[string]bool{},
		concSlots:        map[string]chan struct{}{},
		activeKeys:       map[string]map[string]BotRun{},
		batches:          map[string]*batchState{},
		reactives:        map[string]*reactiveState{},
		failures:         map[string]int{},
		cooldownEnd:      map[string]int64{},
		cancelledRuns:    map[string]struct{}{},
		waitCancels:      map[string]context.CancelCauseFunc{},
		pendingOverrides: map[string]map[string]*HITLResolution{},
		inboxWake:        make(chan struct{}, 1),
	}
}

func (s *Scheduler) Start(ctx context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if s.cancel != nil {
		s.cancel(nil)
	}
	s.ctx, s.cancel = context.WithCancelCause(ctx)
	s.started = true
	s.stopped = false
	s.wg.Add(2)
	loopCtx := s.ctx
	s.mu.Unlock()

	_, _ = s.d.Store.PruneHistory(defaultRetentionMaxAgeMs, defaultRetentionMaxRuns)
	go s.scheduleLoop(loopCtx)
	go s.inboxLoop(loopCtx)
}

func (s *Scheduler) scheduleLoop(ctx context.Context) {
	defer s.wg.Done()
	schedTicker := time.NewTicker(30 * time.Second)
	pruneTicker := time.NewTicker(time.Hour)
	defer schedTicker.Stop()
	defer pruneTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-schedTicker.C:
			s.EvalScheduleDue(s.d.Now())
		case <-pruneTicker.C:
			_, _ = s.d.Store.PruneHistory(defaultRetentionMaxAgeMs, defaultRetentionMaxRuns)
		}
	}
}

// ResetBreaker clears failure count and cooldown state for a bot.
func (s *Scheduler) ResetBreaker(botID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	delete(s.failures, botID)
	delete(s.cooldownEnd, botID)
	s.mu.Unlock()
	s.WakeInbox()
}

// Stop signals graceful shutdown via ErrShutdown without cancelling pending/in-flight runs,
// preserves persisted batch/reactive buffers for restart recovery, and waits for workers to exit.
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	if s.cancel != nil {
		s.cancel(ErrShutdown)
	}
	for _, b := range s.batches {
		if b.timer != nil {
			b.timer.Stop()
			b.timer = nil
		}
	}
	for _, r := range s.reactives {
		if r.timer != nil {
			r.timer.Stop()
			r.timer = nil
		}
	}
	// Do NOT mark queued/running runs as cancelled on clean host shutdown (C2).
	clear(s.serialQueue)
	s.mu.Unlock()
	s.wg.Wait()
}

// CleanupBot cancels pending batch/reactive timers and clears per-bot scheduler state on deletion.
func (s *Scheduler) CleanupBot(botID string) {
	s.mu.Lock()
	if b, ok := s.batches[botID]; ok {
		if b.timer != nil {
			b.timer.Stop()
		}
		b.events = nil
		delete(s.batches, botID)
	}
	if r, ok := s.reactives[botID]; ok {
		if r.timer != nil {
			r.timer.Stop()
		}
		delete(s.reactives, botID)
	}
	delete(s.serialQueue, botID)
	delete(s.serialBusy, botID)
	delete(s.concSlots, botID)
	delete(s.activeKeys, botID)
	delete(s.failures, botID)
	delete(s.cooldownEnd, botID)
	s.mu.Unlock()
	_ = s.d.Store.SaveTriggerBuffer("batch:"+botID, "")
	_ = s.d.Store.SaveTriggerBuffer("reactive:"+botID, "")
}

func (s *Scheduler) emit(ev string, payload any) {
	if s.d.Emit != nil {
		s.d.Emit(ev, payload)
	}
}

func (s *Scheduler) activeCtx() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

// Enqueue admits a TriggerEvent according to the Bot's SchedulePolicy.
func (s *Scheduler) Enqueue(ev TriggerEvent) (*BotRun, error) {
	bot, err := s.d.Store.GetBot(ev.BotID)
	if err != nil {
		return nil, err
	}
	if !bot.Enabled {
		return nil, fmt.Errorf("%w: bot %s is disabled", ErrDisabled, bot.ID)
	}
	bot.NormalizeDefaults()

	if ev.HopCount > bot.Budget.MaxHops {
		return nil, fmt.Errorf("%w: hopCount %d > maxHops %d", ErrLoopLimitExceeded, ev.HopCount, bot.Budget.MaxHops)
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil, ErrShutdown
	}
	if cd, ok := s.cooldownEnd[bot.ID]; ok && s.d.Now() < cd {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: bot %s circuit breaker open until %d", ErrCircuitOpen, bot.ID, cd)
	}

	switch bot.SchedulePolicy.Mode {
	case ScheduleBatch:
		return s.enqueueBatchLocked(bot, ev)
	case ScheduleReactive:
		return s.enqueueReactiveLocked(bot, ev)
	case ScheduleConcurrent:
		return s.enqueueConcurrentLocked(bot, ev)
	default:
		return s.enqueueSerialLocked(bot, ev)
	}
}

func (s *Scheduler) newRunFromEvent(bot BotSpec, ev TriggerEvent) (BotRun, error) {
	return s.newRunWithID(uuid.NewString(), bot, ev)
}

func (s *Scheduler) newRunWithID(runID string, bot BotSpec, ev TriggerEvent) (BotRun, error) {
	normPayload, _ := normalizeJSONValue(ev.Payload).(map[string]any)
	snap := &PlaybookSnapshot{
		Playbook:     bot.Playbook,
		Capabilities: bot.Capabilities,
		Budget:       bot.Budget,
	}
	run := BotRun{
		ID:                  runID,
		BotID:               bot.ID,
		Status:              RunQueued,
		TriggerKind:         ev.TriggerKind,
		TriggerPayload:      normPayload,
		CausationID:         ev.CausationID,
		CorrelationID:       nonEmpty(ev.CorrelationID, uuid.NewString()),
		HopCount:            ev.HopCount,
		TaintedFromExternal: ev.TaintedFromExternal || isExternalTrigger(ev.TriggerKind),
		PlaybookSnapshot:    snap,
	}
	return s.d.Store.CreateRun(run)
}

func isExternalTrigger(kind string) bool {
	switch kind {
	case "webhook", "github", "email":
		return true
	default:
		return false
	}
}

func (s *Scheduler) enqueueSerialLocked(bot BotSpec, ev TriggerEvent) (*BotRun, error) {
	s.mu.Unlock()
	run, err := s.newRunFromEvent(bot, ev)
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return &run, ErrShutdown
	}
	s.serialQueue[bot.ID] = append(s.serialQueue[bot.ID], run)
	shouldPump := !s.serialBusy[bot.ID]
	if shouldPump {
		s.serialBusy[bot.ID] = true
		s.wg.Add(1)
	}
	s.mu.Unlock()

	s.emit("bots.runUpdated", run.ToUpdatedEvent())
	if shouldPump {
		go s.pumpSerial(bot.ID)
	}
	return &run, nil
}

// CancelRun marks a queued, semaphore-waiting, retrying, or active run as cancelled.
func (s *Scheduler) CancelRun(runID string) {
	s.mu.Lock()
	s.cancelledRuns[runID] = struct{}{}
	removedFromSerial := false
	for botID, q := range s.serialQueue {
		filtered := q[:0]
		for _, r := range q {
			if r.ID != runID {
				filtered = append(filtered, r)
			} else {
				removedFromSerial = true
			}
		}
		if len(filtered) == 0 {
			delete(s.serialQueue, botID)
		} else {
			s.serialQueue[botID] = filtered
		}
	}
	delete(s.pendingOverrides, runID)
	waitCancel := s.waitCancels[runID]
	if removedFromSerial && waitCancel == nil {
		delete(s.cancelledRuns, runID)
	}
	s.mu.Unlock()
	if waitCancel != nil {
		waitCancel(context.Canceled)
	}
	s.d.Engine.CancelRun(runID)
}

func (s *Scheduler) isRunCancelled(runID string) bool {
	s.mu.Lock()
	_, localCancelled := s.cancelledRuns[runID]
	s.mu.Unlock()
	if localCancelled {
		return true
	}
	if r, err := s.d.Store.GetRun(runID); err == nil && r.Status == RunCancelled {
		return true
	}
	return false
}

func (s *Scheduler) clearRunCancelState(runID string) {
	s.mu.Lock()
	delete(s.cancelledRuns, runID)
	delete(s.waitCancels, runID)
	s.mu.Unlock()
}

func (s *Scheduler) registerWaitCancelLocked(runID string, parent context.Context) (context.Context, context.CancelCauseFunc, bool) {
	if _, cancelled := s.cancelledRuns[runID]; cancelled {
		return nil, nil, false
	}
	if parent == nil {
		parent = context.Background()
	}
	waitCtx, waitCancel := context.WithCancelCause(parent)
	prev := s.waitCancels[runID]
	s.waitCancels[runID] = func(cause error) {
		waitCancel(cause)
		if prev != nil {
			prev(cause)
		}
	}
	return waitCtx, waitCancel, true
}

func (s *Scheduler) isShutdownInterrupted(ctx context.Context, runID string) bool {
	return errors.Is(context.Cause(ctx), ErrShutdown) && !s.isRunCancelled(runID)
}

func (s *Scheduler) enqueueConcurrentLocked(bot BotSpec, ev TriggerEvent) (*BotRun, error) {
	runID := uuid.NewString()
	var dedupeKey string
	if expr := strings.TrimSpace(bot.SchedulePolicy.DedupeKeyExpr); expr != "" {
		env := map[string]any{"trigger": map[string]any{"kind": ev.TriggerKind, "payload": normalizeJSONValue(ev.Payload)}}
		if val, ok := ResolvePath(expr, env); ok && val != nil {
			dedupeKey = fmt.Sprint(val)
		}
		if dedupeKey != "" {
			if existing, exists := s.activeKeys[bot.ID][dedupeKey]; exists {
				s.mu.Unlock()
				return &existing, nil
			}
			if s.activeKeys[bot.ID] == nil {
				s.activeKeys[bot.ID] = map[string]BotRun{}
			}
			s.activeKeys[bot.ID][dedupeKey] = BotRun{ID: runID, BotID: bot.ID, Status: RunQueued}
		}
	}

	sem := s.concSlotForLocked(bot)
	s.mu.Unlock()

	run, err := s.newRunWithID(runID, bot, ev)
	if err != nil {
		s.releaseDedupeKey(bot.ID, dedupeKey, runID)
		return nil, err
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		s.releaseDedupeKey(bot.ID, dedupeKey, runID)
		return &run, ErrShutdown
	}
	waitCtx, waitCancel, ok := s.registerWaitCancelLocked(run.ID, s.ctx)
	if !ok {
		s.mu.Unlock()
		s.releaseDedupeKey(bot.ID, dedupeKey, runID)
		return &run, nil
	}
	if dedupeKey != "" {
		s.activeKeys[bot.ID][dedupeKey] = run
	}
	s.wg.Add(1)
	s.mu.Unlock()

	s.emit("bots.runUpdated", run.ToUpdatedEvent())

	go func() {
		defer s.wg.Done()
		defer s.releaseDedupeKey(bot.ID, dedupeKey, run.ID)
		defer func() { waitCancel(nil); s.clearRunCancelState(run.ID) }()

		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-waitCtx.Done():
			if !s.isShutdownInterrupted(waitCtx, run.ID) && !s.isRunCancelled(run.ID) {
				now := s.d.Now()
				run.Status = RunCancelled
				run.FinishedAt = &now
				run.Error = waitCtx.Err().Error()
				_ = s.d.Store.UpdateRun(run)
			}
			return
		}
		if s.isRunCancelled(run.ID) {
			return
		}
		s.executeWithLeaseAndRetry(waitCtx, bot, run, nil)
	}()
	return &run, nil
}

func (s *Scheduler) concSlotForLocked(bot BotSpec) chan struct{} {
	maxC := bot.SchedulePolicy.MaxConcurrency
	if maxC <= 0 {
		maxC = 3
	}
	sem, ok := s.concSlots[bot.ID]
	if !ok || cap(sem) != maxC {
		sem = make(chan struct{}, maxC)
		s.concSlots[bot.ID] = sem
	}
	return sem
}

func (s *Scheduler) releaseDedupeKey(botID, dedupeKey, runID string) {
	if dedupeKey == "" {
		return
	}
	s.mu.Lock()
	if cur, ok := s.activeKeys[botID][dedupeKey]; ok && cur.ID == runID {
		delete(s.activeKeys[botID], dedupeKey)
	}
	s.mu.Unlock()
}

func (s *Scheduler) persistBatchBuffer(botID string, events []TriggerEvent) {
	if len(events) == 0 {
		_ = s.d.Store.SaveTriggerBuffer("batch:"+botID, "")
		return
	}
	if b, err := json.Marshal(events); err == nil {
		_ = s.d.Store.SaveTriggerBuffer("batch:"+botID, string(b))
	}
}

func (s *Scheduler) persistReactiveBuffer(botID string, st *reactiveState) {
	if st == nil {
		_ = s.d.Store.SaveTriggerBuffer("reactive:"+botID, "")
		return
	}
	if b, err := json.Marshal(struct {
		Latest  TriggerEvent `json:"latest"`
		FirstAt int64        `json:"firstAt"`
	}{Latest: st.latest, FirstAt: st.firstAt}); err == nil {
		_ = s.d.Store.SaveTriggerBuffer("reactive:"+botID, string(b))
	}
}

func (s *Scheduler) enqueueBatchLocked(bot BotSpec, ev TriggerEvent) (*BotRun, error) {
	st := s.batches[bot.ID]
	if st == nil {
		st = &batchState{}
		s.batches[bot.ID] = st
	}
	st.events = append(st.events, ev)
	maxItems := bot.SchedulePolicy.BatchMaxItems
	if maxItems <= 0 {
		maxItems = 20
	}
	if len(st.events) >= maxItems {
		if st.timer != nil {
			st.timer.Stop()
			st.timer = nil
		}
		st.gen++
		events := st.events
		st.events = nil
		s.mu.Unlock()
		s.persistBatchBuffer(bot.ID, nil)
		return s.dispatchBatch(bot, events)
	}
	snapshot := append([]TriggerEvent(nil), st.events...)
	if st.timer == nil {
		st.gen++
		gen := st.gen
		winMs := bot.SchedulePolicy.BatchWindowMs
		if winMs <= 0 {
			winMs = 5000
		}
		st.timer = time.AfterFunc(time.Duration(winMs)*time.Millisecond, func() {
			s.flushBatch(bot.ID, gen)
		})
	}
	s.mu.Unlock()
	s.persistBatchBuffer(bot.ID, snapshot)
	return nil, nil
}

func (s *Scheduler) flushBatch(botID string, gen uint64) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	st := s.batches[botID]
	if st == nil || st.gen != gen || len(st.events) == 0 {
		s.mu.Unlock()
		return
	}
	if cd, ok := s.cooldownEnd[botID]; ok && s.d.Now() < cd {
		st.events = nil
		st.timer = nil
		s.mu.Unlock()
		s.persistBatchBuffer(botID, nil)
		return
	}
	events := st.events
	st.events = nil
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	s.mu.Unlock()
	s.persistBatchBuffer(botID, nil)

	bot, err := s.d.Store.GetBot(botID)
	if err != nil || !bot.Enabled {
		return
	}
	_, _ = s.dispatchBatch(bot, events)
}

func (s *Scheduler) dispatchBatch(bot BotSpec, events []TriggerEvent) (*BotRun, error) {
	items := make([]any, 0, len(events))
	tainted := false
	maxHop := 0
	var causation, correlation string
	for _, ev := range events {
		items = append(items, normalizeJSONValue(ev.Payload))
		if ev.TaintedFromExternal || isExternalTrigger(ev.TriggerKind) {
			tainted = true
		}
		if ev.HopCount > maxHop {
			maxHop = ev.HopCount
		}
		if causation == "" && ev.CausationID != "" {
			causation = ev.CausationID
		}
		if correlation == "" && ev.CorrelationID != "" {
			correlation = ev.CorrelationID
		}
	}
	run, err := s.newRunFromEvent(bot, TriggerEvent{
		BotID:               bot.ID,
		TriggerKind:         "batch",
		Payload:             map[string]any{"items": items, "count": len(items)},
		CausationID:         causation,
		CorrelationID:       correlation,
		HopCount:            maxHop,
		TaintedFromExternal: tainted,
	})
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return &run, ErrShutdown
	}
	s.wg.Add(1)
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Unlock()

	s.emit("bots.runUpdated", run.ToUpdatedEvent())
	go func() {
		defer s.wg.Done()
		s.executeWithLeaseAndRetry(ctx, bot, run, nil)
	}()
	return &run, nil
}

func (s *Scheduler) enqueueReactiveLocked(bot BotSpec, ev TriggerEvent) (*BotRun, error) {
	now := s.d.Now()
	st := s.reactives[bot.ID]
	if st == nil {
		st = &reactiveState{firstAt: now}
		s.reactives[bot.ID] = st
	}
	st.latest = ev
	debounceMs := bot.SchedulePolicy.DebounceMs
	if debounceMs <= 0 {
		debounceMs = 500
	}
	maxWait := debounceMs * 4
	if maxWait < 2000 {
		maxWait = 2000
	}
	snapCopy := *st
	if st.timer != nil && now-st.firstAt >= maxWait {
		s.mu.Unlock()
		s.persistReactiveBuffer(bot.ID, &snapCopy)
		return nil, nil
	}
	if st.timer != nil {
		st.timer.Stop()
	}
	st.gen++
	gen := st.gen
	st.timer = time.AfterFunc(time.Duration(debounceMs)*time.Millisecond, func() {
		s.flushReactive(bot.ID, gen)
	})
	s.mu.Unlock()
	s.persistReactiveBuffer(bot.ID, &snapCopy)
	return nil, nil
}

func (s *Scheduler) flushReactive(botID string, gen uint64) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	st := s.reactives[botID]
	if st == nil || st.gen != gen {
		s.mu.Unlock()
		return
	}
	if cd, ok := s.cooldownEnd[botID]; ok && s.d.Now() < cd {
		delete(s.reactives, botID)
		s.mu.Unlock()
		s.persistReactiveBuffer(botID, nil)
		return
	}
	ev := st.latest
	delete(s.reactives, botID)
	s.mu.Unlock()
	s.persistReactiveBuffer(botID, nil)

	bot, err := s.d.Store.GetBot(botID)
	if err != nil || !bot.Enabled {
		return
	}
	run, err := s.newRunFromEvent(bot, ev)
	if err != nil {
		return
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.wg.Add(1)
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Unlock()

	s.emit("bots.runUpdated", run.ToUpdatedEvent())
	go func() {
		defer s.wg.Done()
		s.executeWithLeaseAndRetry(ctx, bot, run, nil)
	}()
}

func isNonRetryableErr(err error) bool {
	return errors.Is(err, ErrBudgetExceeded) ||
		errors.Is(err, ErrNeverCapability) ||
		errors.Is(err, ErrActionDenied) ||
		errors.Is(err, ErrLoopLimitExceeded) ||
		errors.Is(err, ErrACLDenied) ||
		errors.Is(err, ErrCycleDetected) ||
		errors.Is(err, ErrLeaseLost) ||
		errors.Is(err, ErrShutdown) ||
		errors.Is(err, context.Canceled)
}
