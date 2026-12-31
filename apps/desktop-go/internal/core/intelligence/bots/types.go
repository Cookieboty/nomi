// Package bots implements Nomi's stateful durable Bot actors, step-checkpointed
// DAG execution engine, actor scheduler, entity ledger, HITL inbox, and DLQ.
package bots

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	SchemaVersion                    = 1
	DefaultStepTimeoutMs       int64 = 120_000
	DefaultInteractiveStepTimeout    = 30 * time.Minute
	DefaultInteractiveMaxStepTimeout = 4 * time.Hour
)

// Node types supported by PlaybookDAG (4 categories, 12 canonical primitives).
const (
	NodeTrigger         = "trigger"
	NodeRouter          = "router"
	NodeParallelMap     = "parallel_map"
	NodeEvaluatorLoop   = "evaluator_loop"
	NodeHITLGate        = "hitl_gate"
	NodeLLM             = "llm"
	NodeAgent           = "agent"
	NodeConnectorAction = "connector_action"
	NodeTransform       = "transform"
	NodeLedgerOp        = "ledger_op"
	NodeBlackboardOp    = "blackboard_op"
	NodeEmitEvent       = "emit_event"
)

// AllNodeTypes lists all canonical node types recognized by validation and execution.
var AllNodeTypes = []string{
	NodeTrigger,
	NodeRouter,
	NodeParallelMap,
	NodeEvaluatorLoop,
	NodeHITLGate,
	NodeLLM,
	NodeAgent,
	NodeConnectorAction,
	NodeTransform,
	NodeLedgerOp,
	NodeBlackboardOp,
	NodeEmitEvent,
}

// BotRun status constants.
const (
	RunQueued          = "queued"
	RunRunning         = "running"
	RunWaitingApproval = "waiting_approval"
	RunCompleted       = "completed"
	RunFailed          = "failed"
	RunCancelled       = "cancelled"
	RunDeadLettered    = "dead_lettered"
)

// StepCheckpoint status constants.
const (
	StepPending         = "pending"
	StepRunning         = "running"
	StepWaitingApproval = "waiting_approval"
	StepCompleted       = "completed"
	StepFailed          = "failed"
	StepSkipped         = "skipped"
)

// Actor scheduling modes.
const (
	ScheduleSerial     = "serial"
	ScheduleConcurrent = "concurrent"
	ScheduleBatch      = "batch"
	ScheduleReactive   = "reactive"
)

// HITL inbox item statuses and structured resolution actions.
const (
	HITLPending  = "pending"
	HITLApproved = "approved"
	HITLRejected = "rejected"
	HITLEdited   = "edited"
	HITLExpired  = "expired"

	HITLActionApprove            = "approve"
	HITLActionRejectWithFeedback = "reject_with_feedback"
	HITLActionEditPayload        = "edit_payload"
	HITLActionAbort              = "abort"
)

// DLQ item statuses.
const (
	DLQOpen      = "open"
	DLQReplayed  = "replayed"
	DLQDismissed = "dismissed"
)

// SafeOutput action enforcement modes.
const (
	SafeModeAuto            = "auto"
	SafeModeRequireApproval = "require_approval"
	SafeModeDeny            = "deny"
)

// BotRuntimeSpec pins a Bot's default execution runtime (Nomi gateway model or builtin CLI).
type BotRuntimeSpec struct {
	Kind            string `json:"kind"` // "nomi" | "cli"
	ModelRef        string `json:"modelRef,omitempty"`
	Cli             string `json:"cli,omitempty"`
	Source          string `json:"source,omitempty"` // "local" | "official" | "thirdParty"
	AccountID       string `json:"accountId,omitempty"`
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
}

// BotSpec declares a durable Bot actor, its triggers, schedule policy, PlaybookDAG,
// capability grants, ledger schema, and budget guardrails.
type BotSpec struct {
	Workflows      []Workflow      `json:"workflows,omitempty"`
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Description    string          `json:"description,omitempty"`
	Icon           string          `json:"icon,omitempty"`
	Enabled        bool            `json:"enabled"`
	Source         string          `json:"source"` // user | plugin:<id> | template:<id>
	Version        int             `json:"version"`
	Runtime        *BotRuntimeSpec `json:"runtime,omitempty"`
	Triggers       []TriggerSpec   `json:"triggers"`
	SchedulePolicy SchedulePolicy  `json:"schedulePolicy"`
	Playbook       PlaybookDAG     `json:"playbook"`
	LedgerSchema   json.RawMessage `json:"ledgerSchema,omitempty"`
	Capabilities   CapabilityGrant `json:"capabilities"`
	Budget         BudgetPolicy    `json:"budget"`
	CreatedAt      int64           `json:"createdAt"`
	UpdatedAt      int64           `json:"updatedAt"`
}

// TriggerSpec binds an inbound trigger source to a Bot.
type TriggerSpec struct {
	ID      string         `json:"id"`
	Kind    string         `json:"kind"` // manual | schedule | filewatch | webhook | github | email | blackboard_watch | bot_event
	Enabled bool           `json:"enabled"`
	Config  map[string]any `json:"config,omitempty"`
}

// CircuitBreakerPolicy pauses a serial Bot after consecutive failures.
type CircuitBreakerPolicy struct {
	ConsecutiveFailures int   `json:"consecutiveFailures"`
	CooldownMs          int64 `json:"cooldownMs"`
	PauseOnTrip         bool  `json:"pauseOnTrip"`
}

// SchedulePolicy controls Meso-level queueing, concurrency, batching, and circuit breaking.
type SchedulePolicy struct {
	Mode           string                `json:"mode"` // serial | concurrent | batch | reactive
	MaxConcurrency int                   `json:"maxConcurrency"`
	DedupeKeyExpr  string                `json:"dedupeKeyExpr,omitempty"`
	BatchWindowMs  int64                 `json:"batchWindowMs,omitempty"`
	BatchMaxItems  int                   `json:"batchMaxItems,omitempty"`
	DebounceMs     int64                 `json:"debounceMs,omitempty"`
	MaxRetries     int                   `json:"maxRetries,omitempty"`
	CircuitBreaker *CircuitBreakerPolicy `json:"circuitBreaker,omitempty"`
}

// PlaybookDAG is the canonical visual + execution DAG IR.
type PlaybookDAG struct {
	SchemaVersion int          `json:"schemaVersion"`
	Nodes         []DAGNode    `json:"nodes"`
	Edges         []DAGEdge    `json:"edges"`
	Viewport      *DAGViewport `json:"viewport,omitempty"`
}

type NodePosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type DAGNode struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Label    string         `json:"label"`
	Position NodePosition   `json:"position"`
	Config   map[string]any `json:"config,omitempty"`
}

type DAGEdge struct {
	ID           string `json:"id"`
	Source       string `json:"source"`
	SourceHandle string `json:"sourceHandle,omitempty"`
	Target       string `json:"target"`
	TargetHandle string `json:"targetHandle,omitempty"`
	Label        string `json:"label,omitempty"`
}

type DAGViewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

type ConnectionGrant struct {
	ConnectionID string   `json:"connectionId"`
	Capabilities []string `json:"capabilities"`
	Resources    []string `json:"resources"`
}

// SafeOutputRule constrains external/mutating actions for a Bot.
type SafeOutputRule struct {
	Action           string `json:"action"`
	Mode             string `json:"mode"` // auto | require_approval | deny
	// AllowWhenTainted is deprecated and retained only for schema compatibility;
	// it is ignored under the Spec §3.4 taint escalation invariant.
	AllowWhenTainted bool `json:"allowWhenTainted,omitempty"`
}

type ComputerPolicy struct {
	AllowAx           bool     `json:"allowAx,omitempty"`
	AllowPointer      bool     `json:"allowPointer,omitempty"`
	AllowedApps       []string `json:"allowedApps,omitempty"`
	RequireIsolation  bool     `json:"requireIsolation,omitempty"`
	MaxActionsPerStep int      `json:"maxActionsPerStep,omitempty"`
}

type CapabilityGrant struct {
	ScheduledPage       string            `json:"scheduledPage,omitempty"`
	ProjectID           string            `json:"projectId,omitempty"`
	AllowedPaths        []string          `json:"allowedPaths,omitempty"`
	ProjectOps          *bool             `json:"projectOps,omitempty"`
	Delegation          *bool             `json:"delegation,omitempty"`
	Browser             *bool             `json:"browser,omitempty"`
	Computer            *ComputerPolicy   `json:"computer,omitempty"`
	AllowedTools        []string          `json:"allowedTools,omitempty"`
	AllowedCustomAgents []string          `json:"allowedCustomAgents,omitempty"`
	Connections         []ConnectionGrant `json:"connections,omitempty"`
	SafeOutputs         []SafeOutputRule  `json:"safeOutputs,omitempty"`
}

type BudgetPolicy struct {
	MaxStepsPerRun    int     `json:"maxStepsPerRun"`
	MaxLoopIterations int     `json:"maxLoopIterations"`
	MaxHops           int     `json:"maxHops"`
	MaxTokensPerRun   int64   `json:"maxTokensPerRun,omitempty"`
	DailyTokenLimit   int64   `json:"dailyTokenLimit,omitempty"`
	DailyCostUsdLimit float64 `json:"dailyCostUsdLimit,omitempty"`
	StepTimeoutMs     int64   `json:"stepTimeoutMs,omitempty"`
}

type RunUsage struct {
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	TotalTokens  int64   `json:"totalTokens"`
	CostUsd      float64 `json:"costUsd"`
}

type BotRun struct {
	WorkflowID          string            `json:"workflowId,omitempty"`
	WorkflowName        string            `json:"workflowName,omitempty"`
	ID                  string            `json:"id"`
	BotID               string            `json:"botId"`
	Status              string            `json:"status"`
	TriggerKind         string            `json:"triggerKind"`
	TriggerPayload      any               `json:"triggerPayload,omitempty"`
	CausationID         string            `json:"causationId,omitempty"`
	CorrelationID       string            `json:"correlationId,omitempty"`
	HopCount            int               `json:"hopCount"`
	TaintedFromExternal bool              `json:"taintedFromExternal"`
	Usage               RunUsage          `json:"usage"`
	PlaybookSnapshot    *PlaybookSnapshot `json:"playbookSnapshot,omitempty"`
	LeaseOwner          string            `json:"leaseOwner,omitempty"`
	LeaseExpires        int64             `json:"leaseExpires,omitempty"`
	StartedAt           int64             `json:"startedAt"`
	ActiveStartedAt     int64             `json:"activeStartedAt,omitempty"`
	ActiveDurationMs    int64             `json:"activeDurationMs,omitempty"`
	FinishedAt          *int64            `json:"finishedAt,omitempty"`
	Error               string            `json:"error,omitempty"`
}

// RunUpdatedEvent is the lightweight status projection emitted over bots.runUpdated.
type RunUpdatedEvent struct {
	ID          string `json:"id"`
	BotID       string `json:"botId"`
	Status      string `json:"status"`
	TriggerKind string `json:"triggerKind,omitempty"`
	StartedAt   int64  `json:"startedAt,omitempty"`
	FinishedAt  *int64 `json:"finishedAt,omitempty"`
	Error       string `json:"error,omitempty"`
}

func (r BotRun) ToUpdatedEvent() RunUpdatedEvent {
	return RunUpdatedEvent{
		ID:          r.ID,
		BotID:       r.BotID,
		Status:      r.Status,
		TriggerKind: r.TriggerKind,
		StartedAt:   r.StartedAt,
		FinishedAt:  r.FinishedAt,
		Error:       r.Error,
	}
}

// PlaybookSnapshot freezes the bot definition active at run creation so recovery and replay
// remain isolated from later edits.
type PlaybookSnapshot struct {
	WorkflowID   string          `json:"workflowId,omitempty"`
	WorkflowName string          `json:"workflowName,omitempty"`
	Runtime      *BotRuntimeSpec `json:"runtime,omitempty"`
	Playbook     PlaybookDAG     `json:"playbook"`
	Capabilities CapabilityGrant `json:"capabilities"`
	Budget       BudgetPolicy    `json:"budget"`
}

type StepCheckpoint struct {
	RunID         string           `json:"runId"`
	NodeID        string           `json:"nodeId"`
	Attempt       int              `json:"attempt"`
	Status        string           `json:"status"`
	Input         any              `json:"input,omitempty"`
	Output        any              `json:"output,omitempty"`
	Trace         []map[string]any `json:"trace,omitempty"`
	SelectedPorts []string         `json:"selectedPorts,omitempty"`
	StartedAt     int64            `json:"startedAt"`
	FinishedAt    *int64           `json:"finishedAt,omitempty"`
	DurationMs    int64            `json:"durationMs"`
	TokensUsed    int64            `json:"tokensUsed"`
	Error         string           `json:"error,omitempty"`
}

// LedgerRecord stores durable per-entity state owned by a Bot.
type LedgerRecord struct {
	BotID     string         `json:"botId"`
	EntityKey string         `json:"entityKey"`
	Status    string         `json:"status"`
	Title     string         `json:"title"`
	Data      map[string]any `json:"data,omitempty"`
	Tags      []string       `json:"tags,omitempty"`
	LastRunID string         `json:"lastRunId,omitempty"`
	Tainted   bool           `json:"tainted,omitempty"`
	Version   int            `json:"version"`
	CreatedAt int64          `json:"createdAt"`
	UpdatedAt int64          `json:"updatedAt"`
}

type HITLProvenance struct {
	TriggerKind string `json:"triggerKind"`
	CausationID string `json:"causationId,omitempty"`
	Summary     string `json:"summary"`
	Tainted     bool   `json:"tainted"`
}

type HITLResolution struct {
	Action   string         `json:"action"` // approve | reject_with_feedback | edit_payload | abort
	Feedback string         `json:"feedback,omitempty"`
	Payload  map[string]any `json:"payload,omitempty"`
}

// BrowserHandoff describes a durable user-only browser step. Entry is always a
// sanitized public URL and Tab is an app-owned tab key, never a credential or
// page snapshot.
type BrowserHandoff struct {
	InboxID string `json:"inboxId"`
	BotID   string `json:"botId"`
	RunID   string `json:"runId"`
	NodeID  string `json:"nodeId"`
	Actor   string `json:"actor"`
	Site    string `json:"site"`
	Entry   string `json:"entry"`
	Tab     string `json:"tab"`
	Reason  string `json:"reason"`
}

type HITLInboxItem struct {
	ID             string          `json:"id"`
	BotID          string          `json:"botId"`
	RunID          string          `json:"runId"`
	NodeID         string          `json:"nodeId"`
	Title          string          `json:"title"`
	TargetAction   string          `json:"targetAction,omitempty"`
	Status         string          `json:"status"`
	Provenance     HITLProvenance  `json:"provenance"`
	ImpactDiff     map[string]any  `json:"impactDiff,omitempty"`
	AllowedActions []string        `json:"allowedActions"`
	Resolution     *HITLResolution `json:"resolution,omitempty"`
	CreatedAt      int64           `json:"createdAt"`
	ResolvedAt     *int64          `json:"resolvedAt,omitempty"`
}

type DLQEntry struct {
	ID                  string           `json:"id"`
	BotID               string           `json:"botId"`
	RunID               string           `json:"runId"`
	FailedNodeID        string           `json:"failedNodeId,omitempty"`
	ErrorCode           string           `json:"errorCode,omitempty"`
	ErrorMessage        string           `json:"errorMessage"`
	TriggerKind         string           `json:"triggerKind,omitempty"`
	TaintedFromExternal bool             `json:"taintedFromExternal,omitempty"`
	CausationID         string           `json:"causationId,omitempty"`
	CorrelationID       string           `json:"correlationId,omitempty"`
	HopCount            int              `json:"hopCount,omitempty"`
	TriggerPayload      any              `json:"triggerPayload,omitempty"`
	Checkpoints         []StepCheckpoint `json:"checkpoints,omitempty"`
	AffectedEntityKeys  []string         `json:"affectedEntityKeys,omitempty"`
	LedgerSnapshot      []LedgerRecord   `json:"ledgerSnapshot,omitempty"`
	RetryCount          int              `json:"retryCount"`
	Status              string           `json:"status"` // open | replayed | dismissed
	CreatedAt           int64            `json:"createdAt"`
}

type TriggerInboxItem struct {
	ID                  string         `json:"id"`
	ConnectorID         string         `json:"connectorId,omitempty"`
	TriggerKind         string         `json:"triggerKind"`
	TargetBotID         string         `json:"targetBotId,omitempty"`
	DedupeKey           string         `json:"dedupeKey"`
	Payload             map[string]any `json:"payload,omitempty"`
	CausationID         string         `json:"causationId,omitempty"`
	CorrelationID       string         `json:"correlationId,omitempty"`
	HopCount            int            `json:"hopCount,omitempty"`
	TaintedFromExternal bool           `json:"taintedFromExternal,omitempty"`
	Status              string         `json:"status"` // pending | consumed
	CreatedAt           int64          `json:"createdAt"`
	ConsumedAt          *int64         `json:"consumedAt,omitempty"`
}

type TriggerState struct {
	Key        string `json:"key"`
	LastFireAt int64  `json:"lastFireAt"`
	BufferJSON string `json:"bufferJson,omitempty"`
	UpdatedAt  int64  `json:"updatedAt"`
}

type TriggerEvent struct {
	WorkflowID          string         `json:"workflowId,omitempty"`
	BotID               string         `json:"botId"`
	TriggerKind         string         `json:"triggerKind"`
	Payload             map[string]any `json:"payload,omitempty"`
	CausationID         string         `json:"causationId,omitempty"`
	CorrelationID       string         `json:"correlationId,omitempty"`
	HopCount            int            `json:"hopCount,omitempty"`
	TaintedFromExternal bool           `json:"taintedFromExternal,omitempty"`
}

type ValidationIssue struct {
	Severity string `json:"severity"` // error | warning
	NodeID   string `json:"nodeId,omitempty"`
	EdgeID   string `json:"edgeId,omitempty"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

type ValidationResult struct {
	Valid  bool              `json:"valid"`
	Issues []ValidationIssue `json:"issues"`
}

type RunLiveState struct {
	NodeID    string           `json:"nodeId,omitempty"`
	Seq       int64            `json:"seq"`
	Text      string           `json:"text,omitempty"`
	Thinking  *bool            `json:"thinking,omitempty"`
	Trace     []map[string]any `json:"trace,omitempty"`
	StartedAt int64            `json:"startedAt,omitempty"`
	UpdatedAt int64            `json:"updatedAt,omitempty"`
}

type RunDetail struct {
	Run         BotRun           `json:"run"`
	Checkpoints []StepCheckpoint `json:"checkpoints"`
	Live        *RunLiveState    `json:"live,omitempty"`
}

// NormalizeDefaults fills zero-valued policy fields with safe M1 defaults and guarantees non-nil slices.
func (b *BotSpec) NormalizeDefaults() {
	if strings.TrimSpace(b.Name) == "" {
		b.Name = nonEmpty(b.ID, "Untitled Bot")
	}
	if b.Version <= 0 {
		b.Version = SchemaVersion
	}
	if b.Source == "" {
		b.Source = "user"
	}
	if b.Triggers == nil {
		b.Triggers = []TriggerSpec{}
	}
	if b.Playbook.SchemaVersion <= 0 {
		b.Playbook.SchemaVersion = SchemaVersion
	}
	if b.Playbook.Nodes == nil {
		b.Playbook.Nodes = []DAGNode{}
	}
	if b.Playbook.Edges == nil {
		b.Playbook.Edges = []DAGEdge{}
	}
	if b.Capabilities.Connections == nil {
		b.Capabilities.Connections = []ConnectionGrant{}
	}
	if b.Capabilities.SafeOutputs == nil {
		b.Capabilities.SafeOutputs = []SafeOutputRule{}
	}
	if b.SchedulePolicy.Mode == "" {
		b.SchedulePolicy.Mode = ScheduleSerial
	}
	if b.SchedulePolicy.MaxConcurrency <= 0 {
		b.SchedulePolicy.MaxConcurrency = 3
	}
	if b.SchedulePolicy.MaxConcurrency > 16 {
		b.SchedulePolicy.MaxConcurrency = 16
	}
	if b.SchedulePolicy.BatchMaxItems <= 0 {
		b.SchedulePolicy.BatchMaxItems = 20
	}
	if b.Budget.MaxStepsPerRun <= 0 {
		b.Budget.MaxStepsPerRun = 30
	}
	if b.Budget.MaxLoopIterations <= 0 {
		b.Budget.MaxLoopIterations = 5
	}
	if b.Budget.MaxHops <= 0 {
		b.Budget.MaxHops = 5
	}
	if b.Budget.StepTimeoutMs <= 0 {
		b.Budget.StepTimeoutMs = DefaultStepTimeoutMs
	}
}
