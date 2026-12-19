package bootstrap

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/knowledgehandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type crossRepoDesktopProvider struct {
	defs    []tools.Definition
	projAID string
	projBID string
	repoA   string
	repoB   string
	calls   int
}

func (p *crossRepoDesktopProvider) Get(string) blm.LLMProvider { return p }
func (p *crossRepoDesktopProvider) List() []blm.LLMProvider    { return []blm.LLMProvider{p} }
func (p *crossRepoDesktopProvider) Resolve(string) (blm.LLMProvider, *string, bool) {
	return p, nil, true
}
func (p *crossRepoDesktopProvider) ProviderID() string { return "cross-repo-desktop-test" }
func (p *crossRepoDesktopProvider) Abort(string)       {}
func (p *crossRepoDesktopProvider) Stream(context.Context, *blm.ChatRequest, func(blm.ChatChunk)) error {
	return fmt.Errorf("unexpected stream")
}
func (p *crossRepoDesktopProvider) WithTools(defs []tools.Definition) blm.ToolRunner {
	p.defs = defs
	return p
}
func (p *crossRepoDesktopProvider) find(name string) tools.Definition {
	for _, d := range p.defs {
		if d.Name == name {
			return d
		}
	}
	return tools.Definition{}
}

func (p *crossRepoDesktopProvider) Chat(ctx context.Context, _ *blm.ChatRequest) (*blm.ChatResponse, error) {
	p.calls++
	if p.calls == 1 {
		// Personal tool kb_search and desktop AX tools must coexist orthogonally.
		for _, want := range []string{"kb_search", "computer_snapshot", "computer_type", "computer_click", "bot_plan", "bot_submit_review", "fs_write_text"} {
			if p.find(want).Execute == nil {
				return nil, fmt.Errorf("expected tool %q to be available alongside personal grants", want)
			}
		}
		if _, err := p.find("bot_plan").Execute(ctx, u.NewObj(
			"steps", []any{"Update repos", "Confirm in Notes", "Submit review"},
			"completed", float64(0),
			"projects", []any{p.projAID, p.projBID},
		), tools.ExecContext{}); err != nil {
			return nil, fmt.Errorf("bot_plan: %w", err)
		}
		editDef := p.find("fs_edit")
		for _, pair := range []struct{ dir, file, oldText, newText string }{
			{p.repoA, "a.txt", "orig A\n", "updated A\n"},
			{p.repoB, "b.txt", "orig B\n", "updated B\n"},
		} {
			res, err := editDef.Execute(ctx, u.NewObj(
				"path", filepath.Join(pair.dir, pair.file),
				"edits", []any{u.NewObj("oldText", pair.oldText, "newText", pair.newText)},
			), tools.ExecContext{})
			if err != nil {
				return nil, fmt.Errorf("edit %s err: %w", pair.file, err)
			}
			if ro, _ := res.(*u.Obj); ro == nil || ro.Get("ok") != true {
				return nil, fmt.Errorf("edit %s failed: %s", pair.file, u.Stringify(res))
			}
		}
		snapRes, err := p.find("computer_snapshot").Execute(ctx, u.NewObj("app", "Notes"), tools.ExecContext{})
		if err != nil {
			return nil, fmt.Errorf("computer_snapshot: %w", err)
		}
		if so, _ := snapRes.(*u.Obj); so == nil || so.Get("ok") != true {
			return nil, fmt.Errorf("expected snapshot ok, got %s", u.Stringify(snapRes))
		}
		// Calling computer_type on a secureTextField inside w.bind triggers scope.Handoff -> desktopHandoffLocked without deadlocking w.mu.
		typeRes, err := p.find("computer_type").Execute(ctx, u.NewObj("ref", "@s1:e2", "text", "super-secret-pw"), tools.ExecContext{})
		return &blm.ChatResponse{Content: u.Stringify(typeRes)}, err
	}

	if p.calls >= 3 {
		return &blm.ChatResponse{Content: "Cross-repo edits applied and confirmed in Notes."}, nil
	}

	// After handoff approval, premature click must be blocked until a fresh snapshot re-verifies.
	preClick, _ := p.find("computer_click").Execute(ctx, u.NewObj("ref", "@s1:e3"), tools.ExecContext{})
	if po, _ := preClick.(*u.Obj); po == nil || po.Get("next") != "computer_snapshot" {
		return nil, fmt.Errorf("expected click blocked until computer_snapshot, got %s", u.Stringify(preClick))
	}
	snapRes, err := p.find("computer_snapshot").Execute(ctx, u.NewObj("app", "Notes"), tools.ExecContext{})
	if err != nil {
		return nil, fmt.Errorf("re-verify snapshot failed: %w", err)
	}
	if so, _ := snapRes.(*u.Obj); so == nil || so.Get("ok") != true {
		return nil, fmt.Errorf("expected re-verify snapshot ok, got %s", u.Stringify(snapRes))
	}
	clickRes, err := p.find("computer_click").Execute(ctx, u.NewObj("ref", "@s1:e3"), tools.ExecContext{})
	if err != nil {
		return nil, fmt.Errorf("confirm click failed: %w", err)
	}
	if co, _ := clickRes.(*u.Obj); co == nil || co.Get("ok") != true {
		return nil, fmt.Errorf("expected confirm click ok, got %s", u.Stringify(clickRes))
	}
	revRes, err := p.find("bot_submit_review").Execute(ctx, u.NewObj("summary", "Updated repo-a and repo-b and confirmed in Notes"), tools.ExecContext{})
	return &blm.ChatResponse{Content: u.Stringify(revRes)}, err
}

func TestBotCrossRepoAndDesktopPasswordHandoffScenario(t *testing.T) {
	tmp := t.TempDir()
	repoA := filepath.Join(tmp, "repo-a")
	repoB := filepath.Join(tmp, "repo-b")
	initTestGitRepo(t, repoA, map[string]string{"a.txt": "orig A\n"})
	initTestGitRepo(t, repoB, map[string]string{"b.txt": "orig B\n"})

	check := func(dir string) (string, string) {
		abs, _ := filepath.Abs(dir)
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			return real, ""
		}
		return abs, ""
	}
	projs := projects.New(projects.Deps{File: filepath.Join(tmp, "projects.json"), Check: check})
	pA, err := projs.Create("repo-a", repoA, nil)
	if err != nil {
		t.Fatal(err)
	}
	pB, err := projs.Create("repo-b", repoB, nil)
	if err != nil {
		t.Fatal(err)
	}

	var typedCalls int
	execFn := func(_ context.Context, _ string, args []string, _ string) ([]byte, error) {
		var data any = map[string]any{}
		switch args[0] {
		case "list-apps":
			data = map[string]any{
				"apps": []any{
					map[string]any{"name": "Notes", "bundle_id": "com.apple.Notes", "pid": 101, "presentation": "regular"},
				},
			}
		case "snapshot":
			data = map[string]any{
				"app": "Notes", "snapshot_id": "s1", "ref_count": 2, "complete": true,
				"tree": map[string]any{"role": "window", "name": "Notes", "children": []any{
					map[string]any{"role": "secureTextField", "name": "Password", "ref_id": "@s1:e2"},
					map[string]any{"role": "button", "name": "Confirm", "ref_id": "@s1:e3"},
				}},
			}
		case "type":
			typedCalls++
		}
		b, _ := json.Marshal(map[string]any{"version": "2.6", "ok": true, "command": args[0], "data": data})
		return b, nil
	}
	cu := computer.New(computer.Options{
		Resolve:  func() string { return "/bin/agent-desktop" },
		Exec:     execFn,
		ShotsDir: filepath.Join(tmp, "shots"),
	})
	prevSvc, prevBots := computerSvc, computerBots
	computerSvc = cu
	defer func() {
		computerSvc = prevSvc
		computerBots = prevBots
	}()

	dSvc := desktop.CreateService(filepath.Join(tmp, "ud"), desktop.Ports{Home: filepath.Join(tmp, "home")}, nil)
	dSvc.Broker.PermissionMode = func() desktop.PermMode { return "auto" }
	dSvc.Broker.AutoApprove = func() bool { return true }
	dSvc.Broker.SetComputerAlways(true)
	dSvc.Broker.ProjectRoots = func(id string) (string, []string) {
		r := projs.Roots(id)
		return r.Primary, r.Extra
	}
	dSvc.Broker.ProjectName = func(id string) string {
		p, _ := projs.Get(id)
		return p.Name
	}

	reg := tools.NewInMemory()
	// Register a minimal kb_search tool to verify personal grants never wipe out computer_* tools.
	reg.Register(tools.Definition{
		Name:        "kb_search",
		Description: "stub kb search",
		Execute:     func(context.Context, any, tools.ExecContext) (any, error) { return u.NewObj("ok", true), nil },
	})
	for _, td := range igtools.DesktopTools(igtools.DeskDeps{
		Broker:      dSvc.Broker,
		Audit:       dSvc.Audit,
		Journal:     dSvc.Journal,
		Trash:       dSvc.Trash,
		ProviderFor: func(string) *desktop.Provider { return nil },
		Computer:    cu,
	}) {
		reg.Register(td)
	}

	botSvc, err := bots.NewService(bots.ServiceDeps{DBFile: filepath.Join(tmp, "bots.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = botSvc.Stop() }()

	projListFn := func() []bots.ProjectSummary { return projectSummariesOf(projs) }
	resolveRootFn := func(id string) string {
		p, ok := projs.Get(id)
		if !ok {
			return ""
		}
		return p.Primary
	}
	botSvc.Engine = bots.NewEngine(bots.EngineDeps{
		Store:              botSvc.Store,
		ListProjects:       projListFn,
		ResolveProjectRoot: resolveRootFn,
	})

	prov := &crossRepoDesktopProvider{
		projAID: pA.ID,
		projBID: pB.ID,
		repoA:   repoA,
		repoB:   repoB,
	}
	app := &bootstrapApp{
		toolRegistry: reg,
		desktopSvc:   dSvc,
		b8:           &knowledgehandlers.Bundle{Bots: botSvc},
	}
	app.wireBotRunners(facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return prov },
		Tools: func() tools.Registry { return reg },
	}), nil)

	enableOps := true
	bot, err := botSvc.Store.UpsertBot(bots.BotSpec{
		ID:      "bot-e2e-combo",
		Name:    "Cross Repo Desktop Bot",
		Enabled: true,
		Capabilities: bots.CapabilityGrant{
			AllowedTools: []string{"kb_search"},
			ProjectOps:   &enableOps,
			Computer: &bots.ComputerPolicy{
				AllowAx:     true,
				AllowedApps: []string{"com.apple.Notes"},
			},
		},
		Playbook: bots.PlaybookDAG{
			Nodes: []bots.DAGNode{
				{ID: "tr", Type: bots.NodeTrigger},
				{ID: "n_reply", Type: bots.NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}},
			},
			Edges: []bots.DAGEdge{{ID: "e1", Source: "tr", Target: "n_reply"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	run, err := botSvc.Store.CreateRun(bots.BotRun{
		ID:             "run-e2e-combo",
		BotID:          bot.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "update both repos and confirm in Notes"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Phase 1: hits secureTextField inside w.bind -> pauses cleanly on bot.desktop_handoff (no deadlock).
	run, err = botSvc.Engine.Execute(context.Background(), bot, run)
	if err != nil || run.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval on password handoff, got status=%s err=%v", run.Status, err)
	}
	if typedCalls != 0 {
		t.Fatal("password field must never receive automated computer_type")
	}
	items, _ := botSvc.Store.ListInbox(bot.ID, bots.HITLPending)
	if len(items) != 1 || items[0].TargetAction != "bot.desktop_handoff" {
		t.Fatalf("expected bot.desktop_handoff inbox card, got %+v", items)
	}

	// Phase 2: approve handoff -> re-verify snapshot -> click confirm -> pause on bot.multi_project_review.
	run, err = botSvc.Engine.ResolveHITL(context.Background(), items[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval on multi_project_review, got status=%s err=%v", run.Status, err)
	}
	items, _ = botSvc.Store.ListInbox(bot.ID, bots.HITLPending)
	if len(items) != 1 || items[0].TargetAction != "bot.multi_project_review" {
		t.Fatalf("expected bot.multi_project_review inbox card, got %+v", items)
	}

	// Phase 3: approve multi-project review -> applied cleanly, 0 active leases, audit trail intact and sanitized.
	run, err = botSvc.Engine.ResolveHITL(context.Background(), items[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run.Status != bots.RunCompleted {
		t.Fatalf("expected completed after multi_project_review approve, got status=%s err=%v", run.Status, err)
	}
	if bA, _ := os.ReadFile(filepath.Join(repoA, "a.txt")); string(bA) != "updated A\n" {
		t.Fatalf("repoA not updated: %q", string(bA))
	}
	if bB, _ := os.ReadFile(filepath.Join(repoB, "b.txt")); string(bB) != "updated B\n" {
		t.Fatalf("repoB not updated: %q", string(bB))
	}
	if leases, _ := botSvc.Store.ListActiveResourceLeases(run.ID); len(leases) != 0 {
		t.Fatalf("expected 0 active leases after completion, got %+v", leases)
	}
	auditJSON := u.Stringify(dSvc.AuditList(float64(50), float64(0)))
	if !strings.Contains(auditJSON, "bot:"+bot.ID+"/"+run.ID) {
		t.Fatalf("expected bot desktop audit entry, got %s", auditJSON)
	}
	if strings.Contains(auditJSON, "super-secret-pw") {
		t.Fatalf("password plaintext leaked into audit log: %s", auditJSON)
	}
}

func TestDesktopLiveAgentAcceptanceE2E(t *testing.T) {
	if os.Getenv("NOMI_TEST_DESKTOP_E2E") != "1" {
		t.Skip("set NOMI_TEST_DESKTOP_E2E=1 to run live desktop E2E acceptance")
	}
	tmp := t.TempDir()
	cu := computer.New(computer.Options{
		ShotsDir: filepath.Join(tmp, "shots"),
	})
	if !cu.Available() {
		t.Fatalf("agent-desktop binary not available on host")
	}
	ctx := context.Background()
	status, err := cu.Status(ctx, false)
	if err != nil {
		t.Fatalf("computer status failed: %v", err)
	}
	if len(status) == 0 {
		t.Fatal("expected non-empty computer status")
	}
	if _, err := cu.ListApps(ctx); err != nil {
		t.Fatalf("computer list_apps failed: %v", err)
	}

	// Verify multi-repo worktree isolation & unified approval flow alongside real host desktop probe.
	store, engine, _, repoA, repoB, _, _ := setupMultiProjectEnv(t, false)
	enableOps := true
	bot, err := store.UpsertBot(bots.BotSpec{
		ID:      "bot-live-e2e",
		Name:    "Live Acceptance Bot",
		Enabled: true,
		Capabilities: bots.CapabilityGrant{
			ProjectOps: &enableOps,
			Computer:   &bots.ComputerPolicy{AllowAx: true},
		},
		Playbook: bots.PlaybookDAG{
			Nodes: []bots.DAGNode{
				{ID: "tr", Type: bots.NodeTrigger},
				{ID: "n_reply", Type: bots.NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}},
			},
			Edges: []bots.DAGEdge{{ID: "e1", Source: "tr", Target: "n_reply"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.CreateRun(bots.BotRun{
		ID:             "run-live-e2e",
		BotID:          bot.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "live acceptance"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err = engine.Execute(ctx, bot, run)
	if err != nil || run.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval, got status=%s err=%v", run.Status, err)
	}
	items, _ := store.ListInbox(bot.ID, bots.HITLPending)
	if len(items) != 1 {
		t.Fatalf("expected 1 review item, got %d", len(items))
	}
	run, err = engine.ResolveHITL(ctx, items[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run.Status != bots.RunCompleted {
		t.Fatalf("expected completed, got status=%s err=%v", run.Status, err)
	}
	if bA, _ := os.ReadFile(filepath.Join(repoA, "a.txt")); string(bA) == "orig A\n" {
		t.Fatalf("repoA unchanged after approval")
	}
	if bB, _ := os.ReadFile(filepath.Join(repoB, "b.txt")); string(bB) == "orig B\n" {
		t.Fatalf("repoB unchanged after approval")
	}
	if leases, _ := store.ListActiveResourceLeases(run.ID); len(leases) != 0 {
		t.Fatalf("expected 0 active leases after live E2E, got %+v", leases)
	}
}
