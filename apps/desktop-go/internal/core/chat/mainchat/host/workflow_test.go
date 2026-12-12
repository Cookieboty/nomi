package host

import (
	"context"
	"errors"
	"testing"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
)

type workflowRuntime struct {
	cr.Runtime
	events []cr.Event
}

func (workflowRuntime) Recover(context.Context, cr.RecoveryRequest) cr.RecoveryResult {
	return cr.RecoveryResult{Kind: cr.RecoveryNew, NativeSessionID: "fresh"}
}

func (r workflowRuntime) Start(_ context.Context, req cr.RuntimeRequest, emit func(cr.Event) error) cr.SubmitResult {
	if req.NativeSessionID != "fresh" || req.Plan.Payload != "notes" || req.Token.ConversationID != "workflow" {
		return cr.SubmitResult{}
	}
	for _, e := range r.events {
		if err := emit(e); err != nil {
			break
		}
	}
	return cr.SubmitResult{Kind: cr.SubmitAccepted}
}

func TestWorkflowText(t *testing.T) {
	for _, tc := range []struct {
		name   string
		events []cr.Event
		want   string
	}{
		{"final only", []cr.Event{{Kind: cr.EventStream, Text: "draft"}, {Kind: cr.EventText, Text: "final"}, {Kind: cr.EventCompleted}}, "final"},
		{"approval", []cr.Event{{Kind: cr.EventApproval}}, ""},
		{"failed after partial", []cr.Event{{Kind: cr.EventText, Text: "partial"}, {Kind: cr.EventFailed}}, ""},
		{"empty", []cr.Event{{Kind: cr.EventCompleted}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			got, err := workflowText(ctx, cr.Target{Runtime: workflowRuntime{events: tc.events}}, "workflow", "notes")
			if got != tc.want || (err != nil) != (tc.want == "") || ctx.Err() != nil {
				t.Fatalf("got %q, err=%v", got, err)
			}
		})
	}
}

func TestWorkflowTextTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	_, err := workflowText(ctx, cr.Target{Runtime: workflowRuntime{}}, "workflow", "notes")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}
