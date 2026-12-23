package hostadapter

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/app/mobilecp"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/knowledgehandlers"
)

func newTestBotBootstrap(t *testing.T, complete deps.CompleteFunc) (*mobilecpSessionSource, *bots.Service) {
	t.Helper()
	svc, err := bots.NewService(bots.ServiceDeps{
		DBFile: filepath.Join(t.TempDir(), "bots.db"),
		LLM: func(_ context.Context, req bots.LLMRequest) (bots.LLMResponse, error) {
			return bots.LLMResponse{Output: "Echo: " + req.Prompt, Usage: bots.RunUsage{TotalTokens: 12}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	src := newMobilecpSessionSource(convstore.New(t.TempDir()), &fakeMainchatRegistry{}, nil)
	src.SetBots(svc, complete)
	return src, svc
}

func TestMobilecpBotsCreateSimpleAndDialogue(t *testing.T) {
	complete := func(_ context.Context, msgs []deps.Msg) (string, error) {
		sys := msgs[0].Content
		if strings.Contains(sys, "design a lightweight conversational Bot") {
			return `{"reply":"我为你准备好了每日计划助手草案","ready":true,"draft":{"name":"计划助手","description":"整理每日待办","systemPrompt":"帮我安排今日优先级","icon":"nomi:2","starterPrompts":["梳理今天的三件事"],"needsDesktopNote":"定时提醒可在电脑端补充"}}`, nil
		}
		if strings.Contains(sys, "realistic example") {
			return `{"input":"今天要开会和写文档","result":"1. 准备会议\n2. 写文档"}`, nil
		}
		return "这是普通对话回复", nil
	}
	src, svc := newTestBotBootstrap(t, complete)
	ctx := context.Background()

	// 1. Draft from chat
	draftRes, err := src.BotsDraftFromChat(ctx, []mobilecp.BotDraftMessage{{Role: "user", Content: "每天帮我安排待办"}}, "zh")
	if err != nil {
		t.Fatal(err)
	}
	if !draftRes.Ready || draftRes.Draft == nil || draftRes.Draft.Name != "计划助手" || draftRes.Draft.NeedsDesktopNote == "" {
		t.Fatalf("unexpected draftRes: %+v", draftRes)
	}

	// 2. Create simple 2-node bot (enabled immediately, manual+llm, no routing)
	created, err := src.BotsCreateSimple(ctx, mobilecp.BotCreateSimpleReq{
		Name:         draftRes.Draft.Name,
		Description:  draftRes.Draft.Description,
		SystemPrompt: draftRes.Draft.SystemPrompt,
		Icon:         "data:image/png;base64,ABC",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !created.Enabled || created.Routing || created.Icon != "nomi:0" {
		t.Fatalf("unexpected created summary: %+v", created)
	}
	stored, err := svc.GetBot(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.Playbook.Nodes) != 2 || len(stored.Capabilities.Connections) != 0 {
		t.Fatalf("expected canonical 2-node empty-capability bot, got %+v", stored)
	}

	// 3. Chat & Trigger & RunDetail & Example
	turn, err := src.BotsChat(ctx, created.ID, "你好", true)
	if err != nil || turn.Reply == "" {
		t.Fatalf("BotsChat failed: %v %+v", err, turn)
	}
	trig, err := src.BotsTrigger(ctx, created.ID, "整理今日重点", "")
	if err != nil || trig.Run == nil {
		t.Fatalf("BotsTrigger failed: %v %+v", err, trig)
	}

	deadline := time.Now().Add(3 * time.Second)
	var detail mobilecp.BotRunDetailView
	for time.Now().Before(deadline) {
		detail, err = src.BotsRunDetail(ctx, trig.Run.ID)
		if err == nil && detail.Run.Status == bots.RunCompleted {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if detail.Run.Status != bots.RunCompleted || len(detail.Checkpoints) == 0 {
		t.Fatalf("run did not complete in time: %+v err=%v", detail, err)
	}

	ex, err := src.BotsExample(ctx, created.ID, "", "zh")
	if err != nil || ex.Input == "" || ex.Result == "" {
		t.Fatalf("BotsExample failed: %v %+v", err, ex)
	}

	tl, err := src.BotsTimeline(ctx, created.ID, 20)
	if err != nil || len(tl.Dialogue) != 1 || len(tl.Runs) != 1 {
		t.Fatalf("BotsTimeline unexpected: %+v err=%v", tl, err)
	}
}

func TestMobilecpBotsInboxDLQLedgerAndBlackboards(t *testing.T) {
	src, svc := newTestBotBootstrap(t, nil)
	ctx := context.Background()

	// Bot with unbound external trigger cannot be enabled via mobile
	extBot, err := svc.CreateBot(bots.BotSpec{
		Name:    "ExtBot",
		Enabled: false,
		Triggers: []bots.TriggerSpec{
			{ID: "t_gh", Kind: "github", Enabled: true},
		},
		Playbook: bots.PlaybookDAG{
			Nodes: []bots.DAGNode{
				{ID: "n1", Type: bots.NodeTrigger, Label: "Trigger", Config: map[string]any{"kind": "github"}},
				{ID: "n2", Type: bots.NodeHITLGate, Label: "Review", Config: map[string]any{"title": "Confirm"}},
			},
			Edges: []bots.DAGEdge{{ID: "e1", Source: "n1", Target: "n2"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.BotsSetEnabled(ctx, extBot.ID, true); err == nil {
		t.Fatal("expected BotsSetEnabled to reject unbound github trigger")
	}

	// Create manual HITL bot and trigger it
	hitlBot, err := svc.CreateBot(bots.BotSpec{
		Name:     "HITLBot",
		Enabled:  true,
		Triggers: []bots.TriggerSpec{{ID: "t1", Kind: "manual", Enabled: true}},
		Playbook: bots.PlaybookDAG{
			Nodes: []bots.DAGNode{
				{ID: "n1", Type: bots.NodeTrigger, Label: "Trigger", Config: map[string]any{"kind": "manual"}},
				{ID: "n2", Type: bots.NodeHITLGate, Label: "Approve", Config: map[string]any{"title": "Send comment"}},
			},
			Edges: []bots.DAGEdge{{ID: "e1", Source: "n1", Target: "n2"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := svc.TriggerManual(hitlBot.ID, map[string]any{"message": "go"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	var inbox []mobilecp.BotInboxItemView
	for time.Now().Before(deadline) {
		inbox, err = src.BotsInboxList(ctx, hitlBot.ID)
		if err == nil && len(inbox) == 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(inbox) != 1 {
		t.Fatalf("expected 1 pending inbox item, got %+v err=%v", inbox, err)
	}
	if _, err := src.BotsResolveInbox(ctx, mobilecp.BotResolveInboxReq{ID: inbox[0].ID, Action: "approve"}); err != nil {
		t.Fatalf("approve failed: %v", err)
	}
	_ = run

	// Ledger & DLQ
	if _, err := svc.UpsertLedger(bots.LedgerRecord{BotID: hitlBot.ID, EntityKey: "issue-42", Status: "open", Title: "Fix bug"}); err != nil {
		t.Fatal(err)
	}
	recs, err := src.BotsLedgerList(ctx, hitlBot.ID, "bug", 10)
	if err != nil || len(recs) != 1 {
		t.Fatalf("BotsLedgerList failed: %+v err=%v", recs, err)
	}
	if _, err := svc.Store.CreateDLQ(bots.DLQEntry{ID: "dlq-1", BotID: hitlBot.ID, RunID: run.ID, ErrorMessage: "boom", Status: bots.DLQOpen}); err != nil {
		t.Fatal(err)
	}
	dlqList, err := src.BotsDLQList(ctx, hitlBot.ID)
	if err != nil || len(dlqList) != 1 {
		t.Fatalf("BotsDLQList failed: %+v err=%v", dlqList, err)
	}
	if ok, err := src.BotsDismissDLQ(ctx, "dlq-1"); err != nil || !ok {
		t.Fatalf("BotsDismissDLQ failed: ok=%v err=%v", ok, err)
	}

	// Blackboard & lease release
	bb, err := svc.Blackboards.CreateBoard(bots.Blackboard{Name: "intel", Scope: "global", ACL: bots.BlackboardACL{Readers: []string{"*"}, Writers: []string{"*"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Blackboards.PutManual(bots.BlackboardEntry{BoardID: bb.ID, Key: "k1", Kind: bots.BlackboardKindFinding, Value: "v1"}, nil, "init"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Store.ClaimBlackboardLease(bb.ID, "k1", hitlBot.ID, "r1", 60000); err != nil {
		t.Fatal(err)
	}
	boards, err := src.BlackboardsList(ctx)
	if err != nil || len(boards) != 1 || boards[0].LeaseCount != 1 {
		t.Fatalf("BlackboardsList failed: %+v err=%v", boards, err)
	}
	entries, err := src.BlackboardsEntries(ctx, bb.ID)
	if err != nil || len(entries.Entries) != 1 || len(entries.Leases) != 1 {
		t.Fatalf("BlackboardsEntries failed: %+v err=%v", entries, err)
	}
	if ok, err := src.BlackboardsReleaseLease(ctx, bb.ID, "k1"); err != nil || !ok {
		t.Fatalf("BlackboardsReleaseLease failed: %v", err)
	}
}

func TestWireMobilecpBotsBridge(t *testing.T) {
	b := knowledgehandlers.Wire(knowledgehandlers.WireDeps{
		UserData: t.TempDir(),
		Router:   contract.NewRouter(),
	})
	defer b.Stop()

	phoneCtl := mobilecp.New(mobilecp.Options{
		UserData:     t.TempDir(),
		SettingsFile: filepath.Join(t.TempDir(), "settings.json"),
	})
	unsub := wireMobilecpBots(b, phoneCtl)
	if unsub == nil {
		t.Fatal("expected non-nil unsubscribe function")
	}
	defer unsub()
}

func TestToBotSummaryViewRuntime(t *testing.T) {
	for _, kind := range []string{"nomi", "cli"} {
		t.Run(kind, func(t *testing.T) {
			runtime := &bots.BotRuntimeSpec{
				Kind: kind, ModelRef: "provider/model", Cli: "codex", Source: "thirdParty",
				AccountID: "account-1", Model: "model-1", ReasoningEffort: "high",
			}
			view := toBotSummaryView(bots.BotSpec{Runtime: runtime}, 0, 0, 0, "", 0)
			want := &mobilecp.BotRuntimeSummaryView{
				Kind: kind, ModelRef: "provider/model", Cli: "codex", Source: "thirdParty",
				AccountID: "account-1", Model: "model-1", ReasoningEffort: "high",
			}
			if !reflect.DeepEqual(view.Runtime, want) {
				t.Fatalf("runtime = %+v, want %+v", view.Runtime, want)
			}
			raw, err := json.Marshal(view)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				Runtime map[string]string `json:"runtime"`
			}
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			wantJSON := map[string]string{
				"kind": kind, "modelRef": "provider/model", "cli": "codex", "source": "thirdParty",
				"accountId": "account-1", "model": "model-1", "reasoningEffort": "high",
			}
			if !reflect.DeepEqual(wire.Runtime, wantJSON) {
				t.Fatalf("runtime JSON = %#v, want %#v", wire.Runtime, wantJSON)
			}
		})
	}
}

func TestToBotSummaryViewRuntimeOmission(t *testing.T) {
	for _, tt := range []struct {
		name    string
		runtime *bots.BotRuntimeSpec
	}{
		{name: "nil"},
		{name: "empty kind", runtime: &bots.BotRuntimeSpec{ModelRef: "provider/model", Cli: "codex"}},
		{name: "unknown kind", runtime: &bots.BotRuntimeSpec{Kind: "unknown", ModelRef: "provider/model"}},
		{name: "wrong case", runtime: &bots.BotRuntimeSpec{Kind: "Nomi"}},
		{name: "padded kind", runtime: &bots.BotRuntimeSpec{Kind: " cli "}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			view := toBotSummaryView(bots.BotSpec{Runtime: tt.runtime}, 0, 0, 0, "", 0)
			if view.Runtime != nil {
				t.Fatalf("expected omitted runtime, got %+v", view.Runtime)
			}
			raw, err := json.Marshal(view)
			if err != nil {
				t.Fatal(err)
			}
			var wire map[string]json.RawMessage
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			if _, ok := wire["runtime"]; ok {
				t.Fatalf("runtime must be absent from JSON: %s", raw)
			}
		})
	}
	t.Run("empty optional fields", func(t *testing.T) {
		view := toBotRuntimeSummaryView(&bots.BotRuntimeSpec{Kind: "nomi"})
		raw, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != `{"kind":"nomi"}` {
			t.Fatalf("unexpected optional runtime fields: %s", raw)
		}
	})
}

func TestToBotSummaryViewRuntimeFieldLimits(t *testing.T) {
	for _, tt := range []struct {
		name  string
		extra int
	}{
		{name: "at limit"},
		{name: "over limit", extra: 10},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runtime := &bots.BotRuntimeSpec{
				Kind:            "cli",
				ModelRef:        strings.Repeat("界", 300+tt.extra),
				Cli:             strings.Repeat("界", 64+tt.extra),
				Source:          strings.Repeat("界", 64+tt.extra),
				AccountID:       strings.Repeat("界", 256+tt.extra),
				Model:           strings.Repeat("界", 300+tt.extra),
				ReasoningEffort: strings.Repeat("界", 32+tt.extra),
			}
			original := *runtime
			view := toBotSummaryView(bots.BotSpec{Runtime: runtime}, 0, 0, 0, "", 0)
			if view.Runtime == nil || view.Runtime.Kind != "cli" {
				t.Fatalf("expected CLI runtime, got %+v", view.Runtime)
			}
			for _, field := range []struct {
				name  string
				value string
				limit int
			}{
				{"modelRef", view.Runtime.ModelRef, 300},
				{"cli", view.Runtime.Cli, 64},
				{"source", view.Runtime.Source, 64},
				{"accountId", view.Runtime.AccountID, 256},
				{"model", view.Runtime.Model, 300},
				{"reasoningEffort", view.Runtime.ReasoningEffort, 32},
			} {
				want := strings.Repeat("界", field.limit)
				if tt.extra > 0 {
					want = strings.Repeat("界", field.limit-1) + "…"
				}
				if !utf8.ValidString(field.value) || utf8.RuneCountInString(field.value) != field.limit || field.value != want {
					t.Errorf("%s was not bounded to %d runes: %q", field.name, field.limit, field.value)
				}
			}
			if *runtime != original {
				t.Fatal("runtime summary mutated the source runtime")
			}
		})
	}
}

func TestToBotInboxItemViewImpactDiffClipped(t *testing.T) {
	unchanged := map[string]any{
		"message": strings.Repeat("界", 600),
		"options": map[string]any{"enabled": true, "recipients": []any{"a", "b"}},
	}
	items := make([]any, 21)
	for i := range items {
		items[i] = i
	}
	for _, tt := range []struct {
		name         string
		targetAction string
		diff         map[string]any
		wantDiff     map[string]any
		wantClipped  bool
	}{
		{name: "nil"},
		{name: "empty", diff: map[string]any{}, wantDiff: map[string]any{}},
		{name: "unchanged", diff: unchanged, wantDiff: unchanged},
		{
			name: "long string", diff: map[string]any{"message": strings.Repeat("界", 601)},
			wantDiff: map[string]any{"message": strings.Repeat("界", 600) + "…"}, wantClipped: true,
		},
		{
			name: "long array", diff: map[string]any{"items": items},
			wantDiff: map[string]any{"items": items[:20]}, wantClipped: true,
		},
		{
			name: "unchanged handoff", targetAction: "bot.desktop_handoff",
			diff:     map[string]any{"app": "Editor", "reason": "review", "completed": false},
			wantDiff: map[string]any{"app": "Editor", "reason": "review", "completed": false},
		},
		{
			name: "projected handoff", targetAction: "bot.desktop_handoff",
			diff:     map[string]any{"app": "Editor", "reason": "review", "payload": "desktop-only details"},
			wantDiff: map[string]any{"app": "Editor", "reason": "review"}, wantClipped: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			original, err := json.Marshal(tt.diff)
			if err != nil {
				t.Fatal(err)
			}
			view := toBotInboxItemView(bots.HITLInboxItem{TargetAction: tt.targetAction, ImpactDiff: tt.diff}, "")
			if view.ImpactDiffClipped != tt.wantClipped || !reflect.DeepEqual(view.ImpactDiff, tt.wantDiff) {
				t.Fatalf("impactDiff = %#v, clipped = %v; want %#v, %v", view.ImpactDiff, view.ImpactDiffClipped, tt.wantDiff, tt.wantClipped)
			}
			raw, err := json.Marshal(view)
			if err != nil {
				t.Fatal(err)
			}
			var wire map[string]json.RawMessage
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			clipped, present := wire["impactDiffClipped"]
			if present != tt.wantClipped || (present && string(clipped) != "true") {
				t.Fatalf("unexpected impactDiffClipped JSON: %s", raw)
			}
			after, err := json.Marshal(tt.diff)
			if err != nil {
				t.Fatal(err)
			}
			if string(after) != string(original) {
				t.Fatal("inbox projection mutated the source impactDiff")
			}
		})
	}
}

func TestSanitizeMobileImpactDiffKeepsTypedProjectTransactions(t *testing.T) {
	diff := map[string]any{
		"summary":         "review",
		"aggregateStatus": "partially_applied",
		"projects": []bots.ProjectWorktreeTx{{
			ProjectID: "p2", ProjectName: "Repo B", BaseBranch: "main", BranchName: "bot/r1",
			Status: "conflict_preserved", ChangedFiles: []string{"a.go", "b.go"}, ConflictMsg: "head moved",
		}},
	}
	out := sanitizeMobileImpactDiff("bot.multi_project_review", diff)
	projects, ok := out["projects"].([]map[string]any)
	if !ok || len(projects) != 1 {
		t.Fatalf("typed project transactions were lost: %#v", out["projects"])
	}
	if projects[0]["projectId"] != "p2" || projects[0]["changedFileCount"] != 2 || projects[0]["status"] != "conflict_preserved" {
		t.Fatalf("unexpected mobile project projection: %#v", projects[0])
	}
	view := toBotInboxItemView(bots.HITLInboxItem{TargetAction: "bot.multi_project_review", ImpactDiff: diff}, "")
	if !view.ImpactDiffClipped || !reflect.DeepEqual(view.ImpactDiff, out) {
		t.Fatalf("typed project projection must be marked clipped: %+v", view)
	}
}
