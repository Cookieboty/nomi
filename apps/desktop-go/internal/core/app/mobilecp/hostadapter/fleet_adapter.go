package hostadapter

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/fleet"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
)

func (m *mobilecpSessionSource) fleetService() *fleet.Service {
	if m.fleetOverride != nil {
		return m.fleetOverride()
	}
	return nil
}

func (m *mobilecpSessionSource) swarmService() *swarm.Service {
	if m.swarmOverride != nil {
		return m.swarmOverride()
	}
	return nil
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
	_, _, ok := m.convMeta(cid)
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
	if swSvc.GetByConversation(cid) == nil {
		return mobilecp.NewError(mobilecp.CodeForbidden, "请先在桌面端开启该对话的蜂群协作，再从移动端发送指令")
	}
	for _, pid := range peers {
		_, _ = swSvc.LinkPeer("", cid, pid, "", false)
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
