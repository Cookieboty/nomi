package bots

import (
	"context"
	"testing"
)

func TestTemplatesAndNLCompile(t *testing.T) {
	svc, err := NewService(ServiceDeps{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	_ = svc.Start(context.Background())

	tpls := svc.ListTemplates()
	if len(tpls) != 3 {
		t.Fatalf("expected 3 builtin templates, got %d", len(tpls))
	}
	for _, tpl := range tpls {
		for _, bt := range tpl.Bots {
			if res := ValidateDAG(bt.Playbook, bt.Budget, bt.Capabilities); !res.Valid {
				t.Fatalf("builtin template %s bot %s invalid DAG: %+v", tpl.ID, bt.ID, res.Issues)
			}
		}
	}

	// Instantiate multi-bot Blackboard team template (1st + 2nd must isolate boards)
	createdBots, err := svc.InstantiateTemplate("intel-blackboard-team", "")
	if err != nil || len(createdBots) != 3 {
		t.Fatalf("InstantiateTemplate intel-blackboard-team err=%v count=%d", err, len(createdBots))
	}
	board, err := svc.Blackboards.GetBoard("intel-board")
	if err != nil || board.ID != "intel-board" {
		t.Fatalf("expected intel-board created, err=%v", err)
	}
	team2, err := svc.InstantiateTemplate("intel-blackboard-team", "")
	if err != nil || len(team2) != 3 {
		t.Fatalf("2nd InstantiateTemplate err=%v count=%d", err, len(team2))
	}
	var isolatedBoardID string
	for _, n := range team2[0].Playbook.Nodes {
		if n.Type == NodeBlackboardOp {
			isolatedBoardID, _ = n.Config["boardId"].(string)
			break
		}
	}
	if isolatedBoardID == "" || isolatedBoardID == "intel-board" {
		t.Fatalf("expected isolated boardId on 2nd team instantiation, got %q", isolatedBoardID)
	}
	if b2, err := svc.Blackboards.GetBoard(isolatedBoardID); err != nil || b2.ID != isolatedBoardID {
		t.Fatalf("expected second board %s created, err=%v", isolatedBoardID, err)
	}
	for _, b := range team2 {
		for _, tr := range b.Triggers {
			if tr.Kind == "blackboard_watch" {
				if bid, _ := tr.Config["boardId"].(string); bid != isolatedBoardID {
					t.Fatalf("team2 bot %s trigger boardId=%q, want %q", b.ID, bid, isolatedBoardID)
				}
			}
		}
		for _, n := range b.Playbook.Nodes {
			if n.Type == NodeBlackboardOp {
				if bid, _ := n.Config["boardId"].(string); bid != isolatedBoardID {
					t.Fatalf("team2 bot %s node %s boardId=%q, want %q", b.ID, n.ID, bid, isolatedBoardID)
				}
			}
		}
	}

	// Plugin template registration
	svc.SetPluginTemplates([]BotTemplate{
		{
			ID:       "plug-tpl-1",
			Name:     "Plugin Starter",
			Source:   "plugin:com.example.bot",
			PluginID: "com.example.bot",
			Bots: []BotSpec{
				{
					Name:     "Plugin Bot",
					Enabled:  true,
					Source:   "plugin:com.example.bot",
					Playbook: PlaybookDAG{SchemaVersion: 1, Nodes: []DAGNode{{ID: "t", Type: NodeTrigger}}},
				},
			},
		},
	})
	if len(svc.ListTemplates()) != 4 {
		t.Fatalf("expected 4 templates with plugin template")
	}

	// NL-to-DAG heuristic fallback
	spec, val, err := CompilePromptToDAG(context.Background(), "每天检查邮件并需要我确认后保存", nil)
	if err != nil || !val.Valid || spec.Triggers[0].Kind != "email" {
		t.Fatalf("heuristic NL compile unexpected: err=%v val=%+v triggers=%+v", err, val, spec.Triggers)
	}

	// NL-to-DAG with mock LLM
	mockJSON := `{
		"name": "Webhook Alert",
		"triggers": [{"id":"tr1","kind":"webhook","enabled":true}],
		"playbook": {
			"schemaVersion": 1,
			"nodes": [
				{"id":"t1","type":"trigger","label":"WH","position":{"x":0,"y":0}},
				{"id":"l1","type":"llm","label":"Analyze","position":{"x":200,"y":0},"config":{"prompt":"check {{ trigger.payload }}"}}
			],
			"edges": [{"id":"e1","source":"t1","target":"l1"}]
		}
	}`
	spec2, val2, err := CompilePromptToDAG(context.Background(), "webhook alert", func(ctx context.Context, system, user string) (string, error) {
		return "```json\n" + mockJSON + "\n```", nil
	})
	if err != nil || !val2.Valid || spec2.Name != "Webhook Alert" {
		t.Fatalf("LLM NL compile failed: err=%v val=%+v name=%s", err, val2, spec2.Name)
	}

	// Negative word-boundary check: "approve" / "process" must NOT trigger GitHub PR match.
	spec3, _, err := CompilePromptToDAG(context.Background(), "approve release checklist and process billing", nil)
	if err != nil {
		t.Fatalf("NL compile billing: %v", err)
	}
	if spec3.Triggers[0].Kind == "github" {
		t.Fatalf("word-boundary failed: got github trigger for non-PR prompt")
	}

	// Filewatch keyword check.
	spec4, _, err := CompilePromptToDAG(context.Background(), "filewatch local repository changes", nil)
	if err != nil || spec4.Triggers[0].Kind != "filewatch" {
		t.Fatalf("expected filewatch trigger, got %+v err=%v", spec4.Triggers, err)
	}
}
