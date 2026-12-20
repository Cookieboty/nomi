package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/delegate"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/tasks"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/knowledgehandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/projects"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func initTestGitRepo(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init")
	run("config", "user.name", "Test User")
	run("config", "user.email", "test@example.com")
	run("config", "core.autocrlf", "false")
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("add", "-A")
	run("-c", "commit.gpgsign=false", "commit", "-m", "initial")
}

type multiRepoProvider struct {
	defs       []tools.Definition
	repoAPath  string
	repoBPath  string
	repoCPath  string
	projAID    string
	projBID    string
	calls      int
	injectFail bool
}

func (p *multiRepoProvider) Get(string) blm.LLMProvider                      { return p }
func (p *multiRepoProvider) List() []blm.LLMProvider                         { return []blm.LLMProvider{p} }
func (p *multiRepoProvider) Resolve(string) (blm.LLMProvider, *string, bool) { return p, nil, true }
func (p *multiRepoProvider) ProviderID() string                              { return "multi-repo-test" }
func (p *multiRepoProvider) Abort(string)                                    {}
func (p *multiRepoProvider) Stream(context.Context, *blm.ChatRequest, func(blm.ChatChunk)) error {
	return fmt.Errorf("unexpected stream")
}
func (p *multiRepoProvider) WithTools(defs []tools.Definition) blm.ToolRunner {
	p.defs = defs
	return p
}
func (p *multiRepoProvider) find(name string) tools.Definition {
	for _, d := range p.defs {
		if d.Name == name {
			return d
		}
	}
	return tools.Definition{}
}

func (p *multiRepoProvider) Chat(ctx context.Context, req *blm.ChatRequest) (*blm.ChatResponse, error) {
	p.calls++
	if p.calls == 1 {
		planDef := p.find("bot_plan")
		if planDef.Execute == nil {
			return nil, fmt.Errorf("missing bot_plan")
		}
		if _, err := planDef.Execute(ctx, u.NewObj(
			"steps", []any{"Lock projects", "Edit repos", "Submit review"},
			"completed", float64(0),
			"projects", []any{p.projAID, p.projBID},
		), tools.ExecContext{}); err != nil {
			return nil, fmt.Errorf("bot_plan failed: %w", err)
		}

		// Out-of-set repoC write must be blocked.
		writeDef := p.find("fs_write_text")
		if writeDef.Execute == nil {
			return nil, fmt.Errorf("missing fs_write_text")
		}
		outObj, _ := writeDef.Execute(ctx, u.NewObj(
			"path", filepath.Join(p.repoCPath, "forbidden.txt"),
			"text", "nope",
			"mode", "create",
		), tools.ExecContext{})
		if outObj.(*u.Obj).Get("ok") == true {
			provVal, hasProv := desktop.ProvenanceFrom(ctx)
			return nil, fmt.Errorf("expected out-of-set repoC write blocked (out=%s hasProv=%v depth=%d allowed=%v hasHook=%v)",
				u.Stringify(outObj), hasProv, provVal.Depth, provVal.AllowedProjectIDs, provVal.EnsureWriteScope != nil)
		}

		// Write to repoA and repoB inside isolated worktrees via fs_edit.
		editDef := p.find("fs_edit")
		if editDef.Execute == nil {
			return nil, fmt.Errorf("missing fs_edit")
		}
		for _, pair := range []struct{ dir, file, oldText, newText string }{
			{p.repoAPath, "a.txt", "orig A\n", "updated A\n"},
			{p.repoBPath, "b.txt", "orig B\n", "updated B\n"},
		} {
			res, err := editDef.Execute(ctx, u.NewObj(
				"path", filepath.Join(pair.dir, pair.file),
				"edits", []any{u.NewObj("oldText", pair.oldText, "newText", pair.newText)},
			), tools.ExecContext{})
			if err != nil {
				return nil, fmt.Errorf("edit %s err: %w", pair.file, err)
			}
			if ro := res.(*u.Obj); ro.Get("ok") != true {
				return nil, fmt.Errorf("edit %s failed: %s", pair.file, u.Stringify(ro))
			}
		}

		revDef := p.find("bot_submit_review")
		if revDef.Execute == nil {
			return nil, fmt.Errorf("missing bot_submit_review")
		}
		_, _ = revDef.Execute(ctx, u.NewObj(
			"summary", "Ready to apply repoA and repoB updates",
			"tests", u.NewObj(p.projAID, "go test ok", p.projBID, "npm test ok"),
		), tools.ExecContext{})
		if ctx.Err() == nil {
			return nil, fmt.Errorf("expected run paused for multi_project_review")
		}
		return nil, ctx.Err()
	}

	if p.calls == 2 && p.injectFail {
		// Reject with feedback resume: still works inside preserved worktrees.
		last := fmt.Sprint(req.Messages[len(req.Messages)-1].Content)
		if !strings.Contains(last, "tweak B") {
			return nil, fmt.Errorf("expected feedback in resume prompt: %s", last)
		}
		revDef := p.find("bot_submit_review")
		_, _ = revDef.Execute(ctx, u.NewObj("summary", "Second review after tweak"), tools.ExecContext{})
		return nil, ctx.Err()
	}

	return &blm.ChatResponse{Content: "Finalized multi-project update"}, nil
}

func setupMultiProjectEnv(t *testing.T, injectRejectFeedback bool) (*bots.Store, *bots.Engine, *projects.Store, string, string, string, *multiRepoProvider) {
	t.Helper()
	tmp := t.TempDir()
	repoA := filepath.Join(tmp, "repo-a")
	repoB := filepath.Join(tmp, "repo-b")
	repoC := filepath.Join(tmp, "repo-c")
	initTestGitRepo(t, repoA, map[string]string{"a.txt": "orig A\n"})
	initTestGitRepo(t, repoB, map[string]string{"b.txt": "orig B\n"})
	initTestGitRepo(t, repoC, map[string]string{"c.txt": "orig C\n"})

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
	if _, err := projs.Create("repo-c", repoC, nil); err != nil {
		t.Fatal(err)
	}

	broker := desktop.NewPermissionBroker(filepath.Join(tmp, "perm.json"), desktop.GuardEnv{Platform: desktop.Platform()}, desktop.BrokerOpts{})
	broker.PermissionMode = func() desktop.PermMode { return "auto" }
	broker.AutoApprove = func() bool { return true }
	broker.ProjectRoots = func(id string) (string, []string) {
		r := projs.Roots(id)
		return r.Primary, r.Extra
	}
	broker.ProjectName = func(id string) string {
		p, _ := projs.Get(id)
		return p.Name
	}

	reg := tools.NewInMemory()
	trashDir := filepath.Join(tmp, "trash")
	trash := desktop.NewAppTrash(trashDir, nil)
	journal := desktop.NewUndoJournal(filepath.Join(tmp, "undo.json"), trash, nil)
	audit := desktop.NewAuditLog(filepath.Join(tmp, "audit"), nil)
	for _, td := range igtools.DesktopTools(igtools.DeskDeps{
		Broker:  broker,
		Audit:   audit,
		Journal: journal,
		Trash:   trash,
	}) {
		reg.Register(td)
	}

	store, err := bots.NewStore(filepath.Join(tmp, "bots.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	engine := bots.NewEngine(bots.EngineDeps{
		Store:        store,
		ListProjects: func() []bots.ProjectSummary { return projectSummariesOf(projs) },
		ResolveProjectRoot: func(id string) string {
			p, ok := projs.Get(id)
			if !ok {
				return ""
			}
			return p.Primary
		},
	})
	prov := &multiRepoProvider{
		repoAPath:  repoA,
		repoBPath:  repoB,
		repoCPath:  repoC,
		projAID:    pA.ID,
		projBID:    pB.ID,
		injectFail: injectRejectFeedback,
	}
	app := &bootstrapApp{
		toolRegistry: reg,
		desktopSvc:   &desktop.Service{Broker: broker, Audit: audit, Journal: journal},
		b8:           &knowledgehandlers.Bundle{Bots: &bots.Service{Store: store, Engine: engine}},
	}
	app.wireBotRunners(facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return prov },
		Tools: func() tools.Registry { return reg },
	}), nil)
	return store, engine, projs, repoA, repoB, repoC, prov
}

func TestMultiProjectWorktreesAllAppliedAndPartialConflict(t *testing.T) {
	// Case 1: Reject with feedback keeps worktrees, then Approve cleanly -> all_applied.
	store, engine, _, repoA, repoB, _, _ := setupMultiProjectEnv(t, true)
	bot, err := store.UpsertBot(bots.BotSpec{
		ID:      "bot-mp",
		Name:    "Cross Repo Bot",
		Enabled: true,
		Capabilities: bots.CapabilityGrant{
			AllowedTools: []string{"kb_search"}, // orthogonal personal grant must not suppress fs_write_text!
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
		ID:             "run-all-applied",
		BotID:          bot.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "update repo-a and repo-b"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err = engine.Execute(context.Background(), bot, run)
	if err != nil || run.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval, got status=%s err=%v", run.Status, err)
	}

	// Main trees must remain untouched before approval!
	if bA, _ := os.ReadFile(filepath.Join(repoA, "a.txt")); string(bA) != "orig A\n" {
		t.Fatalf("repoA modified before approval: %q", string(bA))
	}
	if bB, _ := os.ReadFile(filepath.Join(repoB, "b.txt")); string(bB) != "orig B\n" {
		t.Fatalf("repoB modified before approval: %q", string(bB))
	}
	leases, _ := store.ListActiveResourceLeases(run.ID)
	if len(leases) != 2 {
		t.Fatalf("expected 2 worktree leases, got %d", len(leases))
	}

	items, _ := store.ListInbox(bot.ID, bots.HITLPending)
	if len(items) != 1 || items[0].TargetAction != "bot.multi_project_review" {
		t.Fatalf("expected bot.multi_project_review inbox card, got %+v", items)
	}

	// Reject with feedback -> resumes and hits second review.
	run, err = engine.ResolveHITL(context.Background(), items[0].ID, bots.HITLResolution{
		Action:   bots.HITLActionRejectWithFeedback,
		Feedback: "tweak B",
	})
	if err != nil || run.Status != bots.RunWaitingApproval {
		t.Fatalf("expected second review pause, got status=%s err=%v", run.Status, err)
	}

	// Approve cleanly -> both repos applied & leases released.
	items, _ = store.ListInbox(bot.ID, bots.HITLPending)
	run, err = engine.ResolveHITL(context.Background(), items[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run.Status != bots.RunCompleted {
		t.Fatalf("expected completed, got status=%s err=%v", run.Status, err)
	}
	if bA, _ := os.ReadFile(filepath.Join(repoA, "a.txt")); string(bA) != "updated A\n" {
		t.Fatalf("repoA not applied: %q", string(bA))
	}
	if bB, _ := os.ReadFile(filepath.Join(repoB, "b.txt")); string(bB) != "updated B\n" {
		t.Fatalf("repoB not applied: %q", string(bB))
	}
	if rem, _ := store.ListActiveResourceLeases(run.ID); len(rem) != 0 {
		t.Fatalf("expected 0 active leases after all_applied, got %+v", rem)
	}
	wp, _ := store.LoadProgress(run.ID, "n_reply")
	if wp.AggregateStatus != "all_applied" {
		t.Fatalf("expected all_applied, got %q", wp.AggregateStatus)
	}

	// Case 2: repoB has dirty conflicting change on main tree before approval -> repoA applied (no rollback), repoB conflict_preserved, partially_applied.
	store2, engine2, _, repoA2, repoB2, _, prov2 := setupMultiProjectEnv(t, false)
	bot2, _ := store2.UpsertBot(bot)
	run2, _ := store2.CreateRun(bots.BotRun{
		ID:             "run-partial-conflict",
		BotID:          bot2.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "update repo-a and repo-b"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	run2, err = engine2.Execute(context.Background(), bot2, run2)
	if err != nil || run2.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval, got %s err=%v", run2.Status, err)
	}
	// User dirties repoB2/b.txt concurrently in main tree.
	if err := os.WriteFile(filepath.Join(repoB2, "b.txt"), []byte("user local edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	items2, _ := store2.ListInbox(bot2.ID, bots.HITLPending)
	run2, err = engine2.ResolveHITL(context.Background(), items2[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run2.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval on partial conflict, got status=%s err=%v", run2.Status, err)
	}
	// repoA2 must be applied (never rolled back)!
	if bA2, _ := os.ReadFile(filepath.Join(repoA2, "a.txt")); string(bA2) != "updated A\n" {
		t.Fatalf("repoA2 should remain applied, got %q", string(bA2))
	}
	// repoB2 must NOT overwrite user edit!
	if bB2, _ := os.ReadFile(filepath.Join(repoB2, "b.txt")); string(bB2) != "user local edit\n" {
		t.Fatalf("repoB2 user edit clobbered: %q", string(bB2))
	}
	wp2, _ := store2.LoadProgress(run2.ID, "n_reply")
	if wp2.AggregateStatus != "partially_applied" {
		t.Fatalf("expected partially_applied, got %q (%+v)", wp2.AggregateStatus, wp2)
	}
	var conflictTx bots.ProjectWorktreeTx
	for _, tx := range wp2.ProjectTxs {
		if tx.ProjectID == prov2.projBID {
			conflictTx = tx
		}
	}
	if conflictTx.Status != "conflict_preserved" || conflictTx.BranchName == "" {
		t.Fatalf("expected pB conflict_preserved with preserved branch, got %+v", conflictTx)
	}
	if _, serr := os.Stat(conflictTx.WorktreePath); serr != nil {
		t.Fatalf("expected preserved worktree directory kept on disk, stat err=%v", serr)
	}
	if rem2, _ := store2.ListActiveResourceLeases(run2.ID); len(rem2) != 1 || !bots.LeasePreserved(rem2[0]) {
		t.Fatalf("expected 1 preserved worktree lease kept, got %+v", rem2)
	}
	if prov2.calls != 1 {
		t.Fatalf("expected partial-conflict pause without re-invoking LLM, got %d calls", prov2.calls)
	}

	// Revert the user's conflicting local edit and approve again -> applies conflict_preserved repo and completes.
	if err := os.WriteFile(filepath.Join(repoB2, "b.txt"), []byte("orig B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	items2Retry, _ := store2.ListInbox(bot2.ID, bots.HITLPending)
	if len(items2Retry) != 1 || items2Retry[0].TargetAction != "bot.multi_project_review" {
		t.Fatalf("expected retry multi_project_review card, got %+v", items2Retry)
	}
	run2, err = engine2.ResolveHITL(context.Background(), items2Retry[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run2.Status != bots.RunCompleted {
		t.Fatalf("expected completed after resolving conflict and re-approving, got status=%s err=%v", run2.Status, err)
	}
	if bB2, _ := os.ReadFile(filepath.Join(repoB2, "b.txt")); string(bB2) != "updated B\n" {
		t.Fatalf("repoB2 not applied on second approve: %q", string(bB2))
	}
	wp2Final, _ := store2.LoadProgress(run2.ID, "n_reply")
	if wp2Final.AggregateStatus != "all_applied" {
		t.Fatalf("expected all_applied after second approve, got %q (%+v)", wp2Final.AggregateStatus, wp2Final)
	}
	if remFinal, _ := store2.ListActiveResourceLeases(run2.ID); len(remFinal) != 0 {
		t.Fatalf("expected 0 active leases after second approve, got %+v", remFinal)
	}
}

type stubTaskPort struct {
	mu        sync.Mutex
	recs      map[string]*tasks.Record
	listeners []func(string)
	next      int
}

func (s *stubTaskPort) CreateDelegated(i tasks.DelegatedInput) (tasks.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	id := fmt.Sprintf("task_bot_%d", s.next)
	via := "delegate"
	tk := tasks.Task{
		ID:       id,
		Title:    i.Title,
		Goal:     i.Goal,
		Origin:   tasks.Origin{CreatedBy: "nomi", CreatedAt: time.Now().UnixMilli(), Via: &via, ConversationID: i.ConversationID},
		Executor: i.Executor,
		Grant:    tasks.Grant{Level: i.Level, Paths: i.Paths},
		Status:   tasks.StatusRunning,
	}
	s.recs[id] = &tasks.Record{Task: tk}
	return tk, nil
}
func (s *stubTaskPort) Get(id string) *tasks.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.recs[id]
	if r == nil {
		return nil
	}
	return &tasks.Record{Task: r.Task, Attempts: slices.Clone(r.Attempts)}
}
func (s *stubTaskPort) Command(id string, c tasks.Command) tasks.CmdResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.recs[id]
	if r == nil {
		return tasks.CmdResult{}
	}
	if c.Type == "follow_up" {
		r.Task.Status = tasks.StatusRunning
		return tasks.CmdResult{OK: true}
	}
	if c.Type == "cancel" {
		r.Task.Status = tasks.StatusCancelled
		return tasks.CmdResult{OK: true}
	}
	return tasks.CmdResult{OK: true}
}
func (s *stubTaskPort) Announced(string, string) bool { return false }
func (s *stubTaskPort) MarkAnnounced(string, string)  {}
func (s *stubTaskPort) OnChange(fn func(string)) func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listeners = append(s.listeners, fn)
	return func() {}
}
func (s *stubTaskPort) complete(id, summary string) {
	s.mu.Lock()
	if r := s.recs[id]; r != nil {
		now := time.Now().UnixMilli()
		r.Task.Status = tasks.StatusDone
		r.Attempts = append(r.Attempts, tasks.Attempt{
			ID:      fmt.Sprintf("att_%d", len(r.Attempts)+1),
			TaskID:  id,
			EndedAt: &now,
			Result:  &tasks.AttemptResult{Summary: summary},
		})
	}
	listeners := slices.Clone(s.listeners)
	s.mu.Unlock()
	for _, fn := range listeners {
		fn(id)
	}
}

type fakeDelDesktop struct {
	ws desktop.Workspace
}

func (f fakeDelDesktop) WorkspaceOf(any) desktop.Workspace                         { return f.ws }
func (f fakeDelDesktop) WorkspaceOfContext(context.Context, any) desktop.Workspace { return f.ws }
func (f fakeDelDesktop) Guard(p any, _ string, _ bool) desktop.GuardResult {
	return desktop.GuardResult{OK: true, Real: fmt.Sprint(p)}
}
func (f fakeDelDesktop) GuardIn(_ desktop.Workspace, p any, _ string, _ bool) desktop.GuardResult {
	return desktop.GuardResult{OK: true, Real: fmt.Sprint(p)}
}
func (f fakeDelDesktop) Authorize(desktop.AuthorizeInput) desktop.Decision   { return "allowed" }
func (f fakeDelDesktop) AuthorizeIn(desktop.AuthorizeInput) desktop.Decision { return "allowed" }
func (f fakeDelDesktop) PermissionMode() string                              { return "auto" }
func (f fakeDelDesktop) MarkRead(context.Context)                            {}
func (f fakeDelDesktop) CheckSend(*desktop.Provider, context.Context, string) string {
	return ""
}
func (f fakeDelDesktop) ReceiversFor(*tools.ToolCallProvider, []string) []*desktop.Provider {
	return nil
}
func (f fakeDelDesktop) AuditAppend(desktop.AuditEntry, any) {}

func TestBotVisibleNomiDelegationAndFollowUp(t *testing.T) {
	tmp := t.TempDir()
	projDir := filepath.Join(tmp, "proj")
	_ = os.MkdirAll(projDir, 0o755)
	port := &stubTaskPort{recs: map[string]*tasks.Record{}}
	dlg := delegate.New(delegate.Deps{
		Root:       filepath.Join(tmp, "delegate"),
		Desktop:    fakeDelDesktop{ws: desktop.Workspace{ProjectID: "p1", Primary: projDir}},
		Tasks:      port,
		ConvBridge: newBotConvBridge(tmp, nil),
	})

	var nomiTool, followTool tools.Definition
	for _, td := range dlg.Tools() {
		if td.Name == "delegate_to_nomi" {
			nomiTool = td
		}
		if td.Name == "delegate_followup" {
			followTool = td
		}
	}

	ctx := desktop.WithRootProvenance(context.Background(), desktop.CallProvenance{
		RootKind:          desktop.ProvenanceBotManual,
		BotID:             "bot-1",
		BotName:           "Release Helper",
		RunID:             "run-1",
		NodeID:            "n_reply",
		Depth:             0,
		AllowedProjectIDs: []string{"p1"},
	})

	go func() {
		time.Sleep(40 * time.Millisecond)
		port.complete("task_bot_1", "Initial build verified")
	}()

	resAny, err := nomiTool.Execute(ctx, u.NewObj(
		"goal", "Build and summarize release",
		"done_when", "Build verified",
		"projectId", "p1",
	), tools.ExecContext{ConversationID: "bot:manual:bot-1", ProjectID: "p1"})
	if err != nil {
		t.Fatalf("delegate_to_nomi failed: %v", err)
	}
	res := resAny.(*u.Obj)
	if res.Get("ok") != true {
		t.Fatalf("unexpected result: %s", u.Stringify(res))
	}
	data := res.Get("data").(*u.Obj)
	convID := u.Str(data.Get("conversationId"))
	if convID == "" || data.Get("background") != false || !strings.Contains(u.Str(data.Get("summary")), "Initial build verified") {
		t.Fatalf("expected sync visible conv result, got %s", u.Stringify(data))
	}

	// Verify real convstore conversation with botOrigin and projectId exists.
	cs := convstore.New(tmp)
	metaRaw, ok, err := cs.ConversationMeta(convID)
	if err != nil || !ok {
		t.Fatalf("expected convstore conversation %s: ok=%v err=%v", convID, ok, err)
	}
	var metaMap map[string]any
	_ = json.Unmarshal(metaRaw, &metaMap)
	if metaMap["projectId"] != "p1" || metaMap["botOrigin"] == nil {
		t.Fatalf("expected projectId and botOrigin in meta, got %s", string(metaRaw))
	}

	// Follow-up in same visible session completes synchronously for Bot caller.
	go func() {
		time.Sleep(40 * time.Millisecond)
		port.complete("task_bot_1", "Added release checklist")
	}()
	fuAny, err := followTool.Execute(ctx, u.NewObj(
		"taskId", "task_bot_1",
		"message", "Also check changelog",
	), tools.ExecContext{ConversationID: "bot:manual:bot-1", ProjectID: "p1"})
	if err != nil {
		t.Fatalf("delegate_followup failed: %v", err)
	}
	fuData := fuAny.(*u.Obj).Get("data").(*u.Obj)
	if fuData.Get("conversationId") != convID || !strings.Contains(u.Str(fuData.Get("summary")), "Added release checklist") {
		t.Fatalf("unexpected followup result: %s", u.Stringify(fuData))
	}
	msgs, err := cs.Messages(convID, 20)
	if err != nil || len(msgs) != 5 {
		t.Fatalf("expected 5 messages (initial + handoff + reply + followup user + followup reply), got %d err=%v", len(msgs), err)
	}

	// Child depth >= 1 cannot delegate again.
	childCtx := desktop.DeriveChildProvenance(ctx, []string{"p1"}, false)
	blocked := nomiTool.Execute
	blockedAny, _ := blocked(childCtx, u.NewObj("goal", "nested", "done_when", "done"), tools.ExecContext{})
	bo := blockedAny.(*u.Obj)
	if bo.Get("ok") != false || !slices.Contains([]string{"delegation_depth"}, u.Str(bo.Get("error").(*u.Obj).Get("code"))) {
		t.Fatalf("expected delegation_depth error for child context, got %s", u.Stringify(bo))
	}
}

type desktopScratchProvider struct {
	defs     []tools.Definition
	homeDir  string
	userData string
}

func (p *desktopScratchProvider) Get(string) blm.LLMProvider                      { return p }
func (p *desktopScratchProvider) List() []blm.LLMProvider                         { return []blm.LLMProvider{p} }
func (p *desktopScratchProvider) Resolve(string) (blm.LLMProvider, *string, bool) { return p, nil, true }
func (p *desktopScratchProvider) ProviderID() string                              { return "desktop-scratch-test" }
func (p *desktopScratchProvider) Abort(string)                                    {}
func (p *desktopScratchProvider) Stream(context.Context, *blm.ChatRequest, func(blm.ChatChunk)) error {
	return fmt.Errorf("unexpected stream")
}
func (p *desktopScratchProvider) WithTools(defs []tools.Definition) blm.ToolRunner {
	p.defs = defs
	return p
}
func (p *desktopScratchProvider) find(name string) tools.Definition {
	for _, d := range p.defs {
		if d.Name == name {
			return d
		}
	}
	return tools.Definition{}
}
func (p *desktopScratchProvider) Chat(ctx context.Context, _ *blm.ChatRequest) (*blm.ChatResponse, error) {
	officeDef := p.find("office_create")
	if officeDef.Execute == nil {
		return nil, fmt.Errorf("expected office_create available for unbound manual bot")
	}
	resAny, err := officeDef.Execute(ctx, u.NewObj(
		"filename", "sample.docx",
		"text", "桌面示例文档",
		"destination", "desktop",
	), tools.ExecContext{})
	if err != nil {
		return nil, err
	}
	if ro := resAny.(*u.Obj); ro.Get("ok") != true {
		return nil, fmt.Errorf("office_create desktop failed: %s", u.Stringify(ro))
	}
	writeDef := p.find("fs_write_text")
	if writeDef.Execute == nil {
		return nil, fmt.Errorf("missing fs_write_text")
	}
	wAny, err := writeDef.Execute(ctx, u.NewObj(
		"path", "helper.py",
		"text", "print('ok')\n",
		"mode", "create",
	), tools.ExecContext{})
	if err != nil {
		return nil, err
	}
	if wo := wAny.(*u.Obj); wo.Get("ok") != true {
		return nil, fmt.Errorf("scratch fs_write_text failed: %s", u.Stringify(wo))
	}
	return &blm.ChatResponse{Content: "done"}, nil
}

func TestUnboundGeneralBotDesktopAndScratchNeverPolluteGitRepos(t *testing.T) {
	tmp := t.TempDir()
	fakeHome := filepath.Join(tmp, "home")
	desktopDir := filepath.Join(fakeHome, "Desktop")
	if err := os.MkdirAll(desktopDir, 0o755); err != nil {
		t.Fatal(err)
	}
	repoA := filepath.Join(tmp, "nomi")
	repoB := filepath.Join(tmp, "router-one")
	initTestGitRepo(t, repoA, map[string]string{"README.md": "nomi\n"})
	initTestGitRepo(t, repoB, map[string]string{"README.md": "router\n"})

	check := func(dir string) (string, string) {
		abs, _ := filepath.Abs(dir)
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			return real, ""
		}
		return abs, ""
	}
	projs := projects.New(projects.Deps{File: filepath.Join(tmp, "projects.json"), Check: check})
	if _, err := projs.Create("nomi", repoA, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := projs.Create("router-one", repoB, nil); err != nil {
		t.Fatal(err)
	}

	broker := desktop.NewPermissionBroker(filepath.Join(tmp, "perm.json"), desktop.GuardEnv{Platform: desktop.Platform()}, desktop.BrokerOpts{})
	broker.PermissionMode = func() desktop.PermMode { return "auto" }
	broker.AutoApprove = func() bool { return true }
	broker.ProjectRoots = func(id string) (string, []string) {
		r := projs.Roots(id)
		return r.Primary, r.Extra
	}
	broker.ProjectName = func(id string) string {
		p, _ := projs.Get(id)
		return p.Name
	}

	reg := tools.NewInMemory()
	trash := desktop.NewAppTrash(filepath.Join(tmp, "trash"), nil)
	journal := desktop.NewUndoJournal(filepath.Join(tmp, "undo.json"), trash, nil)
	audit := desktop.NewAuditLog(filepath.Join(tmp, "audit"), nil)
	for _, td := range igtools.DesktopTools(igtools.DeskDeps{
		Broker:  broker,
		Audit:   audit,
		Journal: journal,
		Trash:   trash,
		HomeDir: func() (string, error) { return fakeHome, nil },
	}) {
		reg.Register(td)
	}

	store, err := bots.NewStore(filepath.Join(tmp, "bots.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	engine := bots.NewEngine(bots.EngineDeps{
		Store:        store,
		ListProjects: func() []bots.ProjectSummary { return projectSummariesOf(projs) },
		ResolveProjectRoot: func(id string) string {
			p, ok := projs.Get(id)
			if !ok {
				return ""
			}
			return p.Primary
		},
	})
	prov := &desktopScratchProvider{homeDir: fakeHome, userData: tmp}
	app := &bootstrapApp{
		userData:     tmp,
		toolRegistry: reg,
		desktopSvc:   &desktop.Service{Broker: broker, Audit: audit, Journal: journal},
		b8:           &knowledgehandlers.Bundle{Bots: &bots.Service{Store: store, Engine: engine}},
	}
	app.wireBotRunners(facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return prov },
		Tools: func() tools.Registry { return reg },
	}), nil)

	bot, err := store.UpsertBot(bots.BotSpec{
		ID:      "bot-unbound-gen",
		Name:    "通用助理",
		Enabled: true,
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
		ID:             "run-desktop-docx",
		BotID:          bot.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "帮我在桌面生成一个示例word"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err = engine.Execute(context.Background(), bot, run)
	if err != nil || run.Status != bots.RunCompleted {
		t.Fatalf("expected RunCompleted without review pause, got status=%s err=%v", run.Status, err)
	}
	if _, err := os.Stat(filepath.Join(desktopDir, "sample.docx")); err != nil {
		t.Fatalf("expected sample.docx on desktop: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "bot-scratch", safeBotConvID(bot.ID), "helper.py")); err != nil {
		t.Fatalf("expected helper.py in bot-scratch: %v", err)
	}
	if changed := delegate.GitChanged(repoA); len(changed) != 0 {
		t.Fatalf("repoA polluted: %v", changed)
	}
	if changed := delegate.GitChanged(repoB); len(changed) != 0 {
		t.Fatalf("repoB polluted: %v", changed)
	}
	if leases, _ := store.ListActiveResourceLeases(run.ID); len(leases) != 0 {
		t.Fatalf("expected 0 worktree leases, got %+v", leases)
	}
}

func TestIsolatedReviewTitleSingleVsMultiProject(t *testing.T) {
	single := &botWork{
		run:  "r1",
		node: "n1",
		state: bots.WorkProgress{
			Pending: "multi_project_review",
			ProjectTxs: []bots.ProjectWorktreeTx{
				{ProjectID: "p1", ProjectName: "nomi", Isolated: true, Status: "isolated", ChangedFileCount: 1, ChangedFiles: []string{"a.txt"}},
			},
		},
	}
	singlePause := single.pause()
	if !strings.Contains(singlePause.Title, "nomi") || strings.Contains(singlePause.Title, "跨项目") || strings.Contains(singlePause.Title, "Multi-project") {
		t.Fatalf("single-project review title should name repo and not say multi-project, got %q", singlePause.Title)
	}

	multi := &botWork{
		run:  "r2",
		node: "n1",
		state: bots.WorkProgress{
			Pending: "multi_project_review",
			ProjectTxs: []bots.ProjectWorktreeTx{
				{ProjectID: "p1", ProjectName: "nomi", Isolated: true, Status: "isolated", ChangedFileCount: 1, ChangedFiles: []string{"a.txt"}},
				{ProjectID: "p2", ProjectName: "router-one", Isolated: true, Status: "isolated", ChangedFileCount: 1, ChangedFiles: []string{"b.txt"}},
			},
		},
	}
	multiPause := multi.pause()
	if !strings.Contains(multiPause.Title, "跨项目") && !strings.Contains(multiPause.Title, "Multi-project") {
		t.Fatalf("multi-project review title should say multi-project, got %q", multiPause.Title)
	}
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

func TestMultiProjectNonOverlappingHeadMoveAndKeepBranchOrDiscard(t *testing.T) {
	// 1. Main repo HEAD advances on an unrelated file -> applies cleanly without false HEAD conflict.
	store, engine, _, repoA, repoB, _, _ := setupMultiProjectEnv(t, false)
	bot, err := store.UpsertBot(bots.BotSpec{
		ID:      "bot-mp-head",
		Name:    "Head Move Bot",
		Enabled: true,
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
		ID:             "run-head-clean",
		BotID:          bot.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "update repo-a and repo-b"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err = engine.Execute(context.Background(), bot, run)
	if err != nil || run.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval, got status=%s err=%v", run.Status, err)
	}

	// Commit an unrelated file on main repoA and repoB (non-overlapping with a.txt / b.txt).
	for _, dir := range []string{repoA, repoB} {
		if err := os.WriteFile(filepath.Join(dir, "unrelated.txt"), []byte("unrelated\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runGitTest(t, dir, "add", "unrelated.txt")
		runGitTest(t, dir, "-c", "commit.gpgsign=false", "commit", "-q", "-m", "unrelated commit")
	}

	items, _ := store.ListInbox(bot.ID, bots.HITLPending)
	run, err = engine.ResolveHITL(context.Background(), items[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run.Status != bots.RunCompleted {
		t.Fatalf("expected non-overlapping HEAD advance to apply cleanly, got status=%s err=%v", run.Status, err)
	}
	if bA, _ := os.ReadFile(filepath.Join(repoA, "a.txt")); string(bA) != "updated A\n" {
		t.Fatalf("repoA/a.txt not applied: %q", string(bA))
	}

	// 2. Conflict retry increments RetryAttempts, and keep_branch completes while keeping branch + draft reply.
	store2, engine2, _, repoA2, repoB2, _, prov2 := setupMultiProjectEnv(t, false)
	bot2, _ := store2.UpsertBot(bot)
	run2, _ := store2.CreateRun(bots.BotRun{
		ID:             "run-keep-branch",
		BotID:          bot2.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "update repo-a and repo-b"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	run2, err = engine2.Execute(context.Background(), bot2, run2)
	if err != nil || run2.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval, got status=%s err=%v", run2.Status, err)
	}
	if err := os.WriteFile(filepath.Join(repoB2, "b.txt"), []byte("conflict local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	items2, _ := store2.ListInbox(bot2.ID, bots.HITLPending)
	run2, err = engine2.ResolveHITL(context.Background(), items2[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run2.Status != bots.RunWaitingApproval {
		t.Fatalf("expected retry pause on conflict, got %s err=%v", run2.Status, err)
	}
	// Second retry increments RetryAttempts -> 2.
	items2, _ = store2.ListInbox(bot2.ID, bots.HITLPending)
	run2, err = engine2.ResolveHITL(context.Background(), items2[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run2.Status != bots.RunWaitingApproval {
		t.Fatalf("expected second retry pause, got %s err=%v", run2.Status, err)
	}
	items2, _ = store2.ListInbox(bot2.ID, bots.HITLPending)
	if ra, _ := items2[0].ImpactDiff["retryAttempts"].(float64); ra != 2 {
		t.Fatalf("expected retryAttempts=2 in inbox impactDiff, got %v", items2[0].ImpactDiff["retryAttempts"])
	}
	// Finish with keep_branch -> completes run, preserves bot/* branch, and invokes LLM for final report when DraftReply is empty.
	run2, err = engine2.ResolveHITL(context.Background(), items2[0].ID, bots.HITLResolution{
		Action:  bots.HITLActionApprove,
		Payload: map[string]any{"mode": "keep_branch"},
	})
	if err != nil || run2.Status != bots.RunCompleted {
		t.Fatalf("expected completed on keep_branch, got %s err=%v", run2.Status, err)
	}
	if prov2.calls != 2 {
		t.Fatalf("expected final summarization LLM call on keep_branch without draftReply, got %d", prov2.calls)
	}
	cp2, err := store2.GetCheckpoint(run2.ID, "n_reply")
	if err != nil {
		t.Fatal(err)
	}
	if cp2.Output != "Finalized multi-project update" {
		t.Fatalf("expected finalized reply on keep_branch, got %#v", cp2.Output)
	}
	if bA2, _ := os.ReadFile(filepath.Join(repoA2, "a.txt")); string(bA2) != "updated A\n" {
		t.Fatalf("repoA2 should stay applied, got %q", string(bA2))
	}
	wp2, _ := store2.LoadProgress(run2.ID, "n_reply")
	var preservedBranch string
	for _, tx := range wp2.ProjectTxs {
		if tx.ProjectID == prov2.projBID {
			preservedBranch = tx.BranchName
		}
	}
	if !strings.HasPrefix(preservedBranch, "bot/") {
		t.Fatalf("expected preserved bot/* branch, got %q", preservedBranch)
	}

	// 3. Discard without DraftReply cleans up isolated worktrees, invokes LLM for final report, and completes run.
	store3, engine3, _, repoA3, _, _, prov3 := setupMultiProjectEnv(t, false)
	bot3, _ := store3.UpsertBot(bot)
	run3, _ := store3.CreateRun(bots.BotRun{
		ID:             "run-discard",
		BotID:          bot3.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "update repo-a and repo-b"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	run3, err = engine3.Execute(context.Background(), bot3, run3)
	if err != nil || run3.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval, got %s err=%v", run3.Status, err)
	}
	items3, _ := store3.ListInbox(bot3.ID, bots.HITLPending)
	run3, err = engine3.ResolveHITL(context.Background(), items3[0].ID, bots.HITLResolution{
		Action:  bots.HITLActionApprove,
		Payload: map[string]any{"mode": "discard"},
	})
	if err != nil || run3.Status != bots.RunCompleted {
		t.Fatalf("expected completed on discard, got %s err=%v", run3.Status, err)
	}
	if prov3.calls != 2 {
		t.Fatalf("expected final summarization LLM call on discard without draftReply, got %d", prov3.calls)
	}
	cp3, err := store3.GetCheckpoint(run3.ID, "n_reply")
	if err != nil {
		t.Fatal(err)
	}
	if cp3.Output != "Finalized multi-project update" {
		t.Fatalf("expected finalized reply on discard, got %#v", cp3.Output)
	}
	if bA3, _ := os.ReadFile(filepath.Join(repoA3, "a.txt")); string(bA3) != "orig A\n" {
		t.Fatalf("repoA3 should remain untouched after discard, got %q", string(bA3))
	}
	if rem3, _ := store3.ListActiveResourceLeases(run3.ID); len(rem3) != 0 {
		t.Fatalf("expected 0 leases after discard, got %+v", rem3)
	}

	// 4. Post-turn DraftReply with discard skips redundant second LLM call and preserves DraftReply as output.
	tmp4 := t.TempDir()
	repoA4 := filepath.Join(tmp4, "repo-a")
	initTestGitRepo(t, repoA4, map[string]string{"a.txt": "orig A\n"})
	check4 := func(dir string) (string, string) {
		abs, _ := filepath.Abs(dir)
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			return real, ""
		}
		return abs, ""
	}
	projs4 := projects.New(projects.Deps{File: filepath.Join(tmp4, "projects.json"), Check: check4})
	pA4, err := projs4.Create("repo-a", repoA4, nil)
	if err != nil {
		t.Fatal(err)
	}
	broker4 := desktop.NewPermissionBroker(filepath.Join(tmp4, "perm.json"), desktop.GuardEnv{Platform: desktop.Platform()}, desktop.BrokerOpts{})
	broker4.PermissionMode = func() desktop.PermMode { return "auto" }
	broker4.AutoApprove = func() bool { return true }
	broker4.ProjectRoots = func(id string) (string, []string) {
		r := projs4.Roots(id)
		return r.Primary, r.Extra
	}
	broker4.ProjectName = func(id string) string {
		p, _ := projs4.Get(id)
		return p.Name
	}
	reg4 := tools.NewInMemory()
	trash4 := desktop.NewAppTrash(filepath.Join(tmp4, "trash"), nil)
	for _, td := range igtools.DesktopTools(igtools.DeskDeps{
		Broker:  broker4,
		Audit:   desktop.NewAuditLog(filepath.Join(tmp4, "audit"), nil),
		Journal: desktop.NewUndoJournal(filepath.Join(tmp4, "undo.json"), trash4, nil),
		Trash:   trash4,
	}) {
		reg4.Register(td)
	}
	store4, err := bots.NewStore(filepath.Join(tmp4, "bots.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store4.Close() })
	engine4 := bots.NewEngine(bots.EngineDeps{
		Store:        store4,
		ListProjects: func() []bots.ProjectSummary { return projectSummariesOf(projs4) },
		ResolveProjectRoot: func(id string) string {
			p, ok := projs4.Get(id)
			if !ok {
				return ""
			}
			return p.Primary
		},
	})
	prov4 := &draftReplyAuditProvider{repoAPath: repoA4, projAID: pA4.ID}
	app4 := &bootstrapApp{
		toolRegistry: reg4,
		desktopSvc:   &desktop.Service{Broker: broker4},
		b8:           &knowledgehandlers.Bundle{Bots: &bots.Service{Store: store4, Engine: engine4}},
	}
	app4.wireBotRunners(facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return prov4 },
		Tools: func() tools.Registry { return reg4 },
	}), nil)
	bot4, err := store4.UpsertBot(bot)
	if err != nil {
		t.Fatal(err)
	}
	run4, err := store4.CreateRun(bots.BotRun{
		ID:             "run-draft-reply-discard-and-keep",
		BotID:          bot4.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "audit repo-a"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	run4, err = engine4.Execute(context.Background(), bot4, run4)
	if err != nil || run4.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval for draft reply audit, got status=%s err=%v", run4.Status, err)
	}
	items4, _ := store4.ListInbox(bot4.ID, bots.HITLPending)
	run4, err = engine4.ResolveHITL(context.Background(), items4[0].ID, bots.HITLResolution{
		Action:  bots.HITLActionApprove,
		Payload: map[string]any{"mode": "discard"},
	})
	if err != nil || run4.Status != bots.RunCompleted {
		t.Fatalf("expected completed on draft reply discard, got status=%s err=%v", run4.Status, err)
	}
	if prov4.calls != 1 {
		t.Fatalf("expected no redundant second LLM call when DraftReply is present, got %d", prov4.calls)
	}
	if bA4, _ := os.ReadFile(filepath.Join(repoA4, "a.txt")); string(bA4) != "orig A\n" {
		t.Fatalf("repoA4 should remain untouched after discard, got %q", string(bA4))
	}
	if rem4, _ := store4.ListActiveResourceLeases(run4.ID); len(rem4) != 0 {
		t.Fatalf("expected 0 leases after draft reply discard, got %+v", rem4)
	}
	cp4, err := store4.GetCheckpoint(run4.ID, "n_reply")
	if err != nil {
		t.Fatal(err)
	}
	if cp4.Output != "Release readiness audit: PASS" {
		t.Fatalf("expected DraftReply preserved as output, got %#v", cp4.Output)
	}
}

type draftReplyAuditProvider struct {
	defs      []tools.Definition
	repoAPath string
	projAID   string
	calls     int
}

func (p *draftReplyAuditProvider) Get(string) blm.LLMProvider                      { return p }
func (p *draftReplyAuditProvider) List() []blm.LLMProvider                         { return []blm.LLMProvider{p} }
func (p *draftReplyAuditProvider) Resolve(string) (blm.LLMProvider, *string, bool) { return p, nil, true }
func (p *draftReplyAuditProvider) ProviderID() string                              { return "draft-reply-audit-test" }
func (p *draftReplyAuditProvider) Abort(string)                                    {}
func (p *draftReplyAuditProvider) Stream(context.Context, *blm.ChatRequest, func(blm.ChatChunk)) error {
	return fmt.Errorf("unexpected stream")
}
func (p *draftReplyAuditProvider) WithTools(defs []tools.Definition) blm.ToolRunner {
	p.defs = defs
	return p
}
func (p *draftReplyAuditProvider) Chat(ctx context.Context, _ *blm.ChatRequest) (*blm.ChatResponse, error) {
	p.calls++
	for _, d := range p.defs {
		if d.Name == "fs_edit" && d.Execute != nil {
			res, err := d.Execute(ctx, u.NewObj(
				"path", filepath.Join(p.repoAPath, "a.txt"),
				"edits", []any{u.NewObj("oldText", "orig A\n", "newText", "audit temp\n")},
			), tools.ExecContext{})
			if err != nil {
				return nil, err
			}
			if ro, ok := res.(*u.Obj); ok && ro.Get("ok") != true {
				return nil, fmt.Errorf("fs_edit failed: %s", u.Stringify(ro))
			}
			break
		}
	}
	return &blm.ChatResponse{Content: "Release readiness audit: PASS"}, nil
}

type timeoutWorktreeProvider struct {
	defs      []tools.Definition
	repoAPath string
}

func (p *timeoutWorktreeProvider) Get(string) blm.LLMProvider                      { return p }
func (p *timeoutWorktreeProvider) List() []blm.LLMProvider                         { return []blm.LLMProvider{p} }
func (p *timeoutWorktreeProvider) Resolve(string) (blm.LLMProvider, *string, bool) { return p, nil, true }
func (p *timeoutWorktreeProvider) ProviderID() string                              { return "timeout-wt-test" }
func (p *timeoutWorktreeProvider) Abort(string)                                    {}
func (p *timeoutWorktreeProvider) Stream(context.Context, *blm.ChatRequest, func(blm.ChatChunk)) error {
	return fmt.Errorf("unexpected stream")
}
func (p *timeoutWorktreeProvider) WithTools(defs []tools.Definition) blm.ToolRunner {
	p.defs = defs
	return p
}
func (p *timeoutWorktreeProvider) Chat(ctx context.Context, _ *blm.ChatRequest) (*blm.ChatResponse, error) {
	for _, d := range p.defs {
		if d.Name == "fs_edit" && d.Execute != nil {
			res, err := d.Execute(ctx, u.NewObj(
				"path", filepath.Join(p.repoAPath, "a.txt"),
				"edits", []any{u.NewObj("oldText", "orig A\n", "newText", "partial work before timeout\n")},
			), tools.ExecContext{})
			if err != nil {
				return nil, err
			}
			if ro, ok := res.(*u.Obj); ok && ro.Get("ok") != true {
				return nil, fmt.Errorf("fs_edit failed: %s", u.Stringify(ro))
			}
			break
		}
	}
	return nil, context.DeadlineExceeded
}

func TestRunBotWorkPreservesIsolatedWorktreeOnTimeout(t *testing.T) {
	tmp := t.TempDir()
	repo := filepath.Join(tmp, "repoA")
	initTestGitRepo(t, repo, map[string]string{"a.txt": "orig A\n"})
	// Dirty the main tree so botWork isolates edits into a worktree.
	if err := os.WriteFile(filepath.Join(repo, "dirty.txt"), []byte("uncommitted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := bots.NewStore(filepath.Join(tmp, "bots.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	prov := &timeoutWorktreeProvider{repoAPath: repo}
	bot := bots.BotSpec{
		ID:      "bot-timeout-wt",
		Name:    "Release Bot",
		Enabled: true,
		Source:  "user",
		Capabilities: bots.CapabilityGrant{
			ProjectID:    "projA",
			AllowedTools: []string{"fs_edit"},
		},
		Playbook: bots.PlaybookDAG{
			SchemaVersion: bots.SchemaVersion,
			Nodes: []bots.DAGNode{
				{ID: "n_trigger", Type: bots.NodeTrigger, Config: map[string]any{"kind": "manual"}},
				{ID: "n_reply", Type: bots.NodeLLM, Config: map[string]any{"prompt": "edit and timeout"}},
			},
			Edges: []bots.DAGEdge{{ID: "e1", Source: "n_trigger", Target: "n_reply"}},
		},
	}
	bot, err = store.UpsertBot(bot)
	if err != nil {
		t.Fatal(err)
	}
	run, err := store.CreateRun(bots.BotRun{
		ID:          "run-timeout-wt",
		BotID:       bot.ID,
		TriggerKind: "manual",
		Status:      bots.RunRunning,
		LeaseOwner:  "lease-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = store.UpsertCheckpoint(bots.StepCheckpoint{
		RunID:   run.ID,
		NodeID:  "n_reply",
		Attempt: 1,
		Status:  bots.StepRunning,
	})

	// Build minimal fs_edit tool bound to EnsureWriteScope worktree.
	fsEdit := tools.Definition{
		Name: "fs_edit",
		Execute: func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
			p, _ := desktop.ProvenanceFrom(ctx)
			wt, werr := p.EnsureWriteScope(ctx, "fs_edit", "projA", filepath.Join(repo, "a.txt"))
			if werr != nil {
				return nil, werr
			}
			target := filepath.Join(wt, "a.txt")
			if err := os.WriteFile(target, []byte("partial work before timeout\n"), 0o644); err != nil {
				return nil, err
			}
			return u.NewObj("ok", true), nil
		},
	}
	reg := tools.NewInMemory()
	reg.Register(fsEdit)
	chat := facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return prov },
		Tools: func() tools.Registry { return reg },
	})
	app := &bootstrapApp{
		toolRegistry: reg,
		b8:           &knowledgehandlers.Bundle{Bots: &bots.Service{Store: store}},
	}
	eng2 := bots.NewEngine(bots.EngineDeps{
		Store: store,
		LLM: func(lctx context.Context, req bots.LLMRequest) (bots.LLMResponse, error) {
			bgCtx := desktop.WithBackground(lctx, &desktop.BackgroundRun{Level: 3})
			_, _, rerr := app.runBotWork(bgCtx, chat, &facade.ChatStreamOptions{
				Tools:    []string{"fs_edit"},
				Messages: []blm.ChatMessage{{Role: "user", Content: "go"}},
			}, run.ID, "n_reply", true, botWorkMeta{
				BotID:             bot.ID,
				BotName:           bot.Name,
				Attempt:           1,
				ProjectBound:      true,
				AllowedProjects:   []bots.ProjectSummary{{ID: "projA", Name: "repoA", Primary: repo}},
				AllowedProjectIDs: []string{"projA"},
				ManualClean:       true,
			})
			return bots.LLMResponse{}, rerr
		},
	})
	app.b8.Bots.Engine = eng2
	app.b8.Bots.SetResourceLeaseReclaimer(app.botResourceLeaseReclaimer())
	_, execErr := eng2.Execute(context.Background(), bot, run)
	if !errors.Is(execErr, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", execErr)
	}
	prog, err := store.LoadProgress(run.ID, "n_reply")
	if err != nil {
		t.Fatal(err)
	}
	if len(prog.ProjectTxs) != 1 || prog.ProjectTxs[0].Status != "conflict_preserved" || prog.ProjectTxs[0].BranchName == "" {
		t.Fatalf("expected preserved branch on timeout, got %+v", prog.ProjectTxs)
	}
	wt := prog.ProjectTxs[0].WorktreePath
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("expected preserved worktree to survive reclaimRunLeases(false): %v", err)
	}
	if got := delegate.GitCurrentBranch(repo); got == prog.ProjectTxs[0].BranchName {
		t.Fatalf("expected main repo branch untouched")
	}
	// Verify preserved branch actually exists with the partial commit.
	branchCmd := exec.Command("git", "-C", repo, "show", prog.ProjectTxs[0].BranchName+":a.txt")
	out, err := branchCmd.Output()
	if err != nil || string(out) != "partial work before timeout\n" {
		t.Fatalf("preserved branch missing partial edit: err=%v out=%q", err, string(out))
	}
}
