package pending

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/companion/island"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
)

func newTestBotService(t *testing.T) (*bots.Service, bots.BotSpec, bots.BotRun) {
	t.Helper()
	svc, err := bots.NewService(bots.ServiceDeps{
		DBFile: filepath.Join(t.TempDir(), "bots.db"),
	})
	if err != nil {
		t.Fatalf("bots.NewService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Stop() })

	bot, err := svc.Store.UpsertBot(bots.BotSpec{
		ID:      "b_1",
		Name:    "分析助手",
		Enabled: true,
		Triggers: []bots.TriggerSpec{
			{ID: "tr1", Kind: "manual", Enabled: true},
		},
		Playbook: bots.PlaybookDAG{
			SchemaVersion: 1,
			Nodes: []bots.DAGNode{
				{ID: "n_trigger", Type: bots.NodeTrigger, Label: "Start"},
				{ID: "n_tx", Type: bots.NodeTransform, Label: "Transform", Config: map[string]any{"template": "ok"}},
			},
			Edges: []bots.DAGEdge{
				{ID: "e1", Source: "n_trigger", Target: "n_tx"},
			},
		},
	})
	if err != nil {
		t.Fatalf("UpsertBot: %v", err)
	}
	run, err := svc.Store.CreateRun(bots.BotRun{
		ID:             "run_1",
		BotID:          bot.ID,
		Status:         bots.RunWaitingApproval,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{},
	})
	if err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	return svc, bot, run
}

func actionIDs(actions []island.Action) []string {
	out := make([]string, len(actions))
	for i, a := range actions {
		out[i] = a.ID
	}
	return out
}

func waitCollect(t *testing.T, h *Hub, want int) ([]island.Pending, map[string]map[string]func() error) {
	t.Helper()
	var items []island.Pending
	var acts map[string]map[string]func() error
	for i := 0; i < 200; i++ {
		items, acts = h.collect()
		if len(items) == want {
			return items, acts
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d island items, got %d: %+v", want, len(items), items)
	return nil, nil
}

// Bot 工具确认在灵动岛展示 Bot 名称、直接提供审批按钮并导航到对应 Bot；非 Bot 强制弹窗及云端外发声明仍只给打开
func TestIslandBotConfirmActionsAndRouting(t *testing.T) {
	R := t.TempDir()
	ud := filepath.Join(R, "ud")
	_ = os.MkdirAll(ud, 0o755)
	dsvc := desktop.CreateService(ud, desktop.Ports{Home: filepath.Join(R, "home")}, nil)
	dsvc.Broker.UI = nopConfirmUI{}
	bsvc, bot, run := newTestBotService(t)
	h := &Hub{src: Sources{Desktop: dsvc, Bots: bsvc}}

	// 场景 A：Bot manual 会话触发强制弹窗 workspace_run → 标题含 Bot 名称、可直接允许/拒绝、导航到 bot
	t.Run("bot manual force dialog allows direct approval", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ctx = tools.WithConversation(ctx, "bot:manual:"+bot.ID)
		ch := make(chan desktop.Decision, 1)
		go func() {
			ch <- dsvc.Broker.Authorize(desktop.AuthorizeInput{
				Tool:    "workspace_run",
				Danger:  "destructive",
				Summary: "执行命令",
				Args:    map[string]any{"command": "rm -rf /tmp/nomi-test-nonexistent", "cwd": R},
				Force:   &struct{ Dialog bool }{true},
				Signal:  ctx,
			})
		}()
		items, acts := waitCollect(t, h, 1)
		it := items[0]
		if !strings.Contains(it.Title, bot.Name) {
			t.Fatalf("expected title containing %q, got %q", bot.Name, it.Title)
		}
		if tg, ref := NavOf(it.ID); tg != "bot" || ref != bot.ID {
			t.Fatalf("NavOf(%q) = (%q, %q), want (bot, %q)", it.ID, tg, ref, bot.ID)
		}
		ids := actionIDs(it.Actions)
		if len(ids) < 2 || ids[0] != "allow" || ids[len(ids)-1] != "deny" {
			t.Fatalf("expected direct allow/deny actions, got %v", ids)
		}
		if err := acts[it.ID]["allow"](); err != nil {
			t.Fatal(err)
		}
		if d := <-ch; d != "allowed" {
			t.Fatalf("decision = %q, want allowed", d)
		}
	})

	// 场景 B：Bot run 会话（bot:run:<runID>）也能反查出 botID 与 botName
	t.Run("bot run conversation resolves bot id and name", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ctx = tools.WithConversation(ctx, "bot:run:"+run.ID)
		ch := make(chan desktop.Decision, 1)
		go func() {
			ch <- dsvc.Broker.Authorize(desktop.AuthorizeInput{
				Tool:    "browser_click",
				Danger:  "write",
				Summary: "点击按钮",
				Force:   &struct{ Dialog bool }{true},
				Signal:  ctx,
			})
		}()
		items, acts := waitCollect(t, h, 1)
		it := items[0]
		if !strings.Contains(it.Title, bot.Name) {
			t.Fatalf("expected title containing %q, got %q", bot.Name, it.Title)
		}
		if tg, ref := NavOf(it.ID); tg != "bot" || ref != bot.ID {
			t.Fatalf("NavOf(%q) = (%q, %q), want (bot, %q)", it.ID, tg, ref, bot.ID)
		}
		ids := actionIDs(it.Actions)
		if len(ids) != 2 || ids[0] != "allow" || ids[1] != "deny" {
			t.Fatalf("actions = %v, want [allow deny]", ids)
		}
		if err := acts[it.ID]["deny"](); err != nil {
			t.Fatal(err)
		}
		if d := <-ch; d != "denied" {
			t.Fatalf("decision = %q, want denied", d)
		}
	})

	// 场景 C：普通主对话强制弹窗仍只给 open
	t.Run("non-bot force dialog stays open only", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ctx = tools.WithConversation(ctx, "c1")
		go func() {
			_ = dsvc.Broker.Authorize(desktop.AuthorizeInput{
				Tool:    "workspace_run",
				Danger:  "destructive",
				Summary: "主对话命令",
				Args:    map[string]any{"command": "echo hi", "cwd": R},
				Force:   &struct{ Dialog bool }{true},
				Signal:  ctx,
			})
		}()
		items, _ := waitCollect(t, h, 1)
		if ids := actionIDs(items[0].Actions); len(ids) != 1 || ids[0] != "open" {
			t.Fatalf("expected [open], got %v", ids)
		}
		if tg, ref := NavOf(items[0].ID); tg != "nomi" || ref != "" {
			t.Fatalf("NavOf = (%q, %q), want (nomi, \"\")", tg, ref)
		}
		cancel()
		waitCollect(t, h, 0)
	})

	// 场景 D：Bot cloud_send_notice 仍只给 open（但导航指向 bot）
	t.Run("bot cloud_send_notice stays open only", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		ctx = tools.WithConversation(ctx, "bot:manual:"+bot.ID)
		go func() {
			_ = dsvc.Broker.Authorize(desktop.AuthorizeInput{
				Tool:    "cloud_send_notice",
				Danger:  "write",
				Summary: "外发告知",
				Force:   &struct{ Dialog bool }{true},
				Signal:  ctx,
			})
		}()
		items, _ := waitCollect(t, h, 1)
		if ids := actionIDs(items[0].Actions); len(ids) != 1 || ids[0] != "open" {
			t.Fatalf("expected [open], got %v", ids)
		}
		if tg, ref := NavOf(items[0].ID); tg != "bot" || ref != bot.ID {
			t.Fatalf("NavOf = (%q, %q), want (bot, %q)", tg, ref, bot.ID)
		}
		cancel()
		waitCollect(t, h, 0)
	})
}

// Bot 原生 HITL 收件箱待审批项：普通审批给批准/拒绝，bot.identity 登录接管主按钮为打开
func TestIslandBotInboxHITL(t *testing.T) {
	bsvc, bot, run := newTestBotService(t)
	h := &Hub{src: Sources{Bots: bsvc}}

	if err := bsvc.Store.UpsertCheckpoint(bots.StepCheckpoint{
		RunID:   run.ID,
		NodeID:  "n_tx",
		Attempt: 1,
		Status:  bots.StepWaitingApproval,
	}); err != nil {
		t.Fatal(err)
	}
	run2, err := bsvc.Store.CreateRun(bots.BotRun{
		ID:             "run_2",
		BotID:          bot.ID,
		Status:         bots.RunWaitingApproval,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	inbDecision, err := bsvc.Store.CreateInboxItem(bots.HITLInboxItem{
		ID:             "inb_decision",
		BotID:          bot.ID,
		RunID:          run.ID,
		NodeID:         "n_tx",
		Title:          "请确认执行",
		TargetAction:   "bot.decision",
		Status:         bots.HITLPending,
		Provenance:     bots.HITLProvenance{Summary: "是否继续下载？"},
		AllowedActions: []string{bots.HITLActionApprove, bots.HITLActionRejectWithFeedback, bots.HITLActionAbort},
	})
	if err != nil {
		t.Fatal(err)
	}
	inbLogin, err := bsvc.Store.CreateInboxItem(bots.HITLInboxItem{
		ID:             "inb_login",
		BotID:          bot.ID,
		RunID:          run2.ID,
		NodeID:         "n_tx",
		Title:          "需要登录站点",
		TargetAction:   "bot.identity",
		Status:         bots.HITLPending,
		Provenance:     bots.HITLProvenance{Summary: "请在内置浏览器登录"},
		AllowedActions: []string{bots.HITLActionApprove, bots.HITLActionRejectWithFeedback, bots.HITLActionAbort},
	})
	if err != nil {
		t.Fatal(err)
	}

	items, acts := h.collect()
	byID := map[string]island.Pending{}
	for _, it := range items {
		byID[it.ID] = it
	}
	decID := "bot\x1f" + bot.ID + "\x1f" + inbDecision.ID
	loginID := "bot\x1f" + bot.ID + "\x1f" + inbLogin.ID

	dec, ok := byID[decID]
	if !ok {
		t.Fatalf("missing decision item %q in %+v", decID, items)
	}
	if !strings.Contains(dec.Title, bot.Name) {
		t.Fatalf("decision title = %q, want containing %q", dec.Title, bot.Name)
	}
	if ids := actionIDs(dec.Actions); len(ids) != 2 || ids[0] != "approve" || ids[1] != "deny" {
		t.Fatalf("decision actions = %v, want [approve deny]", ids)
	}
	if tg, ref := NavOf(decID); tg != "bot" || ref != bot.ID {
		t.Fatalf("NavOf(%q) = (%q, %q)", decID, tg, ref)
	}

	login, ok := byID[loginID]
	if !ok {
		t.Fatalf("missing login item %q in %+v", loginID, items)
	}
	if ids := actionIDs(login.Actions); len(ids) != 2 || ids[0] != "open" || ids[1] != "deny" || !login.Actions[0].Primary {
		t.Fatalf("login actions = %+v, want primary open + deny", login.Actions)
	}

	// 点击批准：解开决策项（inb_decision 状态变为 approved）
	if err := acts[decID]["approve"](); err != nil {
		t.Fatal(err)
	}
	got, err := bsvc.Store.GetInboxItem(inbDecision.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != bots.HITLApproved {
		t.Fatalf("status = %q, want %q", got.Status, bots.HITLApproved)
	}
}
