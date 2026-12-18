package bots

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
)

func TestResourceLeasesReclaimAndPreserveConflict(t *testing.T) {
	svc, err := NewService(ServiceDeps{DBFile: filepath.Join(t.TempDir(), "bots.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Stop() }()
	store := svc.Store

	_, err = store.UpsertBot(BotSpec{
		ID:      "bot-lease",
		Name:    "Lease Test",
		Enabled: true,
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "gate", Type: NodeHITLGate, Config: map[string]any{"title": "Confirm"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "gate"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var reclaimed []string
	svc.SetResourceLeaseReclaimer(func(l ResourceLease) error {
		mu.Lock()
		reclaimed = append(reclaimed, l.ResourceKind+":"+l.ResourceID)
		mu.Unlock()
		return nil
	})

	run1, err := store.CreateRun(BotRun{
		ID:          "run-cancel",
		BotID:       "bot-lease",
		Status:      RunRunning,
		TriggerKind: "manual",
		StartedAt:   100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcquireResourceLease(run1.ID, "n1", LeaseKindDelegatedTask, "task-1", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AcquireResourceLease(run1.ID, "n1", LeaseKindWorktree, "/tmp/wt-1", map[string]any{"preserved": true}); err != nil {
		t.Fatal(err)
	}

	// CancelRun explicitly reclaims even preserved leases (abort/cancel user action).
	if _, err := svc.CancelRun(run1.ID); err != nil {
		t.Fatalf("CancelRun failed: %v", err)
	}
	mu.Lock()
	gotReclaimed := append([]string(nil), reclaimed...)
	reclaimed = nil
	mu.Unlock()
	if len(gotReclaimed) != 2 {
		t.Fatalf("expected 2 leases reclaimed on CancelRun, got %v", gotReclaimed)
	}
	active, err := store.ListActiveResourceLeases(run1.ID)
	if err != nil || len(active) != 0 {
		t.Fatalf("expected 0 active leases after CancelRun, got %+v err=%v", active, err)
	}

	// Startup orphan reclamation skips waiting_approval and preserved leases, but reclaims dangling non-preserved leases.
	runWait, err := store.CreateRun(BotRun{ID: "run-wait", BotID: "bot-lease", Status: RunWaitingApproval, TriggerKind: "manual", StartedAt: 101})
	if err != nil {
		t.Fatal(err)
	}
	runDead, err := store.CreateRun(BotRun{ID: "run-dead", BotID: "bot-lease", Status: RunFailed, TriggerKind: "manual", StartedAt: 102})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = store.AcquireResourceLease(runWait.ID, "n1", LeaseKindWorktree, "/tmp/wt-wait", nil)
	_, _ = store.AcquireResourceLease(runDead.ID, "n1", LeaseKindWorktree, "/tmp/wt-preserved", map[string]any{"preserved": true})
	_, _ = store.AcquireResourceLease(runDead.ID, "n1", LeaseKindCliTab, "tab-dead", nil)

	svc.Engine.reclaimOrphanedLeases()
	mu.Lock()
	orphanGot := append([]string(nil), reclaimed...)
	mu.Unlock()
	if len(orphanGot) != 1 || orphanGot[0] != "cli_tab:tab-dead" {
		t.Fatalf("expected only dangling non-preserved lease reclaimed, got %v", orphanGot)
	}
	if left, _ := store.ListActiveResourceLeases(runWait.ID); len(left) != 1 {
		t.Fatalf("waiting_approval lease must be kept, got %+v", left)
	}
	if left, _ := store.ListActiveResourceLeases(runDead.ID); len(left) != 1 || left[0].ResourceID != "/tmp/wt-preserved" {
		t.Fatalf("preserved worktree lease must be kept, got %+v", left)
	}
	_ = svc.Start(context.Background())
	_ = svc.Stop()
}
