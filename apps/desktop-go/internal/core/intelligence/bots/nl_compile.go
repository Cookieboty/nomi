package bots

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
)

type PromptCompleteFunc func(ctx context.Context, system, user string) (string, error)

// CompilePromptToDAG compiles a natural-language Bot description into a validated PlaybookDAG BotSpec.
// If complete is nil or returns non-JSON, it gracefully produces a deterministic valid playbook.
func CompilePromptToDAG(ctx context.Context, prompt string, complete PromptCompleteFunc) (BotSpec, ValidationResult, error) {
	prompt = strings.TrimSpace(prompt)
	if complete != nil && prompt != "" {
		sys := `You are a Bot DAG compiler for Nomi. Output ONLY raw JSON matching:
{
  "name": "...",
  "description": "...",
  "schedulePolicy": { "mode": "serial|concurrent|batch|reactive", "maxConcurrency": 3 },
  "triggers": [{ "id": "tr1", "kind": "manual|webhook|github|email|schedule|blackboard_watch", "enabled": true }],
  "playbook": {
    "schemaVersion": 1,
    "nodes": [{ "id": "n1", "type": "trigger|router|parallel_map|evaluator_loop|hitl_gate|llm|agent|connector_action|transform|ledger_op|blackboard_op|emit_event", "label": "...", "position": {"x": 80, "y": 140}, "config": {} }],
    "edges": [{ "id": "e1", "source": "n1", "sourceHandle": "", "target": "n2", "targetHandle": "" }]
  }
}`
		raw, err := complete(ctx, sys, prompt)
		if err == nil {
			if spec, ok := parseCompiledSpec(raw); ok {
				if spec.ID == "" {
					spec.ID = "bot-" + uuid.NewString()[:8]
				}
				spec.Enabled = true
				spec.Source = "user"
				spec.NormalizeDefaults()
				val := ValidateDAG(spec.Playbook, spec.Budget, spec.Capabilities)
				if val.Valid {
					return spec, val, nil
				}
			}
		}
	}

	spec := heuristicBotFromPrompt(prompt)
	spec.NormalizeDefaults()
	val := ValidateDAG(spec.Playbook, spec.Budget, spec.Capabilities)
	return spec, val, nil
}

func parseCompiledSpec(raw string) (BotSpec, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "```json")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start >= 0 && end > start {
		s = s[start : end+1]
	}
	var spec BotSpec
	if err := json.Unmarshal([]byte(s), &spec); err != nil {
		return BotSpec{}, false
	}
	return spec, true
}

func heuristicBotFromPrompt(prompt string) BotSpec {
	lower := strings.ToLower(prompt)
	triggerKind := "manual"
	switch {
	case strings.Contains(lower, "github") || strings.Contains(lower, "issue") || strings.Contains(lower, "pr"):
		triggerKind = "github"
	case strings.Contains(lower, "mail") || strings.Contains(lower, "email") || strings.Contains(lower, "邮件"):
		triggerKind = "email"
	case strings.Contains(lower, "webhook"):
		triggerKind = "webhook"
	case strings.Contains(lower, "blackboard") || strings.Contains(lower, "黑板"):
		triggerKind = "blackboard_watch"
	case strings.Contains(lower, "daily") || strings.Contains(lower, "cron") || strings.Contains(lower, "每天") || strings.Contains(lower, "定时"):
		triggerKind = "schedule"
	}

	schedMode := ScheduleSerial
	if strings.Contains(lower, "parallel") || strings.Contains(lower, "concurrent") || strings.Contains(lower, "并发") {
		schedMode = ScheduleConcurrent
	} else if strings.Contains(lower, "batch") || strings.Contains(lower, "日报") || strings.Contains(lower, "汇总") {
		schedMode = ScheduleBatch
	}

	name := "Custom Bot"
	if prompt != "" {
		r := []rune(prompt)
		if len(r) > 36 {
			name = string(r[:36]) + "..."
		} else {
			name = prompt
		}
	}

	nodes := []DAGNode{
		{ID: "n_trigger", Type: NodeTrigger, Label: "Trigger (" + triggerKind + ")", Position: NodePosition{X: 80, Y: 140}},
		{
			ID:       "n_llm",
			Type:     NodeLLM,
			Label:    "Analyze & Plan",
			Position: NodePosition{X: 340, Y: 140},
			Config: map[string]any{
				"prompt": "Task goal: " + prompt + "\nInput: {{ trigger.payload }}",
			},
		},
	}
	edges := []DAGEdge{
		{ID: "e1", Source: "n_trigger", Target: "n_llm"},
	}

	lastID := "n_llm"
	nextX := 600.0
	if strings.Contains(lower, "approve") || strings.Contains(lower, "审批") || strings.Contains(lower, "确认") || strings.Contains(lower, "send") {
		nodes = append(nodes, DAGNode{
			ID:       "n_hitl",
			Type:     NodeHITLGate,
			Label:    "Human Approval",
			Position: NodePosition{X: nextX, Y: 140},
			Config:   map[string]any{"title": "Confirm action for " + name, "summary": "{{ steps.n_llm.output }}"},
		})
		edges = append(edges, DAGEdge{ID: "e2", Source: lastID, Target: "n_hitl"})
		lastID = "n_hitl"
		nextX += 260
	}

	edges = append(edges, DAGEdge{ID: "e_end", Source: lastID, Target: "n_ledger", SourceHandle: map[bool]string{true: "approved"}[lastID == "n_hitl"]})
	nodes = append(nodes, DAGNode{
		ID:       "n_ledger",
		Type:     NodeLedgerOp,
		Label:    "Update Ledger",
		Position: NodePosition{X: nextX, Y: 140},
		Config: map[string]any{
			"op":        "upsert",
			"entityKey": "entry-{{ run.id }}",
			"status":    "processed",
			"title":     name,
			"data":      map[string]any{"result": "{{ steps.n_llm.output }}"},
		},
	})

	return BotSpec{
		ID:             "bot-" + uuid.NewString()[:8],
		Name:           name,
		Description:    prompt,
		Enabled:        true,
		Source:         "user",
		Triggers:       []TriggerSpec{{ID: "tr1", Kind: triggerKind, Enabled: true}},
		SchedulePolicy: SchedulePolicy{Mode: schedMode, MaxConcurrency: 3},
		Playbook: PlaybookDAG{
			SchemaVersion: 1,
			Nodes:         nodes,
			Edges:         edges,
		},
	}
}
