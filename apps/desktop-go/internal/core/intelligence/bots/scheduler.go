package bots

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

type SchedulerDeps struct {
	Store  *Store
	Engine *Engine
	Emit   func(event string, payload any)
	Now    func() int64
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
// circuit breaking, deduplication, and DLQ quarantine.
type Scheduler struct {
	d SchedulerDeps

	mu          sync.Mutex
	started     bool
	stopped     bool
	ctx         context.Context
	cancel      context.CancelFunc
	wg          sync.WaitGroup
	serialQueue map[string][]BotRun
	serialBusy  map[string]bool
	concSlots   map[string]chan struct{}
	activeKeys  map[string]map[string]BotRun
	batches       map[string]*batchState
	reactives     map[string]*reactiveState
	failures      map[string]int
	cooldownEnd   map[string]int64
	lastSchedFire map[string]int64
	cancelledRuns map[string]struct{}
	waitCancels   map[string]context.CancelFunc
}

func NewScheduler(d SchedulerDeps) *Scheduler {
	if d.Now == nil {
		d.Now = func() int64 { return time.Now().UnixMilli() }
	}
	return &Scheduler{
		d:             d,
		serialQueue:   map[string][]BotRun{},
		serialBusy:    map[string]bool{},
		concSlots:     map[string]chan struct{}{},
		activeKeys:    map[string]map[string]BotRun{},
		batches:       map[string]*batchState{},
		reactives:     map[string]*reactiveState{},
		failures:      map[string]int{},
		cooldownEnd:   map[string]int64{},
		lastSchedFire: map[string]int64{},
		cancelledRuns: map[string]struct{}{},
		waitCancels:   map[string]context.CancelFunc{},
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
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.started = true
	s.stopped = false
	s.wg.Add(1)
	loopCtx := s.ctx
	s.mu.Unlock()
	go s.scheduleLoop(loopCtx)
}

func (s *Scheduler) scheduleLoop(ctx context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.EvalScheduleDue(s.d.Now())
		}
	}
}

// EvalScheduleDue checks all enabled bots with schedule triggers and enqueues due runs.
func (s *Scheduler) EvalScheduleDue(nowMs int64) {
	botsList, err := s.d.Store.ListBots()
	if err != nil {
		return
	}
	for _, bot := range botsList {
		if !bot.Enabled {
			continue
		}
		for _, tr := range bot.Triggers {
			if !tr.Enabled || tr.Kind != "schedule" {
				continue
			}
			intervalMs := parseScheduleIntervalMs(tr.Config)
			if intervalMs <= 0 {
				if matchesCronMinute(tr.Config, nowMs) {
					key := bot.ID + ":" + tr.ID
					curMin := nowMs / 60_000
					s.mu.Lock()
					prevMin := s.lastSchedFire[key]
					if prevMin == curMin {
						s.mu.Unlock()
						continue
					}
					s.lastSchedFire[key] = curMin
					s.mu.Unlock()
					_, _ = s.Enqueue(TriggerEvent{
						BotID:       bot.ID,
						TriggerKind: "schedule",
						Payload:     map[string]any{"triggerId": tr.ID, "scheduledAt": nowMs},
					})
				}
				continue
			}
			key := bot.ID + ":" + tr.ID
			s.mu.Lock()
			prev := s.lastSchedFire[key]
			if prev == 0 {
				s.lastSchedFire[key] = nowMs
				s.mu.Unlock()
				continue
			}
			if nowMs-prev < intervalMs {
				s.mu.Unlock()
				continue
			}
			s.lastSchedFire[key] = nowMs
			s.mu.Unlock()
			_, _ = s.Enqueue(TriggerEvent{
				BotID:       bot.ID,
				TriggerKind: "schedule",
				Payload:     map[string]any{"triggerId": tr.ID, "scheduledAt": nowMs},
			})
		}
	}
}

func parseScheduleIntervalMs(cfg map[string]any) int64 {
	if cfg == nil {
		return 0
	}
	if ms, ok := configInt(cfg, "intervalMs"); ok && ms > 0 {
		return int64(ms)
	}
	if mins, ok := configInt(cfg, "everyMinutes"); ok && mins > 0 {
		return int64(mins) * 60_000
	}
	cronStr, _ := cfg["cron"].(string)
	switch strings.TrimSpace(cronStr) {
	case "@hourly":
		return 60 * 60_000
	case "@daily":
		return 24 * 60 * 60_000
	}
	return 0
}

func matchesCronMinute(cfg map[string]any, nowMs int64) bool {
	if cfg == nil {
		return false
	}
	cronStr, _ := cfg["cron"].(string)
	fields := strings.Fields(strings.TrimSpace(cronStr))
	if len(fields) != 5 {
		return false
	}
	tm := time.UnixMilli(nowMs)
	return matchCronField(fields[0], tm.Minute()) && matchCronField(fields[1], tm.Hour())
}

func matchCronField(expr string, val int) bool {
	if expr == "*" {
		return true
	}
	if strings.HasPrefix(expr, "*/") {
		if n, err := strconv.Atoi(strings.TrimPrefix(expr, "*/")); err == nil && n > 0 {
			return val%n == 0
		}
		return false
	}
	n, err := strconv.Atoi(expr)
	return err == nil && n == val
}

// RunExistingAsync dispatches an already-prepared BotRun (e.g. HITL resume, replayFromStep, boot recovery)
// asynchronously on the Scheduler's lifecycle context with DLQ/circuit-breaker protection.
func (s *Scheduler) RunExistingAsync(bot BotSpec, run BotRun, overrides map[string]*HITLResolution) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		if len(overrides) > 0 {
			lastRun, err := s.d.Engine.executeRun(ctx, bot, run, overrides)
			if err == nil {
				s.mu.Lock()
				s.failures[bot.ID] = 0
				delete(s.cooldownEnd, bot.ID)
				s.mu.Unlock()
				return
			}
			if lastRun.Status != RunCancelled && !errors.Is(err, context.Canceled) {
				s.quarantineToDLQ(bot, lastRun, err, 0)
			}
			return
		}
		s.runWithRetryAndDLQ(ctx, bot, run)
	}()
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	if s.cancel != nil {
		s.cancel()
	}
	for _, b := range s.batches {
		if b.timer != nil {
			b.timer.Stop()
		}
	}
	for _, r := range s.reactives {
		if r.timer != nil {
			r.timer.Stop()
		}
	}
	var drained []BotRun
	for k, q := range s.serialQueue {
		drained = append(drained, q...)
		delete(s.serialQueue, k)
	}
	s.mu.Unlock()

	now := s.d.Now()
	for _, r := range drained {
		r.Status = RunCancelled
		r.FinishedAt = &now
		r.Error = "scheduler stopped"
		_ = s.d.Store.UpdateRun(r)
	}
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
// For serial and concurrent modes, it returns the created (or deduplicated) BotRun immediately.
// For batch and reactive modes, it buffers the event and flushes on window/count/debounce.
func (s *Scheduler) Enqueue(ev TriggerEvent) (*BotRun, error) {
	bot, err := s.d.Store.GetBot(ev.BotID)
	if err != nil {
		return nil, err
	}
	if !bot.Enabled {
		return nil, fmt.Errorf("bot %s is disabled", bot.ID)
	}
	bot.NormalizeDefaults()

	if ev.HopCount > bot.Budget.MaxHops {
		return nil, fmt.Errorf("%w: hopCount %d > maxHops %d", ErrLoopLimitExceeded, ev.HopCount, bot.Budget.MaxHops)
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return nil, errors.New("scheduler stopped")
	}
	if cd, ok := s.cooldownEnd[bot.ID]; ok && s.d.Now() < cd {
		s.mu.Unlock()
		return nil, fmt.Errorf("bot %s circuit breaker open until %d", bot.ID, cd)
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
		now := s.d.Now()
		run.Status = RunCancelled
		run.FinishedAt = &now
		run.Error = "scheduler stopped"
		_ = s.d.Store.UpdateRun(run)
		return nil, errors.New("scheduler stopped")
	}
	s.serialQueue[bot.ID] = append(s.serialQueue[bot.ID], run)
	shouldPump := !s.serialBusy[bot.ID]
	if shouldPump {
		s.serialBusy[bot.ID] = true
		s.wg.Add(1)
	}
	s.mu.Unlock()

	s.emit("bots.runUpdated", run)
	if shouldPump {
		go s.pumpSerial(bot.ID)
	}
	return &run, nil
}

// CancelRun marks a queued, semaphore-waiting, retrying, or active run as cancelled.
func (s *Scheduler) CancelRun(runID string) {
	s.mu.Lock()
	s.cancelledRuns[runID] = struct{}{}
	for botID, q := range s.serialQueue {
		filtered := q[:0]
		for _, r := range q {
			if r.ID != runID {
				filtered = append(filtered, r)
			}
		}
		if len(filtered) == 0 {
			delete(s.serialQueue, botID)
		} else {
			s.serialQueue[botID] = filtered
		}
	}
	waitCancel := s.waitCancels[runID]
	s.mu.Unlock()
	if waitCancel != nil {
		waitCancel()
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

func (s *Scheduler) pumpSerial(botID string) {
	defer s.wg.Done()
	ctx := s.activeCtx()
	for {
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		q := s.serialQueue[botID]
		if len(q) == 0 {
			s.serialBusy[botID] = false
			s.mu.Unlock()
			return
		}
		run := q[0]
		s.serialQueue[botID] = q[1:]
		cdEnd := s.cooldownEnd[botID]
		s.mu.Unlock()

		if s.isRunCancelled(run.ID) {
			s.clearRunCancelState(run.ID)
			continue
		}

		bot, err := s.d.Store.GetBot(botID)
		if err != nil || !bot.Enabled || (cdEnd > 0 && s.d.Now() < cdEnd) {
			now := s.d.Now()
			run.Status = RunCancelled
			run.FinishedAt = &now
			if err != nil {
				run.Error = err.Error()
			} else if !bot.Enabled {
				run.Error = "bot disabled before execution"
			} else {
				run.Error = "circuit breaker cooldown active"
			}
			_ = s.d.Store.UpdateRun(run)
			s.emit("bots.runUpdated", run)
			continue
		}
		s.runWithRetryAndDLQ(ctx, bot, run)
	}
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
			// Reserve atomically while holding s.mu to prevent concurrent TOCTOU duplicates.
			s.activeKeys[bot.ID][dedupeKey] = BotRun{ID: runID, BotID: bot.ID, Status: RunQueued}
		}
	}

	sem, ok := s.concSlots[bot.ID]
	if !ok || cap(sem) != bot.SchedulePolicy.MaxConcurrency {
		sem = make(chan struct{}, bot.SchedulePolicy.MaxConcurrency)
		s.concSlots[bot.ID] = sem
	}
	s.mu.Unlock()

	run, err := s.newRunWithID(runID, bot, ev)
	if err != nil {
		if dedupeKey != "" {
			s.mu.Lock()
			if cur, ok := s.activeKeys[bot.ID][dedupeKey]; ok && cur.ID == runID {
				delete(s.activeKeys[bot.ID], dedupeKey)
			}
			s.mu.Unlock()
		}
		return nil, err
	}

	s.mu.Lock()
	if s.stopped {
		if dedupeKey != "" {
			if cur, ok := s.activeKeys[bot.ID][dedupeKey]; ok && cur.ID == runID {
				delete(s.activeKeys[bot.ID], dedupeKey)
			}
		}
		s.mu.Unlock()
		now := s.d.Now()
		run.Status = RunCancelled
		run.FinishedAt = &now
		run.Error = "scheduler stopped"
		_ = s.d.Store.UpdateRun(run)
		return nil, errors.New("scheduler stopped")
	}
	if dedupeKey != "" {
		s.activeKeys[bot.ID][dedupeKey] = run
	}
	s.wg.Add(1)
	s.mu.Unlock()

	s.emit("bots.runUpdated", run)

	go func() {
		defer s.wg.Done()
		if dedupeKey != "" {
			defer func() {
				s.mu.Lock()
				if cur, ok := s.activeKeys[bot.ID][dedupeKey]; ok && cur.ID == run.ID {
					delete(s.activeKeys[bot.ID], dedupeKey)
				}
				s.mu.Unlock()
			}()
		}
		ctx := s.activeCtx()
		waitCtx, waitCancel := context.WithCancel(ctx)
		s.mu.Lock()
		s.waitCancels[run.ID] = waitCancel
		s.mu.Unlock()
		defer func() {
			waitCancel()
			s.clearRunCancelState(run.ID)
		}()

		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-waitCtx.Done():
			if !s.isRunCancelled(run.ID) {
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
		s.runWithRetryAndDLQ(waitCtx, bot, run)
	}()
	return &run, nil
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
		return s.dispatchBatch(bot, events)
	}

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
		return
	}
	events := st.events
	st.events = nil
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	s.mu.Unlock()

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
		now := s.d.Now()
		run.Status = RunCancelled
		run.FinishedAt = &now
		run.Error = "scheduler stopped"
		_ = s.d.Store.UpdateRun(run)
		return nil, errors.New("scheduler stopped")
	}
	s.wg.Add(1)
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Unlock()

	s.emit("bots.runUpdated", run)
	go func() {
		defer s.wg.Done()
		s.runWithRetryAndDLQ(ctx, bot, run)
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
	// If continuous events hit maxWait, let the active timer fire instead of starving forever.
	if st.timer != nil && now-st.firstAt >= maxWait {
		s.mu.Unlock()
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
		return
	}
	ev := st.latest
	delete(s.reactives, botID)
	s.mu.Unlock()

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
		now := s.d.Now()
		run.Status = RunCancelled
		run.FinishedAt = &now
		run.Error = "scheduler stopped"
		_ = s.d.Store.UpdateRun(run)
		return
	}
	s.wg.Add(1)
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Unlock()

	s.emit("bots.runUpdated", run)
	go func() {
		defer s.wg.Done()
		s.runWithRetryAndDLQ(ctx, bot, run)
	}()
}

func isNonRetryableErr(err error) bool {
	return errors.Is(err, ErrBudgetExceeded) ||
		errors.Is(err, ErrNeverCapability) ||
		errors.Is(err, ErrActionDenied) ||
		errors.Is(err, ErrLoopLimitExceeded) ||
		errors.Is(err, ErrACLDenied) ||
		errors.Is(err, ErrCycleDetected) ||
		errors.Is(err, context.Canceled)
}

func (s *Scheduler) runWithRetryAndDLQ(ctx context.Context, bot BotSpec, run BotRun) {
	maxRetries := bot.SchedulePolicy.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	var lastRun BotRun
	var lastErr error
	attempts := 0
	curRun := run

	waitCtx, waitCancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.waitCancels[run.ID] = waitCancel
	s.mu.Unlock()
	defer func() {
		waitCancel()
		s.clearRunCancelState(run.ID)
	}()

	for attempt := 0; attempt <= maxRetries; attempt++ {
		if s.isRunCancelled(run.ID) {
			return
		}
		attempts = attempt
		if attempt > 0 {
			backoff := time.Duration(50*(1<<(attempt-1))) * time.Millisecond
			if backoff > 2*time.Second {
				backoff = 2 * time.Second
			}
			t := time.NewTimer(backoff)
			select {
			case <-waitCtx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			if s.isRunCancelled(run.ID) {
				return
			}
		}
		lastRun, lastErr = s.d.Engine.Execute(waitCtx, bot, curRun)
		if lastErr == nil {
			s.mu.Lock()
			s.failures[bot.ID] = 0
			delete(s.cooldownEnd, bot.ID)
			s.mu.Unlock()
			return
		}
		// Preserve accumulated taint/usage/provenance if retrying with checkpoints.
		curRun = lastRun
		if isNonRetryableErr(lastErr) || ctx.Err() != nil {
			break
		}
	}

	if lastRun.Status == RunCancelled || errors.Is(lastErr, context.Canceled) {
		return
	}
	s.quarantineToDLQ(bot, lastRun, lastErr, attempts)
}

func (s *Scheduler) quarantineToDLQ(bot BotSpec, lastRun BotRun, lastErr error, attempts int) {
	// Quarantine into DLQ with full checkpoints + ledger snapshot + taint provenance.
	cps, _ := s.d.Store.ListCheckpoints(lastRun.ID)
	ledgerSnap, _ := s.d.Store.QueryLedger(bot.ID, "", "", 0)
	var failedNode string
	for _, cp := range cps {
		if cp.Status == StepFailed {
			failedNode = cp.NodeID
			break
		}
	}
	dlq, err := s.d.Store.CreateDLQ(DLQEntry{
		ID:                  uuid.NewString(),
		BotID:               bot.ID,
		RunID:               lastRun.ID,
		FailedNodeID:        failedNode,
		ErrorMessage:        lastErr.Error(),
		TriggerKind:         lastRun.TriggerKind,
		TaintedFromExternal: lastRun.TaintedFromExternal || isExternalTrigger(lastRun.TriggerKind),
		CausationID:         lastRun.CausationID,
		CorrelationID:       lastRun.CorrelationID,
		HopCount:            lastRun.HopCount,
		TriggerPayload:      lastRun.TriggerPayload,
		Checkpoints:         cps,
		LedgerSnapshot:      ledgerSnap,
		RetryCount:          attempts,
		Status:              DLQOpen,
	})
	if err == nil {
		lastRun.Status = RunDeadLettered
		_ = s.d.Store.UpdateRun(lastRun)
		s.emit("bots.dlqChanged", dlq)
		s.emit("bots.runUpdated", lastRun)
	}

	// Circuit breaker evaluation for serial mode (or configured breaker).
	if cb := bot.SchedulePolicy.CircuitBreaker; cb != nil && cb.ConsecutiveFailures > 0 {
		s.mu.Lock()
		s.failures[bot.ID]++
		count := s.failures[bot.ID]
		tripped := count >= cb.ConsecutiveFailures
		if tripped && cb.CooldownMs > 0 {
			s.cooldownEnd[bot.ID] = s.d.Now() + cb.CooldownMs
		}
		s.mu.Unlock()

		if tripped && cb.PauseOnTrip {
			_ = s.d.Store.SetBotEnabled(bot.ID, false)
			s.emit("bots.changed", map[string]any{"botId": bot.ID, "circuitBreakerTripped": true})
		}
	}
}

// ReplayDLQ re-enqueues a dead-lettered run preserving original taint & causal provenance.
func (s *Scheduler) ReplayDLQ(dlqID string, overridePayload map[string]any) (*BotRun, error) {
	entry, err := s.d.Store.GetDLQ(dlqID)
	if err != nil {
		return nil, err
	}
	if entry.Status != DLQOpen {
		return nil, fmt.Errorf("dlq entry %s is already %s", dlqID, entry.Status)
	}
	payload := overridePayload
	if payload == nil && entry.TriggerPayload != nil {
		if m, ok := entry.TriggerPayload.(map[string]any); ok {
			payload = m
		} else {
			payload = map[string]any{"value": entry.TriggerPayload}
		}
	}
	run, err := s.Enqueue(TriggerEvent{
		BotID:               entry.BotID,
		TriggerKind:         nonEmpty(entry.TriggerKind, "dlq_replay"),
		Payload:             payload,
		CausationID:         entry.CausationID,
		CorrelationID:       entry.CorrelationID,
		HopCount:            entry.HopCount,
		TaintedFromExternal: entry.TaintedFromExternal || isExternalTrigger(entry.TriggerKind),
	})
	if err != nil {
		return nil, err
	}
	_ = s.d.Store.UpdateDLQStatus(dlqID, DLQReplayed)
	s.emit("bots.dlqChanged", map[string]any{"id": dlqID, "status": DLQReplayed})
	return run, nil
}
