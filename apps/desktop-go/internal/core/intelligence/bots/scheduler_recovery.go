package bots

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
)

func (s *Scheduler) inboxLoop(ctx context.Context, pending []string) {
	defer s.wg.Done()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		s.PumpTriggerInbox()
		select {
		case <-ctx.Done():
			return
		case <-s.inboxWake:
		case <-ticker.C:
			pending = s.recoverPendingRuns(pending)
		}
	}
}

// WakeInbox signals the trigger inbox pump loop without blocking.
func (s *Scheduler) WakeInbox() {
	if s == nil {
		return
	}
	select {
	case s.inboxWake <- struct{}{}:
	default:
	}
}

// PumpTriggerInbox drains persisted bot_trigger_inbox entries to matching enabled Bots,
// keeping records pending whenever a matching Bot is in circuit-breaker cooldown (C1).
func (s *Scheduler) PumpTriggerInbox() {
	if s == nil || s.d.Store == nil {
		return
	}
	s.mu.Lock()
	stopped := s.stopped
	s.mu.Unlock()
	if stopped {
		return
	}
	items, err := s.d.Store.ListPendingTriggerInbox(200)
	if err != nil || len(items) == 0 {
		return
	}
	botsList, err := s.d.Store.ListBots()
	if err != nil {
		return
	}
	botByID := make(map[string]BotSpec, len(botsList))
	for _, b := range botsList {
		botByID[b.ID] = b
	}

	for _, item := range items {
		var targets []BotSpec
		if item.TargetBotID != "" {
			if bt, ok := botByID[item.TargetBotID]; ok && bt.Enabled && matchesTriggerItem(bt, item) {
				targets = append(targets, bt)
			}
		} else if item.ConnectorID != "" {
			for _, bt := range botsList {
				if bt.Enabled && matchesTriggerItem(bt, item) {
					targets = append(targets, bt)
				}
			}
		}
		if len(targets) == 0 {
			// No matching enabled bot; mark consumed if targeting was explicit or connector exists.
			_ = s.d.Store.MarkTriggerInboxConsumed(item.ID)
			continue
		}

		keepPending := false
		for _, bt := range targets {
			_, enqErr := s.enqueue(TriggerEvent{
				BotID:               bt.ID,
				TriggerKind:         item.TriggerKind,
				Payload:             item.Payload,
				CausationID:         item.CausationID,
				CorrelationID:       item.CorrelationID,
				HopCount:            item.HopCount,
				TaintedFromExternal: item.TaintedFromExternal,
			}, triggerAdmission{inboxID: item.ID})
			if enqErr != nil && !errors.Is(enqErr, ErrLoopLimitExceeded) && !errors.Is(enqErr, ErrDisabled) && !errors.Is(enqErr, ErrNotFound) {
				keepPending = true
			}
		}
		if !keepPending {
			_ = s.d.Store.MarkTriggerInboxConsumed(item.ID)
		}
	}
}

func matchesTriggerItem(bt BotSpec, item TriggerInboxItem) bool {
	watch, _ := item.Payload["watch"].(string)
	for _, tr := range bt.Triggers {
		if !tr.Enabled || tr.Kind != item.TriggerKind {
			continue
		}
		cid, _ := tr.Config["connectorId"].(string)
		if strings.TrimSpace(cid) == "" || strings.TrimSpace(cid) != item.ConnectorID {
			continue
		}
		if tw, _ := tr.Config["watch"].(string); tw != "" && watch != "" && tw != watch {
			continue
		}
		return true
	}
	return false
}

// RecoverBufferedTriggers restores persisted batch/reactive buffers after restart (C2).
func (s *Scheduler) RecoverBufferedTriggers() {
	if s == nil || s.d.Store == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	states, err := s.d.Store.ListTriggerBuffers("")
	if err != nil {
		return
	}
	for _, st := range states {
		mode, botID, _ := strings.Cut(st.Key, ":")
		bot, err := s.d.Store.GetBot(botID)
		if err != nil || !bot.Enabled {
			continue
		}
		switch mode {
		case "batch":
			var events []TriggerEvent
			if s.batches[botID] == nil && json.Unmarshal([]byte(st.BufferJSON), &events) == nil && len(events) > 0 {
				restored := &batchState{events: events}
				s.batches[botID] = restored
				restored.timer = time.AfterFunc(0, func() { s.flushBatch(botID, restored) })
			}
		case "reactive":
			var buffer reactiveBuffer
			if s.reactives[botID] == nil && json.Unmarshal([]byte(st.BufferJSON), &buffer) == nil && buffer.Latest.TriggerKind != "" {
				restored := &reactiveState{reactiveBuffer: buffer}
				s.reactives[botID] = restored
				s.armReactiveLocked(botID, restored, 0)
			}
		}
	}
}

// recoverRuns takes a startup snapshot. Only runs held by a previous lease
// are polled later, keeping live scheduler queues out of the recovery scan.
func (s *Scheduler) recoverRuns() []string {
	var pending []string
	for _, status := range []string{RunRunning, RunQueued} {
		runs, err := s.d.Store.ListRunsByStatus(status)
		if err != nil {
			continue
		}
		for _, run := range runs {
			if !s.recoverRun(run) {
				pending = append(pending, run.ID)
			}
		}
	}
	return pending
}

func (s *Scheduler) recoverPendingRuns(pending []string) []string {
	remaining := pending[:0]
	for _, id := range pending {
		run, err := s.d.Store.GetRun(id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil || !s.recoverRun(run) {
			remaining = append(remaining, id)
		}
	}
	return remaining
}

func (s *Scheduler) recoverRun(run BotRun) bool {
	if run.Status != RunRunning && run.Status != RunQueued {
		return true
	}
	if run.LeaseOwner != "" && run.LeaseExpires > s.d.Now() {
		return false
	}
	bot, err := s.d.Store.GetBot(run.BotID)
	if err != nil {
		return errors.Is(err, ErrNotFound)
	}
	if bot.Enabled {
		decisions, err := s.d.Store.pendingDecisions(run.ID)
		if err != nil {
			return false
		}
		s.ScheduleExistingRun(bot, run, decisions)
	}
	return true
}

// RunExistingAsync dispatches an already-prepared BotRun through ScheduleExistingRun.
func (s *Scheduler) RunExistingAsync(bot BotSpec, run BotRun, overrides map[string]*HITLResolution) {
	s.ScheduleExistingRun(bot, run, overrides)
}

// ScheduleExistingRun routes recovery, HITL resume, and replay runs through the Scheduler's
// serial queue or concurrent semaphore slots so concurrency limits are always respected (C3).
func (s *Scheduler) ScheduleExistingRun(bot BotSpec, run BotRun, overrides map[string]*HITLResolution) {
	bot.NormalizeDefaults()
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	if bot.SchedulePolicy.Mode == ScheduleSerial {
		if len(overrides) > 0 {
			s.pendingOverrides[run.ID] = overrides
		}
		s.serialQueue[bot.ID] = append(s.serialQueue[bot.ID], run)
		shouldPump := !s.serialBusy[bot.ID]
		if shouldPump {
			s.serialBusy[bot.ID] = true
			s.wg.Add(1)
		}
		s.mu.Unlock()
		if shouldPump {
			go s.pumpSerial(bot.ID)
		}
		return
	}

	sem := s.concSlotForLocked(bot)
	waitCtx, waitCancel, ok := s.registerWaitCancelLocked(run.ID, s.ctx)
	if !ok {
		s.mu.Unlock()
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		defer func() { waitCancel(nil); s.clearRunCancelState(run.ID) }()
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		case <-waitCtx.Done():
			return
		}
		if s.isRunCancelled(run.ID) {
			return
		}
		s.executeWithLeaseAndRetry(waitCtx, bot, run, overrides)
	}()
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
		overrides := s.pendingOverrides[run.ID]
		delete(s.pendingOverrides, run.ID)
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
			s.emit("bots.runUpdated", run.ToUpdatedEvent())
			continue
		}

		s.mu.Lock()
		waitCtx, waitCancel, ok := s.registerWaitCancelLocked(run.ID, ctx)
		s.mu.Unlock()
		if !ok {
			s.clearRunCancelState(run.ID)
			continue
		}
		s.executeWithLeaseAndRetry(waitCtx, bot, run, overrides)
		waitCancel(nil)
		s.clearRunCancelState(run.ID)
	}
}

func (s *Scheduler) executeWithLeaseAndRetry(ctx context.Context, bot BotSpec, run BotRun, overrides map[string]*HITLResolution) {
	leaseOwner := uuid.NewString()
	claimed, err := s.d.Store.ClaimRunLease(run.ID, leaseOwner, runLeaseTTLMs)
	if err != nil || !claimed {
		return
	}
	run.LeaseOwner = leaseOwner
	defer s.d.Store.ReleaseRunLease(run.ID, leaseOwner)

	leaseCtx, leaseCancel := context.WithCancelCause(ctx)
	defer leaseCancel(nil)
	doneCh := make(chan struct{})
	defer close(doneCh)
	go func() {
		t := time.NewTicker(runLeaseRenewInterval)
		defer t.Stop()
		for {
			select {
			case <-doneCh:
				return
			case <-leaseCtx.Done():
				return
			case <-t.C:
				if rerr := s.d.Store.RenewRunLease(run.ID, leaseOwner, runLeaseTTLMs); errors.Is(rerr, ErrLeaseLost) {
					leaseCancel(ErrLeaseLost)
					return
				}
			}
		}
	}()

	if len(overrides) > 0 {
		lastRun, execErr := s.d.Engine.executeRun(leaseCtx, bot, run, overrides)
		if execErr == nil {
			s.ResetBreaker(bot.ID)
			return
		}
		if s.isShutdownInterrupted(leaseCtx, run.ID) || errors.Is(execErr, ErrShutdown) || s.isRunCancelled(run.ID) || lastRun.Status == RunCancelled {
			return
		}
		s.quarantineToDLQ(bot, lastRun, execErr, 0)
		return
	}

	s.runWithRetryAndDLQ(leaseCtx, bot, run)
}

func isTransientBotExecErr(err error) bool {
	if err == nil || isNonRetryableErr(err) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"429", "502", "503", "504", "529",
		"rate limit", "overloaded", "temporarily unavailable",
		"bad gateway", "service unavailable", "gateway timeout",
		"connection reset", "broken pipe", "unexpected eof",
		"tls handshake timeout", "timeout awaiting response headers",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func (s *Scheduler) runWithRetryAndDLQ(ctx context.Context, bot BotSpec, run BotRun) {
	maxRetries := bot.SchedulePolicy.MaxRetries
	if maxRetries < 0 {
		maxRetries = 0
	}
	effectiveMax := maxRetries
	if run.TriggerKind == "manual" && !run.TaintedFromExternal && effectiveMax < 2 {
		effectiveMax = 2
	}
	var lastRun BotRun
	var lastErr error
	attempts := 0
	curRun := run

	s.mu.Lock()
	waitCtx, waitCancel, ok := s.registerWaitCancelLocked(run.ID, ctx)
	s.mu.Unlock()
	if !ok {
		return
	}
	defer func() { waitCancel(nil); s.clearRunCancelState(run.ID) }()

	for attempt := 0; attempt <= effectiveMax; attempt++ {
		if s.isRunCancelled(run.ID) || s.isShutdownInterrupted(waitCtx, run.ID) {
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
			if s.isRunCancelled(run.ID) || s.isShutdownInterrupted(waitCtx, run.ID) {
				return
			}
		}
		lastRun, lastErr = s.d.Engine.Execute(waitCtx, bot, curRun)
		if lastErr == nil {
			s.ResetBreaker(bot.ID)
			return
		}
		curRun = lastRun
		if isNonRetryableErr(lastErr) || waitCtx.Err() != nil || s.isRunCancelled(run.ID) {
			break
		}
		if attempt >= maxRetries && !isTransientBotExecErr(lastErr) {
			break
		}
	}

	if lastRun.Status == RunCancelled || s.isShutdownInterrupted(waitCtx, run.ID) || errors.Is(lastErr, ErrShutdown) || s.isRunCancelled(run.ID) || errors.Is(lastErr, context.Canceled) {
		return
	}
	s.quarantineToDLQ(bot, lastRun, lastErr, attempts)
}
