package bots

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMatchProjectForText(t *testing.T) {
	projects := []ProjectSummary{
		{ID: "p_1", Name: "nomi-ai", Primary: "/Users/dev/self/nomi-ai"},
		{ID: "p_2", Name: "other-site", Primary: "/Users/dev/work/web-portal"},
	}

	if got, ok := MatchProjectForText("你可以找到项目里面的nomi-ai", projects); !ok || got.ID != "p_1" {
		t.Fatalf("exact name match failed: got=%+v ok=%v", got, ok)
	}
	if got, ok := MatchProjectForText("帮我发布 nomi 的 2.6.3 版本", projects); !ok || got.ID != "p_1" {
		t.Fatalf("unique token match failed: got=%+v ok=%v", got, ok)
	}
	if got, ok := MatchProjectForText("check web-portal build", projects); !ok || got.ID != "p_2" {
		t.Fatalf("basename match failed: got=%+v ok=%v", got, ok)
	}
	if got, ok := MatchProjectForText("你好，今天天气如何", projects); ok {
		t.Fatalf("expected no match for unrelated text, got=%+v", got)
	}

	ambiguous := []ProjectSummary{
		{ID: "p_1", Name: "nomi-ai", Primary: "/work/nomi-ai"},
		{ID: "p_2", Name: "nomi-docs", Primary: "/work/nomi-docs"},
	}
	if got, ok := MatchProjectForText("发布 nomi 版本", ambiguous); ok {
		t.Fatalf("expected ambiguous token match to return false, got=%+v", got)
	}
	if got, ok := MatchProjectForText("在 nomi-ai 里构建", ambiguous); !ok || got.ID != "p_1" {
		t.Fatalf("expected exact match over ambiguous list, got=%+v ok=%v", got, ok)
	}
}

func TestManualBotAutoDiscoversProjectsAndHistory(t *testing.T) {
	tmp := t.TempDir()
	nomiDir := filepath.Join(tmp, "nomi-ai")
	otherDir := filepath.Join(tmp, "other-app")
	if err := os.MkdirAll(nomiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(otherDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var requests []LLMRequest
	svc, err := NewService(ServiceDeps{
		ListProjects: func() []ProjectSummary {
			return []ProjectSummary{
				{ID: "p_other", Name: "other-app", Primary: otherDir},
				{ID: "p_nomi", Name: "nomi-ai", Primary: nomiDir},
			}
		},
		LLM: func(_ context.Context, req LLMRequest) (LLMResponse, error) {
			mu.Lock()
			requests = append(requests, req)
			mu.Unlock()
			return LLMResponse{Output: "ok-" + req.ProjectID}, nil
		},
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	bot := BotSpec{
		ID:      "bot-release",
		Name:    "发布助手",
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "tr1", Kind: "manual", Enabled: true},
			{ID: "tr2", Kind: "webhook", Enabled: true, Config: map[string]any{"connectorId": "conn1"}},
		},
		SchedulePolicy: SchedulePolicy{Mode: ScheduleSerial, MaxConcurrency: 1},
		Playbook: PlaybookDAG{
			SchemaVersion: SchemaVersion,
			Nodes: []DAGNode{
				{ID: "n_trigger", Type: NodeTrigger, Label: "Trigger"},
				{ID: "n_reply", Type: NodeLLM, Label: "Reply", Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "n_trigger", Target: "n_reply"}},
		},
	}
	if _, err := svc.CreateBot(bot); err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	waitDone := func(runID string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			r, err := svc.Store.GetRun(runID)
			if err == nil && (r.Status == RunCompleted || r.Status == RunFailed) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("run %s did not finish in time", runID)
	}

	// Turn 1: mentions nomi
	r1, err := svc.TriggerManual("bot-release", map[string]any{"message": "发布 nomi 2.6.3 版本"})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(r1.ID)

	// Turn 2: asks about project without repeating previous request; must get Turn 1 in History
	r2, err := svc.TriggerManual("bot-release", map[string]any{"message": "你可以找到项目里面的 nomi-ai"})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(r2.ID)

	mu.Lock()
	snap := append([]LLMRequest(nil), requests...)
	mu.Unlock()

	if len(snap) != 2 {
		t.Fatalf("expected 2 LLM calls, got %d", len(snap))
	}
	req1, req2 := snap[0], snap[1]
	if !req1.EnableProjectTools || req1.ProjectID != "p_nomi" || req1.Cwd != nomiDir {
		t.Fatalf("turn 1 project discovery mismatch: %+v", req1)
	}
	if len(req1.AllowedPaths) != 2 {
		t.Fatalf("expected both safe projects in AllowedPaths, got %v", req1.AllowedPaths)
	}
	if !req2.EnableProjectTools || req2.ProjectID != "p_nomi" || len(req2.History) != 1 {
		t.Fatalf("turn 2 history/project mismatch: project=%q len(history)=%d", req2.ProjectID, len(req2.History))
	}
	if !strings.Contains(req2.History[0].User, "2.6.3") || req2.History[0].Assistant != "ok-p_nomi" {
		t.Fatalf("unexpected history content: %+v", req2.History[0])
	}

	// External tainted trigger must NOT enable project tools or discover projects.
	if err := svc.DeliverInboundTrigger(TriggerEvent{
		TriggerKind:         "webhook",
		TaintedFromExternal: true,
		Payload:             map[string]any{"connectorId": "conn1", "deliveryId": "d-ext", "message": "nomi-ai"},
	}); err != nil {
		t.Fatalf("DeliverInboundTrigger: %v", err)
	}
	reqCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(requests)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && reqCount() < 3 {
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	snap = append([]LLMRequest(nil), requests...)
	mu.Unlock()
	if len(snap) < 3 {
		t.Fatalf("expected external webhook run LLM call")
	}
	if snap[2].EnableProjectTools || snap[2].ProjectID != "" || len(snap[2].Projects) > 0 {
		t.Fatalf("external trigger must not get project discovery, got %+v", snap[2])
	}
}

func TestManualAgentBotAutoDiscoveryRespectsS7Boundaries(t *testing.T) {
	tmp := t.TempDir()
	nomiDir := filepath.Join(tmp, "nomi-ai")
	if err := os.MkdirAll(nomiDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var agentReq *AgentRequest
	svc, err := NewService(ServiceDeps{
		ListProjects: func() []ProjectSummary {
			return []ProjectSummary{{ID: "p_nomi", Name: "nomi-ai", Primary: nomiDir}}
		},
		Agent: func(_ context.Context, req AgentRequest) (AgentResponse, error) {
			cp := req
			mu.Lock()
			agentReq = &cp
			mu.Unlock()
			return AgentResponse{Summary: "done"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Clean manual agent bot without explicit projectId should auto-discover nomi-ai.
	botManual := baseTriggerBot(
		"bot-agent-manual",
		[]DAGNode{{ID: "n_reply", Type: NodeAgent, Config: map[string]any{"brief": "{{ trigger.payload.message }}"}}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "n_reply"}},
	)
	if _, err := svc.CreateBot(botManual); err != nil {
		t.Fatal(err)
	}
	r, err := svc.TriggerManual("bot-agent-manual", map[string]any{"message": "发布 nomi-ai"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, gerr := svc.Store.GetRun(r.ID)
		if gerr == nil && got.Status == RunCompleted {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	gotAgentReq := agentReq
	agentReq = nil
	mu.Unlock()
	if gotAgentReq == nil || gotAgentReq.Cwd != nomiDir || gotAgentReq.ProjectID != "p_nomi" {
		t.Fatalf("expected agent request auto-discovered nomi-ai, got %+v", gotAgentReq)
	}

	// Tainted/external webhook agent bot without projectId/allowedPaths must STILL fail closed (S7).
	botWebhook := BotSpec{
		ID:      "bot-agent-wh",
		Name:    "wh-agent",
		Enabled: true,
		Triggers: []TriggerSpec{
			{ID: "wh", Kind: "webhook", Enabled: true, Config: map[string]any{"connectorId": "conn1"}},
		},
		SchedulePolicy: SchedulePolicy{Mode: ScheduleSerial, MaxConcurrency: 1},
		Playbook: PlaybookDAG{
			SchemaVersion: SchemaVersion,
			Nodes: []DAGNode{
				{ID: "t", Type: NodeTrigger},
				{ID: "a", Type: NodeAgent, Config: map[string]any{"brief": "check nomi-ai"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "t", Target: "a"}},
		},
	}
	if _, err := svc.CreateBot(botWebhook); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeliverInboundTrigger(TriggerEvent{
		TriggerKind:         "webhook",
		TaintedFromExternal: true,
		Payload:             map[string]any{"connectorId": "conn1", "deliveryId": "wh-1"},
	}); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		runs, _ := svc.ListRuns("bot-agent-wh", 5)
		if len(runs) == 1 && (runs[0].Status == RunFailed || runs[0].Status == RunDeadLettered) {
			mu.Lock()
			ran := agentReq != nil
			mu.Unlock()
			if ran {
				t.Fatalf("external agent without grant must not run")
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("expected external unbound agent run to fail with ErrActionDenied (%v)", errors.New("timeout"))
}

func TestManualBotMultiTurnProjectSwitchingAndFollowUp(t *testing.T) {
	tmp := t.TempDir()
	longDir := filepath.Join(tmp, "nomi-ai-platform")
	shortDir := filepath.Join(tmp, "web-app")
	sameADir := filepath.Join(tmp, "proj-a")
	sameBDir := filepath.Join(tmp, "proj-b")
	for _, d := range []string{longDir, shortDir, sameADir, sameBDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var requests []LLMRequest
	svc, err := NewService(ServiceDeps{
		ListProjects: func() []ProjectSummary {
			return []ProjectSummary{
				{ID: "p_long", Name: "nomi-ai-platform", Primary: longDir},
				{ID: "p_short", Name: "web-app", Primary: shortDir},
				{ID: "p_a", Name: "proj-a", Primary: sameADir},
				{ID: "p_b", Name: "proj-b", Primary: sameBDir},
			}
		},
		LLM: func(_ context.Context, req LLMRequest) (LLMResponse, error) {
			mu.Lock()
			requests = append(requests, req)
			mu.Unlock()
			return LLMResponse{Output: "ok-" + req.ProjectID}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	bot := baseTriggerBot(
		"bot-switch",
		[]DAGNode{{ID: "n_reply", Type: NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "n_reply"}},
	)
	if _, err := svc.CreateBot(bot); err != nil {
		t.Fatal(err)
	}

	waitDone := func(runID string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			r, gerr := svc.Store.GetRun(runID)
			if gerr == nil && (r.Status == RunCompleted || r.Status == RunFailed) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("run %s did not finish", runID)
	}

	// Turn 1 mentions long name, Turn 2 switches to shorter name, Turn 3 switches same-length A -> B, Turn 4 follows up.
	msgs := []string{
		"检查 nomi-ai-platform 状态",
		"现在切换到 web-app 看看",
		"帮我看下 proj-a",
		"再看下 proj-b",
		"运行测试",
	}
	wantIDs := []string{"p_long", "p_short", "p_a", "p_b", "p_b"}
	for _, msg := range msgs {
		r, terr := svc.TriggerManual("bot-switch", map[string]any{"message": msg})
		if terr != nil {
			t.Fatal(terr)
		}
		waitDone(r.ID)
	}
	mu.Lock()
	switchReqs := append([]LLMRequest(nil), requests...)
	mu.Unlock()
	if len(switchReqs) != len(wantIDs) {
		t.Fatalf("expected %d requests, got %d", len(wantIDs), len(switchReqs))
	}
	for i, want := range wantIDs {
		if switchReqs[i].ProjectID != want {
			t.Fatalf("turn %d (%q): got projectId=%q, want %q", i+1, msgs[i], switchReqs[i].ProjectID, want)
		}
	}
}

func TestBoundAgentAllowsExtraFolderCwd(t *testing.T) {
	tmp := t.TempDir()
	primaryDir := filepath.Join(tmp, "primary-repo")
	extraDir := filepath.Join(tmp, "extra-docs")
	outsideDir := filepath.Join(tmp, "unrelated")
	for _, d := range []string{primaryDir, extraDir, outsideDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var seenReq *AgentRequest
	svc, err := NewService(ServiceDeps{
		ResolveProjectRoot: func(id string) string {
			if id == "p_multi" {
				return primaryDir
			}
			return ""
		},
		ListProjects: func() []ProjectSummary {
			return []ProjectSummary{{ID: "p_multi", Name: "multi", Primary: primaryDir, Folders: []string{extraDir}}}
		},
		Agent: func(_ context.Context, req AgentRequest) (AgentResponse, error) {
			cp := req
			mu.Lock()
			seenReq = &cp
			mu.Unlock()
			return AgentResponse{Summary: "done"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	botOK := baseTriggerBot(
		"bot-extra-ok",
		[]DAGNode{{ID: "n_reply", Type: NodeAgent, Config: map[string]any{"projectId": "p_multi", "cwd": extraDir, "brief": "check docs"}}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "n_reply"}},
	)
	if _, err := svc.CreateBot(botOK); err != nil {
		t.Fatal(err)
	}
	rOK, err := svc.TriggerManual("bot-extra-ok", map[string]any{"message": "run"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, gerr := svc.Store.GetRun(rOK.ID)
		if gerr == nil && got.Status == RunCompleted {
			break
		}
		if gerr == nil && (got.Status == RunFailed || got.Status == RunDeadLettered) {
			t.Fatalf("expected extra folder cwd to succeed, got status=%s err=%s", got.Status, got.Error)
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	gotSeenReq := seenReq
	mu.Unlock()
	if gotSeenReq == nil || gotSeenReq.Cwd != extraDir {
		t.Fatalf("expected agent cwd=%q, got %+v", extraDir, gotSeenReq)
	}

	botBad := baseTriggerBot(
		"bot-extra-bad",
		[]DAGNode{{ID: "n_reply", Type: NodeAgent, Config: map[string]any{"projectId": "p_multi", "cwd": outsideDir, "brief": "check outside"}}},
		[]DAGEdge{{ID: "e1", Source: "t", Target: "n_reply"}},
	)
	if _, err := svc.CreateBot(botBad); err != nil {
		t.Fatal(err)
	}
	rBad, err := svc.TriggerManual("bot-extra-bad", map[string]any{"message": "run"})
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got, gerr := svc.Store.GetRun(rBad.ID)
		if gerr == nil && (got.Status == RunFailed || got.Status == RunDeadLettered) {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("expected outsideDir cwd to fail")
}

func TestManualBotCustomReplySinkNodeEnablesDiscoveryAndHistory(t *testing.T) {
	tmp := t.TempDir()
	nomiDir := filepath.Join(tmp, "nomi-ai")
	if err := os.MkdirAll(nomiDir, 0o755); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var requests []LLMRequest
	svc, err := NewService(ServiceDeps{
		ListProjects: func() []ProjectSummary {
			return []ProjectSummary{{ID: "p_nomi", Name: "nomi-ai", Primary: nomiDir}}
		},
		LLM: func(_ context.Context, req LLMRequest) (LLMResponse, error) {
			mu.Lock()
			requests = append(requests, req)
			mu.Unlock()
			return LLMResponse{Output: "ok-" + req.NodeID}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	bot := baseTriggerBot(
		"bot-custom-sink",
		[]DAGNode{
			{ID: "n_classify", Type: NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}},
			{ID: "custom_out", Type: NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}},
		},
		[]DAGEdge{
			{ID: "e1", Source: "t", Target: "n_classify"},
			{ID: "e2", Source: "n_classify", Target: "custom_out"},
		},
	)
	if _, err := svc.CreateBot(bot); err != nil {
		t.Fatal(err)
	}

	waitDone := func(runID string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			r, gerr := svc.Store.GetRun(runID)
			if gerr == nil && (r.Status == RunCompleted || r.Status == RunFailed) {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("run %s did not finish", runID)
	}

	r1, err := svc.TriggerManual("bot-custom-sink", map[string]any{"message": "检查 nomi-ai"})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(r1.ID)

	r2, err := svc.TriggerManual("bot-custom-sink", map[string]any{"message": "继续"})
	if err != nil {
		t.Fatal(err)
	}
	waitDone(r2.ID)

	mu.Lock()
	sinkReqs := append([]LLMRequest(nil), requests...)
	mu.Unlock()
	if len(sinkReqs) != 4 {
		t.Fatalf("expected 4 LLM calls across 2 turns, got %d", len(sinkReqs))
	}
	// Turn 2: n_classify (intermediate) must not get project tools; custom_out (sink) must get discovery & history.
	if sinkReqs[2].NodeID != "n_classify" || sinkReqs[2].EnableProjectTools || len(sinkReqs[2].History) != 0 {
		t.Fatalf("intermediate node must not enable project tools/history, got %+v", sinkReqs[2])
	}
	if sinkReqs[3].NodeID != "custom_out" || !sinkReqs[3].EnableProjectTools || sinkReqs[3].ProjectID != "p_nomi" || len(sinkReqs[3].History) != 1 {
		t.Fatalf("custom sink node must enable project tools and history, got %+v", sinkReqs[3])
	}
}

func TestDisabledProjectOpsSuppressesProjectPromptAndTools(t *testing.T) {
	tmp := t.TempDir()
	nomiDir := filepath.Join(tmp, "nomi-ai")
	if err := os.MkdirAll(nomiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	falseVal := false
	var got LLMRequest
	deps := NodeExecutorDeps{
		ListProjects: func() []ProjectSummary {
			return []ProjectSummary{{ID: "p_nomi", Name: "nomi-ai", Primary: nomiDir}}
		},
		LLM: func(_ context.Context, req LLMRequest) (LLMResponse, error) {
			got = req
			return LLMResponse{Output: "ok"}, nil
		},
	}
	bot := BotSpec{
		ID:      "bot-general",
		Name:    "通用助理",
		Enabled: true,
		Capabilities: CapabilityGrant{
			ProjectOps:   &falseVal,
			Delegation:   &falseVal,
			AllowedTools: []string{"office_create"},
		},
		Playbook: PlaybookDAG{
			Nodes: []DAGNode{
				{ID: "n_trigger", Type: NodeTrigger},
				{ID: "n_reply", Type: NodeLLM, Config: map[string]any{"prompt": "{{ trigger.payload.message }}"}},
			},
			Edges: []DAGEdge{{ID: "e1", Source: "n_trigger", Target: "n_reply"}},
		},
	}
	if _, err := execLLM(context.Background(), deps, NodeExecContext{
		Bot:  bot,
		Run:  &BotRun{ID: "r-gen", TriggerKind: "manual", TriggerPayload: map[string]any{"message": "帮我在桌面生成一个示例word"}},
		Node: bot.Playbook.Nodes[1],
	}, bot.Playbook.Nodes[1].Config); err != nil {
		t.Fatalf("execLLM failed: %v", err)
	}
	if len(got.Projects) != 0 || got.ActiveProject != nil || got.ProjectID != "" || len(got.AllowedPaths) != 0 {
		t.Fatalf("general assistant must not discover projects, got %+v", got)
	}
	if got.EnableProjectTools || got.EnableDelegationTools {
		t.Fatalf("general assistant must not enable project/delegation tools, got proj=%v del=%v", got.EnableProjectTools, got.EnableDelegationTools)
	}
}

func TestBuildProjectsPromptContextWithScratchIncludesScratchForActiveProject(t *testing.T) {
	active := &ProjectSummary{ID: "p_nomi", Name: "nomi", Primary: `D:\self_git\nomi-ai`}
	scratch := `C:\Users\demo\AppData\Roaming\Nomi\bot-scratch\bot-release`
	got := BuildProjectsPromptContextWithScratch([]ProjectSummary{*active}, active, false, scratch)
	if !strings.Contains(got, scratch) {
		t.Fatalf("expected active project prompt to include scratchDir %q, got:\n%s", scratch, got)
	}
	if !strings.Contains(got, "Git 工作区") || !strings.Contains(got, "临时文件") {
		t.Fatalf("expected active project prompt to warn against polluting Git worktree with temp files, got:\n%s", got)
	}
}
