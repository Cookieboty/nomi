package pending

import (
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/island"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type permOptionCall struct {
	tabID, reqID, mode, reason, optionID string
	allow                                bool
}

type fakePermHarness struct {
	tabs   *util.Obj
	perms  []PendingPerm
	calls  []permOptionCall
	simple []string
}

func (f *fakePermHarness) OnTabsChanged(func())     {}
func (f *fakePermHarness) OnHarnessEvent(func(any)) {}
func (f *fakePermHarness) ListTabs() *util.Obj      { return f.tabs }
func (f *fakePermHarness) PendingPermissionList() []PendingPerm {
	return append([]PendingPerm(nil), f.perms...)
}
func (f *fakePermHarness) ReplyPermission(tabID, reqID string, allow bool, mode, reason string) bool {
	f.simple = append(f.simple, tabID+"/"+reqID)
	return true
}
func (f *fakePermHarness) ReplyPermissionOption(tabID, reqID string, allow bool, mode, reason, optionID string) bool {
	f.calls = append(f.calls, permOptionCall{tabID: tabID, reqID: reqID, allow: allow, mode: mode, reason: reason, optionID: optionID})
	return true
}
func (f *fakePermHarness) ReplyApprovePlan(string, string, string) bool { return true }
func (f *fakePermHarness) SandboxReply(string, string, string) bool     { return true }
func (f *fakePermHarness) IsExecutePlanID(string) bool                  { return false }

func TestIslandTabPermissionOptions(t *testing.T) {
	t.Run("claude options show allow, session, deny and forward optionId", func(t *testing.T) {
		fh := &fakePermHarness{
			tabs: util.NewObj("tabs", []any{util.NewObj("id", "t1", "backend", "claude", "title", "CC")}),
			perms: []PendingPerm{{
				TabID: "t1", ID: "p1", Kind: "tool", Summary: "Bash: grep foo",
				Options: []PermOption{
					{ID: "allow_once", Kind: "allow_once", Name: "Allow once"},
					{ID: "allow_session", Kind: "allow_always", Name: "Allow for this session"},
					{ID: "allow_suggestions", Kind: "allow_always", Name: "Always allow"},
					{ID: "deny", Kind: "reject_once", Name: "Deny"},
				},
			}},
		}
		h := &Hub{src: Sources{Orch: fh}}
		items, acts := h.collect()
		if len(items) != 1 {
			t.Fatalf("got %d items, want 1", len(items))
		}
		gotIDs := []string{}
		for _, a := range items[0].Actions {
			gotIDs = append(gotIDs, a.ID)
		}
		if len(gotIDs) != 3 || gotIDs[0] != "allow" || gotIDs[1] != "session" || gotIDs[2] != "deny" {
			t.Fatalf("actions=%v want [allow session deny]", gotIDs)
		}
		if !items[0].Actions[0].Primary {
			t.Fatalf("allow should be primary: %+v", items[0].Actions)
		}
		if err := acts[items[0].ID]["session"](); err != nil {
			t.Fatal(err)
		}
		if err := acts[items[0].ID]["allow"](); err != nil {
			t.Fatal(err)
		}
		if err := acts[items[0].ID]["deny"](); err != nil {
			t.Fatal(err)
		}
		if len(fh.calls) != 3 {
			t.Fatalf("got %d calls, want 3", len(fh.calls))
		}
		if !fh.calls[0].allow || fh.calls[0].optionID != "allow_session" {
			t.Fatalf("session call=%+v", fh.calls[0])
		}
		if !fh.calls[1].allow || fh.calls[1].optionID != "allow_once" {
			t.Fatalf("allow call=%+v", fh.calls[1])
		}
		if fh.calls[2].allow || fh.calls[2].optionID != "deny" {
			t.Fatalf("deny call=%+v", fh.calls[2])
		}
	})

	t.Run("codex options prefer acceptForSession", func(t *testing.T) {
		fh := &fakePermHarness{
			tabs: util.NewObj("tabs", []any{util.NewObj("id", "t2", "backend", "codex", "title", "CX")}),
			perms: []PendingPerm{{
				TabID: "t2", ID: "p2", Kind: "tool", Summary: "ls",
				Options: []PermOption{
					{ID: "accept", Kind: "allow_once", Name: "Allow once"},
					{ID: "acceptForSession", Kind: "allow_always", Name: "Allow for this session"},
					{ID: "decline", Kind: "reject_once", Name: "Deny"},
				},
			}},
		}
		h := &Hub{src: Sources{Orch: fh}}
		items, acts := h.collect()
		if len(items) != 1 || len(items[0].Actions) != 3 || items[0].Actions[1].ID != "session" {
			t.Fatalf("unexpected items=%+v", items)
		}
		if err := acts[items[0].ID]["session"](); err != nil {
			t.Fatal(err)
		}
		if len(fh.calls) != 1 || !fh.calls[0].allow || fh.calls[0].optionID != "acceptForSession" {
			t.Fatalf("calls=%+v", fh.calls)
		}
	})

	t.Run("allow_always without session maps to always action", func(t *testing.T) {
		fh := &fakePermHarness{
			tabs: util.NewObj("tabs", []any{util.NewObj("id", "t3", "backend", "grok", "title", "GK")}),
			perms: []PendingPerm{{
				TabID: "t3", ID: "p3", Kind: "tool", Summary: "cmd",
				Options: []PermOption{
					{ID: "once", Kind: "allow_once", Name: "Allow once"},
					{ID: "always_cmd", Kind: "allow_always", Name: "Always allow similar commands"},
					{ID: "reject", Kind: "reject_once", Name: "Deny"},
				},
			}},
		}
		h := &Hub{src: Sources{Orch: fh}}
		items, acts := h.collect()
		if len(items) != 1 || len(items[0].Actions) != 3 || items[0].Actions[1].ID != "always" {
			t.Fatalf("unexpected items=%+v", items)
		}
		if err := acts[items[0].ID]["always"](); err != nil {
			t.Fatal(err)
		}
		if len(fh.calls) != 1 || fh.calls[0].optionID != "always_cmd" {
			t.Fatalf("calls=%+v", fh.calls)
		}
	})

	t.Run("missing options fall back to allow and deny with empty optionId", func(t *testing.T) {
		fh := &fakePermHarness{
			tabs: util.NewObj("tabs", []any{util.NewObj("id", "t4", "backend", "claude", "title", "CC")}),
			perms: []PendingPerm{{
				TabID: "t4", ID: "p4", Kind: "tool", Summary: "cmd",
			}},
		}
		h := &Hub{src: Sources{Orch: fh}}
		items, acts := h.collect()
		if len(items) != 1 || len(items[0].Actions) != 2 || items[0].Actions[0].ID != "allow" || items[0].Actions[1].ID != "deny" {
			t.Fatalf("unexpected items=%+v", items)
		}
		if err := acts[items[0].ID]["allow"](); err != nil {
			t.Fatal(err)
		}
		if len(fh.calls) != 1 || !fh.calls[0].allow || fh.calls[0].optionID != "" {
			t.Fatalf("calls=%+v", fh.calls)
		}
	})
}

func TestIslandTaskPermissionOptions(t *testing.T) {
	cliName := "claude"
	cwd := "/repo"
	reqID := "req-task-1"
	exec := &controlledCliExec{reqID: reqID}
	svc2 := tasks.NewService(tasks.ServiceDeps{
		Root:   t.TempDir(),
		Log:    islandNopLog{},
		Notify: func(string, string) {},
	})
	svc2.RegisterExecutor("cli", exec)
	svc2.Start()
	defer svc2.Stop()
	t2 := svc2.Runtime.Create(tasks.CreateInput{
		Title: "后端任务", Goal: "g", Trigger: tasks.Trigger{Kind: "manual"},
		Executor: tasks.ExecutorSpec{Kind: "cli", Cli: &cliName, Cwd: &cwd},
		Grant:    tasks.Grant{Level: 3, Paths: []string{cwd}, Connections: []tasks.ConnectionGrant{}},
	})
	svc2.Runtime.Command(t2.ID, tasks.Command{Type: "runNow"})
	<-exec.waiting
	fh := &fakePermHarness{
		tabs: util.NewObj("tabs", []any{util.NewObj(
			"id", "tab_task", "backend", "claude", "title", "CC Task",
			"delegation", util.NewObj("by", "nomi", "taskId", t2.ID),
		)}),
		perms: []PendingPerm{{
			TabID: "tab_task", ID: reqID, Kind: "tool", Summary: "Bash: ls",
			Options: []PermOption{
				{ID: "allow_once", Kind: "allow_once", Name: "Allow once"},
				{ID: "allow_session", Kind: "allow_always", Name: "Allow for this session"},
				{ID: "deny", Kind: "reject_once", Name: "Deny"},
			},
		}},
	}
	h := &Hub{src: Sources{Orch: fh, Tasks: svc2}}
	items, acts := h.collect()
	if len(items) != 1 {
		t.Fatalf("task approval must appear exactly once, got %d: %+v", len(items), items)
	}
	var ids []string
	for _, a := range items[0].Actions {
		ids = append(ids, a.ID)
	}
	if len(ids) != 3 || ids[0] != "allow" || ids[1] != "session" || ids[2] != "deny" {
		t.Fatalf("actions=%v want [allow session deny]", ids)
	}
	if err := acts[items[0].ID]["session"](); err != nil {
		t.Fatal(err)
	}
	got := <-exec.resumed
	if !got.Approve || got.OptionID == nil || *got.OptionID != "allow_session" {
		t.Fatalf("task resume answer=%+v want approve=true optionId=allow_session", got)
	}
}

type controlledCliExec struct {
	reqID   string
	waiting chan struct{}
	resumed chan tasks.Answer
}

func (c *controlledCliExec) Prepare(tasks.Task) (tasks.ExecutionSnapshot, *tasks.TaskError) {
	return tasks.ExecutionSnapshot{}, nil
}
func (c *controlledCliExec) Start(ctx tasks.AttemptContext) {
	if c.waiting == nil {
		c.waiting = make(chan struct{}, 1)
	}
	if c.resumed == nil {
		c.resumed = make(chan tasks.Answer, 1)
	}
	rid := c.reqID
	detail := "Bash: ls"
	ctx.Report.NeedsUser(tasks.EventWait{Kind: "approval", RequestID: &rid, Detail: &detail})
	c.waiting <- struct{}{}
}
func (c *controlledCliExec) Resume(_ string, _ int, a tasks.Answer) { c.resumed <- a }
func (c *controlledCliExec) Stop(string, int, string)               {}

var _ island.Action
