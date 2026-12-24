package mainchat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	cr "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/conversationruntime"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
)

// hangRuntime accepts a turn and never finishes it (the conversation stays busy).
type hangRuntime struct{}

func (hangRuntime) Capabilities() cr.Capabilities {
	return cr.Capabilities{PermissionModes: []string{"ask"}, Budget: 4096}
}
func (hangRuntime) Recover(context.Context, cr.RecoveryRequest) cr.RecoveryResult {
	return cr.RecoveryResult{Kind: cr.RecoveryNew, NativeSessionID: "native_1"}
}
func (hangRuntime) Start(context.Context, cr.RuntimeRequest, func(cr.Event) error) cr.SubmitResult {
	return cr.SubmitResult{Kind: cr.SubmitAccepted}
}
func (hangRuntime) Cancel(context.Context, cr.AttemptToken) cr.CancelResult { return cr.CancelResult{} }

type cancelableHangRuntime struct{ hangRuntime }

func (cancelableHangRuntime) Capabilities() cr.Capabilities {
	return cr.Capabilities{Cancel: true, PermissionModes: []string{"ask"}, Budget: 4096}
}
func (cancelableHangRuntime) Cancel(context.Context, cr.AttemptToken) cr.CancelResult {
	return cr.CancelResult{Kind: cr.CancelStopped, Work: cr.Activity{Known: true}}
}
func (hangRuntime) Approve(context.Context, cr.ApprovalDecision) error { return nil }

func newHandoffRegistry(t *testing.T, id string) (*Registry, *convstore.Store) {
	t.Helper()
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	s := convstore.New(t.TempDir())
	if _, err := s.Put(json.RawMessage(`{"id":"`+id+`","backend":"nomi","name":"New Chat"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	r := New(s, nil)
	t.Cleanup(r.Close)
	r.Register("claude", func(string) (cr.Target, error) {
		return cr.Target{
			Runtime:  hangRuntime{},
			Identity: cr.NativeIdentity{DriverID: "claude", Transport: "fake", DriverVersion: "1", ResumeProtocol: "none", Executable: "claude", Source: "local", ConfigDir: "/tmp/cfg", Cwd: "/tmp/ws", ConfigGen: 1},
			Env:      cr.CompatibilityKey{PermissionMode: "ask"},
		}, nil
	})
	if err := r.Adopt(id, "claude", true); err != nil {
		t.Fatal(err)
	}
	return r, s
}

func projected(t *testing.T, s *convstore.Store, id string) []map[string]any {
	t.Helper()
	raw, err := s.Messages(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]map[string]any, 0, len(raw))
	for _, m := range raw {
		var obj map[string]any
		if err := json.Unmarshal(m, &obj); err != nil {
			t.Fatal(err)
		}
		out = append(out, obj)
	}
	return out
}

func TestRecordHandoffWritesProjectedTaskCardAndIsIdempotent(t *testing.T) {
	r, s := newHandoffRegistry(t, "c-bg")
	if !r.IsManaged("c-bg") || r.IsManaged("c-missing") {
		t.Fatal("IsManaged must follow the managed authority")
	}
	calls := 0
	create := func() (string, error) { calls++; return "task_42", nil }
	rec := HandoffRecord{MessageID: "m_1", UserGoal: "scan all TODOs", ReplyText: "moved to background"}
	taskID, created, err := r.RecordHandoff("c-bg", rec, create)
	if err != nil || taskID != "task_42" || !created || calls != 1 {
		t.Fatalf("record = %q %v %v (calls %d)", taskID, created, err, calls)
	}
	msgs := projected(t, s, "c-bg")
	if len(msgs) != 2 {
		t.Fatalf("projection = %+v", msgs)
	}
	if msgs[0]["id"] != "m_1" || msgs[0]["role"] != "user" || msgs[0]["content"] != "scan all TODOs" {
		t.Fatalf("user entry = %+v", msgs[0])
	}
	if msgs[1]["id"] != HandoffReplyID("m_1") || msgs[1]["role"] != "assistant" || msgs[1]["handoffTaskId"] != "task_42" || msgs[1]["content"] != "moved to background" {
		t.Fatalf("reply entry must keep handoffTaskId for the task card: %+v", msgs[1])
	}

	// 同一 messageId 重试：返回已记录的任务，不再建
	again, created, err := r.RecordHandoff("c-bg", rec, create)
	if err != nil || again != "task_42" || created || calls != 1 {
		t.Fatalf("retry = %q %v %v (calls %d)", again, created, err, calls)
	}
	if n := len(projected(t, s, "c-bg")); n != 2 {
		t.Fatalf("retry duplicated entries: %d", n)
	}
	// 同一 id 换了内容：冲突，不建任务
	if _, _, err := r.RecordHandoff("c-bg", HandoffRecord{MessageID: "m_1", UserGoal: "other", ReplyText: "x"}, create); !errors.Is(err, ErrHandoffConflict) || calls != 1 {
		t.Fatalf("conflict = %v (calls %d)", err, calls)
	}
	// 记录之后会话照常空闲，可以继续发
	st, err := r.State("c-bg")
	if err != nil || st.Phase != cr.PhaseIdle {
		t.Fatalf("state after record = %+v %v", st.Phase, err)
	}
}

func TestRecordHandoffRefusesBusyConversationBeforeCreatingTask(t *testing.T) {
	r, s := newHandoffRegistry(t, "c-busy")
	st, err := r.State("c-busy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Send(context.Background(), "c-busy", cr.Request{MessageID: "u1", TurnID: "t1", Text: "long job"}, st.Generation); err != nil {
		t.Fatal(err)
	}
	calls := 0
	_, created, err := r.RecordHandoff("c-busy", HandoffRecord{MessageID: "m_busy", UserGoal: "bg", ReplyText: "r"}, func() (string, error) {
		calls++
		return "task_x", nil
	})
	if !errors.Is(err, cr.ErrBusy) || created || calls != 0 {
		t.Fatalf("busy conversation must be refused before create: %v created=%v calls=%d", err, created, calls)
	}
	for _, m := range projected(t, s, "c-busy") {
		if m["id"] == "m_busy" {
			t.Fatal("busy refusal must not write entries")
		}
	}
}

func TestRecordHandoffCreateFailureWritesNothing(t *testing.T) {
	r, s := newHandoffRegistry(t, "c-fail")
	boom := errors.New("task storage failed")
	_, created, err := r.RecordHandoff("c-fail", HandoffRecord{MessageID: "m_f", UserGoal: "bg", ReplyText: "r"}, func() (string, error) {
		return "", boom
	})
	if !errors.Is(err, boom) || created {
		t.Fatalf("create error must pass through unchanged: %v created=%v", err, created)
	}
	if n := len(projected(t, s, "c-fail")); n != 0 {
		t.Fatalf("failed create must not write entries: %d", n)
	}
	// 预留已还回：之后同一 id 可以重试成功
	if id, _, err := r.RecordHandoff("c-fail", HandoffRecord{MessageID: "m_f", UserGoal: "bg", ReplyText: "r"}, func() (string, error) { return "task_ok", nil }); err != nil || id != "task_ok" {
		t.Fatalf("retry after create failure = %q %v", id, err)
	}
}

func TestRecordBackgroundResultPersistsAndIsIdempotent(t *testing.T) {
	r, s := newHandoffRegistry(t, "c-res")
	var cbCalled bool
	inTok := int64(1863537)
	outTok := int64(19831)
	cost := 0.2539601
	rec := BackgroundResultRecord{
		EntryID:        "delegate-t1-a1",
		TaskID:         "t1",
		Content:        "**后台的 Nomi** 完成了委派任务。\n\n结果总结",
		Timestamp:      12345,
		RuntimeBackend: "nomi",
		Model:          "provider/deepseek-v4.1-flash",
		ResponseModel:  "deepseek-v4.1-flash-real",
		DurationMs:     123456,
		Usage: &cr.TurnUsage{
			InputTokens:  &inTok,
			OutputTokens: &outTok,
			CostUsd:      &cost,
		},
	}
	handled, committedNow, err := r.RecordBackgroundResult("c-res", rec, func() { cbCalled = true })
	if err != nil || !handled || !committedNow || cbCalled {
		t.Fatalf("first commit = handled:%v now:%v cb:%v err:%v", handled, committedNow, cbCalled, err)
	}
	msgs := projected(t, s, "c-res")
	if len(msgs) != 1 || msgs[0]["id"] != "delegate-t1-a1" || msgs[0]["content"] != rec.Content || msgs[0]["handoffResultTaskId"] != "t1" {
		t.Fatalf("unexpected projected messages: %+v", msgs)
	}
	if msgs[0]["origin"] != "background" || msgs[0]["runtimeBackend"] != "nomi" ||
		msgs[0]["modelId"] != "provider/deepseek-v4.1-flash" ||
		msgs[0]["responseModel"] != "deepseek-v4.1-flash-real" ||
		msgs[0]["durationMs"] != float64(123456) {
		t.Fatalf("expected background result metadata in projection, got %+v", msgs[0])
	}
	usageMap, ok := msgs[0]["usage"].(map[string]any)
	if !ok || usageMap["inputTokens"] != float64(inTok) || usageMap["outputTokens"] != float64(outTok) || usageMap["costUsd"] != cost {
		t.Fatalf("expected usage in projection, got %+v", msgs[0]["usage"])
	}
	if _, hasHidden := msgs[0]["hidden"]; hasHidden {
		t.Fatalf("expected visible message when no delegate card exists: %+v", msgs[0])
	}
	// Verify underlying ledger Entry.Origin remains "background-task" for planner isolation.
	a, err := r.get("c-res")
	if err != nil {
		t.Fatalf("get actor failed: %v", err)
	}
	entries := a.session.Messages()
	if len(entries) != 1 || entries[0].Origin != handoffOrigin || entries[0].TurnID != "bg_res_delegate-t1-a1" {
		t.Fatalf("expected ledger origin=%q and bg_res_ turnId, got %+v", handoffOrigin, entries)
	}
	// CLI backend (e.g. claude) also preserves its own runtimeBackend.
	cliRec := BackgroundResultRecord{
		EntryID:        "delegate-t2-a1",
		TaskID:         "t2",
		Content:        "Claude 完成",
		Timestamp:      12346,
		RuntimeBackend: "claude",
		Model:          "anthropic/claude-sonnet-4",
	}
	if handled, now, err := r.RecordBackgroundResult("c-res", cliRec, nil); err != nil || !handled || !now {
		t.Fatalf("cli commit = handled:%v now:%v err:%v", handled, now, err)
	}
	msgs2 := projected(t, s, "c-res")
	if len(msgs2) != 2 || msgs2[1]["runtimeBackend"] != "claude" || msgs2[1]["modelId"] != "anthropic/claude-sonnet-4" {
		t.Fatalf("unexpected cli projected message: %+v", msgs2)
	}
	metaRaw, ok, err := s.ConversationMeta("c-res")
	if err != nil || !ok {
		t.Fatalf("read meta failed: ok=%v err=%v", ok, err)
	}
	var meta map[string]any
	if err := json.Unmarshal(metaRaw, &meta); err != nil {
		t.Fatalf("unmarshal meta failed: %v", err)
	}
	if got, ok := parseMetaInt64(meta["unreadAt"]); !ok || got != 12345 {
		t.Fatalf("expected unreadAt=12345 after visible background result, got %+v", meta["unreadAt"])
	}
	if got, ok := parseMetaInt64(meta["updatedAt"]); !ok || got < 12345 {
		t.Fatalf("expected updatedAt>=12345 after background result, got %+v", meta["updatedAt"])
	}
	// 幂等重复写入不产生第二条消息
	handled, committedNow, err = r.RecordBackgroundResult("c-res", rec, nil)
	if err != nil || !handled || !committedNow {
		t.Fatalf("idempotent retry = handled:%v now:%v err:%v", handled, committedNow, err)
	}
	if n := len(projected(t, s, "c-res")); n != 2 {
		t.Fatalf("expected two messages after retry, got %d", n)
	}
}

func TestRecordBackgroundResultQueuesWhileBusyAndFlushesOnIdle(t *testing.T) {
	if !convstore.ManagedSupported() {
		t.Skip("managed durability gate")
	}
	s := convstore.New(t.TempDir())
	if _, err := s.Put(json.RawMessage(`{"id":"c-res-busy","backend":"nomi","name":"New Chat"}`), nil, nil); err != nil {
		t.Fatal(err)
	}
	r := New(s, nil)
	t.Cleanup(r.Close)
	r.Register("claude", func(string) (cr.Target, error) {
		return cr.Target{
			Runtime:  cancelableHangRuntime{},
			Identity: cr.NativeIdentity{DriverID: "claude", Transport: "fake", DriverVersion: "1", ResumeProtocol: "none", Executable: "claude", Source: "local", ConfigDir: "/tmp/cfg", Cwd: "/tmp/ws", ConfigGen: 1},
			Env:      cr.CompatibilityKey{PermissionMode: "ask"},
		}, nil
	})
	if err := r.Adopt("c-res-busy", "claude", true); err != nil {
		t.Fatal(err)
	}
	st, err := r.State("c-res-busy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Send(context.Background(), "c-res-busy", cr.Request{MessageID: "u1", TurnID: "t1", Text: "working"}, st.Generation); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	rec := BackgroundResultRecord{
		EntryID:   "delegate-t2-a1",
		TaskID:    "t2",
		Content:   "延迟回写结果",
		Timestamp: 23456,
	}
	handled, committedNow, err := r.RecordBackgroundResult("c-res-busy", rec, func() { close(done) })
	if err != nil || !handled || committedNow {
		t.Fatalf("expected queued while busy: handled:%v now:%v err:%v", handled, committedNow, err)
	}
	if n := len(projected(t, s, "c-res-busy")); n != 0 {
		// 用户消息已在账本中，但结果消息尚不应出现
		for _, m := range projected(t, s, "c-res-busy") {
			if m["id"] == "delegate-t2-a1" {
				t.Fatalf("result must not commit while busy: %+v", m)
			}
		}
	}
	if _, err := r.Cancel(context.Background(), "c-res-busy"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for pending external flush after idle")
	}
	found := false
	for _, m := range projected(t, s, "c-res-busy") {
		if m["id"] == "delegate-t2-a1" && m["content"] == "延迟回写结果" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected flushed background result in ledger, got %+v", projected(t, s, "c-res-busy"))
	}
}

type reportRuntime struct {
	hangRuntime
	payload string
	steered []string
}

func (rt *reportRuntime) Capabilities() cr.Capabilities {
	caps := rt.hangRuntime.Capabilities()
	caps.Steer = true
	return caps
}
func (rt *reportRuntime) Start(_ context.Context, q cr.RuntimeRequest, _ func(cr.Event) error) cr.SubmitResult {
	rt.payload = q.Payload()
	return cr.SubmitResult{Kind: cr.SubmitAccepted}
}
func (rt *reportRuntime) Steer(_ context.Context, _ cr.AttemptToken, text string) (bool, error) {
	rt.steered = append(rt.steered, text)
	return true, nil
}

func TestLocalOnlyBlocksNativeReportButNotUserSteer(t *testing.T) {
	const id = "c-local"
	r, _ := newHandoffRegistry(t, id)
	rt := &reportRuntime{}
	r.Register("claude", func(string) (cr.Target, error) {
		return cr.Target{
			Runtime:  rt,
			Identity: cr.NativeIdentity{DriverID: "claude", Transport: "fake", DriverVersion: "1", ResumeProtocol: "none", Executable: "claude", Source: "local", ConfigDir: "/tmp/cfg", Cwd: "/tmp/ws", ConfigGen: 1},
			Env:      cr.CompatibilityKey{PermissionMode: "ask"},
		}, nil
	})
	if err := r.Release(id); err != nil {
		t.Fatal(err)
	}
	r.SetLocalOnly(func() bool { return true })
	if _, committed, err := r.RecordBackgroundResult(id, BackgroundResultRecord{EntryID: "delegate-t-a", TaskID: "t", Content: "private report"}, nil); err != nil || !committed {
		t.Fatal("append", err)
	}
	st, err := r.State(id)
	if err != nil {
		t.Fatal(err)
	}
	token, err := r.Send(t.Context(), id, cr.Request{MessageID: "u1", TurnID: "t1", Text: "hello"}, st.Generation)
	if err != nil || strings.Contains(rt.payload, "private report") || !strings.Contains(rt.payload, "hello") {
		t.Fatalf("send: %v payload=%q", err, rt.payload)
	}
	if ok, err := r.SteerWithOptions(t.Context(), id, token, "private report", cr.SteerOptions{Silent: true}); ok || !errors.Is(err, cr.ErrPermission) {
		t.Fatalf("silent: %v %v", ok, err)
	}
	if ok, err := r.Steer(t.Context(), id, token, "user text"); !ok || err != nil || len(rt.steered) != 1 || rt.steered[0] != "user text" {
		t.Fatalf("user steer: %v %v %v", ok, err, rt.steered)
	}
}
