package claudert

import (
	"os"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/cliplugins/claude"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

func TestClaudeRetryStatusAndRecovery(t *testing.T) {
	w := worker{active: &turn{events: make(chan cr.Event, 8)}}
	parse := claude.NewParser()
	for _, line := range []string{
		`{"type":"system","subtype":"api_retry","attempt":2,"max_retries":4,"error":"503 Busy"}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}}`,
	} {
		for _, e := range parse(line) {
			w.parsed(e)
		}
	}
	for _, want := range []cr.RuntimeStatus{{Kind: "retry", Text: "503 Busy"}, {Kind: "clear"}} {
		select {
		case e := <-w.active.events:
			if e.Kind != cr.EventMeta || e.Status == nil || *e.Status != want {
				t.Fatalf("want %+v, got %+v", want, e.Status)
			}
		default:
			t.Fatalf("missing %+v", want)
		}
	}
}
func TestClaudeEffortReplacementAndRollback(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	effort := "medium"
	f := New(func(string) (Config, error) {
		return Config{Executable: exe, Cwd: dir, ConfigDir: dir, Source: "local", LaunchSig: "local", Effort: effort}, nil
	})
	defer f.Release("review")
	first, err := f.Target("review")
	if err != nil {
		t.Fatal(err)
	}
	old := first.Runtime.(*Runtime)
	effort = "high"
	for _, ok := range []bool{false, true} {
		finish := f.Begin("review")
		x, err := f.Target("review")
		if err != nil {
			t.Fatal(err)
		}
		candidate := x.Runtime.(*Runtime)
		if candidate.config.Effort != effort || old.closed {
			t.Fatal("wrong launch effort or premature close")
		}
		finish(ok)
		if old.closed != ok || candidate.closed == ok {
			t.Fatalf("wrong owner after commit=%v", ok)
		}
	}
}
func TestClaudeKeepWarm(t *testing.T) {
	r := &Runtime{worker: &worker{completed: true, completedAt: time.Now()}}
	if !r.RequiresWarmProcess() {
		t.Fatal("cold resume unproven")
	}
	r.worker.completedAt = time.Now().Add(-(maxWarmIdleTTL + time.Minute))
	if r.RequiresWarmProcess() {
		t.Fatal("expired idle process must be reclaimable")
	}
	r.worker.completedAt = time.Now()
	r.worker.stopped = true
	if r.RequiresWarmProcess() {
		t.Fatal("stopped process pinned")
	}
}
