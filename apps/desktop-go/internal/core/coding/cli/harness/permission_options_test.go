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

func (c recChild) PID() int                      { return 1 }
func (c recChild) ExitCode() *int                { return nil }
func (c recChild) Killed() bool                  { return false }
func (c recChild) Stdin() clisdk.StdinLike       { return c.st }
func (c recChild) OnStdout(func(string))         {}
func (c recChild) OnStderr(func(string))         {}
func (c recChild) OnClose(func(*int, string))    {}
func (c recChild) OnError(func(error))           {}
func (c recChild) Kill(string) bool              { return true }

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
