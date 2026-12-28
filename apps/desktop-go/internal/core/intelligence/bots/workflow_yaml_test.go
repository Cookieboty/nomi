package bots

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseWorkflowYAMLAndBuiltinEngineeringTemplates(t *testing.T) {
	yaml := `
format: 1
id: fe-be-split
name: Frontend + Backend Split
description: Parallel build with cross-review
steps:
  - id: design
    name: Design
    you_review: true
    prompt: Draft API contract
    outcomes:
      - name: Approved
        to: [frontend, backend]
  - id: frontend
    name: Frontend
    driver: claude
    worktree: true
    allowed_paths: ["packages/ui"]
    prompt: Implement UI
    outcomes:
      - name: Done
        to: review
  - id: backend
    name: Backend
    driver: codex
    worktree: true
    allowed_paths: ["apps/desktop-go"]
    prompt: Implement API
    outcomes:
      - name: Done
        to: review
  - id: review
    name: Code review
    review_of: [frontend, backend]
    max_send_backs: 2
    prompt: Review diffs
`
	tpl, ok := ParseWorkflowTemplate("acme.workflows", "workflows/fe-be.yaml", yaml)
	if !ok {
		t.Fatal("expected workflow.yaml to compile into BotTemplate")
	}
	if tpl.ID != "plugin:acme.workflows:wf:fe-be-split" || len(tpl.Bots) != 1 {
		t.Fatalf("unexpected workflow template: %+v", tpl)
	}
	nodes := tpl.Bots[0].Playbook.Nodes
	var hasGate, hasReviewOf bool
	for _, n := range nodes {
		if n.Type == NodeHITLGate && n.ID == "design_review_gate" {
			hasGate = true
		}
		if n.ID == "review" && len(configStringSlice(n.Config, "reviewOf")) == 2 {
			hasReviewOf = true
		}
	}
	if !hasGate || !hasReviewOf {
		t.Fatalf("expected HITL gate (%v) and reviewOf (%v) in compiled DAG: %+v", hasGate, hasReviewOf, nodes)
	}

	// Verify all 4 built-in engineering workflow templates pass DAG validation.
	eng := builtinEngineeringWorkflowTemplates()
	if len(eng) != 4 {
		t.Fatalf("expected 4 engineering templates, got %d", len(eng))
	}
	for _, wt := range eng {
		b := wt.Bots[0]
		b.NormalizeDefaults()
		res := ValidateDAG(b.Playbook, b.Budget, b.Capabilities)
		if !res.Valid {
			t.Fatalf("template %s invalid: %+v", wt.ID, res.Issues)
		}
	}
}

type fakeWorktreeIsolator struct {
	wtPath  string
	changed []string
	cleaned bool
}

func (f *fakeWorktreeIsolator) Create(_, _, repo string) (WorktreeHandle, error) {
	return WorktreeHandle{Path: f.wtPath, Branch: "nomi/wf-test", Repo: repo}, nil
}
func (f *fakeWorktreeIsolator) Inspect(h WorktreeHandle) (WorktreeSummary, error) {
	return WorktreeSummary{WorktreePath: h.Path, Branch: h.Branch, ChangedFiles: f.changed, DiffStat: "1 file changed", DiffPreview: "+ok"}, nil
}
func (f *fakeWorktreeIsolator) Cleanup(WorktreeHandle) error {
	f.cleaned = true
	return nil
}

func TestAgentWorktreeAllowedPathsAndReviewOf(t *testing.T) {
	root := t.TempDir()
	wt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "packages", "ui"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wt, "packages", "ui"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Path escape outside authorized repo must be denied.
	if _, _, err := narrowNodeAllowedPaths(root, []string{root}, []string{"../escape"}); err == nil {
		t.Fatal("expected traversal allowedPaths to be denied")
	}

	// Disallowed modified file inside worktree triggers cleanup + ErrActionDenied.
	isoBad := &fakeWorktreeIsolator{wtPath: wt, changed: []string{"apps/server/main.go"}}
	_, err := execAgent(context.Background(), NodeExecutorDeps{
		WorktreeIsolator: isoBad,
		Agent: func(_ context.Context, req AgentRequest) (AgentResponse, error) {
			if req.Cwd != wt {
				t.Fatalf("expected agent cwd remapped to worktree %q, got %q", wt, req.Cwd)
			}
			return AgentResponse{Summary: "edited"}, nil
		},
	}, NodeExecContext{
		Bot: BotSpec{
			ID:           "b1",
			Capabilities: CapabilityGrant{AllowedPaths: []string{root}},
		},
		Run:  &BotRun{ID: "r1", TriggerKind: "manual"},
		Node: DAGNode{ID: "n_fe", Type: NodeAgent, Config: map[string]any{"cwd": root, "worktree": true, "allowedPaths": []string{"packages/ui"}, "brief": "build"}},
		Env:  map[string]any{},
	})
	if err == nil || !isoBad.cleaned {
		t.Fatalf("expected out-of-scope file rejected and cleaned up, err=%v cleaned=%v", err, isoBad.cleaned)
	}

	// Valid worktree modification produces worktree summary, consumed by reviewOf step.
	isoOK := &fakeWorktreeIsolator{wtPath: wt, changed: []string{"packages/ui/btn.tsx"}}
	res, err := execAgent(context.Background(), NodeExecutorDeps{
		WorktreeIsolator: isoOK,
		Agent: func(_ context.Context, _ AgentRequest) (AgentResponse, error) {
			return AgentResponse{Summary: "updated button"}, nil
		},
	}, NodeExecContext{
		Bot: BotSpec{
			ID:           "b1",
			Capabilities: CapabilityGrant{AllowedPaths: []string{root}},
		},
		Run:  &BotRun{ID: "r1", TriggerKind: "manual"},
		Node: DAGNode{ID: "n_fe", Type: NodeAgent, Config: map[string]any{"cwd": root, "worktree": true, "allowedPaths": []string{"packages/ui"}, "brief": "build"}},
		Env:  map[string]any{},
	})
	if err != nil {
		t.Fatalf("expected valid worktree step to succeed, got %v", err)
	}
	outMap := res.Output.(map[string]any)
	wtSum, ok := outMap["worktree"].(WorktreeSummary)
	if !ok || wtSum.Branch != "nomi/wf-test" {
		t.Fatalf("expected worktree summary in output, got %+v", outMap)
	}

	var gotBrief string
	_, err = execAgent(context.Background(), NodeExecutorDeps{
		Agent: func(_ context.Context, req AgentRequest) (AgentResponse, error) {
			gotBrief = req.Brief
			return AgentResponse{Summary: "looks good"}, nil
		},
	}, NodeExecContext{
		Bot: BotSpec{
			ID:           "b1",
			Capabilities: CapabilityGrant{AllowedPaths: []string{root}},
		},
		Run:  &BotRun{ID: "r1", TriggerKind: "manual"},
		Node: DAGNode{ID: "n_rev", Type: NodeAgent, Config: map[string]any{"cwd": root, "reviewOf": []string{"n_fe"}, "brief": "Review"}},
		Env: map[string]any{
			"steps": map[string]any{
				"n_fe": map[string]any{
					"output": map[string]any{
						"summary": "updated button",
						"worktree": map[string]any{
							"branch":      "nomi/wf-test",
							"diffStat":    "1 file changed",
							"diffPreview": "+export const Btn = () => null",
						},
					},
				},
			},
		},
	})
	if err != nil || !strings.Contains(gotBrief, "Cross-Review Target: `n_fe`") || !strings.Contains(gotBrief, "Btn = () => null") {
		t.Fatalf("expected reviewOf context in brief, err=%v brief=%q", err, gotBrief)
	}
}
