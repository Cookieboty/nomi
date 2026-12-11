package swarm

import (
	"context"
	"errors"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

const (
	// DefaultMaxReviewRounds 互审打回默认上限，防止 worker 之间无限拉锯。
	DefaultMaxReviewRounds = 3
	// MaxWorkerTurns 单个 worker 在同一蜂群内的最大自动唤醒轮次。
	MaxWorkerTurns = 8
	// MaxWorkersPerSwarm 单个蜂群最大成员数。
	MaxWorkersPerSwarm = 6
	// ProposalTimeout 升级提议等待用户确认的超时时间。
	ProposalTimeout = 10 * time.Minute
	// MaxStoredNotifications 持久化通知历史最大条数。
	MaxStoredNotifications = 100
	// MaxStoredConsults 持久化跨主问询轨迹最大条数。
	MaxStoredConsults = 100
	// MaxPeerHopDepth 跨主 Nomi 自动唤醒接力最大跳数，超限退回顶部收件箱由用户拍板。
	MaxPeerHopDepth = 3
	// MaxJoinableRolePromptLen 「可被蜂群」会话角色提示词最大字符长度。
	MaxJoinableRolePromptLen = 2000
)

var (
	ErrNotFound          = errors.New("swarm not found")
	ErrAlreadyActive     = errors.New("swarm already active in conversation")
	ErrNoCLI             = errors.New("no coding assistant CLI available for swarm")
	ErrMergeConflict     = errors.New("swarm worktree merge has conflicts")
	ErrPeerNotAuthorized = errors.New("target conversation is neither linked nor joinable in workspace")
)

type WorkspaceMode = string

const (
	WorkspaceInherit  WorkspaceMode = "inherit"
	WorkspaceWorktree WorkspaceMode = "worktree"
)

type Status = string

const (
	StatusProposing Status = "proposing"
	StatusActive    Status = "active"
	StatusPaused    Status = "paused"
	StatusMerging   Status = "merging"
	StatusDone      Status = "done"
	StatusStopped   Status = "stopped"
	StatusError     Status = "error"
)

type WorkerStatus = string

const (
	WorkerQueued  WorkerStatus = "queued"
	WorkerWorking WorkerStatus = "working"
	WorkerWaiting WorkerStatus = "waiting"
	WorkerPaused  WorkerStatus = "paused"
	WorkerDone    WorkerStatus = "done"
	WorkerStopped WorkerStatus = "stopped"
	WorkerError   WorkerStatus = "error"
)

type BoardKind = string

const (
	KindBrief    BoardKind = "brief"
	KindUpdate   BoardKind = "update"
	KindReview   BoardKind = "review"
	KindHandoff  BoardKind = "handoff"
	KindQuestion BoardKind = "question"
	KindDecision BoardKind = "decision"
	KindSystem   BoardKind = "system"
)

type Usage struct {
	InputTokens      float64 `json:"inputTokens,omitempty"`
	OutputTokens     float64 `json:"outputTokens,omitempty"`
	CacheReadTokens  float64 `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens float64 `json:"cacheWriteTokens,omitempty"`
	CostUsd          float64 `json:"costUsd,omitempty"`
}

type RunnerSpec struct {
	ID              string `json:"id,omitempty"`
	Label           string `json:"label,omitempty"`
	CLI             string `json:"cli"`
	Source          string `json:"source,omitempty"`
	AccountID       string `json:"accountId,omitempty"`
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoningEffort,omitempty"`
}

type Worker struct {
	Name            string        `json:"name"`
	Role            string        `json:"role"`
	CLI             string        `json:"cli"`
	Source          string        `json:"source,omitempty"`
	AccountID       string        `json:"accountId,omitempty"`
	Model           string        `json:"model,omitempty"`
	ReasoningEffort string        `json:"reasoningEffort,omitempty"`
	WorkspaceMode          WorkspaceMode `json:"workspaceMode"`
	RequestedWorkspaceMode WorkspaceMode `json:"requestedWorkspaceMode,omitempty"`
	WorktreeDegraded       bool          `json:"worktreeDegraded,omitempty"`
	DegradeReason          string        `json:"degradeReason,omitempty"`
	Status                 WorkerStatus  `json:"status"`
	TabID         string        `json:"tabId,omitempty"`
	TaskID        string        `json:"taskId,omitempty"`
	WorktreePath  string        `json:"worktreePath,omitempty"`
	SourceCwd     string        `json:"sourceCwd,omitempty"`
	GitRoot       string        `json:"gitRoot,omitempty"`
	Branch        string        `json:"branch,omitempty"`
	Brief         string        `json:"brief"`
	ChangedFiles  []string      `json:"changedFiles"`
	Turns         int           `json:"turns"`
	ReviewRound   int           `json:"reviewRound"`
	Usage         *Usage        `json:"usage,omitempty"`
	Summary       string        `json:"summary,omitempty"`
	Error         string        `json:"error,omitempty"`
	UpdatedAt     int64         `json:"updatedAt"`
}

type BoardPost struct {
	ID                  string    `json:"id"`
	Seq                 int       `json:"seq"`
	SwarmID             string    `json:"swarmId"`
	From                string    `json:"from"`
	Mentions            []string  `json:"mentions"`
	TriggeredWorkers    []string  `json:"triggeredWorkers,omitempty"`
	ToConversationID    string    `json:"toConversationId,omitempty"`
	ToConversationTitle string    `json:"toConversationTitle,omitempty"`
	Kind                BoardKind `json:"kind"`
	Content             string    `json:"content"`
	CreatedAt           int64     `json:"createdAt"`
}

type SuperagentNode struct {
	ConversationID string   `json:"conversationId"`
	Title          string   `json:"title"`
	ProjectID      string   `json:"projectId,omitempty"`
	SwarmID        string   `json:"swarmId,omitempty"`
	Status         string   `json:"status"`
	Goal           string   `json:"goal,omitempty"`
	TotalTurns     int      `json:"totalTurns"`
	Usage          *Usage   `json:"usage,omitempty"`
	Workers        []Worker `json:"workers"`
	UpdatedAt      int64    `json:"updatedAt"`
}

type TraceHop struct {
	ID             string `json:"id"`
	At             int64  `json:"at"`
	SwarmID        string `json:"swarmId,omitempty"`
	ConversationID string `json:"conversationId"`
	FromID         string `json:"fromId"`
	FromKind       string `json:"fromKind"`
	FromLabel      string `json:"fromLabel"`
	ToID           string `json:"toId"`
	ToKind         string `json:"toKind"`
	ToLabel        string `json:"toLabel"`
	Action         string `json:"action"`
	Triggered      bool   `json:"triggered"`
	Round          int    `json:"round,omitempty"`
	Summary        string `json:"summary"`
}

type Cluster struct {
	ClusterID         string           `json:"clusterId"`
	Title             string           `json:"title"`
	Status            Status           `json:"status"`
	NomiCount         int              `json:"nomiCount"`
	WorkerCount       int              `json:"workerCount"`
	ActiveWorkerCount int              `json:"activeWorkerCount"`
	HopCount          int              `json:"hopCount"`
	TotalTurns        int              `json:"totalTurns"`
	Usage             *Usage           `json:"usage,omitempty"`
	Superagents       []SuperagentNode `json:"superagents"`
	Hops              []TraceHop       `json:"hops"`
	UpdatedAt         int64            `json:"updatedAt"`
}

type Session struct {
	ID              string      `json:"id"`
	ConversationID  string      `json:"conversationId"`
	ProjectID       string      `json:"projectId,omitempty"`
	Title           string      `json:"title"`
	Goal            string      `json:"goal"`
	Status          Status      `json:"status"`
	PreferredCLIs    []string     `json:"preferredCLIs"`
	PreferredRunners []RunnerSpec `json:"preferredRunners,omitempty"`
	LinkedPeers      []LinkedPeer `json:"linkedPeers,omitempty"`
	MaxReviewRounds  int          `json:"maxReviewRounds"`
	TotalTurns      int         `json:"totalTurns"`
	Usage           *Usage      `json:"usage,omitempty"`
	Workers         []Worker    `json:"workers"`
	Board             []BoardPost   `json:"board"`
	MergedFiles       []string      `json:"mergedFiles,omitempty"`
	ConflictedFiles   []string      `json:"conflictedFiles,omitempty"`
	OverlappingSwarms []FileOverlap `json:"overlappingSwarms,omitempty"`
	CreatedAt         int64         `json:"createdAt"`
	UpdatedAt         int64         `json:"updatedAt"`
	EndedAt           *int64        `json:"endedAt,omitempty"`
}

type FileOverlap struct {
	SwarmID        string   `json:"swarmId"`
	ConversationID string   `json:"conversationId"`
	Title          string   `json:"title"`
	Files          []string `json:"files"`
}

type JoinableSession struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
	ProjectID      string `json:"projectId,omitempty"`
	Joinable       bool   `json:"joinable"`
	Brief          string `json:"brief,omitempty"`
	RolePrompt     string `json:"rolePrompt,omitempty"`
	UpdatedAt      int64  `json:"updatedAt"`
}

type ConsultRecord struct {
	ID                 string `json:"id"`
	FromSwarmID        string `json:"fromSwarmId,omitempty"`
	FromConversationID string `json:"fromConversationId"`
	FromTitle          string `json:"fromTitle"`
	ToConversationID   string `json:"toConversationId"`
	ToTitle            string `json:"toTitle"`
	Question           string `json:"question"`
	Answer             string `json:"answer"`
	CreatedAt          int64  `json:"createdAt"`
}

type Summary struct {
	ID                string `json:"id"`
	ConversationID    string `json:"conversationId"`
	Title             string `json:"title"`
	Status            Status `json:"status"`
	WorkerCount       int    `json:"workerCount"`
	ActiveWorkerCount int    `json:"activeWorkerCount"`
	TotalTurns        int    `json:"totalTurns"`
	UpdatedAt         int64  `json:"updatedAt"`
}

type ProposedWorker struct {
	Name            string        `json:"name"`
	Role            string        `json:"role"`
	CLI             string        `json:"cli,omitempty"`
	Source          string        `json:"source,omitempty"`
	Model           string        `json:"model,omitempty"`
	ReasoningEffort string        `json:"reasoningEffort,omitempty"`
	WorkspaceMode   WorkspaceMode `json:"workspaceMode"`
}

type Proposal struct {
	ProposalID       string           `json:"proposalId"`
	ConversationID   string           `json:"conversationId"`
	ProjectID        string           `json:"projectId,omitempty"`
	Title            string           `json:"title"`
	Goal             string           `json:"goal"`
	Summary          string           `json:"summary"`
	SuggestedWorkers []ProposedWorker `json:"suggestedWorkers"`
	Status           string           `json:"status"`
	CreatedAt        int64            `json:"createdAt"`
}

type MergeOptions struct {
	Force bool `json:"force,omitempty"`
}

type MergeResult struct {
	Ok               bool     `json:"ok"`
	SwarmID          string   `json:"swarmId"`
	MergedFiles      []string `json:"mergedFiles"`
	ConflictedFiles  []string `json:"conflictedFiles"`
	MergeableWorkers int      `json:"mergeableWorkers"`
	SkippedWorkers   []string `json:"skippedWorkers,omitempty"`
	DegradedWorkers  []string `json:"degradedWorkers,omitempty"`
	UnmergedHints    []string `json:"unmergedHints,omitempty"`
	CheckpointID     string   `json:"checkpointId,omitempty"`
	Summary          string   `json:"summary"`
	Error            string   `json:"error,omitempty"`
}

type LinkedPeer struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
}

type Notification struct {
	ID                 string `json:"id"`
	FromSwarmID        string `json:"fromSwarmId,omitempty"`
	FromConversationID string `json:"fromConversationId"`
	FromTitle          string `json:"fromTitle"`
	FromActor          string `json:"fromActor"`
	ToConversationID   string `json:"toConversationId"`
	Title              string `json:"title,omitempty"`
	Content            string `json:"content"`
	Kind               string `json:"kind"`
	Status             string `json:"status"`
	AutoWake           bool   `json:"autoWake,omitempty"`
	HopDepth           int    `json:"hopDepth,omitempty"`
	CreatedAt          int64  `json:"createdAt"`
}

type PeerConversation struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
	ProjectID      string `json:"projectId,omitempty"`
	Preview        string `json:"preview,omitempty"`
	RolePrompt     string `json:"rolePrompt,omitempty"`
	Linked         bool   `json:"linked,omitempty"`
	Joinable       bool   `json:"joinable,omitempty"`
	Relation       string `json:"relation,omitempty"`
}

type NotifyPeerInput struct {
	FromConversationID string
	FromProjectID      string
	FromActor          string
	ToConversationID   string
	Title              string
	Content            string
	Kind               string
	AutoWake           bool
	HopDepth           int
}

type StartInput struct {
	ConversationID   string
	ProjectID        string
	Title            string
	Goal             string
	PreferredCLIs    []string
	PreferredRunners []RunnerSpec
	LinkedPeerIDs    []string
}

type ProposalInput struct {
	ConversationID   string
	ProjectID        string
	Title            string
	Goal             string
	Summary          string
	SuggestedWorkers []ProposedWorker
}

type AddWorkerInput struct {
	Name            string
	Role            string
	Kind            string
	Complexity      string
	CLI             string
	Source          string
	AccountID       string
	Model           string
	ReasoningEffort string
	WorkspaceMode   WorkspaceMode
	Brief           string
}

// HarnessPort 封装 Orchestrator 对蜂群的最小依赖，便于单元测试与解耦。
type HarnessPort interface {
	CreateTab(opts harness.CreateTabOpts) (*util.Obj, error)
	SendTab(id, prompt string) (*util.Obj, error)
	CancelTab(id string)
	FreezeTab(id string, pids []int, by string) bool
	ThawTab(id string) bool
	TabPids(id string) []int
	ListTabs() *util.Obj
	RecentCwds() []string
	LastTabUsage(id string) *Usage
}

// DesktopPort 提供工作区路径解析与读写权限守卫。
type DesktopPort interface {
	WorkspaceOf(projectID any) desktop.Workspace
	Guard(p any, need string, allowMissing bool) desktop.GuardResult
	GuardIn(ws desktop.Workspace, p any, need string, allowMissing bool) desktop.GuardResult
}

// EventsPort 用于广播 swarm.changed 与 swarm.proposal 事件。
type EventsPort interface {
	Publish(channel string, payload any)
}

// CheckpointPort 在合并改动前创建非侵入工作区检查点。
type CheckpointPort interface {
	Capture(ctx context.Context, scopeID, turnID, cwd string) (string, error)
}

// McpPort 为蜂群成员标签管理 nomi-swarm token 的撤销。
type McpPort interface {
	Revoke(tabID string)
}

// Deps 注入蜂群服务所需全部外部依赖。
type Deps struct {
	Root                string
	Harness             HarnessPort
	Desktop             DesktopPort
	Events              EventsPort
	Checkpoint          CheckpointPort
	Mcp                 McpPort
	InstalledCLIs       func() []string
	RouteRunner         func(kind, complexity string) *RunnerSpec
	ListConversations   func() []PeerConversation
	ConsultConversation func(ctx context.Context, targetConvID, fromTitle, question string) (string, error)
	// TabUsageInWindow 按标签与时间窗获取权威用量与费用（优先本机网关实测记录，供实时更新与历史自愈共用）。
	TabUsageInWindow    func(tabID, model string, fromMs, toMs int64) *Usage
	DefaultCwd          func() string
	Now                 func() time.Time
}
