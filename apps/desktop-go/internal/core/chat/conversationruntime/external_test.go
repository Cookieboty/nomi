package conversationruntime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func handoffEntries(id, taskID string) []Entry {
	raw, _ := json.Marshal(map[string]string{"handoffTaskId": taskID})
	return []Entry{
		{ID: id, TurnID: "bg_turn_" + id, Role: "user", Origin: "user", Text: "scan the repo in background"},
		{ID: id + "__bg_task", TurnID: "bg_turn_" + id, Role: "assistant", Origin: "background-task", Text: "moved to background", Raw: raw},
	}
}

// 会话正忙（流式中）时拒绝预留；空闲时预留期间不能开始新一轮 / 编辑 / 回退 / 再次预留；
// 提交后两条条目落进账本（保留原始负载），之后的一轮按 delta 规则把它们交给底座，不当成已送达。
func TestExternalAppendIdleOnlyLeaseAndDeltaHandoff(t *testing.T) {
	claude := newFakeRuntime("claude")
	c := testSession(t, claude, nil)
	sendFake(t, c, "u1")
	if _, err := c.ReserveExternalAppend(); !errors.Is(err, ErrBusy) {
		t.Fatalf("running turn must refuse reservation, got %v", err)
	}
	claude.call(t, 0).complete(t, "reply one", Activity{Known: true})

	res, err := c.ReserveExternalAppend()
	expectErrIs(t, err, nil)
	if _, err := c.ReserveExternalAppend(); !errors.Is(err, ErrBusy) {
		t.Fatalf("second reservation must be refused, got %v", err)
	}
	if _, err := c.Start(t.Context(), Request{MessageID: "u_mid", TurnID: "t_mid", Text: "x"}); !errors.Is(err, ErrBusy) {
		t.Fatalf("turn must not start during reservation, got %v", err)
	}
	if err := c.Edit("u1", "edited"); !errors.Is(err, ErrBusy) {
		t.Fatalf("edit must not run during reservation, got %v", err)
	}
	if err := c.Rewind("u1", nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("rewind must not run during reservation, got %v", err)
	}
	if err := c.ResolveAbandon(nil); !errors.Is(err, ErrBusy) {
		t.Fatalf("resolve must not run during reservation, got %v", err)
	}
	before := c.State().Generation
	stored, err := res.Commit(handoffEntries("bg1", "task_1"))
	expectErrIs(t, err, nil)
	if len(stored) != 2 || stored[0].Revision != 1 || stored[1].Order != stored[0].Order+1 {
		t.Fatalf("unexpected stored entries %+v", stored)
	}
	if c.State().Generation != before {
		t.Fatal("append must not fence outstanding tokens")
	}
	res.Release() // idempotent after commit
	if _, err := res.Commit(handoffEntries("bg2", "task_2")); !errors.Is(err, ErrBusy) {
		t.Fatalf("commit after release must fail, got %v", err)
	}
	msgs := c.Messages()
	if len(msgs) != 4 || msgs[2].ID != "bg1" || msgs[3].ID != "bg1__bg_task" || string(msgs[3].Raw) != `{"handoffTaskId":"task_1"}` {
		t.Fatalf("ledger = %+v", msgs)
	}
	for _, b := range c.Bindings() {
		if _, ok := b.Coverage.Delivered["bg1"]; ok {
			t.Fatal("external entries must never be claimed as delivered")
		}
	}

	sendFake(t, c, "u2")
	next := claude.call(t, 1)
	ids := selectedIDs(next.request.Plan)
	if next.request.Plan.Strategy != StrategyDelta || len(ids) != 2 || ids[0] != "bg1" || ids[1] != "bg1__bg_task" {
		t.Fatalf("handoff entries must reach the runtime as unseen delta, got %v %v", next.request.Plan.Strategy, ids)
	}
	next.complete(t, "reply two", Activity{Known: true})
}

func TestExternalAppendRejectsInvalidBatchAtomically(t *testing.T) {
	claude := newFakeRuntime("claude")
	c := testSession(t, claude, []Entry{{ID: "h1", TurnID: "h", Role: "user", Text: "old"}})
	cases := map[string][]Entry{
		"duplicate existing": {{ID: "ok", TurnID: "t", Role: "user", Text: "a"}, {ID: "h1", TurnID: "t", Role: "assistant", Text: "b"}},
		"duplicate in batch": {{ID: "x", TurnID: "t", Role: "user", Text: "a"}, {ID: "x", TurnID: "t", Role: "assistant", Text: "b"}},
		"bad role":           {{ID: "y", TurnID: "t", Role: "system", Text: "a"}},
		"bad raw":            {{ID: "z", TurnID: "t", Role: "assistant", Text: "a", Raw: []byte(`[1]`)}},
		"attachments":        {{ID: "w", TurnID: "t", Role: "user", Text: "a", Attachments: []string{"img"}}},
		"empty turn":         {{ID: "v", Role: "user", Text: "a"}},
		"empty batch":        nil,
	}
	for name, batch := range cases {
		res, err := c.ReserveExternalAppend()
		expectErrIs(t, err, nil)
		if _, err := res.Commit(batch); err == nil {
			t.Fatalf("%s: expected rejection", name)
		}
		if n := len(c.Messages()); n != 1 {
			t.Fatalf("%s: partial batch leaked (%d entries)", name, n)
		}
	}
	// 失败后租约已经还回：会话照常可用
	sendFake(t, c, "u1")
}

type failingCommitter struct{ fail bool }

func (f *failingCommitter) Commit(Checkpoint) error {
	if f.fail {
		return errors.New("disk full")
	}
	return nil
}

func TestExternalAppendPersistFailureRollsBackAndHalts(t *testing.T) {
	claude := newFakeRuntime("claude")
	c := testSession(t, claude, []Entry{{ID: "h1", TurnID: "h", Role: "user", Text: "old"}})
	sink := &failingCommitter{}
	expectErrIs(t, c.AttachCommitter(sink), nil)
	res, err := c.ReserveExternalAppend()
	expectErrIs(t, err, nil)
	sink.fail = true
	if _, err := res.Commit(handoffEntries("bg1", "task_1")); err == nil {
		t.Fatal("expected persistence failure")
	}
	if n := len(c.Messages()); n != 1 {
		t.Fatalf("failed unit must roll back, have %d entries", n)
	}
	if _, err := c.ReserveExternalAppend(); err == nil {
		t.Fatal("halted session must refuse further appends")
	}
}

func TestActiveHandoffSnapshotAndCancelForHandoff(t *testing.T) {
	claude := newFakeRuntime("claude")
	c := testSession(t, claude, []Entry{
		{ID: "h1", TurnID: "th", Role: "user", Origin: "user", Text: "earlier question"},
		{ID: "h2", TurnID: "th", Role: "assistant", Origin: "claude", Text: "earlier answer"},
	})
	if snap := c.ActiveHandoffSnapshot(); snap.Active {
		t.Fatalf("idle session must not report active handoff: %+v", snap)
	}

	sendFake(t, c, "refactor auth module")
	r := claude.call(t, 0)
	if err := c.AcceptRuntimeEvent(Event{Token: r.request.Token, NativeSessionID: r.request.NativeSessionID, Kind: EventDelivered, Delivery: Delivery{PlanID: r.request.Plan.ID, NativeSessionID: r.request.NativeSessionID, Kind: DeliveredFull}}); err != nil {
		t.Fatal(err)
	}
	if err := c.AcceptRuntimeEvent(Event{Token: r.request.Token, NativeSessionID: r.request.NativeSessionID, Kind: EventTrace, Trace: &TraceEntry{ID: "tc1", Kind: "tool", Tool: "fs_read_text", Status: "completed", At: 10}}); err != nil {
		t.Fatal(err)
	}
	if err := c.AcceptRuntimeEvent(Event{Token: r.request.Token, NativeSessionID: r.request.NativeSessionID, Kind: EventStream, Text: "partial analysis"}); err != nil {
		t.Fatal(err)
	}

	snap := c.ActiveHandoffSnapshot()
	if !snap.Active || snap.UserGoal != "request refactor auth module" || snap.PartialContent != "partial analysis" {
		t.Fatalf("unexpected active snapshot: %+v", snap)
	}
	if !strings.Contains(snap.ProgressSummary, "fs_read_text(completed)") {
		t.Fatalf("expected tool progress in snapshot, got %q", snap.ProgressSummary)
	}
	if !strings.Contains(snap.HistoryContext, "user: earlier question") || !strings.Contains(snap.HistoryContext, "assistant: earlier answer") {
		t.Fatalf("expected history context in snapshot, got %q", snap.HistoryContext)
	}

	res, err := c.CancelForHandoff(context.Background(), "task_bg_1", "fallback moved")
	if err != nil || res.Kind != CancelStopped {
		t.Fatalf("CancelForHandoff failed: res=%+v err=%v", res, err)
	}
	msgs := c.Messages()
	last := msgs[len(msgs)-1]
	if last.Role != "assistant" || last.Text != "partial analysis" || last.Stopped || string(last.Raw) != `{"handoffTaskId":"task_bg_1"}` || len(last.Trace) != 1 {
		t.Fatalf("unexpected persisted handoff entry: %+v", last)
	}

	// Zero partial output falls back to fallbackReplyText so the task card always renders.
	sendFake(t, c, "second turn")
	_ = claude.call(t, 1)
	res2, err := c.CancelForHandoff(context.Background(), "task_bg_2", "moved to background")
	if err != nil || res2.Kind != CancelStopped {
		t.Fatalf("CancelForHandoff zero-output failed: res=%+v err=%v", res2, err)
	}
	msgs2 := c.Messages()
	last2 := msgs2[len(msgs2)-1]
	if last2.Role != "assistant" || last2.Text != "moved to background" || last2.Stopped || string(last2.Raw) != `{"handoffTaskId":"task_bg_2"}` {
		t.Fatalf("unexpected zero-output handoff entry: %+v", last2)
	}
}

func TestAgentReportWithheldUntilAuthorized(t *testing.T) {
	cli := newFakeRuntime("claude")
	c := testSession(t, cli, []Entry{
		{ID: "first", TurnID: "t1", Role: "user", Text: "ordinary history"},
		{ID: "delegate-report", TurnID: "bg_res_1", Role: "assistant", Origin: "background-task", Text: "private report"},
		{ID: "second", TurnID: "t2", Role: "user", Text: "later history"},
	})
	if _, err := c.Start(t.Context(), Request{MessageID: "u3", TurnID: "t3", Text: "next", WithholdAgentOutput: true}); err != nil {
		t.Fatal(err)
	}
	first := cli.call(t, 0)
	text := first.request.Payload()
	if strings.Contains(text, "private report") || !strings.Contains(text, "ordinary history") || !strings.Contains(text, "later history") {
		t.Fatalf("unexpected filtered payload %q", text)
	}
	first.complete(t, "reply", Activity{Known: true})
	sendFake(t, c, "u4")
	second := cli.call(t, 1)
	if !strings.Contains(second.request.Payload(), "private report") || strings.Contains(second.request.Plan.WithoutAgentOutput(), "private report") {
		t.Fatal("previously withheld report must remain available for authorized handoff")
	}
	second.complete(t, "reply", Activity{Known: true})
}
