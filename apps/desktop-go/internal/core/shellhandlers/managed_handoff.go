package shellhandlers

import (
	"context"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
)

// ManagedHandoffRecorder adapts the main-chat registry for tasks.handoffFromChat:
// when the source conversation is kernel-managed, the kernel (single writer)
// records the user's goal and the task-card reply instead of the view.
//
// handled=false means the conversation is not managed (callers keep the
// legacy path). Errors from create are returned unchanged (the caller maps its
// own domain errors); registry errors are mapped to RUNTIME_* contract codes.
// created reports whether create ran and succeeded.
func ManagedHandoffRecorder(r *mainchat.Registry) func(convID, messageID, userGoal, replyText string, create func() (string, error)) (taskID string, created, handled bool, err error) {
	return func(convID, messageID, userGoal, replyText string, create func() (string, error)) (string, bool, bool, error) {
		if r == nil || !r.IsManaged(convID) {
			return "", false, false, nil
		}
		var createErr error
		taskID, created, err := r.RecordHandoff(convID, mainchat.HandoffRecord{
			MessageID: messageID,
			UserGoal:  userGoal,
			ReplyText: replyText,
		}, func() (string, error) {
			id, err := create()
			createErr = err
			return id, err
		})
		if err != nil {
			if createErr != nil && err == createErr {
				return "", false, true, err
			}
			return taskID, created, true, runtimeFail(err)
		}
		return taskID, created, true, nil
	}
}

// ManagedInFlightHandoffRecorder adapts the main-chat registry for in-flight
// foreground-to-background handoff (reqId != "") in a kernel-managed conversation.
func ManagedInFlightHandoffRecorder(r *mainchat.Registry) func(ctx context.Context, convID, fallbackReplyText string, create func(userGoal, partialContent, progressSummary, historyContext string) (string, error)) (taskID string, created, handled bool, err error) {
	return func(ctx context.Context, convID, fallbackReplyText string, create func(userGoal, partialContent, progressSummary, historyContext string) (string, error)) (string, bool, bool, error) {
		if r == nil || !r.IsManaged(convID) {
			return "", false, false, nil
		}
		var createErr error
		taskID, created, active, err := r.HandoffActive(ctx, convID, fallbackReplyText, func(info cr.ActiveHandoffInfo) (string, error) {
			id, err := create(info.UserGoal, info.PartialContent, info.ProgressSummary, info.HistoryContext)
			createErr = err
			return id, err
		})
		if !active {
			return "", false, false, nil
		}
		if err != nil {
			if createErr != nil && err == createErr {
				return "", false, true, err
			}
			return taskID, created, true, runtimeFail(err)
		}
		return taskID, created, true, nil
	}
}
