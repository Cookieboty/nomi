package bots

import (
	"context"
	"errors"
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
