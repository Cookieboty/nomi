package mobilecp

// fleet_swarm_tasks.go：Agents 看板、蜂群编组协作与持续任务的手机端受限 DTO 与 RPC 分发。
// 遵循分层隔离：mobilecp 不直接依赖 fleet/swarm/tasks 具体包，由 bootstrap 通过窄接口注入并脱敏。

import (
	"context"
	"encoding/json"
	"strings"
)

// ───────────────────────── 窄扩展接口 ─────────────────────────

type swarmSendExtensions interface {
	ActivateSwarmForSend(ctx context.Context, sessionID, goal string, linkedPeerIDs []string) error
}

type boardExtensions interface {
	FleetState(ctx context.Context) (FleetBoardView, error)
	FleetControl(ctx context.Context, in FleetControlReq) (FleetBoardView, error)

	SwarmOverview(ctx context.Context) (SwarmOverviewView, error)
	SwarmSession(ctx context.Context, sessionID string) (SwarmSessionView, error)
	SwarmSetJoinable(ctx context.Context, sessionID string, joinable bool, rolePrompt *string) (SwarmJoinableView, error)
	SwarmControl(ctx context.Context, in SwarmControlReq) (SwarmControlResult, error)
	SwarmPost(ctx context.Context, swarmID, content string) (SwarmBoardPostView, error)
	SwarmLinkPeer(ctx context.Context, in SwarmLinkPeerReq) (*SwarmSessionSnapshotView, error)
	SwarmNotifyPeer(ctx context.Context, in SwarmNotifyPeerReq) (SwarmNotificationView, error)
	SwarmAckNotification(ctx context.Context, in SwarmAckNotificationReq) (SwarmNotificationView, error)

	TasksList(ctx context.Context) (TasksListView, error)
	TasksDetail(ctx context.Context, id string) (TaskDetailView, error)
	TasksCreate(ctx context.Context, in TaskCreateReq) (TaskItemView, error)
	TasksCommand(ctx context.Context, in TaskCommandReq) (TaskCommandResult, error)
}

// ───────────────────────── Agents 看板 DTO ─────────────────────────

type FleetUsageView struct {
	RSSBytes   float64 `json:"rssBytes"`
	CPUPercent float64 `json:"cpuPercent"`
	Processes  int     `json:"processes"`
}

type FleetPausedView struct {
	By string `json:"by"`
	At int64  `json:"at"`
}

type FleetAgentView struct {
	ID             string           `json:"id"`
	Kind           string           `json:"kind"`
	Backend        string           `json:"backend"`
	Scope          string           `json:"scope"`
	Origin         string           `json:"origin"`
	Title          string           `json:"title"`
	Column         string           `json:"column"`
	NeedsYou       string           `json:"needsYou,omitempty"`
	Failed         bool             `json:"failed,omitempty"`
	SessionID      string           `json:"sessionId,omitempty"`
	TaskID         string           `json:"taskId,omitempty"`
	TabID          string           `json:"tabId,omitempty"`
	ConversationID string           `json:"conversationId,omitempty"`
	Folder         string           `json:"folder,omitempty"`
	Usage          *FleetUsageView  `json:"usage,omitempty"`
	UpdatedAt      int64            `json:"updatedAt"`
	Paused         *FleetPausedView `json:"paused,omitempty"`
	Pausable       bool             `json:"pausable,omitempty"`
	Summary        string           `json:"summary,omitempty"`
	QueueReason    string           `json:"queueReason,omitempty"`
	RetryAt        int64            `json:"retryAt,omitempty"`
}

type FleetSystemView struct {
	TotalMemBytes    float64  `json:"totalMemBytes"`
	Cores            int      `json:"cores"`
	CPUPercent       float64  `json:"cpuPercent"`
	Pressure         string   `json:"pressure"`
	AvailablePercent *float64 `json:"availablePercent,omitempty"`
}

type FleetPolicyView struct {
	Mode        string `json:"mode"`
	MaxParallel int    `json:"maxParallel"`
}

type FleetBoardView struct {
	Agents        []FleetAgentView  `json:"agents"`
	NomiUsage     *FleetUsageView   `json:"nomiUsage,omitempty"`
	IdleProcesses int               `json:"idleProcesses"`
	IdleRSSBytes  float64           `json:"idleRssBytes"`
	System        FleetSystemView   `json:"system"`
	AutoPause     bool              `json:"autoPause"`
	Policy        FleetPolicyView   `json:"policy"`
	PolicyOptions []FleetPolicyView `json:"policyOptions"`
	SampledAt     int64             `json:"sampledAt"`
}

type FleetControlReq struct {
	Action  string `json:"action"`
	ID      string `json:"id,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
	Mode    string `json:"mode,omitempty"`
}

// ───────────────────────── 蜂群协作 DTO ─────────────────────────

type SwarmWorkerView struct {
	Name          string   `json:"name"`
	Role          string   `json:"role"`
	CLI           string   `json:"cli"`
	Model         string   `json:"model,omitempty"`
	WorkspaceMode string   `json:"workspaceMode"`
	Status        string   `json:"status"`
	SessionID     string   `json:"sessionId,omitempty"`
	TabID         string   `json:"tabId,omitempty"`
	ChangedFiles  []string `json:"changedFiles"`
	Turns         int      `json:"turns"`
	ReviewRound   int      `json:"reviewRound"`
	Summary       string   `json:"summary,omitempty"`
	Error         string   `json:"error,omitempty"`
	UpdatedAt     int64    `json:"updatedAt"`
}

type SwarmBoardPostView struct {
	ID                  string   `json:"id"`
	Seq                 int      `json:"seq"`
	SwarmID             string   `json:"swarmId"`
	From                string   `json:"from"`
	Mentions            []string `json:"mentions"`
	TriggeredWorkers    []string `json:"triggeredWorkers,omitempty"`
	ToConversationID    string   `json:"toConversationId,omitempty"`
	ToConversationTitle string   `json:"toConversationTitle,omitempty"`
	Kind                string   `json:"kind"`
	Content             string   `json:"content"`
	CreatedAt           int64    `json:"createdAt"`
}

type SwarmOverlapView struct {
	SwarmID        string   `json:"swarmId"`
	ConversationID string   `json:"conversationId"`
	SessionID      string   `json:"sessionId"`
	Title          string   `json:"title"`
	Files          []string `json:"files"`
}

type SwarmLinkedPeerView struct {
	ConversationID string `json:"conversationId"`
	SessionID      string `json:"sessionId"`
	Title          string `json:"title"`
	ProjectID      string `json:"projectId,omitempty"`
	ProjectName    string `json:"projectName,omitempty"`
	Joinable       bool   `json:"joinable,omitempty"`
	RolePrompt     string `json:"rolePrompt,omitempty"`
}

type SwarmSessionSnapshotView struct {
	ID                string                `json:"id"`
	ConversationID    string                `json:"conversationId"`
	SessionID         string                `json:"sessionId"`
	ProjectID         string                `json:"projectId,omitempty"`
	Title             string                `json:"title"`
	Goal              string                `json:"goal"`
	Status            string                `json:"status"`
	PreferredCLIs     []string              `json:"preferredCLIs"`
	LinkedPeers       []SwarmLinkedPeerView `json:"linkedPeers,omitempty"`
	TotalTurns        int                   `json:"totalTurns"`
	Workers           []SwarmWorkerView     `json:"workers"`
	Board             []SwarmBoardPostView  `json:"board"`
	OverlappingSwarms []SwarmOverlapView    `json:"overlappingSwarms,omitempty"`
	CreatedAt         int64                 `json:"createdAt"`
	UpdatedAt         int64                 `json:"updatedAt"`
}

type SwarmSuperagentView struct {
	ConversationID string            `json:"conversationId"`
	SessionID      string            `json:"sessionId"`
	Title          string            `json:"title"`
	ProjectID      string            `json:"projectId,omitempty"`
	ProjectName    string            `json:"projectName,omitempty"`
	SwarmID        string            `json:"swarmId,omitempty"`
	Status         string            `json:"status"`
	Goal           string            `json:"goal,omitempty"`
	TotalTurns     int               `json:"totalTurns"`
	Workers        []SwarmWorkerView `json:"workers"`
	UpdatedAt      int64             `json:"updatedAt"`
}

type SwarmTraceHopView struct {
	ID          string `json:"id"`
	At          int64  `json:"at"`
	SwarmID     string `json:"swarmId,omitempty"`
	SessionID   string `json:"sessionId,omitempty"`
	TargetSid   string `json:"targetSessionId,omitempty"`
	FromID      string `json:"fromId"`
	FromKind    string `json:"fromKind"`
	FromLabel   string `json:"fromLabel"`
	ToID        string `json:"toId"`
	ToKind      string `json:"toKind"`
	ToLabel     string `json:"toLabel"`
	Action      string `json:"action"`
	Triggered   bool   `json:"triggered"`
	Round       int    `json:"round,omitempty"`
	Summary     string `json:"summary"`
}

type SwarmClusterView struct {
	ClusterID         string                `json:"clusterId"`
	Title             string                `json:"title"`
	Status            string                `json:"status"`
	NomiCount         int                   `json:"nomiCount"`
	WorkerCount       int                   `json:"workerCount"`
	ActiveWorkerCount int                   `json:"activeWorkerCount"`
	HopCount          int                   `json:"hopCount"`
	TotalTurns        int                   `json:"totalTurns"`
	Superagents       []SwarmSuperagentView `json:"superagents"`
	Hops              []SwarmTraceHopView   `json:"hops"`
	UpdatedAt         int64                 `json:"updatedAt"`
}

type SwarmJoinableView struct {
	ConversationID string `json:"conversationId"`
	SessionID      string `json:"sessionId"`
	Title          string `json:"title"`
	ProjectID      string `json:"projectId,omitempty"`
	ProjectName    string `json:"projectName,omitempty"`
	Joinable       bool   `json:"joinable"`
	Brief          string `json:"brief,omitempty"`
	RolePrompt     string `json:"rolePrompt,omitempty"`
	UpdatedAt      int64  `json:"updatedAt"`
}

type SwarmNotificationView struct {
	ID                 string `json:"id"`
	FromSwarmID        string `json:"fromSwarmId,omitempty"`
	FromConversationID string `json:"fromConversationId"`
	FromSessionID      string `json:"fromSessionId"`
	FromTitle          string `json:"fromTitle"`
	FromActor          string `json:"fromActor"`
	ToConversationID   string `json:"toConversationId"`
	ToSessionID        string `json:"toSessionId"`
	Title              string `json:"title,omitempty"`
	Content            string `json:"content"`
	Kind               string `json:"kind"`
	Status             string `json:"status"`
	AutoWake           bool   `json:"autoWake,omitempty"`
	HopDepth           int    `json:"hopDepth,omitempty"`
	CreatedAt          int64  `json:"createdAt"`
}

type SwarmOverviewView struct {
	Clusters  []SwarmClusterView  `json:"clusters"`
	Joinables []SwarmJoinableView `json:"joinables"`
}

type SwarmSessionView struct {
	SessionID          string                    `json:"sessionId"`
	Swarm              *SwarmSessionSnapshotView `json:"swarm,omitempty"`
	Cluster            *SwarmClusterView         `json:"cluster,omitempty"`
	Joinable           bool                      `json:"joinable"`
	JoinableRolePrompt string                    `json:"joinableRolePrompt,omitempty"`
	Notifications      []SwarmNotificationView   `json:"notifications"`
	AvailablePeers     []SwarmLinkedPeerView     `json:"availablePeers"`
}

type SwarmControlReq struct {
	SwarmID    string `json:"swarmId"`
	Action     string `json:"action"`
	WorkerName string `json:"workerName,omitempty"`
}

type SwarmMergeView struct {
	OK              bool     `json:"ok"`
	SwarmID         string   `json:"swarmId"`
	MergedFiles     []string `json:"mergedFiles"`
	ConflictedFiles []string `json:"conflictedFiles"`
	Summary         string   `json:"summary"`
	Error           string   `json:"error,omitempty"`
}

type SwarmControlResult struct {
	Swarm *SwarmSessionSnapshotView `json:"swarm,omitempty"`
	Merge *SwarmMergeView           `json:"merge,omitempty"`
}

type SwarmLinkPeerReq struct {
	SessionID     string `json:"sessionId"`
	PeerSessionID string `json:"peerSessionId"`
	Unlink        bool   `json:"unlink,omitempty"`
}

type SwarmNotifyPeerReq struct {
	FromSessionID string `json:"fromSessionId"`
	ToSessionID   string `json:"toSessionId"`
	Content       string `json:"content"`
	Kind          string `json:"kind,omitempty"`
	AutoWake      bool   `json:"autoWake,omitempty"`
}

type SwarmAckNotificationReq struct {
	NotificationID string `json:"notificationId"`
	Status         string `json:"status"`
	Wake           bool   `json:"wake,omitempty"`
}

// ───────────────────────── 持续任务 DTO ─────────────────────────

type TaskItemView struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	Goal          string `json:"goal"`
	Status        string `json:"status"`
	NeedsYou      bool   `json:"needsYou"`
	Enabled       bool   `json:"enabled"`
	TriggerKind   string `json:"triggerKind"`
	EveryMinutes  int64  `json:"everyMinutes,omitempty"`
	ExecutorKind  string `json:"executorKind"`
	Priority      string `json:"priority,omitempty"`
	ProjectID     string `json:"projectId,omitempty"`
	SessionID     string `json:"sessionId,omitempty"`
	WaitKind      string `json:"waitKind,omitempty"`
	WaitRequestID string `json:"waitRequestId,omitempty"`
	WaitDetail    string `json:"waitDetail,omitempty"`
	Summary       string `json:"summary,omitempty"`
	ErrorMessage  string `json:"errorMessage,omitempty"`
	QueueReason   string `json:"queueReason,omitempty"`
	RetryCount    int    `json:"retryCount"`
	NextRunAt     *int64 `json:"nextRunAt,omitempty"`
	LastRunAt     *int64 `json:"lastRunAt,omitempty"`
	UpdatedAt     int64  `json:"updatedAt"`
}

type TasksListView struct {
	Tasks []TaskItemView `json:"tasks"`
}

type TaskDetailView struct {
	Task       TaskItemView `json:"task"`
	TraceLines []string     `json:"traceLines"`
}

type TaskCreateReq struct {
	Title        string `json:"title"`
	Goal         string `json:"goal"`
	ProjectID    string `json:"projectId,omitempty"`
	EveryMinutes int64  `json:"everyMinutes,omitempty"`
}

type TaskCommandReq struct {
	ID        string `json:"id"`
	Action    string `json:"action"`
	RequestID string `json:"requestId,omitempty"`
	Approve   *bool  `json:"approve,omitempty"`
	Input     string `json:"input,omitempty"`
}

type TaskCommandResult struct {
	OK     bool          `json:"ok"`
	Reason string        `json:"reason,omitempty"`
	Task   *TaskItemView `json:"task,omitempty"`
}

// ───────────────────────── RPC handlers ─────────────────────────

func (s *Service) boardExt() (boardExtensions, error) {
	src, err := s.source()
	if err != nil {
		return nil, err
	}
	ext, ok := src.(boardExtensions)
	if !ok {
		return nil, errCode(CodeUnavailable, "board extensions are not wired on desktop")
	}
	return ext, nil
}

func (s *Service) doFleetState(ctx context.Context) (any, error) {
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.FleetState(ctx)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if res.Agents == nil {
		res.Agents = []FleetAgentView{}
	}
	if res.PolicyOptions == nil {
		res.PolicyOptions = []FleetPolicyView{}
	}
	return res, nil
}

func (s *Service) doFleetControl(ctx context.Context, raw json.RawMessage) (any, error) {
	var in FleetControlReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.Action = strings.TrimSpace(in.Action)
	in.ID = strings.TrimSpace(in.ID)
	in.Mode = strings.TrimSpace(in.Mode)
	switch in.Action {
	case "pause", "resume", "archive":
		if in.ID == "" {
			return nil, errCode(CodeBadInput, "id is required")
		}
	case "setAutoPause":
		if in.Enabled == nil {
			return nil, errCode(CodeBadInput, "enabled is required")
		}
	case "setPolicy":
		if in.Mode != "saver" && in.Mode != "balanced" && in.Mode != "max" {
			return nil, errCode(CodeBadInput, "mode must be saver, balanced, or max")
		}
	default:
		return nil, errCode(CodeBadInput, "unsupported fleet action")
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.FleetControl(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doSwarmOverview(ctx context.Context) (any, error) {
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.SwarmOverview(ctx)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if res.Clusters == nil {
		res.Clusters = []SwarmClusterView{}
	}
	if res.Joinables == nil {
		res.Joinables = []SwarmJoinableView{}
	}
	return res, nil
}

func (s *Service) doSwarmSession(ctx context.Context, raw json.RawMessage) (any, error) {
	var in sessionIDParams
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.SessionID); err != nil {
		return nil, err
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.SwarmSession(ctx, in.SessionID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if res.Notifications == nil {
		res.Notifications = []SwarmNotificationView{}
	}
	if res.AvailablePeers == nil {
		res.AvailablePeers = []SwarmLinkedPeerView{}
	}
	return res, nil
}

func (s *Service) doSwarmSetJoinable(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		SessionID  string  `json:"sessionId"`
		Joinable   bool    `json:"joinable"`
		RolePrompt *string `json:"rolePrompt,omitempty"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.SessionID); err != nil {
		return nil, err
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.SwarmSetJoinable(ctx, in.SessionID, in.Joinable, in.RolePrompt)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doSwarmControl(ctx context.Context, raw json.RawMessage) (any, error) {
	var in SwarmControlReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.SwarmID = strings.TrimSpace(in.SwarmID)
	in.Action = strings.TrimSpace(in.Action)
	in.WorkerName = strings.TrimSpace(in.WorkerName)
	if in.SwarmID == "" {
		return nil, errCode(CodeBadInput, "swarmId is required")
	}
	switch in.Action {
	case "pauseAll", "resumeAll", "stop", "merge":
	default:
		return nil, errCode(CodeBadInput, "unsupported swarm action")
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.SwarmControl(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doSwarmPost(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		SwarmID string `json:"swarmId"`
		Content string `json:"content"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.SwarmID = strings.TrimSpace(in.SwarmID)
	in.Content = strings.TrimSpace(in.Content)
	if in.SwarmID == "" || in.Content == "" {
		return nil, errCode(CodeBadInput, "swarmId and content are required")
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.SwarmPost(ctx, in.SwarmID, clipText(in.Content, 8000))
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doSwarmLinkPeer(ctx context.Context, raw json.RawMessage) (any, error) {
	var in SwarmLinkPeerReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.SessionID); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.PeerSessionID); err != nil {
		return nil, err
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	snap, err := ext.SwarmLinkPeer(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"swarm": snap}, nil
}

func (s *Service) doSwarmNotifyPeer(ctx context.Context, raw json.RawMessage) (any, error) {
	var in SwarmNotifyPeerReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.FromSessionID); err != nil {
		return nil, err
	}
	if err := requireSessionID(in.ToSessionID); err != nil {
		return nil, err
	}
	in.Content = strings.TrimSpace(in.Content)
	if in.Content == "" {
		return nil, errCode(CodeBadInput, "content is required")
	}
	in.Content = clipText(in.Content, 8000)
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.SwarmNotifyPeer(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doSwarmAckNotification(ctx context.Context, raw json.RawMessage) (any, error) {
	var in SwarmAckNotificationReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.NotificationID = strings.TrimSpace(in.NotificationID)
	in.Status = strings.TrimSpace(in.Status)
	if in.NotificationID == "" {
		return nil, errCode(CodeBadInput, "notificationId is required")
	}
	if in.Status != "acknowledged" && in.Status != "dismissed" {
		in.Status = "acknowledged"
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.SwarmAckNotification(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}

func (s *Service) doTasksList(ctx context.Context) (any, error) {
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.TasksList(ctx)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if res.Tasks == nil {
		res.Tasks = []TaskItemView{}
	}
	return res, nil
}

func (s *Service) doTasksDetail(ctx context.Context, raw json.RawMessage) (any, error) {
	var in struct {
		ID string `json:"id"`
	}
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.ID = strings.TrimSpace(in.ID)
	if in.ID == "" || len(in.ID) > 128 {
		return nil, errCode(CodeBadInput, "id is required")
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.TasksDetail(ctx, in.ID)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	if res.TraceLines == nil {
		res.TraceLines = []string{}
	}
	return res, nil
}

func (s *Service) doTasksCreate(ctx context.Context, raw json.RawMessage) (any, error) {
	var in TaskCreateReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.Title = clipText(strings.TrimSpace(in.Title), 200)
	in.Goal = clipText(strings.TrimSpace(in.Goal), 4000)
	in.ProjectID = strings.TrimSpace(in.ProjectID)
	if in.Title == "" || in.Goal == "" {
		return nil, errCode(CodeBadInput, "title and goal are required")
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.TasksCreate(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return map[string]any{"task": res}, nil
}

func (s *Service) doTasksCommand(ctx context.Context, raw json.RawMessage) (any, error) {
	var in TaskCommandReq
	if err := decodeParams(raw, &in); err != nil {
		return nil, err
	}
	in.ID = strings.TrimSpace(in.ID)
	in.Action = strings.TrimSpace(in.Action)
	if in.ID == "" || len(in.ID) > 128 {
		return nil, errCode(CodeBadInput, "id is required")
	}
	switch in.Action {
	case "runNow", "pause", "resume", "cancel", "accept", "ack", "archive", "decide":
	default:
		return nil, errCode(CodeBadInput, "unsupported task action")
	}
	if in.Action == "decide" && strings.TrimSpace(in.RequestID) == "" {
		return nil, errCode(CodeBadInput, "requestId is required for decide")
	}
	ext, err := s.boardExt()
	if err != nil {
		return nil, err
	}
	res, err := ext.TasksCommand(ctx, in)
	if err != nil {
		return nil, mapSourceErr(err)
	}
	return res, nil
}
