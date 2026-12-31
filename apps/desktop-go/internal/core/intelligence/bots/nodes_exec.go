package bots

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

type LLMRequest struct {
	InteractiveReply      bool                  `json:"-"`
	ScheduledPage         string                `json:"scheduledPage,omitempty"`
	Tools                 []string              `json:"tools,omitempty"`
	DefaultBrowserTools   []string              `json:"-"`
	BotID                 string                `json:"botId"`
	BotName               string                `json:"botName,omitempty"`
	RunID                 string                `json:"runId"`
	NodeID                string                `json:"nodeId"`
	Attempt               int                   `json:"-"`
	PriorTrace            []map[string]any      `json:"-"`
	TriggerKind           string                `json:"triggerKind,omitempty"`
	Runtime               *BotRuntimeSpec       `json:"runtime,omitempty"`
	Prompt                string                `json:"prompt"`
	System                string                `json:"system,omitempty"`
	Model                 string                `json:"model,omitempty"`
	Schema                map[string]any        `json:"schema,omitempty"`
	ProjectID             string                `json:"projectId,omitempty"`
	Cwd                   string                `json:"cwd,omitempty"`
	AllowedPaths          []string              `json:"allowedPaths,omitempty"`
	Projects              []ProjectSummary      `json:"projects,omitempty"`
	ActiveProject         *ProjectSummary       `json:"activeProject,omitempty"`
	ProjectBound          bool                  `json:"projectBound,omitempty"`
	History               []DialogueTurnSummary `json:"history,omitempty"`
	EnableProjectTools    bool                  `json:"enableProjectTools,omitempty"`
	EnableDelegationTools bool                  `json:"enableDelegationTools,omitempty"`
	Computer              *ComputerPolicy       `json:"computer,omitempty"`
	Tainted               bool                  `json:"tainted"`
	HasAttachments        bool                  `json:"-"`
}

type LLMResponse struct {
	Output any              `json:"output"`
	Trace  []map[string]any `json:"trace,omitempty"`
	Usage  RunUsage         `json:"usage"`
}

type AgentRequest struct {
	BotID                 string                `json:"botId"`
	BotName               string                `json:"botName,omitempty"`
	RunID                 string                `json:"runId"`
	NodeID                string                `json:"nodeId"`
	Attempt               int                   `json:"-"`
	PriorTrace            []map[string]any      `json:"-"`
	TriggerKind           string                `json:"triggerKind,omitempty"`
	Runtime               *BotRuntimeSpec       `json:"runtime,omitempty"`
	AgentID               string                `json:"agentId,omitempty"`
	Source                string                `json:"source,omitempty"`
	AccountID             string                `json:"accountId,omitempty"`
	Model                 string                `json:"model,omitempty"`
	ReasoningEffort       string                `json:"reasoningEffort,omitempty"`
	Brief                 string                `json:"brief"`
	ProjectID             string                `json:"projectId,omitempty"`
	Cwd                   string                `json:"cwd,omitempty"`
	Tools                 []string              `json:"tools,omitempty"`
	DefaultBrowserTools   []string              `json:"-"`
	ExplicitNodeTools     bool                  `json:"explicitNodeTools,omitempty"`
	Driver                string                `json:"driver,omitempty"`
	AllowedPaths          []string              `json:"allowedPaths,omitempty"`
	Projects              []ProjectSummary      `json:"projects,omitempty"`
	ActiveProject         *ProjectSummary       `json:"activeProject,omitempty"`
	ProjectBound          bool                  `json:"projectBound,omitempty"`
	History               []DialogueTurnSummary `json:"history,omitempty"`
	EnableProjectTools    bool                  `json:"enableProjectTools,omitempty"`
	EnableDelegationTools bool                  `json:"enableDelegationTools,omitempty"`
	Computer              *ComputerPolicy       `json:"computer,omitempty"`
	Tainted               bool                  `json:"tainted"`
	HasAttachments        bool                  `json:"-"`
}

type AgentResponse struct {
	Summary   string           `json:"summary"`
	Artifacts []string         `json:"artifacts,omitempty"`
	Data      any              `json:"data,omitempty"`
	Trace     []map[string]any `json:"trace,omitempty"`
	Usage     RunUsage         `json:"usage"`
}

type ConnectorRequest struct {
	BotID        string         `json:"botId"`
	RunID        string         `json:"runId"`
	NodeID       string         `json:"nodeId"`
	ConnectionID string         `json:"connectionId,omitempty"`
	Action       string         `json:"action"`
	Params       map[string]any `json:"params,omitempty"`
	Tainted      bool           `json:"tainted"`
	HITLApproved bool           `json:"hitlApproved,omitempty"`
}

type ConnectorResponse struct {
	Output  any  `json:"output"`
	Tainted bool `json:"tainted,omitempty"`
}

type BlackboardRequest struct {
	BotID       string `json:"botId"`
	RunID       string `json:"runId"`
	CausationID string `json:"causationId,omitempty"`
	HopCount    int    `json:"hopCount"`
	MaxHops     int    `json:"maxHops,omitempty"`
	Tainted     bool   `json:"tainted"`
	BoardID     string `json:"boardId"`
	Op          string `json:"op"` // read | write | claim | renew | release | query
	Key         string `json:"key,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Value       any    `json:"value,omitempty"`
	TTLMs       int64  `json:"ttlMs,omitempty"`
	Prefix      string `json:"prefix,omitempty"`
	ExpectedVer *int   `json:"expectedVersion,omitempty"`
}

type BlackboardResponse struct {
	Output  any  `json:"output"`
	Tainted bool `json:"tainted,omitempty"`
}

type EmitEventRequest struct {
	SourceBotID   string         `json:"sourceBotId"`
	RunID         string         `json:"runId"`
	EventName     string         `json:"eventName"`
	TargetBotID   string         `json:"targetBotId,omitempty"`
	Payload       map[string]any `json:"payload,omitempty"`
	CausationID   string         `json:"causationId"`
	CorrelationID string         `json:"correlationId"`
	HopCount      int            `json:"hopCount"`
	Tainted       bool           `json:"tainted"`
}

type LLMRunner func(ctx context.Context, req LLMRequest) (LLMResponse, error)
type AgentRunner func(ctx context.Context, req AgentRequest) (AgentResponse, error)
type ConnectorRunner func(ctx context.Context, req ConnectorRequest) (ConnectorResponse, error)
type BlackboardRunner func(ctx context.Context, req BlackboardRequest) (BlackboardResponse, error)
type EventEmitter func(ctx context.Context, req EmitEventRequest) error
type HookRunner func(ctx context.Context, hookID string, input any) (any, error)

// PauseForHITL signals that execution must suspend persistently and await human intervention.
type PauseForHITL struct {
	Title          string
	Summary        string
	TargetAction   string
	ImpactDiff     map[string]any
	AllowedActions []string
	Browser        *BrowserHandoff
}

func (p *PauseForHITL) Error() string {
	return "paused for human approval: " + p.Title
}

type NodeExecResult struct {
	Output        any
	Trace         []map[string]any
	SelectedPorts []string
	Usage         RunUsage
	Tainted       bool
}

type NodeExecContext struct {
	Bot              BotSpec
	Run              *BotRun
	Node             DAGNode
	Env              map[string]any
	ResumeResolution *HITLResolution
	Attempt          int
	PriorTrace       []map[string]any
}

type NodeExecutorDeps struct {
	Store                  *Store
	LLM                    LLMRunner
	Agent                  AgentRunner
	Connector              ConnectorRunner
	Blackboard             BlackboardRunner
	EventBus               EventEmitter
	Hook                   HookRunner
	IsMCPToolReadOnly      func(action string) bool
	ResolveProjectRoot     func(projectID string) string
	ListProjects           func() []ProjectSummary
	ComputerIsolationReady func() bool
	WorktreeIsolator       WorktreeIsolator
}

func executeNode(ctx context.Context, d NodeExecutorDeps, nctx NodeExecContext) (NodeExecResult, error) {
	cfg := nctx.Node.Config
	switch nctx.Node.Type {
	case NodeTrigger:
		return NodeExecResult{
			Output: map[string]any{
				"kind":    nctx.Run.TriggerKind,
				"payload": nctx.Run.TriggerPayload,
			},
			Tainted: nctx.Run.TaintedFromExternal,
		}, nil

	case NodeTransform:
		return execTransform(ctx, d, nctx.Node, nctx.Env)

	case NodeRouter:
		return execRouter(ctx, d, nctx)

	case NodeLLM:
		return execLLM(ctx, d, nctx, cfg)

	case NodeAgent:
		return execAgent(ctx, d, nctx)

	case NodeConnectorAction:
		return execConnectorAction(ctx, d, nctx)

	case NodeLedgerOp:
		return execLedgerOp(d.Store, nctx)

	case NodeParallelMap:
		return execParallelMap(ctx, d, nctx)

	case NodeEvaluatorLoop:
		return execEvaluatorLoop(ctx, d, nctx)

	case NodeHITLGate:
		return execHITLGate(nctx)

	case NodeBlackboardOp:
		return execBlackboardOp(ctx, d, nctx)

	case NodeEmitEvent:
		return execEmitEvent(ctx, d, nctx)

	default:
		return NodeExecResult{}, fmt.Errorf("unsupported node type %q", nctx.Node.Type)
	}
}

func execTransform(ctx context.Context, d NodeExecutorDeps, node DAGNode, env map[string]any) (NodeExecResult, error) {
	if hookID, _ := configString(node.Config, "hookId"); hookID != "" {
		if d.Hook == nil {
			return NodeExecResult{}, fmt.Errorf("hook runner not configured for hookId %q", hookID)
		}
		input := RenderAny(node.Config["input"], env)
		out, err := d.Hook(ctx, hookID, input)
		if err != nil {
			return NodeExecResult{}, err
		}
		return NodeExecResult{Output: out}, nil
	}
	if tpl, ok := node.Config["template"]; ok {
		return NodeExecResult{Output: RenderAny(tpl, env)}, nil
	}
	return NodeExecResult{Output: RenderAny(node.Config, env)}, nil
}

func execRouter(ctx context.Context, d NodeExecutorDeps, nctx NodeExecContext) (NodeExecResult, error) {
	cfg := nctx.Node.Config
	defaultPort, _ := configString(cfg, "defaultPort")
	routes, _ := cfg["routes"].([]any)
	mode, _ := configString(cfg, "mode")
	if mode == "" {
		mode = "expr"
	}

	if mode == "expr" || mode == "llm_or_expr" {
		for _, raw := range routes {
			rm, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			port, _ := rm["port"].(string)
			cond, _ := rm["condition"].(string)
			if port == "" || strings.TrimSpace(cond) == "" {
				continue
			}
			matched, err := EvalCondition(cond, nctx.Env)
			if err != nil {
				return NodeExecResult{}, fmt.Errorf("router condition %q: %w", cond, err)
			}
			if matched {
				return NodeExecResult{
					Output:        map[string]any{"port": port, "matchedBy": "expr"},
					SelectedPorts: []string{port},
				}, nil
			}
		}
	}

	if (mode == "llm" || mode == "llm_or_expr") && d.LLM != nil && len(routes) > 0 {
		ports := make([]string, 0, len(routes))
		var sb strings.Builder
		sb.WriteString("Select exactly one route port from the following options:\n")
		for _, raw := range routes {
			if rm, ok := raw.(map[string]any); ok {
				p, _ := rm["port"].(string)
				lbl, _ := rm["label"].(string)
				if p != "" {
					ports = append(ports, p)
					sb.WriteString(fmt.Sprintf("- %s: %s\n", p, lbl))
				}
			}
		}
		promptTpl, _ := configString(cfg, "prompt")
		if promptTpl != "" {
			sb.WriteString("\nContext:\n")
			sb.WriteString(EvalTemplate(promptTpl, nctx.Env))
		}
		resp, err := d.LLM(ctx, LLMRequest{
			BotID:   nctx.Bot.ID,
			RunID:   nctx.Run.ID,
			NodeID:  nctx.Node.ID,
			Runtime: nctx.Bot.EffectiveRuntime(),
			Prompt:  sb.String(),
			Tainted: nctx.Run.TaintedFromExternal,
		})
		if err != nil {
			return NodeExecResult{}, err
		}
		chosen := strings.TrimSpace(fmt.Sprint(resp.Output))
		if m, ok := resp.Output.(map[string]any); ok {
			if p, ok2 := m["port"].(string); ok2 {
				chosen = p
			}
		}
		if slices.Contains(ports, chosen) {
			return NodeExecResult{
				Output:        map[string]any{"port": chosen, "matchedBy": "llm"},
				SelectedPorts: []string{chosen},
				Usage:         resp.Usage,
			}, nil
		}
	}

	if defaultPort != "" {
		return NodeExecResult{
			Output:        map[string]any{"port": defaultPort, "matchedBy": "default"},
			SelectedPorts: []string{defaultPort},
		}, nil
	}
	return NodeExecResult{}, fmt.Errorf("router matched no branch and has no defaultPort")
}

func execLLM(ctx context.Context, d NodeExecutorDeps, nctx NodeExecContext, cfg map[string]any) (NodeExecResult, error) {
	if d.LLM == nil {
		return NodeExecResult{}, fmt.Errorf("LLM runner not configured")
	}
	promptTpl, _ := configString(cfg, "prompt")
	systemTpl, _ := configString(cfg, "system")
	model, _ := configString(cfg, "model")
	schema, _ := cfg["schema"].(map[string]any)
	renderedPrompt := EvalTemplate(promptTpl, nctx.Env)
	renderedSystem := EvalTemplate(systemTpl, nctx.Env)

	req := LLMRequest{
		BotID:      nctx.Bot.ID,
		BotName:    nctx.Bot.Name,
		RunID:      nctx.Run.ID,
		NodeID:     nctx.Node.ID,
		Attempt:    nctx.Attempt,
		PriorTrace: nctx.PriorTrace,
		Runtime:    nctx.Bot.EffectiveRuntime(),
		Prompt:     renderedPrompt,
		System:     renderedSystem,
		Model:      model,
		Schema:     schema,
		Tainted:    nctx.Run.TaintedFromExternal,
	}
	if nctx.Run != nil {
		req.TriggerKind = nctx.Run.TriggerKind
		req.HasAttachments = HasAttachmentReference(extractTriggerUserText(nctx.Run.TriggerPayload))
	}
	req.HasAttachments = req.HasAttachments || HasAttachmentReference(renderedPrompt)

	isoReady := d.ComputerIsolationReady != nil && d.ComputerIsolationReady()
	isManualClean := nctx.Run != nil && nctx.Run.TriggerKind == "manual" && !nctx.Run.TaintedFromExternal
	if isManualClean && len(schema) == 0 && isManualReplyNode(nctx.Bot, nctx.Node) {
		req.InteractiveReply = true
		personalTools, nonPersonalTools := SplitCapabilityTools(nctx.Bot.Capabilities.AllowedTools)
		for _, name := range personalTools {
			req.Tools = append(req.Tools, name)
		}
		for _, name := range BuiltinBrowserToolNames {
			if nctx.Bot.Capabilities.BrowserToolGranted(name) {
				req.DefaultBrowserTools = append(req.DefaultBrowserTools, name)
			}
		}
		req.History = LoadRecentManualHistory(d.Store, nctx.Bot.ID, nctx.Run.ID, 6)
		currentText := extractTriggerUserText(nctx.Run.TriggerPayload)
		if currentText == "" && strings.TrimSpace(renderedPrompt) != "" {
			currentText = renderedPrompt
		}
		allowProjectDiscovery := nctx.Bot.Capabilities.ProjectOpsEnabled() ||
			nctx.Bot.Capabilities.DelegationEnabled() ||
			strings.TrimSpace(nctx.Bot.Capabilities.ProjectID) != "" ||
			len(nctx.Bot.Capabilities.AllowedPaths) > 0
		if allowProjectDiscovery {
			scope := resolveManualProjectScope(nctx.Bot, cfg, currentText, req.History, "", d)
			req.ProjectID = scope.ProjectID
			req.Cwd = scope.Cwd
			req.AllowedPaths = scope.AllowedPaths
			req.Projects = scope.Projects
			req.ActiveProject = scope.Active
			req.ProjectBound = scope.Bound
			hasScope := len(scope.AllowedPaths) > 0 || len(scope.Projects) > 0
			if hasScope {
				if nctx.Bot.Capabilities.ProjectOpsEnabled() {
					req.EnableProjectTools = true
				}
				if nctx.Bot.Capabilities.DelegationEnabled() {
					req.EnableDelegationTools = true
				}
				for _, name := range nonPersonalTools {
					if IsProjectTool(name) && !req.EnableProjectTools {
						continue
					}
					if IsDelegationTool(name) && !req.EnableDelegationTools {
						continue
					}
					req.Tools = append(req.Tools, name)
				}
			}
		}
		if nctx.Bot.Capabilities.ComputerAllowedForRun(true, isoReady) {
			req.Computer = cloneComputerPolicy(nctx.Bot.Capabilities.Computer)
		}
	} else if nctx.Run != nil && !nctx.Run.TaintedFromExternal && nctx.Bot.Capabilities.ComputerAllowedForRun(false, isoReady) {
		req.Computer = cloneComputerPolicy(nctx.Bot.Capabilities.Computer)
	}

	if req.TriggerKind == "schedule" && !req.Tainted && isManualReplyNode(nctx.Bot, nctx.Node) && nctx.Bot.Capabilities.ScheduledPage != "" {
		req.ScheduledPage = nctx.Bot.Capabilities.ScheduledPage
		// Treat a scheduled LLM turn ingesting untrusted web content as tainted immediately
		// so it never receives Computer Use or mutating tools in the same turn.
		req.Tainted = true
		req.Computer = nil
	}
	resp, err := d.LLM(ctx, req)
	if err != nil {
		return NodeExecResult{Output: resp.Output, Trace: resp.Trace, Usage: resp.Usage}, err
	}
	return NodeExecResult{
		Output:  resp.Output,
		Trace:   resp.Trace,
		Tainted: req.ScheduledPage != "",
		Usage:   resp.Usage,
	}, nil
}

func execConnectorAction(ctx context.Context, d NodeExecutorDeps, nctx NodeExecContext) (NodeExecResult, error) {
	cfg := nctx.Node.Config
	action, _ := configString(cfg, "action")
	connID, _ := configString(cfg, "connectionId")
	params, _ := RenderAny(cfg["params"], nctx.Env).(map[string]any)
	if params == nil {
		params = map[string]any{}
	}

	mode, err := CheckActionPolicyWithDeps(action, connID, params, nctx.Bot.Capabilities, nctx.Run.TaintedFromExternal, d.IsMCPToolReadOnly)
	if err != nil {
		return NodeExecResult{}, err
	}

	if mode == SafeModeRequireApproval {
		if nctx.ResumeResolution == nil {
			title := nctx.Node.Label
			if title == "" {
				title = action
			}
			return NodeExecResult{}, &PauseForHITL{
				Title:        title,
				Summary:      fmt.Sprintf("Approve external action %s", action),
				TargetAction: action,
				ImpactDiff: map[string]any{
					"connectionId": connID,
					"action":       action,
					"params":       params,
				},
				AllowedActions: []string{HITLActionApprove, HITLActionEditPayload, HITLActionRejectWithFeedback, HITLActionAbort},
			}
		}
		switch nctx.ResumeResolution.Action {
		case HITLActionRejectWithFeedback:
			return NodeExecResult{
				SelectedPorts: []string{"rejected"},
				Output: map[string]any{
					"executed": false,
					"rejected": true,
					"feedback": nctx.ResumeResolution.Feedback,
				},
			}, nil
		case HITLActionEditPayload:
			maps.Copy(params, nctx.ResumeResolution.Payload)
			if _, err = CheckActionPolicyWithDeps(action, connID, params, nctx.Bot.Capabilities, nctx.Run.TaintedFromExternal, d.IsMCPToolReadOnly); err != nil {
				return NodeExecResult{}, err
			}
		}
	}

	if d.Connector == nil {
		return NodeExecResult{}, fmt.Errorf("connector runner not configured for action %q", action)
	}
	resp, err := d.Connector(ctx, ConnectorRequest{
		BotID:        nctx.Bot.ID,
		RunID:        nctx.Run.ID,
		NodeID:       nctx.Node.ID,
		ConnectionID: connID,
		Action:       action,
		Params:       params,
		Tainted:      nctx.Run.TaintedFromExternal,
		HITLApproved: nctx.ResumeResolution != nil && nctx.ResumeResolution.Action != HITLActionRejectWithFeedback,
	})
	if err != nil {
		return NodeExecResult{}, err
	}
	return NodeExecResult{
		Output:  resp.Output,
		Tainted: resp.Tainted,
	}, nil
}

func execLedgerOp(store *Store, nctx NodeExecContext) (NodeExecResult, error) {
	if store == nil {
		return NodeExecResult{}, fmt.Errorf("store required for ledger_op")
	}
	cfg := nctx.Node.Config
	op, _ := configString(cfg, "op")
	entityKeyTpl, _ := configString(cfg, "entityKey")
	entityKey := EvalTemplate(entityKeyTpl, nctx.Env)

	switch op {
	case "get":
		if strings.TrimSpace(entityKey) == "" {
			return NodeExecResult{}, fmt.Errorf("ledger_op get requires non-empty entityKey")
		}
		rec, err := store.GetLedger(nctx.Bot.ID, entityKey)
		if err != nil {
			return NodeExecResult{}, err
		}
		return NodeExecResult{Output: rec, Tainted: rec.Tainted}, nil
	case "query":
		statusTpl, _ := configString(cfg, "status")
		tagTpl, _ := configString(cfg, "tag")
		limit, _ := configInt(cfg, "limit")
		recs, err := store.QueryLedger(nctx.Bot.ID, EvalTemplate(statusTpl, nctx.Env), EvalTemplate(tagTpl, nctx.Env), limit)
		if err != nil {
			return NodeExecResult{}, err
		}
		anyTainted := false
		for _, r := range recs {
			if r.Tainted {
				anyTainted = true
				break
			}
		}
		return NodeExecResult{Output: map[string]any{"records": recs, "count": len(recs)}, Tainted: anyTainted}, nil
	case "upsert":
		if strings.TrimSpace(entityKey) == "" {
			return NodeExecResult{}, fmt.Errorf("ledger_op upsert requires non-empty entityKey")
		}
		statusTpl, _ := configString(cfg, "status")
		titleTpl, _ := configString(cfg, "title")
		data, _ := RenderAny(cfg["data"], nctx.Env).(map[string]any)
		var tags []string
		switch rawTags := RenderAny(cfg["tags"], nctx.Env).(type) {
		case []any:
			for _, t := range rawTags {
				tags = append(tags, fmt.Sprint(t))
			}
		case []string:
			tags = append(tags, rawTags...)
		}
		rec, err := store.UpsertLedger(LedgerRecord{
			BotID:     nctx.Bot.ID,
			EntityKey: entityKey,
			Status:    EvalTemplate(statusTpl, nctx.Env),
			Title:     EvalTemplate(titleTpl, nctx.Env),
			Data:      data,
			Tags:      tags,
			LastRunID: nctx.Run.ID,
			Tainted:   nctx.Run != nil && nctx.Run.TaintedFromExternal,
		})
		if err != nil {
			return NodeExecResult{}, err
		}
		return NodeExecResult{Output: rec}, nil
	case "delete":
		if strings.TrimSpace(entityKey) == "" {
			return NodeExecResult{}, fmt.Errorf("ledger_op delete requires non-empty entityKey")
		}
		if err := store.DeleteLedger(nctx.Bot.ID, entityKey); err != nil {
			return NodeExecResult{}, err
		}
		return NodeExecResult{Output: map[string]any{"deleted": entityKey}}, nil
	default:
		return NodeExecResult{}, fmt.Errorf("unsupported ledger_op %q", op)
	}
}

func execEvaluatorLoop(ctx context.Context, d NodeExecutorDeps, nctx NodeExecContext) (NodeExecResult, error) {
	cfg := nctx.Node.Config
	maxIter, _ := configInt(cfg, "maxIterations")
	if maxIter <= 0 || maxIter > 10 {
		return NodeExecResult{}, fmt.Errorf("invalid evaluator_loop maxIterations %d", maxIter)
	}
	if nctx.Bot.Budget.MaxLoopIterations > 0 && maxIter > nctx.Bot.Budget.MaxLoopIterations {
		maxIter = nctx.Bot.Budget.MaxLoopIterations
	}
	genCfg, _ := cfg["generator"].(map[string]any)
	if genCfg == nil {
		genCfg = map[string]any{}
	}
	evalCfg, _ := cfg["evaluator"].(map[string]any)
	if evalCfg == nil {
		evalCfg = map[string]any{}
	}
	passCond, _ := configString(cfg, "passCondition")

	var totalUsage RunUsage
	var lastGenOut, lastEvalOut any
	var feedback string

	for iter := 1; iter <= maxIter; iter++ {
		if ctx.Err() != nil {
			return NodeExecResult{}, ctx.Err()
		}
		if nctx.Bot.Budget.MaxTokensPerRun > 0 && nctx.Run.Usage.TotalTokens+totalUsage.TotalTokens > nctx.Bot.Budget.MaxTokensPerRun {
			return NodeExecResult{}, fmt.Errorf("%w: evaluator loop token budget exceeded", ErrBudgetExceeded)
		}
		loopEnv := make(map[string]any, len(nctx.Env)+1)
		maps.Copy(loopEnv, nctx.Env)
		loopEnv["loop"] = map[string]any{
			"iteration":      iter,
			"previousOutput": lastGenOut,
			"feedback":       feedback,
		}

		genRes, err := execLLM(ctx, d, NodeExecContext{
			Bot:     nctx.Bot,
			Run:     nctx.Run,
			Node:    nctx.Node,
			Env:     loopEnv,
			Attempt: nctx.Attempt,
		}, genCfg)
		if err != nil {
			return NodeExecResult{}, err
		}
		totalUsage.InputTokens += genRes.Usage.InputTokens
		totalUsage.OutputTokens += genRes.Usage.OutputTokens
		totalUsage.TotalTokens += genRes.Usage.TotalTokens
		totalUsage.CostUsd += genRes.Usage.CostUsd
		lastGenOut = genRes.Output

		loopEnv["loop"] = map[string]any{
			"iteration": iter,
			"candidate": lastGenOut,
			"feedback":  feedback,
		}

		passed := false
		if len(evalCfg) > 0 {
			evalRes, err := execLLM(ctx, d, NodeExecContext{
				Bot:  nctx.Bot,
				Run:  nctx.Run,
				Node: nctx.Node,
				Env:  loopEnv,
			}, evalCfg)
			if err != nil {
				return NodeExecResult{}, err
			}
			totalUsage.InputTokens += evalRes.Usage.InputTokens
			totalUsage.OutputTokens += evalRes.Usage.OutputTokens
			totalUsage.TotalTokens += evalRes.Usage.TotalTokens
			totalUsage.CostUsd += evalRes.Usage.CostUsd
			lastEvalOut = evalRes.Output
			if m, ok := evalRes.Output.(map[string]any); ok {
				if p, ok2 := m["passed"].(bool); ok2 {
					passed = p
				}
				if fb, ok2 := m["feedback"].(string); ok2 {
					feedback = fb
				}
			}
		}
		if passCond != "" {
			loopEnv["evaluation"] = lastEvalOut
			ok, err := EvalCondition(passCond, loopEnv)
			if err != nil {
				return NodeExecResult{}, err
			}
			passed = ok
		}

		if passed {
			return NodeExecResult{
				Output: map[string]any{
					"passed":     true,
					"iterations": iter,
					"output":     lastGenOut,
					"evaluation": lastEvalOut,
				},
				SelectedPorts: []string{"passed"},
				Usage:         totalUsage,
			}, nil
		}
	}

	return NodeExecResult{
		Output: map[string]any{
			"passed":     false,
			"iterations": maxIter,
			"output":     lastGenOut,
			"evaluation": lastEvalOut,
		},
		SelectedPorts: []string{"exhausted"},
		Usage:         totalUsage,
	}, nil
}

func execHITLGate(nctx NodeExecContext) (NodeExecResult, error) {
	cfg := nctx.Node.Config
	titleTpl, _ := configString(cfg, "title")
	if titleTpl == "" {
		titleTpl = nctx.Node.Label
	}
	summaryTpl, _ := configString(cfg, "summary")
	impactDiff, _ := RenderAny(cfg["impactDiff"], nctx.Env).(map[string]any)
	if impactDiff == nil {
		impactDiff = map[string]any{}
	}

	if nctx.ResumeResolution == nil {
		return NodeExecResult{}, &PauseForHITL{
			Title:          EvalTemplate(titleTpl, nctx.Env),
			Summary:        EvalTemplate(summaryTpl, nctx.Env),
			TargetAction:   "hitl_gate",
			ImpactDiff:     impactDiff,
			AllowedActions: []string{HITLActionApprove, HITLActionEditPayload, HITLActionRejectWithFeedback, HITLActionAbort},
		}
	}

	switch nctx.ResumeResolution.Action {
	case HITLActionApprove:
		return NodeExecResult{
			Output:        map[string]any{"approved": true, "payload": impactDiff},
			SelectedPorts: []string{"approved"},
		}, nil
	case HITLActionEditPayload:
		merged := maps.Clone(impactDiff)
		maps.Copy(merged, nctx.ResumeResolution.Payload)
		return NodeExecResult{
			Output:        map[string]any{"approved": true, "edited": true, "payload": merged},
			SelectedPorts: []string{"approved"},
		}, nil
	case HITLActionRejectWithFeedback:
		return NodeExecResult{
			Output:        map[string]any{"approved": false, "feedback": nctx.ResumeResolution.Feedback},
			SelectedPorts: []string{"rejected"},
		}, nil
	default:
		return NodeExecResult{}, fmt.Errorf("unexpected HITL action %q", nctx.ResumeResolution.Action)
	}
}

func execBlackboardOp(ctx context.Context, d NodeExecutorDeps, nctx NodeExecContext) (NodeExecResult, error) {
	if d.Blackboard == nil {
		return NodeExecResult{}, fmt.Errorf("blackboard runner not configured")
	}
	cfg := nctx.Node.Config
	op, _ := configString(cfg, "op")
	boardID, _ := configString(cfg, "boardId")
	keyTpl, _ := configString(cfg, "key")
	kind, _ := configString(cfg, "kind")
	prefixTpl, _ := configString(cfg, "prefix")
	ttl, _ := configInt(cfg, "ttlMs")
	onConflict, _ := configString(cfg, "onConflict")
	var expectedVer *int
	if ev, ok := configInt(cfg, "expectedVersion"); ok {
		expectedVer = &ev
	} else if evTpl, ok := configString(cfg, "expectedVersion"); ok && strings.TrimSpace(evTpl) != "" {
		resolved := strings.TrimSpace(EvalTemplate(evTpl, nctx.Env))
		if resolved != "" {
			if parsed, perr := strconv.Atoi(resolved); perr == nil {
				expectedVer = &parsed
			}
		}
	}
	bbReq := BlackboardRequest{
		BotID:       nctx.Bot.ID,
		RunID:       nctx.Run.ID,
		CausationID: nctx.Run.CausationID,
		HopCount:    nctx.Run.HopCount,
		MaxHops:     nctx.Bot.Budget.MaxHops,
		Tainted:     nctx.Run.TaintedFromExternal,
		BoardID:     EvalTemplate(boardID, nctx.Env),
		Op:          op,
		Key:         EvalTemplate(keyTpl, nctx.Env),
		Kind:        kind,
		Value:       RenderAny(cfg["value"], nctx.Env),
		TTLMs:       int64(ttl),
		Prefix:      EvalTemplate(prefixTpl, nctx.Env),
		ExpectedVer: expectedVer,
	}
	resp, err := d.Blackboard(ctx, bbReq)
	if err != nil && errors.Is(err, ErrVersionConflict) && onConflict == "overwrite" && expectedVer != nil {
		bbReq.ExpectedVer = nil
		resp, err = d.Blackboard(ctx, bbReq)
	}
	if err != nil {
		return NodeExecResult{}, err
	}
	return NodeExecResult{Output: resp.Output, Tainted: resp.Tainted}, nil
}

func execEmitEvent(ctx context.Context, d NodeExecutorDeps, nctx NodeExecContext) (NodeExecResult, error) {
	if d.EventBus == nil {
		return NodeExecResult{}, fmt.Errorf("event emitter not configured")
	}
	cfg := nctx.Node.Config
	eventName, _ := configString(cfg, "eventName")
	targetBotID, _ := configString(cfg, "targetBotId")
	payload, _ := RenderAny(cfg["payload"], nctx.Env).(map[string]any)
	causationID := nctx.Run.CausationID
	if causationID == "" {
		causationID = nctx.Run.ID
	}
	req := EmitEventRequest{
		SourceBotID:   nctx.Bot.ID,
		RunID:         nctx.Run.ID,
		EventName:     EvalTemplate(eventName, nctx.Env),
		TargetBotID:   EvalTemplate(targetBotID, nctx.Env),
		Payload:       payload,
		CausationID:   causationID,
		CorrelationID: nonEmpty(nctx.Run.CorrelationID, uuid.NewString()),
		HopCount:      nctx.Run.HopCount + 1,
		Tainted:       nctx.Run.TaintedFromExternal,
	}
	if req.HopCount > nctx.Bot.Budget.MaxHops {
		return NodeExecResult{}, fmt.Errorf("%w: emit hopCount %d > maxHops %d", ErrLoopLimitExceeded, req.HopCount, nctx.Bot.Budget.MaxHops)
	}
	if err := d.EventBus(ctx, req); err != nil {
		return NodeExecResult{}, err
	}
	return NodeExecResult{Output: map[string]any{"emitted": req.EventName, "targetBotId": req.TargetBotID, "hopCount": req.HopCount}}, nil
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
