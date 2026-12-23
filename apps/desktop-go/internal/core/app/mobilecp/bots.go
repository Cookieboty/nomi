package mobilecp

// bots.go：手机控制面的 Bot 交互、HITL 审批、轻量创建、运维排障与共享黑板受限 DTO 及 RPC 分发。
// 遵循分层隔离：mobilecp 不直接依赖 intelligence/bots 具体包，由 bootstrap 通过 botsExtensions 窄接口注入并脱敏。

import (
	"context"
	"encoding/json"
	"strings"
)

// Bot 事件名常量（通过 BroadcastBotEvent 推给所有已认证在线手机）。
const (
	EventBotsChanged        = "bots.changed"
	EventBotsRunUpdated     = "bots.runUpdated"
	EventBotsInboxChanged   = "bots.inboxChanged"
	EventBotsDLQChanged     = "bots.dlqChanged"
	EventBlackboardsChanged = "blackboards.changed"
)

type botsExtensions interface {
	BotsList(ctx context.Context) (BotsListView, error)
	BotsTimeline(ctx context.Context, botID string, limit int) (BotTimelineView, error)
	BotsChat(ctx context.Context, botID, message string, chatOnly bool) (BotDialogueTurnView, error)
	BotsTrigger(ctx context.Context, botID, message, workflowID string) (BotTriggerResult, error)
	BotsCancelRun(ctx context.Context, runID string) (bool, error)
	BotsRunDetail(ctx context.Context, runID string) (BotRunDetailView, error)
	BotsInboxList(ctx context.Context, botID string) ([]BotInboxItemView, error)
	BotsResolveInbox(ctx context.Context, in BotResolveInboxReq) (BotInboxItemView, error)
	BotsSetEnabled(ctx context.Context, botID string, enabled bool) (bool, error)
	BotsDraftFromChat(ctx context.Context, messages []BotDraftMessage, language string) (BotDraftChatResult, error)
	BotsCreateSimple(ctx context.Context, in BotCreateSimpleReq) (BotSummaryView, error)

	BotsReplayStep(ctx context.Context, runID, nodeID string) (BotRunSummaryView, error)
	BotsDLQList(ctx context.Context, botID string) ([]BotDLQItemView, error)
	BotsReplayDLQ(ctx context.Context, id string, payload map[string]any) (BotRunSummaryView, error)
	BotsDismissDLQ(ctx context.Context, id string) (bool, error)
	BotsLedgerList(ctx context.Context, botID, query string, limit int) ([]BotLedgerRecordView, error)
	BotsExample(ctx context.Context, botID, workflowID, language string) (BotExampleView, error)

	BlackboardsList(ctx context.Context) ([]BlackboardSummaryView, error)
	BlackboardsEntries(ctx context.Context, boardID string) (BlackboardEntriesView, error)
	BlackboardsReleaseLease(ctx context.Context, boardID, key string) (bool, error)
}

// ───────────────────────── 脱敏 DTO ─────────────────────────

type BotTriggerSummary struct {
	Kind    string `json:"kind"`
	Enabled bool   `json:"enabled"`
	Summary string `json:"summary,omitempty"`
}

type BotWorkflowSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type BotRuntimeSummaryView struct {
	Kind            string `json:"kind"`
	ModelRef        string `json:"modelRef,omitempty"`
	Cli             string `json:"cli,omitempty"`
	Source          string `json:"source,omitempty"`
	AccountID       string `json:"accountId,omitempty"`
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
}

type BotSummaryView struct {
	ID                string                 `json:"id"`
	Name              string                 `json:"name"`
	Description       string                 `json:"description,omitempty"`
	Icon              string                 `json:"icon,omitempty"`
	Enabled           bool                   `json:"enabled"`
	ScheduleMode      string                 `json:"scheduleMode"`
	Routing           bool                   `json:"routing"`
	Runtime           *BotRuntimeSummaryView `json:"runtime,omitempty"`
	Triggers          []BotTriggerSummary    `json:"triggers"`
	Workflows         []BotWorkflowSummary   `json:"workflows"`
	PendingInboxCount int                    `json:"pendingInboxCount"`
	OpenDLQCount      int                    `json:"openDlqCount"`
	RunningCount      int                    `json:"runningCount"`
	LastPreview       string                 `json:"lastPreview,omitempty"`
	UpdatedAt         int64                  `json:"updatedAt"`
}

type BotsListView struct {
	Bots              []BotSummaryView `json:"bots"`
	PendingInboxCount int              `json:"pendingInboxCount"`
	OpenDLQCount      int              `json:"openDlqCount"`
}

type BotDialogueTurnView struct {
	ID         string `json:"id"`
	Message    string `json:"message"`
	Reply      string `json:"reply"`
	WorkflowID string `json:"workflowId,omitempty"`
	CreatedAt  int64  `json:"createdAt"`
}

type BotRunSummaryView struct {
	ID                  string `json:"id"`
	BotID               string `json:"botId"`
	WorkflowID          string `json:"workflowId,omitempty"`
	WorkflowName        string `json:"workflowName,omitempty"`
	Status              string `json:"status"`
	TriggerKind         string `json:"triggerKind"`
	TriggerText         string `json:"triggerText,omitempty"`
	TaintedFromExternal bool   `json:"taintedFromExternal,omitempty"`
	ReplyText           string `json:"replyText,omitempty"`
	StepCount           int    `json:"stepCount"`
	DurationMs          int64  `json:"durationMs"`
	TotalTokens         int64  `json:"totalTokens"`
	StartedAt           int64  `json:"startedAt"`
	FinishedAt          *int64 `json:"finishedAt,omitempty"`
	Error               string `json:"error,omitempty"`
}

type BotStepCheckpointView struct {
	RunID         string   `json:"runId"`
	NodeID        string   `json:"nodeId"`
	NodeType      string   `json:"nodeType,omitempty"`
	NodeLabel     string   `json:"nodeLabel,omitempty"`
	Attempt       int      `json:"attempt"`
	Status        string   `json:"status"`
	Input         string   `json:"input,omitempty"`
	Output        string   `json:"output,omitempty"`
	SelectedPorts []string `json:"selectedPorts,omitempty"`
	StartedAt     int64    `json:"startedAt"`
	FinishedAt    *int64   `json:"finishedAt,omitempty"`
	DurationMs    int64    `json:"durationMs"`
	TokensUsed    int64    `json:"tokensUsed"`
	Error         string   `json:"error,omitempty"`
}

type BotRunDetailView struct {
	Run         BotRunSummaryView       `json:"run"`
	Checkpoints []BotStepCheckpointView `json:"checkpoints"`
}

type BotInboxItemView struct {
	ID                string         `json:"id"`
	BotID             string         `json:"botId"`
	BotName           string         `json:"botName,omitempty"`
	RunID             string         `json:"runId"`
	NodeID            string         `json:"nodeId"`
	Title             string         `json:"title"`
	TargetAction      string         `json:"targetAction,omitempty"`
	Status            string         `json:"status"`
	TriggerKind       string         `json:"triggerKind"`
	CausationID       string         `json:"causationId,omitempty"`
	Summary           string         `json:"summary,omitempty"`
	Tainted           bool           `json:"tainted,omitempty"`
	ImpactDiff        map[string]any `json:"impactDiff,omitempty"`
	ImpactDiffClipped bool           `json:"impactDiffClipped,omitempty"`
	AllowedActions    []string       `json:"allowedActions"`
	CreatedAt         int64          `json:"createdAt"`
}

type BotTimelineView struct {
	Bot      BotSummaryView        `json:"bot"`
	Routing  bool                  `json:"routing"`
	Dialogue []BotDialogueTurnView `json:"dialogue"`
	Runs     []BotRunSummaryView   `json:"runs"`
	Inbox    []BotInboxItemView    `json:"inbox"`
}

type BotTriggerResult struct {
	Run      *BotRunSummaryView `json:"run,omitempty"`
	Buffered bool               `json:"buffered,omitempty"`
}

type BotResolveInboxReq struct {
	ID       string         `json:"id"`
	Action   string         `json:"action"`
	Feedback string         `json:"feedback,omitempty"`
	Payload  map[string]any `json:"payload,omitempty"`
}

type BotDraftMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type BotDraftView struct {
	Name             string   `json:"name"`
	Description      string   `json:"description,omitempty"`
	SystemPrompt     string   `json:"systemPrompt"`
	Icon             string   `json:"icon,omitempty"`
	StarterPrompts   []string `json:"starterPrompts,omitempty"`
	NeedsDesktopNote string   `json:"needsDesktopNote,omitempty"`
}

type BotDraftChatResult struct {
	Reply string        `json:"reply"`
	Ready bool          `json:"ready"`
	Draft *BotDraftView `json:"draft,omitempty"`
}

type BotCreateSimpleReq struct {
	Name         string `json:"name"`
	Description  string `json:"description,omitempty"`
	SystemPrompt string `json:"systemPrompt"`
	Icon         string `json:"icon,omitempty"`
	ModelRef     string `json:"modelRef,omitempty"`
}

type BotDLQItemView struct {
	ID             string `json:"id"`
	BotID          string `json:"botId"`
	BotName        string `json:"botName,omitempty"`
	RunID          string `json:"runId"`
	FailedNodeID   string `json:"failedNodeId,omitempty"`
	ErrorCode      string `json:"errorCode,omitempty"`
	ErrorMessage   string `json:"errorMessage"`
	TriggerKind    string `json:"triggerKind,omitempty"`
	RetryCount     int    `json:"retryCount"`
	Status         string `json:"status"`
	TriggerPayload string `json:"triggerPayload,omitempty"`
	CreatedAt      int64  `json:"createdAt"`
}

type BotLedgerRecordView struct {
	BotID     string         `json:"botId"`
	EntityKey string         `json:"entityKey"`
	Status    string         `json:"status"`
	Title     string         `json:"title"`
	Data      map[string]any `json:"data,omitempty"`
	Tags      []string       `json:"tags,omitempty"`
	LastRunID string         `json:"lastRunId,omitempty"`
	Version   int            `json:"version"`
	UpdatedAt int64          `json:"updatedAt"`
}

type BotExampleView struct {
	Input  string `json:"input"`
	Result string `json:"result"`
}

type BlackboardSummaryView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Scope       string `json:"scope"`
	EntryCount  int    `json:"entryCount"`
	LeaseCount  int    `json:"leaseCount"`
	UpdatedAt   int64  `json:"updatedAt"`
}

type BlackboardEntryView struct {
	BoardID    string   `json:"boardId"`
	Key        string   `json:"key"`
	Kind       string   `json:"kind"`
	Value      string   `json:"value"`
	Version    int      `json:"version"`
	AuthorType string   `json:"authorType"`
	AuthorID   string   `json:"authorId"`
	HopCount   int      `json:"hopCount"`
	Tainted    bool     `json:"tainted,omitempty"`
	Tags       []string `json:"tags,omitempty"`
	UpdatedAt  int64    `json:"updatedAt"`
}

type BlackboardLeaseView struct {
	BoardID   string `json:"boardId"`
	Key       string `json:"key"`
	BotID     string `json:"botId"`
	RunID     string `json:"runId"`
	ExpiresAt int64  `json:"expiresAt"`
}

type BlackboardEntriesView struct {
	Board   BlackboardSummaryView `json:"board"`
	Entries []BlackboardEntryView `json:"entries"`
	Leases  []BlackboardLeaseView `json:"leases"`
}

// ───────────────────────── RPC 分发处理 ─────────────────────────

func (s *Service) botsExt() (botsExtensions, error) {
	if s.sessions == nil || s.sessions.src == nil {
		return nil, errCode(CodeUnavailable, "bots are unavailable on this host")
	}
	ext, ok := s.sessions.src.(botsExtensions)
	if !ok {
		return nil, errCode(CodeUnavailable, "bots are unavailable on this host")
	}
	return ext, nil
}

func (s *Service) doBotsList(ctx context.Context) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.BotsList(ctx)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doBotsTimeline(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BotID string `json:"botId"`
		Limit int    `json:"limit"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	in.BotID = strings.TrimSpace(in.BotID)
	if in.BotID == "" {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	if in.Limit <= 0 || in.Limit > 50 {
		in.Limit = 50
	}
	res, err := ext.BotsTimeline(ctx, in.BotID, in.Limit)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doBotsChat(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BotID    string `json:"botId"`
		Message  string `json:"message"`
		ChatOnly bool   `json:"chatOnly"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "botId and message are required")
	}
	in.BotID = strings.TrimSpace(in.BotID)
	in.Message = strings.TrimSpace(in.Message)
	if in.BotID == "" || in.Message == "" {
		return nil, errCode(CodeBadInput, "botId and message are required")
	}
	if len([]rune(in.Message)) > 16000 {
		return nil, errCode(CodeBadInput, "message is too long")
	}
	turn, err := ext.BotsChat(ctx, in.BotID, in.Message, in.ChatOnly)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"turn": turn}, nil
}

func (s *Service) doBotsTrigger(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BotID      string `json:"botId"`
		Message    string `json:"message"`
		WorkflowID string `json:"workflowId"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	in.BotID = strings.TrimSpace(in.BotID)
	in.Message = strings.TrimSpace(in.Message)
	in.WorkflowID = strings.TrimSpace(in.WorkflowID)
	if in.BotID == "" {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	if len([]rune(in.Message)) > 16000 {
		return nil, errCode(CodeBadInput, "message is too long")
	}
	res, err := ext.BotsTrigger(ctx, in.BotID, in.Message, in.WorkflowID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doBotsCancelRun(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		RunID string `json:"runId"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "runId is required")
	}
	in.RunID = strings.TrimSpace(in.RunID)
	if in.RunID == "" {
		return nil, errCode(CodeBadInput, "runId is required")
	}
	ok, err := ext.BotsCancelRun(ctx, in.RunID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"cancelled": ok}, nil
}

func (s *Service) doBotsRunDetail(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		RunID string `json:"runId"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "runId is required")
	}
	in.RunID = strings.TrimSpace(in.RunID)
	if in.RunID == "" {
		return nil, errCode(CodeBadInput, "runId is required")
	}
	res, err := ext.BotsRunDetail(ctx, in.RunID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doBotsInboxList(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BotID string `json:"botId"`
	}
	if len(params) > 0 {
		if json.Unmarshal(params, &in) != nil {
			return nil, errCode(CodeBadInput, "invalid params")
		}
	}
	items, err := ext.BotsInboxList(ctx, strings.TrimSpace(in.BotID))
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"items": items}, nil
}

func (s *Service) doBotsResolveInbox(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in BotResolveInboxReq
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "id and action are required")
	}
	in.ID = strings.TrimSpace(in.ID)
	in.Action = strings.TrimSpace(in.Action)
	in.Feedback = strings.TrimSpace(in.Feedback)
	if in.ID == "" {
		return nil, errCode(CodeBadInput, "id is required")
	}
	switch in.Action {
	case "approve", "abort":
	case "reject_with_feedback":
		if in.Feedback == "" {
			return nil, errCode(CodeBadInput, "feedback is required when rejecting")
		}
	case "edit_payload":
		if in.Payload == nil {
			return nil, errCode(CodeBadInput, "payload is required for edit_payload")
		}
	default:
		return nil, errCode(CodeBadInput, "unsupported resolution action")
	}
	item, err := ext.BotsResolveInbox(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"item": item}, nil
}

func (s *Service) doBotsSetEnabled(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BotID   string `json:"botId"`
		Enabled *bool  `json:"enabled"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil || in.Enabled == nil {
		return nil, errCode(CodeBadInput, "botId and enabled are required")
	}
	in.BotID = strings.TrimSpace(in.BotID)
	if in.BotID == "" {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	enabled, err := ext.BotsSetEnabled(ctx, in.BotID, *in.Enabled)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"enabled": enabled}, nil
}

func (s *Service) doBotsDraftFromChat(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		Messages []BotDraftMessage `json:"messages"`
		Language string            `json:"language"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil || len(in.Messages) == 0 {
		return nil, errCode(CodeBadInput, "messages are required")
	}
	if len(in.Messages) > 10 {
		in.Messages = in.Messages[len(in.Messages)-10:]
	}
	cleaned := make([]BotDraftMessage, 0, len(in.Messages))
	for _, m := range in.Messages {
		role := strings.TrimSpace(m.Role)
		if role != "user" && role != "assistant" {
			return nil, errCode(CodeBadInput, "message role must be user or assistant")
		}
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		if len([]rune(content)) > 4000 {
			content = string([]rune(content)[:4000])
		}
		cleaned = append(cleaned, BotDraftMessage{Role: role, Content: content})
	}
	if len(cleaned) == 0 {
		return nil, errCode(CodeBadInput, "messages cannot be empty")
	}
	res, err := ext.BotsDraftFromChat(ctx, cleaned, strings.TrimSpace(in.Language))
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doBotsCreateSimple(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	// 严禁接受客户端提交的 playbook / triggers / capabilities 字段（服务端强制构建 2 节点轻量 Bot）。
	var raw map[string]json.RawMessage
	if len(params) == 0 || json.Unmarshal(params, &raw) != nil {
		return nil, errCode(CodeBadInput, "name and systemPrompt are required")
	}
	for _, forbidden := range []string{"playbook", "triggers", "capabilities", "workflows", "budget", "schedulePolicy"} {
		if _, exists := raw[forbidden]; exists {
			return nil, errCode(CodeBadInput, forbidden+" is not allowed in bots.createSimple")
		}
	}
	var in BotCreateSimpleReq
	if json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "invalid request payload")
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(in.Description)
	in.SystemPrompt = strings.TrimSpace(in.SystemPrompt)
	in.Icon = strings.TrimSpace(in.Icon)
	in.ModelRef = strings.TrimSpace(in.ModelRef)
	if in.Name == "" || in.SystemPrompt == "" {
		return nil, errCode(CodeBadInput, "name and systemPrompt are required")
	}
	if len([]rune(in.Name)) > 80 {
		return nil, errCode(CodeBadInput, "name is too long")
	}
	if len([]rune(in.SystemPrompt)) > 4000 {
		return nil, errCode(CodeBadInput, "systemPrompt is too long")
	}
	if strings.HasPrefix(in.Icon, "data:") {
		in.Icon = ""
	}
	bot, err := ext.BotsCreateSimple(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"bot": bot}, nil
}

func (s *Service) doBotsReplayStep(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		RunID  string `json:"runId"`
		NodeID string `json:"nodeId"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "runId and nodeId are required")
	}
	in.RunID = strings.TrimSpace(in.RunID)
	in.NodeID = strings.TrimSpace(in.NodeID)
	if in.RunID == "" || in.NodeID == "" {
		return nil, errCode(CodeBadInput, "runId and nodeId are required")
	}
	run, err := ext.BotsReplayStep(ctx, in.RunID, in.NodeID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"run": run}, nil
}

func (s *Service) doBotsDLQList(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BotID string `json:"botId"`
	}
	if len(params) > 0 && json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "invalid params")
	}
	items, err := ext.BotsDLQList(ctx, strings.TrimSpace(in.BotID))
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"items": items}, nil
}

func (s *Service) doBotsReplayDLQ(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		ID      string         `json:"id"`
		Payload map[string]any `json:"payload"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "id is required")
	}
	in.ID = strings.TrimSpace(in.ID)
	if in.ID == "" {
		return nil, errCode(CodeBadInput, "id is required")
	}
	run, err := ext.BotsReplayDLQ(ctx, in.ID, in.Payload)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"run": run}, nil
}

func (s *Service) doBotsDismissDLQ(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		ID string `json:"id"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "id is required")
	}
	in.ID = strings.TrimSpace(in.ID)
	if in.ID == "" {
		return nil, errCode(CodeBadInput, "id is required")
	}
	ok, err := ext.BotsDismissDLQ(ctx, in.ID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"dismissed": ok}, nil
}

func (s *Service) doBotsLedgerList(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BotID string `json:"botId"`
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	in.BotID = strings.TrimSpace(in.BotID)
	if in.BotID == "" {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	if in.Limit <= 0 || in.Limit > 100 {
		in.Limit = 100
	}
	records, err := ext.BotsLedgerList(ctx, in.BotID, strings.TrimSpace(in.Query), in.Limit)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"records": records}, nil
}

func (s *Service) doBotsExample(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BotID      string `json:"botId"`
		WorkflowID string `json:"workflowId"`
		Language   string `json:"language"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	in.BotID = strings.TrimSpace(in.BotID)
	if in.BotID == "" {
		return nil, errCode(CodeBadInput, "botId is required")
	}
	res, err := ext.BotsExample(ctx, in.BotID, strings.TrimSpace(in.WorkflowID), strings.TrimSpace(in.Language))
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doBlackboardsList(ctx context.Context) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	boards, err := ext.BlackboardsList(ctx)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"boards": boards}, nil
}

func (s *Service) doBlackboardsEntries(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BoardID string `json:"boardId"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "boardId is required")
	}
	in.BoardID = strings.TrimSpace(in.BoardID)
	if in.BoardID == "" {
		return nil, errCode(CodeBadInput, "boardId is required")
	}
	res, err := ext.BlackboardsEntries(ctx, in.BoardID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doBlackboardsReleaseLease(ctx context.Context, params json.RawMessage) (any, error) {
	ext, err := s.botsExt()
	if err != nil {
		return nil, err
	}
	var in struct {
		BoardID string `json:"boardId"`
		Key     string `json:"key"`
	}
	if len(params) == 0 || json.Unmarshal(params, &in) != nil {
		return nil, errCode(CodeBadInput, "boardId and key are required")
	}
	in.BoardID = strings.TrimSpace(in.BoardID)
	in.Key = strings.TrimSpace(in.Key)
	if in.BoardID == "" || in.Key == "" {
		return nil, errCode(CodeBadInput, "boardId and key are required")
	}
	ok, err := ext.BlackboardsReleaseLease(ctx, in.BoardID, in.Key)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"released": ok}, nil
}
