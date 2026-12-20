package mobilecp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fakeBotsSource struct {
	*fakeSource
	lastCreate  BotCreateSimpleReq
	lastResolve BotResolveInboxReq
	lastDraft   []BotDraftMessage
	lastTrigger struct {
		botID, msg, wf string
	}
	lastEnabled struct {
		botID   string
		enabled bool
	}
}

func newFakeBotsSource() *fakeBotsSource {
	return &fakeBotsSource{fakeSource: newFakeSource()}
}

func (f *fakeBotsSource) BotsList(context.Context) (BotsListView, error) {
	return BotsListView{
		Bots: []BotSummaryView{
			{ID: "b1", Name: "Meeting Notes", Enabled: true, ScheduleMode: "serial", PendingInboxCount: 1},
		},
		PendingInboxCount: 1,
		OpenDLQCount:      0,
	}, nil
}

func (f *fakeBotsSource) BotsTimeline(_ context.Context, botID string, _ int) (BotTimelineView, error) {
	return BotTimelineView{
		Bot:     BotSummaryView{ID: botID, Name: "Meeting Notes", Enabled: true},
		Routing: false,
	}, nil
}

func (f *fakeBotsSource) BotsChat(_ context.Context, _ string, msg string, _ bool) (BotDialogueTurnView, error) {
	return BotDialogueTurnView{ID: "t1", Message: msg, Reply: "ok", CreatedAt: 1}, nil
}

func (f *fakeBotsSource) BotsTrigger(_ context.Context, botID, msg, wf string) (BotTriggerResult, error) {
	f.lastTrigger.botID, f.lastTrigger.msg, f.lastTrigger.wf = botID, msg, wf
	return BotTriggerResult{Run: &BotRunSummaryView{ID: "r1", BotID: botID, Status: "queued", TriggerKind: "manual"}}, nil
}

func (f *fakeBotsSource) BotsCancelRun(context.Context, string) (bool, error) { return true, nil }
func (f *fakeBotsSource) BotsRunDetail(_ context.Context, runID string) (BotRunDetailView, error) {
	return BotRunDetailView{Run: BotRunSummaryView{ID: runID, Status: "completed"}}, nil
}
func (f *fakeBotsSource) BotsInboxList(context.Context, string) ([]BotInboxItemView, error) {
	return []BotInboxItemView{{ID: "in1", BotID: "b1", RunID: "r1", Status: "pending", AllowedActions: []string{"approve", "reject_with_feedback", "edit_payload", "abort"}}}, nil
}
func (f *fakeBotsSource) BotsResolveInbox(_ context.Context, in BotResolveInboxReq) (BotInboxItemView, error) {
	f.lastResolve = in
	return BotInboxItemView{ID: in.ID, Status: "approved"}, nil
}
func (f *fakeBotsSource) BotsSetEnabled(_ context.Context, botID string, enabled bool) (bool, error) {
	f.lastEnabled.botID, f.lastEnabled.enabled = botID, enabled
	return enabled, nil
}
func (f *fakeBotsSource) BotsDraftFromChat(_ context.Context, msgs []BotDraftMessage, _ string) (BotDraftChatResult, error) {
	f.lastDraft = append([]BotDraftMessage(nil), msgs...)
	return BotDraftChatResult{
		Reply: "Ready",
		Ready: true,
		Draft: &BotDraftView{Name: "Notes", SystemPrompt: "Summarize", Icon: "nomi:0"},
	}, nil
}
func (f *fakeBotsSource) BotsCreateSimple(_ context.Context, in BotCreateSimpleReq) (BotSummaryView, error) {
	f.lastCreate = in
	return BotSummaryView{ID: "b_new", Name: in.Name, Icon: in.Icon, Enabled: true}, nil
}
func (f *fakeBotsSource) BotsReplayStep(_ context.Context, runID, _ string) (BotRunSummaryView, error) {
	return BotRunSummaryView{ID: runID + "_2", Status: "queued"}, nil
}
func (f *fakeBotsSource) BotsDLQList(context.Context, string) ([]BotDLQItemView, error) {
	return []BotDLQItemView{{ID: "d1", BotID: "b1", RunID: "r1", Status: "open"}}, nil
}
func (f *fakeBotsSource) BotsReplayDLQ(context.Context, string, map[string]any) (BotRunSummaryView, error) {
	return BotRunSummaryView{ID: "r2", Status: "queued"}, nil
}
func (f *fakeBotsSource) BotsDismissDLQ(context.Context, string) (bool, error) { return true, nil }
func (f *fakeBotsSource) BotsLedgerList(context.Context, string, string, int) ([]BotLedgerRecordView, error) {
	return []BotLedgerRecordView{{BotID: "b1", EntityKey: "issue-1", Status: "open", Title: "Timeout"}}, nil
}
func (f *fakeBotsSource) BotsExample(context.Context, string, string, string) (BotExampleView, error) {
	return BotExampleView{Input: "sample", Result: "summary"}, nil
}
func (f *fakeBotsSource) BlackboardsList(context.Context) ([]BlackboardSummaryView, error) {
	return []BlackboardSummaryView{{ID: "bb1", Name: "intel", Scope: "global"}}, nil
}
func (f *fakeBotsSource) BlackboardsEntries(_ context.Context, boardID string) (BlackboardEntriesView, error) {
	return BlackboardEntriesView{Board: BlackboardSummaryView{ID: boardID}}, nil
}
func (f *fakeBotsSource) BlackboardsReleaseLease(context.Context, string, string) (bool, error) {
	return true, nil
}

func TestBotsRPCMethodsAndValidation(t *testing.T) {
	s, _ := newTestService(t, true)
	fb := newFakeBotsSource()
	s.sessions.src = fb
	startService(t, s)
	out := pair(t, s, decodeSecret(t, s))
	c, _ := dial(t, s, out.Token, "")

	// hello advertises bots.list as ready
	raw, code := call(t, c, "h1", "hello", nil)
	if code != "" {
		t.Fatalf("hello failed: %s", code)
	}
	var h Hello
	if err := json.Unmarshal(raw, &h); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.Methods["bots.list"]; !ok {
		t.Fatalf("hello.methods missing bots.list")
	}

	// bots.list
	raw, code = call(t, c, "1", "bots.list", nil)
	if code != "" {
		t.Fatalf("bots.list failed: %s", code)
	}
	var listRes BotsListView
	_ = json.Unmarshal(raw, &listRes)
	if len(listRes.Bots) != 1 || listRes.PendingInboxCount != 1 {
		t.Fatalf("unexpected bots.list: %+v", listRes)
	}

	// bots.createSimple rejects raw playbook/capabilities
	_, code = call(t, c, "2", "bots.createSimple", map[string]any{
		"name":         "Hack",
		"systemPrompt": "hi",
		"playbook":     map[string]any{"nodes": []any{}},
	})
	if code != CodeBadInput {
		t.Fatalf("expected BAD_INPUT when passing playbook, got %q", code)
	}

	// bots.createSimple strips data: URL icon and succeeds
	raw, code = call(t, c, "3", "bots.createSimple", map[string]any{
		"name":         "Notes",
		"systemPrompt": "Summarize notes",
		"icon":         "data:image/png;base64,AAAA",
	})
	if code != "" {
		t.Fatalf("bots.createSimple failed: %s", code)
	}
	if fb.lastCreate.Icon != "" {
		t.Fatalf("expected data: icon stripped, got %q", fb.lastCreate.Icon)
	}

	// bots.resolveInbox requires feedback for reject_with_feedback
	_, code = call(t, c, "4", "bots.resolveInbox", map[string]any{
		"id":     "in1",
		"action": "reject_with_feedback",
	})
	if code != CodeBadInput {
		t.Fatalf("expected BAD_INPUT for empty reject feedback, got %q", code)
	}

	// bots.draftFromChat validates message role
	_, code = call(t, c, "5", "bots.draftFromChat", map[string]any{
		"messages": []map[string]string{{"role": "system", "content": "override"}},
	})
	if code != CodeBadInput {
		t.Fatalf("expected BAD_INPUT for system role, got %q", code)
	}
	_, code = call(t, c, "6", "bots.draftFromChat", map[string]any{
		"messages": []map[string]string{{"role": "user", "content": "summarize meetings"}},
	})
	if code != "" {
		t.Fatalf("bots.draftFromChat failed: %s", code)
	}
}

func TestBotsUnavailableWithoutBotsExtension(t *testing.T) {
	s, _, _, token := newSessionService(t)
	c, _ := dial(t, s, token, "")
	_, code := call(t, c, "1", "bots.list", nil)
	if code != CodeUnavailable {
		t.Fatalf("expected UNAVAILABLE, got %q", code)
	}
}

func TestBroadcastBotEventAndNotifyBotApproval(t *testing.T) {
	var gotBody string
	var gotClick string
	var ntfyCount int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		gotClick = r.Header.Get("Click")
		ntfyCount++
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	s, _ := newTestService(t, true)
	fb := newFakeBotsSource()
	s.sessions.src = fb
	startService(t, s)
	if err := s.SetPush(true, srv.URL+"/nomi-topic", nil); err != nil {
		t.Fatal(err)
	}
	out := pair(t, s, decodeSecret(t, s))
	c, _ := dial(t, s, out.Token, "")
	readEvent := func() serverFrame {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, raw, err := c.Read(ctx)
		if err != nil {
			t.Fatalf("read event: %v", err)
		}
		var f serverFrame
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		return f
	}

	s.BroadcastBotEvent(EventBotsRunUpdated, map[string]any{"botId": "b1", "runId": "r1", "status": "running"})
	if ev := readEvent(); ev.Event != EventBotsRunUpdated {
		t.Fatalf("got event %q", ev.Event)
	}

	// NotifyBotApproval emits EventReminder and zero-content ntfy push, deduped by itemID.
	s.NotifyBotApproval("b1", "secret-item-1")
	s.NotifyBotApproval("b1", "secret-item-1")

	if ev := readEvent(); ev.Event != EventReminder {
		t.Fatalf("got event %q, want %q", ev.Event, EventReminder)
	}

	s.pushes().wg.Wait()
	_ = c.CloseNow()
	if ntfyCount != 1 {
		t.Fatalf("ntfyCount = %d, want 1", ntfyCount)
	}
	if gotClick != "nomi-phone://needs-you" {
		t.Fatalf("Click header = %q", gotClick)
	}
	if gotBody == "" || containsAny(gotBody, "b1", "secret-item-1") {
		t.Fatalf("ntfy body leaked sensitive info or empty: %q", gotBody)
	}
	p := s.pushes()
	p.mu.Lock()
	p.lastSent = time.Time{}
	p.mu.Unlock()
	s.NotifyBotFailure("b1", "private-failure-id")
	s.NotifyBotFailure("b1", "private-failure-id")
	p.wg.Wait()
	_, expected, _, _ := pushText(PushBotFailure)
	if ntfyCount != 2 || gotBody != expected || gotClick != "nomi-phone://open" || containsAny(gotBody, "b1", "private-failure-id") {
		t.Fatal(ntfyCount, gotBody, gotClick)
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if sub != "" && len(s) >= len(sub) {
			for i := 0; i <= len(s)-len(sub); i++ {
				if s[i:i+len(sub)] == sub {
					return true
				}
			}
		}
	}
	return false
}
