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
// self-echo suppression, hopLimit bounds, cycle detection, and taint propagation.
type EventBus struct {
	store     *Store
	scheduler *Scheduler
	emit      func(event string, payload any)

	mu        sync.Mutex
	seen      map[string]map[string]bool
	seenOrder []string
}

func NewEventBus(store *Store, scheduler *Scheduler, emit func(event string, payload any)) *EventBus {
	return &EventBus{
		store:     store,
		scheduler: scheduler,
		emit:      emit,
		seen:      map[string]map[string]bool{},
	}
}

func (eb *EventBus) recordEdge(causationID, visitKey string) bool {
	if causationID == "" {
		return true
	}
	eb.mu.Lock()
	defer eb.mu.Unlock()
	set, ok := eb.seen[causationID]
	if !ok {
		if len(eb.seenOrder) >= maxCausationCache {
			evict := eb.seenOrder[0]
			eb.seenOrder = eb.seenOrder[1:]
			delete(eb.seen, evict)
		}
		set = map[string]bool{}
		eb.seen[causationID] = set
		eb.seenOrder = append(eb.seenOrder, causationID)
	}
	if set[visitKey] {
		return false
	}
	set[visitKey] = true
	return true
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
				continue
			}
			visitKey := fmt.Sprintf("bb:%s:%s:%s", bot.ID, ev.BoardID, ev.Key)
			if !eb.recordEdge(ev.CausationID, visitKey) {
				eb.emitGuard("cycle", map[string]any{
					"botId":       bot.ID,
					"boardId":     ev.BoardID,
					"key":         ev.Key,
					"causationId": ev.CausationID,
				})
				continue
			}
			_, _ = eb.scheduler.Enqueue(TriggerEvent{
				BotID:       bot.ID,
				TriggerKind: "blackboard_watch",
				Payload: map[string]any{
					"eventType":   ev.EventType,
					"boardId":     ev.BoardID,
					"key":         ev.Key,
					"entry":       ev.Entry,
					"authorBotId": ev.AuthorBotID,
					"authorType":  ev.AuthorType,
				},
				CausationID:         ev.CausationID,
				HopCount:            ev.HopCount,
				TaintedFromExternal: ev.Tainted,
			})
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
		visitKey := fmt.Sprintf("ev:%s->%s:%s", req.SourceBotID, req.TargetBotID, req.EventName)
		if !eb.recordEdge(req.CausationID, visitKey) {
			eb.emitGuard("cycle", map[string]any{
				"sourceBotId": req.SourceBotID,
				"targetBotId": req.TargetBotID,
				"eventName":   req.EventName,
				"causationId": req.CausationID,
			})
			return fmt.Errorf("%w: %s", ErrCycleDetected, visitKey)
		}
		_, err := eb.scheduler.Enqueue(TriggerEvent{
			BotID:               req.TargetBotID,
			TriggerKind:         "bot_event",
			Payload:             map[string]any{"eventName": req.EventName, "sourceBotId": req.SourceBotID, "data": req.Payload},
			CausationID:         req.CausationID,
			CorrelationID:       req.CorrelationID,
			HopCount:            req.HopCount,
			TaintedFromExternal: req.Tainted,
		})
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
				continue
			}
			visitKey := fmt.Sprintf("ev:%s->%s:%s", req.SourceBotID, bot.ID, req.EventName)
			if !eb.recordEdge(req.CausationID, visitKey) {
				eb.emitGuard("cycle", map[string]any{"visitKey": visitKey})
				continue
			}
			_, _ = eb.scheduler.Enqueue(TriggerEvent{
				BotID:               bot.ID,
				TriggerKind:         "bot_event",
				Payload:             map[string]any{"eventName": req.EventName, "sourceBotId": req.SourceBotID, "data": req.Payload},
				CausationID:         req.CausationID,
				CorrelationID:       req.CorrelationID,
				HopCount:            req.HopCount,
				TaintedFromExternal: req.Tainted,
			})
			break
		}
	}
	return nil
}
