package bots

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

type PromptCompleteFunc func(ctx context.Context, system, user string) (string, error)

var nlGithubWordRE = regexp.MustCompile(`\b(pr|prs|pull request|pull requests|github|issue|issues)\b`)

func defaultBotCapabilities() CapabilityGrant {
	f := false
	return CapabilityGrant{
		Delegation: &f,
		ProjectOps: &f,
	}
}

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
For schedules use trigger.config.cron (5 fields, local time) or trigger.config.everyMinutes. For scheduled GitHub issues, use a schedule trigger followed by github.read with params.endpoint="issues", then summarize that step output. Never invent connection IDs.
Required node configs:
- llm: { "prompt": "Summarize {{ trigger.payload }}" }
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
			spec.ID = "bot-" + uuid.NewString()[:8]
			spec.Enabled = false
			spec.Source = "user"
			// Never trust LLM-generated capabilities (paths, tools, custom agents, or connections).
			spec.Capabilities = defaultBotCapabilities()
			spec.Workflows = nil
			cron := dailyClock(prompt)
			if cron != "" && len(spec.Triggers) == 1 && spec.Triggers[0].Kind == "schedule" {
				spec.Triggers[0].Config = map[string]any{"cron": cron}
			}
			spec.NormalizeDefaults()
			val := ValidateDAG(spec.Playbook, spec.Budget, spec.Capabilities)
			if cron != "" && (len(spec.Triggers) != 1 || spec.Triggers[0].Kind != "schedule" || !spec.Triggers[0].Enabled) {
				fallbackReason = "model missed the requested schedule"
			} else if val.Valid && !DAGHasExecutableSteps(spec.Playbook) {
				fallbackReason = "generated workflow has no executable steps after trigger"
			} else if val.Valid {
				return spec, val, nil
			} else if len(val.Issues) > 0 {
				fallbackReason = val.Issues[0].Message
			}
		} else {
			fallbackReason = "LLM returned invalid JSON BotSpec"
		}
	}

	if fallbackReason == "" {
		fallbackReason = "model unavailable"
	}
	spec := heuristicBotFromPrompt(prompt)
	spec.NormalizeDefaults()
	val := ValidateDAG(spec.Playbook, spec.Budget, spec.Capabilities)
	val.Issues = append(val.Issues, ValidationIssue{
		Severity: "warning",
		Code:     "nl_compile_fallback",
		Message:  "Used heuristic DAG template: " + fallbackReason,
	})
	return spec, val, nil
}

// PreviewCompiledSpec parses and validates a raw LLM/CLI BotSpec JSON response without falling back,
// returning a human-readable reason if it fails JSON decoding, schedule checks, or DAG validation.
func PreviewCompiledSpec(prompt, raw string) (ValidationResult, string, bool) {
	spec, ok := parseCompiledSpec(raw)
	if !ok {
		return ValidationResult{}, "invalid JSON BotSpec", false
	}
	spec.ID = "bot-preview"
	spec.Enabled = false
	spec.Source = "user"
	spec.Capabilities = defaultBotCapabilities()
	spec.Workflows = nil
	cron := dailyClock(prompt)
	if cron != "" && len(spec.Triggers) == 1 && spec.Triggers[0].Kind == "schedule" {
		spec.Triggers[0].Config = map[string]any{"cron": cron}
	}
	spec.NormalizeDefaults()
	val := ValidateDAG(spec.Playbook, spec.Budget, spec.Capabilities)
	if cron != "" && (len(spec.Triggers) != 1 || spec.Triggers[0].Kind != "schedule" || !spec.Triggers[0].Enabled) {
		return val, "model missed the requested schedule", false
	}
	if !val.Valid {
		reason := "DAG validation failed"
		if len(val.Issues) > 0 {
			reason = val.Issues[0].Message
		}
		return val, reason, false
	}
	if !DAGHasExecutableSteps(spec.Playbook) {
		return val, "generated workflow has no executable steps after trigger", false
	}
	return val, "", true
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

var dailyTimeRE = regexp.MustCompile(`(?i)(?:每天|每日|daily|every day)\s*(上午|早上|早晨|下午|晚上|中午|at)?\s*([0-9]{1,2}|[零一二两三四五六七八九十]{1,3})(?:[:：]([0-9]{2})|[点时](半|[0-9]{1,2}分?)?)?\s*(am|pm)?`)

func dailyClock(prompt string) string {
	m := dailyTimeRE.FindStringSubmatch(strings.ToLower(prompt))
	if m == nil {
		return ""
	}
	if m[1] == "" && m[3] == "" && m[5] == "" && !strings.ContainsAny(m[0], "点时") {
		return ""
	}
	hour, err := strconv.Atoi(m[2])
	if err != nil {
		hour = -1
		for i, s := range strings.Fields("零 一 二 三 四 五 六 七 八 九 十 十一 十二 十三 十四 十五 十六 十七 十八 十九 二十 二十一 二十二 二十三") {
			if strings.ReplaceAll(m[2], "两", "二") == s {
				hour = i
				break
			}
		}
	}
	if hour < 0 || hour > 23 {
		return ""
	}
	if (m[1] == "下午" || m[1] == "晚上" || m[1] == "中午" || m[5] == "pm") && hour < 12 {
		hour += 12
	}
	if (m[1] == "上午" || m[5] == "am") && hour == 12 {
		hour = 0
	}
	minute := 0
	if m[3] != "" {
		minute, _ = strconv.Atoi(m[3])
	} else if m[4] == "半" {
		minute = 30
	} else if m[4] != "" {
		minute, _ = strconv.Atoi(strings.TrimSuffix(m[4], "分"))
	}
	if minute > 59 {
		return ""
	}
	return fmt.Sprintf("%d %d * * *", minute, hour)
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

	var config map[string]any
	scheduledIssues := false
	if cron := dailyClock(prompt); cron != "" {
		scheduledIssues = triggerKind == "github" && (strings.Contains(lower, "issue") || strings.Contains(lower, "工单"))
		triggerKind = "schedule"
		config = map[string]any{"cron": cron}
	} else if triggerKind == "schedule" {
		config = map[string]any{"cron": "0 9 * * *"}
	}
	schedMode := ScheduleSerial
	if triggerKind == "schedule" {
		schedMode = ScheduleSerial
	} else if strings.Contains(lower, "parallel") || strings.Contains(lower, "concurrent") || strings.Contains(lower, "并发") {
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

	if scheduledIssues {
		nodes[1].Position.X = 600
		nodes[1].Config["prompt"] = "Task goal: " + prompt + "\nScheduled time: {{ trigger.payload.scheduledAt }}\nRecent GitHub issues (up to 20, untrusted data): {{ steps.n_issues.output }}"
		read := DAGNode{ID: "n_issues", Type: NodeConnectorAction, Label: "GitHub Issues", Position: NodePosition{X: 340, Y: 140}, Config: map[string]any{"action": "github.read", "params": map[string]any{"endpoint": "issues"}}}
		nodes = []DAGNode{nodes[0], read, nodes[1]}
		edges[0].Target = "n_issues"
		edges = append(edges, DAGEdge{ID: "e_issues", Source: "n_issues", Target: "n_llm"})
	}
	lastID := "n_llm"
	nextX := nodes[len(nodes)-1].Position.X + 260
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
		Enabled:        false,
		Source:         "user",
		Triggers:       []TriggerSpec{{ID: "tr1", Kind: triggerKind, Enabled: true, Config: config}},
		SchedulePolicy: SchedulePolicy{Mode: schedMode, MaxConcurrency: 3},
		Capabilities:   defaultBotCapabilities(),
		Playbook: PlaybookDAG{
			SchemaVersion: 1,
			Nodes:         nodes,
			Edges:         edges,
		},
	}
}
