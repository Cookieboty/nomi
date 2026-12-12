package conversationruntime

import "testing"

func TestSessionEventFailedPersistsPartialOutputAndTrace(t *testing.T) {
	f := newFakeRuntime("api")
	c := testSession(t, f, nil)

	sendFake(t, c, "u1")
	call := f.call(t, 0)

	// Deliberately omit call.deliver() — runtimes like codexrt/claudert only emit
	// EventDelivered upon good completion at turn end.
	thinkEv := call.event(EventStream)
	thinkEv.Thinking = "analyzing repository"
	thinkEv.ThinkingActive = true
	expectErrIs(t, call.emit(thinkEv), nil)

	toolEv := call.event(EventTrace)
	toolEv.Trace = &TraceEntry{
		ID:     "tool-1",
		Kind:   "tool",
		Tool:   "fs_read_text",
		Status: "completed",
		Detail: "README.md",
		At:     1000,
	}
	expectErrIs(t, call.emit(toolEv), nil)

	textEv := call.event(EventStream)
	textEv.Text = "Partial answer before drop."
	expectErrIs(t, call.emit(textEv), nil)

	failEv := call.event(EventFailed)
	failEv.Detail = "stream disconnected"
	expectErrIs(t, call.emit(failEv), ErrUnknownState)

	st := c.State()
	if st.Phase != PhaseUncertain {
		t.Fatalf("expected PhaseUncertain, got %s", st.Phase)
	}
	if st.Detail != "stream disconnected" {
		t.Fatalf("expected failure detail preserved, got %q", st.Detail)
	}

	msgs := c.Messages()
	if len(msgs) != 2 {
		t.Fatalf("expected user + partial assistant entries, got %d: %+v", len(msgs), msgs)
	}
	partial := msgs[1]
	if partial.Role != "assistant" || !partial.Stopped {
		t.Fatalf("expected stopped assistant entry, got %+v", partial)
	}
	if partial.Text != "Partial answer before drop." {
		t.Fatalf("expected partial text preserved, got %q", partial.Text)
	}
	if len(partial.Trace) < 2 {
		t.Fatalf("expected thinking + tool trace preserved, got %+v", partial.Trace)
	}

	// Verify restored checkpoint keeps the partial assistant entry and survives ResolveAbandon.
	cp := c.Checkpoint()
	reopened, err := RestoreCheckpoint(cp)
	expectErrIs(t, err, nil)
	reopenedMsgs := reopened.Messages()
	if len(reopenedMsgs) != 2 || reopenedMsgs[1].Text != "Partial answer before drop." || !reopenedMsgs[1].Stopped {
		t.Fatalf("reopened checkpoint lost partial assistant entry: %+v", reopenedMsgs)
	}

	expectErrIs(t, c.ResolveAbandon(&st.Generation), nil)
	afterMsgs := c.Messages()
	if len(afterMsgs) != 2 || afterMsgs[1].Text != "Partial answer before drop." {
		t.Fatalf("ResolveAbandon dropped partial assistant entry: %+v", afterMsgs)
	}
}

func TestSessionEventFailedWithNoOutputDoesNotAppendEmptyAssistant(t *testing.T) {
	f := newFakeRuntime("api")
	c := testSession(t, f, nil)

	sendFake(t, c, "u1")
	call := f.call(t, 0)

	failEv := call.event(EventFailed)
	failEv.Detail = "immediate connect error"
	expectErrIs(t, call.emit(failEv), ErrUnknownState)

	msgs := c.Messages()
	if len(msgs) != 1 || msgs[0].Role != "user" {
		t.Fatalf("expected only user entry when no output was streamed, got %+v", msgs)
	}
}
