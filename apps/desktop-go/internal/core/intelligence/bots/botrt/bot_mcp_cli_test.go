package botrt

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer/mcpserve"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestBotMcpToolsAndAntiRecursionAndReadOnly(t *testing.T) {
	tmp := t.TempDir()
	svc, err := bots.NewService(bots.ServiceDeps{
		DBFile:       filepath.Join(tmp, "bots.db"),
		ListProjects: func() []bots.ProjectSummary { return nil },
		LLM: func(_ context.Context, req bots.LLMRequest) (bots.LLMResponse, error) {
			return bots.LLMResponse{Output: "echo:" + req.Prompt}, nil
		},
		Agent: func(_ context.Context, req bots.AgentRequest) (bots.AgentResponse, error) {
			return bots.AgentResponse{Summary: "agent:" + req.Brief}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}

	deps := botMcpDeps{
		Bots: func() *bots.Service { return svc },
		GenerateCLI: func(_ context.Context, rt bots.BotRuntimeSpec, prompt string) (string, error) {
			return `{"name":"Standup Bot","description":"Daily standup","triggers":[{"id":"tr1","kind":"schedule","enabled":true,"config":{"cron":"0 9 * * *"}}],"schedulePolicy":{"mode":"serial","maxConcurrency":1},"playbook":{"schemaVersion":1,"nodes":[{"id":"t","type":"trigger","label":"Start","position":{"x":0,"y":0}},{"id":"l","type":"llm","label":"Digest","position":{"x":200,"y":0},"config":{"prompt":"{{ trigger.payload }}"}}],"edges":[{"id":"e1","source":"t","target":"l"}]}}`, nil
		},
		DefaultCLI:      func() *bots.BotRuntimeSpec { return &bots.BotRuntimeSpec{Kind: "cli", Cli: "claude", Source: "local"} },
		HasGatewayModel: func() bool { return false },
		IsDelegatedTab: func(ctx context.Context) bool {
			return strings.HasPrefix(tools.ConversationFrom(ctx), "bot:")
		},
	}

	srv := mcpserve.New(mcpserve.Options{
		Dir:        filepath.Join(tmp, "mcp"),
		ServerName: botCliServerName,
		IsReadTool: isBotReadTool,
		Tools:      buildBotMcpTools(deps),
	})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	if _, err := srv.Launch("rw", "cli", false); err != nil {
		t.Fatal(err)
	}
	rwURL, rwTok, _ := srv.SessionCredentials("rw")
	creds := botCLICreds{URL: rwURL, Token: rwTok}

	// 1. bot_generate (draft only, doesn't persist)
	raw, isErr, connErr := callBotDaemon(context.Background(), creds, "bot_generate", map[string]any{"prompt": "daily standup summary"})
	if connErr != nil || isErr || !strings.Contains(raw, "Standup Bot") {
		t.Fatalf("bot_generate failed: isErr=%v connErr=%v raw=%s", isErr, connErr, raw)
	}
	if all, _ := svc.ListBots(); len(all) != 0 {
		t.Fatalf("bot_generate must not persist bots, got %d", len(all))
	}

	// 2. bot_create with starter role + manual trigger (enabled by default)
	raw, isErr, connErr = callBotDaemon(context.Background(), creds, "bot_create", map[string]any{
		"name": "Helper",
		"role": "Be concise",
		"cli":  "claude",
	})
	if connErr != nil || isErr {
		t.Fatalf("bot_create failed: isErr=%v connErr=%v raw=%s", isErr, connErr, raw)
	}
	var created struct {
		OK  bool         `json:"ok"`
		Bot bots.BotSpec `json:"bot"`
	}
	if err := json.Unmarshal([]byte(raw), &created); err != nil || !created.OK || !created.Bot.Enabled {
		t.Fatalf("unexpected bot_create output: %s err=%v", raw, err)
	}

	// 3. bot_get by unique name
	raw, isErr, connErr = callBotDaemon(context.Background(), creds, "bot_get", map[string]any{"botId": "helper"})
	if connErr != nil || isErr || !strings.Contains(raw, created.Bot.ID) {
		t.Fatalf("bot_get by name failed: isErr=%v connErr=%v raw=%s", isErr, connErr, raw)
	}

	// 4. bot_update to schedule cron
	raw, isErr, connErr = callBotDaemon(context.Background(), creds, "bot_update", map[string]any{
		"botId": "Helper",
		"cron":  "30 9 * * *",
	})
	if connErr != nil || isErr || !strings.Contains(raw, "30 9 * * *") {
		t.Fatalf("bot_update schedule failed: isErr=%v connErr=%v raw=%s", isErr, connErr, raw)
	}

	// 5. bot_trigger with wait=true
	raw, isErr, connErr = callBotDaemon(context.Background(), creds, "bot_trigger", map[string]any{
		"botId":      created.Bot.ID,
		"message":    "hello bot",
		"wait":       true,
		"timeoutSec": 5,
	})
	if connErr != nil || isErr || !strings.Contains(raw, "hello bot") {
		t.Fatalf("bot_trigger failed: isErr=%v connErr=%v raw=%s", isErr, connErr, raw)
	}

	// 6. bot_runs & bot_run_detail
	raw, isErr, connErr = callBotDaemon(context.Background(), creds, "bot_runs", map[string]any{"botId": "Helper"})
	if connErr != nil || isErr || !strings.Contains(raw, "completed") {
		t.Fatalf("bot_runs failed: isErr=%v connErr=%v raw=%s", isErr, connErr, raw)
	}

	// 7. Read-only (plan) session blocks mutating tools
	if _, err := srv.Launch("ro", "cli-plan", true); err != nil {
		t.Fatal(err)
	}
	roURL, roTok, _ := srv.SessionCredentials("ro")
	roCreds := botCLICreds{URL: roURL, Token: roTok}
	if _, isErr, _ := callBotDaemon(context.Background(), roCreds, "bot_create", map[string]any{"name": "Denied"}); !isErr {
		t.Fatal("expected read-only MCP session to reject bot_create")
	}
	if raw, isErr, _ := callBotDaemon(context.Background(), roCreds, "bot_list", map[string]any{}); isErr || !strings.Contains(raw, "Helper") {
		t.Fatalf("expected read-only MCP session to allow bot_list, isErr=%v raw=%s", isErr, raw)
	}

	// 8. Anti-recursion: delegated bot:* context cannot create/trigger/delete/approve bots
	botCtx := tools.WithConversation(context.Background(), "bot:run:r1")
	for _, def := range buildBotMcpTools(deps) {
		if def.Name == "bot_create" || def.Name == "bot_trigger" || def.Name == "bot_delete" || def.Name == "bot_resolve_inbox" {
			res, err := def.Execute(botCtx, u.NewObj("name", "X", "botId", created.Bot.ID, "inboxId", "ib1", "action", "approve"), tools.ExecContext{})
			o := u.AsObj(res)
			if err != nil || o == nil || o.Get("ok") != false {
				t.Fatalf("expected anti-recursion block for %s, got res=%v err=%v", def.Name, res, err)
			}
		}
	}

	// 8b. bot_inbox read + bot_resolve_inbox approve via CLI/MCP
	runItem := bots.BotRun{ID: "run-hitl-test-1", BotID: created.Bot.ID, Status: bots.RunWaitingApproval, TriggerKind: "manual", StartedAt: time.Now().UnixMilli()}
	if _, err := svc.Store.CreateRun(runItem); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.UpsertCheckpoint(bots.StepCheckpoint{RunID: runItem.ID, NodeID: "n_reply", Attempt: 1, Status: bots.StepWaitingApproval, StartedAt: time.Now().UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Store.CreateInboxItem(bots.HITLInboxItem{ID: "ib-test-1", RunID: runItem.ID, BotID: created.Bot.ID, NodeID: "n_reply", Title: "Approve release", TargetAction: "bot.decision", AllowedActions: []string{bots.HITLActionApprove, bots.HITLActionRejectWithFeedback, bots.HITLActionAbort}, Status: bots.HITLPending, CreatedAt: time.Now().UnixMilli()}); err != nil {
		t.Fatal(err)
	}
	if raw, isErr, connErr = callBotDaemon(context.Background(), roCreds, "bot_inbox", map[string]any{"botId": "Helper"}); connErr != nil || isErr || !strings.Contains(raw, "ib-test-1") {
		t.Fatalf("read-only bot_inbox failed: isErr=%v connErr=%v raw=%s", isErr, connErr, raw)
	}
	if _, isErr, _ := callBotDaemon(context.Background(), roCreds, "bot_resolve_inbox", map[string]any{"inboxId": "ib-test-1", "action": "approve"}); !isErr {
		t.Fatal("expected read-only MCP session to reject bot_resolve_inbox")
	}
	if raw, isErr, connErr = callBotDaemon(context.Background(), creds, "bot_resolve_inbox", map[string]any{"inboxId": "ib-test-1", "action": "approve"}); connErr != nil || isErr || !strings.Contains(raw, "run-hitl-test-1") || !strings.Contains(raw, `"ok":true`) {
		t.Fatalf("bot_resolve_inbox failed: isErr=%v connErr=%v raw=%s", isErr, connErr, raw)
	}

	// 9. bot_delete
	raw, isErr, connErr = callBotDaemon(context.Background(), creds, "bot_delete", map[string]any{"botId": "Helper"})
	if connErr != nil || isErr || !strings.Contains(raw, created.Bot.ID) {
		t.Fatalf("bot_delete failed: isErr=%v connErr=%v raw=%s", isErr, connErr, raw)
	}
}

func TestRunBotCLI_DaemonAndOfflineModes(t *testing.T) {
	// Mode A: Live Daemon via bot-cli.json
	liveDir := t.TempDir()
	svc, err := bots.NewService(bots.ServiceDeps{
		DBFile:       filepath.Join(liveDir, "bots.db"),
		ListProjects: func() []bots.ProjectSummary { return nil },
		LLM: func(_ context.Context, req bots.LLMRequest) (bots.LLMResponse, error) {
			return bots.LLMResponse{Output: "live-reply:" + req.Prompt}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Stop() })
	if err := svc.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	srv := mcpserve.New(mcpserve.Options{
		Dir:        filepath.Join(liveDir, "mcp"),
		ServerName: botCliServerName,
		IsReadTool: isBotReadTool,
		Tools:      buildBotMcpTools(botMcpDeps{Bots: func() *bots.Service { return svc }, HasGatewayModel: func() bool { return false }}),
	})
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	if _, err := srv.Launch(botCliSessionID, "nomi-cli", false); err != nil {
		t.Fatal(err)
	}
	url, tok, _ := srv.SessionCredentials(botCliSessionID)
	if err := writeBotCliTokenAtomic(botCliTokenPath(liveDir), url, tok); err != nil {
		t.Fatal(err)
	}

	execCLI := func(userData string, args ...string) (string, string, int) {
		var out, errOut bytes.Buffer
		code := runBotCLIWithUserData(args, userData, strings.NewReader(""), &out, &errOut)
		return out.String(), errOut.String(), code
	}

	out, errOut, code := execCLI(liveDir, "create", "--name", "CLIBot", "--role", "Test role", "--json")
	if code != 0 || !strings.Contains(out, "CLIBot") {
		t.Fatalf("live create failed: code=%d out=%s err=%s", code, out, errOut)
	}
	out, errOut, code = execCLI(liveDir, "schedule", "CLIBot", "--cron", "0 8 * * *", "--enable", "--json")
	if code != 0 || !strings.Contains(out, "0 8 * * *") {
		t.Fatalf("live schedule failed: code=%d out=%s err=%s", code, out, errOut)
	}
	out, errOut, code = execCLI(liveDir, "list")
	if code != 0 || !strings.Contains(out, "CLIBot") || !strings.Contains(out, "0 8 * * *") {
		t.Fatalf("live list failed: code=%d out=%s err=%s", code, out, errOut)
	}
	out, errOut, code = execCLI(liveDir, "run", "CLIBot", "ping", "--wait", "--timeout", "5")
	if code != 0 || !strings.Contains(out, "completed") {
		t.Fatalf("live run failed: code=%d out=%s err=%s", code, out, errOut)
	}
	out, errOut, code = execCLI(liveDir, "delete", "CLIBot")
	if code != 0 || !strings.Contains(out, "Deleted bot") {
		t.Fatalf("live delete failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// Mode B: Offline fallback (no bot-cli.json)
	t.Setenv("NOMI_BOT_OFFLINE_NO_CLI_PROBE", "1")
	offDir := t.TempDir()
	_ = os.Remove(botCliTokenPath(offDir))
	out, errOut, code = execCLI(offDir, "generate", "每天早上九点汇总 GitHub Issues", "--save", "--name", "OfflineDigest", "--json")
	if code != 0 || !strings.Contains(out, "OfflineDigest") || !strings.Contains(out, "0 9 * * *") {
		t.Fatalf("offline generate --save failed: code=%d out=%s err=%s", code, out, errOut)
	}
	out, errOut, code = execCLI(offDir, "list", "--json")
	if code != 0 || !strings.Contains(out, "OfflineDigest") {
		t.Fatalf("offline list failed: code=%d out=%s err=%s", code, out, errOut)
	}
	out, errOut, code = execCLI(offDir, "delete", "OfflineDigest")
	if code != 0 || !strings.Contains(out, "Deleted bot") {
		t.Fatalf("offline delete failed: code=%d out=%s err=%s", code, out, errOut)
	}

	// Ensure offline mode didn't leak a stale token file.
	if _, err := os.Stat(botCliTokenPath(offDir)); !os.IsNotExist(err) {
		t.Fatal("offline mode should not create bot-cli.json")
	}
	_ = time.Millisecond
}
