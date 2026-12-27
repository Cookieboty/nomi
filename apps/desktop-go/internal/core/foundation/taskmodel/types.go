// Package taskmodel：持续任务与委派/看板共享的纯数据模型、状态常量与无副作用辅助函数。
package taskmodel

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/recurrence"
)

const SchemaVersion = 1

// AutoPauseAfterFailures：重复任务连续失败多少次自动暂停
const AutoPauseAfterFailures = 3

// ArtifactImage：生成的图片；ArtifactFile：改动的文件；ArtifactVideo：生成的视频
const (
	ArtifactImage = "image"
	ArtifactFile  = "file"
	ArtifactVideo = "video"
)

// 任务状态（TaskStatus）
const (
	StatusIdle           = "idle"
	StatusQueued         = "queued"
	StatusRunning        = "running"
	StatusWaitingUser    = "waiting_user"
	StatusNeedsReconcile = "needs_reconcile"
	StatusAwaitingAccept = "awaiting_accept"
	StatusDone           = "done"
	StatusFailed         = "failed"
	StatusCancelled      = "cancelled"
	StatusExpired        = "expired"
)

// TerminalStatuses：结束态，不再触发、不再接受执行回报
var TerminalStatuses = []string{StatusDone, StatusFailed, StatusCancelled, StatusExpired}

// InboxStatuses：需要用户处理、出现在收件箱里的状态
var InboxStatuses = []string{
	StatusWaitingUser, StatusNeedsReconcile, StatusAwaitingAccept, StatusFailed, StatusExpired,
}

func IsTerminal(s string) bool { return slices.Contains(TerminalStatuses, s) }

// Trigger：触发器的判别联合：manual | schedule{at,repeat?,catchUpMs?} | event{sourceId,filter,cooldownMs?,mode}
type Trigger struct {
	Kind       string             `json:"kind"`
	At         *int64             `json:"at,omitempty"`
	Repeat     *recurrence.Repeat `json:"repeat,omitempty"`
	CatchUpMs  *int64             `json:"catchUpMs,omitempty"`
	SourceID   *string            `json:"sourceId,omitempty"`
	Filter     json.RawMessage    `json:"filter,omitempty"`
	CooldownMs *int64             `json:"cooldownMs,omitempty"`
	Mode       *string            `json:"mode,omitempty"`
}

// ExecutorSpec：notify{text} | nomi{...} | cli{...}
type ExecutorSpec struct {
	Kind            string    `json:"kind"`
	Text            *string   `json:"text,omitempty"`
	Model           *string   `json:"model,omitempty"`
	Tools           *[]string `json:"tools,omitempty"`
	Scenario        *string   `json:"scenario,omitempty"`
	Toolset         *string   `json:"toolset,omitempty"`
	Cli             *string   `json:"cli,omitempty"`
	Cwd             *string   `json:"cwd,omitempty"`
	Project         *string   `json:"projectId,omitempty"`
	Isolation       *string   `json:"isolation,omitempty"`
	BaseBranch      *string   `json:"baseBranch,omitempty"`
	ReasoningEffort *string   `json:"reasoningEffort,omitempty"`
	Source          *string   `json:"source,omitempty"`
	AccountID       *string   `json:"accountId,omitempty"`
	PresetID        *string   `json:"presetId,omitempty"`
	Brief           *Brief    `json:"brief,omitempty"`
	AskCommands     *bool     `json:"askCommands,omitempty"`
	CallID          *string   `json:"callId,omitempty"`
	Attachments     []string  `json:"attachments,omitempty"`
}

// Brief：ExecutorSpec cli / nomi 的 brief
type Brief struct {
	DoneWhen   string  `json:"doneWhen"`
	Context    *string `json:"context,omitempty"`
	OutOfScope *string `json:"outOfScope,omitempty"`
}

var (
	TaskPriorities = []string{"urgent", "high", "medium", "low"}
	TaskCategories = []string{"coding", "review", "research", "writing", "monitor", "chore"}
)

type ConnectionGrant struct {
	ConnectionID string   `json:"connectionId"`
	Capabilities []string `json:"capabilities"`
	Resources    []string `json:"resources"`
}

type Grant struct {
	Version     int               `json:"version"`
	Level       int               `json:"level"`
	Paths       []string          `json:"paths"`
	Connections []ConnectionGrant `json:"connections"`
	Clis        *[]string         `json:"clis,omitempty"`
	AutoJudge   *bool             `json:"autoJudge,omitempty"`
	Sandbox     []string          `json:"sandbox,omitempty"`
	GrantedAt   int64             `json:"grantedAt"`
	ExpiresAt   *int64            `json:"expiresAt,omitempty"`
	RevokedAt   *int64            `json:"revokedAt,omitempty"`
}

type Budget struct {
	MaxRetries int `json:"maxRetries"`
}

type Wait struct {
	Kind      string  `json:"kind"`
	RequestID *string `json:"requestId,omitempty"`
	Detail    *string `json:"detail,omitempty"`
	ResumeTo  string  `json:"resumeTo"`
}

type ExecutionSnapshot struct {
	GrantVersion    int     `json:"grantVersion"`
	ProviderID      *string `json:"providerId,omitempty"`
	Endpoint        *string `json:"endpoint,omitempty"`
	Model           *string `json:"model,omitempty"`
	Cli             *string `json:"cli,omitempty"`
	Source          *string `json:"source,omitempty"`
	AccountID       *string `json:"accountId,omitempty"`
	Cwd             *string `json:"cwd,omitempty"`
	ReasoningEffort *string `json:"reasoningEffort,omitempty"`
	Worktree        *string `json:"worktree,omitempty"`
}

type TaskError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Artifact struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

type AttemptResult struct {
	Summary   string     `json:"summary"`
	Artifacts []Artifact `json:"artifacts"`
}

type AttemptCause struct {
	Kind     string           `json:"kind"`
	EventKey *string          `json:"eventKey,omitempty"`
	Note     *string          `json:"note,omitempty"`
	Answer   *Answer          `json:"answer,omitempty"`
	Images   []string         `json:"images,omitempty"`
	FollowUp *FollowUpContext `json:"followUp,omitempty"`
}

type FollowUpContext struct {
	Text            string `json:"text"`
	PreviousSummary string `json:"previousSummary,omitempty"`
}

func (c AttemptCause) FromExternalEvent() bool {
	return c.Kind == "event" || (c.EventKey != nil && *c.EventKey != "")
}

type Usage struct {
	InputTokens  int64    `json:"inputTokens"`
	OutputTokens int64    `json:"outputTokens"`
	CostUsd      *float64 `json:"costUsd,omitempty"`
	CostKnown    bool     `json:"costKnown"`
}

type Carrier struct {
	TabID       *string  `json:"tabId,omitempty"`
	SessionID   *string  `json:"sessionId,omitempty"`
	Cwd         *string  `json:"cwd,omitempty"`
	Worktree    *string  `json:"worktree,omitempty"`
	SourceCwd   *string  `json:"sourceCwd,omitempty"`
	GitRoot     *string  `json:"gitRoot,omitempty"`
	BeforeFiles []string `json:"beforeFiles,omitempty"`
}

type Attempt struct {
	ID        string            `json:"id"`
	TaskID    string            `json:"taskId"`
	Gen       int               `json:"gen"`
	Cause     AttemptCause      `json:"cause"`
	Snapshot  ExecutionSnapshot `json:"snapshot"`
	Status    string            `json:"status"`
	StartedAt int64             `json:"startedAt"`
	EndedAt   *int64            `json:"endedAt,omitempty"`
	Usage     Usage             `json:"usage"`
	Result    *AttemptResult    `json:"result,omitempty"`
	Error     *TaskError        `json:"error,omitempty"`
	Carrier   *Carrier          `json:"carrier,omitempty"`
}

type Answer struct {
	RequestID *string `json:"requestId,omitempty"`
	Approve   bool    `json:"approve"`
	Input     *string `json:"input,omitempty"`
	OptionID  *string `json:"optionId,omitempty"`
}

type PendingRun struct {
	Cause     string   `json:"cause"`
	EventKey  *string  `json:"eventKey,omitempty"`
	Note      *string  `json:"note,omitempty"`
	Answer    *Answer  `json:"answer,omitempty"`
	NotBefore *int64   `json:"notBefore,omitempty"`
	Images    []string `json:"images,omitempty"`
}

type Origin struct {
	ConversationID *string `json:"conversationId,omitempty"`
	CreatedBy      string  `json:"createdBy"`
	CreatedAt      int64   `json:"createdAt"`
	Via            *string `json:"via,omitempty"`
	SourceID       *string `json:"sourceId,omitempty"`
}

type QueueInfo struct {
	Reason        string `json:"reason"`
	Position      int    `json:"position"`
	RetryAt       *int64 `json:"retryAt,omitempty"`
	ActiveCount   int    `json:"activeCount"`
	MaxConcurrent int    `json:"maxConcurrent"`
}

func IsConversationBacked(t Task) bool {
	return t.Origin.Via != nil && (*t.Origin.Via == "delegate" || *t.Origin.Via == "handoff")
}

func NeedsUserAction(t Task, conversationOwns bool) bool {
	if t.ArchivedAt != nil {
		return false
	}
	switch t.Status {
	case StatusWaitingUser, StatusNeedsReconcile:
		return true
	case StatusAwaitingAccept:
		return !conversationOwns
	case StatusFailed, StatusExpired:
		return !IsConversationBacked(t) && t.AckedAt == nil
	default:
		return false
	}
}

type Task struct {
	ID                  string       `json:"id"`
	Title               string       `json:"title"`
	Goal                string       `json:"goal"`
	Origin              Origin       `json:"origin"`
	Trigger             Trigger      `json:"trigger"`
	Executor            ExecutorSpec `json:"executor"`
	Grant               Grant        `json:"grant"`
	Budget              Budget       `json:"budget"`
	Acceptance          string       `json:"acceptance"`
	Priority            *string      `json:"priority,omitempty"`
	Category            *string      `json:"category,omitempty"`
	Status              string       `json:"status"`
	Enabled             bool         `json:"enabled"`
	Gen                 int          `json:"gen"`
	RetryCount          int          `json:"retryCount"`
	ConsecutiveFailures int          `json:"consecutiveFailures"`
	Wait                *Wait        `json:"wait,omitempty"`
	Pending             *PendingRun  `json:"pending,omitempty"`
	LastAttemptID       *string      `json:"lastAttemptId,omitempty"`
	NextRunAt           *int64       `json:"nextRunAt,omitempty"`
	LastError           *TaskError   `json:"lastError,omitempty"`
	EndedAt             *int64       `json:"endedAt,omitempty"`
	ArchivedAt          *int64       `json:"archivedAt,omitempty"`
	ArchiveReason       *string      `json:"archiveReason,omitempty"`
	AckedAt             *int64       `json:"ackedAt,omitempty"`
	LastRunStatus       *string      `json:"lastRunStatus,omitempty"`
	LastRunAt           *int64       `json:"lastRunAt,omitempty"`
	UpdatedAt           int64        `json:"updatedAt"`
	SchemaVersion       int          `json:"schemaVersion"`
}

type Record struct {
	Task     Task      `json:"task"`
	Attempts []Attempt `json:"attempts"`
}

type DelegatedInput struct {
	Title          string
	Goal           string
	ConversationID *string
	Executor       ExecutorSpec
	Level          int
	Paths          []string
	Category       string
	Priority       string
	Acceptance     string
}

type Command struct {
	Type      string   `json:"type"`
	Gen       *int     `json:"gen,omitempty"`
	RequestID *string  `json:"requestId,omitempty"`
	Approve   bool     `json:"approve,omitempty"`
	Input     *string  `json:"input,omitempty"`
	OptionID  *string  `json:"optionId,omitempty"`
	Feedback  string   `json:"feedback,omitempty"`
	Images    []string `json:"images,omitempty"`
	Outcome   string   `json:"outcome,omitempty"`
	Grant     *Grant   `json:"grant,omitempty"`
}

type CmdResult struct {
	OK      bool   `json:"ok"`
	Reason  string `json:"reason,omitempty"`
	Settled bool   `json:"-"`
	Gen     int    `json:"-"`
}

type CliPresetSpec struct {
	Cli             string
	Source          string
	AccountID       string
	Model           string
	ReasoningEffort string
}

type TaskRunSpec struct {
	Cli             string
	Source          string
	AccountID       string
	Model           string
	ReasoningEffort string
}

func strOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ResolveTaskRunSpec(resolve func(string) *CliPresetSpec, ex *ExecutorSpec) (TaskRunSpec, bool) {
	if ex == nil {
		return TaskRunSpec{}, true
	}
	if pid := strOr(ex.PresetID); pid != "" {
		if resolve == nil {
			return TaskRunSpec{}, false
		}
		ps := resolve(pid)
		if ps == nil {
			return TaskRunSpec{}, false
		}
		spec := TaskRunSpec{
			Cli:             ps.Cli,
			Source:          ps.Source,
			AccountID:       ps.AccountID,
			Model:           ps.Model,
			ReasoningEffort: ps.ReasoningEffort,
		}
		if exCli := strOr(ex.Cli); exCli == "" || exCli == ps.Cli {
			if m := strOr(ex.Model); m != "" {
				spec.Model = m
			}
			if e := strOr(ex.ReasoningEffort); e != "" {
				spec.ReasoningEffort = e
			}
		}
		return spec, true
	}
	return TaskRunSpec{
		Cli:             strOr(ex.Cli),
		Source:          strOr(ex.Source),
		AccountID:       strOr(ex.AccountID),
		Model:           strOr(ex.Model),
		ReasoningEffort: strOr(ex.ReasoningEffort),
	}, true
}

type runTaskKey struct{}

// WithRunTask registers the currently running task ID on ctx.
func WithRunTask(ctx context.Context, taskID string) context.Context {
	if ctx == nil || taskID == "" {
		return ctx
	}
	return context.WithValue(ctx, runTaskKey{}, taskID)
}

// RunTaskFrom returns the task ID associated with ctx, if any.
func RunTaskFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(runTaskKey{}).(string)
	return id
}
