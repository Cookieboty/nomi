package bots

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := NewStore("", nil)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestEngineRouterLLMAndLedger(t *testing.T) {
	s := newTestStore(t)
	var llmCalls atomic.Int32
	eng := NewEngine(EngineDeps{
		Store: s,
		LLM: func(ctx context.Context, req LLMRequest) (LLMResponse, error) {
			llmCalls.Add(1)
			return LLMResponse{
				Output: map[string]any{"summary": "Triaged: " + req.Prompt},
				Usage:  RunUsage{InputTokens: 10, OutputTokens: 5, TotalTokens: 15, CostUsd: 0.001},
			}, nil
		},
	})

	bot := BotSpec{
		ID:      "bot-router",
		Name:    "Router Bot",
		Enabled: true,
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{
					ID:   "rt",
					Type: NodeRouter,
					Config: map[string]any{
						"routes": []any{
							map[string]any{"port": "bug", "condition": `trigger.payload.kind == "bug"`},
							map[string]any{"port": "feature", "condition": `trigger.payload.kind == "feature"`},
						},
						"defaultPort": "other",
					},
				},
				{
					ID:     "llm_bug",
					Type:   NodeLLM,
					Config: map[string]any{"prompt": "{{ trigger.payload.title }}"},
				},
				{
					ID:     "tx_feat",
					Type:   NodeTransform,
					Config: map[string]any{"template": "feature-ignored"},
				},
				{
					ID:   "led",
					Type: NodeLedgerOp,
					Config: map[string]any{
						"op":        "upsert",
						"entityKey": "item-{{ trigger.payload.id }}",
						"status":    "triaged",
						"title":     "{{ steps.llm_bug.output.summary }}",
					},
				},
			},
			Edges: []DAGEdge{
				{ID: "e1", Source: "tr", Target: "rt"},
				{ID: "e2", Source: "rt", SourceHandle: "bug", Target: "llm_bug"},
				{ID: "e3", Source: "rt", SourceHandle: "feature", Target: "tx_feat"},
				{ID: "e4", Source: "llm_bug", Target: "led"},
			},
		},
	}
	if _, err := s.UpsertBot(bot); err != nil {
		t.Fatalf("UpsertBot: %v", err)
	}
	run, err := s.CreateRun(BotRun{
		ID:             "run-r1",
		BotID:          bot.ID,
		Status:         RunQueued,
		TriggerKind:    "webhook",
		TriggerPayload: map[string]any{"id": "101", "kind": "bug", "title": "Crash on save"},
	})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}

	doneRun, err := eng.Execute(context.Background(), bot, run)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if doneRun.Status != RunCompleted || llmCalls.Load() != 1 || doneRun.Usage.TotalTokens != 15 {
		t.Fatalf("unexpected run state: %+v calls=%d", doneRun, llmCalls.Load())
	}

	cpFeat, err := s.GetCheckpoint(run.ID, "tx_feat")
	if err != nil || cpFeat.Status != StepSkipped {
		t.Fatalf("expected tx_feat skipped, got %+v err=%v", cpFeat, err)
	}

	rec, err := s.GetLedger(bot.ID, "item-101")
	if err != nil || rec.Status != "triaged" || rec.Title != "Triaged: Crash on save" {
		t.Fatalf("unexpected ledger record: %+v err=%v", rec, err)
	}
}

func TestEngineCheckpointResumeAndReplay(t *testing.T) {
	s := newTestStore(t)
	var step1Calls, step2Calls atomic.Int32
	eng := NewEngine(EngineDeps{
		Store: s,
		LLM: func(ctx context.Context, req LLMRequest) (LLMResponse, error) {
			if req.NodeID == "step1" {
				step1Calls.Add(1)
				return LLMResponse{Output: map[string]any{"val": "fresh-1"}}, nil
			}
			step2Calls.Add(1)
			return LLMResponse{Output: map[string]any{"final": req.Prompt}}, nil
		},
	})

	bot := BotSpec{
		ID:      "bot-cp",
		Name:    "Checkpoint Bot",
		Enabled: true,
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "step1", Type: NodeLLM, Config: map[string]any{"prompt": "one"}},
				{ID: "step2", Type: NodeLLM, Config: map[string]any{"prompt": "from:{{ steps.step1.output.val }}"}},
			},
			Edges: []DAGEdge{
				{ID: "e1", Source: "tr", Target: "step1"},
				{ID: "e2", Source: "step1", Target: "step2"},
			},
		},
	}
	_, _ = s.UpsertBot(bot)

	// Pre-populate trigger and step1 checkpoints to simulate crash before step2.
	run, _ := s.CreateRun(BotRun{ID: "run-resume", BotID: bot.ID, Status: RunRunning, TriggerKind: "manual"})
	_ = s.UpsertCheckpoint(StepCheckpoint{RunID: run.ID, NodeID: "tr", Status: StepCompleted, Output: map[string]any{"kind": "manual"}})
	_ = s.UpsertCheckpoint(StepCheckpoint{RunID: run.ID, NodeID: "step1", Status: StepCompleted, Output: map[string]any{"val": "cached-1"}})

	if err := eng.RecoverRunningRuns(context.Background()); err != nil {
		t.Fatalf("RecoverRunningRuns: %v", err)
	}
	if step1Calls.Load() != 0 || step2Calls.Load() != 1 {
		t.Fatalf("expected step1=0 step2=1 on recovery, got step1=%d step2=%d", step1Calls.Load(), step2Calls.Load())
	}
	cp2, _ := s.GetCheckpoint(run.ID, "step2")
	outMap, _ := cp2.Output.(map[string]any)
	if outMap["final"] != "from:cached-1" {
		t.Fatalf("expected cached-1 input in step2, got %+v", cp2.Output)
	}

	// Replay from step2 must NOT re-call step1 either, only step2.
	replayed, err := eng.ReplayFromStep(context.Background(), run.ID, "step2")
	if err != nil {
		t.Fatalf("ReplayFromStep: %v", err)
	}
	if replayed.Status != RunCompleted || step1Calls.Load() != 0 || step2Calls.Load() != 2 {
		t.Fatalf("expected step1=0 step2=2 after replay, got step1=%d step2=%d status=%s", step1Calls.Load(), step2Calls.Load(), replayed.Status)
	}
}

func TestEngineParallelMapAndEvaluatorLoop(t *testing.T) {
	s := newTestStore(t)
	var evalAttempt atomic.Int32
	eng := NewEngine(EngineDeps{
		Store: s,
		LLM: func(ctx context.Context, req LLMRequest) (LLMResponse, error) {
			if req.Prompt == "evaluate" {
				n := evalAttempt.Add(1)
				return LLMResponse{
					Output: map[string]any{
						"passed":   n >= 2,
						"feedback": fmt.Sprintf("attempt-%d", n),
					},
				}, nil
			}
			return LLMResponse{Output: "gen:" + req.Prompt}, nil
		},
	})

	bot := BotSpec{
		ID:      "bot-par-eval",
		Name:    "Parallel & Eval",
		Enabled: true,
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{
					ID:   "pm",
					Type: NodeParallelMap,
					Config: map[string]any{
						"itemsExpr":      "trigger.payload.docs",
						"maxConcurrency": 2,
						"subNodeType":    NodeTransform,
						"subConfig":      map[string]any{"template": "doc:{{ item }}"},
					},
				},
				{
					ID:   "ev_pass",
					Type: NodeEvaluatorLoop,
					Config: map[string]any{
						"maxIterations": 4,
						"generator":     map[string]any{"prompt": "draft-{{ loop.iteration }}-{{ loop.feedback }}"},
						"evaluator":     map[string]any{"prompt": "evaluate"},
					},
				},
				{
					ID:   "ev_exhaust",
					Type: NodeEvaluatorLoop,
					Config: map[string]any{
						"maxIterations": 2,
						"generator":     map[string]any{"prompt": "never"},
						"evaluator":     map[string]any{"prompt": "always-fail"},
						"passCondition": "evaluation == true",
					},
				},
			},
			Edges: []DAGEdge{
				{ID: "e1", Source: "tr", Target: "pm"},
				{ID: "e2", Source: "pm", SourceHandle: "joined", Target: "ev_pass"},
				{ID: "e3", Source: "pm", SourceHandle: "joined", Target: "ev_exhaust"},
			},
		},
	}
	_, _ = s.UpsertBot(bot)
	run, _ := s.CreateRun(BotRun{
		ID:             "run-pe",
		BotID:          bot.ID,
		Status:         RunQueued,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"docs": []any{"a", "b", "c"}},
	})
	resRun, err := eng.Execute(context.Background(), bot, run)
	if err != nil || resRun.Status != RunCompleted {
		t.Fatalf("Execute err=%v run=%+v", err, resRun)
	}

	cpPM, _ := s.GetCheckpoint(run.ID, "pm")
	pmOut := cpPM.Output.(map[string]any)
	items := pmOut["items"].([]any)
	if len(items) != 3 || items[0] != "doc:a" || items[2] != "doc:c" {
		t.Fatalf("unexpected parallel_map order/result: %+v", pmOut)
	}

	cpPass, _ := s.GetCheckpoint(run.ID, "ev_pass")
	if cpPass.SelectedPorts[0] != "passed" {
		t.Fatalf("expected passed port, got %v", cpPass.SelectedPorts)
	}
	cpEx, _ := s.GetCheckpoint(run.ID, "ev_exhaust")
	if cpEx.SelectedPorts[0] != "exhausted" {
		t.Fatalf("expected exhausted port, got %v", cpEx.SelectedPorts)
	}
}

func TestEngineDurableHITLAndTaintEscalation(t *testing.T) {
	s := newTestStore(t)
	var calledAction map[string]any
	eng := NewEngine(EngineDeps{
		Store: s,
		Connector: func(ctx context.Context, req ConnectorRequest) (ConnectorResponse, error) {
			calledAction = req.Params
			return ConnectorResponse{Output: map[string]any{"sent": true}}, nil
		},
	})

	// Rule marks email.send as auto, WITHOUT allowWhenTainted, so external email trigger MUST force HITL approval.
	bot := BotSpec{
		ID:      "bot-hitl",
		Name:    "Tainted HITL Bot",
		Enabled: true,
		Capabilities: CapabilityGrant{
			Connections: []ConnectionGrant{{ConnectionID: "conn-mail", Capabilities: []string{"email.send"}}},
			SafeOutputs: []SafeOutputRule{
				{Action: "email.send", Mode: SafeModeAuto, AllowWhenTainted: true},
			},
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{
					ID:   "send",
					Type: NodeConnectorAction,
					Config: map[string]any{
						"connectionId": "conn-mail",
						"action":       "email.send",
						"params":       map[string]any{"to": "user@example.com", "subject": "{{ trigger.payload.sub }}"},
					},
				},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "send"}},
		},
	}
	_, _ = s.UpsertBot(bot)
	run, _ := s.CreateRun(BotRun{
		ID:                  "run-hitl",
		BotID:               bot.ID,
		Status:              RunQueued,
		TriggerKind:         "email",
		TaintedFromExternal: true,
		TriggerPayload:      map[string]any{"sub": "Hello"},
	})

	pausedRun, err := eng.Execute(context.Background(), bot, run)
	if err != nil {
		t.Fatalf("Execute pause expected nil err, got %v", err)
	}
	if pausedRun.Status != RunWaitingApproval {
		t.Fatalf("expected waiting_approval, got %s", pausedRun.Status)
	}
	if calledAction != nil {
		t.Fatalf("connector should not execute before HITL approval")
	}

	items, err := s.ListInbox(bot.ID, HITLPending)
	if err != nil || len(items) != 1 {
		t.Fatalf("expected 1 inbox item, got %d err=%v", len(items), err)
	}

	resumedRun, err := eng.ResolveHITL(context.Background(), items[0].ID, HITLResolution{
		Action:  HITLActionEditPayload,
		Payload: map[string]any{"subject": "Edited Subject"},
	})
	if err != nil || resumedRun.Status != RunCompleted {
		t.Fatalf("ResolveHITL failed: err=%v status=%s", err, resumedRun.Status)
	}
	if calledAction == nil || calledAction["subject"] != "Edited Subject" {
		t.Fatalf("expected edited payload passed to connector, got %+v", calledAction)
	}

	// Test Abort flow on hitl_gate
	gateBot := BotSpec{
		ID:      "bot-gate",
		Name:    "Gate Bot",
		Enabled: true,
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "gate", Type: NodeHITLGate, Config: map[string]any{"title": "Confirm delete"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "gate"}},
		},
	}
	_, _ = s.UpsertBot(gateBot)
	gateRun, _ := s.CreateRun(BotRun{ID: "run-gate", BotID: gateBot.ID, Status: RunQueued, TriggerKind: "manual"})
	_, _ = eng.Execute(context.Background(), gateBot, gateRun)
	gateInbox, _ := s.ListInbox(gateBot.ID, HITLPending)
	aborted, err := eng.ResolveHITL(context.Background(), gateInbox[0].ID, HITLResolution{Action: HITLActionAbort})
	if err != nil || aborted.Status != RunCancelled {
		t.Fatalf("expected cancelled on abort, got err=%v status=%s", err, aborted.Status)
	}
}

func TestEngineBudgetAndHopLimit(t *testing.T) {
	s := newTestStore(t)
	eng := NewEngine(EngineDeps{Store: s})
	bot := BotSpec{
		ID:      "bot-budget",
		Name:    "Budget Bot",
		Enabled: true,
		Budget:  BudgetPolicy{MaxStepsPerRun: 30, MaxLoopIterations: 5, MaxHops: 3},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{{ID: "tr", Type: NodeTrigger}},
		},
	}
	_, _ = s.UpsertBot(bot)
	run, _ := s.CreateRun(BotRun{ID: "run-hop", BotID: bot.ID, Status: RunQueued, TriggerKind: "bot_event", HopCount: 4})
	failed, err := eng.Execute(context.Background(), bot, run)
	if !errors.Is(err, ErrLoopLimitExceeded) || failed.Status != RunFailed {
		t.Fatalf("expected ErrLoopLimitExceeded and failed status, got err=%v status=%s", err, failed.Status)
	}
}

func TestExprEdgeCasesAndNormalizeLiveOutputs(t *testing.T) {
	env := map[string]any{
		"a":       1,
		"b":       2,
		"c":       3,
		"strNum":  "007",
		"nanStr":  "NaN",
		"nilStr":  "<nil>",
		"payload": map[string]any{"quoted": `say "hi" && ok`},
	}
	if ok, err := EvalCondition(`(a == 9 || b == 2) && c == 3`, env); err != nil || !ok {
		t.Fatalf("expected parens expression true, got ok=%v err=%v", ok, err)
	}
	if ok, err := EvalCondition(`strNum == "7"`, env); err != nil || ok {
		t.Fatalf("expected \"007\" != \"7\", got ok=%v err=%v", ok, err)
	}
	if ok, err := EvalCondition(`nanStr == "NaN"`, env); err != nil || !ok {
		t.Fatalf("expected \"NaN\" == \"NaN\", got ok=%v err=%v", ok, err)
	}
	if ok, err := EvalCondition(`nilStr == null`, env); err != nil || ok {
		t.Fatalf("expected \"<nil>\" != null, got ok=%v err=%v", ok, err)
	}
	if ok, err := EvalCondition(`missing.nested == null`, env); err != nil || !ok {
		t.Fatalf("expected missing path == null true, got ok=%v err=%v", ok, err)
	}
	// Live struct normalization lets ResolvePath read LedgerRecord & BlackboardEntry immediately.
	norm := normalizeJSONValue(LedgerRecord{BotID: "b1", EntityKey: "k1", Status: "open"})
	if val, ok := ResolvePath("status", map[string]any{"status": norm.(map[string]any)["status"]}); !ok || val != "open" {
		t.Fatalf("expected normalized LedgerRecord field accessible, got %v ok=%v", val, ok)
	}
}

func TestEngineSkipsDisconnectedNodesAndCancelsInFlight(t *testing.T) {
	started := make(chan struct{})
	svc, err := NewService(ServiceDeps{
		Hook: func(ctx context.Context, hookID string, input any) (any, error) {
			if hookID == "slow" {
				close(started)
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return map[string]any{"ran": true}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	_ = svc.Start(context.Background())

	bot, err := svc.CreateBot(BotSpec{
		ID:      "bot-cancel",
		Name:    "Cancel & Skip Bot",
		Enabled: true,
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "hk", Type: NodeTransform, Config: map[string]any{"hookId": "slow"}},
				{ID: "draft_orphan", Type: NodeTransform, Config: map[string]any{"hookId": "orphan"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "hk"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	run, err := svc.TriggerManual(bot.ID, map[string]any{"x": 1})
	if err != nil {
		t.Fatalf("TriggerManual: %v", err)
	}
	<-started
	if _, err := svc.CancelRun(run.ID); err != nil {
		t.Fatalf("CancelRun: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		det, err := svc.GetRunDetail(run.ID)
		if err != nil || det.Run.Status != RunCancelled {
			return false
		}
		for _, cp := range det.Checkpoints {
			if cp.NodeID == "draft_orphan" && cp.Status == StepSkipped {
				return true
			}
		}
		return false
	})
}

func TestExecAgentEnforcesAllowedToolsWhenConfigToolsOmitted(t *testing.T) {
	var seenTools []string
	toolsNil := false
	svc, err := NewService(ServiceDeps{
		Agent: func(ctx context.Context, req AgentRequest) (AgentResponse, error) {
			toolsNil = req.Tools == nil
			seenTools = append([]string(nil), req.Tools...)
			return AgentResponse{Summary: "ok"}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	_ = svc.Start(context.Background())

	_, err = svc.CreateBot(BotSpec{
		ID:      "bot-agent-tools",
		Name:    "Agent Tools Guard",
		Enabled: true,
		Capabilities: CapabilityGrant{
			AllowedPaths: []string{t.TempDir()},
			AllowedTools: []string{"read_file", "grep_search"},
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "ag", Type: NodeAgent, Config: map[string]any{"brief": "inspect repo"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "ag"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	run, err := svc.TriggerManual("bot-agent-tools", nil)
	if err != nil {
		t.Fatalf("TriggerManual: %v", err)
	}
	waitUntil(t, 2*time.Second, func() bool {
		det, err := svc.GetRunDetail(run.ID)
		return err == nil && det.Run.Status == RunCompleted
	})
	if toolsNil || len(seenTools) != 2 || seenTools[0] != "read_file" {
		t.Fatalf("expected AllowedTools forwarded non-nil to AgentRunner, got nil=%v tools=%v", toolsNil, seenTools)
	}
}
