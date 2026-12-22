package desktop

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestAutoModeAllowsSafeActionsAndPromptsForcedOrTainted(t *testing.T) {
	b := NewPermissionBroker(filepath.Join(t.TempDir(), "desktop.json"), GuardEnv{Platform: "windows"}, BrokerOpts{})
	b.PermissionMode = func() PermMode { return "auto" }
	ui := &reviewUI{}
	b.UI = ui
	force := &struct{ Dialog bool }{Dialog: true}

	if got := b.AuthorizeIn(AuthorizeInput{
		Tool: "workspace_run", Danger: "destructive", Summary: "跑命令",
		Args: map[string]any{"command": "pnpm test", "cwd": t.TempDir()},
	}); got != "auto" {
		t.Fatalf("workspace_run in auto mode = %s, want auto", got)
	}
	if got := b.Authorize(AuthorizeInput{
		Tool: "fs_trash", Danger: "destructive", Summary: "删除",
		Args: json.RawMessage(`{"path":"x"}`),
	}); got != "auto" {
		t.Fatalf("destructive non-forced action in auto mode = %s, want auto", got)
	}
	if len(ui.seen) != 0 {
		t.Fatalf("auto mode must not create confirmation cards for safe actions: %d", len(ui.seen))
	}

	// Forced or credential/never commands must still prompt in auto mode.
	b.UI = nil
	if got := b.AuthorizeIn(AuthorizeInput{
		Tool: "workspace_run", Danger: "destructive", Summary: "强确认命令",
		Args: map[string]any{"command": "pnpm test", "cwd": t.TempDir()}, Force: force,
	}); got != "denied" {
		t.Fatalf("forced workspace_run in auto mode without UI = %s, want denied", got)
	}
	if got := b.AuthorizeIn(AuthorizeInput{
		Tool: "workspace_run", Danger: "destructive", Summary: "读取凭据",
		Args: map[string]any{"command": "cat ~/.netrc", "cwd": t.TempDir()},
	}); got != "denied" {
		t.Fatalf("credential workspace_run in auto mode without UI = %s, want denied", got)
	}
}

func TestAutoModeDecisionOverridesToolPolicy(t *testing.T) {
	got := Decide(ConsentInput{Danger: "destructive", Policy: "ask", ExplicitPolicy: true, Mode: "auto"})
	if got.Confirm || got.Reason != "auto-mode" {
		t.Fatalf("auto mode decision = %+v", got)
	}
}
