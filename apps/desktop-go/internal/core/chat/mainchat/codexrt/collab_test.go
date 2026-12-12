package codexrt

import (
	"errors"
	"strings"
	"testing"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func newTestWorker(permissionMode string) (*worker, *turn) {
	t := &turn{
		finished: make(chan struct{}),
		started:  true,
		events:   make(chan cr.Event, 16),
		request: cr.RuntimeRequest{
			NativeSessionID: "th-1",
		},
	}
	w := &worker{
		permissionMode: permissionMode,
		closed:         make(chan struct{}),
		active:         t,
	}
	return w, t
}

func TestCollabSubagentAllowedInDefaultMode(t *testing.T) {
	for _, mode := range []string{"ask", "allow"} {
		t.Run(mode, func(t *testing.T) {
			w, turnState := newTestWorker(mode)
			w.inspectItem("started", util.NewObj("type", "collabAgentToolCall", "id", "call-1", "tool", "spawnAgent"))
			if w.isFailed() {
				t.Fatalf("collabAgentToolCall failed in mode %q: %s", mode, w.failure)
			}

			w.parsed(util.NewObj(
				"type", "agent",
				"id", "sub-1",
				"status", "running",
				"agentType", "explorer",
				"summary", "inspect codebase",
			))
			if w.isFailed() {
				t.Fatalf("parsed agent event failed in mode %q: %s", mode, w.failure)
			}

			select {
			case ev := <-turnState.events:
				if ev.Kind != cr.EventTrace || ev.Trace == nil {
					t.Fatalf("expected EventTrace with Trace, got %+v", ev)
				}
				if ev.Trace.Kind != "agent" || ev.Trace.Tool != "subagent" || ev.Trace.ID != "agent:sub-1" {
					t.Fatalf("unexpected trace entry: %+v", ev.Trace)
				}
				if ev.Trace.Summary != "explorer" || ev.Trace.Status != "running" || ev.Trace.Detail != "inspect codebase" {
					t.Fatalf("unexpected trace metadata: %+v", ev.Trace)
				}
			default:
				t.Fatalf("expected agent trace event queued in mode %q", mode)
			}
		})
	}
}

func TestCollabSubagentRejectedInDenyMode(t *testing.T) {
	w1, _ := newTestWorker("deny")
	w1.inspectItem("started", util.NewObj("type", "collabAgentToolCall", "id", "call-1"))
	if !w1.isFailed() || w1.failure != "unsupported native subagent/collab tool" {
		t.Fatalf("expected deny failure on collabAgentToolCall, got failed=%v detail=%q", w1.isFailed(), w1.failure)
	}

	w2, _ := newTestWorker("deny")
	w2.parsed(util.NewObj("type", "agent", "id", "sub-1", "status", "running"))
	if !w2.isFailed() || w2.failure != "unsupported native subagent/collab tool" {
		t.Fatalf("expected deny failure on agent event, got failed=%v detail=%q", w2.isFailed(), w2.failure)
	}
}

func TestFormatFailureDetailStripsANSI(t *testing.T) {
	rawStderr := "\x1b[2m2026-12-12T01:50:54.121552Z\x1b[0m \x1b[31mERROR\x1b[0m \x1b[2mcodex_app_server\x1b[0m\x1b[2m:\x1b[0m Codex is ignoring 1 unrecognized configuration setting."
	got := formatFailureDetail("app-server process exited", errors.New("exit code -1"), rawStderr, "fallback")
	if strings.Contains(got, "\x1b") {
		t.Fatalf("expected ANSI escape sequences stripped, got %q", got)
	}
	if !strings.Contains(got, "2026-12-12T01:50:54.121552Z ERROR codex_app_server: Codex is ignoring 1 unrecognized configuration setting.") {
		t.Fatalf("expected clean stderr text preserved, got %q", got)
	}
}
