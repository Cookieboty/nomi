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

	// Instantiate multi-bot Blackboard team template
	createdBots, err := svc.InstantiateTemplate("intel-blackboard-team", "")
	if err != nil || len(createdBots) != 3 {
		t.Fatalf("InstantiateTemplate intel-blackboard-team err=%v count=%d", err, len(createdBots))
	}
	board, err := svc.Blackboards.GetBoard("intel-board")
	if err != nil || board.ID != "intel-board" {
		t.Fatalf("expected intel-board created, err=%v", err)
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
}
