package codinghandlers

import (
	"context"
	"errors"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
)

// Swarm = swarm.Service 的公开面
type Swarm interface {
	GetByConversation(conversationID string) *swarm.Session
	List() []swarm.Summary
	Clusters() []swarm.Cluster
	Start(in swarm.StartInput) (*swarm.Session, error)
	RespondProposal(proposalID string, accept bool, preferredCLIs []string, preferredRunners []swarm.RunnerSpec) (bool, *swarm.Session, error)
	PostMessage(swarmID, from string, kind swarm.BoardKind, content string, explicitMentions []string) (*swarm.BoardPost, error)
	PauseAll(swarmID string) (*swarm.Session, error)
	ResumeAll(swarmID string) (*swarm.Session, error)
	Stop(swarmID, workerName string) (*swarm.Session, error)
	MergeWorktrees(ctx context.Context, swarmID string) (*swarm.MergeResult, error)
	LinkPeer(swarmID, fromConvID, peerConvID, title string, unlink bool) (*swarm.Session, error)
	NotifyPeer(in swarm.NotifyPeerInput) (*swarm.Notification, error)
	Inbox(conversationID string, includeHandled bool) []swarm.Notification
	AckNotification(notificationID, status string, autoTriggered bool) (*swarm.Notification, error)
	SetJoinable(convID string, joinable bool) (swarm.JoinableSession, error)
	SetJoinableWithRole(convID string, joinable bool, rolePrompt *string) (swarm.JoinableSession, error)
	ListJoinables(projectID string) []swarm.JoinableSession
}

var _ Swarm = (*swarm.Service)(nil)

func mapSwarmError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, swarm.ErrNotFound):
		return &contract.Error{Code: "SWARM_NOT_FOUND", Message: err.Error()}
	case errors.Is(err, swarm.ErrAlreadyActive):
		return &contract.Error{Code: "SWARM_ALREADY_ACTIVE", Message: err.Error()}
	case errors.Is(err, swarm.ErrNoCLI):
		return &contract.Error{Code: "SWARM_NO_CLI", Message: err.Error()}
	case errors.Is(err, swarm.ErrMergeConflict):
		return &contract.Error{Code: "SWARM_MERGE_CONFLICT", Message: err.Error()}
	case errors.Is(err, swarm.ErrPeerNotAuthorized):
		return &contract.Error{Code: "SWARM_PEER_NOT_AUTHORIZED", Message: err.Error()}
	default:
		return err
	}
}

func derefOptStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func convertStartRunners(items []gen.SwarmStartInputPreferredRunnersItem) []swarm.RunnerSpec {
	if len(items) == 0 {
		return nil
	}
	out := make([]swarm.RunnerSpec, 0, len(items))
	for _, r := range items {
		out = append(out, swarm.RunnerSpec{
			ID:              derefOptStr(r.Id),
			Label:           derefOptStr(r.Label),
			CLI:             r.Cli,
			Source:          derefOptStr(r.Source),
			AccountID:       derefOptStr(r.AccountId),
			Model:           derefOptStr(r.Model),
			ReasoningEffort: derefOptStr(r.ReasoningEffort),
		})
	}
	return out
}

func convertProposalRunners(items []gen.SwarmRespondProposalInputPreferredRunnersItem) []swarm.RunnerSpec {
	if len(items) == 0 {
		return nil
	}
	out := make([]swarm.RunnerSpec, 0, len(items))
	for _, r := range items {
		out = append(out, swarm.RunnerSpec{
			ID:              derefOptStr(r.Id),
			Label:           derefOptStr(r.Label),
			CLI:             r.Cli,
			Source:          derefOptStr(r.Source),
			AccountID:       derefOptStr(r.AccountId),
			Model:           derefOptStr(r.Model),
			ReasoningEffort: derefOptStr(r.ReasoningEffort),
		})
	}
	return out
}

// RegisterSwarm 注册 swarm.* 全部强类型契约过程。
func RegisterSwarm(r *contract.Router, get func() Swarm) {
	sw := func() Swarm { return need(get, "swarm") }

	contract.CallTyped(r, gen.ProcSwarmGet, plainFn(func(in gen.SwarmGetInputT) (gen.SwarmGetOutputT, error) {
		sess := sw().GetByConversation(in.ConversationId)
		if sess == nil {
			return nil, nil
		}
		return contract.Transcode[gen.SwarmGetOutputT](sess)
	}))

	contract.CallTyped(r, gen.ProcSwarmList, plainFn(func(gen.SwarmListInputT) (gen.SwarmListOutputT, error) {
		items := sw().List()
		if len(items) == 0 {
			return []gen.SwarmListOutputItem{}, nil
		}
		return contract.Transcode[gen.SwarmListOutputT](items)
	}))

	contract.CallTyped(r, gen.ProcSwarmClusters, plainFn(func(gen.SwarmClustersInputT) (gen.SwarmClustersOutputT, error) {
		items := sw().Clusters()
		if len(items) == 0 {
			return []gen.SwarmClustersOutputItem{}, nil
		}
		return contract.Transcode[gen.SwarmClustersOutputT](items)
	}))

	contract.CallTyped(r, gen.ProcSwarmStart, plainFn(func(in gen.SwarmStartInputT) (gen.SwarmStartOutputT, error) {
		sess, err := sw().Start(swarm.StartInput{
			ConversationID:   in.ConversationId,
			ProjectID:        derefOptStr(in.ProjectId),
			Title:            derefOptStr(in.Title),
			Goal:             in.Goal,
			PreferredCLIs:    in.PreferredCLIs,
			PreferredRunners: convertStartRunners(in.PreferredRunners),
			LinkedPeerIDs:    in.LinkedPeerIds,
		})
		if err != nil {
			var zero gen.SwarmStartOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmStartOutputT](sess)
	}))

	contract.CallTyped(r, gen.ProcSwarmRespondProposal, plainFn(func(in gen.SwarmRespondProposalInputT) (gen.SwarmRespondProposalOutputT, error) {
		accepted, sess, err := sw().RespondProposal(in.ProposalId, in.Accept, in.PreferredCLIs, convertProposalRunners(in.PreferredRunners))
		if err != nil {
			var zero gen.SwarmRespondProposalOutputT
			return zero, mapSwarmError(err)
		}
		payload := map[string]any{"accepted": accepted}
		if sess != nil {
			payload["swarm"] = sess
		}
		return contract.Transcode[gen.SwarmRespondProposalOutputT](payload)
	}))

	contract.CallTyped(r, gen.ProcSwarmPost, plainFn(func(in gen.SwarmPostInputT) (gen.SwarmPostOutputT, error) {
		post, err := sw().PostMessage(in.SwarmId, "user", swarm.KindUpdate, in.Content, in.Mentions)
		if err != nil {
			var zero gen.SwarmPostOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmPostOutputT](post)
	}))

	contract.CallTyped(r, gen.ProcSwarmPauseAll, plainFn(func(in gen.SwarmPauseAllInputT) (gen.SwarmPauseAllOutputT, error) {
		sess, err := sw().PauseAll(in.SwarmId)
		if err != nil {
			var zero gen.SwarmPauseAllOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmPauseAllOutputT](sess)
	}))

	contract.CallTyped(r, gen.ProcSwarmResumeAll, plainFn(func(in gen.SwarmResumeAllInputT) (gen.SwarmResumeAllOutputT, error) {
		sess, err := sw().ResumeAll(in.SwarmId)
		if err != nil {
			var zero gen.SwarmResumeAllOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmResumeAllOutputT](sess)
	}))

	contract.CallTyped(r, gen.ProcSwarmStop, plainFn(func(in gen.SwarmStopInputT) (gen.SwarmStopOutputT, error) {
		sess, err := sw().Stop(in.SwarmId, derefOptStr(in.WorkerName))
		if err != nil {
			var zero gen.SwarmStopOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmStopOutputT](sess)
	}))

	contract.CallTyped(r, gen.ProcSwarmMerge, plainCtxFn(func(ctx context.Context, in gen.SwarmMergeInputT) (gen.SwarmMergeOutputT, error) {
		res, err := sw().MergeWorktrees(ctx, in.SwarmId)
		if err != nil {
			var zero gen.SwarmMergeOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmMergeOutputT](res)
	}))

	contract.CallTyped(r, gen.ProcSwarmLinkPeer, plainFn(func(in gen.SwarmLinkPeerInputT) (gen.SwarmLinkPeerOutputT, error) {
		sess, err := sw().LinkPeer(derefOptStr(in.SwarmId), derefOptStr(in.FromConversationId), in.ConversationId, derefOptStr(in.Title), in.Unlink != nil && *in.Unlink)
		if err != nil {
			var zero gen.SwarmLinkPeerOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmLinkPeerOutputT](sess)
	}))

	contract.CallTyped(r, gen.ProcSwarmNotifyPeer, plainFn(func(in gen.SwarmNotifyPeerInputT) (gen.SwarmNotifyPeerOutputT, error) {
		depth := 0
		if in.HopDepth != nil {
			depth = int(*in.HopDepth)
		}
		note, err := sw().NotifyPeer(swarm.NotifyPeerInput{
			FromConversationID: in.FromConversationId,
			FromActor:          "user",
			ToConversationID:   in.ToConversationId,
			Title:              derefOptStr(in.Title),
			Content:            in.Content,
			Kind:               derefOptStr(in.Kind),
			AutoWake:           in.AutoWake != nil && *in.AutoWake,
			HopDepth:           depth,
		})
		if err != nil {
			var zero gen.SwarmNotifyPeerOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmNotifyPeerOutputT](note)
	}))

	contract.CallTyped(r, gen.ProcSwarmInbox, plainFn(func(in gen.SwarmInboxInputT) (gen.SwarmInboxOutputT, error) {
		items := sw().Inbox(derefOptStr(in.ConversationId), in.IncludeHandled != nil && *in.IncludeHandled)
		if len(items) == 0 {
			return []gen.SwarmInboxOutputItem{}, nil
		}
		return contract.Transcode[gen.SwarmInboxOutputT](items)
	}))

	contract.CallTyped(r, gen.ProcSwarmAckNotification, plainFn(func(in gen.SwarmAckNotificationInputT) (gen.SwarmAckNotificationOutputT, error) {
		note, err := sw().AckNotification(in.NotificationId, in.Status, in.AutoTriggered != nil && *in.AutoTriggered)
		if err != nil {
			var zero gen.SwarmAckNotificationOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmAckNotificationOutputT](note)
	}))

	contract.CallTyped(r, gen.ProcSwarmSetJoinable, plainFn(func(in gen.SwarmSetJoinableInputT) (gen.SwarmSetJoinableOutputT, error) {
		item, err := sw().SetJoinableWithRole(in.ConversationId, in.Joinable, in.RolePrompt)
		if err != nil {
			var zero gen.SwarmSetJoinableOutputT
			return zero, mapSwarmError(err)
		}
		return contract.Transcode[gen.SwarmSetJoinableOutputT](item)
	}))

	contract.CallTyped(r, gen.ProcSwarmJoinables, plainFn(func(in gen.SwarmJoinablesInputT) (gen.SwarmJoinablesOutputT, error) {
		items := sw().ListJoinables(derefOptStr(in.ProjectId))
		if len(items) == 0 {
			return []gen.SwarmJoinablesOutputItem{}, nil
		}
		return contract.Transcode[gen.SwarmJoinablesOutputT](items)
	}))
}
