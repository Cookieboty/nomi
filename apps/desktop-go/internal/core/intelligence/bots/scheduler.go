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
}

type reactiveState struct {
	reactiveBuffer
	timer *time.Timer
	gen   uint64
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
	pending := s.recoverRuns()
	s.RecoverBufferedTriggers()
	go s.scheduleLoop(loopCtx)
	go s.inboxLoop(loopCtx, pending)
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
	return s.enqueue(ev, triggerAdmission{})
}

func (s *Scheduler) enqueue(ev TriggerEvent, source triggerAdmission) (*BotRun, error) {
	bot, err := s.d.Store.GetBot(ev.BotID)
	if err != nil {
		return nil, err
	}
	if !bot.Enabled {
		return nil, fmt.Errorf("%w: bot %s is disabled", ErrDisabled, bot.ID)
	}
	bot.NormalizeDefaults()
	if ev.WorkflowID != "" {
		bot, err = bot.SelectWorkflow(ev.WorkflowID)
		if err != nil {
			return nil, err
		}
		// Extra workflows must not share a batch/debounce buffer with the primary DAG.
		if bot.SchedulePolicy.Mode == ScheduleBatch || bot.SchedulePolicy.Mode == ScheduleReactive {
			bot.SchedulePolicy.Mode = ScheduleSerial
		}
	}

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
		return s.enqueueBatchLocked(bot, ev, source)
	case ScheduleReactive:
		return s.enqueueReactiveLocked(bot, ev, source)
	case ScheduleConcurrent:
		return s.enqueueConcurrentLocked(bot, ev, source)
	default:
		return s.enqueueSerialLocked(bot, ev, source)
	}
}

func newQueuedRun(bot BotSpec, ev TriggerEvent) BotRun {
	normPayload, _ := normalizeJSONValue(ev.Payload).(map[string]any)
	snap := &PlaybookSnapshot{
		WorkflowID: ev.WorkflowID, WorkflowName: bot.Name,
		Runtime:      bot.Runtime,
		Playbook:     bot.Playbook,
		Capabilities: bot.Capabilities,
		Budget:       bot.Budget,
	}
	return BotRun{
		WorkflowID: snap.WorkflowID, WorkflowName: snap.WorkflowName,
		ID:                  uuid.NewString(),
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
}

func isExternalTrigger(kind string) bool {
	switch kind {
	case "webhook", "github", "email":
		return true
	default:
		return false
	}
}

func (s *Scheduler) enqueueSerialLocked(bot BotSpec, ev TriggerEvent, source triggerAdmission) (*BotRun, error) {
	run := newQueuedRun(bot, ev)
	admitted, err := s.d.Store.admitTrigger(source, bot.ID, &run, "", "")
	if err != nil || !admitted {
		s.mu.Unlock()
		return nil, err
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

func (s *Scheduler) enqueueConcurrentLocked(bot BotSpec, ev TriggerEvent, source triggerAdmission) (*BotRun, error) {
	var dedupeKey string
	if expr := strings.TrimSpace(bot.SchedulePolicy.DedupeKeyExpr); expr != "" {
		env := map[string]any{"trigger": map[string]any{"kind": ev.TriggerKind, "payload": normalizeJSONValue(ev.Payload)}}
		if val, ok := ResolvePath(expr, env); ok && val != nil {
			dedupeKey = fmt.Sprint(val)
		}
		if ev.WorkflowID != "" {
			dedupeKey = ev.WorkflowID + ":" + dedupeKey
		}
		if existing, exists := s.activeKeys[bot.ID][dedupeKey]; exists {
			_, err := s.d.Store.admitTrigger(source, bot.ID, nil, "", "")
			s.mu.Unlock()
			if err != nil {
				return nil, err
			}
			return &existing, nil
		}
	}

	run := newQueuedRun(bot, ev)
	admitted, err := s.d.Store.admitTrigger(source, bot.ID, &run, "", "")
	if err != nil || !admitted {
		s.mu.Unlock()
		return nil, err
	}
	sem := s.concSlotForLocked(bot)
	waitCtx, waitCancel, ok := s.registerWaitCancelLocked(run.ID, s.ctx)
	if !ok {
		s.mu.Unlock()
		return &run, nil
	}
	if dedupeKey != "" && s.activeKeys[bot.ID] == nil {
		s.activeKeys[bot.ID] = map[string]BotRun{}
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

func (s *Scheduler) enqueueBatchLocked(bot BotSpec, ev TriggerEvent, source triggerAdmission) (*BotRun, error) {
	st := s.batches[bot.ID]
	if st == nil {
		st = &batchState{}
	}
	events := append(st.events, ev)
	if len(events) >= bot.SchedulePolicy.BatchMaxItems {
		run := batchRun(bot, events)
		admitted, err := s.d.Store.admitTrigger(source, bot.ID, &run, "batch:"+bot.ID, "")
		if err != nil || !admitted {
			s.mu.Unlock()
			return nil, err
		}
		if st.timer != nil {
			st.timer.Stop()
		}
		delete(s.batches, bot.ID)
		s.mu.Unlock()
		s.dispatchBufferedRun(bot, run)
		return &run, nil
	}
	data, err := json.Marshal(events)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if admitted, err := s.d.Store.admitTrigger(source, bot.ID, nil, "batch:"+bot.ID, string(data)); err != nil || !admitted {
		s.mu.Unlock()
		return nil, err
	}
	st.events = events
	s.batches[bot.ID] = st
	if st.timer == nil {
		windowMs := bot.SchedulePolicy.BatchWindowMs
		if windowMs <= 0 {
			windowMs = 5000
		}
		st.timer = time.AfterFunc(time.Duration(windowMs)*time.Millisecond, func() {
			s.flushBatch(bot.ID, st)
		})
	}
	s.mu.Unlock()
	return nil, nil
}

func (s *Scheduler) flushBatch(botID string, st *batchState) {
	s.mu.Lock()
	if s.stopped || s.batches[botID] != st {
		s.mu.Unlock()
		return
	}
	bot, err := s.d.Store.GetBot(botID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		st.timer = time.AfterFunc(time.Second, func() { s.flushBatch(botID, st) })
		s.mu.Unlock()
		return
	}
	var run *BotRun
	if cooldown := s.cooldownEnd[botID] - s.d.Now(); bot.Enabled && cooldown > 0 {
		st.timer = time.AfterFunc(time.Duration(cooldown)*time.Millisecond, func() { s.flushBatch(botID, st) })
		s.mu.Unlock()
		return
	}
	if bot.Enabled {
		queued := batchRun(bot, st.events)
		run = &queued
	}
	if _, err := s.d.Store.admitTrigger(triggerAdmission{}, botID, run, "batch:"+botID, ""); err != nil {
		st.timer = time.AfterFunc(time.Second, func() { s.flushBatch(botID, st) })
		s.mu.Unlock()
		return
	}
	delete(s.batches, botID)
	s.mu.Unlock()
	if run != nil {
		s.dispatchBufferedRun(bot, *run)
	}
}

func (s *Scheduler) dispatchBufferedRun(bot BotSpec, run BotRun) {
	s.emit("bots.runUpdated", run.ToUpdatedEvent())
	s.ScheduleExistingRun(bot, run, nil)
}

func batchRun(bot BotSpec, events []TriggerEvent) BotRun {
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
	return newQueuedRun(bot, TriggerEvent{
		BotID:               bot.ID,
		TriggerKind:         "batch",
		Payload:             map[string]any{"items": items, "count": len(items)},
		CausationID:         causation,
		CorrelationID:       correlation,
		HopCount:            maxHop,
		TaintedFromExternal: tainted,
	})
}

type reactiveBuffer struct {
	Latest  TriggerEvent `json:"latest"`
	FirstAt int64        `json:"firstAt"`
}

func (s *Scheduler) enqueueReactiveLocked(bot BotSpec, ev TriggerEvent, source triggerAdmission) (*BotRun, error) {
	now := s.d.Now()
	st := s.reactives[bot.ID]
	if st == nil {
		st = &reactiveState{reactiveBuffer: reactiveBuffer{FirstAt: now}}
	}
	data, err := json.Marshal(reactiveBuffer{Latest: ev, FirstAt: st.FirstAt})
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if admitted, err := s.d.Store.admitTrigger(source, bot.ID, nil, "reactive:"+bot.ID, string(data)); err != nil || !admitted {
		s.mu.Unlock()
		return nil, err
	}
	s.reactives[bot.ID] = st
	st.Latest = ev
	debounceMs := bot.SchedulePolicy.DebounceMs
	if debounceMs <= 0 {
		debounceMs = 500
	}
	maxWait := max(debounceMs*4, 2000)
	if st.timer == nil || now-st.FirstAt < maxWait {
		if st.timer != nil {
			st.timer.Stop()
		}
		s.armReactiveLocked(bot.ID, st, time.Duration(debounceMs)*time.Millisecond)
	}
	s.mu.Unlock()
	return nil, nil
}

func (s *Scheduler) armReactiveLocked(botID string, st *reactiveState, delay time.Duration) {
	st.gen++
	gen := st.gen
	st.timer = time.AfterFunc(delay, func() { s.flushReactive(botID, st, gen) })
}

func (s *Scheduler) flushReactive(botID string, st *reactiveState, gen uint64) {
	s.mu.Lock()
	if s.stopped || s.reactives[botID] != st || st.gen != gen {
		s.mu.Unlock()
		return
	}
	bot, err := s.d.Store.GetBot(botID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		s.armReactiveLocked(botID, st, time.Second)
		s.mu.Unlock()
		return
	}
	var run *BotRun
	if cooldown := s.cooldownEnd[botID] - s.d.Now(); bot.Enabled && cooldown > 0 {
		s.armReactiveLocked(botID, st, time.Duration(cooldown)*time.Millisecond)
		s.mu.Unlock()
		return
	}
	if bot.Enabled {
		queued := newQueuedRun(bot, st.Latest)
		run = &queued
	}
	if _, err := s.d.Store.admitTrigger(triggerAdmission{}, botID, run, "reactive:"+botID, ""); err != nil {
		s.armReactiveLocked(botID, st, time.Second)
		s.mu.Unlock()
		return
	}
	delete(s.reactives, botID)
	s.mu.Unlock()
	if run != nil {
		s.dispatchBufferedRun(bot, *run)
	}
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
