package bootstrap

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/sdk/facade"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/knowledgehandlers"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// Exercise the real manual reply handler, facade, engine, store and inbox. Only
// model inference is scripted, so this test never contacts a user's provider.
type decisionProvider struct {
	defs  []tools.Definition
	calls int
}

func (p *decisionProvider) Get(string) blm.LLMProvider                      { return p }
func (p *decisionProvider) List() []blm.LLMProvider                         { return []blm.LLMProvider{p} }
func (p *decisionProvider) Resolve(string) (blm.LLMProvider, *string, bool) { return p, nil, true }
func (p *decisionProvider) ProviderID() string                              { return "decision-test" }
func (p *decisionProvider) Abort(string)                                    {}
func (p *decisionProvider) Stream(context.Context, *blm.ChatRequest, func(blm.ChatChunk)) error {
	return fmt.Errorf("unexpected streaming call")
}
func (p *decisionProvider) WithTools(defs []tools.Definition) blm.ToolRunner { p.defs = defs; return p }
func (p *decisionProvider) Chat(ctx context.Context, req *blm.ChatRequest) (*blm.ChatResponse, error) {
	p.calls++
	if len(p.defs) != 2 || p.defs[0].Name != "bot_plan" || p.defs[1].Name != "bot_decide" || desktop.BackgroundFrom(ctx) == nil || req.Extra["conversationId"] != "bot:manual:b" {
		return nil, fmt.Errorf("unexpected tools or lost manual scope: %v", p.defs)
	}
	if p.calls == 1 {
		if _, err := p.defs[0].Execute(ctx, u.NewObj("steps", []any{"Review", "Choose"}, "completed", float64(1)), tools.ExecContext{}); err != nil {
			return nil, err
		}
		_, err := p.defs[1].Execute(ctx, u.NewObj("question", "Use the short version?"), tools.ExecContext{})
		if err == nil || ctx.Err() == nil {
			return nil, fmt.Errorf("model did not pause")
		}
		return nil, ctx.Err()
	}
	data := fmt.Sprint(req.Messages[len(req.Messages)-1].Content)
	if !strings.Contains(data, "long version") || !strings.Contains(data, `"completed":1`) {
		return nil, fmt.Errorf("missing progress: %s", data)
	}
	return &blm.ChatResponse{Content: "Done"}, nil
}

func TestManualDecisionThroughChatFacadeWithoutGrants(t *testing.T) {
	s, err := bots.NewStore(filepath.Join(t.TempDir(), "wire.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	engine := bots.NewEngine(bots.EngineDeps{Store: s})
	registry := tools.NewInMemory()
	for _, name := range []string{"fs_write_text", "browser_open", "bot_decide"} {
		registry.Register(tools.Definition{Name: name})
	}
	app := &bootstrapApp{toolRegistry: registry, b8: &knowledgehandlers.Bundle{Bots: &bots.Service{Store: s, Engine: engine}}}
	provider := &decisionProvider{}
	app.wireBotRunners(facade.NewChat(facade.Deps{LLM: func() facade.Registry { return provider }, Tools: func() tools.Registry { return registry }}), nil)
	b, err := s.UpsertBot(bots.BotSpec{ID: "b", Name: "Daily", Enabled: true, Playbook: bots.PlaybookDAG{Nodes: []bots.DAGNode{{ID: "start", Type: bots.NodeTrigger}, {ID: "n_reply", Type: bots.NodeLLM, Config: map[string]any{"prompt": "summarize"}}}, Edges: []bots.DAGEdge{{ID: "e", Source: "start", Target: "n_reply"}}}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.CreateRun(bots.BotRun{ID: "wire", BotID: b.ID, TriggerKind: "manual", Status: bots.RunQueued, LeaseOwner: "test-owner"})
	if err != nil {
		t.Fatal(err)
	}
	run, err = engine.Execute(context.Background(), b, run)
	if err != nil || run.Status != bots.RunWaitingApproval {
		t.Fatal(run.Status, err)
	}
	items, err := s.ListInbox(b.ID, bots.HITLPending)
	if err != nil || len(items) != 1 || items[0].TargetAction != "bot.decision" {
		t.Fatal(items, err)
	}
	run, err = engine.ResolveHITL(context.Background(), items[0].ID, bots.HITLResolution{Action: bots.HITLActionRejectWithFeedback, Feedback: "long version"})
	if err != nil || run.Status != bots.RunCompleted || provider.calls != 2 {
		t.Fatal(run.Status, err, provider.calls)
	}
}
