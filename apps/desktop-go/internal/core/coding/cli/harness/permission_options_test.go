package harness

import (
	"strings"
	"sync"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type recStdin struct {
	mu    sync.Mutex
	lines []string
}

func (s *recStdin) Writable() bool { return true }
func (s *recStdin) Write(chunk string) bool {
	s.mu.Lock()
	s.lines = append(s.lines, chunk)
	s.mu.Unlock()
	return true
}
func (s *recStdin) End() {}
func (s *recStdin) all() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.lines, "")
}

type recChild struct{ st *recStdin }

func (c recChild) PID() int                   { return 1 }
func (c recChild) ExitCode() *int             { return nil }
func (c recChild) Killed() bool               { return false }
func (c recChild) Stdin() clisdk.StdinLike    { return c.st }
func (c recChild) OnStdout(func(string))      {}
func (c recChild) OnStderr(func(string))      {}
func (c recChild) OnClose(func(*int, string)) {}
func (c recChild) OnError(func(error))        {}
func (c recChild) Kill(string) bool           { return true }

func TestHarnessReplyPermissionOptionCodexAndClaude(t *testing.T) {
	o := New(Deps{
		Root:       t.TempDir(),
		Home:       t.TempDir(),
		DefaultCwd: t.TempDir(),
		Logger:     nopLogger{},
		Ports:      nopPorts{},
	})
	defer o.Dispose()

	// 1. Codex side tab forwards optionId verbatim
	var gotAllow *bool
	var gotOpt string
	o.mu.Lock()
	o.live.codex["tab-cx"] = &codexLiveSession{
		perms: map[string]func(*bool, string){
			"p-cx": func(allow *bool, optionID string) {
				gotAllow = allow
				gotOpt = optionID
			},
		},
		permOrder: []string{"p-cx"},
	}
	o.mu.Unlock()
	if !o.AnswerPermissionOption("tab-cx", "p-cx", true, nil, "acceptForSession") {
		t.Fatal("AnswerPermissionOption codex returned false")
	}
	if gotAllow == nil || !*gotAllow || gotOpt != "acceptForSession" {
		t.Fatalf("codex callback got allow=%v opt=%q", gotAllow, gotOpt)
	}

	// 2. Claude side tab remembers sessionToolAllow and writes updatedPermissions
	st := &recStdin{}
	gc := gate(recChild{st: st})
	o.mu.Lock()
	o.live.claude["tab-cc"] = &claudeLiveSession{
		child:            gc,
		sessionToolAllow: map[string]bool{},
		permTools:        map[string]string{"p-cc": "Bash"},
		permInputs:       map[string]any{"p-cc": util.NewObj("command", "git status")},
		permSuggestions:  map[string][]any{"p-cc": {util.NewObj("type", "addRules")}},
	}
	o.mu.Unlock()

	if !o.AnswerPermissionOption("tab-cc", "p-cc", true, nil, "allow_suggestions") {
		t.Fatal("AnswerPermissionOption claude returned false")
	}
	o.mu.Lock()
	remembered := o.live.claude["tab-cc"].sessionToolAllow["Bash"]
	delete(o.live.claude, "tab-cc")
	o.mu.Unlock()
	if !remembered {
		t.Fatal("expected Claude side tab to remember Bash in sessionToolAllow")
	}
	written := st.all()
	if !strings.Contains(written, `"updatedPermissions":[{"type":"addRules"}]`) ||
		!strings.Contains(written, `"updatedInput":{"command":"git status"}`) {
		t.Fatalf("expected updatedPermissions/updatedInput in %s", written)
	}
}

func TestHarnessSessionPermissionStaysInMemory(t *testing.T) {
	o := New(Deps{Root: t.TempDir(), Home: t.TempDir(), DefaultCwd: t.TempDir(), Logger: nopLogger{}, Ports: nopPorts{}})
	defer o.Dispose()
	st := &recStdin{}
	live := &claudeLiveSession{child: gate(recChild{st: st}), permTools: map[string]string{"p": "Bash"},
		permSuggestions: map[string][]any{"p": {util.NewObj("type", "addRules", "destination", "userSettings")}}}
	o.mu.Lock()
	o.live.claude["cc"] = live
	o.mu.Unlock()
	if o.AnswerPermissionOption("cc", "p", true, nil, "deny") || st.all() != "" {
		t.Fatal("conflicting decision must not approve or consume the request")
	}
	ok := o.AnswerPermissionOption("cc", "p", true, nil, "allow_session")
	o.mu.Lock()
	allowed := live.sessionToolAllow["Bash"]
	delete(o.live.claude, "cc")
	o.mu.Unlock()
	if !ok || !allowed || strings.Contains(st.all(), "updatedPermissions") {
		t.Fatalf("session choice should authorize in memory only, got %s", st.all())
	}
}

func TestReplyTaskPermissionOptionAndEmitOrder(t *testing.T) {
	o := New(Deps{Root: t.TempDir(), Home: t.TempDir(), DefaultCwd: t.TempDir(), Logger: nopLogger{}, Ports: nopPorts{}})
	defer o.Dispose()

	// missing request returns true idempotently
	if !o.ReplyTaskPermissionOption("missing-tab", "missing-req", true, "allow_session") {
		t.Fatal("missing request must return true")
	}

	tab := o.CreateTab(util.NewObj("backend", "claude", "cwd", t.TempDir(), "activate", false))
	id := str(tab, "id")
	st := &recStdin{}
	live := &claudeLiveSession{
		child:            gate(recChild{st: st}),
		sessionToolAllow: map[string]bool{},
		permTools:        map[string]string{"p-task": "Bash"},
	}
	o.mu.Lock()
	o.live.claude[id] = live
	o.armPermissionTimeoutLocked(id, "p-task")
	o.mu.Unlock()

	if !o.ReplyTaskPermissionOption(id, "p-task", true, "allow_session") {
		t.Fatal("ReplyTaskPermissionOption returned false")
	}
	o.mu.Lock()
	allowed := live.sessionToolAllow["Bash"]
	delete(o.live.claude, id)
	o.mu.Unlock()
	if !allowed {
		t.Fatal("expected ReplyTaskPermissionOption to remember Bash in sessionToolAllow")
	}

	// armPermissionTimeoutLocked before emitEvent prevents ghost pending entries
	// when a synchronous event listener replies immediately.
	st2 := &recStdin{}
	live2 := &claudeLiveSession{
		child:            gate(recChild{st: st2}),
		sessionToolAllow: map[string]bool{},
		permTools:        map[string]string{"p-sync": "Bash"},
	}
	o.mu.Lock()
	o.live.claude[id] = live2
	o.mu.Unlock()
	o.Events().On("event", func(v any) {
		x, _ := v.(*util.Obj)
		if util.Str(x.Get("tabId")) != id {
			return
		}
		ev, _ := x.Get("event").(*util.Obj)
		if ev != nil && ev.Get("type") == "permission" && util.Str(ev.Get("id")) == "p-sync" {
			o.ReplyPermission(id, "p-sync", true, "", "")
		}
	})
	o.mu.Lock()
	o.armPermissionTimeoutLocked(id, "p-sync")
	o.mu.Unlock()
	o.emitEvent(id, util.NewObj("type", "permission", "id", "p-sync", "summary", "Bash: ls"))
	o.mu.Lock()
	pending := o.pendingPerms.Get(id)["p-sync"]
	delete(o.live.claude, id)
	o.mu.Unlock()
	if pending != nil {
		t.Fatal("expected p-sync to be cleared with no ghost pending entry")
	}
	if list := o.PendingPermissionList(); len(list) != 0 {
		t.Fatalf("expected empty PendingPermissionList, got %+v", list)
	}
}
