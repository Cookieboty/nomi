package bots

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
)

const maxCausationCache = 512

// EventBus routes Blackboard mutations and typed Bot events while enforcing
// self-echo suppression, hopLimit bounds, causal cycle detection, and taint propagation.
type EventBus struct {
	store     *Store
	scheduler *Scheduler
	emit      func(event string, payload any)

	mu        sync.Mutex
	ancestors map[string]map[string]map[string]bool // causationID -> botID -> set of ancestor bots
	seenOrder []string
}

func NewEventBus(store *Store, scheduler *Scheduler, emit func(event string, payload any)) *EventBus {
	return &EventBus{
		store:     store,
		scheduler: scheduler,
		emit:      emit,
		ancestors: map[string]map[string]map[string]bool{},
	}
}

func (eb *EventBus) ensureCausationLocked(causationID string) map[string]map[string]bool {
	m, ok := eb.ancestors[causationID]
	if !ok {
		if len(eb.seenOrder) >= maxCausationCache {
			evict := eb.seenOrder[0]
			eb.seenOrder = eb.seenOrder[1:]
			delete(eb.ancestors, evict)
		}
		m = map[string]map[string]bool{}
		eb.ancestors[causationID] = m
		eb.seenOrder = append(eb.seenOrder, causationID)
	}
	return m
}

func (eb *EventBus) wouldCauseCycle(causationID, srcBot, dstBot string) bool {
	if causationID == "" || srcBot == "" || dstBot == "" {
		return false
	}
	eb.mu.Lock()
	defer eb.mu.Unlock()
	m := eb.ancestors[causationID]
	if m == nil {
		return false
	}
	return m[srcBot][dstBot]
}

func (eb *EventBus) recordCausalTransition(causationID, srcBot, dstBot string) {
	if causationID == "" || dstBot == "" {
		return
	}
	eb.mu.Lock()
	defer eb.mu.Unlock()
	m := eb.ensureCausationLocked(causationID)
	dstAnc := m[dstBot]
	if dstAnc == nil {
		dstAnc = map[string]bool{}
		m[dstBot] = dstAnc
	}
	if srcBot != "" {
		dstAnc[srcBot] = true
		for anc := range m[srcBot] {
			dstAnc[anc] = true
		}
	}
}

func (eb *EventBus) emitGuard(kind string, detail map[string]any) {
	if eb.emit != nil {
		eb.emit("bots.loopPrevented", map[string]any{
			"kind":   kind,
			"detail": detail,
		})
	}
}

// HandleBlackboardEvent evaluates all enabled bots with matching blackboard_watch triggers.
func (eb *EventBus) HandleBlackboardEvent(ev BlackboardEvent) {
	board, berr := eb.store.GetBlackboard(ev.BoardID)
	if berr != nil {
		return
	}
	botsList, err := eb.store.ListBots()
	if err != nil {
		return
	}
	for _, bot := range botsList {
		if !bot.Enabled {
			continue
		}
		if !canAccess(board.ACL.Readers, bot.ID) {
			continue
		}
		bot.NormalizeDefaults()
		for _, tr := range bot.Triggers {
			if !tr.Enabled || tr.Kind != "blackboard_watch" {
				continue
			}
			if !matchBlackboardTrigger(tr.Config, ev, bot.ID) {
				continue
			}
			if ev.HopCount > bot.Budget.MaxHops {
				eb.emitGuard("hop_limit", map[string]any{
					"botId":   bot.ID,
					"boardId": ev.BoardID,
					"key":     ev.Key,
					"hop":     ev.HopCount,
					"maxHops": bot.Budget.MaxHops,
				})
				break
			}
			if ev.AuthorType == "bot" && eb.wouldCauseCycle(ev.CausationID, ev.AuthorBotID, bot.ID) {
				eb.emitGuard("cycle", map[string]any{
					"botId":       bot.ID,
					"sourceBotId": ev.AuthorBotID,
					"boardId":     ev.BoardID,
					"key":         ev.Key,
					"causationId": ev.CausationID,
				})
				break
			}
			normEntry := normalizeJSONValue(ev.Entry)
			_, enqErr := eb.scheduler.Enqueue(TriggerEvent{
				BotID:       bot.ID,
				TriggerKind: "blackboard_watch",
				Payload: map[string]any{
					"eventType":   ev.EventType,
					"boardId":     ev.BoardID,
					"key":         ev.Key,
					"entry":       normEntry,
					"authorBotId": ev.AuthorBotID,
					"authorType":  ev.AuthorType,
				},
				CausationID:         ev.CausationID,
				HopCount:            ev.HopCount,
				TaintedFromExternal: ev.Tainted,
			})
			if enqErr == nil && ev.AuthorType == "bot" {
				eb.recordCausalTransition(ev.CausationID, ev.AuthorBotID, bot.ID)
			}
			break
		}
	}
}

func matchBlackboardTrigger(cfg map[string]any, ev BlackboardEvent, subscriberBotID string) bool {
	if cfg == nil {
		return false
	}
	boardID, _ := cfg["boardId"].(string)
	if strings.TrimSpace(boardID) == "" || boardID != ev.BoardID {
		return false
	}
	allowSelf, _ := cfg["allowSelfEcho"].(bool)
	if !allowSelf && ev.AuthorType == "bot" && ev.AuthorBotID == subscriberBotID {
		return false
	}
	if prefix, _ := cfg["keyPrefix"].(string); prefix != "" && !strings.HasPrefix(ev.Key, prefix) {
		return false
	}
	if pattern, _ := cfg["keyGlob"].(string); pattern != "" {
		if matched, _ := path.Match(pattern, ev.Key); !matched {
			return false
		}
	}
	if rawEvs, ok := cfg["events"].([]any); ok && len(rawEvs) > 0 {
		var list []string
		for _, x := range rawEvs {
			list = append(list, fmt.Sprint(x))
		}
		if !slices.Contains(list, ev.EventType) {
			return false
		}
	}
	if filterExpr, _ := cfg["filterExpr"].(string); strings.TrimSpace(filterExpr) != "" {
		ok, err := EvalCondition(filterExpr, map[string]any{
			"key":   ev.Key,
			"kind":  ev.Entry.Kind,
			"entry": ev.Entry.Value,
		})
		if err != nil || !ok {
			return false
		}
	}
	return true
}

// Emit implements Engine's EventEmitter for NodeEmitEvent.
func (eb *EventBus) Emit(_ context.Context, req EmitEventRequest) error {
	if req.TargetBotID != "" {
		if req.TargetBotID == req.SourceBotID {
			eb.emitGuard("self_loop", map[string]any{"botId": req.SourceBotID, "event": req.EventName})
			return fmt.Errorf("%w: bot %s cannot emit directly to itself", ErrCycleDetected, req.SourceBotID)
		}
		targetBot, err := eb.store.GetBot(req.TargetBotID)
		if err != nil {
			return err
		}
		if !targetBot.Enabled {
			return fmt.Errorf("target bot %s is disabled", targetBot.ID)
		}
		targetBot.NormalizeDefaults()
		matchedTrigger := false
		for _, tr := range targetBot.Triggers {
			if !tr.Enabled || tr.Kind != "bot_event" {
				continue
			}
			evName, _ := tr.Config["eventName"].(string)
			srcFilter, _ := tr.Config["sourceBotId"].(string)
			if evName != "" && evName != req.EventName {
				continue
			}
			if srcFilter != "" && srcFilter != req.SourceBotID {
				continue
			}
			matchedTrigger = true
			break
		}
		if !matchedTrigger {
			return fmt.Errorf("%w: target bot %s has no matching bot_event trigger for %q", ErrActionDenied, req.TargetBotID, req.EventName)
		}
		if req.HopCount > targetBot.Budget.MaxHops {
			eb.emitGuard("hop_limit", map[string]any{
				"botId":     targetBot.ID,
				"eventName": req.EventName,
				"hopCount":  req.HopCount,
				"maxHops":   targetBot.Budget.MaxHops,
			})
			return fmt.Errorf("%w: hopCount %d > maxHops %d", ErrLoopLimitExceeded, req.HopCount, targetBot.Budget.MaxHops)
		}
		if eb.wouldCauseCycle(req.CausationID, req.SourceBotID, req.TargetBotID) {
			eb.emitGuard("cycle", map[string]any{
				"sourceBotId": req.SourceBotID,
				"targetBotId": req.TargetBotID,
				"eventName":   req.EventName,
				"causationId": req.CausationID,
			})
			return fmt.Errorf("%w: %s->%s", ErrCycleDetected, req.SourceBotID, req.TargetBotID)
		}
		_, err = eb.scheduler.Enqueue(TriggerEvent{
			BotID:               req.TargetBotID,
			TriggerKind:         "bot_event",
			Payload:             map[string]any{"eventName": req.EventName, "sourceBotId": req.SourceBotID, "data": req.Payload},
			CausationID:         req.CausationID,
			CorrelationID:       req.CorrelationID,
			HopCount:            req.HopCount,
			TaintedFromExternal: req.Tainted,
		})
		if err == nil {
			eb.recordCausalTransition(req.CausationID, req.SourceBotID, req.TargetBotID)
		}
		return err
	}

	botsList, err := eb.store.ListBots()
	if err != nil {
		return err
	}
	for _, bot := range botsList {
		if !bot.Enabled || bot.ID == req.SourceBotID {
			continue
		}
		bot.NormalizeDefaults()
		for _, tr := range bot.Triggers {
			if !tr.Enabled || tr.Kind != "bot_event" {
				continue
			}
			evName, _ := tr.Config["eventName"].(string)
			srcFilter, _ := tr.Config["sourceBotId"].(string)
			if evName != "" && evName != req.EventName {
				continue
			}
			if srcFilter != "" && srcFilter != req.SourceBotID {
				continue
			}
			if req.HopCount > bot.Budget.MaxHops {
				eb.emitGuard("hop_limit", map[string]any{
					"botId":     bot.ID,
					"eventName": req.EventName,
					"hopCount":  req.HopCount,
					"maxHops":   bot.Budget.MaxHops,
				})
				break
			}
			if eb.wouldCauseCycle(req.CausationID, req.SourceBotID, bot.ID) {
				eb.emitGuard("cycle", map[string]any{
					"sourceBotId": req.SourceBotID,
					"targetBotId": bot.ID,
					"eventName":   req.EventName,
					"causationId": req.CausationID,
				})
				break
			}
			_, enqErr := eb.scheduler.Enqueue(TriggerEvent{
				BotID:               bot.ID,
				TriggerKind:         "bot_event",
				Payload:             map[string]any{"eventName": req.EventName, "sourceBotId": req.SourceBotID, "data": req.Payload},
				CausationID:         req.CausationID,
				CorrelationID:       req.CorrelationID,
				HopCount:            req.HopCount,
				TaintedFromExternal: req.Tainted,
			})
			if enqErr == nil {
				eb.recordCausalTransition(req.CausationID, req.SourceBotID, bot.ID)
			}
			break
		}
	}
	return nil
}
