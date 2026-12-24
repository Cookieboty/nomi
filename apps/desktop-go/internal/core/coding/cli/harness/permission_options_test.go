package harness

import (
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/claude"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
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

type killRecChild struct {
	st     *recStdin
	killed atomic.Int32
}

func (c *killRecChild) PID() int                   { return 1 }
func (c *killRecChild) ExitCode() *int             { return nil }
func (c *killRecChild) Killed() bool               { return c.killed.Load() > 0 }
func (c *killRecChild) Stdin() clisdk.StdinLike    { return c.st }
func (c *killRecChild) OnStdout(func(string))      {}
func (c *killRecChild) OnStderr(func(string))      {}
func (c *killRecChild) OnClose(func(*int, string)) {}
func (c *killRecChild) OnError(func(error))        {}
func (c *killRecChild) Kill(string) bool           { c.killed.Add(1); return true }

func TestHarnessClaudeSessionAutoAllowWritesControlResponse(t *testing.T) {
	o := New(Deps{Root: t.TempDir(), Home: t.TempDir(), DefaultCwd: t.TempDir(), Logger: nopLogger{}, Ports: nopPorts{}})
	defer o.Dispose()

	tab := o.CreateTab(util.NewObj("backend", "claude", "cwd", t.TempDir(), "activate", false))
	id := str(tab, "id")
	st := &recStdin{}
	live := &claudeLiveSession{
		child:            gate(recChild{st: st}),
		parseLine:        claude.NewParser(),
		cwd:              str(tab, "cwd"),
		permissionMode:   "acceptEdits",
		sessionToolAllow: map[string]bool{},
		pendingQuestions: map[string]bool{},
		permTools:        map[string]string{"req-1": "Bash"},
		permInputs:       map[string]any{"req-1": util.NewObj("command", "ls")},
	}
	o.mu.Lock()
	o.live.setClaude(id, live)
	o.armPermissionTimeoutLocked(id, "req-1")
	o.mu.Unlock()

	if !o.AnswerPermissionOption(id, "req-1", true, nil, "allow_session") {
		t.Fatal("AnswerPermissionOption allow_session returned false")
	}

	// Next Bash control_request hits sessionToolAllow fast path and MUST write raw control_response
	reqLine := `{"type":"control_request","request_id":"req-auto-2","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"cat /tmp/foo"}}}`
	o.onClaudeLine(id, live, reqLine, true)

	lines := strings.Split(strings.TrimSpace(st.all()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 stdin lines (manual + auto-allow), got %d: %q", len(lines), st.all())
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(lines[1]), &got); err != nil {
		t.Fatalf("invalid json written for auto-allow: %v (%q)", err, lines[1])
	}
	if got["type"] != "control_response" {
		t.Fatalf("auto-allow must write top-level type=control_response (not control_request), got %v: %s", got["type"], lines[1])
	}
	outer, _ := got["response"].(map[string]any)
	if outer == nil || outer["subtype"] != "success" || outer["request_id"] != "req-auto-2" {
		t.Fatalf("unexpected outer control_response envelope: %s", lines[1])
	}
	inner, _ := outer["response"].(map[string]any)
	if inner == nil || inner["behavior"] != "allow" {
		t.Fatalf("unexpected inner response payload: %s", lines[1])
	}
	updated, _ := inner["updatedInput"].(map[string]any)
	if updated == nil || updated["command"] != "cat /tmp/foo" {
		t.Fatalf("expected updatedInput.command preserved, got: %s", lines[1])
	}
	if list := o.PendingPermissionList(); len(list) != 0 {
		t.Fatalf("expected no pending permissions after auto-allow, got %+v", list)
	}

	// ExitPlanMode (approve-plan) must NEVER be auto-allowed even if present in sessionToolAllow
	o.mu.Lock()
	live.sessionToolAllow["ExitPlanMode"] = true
	o.mu.Unlock()
	exitLine := `{"type":"control_request","request_id":"req-plan-1","request":{"subtype":"can_use_tool","tool_name":"ExitPlanMode","input":{"plan":"ship"}}}`
	o.onClaudeLine(id, live, exitLine, true)
	if gotLines := strings.Split(strings.TrimSpace(st.all()), "\n"); len(gotLines) != 2 {
		t.Fatalf("ExitPlanMode must not auto-allow; stdin lines=%d", len(gotLines))
	}
	if list := o.PendingPermissionList(); len(list) != 1 || list[0].ID != "req-plan-1" {
		t.Fatalf("expected ExitPlanMode pending approval req-plan-1, got %+v", list)
	}
	o.mu.Lock()
	var act teardownActions
	o.collectTeardownClaudeLiveLocked(id, &act, o.SandboxStatus())
	o.mu.Unlock()
	act.run(o)
}

func TestHarnessClaudeTurnIdleTimeout(t *testing.T) {
	idleMs := 80.0
	o := New(Deps{
		Root:             t.TempDir(),
		Home:             t.TempDir(),
		DefaultCwd:       t.TempDir(),
		Logger:           nopLogger{},
		Ports:            nopPorts{},
		ClaudeTurnIdleMs: &idleMs,
	})
	defer o.Dispose()

	newLive := func(id string) (*claudeLiveSession, *killRecChild, chan error) {
		ch := &killRecChild{st: &recStdin{}}
		gc := gate(ch)
		drv := drivers.NewStreamJsonDriver(drivers.StreamJsonDriverOptions{
			Child:     gc,
			ParseLine: func(string) []clisdk.Ev { return nil },
			Kill:      func(c clisdk.ChildLike) { c.Kill("SIGKILL") },
		})
		errCh := make(chan error, 1)
		turn := &claudeTurnWaiter{
			resolve: func(*util.Obj) { errCh <- nil },
			reject:  func(e error) { errCh <- e },
		}
		live := &claudeLiveSession{
			child:            gc,
			driver:           drv,
			parseLine:        claude.NewParser(),
			cwd:              t.TempDir(),
			permissionMode:   "acceptEdits",
			turn:             turn,
			sessionToolAllow: map[string]bool{},
			pendingQuestions: map[string]bool{},
			permTools:        map[string]string{},
			permInputs:       map[string]any{},
			permSuggestions:  map[string][]any{},
		}
		o.mu.Lock()
		o.live.setClaude(id, live)
		o.armClaudeTurnIdleLocked(id, live)
		o.mu.Unlock()
		return live, ch, errCh
	}

	// 1. Complete silence triggers idle timeout and kills the child process.
	tab1 := o.CreateTab(util.NewObj("backend", "claude", "cwd", t.TempDir(), "activate", false))
	_, ch1, errCh1 := newLive(str(tab1, "id"))
	select {
	case err := <-errCh1:
		if err == nil || !strings.Contains(err.Error(), "Claude Code") {
			t.Fatalf("expected Claude Code idle timeout error, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Claude turn idle timeout")
	}
	if ch1.killed.Load() == 0 {
		t.Fatal("expected stalled child process to be killed on idle timeout")
	}

	// 2. Incoming stdout activity resets the idle timer so active turns do not time out prematurely.
	tab2 := o.CreateTab(util.NewObj("backend", "claude", "cwd", t.TempDir(), "activate", false))
	id2 := str(tab2, "id")
	live2, _, errCh2 := newLive(id2)
	for i := 0; i < 4; i++ {
		time.Sleep(35 * time.Millisecond)
		o.onClaudeLine(id2, live2, `{"type":"assistant","message":{"content":[{"type":"text","text":"working"}]}}`, true)
		select {
		case err := <-errCh2:
			t.Fatalf("active turn timed out prematurely on iteration %d: %v", i, err)
		default:
		}
	}
	// Stop sending events -> eventually times out.
	select {
	case err := <-errCh2:
		if err == nil {
			t.Fatal("expected idle timeout after activity stopped")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected idle timeout after activity stopped")
	}

	// 3. Pending permission pauses idle timeout; resolving permission resumes idle timeout.
	tab3 := o.CreateTab(util.NewObj("backend", "claude", "cwd", t.TempDir(), "activate", false))
	id3 := str(tab3, "id")
	live3, _, errCh3 := newLive(id3)
	o.onClaudeLine(id3, live3, `{"type":"control_request","request_id":"req-wait","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"pwd"}}}`, true)
	select {
	case err := <-errCh3:
		t.Fatalf("turn must not idle-timeout while awaiting user permission approval: %v", err)
	case <-time.After(180 * time.Millisecond):
	}
	if !o.ReplyPermission(id3, "req-wait", true, "", "") {
		t.Fatal("ReplyPermission returned false")
	}
	select {
	case err := <-errCh3:
		if err == nil || !strings.Contains(err.Error(), "Claude Code") {
			t.Fatalf("expected idle timeout after permission resolved and silence persisted, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected idle timeout to resume after permission resolved")
	}
}
