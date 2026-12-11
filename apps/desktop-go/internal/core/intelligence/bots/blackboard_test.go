package bots

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBlackboardConcurrentLeaseAndCAS(t *testing.T) {
	nowMs := atomic.Int64{}
	nowMs.Store(10_000)

	s, err := NewStore("", func() int64 { return nowMs.Load() })
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	if _, err := s.UpsertBlackboard(Blackboard{ID: "intel-board", Name: "Intel Board"}); err != nil {
		t.Fatalf("UpsertBlackboard: %v", err)
	}

	// Concurrent lease claims from 10 bots on the exact same key: strictly 1 wins.
	var wins atomic.Int32
	var heldErrs atomic.Int32
	var wg sync.WaitGroup
	var winToken string
	var tokMu sync.Mutex

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			l, err := s.ClaimBlackboardLease("intel-board", "paper/01", fmt.Sprintf("bot-%d", idx), fmt.Sprintf("run-%d", idx), 5000)
			if err == nil {
				wins.Add(1)
				tokMu.Lock()
				winToken = l.Token
				tokMu.Unlock()
			} else if errors.Is(err, ErrLeaseHeld) {
				heldErrs.Add(1)
			} else {
				t.Errorf("unexpected error: %v", err)
			}
		}(i)
	}
	wg.Wait()
	if wins.Load() != 1 || heldErrs.Load() != 9 {
		t.Fatalf("expected 1 lease winner and 9 ErrLeaseHeld, got wins=%d held=%d", wins.Load(), heldErrs.Load())
	}

	// After TTL expiration, another bot can acquire cleanly.
	nowMs.Add(6000)
	l2, err := s.ClaimBlackboardLease("intel-board", "paper/01", "bot-late", "run-late", 5000)
	if err != nil || l2.Token == winToken {
		t.Fatalf("expected expired lease reclaim, err=%v", err)
	}

	// Lease fencing: another bot cannot write while bot-late holds active lease.
	if _, _, err := s.PutBlackboardEntry(BlackboardEntry{
		BoardID:     "intel-board",
		Key:         "paper/01",
		AuthorBotID: "bot-intruder",
		AuthorRunID: "run-intruder",
		Value:       map[string]any{"hacked": true},
	}, nil, "bot", "bot-intruder", "steal"); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("expected ErrLeaseHeld when intruder writes leased key, got %v", err)
	}

	// CAS optimistic concurrency check + immutable revision history on unleased key paper/02.
	e1, created, err := s.PutBlackboardEntry(BlackboardEntry{
		BoardID: "intel-board",
		Key:     "paper/02",
		Kind:    BlackboardKindFinding,
		Value:   map[string]any{"score": 1},
	}, nil, "bot", "bot-a", "init")
	if err != nil || !created || e1.Version != 1 {
		t.Fatalf("PutBlackboardEntry v1 err=%v created=%v ver=%d", err, created, e1.Version)
	}

	wrongVer := 99
	if _, _, err := s.PutBlackboardEntry(BlackboardEntry{
		BoardID: "intel-board",
		Key:     "paper/02",
		Value:   map[string]any{"score": 2},
	}, &wrongVer, "bot", "bot-b", "stale"); !errors.Is(err, ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}

	okVer := 1
	e2, created2, err := s.PutBlackboardEntry(BlackboardEntry{
		BoardID: "intel-board",
		Key:     "paper/02",
		Value:   map[string]any{"score": 2},
	}, &okVer, "bot", "bot-b", "update")
	if err != nil || created2 || e2.Version != 2 {
		t.Fatalf("PutBlackboardEntry v2 err=%v created=%v ver=%d", err, created2, e2.Version)
	}

	revs, err := s.ListBlackboardRevisions("intel-board", "paper/02", 10)
	if err != nil || len(revs) != 2 {
		t.Fatalf("expected 2 revisions, got %d err=%v", len(revs), err)
	}
}

func TestBlackboardReactiveChainCycleGuardAndHumanTrigger(t *testing.T) {
	var guardMu sync.Mutex
	var guards []string

	svc, err := NewService(ServiceDeps{
		Emit: func(event string, payload any) {
			if event == "bots.loopPrevented" {
				guardMu.Lock()
				guards = append(guards, fmt.Sprint(payload.(map[string]any)["kind"]))
				guardMu.Unlock()
			}
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	_ = svc.Start(context.Background())

	_, err = svc.Blackboards.CreateBoard(Blackboard{
		ID:   "team-board",
		Name: "Team Board",
		ACL: BlackboardACL{
			Readers: []string{"bot-a", "bot-b", "bot-c"},
			Writers: []string{"bot-a", "bot-b"},
		},
	})
	if err != nil {
		t.Fatalf("CreateBoard: %v", err)
	}

	// Bot A writes "raw/item1" (tainted external webhook) and also watches "done/" to form potential cycle with B.
	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-a",
		Name:    "Collector Bot",
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "t1", Kind: "webhook", Enabled: true, Config: map[string]any{"connectorId": "conn-wh"}},
			{ID: "t2", Kind: "blackboard_watch", Enabled: true, Config: map[string]any{"boardId": "team-board", "keyPrefix": "done/"}},
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{
					ID:   "wb",
					Type: NodeBlackboardOp,
					Config: map[string]any{
						"op":      "write",
						"boardId": "team-board",
						"key":     "raw/{{ trigger.payload.id }}",
						"kind":    BlackboardKindFinding,
						"value":   map[string]any{"title": "{{ trigger.payload.title }}"},
					},
				},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "wb"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot bot-a: %v", err)
	}

	// Bot B watches "raw/", claims lease, writes "done/..."
	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-b",
		Name:    "Analyst Bot",
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "t1", Kind: "blackboard_watch", Enabled: true, Config: map[string]any{"boardId": "team-board", "keyPrefix": "raw/", "events": []any{"created", "updated"}}},
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{
					ID:   "cl",
					Type: NodeBlackboardOp,
					Config: map[string]any{
						"op":      "claim",
						"boardId": "team-board",
						"key":     "{{ trigger.payload.key }}",
						"ttlMs":   30000,
					},
				},
				{
					ID:   "wd",
					Type: NodeBlackboardOp,
					Config: map[string]any{
						"op":      "write",
						"boardId": "team-board",
						"key":     "done/{{ trigger.payload.key }}",
						"kind":    BlackboardKindProposal,
						"value":   map[string]any{"analyzed": true},
					},
				},
			},
			Edges: []DAGEdge{
				{ID: "e1", Source: "tr", Target: "cl"},
				{ID: "e2", Source: "cl", Target: "wd"},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot bot-b: %v", err)
	}

	// Trigger Bot A from tainted webhook -> writes raw/101 -> triggers Bot B -> writes done/raw/101 -> would re-trigger Bot A writing raw/...
	_, err = svc.EnqueueTrigger(TriggerEvent{
		BotID:               "bot-a",
		TriggerKind:         "webhook",
		TaintedFromExternal: true,
		Payload:             map[string]any{"id": "101", "title": "Security Alert"},
	})
	if err != nil {
		t.Fatalf("EnqueueTrigger: %v", err)
	}

	waitUntil(t, 2*time.Second, func() bool {
		e, err := svc.Store.GetBlackboardEntry("team-board", "done/raw/101")
		return err == nil && e.Tainted && e.HopCount == 2
	})

	doneEntry, _ := svc.Store.GetBlackboardEntry("team-board", "done/raw/101")
	if !doneEntry.Tainted || doneEntry.HopCount != 2 {
		t.Fatalf("expected tainted=true hopCount=2 on doneEntry, got %+v", doneEntry)
	}

	// Verify Bot B was NOT self-retriggered by its own write, and causal cycle guard catches B->A immediately even with dynamic keys.
	waitUntil(t, 2*time.Second, func() bool {
		guardMu.Lock()
		defer guardMu.Unlock()
		for _, g := range guards {
			if g == "cycle" {
				return true
			}
		}
		return false
	})
	bRuns, _ := svc.ListRuns("bot-b", 20)
	if len(bRuns) > 2 {
		t.Fatalf("unexpected runaway runs on bot-b: %d", len(bRuns))
	}

	// Test ACL enforcement for Bot C (read-only: cannot write, cannot release lease).
	_, err = svc.Blackboards.ExecuteNodeOp(context.Background(), BlackboardRequest{
		BotID:   "bot-c",
		RunID:   "run-c",
		BoardID: "team-board",
		Op:      "write",
		Key:     "x",
	})
	if !errors.Is(err, ErrACLDenied) {
		t.Fatalf("expected ErrACLDenied for bot-c write, got %v", err)
	}
	if _, err := svc.Blackboards.ExecuteNodeOp(context.Background(), BlackboardRequest{
		BotID:   "bot-c",
		RunID:   "run-c",
		BoardID: "team-board",
		Op:      "release",
		Key:     "raw/101",
	}); !errors.Is(err, ErrACLDenied) {
		t.Fatalf("expected ErrACLDenied for bot-c release, got %v", err)
	}
	// Even a writer cannot force-release without a lease token.
	if _, err := svc.Blackboards.ExecuteNodeOp(context.Background(), BlackboardRequest{
		BotID:   "bot-a",
		RunID:   "run-a",
		BoardID: "team-board",
		Op:      "release",
		Key:     "raw/101",
	}); !errors.Is(err, ErrLeaseHeld) {
		t.Fatalf("expected ErrLeaseHeld when omitting token on release, got %v", err)
	}

	// Secret board ACL: bot-a (not in Readers) must NOT receive blackboard_watch triggers.
	_, _ = svc.Blackboards.CreateBoard(Blackboard{
		ID:   "secret-board",
		Name: "Secret Board",
		ACL:  BlackboardACL{Readers: []string{"bot-b"}, Writers: []string{"bot-b"}},
	})
	if _, err := svc.Blackboards.ExecuteNodeOp(context.Background(), BlackboardRequest{
		BotID:   "bot-a",
		RunID:   "run-a",
		BoardID: "secret-board",
		Op:      "read",
		Key:     "k",
	}); !errors.Is(err, ErrACLDenied) {
		t.Fatalf("expected ErrACLDenied for secret-board read, got %v", err)
	}

	// Human-in-the-Blackboard manual entry triggers Bot B cleanly with hopCount=0.
	manualEntry, err := svc.Blackboards.PutManual(BlackboardEntry{
		BoardID: "team-board",
		Key:     "raw/human-1",
		Kind:    BlackboardKindFinding,
		Value:   map[string]any{"note": "check this"},
	}, nil, "human inserted")
	if err != nil || manualEntry.HopCount != 0 {
		t.Fatalf("PutManual err=%v hop=%d", err, manualEntry.HopCount)
	}

	waitUntil(t, 2*time.Second, func() bool {
		_, err := svc.Store.GetBlackboardEntry("team-board", "done/raw/human-1")
		return err == nil
	})
}
