package knowledgehandlers

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/contract/gen"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/foundation/deps"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
)

type testSecretBox struct{}

func (testSecretBox) CanEncrypt() bool                    { return true }
func (testSecretBox) Encrypt(v, _ string) (string, error) { return "enc:" + v, nil }
func (testSecretBox) Decrypt(v string) string             { return strings.TrimPrefix(v, "enc:") }

func TestWorkflowModelIsScopedToGeneration(t *testing.T) {
	router := contract.NewRouter()
	var roles []string
	complete := func(ctx context.Context, role string, msgs []deps.Msg) (string, error) {
		if _, ok := ctx.Deadline(); !ok || len(msgs) != 2 || msgs[1].Content != "notes" {
			t.Errorf("unexpected workflow request: deadline or messages missing")
		}
		roles = append(roles, role)
		return "", nil
	}
	b := Wire(WireDeps{
		UserData: t.TempDir(), Router: router, Secrets: testSecretBox{},
		CompleteForRole: complete,
		Complete: func(ctx context.Context, msgs []deps.Msg) (string, error) {
			return complete(ctx, "chat", msgs)
		},
	})
	t.Cleanup(func() { b.Stop() })
	const proc = "bots.generateFromPrompt"
	callOK[gen.BotsGenerateFromPromptOutput](t, router, proc, `{"prompt":"notes","modelRef":"demo/family/two"}`)
	callOK[gen.BotsGenerateFromPromptOutput](t, router, proc, `{"prompt":"notes"}`)
	if fr := callRouter(t, router, proc, `{"prompt":"notes","modelRef":"invalid"}`); fr.Error == nil {
		t.Fatal("expected invalid model reference to be rejected")
	}
	if strings.Join(roles, ",") != "model:demo/family/two,chat" {
		t.Fatalf("unexpected models: %v", roles)
	}
}

func TestBotExampleUsesOnlyMetadataAndDoesNotTriggerRun(t *testing.T) {
	router := contract.NewRouter()
	calls := 0
	b := Wire(WireDeps{UserData: t.TempDir(), Router: router, Secrets: testSecretBox{}, Complete: func(ctx context.Context, msgs []deps.Msg) (string, error) {
		calls++
		if _, ok := ctx.Deadline(); !ok || len(msgs) != 2 || !strings.Contains(msgs[0].Content, "Simplified Chinese") || !strings.Contains(msgs[1].Content, "Meeting notes") || strings.Contains(msgs[1].Content, "private prompt") {
			t.Fatal("unexpected example context")
		}
		if calls > 1 {
			return "{}", nil
		}
		return `{"input":"Review on Friday","result":"Decision: Friday review"}`, nil
	}})
	t.Cleanup(func() { b.Stop() })
	if err := b.Bots.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	callOK[gen.BotsCreateOutput](t, router, "bots.create", `{"id":"demo","name":"Meeting notes","enabled":true,"playbook":{"schemaVersion":1,"nodes":[{"id":"t","type":"trigger","label":"Start","position":{"x":0,"y":0}},{"id":"m","type":"llm","label":"Notes","config":{"prompt":"private prompt"},"position":{"x":1,"y":0}},{"id":"g","type":"hitl_gate","label":"Confirm","position":{"x":2,"y":0}}],"edges":[{"id":"e","source":"t","target":"m"},{"id":"f","source":"m","target":"g"}]}}`)
	const req = `{"botId":"demo","language":"zh"}`
	example := callOK[gen.BotsExampleOutput](t, router, "bots.example", req)
	if example.Input != "Review on Friday" || example.Result != "Decision: Friday review" {
		t.Fatalf("unexpected example: %+v", example)
	}
	if fr := callRouter(t, router, "bots.example", req); fr.Error == nil {
		t.Fatal("accepted empty example")
	}
	if runs, err := b.Bots.ListRuns("demo", 10); err != nil || len(runs) != 0 {
		t.Fatalf("unexpected run: %v %v", runs, err)
	}
	if inbox, err := b.Bots.ListInbox("demo", "pending"); err != nil || len(inbox) != 0 {
		t.Fatalf("unexpected approval: %v %v", inbox, err)
	}
}

func TestWorkflowCLIRequest(t *testing.T) {
	router := contract.NewRouter()
	calls := 0
	b := Wire(WireDeps{
		UserData: t.TempDir(), Router: router, Secrets: testSecretBox{},
		GenerateCLI: func(ctx context.Context, runner gen.BotsGenerateFromPromptInputRunner, prompt string) (string, error) {
			calls++
			if _, ok := ctx.Deadline(); !ok || !strings.HasSuffix(prompt, "\nnotes") ||
				runner.Cli != "codex" || runner.Source != "local" ||
				runner.Model == nil || *runner.Model != "test-model" ||
				runner.ReasoningEffort == nil || *runner.ReasoningEffort != "high" ||
				runner.AccountId == nil || *runner.AccountId != "a" {
				t.Fatalf("unexpected CLI request: %+v", runner)
			}
			return "", context.DeadlineExceeded
		},
	})
	t.Cleanup(func() { b.Stop() })
	const proc = "bots.generateFromPrompt"
	const runner = `"runner":{"cli":"codex","source":"local","model":"test-model","accountId":"a","reasoningEffort":"high"}`
	if fr := callRouter(t, router, proc, `{"prompt":"notes",`+runner+`}`); fr.Error == nil || fr.Error.Code != "WORKFLOW_CLI_FAILED" {
		t.Fatalf("CLI failure was not surfaced: %v", fr.Error)
	}
	if fr := callRouter(t, router, proc, `{"prompt":"notes","modelRef":"demo/family/two",`+runner+`}`); fr.Error == nil {
		t.Fatal("accepted two generation targets")
	}
	if calls != 1 {
		t.Fatalf("got %d CLI calls", calls)
	}
}

func TestBotsBlackboardsConnectorsContractRoundtrip(t *testing.T) {
	router := contract.NewRouter()
	b := Wire(WireDeps{
		UserData: t.TempDir(),
		Router:   router,
		Secrets:  testSecretBox{},
	})
	if err := b.BotConnectors.Webhook.Start(0); err != nil {
		t.Fatalf("start webhook ephemeral: %v", err)
	}
	if err := b.Bots.Start(context.Background()); err != nil {
		t.Fatalf("start bots: %v", err)
	}
	t.Cleanup(func() { b.Stop() })

	// 1. NL compile -> bots.generateFromPrompt
	genRes := callOK[gen.BotsGenerateFromPromptOutput](t, router, "bots.generateFromPrompt", `{"prompt":"Monitor GitHub issues daily and ask me for approval"}`)
	if !genRes.Validation.Valid {
		t.Fatalf("generateFromPrompt failed: %+v", genRes)
	}

	// 2. Instantiate template (multi-bot Blackboard team)
	inst := callOK[[]gen.BotsInstantiateTemplateOutputItem](t, router, "bots.instantiateTemplate", `{"templateId":"intel-blackboard-team"}`)
	if len(inst) != 3 {
		t.Fatalf("instantiateTemplate expected 3 bots, got %d", len(inst))
	}

	// 3. List bots
	list := callOK[[]gen.BotsListOutputItem](t, router, "bots.list", `null`)
	if len(list) != 3 {
		t.Fatalf("bots.list expected 3, got %d", len(list))
	}

	// 4. Blackboard putEntry & listRevisions
	entry := callOK[gen.BlackboardsPutEntryOutput](t, router, "blackboards.putEntry", `{"boardId":"intel-board","key":"note/hello","value":{"msg":"hi"}}`)
	if entry.Version != 1 {
		t.Fatalf("blackboards.putEntry expected version 1, got %+v", entry)
	}
	revs := callOK[[]gen.BlackboardsListRevisionsOutputItem](t, router, "blackboards.listRevisions", `{"boardId":"intel-board"}`)
	if len(revs) != 1 {
		t.Fatalf("blackboards.listRevisions expected 1, got %d", len(revs))
	}

	// 5. Connectors create + webhookStatus
	conn := callOK[gen.ConnectorsCreateOutput](t, router, "connectors.create", `{"provider":"webhook","name":"Incoming Hook","enabled":true,"settings":{"routeId":"demo"}}`)
	if !conn.HasSecret {
		t.Fatalf("connectors.create expected secret generated, got %+v", conn)
	}
	st := callOK[gen.ConnectorsWebhookStatusOutput](t, router, "connectors.webhookStatus", `null`)
	if !st.Listening || len(st.Routes) != 1 {
		t.Fatalf("connectors.webhookStatus failed: %+v", st)
	}

	// 6. Error code mapping on invalid DAG & unknown connector
	badDag := callRouter(t, router, "bots.create", `{"name":"Broken","playbook":{"schemaVersion":1,"nodes":[],"edges":[]}}`)
	if badDag.Error == nil || badDag.Error.Code != "BOTS_INVALID_DAG" {
		t.Fatalf("expected BOTS_INVALID_DAG, got %+v", badDag.Error)
	}
	badConn := callRouter(t, router, "connectors.test", `{"id":"missing-conn"}`)
	if badConn.Error == nil || badConn.Error.Code != "CONNECTORS_INVALID" {
		t.Fatalf("expected CONNECTORS_INVALID, got %+v", badConn.Error)
	}

	// 7. Async HITL resolution returns approved and finishes run asynchronously
	hitlBot := callOK[gen.BotsCreateOutput](t, router, "bots.create", `{
		"id":"bot-hitl-async","name":"HITL Async","enabled":true,
		"playbook":{
			"schemaVersion":1,
			"nodes":[
				{"id":"tr","type":"trigger","label":"T","position":{"x":0,"y":0}},
				{"id":"hg","type":"hitl_gate","label":"Approve?","position":{"x":100,"y":0},"config":{"title":"Approve deploy"}}
			],
			"edges":[{"id":"e1","source":"tr","target":"hg"}]
		}
	}`)
	hitlBotID := derefStr(hitlBot.Id)
	runOut := callOK[gen.BotsTriggerManualOutput](t, router, "bots.triggerManual", `{"botId":"`+hitlBotID+`"}`)
	waitForCondition(t, 2*time.Second, func() bool {
		inbox := callOK[[]gen.BotsListInboxOutputItem](t, router, "bots.listInbox", `{"botId":"`+hitlBotID+`","status":"pending"}`)
		return len(inbox) == 1
	})
	inbox := callOK[[]gen.BotsListInboxOutputItem](t, router, "bots.listInbox", `{"botId":"`+hitlBotID+`","status":"pending"}`)
	resolved := callOK[gen.BotsResolveInboxOutput](t, router, "bots.resolveInbox", `{"id":"`+inbox[0].Id+`","resolution":{"action":"approve"}}`)
	if resolved.Id != runOut.Id {
		t.Fatalf("expected resolveInbox to return run %s, got %+v", runOut.Id, resolved)
	}
	approvedInbox := callOK[[]gen.BotsListInboxOutputItem](t, router, "bots.listInbox", `{"botId":"`+hitlBotID+`","status":"approved"}`)
	if len(approvedInbox) != 1 || approvedInbox[0].Id != inbox[0].Id {
		t.Fatalf("expected inbox item approved immediately, got %+v", approvedInbox)
	}
	waitForCondition(t, 2*time.Second, func() bool {
		det := callOK[gen.BotsGetRunDetailOutput](t, router, "bots.getRunDetail", `{"id":"`+runOut.Id+`"}`)
		return det.Run.Status == bots.RunCompleted
	})
}

func TestDeferBotsStartRecoveryAndTunnelPersistence(t *testing.T) {
	ud := t.TempDir()
	r1 := contract.NewRouter()
	b1 := Wire(WireDeps{
		UserData:       ud,
		Router:         r1,
		Secrets:        testSecretBox{},
		DeferBotsStart: true,
	})
	_, _ = b1.BotConnectors.SetTunnelBaseURL("https://my-tunnel.trycloudflare.com/")
	// Persist a queued run before stopping so b2 can recover it after StartBots.
	_, err := b1.Bots.CreateBot(bots.BotSpec{
		ID:      "bot-recover",
		Name:    "Recover",
		Enabled: true,
		Playbook: bots.PlaybookDAG{
			SchemaVersion: 1,
			Nodes:         []bots.DAGNode{{ID: "tr", Type: bots.NodeTrigger, Position: bots.NodePosition{X: 0, Y: 0}}},
		},
	})
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	if _, err := b1.Bots.Store.CreateRun(bots.BotRun{
		ID:          "run-queued-boot",
		BotID:       "bot-recover",
		Status:      bots.RunQueued,
		TriggerKind: "manual",
		StartedAt:   1000,
	}); err != nil {
		t.Fatalf("CreateRun: %v", err)
	}
	b1.Stop()

	r2 := contract.NewRouter()
	b2 := Wire(WireDeps{
		UserData:       ud,
		Router:         r2,
		Secrets:        testSecretBox{},
		DeferBotsStart: true,
	})
	t.Cleanup(func() { b2.Stop() })

	// TunnelBaseURL must survive restart before StartBots.
	st := callOK[gen.ConnectorsWebhookStatusOutput](t, r2, "connectors.webhookStatus", `null`)
	if derefStr(st.TunnelBaseUrl) != "https://my-tunnel.trycloudflare.com" {
		t.Fatalf("expected persisted tunnelBaseUrl, got %+v", st)
	}

	b2.StartBots()
	waitForCondition(t, 2*time.Second, func() bool {
		det := callOK[gen.BotsGetRunDetailOutput](t, r2, "bots.getRunDetail", `{"id":"run-queued-boot"}`)
		return det.Run.Status == bots.RunCompleted
	})
}

func waitForCondition(t *testing.T, timeout time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for condition")
}

func TestBotRunAndScopeControls(t *testing.T) {
	router := contract.NewRouter()
	b := Wire(WireDeps{UserData: t.TempDir(), Router: router, Secrets: testSecretBox{}})
	t.Cleanup(func() { b.Stop() })
	store := b.Bots.Store
	if _, err := store.UpsertBot(bots.BotSpec{ID: "b", Name: "b", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{bots.RunQueued, bots.RunRunning} {
		if _, err := store.CreateRun(bots.BotRun{ID: status, BotID: "b", Status: status, TriggerKind: "manual", LeaseOwner: "owner"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SaveManualScope("running", "owner", "internal", "/a"); err != nil {
		t.Fatal(err)
	}
	const query = `{"botId":"b"}`
	scopes := callOK[[]map[string]string](t, router, "bots.listManualScopes", query)
	if len(scopes) != 1 || len(scopes[0]) != 2 || scopes[0]["path"] != "/a" || scopes[0]["workflowId"] != "primary" {
		t.Fatalf("unexpected scopes: %+v", scopes)
	}
	if !callOK[bool](t, router, "bots.revokeManualScope", `{"botId":"b","workflowId":"primary","path":"/a"}`) {
		t.Fatal("revoke failed")
	}
	if got := callOK[gen.BotsListManualScopesOutputT](t, router, "bots.listManualScopes", query); got == nil || len(got) != 0 {
		t.Fatalf("after revoke: %+v", got)
	}
	if fr := callRouter(t, router, "bots.cancelRun", `{"id":"running","onlyActive":true}`); fr.Error == nil || fr.Error.Code != "BOTS_SELECT_RUN" {
		t.Fatalf("expected ambiguous selection, got %+v", fr)
	}
	if got := callOK[gen.BotsListActiveRunsOutputT](t, router, "bots.listActiveRuns", `null`); len(got) != 2 {
		t.Fatalf("active runs: %+v", got)
	}
}
