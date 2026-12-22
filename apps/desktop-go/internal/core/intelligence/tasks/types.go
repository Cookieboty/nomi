// Package tasks：持续任务的数据模型已下沉至 core/foundation/taskmodel，此处保留类型别名与常量转发以兼容现有引用方。
package tasks

import "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/taskmodel"

const (
	SchemaVersion        = taskmodel.SchemaVersion
	StatusIdle           = taskmodel.StatusIdle
	StatusQueued         = taskmodel.StatusQueued
	StatusRunning        = taskmodel.StatusRunning
	StatusWaitingUser    = taskmodel.StatusWaitingUser
	StatusNeedsReconcile = taskmodel.StatusNeedsReconcile
	StatusAwaitingAccept = taskmodel.StatusAwaitingAccept
	StatusDone           = taskmodel.StatusDone
	StatusFailed         = taskmodel.StatusFailed
	StatusCancelled      = taskmodel.StatusCancelled
	StatusExpired        = taskmodel.StatusExpired
)

var (
	TerminalStatuses = taskmodel.TerminalStatuses
	InboxStatuses    = taskmodel.InboxStatuses
	TaskPriorities   = taskmodel.TaskPriorities
	TaskCategories   = taskmodel.TaskCategories
)

type (
	Trigger           = taskmodel.Trigger
	ExecutorSpec      = taskmodel.ExecutorSpec
	Brief             = taskmodel.Brief
	ConnectionGrant   = taskmodel.ConnectionGrant
	Grant             = taskmodel.Grant
	Budget            = taskmodel.Budget
	Wait              = taskmodel.Wait
	ExecutionSnapshot = taskmodel.ExecutionSnapshot
	TaskError         = taskmodel.TaskError
	Artifact          = taskmodel.Artifact
	AttemptResult     = taskmodel.AttemptResult
	AttemptCause      = taskmodel.AttemptCause
	FollowUpContext   = taskmodel.FollowUpContext
	Usage             = taskmodel.Usage
	Carrier           = taskmodel.Carrier
	Attempt           = taskmodel.Attempt
	Answer            = taskmodel.Answer
	PendingRun        = taskmodel.PendingRun
	Origin            = taskmodel.Origin
	QueueInfo         = taskmodel.QueueInfo
	Task              = taskmodel.Task
)

func IsConversationBacked(t Task) bool { return taskmodel.IsConversationBacked(t) }
func NeedsUserAction(t Task, conversationOwns bool) bool {
	return taskmodel.NeedsUserAction(t, conversationOwns)
}
