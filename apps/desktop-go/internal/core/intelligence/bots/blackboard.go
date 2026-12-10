package bots

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"
)

type BlackboardService struct {
	store *Store
	emit  func(event string, payload any)

	mu        sync.RWMutex
	listeners []func(BlackboardEvent)
}

func NewBlackboardService(store *Store, emit func(event string, payload any)) *BlackboardService {
	return &BlackboardService{store: store, emit: emit}
}

func (b *BlackboardService) OnEvent(fn func(BlackboardEvent)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.listeners = append(b.listeners, fn)
}

func (b *BlackboardService) notify(ev BlackboardEvent) {
	if b.emit != nil {
		b.emit("blackboards.changed", ev)
	}
	b.mu.RLock()
	fns := append([]func(BlackboardEvent){}, b.listeners...)
	b.mu.RUnlock()
	for _, fn := range fns {
		if fn != nil {
			func() {
				defer func() { _ = recover() }()
				fn(ev)
			}()
		}
	}
}

func canAccess(list []string, botID string) bool {
	if strings.TrimSpace(botID) == "" || len(list) == 0 {
		return false
	}
	return slices.Contains(list, "*") || slices.Contains(list, botID)
}

func (b *BlackboardService) CreateBoard(board Blackboard) (Blackboard, error) {
	if board.ID == "" {
		board.ID = uuid.NewString()
	}
	saved, err := b.store.UpsertBlackboard(board)
	if err == nil && b.emit != nil {
		b.emit("blackboards.changed", map[string]any{"board": saved})
	}
	return saved, err
}

func (b *BlackboardService) UpdateBoard(board Blackboard) (Blackboard, error) {
	if _, err := b.store.GetBlackboard(board.ID); err != nil {
		return Blackboard{}, err
	}
	saved, err := b.store.UpsertBlackboard(board)
	if err == nil && b.emit != nil {
		b.emit("blackboards.changed", map[string]any{"board": saved})
	}
	return saved, err
}

func (b *BlackboardService) GetBoard(id string) (Blackboard, error) { return b.store.GetBlackboard(id) }
func (b *BlackboardService) ListBoards() ([]Blackboard, error)      { return b.store.ListBlackboards() }

func (b *BlackboardService) DeleteBoard(id string) error {
	err := b.store.DeleteBlackboard(id)
	if err == nil && b.emit != nil {
		b.emit("blackboards.changed", map[string]any{"deletedBoardId": id})
	}
	return err
}

func (b *BlackboardService) ListEntries(boardID, prefix, kind string, limit int) ([]BlackboardEntry, error) {
	return b.store.ListBlackboardEntries(boardID, prefix, kind, limit)
}

func (b *BlackboardService) ListRevisions(boardID, key string, limit int) ([]BlackboardRevision, error) {
	return b.store.ListBlackboardRevisions(boardID, key, limit)
}

func (b *BlackboardService) ListLeases(boardID string) ([]BlackboardLease, error) {
	return b.store.ListBlackboardLeases(boardID)
}

// PutManual allows a user (Human-in-the-Blackboard) to insert/update an entry, resetting hopCount=0.
func (b *BlackboardService) PutManual(entry BlackboardEntry, expectedVersion *int, reason string) (BlackboardEntry, error) {
	if _, err := b.store.GetBlackboard(entry.BoardID); err != nil {
		return BlackboardEntry{}, err
	}
	entry.AuthorBotID = ""
	entry.AuthorRunID = ""
	entry.HopCount = 0
	if entry.CausationID == "" {
		entry.CausationID = uuid.NewString()
	}
	saved, isCreated, err := b.store.PutBlackboardEntry(entry, expectedVersion, "user", "user", reason)
	if err != nil {
		return BlackboardEntry{}, err
	}
	evType := "updated"
	if isCreated {
		evType = "created"
	}
	b.notify(BlackboardEvent{
		EventType:   evType,
		BoardID:     saved.BoardID,
		Key:         saved.Key,
		Entry:       saved,
		AuthorType:  "user",
		CausationID: saved.CausationID,
		HopCount:    0,
		Tainted:     saved.Tainted,
	})
	return saved, nil
}

func (b *BlackboardService) DeleteEntry(boardID, key string) error {
	if strings.TrimSpace(key) == "" {
		return fmt.Errorf("blackboard entry key required")
	}
	if _, err := b.store.GetBlackboard(boardID); err != nil {
		return err
	}
	if err := b.store.DeleteBlackboardEntryWithActor(boardID, key, "user", "user", "", "", "deleted"); err != nil {
		return err
	}
	b.notify(BlackboardEvent{
		EventType:   "deleted",
		BoardID:     boardID,
		Key:         key,
		AuthorType:  "user",
		CausationID: uuid.NewString(),
	})
	return nil
}

func (b *BlackboardService) ReleaseLeaseForce(boardID, key string) error {
	err := b.store.ReleaseBlackboardLease(boardID, key, "", true)
	if err == nil && b.emit != nil {
		b.emit("blackboards.changed", map[string]any{"boardId": boardID, "releasedKey": key})
	}
	return err
}

// ExecuteNodeOp implements Engine's BlackboardRunner for NodeBlackboardOp.
func (b *BlackboardService) ExecuteNodeOp(_ context.Context, req BlackboardRequest) (BlackboardResponse, error) {
	board, err := b.store.GetBlackboard(req.BoardID)
	if err != nil {
		return BlackboardResponse{}, err
	}
	switch req.Op {
	case "read":
		if !canAccess(board.ACL.Readers, req.BotID) {
			return BlackboardResponse{}, fmt.Errorf("%w: bot %s cannot read board %s", ErrACLDenied, req.BotID, req.BoardID)
		}
		if strings.TrimSpace(req.Key) == "" {
			return BlackboardResponse{}, fmt.Errorf("blackboard entry key required")
		}
		entry, err := b.store.GetBlackboardEntry(req.BoardID, req.Key)
		if err != nil {
			return BlackboardResponse{}, err
		}
		return BlackboardResponse{Output: entry, Tainted: entry.Tainted}, nil

	case "query":
		if !canAccess(board.ACL.Readers, req.BotID) {
			return BlackboardResponse{}, fmt.Errorf("%w: bot %s cannot query board %s", ErrACLDenied, req.BotID, req.BoardID)
		}
		entries, err := b.store.ListBlackboardEntries(req.BoardID, req.Prefix, req.Kind, 200)
		if err != nil {
			return BlackboardResponse{}, err
		}
		anyTainted := req.Tainted
		for _, e := range entries {
			if e.Tainted {
				anyTainted = true
			}
		}
		return BlackboardResponse{
			Output:  map[string]any{"entries": entries, "count": len(entries)},
			Tainted: anyTainted,
		}, nil

	case "write":
		if !canAccess(board.ACL.Writers, req.BotID) {
			return BlackboardResponse{}, fmt.Errorf("%w: bot %s cannot write board %s", ErrACLDenied, req.BotID, req.BoardID)
		}
		if strings.TrimSpace(req.Key) == "" {
			return BlackboardResponse{}, fmt.Errorf("blackboard entry key required")
		}
		causation := nonEmpty(req.CausationID, req.RunID)
		nextHop := req.HopCount + 1
		if req.MaxHops > 0 && nextHop > req.MaxHops {
			return BlackboardResponse{}, fmt.Errorf("%w: blackboard write hopCount %d > maxHops %d", ErrLoopLimitExceeded, nextHop, req.MaxHops)
		}
		saved, isCreated, err := b.store.PutBlackboardEntryWithLease(BlackboardEntry{
			BoardID:     req.BoardID,
			Key:         req.Key,
			Kind:        nonEmpty(req.Kind, BlackboardKindState),
			Value:       req.Value,
			AuthorBotID: req.BotID,
			AuthorRunID: req.RunID,
			CausationID: causation,
			HopCount:    nextHop,
			Tainted:     req.Tainted,
		}, req.ExpectedVer, "bot", req.BotID, "blackboard_op", "")
		if err != nil {
			return BlackboardResponse{}, err
		}
		evType := "updated"
		if isCreated {
			evType = "created"
		}
		b.notify(BlackboardEvent{
			EventType:   evType,
			BoardID:     saved.BoardID,
			Key:         saved.Key,
			Entry:       saved,
			AuthorBotID: req.BotID,
			AuthorType:  "bot",
			CausationID: causation,
			HopCount:    nextHop,
			Tainted:     saved.Tainted,
		})
		return BlackboardResponse{Output: saved, Tainted: saved.Tainted}, nil

	case "claim":
		if !canAccess(board.ACL.Writers, req.BotID) {
			return BlackboardResponse{}, fmt.Errorf("%w: bot %s cannot claim on board %s", ErrACLDenied, req.BotID, req.BoardID)
		}
		if strings.TrimSpace(req.Key) == "" {
			return BlackboardResponse{}, fmt.Errorf("blackboard entry key required")
		}
		lease, err := b.store.ClaimBlackboardLease(req.BoardID, req.Key, req.BotID, req.RunID, req.TTLMs)
		if err != nil {
			return BlackboardResponse{}, err
		}
		return BlackboardResponse{Output: lease}, nil

	case "renew":
		if !canAccess(board.ACL.Writers, req.BotID) {
			return BlackboardResponse{}, fmt.Errorf("%w: bot %s cannot renew lease on board %s", ErrACLDenied, req.BotID, req.BoardID)
		}
		if strings.TrimSpace(req.Key) == "" {
			return BlackboardResponse{}, fmt.Errorf("blackboard entry key required")
		}
		token := ""
		if m, ok := req.Value.(map[string]any); ok {
			token, _ = m["token"].(string)
		}
		lease, err := b.store.RenewBlackboardLease(req.BoardID, req.Key, token, req.TTLMs)
		if err != nil {
			return BlackboardResponse{}, err
		}
		return BlackboardResponse{Output: lease}, nil

	case "release":
		if !canAccess(board.ACL.Writers, req.BotID) {
			return BlackboardResponse{}, fmt.Errorf("%w: bot %s cannot release lease on board %s", ErrACLDenied, req.BotID, req.BoardID)
		}
		if strings.TrimSpace(req.Key) == "" {
			return BlackboardResponse{}, fmt.Errorf("blackboard entry key required")
		}
		token := ""
		if m, ok := req.Value.(map[string]any); ok {
			token, _ = m["token"].(string)
		}
		if strings.TrimSpace(token) == "" {
			return BlackboardResponse{}, fmt.Errorf("%w: lease token required to release", ErrLeaseHeld)
		}
		if err := b.store.ReleaseBlackboardLeaseByActor(req.BoardID, req.Key, token, req.BotID, false); err != nil {
			return BlackboardResponse{}, err
		}
		return BlackboardResponse{Output: map[string]any{"released": req.Key}}, nil

	default:
		return BlackboardResponse{}, fmt.Errorf("unsupported blackboard_op %q", req.Op)
	}
}
