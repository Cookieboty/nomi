package bots

import (
	"path/filepath"
	"testing"
)

func sampleLinearBot(id string) BotSpec {
	return BotSpec{
		ID:      id,
		Name:    "Linear Bot",
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "tr1", Kind: "manual", Enabled: true},
		},
		Playbook: PlaybookDAG{
			SchemaVersion: 1,
			Nodes: []DAGNode{
				{ID: "n_trigger", Type: NodeTrigger, Label: "Start"},
				{ID: "n_tx", Type: NodeTransform, Label: "Transform", Config: map[string]any{"template": "hi {{ trigger.payload.name }}"}},
			},
			Edges: []DAGEdge{
				{ID: "e1", Source: "n_trigger", Target: "n_tx"},
			},
		},
	}
}

func TestStorePersistenceAndEntities(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "bots.db")
	nowVal := int64(1000)
	s, err := NewStore(dbPath, func() int64 {
		nowVal += 10
		return nowVal
	})
	if err != nil {
		t.Fatalf("NewStore file: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	bot := sampleLinearBot("bot-store-1")
	saved, err := s.UpsertBot(bot)
	if err != nil {
		t.Fatalf("UpsertBot: %v", err)
	}
	if saved.Budget.MaxStepsPerRun != 30 {
		t.Fatalf("expected default MaxStepsPerRun 30, got %d", saved.Budget.MaxStepsPerRun)
	}

	got, err := s.GetBot("bot-store-1")
	if err != nil {
		t.Fatalf("GetBot: %v", err)
	}
	if got.Name != "Linear Bot" || len(got.Playbook.Nodes) != 2 {
		t.Fatalf("unexpected bot loaded: %+v", got)
	}

	// Re-open same WAL file to ensure durability across restarts.
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s2, err := NewStore(dbPath, func() int64 {
		nowVal += 10
		return nowVal
	})
	if err != nil {
		t.Fatalf("reopen NewStore: %v", err)
	}
	t.Cleanup(func() { _ = s2.Close() })

	bots, err := s2.ListBots()
	if err != nil || len(bots) != 1 {
		t.Fatalf("expected 1 persisted bot after reopen, got %d err=%v", len(bots), err)
	}

	// Ledger version increment
	rec1, err := s2.UpsertLedger(LedgerRecord{
		BotID:     "bot-store-1",
		EntityKey: "issue-42",
		Status:    "open",
		Title:     "Fix login",
		Data:      map[string]any{"priority": "high"},
		Tags:      []string{"auth"},
	})
	if err != nil || rec1.Version != 1 {
		t.Fatalf("UpsertLedger v1 err=%v ver=%d", err, rec1.Version)
	}
	rec2, err := s2.UpsertLedger(LedgerRecord{
		BotID:     "bot-store-1",
		EntityKey: "issue-42",
		Status:    "done",
		Title:     "Fix login",
		Tags:      []string{"auth", "shipped"},
	})
	if err != nil || rec2.Version != 2 || rec2.CreatedAt != rec1.CreatedAt {
		t.Fatalf("UpsertLedger v2 err=%v rec=%+v", err, rec2)
	}
	queried, err := s2.QueryLedger("bot-store-1", "done", "shipped", 10)
	if err != nil || len(queried) != 1 {
		t.Fatalf("QueryLedger err=%v len=%d", err, len(queried))
	}

	// Run, HITL Inbox, DLQ
	run, err := s2.CreateRun(BotRun{
		ID:             "run-1",
		BotID:          "bot-store-1",
		Status:         RunRunning,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"name": "world"},
	})
	if err != nil || run.ID != "run-1" {
		t.Fatalf("CreateRun err=%v", err)
	}

	inbox, err := s2.CreateInboxItem(HITLInboxItem{
		ID:     "inb-1",
		BotID:  "bot-store-1",
		RunID:  "run-1",
		NodeID: "n_tx",
		Title:  "Approve transform",
		Provenance: HITLProvenance{
			TriggerKind: "manual",
			Summary:     "Check output",
		},
		AllowedActions: []string{HITLActionApprove, HITLActionAbort},
	})
	if err != nil || inbox.Status != HITLPending {
		t.Fatalf("CreateInboxItem err=%v", err)
	}
	resolved, err := s2.ResolveInboxItem("inb-1", HITLApproved, HITLResolution{Action: HITLActionApprove})
	if err != nil || resolved.Status != HITLApproved {
		t.Fatalf("ResolveInboxItem err=%v status=%s", err, resolved.Status)
	}

	dlq, err := s2.CreateDLQ(DLQEntry{
		ID:           "dlq-1",
		BotID:        "bot-store-1",
		RunID:        "run-1",
		FailedNodeID: "n_tx",
		ErrorMessage: "boom",
	})
	if err != nil || dlq.Status != DLQOpen {
		t.Fatalf("CreateDLQ err=%v", err)
	}
	if err := s2.UpdateDLQStatus("dlq-1", DLQReplayed); err != nil {
		t.Fatalf("UpdateDLQStatus: %v", err)
	}
	dlqs, err := s2.ListDLQ("bot-store-1", DLQReplayed)
	if err != nil || len(dlqs) != 1 {
		t.Fatalf("ListDLQ err=%v len=%d", err, len(dlqs))
	}
}

func TestManualGrantedPathsPersistenceAndCascade(t *testing.T) {
	s, err := NewStore(filepath.Join(t.TempDir(), "scopes.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, err := s.UpsertBot(BotSpec{ID: "bot-scope", Name: "Scope Bot", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRun(BotRun{ID: "r", BotID: "bot-scope", TriggerKind: "manual", LeaseOwner: "owner", Status: RunRunning}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveManualScope("r", "owner", "scope", "D:\\projects\\alpha"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveManualScope("r", "owner", "scope", "D:\\projects\\beta"); err != nil {
		t.Fatal(err)
	}
	// Duplicate insert updates timestamp without creating a duplicate row.
	if err := s.SaveManualScope("r", "owner", "scope", "D:\\projects\\alpha"); err != nil {
		t.Fatal(err)
	}
	got, err := s.ListManualScopes("bot-scope")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 unique paths, got %v", got)
	}
	if err := s.DeleteBot("bot-scope"); err != nil {
		t.Fatal(err)
	}
	after, err := s.ListManualScopes("bot-scope")
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 0 {
		t.Fatalf("expected manual scopes cascaded on DeleteBot, got %v", after)
	}
}

func TestLegacyBotWideScopesAreNotInherited(t *testing.T) {
	file := filepath.Join(t.TempDir(), "legacy.db")
	s, err := NewStore(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.UpsertBot(sampleLinearBot("bot")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TABLE bot_manual_scopes (bot_id TEXT, path TEXT, granted_at INTEGER);
		INSERT INTO bot_manual_scopes VALUES ('bot', '/legacy', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewStore(file, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if grants, err := reopened.ListManualScopes("bot"); err != nil || len(grants) != 0 {
		t.Fatalf("legacy grant should require fresh approval: %+v %v", grants, err)
	}
}

func TestManualScopeWorkflowIsolationAndRevocation(t *testing.T) {
	s, err := NewStore(filepath.Join(t.TempDir(), "scopes.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	bot := sampleLinearBot("bot")
	bot.Workflows = []Workflow{{ID: "second", Name: "second", Playbook: bot.Playbook}}
	if _, err := s.UpsertBot(bot); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"primary", "second"} {
		if _, err := s.CreateRun(BotRun{ID: id, BotID: bot.ID, Status: RunRunning, LeaseOwner: "lease", TriggerKind: "manual", PlaybookSnapshot: &PlaybookSnapshot{WorkflowID: id}}); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveManualScope(id, "stale", "scope", "/a"); err == nil {
			t.Fatal("stale grant accepted")
		}
		if err := s.SaveManualScope(id, "lease", "scope", "/a"); err != nil {
			t.Fatal(err)
		}
	}
	if removed, err := s.RevokeManualScope(bot.ID, "primary", "/a"); err != nil || !removed {
		t.Fatalf("revoke: %v %v", removed, err)
	}
	if got, err := s.ListManualScopes(bot.ID); err != nil || len(got) != 1 || got[0].MatchesWorkflow("") || !got[0].MatchesWorkflow("second") {
		t.Fatalf("wrong scope after revoke: %+v %v", got, err)
	}
	if _, err := s.CancelRun("primary", "stop", 20); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveManualScope("primary", "lease", "scope", "/a"); err == nil {
		t.Fatal("late approval after cancel")
	}
	bot.Workflows = nil
	if _, err := s.UpsertBot(bot); err != nil {
		t.Fatal(err)
	}
	if got, err := s.ListManualScopes(bot.ID); err != nil || len(got) != 0 {
		t.Fatalf("removed workflow kept scopes: %+v %v", got, err)
	}
}

func TestSidebarRunSelection(t *testing.T) {
	s, err := NewStore(filepath.Join(t.TempDir(), "runs.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.UpsertBot(sampleLinearBot("b")); err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{RunRunning, RunQueued, RunCompleted} {
		if _, err := s.CreateRun(BotRun{ID: status, BotID: "b", Status: status, StartedAt: int64(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	if runs, err := s.ActiveRuns(); err != nil || len(runs) != 2 {
		t.Fatalf("active: %+v %v", runs, err)
	}
	if runs, err := s.listRuns("b", 1, true); err != nil || len(runs) != 3 {
		t.Fatalf("older active runs omitted: %+v %v", runs, err)
	}
	if _, err := s.cancelRun(RunRunning, "stop", 4, true); err != ErrRunSelection {
		t.Fatalf("ambiguous stop: %v", err)
	}
	if _, err := s.CancelRun(RunQueued, "stop", 5); err != nil {
		t.Fatal(err)
	}
	if r, err := s.cancelRun(RunRunning, "stop", 6, true); err != nil || r.Status != RunCancelled {
		t.Fatalf("single stop: %+v %v", r, err)
	}
}
