package swarm_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/runtime/igtools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/cli/harness"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/coding/swarm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type fakeHarness struct {
	mu       sync.Mutex
	nextID   int
	tabs     map[string]*util.Obj
	optsLog  []harness.CreateTabOpts
	sends    []string
	frozen   map[string]bool
	canceled []string
	onSend   func(tabID, prompt string)
	sendErr  func(tabID, prompt string) error
}

func newFakeHarness() *fakeHarness {
	return &fakeHarness{
		tabs:   map[string]*util.Obj{},
		frozen: map[string]bool{},
	}
}

func (f *fakeHarness) CreateTab(opts harness.CreateTabOpts) (*util.Obj, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.optsLog = append(f.optsLog, opts)
	f.nextID++
	id := "tab-" + string(rune('a'-1+f.nextID))
	tab := util.NewObj("id", id, "backend", opts.Backend, "cwd", opts.Cwd, "title", opts.Title,
		"modelOverride", opts.ModelOverride, "source", opts.Source, "reasoningEffort", opts.ReasoningEffort,
		"swarmId", opts.SwarmID, "swarmWorker", opts.SwarmWorker)
	f.tabs[id] = tab
	return tab.Clone(), nil
}

func (f *fakeHarness) SendTab(id, prompt string) (*util.Obj, error) {
	f.mu.Lock()
	cb := f.onSend
	errFn := f.sendErr
	if errFn != nil {
		f.mu.Unlock()
		if err := errFn(id, prompt); err != nil {
			return nil, err
		}
		f.mu.Lock()
	}
	f.sends = append(f.sends, id+":"+prompt)
	f.mu.Unlock()
	if cb != nil {
		cb(id, prompt)
	}
	return util.NewObj("text", "ok"), nil
}

func (f *fakeHarness) CancelTab(id string) {
	f.mu.Lock()
	f.canceled = append(f.canceled, id)
	f.mu.Unlock()
}

func (f *fakeHarness) FreezeTab(id string, _ []int, _ string) bool {
	f.mu.Lock()
	f.frozen[id] = true
	f.mu.Unlock()
	return true
}

func (f *fakeHarness) ThawTab(id string) bool {
	f.mu.Lock()
	delete(f.frozen, id)
	f.mu.Unlock()
	return true
}

func (f *fakeHarness) TabPids(id string) []int   { return []int{100} }
func (f *fakeHarness) ListTabs() *util.Obj       { return util.NewObj("tabs", []any{}) }
func (f *fakeHarness) RecentCwds() []string      { return nil }
func (f *fakeHarness) LastTabUsage(string) *swarm.Usage {
	return &swarm.Usage{InputTokens: 120, OutputTokens: 30, CostUsd: 0.01}
}

func (f *fakeHarness) sentCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sends)
}

type fakeEvents struct {
	mu   sync.Mutex
	list []string
}

func (e *fakeEvents) Publish(ch string, _ any) {
	e.mu.Lock()
	e.list = append(e.list, ch)
	e.mu.Unlock()
}

type fakeCheckpoint struct {
	calls int
}

func (c *fakeCheckpoint) Capture(_ context.Context, _, turnID, _ string) (string, error) {
	c.calls++
	return turnID, nil
}

type fakeMcp struct {
	revoked []string
}

func (m *fakeMcp) Revoke(tabID string) { m.revoked = append(m.revoked, tabID) }

type fakeDesktop struct{}

func (fakeDesktop) WorkspaceOf(any) desktop.Workspace { return desktop.Workspace{} }
func (fakeDesktop) Guard(p any, _ string, _ bool) desktop.GuardResult {
	s, _ := p.(string)
	return desktop.GuardResult{OK: true, Real: s}
}
func (fakeDesktop) GuardIn(_ desktop.Workspace, p any, _ string, _ bool) desktop.GuardResult {
	s, _ := p.(string)
	return desktop.GuardResult{OK: true, Real: s}
}

func initGitRepo(t *testing.T, dir string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	run("init")
	run("config", "user.name", "Test")
	run("config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "README.md")
	run("commit", "-m", "init")
}

func TestSwarmLifecycleAndPersistenceRecovery(t *testing.T) {
	root := t.TempDir()
	fh := newFakeHarness()
	ev := &fakeEvents{}
	svc := swarm.New(swarm.Deps{
		Root:          root,
		Harness:       fh,
		Events:        ev,
		InstalledCLIs: func() []string { return []string{"claude", "codex"} },
		DefaultCwd:    func() string { return t.TempDir() },
	})

	sess, err := svc.Start(swarm.StartInput{
		ConversationID: "conv-1",
		Title:          "支付重构",
		Goal:           "重构支付并补齐测试",
		PreferredCLIs:  []string{"claude", "codex"},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if sess.Status != swarm.StatusActive || !svc.HasActiveForConversation("conv-1") {
		t.Fatalf("expected active swarm, got %+v", sess)
	}
	if _, err := svc.Start(swarm.StartInput{ConversationID: "conv-1", Goal: "dup"}); err != swarm.ErrAlreadyActive {
		t.Fatalf("expected ErrAlreadyActive, got %v", err)
	}

	w1, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "coder", Role: "开发", WorkspaceMode: swarm.WorkspaceInherit, Brief: "实现逻辑",
	})
	if err != nil || w1.CLI != "claude" {
		t.Fatalf("worker 1 = %+v err=%v", w1, err)
	}
	w2, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "reviewer", Role: "只读审查", WorkspaceMode: swarm.WorkspaceInherit, Brief: "审查",
	})
	if err != nil || w2.CLI != "codex" {
		t.Fatalf("expected heterogeneous CLI codex, got %+v err=%v", w2, err)
	}

	// 模拟应用重启：从磁盘重加载，运行中状态应收敛为 stopped
	reloaded := swarm.New(swarm.Deps{Root: root})
	got := reloaded.GetByConversation("conv-1")
	if got == nil || got.Status != swarm.StatusStopped {
		t.Fatalf("expected stopped after restart, got %+v", got)
	}
	if got.Workers[0].Status != swarm.WorkerStopped {
		t.Fatalf("expected worker stopped after restart, got %+v", got.Workers[0])
	}
}

func TestSwarmProposalAcceptAndDecline(t *testing.T) {
	fh := newFakeHarness()
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude"} },
	})

	done := make(chan bool, 1)
	go func() {
		accepted, _, err := svc.Propose(context.Background(), swarm.ProposalInput{
			ConversationID: "conv-p1",
			Title:          "联合审查",
			Goal:           "审查代码",
			Summary:        "拆为两个视角",
			SuggestedWorkers: []swarm.ProposedWorker{
				{Name: "sec", Role: "安全审查", WorkspaceMode: swarm.WorkspaceInherit},
			},
		})
		if err != nil {
			t.Errorf("Propose err: %v", err)
		}
		done <- accepted
	}()

	// 给 Propose 短暂时间挂入 proposals 表，通过 list 或直接查找有点困难，改由 events 捕获
	ev := &fakeEvents{}
	var propID string
	var mu sync.Mutex
	capEvents := &captureEvents{onPub: func(ch string, payload any) {
		ev.Publish(ch, payload)
		if ch == "swarm.proposal" {
			if p, ok := payload.(swarm.Proposal); ok && p.Status == "pending" {
				mu.Lock()
				propID = p.ProposalID
				mu.Unlock()
			}
		}
	}}
	svc2 := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        capEvents,
		InstalledCLIs: func() []string { return []string{"claude"} },
	})
	done2 := make(chan bool, 1)
	go func() {
		accepted, sess, err := svc2.Propose(context.Background(), swarm.ProposalInput{
			ConversationID: "conv-p2",
			Title:          "并行开发",
			Goal:           "前后端并行",
			Summary:        "拆分两个角色",
		})
		if err != nil || !accepted || sess == nil {
			t.Errorf("expected accepted, got accepted=%v sess=%v err=%v", accepted, sess, err)
		}
		done2 <- accepted
	}()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		id := propID
		mu.Unlock()
		if id != "" {
			if ok, sess, err := svc2.RespondProposal(id, true, []string{"claude"}, nil); err != nil || !ok || sess == nil {
				t.Fatalf("RespondProposal failed: ok=%v sess=%v err=%v", ok, sess, err)
			}
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !<-done2 {
		t.Fatal("expected accepted=true")
	}
	_ = done
}

type captureEvents struct {
	onPub func(ch string, payload any)
}

func (c *captureEvents) Publish(ch string, payload any) { c.onPub(ch, payload) }

func TestBoardMentionRoutingAndReviewCap(t *testing.T) {
	fh := newFakeHarness()
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude", "codex"} },
		DefaultCwd:    func() string { return t.TempDir() },
	})
	sess, _ := svc.Start(swarm.StartInput{ConversationID: "conv-b", Goal: "互审"})
	w1, _ := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{Name: "coder", Role: "开发", WorkspaceMode: swarm.WorkspaceInherit, Brief: "写代码"})
	w2, _ := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{Name: "rev", Role: "审查", WorkspaceMode: swarm.WorkspaceInherit, Brief: "审代码"})

	// 等首次启动发送记录完成
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && fh.sentCount() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	svc.OnTabFinished(w1.TabID, true, "初版完成", "")
	svc.OnTabFinished(w2.TabID, true, "准备审查", "")

	// 连续互审打回达到上限 DefaultMaxReviewRounds (3) 次
	for i := 0; i < swarm.DefaultMaxReviewRounds; i++ {
		if _, err := svc.PostMessage(sess.ID, "rev", swarm.KindReview, "@coder 请修改问题", nil); err != nil {
			t.Fatalf("PostMessage round %d: %v", i+1, err)
		}
		time.Sleep(25 * time.Millisecond)
		svc.OnTabFinished(w1.TabID, true, "已改", "")
	}

	before := fh.sentCount()
	// 第 4 次应被护栏拦下并写入系统提醒，不再唤醒 coder
	if _, err := svc.PostMessage(sess.ID, "rev", swarm.KindReview, "@coder 再改一次", nil); err != nil {
		t.Fatalf("PostMessage cap: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if fh.sentCount() != before {
		t.Fatalf("expected guardrail to stop waking coder after %d review rounds", swarm.DefaultMaxReviewRounds)
	}
	cur := svc.Get(sess.ID)
	last := cur.Board[len(cur.Board)-1]
	if last.Kind != swarm.KindSystem || !slices.Contains(last.Mentions, "coordinator") {
		t.Fatalf("expected system guardrail post mentioning coordinator, got %+v", last)
	}
}

func TestPauseResumeStopAndWorktreeMerge(t *testing.T) {
	repo := t.TempDir()
	initGitRepo(t, repo)

	fh := newFakeHarness()
	cp := &fakeCheckpoint{}
	mcp := &fakeMcp{}
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Desktop:       fakeDesktop{},
		Events:        &fakeEvents{},
		Checkpoint:    cp,
		Mcp:           mcp,
		InstalledCLIs: func() []string { return []string{"claude", "codex"} },
		DefaultCwd:    func() string { return repo },
	})

	sess, err := svc.Start(swarm.StartInput{ConversationID: "conv-m", Goal: "并行修改不同文件"})
	if err != nil {
		t.Fatal(err)
	}
	w1, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "w1", Role: "前端", WorkspaceMode: swarm.WorkspaceWorktree, Brief: "写 a.txt",
	})
	if err != nil || w1.WorktreePath == "" {
		t.Fatalf("expected worktree for w1, got %+v err=%v", w1, err)
	}
	w2, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "w2", Role: "后端", WorkspaceMode: swarm.WorkspaceWorktree, Brief: "写 b.txt",
	})
	if err != nil || w2.WorktreePath == "" {
		t.Fatalf("expected worktree for w2, got %+v err=%v", w2, err)
	}

	// PauseAll / ResumeAll
	paused, err := svc.PauseAll(sess.ID)
	if err != nil || paused.Status != swarm.StatusPaused {
		t.Fatalf("PauseAll failed: %+v err=%v", paused, err)
	}
	resumed, err := svc.ResumeAll(sess.ID)
	if err != nil || resumed.Status != swarm.StatusActive {
		t.Fatalf("ResumeAll failed: %+v err=%v", resumed, err)
	}

	if err := os.WriteFile(filepath.Join(w1.WorktreePath, "a.txt"), []byte("from w1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w2.WorktreePath, "b.txt"), []byte("from w2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := svc.MergeWorktrees(context.Background(), sess.ID)
	if err != nil || !res.Ok {
		t.Fatalf("MergeWorktrees failed: %+v err=%v", res, err)
	}
	if cp.calls != 1 {
		t.Fatalf("expected pre-merge checkpoint capture, got %d", cp.calls)
	}
	if !slices.Contains(res.MergedFiles, "a.txt") || !slices.Contains(res.MergedFiles, "b.txt") {
		t.Fatalf("expected a.txt and b.txt in mergedFiles, got %v", res.MergedFiles)
	}
	if _, err := os.Stat(filepath.Join(repo, "a.txt")); err != nil {
		t.Fatalf("a.txt not landed in main repo: %v", err)
	}

	// 验证 Stop 释放 MCP token
	sess2, _ := svc.Start(swarm.StartInput{ConversationID: "conv-stop", Goal: "测试停止"})
	ws, _ := svc.AddWorker(context.Background(), sess2.ID, swarm.AddWorkerInput{
		Name: "solo", Role: "开发", WorkspaceMode: swarm.WorkspaceInherit, Brief: "工作",
	})
	stopped, err := svc.Stop(sess2.ID, "")
	if err != nil || stopped.Status != swarm.StatusStopped {
		t.Fatalf("Stop failed: %+v err=%v", stopped, err)
	}
	if !slices.Contains(mcp.revoked, ws.TabID) {
		t.Fatalf("expected MCP token revoked for %s", ws.TabID)
	}
}

func TestWorkerMCPIsolation(t *testing.T) {
	fh := newFakeHarness()
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude"} },
		DefaultCwd:    func() string { return t.TempDir() },
	})
	s1, _ := svc.Start(swarm.StartInput{ConversationID: "c1", Goal: "g1"})
	s2, _ := svc.Start(swarm.StartInput{ConversationID: "c2", Goal: "g2"})
	w1, _ := svc.AddWorker(context.Background(), s1.ID, swarm.AddWorkerInput{Name: "alpha", Role: "r", WorkspaceMode: swarm.WorkspaceInherit, Brief: "b1"})
	_, _ = svc.AddWorker(context.Background(), s2.ID, swarm.AddWorkerInput{Name: "beta", Role: "r", WorkspaceMode: swarm.WorkspaceInherit, Brief: "b2"})

	mcpTools := map[string]tools.Definition{}
	for _, d := range svc.WorkerMCPTools() {
		mcpTools[d.Name] = d
	}
	// 无 tab 身份应拒绝
	if _, err := mcpTools["swarm_read_board"].Execute(context.Background(), util.NewObj(), tools.ExecContext{}); err == nil {
		t.Fatal("expected error without requester tabID")
	}
	// w1 只可读 s1 并只以 alpha 身份向 s1 发帖，绝不会串入 s2
	ctxW1 := igtools.WithRequester(context.Background(), w1.TabID)
	if _, err := mcpTools["swarm_post_message"].Execute(ctxW1, util.NewObj("content", "来自 alpha 的进度"), tools.ExecContext{}); err != nil {
		t.Fatalf("swarm_post_message err: %v", err)
	}
	if len(svc.Get(s2.ID).Board) != 2 {
		t.Fatalf("s2 board expected 2 posts (system + brief), got %d", len(svc.Get(s2.ID).Board))
	}
	for _, p := range svc.Get(s2.ID).Board {
		if p.From == "alpha" {
			t.Fatal("s2 board must not be polluted by w1")
		}
	}
	if _, err := mcpTools["swarm_report_done"].Execute(ctxW1, util.NewObj("summary", "搞定", "changed_files", []any{"x.go"}), tools.ExecContext{}); err != nil {
		t.Fatalf("swarm_report_done err: %v", err)
	}
	got1 := svc.Get(s1.ID)
	if got1.Workers[0].Status != swarm.WorkerDone || !slices.Contains(got1.Workers[0].ChangedFiles, "x.go") {
		t.Fatalf("expected worker done with changed file x.go, got %+v", got1.Workers[0])
	}
}

func TestSwarmPreferredRunnersCliByModel(t *testing.T) {
	fh := newFakeHarness()
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude", "codex"} },
		DefaultCwd:    func() string { return t.TempDir() },
	})
	sess, err := svc.Start(swarm.StartInput{
		ConversationID: "conv-runners",
		Goal:           "同 CLI 多模型 + 异构模型分工",
		PreferredRunners: []swarm.RunnerSpec{
			{CLI: "claude", Source: "official", Model: "claude-opus-4-6", ReasoningEffort: "high"},
			{CLI: "claude", Source: "thirdParty", Model: "deepseek/deepseek-chat"},
			{CLI: "codex", Source: "thirdParty", Model: "openai/gpt-5.4", ReasoningEffort: "medium"},
		},
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if !slices.Equal(sess.PreferredCLIs, []string{"claude", "codex"}) {
		t.Fatalf("expected derived preferredCLIs=[claude codex], got %v", sess.PreferredCLIs)
	}

	// 第 1 位按顺序轮转拿第 1 个（claude / opus）
	w1, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "arch", Role: "架构", WorkspaceMode: swarm.WorkspaceInherit, Brief: "设计方案",
	})
	if err != nil {
		t.Fatalf("AddWorker 1: %v", err)
	}
	// 第 2 位显式点名 claude（未指定 model）应自动拿到第二个 claude 配置（deepseek-chat）
	w2, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "coder", Role: "实现", CLI: "claude", WorkspaceMode: swarm.WorkspaceInherit, Brief: "写代码",
	})
	if err != nil {
		t.Fatalf("AddWorker 2: %v", err)
	}
	// 第 3 位按顺序轮转到 codex / gpt-5.4
	w3, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "rev", Role: "审查", WorkspaceMode: swarm.WorkspaceInherit, Brief: "审代码",
	})
	if err != nil {
		t.Fatalf("AddWorker 3: %v", err)
	}

	if w1.CLI != "claude" || w1.Model != "claude-opus-4-6" || w1.ReasoningEffort != "high" {
		t.Fatalf("unexpected w1: %+v", w1)
	}
	if w2.CLI != "claude" || w2.Model != "deepseek/deepseek-chat" || w2.Source != "thirdParty" {
		t.Fatalf("unexpected w2: %+v", w2)
	}
	if w3.CLI != "codex" || w3.Model != "openai/gpt-5.4" || w3.ReasoningEffort != "medium" {
		t.Fatalf("unexpected w3: %+v", w3)
	}
	fh.mu.Lock()
	defer fh.mu.Unlock()
	if len(fh.optsLog) != 3 {
		t.Fatalf("expected 3 CreateTabOpts logged, got %d", len(fh.optsLog))
	}
	if fh.optsLog[1].ModelOverride != "deepseek/deepseek-chat" || fh.optsLog[2].Source != "thirdParty" {
		t.Fatalf("expected harness opts propagated, got %+v", fh.optsLog)
	}
}

func TestSwarmRouteRunnerByComplexity(t *testing.T) {
	fh := newFakeHarness()
	var calls []string
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude", "codex"} },
		RouteRunner: func(kind, complexity string) *swarm.RunnerSpec {
			calls = append(calls, kind+":"+complexity)
			if kind == "review" {
				return &swarm.RunnerSpec{CLI: "codex", Source: "official", Model: "gpt-5.4", ReasoningEffort: "high"}
			}
			if complexity == "complex" {
				return &swarm.RunnerSpec{CLI: "claude", Source: "official", Model: "claude-opus-4-6", ReasoningEffort: "xhigh"}
			}
			return &swarm.RunnerSpec{CLI: "claude", Source: "thirdParty", Model: "maas/deepseek-v4.1-flash", ReasoningEffort: "low"}
		},
		DefaultCwd: func() string { return t.TempDir() },
	})
	sess, err := svc.Start(swarm.StartInput{
		ConversationID: "conv-route",
		Goal:           "按复杂度自动路由子代理",
	})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	w1, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "arch", Role: "架构实现", Kind: "coding", Complexity: "complex", WorkspaceMode: swarm.WorkspaceInherit, Brief: "实现主逻辑",
	})
	if err != nil {
		t.Fatalf("AddWorker 1: %v", err)
	}
	// 不填 Kind，从 Role="安全审查" 自动推断为 review
	w2, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "rev", Role: "安全审查", WorkspaceMode: swarm.WorkspaceInherit, Brief: "交叉审查",
	})
	if err != nil {
		t.Fatalf("AddWorker 2: %v", err)
	}
	if w1.CLI != "claude" || w1.Model != "claude-opus-4-6" || w1.ReasoningEffort != "xhigh" {
		t.Fatalf("unexpected routed w1: %+v", w1)
	}
	if w2.CLI != "codex" || w2.Model != "gpt-5.4" || w2.ReasoningEffort != "high" {
		t.Fatalf("unexpected routed w2: %+v", w2)
	}
	if !slices.Equal(calls, []string{"coding:complex", "review:"}) {
		t.Fatalf("unexpected RouteRunner calls: %v", calls)
	}
}

func TestSwarmCrossNomiNotificationAndLinkPeer(t *testing.T) {
	root := t.TempDir()
	now := time.Unix(1700000000, 0)
	svc := swarm.New(swarm.Deps{
		Root:          root,
		Harness:       newFakeHarness(),
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude"} },
		ListConversations: func() []swarm.PeerConversation {
			return []swarm.PeerConversation{
				{ConversationID: "conv-a", Title: "桌面端重构"},
				{ConversationID: "conv-b", Title: "移动端联调"},
			}
		},
		Now: func() time.Time { return now },
	})
	sess, err := svc.Start(swarm.StartInput{ConversationID: "conv-a", Goal: "改造服务端契约"})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := svc.LinkPeer(sess.ID, "", "conv-b", "", false)
	if err != nil {
		t.Fatalf("LinkPeer failed: %v", err)
	}
	if len(updated.LinkedPeers) != 1 || updated.LinkedPeers[0].Title != "移动端联调" {
		t.Fatalf("expected auto-resolved peer title, got %+v", updated.LinkedPeers)
	}
	peers := svc.ListNomiPeers("conv-a")
	if len(peers) != 1 || peers[0].ConversationID != "conv-b" || !peers[0].Linked {
		t.Fatalf("expected conv-b linked in ListNomiPeers, got %+v", peers)
	}

	n1, err := svc.NotifyPeer(swarm.NotifyPeerInput{
		FromConversationID: "conv-a",
		FromActor:          "coordinator",
		ToConversationID:   "conv-b",
		Content:            "v2 接口字段已冻结",
		Kind:               "handoff",
	})
	if err != nil {
		t.Fatalf("NotifyPeer failed: %v", err)
	}
	// 10 秒内同内容防重复
	nDup, err := svc.NotifyPeer(swarm.NotifyPeerInput{
		FromConversationID: "conv-a",
		FromActor:          "coordinator",
		ToConversationID:   "conv-b",
		Content:            "v2 接口字段已冻结",
	})
	if err != nil || nDup.ID != n1.ID {
		t.Fatalf("expected deduplicated notification ID %s, got %+v err=%v", n1.ID, nDup, err)
	}

	if got := svc.Inbox("conv-b", false); len(got) != 1 || got[0].FromTitle != "桌面端重构" {
		t.Fatalf("expected 1 unread inbox item from 桌面端重构, got %+v", got)
	}
	if !svc.HasUnreadNotifications("conv-b") {
		t.Fatal("expected HasUnreadNotifications true")
	}

	// 持久化恢复验证
	svcReloaded := swarm.New(swarm.Deps{Root: root})
	if got := svcReloaded.Inbox("conv-b", false); len(got) != 1 || got[0].ID != n1.ID {
		t.Fatalf("expected persisted inbox item after reload, got %+v", got)
	}
	acked, err := svcReloaded.AckNotification(n1.ID, "acknowledged", false)
	if err != nil || acked.Status != "acknowledged" {
		t.Fatalf("AckNotification failed: %+v err=%v", acked, err)
	}
	if svcReloaded.HasUnreadNotifications("conv-b") {
		t.Fatal("expected HasUnreadNotifications false after ack")
	}
}

func TestSwarmClustersAggregationAndTriggeredTrace(t *testing.T) {
	fh := newFakeHarness()
	tick := int64(1700001000)
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude", "codex"} },
		DefaultCwd:    func() string { return t.TempDir() },
		ListConversations: func() []swarm.PeerConversation {
			return []swarm.PeerConversation{
				{ConversationID: "conv-1", Title: "服务端改造"},
				{ConversationID: "conv-2", Title: "客户端联调"},
				{ConversationID: "conv-3", Title: "独立文档"},
			}
		},
		Now: func() time.Time {
			tick++
			return time.Unix(tick, 0)
		},
	})

	s1, err := svc.Start(swarm.StartInput{ConversationID: "conv-1", Title: "后端重构", Goal: "改造接口"})
	if err != nil {
		t.Fatal(err)
	}
	w1, err := svc.AddWorker(context.Background(), s1.ID, swarm.AddWorkerInput{
		Name: "coder", Role: "开发", WorkspaceMode: swarm.WorkspaceInherit, Brief: "写接口",
	})
	if err != nil {
		t.Fatal(err)
	}
	w2, err := svc.AddWorker(context.Background(), s1.ID, swarm.AddWorkerInput{
		Name: "rev", Role: "审查", WorkspaceMode: swarm.WorkspaceInherit, Brief: "审接口",
	})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && fh.sentCount() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	svc.OnTabFinished(w1.TabID, true, "接口写完", "")
	svc.OnTabFinished(w2.TabID, true, "准备审查", "")

	post, err := svc.PostMessage(s1.ID, "coder", swarm.KindHandoff, "@rev 请帮我审查接口变更", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(post.TriggeredWorkers, []string{"rev"}) {
		t.Fatalf("expected TriggeredWorkers=[rev], got %+v", post.TriggeredWorkers)
	}

	// conv-1 联结 conv-2 并向 conv-2 发跨主通知；conv-3 独立成第 2 组蜂群
	if _, err := svc.LinkPeer(s1.ID, "", "conv-2", "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.NotifyPeer(swarm.NotifyPeerInput{
		FromConversationID: "conv-1",
		FromActor:          "coordinator",
		ToConversationID:   "conv-2",
		Content:            "后端接口 v2 已就绪，可开始联调",
		Kind:               "handoff",
	}); err != nil {
		t.Fatal(err)
	}
	s3, err := svc.Start(swarm.StartInput{ConversationID: "conv-3", Title: "文档同步", Goal: "补 README"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddWorker(context.Background(), s3.ID, swarm.AddWorkerInput{
		Name: "writer", Role: "文档", WorkspaceMode: swarm.WorkspaceInherit, Brief: "写文档",
	}); err != nil {
		t.Fatal(err)
	}

	clusters := svc.Clusters()
	if len(clusters) != 2 {
		t.Fatalf("expected 2 clusters (multi-nomi + standalone), got %d: %+v", len(clusters), clusters)
	}

	var multi *swarm.Cluster
	for i := range clusters {
		if clusters[i].NomiCount == 2 {
			multi = &clusters[i]
			break
		}
	}
	if multi == nil {
		t.Fatalf("expected one 2-nomi cluster, got %+v", clusters)
	}
	if multi.WorkerCount != 2 {
		t.Fatalf("expected WorkerCount=2 in multi cluster, got %d", multi.WorkerCount)
	}
	hasDispatch := false
	hasTriggeredHandoff := false
	hasPeerNotify := false
	for _, h := range multi.Hops {
		if h.Action == "dispatch" && h.ToID == "worker:conv-1:coder" && h.Triggered {
			hasDispatch = true
		}
		if h.FromID == "worker:conv-1:coder" && h.ToID == "worker:conv-1:rev" && h.Triggered {
			hasTriggeredHandoff = true
		}
		if h.Action == "peer_notify" && h.FromID == "nomi:conv-1" && h.ToID == "nomi:conv-2" {
			hasPeerNotify = true
		}
	}
	if !hasDispatch || !hasTriggeredHandoff || !hasPeerNotify {
		t.Fatalf("expected dispatch + triggered handoff + peer_notify hops, got %+v", multi.Hops)
	}
}

func TestSwarmIsolationJoinableConsultHandoffDepthAndWorktreeOverlap(t *testing.T) {
	repoDir := t.TempDir()
	initGitRepo(t, repoDir)
	root := t.TempDir()
	fh := newFakeHarness()
	tick := int64(1700002000)

	svc := swarm.New(swarm.Deps{
		Root:          root,
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude"} },
		DefaultCwd:    func() string { return repoDir },
		ListConversations: func() []swarm.PeerConversation {
			return []swarm.PeerConversation{
				{ConversationID: "dev-1", Title: "鉴权改造", ProjectID: "proj-1", Preview: "修改鉴权逻辑"},
				{ConversationID: "dev-2", Title: "语音优化", ProjectID: "proj-1", Preview: "优化音频延迟"},
				{ConversationID: "qa-1", Title: "集成测试", ProjectID: "proj-1", Preview: "负责运行全量集成回归测试"},
				{ConversationID: "other-qa", Title: "别仓测试", ProjectID: "proj-2", Preview: "别的仓库"},
			}
		},
		ConsultConversation: func(_ context.Context, targetConvID, fromTitle, question string) (string, error) {
			return targetConvID + "(" + fromTitle + ") 已答复: " + question, nil
		},
		Now: func() time.Time {
			tick++
			return time.Unix(tick, 0)
		},
	})

	s1, err := svc.Start(swarm.StartInput{ConversationID: "dev-1", ProjectID: "proj-1", Goal: "改造鉴权"})
	if err != nil {
		t.Fatal(err)
	}
	s2, err := svc.Start(swarm.StartInput{ConversationID: "dev-2", ProjectID: "proj-1", Goal: "语音加速"})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 默认绝对隔离：同项目未开启 joinable 且未 LinkPeer 的 dev-2 对 dev-1 不可见且禁止调用
	if visible := svc.DiscoverablePeers("dev-1", "proj-1"); len(visible) != 0 {
		t.Fatalf("expected zero discoverable peers by default, got %+v", visible)
	}
	if _, err := svc.ConsultPeer(context.Background(), "dev-1", "proj-1", "dev-2", "你改了啥？"); !errors.Is(err, swarm.ErrPeerNotAuthorized) {
		t.Fatalf("expected ErrPeerNotAuthorized for unlinked peer consult, got %v", err)
	}
	if _, err := svc.NotifyPeer(swarm.NotifyPeerInput{
		FromConversationID: "dev-1",
		FromProjectID:      "proj-1",
		FromActor:          "coordinator",
		ToConversationID:   "dev-2",
		Content:            "试试越权调用",
		Kind:               "handoff",
		AutoWake:           true,
	}); !errors.Is(err, swarm.ErrPeerNotAuthorized) {
		t.Fatalf("expected ErrPeerNotAuthorized for unlinked coordinator notify, got %v", err)
	}

	// 2. 开启 qa-1 与 other-qa 为「可被蜂群」：同项目 dev-1 自动发现 qa-1，看不到跨项目的 other-qa
	if _, err := svc.SetJoinable("qa-1", true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetJoinable("other-qa", true); err != nil {
		t.Fatal(err)
	}
	visible := svc.DiscoverablePeers("dev-1", "proj-1")
	if len(visible) != 1 || visible[0].ConversationID != "qa-1" || visible[0].Relation != "joinable" || !visible[0].Joinable {
		t.Fatalf("expected only same-project joinable qa-1, got %+v", visible)
	}

	// 3. 同步只读问询 ConsultPeer 并生成 consult 轨迹跳
	rec, err := svc.ConsultPeer(context.Background(), "dev-1", "proj-1", "qa-1", "跑测试前置命令是什么？")
	if err != nil {
		t.Fatalf("ConsultPeer failed: %v", err)
	}
	if rec.ToConversationID != "qa-1" || rec.Answer == "" {
		t.Fatalf("unexpected consult record: %+v", rec)
	}

	// 4. 异步续接 AutoWake 递增深度并触发 MaxPeerHopDepth=3 降级护栏
	n1, err := svc.NotifyPeer(swarm.NotifyPeerInput{
		FromConversationID: "dev-1", FromProjectID: "proj-1", FromActor: "coordinator",
		ToConversationID: "qa-1", Content: "研发完成请验 1", Kind: "handoff", AutoWake: true,
	})
	if err != nil || !n1.AutoWake || n1.HopDepth != 1 {
		t.Fatalf("expected hop1 AutoWake=true, got %+v err=%v", n1, err)
	}
	n2, err := svc.NotifyPeer(swarm.NotifyPeerInput{
		FromConversationID: "qa-1", FromProjectID: "proj-1", FromActor: "coordinator",
		ToConversationID: "dev-1", Content: "失败打回 2", Kind: "handoff", AutoWake: true,
	})
	if err != nil || !n2.AutoWake || n2.HopDepth != 2 {
		t.Fatalf("expected hop2 AutoWake=true, got %+v err=%v", n2, err)
	}
	n3, err := svc.NotifyPeer(swarm.NotifyPeerInput{
		FromConversationID: "dev-1", FromProjectID: "proj-1", FromActor: "coordinator",
		ToConversationID: "qa-1", Content: "再修再测 3", Kind: "handoff", AutoWake: true,
	})
	if err != nil || !n3.AutoWake || n3.HopDepth != 3 {
		t.Fatalf("expected hop3 AutoWake=true, got %+v err=%v", n3, err)
	}
	n4, err := svc.NotifyPeer(swarm.NotifyPeerInput{
		FromConversationID: "qa-1", FromProjectID: "proj-1", FromActor: "coordinator",
		ToConversationID: "dev-1", Content: "超过3跳应降级", Kind: "handoff", AutoWake: true,
	})
	if err != nil || n4.AutoWake {
		t.Fatalf("expected hop4 AutoWake=false downgrade, got %+v err=%v", n4, err)
	}

	// 5. 同项目存在多活跃独立蜂群时，非明确只读 Worker 自动升级为 worktree 隔离 + 重叠雷达
	w1, err := svc.AddWorker(context.Background(), s1.ID, swarm.AddWorkerInput{
		Name: "w1", Role: "后端开发", Kind: "coding", WorkspaceMode: swarm.WorkspaceInherit, Brief: "写鉴权",
	})
	if err != nil {
		t.Fatal(err)
	}
	if w1.WorkspaceMode != swarm.WorkspaceWorktree {
		t.Fatalf("expected auto upgrade to worktree when sibling active swarm in same project, got %s", w1.WorkspaceMode)
	}
	w2, err := svc.AddWorker(context.Background(), s2.ID, swarm.AddWorkerInput{
		Name: "w2", Role: "音频开发", Kind: "coding", WorkspaceMode: swarm.WorkspaceInherit, Brief: "写音频",
	})
	if err != nil {
		t.Fatal(err)
	}
	if w2.WorkspaceMode != swarm.WorkspaceWorktree {
		t.Fatalf("expected s2 worker auto upgrade to worktree, got %s", w2.WorkspaceMode)
	}

	// 在两边 worktree 同时修改 README.md，触发 OverlappingSwarms 预警
	if err := os.WriteFile(filepath.Join(w1.WorktreePath, "README.md"), []byte("edit-1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w2.WorktreePath, "README.md"), []byte("edit-2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.OnTabFinished(w1.TabID, true, "done 1", "")
	svc.OnTabFinished(w2.TabID, true, "done 2", "")

	snap1 := svc.Get(s1.ID)
	if snap1 == nil || len(snap1.OverlappingSwarms) != 1 || snap1.OverlappingSwarms[0].SwarmID != s2.ID || !slices.Equal(snap1.OverlappingSwarms[0].Files, []string{"README.md"}) {
		t.Fatalf("expected overlap warning on README.md with %s, got %+v", s2.ID, snap1.OverlappingSwarms)
	}

	// 验证 Clusters() 中同时包含 consult 跳与 peer_notify 跳
	clusters := svc.Clusters()
	hasConsult := false
	for _, cl := range clusters {
		for _, h := range cl.Hops {
			if h.Action == "consult" && h.FromID == "nomi:dev-1" && h.ToID == "nomi:qa-1" {
				hasConsult = true
			}
		}
	}
	if !hasConsult {
		t.Fatalf("expected consult hop in clusters, got %+v", clusters)
	}
}

func TestJoinableRolePromptPersistenceAndLegacyMigration(t *testing.T) {
	root := t.TempDir()
	// 1. 兼容旧版本 joinables.json（map[convID]timestamp）
	legacyJSON := `{"legacy-qa":1700000001000}`
	if err := os.WriteFile(filepath.Join(root, "joinables.json"), []byte(legacyJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	convs := []swarm.PeerConversation{
		{ConversationID: "legacy-qa", Title: "历史 QA", ProjectID: "p1", Preview: "旧摘要"},
		{ConversationID: "sec-auditor", Title: "安全守卫", ProjectID: "p1", Preview: "安全审计"},
		{ConversationID: "dev-main", Title: "研发主会话", ProjectID: "p1"},
	}
	deps := swarm.Deps{
		Root:              root,
		ListConversations: func() []swarm.PeerConversation { return convs },
	}
	svc := swarm.New(deps)
	if !svc.IsJoinable("legacy-qa") {
		t.Fatal("expected legacy joinable entry migrated with enabled=true")
	}

	// 2. 设置并持久化「可被蜂群角色提示词」
	role := "  专职依赖与安全边界审查：仅接受只读问询并审查 license 与权限越界风险。  "
	item, err := svc.SetJoinableWithRole("sec-auditor", true, &role)
	if err != nil {
		t.Fatalf("SetJoinableWithRole failed: %v", err)
	}
	wantRole := "专职依赖与安全边界审查：仅接受只读问询并审查 license 与权限越界风险。"
	if !item.Joinable || item.RolePrompt != wantRole || item.Brief != wantRole {
		t.Fatalf("unexpected item: %+v", item)
	}
	if got := svc.JoinableRolePrompt("sec-auditor"); got != wantRole {
		t.Fatalf("expected JoinableRolePrompt=%q, got %q", wantRole, got)
	}

	// 3. DiscoverablePeers 透出 RolePrompt，ListJoinables 亦透出
	peers := svc.DiscoverablePeers("dev-main", "p1")
	var foundSec bool
	for _, p := range peers {
		if p.ConversationID == "sec-auditor" {
			foundSec = true
			if p.RolePrompt != wantRole {
				t.Fatalf("expected DiscoverablePeers RolePrompt=%q, got %q", wantRole, p.RolePrompt)
			}
		}
	}
	if !foundSec {
		t.Fatalf("expected sec-auditor in DiscoverablePeers: %+v", peers)
	}

	// 4. 关闭可被蜂群不丢失已配置角色提示词，重启后仍可恢复并在重开后生效
	if _, err := svc.SetJoinable("sec-auditor", false); err != nil {
		t.Fatal(err)
	}
	if svc.IsJoinable("sec-auditor") || svc.JoinableRolePrompt("sec-auditor") != "" {
		t.Fatal("expected disabled joinable to stop exposing RolePrompt")
	}
	if svc.SavedJoinableRolePrompt("sec-auditor") != wantRole {
		t.Fatalf("expected SavedJoinableRolePrompt kept across disable")
	}

	svcReloaded := swarm.New(deps)
	if svcReloaded.SavedJoinableRolePrompt("sec-auditor") != wantRole {
		t.Fatalf("expected persisted RolePrompt across reload, got %q", svcReloaded.SavedJoinableRolePrompt("sec-auditor"))
	}
	reEnabled, err := svcReloaded.SetJoinable("sec-auditor", true)
	if err != nil || reEnabled.RolePrompt != wantRole {
		t.Fatalf("expected re-enabled session to keep rolePrompt, got %+v err=%v", reEnabled, err)
	}
}

func TestPostMessageReviewBounceReplaysAfterPreviousTurnStillRunning(t *testing.T) {
	fh := newFakeHarness()
	var raceOnce sync.Mutex
	failNext := false
	fh.sendErr = func(tabID, _ string) error {
		raceOnce.Lock()
		defer raceOnce.Unlock()
		if failNext {
			failNext = false
			return errors.New("上一轮尚未结束")
		}
		return nil
	}
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude", "codex"} },
		DefaultCwd:    func() string { return t.TempDir() },
	})
	sess, err := svc.Start(swarm.StartInput{ConversationID: "conv-505", Goal: "互审重放"})
	if err != nil {
		t.Fatal(err)
	}
	wImpl, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "impl", Role: "开发", WorkspaceMode: swarm.WorkspaceInherit, Brief: "实现",
	})
	if err != nil {
		t.Fatal(err)
	}
	wRev, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "rev", Role: "审查", WorkspaceMode: swarm.WorkspaceInherit, Brief: "审查",
	})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && fh.sentCount() < 2 {
		time.Sleep(10 * time.Millisecond)
	}
	svc.OnTabFinished(wImpl.TabID, true, "done", "")
	svc.OnTabFinished(wRev.TabID, true, "ready", "")

	// 模拟 impl 调 report_done 后，在 tab 真正收尾前的瞬间被 rev 打回并命中 previous-turn-still-running
	if _, err := svc.ReportDone(sess.ID, "impl", "初版好了", nil); err != nil {
		t.Fatal(err)
	}
	raceOnce.Lock()
	failNext = true
	raceOnce.Unlock()
	if _, err := svc.PostMessage(sess.ID, "rev", swarm.KindReview, "@impl 请修复空格问题", nil); err != nil {
		t.Fatalf("PostMessage bounce failed: %v", err)
	}

	// 等异步 dispatchWorkerTurn 命中瞬时竞态：不能变成 WorkerError，也不能消耗 ReviewRound
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		cur := svc.Get(sess.ID)
		if cur.Workers[0].Status == swarm.WorkerQueued {
			break
		}
		if cur.Workers[0].Status == swarm.WorkerError {
			t.Fatalf("transient race should not set WorkerError: %+v", cur.Workers[0])
		}
		time.Sleep(10 * time.Millisecond)
	}
	mid := svc.Get(sess.ID)
	if mid.Workers[0].Status != swarm.WorkerQueued || mid.Workers[0].ReviewRound != 0 {
		t.Fatalf("expected WorkerQueued and ReviewRound=0 before tab finish, got %+v", mid.Workers[0])
	}

	// tab 真正结束回调到达后，必须自动重放待发打回消息并正式计入 ReviewRound=1
	before := fh.sentCount()
	svc.OnTabFinished(wImpl.TabID, true, "turn finished", "")
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && fh.sentCount() <= before {
		time.Sleep(10 * time.Millisecond)
	}
	if fh.sentCount() <= before {
		t.Fatal("expected pending bounce wakeup to replay after OnTabFinished")
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		after := svc.Get(sess.ID)
		if after.Workers[0].Status == swarm.WorkerWorking && after.Workers[0].ReviewRound == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	after := svc.Get(sess.ID)
	if after.Workers[0].Status != swarm.WorkerWorking || after.Workers[0].ReviewRound != 1 {
		t.Fatalf("expected Working and ReviewRound=1 after replay, got %+v", after.Workers[0])
	}
}

func TestPostMessageCanReviveErroredWorker(t *testing.T) {
	fh := newFakeHarness()
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude"} },
		DefaultCwd:    func() string { return t.TempDir() },
	})
	sess, _ := svc.Start(swarm.StartInput{ConversationID: "conv-revive", Goal: "复活错误成员"})
	w, _ := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "coder", Role: "开发", WorkspaceMode: swarm.WorkspaceInherit, Brief: "干活",
	})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && fh.sentCount() < 1 {
		time.Sleep(10 * time.Millisecond)
	}
	svc.OnTabFinished(w.TabID, false, "", "process crashed")
	if got := svc.Get(sess.ID).Workers[0]; got.Status != swarm.WorkerError || got.Error == "" {
		t.Fatalf("expected WorkerError, got %+v", got)
	}

	before := fh.sentCount()
	if _, err := svc.PostMessage(sess.ID, "coordinator", swarm.KindDecision, "@coder 重试一次", nil); err != nil {
		t.Fatalf("revive PostMessage failed: %v", err)
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && fh.sentCount() <= before {
		time.Sleep(10 * time.Millisecond)
	}
	if fh.sentCount() <= before {
		t.Fatal("expected @coder to revive errored worker")
	}
	got := svc.Get(sess.ID).Workers[0]
	if got.Status != swarm.WorkerWorking || got.Error != "" {
		t.Fatalf("expected revived worker Working with empty error, got %+v", got)
	}
}

func TestMergeWorktreesRefusesSilentDoneWhenDegradedAndDetectsSubrepoBranches(t *testing.T) {
	wsRoot := t.TempDir() // 非 git 根目录
	subRepo := filepath.Join(wsRoot, "demo")
	if err := os.MkdirAll(subRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	initGitRepo(t, subRepo)
	// 在子仓库创建一个未合入 main 的分支，模拟降级后成员自行切分支的场景
	for _, args := range [][]string{
		{"-C", subRepo, "checkout", "-b", "feat/priority"},
		{"-C", subRepo, "commit", "--allow-empty", "-m", "feat: priority"},
		{"-C", subRepo, "checkout", "-"},
	} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %s %v", args, out, err)
		}
	}

	fh := newFakeHarness()
	svc := swarm.New(swarm.Deps{
		Root:          t.TempDir(),
		Harness:       fh,
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude"} },
		DefaultCwd:    func() string { return wsRoot },
	})
	sess, err := svc.Start(swarm.StartInput{ConversationID: "conv-504", Goal: "子仓库开发"})
	if err != nil {
		t.Fatal(err)
	}
	w, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "impl", Role: "开发", WorkspaceMode: swarm.WorkspaceWorktree, Brief: "在 demo/ 开发",
	})
	if err != nil {
		t.Fatal(err)
	}
	if w.WorkspaceMode != swarm.WorkspaceInherit || !w.WorktreeDegraded || w.RequestedWorkspaceMode != swarm.WorkspaceWorktree {
		t.Fatalf("expected degraded inherit worker, got %+v", w)
	}
	svc.OnTabFinished(w.TabID, true, "done", "")
	_, _ = svc.ReportDone(sess.ID, "impl", "完成", nil)

	// 降级成员被跳过且存在未合并分支时，普通 swarm_merge 绝不能静默返回 ok=true 并置 StatusDone
	res, err := svc.MergeWorktrees(context.Background(), sess.ID)
	if err != nil {
		t.Fatalf("MergeWorktrees unexpected err: %v", err)
	}
	if res.Ok || res.MergeableWorkers != 0 || !slices.Contains(res.DegradedWorkers, "impl") || len(res.UnmergedHints) == 0 {
		t.Fatalf("expected merge blocked with degraded/unmerged details, got %+v", res)
	}
	if cur := svc.Get(sess.ID); cur.Status == swarm.StatusDone {
		t.Fatalf("swarm status must not become Done when degraded merge blocked, got %+v", cur)
	}

	// 用户或主控核实并显式传 Force:true 时方允许收口置 Done
	forced, err := svc.MergeWorktreesWithOptions(context.Background(), sess.ID, swarm.MergeOptions{Force: true})
	if err != nil || !forced.Ok {
		t.Fatalf("expected forced merge to succeed, got %+v err=%v", forced, err)
	}
	if cur := svc.Get(sess.ID); cur.Status != swarm.StatusDone {
		t.Fatalf("expected StatusDone after forced merge, got %s", cur.Status)
	}
}

// 契约里 workers / board / preferredCLIs / mentions 都是必填数组：
// 空数组必须序列化成 []，不能是 null，否则前端 zod 校验报 BAD_OUTPUT
// （表现为新会话 @ 历史会话后第一次发送就提示「Invalid output of 'swarm.start'」，
// 第二次因为已经是 SWARM_ALREADY_ACTIVE 走 catch 分支才"看起来好了"）。
func TestStartOutputKeepsEmptyArraysNotNull(t *testing.T) {
	root := t.TempDir()
	svc := swarm.New(swarm.Deps{
		Root:          root,
		Harness:       newFakeHarness(),
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude"} },
		DefaultCwd:    func() string { return t.TempDir() },
		Now:           func() time.Time { return time.UnixMilli(1700000000000) },
	})
	sess, err := svc.Start(swarm.StartInput{
		ConversationID: "conv-empty",
		Goal:           "先不指定 CLI，交给主控路由",
		LinkedPeerIDs:  []string{"hist-1"},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	raw, err := json.Marshal(sess)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, field := range []string{"preferredCLIs", "workers", "board"} {
		if strings.Contains(string(raw), `"`+field+`":null`) {
			t.Fatalf("%s must not be null: %s", field, raw)
		}
	}
	if strings.Contains(string(raw), `"mentions":null`) {
		t.Fatalf("board mentions must not be null: %s", raw)
	}
	// 新加的 worker 还没产出文件：changedFiles 也得是 [] 而不是 null
	if _, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name: "coder", Role: "开发", WorkspaceMode: swarm.WorkspaceInherit, Brief: "先看看代码",
	}); err != nil {
		t.Fatalf("AddWorker: %v", err)
	}
	withWorker := svc.Get(sess.ID)
	if withWorker == nil || len(withWorker.Workers) != 1 {
		t.Fatalf("worker not added: %+v", withWorker)
	}
	raw, err = json.Marshal(withWorker)
	if err != nil {
		t.Fatalf("marshal with worker: %v", err)
	}
	if strings.Contains(string(raw), `"changedFiles":null`) {
		t.Fatalf("worker changedFiles must not be null: %s", raw)
	}
	// 重启后从磁盘读回来也要保持同样形态
	again := swarm.New(swarm.Deps{Root: root})
	got := again.GetByConversation("conv-empty")
	if got == nil {
		t.Fatal("session not persisted")
	}
	raw, err = json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal reloaded: %v", err)
	}
	for _, field := range []string{"preferredCLIs", "workers", "board"} {
		if strings.Contains(string(raw), `"`+field+`":null`) {
			t.Fatalf("reloaded %s must not be null: %s", field, raw)
		}
	}

	// PostMessage 空 mentions 与 MergeWorktrees 空列表也必须保持 []，不能序列化成 null。
	post, err := svc.PostMessage(sess.ID, "coordinator", swarm.KindUpdate, "纯记录消息", nil)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	postRaw, err := json.Marshal(post)
	if err != nil {
		t.Fatalf("marshal post: %v", err)
	}
	if strings.Contains(string(postRaw), `"mentions":null`) {
		t.Fatalf("post mentions must not be null: %s", postRaw)
	}
	merged, err := svc.MergeWorktrees(context.Background(), sess.ID)
	if err != nil {
		t.Fatalf("MergeWorktrees: %v", err)
	}
	mergeRaw, err := json.Marshal(merged)
	if err != nil {
		t.Fatalf("marshal merge: %v", err)
	}
	for _, field := range []string{"mergedFiles", "conflictedFiles"} {
		if strings.Contains(string(mergeRaw), `"`+field+`":null`) {
			t.Fatalf("merge %s must not be null: %s", field, mergeRaw)
		}
	}
}

func TestLoadFromDiskReconcilesGatewayUsage(t *testing.T) {
	root := t.TempDir()
	now := time.Unix(1700000000, 0)
	svc := swarm.New(swarm.Deps{
		Root:          root,
		Harness:       newFakeHarness(),
		Events:        &fakeEvents{},
		InstalledCLIs: func() []string { return []string{"claude"} },
		Now:           func() time.Time { return now },
	})
	sess, err := svc.Start(swarm.StartInput{
		ConversationID: "conv-reconcile",
		Title:          "从main拉最新的分支",
		Goal:           "检查新模型参数",
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	w, err := svc.AddWorker(context.Background(), sess.ID, swarm.AddWorkerInput{
		Name:          "kling-v3",
		Role:          "只读审查",
		CLI:           "claude",
		Model:         "provider/deepseek-v4.1-flash",
		WorkspaceMode: swarm.WorkspaceInherit,
		Brief:         "检查参数",
	})
	if err != nil {
		t.Fatalf("AddWorker: %v", err)
	}
	// 写入虚高历史费用到会话文件，模拟升级前落盘的错账
	sessPath := filepath.Join(root, "sessions", sess.ID+".json")
	raw, err := os.ReadFile(sessPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	var disk swarm.Session
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	disk.Status = swarm.StatusDone
	disk.Workers[0].Status = swarm.WorkerDone
	disk.Workers[0].Usage = &swarm.Usage{InputTokens: 541123, OutputTokens: 5188, CacheReadTokens: 533248, CostUsd: 35.237178}
	disk.Usage = &swarm.Usage{InputTokens: 541123, OutputTokens: 5188, CacheReadTokens: 533248, CostUsd: 35.237178}
	patched, _ := json.MarshalIndent(&disk, "", "  ")
	if err := os.WriteFile(sessPath, patched, 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// 重启后通过 TabUsageInWindow 从网关账本重新核算，自动修正内存与磁盘
	reloaded := swarm.New(swarm.Deps{
		Root: root,
		TabUsageInWindow: func(tabID, model string, fromMs, toMs int64) *swarm.Usage {
			if tabID != w.TabID || model != "provider/deepseek-v4.1-flash" {
				t.Fatalf("unexpected lookup tabID=%s model=%s", tabID, model)
			}
			return &swarm.Usage{InputTokens: 6107423, OutputTokens: 70711, CacheReadTokens: 5864576, CostUsd: 0.7809}
		},
	})
	got := reloaded.Get(sess.ID)
	if got == nil || got.Usage == nil {
		t.Fatal("expected reconciled session usage")
	}
	if got.Usage.CostUsd != 0.7809 || got.Workers[0].Usage.CostUsd != 0.7809 {
		t.Fatalf("expected reconciled cost 0.7809, got session=%v worker=%v", got.Usage.CostUsd, got.Workers[0].Usage.CostUsd)
	}
	// 验证磁盘文件也已同步自愈
	rawAfter, err := os.ReadFile(sessPath)
	if err != nil {
		t.Fatalf("ReadFile after: %v", err)
	}
	var diskAfter swarm.Session
	if err := json.Unmarshal(rawAfter, &diskAfter); err != nil {
		t.Fatalf("Unmarshal after: %v", err)
	}
	if diskAfter.Usage == nil || diskAfter.Usage.CostUsd != 0.7809 {
		t.Fatalf("expected persisted session cost updated to 0.7809, got %+v", diskAfter.Usage)
	}
}
