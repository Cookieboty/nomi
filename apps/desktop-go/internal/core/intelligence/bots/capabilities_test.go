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
