package bots

import (
	"errors"
	"fmt"
	"sort"

	"github.com/google/uuid"
)

func (s *Scheduler) quarantineToDLQ(bot BotSpec, lastRun BotRun, lastErr error, attempts int) {
	if s.isRunCancelled(lastRun.ID) {
		return
	}
	// A6: Store checkpoints + affected entity keys instead of cloning full bot_ledger snapshots.
	cps, _ := s.d.Store.ListCheckpoints(lastRun.ID)
	var failedNode string
	affectedSet := map[string]struct{}{}
	for _, cp := range cps {
		if cp.Status == StepFailed && failedNode == "" {
			failedNode = cp.NodeID
		}
		if m, ok := cp.Output.(map[string]any); ok {
			if ek, _ := m["entityKey"].(string); ek != "" {
				affectedSet[ek] = struct{}{}
			}
		}
		if m, ok := cp.Input.(map[string]any); ok {
			if ek, _ := m["entityKey"].(string); ek != "" {
				affectedSet[ek] = struct{}{}
			}
		}
	}
	affectedKeys := make([]string, 0, len(affectedSet))
	for k := range affectedSet {
		affectedKeys = append(affectedKeys, k)
	}
	sort.Strings(affectedKeys)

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
		AffectedEntityKeys:  affectedKeys,
		RetryCount:          attempts,
		Status:              DLQOpen,
	})
	if err == nil {
		lastRun.Status = RunDeadLettered
		_ = s.d.Store.UpdateRun(lastRun)
		s.emit("bots.dlqChanged", map[string]any{"id": dlq.ID, "botId": dlq.BotID, "status": dlq.Status})
		s.emit("bots.runUpdated", lastRun.ToUpdatedEvent())
	}

	if lastRun.TriggerKind != "manual" {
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
}

// ReplayDLQ re-enqueues a dead-lettered run through the scheduler respecting policy & provenance.
func (s *Scheduler) ReplayDLQ(dlqID string, overridePayload map[string]any) (*BotRun, error) {
	entry, err := s.d.Store.GetDLQ(dlqID)
	if err != nil {
		return nil, err
	}
	if entry.Status != DLQOpen {
		return nil, fmt.Errorf("%w: dlq entry %s is already %s", ErrValidation, dlqID, entry.Status)
	}
	payload := overridePayload
	if payload == nil && entry.TriggerPayload != nil {
		if m, ok := entry.TriggerPayload.(map[string]any); ok {
			payload = m
		} else {
			payload = map[string]any{"value": entry.TriggerPayload}
		}
	}
	original, err := s.d.Store.GetRun(entry.RunID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if err != nil {
		if bot, loadErr := s.d.Store.GetBot(entry.BotID); loadErr != nil || len(bot.Workflows) > 0 {
			return nil, err
		}
	}
	run, err := s.Enqueue(TriggerEvent{
		WorkflowID:          original.WorkflowID,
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
