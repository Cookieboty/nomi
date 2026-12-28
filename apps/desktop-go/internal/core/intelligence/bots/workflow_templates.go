package bots

func builtinEngineeringWorkflowTemplates() []BotTemplate {
	return []BotTemplate{
		{
			ID:          "wf-feature-dev",
			Name:        "Feature Development Workflow",
			Description: "Research & plan with human approval gate, implement in an isolated Git worktree, then cross-review with a second agent.",
			Category:    "engineering",
			Source:      "builtin",
			Bots: []BotSpec{
				{
					Name:        "Feature Dev Workflow",
					Description: "Design → HITL Approval → Worktree Build → Cross-Agent Review",
					Icon:        "git-pull-request",
					Enabled:     false,
					Source:      "template:wf-feature-dev",
					Triggers:    []TriggerSpec{{ID: "tr_manual", Kind: "manual", Enabled: true}},
					Playbook: PlaybookDAG{
						SchemaVersion: 1,
						Nodes: []DAGNode{
							{ID: "n_trigger", Type: NodeTrigger, Label: "Feature Request", Position: NodePosition{X: 40, Y: 160}},
							{ID: "n_plan", Type: NodeAgent, Label: "Research & Design", Position: NodePosition{X: 280, Y: 160}, Config: map[string]any{
								"brief": "Explore the repository and write a concise implementation plan for: {{ trigger.payload.prompt }}",
							}},
							{ID: "n_gate", Type: NodeHITLGate, Label: "Approve Design", Position: NodePosition{X: 540, Y: 160}, Config: map[string]any{
								"title":   "Approve feature implementation plan",
								"summary": "{{ steps.n_plan.output.summary }}",
							}},
							{ID: "n_build", Type: NodeAgent, Label: "Implement (Worktree)", Position: NodePosition{X: 800, Y: 160}, Config: map[string]any{
								"worktree": true,
								"brief":    "Implement the approved plan cleanly with focused tests:\n{{ steps.n_plan.output.summary }}",
							}},
							{ID: "n_review", Type: NodeAgent, Label: "Cross-Agent Review", Position: NodePosition{X: 1080, Y: 160}, Config: map[string]any{
								"reviewOf": []string{"n_build"},
								"brief":    "Review the changes critically for correctness, regressions, edge cases, and missing tests.",
							}},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_plan"},
							{ID: "e2", Source: "n_plan", Target: "n_gate"},
							{ID: "e3", Source: "n_gate", SourceHandle: "approved", Target: "n_build"},
							{ID: "e4", Source: "n_build", Target: "n_review"},
						},
					},
				},
			},
		},
		{
			ID:          "wf-bugfix-regression",
			Name:        "Bug Fix & Regression Workflow",
			Description: "Reproduce and locate the root cause, fix in an isolated worktree with a regression test, then cross-review.",
			Category:    "engineering",
			Source:      "builtin",
			Bots: []BotSpec{
				{
					Name:        "Bug Fix Workflow",
					Description: "Reproduce → Isolated Fix + Test → Cross-Review → Human Sign-off",
					Icon:        "bug",
					Enabled:     false,
					Source:      "template:wf-bugfix-regression",
					Triggers:    []TriggerSpec{{ID: "tr_manual", Kind: "manual", Enabled: true}},
					Playbook: PlaybookDAG{
						SchemaVersion: 1,
						Nodes: []DAGNode{
							{ID: "n_trigger", Type: NodeTrigger, Label: "Bug Report", Position: NodePosition{X: 40, Y: 160}},
							{ID: "n_repro", Type: NodeAgent, Label: "Reproduce & Root Cause", Position: NodePosition{X: 280, Y: 160}, Config: map[string]any{
								"brief": "Locate the root cause and describe minimal reproduction steps for: {{ trigger.payload.prompt }}",
							}},
							{ID: "n_fix", Type: NodeAgent, Label: "Fix & Test (Worktree)", Position: NodePosition{X: 560, Y: 160}, Config: map[string]any{
								"worktree": true,
								"brief":    "Apply a minimal fix and add a regression test based on:\n{{ steps.n_repro.output.summary }}",
							}},
							{ID: "n_review", Type: NodeAgent, Label: "Verify Diff", Position: NodePosition{X: 840, Y: 160}, Config: map[string]any{
								"reviewOf": []string{"n_fix"},
								"brief":    "Verify that the root cause is fixed, the regression test catches the bug, and no unrelated code changed.",
							}},
							{ID: "n_gate", Type: NodeHITLGate, Label: "Confirm Fix", Position: NodePosition{X: 1120, Y: 160}, Config: map[string]any{
								"title":   "Approve bugfix and diff",
								"summary": "{{ steps.n_review.output.summary }}",
							}},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_repro"},
							{ID: "e2", Source: "n_repro", Target: "n_fix"},
							{ID: "e3", Source: "n_fix", Target: "n_review"},
							{ID: "e4", Source: "n_review", Target: "n_gate"},
						},
					},
				},
			},
		},
		{
			ID:          "wf-fullstack-parallel",
			Name:        "Parallel Frontend + Backend Workflow",
			Description: "Align API contract with human approval, build frontend and backend concurrently in separate worktrees with path scoping, then cross-review both.",
			Category:    "engineering",
			Source:      "builtin",
			Bots: []BotSpec{
				{
					Name:        "Fullstack Parallel Workflow",
					Description: "Contract Design → Approval → Parallel FE/BE Worktrees → Integration Review",
					Icon:        "layers",
					Enabled:     false,
					Source:      "template:wf-fullstack-parallel",
					Triggers:    []TriggerSpec{{ID: "tr_manual", Kind: "manual", Enabled: true}},
					Playbook: PlaybookDAG{
						SchemaVersion: 1,
						Nodes: []DAGNode{
							{ID: "n_trigger", Type: NodeTrigger, Label: "Task Spec", Position: NodePosition{X: 40, Y: 180}},
							{ID: "n_contract", Type: NodeAgent, Label: "Split Contract", Position: NodePosition{X: 280, Y: 180}, Config: map[string]any{
								"brief": "Define shared interface contracts and split frontend vs backend tasks for: {{ trigger.payload.prompt }}",
							}},
							{ID: "n_gate", Type: NodeHITLGate, Label: "Approve Contract", Position: NodePosition{X: 540, Y: 180}, Config: map[string]any{
								"title":   "Approve API contract before parallel build",
								"summary": "{{ steps.n_contract.output.summary }}",
							}},
							{ID: "n_fe", Type: NodeAgent, Label: "Frontend Worktree", Position: NodePosition{X: 820, Y: 80}, Config: map[string]any{
								"worktree":     true,
								"allowedPaths": []string{"packages"},
								"brief":        "Implement the frontend portion of:\n{{ steps.n_contract.output.summary }}",
							}},
							{ID: "n_be", Type: NodeAgent, Label: "Backend Worktree", Position: NodePosition{X: 820, Y: 280}, Config: map[string]any{
								"worktree":     true,
								"allowedPaths": []string{"apps"},
								"brief":        "Implement the backend portion of:\n{{ steps.n_contract.output.summary }}",
							}},
							{ID: "n_review", Type: NodeAgent, Label: "Integration Review", Position: NodePosition{X: 1120, Y: 180}, Config: map[string]any{
								"reviewOf": []string{"n_fe", "n_be"},
								"brief":    "Cross-review frontend and backend diffs for contract compatibility, error handling, and merge conflicts.",
							}},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_contract"},
							{ID: "e2", Source: "n_contract", Target: "n_gate"},
							{ID: "e3", Source: "n_gate", SourceHandle: "approved", Target: "n_fe"},
							{ID: "e4", Source: "n_gate", SourceHandle: "approved", Target: "n_be"},
							{ID: "e5", Source: "n_fe", Target: "n_review"},
							{ID: "e6", Source: "n_be", Target: "n_review"},
						},
					},
				},
			},
		},
		{
			ID:          "wf-pr-dual-review",
			Name:        "Dual-Agent PR Review Workflow",
			Description: "Run parallel correctness and security audits on a code change, then synthesize actionable feedback.",
			Category:    "engineering",
			Source:      "builtin",
			Bots: []BotSpec{
				{
					Name:        "Dual PR Review Workflow",
					Description: "Parallel Bug Review + Security Audit → Consolidated Findings",
					Icon:        "shield-check",
					Enabled:     false,
					Source:      "template:wf-pr-dual-review",
					Triggers:    []TriggerSpec{{ID: "tr_manual", Kind: "manual", Enabled: true}},
					Playbook: PlaybookDAG{
						SchemaVersion: 1,
						Nodes: []DAGNode{
							{ID: "n_trigger", Type: NodeTrigger, Label: "PR / Diff Input", Position: NodePosition{X: 40, Y: 180}},
							{ID: "n_bugs", Type: NodeAgent, Label: "Correctness Reviewer", Position: NodePosition{X: 320, Y: 80}, Config: map[string]any{
								"brief": "Audit the target change for logic bugs, edge cases, race conditions, and missing tests: {{ trigger.payload.prompt }}",
							}},
							{ID: "n_sec", Type: NodeAgent, Label: "Security Auditor", Position: NodePosition{X: 320, Y: 280}, Config: map[string]any{
								"brief": "Audit the target change for injection, path traversal, auth bypass, secret leakage, and SSRF risks: {{ trigger.payload.prompt }}",
							}},
							{ID: "n_summary", Type: NodeLLM, Label: "Synthesize Review", Position: NodePosition{X: 640, Y: 180}, Config: map[string]any{
								"prompt": "Merge both review reports into prioritized findings (Blocker / Major / Minor):\n\nCorrectness:\n{{ steps.n_bugs.output.summary }}\n\nSecurity:\n{{ steps.n_sec.output.summary }}",
							}},
						},
						Edges: []DAGEdge{
							{ID: "e1", Source: "n_trigger", Target: "n_bugs"},
							{ID: "e2", Source: "n_trigger", Target: "n_sec"},
							{ID: "e3", Source: "n_bugs", Target: "n_summary"},
							{ID: "e4", Source: "n_sec", Target: "n_summary"},
						},
					},
				},
			},
		},
	}
}
