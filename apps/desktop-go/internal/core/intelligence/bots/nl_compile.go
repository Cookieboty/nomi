package bots

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

type PromptCompleteFunc func(ctx context.Context, system, user string) (string, error)

var nlGithubWordRE = regexp.MustCompile(`\b(pr|prs|pull request|pull requests|github|issue|issues)\b`)

// CompilePromptToDAG compiles a natural-language Bot description into a validated PlaybookDAG BotSpec.
// If complete is nil or returns non-JSON/invalid DAG, it falls back deterministically and records a warning.
func CompilePromptToDAG(ctx context.Context, prompt string, complete PromptCompleteFunc) (BotSpec, ValidationResult, error) {
	prompt = strings.TrimSpace(prompt)
	var fallbackReason string
	if complete != nil && prompt != "" {
		sys := `You are a Bot DAG compiler for Nomi. Output ONLY raw JSON matching:
{
  "name": "...",
  "description": "...",
  "schedulePolicy": { "mode": "serial|concurrent|batch|reactive", "maxConcurrency": 3 },
  "triggers": [{ "id": "tr1", "kind": "manual|webhook|github|email|schedule|filewatch|blackboard_watch", "enabled": true }],
  "playbook": {
    "schemaVersion": 1,
    "nodes": [{ "id": "n1", "type": "trigger|router|parallel_map|evaluator_loop|hitl_gate|llm|agent|connector_action|transform|ledger_op|blackboard_op|emit_event", "label": "...", "position": {"x": 80, "y": 140}, "config": {} }],
    "edges": [{ "id": "e1", "source": "n1", "sourceHandle": "", "target": "n2", "targetHandle": "" }]
  }
}
Required node configs:
- router: { "mode": "expr", "routes": [{"port":"p1","condition":"exists(trigger.payload.id)"}], "defaultPort": "other" }
- parallel_map: { "itemsExpr": "trigger.payload.items", "subNodeType": "transform|llm", "subConfig": {} }
- evaluator_loop: { "maxIterations": 3, "generator": {"prompt":"..."}, "evaluator": {"prompt":"..."} }
- connector_action: { "action": "github.comment|github.issue.create|github.pr.create|webhook.send|email.draft.create|email.send", "params": {} }
- ledger_op: { "op": "get|query|upsert|delete", "entityKey": "..." }
- blackboard_op: { "op": "read|write|claim|release|query", "boardId": "...", "key": "..." }`
		raw, err := complete(ctx, sys, prompt)
		if err != nil {
			fallbackReason = err.Error()
		} else if spec, ok := parseCompiledSpec(raw); ok {
			if spec.ID == "" {
				spec.ID = "bot-" + uuid.NewString()[:8]
			}
			spec.Enabled = true
			spec.Source = "user"
			// Never trust LLM-generated auto-allow SafeOutputs or wildcard ConnectionGrants.
			spec.Capabilities.SafeOutputs = nil
			spec.Capabilities.Connections = nil
			spec.NormalizeDefaults()
			val := ValidateDAG(spec.Playbook, spec.Budget, spec.Capabilities)
			if val.Valid {
				return spec, val, nil
			}
			if len(val.Issues) > 0 {
				fallbackReason = val.Issues[0].Message
			}
		} else {
			fallbackReason = "LLM returned invalid JSON BotSpec"
		}
	}

	spec := heuristicBotFromPrompt(prompt)
	spec.NormalizeDefaults()
	val := ValidateDAG(spec.Playbook, spec.Budget, spec.Capabilities)
	if fallbackReason != "" {
		val.Issues = append(val.Issues, ValidationIssue{
			Severity: "warning",
			Code:     "nl_compile_fallback",
			Message:  "Used heuristic DAG template: " + fallbackReason,
		})
	}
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
	case nlGithubWordRE.MatchString(lower) || strings.Contains(lower, "仓库") || strings.Contains(lower, "工单"):
		triggerKind = "github"
	case strings.Contains(lower, "mail") || strings.Contains(lower, "email") || strings.Contains(lower, "邮件"):
		triggerKind = "email"
	case strings.Contains(lower, "webhook"):
		triggerKind = "webhook"
	case strings.Contains(lower, "blackboard") || strings.Contains(lower, "黑板"):
		triggerKind = "blackboard_watch"
	case strings.Contains(lower, "filewatch") || strings.Contains(lower, "文件变更") || strings.Contains(lower, "监听文件"):
		triggerKind = "filewatch"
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
