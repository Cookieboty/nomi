package botrt

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp/hostadapter"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestBotWorkSurvivesDecisionAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "work.db")
	store, err := bots.NewStore(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()
	b, err := store.UpsertBot(bots.BotSpec{ID: "b", Name: "Daily", Enabled: true, Capabilities: bots.CapabilityGrant{AllowedTools: []string{"reminder_create"}}, Playbook: bots.PlaybookDAG{Nodes: []bots.DAGNode{{ID: "start", Type: bots.NodeTrigger}, {ID: "n_reply", Type: bots.NodeLLM, Config: map[string]any{"prompt": "organize"}}}, Edges: []bots.DAGEdge{{ID: "e", Source: "start", Target: "n_reply"}}}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.CreateRun(bots.BotRun{ID: "r", BotID: b.ID, TriggerKind: "manual", Status: bots.RunQueued})
	if err != nil {
		t.Fatal(err)
	}
	actions := 0
	runner := func(ctx context.Context, r bots.LLMRequest) (bots.LLMResponse, error) {
		state, err := store.LoadProgress(r.RunID, r.NodeID)
		if err != nil {
			t.Fatal(err)
		}
		call, cancel := context.WithCancel(ctx)
		defer cancel()
		if !r.InteractiveReply {
			t.Error("manual reply needs workflow tools")
		}
		w := &botWork{store: store, run: r.RunID, node: r.NodeID, cancel: cancel, state: state}
		if err = w.prepare(bots.StepDecision(ctx)); err != nil {
			return bots.LLMResponse{}, err
		}
		defs := w.bind([]tools.Definition{{Name: "reminder_create", Execute: func(context.Context, any, tools.ExecContext) (any, error) {
			actions++
			return u.NewObj("ok", true), nil
		}}})
		if _, err = defs[1].Execute(call, u.NewObj("steps", []any{"record", "choose"}, "completed", float64(1)), tools.ExecContext{}); err != nil {
			t.Fatal(err)
		}
		if _, err = defs[0].Execute(call, u.NewObj("text", "sample"), tools.ExecContext{}); err != nil {
			t.Fatal(err)
		}
		result, err := defs[2].Execute(call, u.NewObj("question", "Proceed with option A?"), tools.ExecContext{})
		if err != nil {
			return bots.LLMResponse{}, err
		}
		if !strings.Contains(u.Stringify(result), "option B") {
			t.Fatal(result)
		}
		return bots.LLMResponse{Output: "finished"}, nil
	}
	engine := bots.NewEngine(bots.EngineDeps{Store: store, LLM: runner})
	r, err := engine.Execute(context.Background(), b, run)
	if err != nil || r.Status != bots.RunWaitingApproval {
		t.Fatal(r.Status, err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = bots.NewStore(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	items, err := store.ListInbox(b.ID, bots.HITLPending)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
	view := hostadapter.ToBotInboxItemView(items[0], b.Name)
	if view.TargetAction != "bot.decision" || !strings.Contains(view.Summary, "option A") {
		t.Fatal(view)
	}
	engine = bots.NewEngine(bots.EngineDeps{Store: store, LLM: runner})
	r, err = engine.ResolveHITL(context.Background(), items[0].ID, bots.HITLResolution{Action: bots.HITLActionRejectWithFeedback, Feedback: "option B"})
	if err != nil || r.Status != bots.RunCompleted || actions != 1 {
		t.Fatal(r.Status, err, actions)
	}
	if _, err = engine.ResolveHITL(context.Background(), items[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove}); err == nil {
		t.Fatal("double approval")
	}
	if err = store.SaveProgress(run.ID, "n_reply", "", bots.WorkProgress{}); err == nil {
		t.Fatal("completed run mutated")
	}
}

func TestBotScheduledPageRestrictedAndHumanFallback(t *testing.T) {
	calls := 0
	status := 200
	body := `<script>ignore me</script><main>Read this</main>`
	fetch := func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != "GET" || len(req.Header) > 0 || req.URL.String() != "https://example.com/public" {
			t.Fatal(req)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{"Content-Type": []string{"text/html"}}}, nil
	}
	for _, url := range []string{"http://example.com/", "https://localhost/", "https://127.0.0.1/", "https://u:p@example.com/", "https://example.com/?token=x"} {
		if _, err := readScheduledPage(context.Background(), url, fetch); err == nil {
			t.Fatal(url)
		}
	}
	if calls != 0 {
		t.Fatal(calls)
	}
	got, err := readScheduledPage(context.Background(), "https://example.com/public", fetch)
	if err != nil || !strings.Contains(got, "Read this") || strings.Contains(got, "ignore me") {
		t.Fatal(got, err)
	}
	for _, code := range []int{302, 401, 200} {
		status = code
		body = `<input type=password>private fixture`
		var pause *bots.PauseForHITL
		if _, err = readScheduledPage(context.Background(), "https://example.com/public", fetch); !errors.As(err, &pause) || strings.Contains(pause.Summary, "fixture") {
			t.Fatal(code, err)
		}
	}
}
func TestBotIdentityCheckpointAndWriteVerification(t *testing.T) {
	path := filepath.Join(t.TempDir(), "login.db")
	s, err := bots.NewStore(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	_, err = s.UpsertBot(bots.BotSpec{ID: "b", Name: "b", Enabled: true, Capabilities: bots.CapabilityGrant{AllowedTools: []string{"browser_click", "browser_read"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateRun(bots.BotRun{ID: "r", BotID: "b", TriggerKind: "manual", Status: bots.RunRunning})
	if err != nil {
		t.Fatal(err)
	}
	w := &botWork{store: s, run: "r", node: "x", cancel: func() {}}
	if err = w.identity("example.com", "browser:browser:original"); err != nil {
		t.Fatal(err)
	}
	if err = w.browserURL("https://example.com/login?token=private&view=full#fragment"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = bots.NewStore(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.LoadProgress("r", "x")
	if err != nil {
		t.Fatal(err)
	}
	w = &botWork{store: s, run: "r", node: "x", state: saved, cancel: func() {}}
	var pause *bots.PauseForHITL
	if !errors.As(w.prepare(nil), &pause) || pause.TargetAction != "bot.identity" {
		t.Fatal(pause)
	}
	if recovery, ok := pause.ImpactDiff["browserRecovery"].(map[string]any); !ok || recovery["required"] != true || recovery["entry"] != "https://example.com/login?view=full" {
		t.Fatalf("missing safe browser recovery metadata: %+v", pause.ImpactDiff)
	}
	if w.state.VerifyURL != "https://example.com/login?view=full" {
		t.Fatalf("unsafe or missing recovery URL: %q", w.state.VerifyURL)
	}
	if err = w.prepare(&bots.HITLResolution{Action: bots.HITLActionApprove}); err != nil {
		t.Fatal(err)
	}
	if !w.state.VerifyBrowser {
		t.Fatal("resume must re-read after identity handoff")
	}
	if err = s.SaveProgress("r", "x", "stale", bots.WorkProgress{}); !errors.Is(err, bots.ErrLeaseLost) {
		t.Fatal(err)
	}
	if err = w.browserWrite("browser_click", "example.com", "browser:browser:original"); err != nil {
		t.Fatal(err)
	}
	if err = w.browserWrite("", "example.com", "browser:browser:original"); err != nil {
		t.Fatal(err)
	}
	clicked := 0
	defs := w.bind([]tools.Definition{{Name: "browser_click", Execute: func(context.Context, any, tools.ExecContext) (any, error) { clicked++; return nil, nil }}, {Name: "browser_read", Execute: func(_ context.Context, args any, _ tools.ExecContext) (any, error) {
		if args.(*u.Obj).Get("tab") != "original" {
			t.Fatalf("wrong tab %v", args)
		}
		return u.NewObj("ok", true), nil
	}}})
	for _, index := range []int{0, 1, 0} {
		if _, err = defs[index].Execute(context.Background(), u.NewObj("tab", "other"), tools.ExecContext{}); err != nil {
			t.Fatal(err)
		}
	}
	bot, err := s.GetBot("b")
	if err != nil {
		t.Fatal(err)
	}
	bot.Capabilities.AllowedTools = []string{"browser_read"}
	if _, err = s.UpsertBot(bot); err != nil {
		t.Fatal(err)
	}
	if _, err = defs[0].Execute(context.Background(), nil, tools.ExecContext{}); !errors.Is(err, bots.ErrActionDenied) {
		t.Fatal(err)
	}
	if clicked != 1 || w.state.VerifyBrowser {
		t.Fatal(clicked, w.state)
	}
}

func TestMissingVerificationTabRequiresReopen(t *testing.T) {
	s, err := bots.NewStore(filepath.Join(t.TempDir(), "verify.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.UpsertBot(bots.BotSpec{ID: "b", Name: "b", Enabled: true, Capabilities: bots.CapabilityGrant{AllowedTools: []string{"browser_read", "browser_open"}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateRun(bots.BotRun{ID: "r", BotID: "b", Status: bots.RunRunning, TriggerKind: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	w := &botWork{store: s, run: "r", node: "x", cancel: func() {}, state: bots.WorkProgress{VerifyBrowser: true, VerifyTab: "old", VerifyURL: "https://example.com/public"}}
	reads, opens := 0, 0
	defs := w.bind([]tools.Definition{
		{Name: "browser_read", Execute: func(_ context.Context, input any, _ tools.ExecContext) (any, error) {
			reads++
			tab := input.(*u.Obj).Get("tab")
			if tab == "old" {
				return u.NewObj("ok", false, "error", u.NewObj("code", "no_page")), nil
			}
			if tab != "new" {
				t.Fatalf("read unrelated tab %v", tab)
			}
			return u.NewObj("ok", true), nil
		}},
		{Name: "browser_open", Execute: func(context.Context, any, tools.ExecContext) (any, error) {
			opens++
			return u.NewObj("ok", true, "data", u.NewObj("tab", "new")), nil
		}},
	})
	for _, index := range []int{1, 0, 0, 1, 0} {
		if _, err = defs[index].Execute(context.Background(), u.NewObj("tab", "unrelated"), tools.ExecContext{}); err != nil {
			t.Fatal(err)
		}
	}
	if reads != 2 || opens != 1 || w.state.VerifyBrowser || w.state.Reopen || w.state.VerifyTab != "" {
		t.Fatal(reads, opens, w.state)
	}
}
