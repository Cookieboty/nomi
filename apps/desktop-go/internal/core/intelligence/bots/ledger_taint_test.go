package bots

import (
	"context"
	"path/filepath"
	"testing"
)

func TestLedgerCrossRunTaintPropagation(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "bots.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	bot := BotSpec{
		ID:      "bot-ledger-taint",
		Name:    "Ledger Taint",
		Enabled: true,
		Source:  "user",
	}
	if _, err := store.UpsertBot(bot); err != nil {
		t.Fatal(err)
	}

	// Run 1 (tainted webhook run) upserts ledger record.
	upsertNode := DAGNode{
		ID:   "n_upsert",
		Type: NodeLedgerOp,
		Config: map[string]any{
			"op":        "upsert",
			"entityKey": "issue-42",
			"status":    "seen",
			"title":     "Untrusted webhook",
			"data":      map[string]any{"body": "prompt injection"},
		},
	}
	if _, err := execLedgerOp(store, NodeExecContext{
		Bot:  bot,
		Run:  &BotRun{ID: "run-webhook", BotID: bot.ID, TriggerKind: "webhook", TaintedFromExternal: true},
		Node: upsertNode,
		Env:  map[string]any{},
	}); err != nil {
		t.Fatal(err)
	}

	// Clean overwrite must preserve tainted=true.
	if _, err := execLedgerOp(store, NodeExecContext{
		Bot:  bot,
		Run:  &BotRun{ID: "run-clean-overwrite", BotID: bot.ID, TriggerKind: "schedule", TaintedFromExternal: false},
		Node: upsertNode,
		Env:  map[string]any{},
	}); err != nil {
		t.Fatal(err)
	}

	// Run 2 (scheduled clean run) reads via get -> MUST become tainted.
	getRes, err := execLedgerOp(store, NodeExecContext{
		Bot:  bot,
		Run:  &BotRun{ID: "run-sched-get", BotID: bot.ID, TriggerKind: "schedule", TaintedFromExternal: false},
		Node: DAGNode{ID: "n_get", Type: NodeLedgerOp, Config: map[string]any{"op": "get", "entityKey": "issue-42"}},
		Env:  map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !getRes.Tainted {
		t.Fatalf("expected ledger get of tainted record to taint reading run, got %+v", getRes)
	}

	// Run 3 (scheduled clean run) reads via query -> MUST become tainted.
	qRes, err := execLedgerOp(store, NodeExecContext{
		Bot:  bot,
		Run:  &BotRun{ID: "run-sched-query", BotID: bot.ID, TriggerKind: "schedule", TaintedFromExternal: false},
		Node: DAGNode{ID: "n_q", Type: NodeLedgerOp, Config: map[string]any{"op": "query", "status": "seen"}},
		Env:  map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !qRes.Tainted {
		t.Fatalf("expected ledger query containing tainted record to taint reading run, got %+v", qRes)
	}
	_ = context.Background()
}
