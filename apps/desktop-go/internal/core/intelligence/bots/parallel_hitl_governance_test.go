package bots

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

func TestGovernanceMCPCallRequiresExplicitResources(t *testing.T) {
	emptyResCaps := CapabilityGrant{
		Connections: []ConnectionGrant{
			{
				ConnectionID: "mcp:linear",
				Capabilities: []string{"mcp.call"},
			},
		},
	}
	if _, err := CheckActionPolicyWithDeps("mcp:linear/create_issue", "", nil, emptyResCaps, false, nil); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("expected mcp.call with empty resources to be denied, got %v", err)
	}

	explicitResCaps := CapabilityGrant{
		Connections: []ConnectionGrant{
			{
				ConnectionID: "mcp:linear",
				Capabilities: []string{"mcp.call"},
				Resources:    []string{"create_issue"},
			},
		},
	}
	mode, err := CheckActionPolicyWithDeps("mcp:linear/create_issue", "", nil, explicitResCaps, false, nil)
	if err != nil {
		t.Fatalf("expected mcp.call with explicit matching resource to be allowed, got %v", err)
	}
	if mode != SafeModeRequireApproval {
		t.Fatalf("expected require_approval for non-readonly mcp action, got %q", mode)
	}
	if _, err := CheckActionPolicyWithDeps("mcp:linear/delete_issue", "", nil, explicitResCaps, false, nil); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("expected mcp.call with non-matching resource to be denied, got %v", err)
	}
}

func newParallelHITLTestEngine(t *testing.T, botID string) (*Store, *Engine, BotSpec, *atomic.Int32) {
	t.Helper()
	store := newTestStore(t)

	var calls atomic.Int32
	eng := NewEngine(EngineDeps{
		Store: store,
		Connector: func(_ context.Context, req ConnectorRequest) (ConnectorResponse, error) {
			calls.Add(1)
			return ConnectorResponse{Output: map[string]any{"action": req.Action, "ok": true}}, nil
		},
	})

	bot := baseTriggerBot(
		botID,
		[]DAGNode{
			{ID: "a", Type: NodeConnectorAction, Config: map[string]any{"connectionId": "conn-mail", "action": "email.send", "params": map[string]any{"to": "a@example.com"}}},
			{ID: "b", Type: NodeConnectorAction, Config: map[string]any{"connectionId": "conn-mail", "action": "email.send", "params": map[string]any{"to": "b@example.com"}}},
		},
		[]DAGEdge{
			{ID: "e1", Source: "t", Target: "a"},
			{ID: "e2", Source: "t", Target: "b"},
		},
	)
	bot.Capabilities.Connections = []ConnectionGrant{{ConnectionID: "conn-mail", Capabilities: []string{"email.send"}}}
	bot.Capabilities.SafeOutputs = []SafeOutputRule{
		{Action: "email.send", Mode: SafeModeRequireApproval},
	}
	if _, err := store.UpsertBot(bot); err != nil {
		t.Fatalf("UpsertBot: %v", err)
	}
	return store, eng, bot, &calls
}

func startParallelRun(t *testing.T, store *Store, eng *Engine, bot BotSpec, runID string) BotRun {
	t.Helper()
	run, err := store.CreateRun(BotRun{
		ID:          runID,
		BotID:       bot.ID,
		Status:      RunQueued,
		TriggerKind: "manual",
	})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	paused, err := eng.Execute(context.Background(), bot, run)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return paused
}

func TestParallelHITLApproveBothBeforeResume(t *testing.T) {
	store, eng, bot, calls := newParallelHITLTestEngine(t, "bot-par-hitl-approve")
	ctx := context.Background()

	run := startParallelRun(t, store, eng, bot, "run-par-approve")
	if run.Status != RunWaitingApproval {
		t.Fatalf("expected run waiting_approval, got %s", run.Status)
	}
	pending, err := store.ListInbox(bot.ID, HITLPending)
	if err != nil {
		t.Fatalf("ListInbox: %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("expected 2 pending inbox items for parallel wave, got %d", len(pending))
	}

	// Approving the first item keeps the run in waiting_approval and does not invoke connector yet.
	midRun, err := eng.ResolveHITL(ctx, pending[0].ID, HITLResolution{Action: HITLActionApprove})
	if err != nil {
		t.Fatalf("ResolveHITL first: %v", err)
	}
	if midRun.Status != RunWaitingApproval {
		t.Fatalf("expected run to remain waiting_approval after first approval, got %s", midRun.Status)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 connector calls before both approvals, got %d", calls.Load())
	}

	// Approving the second item resumes and executes both nodes to completion.
	doneRun, err := eng.ResolveHITL(ctx, pending[1].ID, HITLResolution{Action: HITLActionApprove})
	if err != nil {
		t.Fatalf("ResolveHITL second: %v", err)
	}
	if doneRun.Status != RunCompleted {
		t.Fatalf("expected run completed after second approval, got %s (err=%s)", doneRun.Status, doneRun.Error)
	}
	if calls.Load() != 2 {
		t.Fatalf("expected 2 connector calls after both approvals, got %d", calls.Load())
	}
}

func TestParallelHITLAbortExpiresSiblingsAndFailsCheckpoints(t *testing.T) {
	store, eng, bot, calls := newParallelHITLTestEngine(t, "bot-par-hitl-abort")
	ctx := context.Background()

	run := startParallelRun(t, store, eng, bot, "run-par-abort")
	pending, err := store.ListInbox(bot.ID, HITLPending)
	if err != nil {
		t.Fatalf("ListInbox: %v", err)
	}
	if len(pending) != 2 {
		t.Fatalf("expected 2 pending inbox items, got %d", len(pending))
	}

	abortedRun, err := eng.ResolveHITL(ctx, pending[0].ID, HITLResolution{Action: HITLActionAbort})
	if err != nil {
		t.Fatalf("ResolveHITL abort: %v", err)
	}
	if abortedRun.Status != RunCancelled {
		t.Fatalf("expected cancelled run, got %s", abortedRun.Status)
	}
	if calls.Load() != 0 {
		t.Fatalf("expected 0 connector calls after abort, got %d", calls.Load())
	}

	other, err := store.GetInboxItem(pending[1].ID)
	if err != nil {
		t.Fatalf("GetInboxItem sibling: %v", err)
	}
	if other.Status != HITLExpired {
		t.Fatalf("expected sibling inbox item expired, got %s", other.Status)
	}

	cps, err := store.ListCheckpoints(run.ID)
	if err != nil {
		t.Fatalf("ListCheckpoints: %v", err)
	}
	for _, nodeID := range []string{"a", "b"} {
		found := false
		for _, cp := range cps {
			if cp.NodeID == nodeID {
				found = true
				if cp.Status != StepFailed {
					t.Fatalf("expected checkpoint %s failed after abort, got %s", nodeID, cp.Status)
				}
			}
		}
		if !found {
			t.Fatalf("missing checkpoint for node %s", nodeID)
		}
	}
}
