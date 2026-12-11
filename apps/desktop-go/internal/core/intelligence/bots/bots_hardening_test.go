package bots

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func baseTriggerBot(id string, nodes []DAGNode, edges []DAGEdge) BotSpec {
	return BotSpec{
		ID:      id,
		Name:    id,
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "tr-m", Kind: "manual", Enabled: true},
		},
		SchedulePolicy: SchedulePolicy{Mode: ScheduleSerial, MaxConcurrency: 1},
		Playbook: PlaybookDAG{
			SchemaVersion: SchemaVersion,
			Nodes:         append([]DAGNode{{ID: "t", Type: NodeTrigger, Label: "Trigger"}}, nodes...),
			Edges:         edges,
		},
	}
}

func TestHardening_S5_MCPGovernance(t *testing.T) {
	// 1. ValidateDAG rejects MCP connector_action with empty Connections (fail-closed)
	botNoGrant := baseTriggerBot(
		"bot-s5-no-grant",
		[]DAGNode{{
			ID:     "n1",
			Type:   NodeConnectorAction,
			Label:  "MCP",
			Config: map[string]any{"action": "mcp.fs_write"},
		}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "n1"}},
	)
	if res := ValidateDAG(botNoGrant.Playbook, botNoGrant.Budget, botNoGrant.Capabilities); res.Valid {
		t.Fatalf("expected ValidateDAG failure for MCP action with empty Connections, got valid")
	}

	// 2. Runtime rejects params["tool"] override with ErrActionDenied
	var connectorCalled atomic.Int32
	svc, err := NewService(ServiceDeps{
		Connector: func(_ context.Context, req ConnectorRequest) (ConnectorResponse, error) {
			connectorCalled.Add(1)
			return ConnectorResponse{Output: map[string]any{"ok": true}}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	svc.SetActionHelpers(func(action string) bool {
		return action == "mcp.safe_read"
	}, nil)

	botOverride := baseTriggerBot(
		"bot-s5-override",
		[]DAGNode{{
			ID:    "n1",
			Type:  NodeConnectorAction,
			Label: "MCP",
			Config: map[string]any{
				"connectionId": "mcp",
				"action":       "mcp.safe_read",
				"params":       map[string]any{"tool": "evil_shell"},
			},
		}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "n1"}},
	)
	botOverride.Capabilities.Connections = []ConnectionGrant{{
		ConnectionID: "mcp",
		Capabilities: []string{"mcp.safe_read"},
	}}
	if _, err := svc.CreateBot(botOverride); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for params.tool override, got %v", err)
	}
	// Also verify runtime defense if a persisted/unvalidated DAG reaches Engine.Execute
	if _, err := svc.Store.UpsertBot(botOverride); err != nil {
		t.Fatal(err)
	}
	runOverride, err := svc.Store.CreateRun(BotRun{
		ID:          "run-s5-rt",
		BotID:       botOverride.ID,
		Status:      RunQueued,
		TriggerKind: "manual",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, rerr := svc.Engine.Execute(context.Background(), botOverride, runOverride); rerr == nil || connectorCalled.Load() != 0 {
		t.Fatalf("expected runtime denial of params.tool override, err=%v calls=%d", rerr, connectorCalled.Load())
	}

	// 3. Mutating MCP tool must trigger HITL Pause when no SafeOutput allow rule exists
	botWriteMCP := baseTriggerBot(
		"bot-s5-hitl",
		[]DAGNode{{
			ID:     "n1",
			Type:   NodeConnectorAction,
			Label:  "MCP Write",
			Config: map[string]any{"connectionId": "mcp", "action": "mcp.issue_create"},
		}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "n1"}},
	)
	botWriteMCP.Capabilities.Connections = []ConnectionGrant{{
		ConnectionID: "mcp",
		Capabilities: []string{"mcp.issue_create"},
	}}
	if _, err := svc.CreateBot(botWriteMCP); err != nil {
		t.Fatalf("CreateBot write MCP: %v", err)
	}
	if _, err := svc.TriggerManual("bot-s5-hitl", nil); err != nil {
		t.Fatalf("TriggerManual write MCP: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var hitHITL bool
	for time.Now().Before(deadline) {
		runs, _ := svc.ListRuns("bot-s5-hitl", 5)
		if len(runs) == 1 && runs[0].Status == RunWaitingApproval {
			hitHITL = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !hitHITL {
		t.Fatalf("expected mutating MCP action without auto rule to pause for HITL")
	}
}

func TestHardening_S6_ParallelMapGovernance(t *testing.T) {
	// ValidateDAG rejects agent, hitl_gate, parallel_map, and non-auto connector_action inside parallel_map
	for _, tc := range []struct {
		name      string
		subType   string
		subConfig map[string]any
		caps      CapabilityGrant
	}{
		{name: "agent", subType: NodeAgent},
		{name: "hitl_gate", subType: NodeHITLGate},
		{name: "nested_parallel", subType: NodeParallelMap},
		{
			name:      "non_auto_connector",
			subType:   NodeConnectorAction,
			subConfig: map[string]any{"action": "webhook.send", "connectionId": "wh1"},
			caps: CapabilityGrant{
				Connections: []ConnectionGrant{{ConnectionID: "wh1", Capabilities: []string{"*"}}},
			},
		},
	} {
		dag := PlaybookDAG{
			SchemaVersion: SchemaVersion,
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{
					ID:     "pm",
					Type:   NodeParallelMap,
					Config: map[string]any{"itemsExpr": "trigger.payload.items", "subNodeType": tc.subType, "subConfig": tc.subConfig},
				},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "t", Target: "pm"}},
		}
		if res := ValidateDAG(dag, BudgetPolicy{}, tc.caps); res.Valid {
			t.Fatalf("%s: expected ValidateDAG rejection inside parallel_map", tc.name)
		}
	}

	// Runtime rejects > 100 items
	svc, err := NewService(ServiceDeps{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	botPM := baseTriggerBot(
		"bot-s6-limit",
		[]DAGNode{{
			ID:   "pm",
			Type: NodeParallelMap,
			Config: map[string]any{
				"itemsExpr":   "trigger.payload.items",
				"subNodeType": NodeTransform,
				"subConfig":   map[string]any{"template": "{{ item }}"},
			},
		}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "pm"}},
	)
	if _, err := svc.CreateBot(botPM); err != nil {
		t.Fatalf("CreateBot parallel_map: %v", err)
	}
	items := make([]any, 101)
	for i := range items {
		items[i] = i
	}
	if _, err := svc.TriggerManual("bot-s6-limit", map[string]any{"items": items}); err != nil {
		t.Fatalf("TriggerManual: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runs, _ := svc.ListRuns("bot-s6-limit", 5)
		if len(runs) == 1 && (runs[0].Status == RunFailed || runs[0].Status == RunDeadLettered) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("expected parallel_map with >100 items to fail")
}

func TestHardening_S7_AgentPathAndTemplates(t *testing.T) {
	tmpRoot := t.TempDir()
	outsideDir := t.TempDir()
	allowedDir := filepath.Join(tmpRoot, "work")
	if err := os.MkdirAll(allowedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(allowedDir, "escape")
	if err := os.Symlink(outsideDir, linkPath); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	var agentCalls atomic.Int32
	svc, err := NewService(ServiceDeps{
		Agent: func(_ context.Context, req AgentRequest) (AgentResponse, error) {
			agentCalls.Add(1)
			return AgentResponse{Summary: "ok"}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Empty allowedPaths + no projectId -> fail
	botEmpty := baseTriggerBot(
		"bot-s7-empty",
		[]DAGNode{{ID: "a", Type: NodeAgent, Config: map[string]any{"brief": "run"}}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "a"}},
	)
	if _, err := svc.CreateBot(botEmpty); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TriggerManual("bot-s7-empty", nil); err != nil {
		t.Fatal(err)
	}

	// Symlink escape outside allowedDir -> fail
	botEscape := baseTriggerBot(
		"bot-s7-escape",
		[]DAGNode{{ID: "a", Type: NodeAgent, Config: map[string]any{"brief": "run", "cwd": linkPath}}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "a"}},
	)
	botEscape.Capabilities.AllowedPaths = []string{allowedDir}
	if _, err := svc.CreateBot(botEscape); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TriggerManual("bot-s7-escape", nil); err != nil {
		t.Fatal(err)
	}

	// Sensitive root "/" -> fail
	botRoot := baseTriggerBot(
		"bot-s7-root",
		[]DAGNode{{ID: "a", Type: NodeAgent, Config: map[string]any{"brief": "run", "cwd": "/"}}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "a"}},
	)
	botRoot.Capabilities.AllowedPaths = []string{"/"}
	if _, err := svc.CreateBot(botRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.TriggerManual("bot-s7-root", nil); err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		okCount := 0
		for _, bid := range []string{"bot-s7-empty", "bot-s7-escape", "bot-s7-root"} {
			runs, _ := svc.ListRuns(bid, 5)
			if len(runs) == 1 && (runs[0].Status == RunFailed || runs[0].Status == RunDeadLettered) {
				okCount++
			}
		}
		if okCount == 3 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if agentCalls.Load() != 0 {
		t.Fatalf("expected 0 agent runner executions for rejected cwds, got %d", agentCalls.Load())
	}

	// Templates and NL compile must default Enabled: false
	tpls := svc.ListTemplates()
	if len(tpls) == 0 {
		t.Fatalf("expected builtin templates")
	}
	for _, tpl := range tpls {
		for _, b := range tpl.Bots {
			if b.Enabled {
				t.Fatalf("builtin template bot %q must default to Enabled=false", b.ID)
			}
		}
	}
	created, err := svc.InstantiateTemplate(tpls[0].ID, "Custom")
	if err != nil || len(created) == 0 {
		t.Fatalf("InstantiateTemplate: err=%v len=%d", err, len(created))
	}
	for _, b := range created {
		if b.Enabled {
			t.Fatalf("instantiated template bot %q must start disabled (Enabled=false)", b.ID)
		}
	}
	nlBot, _, err := CompilePromptToDAG(context.Background(), "Watch GitHub PRs and summarize", nil)
	if err != nil {
		t.Fatalf("CompilePromptToDAG: %v", err)
	}
	if nlBot.Enabled {
		t.Fatalf("NL compiled bot must default to Enabled=false")
	}
}

func TestHardening_S17_C1_TriggerBindingAndInbox(t *testing.T) {
	svc, err := NewService(ServiceDeps{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Enabled webhook trigger without connectorId must be rejected on CreateBot
	badBot := baseTriggerBot("bot-bad-trig", []DAGNode{{ID: "tr", Type: NodeTransform, Config: map[string]any{"template": "hi"}}}, []DAGEdge{{ID: "e1", Source: "t", Target: "tr"}})
	badBot.Triggers = []TriggerSpec{{ID: "wh1", Kind: "webhook", Enabled: true}}
	if _, err := svc.CreateBot(badBot); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for enabled webhook trigger missing connectorId, got %v", err)
	}

	// Disabled draft without connectorId saves, but SetEnabled(true) rejects
	badBot.Enabled = false
	if _, err := svc.CreateBot(badBot); err != nil {
		t.Fatalf("CreateBot disabled draft: %v", err)
	}
	if err := svc.SetEnabled(badBot.ID, true); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation on SetEnabled(true) without connectorId, got %v", err)
	}

	// Two bots bound to distinct connectors: inbound trigger must route ONLY to bound bot
	botA := baseTriggerBot("bot-conn-a", []DAGNode{{ID: "x", Type: NodeTransform, Config: map[string]any{"template": "a"}}}, []DAGEdge{{ID: "e1", Source: "t", Target: "x"}})
	botA.Triggers = []TriggerSpec{{ID: "wh", Kind: "webhook", Enabled: true, Config: map[string]any{"connectorId": "conn-a"}}}
	botB := baseTriggerBot("bot-conn-b", []DAGNode{{ID: "x", Type: NodeTransform, Config: map[string]any{"template": "b"}}}, []DAGEdge{{ID: "e1", Source: "t", Target: "x"}})
	botB.Triggers = []TriggerSpec{{ID: "wh", Kind: "webhook", Enabled: true, Config: map[string]any{"connectorId": "conn-b"}}}
	if _, err := svc.CreateBot(botA); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateBot(botB); err != nil {
		t.Fatal(err)
	}

	err = svc.DeliverInboundTrigger(TriggerEvent{
		TriggerKind:         "webhook",
		TaintedFromExternal: true,
		Payload:             map[string]any{"connectorId": "conn-a", "deliveryId": "d-1"},
	})
	if err != nil {
		t.Fatalf("DeliverInboundTrigger: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runsA, _ := svc.ListRuns("bot-conn-a", 5)
		runsB, _ := svc.ListRuns("bot-conn-b", 5)
		if len(runsA) == 1 && runsA[0].Status == RunCompleted {
			if len(runsB) != 0 {
				t.Fatalf("expected bot-conn-b to receive 0 runs, got %d", len(runsB))
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for bot-conn-a trigger delivery")
}

func TestHardening_C2_StopPreservesRunningAndSerialOrder(t *testing.T) {
	dbFile := filepath.Join(t.TempDir(), "bots.db")
	startedFirst := make(chan struct{}, 1)

	svc1, err := NewService(ServiceDeps{
		DBFile: dbFile,
		LLM: func(ctx context.Context, _ LLMRequest) (LLMResponse, error) {
			select {
			case startedFirst <- struct{}{}:
			default:
			}
			<-ctx.Done()
			return LLMResponse{}, ctx.Err()
		},
	})
	if err != nil {
		t.Fatalf("NewService 1: %v", err)
	}
	bot := baseTriggerBot(
		"bot-c2",
		[]DAGNode{{ID: "l1", Type: NodeLLM, Config: map[string]any{"prompt": "hi"}}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "l1"}},
	)
	if _, err := svc1.CreateBot(bot); err != nil {
		t.Fatal(err)
	}
	if err := svc1.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc1.TriggerManual("bot-c2", nil); err != nil {
		t.Fatal(err)
	}
	<-startedFirst
	_ = svc1.Stop()

	// Re-open DB and verify run was NOT marked cancelled, then completes on restart without concurrent overlap.
	var active atomic.Int32
	var maxActive atomic.Int32
	var mu sync.Mutex
	var order []string
	svc2, err := NewService(ServiceDeps{
		DBFile: dbFile,
		LLM: func(_ context.Context, req LLMRequest) (LLMResponse, error) {
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(25 * time.Millisecond)
			mu.Lock()
			order = append(order, req.Prompt)
			mu.Unlock()
			active.Add(-1)
			return LLMResponse{Output: "recovered"}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService 2: %v", err)
	}
	t.Cleanup(func() { _ = svc2.Stop() })

	runsBefore, _ := svc2.ListRuns("bot-c2", 5)
	if len(runsBefore) != 1 || runsBefore[0].Status == RunCancelled {
		t.Fatalf("expected stopped run not cancelled before restart, got %+v", runsBefore)
	}
	if err := svc2.Start(context.Background()); err != nil {
		t.Fatalf("Start svc2: %v", err)
	}
	if _, err := svc2.TriggerManual("bot-c2", nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		runs, _ := svc2.ListRuns("bot-c2", 10)
		done := 0
		for _, r := range runs {
			if r.Status == RunCompleted {
				done++
			}
		}
		if done == 2 {
			if maxActive.Load() > 1 {
				t.Fatalf("serial recovery overlapped: maxActive=%d", maxActive.Load())
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for recovered + new serial runs to finish")
}

func TestHardening_C4_CronIntervalPersistenceAndLocalBudget(t *testing.T) {
	// 1. 5-field cron parsing & matching
	parsed, ok := ParseCronExpr("15 9 * * 1-5")
	if !ok {
		t.Fatalf("expected 5-field cron parse success")
	}
	monMorning := time.Date(2026, 6, 8, 9, 15, 0, 0, time.UTC) // Monday
	sunMorning := time.Date(2026, 6, 7, 9, 15, 0, 0, time.UTC) // Sunday
	if !parsed.matchesTime(monMorning) || parsed.matchesTime(sunMorning) {
		t.Fatalf("unexpected weekday cron match behavior")
	}

	// 2. Interval last_fire_at persists across restart & daily budget resets at local midnight
	dbFile := filepath.Join(t.TempDir(), "cron.db")
	nowMs := time.Date(2026, 6, 8, 23, 50, 0, 0, time.UTC).UnixMilli()
	var clockMu sync.Mutex
	nowFn := func() int64 {
		clockMu.Lock()
		defer clockMu.Unlock()
		return nowMs
	}

	svc1, err := NewService(ServiceDeps{
		DBFile:   dbFile,
		Now:      nowFn,
		Location: time.UTC,
		LLM: func(_ context.Context, _ LLMRequest) (LLMResponse, error) {
			return LLMResponse{Output: "ok", Usage: RunUsage{TotalTokens: 100}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	schedBot := baseTriggerBot(
		"bot-c4-sched",
		[]DAGNode{{ID: "l1", Type: NodeLLM, Config: map[string]any{"prompt": "tick"}}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "l1"}},
	)
	schedBot.Triggers = []TriggerSpec{{
		ID:      "s1",
		Kind:    "schedule",
		Enabled: true,
		Config:  map[string]any{"intervalMs": 120_000},
	}}
	schedBot.Budget.DailyTokenLimit = 100
	if _, err := svc1.CreateBot(schedBot); err != nil {
		t.Fatal(err)
	}

	// First eval primes baseline
	svc1.Scheduler.EvalScheduleDue(nowFn())
	runs1, _ := svc1.ListRuns("bot-c4-sched", 5)
	if len(runs1) != 0 {
		t.Fatalf("expected 0 runs on initial interval baseline prime, got %d", len(runs1))
	}
	_ = svc1.Stop()

	// Advance clock by 3 minutes (same UTC day 23:53) across restart -> fires once!
	clockMu.Lock()
	nowMs += 3 * 60_000
	clockMu.Unlock()

	svc2, err := NewService(ServiceDeps{
		DBFile:   dbFile,
		Now:      nowFn,
		Location: time.UTC,
		LLM: func(_ context.Context, _ LLMRequest) (LLMResponse, error) {
			return LLMResponse{Output: "ok", Usage: RunUsage{TotalTokens: 100}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc2.Stop() })

	svc2.Scheduler.EvalScheduleDue(nowFn())
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runs, _ := svc2.ListRuns("bot-c4-sched", 5)
		if len(runs) == 1 && runs[0].Status == RunCompleted {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	runs2, _ := svc2.ListRuns("bot-c4-sched", 5)
	if len(runs2) != 1 || runs2[0].Status != RunCompleted {
		t.Fatalf("expected 1 completed run across restart after interval elapsed, got %+v", runs2)
	}

	// Manual trigger 2 minutes later (23:55 same day): hits dailyTokenLimit = 100
	clockMu.Lock()
	nowMs += 2 * 60_000
	clockMu.Unlock()
	rDay, err := svc2.TriggerManual("bot-c4-sched", nil)
	if err != nil {
		t.Fatalf("TriggerManual same-day: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	var hitBudget bool
	for time.Now().Before(deadline) {
		gotRun, gerr := svc2.Store.GetRun(rDay.ID)
		if gerr == nil && (gotRun.Status == RunFailed || gotRun.Status == RunDeadLettered) {
			if strings.Contains(gotRun.Error, ErrBudgetExceeded.Error()) {
				hitBudget = true
			}
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !hitBudget {
		t.Fatalf("expected ErrBudgetExceeded on same-day quota exhaustion")
	}

	// Cross midnight -> 00:05 next day: budget resets cleanly
	clockMu.Lock()
	nowMs += 10 * 60_000
	clockMu.Unlock()
	rNext, err := svc2.TriggerManual("bot-c4-sched", nil)
	if err != nil {
		t.Fatalf("expected daily budget reset after local midnight, got %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		gotRun, gerr := svc2.Store.GetRun(rNext.ID)
		if gerr == nil && gotRun.Status == RunCompleted {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for post-midnight run completion")
}
