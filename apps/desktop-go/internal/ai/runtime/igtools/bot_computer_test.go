package igtools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/computer"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

func TestBotComputerClickXYRequiresObservationAndRespectsBudget(t *testing.T) {
	e := newCuEnv(t)
	go func() {
		for r := range e.ui.reqs {
			e.svc.Broker.Answer(r.ID, true, false)
		}
	}()
	scope := &BotComputerScope{
		BotID:             "bot-1",
		BotName:           "Desktop Bot",
		RunID:             "run-1",
		NodeID:            "n_reply",
		AllowAx:           true,
		AllowPointer:      true,
		MaxActionsPerStep: 1,
	}
	ctx := desktop.WithBackground(context.Background(), &desktop.BackgroundRun{
		Level:   3,
		Ask:     func(string, string, string) bool { return true },
		AutoAll: func() bool { return true },
	})
	ctx = WithBotComputer(ctx, scope)

	callWith := func(name, raw string) map[string]any {
		v, _ := u.ParseString(raw)
		out, err := e.defs[name].Execute(ctx, v, tools.ExecContext{ToolCallID: "tc1"})
		if err != nil {
			t.Fatal(err)
		}
		var o map[string]any
		_ = json.Unmarshal([]byte(u.Stringify(out)), &o)
		return o
	}

	// Missing observationId must be rejected for Bot callers.
	if o := callWith("computer_click_xy", `{"x":150,"y":60,"reason":"canvas"}`); errCode(o) != "STALE_OBSERVATION" {
		t.Fatalf("expected STALE_OBSERVATION without observationId, got %v", o)
	}

	// Locate returns observationId, which allows exactly 1 click within budget.
	e.vision = `{"found": true, "x": 200, "y": 150, "confidence": 0.9}`
	loc := callWith("computer_locate", `{"app":"Paint","target":"button"}`)
	if loc["ok"] != true {
		t.Fatalf("locate failed: %v", loc)
	}
	obsID, _ := loc["data"].(map[string]any)["observationId"].(string)
	if obsID == "" {
		t.Fatalf("expected observationId from computer_locate: %v", loc)
	}

	okRes := callWith("computer_click_xy", `{"x":200,"y":125,"reason":"canvas","observationId":"`+obsID+`"}`)
	if okRes["ok"] != true {
		t.Fatalf("expected click_xy with valid observationId to succeed, got %v", okRes)
	}

	// Second mutating click exceeds MaxActionsPerStep=1.
	budgetRes := callWith("computer_click_xy", `{"x":200,"y":125,"reason":"canvas","observationId":"`+obsID+`"}`)
	if errCode(budgetRes) != "action_budget_exceeded" {
		t.Fatalf("expected action_budget_exceeded, got %v", budgetRes)
	}
}

func TestBotComputerPasswordFieldTriggersHandoff(t *testing.T) {
	var calls []string
	var handedOffApp, handedOffReason string
	execFn := func(_ context.Context, _ string, args []string, _ string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		var data any = map[string]any{}
		if args[0] == "snapshot" {
			data = map[string]any{
				"app": "AppLogin", "snapshot_id": "s1", "ref_count": 1, "complete": true,
				"tree": map[string]any{"role": "window", "name": "Login", "children": []any{
					map[string]any{"role": "secureTextField", "name": "Password", "ref_id": "@s1:e1"},
				}},
			}
		}
		b, _ := json.Marshal(map[string]any{"version": "2.6", "ok": true, "command": args[0], "data": data})
		return b, nil
	}

	e := newCuEnv(t)
	e.cu = computer.New(computer.Options{Resolve: func() string { return "/bin/agent-desktop" }, Exec: execFn})
	for _, d := range DesktopTools(DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Journal: e.svc.Journal, Trash: e.svc.Trash, ProviderFor: func(string) *desktop.Provider { return nil }, Computer: e.cu}) {
		e.defs[d.Name] = d
	}
	go func() {
		for r := range e.ui.reqs {
			e.svc.Broker.Answer(r.ID, true, false)
		}
	}()

	ctx := desktop.WithBackground(context.Background(), &desktop.BackgroundRun{Level: 3})
	ctx = WithBotComputer(ctx, &BotComputerScope{
		BotID: "bot-1", BotName: "Helper", RunID: "run-pw", NodeID: "n1",
		AllowAx: true,
		Handoff: func(app, reason, _ string) error {
			handedOffApp, handedOffReason = app, reason
			return nil
		},
	})
	callWith := func(name, raw string) map[string]any {
		v, _ := u.ParseString(raw)
		out, err := e.defs[name].Execute(ctx, v, tools.ExecContext{ToolCallID: "tc1"})
		if err != nil {
			t.Fatal(err)
		}
		var o map[string]any
		_ = json.Unmarshal([]byte(u.Stringify(out)), &o)
		return o
	}

	if o := callWith("computer_snapshot", `{"app":"AppLogin"}`); o["ok"] != true {
		t.Fatalf("snapshot failed: %v", o)
	}
	res := callWith("computer_type", `{"ref":"@s1:e1","text":"supersecret"}`)
	if errCode(res) != "handoff_required" {
		t.Fatalf("expected handoff_required, got %v", res)
	}
	if handedOffApp != "AppLogin" || handedOffReason == "" {
		t.Fatalf("expected handoff callback invoked, got app=%q reason=%q", handedOffApp, handedOffReason)
	}
	for _, c := range calls {
		if strings.HasPrefix(c, "type") {
			t.Fatalf("password field must never invoke agent-desktop type: %v", calls)
		}
	}
}

func TestBotComputerAllowedAppsRejectsFullScreenPixelReads(t *testing.T) {
	e := newCuEnv(t)
	e.vision = "{\"found\":true,\"x\":20,\"y\":30}"
	// This test targets the Bot allowlist. Keep the screen free of the built-in
	// blocked window so CheckScreen reaches the Bot policy check.
	R := t.TempDir()
	cu := computer.New(computer.Options{
		Resolve:  func() string { return "/bin/agent-desktop" },
		Getenv:   func(string) string { return "" },
		ShotsDir: R,
		Exec: func(ctx context.Context, exe string, args []string, dir string) ([]byte, error) {
			if len(args) > 0 && args[0] == "list-windows" {
				data := map[string]any{"app_name": "Paint", "bounds": map[string]any{"x": 0, "y": 0, "width": 400, "height": 300}, "is_focused": true}
				b, _ := json.Marshal(map[string]any{"version": "2.6", "ok": true, "command": args[0], "data": []any{data}})
				return b, nil
			}
			return fakeAD(&e.calls)(ctx, exe, args, dir)
		},
	})
	e.cu = cu
	vision := func() (computer.AskVision, *desktop.Provider, string, bool) {
		return func(context.Context, string, []byte) (string, error) { return e.vision, nil }, &desktop.Provider{ID: "local", Name: "local", Local: true}, "qwen-vl", true
	}
	for _, d := range DesktopTools(DeskDeps{Broker: e.svc.Broker, Audit: e.svc.Audit, Journal: e.svc.Journal, Trash: e.svc.Trash, ProviderFor: func(string) *desktop.Provider { return nil }, Computer: cu, ComputerVision: vision}) {
		e.defs[d.Name] = d
	}
	ctx := desktop.WithBackground(context.Background(), &desktop.BackgroundRun{Level: 3})
	ctx = WithLiveBotGrant(ctx, func(string) bool { return true })
	ctx = WithBotComputer(ctx, &BotComputerScope{
		BotID: "bot-allowlist", RunID: "run-allowlist", NodeID: "node-1",
		AllowAx: true, AllowPointer: true, AllowedApps: []string{"Paint"},
	})
	call := func(name, raw string) map[string]any {
		v, _ := u.ParseString(raw)
		out, err := e.defs[name].Execute(ctx, v, tools.ExecContext{})
		if err != nil {
			t.Fatal(err)
		}
		var result map[string]any
		_ = json.Unmarshal([]byte(u.Stringify(out)), &result)
		return result
	}
	if got := errCode(call("computer_screenshot", "{}")); got != "app_not_allowed" {
		t.Fatalf("full-screen screenshot should require an allowlisted app, got %q", got)
	}
	if got := errCode(call("computer_locate", "{\"target\":\"button\"}")); got != "app_not_allowed" {
		t.Fatalf("full-screen locate should require an allowlisted app, got %q", got)
	}
}
