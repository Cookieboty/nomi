package bots

import "testing"

func hasIssueCode(res ValidationResult, code string) bool {
	for _, iss := range res.Issues {
		if iss.Code == code {
			return true
		}
	}
	return false
}

func TestValidateDAG(t *testing.T) {
	budget := BudgetPolicy{MaxStepsPerRun: 20, MaxLoopIterations: 5, MaxHops: 5}

	t.Run("valid linear DAG", func(t *testing.T) {
		dag := PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{ID: "l", Type: NodeLedgerOp, Config: map[string]any{"op": "query"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "t", Target: "l"}},
		}
		res := ValidateDAG(dag, budget, CapabilityGrant{})
		if !res.Valid || len(res.Issues) != 0 {
			t.Fatalf("expected valid DAG with 0 issues, got %+v", res)
		}
	})

	t.Run("detects cycle", func(t *testing.T) {
		dag := PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{ID: "a", Type: NodeTransform},
				{ID: "b", Type: NodeTransform},
			},
			Edges: []DAGEdge{
				{ID: "e1", Source: "t", Target: "a"},
				{ID: "e2", Source: "a", Target: "b"},
				{ID: "e3", Source: "b", Target: "a"},
			},
		}
		res := ValidateDAG(dag, budget, CapabilityGrant{})
		if res.Valid || !hasIssueCode(res, "dag_cycle") {
			t.Fatalf("expected dag_cycle error, got %+v", res)
		}
	})

	t.Run("warns unreachable node", func(t *testing.T) {
		dag := PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{ID: "orphan", Type: NodeTransform},
			},
		}
		res := ValidateDAG(dag, budget, CapabilityGrant{})
		if !res.Valid || !hasIssueCode(res, "unreachable_node") {
			t.Fatalf("expected valid DAG with unreachable_node warning, got %+v", res)
		}
	})

	t.Run("rejects evaluator_loop out of bounds", func(t *testing.T) {
		dag := PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{ID: "ev", Type: NodeEvaluatorLoop, Config: map[string]any{"maxIterations": 25}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "t", Target: "ev"}},
		}
		res := ValidateDAG(dag, budget, CapabilityGrant{})
		if res.Valid || !hasIssueCode(res, "invalid_evaluator_loop") {
			t.Fatalf("expected invalid_evaluator_loop, got %+v", res)
		}
	})

	t.Run("rejects NeverCapabilities and wildcard connection grant", func(t *testing.T) {
		for _, act := range []string{"github.merge", "GITHUB.MERGE"} {
			dag := PlaybookDAG{
				Nodes: []DAGNode{
					{ID: "t", Type: NodeTrigger},
					{ID: "c", Type: NodeConnectorAction, Config: map[string]any{"action": act}},
				},
				Edges: []DAGEdge{{ID: "e1", Source: "t", Target: "c"}},
			}
			res := ValidateDAG(dag, budget, CapabilityGrant{Connections: []ConnectionGrant{{ConnectionID: "*"}}})
			if res.Valid || !hasIssueCode(res, "never_capability") || !hasIssueCode(res, "wildcard_connection_grant") {
				t.Fatalf("expected never_capability & wildcard_connection_grant for %s, got %+v", act, res)
			}
		}
	})

	t.Run("requires trigger node", func(t *testing.T) {
		dag := PlaybookDAG{
			Nodes: []DAGNode{{ID: "x", Type: NodeTransform}},
		}
		res := ValidateDAG(dag, budget, CapabilityGrant{})
		if res.Valid || !hasIssueCode(res, "missing_trigger") {
			t.Fatalf("expected missing_trigger error, got %+v", res)
		}
	})

	t.Run("rejects empty edge id", func(t *testing.T) {
		dag := PlaybookDAG{
			Nodes: []DAGNode{{ID: "t", Type: NodeTrigger}, {ID: "a", Type: NodeTransform}},
			Edges: []DAGEdge{{ID: "", Source: "t", Target: "a"}},
		}
		res := ValidateDAG(dag, budget, CapabilityGrant{})
		if res.Valid || !hasIssueCode(res, "empty_edge_id") {
			t.Fatalf("expected empty_edge_id error, got %+v", res)
		}
	})

	t.Run("allows blackboard_op renew", func(t *testing.T) {
		dag := PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{ID: "bb", Type: NodeBlackboardOp, Config: map[string]any{"op": "renew", "boardId": "b1", "key": "k1"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "t", Target: "bb"}},
		}
		res := ValidateDAG(dag, budget, CapabilityGrant{})
		if !res.Valid {
			t.Fatalf("expected blackboard_op renew valid, got %+v", res)
		}
	})

	t.Run("rejects wildcard allowlists and empty connection capabilities", func(t *testing.T) {
		dag := PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{ID: "c", Type: NodeConnectorAction, Config: map[string]any{"connectionId": "conn-1", "action": "github.read"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "t", Target: "c"}},
		}
		res := ValidateDAG(dag, budget, CapabilityGrant{
			AllowedTools: []string{"*"},
			Connections:  []ConnectionGrant{{ConnectionID: "conn-1", Capabilities: nil}},
		})
		if res.Valid || !hasIssueCode(res, "wildcard_capability_grant") || !hasIssueCode(res, "ungranted_connection") {
			t.Fatalf("expected wildcard_capability_grant & ungranted_connection, got %+v", res)
		}
	})
}

func TestValidateDAGRejectsNegativeComputerActionBudget(t *testing.T) {
	dag := PlaybookDAG{Nodes: []DAGNode{{ID: "t", Type: NodeTrigger}}}
	res := ValidateDAG(dag, BudgetPolicy{MaxStepsPerRun: 20, MaxHops: 5}, CapabilityGrant{Computer: &ComputerPolicy{AllowAx: true, MaxActionsPerStep: -1}})
	if res.Valid || !hasIssueCode(res, "invalid_computer_policy") {
		t.Fatalf("expected invalid_computer_policy, got %+v", res)
	}
}

func TestValidateDAGWarnsNoExecutableStepsAndChecksReachability(t *testing.T) {
	budget := BudgetPolicy{MaxStepsPerRun: 20, MaxHops: 5}

	triggerOnly := PlaybookDAG{
		Nodes: []DAGNode{{ID: "t", Type: NodeTrigger}},
	}
	res := ValidateDAG(triggerOnly, budget, CapabilityGrant{})
	if !res.Valid || !hasIssueCode(res, "no_executable_steps") {
		t.Fatalf("expected valid DAG with no_executable_steps warning for trigger-only DAG, got %+v", res)
	}
	if DAGHasExecutableSteps(triggerOnly) {
		t.Fatal("expected DAGHasExecutableSteps=false for trigger-only DAG")
	}

	disconnected := PlaybookDAG{
		Nodes: []DAGNode{
			{ID: "t", Type: NodeTrigger},
			{ID: "l", Type: NodeLLM, Config: map[string]any{"prompt": "hi"}},
		},
	}
	res = ValidateDAG(disconnected, budget, CapabilityGrant{})
	if !res.Valid || !hasIssueCode(res, "no_executable_steps") || !hasIssueCode(res, "unreachable_node") {
		t.Fatalf("expected no_executable_steps and unreachable_node warnings for disconnected DAG, got %+v", res)
	}
	if DAGHasExecutableSteps(disconnected) {
		t.Fatal("expected DAGHasExecutableSteps=false for disconnected DAG")
	}

	connected := PlaybookDAG{
		Nodes: []DAGNode{
			{ID: "t", Type: NodeTrigger},
			{ID: "l", Type: NodeLLM, Config: map[string]any{"prompt": "hi"}},
		},
		Edges: []DAGEdge{{ID: "e1", Source: "t", Target: "l"}},
	}
	res = ValidateDAG(connected, budget, CapabilityGrant{})
	if !res.Valid || hasIssueCode(res, "no_executable_steps") {
		t.Fatalf("expected no no_executable_steps warning for connected DAG, got %+v", res)
	}
	if !DAGHasExecutableSteps(connected) {
		t.Fatal("expected DAGHasExecutableSteps=true for connected DAG")
	}
}
