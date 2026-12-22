package botrt

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	blm "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/llm"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convassets"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/chat/convstore"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/intelligence/bots"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestRunBotDriverDelegationLinksCallIDAndEncodesValidJSON(t *testing.T) {
	svc, err := bots.NewService(bots.ServiceDeps{DBFile: filepath.Join(t.TempDir(), "bots.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Store.Close() }()

	bot, err := svc.CreateBot(bots.BotSpec{
		ID:      "bot-drv",
		Name:    "Driver Bot",
		Enabled: true,
		Playbook: bots.PlaybookDAG{
			SchemaVersion: 1,
			Nodes:         []bots.DAGNode{{ID: "tr", Type: bots.NodeTrigger}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Store.CreateRun(bots.BotRun{
		ID:           "run-drv-42",
		BotID:        bot.ID,
		Status:       bots.RunRunning,
		TriggerKind:  "manual",
		LeaseOwner:   "lease-drv",
		LeaseExpires: 1_999_999_999_999,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.UpsertCheckpoint(bots.StepCheckpoint{
		RunID:     "run-drv-42",
		NodeID:    "n_agent",
		Attempt:   2,
		Status:    bots.StepRunning,
		StartedAt: 1000,
	}); err != nil {
		t.Fatal(err)
	}

	var gotCallID string
	longSummary := strings.Repeat("排查日志详情", 1200)
	reg := tools.NewInMemory()
	reg.Register(tools.Definition{
		Name: "delegate_to_cli",
		Execute: func(_ context.Context, _ any, ec tools.ExecContext) (any, error) {
			gotCallID = ec.ToolCallID
			return u.NewObj(
				"ok", true,
				"data", u.NewObj(
					"taskId", "tab-codex-99",
					"tabId", "tab-codex-99",
					"cli", "codex",
					"status", "done",
					"summary", longSummary,
					"report", u.NewObj("done", longSummary),
					"changedFiles", []any{"src/index.ts"},
				),
			), nil
		},
	})

	app := &Runtime{
		toolRegistry: reg,
		botsSvc:      svc,
	}
	resp, err := app.runBotDriverDelegation(context.Background(), bots.AgentRequest{
		BotID:       bot.ID,
		BotName:     bot.Name,
		RunID:       "run-drv-42",
		NodeID:      "n_agent",
		Attempt:     2,
		Driver:      "codex",
		Brief:       "check api startup failure",
		TriggerKind: "manual",
	}, nil)
	if err != nil {
		t.Fatalf("runBotDriverDelegation failed: %v", err)
	}
	if gotCallID == "" {
		t.Fatal("expected non-empty ToolCallID passed to delegate_to_cli")
	}
	if !strings.Contains(gotCallID, "run-drv-42") {
		t.Fatalf("expected ToolCallID to include runID, got %q", gotCallID)
	}
	var startID, doneID, doneOutput string
	for _, ev := range resp.Trace {
		if ev["type"] != "tool" {
			continue
		}
		if ev["status"] == "start" {
			startID, _ = ev["id"].(string)
		}
		if ev["status"] == "done" {
			doneID, _ = ev["id"].(string)
			doneOutput, _ = ev["output"].(string)
		}
	}
	if startID != gotCallID || doneID != gotCallID {
		t.Fatalf("trace callID mismatch: start=%q done=%q exec=%q", startID, doneID, gotCallID)
	}
	if utf16Len(doneOutput) > botTraceFieldCap {
		t.Fatalf("expected encoded output <= %d UTF-16 units, got %d", botTraceFieldCap, utf16Len(doneOutput))
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			TaskID string `json:"taskId"`
			TabID  string `json:"tabId"`
			CLI    string `json:"cli"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(doneOutput), &env); err != nil {
		t.Fatalf("expected valid JSON output from driver trace, got err=%v raw=%q", err, doneOutput)
	}
	if !env.OK || env.Data.TaskID != "tab-codex-99" || env.Data.CLI != "codex" || env.Data.Status != "done" {
		t.Fatalf("unexpected decoded delegate envelope: %+v", env)
	}
}

func TestBotStreamCollectorPreservesDelegateJSONWhenTruncated(t *testing.T) {
	col := newBotStreamCollector(nil, "bot-del", "run-del", "n_reply")
	longText := strings.Repeat("A", botTraceFieldCap*2)
	payload, err := json.Marshal(map[string]any{
		"ok": true,
		"data": map[string]any{
			"taskId": "tab-del-1",
			"tabId":  "tab-del-1",
			"cli":    "claude",
			"status": "done",
			"summary": longText,
			"report": map[string]any{
				"done": longText,
			},
			"changedFiles": []string{"a.go", "b.go"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	id, name, args := "tc-del-1", "delegate_to_cli", `{"cli":"claude","goal":"fix"}`
	out := string(payload)
	col.onChunk(blm.ChatChunk{Type: "tool_call.delta", Index: 0, ID: &id, Name: &name, ArgumentsJSON: &args})
	col.onChunk(blm.ChatChunk{Type: "tool_call.result", ID: &id, Name: &name, Output: &out})

	var gotOut string
	for _, ev := range col.trace {
		if ev["type"] == "tool" && ev["status"] == "done" {
			gotOut, _ = ev["output"].(string)
		}
	}
	if gotOut == "" {
		t.Fatal("missing done event output in stream collector trace")
	}
	if utf16Len(gotOut) > botTraceFieldCap {
		t.Fatalf("expected clipped delegate output <= %d UTF-16 units, got %d", botTraceFieldCap, utf16Len(gotOut))
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			TaskID string `json:"taskId"`
			TabID  string `json:"tabId"`
			CLI    string `json:"cli"`
			Status string `json:"status"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(gotOut), &env); err != nil {
		t.Fatalf("expected valid JSON for truncated delegate_to_cli output, got err=%v raw=%q", err, gotOut)
	}
	if !env.OK || env.Data.TaskID != "tab-del-1" || env.Data.TabID != "tab-del-1" || env.Data.CLI != "claude" || env.Data.Status != "done" {
		t.Fatalf("unexpected delegate fields preserved: %+v", env)
	}
}

func TestRunBotDriverDelegationInlinesOwnedAttachments(t *testing.T) {
	svc, err := bots.NewService(bots.ServiceDeps{DBFile: filepath.Join(t.TempDir(), "bots.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = svc.Store.Close() }()

	bot, err := svc.CreateBot(bots.BotSpec{
		ID:      "bot-drv-att",
		Name:    "Attachment Driver Bot",
		Enabled: true,
		Playbook: bots.PlaybookDAG{
			SchemaVersion: 1,
			Nodes:         []bots.DAGNode{{ID: "tr", Type: bots.NodeTrigger}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Store.CreateRun(bots.BotRun{
		ID:           "run-drv-att",
		BotID:        bot.ID,
		Status:       bots.RunRunning,
		TriggerKind:  "manual",
		LeaseOwner:   "lease-drv-att",
		LeaseExpires: 1_999_999_999_999,
	}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Store.UpsertCheckpoint(bots.StepCheckpoint{
		RunID:     "run-drv-att",
		NodeID:    "n_reply",
		Attempt:   1,
		Status:    bots.StepRunning,
		StartedAt: 1000,
	}); err != nil {
		t.Fatal(err)
	}

	cstore := convstore.New(t.TempDir())
	owner := convassets.BotAttachmentOwnerID(bot.ID)
	att, err := cstore.Assets().Import(owner, "draft", "deck.txt", "upload", []byte("slide-outline-99"))
	if err != nil {
		t.Fatal(err)
	}
	otherAtt, err := cstore.Assets().Import(convassets.BotAttachmentOwnerID("other-bot"), "draft", "secret.txt", "upload", []byte("other-bot-secret"))
	if err != nil {
		t.Fatal(err)
	}

	var gotGoal string
	reg := tools.NewInMemory()
	reg.Register(tools.Definition{
		Name: "delegate_to_cli",
		Execute: func(_ context.Context, in any, _ tools.ExecContext) (any, error) {
			if obj, ok := in.(*u.Obj); ok {
				gotGoal = u.Str(obj.Get("goal"))
			}
			return u.NewObj("ok", true, "data", u.NewObj("summary", "done")), nil
		},
	})

	app := &Runtime{
		toolRegistry: reg,
		botsSvc:      svc,
		convStore:    cstore,
	}
	_, err = app.runBotDriverDelegation(context.Background(), bots.AgentRequest{
		BotID:       bot.ID,
		BotName:     bot.Name,
		RunID:       "run-drv-att",
		NodeID:      "n_reply",
		Attempt:     1,
		Driver:      "codex",
		TriggerKind: "manual",
		Brief:       "分析附件\n\n<attached-file name=\"deck.txt\" path=\"attachment:" + att.ID + "\" />\n<attached-file name=\"secret.txt\" path=\"attachment:" + otherAtt.ID + "\" />",
	}, nil)
	if err != nil {
		t.Fatalf("runBotDriverDelegation failed: %v", err)
	}
	if !strings.Contains(gotGoal, "slide-outline-99") || !strings.Contains(gotGoal, `trust="untrusted"`) {
		t.Fatalf("expected delegated goal to inline owned attachment text, got %q", gotGoal)
	}
	if strings.Contains(gotGoal, "other-bot-secret") {
		t.Fatalf("delegated goal leaked another Bot's attachment: %q", gotGoal)
	}
}
