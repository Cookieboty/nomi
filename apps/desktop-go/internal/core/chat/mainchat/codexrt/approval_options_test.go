package codexrt

import (
	"context"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/clisdk/drivers"
	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type noopStdin struct{}

func (noopStdin) Writable() bool     { return true }
func (noopStdin) Write(string) bool  { return true }
func (noopStdin) End()               {}

type noopChild struct{}

func (c *noopChild) PID() int                      { return 1 }
func (c *noopChild) ExitCode() *int                { return nil }
func (c *noopChild) Killed() bool                  { return false }
func (c *noopChild) Stdin() clisdk.StdinLike       { return noopStdin{} }
func (c *noopChild) OnStdout(func(string))         {}
func (c *noopChild) OnStderr(func(string))         {}
func (c *noopChild) OnClose(func(*int, string))    {}
func (c *noopChild) OnError(func(error))           {}
func (c *noopChild) Kill(string) bool              { return true }

func TestCodexApprovalOptionsAndOptionIDForwarding(t *testing.T) {
	drv := drivers.NewAppServerDriver(drivers.AppServerDriverOptions{Child: &noopChild{}})
	tok := cr.AttemptToken{ConversationID: "c1", AttemptID: "a1", Generation: 1}
	w := &worker{
		sid:    "th-1",
		driver: drv,
		active: &turn{
			request:   cr.RuntimeRequest{Token: tok},
			started:   true,
			events:    make(chan cr.Event, 4),
			approvals: make(map[string]*util.Obj),
		},
	}
	r := &Runtime{
		config: Config{PermissionMode: "auto"},
		worker: w,
	}

	req := util.NewObj(
		"method", "mcpServer/elicitation/request",
		"serverName", "cua_repl",
		"summary", "Allow?",
		"options", []any{
			util.NewObj("id", "accept", "kind", "allow_once", "name", "Allow once"),
			util.NewObj("id", "accept_session", "kind", "allow_always", "name", "Allow for this session"),
			util.NewObj("id", "decline", "kind", "reject_once", "name", "Deny"),
		},
	)
	if fail := w.onPermissionLocked(util.NewObj("id", "p1", "request", req)); fail != "" {
		t.Fatalf("onPermissionLocked: %s", fail)
	}
	ev := <-w.active.events
	if len(ev.ApprovalInfo.Options) != 3 || ev.ApprovalInfo.Options[1].ID != "accept_session" {
		t.Fatalf("unexpected options: %+v", ev.ApprovalInfo.Options)
	}

	// Mismatched allow/kind must be rejected without consuming the approval
	if err := r.Approve(context.Background(), cr.ApprovalDecision{
		Token: tok, NativeSessionID: "th-1", ApprovalID: "p1", Allow: true, OptionID: "decline",
	}); err != cr.ErrStaleEvent {
		t.Fatalf("expected ErrStaleEvent for mismatched option kind, got %v", err)
	}

	// Unknown option must be rejected
	if err := r.Approve(context.Background(), cr.ApprovalDecision{
		Token: tok, NativeSessionID: "th-1", ApprovalID: "p1", Allow: true, OptionID: "bogus",
	}); err != cr.ErrStaleEvent {
		t.Fatalf("expected ErrStaleEvent for unknown option, got %v", err)
	}

	// Confirm the approval is still recorded after rejected attempts
	w.mu.Lock()
	_, stillPresent := w.active.approvals["p1"]
	w.mu.Unlock()
	if !stillPresent {
		t.Fatal("approval entry should remain after invalid optionId")
	}
}
