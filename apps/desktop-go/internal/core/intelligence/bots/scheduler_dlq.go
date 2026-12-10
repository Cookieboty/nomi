package bots

import (
	"fmt"

	"github.com/google/uuid"
)

func (s *Scheduler) quarantineToDLQ(bot BotSpec, lastRun BotRun, lastErr error, attempts int) {
	if s.isRunCancelled(lastRun.ID) {
		return
	}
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
	if s.isRunCancelled(lastRun.ID) {
		return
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
