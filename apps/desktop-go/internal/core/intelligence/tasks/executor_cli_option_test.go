package tasks

import (
	"fmt"
	"sync"
	"testing"
)

type optionFakeCli struct {
	*fakeCli
	optReplies []string
}

func (f *optionFakeCli) ReplyPermissionOption(tabID, requestID string, allow bool, optionID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.optReplies = append(f.optReplies, fmt.Sprintf("%s/%s/%v/%s", tabID, requestID, allow, optionID))
	return true
}

func TestCliExecutorResumeForwardsOptionID(t *testing.T) {
	base := newFakeCli(map[string]bool{"claude": true})
	f := &optionFakeCli{fakeCli: base}
	ex := NewCliExecutor(CliDeps{
		Harness:  f,
		AutoAll:  func() bool { return false },
		NomiAuto: func() bool { return false },
		PrepareIsolation: func(cwd, _, _ string) (CliIsolation, error) {
			return CliIsolation{Kind: "in-place", Cwd: cwd, SourceCwd: cwd, GitRoot: cwd}, nil
		},
		GitChanged:  func(string) []string { return nil },
		BuildPrompt: func(g, _, _, _ string) string { return g },
		ParseReport: func(string) *CliReport { return nil },
		DirOk:       func(string) bool { return true },
	})
	var ids int
	var idMu sync.Mutex
	rt := NewRuntime(RuntimeDeps{
		Store:     newMemStoreSafe(),
		Executors: map[string]Executor{"cli": ex},
		Now:       func() int64 { return 1_800_000_000_000 },
		SetTimer:  func(func(), int64) func() { return func() {} },
		NewID: func(p string) string {
			idMu.Lock()
			defer idMu.Unlock()
			ids++
			return fmt.Sprintf("%s_%d", p, ids)
		},
		Log: &nopLog{},
	})
	rt.Start()
	defer rt.Stop()

	id := cliTask(rt, 3)
	rt.Command(id, Command{Type: "runNow"})
	waitFor(t, func() bool { return f.sendCount() == 1 })
	f.emit(CliTabEvent{TabID: "tab_1", Type: "permission", ID: "p-opt", Summary: "Bash: git push origin main"})
	waitFor(t, func() bool { return rt.Get(id).Task.Status == StatusWaitingUser })

	opt := "allow_session"
	res := rt.Command(id, Command{Type: "decide", RequestID: sp("p-opt"), Approve: true, OptionID: &opt})
	if !res.OK {
		t.Fatalf("decide failed: %+v", res)
	}
	waitFor(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.optReplies) == 1
	})
	if got := f.optReplies[0]; got != "tab_1/p-opt/true/allow_session" {
		t.Fatalf("optReplies=%v", f.optReplies)
	}
	if len(f.replies) != 0 {
		t.Fatalf("expected ReplyPermissionOption instead of ReplyPermission, got %v", f.replies)
	}
	f.finish("[nomi-report]")
	waitFor(t, func() bool { return rt.Get(id).Task.Status == StatusAwaitingAccept })
}
