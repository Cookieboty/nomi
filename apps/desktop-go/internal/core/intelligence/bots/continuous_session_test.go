package bots

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSanitizePriorTraceKeepsInterject(t *testing.T) {
	raw := []map[string]any{
		{"type": "interject", "id": "ij1", "text": "先看 CI 日志", "at": float64(150), "textAt": float64(8)},
		{"type": "interject", "id": "ij_empty", "text": "   ", "at": float64(160)},
	}
	got := SanitizePriorTrace(raw, 999)
	if len(got) != 1 {
		t.Fatalf("expected 1 interject event, got %d: %+v", len(got), got)
	}
	if got[0]["type"] != "interject" || got[0]["text"] != "先看 CI 日志" || got[0]["textAt"] != 0 {
		t.Fatalf("unexpected sanitized interject: %+v", got[0])
	}
}

func TestEnqueueTriggerSteerAndFallbackQueue(t *testing.T) {
	var now atomic.Int64
	now.Store(1_800_000_000_000)

	svc, err := NewService(ServiceDeps{
		DBFile: filepath.Join(t.TempDir(), "bots.db"),
		Now:    now.Load,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })

	bot := BotSpec{
		ID:      "bot-steer",
		Name:    "SteerBot",
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "tr", Kind: "manual", Enabled: true},
		},
		SchedulePolicy: SchedulePolicy{Mode: ScheduleSerial, MaxConcurrency: 1},
		Playbook: PlaybookDAG{
			SchemaVersion: SchemaVersion,
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{ID: "n_reply", Type: NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "t", Target: "n_reply"}},
		},
	}
	if _, err := svc.CreateBot(bot); err != nil {
		t.Fatal(err)
	}

	runningRun, err := svc.Store.CreateRun(BotRun{
		ID:             "run-active",
		BotID:          bot.ID,
		Status:         RunRunning,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "initial"},
		StartedAt:      now.Load(),
	})
	if err != nil {
		t.Fatal(err)
	}

	var steered []string
	allowSteer := true
	svc.SetRunSteerer(func(runID, text string) bool {
		if allowSteer && runID == runningRun.ID {
			steered = append(steered, text)
			return true
		}
		return false
	})

	// 1. Steer succeeds -> returns original runningRun without creating a queued run.
	got, err := svc.EnqueueTrigger(TriggerEvent{
		BotID:       bot.ID,
		TriggerKind: "manual",
		Payload:     map[string]any{"message": "顺便查下 tag", "steerRunId": runningRun.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != runningRun.ID {
		t.Fatalf("expected steer to return %s, got %s", runningRun.ID, got.ID)
	}
	if len(steered) != 1 || steered[0] != "顺便查下 tag" {
		t.Fatalf("unexpected steered slice: %+v", steered)
	}
	runs, err := svc.Store.ListRuns(bot.ID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("expected only 1 run after successful steer, got %d (err=%v)", len(runs), err)
	}

	// 2. Steer returns false -> strips steerRunId and enqueues a new queued run.
	allowSteer = false
	queued, err := svc.EnqueueTrigger(TriggerEvent{
		BotID:       bot.ID,
		TriggerKind: "manual",
		Payload:     map[string]any{"message": "排队的消息", "steerRunId": runningRun.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if queued.ID == runningRun.ID || queued.Status != RunQueued {
		t.Fatalf("expected fallback queued run, got %+v", queued)
	}
	if m, ok := queued.TriggerPayload.(map[string]any); ok {
		if _, leaked := m["steerRunId"]; leaked {
			t.Fatalf("steerRunId must be stripped before enqueue: %+v", m)
		}
	}

	// 3. Target already terminal -> strips steerRunId and enqueues normally.
	fin := now.Load()
	runningRun.Status = RunCompleted
	runningRun.FinishedAt = &fin
	if err := svc.Store.UpdateRun(runningRun); err != nil {
		t.Fatal(err)
	}
	allowSteer = true
	afterDone, err := svc.EnqueueTrigger(TriggerEvent{
		BotID:       bot.ID,
		TriggerKind: "manual",
		Payload:     map[string]any{"message": "结束后再发", "steerRunId": runningRun.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if afterDone.ID == runningRun.ID || afterDone.Status != RunQueued {
		t.Fatalf("expected enqueue for terminal target, got %+v", afterDone)
	}
	if m, ok := afterDone.TriggerPayload.(map[string]any); ok {
		if _, leaked := m["steerRunId"]; leaked {
			t.Fatalf("steerRunId must be stripped for terminal target: %+v", m)
		}
	}
	_ = context.Background()
}

func TestLoadRecentManualHistoryIncludesInterruptedAndDialogue(t *testing.T) {
	base := time.Now().Add(-10 * time.Minute).UnixMilli()
	var clock atomic.Int64
	clock.Store(base)
	store, err := NewStore(filepath.Join(t.TempDir(), "bots.db"), clock.Load)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	botID := "bot-hist"
	if _, err := store.UpsertBot(BotSpec{
		ID:             botID,
		Name:           "HistBot",
		Enabled:        true,
		SchedulePolicy: SchedulePolicy{Mode: ScheduleSerial, MaxConcurrency: 1},
		Playbook:       PlaybookDAG{SchemaVersion: SchemaVersion},
	}); err != nil {
		t.Fatal(err)
	}

	// Turn 1: completed run
	fin1 := base + 1000
	if _, err := store.CreateRun(BotRun{
		ID:             "r1",
		BotID:          botID,
		Status:         RunCompleted,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "先检查版本"},
		StartedAt:      base,
		FinishedAt:     &fin1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertCheckpoint(StepCheckpoint{
		RunID:     "r1",
		NodeID:    "n_reply",
		Attempt:   1,
		Status:    StepCompleted,
		Output:    "当前版本 2.6.15",
		StartedAt: base,
	}); err != nil {
		t.Fatal(err)
	}

	// Turn 2: general dialogue
	clock.Store(base + 2000)
	if _, err := store.SaveDialogue(botID, DialogueTurn{
		Message: "确认发布节奏",
		Reply:   "可以准备 2.6.16",
	}); err != nil {
		t.Fatal(err)
	}

	// Turn 3: dead_lettered run with preserved branch
	fin3 := base + 5000
	r3, err := store.CreateRun(BotRun{
		ID:             "r3",
		BotID:          botID,
		Status:         RunRunning,
		LeaseOwner:     "owner-r3",
		LeaseExpires:   base + 60_000,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "发布 2.6.16"},
		StartedAt:      base + 3000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertCheckpoint(StepCheckpoint{
		RunID:     "r3",
		NodeID:    "n_reply",
		Attempt:   1,
		Status:    StepFailed,
		StartedAt: base + 3000,
		Trace: []map[string]any{
			{"type": "tool", "name": "workspace_run", "status": "done"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProgress("r3", "n_reply", "owner-r3", WorkProgress{
		ProjectTxs: []ProjectWorktreeTx{
			{ProjectID: "p1", BranchName: "bot/r3/nomi-ai", Status: "isolated"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	r3.Status = RunDeadLettered
	r3.FinishedAt = &fin3
	r3.Error = "context deadline exceeded"
	if err := store.UpdateRun(r3); err != nil {
		t.Fatal(err)
	}

	hist := LoadRecentManualHistory(store, botID, "r-current", 6)
	if len(hist) != 3 {
		t.Fatalf("expected 3 merged history turns, got %d: %+v", len(hist), hist)
	}
	if hist[0].User != "先检查版本" || hist[0].Assistant != "当前版本 2.6.15" {
		t.Fatalf("unexpected turn 0: %+v", hist[0])
	}
	if hist[1].User != "确认发布节奏" || hist[1].Assistant != "可以准备 2.6.16" {
		t.Fatalf("unexpected turn 1: %+v", hist[1])
	}
	if hist[2].User != "发布 2.6.16" {
		t.Fatalf("unexpected turn 2 user: %+v", hist[2])
	}
	if !strings.Contains(hist[2].Assistant, "dead_lettered") ||
		!strings.Contains(hist[2].Assistant, "context deadline exceeded") ||
		!strings.Contains(hist[2].Assistant, "bot/r3/nomi-ai") {
		t.Fatalf("expected interrupted turn summary to include status, error, and branch, got: %s", hist[2].Assistant)
	}
}

func TestManualTransientErrorAutoRetriesAndNoCircuitBreaker(t *testing.T) {
	var attempts atomic.Int32
	svc, err := NewService(ServiceDeps{
		DBFile: filepath.Join(t.TempDir(), "bots.db"),
		LLM: func(ctx context.Context, req LLMRequest) (LLMResponse, error) {
			if attempts.Add(1) == 1 {
				return LLMResponse{}, errors.New("upstream 503 service unavailable")
			}
			return LLMResponse{Output: "recovered"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })

	bot := BotSpec{
		ID:      "bot-retry",
		Name:    "RetryBot",
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "tr", Kind: "manual", Enabled: true},
		},
		SchedulePolicy: SchedulePolicy{
			Mode:           ScheduleSerial,
			MaxConcurrency: 1,
			MaxRetries:     0,
			CircuitBreaker: &CircuitBreakerPolicy{ConsecutiveFailures: 1, PauseOnTrip: true},
		},
		Playbook: PlaybookDAG{
			SchemaVersion: SchemaVersion,
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{ID: "n_reply", Type: NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}},
			},
			Edges: []DAGEdge{{ID: "e_starter_1", Source: "t", Target: "n_reply"}},
		},
	}
	if _, err := svc.CreateBot(bot); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	r, err := svc.TriggerManual(bot.ID, map[string]any{"message": "hi"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		got, gerr := svc.Store.GetRun(r.ID)
		if gerr == nil && got.Status == RunCompleted {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	got, err := svc.Store.GetRun(r.ID)
	if err != nil || got.Status != RunCompleted {
		t.Fatalf("expected transient 503 manual run to auto-retry and complete, got status=%v err=%v", got.Status, err)
	}
	if attempts.Load() != 2 {
		t.Fatalf("expected 2 attempts, got %d", attempts.Load())
	}

	// Deterministic failure going to DLQ must NOT trip circuit breaker for manual runs.
	failRun, err := svc.Store.CreateRun(BotRun{
		ID:          "r-dlq-manual",
		BotID:       bot.ID,
		Status:      RunFailed,
		TriggerKind: "manual",
		StartedAt:   time.Now().UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Scheduler.quarantineToDLQ(bot, failRun, errors.New("deterministic failure"), 0)
	afterBot, err := svc.Store.GetBot(bot.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !afterBot.Enabled {
		t.Fatal("manual run failure must not trip circuit breaker and disable bot")
	}
}
