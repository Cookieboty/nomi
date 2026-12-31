package bots

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %v", timeout)
}

func TestSchedulerSerialFIFOAndCircuitBreaker(t *testing.T) {
	var mu sync.Mutex
	var order []string
	var shouldFail atomic.Bool
	shouldFail.Store(true)

	svc, err := NewService(ServiceDeps{
		Hook: func(ctx context.Context, hookID string, input any) (any, error) {
			m := input.(map[string]any)
			mu.Lock()
			order = append(order, fmt.Sprint(m["seq"]))
			mu.Unlock()
			time.Sleep(15 * time.Millisecond)
			if shouldFail.Load() {
				return nil, errors.New("step exploded")
			}
			return map[string]any{"ok": true}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// First test strict FIFO ordering on healthy serial bot.
	shouldFail.Store(false)
	botFIFO, err := svc.CreateBot(BotSpec{
		ID:      "bot-fifo",
		Name:    "FIFO Bot",
		Enabled: true,
		SchedulePolicy: SchedulePolicy{
			Mode: ScheduleSerial,
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "test", "input": map[string]any{"seq": "{{ trigger.payload.seq }}"}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	for i := 1; i <= 4; i++ {
		if _, err := svc.TriggerManual(botFIFO.ID, map[string]any{"seq": i}); err != nil {
			t.Fatalf("TriggerManual %d: %v", i, err)
		}
	}
	waitUntil(t, 2*time.Second, func() bool {
		runs, _ := svc.ListRuns(botFIFO.ID, 10)
		done := 0
		for _, r := range runs {
			if r.Status == RunCompleted {
				done++
			}
		}
		return done == 4
	})
	mu.Lock()
	gotOrder := append([]string{}, order...)
	mu.Unlock()
	if fmt.Sprint(gotOrder) != "[1 2 3 4]" {
		t.Fatalf("expected FIFO order [1 2 3 4], got %v", gotOrder)
	}

	// Now test DLQ + circuit breaker tripping after 2 failures.
	shouldFail.Store(true)
	botCB, err := svc.CreateBot(BotSpec{
		ID:      "bot-cb",
		Name:    "CB Bot",
		Enabled: true,
		SchedulePolicy: SchedulePolicy{
			Mode:       ScheduleSerial,
			MaxRetries: 0,
			CircuitBreaker: &CircuitBreakerPolicy{
				ConsecutiveFailures: 2,
				CooldownMs:          60_000,
				PauseOnTrip:         true,
			},
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "test", "input": map[string]any{"seq": "{{ trigger.payload.seq }}"}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot CB: %v", err)
	}
	_, _ = svc.UpsertLedger(LedgerRecord{BotID: botCB.ID, EntityKey: "rel-1", Status: "queued", Title: "v2.6.0"})

	_, _ = svc.EnqueueTrigger(TriggerEvent{BotID: botCB.ID, TriggerKind: "schedule", Payload: map[string]any{"seq": "bad1"}})
	_, _ = svc.EnqueueTrigger(TriggerEvent{BotID: botCB.ID, TriggerKind: "schedule", Payload: map[string]any{"seq": "bad2"}})

	waitUntil(t, 2*time.Second, func() bool {
		b, err := svc.GetBot(botCB.ID)
		return err == nil && !b.Enabled
	})

	dlqs, err := svc.ListDLQ(botCB.ID, DLQOpen)
	if err != nil || len(dlqs) != 2 {
		t.Fatalf("expected 2 open DLQ entries, got %d err=%v", len(dlqs), err)
	}
	if len(dlqs[0].LedgerSnapshot) != 0 || dlqs[0].FailedNodeID == "" || len(dlqs[0].Checkpoints) == 0 {
		t.Fatalf("expected lightweight DLQ with checkpoints and no full ledger snapshot, got %+v", dlqs[0])
	}

	// Re-enable and fix failure, then replay DLQ item cleanly preserving taint provenance.
	shouldFail.Store(false)
	if err := svc.SetEnabled(botCB.ID, true); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	replayedRun, err := svc.ReplayDLQ(dlqs[0].ID, map[string]any{"seq": "fixed"})
	if err != nil || replayedRun == nil {
		t.Fatalf("ReplayDLQ err=%v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		r, err := svc.GetRunDetail(replayedRun.ID)
		return err == nil && r.Run.Status == RunCompleted
	})

	// Also verify SQL LIMIT doesn't starve QueryLedger tag filter past 200 rows.
	for i := 0; i < 205; i++ {
		tags := []string{"other"}
		if i == 0 {
			tags = []string{"needle"}
		}
		_, _ = svc.UpsertLedger(LedgerRecord{BotID: botCB.ID, EntityKey: fmt.Sprintf("k-%03d", i), Tags: tags})
	}
	foundNeedle, err := svc.ListLedger(botCB.ID, "", "needle", 10)
	if err != nil || len(foundNeedle) != 1 {
		t.Fatalf("expected 1 ledger record matching 'needle' beyond 200 rows, got %d err=%v", len(foundNeedle), err)
	}
}

func TestSchedulerConcurrentDedupeBatchAndReactive(t *testing.T) {
	var active, maxSeen atomic.Int32
	var batchPayloads []int
	var reactivePayloads []string
	var mu sync.Mutex

	svc, err := NewService(ServiceDeps{
		Hook: func(ctx context.Context, hookID string, input any) (any, error) {
			switch hookID {
			case "conc":
				cur := active.Add(1)
				for {
					prev := maxSeen.Load()
					if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
						break
					}
				}
				time.Sleep(40 * time.Millisecond)
				active.Add(-1)
				return "ok", nil
			case "batch":
				m := input.(map[string]any)
				c, _ := toFloat64(m["count"])
				mu.Lock()
				batchPayloads = append(batchPayloads, int(c))
				mu.Unlock()
				return "ok", nil
			case "react":
				m := input.(map[string]any)
				mu.Lock()
				reactivePayloads = append(reactivePayloads, fmt.Sprint(m["val"]))
				mu.Unlock()
				return "ok", nil
			}
			return nil, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	_ = svc.Start(context.Background())

	// 1. Concurrent bounded(2) + dedupeKeyExpr
	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-conc",
		Name:    "Concurrent Bot",
		Enabled: true,
		SchedulePolicy: SchedulePolicy{
			Mode:           ScheduleConcurrent,
			MaxConcurrency: 2,
			DedupeKeyExpr:  "trigger.payload.key",
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "conc", "input": map[string]any{}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot conc: %v", err)
	}
	r1, _ := svc.TriggerManual("bot-conc", map[string]any{"key": "dup"})
	r1Dup, _ := svc.TriggerManual("bot-conc", map[string]any{"key": "dup"})
	if r1.ID != r1Dup.ID {
		t.Fatalf("expected deduplicated run ID %s, got %s", r1.ID, r1Dup.ID)
	}
	_, _ = svc.TriggerManual("bot-conc", map[string]any{"key": "k2"})
	_, _ = svc.TriggerManual("bot-conc", map[string]any{"key": "k3"})
	_, _ = svc.TriggerManual("bot-conc", map[string]any{"key": "k4"})

	waitUntil(t, 2*time.Second, func() bool {
		runs, _ := svc.ListRuns("bot-conc", 10)
		done := 0
		for _, r := range runs {
			if r.Status == RunCompleted {
				done++
			}
		}
		return done == 4
	})
	if maxSeen.Load() > 2 {
		t.Fatalf("concurrency exceeded bound 2: %d", maxSeen.Load())
	}

	// 2. Batch window & maxItems
	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-batch",
		Name:    "Batch Bot",
		Enabled: true,
		SchedulePolicy: SchedulePolicy{
			Mode:          ScheduleBatch,
			BatchMaxItems: 3,
			BatchWindowMs: 5000,
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "batch", "input": map[string]any{"count": "{{ trigger.payload.count }}"}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot batch: %v", err)
	}
	_, _ = svc.TriggerManual("bot-batch", map[string]any{"x": 1})
	_, _ = svc.TriggerManual("bot-batch", map[string]any{"x": 2})
	_, _ = svc.TriggerManual("bot-batch", map[string]any{"x": 3})

	waitUntil(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(batchPayloads) == 1
	})
	mu.Lock()
	bCount := batchPayloads[0]
	mu.Unlock()
	if bCount != 3 {
		t.Fatalf("expected batch count 3, got %d", bCount)
	}

	// 3. Reactive debounce coalescing
	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-react",
		Name:    "Reactive Bot",
		Enabled: true,
		SchedulePolicy: SchedulePolicy{
			Mode:       ScheduleReactive,
			DebounceMs: 60,
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "react", "input": map[string]any{"val": "{{ trigger.payload.val }}"}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot react: %v", err)
	}
	_, _ = svc.TriggerManual("bot-react", map[string]any{"val": "v1"})
	_, _ = svc.TriggerManual("bot-react", map[string]any{"val": "v2"})
	_, _ = svc.TriggerManual("bot-react", map[string]any{"val": "v3"})

	waitUntil(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(reactivePayloads) == 1
	})
	mu.Lock()
	rVal := reactivePayloads[0]
	mu.Unlock()
	if rVal != "v3" {
		t.Fatalf("expected coalesced reactive value v3, got %s", rVal)
	}
}

func TestEvalScheduleDueIntervalAndCron(t *testing.T) {
	var fired atomic.Int32
	svc, err := NewService(ServiceDeps{
		Hook: func(ctx context.Context, hookID string, input any) (any, error) {
			fired.Add(1)
			return "ok", nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })

	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-interval",
		Name:    "Interval Bot",
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "tr-int", Kind: "schedule", Enabled: true, Config: map[string]any{"intervalMs": 60_000}},
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "tick", "input": map[string]any{}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot interval: %v", err)
	}

	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-cron",
		Name:    "Cron Bot",
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "tr-cron", Kind: "schedule", Enabled: true, Config: map[string]any{"cron": "*/5 * * * *"}},
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "cron", "input": map[string]any{}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot cron: %v", err)
	}

	// Interval: first eval sets baseline, +30s skips, +60s fires.
	base := time.Date(2026, 6, 1, 12, 3, 0, 0, time.UTC).UnixMilli()
	svc.Scheduler.EvalScheduleDue(base)
	svc.Scheduler.EvalScheduleDue(base + 30_000)
	runs, _ := svc.ListRuns("bot-interval", 10)
	if len(runs) != 0 {
		t.Fatalf("expected 0 interval runs before 60s elapsed, got %d", len(runs))
	}
	svc.Scheduler.EvalScheduleDue(base + 60_000)
	waitUntil(t, 2*time.Second, func() bool {
		runs, _ := svc.ListRuns("bot-interval", 10)
		return len(runs) == 1 && runs[0].Status == RunCompleted
	})

	// Cron */5 * * * *: minute 04 skips, minute 05 fires once.
	m4 := time.Date(2026, 6, 1, 12, 4, 10, 0, time.UTC).UnixMilli()
	svc.Scheduler.EvalScheduleDue(m4)
	m5 := time.Date(2026, 6, 1, 12, 5, 10, 0, time.UTC).UnixMilli()
	svc.Scheduler.EvalScheduleDue(m5)
	svc.Scheduler.EvalScheduleDue(m5 + 5_000) // same minute must not double fire
	waitUntil(t, 2*time.Second, func() bool {
		runs, _ := svc.ListRuns("bot-cron", 10)
		return len(runs) == 1 && runs[0].Status == RunCompleted
	})
}

func TestCancelRunPreventsQueuedExecution(t *testing.T) {
	started1 := make(chan struct{})
	release1 := make(chan struct{})
	var count atomic.Int32
	svc, err := NewService(ServiceDeps{
		Hook: func(ctx context.Context, hookID string, input any) (any, error) {
			n := count.Add(1)
			if n == 1 {
				close(started1)
				<-release1
			}
			return "ok", nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	_ = svc.Start(context.Background())

	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-cancel-q",
		Name:    "Cancel Queue",
		Enabled: true,
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "q", "input": map[string]any{}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	r1, err := svc.TriggerManual("bot-cancel-q", nil)
	if err != nil {
		t.Fatalf("trigger r1: %v", err)
	}
	<-started1

	r2, err := svc.TriggerManual("bot-cancel-q", nil)
	if err != nil {
		t.Fatalf("trigger r2: %v", err)
	}
	if _, err := svc.CancelRun(r2.ID); err != nil {
		t.Fatalf("CancelRun r2: %v", err)
	}
	close(release1)

	waitUntil(t, 2*time.Second, func() bool {
		d1, err1 := svc.GetRunDetail(r1.ID)
		return err1 == nil && d1.Run.Status == RunCompleted
	})
	time.Sleep(50 * time.Millisecond)
	if got := count.Load(); got != 1 {
		t.Fatalf("expected cancelled queued run r2 not to execute, hook calls=%d", got)
	}
	d2, err := svc.GetRunDetail(r2.ID)
	if err != nil || d2.Run.Status != RunCancelled {
		t.Fatalf("expected r2 status cancelled, got err=%v status=%s", err, d2.Run.Status)
	}
}

func TestCancelRunDuringConcurrentSemaphoreWaitAndUpdateGuard(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	svc, err := NewService(ServiceDeps{
		Hook: func(ctx context.Context, hookID string, input any) (any, error) {
			if calls.Add(1) == 1 {
				close(started)
				<-release
			}
			return "ok", nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	_ = svc.Start(context.Background())

	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-conc-cancel",
		Name:    "Concurrent Cancel",
		Enabled: true,
		SchedulePolicy: SchedulePolicy{
			Mode:           ScheduleConcurrent,
			MaxConcurrency: 1,
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "c", "input": map[string]any{}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	r1, err := svc.TriggerManual("bot-conc-cancel", nil)
	if err != nil {
		t.Fatalf("TriggerManual r1: %v", err)
	}
	<-started

	// r2 blocks waiting on MaxConcurrency=1 semaphore.
	r2, err := svc.TriggerManual("bot-conc-cancel", nil)
	if err != nil {
		t.Fatalf("TriggerManual r2: %v", err)
	}
	if _, err := svc.CancelRun(r2.ID); err != nil {
		t.Fatalf("CancelRun r2: %v", err)
	}
	// Verify Store.UpdateRun refuses to overwrite a RunCancelled record back to RunCompleted/RunRunning.
	staleUpdate := *r2
	staleUpdate.Status = RunCompleted
	if err := svc.Store.UpdateRun(staleUpdate); err != nil {
		t.Fatalf("UpdateRun: %v", err)
	}
	afterStale, err := svc.GetRunDetail(r2.ID)
	if err != nil || afterStale.Run.Status != RunCancelled {
		t.Fatalf("expected UpdateRun guard to preserve RunCancelled, got status=%s err=%v", afterStale.Run.Status, err)
	}

	close(release)
	waitUntil(t, 2*time.Second, func() bool {
		d1, err1 := svc.GetRunDetail(r1.ID)
		return err1 == nil && d1.Run.Status == RunCompleted
	})
	time.Sleep(50 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected semaphore-cancelled r2 never to invoke hook, calls=%d", got)
	}
	d2, err := svc.GetRunDetail(r2.ID)
	if err != nil || d2.Run.Status != RunCancelled {
		t.Fatalf("expected r2 status cancelled after r1 finishes, got status=%s err=%v", d2.Run.Status, err)
	}
}

func TestCancelRunAtomicClearsLeaseAndCheckpoints(t *testing.T) {
	svc, err := NewService(ServiceDeps{
		DBFile: filepath.Join(t.TempDir(), "bots.db"),
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer func() { _ = svc.Stop() }()

	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-atomic-cancel",
		Name:    "Atomic Cancel",
		Enabled: true,
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "step_run", Type: NodeTransform, Config: map[string]any{"hookId": "h", "input": map[string]any{}}},
				{ID: "step_wait", Type: NodeTransform, Config: map[string]any{"hookId": "h", "input": map[string]any{}}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "step_run"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	run, err := svc.Store.CreateRun(BotRun{
		ID:          "run-leased",
		BotID:       "bot-atomic-cancel",
		Status:      RunRunning,
		TriggerKind: "manual",
		StartedAt:   100,
	})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	claimed, err := svc.Store.ClaimRunLease(run.ID, "lease-owner-1", 30_000)
	if err != nil || !claimed {
		t.Fatalf("ClaimRunLease: claimed=%v err=%v", claimed, err)
	}
	if err := svc.Store.UpsertCheckpoint(StepCheckpoint{RunID: run.ID, NodeID: "step_run", Status: StepRunning, StartedAt: 101}); err != nil {
		t.Fatalf("UpsertCheckpoint running: %v", err)
	}
	if err := svc.Store.UpsertCheckpoint(StepCheckpoint{RunID: run.ID, NodeID: "step_wait", Status: StepWaitingApproval, StartedAt: 102}); err != nil {
		t.Fatalf("UpsertCheckpoint waiting: %v", err)
	}

	cancelled, err := svc.CancelRun(run.ID)
	if err != nil {
		t.Fatalf("CancelRun: %v", err)
	}
	if cancelled.Status != RunCancelled || cancelled.LeaseOwner != "" || cancelled.LeaseExpires != 0 {
		t.Fatalf("unexpected cancelled run: %+v", cancelled)
	}

	det, err := svc.GetRunDetail(run.ID)
	if err != nil {
		t.Fatalf("GetRunDetail: %v", err)
	}
	if det.Run.Status != RunCancelled || det.Run.LeaseOwner != "" {
		t.Fatalf("expected cancelled with cleared lease in DB, got %+v", det.Run)
	}
	for _, cp := range det.Checkpoints {
		if cp.Status != StepFailed {
			t.Fatalf("expected checkpoint %s finalized as failed, got %s", cp.NodeID, cp.Status)
		}
	}

	// A worker can pass its preflight check just before the cancellation commits.
	for _, cp := range []StepCheckpoint{
		{RunID: run.ID, NodeID: "step_run", Status: StepRunning},
		{RunID: run.ID, NodeID: "step_wait", Status: StepWaitingApproval},
		{RunID: run.ID, NodeID: "step_new", Status: StepRunning},
		{RunID: run.ID, NodeID: "step_run", Status: StepCompleted},
	} {
		if err := svc.Store.UpsertCheckpoint(cp); !errors.Is(err, context.Canceled) {
			t.Fatalf("late checkpoint %s: expected cancellation, got %v", cp.NodeID, err)
		}
	}
	if cps, err := svc.Store.ListCheckpoints(run.ID); err != nil || len(cps) != 2 || cps[0].Status != StepFailed || cps[1].Status != StepFailed {
		t.Fatalf("late writes changed cancelled checkpoints: %+v, %v", cps, err)
	}

	// Old lease holder cannot renew or revert status back to running.
	if err := svc.Store.RenewRunLease(run.ID, "lease-owner-1", 30_000); !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("expected ErrLeaseLost on RenewRunLease, got %v", err)
	}
	stale := det.Run
	stale.Status = RunRunning
	stale.LeaseOwner = "lease-owner-1"
	if err := svc.Store.UpdateRun(stale); err != nil {
		t.Fatalf("UpdateRun stale: %v", err)
	}
	after, err := svc.GetRunDetail(run.ID)
	if err != nil || after.Run.Status != RunCancelled {
		t.Fatalf("expected cancelled preserved after stale UpdateRun, got status=%s err=%v", after.Run.Status, err)
	}
}
