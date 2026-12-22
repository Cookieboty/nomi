package bots

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestSanitizePriorTraceDropsOpenToolAndClosesThinking(t *testing.T) {
	raw := []map[string]any{
		{"type": "thinking", "text": "Inspect repo", "at": float64(100), "textAt": float64(12)},
		{"type": "tool", "id": "t1", "name": "fs_read_text", "status": "start", "at": float64(110), "textAt": float64(12)},
		{"type": "tool", "id": "t1", "name": "fs_read_text", "status": "done", "output": "ok", "at": float64(120), "textAt": float64(12)},
		{"type": "tool", "id": "t2", "name": "workspace_run", "status": "start", "at": float64(130), "textAt": float64(12)},
		{"type": "tool", "id": "", "name": "bad", "status": "start", "at": float64(140)},
	}
	got := SanitizePriorTrace(raw, 999)
	if len(got) != 3 {
		t.Fatalf("expected 3 sanitized events (thinking + t1 start/done), got %d: %+v", len(got), got)
	}
	if got[0]["type"] != "thinking" || got[0]["textAt"] != 0 || got[0]["endedAt"] != float64(100) {
		t.Fatalf("unexpected thinking entry: %+v", got[0])
	}
	if got[1]["id"] != "t1" || got[1]["status"] != "start" || got[1]["textAt"] != 0 {
		t.Fatalf("unexpected t1 start entry: %+v", got[1])
	}
	if got[2]["id"] != "t1" || got[2]["status"] != "done" || got[2]["textAt"] != 0 {
		t.Fatalf("unexpected t1 done entry: %+v", got[2])
	}
}

func TestShutdownRecoveryPreservesTraceAndAnchorsElapsedTime(t *testing.T) {
	var clock atomic.Int64
	const t0 int64 = 1_797_700_000_000
	const tResumed = t0 + 10*60*60*1000 + 45*60*1000 // 645m later
	clock.Store(t0)

	runCtx, cancelRun := context.WithCancelCause(context.Background())
	var calls atomic.Int32
	svc, err := NewService(ServiceDeps{
		DBFile: filepath.Join(t.TempDir(), "bots.db"),
		Now:    clock.Load,
		LLM: func(ctx context.Context, req LLMRequest) (LLMResponse, error) {
			n := calls.Add(1)
			if n == 1 {
				// Simulate dev Ctrl+C graceful shutdown (context cancelled with ErrShutdown) after completing tool step 1.
				trace := []map[string]any{
					{"type": "tool", "id": "tc1", "name": "fs_read_text", "status": "start", "at": float64(t0 + 100), "textAt": float64(0)},
					{"type": "tool", "id": "tc1", "name": "fs_read_text", "status": "done", "output": "ok", "at": float64(t0 + 250), "textAt": float64(0)},
					{"type": "tool", "id": "tc_open", "name": "workspace_run", "status": "start", "at": float64(t0 + 300), "textAt": float64(0)},
				}
				cancelRun(ErrShutdown)
				return LLMResponse{Trace: trace}, ErrShutdown
			}
			if req.Attempt != 2 {
				t.Errorf("expected resumed attempt=2, got %d", req.Attempt)
			}
			if len(req.PriorTrace) != 2 {
				t.Errorf("expected 2 sanitized prior trace events, got %d: %+v", len(req.PriorTrace), req.PriorTrace)
			}
			// Simulate live progress during resumed execution lasting 20s.
			merged := append(cloneTraceSlice(req.PriorTrace),
				map[string]any{"type": "tool", "id": "tc2", "name": "workspace_run", "status": "start", "at": float64(tResumed + 500), "textAt": float64(0)},
			)
			clock.Store(tResumed + 20_000)
			return LLMResponse{Output: "resumed done", Trace: merged}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Store.Close() }()

	bot, err := svc.CreateBot(BotSpec{
		ID:      "bot-rec",
		Name:    "Release Bot",
		Enabled: true,
		Playbook: PlaybookDAG{
			SchemaVersion: 1,
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger, Config: map[string]any{"kind": "manual"}},
				{ID: "n_reply", Type: NodeLLM, Config: map[string]any{"prompt": "hi"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "n_reply"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := svc.Store.CreateRun(BotRun{
		ID:           "run-rec",
		BotID:        bot.ID,
		Status:       RunRunning,
		TriggerKind:  "manual",
		StartedAt:    t0,
		LeaseOwner:   "lease-1",
		LeaseExpires: t0 + 30_000,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Attempt 1 interrupted by ErrShutdown: completed tool step tc1 must persist.
	_, execErr := svc.Engine.Execute(runCtx, bot, run)
	if execErr == nil {
		t.Fatal("expected ErrShutdown on first attempt")
	}
	cp1, err := svc.Store.GetCheckpoint(run.ID, "n_reply")
	if err != nil {
		t.Fatal(err)
	}
	if len(cp1.Trace) != 3 {
		t.Fatalf("expected trace persisted on shutdown, got %+v", cp1.Trace)
	}

	// Simulate time jump across dev restart (645m later) with live lease expired.
	clock.Store(tResumed + 15_000)
	runsBeforeRecover, err := svc.ListRuns(bot.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runsBeforeRecover) != 1 || runsBeforeRecover[0].ActiveStartedAt != tResumed+15_000 {
		t.Fatalf("expired lease must not count downtime: got ActiveStartedAt=%d want=%d", runsBeforeRecover[0].ActiveStartedAt, tResumed+15_000)
	}

	// Refresh lease and record live stream state on resumed attempt.
	clock.Store(tResumed)
	resetEv := svc.RecordLiveStreamReset(run.ID, bot.ID, "n_reply", tResumed, SanitizePriorTrace(cp1.Trace, tResumed))
	deltaEv := svc.RecordLiveStreamDelta(run.ID, bot.ID, "n_reply", "继续审查", "继续审查")
	if resetEv["seq"].(int64) != 1 || deltaEv["seq"].(int64) != 2 {
		t.Fatalf("expected monotonic seq 1 -> 2, got %v -> %v", resetEv["seq"], deltaEv["seq"])
	}
	live := svc.GetLiveRunState(run.ID)
	if live == nil || live.Seq != 2 || live.Text != "继续审查" || len(live.Trace) != 2 {
		t.Fatalf("unexpected live snapshot: %+v", live)
	}

	// Resume execution on attempt 2.
	_, err = svc.Store.ClaimRunLease(run.ID, "lease-2", 30_000)
	if err != nil {
		t.Fatal(err)
	}
	run.LeaseOwner = "lease-2"
	run.LeaseExpires = tResumed + 30_000
	finished, err := svc.Engine.Execute(context.Background(), bot, run)
	if err != nil || finished.Status != RunCompleted {
		t.Fatalf("resumed run failed: status=%s err=%v", finished.Status, err)
	}
	if svc.GetLiveRunState(run.ID) != nil {
		t.Fatal("expected live state cleared on terminal run")
	}

	det, err := svc.GetRunDetail(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if det.Run.ActiveDurationMs != 20_000 {
		t.Fatalf("expected active duration 20000ms (not 645m), got %d", det.Run.ActiveDurationMs)
	}
}

func TestLiveStreamCoalescedSnapshotKeepsSequenceAndOffset(t *testing.T) {
	svc := &Service{d: ServiceDeps{Now: func() int64 { return 100 }}}
	reset := svc.RecordLiveStreamReset("run", "bot", "node", 100, nil)
	if reset["seq"] != int64(1) {
		t.Fatalf("reset seq = %v, want 1", reset["seq"])
	}
	svc.RecordLiveStreamDeltaSnapshot("run", "node", "A")
	first := svc.RecordLiveStreamDelta("run", "bot", "node", "A", "A")
	if first["seq"] != int64(2) || first["offset"] != 0 {
		t.Fatalf("first event = %+v, want seq 2 offset 0", first)
	}
	svc.RecordLiveStreamDeltaSnapshot("run", "node", "B")
	second := svc.RecordLiveStreamDelta("run", "bot", "node", "AB", "AB")
	if second["seq"] != int64(3) || second["offset"] != 0 {
		t.Fatalf("coalesced event = %+v, want seq 3 offset 0", second)
	}
	if _, ok := second["fullText"]; ok {
		t.Fatal("delta event must not duplicate fullText")
	}
	live := svc.GetLiveRunState("run")
	if live == nil || live.Text != "AB" || live.Seq != 3 {
		t.Fatalf("live snapshot = %+v, want AB at seq 3", live)
	}
}

func TestComputeRunTimingRunningAnchorAndPriorDuration(t *testing.T) {
	const now int64 = 1_000_000
	run := BotRun{
		ID:           "r1",
		Status:       RunRunning,
		StartedAt:    now - 645*60_000,
		LeaseOwner:   "alive",
		LeaseExpires: now + 30_000,
	}
	cps := []StepCheckpoint{
		{NodeID: "n1", Status: StepCompleted, StartedAt: now - 645*60_000, DurationMs: 5_000},
		{NodeID: "n2", Status: StepRunning, StartedAt: now - 10_000, DurationMs: 0},
	}
	anchor, dur := ComputeRunTiming(run, cps, now)
	if anchor != now-15_000 || dur != 15_000 {
		t.Fatalf("unexpected running timing: anchor=%d (want %d) dur=%d (want 15000)", anchor, now-15_000, dur)
	}
}
