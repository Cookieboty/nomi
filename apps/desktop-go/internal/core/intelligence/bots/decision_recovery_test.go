package bots

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestParallelMapRejectsAutoWritesAndNeverSharesDecisions(t *testing.T) {
	bot := BotSpec{ID: "b", Name: "b", Enabled: true, Capabilities: CapabilityGrant{
		Connections: []ConnectionGrant{{ConnectionID: "mail", Capabilities: []string{"email.send", "email.read"}}},
		SafeOutputs: []SafeOutputRule{{Action: "email.send", Mode: SafeModeAuto}},
	}}
	sub := map[string]any{"action": "email.send", "connectionId": "mail", "params": map[string]any{"to": "{{ item }}"}}
	node := DAGNode{ID: "map", Type: NodeParallelMap, Config: map[string]any{
		"itemsExpr": "items", "maxConcurrency": 1, "subNodeType": NodeConnectorAction, "subConfig": sub,
	}}
	bot.Playbook = PlaybookDAG{Nodes: []DAGNode{{ID: "t", Type: NodeTrigger}, node}, Edges: []DAGEdge{{ID: "a", Source: "t", Target: "map"}}}
	bot.NormalizeDefaults()
	if ValidateDAG(bot.Playbook, bot.Budget, bot.Capabilities).Valid {
		t.Fatal("auto send permitted inside parallel map")
	}
	calls := 0
	_, err := execParallelMap(context.Background(), NodeExecutorDeps{Connector: func(context.Context, ConnectorRequest) (ConnectorResponse, error) {
		calls++
		return ConnectorResponse{}, nil
	}}, NodeExecContext{
		Bot: bot, Node: node, Run: &BotRun{TaintedFromExternal: true}, Env: map[string]any{"items": []any{"one@example.com", "two@example.com"}}, ResumeResolution: &HITLResolution{Action: HITLActionApprove},
	})
	if calls != 0 || !errors.Is(err, ErrActionDenied) {
		t.Fatalf("parent approval authorized children: calls=%d err=%v", calls, err)
	}
	sub["action"] = "email.read"
	if res := ValidateDAG(bot.Playbook, bot.Budget, bot.Capabilities); !res.Valid {
		t.Fatal(res.Issues)
	}
}

func TestDecisionSurvivesReopenAndIsConsumedOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bots.db")
	s, err := NewStore(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	b, err := s.UpsertBot(BotSpec{ID: "b", Name: "b", Enabled: true, Playbook: PlaybookDAG{
		Nodes: []DAGNode{{ID: "t", Type: NodeTrigger}, {ID: "g", Type: NodeHITLGate}}, Edges: []DAGEdge{{ID: "a", Source: "t", Target: "g"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.CreateRun(BotRun{ID: "r", BotID: b.ID, Status: RunQueued, TriggerKind: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	e := NewEngine(EngineDeps{Store: s})
	if _, err := e.Execute(context.Background(), b, r); err != nil {
		t.Fatal(err)
	}
	items, err := s.ListInbox(b.ID, HITLPending)
	if err != nil || len(items) != 1 {
		t.Fatalf("inbox=%v err=%v", items, err)
	}
	decision := HITLResolution{Action: HITLActionEditPayload, Payload: map[string]any{"answer": "edited"}}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_resume BEFORE UPDATE OF status ON bot_runs BEGIN SELECT RAISE(FAIL,'unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := e.ResolveHITLPrepare(items[0].ID, decision); err == nil {
		t.Fatal("expected commit failure")
	}
	if item, err := s.GetInboxItem(items[0].ID); err != nil || item.Status != HITLPending {
		t.Fatal("decision not rolled back", item, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER reject_resume`); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err := e.ResolveHITLPrepare(items[0].ID, decision); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	sc := NewScheduler(SchedulerDeps{Store: reopened, Engine: NewEngine(EngineDeps{Store: reopened})})
	defer sc.Stop()
	sc.recoverRuns()
	deadline := time.Now().Add(3 * time.Second)
	for {
		current, err := reopened.GetRun(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Status == RunCompleted {
			break
		}
		if current.Status != RunRunning || time.Now().After(deadline) {
			t.Fatal(current.Status, current.Error)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cp, err := reopened.GetCheckpoint(r.ID, "g")
	if err != nil || cp.Output.(map[string]any)["payload"].(map[string]any)["answer"] != "edited" {
		t.Fatal(cp, err)
	}
	if pending, err := reopened.pendingDecisions(r.ID); err != nil || len(pending) != 0 {
		t.Fatal(pending, err)
	}
	if all, err := reopened.ListInbox(b.ID, ""); err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
}
