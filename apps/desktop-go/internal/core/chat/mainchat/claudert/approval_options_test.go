package claudert

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/claude"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type capStdin struct {
	mu    sync.Mutex
	lines []string
}

func (s *capStdin) Writable() bool { return true }
func (s *capStdin) Write(chunk string) bool {
	s.mu.Lock()
	s.lines = append(s.lines, chunk)
	s.mu.Unlock()
	return true
}
func (s *capStdin) End() {}
func (s *capStdin) all() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.lines, "")
}

type capChild struct{ stdin *capStdin }

func (c *capChild) PID() int                   { return 1 }
func (c *capChild) ExitCode() *int             { return nil }
func (c *capChild) Killed() bool               { return false }
func (c *capChild) Stdin() clisdk.StdinLike    { return c.stdin }
func (c *capChild) OnStdout(func(string))      {}
func (c *capChild) OnStderr(func(string))      {}
func (c *capChild) OnClose(func(*int, string)) {}
func (c *capChild) OnError(func(error))        {}
func (c *capChild) Kill(string) bool           { return true }

func TestClaudeRuntimeApprovalOptionsAndSessionAllow(t *testing.T) {
	st := &capStdin{}
	child := &capChild{stdin: st}
	tok := cr.AttemptToken{ConversationID: "c1", AttemptID: "a1", Generation: 1}
	tObj := &turn{
		request:             cr.RuntimeRequest{Token: tok},
		events:              make(chan cr.Event, 8),
		approvals:           map[string]*util.Obj{},
		approvalTools:       map[string]string{},
		approvalOptions:     map[string][]cr.ApprovalOption{},
		approvalSuggestions: map[string][]any{},
		autoApproved:        map[string]bool{},
		tools:               map[string]bool{},
		fgBashTasks:         map[string]bool{},
	}
	w := &worker{
		sid:              "s1",
		permissionMode:   "auto",
		sessionToolAllow: map[string]bool{},
		active:           tObj,
	}
	parse := claude.NewParser()
	drv := drivers.NewStreamJsonDriver(drivers.StreamJsonDriverOptions{
		Child:     child,
		ParseLine: parse,
		OnLine:    w.line,
	})
	w.driver = drv
	r := &Runtime{worker: w}

	// 1. First Bash request emits options including allow_session and allow_suggestions
	line1 := `{"type":"control_request","request_id":"req-1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"ls"},"permission_suggestions":[{"type":"addRules"}]}}`
	w.line(line1, true)
	for _, ev := range parse(line1) {
		w.parsed(ev)
	}
	ev1 := <-tObj.events
	if ev1.Kind != cr.EventApproval || len(ev1.ApprovalInfo.Options) != 4 {
		t.Fatalf("expected 4 options on first Bash approval, got %+v", ev1)
	}

	// Mismatched option kind rejected without consuming approval
	if err := r.Approve(context.Background(), cr.ApprovalDecision{
		Token: tok, NativeSessionID: "s1", ApprovalID: "req-1", Allow: true, OptionID: "deny",
	}); err != cr.ErrStaleEvent {
		t.Fatalf("expected ErrStaleEvent for mismatched optionId, got %v", err)
	}

	// Single allow_once does NOT persist sessionToolAllow
	if err := r.Approve(context.Background(), cr.ApprovalDecision{
		Token: tok, NativeSessionID: "s1", ApprovalID: "req-1", Allow: true, OptionID: "allow_once",
	}); err != nil {
		t.Fatalf("allow_once failed: %v", err)
	}
	if w.sessionToolAllow["Bash"] {
		t.Fatal("allow_once must not populate sessionToolAllow")
	}

	// 2. Second Bash request still prompts; allow_suggestions writes updatedPermissions and remembers Bash
	line2 := `{"type":"control_request","request_id":"req-2","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"pwd"},"permission_suggestions":[{"type":"addRules"}]}}`
	w.line(line2, true)
	for _, ev := range parse(line2) {
		w.parsed(ev)
	}
	ev2 := <-tObj.events
	if ev2.Kind != cr.EventApproval {
		t.Fatalf("expected second prompt after allow_once, got %+v", ev2)
	}
	if err := r.Approve(context.Background(), cr.ApprovalDecision{
		Token: tok, NativeSessionID: "s1", ApprovalID: "req-2", Allow: true, OptionID: "allow_suggestions",
	}); err != nil {
		t.Fatalf("allow_suggestions failed: %v", err)
	}
	if !strings.Contains(st.all(), `"updatedPermissions":[{"type":"addRules"}]`) {
		t.Fatalf("expected updatedPermissions written, got %s", st.all())
	}

	// 3. Third Bash request is auto-approved without emitting EventApproval
	line3 := `{"type":"control_request","request_id":"req-3","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"whoami"}}}`
	w.line(line3, true)
	for _, ev := range parse(line3) {
		w.parsed(ev)
	}
	select {
	case unexpected := <-tObj.events:
		t.Fatalf("expected no prompt on third Bash call, got %+v", unexpected)
	default:
	}
	if !strings.Contains(st.all(), `"request_id":"req-3"`) || !strings.Contains(st.all(), `"command":"whoami"`) {
		t.Fatalf("expected auto-allow control_response for req-3, got %s", st.all())
	}
}

func TestClaudeSessionPermissionDestination(t *testing.T) {
	st := &capStdin{}
	drv := drivers.NewStreamJsonDriver(drivers.StreamJsonDriverOptions{Child: &capChild{stdin: st}})
	tok := cr.AttemptToken{ConversationID: "review", AttemptID: "a", Generation: 1}
	tr := &turn{
		request:             cr.RuntimeRequest{Token: tok},
		approvals:           map[string]*util.Obj{"r": util.NewObj()},
		approvalTools:       map[string]string{"r": "Read"},
		approvalOptions:     map[string][]cr.ApprovalOption{"r": {{ID: "allow_session", Kind: "allow_always"}}},
		approvalSuggestions: map[string][]any{"r": {util.NewObj("type", "addRules", "destination", "userSettings")}},
	}
	w := &worker{sid: "s", permissionMode: "ask", active: tr, driver: drv}
	r := &Runtime{worker: w}
	if err := r.Approve(context.Background(), cr.ApprovalDecision{Token: tok, NativeSessionID: "s", ApprovalID: "r", Allow: true, OptionID: "allow_session"}); err != nil {
		t.Fatal(err)
	}
	if !w.sessionToolAllow["Read"] || strings.Contains(st.all(), "updatedPermissions") {
		t.Error("session permission should stay in memory")
	}
}
