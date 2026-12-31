package bots

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func boolPtr(v bool) *bool { return &v }

func TestOrthogonalCapabilityGrants(t *testing.T) {
	// Enabling personal tools (kb_search, browser_open) must keep projectOps and delegation intact.
	var gotLLM LLMRequest
	deps := NodeExecutorDeps{
		ListProjects: func() []ProjectSummary {
			return []ProjectSummary{{ID: "p1", Name: "repo", Primary: t.TempDir()}}
		},
		ResolveProjectRoot: func(id string) string {
			return t.TempDir()
		},
		LLM: func(_ context.Context, req LLMRequest) (LLMResponse, error) {
			gotLLM = req
			return LLMResponse{Output: "ok"}, nil
		},
	}

	bot := BotSpec{
		ID:      "bot-orth",
		Name:    "Release Helper",
		Enabled: true,
		Capabilities: CapabilityGrant{
			ProjectID:    "p1",
			AllowedTools: []string{"kb_search", "browser_open"},
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "tr", Type: NodeTrigger},
				{ID: "n_reply", Type: NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "tr", Target: "n_reply"}},
		},
	}

	if _, err := execLLM(context.Background(), deps, NodeExecContext{
		Bot:  bot,
		Run:  &BotRun{ID: "r1", TriggerKind: "manual", TriggerPayload: map[string]any{"message": "release"}},
		Node: bot.Playbook.Nodes[1],
	}, bot.Playbook.Nodes[1].Config); err != nil {
		t.Fatalf("execLLM failed: %v", err)
	}
	if !gotLLM.EnableProjectTools || !gotLLM.EnableDelegationTools {
		t.Fatalf("expected EnableProjectTools and EnableDelegationTools true when personal tools enabled, got proj=%v del=%v", gotLLM.EnableProjectTools, gotLLM.EnableDelegationTools)
	}
	if !slices.Equal(gotLLM.Tools, []string{"kb_search", "browser_open"}) {
		t.Fatalf("unexpected tools list: %v", gotLLM.Tools)
	}

	// Turning off projectOps / delegation toggles them independently.
	bot.Capabilities.ProjectOps = boolPtr(false)
	bot.Capabilities.Delegation = boolPtr(false)
	if _, err := execLLM(context.Background(), deps, NodeExecContext{
		Bot:  bot,
		Run:  &BotRun{ID: "r2", TriggerKind: "manual", TriggerPayload: map[string]any{"message": "release"}},
		Node: bot.Playbook.Nodes[1],
	}, bot.Playbook.Nodes[1].Config); err != nil {
		t.Fatalf("execLLM failed: %v", err)
	}
	if gotLLM.EnableProjectTools || gotLLM.EnableDelegationTools {
		t.Fatalf("expected disabled switches honored, got proj=%v del=%v", gotLLM.EnableProjectTools, gotLLM.EnableDelegationTools)
	}

	// Wave 1 blocks computer_* and validates NodeAgent drivers.
	if _, err := agentToolsForCaps(map[string]any{"tools": []string{"computer_click"}}, bot.Capabilities, true); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("expected ErrActionDenied for computer_click, got %v", err)
	}
	if _, err := execAgent(context.Background(), NodeExecutorDeps{
		Agent: func(context.Context, AgentRequest) (AgentResponse, error) { return AgentResponse{}, nil },
		ResolveProjectRoot: func(string) string {
			return t.TempDir()
		},
	}, NodeExecContext{
		Bot:  BotSpec{ID: "b", Name: "B", Capabilities: CapabilityGrant{ProjectID: "p1"}},
		Run:  &BotRun{ID: "r3", TriggerKind: "manual"},
		Node: DAGNode{ID: "ag", Type: NodeAgent, Config: map[string]any{"driver": "unknown_driver", "brief": "x"}},
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected ErrValidation for unknown driver, got %v", err)
	}
}

func TestM3ComputerCapabilityAdmissionAndIntersection(t *testing.T) {
	axOnly := CapabilityGrant{Computer: &ComputerPolicy{AllowAx: true}}
	ptrOnly := CapabilityGrant{Computer: &ComputerPolicy{AllowPointer: true}}
	bothIso := CapabilityGrant{Computer: &ComputerPolicy{AllowAx: true, AllowPointer: true, RequireIsolation: true}}

	if got := axOnly.AllowedComputerTools(true, false); !slices.Contains(got, "computer_click") || slices.Contains(got, "computer_click_xy") {
		t.Fatalf("axOnly manual should allow AX only, got %v", got)
	}
	if got := ptrOnly.AllowedComputerTools(true, false); !slices.Contains(got, "computer_click_xy") || slices.Contains(got, "computer_click") {
		t.Fatalf("ptrOnly manual should allow pointer + discovery only, got %v", got)
	}
	// Scheduled/external runs without isolation are unconditionally blocked.
	if got := axOnly.AllowedComputerTools(false, true); len(got) != 0 {
		t.Fatalf("non-isolated scheduled run must get 0 computer tools, got %v", got)
	}
	// Isolation-required runs need isolationReady=true even on manual runs, and allow scheduled clean runs when ready.
	if got := bothIso.AllowedComputerTools(true, false); len(got) != 0 {
		t.Fatalf("requireIsolation without ready sandbox must block manual run, got %v", got)
	}
	if got := bothIso.AllowedComputerTools(false, false); len(got) != 0 {
		t.Fatalf("requireIsolation without ready sandbox must block scheduled run, got %v", got)
	}
	if got := bothIso.AllowedComputerTools(false, true); !slices.Contains(got, "computer_click") || !slices.Contains(got, "computer_click_xy") {
		t.Fatalf("requireIsolation with ready sandbox should allow clean scheduled run, got %v", got)
	}
	// NodeAgent explicit cfg["tools"] intersects grantTools ∩ nodeTools.
	if got, err := agentToolsForCapsWithIsolation(map[string]any{"tools": []string{"computer_click"}}, axOnly, true, false); err != nil || !slices.Equal(got, []string{"computer_click"}) {
		t.Fatalf("expected computer_click allowed, got %v err=%v", got, err)
	}
	if _, err := agentToolsForCapsWithIsolation(map[string]any{"tools": []string{"computer_click_xy"}}, axOnly, true, false); !errors.Is(err, ErrActionDenied) {
		t.Fatalf("expected computer_click_xy denied for axOnly, got %v", err)
	}
}

func TestExecAgentInfersCliDriverAndForwardsRuntimeConfig(t *testing.T) {
	var got AgentRequest
	projDir := t.TempDir()
	node := DAGNode{
		ID:   "n_reply",
		Type: NodeAgent,
		Config: map[string]any{
			"agentId":         "claude",
			"source":          "thirdParty",
			"accountId":       "acc-1",
			"model":           "anthropic/claude-sonnet-4-6",
			"reasoningEffort": "high",
			"brief":           "check release",
		},
	}
	deps := NodeExecutorDeps{
		Agent: func(_ context.Context, req AgentRequest) (AgentResponse, error) {
			got = req
			return AgentResponse{Summary: "ok"}, nil
		},
		ResolveProjectRoot: func(string) string { return projDir },
	}
	if _, err := execAgent(context.Background(), deps, NodeExecContext{
		Bot:  BotSpec{ID: "b1", Name: "Bot", Capabilities: CapabilityGrant{ProjectID: "p1"}},
		Run:  &BotRun{ID: "r-manual", TriggerKind: "manual"},
		Node: node,
	}); err != nil {
		t.Fatalf("manual execAgent failed: %v", err)
	}
	if got.Driver != "claude" || got.Source != "thirdParty" || got.AccountID != "acc-1" || got.Model != "anthropic/claude-sonnet-4-6" || got.ReasoningEffort != "high" {
		t.Fatalf("unexpected AgentRequest: %+v", got)
	}

	got = AgentRequest{}
	if _, err := execAgent(context.Background(), deps, NodeExecContext{
		Bot:  BotSpec{ID: "b1", Name: "Bot", Capabilities: CapabilityGrant{ProjectID: "p1"}},
		Run:  &BotRun{ID: "r-sched", TriggerKind: "schedule"},
		Node: node,
	}); err != nil {
		t.Fatalf("scheduled execAgent should fall back without explicit driver, got err=%v", err)
	}
	if got.Driver != "" {
		t.Fatalf("scheduled run must not infer delegated driver, got %q", got.Driver)
	}
}

func TestAgentToolsAttachmentReadRequiresAttachmentsAndCleanManual(t *testing.T) {
	cfg := map[string]any{"tools": []string{"fs_read_text"}}
	disabled := false
	caps := CapabilityGrant{ProjectOps: &disabled}
	if _, err := agentToolsForCapsWithIsolation(cfg, caps, true, false); err == nil {
		t.Fatal("expected fs_read_text denied without projectOps or attachments")
	}
	if _, err := agentToolsForCapsWithIsolation(cfg, caps, false, false, true); err == nil {
		t.Fatal("expected fs_read_text denied on non-manual run even with attachments")
	}
	got, err := agentToolsForCapsWithIsolation(cfg, caps, true, false, true)
	if err != nil || len(got) != 1 || got[0] != "fs_read_text" {
		t.Fatalf("expected clean manual run with attachments to allow fs_read_text, got %v err=%v", got, err)
	}
}

func TestBuiltinBrowserDefaultAndOverrides(t *testing.T) {
	// Default legacy Bot ({}) enables all built-in browser tools on clean manual runs.
	var empty CapabilityGrant
	if !empty.BrowserEnabled() {
		t.Fatal("expected empty CapabilityGrant to enable built-in browser by default")
	}
	for _, tool := range BuiltinBrowserToolNames {
		if !empty.BrowserToolGranted(tool) {
			t.Fatalf("expected %s granted by default", tool)
		}
	}

	// Explicit browser=false disables built-in browser even when AllowedTools contains browser_*.
	off := false
	disabled := CapabilityGrant{Browser: &off, AllowedTools: []string{"browser_open", "browser_read"}}
	if disabled.BrowserEnabled() || disabled.BrowserToolGranted("browser_open") {
		t.Fatal("expected explicit browser=false to disable built-in browser")
	}

	// Explicit browser_* subset without Browser flag honors exact subset.
	subset := CapabilityGrant{AllowedTools: []string{"browser_read"}}
	if !subset.BrowserEnabled() || !subset.BrowserToolGranted("browser_read") || subset.BrowserToolGranted("browser_click") {
		t.Fatal("expected explicit browser_* subset to stay narrowed")
	}

	// execLLM populates DefaultBrowserTools without mutating req.Tools.
	var gotLLM LLMRequest
	deps := NodeExecutorDeps{
		LLM: func(_ context.Context, req LLMRequest) (LLMResponse, error) {
			gotLLM = req
			return LLMResponse{Output: "ok"}, nil
		},
	}
	node := DAGNode{ID: "n_reply", Type: NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}}
	if _, err := execLLM(context.Background(), deps, NodeExecContext{
		Bot:  BotSpec{ID: "b-default", Name: "Analyst", Playbook: PlaybookDAG{Nodes: []DAGNode{{ID: "tr", Type: NodeTrigger}, node}}},
		Run:  &BotRun{ID: "r1", TriggerKind: "manual", TriggerPayload: map[string]any{"message": "open page"}},
		Node: node,
	}, node.Config); err != nil {
		t.Fatalf("execLLM failed: %v", err)
	}
	if !slices.Equal(gotLLM.DefaultBrowserTools, BuiltinBrowserToolNames) {
		t.Fatalf("expected DefaultBrowserTools=%v, got %v", BuiltinBrowserToolNames, gotLLM.DefaultBrowserTools)
	}
	if len(gotLLM.Tools) != 0 {
		t.Fatalf("expected explicit Tools untouched, got %v", gotLLM.Tools)
	}
}
