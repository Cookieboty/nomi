package bootstrap

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

func TestBotStreamCollectorMultiStepSameIndexAndUTF16TextAt(t *testing.T) {
	col := newBotStreamCollector(nil, "bot-1", "run-1", "n_reply")

	// Reasoning block emits start -> chunks -> end, producing a single merged thinking trace item.
	col.onChunk(blm.ChatChunk{Type: "reasoning", Phase: "start"})
	col.onChunk(blm.ChatChunk{Type: "reasoning", Content: "Step 1: "})
	col.onChunk(blm.ChatChunk{Type: "reasoning", Content: "inspect files"})
	col.onChunk(blm.ChatChunk{Type: "reasoning", Phase: "end"})

	// Step 1 tool call at index=0 with streamed args.
	id1, name1, arg1a, arg1b := "call-1", "fs_read_text", `{"path":`, `"/repo/a.ts"}`
	col.onChunk(blm.ChatChunk{Type: "tool_call.delta", Index: 0, ID: &id1, Name: &name1, ArgumentsJSON: &arg1a})
	col.onChunk(blm.ChatChunk{Type: "tool_call.delta", Index: 0, ArgumentsJSON: &arg1b})
	out1 := `{"ok":true}`
	col.onChunk(blm.ChatChunk{Type: "tool_call.result", ID: &id1, Name: &name1, Output: &out1})

	// Interleaved reply containing an emoji (2 UTF-16 code units).
	col.onChunk(blm.ChatChunk{Type: "delta", Content: "Done 🚀 "})

	// Step 2 tool call REUSING index=0 with a different ID must NOT collide with call-1.
	id2, name2, arg2 := "call-2", "workspace_run", `{"command":"pnpm test"}`
	col.onChunk(blm.ChatChunk{Type: "tool_call.delta", Index: 0, ID: &id2, Name: &name2, ArgumentsJSON: &arg2})
	out2 := "PASS"
	col.onChunk(blm.ChatChunk{Type: "tool_call.result", ID: &id2, Name: &name2, Output: &out2})

	col.onChunk(blm.ChatChunk{Type: "delta", Content: "**All good**"})

	resp := col.response("test-model")
	if resp.Content != "Done 🚀 **All good**" {
		t.Fatalf("unexpected content: %q", resp.Content)
	}

	var thinkingCount, call1Done, call2Done int
	var call1Input, call2Input string
	var call2TextAt int
	for _, ev := range col.trace {
		switch ev["type"] {
		case "thinking":
			thinkingCount++
			if got := ev["text"]; got != "Step 1: inspect files" {
				t.Fatalf("unexpected thinking text: %v", got)
			}
		case "tool":
			if ev["id"] == "call-1" && ev["status"] == "start" {
				call1Input, _ = ev["input"].(string)
			}
			if ev["id"] == "call-1" && ev["status"] == "done" {
				call1Done++
			}
			if ev["id"] == "call-2" && ev["status"] == "start" {
				call2Input, _ = ev["input"].(string)
				call2TextAt, _ = ev["textAt"].(int)
			}
			if ev["id"] == "call-2" && ev["status"] == "done" {
				call2Done++
			}
		}
	}

	if thinkingCount != 1 {
		t.Fatalf("expected 1 merged thinking entry, got %d", thinkingCount)
	}
	if !strings.Contains(call1Input, "/repo/a.ts") || call1Done != 1 {
		t.Fatalf("call-1 trace broken: input=%q done=%d trace=%+v", call1Input, call1Done, col.trace)
	}
	if !strings.Contains(call2Input, "pnpm test") || call2Done != 1 {
		t.Fatalf("call-2 trace broken: input=%q done=%d trace=%+v", call2Input, call2Done, col.trace)
	}
	// "Done " (5) + "🚀" (2 UTF-16 units) + " " (1) = 8
	if call2TextAt != 8 {
		t.Fatalf("expected call-2 UTF-16 textAt=8, got %d", call2TextAt)
	}
}

func TestBotStepCheckpointTraceSQLiteRoundTrip(t *testing.T) {
	store, err := bots.NewStore(filepath.Join(t.TempDir(), "bots.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	bot, err := store.UpsertBot(bots.BotSpec{
		ID:      "bot-trace",
		Name:    "Trace Bot",
		Enabled: true,
		Playbook: bots.PlaybookDAG{
			Nodes: []bots.DAGNode{{ID: "tr", Type: bots.NodeTrigger}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateRun(bots.BotRun{
		ID:          "run-trace",
		BotID:       bot.ID,
		Status:      bots.RunRunning,
		TriggerKind: "manual",
	}); err != nil {
		t.Fatal(err)
	}

	wantTrace := []map[string]any{
		{"type": "thinking", "text": "Plan step", "at": float64(100), "textAt": float64(0)},
		{"type": "tool", "id": "t1", "name": "workspace_run", "status": "done", "input": `{"command":"pnpm test"}`, "output": "ok", "at": float64(200), "textAt": float64(0)},
	}
	if err := store.UpsertCheckpoint(bots.StepCheckpoint{
		RunID:     "run-trace",
		NodeID:    "n_reply",
		Attempt:   1,
		Status:    bots.StepCompleted,
		Output:    "All green",
		Trace:     wantTrace,
		StartedAt: 100,
	}); err != nil {
		t.Fatal(err)
	}

	cp, err := store.GetCheckpoint("run-trace", "n_reply")
	if err != nil {
		t.Fatal(err)
	}
	if len(cp.Trace) != 2 || cp.Trace[1]["name"] != "workspace_run" || cp.Trace[1]["status"] != "done" {
		t.Fatalf("unexpected persisted trace: %+v", cp.Trace)
	}
	cps, err := store.ListCheckpoints("run-trace")
	if err != nil || len(cps) != 1 || len(cps[0].Trace) != 2 {
		t.Fatalf("ListCheckpoints trace mismatch: cps=%+v err=%v", cps, err)
	}
}

type fakeStreamProvider struct {
	fn func(ctx context.Context, emit func(blm.ChatChunk)) error
}

func (f *fakeStreamProvider) ProviderID() string { return "fake" }
func (f *fakeStreamProvider) Chat(context.Context, *blm.ChatRequest) (*blm.ChatResponse, error) {
	return &blm.ChatResponse{}, nil
}
func (f *fakeStreamProvider) Stream(ctx context.Context, _ *blm.ChatRequest, emit func(blm.ChatChunk)) error {
	return f.fn(ctx, emit)
}
func (f *fakeStreamProvider) Abort(string) {}
func (f *fakeStreamProvider) GetDefault() blm.LLMProvider {
	return f
}
func (f *fakeStreamProvider) List() []blm.LLMProvider { return []blm.LLMProvider{f} }
func (f *fakeStreamProvider) Get(string) blm.LLMProvider {
	return f
}
func (f *fakeStreamProvider) Resolve(string) (blm.LLMProvider, *string, bool) {
	return f, nil, true
}

func TestStreamBotAgentPropagatesDeadlineAndEstimatesMissingUsage(t *testing.T) {
	app := &bootstrapApp{}
	opts := &facade.ChatStreamOptions{
		Messages: []blm.ChatMessage{{Role: "user", Content: "请检查发布状态"}},
	}

	// 1. Mid-stream context deadline with silent Stream return must surface DeadlineExceeded AND estimate usage.
	timeoutProv := &fakeStreamProvider{
		fn: func(_ context.Context, emit func(blm.ChatChunk)) error {
			emit(blm.ChatChunk{Type: "delta", Content: "工作区干净，正在继续核查。"})
			return nil
		},
	}
	chatTimeout := facade.NewChat(facade.Deps{LLM: func() facade.Registry { return timeoutProv }})
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(context.DeadlineExceeded)
	resp, _, err := app.streamBotAgent(ctx, chatTimeout, opts, "b1", "r1", "n_reply")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if resp == nil || resp.Usage == nil || resp.Usage.TotalTokens <= 0 {
		t.Fatalf("expected estimated non-zero usage on interrupted stream, got %+v", resp)
	}

	// 2. Normal stream omitting usage chunk must still populate non-zero estimated usage.
	noUsageProv := &fakeStreamProvider{
		fn: func(_ context.Context, emit func(blm.ChatChunk)) error {
			id, name, args := "c1", "workspace_run", `{"cmd":"git status"}`
			emit(blm.ChatChunk{Type: "tool_call.delta", Index: 0, ID: &id, Name: &name, ArgumentsJSON: &args})
			out := "clean worktree"
			emit(blm.ChatChunk{Type: "tool_call.result", ID: &id, Name: &name, Output: &out})
			emit(blm.ChatChunk{Type: "delta", Content: "全部检查完成。"})
			emit(blm.ChatChunk{Type: "done", FinishReason: "stop"})
			return nil
		},
	}
	chatNoUsage := facade.NewChat(facade.Deps{LLM: func() facade.Registry { return noUsageProv }})
	resp2, trace2, err2 := app.streamBotAgent(context.Background(), chatNoUsage, opts, "b1", "r2", "n_reply")
	if err2 != nil {
		t.Fatalf("unexpected error: %v", err2)
	}
	if len(trace2) == 0 || resp2 == nil || resp2.Usage == nil || resp2.Usage.TotalTokens <= 0 {
		t.Fatalf("expected non-zero estimated usage and trace, got resp=%+v trace=%d", resp2, len(trace2))
	}
}
