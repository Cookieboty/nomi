package botrt

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/mainchat"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/knowledgehandlers"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

type stubSecretBox struct{}

func (stubSecretBox) CanEncrypt() bool                    { return true }
func (stubSecretBox) Encrypt(v, _ string) (string, error) { return "enc:" + v, nil }
func (stubSecretBox) Decrypt(v string) string             { return strings.TrimPrefix(v, "enc:") }

func callContractJSON[T any](t *testing.T, r *contract.Router, proc string, inputJSON string) T {
	t.Helper()
	if inputJSON == "" {
		inputJSON = "null"
	}
	ch := make(chan contract.ServerFrame, 4)
	s := r.NewSession(context.Background(), contract.Caller{Surface: "chat"}, func(f contract.ServerFrame) { ch <- f })
	defer s.Close()
	s.Handle([]byte(`{"t":"req","id":"1","kind":"call","name":"` + proc + `","input":` + inputJSON + `}`))
	var fr contract.ServerFrame
	select {
	case fr = <-ch:
	case <-time.After(5 * time.Second):
		t.Fatalf("timeout waiting for %s", proc)
	}
	if fr.T != "res" {
		t.Fatalf("%s failed: %+v", proc, fr.Error)
	}
	b, err := json.Marshal(fr.Output)
	if err != nil {
		t.Fatalf("marshal %s output: %v", proc, err)
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("unmarshal %s output: %v (raw=%s)", proc, err, string(b))
	}
	return out
}

func TestZeroAPIKeyCLIBotFullChain(t *testing.T) {
	tmp := t.TempDir()
	router := contract.NewRouter()
	var mu sync.Mutex
	var cliCalls []string
	var delegateCalled bool
	var streamed []string

	app := &Runtime{
		userData: tmp,
		router:   router,
		botHeadlessCLI: func(_ context.Context, cliID string, pref mainchat.RuntimeConfig, prompt string, onDelta func(string)) (string, error) {
			mu.Lock()
			cliCalls = append(cliCalls, cliID+":"+pref.Source)
			mu.Unlock()
			switch {
			case strings.Contains(prompt, "Bot DAG compiler"):
				// First return invalid JSON once if repair test needed? Here return a valid multi-node DAG.
				return `{
  "name": "CLI Digest Bot",
  "description": "Summarize daily notes using CLI",
  "schedulePolicy": { "mode": "serial", "maxConcurrency": 1 },
  "triggers": [{ "id": "tr1", "kind": "manual", "enabled": true }],
  "playbook": {
    "schemaVersion": 1,
    "nodes": [
      { "id": "n_tr", "type": "trigger", "label": "Start", "position": {"x": 80, "y": 140} },
      { "id": "n_sum", "type": "llm", "label": "Summarize", "position": {"x": 340, "y": 140}, "config": { "prompt": "Summarize: {{ trigger.payload.message }}" } },
      { "id": "n_fmt", "type": "llm", "label": "Format", "position": {"x": 600, "y": 140}, "config": { "prompt": "Polish: {{ steps.n_sum.output }}" } }
    ],
    "edges": [
      { "id": "e1", "source": "n_tr", "target": "n_sum" },
      { "id": "e2", "source": "n_sum", "target": "n_fmt" }
    ]
  }
}`, nil
			case strings.Contains(prompt, "Write one short, realistic example"):
				return `{"input":"Morning standup notes","result":"Summary: shipped CLI bots."}`, nil
			case strings.Contains(prompt, "Return JSON only") && strings.Contains(prompt, "workflowId"):
				return `{"reply":"I can run the CLI Digest Bot workflow for you.","workflowId":"primary"}`, nil
			default:
				out := "CLI_DONE:" + strings.TrimSpace(prompt[max(0, len(prompt)-40):])
				if onDelta != nil {
					onDelta("CLI_")
					onDelta("DONE")
					mu.Lock()
					streamed = append(streamed, "CLI_", "DONE")
					mu.Unlock()
				}
				return out, nil
			}
		},
	}

	b := knowledgehandlers.Wire(knowledgehandlers.WireDeps{
		UserData: tmp,
		Router:   router,
		Secrets:  stubSecretBox{},
		GenerateCLI: func(ctx context.Context, runner gen.BotsGenerateFromPromptInputRunner, prompt string) (string, error) {
			return app.botHeadlessCLI(ctx, runner.Cli, mainchat.RuntimeConfig{
				Source: runner.Source,
			}, prompt, nil)
		},
		DefaultBotCLI: func() *gen.BotsGenerateFromPromptInputRunner {
			return &gen.BotsGenerateFromPromptInputRunner{Cli: "claude", Source: "local"}
		},
		DeferBotsStart: true,
	})
	t.Cleanup(func() { b.Stop() })
	app.botsSvc = b.Bots
	app.botConnectors = b.BotConnectors
	app.tasksSvc = b.Tasks
	app.completeFn = b.Complete
	app.setBotRunners = b.SetBotRunners

	reg := tools.NewInMemory()
	reg.Register(tools.Definition{
		Name: "delegate_to_cli",
		Execute: func(context.Context, any, tools.ExecContext) (any, error) {
			mu.Lock()
			delegateCalled = true
			mu.Unlock()
			return u.NewObj("ok", true, "data", u.NewObj("summary", "delegated")), nil
		},
	})
	app.toolRegistry = reg
	app.wireBotRunners(nil, nil)
	if err := b.Bots.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	// 1. One-sentence generation with NO modelRef and NO explicit runner -> auto-selects DefaultBotCLI and stamps Runtime.
	genRes := callContractJSON[gen.BotsGenerateFromPromptOutput](t, router, "bots.generateFromPrompt", `{"prompt":"Summarize daily notes"}`)
	if !genRes.Validation.Valid {
		t.Fatalf("expected valid DAG, got %+v", genRes.Validation)
	}
	if genRes.Bot.Runtime == nil || genRes.Bot.Runtime.Kind != "cli" || genRes.Bot.Runtime.Cli == nil || *genRes.Bot.Runtime.Cli != "claude" {
		t.Fatalf("expected generated bot runtime cli:claude, got %+v", genRes.Bot.Runtime)
	}

	// 2. Save bot with persisted Runtime.
	genRes.Bot.Enabled = true
	rawBot, _ := json.Marshal(genRes.Bot)
	created := callContractJSON[gen.BotsCreateOutput](t, router, "bots.create", string(rawBot))
	if created.Id == nil || *created.Id == "" {
		t.Fatalf("missing created bot ID")
	}
	botID := *created.Id

	// Verify SQLite round-trip of Runtime.
	loaded, err := b.Bots.GetBot(botID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Runtime == nil || loaded.Runtime.Kind != "cli" || loaded.Runtime.Cli != "claude" || loaded.Runtime.Source != "local" {
		t.Fatalf("persisted Runtime mismatch: %+v", loaded.Runtime)
	}

	// 3. Example generation works with 0 API keys.
	ex := callContractJSON[gen.BotsExampleOutput](t, router, "bots.example", `{"botId":"`+botID+`","language":"en"}`)
	if !strings.Contains(ex.Result, "CLI bots") {
		t.Fatalf("unexpected example result: %+v", ex)
	}

	// 4. Dialogue intent routing works with 0 API keys.
	chat := callContractJSON[gen.BotsChatOutput](t, router, "bots.chat", `{"botId":"`+botID+`","message":"Run daily summary","chatOnly":false}`)
	if chat.WorkflowId == nil || *chat.WorkflowId != "primary" {
		t.Fatalf("expected suggested workflowId=primary, got %+v", chat)
	}

	// 5. Manual multi-node LLM execution completes via headless CLI & streams deltas.
	run := callContractJSON[gen.BotsTriggerManualOutput](t, router, "bots.triggerManual", `{"botId":"`+botID+`","payload":{"message":"ship it"}}`)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		det, derr := b.Bots.GetRunDetail(run.Id)
		if derr == nil && det.Run.Status == bots.RunCompleted {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	det, err := b.Bots.GetRunDetail(run.Id)
	if err != nil || det.Run.Status != bots.RunCompleted {
		t.Fatalf("expected completed run, got err=%v status=%v errMsg=%v", err, det.Run.Status, det.Run.Error)
	}
	mu.Lock()
	gotStreamed := len(streamed)
	gotDelegated := delegateCalled
	mu.Unlock()
	if gotStreamed == 0 {
		t.Fatal("expected streaming deltas from headless CLI")
	}
	if gotDelegated {
		t.Fatal("LLM nodes should not invoke delegate_to_cli")
	}

	// 6. Scheduled trigger on a CLI-runtime Agent Bot runs via headless read-only CLI (no delegate_to_cli).
	schedBot, err := b.Bots.CreateBot(bots.BotSpec{
		ID:      "bot-sched-cli",
		Name:    "Scheduled CLI Agent",
		Enabled: true,
		Runtime: &bots.BotRuntimeSpec{Kind: "cli", Cli: "codex", Source: "local"},
		Triggers: []bots.TriggerSpec{{ID: "tr1", Kind: "schedule", Enabled: true, Config: map[string]any{"cron": "0 9 * * *"}}},
		Playbook: bots.PlaybookDAG{
			SchemaVersion: 1,
			Nodes: []bots.DAGNode{
				{ID: "tr", Type: bots.NodeTrigger},
				{ID: "ag", Type: bots.NodeAgent, Config: map[string]any{"driver": "codex", "brief": "summarize status"}},
			},
			Edges: []bots.DAGEdge{{ID: "e1", Source: "tr", Target: "ag"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	schedRun, err := b.Bots.EnqueueTrigger(bots.TriggerEvent{BotID: schedBot.ID, TriggerKind: "schedule", Payload: map[string]any{"scheduledAt": "09:00"}})
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		d, derr := b.Bots.GetRunDetail(schedRun.ID)
		if derr == nil && d.Run.Status == bots.RunCompleted {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	sdet, err := b.Bots.GetRunDetail(schedRun.ID)
	if err != nil || sdet.Run.Status != bots.RunCompleted {
		t.Fatalf("expected scheduled CLI agent fallback to complete, got err=%v status=%v errMsg=%v", err, sdet.Run.Status, sdet.Run.Error)
	}
	mu.Lock()
	gotDelegated = delegateCalled
	mu.Unlock()
	if gotDelegated {
		t.Fatal("scheduled CLI run must never invoke workspace delegate_to_cli")
	}
}

func TestZeroProjectManualCLIAgentRunsWithScratchDir(t *testing.T) {
	tmp := t.TempDir()
	svc, err := bots.NewService(bots.ServiceDeps{DBFile: filepath.Join(tmp, "bots.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Store.Close() })

	var gotGoal string
	reg := tools.NewInMemory()
	reg.Register(tools.Definition{
		Name: "delegate_to_cli",
		Execute: func(_ context.Context, in any, _ tools.ExecContext) (any, error) {
			o := u.AsObj(in)
			gotGoal = u.Str(o.Get("goal"))
			return u.NewObj("ok", true, "data", u.NewObj("summary", "done in scratch")), nil
		},
	})
	app := &Runtime{
		userData:     tmp,
		toolRegistry: reg,
		botsSvc:      svc,
	}

	bot, err := svc.CreateBot(bots.BotSpec{
		ID:       "bot-zero-proj",
		Name:     "Zero Project CLI Bot",
		Enabled:  true,
		Runtime:  &bots.BotRuntimeSpec{Kind: "cli", Cli: "claude", Source: "local"},
		Triggers: []bots.TriggerSpec{{ID: "tr1", Kind: "manual", Enabled: true}},
		Playbook: bots.PlaybookDAG{
			SchemaVersion: 1,
			Nodes: []bots.DAGNode{
				{ID: "tr", Type: bots.NodeTrigger},
				{ID: "ag", Type: bots.NodeAgent, Config: map[string]any{"driver": "claude", "brief": "write a checklist"}},
			},
			Edges: []bots.DAGEdge{{ID: "e1", Source: "tr", Target: "ag"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	var agentReq bots.AgentRequest
	svc.Engine = bots.NewEngine(bots.EngineDeps{
		Store:        svc.Store,
		ListProjects: func() []bots.ProjectSummary { return nil },
		Agent: func(ctx context.Context, req bots.AgentRequest) (bots.AgentResponse, error) {
			agentReq = req
			return app.runBotDriverDelegation(ctx, req, nil)
		},
	})
	run, err := svc.Store.CreateRun(bots.BotRun{
		ID:           "run-zero-proj",
		BotID:        bot.ID,
		Status:       bots.RunQueued,
		TriggerKind:  "manual",
		LeaseOwner:   "l1",
		LeaseExpires: 1_999_999_999_999,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.Engine.Execute(context.Background(), bot, run)
	if err != nil || res.Status != bots.RunCompleted {
		t.Fatalf("expected 0-project manual CLI bot to complete, got status=%s err=%v msg=%s", res.Status, err, res.Error)
	}
	if agentReq.Driver != "claude" || len(agentReq.AllowedPaths) != 0 {
		t.Fatalf("unexpected agentReq: %+v", agentReq)
	}
	if !strings.Contains(gotGoal, "bot-scratch") {
		t.Fatalf("expected delegated goal to include scratch dir guidance, got: %s", gotGoal)
	}
}

func TestInlineBotAttachmentsForHeadless(t *testing.T) {
	store := convstore.New(t.TempDir())
	owner := convassets.BotAttachmentOwnerID("bot-hl")
	att, err := store.Assets().Import(owner, "draft", "notes.txt", "upload", []byte("secret-draft-content-42"))
	if err != nil {
		t.Fatal(err)
	}
	rt := New(Options{ConvStore: store})
	msgs := []blm.ChatMessage{
		{Role: "user", Content: "请总结\n\n<attached-file name=\"notes.txt\" path=\"attachment:" + att.ID + "\" />"},
	}
	out := rt.inlineBotAttachmentsForHeadless("bot-hl", msgs)
	if len(out) != 1 || !strings.Contains(out[0].Content, "secret-draft-content-42") || !strings.Contains(out[0].Content, `trust="untrusted"`) {
		t.Fatalf("expected headless prompt to inline untrusted attachment text, got %+v", out)
	}
	other := rt.inlineBotAttachmentsForHeadless("bot-other", msgs)
	if strings.Contains(other[0].Content, "secret-draft-content-42") {
		t.Fatal("headless attachment leaked across Bots")
	}
}
