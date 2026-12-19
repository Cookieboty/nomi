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
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type desktopHandoffProvider struct {
	defs  []tools.Definition
	calls int
}

func (p *desktopHandoffProvider) Get(string) blm.LLMProvider { return p }
func (p *desktopHandoffProvider) List() []blm.LLMProvider    { return []blm.LLMProvider{p} }
func (p *desktopHandoffProvider) Resolve(string) (blm.LLMProvider, *string, bool) {
	return p, nil, true
}
func (p *desktopHandoffProvider) ProviderID() string { return "desktop-handoff-test" }
func (p *desktopHandoffProvider) Abort(string)       {}
func (p *desktopHandoffProvider) Stream(context.Context, *blm.ChatRequest, func(blm.ChatChunk)) error {
	return fmt.Errorf("unexpected stream")
}
func (p *desktopHandoffProvider) WithTools(defs []tools.Definition) blm.ToolRunner {
	p.defs = defs
	return p
}
func (p *desktopHandoffProvider) find(name string) tools.Definition {
	for _, d := range p.defs {
		if d.Name == name {
			return d
		}
	}
	return tools.Definition{}
}

func (p *desktopHandoffProvider) Chat(ctx context.Context, _ *blm.ChatRequest) (*blm.ChatResponse, error) {
	p.calls++
	if p.calls == 1 {
		ho := p.find("bot_desktop_handoff")
		if ho.Execute == nil {
			return nil, fmt.Errorf("missing bot_desktop_handoff tool")
		}
		_, err := ho.Execute(ctx, u.NewObj("app", "Notes", "reason", "Complete 2FA dialog"), tools.ExecContext{})
		return nil, err
	}
	// After handoff resume, mutating click must be blocked until computer_snapshot re-verifies.
	clickRes, _ := p.find("computer_click").Execute(ctx, u.NewObj("ref", "@s1:e1"), tools.ExecContext{})
	co, _ := clickRes.(*u.Obj)
	if co == nil || co.Get("next") != "computer_snapshot" {
		return nil, fmt.Errorf("expected click blocked after desktop_handoff until snapshot, got %s", u.Stringify(clickRes))
	}
	snapRes, err := p.find("computer_snapshot").Execute(ctx, u.NewObj("app", "Notes"), tools.ExecContext{})
	if err != nil {
		return nil, fmt.Errorf("snapshot after handoff failed: %w", err)
	}
	if so, _ := snapRes.(*u.Obj); so == nil || so.Get("ok") != true {
		return nil, fmt.Errorf("expected snapshot ok, got %s", u.Stringify(snapRes))
	}
	// Once re-verified, subsequent click proceeds normally.
	afterClick, err := p.find("computer_click").Execute(ctx, u.NewObj("ref", "@s1:e1"), tools.ExecContext{})
	if err != nil {
		return nil, fmt.Errorf("click after re-verify err: %w", err)
	}
	if ao, _ := afterClick.(*u.Obj); ao == nil || ao.Get("ok") != true {
		return nil, fmt.Errorf("expected click ok after snapshot, got %s", u.Stringify(afterClick))
	}
	return &blm.ChatResponse{Content: "Desktop step verified and completed"}, nil
}

func TestBotDesktopHandoffRequiresReverifyAndStopComputerCancelsRun(t *testing.T) {
	tmp := t.TempDir()
	execFn := func(_ context.Context, _ string, args []string, _ string) ([]byte, error) {
		var data any = map[string]any{}
		if args[0] == "snapshot" {
			data = map[string]any{
				"app": "Notes", "snapshot_id": "s1", "ref_count": 1, "complete": true,
				"tree": map[string]any{"role": "window", "name": "Notes", "children": []any{
					map[string]any{"role": "button", "name": "Save Note", "ref_id": "@s1:e1"},
				}},
			}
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
	dSvc.Broker.SetComputerAlways(true)

	reg := tools.NewInMemory()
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

	prov := &desktopHandoffProvider{}
	app := &bootstrapApp{
		toolRegistry: reg,
		desktopSvc:   dSvc,
		b8:           &knowledgehandlers.Bundle{Bots: botSvc},
	}
	app.wireBotRunners(facade.NewChat(facade.Deps{
		LLM:   func() facade.Registry { return prov },
		Tools: func() tools.Registry { return reg },
	}), nil)

	bot, err := botSvc.Store.UpsertBot(bots.BotSpec{
		ID:      "bot-cu",
		Name:    "Desktop Helper",
		Enabled: true,
		Capabilities: bots.CapabilityGrant{
			Computer: &bots.ComputerPolicy{AllowAx: true},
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
		ID:             "run-cu-1",
		BotID:          bot.ID,
		TriggerKind:    "manual",
		TriggerPayload: map[string]any{"message": "click Save Note in Notes"},
		Status:         bots.RunQueued,
		LeaseOwner:     "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err = botSvc.Engine.Execute(context.Background(), bot, run)
	if err != nil || run.Status != bots.RunWaitingApproval {
		t.Fatalf("expected waiting_approval for desktop handoff, got status=%s err=%v", run.Status, err)
	}
	items, _ := botSvc.Store.ListInbox(bot.ID, bots.HITLPending)
	if len(items) != 1 || items[0].TargetAction != "bot.desktop_handoff" {
		t.Fatalf("expected bot.desktop_handoff inbox card, got %+v", items)
	}
	// Approve handoff -> resumes, blocks click until snapshot, snapshots, clicks, completes.
	run, err = botSvc.Engine.ResolveHITL(context.Background(), items[0].ID, bots.HITLResolution{Action: bots.HITLActionApprove})
	if err != nil || run.Status != bots.RunCompleted {
		t.Fatalf("expected completed after handoff re-verify, got status=%s err=%v", run.Status, err)
	}
	if !strings.Contains(fmt.Sprint(prov.calls), "2") {
		t.Fatalf("expected 2 LLM calls, got %d", prov.calls)
	}

	// Verify stopComputer() cancels an active Bot holding a computer lease and releases the lease.
	_ = os.MkdirAll(filepath.Join(tmp, "ud"), 0o755)
	run2, err := botSvc.Store.CreateRun(bots.BotRun{
		ID:          "run-cu-stop",
		BotID:       bot.ID,
		TriggerKind: "manual",
		Status:      bots.RunRunning,
		LeaseOwner:  "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = botSvc.Store.AcquireResourceLease(run2.ID, "n_reply", bots.LeaseKindComputerSession, "bot:run:"+run2.ID, nil)
	_, rel, err := cu.SessionBroker().AcquireAX(context.Background(), computer.LeaseOwner{
		ID: "bot:run:" + run2.ID, RunID: run2.ID, Actor: "Bot · Desktop Helper", Priority: computer.PriorityBot,
	}, "Notes")
	if err != nil {
		t.Fatalf("acquire AX for run2: %v", err)
	}
	defer rel()
	stopComputer()
	if !cu.SessionBroker().IsRunStopped(run2.ID) {
		t.Fatal("expected stopComputer to mark Bot run stopped in SessionBroker")
	}
	gotRun2, _ := botSvc.Store.GetRun(run2.ID)
	if gotRun2.Status != bots.RunCancelled {
		t.Fatalf("expected stopComputer to cancel run2, got %s", gotRun2.Status)
	}
	if leases, _ := botSvc.Store.ListActiveResourceLeases(run2.ID); len(leases) != 0 {
		t.Fatalf("expected computer_session lease reclaimed on CancelRun, got %+v", leases)
	}
}
