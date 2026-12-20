package bots

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestPersonalBotToolsWithoutProject(t *testing.T) {
	grant := []string{"browser_read", "browser_open", "kb_search", "reminder_list"}
	node := DAGNode{ID: "n_reply", Config: map[string]any{"brief": "check"}}
	n := NodeExecContext{Run: &BotRun{ID: "r", TriggerKind: "manual"}, Bot: BotSpec{Capabilities: CapabilityGrant{AllowedTools: grant}}, Node: node}
	deps := NodeExecutorDeps{Agent: func(ctx context.Context, r AgentRequest) (AgentResponse, error) {
		if !slices.Equal(r.Tools, grant) || r.Cwd != "" || r.AllowedPaths == nil || len(r.AllowedPaths) > 0 {
			t.Fatal(r)
		}
		return AgentResponse{}, nil
	}, LLM: func(ctx context.Context, r LLMRequest) (LLMResponse, error) {
		if !slices.Equal(r.Tools, grant) || r.EnableProjectTools {
			t.Fatal(r)
		}
		return LLMResponse{}, nil
	}}
	if _, err := execAgent(context.Background(), deps, n); err != nil {
		t.Fatal(err)
	}
	if _, err := execLLM(context.Background(), deps, n, node.Config); err != nil {
		t.Fatal(err)
	}
	n.Run.TaintedFromExternal = true
	if _, err := execAgent(context.Background(), deps, n); !errors.Is(err, ErrActionDenied) {
		t.Fatal(err)
	}
	for _, raw := range []any{[]any{"browser_click"}, []string{"browser_type"}, "browser_read"} {
		if _, err := agentTools(map[string]any{"tools": raw}, nil); !errors.Is(err, ErrActionDenied) {
			t.Fatal(raw)
		}
	}
}
func TestStepClockSuspendsOnlyDuringHandoff(t *testing.T) {
	ctx, stop := interactiveStepContext(context.Background(), 40*time.Millisecond)
	defer stop()
	resume := PauseStepForUser(ctx)
	time.Sleep(70 * time.Millisecond)
	if ctx.Err() != nil {
		t.Fatal("timed out while waiting")
	}
	resume()
	resume()
	select {
	case <-ctx.Done():
		if !errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			t.Fatal(context.Cause(ctx))
		}
	case <-time.After(time.Second):
		t.Fatal("budget not restored")
	}
	parent, cancel := context.WithCancel(context.Background())
	ctx, stop = interactiveStepContext(parent, time.Hour)
	defer stop()
	defer PauseStepForUser(ctx)()
	cancel()
	if ctx.Err() == nil {
		t.Fatal("parent cancellation lost")
	}
}

func TestStepClockActivityRenewsUntilMaxActive(t *testing.T) {
	// Activity keeps the step alive past the initial idle window.
	ctx, stop := interactiveStepContextWithMax(context.Background(), 60*time.Millisecond, 180*time.Millisecond)
	defer stop()
	for i := 0; i < 4; i++ {
		time.Sleep(30 * time.Millisecond)
		TouchStepActivity(ctx)
		if ctx.Err() != nil {
			t.Fatalf("active step timed out prematurely at iteration %d: %v", i, context.Cause(ctx))
		}
	}
	// Eventually maxActive fires even with continued activity.
	deadline := time.Now().Add(400 * time.Millisecond)
	for ctx.Err() == nil && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
		TouchStepActivity(ctx)
	}
	if !errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded at maxActive, got %v", context.Cause(ctx))
	}

	// Silence triggers DeadlineExceeded after idle budget.
	ctx2, stop2 := interactiveStepContextWithMax(context.Background(), 40*time.Millisecond, time.Second)
	defer stop2()
	select {
	case <-ctx2.Done():
		if !errors.Is(context.Cause(ctx2), context.DeadlineExceeded) {
			t.Fatalf("expected DeadlineExceeded after inactivity, got %v", context.Cause(ctx2))
		}
	case <-time.After(time.Second):
		t.Fatal("inactive step never timed out")
	}

	// PauseStepForUser suspends both idle and maxActive clocks.
	ctx3, stop3 := interactiveStepContextWithMax(context.Background(), 40*time.Millisecond, 70*time.Millisecond)
	defer stop3()
	resume := PauseStepForUser(ctx3)
	time.Sleep(110 * time.Millisecond)
	if ctx3.Err() != nil {
		t.Fatalf("paused step must not consume maxActive: %v", context.Cause(ctx3))
	}
	resume()
	TouchStepActivity(ctx3)
	if ctx3.Err() != nil {
		t.Fatalf("resumed step immediately expired: %v", context.Cause(ctx3))
	}
}

func TestInteractiveStepTimeoutFloorIgnoresReverseTrap(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "bots.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var gotDeadline time.Time
	var hasDeadline bool
	eng := NewEngine(EngineDeps{
		Store: store,
		LLM: func(ctx context.Context, req LLMRequest) (LLMResponse, error) {
			gotDeadline, hasDeadline = ctx.Deadline()
			if c, _ := ctx.Value(clockKey{}).(*stepClock); c == nil {
				t.Fatal("expected interactive stepClock on manual NodeLLM step")
			} else if c.idleBudget < DefaultInteractiveStepTimeout {
				t.Fatalf("expected idleBudget >= %v even when StepTimeoutMs=300000, got %v", DefaultInteractiveStepTimeout, c.idleBudget)
			} else if c.maxActive < DefaultInteractiveMaxStepTimeout {
				t.Fatalf("expected maxActive >= %v, got %v", DefaultInteractiveMaxStepTimeout, c.maxActive)
			}
			return LLMResponse{Output: "ok"}, nil
		},
	})
	bot := BotSpec{
		ID:      "bot-timeout-floor",
		Name:    "Timeout Floor",
		Enabled: true,
		Source:  "user",
		Budget:  BudgetPolicy{MaxStepsPerRun: 5, MaxLoopIterations: 1, MaxHops: 1, StepTimeoutMs: 300_000},
		Playbook: PlaybookDAG{
			SchemaVersion: SchemaVersion,
			Nodes: []DAGNode{
				{ID: "n_trigger", Type: NodeTrigger, Config: map[string]any{"kind": "manual"}},
				{ID: "n_reply", Type: NodeLLM, Config: map[string]any{"prompt": "hi"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "n_trigger", Target: "n_reply"}},
		},
	}
	bot, err = store.UpsertBot(bot)
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.CreateRun(BotRun{ID: "run-timeout-floor", BotID: bot.ID, TriggerKind: "manual", Status: RunRunning})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.Execute(context.Background(), bot, run); err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if hasDeadline {
		t.Fatalf("expected stepClock without fixed context.WithTimeout deadline, got %v", gotDeadline)
	}
}
