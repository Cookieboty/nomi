package mobilecp

import (
	"context"
	"encoding/json"
	"testing"
)

type fakeBoardSessionSource struct {
	lastSwarmSend string
	lastPeers     []string
	lastFleetCtrl FleetControlReq
	lastJoinable  bool
	lastTaskReq   TaskCreateReq
	lastTaskCmd   TaskCommandReq
}

func (f *fakeBoardSessionSource) List(context.Context) ([]SessionSummary, error) {
	return []SessionSummary{{
		ID:               "c:c1",
		Kind:             KindConversation,
		Title:            "开发主对话",
		Status:           StatusIdle,
		SwarmActive:      true,
		SwarmWorkers:     2,
		Joinable:         true,
		UnreadSwarmNotes: 1,
	}}, nil
}

func (f *fakeBoardSessionSource) History(context.Context, string) (SessionHistory, error) {
	return SessionHistory{}, nil
}

func (f *fakeBoardSessionSource) Send(_ context.Context, id, text string) error {
	return nil
}

func (f *fakeBoardSessionSource) Cancel(context.Context, string) error   { return nil }
func (f *fakeBoardSessionSource) Approval(context.Context, string, string, bool) error {
	return nil
}

func (f *fakeBoardSessionSource) ActivateSwarmForSend(_ context.Context, sessionID, goal string, linkedPeerIDs []string) error {
	f.lastSwarmSend = sessionID + ":" + goal
	f.lastPeers = append([]string{}, linkedPeerIDs...)
	return nil
}

func (f *fakeBoardSessionSource) FleetState(context.Context) (FleetBoardView, error) {
	return FleetBoardView{
		Agents: []FleetAgentView{{ID: "a1", Title: "coder", Backend: "claude", Column: "running", Pausable: true}},
		Policy: FleetPolicyView{Mode: "balanced", MaxParallel: 4},
	}, nil
}

func (f *fakeBoardSessionSource) FleetControl(_ context.Context, in FleetControlReq) (FleetBoardView, error) {
	f.lastFleetCtrl = in
	return FleetBoardView{AutoPause: in.Enabled != nil && *in.Enabled}, nil
}

func (f *fakeBoardSessionSource) SwarmOverview(context.Context) (SwarmOverviewView, error) {
	return SwarmOverviewView{
		Joinables: []SwarmJoinableView{{ConversationID: "c2", SessionID: "c:c2", Title: "QA", Joinable: true}},
	}, nil
}

func (f *fakeBoardSessionSource) SwarmSession(_ context.Context, sessionID string) (SwarmSessionView, error) {
	return SwarmSessionView{SessionID: sessionID, Joinable: true}, nil
}

func (f *fakeBoardSessionSource) SwarmSetJoinable(_ context.Context, sessionID string, joinable bool, rolePrompt *string) (SwarmJoinableView, error) {
	f.lastJoinable = joinable
	rp := ""
	if rolePrompt != nil {
		rp = *rolePrompt
	}
	return SwarmJoinableView{ConversationID: "c1", SessionID: sessionID, Joinable: joinable, RolePrompt: rp}, nil
}

func (f *fakeBoardSessionSource) SwarmControl(context.Context, SwarmControlReq) (SwarmControlResult, error) {
	return SwarmControlResult{}, nil
}

func (f *fakeBoardSessionSource) SwarmPost(_ context.Context, swarmID, content string) (SwarmBoardPostView, error) {
	return SwarmBoardPostView{ID: "p1", SwarmID: swarmID, Content: content}, nil
}

func (f *fakeBoardSessionSource) SwarmLinkPeer(context.Context, SwarmLinkPeerReq) (*SwarmSessionSnapshotView, error) {
	return &SwarmSessionSnapshotView{ID: "sw1", ConversationID: "c1", SessionID: "c:c1"}, nil
}

func (f *fakeBoardSessionSource) SwarmNotifyPeer(_ context.Context, in SwarmNotifyPeerReq) (SwarmNotificationView, error) {
	return SwarmNotificationView{ID: "n1", Content: in.Content, AutoWake: in.AutoWake}, nil
}

func (f *fakeBoardSessionSource) SwarmAckNotification(_ context.Context, in SwarmAckNotificationReq) (SwarmNotificationView, error) {
	return SwarmNotificationView{ID: in.NotificationID, Status: in.Status}, nil
}

func (f *fakeBoardSessionSource) TasksList(context.Context) (TasksListView, error) {
	return TasksListView{Tasks: []TaskItemView{{ID: "t1", Title: "Nightly", Status: "idle"}}}, nil
}

func (f *fakeBoardSessionSource) TasksDetail(_ context.Context, id string) (TaskDetailView, error) {
	return TaskDetailView{Task: TaskItemView{ID: id}, TraceLines: []string{"[info] ok"}}, nil
}

func (f *fakeBoardSessionSource) TasksCreate(_ context.Context, in TaskCreateReq) (TaskItemView, error) {
	f.lastTaskReq = in
	return TaskItemView{ID: "t2", Title: in.Title, Goal: in.Goal}, nil
}

func (f *fakeBoardSessionSource) TasksCommand(_ context.Context, in TaskCommandReq) (TaskCommandResult, error) {
	f.lastTaskCmd = in
	return TaskCommandResult{OK: true}, nil
}

func TestDispatchFleetSwarmTasksAndSwarmSend(t *testing.T) {
	src := &fakeBoardSessionSource{}
	svc := New(Options{UserData: t.TempDir(), Sessions: src})
	c := &conn{s: svc, reason: ReachabilityLoopback}
	c.setDevice(&Device{ID: "dev-1", Name: "Phone"})

	ctx := context.Background()

	// hello 暴露全部新增方法
	hRaw, err := svc.dispatch(ctx, c, "hello", nil)
	if err != nil {
		t.Fatalf("hello: %v", err)
	}
	h := hRaw.(Hello)
	for _, m := range []string{
		"fleet.state", "fleet.control",
		"swarm.overview", "swarm.session", "swarm.setJoinable", "swarm.control",
		"swarm.post", "swarm.linkPeer", "swarm.notifyPeer", "swarm.ackNotification",
		"tasks.list", "tasks.detail", "tasks.create", "tasks.command",
	} {
		if h.Methods[m] == nil {
			t.Fatalf("missing method %s in hello.Methods", m)
		}
	}

	// sessions.send 带 swarm + linkedPeerIds 先激活蜂群
	if _, err := svc.dispatch(ctx, c, "sessions.send", json.RawMessage(`{"sessionId":"c:c1","text":"请测试 @[QA]","swarm":true,"linkedPeerIds":["c:c2"]}`)); err != nil {
		t.Fatalf("sessions.send swarm: %v", err)
	}
	if src.lastSwarmSend != "c:c1:请测试 @[QA]" || len(src.lastPeers) != 1 || src.lastPeers[0] != "c:c2" {
		t.Fatalf("unexpected ActivateSwarmForSend args: %q %+v", src.lastSwarmSend, src.lastPeers)
	}

	// fleet.control 校验非法 mode 拒绝
	if _, err := svc.dispatch(ctx, c, "fleet.control", json.RawMessage(`{"action":"setPolicy","mode":"invalid"}`)); err == nil {
		t.Fatal("expected BAD_INPUT for invalid policy mode")
	}
	if _, err := svc.dispatch(ctx, c, "fleet.control", json.RawMessage(`{"action":"setAutoPause","enabled":true}`)); err != nil {
		t.Fatalf("fleet.control: %v", err)
	}

	// swarm.setJoinable
	resJoin, err := svc.dispatch(ctx, c, "swarm.setJoinable", json.RawMessage(`{"sessionId":"c:c1","joinable":true,"rolePrompt":"专职端到端回归测试"}`))
	if err != nil {
		t.Fatalf("swarm.setJoinable: %v", err)
	}
	if !src.lastJoinable {
		t.Fatal("expected joinable=true")
	}
	if view, ok := resJoin.(SwarmJoinableView); !ok || view.RolePrompt != "专职端到端回归测试" {
		t.Fatalf("unexpected joinable view: %+v", resJoin)
	}

	// tasks.create & tasks.command
	if _, err := svc.dispatch(ctx, c, "tasks.create", json.RawMessage(`{"title":"Check CI","goal":"Verify build"}`)); err != nil {
		t.Fatalf("tasks.create: %v", err)
	}
	if src.lastTaskReq.Title != "Check CI" {
		t.Fatalf("unexpected task create req: %+v", src.lastTaskReq)
	}
	if _, err := svc.dispatch(ctx, c, "tasks.command", json.RawMessage(`{"id":"t1","action":"runNow"}`)); err != nil {
		t.Fatalf("tasks.command: %v", err)
	}
	if src.lastTaskCmd.Action != "runNow" {
		t.Fatalf("unexpected task command: %+v", src.lastTaskCmd)
	}
}
