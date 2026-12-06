package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/fleet"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/schedule"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
)

func (m *mobilecpSessionSource) fleetService() *fleet.Service {
	if m.fleetOverride != nil {
		return m.fleetOverride()
	}
	return fleetSvc.Load()
}

func (m *mobilecpSessionSource) swarmService() *swarm.Service {
	if m.swarmOverride != nil {
		return m.swarmOverride()
	}
	return swarmSvcRef.Load()
}

func stripConvID(id string) string {
	id = strings.TrimSpace(id)
	if strings.HasPrefix(id, mobilecpConvPrefix) {
		return id[len(mobilecpConvPrefix):]
	}
	return id
}

func toMobileConvSessionID(convID string) string {
	convID = strings.TrimSpace(convID)
	if convID == "" {
		return ""
	}
	if strings.HasPrefix(convID, mobilecpConvPrefix) || strings.HasPrefix(convID, mobilecpTabPrefix) {
		return convID
	}
	return mobilecpConvPrefix + convID
}

func folderBaseName(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return filepath.Base(filepath.Clean(p))
}

// ───────────────────────── sessions.send 蜂群激活 ─────────────────────────

func (m *mobilecpSessionSource) ActivateSwarmForSend(ctx context.Context, sessionID, goal string, linkedPeerIDs []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !strings.HasPrefix(sessionID, mobilecpConvPrefix) {
		return nil
	}
	cid := sessionID[len(mobilecpConvPrefix):]
	meta, _, ok := m.convMeta(cid)
	if !ok {
		return mobilecp.ErrSessionNotFound
	}
	swSvc := m.swarmService()
	if swSvc == nil {
		return mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端蜂群协作服务未就绪")
	}
	peers := make([]string, 0, len(linkedPeerIDs))
	for _, raw := range linkedPeerIDs {
		p := stripConvID(raw)
		if p != "" && p != cid {
			peers = append(peers, p)
		}
	}
	_, err := swSvc.Start(swarm.StartInput{
		ConversationID: cid,
		ProjectID:      meta.ProjectID,
		Goal:           goal,
		LinkedPeerIDs:  peers,
	})
	if err != nil {
		if errors.Is(err, swarm.ErrAlreadyActive) {
			for _, pid := range peers {
				_, _ = swSvc.LinkPeer("", cid, pid, "", false)
			}
			m.notifyConvChanged(cid)
			return nil
		}
		if errors.Is(err, swarm.ErrNoCLI) {
			return mobilecp.NewError(mobilecp.CodeUnavailable, err.Error())
		}
		return mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
	}
	m.notifyConvChanged(cid)
	return nil
}

// ───────────────────────── Agents 看板 ─────────────────────────

func toFleetBoardView(st fleet.State) mobilecp.FleetBoardView {
	agents := make([]mobilecp.FleetAgentView, 0, len(st.Agents))
	for _, a := range st.Agents {
		sid := ""
		if a.TabID != "" {
			sid = mobilecpTabPrefix + a.TabID
		} else if a.ConversationID != "" {
			sid = mobilecpConvPrefix + a.ConversationID
		}
		var u *mobilecp.FleetUsageView
		if a.Usage != nil {
			u = &mobilecp.FleetUsageView{
				RSSBytes:   a.Usage.RSSBytes,
				CPUPercent: a.Usage.CPUPercent,
				Processes:  a.Usage.Processes,
			}
		}
		var paused *mobilecp.FleetPausedView
		if a.Paused != nil {
			paused = &mobilecp.FleetPausedView{By: a.Paused.By, At: a.Paused.At}
		}
		agents = append(agents, mobilecp.FleetAgentView{
			ID:             a.ID,
			Kind:           a.Kind,
			Backend:        a.Backend,
			Scope:          a.Scope,
			Origin:         a.Origin,
			Title:          a.Title,
			Column:         a.Column,
			NeedsYou:       a.NeedsYou,
			Failed:         a.Failed,
			SessionID:      sid,
			TaskID:         a.TaskID,
			TabID:          a.TabID,
			ConversationID: a.ConversationID,
			Folder:         folderBaseName(a.Cwd),
			Usage:          u,
			UpdatedAt:      a.UpdatedAt,
			Paused:         paused,
			Pausable:       a.Pausable,
			Summary:        a.Summary,
			QueueReason:    a.QueueReason,
			RetryAt:        a.RetryAt,
		})
	}
	var nomiUsage *mobilecp.FleetUsageView
	if st.Nomi.Usage != nil {
		nomiUsage = &mobilecp.FleetUsageView{
			RSSBytes:   st.Nomi.Usage.RSSBytes,
			CPUPercent: st.Nomi.Usage.CPUPercent,
			Processes:  st.Nomi.Usage.Processes,
		}
	}
	opts := make([]mobilecp.FleetPolicyView, 0, len(st.PolicyOptions))
	for _, o := range st.PolicyOptions {
		opts = append(opts, mobilecp.FleetPolicyView{Mode: o.Mode, MaxParallel: o.MaxParallel})
	}
	return mobilecp.FleetBoardView{
		Agents:        agents,
		NomiUsage:     nomiUsage,
		IdleProcesses: st.ExternalIdle.Processes,
		IdleRSSBytes:  st.ExternalIdle.RSSBytes,
		System: mobilecp.FleetSystemView{
			TotalMemBytes:    st.System.TotalMemBytes,
			Cores:            st.System.Cores,
			CPUPercent:       st.System.CPUPercent,
			Pressure:         st.System.Pressure,
			AvailablePercent: st.System.AvailablePercent,
		},
		AutoPause:     st.Governor.AutoPause,
		Policy:        mobilecp.FleetPolicyView{Mode: st.Policy.Mode, MaxParallel: st.Policy.MaxParallel},
		PolicyOptions: opts,
		SampledAt:     st.SampledAt,
	}
}

func (m *mobilecpSessionSource) FleetState(ctx context.Context) (mobilecp.FleetBoardView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.FleetBoardView{}, err
	}
	fl := m.fleetService()
	if fl == nil {
		return mobilecp.FleetBoardView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "Agents 看板服务未就绪")
	}
	return toFleetBoardView(fl.State()), nil
}

func (m *mobilecpSessionSource) FleetControl(ctx context.Context, in mobilecp.FleetControlReq) (mobilecp.FleetBoardView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.FleetBoardView{}, err
	}
	fl := m.fleetService()
	if fl == nil {
		return mobilecp.FleetBoardView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "Agents 看板服务未就绪")
	}
	var st fleet.State
	var err error
	switch in.Action {
	case "pause":
		st, err = fl.Pause(in.ID)
	case "resume":
		st, err = fl.Resume(in.ID)
	case "archive":
		st = fl.Archive(in.ID)
	case "setAutoPause":
		st = fl.SetAutoPause(*in.Enabled)
	case "setPolicy":
		st = fl.SetPolicy(in.Mode)
	}
	if err != nil {
		if errors.Is(err, fleet.ErrNotPausable) {
			return mobilecp.FleetBoardView{}, mobilecp.NewError(mobilecp.CodeForbidden, "当前状态无法暂停或继续")
		}
		return mobilecp.FleetBoardView{}, mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
	}
	return toFleetBoardView(st), nil
}

// ───────────────────────── 蜂群协作 ─────────────────────────

func toSwarmWorkerView(w swarm.Worker) mobilecp.SwarmWorkerView {
	sid := ""
	if w.TabID != "" {
		sid = mobilecpTabPrefix + w.TabID
	}
	files := make([]string, 0, len(w.ChangedFiles))
	for _, f := range w.ChangedFiles {
		files = append(files, f)
	}
	return mobilecp.SwarmWorkerView{
		Name:          w.Name,
		Role:          w.Role,
		CLI:           w.CLI,
		Model:         w.Model,
		WorkspaceMode: w.WorkspaceMode,
		Status:        w.Status,
		SessionID:     sid,
		TabID:         w.TabID,
		ChangedFiles:  files,
		Turns:         w.Turns,
		ReviewRound:   w.ReviewRound,
		Summary:       w.Summary,
		Error:         w.Error,
		UpdatedAt:     w.UpdatedAt,
	}
}

func (m *mobilecpSessionSource) projectLabelByConvOrID(convID, projectID string) (string, string) {
	if projectID != "" {
		return m.resolveProjectName(projectID, "")
	}
	if convID != "" {
		if meta, _, ok := m.convMeta(convID); ok {
			return m.resolveProjectName(meta.ProjectID, meta.Cwd)
		}
	}
	return "", ""
}

func (m *mobilecpSessionSource) toSwarmSnapshotView(s *swarm.Session) *mobilecp.SwarmSessionSnapshotView {
	if s == nil {
		return nil
	}
	workers := make([]mobilecp.SwarmWorkerView, 0, len(s.Workers))
	for _, w := range s.Workers {
		workers = append(workers, toSwarmWorkerView(w))
	}
	board := make([]mobilecp.SwarmBoardPostView, 0, len(s.Board))
	for _, b := range s.Board {
		mentions := append([]string{}, b.Mentions...)
		board = append(board, mobilecp.SwarmBoardPostView{
			ID:                  b.ID,
			Seq:                 b.Seq,
			SwarmID:             b.SwarmID,
			From:                b.From,
			Mentions:            mentions,
			TriggeredWorkers:    append([]string{}, b.TriggeredWorkers...),
			ToConversationID:    b.ToConversationID,
			ToConversationTitle: b.ToConversationTitle,
			Kind:                b.Kind,
			Content:             b.Content,
			CreatedAt:           b.CreatedAt,
		})
	}
	swSvc := m.swarmService()
	peers := make([]mobilecp.SwarmLinkedPeerView, 0, len(s.LinkedPeers))
	for _, p := range s.LinkedPeers {
		pid, pname := m.projectLabelByConvOrID(p.ConversationID, "")
		joinable := swSvc != nil && swSvc.IsJoinable(p.ConversationID)
		peers = append(peers, mobilecp.SwarmLinkedPeerView{
			ConversationID: p.ConversationID,
			SessionID:      toMobileConvSessionID(p.ConversationID),
			Title:          p.Title,
			ProjectID:      pid,
			ProjectName:    pname,
			Joinable:       joinable,
		})
	}
	overlaps := make([]mobilecp.SwarmOverlapView, 0, len(s.OverlappingSwarms))
	for _, o := range s.OverlappingSwarms {
		overlaps = append(overlaps, mobilecp.SwarmOverlapView{
			SwarmID:        o.SwarmID,
			ConversationID: o.ConversationID,
			SessionID:      toMobileConvSessionID(o.ConversationID),
			Title:          o.Title,
			Files:          append([]string{}, o.Files...),
		})
	}
	return &mobilecp.SwarmSessionSnapshotView{
		ID:                s.ID,
		ConversationID:    s.ConversationID,
		SessionID:         toMobileConvSessionID(s.ConversationID),
		ProjectID:         s.ProjectID,
		Title:             s.Title,
		Goal:              s.Goal,
		Status:            s.Status,
		PreferredCLIs:     append([]string{}, s.PreferredCLIs...),
		LinkedPeers:       peers,
		TotalTurns:        s.TotalTurns,
		Workers:           workers,
		Board:             board,
		OverlappingSwarms: overlaps,
		CreatedAt:         s.CreatedAt,
		UpdatedAt:         s.UpdatedAt,
	}
}

func resolveHopTargetSession(targetID, toKind string, workerTabMap map[string]string) string {
	switch toKind {
	case "nomi":
		if strings.HasPrefix(targetID, "nomi:") {
			return toMobileConvSessionID(strings.TrimPrefix(targetID, "nomi:"))
		}
	case "worker":
		if tabID := workerTabMap[targetID]; tabID != "" {
			return mobilecpTabPrefix + tabID
		}
	}
	return ""
}

func (m *mobilecpSessionSource) toSwarmClusterView(c swarm.Cluster) mobilecp.SwarmClusterView {
	workerTabMap := map[string]string{}
	agents := make([]mobilecp.SwarmSuperagentView, 0, len(c.Superagents))
	for _, sa := range c.Superagents {
		workers := make([]mobilecp.SwarmWorkerView, 0, len(sa.Workers))
		for _, w := range sa.Workers {
			workers = append(workers, toSwarmWorkerView(w))
			if w.TabID != "" {
				workerTabMap["worker:"+sa.ConversationID+":"+w.Name] = w.TabID
			}
		}
		pid, pname := m.projectLabelByConvOrID(sa.ConversationID, sa.ProjectID)
		agents = append(agents, mobilecp.SwarmSuperagentView{
			ConversationID: sa.ConversationID,
			SessionID:      toMobileConvSessionID(sa.ConversationID),
			Title:          sa.Title,
			ProjectID:      pid,
			ProjectName:    pname,
			SwarmID:        sa.SwarmID,
			Status:         sa.Status,
			Goal:           sa.Goal,
			TotalTurns:     sa.TotalTurns,
			Workers:        workers,
			UpdatedAt:      sa.UpdatedAt,
		})
	}
	hops := make([]mobilecp.SwarmTraceHopView, 0, len(c.Hops))
	for _, h := range c.Hops {
		hops = append(hops, mobilecp.SwarmTraceHopView{
			ID:        h.ID,
			At:        h.At,
			SwarmID:   h.SwarmID,
			SessionID: toMobileConvSessionID(h.ConversationID),
			TargetSid: resolveHopTargetSession(h.ToID, h.ToKind, workerTabMap),
			FromID:    h.FromID,
			FromKind:  h.FromKind,
			FromLabel: h.FromLabel,
			ToID:      h.ToID,
			ToKind:    h.ToKind,
			ToLabel:   h.ToLabel,
			Action:    h.Action,
			Triggered: h.Triggered,
			Round:     h.Round,
			Summary:   h.Summary,
		})
	}
	return mobilecp.SwarmClusterView{
		ClusterID:         c.ClusterID,
		Title:             c.Title,
		Status:            c.Status,
		NomiCount:         c.NomiCount,
		WorkerCount:       c.WorkerCount,
		ActiveWorkerCount: c.ActiveWorkerCount,
		HopCount:          c.HopCount,
		TotalTurns:        c.TotalTurns,
		Superagents:       agents,
		Hops:              hops,
		UpdatedAt:         c.UpdatedAt,
	}
}

func toSwarmNotificationView(n swarm.Notification) mobilecp.SwarmNotificationView {
	return mobilecp.SwarmNotificationView{
		ID:                 n.ID,
		FromSwarmID:        n.FromSwarmID,
		FromConversationID: n.FromConversationID,
		FromSessionID:      toMobileConvSessionID(n.FromConversationID),
		FromTitle:          n.FromTitle,
		FromActor:          n.FromActor,
		ToConversationID:   n.ToConversationID,
		ToSessionID:        toMobileConvSessionID(n.ToConversationID),
		Title:              n.Title,
		Content:            n.Content,
		Kind:               n.Kind,
		Status:             n.Status,
		AutoWake:           n.AutoWake,
		HopDepth:           n.HopDepth,
		CreatedAt:          n.CreatedAt,
	}
}

func (m *mobilecpSessionSource) SwarmOverview(ctx context.Context) (mobilecp.SwarmOverviewView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SwarmOverviewView{}, err
	}
	swSvc := m.swarmService()
	if swSvc == nil {
		return mobilecp.SwarmOverviewView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端蜂群协作服务未就绪")
	}
	clustersRaw := swSvc.Clusters()
	clusters := make([]mobilecp.SwarmClusterView, 0, len(clustersRaw))
	for _, c := range clustersRaw {
		clusters = append(clusters, m.toSwarmClusterView(c))
	}
	joinablesRaw := swSvc.ListJoinables("")
	joinables := make([]mobilecp.SwarmJoinableView, 0, len(joinablesRaw))
	for _, j := range joinablesRaw {
		pid, pname := m.projectLabelByConvOrID(j.ConversationID, j.ProjectID)
		joinables = append(joinables, mobilecp.SwarmJoinableView{
			ConversationID: j.ConversationID,
			SessionID:      toMobileConvSessionID(j.ConversationID),
			Title:          j.Title,
			ProjectID:      pid,
			ProjectName:    pname,
			Joinable:       j.Joinable,
			Brief:          j.Brief,
			RolePrompt:     j.RolePrompt,
			UpdatedAt:      j.UpdatedAt,
		})
	}
	return mobilecp.SwarmOverviewView{Clusters: clusters, Joinables: joinables}, nil
}

func (m *mobilecpSessionSource) SwarmSession(ctx context.Context, sessionID string) (mobilecp.SwarmSessionView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SwarmSessionView{}, err
	}
	if !strings.HasPrefix(sessionID, mobilecpConvPrefix) {
		return mobilecp.SwarmSessionView{SessionID: sessionID}, nil
	}
	cid := sessionID[len(mobilecpConvPrefix):]
	swSvc := m.swarmService()
	if swSvc == nil {
		return mobilecp.SwarmSessionView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端蜂群协作服务未就绪")
	}
	sess := swSvc.GetByConversation(cid)
	var clusterView *mobilecp.SwarmClusterView
	for _, c := range swSvc.Clusters() {
		matched := false
		for _, sa := range c.Superagents {
			if sa.ConversationID == cid {
				matched = true
				break
			}
		}
		if matched {
			v := m.toSwarmClusterView(c)
			clusterView = &v
			break
		}
	}
	notesRaw := swSvc.Inbox(cid, false)
	notes := make([]mobilecp.SwarmNotificationView, 0, len(notesRaw))
	for _, n := range notesRaw {
		notes = append(notes, toSwarmNotificationView(n))
	}
	curProjID, _ := m.projectLabelByConvOrID(cid, "")
	avail := []mobilecp.SwarmLinkedPeerView{}
	for _, c := range m.conversations() {
		rawCID := stripConvID(c.ID)
		if rawCID == "" || rawCID == cid {
			continue
		}
		avail = append(avail, mobilecp.SwarmLinkedPeerView{
			ConversationID: rawCID,
			SessionID:      c.ID,
			Title:          c.Title,
			ProjectID:      c.ProjectID,
			ProjectName:    c.ProjectName,
			Joinable:       c.Joinable,
			RolePrompt:     swSvc.JoinableRolePrompt(rawCID),
		})
	}
	// 同目录与可被蜂群对话排在前
	for i := 1; i < len(avail); i++ {
		for j := i; j > 0; j-- {
			a, b := avail[j], avail[j-1]
			aSame := curProjID != "" && a.ProjectID == curProjID
			bSame := curProjID != "" && b.ProjectID == curProjID
			swap := false
			if aSame != bSame {
				swap = aSame
			} else if a.Joinable != b.Joinable {
				swap = a.Joinable
			}
			if !swap {
				break
			}
			avail[j], avail[j-1] = avail[j-1], avail[j]
		}
	}
	return mobilecp.SwarmSessionView{
		SessionID:          sessionID,
		Swarm:              m.toSwarmSnapshotView(sess),
		Cluster:            clusterView,
		Joinable:           swSvc.IsJoinable(cid),
		JoinableRolePrompt: swSvc.SavedJoinableRolePrompt(cid),
		Notifications:      notes,
		AvailablePeers:     avail,
	}, nil
}

func (m *mobilecpSessionSource) SwarmSetJoinable(ctx context.Context, sessionID string, joinable bool, rolePrompt *string) (mobilecp.SwarmJoinableView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SwarmJoinableView{}, err
	}
	if !strings.HasPrefix(sessionID, mobilecpConvPrefix) {
		return mobilecp.SwarmJoinableView{}, mobilecp.NewError(mobilecp.CodeBadInput, "仅主对话支持设置可被蜂群")
	}
	cid := sessionID[len(mobilecpConvPrefix):]
	if _, _, ok := m.convMeta(cid); !ok {
		return mobilecp.SwarmJoinableView{}, mobilecp.ErrSessionNotFound
	}
	swSvc := m.swarmService()
	if swSvc == nil {
		return mobilecp.SwarmJoinableView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端蜂群协作服务未就绪")
	}
	res, err := swSvc.SetJoinableWithRole(cid, joinable, rolePrompt)
	if err != nil {
		return mobilecp.SwarmJoinableView{}, mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
	}
	pid, pname := m.projectLabelByConvOrID(res.ConversationID, res.ProjectID)
	m.notifyConvChanged(cid)
	return mobilecp.SwarmJoinableView{
		ConversationID: res.ConversationID,
		SessionID:      toMobileConvSessionID(res.ConversationID),
		Title:          res.Title,
		ProjectID:      pid,
		ProjectName:    pname,
		Joinable:       res.Joinable,
		Brief:          res.Brief,
		RolePrompt:     res.RolePrompt,
		UpdatedAt:      res.UpdatedAt,
	}, nil
}

func (m *mobilecpSessionSource) SwarmControl(ctx context.Context, in mobilecp.SwarmControlReq) (mobilecp.SwarmControlResult, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SwarmControlResult{}, err
	}
	swSvc := m.swarmService()
	if swSvc == nil {
		return mobilecp.SwarmControlResult{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端蜂群协作服务未就绪")
	}
	switch in.Action {
	case "pauseAll":
		sess, err := swSvc.PauseAll(in.SwarmID)
		if err != nil {
			return mobilecp.SwarmControlResult{}, mapSwarmErr(err)
		}
		return mobilecp.SwarmControlResult{Swarm: m.toSwarmSnapshotView(sess)}, nil
	case "resumeAll":
		sess, err := swSvc.ResumeAll(in.SwarmID)
		if err != nil {
			return mobilecp.SwarmControlResult{}, mapSwarmErr(err)
		}
		return mobilecp.SwarmControlResult{Swarm: m.toSwarmSnapshotView(sess)}, nil
	case "stop":
		sess, err := swSvc.Stop(in.SwarmID, in.WorkerName)
		if err != nil {
			return mobilecp.SwarmControlResult{}, mapSwarmErr(err)
		}
		return mobilecp.SwarmControlResult{Swarm: m.toSwarmSnapshotView(sess)}, nil
	case "merge":
		res, err := swSvc.MergeWorktrees(ctx, in.SwarmID)
		var mergeView *mobilecp.SwarmMergeView
		if res != nil {
			mergeView = &mobilecp.SwarmMergeView{
				OK:              res.Ok,
				SwarmID:         res.SwarmID,
				MergedFiles:     append([]string{}, res.MergedFiles...),
				ConflictedFiles: append([]string{}, res.ConflictedFiles...),
				Summary:         res.Summary,
				Error:           res.Error,
			}
		}
		if err != nil && mergeView == nil {
			return mobilecp.SwarmControlResult{}, mapSwarmErr(err)
		}
		return mobilecp.SwarmControlResult{
			Swarm: m.toSwarmSnapshotView(swSvc.Get(in.SwarmID)),
			Merge: mergeView,
		}, nil
	}
	return mobilecp.SwarmControlResult{}, mobilecp.NewError(mobilecp.CodeBadInput, "unsupported action")
}

func (m *mobilecpSessionSource) SwarmPost(ctx context.Context, swarmID, content string) (mobilecp.SwarmBoardPostView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SwarmBoardPostView{}, err
	}
	swSvc := m.swarmService()
	if swSvc == nil {
		return mobilecp.SwarmBoardPostView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端蜂群协作服务未就绪")
	}
	post, err := swSvc.PostMessage(swarmID, "user", swarm.KindUpdate, content, nil)
	if err != nil {
		return mobilecp.SwarmBoardPostView{}, mapSwarmErr(err)
	}
	return mobilecp.SwarmBoardPostView{
		ID:                  post.ID,
		Seq:                 post.Seq,
		SwarmID:             post.SwarmID,
		From:                post.From,
		Mentions:            append([]string{}, post.Mentions...),
		TriggeredWorkers:    append([]string{}, post.TriggeredWorkers...),
		ToConversationID:    post.ToConversationID,
		ToConversationTitle: post.ToConversationTitle,
		Kind:                post.Kind,
		Content:             post.Content,
		CreatedAt:           post.CreatedAt,
	}, nil
}

func (m *mobilecpSessionSource) SwarmLinkPeer(ctx context.Context, in mobilecp.SwarmLinkPeerReq) (*mobilecp.SwarmSessionSnapshotView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	swSvc := m.swarmService()
	if swSvc == nil {
		return nil, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端蜂群协作服务未就绪")
	}
	fromCID := stripConvID(in.SessionID)
	peerCID := stripConvID(in.PeerSessionID)
	sess, err := swSvc.LinkPeer("", fromCID, peerCID, "", in.Unlink)
	if err != nil {
		return nil, mapSwarmErr(err)
	}
	return m.toSwarmSnapshotView(sess), nil
}

func (m *mobilecpSessionSource) SwarmNotifyPeer(ctx context.Context, in mobilecp.SwarmNotifyPeerReq) (mobilecp.SwarmNotificationView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SwarmNotificationView{}, err
	}
	swSvc := m.swarmService()
	if swSvc == nil {
		return mobilecp.SwarmNotificationView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端蜂群协作服务未就绪")
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "handoff"
	}
	note, err := swSvc.NotifyPeer(swarm.NotifyPeerInput{
		FromConversationID: stripConvID(in.FromSessionID),
		ToConversationID:   stripConvID(in.ToSessionID),
		Content:            in.Content,
		Kind:               kind,
		AutoWake:           in.AutoWake,
	})
	if err != nil {
		return mobilecp.SwarmNotificationView{}, mapSwarmErr(err)
	}
	return toSwarmNotificationView(*note), nil
}

func (m *mobilecpSessionSource) SwarmAckNotification(ctx context.Context, in mobilecp.SwarmAckNotificationReq) (mobilecp.SwarmNotificationView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.SwarmNotificationView{}, err
	}
	swSvc := m.swarmService()
	if swSvc == nil {
		return mobilecp.SwarmNotificationView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "桌面端蜂群协作服务未就绪")
	}
	note, err := swSvc.AckNotification(in.NotificationID, in.Status, false)
	if err != nil {
		return mobilecp.SwarmNotificationView{}, mapSwarmErr(err)
	}
	if in.Wake && note.ToConversationID != "" {
		wakePrompt := fmt.Sprintf(
			"[来自主对话「%s」（%s）的蜂群通知]\n%s\n\n请基于以上内容结合当前对话上下文继续推进处理。",
			note.FromTitle, note.FromConversationID, note.Content,
		)
		targetSID := mobilecpConvPrefix + note.ToConversationID
		go func() {
			_ = m.Send(context.Background(), targetSID, wakePrompt)
		}()
	}
	return toSwarmNotificationView(*note), nil
}

func mapSwarmErr(err error) error {
	if errors.Is(err, swarm.ErrNotFound) {
		return mobilecp.NewError(mobilecp.CodeNotFound, err.Error())
	}
	if errors.Is(err, swarm.ErrPeerNotAuthorized) {
		return mobilecp.NewError(mobilecp.CodeForbidden, err.Error())
	}
	if errors.Is(err, swarm.ErrNoCLI) {
		return mobilecp.NewError(mobilecp.CodeUnavailable, err.Error())
	}
	return mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
}

// ───────────────────────── 持续任务中心 ─────────────────────────

func toTaskItemView(svc *tasks.Service, t tasks.Task, queue map[string]tasks.QueueInfo) mobilecp.TaskItemView {
	priority := ""
	if t.Priority != nil {
		priority = *t.Priority
	}
	projID := ""
	if t.Executor.Project != nil {
		projID = *t.Executor.Project
	}
	sid := ""
	if t.Origin.ConversationID != nil && *t.Origin.ConversationID != "" {
		sid = mobilecpConvPrefix + *t.Origin.ConversationID
	}
	var everyMin int64
	if t.Trigger.Repeat != nil && t.Trigger.Repeat.Minutes > 0 {
		everyMin = int64(t.Trigger.Repeat.Minutes)
	} else if t.Trigger.Repeat != nil && t.Trigger.Repeat.Kind == "daily" {
		everyMin = 1440
	}
	waitKind, waitReq, waitDetail := "", "", ""
	if t.Wait != nil {
		waitKind = t.Wait.Kind
		if t.Wait.RequestID != nil {
			waitReq = *t.Wait.RequestID
		}
		if t.Wait.Detail != nil {
			waitDetail = *t.Wait.Detail
		}
	}
	errMsg := ""
	if t.LastError != nil {
		errMsg = t.LastError.Message
	}
	summary := ""
	if rec := svc.Get(t.ID); rec != nil && len(rec.Attempts) > 0 {
		last := rec.Attempts[len(rec.Attempts)-1]
		if last.Result != nil {
			summary = last.Result.Summary
		}
		if errMsg == "" && last.Error != nil {
			errMsg = last.Error.Message
		}
	}
	qReason := ""
	if qi, ok := queue[t.ID]; ok {
		qReason = qi.Reason
	}
	return mobilecp.TaskItemView{
		ID:            t.ID,
		Title:         t.Title,
		Goal:          t.Goal,
		Status:        t.Status,
		NeedsYou:      tasks.NeedsUserAction(t, svc.ConversationOwns(t)),
		Enabled:       t.Enabled,
		TriggerKind:   t.Trigger.Kind,
		EveryMinutes:  everyMin,
		ExecutorKind:  t.Executor.Kind,
		Priority:      priority,
		ProjectID:     projID,
		SessionID:     sid,
		WaitKind:      waitKind,
		WaitRequestID: waitReq,
		WaitDetail:    waitDetail,
		Summary:       summary,
		ErrorMessage:  errMsg,
		QueueReason:   qReason,
		RetryCount:    t.RetryCount,
		NextRunAt:     t.NextRunAt,
		LastRunAt:     t.LastRunAt,
		UpdatedAt:     t.UpdatedAt,
	}
}

func (m *mobilecpSessionSource) TasksList(ctx context.Context) (mobilecp.TasksListView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.TasksListView{}, err
	}
	if m.tasksSvc == nil {
		return mobilecp.TasksListView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "任务服务未就绪")
	}
	res := m.tasksSvc.List()
	items := make([]mobilecp.TaskItemView, 0, len(res.Tasks))
	for _, t := range res.Tasks {
		if t.ArchivedAt != nil {
			continue
		}
		items = append(items, toTaskItemView(m.tasksSvc, t, res.Queue))
	}
	return mobilecp.TasksListView{Tasks: items}, nil
}

func formatTaskTraceLine(m map[string]any) string {
	kind := strings.TrimSpace(fmt.Sprint(m["kind"]))
	text := strings.TrimSpace(fmt.Sprint(m["text"]))
	if text == "" || text == "<nil>" {
		text = strings.TrimSpace(fmt.Sprint(m["summary"]))
	}
	if text == "" || text == "<nil>" {
		text = strings.TrimSpace(fmt.Sprint(m["tool"]))
	}
	if text == "" || text == "<nil>" {
		return ""
	}
	if r := []rune(text); len(r) > 240 {
		text = string(r[:240]) + "…"
	}
	if kind != "" && kind != "<nil>" {
		return fmt.Sprintf("[%s] %s", kind, text)
	}
	return text
}

func (m *mobilecpSessionSource) TasksDetail(ctx context.Context, id string) (mobilecp.TaskDetailView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.TaskDetailView{}, err
	}
	if m.tasksSvc == nil {
		return mobilecp.TaskDetailView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "任务服务未就绪")
	}
	rec := m.tasksSvc.Get(id)
	if rec == nil {
		return mobilecp.TaskDetailView{}, mobilecp.NewError(mobilecp.CodeNotFound, "task not found")
	}
	res := m.tasksSvc.List()
	item := toTaskItemView(m.tasksSvc, rec.Task, res.Queue)
	tv := m.tasksSvc.TraceView(id)
	rawLines, _ := tv["lines"].([]map[string]any)
	const maxTrace = 80
	if len(rawLines) > maxTrace {
		rawLines = rawLines[len(rawLines)-maxTrace:]
	}
	lines := make([]string, 0, len(rawLines))
	for _, row := range rawLines {
		if s := formatTaskTraceLine(row); s != "" {
			lines = append(lines, s)
		}
	}
	return mobilecp.TaskDetailView{Task: item, TraceLines: lines}, nil
}

func (m *mobilecpSessionSource) TasksCreate(ctx context.Context, in mobilecp.TaskCreateReq) (mobilecp.TaskItemView, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.TaskItemView{}, err
	}
	if m.tasksSvc == nil {
		return mobilecp.TaskItemView{}, mobilecp.NewError(mobilecp.CodeUnavailable, "任务服务未就绪")
	}
	paths := []string{}
	var projPtr *string
	var cwdPtr *string
	if in.ProjectID != "" {
		if m.projects == nil {
			return mobilecp.TaskItemView{}, mobilecp.NewError(mobilecp.CodeBadInput, "当前未配置项目存储")
		}
		roots := m.projects.Roots(in.ProjectID)
		if roots.Empty() {
			return mobilecp.TaskItemView{}, mobilecp.NewError(mobilecp.CodeBadInput, "未找到指定的已授权项目")
		}
		pid := in.ProjectID
		cwd := roots.Primary
		projPtr = &pid
		cwdPtr = &cwd
		paths = append(paths, roots.All()...)
	}
	trig := tasks.Trigger{Kind: "manual"}
	if in.EveryMinutes > 0 {
		at := time.Now().Add(time.Duration(in.EveryMinutes) * time.Minute).UnixMilli()
		trig = tasks.Trigger{
			Kind: "schedule",
			At:   &at,
			Repeat: &schedule.Repeat{
				Kind:    "interval",
				Minutes: int(in.EveryMinutes),
			},
		}
	}
	autoJudge := true
	toolset := "conversation"
	req := tasks.CreateRequest{
		Title:   in.Title,
		Goal:    in.Goal,
		Trigger: trig,
		Executor: tasks.ExecutorSpec{
			Kind:    "nomi",
			Toolset: &toolset,
			Project: projPtr,
			Cwd:     cwdPtr,
		},
		Grant: tasks.Grant{
			Version:     1,
			Level:       2,
			Paths:       paths,
			Connections: []tasks.ConnectionGrant{},
			AutoJudge:   &autoJudge,
			GrantedAt:   time.Now().UnixMilli(),
		},
	}
	created, err := m.tasksSvc.Create(req, "user")
	if err != nil {
		return mobilecp.TaskItemView{}, mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
	}
	// 手动触发类（单次后台）创建后立即进入运行队列
	if in.EveryMinutes <= 0 {
		if res, err := m.tasksSvc.Command(created.ID, tasks.Command{Type: "runNow"}); err == nil && res.OK {
			if rec := m.tasksSvc.Get(created.ID); rec != nil {
				created = rec.Task
			}
		}
	}
	return toTaskItemView(m.tasksSvc, created, m.tasksSvc.List().Queue), nil
}

func (m *mobilecpSessionSource) TasksCommand(ctx context.Context, in mobilecp.TaskCommandReq) (mobilecp.TaskCommandResult, error) {
	if err := ctx.Err(); err != nil {
		return mobilecp.TaskCommandResult{}, err
	}
	if m.tasksSvc == nil {
		return mobilecp.TaskCommandResult{}, mobilecp.NewError(mobilecp.CodeUnavailable, "任务服务未就绪")
	}
	var cmd tasks.Command
	switch in.Action {
	case "archive":
		cmd = tasks.Command{Type: "archive", Outcome: "user"}
	case "decide":
		var reqPtr *string
		if s := strings.TrimSpace(in.RequestID); s != "" {
			reqPtr = &s
		}
		approve := in.Approve != nil && *in.Approve
		var inputPtr *string
		if strings.TrimSpace(in.Input) != "" {
			s := strings.TrimSpace(in.Input)
			inputPtr = &s
		}
		cmd = tasks.Command{
			Type:      "decide",
			RequestID: reqPtr,
			Approve:   approve,
			Input:     inputPtr,
		}
	default:
		cmd = tasks.Command{Type: in.Action}
	}
	res, err := m.tasksSvc.Command(in.ID, cmd)
	if err != nil {
		return mobilecp.TaskCommandResult{}, mobilecp.NewError(mobilecp.CodeBadInput, err.Error())
	}
	var tv *mobilecp.TaskItemView
	if rec := m.tasksSvc.Get(in.ID); rec != nil {
		v := toTaskItemView(m.tasksSvc, rec.Task, m.tasksSvc.List().Queue)
		tv = &v
	}
	return mobilecp.TaskCommandResult{OK: res.OK, Reason: res.Reason, Task: tv}, nil
}
